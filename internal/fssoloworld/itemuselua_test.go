package fssoloworld

// itemuselua_test.go 物品 → Lua（itemuselua.go）：Go 没有效果面的物品按功能包
// LuaScript 跑 on_use / can_use；扣件契约（宿主扣 1，脚本自扣的不再扣）。
//
// 夹具：物品目录里挑字典序最小的一件带 LuaScript、且没有 Go 效果面的物品，把它的
// 脚本键落到临时脚本根（VM 按 LuaDir/<键>.lua 取）；帧摘要用 describeFrames。

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/itemdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// luaScriptedItem 目录里功能包带 LuaScript 的物品中字典序最小的一件（ConfigID、脚本键、
// 分类页；目录遍历是 map 随机序，取最小才确定）。Go 效果面优先于物品脚本的物品不入选
// （显式 buff 列 / 名俊卡 / 风物志卡牌：itembuff.go / vip.go / card.go——挑到它们就看不到
// on_use）。构建产物缺席或没有这样的物品即跳过。
func luaScriptedItem(t *testing.T, s *Server) (configID, key string, viewID int) {
	t.Helper()
	cat := s.itemCatalogOf()
	if cat == nil || !cat.FromXML() {
		t.Skip("物品构建产物缺席（go run ./tools/datagen item）")
	}
	cards := s.cardCatalogOf()
	found := false
	cat.Each(func(entry itemdata.Entry) {
		if found && entry.ConfigID >= configID {
			return
		}
		def, ok := cat.Definition(entry.ConfigID)
		if !ok {
			return
		}
		pack, ok := def.FuncPack()
		if !ok || strings.TrimSpace(pack.LuaScript) == "" {
			return
		}
		if len(itemBuffIDs(def)) > 0 || vipItemDays(def) > 0 {
			return
		}
		if cards != nil {
			if _, ok := cards.CardOfItem(def.ID()); ok {
				return
			}
		}
		luaKey := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(pack.LuaScript), `\`, "/"))
		luaKey = strings.TrimSuffix(luaKey, ".lua") // 脚本键不带 .lua（scriptPath 同口径）
		configID, key, viewID, found = entry.ConfigID, luaKey, entry.ViewID, true
	})
	if !found {
		t.Skip("目录里没有带 LuaScript 的物品")
	}
	if viewID < 1 || viewID > 4 {
		viewID = 1
	}
	return configID, key, viewID
}

// writeLuaRoot 临时脚本根：按键落脚本（键不带 .lua）。
func writeLuaRoot(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		path := filepath.Join(dir, filepath.FromSlash(name+".lua"))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("NINEYIN_LUA_DIR", dir)
	return dir
}

// wireViewOfPage 背包分类页 → 线缆视图号。
func wireViewOfPage(page int) int32 {
	return map[int]int32{1: 2, 2: 121, 3: 123, 4: 125}[page]
}

const itemLuaUseScript = `
function can_use(item, target)
	return CAN_USE
end
function on_use(item, target)
	nx_custom(target, 777, nx_string("lua_use:" .. nx_string(nx_query_property(item, "ConfigID"))))
	nx_custom(target, 777, nx_string("amount:" .. nx_string(nx_query_property(item, "Amount"))))
	SELF_CONSUME
	return 0
end
`

func itemLuaTestScript(canUse int, selfConsume bool) string {
	body := strings.Replace(itemLuaUseScript, "CAN_USE", strconv.Itoa(canUse), 1)
	if selfConsume {
		body = strings.Replace(body, "SELF_CONSUME", `nx_inc_property(item, "Amount", -1)`, 1)
	} else {
		body = strings.Replace(body, "SELF_CONSUME", "", 1)
	}
	return body
}

// useLuaItem 用一件脚本物品，返回帧摘要（读条流手动收尾）。
func useLuaItem(t *testing.T, f *itemUseFixture, configID string, page int, amount int) []string {
	t.Helper()
	f.pl.roleState.BagItems = []rolestate.BagItem{
		{Slot: 5, ConfigID: configID, ViewID: page, Amount: amount, MaxAmount: amount, Seq: 1},
	}
	f.take()
	f.s.dispatchCustom(f.pl, useMsg(wireViewOfPage(page), 5, 1))
	if f.busy() {
		f.finish(t)
	}
	return describeFrames(t, f.take(), time.Now())
}

// on_use 跑了、宿主扣 1 件（脚本不自扣）。
func TestUseItemLuaOnUseHostConsumes(t *testing.T) {
	f := newItemUseFixture(t)
	configID, key, page := luaScriptedItem(t, f.s)
	writeLuaRoot(t, map[string]string{"define": "TYPE_PLAYER = 2\n", key: itemLuaTestScript(1, false)})
	lines := useLuaItem(t, f, configID, page, 2)
	if !hasLinePrefix(lines, `m777(s:lua_use:`) || !hasLinePrefix(lines, `m777(s:amount:2)`) {
		t.Fatalf("on_use 没跑或读到的件数不对：%v", lines)
	}
	if len(f.pl.roleState.BagItems) != 1 || f.pl.roleState.BagItems[0].Amount != 1 {
		t.Fatalf("宿主应扣 1 件余 1：%+v", f.pl.roleState.BagItems)
	}
	// 扣件帧在脚本帧之后；带读条时脚本帧在 m26（读条结束）之后——on_use 不在读条
	// 起跑时跑。
	scriptAt, consumeAt, endAt := -1, -1, -1
	for i, line := range lines {
		if strings.HasPrefix(line, `m777(s:lua_use:`) && scriptAt < 0 {
			scriptAt = i
		}
		if strings.HasPrefix(line, "op19") && consumeAt < 0 {
			consumeAt = i
		}
		if strings.HasPrefix(line, "m26(") && endAt < 0 {
			endAt = i
		}
	}
	if scriptAt < 0 || consumeAt < scriptAt {
		t.Fatalf("扣件帧应排在脚本帧之后：script=%d consume=%d %v", scriptAt, consumeAt, lines)
	}
	if hasLinePrefix(lines, "m25(") && (endAt < 0 || endAt > scriptAt) {
		t.Fatalf("带读条时脚本帧应排在 m26 之后：end=%d script=%d %v", endAt, scriptAt, lines)
	}
}

// 脚本自己扣件（use_item_disappear 写法）：宿主不再扣。
func TestUseItemLuaSelfConsumeNoDouble(t *testing.T) {
	f := newItemUseFixture(t)
	configID, key, page := luaScriptedItem(t, f.s)
	writeLuaRoot(t, map[string]string{"define": "TYPE_PLAYER = 2\n", key: itemLuaTestScript(1, true)})
	lines := useLuaItem(t, f, configID, page, 2)
	if !hasLinePrefix(lines, `m777(s:lua_use:`) {
		t.Fatalf("on_use 没跑：%v", lines)
	}
	if len(f.pl.roleState.BagItems) != 1 || f.pl.roleState.BagItems[0].Amount != 1 {
		t.Fatalf("脚本自扣 1 后宿主不该再扣：%+v", f.pl.roleState.BagItems)
	}
}

// can_use 返回 0：不读条、不扣件、零帧。
func TestUseItemLuaCanUseDenies(t *testing.T) {
	f := newItemUseFixture(t)
	configID, key, page := luaScriptedItem(t, f.s)
	writeLuaRoot(t, map[string]string{"define": "TYPE_PLAYER = 2\n", key: itemLuaTestScript(0, false)})
	lines := useLuaItem(t, f, configID, page, 2)
	if len(lines) != 0 {
		t.Fatalf("can_use 拒了不该发帧：%v", lines)
	}
	if len(f.pl.roleState.BagItems) != 1 || f.pl.roleState.BagItems[0].Amount != 2 {
		t.Fatalf("can_use 拒了不该扣件：%+v", f.pl.roleState.BagItems)
	}
}

func hasLinePrefix(lines []string, prefix string) bool {
	for _, line := range lines {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return false
}

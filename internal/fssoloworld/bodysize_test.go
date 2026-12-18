package fssoloworld

// bodysize_test.go 小体格（bodysize.go）：体型药使用（msg31）落体型 / 体型值、成人
// 装备收起与新体型套装、恢复常服穿回、性别不符 / 已是常服不白吃、体型值下限；
// 进场补推；C 面板补推 BodyScale（含停服后不发）；GM body 命令方言。

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/lizhanyin/9yin-server-go/internal/bodydata"
	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// bodyTables 小体格夹具表：体型药四种 + 缩放表（3 / 4＝0.75），经进程级
// bodyOverride 生效（收尾还原）。物品模板行用仓内真目录（testdata/ini/Item）。
func bodyTables(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{
		bodydata.BodyItemFile: strings.Join([]string{
			"//[item_config]",
			"[size_01]", "UseType=1", "BodyType=3", "Add=10", "",
			"[size_02]", "UseType=1", "BodyType=4", "Add=10", "",
			"[size_01_1]", "UseType=1", "BodyType=3", "Add=2", "",
			"[size_normal]", "UseType=3", "",
		}, "\n"),
		bodydata.BodyTableFile: "[3]\nScale=0.75\n\n[4]\nScale=0.75\n",
	} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	catalog := bodydata.LoadRoot(dir)
	if catalog.MissingItems || catalog.MissingBodies || catalog.Len() != 4 {
		t.Fatalf("夹具表没装载：%+v", catalog)
	}
	bodyMu.Lock()
	bodyOverride = catalog
	bodyMu.Unlock()
	t.Cleanup(func() {
		bodyMu.Lock()
		bodyOverride = nil
		bodyMu.Unlock()
	})
}

// decodePropFrame 0x10 属性帧 →（名 → 值串， 是否 0x10）。
func decodePropFrame(t *testing.T, f []byte) (map[string]string, bool) {
	t.Helper()
	if len(f) < 12 || f[0] != 0x10 {
		return nil, false
	}
	return decodePropBlock(t, f, 10, 12), true
}

// decodePropBlock 按官方线型解一段属性区（名 → 值串；countAt 是属性个数的 u16
// 偏移、bodyAt 是属性区起点）。与 decodePropsAt 的差别：f32 也解成数值（体型帧的
// BodyScale 要看真值）、不要求解到帧尾（0x2D 帧属性区后还有尾块）。
func decodePropBlock(t *testing.T, f []byte, countAt, bodyAt int) map[string]string {
	t.Helper()
	out := map[string]string{}
	body := f[bodyAt:]
	for i, n := 0, int(binary.LittleEndian.Uint16(f[countAt:])); i < n; i++ {
		entry, ok := clientdata.PropertyByIndex(int(binary.LittleEndian.Uint16(body)))
		if !ok {
			t.Fatalf("属性号不在表里: %x", f[:min(len(f), 32)])
		}
		body = body[2:]
		var value string
		switch entry.Type {
		case clientdata.WireByte:
			value, body = strconv.Itoa(int(body[0])), body[1:]
		case clientdata.WireWord:
			value, body = strconv.Itoa(int(binary.LittleEndian.Uint16(body))), body[2:]
		case clientdata.WireInt32:
			value, body = strconv.Itoa(int(int32(binary.LittleEndian.Uint32(body)))), body[4:]
		case clientdata.WireInt64:
			value, body = strconv.FormatInt(int64(binary.LittleEndian.Uint64(body)), 10), body[8:]
		case clientdata.WireFloat32:
			value = strconv.FormatFloat(float64(math.Float32frombits(binary.LittleEndian.Uint32(body))), 'g', -1, 32)
			body = body[4:]
		case 6:
			value, body = "d", body[8:]
		case clientdata.WireString:
			size := int(binary.LittleEndian.Uint32(body))
			value, body = string(body[4:4+size]), body[4+size:]
		case clientdata.WireWideString:
			size := int(binary.LittleEndian.Uint32(body))
			units := make([]uint16, size/2)
			for i := range units {
				units[i] = binary.LittleEndian.Uint16(body[4+2*i:])
			}
			value, body = string(utf16.Decode(units)), body[4+size:]
		case clientdata.WireObject:
			value, body = "<obj>", body[8:]
		default:
			t.Fatalf("%s 线型 %d 不会解", entry.Name, entry.Type)
		}
		if end := strings.IndexByte(value, 0); end >= 0 {
			value = value[:end]
		}
		out[entry.Name] = value
	}
	return out
}

// bodyFrames 捕获帧里带 BodyType 的 0x10 体型帧（按序）。
func bodyFrames(t *testing.T, frames [][]byte) []map[string]string {
	t.Helper()
	var out []map[string]string
	for _, f := range frames {
		if props, ok := decodePropFrame(t, f); ok {
			if _, has := props["BodyType"]; has {
				out = append(out, props)
			}
		}
	}
	return out
}

// equipConfig 槽上件的 configID（空槽空串）。
func equipConfig(st *rolestate.RoleState, slot int) string {
	for i := range st.Equips {
		if st.Equips[i].Slot == slot {
			return st.Equips[i].ConfigID
		}
	}
	return ""
}

// bodySeed 女号，身上穿布衣三件；背包三行体型药（size_01 ×3、size_normal ×2、
// size_01_1 ×1）。
func bodySeed(pl *Player) {
	st := &pl.roleState
	st.Sex = 2
	st.Equips = []rolestate.EquipItem{
		{Slot: entergen.EquipSlotCloth, ConfigID: "cloth_b0001", EquipType: "Cloth", ItemType: 141, Seq: 11},
		{Slot: entergen.EquipSlotPants, ConfigID: "pants_b0001", EquipType: "Pants", ItemType: 142, Seq: 12},
		{Slot: entergen.EquipSlotShoes, ConfigID: "shoes_b0001", EquipType: "Shoes", ItemType: 143, Seq: 13},
	}
	for i, id := range []string{"size_01", "size_normal", "size_01_1"} {
		st.BagItems = append(st.BagItems, rolestate.BagItem{
			Slot: i + 1, ConfigID: id, ItemType: 2621, ViewID: 1, Seq: int64(20 + i), Amount: []int{3, 2, 1}[i], MaxAmount: 30})
	}
}

// bodyFix 使用面夹具（newItemUseFixture + 小体格表；物品模板行取仓内真目录）。
func bodyFix(t *testing.T) *itemUseFixture {
	t.Helper()
	f := newItemUseFixture(t)
	bodyTables(t)
	if _, ok := f.s.itemCatalogOf().Definition("size_01"); !ok {
		t.Skip("真物品目录（testdata/ini/Item 构建产物）不在位：体型药没有模板行")
	}
	return f
}

// bodyUse 右键一件并把读条走完（体型药带 3 秒读条：读完才落定，状态与效果帧都在读条
// 结束那一段才出）。作废的使用（skipUse）不读条，同样适用。真目录里三种体型药共用
// 冷却类别 24014（7 秒），冷却闸在效果预检之前——连吃前先把冷却行置过期。
func (f *itemUseFixture) bodyUse(t *testing.T, slot int32) {
	t.Helper()
	f.pl.combat.mu.Lock()
	for i := range f.pl.combat.cooldowns {
		f.pl.combat.cooldowns[i].end = 0
	}
	f.pl.combat.mu.Unlock()
	f.s.dispatchCustom(f.pl, useMsg(2, slot, 1))
	if f.busy() {
		f.finish(t)
	}
}

// TestBodyItemUseFlow 体型药：变小体格（体型值累减、成人装备收起、新体型套装上
// 身、体型帧）；恢复常服穿回；已是常服不白吃；性别不符拒。
func TestBodyItemUseFlow(t *testing.T) {
	f := bodyFix(t)
	pl, st := f.pl, &f.pl.roleState
	bodySeed(pl)

	// 吃 size_01（萝莉，减 10）：体型 3、体型值 -10；布衣三件收起；槽 40 换套装。
	f.bodyUse(t, 1)
	if st.Body.Type != 3 || st.Body.Size != -10 || shopBagCount(st, "size_01") != 2 {
		t.Fatalf("吃 size_01 后: body=%+v size_01=%d", st.Body, shopBagCount(st, "size_01"))
	}
	if len(st.Body.Stash) != 3 || equipConfig(st, entergen.EquipSlotCloth) != "" || equipConfig(st, bodyNewSuitSlot) != "s_jianghu_1_g" {
		t.Fatalf("装备没对齐: equips=%+v stash=%d", st.Equips, len(st.Body.Stash))
	}
	bodies := bodyFrames(t, f.take())
	if len(bodies) != 1 {
		t.Fatalf("体型帧 %d，want 1", len(bodies))
	}
	if bodies[0]["BodyType"] != "3" || bodies[0]["BodyScale"] != "0.75" || bodies[0]["BodySize"] != "-10" ||
		bodies[0]["NewSuit"] != "s_jianghu_1_g" || bodies[0]["ClientBodySizeReset"] != "0" {
		t.Fatalf("体型帧 = %v", bodies[0])
	}
	if _, has := bodies[0]["IsLoli"]; has {
		t.Fatal("官方属性表里没有 IsLoli，不该发")
	}
	// 再吃一颗：体型值在同体型上累减。
	f.bodyUse(t, 1)
	if st.Body.Type != 3 || st.Body.Size != -20 {
		t.Fatalf("第二颗: body=%+v", st.Body)
	}
	if more := bodyFrames(t, f.take()); len(more) != 1 || more[0]["BodySize"] != "-20" {
		t.Fatalf("第二颗的体型帧 = %v", more)
	}
	// size_01_1（小幅药，真表 Add=2 一档；不能被默认 10 抬掉）。
	f.bodyUse(t, 3)
	if st.Body.Size != -22 {
		t.Fatalf("size_01_1: size=%d", st.Body.Size)
	}
	f.take()
	// 恢复常服：体型 1、体型值 0、布衣穿回、套装件摘掉。
	f.bodyUse(t, 2)
	if st.Body.Type != 1 || st.Body.Size != 0 || len(st.Body.Stash) != 0 ||
		equipConfig(st, entergen.EquipSlotCloth) != "cloth_b0001" || equipConfig(st, entergen.EquipSlotShoes) != "shoes_b0001" ||
		equipConfig(st, bodyNewSuitSlot) != "" {
		t.Fatalf("恢复常服后: body=%+v equips=%+v", st.Body, st.Equips)
	}
	if last := bodyFrames(t, f.take()); len(last) != 1 || last[0]["BodyType"] != "1" || last[0]["BodyScale"] != "1" {
		t.Fatalf("恢复后的体型帧 = %v", last)
	}
	// 已是常服再吃恢复药：不白吃。
	f.bodyUse(t, 2)
	if shopBagCount(st, "size_normal") != 1 {
		t.Fatalf("已是常服不该白吃恢复药：size_normal=%d", shopBagCount(st, "size_normal"))
	}
	// 男号吃萝莉药：拒。
	st.Sex = 1
	f.bodyUse(t, 1)
	if st.Body.Type != 1 || shopBagCount(st, "size_01") != 1 {
		t.Fatalf("性别不符不该生效: body=%+v size_01=%d", st.Body, shopBagCount(st, "size_01"))
	}
}

// TestBodySizeFloor 体型值下限 -100。
func TestBodySizeFloor(t *testing.T) {
	f := bodyFix(t)
	pl, st := f.pl, &f.pl.roleState
	bodySeed(pl)
	st.Body.Type, st.Body.Size = 3, -95
	f.bodyUse(t, 1)
	if st.Body.Size != -100 {
		t.Fatalf("下限: size=%d", st.Body.Size)
	}
}

// TestBodyEnterPush 进场补推：小体格的号一帧、常服零帧。
func TestBodyEnterPush(t *testing.T) {
	bodyTables(t)
	s, pl := newCustomTestServer(t)
	frames := captureFrames(t)
	if got := s.bodyEnterPush(pl); got != 0 || len(*frames) != 0 {
		t.Fatalf("常服不该推: %d 帧 %d", got, len(*frames))
	}
	pl.roleState.Sex = 2
	pl.roleState.Body.Type = 3
	if got := s.bodyEnterPush(pl); got != 1 || len(*frames) != 1 {
		t.Fatalf("小体格该推一帧: %d 帧 %d", got, len(*frames))
	}
	if bodies := bodyFrames(t, *frames); len(bodies) != 1 || bodies[0]["BodyScale"] != "0.75" {
		t.Fatalf("体型帧 = %v", bodies)
	}
}

// TestBodyCPanelRescale C 面板 [770,"",6]：小体格 900ms 后补一帧 BodyScale；常服
// 不推；停服后不再发。
func TestBodyCPanelRescale(t *testing.T) {
	f := bodyFix(t)
	pl := f.pl
	bodySeed(pl)
	// 补推在定时器协程上落帧（夹具的 reactor 没起，onEventLoop 就地执行）：帧收集器
	// 加一把锁，别让用例协程和定时器协程无同步地碰同一个切片（-race 报读写冲突）。
	var mu sync.Mutex
	prev := clientSendObserver
	clientSendObserver = func(got *Player, frame []byte) {
		mu.Lock()
		defer mu.Unlock()
		prev(got, frame)
	}
	t.Cleanup(func() { clientSendObserver = prev })
	take := func() [][]byte {
		mu.Lock()
		defer mu.Unlock()
		out := *f.out
		*f.out = nil
		return out
	}
	// 常服：不推（等过一个延迟周期确认）。子令 6 兼作九阴志的阶段查询：当下回
	// 416/6 ＋（本次进场第一次才有）m419（jiuyinzhi.go），不算在补推里。
	f.s.dispatchCustom(pl, customMsg(770, customStr(""), customInt(6)))
	if got := take(); len(got) != 2 || got[0][0] != 0x1E || got[1][0] != 0x1E {
		t.Fatalf("面板查询应回 416/6 ＋ m419: %d 帧", len(got))
	}
	time.Sleep(1200 * time.Millisecond)
	if got := take(); len(got) != 0 {
		t.Fatalf("常服不该推 BodyScale: %d 帧", len(got))
	}
	// 变小体格后开面板：受理当下只有 416/6，900ms 后一帧 BodyScale。
	f.bodyUse(t, 1)
	take()
	f.s.dispatchCustom(pl, customMsg(770, customStr(""), customInt(6)))
	if got := take(); len(got) != 1 || got[0][0] != 0x1E {
		t.Fatalf("面板查询不该立刻发属性帧: %d 帧", len(got))
	}
	time.Sleep(1200 * time.Millisecond)
	got := take()
	scales := 0
	for _, frame := range got {
		if props, ok := decodePropFrame(t, frame); ok && props["BodyScale"] == "0.75" {
			scales++
		}
	}
	if scales != 1 || len(got) != 1 {
		t.Fatalf("C 面板没补推 BodyScale: %d 帧（BodyScale %d 张）", len(got), scales)
	}
	// 停服后：定时器到点不再发。
	f.s.dispatchCustom(pl, customMsg(770, customStr(""), customInt(6)))
	take()
	f.s.Stop()
	time.Sleep(1200 * time.Millisecond)
	if got := take(); len(got) != 0 {
		t.Fatalf("停服后不该再发: %d 帧", len(got))
	}
}

// TestBodyGMCommand gm body：读数 / 变体型 / 改体型值 / 回常服 / 列表 / 性别不符。
func TestBodyGMCommand(t *testing.T) {
	bodyTables(t)
	s, pl, frames, gm := newGmDebugFixture(t)
	if _, ok := s.itemCatalogOf().Definition("s_jianghu_1_g"); !ok {
		t.Skip("真物品目录（testdata/ini/Item 构建产物）不在位")
	}
	pl.roleState.Sex = 1 // 男号：正太（4）
	if got := gm("body", "acct"); !strings.Contains(got, "体型 2") || !strings.Contains(got, "缩放 1.00") {
		t.Fatalf("status = %q", got)
	}
	if got := gm("body", "acct", "set", "3"); !strings.Contains(got, "bad body type") {
		t.Fatalf("男号变萝莉 = %q", got)
	}
	if got := gm("body", "acct", "set", "4", "-30"); !strings.Contains(got, "体型 → 4") || !strings.Contains(got, "体型值 -30") {
		t.Fatalf("set = %q", got)
	}
	if pl.roleState.Body.Type != 4 || pl.roleState.Body.Size != -30 || equipConfig(&pl.roleState, bodyNewSuitSlot) != "s_jianghu_1_b" {
		t.Fatalf("set 后: body=%+v equips=%+v", pl.roleState.Body, pl.roleState.Equips)
	}
	if got := gm("body", "acct", "size", "-60"); !strings.Contains(got, "→ -60") || pl.roleState.Body.Size != -60 {
		t.Fatalf("size = %q size=%d", got, pl.roleState.Body.Size)
	}
	if got := gm("body", "acct", "size", "5"); !strings.Contains(got, "bad value") {
		t.Fatalf("size 越界 = %q", got)
	}
	if got := gm("body", "acct", "reset"); !strings.Contains(got, "回常服体型 2") || pl.roleState.Body.Type != 2 ||
		equipConfig(&pl.roleState, bodyNewSuitSlot) != "" {
		t.Fatalf("reset = %q body=%+v", got, pl.roleState.Body)
	}
	if got := gm("body", "acct", "list"); !strings.Contains(got, "size_01：维持 体型 3 减 10") || !strings.Contains(got, "4 条") {
		t.Fatalf("list = %q", got)
	}
	if got := gm("body", "acct", "nope"); !strings.Contains(got, "usage") {
		t.Fatalf("未知子动作 = %q", got)
	}
	if len(*frames) == 0 {
		t.Fatal("set / reset 该发帧")
	}
}

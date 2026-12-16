package fssoloworld

// attireaccount_test.go 梳妆阁真收藏记账（attirecollect.go / attire.go / entergen/attireframes.go）：
// 685 收藏落账 + 改格帧线形 + 收藏成功提示、叠收件数累加、女号按女图纸列表取行号、取面没登记
// 只记账；msg31（新背包右键走通用使用）打在图纸上按收藏受理（count 夹行余量、不读条、一批
// 一存、非图纸不受影响）；692 / GM bind 未收藏不受理；GM collect / grantall / list；登录就绪簇
// 与切图重入的整推按存档记 OWN。

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// accountGrid 0x13 改格帧的一格（一帧一格；int32 / byte 列的值都放 value）。
type accountGrid struct {
	record, row uint16
	column      byte
	value       uint32
}

// accountGrids 一组帧里的 0x13 改格帧逐帧解析（非改格帧跳过）。
func accountGrids(t *testing.T, frames [][]byte) []accountGrid {
	t.Helper()
	var out []accountGrid
	for _, f := range frames {
		if len(f) < 18 || f[0] != 0x13 {
			continue
		}
		g := accountGrid{record: binary.LittleEndian.Uint16(f[10:]), row: binary.LittleEndian.Uint16(f[14:]), column: f[16]}
		switch len(f) {
		case 18: // 16B 头 + 列号 + byte
			g.value = uint32(f[17])
		case 21: // 16B 头 + 列号 + int32
			g.value = binary.LittleEndian.Uint32(f[17:])
		default:
			t.Fatalf("改格帧长度 %d 不是一帧一格的 18 / 21：%x", len(f), f)
		}
		if binary.LittleEndian.Uint16(f[12:]) != 1 {
			t.Fatalf("改格帧应一帧一格：%x", f)
		}
		out = append(out, g)
	}
	return out
}

// 685 收藏落账：扣件帧之后跟该图纸行的两个改格帧（OWNNUM int32 / ACTIVE byte；行号＝本性别
// 图纸 ConfigID 升序的下标）与 m1 收藏成功提示；叠收件数累加；女号按女图纸列表取行号；
// 取面没登记（没有行可改）只记账 + 提示。
func TestAttireCollectAccounting(t *testing.T) {
	s, pl := attireFixture(t)
	st := &pl.roleState
	st.AttireCollected = nil
	st.Equips = nil // 身上不穿件：只看记账帧序（收藏即用见 attirewear_test.go）
	st.BagItems = []rolestate.BagItem{
		collectRow(1, 26, "Tab_b_cloth0001", 3, 201),
		collectRow(1, 27, "Tab_b_helmet0001", 1, 202),
	}
	frames := attireFramesOf(t, pl, func() { s.dispatchCustom(pl, collectMsg(2, 26)) })
	assertJM(t, frames, "bag- | row2/26 | bag- | op13 | op13 | m1(i:2,s:86318,s:Tab_b_cloth0001)")
	if got := accountGrids(t, frames); len(got) != 2 || got[0] != (accountGrid{179, 0, 1, 1}) || got[1] != (accountGrid{179, 0, 3, 1}) {
		t.Fatalf("改格帧=%+v, want 行 0 的 OWN=1 / ACTIVE=1", got)
	}
	if len(st.AttireCollected) != 1 || st.AttireCollected["Tab_b_cloth0001"] != 1 {
		t.Fatalf("收藏件数=%v", st.AttireCollected)
	}
	// 再收一张：OWN=2。
	frames = attireFramesOf(t, pl, func() { s.dispatchCustom(pl, collectMsg(2, 26)) })
	if got := accountGrids(t, frames); len(got) != 2 || got[0] != (accountGrid{179, 0, 1, 2}) || got[1].value != 1 ||
		st.AttireCollected["Tab_b_cloth0001"] != 2 {
		t.Fatalf("叠收后改格帧=%+v own=%d", got, st.AttireCollected["Tab_b_cloth0001"])
	}
	// 帽图纸（男号列表第 2 张）：行 1；单件删行对。
	frames = attireFramesOf(t, pl, func() { s.dispatchCustom(pl, collectMsg(2, 27)) })
	assertJM(t, frames, "bag- | bag- | op13 | op13 | m1(i:2,s:86318,s:Tab_b_helmet0001)")
	if got := accountGrids(t, frames); len(got) != 2 || got[0] != (accountGrid{179, 1, 1, 1}) || got[1] != (accountGrid{179, 1, 3, 1}) {
		t.Fatalf("帽图纸改格帧=%+v, want 行 1", got)
	}
	// 女号：女图纸列表（Tab_g_cloth0001 / Tab_g_helmet0001）的下标。
	st.Sex = 2
	st.AttireCollected = nil
	st.BagItems = []rolestate.BagItem{collectRow(1, 28, "Tab_g_helmet0001", 1, 203)}
	frames = attireFramesOf(t, pl, func() { s.dispatchCustom(pl, collectMsg(2, 28)) })
	if got := accountGrids(t, frames); len(got) != 2 || got[0] != (accountGrid{179, 1, 1, 1}) || st.AttireCollected["Tab_g_helmet0001"] != 1 {
		t.Fatalf("女号改格帧=%+v own=%v", got, st.AttireCollected)
	}
	// 取面没登记：只记账 + 提示，不出改格帧。
	entergen.SetBlendCollectIDs(nil)
	st.BagItems = []rolestate.BagItem{collectRow(1, 29, "Tab_g_cloth0001", 1, 204)}
	frames = attireFramesOf(t, pl, func() { s.dispatchCustom(pl, collectMsg(2, 29)) })
	assertJM(t, frames, "bag- | bag- | m1(i:2,s:86318,s:Tab_g_cloth0001)")
	if st.AttireCollected["Tab_g_cloth0001"] != 1 {
		t.Fatalf("取面没登记也应记账：%v", st.AttireCollected)
	}
}

// attireRealBlueprintFixture 在梳妆阁夹具上把真实图纸 Tab_b_helmet_10101 / Tab_g_helmet_10101 加进
// 图纸目录：物品目录是 testdata 的真表，msg31 使用链（先查模板行）与拓印发得出的只有真图纸。
// 男号列表自此 Tab_b_cloth0001 / Tab_b_helmet0001 / Tab_b_helmet_10101 / Tab_b_shoes0001。
// 回数据根（拓印规则表等要往里写）。
func attireRealBlueprintFixture(t *testing.T) (*Server, *Player, string) {
	t.Helper()
	s, pl := attireFixture(t)
	root := os.Getenv("NINEYIN_DATA_ROOT")
	if root == "" {
		t.Fatal("夹具没设数据根")
	}
	path := filepath.Join(root, "share", "item", "tool_item.ini")
	old, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(old, "[Tab_b_helmet_10101]\nItemType=601\nArtPack=1304\n\n[Tab_g_helmet_10101]\nItemType=601\nArtPack=1305\n\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	st := &pl.roleState
	st.AttireCollected = nil
	st.Equips = nil // 身上不穿件：只看记账帧序（收藏即用走 msg31 见 attirewear_test.go）
	resetAttireCatalog()
	s.registerAttire()
	return s, pl, root
}

// msg31 打在图纸上（新背包右键走通用使用）＝收藏：不读条、一个消息落一次档；count 按行余量
// 夹；非图纸且无功能包的件照旧零应答。
func TestAttireCollectViaUseItem31(t *testing.T) {
	s, pl, _ := attireRealBlueprintFixture(t)
	st := &pl.roleState
	st.BagItems = []rolestate.BagItem{
		collectRow(1, 26, "Tab_b_helmet_10101", 3, 201),
		collectRow(1, 27, "not_blueprint", 1, 202),
	}
	saves := 0
	prev := roleSaveObserver
	roleSaveObserver = func([]byte) { saves++ }
	t.Cleanup(func() { roleSaveObserver = prev })

	if got := attireFramesOf(t, pl, func() { s.handleUseItem(pl, useMsg(2, 27, 1)) }); len(got) != 0 || saves != 0 {
		t.Fatalf("非图纸应零应答：%v saves=%d", jmText(t, got), saves)
	}
	// 右键一件：减堆三元组 + 改格（男号列表第 3 张＝行 2）+ 提示。
	frames := attireFramesOf(t, pl, func() { s.handleUseItem(pl, useMsg(2, 26, 1)) })
	assertJM(t, frames, "bag- | row2/26 | bag- | op13 | op13 | m1(i:2,s:86318,s:Tab_b_helmet_10101)")
	if got := accountGrids(t, frames); got[0] != (accountGrid{179, 2, 1, 1}) {
		t.Fatalf("msg31 收藏改格帧=%+v", got)
	}
	if pl.itemUse != nil || saves != 1 || st.AttireCollected["Tab_b_helmet_10101"] != 1 {
		t.Fatalf("右键后：读条=%v saves=%d own=%d", pl.itemUse != nil, saves, st.AttireCollected["Tab_b_helmet_10101"])
	}
	// 连用 5：行里只剩 2 → 收 2 件后删行；OWN=3；一个消息只落一次档。
	frames = attireFramesOf(t, pl, func() { s.handleUseItem(pl, useMsg(2, 26, 5)) })
	assertJM(t, frames, "bag- | bag- | op13 | op13 | m1(i:2,s:86318,s:Tab_b_helmet_10101)")
	if len(st.BagItems) != 1 || st.AttireCollected["Tab_b_helmet_10101"] != 3 || saves != 2 {
		t.Fatalf("连用后：bag=%+v own=%d saves=%d", st.BagItems, st.AttireCollected["Tab_b_helmet_10101"], saves)
	}
	// 行没了：无行零应答。
	if got := attireFramesOf(t, pl, func() { s.handleUseItem(pl, useMsg(2, 26, 1)) }); len(got) != 0 || saves != 2 {
		t.Fatalf("无行应零应答：%v saves=%d", jmText(t, got), saves)
	}
}

// 行余量 0（存档不该有的形态）：收藏落账什么都不做——不扣件、不记账、不发帧、不落档。
func TestAttireCollectZeroAmountRow(t *testing.T) {
	s, pl := attireFixture(t)
	st := &pl.roleState
	st.AttireCollected = nil
	st.BagItems = []rolestate.BagItem{collectRow(1, 26, "Tab_b_cloth0001", 0, 201)}
	saves := 0
	prev := roleSaveObserver
	roleSaveObserver = func([]byte) { saves++ }
	t.Cleanup(func() { roleSaveObserver = prev })
	if got := attireFramesOf(t, pl, func() { s.dispatchCustom(pl, collectMsg(2, 26)) }); len(got) != 0 || saves != 0 ||
		len(st.AttireCollected) != 0 || len(st.BagItems) != 1 {
		t.Fatalf("余量 0 的行应什么都不做：frames=%v saves=%d collected=%v bag=%+v",
			jmText(t, got), saves, st.AttireCollected, st.BagItems)
	}
}

// 真收藏记账下 692 与 GM bind 只认收藏过的图纸：未收藏 → 零应答不动件（GM 报「未收藏」）；
// 收藏过的同一张绑得上；已绑着的件不因后来记账变化掉图纸，解绑照常（不看收藏）。
func TestAttireBindRequiresCollected(t *testing.T) {
	s, pl := attireFixture(t)
	st := &pl.roleState
	st.AttireCollected = map[string]int32{"Tab_b_cloth0001": 1} // 只有衣图纸收藏过
	frames := attireFramesOf(t, pl, func() { s.handleAttireEquipBlend(pl, attireMsg(692, 0, "Tab_b_helmet0001,u-hat")) })
	if len(frames) != 0 || st.Equips[1].Blend != "" {
		t.Fatalf("未收藏的图纸不应绑上：%v %q", jmText(t, frames), st.Equips[1].Blend)
	}
	frames = attireFramesOf(t, pl, func() { s.handleAttireEquipBlend(pl, attireMsg(692, 0, "Tab_b_cloth0001,u-cloth")) })
	if st.Equips[0].Blend != "Tab_b_cloth0001" || frameIndexOfCustom(frames, 377) < 0 {
		t.Fatalf("收藏过的图纸应绑上：%q %v", st.Equips[0].Blend, jmText(t, frames))
	}
	// 一对有效（衣，值没变）+ 一对未收藏（帽）：帽不动，整单仍回 377（与其它校验不过的同方言）。
	frames = attireFramesOf(t, pl, func() {
		s.handleAttireEquipBlend(pl, attireMsg(692, 0, "Tab_b_cloth0001,u-cloth,Tab_b_helmet0001,u-hat"))
	})
	if st.Equips[1].Blend != "" || frameIndexOfCustom(frames, 377) < 0 {
		t.Fatalf("未收藏的一对应跳过：%q %v", st.Equips[1].Blend, jmText(t, frames))
	}
	delete(st.AttireCollected, "Tab_b_cloth0001") // 已绑的不受后来记账影响
	frames = attireFramesOf(t, pl, func() { s.handleAttireEquipBlend(pl, attireMsg(692, 2, ",u-cloth")) })
	if st.Equips[0].Blend != "" || len(attireViewRows(frames)) != 1 {
		t.Fatalf("解绑不看收藏：%q %v", st.Equips[0].Blend, jmText(t, frames))
	}
	nc := &attireGMConn{}
	s.gmAttire(pl, nc, []string{"attire", "lizy86", "bind", "u-hat", "Tab_b_helmet0001"})
	if out := nc.String(); !strings.Contains(out, "未收藏") || st.Equips[1].Blend != "" {
		t.Fatalf("GM bind 同一道闸：out=%s blend=%q", out, st.Equips[1].Blend)
	}
}

// ownRow blend_collect_rec 整推的一行：图纸、OWN、ACTIVE。
type ownRow struct {
	cfg       string
	own, used int32
	active    byte
}

// attireOwnRows 一组帧里 blend_collect_rec（0x11 rec 179）的整推行按行序解析。
func attireOwnRows(t *testing.T, frames [][]byte) []ownRow {
	t.Helper()
	var out []ownRow
	for _, f := range frames {
		if len(f) < 16 || f[0] != 0x11 || binary.LittleEndian.Uint16(f[10:]) != 179 {
			continue
		}
		body := f[16:]
		for rows := int(binary.LittleEndian.Uint16(f[14:])); rows > 0 && len(body) >= 17; rows-- {
			ln := int(binary.LittleEndian.Uint32(body))
			if ln < 1 || len(body) < 4+ln+9 {
				t.Fatalf("整推行残缺：%x", f)
			}
			out = append(out, ownRow{
				cfg:    string(body[4 : 4+ln-1]),
				own:    int32(binary.LittleEndian.Uint32(body[4+ln:])),
				used:   int32(binary.LittleEndian.Uint32(body[4+ln+4:])),
				active: body[4+ln+8],
			})
			body = body[4+ln+9:]
		}
	}
	return out
}

// 登录就绪簇与切图重入的 blend_collect_rec 整推按存档记 OWN：收藏过的行 OWN=件数 / ACTIVE=1，
// 没收藏的行 OWN=0 / ACTIVE=0；行序不变（本性别图纸一张一行）；空存档全 0。存量号（没打
// 记账标记）一律 OWN=1，记过件的按件数。
func TestAttireCollectedPush(t *testing.T) {
	s, pl := attireFixture(t)
	st := &pl.roleState
	check := func(frames [][]byte, where string, want []ownRow) {
		t.Helper()
		got := attireOwnRows(t, frames)
		if len(got) != len(want) {
			t.Fatalf("%s 整推行数=%d, want %d：%+v", where, len(got), len(want), got)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%s 整推第 %d 行=%+v, want %+v（全部 %+v）", where, i, got[i], want[i], got)
			}
		}
	}
	st.AttireCollected = map[string]int32{"Tab_b_cloth0001": 2}
	want := []ownRow{{"Tab_b_cloth0001", 2, 0, 1}, {"Tab_b_helmet0001", 0, 0, 0}, {"Tab_b_shoes0001", 0, 0, 0}}
	frames, err := entergen.ReadyFrames(s.enterContext(pl, false), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	check(frames, "登录", want)
	check(attireFramesOf(t, pl, func() { s.reentryReady(pl, &sceneSwitchState{source: "attire-test"}) }), "切图", want)
	// 记账的号一张没收藏：全 0。
	st.AttireCollected = nil
	want = []ownRow{{"Tab_b_cloth0001", 0, 0, 0}, {"Tab_b_helmet0001", 0, 0, 0}, {"Tab_b_shoes0001", 0, 0, 0}}
	check(attireFramesOf(t, pl, func() { s.reentryReady(pl, &sceneSwitchState{source: "attire-test"}) }), "切图（空存档）", want)
	// 存量号：本性别图纸一律 OWN=1，记过件的按件数（登录与切图同形）。
	st.AttireCollectStrict = false
	st.AttireCollected = map[string]int32{"Tab_b_helmet0001": 2}
	want = []ownRow{{"Tab_b_cloth0001", 1, 0, 1}, {"Tab_b_helmet0001", 2, 0, 1}, {"Tab_b_shoes0001", 1, 0, 1}}
	frames, err = entergen.ReadyFrames(s.enterContext(pl, false), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	check(frames, "登录（存量号）", want)
	check(attireFramesOf(t, pl, func() { s.reentryReady(pl, &sceneSwitchState{source: "attire-test"}) }), "切图（存量号）", want)
}

// GM：collect 记账 + 改格 + 落档（件数可给、只收本号性别的目录内图纸）；grantall 本性别全部
// 收藏到 1（已有的件数不动）并整表重推（倒序清表 + 一张整推）；list 报已收藏张数。
func TestGmAttireCollectGrantAll(t *testing.T) {
	s, pl := attireFixture(t)
	st := &pl.roleState
	st.AttireCollected = nil
	saves := 0
	prev := roleSaveObserver
	roleSaveObserver = func([]byte) { saves++ }
	t.Cleanup(func() { roleSaveObserver = prev })
	nc := &attireGMConn{}
	run := func(args ...string) ([][]byte, string) {
		t.Helper()
		nc.Reset()
		frames := attireFramesOf(t, pl, func() { s.gmAttire(pl, nc, append([]string{"attire", "lizy86"}, args...)) })
		return frames, nc.String()
	}
	frames, out := run("collect", "Tab_b_helmet0001")
	if got := accountGrids(t, frames); len(frames) != 2 || len(got) != 2 || got[0] != (accountGrid{179, 1, 1, 1}) || got[1] != (accountGrid{179, 1, 3, 1}) {
		t.Fatalf("collect 改格帧=%v %+v", jmText(t, frames), got)
	}
	if !strings.Contains(out, "收藏 Tab_b_helmet0001 ×1（OWN=1") || saves != 1 || st.AttireCollected["Tab_b_helmet0001"] != 1 {
		t.Fatalf("collect：out=%s saves=%d own=%v", out, saves, st.AttireCollected)
	}
	frames, out = run("collect", "Tab_b_helmet0001", "4")
	if got := accountGrids(t, frames); got[0].value != 5 || !strings.Contains(out, "OWN=5") || st.AttireCollected["Tab_b_helmet0001"] != 5 {
		t.Fatalf("collect ×4：out=%s frames=%v own=%d", out, jmText(t, frames), st.AttireCollected["Tab_b_helmet0001"])
	}
	// 拒绝面：另一性别的图纸 / 目录外 / 件数不是正整数 / 缺图纸参数——不动不发不存。
	for _, args := range [][]string{
		{"collect", "Tab_g_cloth0001"}, {"collect", "Tab_b_missing"}, {"collect", "Tab_b_helmet0001", "x"},
		{"collect", "Tab_b_helmet0001", "0"}, {"collect"},
	} {
		frames, out = run(args...)
		if len(frames) != 0 || saves != 2 || st.AttireCollected["Tab_b_helmet0001"] != 5 || len(st.AttireCollected) != 1 {
			t.Fatalf("%v 应拒：out=%s frames=%v own=%v saves=%d", args, out, jmText(t, frames), st.AttireCollected, saves)
		}
		if len(args) > 1 && args[1] != "Tab_b_helmet0001" && !strings.Contains(out, "不在目录") {
			t.Fatalf("%v 应回「不在目录」：%s", args, out)
		}
	}
	// 记账的号：只有帽收藏过 → 已收藏 1。
	if _, out = run("list"); !strings.Contains(out, "本性别 3，已收藏 1；按收藏记账") {
		t.Fatalf("记账的号 list=%s", out)
	}
	// grantall：本性别 3 张（帽已有 5 不动）→ 清表 3 帧（行 2/1/0）+ 整推一帧；另一性别不记。
	frames, out = run("grantall")
	var ops []byte
	for _, f := range frames {
		ops = append(ops, f[0])
	}
	if string(ops) != string([]byte{0x12, 0x12, 0x12, 0x11}) || !strings.Contains(out, "本性别图纸 3 张，新收藏 2 张") || saves != 3 {
		t.Fatalf("grantall：ops=%x out=%s saves=%d", ops, out, saves)
	}
	for i, wantRow := range []uint16{2, 1, 0} {
		if binary.LittleEndian.Uint16(frames[i][12:]) != wantRow {
			t.Fatalf("清表帧 %d 行号=%d, want %d", i, binary.LittleEndian.Uint16(frames[i][12:]), wantRow)
		}
	}
	want := []ownRow{{"Tab_b_cloth0001", 1, 0, 1}, {"Tab_b_helmet0001", 5, 0, 1}, {"Tab_b_shoes0001", 1, 0, 1}}
	if got := attireOwnRows(t, frames); len(got) != 3 {
		t.Fatalf("grantall 整推行=%+v", got)
	} else {
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("grantall 整推行=%+v, want %+v", got, want)
			}
		}
	}
	if st.AttireCollected["Tab_g_cloth0001"] != 0 || attireCollectedCount(s.attireCatalogOf(), st) != 3 {
		t.Fatalf("grantall 后存档=%v", st.AttireCollected)
	}
	// 再来一次：没有新的，照样整表重推。
	if frames, out = run("grantall"); !strings.Contains(out, "新收藏 0 张") || len(frames) != 4 {
		t.Fatalf("重复 grantall：out=%s frames=%d", out, len(frames))
	}
	if _, out = run("list"); !strings.Contains(out, "图纸 5 张（本性别 3，已收藏 3；按收藏记账）") {
		t.Fatalf("list=%s", out)
	}
	// 存量号：没记过件的也算已收藏（本性别全部），list 报存量号口径。
	st.AttireCollected, st.AttireCollectStrict = nil, false
	if _, out = run("list"); !strings.Contains(out, "已收藏 3；存量号·全部视为已收藏") {
		t.Fatalf("存量号 list=%s", out)
	}
	if bytes.Contains(nc.Bytes(), []byte("grantall")) { // usage 行带新子命令
		t.Fatal("usage 不该在 list 输出里")
	}
}

// 存档往返：收藏件数随档走，键名 attireCollected；没有收藏的档不带这个键。
func TestAttireCollectedStateRoundTrip(t *testing.T) {
	st := rolestate.RoleState{Sex: 2, AttireCollected: map[string]int32{"Tab_g_cloth0001": 3}}
	raw, err := rolestate.MarshalRoleState(st)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(raw, `"attireCollected":{"Tab_g_cloth0001":3}`) {
		t.Fatalf("键名应稳定（attireCollected）：%s", raw)
	}
	back, err := rolestate.UnmarshalRoleState(raw)
	if err != nil || back.AttireCollected["Tab_g_cloth0001"] != 3 {
		t.Fatalf("往返后：%v %v", err, back.AttireCollected)
	}
	if raw, err = rolestate.MarshalRoleState(rolestate.RoleState{Sex: 1}); err != nil || strings.Contains(raw, "attireCollected") {
		t.Fatalf("没收藏的档不应带键：%v %s", err, raw)
	}
}

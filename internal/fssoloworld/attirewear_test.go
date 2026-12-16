package fssoloworld

// attirewear_test.go 收藏即用（attireCollectWear）与存量号口径（2026-12-17 真机订正）：
// 右键收藏的图纸用到它部位上穿戴着的那件——与 692 保存同一条绑定链（校验、重推纸娃娃行、
// 外观整刷、落档），梳妆阁下方「图纸」行才列出这张；该部位没穿件 / 穿的是时装 / 校验不过
// → 只收藏；本来就绑着这张 → 值没变不重推；msg31 入口同样。存量号：整推一律 OWN=1（记过
// 件的按件数）、没记过件的图纸照绑、收藏后改格不掉、GM list 报存量号口径。

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// assertWornRow 纸娃娃行帧带 ReplaceID=cfg（窄串）与 ReplacePack=art（外观包节号）。
func assertWornRow(t *testing.T, frame []byte, cfg string, art uint32) {
	t.Helper()
	replaceID, _ := clientdata.PlayerProperty("ReplaceID")
	replacePack, _ := clientdata.PlayerProperty("ReplacePack")
	needle := binary.LittleEndian.AppendUint16(nil, uint16(replaceID.Index))
	needle = binary.LittleEndian.AppendUint32(needle, uint32(len(cfg)+1))
	if !bytes.Contains(frame, append(needle, cfg...)) {
		t.Fatalf("纸娃娃行应带 ReplaceID=%s：%x", cfg, frame)
	}
	if !bytes.Contains(frame, binary.LittleEndian.AppendUint32(binary.LittleEndian.AppendUint16(nil, uint16(replacePack.Index)), art)) {
		t.Fatalf("纸娃娃行应带 ReplacePack=%d：%x", art, frame)
	}
}

func TestAttireCollectWearsBlueprint(t *testing.T) {
	s, pl := attireFixture(t)
	st := &pl.roleState
	saves := 0
	prev := roleSaveObserver
	roleSaveObserver = func([]byte) { saves++ }
	t.Cleanup(func() { roleSaveObserver = prev })
	st.BagItems = []rolestate.BagItem{
		collectRow(1, 26, "Tab_b_cloth0001", 2, 201),
		collectRow(1, 27, "Tab_b_helmet0001", 1, 202),
	}
	collect := func(slot int32) [][]byte {
		return attireFramesOf(t, pl, func() { s.dispatchCustom(pl, collectMsg(2, slot)) })
	}

	// 衣图纸用到身上的衣：扣件三元组 + 改格两帧 + 衣行重推（0x19 清槽 + 纸娃娃行）+ 外观 +
	// 提示；落档一次（attireCommit 那一次，不重复落）。
	got := collect(26)
	assertJMPrefix(t, got, "bag- | row2/26 | bag- | op13 | op13 | bag- | row1/3")
	if len(got) != 9 || got[7][0] != 0x10 {
		t.Fatalf("帧数 / 帧型：%d %v", len(got), jmText(t, got))
	}
	assertWornRow(t, got[6], "Tab_b_cloth0001", 1401)
	if !bytes.Contains(got[7], []byte(attireClothModel)) {
		t.Fatalf("外观帧应带图纸衣模型：%x", got[7])
	}
	assertJM(t, got[8:], "m1(i:2,s:86318,s:Tab_b_cloth0001)")
	if st.Equips[0].Blend != "Tab_b_cloth0001" || st.Equips[1].Blend != "" || saves != 1 ||
		st.AttireCollected["Tab_b_cloth0001"] != 2 {
		t.Fatalf("用到件上后：blend=%q/%q saves=%d own=%v", st.Equips[0].Blend, st.Equips[1].Blend, saves, st.AttireCollected)
	}
	// 同一张再收：件上值没变 → 不重推不刷外观；记账（OWN=3）+ 提示 + 落档照常。
	got = collect(26)
	assertJM(t, got, "bag- | bag- | op13 | op13 | m1(i:2,s:86318,s:Tab_b_cloth0001)")
	if grids := accountGrids(t, got); len(grids) != 2 || grids[0].value != 3 || saves != 2 {
		t.Fatalf("再收同一张：grids=%+v saves=%d", grids, saves)
	}
	// 帽图纸用到身上的帽（单件＝删行对，共 8 帧）。
	got = collect(27)
	assertJMPrefix(t, got, "bag- | bag- | op13 | op13 | bag- | row1/1")
	if len(got) != 8 || !bytes.Contains(got[6], []byte(attireHatModel)) || st.Equips[1].Blend != "Tab_b_helmet0001" || saves != 3 {
		t.Fatalf("帽图纸应用到帽上：blend=%q saves=%d frames=%v", st.Equips[1].Blend, saves, jmText(t, got))
	}
	assertWornRow(t, got[5], "Tab_b_helmet0001", 1304)
	assertJM(t, got[7:], "m1(i:2,s:86318,s:Tab_b_helmet0001)")
	// 该部位没穿件：只收藏。
	st.Equips = st.Equips[:1]
	st.BagItems = []rolestate.BagItem{collectRow(1, 28, "Tab_b_helmet0001", 1, 203)}
	got = collect(28)
	assertJM(t, got, "bag- | bag- | op13 | op13 | m1(i:2,s:86318,s:Tab_b_helmet0001)")
	if saves != 4 || st.AttireCollected["Tab_b_helmet0001"] != 3 { // 夹具 1 + 帽上那次 1 + 这次 1
		t.Fatalf("部位没穿件只收藏：saves=%d own=%d", saves, st.AttireCollected["Tab_b_helmet0001"])
	}
	// 部位上穿的是时装（客户端纸娃娃行滤掉）：只收藏，不动件。
	st.Equips = []rolestate.EquipItem{{Slot: entergen.EquipSlotCloth, ConfigID: "festival_cloth_b01", EquipType: "FashionCoat", ItemType: 141, Seq: 104, UID: "u-fashion"}}
	st.BagItems = []rolestate.BagItem{collectRow(1, 29, "Tab_b_cloth0001", 1, 204)}
	got = collect(29)
	assertJM(t, got, "bag- | bag- | op13 | op13 | m1(i:2,s:86318,s:Tab_b_cloth0001)")
	if st.Equips[0].Blend != "" || saves != 5 {
		t.Fatalf("时装件不该被用上：blend=%q saves=%d", st.Equips[0].Blend, saves)
	}
	// 件在、图纸校验不过（外观包不在 itemartstatic 里的鞋图纸）：只收藏。
	st.Equips = append(st.Equips, rolestate.EquipItem{Slot: entergen.EquipSlotShoes, ConfigID: "shoes_b0001", EquipType: "Shoes", ItemType: 143, Seq: 105, UID: "u-shoes"})
	st.BagItems = []rolestate.BagItem{collectRow(1, 30, "Tab_b_shoes0001", 1, 205)}
	got = collect(30)
	assertJM(t, got, "bag- | bag- | op13 | op13 | m1(i:2,s:86318,s:Tab_b_shoes0001)")
	if st.Equips[1].Blend != "" || saves != 6 || st.AttireCollected["Tab_b_shoes0001"] != 2 {
		t.Fatalf("校验不过只收藏：blend=%q saves=%d own=%d", st.Equips[1].Blend, saves, st.AttireCollected["Tab_b_shoes0001"])
	}
}

// msg31 入口（新背包右键）同样把图纸用到件上。
func TestAttireCollectViaUseItem31Wears(t *testing.T) {
	s, pl, _ := attireRealBlueprintFixture(t)
	st := &pl.roleState
	st.Equips = []rolestate.EquipItem{{Slot: entergen.EquipSlotHat, ConfigID: "helmet_daxia_30301", EquipType: "Hat", ItemType: 140, Seq: 102, UID: "u-hat"}}
	st.BagItems = []rolestate.BagItem{collectRow(1, 26, "Tab_b_helmet_10101", 2, 201)}
	got := attireFramesOf(t, pl, func() { s.handleUseItem(pl, useMsg(2, 26, 1)) })
	assertJMPrefix(t, got, "bag- | row2/26 | bag- | op13 | op13 | bag- | row1/1")
	if len(got) != 9 || st.Equips[0].Blend != "Tab_b_helmet_10101" {
		t.Fatalf("msg31 收藏应把图纸用到帽上：blend=%q frames=%v", st.Equips[0].Blend, jmText(t, got))
	}
	assertWornRow(t, got[6], "Tab_b_helmet_10101", 1304)
	assertJM(t, got[8:], "m1(i:2,s:86318,s:Tab_b_helmet_10101)")
}

// 存量号（建号时没有记账标记——2026-12-16 之前全解锁、档里没有收藏件数）：登录 / 切图整推
// 本性别图纸一律 OWN=1 / ACTIVE=1；没记过件的图纸 692 照绑；收藏后件数记进存档、改格
// OWN＝max(1, 件数)，不会因为改了记账把「已收藏」显示成「未收集」；GM list 报存量号口径。
func TestAttireLegacyAccountStaysCollected(t *testing.T) {
	s, pl := attireFixture(t)
	st := &pl.roleState
	st.AttireCollectStrict = false
	st.AttireCollected = nil
	want := []ownRow{{"Tab_b_cloth0001", 1, 0, 1}, {"Tab_b_helmet0001", 1, 0, 1}, {"Tab_b_shoes0001", 1, 0, 1}}
	check := func(frames [][]byte, where string) {
		t.Helper()
		got := attireOwnRows(t, frames)
		if len(got) != len(want) {
			t.Fatalf("%s 整推行数=%d：%+v", where, len(got), got)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%s 整推第 %d 行=%+v, want %+v（全部 %+v）", where, i, got[i], want[i], got)
			}
		}
	}
	frames, err := entergen.ReadyFrames(s.enterContext(pl, false), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	check(frames, "登录（存量号）")
	check(attireFramesOf(t, pl, func() { s.reentryReady(pl, &sceneSwitchState{source: "attire-test"}) }), "切图（存量号）")
	// 没记过件的图纸照绑（与 12-16 之前一样）。
	frames = attireFramesOf(t, pl, func() { s.handleAttireEquipBlend(pl, attireMsg(692, 0, "Tab_b_cloth0001,u-cloth")) })
	if st.Equips[0].Blend != "Tab_b_cloth0001" || frameIndexOfCustom(frames, 377) < 0 {
		t.Fatalf("存量号没记过件的图纸应绑上：%q %v", st.Equips[0].Blend, jmText(t, frames))
	}
	// 收藏帽图纸 ×2：第一次 OWN=1、第二次 OWN=2（记了 2 件）；顺带用到帽上。
	st.BagItems = []rolestate.BagItem{collectRow(1, 26, "Tab_b_helmet0001", 2, 201)}
	for i, wantRow := range []ownRow{{"Tab_b_helmet0001", 1, 0, 1}, {"Tab_b_helmet0001", 2, 0, 1}} {
		got := attireFramesOf(t, pl, func() { s.dispatchCustom(pl, collectMsg(2, 26)) })
		grids := accountGrids(t, got)
		if len(grids) != 2 || grids[0] != (accountGrid{179, 1, 1, uint32(wantRow.own)}) || grids[1] != (accountGrid{179, 1, 3, 1}) {
			t.Fatalf("存量号第 %d 次收藏改格帧=%+v, want OWN=%d", i+1, grids, wantRow.own)
		}
		if st.AttireOwned("Tab_b_helmet0001") != wantRow.own || st.AttireOwned("Tab_b_shoes0001") != 1 {
			t.Fatalf("存量号收藏件数=%d / 没记过的=%d", st.AttireOwned("Tab_b_helmet0001"), st.AttireOwned("Tab_b_shoes0001"))
		}
	}
	if st.Equips[1].Blend != "Tab_b_helmet0001" {
		t.Fatalf("存量号收藏即用同样生效：%q", st.Equips[1].Blend)
	}
	nc := &attireGMConn{}
	s.gmAttire(pl, nc, []string{"attire", "lizy86", "list"})
	if out := nc.String(); !strings.Contains(out, "本性别 3，已收藏 3；存量号·全部视为已收藏") {
		t.Fatalf("存量号 list=%s", out)
	}
}

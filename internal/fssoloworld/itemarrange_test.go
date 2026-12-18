package fssoloworld

// itemarrange_test.go msg36 整理背包：官服原始帧逐字节对拍（资料\队伍.pcapng，
// 端口 7073；tools/pcapdump → 解帧）。官服的落位次序按内部键排、复现不了，
// 这里对拍的是帧形与帧序（并堆三帧 / 0x2B 交换），以及净效果（并堆后压紧）。

import (
	"bytes"
	"fmt"
	"slices"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// 官服并堆帧（#3 @+216.532）：6 格 itm_neixiu_07 x1 并 16 / 17 / 18 格各 x1。
// 每并一行三帧：目标行 Amount → 删源行 → 视图 0 行 Amount=0（官服怪帧，照发）。
const (
	officialArrangeAmount2  = "1001020000000600000001006d0702000000"
	officialArrangeAmount3  = "1001020000000600000001006d0703000000"
	officialArrangeAmount4  = "1001020000000600000001006d0704000000"
	officialArrangeRemove16 = "1902001000"
	officialArrangeRemove17 = "1902001100"
	officialArrangeRemove18 = "1902001200"
	officialArrangeZero     = "1001020000000000000001006d0700000000"
)

func arrangeMsg(view, begin, end int32) entergen.CustomInbound {
	return customMsg(36, customInt(view), customInt(begin), customInt(end))
}

// joined 帧序列首尾相接（整段按字节对拍用）。
func joined(frames [][]byte) []byte {
	var out []byte
	for _, frame := range frames {
		out = append(out, frame...)
	}
	return out
}

// arrangeFiller 道具页上指定格各一行互不相同的件（并堆不会碰它们）。
func arrangeFiller(slots ...int) []rolestate.BagItem {
	var items []rolestate.BagItem
	for _, slot := range slots {
		items = append(items, rolestate.BagItem{Slot: slot, ConfigID: fmt.Sprintf("filler_%02d", slot), ItemType: 1, ViewID: 1, Amount: 1, Seq: int64(slot)})
	}
	return items
}

// arrangeStack itm_neixiu_07 一行（官服 #3 的可并物，上限 500）。
func arrangeStack(slot, amount int) rolestate.BagItem {
	return rolestate.BagItem{Slot: slot, ConfigID: "itm_neixiu_07", ItemType: 2082, ViewID: 1, Amount: amount, MaxAmount: 500, Seq: int64(100 + slot)}
}

// TestArrangeItemMergesLikeOfficial m36 [36,2,1,1024]：三行同 configID 并进最小格
// 那一行，帧与官服逐字节一致；空洞只在尾部，不发 0x2B（官服那次的 9 格是个
// 看不见的幽灵行、并完同样不发挪位帧；本仓没有幽灵行，用 1..14 连续布局对拍）。
// 目标行照官服是已绑行（BindStatus=1）、源行未绑：未绑并进已绑照并。
func TestArrangeItemMergesLikeOfficial(t *testing.T) {
	s := newNpcTestServer(t)
	frames := captureFrames(t)
	pl := equipTestPlayer()
	target := arrangeStack(6, 1)
	target.Bind = 1
	pl.roleState.BagItems = append(arrangeFiller(1, 2, 3, 4, 5, 7, 8, 9, 10, 11, 12, 13, 14),
		target, arrangeStack(16, 1), arrangeStack(17, 1), arrangeStack(18, 1))

	s.dispatchCustom(pl, arrangeMsg(2, 1, 1024)) // 走分发入口，连常量与 case 一起盖住

	want := [][]byte{
		mustHex(t, officialArrangeAmount2), mustHex(t, officialArrangeRemove16), mustHex(t, officialArrangeZero),
		mustHex(t, officialArrangeAmount3), mustHex(t, officialArrangeRemove17), mustHex(t, officialArrangeZero),
		mustHex(t, officialArrangeAmount4), mustHex(t, officialArrangeRemove18), mustHex(t, officialArrangeZero),
	}
	if len(*frames) != len(want) {
		t.Fatalf("帧数 %d，want %d：% x", len(*frames), len(want), *frames)
	}
	for i := range want {
		if !bytes.Equal((*frames)[i], want[i]) {
			t.Fatalf("第 %d 帧 = % x，want % x", i, (*frames)[i], want[i])
		}
	}
	if got := rowsOf(pl, "itm_neixiu_07"); len(got) != 1 || got[0].Slot != 6 || got[0].Amount != 4 || got[0].Bind != 1 {
		t.Errorf("并堆后应只剩 6 格已绑的一行 x4: %+v", got)
	}
	if len(pl.roleState.BagItems) != 14 {
		t.Errorf("并入的三行应剔除，剩 14 行（13 件 + 并成的堆），实得 %d", len(pl.roleState.BagItems))
	}
}

// TestArrangeItemCompactsLikeOfficial 抓包 #4：7 格用空后整理，8..14 依次前移
// 一格——0x2B 序列与官服一致。
func TestArrangeItemCompactsLikeOfficial(t *testing.T) {
	s := newNpcTestServer(t)
	frames := captureFrames(t)
	pl := equipTestPlayer()
	pl.roleState.BagItems = append(arrangeFiller(1, 2, 3, 4, 5, 7, 8, 9, 10, 11, 12, 13, 14), arrangeStack(6, 4))
	pl.roleState.BagItems = slices.DeleteFunc(pl.roleState.BagItems, func(item rolestate.BagItem) bool { return item.Slot == 7 })

	s.handleArrangeItem(pl, arrangeMsg(2, 1, 1024))

	want := "2b0200080007002b0200090008002b02000a0009002b02000b000a002b02000c000b002b02000d000c002b02000e000d00"
	if got := joined(*frames); !bytes.Equal(got, mustHex(t, want)) {
		t.Fatalf("0x2B 序列 = % x\nwant % x", got, mustHex(t, want))
	}
	slots := make([]int, 0, len(pl.roleState.BagItems))
	for _, item := range pl.roleState.BagItems {
		slots = append(slots, item.Slot)
	}
	slices.Sort(slots)
	for i, slot := range slots {
		if slot != i+1 {
			t.Fatalf("整理后应占满 1..%d，实得 %v", len(slots), slots)
		}
	}
}

// TestArrangeItemGuards 不并的几样（装备逐件成行 / 目标行吞不下）；范围外的行
// 不动；没东西可整理零应答；未受理的视图零应答。
func TestArrangeItemGuards(t *testing.T) {
	s := newNpcTestServer(t)
	frames := captureFrames(t)
	pl := equipTestPlayer()
	treasure := func(slot int, uid string) rolestate.BagItem {
		return rolestate.BagItem{Slot: slot, ConfigID: "treasure_31111", ItemType: 146, EquipType: "Treasure",
			ViewID: 1, Amount: 1, MaxAmount: 2, UID: uid}
	}
	pl.roleState.BagItems = []rolestate.BagItem{
		treasure(3, "T-3"), treasure(9, "T-9"),
		{Slot: 5, ConfigID: "yaopin_00100", ViewID: 1, Amount: 490, MaxAmount: 500, UID: "Y-1"},
		{Slot: 12, ConfigID: "yaopin_00100", ViewID: 1, Amount: 20, MaxAmount: 500, UID: "Y-2"},
	}
	slotOf := func(uid string) int {
		for _, item := range pl.roleState.BagItems {
			if item.UID == uid {
				return item.Slot
			}
		}
		return -1
	}
	s.handleArrangeItem(pl, arrangeMsg(2, 1, 1024))
	// 两件宝物、两行药各自成行（490+20 超上限）；按格序压到 1..4。
	if len(pl.roleState.BagItems) != 4 {
		t.Fatalf("不应并堆: %+v", pl.roleState.BagItems)
	}
	for uid, want := range map[string]int{"T-3": 1, "Y-1": 2, "T-9": 3, "Y-2": 4} {
		if got := slotOf(uid); got != want {
			t.Errorf("%s 落在 %d 格，want %d", uid, got, want)
		}
	}
	if got := opOf(*frames); !bytes.Equal(got, []byte{0x2B, 0x2B, 0x2B, 0x2B}) {
		t.Errorf("应只发四条 0x2B，实得 % x", got)
	}

	// 重排成「范围外有空洞」：5 格空、12 格有行；范围 [5, 90] 只把 12 格那行
	// 挪到 5 格，前四格不动。
	*frames = nil
	for i := range pl.roleState.BagItems {
		if pl.roleState.BagItems[i].UID == "Y-2" {
			pl.roleState.BagItems[i].Slot = 12
		}
	}
	s.handleArrangeItem(pl, arrangeMsg(2, 5, 90))
	if len(*frames) != 1 || !bytes.Equal((*frames)[0], mustHex(t, "2b02000c000500")) {
		t.Errorf("范围 [5,90] 应只发 12→5 一条 0x2B，实得 % x", *frames)
	}
	if got := slotOf("Y-2"); got != 5 {
		t.Errorf("12 格那行应落到 5 格，实得 %d", got)
	}

	// 整页范围：5 格那行补进 4 格的空洞；再来一次已压紧，零应答。
	*frames = nil
	s.handleArrangeItem(pl, arrangeMsg(2, 1, 1024))
	if len(*frames) != 1 || !bytes.Equal((*frames)[0], mustHex(t, "2b020005000400")) {
		t.Errorf("整页范围应只发 5→4 一条 0x2B，实得 % x", *frames)
	}
	// 已压紧零应答；扩展页 / 掉落箱不受理。
	*frames = nil
	s.handleArrangeItem(pl, arrangeMsg(2, 1, 1024))
	s.handleArrangeItem(pl, arrangeMsg(3, 1, 1024))
	s.handleArrangeItem(pl, arrangeMsg(80, 1, 1024))
	if len(*frames) != 0 {
		t.Errorf("已压紧 / 未受理的视图应零应答，实发 %d 帧：% x", len(*frames), *frames)
	}
}

// TestArrangeItemMergeThenCompact 并堆之后接着压紧（压紧在剔除并入的行之后重取
// 行表）。目标行吞不下的（490+20 超上限 500）后面那行自己当目标行。
func TestArrangeItemMergeThenCompact(t *testing.T) {
	s := newNpcTestServer(t)
	frames := captureFrames(t)
	pl := equipTestPlayer()
	pl.roleState.BagItems = []rolestate.BagItem{arrangeStack(2, 10), arrangeStack(5, 10), arrangeFiller(8)[0]}

	s.handleArrangeItem(pl, arrangeMsg(2, 1, 1024))

	want := mustHex(t, "1001020000000200000001006d07140000001902000500"+officialArrangeZero+
		"2b0200020001002b020008000200")
	if got := joined(*frames); !bytes.Equal(got, want) {
		t.Fatalf("并堆后压紧 = % x\nwant % x", got, want)
	}
	if rows := pl.roleState.BagItems; len(rows) != 2 || rows[0].Slot != 1 || rows[0].Amount != 20 || rows[1].Slot != 2 {
		t.Errorf("应剩 1 格一堆 x20 + 2 格一行: %+v", rows)
	}

	*frames = nil
	pl.roleState.BagItems = []rolestate.BagItem{arrangeStack(2, 490), arrangeStack(5, 20), arrangeStack(9, 20)}
	s.handleArrangeItem(pl, arrangeMsg(2, 1, 1024))

	want = mustHex(t, "1001020000000500000001006d07280000001902000900"+officialArrangeZero+
		"2b0200020001002b020005000200")
	if got := joined(*frames); !bytes.Equal(got, want) {
		t.Fatalf("满行不并、后行自成目标 = % x\nwant % x", got, want)
	}
	if rows := rowsOf(pl, "itm_neixiu_07"); len(rows) != 2 || rows[0].Slot != 1 || rows[0].Amount != 490 ||
		rows[1].Slot != 2 || rows[1].Amount != 40 {
		t.Errorf("应剩 490 + 40 两行: %+v", rows)
	}
}

// TestArrangeItemKeepsBoundStackApart 已绑的行不并进未绑行（绑定位记在行上，并过去
// 就丢了）；两行各自压紧。
func TestArrangeItemKeepsBoundStackApart(t *testing.T) {
	s := newNpcTestServer(t)
	frames := captureFrames(t)
	pl := equipTestPlayer()
	bound := arrangeStack(9, 10)
	bound.Bind = 1
	pl.roleState.BagItems = []rolestate.BagItem{arrangeStack(3, 10), bound}

	s.handleArrangeItem(pl, arrangeMsg(2, 1, 1024))

	if want := mustHex(t, "2b0200030001002b020009000200"); !bytes.Equal(joined(*frames), want) {
		t.Fatalf("只应压紧、不该并堆: % x\nwant % x", joined(*frames), want)
	}
	rows := rowsOf(pl, "itm_neixiu_07")
	if len(rows) != 2 || rows[0].Slot != 1 || rows[0].Bind != 0 || rows[1].Slot != 2 || rows[1].Bind != 1 ||
		rows[0].Amount != 10 || rows[1].Amount != 10 {
		t.Errorf("两行应各自保留、绑定位不变: %+v", rows)
	}
}

// TestArrangeItemIgnoredDuringItemUseFlow 读条中整理：零应答、格位不动。读条期间那一行还在
// 背包里（读完才落定，扣件在读条结束段、按 Seq 重定位到行当下的格号），整理闸照旧关着
// ——读条中格位不动，客户端行锁（LockStatus=1）指着的那一行不会被挪走；闸放开后 5 格那行
// 才补进 3 格的空洞。
func TestArrangeItemIgnoredDuringItemUseFlow(t *testing.T) {
	useItemProduct(t)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	st.BagItems = []rolestate.BagItem{
		{Slot: 1, ConfigID: "filler_a", ItemType: 1, ViewID: 1, Amount: 1, MaxAmount: 1, Seq: 10},
		{Slot: 2, ConfigID: "filler_b", ItemType: 1, ViewID: 1, Amount: 1, MaxAmount: 1, Seq: 11},
		{Slot: 3, ConfigID: "money_bag", ItemType: 37, ViewID: 1, Amount: 1, MaxAmount: 1, Seq: 1},
		{Slot: 5, ConfigID: "inst_money", ItemType: 37, ViewID: 1, Amount: 2, Seq: 2},
	}
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	f.take()

	f.s.dispatchCustom(f.pl, arrangeMsg(2, 1, 1024))
	if extra := f.take(); len(extra) != 0 || len(st.BagItems) != 4 || st.BagItems[2].Slot != 3 || st.BagItems[3].Slot != 5 {
		t.Fatalf("读条中整理应零应答、不挪行: frames=% x rows=%+v", extra, st.BagItems)
	}
	f.finish(t)
	if tail := joined(f.take()); !bytes.Contains(tail, mustHex(t, "1902000300")) || len(st.BagItems) != 3 {
		t.Fatalf("读条收尾应扣掉钱袋（原来的 3 格上）: % x rows=%+v", tail, st.BagItems)
	}

	// 读条结束闸放开：5 格那行补进 3 格的空洞。
	f.s.dispatchCustom(f.pl, arrangeMsg(2, 1, 1024))
	if got := f.take(); len(got) != 1 || !bytes.Equal(got[0], mustHex(t, "2b020005000300")) {
		t.Fatalf("读条结束后整理应只发 5→3 一条 0x2B: % x", got)
	}
}

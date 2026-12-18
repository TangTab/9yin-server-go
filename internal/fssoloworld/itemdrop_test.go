package fssoloworld

// itemdrop_test.go msg34 丢弃/删除道具受理链测试：单件删行对（官服扣件
// 方言）、count=0 整组、部分丢弃减堆三元组、装备页、拒绝面（非背包页/
// 空格/超量/畸形/LogicPack CantDelete）、分发接线。

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

func dropMsg(view, slot, count int32) entergen.CustomInbound {
	return entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: 34}, {Type: 2, Int32: view}, {Type: 2, Int32: slot}, {Type: 2, Int32: count},
	}}
}

// dropItemProduct 微型构建产物（丢弃链用）：可堆叠的散碎银两（可删）、带
// LogicPack CantDelete 的任务物、装备页的木剑。
func dropItemProduct(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("path_config.xml", `<Object><Property ID="1" Type="ItemUse" Path="ItemUse.xml"/></Object>`)
	write("ItemUse.xml", `<Object>
	<Property ID="silver" script="CapitalItem" ItemType="37" ViewID="1" Name="散碎银两" FuncPack="2" CapitalType="1" CapitalValue="50"/>
	<Property ID="quest_mark" script="ToolItem" ItemType="1200" ViewID="1" Name="信物" LogicPack="2"/>
	<Property ID="wood_sword" script="Equipment" ItemType="1" ViewID="2" Name="木剑" EquipType="Weapon"/>
</Object>`)
	write("item_func_static.xml", `<Object><Property ID="2"/></Object>`)
	write("item_logic_pack.xml", `<Object><Property ID="2" CantDelete="1" CantChuck="1"/></Object>`)
	t.Setenv("NINEYIN_ITEM_XML", dir)
	resetItemCatalog()
}

// 整行删净＝删行对（0x19 + 镜像页 174 清位，官服扣件方言 `19 02 00 05 00`）；
// count=0 是整组（网格右键销毁不带数量）；部分丢弃＝减堆三元组；装备页
// （线缆视图 121，镜像 176）同方言。
func TestDeleteItemDropsBagRow(t *testing.T) {
	dropItemProduct(t)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	row := func(slot int, configID string, viewID, amount int, seq int64) rolestate.BagItem {
		return rolestate.BagItem{Slot: slot, ConfigID: configID, ViewID: viewID, Amount: amount, Seq: seq}
	}
	st.BagItems = []rolestate.BagItem{
		row(2, "silver", 1, 5, 1),
		row(5, "silver", 1, 1, 2),
		row(7, "quest_mark", 1, 1, 3),
		row(1, "wood_sword", 2, 1, 4),
	}

	// 单件：删行对，行消失。
	f.s.dispatchCustom(f.pl, dropMsg(2, 5, 1))
	frames := f.take()
	if len(frames) != 2 || !bytes.Equal(frames[0], mustHex(t, officialConsume)) ||
		!bytes.Equal(frames[1], mustHex(t, "19ae000500")) {
		t.Fatalf("单件丢弃帧异常: % x", frames)
	}
	if len(st.BagItems) != 3 || st.BagItems[1].Slot != 7 {
		t.Fatalf("单件丢弃后行状态异常: %+v", st.BagItems)
	}

	// 部分丢弃：减堆三元组（0x19 预清 + 0x18 行 Amount=3 + 0x19 镜像清位）。
	f.s.dispatchCustom(f.pl, dropMsg(2, 2, 2))
	frames = f.take()
	if len(frames) != 3 || frames[0][0] != 0x19 || frames[1][0] != 0x18 || frames[2][0] != 0x19 ||
		!bytes.Equal(frames[2], mustHex(t, "19ae000200")) {
		t.Fatalf("部分丢弃帧异常: % x", frames)
	}
	if !bytes.Contains(frames[1], mustHex(t, "6d0703000000")) {
		t.Errorf("减堆行应携 Amount=3: % x", frames[1])
	}
	if len(st.BagItems) != 3 || st.BagItems[0].Amount != 3 {
		t.Fatalf("部分丢弃后行状态异常: %+v", st.BagItems[0])
	}

	// count=0 整组：余下 3 件全删，删行对。
	f.s.dispatchCustom(f.pl, dropMsg(2, 2, 0))
	frames = f.take()
	if len(frames) != 2 || !bytes.Equal(frames[0], mustHex(t, "1902000200")) ||
		!bytes.Equal(frames[1], mustHex(t, "19ae000200")) {
		t.Fatalf("整组丢弃帧异常: % x", frames)
	}
	if len(st.BagItems) != 2 || st.BagItems[0].ConfigID != "quest_mark" {
		t.Fatalf("整组丢弃后行状态异常: %+v", st.BagItems)
	}

	// 装备页：线缆视图 121 → 镜像 176（0xB0）。
	f.s.dispatchCustom(f.pl, dropMsg(121, 1, 1))
	frames = f.take()
	if len(frames) != 2 || !bytes.Equal(frames[0], mustHex(t, "1979000100")) ||
		!bytes.Equal(frames[1], mustHex(t, "19b0000100")) {
		t.Fatalf("装备页丢弃帧异常: % x", frames)
	}
	if len(st.BagItems) != 1 {
		t.Fatalf("装备页丢弃后行状态异常: %+v", st.BagItems)
	}

	// 拒绝面：不可删除（LogicPack CantDelete）/超量/负数/空格/非背包页/
	// 畸形——零应答、不动状态。
	for _, msg := range []entergen.CustomInbound{
		dropMsg(2, 7, 1), dropMsg(2, 7, 2), dropMsg(2, 7, -1), dropMsg(2, 8, 1),
		dropMsg(999, 7, 1), dropMsg(2, 0, 1), dropMsg(2, 91, 1),
		{Values: []entergen.CustomInboundValue{{Type: 2, Int32: 34}, {Type: 2, Int32: 2}, {Type: 2, Int32: 7}}},
		{Values: []entergen.CustomInboundValue{{Type: 6, Text: "x"}, {Type: 2, Int32: 2}, {Type: 2, Int32: 7}, {Type: 2, Int32: 1}}},
	} {
		f.s.dispatchCustom(f.pl, msg)
	}
	if extra := f.take(); len(extra) != 0 || len(st.BagItems) != 1 || st.BagItems[0].ConfigID != "quest_mark" {
		t.Fatalf("拒绝面应零应答不动状态: frames=%d bag=%+v", len(extra), st.BagItems)
	}

	// 目录外的物品（无模板行）：没有限制记录，照常可删。
	st.BagItems = []rolestate.BagItem{row(3, "unknown_thing", 1, 1, 9)}
	f.s.dispatchCustom(f.pl, dropMsg(2, 3, 1))
	if extra := f.take(); len(extra) != 2 || len(st.BagItems) != 0 {
		t.Fatalf("目录外物品应可删: frames=%d bag=%+v", len(extra), st.BagItems)
	}
}

// 丢弃不读条：使用读条进行中也能丢别的格子（读条那一行的扣件在读条结束段，那之前格子
// 都还在）。
func TestDeleteItemDuringItemUseFlow(t *testing.T) {
	useItemProduct(t)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	st.BagItems = []rolestate.BagItem{
		{Slot: 3, ConfigID: "money_bag", ItemType: 37, ViewID: 1, Amount: 1, MaxAmount: 1, Seq: 1},
		{Slot: 4, ConfigID: "inst_money", ItemType: 37, ViewID: 1, Amount: 2, Seq: 2},
	}
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	if accept := f.take(); len(accept) != 3 || !f.busy() || len(st.BagItems) != 2 {
		t.Fatalf("钱袋受理异常（只起读条，不扣件）: frames=%d busy=%t bag=%+v", len(accept), f.busy(), st.BagItems)
	}
	f.s.dispatchCustom(f.pl, dropMsg(2, 4, 5)) // 超量：拒
	if extra := f.take(); len(extra) != 0 || len(st.BagItems) != 2 {
		t.Fatalf("读条中超量丢弃应拒: frames=%d bag=%+v", len(extra), st.BagItems)
	}
	f.s.dispatchCustom(f.pl, dropMsg(2, 4, 2))
	if extra := f.take(); len(extra) != 2 || len(st.BagItems) != 1 {
		t.Fatalf("读条中丢弃应正常: frames=%d bag=%+v", len(extra), st.BagItems)
	}
	f.finish(t)
	tail := f.take()
	// 收尾三帧 → 碎银帧 → 冷却行（0x11 + 4×0x13）→ 扣件对（扣在读条那一行的 3 格上）。
	if len(tail) != 11 || !bytes.Equal(tail[0], mustHex(t, officialFlowEnd)) ||
		!bytes.Equal(tail[len(tail)-2], mustHex(t, "1902000300")) || !bytes.Equal(tail[len(tail)-1], mustHex(t, "19ae000300")) ||
		len(st.BagItems) != 0 {
		t.Fatalf("读条尾段帧数 %d want 11: % x rows=%+v", len(tail), tail, st.BagItems)
	}
}

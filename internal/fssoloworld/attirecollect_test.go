package fssoloworld

// attirecollect_test.go C2S 685 右键换装图纸收藏进梳妆阁（attirecollect.go）：受理与扣件
// 方言（单件删行对 / 堆叠减堆三元组 / 装备页镜像）、改格 + 收藏成功提示尾段、落档在扣件
// 之后、拒绝面（另一性别 / 目录外 / 空格 / 未知页 / 越界 / 畸形 / 角色态未就绪）零应答不动
// 包、性别未填按男、图纸目录缺席、使用绑定件、分发接线。记账与改格内容、msg31 入口、
// 692 未收藏拒、GM 见 attireaccount_test.go。

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// collectMsg [685, view, slot] 线形（客户端 custom_equipblend_collect：两个 nx_int）。
func collectMsg(view, slot int32) entergen.CustomInbound {
	return entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: 685}, {Type: 2, Int32: view}, {Type: 2, Int32: slot},
	}}
}

// collectRow 背包行（page 1＝线缆视图 2 道具页，page 2＝线缆视图 121 装备页）。
func collectRow(page, slot int, configID string, amount int, seq int64) rolestate.BagItem {
	return rolestate.BagItem{Slot: slot, ConfigID: configID, ViewID: page, Amount: amount, Seq: seq}
}

// writeCollectBindTree 带逻辑包的物品微型产物：男衣图纸挂使用绑定（逻辑包 41，与真实
// item_logic_pack.xml 同号），男帽图纸不绑。
func writeCollectBindTree(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"path_config.xml": `<Object><Property ID="1" Type="ItemUse" Path="ItemUse.xml"/></Object>`,
		"ItemUse.xml": `<Object>
<Property ID="Tab_b_cloth0001" script="ToolItem" ItemType="602" ViewID="1" Name="布衣图纸（男）" LogicPack="41" MaxAmount="9"/>
<Property ID="Tab_b_helmet0001" script="ToolItem" ItemType="601" ViewID="1" Name="大侠帽图纸（男）" MaxAmount="9"/>
</Object>`,
		"item_logic_pack.xml": `<Object>
<Property ID="41" BindType="3" SpecialItem="0" CantDepot="0" CantExchange="0" CantDelete="0" CantChuck="0" CantMove="0" CantSell="0" DropRatio="0"/>
</Object>`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("NINEYIN_ITEM_XML", dir)
	resetItemCatalog()
}

// 单件＝删行对（0x19 道具页 + 镜像页 174 清位，与 msg34 / 使用链扣件同方言）；堆叠＝
// 减堆三元组（0x19 预清 + 0x18 余量行 + 0x19 镜像清位）；装备页（线缆视图 121 → 镜像
// 176）同方言。每次受理尾段＝OWN / ACTIVE 两个改格帧（0x13）＋ m1 收藏成功提示。受理一次
// 落一次档，档在扣件之后。
func TestAttireCollectBlueprint(t *testing.T) {
	s, pl := attireFixture(t)
	st := &pl.roleState
	saves := 0
	prev := roleSaveObserver
	roleSaveObserver = func([]byte) { saves++ }
	t.Cleanup(func() { roleSaveObserver = prev })
	st.Equips = nil // 身上不穿件：只看记账帧序（收藏即用见 attirewear_test.go）
	st.BagItems = []rolestate.BagItem{
		collectRow(1, 26, "Tab_b_cloth0001", 1, 201),
		collectRow(1, 27, "Tab_b_helmet0001", 3, 202),
		collectRow(2, 1, "Tab_b_cloth0001", 1, 205),
	}
	// 角色态未就绪（requireRoleState）：不受理。
	pl.haveRoleState = false
	if got := attireFramesOf(t, pl, func() { s.dispatchCustom(pl, collectMsg(2, 26)) }); len(got) != 0 {
		t.Fatalf("角色态未就绪应零应答: %v", jmText(t, got))
	}
	pl.haveRoleState = true

	// 单件：删行对 + 改格两帧 + 提示，行消失，落档一次。
	frames := attireFramesOf(t, pl, func() { s.dispatchCustom(pl, collectMsg(2, 26)) })
	if len(frames) != 5 || !bytes.Equal(frames[0], mustHex(t, "1902001a00")) ||
		!bytes.Equal(frames[1], mustHex(t, "19ae001a00")) {
		t.Fatalf("单件收藏帧异常: %v", jmText(t, frames))
	}
	if len(st.BagItems) != 2 || st.BagItems[0].Slot != 27 || saves != 1 {
		t.Fatalf("单件收藏后: bag=%+v saves=%d", st.BagItems, saves)
	}

	// 堆叠：扣 1 件，余量行 Amount=2。
	frames = attireFramesOf(t, pl, func() { s.dispatchCustom(pl, collectMsg(2, 27)) })
	amount, _ := clientdata.PlayerProperty("Amount")
	needle := binary.LittleEndian.AppendUint32(binary.LittleEndian.AppendUint16(nil, uint16(amount.Index)), 2)
	if len(frames) != 6 || frames[0][0] != 0x19 || frames[1][0] != 0x18 || frames[2][0] != 0x19 ||
		!bytes.Equal(frames[0], mustHex(t, "1902001b00")) || !bytes.Equal(frames[2], mustHex(t, "19ae001b00")) ||
		!bytes.Contains(frames[1], needle) {
		t.Fatalf("堆叠收藏帧异常: %v", jmText(t, frames))
	}
	if row := st.BagItems[0]; row.Amount != 2 || saves != 2 {
		t.Fatalf("堆叠收藏后: row=%+v saves=%d", row, saves)
	}

	// 装备页：线缆视图 121 → 镜像 176（0xB0）。
	frames = attireFramesOf(t, pl, func() { s.dispatchCustom(pl, collectMsg(121, 1)) })
	if len(frames) != 5 || !bytes.Equal(frames[0], mustHex(t, "1979000100")) ||
		!bytes.Equal(frames[1], mustHex(t, "19b0000100")) {
		t.Fatalf("装备页收藏帧异常: % x", frames)
	}
	if len(st.BagItems) != 1 || saves != 3 {
		t.Fatalf("装备页收藏后: bag=%+v saves=%d", st.BagItems, saves)
	}
}

// 拒绝面：另一性别的图纸 / 目录外的件（ItemType 在图纸区间但不是 Tab_ 节）/ 空格 / 未知
// 页 / 越界格 / 参数个数不对 / 视图号不是整数——零应答、不动包、不落档。
func TestAttireCollectBlueprintRejected(t *testing.T) {
	s, pl := attireFixture(t)
	st := &pl.roleState
	saves := 0
	prev := roleSaveObserver
	roleSaveObserver = func([]byte) { saves++ }
	t.Cleanup(func() { roleSaveObserver = prev })
	st.BagItems = []rolestate.BagItem{
		collectRow(1, 25, "Tab_b_cloth0001", 1, 200), // 否则能收的一行：参数畸形的消息打在它上面
		collectRow(1, 26, "Tab_g_cloth0001", 1, 201),
		collectRow(1, 27, "not_blueprint", 1, 202),
		collectRow(1, 28, "tab_b_lower", 1, 203),
		// 格号界外放着行（存档不该有的形态）：界外格号一律不看行。
		collectRow(1, 0, "Tab_b_cloth0001", 1, 204),
		collectRow(1, 91, "Tab_b_cloth0001", 1, 205),
	}
	for _, msg := range []entergen.CustomInbound{
		collectMsg(2, 26), collectMsg(2, 27), collectMsg(2, 28),
		collectMsg(2, 29), collectMsg(999, 25), collectMsg(2, 0), collectMsg(2, 91), collectMsg(2, -1),
		{Values: []entergen.CustomInboundValue{{Type: 2, Int32: 685}, {Type: 2, Int32: 2}}},
		{Values: []entergen.CustomInboundValue{{Type: 2, Int32: 685}, {Type: 2, Int32: 2}, {Type: 2, Int32: 25}, {Type: 2, Int32: 1}}},
		{Values: []entergen.CustomInboundValue{{Type: 2, Int32: 685}, {Type: 6, Text: "2"}, {Type: 2, Int32: 25}}},
	} {
		got := attireFramesOf(t, pl, func() { s.dispatchCustom(pl, msg) })
		if len(got) != 0 {
			t.Fatalf("%v 应零应答: %v", msg.Values, jmText(t, got))
		}
	}
	if len(st.BagItems) != 6 || saves != 0 {
		t.Fatalf("拒绝面应零应答不动包不落档: bag=%+v saves=%d", st.BagItems, saves)
	}
}

// 性别口径与 blend_collect_rec 整推同源：只收本号性别的那一半；性别未填（0）按男。
func TestAttireCollectBlueprintSex(t *testing.T) {
	s, pl := attireFixture(t)
	st := &pl.roleState
	collect := func(view, slot int32) [][]byte {
		return attireFramesOf(t, pl, func() { s.dispatchCustom(pl, collectMsg(view, slot)) })
	}
	// 女号：女图纸收，男图纸拒（身上不穿件：不触发收藏即用）。
	st.Sex = 2
	st.Equips = nil
	st.BagItems = []rolestate.BagItem{
		collectRow(1, 26, "Tab_g_cloth0001", 1, 201),
		collectRow(1, 27, "Tab_b_cloth0001", 1, 202),
	}
	if got := collect(2, 27); len(got) != 0 {
		t.Fatalf("女号收男图纸应零应答: %v", jmText(t, got))
	}
	if got := collect(2, 26); len(got) != 5 || len(st.BagItems) != 1 || st.BagItems[0].ConfigID != "Tab_b_cloth0001" {
		t.Fatalf("女号收女图纸应扣件: frames=%v bag=%+v", jmText(t, got), st.BagItems)
	}
	// 性别未填：按男——男图纸收。
	st.Sex = 0
	if got := collect(2, 27); len(got) != 5 || len(st.BagItems) != 0 {
		t.Fatalf("性别未填应收男图纸: frames=%v bag=%+v", jmText(t, got), st.BagItems)
	}
	// 图纸目录缺席：目录取面按 nil 处理，谁都不收。
	if attireCollectible(nil, 1, "Tab_b_cloth0001") || attireCollectible(nil, 2, "Tab_g_cloth0001") {
		t.Fatal("图纸目录缺席不应受理")
	}
}

// 使用绑定的图纸（逻辑包 BindType=3）：效果落定即绑，行同步帧排在扣件帧之前，余量行的
// 0x18 自带 BindStatus=1；已绑之后再收不重发同步帧；最后一件删行。不绑的图纸没有同步帧。
func TestAttireCollectBlueprintBindOnUse(t *testing.T) {
	s, pl := attireFixture(t)
	writeCollectBindTree(t)
	if got := s.bindTypeOf("Tab_b_cloth0001"); got != bindTypeUse {
		t.Fatalf("夹具 Tab_b_cloth0001 绑定类型 = %d, want 使用绑定 3（物品树没换上？）", got)
	}
	st := &pl.roleState
	st.Equips = nil // 身上不穿件：只看记账帧序
	st.BagItems = []rolestate.BagItem{
		collectRow(1, 26, "Tab_b_cloth0001", 2, 201),
		collectRow(1, 27, "Tab_b_helmet0001", 1, 202),
	}
	// 用玩家自己的下行汇（pl.outSink）接帧，不用进程级的发送观察器——别的用例的真实定时器
	// 漏出来的帧不会落进这里的帧序断言。
	collect := func(slot int32) [][]byte {
		return attireFramesOf(t, pl, func() { s.dispatchCustom(pl, collectMsg(2, slot)) })
	}
	got := collect(26)
	assertJM(t, got, "V2/26{BindStatus=1} | bag- | row2/26 | bag- | op13 | op13 | m1(i:2,s:86318,s:Tab_b_cloth0001)")
	if row := st.BagItems[0]; row.Amount != 1 || row.Bind != 1 {
		t.Fatalf("收藏后应扣 1 件且已绑: %+v", row)
	}
	if value, ok := sentBindStatus(t, got, "Tab_b_cloth0001"); !ok || value != 1 {
		t.Errorf("余量行帧 BindStatus = %d,%t, want 1", value, ok)
	}
	assertJM(t, collect(26), "bag- | bag- | op13 | op13 | m1(i:2,s:86318,s:Tab_b_cloth0001)")
	if got := collect(27); len(got) != 5 || got[0][0] != 0x19 {
		t.Fatalf("不绑的图纸不该有同步帧: %v", jmText(t, got))
	}
	if len(st.BagItems) != 0 {
		t.Fatalf("收完应删行: %+v", st.BagItems)
	}
}

// 落档在扣件之后：档里不该还有收掉的那张（先存一份对照，确认档里本来带着背包行）。
func TestAttireCollectBlueprintSaveAfterConsume(t *testing.T) {
	s, pl := attireFixture(t)
	st := &pl.roleState
	st.BagItems = []rolestate.BagItem{collectRow(1, 26, "Tab_b_cloth0001", 1, 201)}
	st.AttireCollected = nil // 夹具预置的全收藏清掉：档里的收藏件数就这一张
	var payload []byte
	prev := roleSaveObserver
	roleSaveObserver = func(got []byte) { payload = append([]byte(nil), got...) }
	t.Cleanup(func() { roleSaveObserver = prev })
	s.sendRoleSave(pl)
	if !strings.Contains(string(payload), `"bagItems":[{`) || !strings.Contains(string(payload), "Tab_b_cloth0001") {
		t.Fatalf("对照：扣件前的档应带这张图纸: %q", payload[:min(len(payload), 300)])
	}
	s.dispatchCustom(pl, collectMsg(2, 26))
	if payload == nil {
		t.Fatal("收藏应落档")
	}
	// 档里背包不再带着这张图纸（整个背包空了）；收藏件数记在存档里。
	text := string(payload)
	if strings.Contains(text, `"bagItems":[{`) || !strings.Contains(text, `"attireCollected":{"Tab_b_cloth0001":1}`) {
		t.Fatalf("收藏后的档应扣掉图纸行并记收藏件数: %q", payload[:min(len(payload), 400)])
	}
}

package fssoloworld

// attirecopy_test.go C2S 689 梳妆阁拓印（attirecopy.go）：规则表装载（缺表不受理、没写价钱按
// 客户端的 10000）、映射 → 本号性别图纸、件与性别校验、官银 / 凭证两条付费路径的帧序与落账、
// 验资不足 / 放不下整单不动、装备不消耗、越界 / 畸形零应答、分发接线。物品目录是 testdata 的
// 真表：装备 helmet_10101（ItemType 140、NeedSex 2）、pants_g0001（NeedSex 1）、凭证 item_attire_ty。

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// copyMsg [689, "<装备 ConfigID>", num, use_type] 线形（客户端 custom_attire_equip_copy_msg）。
func copyMsg(equip string, num, useType int32) entergen.CustomInbound {
	return entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: 689}, {Type: 6, Text: equip}, {Type: 2, Int32: num}, {Type: 2, Int32: useType},
	}}
}

// copyEquip 背包装备页的一件帽（拓印页只收装备页拖来的帽 / 衣 / 裤 / 鞋）。
func copyEquip(slot int, configID string, seq int64) rolestate.BagItem {
	return rolestate.BagItem{Slot: slot, ConfigID: configID, EquipType: "Hat", ItemType: 140, ViewID: 2, Amount: 1, Seq: seq}
}

// copyEquipWith 同 copyEquip，再由 edit 改几列（绑着的图纸 / 部位与种类）。
func copyEquipWith(slot int, configID string, seq int64, edit func(*rolestate.BagItem)) rolestate.BagItem {
	row := copyEquip(slot, configID, seq)
	edit(&row)
	return row
}

// writeCopyRule 写拓印规则表（夹具的映射）。cost < 0＝不写 [Global]。
//
//	helmet_10101 → 来源 helmet_10101（同名）
//	helmet_10102 → 来源 helmet_10101（不同名：印出的是来源的图纸）
//	helmet_daxia_30301 → 来源 shoes0001（只有男图纸）
//	pants_g0001 → helmet_10101（女裤：男号拓不了）
//	Tab_b_helmet_10101 → helmet_10101（不是帽 / 衣 / 裤 / 鞋）
func writeCopyRule(t *testing.T, root string, cost int) {
	t.Helper()
	lines := []string{
		"[EquipCopyItem]",
		"helmet_10101=helmet_10101",
		"helmet_10102=helmet_10101",
		"helmet_daxia_30301=shoes0001",
		"pants_g0001=helmet_10101",
		"Tab_b_helmet_10101=helmet_10101",
		"",
	}
	if cost >= 0 {
		lines = append([]string{"[Global]", fmt.Sprintf("AttireEquipCopyCost=%d", cost), ""}, lines...)
	}
	path := filepath.Join(root, "share", "rule", "attireequipcopy.ini")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	resetAttireCopyRule()
}

// attireCopyFixture 真图纸夹具（attireRealBlueprintFixture）＋规则表（每张官银 10000）。
func attireCopyFixture(t *testing.T) (*Server, *Player) {
	t.Helper()
	s, pl, root := attireRealBlueprintFixture(t)
	writeCopyRule(t, root, 10000)
	if rule := s.attireCopyRuleOf(); rule == nil || rule.cost != 10000 || rule.items["helmet_10101"] != "helmet_10101" {
		t.Fatalf("拓印规则表=%+v", rule)
	}
	return s, pl
}

// copyOps 一组帧的 op 序（0x1E 记成 E）。
func copyOps(frames [][]byte) string {
	var b strings.Builder
	for _, f := range frames {
		if f[0] == 0x1E {
			b.WriteByte('E')
		} else {
			b.WriteByte(f[0])
		}
	}
	return b.String()
}

// 官银路径：图纸入包行（0x19 预清 + 0x18 行）→ 扣官银 → 官银余额帧 → m1[2,"16597",扣除额]；
// 装备不消耗；落档一次。
func TestAttireEquipCopySilver(t *testing.T) {
	s, pl := attireCopyFixture(t)
	st := &pl.roleState
	st.OfficialSilver = 50000
	st.BagItems = []rolestate.BagItem{copyEquip(1, "helmet_10101", 301)}
	saves := 0
	prev := roleSaveObserver
	roleSaveObserver = func([]byte) { saves++ }
	t.Cleanup(func() { roleSaveObserver = prev })

	frames := attireFramesOf(t, pl, func() { s.dispatchCustom(pl, copyMsg("helmet_10101", 3, 0)) })
	// 入包行三元组（0x19 预清 + 0x18 行 + 0x19 镜像页清位）。
	if ops := copyOps(frames); ops != "\x19\x18\x19\x10E" {
		t.Fatalf("帧序=%q（%v）", ops, jmText(t, frames))
	}
	if !bytes.Contains(frames[1], []byte("Tab_b_helmet_10101")) || len(attireViewRows(frames)) != 1 || attireViewRows(frames)[0] != [2]uint16{2, 1} {
		t.Fatalf("入包行应是道具页第 1 格的图纸：%x", frames[1])
	}
	if props := cardFrameProps(t, frames[3]); props["CapitalType2"] != "20000" {
		t.Fatalf("官银余额帧=%v", props)
	}
	if text := strings.Join(jmText(t, frames[4:]), ""); text != "m1(i:2,s:16597,i:30000)" {
		t.Fatalf("拓印成功提示=%s", text)
	}
	if row := treasureRowOf(pl, "Tab_b_helmet_10101"); row == nil || row.Amount != 3 || row.ViewID != 1 {
		t.Fatalf("图纸行=%+v", row)
	}
	if st.OfficialSilver != 20000 || treasureRowOf(pl, "helmet_10101") == nil || saves != 1 {
		t.Fatalf("官银=%d 装备行=%+v saves=%d", st.OfficialSilver, st.BagItems, saves)
	}
	// 印出的是「来源」的图纸，不是装备同名的那张：helmet_10102 的来源也是 helmet_10101 → 并进
	// 已有的那堆（4 张）；装备都还在。
	st.BagItems = append(st.BagItems, copyEquip(2, "helmet_10102", 302))
	frames = attireFramesOf(t, pl, func() { s.dispatchCustom(pl, copyMsg("helmet_10102", 1, 0)) })
	if row := treasureRowOf(pl, "Tab_b_helmet_10101"); row == nil || row.Amount != 4 || st.OfficialSilver != 10000 ||
		len(attireViewRows(frames)) != 1 || treasureRowOf(pl, "helmet_10102") == nil {
		t.Fatalf("不同名来源：图纸行=%+v 官银=%d 包=%+v", row, st.OfficialSilver, st.BagItems)
	}
	// 没写价钱：按客户端写死的每张 10000。
	writeCopyRule(t, os.Getenv("NINEYIN_DATA_ROOT"), -1)
	st.OfficialSilver = 10000
	frames = attireFramesOf(t, pl, func() { s.dispatchCustom(pl, copyMsg("helmet_10101", 1, 0)) })
	if st.OfficialSilver != 0 || strings.Join(jmText(t, frames[len(frames)-1:]), "") != "m1(i:2,s:16597,i:10000)" {
		t.Fatalf("缺省价：官银=%d tip=%v", st.OfficialSilver, jmText(t, frames))
	}
}

// 凭证路径：扣凭证帧在前、图纸入包三元组在后；不扣官银、没有成功文案（16597 的参数是钱）。
func TestAttireEquipCopyTicket(t *testing.T) {
	s, pl := attireCopyFixture(t)
	st := &pl.roleState
	st.OfficialSilver = 0
	st.BagItems = []rolestate.BagItem{
		copyEquip(1, "helmet_10101", 301),
		collectRow(1, 10, attireCopyTicketItem, 2, 302),
	}
	frames := attireFramesOf(t, pl, func() { s.dispatchCustom(pl, copyMsg("helmet_10101", 2, 1)) })
	if ops := copyOps(frames); ops != "\x19\x19\x19\x18\x19" {
		t.Fatalf("帧序=%q（%v）", ops, jmText(t, frames))
	}
	assertJM(t, frames[:2], "bag- | bag-")
	if rows := attireViewRows(frames); len(rows) != 1 || rows[0] != [2]uint16{2, 1} || !bytes.Contains(frames[3], []byte("Tab_b_helmet_10101")) {
		t.Fatalf("图纸入包行异常：%v", jmText(t, frames))
	}
	if treasureRowOf(pl, attireCopyTicketItem) != nil || st.OfficialSilver != 0 || treasureRowOf(pl, "helmet_10101") == nil {
		t.Fatalf("凭证行=%+v 官银=%d 包=%+v", treasureRowOf(pl, attireCopyTicketItem), st.OfficialSilver, st.BagItems)
	}
	if row := treasureRowOf(pl, "Tab_b_helmet_10101"); row == nil || row.Amount != 2 {
		t.Fatalf("图纸行=%+v", row)
	}
}

// 女号：同一件男女通用的帽印出女图纸（Tab_g_ 前缀）；来源只有男图纸的装备对女号不受理。
func TestAttireEquipCopyFemale(t *testing.T) {
	s, pl := attireCopyFixture(t)
	st := &pl.roleState
	st.Sex = 2
	st.OfficialSilver = 50000
	st.BagItems = []rolestate.BagItem{copyEquip(1, "helmet_10101", 301), copyEquip(2, "helmet_daxia_30301", 302)}
	if got := attireFramesOf(t, pl, func() { s.dispatchCustom(pl, copyMsg("helmet_10101", 1, 0)) }); copyOps(got) != "\x19\x18\x19\x10E" {
		t.Fatalf("女号拓印帧序：%v", jmText(t, got))
	}
	if treasureRowOf(pl, "Tab_g_helmet_10101") == nil || st.OfficialSilver != 40000 {
		t.Fatalf("女号拓印：包=%+v 官银=%d", st.BagItems, st.OfficialSilver)
	}
	if got := attireFramesOf(t, pl, func() { s.dispatchCustom(pl, copyMsg("helmet_daxia_30301", 1, 0)) }); len(got) != 0 || st.OfficialSilver != 40000 {
		t.Fatalf("女号对只有男图纸的装备应零应答：%v 官银=%d", jmText(t, got), st.OfficialSilver)
	}
}

// 拓印页只收装备页拖来的件：同一件装备在道具页（ViewID 1）不算有。
func TestAttireEquipCopySourcePage(t *testing.T) {
	s, pl := attireCopyFixture(t)
	st := &pl.roleState
	st.OfficialSilver = 50000
	st.BagItems = []rolestate.BagItem{collectRow(1, 11, "helmet_10101", 1, 301)}
	if got := attireFramesOf(t, pl, func() { s.dispatchCustom(pl, copyMsg("helmet_10101", 1, 0)) }); len(got) != 0 || st.OfficialSilver != 50000 {
		t.Fatalf("道具页的件不应能拓：%v 官银=%d", jmText(t, got), st.OfficialSilver)
	}
}

// 拒绝面（零应答、一件不动、一分不扣）：畸形 / 越界 / 规则表没映射 / 背包装备页没有这件 /
// 件绑着图纸 / 性别不符 / 官银不够 / 凭证不够 / 道具页放不下 / 规则表缺席 / 角色态未就绪。
func TestAttireEquipCopyRejected(t *testing.T) {
	s, pl := attireCopyFixture(t)
	st := &pl.roleState
	if needSex := func(id string) int { def, _ := s.itemCatalogOf().Definition(id); return def.Int("NeedSex") }; needSex("pants_g0001") != 1 || needSex("helmet_10101") != 2 {
		t.Fatalf("夹具依赖真表的性别列：pants_g0001 NeedSex=%d helmet_10101 NeedSex=%d（真表变了换件）", needSex("pants_g0001"), needSex("helmet_10101"))
	}
	// 钱给足：越界 / 性别 / 类型这些拒绝要是被「钱不够」盖住，就测不到各自那道闸。
	const silver = 1000000
	st.OfficialSilver = silver
	bound := func(row *rolestate.BagItem) { row.Blend = "Tab_b_helmet_10101" }
	st.BagItems = []rolestate.BagItem{
		copyEquip(1, "helmet_10101", 301),
		copyEquip(2, "helmet_10102", 302),
		copyEquipWith(3, "helmet_10101", 303, bound),
		copyEquipWith(4, "pants_g0001", 304, func(row *rolestate.BagItem) { row.EquipType, row.ItemType = "Pants", 142 }),
		copyEquipWith(5, "Tab_b_helmet_10101", 305, func(row *rolestate.BagItem) { row.EquipType, row.ItemType = "", 601 }),
		collectRow(1, 10, attireCopyTicketItem, 2, 306),
	}
	saves := 0
	prev := roleSaveObserver
	roleSaveObserver = func([]byte) { saves++ }
	t.Cleanup(func() { roleSaveObserver = prev })

	messages := []entergen.CustomInbound{
		{Values: []entergen.CustomInboundValue{{Type: 2, Int32: 689}, {Type: 6, Text: "helmet_10101"}, {Type: 2, Int32: 1}}},
		{Values: []entergen.CustomInboundValue{{Type: 2, Int32: 689}, {Type: 2, Int32: 101}, {Type: 2, Int32: 1}, {Type: 2, Int32: 0}}},
		{Values: []entergen.CustomInboundValue{{Type: 2, Int32: 689}, {Type: 6, Text: "helmet_10101"}, {Type: 2, Float64: 1.5}, {Type: 2, Int32: 0}}},
		copyMsg("helmet_10101", 0, 0), copyMsg("helmet_10101", 31, 0), copyMsg("helmet_10101", -1, 0),
		copyMsg("helmet_10101", 1, 2), copyMsg("helmet_10101", 1, -1),
		copyMsg("helmet_99999", 1, 0),       // 没映射也没这件
		copyMsg("helmet_daxia_30301", 1, 0), // 来源的图纸 Tab_b_shoes0001 不在物品目录（发不出）
		copyMsg("Tab_b_helmet_10101", 1, 0), // 不是帽 / 衣 / 裤 / 鞋
		copyMsg("helmet_10101", 3, 1),       // 凭证只有 2
		copyMsg("pants_g0001", 1, 0),        // 女裤：男号性别不符
	}
	for _, msg := range messages {
		if got := attireFramesOf(t, pl, func() { s.dispatchCustom(pl, msg) }); len(got) != 0 {
			t.Fatalf("%v 应零应答：%v", msg.Values, jmText(t, got))
		}
	}
	// 官银不够：单独降余额验（钱给足的时候它会被别的拒绝盖住）。
	st.OfficialSilver = 30000
	if got := attireFramesOf(t, pl, func() { s.dispatchCustom(pl, copyMsg("helmet_10101", 4, 0)) }); len(got) != 0 || st.OfficialSilver != 30000 {
		t.Fatalf("官银不够应零应答不扣钱：%v 官银=%d", jmText(t, got), st.OfficialSilver)
	}
	st.OfficialSilver = silver
	// 件都绑着图纸（客户端对 ReplacePack>0 的件回 16598）：零应答。
	for i := range st.BagItems {
		if st.BagItems[i].ViewID == 2 && st.BagItems[i].ItemType != 601 {
			st.BagItems[i].Blend = "Tab_b_helmet_10101"
		}
	}
	if got := attireFramesOf(t, pl, func() { s.dispatchCustom(pl, copyMsg("helmet_10101", 1, 0)) }); len(got) != 0 {
		t.Fatalf("绑着图纸的件应零应答：%v", jmText(t, got))
	}
	for i := range st.BagItems {
		st.BagItems[i].Blend = ""
	}
	if st.OfficialSilver != silver || len(st.BagItems) != 6 || saves != 0 {
		t.Fatalf("拒绝面后：官银=%d 包=%+v saves=%d", st.OfficialSilver, st.BagItems, saves)
	}
	// （规则表缺席＝attireCopyRuleOf 返回 nil 那条分支这里测不到：数据根缺表时装载器回落到
	// 仓内 testdata 的真表。）
	// 角色态未就绪（requireRoleState）：不受理。
	pl.haveRoleState = false
	if got := attireFramesOf(t, pl, func() { s.dispatchCustom(pl, copyMsg("helmet_10101", 1, 0)) }); len(got) != 0 {
		t.Fatalf("角色态未就绪应零应答：%v", jmText(t, got))
	}
	pl.haveRoleState = true
	// 到这里一切照旧能拓（上面的拒绝都是各自的缘故，不是夹具坏了）。
	if got := attireFramesOf(t, pl, func() { s.dispatchCustom(pl, copyMsg("helmet_10101", 1, 0)) }); copyOps(got) != "\x19\x18\x19\x10E" {
		t.Fatalf("对照：应能拓印：%v", jmText(t, got))
	}
}

// 放不下：道具页满（90 格）——官银路径整单不动、一分不扣；凭证路径扣凭证腾出的格子算数
// （凭证那格腾出来放图纸）；凭证堆没扣空、腾不出格子时整单不动（先核再扣，凭证不少）。
func TestAttireEquipCopyBagFull(t *testing.T) {
	s, pl := attireCopyFixture(t)
	st := &pl.roleState
	st.OfficialSilver = 50000
	st.BagItems = []rolestate.BagItem{copyEquip(1, "helmet_10101", 301)}
	for slot := 1; slot <= 90; slot++ {
		st.BagItems = append(st.BagItems, collectRow(1, slot, fmt.Sprintf("filler_%02d", slot), 1, int64(1000+slot)))
	}
	if got := attireFramesOf(t, pl, func() { s.dispatchCustom(pl, copyMsg("helmet_10101", 1, 0)) }); len(got) != 0 || st.OfficialSilver != 50000 || len(st.BagItems) != 91 {
		t.Fatalf("放不下应整单不动：frames=%v 官银=%d 行数=%d", jmText(t, got), st.OfficialSilver, len(st.BagItems))
	}
	// 第 10 格是一堆 5 张凭证、拓 2 张：堆扣不空、腾不出格子 → 整单不动，凭证一张不少。
	st.BagItems[10] = collectRow(1, 10, attireCopyTicketItem, 5, 1010)
	if got := attireFramesOf(t, pl, func() { s.dispatchCustom(pl, copyMsg("helmet_10101", 2, 1)) }); len(got) != 0 ||
		st.BagItems[10].Amount != 5 || treasureRowOf(pl, "Tab_b_helmet_10101") != nil {
		t.Fatalf("腾不出格子应整单不动：frames=%v 凭证=%+v", jmText(t, got), st.BagItems[10])
	}
	// 第 10 格换成 1 张凭证：扣掉它腾出第 10 格 → 图纸落在第 10 格。
	st.BagItems[10] = collectRow(1, 10, attireCopyTicketItem, 1, 1010)
	frames := attireFramesOf(t, pl, func() { s.dispatchCustom(pl, copyMsg("helmet_10101", 1, 1)) })
	if ops := copyOps(frames); ops != "\x19\x19\x19\x18\x19" {
		t.Fatalf("帧序=%q（%v）", ops, jmText(t, frames))
	}
	if rows := attireViewRows(frames); len(rows) != 1 || rows[0] != [2]uint16{2, 10} || st.OfficialSilver != 50000 {
		t.Fatalf("图纸应落在凭证腾出的第 10 格：%v 官银=%d", jmText(t, frames), st.OfficialSilver)
	}
}

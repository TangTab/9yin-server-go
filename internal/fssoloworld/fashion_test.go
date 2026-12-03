package fssoloworld

// fashion_test.go 身份装 / 时装：外观层（整套 / 分件 / 新体型槽，与卡牌的优先级）、C2S 19
// 穿戴（背包有件走穿装主链 / 没有造件）、右键卸下（退回分类页 / 页满拒收）、激活与
// FashionSuitRec、GM。数据树复用 card_test.go 的 writeCardTree。

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

const (
	fashionTestCoatCloth = `obj\char\b_fcoat_a\b_cloth_a`
	fashionTestCoatHat   = `obj\char\b_fcoat_a\b_helmet_a`
	fashionTestHat       = `obj\char\b_fhat_a\b_helmet_a`
	fashionTestShoes     = `obj\char\b_fshoes_a\b_shoes_a`
	fashionTestNewCloth  = `obj\char\b_newsuit_a\b_cloth_a`
)

func fashionWorn(slot int, configID, equipType string, itemType int) rolestate.EquipItem {
	return rolestate.EquipItem{Slot: slot, ConfigID: configID, EquipType: equipType, ItemType: itemType}
}

// 外观层：整套 → Suit，分件 → Pieces（单件的帽压过外套捎带的帽），新体型槽在旧体型槽空时
// 顶上；帧层逐部位 卡牌 > 整套 > 分件 > 真实装备。
func TestFashionLayers(t *testing.T) {
	_, pl := cardFixture(t)
	st := &pl.roleState
	if suit, pieces := fashionLayersOf(st, 1); suit != nil || pieces != nil {
		t.Fatalf("没穿=%v %v", suit, pieces)
	}
	st.Equips = append(st.Equips, fashionWorn(16, "suit_a", "Suit", 180))
	suit, pieces := fashionLayersOf(st, 1)
	if suit["Cloth"] != cardTestSuitACloth || suit["Hat"] != cardTestSuitAHat || pieces != nil {
		t.Fatalf("整套=%v %v", suit, pieces)
	}
	if got := entergen.EquipSlotModel(st, entergen.EquipSlotCloth); got != cardTestSuitACloth {
		t.Fatalf("整套衣=%q", got)
	}
	if head := entergen.CosmeticHead(entergen.CosmeticLayers{Suit: suit}); head != cardTestSuitAHat {
		t.Fatalf("整套头模=%q", head)
	}
	// 时装三件（外套捎带帽）：整套声明了的部位（衣 / 帽）仍是整套，整套没声明的鞋走分件。
	fashionPieces := []rolestate.EquipItem{
		fashionWorn(17, "fashion_coat_a", "FashionCoat", 141),
		fashionWorn(18, "fashion_hat_a", "FashionHat", 140),
		fashionWorn(19, "fashion_shoes_a", "FashionShoes", 143),
	}
	st.Equips = append(st.Equips, fashionPieces...)
	layers := cosmeticLayersOf(st)
	if layers.Suit["Cloth"] != cardTestSuitACloth || layers.Pieces["Cloth"] != fashionTestCoatCloth ||
		layers.Pieces["Hat"] != fashionTestHat || layers.Pieces["Shoes"] != fashionTestShoes {
		t.Fatalf("分件=%v 整套=%v", layers.Pieces, layers.Suit)
	}
	for slot, want := range map[int]string{
		entergen.EquipSlotCloth: cardTestSuitACloth, entergen.EquipSlotHat: cardTestSuitAHat, entergen.EquipSlotShoes: fashionTestShoes,
	} {
		if got := entergen.EquipSlotModel(st, slot); got != want {
			t.Fatalf("槽 %d=%q want %q（整套压过分件，整套没声明的部位走分件）", slot, got, want)
		}
	}
	// 脱掉整套：分件显示；专门穿的时装帽压过外套捎带的帽。
	st.Equips = append(st.Equips[:1], fashionPieces...)
	for slot, want := range map[int]string{
		entergen.EquipSlotCloth: fashionTestCoatCloth, entergen.EquipSlotHat: fashionTestHat, entergen.EquipSlotShoes: fashionTestShoes,
	} {
		if got := entergen.EquipSlotModel(st, slot); got != want {
			t.Fatalf("脱掉整套后槽 %d=%q want %q", slot, got, want)
		}
	}
	// 卡牌最高：卡声明的部位顶上，没声明的（鞋）仍是分件。
	st.Cards.Equipped = []int32{9}
	if got := entergen.EquipSlotModel(st, entergen.EquipSlotCloth); got != cardTestCloth {
		t.Fatalf("卡应压过分件：%q", got)
	}
	if got := entergen.EquipSlotModel(st, entergen.EquipSlotShoes); got != fashionTestShoes {
		t.Fatalf("卡没声明鞋=%q", got)
	}
	// 脱掉分件：回真实装备；新体型整套（槽 40）在旧体型槽空时顶上。
	st.Cards.Equipped = nil
	st.Equips = st.Equips[:1]
	if got := entergen.EquipSlotModel(st, entergen.EquipSlotCloth); got != `obj\char\b_jianghu000\b_cloth000` {
		t.Fatalf("脱掉分件=%q", got)
	}
	st.Equips = append(st.Equips, fashionWorn(40, "suit_new", "NewSuit", 180))
	if suit, _ := fashionLayersOf(st, 1); suit["Cloth"] != fashionTestNewCloth {
		t.Fatalf("新体型整套（槽 40）=%v", suit)
	}
	if got := entergen.EquipSlotModel(st, entergen.EquipSlotCloth); got != fashionTestNewCloth {
		t.Fatalf("新体型整套衣=%q", got)
	}
	// 旧体型槽有件时优先于新体型槽。
	st.Equips = append(st.Equips, fashionWorn(16, "suit_a", "Suit", 180))
	if suit, _ := fashionLayersOf(st, 1); suit["Cloth"] != cardTestSuitACloth {
		t.Fatalf("旧体型槽应优先：%v", suit)
	}
	// 槽位属性名 → 槽（官方 equipbox.ini）。
	for prop, want := range map[string]int{"Suit": 16, "NewSuit": 40, "FashionCoat": 17, "NewFashionCoat": 41,
		"FashionHat": 18, "NewFashionHat": 42, "FashionShoes": 19, "NewFashionShoes": 43, "Hat": 0, "": 0, "Weapon": 0} {
		if got := fashionSlotOfProp(prop); got != want {
			t.Fatalf("%q → 槽 %d want %d", prop, got, want)
		}
	}
	if got := equipSlotForEquipType("NewSuit", 16, nil); got != 0 {
		t.Fatalf("NewSuit 报槽 16 应拒（它的是 40）：%d", got)
	}
}

// C2S 19 穿戴 / 卸下：背包有件走穿装主链；没有就按 equipment.ini 造一件装进栏位（旧件退回
// 背包）；右键卸下退回分类页（背包满拒收）；性别门槛；非服装件 / 目录外 / 属性名不认零帧。
func TestFashionWear19(t *testing.T) {
	s, pl := cardFixture(t)
	st := &pl.roleState
	st.BagItems = []rolestate.BagItem{
		{Slot: 3, ConfigID: "fashion_hat_a", EquipType: "FashionHat", ItemType: 140, ViewID: 2, Amount: 1, Seq: 200, UID: "u-fhat"},
	}
	frames := cardCapture(t, pl, func() { s.handleFashionSuit(pl, cardMsg(cardInt(19), cardInt(1), cardText("fashion_hat_a"))) })
	if worn, ok := equipAt(st, 18); !ok || worn.ConfigID != "fashion_hat_a" || worn.UID != "u-fhat" {
		t.Fatalf("背包件穿上=%v %v", worn, ok)
	}
	if treasureRowOf(pl, "fashion_hat_a") != nil {
		t.Fatal("背包件穿上后应离包")
	}
	if rows := attireViewRows(frames); len(rows) != 1 || rows[0] != [2]uint16{1, 18} {
		t.Fatalf("纸娃娃行=%v", rows)
	}
	appearance, _ := cardAppearanceOf(t, frames)
	if appearance["Hat"] != fashionTestHat || appearance["Hair"] != "" {
		t.Fatalf("外观=%v", appearance)
	}
	if !pl.cosmetic.hairCleared {
		t.Fatal("时装帽在位应记 Hair 被顶")
	}
	// 背包没有的整套：造件穿上（Seq / UID 现发；造出来的件是绑定件）。
	frames = cardCapture(t, pl, func() { s.handleFashionSuit(pl, cardMsg(cardInt(19), cardInt(1), cardText("suit_a"))) })
	worn, ok := equipAt(st, 16)
	if !ok || worn.ConfigID != "suit_a" || worn.EquipType != "Suit" || worn.ItemType != 180 || worn.Seq == 0 || worn.UID == "" || worn.ItemTraits.Bind != 1 {
		t.Fatalf("造件穿上=%+v %v", worn, ok)
	}
	if got, ok := sentBindStatus(t, frames, "suit_a"); !ok || got != 1 {
		t.Fatalf("造件的纸娃娃行应自带 BindStatus=1：%d,%t", got, ok)
	}
	if rows := attireViewRows(frames); len(rows) != 1 || rows[0] != [2]uint16{1, 16} {
		t.Fatalf("纸娃娃行=%v", rows)
	}
	if frames[0][0] != 0x19 || binary.LittleEndian.Uint16(frames[0][1:]) != 1 || binary.LittleEndian.Uint16(frames[0][3:]) != 16 {
		t.Fatalf("穿装前应先清槽：%x", frames[0])
	}
	appearance, _ = cardAppearanceOf(t, frames)
	if appearance["Cloth"] != cardTestSuitACloth || appearance["Hat"] != cardTestSuitAHat {
		t.Fatalf("整套应压过时装帽分件：%v", appearance)
	}
	// 换一套：旧件退回装备页。
	frames = cardCapture(t, pl, func() { s.handleFashionSuit(pl, cardMsg(cardInt(19), cardInt(1), cardText("suit_b"))) })
	if worn, _ := equipAt(st, 16); worn.ConfigID != "suit_b" {
		t.Fatalf("换装后=%v", worn)
	}
	if back := treasureRowOf(pl, "suit_a"); back == nil || back.ViewID != 2 || back.EquipType != "Suit" || back.UID == "" {
		t.Fatalf("旧件应退回装备页：%+v", back)
	}
	// 右键卸下（旧 / 新面板的属性名都认）：件退回它的分类页，外观与身体槽模型显式回退。
	frames = cardCapture(t, pl, func() { s.handleFashionSuit(pl, cardMsg(cardInt(19), cardInt(2), cardText("Suit"))) })
	if _, still := equipAt(st, 16); still || treasureRowOf(pl, "suit_b") == nil {
		t.Fatalf("卸下后槽 16=%v 包=%+v", st.Equips, st.BagItems)
	}
	if frames[0][0] != 0x19 || binary.LittleEndian.Uint16(frames[0][3:]) != 16 {
		t.Fatalf("卸下应先删槽行：%x", frames[0])
	}
	appearance, _ = cardAppearanceOf(t, frames)
	if appearance["Cloth"] == cardTestSuitACloth || appearance["Cloth"] == "" {
		t.Fatalf("卸下后衣应回真实装备：%v", appearance)
	}
	if !pl.cosmetic.hairCleared {
		t.Fatal("时装帽分件还在，Hair 仍应被顶")
	}
	// 再卸下时装帽：没有装饰头模了，Hair 回推、memo 复位。
	frames = cardCapture(t, pl, func() { s.handleFashionSuit(pl, cardMsg(cardInt(19), cardInt(2), cardText("FashionHat"))) })
	if _, still := equipAt(st, 18); still {
		t.Fatal("时装帽应卸下")
	}
	appearance, _ = cardAppearanceOf(t, frames)
	if appearance["Hair"] == "" || pl.cosmetic.hairCleared {
		t.Fatalf("卸下时装帽后 Hair 应回推：%v", appearance)
	}
	if frames = cardCapture(t, pl, func() { s.handleFashionSuit(pl, cardMsg(cardInt(19), cardInt(2), cardText("NewSuit"))) }); len(frames) != 0 {
		t.Fatalf("本就无件的槽卸下应零帧：%x", frames)
	}
	if frames = cardCapture(t, pl, func() { s.handleFashionSuit(pl, cardMsg(cardInt(19), cardInt(2), cardText("Weapon"))) }); len(frames) != 0 {
		t.Fatalf("非服装槽属性名应忽略：%x", frames)
	}
	// 性别门槛 / 目录外 / 非服装件：零帧。
	for _, cfg := range []string{"suit_f", "no_such", "helmet_daxia_30301", "sword_b0001", ""} {
		if frames = cardCapture(t, pl, func() { s.handleFashionSuit(pl, cardMsg(cardInt(19), cardInt(1), cardText(cfg))) }); len(frames) != 0 {
			t.Fatalf("%q 不应穿上：%x", cfg, frames)
		}
	}
	if _, worn := equipAt(st, 16); worn {
		t.Fatal("被拒的穿戴不应占槽")
	}
	// 先穿回一套 + 一顶时装帽（造件），再把装备页填满：卸下拒收，栏位保持原样。
	s.handleFashionSuit(pl, cardMsg(cardInt(19), cardInt(1), cardText("suit_a")))
	s.handleFashionSuit(pl, cardMsg(cardInt(19), cardInt(1), cardText("fashion_hat_a")))
	st.BagItems = nil
	for i := 1; i <= 90; i++ {
		st.BagItems = append(st.BagItems, rolestate.BagItem{Slot: i, ConfigID: "filler", ItemType: 1, ViewID: 2, Amount: 1})
	}
	frames = cardCapture(t, pl, func() { s.handleFashionSuit(pl, cardMsg(cardInt(19), cardInt(2), cardText("FashionHat"))) })
	if _, still := equipAt(st, 18); !still || len(frames) != 0 {
		t.Fatalf("装备页满时卸下应被拒，栏位保持原样：%x", frames)
	}
	// 装备页满时换装（造件路径）：旧件退不回去 → 放弃，不丢旧件。
	frames = cardCapture(t, pl, func() { s.handleFashionSuit(pl, cardMsg(cardInt(19), cardInt(1), cardText("suit_b"))) })
	if worn, _ := equipAt(st, 16); worn.ConfigID != "suit_a" {
		t.Fatalf("旧件退不回背包时不应丢件：%v", worn)
	}
	_ = frames
}

// 激活（全解锁免费）：并入激活集、FashionSuitRec 重建（一行一套、永久位 1）；非服装件 /
// 重复激活零帧。
func TestFashionActivate19(t *testing.T) {
	s, pl := cardFixture(t)
	st := &pl.roleState
	frames := cardCapture(t, pl, func() { s.handleFashionSuit(pl, cardMsg(cardInt(19), cardInt(3), cardText("suit_a"))) })
	if len(st.Fashion.Suits) != 1 || st.Fashion.Suits[0] != "suit_a" {
		t.Fatalf("激活集=%v", st.Fashion.Suits)
	}
	if got := attireRecordRows(frames, 315); got != 1 || len(cardDelRows(frames, 315)) != 0 {
		t.Fatalf("FashionSuitRec 应只加 1 行：%d", got)
	}
	row := frames[len(frames)-1]
	if row[0] != 0x11 || binary.LittleEndian.Uint16(row[10:]) != 315 || !bytes.Contains(row, append([]byte("suit_a"), 0)) ||
		!bytes.HasSuffix(row, []byte{1, 0, 0, 0}) {
		t.Fatalf("FashionSuitRec 行=%x", row)
	}
	if frames = cardCapture(t, pl, func() { s.handleFashionSuit(pl, cardMsg(cardInt(19), cardInt(3), cardText("suit_a"))) }); len(frames) != 0 {
		t.Fatalf("重复激活应零帧：%x", frames)
	}
	frames = cardCapture(t, pl, func() { s.handleFashionSuit(pl, cardMsg(cardInt(19), cardInt(3), cardText("fashion_hat_a"))) })
	if got, del := attireRecordRows(frames, 315), cardDelRows(frames, 315); got != 2 || len(del) != 1 || del[0] != 0 {
		t.Fatalf("FashionSuitRec 重建：加 %d 删 %v", got, del)
	}
	for _, cfg := range []string{"helmet_daxia_30301", "no_such", ""} {
		if frames = cardCapture(t, pl, func() { s.handleFashionSuit(pl, cardMsg(cardInt(19), cardInt(3), cardText(cfg))) }); len(frames) != 0 {
			t.Fatalf("%q 不应激活：%x", cfg, frames)
		}
	}
	if len(st.Fashion.Suits) != 2 {
		t.Fatalf("激活集=%v", st.Fashion.Suits)
	}
	if frames = cardCapture(t, pl, func() { s.handleFashionSuit(pl, cardMsg(cardInt(19), cardInt(7))) }); len(frames) != 0 {
		t.Fatalf("未受理子令应零帧：%x", frames)
	}
}

func TestGmFashion(t *testing.T) {
	s, pl := cardFixture(t)
	nc := &attireGMConn{}
	s.gmFashion(pl, nc, []string{"fashion", "lizy86", "list"})
	if out := nc.String(); !strings.Contains(out, "已激活 0 套") || !strings.Contains(out, "suit:3") {
		t.Fatalf("list=%s", out)
	}
	s.gmFashion(pl, nc, []string{"fashion", "who", "grantall"})
	if len(pl.roleState.Fashion.Suits) != 7 || !strings.Contains(nc.String(), "新激活 7 套") {
		t.Fatalf("grantall=%v %s", pl.roleState.Fashion.Suits, nc.String())
	}
	s.gmFashion(pl, nc, []string{"fashion", "who", "wear", "suit_a"})
	if worn, ok := equipAt(&pl.roleState, 16); !ok || !strings.Contains(nc.String(), "已穿") {
		t.Fatalf("wear=%v %v %s", worn, ok, nc.String())
	}
	s.gmFashion(pl, nc, []string{"fashion", "who", "unequip", "Suit"})
	if _, still := equipAt(&pl.roleState, 16); still || !strings.Contains(nc.String(), "已卸下") {
		t.Fatalf("unequip=%s", nc.String())
	}
	s.gmFashion(pl, nc, []string{"fashion", "who", "unequip"})
	if !strings.Contains(nc.String(), "卸下 0 件") {
		t.Fatalf("unequip all=%s", nc.String())
	}
	s.gmFashion(pl, nc, []string{"fashion", "who", "unequip", "99"})
	if !strings.Contains(nc.String(), "不是服装槽") {
		t.Fatalf("unequip bad slot=%s", nc.String())
	}
	s.gmFashion(pl, nc, []string{"fashion", "who", "push"})
	if !strings.Contains(nc.String(), "已重建（7 行）") {
		t.Fatalf("push=%s", nc.String())
	}
	s.gmFashion(pl, nc, []string{"fashion", "who", "wear", "no_such"})
	if !strings.Contains(nc.String(), "未穿上") {
		t.Fatalf("wear bad=%s", nc.String())
	}
	s.gmFashion(pl, nc, []string{"fashion", "who"})
	if !strings.Contains(nc.String(), "usage") {
		t.Fatalf("usage=%s", nc.String())
	}
}

// cardSlotModelFrames 帧序里身体四槽的模型单值帧（只带 Cloth / Pants / Shoes / Hat 其一的
// 0x10）：(属性名, 模型) 序。
func cardSlotModelFrames(t *testing.T, frames [][]byte) [][2]string {
	t.Helper()
	var out [][2]string
	for _, f := range frames {
		if len(f) < 12 || f[0] != 0x10 {
			continue
		}
		props := cardFrameProps(t, f)
		if len(props) != 1 {
			continue
		}
		for name, value := range props {
			switch name {
			case "Cloth", "Pants", "Shoes", "Hat":
				out = append(out, [2]string{name, value})
			}
		}
	}
	return out
}

// 同日审查修订：拖拽穿脱身份装 / 时装件走的是穿脱主链（C2S 30 → moveEquip / moveUnequip，
// 不经 19）——装饰层顶上 / 撤掉后身体四槽的模型也要显式回推：外观组按旧口径跳过空槽，
// 卸下带帽的整套后槽下没帽，不推客户端就停在整套帽上。普通槽的不多发。
func TestFashionDragWearUnequip(t *testing.T) {
	s, pl := cardFixture(t)
	st := &pl.roleState
	st.BagItems = []rolestate.BagItem{
		{Slot: 5, ConfigID: "suit_a", EquipType: "Suit", ItemType: 180, ViewID: 2, Amount: 1, Seq: 300, UID: "u-suit"},
	}
	wire := int32(entergen.BagWireViewOf(2))
	// 拖上槽 16：外观组带整套衣帽，随后四槽模型单值帧。
	frames := cardCapture(t, pl, func() { s.moveEquip(pl, wire, 5, 16) })
	if worn, ok := equipAt(st, 16); !ok || worn.ConfigID != "suit_a" || worn.UID != "u-suit" {
		t.Fatalf("拖上整套=%+v %v", worn, ok)
	}
	_, at := cardAppearanceOf(t, frames)
	models := cardSlotModelFrames(t, frames[at+1:])
	if len(models) != 4 || models[0][0] != "Cloth" || models[1][0] != "Pants" || models[2][0] != "Shoes" || models[3][0] != "Hat" {
		t.Fatalf("拖上后四槽模型帧=%v", models)
	}
	if models[0][1] != cardTestSuitACloth || models[3][1] != cardTestSuitAHat {
		t.Fatalf("拖上后模型=%v", models)
	}
	// 拖下槽 16：四槽回推——帽槽下没件，推的是裸身帽模型，不是整套帽。
	frames = cardCapture(t, pl, func() { s.moveUnequip(pl, 16, wire, 0) })
	if _, still := equipAt(st, 16); still {
		t.Fatal("整套应卸下")
	}
	_, at = cardAppearanceOf(t, frames)
	models = cardSlotModelFrames(t, frames[at+1:])
	bareHat := entergen.EquipSlotModel(st, entergen.EquipSlotHat)
	if len(models) != 4 || models[3] != [2]string{"Hat", bareHat} || bareHat == "" || bareHat == cardTestSuitAHat {
		t.Fatalf("拖下后四槽模型帧=%v 裸身帽=%q", models, bareHat)
	}
	if pl.cosmetic.hairCleared {
		t.Fatal("装饰头模撤了，memo 应复位")
	}
	// 普通槽（衣）拖下：只有那一槽的模型单值帧，没有四槽整推。
	frames = cardCapture(t, pl, func() { s.moveUnequip(pl, entergen.EquipSlotCloth, wire, 0) })
	if models = cardSlotModelFrames(t, frames); len(models) != 1 || models[0][0] != "Cloth" {
		t.Fatalf("普通槽拖下不应整推四槽：%v", models)
	}
}

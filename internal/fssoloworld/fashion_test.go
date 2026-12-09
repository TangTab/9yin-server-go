package fssoloworld

// fashion_test.go 身份装 / 时装：外观层按档位三选一（整套＝身份装档、分件＝时装档；选中
// 那一层没声明的部位落到真实装备）、C2S 19 穿戴（背包有件走穿装主链 / 没有造件）、右键卸下
//（退回分类页 / 页满拒收）、激活与 FashionSuitRec、GM。数据树复用 card_test.go 的 writeCardTree。

import (
	"bytes"
	"encoding/binary"
	"slices"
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

// sortedHidden 不渲染部位的名字升序（nil 给 nil，好跟 nil 期望比）。
func sortedHidden(hidden map[string]bool) []string {
	var names []string
	for name := range hidden {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// 外观层按档位三选一：整套 → Suit（身份装档），分件 → Pieces（时装档；单件的帽压过外套捎带
// 的帽），新体型槽在旧体型槽空时顶上；分件装没声明的部位落到真实装备（回落线只有
// 身份装 > 装备、风物志 > 装备两条）；不渲染的部位按服装表的帽 / 裤 / 鞋外观包列逐部位判
// （用户 2026-12-05「按试穿逻辑改」，客户端 try_put_on；此前是「有衣没裤」一刀切）：声明 -1
// 的部位、整套（180）缺列的部位不渲染（运行期回空串、0x0D / 建档不带，不是空槽基线——空槽
// 基线是江湖装的默认装；三态明细见 TestFashionLayersPartStates）；主
// Cloth 模型解析不出来的整套视为不可用。
func TestFashionLayers(t *testing.T) {
	_, pl := cardFixture(t)
	st := &pl.roleState
	dressInEquipment(st) // 裤 / 鞋 / 帽穿真实装备：整套 / 分件没声明的部位落到它们
	if layers := fashionLayersOf(st, 1); layers.suit != nil || layers.pieces != nil {
		t.Fatalf("没穿=%+v", layers)
	}
	st.Equips = append(st.Equips, fashionWorn(16, "suit_a", "Suit", 180))
	fl := fashionLayersOf(st, 1)
	suit, pieces := fl.suit, fl.pieces
	if suit["Cloth"] != cardTestSuitACloth || suit["Hat"] != cardTestSuitAHat || pieces != nil {
		t.Fatalf("整套=%v %v", suit, pieces)
	}
	if hidden := sortedHidden(fl.suitHidden); !slices.Equal(hidden, []string{"Pants", "Shoes"}) {
		t.Fatalf("整套不渲染的部位=%v（suit_a 是 180：裤 / 鞋缺列）", hidden)
	}
	if head := entergen.CosmeticHead(entergen.CosmeticLayers{Suit: suit}); head != cardTestSuitAHat {
		t.Fatalf("整套头模=%q", head)
	}
	// 时装三件（外套捎带帽）。
	fashionPieces := []rolestate.EquipItem{
		fashionWorn(17, "fashion_coat_a", "FashionCoat", 141),
		fashionWorn(18, "fashion_hat_a", "FashionHat", 140),
		fashionWorn(19, "fashion_shoes_a", "FashionShoes", 143),
	}
	st.Equips = append(st.Equips, fashionPieces...)
	fl = fashionLayersOf(st, 1)
	if pieces = fl.pieces; pieces["Cloth"] != fashionTestCoatCloth ||
		pieces["Hat"] != fashionTestHat || pieces["Shoes"] != fashionTestShoes {
		t.Fatalf("分件=%v（单件的帽压过外套捎带的帽）", pieces)
	}
	if hidden := sortedHidden(fl.piecesHidden); !slices.Equal(hidden, []string{"Pants", "Shoes"}) {
		t.Fatalf("整体外套不渲染的部位=%v（fashion_coat_a 裤 / 鞋 -1；帽给了模型不在此列）", hidden)
	}
	// 江湖装档（缺省）：整套 / 分件都不显示，身体是真实装备。
	equipLook := map[int]string{
		entergen.EquipSlotCloth: `obj\char\b_jianghu001\b_cloth001`,
		entergen.EquipSlotPants: equipPants,
		entergen.EquipSlotShoes: equipShoes,
		entergen.EquipSlotHat:   attireHatModel,
	}
	if layers := cosmeticLayersOf(st); layers.Any() {
		t.Fatalf("江湖装档=%+v", layers)
	}
	for slot, want := range equipLook {
		if got := entergen.EquipSlotModel(st, slot); got != want {
			t.Fatalf("江湖装档槽 %d=%q want %q", slot, got, want)
		}
	}
	// 身份装档：整套声明的部位显示整套；suit_a 是整套（ItemType 180），缺列的裤 / 鞋不渲染
	// （空串，不是空槽基线），不露出真实装备；时装分件 / 卡牌不参与。
	st.ShowEquipType = 1
	layers := cosmeticLayersOf(st)
	if layers.Suit["Cloth"] != cardTestSuitACloth || layers.Pieces != nil {
		t.Fatalf("身份装档=%+v", layers)
	}
	for slot, want := range map[int]string{
		entergen.EquipSlotCloth: cardTestSuitACloth, entergen.EquipSlotHat: cardTestSuitAHat,
		entergen.EquipSlotPants: "", entergen.EquipSlotShoes: "",
	} {
		if got := entergen.EquipSlotModel(st, slot); got != want {
			t.Fatalf("身份装档槽 %d=%q want %q", slot, got, want)
		}
	}
	// 时装档：分件显示；整套 / 卡牌不参与；外套 fashion_coat_a 声明衣帽、裤 / 鞋 -1，裤不渲染（鞋有单件）。
	st.ShowEquipType = 2
	layers = cosmeticLayersOf(st)
	if layers.Suit != nil || layers.Pieces["Cloth"] != fashionTestCoatCloth ||
		layers.Pieces["Hat"] != fashionTestHat || layers.Pieces["Shoes"] != fashionTestShoes {
		t.Fatalf("时装档=%+v", layers)
	}
	for slot, want := range map[int]string{
		entergen.EquipSlotCloth: fashionTestCoatCloth, entergen.EquipSlotHat: fashionTestHat, entergen.EquipSlotShoes: fashionTestShoes,
		entergen.EquipSlotPants: "",
	} {
		if got := entergen.EquipSlotModel(st, slot); got != want {
			t.Fatalf("时装档槽 %d=%q want %q", slot, got, want)
		}
	}
	// 换成声明了裤的分件外套 fashion_coat_p（141；鞋 / 帽缺列＝保留身上的装备件）：没声明的部位
	// 回到真实装备。
	swapEquip(st, "fashion_coat_a", fashionWorn(17, "fashion_coat_p", "FashionCoat", 141))
	for slot, want := range map[int]string{
		entergen.EquipSlotCloth: fashionTestCoatCloth, entergen.EquipSlotHat: fashionTestHat,
		entergen.EquipSlotPants: cardTestPantsPack, entergen.EquipSlotShoes: fashionTestShoes,
	} {
		if got := entergen.EquipSlotModel(st, slot); got != want {
			t.Fatalf("分件外套的时装档槽 %d=%q want %q", slot, got, want)
		}
	}
	// 声明了裤的整套 suit_parts（180）：裤是整套的，缺列的帽 / 鞋仍不渲染（空串）——整套的缺列
	// 不分「有没有裤」。
	st.ShowEquipType = 1
	swapEquip(st, "suit_a", fashionWorn(16, "suit_parts", "Suit", 180))
	for slot, want := range map[int]string{
		entergen.EquipSlotCloth: cardTestSuitACloth, entergen.EquipSlotPants: cardTestPantsPack,
		entergen.EquipSlotShoes: "", entergen.EquipSlotHat: "",
	} {
		if got := entergen.EquipSlotModel(st, slot); got != want {
			t.Fatalf("分件身份装的身份装档槽 %d=%q want %q", slot, got, want)
		}
	}
	swapEquip(st, "suit_parts", fashionWorn(16, "suit_a", "Suit", 180))
	swapEquip(st, "fashion_coat_p", fashionWorn(17, "fashion_coat_a", "FashionCoat", 141))
	st.ShowEquipType = 2
	// 时装档卡牌不显示：衣仍是分件的；切到江湖装档卡牌顶上、分件不参与（鞋回到真实装备）。
	st.Cards.Equipped = []int32{9}
	if got := entergen.EquipSlotModel(st, entergen.EquipSlotCloth); got != fashionTestCoatCloth {
		t.Fatalf("时装档卡牌不该顶上：%q", got)
	}
	st.ShowEquipType = 0
	if layers := cosmeticLayersOf(st); layers.Cards["Cloth"] != cardTestCloth || layers.Pieces != nil || layers.Suit != nil {
		t.Fatalf("江湖装档只显示卡牌层=%+v", layers)
	}
	if got := entergen.EquipSlotModel(st, entergen.EquipSlotCloth); got != cardTestCloth {
		t.Fatalf("江湖装档卡应顶上：%q", got)
	}
	if got := entergen.EquipSlotModel(st, entergen.EquipSlotShoes); got != equipShoes {
		t.Fatalf("江湖装档分件不参与，鞋是真实装备：%q", got)
	}
	// 脱掉整套，身份装档没有可显示的 → 回落装备外观（卡牌 / 分件都不顶上）。
	dropSuit := func(e rolestate.EquipItem) bool { return e.Slot == 16 || e.Slot == 40 }
	dropPieces := func(e rolestate.EquipItem) bool { return e.Slot >= 17 && e.Slot <= 19 }
	st.Equips = slices.DeleteFunc(st.Equips, dropSuit)
	st.ShowEquipType = 1
	if layers := cosmeticLayersOf(st); layers.Any() {
		t.Fatalf("身份装档没穿整套=%+v", layers)
	}
	for slot, want := range equipLook {
		if got := entergen.EquipSlotModel(st, slot); got != want {
			t.Fatalf("身份装档没穿整套应回落装备外观 槽 %d=%q want %q", slot, got, want)
		}
	}
	// 脱掉分件，江湖装档只剩一张只声明衣的卡：衣是卡的，裤 / 鞋 / 帽照旧是真实装备的（有衣也不显
	// 裸身）。
	st.Equips = slices.DeleteFunc(st.Equips, dropPieces)
	st.Cards.Equipped = []int32{40}
	st.ShowEquipType = 0
	layers = cosmeticLayersOf(st)
	if layers.Cards["Cloth"] != `obj\char\b_card\cloth40` || layers.Pieces != nil {
		t.Fatalf("只声明衣的卡=%+v", layers)
	}
	for slot, want := range map[int]string{
		entergen.EquipSlotCloth: `obj\char\b_card\cloth40`,
		entergen.EquipSlotPants: equipLook[entergen.EquipSlotPants], entergen.EquipSlotShoes: equipLook[entergen.EquipSlotShoes],
		entergen.EquipSlotHat: equipLook[entergen.EquipSlotHat],
	} {
		if got := entergen.EquipSlotModel(st, slot); got != want {
			t.Fatalf("卡没声明的部位 槽 %d=%q want %q", slot, got, want)
		}
	}
	// 只有装饰卡在身：身体仍是装备外观，披风照挂。
	st.Cards.Equipped = []int32{300}
	layers = cosmeticLayersOf(st)
	if len(layers.Cards) != 0 || layers.Cloak != cardTestCloak {
		t.Fatalf("只有装饰卡=%+v", layers)
	}
	for slot, want := range equipLook {
		if got := entergen.EquipSlotModel(st, slot); got != want {
			t.Fatalf("只有装饰卡时槽 %d 应是装备外观：%q want %q", slot, got, want)
		}
	}
	// 新体型整套（槽 40）在旧体型槽空时顶上；旧体型槽有件时优先于新体型槽。
	st.Cards.Equipped = nil
	st.ShowEquipType = 1
	st.Equips = append(st.Equips, fashionWorn(40, "suit_new", "NewSuit", 180))
	if suit := fashionLayersOf(st, 1).suit; suit["Cloth"] != fashionTestNewCloth {
		t.Fatalf("新体型整套（槽 40）=%v", suit)
	}
	if got := entergen.EquipSlotModel(st, entergen.EquipSlotCloth); got != fashionTestNewCloth {
		t.Fatalf("新体型整套衣=%q", got)
	}
	st.Equips = append(st.Equips, fashionWorn(16, "suit_a", "Suit", 180))
	if suit := fashionLayersOf(st, 1).suit; suit["Cloth"] != cardTestSuitACloth {
		t.Fatalf("旧体型槽应优先：%v", suit)
	}
	// 主 Cloth 模型解析不出来的整套视为不可用：不显示（不是「只留头模」），回落装备外观。
	st.Equips = slices.DeleteFunc(st.Equips, dropSuit)
	st.Equips = append(st.Equips, fashionWorn(16, "suit_hat_only", "Suit", 180))
	if layers := fashionLayersOf(st, 1); layers.suit != nil || layers.suitHidden != nil {
		t.Fatalf("整套不可用仍给了头模：%v", suit)
	}
	if layers := cosmeticLayersOf(st); layers.Any() {
		t.Fatalf("整套不可用不应有装饰层：%+v", layers)
	}
	if got := entergen.EquipSlotModel(st, entergen.EquipSlotHat); got != equipLook[entergen.EquipSlotHat] {
		t.Fatalf("整套不可用时帽位应是真实装备帽：%q", got)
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

// 帽 / 裤 / 鞋外观包列的三态（用户 2026-12-05「按试穿逻辑改」；客户端 form_new_rp_arm try_put_on）：
// >0＝服装自带模型；0 / 缺列且 ItemType 不是 180（时装外套）＝保留身上的装备件；-1、或整套
// （180）的 0 / 缺列＝不渲染。此前是「有衣没裤就整体装」一刀切，外套没写裤这列也会把真实
// 裤 / 鞋 / 帽盖掉。这里钉装饰层给出的模型与不渲染部位；三条通道与 61 切档帧见
// displaymode_test.go TestDisplayOutfitPartStates。
func TestFashionLayersPartStates(t *testing.T) {
	_, pl := cardFixture(t)
	st := &pl.roleState
	for _, tc := range []struct {
		slot    int
		config  string
		item    rolestate.EquipItem
		mode    int32
		models  map[string]string // 这一层应给的部位模型
		hidden  []string          // 这一层声明不渲染的部位（升序）
		comment string
	}{
		{17, "fashion_coat_keep", fashionWorn(17, "fashion_coat_keep", "FashionCoat", 141), 2,
			map[string]string{"Cloth": fashionTestCoatCloth}, []string{"Pants"}, "天涯型：帽 / 鞋写 0＝保留装备件，裤 -1"},
		{17, "fashion_coat_none", fashionWorn(17, "fashion_coat_none", "FashionCoat", 141), 2,
			map[string]string{"Cloth": fashionTestCoatCloth}, nil, "三列都没写：都保留装备件（有衣没裤也不是整体装）"},
		{17, "fashion_coat_mix", fashionWorn(17, "fashion_coat_mix", "FashionCoat", 141), 2,
			map[string]string{"Cloth": fashionTestCoatCloth, "Pants": cardTestPantsPack}, []string{"Shoes"}, "自带裤、鞋 -1、帽缺列"},
		{17, "fashion_coat_p", fashionWorn(17, "fashion_coat_p", "FashionCoat", 141), 2,
			map[string]string{"Cloth": fashionTestCoatCloth, "Pants": cardTestPantsPack}, nil, "分件外套：鞋 / 帽缺列＝保留装备件"},
		{16, "suit_zero", fashionWorn(16, "suit_zero", "Suit", 180), 1,
			map[string]string{"Cloth": cardTestSuitACloth}, []string{"Hat", "Pants", "Shoes"}, "整套写 0 同缺列：不渲染"},
		{16, "suit_parts", fashionWorn(16, "suit_parts", "Suit", 180), 1,
			map[string]string{"Cloth": cardTestSuitACloth, "Pants": cardTestPantsPack}, []string{"Hat", "Shoes"}, "整套声明了裤，缺列的帽 / 鞋仍不渲染"},
		{16, "suit_181", fashionWorn(16, "suit_181", "Suit", 181), 1,
			map[string]string{"Cloth": cardTestSuitACloth}, nil, "ItemType 181 同 141：缺列＝保留装备件"},
	} {
		st.Equips = slices.DeleteFunc(st.Equips, func(e rolestate.EquipItem) bool { return slices.Contains(fashionSlots(), e.Slot) })
		st.Equips = append(st.Equips, tc.item)
		st.ShowEquipType = tc.mode
		layers := cosmeticLayersOf(st)
		gotModels, gotHidden := layers.Suit, layers.SuitHidden
		if tc.mode == 2 {
			gotModels, gotHidden = layers.Pieces, layers.PiecesHidden
		}
		if !mapsEqual(gotModels, tc.models) {
			t.Fatalf("%s（%s）：模型=%v want %v", tc.config, tc.comment, gotModels, tc.models)
		}
		if !slices.Equal(sortedHidden(gotHidden), tc.hidden) {
			t.Fatalf("%s（%s）：不渲染部位=%v want %v", tc.config, tc.comment, sortedHidden(gotHidden), tc.hidden)
		}
	}
}

// mapsEqual 两张串表相等（nil 与空表同值）。
func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}

// C2S 19 穿戴 / 卸下：背包有件走穿装主链；没有就按 equipment.ini 造一件装进栏位（旧件退回
// 背包）；右键卸下退回分类页（背包满拒收）；性别门槛；非服装件 / 目录外 / 属性名不认零帧。
// 显示跟档位：时装档显示分件、身份装档显示整套，61 切档即时换模型。
func TestFashionWear19(t *testing.T) {
	s, pl := cardFixture(t)
	st := &pl.roleState
	st.ShowEquipType = 2 // 时装档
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
	// 只穿了一顶时装帽：帽是分件的，身体仍是装备外观；头模在位只占 Hat，外观组里没有 Hair
	// （官服运行期从不碰 Hair，2026-12-09 订正——此前这里带 Hair=""）。
	if appearance["ShowEquipType"] != "2" || appearance["Hat"] != fashionTestHat ||
		appearance["Cloth"] != `obj\char\b_jianghu001\b_cloth001` {
		t.Fatalf("外观=%v", appearance)
	}
	if _, has := appearance["Hair"]; has || cardFramesCarryHair(t, frames) {
		t.Fatalf("时装帽在位不该动 Hair：%v", appearance)
	}
	// 背包没有的整套：造件穿上（Seq / UID 现发；造出来的件是绑定件）。时装档不显示整套。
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
	if appearance["Cloth"] != `obj\char\b_jianghu001\b_cloth001` || appearance["Hat"] != fashionTestHat {
		t.Fatalf("时装档不显示整套（分件的帽照旧、身体是装备）：%v", appearance)
	}
	// 切到身份装档（61；官服切档帧序）：ShowEquipType 单值帧 → 与切档前相比变了的部位各一帧模型
	// 单值帧（序帽 / 衣 / 裤 / 鞋）。整套头模顶掉时装帽（分件不在这一档）；suit_a 是整体装（有衣
	// 没裤），它没声明的裤 / 鞋不渲染：运行期回空串（官服切北原身份装，帽 / 裤 / 鞋三个单值帧
	// 都是空串），不是空槽的裸身 000 族——那是江湖装的默认装，夹具没穿裤时推裸身就是把默认装
	// 并进身份装档。
	frames = cardCapture(t, pl, func() { s.handleShowEquipType(pl, attireMsg(61, 1, "")) })
	if len(frames) != 5 || frames[0][0] != 0x10 {
		t.Fatalf("切到身份装档应发 5 帧：%x", frames)
	}
	if appearance = cardFrameProps(t, frames[0]); len(appearance) != 1 || appearance["ShowEquipType"] != "1" {
		t.Fatalf("首帧应是 ShowEquipType 单值帧：%v", appearance)
	}
	if models := cardSlotModelFrames(t, frames[1:]); len(models) != 4 ||
		models[0] != [2]string{"Hat", cardTestSuitAHat} || models[1] != [2]string{"Cloth", cardTestSuitACloth} ||
		models[2] != [2]string{"Pants", ""} || models[3] != [2]string{"Shoes", ""} {
		t.Fatalf("切档后的部位帧=%v", models)
	}
	// 换一套（这套没声明头模）：旧件退回装备页；卸下带帽整套不动 Hair（官服运行期零 Hair 帧——
	// 此前卸下的那一帧回推发型），穿上后被整套盖住的帽位回空串。
	frames = cardCapture(t, pl, func() { s.handleFashionSuit(pl, cardMsg(cardInt(19), cardInt(1), cardText("suit_b"))) })
	if worn, _ := equipAt(st, 16); worn.ConfigID != "suit_b" {
		t.Fatalf("换装后=%v", worn)
	}
	if back := treasureRowOf(pl, "suit_a"); back == nil || back.ViewID != 2 || back.EquipType != "Suit" || back.UID == "" {
		t.Fatalf("旧件应退回装备页：%+v", back)
	}
	all := cardAppearanceFrames(t, frames)
	if len(all) != 2 || cardFramesCarryHair(t, frames) {
		t.Fatalf("换整套应是两帧外观整刷、且不该有任何 Hair 帧：%v", all)
	}
	appearance = all[len(all)-1]
	if appearance["Cloth"] != `obj\char\b_suit_f\b_cloth_f` {
		t.Fatalf("换成没头模的整套：%v", appearance)
	}
	// 没头模的整套是 180：帽位被它盖住，单值帧通道回空串（外观组照旧不带 Hat）。
	if _, has := appearance["Hat"]; has {
		t.Fatalf("没头模的整套不应带 Hat：%v", appearance)
	}
	if got := entergen.EquipSlotModel(st, entergen.EquipSlotHat); got != "" {
		t.Fatalf("换成没头模的整套后帽位应回空串：%q", got)
	}
	// 右键卸下（旧 / 新面板的属性名都认）：件退回它的分类页。身份装档没有整套了 → 回落装备外观。
	frames = cardCapture(t, pl, func() { s.handleFashionSuit(pl, cardMsg(cardInt(19), cardInt(2), cardText("Suit"))) })
	if _, still := equipAt(st, 16); still || treasureRowOf(pl, "suit_b") == nil {
		t.Fatalf("卸下后槽 16=%v 包=%+v", st.Equips, st.BagItems)
	}
	if frames[0][0] != 0x19 || binary.LittleEndian.Uint16(frames[0][3:]) != 16 {
		t.Fatalf("卸下应先删槽行：%x", frames[0])
	}
	appearance, at := cardAppearanceOf(t, frames)
	if appearance["Cloth"] != `obj\char\b_jianghu001\b_cloth001` {
		t.Fatalf("卸下整套后身份装档应回落装备外观：%v", appearance)
	}
	if models := cardSlotModelFrames(t, frames[at+1:]); len(models) != 4 || models[3] != [2]string{"Hat", entergen.HairModel(st)} {
		t.Fatalf("卸下整套后四槽应回推（帽位回发型）：%v", models)
	}
	// 切到时装档：时装帽分件显示——帽位发单值帧；衣裤鞋没变不发，Hair 不动（官服切档只发变了的
	// 部位、从不发 Hair；此前这里同批发一帧 Hair=""）。
	frames = cardCapture(t, pl, func() { s.handleShowEquipType(pl, attireMsg(61, 2, "")) })
	if len(frames) != 2 || cardFrameProps(t, frames[0])["ShowEquipType"] != "2" || cardFramesCarryHair(t, frames) {
		t.Fatalf("切到时装档=%x", frames)
	}
	if hat := cardFrameProps(t, frames[1]); len(hat) != 1 || hat["Hat"] != fashionTestHat {
		t.Fatalf("切到时装档的帽位帧=%v", hat)
	}
	// 再卸下时装帽：没有装饰头模了，帽位回填发型；Hair 照旧不动。
	frames = cardCapture(t, pl, func() { s.handleFashionSuit(pl, cardMsg(cardInt(19), cardInt(2), cardText("FashionHat"))) })
	if _, still := equipAt(st, 18); still {
		t.Fatal("时装帽应卸下")
	}
	appearance, _ = cardAppearanceOf(t, frames)
	if _, has := appearance["Hair"]; has || cardFramesCarryHair(t, frames) {
		t.Fatalf("卸下时装帽后不该推 Hair（官服从不碰它）：%v", appearance)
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
	// 目录计数含分件装夹具 suit_parts / fashion_coat_p（displaymode_test 的整体装 ↔ 分件装互换用）与
	// 外观包列三态夹具 fashion_coat_keep / _none / _mix、suit_zero / suit_181。
	if out := nc.String(); !strings.Contains(out, "已激活 0 套") || !strings.Contains(out, "suit:7") ||
		!strings.Contains(out, "fashioncoat:5") || !strings.Contains(out, "显示档位 0（江湖装）") {
		t.Fatalf("list=%s", out)
	}
	s.gmFashion(pl, nc, []string{"fashion", "who", "grantall"})
	if len(pl.roleState.Fashion.Suits) != 15 || !strings.Contains(nc.String(), "新激活 15 套") {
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
	if !strings.Contains(nc.String(), "已重建（15 行）") {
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
	st.ShowEquipType = 1 // 身份装档才显示整套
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
	if cardFramesCarryHair(t, frames) {
		t.Fatal("拖上整套（头模新在位）不该有 Hair 帧——官服运行期从不碰 Hair")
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
	if cardFramesCarryHair(t, frames) {
		t.Fatal("拖下整套（头模撤了）不该回推 Hair——官服运行期从不碰 Hair")
	}
	// 普通槽（衣）拖下：只有那一槽的模型单值帧，没有四槽整推。
	frames = cardCapture(t, pl, func() { s.moveUnequip(pl, entergen.EquipSlotCloth, wire, 0) })
	if models = cardSlotModelFrames(t, frames); len(models) != 1 || models[0][0] != "Cloth" {
		t.Fatalf("普通槽拖下不应整推四槽：%v", models)
	}
}

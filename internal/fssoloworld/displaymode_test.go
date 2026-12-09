package fssoloworld

// displaymode_test.go 显示跟人物面板档位走（用户 2026-12-05 口径；官服 大号 / 小号服装切换 抓包）：
// 同一身穿戴（真实装备 + 身份装 + 时装分件 + 卡牌 / 武器卡 / 装饰卡 / 面具卡）在江湖装 / 身份装 /
// 时装三档下各显示什么——0 江湖装＝真实装备（含图纸）＋在用的卡牌顶在装备上，1 身份装＝栏位里的
// 整套，2 时装＝栏位里的分件；选中的那一样没有就回落装备外观（不带卡）；武器卡 / 面具卡不跟档位。
// 不渲染的部位按服装表的帽 / 裤 / 鞋外观包列逐部位判（用户 2026-12-05「按试穿逻辑改」；此前是
// 「有衣没裤」一刀切）：-1、整套（180）的 0 / 缺列不渲染——不露出真实装备，也不带江湖装的默认装
// （运行期单值帧回空串、0x0D 不带，官服线型）；非整套的 0 / 缺列保留身上的装备件；
// 61 切档的帧序（官服：ShowEquipType 单值帧 → 技能表 → 变化的部位各一帧）；生效技能表跟显示、
// View40 技能行跟穿戴；任何一串操作后客户端手里的外观 ≡ 重新物化 0x0D。
// 数据树复用 card_test.go 的 writeCardTree。

import (
	"encoding/binary"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// 真实装备四件（男）：衣是夹具自带的布衣，裤 / 鞋按系号推模型，帽走外观数据。
const (
	equipCloth = `obj\char\b_jianghu001\b_cloth001`
	equipPants = `obj\char\b_jianghu002\b_pants002`
	equipShoes = `obj\char\b_jianghu002\b_shoes002`
	// 空槽基线（裸身 000 族）＝江湖装的默认装：没穿装备时显示的就是它。整体装盖住的部位不是
	// 它——运行期回空串、0x0D 不带（不渲染）。
	barePants = `obj\char\b_jianghu000\b_pants000`
	bareShoes = `obj\char\b_jianghu000\b_shoes000`
)

// dressInEquipment 身体四槽穿齐真实装备：回落断言对的都是真实装备件，不是裸身。
func dressInEquipment(st *rolestate.RoleState) {
	st.Equips = append(st.Equips,
		rolestate.EquipItem{Slot: 4, ConfigID: "pants_b0002", EquipType: "Pants", ItemType: 142, Seq: 102, UID: "u-pants"},
		rolestate.EquipItem{Slot: 8, ConfigID: "shoes_b0002", EquipType: "Shoes", ItemType: 143, Seq: 104, UID: "u-shoes"},
		rolestate.EquipItem{Slot: 1, ConfigID: "helmet_daxia_30301", EquipType: "Hat", ItemType: 140, Seq: 103, UID: "u-hat"},
	)
}

// swapEquip 把身上某件 ConfigID 的装备换成另一件（整体装 ↔ 分件装互换用）。
func swapEquip(st *rolestate.RoleState, from string, to rolestate.EquipItem) {
	for i := range st.Equips {
		if st.Equips[i].ConfigID == from {
			st.Equips[i] = to
		}
	}
}

// displayFixture 同一身穿戴：真剑 / 真实装备衣裤鞋帽，身份装整套 suit_a（衣 + 帽）、时装
// 三件，衣卡 9（衣 + 帽）、剑卡 5、披风卡 300、面具卡 310。
func displayFixture(t *testing.T) (*Server, *Player) {
	t.Helper()
	s, pl := cardFixture(t)
	st := &pl.roleState
	dressInEquipment(st)
	st.Equips = append(st.Equips,
		fashionWorn(16, "suit_a", "Suit", 180),
		fashionWorn(17, "fashion_coat_a", "FashionCoat", 141),
		fashionWorn(18, "fashion_hat_a", "FashionHat", 140),
		fashionWorn(19, "fashion_shoes_a", "FashionShoes", 143),
	)
	st.Cards.Collected = []int32{5, 9, 300, 310}
	st.Cards.Equipped = []int32{9, 5, 300, 310}
	return s, pl
}

// 同一身穿戴在三档下各显示什么：江湖装档是真实装备 + 卡牌顶在装备上（卡没声明的部位仍是装备）；
// 身份装档是整套；时装档是分件；选中的那一样没有就回落装备外观（不带卡）。武器卡三档都在。
func TestDisplayModes(t *testing.T) {
	_, pl := displayFixture(t)
	st := &pl.roleState

	// 江湖装：卡声明了的衣帽是卡的，卡没声明的裤鞋是真实装备；披风卡在；武器是剑卡的。
	if layers := cosmeticLayersOf(st); layers.Suit != nil || layers.Pieces != nil ||
		layers.Cards["Cloth"] != cardTestCloth || layers.Cards["Hat"] != cardTestHat ||
		layers.Weapon != cardTestSword || layers.Cloak != cardTestCloak || layers.MaskCard != 310 {
		t.Fatalf("江湖装档的装饰层=%+v", layers)
	}
	props := displayProps(t, st)
	for name, value := range map[string]string{
		"ShowEquipType": "0", "Cloth": cardTestCloth, "Pants": equipPants, "Shoes": equipShoes,
		"Hat": cardTestHat, "Weapon": cardTestSword, "WeaponMode": "sword1_1", "ActionSet": "2h",
		"Cloak": cardTestCloak,
	} {
		if props[name] != value {
			t.Fatalf("江湖装档 %s=%q want %q（外观=%v）", name, props[name], value, props)
		}
	}
	// 外观组从不带 Hair（卡帽 / 整套头模 / 时装帽在位都只占 Hat；官服 Hair 恒为建角发型、运行期
	// 从不推，2026-12-09 订正——此前头模在位带 Hair=""）。三档都查。
	noHair := func(where string) {
		t.Helper()
		if _, has := props["Hair"]; has {
			t.Fatalf("%s 外观组不该带 Hair：%v", where, props)
		}
	}
	noHair("江湖装档")

	// 身份装：整套声明的衣帽；suit_a 是整套（ItemType 180），缺列的裤 / 鞋不渲染（不是真实装备，
	// 也不是江湖装的默认装），时装 / 卡牌 / 披风不显示；武器卡照旧。
	st.ShowEquipType = 1
	if layers := cosmeticLayersOf(st); layers.Cards != nil || layers.Pieces != nil || layers.MaskCard != 310 ||
		layers.Suit["Cloth"] != cardTestSuitACloth || layers.Cloak != "" || layers.Weapon != cardTestSword {
		t.Fatalf("身份装档的装饰层=%+v", layers)
	}
	props = displayProps(t, st)
	for name, value := range map[string]string{
		"ShowEquipType": "1", "Cloth": cardTestSuitACloth, "Hat": cardTestSuitAHat,
		"Weapon": cardTestSword, "WeaponMode": "sword1_1",
	} {
		if props[name] != value {
			t.Fatalf("身份装档 %s=%q want %q（外观=%v）", name, props[name], value, props)
		}
	}
	noHair("身份装档")
	// 被整体装盖住的槽不进外观组（切档时单值帧显式回空串，见 TestDisplayModeSwitchFrames）。
	for _, name := range []string{"Pants", "Shoes", "Cloak"} {
		if _, has := props[name]; has {
			t.Fatalf("身份装档不应带 %s：%v", name, props)
		}
	}

	// 时装：分件声明的衣帽鞋（帽是单件时装帽，压过外套捎带的）；外套声明裤不渲染、它的衣在显示
	// → 裤不渲染；卡牌 / 披风不显示；武器卡照旧。
	st.ShowEquipType = 2
	if layers := cosmeticLayersOf(st); layers.Suit != nil || layers.Cards != nil || layers.MaskCard != 310 ||
		layers.Pieces["Shoes"] != fashionTestShoes || layers.Pieces["Cloth"] != fashionTestCoatCloth ||
		layers.Weapon != cardTestSword || layers.Cloak != "" {
		t.Fatalf("时装档的装饰层=%+v", layers)
	}
	props = displayProps(t, st)
	for name, value := range map[string]string{
		"ShowEquipType": "2", "Cloth": fashionTestCoatCloth, "Shoes": fashionTestShoes, "Hat": fashionTestHat,
		"Weapon": cardTestSword, "WeaponMode": "sword1_1", "ActionSet": "2h",
	} {
		if props[name] != value {
			t.Fatalf("时装档 %s=%q want %q（外观=%v）", name, props[name], value, props)
		}
	}
	noHair("时装档")
	for _, name := range []string{"Pants", "Cloak"} {
		if _, has := props[name]; has {
			t.Fatalf("时装档不应带 %s：%v", name, props)
		}
	}

	// 选中的那一样没有 → 回落装备外观（不带卡）：身份装档卸掉整套；时装档脱光卡牌与分件。
	if _, ok := equipAt(st, 16); !ok {
		t.Fatal("夹具应穿着整套")
	}
	st.Equips = slices.DeleteFunc(st.Equips, func(e rolestate.EquipItem) bool { return e.Slot == 16 })
	st.ShowEquipType = 1
	if layers := cosmeticLayersOf(st); layers.Cards != nil || layers.Suit != nil || layers.Pieces != nil || layers.Cloak != "" {
		t.Fatalf("身份装档没穿整套：身体与装饰卡都不该有（卡不在这一档）=%+v", layers)
	}
	if props = displayProps(t, st); props["ShowEquipType"] != "1" || props["Cloth"] != equipCloth ||
		props["Pants"] != equipPants || props["Shoes"] != equipShoes || props["Hat"] != attireHatModel {
		t.Fatalf("身份装档没穿整套应回落装备外观：%v", props)
	}
	st.Cards.Equipped = nil
	st.Equips = slices.DeleteFunc(st.Equips, func(e rolestate.EquipItem) bool { return e.Slot >= 17 && e.Slot <= 19 })
	st.ShowEquipType = 2
	if layers := cosmeticLayersOf(st); layers.Any() {
		t.Fatalf("时装档什么都没穿的装饰层=%+v", layers)
	}
	if props = displayProps(t, st); props["ShowEquipType"] != "2" || props["Cloth"] != equipCloth || props["Hat"] != attireHatModel {
		t.Fatalf("时装档什么都没穿应回落装备外观：%v", props)
	}
}

// 逐部位回落（用户 2026-12-04：身体部分也一样，回落线只有两条）：江湖装档下只有帽卡 / 裤鞋卡
// 这类小件，或者卡牌有衣但没声明全——没声明的部位都是真实装备（帽位是真实装备帽，不是发型）；
// 时装分件同理（时装档）。声明不渲染的部位（外套裤鞋 -1、整套缺列）不渲染。
// 末尾钉住回落线只有两条、互不回落。
func TestDisplayPerPartFallback(t *testing.T) {
	_, pl := cardFixture(t)
	st := &pl.roleState
	dressInEquipment(st)
	st.ShowEquipType = 0
	st.Cards.Collected = []int32{40, 41, 42}
	// want 四槽断言：期望给空串＝被整体装盖住——外观组不带这个槽（切档时单值帧回空串）。
	want := func(props map[string]string, cloth, pants, shoes, hat string) {
		t.Helper()
		for name, want := range map[string]string{"Cloth": cloth, "Pants": pants, "Shoes": shoes, "Hat": hat} {
			if (want == "") == (props[name] != "") || (want != "" && props[name] != want) {
				t.Fatalf("外观=%v want 衣 %q 裤 %q 鞋 %q 帽 %q", props, cloth, pants, shoes, hat)
			}
		}
	}

	// 一张帽卡：帽是卡的，衣裤鞋都是装备。
	st.Cards.Equipped = []int32{41}
	if layers := cosmeticLayersOf(st); len(layers.Cards) != 1 || layers.Cards["Hat"] != cardTestHatOnly {
		t.Fatalf("只穿帽卡的装饰层=%+v", layers)
	}
	props := displayProps(t, st)
	want(props, equipCloth, equipPants, equipShoes, cardTestHatOnly)
	if _, has := props["Hair"]; has {
		t.Fatalf("卡头模在位也不动 Hair——外观组不该带它（官服 Hair 恒为建角发型）：%v", props)
	}
	// 一张裤鞋卡：裤鞋是卡的，衣帽都是装备。
	st.Cards.Equipped = []int32{42}
	props = displayProps(t, st)
	want(props, equipCloth, cardTestPantsOnly, cardTestShoesOnly, attireHatModel)
	if _, has := props["Hair"]; has {
		t.Fatalf("真实装备帽不动发型：%v", props)
	}
	// 裤鞋卡再加一张衣卡（衣裤鞋都声明了）：衣裤鞋都是卡的，帽位仍是真实装备帽——卡牌有衣也
	// 只是分件，没声明的部位照常回落真实装备（只有整体装才盖）。
	st.Cards.Equipped = []int32{42, 40}
	props = displayProps(t, st)
	want(props, `obj\char\b_card\cloth40`, cardTestPantsOnly, cardTestShoesOnly, attireHatModel)

	// 时装分件同理（时装档，卡不显示）：只穿一件时装帽，衣裤鞋都是装备；再穿上整体外套
	// fashion_coat_a（声明衣帽、裤鞋 -1）——衣是外套的、帽是单件时装帽的，裤鞋不渲染；换成声明了
	// 裤的分件外套 fashion_coat_p（141，鞋 / 帽缺列＝保留装备件）——裤是外套的，鞋回到真实装备。
	st.Cards.Equipped = nil
	st.ShowEquipType = 2
	st.Equips = append(st.Equips, fashionWorn(18, "fashion_hat_a", "FashionHat", 140))
	props = displayProps(t, st)
	want(props, equipCloth, equipPants, equipShoes, fashionTestHat)
	st.Equips = append(st.Equips, fashionWorn(17, "fashion_coat_a", "FashionCoat", 141))
	props = displayProps(t, st)
	want(props, fashionTestCoatCloth, "", "", fashionTestHat)
	swapEquip(st, "fashion_coat_a", fashionWorn(17, "fashion_coat_p", "FashionCoat", 141))
	props = displayProps(t, st)
	want(props, fashionTestCoatCloth, cardTestPantsPack, equipShoes, fashionTestHat)

	// 回落线只有两条（身份装 > 装备、卡牌 > 装备），互不回落：江湖装档只穿帽卡时，身上穿着身份装
	// 整套也不显示它——身体仍是装备外观（帽是卡的）；身份装档显示的是整套（帽卡不顶上来），卸掉
	// 整套回落装备外观而不是帽卡。
	st.Cards.Equipped = []int32{41}
	st.Equips = slices.DeleteFunc(st.Equips, func(e rolestate.EquipItem) bool { return e.Slot == 17 || e.Slot == 18 })
	st.Equips = append(st.Equips, fashionWorn(16, "suit_a", "Suit", 180))
	st.ShowEquipType = 0
	if layers := cosmeticLayersOf(st); layers.Suit != nil || layers.Pieces != nil || len(layers.Cards) != 1 {
		t.Fatalf("江湖装档只穿帽卡（身上有身份装）的装饰层=%+v", layers)
	}
	props = displayProps(t, st)
	want(props, equipCloth, equipPants, equipShoes, cardTestHatOnly)
	st.ShowEquipType = 1
	props = displayProps(t, st)
	want(props, cardTestSuitACloth, "", "", cardTestSuitAHat)
	// 整套换成声明了裤的 suit_parts：裤是整套的，缺列的鞋 / 帽仍不渲染（整套 180 的缺列不分
	// 有没有裤）。
	swapEquip(st, "suit_a", fashionWorn(16, "suit_parts", "Suit", 180))
	props = displayProps(t, st)
	want(props, cardTestSuitACloth, cardTestPantsPack, "", "")
	swapEquip(st, "suit_parts", fashionWorn(16, "suit_a", "Suit", 180))
	st.Equips = slices.DeleteFunc(st.Equips, func(e rolestate.EquipItem) bool { return e.Slot == 16 })
	if layers := cosmeticLayersOf(st); layers.Any() {
		t.Fatalf("身份装档没穿整套（身上有帽卡）的装饰层=%+v", layers)
	}
	props = displayProps(t, st)
	want(props, equipCloth, equipPants, equipShoes, attireHatModel)
}

// cardOtherPropFrames 帧序里不是「身体四槽模型单值帧」的 0x10 帧（切档的装饰收口帧等）的属性表。
func cardOtherPropFrames(t *testing.T, frames [][]byte) []map[string]string {
	t.Helper()
	var out []map[string]string
	for _, f := range frames {
		if len(f) < 12 || f[0] != 0x10 {
			continue
		}
		props := cardFrameProps(t, f)
		if len(props) == 1 && slices.Contains([]string{"Cloth", "Pants", "Shoes", "Hat"}, firstKey(props)) {
			continue
		}
		out = append(out, props)
	}
	return out
}

func firstKey(m map[string]string) string {
	for k := range m {
		return k
	}
	return ""
}

// 61 切档的帧序（官服 大号 / 小号服装切换 抓包）：ShowEquipType 单值帧 → 生效技能表对齐（衣服卡
// 的技能行只在江湖装档：离开清、回来加；View40 技能行不动）→ 与切档前相比变了的身体部位各一帧
// 模型单值帧，序帽 / 衣 / 裤 / 鞋 → 装饰属性收口（披风卡只在江湖装档）。武器三属性不发（官服切档
// 从不发 Weapon）；面具不动（三档都戴）。
func TestDisplayModeSwitchFrames(t *testing.T) {
	s, pl := displayFixture(t)
	st := &pl.roleState
	s.pushCardRecords(pl) // 登录态：技能表 / 面具 / 装饰属性 memo 已对齐
	skills := strings.Join(pl.cosmetic.skills, ",")
	if skills != "fwz_test_01,fwz_test_02" {
		t.Fatalf("夹具的穿戴技能=%q", skills)
	}
	switchTo := func(show int32) (slots [][2]string, tail []map[string]string, masks [][2]string, dels, adds int) {
		t.Helper()
		frames := cardCapture(t, pl, func() { s.handleShowEquipType(pl, attireMsg(61, show, "")) })
		if len(frames) == 0 || frames[0][0] != 0x10 {
			t.Fatalf("切到 %d：首帧应是 ShowEquipType 单值帧：%x", show, frames)
		}
		if first := cardFrameProps(t, frames[0]); len(first) != 1 || first["ShowEquipType"] != strconv.Itoa(int(show)) {
			t.Fatalf("切到 %d：首帧=%v", show, first)
		}
		// 技能表的帧紧跟在后面（没有就零帧），再往后才是不带记录号的 0x10。
		rest := frames[1:]
		at := 0
		for at < len(rest) && rest[at][0] != 0x10 {
			at++
		}
		for _, f := range rest[at:] {
			for name := range cardFrameProps(t, f) {
				if slices.Contains([]string{"Weapon", "ActionSet", "ShotWeapon", "ShowEquipType"}, name) {
					t.Fatalf("切到 %d：切档不应发 %s：%x", show, name, rest[at:])
				}
			}
		}
		if got := len(cardDelRows(frames, 324)) + len(cardDelRows(frames, 315)); got != 0 || attireRecordRows(frames, 324) != 0 {
			t.Fatalf("切到 %d：切档不应动 UseCardRec / FashionSuitRec：%x", show, frames)
		}
		return cardSlotModelFrames(t, rest[at:]), cardOtherPropFrames(t, rest[at:]), cardMaskFrames(frames),
			len(cardDelRows(frames, 326)), attireRecordRows(frames, 326)
	}
	one := func(props map[string]string, name, value string) bool {
		return len(props) == 1 && props[name] == value
	}

	// 江湖装 → 时装：卡衣帽换成分件的、鞋换成时装鞋、外套声明裤不渲染 → 裤回空串；披风卡不在
	// 这一档 → 收口帧回空；衣服卡的技能行撤掉（表里只剩武器卡的）；面具不动。
	slots, tail, masks, dels, adds := switchTo(2)
	if want := [][2]string{{"Hat", fashionTestHat}, {"Cloth", fashionTestCoatCloth}, {"Pants", ""}, {"Shoes", fashionTestShoes}}; !slices.Equal(slots, want) {
		t.Fatalf("切到时装的部位帧=%v want %v", slots, want)
	}
	if len(tail) != 1 || !one(tail[0], "Cloak", "") {
		t.Fatalf("切到时装的收口帧=%v", tail)
	}
	if len(masks) != 0 {
		t.Fatalf("切档不应动面具：%v", masks)
	}
	if dels != 2 || adds != 1 {
		t.Fatalf("切到时装 CardSkillRec：删 %d 加 %d", dels, adds)
	}
	if got := strings.Join(displayedCardSkills(st), ","); got != "fwz_test_01" {
		t.Fatalf("时装档在显示的技能=%q", got)
	}

	// 时装 → 身份装：衣帽换成整套的、鞋回空串（裤两档都不渲染 → 不发）；技能表、披风、面具都没变。
	slots, tail, masks, dels, adds = switchTo(1)
	if want := [][2]string{{"Hat", cardTestSuitAHat}, {"Cloth", cardTestSuitACloth}, {"Shoes", ""}}; !slices.Equal(slots, want) {
		t.Fatalf("切到身份装的部位帧=%v want %v", slots, want)
	}
	if len(tail) != 0 || len(masks) != 0 || dels != 0 || adds != 0 {
		t.Fatalf("切到身份装不应有收口 / 面具 / 技能表帧：%v %v %d %d", tail, masks, dels, adds)
	}

	// 身份装 → 江湖装：衣帽裤鞋全换回卡与装备；披风卡回来；衣服卡的技能行加回。
	slots, tail, masks, dels, adds = switchTo(0)
	if want := [][2]string{{"Hat", cardTestHat}, {"Cloth", cardTestCloth}, {"Pants", equipPants}, {"Shoes", equipShoes}}; !slices.Equal(slots, want) {
		t.Fatalf("切回江湖装的部位帧=%v want %v", slots, want)
	}
	if len(tail) != 1 || !one(tail[0], "Cloak", cardTestCloak) {
		t.Fatalf("切回江湖装的收口帧=%v", tail)
	}
	if len(masks) != 0 || dels != 1 || adds != 2 {
		t.Fatalf("切回江湖装：面具 %v CardSkillRec 删 %d 加 %d", masks, dels, adds)
	}
	// View40 技能行跟穿戴：整段切档一次都没动。
	if strings.Join(pl.cosmetic.skills, ",") != skills || strings.Join(activeCardSkills(st), ",") != skills ||
		strings.Join(displayedCardSkills(st), ",") != skills {
		t.Fatalf("切档后技能 memo 错位：View40=%v 显示=%v", pl.cosmetic.skills, displayedCardSkills(st))
	}
	// 同值再切零帧。
	if frames := cardCapture(t, pl, func() { s.handleShowEquipType(pl, attireMsg(61, 0, "")) }); len(frames) != 0 {
		t.Fatalf("同值切档应零帧：%x", frames)
	}
}

// ---- 客户端外观 ≡ 重新物化（2026-12-04 审查回归） ----

// appearanceParityKeys 切档 / 穿脱会动、两条通道共有的外观属性：登录 / 重入走 0x0D，运行期走
// 0x10 属性帧（外观组＋四槽模型单值帧）。任何一串操作之后，客户端手里这几项都应等于此刻
// 重新物化会给的值——不等就是要重进才生效（审查抓到两处：登录后撤头模不回推发型；披风 /
// 腰饰 / 背饰装饰属性只在 0x0D 里带，运行期穿脱装饰卡、切档客户端看不到）。Weapon / ShotWeapon
// 2026-12-06 起在列：0x0D 按当前穿戴带（此前不带——真武器登录后不显示，见
// TestLoginMaterializeCarriesWeapon）。ActionSet 不在列：没穿武器时 0x0D 带 0h 基线、运行期
// 脱武器回空串（官服线型），同义空手。Hair 在列是为了守「运行期从不碰它」：2026-12-09 起恒为
// 建角发型，外观组与收口帧都不带，客户端手里的 Hair 只来自 0x0D（此前头模在位清空、撤掉回推）。
var appearanceParityKeys = []string{"ShowEquipType", "Cloth", "Pants", "Shoes", "Hat", "Hair", "Weapon", "ShotWeapon", "WeaponMode", "Cloak", "Waist", "CardDecorates"}

// decodePropsAt 按官方线型解一段属性区（名 → 值串；f32 / f64 / 对象给占符，宽串解成 UTF-16
// 文本），countAt 是属性个数的 u16 偏移、bodyAt 是属性区起点。
func decodePropsAt(t *testing.T, frame []byte, countAt, bodyAt int) map[string]string {
	t.Helper()
	out := map[string]string{}
	body := frame[bodyAt:]
	for i, n := 0, int(binary.LittleEndian.Uint16(frame[countAt:])); i < n; i++ {
		entry, ok := clientdata.PropertyByIndex(int(binary.LittleEndian.Uint16(body)))
		if !ok {
			t.Fatalf("属性号 %d 不在表里: %x", binary.LittleEndian.Uint16(body), frame[:min(len(frame), 32)])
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
			value, body = "f", body[4:]
		case 6: // f64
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
	if len(body) != 0 {
		t.Fatalf("属性区尾残留 %d 字节: %x", len(body), frame[:min(len(frame), 32)])
	}
	return out
}

// materializeProps 此刻重新物化（0x0D：属性个数在 61，属性区从 63 起）客户端会收到的属性。
func materializeProps(t *testing.T, s *Server, pl *Player) map[string]string {
	t.Helper()
	frame, err := entergen.AppearanceFrame(s.enterContext(pl, false))
	if err != nil {
		t.Fatal(err)
	}
	if len(frame) < 63 || frame[0] != 0x0D {
		t.Fatalf("不是 0x0D 物化帧：%x", frame[:min(len(frame), 16)])
	}
	return decodePropsAt(t, frame, 61, 63)
}

// applyPropFrames 把一串下行帧里的 0x10 属性帧依次落到 client（模拟客户端收属性：后写覆盖）。
func applyPropFrames(t *testing.T, client map[string]string, frames [][]byte) {
	t.Helper()
	for _, f := range frames {
		if len(f) >= 12 && f[0] == 0x10 {
			for name, value := range decodePropsAt(t, f, 10, 12) {
				client[name] = value
			}
		}
	}
}

// appearanceValue client 上的外观属性值（ShowEquipType 缺省 0＝0x0D 不带，其余缺省空串）。被
// 整体装盖住的部位两条通道说法不同但意思相同（这一部位不渲染）：0x0D 不带，运行期单值帧回
// 空串（官服线型）——空串与「不带」同义。
func appearanceValue(props map[string]string, name string) string {
	if value, has := props[name]; has {
		return value
	}
	if name == "ShowEquipType" {
		return "0"
	}
	return ""
}

// 同一身穿戴（displayFixture：真装备衣裤鞋帽＋整套＋时装三件＋衣帽卡 / 剑卡 / 披风卡 / 面具卡）
// 在三档各自登录后两两互切，再做运行期穿脱卡 / 卸穿身份装 / 脱穿真裤；每一步之后客户端手里的
// 外观属性都等于此刻重新物化会给的值。
func TestDisplayClientMatchesMaterialize(t *testing.T) {
	s, pl := displayFixture(t)
	st := &pl.roleState
	client := map[string]string{}
	where := ""
	parity := func() {
		t.Helper()
		want := materializeProps(t, s, pl)
		for _, name := range appearanceParityKeys {
			if got := appearanceValue(client, name); got != appearanceValue(want, name) {
				t.Fatalf("%s 后客户端 %s=%q，重新物化=%q\n客户端=%v\n物化=%v",
					where, name, got, appearanceValue(want, name), client, want)
			}
		}
	}
	act := func(label string, run func()) {
		t.Helper()
		where = label
		frames := cardCapture(t, pl, run)
		// 运行期从不碰 Hair（官服 36 份线路流的 0x10 / 0x2D / 0x2E 里带 Hair 的 0 条）：客户端手里的 Hair
		// 只来自 0x0D。切档 / 穿脱卡 / 卸穿身份装 / 脱穿真裤每一步都查。
		if cardFramesCarryHair(t, frames) {
			t.Fatalf("%s：运行期不该有 Hair 帧：%x", where, frames)
		}
		applyPropFrames(t, client, frames)
		parity()
	}
	login := func(mode int32) {
		t.Helper()
		st.ShowEquipType = mode
		client = materializeProps(t, s, pl)
		if client["Hair"] != entergen.HairModel(st) {
			t.Fatalf("档位 %d 登录的 0x0D Hair=%q want 建号发型 %q", mode, client["Hair"], entergen.HairModel(st))
		}
		act(fmt.Sprintf("档位 %d 登录的就绪簇", mode), func() { s.pushCardRecords(pl) })
	}
	switchTo := func(show int32) {
		act(fmt.Sprintf("61 → %d", show), func() { s.handleShowEquipType(pl, attireMsg(61, show, "")) })
	}

	for _, mode := range []int32{0, 1, 2} {
		login(mode)
		for _, next := range []int32{0, 1, 2} {
			switchTo(next)
		}
	}

	// 江湖装档运行期穿脱卡（卡在这一档显示）：全脱 → 逐张穿回 → 保存形象去掉披风卡。
	login(0)
	act("江湖装档全脱卡", func() { s.handleCard(pl, cardMsg(cardInt(180), cardInt(1))) })
	for _, id := range []string{"9", "5", "310", "300"} {
		act("江湖装档穿卡 "+id, func() { s.handleCard(pl, cardMsg(cardInt(180), cardInt(0), cardText(id))) })
	}
	act("江湖装档保存形象去掉披风卡", func() {
		s.handleCard(pl, cardMsg(cardInt(180), cardInt(11), cardInt(0), cardText("9"), cardText("5"), cardText("310")))
	})

	// 时装档运行期穿披风卡：卡不在这一档，看不见；切到江湖装档才出来；卸掉即消失。
	login(2)
	act("时装档穿披风卡", func() { s.handleCard(pl, cardMsg(cardInt(180), cardInt(0), cardText("300"))) })
	switchTo(0)
	act("江湖装档卸披风卡", func() { s.cardSave(pl, []int32{9, 5, 310}) })

	// 身份装档运行期：卸整套回装备外观、再造件穿上；真裤脱了（裤位空 → 裸身）再穿回。
	login(1)
	act("身份装档卸整套", func() { s.handleFashionSuit(pl, cardMsg(cardInt(19), cardInt(2), cardText("Suit"))) })
	act("身份装档穿整套", func() { s.handleFashionSuit(pl, cardMsg(cardInt(19), cardInt(1), cardText("suit_a"))) })
	wire := int32(entergen.BagWireViewOf(2))
	act("身份装档脱真裤", func() { s.moveUnequip(pl, entergen.EquipSlotPants, wire, 0) })
	view, slot, found := s.fashionBagIndexOf(pl, "pants_b0002")
	if !found {
		t.Fatal("脱下的裤应在装备页")
	}
	act("身份装档穿回真裤", func() {
		s.moveEquip(pl, int32(entergen.BagWireViewOf(view)), int32(slot), entergen.EquipSlotPants)
	})

	// 整体装 ↔ 分件装运行期互换（19 穿戴）：身份装档 suit_a（整体）→ suit_parts（分件）→ suit_a；
	// 时装档 fashion_coat_a（整体）→ fashion_coat_p（分件）→ fashion_coat_a。
	login(1)
	act("身份装档整体换分件", func() { s.handleFashionSuit(pl, cardMsg(cardInt(19), cardInt(1), cardText("suit_parts"))) })
	act("身份装档分件换整体", func() { s.handleFashionSuit(pl, cardMsg(cardInt(19), cardInt(1), cardText("suit_a"))) })
	login(2)
	act("时装档整体外套换分件", func() { s.handleFashionSuit(pl, cardMsg(cardInt(19), cardInt(1), cardText("fashion_coat_p"))) })
	act("时装档分件换整体", func() { s.handleFashionSuit(pl, cardMsg(cardInt(19), cardInt(1), cardText("fashion_coat_a"))) })
}

// 登录物化帧带武器（2026-12-06 用户报「新登录武器没有显示」）：客户端场景里的武器只认玩家对象的
// Weapon，不从装备行穿；官服有武器的号 0x0D 带 Weapon＋ActionSet（大号登陆 #302）。此前本服 0x0D
// 写死 ActionSet=0h、不带 Weapon——真武器要等运行期穿 / 脱那一下才出现，只有武器卡在位时靠登录
// 就绪簇补推的外观组顶上。现在 0x0D 自己带：没卡＝真武器的外观模型，武器卡在用＝卡模型（三档
// 都在；就绪簇照旧整刷一次，值相同）；运行期脱掉真武器仍回空串（官服线型）。
func TestLoginMaterializeCarriesWeapon(t *testing.T) {
	s, pl := displayFixture(t)
	st := &pl.roleState

	// 只穿真武器：0x0D 带 Weapon / ActionSet，不带 ShotWeapon / WeaponMode；就绪簇不再改武器。
	st.Cards.Equipped = nil
	client := materializeProps(t, s, pl)
	if client["Weapon"] != cardTestWeapon || client["ActionSet"] != "2h" {
		t.Fatalf("登录 0x0D Weapon/ActionSet=%q/%q, want %q/2h", client["Weapon"], client["ActionSet"], cardTestWeapon)
	}
	for _, name := range []string{"ShotWeapon", "WeaponMode"} {
		if value, has := client[name]; has {
			t.Fatalf("登录 0x0D 不应带 %s（=%q）", name, value)
		}
	}
	after := map[string]string{}
	for name, value := range client {
		after[name] = value
	}
	applyPropFrames(t, after, cardCapture(t, pl, func() { s.pushCardRecords(pl) }))
	if after["Weapon"] != cardTestWeapon || after["ActionSet"] != "2h" {
		t.Fatalf("就绪簇之后 Weapon/ActionSet=%q/%q", after["Weapon"], after["ActionSet"])
	}

	// 武器卡在用：三档的 0x0D 都是卡模型＋WeaponMode，ActionSet 仍跟手持武器。
	st.Cards.Equipped = []int32{5}
	for _, mode := range []int32{0, 1, 2} {
		st.ShowEquipType = mode
		props := materializeProps(t, s, pl)
		if props["Weapon"] != cardTestSword || props["WeaponMode"] != "sword1_1" || props["ActionSet"] != "2h" {
			t.Fatalf("档位 %d 登录 0x0D Weapon/WeaponMode/ActionSet=%q/%q/%q", mode, props["Weapon"], props["WeaponMode"], props["ActionSet"])
		}
	}

	// 运行期脱掉真武器：Weapon / ActionSet 回空串；重新物化不带 Weapon、ActionSet 回 0h 基线（都是空手）。
	st.ShowEquipType = 0
	client = materializeProps(t, s, pl)
	applyPropFrames(t, client, cardCapture(t, pl, func() {
		s.moveUnequip(pl, entergen.EquipSlotWeapon, int32(entergen.BagWireViewOf(2)), 0)
	}))
	if client["Weapon"] != "" || client["ActionSet"] != "" {
		t.Fatalf("脱武器后 Weapon/ActionSet=%q/%q, want 空串", client["Weapon"], client["ActionSet"])
	}
	refreshed := materializeProps(t, s, pl)
	if _, has := refreshed["Weapon"]; has || refreshed["ActionSet"] != "0h" {
		t.Fatalf("空手重新物化 Weapon（有=%v）/ActionSet=%q", has, refreshed["ActionSet"])
	}
}

// 江湖装的默认装（一件真装备都没穿＝裸身 000 族）不能并进身份装 / 时装档显示（用户 2026-12-05
// 报「身份装这栏把默认装并入显示列表」；官服切北原身份装：帽 / 裤 / 鞋三个单值帧都是空串）：
// 整体装在显示时它盖住的部位——0x0D 不带，运行期切档单值帧回空串；切回江湖装档才是默认装；
// 分件装没声明的部位照常落到默认装（回落线只有两条）。切档只发变了的部位，序帽 / 衣 / 裤 / 鞋。
func TestDisplayWholeBodyNoDefaultOutfit(t *testing.T) {
	s, pl := cardFixture(t)
	st := &pl.roleState
	const bareCloth = `obj\char\b_jianghu000\b_cloth000`
	// 一件真装备都不穿，只在栏位里放身份装整套（整体）与时装外套（整体）。
	st.Equips = append(st.Equips[:0],
		fashionWorn(16, "suit_a", "Suit", 180),
		fashionWorn(17, "fashion_coat_a", "FashionCoat", 141),
	)
	hair := entergen.HairModel(st)
	bare := [][2]string{{"Hat", hair}, {"Cloth", bareCloth}, {"Pants", barePants}, {"Shoes", bareShoes}}
	client := map[string]string{}
	where := ""
	parity := func() {
		t.Helper()
		want := materializeProps(t, s, pl)
		for _, name := range appearanceParityKeys {
			if got := appearanceValue(client, name); got != appearanceValue(want, name) {
				t.Fatalf("%s 后客户端 %s=%q，重新物化=%q\n客户端=%v\n物化=%v",
					where, name, got, appearanceValue(want, name), client, want)
			}
		}
	}
	expect := func(got, want [][2]string) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Fatalf("%s 后部位帧=%v want %v", where, got, want)
		}
	}
	switchTo := func(show int32) [][2]string {
		t.Helper()
		where = fmt.Sprintf("61 → %d", show)
		frames := cardCapture(t, pl, func() { s.handleShowEquipType(pl, attireMsg(61, show, "")) })
		if cardFramesCarryHair(t, frames) {
			t.Fatalf("%s：运行期不该有 Hair 帧：%x", where, frames)
		}
		applyPropFrames(t, client, frames)
		if len(frames) == 0 || frames[0][0] != 0x10 {
			t.Fatalf("%s 首帧应是 ShowEquipType 单值帧：%x", where, frames)
		}
		models := cardSlotModelFrames(t, frames[1:])
		parity()
		return models
	}
	act := func(label string, run func()) [][2]string {
		t.Helper()
		where = label
		frames := cardCapture(t, pl, run)
		if cardFramesCarryHair(t, frames) {
			t.Fatalf("%s：运行期不该有 Hair 帧：%x", where, frames)
		}
		applyPropFrames(t, client, frames)
		models := cardSlotModelFrames(t, frames)
		parity()
		return models
	}
	login := func(mode int32) map[string]string {
		t.Helper()
		where = fmt.Sprintf("档位 %d 登录", mode)
		st.ShowEquipType = mode
		client = materializeProps(t, s, pl)
		if client["Hair"] != hair { // 整套头模在位的档位也照带建号发型
			t.Fatalf("%s：0x0D Hair=%q want %q", where, client["Hair"], hair)
		}
		act(fmt.Sprintf("档位 %d 登录的就绪簇", mode), func() { s.pushCardRecords(pl) })
		return client
	}

	// 江湖装档登录：就是默认装（衣裤鞋裸身 000 族、帽位发型）。
	if props := login(0); props["Cloth"] != bareCloth || props["Pants"] != barePants || props["Shoes"] != bareShoes || props["Hat"] != hair {
		t.Fatalf("江湖装档空身的 0x0D=%v", props)
	}
	// → 身份装：整体整套在显示，帽是整套自带的、裤 / 鞋回空串——不是默认装。
	expect(switchTo(1), [][2]string{{"Hat", cardTestSuitAHat}, {"Cloth", cardTestSuitACloth}, {"Pants", ""}, {"Shoes", ""}})
	// → 时装：整体外套（衣帽是外套的；裤两档都不渲染，没变不发）。
	expect(switchTo(2), [][2]string{{"Hat", fashionTestCoatHat}, {"Cloth", fashionTestCoatCloth}})
	// → 江湖装：默认装回来。
	expect(switchTo(0), bare)

	// 身份装档登录：0x0D 不带被整体装盖住的裤 / 鞋（官服整体装建档裤 / 鞋 0 帧）；整套头模在位
	// Hair 照带（官服建档 Hair 恒发——此前这里清空，2026-12-09 订正）。
	props := login(1)
	if props["Cloth"] != cardTestSuitACloth || props["Hat"] != cardTestSuitAHat || props["Hair"] != hair {
		t.Fatalf("身份装档空身登录的 0x0D=%v", props)
	}
	for _, name := range []string{"Pants", "Shoes"} {
		if value, has := props[name]; has {
			t.Fatalf("身份装档登录 0x0D 不应带被整体装盖住的 %s：%q", name, value)
		}
	}
	expect(switchTo(0), bare)

	// 分件装逐部位回落：时装档换上声明了裤的分件外套 fashion_coat_p——裤是外套的，没声明的鞋
	// 落到默认装（这时带默认装是对的，回落线只有两条）。换装先退旧件再穿新件，帧里有一组
	// 中间态（外套位空着＝默认装），客户端停在最后一组上。
	switchTo(2)
	models := act("时装档换分件外套", func() {
		s.handleFashionSuit(pl, cardMsg(cardInt(19), cardInt(1), cardText("fashion_coat_p")))
	})
	if len(models) < 4 {
		t.Fatalf("%s 后部位帧=%v", where, models)
	}
	expect(models[len(models)-4:], [][2]string{{"Cloth", fashionTestCoatCloth}, {"Pants", cardTestPantsPack}, {"Shoes", bareShoes}, {"Hat", hair}})
}

// 服装帽 / 裤 / 鞋外观包列的三态走完三条通道（用户 2026-12-05「按试穿逻辑改」；客户端
// form_new_rp_arm try_put_on）：列 >0＝服装自带模型；0 / 缺列且 ItemType 不是 180（时装外套）＝
// 保留身上的装备件；-1、或整套（180）的 0 / 缺列＝不渲染。此前按「有衣没裤」一刀切，真实树
// 138 件写 Hat=0 Plants=-1 Shoes=0 的时装外套（天涯这类）帽 / 鞋会被盖掉——按试穿逻辑应是
// 身上的装备件。
//
// 三条通道：外观组（被盖住的槽跳过）、0x0D（被盖住的帽 / 裤 / 鞋不带）、运行期单值帧（被盖住
// 的部位回空串——官服切北原身份装）；保留装备件的部位三条通道都是装备件。
func TestDisplayOutfitPartStates(t *testing.T) {
	s, pl := cardFixture(t)
	st := &pl.roleState
	dressInEquipment(st)
	invisible := "（不渲染）"
	for _, tc := range []struct {
		mode  int32
		wear  rolestate.EquipItem
		cloth string
		pants string // invisible＝不渲染
		shoes string
		hat   string
		note  string
	}{
		{2, fashionWorn(17, "fashion_coat_keep", "FashionCoat", 141), fashionTestCoatCloth, invisible, equipShoes, attireHatModel,
			"天涯型：帽 / 鞋写 0＝保留装备件，裤 -1"},
		{2, fashionWorn(17, "fashion_coat_none", "FashionCoat", 141), fashionTestCoatCloth, equipPants, equipShoes, attireHatModel,
			"三列都没写：有衣没裤也不是整体装"},
		{2, fashionWorn(17, "fashion_coat_mix", "FashionCoat", 141), fashionTestCoatCloth, cardTestPantsPack, invisible, attireHatModel,
			"自带裤、鞋 -1、帽缺列"},
		{1, fashionWorn(16, "suit_zero", "Suit", 180), cardTestSuitACloth, invisible, invisible, invisible,
			"整套写 0 同缺列：不渲染"},
		{1, fashionWorn(16, "suit_181", "Suit", 181), cardTestSuitACloth, equipPants, equipShoes, attireHatModel,
			"ItemType 181 同 141：缺列＝保留装备件"},
	} {
		st.Equips = slices.DeleteFunc(st.Equips, func(e rolestate.EquipItem) bool { return slices.Contains(fashionSlots(), e.Slot) })
		st.Equips = append(st.Equips, tc.wear)
		st.ShowEquipType = tc.mode
		where := fmt.Sprintf("档位 %d 穿 %s（%s）", tc.mode, tc.wear.ConfigID, tc.note)
		materialize := materializeProps(t, s, pl)
		group := displayProps(t, st)
		for slot, want := range map[int]string{
			entergen.EquipSlotCloth: tc.cloth, entergen.EquipSlotPants: tc.pants,
			entergen.EquipSlotShoes: tc.shoes, entergen.EquipSlotHat: tc.hat,
		} {
			name := entergen.EquipSlotPropName(slot)
			push := want
			if want == invisible {
				push = "" // 运行期单值帧回空串
			}
			if got := entergen.EquipSlotModel(st, slot); got != push {
				t.Fatalf("%s：单值帧通道 %s=%q want %q", where, name, got, push)
			}
			_, inGroup := group[name]
			if (want == invisible) == inGroup || (want != invisible && group[name] != want) {
				t.Fatalf("%s：外观组 %s=%q（有=%v）want %q", where, name, group[name], inGroup, want)
			}
			// 0x0D：被盖住的帽 / 裤 / 鞋都不带（Hair 另发，恒为建号发型）；没被盖住的同单值帧。
			if value, has := materialize[name]; (want == invisible) == has || (want != invisible && value != want) {
				t.Fatalf("%s：0x0D %s=%q（有=%v）want %q", where, name, value, has, want)
			}
		}
	}

	// 运行期（时装档）：整体外套 fashion_coat_a（裤鞋 -1）换成天涯型 fashion_coat_keep——帽从
	// 外套自带的换回装备帽、鞋从不渲染回到装备鞋，部位单值帧显式回推；裤始终不渲染。客户端手里的
	// 外观 ≡ 重新物化。
	st.Equips = slices.DeleteFunc(st.Equips, func(e rolestate.EquipItem) bool { return slices.Contains(fashionSlots(), e.Slot) })
	st.Equips = append(st.Equips, fashionWorn(17, "fashion_coat_a", "FashionCoat", 141))
	st.ShowEquipType = 2
	client := materializeProps(t, s, pl)
	applyPropFrames(t, client, cardCapture(t, pl, func() { s.pushCardRecords(pl) })) // 登录态：头模备忘按 0x0D 记下
	if client["Pants"] != "" || client["Shoes"] != "" || client["Hat"] != fashionTestCoatHat || client["Cloth"] != fashionTestCoatCloth {
		t.Fatalf("整体外套登录的 0x0D=%v", client)
	}
	frames := cardCapture(t, pl, func() { s.handleFashionSuit(pl, cardMsg(cardInt(19), cardInt(1), cardText("fashion_coat_keep"))) })
	applyPropFrames(t, client, frames)
	models := cardSlotModelFrames(t, frames)
	// 19 穿戴先退旧件再穿新件，帧里有一组中间态（外套位空着＝装备外观）；客户端停在最后一组上。
	if want := [][2]string{{"Cloth", fashionTestCoatCloth}, {"Pants", ""}, {"Shoes", equipShoes}, {"Hat", attireHatModel}}; !slices.Equal(models[len(models)-4:], want) {
		t.Fatalf("换成天涯型外套后的部位帧=%v want %v", models, want)
	}
	want := materializeProps(t, s, pl)
	for _, name := range appearanceParityKeys {
		if got := appearanceValue(client, name); got != appearanceValue(want, name) {
			t.Fatalf("换成天涯型外套后客户端 %s=%q，重新物化=%q\n客户端=%v\n物化=%v", name, got, appearanceValue(want, name), client, want)
		}
	}
	if _, has := want["Pants"]; has {
		t.Fatalf("天涯型外套的裤仍不渲染，0x0D 不该带：%v", want)
	}
}

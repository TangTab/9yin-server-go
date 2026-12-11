package fssoloworld

// card_test.go 风物志卡牌：目录与装饰层、C2S 180 穿脱 / 保存形象 / 卡牌技能施放、按持有
// 解锁、面具 buff、登录 / 切图重入 / 活对象重建四张记录表、GM。合成数据树（card.ini +
// 卡牌道具节 + 外观包 + 身份装件 + 技能产物：拷 skilldata 的手写夹具补两条卡牌技能）。

import (
	"bytes"
	"encoding/binary"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/carddata"
	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// 合成树里的模型 / 文案。
const (
	cardTestSword      = "sword_card_001"
	cardTestBlade      = "blade_card_006"
	cardTestCloth      = `obj\char\b_card\cloth09`
	cardTestGCloth     = `obj\char\g_card\cloth09`
	cardTestHat        = `obj\char\b_card\hat09`
	cardTestHatOnly    = `obj\char\b_card\hat41`
	cardTestPantsOnly  = `obj\char\b_card\pants42`
	cardTestShoesOnly  = `obj\char\b_card\shoes42`
	cardTestCloak      = "cloak_1"
	cardTestWaist      = "waist_1"
	cardTestDecorates  = "back:back_1;Arm:arm_5;Flag:npc\\npcitem1406"
	cardTestWeapon     = "sword_b_001"
	cardTestSuitACloth = `obj\char\b_suit_a\b_cloth_a`
	cardTestSuitAHat   = `obj\char\b_suit_a\b_helmet_a`
	// 风物志的头（ini/ui/attire/card_head.ini）：卡 40 男女各带头。
	cardTestHead40  = `obj\char\b_card\head40`
	cardTestGHead40 = `obj\char\g_card\head40`
	// 分件装（声明了裤）的裤模型：suit_parts / fashion_coat_p 的 PlantsArtPack。
	cardTestPantsPack = `obj\char\b_fcoat_a\b_pants_a`
)

// cardTestSkills 加进技能产物的两条卡牌技能（都挂 StaticData 9001＝自身范围技）。
const cardTestSkills = "\t<Property ID=\"fwz_test_01\" script=\"SkillNormal\" StaticData=\"9001\" ItemType=\"1000\" QTypeID=\"2\"/>\n" +
	"\t<Property ID=\"fwz_test_02\" script=\"SkillNormal\" StaticData=\"9001\" ItemType=\"1000\" QTypeID=\"2\"/>\n"

// writeCardTree 在宝物合成树上补风物志的表：14 张卡（剑卡 / 刀卡 / 带帽衣卡 / 大卡号衣卡 /
// 帽卡 / 裤鞋卡 / 披风 / 腰饰 / 臂饰 / 背饰 / 擂台旗 / 两张面具 / 一张大卡号披风）、卡牌道具两件
// （另有一节带 CardID 但 ItemType 不是 88 的）、外观包与身份装 / 时装件、技能产物。
func writeCardTree(t *testing.T) string {
	t.Helper()
	root := writeTreasureHostTree(t)
	section := func(lines ...string) string { return strings.Join(append(lines, ""), "\n") }
	files := map[string]string{
		"share/rule/card.ini": strings.Join([]string{
			section("[5]", "ConfigID=14000", "ItemType=102", "Level=1", "MainType=1", "SubType=1", "flag=1", "Name=测试剑卡",
				"MaleModelData=Weapon,"+cardTestSword, "FemaleModelData=Weapon,"+cardTestSword, "MainSkillID=fwz_test_01", "FemaleSkillID=fwz_test_01"),
			section("[6]", "ItemType=101", "MainType=1", "SubType=3", "Name=测试刀卡",
				"MaleModelData=Weapon,"+cardTestBlade, "FemaleModelData=Weapon,"+cardTestBlade, "MainSkillID=fwz_test_03", "FemaleSkillID=fwz_test_03"),
			section("[9]", "ItemType=180", "MainType=2", "SubType=1", "Name=测试衣卡",
				"MaleModelData=Cloth,"+cardTestCloth+";Hat,"+cardTestHat, "FemaleModelData=Cloth,"+cardTestGCloth,
				"MainSkillID=fwz_test_02", "FemaleSkillID=fwz_test_02"),
			section("[40]", "ItemType=180", "MainType=2", "SubType=1", "MaleModelData=Cloth,obj\\char\\b_card\\cloth40",
				"FemaleModelData=Cloth,obj\\char\\g_card\\cloth40",
				"MainSkillID=fwz_test_04", "FemaleSkillID=fwz_test_04"),
			// 只有帽 / 只有裤鞋的小件卡。
			section("[41]", "ItemType=180", "MainType=2", "SubType=3", "MaleModelData=Hat,"+cardTestHatOnly, "FemaleModelData=Hat,"+cardTestHatOnly),
			section("[42]", "ItemType=180", "MainType=2", "SubType=2", "MaleModelData=Pants,"+cardTestPantsOnly+";Shoes,"+cardTestShoesOnly,
				"FemaleModelData=Pants,"+cardTestPantsOnly+";Shoes,"+cardTestShoesOnly),
			section("[300]", "MainType=5", "SubType=4", "MaleModelData=Cloak,"+cardTestCloak, "FemaleModelData=Cloak,"+cardTestCloak),
			section("[301]", "MainType=5", "SubType=2", "MaleModelData=Waist,"+cardTestWaist),
			section("[302]", "MainType=5", "SubType=1", "MaleModelData=Arm,arm_5"),
			section("[303]", "MainType=5", "SubType=3", "MaleModelData=back,back_1"),
			section("[304]", "MainType=6", "MaleModelData=Flag,npc\\npcitem1406"),
			section("[310]", "MainType=5", "SubType=5", "MaleFaceBuffEffectID=buf_fwz_b_face01", "FemaleFaceBuffEffectID=buf_fwz_g_face01"),
			section("[311]", "MainType=5", "SubType=5", "MaleFaceBuffEffectID=buf_fwz_b_face02", "FemaleFaceBuffEffectID=buf_fwz_g_face02"),
			section("[1200]", "MainType=5", "SubType=4", "MaleModelData=Cloak,cloak_2"),
		}, "\n"),
		"share/item/tool_item.ini": strings.Join([]string{
			section("[card_item_10005]", "ItemType=88", "CardID=5", "Name=测试剑卡"),
			section("[card_item_10009]", "ItemType=88", "CardID=9", "Name=测试衣卡"),
			section("[not_card_item]", "ItemType=1", "CardID=5", "Name=带 CardID 但不是卡牌道具"),
		}, "\n"),
		"share/item/itemartstatic.ini": strings.Join([]string{
			section("[1304]", "MaleModel="+attireHatModel, "FemaleModel=obj\\char\\g_FBjianghu003\\g_FBhelmet003"),
			section("[2100]", "MaleModel="+cardTestWeapon, "FemaleModel="+cardTestWeapon, "ActionSet=2h"),
			section("[2001]", "MaleModel="+cardTestSuitACloth, "FemaleModel=obj\\char\\g_suit_a\\g_cloth_a"),
			section("[2002]", "MaleModel="+cardTestSuitAHat),
			section("[2003]", "MaleModel=obj\\char\\b_suit_f\\b_cloth_f", "FemaleModel=obj\\char\\g_suit_f\\g_cloth_f"),
			section("[2010]", "MaleModel=obj\\char\\b_fcoat_a\\b_cloth_a"),
			section("[2011]", "MaleModel=obj\\char\\b_fcoat_a\\b_helmet_a"),
			section("[2012]", "MaleModel="+cardTestPantsPack),
			section("[2020]", "MaleModel=obj\\char\\b_fhat_a\\b_helmet_a"),
			section("[2030]", "MaleModel=obj\\char\\b_fshoes_a\\b_shoes_a"),
			section("[2040]", "MaleModel=obj\\char\\b_newsuit_a\\b_cloth_a"),
		}, "\n"),
		"share/item/equipment.ini": strings.Join([]string{
			section("[treasure_abc]", "EquipType=Treasure", "ItemType=146", "Level=64", "TersureType=4"),
			section("[treasure_31111]", "EquipType=Treasure", "ItemType=146", "Level=64", "TersureType=4"),
			section("[gn_Procon_001]", "EquipType=", "ItemType=0"),
			section("[helmet_daxia_30301]", "EquipType=Hat", "ItemType=140", "ArtPack=1304", "Level=31"),
			section("[sword_b0001]", "EquipType=Weapon", "ItemType=102", "ArtPack=2100", "Level=10"),
			section("[suit_a]", "EquipType=Suit", "ItemType=180", "ArtPack=2001", "HatArtPack=2002"),
			section("[suit_b]", "EquipType=Suit", "ItemType=180", "ArtPack=2003"),
			section("[suit_f]", "EquipType=Suit", "ItemType=180", "ArtPack=2003", "NeedSex=1"),
			section("[suit_new]", "EquipType=NewSuit", "ItemType=180", "ArtPack=2040"),
			// 主 Cloth 外观包（2999）不在 itemartstatic 里：整套不可用。
			section("[suit_hat_only]", "EquipType=Suit", "ItemType=180", "ArtPack=2999", "HatArtPack=2002"),
			// 整体外套：声明衣帽，裤 / 鞋显式 -1＝不渲染（客户端试穿逻辑：非整套的 0 / 缺列是
			// 保留身上的装备件，所以要写成 -1 才是整体装）。
			section("[fashion_coat_a]", "EquipType=FashionCoat", "ItemType=141", "ArtPack=2010", "HatArtPack=2011",
				"PlantsArtPack=-1", "ShoesArtPack=-1"),
			// 分件外套（声明了裤；帽 / 鞋缺列）：没声明的帽 / 鞋保留身上的装备件。
			section("[fashion_coat_p]", "EquipType=FashionCoat", "ItemType=141", "ArtPack=2010", "PlantsArtPack=2012"),
			// 帽 / 鞋外观包列的三态（客户端试穿 try_put_on；displaymode_test TestDisplayOutfitPartStates）：
			// 0＝保留装备件（真实树 138 件天涯这类：Hat=0 Plants=-1 Shoes=0）。
			section("[fashion_coat_keep]", "EquipType=FashionCoat", "ItemType=141", "ArtPack=2010",
				"HatArtPack=0", "PlantsArtPack=-1", "ShoesArtPack=0"),
			// 三列都没写（真实树 6 件）：非整套，三个部位都保留装备件。
			section("[fashion_coat_none]", "EquipType=FashionCoat", "ItemType=141", "ArtPack=2010"),
			// 自带裤、鞋 -1、帽缺列：裤是外套的，鞋不渲染，帽保留装备件。
			section("[fashion_coat_mix]", "EquipType=FashionCoat", "ItemType=141", "ArtPack=2010", "PlantsArtPack=2012", "ShoesArtPack=-1"),
			// 整套声明了裤、帽 / 鞋缺列：整套（180）缺列仍是不渲染（真实树里声明了裤的整套三列都写全）。
			section("[suit_parts]", "EquipType=Suit", "ItemType=180", "ArtPack=2001", "PlantsArtPack=2012"),
			// 整套写 0：同缺列，不渲染。
			section("[suit_zero]", "EquipType=Suit", "ItemType=180", "ArtPack=2001", "HatArtPack=0", "PlantsArtPack=0", "ShoesArtPack=0"),
			// ItemType 181（真实树 5 件帮会套装）：try_put_on 里它同 141，缺列＝保留装备件。
			section("[suit_181]", "EquipType=Suit", "ItemType=181", "ArtPack=2001"),
			section("[fashion_hat_a]", "EquipType=FashionHat", "ItemType=140", "ArtPack=2020"),
			section("[fashion_shoes_a]", "EquipType=FashionShoes", "ItemType=143", "ArtPack=2030"),
		}, "\n"),
		// 风物志的头：卡 40 男女各带头（图标 / 动作列本仓不读）；卡 9 男装自带 Hat，这一侧不记
		// （女装没配头）；卡 6 只有动作、没有头。
		"ini/ui/attire/card_head.ini": strings.Join([]string{
			section("[40]", "MaleModelData=Hat,"+cardTestHead40, "MaleIcon=icon\\equip\\b_card40.png",
				"FemaleModelData=Hat,"+cardTestGHead40, "FemaleIcon=icon\\equip\\g_card40.png", "MaleAction=fwz_test_04"),
			section("[9]", "MaleModelData=Hat,obj\\char\\b_card\\head09"),
			section("[6]", "MaleAction=fwz_weapon_x"),
		}, "\n"),
	}
	for rel, content := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	copyCardSkillTree(t, root)
	return root
}

// copyCardSkillTree 技能产物：拷 skilldata 的手写夹具到 <root>/ini/Skill，并在 SkillNormal
// 类里补两条卡牌技能。
func copyCardSkillTree(t *testing.T, root string) {
	t.Helper()
	src := filepath.Join("..", "skilldata", "testdata", "Skill")
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		text := string(data)
		if filepath.ToSlash(rel) == "Skill_New/SkillNormal.xml" {
			text = strings.Replace(text, "</Object>", cardTestSkills+"</Object>", 1)
		}
		dst := filepath.Join(root, "ini", "Skill", rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		return os.WriteFile(dst, []byte(text), 0o644)
	})
	if err != nil {
		t.Fatalf("拷技能夹具: %v", err)
	}
}

// cardResetSkillCatalog 技能目录缓存是进程级一次装载（skill.go）：本测试换了数据根要强制
// 重装（测试缝，只在测试文件里）。
func cardResetSkillCatalog() {
	skillCatalogCache.mu.Lock()
	skillCatalogCache.loaded, skillCatalogCache.catalog, skillCatalogCache.err = false, nil, nil
	skillCatalogCache.mu.Unlock()
}

// cardFixture 男号，身上剑（槽 22，ItemType 102）+ 布衣；四套目录与装饰层取面都已登记。
func cardFixture(t *testing.T) (*Server, *Player) {
	t.Helper()
	t.Setenv("NINEYIN_DATA_ROOT", writeCardTree(t))
	resetEquipCatalog()
	resetAttireCatalog()
	resetCardCatalog()
	cardResetSkillCatalog()
	t.Cleanup(func() {
		resetEquipCatalog()
		resetAttireCatalog()
		resetCardCatalog()
		cardResetSkillCatalog()
		entergen.SetSkillRowSource(nil)
		entergen.SetNormalAttackRowSource(nil)
	})
	s := newNpcTestServer(t)
	pl := s.players.AddPlayer(9, 0, "")
	pl.State, pl.haveRoleState = PlOnline, true
	pl.posSaveAt = time.Now().Add(time.Hour)
	pl.roleState.Sex = 1
	pl.roleState.Equips = []rolestate.EquipItem{
		{Slot: 22, ConfigID: "sword_b0001", EquipType: "Weapon", ItemType: 102, Seq: 100, UID: "u-sword"},
		{Slot: 3, ConfigID: "cloth_b0001", EquipType: "Cloth", ItemType: 141, Seq: 101, UID: "u-cloth"},
	}
	s.registerAttire()
	s.registerEquipPanel()
	s.registerCosmetic()
	if s.skillCatalog() == nil {
		t.Fatal("技能目录应从夹具装载（ini/Skill）")
	}
	return s, pl
}

func cardInt(v int32) entergen.CustomInboundValue {
	return entergen.CustomInboundValue{Type: 2, Int32: v}
}

func cardDouble(v float64) entergen.CustomInboundValue {
	return entergen.CustomInboundValue{Type: 5, Float64: v}
}

func cardText(text string) entergen.CustomInboundValue {
	return entergen.CustomInboundValue{Type: 6, Text: text}
}

// cardMsg [values…] 线形（首值是消息号）。
func cardMsg(values ...entergen.CustomInboundValue) entergen.CustomInbound {
	return entergen.CustomInbound{Values: values}
}

// cardCapture 捕获一次调用的全部下行帧。
func cardCapture(t *testing.T, pl *Player, run func()) [][]byte {
	t.Helper()
	return captureTreasureFrames(t, pl, run)
}

// cardFrameProps 0x10 属性帧 → 属性名 → 值串（按官方线型解；对象型给 "<obj>"）。
func cardFrameProps(t *testing.T, frame []byte) map[string]string {
	t.Helper()
	if len(frame) < 12 || frame[0] != 0x10 {
		t.Fatalf("不是 0x10 属性帧: %x", frame[:min(len(frame), 12)])
	}
	n := int(binary.LittleEndian.Uint16(frame[10:]))
	body := frame[12:]
	out := make(map[string]string, n)
	for i := 0; i < n; i++ {
		if len(body) < 2 {
			t.Fatalf("帧截断: %x", frame)
		}
		entry, ok := clientdata.PropertyByIndex(int(binary.LittleEndian.Uint16(body)))
		if !ok {
			t.Fatalf("属性号 %d 不在表里: %x", binary.LittleEndian.Uint16(body), frame)
		}
		body = body[2:]
		var value string
		switch entry.Type {
		case clientdata.WireByte:
			value, body = strconv.Itoa(int(body[0])), body[1:]
		case clientdata.WireWord:
			value, body = strconv.Itoa(int(binary.LittleEndian.Uint16(body))), body[2:]
		case clientdata.WireInt32:
			value, body = strconv.Itoa(int(binary.LittleEndian.Uint32(body))), body[4:]
		case clientdata.WireInt64:
			value, body = strconv.FormatInt(int64(binary.LittleEndian.Uint64(body)), 10), body[8:]
		case clientdata.WireFloat32:
			value, body = strconv.FormatFloat(float64(math.Float32frombits(binary.LittleEndian.Uint32(body))), 'g', -1, 32), body[4:]
		case clientdata.WireString, clientdata.WireWideString:
			size := int(binary.LittleEndian.Uint32(body))
			body = body[4:]
			value, body = string(body[:size]), body[size:]
		case clientdata.WireObject:
			value, body = "<obj>", body[8:]
		default:
			t.Fatalf("%s 线型 %d 不会解: %x", entry.Name, entry.Type, frame)
		}
		if end := strings.IndexByte(value, 0); end >= 0 {
			value = value[:end]
		}
		out[entry.Name] = value
	}
	if len(body) != 0 {
		t.Fatalf("帧尾残留 %d 字节: %x", len(body), frame)
	}
	return out
}

// cardAppearanceOf 帧序里第一个带 ShowEquipType 的 0x10 帧（外观整刷）的属性。
func cardAppearanceOf(t *testing.T, frames [][]byte) (map[string]string, int) {
	t.Helper()
	for i, f := range frames {
		if len(f) >= 12 && f[0] == 0x10 && cardFrameHas(t, f, "ShowEquipType") {
			return cardFrameProps(t, f), i
		}
	}
	t.Fatalf("没有外观整刷帧: %x", frames)
	return nil, -1
}

func cardFrameHas(t *testing.T, frame []byte, name string) bool {
	t.Helper()
	_, ok := cardFrameProps(t, frame)[name]
	return ok
}

// cardFramesCarryHair 这簇下行帧里有没有 0x10 帧带 Hair。官服运行期从不碰 Hair（36 份线路流的 0x10 /
// 0x2D / 0x2E 里 0 条；2026-12-09 订正）：穿脱卡 / 切档 / 换装的每一簇都该是 false。
func cardFramesCarryHair(t *testing.T, frames [][]byte) bool {
	t.Helper()
	for _, f := range frames {
		if len(f) >= 12 && f[0] == 0x10 && cardFrameHas(t, f, "Hair") {
			return true
		}
	}
	return false
}

// cardDelRows 下行帧里某张记录表的 0x12 删行行号序。
func cardDelRows(frames [][]byte, record uint16) []uint16 {
	var out []uint16
	for _, f := range frames {
		if len(f) >= 14 && f[0] == 0x12 && binary.LittleEndian.Uint16(f[10:]) == record {
			out = append(out, binary.LittleEndian.Uint16(f[12:]))
		}
	}
	return out
}

// cardMountFrames 下行帧里 0x14 记录挂载帧涉及的记录表序（官服清 CardSkillRec 只发这一张、后面
// 不跟行）。
func cardMountFrames(frames [][]byte) []uint16 {
	var out []uint16
	for _, f := range frames {
		if len(f) >= 12 && f[0] == 0x14 {
			out = append(out, binary.LittleEndian.Uint16(f[10:]))
		}
	}
	return out
}

// cardMaskFrames 下行帧里 m169 的 (挂/摘标志, buff 名) 序。
func cardMaskFrames(frames [][]byte) [][2]string {
	var out [][2]string
	for _, f := range frames {
		idx := bytes.Index(f, []byte("buf_fwz_"))
		if idx < 0 || f[0] != 0x1E {
			continue
		}
		flag := "add"
		if vals := customInts(f); len(vals) > 1 && vals[1] == 1 {
			flag = "remove"
		}
		name := f[idx:]
		if end := bytes.IndexByte(name, 0); end >= 0 {
			name = name[:end]
		}
		out = append(out, [2]string{flag, string(name)})
	}
	return out
}

func TestCardCatalogAndLayers(t *testing.T) {
	s, pl := cardFixture(t)
	catalog := s.cardCatalogOf()
	if catalog == nil || catalog.Len() != 14 || catalog.MaxID() != 1200 {
		t.Fatalf("目录=%v len=%d", catalog, catalog.Len())
	}
	if id, ok := catalog.CardOfItem("card_item_10005"); !ok || id != 5 {
		t.Fatalf("卡牌道具映射=%d %v", id, ok)
	}
	if _, ok := catalog.CardOfItem("not_card_item"); ok {
		t.Fatal("带 CardID 但 ItemType 不是 88 的节不是卡牌道具")
	}
	if cfg, ok := catalog.ItemOfCard(9); !ok || cfg != "card_item_10009" {
		t.Fatalf("卡号 → 道具=%q %v", cfg, ok)
	}
	st := &pl.roleState
	st.Cards.Collected = []int32{5, 6, 9, 40, 300, 301, 302, 303, 304, 1200}
	st.Cards.Equipped = []int32{9, 5, 6, 300, 301, 302, 303, 304}
	// 江湖装档（缺省）：卡牌身体层 / 装饰卡顶在真实装备上，武器卡也在。
	layers := cosmeticLayersOf(st)
	if layers.Cards["Cloth"] != cardTestCloth || layers.Cards["Hat"] != cardTestHat {
		t.Fatalf("卡牌身体层=%+v", layers)
	}
	if layers.Weapon != cardTestSword || layers.WeaponMode != "sword1_1" {
		t.Fatalf("武器卡（种类 102 匹配手持剑）=%q %q", layers.Weapon, layers.WeaponMode)
	}
	if layers.Cloak != cardTestCloak || layers.Waist != cardTestWaist || layers.Decorates != cardTestDecorates {
		t.Fatalf("装饰卡=%q %q %q", layers.Cloak, layers.Waist, layers.Decorates)
	}
	// 帧层：外观组带卡模型、ShowEquipType=0（回显档位）、WeaponMode=卡动作集；卡没声明的部位落到
	// 真实装备（夹具没穿裤＝裸身）。卡帽在位只占 Hat：外观组里没有 Hair（官服 Hair 恒为建角发型、
	// 运行期从不推，2026-12-09 订正——此前卡帽在位带 Hair=""）。
	if got := entergen.EquipSlotModel(st, entergen.EquipSlotPants); got != `obj\char\b_jianghu000\b_pants000` {
		t.Fatalf("卡没声明裤=%q", got)
	}
	props := displayProps(t, st)
	if props["Cloth"] != cardTestCloth || props["Hat"] != cardTestHat ||
		props["ShowEquipType"] != "0" || props["Weapon"] != cardTestSword || props["WeaponMode"] != "sword1_1" {
		t.Fatalf("外观组=%v", props)
	}
	if _, has := props["Hair"]; has {
		t.Fatalf("卡帽在位外观组也不该带 Hair：%v", props)
	}
	if props["ActionSet"] != "2h" {
		t.Fatalf("ActionSet 仍跟手持武器：%q", props["ActionSet"])
	}
	// 时装档：卡牌身体层 / 装饰卡不显示（没穿时装分件 → 回落装备外观、不带卡），武器卡照旧。
	st.ShowEquipType = 2
	if layers = cosmeticLayersOf(st); layers.Cards != nil || layers.Cloak != "" || layers.Waist != "" || layers.Decorates != "" {
		t.Fatalf("时装档的卡牌层=%+v", layers)
	}
	if layers.Weapon != cardTestSword || layers.WeaponMode != "sword1_1" {
		t.Fatalf("时装档的武器卡（不跟档位）=%q %q", layers.Weapon, layers.WeaponMode)
	}
	if props = displayProps(t, st); props["Cloth"] != `obj\char\b_jianghu001\b_cloth001` || props["ShowEquipType"] != "2" ||
		props["Weapon"] != cardTestSword {
		t.Fatalf("时装档外观组=%v", props)
	}
	if _, has := props["Hair"]; has {
		t.Fatalf("外观组从不带 Hair（装饰头模在不在显示都一样）：%v", props)
	}
	// 没穿武器 → 武器卡不生效；刀卡（种类 101）与手持剑不符也不生效。
	st.ShowEquipType = 0
	st.Equips = st.Equips[1:]
	if layers := cosmeticLayersOf(st); layers.Weapon != "" || layers.WeaponMode != "" {
		t.Fatalf("没穿武器不应出武器卡：%+v", layers)
	}
	// 女号取女模型（女模型没声明帽 → 没有装饰头模）。
	st.Sex = 2
	if layers := cosmeticLayersOf(st); layers.Cards["Cloth"] != cardTestGCloth || layers.Cards["Hat"] != "" {
		t.Fatalf("女号卡牌层=%+v", layers)
	}
	// 没有卡牌：江湖装档的装饰层是空的（回落装备外观）。
	st.Cards.Equipped = nil
	if layers := cosmeticLayersOf(st); layers.Any() {
		t.Fatalf("没有卡牌的装饰层=%+v", layers)
	}
}

// displayProps 此刻外观 0x10 组的属性名 → 值串（字节型给十进制；空串属性也在表里）。
func displayProps(t *testing.T, st *rolestate.RoleState) map[string]string {
	t.Helper()
	props := map[string]string{}
	for _, p := range entergen.EquipAppearanceProps(st) {
		props[p.Name] = p.Value.Text
		if p.Name == "ShowEquipType" {
			props[p.Name] = strconv.Itoa(int(p.Value.Byte))
		}
	}
	return props
}

// TestCardHeadFollowsCloth 风物志的「头发」跟衣走（ini/ui/attire/card_head.ini；用户 2026-12-10
// 「风物志的头发没带上，部分风物志的头发是可以单独设置的」）：整套卡的模型串里只有衣 / 裤 / 鞋，
// 头单独配在 card_head.ini——穿整套卡后帽位就是它单独配置的头，走真实入口（C2S 180 穿卡）：
// 外观组、帽位单值帧、登录 0x0D 同源；Hair 从不动。它是帽位最低的一档：槽上的真帽、帽卡
// （帽卡 / 自带 Hat 的卡——不分穿戴先后，用户 2026-12-10 晚裁决「帽卡永远压过头」）照常压过它
// （官服大号登陆包：在用衣卡与建档帽位 18/19 不同，官服穿卡不自动戴头）；脱卡回建角发型；
// 身份装 / 时装档衣卡不显示，头也不带。
func TestCardHeadFollowsCloth(t *testing.T) {
	s, pl := cardFixture(t)
	st := &pl.roleState
	hair := entergen.HairModel(st)
	catalog := s.cardCatalogOf()
	// 目录：卡 40 男女各带头；卡 9 男装自带 Hat，这一侧不记头；帽卡 41 / 没配头的卡没有。
	if catalog.Head(40, carddata.SexMale) != cardTestHead40 || catalog.Head(40, carddata.SexFemale) != cardTestGHead40 ||
		catalog.Head(9, carddata.SexMale) != "" || catalog.Head(41, carddata.SexMale) != "" || catalog.Head(6, carddata.SexMale) != "" {
		t.Fatalf("头表：40=%q/%q 9=%q 41=%q 6=%q", catalog.Head(40, carddata.SexMale), catalog.Head(40, carddata.SexFemale),
			catalog.Head(9, carddata.SexMale), catalog.Head(41, carddata.SexMale), catalog.Head(6, carddata.SexMale))
	}
	st.Cards.Collected = []int32{40, 41, 42}
	// 穿整套卡 40：外观组带它的头；外观后第 4 帧槽模型（帽位）＝头；这一簇里没有 Hair 帧。
	frames := cardCapture(t, pl, func() { s.handleCard(pl, cardMsg(cardInt(180), cardInt(0), cardInt(40))) })
	appearance, at := cardAppearanceOf(t, frames)
	if appearance["Cloth"] != `obj\char\b_card\cloth40` || appearance["Hat"] != cardTestHead40 {
		t.Fatalf("穿整套卡的外观组=%v", appearance)
	}
	if _, has := appearance["Hair"]; has || cardFramesCarryHair(t, frames) {
		t.Fatalf("带风物志的头也不动 Hair：%x", frames)
	}
	if len(frames) != at+1+4 {
		t.Fatalf("外观后应跟 4 帧槽模型：共 %d 帧，外观在第 %d", len(frames), at)
	}
	if got := cardFrameProps(t, frames[at+4])["Hat"]; got != cardTestHead40 {
		t.Fatalf("帽位单值帧=%q want %q", got, cardTestHead40)
	}
	if client := materializeProps(t, s, pl); client["Hat"] != cardTestHead40 || client["Hair"] != hair {
		t.Fatalf("登录 0x0D：Hat=%q Hair=%q", client["Hat"], client["Hair"])
	}
	if layers := cosmeticLayersOf(st); layers.CardHead != cardTestHead40 {
		t.Fatalf("装饰层的头=%q", layers.CardHead)
	}
	// 槽上戴真帽：真帽压过风物志的头（官服形：穿卡的人戴各自的帽）。
	st.Equips = append(st.Equips, rolestate.EquipItem{
		Slot: entergen.EquipSlotHat, ConfigID: "helmet_daxia_30301", EquipType: "Hat", ItemType: 140, Seq: 103, UID: "u-hat",
	})
	if props := displayProps(t, st); props["Cloth"] != `obj\char\b_card\cloth40` || props["Hat"] != attireHatModel {
		t.Fatalf("戴真帽的外观组=%v", props)
	}
	// 摘真帽、后穿帽卡 41：帽卡压过它；脱帽卡 → 又是风物志的头（外观组与单值帧都推）。
	st.Equips = st.Equips[:len(st.Equips)-1]
	frames = cardCapture(t, pl, func() { s.handleCard(pl, cardMsg(cardInt(180), cardInt(0), cardInt(41))) })
	if appearance, _ = cardAppearanceOf(t, frames); appearance["Hat"] != cardTestHatOnly {
		t.Fatalf("帽卡在外观组=%v", appearance)
	}
	frames = cardCapture(t, pl, func() { s.handleCard(pl, cardMsg(cardInt(180), cardInt(11), cardInt(0), cardInt(40))) })
	if appearance, at = cardAppearanceOf(t, frames); appearance["Hat"] != cardTestHead40 {
		t.Fatalf("脱帽卡后的外观组=%v", appearance)
	}
	if got := cardFrameProps(t, frames[at+4])["Hat"]; got != cardTestHead40 {
		t.Fatalf("脱帽卡后的帽位单值帧=%q want %q", got, cardTestHead40)
	}
	// 头跟「给出此刻这件衣的卡」走，不是穿戴表的首张 / 末张：裤鞋卡 42 不给出衣。
	for _, order := range [][]int32{{42, 40}, {40, 42}} {
		if !s.cardSave(pl, order) {
			t.Fatalf("保存形象 %v", order)
		}
		if props := displayProps(t, st); props["Hat"] != cardTestHead40 || props["Cloth"] != `obj\char\b_card\cloth40` ||
			props["Pants"] != cardTestPantsOnly {
			t.Fatalf("穿戴序 %v 的外观组=%v", order, props)
		}
	}
	if !s.cardSave(pl, []int32{40}) {
		t.Fatal("保存形象 [40]")
	}
	// 帽卡永远压过头（用户 2026-12-10 晚裁决）：帽卡 / 自带 Hat 的卡不分穿戴先后都压过风物志的
	// 头。先帽卡、后带头的衣卡（真实入口）：外观组与帽位单值帧都还是帽卡；被压住时装饰层照常
	// 带着头（头跟衣走），摘掉压它的卡它就回来。
	if !s.cardSave(pl, []int32{41}) {
		t.Fatal("保存形象 [41]")
	}
	frames = cardCapture(t, pl, func() { s.handleCard(pl, cardMsg(cardInt(180), cardInt(0), cardInt(40))) })
	if appearance, at = cardAppearanceOf(t, frames); appearance["Hat"] != cardTestHatOnly || appearance["Cloth"] != `obj\char\b_card\cloth40` {
		t.Fatalf("帽卡之后穿带头的衣卡的外观组=%v", appearance)
	}
	if got := cardFrameProps(t, frames[at+4])["Hat"]; got != cardTestHatOnly {
		t.Fatalf("帽卡之后穿带头的衣卡：帽位单值帧=%q want 帽卡 %q", got, cardTestHatOnly)
	}
	if layers := cosmeticLayersOf(st); layers.CardHead != cardTestHead40 {
		t.Fatalf("被帽卡压住时装饰层仍带风物志的头=%q want %q", layers.CardHead, cardTestHead40)
	}
	st.Cards.Collected = append(st.Cards.Collected, 9)
	for _, step := range []struct {
		order []int32
		hat   string // 帽位最终显示的模型
		head  string // 装饰层带的风物志头（跟衣走，被压住时也带；衣不是带头的卡给的就空）
	}{
		{[]int32{40, 41}, cardTestHatOnly, cardTestHead40}, // 衣卡之后穿帽卡：照常压过它
		{[]int32{41, 40}, cardTestHatOnly, cardTestHead40}, // 先帽卡、后带头的衣卡：也是帽卡
		{[]int32{9, 40}, cardTestHat, cardTestHead40},      // 自带帽的衣卡 9 同样压过它（先后不论）
		{[]int32{40, 9}, cardTestHat, ""},                  // 衣换成 9 的：9 没配头，9 的帽在帽位
		{[]int32{9, 41}, cardTestHatOnly, ""},              // 卡之间仍同部位后穿者胜：帽卡压过 9 的帽
	} {
		if !s.cardSave(pl, step.order) {
			t.Fatalf("保存形象 %v", step.order)
		}
		layers := cosmeticLayersOf(st)
		if props := displayProps(t, st); props["Hat"] != step.hat || layers.CardHead != step.head {
			t.Fatalf("穿戴序 %v：Hat=%q CardHead=%q，want %q / %q", step.order, props["Hat"], layers.CardHead, step.hat, step.head)
		}
	}
	// 摘掉压它的帽卡（保存形象）：头回来；换成自带帽的衣卡 9 之后摘掉 9 也一样。
	for _, step := range []struct {
		order []int32
		hat   string
	}{
		{[]int32{41, 40}, cardTestHatOnly}, // 起点：先帽卡后衣卡
		{[]int32{40}, cardTestHead40},      // 摘帽卡 → 头
		{[]int32{40, 9}, cardTestHat},      // 后穿自带帽的衣卡
		{[]int32{40}, cardTestHead40},      // 摘 9 → 头
	} {
		if !s.cardSave(pl, step.order) {
			t.Fatalf("保存形象 %v", step.order)
		}
		if props := displayProps(t, st); props["Hat"] != step.hat {
			t.Fatalf("保存形象 %v：Hat=%q want %q", step.order, props["Hat"], step.hat)
		}
	}
	// 身份装档 / 时装档：衣卡不显示，头也不带（没穿服装 → 回落装备外观，帽位＝发型）。
	for _, mode := range []int32{1, 2} {
		st.ShowEquipType = mode
		if layers := cosmeticLayersOf(st); layers.CardHead != "" {
			t.Fatalf("档位 %d 不该带风物志的头：%+v", mode, layers)
		}
		if client := materializeProps(t, s, pl); client["Hat"] != hair || client["Hair"] != hair {
			t.Fatalf("档位 %d 的登录 0x0D：Hat=%q want 发型 %q", mode, client["Hat"], hair)
		}
	}
	st.ShowEquipType = 0
	// 全脱：回建角发型。
	frames = cardCapture(t, pl, func() { s.handleCard(pl, cardMsg(cardInt(180), cardInt(1))) })
	if appearance, at = cardAppearanceOf(t, frames); appearance["Cloth"] != `obj\char\b_jianghu001\b_cloth001` {
		t.Fatalf("全脱后的外观组=%v", appearance)
	}
	if got := cardFrameProps(t, frames[at+4])["Hat"]; got != hair {
		t.Fatalf("全脱后的帽位单值帧=%q want 发型 %q", got, hair)
	}
	// 女号：衣与头都按性别取（女模型 / 女头）。
	st.Sex = 2
	if !s.cardEquip(pl, []int32{40}) {
		t.Fatal("女号穿衣卡 40")
	}
	if client := materializeProps(t, s, pl); client["Hat"] != cardTestGHead40 || client["Cloth"] != `obj\char\g_card\cloth40` {
		t.Fatalf("女号登录 0x0D：Hat=%q Cloth=%q", client["Hat"], client["Cloth"])
	}
	// 女号的头同样被帽卡压过（先后不论）。
	for _, order := range [][]int32{{41, 40}, {40, 41}} {
		s.cardSave(pl, order) // 与现表相同时不重推
		if client := materializeProps(t, s, pl); client["Hat"] != cardTestHatOnly || client["Cloth"] != `obj\char\g_card\cloth40` {
			t.Fatalf("女号穿戴序 %v 的登录 0x0D：Hat=%q Cloth=%q", order, client["Hat"], client["Cloth"])
		}
	}
	if !s.cardSave(pl, []int32{40}) {
		t.Fatal("女号摘帽卡")
	}
	if client := materializeProps(t, s, pl); client["Hat"] != cardTestGHead40 {
		t.Fatalf("女号摘掉帽卡后的登录 0x0D：Hat=%q want %q", client["Hat"], cardTestGHead40)
	}
	// 卡 9 女装没声明帽：女号先穿帽卡 41、后穿 9——没有头可带，帽卡照旧（按性别取，不拿男头凑）。
	if !s.cardSave(pl, []int32{41, 9}) {
		t.Fatal("保存形象 [41,9]")
	}
	if client := materializeProps(t, s, pl); client["Hat"] != cardTestHatOnly || client["Cloth"] != cardTestGCloth {
		t.Fatalf("女号穿戴序 [41,9] 的登录 0x0D：Hat=%q Cloth=%q", client["Hat"], client["Cloth"])
	}
}

func TestCardEquip180(t *testing.T) {
	s, pl := cardFixture(t)
	st := &pl.roleState
	st.Cards.Collected = []int32{5, 9}
	// 未收集拒穿（按持有解锁）。
	frames := cardCapture(t, pl, func() { s.handleCard(pl, cardMsg(cardInt(180), cardInt(0), cardText("6"))) })
	if len(frames) != 0 || len(st.Cards.Equipped) != 0 {
		t.Fatalf("未收集的卡不应穿：%x %v", frames, st.Cards.Equipped)
	}
	// 穿衣卡（串卡号）：UseCardRec / CardSkillRec 整推、View40 预留段、外观整刷、身体槽模型。
	frames = cardCapture(t, pl, func() { s.handleCard(pl, cardMsg(cardInt(180), cardInt(0), cardText("9"))) })
	if len(st.Cards.Equipped) != 1 || st.Cards.Equipped[0] != 9 {
		t.Fatalf("穿戴表=%v", st.Cards.Equipped)
	}
	if got := attireRecordRows(frames, 324); got != 1 || len(cardDelRows(frames, 324)) != 0 {
		t.Fatalf("UseCardRec 应只加 1 行：%d %v", got, cardDelRows(frames, 324))
	}
	if got := attireRecordRows(frames, 326); got != 1 || len(cardDelRows(frames, 326)) != 0 {
		t.Fatalf("CardSkillRec 应只加 1 行：%d", got)
	}
	if !frameContains(frames, []byte("fwz_test_02")) {
		t.Fatalf("衣卡技能应在记录行 / View40 行里：%x", frames)
	}
	var view40 [][2]uint16
	for _, row := range attireViewRows(frames) {
		if row[0] == 40 {
			view40 = append(view40, row)
		}
	}
	if len(view40) != 1 || view40[0] != [2]uint16{40, 785} {
		t.Fatalf("View40 预留段=%v", view40)
	}
	appearance, at := cardAppearanceOf(t, frames)
	if appearance["ShowEquipType"] != "0" || appearance["Cloth"] != cardTestCloth || appearance["Hat"] != cardTestHat ||
		appearance["Weapon"] != cardTestWeapon {
		t.Fatalf("外观=%v", appearance)
	}
	if _, has := appearance["Hair"]; has {
		t.Fatalf("穿上卡帽也不动 Hair——外观组不该带它（官服运行期零 Hair 帧）：%v", appearance)
	}
	if cardFramesCarryHair(t, frames) {
		t.Fatalf("穿衣卡这一簇里不该有任何 Hair 帧：%x", frames)
	}
	if _, has := appearance["WeaponMode"]; has {
		t.Fatalf("没有卡武器不应带 WeaponMode：%v", appearance)
	}
	// 外观之后是身体四槽的模型单值帧（官服脱装方言：显式回推此刻该显示的模型）。
	if len(frames) != at+1+4 {
		t.Fatalf("外观后应跟 4 帧槽模型：共 %d 帧，外观在第 %d", len(frames), at)
	}
	for i, name := range []string{"Cloth", "Pants", "Shoes", "Hat"} {
		props := cardFrameProps(t, frames[at+1+i])
		if len(props) != 1 {
			t.Fatalf("槽模型帧 %d 应是单属性：%v", i, props)
		}
		if _, has := props[name]; !has {
			t.Fatalf("槽模型帧 %d 应是 %s：%v", i, name, props)
		}
	}
	if got := cardFrameProps(t, frames[at+1])["Cloth"]; got != cardTestCloth {
		t.Fatalf("Cloth 槽模型=%q", got)
	}
	// 穿武器卡（整数被编成 double 也认）：两张表倒序删旧行再整加，View40 先清后加。
	frames = cardCapture(t, pl, func() { s.handleCard(pl, cardMsg(cardInt(180), cardDouble(0), cardDouble(5))) })
	if len(st.Cards.Equipped) != 2 || st.Cards.Equipped[1] != 5 {
		t.Fatalf("穿戴表=%v", st.Cards.Equipped)
	}
	if got, del := attireRecordRows(frames, 324), cardDelRows(frames, 324); got != 2 || len(del) != 1 || del[0] != 0 {
		t.Fatalf("UseCardRec 重建：加 %d 删 %v", got, del)
	}
	if got, del := attireRecordRows(frames, 326), cardDelRows(frames, 326); got != 2 || len(del) != 1 || del[0] != 0 {
		t.Fatalf("CardSkillRec 重建：加 %d 删 %v", got, del)
	}
	view40 = nil
	for _, f := range frames {
		if len(f) >= 5 && f[0] == 0x19 && binary.LittleEndian.Uint16(f[1:]) == 40 {
			if row := binary.LittleEndian.Uint16(f[3:]); row >= 785 {
				view40 = append(view40, [2]uint16{0x19, row})
			}
		}
	}
	for _, row := range attireViewRows(frames) {
		if row[0] == 40 {
			view40 = append(view40, [2]uint16{0x18, row[1]})
		}
	}
	if len(view40) != 3 || view40[0] != [2]uint16{0x19, 785} || view40[1] != [2]uint16{0x18, 785} || view40[2] != [2]uint16{0x18, 786} {
		t.Fatalf("View40 预留段应先清 785 再加 785/786：%v", view40)
	}
	appearance, _ = cardAppearanceOf(t, frames)
	if appearance["Weapon"] != cardTestSword || appearance["WeaponMode"] != "sword1_1" || appearance["ActionSet"] != "2h" {
		t.Fatalf("卡武器外观=%v", appearance)
	}
	if !pl.cosmetic.weaponModeSet {
		t.Fatal("顶过 WeaponMode 的 memo 应置位")
	}
	// 全脱：UseCardRec 倒序删；CardSkillRec 清表只发一张 0x14 挂载帧、不跟行（官服形态）；外观回真实
	// 武器，同帧回推 WeaponMode。Hair 全程不动（官服运行期零 Hair 帧）。
	frames = cardCapture(t, pl, func() { s.handleCard(pl, cardMsg(cardInt(180), cardInt(1))) })
	if len(st.Cards.Equipped) != 0 {
		t.Fatalf("全脱后=%v", st.Cards.Equipped)
	}
	if del := cardDelRows(frames, 324); len(del) != 2 || del[0] != 1 || del[1] != 0 {
		t.Fatalf("UseCardRec 删行序=%v", del)
	}
	if del, mounts := cardDelRows(frames, 326), cardMountFrames(frames); len(del) != 0 || !slices.Equal(mounts, []uint16{326}) {
		t.Fatalf("CardSkillRec 清表应只发一张 0x14：删 %v 挂载 %v", del, mounts)
	}
	if got := attireRecordRows(frames, 324); got != 0 {
		t.Fatalf("空表不应再加：%d", got)
	}
	removes := 0
	for _, f := range frames {
		if len(f) >= 5 && f[0] == 0x19 && binary.LittleEndian.Uint16(f[1:]) == 40 {
			removes++
		}
	}
	if removes != 2 {
		t.Fatalf("View40 预留段应清 2 行：%d", removes)
	}
	appearance, _ = cardAppearanceOf(t, frames)
	if appearance["Weapon"] != cardTestWeapon || appearance["WeaponMode"] != "" {
		t.Fatalf("全脱后外观（Weapon 回真实、WeaponMode 回推）=%v", appearance)
	}
	if _, has := appearance["Hair"]; has || cardFramesCarryHair(t, frames) {
		t.Fatalf("全脱（卡帽撤掉）不该回推 Hair——官服从不碰它：%v", appearance)
	}
	if pl.cosmetic.weaponModeSet {
		t.Fatal("回推后 memo 应复位")
	}
	// 保存形象：整表替换，未收集的丢、重复去重；同表再存零帧。
	frames = cardCapture(t, pl, func() {
		s.handleCard(pl, cardMsg(cardInt(180), cardInt(11), cardInt(0), cardText("5"), cardText("9"), cardText("5"), cardText("6")))
	})
	if len(st.Cards.Equipped) != 2 || st.Cards.Equipped[0] != 5 || st.Cards.Equipped[1] != 9 {
		t.Fatalf("保存形象=%v", st.Cards.Equipped)
	}
	if frames = cardCapture(t, pl, func() {
		s.handleCard(pl, cardMsg(cardInt(180), cardInt(11), cardInt(0), cardText("5"), cardText("9")))
	}); len(frames) != 0 {
		t.Fatalf("同表再存应零帧：%x", frames)
	}
	if frames = cardCapture(t, pl, func() { s.handleCard(pl, cardMsg(cardInt(180), cardInt(0), cardText("5"))) }); len(frames) != 0 {
		t.Fatalf("已在穿戴表的卡再穿应零帧：%x", frames)
	}
	// 其余子令留痕不受理。
	if frames = cardCapture(t, pl, func() { s.handleCard(pl, cardMsg(cardInt(180), cardInt(7), cardText("5"))) }); len(frames) != 0 {
		t.Fatalf("未受理子令不应发帧：%x", frames)
	}
	if frames = cardCapture(t, pl, func() { s.handleCard(pl, cardMsg(cardInt(180), cardDouble(0.5))) }); len(frames) != 0 {
		t.Fatalf("畸形子令不应发帧：%x", frames)
	}
}

// 按持有解锁：卡牌道具入包（发放 / 漏斗）即收进收集集并重推位图；登录扫描背包。
func TestCardOwnershipUnlock(t *testing.T) {
	s, pl := cardFixture(t)
	st := &pl.roleState
	frames := cardCapture(t, pl, func() {
		if _, _, err := s.grantBagItem(pl, "card_item_10009", 1, 1); err != nil {
			t.Fatal(err)
		}
	})
	if len(st.Cards.Collected) != 1 || st.Cards.Collected[0] != 9 {
		t.Fatalf("持有即收集=%v", st.Cards.Collected)
	}
	if got := attireRecordRows(frames, 322); got != 1 || len(cardDelRows(frames, 322)) != 0 {
		t.Fatalf("CardRec 应只加 1 行（卡 9 在第 0 行）：%d", got)
	}
	if !bytes.Contains(frames[len(frames)-1], binary.LittleEndian.AppendUint32(nil, 1<<8)) {
		t.Fatalf("位图首行应含卡 9 的位（1<<8）：%x", frames[len(frames)-1])
	}
	frames = cardCapture(t, pl, func() {
		if _, _, err := s.grantBagItem(pl, "card_item_10005", 1, 1); err != nil {
			t.Fatal(err)
		}
	})
	if len(st.Cards.Collected) != 2 {
		t.Fatalf("收集集=%v", st.Cards.Collected)
	}
	if got, del := attireRecordRows(frames, 322), cardDelRows(frames, 322); got != 1 || len(del) != 1 {
		t.Fatalf("位图重建：加 %d 删 %v", got, del)
	}
	frames = cardCapture(t, pl, func() {
		if _, _, err := s.grantBagItem(pl, "card_item_10005", 1, 1); err != nil {
			t.Fatal(err)
		}
	})
	if attireRecordRows(frames, 322) != 0 {
		t.Fatalf("已收集的卡再入包不应重推位图：%x", frames)
	}
	// 穿脱漏斗（stackOrAddBagItem）同样收集。
	frames = cardCapture(t, pl, func() {
		if _, err := s.stackOrAddBagItem(pl, rolestate.BagItem{Slot: 20, ConfigID: "card_item_10009", ItemType: 88, Amount: 1, ViewID: 1}); err != nil {
			t.Fatal(err)
		}
	})
	if attireRecordRows(frames, 322) != 0 {
		t.Fatalf("已收集的卡走漏斗不应重推：%x", frames)
	}
	// 登录扫描：背包里的卡牌道具收进收集集；带 CardID 但不是卡牌道具的不算；穿戴表剔目录外 / 未收集。
	pl.roleState.Cards = rolestate.Cards{Equipped: []int32{1200, 9999}}
	pl.roleState.BagItems = []rolestate.BagItem{
		{Slot: 1, ConfigID: "card_item_10005", ItemType: 88, Amount: 2, ViewID: 1},
		{Slot: 2, ConfigID: "not_card_item", ItemType: 1, Amount: 1, ViewID: 1},
	}
	s.cardLoginPrepare(pl)
	if len(st.Cards.Collected) != 1 || st.Cards.Collected[0] != 5 || len(st.Cards.Equipped) != 0 {
		t.Fatalf("登录扫描=%+v", st.Cards)
	}
	pl.roleState.Cards.Equipped = []int32{5}
	s.cardLoginPrepare(pl)
	if len(st.Cards.Equipped) != 1 {
		t.Fatalf("已收集的穿戴卡应保留：%v", st.Cards.Equipped)
	}
	// 存档往返。
	raw, err := rolestate.MarshalRoleState(*st)
	if err != nil {
		t.Fatal(err)
	}
	back, err := rolestate.UnmarshalRoleState(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(back.Cards.Collected) != 1 || len(back.Cards.Equipped) != 1 || back.Cards.Equipped[0] != 5 {
		t.Fatalf("往返后=%+v", back.Cards)
	}
	if strings.Contains(raw, `"worn"`) {
		t.Fatal("身份装穿戴不另记（栏位件是真源），存档不应有 worn 键")
	}
}

// 面具卡：m169 挂 / 摘（增量 diff：先摘旧名再挂新名），按性别取 buff 名。面具不跟显示档位——
// 官服三档都戴（大号登陆包 40 人交叉：档位 1 / 2 的面具卡照挂），切档不动它。
func TestCardMaskBuff(t *testing.T) {
	s, pl := cardFixture(t)
	st := &pl.roleState
	st.Cards.Collected = []int32{310, 311}
	// 江湖装档（缺省）穿面具卡：挂上。
	frames := cardCapture(t, pl, func() { s.handleCard(pl, cardMsg(cardInt(180), cardInt(0), cardText("310"))) })
	if got := cardMaskFrames(frames); len(got) != 1 || got[0] != [2]string{"add", "buf_fwz_b_face01"} || len(st.Cards.Equipped) != 1 {
		t.Fatalf("穿面具卡应挂面具：%v", got)
	}
	if idx := frameIndexOfCustom(frames, 169); idx < 0 || !bytes.Contains(frames[idx], []byte(pl.Name)) {
		t.Fatalf("m169 应带玩家名：%x", frames)
	}
	// 切到时装档 / 身份装档 / 回江湖装档：都不动面具。
	for _, show := range []int32{2, 1, 0} {
		frames = cardCapture(t, pl, func() { s.handleShowEquipType(pl, attireMsg(61, show, "")) })
		if got := cardMaskFrames(frames); len(got) != 0 {
			t.Fatalf("切到 %d 不应动面具：%v", show, got)
		}
	}
	frames = cardCapture(t, pl, func() { s.handleCard(pl, cardMsg(cardInt(180), cardInt(0), cardText("311"))) })
	if got := cardMaskFrames(frames); len(got) != 2 || got[0] != [2]string{"remove", "buf_fwz_b_face01"} || got[1] != [2]string{"add", "buf_fwz_b_face02"} {
		t.Fatalf("换面具=%v", got)
	}
	frames = cardCapture(t, pl, func() { s.handleCard(pl, cardMsg(cardInt(180), cardInt(1))) })
	if got := cardMaskFrames(frames); len(got) != 1 || got[0] != [2]string{"remove", "buf_fwz_b_face02"} {
		t.Fatalf("摘面具=%v", got)
	}
	if frames = cardCapture(t, pl, func() { s.syncMaskBuff(pl) }); len(frames) != 0 {
		t.Fatalf("没面具时同步应零帧：%x", frames)
	}
	// 女号取女 buff；登录 / 重入整推时重挂（之后同步零帧）。
	st.Sex = 2
	st.Cards.Equipped = []int32{310}
	frames = cardCapture(t, pl, func() { s.pushCardRecords(pl) })
	if got := cardMaskFrames(frames); len(got) != 1 || got[0] != [2]string{"add", "buf_fwz_g_face01"} {
		t.Fatalf("女号登录重挂=%v", got)
	}
	if frames = cardCapture(t, pl, func() { s.syncMaskBuff(pl) }); len(frames) != 0 {
		t.Fatalf("重挂后同步应零帧：%x", frames)
	}
	// 身份装档登录：同样挂。
	st.ShowEquipType = 1
	frames = cardCapture(t, pl, func() { s.pushCardRecords(pl) })
	if got := cardMaskFrames(frames); len(got) != 1 || got[0] != [2]string{"add", "buf_fwz_g_face01"} {
		t.Fatalf("身份装档登录也应挂面具：%v", got)
	}
}

// 生效技能表 CardSkillRec 跟显示（官服 小号服装切换：穿衣卡加行；切到身份装 / 时装档 op=14 清表；
// 切回江湖装档再加行），View40 技能行跟穿戴不动。武器卡三档都在 → 它的技能行一直留着。
func TestCardSkillTableFollowsDisplay(t *testing.T) {
	s, pl := cardFixture(t)
	st := &pl.roleState
	st.Cards.Collected = []int32{5, 9}
	s.handleCard(pl, cardMsg(cardInt(180), cardInt(0), cardInt(5)))
	s.handleCard(pl, cardMsg(cardInt(180), cardInt(0), cardInt(9)))
	if skills := activeCardSkills(st); strings.Join(skills, ",") != "fwz_test_01,fwz_test_02" {
		t.Fatalf("穿戴技能=%v", skills)
	}
	// 首帧 ShowEquipType 单值帧，然后才是技能表的帧。
	switchTo := func(show int32) [][]byte {
		t.Helper()
		frames := cardCapture(t, pl, func() { s.handleShowEquipType(pl, attireMsg(61, show, "")) })
		if len(frames) == 0 || frames[0][0] != 0x10 || cardFrameProps(t, frames[0])["ShowEquipType"] != strconv.Itoa(int(show)) {
			t.Fatalf("切到 %d 首帧应是 ShowEquipType 单值帧：%x", show, frames)
		}
		return frames
	}
	// 江湖装 → 时装：衣服卡的技能行撤掉（表里只剩武器卡的），View40 不动。
	frames := switchTo(2)
	if got, del := attireRecordRows(frames, 326), cardDelRows(frames, 326); got != 1 || len(del) != 2 || del[0] != 1 || del[1] != 0 {
		t.Fatalf("切到时装 CardSkillRec：加 %d 删 %v", got, del)
	}
	if frameContains(frames, []byte("fwz_test_02")) || !frameContains(frames, []byte("fwz_test_01")) {
		t.Fatalf("切到时装技能表应只剩武器卡技能：%x", frames)
	}
	if ops := cardReservedViewOps(frames); len(ops) != 0 {
		t.Fatalf("切档不应动 View40 技能行：%v", ops)
	}
	if skills := displayedCardSkills(st); strings.Join(skills, ",") != "fwz_test_01" {
		t.Fatalf("时装档在显示的技能=%v", skills)
	}
	// 时装 → 江湖装：衣服卡的技能行回来。
	frames = switchTo(0)
	if got, del := attireRecordRows(frames, 326), cardDelRows(frames, 326); got != 2 || len(del) != 1 || del[0] != 0 {
		t.Fatalf("切回江湖装 CardSkillRec：加 %d 删 %v", got, del)
	}
	if len(cardReservedViewOps(frames)) != 0 {
		t.Fatalf("切档不应动 View40 技能行：%v", cardReservedViewOps(frames))
	}
	// 只剩衣服卡（没有武器卡）：切到身份装档 → 清表只发一张 0x14 挂载帧（官服 t=124.750）；切回
	// 江湖装档只加一行（官服 t=128.128）。
	s.handleCard(pl, cardMsg(cardInt(180), cardInt(11), cardInt(0), cardText("9")))
	frames = switchTo(1)
	if del, mounts, adds := cardDelRows(frames, 326), cardMountFrames(frames), attireRecordRows(frames, 326); len(del) != 0 || adds != 0 ||
		!slices.Equal(mounts, []uint16{326}) {
		t.Fatalf("切到身份装清 CardSkillRec：删 %v 挂载 %v 加 %d", del, mounts, adds)
	}
	if pl.cosmetic.rows.cardSkill != 0 {
		t.Fatalf("清表后行数 memo=%d", pl.cosmetic.rows.cardSkill)
	}
	frames = switchTo(0)
	if del, mounts, adds := cardDelRows(frames, 326), cardMountFrames(frames), attireRecordRows(frames, 326); len(del) != 0 || len(mounts) != 0 || adds != 1 {
		t.Fatalf("切回江湖装加行：删 %v 挂载 %v 加 %d", del, mounts, adds)
	}
	if !frameContains(frames, []byte("fwz_test_02")) || len(pl.cosmetic.skills) != 1 {
		t.Fatalf("加回的应是衣卡技能、View40 预留段一直是 1 行：%x %v", frames, pl.cosmetic.skills)
	}
	// 同值再切零帧。
	if frames = cardCapture(t, pl, func() { s.handleShowEquipType(pl, attireMsg(61, 0, "")) }); len(frames) != 0 {
		t.Fatalf("同值切档应零帧：%x", frames)
	}
}

// 卡在身份装 / 时装档不显示：用卡 / 撤卡不重推外观——只有 UseCardRec 行帧（官服时装档用卡
// 只动 UseCardRec 行，小号服装切换 t=393.234 / 396.423 / 397.314）；326 不加行（跟显示），View40
// 预留段照加（跟穿戴）。武器卡三档都在：时装档用上照推 Weapon、326 加行。
func TestCardHiddenByModeNoAppearance(t *testing.T) {
	s, pl := cardFixture(t)
	st := &pl.roleState
	st.Cards.Collected = []int32{5, 9, 300}
	st.ShowEquipType = 2
	propFrames := func(frames [][]byte) int {
		n := 0
		for _, f := range frames {
			if len(f) >= 12 && f[0] == 0x10 {
				n++
			}
		}
		return n
	}
	// 时装档用衣帽卡：UseCardRec 加 1 行、View40 预留段加 1 行；外观组 / 槽模型单值帧 / 326 都不发。
	frames := cardCapture(t, pl, func() { s.handleCard(pl, cardMsg(cardInt(180), cardInt(0), cardInt(9))) })
	if got, adds := attireRecordRows(frames, 324), attireRecordRows(frames, 326); got != 1 || adds != 0 || len(cardDelRows(frames, 326)) != 0 {
		t.Fatalf("时装档用衣卡：UseCardRec 加 %d、CardSkillRec 加 %d", got, adds)
	}
	if got := cardReservedViewOps(frames); len(got) != 1 || got[0] != [2]uint16{0x18, 785} {
		t.Fatalf("View40 预留段跟穿戴：%v", got)
	}
	if n := propFrames(frames); n != 0 {
		t.Fatalf("时装档用衣卡不应发外观帧（0x10 %d 帧）：%x", n, frames)
	}
	// 再用披风卡：同样只有 UseCardRec 重建（倒序删旧行 + 整加）。
	frames = cardCapture(t, pl, func() { s.handleCard(pl, cardMsg(cardInt(180), cardInt(0), cardInt(300))) })
	if got, del := attireRecordRows(frames, 324), cardDelRows(frames, 324); got != 2 || len(del) != 1 || propFrames(frames) != 0 {
		t.Fatalf("时装档用披风卡：UseCardRec 加 %d 删 %v，0x10 %d 帧：%x", got, del, propFrames(frames), frames)
	}
	// 用武器卡：三档都在——Weapon 推下去，326 加它的技能行。
	frames = cardCapture(t, pl, func() { s.handleCard(pl, cardMsg(cardInt(180), cardInt(0), cardInt(5))) })
	appearance, _ := cardAppearanceOf(t, frames)
	if appearance["Weapon"] != cardTestSword || appearance["WeaponMode"] != "sword1_1" || attireRecordRows(frames, 326) != 1 {
		t.Fatalf("时装档用武器卡应推 Weapon 与技能表行：%v %x", appearance, frames)
	}
	// View40 预留段照旧清旧行再加（剩武器卡技能一行）；外观没变不发。
	frames = cardCapture(t, pl, func() { s.handleCard(pl, cardMsg(cardInt(180), cardInt(11), cardInt(1), cardInt(5))) })
	if got, del := attireRecordRows(frames, 324), cardDelRows(frames, 324); got != 1 || len(del) != 3 {
		t.Fatalf("保存形象：UseCardRec 加 %d 删 %v", got, del)
	}
	if ops, n := cardReservedViewOps(frames), propFrames(frames); !slices.Equal(ops, [][2]uint16{{0x19, 785}, {0x19, 786}, {0x18, 785}}) || n != 0 {
		t.Fatalf("保存形象：View40 预留段=%v，外观帧 %d：%x", ops, n, frames)
	}
	if len(cardDelRows(frames, 326)) != 0 || attireRecordRows(frames, 326) != 0 {
		t.Fatalf("保存形象：武器卡技能表行没变不应动 326：%x", frames)
	}
}

// 登录 / 切图重入往新建对象上整推（只加不删）；活对象重建倒序删再整加；就绪簇带 View40
// 预留段。
func TestCardRecordsLoginAndRebuild(t *testing.T) {
	s, pl := cardFixture(t)
	st := &pl.roleState
	st.Cards.Collected = []int32{5, 9, 1200}
	st.Cards.Equipped = []int32{9}
	st.Fashion.Suits = []string{"suit_a"}
	frames := cardCapture(t, pl, func() { s.pushCardRecords(pl) })
	if got := attireRecordRows(frames, 322); got != 38 || len(cardDelRows(frames, 322)) != 0 {
		t.Fatalf("CardRec 应 38 行（卡 1200 在第 37 行）只加：%d %v", got, cardDelRows(frames, 322))
	}
	if got := attireRecordRows(frames, 324); got != 1 {
		t.Fatalf("UseCardRec=%d", got)
	}
	if got := attireRecordRows(frames, 326); got != 1 {
		t.Fatalf("CardSkillRec=%d", got)
	}
	if got := attireRecordRows(frames, 315); got != 1 || !frameContains(frames, []byte("suit_a")) {
		t.Fatalf("FashionSuitRec=%d", got)
	}
	if pl.cosmetic.rows.cardRec != 38 || pl.cosmetic.rows.useCard != 1 || pl.cosmetic.rows.cardSkill != 1 || pl.cosmetic.rows.fashionSuit != 1 {
		t.Fatalf("memo=%+v", pl.cosmetic.rows)
	}
	if len(pl.cosmetic.skills) != 1 || pl.cosmetic.skills[0] != "fwz_test_02" {
		t.Fatalf("View40 预留段 memo=%v", pl.cosmetic.skills)
	}
	// 活对象重建：四张表都是倒序删旧行 + 整加。
	frames = cardCapture(t, pl, func() { s.repushCardRecords(pl) })
	for _, c := range []struct {
		record uint16
		rows   int
	}{{322, 38}, {324, 1}, {326, 1}, {315, 1}} {
		del := cardDelRows(frames, c.record)
		if len(del) != c.rows {
			t.Fatalf("记录 %d 删行数=%d want %d", c.record, len(del), c.rows)
		}
		for i, row := range del {
			if int(row) != c.rows-1-i {
				t.Fatalf("记录 %d 删行应倒序：%v", c.record, del)
			}
		}
		if got := attireRecordRows(frames, c.record); got != c.rows {
			t.Fatalf("记录 %d 加行=%d want %d", c.record, got, c.rows)
		}
	}
	// 就绪簇：View40 预留段带衣卡技能行（785）。
	ready, err := entergen.ReadyFrames(s.enterContext(pl, false), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	rows := attireViewRows(ready)
	found := false
	for _, row := range rows {
		if row == [2]uint16{40, 785} {
			found = true
		}
	}
	if !found || !frameContains(ready, []byte("fwz_test_02")) {
		t.Fatalf("就绪簇应带 View40 卡牌技能行：%v", rows)
	}
	// 切图重入：玩家对象重建，四张表只加不删。
	frames = cardCapture(t, pl, func() { s.reentryReady(pl, &sceneSwitchState{source: "card-test"}) })
	if got := attireRecordRows(frames, 322); got != 38 || len(cardDelRows(frames, 322)) != 0 {
		t.Fatalf("重入 CardRec：加 %d 删 %v", got, cardDelRows(frames, 322))
	}
	if got := attireRecordRows(frames, 315); got != 1 || len(cardDelRows(frames, 315)) != 0 {
		t.Fatalf("重入 FashionSuitRec：加 %d 删 %v", got, cardDelRows(frames, 315))
	}
}

// 卡牌技能施放：技能须由生效卡授予（武器卡须与手持武器种类匹配）；常态下受理簇尾
// 补警戒态 LogicState=2（与 m211 同形，warning.go），m20 在它之前。
func TestCardSkillCast(t *testing.T) {
	s, pl := cardFixture(t)
	st := &pl.roleState
	st.Cards.Collected = []int32{5, 9}
	prev := combatAfterFunc
	combatAfterFunc = func(time.Duration, func()) *time.Timer {
		timer := time.NewTimer(time.Hour)
		timer.Stop()
		return timer
	}
	t.Cleanup(func() { combatAfterFunc = prev })
	frames := cardCapture(t, pl, func() { s.handleCard(pl, cardMsg(cardInt(180), cardInt(2), cardText("fwz_test_01"))) })
	if len(frames) != 0 {
		t.Fatalf("没有生效卡授予的技能应零帧：%x", frames)
	}
	s.handleCard(pl, cardMsg(cardInt(180), cardInt(0), cardInt(5)))
	frames = cardCapture(t, pl, func() { s.handleCard(pl, cardMsg(cardInt(180), cardInt(2), cardText("fwz_test_01"))) })
	// 常态受理：拔刀帧在受理簇尾（m20 之后、全簇最后一帧）。
	idx := frameIndexOfCustom(frames, 20)
	if idx < 0 || idx+2 != len(frames) || frames[idx+1][0] != 0x10 || cardFrameProps(t, frames[idx+1])["LogicState"] != "2" {
		t.Fatalf("常态卡牌技能受理簇尾应补警戒态：%x", frames)
	}
	// 衣卡没穿 → 它的技能不生效；换了武器种类 → 武器卡技能不生效。
	frames = cardCapture(t, pl, func() { s.handleCard(pl, cardMsg(cardInt(180), cardInt(2), cardText("fwz_test_02"))) })
	if len(frames) != 0 {
		t.Fatalf("衣卡没穿时技能不应生效：%x", frames)
	}
	st.Equips[0].ItemType = 101
	frames = cardCapture(t, pl, func() { s.handleCard(pl, cardMsg(cardInt(180), cardInt(2), cardText("fwz_test_01"))) })
	if len(frames) != 0 {
		t.Fatalf("武器种类不符时武器卡技能不应生效：%x", frames)
	}
	// 目录里没有的技能不进生效表（View40 行要 StaticData）。
	st.Equips[0].ItemType = 102
	if skills := activeCardSkills(st); strings.Join(skills, ",") != "fwz_test_01" {
		t.Fatalf("生效技能=%v", skills)
	}
}

func TestGmCard(t *testing.T) {
	s, pl := cardFixture(t)
	nc := &attireGMConn{}
	s.gmCard(pl, nc, []string{"card", "lizy86", "list"})
	if out := nc.String(); !strings.Contains(out, "收集 0 张") || !strings.Contains(out, "目录 14 张") || !strings.Contains(out, "显示档位 0（江湖装）") {
		t.Fatalf("list=%s", out)
	}
	s.gmCard(pl, nc, []string{"card", "who", "grantall"})
	if len(pl.roleState.Cards.Collected) != 14 || !strings.Contains(nc.String(), "新收集 14 张") {
		t.Fatalf("grantall=%v %s", pl.roleState.Cards.Collected, nc.String())
	}
	s.gmCard(pl, nc, []string{"card", "who", "equip", "9"})
	if len(pl.roleState.Cards.Equipped) != 1 || !strings.Contains(nc.String(), "已穿") {
		t.Fatalf("equip=%v %s", pl.roleState.Cards.Equipped, nc.String())
	}
	s.gmCard(pl, nc, []string{"card", "who", "equip", "9"})
	if !strings.Contains(nc.String(), "已在穿戴表") {
		t.Fatalf("重复穿=%s", nc.String())
	}
	s.gmCard(pl, nc, []string{"card", "who", "equip", "99999"})
	if !strings.Contains(nc.String(), "不在目录") {
		t.Fatalf("目录外=%s", nc.String())
	}
	// 落物品目录行的分类页（gm item 同款；测试里的物品目录是仓库 testdata 的，不随夹具树）。
	wantView := 1
	if entry, ok := s.itemCatalogOf().Lookup("card_item_10005"); ok && entry.ViewID >= 1 && entry.ViewID <= 4 {
		wantView = entry.ViewID
	}
	s.gmCard(pl, nc, []string{"card", "who", "give", "5"})
	if row := treasureRowOf(pl, "card_item_10005"); row == nil || row.ViewID != wantView {
		t.Fatalf("give（应落分类页 %d）=%+v %s", wantView, row, nc.String())
	}
	s.gmCard(pl, nc, []string{"card", "who", "unequip", "9"})
	if len(pl.roleState.Cards.Equipped) != 0 || !strings.Contains(nc.String(), "已脱") {
		t.Fatalf("unequip=%v %s", pl.roleState.Cards.Equipped, nc.String())
	}
	s.gmCard(pl, nc, []string{"card", "who", "push"})
	if !strings.Contains(nc.String(), "已重建") {
		t.Fatalf("push=%s", nc.String())
	}
	s.gmCard(pl, nc, []string{"card", "who"})
	if !strings.Contains(nc.String(), "usage") {
		t.Fatalf("usage=%s", nc.String())
	}
}

// cardAppearanceFrames 帧序里的外观整刷帧（带 ShowEquipType 的 0x10）。
func cardAppearanceFrames(t *testing.T, frames [][]byte) []map[string]string {
	t.Helper()
	var out []map[string]string
	for _, f := range frames {
		if len(f) >= 12 && f[0] == 0x10 {
			props := cardFrameProps(t, f)
			if _, has := props["ShowEquipType"]; has {
				out = append(out, props)
			}
		}
	}
	return out
}

// cardReservedViewOps 帧序里 View40 预留段（785 起）的行操作：(0x19 删 / 0x18 加, 行号)。
func cardReservedViewOps(frames [][]byte) [][2]uint16 {
	var out [][2]uint16
	for _, f := range frames {
		if len(f) >= 5 && f[0] == 0x19 && binary.LittleEndian.Uint16(f[1:]) == 40 {
			if row := binary.LittleEndian.Uint16(f[3:]); row >= entergen.CardSkillViewBase {
				out = append(out, [2]uint16{0x19, row})
			}
		}
	}
	for _, row := range attireViewRows(frames) {
		if row[0] == 40 && row[1] >= entergen.CardSkillViewBase {
			out = append(out, [2]uint16{0x18, row[1]})
		}
	}
	return out
}

// 同日审查修订：哪张武器卡生效取决于手持武器种类——脱 / 换真武器走的是穿脱主链（不经
// 180），生效卡牌技能表（CardSkillRec + View40 预留段）也要跟着对齐；没变零帧。登录 /
// 重入时武器卡在位另整推一次外观组（2026-12-06 起 0x0D 自己带 Weapon，这一组是同值重申；
// 见 TestLoginMaterializeCarriesWeapon）。
func TestCardSkillsFollowWeapon(t *testing.T) {
	s, pl := cardFixture(t)
	st := &pl.roleState
	st.Cards.Collected = []int32{5, 9}
	s.handleCard(pl, cardMsg(cardInt(180), cardInt(0), cardInt(5)))
	s.handleCard(pl, cardMsg(cardInt(180), cardInt(0), cardInt(9)))
	if skills := activeCardSkills(st); strings.Join(skills, ",") != "fwz_test_01,fwz_test_02" {
		t.Fatalf("生效技能=%v", skills)
	}
	wire := int32(entergen.BagWireViewOf(2))
	// 脱真武器：武器卡不再生效——CardSkillRec 倒序删 2 行再加 1 行，View40 预留段清两行重加
	// 衣卡那一行，外观 Weapon 回空、同帧回推 WeaponMode。
	frames := cardCapture(t, pl, func() { s.moveUnequip(pl, entergen.EquipSlotWeapon, wire, 0) })
	if got, del := attireRecordRows(frames, 326), cardDelRows(frames, 326); got != 1 || len(del) != 2 || del[0] != 1 || del[1] != 0 {
		t.Fatalf("脱武器后 CardSkillRec：加 %d 删 %v", got, del)
	}
	if frameContains(frames, []byte("fwz_test_01")) {
		t.Fatalf("脱武器后不应再推武器卡技能：%x", frames)
	}
	if ops := cardReservedViewOps(frames); len(ops) != 3 || ops[0] != [2]uint16{0x19, 785} || ops[1] != [2]uint16{0x19, 786} || ops[2] != [2]uint16{0x18, 785} {
		t.Fatalf("脱武器后 View40 预留段=%v", ops)
	}
	appearance := cardAppearanceFrames(t, frames)
	if len(appearance) != 1 || appearance[0]["Weapon"] != "" || appearance[0]["WeaponMode"] != "" {
		t.Fatalf("脱武器后外观=%v", appearance)
	}
	if pl.cosmetic.weaponModeSet {
		t.Fatal("卡武器撤掉后 memo 应复位")
	}
	// 穿回真武器：表与预留段恢复，卡武器外观回来。
	view, slot, found := s.fashionBagIndexOf(pl, "sword_b0001")
	if !found {
		t.Fatal("脱下的剑应在装备页")
	}
	frames = cardCapture(t, pl, func() { s.moveEquip(pl, int32(entergen.BagWireViewOf(view)), int32(slot), entergen.EquipSlotWeapon) })
	if got, del := attireRecordRows(frames, 326), cardDelRows(frames, 326); got != 2 || len(del) != 1 || del[0] != 0 {
		t.Fatalf("穿回武器后 CardSkillRec：加 %d 删 %v", got, del)
	}
	if ops := cardReservedViewOps(frames); len(ops) != 3 || ops[0] != [2]uint16{0x19, 785} || ops[1] != [2]uint16{0x18, 785} || ops[2] != [2]uint16{0x18, 786} {
		t.Fatalf("穿回武器后 View40 预留段=%v", ops)
	}
	appearance = cardAppearanceFrames(t, frames)
	if len(appearance) != 1 || appearance[0]["Weapon"] != cardTestSword || appearance[0]["WeaponMode"] != "sword1_1" || appearance[0]["ActionSet"] != "2h" {
		t.Fatalf("穿回武器后外观=%v", appearance)
	}
	// 与卡无关的穿脱（脱衣）：技能表没变，CardSkillRec / 预留段零帧。
	frames = cardCapture(t, pl, func() { s.moveUnequip(pl, entergen.EquipSlotCloth, wire, 0) })
	if got, del := attireRecordRows(frames, 326), cardDelRows(frames, 326); got != 0 || len(del) != 0 || len(cardReservedViewOps(frames)) != 0 {
		t.Fatalf("脱衣不应动卡牌技能表：加 %d 删 %v 预留段=%v", got, del, cardReservedViewOps(frames))
	}
	// 登录 / 重入整推：武器卡在位 → 记录表之后补一次外观组（卡武器 / 卡动作集）。
	frames = cardCapture(t, pl, func() { s.pushCardRecords(pl) })
	appearance = cardAppearanceFrames(t, frames)
	if len(appearance) != 1 || appearance[0]["Weapon"] != cardTestSword || appearance[0]["WeaponMode"] != "sword1_1" || appearance[0]["ShowEquipType"] != "0" {
		t.Fatalf("登录整推应带卡武器外观：%d 组 %v", len(appearance), appearance)
	}
	if last := frames[len(frames)-1]; last[0] != 0x10 {
		t.Fatalf("外观组应在记录表之后：%x", last)
	}
	// 没有武器卡（只穿衣卡）：0x0D 已带齐，登录整推不多发外观组。
	s.handleCard(pl, cardMsg(cardInt(180), cardInt(11), cardInt(0), cardText("9")))
	if len(st.Cards.Equipped) != 1 || st.Cards.Equipped[0] != 9 {
		t.Fatalf("保存形象=%v", st.Cards.Equipped)
	}
	frames = cardCapture(t, pl, func() { s.pushCardRecords(pl) })
	if appearance = cardAppearanceFrames(t, frames); len(appearance) != 0 {
		t.Fatalf("没有武器卡不应补推外观组：%v", appearance)
	}
}

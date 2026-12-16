package equipdata

// equipdata_test.go 装备模板目录：分类字段、属性三通道、套装与特殊效果规则、
// EquipmentBuffs。夹具覆盖每一环；真实数据锚点出自客户端 share 树 2026-11-30 审计
//（tmp/attraudit/m4_audit.py / m4_weapon2.py）。

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestLoadFixture(t *testing.T) {
	c, err := Load(writeTree(t, map[string]string{
		"share/item/equipment.ini": "" +
			"[cloth_b0001]\nEquipType=Cloth\nItemType=141\nPhyDef=6\nNeedSex=0\nHardiness=100\nMaxHardiness=100\nEquipDrop=1\nIsMarketItem=1\n" +
			"[weapon_x]\nEquipType=Weapon\nItemType=129\nColorLevel=6\nLevel=51\nNeedSex=2\nMinMeleeDamage=15\nMaxMeleeDamage=25\nArtPack=55521\nValidTime=7\n" +
			"@PropModifyPackRec=13047\n@PropModifyPackRec=13047\n@PropModifyPackRec=14884 , 14885\n@SkillModifyPackRec=4666\n" +
			"EffectPackID=1041\nTaozhuangID=10001\nEquipConditionID=121212\n" +
			"[cloth_b0001]\nEquipType=Dup\nPhyDef=999\n" + // 重名节：只认首见
			"[odd]\nPhyDef=abc\nMinShotDamage=3\nMaxShotDamage=9\nEffectPackID=-1\n" +
			"[ring_x]\nEquipType=Fingerring\nItemType=162\nColorLevel=6\nLevel=51\nTaozhuangID=10001\n",
		"share/rule/taozhuang.ini":                 "[10001]\nr=7,3,eqp_wt1_01m\nr=6,3,eqp_wt1_01n\nr=5,3,eqp_t1_01\n[bad]\nr=1,2\n",
		"share/rule/equip_special_effect_pack.ini": "[1041]\nComment=抵抗昏迷\nEquipAddBuff=eqp_ImmStun,4;eqp_hel_01,3\n[1]\nPrizePackID=1\n[20001]\nEquipAddBuff=\n",
		"share/item/itemartstatic.ini":             "[55521]\nMaleModel=axe_x\nFemaleModel=axe_x\nActionSet=29h\nPhoto=icon\\equip\\axe_x.png\n[1401]\nMaleModel=obj\\b_cloth001\nFemaleModel=obj\\g_cloth001\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id    string
		item  Item
		found bool
	}{
		{"cloth_b0001", Item{ConfigID: "cloth_b0001", EquipType: "Cloth", ItemType: 141, Hardiness: 100, MaxHardiness: 100,
			Direct: []Prop{{"PhyDef", 6}}, EquipDrop: true, IsMarketItem: true}, true},
		{"weapon_x", Item{ConfigID: "weapon_x", EquipType: "Weapon", ItemType: 129, ColorLevel: 6, Level: 51, NeedSex: 2,
			Direct:     []Prop{{"MinMeleeDamage", 15}, {"MaxMeleeDamage", 25}},
			Packs:      []string{"13047", "13047", "14884", "14885"}, // 重复引用重复出现
			SkillPacks: []string{"4666"}, EffectPackID: "1041", TaozhuangID: "10001", EquipConditionID: "121212",
			ArtPack: 55521, ValidTime: "7"}, true},
		{"odd", Item{ConfigID: "odd", Direct: []Prop{{"MinShotDamage", 3}, {"MaxShotDamage", 9}}, EffectPackID: "-1"}, true}, // 解析不了的值丢
		{"nope", Item{}, false},
	} {
		got, ok := c.Item(tc.id)
		if ok != tc.found || !reflect.DeepEqual(got, tc.item) {
			t.Errorf("Item(%s) = %+v,%t, want %+v,%t", tc.id, got, ok, tc.item, tc.found)
		}
	}
	want := Stats{Items: 4, WithDirect: 3, WithPacks: 1, PackRefs: 4, WithSkills: 1, WithEffect: 1, WithSet: 2, Sets: 1, EffectPacks: 2,
		WithArtPack: 1, Looks: 2} // [bad] 与只有 PrizePackID 的节不成规则
	if !reflect.DeepEqual(c.Stats, want) {
		t.Errorf("Stats = %+v, want %+v", c.Stats, want)
	}
	var nilCat *Catalog
	if _, ok := nilCat.Item("cloth_b0001"); ok {
		t.Error("nil 目录 Item 应 ok=false")
	}
	if _, err := Load(t.TempDir()); err == nil {
		t.Error("没有 equipment.ini 应返回错误")
	}
	// 外观：按性别取模型，缺的性别回落另一个。
	look, ok := c.LookOf("weapon_x", 1)
	if !ok || look != (Look{ArtPack: 55521, MaleModel: "axe_x", FemaleModel: "axe_x", ActionSet: "29h", Photo: `icon\equip\axe_x.png`}) {
		t.Errorf("weapon_x 的外观 = %+v,%t", look, ok)
	}
	if look, ok := c.Look(1401); !ok || look.Model(2) != `obj\g_cloth001` || look.Model(1) != `obj\b_cloth001` {
		t.Errorf("1401 = %+v,%t 男 %q 女 %q", look, ok, look.Model(1), look.Model(2))
	}
	if (Look{MaleModel: "m"}).Model(2) != "m" {
		t.Error("女号模型缺席时回落男号模型")
	}
	if _, ok := c.LookOf("cloth_b0001", 1); ok {
		t.Error("没有外观包的件 LookOf 应 ok=false")
	}
}

// TestLoadDegrades 规则表缺席：套装 / 特效 / 外观为空表，记入 MissingFiles。
func TestLoadDegrades(t *testing.T) {
	c, err := Load(writeTree(t, map[string]string{"share/item/equipment.ini": "[a]\nEquipType=Weapon\nTaozhuangID=10001\nEffectPackID=1041\n"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.sets) != 0 || len(c.effects) != 0 || len(c.looks) != 0 ||
		!reflect.DeepEqual(c.Stats.MissingFiles, []string{"taozhuang.ini", "equip_special_effect_pack.ini", "itemartstatic.ini"}) {
		t.Errorf("规则表缺席应降级: sets=%d effects=%d missing=%v", len(c.sets), len(c.effects), c.Stats.MissingFiles)
	}
	if buffs := c.EquipmentBuffs([]Worn{{"a"}}); len(buffs) != 0 {
		t.Errorf("没有规则表时不该有 buff: %v", buffs)
	}
}

// TestClassification 分类字段：等级（品级）、品质、装备类型、武器类型、特殊类型标记
// （裁决 Q-E4）。
func TestClassification(t *testing.T) {
	for _, tc := range []struct{ level, grade int }{
		{0, 0}, {1, 0}, {4, 0}, {7, 0}, {11, 1}, {31, 3}, {51, 5}, {71, 7}, {131, 13},
	} {
		if got := (Item{Level: tc.level}).Grade(); got != tc.grade {
			t.Errorf("Level %d 的品级 = %d, want %d", tc.level, got, tc.grade)
		}
	}
	for color, want := range map[int]string{1: "木", 2: "铜", 3: "铁", 4: "银", 5: "金", 6: "玉", 0: "", 7: ""} {
		if got := QualityName(color); got != want {
			t.Errorf("QualityName(%d) = %q, want %q", color, got, want)
		}
	}
	if EquipTypeName("Cloth") != "衣服" || EquipTypeName("Whatever") != "Whatever" {
		t.Error("装备类型名：收录的给中文，没收录的给英文键")
	}
	weapon := Item{EquipType: "Weapon", ItemType: 124}
	kind, ok := weapon.WeaponKind()
	if !ok || kind != (WeaponKind{124, "笔", true}) || !weapon.IsWeapon() {
		t.Errorf("笔：WeaponKind = %+v,%t, want {124 笔 special},true", kind, ok)
	}
	if kind, ok := (Item{EquipType: "Weapon", ItemType: 101}).WeaponKind(); !ok || kind.Special || kind.Name != "刀" {
		t.Errorf("刀：WeaponKind = %+v,%t", kind, ok)
	}
	if _, ok := (Item{EquipType: "Cloth", ItemType: 101}).WeaponKind(); ok {
		t.Error("衣服没有武器类型")
	}
}

// TestEquipmentBuffs 特殊效果包各自生效；套装按「品级不低于该档」凑件数、表序取第一档
// （2026-12-17 裁决：混穿也凑、高品级件落到低一档）；排序去重（只算该挂什么，挂载在宿主）。
func TestEquipmentBuffs(t *testing.T) {
	c, err := Load(writeTree(t, map[string]string{
		"share/item/equipment.ini": "" +
			"[w5]\nEquipType=Weapon\nItemType=129\nLevel=51\nTaozhuangID=10001\nEffectPackID=1041\n" +
			"[r5]\nEquipType=Fingerring\nItemType=162\nLevel=51\nTaozhuangID=10001\n" +
			"[n5]\nEquipType=Necklace\nItemType=161\nLevel=51\nTaozhuangID=10001\nEffectPackID=1041\n" +
			"[r6]\nEquipType=Fingerring\nItemType=162\nLevel=61\nTaozhuangID=10001\n" +
			"[w7]\nEquipType=Weapon\nItemType=129\nLevel=71\nTaozhuangID=10001\n" +
			"[r7]\nEquipType=Fingerring\nItemType=162\nLevel=71\nTaozhuangID=10001\n" +
			"[n7]\nEquipType=Necklace\nItemType=161\nLevel=71\nTaozhuangID=10001\n" +
			"[cloth]\nEquipType=Cloth\nItemType=141\n",
		"share/rule/taozhuang.ini":                 "[10001]\nr=7,3,eqp_wt1_01m\nr=6,3,eqp_wt1_01n\nr=5,3,eqp_t1_01\n",
		"share/rule/equip_special_effect_pack.ini": "[1041]\nEquipAddBuff=eqp_ImmStun,4;eqp_hel_01,3\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		worn []Worn
		want []BuffRef
	}{
		{"一件：只有它自己的特效", []Worn{{"w5"}}, []BuffRef{{"eqp_ImmStun", 4}, {"eqp_hel_01", 3}}},
		{"两件 5 品：套装还没凑够", []Worn{{"w5"}, {"r5"}}, []BuffRef{{"eqp_ImmStun", 4}, {"eqp_hel_01", 3}}},
		{"三件 5 品：凑齐 → 套装 buff；重复的特效去重", []Worn{{"w5"}, {"r5"}, {"n5"}},
			[]BuffRef{{"eqp_ImmStun", 4}, {"eqp_hel_01", 3}, {"eqp_t1_01", 0}}}, // 按 ConfigID 排序
		{"5 品两件＋6 品一件：不低于 5 品的够 3 件 → 5 品档", []Worn{{"w5"}, {"r5"}, {"r6"}},
			[]BuffRef{{"eqp_ImmStun", 4}, {"eqp_hel_01", 3}, {"eqp_t1_01", 0}}},
		{"7 品武器＋两枚 6 品戒指：不低于 6 品的够 3 件 → 6 品档", []Worn{{"w7"}, {"r6"}, {"r6"}},
			[]BuffRef{{"eqp_wt1_01n", 0}}},
		{"三件 7 品：自上而下取第一档（下面两档也够数，不叠）", []Worn{{"w7"}, {"r7"}, {"n7"}},
			[]BuffRef{{"eqp_wt1_01m", 0}}},
		{"7 品一件＋5 品两件：只够 5 品档", []Worn{{"w7"}, {"r5"}, {"n5"}},
			[]BuffRef{{"eqp_ImmStun", 4}, {"eqp_hel_01", 3}, {"eqp_t1_01", 0}}},
		{"目录里没有的件与无关的件不计", []Worn{{"nope"}, {"cloth"}}, nil},
		{"空", nil, nil},
	} {
		if got := c.EquipmentBuffs(tc.worn); !reflect.DeepEqual(got, tc.want) && !(len(got) == 0 && len(tc.want) == 0) {
			t.Errorf("%s：EquipmentBuffs = %v, want %v", tc.name, got, tc.want)
		}
	}
	if rule, ok := c.SetRule("10001"); !ok || len(rule.Bonuses) != 3 || rule.Bonuses[0] != (SetBonus{7, 3, "eqp_wt1_01m"}) {
		t.Errorf("SetRule(10001) = %+v,%t", rule, ok)
	}
	if _, ok := c.SetRule("999"); ok {
		t.Error("没有的套装应 ok=false")
	}
	if pack, ok := c.EffectPack("-1"); ok || pack.ID != "" {
		t.Error("-1 是「没有效果包」")
	}
}

// TestRealData 客户端 share 树上的锚点。
func TestRealData(t *testing.T) {
	root := strings.TrimSpace(os.Getenv("NINEYIN_DATA_ROOT"))
	if root == "" {
		root = filepath.Join("..", "..", "testdata")
	}
	if _, err := res.Stat(filepath.Join(root, "share", "item", "equipment.ini")); err != nil {
		t.Skipf("数据根没有 share/item/equipment.ini（%v）；设 NINEYIN_DATA_ROOT 指向带 share 的数据根", err)
	}
	start := time.Now()
	c, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("装载 %s（%d 件）耗时 %v；Stats = %+v", root, c.Stats.Items, time.Since(start), c.Stats)
	// 28,880 节里有 200 个重名节（官方只认首见）→ 28,680 件；直列＝外防 4,704＋近战武器 5,921＋远程 637。
	if c.Stats.Items != 28680 || c.Stats.WithPacks != 5344 || c.Stats.PackRefs != 14224 || c.Stats.WithDirect != 11262 ||
		c.Stats.WithSkills != 871 || c.Stats.WithEffect != 8996 || c.Stats.WithSet != 1508 ||
		c.Stats.Sets != 56 || c.Stats.EffectPacks != 518 || c.Stats.WithArtPack != 27513 || c.Stats.Looks != 6481 || len(c.Stats.MissingFiles) != 0 {
		t.Errorf("Stats = %+v", c.Stats)
	}
	for _, tc := range []struct {
		id   string
		item Item
	}{
		{"cloth_b0001", Item{ConfigID: "cloth_b0001", EquipType: "Cloth", ItemType: 141, ColorLevel: 1, NeedSex: 0, ArtPack: 1401, Direct: []Prop{{"PhyDef", 6}}, IsMarketItem: true}},
		{"pants_g0001", Item{ConfigID: "pants_g0001", EquipType: "Pants", ItemType: 142, ColorLevel: 1, NeedSex: 1, ArtPack: 1601, Direct: []Prop{{"PhyDef", 6}}, IsMarketItem: true}}, // 1＝女
		{"axe_leader_xt_master_60501", Item{ConfigID: "axe_leader_xt_master_60501", EquipType: "Weapon", ItemType: 129,
			ColorLevel: 6, Level: 51, NeedSex: 2, EffectPackID: "1041", TaozhuangID: "10001", EquipConditionID: "121212", ArtPack: 55521, ValidTime: "31",
			Direct: []Prop{{"MaxMeleeDamage", 42}, {"MinMeleeDamage", 25}},
			Packs:  []string{"13060", "13060", "13060", "13060", "13060", "13060", "14884", "14885", "14886", "14887"}}},
	} {
		got, ok := c.Item(tc.id)
		want := tc.item
		want.Hardiness, want.MaxHardiness = got.Hardiness, got.MaxHardiness // 耐久列不在这里锚
		if !ok || !reflect.DeepEqual(got, want) {
			t.Errorf("Item(%s) = %+v,%t, want %+v", tc.id, got, ok, want)
		}
	}
	// 外观（ArtPack → itemartstatic）：布衣与按 ConfigID 推出的模型一致；帽子、武器有真实模型与动作集。
	for _, tc := range []struct {
		config string
		sex    int
		model  string
		action string
	}{
		{"cloth_b0001", 1, `obj\char\b_jianghu001\b_cloth001`, ""},
		{"cloth_g0001", 2, `obj\char\g_jianghu001\g_cloth001`, ""},
		{"pants_b0001", 1, `obj\char\b_jianghu001\b_pants001`, ""},
		{"helmet_60501", 1, `obj\char\b_FBjianghu020\b_FBhelmet020`, ""},
		{"blade_10101", 1, "blade_00013", "1h"},
		{"axe_leader_xt_master_60501", 1, "axe_leader_xt_002", "29h"},
	} {
		if look, ok := c.LookOf(tc.config, tc.sex); !ok || look.Model(tc.sex) != tc.model || look.ActionSet != tc.action {
			t.Errorf("LookOf(%s, %d) = %+v,%t, want 模型 %q 动作集 %q", tc.config, tc.sex, look, ok, tc.model, tc.action)
		}
	}
	// 分类（裁决 Q-E3 / Q-E4）：5 品玉斧、5 品木刀、新手档。
	axe, _ := c.Item("axe_leader_xt_master_60501")
	if axe.Grade() != 5 || QualityName(axe.ColorLevel) != "玉" || EquipTypeName(axe.EquipType) != "武器" {
		t.Errorf("axe 60501：品级 %d 品质 %q 类型 %q, want 5 玉 武器", axe.Grade(), QualityName(axe.ColorLevel), EquipTypeName(axe.EquipType))
	}
	if kind, ok := axe.WeaponKind(); !ok || kind.Name != "斧" || kind.Special {
		t.Errorf("axe 的武器类型 = %+v,%t", kind, ok)
	}
	if blade, _ := c.Item("blade_10501"); blade.Grade() != 5 || blade.ColorLevel != 1 || QualityName(blade.ColorLevel) != "木" {
		t.Errorf("blade_10501：品级 %d 品质 %d, want 5 / 1（木）", blade.Grade(), blade.ColorLevel)
	}
	if blade, _ := c.Item("blade_10101"); blade.Grade() != 0 {
		t.Errorf("新手档 Level 1 的品级 = %d, want 0", blade.Grade())
	}
	// 套装与特效的真实规则。
	if rule, ok := c.SetRule("10001"); !ok || len(rule.Bonuses) != 3 || rule.Bonuses[2] != (SetBonus{5, 3, "eqp_t1_01"}) {
		t.Errorf("SetRule(10001) = %+v,%t", rule, ok)
	}
	if pack, ok := c.EffectPack("10091"); !ok || !reflect.DeepEqual(pack.Buffs, []BuffRef{{"eqp_ImmStun", 3}}) {
		t.Errorf("EffectPack(10091) = %+v,%t", pack, ok)
	}
	// 六伤一套的 5 品三件（斧、戒指、刀）：凑 3 件挂 eqp_t1_01；各件的特效照挂。
	for _, id := range []string{"axe_leader_xt_master_60501", "ring_60501", "blade_60501"} {
		if item, ok := c.Item(id); !ok || item.Grade() != 5 || item.TaozhuangID != "10001" {
			t.Fatalf("%s 不是 5 品的 10001 套装件: %+v,%t", id, item, ok)
		}
	}
	buffs := c.EquipmentBuffs([]Worn{{"axe_leader_xt_master_60501"}, {"ring_60501"}, {"blade_60501"}})
	found := false
	for _, ref := range buffs {
		if ref == (BuffRef{"eqp_t1_01", 0}) {
			found = true
		}
	}
	if !found {
		t.Errorf("5 品三件应挂套装 buff eqp_t1_01: %v", buffs)
	}
}

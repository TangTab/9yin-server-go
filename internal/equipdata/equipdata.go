// Package equipdata 装备属性的 share 直读目录（设计书 §4.4、装备系统模型设计书 §二）：
// 模板的分类字段、直列属性、属性包引用、招式加成包，以及套装与特殊效果两张规则表。
//
// 数据链（客户端 share 树）：
//
//	item/equipment.ini（28,880 节，200 个重名节只认首见 → 28,680 件）
//	  分类      EquipType（装备类型）、ItemType（武器的种类：101 刀、102 剑……124 笔）、
//	            ColorLevel（品质 1–6＝木铜铁银金玉）、Level（等级档＝品级×10＋1；1/4/7 新手档）、
//	            NeedSex（0 男 / 1 女 / 2 不限）、EquipConditionID（穿戴条件）
//	  属性      直列 PhyDef、Min/MaxMeleeDamage、Min/MaxShotDamage；
//	            @PropModifyPackRec（重复引用重复出现；同一包引用 N 次＝叠加）
//	  招式加成  @SkillModifyPackRec → modifypack/skillpack.ini（技能, 参数, 值, mode）
//	  特殊效果  EffectPackID → rule/equip_special_effect_pack.ini（EquipAddBuff=buff,等级;…）
//	  套装      TaozhuangID → rule/taozhuang.ini（r=<品级>,<件数>,<buff>）
//
// 包 ID 指 modifypack 的 Prop 包（share/modifypack/proppack.ini），行由属性容器归集
// （attrspace）。套装与特殊效果都是「满足条件 → 挂 buff」，buff 的属性包走 buffdata。
// XML 产物（itemdata）没有属性列——目录缺席时的回落是调用方自己的口径
// （entergen.EquipPhyDef 的「布衣族每件 +6」）。
package equipdata

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
)

// Prop 一条直列属性（源表序）。
type Prop struct {
	Name  string
	Value float64
}

// Item 一件装备模板。
type Item struct {
	ConfigID  string
	EquipType string // 装备类型：Weapon / Cloth / Pants / Shoes / Hat / Necklace / Treasure…
	ItemType  int    // 物品种类；武器上是武器类型（101 刀、102 剑……）
	// ColorLevel 品质 1–6＝木、铜、铁、银、金、玉（0＝缺省）。
	ColorLevel int
	// Level 等级档：品级 ×10 ＋ 1（3 品 31、7 品 71）；1 / 4 / 7 是新手档；0＝缺省。
	Level int
	// NeedSex 0 男 / 1 女 / 2 不限。
	NeedSex int
	// Hardiness / MaxHardiness 耐久。
	Hardiness    int
	MaxHardiness int
	// IsCanBuild 能不能开光（equipment.ini IsCanBuild=1）。官服物品行的 IsCanBuild 是实例位：
	// 模板可开、且这一件还没开满 / 没被概率掐断才带（build.go）。
	IsCanBuild bool
	// MaxBuildCount 开光次数上限（按品质：木 / 铜 2、铁 / 银 4、金 / 玉 6）。
	MaxBuildCount int
	// RandomRulePack 模板写死的开光链头（rule/equip_prop_rule.ini 的节号；全树只有 26 件——
	// 新手练习装与战场装）。其余可开光的件没有这一列，链头按 build.go 的推定口径选。
	RandomRulePack int
	// ArtPack 外观包（item/itemartstatic.ini 的节）——模型 / 动作集 / 图标；0＝缺省。
	ArtPack int
	// HatArtPack / PlantsArtPack / ShoesArtPack 整套服装（EquipType=Suit / FashionCoat）
	// 各部位的外观包节：ArtPack 是 Cloth 主模型，这三列说明这件服装怎么处理对应部位（客户端
	// 试穿 form_new_rp_arm try_put_on 同判，SuitHidden）：>0＝服装自带的外观包；0（含没写
	// 这一列）且 ItemType 不是 180＝保留身上原来的装备件；-1、或整套（ItemType 180）的 0＝
	// 不渲染。键名是 Plants 不是 Pants（照表）。
	HatArtPack    int
	PlantsArtPack int
	ShoesArtPack  int
	// Direct 直列属性（源表序）：PhyDef、Min/MaxMeleeDamage、Min/MaxShotDamage。
	Direct []Prop
	// Packs @PropModifyPackRec（源表序；重复引用重复出现）。
	Packs []string
	// SkillPacks @SkillModifyPackRec：招式加成包（modifypack/skillpack.ini）。
	SkillPacks []string
	// EffectPackID 特殊效果包（rule/equip_special_effect_pack.ini）。
	EffectPackID string
	// TaozhuangID 套装（rule/taozhuang.ini）。
	TaozhuangID string
	// EquipConditionID 穿戴条件（rule/condition.ini）。
	EquipConditionID string
	// TersureType 宝物类型（equipment.ini TersureType，兼容旧拼写 ReasureType；
	// 火浣台宝物=4；非宝物 0）——宝物行视图属性 TersureType 的数据源。
	TersureType int
	// NeedRandom 随机属性口径：宝物 2、翡翠娃娃 3（按模板掷基础属性）、任务娃娃 4
	//（newtreasuretask.ini 逐件写死）；0＝不掷。TemplateRandomID 随机模板号
	//（宝物 → rule/randomequiprule/template.ini；娃娃 → newtersure/newtemplate.ini）。
	NeedRandom       int
	TemplateRandomID int
	// ValidTime 限时装备标识（非空＝限时件）。
	ValidTime string
	// EquipDrop 装备掉落池标记（equipment.ini EquipDrop=1）。
	EquipDrop bool
	// IsMarketItem 常规可流通/商城标记（equipment.ini IsMarketItem=1）。
	IsMarketItem bool
}

// Grade 等级（品级）：Level ≥ 11 时 (Level−1)/10；新手档（1 / 4 / 7）与缺省为 0。
func (item Item) Grade() int {
	if item.Level < 11 {
		return 0
	}
	return (item.Level - 1) / 10
}

// qualityNames 品质 1–6。
var qualityNames = []string{"", "木", "铜", "铁", "银", "金", "玉"}

// QualityName 品质名（1 木 … 6 玉；其余空串）。
func QualityName(colorLevel int) string {
	if colorLevel < 1 || colorLevel >= len(qualityNames) {
		return ""
	}
	return qualityNames[colorLevel]
}

// equipTypeNames 装备类型的中文名（没收录的给英文键）。
var equipTypeNames = map[string]string{
	"Weapon": "武器", "ShotWeapon": "暗器", "Cloth": "衣服", "Pants": "裤子", "Shoes": "鞋子", "Hat": "帽子",
	"Wrist": "护腕", "Leg": "护腿", "Necklace": "项链", "Earring": "耳环", "Fingerring": "戒指", "Mask": "面具",
	"Suit": "身份装", "NewSuit": "身份装", "FashionCoat": "时装衣", "FashionHat": "时装帽", "FashionShoes": "时装鞋",
	"NewFashionCoat": "时装衣", "Treasure": "宝物", "NewTreasure": "宝物",
	"InnerWeapon": "内功武器", "InnerCloth": "内功衣", "InnerPants": "内功裤", "InnerShoes": "内功鞋", "InnerHat": "内功帽",
	"InnerNecklace": "内功项链", "InnerMantle": "内功披风", "InnerFingerring": "内功戒指",
	"FacultyBook": "修为书", "FacultyPaint": "画卷", "TaoShaZhaoShiBook": "淘沙招式书", "TaoShaNeiGongBook": "淘沙内功书",
}

// EquipTypeName 装备类型的中文名（没收录的给英文键）。
func EquipTypeName(equipType string) string {
	if name, ok := equipTypeNames[equipType]; ok {
		return name
	}
	return equipType
}

// IsWeapon 是否武器（近战 / 暗器 / 内功武器）。
func (item Item) IsWeapon() bool {
	switch item.EquipType {
	case "Weapon", "ShotWeapon", "InnerWeapon":
		return true
	}
	return false
}

// WeaponKind 武器类型。
type WeaponKind struct {
	ItemType int
	// Name 种类名（按 ConfigID 前缀归纳，中文名待核）。
	Name string
	// Special 特殊类型标记（笔、扇、琴）。
	Special bool
}

// weaponKinds ItemType → 武器类型（按名字前缀归纳）。
var weaponKinds = map[int]WeaponKind{
	101: {101, "刀", false}, 102: {102, "剑", false}, 103: {103, "枪", false}, 104: {104, "双刀", false},
	105: {105, "双剑", false}, 106: {106, "双刺", false}, 107: {107, "长兵", false}, 108: {108, "钝器", false},
	110: {110, "暗器", false}, 111: {111, "暗器", false}, 112: {112, "暗器", false}, 113: {113, "暗器", false},
	114: {114, "暗器", false}, 115: {115, "暗器", false}, 116: {116, "暗器", false}, 117: {117, "暗器", false},
	118: {118, "软兵", false}, 119: {119, "暗器", false}, 120: {120, "拳套", false}, 122: {122, "大刀", false},
	123: {123, "爪刀", false}, 124: {124, "笔", true}, 125: {125, "扇", true}, 126: {126, "琴", true},
	127: {127, "弓", false}, 129: {129, "斧", false},
}

// WeaponKindOf 物品种类对应的武器类型（不是武器种类 ok=false）。
func WeaponKindOf(itemType int) (WeaponKind, bool) {
	kind, ok := weaponKinds[itemType]
	return kind, ok
}

// WeaponKind 这件武器的类型（不是武器 ok=false）。
func (item Item) WeaponKind() (WeaponKind, bool) {
	if !item.IsWeapon() {
		return WeaponKind{}, false
	}
	return WeaponKindOf(item.ItemType)
}

// BuffRef 一个要挂的 buff。
type BuffRef struct {
	ConfigID string
	Level    int
}

// SetBonus 套装的一档：该品级凑满 Count 件挂 Buff。
type SetBonus struct {
	Grade int
	Count int
	Buff  string
}

// SetRule 一套套装。
type SetRule struct {
	ID      string
	Bonuses []SetBonus
}

// EffectPack 一个特殊效果包。
type EffectPack struct {
	ID    string
	Buffs []BuffRef
}

// Look 一套外观（item/itemartstatic.ini 的一行）。
type Look struct {
	ArtPack     int
	MaleModel   string // 男号模型（衣服 / 帽是 obj 路径；武器是模型名）
	FemaleModel string // 女号模型
	ActionSet   string // 动作集（武器的 1h / 29h…；衣服类多为空）
	Photo       string // 图标
}

// Model 某性别的外观模型（sex：存档口径 1 男 / 2 女）；该性别没有时回落另一个。
func (l Look) Model(sex int) string {
	if sex == 2 && l.FemaleModel != "" {
		return l.FemaleModel
	}
	if sex != 2 && l.MaleModel != "" {
		return l.MaleModel
	}
	return l.MaleModel + l.FemaleModel
}

// Catalog 一次装载得到的装备目录。
type Catalog struct {
	// Source 数据根。
	Source string
	// Stats 装载统计。
	Stats Stats

	items   map[string]Item
	sets    map[string]SetRule
	effects map[string]EffectPack
	looks   map[int]Look
	// current / duplicate 解析状态：当前的节名、它是否重名节。
	current   string
	duplicate bool

	// build 开光规则表的惰性装载状态（Build；第一次用到才读那三张表）。
	buildMu     sync.Mutex
	buildLoaded bool
	build       *BuildTables
}

// Stats 装载统计。
type Stats struct {
	Items        int      // 节数（首见）
	WithDirect   int      // 带直列属性的件数
	WithPacks    int      // 带属性包引用的件数
	PackRefs     int      // 属性包引用次数（重复引用重复计）
	WithSkills   int      // 带招式加成包的件数
	WithEffect   int      // 带特殊效果包的件数
	WithSet      int      // 属于某套套装的件数
	Sets         int      // 套装规则数
	EffectPacks  int      // 特殊效果包数
	WithArtPack  int      // 带外观包的件数
	Looks        int      // 外观行数（itemartstatic.ini）
	MissingFiles []string // 缺席的规则表（降级为空表）
}

// directNames 收作直列属性的列。
var directNames = map[string]bool{
	"PhyDef": true, "MinMeleeDamage": true, "MaxMeleeDamage": true,
	"MinShotDamage": true, "MaxShotDamage": true,
}

// Load 从数据根装载 share/item/equipment.ini 与两张规则表（rule/taozhuang.ini、
// rule/equip_special_effect_pack.ini）。equipment.ini 缺席返回错误；规则表缺席降级。
func Load(root string) (*Catalog, error) {
	c := &Catalog{Source: root, items: map[string]Item{}, sets: map[string]SetRule{}, effects: map[string]EffectPack{},
		looks: map[int]Look{}}
	if err := c.load(filepath.Join(root, "share", "item", "equipment.ini"), c.onEquipment, true); err != nil {
		return nil, err
	}
	if err := c.load(filepath.Join(root, "share", "rule", "taozhuang.ini"), c.onSet, false); err != nil {
		return nil, err
	}
	if err := c.load(filepath.Join(root, "share", "rule", "equip_special_effect_pack.ini"), c.onEffect, false); err != nil {
		return nil, err
	}
	if err := c.load(filepath.Join(root, "share", "item", "itemartstatic.ini"), c.onLook, false); err != nil {
		return nil, err
	}
	c.Stats.Items, c.Stats.Sets, c.Stats.EffectPacks, c.Stats.Looks = len(c.items), len(c.sets), len(c.effects), len(c.looks)
	for _, item := range c.items {
		if len(item.Direct) > 0 {
			c.Stats.WithDirect++
		}
		if len(item.Packs) > 0 {
			c.Stats.WithPacks++
			c.Stats.PackRefs += len(item.Packs)
		}
		if len(item.SkillPacks) > 0 {
			c.Stats.WithSkills++
		}
		if item.EffectPackID != "" && item.EffectPackID != "-1" {
			c.Stats.WithEffect++
		}
		if item.TaozhuangID != "" {
			c.Stats.WithSet++
		}
		if item.ArtPack != 0 {
			c.Stats.WithArtPack++
		}
	}
	return c, nil
}

// load 读一张表并逐条目回调；required=false 时缺席只记入 MissingFiles。
func (c *Catalog) load(path string, cb func(section, key, value string), required bool) error {
	data, err := sharedata.ReadTextFile(path)
	if err != nil {
		if !required {
			c.Stats.MissingFiles = append(c.Stats.MissingFiles, filepath.Base(path))
			return nil
		}
		return fmt.Errorf("equipdata: 数据根缺 %s: %w", filepath.ToSlash(filepath.Base(path)), err)
	}
	return fskit.ParseItems(data, func(section, key, value string) error {
		cb(section, key, value)
		return nil
	})
}

func atoi(s string) int {
	v, _ := strconv.Atoi(strings.TrimSpace(s))
	return v
}

// onEquipment equipment.ini 的条目：重名节按官方口径只认首见。
func (c *Catalog) onEquipment(section, key, value string) {
	if c.current != section {
		c.current = section
		_, c.duplicate = c.items[section]
		if !c.duplicate {
			c.items[section] = Item{ConfigID: section}
		}
	}
	if c.duplicate {
		return
	}
	item := c.items[section]
	value = strings.TrimSpace(value)
	switch key {
	case "EquipType":
		item.EquipType = value
	case "ItemType":
		item.ItemType = atoi(value)
	case "ColorLevel":
		item.ColorLevel = atoi(value)
	case "Level":
		item.Level = atoi(value)
	case "NeedSex":
		item.NeedSex = atoi(value)
	case "Hardiness":
		item.Hardiness = atoi(value)
	case "MaxHardiness":
		item.MaxHardiness = atoi(value)
	case "IsCanBuild":
		item.IsCanBuild = value == "1"
	case "MaxBuildCount":
		item.MaxBuildCount = atoi(value)
	case "RandomRulePack":
		item.RandomRulePack = atoi(value)
	case "ArtPack":
		item.ArtPack = atoi(value)
	case "HatArtPack":
		item.HatArtPack = atoi(value)
	case "PlantsArtPack":
		item.PlantsArtPack = atoi(value)
	case "ShoesArtPack":
		item.ShoesArtPack = atoi(value)
	case "@PropModifyPackRec":
		item.Packs = append(item.Packs, splitIDs(value)...)
	case "@SkillModifyPackRec":
		item.SkillPacks = append(item.SkillPacks, splitIDs(value)...)
	case "EffectPackID":
		item.EffectPackID = value
	case "TaozhuangID":
		item.TaozhuangID = value
	case "EquipConditionID":
		item.EquipConditionID = value
	case "TersureType", "ReasureType":
		item.TersureType = atoi(value)
	case "NeedRandom":
		item.NeedRandom = atoi(value)
	case "TemplateRandomID":
		item.TemplateRandomID = atoi(value)
	case "ValidTime":
		item.ValidTime = value
	case "EquipDrop":
		item.EquipDrop = value == "1"
	case "IsMarketItem":
		item.IsMarketItem = value == "1"
	default:
		if directNames[key] {
			if v, err := strconv.ParseFloat(value, 64); err == nil {
				item.Direct = append(item.Direct, Prop{Name: key, Value: v})
			}
		}
	}
	c.items[section] = item
}

// onSet rule/taozhuang.ini：r=<品级>,<件数>,<buff>（读法见装备系统模型设计书 §2.1，推断）。
func (c *Catalog) onSet(section, key, value string) {
	if key != "r" {
		return
	}
	parts := strings.Split(value, ",")
	if len(parts) < 3 {
		return
	}
	rule := c.sets[section]
	rule.ID = section
	rule.Bonuses = append(rule.Bonuses, SetBonus{Grade: atoi(parts[0]), Count: atoi(parts[1]), Buff: strings.TrimSpace(parts[2])})
	c.sets[section] = rule
}

// onEffect rule/equip_special_effect_pack.ini：EquipAddBuff=buff,等级;buff,等级；空串清空。
func (c *Catalog) onEffect(section, key, value string) {
	if key != "EquipAddBuff" {
		return
	}
	pack := c.effects[section]
	pack.ID = section
	if strings.TrimSpace(value) != "" {
		for _, part := range strings.Split(value, ";") {
			fields := strings.Split(strings.TrimSpace(part), ",")
			if len(fields) < 2 || fields[0] == "" {
				continue
			}
			pack.Buffs = append(pack.Buffs, BuffRef{ConfigID: strings.TrimSpace(fields[0]), Level: atoi(fields[1])})
		}
	}
	c.effects[section] = pack
}

// onLook item/itemartstatic.ini：节名＝ArtPack；MaleModel / FemaleModel / ActionSet / Photo。
func (c *Catalog) onLook(section, key, value string) {
	id := atoi(section)
	if id == 0 && strings.TrimSpace(section) != "0" {
		return
	}
	look, seen := c.looks[id]
	if !seen {
		look = Look{ArtPack: id}
	}
	value = strings.TrimSpace(value)
	switch key {
	case "MaleModel":
		look.MaleModel = value
	case "FemaleModel":
		look.FemaleModel = value
	case "ActionSet":
		look.ActionSet = value
	case "Photo":
		look.Photo = value
	default:
		return
	}
	c.looks[id] = look
}

// Look 某个外观包（itemartstatic.ini 没有这一行 ok=false）。
func (c *Catalog) Look(artPack int) (Look, bool) {
	if c == nil {
		return Look{}, false
	}
	look, ok := c.looks[artPack]
	return look, ok
}

// LookOf 某件装备的外观（按性别）；没有外观包、外观行或模型 ok=false。
func (c *Catalog) LookOf(configID string, sex int) (Look, bool) {
	item, ok := c.Item(configID)
	if !ok || item.ArtPack == 0 {
		return Look{}, false
	}
	look, ok := c.Look(item.ArtPack)
	if !ok || look.Model(sex) == "" {
		return Look{}, false
	}
	return look, true
}

// SuitParts 某件服装声明的各部位外观包：ArtPack→Cloth、HatArtPack→Hat、PlantsArtPack→Pants、
// ShoesArtPack→Shoes（没有声明的部位不在 map 里）。时装分件（FashionCoat / FashionHat /
// FashionShoes）与整套（Suit）同一套列。
func (c *Catalog) SuitParts(configID string) map[string]int {
	item, ok := c.Item(configID)
	if !ok {
		return nil
	}
	var parts map[string]int
	add := func(part string, art int) {
		if art <= 0 {
			return
		}
		if parts == nil {
			parts = map[string]int{}
		}
		parts[part] = art
	}
	add("Cloth", item.ArtPack)
	add("Hat", item.HatArtPack)
	add("Pants", item.PlantsArtPack)
	add("Shoes", item.ShoesArtPack)
	return parts
}

// SuitLooks 某件服装按性别解析出的各部位模型（只含外观包在 itemartstatic 里且有本性别模型
// 的部位）。ok=false＝目录里没有这件。
func (c *Catalog) SuitLooks(configID string, sex int) (map[string]string, bool) {
	parts := c.SuitParts(configID)
	if parts == nil {
		return nil, false
	}
	var out map[string]string
	for part, art := range parts {
		if look, ok := c.Look(art); ok && look.Model(sex) != "" {
			if out == nil {
				out = map[string]string{}
			}
			out[part] = look.Model(sex)
		}
	}
	return out, true
}

// SuitHidden 某件服装声明「不渲染」的部位（Hat / Pants / Shoes 里被它盖掉的子集；没有给
// nil），判据同客户端试穿（form_new_rp_arm try_put_on——试穿先摘掉帽 / 裤 / 鞋，再按列挂回）：
//
//	外观包列 -1：不挂回；
//	整套（ItemType 180）的 0 / 缺列：不挂回；
//	列 >0 但外观包解析不出模型：也不挂回。
//
// 非整套（ItemType 141 / 181）的 0 / 缺列是「保留身上原来的那一件」，不在这里。ok=false＝
// 目录里没有这件。
func (c *Catalog) SuitHidden(configID string, sex int) (map[string]bool, bool) {
	item, ok := c.Item(configID)
	if !ok {
		return nil, false
	}
	whole := item.ItemType == 180
	var hidden map[string]bool
	for _, part := range []struct {
		name string
		art  int
	}{
		{"Hat", item.HatArtPack},
		{"Pants", item.PlantsArtPack},
		{"Shoes", item.ShoesArtPack},
	} {
		switch {
		case part.art > 0:
			if look, known := c.Look(part.art); known && look.Model(sex) != "" {
				continue
			}
		case part.art == 0 && !whole:
			continue
		}
		if hidden == nil {
			hidden = map[string]bool{}
		}
		hidden[part.name] = true
	}
	return hidden, true
}

// splitIDs 逗号 / 分号分隔的 ID 列表（空白去掉）。
func splitIDs(value string) []string {
	var out []string
	for _, pid := range strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ';' }) {
		if pid = strings.TrimSpace(pid); pid != "" {
			out = append(out, pid)
		}
	}
	return out
}

// Item 某件装备的模板（目录里没有 ok=false；nil 目录一律 false）。
func (c *Catalog) Item(configID string) (Item, bool) {
	if c == nil {
		return Item{}, false
	}
	item, ok := c.items[configID]
	return item, ok
}

// SetRule 某套套装的规则。
func (c *Catalog) SetRule(id string) (SetRule, bool) {
	if c == nil || id == "" {
		return SetRule{}, false
	}
	rule, ok := c.sets[id]
	return rule, ok
}

// EffectPack 某个特殊效果包。
func (c *Catalog) EffectPack(id string) (EffectPack, bool) {
	if c == nil || id == "" || id == "-1" {
		return EffectPack{}, false
	}
	pack, ok := c.effects[id]
	return pack, ok
}

// Worn 一件已穿装备（算 buff 只需要模板）。
type Worn struct {
	ConfigID string
}

// EquipmentBuffs 已穿装备带来的 buff：每件的特殊效果包（各自生效）＋套装。结果按
// ConfigID / Level 排序去重；目录里没有的件不计。只算「该挂什么」，挂载在宿主
// （fssoloworld/equipbuff.go）。
//
// 套装表头注释（rule/taozhuang.ini）：「程序命中是优先级从上到上，上面满足了下面的就不
// 命中，高层套装填在上面」——每套按表序取第一档：品级**不低于该档**的件数够了就命中
// （2026-12-17 裁决；此前按同品级精确数，混穿与表里没行的高品级件凑齐也不触发）。例：
// 10004 的 5 件 5 品＋1 件 6 品 → 5 品档；8 品件凑齐 → 落到 7 品档。品级口径没有帧样本。
func (c *Catalog) EquipmentBuffs(worn []Worn) []BuffRef {
	if c == nil {
		return nil
	}
	var out []BuffRef
	sets := map[string]map[int]int{} // 套装 → 品级 → 件数
	for _, w := range worn {
		item, ok := c.Item(w.ConfigID)
		if !ok {
			continue
		}
		if pack, ok := c.EffectPack(item.EffectPackID); ok {
			out = append(out, pack.Buffs...)
		}
		if item.TaozhuangID != "" {
			byGrade := sets[item.TaozhuangID]
			if byGrade == nil {
				byGrade = map[int]int{}
				sets[item.TaozhuangID] = byGrade
			}
			byGrade[item.Grade()]++
		}
	}
	for set, byGrade := range sets {
		rule, ok := c.sets[set]
		if !ok {
			continue
		}
		for _, bonus := range rule.Bonuses {
			n := 0
			for grade, count := range byGrade {
				if grade >= bonus.Grade {
					n += count
				}
			}
			if n >= bonus.Count {
				out = append(out, BuffRef{ConfigID: bonus.Buff})
				break
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ConfigID != out[j].ConfigID {
			return out[i].ConfigID < out[j].ConfigID
		}
		return out[i].Level < out[j].Level
	})
	unique := out[:0]
	for i, ref := range out {
		if i == 0 || ref != out[i-1] {
			unique = append(unique, ref)
		}
	}
	return unique
}

// Each 遍历全部装备（次序不定）。
func (c *Catalog) Each(visit func(Item) bool) {
	if c == nil {
		return
	}
	for _, item := range c.items {
		if !visit(item) {
			return
		}
	}
}

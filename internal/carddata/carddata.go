// Package carddata 风物志卡牌目录。
//
// 数据源（运行期读真实树，不落产物）：
//   - <root>/share/rule/card.ini：节名＝卡号（数字；部署根 1238 张、卡号 1..1725 有缺口）。
//     字段 ConfigID / ItemType / Level / MainType / SubType / flag / Name /
//     MaleModelData / FemaleModelData / MainSkillID / FemaleSkillID /
//     MaleFaceBuffEffectID / FemaleFaceBuffEffectID。
//   - <root>/share/item/tool_item.ini：带 CardID 字段的节是卡牌道具（ItemType 88、script
//     CardItem，如 card_item_10001 CardID=1）——「持有即解锁」的映射。
//
// 客户端口径（form_attire_card.lua / form_card.lua 核过）：MainType 1 武器 / 2 衣着 /
// 3 坐骑 / 4 其它 / 5 装饰（SubType 1 臂饰 2 腰饰 3 背饰 4 披风 5 面具）/ 6 擂台旗 /
// 7 回血动作；ModelData 形如 "Part,model;Part,model"，部位键 Weapon / Cloth / Hat /
// Pants / Shoes / Mount / Arm / Waist / back / Cloak / Flag；面具卡没有模型，靠 buff
// （buf_fwz_{b,g}_faceNN）。
//
// 风物志的头（「头发」）单独配在 <root>/ini/ui/attire/card_head.ini：节名＝卡号，
// Male/FemaleModelData=Hat,模型（另有图标与卡牌技能 / 动作，本仓不读）。整套卡的模型串
// 里只有衣 / 裤 / 鞋，头在这张表里——真实树 183 节、161 张带 Hat 段，进目录 159 张＝158 张
// 整套卡＋武器卡 [942]（没有衣，头露不出来）；部署根 158 张（2026-12-10 实测，少的 [1744]
// 只在客户端树）。客户端风物志面板拿它出卡片上的头图标（GetCardHeadIcon），点了只在面板
// 模型上试戴，没有上行。
package carddata

import (
	"bytes"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
)

// 性别（存档口径）。
const (
	SexMale   = 1
	SexFemale = 2
)

// MainType。
const (
	MainWeapon       = 1
	MainEquip        = 2
	MainMount        = 3
	MainOther        = 4
	MainDecorate     = 5
	MainLeitaiFlag   = 6
	MainReturnAction = 7
)

// 装饰卡 SubType。
const (
	DecorArm   = 1
	DecorWaist = 2
	DecorBack  = 3
	DecorCloak = 4
	DecorFace  = 5
)

// ModelData 的部位键（数据原样；装饰键大小写不统一，照数据写）。
const (
	PartWeapon = "Weapon"
	PartCloth  = "Cloth"
	PartHat    = "Hat"
	PartPants  = "Pants"
	PartShoes  = "Shoes"
	PartMount  = "Mount"
	PartArm    = "Arm"
	PartWaist  = "Waist"
	PartBack   = "back"
	PartCloak  = "Cloak"
	PartFlag   = "Flag"
)

// Card 一张卡。
type Card struct {
	ID       int32
	ConfigID string // card.ini ConfigID（武器卡＝预览用的装备配置号）
	Name     string
	ItemType int32 // 武器卡＝兵器种类（101 单刀…，与手持武器 ItemType 对位）；衣着卡 140–142 / 180
	Level    int32
	MainType int32
	SubType  int32
	Flag     int32

	MaleModel   string
	FemaleModel string
	MaleSkill   string // 逗号分隔
	FemaleSkill string
	MaleFace    string // 面具 buff 名
	FemaleFace  string
	// MaleHead / FemaleHead 单独配置的头模型（card_head.ini）；卡在该性别下自带 Hat
	// 时不记（客户端 on_grid_head_click 同判：自带帽的衣卡不理会这张表）。
	MaleHead   string
	FemaleHead string
}

// Sex 性别归一（非女一律男）。
func Sex(sex int) int {
	if sex == SexFemale {
		return SexFemale
	}
	return SexMale
}

// Model 该性别下的 ModelData 原串。
func (c Card) Model(sex int) string {
	if Sex(sex) == SexFemale {
		return c.FemaleModel
	}
	return c.MaleModel
}

// IsFaceMask 面具卡（MainType 5 & SubType 5）。
func (c Card) IsFaceMask() bool { return c.MainType == MainDecorate && c.SubType == DecorFace }

// Catalog 一次装载得到的卡牌目录。
type Catalog struct {
	root  string
	cards map[int32]Card
	ids   []int32          // 升序
	items map[string]int32 // 卡牌道具 ConfigID → 卡号
	// itemOfCard 卡号 → 卡牌道具 ConfigID（同卡多个道具时取物品表里最靠前的那个；
	// GM 发卡牌道具用）。
	itemOfCard map[int32]string
	maxID      int32
}

// Source 数据根。
func (c *Catalog) Source() string {
	if c == nil {
		return ""
	}
	return c.root
}

// Len 卡数。
func (c *Catalog) Len() int {
	if c == nil {
		return 0
	}
	return len(c.cards)
}

// MaxID 最大卡号（CardRec 位图按它定行数下限）。
func (c *Catalog) MaxID() int32 {
	if c == nil {
		return 0
	}
	return c.maxID
}

// IDs 全部卡号（升序）。
func (c *Catalog) IDs() []int32 {
	if c == nil {
		return nil
	}
	return c.ids
}

// Get 按卡号取卡。
func (c *Catalog) Get(id int32) (Card, bool) {
	if c == nil {
		return Card{}, false
	}
	card, ok := c.cards[id]
	return card, ok
}

// CardOfItem 卡牌道具的 ConfigID → 卡号。
func (c *Catalog) CardOfItem(configID string) (int32, bool) {
	if c == nil {
		return 0, false
	}
	id, ok := c.items[configID]
	return id, ok
}

// ItemOfCard 卡号 → 卡牌道具的 ConfigID（物品表里没有这张卡的道具时 ok=false）。
func (c *Catalog) ItemOfCard(id int32) (string, bool) {
	if c == nil {
		return "", false
	}
	configID, ok := c.itemOfCard[id]
	return configID, ok
}

// Slots 该卡在该性别下声明的模型槽（部位键 → 模型；空段 / 无逗号的段跳过）。没有给 nil。
func (c *Catalog) Slots(id int32, sex int) map[string]string {
	card, ok := c.Get(id)
	if !ok {
		return nil
	}
	return parseModelData(card.Model(sex))
}

// parseModelData ModelData 原串 → 槽（"Part,model;Part,model"；空段 / 无逗号的段跳过）。
// 没有给 nil。
func parseModelData(data string) map[string]string {
	var slots map[string]string
	for _, seg := range strings.Split(data, ";") {
		comma := strings.IndexByte(seg, ',')
		if comma <= 0 || comma+1 >= len(seg) {
			continue
		}
		part, model := strings.TrimSpace(seg[:comma]), strings.TrimSpace(seg[comma+1:])
		if part == "" || model == "" {
			continue
		}
		if slots == nil {
			slots = map[string]string{}
		}
		slots[part] = model
	}
	return slots
}

// Skills 该卡在该性别下附带的技能 ConfigID（去空）。
func (c *Catalog) Skills(id int32, sex int) []string {
	card, ok := c.Get(id)
	if !ok {
		return nil
	}
	data := card.MaleSkill
	if Sex(sex) == SexFemale {
		data = card.FemaleSkill
	}
	return splitList(data)
}

// FaceBuff 面具卡在该性别下的面具 buff 名；不是面具卡给空串。
func (c *Catalog) FaceBuff(id int32, sex int) string {
	card, ok := c.Get(id)
	if !ok || !card.IsFaceMask() {
		return ""
	}
	if Sex(sex) == SexFemale {
		return card.FemaleFace
	}
	return card.MaleFace
}

// Head 该卡在该性别下单独配置的头模型（card_head.ini 的 Hat 段——风物志的「头发」）；
// 没有配置、卡不在目录、或卡在这个性别下自带 Hat 给空串。
func (c *Catalog) Head(id int32, sex int) string {
	card, ok := c.Get(id)
	if !ok {
		return ""
	}
	if Sex(sex) == SexFemale {
		return card.FemaleHead
	}
	return card.MaleHead
}

func splitList(data string) []string {
	var out []string
	for _, seg := range strings.Split(data, ",") {
		if seg = strings.TrimSpace(seg); seg != "" {
			out = append(out, seg)
		}
	}
	return out
}

// Load 装载 <root>/share/rule/card.ini 与卡牌道具映射。
func Load(root string) (*Catalog, error) {
	c := &Catalog{root: root, cards: map[int32]Card{}, items: map[string]int32{}, itemOfCard: map[int32]string{}}
	data, err := sharedata.ReadTextFile(filepath.Join(root, "share", "rule", "card.ini"))
	if err != nil {
		return nil, fmt.Errorf("carddata: 读 share/rule/card.ini: %w", err)
	}
	// 节名＝卡号；同一节内的键按出现次序落字段（fskit 官方方言解析）。
	err = fskit.ParseItems(data, func(section, key, value string) error {
		id, err := strconv.Atoi(strings.TrimSpace(section))
		if err != nil || id <= 0 {
			return nil // 非数字节（注释节）跳过
		}
		card := c.cards[int32(id)]
		if card.ID == 0 {
			card.ID = int32(id)
		}
		value = strings.TrimSpace(value)
		switch strings.TrimSpace(key) {
		case "ConfigID":
			card.ConfigID = value
		case "Name":
			card.Name = value
		case "ItemType":
			card.ItemType = atoi(value)
		case "Level":
			card.Level = atoi(value)
		case "MainType":
			card.MainType = atoi(value)
		case "SubType":
			card.SubType = atoi(value)
		case "flag":
			card.Flag = atoi(value)
		case "MaleModelData":
			card.MaleModel = value
		case "FemaleModelData":
			card.FemaleModel = value
		case "MainSkillID":
			card.MaleSkill = value
		case "FemaleSkillID":
			card.FemaleSkill = value
		case "MaleFaceBuffEffectID":
			card.MaleFace = value
		case "FemaleFaceBuffEffectID":
			card.FemaleFace = value
		default:
			return nil
		}
		c.cards[card.ID] = card
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("carddata: share/rule/card.ini: %w", err)
	}
	if len(c.cards) == 0 {
		return nil, fmt.Errorf("carddata: %s 的 share/rule/card.ini 没有数字节", root)
	}
	c.loadHeads(root)
	for id := range c.cards {
		c.ids = append(c.ids, id)
		if id > c.maxID {
			c.maxID = id
		}
	}
	sort.Slice(c.ids, func(i, j int) bool { return c.ids[i] < c.ids[j] })

	// 卡牌道具映射：tool_item.ini 二十来 MB、上百万行，逐行扫、只认节头与 CardID= 行。缺
	// 文件不算错（没有道具映射时只能靠 GM 解锁）。
	if items, err := sharedata.ReadTextFile(filepath.Join(root, "share", "item", "tool_item.ini")); err == nil {
		scanCardItems(items, func(configID string, cardID int32) {
			if _, known := c.cards[cardID]; known {
				if _, dup := c.items[configID]; !dup {
					c.items[configID] = cardID
					if _, has := c.itemOfCard[cardID]; !has {
						c.itemOfCard[cardID] = configID
					}
				}
			}
		})
	}
	return c, nil
}

// cardHeadFile 风物志头表在数据根下的相对路径。
const cardHeadFile = "ini/ui/attire/card_head.ini"

// loadHeads 风物志的头：ini/ui/attire/card_head.ini（节名＝卡号，Male/FemaleModelData=
// Hat,模型）。缺表 / 读不出来不算错——没有头。只记目录里有的卡；卡在该性别下自带 Hat
// 的那一侧不记（客户端 on_grid_head_click 同判）。
func (c *Catalog) loadHeads(root string) {
	data, err := sharedata.ReadTextFile(filepath.Join(root, filepath.FromSlash(cardHeadFile)))
	if err != nil {
		return
	}
	_ = fskit.ParseItems(data, func(section, key, value string) error { // 回调不返回错误，ParseItems 不会失败
		card, known := c.cards[atoi(section)] // 非数字节 / 目录外的卡号：atoi 给 0，查不到
		if !known {
			return nil
		}
		head := parseModelData(value)[PartHat]
		switch strings.TrimSpace(key) {
		case "MaleModelData":
			if parseModelData(card.MaleModel)[PartHat] == "" {
				card.MaleHead = head
			}
		case "FemaleModelData":
			if parseModelData(card.FemaleModel)[PartHat] == "" {
				card.FemaleHead = head
			}
		default:
			return nil
		}
		c.cards[card.ID] = card
		return nil
	})
}

// cardItemType 卡牌道具的物品种类（ItemType 88，script CardItem）。
const cardItemType = 88

// scanCardItems 逐行扫物品表，只认节头、CardID= 与 ItemType= 三种行；一节里 CardID 与
// ItemType 88 同时在才算卡牌道具（节结束时回调）。
func scanCardItems(data []byte, fn func(configID string, cardID int32)) {
	current := ""
	cardID, itemType := int32(0), int32(0)
	flush := func() {
		if current != "" && cardID > 0 && itemType == cardItemType {
			fn(current, cardID)
		}
		current, cardID, itemType = "", 0, 0
	}
	for len(data) > 0 {
		line := data
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			line, data = data[:i], data[i+1:]
		} else {
			data = nil
		}
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		switch {
		case line[0] == '[':
			flush()
			if end := bytes.IndexByte(line, ']'); end > 1 {
				current = string(bytes.TrimSpace(line[1:end]))
			}
		case line[0] == 'C' && bytes.HasPrefix(line, cardIDKey):
			if id, err := strconv.Atoi(string(bytes.TrimSpace(line[len(cardIDKey):]))); err == nil && id > 0 {
				cardID = int32(id)
			}
		case line[0] == 'I' && bytes.HasPrefix(line, cardItemTypeKey):
			itemType = atoi(string(line[len(cardItemTypeKey):]))
		}
	}
	flush()
}

// cardIDKey / cardItemTypeKey 卡牌道具节里要认的两种键。
var (
	cardIDKey       = []byte("CardID=")
	cardItemTypeKey = []byte("ItemType=")
)

// CardRecBit 风物志收集位图（官方记录表 CardRec，一列 int32＝32 个卡号的位）：位序号＝
// 卡号＋1（1 基），行＝序号/32、位＝序号%32；位 0 落到前一行的第 32 位（与 Task_Completed
// 位图同款；参考服真机跑通）。
func CardRecBit(cardID int32) (row uint32, mask uint32) {
	serial := uint32(cardID) + 1
	row, bit := serial/32, serial%32
	if bit == 0 {
		row--
		bit = 32
	}
	return row, uint32(1) << (bit - 1)
}

// CardRecBitmap 卡号集合 → 从 0 行起的稠密位图（中间空行也要发——记录表加行按行号写）。
// 空集给 nil。
func CardRecBitmap(ids []int32) []uint32 {
	var rows []uint32
	for _, id := range ids {
		row, mask := CardRecBit(id)
		for int(row) >= len(rows) {
			rows = append(rows, 0)
		}
		rows[row] |= mask
	}
	return rows
}

// CardRecHas 位图里是否含某卡号（CardRecBitmap 的逆）。
func CardRecHas(rows []uint32, cardID int32) bool {
	row, mask := CardRecBit(cardID)
	return int(row) < len(rows) && rows[row]&mask != 0
}

// weaponModes 武器卡模型名前缀 → 动作集（与兵器 ItemType 的 WeaponMode 同一套串，
// 参考 deriveWeaponMode：复合前缀先于单前缀）。
var weaponModes = []struct{ prefix, mode string }{
	{"lstuff", "lstuff1_1"}, {"stuff", "stuff1_1"},
	{"ssword", "dsword1_1"}, {"dsword", "dsword1_1"}, {"mace", "dsword1_1"},
	{"sthorn", "dknife1_1"}, {"dknife", "dknife1_1"},
	{"saxe", "dax1_1"}, {"dax", "dax1_1"}, {"axe", "dax1_1"},
	{"hsword", "sword1_1"}, {"claymore", "sword1_1"}, {"sword", "sword1_1"},
	{"blade", "blade1_1"},
	{"knife", "knife1_1"},
	{"zither", "dsword1_1"},
	{"bow", "bow1_1"},
	{"pen", "sword1_1"}, {"brush", "sword1_1"},
	{"fan", "blade1_1"},
	{"pipa", "dsword1_1"}, {"lute", "dsword1_1"},
}

// WeaponModeOf 武器卡模型 → 动作集；认不出给空串。模型的三种写法都认：裸名
// （blade_card_001）、带目录（obj\weapon\blade_card_001）、真实树里少数几张的
// 「目录 \composite」尾（obj\weapon\blade_card_027\composite——族名在上一级目录里；
// 只看末段会把它当成认不出，参考服在这里回落空手档、卡武器不显示）：从末段往上逐段试前缀。
func WeaponModeOf(model string) string {
	parts := strings.FieldsFunc(strings.ToLower(strings.TrimSpace(model)), func(r rune) bool { return r == '\\' || r == '/' })
	for i := len(parts) - 1; i >= 0; i-- {
		for _, w := range weaponModes {
			if strings.HasPrefix(parts[i], w.prefix) {
				return w.mode
			}
		}
	}
	return ""
}

func atoi(s string) int32 {
	v, _ := strconv.Atoi(strings.TrimSpace(s))
	return int32(v)
}

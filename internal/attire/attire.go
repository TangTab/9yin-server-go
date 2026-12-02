// Package attire 梳妆阁图纸目录：share/item/tool_item.ini 里节名 Tab_b_*（男）/
// Tab_g_*（女）、ItemType 601–604 的条目。
//
// 图纸本身是「换皮」条目：ArtPack 指向 itemartstatic.ini 的一节，模型（MaleModel /
// FemaleModel）与图标（Photo / FemalePhoto）都在那一节里。梳妆阁把一张图纸绑到一件
// 具体装备上（C2S 692 的「图纸,装备uid」对），这件装备的模型与图标从此按图纸走
// （行帧 ReplacePack / ReplaceID）。本包只管目录：哪张图纸、哪个性别、哪个部位、
// 哪个外观包；模型解析在宿主（equipdata.Catalog.Look）。
//
// 部位按 ItemType 定（601 帽 / 602 衣 / 603 裤 / 604 鞋），不按名字前缀——真实树里
// 有 94 张 `Tab_b_helmetNNN`（前缀后没有下划线），按前缀会漏。
package attire

import (
	"bytes"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
)

// 性别（存档口径）。
const (
	SexMale   = 1 // Tab_b_
	SexFemale = 2 // Tab_g_
)

// 图纸 ItemType（tool_item.ini）与装备侧的同部位 ItemType。
const (
	ItemTypeHat   = 601
	ItemTypeCloth = 602
	ItemTypePants = 603
	ItemTypeShoes = 604

	// gearItemTypeBase 装备侧帽的 ItemType：帽 140 / 衣 141 / 裤 142 / 鞋 143
	//（与图纸 601–604 一一对应，偏移 461）。
	gearItemTypeBase = 140
)

// 部位名（entergen.EquipSlotPropName 的模型属性词汇）。
const (
	SlotHat   = "Hat"
	SlotCloth = "Cloth"
	SlotPants = "Pants"
	SlotShoes = "Shoes"
)

// Blueprint 一张图纸。
type Blueprint struct {
	ConfigID string // Tab_b_cloth_001
	Sex      int    // SexMale / SexFemale
	ItemType int    // 601–604
	Slot     string // Hat / Cloth / Pants / Shoes
	ArtPack  int    // itemartstatic.ini 节；行帧 ReplacePack 的下发值
	Name     string // 显示名（「青色粗布衫（图纸）」）
	Photo    string // 图纸自己的图标（客户端按 ConfigID 查静态表，行帧不发）
}

// SlotOf 图纸 ItemType → 部位名；不是图纸类型给空串。
func SlotOf(itemType int) string {
	switch itemType {
	case ItemTypeHat:
		return SlotHat
	case ItemTypeCloth:
		return SlotCloth
	case ItemTypePants:
		return SlotPants
	case ItemTypeShoes:
		return SlotShoes
	}
	return ""
}

// GearItemType 与这张图纸同部位的装备 ItemType（帽 140 / 衣 141 / 裤 142 / 鞋 143）。
func (b Blueprint) GearItemType() int {
	if SlotOf(b.ItemType) == "" {
		return 0
	}
	return b.ItemType - ItemTypeHat + gearItemTypeBase
}

// BlueprintItemTypeFor 由装备 ItemType（140–143）反查图纸 ItemType；不是这四类给 0。
func BlueprintItemTypeFor(gearItemType int) int {
	if gearItemType < gearItemTypeBase || gearItemType > gearItemTypeBase+3 {
		return 0
	}
	return gearItemType - gearItemTypeBase + ItemTypeHat
}

// SexOfConfigID 节名前缀判性别（Tab_b_ 男 / Tab_g_ 女）；都不是给 0。
func SexOfConfigID(configID string) int {
	switch {
	case strings.HasPrefix(configID, "Tab_b_"):
		return SexMale
	case strings.HasPrefix(configID, "Tab_g_"):
		return SexFemale
	}
	return 0
}

// Catalog 一次装载得到的图纸目录。
type Catalog struct {
	root    string
	byID    map[string]Blueprint
	bySex   map[int][]Blueprint // 按性别分组，ConfigID 升序（记录行的确定性顺序）
	skipped int                 // Tab_ 节里因非图纸类型 / 无外观包被跳过的节数
}

// Source 数据根。
func (c *Catalog) Source() string {
	if c == nil {
		return ""
	}
	return c.root
}

// Len 图纸总数。
func (c *Catalog) Len() int {
	if c == nil {
		return 0
	}
	return len(c.byID)
}

// Skipped 装载时跳过的 Tab_ 节数（非图纸类型 / 无外观包）——诊断用。
func (c *Catalog) Skipped() int {
	if c == nil {
		return 0
	}
	return c.skipped
}

// Get 按 ConfigID 取图纸。
func (c *Catalog) Get(configID string) (Blueprint, bool) {
	if c == nil {
		return Blueprint{}, false
	}
	b, ok := c.byID[configID]
	return b, ok
}

// ForSex 某性别可用的图纸（ConfigID 升序）；就是 blend_collect_rec 要推的那些行。
// 性别不是 1 / 2 时按男。
func (c *Catalog) ForSex(sex int) []Blueprint {
	if c == nil {
		return nil
	}
	if sex != SexFemale {
		sex = SexMale
	}
	return c.bySex[sex]
}

// IDsForSex 某性别可用的图纸 ConfigID（ConfigID 升序，即 blend_collect_rec 的行序）；
// 没有给 nil。
func (c *Catalog) IDsForSex(sex int) []string {
	list := c.ForSex(sex)
	if len(list) == 0 {
		return nil
	}
	ids := make([]string, len(list))
	for i := range list {
		ids[i] = list[i].ConfigID
	}
	return ids
}

// Load 装载 <root>/share/item/tool_item.ini 的图纸节。
//
// 文件二十来 MB、上百万行，这里逐行扫、只留图纸节的几个键，不建整表。一张图纸
// 入目录的条件：ItemType 601–604 且 ArtPack 是正整数（没有外观包的图纸绑上去也
// 没有模型可换）。缺文件 / 没有一张图纸报错。
func Load(root string) (*Catalog, error) {
	path := filepath.Join(root, "share", "item", "tool_item.ini")
	data, err := sharedata.ReadTextFile(path)
	if err != nil {
		return nil, fmt.Errorf("attire: 读 %s: %w", filepath.ToSlash(path), err)
	}
	c := &Catalog{root: root, byID: map[string]Blueprint{}, bySex: map[int][]Blueprint{
		SexMale:   nil,
		SexFemale: nil,
	}}
	current, fields := "", map[string]string{}
	flush := func() {
		if current == "" {
			return
		}
		itemType, _ := strconv.Atoi(fields["ItemType"])
		artPack, _ := strconv.Atoi(fields["ArtPack"])
		if SlotOf(itemType) == "" || artPack <= 0 {
			c.skipped++
			return
		}
		b := Blueprint{
			ConfigID: current,
			Sex:      SexOfConfigID(current),
			ItemType: itemType,
			Slot:     SlotOf(itemType),
			ArtPack:  artPack,
			Name:     fields["Name"],
			Photo:    fields["Photo"],
		}
		if b.Sex == 0 {
			return
		}
		if _, dup := c.byID[current]; dup {
			return
		}
		c.byID[current] = b
		c.bySex[b.Sex] = append(c.bySex[b.Sex], b)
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
		if line[0] == '[' {
			flush()
			current, fields = "", map[string]string{}
			if end := bytes.IndexByte(line, ']'); end > 1 {
				name := string(bytes.TrimSpace(line[1:end]))
				if SexOfConfigID(name) != 0 {
					current = name
				}
			}
			continue
		}
		if current == "" {
			continue
		}
		eq := bytes.IndexByte(line, '=')
		if eq <= 0 {
			continue
		}
		key := string(bytes.TrimSpace(line[:eq]))
		switch key {
		case "ItemType", "ArtPack", "Name", "Photo":
			fields[key] = string(bytes.TrimSpace(line[eq+1:]))
		}
	}
	flush()
	if len(c.byID) == 0 {
		return nil, fmt.Errorf("attire: %s 没有图纸节（Tab_b_* / Tab_g_*、ItemType 601–604）", filepath.ToSlash(path))
	}
	for sex := range c.bySex {
		list := c.bySex[sex]
		sort.Slice(list, func(i, j int) bool { return list[i].ConfigID < list[j].ConfigID })
	}
	return c, nil
}

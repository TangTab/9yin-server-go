// meridian.go 经脉、逐层曲线、逐层属性包与经脉行之间的正逆 / 互斥关系。
package jingmaidata

import (
	"fmt"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/fivedim"
	"github.com/lizhanyin/9yin-server-go/internal/fskit"
)

// ItemType 经脉 / 穴位在视图行里的 ItemType（View45 / View44）。
const (
	MeridianItemType int32 = 1003
	AcupointItemType int32 = 1004
)

// Level 一层的修炼曲线（wuxuelevelinfo.ini 的 jm_* 节）。
type Level struct {
	// Level 层号（1 起）。
	Level int32
	// Total 升到下一层所需真气（View45 行 TotalFillValue；0＝曲线缺这一层）。
	Total int32
	// Speed 修炼速度（真气/分）。
	Speed int32
	// Gate 过关条件 ID：从本层升到下一层要满足的条件；空＝无条件。
	Gate string
}

// Meridian 一条经脉。
type Meridian struct {
	ConfigID string
	// Name 中文名（jingmai.ini Name）。
	Name       string
	StaticData int32
	// ItemType 视图行 / 记录行的物品类型（恒 1003）。
	ItemType int32
	// MinVarPropNo 1 级档号（= VarPropNoOf(StaticData, 1)）。
	MinVarPropNo int32
	// MaxLevel 数据上限（jingmai_static 区间宽）。
	MaxLevel int32
	// Levels 下标＝层号−1；曲线缺席的层 Total=0。
	Levels []Level
	// Convert 正逆对应经脉（jingmai_convert.ini）；无则空。
	Convert string
	// Excludes 激活互斥的经脉（jingmai_active_exclude.ini）。
	Excludes []string
}

// VarPropNoOf 经脉档号：1 ＋ 经脉号两位 ＋ 等级三位。
func VarPropNoOf(staticData, level int32) int32 {
	return 100000 + staticData*1000 + level
}

// LevelOf 第 level 层的曲线（level ≤ 0 按 1；越界返回末层的零值形态）。
func (m *Meridian) LevelOf(level int32) Level {
	if m == nil {
		return Level{}
	}
	if level <= 0 {
		level = 1
	}
	if int(level) <= len(m.Levels) {
		return m.Levels[level-1]
	}
	return Level{Level: level}
}

// VarProp 第 level 层的档行（level ≤ 0 按 1；档缺席 ok=false）。
func (c *Catalog) VarProp(staticData, level int32) (*fivedim.Level, bool) {
	if c == nil {
		return nil, false
	}
	return c.Levels.LevelOf(staticData, level)
}

// VarPropByNo 按档号取档行。
func (c *Catalog) VarPropByNo(no int32) (*fivedim.Level, bool) {
	if c == nil {
		return nil, false
	}
	return c.Levels.RowOf(no)
}

// BufferOf 第 level 层档行的经脉 buff 位（官服 View45 行的 BufferID/
// BufferCondition/BufferLevel 三列；档缺席或该档无 BufferID 全空）。条件 ID
// 原样透传——是否满足（逆脉顶档的「某内功 81 层」）由 buff 层求值，不在目录。
func (c *Catalog) BufferOf(staticData, level int32) (id string, buffLevel int32, condition string) {
	row, ok := c.VarProp(staticData, level)
	if !ok || row.BufferID == "" {
		return "", 0, ""
	}
	return row.BufferID, row.BufferLevel, row.BufferCondition
}

// loadMeridians jingmai.ini + jingmai_static.ini + convert + exclude。
func (c *Catalog) loadMeridians(root string) error {
	secs, err := readSections(root, "skill", "jingmai", "jingmai.ini")
	if err != nil {
		return fmt.Errorf("jingmaidata: 读 share/skill/jingmai/jingmai.ini: %w", err)
	}
	if len(secs) == 0 {
		return fmt.Errorf("jingmaidata: %s 的 jingmai.ini 没有经脉节", root)
	}
	ranges, _ := readSections(root, "skill", "jingmai", "jingmai_static.ini")
	statics := map[string]fskit.Section{}
	for _, s := range ranges {
		statics[strings.TrimSpace(s.Name)] = s
	}
	for _, s := range secs {
		name := strings.TrimSpace(s.Name)
		if name == "" {
			continue
		}
		if _, dup := c.meridians[name]; dup {
			continue // 同名重复节只认首见
		}
		m := &Meridian{ConfigID: name, ItemType: MeridianItemType}
		if v, ok := sectionGet(s, "Name"); ok {
			m.Name = strings.TrimSpace(v)
		}
		if v, ok := sectionGet(s, "StaticData"); ok {
			m.StaticData, _ = atoi32(v)
		}
		if st, ok := statics[fmt.Sprint(m.StaticData)]; ok {
			lo, _ := sectionGet(st, "MinVarPropNo")
			hi, _ := sectionGet(st, "MaxVarPropNo")
			l, lok := atoi32(lo)
			h, hok := atoi32(hi)
			if lok && hok && h >= l && l > 0 {
				m.MinVarPropNo, m.MaxLevel = l, h-l+1
			}
		}
		if m.MaxLevel < 1 {
			m.MaxLevel = 1
		}
		m.Levels = make([]Level, m.MaxLevel)
		for i := range m.Levels {
			m.Levels[i] = Level{Level: int32(i + 1)}
		}
		c.meridians[name] = m
		if m.StaticData > 0 {
			if _, dup := c.byStatic[m.StaticData]; !dup {
				c.byStatic[m.StaticData] = m
			}
		}
		c.order = append(c.order, name)
	}
	c.Stats.Meridians = len(c.order)

	if secs, err := readSections(root, "skill", "jingmai", "jingmai_convert.ini"); err == nil {
		// 表里只写「正脉 = 逆脉」一侧；逆脉一侧按同一对补齐（客户端
		// JingMaiQuery:GetConvertJingMai 两个方向都能查）。
		pairs := map[string]string{}
		for _, s := range secs {
			if strings.TrimSpace(s.Name) != "Convert" {
				continue
			}
			for i, k := range s.Keys {
				if zheng := strings.TrimSpace(k); zheng != "" {
					pairs[zheng] = strings.TrimSpace(s.Values[i])
				}
			}
		}
		for zheng, ni := range pairs {
			if m, ok := c.meridians[zheng]; ok {
				m.Convert = ni
			}
			if m, ok := c.meridians[ni]; ok && m.Convert == "" {
				m.Convert = zheng
			}
		}
	} else {
		c.missing("share/skill/jingmai/jingmai_convert.ini")
	}
	if secs, err := readSections(root, "skill", "jingmai", "jingmai_active_exclude.ini"); err == nil {
		// 互斥是相互的：「选择激活的经脉 ID = 排斥的经脉 ID」；表里两边都列，
		// 这里按同一对双向补齐。
		addExclude := func(a, b string) {
			if m, ok := c.meridians[a]; ok && !containsString(m.Excludes, b) {
				m.Excludes = append(m.Excludes, b)
			}
		}
		for _, s := range secs {
			if strings.TrimSpace(s.Name) != "exclude" {
				continue
			}
			for i, k := range s.Keys {
				self := strings.TrimSpace(k)
				for _, target := range strings.Split(s.Values[i], ",") {
					if target = strings.TrimSpace(target); target != "" {
						addExclude(self, target)
						addExclude(target, self)
					}
				}
			}
		}
	} else {
		c.missing("share/skill/jingmai/jingmai_active_exclude.ini")
	}
	return nil
}

func containsString(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

// loadLevels wuxuelevelinfo.ini 的 jm_* 节：r=<层>,<真气>,<速度>[,<条件>]。
func (c *Catalog) loadLevels(root string) {
	err := readItems(root, []string{"faculty", "wuxuelevelinfo.ini"}, func(section, key, value string) error {
		m, ok := c.meridians[section]
		if !ok || key != "r" {
			return nil
		}
		parts := strings.Split(value, ",")
		if len(parts) < 3 {
			return nil
		}
		level, ok := atoi32(parts[0])
		if !ok || level < 1 || int(level) > len(m.Levels) {
			return nil
		}
		total, _ := atoi32(parts[1])
		speed, _ := atoi32(parts[2])
		row := &m.Levels[level-1]
		row.Total, row.Speed = total, speed
		if len(parts) > 3 {
			row.Gate = strings.TrimSpace(parts[3])
		}
		c.Stats.Levels++
		if row.Gate != "" {
			c.Stats.Gates++
		}
		return nil
	})
	if err != nil {
		c.missing("share/faculty/wuxuelevelinfo.ini")
	}
}

// loadLevelsRows 经脉档目录（jingmai_varprop.ini + 属性包），复用 fivedim 的
// 装载器：五维模型与 View45 行的 MaxLevel 取的是同一份数据。
func (c *Catalog) loadLevelsRows(root string) {
	levels, err := fivedim.Load(root)
	if err != nil {
		c.missing("share/skill/jingmai/jingmai_varprop.ini")
		return
	}
	c.Levels = levels
	c.Stats.VarProps = levels.Count()
	c.Stats.MissingPacks = levels.MissingPacks
}

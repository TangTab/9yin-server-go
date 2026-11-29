// xuewei.go 穴位目录与内功开穴规则。
//
// 穴位（View44 行；ItemType=1004）由 xuewei.ini 定义；xuewei_activerule.ini
// 给出「某内功修到第 N 层自动打通某穴」。经脉能修到第几层由逐层过关条件
// 决定（wuxuelevelinfo 第 4 列），条件几乎都是「某穴位已打通」——正经第
// 9/36/72/108/144/180 层各要一个穴，丹田第 9/36/72/108 层，跷脉第 45/90/
// 145/180 层。
//
// 开穴规则行是分号多值：r=<层>;<穴位>[;<穴位>...]；穴位项可带融汇段
// （xwid/段/条件，如江湖内功 86 层的 r=86;xw_1301/2/107318;xw_1401/2/107345
// ＝把已打通的照海/申脉升到融汇 2 段，前置＝该穴 Level>=1）。跷脉第 180
// 层的门槛正是 RonghuiLevel>=2，过后 181-225 层放行。
package jingmaidata

import (
	"sort"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/fskit"
)

// Acupoint 一个穴位（xuewei.ini；档号取 xuewei_static.ini，武技点取 wuji.ini）。
type Acupoint struct {
	ConfigID string
	// Name 中文名（极泉、青灵…）。
	Name       string
	StaticData int32
	// VarPropNo 1 级档号（xuewei_static.ini[StaticData].MinVarPropNo——官服 View44
	// 行的 VarPropNo 列同一个值，如 xw_0801 → 1010167）。
	VarPropNo int32
	// MaxVarPropNo 数据上限档（现数据每穴都与 VarPropNo 相同：穴位只有 1 级）。
	MaxVarPropNo int32
	// WuJiPoint 冲开该穴奖励的武技点（wuji.ini [xuewei_wuji]「穴位武技配置」；
	// 表里没有的穴位＝0）。官服大号 70 穴合计 95＝其 MaxWuJiPoint，逐值对上。
	WuJiPoint int32
}

// OpenRule 一条开穴规则：内功修到 Level 层打通 XueWei；Ronghui>0 时不是
// 开穴而是把已打通的 XueWei 升到融汇 Ronghui 段（Cond 为数据侧前置条件，
// 官方语义＝该穴已打通）。
type OpenRule struct {
	Level  int32
	XueWei string
	// Ronghui 目标融汇段（0＝普通开穴）。
	Ronghui int32
	// Cond 前置条件 ID（融汇行才有；空＝无）。
	Cond string
}

// Acupoint 按穴位 ID 取定义。
func (c *Catalog) Acupoint(id string) (*Acupoint, bool) {
	if c == nil {
		return nil, false
	}
	a, ok := c.acupoints[id]
	return a, ok
}

// AcupointCount 收录的穴位数。
func (c *Catalog) AcupointCount() int {
	if c == nil {
		return 0
	}
	return len(c.acupoints)
}

// EachAcupoint 按穴位 ID 字典序遍历全部穴位；visit 返回 false 中止。
func (c *Catalog) EachAcupoint(visit func(*Acupoint) bool) {
	if c == nil {
		return
	}
	ids := make([]string, 0, len(c.acupoints))
	for id := range c.acupoints {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if !visit(c.acupoints[id]) {
			return
		}
	}
}

// OpenRules 某内功的开穴规则（层升序；目录未知或没有规则返回 nil）。
func (c *Catalog) OpenRules(neigongID string) []OpenRule {
	if c == nil {
		return nil
	}
	return c.openRules[neigongID]
}

// WuJiPointOf 冲开某穴奖励的武技点（目录未知 / 表里没有＝0）。
func (c *Catalog) WuJiPointOf(id string) int32 {
	if c == nil {
		return 0
	}
	if a, ok := c.acupoints[id]; ok {
		return a.WuJiPoint
	}
	return 0
}

// loadAcupointStatic xuewei_static.ini：[StaticData] Min/MaxVarPropNo → 穴位档号。
// 缺表只记 Missing（View44 行的 VarPropNo 列发 0）。
func (c *Catalog) loadAcupointStatic(root string) {
	secs, err := readSections(root, "skill", "xuewei", "xuewei_static.ini")
	if err != nil {
		c.missing("share/skill/xuewei/xuewei_static.ini")
		return
	}
	byStatic := make(map[int32][2]int32, len(secs))
	for _, s := range secs {
		static, ok := atoi32(strings.TrimSpace(s.Name))
		if !ok {
			continue
		}
		minNo, _ := atoi32(sectionValue(s, "MinVarPropNo"))
		maxNo, _ := atoi32(sectionValue(s, "MaxVarPropNo"))
		if minNo <= 0 {
			continue
		}
		if maxNo < minNo {
			maxNo = minNo
		}
		if _, dup := byStatic[static]; !dup {
			byStatic[static] = [2]int32{minNo, maxNo}
		}
	}
	for _, a := range c.acupoints {
		if rng, ok := byStatic[a.StaticData]; ok {
			a.VarPropNo, a.MaxVarPropNo = rng[0], rng[1]
		}
	}
}

// loadWuJiPoints wuji.ini [xuewei_wuji]「穴位武技配置」：穴位 → 冲开奖励的武技
// 点（十二正经首穴 2、其余 1；逆脉每穴 2；丹田首穴 3）。缺表只记 Missing。
func (c *Catalog) loadWuJiPoints(root string) {
	secs, err := readSections(root, "skill", "jingmai", "wuji.ini")
	if err != nil {
		c.missing("share/skill/jingmai/wuji.ini")
		return
	}
	for _, s := range secs {
		if strings.TrimSpace(s.Name) != "xuewei_wuji" {
			continue
		}
		for i, key := range s.Keys {
			a, ok := c.acupoints[strings.TrimSpace(key)]
			if !ok {
				continue
			}
			if points, ok := atoi32(s.Values[i]); ok && points > 0 {
				a.WuJiPoint = points
				c.Stats.WuJiPointRows++
				c.Stats.WuJiPointTotal += points
			}
		}
	}
}

func sectionValue(s fskit.Section, key string) string {
	v, _ := sectionGet(s, key)
	return v
}

// loadAcupoints xuewei.ini + xuewei_activerule.ini。
func (c *Catalog) loadAcupoints(root string) {
	if secs, err := readSections(root, "skill", "xuewei", "xuewei.ini"); err == nil {
		for _, s := range secs {
			id := strings.TrimSpace(s.Name)
			if id == "" {
				continue
			}
			if _, dup := c.acupoints[id]; dup {
				continue
			}
			a := &Acupoint{ConfigID: id}
			if v, ok := sectionGet(s, "Name"); ok {
				a.Name = strings.TrimSpace(v)
			}
			if v, ok := sectionGet(s, "StaticData"); ok {
				a.StaticData, _ = atoi32(v)
			}
			c.acupoints[id] = a
		}
	} else {
		c.missing("share/skill/xuewei/xuewei.ini")
	}
	c.Stats.XueWei = len(c.acupoints)
	c.loadAcupointStatic(root)
	c.loadWuJiPoints(root)

	if secs, err := readSections(root, "skill", "xuewei", "xuewei_activerule.ini"); err == nil {
		for _, s := range secs {
			neigong := strings.TrimSpace(s.Name)
			if neigong == "" {
				continue
			}
			var rules []OpenRule
			for i, key := range s.Keys {
				if key != "r" {
					continue
				}
				// 每行 r=<层>;<穴位>[;<穴位>...]：首段是层数，其余每段一个
				// 穴位项（xwid 或 xwid/融汇段/前置条件）。
				items := strings.Split(strings.TrimSpace(s.Values[i]), ";")
				level, ok := atoi32(strings.TrimSpace(items[0]))
				if !ok || level <= 0 {
					continue
				}
				for _, item := range items[1:] {
					item = strings.TrimSpace(item)
					if item == "" {
						continue
					}
					rule := OpenRule{Level: level}
					parts := strings.Split(item, "/")
					rule.XueWei = strings.TrimSpace(parts[0])
					if len(parts) > 1 {
						rule.Ronghui, _ = atoi32(strings.TrimSpace(parts[1]))
					}
					if len(parts) > 2 {
						rule.Cond = strings.TrimSpace(parts[2])
					}
					if rule.XueWei == "" || rule.Ronghui < 0 {
						continue
					}
					rules = append(rules, rule)
				}
			}
			if len(rules) == 0 {
				continue
			}
			sort.Slice(rules, func(i, j int) bool {
				if rules[i].Level != rules[j].Level {
					return rules[i].Level < rules[j].Level
				}
				if rules[i].XueWei != rules[j].XueWei {
					return rules[i].XueWei < rules[j].XueWei
				}
				return rules[i].Ronghui < rules[j].Ronghui
			})
			c.openRules[neigong] = rules
			c.Stats.OpenRules += len(rules)
		}
	} else {
		c.missing("share/skill/xuewei/xuewei_activerule.ini")
	}
}

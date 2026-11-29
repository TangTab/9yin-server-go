// formula.go 经脉特殊属性公式目录（跷脉 / 隐脉 45 周天起的威力与血量）。
//
// jingmai_varprop 每层指向 proppack 的属性包；跷脉 / 隐脉的包在特定层起把
// Shot/Melee/MagicPowerAdd 与 MaxHPAdd 换成公式行（mode 2，值位＝
// share/skill/damage_calculate.ini 的行号）。那些行是参数化模板：
//
//	damage_calculate.ini [29849]  r=1218,PhyDamage,10,0.012,0.008   经脉阴ppo
//	                                 └模板┘          └─ argv: P1, P2, P3 ─┘
//	share/skill/formula.ini [1218] Formula=P1+((P2*P4)+(P3*P5))
//	                           Src1..3=5（argv 常量）Src4/5=0（玩家属性）
//	                           Prop4=YinLevel   Prop5=TaijiLevel
//	                       [1219] 同式，Prop4=YangLevel（经脉2）
//
// 即 威力 = P1 + P2·阵营点数 + P3·太极点数。阵营点数（YinLevel/YangLevel/
// TaijiLevel）是官服下发的玩家属性，聚合口径见 neigongdata.AggregatePoints。
// 本包只装数据；求值在 jingmai 包（需要玩家内功状态）。
package jingmaidata

import (
	"fmt"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
)

// FormulaTemplates 经脉公式用到的属性名（formula.ini Prop4/Prop5）。
const (
	PropYinLevel   = "YinLevel"
	PropYangLevel  = "YangLevel"
	PropTaijiLevel = "TaijiLevel"
)

// Formula 一条经脉特殊属性公式：已解析的模板＋三个 argv。
type Formula struct {
	// ID damage_calculate 行号（proppack 行值位）。
	ID string
	// Template 模板号（1218 阴 / 1219 阳）。
	Template int32
	// CampProp 阵营点数属性名（Prop4）：YinLevel / YangLevel。
	CampProp string
	// TaijiProp 太极点数属性名（Prop5）；空＝模板不含太极项。
	TaijiProp string
	// A / B / C argv P1 / P2 / P3。
	A, B, C float64
	// Comment damage_calculate 行注释（经脉阴ppo 等）。
	Comment string
}

// Eval 按阵营点数求值：P1 + P2·camp + P3·taiji。
func (f *Formula) Eval(camp, taiji float64) float64 {
	if f == nil {
		return 0
	}
	return f.A + f.B*camp + f.C*taiji
}

// 公式模板表：模板号 → 阵营属性 / 太极属性。formula.ini 里只有 1218/1219
// 两条经脉模板（Comment 经脉1 / 经脉2）；其余模板不含 *Level 属性。
var formulaTemplates = map[int32][2]string{
	1218: {PropYinLevel, PropTaijiLevel},
	1219: {PropYangLevel, PropTaijiLevel},
}

// MeridianFormulas 某经脉从第几层起、哪些属性走公式：层 → 属性名 → 公式。
// 只收模板是经脉公式的行；其它公式行（现无）不在内。
func (c *Catalog) MeridianFormulas(id string) map[int32]map[string]*Formula {
	if c == nil {
		return nil
	}
	return c.formulas[id]
}

// HasFormulas 目录是否装到了经脉公式表（damage_calculate 缺席时为 false，
// 调用方据此降级：按公式行不计）。
func (c *Catalog) HasFormulas() bool {
	if c == nil {
		return false
	}
	return c.hasFormulas
}

// loadFormulas 读 formula.ini 与 damage_calculate.ini，再按各经脉每层的
// 属性包行（mode 2、值位＝damage_calculate 行号）建目录。
func (c *Catalog) loadFormulas(root string) {
	// 1. 模板：只认 Formula 含 *Level 属性的行。
	templates := map[int32]*templateDef{}
	if err := readItems(root, []string{"skill", "formula.ini"}, func(section, key, value string) error {
		id, ok := atoi32(strings.TrimSpace(section))
		if !ok {
			return nil
		}
		t := templates[id]
		if t == nil {
			t = &templateDef{}
			templates[id] = t
		}
		switch key {
		case "Formula":
			t.formula = strings.TrimSpace(value)
		case "Prop1", "Prop2", "Prop3", "Prop4", "Prop5":
			if n, ok := atoi32(key[4:]); ok && n >= 1 && n <= 5 {
				t.prop[n-1] = strings.TrimSpace(value)
			}
		}
		return nil
	}); err != nil {
		c.missing("share/skill/formula.ini")
		return
	}
	// 2. damage_calculate 行：r=<模板>,<类型>,<P1>,<P2>,<P3>,...
	rows := map[string]*Formula{}
	if err := readItems(root, []string{"skill", "damage_calculate.ini"}, func(section, key, value string) error {
		section = strings.TrimSpace(section)
		if key == "Comment" {
			// Comment 可能在 r 行之前：先建占位，r 行到了再判是否经脉公式。
			r := rows[section]
			if r == nil {
				r = &Formula{ID: section}
				rows[section] = r
			}
			r.Comment = strings.TrimSpace(value)
			return nil
		}
		if key != "r" {
			return nil
		}
		parts := strings.Split(value, ",")
		if len(parts) < 2 {
			return nil
		}
		tid, ok := atoi32(strings.TrimSpace(parts[0]))
		if !ok {
			return nil
		}
		t := templates[tid]
		if t == nil || t.formula == "" {
			return nil
		}
		// 阵营 / 太极属性取模板 Prop 里以 Level 结尾者；Prop 缺则按内置表。
		pair := formulaTemplates[tid]
		camp, taiji := pair[0], pair[1]
		if camp == "" {
			for _, p := range t.prop {
				switch p {
				case PropYinLevel, PropYangLevel:
					camp = p
				case PropTaijiLevel:
					taiji = p
				}
			}
		}
		if camp == "" {
			return nil // 非经脉模板
		}
		f := rows[section]
		if f == nil {
			f = &Formula{ID: section}
		}
		f.Template, f.CampProp, f.TaijiProp = tid, camp, taiji
		// argv 依次填 P1..P3（跳过模板里当常量用的位；现网两条模板都是
		// P1/P2/P3，按位直取）。
		for i := 0; i < 3 && 2+i < len(parts); i++ {
			v, _ := atof(strings.TrimSpace(parts[2+i]))
			switch i {
			case 0:
				f.A = v
			case 1:
				f.B = v
			case 2:
				f.C = v
			}
		}
		rows[section] = f
		return nil
	}); err != nil {
		c.missing("share/skill/damage_calculate.ini")
		return
	}
	// 3. 经脉 → 层 → 属性 → 公式（每层的属性包行：mode 2、Value＝行号）。
	c.formulas = map[string]map[int32]map[string]*Formula{}
	c.hasFormulas = true
	for _, id := range c.order {
		m := c.meridians[id]
		byLevel := map[int32]map[string]*Formula{}
		for level := int32(1); level <= m.MaxLevel; level++ {
			v, ok := c.Levels.LevelOf(m.StaticData, level)
			if !ok {
				continue
			}
			var per map[string]*Formula
			for i := range v.Rows {
				row := &v.Rows[i]
				if row.Mode != modifypack.ModeFormula {
					continue
				}
				f, ok := rows[fmt.Sprintf("%d", int64(row.Value))]
				// Comment 占位行（非经脉模板、只有注释）不算公式：留给
				// jingmai.Bonus 计 Deferred。
				if !ok || f.Template == 0 || f.CampProp == "" {
					continue
				}
				if per == nil {
					per = map[string]*Formula{}
				}
				per[row.Prop] = f
			}
			if per != nil {
				byLevel[level] = per
			}
		}
		if len(byLevel) > 0 {
			c.formulas[m.ConfigID] = byLevel
			for _, per := range byLevel {
				c.Stats.Formulas += len(per)
			}
		}
	}
}

// templateDef formula.ini 一个模板节。
type templateDef struct {
	formula string
	prop    [5]string
}

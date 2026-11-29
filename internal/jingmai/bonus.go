// bonus.go 经脉给玩家的属性加成——只有已激活的经脉给：
//
//	经脉行该层的属性包（jingmai_varprop → proppack；该层总量，不按层累加）
//	＋ 该经脉行的珍宝记录（plug_record：属性 → 已获得效果值）
//
// 官服「完整引导-女」t=566.9 激活足太阳经筋后推的六个加成位逐值等于
// proppack[58001]：MaxHPAdd 40→121、MaxMPAdd 10→29、StiDefAdd 13、
// MagicHitAdd 4、PhyHitAdd 4、VaDefAdd 7。开通而未激活的经脉一分不给。
package jingmai

import (
	"github.com/lizhanyin/9yin-server-go/internal/attrdef"
	"github.com/lizhanyin/9yin-server-go/internal/fivedim"
	"github.com/lizhanyin/9yin-server-go/internal/jingmaidata"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// Bonus 已激活经脉给玩家的属性加成（按协议属性号聚合）。
type Bonus struct {
	slots map[attrdef.Slot]float64
	// Applied 已激活且已计入的经脉条数。
	Applied int
	// Missing 已激活但没开通（或目录里没有）的经脉条数。
	Missing int
	// Deferred 落在属性槽上但没计入的行数：百分比 / 非经脉公式 / 带条件 /
	// 值表达式 / 倍率槽（出现即说明数据换了写法）。
	Deferred int
	// Formula 经脉公式行求值计入的条数（跷脉 / 隐脉的威力 / 血量特殊属性）。
	Formula int
}

// NewBonus 空的加成集。
func NewBonus() *Bonus { return &Bonus{slots: map[attrdef.Slot]float64{}} }

// BonusOf 取玩家已激活经脉的属性加成（没有登记经脉系统时为空集）。
func BonusOf(st *rolestate.RoleState) *Bonus { return Default().Bonus(st) }

// levelOf 已开通行的周天，钳进该经脉的数据上限（行上等级异常时不越界）。
func (s *System) levelOf(row *rolestate.Meridian, m *jingmaidata.Meridian) int32 {
	level := int32(row.Level)
	if level < 1 {
		level = 1
	}
	if level > m.MaxLevel {
		level = m.MaxLevel
	}
	return level
}

// plain 属性包的一行是否是 mode 0 的无条件常量行。
func plain(row *modifypack.Row) bool { return fivedim.PlainRow(row) }

// rowsOf 「经脉号、层 → 该层属性包的行」（给 fivedim.MeridianFive 的查表回调）：
// 层钳进该经脉的数据上限，再走经脉目录。
func (s *System) rowsOf(staticData, level int32) ([]modifypack.Row, bool) {
	if level < 1 {
		level = 1
	}
	if m, ok := s.cat().MeridianByStaticData(staticData); ok && level > m.MaxLevel {
		level = m.MaxLevel
	}
	v, ok := s.cat().VarProp(staticData, level)
	if !ok {
		return nil, false
	}
	return v.Rows, true
}

// activeMeridians 已激活的经脉（去重、保持激活序），每条带它的行、目录定义
// 与该层的属性包行。返回 (计入条数, 未开通条数)。
func (s *System) activeMeridians(st *rolestate.RoleState) (list []activeMeridian, applied, missing int) {
	seen := map[string]bool{}
	for _, id := range st.JingMaiState.Active {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		row := Row(st, id)
		m, ok := s.cat().Meridian(id)
		if row == nil || !ok {
			missing++
			continue
		}
		item := activeMeridian{id: id, row: row, def: m}
		if v, ok := s.cat().VarProp(m.StaticData, s.levelOf(row, m)); ok {
			item.rows = v.Rows
		}
		list = append(list, item)
		applied++
	}
	return list, applied, missing
}

type activeMeridian struct {
	id   string
	row  *rolestate.Meridian
	def  *jingmaidata.Meridian
	rows []modifypack.Row
}

// Bonus 已激活经脉的属性加成。
func (s *System) Bonus(st *rolestate.RoleState) *Bonus {
	b := NewBonus()
	if s == nil {
		return b
	}
	list, applied, missing := s.activeMeridians(st)
	b.Applied, b.Missing = applied, missing
	// 分阵营点数只在没有公式表时跳过；有公式行的经脉才需要，先懒算。
	var camp CampPoints
	haveCamp := false
	for _, item := range list {
		for i := range item.rows {
			row := &item.rows[i]
			if plain(row) {
				b.addSlot(row.Prop, row.Value)
				continue
			}
			// 公式行（跷脉 / 隐脉 45 周天起的威力 / 血量）：按 jingmaidata 的
			// 经脉公式目录求值；目录没装到或行不在目录里仍按 Deferred。
			f := s.formulaOf(item, row)
			if f == nil {
				b.Deferred++
				continue
			}
			if !haveCamp {
				camp, haveCamp = s.CampPointsOf(st), true
			}
			v := f.Eval(campOf(camp, f.CampProp), camp.Taiji)
			if v != 0 {
				b.Formula++
			}
			b.addSlot(row.Prop, v)
		}
	}
	for i := range st.JingMaiState.Tonics {
		rec := &st.JingMaiState.Tonics[i]
		if IsActive(st, rec.JingMai) {
			b.addSlot(rec.Prop, float64(rec.Value))
		}
	}
	return b
}

// addSlot 按属性名累加。倍率槽（*Mul，值是比例小数）不能当点数相加，计入
// Deferred；协议表外的名字不计。
func (b *Bonus) addSlot(name string, value float64) {
	ref, ok := attrdef.Resolve(name)
	if !ok {
		return
	}
	if ref.Def.Unit == attrdef.UnitRatio {
		b.Deferred++
		return
	}
	b.slots[ref.Def.Slot] += value
}

// Get 某属性的加成（按协议属性名，别名与大小写变体照常解析）。
func (b *Bonus) Get(name string) float64 {
	if b == nil {
		return 0
	}
	ref, ok := attrdef.Resolve(name)
	if !ok {
		return 0
	}
	return b.slots[ref.Def.Slot]
}

// Names 有加成的协议属性名（协议表序；内部属性不下发，不在此列）。
func (b *Bonus) Names() []string {
	if b == nil {
		return nil
	}
	var names []string
	attrdef.Default().Each(func(def *attrdef.Def) {
		if !def.Internal && b.slots[def.Slot] != 0 {
			names = append(names, def.Name)
		}
	})
	return names
}

// Each 遍历有加成的协议属性（协议表序）。
func (b *Bonus) Each(visit func(def *attrdef.Def, value float64)) {
	if b == nil {
		return
	}
	attrdef.Default().Each(func(def *attrdef.Def) {
		if v := b.slots[def.Slot]; v != 0 {
			visit(def, v)
		}
	})
}

// Five 五维分量（fivedim.MeridianSource）：算法在 fivedim.MeridianFive，这里只
// 给按经脉目录查层的回调。
func (s *System) Five(st *rolestate.RoleState) (fivedim.Values, fivedim.JingMaiStat) {
	if s == nil {
		return fivedim.Values{}, fivedim.JingMaiStat{}
	}
	return fivedim.MeridianFive(st, s.rowsOf)
}

// formulaOf 这一行属性包行对应的经脉公式（层＝该行所在经脉的当前层；目录
// 按经脉 ConfigID ＋ 层索引）。非公式行、公式表缺席、行号不在目录里 → nil。
func (s *System) formulaOf(item activeMeridian, row *modifypack.Row) *jingmaidata.Formula {
	// 带条件的公式行没有求值通路（现网 72 行公式行都无 Cond），照 Deferred。
	if s == nil || s.cat() == nil || row == nil || row.Mode != modifypack.ModeFormula || row.Cond != "" {
		return nil
	}
	byLevel := s.cat().MeridianFormulas(item.def.ConfigID)
	if byLevel == nil {
		return nil
	}
	// 层取 s.levelOf 的钳位值（与取属性包行的层一致）。
	per, ok := byLevel[s.levelOf(item.row, item.def)]
	if !ok {
		return nil
	}
	return per[row.Prop]
}

// campOf 阵营点数属性名取值（YinLevel / YangLevel / TaijiLevel）。
func campOf(c CampPoints, prop string) float64 {
	switch prop {
	case jingmaidata.PropYinLevel:
		return c.Yin
	case jingmaidata.PropYangLevel:
		return c.Yang
	case jingmaidata.PropTaijiLevel:
		return c.Taiji
	}
	return 0
}

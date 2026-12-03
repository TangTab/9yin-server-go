// Package attrspace 属性容器：把各来源的贡献聚合成一份快照，下发面与战斗面
// 都从快照取数。
//
// 每个属性号是一个独立的槽；X 与 XAdd 是两个槽，总量＝两位之和。百分比行（mode 1）分两类
// （用户 2026-12-02 裁决）——单写的行基数是两位不考虑百分比的部分之和，成对写只算一次：
//
//	单写   slot(X)    = 白板 + 五维推导 + 写在 X 名下的行  + (X + XAdd 直加部分) × Ptotal[X]/100
//	       slot(XAdd) = 写在 XAdd 名下的行               + (X + XAdd 直加部分) × Ptotal[XAdd]/100
//	成对   slot(X)    = (白板 + 五维推导 + 写在 X 名下的行) × (1 + Pself[X]/100)
//	       slot(XAdd) = 写在 XAdd 名下的行               × (1 + Pself[XAdd]/100)
//	total(X)   = slot(X) + slot(XAdd)
//
// 来源（Source）把贡献交给容器，两种给法：Add / AddNamed 给已经算好的槽值
// （来源内部的求值——如经脉公式行——由来源自己做），Row 给属性包的修改行（容
// 器按行语义归集：mode 0 直加、mode 1 百分比；mode 2 / 值表达式延后到
// EvalContext 求值，带条件的行先判条件再按 mode 归位，没有回调 / 条件不成立
// 的不计入、计 Deferred）。
//
// 重算是标脏后的全量纯函数：来源增删与 MarkDirty 递增版本号，Snapshot() 发现
// 版本变了才重算。Space 不自带锁——宿主在事件循环里改来源与标脏，快照用原子
// 指针发布，读方拿到的永远是一份完整的快照（设计书 §3.7）。
//
// 设计书：docs/combat/临时属性系统设计书.md §3.1–§3.3。
package attrspace

import (
	"strconv"

	"github.com/lizhanyin/9yin-server-go/internal/attrdef"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
)

// SourceKind 来源类别。
type SourceKind uint8

const (
	// KindNeiGong 运行内功（只挂运行中的那一本）。
	KindNeiGong SourceKind = iota + 1
	// KindJingMai 已激活的经脉。
	KindJingMai
	// KindEquip 装备（直列与属性包）。
	KindEquip
	// KindBuff buff（两层属性包）。
	KindBuff
	// KindQingGong 轻功技能。
	KindQingGong
	// KindMisc 任务属性奖励 / 道具永久加成 / GM。
	KindMisc
	// KindNpcPack NPC 实力包（proppack_fornpcinit）。
	KindNpcPack
)

func (k SourceKind) String() string {
	switch k {
	case KindNeiGong:
		return "neigong"
	case KindJingMai:
		return "jingmai"
	case KindEquip:
		return "equip"
	case KindBuff:
		return "buff"
	case KindQingGong:
		return "qinggong"
	case KindMisc:
		return "misc"
	case KindNpcPack:
		return "npcpack"
	}
	return "source(" + strconv.Itoa(int(k)) + ")"
}

// SourceID 来源标识：同类来源用 Key 区分（书 ConfigID / 经脉 ConfigID / 装备
// UID＋栏位 / buff 实例 …）。
type SourceID struct {
	Kind SourceKind
	Key  string
}

func (id SourceID) String() string { return id.Kind.String() + ":" + id.Key }

// Source 一个贡献源：会把贡献交给容器的对象（一本内功、一条经脉、一件装备、
// 一个 buff…）。Apply 必须是纯读——只读自己引用的数据，不改容器。
type Source interface {
	ID() SourceID
	Apply(ctx *EvalContext, out *Mutations)
}

// FuncSource 用函数表达的来源：来源内部的求值（查档、公式行…）在函数里做
// 完，只把槽值交给容器。包装已有的分量算法用这个。
type FuncSource struct {
	src  SourceID
	give func(out *Mutations)
}

// NewFuncSource 建函数来源。
func NewFuncSource(id SourceID, give func(out *Mutations)) Source {
	return &FuncSource{src: id, give: give}
}

// ID 来源标识。
func (s *FuncSource) ID() SourceID { return s.src }

// Apply 把贡献写进 out。
func (s *FuncSource) Apply(_ *EvalContext, out *Mutations) { s.give(out) }

// EvalContext 延后求值行的回调与开关（流水线第 6 步）。求值器没就位的行不计
// 入、计 Deferred（裁决 Q2：mode 2 接公式引擎，求值器就位前跳过并打点）。
type EvalContext struct {
	// Expr 值表达式行（MasDef$+MasDefAdd$*0.005 一类）是否求值。表达式引用
	// 的自身属性取延后行求值前的快照值（引用名 Str$ / StrAdd$ 各取自己那个位的
	// 值，从左到右顺序求值）。表达式引用了**自己目标槽**的行（StrAdd = Str$ +
	// StrAdd$ × 2%：取求值前还是求值后的累计值未定，设计书 K21）不论开关都不
	// 求值，计 Deferred。
	Expr bool
	// Formula mode 2 行的求值：入参是 damage_calculate.ini 的公式行 ID；self 按
	// 属性名取自身属性（延后行求值前的快照值）。返回 false＝公式缺席或不可
	// 求值，该行不计入。
	Formula func(id string, self func(name string) float64) (float64, bool)
	// Cond 行级条件（rule/condition.ini 的节 ID）。
	Cond func(id string) bool
}

// Mutations 一个来源的全部贡献（Source.Apply 的出参）。
type Mutations struct {
	flat    map[attrdef.Slot]float64
	pct     map[attrdef.Slot]float64
	rows    []modifypack.Row
	skipped int
	ratio   int
}

func newMutations() *Mutations {
	return &Mutations{flat: map[attrdef.Slot]float64{}, pct: map[attrdef.Slot]float64{}}
}

// Add 给某个槽加一个已经算好的值（来源内部的求值由来源自己做）。
func (m *Mutations) Add(slot attrdef.Slot, value float64) {
	if value == 0 {
		return
	}
	m.flat[slot] += value
}

// AddNamed 同 Add，按属性名给（别名与大小写变体照常解析）。名字解析不了返回
// false、不计。
func (m *Mutations) AddNamed(name string, value float64) bool {
	ref, ok := attrdef.Resolve(name)
	if !ok {
		m.skipped++
		return false
	}
	m.Add(ref.Def.Slot, value)
	return true
}

// Row 给一条属性包的修改行，容器按行语义归集：
//
//	mode 0                   → 直加（倍率槽 *Mul 上的值是比例小数，同样直加）
//	mode 1                   → 百分比（用户 2026-12-02 裁决）。单写（只写了 X 或只写了
//	                            XAdd）：给目标槽加「该属性总量」的 p%，总量＝X 位与 XAdd
//	                            位不考虑百分比的部分之和；成对写（同一来源在两位上各写
//	                            一行）：只算一次，按两位各自的直加部分分摊——黄字绿字各
//	                            乘 (1+p)，合计＝总量的 p%。见 space.go compose
//	mode 2 / 值表达式        → 延后到 EvalContext 求值（值要等前面的槽合成完），
//	                            求出来的值同样按 mode 落位
//	带条件                   → 条件在合成第 2 步判（EvalContext.Cond）：成立就按
//	                            mode 归位，与无条件的行同一条分类路；不成立或求
//	                            不了计 Deferred。值表达式 / 公式行带条件的仍延后
func (m *Mutations) Row(row modifypack.Row) {
	ref, ok := attrdef.Resolve(row.Prop)
	if !ok {
		m.skipped++
		return
	}
	slot := ref.Def.Slot
	switch {
	case row.Cond != "" || row.Expr != nil || row.Mode == modifypack.ModeFormula:
		m.rows = append(m.rows, row)
	case row.Mode == modifypack.ModePercent:
		m.pct[slot] += row.Value
	default:
		m.flat[slot] += row.Value
	}
}

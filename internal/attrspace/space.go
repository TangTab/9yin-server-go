package attrspace

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/lizhanyin/9yin-server-go/internal/attrdef"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
)

// Base 白板：把实体的白板项（建号数值、装备直写）按属性名交给 visit。只有
// 白板、没有任何来源贡献的槽也在快照里（纯新号的 PhyDef、MaxParry）。
type Base func(visit func(name string, value float64))

// Space 一个实体的属性容器：白板 + 全部来源 → 快照。不自带锁（见包注释）。
type Space struct {
	base    Base
	order   []SourceID
	sources map[SourceID]Source
	eval    *EvalContext
	version atomic.Uint64 // 来源增删 / 标脏时递增
	built   atomic.Uint64 // 当前快照对应的版本
	snap    atomic.Pointer[Snapshot]
}

// New 建容器。base 可以是 nil（没有白板）。
func New(base Base) *Space {
	return &Space{base: base, sources: map[SourceID]Source{}}
}

// Set 登记或替换一个来源（同 ID 覆盖，保持首见序）。
func (s *Space) Set(src Source) {
	id := src.ID()
	if _, exists := s.sources[id]; !exists {
		s.order = append(s.order, id)
	}
	s.sources[id] = src
	s.MarkDirty()
}

// Remove 摘除一个来源（没有则不动）。
func (s *Space) Remove(id SourceID) {
	if _, exists := s.sources[id]; !exists {
		return
	}
	delete(s.sources, id)
	for i, cur := range s.order {
		if cur == id {
			s.order = append(s.order[:i], s.order[i+1:]...)
			break
		}
	}
	s.MarkDirty()
}

// SourceIDs 当前来源（首见序）。
func (s *Space) SourceIDs() []SourceID {
	if s == nil {
		return nil
	}
	return append([]SourceID(nil), s.order...)
}

// SetEval 登记延后行的求值回调（nil＝不求值，延后行全部计入 Deferred）。
func (s *Space) SetEval(ctx *EvalContext) {
	s.eval = ctx
	s.MarkDirty()
}

// MarkDirty 标脏：来源读的数据变了（换书、升级、激活…）之后调用，下一次
// Snapshot() 重算。
func (s *Space) MarkDirty() {
	s.version.Add(1)
}

// Snapshot 当前快照（版本没变直接返回上一次的）。
func (s *Space) Snapshot() *Snapshot {
	if s == nil {
		return empty
	}
	v := s.version.Load()
	if sn := s.snap.Load(); sn != nil && s.built.Load() == v {
		return sn
	}
	sn := compute(s.base, s.eval, s.order, s.sources)
	s.snap.Store(sn)
	s.built.Store(v)
	return sn
}

// Compute 一次性聚合（无状态调用方用：进场帧生成）。等价于建一个临时 Space、
// 登记这些来源、取快照。
func Compute(base Base, eval *EvalContext, sources ...Source) *Snapshot {
	order := make([]SourceID, 0, len(sources))
	byID := make(map[SourceID]Source, len(sources))
	for _, src := range sources {
		id := src.ID()
		if _, exists := byID[id]; !exists {
			order = append(order, id)
		}
		byID[id] = src
	}
	return compute(base, eval, order, byID)
}

// Stats 一次聚合的计数（诊断用）。
type Stats struct {
	// Sources 参与聚合的来源个数。
	Sources int
	// Deferred 没计入的延后行数（mode 2 / 值表达式 / 带条件而没有求值回调）。
	Deferred int
	// Skipped 属性名解析不了而丢弃的贡献数。
	Skipped int
}

// Snapshot 一次聚合的结果（只读）。
type Snapshot struct {
	five    attrdef.Five
	slots   map[attrdef.Slot]float64
	pct     map[attrdef.Slot]float64 // 各位上的百分比行之和（Percent）
	parts   map[SourceID]map[attrdef.Slot]float64
	sources []SourceID
	stats   Stats
}

// empty 没有来源也没有白板的空快照。
var empty = &Snapshot{slots: map[attrdef.Slot]float64{}, parts: map[SourceID]map[attrdef.Slot]float64{}}

// addSuffix 加成位属性名的后缀。
const addSuffix = "Add"

// fiveDims 五维的属性名与总量落点。
var fiveDims = []struct {
	name string
	set  func(f *attrdef.Five, v float64)
}{
	{"Str", func(f *attrdef.Five, v float64) { f.Str = v }},
	{"Ing", func(f *attrdef.Five, v float64) { f.Ing = v }},
	{"Dex", func(f *attrdef.Five, v float64) { f.Dex = v }},
	{"Spi", func(f *attrdef.Five, v float64) { f.Spi = v }},
	{"Sta", func(f *attrdef.Five, v float64) { f.Sta = v }},
}

// slotOf 属性名 → 槽（精确名；别名与大小写变体走 Resolve）。没有返回 NoSlot。
func slotOf(name string) attrdef.Slot {
	if def, ok := attrdef.Default().ByName(name); ok {
		return def.Slot
	}
	if ref, ok := attrdef.Resolve(name); ok {
		return ref.Def.Slot
	}
	return attrdef.NoSlot
}

// isAddSlot 槽是否是某个 X 位的加成位（名字以 Add 结尾、且去掉 Add 的名字在
// 协议表里）。加成位不带白板与推导；StiDamageAdd 这类没有 X 位的名字是独立
// 的点数槽，同样不带白板，也不是任何属性的加成位。
func isAddSlot(def *attrdef.Def) bool {
	if def.Internal || !strings.HasSuffix(def.Name, addSuffix) {
		return false
	}
	_, ok := attrdef.Default().ByName(strings.TrimSuffix(def.Name, addSuffix))
	return ok
}

// addSlotOf 某槽所在属性的加成位槽（没有加成位返回 NoSlot）。
func addSlotOf(def *attrdef.Def) attrdef.Slot {
	if def.Internal || isAddSlot(def) {
		return attrdef.NoSlot
	}
	if a, ok := attrdef.Default().ByName(def.Name + addSuffix); ok {
		return a.Slot
	}
	return attrdef.NoSlot
}

// xSlotOf 加成位槽对应的 X 位槽（不是加成位返回 NoSlot）。
func xSlotOf(def *attrdef.Def) attrdef.Slot {
	if !isAddSlot(def) {
		return attrdef.NoSlot
	}
	if x, ok := attrdef.Default().ByName(strings.TrimSuffix(def.Name, addSuffix)); ok {
		return x.Slot
	}
	return attrdef.NoSlot
}

// whiteOf 收集白板（base 为 nil 时为空表）。
func whiteOf(base Base) map[attrdef.Slot]float64 {
	white := map[attrdef.Slot]float64{}
	if base == nil {
		return white
	}
	base(func(name string, value float64) {
		if slot := slotOf(name); slot != attrdef.NoSlot {
			white[slot] += value
		}
	})
	return white
}

// finalize 取整：整型线型四舍五入（官服帧坐实：体魄 7 → 封劲 4）；f32 / f64
// 线型与内部倍率属性保留小数。
func finalize(def *attrdef.Def, v float64) float64 {
	if def == nil {
		return v
	}
	if def.TypeCode == 5 || def.TypeCode == 6 || (def.Internal && def.Unit == attrdef.UnitRatio) {
		return v
	}
	return math.Round(v)
}

// deferredRow 一条待求行的修改行与它的来源。pair＝它是成对写的一半（见 compute）。
type deferredRow struct {
	src  SourceID
	row  modifypack.Row
	pair bool
}

// compute 合成流水线（设计书 §3.3）。
func compute(base Base, eval *EvalContext, order []SourceID, sources map[SourceID]Source) *Snapshot {
	sn := &Snapshot{slots: map[attrdef.Slot]float64{}, parts: map[SourceID]map[attrdef.Slot]float64{}}
	flat, white := map[attrdef.Slot]float64{}, whiteOf(base)
	// 百分比行（mode 1）按槽合计，分两类（用户 2026-12-02 裁决）：
	//
	//	pctTotal 单写——只写了 X 或只写了 XAdd 的行：给目标槽加「该属性总量」的 p%，
	//	          总量＝X 位与 XAdd 位不考虑百分比的部分之和；
	//	pctSelf  成对写——同一来源在 X 与 XAdd 上各写了一行：两行合起来是对总量的**一次**
	//	          百分比，按两位各自的直加部分分摊（黄字绿字各乘 (1+p)，合计＝总量的 p%）。
	//
	// pctSrc 百分比行贡献到该位的来源。
	pctSelf, pctTotal, pctSrc := map[attrdef.Slot]float64{}, map[attrdef.Slot]float64{}, map[attrdef.Slot][]SourceID{}
	var deferred []deferredRow

	// 1–2. 清零累加器，遍历全部来源（纯函数，源间可任意顺序）。
	for _, id := range order {
		m := newMutations()
		sources[id].Apply(eval, m)
		sn.stats.Sources++
		sn.stats.Skipped += m.skipped
		sn.sources = append(sn.sources, id)
		// 常量值的条件行在这里判：成立就按 mode 归位，与无条件的行走同一条分类路。此前
		// 带条件的行一律延后，条件成立后被当成直加——`ParryUpSpeedAdd,-100,1` 得到 −100
		// 而不是「总量的 −100%」。不成立或求不了计 Deferred。值表达式 / 公式行仍延后
		//（值要等前面的槽合成完）。
		var late []modifypack.Row
		for _, row := range m.rows {
			if row.Cond == "" || row.Expr != nil || row.Mode == modifypack.ModeFormula {
				late = append(late, row)
				continue
			}
			if eval == nil || eval.Cond == nil || !eval.Cond(row.Cond) {
				sn.stats.Deferred++
				continue
			}
			if ref, ok := attrdef.Resolve(row.Prop); ok {
				if row.Mode == modifypack.ModePercent {
					m.pct[ref.Def.Slot] += row.Value
				} else {
					m.flat[ref.Def.Slot] += row.Value
				}
			} else {
				sn.stats.Skipped++
			}
		}
		// 本来源生效的百分比行落在哪些位上（成对写的判定）：无条件行、条件成立的常量行
		// 与延后的百分比行都算，条件不成立的不算。
		pctSlots := map[attrdef.Slot]bool{}
		for slot := range m.pct {
			pctSlots[slot] = true
		}
		for _, row := range late {
			if row.Mode == modifypack.ModePercent {
				if ref, ok := attrdef.Resolve(row.Prop); ok {
					pctSlots[ref.Def.Slot] = true
				}
			}
		}
		// paired 这条百分比行是成对写的一半：同一来源在该属性的另一位上也写了百分比。
		paired := func(def *attrdef.Def) bool {
			other := addSlotOf(def)
			if isAddSlot(def) {
				other = xSlotOf(def)
			}
			return other != attrdef.NoSlot && pctSlots[other]
		}
		for _, row := range late {
			pair := false
			if row.Mode == modifypack.ModePercent {
				if ref, ok := attrdef.Resolve(row.Prop); ok {
					pair = paired(ref.Def)
				}
			}
			deferred = append(deferred, deferredRow{src: id, row: row, pair: pair})
		}
		for slot, v := range m.flat {
			flat[slot] += v
			sn.addPart(id, slot, v)
		}
		for slot, v := range m.pct {
			if def, ok := attrdef.BySlot(slot); ok && paired(def) {
				pctSelf[slot] += v
			} else {
				pctTotal[slot] += v
			}
			pctSrc[slot] = append(pctSrc[slot], id)
		}
	}

	// derived 推导分量表（第 4 步填）。
	derived := map[attrdef.Slot]float64{}

	// flatOf 一个槽不考虑百分比时的直加部分：白板＋推导＋直加行（加成位没有白板与推导）。
	flatOf := func(slot attrdef.Slot) float64 { return flat[slot] + derived[slot] + white[slot] }

	// percentBase 单写百分比行的基数：该属性 X 位与 XAdd 位直加部分的和。没有加成位的
	// 属性、没有对应 X 位的孤立加成位（StiDamageAdd）就是它自己。
	percentBase := func(def *attrdef.Def) float64 {
		total := flatOf(def.Slot)
		if isAddSlot(def) {
			return total + flatOf(xSlotOf(def))
		}
		if a := addSlotOf(def); a != attrdef.NoSlot {
			return total + flatOf(a)
		}
		return total
	}

	// compose 把一个槽的合成值写进快照。可重入——延后行求值后对触达的槽再调一次。
	//
	// 槽值＝直加部分＋直加部分 × Pself/100＋总量 × Ptotal/100：
	//
	//	单写加成位 PhyDefAdd,80,1（「防御提升 80%」：外防总量的 80% 进绿字）
	//	          RunSpeedAdd,-70,1（官服格挡帧 RunSpeedAdd=-2.73＝3.9 × −70%）
	//	单写 X 位 PhyDef,-50,1（外防总量的 −50% 进黄字）
	//	成对写     [96742] 血量减少10%＝MaxHP,-10,1 ＋ MaxHPAdd,-10,1 → 黄字绿字各 ×0.9，合计 −10%
	//
	// 基数只取直加部分，X 位与加成位之间没有先后依赖。
	compose := func(slot attrdef.Slot) {
		def, ok := attrdef.BySlot(slot)
		if !ok {
			return
		}
		if p := pctSelf[slot] + pctTotal[slot]; p != 0 {
			for _, id := range pctSrc[slot] {
				sn.addPart(id, slot, 0) // 百分比行贡献到的位：记 0 值分量，下发面据此补位
			}
		}
		own := flatOf(slot)
		sn.slots[slot] = finalize(def, own+own*pctSelf[slot]/100+percentBase(def)*pctTotal[slot]/100)
	}

	// 3. 五维：X 位＝白板＋写在 X 名下的行，加成位＝包分量；总量＝两位之和。
	for _, dim := range fiveDims {
		xDef, xOK := attrdef.Default().ByName(dim.name)
		aDef, aOK := attrdef.Default().ByName(dim.name + addSuffix)
		if !xOK || !aOK {
			continue
		}
		compose(xDef.Slot)
		compose(aDef.Slot)
		dim.set(&sn.five, sn.slots[xDef.Slot]+sn.slots[aDef.Slot])
	}

	// 4. 五维推导（attrdef.Derivations）：推导分量进目标的 X 槽；推导的输入是
	//    五维总量。推导分量自身取整（MaxHP 的白板 70 取 rolestate，不在这里）。
	for _, d := range attrdef.Derivations() {
		if def, ok := attrdef.Default().ByName(d.Target); ok {
			derived[def.Slot] = d.Eval(sn.five) - d.Const
		}
	}

	// 5. 逐槽合成：白板项、有贡献的槽、推导目标及其加成位。百分比行的基数只取直加
	//    部分，X 位与加成位互不依赖，次序无关（仍按先 X 位后加成位走，读起来与两位的
	//    定义一致）。
	seen := map[attrdef.Slot]bool{}
	for _, group := range []map[attrdef.Slot]float64{white, flat, pctSelf, pctTotal, derived} {
		for slot := range group {
			seen[slot] = true
		}
	}
	for slot := range derived {
		if def, ok := attrdef.BySlot(slot); ok {
			if a := addSlotOf(def); a != attrdef.NoSlot {
				seen[a] = true
			}
		}
	}
	for pass := 0; pass < 2; pass++ {
		for slot := range seen {
			if def, ok := attrdef.BySlot(slot); ok && isAddSlot(def) == (pass == 1) {
				compose(slot)
			}
		}
	}

	// 6. 延后行求值：自身属性取第 3–5 步合成的值；求值结果进各自的槽后重新
	// 合成触达的槽（X 位在前）。流水线是线性的——延后行落在五维槽上时不回推
	// 五维总量与推导（现网没有这种行；出现即 K21 的求值次序问题）。
	touched := map[attrdef.Slot]bool{}
	for _, item := range deferred {
		row := item.row
		ref, ok := attrdef.Resolve(row.Prop)
		if !ok {
			sn.stats.Skipped++
			continue
		}
		slot := ref.Def.Slot
		var v float64
		switch {
		case row.Cond != "" && (eval == nil || eval.Cond == nil || !eval.Cond(row.Cond)):
			sn.stats.Deferred++
			continue
		case row.Expr != nil:
			if eval == nil || !eval.Expr || selfReferencing(row) {
				sn.stats.Deferred++
				continue
			}
			v = row.Expr.Eval(sn.Slot)
		case row.Mode == modifypack.ModeFormula:
			if eval == nil || eval.Formula == nil {
				sn.stats.Deferred++
				continue
			}
			value, ok := eval.Formula(strconv.FormatInt(int64(row.Value), 10), sn.Slot)
			if !ok {
				sn.stats.Deferred++
				continue
			}
			v = value
		default:
			v = row.Value // 常量值的条件行已在第 2 步归位；万一走到这里也按 mode 落位
		}
		if row.Mode == modifypack.ModePercent {
			if item.pair {
				pctSelf[slot] += v
			} else {
				pctTotal[slot] += v
			}
			pctSrc[slot] = append(pctSrc[slot], item.src)
		} else {
			flat[slot] += v
			sn.addPart(item.src, slot, v)
		}
		touched[slot] = true
	}
	// 触达的槽重算；对面的位也要重算——单写百分比行的基数是两位直加部分的和，延后行
	// 落在任一位上，对面有百分比行时结果跟着变（对面的位本来就什么都没有就不用管）。
	for slot := range touched {
		compose(slot)
		def, ok := attrdef.BySlot(slot)
		if !ok {
			continue
		}
		other := addSlotOf(def)
		if isAddSlot(def) {
			other = xSlotOf(def)
		}
		if other != attrdef.NoSlot && (seen[other] || touched[other]) {
			compose(other)
		}
	}
	for slot, v := range pctSelf {
		pctTotal[slot] += v
	}
	sn.pct = pctTotal
	return sn
}

// selfReferencing 值表达式行是否引用了自己目标槽（StrAdd = Str$ + StrAdd$ × 2%）。
// 这种行取求值前还是求值后的累计值未定（设计书 K21），不求值。
func selfReferencing(row modifypack.Row) bool {
	target, ok := attrdef.Resolve(row.Prop)
	if !ok {
		return false
	}
	for _, name := range row.Expr.Refs {
		if ref, ok := attrdef.Resolve(name); ok && ref.Def.Slot == target.Def.Slot {
			return true
		}
	}
	return false
}

// addPart 记某来源对某槽的直加分量（取整前）。
func (sn *Snapshot) addPart(id SourceID, slot attrdef.Slot, v float64) {
	part, ok := sn.parts[id]
	if !ok {
		part = map[attrdef.Slot]float64{}
		sn.parts[id] = part
	}
	part[slot] += v
}

// Slot 某属性名的槽值——X 名给 X 位，XAdd 名给加成位（别名、大小写变体与
// 「行写 X 而表里只有 XAdd」照 attrdef.Resolve 的口径）。没有的槽为 0。
func (sn *Snapshot) Slot(name string) float64 {
	if sn == nil {
		return 0
	}
	slot := slotOf(name)
	if slot == attrdef.NoSlot {
		return 0
	}
	return sn.slots[slot]
}

// X 某属性 X 位的值（白板＋五维推导＋直写行）。
func (sn *Snapshot) X(name string) float64 { return sn.Slot(name) }

// Add 某属性加成位（XAdd）的值（包分量）。没有加成位的属性为 0。
func (sn *Snapshot) Add(name string) float64 { return sn.Slot(name + addSuffix) }

// Total 某属性的总量＝X 位＋加成位。战斗消费一律读总量。
func (sn *Snapshot) Total(name string) float64 { return sn.X(name) + sn.Add(name) }

// Five 五维总量（推导的输入）。
func (sn *Snapshot) Five() attrdef.Five {
	if sn == nil {
		return attrdef.Five{}
	}
	return sn.five
}

// Names 快照里值非 0 的协议属性名（协议表序）——X 名与 XAdd 名各算一项。
func (sn *Snapshot) Names() []string {
	var out []string
	sn.Each(func(def *attrdef.Def, value float64) {
		if value != 0 {
			out = append(out, def.Name)
		}
	})
	return out
}

// Each 遍历快照的全部协议槽（协议表序，含 0 值：五维十槽、白板项、推导目标
// 及其加成位、有贡献的槽）。内部属性不在此列（见 EachInternal）。
func (sn *Snapshot) Each(visit func(def *attrdef.Def, value float64)) {
	if sn == nil {
		return
	}
	for _, def := range sn.defs(false) {
		visit(def, sn.slots[def.Slot])
	}
}

// EachInternal 遍历有贡献的内部属性槽（登记序）。
func (sn *Snapshot) EachInternal(visit func(def *attrdef.Def, value float64)) {
	if sn == nil {
		return
	}
	for _, def := range sn.defs(true) {
		visit(def, sn.slots[def.Slot])
	}
}

// defs 快照已知槽的定义，按槽号排序（协议槽即协议表序）。
func (sn *Snapshot) defs(internal bool) []*attrdef.Def {
	var out []*attrdef.Def
	for slot := range sn.slots {
		if def, ok := attrdef.BySlot(slot); ok && def.Internal == internal {
			out = append(out, def)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Slot < out[j].Slot })
	return out
}

// Sources 参与聚合的来源（首见序）。
func (sn *Snapshot) Sources() []SourceID {
	if sn == nil {
		return nil
	}
	return append([]SourceID(nil), sn.sources...)
}

// Part 某来源对某属性的直加分量（取整前；不含推导与白板）。
func (sn *Snapshot) Part(id SourceID, name string) (float64, bool) {
	if sn == nil {
		return 0, false
	}
	part, ok := sn.parts[id]
	if !ok {
		return 0, false
	}
	slot := slotOf(name)
	if slot == attrdef.NoSlot {
		return 0, false
	}
	v, ok := part[slot]
	return v, ok
}

// Percent 写在某属性位上的百分比行之和（百分数；单写与成对写都算在内，X 位与加成位
// 各算各的）。单写行给该位加「总量 × Percent/100」，成对写给该位加「该位直加部分 ×
// Percent/100」——合成式见包注释。
func (sn *Snapshot) Percent(name string) float64 {
	if sn == nil {
		return 0
	}
	slot := slotOf(name)
	if slot == attrdef.NoSlot {
		return 0
	}
	return sn.pct[slot]
}

// EachPart 遍历某来源的全部直加分量（协议表序）。
func (sn *Snapshot) EachPart(id SourceID, visit func(def *attrdef.Def, value float64)) {
	if sn == nil {
		return
	}
	part, ok := sn.parts[id]
	if !ok {
		return
	}
	var defs []*attrdef.Def
	for slot := range part {
		if def, ok := attrdef.BySlot(slot); ok && !def.Internal {
			defs = append(defs, def)
		}
	}
	sort.Slice(defs, func(i, j int) bool { return defs[i].Slot < defs[j].Slot })
	for _, def := range defs {
		visit(def, part[def.Slot])
	}
}

// Stats 聚合计数。
func (sn *Snapshot) Stats() Stats {
	if sn == nil {
		return Stats{}
	}
	return sn.stats
}

// Change 一个槽的新值（两份快照之间值变了的位）。
type Change struct {
	Name  string
	Value float64
}

// Diff 两份快照之间变化的协议槽（协议表序）。值相同的位不出；0 值的变化照常
// 出（官服脱掉布衣推 PhyDef=0）。运行时按它推变化的位：prev 是客户端认定
// 的那一份（上次整推或上次 diff 之后），cur 是现在的。
func Diff(prev, cur *Snapshot) []Change {
	type pair struct {
		def           *attrdef.Def
		before, after float64
	}
	seen := map[attrdef.Slot]*pair{}
	collect := func(sn *Snapshot, after bool) {
		if sn == nil {
			return
		}
		for slot := range sn.slots {
			p, ok := seen[slot]
			if !ok {
				def, known := attrdef.BySlot(slot)
				if !known || def.Internal {
					continue
				}
				p = &pair{def: def}
				seen[slot] = p
			}
			if after {
				p.after = sn.slots[slot]
			} else {
				p.before = sn.slots[slot]
			}
		}
	}
	collect(prev, false)
	collect(cur, true)
	out := make([]Change, 0, len(seen))
	for _, p := range seen {
		if p.before != p.after {
			out = append(out, Change{Name: p.def.Name, Value: p.after})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return slotOf(out[i].Name) < slotOf(out[j].Name)
	})
	return out
}

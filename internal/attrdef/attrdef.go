// Package attrdef 属性定义：属性名 → 槽号的解析，以及属性的单位与白板初值。
//
// 属性名与槽号的权威是官服协议表（clientdata.OfficialProtocolEntries，2433
// 行）。属性包（modifypack）里写的属性名除此之外还有几类，Resolve 依次尝试：
//
//	精确命中协议表             → 协议槽
//	仅大小写不同               → 协议槽（小写回退，仅唯一匹配才认）
//	别名表（拼写变体、旧写法）  → 协议槽
//	行写 X 而协议表只有 XAdd   → 落 XAdd 槽
//	内部属性登记表             → 内部槽（不占协议号、不下发）
//
// 都不中即未解析，调用方跳过并打点。另有一类行数不少、语义基本清楚但对应
// 关系只是从包注释推出来的旧名（PhyParryAdd、MagicDefAdd 等），登记在
// pending.go：Resolve 同样不认，ResolvePending 才给出候选槽，是否采信由调用方定。
//
// 形近不同义的名字不会被按字形映射：PhyParryAdd 的包注释是「外功招架提升」，
// 字形最近的 AIPhyParryAdd 却是招架忽视。
//
// 设计书：docs/combat/临时属性系统设计书.md §2.3–2.4、§九-C K9。
package attrdef

import (
	"fmt"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
)

// Slot 槽号。协议属性＝官服协议表的属性号；内部属性从 InternalBase 起。
type Slot uint32

const (
	// InternalBase 服务端内部属性的槽号起点。
	InternalBase Slot = 0x10000
	// NoSlot 未定义。
	NoSlot Slot = 0xFFFFFFFF
)

// Unit 属性值的刻度。
type Unit uint8

const (
	// UnitPoints 点数（默认）。
	UnitPoints Unit = iota
	// UnitRatio 比例小数，1 = 100%（*Mul 族：PhyDamageMul、*ConsumeMul）。
	UnitRatio
	// UnitPercent 百分数，100 = 100%（*Prob / *ProbAdd、*ParryDamRes、*VaDamageAdd）。
	UnitPercent
)

func (u Unit) String() string {
	switch u {
	case UnitRatio:
		return "ratio"
	case UnitPercent:
		return "percent"
	}
	return "points"
}

// Def 一个属性的定义。
type Def struct {
	Slot Slot
	Name string
	// Internal 服务端内部属性：不在协议表里，不占协议号，不下发。
	Internal bool
	// TypeCode 协议线型码（内部属性为 0）。
	TypeCode int
	// Wire 可编码（线型码不是 0 / 6）。
	Wire bool
	// Unit 值的刻度。
	Unit Unit
	// Note 内部属性的语义说明。
	Note string
}

func (d *Def) String() string {
	if d.Internal {
		return fmt.Sprintf("%s(internal#%d)", d.Name, d.Slot-InternalBase)
	}
	return fmt.Sprintf("%s#%d", d.Name, d.Slot)
}

// Via 解析命中的途径。
type Via uint8

const (
	// ViaExact 协议表精确命中。
	ViaExact Via = iota
	// ViaCase 仅大小写不同。
	ViaCase
	// ViaAlias 别名表。
	ViaAlias
	// ViaAddOnly 行写 X 而协议表只有 XAdd，落到 XAdd 槽。
	ViaAddOnly
	// ViaInternal 内部属性登记表。
	ViaInternal
	// ViaPending 待证实的候选映射（只有 ResolvePending 会返回它）。
	ViaPending

	// viaCount 解析途径的个数。
	viaCount
)

func (v Via) String() string {
	switch v {
	case ViaExact:
		return "exact"
	case ViaCase:
		return "case"
	case ViaAlias:
		return "alias"
	case ViaAddOnly:
		return "add-only"
	case ViaInternal:
		return "internal"
	case ViaPending:
		return "pending"
	}
	return fmt.Sprintf("Via(%d)", int(v))
}

// Ref 一次解析的结果。
type Ref struct {
	Def *Def
	Via Via
}

// PendingRef 一条待证实的候选映射：旧名 → 协议槽，附依据。
type PendingRef struct {
	// Def 候选的协议槽。
	Def *Def
	// Note 依据（见 pending.go）。
	Note string
}

// Table 一份属性定义表。零值不可用，用 New 或 Default 取。
type Table struct {
	defs    []*Def          // 协议属性（下标 = 属性号）在前，内部属性在后
	bySlot  map[Slot]*Def   // 全部属性
	byName  map[string]*Def // 协议名、别名、内部名 → 定义
	byLower map[string]*Def // 协议名小写 → 定义；小写重名的键已剔除
	pending map[string]PendingRef
}

// New 按官服协议表、别名表与内部属性登记表建一份定义表。别名表指向协议表
// 里没有的名字、或与已有名字冲突时 panic——那是编码错误，启动即暴露。
func New() *Table {
	t := &Table{
		bySlot:  map[Slot]*Def{},
		byName:  map[string]*Def{},
		byLower: map[string]*Def{},
		pending: map[string]PendingRef{},
	}
	lowerDup := map[string]bool{}
	for _, entry := range clientdata.OfficialProtocolEntries() {
		def := &Def{
			Slot:     Slot(entry.Index),
			Name:     entry.Name,
			TypeCode: entry.TypeCode,
			Wire:     entry.Type != 0,
			Unit:     unitOf(entry.Name),
		}
		t.defs = append(t.defs, def)
		t.bySlot[def.Slot] = def
		if entry.Name == "" || entry.Name == "None" {
			continue
		}
		t.byName[def.Name] = def
		lower := strings.ToLower(def.Name)
		if _, dup := t.byLower[lower]; dup {
			lowerDup[lower] = true
		} else {
			t.byLower[lower] = def
		}
	}
	for lower := range lowerDup {
		delete(t.byLower, lower)
	}
	for alias, target := range aliases {
		def, ok := t.byName[target]
		if !ok || def.Internal {
			panic(fmt.Sprintf("attrdef: 别名 %s 指向协议表里没有的名字 %s", alias, target))
		}
		if _, clash := t.byName[alias]; clash {
			panic(fmt.Sprintf("attrdef: 别名 %s 与已有名字冲突", alias))
		}
		t.byName[alias] = def
	}
	for i, d := range internalDefs {
		def := &Def{
			Slot:     InternalBase + Slot(i),
			Name:     d.name,
			Internal: true,
			Unit:     d.unit,
			Note:     d.note,
		}
		if _, clash := t.byName[def.Name]; clash {
			panic(fmt.Sprintf("attrdef: 内部属性 %s 与已有名字冲突", def.Name))
		}
		t.defs = append(t.defs, def)
		t.bySlot[def.Slot] = def
		t.byName[def.Name] = def
	}
	for name, d := range pendingDefs {
		def, ok := t.byName[d.target]
		if !ok || def.Internal {
			panic(fmt.Sprintf("attrdef: 待证实映射 %s 指向协议表里没有的名字 %s", name, d.target))
		}
		if _, clash := t.byName[name]; clash {
			panic(fmt.Sprintf("attrdef: 待证实映射 %s 与已有名字冲突", name))
		}
		t.pending[name] = PendingRef{Def: def, Note: d.note}
	}
	return t
}

// Default 进程级默认定义表。
func Default() *Table {
	return defaultTable
}

var defaultTable = New()

// Resolve 解析一个属性名（属性包里的写法，或值表达式里的引用名）。
func (t *Table) Resolve(name string) (Ref, bool) {
	name = strings.TrimSpace(name)
	if t == nil || name == "" {
		return Ref{}, false
	}
	if def, via, ok := t.lookup(name); ok {
		return Ref{Def: def, Via: via}, true
	}
	// 行写 X 而协议表只有 XAdd：落到 XAdd 槽。只对协议名做，别名的 Add 变体不猜。
	if def, ok := t.byLower[strings.ToLower(name+"Add")]; ok {
		return Ref{Def: def, Via: ViaAddOnly}, true
	}
	return Ref{}, false
}

func (t *Table) lookup(name string) (*Def, Via, bool) {
	if def, ok := t.byName[name]; ok {
		switch {
		case def.Internal:
			return def, ViaInternal, true
		case def.Name == name:
			return def, ViaExact, true
		case strings.EqualFold(def.Name, name):
			return def, ViaCase, true
		}
		return def, ViaAlias, true
	}
	if def, ok := t.byLower[strings.ToLower(name)]; ok {
		return def, ViaCase, true
	}
	return nil, 0, false
}

// BySlot 按槽号取定义。
func (t *Table) BySlot(slot Slot) (*Def, bool) {
	if t == nil {
		return nil, false
	}
	def, ok := t.bySlot[slot]
	return def, ok
}

// ByName 按名字取定义，不做规则推导（不做 X → XAdd 回退）。
func (t *Table) ByName(name string) (*Def, bool) {
	if t == nil {
		return nil, false
	}
	def, ok := t.byName[strings.TrimSpace(name)]
	return def, ok
}

// ResolvePending 查待证实的候选映射（Resolve 的严格口径不认这些名字）。
func (t *Table) ResolvePending(name string) (PendingRef, bool) {
	if t == nil {
		return PendingRef{}, false
	}
	ref, ok := t.pending[strings.TrimSpace(name)]
	return ref, ok
}

// PendingCount 待证实映射的条数。
func (t *Table) PendingCount() int {
	return len(pendingDefs)
}

// EachPending 遍历待证实的候选映射（名字不定序）。
func (t *Table) EachPending(visit func(name string, ref PendingRef)) {
	if t == nil {
		return
	}
	for name, ref := range t.pending {
		visit(name, ref)
	}
}

// ProtocolCount 协议属性的个数（官服协议表的行数）。
func (t *Table) ProtocolCount() int {
	return len(t.defs) - len(internalDefs)
}

// InternalCount 内部属性的个数。
func (t *Table) InternalCount() int {
	return len(internalDefs)
}

// Each 遍历全部定义：协议属性在前（下标 = 属性号），内部属性在后。
func (t *Table) Each(visit func(*Def)) {
	if t == nil {
		return
	}
	for _, def := range t.defs {
		visit(def)
	}
}

// unitOf 按名字后缀判刻度：*Mul 是比例小数；*Prob / *ProbAdd / *ParryDamRes(Add)
// / *VaDamageAdd 是百分数；其余点数。
func unitOf(name string) Unit {
	switch {
	case strings.HasSuffix(name, "Mul"):
		return UnitRatio
	case strings.HasSuffix(name, "Prob"), strings.HasSuffix(name, "ProbAdd"),
		strings.HasSuffix(name, "ParryDamRes"), strings.HasSuffix(name, "ParryDamResAdd"),
		strings.HasSuffix(name, "VaDamageAdd"):
		return UnitPercent
	}
	return UnitPoints
}

// Resolve 用默认表解析属性名。
func Resolve(name string) (Ref, bool) { return defaultTable.Resolve(name) }

// ResolvePending 用默认表查待证实的候选映射。
func ResolvePending(name string) (PendingRef, bool) { return defaultTable.ResolvePending(name) }

// BySlot 用默认表按槽号取定义。
func BySlot(slot Slot) (*Def, bool) { return defaultTable.BySlot(slot) }

// BaseOf 用默认表取白板初值。
func BaseOf(name string) (Base, bool) { return baseOf(name) }

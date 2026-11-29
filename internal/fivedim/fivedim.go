// Package fivedim 五维主属性（臂力、身法、内息、罡气、体魄）的取值模型。
//
// 五维总量按来源拆成四份，全部来源在一处聚合、一处取值：
//
//	五维[dim] = 基础数值（建号白板 rolestate.Str…）
//	          + 装备     （占位：装备属性未建模，恒 0）
//	          + 内功     （运行内功档行的五维直写 StrAdd…）
//	          + 经脉     （已激活经脉的属性：层属性包 + 珍宝记录；由经脉系统给出）
//
// 口径依据（2026-11-29 客户端 share 树全量核对＋官服抓包逐帧）：
//   - 内功对五维只有档行直写这一处：neigong_varprop 全部 24,054 档都带五个
//     *Add；内功挂的 95,960 个属性包引用与内功常驻 buff 层没有一行落在五维
//     槽。只有运行中的内功给属性（同时只能运行一本），书由调用方传入。
//   - **开通 ≠ 激活**：官服「跳过引导-男」「完整引导-女」两份抓包里，引导开通
//     14 脉（全 1 层）之后推的五维 Add 仍只有坐忘功的 2/3/2/2/2、MaxHPAdd
//     仍是 40；随后只多出一条已激活经脉的包。所以经脉分量只算已激活的经脉。
//   - 经脉分量的算法在本包（MeridianFive：已激活经脉的层属性包＋珍宝记录里
//     落在五维上的行）；internal/jingmai 的经脉系统通过 MeridianSource 把它
//     接进 Compute，没有登记经脉系统时按缺省档目录回退计算。
//
// 本包只管数值。下发口径由调用方定：现行帧把总量发在五维 X 位；官服是 0x0D
// 发基础位、0x10 只推 Add 位——Breakdown 两种取法都给得出（Of(Base) 与
// Add()）。
package fivedim

import (
	"fmt"
	"math"
	"sync/atomic"

	"github.com/lizhanyin/9yin-server-go/internal/attrdef"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// Dim 五维下标，序同官服协议表 487–491。
type Dim int

const (
	Str Dim = iota // 臂力（487）
	Ing            // 内息（488）
	Dex            // 身法（489）
	Spi            // 罡气（490）
	Sta            // 体魄（491）

	// DimCount 五维个数。
	DimCount = 5
)

func (d Dim) String() string {
	switch d {
	case Str:
		return "Str"
	case Ing:
		return "Ing"
	case Dex:
		return "Dex"
	case Spi:
		return "Spi"
	case Sta:
		return "Sta"
	}
	return fmt.Sprintf("Dim(%d)", int(d))
}

// Source 五维的来源。
type Source int

const (
	Base    Source = iota // 基础数值：建号白板（rolestate.Str…）
	Equip                 // 装备：占位，恒 0
	NeiGong               // 内功：运行内功档行的五维直写
	JingMai               // 经脉：已激活经脉的属性（层属性包 + 珍宝记录）

	// SourceCount 来源个数。
	SourceCount = 4
)

func (s Source) String() string {
	switch s {
	case Base:
		return "base"
	case Equip:
		return "equip"
	case NeiGong:
		return "neigong"
	case JingMai:
		return "jingmai"
	}
	return fmt.Sprintf("Source(%d)", int(s))
}

// Values 一组五维数值（下标为 Dim）。累加用浮点，下发前取整。
type Values [DimCount]float64

// Int32 取一维的整数值（四舍五入）。
func (v Values) Int32(dim Dim) int32 {
	return int32(math.Round(v[dim]))
}

// String 诊断输出（协议表序）。
func (v Values) String() string {
	return fmt.Sprintf("Str=%g Ing=%g Dex=%g Spi=%g Sta=%g", v[Str], v[Ing], v[Dex], v[Spi], v[Sta])
}

// JingMaiStat 经脉分量的计数（诊断用）。
type JingMaiStat struct {
	// Applied 已激活且已计入的经脉条数。
	Applied int
	// Missing 已激活但没开通（或目录里没有）的经脉条数。
	Missing int
	// Deferred 落在五维槽、但不是 mode 0 常量行而没计入的行数（百分比 / 公式 /
	// 带条件 / 值表达式 / 倍率槽）。经脉包里现无此类行；出现即说明数据换了
	// 写法，要接对应求值器。
	Deferred int
}

// MeridianSource 经脉系统给五维模型的取值面（internal/jingmai 的 System 实现）。
type MeridianSource interface {
	// Five 已激活经脉给五维的加成。
	Five(state *rolestate.RoleState) (Values, JingMaiStat)
}

var meridianSource atomic.Pointer[MeridianSource]

// SetMeridian 登记经脉系统（宿主装载目录后调用；nil＝撤销，经脉分量按 0）。
func SetMeridian(src MeridianSource) {
	if src == nil {
		meridianSource.Store(nil)
		return
	}
	meridianSource.Store(&src)
}

// Meridian 当前登记的经脉系统（未登记为 nil）。
func Meridian() MeridianSource {
	if p := meridianSource.Load(); p != nil {
		return *p
	}
	return nil
}

// Breakdown 一次聚合的结果：各来源分量，外加计数（诊断用）。
type Breakdown struct {
	parts [SourceCount]Values

	// JingMaiStat 经脉分量的计数。
	JingMaiStat
}

// Of 某一来源的分量。
func (b Breakdown) Of(src Source) Values {
	if src < 0 || src >= SourceCount {
		return Values{}
	}
	return b.parts[src]
}

// Total 总量＝各来源之和。
func (b Breakdown) Total() Values {
	var total Values
	for src := Base; src < SourceCount; src++ {
		for d := 0; d < DimCount; d++ {
			total[d] += b.parts[src][d]
		}
	}
	return total
}

// Add 加成位＝总量 − 基础数值（内功 + 装备 + 经脉）。
func (b Breakdown) Add() Values {
	total := b.Total()
	for d := 0; d < DimCount; d++ {
		total[d] -= b.parts[Base][d]
	}
	return total
}

// LevelRows 「经脉号、层 → 该层属性包的行」的查表回调。
type LevelRows func(staticData, level int32) ([]modifypack.Row, bool)

// PlainRow 属性包的一行是否是 mode 0 的无条件常量行（经脉系统判「能不能直接
// 累加」用）。
func PlainRow(row *modifypack.Row) bool {
	return row.Mode == modifypack.ModeAdd && row.Cond == "" && row.Expr == nil
}

// MeridianFive 已激活经脉给五维的加成——五维经脉分量的唯一算法：
//
//	激活集里每条已开通的经脉，取它当前层的属性包行，落在该维基础位 / 加成位
//	的 mode 0 常量行求和；倍率位、百分比 / 公式 / 带条件 / 值表达式的行不计，
//	计入 Deferred；珍宝记录（plug_record：经脉 → 属性 → 值）落在五维上的同样
//	计入。开通而未激活的经脉一分不给。
//
// rowsOf 由调用方给：经脉系统按目录（层钳进数据上限），没有经脉系统时用
// 缺省档目录。
func MeridianFive(state *rolestate.RoleState, rowsOf LevelRows) (Values, JingMaiStat) {
	var out Values
	stat := JingMaiStat{}
	if state == nil || rowsOf == nil {
		return out, stat
	}
	seen := map[string]bool{}
	add := func(name string, value float64, plain bool) {
		ref, ok := attrdef.Resolve(name)
		if !ok {
			return
		}
		dim, base, addSlot, mul := SlotOfDim(ref.Def.Slot)
		if mul || !plain {
			if base || addSlot || mul {
				stat.Deferred++
			}
			return
		}
		if base || addSlot {
			out[dim] += value
		}
	}
	for _, id := range state.JingMaiState.Active {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		row := meridianRow(state, id)
		if row == nil {
			stat.Missing++
			continue
		}
		staticData := int32(row.StaticData)
		if staticData <= 0 && row.VarPropNo > 100000 {
			staticData = int32((row.VarPropNo - 100000) / 1000)
		}
		if rows, ok := rowsOf(staticData, int32(row.Level)); ok {
			for i := range rows {
				add(rows[i].Prop, rows[i].Value, PlainRow(&rows[i]))
			}
		}
		for i := range state.JingMaiState.Tonics {
			rec := &state.JingMaiState.Tonics[i]
			if rec.JingMai == id {
				add(rec.Prop, float64(rec.Value), true)
			}
		}
		stat.Applied++
	}
	return out, stat
}

func meridianRow(state *rolestate.RoleState, id string) *rolestate.Meridian {
	for i := range state.JingMai {
		if state.JingMai[i].ConfigID == id {
			return &state.JingMai[i]
		}
	}
	return nil
}

// Compute 按存档聚合五维。book 是运行内功（nil＝没有运行内功）。经脉分量
// 取自登记的经脉系统；没登记时按缺省经脉档目录回退计算（没有目录＝0）。
// 纯函数，不改入参。
func Compute(state *rolestate.RoleState, book *rolestate.NeiGongBook) Breakdown {
	var b Breakdown
	if state != nil {
		b.parts[Base] = baseOf(state)
		b.parts[Equip] = equipOf(state)
		if src := Meridian(); src != nil {
			b.parts[JingMai], b.JingMaiStat = src.Five(state)
		} else if cat := Default(); cat != nil {
			b.parts[JingMai], b.JingMaiStat = MeridianFive(state, func(staticData, level int32) ([]modifypack.Row, bool) {
				lv, ok := cat.LevelOf(staticData, level)
				if !ok {
					return nil, false
				}
				return lv.Rows, true
			})
		}
	}
	if book != nil {
		b.parts[NeiGong] = neiGongOf(book)
	}
	return b
}

// baseOf 基础数值：建号白板（ini/CreateRole/RoleBaseProp.xml 的五个属性值，
// 存档 rolestate.Str…）。
func baseOf(state *rolestate.RoleState) Values {
	return Values{
		Str: float64(state.Str),
		Ing: float64(state.Ing),
		Dex: float64(state.Dex),
		Spi: float64(state.Spi),
		Sta: float64(state.Sta),
	}
}

// equipOf 装备对五维的加成——**占位，恒 0**。rolestate.EquipItem 没有属性数据
// （武器 / 防具 / 饰品的五维词条与重铸、打造加成都未建模）。装备系统接入时
// 在这里按 Equips 的 ConfigID 查 share/item/equipment.ini 的直列与属性包求
// 和，签名不变；调用方不用改。
func equipOf(state *rolestate.RoleState) Values {
	return Values{}
}

// neiGongOf 运行内功的分量：档行五维直写（neigong_varprop 的 StrAdd 等，登录
// 装载与升级时由 fssoloworld 按目录刷进书档）。
func neiGongOf(book *rolestate.NeiGongBook) Values {
	return Values{
		Str: float64(book.StrAdd),
		Ing: float64(book.IngAdd),
		Dex: float64(book.DexAdd),
		Spi: float64(book.SpiAdd),
		Sta: float64(book.StaAdd),
	}
}

// 五维三组槽位的协议属性号（下标为 Dim）：加成槽 XAdd、基础槽 X、倍率槽 XMul。
var (
	addSlots  = slotsOf("StrAdd", "IngAdd", "DexAdd", "SpiAdd", "StaAdd")
	baseSlots = slotsOf("Str", "Ing", "Dex", "Spi", "Sta")
	mulSlots  = slotsOf("StrMul", "IngMul", "DexMul", "SpiMul", "StaMul")
)

// slotsOf 五维一组槽位的协议属性号（下标为 Dim）。
func slotsOf(names ...string) [DimCount]attrdef.Slot {
	var out [DimCount]attrdef.Slot
	for d, name := range names {
		def, ok := attrdef.Default().ByName(name)
		if !ok {
			panic("fivedim: 官服协议表里没有五维属性 " + name)
		}
		out[d] = def.Slot
	}
	return out
}

// SlotOfDim 协议槽是否落在五维的某一维上：base / add / mul 指明是基础位 X、
// 加成位 XAdd 还是倍率位 XMul。经脉系统按它判一条属性行是否落在五维上。
func SlotOfDim(slot attrdef.Slot) (dim Dim, base, add, mul bool) {
	for d, s := range addSlots {
		if s == slot {
			return Dim(d), false, true, false
		}
	}
	for d, s := range baseSlots {
		if s == slot {
			return Dim(d), true, false, false
		}
	}
	for d, s := range mulSlots {
		if s == slot {
			return Dim(d), false, false, true
		}
	}
	return 0, false, false, false
}

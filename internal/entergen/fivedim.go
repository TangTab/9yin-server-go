package entergen

// fivedim.go 五维取值面：进场帧与战斗生存态共用的入口。
//
// 数值模型在 internal/fivedim——五维 = 基础数值 + 装备（占位 0）+ 运行内功 +
// 已激活经脉，按来源分量聚合。EffectiveFive（总量）/ BaseFive（基础位）/
// AddFive（加成位）/ Derived* / 登录各帧 / CombatAttributeValues 都从这里取，
// 登录 0x0D、人物数据批、基础属性批与 215 换书、书升级重推不会再各算各的。
//
// 经脉分量来自经脉系统（internal/jingmai；fssoloworld 登录装载后
// fivedim.SetMeridian 登记），没登记时按缺省经脉档目录回退计算。
//
// 下发口径（裁决 Q9，2026-11-29，按官服）：五维发两位——0x0D 物化帧发**基础位**
//（BaseFive：建号白板；装备里直写在 X 名下的行也归这里），0x10 只推**加成位**
//（AddFive：内功 + 装备 + 已激活经脉），16 份官服抓包里没有聚合值帧。总量
//（EffectiveFive）由取值方自己把两位相加：服务端技能脚本是
// nx_query_property(self,"Str") + nx_query_property(self,"StrAdd") 的成对写法，
// 伤害公式成对引用 MeleePower / MeleePowerAdd——所以战斗侧不受下发位影响。

import (
	"github.com/lizhanyin/9yin-server-go/internal/fivedim"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// RunningBook 运行内功书：CurNeiGong 匹配；未设或查无回退首本；没有书＝零书
// （ConfigID 为空）。
func RunningBook(state rolestate.RoleState) rolestate.NeiGongBook {
	if len(state.NeiGong) == 0 {
		return rolestate.NeiGongBook{}
	}
	book := state.NeiGong[0]
	for i := range state.NeiGong {
		if state.NeiGong[i].ConfigID == state.CurNeiGong {
			book = state.NeiGong[i]
			break
		}
	}
	return book
}

// FiveDim 玩家五维聚合（各来源分量 + 总量）。book 传运行书（RunningBook）。
func FiveDim(state rolestate.RoleState, book rolestate.NeiGongBook) fivedim.Breakdown {
	return fivedim.Compute(&state, &book)
}

// BaseFive 五维基础位：0x0D 物化帧与基础属性批的五维 X 位（Str 等）——面板快照
// 的读数，与 0x10 推的加成位（AddFive）同源。
func BaseFive(state rolestate.RoleState, book rolestate.NeiGongBook) (str, sta, dex, ing, spi int32) {
	sn := PanelOf(state, book).Snapshot()
	return int32(sn.X("Str")), int32(sn.X("Sta")), int32(sn.X("Dex")), int32(sn.X("Ing")), int32(sn.X("Spi"))
}

// AddFive 五维加成位：0x10 推的五维 XAdd 位（StrAdd 等）——运行书档行直写、内功
// 常驻 buff 层落在五维上的行、已激活经脉；面板快照的读数。
func AddFive(state rolestate.RoleState, book rolestate.NeiGongBook) (str, sta, dex, ing, spi int32) {
	sn := PanelOf(state, book).Snapshot()
	return int32(sn.Add("Str")), int32(sn.Add("Sta")), int32(sn.Add("Dex")), int32(sn.Add("Ing")), int32(sn.Add("Spi"))
}

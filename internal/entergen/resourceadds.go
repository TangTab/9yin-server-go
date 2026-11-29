package entergen

import (
	"github.com/lizhanyin/9yin-server-go/internal/fivedim"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// resourceadds.go 资源四件的两位取值（panel.go 统一面板的薄封装）。
//
// 分层口径（官服 16 份抓包逐号坐实，panel.go 文件头）：
//
//	MaxHP    X 位 = 70 + 2·Str + 7·Sta        MaxHPAdd    XAdd 位 = 书包分量 + 经脉
//	MaxMP    X 位 = 40 + 4·Ing + 1·Spi        MaxMPAdd    XAdd 位 = 书包分量 + 经脉
//	MinMagicDef X 位 = round(0.2·Spi)         MinMagicDefAdd XAdd 位 = 书包分量 + 经脉
//	                                      MaxParryAdd XAdd 位 = 书包分量 + 经脉
//
// 五维 = 基础数值 + 装备（占位 0）+ 运行内功档行 varprop Add + 已激活经脉
//（internal/fivedim，EffectiveFive 取总量）。总量 = X + XAdd——登录 0x0D/0x10、
// 战斗生存态上限（ensureLiveLocked/playerMaxMP）、215 换书与经脉激活共用这一
// 取值面，客户端显示的总量才与服务端消耗/恢复用的总上限一致。
//
// 旧口径把五维推导（2·Str + 7·Sta 等）算在 Add 位（建角归纳 §3.2「MaxHPAdd =
// 2·Str + 7·Sta + 书分量」、所谓 52626 帧 2207 = 577 + 1630）已被官服帧证伪：
// 推导在 X 位，XAdd 位从来不含推导（取证文档 §三）。2026-11-29 真机裁决同口径。

// 五维→资源系数（保留给测试与文档引用；下发取值走 panel.go 的 attrdef 推导表）。
const (
	attrHPPerStr int32 = 2
	attrHPPerSta int32 = 7
	attrMPPerIng int32 = 4
	attrMPPerSpi int32 = 1
)

// ResourceAdds 资源四件的 XAdd 位（包分量：运行内功书 + 已激活经脉）。
type ResourceAdds struct {
	MaxHPAdd       int32
	MaxMPAdd       int32
	MaxParryAdd    int32
	MinMagicDefAdd int32
}

// EffectiveFive 线上五维总值（基础数值 + 装备占位 + 运行书 + 已激活经脉——
// internal/fivedim 模型，FiveDim 的总量；登录帧、战斗生存态、站立回复速率的
// 同一取值面）。
func EffectiveFive(state rolestate.RoleState, book rolestate.NeiGongBook) (str, sta, dex, ing, spi int32) {
	total := FiveDim(state, book).Total()
	return total.Int32(fivedim.Str), total.Int32(fivedim.Sta), total.Int32(fivedim.Dex),
		total.Int32(fivedim.Ing), total.Int32(fivedim.Spi)
}

// DerivedResourceAdds 资源四件的 XAdd 位（vitalBook 同口径选书；零书包分量为 0）。
func DerivedResourceAdds(state rolestate.RoleState, book rolestate.NeiGongBook) ResourceAdds {
	p := PanelOf(state, book)
	return ResourceAdds{
		MaxHPAdd:       p.Add("MaxHPAdd"),
		MaxMPAdd:       p.Add("MaxMPAdd"),
		MaxParryAdd:    p.Add("MaxParryAdd"),
		MinMagicDefAdd: p.Add("MinMagicDefAdd"),
	}
}

// HPRegenPerSecond / MPRegenPerSecond 站立回复速率（官方逐点表：体魄
// 每 5 秒 +0.07 生命、罡气每 5 秒 +0.2 蓝 → 每秒小数速率，服务端小数
// 累积进整数；面板 Add 列 round 同源公式，两端同速）。
func HPRegenPerSecond(sta int32) float64 { return float64(sta) * 7 / 500 }
func MPRegenPerSecond(spi int32) float64 { return float64(spi) / 25 }

// DerivedMaxHP/MP 总上限（X 位 + XAdd 位）——战斗生存态与帧内 HP/MP 满值
// 口径共用。
func DerivedMaxHP(state rolestate.RoleState, book rolestate.NeiGongBook) int32 {
	p := PanelOf(state, book)
	return p.X("MaxHP") + p.Add("MaxHPAdd")
}

func DerivedMaxMP(state rolestate.RoleState, book rolestate.NeiGongBook) int32 {
	p := PanelOf(state, book)
	return p.X("MaxMP") + p.Add("MaxMPAdd")
}

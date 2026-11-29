// derive.go 五维 → 各槽推导分量的官方公式。
//
// 官服把属性分两位下发：X 位 = 白板 + 五维推导，XAdd 位 = 各来源包分量。
// 本表是「五维推导」这一半，系数全部由官服 0x10 登录段坐实——四个号
// （纯新号、两个授了坐忘功的号、一个五维加成上百的大号）逐个精确命中，
// 锚点见 derive_test.go。
//
// 五维总量 = 基础位（0x0D，白板 3）+ 加成位（0x10 的 *Add）。取整是四舍五入
// （体魄 7 → 封劲 4、罡气 3 → 内防 1）。
//
// MaxParry、HPUpSpeed、MPUpSpeed、MaxSP 这些槽官服帧里的值不随五维线性
// 变化，推导规则未明，不在本表。
package attrdef

import "math"

// Five 五维总量。
type Five struct {
	Str, Ing, Dex, Spi, Sta float64
}

// Derivation 一条推导公式。
type Derivation struct {
	// Target 目标槽的属性名。
	Target string
	// Const 白板常数（推导之外固定加在 X 位的量）。
	Const float64
	// Coef 五维系数。
	Coef Five
	// Integer 结果取整（整型槽）。
	Integer bool
}

var derivations = []Derivation{
	{Target: "MaxHP", Const: 70, Coef: Five{Str: 2, Sta: 7}, Integer: true},
	{Target: "MaxMP", Const: 40, Coef: Five{Ing: 4, Spi: 1}, Integer: true},
	{Target: "MeleePower", Coef: Five{Str: 1}, Integer: true},
	{Target: "ShotPower", Coef: Five{Dex: 1}, Integer: true},
	{Target: "MagicPower", Coef: Five{Ing: 1}, Integer: true},
	{Target: "PhyHit", Coef: Five{Dex: 1}, Integer: true},
	{Target: "MagicHit", Coef: Five{Spi: 1}, Integer: true},
	{Target: "Dodge", Coef: Five{Dex: 1}, Integer: true},
	{Target: "PhyVa", Coef: Five{Str: 1}, Integer: true},
	{Target: "MagicVa", Coef: Five{Spi: 1}, Integer: true},
	{Target: "VaDef", Coef: Five{Sta: 0.5}, Integer: true},
	{Target: "MinMagicDef", Coef: Five{Spi: 0.2}, Integer: true},
}

var derivationByTarget = func() map[string]Derivation {
	m := make(map[string]Derivation, len(derivations))
	for _, d := range derivations {
		m[d.Target] = d
	}
	return m
}()

// DerivationOf 目标槽的推导公式；没有推导的槽 ok=false。
func DerivationOf(target string) (Derivation, bool) {
	d, ok := derivationByTarget[target]
	return d, ok
}

// Derivations 全部推导公式。
func Derivations() []Derivation {
	return derivations
}

// Eval 按五维总量算 X 位的值：白板常数 + 推导分量。
func (d Derivation) Eval(five Five) float64 {
	value := d.Const + d.Coef.Str*five.Str + d.Coef.Ing*five.Ing + d.Coef.Dex*five.Dex + d.Coef.Spi*five.Spi + d.Coef.Sta*five.Sta
	if d.Integer {
		return math.Round(value)
	}
	return value
}

// Derived 用默认表按五维总量算某槽 X 位的值（白板 + 推导）。
func Derived(target string, five Five) (float64, bool) {
	d, ok := DerivationOf(target)
	if !ok {
		return 0, false
	}
	return d.Eval(five), true
}

package script

// formula_rounding_test.go 结算取整的浮点噪声保护：匹配乘区 1.16 / 1.2 在二进制里略小于
// 真值，整数原值乘上去会落在整数下沿（100 × 1.16＝115.99999999999993、50 × 1.2＝
// 59.99999999999999），Lua settle 取整前先把这一丁点拢回去（2026-12-02 审查）。

import (
	"testing"
)

func TestSettleRoundingAtIntegerBoundaries(t *testing.T) {
	engine := m5Engine(t)
	for _, tc := range []struct {
		name string
		raw  float64
		crit bool
		fill func(ctx *HitContext)
		want float64
	}{
		{"100 × 匹配 1.16", 100, false, func(c *HitContext) { c.MatchBonus = 0.16 }, 116},
		{"25 × 匹配 1.16", 25, false, func(c *HitContext) { c.MatchBonus = 0.16 }, 29},
		{"75 × 匹配 1.16", 75, false, func(c *HitContext) { c.MatchBonus = 0.16 }, 87},
		{"50 × 匹配 1.2", 50, false, func(c *HitContext) { c.MatchBonus = 0.2 }, 60},
		{"25 × 倍率 1.2", 25, false, func(c *HitContext) { c.DamageMul = 1.2 }, 30},
		{"75 × 倍率 1.2", 75, false, func(c *HitContext) { c.DamageMul = 1.2 }, 90},
		{"整数下沿之外照常向下取整", 33, false, func(c *HitContext) { c.MatchBonus = 0.16 }, 38},
		{"暴击段同受保护：50 × 1.2 × 2", 50, true, func(c *HitContext) { c.MatchBonus = 0.2 }, 120},
	} {
		if got := groupHit(engine, tc.raw, tc.crit, tc.fill); got.Damage != tc.want {
			t.Errorf("%s：伤害 = %g, want %g", tc.name, got.Damage, tc.want)
		}
	}
}

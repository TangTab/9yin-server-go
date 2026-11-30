package script

// formula_groups_test.go 结算管线的分组部件（设计书 §3.6.3，M5 第二批）：招式加成、
// 伤害倍率、匹配乘区在防御减免之前；兵录 / 娃娃在暴击之外、防御之后；对手最终减伤
// 在最末。锚点出自攻略 docs/guides/attributes-beginner-guide.md §十八的两个实例（木桩
// 2160 / 6208、PVP 2802 / 5753）——防御曲线维持对数，实例二的减免按本曲线重算。

import (
	"math"
	"strconv"
	"testing"
)

// settleRef 管线的 Go 参照（与 Lua settle 同次序同运算，用来算期望值）。
func settleRef(raw, additive, mul, match, flat, defense, pierce, dmgRed, critMul, post, dollAdd, dollReduce, final float64, crit, parry bool) float64 {
	m := mul * (1 + match)
	pre := raw*(1+additive)*m + flat*m
	pre *= 1 - reduction(defense-pierce)
	pre *= 1 - dmgRed
	damage := math.Floor(pre)
	if crit {
		damage = math.Floor(damage * critMul)
	}
	damage = math.Floor(damage + post + math.Max(0, dollAdd-dollReduce))
	damage = math.Floor(damage * (1 - final))
	if parry {
		damage = math.Floor(damage * 0.10)
	}
	if damage < 1 {
		damage = 1
	}
	return damage
}

// groupHit 原值＝P1 的公式，必中；crit 时第 2 个掷值压到 0（暴击率 ≥ 5%）。
func groupHit(engine *Engine, raw float64, crit bool, fill func(ctx *HitContext)) HitResult {
	ctx := HitContext{FormulaID: 900001, Params: []string{strconv.FormatFloat(raw, 'f', -1, 64)},
		Attacker: map[string]float64{}, Target: map[string]float64{}, Rand: []float64{0.99, 0.99}}
	if crit {
		ctx.Rand[1] = 0.0
	}
	if fill != nil {
		fill(&ctx)
	}
	return engine.CalcHit(ctx)
}

func TestGroupedPipeline(t *testing.T) {
	engine := m5Engine(t)
	for _, tc := range []struct {
		name string
		fill func(ctx *HitContext)
		want float64
	}{
		{"招式直加行进加法组", func(c *HitContext) { c.AdditiveBonus = 0.3 }, 1300},
		{"两行直加先求和", func(c *HitContext) { c.AdditiveBonus = 0.4 }, 1400},
		{"伤害倍率", func(c *HitContext) { c.DamageMul = 1.5 }, 1500},
		{"加法组 × 倍率", func(c *HitContext) { c.AdditiveBonus, c.DamageMul = 0.3, 1.5 }, 1950},
		{"匹配乘区 +25%", func(c *HitContext) { c.MatchBonus = 0.25 }, 1250},
		{"倍率 × 匹配", func(c *HitContext) { c.DamageMul, c.MatchBonus = 1.5, 0.25 }, 1875},
		{"平加只吃倍率不吃加法组", func(c *HitContext) { c.AdditiveBonus, c.DamageMul, c.FlatDamage = 1, 2, 100 }, 4200},
		{"倍率在防御减免之内", func(c *HitContext) { c.DamageMul, c.Defense = 2, 5000 },
			settleRef(1000, 0, 2, 0, 0, 5000, 0, 0, 1, 0, 0, 0, 0, false, false)},
		{"减伤在防御之后、取整之前", func(c *HitContext) { c.DamageReduction = 0.5 }, 500},
		{"兵录在防御之后、暴击之外", func(c *HitContext) { c.PostDefenseAdd = 100 }, 1100},
		{"兵录分摊出小数时取整", func(c *HitContext) { c.PostDefenseAdd = 2.5 }, 1002},
		{"娃娃与抵消取差", func(c *HitContext) { c.DollAdd, c.DollReduce = 210, 126 }, 1084},
		{"抵消过头不为负", func(c *HitContext) { c.DollAdd, c.DollReduce = 50, 300 }, 1000},
		{"对手最终减伤在平加之后", func(c *HitContext) { c.PostDefenseAdd, c.FinalReduction = 400, 0.5 }, 700},
		{"招架在最后", func(c *HitContext) { c.PostDefenseAdd, c.Parrying = 100, true }, 110},
	} {
		if got := groupHit(engine, 1000, false, tc.fill); got.Damage != tc.want {
			t.Errorf("%s：1000 → %g, want %g", tc.name, got.Damage, tc.want)
		}
	}
	// 暴击只乘防御前那一段：兵录 / 娃娃 / 最终减伤不吃暴伤倍率。
	if got := groupHit(engine, 1000, true, func(c *HitContext) { c.PostDefenseAdd, c.DollAdd = 100, 50 }); got.Damage != 2150 {
		t.Errorf("暴击 ×2：兵录 100 娃娃 50 → %g, want 2150（不是 2300）", got.Damage)
	}
	if got := groupHit(engine, 1000, true, func(c *HitContext) { c.AdditiveBonus = 0.3; c.CritDamageBonus = 0.5 }); got.Damage != 3250 {
		t.Errorf("暴击 2.5 × 加法组 1.3：1000 → %g, want 3250", got.Damage)
	}
}

// TestGuideInstances 攻略 §十八 两个实例按分组管线复算（原值 / 加法组 / 倍率 / 平加 /
// 兵录 / 娃娃按原文代入；防御减免维持对数曲线，实例二的 25% 按本曲线重算）。
//
// 实例一（木桩，段数 4）：黄 571＋红 627 是整招的面板，公式原值已 ÷ 段数＝299.5；
// 批注等 1＋0.1＋1＋2、内功属性 ×1.2、天游 ×1.3、粉每击 50、兵录 454/4、娃娃 210/4
// → 每击 ≈ 2160；暴伤倍率 2＋0.75＋0.14×2 → ≈ 6208（本管线先取整再暴击，少几点）。
//
// 实例二（PVP，段数 1）：黄 720＋红 741、1＋0.3＋0.1＋0.3、×1.2×1.3、粉 250、外防
// 10000 破防 5668、忽视净 +5%、兵录 454、娃娃 210 抵消 126、对手最终减伤 25%；暴伤
// 倍率 2＋0.15×5＋0.14×2−0.16×5＝2.23。
func TestGuideInstances(t *testing.T) {
	engine := m5Engine(t)
	instance1 := func(c *HitContext) {
		c.AdditiveBonus, c.DamageMul, c.FlatDamage = 3.1, 1.2*1.3, 50
		c.PostDefenseAdd, c.DollAdd = 454.0/4, 210.0/4
	}
	if got, want := groupHit(engine, (571+627)/4.0, false, instance1),
		settleRef(299.5, 3.1, 1.56, 0, 50, 0, 0, 0, 1, 113.5, 52.5, 0, 0, false, false); got.Damage != want || math.Abs(got.Damage-2160) > 1 {
		t.Errorf("实例一 平伤：→ %g, want %g（原文 ≈ 2160）", got.Damage, want)
	}
	critMul := 1 + (1 + 0.75 + 0.14*2)
	if got, want := groupHit(engine, 299.5, true, func(c *HitContext) {
		instance1(c)
		c.CritDamageBonus = 0.75 + 0.14*2
	}), settleRef(299.5, 3.1, 1.56, 0, 50, 0, 0, 0, critMul, 113.5, 52.5, 0, 0, true, false); got.Damage != want {
		t.Errorf("实例一 暴伤：→ %g, want %g（原文 ≈ 6208）", got.Damage, want)
	}
	instance2 := func(c *HitContext) {
		c.AdditiveBonus, c.DamageMul, c.FlatDamage = 0.7, 1.2*1.3, 250
		c.Defense, c.Pierce, c.DamageReduction = 10000, 5668, -0.05
		c.PostDefenseAdd, c.DollAdd, c.DollReduce, c.FinalReduction = 454, 210, 126, 0.25
	}
	if got, want := groupHit(engine, 720+741, false, instance2),
		settleRef(1461, 0.7, 1.56, 0, 250, 10000, 5668, -0.05, 1, 454, 210, 126, 0.25, false, false); got.Damage != want || got.Damage < 2600 || got.Damage > 2900 {
		t.Errorf("实例二 平伤：→ %g, want %g（原文 2802，双曲线）", got.Damage, want)
	}
	critMul = 1 + (1 + (0.15*5 + 0.14*2) - 0.16*5)
	if got, want := groupHit(engine, 1461, true, func(c *HitContext) {
		instance2(c)
		c.CritDamageBonus, c.CritDamageReduction = 0.15*5+0.14*2, 0.16*5
	}), settleRef(1461, 0.7, 1.56, 0, 250, 10000, 5668, -0.05, critMul, 454, 210, 126, 0.25, true, false); got.Damage != want {
		t.Errorf("实例二 暴伤：→ %g, want %g（原文 5753，双曲线）", got.Damage, want)
	}
}

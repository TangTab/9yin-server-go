package script

// formula_m5_test.go 结算管线的外部加成（设计书 §3.6.2，M5）：暴击倍率（爆伤 / 暴免）、
// 破防（入减伤曲线前扣防御）、命中率 / 闪避率 / 暴击率加成。锚点出自攻略
// docs/guides/attributes-beginner-guide.md §6.3（+49% 爆伤 → 倍率 2.49）与 §九 /
// §十五（对数曲线 2000→15.9%、5000→34.2%；1 破防＝10 外防）。

import (
	"math"
	"strconv"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

// m5Engine 一条「原值＝P1」的公式（900001），结算管线只看外部加成。
func m5Engine(t *testing.T) *Engine {
	t.Helper()
	vm := New(&fakeWorld{objects: map[Handle]*fakeObject{}}, Options{})
	t.Cleanup(vm.Close)
	body, err := skilldata.Transpile("P1")
	if err != nil {
		t.Fatal(err)
	}
	engine := NewEngine(vm, []FormulaSpec{{ID: 900001, Body: body, Params: [12]FormulaParam{{Source: 5}}}})
	if installed, skipped := engine.Installed(); installed != 1 || skipped != 0 {
		t.Fatalf("装载 %d 跳过 %d", installed, skipped)
	}
	return engine
}

// reduction 对数曲线的减伤比例（与 Lua 同式，用来算期望值）。
func reduction(defense float64) float64 {
	if defense <= 0 {
		return 0
	}
	pct := (20*math.Log(defense/100) - 44) / 100
	return math.Max(0, math.Min(0.75, pct))
}

func TestCritMultiplier(t *testing.T) {
	engine := m5Engine(t)
	hit := func(raw float64, bonus, reduction float64) HitResult {
		return engine.CalcHit(HitContext{FormulaID: 900001, Params: []string{strconv.FormatFloat(raw, 'f', -1, 64)},
			Attacker: map[string]float64{}, Target: map[string]float64{},
			CritDamageBonus: bonus, CritDamageReduction: reduction, Rand: []float64{0.99, 0.0}})
	}
	// 攻略 §6.3：+49% 外爆伤 → 倍率 2.00→2.49；普通 425 → 暴击 425×2.49＝1058。
	if got := hit(425, 0.49, 0); got.Crit != true || got.Damage != 1058 {
		t.Errorf("+49%% 爆伤：425 → %+v, want 暴击 1058", got)
	}
	// 没有加成：仍是整伤 ×2（官服抓包锚点：锁定 8 → 暴击 16）。
	if got := hit(8, 0, 0); got.Damage != 16 {
		t.Errorf("基础暴伤：8 → %g, want 16", got.Damage)
	}
	// 暴免与爆伤加法相抵。
	if got := hit(425, 0.49, 0.49); got.Damage != 850 {
		t.Errorf("爆伤与暴免相抵：425 → %g, want 850", got.Damage)
	}
	// 倍率下限 1.0（暴免再高，暴击也不低于普通伤害）。
	if got := hit(425, 0, 1.5); got.Crit != true || got.Damage != 425 {
		t.Errorf("暴免 150%%：425 → %+v, want 暴击 425（倍率下限 1.0）", got)
	}
}

func TestArmorPierce(t *testing.T) {
	engine := m5Engine(t)
	hit := func(defense, pierce float64) HitResult {
		return engine.CalcHit(HitContext{FormulaID: 900001, Params: []string{"1000"}, Defense: defense, Pierce: pierce,
			Attacker: map[string]float64{}, Target: map[string]float64{}, Rand: []float64{0.99, 0.99}})
	}
	// 攻略 §十五：对数曲线 5000 外防 ≈ 34.2% 减伤、2000 ≈ 15.9%。
	if got := reduction(5000); math.Abs(got-0.342) > 0.001 {
		t.Fatalf("曲线自检：5000 外防减伤 = %.4f, want ≈ 0.342", got)
	}
	if got := reduction(2000); math.Abs(got-0.159) > 0.001 {
		t.Fatalf("曲线自检：2000 外防减伤 = %.4f, want ≈ 0.159", got)
	}
	// 1 破防＝10 外防：300 破防把 5000 外防打到 2000。
	if got, want := hit(5000, 0), math.Floor(1000*(1-reduction(5000))); got.Damage != want {
		t.Errorf("没有破防：1000 → %g, want %g", got.Damage, want)
	}
	if got, want := hit(5000, 3000), math.Floor(1000*(1-reduction(2000))); got.Damage != want {
		t.Errorf("300 破防：1000 → %g, want %g（5000 − 3000）", got.Damage, want)
	}
	// 破防超过防御：防御按 0 计，不减伤。
	if got := hit(500, 100000); got.Damage != 1000 {
		t.Errorf("破防超过防御：1000 → %g, want 1000", got.Damage)
	}
}

func TestProbabilityBonuses(t *testing.T) {
	engine := m5Engine(t)
	hit := func(ctx HitContext, miss, crit float64) HitResult {
		ctx.FormulaID, ctx.Params = 900001, []string{"100"}
		ctx.Rand = []float64{miss, crit, 0.5}
		return engine.CalcHit(ctx)
	}
	base := HitContext{Attacker: map[string]float64{}, Target: map[string]float64{}}
	// 基线：闪避 / 命中都是 0 → 未命中率 10%；暴击值 / 坚韧 0 → 暴击率 5%。
	if got := hit(base, 0.05, 0.99); !got.Miss {
		t.Errorf("掷值 0.05 < 10%% 应未命中: %+v", got)
	}
	if got := hit(base, 0.99, 0.03); !got.Crit {
		t.Errorf("掷值 0.03 < 5%% 应暴击: %+v", got)
	}
	// 命中率加成 100%：必中。
	withBonus := base
	withBonus.HitBonus = 1
	if got := hit(withBonus, 0.0, 0.99); got.Miss {
		t.Errorf("命中率 +100%% 仍未命中: %+v", got)
	}
	// 闪避率加成 50%：未命中率夹到 24% 上限（上限含加成）。
	dodge := base
	dodge.DodgeBonus = 0.5
	if got := hit(dodge, 0.2, 0.99); !got.Miss {
		t.Errorf("闪避率 +50%%、掷值 0.2 应未命中: %+v", got)
	}
	if got := hit(dodge, 0.3, 0.99); got.Miss {
		t.Errorf("闪避率再加也越不过 24%% 上限：掷值 0.3 不该未命中: %+v", got)
	}
	// 暴击率加成 100%：必暴击；暴击率减免 100%：必不暴击。
	critBonus := base
	critBonus.CritBonus = 1
	if got := hit(critBonus, 0.99, 0.99); !got.Crit {
		t.Errorf("暴击率 +100%% 仍未暴击: %+v", got)
	}
	critResist := base
	critResist.CritReduction = 1
	if got := hit(critResist, 0.99, 0.0); got.Crit {
		t.Errorf("暴击率减免 100%% 仍暴击: %+v", got)
	}
}

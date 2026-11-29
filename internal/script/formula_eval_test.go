package script

// formula_eval_test.go Engine.EvalFormula：只算公式原值（属性包 mode 2 行求值）。
// 结算管线不介入；R[a,b] 在没有预掷序列时取区间中值；公式缺席 / 闭包抛错返回
// false 且不禁用引擎。

import (
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

func TestEvalFormulaRawValue(t *testing.T) {
	vm := New(&fakeWorld{objects: map[Handle]*fakeObject{}}, Options{})
	t.Cleanup(vm.Close)
	var specs []FormulaSpec
	add := func(id int, expr string, params [12]FormulaParam) {
		body, err := skilldata.Transpile(expr)
		if err != nil {
			t.Fatalf("转译 %d: %v", id, err)
		}
		specs = append(specs, FormulaSpec{ID: id, Body: body, Params: params})
	}
	// 擒龙功「每击伤害」（formula.ini [1039]）：P1 + (P2 + P3) × P4，P2 / P3 是
	// 攻方属性 MeleePower / MeleePowerAdd。
	add(1039, "P1+((P2+P3)*P4)", [12]FormulaParam{{Source: 5}, {Source: 11, Prop: "MeleePower"}, {Source: 11, Prop: "MeleePowerAdd"}, {Source: 5}})
	add(9, "R[P1,P2]", [12]FormulaParam{{Source: 5}, {Source: 5}})
	add(335, "P1*#MeleePower+MIN[1,2]", [12]FormulaParam{{Source: 5}})
	engine := NewEngine(vm, specs)
	if installed, skipped := engine.Installed(); installed != 3 || skipped != 0 {
		t.Fatalf("装载 %d 跳过 %d", installed, skipped)
	}
	attacker := map[string]float64{"MeleePower": 5, "MeleePowerAdd": 2}
	for _, tc := range []struct {
		name string
		ctx  HitContext
		want float64
	}{
		{"位置实参按参数序号对位（P2 / P3 是属性位，实参留空）", HitContext{FormulaID: 1039, Params: []string{"100", "", "", "0.12"}, Attacker: attacker}, 100 + (5+2)*0.12},
		// 真实数据 damage_calculate[30060] 是 r=1039,MasDamage,35,0.013,,——系数写在
		// 属性位 P2、实参位 P4 落空。按位对齐（客户端 tips_func_skill.lua 同款；全表
		// 50,607 行 96.3% 自洽）时系数被忽略，每击伤害只剩常数（设计书 K25；挂这组
		// 行的擒龙功常驻 buff 包是废弃数据、已被数据层滤掉，这里只验引擎的对位规则）。
		{"擒龙功行的真实形态：系数落在属性位被忽略", HitContext{FormulaID: 1039, Params: []string{"35", "0.013", "", ""}, Attacker: attacker}, 35},
		{"没有预掷序列：R[10,20] 取区间中值", HitContext{FormulaID: 9, Params: []string{"10", "20"}, Attacker: attacker}, 15},
		{"直接引用 #属性 与 MIN", HitContext{FormulaID: 335, Params: []string{"3"}, Attacker: attacker}, 16},
	} {
		got, ok := engine.EvalFormula(tc.ctx)
		if !ok || got != tc.want {
			t.Errorf("%s: EvalFormula = %g,%t want %g", tc.name, got, ok, tc.want)
		}
	}
	// 结算管线不介入：守方高闪避、招架、暴击都不改变原值；同样的输入走 CalcHit
	// 会被招架压到保底。
	raw := HitContext{FormulaID: 1039, Params: []string{"100", "", "", "0.12"}, Attacker: attacker,
		Evasion: 1e9, Parrying: true, CritValue: 1e9, Defense: 1e9, Rand: []float64{0.99, 0.0}}
	if got, ok := engine.EvalFormula(raw); !ok || got != 100.84 {
		t.Errorf("结算管线不该介入原值: %g,%t", got, ok)
	}
	if hit := engine.CalcHit(raw); hit.Fallback || !hit.Parried {
		t.Errorf("同样输入走 CalcHit 应被招架: %+v", hit)
	}
	// 公式缺席：返回 false，引擎不禁用。
	if _, ok := engine.EvalFormula(HitContext{FormulaID: 999999}); ok {
		t.Error("缺席公式应返回 false")
	}
	// 实参非数值按 0（resolve_param 的字面量兜底）：0×5＋MIN[1,2]＝1。
	if got, ok := engine.EvalFormula(HitContext{FormulaID: 335, Params: []string{"abc"}, Attacker: attacker}); !ok || got != 1 {
		t.Errorf("非数值实参应按 0: %g,%t want 1", got, ok)
	}
	if !engine.Enabled() {
		t.Error("公式缺席 / 抛错不该禁用引擎")
	}
	// 与 CalcHit 的原值一致：无暴击无招架时 CalcHit 的伤害＝原值取整。
	plain := HitContext{FormulaID: 1039, Params: []string{"100", "", "", "0.12"}, Attacker: attacker, Rand: []float64{0.99, 0.99}}
	if got, _ := engine.EvalFormula(plain); int(got) != 100 {
		t.Errorf("原值取整 = %d, want 100", int(got))
	} else if hit := engine.CalcHit(plain); hit.Fallback || hit.Damage != 100 {
		t.Errorf("CalcHit 伤害 = %+v, want 100（与原值取整一致）", hit)
	}
	var nilEngine *Engine
	if _, ok := nilEngine.EvalFormula(HitContext{}); ok {
		t.Error("nil 引擎应返回 false")
	}
}

package script

// formula_evalengine_test.go NewEvalEngine：属性公式行的求值引擎自带独立的 Lua 状态
// 与锁，公式内容与建在宿主 VM 上的结算引擎同源。宿主 VM 正被本协程持有时（脚本
// 在跑、经 nx_* 回到宿主）求值照常返回——建在宿主 VM 上的引擎在这种语境下会自锁。

import (
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

func TestEvalEngineStandalone(t *testing.T) {
	host := New(&fakeWorld{objects: map[Handle]*fakeObject{}}, Options{})
	t.Cleanup(host.Close)
	body, err := skilldata.Transpile("P1+((P2+P3)*P4)")
	if err != nil {
		t.Fatal(err)
	}
	// 擒龙功「每击伤害」（formula.ini [1039]）：P2 / P3 是攻方属性 MeleePower / MeleePowerAdd。
	specs := []FormulaSpec{{ID: 1039, Body: body, Params: [12]FormulaParam{
		{Source: 5}, {Source: 11, Prop: "MeleePower"}, {Source: 11, Prop: "MeleePowerAdd"}, {Source: 5}}}}
	combat := NewEngine(host, specs)
	eval := NewEvalEngine(specs, nil)
	t.Cleanup(eval.vm.Close)
	if installed, skipped := eval.Installed(); installed != 1 || skipped != 0 {
		t.Fatalf("装载 %d 跳过 %d", installed, skipped)
	}
	if !eval.Enabled() {
		t.Fatal("求值引擎不可用")
	}
	if eval.vm == nil || eval.vm == combat.vm || eval.vm.l == combat.vm.l {
		t.Fatal("求值引擎必须有自己的 Lua 状态与锁，不能建在宿主 VM 上")
	}
	ctx := HitContext{FormulaID: 1039, Params: []string{"100", "", "", "0.5"},
		Attacker: map[string]float64{"MeleePower": 5, "MeleePowerAdd": 1}}
	const want = 100 + (5+1)*0.5

	// 同一份公式：两台引擎算出的原值相同。
	if got, ok := combat.EvalFormula(ctx); !ok || got != want {
		t.Errorf("结算引擎 EvalFormula = %g,%t；要 %g,true", got, ok, want)
	}
	if got, ok := eval.EvalFormula(ctx); !ok || got != want {
		t.Errorf("求值引擎 EvalFormula = %g,%t；要 %g,true", got, ok, want)
	}

	// 宿主 VM 正被本协程持有（脚本在跑）：求值不受那把锁影响。
	host.lock()
	done := make(chan float64, 1)
	go func() {
		v, ok := eval.EvalFormula(ctx)
		if !ok {
			v = -1
		}
		done <- v
	}()
	select {
	case got := <-done:
		if got != want {
			t.Errorf("宿主 VM 持锁期间 EvalFormula = %g，要 %g", got, want)
		}
	case <-time.After(5 * time.Second):
		host.unlock()
		t.Fatal("宿主 VM 持锁期间求值 5 秒未返回：求值引擎与宿主 VM 共用了一把锁")
	}
	host.unlock()
}

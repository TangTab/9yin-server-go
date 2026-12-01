package script

// formula.go 伤害公式引擎：把公式（数据层转译的 Lua 函数体）装成闭包注入
// 内置引擎脚本，战斗链每击×每目标调用一次 M.calc_hit。
//
// 错误策略（2433 线 internal/combatcalc 同款）：装载期坏公式跳过并计数
// （调用该公式的击走回退面）；运行期引擎出错只禁用引擎脚本一次，之后全部
// 调用返回 Fallback——服务器永不因脚本层停摆。

import (
	_ "embed"
	"math"
	"sync/atomic"

	lua "github.com/yuin/gopher-lua"
)

//go:embed lua/combat_formula.lua
var engineSource string

// engineKey 引擎脚本的句柄键（内置，不走脚本根）。
const engineKey = "__combat_formula__"

// FormulaParam 公式第 n 个参数（P<n>）的来源绑定（来源码见 skilldata 的
// Src* 常量；本包只透传）。
type FormulaParam struct {
	Source int
	Prop   string
}

// FormulaSpec 一条可装载公式。
type FormulaSpec struct {
	ID     int
	Body   string // Lua 函数体（表达式转译产物；调用环境 PV/R/Q/MIN/MAX）
	Params [12]FormulaParam
}

// HitContext 每击求值输入（宿主预填；随机数由宿主预掷，脚本不掷骰）。
type HitContext struct {
	FormulaID       int
	Params          []string // 伤害计算行的位置实参
	HurtCount       int      // 分母击数（HurtCount）
	TargetCount     int      // 当前目标数（CurTargetCount）
	SkillLevel      int
	Attacker        map[string]float64 // 攻击者属性
	Target          map[string]float64 // 目标属性
	Distance        float64
	SelfBuffLevel   func(configID string) int
	TargetBuffLevel func(configID string) int
	NamedVar        func(name string) float64
	// 对抗值：攻方命中/暴击值按伤害系预选；守方防御/闪避/坚韧。
	Accuracy, CritValue          float64
	Defense, Evasion, Resilience float64
	Parrying                     bool
	// 结算管线的外部加成（设计书 §3.6.2，M5）：宿主按伤害系从面板的两位之和预选，
	// 比例一律是小数（5%＝0.05）。
	//
	// HitBonus / DodgeBonus       命中率 / 闪避率加成（PhyHitProbAdd / DodgeProbAdd）
	// CritBonus / CritReduction   暴击率加成 / 减免（PhyVaProbAdd / VaDefProbAdd）
	// CritDamageBonus / Reduction 爆伤加成 / 暴伤减免（PhyVaDamageAdd / VaDamageDefAdd）
	// Pierce                      破防：入减伤曲线前从防御里扣掉的点数（1 破防＝10 防御，
	//                              宿主已乘好）
	HitBonus, DodgeBonus                 float64
	CritBonus, CritReduction             float64
	CritDamageBonus, CritDamageReduction float64
	Pierce                               float64
	// 分组管线（设计书 §3.6.3，M5 第二批）：按攻略 §十八「伤害组成」的部件分组——
	//   (原值 × (1＋AdditiveBonus) ＋ FlatDamage) × DamageMul × (1＋MatchBonus)
	//   → × (1−防御减免) × (1−DamageReduction) → 取整 → 暴击（只乘这一段）
	//   → ＋ PostDefenseAdd ＋ max(0, DollAdd−DollReduce) → × (1−FinalReduction) → 招架 → 保底
	// 全零 / DamageMul＝1 时与第一批管线逐点相同。
	//
	// AdditiveBonus     Σ招式威力（skillpack 行 <系>DamageMul：直加行的比例值＋百分比行/100）
	// DamageMul         伤害倍率：面板 <系>DamageMul 两位之和（基值 1.0）；招式威力行不叠进来
	// MatchBonus        匹配乘区（内功 × 招式五行：同阵 +20%、太极 +16%、异阵 0；小数）
	// FlatDamage        每击伤害平加（skillpack 行 <系>DamageAdd；宝物「每击伤害＋N」）
	// DamageReduction   Σ减伤（小数，乘法叠 (1−Σ)）
	// PostDefenseAdd    防御后平加（兵录「增加伤害」÷ 段数，不吃暴伤倍率）
	// DollAdd / DollReduce 娃娃平加 / 对方抵消（max(0, 加−抵)）
	// FinalReduction    对手最终减伤（小数；平加之后再乘，攻略通式的最末一项）
	AdditiveBonus, DamageMul, MatchBonus float64
	FlatDamage, DamageReduction          float64
	PostDefenseAdd                       float64
	DollAdd, DollReduce                  float64
	FinalReduction                       float64
	Rand                                 []float64 // [0,1) 预掷序列：[1] 未命中、[2] 暴击、其后区间掷值
}

// HitResult 每击结算结果。
type HitResult struct {
	Damage   float64
	Miss     bool
	Crit     bool
	Parried  bool
	Fallback bool // 公式缺席/不可求值——调用方走回退面
}

// Engine 公式引擎。
type Engine struct {
	vm          *VM
	calc        *Func
	eval        *Func
	installed   int
	unsupported int
	broken      atomic.Bool
}

// NewEngine 装载引擎脚本并注入公式闭包。
func NewEngine(vm *VM, specs []FormulaSpec) *Engine {
	e := &Engine{vm: vm}
	if vm == nil {
		return e
	}
	vm.lock()
	defer vm.unlock()
	if err := vm.runSource(sourceID(globalEnv, engineKey), engineKey, []byte(engineSource), nil); err != nil {
		return e
	}
	module, ok := vm.l.GetGlobal("__nx_combat").(*lua.LTable)
	if !ok {
		return e
	}
	L := vm.l
	formulas, bindings := L.NewTable(), L.NewTable()
	for _, spec := range specs {
		if spec.Body == "" {
			e.unsupported++
			continue
		}
		fn, err := L.LoadString("return function(PV, R, Q, MIN, MAX) return " + spec.Body + " end")
		if err != nil {
			e.unsupported++
			continue
		}
		L.Push(fn)
		if err := L.PCall(0, 1, nil); err != nil {
			e.unsupported++
			L.SetTop(0)
			continue
		}
		closure := L.Get(-1)
		L.SetTop(0)
		key := lua.LNumber(spec.ID)
		formulas.RawSet(key, closure)
		bind := L.NewTable()
		for n, param := range spec.Params {
			if param.Source == 0 && param.Prop == "" {
				continue
			}
			row := L.NewTable()
			row.RawSetString("src", lua.LNumber(param.Source))
			row.RawSetString("prop", lua.LString(param.Prop))
			bind.RawSetInt(n+1, row)
		}
		bindings.RawSet(key, bind)
		e.installed++
	}
	module.RawSetString("__formulas", formulas)
	module.RawSetString("__bindings", bindings)
	install, _ := module.RawGetString("install").(*lua.LFunction)
	if install == nil {
		return e
	}
	L.Push(install)
	L.Push(formulas)
	L.Push(bindings)
	if err := L.PCall(2, 1, nil); err != nil {
		L.SetTop(0)
		return e
	}
	L.SetTop(0)
	if fn := vm.l.GetGlobal("__nx_combat"); fn != lua.LNil {
		module = fn.(*lua.LTable)
		if calc, ok := module.RawGetString("calc_hit").(*lua.LFunction); ok {
			e.calc = &Func{vm: vm, key: engineKey, id: sourceID(globalEnv, engineKey), fn: calc}
		}
		if eval, ok := module.RawGetString("eval_formula").(*lua.LFunction); ok {
			e.eval = &Func{vm: vm, key: engineKey, id: sourceID(globalEnv, engineKey), fn: eval}
		}
	}
	return e
}

// NewEvalEngine 属性包公式行（mode 2）的求值引擎：自带一台独立的 Lua 状态与锁，
// 不与宿主 VM 共享。
//
// 属性面板在任何语境下都可能被重算，包括宿主回调里——脚本持 VM 锁时经
// nx_query_property / nx_add_buffer 回到宿主，触发面板重建；那里若再向宿主 VM 加锁
// 就是同协程自锁（VM 锁不可重入，事件循环整个挂死）。公式闭包是纯函数（只用
// PV / R / Q / MIN / MAX 与 ctx.props），不需要世界、nx_* 与脚本根，独立状态即可。
// specs 与 NewEngine 用同一份，两台引擎的公式内容不会漂移。
func NewEvalEngine(specs []FormulaSpec, logf func(string, ...any)) *Engine {
	return NewEngine(New(nil, Options{Logf: logf}), specs)
}

// Installed 已装载公式数 / 装载期跳过数。
func (e *Engine) Installed() (int, int) { return e.installed, e.unsupported }

// Enabled 引擎可用（已装载且未因运行期出错禁用）。
func (e *Engine) Enabled() bool { return e != nil && e.calc != nil && !e.broken.Load() }

// CalcHit 每击结算；引擎不可用或出错返回 Fallback。
func (e *Engine) CalcHit(ctx HitContext) HitResult {
	if !e.Enabled() {
		return HitResult{Fallback: true}
	}
	calc := e.calc
	calc.vm.lock()
	out, err := calc.vm.callTable(calc, hitTable(calc.vm.l, ctx))
	calc.vm.unlock()
	if err != nil {
		if !e.broken.Swap(true) {
			e.calc.vm.trace("script: 伤害公式引擎运行期出错，引擎已禁用: %v", err)
		}
		return HitResult{Fallback: true}
	}
	return out
}

// EvalFormula 只算公式的原值——属性包 mode 2 行求值（damage_calculate 的公式行
// 以玩家属性为输入，设计书 §2.2、裁决 Q2）；防御 / 未命中 / 取整 / 暴击 / 招架 /
// 保底都不介入。公式缺席、不可转译或闭包抛错返回 false，不禁用引擎（与 CalcHit
// 对待公式自身错误同策略）；Lua 层出错才禁用。ctx.Rand 为空时 R[a,b] 取 0.5
// （间中值）——属性求值要确定性。
//
// 属性面板的求值一律走 NewEvalEngine 建的引擎：它会加本引擎所属 VM 的锁，建在
// 宿主 VM 上的引擎从宿主回调里调到就自锁。
func (e *Engine) EvalFormula(ctx HitContext) (float64, bool) {
	if e == nil || e.eval == nil || e.broken.Load() {
		return 0, false
	}
	if len(ctx.Rand) == 0 {
		ctx.Rand = []float64{0.5}
	}
	ev := e.eval
	ev.vm.lock()
	defer ev.vm.unlock()
	out, ok, err := ev.vm.callNumber(ev, hitTable(ev.vm.l, ctx))
	if err != nil {
		if !e.broken.Swap(true) {
			e.vm.trace("script: 伤害公式引擎运行期出错，引擎已禁用: %v", err)
		}
		return 0, false
	}
	return out, ok
}

// callNumber 调函数（首参为上下文表），取返回的 number；无返回值或非 number
// 时 ok=false。
func (vm *VM) callNumber(f *Func, table *lua.LTable) (out float64, ok bool, err error) {
	err = f.callUnlocked(func(L *lua.LState) {
		L.Push(table)
	}, 1, func(L *lua.LState, v lua.LValue) {
		if n, is := v.(lua.LNumber); is {
			out, ok = float64(n), true
		}
	})
	return out, ok, err
}

// Settle 只走结算管线（未命中 → 取整 → 暴击 → 招架 → 保底）：原值来自
// 技能脚本的 get_damage 时用。引擎不可用返回 Fallback。
func (e *Engine) Settle(ctx HitContext, raw float64) HitResult {
	if !e.Enabled() {
		return HitResult{Fallback: true, Damage: raw}
	}
	calc := e.calc
	calc.vm.lock()
	defer calc.vm.unlock()
	settle, _ := calc.vm.l.GetGlobal("__nx_combat").(*lua.LTable)
	if settle == nil {
		return HitResult{Fallback: true, Damage: raw}
	}
	fn, ok := settle.RawGetString("settle_hit").(*lua.LFunction)
	if !ok {
		return HitResult{Fallback: true, Damage: raw}
	}
	result, err := calc.vm.callTable(&Func{vm: calc.vm, key: engineKey, id: sourceID(globalEnv, engineKey), fn: fn}, hitTable(calc.vm.l, ctx), lua.LNumber(raw))
	if err != nil {
		e.broken.Store(true)
		return HitResult{Fallback: true, Damage: raw}
	}
	return result
}

// callTable 调用函数（首参为上下文表，extra 为其余实参），结果表 →
// HitResult。
func (vm *VM) callTable(f *Func, table *lua.LTable, extra ...lua.LValue) (HitResult, error) {
	var result HitResult
	err := f.callUnlocked(func(L *lua.LState) {
		L.Push(table)
		for _, v := range extra {
			L.Push(v)
		}
	}, 1+len(extra), func(L *lua.LState, v lua.LValue) {
		row, ok := v.(*lua.LTable)
		if !ok {
			result.Fallback = true
			return
		}
		if flag(L, row, "fallback") {
			result.Fallback = true
			return
		}
		result.Damage = number(L, row, "damage")
		result.Miss, result.Crit, result.Parried = flag(L, row, "miss"), flag(L, row, "crit"), flag(L, row, "parried")
	})
	return result, err
}

// hitTable HitContext → Lua 表。
func hitTable(L *lua.LState, ctx HitContext) *lua.LTable {
	t := L.NewTable()
	t.RawSetString("formula_id", lua.LNumber(ctx.FormulaID))
	t.RawSetString("hurt_count", lua.LNumber(ctx.HurtCount))
	t.RawSetString("cur_target_count", lua.LNumber(ctx.TargetCount))
	t.RawSetString("skill_level", lua.LNumber(ctx.SkillLevel))
	t.RawSetString("distance", lua.LNumber(ctx.Distance))
	t.RawSetString("accuracy", lua.LNumber(ctx.Accuracy))
	t.RawSetString("crit_value", lua.LNumber(ctx.CritValue))
	t.RawSetString("parrying", lua.LBool(ctx.Parrying))
	t.RawSetString("hit_bonus", lua.LNumber(ctx.HitBonus))
	t.RawSetString("crit_bonus", lua.LNumber(ctx.CritBonus))
	t.RawSetString("crit_damage_bonus", lua.LNumber(ctx.CritDamageBonus))
	t.RawSetString("pierce", lua.LNumber(ctx.Pierce))
	t.RawSetString("additive_bonus", lua.LNumber(ctx.AdditiveBonus))
	mul := ctx.DamageMul // 零值＝没取倍率（NPC 攻方 / 直接构造的上下文），按 1 计
	if mul == 0 {
		mul = 1
	}
	t.RawSetString("damage_mul", lua.LNumber(mul))
	t.RawSetString("match_bonus", lua.LNumber(ctx.MatchBonus))
	t.RawSetString("flat_damage", lua.LNumber(ctx.FlatDamage))
	t.RawSetString("damage_reduction", lua.LNumber(ctx.DamageReduction))
	t.RawSetString("post_defense_add", lua.LNumber(ctx.PostDefenseAdd))
	t.RawSetString("doll_add", lua.LNumber(ctx.DollAdd))
	t.RawSetString("doll_reduce", lua.LNumber(ctx.DollReduce))
	t.RawSetString("final_reduction", lua.LNumber(ctx.FinalReduction))
	if len(ctx.Params) > 0 {
		params := L.NewTable()
		for i, p := range ctx.Params {
			params.RawSetInt(i+1, lua.LString(p))
		}
		t.RawSetString("params", params)
	}
	if len(ctx.Rand) > 0 {
		rand := L.NewTable()
		for i, r := range ctx.Rand {
			rand.RawSetInt(i+1, lua.LNumber(r))
		}
		t.RawSetString("rand", rand)
	}
	t.RawSetString("props", numberTable(L, ctx.Attacker))
	t.RawSetString("target", numberTable(L, ctx.Target))
	defender := L.NewTable()
	defender.RawSetString("defense", lua.LNumber(ctx.Defense))
	defender.RawSetString("evasion", lua.LNumber(ctx.Evasion))
	defender.RawSetString("resilience", lua.LNumber(ctx.Resilience))
	defender.RawSetString("dodge_bonus", lua.LNumber(ctx.DodgeBonus))
	defender.RawSetString("crit_reduction", lua.LNumber(ctx.CritReduction))
	defender.RawSetString("crit_damage_reduction", lua.LNumber(ctx.CritDamageReduction))
	t.RawSetString("defender", defender)
	if ctx.SelfBuffLevel != nil {
		t.RawSetString("self_buff", L.NewFunction(func(L *lua.LState) int {
			L.Push(lua.LNumber(ctx.SelfBuffLevel(L.CheckString(1))))
			return 1
		}))
	}
	if ctx.TargetBuffLevel != nil {
		t.RawSetString("target_buff", L.NewFunction(func(L *lua.LState) int {
			L.Push(lua.LNumber(ctx.TargetBuffLevel(L.CheckString(1))))
			return 1
		}))
	}
	if ctx.NamedVar != nil {
		t.RawSetString("named", L.NewFunction(func(L *lua.LState) int {
			L.Push(lua.LNumber(ctx.NamedVar(L.CheckString(1))))
			return 1
		}))
	}
	return t
}

func numberTable(L *lua.LState, props map[string]float64) *lua.LTable {
	t := L.NewTable()
	for name, value := range props {
		if !math.IsNaN(value) && !math.IsInf(value, 0) {
			t.RawSetString(name, lua.LNumber(value))
		}
	}
	return t
}

func number(L *lua.LState, row *lua.LTable, key string) float64 {
	if v, ok := row.RawGetString(key).(lua.LNumber); ok {
		return float64(v)
	}
	return 0
}

func flag(L *lua.LState, row *lua.LTable, key string) bool {
	v, _ := row.RawGetString(key).(lua.LBool)
	return bool(v)
}

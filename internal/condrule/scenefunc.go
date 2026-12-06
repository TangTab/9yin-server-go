package condrule

// scenefunc.go 场景函数门（Type 19）的原始行面。
//
// 求值器不求这类条件（Satisfied 里恒假、Blocked 里恒放行），但调用方可以自己认
// 其中认得的函数——物品使用条件里的 Func 106「当前修炼武学类型＝Para2」
// （fssoloworld facultyKindRequired：凤血丹 115988 要求当前修炼的是招式）。

import "strings"

// SceneFunc 条件是 Type 19 场景函数门：给出函数号（Para1）与参数（Para2）。
// 公式、别的类型、全量装载之外的条件下 → false。
func (e *Evaluator) SceneFunc(id string) (funcID, arg string, ok bool) {
	if e == nil {
		return "", "", false
	}
	id = strings.TrimSpace(id)
	r := e.rows[id]
	if r == nil || r.typ != "19" || e.formulas[id] != "" {
		return "", "", false
	}
	return r.para, r.para2, true
}

// Formula 条件的公式原文（& 与、| 或、括号）；基础条件或闭包外 → false。
func (e *Evaluator) Formula(id string) (string, bool) {
	if e == nil {
		return "", false
	}
	text, ok := e.formulas[strings.TrimSpace(id)]
	return text, ok
}

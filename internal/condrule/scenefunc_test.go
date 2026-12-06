package condrule

// scenefunc_test.go 场景函数门（Type 19）的原始行面：SceneFunc / Formula 给出
// 函数号、Para2 与公式原文；求值器自己照旧不求这类条件。

import "testing"

func TestSceneFuncAndFormula(t *testing.T) {
	root := writeTree(t, map[string]string{
		"share/rule/condition.ini": "" +
			"[115988]\nType=19\nName=Func\nTargetType=0\nNot=0\nPara1=106\nPara2=2\nDesc=desc_condition_115988\n" +
			"[9]\nType=19\nName=Func\nPara1=106\n" +
			"[18800]\nType=1\nName=VipStatus\nPara1===\nmin=0\n",
		"share/rule/condition_formula.ini": "[120108]\nFormula=118269&118441\nDesc=desc_condition_120108\n",
	})
	e, err := Load(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if funcID, arg, ok := e.SceneFunc("115988"); !ok || funcID != "106" || arg != "2" {
		t.Errorf("SceneFunc(115988) = %q %q %v，要 106 / 2", funcID, arg, ok)
	}
	if funcID, arg, ok := e.SceneFunc("9"); !ok || funcID != "106" || arg != "" {
		t.Errorf("SceneFunc(9) = %q %q %v，要 106 / 空", funcID, arg, ok)
	}
	if _, _, ok := e.SceneFunc("18800"); ok {
		t.Error("Type 1 不是场景函数门")
	}
	if _, _, ok := e.SceneFunc("120108"); ok {
		t.Error("公式不是场景函数门")
	}
	if _, _, ok := e.SceneFunc("404"); ok {
		t.Error("不存在的条件不是场景函数门")
	}
	if text, ok := e.Formula("120108"); !ok || text != "118269&118441" {
		t.Errorf("Formula(120108) = %q %v", text, ok)
	}
	if _, ok := e.Formula("115988"); ok {
		t.Error("基础条件没有公式")
	}
	if _, ok := e.Formula("404"); ok {
		t.Error("不存在的条件没有公式")
	}
	// 求值器口径不变：场景函数门仍是求不了的那一类。
	if e.Known("115988") {
		t.Error("场景函数门仍应是求不了")
	}
	if e.Blocked(view{}, "115988") {
		t.Error("场景函数门在门槛口径里不该拦")
	}
	// nil 求值器：都取不到。
	var none *Evaluator
	if _, _, ok := none.SceneFunc("115988"); ok {
		t.Error("nil 求值器 SceneFunc 应 false")
	}
	if _, ok := none.Formula("115988"); ok {
		t.Error("nil 求值器 Formula 应 false")
	}
}

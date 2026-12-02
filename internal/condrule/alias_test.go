package condrule

// alias_test.go 公式节点别名：公式引用另一个公式时，解析器拿到的是被引用公式的
// 缓存节点；拍平（left.kids = append）不能改到它——否则 B = A & x 之后 A 自己也
// 多出 x，Known 的 unknown 标志同样会串。

import "testing"

func TestFormulaReferenceDoesNotAlias(t *testing.T) {
	e, err := Load(writeTree(t, map[string]string{
		"share/rule/condition.ini": "[1]\nType=1\nName=Sex\nPara1===\nmin=1\n" +
			"[3]\nType=1\nName=Sex\nPara1=!=\nmin=0\n" +
			"[5]\nType=1\nName=PowerLevel\nPara1===\nmin=5\n" +
			"[7]\nType=19\nName=Func\nPara1=27\nPara2=1021\n",
		"share/rule/condition_formula.ini": "[300]\nFormula=1&3\n[301]\nFormula=300&5\n[302]\nFormula=300&7\n" +
			"[310]\nFormula=1|3\n[311]\nFormula=310|5\n",
	}), []string{"301", "302", "311", "300", "310"})
	if err != nil {
		t.Fatal(err)
	}
	male5 := view{"Sex": "1", "PowerLevel": "5"}
	male7 := view{"Sex": "1", "PowerLevel": "7"}
	// 先把引用别人的公式都建树，再回头看被引用的公式有没有被改。
	for _, id := range []string{"301", "302", "311"} {
		e.Known(id)
		e.Satisfied(male7, id)
	}
	// 300 = Sex==1 & Sex!=0：男号恒真，与实力无关。
	if !e.Satisfied(male7, "300") || !e.Satisfied(male5, "300") {
		t.Fatal("公式 300 被引用它的公式（301 = 300&5）改写了：多出了 PowerLevel==5")
	}
	if !e.Known("300") {
		t.Fatal("公式 300 的 Known 被引用它的公式（302 = 300&未知叶子）污染成不可求")
	}
	// 310 = Sex==1 | Sex!=0：恒真。
	if !e.Satisfied(view{"Sex": "2"}, "310") {
		t.Fatal("公式 310 被 311 = 310|5 改写后不再恒真")
	}
	// 引用方自身的求值口径不变。
	if e.Satisfied(male7, "301") || !e.Satisfied(male5, "301") {
		t.Fatal("301 = 300&5 求值异常")
	}
	if e.Known("302") || e.Satisfied(male5, "302") {
		t.Fatal("302 = 300&未知叶子：含未知叶子，不可求且恒假")
	}
	if !e.Satisfied(male5, "311") || !e.Satisfied(male7, "311") {
		t.Fatal("311 = 310|5 求值异常")
	}
}

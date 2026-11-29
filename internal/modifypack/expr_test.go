package modifypack

// expr_test.go 值表达式：解析与求值。求值是顺序的（从左到右、无乘除优先、
// 括号先算）——期望值按源表包注释的本意取（「全属性加 2%」「臂力减少 50%」
// 「身法提高 50%」等），常规优先级会得出不同的数。

import (
	"math"
	"reflect"
	"testing"
)

func TestParseExprEval(t *testing.T) {
	vals := map[string]float64{
		"PhyDef": 60, "PhyDefAdd": 200, "Str": 3, "StrAdd": 30, "DexAdd": 20, "Dex": 5,
		"A": 2, "B": 3, "C": 4, "SP": 40, "MaxSP": 80, "HP": 10, "MaxHPAdd": 200,
	}
	ref := func(name string) float64 { return vals[name] }
	cases := []struct {
		text string
		want float64
		refs []string
	}{
		{"PhyDef$+PhyDefAdd$*-0.1", 260 * -0.1, []string{"PhyDef", "PhyDefAdd"}},
		{"Str$+StrAdd$*0.02", 33 * 0.02, []string{"Str", "StrAdd"}},      // 全属性加 2%
		{"1$-1$-Str$-StrAdd$*0.5", -33 * 0.5, []string{"Str", "StrAdd"}}, // 臂力减少 50%
		{"DexAdd$+Dex$*0.5", 25 * 0.5, []string{"DexAdd", "Dex"}},        // 身法提高 50%
		{"DexAdd$+Dex", 25, []string{"DexAdd", "Dex"}},                   // 漏写 $ 的属性名
		{"100$+DexAdd$*3", 360, []string{"DexAdd"}},
		{"C$+A$*B$", 18, []string{"C", "A", "B"}}, // 顺序：(4+2)×3；常规优先级是 10
		{"(A$+B$)*C$", 20, []string{"A", "B", "C"}},
		{"0.05$*SP$/MaxSP$+0.1", 0.05*40/80 + 0.1, []string{"SP", "MaxSP"}},
		{"MaxHPAdd$/(MaxHPAdd$+HP$*5)*5", 200.0 / ((200 + 10) * 5) * 5, []string{"MaxHPAdd", "HP"}},
		{"-A$", -2, []string{"A"}},
		{"A$+A$*2", 8, []string{"A"}}, // 重名引用只记一次
		{" A $ + B $ ", 5, []string{"A", "B"}},
		{"2.5*4", 10, nil},
		{"1+2*3", 9, nil}, // 顺序：(1+2)×3
		{"(1+2)*3", 9, nil},
		{"A$/0", math.Inf(1), []string{"A"}}, // 除零按浮点语义
	}
	for _, c := range cases {
		expr, err := ParseExpr(c.text)
		if err != nil {
			t.Errorf("ParseExpr(%q): %v", c.text, err)
			continue
		}
		got := expr.Eval(ref)
		if math.IsInf(c.want, 1) {
			if !math.IsInf(got, 1) {
				t.Errorf("Eval(%q) = %v，应为 +Inf", c.text, got)
			}
		} else if math.Abs(got-c.want) > 1e-9 {
			t.Errorf("Eval(%q) = %v，应为 %v", c.text, got, c.want)
		}
		if !reflect.DeepEqual(expr.Refs, c.refs) {
			t.Errorf("Refs(%q) = %v，应为 %v", c.text, expr.Refs, c.refs)
		}
		if isConst := expr.IsConst(); isConst != (len(c.refs) == 0) {
			t.Errorf("IsConst(%q) = %v", c.text, isConst)
		}
	}
	expr, _ := ParseExpr("A$+B$")
	if got := expr.Eval(nil); got != 0 {
		t.Errorf("nil 回调应按 0 求值，got %v", got)
	}
	if expr.Text != "A$+B$" {
		t.Errorf("Text 应是去首尾空白的原文: %q", expr.Text)
	}
	var none *Expr
	if !none.IsConst() || none.Eval(ref) != 0 {
		t.Fatal("nil Expr 的访问器应安全")
	}
}

func TestParseExprErrors(t *testing.T) {
	for _, bad := range []string{"", "   ", "$", "A$+", "(A$", "A B$", "A$B$", "(A$+B$", "中文", "A$+*2", "1..2", "+", "3 4", "A$)", "A$)"} {
		if _, err := ParseExpr(bad); err == nil {
			t.Errorf("ParseExpr(%q) 应失败", bad)
		}
	}
}

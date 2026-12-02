package condrule

// known_test.go Known 的口径：整支可建且不含求不了的叶子。求不了的叶子在求值时
// 恒假（| 里不碍事），但不能让调用方把它当「不满足」——调用方拿 Known 决定
// 「求不了＝不拦」（NPC 对话行上的活动函数门，Type 19）。

import "testing"

func TestKnownStrict(t *testing.T) {
	e, err := Load(writeTree(t, map[string]string{
		"share/rule/condition.ini": "[1]\nType=1\nName=Sex\nPara1===\nmin=1\n" +
			"[2]\nType=19\nName=Func\nPara1=27\nPara2=1021\n" +
			"[3]\nType=9\nName=EquipBox\nPara1=ItemType\nmin=119\n",
		"share/rule/condition_formula.ini": "[201]\nFormula=1&2\n[202]\nFormula=2&1\n[203]\nFormula=1|2\n" +
			"[204]\nFormula=(1|2)&1\n[205]\nFormula=1\n[206]\nFormula=(1|3)&2\n",
	}), []string{"1", "2", "3", "201", "202", "203", "204", "205", "206", "999"})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		id       string
		known    bool
		male, fe bool // 男号 / 女号下的 Satisfied
	}{
		{"", true, true, true},
		{"0", true, true, true},
		{"1", true, true, false},
		{"2", false, false, false}, // Type 19 函数门
		{"3", false, false, false}, // Type 9 EquipBox
		{"999", false, false, false},
		{"201", false, false, false}, // 含未知叶子的 & 支：恒假
		{"202", false, false, false},
		{"203", false, true, false},  // | 支：求值不受未知叶子影响，但不算可求
		{"204", false, true, false},  // 未知叶子藏在括号里也要传上来
		{"205", true, true, false},   // 单叶子公式
		{"206", false, false, false}, // 括号组合后再 & 未知叶子
	}
	for _, c := range cases {
		if got := e.Known(c.id); got != c.known {
			t.Errorf("Known(%q) = %v, want %v", c.id, got, c.known)
		}
		if got := e.Satisfied(view{"Sex": "1"}, c.id); got != c.male {
			t.Errorf("男号 Satisfied(%q) = %v, want %v", c.id, got, c.male)
		}
		if got := e.Satisfied(view{"Sex": "2"}, c.id); got != c.fe {
			t.Errorf("女号 Satisfied(%q) = %v, want %v", c.id, got, c.fe)
		}
	}
	var nilEval *Evaluator
	if nilEval.Known("1") {
		t.Fatal("nil 求值器不应可求")
	}
}

package condrule

// blocked_test.go Blocked 的口径：只拦「求得了、且确实不满足」的部分——求不了的
// 叶子（Type 19 活动函数门等）与取不到的玩家属性都放行。调用方是穿戴门槛
// （fssoloworld canWear）：60501 家族的 EquipConditionID=200202 就是函数门，
// 客户端拖拽前自己判过，服务端再按 Satisfied 拒收等于把件全锁死。

import "testing"

func TestBlockedOnlyKnownParts(t *testing.T) {
	e, err := Load(writeTree(t, map[string]string{
		"share/rule/condition.ini": "[1]\nType=1\nName=Sex\nPara1===\nmin=1\n" +
			"[2]\nType=19\nName=Func\nPara1=22\nPara2=4\n" +
			"[4]\nType=1\nName=PowerLevel\nPara1=<>\nmin=10\n" +
			"[5]\nType=1\nName=MarryStatus\nPara1===\nmin=1\n" +
			"[6]\nType=9\nName=EquipBox\nPara1=ItemType\nmin=119\n",
		"share/rule/condition_formula.ini": "[301]\nFormula=2\n[302]\nFormula=1&2\n[303]\nFormula=2|1\n" +
			"[304]\nFormula=1|5\n[305]\nFormula=4&1\n[306]\nFormula=1|6\n[307]\nFormula=1&4&2\n",
	}), []string{"1", "2", "4", "5", "6", "301", "302", "303", "304", "305", "306", "307"})
	if err != nil {
		t.Fatal(err)
	}
	male := view{"Sex": "1", "PowerLevel": "5"}          // 实力点 5：条件 4 不满足
	maleStrong := view{"Sex": "1", "PowerLevel": "20"}   // 条件 1、4 都满足
	femaleStrong := view{"Sex": "2", "PowerLevel": "20"} // 只有条件 1 不满足
	cases := []struct {
		id       string
		v        view
		blocked  bool
		satisfed bool // 对照：同一求值器 Satisfied 的结果（函数门在它里面恒假）
	}{
		{"", male, false, true},
		{"0", male, false, true},
		{"999", male, false, false},         // 表里没有的条件：求不了，不拦
		{"2", male, false, false},           // 函数门本体：Satisfied 假、Blocked 放行
		{"301", male, false, false},         // 公式只包着函数门
		{"302", maleStrong, false, false},   // 可求部分成立 & 函数门：放行（Satisfied 被门拖成假）
		{"302", femaleStrong, true, false},  // 可求部分不满足：拦
		{"303", femaleStrong, false, false}, // 函数门 | 不满足的那支：门放行，整支不拦
		{"303", maleStrong, false, true},
		{"304", femaleStrong, false, false}, // 取不到的属性（婚姻）按放行
		{"305", male, true, false},          // 实力点不够：拦
		{"305", maleStrong, false, true},
		{"305", femaleStrong, true, false},
		{"306", femaleStrong, false, false}, // Type 9 与函数门同理放行
		{"307", male, true, false},          // 多支 &：任一可求支不满足即拦
		{"307", femaleStrong, true, false},
		{"307", maleStrong, false, false},
	}
	for _, c := range cases {
		if got := e.Blocked(c.v, c.id); got != c.blocked {
			t.Errorf("Blocked(%q, %v) = %v, want %v", c.id, c.v, got, c.blocked)
		}
		if got := e.Satisfied(c.v, c.id); got != c.satisfed {
			t.Errorf("Satisfied(%q, %v) = %v, want %v（对照口径）", c.id, c.v, got, c.satisfed)
		}
	}
	var nilEval *Evaluator
	if nilEval.Blocked(male, "1") || e.Blocked(nil, "1") {
		t.Error("nil 求值器 / nil 视图不应拦")
	}
}

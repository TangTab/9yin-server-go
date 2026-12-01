package main

import (
	"reflect"
	"testing"
)

// 成环剔除：直接列出自身的条目剔掉（只剩自身的箱整箱删）；箱子经内容物能
// 回到本箱的也剔；不成环的嵌套链（a → b → c）原样保留；比较不分大小写。
func TestDropBoxCycles(t *testing.T) {
	boxes := map[string][]rewardJSON{
		"self_only": {{Item: "self_only", Max: 10}},
		"self_more": {{Item: "prize_box", Max: 1}, {Item: "Self_More", Max: 1}},
		"a":         {{Item: "B", Max: 1}, {Item: "gold", Max: 5}},
		"b":         {{Item: "a", Max: 1}},
		"chain_a":   {{Item: "chain_b", Max: 1}},
		"chain_b":   {{Item: "chain_c", Max: 1}, {Item: "Silver", Max: 2}},
		"chain_c":   {{Item: "leaf", Max: 1}},
		"plain":     {{Item: "gold", Max: 1}},
		"not_a_box": {{Item: "Chain_B", Max: 1}}, // 引用箱但不成环：保留
	}
	dropped := dropBoxCycles(boxes)
	want := map[string][]rewardJSON{
		"self_more": {{Item: "prize_box", Max: 1}},
		"a":         {{Item: "gold", Max: 5}},
		"chain_a":   {{Item: "chain_b", Max: 1}},
		"chain_b":   {{Item: "chain_c", Max: 1}, {Item: "Silver", Max: 2}},
		"chain_c":   {{Item: "leaf", Max: 1}},
		"plain":     {{Item: "gold", Max: 1}},
		"not_a_box": {{Item: "Chain_B", Max: 1}},
	}
	if !reflect.DeepEqual(boxes, want) {
		t.Fatalf("剔除结果异常:\n得 %+v\n要 %+v", boxes, want)
	}
	if want := []string{"a → B", "b → a", "self_more → Self_More", "self_only → self_only"}; !reflect.DeepEqual(dropped, want) {
		t.Fatalf("剔除清单异常: %v", dropped)
	}
}

func TestDropBoxCyclesKeepsAcyclic(t *testing.T) {
	boxes := map[string][]rewardJSON{
		"x": {{Item: "y", Max: 1}},
		"y": {{Item: "z", Max: 1}},
		"z": {{Item: "leaf", Max: 1}},
	}
	if dropped := dropBoxCycles(boxes); len(dropped) != 0 || len(boxes) != 3 {
		t.Fatalf("无环不应剔除: %v %v", dropped, boxes)
	}
	if dropped := dropBoxCycles(nil); len(dropped) != 0 {
		t.Fatalf("空表不应报错: %v", dropped)
	}
}

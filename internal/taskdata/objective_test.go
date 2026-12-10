package taskdata

// objective_test.go 任务目标面的列解析：收集步的来源物件与掉落率、主表前置任务。

import (
	"reflect"
	"testing"
)

// 收集步带来源物件与掉落率（CollectList 的 NpcId / Droprate）；没给的留空 / 0。
func TestCollectSourceAndDrop(t *testing.T) {
	steps := buildSteps(
		[]map[string]string{
			{"ID": "501", "Type": "collect", "TypeID": "77", "Order": "1"},
			{"ID": "502", "Type": "collect", "TypeID": "78", "Order": "1"},
		},
		stepTables{"collect": []map[string]string{
			{"ID": "77", "ItemId": "item_a", "Count": "3", "NpcId": "Gather06002", "Droprate": "0.5", "TrackInfo": "collectinfo_77"},
			{"ID": "78", "ItemId": "item_b", "Count": "1", "Droprate": "100%"},
		}})
	a := steps[501][0]
	if a.Subtype != StepCollect || a.Key != "item_a" || a.MaxNum != 3 || a.Source != "Gather06002" || a.Drop != 0.5 || a.TrackInfo != "collectinfo_77" {
		t.Fatalf("收集步 77 = %+v", a)
	}
	b := steps[502][0]
	if b.Source != "" || b.Drop != 0 {
		t.Fatalf("没给来源 / 掉落率不是数字的收集步 = %+v, want Source 空 Drop 0", b)
	}
}

func TestParseIDList(t *testing.T) {
	for value, want := range map[string][]int{
		"76340":    {76340},
		" 1; 22;3": {1, 22, 3},
		"12,34":    {12, 34},
		"":         nil,
		"a;0;-5":   nil,
	} {
		if got := parseIDList(value); !reflect.DeepEqual(got, want) {
			t.Errorf("parseIDList(%q) = %v, want %v", value, got, want)
		}
	}
}

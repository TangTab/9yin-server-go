package rolestate

// attire_test.go 梳妆阁图纸收藏的取值面（AttireOwned）与建号打标（AttireCollectStrict）：
// 存量号（缺省）本性别图纸一律视为收藏 1 件，记了件的按件数；记账的号按存档；建号出来的
// 新号是记账的号，存量档解出来没有标记。

import (
	"strings"
	"testing"
)

func TestAttireOwned(t *testing.T) {
	legacy := &RoleState{Sex: 1}
	if got := legacy.AttireOwned("Tab_b_cloth0001"); got != 1 {
		t.Fatalf("存量号没记过件的图纸应视为收藏 1 件：%d", got)
	}
	legacy.AttireCollected = map[string]int32{"Tab_b_cloth0001": 3}
	if got := legacy.AttireOwned("Tab_b_cloth0001"); got != 3 {
		t.Fatalf("存量号记了件的按件数：%d", got)
	}
	if got := legacy.AttireOwned("Tab_b_helmet0001"); got != 1 {
		t.Fatalf("存量号其余图纸仍是 1 件：%d", got)
	}
	strict := &RoleState{AttireCollectStrict: true, AttireCollected: map[string]int32{"Tab_b_cloth0001": 2}}
	if strict.AttireOwned("Tab_b_cloth0001") != 2 || strict.AttireOwned("Tab_b_helmet0001") != 0 {
		t.Fatalf("记账的号应按存档：%d %d", strict.AttireOwned("Tab_b_cloth0001"), strict.AttireOwned("Tab_b_helmet0001"))
	}
	if got := (&RoleState{AttireCollectStrict: true}).AttireOwned("Tab_b_cloth0001"); got != 0 {
		t.Fatalf("记账的号没记过件＝未收藏：%d", got)
	}
}

// 建号出来的号是记账的号；标记随档走（键名 attireCollectStrict）；没有这个键的旧档＝存量号。
func TestBuildRoleStateAttireCollectStrict(t *testing.T) {
	state, err := BuildRoleState(DefaultBook, 1, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if !state.AttireCollectStrict {
		t.Fatal("建号应打上图纸记账标记")
	}
	raw, err := MarshalRoleState(state)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(raw, `"attireCollectStrict":true`) {
		t.Fatalf("标记应落盘（键名 attireCollectStrict）：%s", raw[:min(len(raw), 400)])
	}
	back, err := UnmarshalRoleState(raw)
	if err != nil || !back.AttireCollectStrict {
		t.Fatalf("往返后标记丢了：%v %t", err, back.AttireCollectStrict)
	}
	legacy := state // 12-16 之前存的档：没有这个键
	legacy.AttireCollectStrict = false
	oldRaw, err := MarshalRoleState(legacy)
	if err != nil || strings.Contains(oldRaw, "attireCollectStrict") {
		t.Fatalf("存量号不应带标记键：%v %s", err, oldRaw[:min(len(oldRaw), 200)])
	}
	old, err := UnmarshalRoleState(oldRaw)
	if err != nil || old.AttireCollectStrict {
		t.Fatalf("没有标记的旧档应是存量号：%v %t", err, old.AttireCollectStrict)
	}
}

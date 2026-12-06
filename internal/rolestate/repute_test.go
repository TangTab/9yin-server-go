package rolestate

// repute_test.go 声望/历练累加与登录簇行推。

import (
	"testing"
)

func TestAddReputeAndLiveGroove(t *testing.T) {
	var s RoleState
	row, total, added := s.AddRepute("repute_jianghu", 10)
	if row != 0 || total != 10 || !added {
		t.Fatalf("首次声望应加行: row=%d total=%d added=%v", row, total, added)
	}
	row, total, added = s.AddRepute("repute_jianghu", 20)
	if row != 0 || total != 30 || added {
		t.Fatalf("已有声望应累加: row=%d total=%d added=%v", row, total, added)
	}
	row, total, added = s.AddRepute("repute_school", 5)
	if row != 1 || total != 5 || !added {
		t.Fatalf("另一种声望应另起一行: row=%d total=%d added=%v", row, total, added)
	}
	if total, ok := s.AddLiveGroove(5, 5000); !ok || total != 5000 {
		t.Fatalf("历练累加 = %d %v", total, ok)
	}
	if total, ok := s.AddLiveGroove(5, 10000); !ok || total != 15000 {
		t.Fatalf("历练再累加 = %d %v", total, ok)
	}
	if _, ok := s.AddLiveGroove(0, 1); ok {
		t.Fatal("下标 0 不应累加")
	}
	if _, ok := s.AddLiveGroove(6, 1); ok {
		t.Fatal("下标 6 不应累加")
	}
}

// TestAddLiveGrooveCapClamp 历练槽上限钳制（999 点=999000 毫；2433 线
// livepoint-conversion.md）。
func TestAddLiveGrooveCapClamp(t *testing.T) {
	s := &RoleState{}
	if total, ok := s.AddLiveGroove(1, 1_500_000); !ok || total != LiveGrooveCap {
		t.Fatalf("超限累加 = %d %v, want %d", total, ok, LiveGrooveCap)
	}
	if total, _ := s.AddLiveGroove(1, 500_000); total != LiveGrooveCap {
		t.Fatalf("已满槽再累加 = %d, want %d", total, LiveGrooveCap)
	}
	// 扣减穿底钳 0。
	if total, _ := s.AddLiveGroove(1, -2_000_000); total != 0 {
		t.Fatalf("负向扣减 = %d, want 0", total)
	}
}

// TestAddLivePoints 点历练五级槽起往下填（×1000 毫、槽 5 → 1、单次 1..999 点、
// 全满溢出丢弃——GM add_livepoint 同形）。
func TestAddLivePoints(t *testing.T) {
	s := &RoleState{LiveGrooves: [6]int32{0, 0, 0, 400_000, 999_000, 599_000}}
	// 槽 5 余 400 点、槽 4 已满、槽 3 余 599 点：发 700 点 → 槽 5 填满、跳过槽 4、槽 3 进 300 点。
	if added := s.AddLivePoints(700); added != 700_000 {
		t.Fatalf("入槽毫数 = %d, want 700000", added)
	}
	if s.LiveGrooves[5] != LiveGrooveCap || s.LiveGrooves[3] != 700_000 {
		t.Fatalf("落槽 = %d/%d, want 999000/700000", s.LiveGrooves[5], s.LiveGrooves[3])
	}
	if s.LiveGrooves[1] != 0 || s.LiveGrooves[2] != 0 {
		t.Fatalf("五级起填，一 / 二级槽不该动: %d/%d", s.LiveGrooves[1], s.LiveGrooves[2])
	}
	// 单次上限 999 点。
	s2 := &RoleState{}
	s2.AddLivePoints(5000)
	if s2.LiveGrooves[5] != 999_000 {
		t.Fatalf("单次超 999 点应钳: %d", s2.LiveGrooves[5])
	}
	// 全满丢弃。
	s3 := &RoleState{LiveGrooves: [6]int32{1: LiveGrooveCap, 2: LiveGrooveCap, 3: LiveGrooveCap, 4: LiveGrooveCap, 5: LiveGrooveCap}}
	if added := s3.AddLivePoints(1); added != 0 || s3.HasLiveSpace() {
		t.Fatalf("全满应丢弃: added=%d", added)
	}
}

package rolestate

import "testing"

// WuJiToggleActive：激活 / 再激活不算变化也不重复 / 别组并存 / 同组互斥 / 取消 / 取消
// 没激活的不算变化；WuJiWorn 空格的 0 不算穿着。
func TestWuJiToggleActive(t *testing.T) {
	st := &RoleState{}
	if st.WuJiToggleActive(5, false, nil) {
		t.Fatal("取消一个没激活的不该算变化")
	}
	if !st.WuJiToggleActive(5, true, []int32{5, 6}) || len(st.WuJi.Active) != 1 || st.WuJi.Active[0] != 5 {
		t.Fatalf("激活 5: %v", st.WuJi.Active)
	}
	if st.WuJiToggleActive(5, true, []int32{5, 6}) || len(st.WuJi.Active) != 1 {
		t.Fatalf("再激活一次不该重复: %v", st.WuJi.Active)
	}
	if !st.WuJiToggleActive(7, true, []int32{7}) || len(st.WuJi.Active) != 2 {
		t.Fatalf("别组并存: %v", st.WuJi.Active)
	}
	if !st.WuJiToggleActive(6, true, []int32{5, 6}) {
		t.Fatal("同组互斥应算变化")
	}
	if got := st.WuJi.Active; len(got) != 2 || got[0] != 7 || got[1] != 6 {
		t.Fatalf("同组顶掉: %v", got)
	}
	if !st.WuJiToggleActive(7, false, nil) || len(st.WuJi.Active) != 1 || st.WuJi.Active[0] != 6 {
		t.Fatalf("取消 7: %v", st.WuJi.Active)
	}
	if !st.WuJiWorn(6) || st.WuJiWorn(5) {
		t.Fatal("激活中的算穿着")
	}
	st.WuJi.Slots[0] = []int32{0, 3}
	if !st.WuJiWorn(3) || st.WuJiWorn(0) {
		t.Fatal("栏里穿着的算穿着，空格的 0 不算")
	}
}

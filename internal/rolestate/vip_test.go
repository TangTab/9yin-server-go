package rolestate

// vip_test.go VIP 域方法回归（设计书 §四：续期基准 max(now,end)、懒判到期、
// 累计封顶、越界防御）。

import (
	"testing"
	"time"
)

func TestVipAddDaysRenewal(t *testing.T) {
	st := &RoleState{}
	now := time.Unix(1_700_000_000, 0)
	// 未开启：从 now 起算。
	end := st.VipAddDays(VipTypeNormal, 30, now)
	if want := now.Unix() + 30*86400; end != want {
		t.Fatalf("未开启续期 end=%d want=%d", end, want)
	}
	// 在期续费：从 end 顺延。
	end2 := st.VipAddDays(VipTypeNormal, 30, now.Add(10*86400*time.Second))
	if want := end + 30*86400; end2 != want {
		t.Fatalf("在期续费 end=%d want=%d（应从旧到期顺延）", end2, want)
	}
	// 过期重启：基准回落 now。
	later := time.Unix(end2+86400, 0)
	end3 := st.VipAddDays(VipTypeNormal, 7, later)
	if want := later.Unix() + 7*86400; end3 != want {
		t.Fatalf("过期重启 end=%d want=%d（应从 now 起算）", end3, want)
	}
	// 累计：30+30+7 天。
	if want := int64(67 * 86400); st.VipTotal[VipTypeNormal] != want {
		t.Fatalf("累计=%d want=%d", st.VipTotal[VipTypeNormal], want)
	}
}

func TestVipAddDaysGuard(t *testing.T) {
	st := &RoleState{}
	now := time.Unix(1_700_000_000, 0)
	if got := st.VipAddDays(0, 30, now); got != 0 {
		t.Fatalf("型 0 应拒（got=%d）", got)
	}
	if got := st.VipAddDays(VipTypeCount, 30, now); got != 0 {
		t.Fatalf("型越界应拒（got=%d）", got)
	}
	if got := st.VipAddDays(VipTypeJingXiu, -5, now); got != 0 {
		t.Fatalf("负天数应拒（got=%d）", got)
	}
}

func TestVipActiveAndOff(t *testing.T) {
	st := &RoleState{}
	now := time.Unix(1_700_000_000, 0)
	if st.VipActiveAt(VipTypeNormal, now) {
		t.Fatal("未开启不应在期")
	}
	st.VipAddDays(VipTypeNormal, 1, now)
	if !st.VipActiveAt(VipTypeNormal, now) {
		t.Fatal("开启后应在期")
	}
	if st.VipActiveAt(VipTypeNormal, now.Add(2*86400*time.Second)) {
		t.Fatal("过期后应回落")
	}
	// off：end 清零、累计保留。
	st.VipOff(VipTypeNormal)
	if st.VipEnd[VipTypeNormal] != 0 || st.VipTotal[VipTypeNormal] != 86400 {
		t.Fatalf("off 后 end=%d total=%d（want 0 / 86400）", st.VipEnd[VipTypeNormal], st.VipTotal[VipTypeNormal])
	}
	if st.VipActiveAt(VipTypeNormal, now) {
		t.Fatal("off 后不应在期")
	}
	// 越界防御。
	if st.VipActiveAt(0, now) || st.VipActiveAt(VipTypeCount, now) {
		t.Fatal("型越界应 false")
	}
}

func TestVipTotalCap(t *testing.T) {
	st := &RoleState{}
	now := time.Unix(1_700_000_000, 0)
	st.VipTotal[VipTypeNormal] = vipTotalCap - 100
	st.VipAddDays(VipTypeNormal, 30, now)
	if st.VipTotal[VipTypeNormal] != vipTotalCap {
		t.Fatalf("累计应封顶 int32（got=%d）", st.VipTotal[VipTypeNormal])
	}
}

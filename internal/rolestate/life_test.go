package rolestate

import (
	"testing"
	"time"
)

// 体力懒回复（life.go）：每满 3 秒回 1 点、夹到上限；起算点在未来（时钟回拨 / 坏档）
// 不倒扣。
func TestLifeEneTick(t *testing.T) {
	st := &RoleState{Life: LifeState{Ene: 40, EneAt: 1_000, Jobs: []LifeJob{{ID: "sh_kg", Level: 1}}}}
	now := time.Unix(1_000+3*7, 0)
	if ene, gained := st.LifeEneTick(now); ene != 47 || gained != 7 {
		t.Fatalf("7 个周期应回 7 点: %d %d", ene, gained)
	}
	st.Life.Ene, st.Life.EneAt = 98, now.Unix()
	if ene, gained := st.LifeEneTick(now.Add(30 * time.Second)); ene != 100 || gained != 2 {
		t.Fatalf("应夹到上限: %d %d", ene, gained)
	}
	st.Life.Ene, st.Life.EneAt = 50, now.Unix()+3600 // 起算点在未来
	if ene, gained := st.LifeEneTick(now); ene != 50 || gained != 0 {
		t.Fatalf("起算点在未来不该倒扣: %d %d", ene, gained)
	}
	if ene, gained := (&RoleState{}).LifeEneTick(now); ene != 0 || gained != 0 {
		t.Fatalf("没学过职业恒 0: %d %d", ene, gained)
	}
}

// 新手保护对生活职业是单向的（freshman.go）：学第一门即脱离，放弃到一门不剩也不回来。
func TestLifeJobLeavesFreshMan(t *testing.T) {
	st := &RoleState{FreshManSettled: true}
	if !FreshManProtected(st) {
		t.Fatal("没学过职业应受保护")
	}
	st.AddLifeJob("sh_kg", 100, 20)
	if FreshManProtected(st) {
		t.Fatal("学第一门职业应脱离保护")
	}
	st.RemoveLifeJob("sh_kg")
	if !st.FreshManLeft || FreshManProtected(st) {
		t.Fatalf("放弃后不该回到保护: 标 %v 保护 %v", st.FreshManLeft, FreshManProtected(st))
	}
}

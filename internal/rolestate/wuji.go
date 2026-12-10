package rolestate

// wuji.go 武技面板的存档态（玩法在 fssoloworld/wuji.go，数据在 wujidata）。
//
// 两个穿戴栏（栏 1 连招 / 打断、栏 2 增强）各是一串已解锁的格：下标＝格号，
// 值＝这一格穿戴的武技号（0＝空格）；解锁下一格花武技点（WuJiSpent）。特效类
// 武技不占格，激活中的记在 Active（同激活分组只能激活一个）。

// WuJiState 武技面板的存档态。
type WuJiState struct {
	Learned []int32    `json:"learned,omitempty"` // 已学的武技（默认学会的＋武技书）
	Slots   [2][]int32 `json:"slots"`             // 栏 1 / 栏 2 已解锁的格：每格穿戴的武技号，0＝空格
	Active  []int32    `json:"active,omitempty"`  // 激活中的特效类武技
}

// WuJiLearned 是否学过这个武技。
func (s *RoleState) WuJiLearned(id int32) bool {
	for _, learned := range s.WuJi.Learned {
		if learned == id {
			return true
		}
	}
	return false
}

// WuJiWorn 这个武技是否正穿着（在两个穿戴栏的某一格里）或在激活中（空格的 0 不算）。
func (s *RoleState) WuJiWorn(id int32) bool {
	if id <= 0 {
		return false
	}
	for bar := range s.WuJi.Slots {
		for _, worn := range s.WuJi.Slots[bar] {
			if worn == id {
				return true
			}
		}
	}
	for _, active := range s.WuJi.Active {
		if active == id {
			return true
		}
	}
	return false
}

// WuJiToggleActive 激活 / 取消激活一个特效类武技。on 时把同组的 others 一并取消
// （同组互斥）；off 时只摘自己。返回是否有变化（本来就在 / 本来就不在是没变化）。
func (s *RoleState) WuJiToggleActive(id int32, on bool, others []int32) bool {
	next := make([]int32, 0, len(s.WuJi.Active)+1)
	changed, present := false, false
	for _, active := range s.WuJi.Active {
		drop := false
		if active == id {
			present = true
			drop = !on // 取消时摘自己；再激活一次留着
		} else if on {
			for _, other := range others {
				if other == active {
					drop = true // 被同组的顶掉
					break
				}
			}
		}
		if drop {
			changed = true
			continue
		}
		next = append(next, active)
	}
	if on && !present {
		next = append(next, id)
		changed = true
	}
	if !changed {
		return false
	}
	s.WuJi.Active = next
	return true
}

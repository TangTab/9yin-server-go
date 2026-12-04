package rolestate

// vip.go 名俊/精修域的方法面（字段在 rolestate.go VIP 域；行为链在
// fssoloworld/vip.go——GM vip / 名俊卡使用 / 692 套装尾段的精修门控）。
//
// 口径（docs/reference/名俊与精修VIP系统设计书.md §四）：
//   - 到期懒判：所有在期检查走 VipActive（end > now），没有到期 tick——
//     判定点（历练转化 / GM 读数 / vip_info_rec 行 status）自然回落；
//   - 续期基准 max(now, end)：在期续费顺延、过期重启从现在起算；
//   - VipTotal 累计秒对 int32 封顶（vip_info_rec 第 4 列是 int32）。

import "time"

// VIP 型（util_vip.lua VT_NORMAL/VT_JINGXIU；数组下标即型值，0 弃用）。
const (
	VipTypeNormal  int32 = 1 // 江湖名俊（历练转化无损等）
	VipTypeJingXiu int32 = 2 // 少侠精修（套装栏 / 梳妆阁套装路径）
	VipTypeCount         = 3
)

// vipTotalCap 累计秒封顶（int32 列防溢出；≈68 年）。
const vipTotalCap = int64(2_147_483_647)

// VipAddDays 续期 N 天：base = max(now, VipEnd[t])，end = base + N×86400，
// total += N×86400（封顶）。返回新到期 epoch 秒；t 越界原样返回现值。
func (s *RoleState) VipAddDays(t int32, days int32, now time.Time) int64 {
	if t < 1 || int(t) >= VipTypeCount || days <= 0 {
		return 0
	}
	base := now.Unix()
	if s.VipEnd[t] > base {
		base = s.VipEnd[t]
	}
	add := int64(days) * 86400
	s.VipEnd[t] = base + add
	if total := s.VipTotal[t] + add; total > vipTotalCap {
		s.VipTotal[t] = vipTotalCap
	} else {
		s.VipTotal[t] = total
	}
	return s.VipEnd[t]
}

// VipActive 在期懒判（end > now；t 越界 false）。
func (s *RoleState) VipActive(t int32) bool {
	if t < 1 || int(t) >= VipTypeCount {
		return false
	}
	return s.VipEnd[t] > time.Now().Unix()
}

// VipActiveAt 指定时刻的在期判定（测试缝；生产走 VipActive）。
func (s *RoleState) VipActiveAt(t int32, now time.Time) bool {
	if t < 1 || int(t) >= VipTypeCount {
		return false
	}
	return s.VipEnd[t] > now.Unix()
}

// VipOff 直关（end 清零；total 保留累计）。t 越界不动。
func (s *RoleState) VipOff(t int32) {
	if t < 1 || int(t) >= VipTypeCount {
		return
	}
	s.VipEnd[t] = 0
}

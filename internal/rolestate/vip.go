package rolestate

// vip.go 名俊 / 精修（VIP 域）的存档面：下标＝VIP 型，与客户端
// util_vip.lua 的 VT_* 常量同值（1 江湖名俊 VT_NORMAL、2 少侠精修
// VT_JINGXIU；0 弃用）。到期懒判——判定点（历练转化、vip_info_rec 行的
// status 列、GM 读数）现算，不需要到期 tick。

import "math"

const (
	// VipTypeNormal 江湖名俊（VT_NORMAL）。
	VipTypeNormal int32 = 1
	// VipTypeJingXiu 少侠精修（VT_JINGXIU）。
	VipTypeJingXiu int32 = 2
	// VipTypeCount VIP 型数（下标 0 弃用）。
	VipTypeCount = 3

	// vipDaySeconds 一天的秒数。
	vipDaySeconds int64 = 86400
	// vipTotalCap 累计秒数上限（存档口径；VipAddDays 只按整天累加，折算天后
	// 远够 int32 列——见 VipTotalDays）。
	vipTotalCap int64 = math.MaxInt32
)

// Vip 名俊 / 精修的玩家状态：End 到期 epoch 秒（0＝从未开启或已直关）；
// Total 累计开启秒数（关闭不清——客户端「累计名俊时间」的显示源；下发折算天，
// 见 VipTotalDays）。
type Vip struct {
	End   [VipTypeCount]int64 `json:"end"`
	Total [VipTypeCount]int64 `json:"total"`
}

// vipIndex VIP 型 → 数组下标；越界（含 0）返回 -1。
func vipIndex(t int32) int {
	if t <= 0 || t >= VipTypeCount {
		return -1
	}
	return int(t)
}

// VipAddDays 续期 days 天：base = max(now, End)，End = base + days×86400，
// Total 累加（对 int32 上限封顶）。返回新的到期时刻；型越界或 days ≤ 0
// 不动状态、返回现值。
func (s *RoleState) VipAddDays(t int32, days int32, nowUnix int64) int64 {
	i := vipIndex(t)
	if i < 0 {
		return 0
	}
	if days <= 0 {
		return s.Vip.End[i]
	}
	base := nowUnix
	if s.Vip.End[i] > base {
		base = s.Vip.End[i]
	}
	s.Vip.End[i] = base + int64(days)*vipDaySeconds
	s.Vip.Total[i] = min(s.Vip.Total[i]+int64(days)*vipDaySeconds, vipTotalCap)
	return s.Vip.End[i]
}

// VipTotalDays 累计开启天数（帧层 / 读数的下发口径）。客户端 form_vip_info.lua
// set_vip_time 把 vip_info_rec 的 VIR_TOTAL_TIME 直接填进 ui_vip_alltime
// 「江湖名俊累计时间：{@0:days} 天」——官服大号包该列样本＝38（2017 年到期
// 的号，38 天）；存档仍是秒（VipAddDays 只按整天累加），取值时折算。
func (s *RoleState) VipTotalDays(t int32) int64 {
	if i := vipIndex(t); i >= 0 {
		return s.Vip.Total[i] / vipDaySeconds
	}
	return 0
}

// VipActive 该 VIP 型此刻是否在期（End > now）；型越界 false。
func (s *RoleState) VipActive(t int32, nowUnix int64) bool {
	i := vipIndex(t)
	return i >= 0 && s.Vip.End[i] > nowUnix
}

// VipOff 直关：End 清零（Total 保留累计）。
func (s *RoleState) VipOff(t int32) {
	if i := vipIndex(t); i >= 0 {
		s.Vip.End[i] = 0
	}
}

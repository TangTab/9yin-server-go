// offlinetrustee.go 离线修炼（设计书 §7.6；C2S 811 受理 / 812 撤销）。
// 811 在退出窗里设：校验名俊在期、小时 1–4、三档每小时费用 10/25/40 黄金，
// 扣费后把意图写进离线档（StartUnix==0＝未起算，812 可退）。下线激活时化身
// 站 trusteepath 挂机点（LogicState 110 / OffLineState 23）到时结算转打工；
// 提前上线按已过整小时结算、余量丢。进度＝小时 ×
// offline_trustee_faculty[实力点数钳 1–60] × 转化比%，进主修炼位当前层、
// 最多升一级（官网「离线状态下只能将武学多修炼一级」）。
package fssoloworld

import (
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// trusteeRatioOf 三档每小时费用 → 转化比（%）：慢 10 / 中 30 / 快 50。
func trusteeRatioOf(worth int64) int {
	switch worth {
	case 40:
		return 50
	case 25:
		return 30
	case 10:
		return 10
	}
	return 0 // 非法档
}

// handleStartTrustee C2S 811 [小时, 每小时费用]：扣黄金、写意图（不推帧——
// 客户端设完就退出，资源批与黄金由下一登录整推）。
func (s *Server) handleStartTrustee(pl *Player, message entergen.CustomInbound) {
	if !s.requireRoleState(pl, clientCustomStartOfflineTrustee) {
		return
	}
	if len(message.Values) < 3 {
		return
	}
	hours := int(message.Values[1].Int32)
	worth := int64(message.Values[2].Int32)
	if hours < 1 || hours > 4 || trusteeRatioOf(worth) == 0 {
		return
	}
	// 名俊门（客户端 ui_jhhy_8 有门，服务端复核；静默拒绝）。
	if !s.vipActiveOf(&pl.roleState, rolestate.VipTypeNormal) {
		return
	}
	// 主修炼位是内功书才有去处（招式主修炼位一期不支持离线修炼）。
	if facultyBookOf(&pl.roleState, pl.roleState.FacultyName) == nil {
		return
	}
	if pl.roleState.Gold < worth*int64(hours) {
		return
	}
	if off := pl.roleState.Offline; off != nil && off.Trustee != nil && !off.Trustee.Settled {
		return // 已有待生效的离线修炼
	}
	pl.roleState.Gold -= worth * int64(hours)
	if pl.roleState.Offline == nil {
		pl.roleState.Offline = &rolestate.OfflineState{}
	}
	pl.roleState.Offline.Trustee = &rolestate.OfflineTrustee{
		Hours: hours, Worth: int(worth), Ratio: trusteeRatioOf(worth),
		Paid: worth * int64(hours),
	}
	s.pushCurrencies(pl)
	s.sendRoleSave(pl)
	s.trace("offline: %s 设离线修炼 %d 小时 ×%d 黄金/时（转化 %d%%）",
		pl.Name, hours, worth, trusteeRatioOf(worth))
}

// handleEndTrustee C2S 812：撤销未起算的离线修炼（退出窗里取消；退黄金。
// 已起算的不受理——结束＝自然到时）。
func (s *Server) handleEndTrustee(pl *Player) {
	if !s.requireRoleState(pl, clientCustomEndOfflineTrustee) {
		return
	}
	off := pl.roleState.Offline
	if off == nil || off.Trustee == nil || off.Trustee.StartUnix != 0 {
		return
	}
	paid := off.Trustee.Paid
	pl.roleState.Gold += paid
	off.Trustee = nil
	s.pushCurrencies(pl)
	s.sendRoleSave(pl)
	s.trace("offline: %s 撤销离线修炼（退 %d 黄金）", pl.Name, paid)
}

// trusteeSettle 结算（幂等，Settled 位挡重入）：已过整小时 × 速率 × 转化比%
// 进主修炼位当前层；到层顶升一级、余量丢；满层 / 无书 / 未起算＝零结算。
// 只动状态不发帧——化身侧与登录收尾共用，帧由登录整推。
func (s *Server) trusteeSettle(st *rolestate.RoleState, now time.Time) {
	off := st.Offline
	if off == nil {
		return
	}
	tr := off.Trustee
	if tr == nil || tr.Settled {
		return
	}
	tr.Settled = true
	if tr.StartUnix == 0 {
		return // 受理后没下线激活（服务重启丢了化身）：无进度不退款（A2）
	}
	end := now.Unix()
	if end > tr.EndUnix {
		end = tr.EndUnix
	}
	hours := (end - tr.StartUnix) / 3600
	if hours > int64(tr.Hours) {
		hours = int64(tr.Hours)
	}
	if hours <= 0 {
		return
	}
	catalog := s.offlineCatalogOf()
	if catalog == nil {
		return
	}
	gain := int64(catalog.TrusteeFaculty(int(st.JingMaiState.PowerLevel))) *
		hours * int64(tr.Ratio) / 100
	book := facultyBookOf(st, st.FacultyName)
	if gain <= 0 || book == nil || book.Level >= book.MaxLevel {
		return
	}
	book.Fill += int(gain)
	if book.Fill >= book.Total {
		s.facultyLevelUp(st, book) // +1 层、余量丢（facultyact.go）
	}
	s.trace("offline: 离线修炼结算 %s +%d 修炼度（%d 小时 × 转化 %d%%）",
		book.ConfigID, gain, hours, tr.Ratio)
}

// offlineTrusteeFinalize 上线收尾：结算并清未清的离线修炼（接管后 / 重启
// 丢了化身的登录路径）。
func (s *Server) offlineTrusteeFinalize(st *rolestate.RoleState) {
	if st.Offline == nil || st.Offline.Trustee == nil {
		return
	}
	s.trusteeSettle(st, time.Now())
	st.Offline.Trustee = nil
}

package fssoloworld

// faculty.go 修炼族（C2S 1006 FACULTY_INFO）+ 内修历练层 + 潜能赎回
//（C2S 235 LIVEPOINT_INFO）。状态机移植 2433 线 player_progress.go
// facultyReady/facultyBegin/facultyExit/advanceFaculty/livepointTick
//（form_faculty.lua 官方公式钉死）；各拍应答帧序按官服抓包重排（2026-11-29：
// 完整引导-女 t=545..916 普通内修 1→2 层、任务-入门 t=868..934 演武；解码
// 工具 tmp/faculty/）：
//
//	1006 子令  1 选书(string)——在修中先推 State=0/Style=0 → m191 13/23 →
//	          [View43,行] 增量帧 → 资源批（FacultyName＋进度面）→ m191 1
//	          （客户端开内修面板）。书行帧是 2433 线的补法（set_control_state
//	          立即解析武学对象读 Level，官服选书应答不带）：此前只在 21 之后
//	          刷行，是「先点一次演武才解锁内修按钮」的根因
//	         11 普通内修开始——（在修中：先推 State=0/Style=0）→ m191 13/23 →
//	          State=2/Style=1/FillSpeed＝曲线表速度（ng_* 172/min）→ m1
//	          [1,"8044",书,层+1]「开始修炼…第 N 层」→ m191 12
//	         12 停——State=0/Style=0/FillSpeed=0 → m191 13/23
//	         21/22 演武开始/停、23 选卡——facultyact.go
//	         24 重开脉冲——官服零应答；本服先发 FacultyName 清空帧再恢复
//	          （表单绑定器错过初值变更的补偿，2433 线）
//	         31/32 经脉流转上报——受理只回资源批
//	tick     facultyTick 1s：整分钟结算 fill=speed×分钟、耗修为与 fill
//	          等额（官服帧：每分钟 Faculty −172＝fill +172），余数留
//	          FacultyLastAdvance。
//	          非升级拍：资源批（Faculty＋进度面）→ [View43,行] 增量帧。
//	          升级拍（官服 847.442）：书行帧＋玩家 CurFillValue 先推溢出值
//	          （860）→ 升一层、余量丢弃（CurFillValue→0）、Total 取
//	          wuxuelevelinfo 曲线（缺行 +200 自然曲线）、MaxPower+20 → 升级
//	          簇（facultyact.go）→ 停修 State=0/Style=0 → m191 13/23/14
//	          （客户端弹「继续修炼 / 更换武功」；满层 m191 14 的第二值＝1），
//	          点继续才再发 11。修为耗尽自动停修：状态帧照发。
//	历练层   livepointTick 100s 步进：+1000 毫进第一个未满槽（五级槽起往下找，
//	         5×999000 上限；官服抓包里没有这一步累积，见 accrueLivepoint）
//	         → 每槽转化 full=base×(100+LiveSpeedPower)/100，普通档 70%
//	         进修为、30% 进潜能 HoldFaculty（黄金按 500/点赎回）
//	         入槽口径：任务奖励按奖励串档位（1344→一级 … 1340→五级）、禁地
//	         挑战奖励恒五级（官服 awardpack.ini 只有 LiveGroove_5）、顿悟
//	         五 → 一 先补空槽（rolestate.AddLiveInsight）
//	235      1 询价 → [235,1,500]；2 赎回 N 黄金×500 潜能转修为（越界
//	         静默拒）；3 修为兑换受理不实现
//
// 行级增量帧（0x10 isView=1 view=43）见 entergen.BookUpdateFrame。
//
// ★进度面两处都要发（2026-11-29 真机「内修进度不涨」）：内修面板 / 主界面
// 修炼小贴士 / 演武窗的进度条、层数、剩余时间只绑**玩家属性** CurFillValue /
// TotalFillValue / CurLevel / FillSpeed（form_wuxue_faculty.lua 等
// AddRolePropertyBind）；View43 书行的同名属性只刷武学面板(K)的书行。
// 此前运行期只推书行帧，面板停在进场值。官服帧（完整引导-女、任务-入门、
// 任务-入门2）：选书回 FillSpeed/FacultyName/CurLevel/CurFillValue/
// TotalFillValue，整分钟结算书行 CurFillValue 与玩家 CurFillValue 成对，
// 升级拍玩家 CurLevel/CurFillValue/TotalFillValue——由 sendFacultyState
// 的资源批携带（facultyProgressProps）。

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
)

// C2S 消息号。
const (
	clientCustomFaculty   int32 = 1006 // 修炼族 [1006, sub, …]
	clientCustomLivepoint int32 = 235  // 潜能赎回 [235, sub, …]
)

// 1006 子令。
const (
	facultySubConvertReady int32 = 1
	facultySubNormalBegin  int32 = 11
	facultySubNormalExit   int32 = 12
	facultySubActBegin     int32 = 21
	facultySubActExit      int32 = 22
	facultySubActPay       int32 = 23
	facultySubPulse        int32 = 24
)

// 修炼态常量（form_faculty.lua：控件只渲染状态 0 空闲与 2 转换中）。
const (
	facultyStateNone    int32 = 0
	facultyStateConvert int32 = 2
	// 风格：0 未在修（官服停修帧 FacultyStyle=0；客户端
	// check_wuxue_is_faculty 只认 1）/ 1 普通内修 / 2 演武。
	facultyStyleNone   int32 = 0
	facultyStyleNormal int32 = 1
	facultyStyleAct    int32 = 2
	grooveCount              = 5
)

var (
	// normalFacultyFillPerMinute 曲线缺行时的回退内修速度（每分钟修炼度）。
	// 正常取 wuxuelevelinfo.ini 第三列（facultySpeedOf）：ng_* 书 172＝
	// 官服 FillSpeed 下发值，也是客户端速度档位文案的基准
	//（form_tips_faculty.lua refresh_speed：FillSpeed≠表值就显示成
	//「稍快/较快」）。
	normalFacultyFillPerMinute = rule.Int32("Faculty", "NormalFacultyFillPerMinute", "Value", 200, "曲线缺行时的回退内修速度（每分钟修炼度）")
	facultyNaturalTotalStep    = rule.Int32("Faculty", "FacultyNaturalTotalStep", "Value", 200, "曲线缺行时每级 +200 自然曲线")
	livepointPriceDefault      = rule.Int32("Faculty", "LivepointPriceDefault", "Value", 500, "潜能赎回价缺省：N 黄金 → N×500 潜能转修为")
	livepointStepSeconds       = rule.Int("Faculty", "LivepointStepSeconds", "Value", 100, "历练转化一步的秒数（在线与离线化身同用）")
	livepointAccrueMillis      = rule.Int32("Faculty", "LivepointAccrueMillis", "Value", 1_000, "历练槽每次累积的量")
)

// stepsOf elapsed 里走了几个 step；step ≤ 0（表里填了 0）＝ 0 步。这几个步长当除数用，
// 不设防一个 0 就崩进程。
func stepsOf(elapsed, step time.Duration) int {
	if step <= 0 {
		return 0
	}
	return int(elapsed / step)
}

// grooveCap 历练槽上限（毫历练 999 点——rolestate.LiveGrooveCap 单一源）。
const grooveCap = rolestate.LiveGrooveCap

// livepointPriceOf 潜能赎回价（NINEYIN_LIVEPOINT_PRICE 覆盖，缺省 500
// ——2433 线 -livepoint-price 对应物）。
func livepointPriceOf() int32 {
	if v := strings.TrimSpace(os.Getenv("NINEYIN_LIVEPOINT_PRICE")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return int32(n)
		}
	}
	return livepointPriceDefault
}

// livepointVip NINEYIN_LIVEPOINT_VIP=true → 全员名俊：转化无损（缺省
// false=普通档 70% 进修为 30% 进潜能——2433 线 -livepoint-vip 对应物）。玩家级的
// 名俊在期（vip.go）另有判定，两者任一成立即无损。
func livepointVip() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("NINEYIN_LIVEPOINT_VIP")), "true")
}

// grooveBaseSpeed 各槽基础转化速度（毫/步）。
var grooveBaseSpeed = [grooveCount]int32{10, 20, 50, 100, 200}

// handleFaculty C2S 1006 修炼族（文件头子令表）。
func (s *Server) handleFaculty(pl *Player, message entergen.CustomInbound) {
	if !s.requireRoleState(pl, clientCustomFaculty) {
		return
	}
	if len(message.Values) < 2 || message.Values[1].Type != 2 {
		s.trace("faculty: 1006 需要整型子令 client=%d", pl.Conn1)
		return
	}
	st := &pl.roleState
	switch message.Values[1].Int32 {
	case facultySubConvertReady: // 1 选书
		if len(message.Values) < 3 || message.Values[2].Type != 6 || message.Values[2].Text == "" {
			s.trace("faculty: 1006/1 需要 ConfigID string client=%d", pl.Conn1)
			return
		}
		configID := message.Values[2].Text
		slot := facultySlotOf(st, configID)
		if slot == 0 {
			// 招式 / 轻功面板的「修炼」：主修炼位选招式或轻功实例（facultyskill.go /
			// facultytarget.go）。带第 4 参的是团练位（1＝设 / 2＝清，未建模），不动主
			// 修炼位；其余面板（阵法 / 暗器…）切换期间的选择流量静默——非内功 ConfigID
			// 不是会话损坏（2433 线同款不拆线）。
			if len(message.Values) < 4 {
				if !s.facultySelectSkill(pl, configID) {
					s.facultySelectQingGong(pl, configID)
				}
			}
			return
		}
		// 选书即停修（官服 任务-入门 927.012：在修中重选先推 State=0/
		// Style=0）；在演武中连姿态一起退。
		wasAct := st.FacultyState == facultyStateConvert && st.FacultyStyle == facultyStyleAct
		st.FacultyName = configID
		facultyStop(st)
		st.FacultyLastAdvance = time.Now()
		s.sendFacultyState(pl)
		if wasAct {
			s.facultyPose(pl, false)
		}
		s.sendFacultyReset(pl)
		s.sendFacultyBookUpdate(pl, slot)
		s.sendFacultyState(pl)
		s.sendFrames(pl, [][]byte{mustFacultyMessage(1, 0)})
	case facultySubNormalBegin: // 11 普通内修开始（内功书 / 招式 / 轻功同一拍，facultytarget.go）
		target, ok := s.facultyTargetOf(st)
		if !ok || !target.cultivatable() {
			s.trace("faculty: 无可修炼武学拒收 begin client=%d", pl.Conn1)
			return
		}
		// 在修中（普通内修重开 / 从演武切回）先推停修帧与退出演武姿态。
		wasAct := st.FacultyState == facultyStateConvert && st.FacultyStyle == facultyStyleAct
		if st.FacultyState == facultyStateConvert {
			facultyStop(st)
			s.sendFacultyState(pl)
		}
		if wasAct {
			s.facultyPose(pl, false)
		}
		// 风水宝地：开始时重算，变了就是应答的头两帧 CurPlaceList → FillSpeed（官服暮色
		// 362.026："6" → ""，172 → 172 数值相同也推）；没变这两帧都不发（place.go）。
		s.placeRefresh(pl, true)
		s.sendFacultyReset(pl)
		s.facultyBegin(pl, facultyStyleNormal)
		s.sendFacultyState(pl)
		// 「开始修炼<武学>第 N 层」：N＝正在冲的层（官服 1 层书发 2）。
		s.sendFacultyNotice(pl, "8044", entergen.CustomString(target.configID), entergen.CustomInt(int32(target.level)+1))
		s.sendFrames(pl, [][]byte{mustFacultyMessage(12, 0)})
	case facultySubNormalExit: // 12 停
		wasAct := st.FacultyState == facultyStateConvert && st.FacultyStyle == facultyStyleAct
		s.facultyExit(pl)
		s.sendFacultyState(pl)
		s.sendFacultyReset(pl)
		if wasAct {
			s.facultyPose(pl, false)
		}
	case facultySubActBegin: // 21 演武开始（facultyact.go）
		s.handleFacultyActBegin(pl)
	case facultySubActExit: // 22 演武停（facultyact.go）
		s.handleFacultyActExit(pl)
	case facultySubActPay: // 23 选卡结算（facultyact.go）
		s.handleFacultyActPay(pl, message)
	case facultySubPulse: // 24 重开脉冲
		if st.FacultyName != "" {
			if frame, err := playerPropertyFrame(pl,
				entergen.NamedProperty("FacultyName", entergen.StringValue(""))); err == nil {
				s.sendToClient(pl, frame)
			}
		}
		s.sendFacultyState(pl)
	case 31, 32: // 经脉流转上报：受理只回资源批
		s.sendFacultyState(pl)
	default:
		s.trace("faculty: 未支持子令 %d client=%d", message.Values[1].Int32, pl.Conn1)
	}
}

// handleLivepoint C2S 235 潜能赎回。
func (s *Server) handleLivepoint(pl *Player, message entergen.CustomInbound) {
	if !s.requireRoleState(pl, clientCustomLivepoint) {
		return
	}
	if len(message.Values) < 2 || message.Values[1].Type != 2 {
		return
	}
	st := &pl.roleState
	price := livepointPriceOf()
	switch message.Values[1].Int32 {
	case livepointSubGetInfo: // 1 询价
		if frame, err := entergen.CustomMessageFrame(clientCustomLivepoint,
			entergen.CustomInt(livepointSubGetInfo), entergen.CustomInt(price)); err == nil {
			s.sendToClient(pl, frame)
		}
	case livepointSubBuy: // 2 赎回：N 黄金 → N×price 潜能转修为
		if len(message.Values) < 3 || message.Values[2].Type != 2 {
			return
		}
		count := message.Values[2].Int32
		// 越界静默（count≤0/黄金不足/潜能不足；客户端同校验双保险）。
		if count <= 0 || st.Gold < int64(count) || st.HoldFaculty < count*price {
			return
		}
		st.Gold -= int64(count)
		st.HoldFaculty -= count * price
		st.Faculty += count * price
		if frame, err := playerPropertyFrame(pl,
			entergen.NamedProperty("CapitalType0", entergen.Int64Value(st.Gold))); err == nil {
			s.sendToClient(pl, frame)
		}
		s.sendFacultyState(pl)
		s.sendRoleSave(pl)
	case 3: // 修为兑换（form_faculty_exchange）：受理不实现
	default:
		s.trace("livepoint: 未支持子令 %d client=%d", message.Values[1].Int32, pl.Conn1)
	}
}

// livepoint 子令常量。
const (
	livepointSubGetInfo int32 = 1
	livepointSubBuy     int32 = 2
)

// facultySlotOf 修炼书的 View43 行号（1 基；0=未学）。
func facultySlotOf(st *rolestate.RoleState, configID string) uint16 {
	for i := range st.NeiGong {
		if st.NeiGong[i].ConfigID == configID {
			return uint16(i + 1)
		}
	}
	return 0
}

// facultyStop 停修：状态/风格/速度归零（选书、停、升级即停、演武开始的前导
// 都用它；时钟由调用方按需复位）。
func facultyStop(st *rolestate.RoleState) {
	st.FacultyState = facultyStateNone
	st.FacultyStyle = facultyStyleNone
	st.FacultyFillSpeed = 0
}

// facultyBegin 进入修炼态（调用方已校验主修炼位上的东西可修且未满层）：普通内修 FillSpeed
// ＝曲线表速度/分钟，演武 0——选卡后才结算；时钟从现在起算。
func (s *Server) facultyBegin(pl *Player, style int32) {
	st := &pl.roleState
	st.FacultyState = facultyStateConvert
	st.FacultyStyle = style
	st.FacultyFillSpeed = 0
	if style == facultyStyleNormal {
		st.FacultyFillSpeed = s.facultySpeedOf(st, st.FacultyName)
	}
	st.FacultyLastAdvance = time.Now()
}

// facultyExit 停止修炼（保留进度，停时钟）。
func (s *Server) facultyExit(pl *Player) {
	facultyStop(&pl.roleState)
	pl.roleState.FacultyLastAdvance = time.Now()
}

// facultyBookOf 修炼书（FacultyName 对应的书行；未选 / 未学 nil）。
func facultyBookOf(st *rolestate.RoleState, configID string) *rolestate.NeiGongBook {
	if configID == "" {
		return nil
	}
	for i := range st.NeiGong {
		if st.NeiGong[i].ConfigID == configID {
			return &st.NeiGong[i]
		}
	}
	return nil
}

// facultySyncSpeed 普通内修进行中而存档速度与曲线表不符（旧版写死 200、
// 换过数据根）时按表校正并补推 FillSpeed 单帧——存量档不用重新点开始；
// 登录批带出的旧值进场后一拍内对齐。
func (s *Server) facultySyncSpeed(pl *Player) {
	st := &pl.roleState
	if st.FacultyState != facultyStateConvert || st.FacultyStyle != facultyStyleNormal {
		return
	}
	speed := s.facultySpeedOf(st, st.FacultyName)
	if speed == st.FacultyFillSpeed {
		return
	}
	st.FacultyFillSpeed = speed
	if frame, err := playerPropertyFrame(pl,
		entergen.NamedProperty("FillSpeed", entergen.Int32Value(speed))); err == nil {
		s.sendToClient(pl, frame)
	}
}

// advanceFaculty 整分钟结算（tick 每秒调；余数留 FacultyLastAdvance——
// 重连/重启不丢部分时间）。每分钟 fill=速度、修为等额扣（官服帧：坐忘功
// 每分钟 CurFillValue +172、Faculty −172）。主修炼位上的东西——内功书 / 招式 /
// 轻功（facultytarget.go）——同一算法。返回（主修炼位、是否推进、是否到层顶）：
// 到层顶只推进状态，升级与停修的帧由调用方按升级拍发（facultyCapped）。
// 满层 / 层需求查不出 / 修为耗尽就地停修。
func (s *Server) advanceFaculty(pl *Player, now time.Time) (facultyTarget, bool, bool) {
	st := &pl.roleState
	if st.FacultyState != facultyStateConvert || st.FacultyStyle != facultyStyleNormal || st.FacultyFillSpeed <= 0 {
		st.FacultyLastAdvance = now
		return facultyTarget{}, false, false
	}
	if st.FacultyLastAdvance.IsZero() || now.Before(st.FacultyLastAdvance) {
		st.FacultyLastAdvance = now
		return facultyTarget{}, false, false
	}
	minutes := int32(now.Sub(st.FacultyLastAdvance) / time.Minute)
	if minutes <= 0 {
		return facultyTarget{}, false, false
	}
	st.FacultyLastAdvance = st.FacultyLastAdvance.Add(time.Duration(minutes) * time.Minute)
	target, ok := s.facultyTargetOf(st)
	if !ok || !target.cultivatable() {
		// 存量档里停在满层（或已不在的东西）上的内修：停修。
		facultyStop(st)
		return target, false, false
	}
	// 表速 × 分钟数＝这一拍进修度的量（修为 1:1 等额扣）；全服「内修转化
	// 倍率」（gm ratio faculty）整体放大。
	fill := ratioScale(int64(st.FacultyFillSpeed)*int64(minutes), &facultyRatio)
	if fill > int64(st.Faculty) {
		fill = int64(st.Faculty)
	}
	if fill <= 0 {
		// 修为耗尽：自动停修（时钟已对齐，防离线白攒）。
		facultyStop(st)
		return target, false, false
	}
	st.Faculty -= int32(fill)
	facultyTargetAddFill(st, &target, int(fill))
	return target, true, target.fill >= target.total
}

// facultyTick 修炼结算 tick（timerCheck 每秒）：普通内修整分钟结算（内功书 / 招式 /
// 轻功同一拍，行帧各走各的视图——facultytarget.go）。
//
//	非升级拍（官服 607.391）：资源批（Faculty＋玩家进度面）→ [视图,行] 增量帧。
//	升级拍（官服 847.442）：facultyCapped——行帧＋玩家进度面先推溢出值（860）→
//	升一层、余量丢弃（CurFillValue→0）→ 新层行帧 → 升级通知簇 → 停修
//	State=0/Style=0 → m191 13/23/14（弹「继续修炼 / 更换武功」，点继续才再发
//	11；满层 m191 14 第二值＝1）→ 升层后补推 → 存档。
//
// 风水宝地（place.go）：进场满一分钟的到期纠正；结算到期的那一拍先重算宝地（官服
// 暮色 2642.857：CurPlaceList → FillSpeed → 结算批，且这一拍就按新速度结算）。
// 修为耗尽自动停修（advanceFaculty 未推进）照发状态帧，否则客户端一直
// 显示内修中而进度不动。
func (s *Server) facultyTick() {
	now := time.Now()
	for _, pl := range s.players.Snapshot() {
		if pl.State != PlOnline || !pl.haveRoleState {
			continue
		}
		s.placeExpire(pl, now)
		s.facultyReconcileAct(pl)
		s.facultySyncSpeed(pl)
		if s.facultySettlementDue(&pl.roleState, now) {
			s.placeRefresh(pl, false)
		}
		wasConverting := pl.roleState.FacultyState == facultyStateConvert
		target, moved, capped := s.advanceFaculty(pl, now)
		if !moved {
			if wasConverting && pl.roleState.FacultyState != facultyStateConvert {
				s.sendFacultyState(pl)
				s.sendRoleSave(pl)
			}
			continue
		}
		if !capped {
			s.sendFacultyState(pl)
			s.sendFacultyRowProgress(pl, target)
			s.sendRoleSave(pl)
			continue
		}
		s.facultyCapped(pl, target)
	}
}

// facultySettlementDue 这一拍 advanceFaculty 会不会结算（条件与它的前半段同口径：
// 普通内修进行中、速度 > 0、时钟已到整分钟）。只在到期的那一拍重算风水宝地——
// 每秒都算就变成位移触发了。
func (s *Server) facultySettlementDue(st *rolestate.RoleState, now time.Time) bool {
	if st.FacultyState != facultyStateConvert || st.FacultyStyle != facultyStyleNormal || st.FacultyFillSpeed <= 0 {
		return false
	}
	if st.FacultyLastAdvance.IsZero() || now.Before(st.FacultyLastAdvance) {
		return false
	}
	return now.Sub(st.FacultyLastAdvance) >= time.Minute
}

// livepointTick 内修历练层 tick（timerCheck 每秒、100s 步进）：累积
// +1000 毫进首空槽 → 每槽转化（普通档 70% 修为 / 30% 潜能）。变化时
// 推 LiveGroove_N 单属性帧 + 资源批。
func (s *Server) livepointTick() {
	now := time.Now()
	for _, pl := range s.players.Snapshot() {
		if pl.State != PlOnline || !pl.haveRoleState {
			continue
		}
		st := &pl.roleState
		if st.LivepointLast.IsZero() || now.Before(st.LivepointLast) {
			st.LivepointLast = now
			continue
		}
		steps := stepsOf(now.Sub(st.LivepointLast), time.Duration(livepointStepSeconds)*time.Second)
		if steps <= 0 {
			continue
		}
		st.LivepointLast = st.LivepointLast.Add(time.Duration(steps) * time.Duration(livepointStepSeconds) * time.Second)
		grooveChanged := false
		for step := 0; step < steps; step++ {
			grooveChanged = accrueLivepoint(st) || grooveChanged
			grooveChanged = convertLivepoint(st) || grooveChanged
		}
		if !grooveChanged {
			continue
		}
		id := pl.entergenIdentity()
		for index := 1; index <= grooveCount; index++ {
			if frame, err := entergen.TaskLiveGrooveFrame(id, index, st.LiveGrooves[index]); err == nil {
				s.sendToClient(pl, frame)
			}
		}
		s.sendFacultyState(pl)
		s.sendRoleSave(pl)
	}
}

// accrueLivepoint 在线累积（挂机给的历练＝五级历练）：+1000 毫进第一个未满
// 槽，五级槽起往下找（5 → 1；全满丢弃）。官服长抓包（任务-入门 38 分钟、大号
// 登陆2 13 分钟）的 100 秒步进只见转化不见累积——这条是 2433 线资料口径
// （在线每 100 秒 +1 点），保留。
func accrueLivepoint(st *rolestate.RoleState) bool {
	for i := grooveCount; i >= 1; i-- {
		if st.LiveGrooves[i] < grooveCap {
			st.LiveGrooves[i] = min(grooveCap, st.LiveGrooves[i]+livepointAccrueMillis)
			return true
		}
	}
	return false
}

// convertLivepoint 转化：每槽按官方公式扣毫历练产修为；普通档 70% 进
// 修为、30% 进潜能；名俊无损全进修为——玩家自己在期（名俊卡 / gm vip，
// vip.go）或全服总开关 NINEYIN_LIVEPOINT_VIP=true（form_faculty.lua：if not
// is_vip then speed = int(speed*0.7)——2433 线 -livepoint-vip 对应物）。
func convertLivepoint(st *rolestate.RoleState) bool {
	changed := false
	vip := livepointVip() || st.VipActive(rolestate.VipTypeNormal, time.Now().Unix())
	for i := 1; i <= grooveCount; i++ {
		if st.LiveGrooves[i] <= 0 {
			continue
		}
		// 官服公式：base ×（100 + 历练转化速度加成 %）/ 100；全服「历练转化速度
		// 倍率」（gm ratio livepoint）再整体放大这一步的转化量。
		full := ratioScale(int64(grooveBaseSpeed[i-1])*int64(100+st.LiveSpeedPower)/100, &livepointRatio)
		actual := int32(min(int64(st.LiveGrooves[i]), full))
		st.LiveGrooves[i] -= actual
		if vip {
			st.Faculty += actual
		} else {
			gain := actual * 7 / 10
			st.Faculty += gain
			st.HoldFaculty += actual - gain
		}
		changed = true
	}
	return changed
}

// sendFacultyState 修炼资源批（0x10 多属性：FacultyName/Faculty/FacultyState/
// FacultyStyle/HoldFaculty ＋ 选了书时的进度面 CurLevel/CurFillValue/
// TotalFillValue/FillSpeed）。内修面板、主界面修炼小贴士、演武窗的进度条与
// 剩余时间只绑这几个玩家属性——选书/开始/停止/每分钟结算/演武选卡都经
// 这里，缺了面板就停在进场值。
func (s *Server) sendFacultyState(pl *Player) {
	st := &pl.roleState
	props := []entergen.IndexedProperty{
		entergen.NamedProperty("FacultyName", entergen.StringValue(st.FacultyName)),
		entergen.NamedProperty("Faculty", entergen.Int32Value(st.Faculty)),
		entergen.NamedProperty("FacultyState", entergen.Int32Value(st.FacultyState)),
		entergen.NamedProperty("FacultyStyle", entergen.Int32Value(st.FacultyStyle)),
		entergen.NamedProperty("HoldFaculty", entergen.Int32Value(st.HoldFaculty)),
	}
	props = append(props, s.facultyProgressProps(st)...)
	frame, err := playerPropertyFrame(pl, props...)
	if err != nil {
		s.trace("faculty: 资源批编码失败: %v", err)
		return
	}
	s.sendToClient(pl, frame)
}

// facultyProgressProps 玩家进度面（官服帧同值）：CurLevel/CurFillValue/TotalFillValue
// 取主修炼位（内功书行 / 招式技能行 / 轻功行——facultyTargetOf），FillSpeed 取当前
// 内修速度（进行中＝曲线表值，否则 0）。没选 / 选的东西没学不发（官服新号这几位
// 保持默认 0）。
func (s *Server) facultyProgressProps(st *rolestate.RoleState) []entergen.IndexedProperty {
	target, ok := s.facultyTargetOf(st)
	if !ok {
		return nil
	}
	return []entergen.IndexedProperty{
		entergen.NamedProperty("CurLevel", entergen.Int32Value(int32(target.level))),
		entergen.NamedProperty("CurFillValue", entergen.Int32Value(int32(target.fill))),
		entergen.NamedProperty("TotalFillValue", entergen.Int32Value(int32(target.total))),
		entergen.NamedProperty("FillSpeed", entergen.Int32Value(st.FacultyFillSpeed)),
	}
}

// sendFacultyBookUpdate View43 行级增量帧（档行 NeiGongLevel 随等级）。
func (s *Server) sendFacultyBookUpdate(pl *Player, slot uint16) {
	st := &pl.roleState
	if slot == 0 || int(slot) > len(st.NeiGong) {
		return
	}
	book := st.NeiGong[slot-1]
	var neiGongLevel int32
	if row, ok := s.neiGongCatalogOf().VarPropRow(int32(book.StaticData), int32(book.Level)); ok {
		neiGongLevel = row.NeiGongLevel
	}
	frame, err := entergen.BookUpdateFrame(slot, book, neiGongLevel)
	if err != nil {
		s.trace("faculty: 行级增量帧编码失败 slot=%d: %v", slot, err)
		return
	}
	s.sendToClient(pl, frame)
	// 内功升级可能满足穴位开通规则（xuewei_activerule [内功] r=<层>;<穴>；
	// jingmai.go）——静默开穴；实力点数 / 称号（PowerLevel / LevelTitle）随
	// 单门最高点数重算（powerlevel.go）；点数四件变了发 player:
	// OnNeiGongPointsChanged（events.go neiGongChangedEvents）。
	s.neiGongChangedEvents(pl, nil)
}

// exactCustomInt double 值的精确整型判定（现网客户端把枚举以 double
// 发出；非精确整型或非 double/int 型返回 false）。
func exactCustomInt(value entergen.CustomInboundValue) (int32, bool) {
	switch value.Type {
	case 5: // double
		if value.Float64 == float64(int32(value.Float64)) {
			return int32(value.Float64), true
		}
		return 0, false
	case 2: // int32
		return value.Int32, true
	default:
		return 0, false
	}
}

// boolToInt 布尔转 m191 整值（facultyBool 同款）。
func boolToInt(v bool) int32 {
	if v {
		return 1
	}
	return 0
}

// ---- GM 动作（2433 线 livepoint-conversion.md：add_livepoint /
// set_hold_faculty / set_live_speed_power）----

// gmLivepointCommand gm livepoint <who> [points]：发 N 点历练（×1000 毫，五级
// 槽起往下填：5 → 1，1..999，全满溢出丢弃）；无参读当前五槽/修为/潜能/转化加成
// （五槽读数按一 → 五级档位序、单位毫）。
func (s *Server) gmLivepointCommand(nc net.Conn, pl *Player, who string, fields []string) {
	const usage = ">usage: gm livepoint <who> [points 1-999]\r"
	const groovesLabel = "grooves(毫,一/二/三/四/五级)=%d/%d/%d/%d/%d"
	st := &pl.roleState
	if len(fields) == 2 {
		fmt.Fprintf(nc, ">gm livepoint %s: "+groovesLabel+" faculty=%d hold=%d speedPower=%d%% vip=%v price=%d\r",
			who, st.LiveGrooves[1], st.LiveGrooves[2], st.LiveGrooves[3], st.LiveGrooves[4], st.LiveGrooves[5],
			st.Faculty, st.HoldFaculty, st.LiveSpeedPower, livepointVip(), livepointPriceOf())
		return
	}
	points, err := strconv.Atoi(fields[2])
	if err != nil || points < 1 || points > 999 {
		fmt.Fprint(nc, usage)
		return
	}
	added := st.AddLivePoints(int32(points))
	id := pl.entergenIdentity()
	for index := 1; index <= grooveCount; index++ {
		if frame, ferr := entergen.TaskLiveGrooveFrame(id, index, st.LiveGrooves[index]); ferr == nil {
			s.sendToClient(pl, frame)
		}
	}
	s.sendFacultyState(pl)
	s.sendRoleSave(pl)
	fmt.Fprintf(nc, ">gm livepoint %s: +%d 点历练入槽（%d 毫），"+groovesLabel+"\r",
		who, added/1000, added, st.LiveGrooves[1], st.LiveGrooves[2], st.LiveGrooves[3], st.LiveGrooves[4], st.LiveGrooves[5])
}

// gmFacultyCommand gm faculty <who> [amount]：加 N 点修为（走 facultyAdd——潜能
// 不动、夹 int32 上限防溢、推修炼资源批、落档）；无参读修为 / 潜能。
func (s *Server) gmFacultyCommand(nc net.Conn, pl *Player, who string, fields []string) {
	const usage = ">usage: gm faculty <who> [amount 1-2000000000]\r"
	st := &pl.roleState
	if len(fields) == 2 {
		fmt.Fprintf(nc, ">gm faculty %s: faculty=%d hold=%d\r", who, st.Faculty, st.HoldFaculty)
		return
	}
	amount, err := strconv.ParseInt(fields[2], 10, 64)
	if err != nil || amount < 1 || amount > 2_000_000_000 {
		fmt.Fprint(nc, usage)
		return
	}
	added := s.facultyAdd(pl, amount, nil)
	fmt.Fprintf(nc, ">gm faculty %s: +%d 修为 → faculty=%d hold=%d\r", who, added, st.Faculty, st.HoldFaculty)
}

// gmHoldFacultyCommand gm holdfaculty <who> <value>：潜能修为直设（≥0）。
func (s *Server) gmHoldFacultyCommand(nc net.Conn, pl *Player, who string, fields []string) {
	const usage = ">usage: gm holdfaculty <who> <value >=0>\r"
	if len(fields) < 3 {
		fmt.Fprint(nc, usage)
		return
	}
	value, err := strconv.ParseInt(fields[2], 10, 32)
	if err != nil || value < 0 {
		fmt.Fprint(nc, usage)
		return
	}
	pl.roleState.HoldFaculty = int32(value)
	s.sendFacultyState(pl)
	s.sendRoleSave(pl)
	fmt.Fprintf(nc, ">gm holdfaculty %s: holdFaculty=%d\r", who, pl.roleState.HoldFaculty)
}

// gmLiveSpeedCommand gm livespeed <who> <value>：转化速度加成 %（0..1000
// ——卦象效果等价物；转化公式 full=base×(100+power)/100）。
func (s *Server) gmLiveSpeedCommand(nc net.Conn, pl *Player, who string, fields []string) {
	const usage = ">usage: gm livespeed <who> <value 0-1000>\r"
	if len(fields) < 3 {
		fmt.Fprint(nc, usage)
		return
	}
	value, err := strconv.ParseInt(fields[2], 10, 32)
	if err != nil || value < 0 || value > 1000 {
		fmt.Fprint(nc, usage)
		return
	}
	pl.roleState.LiveSpeedPower = int32(value)
	if frame, ferr := playerPropertyFrame(pl,
		entergen.NamedProperty("LiveSpeedPower", entergen.Int32Value(pl.roleState.LiveSpeedPower))); ferr == nil {
		s.sendToClient(pl, frame)
	}
	s.sendFacultyState(pl)
	s.sendRoleSave(pl)
	fmt.Fprintf(nc, ">gm livespeed %s: liveSpeedPower=%d%%\r", who, pl.roleState.LiveSpeedPower)
}

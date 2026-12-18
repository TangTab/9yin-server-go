package fssoloworld

// 位置写回链（2433 线 rush_cast.go/motion.go 口径）：客户端移动上报
//（0x0A 67B 位移包 + 自定义消息 15 TVarList 移动上传）→ roleState.Position
// 内存权威 → 2s 节流 store 0x04 存档 + 下线兜底（entryClientClosed 既有）。
// 重登进场 0x1F/0x0D 即用存档位（enterContext State.Position）——
// 「走到哪重登回哪」，此前每次进场恒回出生点。

import (
	"math"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

// clientCustomMovementUpload C2S 15 移动上传（CLIENT_CUSTOMMSG_MOVE_SCENE，
// 2433 线 rush_cast.go:37）：[15, intent, state, x, y, z, destX, destZ,
// speed, orient, clock]；state 7=行走（长式 idx9=绝对朝向）/4=停/5=跳。
// state 7 另有轻功布局，见 movementUploadQingGongLayout。
const clientCustomMovementUpload int32 = 15

// movementUploadCoordMin 水平坐标与速度的分界：速度个位到十几，坐标几百上千。
const movementUploadCoordMin = 100

// movementUploadQingGongLayout C2S 15 目标点段是不是轻功布局。
//
// state=7 的长式有两套布局（2026-12-04 真机抓包 127-0-0-1-58848 全量分类）：
//
//	地面 [6]=tx  [7]=tz  [8]=速度  [9]=朝向
//	轻功 [6]=tx  [7]=ty  [8]=tz    [9]=速度
//
// 冲刺 / 滑翔里的位移帧都是轻功布局（目标点是三维的）。此前按「state=7 的 [9]
// 是绝对朝向」一刀切，轻功帧的速度（13.0 / 15.0）被当成朝向写进存档——段开始
// 坐标锚 m337 带着它下发，客户端就朝 13.0 rad（≡0.43）的方向冲刺（真机「第二段
// 被拉回第一段起跳处」）。第 8 位是速度还是水平坐标一分即知。
//
// 只对 state=7 判：静止心跳（state 5）是 [6]=0.0 [7]=校验串 [8]=时间戳，第 8 位
// 同样是个大数，但既无目的地也无朝向。两份真机抓包（会话 58848 / 65392，2658 条
// 15 上报）按此判零误判：其余各态（停 4 / 跳 8 / 空中 6）第 8 位都是速度。
func movementUploadQingGongLayout(values []entergen.CustomInboundValue) bool {
	if len(values) <= 8 {
		return false
	}
	if state, ok := values[2].ExactInt32(); !ok || state != 7 {
		return false
	}
	v, ok := customFloat(values[8])
	return ok && math.Abs(v) > movementUploadCoordMin
}

// clientCustomTaskMsg C2S 327 任务消息（CLIENT_CUSTOMMSG_TASK_MSG，
// 2433 线 official_login_align.go:54）：sub 6=已接任务列表同步。
const clientCustomTaskMsg int32 = 327

// positionSaveInterval 位置节流存档窗口（2433 线 saveLocation 2s 同款；
// 逐帧落库不可取，下线兜底覆盖窗口内丢失）。
const positionSaveInterval = 2 * time.Second

// validPlayerPosition 位移包同款有限性/界值校验（防畸形坐标污染存档；
// parseMotionPosition 界值同源：|x|/|z|≤10000、|y|≤3000、|orient|≤20）。
func validPlayerPosition(pos [4]float64) bool {
	for i, limit := range [4]float64{10000, 3000, 10000, 20} {
		v := pos[i]
		if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > limit {
			return false
		}
	}
	return true
}

// absorbPlayerPosition 移动上报收编：roleState.Position 内存权威更新 +
// NPC 视口对账 + 2s 节流存档。无 roleState 会话（未进场/replay 回退）
// 只做 NPC 对账不落库。切图在途（sceneSwitch）全丢弃——0x0C 后首个
// 0x0A 是旧场景过期活动（2433 定版坑）；传送门圆判定挂尾部。
func (s *Server) absorbPlayerPosition(pl *Player, pos [4]float64) {
	if !validPlayerPosition(pos) {
		return
	}
	if s.sceneSwitchInFlight(pl) {
		return
	}
	if s.npcTaskMoviePlaying(pl) {
		return // 任务影像（剧情副本）在播：副本期间的位移不收编（taskmovie.go）
	}
	s.npcReconcile(pl, pos)
	// 冲锋暂存中：位置上报驱动进带判定（无暂存即时返回）。
	s.rushOnReport(pl, pos[0], pos[1], pos[2])
	if !pl.haveRoleState {
		return
	}
	if pl.openLoot != nil && math.Hypot(pos[0]-pl.openLootPos[0], pos[2]-pl.openLootPos[2]) > lootMoveCloseThreshold {
		s.closeCorpseLootBox(pl, true)
	}
	pl.roleState.Position = pos
	s.lifeOnMove(pl, pos)      // 采集读条偏离打断 / 钓鱼离岸收竿（lifegather.go）
	s.taskSpawnOnMove(pl, pos) // 到点刷怪：走进任务步骤的区域触发器（taskspawn.go）
	if now := time.Now(); now.Sub(pl.posSaveAt) >= positionSaveInterval {
		pl.posSaveAt = now
		s.sendRoleSave(pl)
	}
	s.checkPortal(pl, pos)
}

// handleMovementUpload C2S 15 TVarList 移动上传：idx3..5 恒为 x/y/z（走/
// 停双态实证，2433 线 movement_echo_test.go 定版）；state=7 地面布局长式 idx9
// 为绝对朝向，其余态与轻功布局沿用存档朝向（停帧 idx6 是朝向增量不可用）。
func (s *Server) handleMovementUpload(pl *Player, message entergen.CustomInbound) {
	values := message.Values
	if len(values) < 6 {
		return
	}
	state, ok := values[2].ExactInt32()
	if !ok {
		return
	}
	var pos [4]float64
	for i := 0; i < 3; i++ {
		coordinate, ok := customFloat(values[3+i])
		if !ok {
			return
		}
		pos[i] = coordinate
	}
	pos[3] = pl.roleState.Position[3]
	// 轻功布局的 idx9 是速度：朝向沿用存档。
	airLayout := movementUploadQingGongLayout(values)
	if state == 7 && len(values) >= 10 && !airLayout {
		if orient, ok := customFloat(values[9]); ok {
			pos[3] = orient
		}
	}
	if state == 7 {
		if pl.openLoot != nil {
			s.closeCorpseLootBox(pl, true)
		}
		// 行走态位移＝玩家已不在剧情副本里（官服副本期间只有原地站立态
		// 上报）：任务影像在途态立即收尾，位移照常收编。
		s.npcTaskLocked(pl, func() {
			if pl.taskMovie != nil {
				s.npcTaskMovieEnd(pl, "玩家移动")
			}
		})
	}
	// 大轻功钩子（收编位置之前）：入场信号、段结束提前收段、落地四判据、
	// 自机航点（qinggongland.go）。
	s.qingGongOnMovement(pl, message)
	if !s.playerRooted(pl) { // 定身 / 击晕 / 击倒中：行走上报不收编、不回显（control.go）
		s.absorbPlayerPosition(pl, pos)
	}
	if !pl.haveRoleState || pl.roleState.Position != pos {
		// 位置没被收编（越界 / 切图在途 / 任务影像在播 / 被定在原地）：停步照记——不记的话之前
		// 的走动中 / 空中态会卡到下一次走停，站着也用不了带读条的物品（67B 位移包同一口径，
		// custom.go）；行走上报不记（切图在途的是旧场景的过期活动）。
		if state == moveStateStop {
			pl.move.noteMoveState(moveStateStop, false)
		}
		return // 位置没被收编：不转发给旁观的客户端
	}
	// 本人回显 + 位移镜像（moveecho.go）：官服对每条位移上报（静止心跳除外）都回一条 0x21 给上报者本人。
	// 回显的那一条记录带出来：腾空各态转给旁观者的就是它。
	entry, echoed := s.notePlayerMove(pl, values, pos)
	s.itemReadInterruptOnMotion(pl) // 读条中途走动 / 腾空：打断（itemuse.go；位置没被收编的上报走不到这里）
	// 玩家互见（presence.go）：行走（state 7 地面布局：idx6/7 目的地、idx8 速度）转一条行走记录，
	// 停步 / 原地转向（state 4）转一条停止记录；起跳 8 / 腾空 6 / 轻功布局的 7（冲刺 / 滑翔）转本人
	// 回显的那一条物理记录（官服旁观者收的就是带跳跃 / 滑翔标志位的它，群战包 §9.7；2026-12-18 补，
	// 此前不转——旁观者眼里放轻功的人是走过去 / 站着不动的）。state 7 的轻功布局不能按地面布局读
	// （目标高度会被当成目的地 z、水平坐标 tz 当成速度）。起跳上报带的（跳跃速度, 重力）另记下来
	// （idx9 / idx10，之后地面记录的 Motion2 / 3 带着）。
	if state == moveStateAir && len(values) >= 11 {
		if jump, okJump := customFloat(values[9]); okJump {
			if gravity, okGravity := customFloat(values[10]); okGravity {
				s.presenceAirParams(pl, jump, gravity)
			}
		}
	}
	switch {
	case state == moveStateStop:
		s.presenceStop(pl, pos)
	case state == moveStateMove && len(values) >= 9 && !airLayout:
		speed, okSpeed := customFloat(values[8])
		destX, okX := customFloat(values[6])
		destZ, okZ := customFloat(values[7])
		if okSpeed && okX && okZ {
			s.presenceWalk(pl, pos[0], pos[1], pos[2], destX, destZ, speed)
		}
	case echoed && (state == moveStateTakeoff || state == moveStateAir || airLayout):
		s.presenceAir(pl, entry, pos, airLayout)
	}
}

// handleTaskMsg C2S 327 任务消息：sub 0=放弃任务 [0, 任务号] → 放弃簇
// （tasklife.go）；sub 6=客户端追踪列表 → 回置已接行的追踪标志（taskrecord.go，
// 官服：列表内各行连写 track=0、track=1）；其余子命令仅留痕。
func (s *Server) handleTaskMsg(pl *Player, message entergen.CustomInbound) {
	if len(message.Values) < 2 {
		return
	}
	sub, ok := message.Values[1].ExactInt32()
	if !ok {
		return
	}
	switch sub {
	case 0:
		taskID := int32(0)
		if len(message.Values) >= 3 {
			taskID, _ = message.Values[2].ExactInt32()
		}
		s.giveUpNPCTask(pl, int(taskID))
	case 6:
		list := ""
		if len(message.Values) >= 3 && message.Values[2].Type == 6 {
			list = message.Values[2].Text
		}
		s.handleTaskTraceList(pl, list)
	default:
		s.trace("task msg sub=%d client=%d (unhandled)", sub, pl.Conn1)
	}
}

// customFloat TVarList 数值取 float（f32/f64 双型；int 型不取——坐标域
// 无整型方言，宽容即污染）。
func customFloat(value entergen.CustomInboundValue) (float64, bool) {
	switch value.Type {
	case 4:
		return float64(value.Float32), true
	case 5:
		return value.Float64, true
	}
	return 0, false
}

package fssoloworld

// moveecho.go 位移上报镜像与本人回显（官服方言；技能*.pcapng 七包 1,836 条本人记录 +
// 女号包逐条对拍，工具 tmp/rushcheck/flags2.py）：
//
//   - 客户端每条 m15 位移上报（静止心跳除外）官服都回一条 0x21 位移记录给上报者本人。
//     地面走（state 7 地面布局）：目的地＝上报目的地、Y 取服务端位置、角度＝当前位置到目的地
//     的方向 atan2(dx,dz) 折到 [0,2π)、rotate＝±π；起跳 6 / 腾空 8 / 轻功飞行（state 7 轻功
//     布局）：目的地＝上报目的地（飞行取三维点、其余 Y 取服务端位置）、角度＝玩家朝向、
//     rotate＝0（268 条飞行上报的回显 rotate 全 0、角度取朝向而非航向）。停步（state 4）：
//     目的地＝上报位、角度＝上报朝向、速度 0。没有方向（目的地就是当前位置）的行进帧按
//     停止记录的取法。
//   - 标志位＝客户端 m15 的移动 id 原样回写（寻路族 0xA0000F01 / 0xA0000700，WASD 族
//     0x00000F01……）。id 低字节是移动类别：00 停 / 01 走 / 02 腾空 / 03 起跳 / 04 飞行；
//     服务端自己的冲刺同步条目是 0x4701 / 0x4704＝「冲刺样式 0x47 ＋ 地面跑 01 / 飞行 04」。
//   - 尾双槽 Motion2 / Motion3＝最近一条腾空上报（state 8）带的（跳跃速度, 重力），此后
//     每条记录都带着，直到下一次腾空上报改掉。
//   - 冲锋在途（c61 已发、未落地）行进上报不回显；冲刺同步条目与下一条本人回显同帧下发
//     （官服 91B 双条目 / 135B 三条目），其间没有回显时官服在 c61 后 0~234ms 单发——
//     这里 rushSyncFlushDelay 兜底单发，落地（m212）先到就作废。同步条目单发的那一条同时
//     转给看得到他的人（2026-12-18；此前旁观者那头的副本不跟着冲，落位才挪过去）。
//   - 腾空各态（起跳 6 / 腾空 8 / 轻功布局 7）的回显记录原样转给旁观者（presence.go
//     presenceAir；本人没回显的上报也不转）。
//   - 手动格挡期间整段静默（2433 真机：按住右键时的微小漂移被回显成行走记录，客户端
//     移动机看到行走意图即撤架势）。
//   - 67B 位移包（op0x0A 定长形态的停步上报）只记镜像、不回显——技能包里没有这种包，
//     官服对它回不回显无样本。
//   - 未做：官服走起步时的状态四连（586/645/646/750）——官服对每一拨行走上报都发，
//     不只走停迁移；本仓手动行走不依赖它，只在大轻功链里发。
//
// 位移镜像（离地状态 / 走动中 / 朝向 / 跳跃参数）只在事件循环上读写，不加锁；冲锋在途与待发
// 同步条目挂在会话锁下（冲锋定时器可能从定时器协程收尾）。

import (
	"math"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

// 客户端 m15 位移上报的 state（第 3 值）。
const (
	moveStateStop    = 4 // 停步 / 原地转向：[15, id, 4, x, y, z, 朝向, 时钟]
	moveStateIdle    = 5 // 静止心跳：[15, id, 5, x, y, z, 0, 校验串, 时钟]（空中 / 连走时也照发，不改镜像的空中态与走动中）
	moveStateTakeoff = 6 // 起跳：[15, id, 6, x, y, z, tx, tz, 速度, 时钟]
	moveStateMove    = 7 // 行走：地面 [.., tx, tz, 速度, 朝向, 时钟] / 轻功 [.., tx, ty, tz, 速度, i32, 时钟]
	moveStateAir     = 8 // 腾空：[15, id, 8, x, y, z, tx, tz, 水平速度, 跳跃速度, 重力, [i32], 时钟]
)

// rushSyncFlushDelay 冲刺同步条目的兜底单发时延（官服 c61 后 0~234ms 内必发）。
const rushSyncFlushDelay = 100 * time.Millisecond

// movingStaleWindow 走动中标志的时效：最近一条行走上报过去这么久还没等到停步上报，按已停
// 处理。连走时两条行走上报的间隔不均匀（官服 完整引导-女 40 段连走 p50 0.23s / 最大 2.54s；
// 本服真机抓包同形，最大 2.45s），窗口取最大间隔的两倍。兜的是上报被吞的情形——切图在途 /
// 任务影像 / 定身时位移上报不收编、传送之后客户端不再补停步——不兜的话「走动中」会卡到下一次
// 走停，站着也用不了带读条的物品。
const movingStaleWindow = 5 * time.Second

// moveEchoState 位移上报镜像（事件循环上读写，不加锁）。
type moveEchoState struct {
	known    bool      // 收到过可判定的位移上报
	airborne bool      // 空中态：起跳 6 / 腾空 8 / 轻功布局 7 置位；停步 4 / 地面走 7 复位；静止心跳 5 不动
	moving   bool      // 走动中：行走 7（含轻功布局）置位；停步 4 复位；起跳 / 腾空 / 静止心跳 5 不动
	moveAt   time.Time // 最近一条行走上报的时刻：走动中标志的时效起点（movingStaleWindow）
	face     float64   // 服务端认定的玩家朝向：停步上报的朝向 / 地面走记录的行进方向 / 服务端自己给玩家下的位置帧朝向
	air      [2]float32
}

// playerAirState 玩家是否处于空中态（起跳 / 腾空 / 轻功飞行中）：取位移镜像；没收到过
// 上报按落地。
func (s *Server) playerAirState(pl *Player) bool {
	return pl.move.known && pl.move.airborne
}

// playerMoving 玩家是否走动中（地面走 / 轻功飞行）：最近一条可判定的位移上报是行走、其后
// 没有停步上报，且那条行走上报还在时效内（movingStaleWindow）；没收到过上报按静止。起跳 /
// 腾空不改它（那两态归 playerAirState 判）。连走时客户端每一拨上报都是「停步 → 行走」成对
// 发（本服真机抓包），最后一拍落在行走上；真停下时只发一条停步。
func (s *Server) playerMoving(pl *Player) bool {
	return pl.move.known && pl.move.moving && time.Since(pl.move.moveAt) <= movingStaleWindow
}

// playerInMotion 玩家在动：走动中或空中态。带读条的物品移动中 / 空中不受理（itemuse.go）。
func (s *Server) playerInMotion(pl *Player) bool {
	return s.playerMoving(pl) || s.playerAirState(pl)
}

// playerAirborne 玩家的冲锋档位是否空中：空中态，或人比目标高出 rushAirborneHeight 以上
// （阈值说明见 skillrush.go）。只看「人高于目标」——坡地上打着高 1.4~1.7m 的目标仍是地面档。
func (s *Server) playerAirborne(pl *Player, casterY, targetY float64) bool {
	return s.playerAirState(pl) || casterY-targetY > rushAirborneHeight
}

// notePlayerFacing 服务端给玩家下位置帧（0x1F：冲锋落地 / 范围点地领头的位置对）时记朝向
// ——官服此后起跳 / 腾空回显的角度取它（技能4 230.265：受理簇朝地面点的 0x1F 之后回显
// 角度随之变成 0.9626）。按压 m211 / m220 / m212 自带的朝向不改它（同包：落地簇出招对的
// 朝向与 m212 朝向无关）。
func (s *Server) notePlayerFacing(pl *Player, orient float64) {
	pl.move.face = orient
}

// noteMoveState 位移镜像的空中态 / 走动中更新（m15 上报与 67B 位移包共用）。静止心跳
// （state 5）不改档位：客户端在空中、连走时也照发心跳（技能4 20.538 起跳后 y=7.45 处两条；
// 官服 659.368 之前连走中夹着两条），官服 5 次心跳后按压仍判空中档。不认识的态不计入镜像。
func (st *moveEchoState) noteMoveState(state int32, flight bool) bool {
	switch state {
	case moveStateTakeoff, moveStateAir:
		st.airborne = true
	case moveStateMove:
		st.airborne = flight
		st.moving, st.moveAt = true, time.Now()
	case moveStateStop:
		st.airborne, st.moving = false, false
	case moveStateIdle:
	default:
		return false
	}
	st.known = true
	return true
}

// notePlayerStop 67B 位移包的停步上报：只记镜像（落地 + 朝向），不回显。
func (s *Server) notePlayerStop(pl *Player, pos [4]float64) {
	pl.move.noteMoveState(moveStateStop, false)
	pl.move.face = pos[3]
}

// notePlayerMotion 67B 位移包的其余态上报：只记镜像，不回显。
func (s *Server) notePlayerMotion(pl *Player, state int32) {
	pl.move.noteMoveState(state, false)
}

// notePlayerMove 位移上报镜像 + 本人回显（位置收编之后调；位置没被收编的上报不回显）。返回
// 回显的记录与有没有回显（静止心跳 / 格挡期间 / 冲锋在途的行进上报不回显）：腾空各态转给
// 旁观者的就是这同一条（presenceAir，position.go）。
func (s *Server) notePlayerMove(pl *Player, values []entergen.CustomInboundValue, pos [4]float64) (entergen.AllDestEntry, bool) {
	if len(values) < 3 {
		return entergen.AllDestEntry{}, false
	}
	state, ok := values[2].ExactInt32()
	if !ok {
		return entergen.AllDestEntry{}, false
	}
	moveID, _ := values[1].ExactInt32()
	st := &pl.move
	flight := state == moveStateMove && movementUploadQingGongLayout(values)
	if !st.noteMoveState(state, flight) {
		return entergen.AllDestEntry{}, false
	}
	if state == moveStateAir && len(values) >= 11 {
		if jump, okJump := customFloat(values[9]); okJump {
			if gravity, okGravity := customFloat(values[10]); okGravity {
				st.air = [2]float32{float32(jump), float32(gravity)}
			}
		}
	}
	if state == moveStateIdle {
		return entergen.AllDestEntry{}, false
	}
	// 手动格挡期间整段静默。
	pl.parryMu.Lock()
	parrying := pl.parrying
	pl.parryMu.Unlock()
	if parrying {
		return entergen.AllDestEntry{}, false
	}
	entry, moving := moveEchoEntry(st, uint32(moveID), state, flight, pos, values)
	if moving && s.rushDashInFlight(pl) {
		return entergen.AllDestEntry{}, false // 冲锋在途：行进上报不回显
	}
	s.sendMoveEcho(pl, entry)
	return entry, true
}

// moveEchoEntry 一条位移上报对应的回显记录；moving＝行进记录（有方向且速度非零）。
func moveEchoEntry(st *moveEchoState, moveID uint32, state int32, flight bool, pos [4]float64, values []entergen.CustomInboundValue) (entergen.AllDestEntry, bool) {
	entry := entergen.AllDestEntry{DestX: float32(pos[0]), DestY: float32(pos[1]), DestZ: float32(pos[2]),
		DestOrient: float32(pos[3]), Motion2: st.air[0], Motion3: st.air[1], MoveFlags: moveID}
	if state == moveStateStop {
		if len(values) > 6 {
			if orient, ok := customFloat(values[6]); ok {
				entry.DestOrient = float32(orient)
			}
		}
		st.face = float64(entry.DestOrient)
		return entry, false
	}
	destX, destZ := pos[0], pos[2]
	destY := pos[1]
	speed := 0.0
	if len(values) > 8 {
		destX, _ = customFloat(values[6])
		destZ, _ = customFloat(values[7])
		if flight {
			// 轻功布局：[6..8] 是目的地 xyz，速度在 [9]。
			destY, _ = customFloat(values[7])
			destZ, _ = customFloat(values[8])
			if len(values) > 9 {
				speed, _ = customFloat(values[9])
			}
		} else {
			speed, _ = customFloat(values[8])
		}
	}
	dx, dz := destX-pos[0], destZ-pos[2]
	entry.Speed = float32(speed)
	moving := math.Hypot(dx, dz) > 0.05 && speed > 0.05
	if !moving {
		entry.DestOrient = float32(st.face) // 没有方向：角度取玩家朝向
		return entry, moving
	}
	entry.DestX, entry.DestY, entry.DestZ = float32(destX), float32(destY), float32(destZ)
	if state == moveStateMove && !flight {
		entry.DestOrient = normalizeOrient(towardOrient(pos[0], pos[2], destX, destZ))
		if presenceTurn(st.face, float64(entry.DestOrient)) < 0 {
			entry.Rotate = float32(-math.Pi)
		} else {
			entry.Rotate = float32(math.Pi)
		}
		st.face = float64(entry.DestOrient)
	} else {
		// 起跳 / 腾空 / 轻功飞行：角度取玩家朝向、rotate=0（抓包 268 条飞行上报的回显
		// rotate 全 0、角度取朝向而非航向）。
		entry.DestOrient = float32(st.face)
	}
	return entry, moving
}

// sendMoveEcho 本人回显：待发的冲刺同步条目排在最前，与本条同帧下发。
func (s *Server) sendMoveEcho(pl *Player, entry entergen.AllDestEntry) {
	ident := pl.wireIdent().orFixed()
	entries := []entergen.AllDestEntry{}
	if sync := s.takeRushSync(pl); sync != nil {
		sync.ObjectID, sync.OwnerID = ident.objectID, ident.ownerID
		entries = append(entries, *sync)
		s.presenceSend(pl, entergen.ServerAllDestFrame([]entergen.AllDestEntry{*sync}))
	}
	entry.ObjectID, entry.OwnerID = ident.objectID, ident.ownerID
	entries = append(entries, entry)
	if frame := entergen.ServerAllDestFrame(entries); len(frame) > 0 {
		s.sendToClient(pl, frame)
	}
}

// flushRushSync 冲刺同步条目兜底单发（授予后 rushSyncFlushDelay 仍没有本人回显可搭）。
func (s *Server) flushRushSync(pl *Player, seq int) {
	sync := s.takeRushSync(pl)
	if sync == nil {
		return
	}
	ident := pl.wireIdent().orFixed()
	sync.ObjectID, sync.OwnerID = ident.objectID, ident.ownerID
	if frame := entergen.ServerAllDestFrame([]entergen.AllDestEntry{*sync}); len(frame) > 0 {
		s.sendToClient(pl, frame)
		s.presenceSend(pl, frame) // 看得到他的人同样收这一条（旁观者那头的副本才会跟着冲）
	}
	s.trace("skill rush sync entry flushed seq=%d client=%d", seq, pl.Conn1)
}

// takeRushSync 取走待发的冲刺同步条目（没有＝nil），并停掉它的兜底定时器。
func (s *Server) takeRushSync(pl *Player) *entergen.AllDestEntry {
	st := &pl.combat
	st.mu.Lock()
	sync, timer := st.rushSync, st.rushSyncAt
	st.rushSync, st.rushSyncAt = nil, nil
	st.mu.Unlock()
	if timer != nil {
		timer.Stop()
	}
	return sync
}

// rushDashInFlight 冲锋在途（c61 已发、未落地）。
func (s *Server) rushDashInFlight(pl *Player) bool {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.rushDash
}

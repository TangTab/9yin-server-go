package fssoloworld

// qinggongland.go 大轻功的位置帧侧：入场信号（C2S 15 帧里带 int 20）、段结束
// 提前收段（位置帧静默缺口）、落地四判据（§9.7）、自机 0x21 航点回推（§9.8）、
// 两池 200ms 步进泵（§八）。
//
// 钩子挂在 handleMovementUpload 收编位置之前（position.go）；全部在事件循环
// 上跑，qinggongLink 不加锁。
//
// ⚠ 下标口径（§9.7）：本仓 msg15 地面布局是 [15, intent(=moveID), state, x, y, z,
// destX, destZ, speed, orient, clock]（idx8＝速度）；参考仓是 [15, moveID,
// state, x, y, z, tx, ty, tz, speed]。state=7 另有轻功布局 [6]=tx [7]=ty
// [8]=tz [9]=速度（movementUploadQingGongLayout，冲刺 / 滑翔的位移帧都是它）。
// 判据用到的列全部走下面的取值函数集中，先只依赖 y（idx4，三方一致）的判据 4
// 保底，真机抓包再校准其余三条。
//
// ⚠ 2026-12-04 真机（抓包 127-0-0-1-58848）：段开始坐标锚 m337 的朝向必须是
// 客户端 217/6 带上来的朝向——客户端拿它算本段冲刺方向。此前取存档朝向，而
// 存档朝向被轻功布局的速度污染成 13.0，第二段朝着 13.0 rad（≡0.43）冲、折回
// 第一段起跳处。见 qinggonglink.go qgAcceptRush。

import (
	"math"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

// qgMoveFrame 一条 C2S 15 位置帧的集中取值面。
type qgMoveFrame struct {
	moveID  int32
	hasMove bool
	state   int32
	x, y, z float64
	// destX / destZ / tz：地面布局 [6]=tx [7]=tz、[8]＝速度（tz 不适用）；轻功布局
	// （airLayout）[6]=tx [7]=ty [8]=tz [9]＝速度——此时 destZ 是目标高度、
	// tz 才是目标 z。
	destX     float64
	destZ     float64
	tz        float64
	hasTz     bool
	airLayout bool
	speed     float64 // 地面布局 idx8；轻功布局 idx9
	orient    float64 // idx9：只在 hasOrient 时是朝向
	hasOrient bool
	values    []entergen.CustomInboundValue
}

// parseQGMoveFrame 集中取值：列型不符的位按缺席处理（坐标域无整型方言）。
func parseQGMoveFrame(values []entergen.CustomInboundValue) (qgMoveFrame, bool) {
	if len(values) < 6 {
		return qgMoveFrame{}, false
	}
	var f qgMoveFrame
	f.values = values
	f.moveID, f.hasMove = values[1].ExactInt32()
	f.state, _ = values[2].ExactInt32()
	var ok [3]bool
	f.x, ok[0] = customFloat(values[3])
	f.y, ok[1] = customFloat(values[4])
	f.z, ok[2] = customFloat(values[5])
	if !ok[0] || !ok[1] || !ok[2] {
		return qgMoveFrame{}, false
	}
	if len(values) > 6 {
		f.destX, _ = customFloat(values[6])
	}
	if len(values) > 7 {
		f.destZ, _ = customFloat(values[7])
	}
	if len(values) > 8 {
		f.tz, f.hasTz = customFloat(values[8])
		f.speed, _ = customFloat(values[8])
	}
	f.airLayout = movementUploadQingGongLayout(values)
	if f.airLayout {
		f.speed = 0
		if len(values) > 9 {
			f.speed, _ = customFloat(values[9])
		}
	}
	// idx9 只在 state=7 地面布局长式里是朝向（position.go 同口径）：轻功布局是
	// 速度、起跳帧是跳跃速度、心跳帧是时间戳。
	if f.state == 7 && !f.airLayout && len(values) > 9 {
		f.orient, f.hasOrient = customFloat(values[9])
	}
	return f, true
}

// hasInt20 参数表里是否出现 int32 的 20（腾跃入场信号；扫描全表，不写死
// 下标——参考仓写死 Values[11]，而那一位在绝大多数腾跃帧里是 int64 时间戳，
// 条件几乎永不成立）。
func (f qgMoveFrame) hasInt20() bool {
	for _, value := range f.values {
		if v, ok := value.ExactInt32(); ok && v == 20 {
			return true
		}
	}
	return false
}

// qingGongOnMovement 大轻功的 msg15 钩子（absorbPlayerPosition 之前调用）。
func (s *Server) qingGongOnMovement(pl *Player, message entergen.CustomInbound) {
	if !pl.haveRoleState {
		return
	}
	frame, ok := parseQGMoveFrame(message.Values)
	if !ok {
		return
	}
	link := qgLinkOf(pl)
	now := time.Now()

	// 朝向追踪：相邻两帧的水平位移推算（位移 < 1cm 视为原地、沿用旧朝向）——
	// 段开始坐标锚在客户端没带朝向时的回落值（qinggonglink.go qgAcceptRush）。
	if link.headSeen {
		if dx, dz := frame.x-link.headPos[0], frame.z-link.headPos[2]; dx*dx+dz*dz > 0.0001 {
			link.heading = math.Atan2(dx, dz)
		}
	}
	link.headPos, link.headSeen = [3]float64{frame.x, frame.y, frame.z}, true

	// 入场信号：链首（段位 0 且刚腾跃）时参数表带 int 20 → 发一次（2 秒去重）。
	if frame.hasInt20() {
		s.qgEntrySignal(pl)
	}

	// 段结束提前收段：冲刺期间客户端位置帧静默（实测缺口 2.7~3.7s，正常帧
	// 间隔仅 130~260ms），恢复的第一帧就是播完那一刻。
	if link.qgRushing() && !link.lastPosAt.IsZero() &&
		now.Sub(link.lastPosAt) >= time.Duration(rushGapMS)*time.Millisecond {
		s.qgEarlySegmentEnd(pl)
	}

	// 落地四判据（任一命中即清链）。
	s.qgLandingCheck(pl, link, frame, now)

	// 自机航点回推（飞行窗口＝腾跃起到链清空；大轻功之外不发——官服抓包里
	// 对玩家对象的持续回推只出现在飞行窗口）。
	if link.qgActive() {
		s.qgSelfWaypoint(pl, link, frame, now)
	}

	// 位置帧追踪落账（下一帧的差分基线）。
	link.lastPos = [3]float64{frame.x, frame.y, frame.z}
	link.lastPosAt = now
}

// ---- 落地四判据（§9.7）----

// qgLandingCheck 四判据（§9.7 表）：全部在 C2S 15 上做；冲刺段接受后 1.5s 内
// 一律不判（起跳 / 冲刺起手那一刻心跳对的 y 本来就是稳的，判据 2 会当场误判
// 成落地 → 链被清 → 客户端随后的回落上报被当成真腾跃接受：多扣 25 点）。
func (s *Server) qgLandingCheck(pl *Player, link *qinggongLink, frame qgMoveFrame, now time.Time) {
	if !link.qgActive() && !s.qgHasBuff(pl, buffQGGliding) {
		// 链不活跃期间：只维护地面基准与心跳对（判据的事前账）。
		s.qgTrackGround(link, frame, now)
		return
	}
	if !link.lastRushAccept.IsZero() && now.Sub(link.lastRushAccept) < time.Duration(landSilenceMS)*time.Millisecond {
		return
	}
	landed := false
	switch {
	case frame.state == 7 && !frame.airLayout:
		// 判据 1：行走帧快路径（速度 < 8、目标 z 与当前 z 贴平）。轻功布局的
		// state 7 是冲刺 / 滑翔位移，不是行走。
		landed = frame.speed < 8 && math.Abs(frame.destZ-frame.z) <= 0.05
	case frame.state == 5:
		// 判据 2：静止心跳＋y 稳定（|y−上一对 y|<0.25 或 |y−地面基准|<0.25；
		// 本条与上一条心跳间隔 ≥3s 才算「新一对」——同对两成员 <1s 且 y 恒等）。
		if now.Sub(link.heartbeatAt) >= time.Duration(heartbeatPairMS)*time.Millisecond {
			if link.heartbeatSeen && math.Abs(frame.y-link.heartbeatY) < 0.25 {
				landed = true
			} else if link.groundSeen && math.Abs(frame.y-link.groundY) < 0.25 {
				landed = true
			}
		}
		link.heartbeatY, link.heartbeatAt, link.heartbeatSeen = frame.y, now, true
	case frame.state == 4:
		// 判据 3：姿态帧触地捷径（|y−地面基准|<1.5、距最近接受冲刺 >1s）。
		far := link.lastRushAccept.IsZero() || now.Sub(link.lastRushAccept) > time.Second
		landed = far && link.groundSeen && math.Abs(frame.y-link.groundY) < 1.5
	}
	// 判据 4：下降截停（不依赖地面基准，保底）——先出现一帧 Δy ≤ −0.25 进入
	// 下降态；此后连续 3 帧 Δy ∈ (−0.25, +0.8) 不再创新低 → 触地；Δy ≥ +0.8
	// 视为重新起跳、退出下降态。新段接受时复位（qgAcceptRush）。
	if !landed && !link.lastPosAt.IsZero() {
		deltaY := frame.y - link.lastPos[1]
		switch {
		case deltaY <= -0.25:
			link.descending, link.flatRun = true, 0 // 创新低
		case link.descending && deltaY >= 0.8:
			link.descending = false // 重新起跳
		case link.descending && deltaY > -0.25:
			link.flatRun++
			if link.flatRun >= 3 {
				landed = true
			}
		}
	}
	if !landed {
		return
	}
	// 落地帧的 y 顺手回写基准（自愈）。
	link.groundY, link.groundSeen = frame.y, true
	link.descending, link.flatRun = false, 0
	s.qgClearChain(pl, "落地检测")
}

// qgTrackGround 链外期间维护地面基准与心跳对账：链不活跃、新一对心跳、且
// moveID 高位不是 0xA0000000（空中缓降时的心跳 moveID 是 0xA0004C00，地面
// 站定是 0x00004C00）时记录 y。不过滤会把基准污染成空中高度，判据 2/3 之后
// 永远失效。
func (s *Server) qgTrackGround(link *qinggongLink, frame qgMoveFrame, now time.Time) {
	if frame.state == 5 {
		if now.Sub(link.heartbeatAt) >= time.Duration(heartbeatPairMS)*time.Millisecond { // 新一对
			link.heartbeatY, link.heartbeatSeen = frame.y, true
			airHigh := frame.hasMove && uint32(frame.moveID)&0xA0000000 == 0xA0000000
			if !airHigh {
				link.groundY, link.groundSeen = frame.y, true
			}
		}
		link.heartbeatAt = now
	}
}

// ---- 自机 0x21 航点回推（§9.8）----

// qgWaypointFallbackMoveID Extra 槽兜底（直线跑动）。
const qgWaypointFallbackMoveID = 13316

// qgSelfWaypoint 把玩家自己的位置回推成 0x21（客户端 QingGongBindState>0 的
// 分支按服务器 0x21 喂位移；不回推则按空格后角色笔直下坠、零水平位移）。
func (s *Server) qgSelfWaypoint(pl *Player, link *qinggongLink, frame qgMoveFrame, now time.Time) {
	ident := pl.wireIdent().orFixed()
	// 朝向基值：带绝对朝向的帧（地面行走长式）取帧值；既无目的地也无朝向的帧
	//（静止心跳 state 5：[6]=0.0 [7]=校验串 [8]=时间戳）取相邻位移帧推算的朝向，
	// 推算不出再沿用存档朝向——此前心跳帧的 [6]=0.0 被当成「原地转向到 0」。
	orient := pl.roleState.Position[3]
	if link.headSeen {
		orient = link.heading
	}
	if frame.hasOrient {
		orient = frame.orient
	}
	pos := struct{ x, y, z, orient float64 }{frame.x, frame.y, frame.z, orient}
	tx, tz := pos.x, pos.z
	hasTarget := false
	switch {
	case frame.airLayout:
		// 轻功布局：目标点 (tx, ty, tz)。ty 是目标高度，不进航点的水平面——此前
		// 按「[7] 接近当前 y」认轻功布局，冲刺起始帧的 ty＝y±5 认不出来，目标
		// 高度被当成目的地 z 回推。
		tx, tz, hasTarget = frame.destX, frame.tz, true
	case math.Abs(frame.destX) > 10:
		// 地面布局：[6]=tx [7]=tz。
		tx, tz, hasTarget = frame.destX, frame.destZ, true
	case frame.state == 4 && frame.hasMove && frame.moveID != 0:
		pos.orient = frame.destX // 停步 / 原地转向长式：[6] 是朝向弧度
	}
	heading := float32(pos.orient)
	if hasTarget {
		if dx, dz := tx-pos.x, tz-pos.z; dx*dx+dz*dz > 0.0001 {
			heading = float32(math.Atan2(dx, dz))
		}
	}
	// 速度：帧间差分估速（dt ∈ 0.01..2.0s；<0.3 视为静止）。
	speed := float32(0)
	if !link.wpAt.IsZero() {
		if dt := now.Sub(link.wpAt).Seconds(); dt > 0.01 && dt < 2.0 {
			dx, dz := pos.x-link.wpPos[0], pos.z-link.wpPos[2]
			d := float32(math.Sqrt(dx*dx + dz*dz))
			if v := d / float32(dt); v >= 0.3 {
				speed = v
			}
		}
	}
	link.wpPos, link.wpAt = [3]float64{pos.x, pos.y, pos.z}, now
	// Motion3：地面 9.8、空中 0。空中族 moveID＝高位 0x70000000 起跳 / 0x20000000
	// 空中位移 / 0xA0000000 高位变体（滑翔 / 下落位移帧与空中缓降心跳，§9.7 表；
	// 与 qgTrackGround 过滤的是同一族）——0xA 族漏认会在御风滑翔下落时按 9.8
	// 叠重力，客户端播跌落（2026-12-14 真机反馈）。
	airHigh := frame.hasMove && (uint32(frame.moveID)&0xF0000000 == 0x70000000 ||
		uint32(frame.moveID)&0xF0000000 == 0x20000000 ||
		uint32(frame.moveID)&0xF0000000 == 0xA0000000)
	// Motion3：空中族 moveID（起跳 / 空中位移 / 空中缓降）为 0（不叠重力，交给
	// 客户端插值），其余 9.8——飞行窗口里也有地面帧（腾跃受理后还没离地的那几帧）。
	motion3 := float32(9.8)
	if airHigh {
		motion3 = 0
	}
	extra := uint32(frame.moveID)
	if extra == 0 {
		extra = qgWaypointFallbackMoveID
	}
	entry := entergen.AllDestEntry{
		ObjectID: ident.objectID, OwnerID: ident.ownerID,
		DestX: float32(tx), DestY: float32(-pos.y), DestZ: float32(tz), // DestY 取负（负 Y 才显示向上）
		DestOrient: heading, Speed: speed, Motion2: speed, Motion3: motion3, MoveFlags: extra,
	}
	if frame := entergen.ServerAllDestFrame([]entergen.AllDestEntry{entry}); frame != nil {
		s.sendToClient(pl, frame)
	}
}

// ---- 两池泵（§八）----

// qingGongPump 两池回复（CombatPump 驱动，50ms 泵上的 200ms 步进）：两条资源
// 条独立结算（扣错池会让两条同涨同跌）。普通池每 3 秒一拍、按当前值分档 +10 / +5 / +3
// （官服形）；高阶池 +5/秒、滑翔 buff 在身时 −5/秒（净 −5，真机清单「滑翔每秒 −5」）、
// 打坐每 2 秒额外 +（5＋gjskill_001 层）。只发点数单属性帧。
func (s *Server) qingGongPump(now time.Time) {
	for _, pl := range s.players.Snapshot() {
		// entryReady＝客户端已发 ClientReady（0x09）：资源条在场才推回复
		//——未进场的会话（测试夹具、replay）不发点数帧。
		if pl.State != PlOnline || !pl.haveRoleState || !pl.entryReady {
			continue
		}
		st := &pl.combat
		st.mu.Lock()
		s.ensureVitalsLocked(st, pl)
		notify := s.qgPoolStepLocked(pl, st, now)
		st.mu.Unlock()
		s.sendFrames(pl, notify)
	}
}

// qgPoolStepLocked 单玩家的一步（调用方持 combatState.mu；锁内只算值，要发的
// 帧记到 notify 由调用方锁外发——qgHasBuff 会再拿 st.mu，不能在锁内调）。
func (s *Server) qgPoolStepLocked(pl *Player, st *combatState, now time.Time) [][]byte {
	if st.qgRegenNextAt.IsZero() {
		st.qgRegenNextAt = now // 「上次已结算步」时刻：首个步进在 +200ms 到点
		// 播种点数帧去重水位：此刻客户端认定的值＝登录整推（pushQingGongVitals／
		// 基础批）。水位要在这里播，不能等到第一个步进之后——那一步加的点（例
		// 如 149→150 正好到顶）会被当成「首拍」吞掉，客户端永远停在 149。
		if st.qgNotified == nil {
			st.qgNotified = map[string]int{"QingGongPoint": st.qinggong, "GJQingGongPoint": st.qinggongGJ}
		}
		return nil
	}
	// 到点步数＝floor(流逝/步长)（nextAt 是上次已结算步的时刻）。
	steps := int(now.Sub(st.qgRegenNextAt) / qgRegenStep)
	if steps <= 0 {
		return nil
	}
	if steps > qgRegenMaxSteps {
		// 长静默（挂起 / 断流）后不一次性补满：封顶，且把积压丢掉（nextAt 不
		// 停留在过去——否则后续每一拍都在追补，几拍内照样补满）。
		steps, st.qgRegenNextAt = qgRegenMaxSteps, now
	} else {
		st.qgRegenNextAt = st.qgRegenNextAt.Add(time.Duration(steps) * qgRegenStep)
	}
	if !st.qinggongGJReady {
		st.qinggongGJReady = true
		st.qinggongGJ = int(s.qgGJMax(&pl.roleState))
	}
	gliding := false
	for _, b := range st.live.buffs {
		if b.id == buffQGGliding {
			gliding = true
		}
	}
	// 普通池：每 3 秒一拍、按当前值分档（qgRegenTier），回满到 150＋上限加成（面板的
	// MaxQingGongPointAdd，官服样本到 165）就不动，加成没了也不往下压；按住型扣点期间照常回复
	//（官服疾跑样本：按住 7 秒里照拍两次 +10）。池满时拍照走，只是加不动——拍的时刻不因花点重排。
	limit := int(qgPoolBaseMax) + int(s.playerPanel(pl)["MaxQingGongPointAdd"])
	st.qgRegenAcc += steps
	for st.qgRegenAcc >= qgRegenTickSteps {
		st.qgRegenAcc -= qgRegenTickSteps
		if st.qinggong < limit {
			st.qinggong = min(st.qinggong+qgRegenTier(st.qinggong), limit)
		}
	}
	// 高阶池：滑翔在身净 −5/秒，否则 +5/秒。
	gjMax := int(s.qgGJMax(&pl.roleState))
	if gliding {
		st.qinggongGJ = max(st.qinggongGJ-steps, 0)
	} else if st.qinggongGJ < gjMax {
		st.qinggongGJ = min(st.qinggongGJ+steps, gjMax)
	}
	// 打坐加成：每 2 秒 +（5＋gjskill_001 层，叠在基础回复之上——「打坐更快」）。
	// pl.sitting() 会再拿 st.mu——锁内直读生存态。
	sitting := st.live.ready && st.live.logic == logicSitcross
	if sitting {
		if st.qgSitNextAt.IsZero() {
			st.qgSitNextAt = now.Add(time.Duration(qgSitBonusPeriodMS) * time.Millisecond)
		} else if !now.Before(st.qgSitNextAt) {
			st.qgSitNextAt = st.qgSitNextAt.Add(time.Duration(qgSitBonusPeriodMS) * time.Millisecond)
			bonus := qgSitBonusBase + int(qgSecretLevel(&pl.roleState))
			st.qinggongGJ = min(st.qinggongGJ+bonus, gjMax)
		}
	} else {
		st.qgSitNextAt = time.Time{}
	}
	// 点数变化才发单属性帧（去重水位在 st.qgNotified；首排时已播种）。
	var notify [][]byte
	for _, item := range []struct {
		name  string
		value int
	}{{"QingGongPoint", st.qinggong}, {"GJQingGongPoint", st.qinggongGJ}} {
		if last := st.qgNotified[item.name]; last == item.value {
			continue
		}
		if st.qgNotified == nil {
			st.qgNotified = map[string]int{}
		}
		st.qgNotified[item.name] = item.value
		if frame, err := playerPropertyFrame(pl, entergen.NamedProperty(item.name, entergen.Int32Value(int32(item.value)))); err == nil {
			notify = append(notify, frame)
		}
	}
	return notify
}

// qgRegenTier 普通池一拍的回复量——官服分档：101 起 +10、51..100 +5、50 以下 +3
// （12 份官服转储：99 及以下每拍 +5、104 起每拍 +10，间隔都是约 3.0 秒；100～103 的档界
// 与 50 以下 +3 取自 Java 线的分档表，官服没样本）。
func qgRegenTier(value int) int {
	switch {
	case value >= 101:
		return 10
	case value >= 51:
		return 5
	}
	return 3
}

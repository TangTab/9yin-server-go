package fssoloworld

// qinggonglink.go 大轻功链路状态机与官服帧组（设计书 §九）：腾跃 → 一/二/三段
// 冲刺 → 滑翔 → 急降，段结束由定时器兜底＋位置帧驱动提前收段；急降重复上报、
// 链清空应答、施技打断、冷却行 36/37。
//
// 状态只在事件循环上读写（C2S 处理、combatAfterFunc 回调、位置帧钩子都经
// onEventLoop），qinggongLink 不加锁。

import (
	"math"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/qinggong"
)

// qinggongLink 大轻功链路会话态（Player 上、不存档）。
type qinggongLink struct {
	curType        int    // 0＝链不活跃；20 腾跃 / 21..23 冲刺段 / 24 滑翔 / 25 急降
	stage          int    // 段位 0..3（腾跃段间保持）
	typ            int    // 冲刺套路号 typM（段名改写用）
	rushName       string // 最近一次段名（qgskill_gj_air_rush_N_typM）
	lastRushAccept time.Time
	segTimer       *time.Timer // 段结束定时器（combatAfterFunc 句柄，可取消）
	// yufengGraceAt 御风结束 / 下坐骑后的急降宽限截止（yufeng.go 置）。
	yufengGraceAt time.Time
	// entryAt 入场信号组 2 秒去重水位。
	entryAt time.Time
	// ---- 位置追踪（qinggongland.go：段结束提前收段＋落地四判据＋自机航点）----
	lastPos   [3]float64 // 最近位置
	lastPosAt time.Time  // 位置帧到达时刻（静默缺口判段结束）
	// 心跳对（判据 2）：上一对 y 与时刻、是否已见过一对。
	heartbeatY    float64
	heartbeatAt   time.Time
	heartbeatSeen bool
	// 链外地面基准 y（判据 2/3 的回退面；空中心跳不记——会污染）。
	groundY    float64
	groundSeen bool
	// 下降截停状态机（判据 4，不依赖地面基准）。
	descending bool
	flatRun    int
	// 自机航点的上一帧位置与时刻（估速）。
	wpPos [3]float64
	wpAt  time.Time
	// 朝向追踪（qinggongland.go：相邻两帧位移推算）——段开始坐标锚的回落朝向。
	headPos  [3]float64
	headSeen bool
	heading  float64
	// ---- 按住型初级轻功（qinggonghold.go：神行无踪等 UseType=1 的动作）----
	hold      string // 在身的按住型动作名（qinggong_8…；空＝没按）
	holdBuff  string // 它的状态 buff 名（受理时从动作定义取，之后不再查目录）
	holdSeq   int    // 代次：每受理＋1，上一轮在途的扣点定时器按它作废
	holdDrain int    // 每拍扣的轻功值（buff 逐级行 CCQGP 叠心法 buff 包；0＝状态不耗点）
	holdTick  int    // 扣点拍长毫秒（buff 的 EffectTimer）
}

// qgActive 链是否活跃（腾跃起到链清空——飞行窗口判定共用）。
func (l *qinggongLink) qgActive() bool { return l.curType != 0 || l.stage > 0 }

// qgRushing 冲刺段活跃。
func (l *qinggongLink) qgRushing() bool {
	return l.curType >= qinggong.TypeRush1 && l.curType <= qinggong.TypeRush3
}

// qgInRushWindow 冲刺窗口：冲刺段活跃，或距最近一次接受冲刺段不足 1.5s（规则 2 与轻身术
// 的按下上报共用）。
func (l *qinggongLink) qgInRushWindow() bool {
	return l.qgRushing() || time.Since(l.lastRushAccept) < time.Duration(rushResumeAfterAcceptMS)*time.Millisecond
}

// nextStage 下一段段位（服务端段位＋1，上限 3）。
func (l *qinggongLink) nextStage() int {
	if l.stage >= 3 {
		return 3
	}
	return l.stage + 1
}

// ---- C2S 216 ----

// handleQingGongAction C2S 216 [216, "qinggong_N", marker]（marker 只认 0/1）。
func (s *Server) handleQingGongAction(pl *Player, message entergen.CustomInbound) {
	if !s.requireRoleState(pl, clientCustomQingGongAction) {
		return
	}
	// 骑乘中链动作不受理（设计书 §十一 A10：官服无样本；骑乘移速覆盖与链路
	// 的速度对会互相打架）。
	if s.playerRiding(pl) {
		s.trace("qinggong: 骑乘中忽略 216 链动作 client=%d", pl.Conn1)
		return
	}
	if len(message.Values) < 3 {
		return
	}
	name, isText := qgCustomText(message.Values[1])
	if !isText {
		return
	}
	marker, ok := message.Values[2].ExactInt32()
	if !ok || (marker != 0 && marker != 1) {
		return
	}
	num, known := qinggong.ActionNumber(name)
	if !known {
		return
	}
	link := qgLinkOf(pl)

	// 规则 2：冲刺段活跃（或距最近一次接受冲刺段不足 1.5s）时收到的
	// qinggong_20 / 24 marker 0 上报 → 忽略（按冲刺打断旧动作回落的状态上报，
	// 与 217 冲刺几乎同秒到达，不是「动画播完」）。
	if marker == 0 && (num == qinggong.TypeRise || num == qinggong.TypeGlide) && link.qgInRushWindow() {
		return
	}

	// 轻身术的按下上报在冲刺窗口内同样忽略：空中按跳跃键时客户端在 217 冲刺的同一簇里
	// 夹带 qinggong_9 marker 1，受理它会按「初级轻功开始」清掉
	// 刚受理的冲刺段（会话 50704：C#9537 冲刺 → C#9538 / 9539 qinggong_9 1 → C#9540
	// qinggong_20 0 → C#9542 qinggong_9 0；窗口内共 3 条，全是这种）。
	if num == qgTypeLight && marker == 1 && link.qgInRushWindow() {
		return
	}

	switch {
	case num == qinggong.TypeDive && marker == 1:
		// 规则 5：急降按住期间客户端每秒 3~4 条 marker 1——每条都重发一次急降组
		//（不扣点、不动链状态；急降动作 add 事件驱动，第一次 add 若在滑翔落地
		// 过渡里没生效，重复上报是「再给一次机会」）。
		if link.curType == qinggong.TypeDive {
			s.qgDiveEffectFrames(pl)
			return
		}
		s.qgAcceptDive(pl)
		return
	case num == qinggong.TypeDive && marker == 0:
		// 规则 4：松开急降——清账本槽＋无条件补删帧（账本为空也发，重复 add 后
		// 只有补删才能清掉客户端残留）。
		s.qgRemoveBuff(pl, buffQGDive, true)
		return
	case num == qinggong.TypeGlide && marker == 0:
		// 规则 3：退出滑翔（官服落地专项抓包：客户端落地瞬间上报，服务端 29ms
		// 内回 buf_qg_gliding 删帧＋速度对）。curType==0 时是迟到上报 → 忽略
		//（旧逻辑会把它当新的滑翔开始多扣 5 点）。
		switch link.curType {
		case qinggong.TypeGlide:
			s.qgClearChain(pl, "退出滑翔")
		case 0:
			// 迟到上报。
		default:
			// 从腾跃 / 急降态手动进滑翔：扣 5 点、速度对（不发任何 0xA9——
			// 滑翔的 add 只能由段结束组发）。
			s.qgAcceptGlide(pl)
		}
		return
	case num == qgTypeLight && marker == 0:
		// 轻身术的松开：缓降在身才摘，不在身零应答——官服 5 份有轻身术上报的抓包里在身 15/15 回摘帧、
		// 不在身 9/9 零应答。不走下面「初级轻功开始：清链」的老语义：它是「松开缓降」，不是
		// 初级轻功的开始；空中按跳跃键时这条上报紧跟在 217 冲刺后面出现（C#9542），照老
		// 语义会把刚受理的冲刺段清掉（真机实证：段开始组 S#22802–22819 之后紧跟整组链清空
		// S#22822–22827；55 次冲刺里它紧跟在 217 后面的 2 次，段开始组之后都紧跟链清空组）。
		if link.hold != "" && link.hold == name {
			s.qgEndHold(pl, "松开", true)
		}
		return
	case marker != 0:
		// 按住型初级轻功（UseType=1 带状态 buff：神行无踪 / 踏波行 / 壁虎游墙 / 上天梯 /
		// 遁沙行 / 轻身术）的「按下」＝开始（qinggonghold.go；按住期间客户端连发同一条，
		// 状态在身时不重复扣点）。其余的 marker 1 只有急降「按住」一种语义，忽略。
		if def, ok := qgHoldDef(num, name); ok {
			s.qgAcceptHold(pl, def)
		}
		return
	case !qinggong.IsAdvancedType(num):
		// 其余非链动作的 marker 0＝结束。在身的按住型动作正是它 → 结束按住状态（不是它
		// ＝迟到上报 / 别的动作的松开，按住态不动）；随后照旧＝初级轻功开始：清链（有没有
		// 按住态在身都清，不能被它拦掉）。轻身术的松开在上面单独处理（只摘缓降、不清链）。
		if link.hold != "" && link.hold == name {
			s.qgEndHold(pl, "松开", true)
		}
		if link.qgActive() {
			s.qgClearChain(pl, "初级轻功开始")
		}
		return
	}

	// marker 0 的链动作（20..25）＝开始（规则 1：官服抓包里 qinggong_20 ×1、
	// qinggong_24 ×3 全是 0，官服都按开始处理）。
	switch num {
	case qinggong.TypeRise:
		s.qgAcceptRise(pl)
	case qinggong.TypeRush1, qinggong.TypeRush2, qinggong.TypeRush3:
		// 直发的段上报（非常规路径：217 子令 6 才是正路）；按服务端段位改写
		// 段号后走同一条受理路径。
		s.qgAcceptRush(pl, qinggong.RushSkillName(link.nextStage(), link.typOfActive()), 0, false)
	case qinggong.TypeDive:
		s.qgAcceptDive(pl)
	}
}

// typOfActive 当前生效的套路号（激活的大轻功 → RushTable；查不到回落 1）。
func (l *qinggongLink) typOfActive() int {
	if set := qingGongCatalogSet; set != nil && l.typ != 0 {
		return l.typ
	}
	return 1
}

// ---- 受理：腾跃 ----

// qgAcceptRise 腾跃 20：点数单属性帧＋速度对（没有 700/623）。不删滑翔 buff——
// 腾空状态要延续到下一段冲刺；腾跃瞬间删它，引擎会在弧线结束时判定腾空消失、
// 走动作终止回调清掉链状态，一段冲刺的 UseLimit 560 就不成立，玩家落到滑翔。
func (s *Server) qgAcceptRise(pl *Player) {
	if s.qgControlled(pl) {
		return // 禁轻功的受控在身（control.go）
	}
	link := qgLinkOf(pl)
	pool, ok := s.qgSpendGJ(pl, 25)
	if !ok {
		return
	}
	fresh := !link.qgActive()
	if fresh {
		link.curType, link.stage = qinggong.TypeRise, 0
	} else {
		link.curType = qinggong.TypeRise // 段间腾跃：段位保持
	}
	s.sendFrames(pl, s.qgSpendFrames(pl, pool))
	s.sendFrames(pl, s.qgSpeedPairFrames(pl, airChainSpeed, airChainSpeedAdd))
	s.trace("qinggong: 腾跃受理（链首=%t stage=%d）client=%d", fresh, link.stage, pl.Conn1)
}

// ---- 受理：冲刺段 ----

// qgRushFacing C2S 217 子令 6 的第 4 个参数：客户端当前朝向（弧度）。缺席 / 非有限
// / 越界（存档朝向同界 |orient|≤20）＝没带，调用方走回落朝向。
func qgRushFacing(values []entergen.CustomInboundValue) (float64, bool) {
	if len(values) < 4 {
		return 0, false
	}
	facing, ok := customFloat(values[3])
	if !ok || math.IsNaN(facing) || math.IsInf(facing, 0) || math.Abs(facing) > 20 {
		return 0, false
	}
	return facing, true
}

// qgHandleAirRush C2S 217 子令 6 [217, 6, "qgskill_gj_air_rush_1_typM", float]：
// 客户端三段统一上报 rush_1 模板名（引擎写死），段号不可信，只取 typM；段号
// 用服务端段位＋1（上限 3），改写后再走段开始组。float 是客户端朝向，原样进
// 段开始坐标锚。
func (s *Server) qgHandleAirRush(pl *Player, reported string, facing float64, hasFacing bool) {
	if s.qingGongCatalogOf() == nil {
		return
	}
	_, typ, ok := qinggong.ParseRushSkill(reported)
	if !ok {
		s.trace("qinggong: 冲刺上报形态不符 %q client=%d", reported, pl.Conn1)
		return
	}
	link := qgLinkOf(pl)
	name := qinggong.RushSkillName(link.nextStage(), typ)
	// 去重：该段仍是链路当前动作、或距上次接受不足 900ms（官服冷却行
	// col2−col1＝1000ms 的段间冷却语义）→ 忽略，不扣点不应答。
	if link.rushName == name && link.qgRushing() {
		return
	}
	if !link.lastRushAccept.IsZero() && time.Since(link.lastRushAccept) < time.Duration(rushDedupeMS)*time.Millisecond {
		return
	}
	s.qgAcceptRush(pl, name, facing, hasFacing)
}

// qgAcceptRush 冲刺段开始组（§9.4 段开始组逐帧）。官服帧序（frames.log L322–L340）：
// CurSkillID → CurIsAirSkill → CurSkillTarget → 冷却行 → 扣点后的点数 →
// AdvancedQGFlyRushs → 0x1F 位置 → m337 → m20 → m586/645/646/750 → 滑翔删 → 速度对。
//
// facing／hasFacing：客户端 217/6 带上来的朝向；没带（216 直发段上报、畸形帧）
// 时回落到相邻位移帧推算的朝向，再回落存档朝向。
func (s *Server) qgAcceptRush(pl *Player, name string, facing float64, hasFacing bool) {
	if s.qgControlled(pl) {
		return // 禁轻功的受控在身（control.go）
	}
	seg, typ, ok := qinggong.ParseRushSkill(name)
	if !ok {
		return
	}
	pool, ok := s.qgSpendGJ(pl, 25)
	if !ok {
		return
	}
	link := qgLinkOf(pl)
	link.curType, link.stage, link.typ, link.rushName = qinggong.TypeRush1+seg-1, seg, typ, name
	link.lastRushAccept = time.Now()
	// 新段开始：下降截停状态机复位（段动画期间客户端位置帧静默，旧 y 样本已过时；
	// 不复位会在段播完的头几帧把「持平」误计成触地）。
	link.descending, link.flatRun = false, 0
	s.qgCancelSegTimer(link)

	b := newFrameBuilder(pl)
	b.prop("CurSkillID", entergen.StringValue(name))
	b.prop("CurIsAirSkill", entergen.ByteValue(2))
	b.prop("CurSkillTarget", entergen.ObjectValue(b.ident.objectID, b.ident.ownerID))
	markSkillTarget(pl, uint64(b.ident.objectID)|uint64(b.ident.ownerID)<<32)
	// 冷却行 36（段 1/2）/ 37（段 3）：0x11 零行 → 0x13×4（col2−col1 恒 1000ms；
	// 缺它客户端认为空中技能不可用，按空格回落重新腾跃）。
	b.frames = append(b.frames, s.qgRushCooldownFrames(pl, name, seg)...)
	b.prop("GJQingGongPoint", entergen.Int32Value(int32(pool)))
	b.prop("AdvancedQGFlyRushs", entergen.Int32Value(int32(seg)))
	// 段开始坐标锚：0x1F ServerLocation → 0x1E 337，两条同坐标同朝向（官服每段
	// 都有——资料\战斗 抓包旁观视角 #2609/#2610 紧挨 m20；参考仓自主视角的记录
	// 是「C2S 217 第 4 参 f → 31ms 后 S2C 337 同一个 f」）。客户端拿它当本段冲刺
	// 起点、按其中的朝向算终点：朝向错了冲刺就朝错的方向去。2026-12-04 真机「第二
	// 段被拉回第一段起跳处」＝这里发了存档朝向，而存档朝向被轻功布局位移帧的
	// 速度污染成 13.0（≡0.43 rad）。坐标取最近一次位移上报（absorbPlayerPosition
	// 每帧都收编）。
	pos := pl.roleState.Position
	heading := pos[3]
	switch {
	case hasFacing:
		heading = facing
	case link.headSeen:
		heading = link.heading
	}
	b.location(float32(pos[0]), float32(pos[1]), float32(pos[2]), float32(heading))
	b.custom(337, b.selfValue(), entergen.CustomFloat32(float32(pos[0])),
		entergen.CustomFloat32(float32(pos[1])), entergen.CustomFloat32(float32(pos[2])),
		entergen.CustomFloat32(float32(heading)), entergen.CustomInt(0))
	b.custom(20, b.selfValue(), entergen.CustomString(name), b.selfValue(),
		entergen.CustomInt(1), entergen.CustomFloat32(5.0))
	b.custom(586, entergen.CustomInt(5))
	b.custom(645, entergen.CustomInt(1))
	b.custom(646, entergen.CustomInt(1))
	b.custom(750, entergen.CustomInt(20))
	// 滑翔 buff 删（段冲刺期间图标不亮；滑翔姿态的插入是段结束组再加——add
	// 恰好在冲刺动画播完的瞬间到达，引擎才会插入滑翔动作。全程挂着不发 add，
	// 角色播完冲刺直接回落下落）。
	if s.qgHasBuff(pl, buffQGGliding) {
		b.frames = append(b.frames, s.qgRemoveBuffFrames(pl, buffQGGliding)...)
	}
	b.frames = append(b.frames, s.qgSpeedPairFrames(pl, airChainSpeed, airChainSpeedAdd)...)
	if b.err != nil {
		s.trace("qinggong: 段开始组编码失败 client=%d: %v", pl.Conn1, b.err)
		return
	}
	s.sendFrames(pl, b.frames)
	// 段结束定时器（兜底；时长＋偏移——官服时长从段开始组发出算起，本服
	// 发出到客户端真正播完还有约 1s 延迟）。
	due := time.Now().Add(time.Duration(qgRushDurationMS(seg)+int64(rushEndOffsetMS)) * time.Millisecond)
	link.segTimer = combatAfterFunc(time.Until(due), func() {
		s.onEventLoop(func() { s.qgSegTimerFire(pl, name) })
	})
	s.trace("qinggong: air skill rush seg=%d typ=%d name=%s client=%d", seg, typ, name, pl.Conn1)
}

// qgCancelSegTimer 撤段结束定时器。
func (s *Server) qgCancelSegTimer(link *qinggongLink) {
	if link.segTimer != nil {
		link.segTimer.Stop()
		link.segTimer = nil
	}
}

// qgSegTimerFire 段结束定时器兜底：guard——curType 仍是本段动作号才继续
// （新段接受 / 落地 / 施技断链都会改写 curType，旧定时器到点即静默放弃）。
func (s *Server) qgSegTimerFire(pl *Player, name string) {
	if pl.State != PlOnline {
		return
	}
	link := qgLinkOf(pl)
	if link.segTimer == nil || link.rushName != name || !link.qgRushing() {
		return
	}
	link.segTimer = nil
	s.qgSegmentEnd(pl, name)
}

// qgSegmentEnd 段结束组（§9.4；官服段结束组里没有 586/645/646/750 那组）。
func (s *Server) qgSegmentEnd(pl *Player, name string) {
	link := qgLinkOf(pl)
	s.qgCancelSegTimer(link)
	b := newFrameBuilder(pl)
	b.custom(205, b.selfValue(), entergen.CustomString(name), b.selfValue())
	b.prop("CurSkillID", entergen.StringValue(""))
	b.prop("CurIsAirSkill", entergen.ByteValue(0))
	st := &pl.combat
	st.mu.Lock()
	pool := st.qinggongGJ
	st.mu.Unlock()
	b.prop("GJQingGongPoint", entergen.Int32Value(int32(pool)))
	b.frames = append(b.frames, s.qgSpeedPairFrames(pl, airChainSpeed, airChainSpeedAdd)...)
	// 滑翔 buff 加（30 秒）——这一帧的到达时刻就是滑翔姿态的插入时刻；
	// BufferInfo 槽串在 m169 之前（addBuff 的本人前导帧序）。
	b.frames = append(b.frames, s.qgAddBuffFrames(pl, buffQGGliding, glidingBuffMS, 1)...)
	b.prop("CurSkillTarget", entergen.ObjectValue(0, 0))
	markSkillTarget(pl, 0)
	if b.err != nil {
		s.trace("qinggong: 段结束组编码失败 client=%d: %v", pl.Conn1, b.err)
		return
	}
	s.sendFrames(pl, b.frames)
	// 链状态 → 24（段位保持）；m750 [24]（客户端要靠它才切进滑翔态，二 / 三段
	// 的 561 / 562 才判得过）。
	link.curType = qinggong.TypeGlide
	if m750, err := entergen.CustomMessageFrame(750, entergen.CustomInt(24)); err == nil {
		s.sendToClient(pl, m750)
	}
	s.trace("qinggong: 段结束 → 滑翔 stage=%d client=%d", link.stage, pl.Conn1)
}

// qgEarlySegmentEnd 客户端驱动提前收段（比定时器顺滑；§9.5）：位置帧静默
// 恢复的第一帧就是动画播完那一刻；收段时刻＝max(恢复帧, 段接受＋最小时长
// 2750ms)＋尾巴 100ms。调用方已确认缺口条件成立。
func (s *Server) qgEarlySegmentEnd(pl *Player) {
	link := qgLinkOf(pl)
	if !link.qgRushing() || link.lastRushAccept.IsZero() {
		return
	}
	now := time.Now()
	if now.Sub(link.lastRushAccept) < time.Duration(rushResumeAfterAcceptMS)*time.Millisecond {
		return
	}
	closeAt := link.lastRushAccept.Add(time.Duration(rushMinDurationMS+rushTailMS) * time.Millisecond)
	if closeAt.Before(now) {
		closeAt = now
	}
	name := link.rushName
	s.qgCancelSegTimer(link)
	link.segTimer = combatAfterFunc(time.Until(closeAt), func() {
		s.onEventLoop(func() { s.qgSegTimerFire(pl, name) })
	})
}

// ---- 受理：滑翔 / 急降 ----

// qgAcceptGlide 滑翔 24 受理：不发任何 0xA9（滑翔的 add 只能由段结束组发）；
// 扣 5 点；点数帧 → 速度对。
func (s *Server) qgAcceptGlide(pl *Player) {
	if s.qgControlled(pl) {
		return // 禁轻功的受控在身（control.go）
	}
	pool, ok := s.qgSpendGJ(pl, 5)
	if !ok {
		return
	}
	link := qgLinkOf(pl)
	link.curType = qinggong.TypeGlide
	s.sendFrames(pl, s.qgSpendFrames(pl, pool))
	s.sendFrames(pl, s.qgSpeedPairFrames(pl, airChainSpeed, airChainSpeedAdd))
	s.trace("qinggong: 滑翔受理 stage=%d client=%d", link.stage, pl.Conn1)
}

// qgAcceptDive 急降 25 受理（规则 6：身上有御风真身，或下坐骑 / 御风结束后
// 的 3 秒宽限——客户端放急降前查 HasBuff("buf_ride_yufeng")）。
func (s *Server) qgAcceptDive(pl *Player) {
	if s.qgControlled(pl) {
		return // 禁轻功的受控在身（control.go）
	}
	link := qgLinkOf(pl)
	if !s.hasYufengBody(pl) && time.Now().After(link.yufengGraceAt) {
		s.trace("qinggong: 急降拒绝（无御风真身且宽限已过）client=%d", pl.Conn1)
		return
	}
	pool, ok := s.qgSpendGJ(pl, 15)
	if !ok {
		return
	}
	s.sendFrames(pl, s.qgSpendFrames(pl, pool))
	// 撤段结束定时器 → 清滑翔 buff → 急降立即生效组 → 速度对。客户端急降动作
	// advanced_fastfall 的派发源是 BufferInfo 槽串，只发点数和速度对它会等到
	// 10 秒 buff 到期走老路径才下坠。
	s.qgCancelSegTimer(link)
	link.curType = qinggong.TypeDive
	s.qgRemoveBuff(pl, buffQGGliding, false)
	s.qgDiveEffectFrames(pl)
	s.trace("qinggong: 急降受理 stage=%d client=%d", link.stage, pl.Conn1)
}

// qgDiveEffectFrames 急降立即生效组：BufferInfo 槽串 → m169 加 buf_qg_dive
// （10 秒）→ 速度对。每条按住上报都重发一次（不扣点、不动链状态）。
func (s *Server) qgDiveEffectFrames(pl *Player) {
	frames := s.qgAddBuffFrames(pl, buffQGDive, diveBuffMS, 1)
	frames = append(frames, s.qgSpeedPairFrames(pl, airChainSpeed, airChainSpeedAdd)...)
	s.sendFrames(pl, frames)
}

// ---- 链清空 ----

// qgClearChain 链清空应答（落地 / 退出滑翔 / 施技 / 初级轻功开始）：清状态、
// 撤定时器、清链 buff、速度对（御风真身在身→官服御风基线 12.4/8.5，否则回
// 面板现值）＋ AdvancedQGFlyRushs=0 ＋ CurIsAirSkill=0 ＋ CurSkillID="" ＋ m750[0]。
func (s *Server) qgClearChain(pl *Player, reason string) {
	link := qgLinkOf(pl)
	if !link.qgActive() && !s.qgHasBuff(pl, buffQGGliding) && !s.qgHasBuff(pl, buffQGDive) {
		return
	}
	stage := link.stage
	link.curType, link.stage, link.rushName = 0, 0, ""
	link.descending, link.flatRun = false, 0 // 下降截停状态机随链清复位
	s.qgCancelSegTimer(link)
	s.qgRemoveBuff(pl, buffQGGliding, false)
	s.qgRemoveBuff(pl, buffQGDive, false)
	b := newFrameBuilder(pl)
	b.frames = append(b.frames, s.qgRestSpeedFrames(pl)...)
	b.prop("AdvancedQGFlyRushs", entergen.Int32Value(0))
	b.prop("CurIsAirSkill", entergen.ByteValue(0))
	b.prop("CurSkillID", entergen.StringValue(""))
	b.custom(750, entergen.CustomInt(0))
	if b.err == nil {
		s.sendFrames(pl, b.frames)
	}
	s.trace("qinggong: 链清空（%s stage=%d）client=%d", reason, stage, pl.Conn1)
}

// qgRestSpeedFrames 链结束后的速度对。御风真身在身＝官服御风基线 12.4/8.5
// （御风结束时 yufengEnd 再回面板现值）；否则回**面板现值**（MoveSpeed＝
// RunSpeed＋RunSpeedAdd，与 0x0D 物化帧 / paneldelta / 格挡松开同口径）。
// 不能写死官服样本里的「跑步基线 4.3/0.4」：那是官服那个号的值，本仓白板
// 跑速是 3.9——写死会让用过大轻功的号移速永久漂到 4.3、带加速 buff 的号
// 丢掉加速，直到重登。
func (s *Server) qgRestSpeedFrames(pl *Player) [][]byte {
	if s.hasYufengBody(pl) {
		return s.qgSpeedPairFrames(pl, yufengSpeed, yufengSpeedAdd)
	}
	return s.qgPanelSpeedFrames(pl)
}

// qgPanelSpeedFrames 面板现值口径的速度对。
func (s *Server) qgPanelSpeedFrames(pl *Player) [][]byte {
	move, runAdd := parrySpeeds(currentPanelSnapshot(pl), false)
	return s.qgSpeedPairFrames(pl, float64(move), float64(runAdd))
}

// breakQingGongForSkill 施技打断（§9.9：handleSkillCast 受理帧发出之前调用；
// 官服规则：途中使用技能直接清除滑翔状态 buff）。
func (s *Server) breakQingGongForSkill(pl *Player) {
	if qgLinkOf(pl).qgActive() {
		s.qgClearChain(pl, "施技打断")
	}
}

// ---- buff 落地（通用路径：首个空闲槽，buff id 相同即同槽——滑翔 / 急降
// 互斥、真身独立天然满足，不固定官服槽 5 / 6）----

// qgAddBuffFrames 挂 buff 并返回「本人前导帧（槽串＋属性位）＋ m169」整组
// （不发；调用方并入自己的帧序）。
func (s *Server) qgAddBuffFrames(pl *Player, id string, lifeMS, level int) [][]byte {
	lua := s.combatLua()
	if lua.skills == nil {
		return nil
	}
	def, err := lua.skills.Buff(id, level)
	if err != nil {
		s.trace("qinggong: buff %s 无定义: %v", id, err)
		return nil
	}
	buff := combatBuff{id: def.ID, level: level, category: def.Category, lua: def.LuaScript,
		caster: playerHandle(pl)}
	buffStaticOf(&buff, def)
	buff.casterName = pl.Name
	life := time.Duration(max(lifeMS, 1)) * time.Millisecond
	_, m169, own := s.addBuff(playerHandle(pl), buff, life, def.EffectType, def.EffectTimerMS, nil, lua.vm)
	return append(own, m169)
}

// qgRemoveBuffFrames 摘 buff 的帧组（不发）：m169 摘（带原到期时刻——与加帧
// 同一个 i64，配不上客户端 BuffStore 删不掉）＋本人槽串清空。与 takeBuff 同路
// （先出列表 → 打断 / 移除钩子 → 摘除簇），只是帧交调用方排序。
func (s *Server) qgRemoveBuffFrames(pl *Player, id string) [][]byte {
	target := playerHandle(pl)
	var removed *combatBuff
	s.withBuffs(target, func(list *[]combatBuff) {
		for i := range *list {
			if (*list)[i].id == id {
				taken := (*list)[i]
				removed = &taken
				*list = append((*list)[:i], (*list)[i+1:]...)
				return
			}
		}
	})
	if removed == nil {
		return nil
	}
	s.buffBreakHook(target, *removed)  // buffer_break → on_buffer_remove（luabuff.go）
	s.buffRemoveHook(target, *removed) // on_buffer_remove
	m169, own := s.buffDetachCluster(target, *removed)
	return append([][]byte{m169}, own...)
}

// qgRemoveBuff 摘 buff 并直发（unconditional＝账本为空也发补删帧——急降
// 「松开即清」的官服语义：重复 add 后只有补删才能清掉客户端残留）。
func (s *Server) qgRemoveBuff(pl *Player, id string, unconditional bool) {
	frames := s.qgRemoveBuffFrames(pl, id)
	if len(frames) > 0 {
		s.sendFrames(pl, frames)
		return
	}
	if !unconditional {
		return
	}
	// 账本为空的补删：零到期 m169 摘帧（覆盖「服务端已清、客户端残留」形态）。
	if frame, err := s.qgSyntheticRemoveFrame(pl, id); err == nil {
		s.sendToClient(pl, frame)
	}
}

// qgSyntheticRemoveFrame 账本为空时的补删 m169。
func (s *Server) qgSyntheticRemoveFrame(pl *Player, id string) ([]byte, error) {
	ident := pl.wireIdent().orFixed()
	return entergen.CustomMessageFrame(169, entergen.CustomInt(1), entergen.CustomString(id),
		entergen.CustomObject(ident.objectID, ident.ownerID),
		entergen.CustomObject(ident.objectID, ident.ownerID),
		entergen.CustomString(pl.Name), entergen.CustomString(pl.Name),
		entergen.CustomInt64(0), entergen.CustomInt(0))
}

// ---- 冷却行 36 / 37 ----

// qgRushCooldownFrames 冲刺段的冷却行（§9.10）：行 36（段 1/2）/ 37（段 3），
// 0x11 零行 → 0x13×4。col0＝冲刺技能的 CoolDownCategory（随套路变：typ1＝
// 16453/16455/16456、typ7＝16081/16082/16083，不写死）；col2−col1 恒 1000ms。
// 不照搬官服「0x12 删行 7」——本仓冷却表是动态行，盲删会删掉无关冷却。
func (s *Server) qgRushCooldownFrames(pl *Player, rushSkill string, seg int) [][]byte {
	def, ok := s.skillDefinition(pl, rushSkill)
	if !ok || def.CoolDownCategory <= 0 {
		s.trace("qinggong: %s 无模板行（冷却类别缺席）client=%d", rushSkill, pl.Conn1)
		return nil
	}
	row := 36
	if seg == 3 {
		row = 37
	}
	ident := pl.wireIdent()
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	w := &cooldownRowWriter{objectID: ident.objectID, ownerID: ident.ownerID,
		record: clientdata.MustRecordIndexByName("cooldown_rec"),
		rows:   append([]cooldownRow(nil), st.cooldowns...)}
	nowMS := filetimeMS(combatNow())
	entry := cooldownRow{category: uint32(def.CoolDownCategory), start: nowMS,
		end: nowMS + cooldownWindowMS, team: cooldownTeamNone}
	if err := qgWriteFixedCooldownRow(w, row, entry, nowMS); err != nil {
		s.trace("qinggong: 冷却行 %d 写入编码失败 client=%d: %v", row, pl.Conn1, err)
		return nil
	}
	st.cooldowns = w.rows
	return w.frames
}

// qgWriteFixedCooldownRow 把一条冷却写进固定行 row（冲刺 36/37、御风 36）：
// 行还不存在 → 补空行后 0x11 追加；空行 / 过期行 / 同类别行 → 原地重写四格；
// 被别的**在期**冷却占着 → 不覆盖，追加到表尾（本仓冷却表是动态行，行号随
// 施放与清扫漂移，固定行不是保留位）。调用方持 combatState.mu。
func qgWriteFixedCooldownRow(w *cooldownRowWriter, row int, entry cooldownRow, nowMS int64) error {
	for len(w.rows) < row {
		if err := w.insertEmpty(); err != nil {
			return err
		}
	}
	if len(w.rows) == row {
		return w.insert(entry)
	}
	if current := w.rows[row]; current.category != 0 && current.category != entry.category && current.end > nowMS {
		return w.insert(entry)
	}
	return w.rewriteAll(row, entry)
}

// insertEmpty 追加一行空行（0x11 零行、不填格）。
func (w *cooldownRowWriter) insertEmpty() error {
	index := uint16(len(w.rows))
	frame, err := entergen.RecordInsertRowFrame(w.objectID, w.ownerID, w.record, index)
	if err != nil {
		return err
	}
	w.frames = append(w.frames, frame)
	w.rows = append(w.rows, cooldownRow{})
	return nil
}

// rewriteAll 原地重写一行的四格。
func (w *cooldownRowWriter) rewriteAll(index int, row cooldownRow) error {
	for _, cell := range []entergen.RecordGridCell{
		entergen.GridInt(0, row.category), entergen.GridInt64(1, row.start),
		entergen.GridInt64(2, row.end), entergen.GridWord(3, row.team),
	} {
		frame, err := entergen.RecordGridFrame(w.objectID, w.ownerID, w.record, uint16(index), cell)
		if err != nil {
			return err
		}
		w.frames = append(w.frames, frame)
	}
	w.rows[index] = row
	return nil
}

// ---- 入场信号组（C2S 15 帧里带 int 20）----

// qgEntrySignal 腾跃入场信号组（§9.6；链首段位 0 时发一次，2 秒去重）：
// [228 开关组，默认关] → 586/645/646/750[20] → CurIsAirSkill=2 /
// AdvancedJumpSpeed=23 / 两个点池。不挂 buf_DHadd_2rd（纯客户端本地 buff，
// 官服零下发）。
func (s *Server) qgEntrySignal(pl *Player) {
	link := qgLinkOf(pl)
	if link.stage != 0 || link.curType != qinggong.TypeRise {
		return
	}
	now := time.Now()
	if !link.entryAt.IsZero() && now.Sub(link.entryAt) < 2*time.Second {
		return
	}
	link.entryAt = now
	b := newFrameBuilder(pl)
	if qgEntry228Default {
		b.custom(228, entergen.CustomInt(19))
		b.custom(228, entergen.CustomInt(20))
		b.custom(228, entergen.CustomInt(6))
	}
	b.custom(586, entergen.CustomInt(5))
	b.custom(645, entergen.CustomInt(1))
	b.custom(646, entergen.CustomInt(1))
	b.custom(750, entergen.CustomInt(20))
	b.prop("CurIsAirSkill", entergen.ByteValue(2))
	b.prop("AdvancedJumpSpeed", entergen.Float32Value(23))
	st := &pl.combat
	st.mu.Lock()
	pool, gj := st.qinggong, st.qinggongGJ
	st.mu.Unlock()
	b.prop("QingGongPoint", entergen.Int32Value(int32(pool)))
	b.prop("GJQingGongPoint", entergen.Int32Value(int32(gj)))
	if b.err == nil {
		s.sendFrames(pl, b.frames)
		s.trace("qinggong: 入场信号组 client=%d", pl.Conn1)
	}
}

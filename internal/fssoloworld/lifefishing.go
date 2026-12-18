package fssoloworld

// lifefishing.go 生活职业·钓鱼（鱼群：MineNpc NpcType 141 / 421；小游戏 form_fishing_op）。
// 数据面在 internal/lifedata（采集点行「钓鱼难度」→ fishing.ini 档位参数）。
//
// 客户端契约（form_fishing_op.lua + 参考服 fishing.go 真机）：
//
//	点鱼群（op 0x07 FuncID=0；引擎原生点击，Lua 不发东西）→ S2C 271
//	     （custom_fishing_form，零参）开钓鱼界面
//	玩家属性驱动界面：FishingState 1 等鱼上钩 / 2 有鱼咬饵快拉线 / 3 鱼挣扎过猛切勿
//	     轻举妄动 / 0 结束（FishingRusult 1＝钓到：4 秒后自关；否则立刻自关）；
//	     FishingValue 0..100（进度条与经验环上的鱼，value/100）、ErrorTimes 失误灯 5 盏
//	右键钓鱼钮 → C2S 851（零参，custom_op_fishing）＝拉一下线
//
// 状态机参数全取 fishing.ini 的档位（「钓鱼难度」1..15 → [档−1]，越界回落 0 档）：
//
//	等鱼   rand[MinBeginTime, MaxBeginTime] 秒后咬饵
//	咬饵   进度＝BeginValue，进拉线期 rand[MinPullTime, MaxPullTime]
//	拉线   右键一下算收线两拍（+2 / 拍）；不收被鱼拖走（每拍 −FishPower×0.5）。
//	       进度 ≥ MaxValue 钓到；进度 ≤ 0 跑鱼。期满按 PullRatio% 再进拉线，否则进放线期
//	放线   rand[MinFreeTime, MaxFreeTime]，进度不动；此时右键＝失误，ErrorTimes+1，
//	       攒满 Error 次鱼扯断线（12209）。期满回拉线
//	整场   咬饵后 60 秒没分胜负按跑鱼收竿（界面不卡死）
//
// 帧序（参考服真机）：收尾分两步——失误灯有变化先在界面还在时刷，再单发 state=0
// （界面自关后不再动控件，免得报 object not exists）；鱼竿挂件 life_yf_02 等鱼 /
// life_yf_04 遛鱼 / life_yf_03 钓到 / life_yf_06 跑鱼（309 通道，收尾动作播完 4 秒
// 后摘）。官服的状态机没有抓包样本，拍长与拖走系数量级参考服口径——未真机。

import (
	"math"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/lifedata"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
)

// 消息号。
const (
	clientCustomOpFishing int32 = 851 // CLIENT_CUSTOMMSG_OP_FISHING：右键钓鱼钮
	serverFishingForm     int32 = 271 // custom_fishing_form：开钓鱼界面
)

// 钓鱼状态（玩家属性 FishingState）。
const (
	fishingStateEnd  int32 = 0
	fishingStateWait int32 = 1
	fishingStatePull int32 = 2
	fishingStateFree int32 = 3
)

// 节奏（参考服 fishing.go 同值或同量级）。
var (
	fishingTick           = rule.Duration("Life", "FishingTick", "MS", 350*time.Millisecond, "推进一拍")
	fishingReelHold       = rule.Duration("Life", "FishingReelHold", "MS", 700*time.Millisecond, "一次右键算收线这么久（两拍）")
	fishingReelStep       = rule.Float32("Life", "FishingReelStep", "Value", 2.0, "收线每拍 +2")
	fishingDrainStep      = rule.Float32("Life", "FishingDrainStep", "Value", 0.5, "不收每拍 −FishPower×0.5")
	fishingMoveCancelDist = rule.Float("Life", "FishingMoveCancelDist", "Value", 3.0, "离岸超过它收竿（米）")
	fishingSessionTimeout = rule.Duration("Life", "FishingSessionTimeout", "MS", 60*time.Second, "咬饵后整场上限")
	fishingRodLinger      = rule.Duration("Life", "FishingRodLinger", "MS", 4*time.Second, "收尾竿型挂多久")
)

// 鱼竿挂件（ini/effect/effectcontent/lifeeffect.xml）。
const (
	fishingRodWait = "life_yf_02" // 等鱼上钩
	fishingRodReel = "life_yf_04" // 遛鱼收线
	fishingRodEnd  = "life_yf_03" // 钓到
	fishingRodFail = "life_yf_06" // 跑鱼
)

// 官服 systeminfo.idres 文案号。
const (
	fishingTipRiding   = "12201" // 骑乘时不能钓鱼
	fishingTipNoRod    = "12202" // 没有鱼竿不能钓鱼
	fishingTipNoJob    = "12203" // 您还未习得钓鱼技艺，快去找导师学习吧
	fishingTipLowLevel = "12204" // 你的渔夫等级没有达到当前钓鱼区要求
	fishingTipNoEne    = "12205" // 体力不足不能钓鱼
	fishingTipNoFish   = "12206" // 附近没有可钓的鱼
	fishingTipEmpty    = "12207" // 鱼已经被人钓完了
	fishingTipWin      = "12208" // 恭喜钓鱼成功
	fishingTipLose     = "12209" // 此鱼实在太狡猾，扯断鱼线跑了
	fishingTipBusy     = "12214" // 该状态下，无法钓鱼
	fishingTipTooFar   = "11736" // 你离鱼群太远了
)

// fishingSession 一场进行中的钓鱼（Player.life.fishing；事件循环上读写）。
type fishingSession struct {
	school    lifedata.GatherNode
	objectID  uint32 // 鱼群对象
	tier      lifedata.Fishing
	jobIdx    int
	scene     string
	state     int32
	value     float32
	errors    int32
	reelUntil time.Time  // 最近一次右键之后这段时间算在收线（战斗时钟）
	phaseEnds time.Time  // 拉线 / 放线本段到点
	beganAt   time.Time  // 咬饵时刻（整场超时）
	anchor    [4]float64 // 起钓点＝开钓时的站位（离岸太远收竿；不看首条位移）
}

// handleFishSchool 点击鱼群（handleGatherNode 分流）。
func (s *Server) handleFishSchool(pl *Player, spawn npcfeed.Spawn, node lifedata.GatherNode) {
	if pl.life.fishing != nil {
		return // 钓鱼中再点，静默
	}
	if pl.life.mining != nil {
		s.lifeTip(pl, fishingTipBusy)
		return
	}
	if s.playerRiding(pl) {
		s.lifeTip(pl, fishingTipRiding)
		return
	}
	catalog := s.lifeCatalog()
	if catalog == nil {
		return
	}
	tier, _ := catalog.Fishing(node.FishTier)
	pos := pl.roleState.Position
	if dist := math.Hypot(pos[0]-float64(spawn.X), pos[2]-float64(spawn.Z)); dist > lifeGatherRange(node) {
		s.lifeTip(pl, fishingTipTooFar)
		return
	}
	if len(lifeGatherYields(catalog, node)) == 0 {
		s.lifeTip(pl, fishingTipNoFish)
		return
	}
	st := &pl.roleState
	jobIdx := -1
	if node.Job != "" {
		if jobIdx = st.LifeJobIndex(node.Job); jobIdx < 0 {
			s.lifeTip(pl, fishingTipNoJob)
			return
		}
		if node.JobLevel > 0 && st.Life.Jobs[jobIdx].Level < node.JobLevel {
			s.lifeTip(pl, fishingTipLowLevel)
			return
		}
	}
	if job, known := catalog.Job(node.Job); known && job.Tool != "" && !hasBagItem(pl, job.Tool) {
		s.lifeTip(pl, fishingTipNoRod)
		return
	}
	s.lifeEneSync(pl)
	if st.Life.Ene < node.NeedEne {
		s.lifeTip(pl, fishingTipNoEne)
		return
	}
	pl.npcMu.Lock()
	scene := pl.npcScene
	pl.npcMu.Unlock()
	// 占一次数：钓到才算用掉，跑鱼 / 打断退还。
	f := s.fighterFor(scene, spawn)
	reserved := false
	f.mu.Lock()
	if !f.dead {
		if f.gather == nil {
			f.gather = newGatherNodeState(node)
		}
		if f.spawn.Refresh <= 0 {
			f.spawn.Refresh = lifeNodeRefresh(node)
		}
		stock := f.gather
		if stock.left > 0 && stock.takers[persistKey(pl.Conn1, pl.Conn2)] < int(node.GatherLimit(s.lifeIsVip(pl))) {
			stock.left--
			stock.takers[persistKey(pl.Conn1, pl.Conn2)]++
			reserved = true
		}
	}
	f.mu.Unlock()
	if !reserved {
		s.lifeTip(pl, fishingTipEmpty)
		return
	}
	s.exitSitcrossForAction(pl)
	if pl.openLoot != nil {
		s.closeCorpseLootBox(pl, true)
	}
	if frame, err := entergen.CustomMessageFrame(serverFishingForm); err == nil {
		s.sendToClient(pl, frame)
	}
	m := &fishingSession{school: node, objectID: spawn.ObjectID, tier: tier, jobIdx: jobIdx, scene: scene,
		state: fishingStateWait, beganAt: combatNow(), anchor: pl.roleState.Position}
	pl.life.fishing = m
	s.pushFishingProps(pl, m, 0)
	s.setLifeEffect(pl, fishingRodWait)
	delay := fishingBetween(tier.MinBeginTime, tier.MaxBeginTime)
	s.after(delay, func() { s.fishingBite(pl, m) })
	s.trace("life fishing: %s 开钓 client=%d（难度 %d，%.1f 秒后咬饵）", spawn.ConfigID, pl.Conn1, node.FishTier, delay.Seconds())
}

// fishingBetween [lo, hi] 秒里随机一个时长（hi ≤ lo 取 lo；都不给按 1 秒）。
func fishingBetween(lo, hi float64) time.Duration {
	if hi <= lo {
		if lo <= 0 {
			return time.Second
		}
		return time.Duration(lo * float64(time.Second))
	}
	return time.Duration((lo + lifeRand.Float64()*(hi-lo)) * float64(time.Second))
}

// fishingBite 咬饵：进度置起始值，进拉线期，开拍。
func (s *Server) fishingBite(pl *Player, m *fishingSession) {
	if pl.life.fishing != m || m.state != fishingStateWait {
		return
	}
	m.state = fishingStatePull
	m.value, m.beganAt = m.tier.BeginValue, combatNow()
	fishingEnterPhase(m)
	s.pushFishingProps(pl, m, 0)
	s.setLifeEffect(pl, fishingRodReel)
	s.after(fishingTick, func() { s.fishingStep(pl, m) })
}

// fishingEnterPhase 按当前状态排本段的时长（拉线 / 放线各取档位区间）。
func fishingEnterPhase(m *fishingSession) {
	if m.state == fishingStateFree {
		m.phaseEnds = combatNow().Add(fishingBetween(m.tier.MinFreeTime, m.tier.MaxFreeTime))
		return
	}
	m.phaseEnds = combatNow().Add(fishingBetween(m.tier.MinPullTime, m.tier.MaxPullTime))
}

// fishingStep 推进一拍。
func (s *Server) fishingStep(pl *Player, m *fishingSession) {
	if pl.life.fishing != m {
		return
	}
	now := combatNow()
	if now.Sub(m.beganAt) > fishingSessionTimeout {
		s.finishFishing(pl, m, false, "超时")
		return
	}
	switch m.state {
	case fishingStatePull:
		if now.Before(m.reelUntil) {
			m.value += fishingReelStep
			if m.value >= m.tier.MaxValue {
				s.finishFishing(pl, m, true, "")
				return
			}
		} else {
			m.value -= float32(m.tier.FishPower) * fishingDrainStep
			if m.value <= 0 {
				s.finishFishing(pl, m, false, "脱钩")
				return
			}
		}
		if !now.Before(m.phaseEnds) {
			if lifeRand.Intn(100) < int(m.tier.PullRatio) {
				fishingEnterPhase(m) // 鱼还在拉线：接着拉
			} else {
				m.state = fishingStateFree
				fishingEnterPhase(m)
			}
		}
	case fishingStateFree:
		if !now.Before(m.phaseEnds) {
			m.state = fishingStatePull
			fishingEnterPhase(m)
		}
	}
	s.pushFishingProps(pl, m, 0)
	s.after(fishingTick, func() { s.fishingStep(pl, m) })
}

// handleFishingOp C2S 851 右键钓鱼钮：拉线期＝收线；放线期＝失误；等鱼期不理。
func (s *Server) handleFishingOp(pl *Player) {
	m := pl.life.fishing
	if m == nil {
		s.trace("life fishing: 没有在钓，右键不理 client=%d", pl.Conn1)
		return
	}
	switch m.state {
	case fishingStatePull:
		m.reelUntil = combatNow().Add(fishingReelHold)
	case fishingStateFree:
		m.errors++
		s.pushFishingProps(pl, m, 0)
		if m.errors >= m.tier.Error && m.tier.Error > 0 {
			s.finishFishing(pl, m, false, "失误")
		}
	}
}

// finishFishing 收竿：钓到发鱼、攒熟练度、扣体力；跑鱼退还次数。帧序见文件头。
func (s *Server) finishFishing(pl *Player, m *fishingSession, win bool, reason string) {
	if pl.life.fishing != m {
		return
	}
	pl.life.fishing = nil
	before := m.state
	m.state = fishingStateEnd
	result := int32(0)
	if m.errors > 0 && before != fishingStateEnd {
		m.state = before // 先在还开着的界面上刷失误灯
		s.pushFishingProps(pl, m, 0)
		m.state = fishingStateEnd
	}
	st := &pl.roleState
	catalog := s.lifeCatalog()
	if win {
		result = 1
		s.lifeEneSync(pl)
		if st.Life.Ene >= m.school.NeedEne {
			st.LifeEneSpend(m.school.NeedEne, time.Now())
			s.pushLifeEne(pl)
			if m.school.NeedEne > 0 {
				s.lifeTipInts(pl, gatherTipEneCost, int64(m.school.NeedEne))
			}
		}
		if catalog != nil {
			for _, id := range lifeGatherYields(catalog, m.school) {
				s.grantGatherItem(pl, id, 1)
			}
			if special := lifeGatherSpecial(catalog, m.school); special != "" {
				s.grantGatherItem(pl, special, 1)
			}
			s.lifeGainExp(pl, m.jobIdx, m.school.NpcType)
		}
		s.lifeTip(pl, fishingTipWin)
	} else {
		s.refundGather(pl, m.scene, m.objectID)
		s.lifeTip(pl, fishingTipLose)
	}
	rod := fishingRodFail
	if win {
		rod = fishingRodEnd
	}
	s.setLifeEffect(pl, rod)
	s.after(fishingRodLinger, func() {
		if pl.life.effect == rod { // 期间换了竿（又开钓）就不动
			s.setLifeEffect(pl, "")
		}
	})
	s.pushFishingProps(pl, m, result)
	s.sendRoleSave(pl)
	s.trace("life fishing: %s %s（失误 %d）client=%d", m.school.ConfigID, map[bool]string{true: "钓到", false: "跑鱼"}[win],
		m.errors, pl.Conn1)
}

// refundGather 退还开钓 / 开采时占的那一次。
func (s *Server) refundGather(pl *Player, scene string, objectID uint32) {
	if f := s.existingFighter(scene, objectID); f != nil {
		key := persistKey(pl.Conn1, pl.Conn2)
		f.mu.Lock()
		if !f.dead && f.gather != nil && f.gather.takers[key] > 0 {
			f.gather.takers[key]--
			f.gather.left++
		}
		f.mu.Unlock()
	}
}

// fishingOnMove 位移钩子：离起钓点超过 fishingMoveCancelDist 收竿（跑鱼）。
func (s *Server) fishingOnMove(pl *Player, pos [4]float64) {
	m := pl.life.fishing
	if m == nil {
		return
	}
	if math.Hypot(pos[0]-m.anchor[0], pos[2]-m.anchor[2]) > fishingMoveCancelDist {
		s.finishFishing(pl, m, false, "离岸")
	}
}

// pushFishingProps 钓鱼四件套属性（FishingValue 每拍都变，整包发，每包不足 40 字节）。
func (s *Server) pushFishingProps(pl *Player, m *fishingSession, result int32) {
	if frame, err := playerPropertyFrame(pl,
		entergen.NamedProperty("FishingState", entergen.Int32Value(m.state)),
		entergen.NamedProperty("FishingValue", entergen.Float32Value(m.value)),
		entergen.NamedProperty("ErrorTimes", entergen.Int32Value(m.errors)),
		entergen.NamedProperty("FishingRusult", entergen.Int32Value(result)),
	); err == nil {
		s.sendToClient(pl, frame)
	} else {
		s.trace("life fishing: 属性帧编码失败 client=%d: %v", pl.Conn1, err)
	}
}

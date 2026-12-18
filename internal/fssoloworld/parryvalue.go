package fssoloworld

// parryvalue.go 格挡值的闸门、持架消耗与耗尽松架（用户 2026-12-02 裁决）：
//
//   - 格挡值 ≤ 0 不能进入格挡；
//   - 释放可移动的招式（NoLimit 技）期间不能进入格挡（用户 2026-12-14 裁决）；
//   - 格挡中不回复格挡值（BuffInParry 的等级层包 12127：ParryUpSpeedAdd,-100,1；
//     parryRegen 在招架中不出），战斗中反而持续消耗——每秒扣格挡值上限的 1%
//     （「持续先按 1% 算」；小数累积进整数，整点才扣）；
//   - 被挡下的每一击另扣 parryValuePerHit（combatnpc.go，不变）；
//   - 非战斗格挡不消耗也不回复；
//   - 格挡值耗尽（到 0）自动松架：持架扣到 0、被挡下的一击打到 0 都松，combatTick
//     每拍再兜一次底（releaseParryIfExhausted）。
//
// 数据里没有持续消耗的速率位（属性表只有回复速度 ParryUpSpeed；官服 m54 抓包的持架段
// 只有被挡那一击的 −5 与脱架后的 +1/s，看不到持续扣减），所以速率是这里的常量。

import (
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
)

// parryDrainRatioPerSecond 战斗中持架每秒扣掉的格挡值，占格挡值上限的比例。
var parryDrainRatioPerSecond = rule.Float("FightAttribute", "ParryDrainRatioPerSecond", "Value", 0.01, "战斗中持架每秒扣掉的招架值（上限的 1%）")

// parryValue 当前格挡值（生存态没建＝满值）。
func (s *Server) parryValue(pl *Player) int32 {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	if !st.live.ready {
		return s.parryValueTotal(pl)
	}
	return int32(st.live.parry)
}

// canEnterParry 格挡值 > 0 且身上没有 CantParry（破架 debuff，combatreact.go
// npcHitSpecs）才能进入格挡。读容器快照而非 playerPanel：CantParry 在登录
// 帧里恒补 0（appearance 格挡族登录补位），CombatPanel「两边都有以帧为准」
// 会盖掉容器里 buff 的计数（设计书 §2.7）——与 parry.go 的格挡移速同口径。
// 官服只在挂 debuff 的同一簇里把玩家踢出格挡态（jn1 3241）；「之后不能再
// 举架」是本服按属性名的推断，长按重发的按压令牌靠这道闸挡回。
// 释放可移动的招式（NoLimit 技）的闸不在这——官服对那种按压不是零帧而是
// 另有应答簇（castingMovableSkill / sendManualParryAckDuringCast，parry.go）。
func (s *Server) canEnterParry(pl *Player) bool {
	return s.parryValue(pl) > 0 && currentPanelSnapshot(pl).Slot("CantParry") <= 0
}

// castingMovableSkill 正在释放可移动的招式（用户 2026-12-14 裁决：期间不能
// 进入格挡）。判定位＝combatState.canNoLimit——NoLimit=1 的招（施法中不锁
// 行动，如暗器普攻、太极剑舞）受理时置位、发 CurSkillCanNoLimit=1，收招簇
// 复位 CurSkillCanNoLimit=0 与 breakFlow 打断都经 takeCanNoLimit 取走，正是
// 「施放中」的权威窗口。不锁行动的招客户端不拦格挡键，闸在服务端；出招
// 本身先松架由 releaseParryOnCastLocked 管（skill.go），与本闸互补。
func (s *Server) castingMovableSkill(pl *Player) bool {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.canNoLimit
}

// parryDrain 战斗中持架的持续消耗：每秒扣上限的 parryDrainRatioPerSecond（小数累积，
// 整点才扣），变化即推 ParryRatio/ParryValue。非战斗、未持架、格挡值已 0 → 零帧并清小数。
// 扣到 0 之后的松架由调用方接手（releaseParryIfExhausted）。
func (s *Server) parryDrain(pl *Player) [][]byte {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	if !st.live.ready {
		return nil
	}
	pl.parryMu.Lock()
	parrying := pl.parrying
	pl.parryMu.Unlock()
	if st.live.logic != logicFighting || !parrying || st.live.parry <= 0 {
		st.live.parryCredit = 0
		return nil
	}
	maxParry := s.parryValueTotal(pl)
	before, parry, credit := st.live.parry, st.live.parry, st.live.parryCredit+parryDrainRatioPerSecond*float64(maxParry)
	for credit >= 1 && parry > 0 {
		credit--
		parry--
	}
	if parry <= 0 {
		credit = 0 // 耗尽不蓄小数
	}
	st.live.parry, st.live.parryCredit = parry, credit
	if parry == before {
		return nil
	}
	b := newFrameBuilder(pl)
	b.prop("ParryRatio", entergen.Int32Value(hpRatio(parry, int(maxParry))))
	b.prop("ParryValue", entergen.Int32Value(int32(parry)))
	return b.frames
}

// releaseParryIfExhausted 格挡中格挡值已到 0 → 自动松架（用户 2026-12-02 裁决）：清格挡态、
// 发松开簇（官服松开方言，parry.go setParrying）。返回是否松了；调用方不持 combatState.mu。
//
// 持架扣到 0（combatTick 发完 ParryValue 帧之后）与被挡下的一击打到 0（combatnpc.go，
// 本击的帧之后）各调一次，combatTick 每拍再兜一次底。客户端的按键还按着时会周期重发
// 按压令牌：格挡值仍是 0 就被入口闸挡回，回到 0 以上后下一次按压照常受理。
func (s *Server) releaseParryIfExhausted(pl *Player) bool {
	st := &pl.combat
	st.mu.Lock()
	ready, parry := st.live.ready, st.live.parry
	st.mu.Unlock()
	if !ready || parry > 0 {
		return false
	}
	pl.parryMu.Lock()
	parrying := pl.parrying
	pl.parryMu.Unlock()
	if !parrying {
		return false
	}
	s.setParrying(pl, false)
	s.trace("manual parry released: parry value exhausted client=%d", pl.Conn1)
	return true
}

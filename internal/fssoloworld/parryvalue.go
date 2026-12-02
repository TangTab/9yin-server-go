package fssoloworld

// parryvalue.go 格挡值的闸门、持架消耗与耗尽松架（用户 2026-12-02 裁决）：
//
//   - 格挡值 ≤ 0 不能进入格挡；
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
)

// parryDrainRatioPerSecond 战斗中持架每秒扣掉的格挡值，占格挡值上限的比例。
const parryDrainRatioPerSecond = 0.01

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

// canEnterParry 格挡值 > 0 才能进入格挡。
func (s *Server) canEnterParry(pl *Player) bool { return s.parryValue(pl) > 0 }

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
// 发松开簇（官服松开方言，parry.go）。返回是否松了；调用方不持 combatState.mu。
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
	if parrying {
		pl.parrying = false
	}
	pl.parryMu.Unlock()
	if !parrying {
		return false
	}
	s.sendParryStateFrame(pl)
	s.trace("manual parry released: parry value exhausted client=%d", pl.Conn1)
	return true
}

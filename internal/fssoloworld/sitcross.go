package fssoloworld

// sitcross.go 原生打坐：C2S 240 态机 + 每秒回复结算。移植参考端
// official-2433-b-line（cmd/protocol-probe handleSitcrossCustom /
// sitcrossTick·sitcrossRecoveryFrames、sim.Vitals.RestoreWhileSit）。
//
//	进入  客户端把已学的 zs_default_01 识别为原生动作，按快捷键即发
//	      [240, 1]（不走 211 战斗路线）→ LogicState=102 + m24[自己,40,
//	      "dazuo_old"] 同拍成对。按住按键期间客户端重发 start：同态
//	      请求空转（不当切换开关，也不拿重复帧淹没客户端）。
//	退出  [240, 0] 正常起立 / [240, 2] 本地被打断（含被敌方命中）→
//	      LogicState=0 + m24[自己,41,"dazuo_old"]。
//	回复  combatTick 每秒一跳：HP/MP 各 +ceil(上限/10)——存活角色十秒
//	      回满，不看装备/内功推导出的总量。帧序 HPRatio → HP → m24
//	      治疗/回蓝飘字（c1=16/18），MP 同形。回复帧簇不带 LogicState：
//	      整帧重推会让客户端重入坐姿动画。
//	打断  战斗活动把 LogicState 顶成战斗态即离开打坐（noteFightLocked，
//	      脱战链照常），此后客户端补发的 [240, 2] 因已不在坐姿而空转。
//	      战斗/脱战过渡期内拒绝进入——否则到点的脱战检查会把刚坐下的
//	      角色顶回常态。
//
// 进出簇方言的两轮真机时序（2026-11-27 抓包 F:\...\logs\capture）：
// 凌晨（00:34–08:11，当时 exe 正是 LogicState 方言）c2s 全程零 [240]——
// 客户端 lua 包 00:44 被换后按键根本不发消息，「LogicState 方言真机
// 不生效」的旧定案不成立（服务端从未触发过）；晚间（20:43 起 lua 恢复
// 后）客户端开始发 [240,1]，当值 buff 方言（BufferInfo2+m169
// buf_baosd_02）真机验证客户端不坐下。权威口径回归 2433 参考端
// docs/combat/冲锋与打坐外服方言总集.md §五（外服 FsGame 实时打坐段
// 逐字节实证、Go 双源验证通过）：坐姿键控 = LogicState 单属性帧 +
// m24 c1=40/41 dazuo_old。buf_baosd_02 是「已学打坐」常驻标记 buff
// （官方男线跳过引导补偿包 #1293/#1294、我方登录基线 BufferInfo2 槽
// 同源），与坐姿进出无关，进出簇不发。

import (
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
)

const (
	// sitcrossSkillID 原生打坐技能（starter 快捷栏条目；飘字来源位）。
	sitcrossSkillID = "zs_default_01"
	// sitcrossAction 打坐进出动作名（m24 c1=40 进 / 41 出）。
	sitcrossAction = "dazuo_old"
	// m24 子码：16 治疗飘字、18 回蓝飘字；40 进坐、41 出坐。
	msg24HealHP, msg24HealMP                    = 16, 18
	msg24SitcrossEnter, msg24SitcrossExit int32 = 40, 41
)

var (
	// sitcrossFullRecoverySeconds 打坐回满节拍数：每跳回复 ceil(上限/10)。
	sitcrossFullRecoverySeconds = rule.Int("FightAttribute", "SitcrossFullRecoverySeconds", "Value", 10, "打坐回满节拍数：每跳回复 ceil(上限 / 它)")
)

// sitting 玩家是否在打坐。
func (pl *Player) sitting() bool {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.live.ready && st.live.logic == logicSitcross
}

// sitRecoveryPerSecond 打坐每跳回复量 ceil(上限/10)（与登录面板 *UpSpeed
// 基础位同式）：向上取整，不能整除的推导上限也在十跳内回满。
func sitRecoveryPerSecond(maximum int) int {
	if maximum <= 0 {
		return 0
	}
	n := max(sitcrossFullRecoverySeconds, 1) // 表里写了 0 / 负数按 1（它当除数用）
	return (maximum + n - 1) / n
}

// handleSitcross C2S 240 原生打坐切换 [240, int startOrStop]（文件头）。
func (s *Server) handleSitcross(pl *Player, message entergen.CustomInbound) {
	if len(message.Values) < 2 {
		return
	}
	flag, ok := message.Values[1].ExactInt32()
	if !ok {
		return
	}
	enter := flag == 1
	if !enter && flag != 0 && flag != 2 {
		s.trace("sitcross: 未知 start_or_stop=%d client=%d", flag, pl.Conn1)
		return
	}
	st := &pl.combat
	st.mu.Lock()
	// 生存态与蓝就地建起：打坐回复每跳按 combat.mp / live.hp 结算，没建过（没
	// 进过战斗、这个会话没用过蓝的号）则整拍被 combatTick 的「蓝未就绪」跳过
	// 或没有当前值可比——2026-11-29 真机「打坐调息没有效果」。
	s.ensureVitalsLocked(st, pl)
	from := st.live.logic
	switch {
	case enter && from == logicSitcross, !enter && from != logicSitcross:
		// 重复 start / 已不在坐姿（多为受击后客户端补发的打断）。
		st.mu.Unlock()
		return
	case enter && !st.live.fightAt.IsZero():
		// 战斗/脱战过渡中拒绝进入：掉落箱照旧开着，不发关箱帧（此前先关箱再拒，
		// 箱被关掉还推了一帧 LogicState）。
		st.mu.Unlock()
		s.trace("sitcross: 战斗/脱战过渡中拒绝进入 client=%d", pl.Conn1)
		return
	case enter && st.live.down != 0:
		// 倒地（重伤 / 休克，pvp.go）进不了打坐：躺着的逻辑态会被 102 盖掉，血还会
		// 从 0 坐回来。倒地时脱战计时已作废，上面那道门拦不住它。
		st.mu.Unlock()
		s.trace("sitcross: 倒地中拒绝进入 client=%d", pl.Conn1)
		return
	}
	st.mu.Unlock()
	// 准入通过后才关掉落箱：翻找态（104）与打坐态（102）互斥，关箱按服务端当前
	// 逻辑态回落，随后的打坐帧会把客户端带到 102。
	if enter && pl.openLoot != nil {
		s.closeCorpseLootBox(pl, true)
	}
	to, action := byte(logicNormal), msg24SitcrossExit
	if enter {
		to, action = logicSitcross, msg24SitcrossEnter
	}
	st.mu.Lock()
	st.live.logic = int(to)
	// 外服权威进出簇（FsGame 实时打坐段逐字节实证，2433 文档 §五）：
	// 0x10 n=1 LogicState=102/0 单属性帧 + m24 四值 [24, obj, 40|41,
	// "dazuo_old"] 同毫秒成对。buff_baosd_02 是已学打坐常驻标记（登录
	// 基线 BufferInfo2 槽常在），进出簇不发（2026-11-27 晚真机验证
	// buff 方言客户端不坐下）。
	b := newFrameBuilder(pl)
	b.prop("LogicState", entergen.ByteValue(to))
	b.custom(24, b.selfValue(), entergen.CustomInt(action), entergen.CustomString(sitcrossAction))
	frames := b.frames
	st.mu.Unlock()
	s.sendFrames(pl, frames)
	s.trace("sitcross: native state %d -> %d via LogicState + dazuo_old action client=%d", from, to, pl.Conn1)
}

// exitSitcrossForAction 非打坐动作（如摸尸开箱）切入前若处于打坐态则规范退坐：
// 清服务端 logicSitcross（停 sitTickLocked 回复）并下发 m24(41, "dazuo_old")；
// 紧随动作自身会推目标 LogicState，故不额外发 LogicState=0。
func (s *Server) exitSitcrossForAction(pl *Player) {
	st := &pl.combat
	st.mu.Lock()
	if !st.live.ready || st.live.logic != logicSitcross {
		st.mu.Unlock()
		return
	}
	st.live.logic = logicNormal
	b := newFrameBuilder(pl)
	b.custom(24, b.selfValue(), entergen.CustomInt(msg24SitcrossExit), entergen.CustomString(sitcrossAction))
	frames := b.frames
	st.mu.Unlock()
	s.sendFrames(pl, frames)
}

// sitTickLocked 打坐回复一跳（combatTick 每秒调，调用方持 combatState.mu）。
// 只在坐姿且存活时结算；返回本跳回复帧簇，nil = 不在打坐或已回满。
func (s *Server) sitTickLocked(pl *Player, st *combatState, maxMP int) [][]byte {
	if !st.live.ready || st.live.logic != logicSitcross || st.live.hp <= 0 {
		return nil
	}
	b := newFrameBuilder(pl)
	if hp := st.live.hp; hp < st.live.maxHP {
		st.live.hp = min(hp+sitRecoveryPerSecond(st.live.maxHP), st.live.maxHP)
		if lifted := st.live.hp; st.live.hitHP < lifted {
			// 打坐回血不看淤血线，并把淤血线抬到血量（队伍.pcapng：战后打坐 HitHP 跟着
			// HP 一起涨；pvp.go）。
			st.live.hitHP = lifted
			if r, ok := st.live.hitRatioChange(); ok {
				b.prop("HitHPRatio", entergen.Int32Value(r))
			}
			b.prop("HitHP", entergen.Int32Value(int32(lifted)))
		}
		if r, ok := st.live.hpRatioChange(); ok {
			b.prop("HPRatio", entergen.Int32Value(r))
		}
		b.prop("HP", entergen.Int32Value(int32(st.live.hp)))
		sitFloat(b, msg24HealHP, st.live.hp-hp, sitRecoveryPerSecond(st.live.maxHP)-(st.live.hp-hp), pl.Name)
	}
	if mp := st.mp; mp < maxMP {
		st.mp = min(mp+sitRecoveryPerSecond(maxMP), maxMP)
		b.prop("MPRatio", entergen.Int32Value(mpRatio(st.mp, maxMP)))
		b.prop("MP", entergen.Int32Value(int32(st.mp)))
		sitFloat(b, msg24HealMP, st.mp-mp, sitRecoveryPerSecond(maxMP)-(st.mp-mp), pl.Name)
	}
	return b.frames
}

// sitFloat 打坐回复飘字 m24（10 值）：
//
//	[24, 自己, c1(16 治疗/18 回蓝), 实际回复, 溢出截断, 0,
//	 窄串"zs_default_01", 窄串"SkillNormal", 宽串受者名, 宽串受者名]
//
// 未触顶跳 (回复量, 0)；补满末跳 (实际, 溢出)——两者之和恒为名义回复量。
// 宽名双写为施法者/受者两位，打坐自愈时同为本人。
func sitFloat(b *frameBuilder, kind, applied, wasted int, name string) {
	b.custom(24, b.selfValue(), entergen.CustomInt(int32(kind)), entergen.CustomInt(int32(applied)),
		entergen.CustomInt(int32(wasted)), entergen.CustomInt(0), entergen.CustomString(sitcrossSkillID),
		entergen.CustomString("SkillNormal"), entergen.CustomWideString(name), entergen.CustomWideString(name))
}

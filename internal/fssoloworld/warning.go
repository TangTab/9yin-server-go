package fssoloworld

// 警戒态（LogicState=2，LS_WARNING）＝拔刀。客户端只在这个逻辑态把手持武器挂到
// 手上（=0 只渲染背部挂件），两条进入路径都要服务端推帧：
//
//	Z 键      C2S m292（零参）→ 翻 LogicState 0↔2，应答一帧单属性 0x10
//	          LogicState（官服「切换武器与招架」57.986→58.024 =2、
//	          59.564→59.605 =0、61.665→61.735 =2、64.225→64.262 =0；女号
//	          任务包 618.026→618.064 =2、619.691→619.729 =0）；
//	常态出招  受理簇末尾补一帧 LogicState=2（官服技能 1/4/6、格挡、完整引导-女
//	          六个样本一致，徒手新号同样带；已在 1 / 2 态的出招不带，被拒的
//	          出招也不带）——skill.go planSkillCast 的受理出口调
//	          drawWeaponOnCastLocked。
//
// 拔刀不计战斗活动：不动 fightAt、不排脱战计时，停在警戒态直到收刀或下一次
// 交手顶成战斗态（官服同理：技能 59.013 进 2 态后 98s 内零帧）。脱战也落到
// 这个状态并同样常驻、不自动回 0（官服各包脱战后只见 1↔2，没有回 0 的帧；
// combatcore.go playerCalm）——打完一场武器保持拔出，收刀按 Z。

import (
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

// clientCustomChangeWarning C2S m292 拔刀 / 收刀（CLIENT_CUSTOMMSG_CHANGEWARNING，零参）。
const clientCustomChangeWarning int32 = 292

// handleChangeWarning C2S m292（Z 拔/收刀，零参）：常态 ↔ 警戒态互翻，应答一帧
// 单属性 0x10 LogicState。只在 0 / 2 两态之间翻——战斗(1)/打坐(102)/演武(108)
// 等别的逻辑态忽略、零帧（2433 线 handleChangeWarningCustom 同口径）；带多余
// 参数的畸形消息同样忽略。
func (s *Server) handleChangeWarning(pl *Player, message entergen.CustomInbound) {
	if len(message.Values) != 1 {
		s.trace("change warning: 畸形 values=%d client=%d", len(message.Values), pl.Conn1)
		return
	}
	st := &pl.combat
	st.mu.Lock()
	s.ensureLiveLocked(st, pl)
	from := st.live.logic
	to := logicNormal
	switch from {
	case logicNormal:
		to = logicWarning
	case logicWarning:
	default:
		st.mu.Unlock()
		s.trace("change warning: 逻辑态 %d 忽略 client=%d", from, pl.Conn1)
		return
	}
	st.live.logic = to
	b := newFrameBuilder(pl)
	b.prop("LogicState", entergen.ByteValue(byte(to)))
	frames := b.frames
	st.mu.Unlock()
	s.sendFrames(pl, frames)
	s.trace("change warning: logic %d -> %d client=%d", from, to, pl.Conn1)
}

// drawWeaponOnCastLocked 常态下被受理的出招：切警戒态并在受理簇末尾补一帧
// LogicState=2（官服形，见文件头）。调用方持 combatState.mu、在受理帧全部入汇
// 之后调；别的逻辑态（战斗 / 警戒 / 打坐 / 演武…）原样不动。
func drawWeaponOnCastLocked(b *frameBuilder, st *combatState) {
	if st.live.logic != logicNormal {
		return
	}
	st.live.logic = logicWarning
	b.prop("LogicState", entergen.ByteValue(logicWarning))
}

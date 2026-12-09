// freshman.go 新手保护——江湖模式的开启门槛（2026-12-08）。规则与结算标记见 rolestate/freshman.go。
//
// 官服帧依据：
//
//	建档    保护中的号带 FreshManProtect=1（int32，紧排 HasLearnExtSkill / PKMode 之前：战斗\npc.pcapng
//	        旁观者建档「公良佳雯」）；不在保护里的号没有这一项（队伍.pcapng 新号首登 126 项只有 PKMode）。
//	C2S 291 [模式]：模式在线上是 double（1.0 / 2.0）。受理 → 只回本人一帧 0x10 PKMode
//	        （队伍.pcapng 2881.135 → 2881.247），旁观者收 0x2D（pkmode.go）。
//	拒切    战斗中江湖切回和平：模式不动、回 m1 [2,"8521"]「战斗中不可切回和平模式.」
//	        （队伍.pcapng 3053.385，此外什么都不发；脱战后 3058.898 再切就过）。保护中切
//	        江湖的应答没有官服样本（客户端把钮置灰了，只有快捷键发得出来），按同形回
//	        m1 [2,"8522"]「处于保护阶段,不可参加战斗或活动.」。
package fssoloworld

import (
	"fmt"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// 拒切时回的系统提示文案号（客户端 systeminfo.idres）。
const (
	pkTipInFight  = "8521" // 战斗中不可切回和平模式.
	pkTipFreshMan = "8522" // 处于保护阶段,不可参加战斗或活动.
)

// zuowangBook 坐忘功的建档行（再战江湖授予的那一本；guideLearnZuoWangGong 同源）。
func zuowangBook() rolestate.NeiGongBook {
	return rolestate.NeiGongBook{
		ConfigID:   rolestate.FreshManZuoWang,
		StaticData: 1,
		ItemType:   1002,
		Level:      1,
		MaxLevel:   36,
		Total:      750,
		Power:      120,
		MaxPower:   120,
		StrAdd:     2,
		StaAdd:     3,
		DexAdd:     2,
		IngAdd:     2,
		SpiAdd:     2,
		WuXing:     6, // 官服 ng_jh_001 行值（阴柔；目录刷新只在 0 时补）
	}
}

// freshManLoginPrepare 登录准备（幂等，enter.go storeLoadEnter）：按档置位客户端认定的
// FreshManProtect；存储服给规则上线前的旧档打的 FreshManBoost 标在这里消费——内功直接抬到
// 脱离新手保护的层数（用户 2026-12-08：存量测试对战的号直接设置内功达标）、置结算标记、
// 落档。新号建号即带结算标记、不带这个标，照规则修。排在经脉 / 实力点数等登录准备之前：
// 那些都按内功层数推。AI 玩家装载的是克隆来的档，不消费（它是真人档的影子，留到真人
// 登录时结算）。升层的三个入口（内修 / 演武 / 灌注）都收在 sendFacultyLevelUp，清保护
// 挂在那儿；离线修炼结算的两处在线入口另调 syncFreshManProtect。
func (s *Server) freshManLoginPrepare(pl *Player) {
	pl.freshManProtect = 0
	if !pl.haveRoleState {
		return
	}
	st := &pl.roleState
	if pl.bot == nil && st.FreshManBoost {
		st.FreshManBoost, st.FreshManSettled = false, true
		if !rolestate.FreshManPassed(st) {
			s.raiseNeiGongToFreshMan(pl)
		}
		s.sendRoleSave(pl)
	}
	if rolestate.FreshManProtected(st) {
		pl.freshManProtect = 1
	}
}

// raiseNeiGongToFreshMan 旧档结算（freshManLoginPrepare 消费 FreshManBoost 时调）：优先抬
// 坐忘功到十一层；没有坐忘功就抬运行书（回落首本）到五层；一本内功都没有的补一本坐忘功再
// 抬。逐层走 facultyLevelUp（书行 Total / Power / 档位加成与正常升层同口径），上限不够先抬上限。
func (s *Server) raiseNeiGongToFreshMan(pl *Player) {
	st := &pl.roleState
	var book *rolestate.NeiGongBook
	level := 0
	for i := range st.NeiGong {
		if st.NeiGong[i].ConfigID == rolestate.FreshManZuoWang {
			book, level = &st.NeiGong[i], rolestate.FreshManZuoWangLevel
			break
		}
	}
	if book == nil && len(st.NeiGong) > 0 {
		book, level = runningBookOf(st), rolestate.FreshManOtherLevel
	}
	granted := ""
	if book == nil {
		st.NeiGong = append(st.NeiGong, zuowangBook())
		book, level, granted = &st.NeiGong[len(st.NeiGong)-1], rolestate.FreshManZuoWangLevel, "（补发）"
		if st.CurNeiGong == "" {
			st.CurNeiGong = rolestate.FreshManZuoWang
		}
	}
	before, maxBefore := book.Level, book.MaxLevel
	if book.MaxLevel < level {
		book.MaxLevel = level
	}
	// 上限已在上面抬到不低于目标层：层顶之下每调一次必升一层，循环到目标层为止
	//（facultyLevelUp 的返回值是「常驻 buff 变没变」，不是「升没升」，不能拿它当循环条件）。
	for book.Level < level {
		s.facultyLevelUp(st, book)
	}
	s.trace("freshman: 旧档结算 %s：%s%s L%d→%d（上限 %d→%d）client=%d", pl.Name, granted, book.ConfigID,
		before, book.Level, maxBefore, book.MaxLevel, pl.Conn1)
}

// syncFreshManProtect 新手保护变了才发（升层到门槛后调，facultyact.go sendFacultyLevelUp）：
// 本人 0x10 FreshManProtect=0，看得到我的人 0x2D 同一属性；UseLimit 里带 FreshManProtect 的
// 技能行按新值重推 CanUse。值没变零帧。机器人没有连接、不升级，不走这里。
func (s *Server) syncFreshManProtect(pl *Player) {
	if pl.bot != nil || !pl.haveRoleState {
		return
	}
	now := byte(0)
	if rolestate.FreshManProtected(&pl.roleState) {
		now = 1
	}
	if now == pl.freshManProtect {
		return
	}
	pl.freshManProtect = now
	prop := entergen.FreshManProtectProp(now == 1)
	if frame, err := playerPropertyFrame(pl, prop); err == nil {
		s.sendToClient(pl, frame)
	} else {
		s.trace("freshman: FreshManProtect 帧编码失败 client=%d: %v", pl.Conn1, err)
	}
	s.pushPlayerPropsToPeers(pl, prop)
	if rows := s.skillCanUseDeltaFrames(pl); len(rows) > 0 {
		s.sendFrames(pl, rows)
	}
	s.trace("freshman: %s 新手保护 %d → %d client=%d", pl.Name, 1-now, now, pl.Conn1)
}

// pkModeSwitchBlocked C2S 291 切模式的两道门：放行回空，拦下回系统提示的文案号。
//
//	保护中 → 江湖   不开（客户端把江湖钮置灰了，这里挡快捷键）；
//	江湖 → 和平     战斗中不可切（官服队伍.pcapng 3053.385；脱战落警戒态后就能切）。
//
// gm pk 不设这两道门（gmPKCommand 直走 setPKMode）。
func (s *Server) pkModeSwitchBlocked(pl *Player, mode byte) string {
	if mode == 2 && rolestate.FreshManProtected(&pl.roleState) {
		return pkTipFreshMan
	}
	if mode == 1 && entergen.PKModeOf(&pl.roleState) == 2 && s.playerFighting(pl) {
		return pkTipInFight
	}
	return ""
}

// pkTipFrame 系统提示 m1 [2, 文案号]（官服拒切攻击模式时只发这一帧）。
func pkTipFrame(code string) ([]byte, error) {
	return entergen.CustomMessageFrame(1, entergen.CustomInt(2), entergen.CustomString(code))
}

// freshManStateText gm pk 读数里的新手保护一项（江湖钮为什么点不了）：未结算 / 保护中
//（优先报坐忘功，没有就报首本，连同它的门槛）/ 无。
func freshManStateText(st *rolestate.RoleState) string {
	switch {
	case !st.FreshManSettled:
		return "未结算（规则前的档，下次登录抬到达标）"
	case rolestate.FreshManPassed(st):
		return "无"
	}
	var pick *rolestate.NeiGongBook
	for i := range st.NeiGong {
		if b := &st.NeiGong[i]; pick == nil || b.ConfigID == rolestate.FreshManZuoWang {
			pick = b
		}
	}
	if pick == nil {
		return "保护中（没有内功；脱离要坐忘功十一层或其它内功五层）"
	}
	return fmt.Sprintf("保护中（%s L%d，脱离要 L%d；gm 设模式不受这道门）",
		pick.ConfigID, pick.Level, rolestate.NeiGongFreshManLevel(pick))
}

package fssoloworld

// companionteam.go 江湖伙伴的队伍面（参考服 cmd/protocol-probe/team_session.go 的口径）：
//
//	445 邀请   [445, 宽串 名字]：名字与伙伴档案完全相等、且伙伴就在邀请人这个场景 → 没队先
//	           建队（team.go 的官服单人建队簇）→ 伙伴立即入队，没有确认弹窗（参考服口径；
//	           官服真人邀请是 S2C 29 弹窗＋101 应答）。同图进队不自动跟随。
//	入队帧     team_rec 行 1（13 列：名 / 场景 / 队内位序 1）→ m395 [0,名,X,Z,HP%,MP%,SP%,buff]
//	           → TeamMemberCount=2
//	队伍状态   在队期间每秒比对两名成员的（坐标 / 血蓝 / buff），变了的发 m396 [2,名,(列,值)…]
//	311 踢出   [311, 宽串 名字]：名字是伙伴 → 离队、队保留：行删（0x12 行 1）→ m396 [3,名] →
//	           TeamMemberCount=1。伙伴留在原地。gm companion home 同一条离队簇，再回回程点。
//	312 / 444  整队清（team.go）；伙伴回回程点。
//	带队换图   队长切图：伙伴搬过去落在身后并开始跟随（参考服：跟随只从这里或 GM 开始），
//	           队伍保留，新场景重入时行 0 ＋行 1 重推。
//	下线       队自散（team.go），伙伴回回程点。
//
// 官服只有单人队的样本：多一行、m395 带状态、m396 的 3（删）都没有官服帧，形态按本仓单人
// 样例外推（参考服用「删光重发」的事务形，本仓按行号增量）。

import (
	"fmt"
	"net"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

func (c *companionEntity) hpPct() int { return pct(c.hp, c.profile.Combat.MaxHP) }
func (c *companionEntity) mpPct() int { return pct(c.mp, c.profile.Combat.MaxMP) }

func pct(cur int32, max int) int {
	if max <= 0 {
		return 100
	}
	return int(cur) * 100 / max
}

// companionKick 起心跳（已在跳就不重复挂）。
func (s *Server) companionKick(c *companionEntity) {
	if !c.pulseOn {
		c.pulseOn = true
		s.after(companionStep, s.companionPulse)
	}
}

// companionStatusValues 伙伴的队员状态七值（坐标 / 血蓝怒百分比 / buff 串）。
func companionStatusValues(c *companionEntity) (x, z float32, hp, mp int, sp float32, buffs string) {
	return float32(c.pos[0]), float32(c.pos[2]), c.hpPct(), c.mpPct(), 0, ""
}

// companionInvite C2S 445：只认伙伴的名字（真人多人队没做）。名字与档案完全相等、伙伴就在
// 这个场景、没被别的队占着 → 没队先建队（team.go 的官服单人建队簇）→ 伙伴挂进队里（独占）。
func (s *Server) companionInvite(pl *Player, name string) {
	c := s.companionOf()
	if c == nil || name != c.profile.Name {
		s.trace("team invite reject: %q 不是江湖伙伴（真人多人队没做）client=%d", name, pl.Conn1)
		return
	}
	if !c.inScene(playerScene(pl)) {
		s.trace("team invite reject: 伙伴不在 client=%d 的场景里", pl.Conn1)
		return
	}
	// 先判后建队：伙伴在别人队里时不能凭空给邀请人多出一支队。
	if c.team != nil && c.team != pl {
		s.trace("companion: 已在 %s 的队里，不进 %s 的队", c.team.Name, pl.Name)
		return
	}
	if pl.team == nil {
		s.teamCreate(pl)
	} else if pl.team.companion {
		return // 已在这支队里：重复 445 不重推
	}
	pl.team.companion, c.team = true, pl
	s.companionKick(c)
	s.companionPushRow(pl)
	id := pl.wireIdent()
	if frame, err := entergen.TeamMemberCountFrame(id.objectID, id.ownerID, 2); err == nil {
		s.sendToClient(pl, frame)
	}
	s.trace("companion: %s 入队 team=%d client=%d", c.profile.Name, pl.team.id, pl.Conn1)
}

// companionPushRow 伙伴的 team_rec 行 1 ＋ m395（当前状态），并把两名成员此刻的状态记成
// 已发（建队簇 / 属性块刚带过队长的、这里的 m395 刚带过伙伴的）——不记的话下一拍会原样
// 再推一遍 m396。入队与切图重入（team.go teamReentryPush：行 0 与属性块推完之后）共用。
func (s *Server) companionPushRow(pl *Player) {
	c := s.companion
	if c == nil {
		return
	}
	id := pl.wireIdent()
	if frame, err := entergen.TeamRecMemberRowFrame(id.objectID, id.ownerID, c.profile.Name, pl.roleState.Scene); err == nil {
		s.sendToClient(pl, frame)
	} else {
		s.trace("companion: team_rec 行编码失败: %v", err)
	}
	x, z, hp, mp, sp, buffs := companionStatusValues(c)
	if frame, err := entergen.TeamJoinStatusFrame(c.profile.Name, x, z, hp, mp, sp, buffs); err == nil {
		s.sendToClient(pl, frame)
	} else {
		s.trace("companion: m395 编码失败: %v", err)
	}
	// 记的是同一组值的 m396 形（下一拍比对的就是它）。
	if frame, err := entergen.TeamStatusFrame(c.profile.Name, x, z, hp, mp, sp, buffs); err == nil {
		c.sent[c.profile.Name] = string(frame)
	}
	if frame, err := s.teamStatusFrame(pl); err == nil {
		c.sent[pl.Name] = string(frame)
	}
}

// companionTeamTick 在队时每秒一拍：两名成员的（坐标 / 血蓝 / buff）变了才给队长发 m396。
func (s *Server) companionTeamTick(c *companionEntity) {
	pl := c.team
	if pl == nil || pl.State != PlOnline || pl.team == nil || !pl.team.companion {
		return
	}
	if frame, err := s.teamStatusFrame(pl); err == nil {
		s.companionSendChanged(c, pl, pl.Name, frame)
	}
	x, z, hp, mp, sp, buffs := companionStatusValues(c)
	if frame, err := entergen.TeamStatusFrame(c.profile.Name, x, z, hp, mp, sp, buffs); err == nil {
		s.companionSendChanged(c, pl, c.profile.Name, frame)
	}
}

// companionSendChanged 同一名成员的状态帧与上次发出的逐字节相同就不发。
func (s *Server) companionSendChanged(c *companionEntity, pl *Player, name string, frame []byte) {
	if digest := string(frame); c.sent[name] != digest {
		c.sent[name] = digest
		s.sendToClient(pl, frame)
	}
}

// companionKickOut C2S 311：只认队里的伙伴。
func (s *Server) companionKickOut(pl *Player, name string) {
	c := s.companion
	if c == nil || pl.team == nil || !pl.team.companion || name != c.profile.Name {
		s.trace("team kickout reject: %q 不是队里的江湖伙伴 client=%d", name, pl.Conn1)
		return
	}
	s.companionDetach(pl)
}

// companionDetach 伙伴离队、队保留（311 与「回回程点」共用）：行删（0x12 行 1）→ m396
// [3,名] → TeamMemberCount=1，队标摘掉。队没了的那两条路（teamDissolve /
// teamDropOnDisconnect）不走这里——它们有自己的收尾簇，只摘链接（companionReleaseTeam）。
// 是它带着走的就停跟随（参考服 RemoveCompanion 删巡游）；跟着队换过图的送回回程点，
// 不撂在别人的图里（之后别处的 445 请不到它）。
func (s *Server) companionDetach(pl *Player) {
	c := s.companion
	pl.team.companion, c.team = false, nil
	delete(c.sent, pl.Name)
	delete(c.sent, c.profile.Name)
	id := pl.wireIdent()
	s.sendToClient(pl, entergen.TeamRecDelRowFrame(id.objectID, id.ownerID, 1))
	if frame, err := entergen.TeamMemberLeaveFrame(c.profile.Name); err == nil {
		s.sendToClient(pl, frame)
	}
	if frame, err := entergen.TeamMemberCountFrame(id.objectID, id.ownerID, 1); err == nil {
		s.sendToClient(pl, frame)
	}
	s.trace("companion: %s 离队 team=%d client=%d", c.profile.Name, pl.team.id, pl.Conn1)
	if c.leader != pl {
		return
	}
	s.companionStopFollow(c)
	if !c.inScene(c.home) {
		s.companionTransfer(c, c.home, c.homePos)
	}
}

// companionFollowCaptain 带队换图：伙伴在 pl 的队里 → 搬到 pl 现在的场景、落在身后、开始
// 跟随。切图重入的 teamReentryPush 先调它，再推行 0 / 行 1。
func (s *Server) companionFollowCaptain(pl *Player) {
	c := s.companionOf()
	if c == nil || c.team != pl {
		return
	}
	scene := playerScene(pl)
	if scene == "" || c.inScene(scene) && c.status == companionFollowing {
		return
	}
	s.companionTransfer(c, scene, companionBehind(pl, companionDropBehind))
	c.leader, c.status = pl, companionFollowing
	s.companionKick(c)
	s.trace("companion: 带队换图 → %s，开始跟随 client=%d", scene, pl.Conn1)
}

// companionReleaseTeam 队伍没了（解散 / 退队 / 下线）：在队里的伙伴回回程点。
func (s *Server) companionReleaseTeam(pl *Player) {
	c := s.companion
	if c == nil || c.team != pl {
		return
	}
	c.team = nil
	delete(c.sent, pl.Name)
	delete(c.sent, c.profile.Name)
	s.companionSendHome(c)
}

// ---- GM ----

// gmCompanionCommand gm companion <who> [status | follow | stop | home]：读数、带它走、
// 停跟随、送回回程点。
func (s *Server) gmCompanionCommand(nc net.Conn, pl *Player, who string, fields []string) {
	c := s.companionOf()
	if c == nil {
		fmt.Fprintf(nc, ">gm companion: 伙伴缺席（档案场景解析不出；NINEYIN_COMPANION 可指一份 bots.json）\r")
		return
	}
	usage := ">usage: gm companion " + who + " [status | follow | stop | home]\r"
	if len(fields) >= 3 {
		switch fields[2] {
		case "follow":
			if !s.companionFollow(pl) {
				fmt.Fprintf(nc, ">gm companion: 伙伴不在 %s 的场景里（先到 %s 带它）\r", who, c.home)
				return
			}
			fmt.Fprintf(nc, ">gm companion: %s 开始跟随 %s\r", c.profile.Name, who)
		case "stop":
			s.companionStopFollow(c)
			fmt.Fprintf(nc, ">gm companion: %s 停跟随\r", c.profile.Name)
		case "home":
			s.companionSendHome(c)
			fmt.Fprintf(nc, ">gm companion: %s 回回程点\r", c.profile.Name)
		case "status":
		default:
			fmt.Fprint(nc, usage)
			return
		}
	}
	leader, team := "-", "-"
	if c.leader != nil {
		leader = c.leader.Name
	}
	if c.team != nil && c.team.team != nil {
		team = fmt.Sprintf("%s(%d)", c.team.Name, c.team.team.id)
	}
	fmt.Fprintf(nc, ">gm companion: %s 状态 %s 场景 %s 坐标 (%.1f, %.1f, %.1f) 血 %d/%d 蓝 %d/%d 队长 %s 在队 %s 观看者 %d\r",
		c.profile.Name, c.status, c.scene, c.pos[0], c.pos[1], c.pos[2], c.hp, c.profile.Combat.MaxHP,
		c.mp, c.profile.Combat.MaxMP, leader, team, len(c.watchers))
}

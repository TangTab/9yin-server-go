package fssoloworld

// team.go 组队系统最小面（docs\official\组队系统官服抓包定版.md §九，2026-12-08
// 资料\队伍.pcapng；进度 §123）：六命令（309 转团队 / 310 建队 / 312 离队 /
// 314 品质下限 / 315 分配方式 / 444 解散）＋team_rec 91 单人行＋属性块 352-360
// ＋m395/m396/m681（681 空参）。单人自成一队、队长恒本人；真人邀请 / 申请 / 踢人 /
// 转让（311/313/316/445/478）官服无样本，不做。例外是江湖伙伴（companionteam.go，
// 参考服口径）：445 名字对上伙伴 → 立即入队占 team_rec 行 1、TeamMemberCount=2；
// 311 名字对上伙伴 → 离队、队保留。4501 队长门槛的挂接等多人语义定了再说
// （暮色抓包单人列表进本未被拦，本服维持现状不拦）。
//
// 全在事件循环上跑（C2S 分发 / 断线清理 / reentry 簇）。

import (
	"sort"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

// C2S 组队命令号（client_custom_define.lua；官服抓包观测到的六个＋只认江湖伙伴的
// 445 邀请 / 311 踢出）。
const (
	clientCustomTeamTypeSet     int32 = 309 // TEAM_TYPE_SET [309, type]
	clientCustomTeamCreate      int32 = 310 // TEAM_CREATE []
	clientCustomTeamKickout     int32 = 311 // TEAM_KICKOUT [311, 宽串 名字]（只认江湖伙伴）
	clientCustomTeamLeave       int32 = 312 // TEAM_LEAVE []
	clientCustomTeamSetPickQual int32 = 314 // TEAM_SET_PICK_QUALITY [314, quality]
	clientCustomTeamSetPickMode int32 = 315 // TEAM_SET_PICK_MODE [315, mode]
	clientCustomTeamDestroy     int32 = 444 // TEAM_DESTROY []
	clientCustomTeamInvite      int32 = 445 // TEAM_INVITE [445, 宽串 名字]（只认江湖伙伴）
)

// teamPickModeDefault / teamPickQualityDefault 建队缺省（官服：队伍分配 2＋品质
// 下限铁 2——暮色外另一据点，队伍抓包 t=16.49 建队簇）。
const (
	teamPickModeDefault    = 2
	teamPickQualityDefault = 2
)

// gameTeam 一支队伍（单人自成一队；真人成员表为多人预留——官服多人行序未拍到，
// 别先填。队员只有江湖伙伴一种：companion＝它在队里，占 team_rec 行 1）。
type gameTeam struct {
	id          int32  // TeamID（服务器计数器；官服样本 7627）
	unique      string // TeamUniqueID（32 位十六进制）
	captainName string
	pickMode    byte
	pickQuality byte
	teamType    byte // TeamType（m309 转团队＝1）
	companion   bool // 江湖伙伴在队里（companionteam.go）
}

// teamTip m1 提示（kind＝首参：1 常规 / 2 强调——官服建队三连 2/1/1）。
func (s *Server) teamTip(pl *Player, kind int32, key string) {
	values := []entergen.CustomValue{entergen.CustomInt(kind), entergen.CustomString(key)}
	if frame, err := entergen.CustomMessageFrame(1, values...); err == nil {
		s.sendToClient(pl, frame)
	}
}

// teamPropsOf 队伍 → 属性块取值面。
func teamPropsOf(team *gameTeam) entergen.TeamProps {
	members := int32(1)
	if team.companion {
		members = 2
	}
	return entergen.TeamProps{
		TeamID:      team.id,
		Captain:     team.captainName,
		PickMode:    team.pickMode,
		PickQuality: team.pickQuality,
		MemberCount: members,
		UniqueID:    team.unique,
	}
}

// teamBuffsString m396 的 buff 串（通用 buff 占用槽的 ConfigID 按槽号升序
// 空格连接；官服形「buff_group_flag_101_1 buff_baosd_02_0 …」）。
func teamBuffsString(pl *Player) string {
	pl.combat.mu.Lock()
	defer pl.combat.mu.Unlock()
	slots := make([]int, 0, len(pl.combat.buffSlots))
	for slot := range pl.combat.buffSlots {
		slots = append(slots, slot)
	}
	sort.Ints(slots)
	ids := make([]string, 0, len(slots))
	for _, slot := range slots {
		if id := pl.combat.buffSlots[slot]; id != "" {
			ids = append(ids, id)
		}
	}
	return strings.Join(ids, " ")
}

// teamStatusFrame m396：坐标 / 血蓝怒百分比按当前会话态现算。
func (s *Server) teamStatusFrame(pl *Player) ([]byte, error) {
	hp, maxHP, sp, maxSP := 0, 0, 0, 0
	pl.combat.mu.Lock()
	hp, maxHP, sp, maxSP = pl.combat.live.hp, pl.combat.live.maxHP, pl.combat.live.sp, pl.combat.live.maxSP
	mp := pl.combat.mp
	pl.combat.mu.Unlock()
	hpPct, mpPct, spPct := 100, 100, float32(0)
	if maxHP > 0 {
		hpPct = hp * 100 / maxHP
	}
	if m := playerMaxMP(pl); m > 0 {
		mpPct = mp * 100 / m
	}
	if maxSP > 0 {
		spPct = float32(sp*100) / float32(maxSP)
	}
	pos := pl.roleState.Position
	return entergen.TeamStatusFrame(pl.Name, float32(pos[0]), float32(pos[2]),
		hpPct, mpPct, spPct, teamBuffsString(pl))
}

// ---- 建队 / 解散簇 ----

// teamCreate C2S 310：建队簇（官服形一拍内整簇；+40ms 的三帧 0x13 官服有间隔，
// 本服连发——客户端无间隙要求）。
func (s *Server) teamCreate(pl *Player) {
	if pl.team != nil {
		s.trace("team create reject: 已在队伍 %d 里 client=%d", pl.team.id, pl.Conn1)
		return
	}
	s.teamSeq++
	team := &gameTeam{
		id:          s.teamSeq,
		unique:      entergen.NewTeamUniqueID(),
		captainName: pl.Name,
		pickMode:    teamPickModeDefault,
		pickQuality: teamPickQualityDefault,
	}
	if s.teams == nil {
		s.teams = map[int32]*gameTeam{}
	}
	pl.team = team
	s.teams[team.id] = team
	id := pl.wireIdent()

	// 0x11 行（c1/c7/c9 空值）→ m395 加入 → 属性块六条 → m681 ×2 → m1 三连。
	if frame, err := entergen.TeamRecRowFrame(id.objectID, id.ownerID, team.captainName); err == nil {
		s.sendToClient(pl, frame)
	}
	if frame, err := entergen.TeamJoinNotifyFrame(team.captainName); err == nil {
		s.sendToClient(pl, frame)
	}
	if frames, err := entergen.TeamPropsFrames(id.objectID, id.ownerID, teamPropsOf(team)); err == nil {
		for _, frame := range frames {
			s.sendToClient(pl, frame)
		}
	}
	if frames, err := entergen.TeamRegisterFrames(true); err == nil {
		for _, frame := range frames {
			s.sendToClient(pl, frame)
		}
	}
	s.teamTip(pl, 2, "7307") // 组建队伍成功
	s.teamTip(pl, 1, entergen.TeamPickModeTip(team.pickMode))
	s.teamTip(pl, 1, entergen.TeamPickQualityTip(team.pickQuality))
	// 三帧 0x13 补 c1 场景 / c7 实力 / c9 称号 → m396 状态。
	power := s.powerLevelOf(pl)
	s.teamGrid(pl, entergen.TeamColScene, entergen.RecordString(pl.roleState.Scene))
	s.teamGrid(pl, entergen.TeamColPower, entergen.RecordByte(uint32(power.Level)))
	s.teamGrid(pl, entergen.TeamColLevelTtl, entergen.RecordString(s.powerTitle(power.Level)))
	if frame, err := s.teamStatusFrame(pl); err == nil {
		s.sendToClient(pl, frame)
	}
	s.trace("team: 建队 id=%d unique=%s 队长=%s client=%d", team.id, team.unique, team.captainName, pl.Conn1)
}

// teamGrid 0x13 逐格写 team_rec 行 0。
func (s *Server) teamGrid(pl *Player, column int, value entergen.RecordCell) {
	id := pl.wireIdent()
	if frame, err := entergen.TeamRecGridFrame(id.objectID, id.ownerID, column, value); err == nil {
		s.sendToClient(pl, frame)
	}
}

// teamDissolve 解散 / 退队共用收尾簇（官服 m444 与 m312 应答同形）。
func (s *Server) teamDissolve(pl *Player, tip string, why string) {
	team := pl.team
	if team == nil {
		s.trace("team %s reject: 不在队伍里 client=%d", why, pl.Conn1)
		return
	}
	id := pl.wireIdent()
	// 属性块六条清零 → 0x14 卸表 → m395 4 → m681 ×2 → m1。
	if frames, err := entergen.TeamPropsFrames(id.objectID, id.ownerID, entergen.TeamProps{}); err == nil {
		for _, frame := range frames {
			s.sendToClient(pl, frame)
		}
	}
	s.sendToClient(pl, entergen.TeamRecUnmountFrame(id.objectID, id.ownerID))
	if frame, err := entergen.TeamClearNotifyFrame(); err == nil {
		s.sendToClient(pl, frame)
	}
	if frames, err := entergen.TeamRegisterFrames(false); err == nil {
		for _, frame := range frames {
			s.sendToClient(pl, frame)
		}
	}
	s.teamTip(pl, 2, tip)
	pl.team = nil
	if team.companion {
		team.companion = false
		s.companionReleaseTeam(pl) // 伙伴在队里：队没了，回回程点
	}
	delete(s.teams, team.id)
	s.trace("team: %s id=%d client=%d（%s）", why, team.id, pl.Conn1, tip)
}

// teamDropOnDisconnect 断线静默清队（官服离线行为未拍；单人队＝自散，无帧）。
// 队伍表项一并删——只清 pl.team 会漏 s.teams（建队后断线未解散的每次漏一个）。
func (s *Server) teamDropOnDisconnect(pl *Player) {
	if team := pl.team; team != nil {
		pl.team = nil
		delete(s.teams, team.id)
		if team.companion {
			team.companion = false
			s.companionReleaseTeam(pl)
		}
		s.trace("team: 断线自散 id=%d client=%d", team.id, pl.Conn1)
	}
}

// teamReentryPush 重入簇重推（sceneswitch.go reentryReady；0x0C 清了玩家对象上
// 的记录行与属性）：team_rec 行 0（当前值一步到位，含现场景）＋属性块六条。
// 官服在暮色包就绪簇的 `0x13 rec=91 c1=…` 就是这路的跨场景同步。
// 伙伴在队里（带队换图）：先把它搬过来开始跟随，行 0 / 属性块之后再推它的行 1
// 与 m395（companionteam.go）。
func (s *Server) teamReentryPush(pl *Player) {
	team := pl.team
	if team == nil || !pl.haveRoleState {
		return
	}
	s.companionFollowCaptain(pl)
	id := pl.wireIdent()
	power := s.powerLevelOf(pl)
	cells := entergen.TeamRecRowCells(team.captainName)
	cells[entergen.TeamColScene] = entergen.RecordString(pl.roleState.Scene)
	cells[entergen.TeamColPower] = entergen.RecordByte(uint32(power.Level))
	cells[entergen.TeamColLevelTtl] = entergen.RecordString(s.powerTitle(power.Level))
	if frame, err := entergen.RecordAddRowTargetFrame(0, id.objectID, id.ownerID,
		entergen.TeamRecordIndex(), 0, cells); err == nil {
		s.sendToClient(pl, frame)
	}
	if frames, err := entergen.TeamPropsFrames(id.objectID, id.ownerID, teamPropsOf(team)); err == nil {
		for _, frame := range frames {
			s.sendToClient(pl, frame)
		}
	}
	if team.companion {
		s.companionPushRow(pl)
	}
}

// ---- C2S ----

// handleTeamCommand 组队命令分发（custom.go clientCustom 的队案件）。
func (s *Server) handleTeamCommand(pl *Player, id int32, message entergen.CustomInbound) {
	if !s.requireRoleState(pl, id) {
		return
	}
	switch id {
	case clientCustomTeamTypeSet:
		// m309 [309, type]：转团队（官服在队中 m309 1 → m1 30205 转化团队成功；
		// 无队时的官服应答未拍——静默拒）。
		if pl.team == nil {
			s.trace("team type set reject: 不在队伍里 client=%d", pl.Conn1)
			return
		}
		if len(message.Values) >= 2 {
			if t, ok := message.Values[1].ExactInt32(); ok && t >= 0 && t <= 255 {
				pl.team.teamType = byte(t)
			}
		}
		s.teamTip(pl, 2, "30205")
	case clientCustomTeamCreate:
		s.teamCreate(pl)
	case clientCustomTeamLeave:
		s.teamDissolve(pl, "29351", "退队")
	case clientCustomTeamSetPickQual:
		// m314 [314, quality]：官服只回 m1 文案（无属性帧）。
		if pl.team == nil {
			s.trace("team pick quality reject: 不在队伍里 client=%d", pl.Conn1)
			return
		}
		q := int(teamPickQualityDefault)
		if len(message.Values) >= 2 {
			if v, ok := message.Values[1].ExactInt32(); ok && v >= 1 && v <= 5 {
				q = int(v)
			}
		}
		pl.team.pickQuality = byte(q)
		if tip := entergen.TeamPickQualityTip(byte(q)); tip != "" {
			s.teamTip(pl, 1, tip)
		}
	case clientCustomTeamSetPickMode:
		// m315 [315, mode]：0x10 prop354 ＋（模式≠3）0x13 c4 写 0→1 两帧 ＋ m1
		//（官服形；模式 4 无专属文案）。
		if pl.team == nil {
			s.trace("team pick mode reject: 不在队伍里 client=%d", pl.Conn1)
			return
		}
		mode := int(teamPickModeDefault)
		if len(message.Values) >= 2 {
			if v, ok := message.Values[1].ExactInt32(); ok && v >= 0 && v <= 5 {
				mode = int(v)
			}
		}
		pl.team.pickMode = byte(mode)
		id := pl.wireIdent()
		if frame, err := entergen.TeamPickModePropFrame(id.objectID, id.ownerID, byte(mode)); err == nil {
			s.sendToClient(pl, frame)
		}
		if mode != 3 {
			s.teamGrid(pl, entergen.TeamColTeamwork, entergen.RecordByte(0))
			s.teamGrid(pl, entergen.TeamColTeamwork, entergen.RecordByte(1))
		}
		if tip := entergen.TeamPickModeTip(byte(mode)); tip != "" {
			s.teamTip(pl, 1, tip)
		}
	case clientCustomTeamDestroy:
		s.teamDissolve(pl, "7312", "解散")
	case clientCustomTeamInvite, clientCustomTeamKickout:
		// m445 / m311 [号, 宽串 名字]：只认江湖伙伴（companionteam.go；参考服口径
		// ——名字完全相等、同图才入队；真人多人队不做）。
		name := ""
		if len(message.Values) >= 2 {
			name = message.Values[1].Text
		}
		if id == clientCustomTeamInvite {
			s.companionInvite(pl, name)
		} else {
			s.companionKickOut(pl, name)
		}
	default:
		s.trace("team unhandled id=%d client=%d", id, pl.Conn1)
	}
}

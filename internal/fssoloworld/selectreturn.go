package fssoloworld

// selectreturn.go 返回选择角色（C2S 305 CHECKED_SELECTROLE）。
//
// 客户端（form_system_option.lua form_system_option_OnClickReLogin）：系统菜单
// 「返回选择角色」→ 发 m305 [1]（预检）→ 弹「等待 10 秒返回角色选择」窗（只能
// 取消；期间进战斗即取消）→ 10 秒到点自行放行：发 m305 [0]、game_config.res_login
// =true，然后留在场景里等服务端。选角页不是客户端自己切的——Lua 里没有任何一处
// set_current_stage("roles")，是服务端下发的 0x04 角色清单让客户端原生切回选角页
//（官服抓包：清单之后到客户端重发 op04 选角之间零帧）。此前本仓不应答 305，客户
// 端等满 10 秒后毫无变化。
//
// 官服四份样本（资料 树 72 个包全扫；入门2 8032 线 595.307→610.296、战斗\登陆
// 7072 线只拍到确认段、更改快捷键 7112 线、跳过引导-男 7114 线）：
//
//	C2S m305 [1] → 约 11 秒里服务端零应答（只有常规的 m294 / 位移 / 心跳）
//	C2S m305 [0] → 39–62ms 后离场簇：m176[1]、0x10 LastOffLineTime、
//	               （0x10 LogicState=0——四份里两份带）、m529 / m521 /
//	               m513"end" / m646 / m645、0x13×16、m681[4,n]、m708[99]、
//	               m405[2]、m758[1]、m254、m251、m600[4]、m753[12]、
//	               逐 buff 摘除（m169[1,…] → 0x10 BufferInfoN=""）、m273、
//	               m191[13] / [23]、m176[1]、0x25、0x1F
//	             → 0x04 角色清单 →（客户端切回选角页）→ 数秒后 C2S op04 重选
//	               → 正常进场序（0x32 起）
//
// 离场簇是官服各玩法模块的「收尾」广播，四份样本按线上帧序次序完全一致（只有
// 可选帧带不带的差别；pcapevents 的时间线把同秒帧按帧号倒序打，别照它读次序）。
// 本服只发有对应子系统的那几帧（selectLeaveFrames）：桃花阵 / 家园 / 武极道 /
// 沙漠护送 / 跨服招募 / 市集 / 挂机问答这些模块本服没有，客户端也没进过那些状态。
//
// 服务端语义＝「角色下线，连接不断」：走与断线同一段离场链（server.go leaveWorld：
// 存档 → 离开副本 → playerLeave），区别只在——
//   - 离场帧发得出去（客户端还在场景里）；断线时这些帧无处可去，所以不发；
//   - 连接键还在：旧会话按连接键留下的引用（NPC 的仇恨目标、脚本句柄）不会像
//     断线那样自己失效——离场这一拍显式让 NPC 脱战（npcForgetPlayer），出册的
//     旧对象置 retired（帧 / 存档一律丢），再给这条连接挂一个新的 PlLogged
//     对象：零会话态，重选角走的就是首次登录那条 clientChooseRole →
//     storeLoadEnter；它的 atSelect 让 playerByKey 在选角期间查不到人。
//   - 旧会话的在途消息还会到（位移 / 对时 / 迟到的 0x09）：选角对象上只认
//     selectPageOps 里的 op（entryClientMessage 白名单），clientActivity /
//     dispatchCustom 入口另有一道闸兜直接调进来的。

import (
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

// m305 的 state 参（form_system_option.lua：PRE_SELECT_ROLE=1 / SELECT_ROLE=0）。
const (
	selectRolePreCheck int32 = 1
	selectRoleConfirm  int32 = 0
)

// serverCustomCloseGMCCForm S2C m176 close_gmcc_form（官服离场簇首尾各一条）。
const serverCustomCloseGMCCForm int32 = 176

// selectPageOps 选角页上客户端会发的 op（内网 msgtype）。官服 跳过引导-男 回到选角页
// 之后，同一条连接上的上行只有 op06 删角、op03 取世界信息、op05 建角、op04 选角和
// 0x18 心跳；op01 / op02 是登录前的两样，一并放行。退到选角的连接上，不在这张表里的
// 一律不受理（entryClientMessage）——官服离场簇开始后这条连接上的活动消息都没有应答。
var selectPageOps = map[uint32]bool{
	clientMsgGetVerify:  true, // op01
	clientMsgLogin:      true, // op02
	clientMsgWorldInfo:  true, // op03
	clientMsgChooseRole: true, // op04
	clientMsgCreateRole: true, // op05
	clientMsgDeleteRole: true, // op06
	clientMsgPing:       true, // op18
}

// handleCheckedSelectRole C2S 305 [305, state]。事件循环上跑。
func (s *Server) handleCheckedSelectRole(pl *Player, message entergen.CustomInbound) {
	if len(message.Values) < 2 {
		return
	}
	state, ok := message.Values[1].ExactInt32()
	if !ok {
		return
	}
	switch state {
	case selectRolePreCheck:
		// 预检不应答（官服样本里确认前零应答）：客户端等满 10 秒自己发确认。
		s.trace("select return: 预检 client=%d name=%q", pl.Conn1, pl.Name)
	case selectRoleConfirm:
		s.returnToSelect(pl)
	}
}

// returnToSelect 角色离场、连接留在选角页（C2S 305 [0]）。
func (s *Server) returnToSelect(pl *Player) {
	if pl.State != PlOnline || !pl.haveRoleState || pl.bot != nil {
		// 不在场（还没进过角色 / 已经退了）：没有角色可离。客户端此刻已经把等待
		// 窗关掉了，留在场景里。
		s.trace("select return: client=%d 不在场（%s），忽略", pl.Conn1, pl.State)
		return
	}
	conn1, conn2, account, name := pl.Conn1, pl.Conn2, pl.Account, pl.Name

	// 离场帧：此刻 ident / 面板同步态都还是这一场的。
	s.selectLeaveFrames(pl)

	// 切图在途的话，间隙后那段进场簇不必再排（排了也发不出去）。
	pl.sceneSwitchMu.Lock()
	pl.sceneSwitch = nil
	pl.sceneSwitchMu.Unlock()

	// 角色离场：与断线同一段，旧对象出册后置 retired。
	s.leaveWorld(pl, true)

	// 连接还在：挂一个新的 PlLogged 对象（零会话态），再要角色清单——回执经
	// storeRolesList 下行 0x04，客户端原生切回选角页。
	np := s.players.AddPlayer(conn1, conn2, account)
	np.atSelect = true
	s.players.SetPlayerState(np, PlLogged)
	s.trace("select return: %s 退到选角 client=%d", name, conn1)
	if !s.inner.SendToAllStore(0, 0x10, accountRolesQuery(conn1, conn2, account)) {
		s.trace("(SoloWorld::PlayerStateGetting)store absent, no-role fallback client=%d", conn1)
		s.sendRolesFrame(np, nil)
	}
}

// selectLeaveFrames 退到选角的离场帧——官服簇里有对应子系统的那几帧，次序照四份
// 样本的线上帧序：m176 → LogicState=0 → 计数 / 倒计时两窗 → 逐 buff 摘除 →
// m176 → 0x25 → 0x1F（存档位）。末尾的 0x04 角色清单不在这里，它排在离场链之后
// （returnToSelect）。
func (s *Server) selectLeaveFrames(pl *Player) {
	// 掉落箱不在这里关：playerLeave 里的非通知关闭已经清了观看关系，通知帧（State="" /
	// 0x16）官服离场簇里没有，客户端也马上整场拆掉。NPC 菜单按连接号挂着，连接不断，
	// 得在这里清（顺带恢复被对话停住的行人）。
	s.clearNPCMenu(pl)
	s.endFightSession(pl, "退到选角")
	s.npcForgetPlayer(persistKey(pl.Conn1, pl.Conn2), "玩家退到选角")
	if frame, err := entergen.CustomMessageFrame(serverCustomCloseGMCCForm, entergen.CustomInt(1)); err == nil {
		s.sendToClient(pl, frame)
	}
	// 官服四份样本里两份带这一帧、两份不带，条件没查出来（入门2 整场没有任何一帧把
	// 玩家的逻辑态置成非 0，离场时照样带）——无条件发：常态下是同值赋位。
	if frame, err := playerPropertyFrame(pl,
		entergen.NamedProperty("LogicState", entergen.ByteValue(logicNormal))); err == nil {
		s.sendToClient(pl, frame)
	}
	if frame, err := entergen.CountLimitCloseFrame(); err == nil {
		s.sendToClient(pl, frame)
	}
	if frame, err := entergen.TimeLimitCloseFrame(); err == nil {
		s.sendToClient(pl, frame)
	}
	// 下线清的 buff（OffLineClear=1）：官服离场时逐个发摘除簇。跨登录保留的不摘
	//——它们还在档里，重进时随登录帧重挂。
	s.detachPlayerBuffsWhere(pl, func(buff combatBuff) bool { return buff.offLineClear })
	if frame, err := entergen.CustomMessageFrame(serverCustomCloseGMCCForm, entergen.CustomInt(1)); err == nil {
		s.sendToClient(pl, frame)
	}
	id := pl.wireIdent()
	pos := pl.roleState.Position
	s.sendToClient(pl, entergen.UnlinkFrame(id.objectID, id.ownerID))
	s.sendToClient(pl, entergen.LocationFrame(id.objectID, id.ownerID,
		float32(pos[0]), float32(pos[1]), float32(pos[2]), float32(pos[3])))
}

// npcForgetPlayer 还记着这个玩家的 NPC 全部脱战。断线时它们下一拍决策靠连接键
// 查不到人自己归位（npcThink）；退到选角连接键还在，人重进同一场景后旧目标会
// 重新有效——离场这一拍显式清掉。
func (s *Server) npcForgetPlayer(key uint64, reason string) {
	for _, f := range s.allFighters() {
		f.mu.Lock()
		mine := f.target == key
		f.mu.Unlock()
		if !mine {
			continue
		}
		s.npcCalm(f, reason)
		f.mu.Lock()
		if f.target == key { // npcCalm 只清战斗态的；非战斗态挂着的目标一并摘
			f.target, f.wakeDue = 0, false
		}
		f.mu.Unlock()
	}
}

// pkmode.go 攻击模式与攻击保护（2026-12-08；用户：「敌对状态没有设置对」）。
//
// 此前这一块是空的：客户端切攻击模式（C2S 291）、勾攻击保护（C2S 293）服务端一条都不受理；
// 自己的 0x0D 不带 PKMode（客户端切换快捷键按自己对象上的 PKMode 翻转，缺了它按键没反应）；
// 旁观者建档把 PKMode 写死成 1。官服帧（entergen/pkmode.go 头注）定下来的口径：
//
//	模式值    1 和平 / 2 江湖（客户端 share__pk_define；群战包 541 人只有这两个值）——
//	          旁观者建档写死的 1 在这套编号里是「人人和平」。参考仓的 0 和平 / 1 江湖是旧一代
//	          客户端的编号，不能照搬。
//	291       [模式] → 落档；本人 0x10 PKMode、看得到我的人 0x2D PKMode（官服切模式后旁观者收
//	          的就是单属性 0x2D）。阵营 / 戕屠按场景、状态自动切，不收客户端上行。两道门（保护
//	          中切不了江湖、战斗中切不回和平）在 freshman.go，gm pk 不设。
//	293       [项, 勾] → 落档；本人 0x10 IsProtect*。保护勾选只给自己（官服旁观者建档
//	          0 帧带 IsProtect*），不广播。
//	克隆人    跟生成者的模式：生成者切了，名下克隆人一并切、各推 0x2D（AI 玩家设计书 Q-B4
//	          「敌对色由攻击模式决定」；参考仓战斗假人同款联动）——客户端攻击门是按攻守
//	          两边的 PKMode 判的，克隆人停在和平就打不了。
//
// 客户端攻击门（引擎 CanAttackPlayer）与红名着色这一侧没有官服样本，本文件只管把状态
// 按官服形发对；打不打得到、名字红不红要真机看（设计书 §十三 M2）。
package fssoloworld

import (
	"fmt"
	"net"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

// C2S 自定义消息号（客户端 share__client_custom_define）。
const (
	clientCustomSetPKMode    int32 = 291 // [模式]：和平 / 江湖钮、切换攻击模式快捷键
	clientCustomSetPKProtect int32 = 293 // [项, 勾]：攻击保护十项
)

// handleSetPKMode C2S 291 [模式]。只认和平（1）/ 江湖（2）：阵营 / 戕屠是自动切的，客户端
// 面板上那两颗钮也没有点击处理（form_main_player.xml 的 btn_pkstate3/4）。模式没变也回本人
// 一帧——快捷键的翻转、攻击门都读自己对象上的 PKMode。
func (s *Server) handleSetPKMode(pl *Player, message entergen.CustomInbound) {
	if pl.bot != nil {
		return // 机器人没有连接，上行到不了这里；保险
	}
	mode, ok := int32(0), false
	if len(message.Values) >= 2 {
		mode, ok = message.Values[1].ExactInt32()
	}
	if !ok || (mode != 1 && mode != 2) {
		s.trace("pk: 291 不认的模式 client=%d values=%d", pl.Conn1, len(message.Values))
		return
	}
	// 两道门（freshman.go pkModeSwitchBlocked）：保护中切不了江湖、战斗中切不回和平——
	// 模式不动，只回一条系统提示（官服拒切的形）。
	if tip := s.pkModeSwitchBlocked(pl, byte(mode)); tip != "" {
		if frame, err := pkTipFrame(tip); err == nil {
			s.sendToClient(pl, frame)
		}
		s.trace("pk: 291 切模式被拦 client=%d：m1 %s", pl.Conn1, tip)
		return
	}
	s.setPKMode(pl, byte(mode), "291")
}

// setPKMode 设攻击模式（C2S 291 与 gm pk 同一条链）：落档 → 本人 0x10 → 变了才给看得到我的人
// 推 0x2D、存档 → 名下克隆人跟着切。
func (s *Server) setPKMode(pl *Player, mode byte, source string) {
	before := entergen.PKModeOf(&pl.roleState)
	pl.roleState.PKMode = mode
	if frame, err := playerPropertyFrame(pl, entergen.PKModeProp(mode)); err == nil {
		s.sendToClient(pl, frame)
	} else {
		s.trace("pk: %s PKMode 帧编码失败 client=%d: %v", source, pl.Conn1, err)
	}
	if before != mode {
		s.pushPKModeToPeers(pl, mode)
		s.sendRoleSave(pl)
		s.trace("pk: %s 攻击模式 %d（%s）→ %d（%s）client=%d", source, before, entergen.PKModeName(before),
			mode, entergen.PKModeName(mode), pl.Conn1)
	}
	for _, bot := range s.botOwned(pl) {
		if entergen.PKModeOf(&bot.roleState) == mode {
			continue
		}
		bot.roleState.PKMode = mode
		s.pushPKModeToPeers(bot, mode)
	}
}

// pushPKModeToPeers 给看得到 pl 的人推一帧 0x2D、只带 PKMode（官服切模式的形：n=1）。
func (s *Server) pushPKModeToPeers(pl *Player, mode byte) {
	s.pushPlayerPropsToPeers(pl, entergen.PKModeProp(mode))
}

// pushPlayerPropsToPeers 给看得到 pl 的人推一帧 0x2D、只带这几条属性（单对象增量，n=1）。
func (s *Server) pushPlayerPropsToPeers(pl *Player, props ...entergen.IndexedProperty) {
	id := pl.wireIdent()
	frame, err := entergen.ServerAllPropFrame([]entergen.AllPropEntry{{
		ObjectID: id.objectID, OwnerID: id.ownerID, Props: props,
	}})
	if err != nil {
		s.trace("pk: %s 单对象增量编码失败: %v", pl.Name, err)
		return
	}
	s.presenceSend(pl, frame)
}

// handleSetPKProtect C2S 293 [项, 勾]：项号 1..10（entergen/pkmode.go 的十项），勾 0 / 1。
// 落档 + 本人 0x10 IsProtect*；不广播（只给自己的攻击门用）。
func (s *Server) handleSetPKProtect(pl *Player, message entergen.CustomInbound) {
	if pl.bot != nil {
		return
	}
	index, on, ok := int32(0), int32(0), false
	if len(message.Values) >= 3 {
		index, ok = message.Values[1].ExactInt32()
		if ok {
			on, ok = message.Values[2].ExactInt32()
		}
	}
	prop, known := entergen.PKProtectPropOf(int(index))
	if !ok || !known || (on != 0 && on != 1) {
		s.trace("pk: 293 不认的项 / 勾 client=%d values=%d", pl.Conn1, len(message.Values))
		return
	}
	before := pl.roleState.PKProtect
	bit := uint16(1) << uint(prop.Index)
	if on == 1 {
		pl.roleState.PKProtect |= bit
	} else {
		pl.roleState.PKProtect &^= bit
	}
	if frame, err := playerPropertyFrame(pl, entergen.PKProtectPropValue(prop, on == 1)); err == nil {
		s.sendToClient(pl, frame)
	} else {
		s.trace("pk: 293 %s 帧编码失败 client=%d: %v", prop.Name, pl.Conn1, err)
	}
	if before != pl.roleState.PKProtect {
		s.sendRoleSave(pl)
		s.trace("pk: 293 攻击保护 %d（%s）→ %d client=%d", prop.Index, prop.Label, on, pl.Conn1)
	}
}

// pkProtectLabels 勾着的保护项文案（项号升序）；一个没勾回「无」。
func pkProtectLabels(mask uint16) string {
	var labels []string
	for _, p := range entergen.PKProtectProps() {
		if mask&(1<<uint(p.Index)) != 0 {
			labels = append(labels, p.Label)
		}
	}
	if len(labels) == 0 {
		return "无"
	}
	return strings.Join(labels, "、")
}

// gmPKCommand gm pk <who> [和平|江湖|1|2]：读 / 设攻击模式（pkmode.go）。读数两行：攻击模式与
// 保护项、新手保护（freshman.go freshManStateText——江湖钮为什么点不了看第二行）。设走与
// C2S 291 同一条链（本人 0x10、旁观者 0x2D、克隆人跟着切）。客户端的江湖钮新手点不了
// （refresh_PK_mode：fight:IsFreshman 时禁用），服务端的两道门（新手保护、战斗中切回和平）
// GM 都不设。
func (s *Server) gmPKCommand(nc net.Conn, pl *Player, who string, fields []string) {
	if len(fields) == 3 {
		var mode byte
		switch strings.ToLower(strings.TrimSpace(fields[2])) {
		case "1", "和平":
			mode = 1
		case "2", "江湖":
			mode = 2
		default:
			fmt.Fprintf(nc, ">gm pk %s: 模式只认 和平|江湖|1|2（阵营 / 戕屠是自动切的）\r", who)
			return
		}
		s.setPKMode(pl, mode, "gm")
	} else if len(fields) != 2 {
		fmt.Fprint(nc, ">usage: gm pk <who> [和平|江湖|1|2]\r")
		return
	}
	mode := entergen.PKModeOf(&pl.roleState)
	fmt.Fprintf(nc, ">gm pk %s: 攻击模式=%d（%s） 保护=%s\r", who, mode, entergen.PKModeName(mode),
		pkProtectLabels(pl.roleState.PKProtect))
	fmt.Fprintf(nc, ">gm pk %s: 新手保护=%s\r", who, freshManStateText(&pl.roleState))
}

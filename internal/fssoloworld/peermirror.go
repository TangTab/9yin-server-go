package fssoloworld

// peermirror.go 真人玩家的战斗面给旁人看（2026-12-09；官服抓包 资料\队伍.pcapng
// 两条线逐帧定版，进度 §129）。此前互见只有建档 / 外观 / 位移（presence.go 头注
// 「不含：战斗动作 / 受击 / 血量」），AI 玩家才有出口（botmirror.go）。官服里
// 旁观者看到的别人的战斗面是三层（B 线关于 A 的全量清点：0x10 只有 InParry /
// LogicState / CurSkillTarget / CurSkillCanNoLimit / State 五种，0x2D 二十来种）：
//
//	自己的公共帧原样下发   攻击方的 m19 / m20 / m337 成组出现在受击方线路上；别人的
//	                       CurSkillTarget / LogicState / InParry / CurSkillCanNoLimit / State
//	                       是带对方对象号的 0x10（2910.581 B 线：A 的 CurSkillTarget=B 与
//	                       m337 / m19 同拍；3010.507 CurSkillCanNoLimit）。
//	受击者的判定帧         m24 8 / 7 / 17 / 40、m18、m205——发给出招的人，也发给在场
//	                       其他人；受击者自己的私有属性位（HP / HitHP / SP / FP…）不外发。
//	                       破架 buff 的 m169 挂 / 摘只到受击者本人（攻方线路上没有，
//	                       2921.347；受击者线路上有）。
//	生存值 0x2D            官服 0.1～0.4 秒后跟一帧 0x2D，只带变了的那几项、同一段时间
//		                       内的变化并成一帧（2921.543 A：FP=3；3011.426 A：FP=36 SP=10；
//	                       3115.313 A：SP / HPRatio / HitHPRatio / CantAttack；3132.010
//	                       A：SP / MPRatio / Dead / CantAttack / HitHPRatio；2910.722 A：
//	                       MPRatio）。这里不延时，受击 / 回复之后变了就发。血只有比值没有
//	                       数值。
//
// 前两层走 sendToClient 的本人镜像（mirrorSelfFrame：白名单内、主体是自己才转）；
// 第三层是 vitalsMirror。受击者是玩家的那一拍另有带主体的帧（combatcore.go
// frameSink.player / playerPrivate / peerProps）——帧汇自己分发给主体本人与它的
// 对端，不过镜像（过就是双份；只有受击者的私有帧走 sendToClient，它们不经别的路径
// 到对端，里面夹着的公开状态位靠镜像过去）。
//
// 官服对端还收得到别人的 buff 槽（BufferInfo3–11，0x2D 里变了就带）与 PKMode：buff 槽
// 这里没镜像（待裁决，进度 §129）；PKMode 走 pkmode.go 的 pushPlayerPropsToPeers。
//
// 机器人不走这里（它的出口在 botmirror.go：没有连接，「本来会收到」的帧经
// sendToClient 分流过去）。NINEYIN_PLAYER_PRESENCE=off 时互见整体关停，镜像随之关。

import (
	"encoding/binary"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

// peerMirrorCustomIDs 本人出了招 / 挨了打，旁人该看到的自定义帧（主体＝自己）。
// m24 族不在这里：受击者是玩家的判定帧由帧汇显式带主体转发，连击 m24 10、打坐
// 回复这类只给本人（官服受击方线路上没有攻击方的 m24 10）。
var peerMirrorCustomIDs = map[int32]bool{
	18:  true, // 受击动作
	19:  true, // 锁定技广播
	20:  true, // 出招广播
	205: true, // 命中节拍
	// 337 冲刺 / 轻功段开始的坐标锚（招式冲锋与 大轻功 同形：对象＋坐标＋朝向）。官服对端
	// 线路上有别人的 m337：队伍.pcapng B 线 2910.581 A 的 tjj01 与 CurSkillTarget / m19 同拍、
	// 2916.183 tjj04；资料\战斗 旁观视角里大轻功每段的 m337 紧挨 m20（qinggonglink.go）。
	337: true,
}

// peerStateProps 旁人以 0x10 收的玩家状态位（带对方对象号原样下发）。官服对端线路上以
// 0x10 收到的对方状态位只有这几种（队伍.pcapng 两条线全量清点：InParry / LogicState /
// CurSkillTarget / CurSkillCanNoLimit / State）；Dead / CantAttack 官服走 0x2D（vitalsProps），
// 不在这里——两处都带就是双份。CantBeSkillLocked 两位官服也在 0x2D 里，这里本就是单属性
// 帧，按 0x10 转（载体不同、落点相同）。
var peerStateProps = func() map[uint16]bool {
	props := map[uint16]bool{}
	for _, name := range []string{"LogicState", "InParry", "CurSkillTarget", "CurSkillCanNoLimit", "State",
		"CantBeSkillLocked", "CantBeSkillMustLocked"} {
		props[uint16(clientdata.MustPlayerProperty(name).Index)] = true
	}
	return props
}()

// sendToClient 单客户端下行，并把其中的本人公共战斗帧转给互见对端（mirrorSelfFrame）。
func (s *Server) sendToClient(pl *Player, frame []byte) {
	s.sendToClientRaw(pl, frame)
	s.mirrorSelfFrame(pl, frame)
}

// mirrorSelfFrame 本人镜像：在场景里的真人、帧是白名单内主体为自己的公共帧 →
// 发给看得到 pl 的全部客户端。
func (s *Server) mirrorSelfFrame(pl *Player, frame []byte) {
	if !s.selfMirrorOn(pl) || !mirrorSelfFrame(pl, frame) {
		return
	}
	s.presenceSend(pl, frame)
}

// selfMirrorOn 此刻要不要给这个玩家的对端转帧：真人、在线、在互见关系里（进了
// 场景），且帧真的落线路（离线化身 / 下行暂存期不转——暂存的帧之后还会再经
// sendToClient 发一遍，那时再转）。
func (s *Server) selfMirrorOn(pl *Player) bool {
	if pl == nil || pl.bot != nil || pl.outSink != nil || pl.State != PlOnline || !presenceEnabled() {
		return false
	}
	presenceMu.Lock()
	on := pl.presence.scene != ""
	presenceMu.Unlock()
	return on
}

// mirrorSelfFrame 帧是不是「主体为 pl 自己的公共战斗帧」。
//
//	0x10  [0x10][0][obj u32][own u32][1 u16]{属性号 u16, 值}——单属性帧且属性号在公开状态位里
//	0x1E  [0x1E][个数 u16][2][消息号 u32][8][obj u32][own u32]…——消息号在白名单里且
//	      消息号后第一个值是自己（m20＝施法者、m18＝受击者、m19 / m205＝攻击者）
func mirrorSelfFrame(pl *Player, frame []byte) bool {
	if len(frame) < 14 { // 0x10 单属性字节值帧只有 15 字节：下限按 0x10 的头 + 属性号取
		return false
	}
	id := pl.wireIdent()
	switch frame[0] {
	case 0x10:
		if frame[1] != 0 || binary.LittleEndian.Uint16(frame[10:]) != 1 ||
			binary.LittleEndian.Uint32(frame[2:]) != id.objectID || binary.LittleEndian.Uint32(frame[6:]) != id.ownerID {
			return false
		}
		return peerStateProps[binary.LittleEndian.Uint16(frame[12:])]
	case 0x1E:
		if len(frame) < 17 || binary.LittleEndian.Uint16(frame[1:]) < 2 || frame[3] != 2 || frame[8] != 8 {
			return false
		}
		if !peerMirrorCustomIDs[int32(binary.LittleEndian.Uint32(frame[4:]))] {
			return false
		}
		return binary.LittleEndian.Uint32(frame[9:]) == id.objectID && binary.LittleEndian.Uint32(frame[13:]) == id.ownerID
	}
	return false
}

// vitalsMirror pl 的公共生存值变了就把变了的那几项经 0x2D 发给看得到 pl 的人。
// sink 非空时并进帧汇（打人的那位是它的对端，随这一拍的帧序收到）；nil 直接推
// （每秒 tick 的回复、松架之类）。没有对端时只记基线。机器人不走这里。
func (s *Server) vitalsMirror(pl *Player, sink *frameSink) {
	if pl == nil || pl.bot != nil {
		return
	}
	st := &pl.combat
	st.mu.Lock()
	changed := s.vitalsChangedLocked(pl, st)
	st.mu.Unlock()
	if len(changed) == 0 {
		return
	}
	id := pl.wireIdent()
	frame, err := entergen.ServerAllPropFrame([]entergen.AllPropEntry{{
		ObjectID: id.objectID, OwnerID: id.ownerID, Props: changed,
	}})
	if err != nil {
		s.trace("pvp: %s 生存值镜像编码失败: %v", pl.Name, err)
		return
	}
	if sink != nil {
		sink.peerProps(pl, frame, nil)
		return
	}
	if s.selfMirrorOn(pl) {
		s.presenceSend(pl, frame)
	}
}

// vitalsChangedLocked 与上次镜像不同的公共生存值。调用方持 combatState.mu。
func (s *Server) vitalsChangedLocked(pl *Player, st *combatState) []entergen.IndexedProperty {
	if !st.live.ready {
		return nil
	}
	props := s.vitalsProps(pl, st)
	if st.live.peerSeen == nil {
		st.live.peerSeen = vitalsBaseline(nil, props)
		return nil
	}
	var changed []entergen.IndexedProperty
	for _, p := range props {
		wire := entergen.PropWire(p)
		if st.live.peerSeen[p.Name] != wire {
			changed = append(changed, p)
		}
	}
	st.live.peerSeen = vitalsBaseline(st.live.peerSeen, props)
	return changed
}

// vitalsProps pl 的公共生存值现值（官服受击者 0x2D 的次序：SP、ParryRatio、FP、HPRatio，
// 其后是回复会动的 HitHPRatio / MPRatio，末尾是倒地态与选中目标）。调用方持
// combatState.mu。
func (s *Server) vitalsProps(pl *Player, st *combatState) []entergen.IndexedProperty {
	live := &st.live
	props := []entergen.IndexedProperty{
		entergen.NamedProperty("SP", entergen.Int32Value(int32(live.sp))),
		entergen.NamedProperty("ParryRatio", entergen.Int32Value(hpRatio(live.parry, int(s.parryValueTotal(pl))))),
		entergen.NamedProperty("FP", entergen.Int32Value(int32(live.fp))),
		entergen.NamedProperty("HPRatio", entergen.Int32Value(hpRatio(live.hp, live.maxHP))),
		entergen.NamedProperty("HitHPRatio", entergen.Int32Value(hpRatio(min(live.hitHP, live.maxHP), live.maxHP))),
	}
	if st.mpReady {
		props = append(props, entergen.NamedProperty("MPRatio", entergen.Int32Value(mpRatio(st.mp, playerMaxMP(pl)))))
	}
	return append(props,
		entergen.NamedProperty("CantAttack", entergen.ByteValue(byte(btoi(live.down == logicInjury)))),
		entergen.NamedProperty("Dead", entergen.ByteValue(byte(btoi(live.down == logicDied)))),
		entergen.NamedProperty("LastObject", entergen.ObjectValue(uint32(st.selected), uint32(st.selected>>32))),
	)
}

// vitalsBaseline 把现值记进基线（线型字节）。
func vitalsBaseline(seen map[string]string, props []entergen.IndexedProperty) map[string]string {
	if seen == nil {
		seen = make(map[string]string, len(props))
	}
	for _, p := range props {
		seen[p.Name] = entergen.PropWire(p)
	}
	return seen
}

// vitalsRemember 把此刻的公共生存值记成基线、不发帧（建档刚发过之后调：建档帧
// 已带过血蓝比值，首拍不该原样重推）。
func (s *Server) vitalsRemember(pl *Player) {
	if pl == nil || pl.bot != nil {
		return
	}
	st := &pl.combat
	st.mu.Lock()
	s.vitalsChangedLocked(pl, st)
	st.mu.Unlock()
}

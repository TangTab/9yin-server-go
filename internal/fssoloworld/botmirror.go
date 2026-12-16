// botmirror.go 机器人下行出口（AI玩家设计书 §4.6，红线 R1）。
//
// 机器人「本来会收到」的下行帧（＝官服给一个玩家的自己视角）在 sendToClient
// 落 entry 之前分流到这里：关于它自己的战斗面按白名单转发给看得到它的玩家
// （presenceSend＝互见对端），其余丢弃。白名单的依据是官服群战包 §二
// （旁观者收到的战斗帧族）——这也是真人互见战斗面的第一块砖：
//
//	转发  0x1E 的 m18 受击动作 / m19 / m20 出招广播 / m24 战斗子码族 / m205，
//	      且主体（消息号后第一个值）是机器人自己的对象；
//	      0x1F 位置帧，且是机器人自己的
//	丢弃  其余全部：登录簇、记录表行、视图帧、背包 / 邮件 / 任务提示、
//	      m25 / m26 这类只给本地客户端的 UI 消息，以及机器人作为「旁观者」
//	      收到的别人 / NPC 的战斗帧（那些帧 broadcastNPC 本来就直发给了真人）
//
// 「主体」判在消息号后第一个值（values[1]）：m20＝施法者、m18＝受击者、
// m24＝受击者（子码在其后）、m205 / m19＝攻击者。不能放宽成「前几个值里
// 出现过」——NPC 起手广播 m20［npc, 动作, 目标＝机器人，…］机器人作为目标
// 也会收到，放宽会把这种帧再转一遍，旁观者收到双份。
//
// 属性面不走出口（0x10 线上没有属性名）：botTick 每拍从机器人战斗态现算
// HPRatio / MPRatio / CurSkillID / LogicState / InParry，与上次镜像按线型字节 diff
// （PropWire），变化的经 0x2D（ServerAllPropFrame，与本仓互见外观增量同一条
// 通道）推给互见对端。编码与建档 / 自己帧同源：比值 Int32、LogicState 字节、
// CurSkillID 串。
package fssoloworld

import (
	"encoding/binary"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

// botMirrorCustomIDs 出口转发的自定义消息号（群战包 §二旁观者帧族）。
var botMirrorCustomIDs = map[int32]bool{
	18:  true, // 受击动作
	19:  true, // 锁定技广播
	20:  true, // 出招广播
	24:  true, // 战斗子码族（17 受击 / 40 受击特效 / 56 / 78 / 79 / 71…）
	205: true, // 命中节拍
}

// botMirrorFrame 机器人出口（sendToClient 的机器人分支）。白名单内、关于
// 机器人自己的战斗面转发给看得到它的玩家，其余丢弃。
func (s *Server) botMirrorFrame(bot *Player, frame []byte) {
	if botMirrorForwards(bot, frame) {
		s.presenceSend(bot, frame)
	}
}

// botMirrorForwards 机器人出口转不转这一帧（botMirrorFrame 的判定）。帧汇下发时也按它对账
// （combatcore.go flush）：受众已经直收过的公共帧，出口会转的只发给其余对端。
func botMirrorForwards(bot *Player, frame []byte) bool {
	if len(frame) == 0 {
		return false
	}
	switch frame[0] {
	case 0x1E:
		message, err := entergen.ParseCustomMessage(frame)
		return err == nil && len(message.Values) >= 2 && message.Values[0].Type == 2 &&
			botMirrorCustomIDs[message.Values[0].Int32] && botMirrorIsSubject(bot, message.Values[1])
	case 0x1F:
		// 位置帧只转机器人自己的（[0x1F][obj u32][own u32]…，frames.go）。
		id := bot.wireIdent()
		return len(frame) >= 9 &&
			binary.LittleEndian.Uint32(frame[1:]) == id.objectID &&
			binary.LittleEndian.Uint32(frame[5:]) == id.ownerID
	}
	return false
}

// botMirrorIsSubject 值是不是机器人自己的对象（object 型 8B）。
func botMirrorIsSubject(bot *Player, value entergen.CustomInboundValue) bool {
	if value.Type != 8 {
		return false
	}
	id := bot.wireIdent()
	return binary.LittleEndian.Uint32(value.Raw[:]) == id.objectID &&
		binary.LittleEndian.Uint32(value.Raw[4:]) == id.ownerID
}

// botMirrorProps 属性镜像：从机器人战斗态现算战斗面属性，与上次镜像 diff，
// 变化的经 0x2D 推给看得到它的玩家。send=false 只记基线不发（登场后调一次：
// 建档帧已带过血蓝比值与 LogicState，首拍不该原样重推）。
func (s *Server) botMirrorProps(bot *Player, send bool) {
	b := bot.bot
	if b == nil {
		return
	}
	st := &bot.combat
	st.mu.Lock()
	bot.parryMu.Lock()
	parrying := bot.parrying
	bot.parryMu.Unlock()
	var props []entergen.IndexedProperty
	if st.live.ready {
		logic, skill := st.live.logic, st.curSkill
		props = append(props,
			entergen.NamedProperty("HPRatio", entergen.Int32Value(hpRatio(st.live.hp, st.live.maxHP))),
			entergen.NamedProperty("LogicState", entergen.ByteValue(byte(logic))),
			entergen.NamedProperty("CurSkillID", entergen.StringValue(skill)),
			// 举架（bot.go 架招分支）：官服对端以带对方对象号的 0x10 收这一位（peermirror.go），
			// 这里按 0x2D 转——载体不同、落点相同。
			entergen.NamedProperty("InParry", entergen.Int32Value(int32(btoi(parrying)))),
			// 倒地态（pvp.go）：重伤 State=hurt_spitout / CantAttack=1，休克 Dead=1。
			entergen.NamedProperty("Dead", entergen.ByteValue(byte(btoi(st.live.down == logicDied)))),
			entergen.NamedProperty("CantAttack", entergen.ByteValue(byte(btoi(st.live.down == logicInjury)))),
			entergen.NamedProperty("State", entergen.StringValue(botStateText(&st.live))),
		)
		if st.mpReady {
			props = append(props, entergen.NamedProperty("MPRatio",
				entergen.Int32Value(mpRatio(st.mp, playerMaxMP(bot)))))
		}
	}
	st.mu.Unlock()
	if len(props) == 0 {
		return
	}
	var changed []entergen.IndexedProperty
	for _, p := range props {
		wire := entergen.PropWire(p)
		if b.mirror[p.Name] != wire {
			b.mirror[p.Name] = wire
			changed = append(changed, p)
		}
	}
	if !send || len(changed) == 0 {
		return
	}
	id := bot.wireIdent()
	frame, err := entergen.ServerAllPropFrame([]entergen.AllPropEntry{{
		ObjectID: id.objectID, OwnerID: id.ownerID, Props: changed,
	}})
	if err != nil {
		s.trace("bot: %s 属性镜像编码失败: %v", bot.Name, err)
		return
	}
	s.presenceSend(bot, frame)
}

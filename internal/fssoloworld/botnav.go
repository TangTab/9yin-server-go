// botnav.go 机器人导航（AI玩家设计书 §4.5）：服务端自走——每 botReportStep
// 沿直线推进一步，把新位置当成 m15 行走上报从消息通道进来（受理链原样生效：
// 位置收编、视口对账、2s 节流存档被红线 R3 挡住、presenceWalk 转发给看得到
// 它的人）。到站 / 放弃后补一条 m15 站定上报（presenceStop）。
//
// 一期不避障、Y 不随地形（取登场时的地面高度）：卡住＝位置没被收编（切图
// 在途 / 任务影像 / 越界），连续两拍离目的地没近就放弃当前目的地。出招期间
// 锁位（locked）：不推进——真人客户端出招中不能移动，命中结算按出招时的位置。
package fssoloworld

import (
	"encoding/binary"
	"math"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

// botNav 导航会话态（bot.bot 内，事件循环上读写）。
type botNav struct {
	dest     [2]float64 // 目的地（x,z）；hasDest=false 站定
	hasDest  bool
	stopDist float64 // 到达判定半径（跟随 3m / 战斗 1.8m / 缺省 0.6m）
	stopDue  bool    // 到达 / 放弃 / 收步后待发一次站定上报
	lastRep  time.Time
	lastProg float64 // 上一拍离目的地的距离（卡住判定）
	stuck    int
}

// botNavTick 导航一拍：推进＋上报（now＝combatNow，测试可拨）。locked＝
// 出招中：只补发待发的站定上报，不推进。身上有封行走的受控（control.go playerRooted）
// 同样不推进。
func (s *Server) botNavTick(bot *Player, b *botState, now time.Time, locked bool) {
	if !b.nav.hasDest {
		if b.nav.stopDue {
			b.nav.stopDue = false
			pos := bot.roleState.Position
			s.dispatchCustom(bot, botMoveMessage(4, pos[0], pos[1], pos[2], pos[3], pos[0], pos[2], 0))
		}
		return
	}
	// 出招中、受控中（定身 / 击晕 / 击倒……封着行走，上报不会被收编——control.go
	// playerRooted）都不推进。
	if locked || s.playerRooted(bot) || now.Sub(b.nav.lastRep) < botReportStep {
		return
	}
	b.nav.lastRep = now
	pos := bot.roleState.Position
	dx, dz := b.nav.dest[0]-pos[0], b.nav.dest[1]-pos[2]
	dist := math.Hypot(dx, dz)
	stop := b.nav.stopDist
	if stop <= 0 {
		stop = botArriveDist
	}
	// 到站判定留容差：最后一步恰好走到离目的地 stop 处，位置经 m15 以 float32
	// 上报、被收编时舍入，落点约有一半的概率比 stop 远 1e-6～1e-4——不留容差就
	// 判不到站，原地再走两拍（0.8s）才靠卡住规则收步。
	if dist <= stop+botArriveSlack {
		b.nav.hasDest, b.nav.stopDue, b.nav.stuck = false, true, 0
		return
	}
	// 卡住判定：位置推进了却连续两拍没离目的地更近（上报没被收编）。
	if dist >= b.nav.lastProg-botArriveDist/2 {
		b.nav.stuck++
	} else {
		b.nav.stuck = 0
	}
	b.nav.lastProg = dist
	if b.nav.stuck >= 2 {
		b.nav.hasDest, b.nav.stopDue, b.nav.stuck = false, true, 0
		return
	}
	step := math.Min(dist-stop, botWalkSpeed*botReportStep.Seconds())
	nx, nz := pos[0]+dx/dist*step, pos[2]+dz/dist*step
	heading := math.Atan2(dx, dz)
	if heading < 0 {
		heading += 2 * math.Pi
	}
	s.dispatchCustom(bot, botMoveMessage(7, nx, pos[1], nz, heading, b.nav.dest[0], b.nav.dest[1], botWalkSpeed))
}

// botWalkTo 设定目的地（同目的地重复设定为幂等：目的地挪动不足半米不重置，
// 卡住判定不归零）。
func botWalkTo(b *botState, x, z, stopDist float64) {
	if b.nav.hasDest && math.Hypot(b.nav.dest[0]-x, b.nav.dest[1]-z) < 0.5 {
		return
	}
	b.nav.dest = [2]float64{x, z}
	b.nav.hasDest = true
	b.nav.stopDist = stopDist
	b.nav.stopDue = false
	b.nav.lastProg = math.MaxFloat64
	b.nav.stuck = 0
}

// botStand 收步：清目的地，站定上报由下一拍导航补发。
func botStand(b *botState) {
	if b.nav.hasDest {
		b.nav.hasDest = false
		b.nav.stopDue = true
	}
}

// botTeleport 超远落位：把机器人直接放到 anchor 身旁，经消息通道发一条站定
// 上报（m15 state=4）——受理链照常收编、对账视口，看得到它的人收一条落位处的
// 停止记录（与冲锋到位的落位申报同一条链）。跟随不上骑乘的队长时用。
func (s *Server) botTeleport(bot *Player, b *botState, anchor [4]float64) {
	side := anchor[3] + math.Pi/2 // 落在队长身侧 botTeleportSide 米
	pos := [4]float64{
		anchor[0] - math.Sin(side)*botTeleportSide,
		anchor[1],
		anchor[2] - math.Cos(side)*botTeleportSide,
		anchor[3],
	}
	b.nav = botNav{}
	s.dispatchCustom(bot, botMoveMessage(4, pos[0], pos[1], pos[2], pos[3], pos[0], pos[2], 0))
}

// botMoveMessage m15 移动上传（值表布局＝position.go handleMovementUpload 的
// 长式）：[15, intent, state, x, y, z, destX, destZ, speed, orient, clock]。
// state 7＝行走（idx8 速度 6 < 100 → 不判成轻功布局，idx9 朝向被采用）；4＝停。
func botMoveMessage(state int32, x, y, z, orient, destX, destZ, speed float64) entergen.CustomInbound {
	f32 := func(v float64) entergen.CustomInboundValue {
		return entergen.CustomInboundValue{Type: 4, Float32: float32(v)}
	}
	return entergen.CustomInbound{Opcode: 0x0A, Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: clientCustomMovementUpload},
		{Type: 2, Int32: -0x60000000}, // intent＝0xA0000000（位移包同款；负数补码写法避免常量溢出）
		{Type: 2, Int32: state},
		f32(x), f32(y), f32(z), f32(destX), f32(destZ), f32(speed), f32(orient),
		{Type: 3, Int64: time.Now().UnixMilli()},
	}}
}

// botMotionPacket 67B 位移包（0x0A 短式，state=4 站定）——虚拟客户端的首条
// 活动消息：触发 NPC 物化与互见建档（线形与 presence_test.motionPacketOf 同源）。
func botMotionPacket(x, y, z, orient float32) []byte {
	frame := make([]byte, 67)
	frame[0] = 0x0A
	binary.LittleEndian.PutUint16(frame[0x15:], 8)
	at := 0x17
	for _, v := range [][2]uint32{
		{2, 15}, {2, 0xA0000000}, {2, 4},
		{4, math.Float32bits(x)}, {4, math.Float32bits(y)},
		{4, math.Float32bits(z)}, {4, math.Float32bits(orient)},
	} {
		frame[at] = byte(v[0])
		binary.LittleEndian.PutUint32(frame[at+1:], v[1])
		at += 5
	}
	frame[at] = 3
	binary.LittleEndian.PutUint64(frame[at+1:], 10303774)
	return frame
}

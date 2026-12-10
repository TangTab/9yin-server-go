package fssoloworld

// presence.go 玩家互见（最小互见；用户 2026-12-04 晚裁决。官服形态见 docs/official/
// 群战包解码定版与受控机制勘误.md §九，帧层 entergen/bystander.go）：
//
//   - 进场（sceneNPCEnter 之后，presenceEnter）：同场景的别的玩家建档到我这儿，我建档到同场景
//     的别的玩家。全场景可见（不做视口半径；在线人数少，按场景目录名 npcScene 归组）。
//   - 离场（切图 0x0C 发出后 / 下线，presenceLeave）：看得到我的客户端收 [0x0E][obj][own]——
//     切图要在 ident 换新之前发（旧 ident 即将作废）。
//   - 位移（§9.7，客户端位移上报的逐条转发）：行走上报（msg15 state 7 长式）转一条行走记录
//     （presenceWalk）；停步 / 原地转向（state 4，即 67B 位移包）转一条停止记录（presenceStop）；
//     服务端自己挪位（闪击 / 冲锋落位申报、同场景传送）也发停止记录。记录就是 0x21 的 44 字节
//     条目（官服多走 0x2C 压缩，同一种）。**不给玩家发 State=walk / run**：官服对玩家的 State
//     只有 stand / 受击 / 交互，行走动画由记录本身带。腾空各态（起跳 8 / 空中 6）官服另发带
//     跳跃 / 滑翔标志位的物理记录（要服务端自己的地面高度与跳数），本仓不转。
//   - 外观（pushEquipAppearance / 上下马之后，presenceAppearance）：与上次广播的快照逐属性
//     diff，变化的经 0x2D 推给看得到我的人；撤掉 / 服装声明不渲染的部位显式清掉（官服切全身
//     身份装时 Hat=''、下马 Mount=''；服装声明不渲染的帽 / 裤 / 鞋回空串，与本人那一侧的
//     单值帧同一个值）。
//
// 不含：战斗动作 / 受击 / 血量、聊天、点击与选中别人。NINEYIN_PLAYER_PRESENCE=off 整体关停。
// 簿记一律持 presenceMu；读 roleState 建帧（enterContext）与发帧都在锁外、事件循环上做。

import (
	"encoding/binary"
	"math"
	"os"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

// 官服给旁观者的玩家位移记录（群战包 §9.7，本机玩家的上报与回显逐条对拍定版）。
const (
	// presenceWalkFlags 步行 / 奔跑记录的标志位；rotate 取 ±π，号按「当前朝向到目的地方向的
	// 最短转向」定（群战包 90.615～92.210 六段逐条验算）。
	presenceWalkFlags = 0x0f01
	// presenceRideFlags 骑乘行走的标志位：官服骑乘族 0x3104 / 0x3004 / 0x3304 / 0x3404 里最多的一
	// 个，rotate 取 0（次低字节的含义未定，真机待验）。
	presenceRideFlags = 0x3104
	// presenceStopFlags 停止记录的标志位：目的地＝当前位置、朝向＝上报朝向、速度 0。官服另有
	// 带状态位的停止记录（0xa0000000 / 0xa0000900；腾空停止 0x2a03），状态位含义未定，本仓只发
	// 基础位。
	presenceStopFlags = 0
)

// presenceMu 互见簿记的锁（所有玩家的 presenceState）。
var presenceMu sync.Mutex

// presenceState 玩家互见簿记（presenceMu 保护）。scene 空＝不在场景里，对谁都不可见。
type presenceState struct {
	scene   string
	peers   map[uint64]*Player // 同场景互见的别的玩家（对称：我的客户端上有他的对象，他的客户端上有我的对象）
	look    map[string]string  // 上次广播给旁观者的外观快照（属性名 → 编码字节）
	walking bool               // 上一条转出去的是不是行走记录（之后第一次停步要发停止记录）
	face    float64            // 旁观者眼里我的朝向：停止上报的朝向，或上一条行走记录的方向
	lastPos [4]float64         // 上一条停止记录的位置与朝向
	air     [2]float32         // 位移记录的 Motion2 / Motion3：最近一次起跳上报（state 8）带的（跳跃速度, 重力）；没报过是 0 / 0
}

func presenceEnabled() bool { return os.Getenv("NINEYIN_PLAYER_PRESENCE") != "off" }

// presenceKey 玩家在簿记里的键（Conn1 / Conn2，连接生命周期内唯一）。
func presenceKey(pl *Player) uint64 {
	return uint64(pl.Conn1)<<32 | uint64(pl.Conn2)
}

// presenceDetachLocked 把玩家从互见关系里摘掉（调用方持 presenceMu）：对端表里删我，我的表
// 清空。返回此前互见的玩家（调用方在锁外给它们发 0x0E）。
func presenceDetachLocked(pl *Player) []*Player {
	var peers []*Player
	for _, other := range pl.presence.peers {
		peers = append(peers, other)
		delete(other.presence.peers, presenceKey(pl))
	}
	pl.presence = presenceState{}
	return peers
}

// bystanderFrame 玩家此刻给旁观者的建档帧（0x28 Type=2）。
func (s *Server) bystanderFrame(pl *Player) ([]byte, error) {
	return entergen.BystanderFrame(s.enterContext(pl, false))
}

// presenceEnter 进场：同场景的别的玩家建档到我这儿，我建档到他们那儿；我的外观快照从此刻
// 建档给别人的值起算（之后 diff 才不重发）。幂等：重复进场先摘掉旧关系再重建（两边都重发
// 建档，不拆对象——ident 没变，建档即覆盖）。
func (s *Server) presenceEnter(pl *Player) {
	// 江湖伙伴在同场景：它的对象建到我这里（companion.go；不吃互见开关）。
	s.companionEnter(pl)
	if !presenceEnabled() {
		return
	}
	pl.npcMu.Lock()
	scene := pl.npcScene
	pl.npcMu.Unlock()
	if scene == "" {
		return
	}
	presenceMu.Lock()
	presenceDetachLocked(pl)
	pl.presence = presenceState{
		scene:   scene,
		peers:   map[uint64]*Player{},
		face:    pl.roleState.Position[3],
		lastPos: pl.roleState.Position,
	}
	var others []*Player
	for _, other := range s.players.Snapshot() {
		if other == pl || other.State != PlOnline || other.presence.scene != scene {
			continue
		}
		others = append(others, other)
		pl.presence.peers[presenceKey(other)] = other
		other.presence.peers[presenceKey(pl)] = pl
	}
	presenceMu.Unlock()
	// 我的建档只建一次（逐个发）；别人的建档各建各的。
	var mine []byte
	if len(others) > 0 {
		var err error
		if mine, err = s.bystanderFrame(pl); err != nil {
			s.trace("presence: client=%d 建档编码失败: %v", pl.Conn1, err)
		}
	}
	for _, other := range others {
		if frame, err := s.bystanderFrame(other); err == nil {
			s.sendToClient(pl, frame)
		} else {
			s.trace("presence: client=%d 给 client=%d 建档失败: %v", other.Conn1, pl.Conn1, err)
		}
		if mine != nil {
			s.sendToClient(other, mine)
		}
	}
	if len(others) > 0 {
		s.trace("presence enter: client=%d scene=%s 互见 %d 人", pl.Conn1, scene, len(others))
	}
	s.presenceRemember(pl)
	// 同场景离线化身的建档帧发给我（单向互见的另一半；offlineavatar.go）。
	s.offlineShadowsEnter(pl)
}

// presenceLeave 离场：看得到我的客户端拆除我的对象（调用方保证此刻 ident 还是要拆的那个
// ——切图在 0x0C 发出后、新 ident 分配之前调）。不在场景里 / 没人看＝零帧。
func (s *Server) presenceLeave(pl *Player) {
	// 先摘观看关系（不看 presence 开关：伙伴的投影不走玩家互见那套）。
	s.companionLeave(pl)
	if !presenceEnabled() {
		return
	}
	id := pl.wireIdent()
	presenceMu.Lock()
	peers := presenceDetachLocked(pl)
	presenceMu.Unlock()
	if len(peers) == 0 {
		return
	}
	frame := entergen.SceneRemoveObjectFrame(id.objectID, id.ownerID)
	sent := 0
	for _, other := range peers {
		if other.State == PlOnline {
			s.sendToClient(other, frame)
			sent++
		}
	}
	s.trace("presence leave: client=%d obj=%08X 拆除给 %d 人", pl.Conn1, id.objectID, sent)
}

// presenceTurn 从 face 转到 heading 的最短转向角（−π..π）。
func presenceTurn(face, heading float64) float64 {
	delta := heading - face
	for delta > math.Pi {
		delta -= 2 * math.Pi
	}
	for delta < -math.Pi {
		delta += 2 * math.Pi
	}
	return delta
}

// presenceWalk 行走上报（C2S 15 state 7 长式）之后：给看得到我的人转一条行走记录——
// 目的地＝上报的目的地（Y 取上报的当前 Y）、朝向＝当前位置到目的地的方向（atan2，折到
// [0, 2π)）、速度＝上报速度、rotate＝±π（号取最短转向的方向：以上一次转出去的朝向起算）、
// 标志 0x0f01；骑乘时标志 0x3104、rotate 0。Motion2 / 3 取 air。官服逐条转发不节流；没人看时
// 只记朝向。
func (s *Server) presenceWalk(pl *Player, x, y, z, destX, destZ, speed float64) {
	if !presenceEnabled() {
		return
	}
	presenceMu.Lock()
	if pl.presence.scene == "" {
		presenceMu.Unlock()
		return
	}
	face := pl.presence.face
	dx, dz := destX-x, destZ-z
	heading := face // 没有方向（目的地就是当前位置）：朝向不变
	if dx != 0 || dz != 0 {
		if heading = math.Atan2(dx, dz); heading < 0 {
			heading += 2 * math.Pi
		}
	}
	pl.presence.face = heading
	pl.presence.walking = true
	watching, air := len(pl.presence.peers) > 0, pl.presence.air
	presenceMu.Unlock()
	if !watching {
		return
	}

	flags, rotate := uint32(presenceWalkFlags), float32(math.Pi)
	if pl.ride.mounted {
		flags, rotate = presenceRideFlags, 0
	} else if presenceTurn(face, heading) < 0 {
		rotate = float32(-math.Pi)
	}
	id := pl.wireIdent()
	s.presenceSend(pl, entergen.ServerAllDestFrame([]entergen.AllDestEntry{{
		ObjectID: id.objectID, OwnerID: id.ownerID,
		DestX: float32(destX), DestY: float32(y), DestZ: float32(destZ), DestOrient: float32(heading),
		Speed: float32(speed), Rotate: rotate, Motion2: air[0], Motion3: air[1], MoveFlags: flags,
	}}))
}

// presenceStop 停步 / 原地转向上报（state 4）、服务端落位申报与同场景传送之后：给看得到我的人发
// 一条停止记录（目的地＝当前位置、朝向＝上报朝向、速度 0、标志 0）。上一条已是停止记录、位置
// 朝向都没变＝零帧。
func (s *Server) presenceStop(pl *Player, pos [4]float64) {
	if !presenceEnabled() {
		return
	}
	presenceMu.Lock()
	if pl.presence.scene == "" {
		presenceMu.Unlock()
		return
	}
	changed := pl.presence.walking || pos != pl.presence.lastPos
	pl.presence.walking = false
	pl.presence.lastPos = pos
	pl.presence.face = pos[3]
	air := pl.presence.air
	presenceMu.Unlock()
	if !changed {
		return
	}
	id := pl.wireIdent()
	s.presenceSend(pl, entergen.ServerAllDestFrame([]entergen.AllDestEntry{{
		ObjectID: id.objectID, OwnerID: id.ownerID,
		DestX: float32(pos[0]), DestY: float32(pos[1]), DestZ: float32(pos[2]), DestOrient: float32(pos[3]),
		Motion2: air[0], Motion3: air[1], MoveFlags: presenceStopFlags,
	}}))
}

// presenceAirParams 起跳上报（C2S 15 state 8）带的（跳跃速度, 重力）：不转位置，只记下来——之后
// 每条位移记录的 Motion2 / Motion3 都带着，直到下一次起跳上报改掉（官服同：首跳前的记录是
// 0 / 0；本机玩家 1,836 条记录按这条规则命中 96%，对不上的集中在轻功连段的服务端物理记录上）。
func (s *Server) presenceAirParams(pl *Player, jump, gravity float64) {
	presenceMu.Lock()
	pl.presence.air = [2]float32{float32(jump), float32(gravity)}
	presenceMu.Unlock()
}

// motionPacketState 67B 位移包里的 state（TVarList 第三个值 [15, intent, state, x, y, z, 朝向,
// clock]；群战包里 67B 包恒为 state 4）。形态不符＝0。
func motionPacketState(msg []byte) int32 {
	if msg[0x21] != 2 {
		return 0
	}
	return int32(binary.LittleEndian.Uint32(msg[0x22:]))
}

// relayPlayerStop 客户端落位申报（67B 位移包、闪击 / 冲锋到位）收编之后：位置确实被采纳才
// 转给旁观者——越界 / 切图在途 / 任务影像在播时 absorbPlayerPosition 丢弃，没采纳的不转。
func (s *Server) relayPlayerStop(pl *Player, pos [4]float64) {
	if pl.haveRoleState && pl.roleState.Position == pos {
		s.presenceStop(pl, pos)
	}
}

// presenceSend 发给看得到 pl 的全部客户端（锁外发）。帧是关于 pl 的：真人对端直发、
// 不再过它的本人镜像（镜像只转「主体是自己」的帧；同对象的测试夹具里不过镜像就会
// 两个人互相转个不停）；机器人对端照走出口（主体不是它，出口丢弃——红线 R1）。
func (s *Server) presenceSend(pl *Player, frame []byte) {
	if len(frame) == 0 {
		return
	}
	presenceMu.Lock()
	peers := make([]*Player, 0, len(pl.presence.peers))
	for _, other := range pl.presence.peers {
		peers = append(peers, other)
	}
	presenceMu.Unlock()
	for _, other := range peers {
		if other.State != PlOnline {
			continue
		}
		if other.bot != nil {
			s.sendToClient(other, frame)
			continue
		}
		s.sendToClientRaw(other, frame)
	}
}

// presenceLook 玩家此刻的外观属性（会经 0x2D 推给旁观者的那一部分）。
func (s *Server) presenceLook(pl *Player) []entergen.IndexedProperty {
	return entergen.BystanderLook(s.enterContext(pl, false))
}

// presenceRemember 把此刻的外观记成快照（不 diff 不发帧）：建档刚发过之后调。
func (s *Server) presenceRemember(pl *Player) {
	snapshot := map[string]string{}
	for _, p := range s.presenceLook(pl) {
		snapshot[p.Name] = entergen.PropWire(p)
	}
	presenceMu.Lock()
	pl.presence.look = snapshot
	presenceMu.Unlock()
	// 公共生存值（血 / 怒 / 战意…）的镜像基线同样从建档帧之后起算（peermirror.go）。
	s.vitalsRemember(pl)
}

// presenceAppearance 外观可能变了（穿脱 / 切档 / 装饰卡 / 上下马之后调）：与上次广播的
// 快照逐属性 diff，变化的经 0x2D 推给看得到我的人。不在场景里＝不记不收；没人看＝只更新快照。
func (s *Server) presenceAppearance(pl *Player) {
	if !presenceEnabled() {
		return
	}
	presenceMu.Lock()
	scene, prev := pl.presence.scene, pl.presence.look
	presenceMu.Unlock()
	if scene == "" {
		return
	}
	props := s.presenceLook(pl)
	now := make(map[string]entergen.IndexedProperty, len(props))
	for _, p := range props {
		now[p.Name] = p
	}
	var changes []entergen.IndexedProperty
	for _, name := range entergen.BystanderLookNames() {
		current, has := now[name]
		if has {
			if entergen.PropWire(current) == prev[name] {
				continue
			}
			changes = append(changes, current)
		} else if _, sent := prev[name]; sent {
			if clear, ok := entergen.BystanderClear(name); ok {
				changes = append(changes, clear) // 撤掉 / 服装盖住不渲染：显式清掉（帽 / 裤 / 鞋空串）
			}
		}
	}
	if len(changes) == 0 {
		return
	}
	snapshot := make(map[string]string, len(props))
	for name, p := range now {
		snapshot[name] = entergen.PropWire(p)
	}
	presenceMu.Lock()
	pl.presence.look = snapshot
	presenceMu.Unlock()
	id := pl.wireIdent()
	frame, err := entergen.ServerAllPropFrame([]entergen.AllPropEntry{{
		ObjectID: id.objectID, OwnerID: id.ownerID, Props: changes,
	}})
	if err != nil {
		s.trace("presence: client=%d 外观增量编码失败: %v", pl.Conn1, err)
		return
	}
	s.presenceSend(pl, frame)
	s.trace("presence look: client=%d %d 项外观增量", pl.Conn1, len(changes))
}

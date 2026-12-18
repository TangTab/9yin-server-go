package fssoloworld

// presence.go 玩家互见（最小互见；用户 2026-12-04 晚裁决。官服形态见 docs/official/
// 群战包解码定版与受控机制勘误.md §九，帧层 entergen/bystander.go）：
//
//   - 进场（sceneNPCEnter 之后，presenceEnter）：视口内的同场景别的玩家建档到我这儿，我建档到
//     视口内的他们那儿。视口半径 NINEYIN_PLAYER_VIEW_RADIUS 缺省 50 米（官服群战包量的：别的玩家
//     建档距离 p50 37 / p99 49 米、拆除 p50 53 / p90 62 米；工具 tmp/twoacct/aoi），0＝全场景可见
//     （2026-12-04 的原口径；2026-12-17 两号真机「远距离后还在渲染」改的）。之后谁动谁对账
//     （presenceRange）：走进半径的互建，远出拆除半径（1.2 倍）的互拆。
//   - 离场（切图 0x0C 发出后 / 下线，presenceLeave）：看得到我的客户端收 [0x0E][obj][own]——
//     切图要在 ident 换新之前发（旧 ident 即将作废）。
//   - 位移（§9.7，客户端位移上报的逐条转发）：行走上报（msg15 state 7 地面布局）转一条行走记录
//     （presenceWalk）；停步 / 原地转向（state 4，即 67B 位移包）转一条停止记录（presenceStop）；
//     腾空各态（起跳 8 / 腾空 6 / 轻功布局的 7）转本人回显的那一条物理记录（presenceAir；2026-12-18
//     补——此前不转，旁观者眼里放轻功的人站着不动、落地后才挪过去）。服务端自己挪位（gm tp /
//     同场景传送 / 闪击与冲锋落位申报，presenceRelocate）先给看得到我的人发 0x1F 位置帧再发停止
//     记录；客户端的停步上报离上一条上报的当前位置太远（presenceJumpDistance）也先补 0x1F——
//     停止记录挪不动旁观者那头的副本（同日两号真机：GM 传送之后对方眼里的人一直停在建档处，
//     直到出招的 m337 坐标锚才拉到位）。记录就是 0x21 的 44 字节条目（官服多走 0x2C 压缩，同
//     一种）。**不给玩家发 State=walk / run**：官服对玩家的 State 只有 stand / 受击 / 交互，行走
//     动画由记录本身带。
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

	// presenceLeaveFactor 拆除半径＝视口半径的这么多倍（官服拆除距离 p50 53 / p90 62 米，对建档
	// p99 49 米）：进来 50 米、出去 60 米，在视口边上走动的人不来回闪。
	presenceLeaveFactor = 1.2

	// presenceJumpDistance 客户端的停步上报离上一条上报的当前位置超过这么远（米，水平）＝不是走
	// 过来的，先给旁观者补 0x1F。两号真机抓包里正常走停的最大 8.1 米（女 139 次停步 p99 7.0、
	// 男 236 次 p90 4.1；工具 tmp/twoacct/stopgap），传送是几百米。比对「上一条记录的目的地」
	// 不行：点地走的停步 routinely 离目的地 6～12 米（同上 p50 5.9 / p90 11.7）。
	presenceJumpDistance = 15.0
)

// presenceMu 互见簿记的锁（所有玩家的 presenceState）。
var presenceMu sync.Mutex

// presenceState 玩家互见簿记（presenceMu 保护）。scene 空＝不在场景里，对谁都不可见。
type presenceState struct {
	scene   string
	peers   map[uint64]*Player // 同场景互见的别的玩家（对称：我的客户端上有他的对象，他的客户端上有我的对象）
	look    map[string]string  // 上次广播给旁观者的外观快照（属性名 → 编码字节）
	moving  bool               // 上一条转出去的是不是行进记录（行走 / 腾空）：之后第一次停步要发停止记录
	face    float64            // 旁观者眼里我的朝向：停止上报的朝向，或上一条记录的方向
	lastPos [4]float64         // 上一条停止记录的位置与朝向
	at      [2]float64         // 最近一次上报的当前位置（x / z）：视口与跳变判定用（飞行记录的目的地在几十米外，不能用）
	ground  float64            // 最近一次地面态上报（停步 / 地面走）的 Y：腾空记录的目的地 Y 取它
	air     [2]float32         // 位移记录的 Motion2 / Motion3：最近一次起跳上报（state 8）带的（跳跃速度, 重力）；没报过是 0 / 0
}

func presenceEnabled() bool { return os.Getenv("NINEYIN_PLAYER_PRESENCE") != "off" }

// presenceViewRadius 玩家视口半径（米；NINEYIN_PLAYER_VIEW_RADIUS，<=0＝全场景可见）。
func presenceViewRadius() float64 { return envFloat("NINEYIN_PLAYER_VIEW_RADIUS", 50) }

// presenceDistance 两个人的水平距离（各取最近一次上报的当前位置）。
func presenceDistance(a, b [2]float64) float64 {
	return math.Hypot(a[0]-b[0], a[1]-b[1])
}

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

// presenceLinkLocked 两人互见（调用方持 presenceMu）：对端表里互加。
func presenceLinkLocked(a, b *Player) {
	a.presence.peers[presenceKey(b)] = b
	b.presence.peers[presenceKey(a)] = a
}

// bystanderFrame 玩家此刻给旁观者的建档帧（0x28 Type=2）。
func (s *Server) bystanderFrame(pl *Player) ([]byte, error) {
	return entergen.BystanderFrame(s.enterContext(pl, false))
}

// presenceEnter 进场：视口内同场景的别的玩家建档到我这儿，我建档到他们那儿；我的外观快照从此刻
// 建档给别人的值起算（之后 diff 才不重发）。幂等：重复进场时此前互见、这次还在视口内的照旧互见
// （两边重发建档，不拆对象——ident 没变，建档即覆盖）；此前互见、这次出了视口的两边互拆（不拆的话
// 对方屏幕上会留下拆不掉的对象）。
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
	pos := pl.roleState.Position
	presenceMu.Lock()
	old := pl.presence.peers
	pl.presence = presenceState{
		scene:   scene,
		peers:   map[uint64]*Player{},
		face:    pos[3],
		lastPos: pos,
		at:      [2]float64{pos[0], pos[2]},
		ground:  pos[1],
	}
	radius := presenceViewRadius()
	var others, gone []*Player
	for _, other := range s.players.Snapshot() {
		if other == pl {
			continue
		}
		inView := other.State == PlOnline && other.presence.scene == scene &&
			(radius <= 0 || presenceDistance(pl.presence.at, other.presence.at) <= radius)
		if _, was := old[presenceKey(other)]; was && !inView {
			delete(other.presence.peers, presenceKey(pl))
			gone = append(gone, other)
			continue
		}
		if !inView {
			continue // 视口外：走近了再互建（presenceRange）
		}
		presenceLinkLocked(pl, other)
		others = append(others, other)
	}
	presenceMu.Unlock()
	for _, other := range gone {
		s.presenceUnlink(pl, other)
	}
	s.presenceBuild(pl, others)
	if len(others) > 0 {
		s.trace("presence enter: client=%d scene=%s 互见 %d 人", pl.Conn1, scene, len(others))
	}
	s.presenceRemember(pl)
	// 同场景离线化身的建档帧发给我（单向互见的另一半；offlineavatar.go）。
	s.offlineShadowsEnter(pl)
}

// presenceBuild pl 刚与 others 互见（进场 / 走进视口）：别人的建档各建各的发给 pl，pl 的建档
// 建一次逐个发给他们；每一份建档之后，看的人补收一帧对方的公共生存值现值（vitalsCatchup）。
func (s *Server) presenceBuild(pl *Player, others []*Player) {
	if len(others) == 0 {
		return
	}
	var mine []byte
	var err error
	if mine, err = s.bystanderFrame(pl); err != nil {
		s.trace("presence: client=%d 建档编码失败: %v", pl.Conn1, err)
	}
	for _, other := range others {
		if frame, err := s.bystanderFrame(other); err == nil {
			s.sendToClient(pl, frame)
			s.vitalsCatchup(pl, other)
		} else {
			s.trace("presence: client=%d 给 client=%d 建档失败: %v", other.Conn1, pl.Conn1, err)
		}
		if mine != nil {
			s.sendToClient(other, mine)
			s.vitalsCatchup(other, pl)
		}
	}
}

// vitalsCatchup 刚能看到 pl 的观看者补一帧 pl 的公共生存值现值（0x2D，只发给这个观看者；不动
// pl 的镜像基线）：建档帧只带血蓝 / 招架比值，怒气 / 战意 / 倒地位 / 选中目标靠增量（peermirror.go）
// ——视口是走进走出动态建的，不补的话要等下一次变化才有。战斗态没起来的（刚进场、没挨过打）
// 零帧；观看者是机器人零帧（它没有客户端）；pl 是机器人也零帧（它的属性面走 botmirror.go 自己
// 那套基线，登场只记不推）。
func (s *Server) vitalsCatchup(viewer, pl *Player) {
	if viewer == nil || viewer.bot != nil || pl == nil || pl.bot != nil || viewer.State != PlOnline {
		return
	}
	st := &pl.combat
	st.mu.Lock()
	if !st.live.ready {
		st.mu.Unlock()
		return
	}
	props := s.vitalsProps(pl, st)
	st.mu.Unlock()
	id := pl.wireIdent()
	frame, err := entergen.ServerAllPropFrame([]entergen.AllPropEntry{{
		ObjectID: id.objectID, OwnerID: id.ownerID, Props: props,
	}})
	if err != nil {
		s.trace("presence: client=%d 生存值现值编码失败: %v", pl.Conn1, err)
		return
	}
	s.sendToClient(viewer, frame)
}

// presenceRange 视口对账（每条位移上报之后调；只对动的人判——距离是对称的，谁动谁判）：离某个
// 同场景的人近到视口半径内＝两边互建（他进我的视野，我也进他的）；已互见的人远出拆除半径＝
// 两边互拆。视口关（半径 0）＝不做。
func (s *Server) presenceRange(pl *Player) {
	radius := presenceViewRadius()
	if radius <= 0 {
		return
	}
	presenceMu.Lock()
	if pl.presence.scene == "" {
		presenceMu.Unlock()
		return
	}
	scene, at := pl.presence.scene, pl.presence.at
	var enter, leave []*Player
	for _, other := range s.players.Snapshot() {
		if other == pl || other.State != PlOnline || other.presence.scene != scene {
			continue
		}
		d := presenceDistance(at, other.presence.at)
		if _, linked := pl.presence.peers[presenceKey(other)]; linked {
			if d > radius*presenceLeaveFactor {
				leave = append(leave, other)
			}
			continue
		}
		if d <= radius {
			enter = append(enter, other)
			presenceLinkLocked(pl, other)
		}
	}
	presenceMu.Unlock()
	for _, other := range leave {
		s.presenceUnlink(pl, other)
		s.trace("presence out of view: client=%d 与 client=%d 互拆", pl.Conn1, other.Conn1)
	}
	if len(enter) == 0 {
		return
	}
	s.presenceBuild(pl, enter)
	s.trace("presence in view: client=%d 新增互见 %d 人", pl.Conn1, len(enter))
}

// presenceUnlink 互见的两人拆开（出视口）：对端表里互删，两边各收对方的 0x0E。外观 / 生存值的
// 镜像基线不动——再进视口时重新建档，建档就是现值。
func (s *Server) presenceUnlink(a, b *Player) {
	presenceMu.Lock()
	delete(a.presence.peers, presenceKey(b))
	delete(b.presence.peers, presenceKey(a))
	presenceMu.Unlock()
	if id := b.wireIdent(); a.State == PlOnline {
		s.sendToClient(a, entergen.SceneRemoveObjectFrame(id.objectID, id.ownerID))
	}
	if id := a.wireIdent(); b.State == PlOnline {
		s.sendToClient(b, entergen.SceneRemoveObjectFrame(id.objectID, id.ownerID))
	}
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
// 只记簿记，之后对账视口（走进别人视野的那一条上报就是这次建档的时机）。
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
	pl.presence.moving = true
	pl.presence.at = [2]float64{x, z}
	pl.presence.ground = y
	watching, air := len(pl.presence.peers) > 0, pl.presence.air
	presenceMu.Unlock()
	if watching {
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
	s.presenceRange(pl)
}

// presenceStop 停步 / 原地转向上报（state 4）之后：给看得到我的人发一条停止记录（目的地＝当前
// 位置、朝向＝上报朝向、速度 0、标志 0）。上一条已是停止记录、位置朝向都没变＝零帧。落位处离
// 上一条上报的当前位置太远（presenceJumpDistance）＝不是走过来的，停止记录之前先发 0x1F 位置帧。
func (s *Server) presenceStop(pl *Player, pos [4]float64) {
	s.presenceStopRecord(pl, pos, false)
}

// presenceRelocate 服务端把 pl 挪到了 pos（gm tp / 同场景传送 / 闪击与冲锋落位申报）：看得到
// 我的人先收 0x1F 位置帧把副本放到落位处（官服对别人的对象也这么发：队伍.pcapng 乙线 11 条
// 0x1F 都是甲的对象；群战包 §9.7），再收停止记录。不管挪了多远都发 0x1F——这是服务端权威
// 位置。离场 / 切图不走这里（presenceLeave 拆对象）。
func (s *Server) presenceRelocate(pl *Player, pos [4]float64) {
	s.presenceStopRecord(pl, pos, true)
}

func (s *Server) presenceStopRecord(pl *Player, pos [4]float64, relocate bool) {
	if !presenceEnabled() {
		return
	}
	presenceMu.Lock()
	if pl.presence.scene == "" {
		presenceMu.Unlock()
		return
	}
	jump := relocate || presenceDistance([2]float64{pos[0], pos[2]}, pl.presence.at) > presenceJumpDistance
	changed := pl.presence.moving || pos != pl.presence.lastPos
	pl.presence.moving = false
	pl.presence.lastPos = pos
	pl.presence.face = pos[3]
	pl.presence.at = [2]float64{pos[0], pos[2]}
	pl.presence.ground = pos[1]
	air := pl.presence.air
	presenceMu.Unlock()
	if !changed && !jump {
		return
	}
	id := pl.wireIdent()
	if jump {
		s.presenceSend(pl, entergen.LocationFrame(id.objectID, id.ownerID,
			float32(pos[0]), float32(pos[1]), float32(pos[2]), float32(pos[3])))
	}
	if changed {
		s.presenceSend(pl, entergen.ServerAllDestFrame([]entergen.AllDestEntry{{
			ObjectID: id.objectID, OwnerID: id.ownerID,
			DestX: float32(pos[0]), DestY: float32(pos[1]), DestZ: float32(pos[2]), DestOrient: float32(pos[3]),
			Motion2: air[0], Motion3: air[1], MoveFlags: presenceStopFlags,
		}}))
	}
	s.presenceRange(pl)
}

// presenceAir 腾空上报（起跳 8 / 腾空 6 / 轻功布局的 7）之后：本人回显的那一条记录原样转给看得到
// 我的人——官服旁观者收的就是带跳跃 / 滑翔标志位的物理记录（标志位＝客户端的移动 id 原样：
// 原地起跳 0x1902、跑跳 0x1702、二段跳 0x1a02、滑翔 0x2903……群战包 §9.7），不是位置转发。
// 只有目的地 Y 不同：非飞行的腾空记录取最近一次地面态上报的 Y（官服取服务端记的地面高度，
// 上报的空中 y 不用；本服没有地形高度，拿停步 / 地面走的 Y 顶），轻功飞行取上报的三维目的地。
// 之后第一次停步照发停止记录。格挡期间 / 冲锋在途的上报本人没回显的，这里也不转（同一条闸）。
func (s *Server) presenceAir(pl *Player, entry entergen.AllDestEntry, pos [4]float64, flight bool) {
	if !presenceEnabled() {
		return
	}
	presenceMu.Lock()
	if pl.presence.scene == "" {
		presenceMu.Unlock()
		return
	}
	if !flight {
		entry.DestY = float32(pl.presence.ground)
	}
	pl.presence.moving = true
	pl.presence.face = float64(entry.DestOrient)
	pl.presence.at = [2]float64{pos[0], pos[2]}
	watching := len(pl.presence.peers) > 0
	presenceMu.Unlock()
	if watching {
		id := pl.wireIdent()
		entry.ObjectID, entry.OwnerID = id.objectID, id.ownerID
		s.presenceSend(pl, entergen.ServerAllDestFrame([]entergen.AllDestEntry{entry}))
	}
	s.presenceRange(pl)
}

// presenceAirParams 起跳上报（C2S 15 state 8）带的（跳跃速度, 重力）：之后每条位移记录的
// Motion2 / Motion3 都带着，直到下一次起跳上报改掉（官服同：首跳前的记录是 0 / 0；本机玩家
// 1,836 条记录按这条规则命中 96%，对不上的集中在轻功连段的服务端物理记录上）。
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

// relayPlayerStop 客户端停步申报（67B 位移包）收编之后：位置确实被采纳才转给旁观者——越界 /
// 切图在途 / 任务影像在播时 absorbPlayerPosition 丢弃，没采纳的不转。
func (s *Server) relayPlayerStop(pl *Player, pos [4]float64) {
	if pl.haveRoleState && pl.roleState.Position == pos {
		s.presenceStop(pl, pos)
	}
}

// relayPlayerRelocate 闪击 / 冲锋落位申报收编之后：位置确实被采纳才转（同上），走
// presenceRelocate（服务端权威位置：先 0x1F 再停止记录）。
func (s *Server) relayPlayerRelocate(pl *Player, pos [4]float64) {
	if pl.haveRoleState && pl.roleState.Position == pos {
		s.presenceRelocate(pl, pos)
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

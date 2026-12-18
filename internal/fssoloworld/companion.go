package fssoloworld

// companion.go 江湖伙伴（参考服 internal/bot＋cmd/protocol-probe/bot_shared.go 的口径；
// 进度 §141）：进程级的单例文档实体——不登录、没有角色记录、不是 AI 玩家，只有一份档案
// （companiondata：名字 / 外观 / 回程点 / 装备 / 战斗数值）。
//
// 客户端那边它是「玩家外形的场景对象」：同场景在线玩家的客户端上有它的对象，自己不收任何
// 帧。建档发本仓的旁观者建档 0x28 Type=2、移动发 0x21 位移记录——与真人 / 离线化身同一个
// 构造器（官服形）；参考服是 0x0D＋0x20/0x1F 的自方言，本仓不用。
//
//	回程点    档案里的场景与站位（参考服：成都 911.41, 31.19, 535.38）；没人带队时一直在那儿
//	进场      玩家进场（presenceEnter 头，不吃互见开关）收到它的建档；离场从观看表摘掉
//	          （切图的 0x0C 清对象）；同场景传送不拆对象、一条停止记录落到新位
//	跟随      独占一份：队长带着队换图时自动开始（companionFollowCaptain），或 gm companion
//	          follow；同图 445 进队不自动开始（参考服口径）；311 踢它离队就停
//	          目标点＝伙伴—队长连线上离队长 1.5；离队长 ≤1.6 停、≥2.5 走；≥5 起跑、≤3 改走；
//	          >30 原地等、≤20 接着跟；高差 >1 公共图里停跟随、私密本里直接传送到队长身后 2
//	          （私密本里 >30 也传送）。公共图的「高差过大」要持续 2 秒才算（本仓加的宽限：
//	          队长轻功腾空时位移上报连腾空的 Y 一起收，参考服一拍就停）；队长切图在途
//	          （位置已是新场景的落点、场景还没换）原地等它换完
//	下线      走 playerLeave 的都算：队自散（team.go）、伙伴回回程点；没在队里带着走的
//	          （GM follow）认名册不认 State——下线的队长等于离场，停跟随
//	位置推进  每 250ms 一步（跑 4.5 / 走 1.8，参考服同值）；在队里时每秒一拍队伍状态；
//	          没事做心跳就停
//
// 队伍面（445 入队 / 311 踢出 / 队伍状态）在 companionteam.go。没接的见进度文档：陪打
// （参考服的固定 10 招辅助技、只在私密本里）、clone003 剧情接应、切磋 / 被攻击。

import (
	"math"
	"os"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/companiondata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
)

// 参数（参考服 internal/bot 的取值；标「推断」的是本仓自定）。
var (
	companionWalkSpeed  = rule.Float("Companion", "WalkSpeed", "Value", 1.8, "步行 m/s")
	companionRunSpeed   = rule.Float("Companion", "RunSpeed", "Value", 4.5, "奔跑 m/s")
	companionStopDist   = rule.Float("Companion", "StopDist", "Value", 1.5, "目标点离队长多远")
	companionHaltDist   = rule.Float("Companion", "HaltDist", "Value", 1.6, "离队长不超过它：停")
	companionGoDist     = rule.Float("Companion", "GoDist", "Value", 2.5, "超过它：走")
	companionRunDist    = rule.Float("Companion", "RunDist", "Value", 5.0, "超过它起跑")
	companionWalkDist   = rule.Float("Companion", "WalkDist", "Value", 3.0, "不超过它改走（与起跑阈值留滞回）")
	companionLostDist   = rule.Float("Companion", "LostDist", "Value", 30.0, "超过它原地等")
	companionFoundDist  = rule.Float("Companion", "FoundDist", "Value", 20.0, "不超过它接着跟")
	companionMaxRise    = rule.Float("Companion", "MaxRise", "Value", 1.0, "队长与伙伴的高差上限：公共图里停跟随，私密本里传送")
	companionRiseGrace  = rule.Duration("Companion", "RiseGrace", "MS", 2*time.Second, "公共图里高差超限要持续多久才停跟随（本仓加的）")
	companionRetarget   = rule.Float("Companion", "Retarget", "Value", 1.0, "目的地挪了超过它才改目的地（推断：免得队长每步都重发）")
	companionDropBehind = rule.Float("Companion", "DropBehind", "Value", 2.0, "传送 / 换图落在队长身后几米")
	companionStep       = rule.Duration("Companion", "Step", "MS", 250*time.Millisecond, "位置推进节拍")
	companionSlowStep   = rule.Duration("Companion", "SlowStep", "MS", time.Second, "队伍状态节拍")
)

// companionStatus 伙伴在干什么。
type companionStatus uint8

const (
	companionIdle      companionStatus = iota // 在回程点站着（没人带）
	companionFollowing                        // 跟着队长
	companionWaiting                          // 离队长太远，原地等
	companionPaused                           // 跟随被打断（队长下线 / 高差过大）：要重新带
)

func (st companionStatus) String() string {
	switch st {
	case companionFollowing:
		return "following"
	case companionWaiting:
		return "waiting"
	case companionPaused:
		return "paused"
	}
	return "idle"
}

// companionEntity 伙伴实体（Server.companion；全在事件循环上读写，不落库）。
type companionEntity struct {
	profile    companiondata.Profile
	state      rolestate.RoleState // 外观档（建档帧的数据源）
	home       string              // 回程点的场景目录键；空＝伙伴缺席（档案场景解析不出）
	homePos    [4]float64
	scene      string // 现在所在场景目录键
	ident      wireIdent
	identScene string // 现有对象号属于哪个场景
	pos        [4]float64
	hp, mp     int32
	status     companionStatus
	leader     *Player    // 跟随的队长（独占；paused 时留着）
	team       *Player    // 在谁的队里（独占；companionteam.go）
	riseAt     time.Time  // 高差超限从哪一拍开始（公共图停跟随的宽限计时；零值＝没超）
	dest       [4]float64 // 这一程的目的地
	speed      float64
	moving     bool
	walking    bool               // 上一条发出去的是行走记录
	turn       float32            // 上一条行走记录的转向号（中途进场的观看者补发时用）
	watchers   map[uint64]*Player // 客户端上有它的对象的在线玩家
	pulseOn    bool
	nextSlow   time.Time // 最早下一次每秒拍（队伍状态）
	sent       map[string]string
}

// companionOf 取伙伴实体。第一次取时按档案落在回程点；档案的场景解析不出＝nil（缺席）。
func (s *Server) companionOf() *companionEntity {
	if s.companion == nil {
		s.companionInit(s.companionProfile())
	}
	if c := s.companion; c != nil && c.home != "" {
		return c
	}
	return nil
}

// companionProfile 用哪份档案：NINEYIN_COMPANION 指的 bots.json ＞ 内建（参考服那一条）。
// 文件读不出来退回内建并留痕。
func (s *Server) companionProfile() companiondata.Profile {
	if path := os.Getenv("NINEYIN_COMPANION"); path != "" {
		if p, err := companiondata.LoadFile(path); err == nil {
			return p
		} else {
			s.trace("companion: 读 %s 失败，退回内建档案: %v", path, err)
		}
	}
	return companiondata.Builtin()
}

// companionInit 按档案建实体：落在回程点，满血蓝。
func (s *Server) companionInit(p companiondata.Profile) {
	c := &companionEntity{profile: p, watchers: map[uint64]*Player{}, sent: map[string]string{}}
	if err := p.Validate(); err != nil {
		s.trace("companion: 档案不可用，伙伴缺席: %v", err)
	} else {
		c.home = companionSceneDir(s, p.Scene.Config, p.Scene.Resource)
		if c.home == "" {
			s.trace("companion: 回程点场景解析不出（%s / %s），伙伴缺席", p.Scene.Config, p.Scene.Resource)
		}
	}
	if c.home != "" {
		c.state = *selectSeed(p.Appearance)
		c.state.PKMode = 2 // 可被选为目标（参考服 0x0D 里恒带；和平模式下客户端的目标门会在结算前丢掉它）
		if len(p.Equipment) > 0 {
			c.state.Equips = companionEquips(p.Equipment)
		}
		c.homePos = [4]float64{p.Position.X, p.Position.Y, p.Position.Z, p.Position.Orient}
		c.scene, c.pos = c.home, c.homePos
		c.hp, c.mp = int32(p.Combat.MaxHP), int32(p.Combat.MaxMP)
	}
	s.companion = c
}

// companionSceneDir 回程点场景目录键（测试缝：让它解析成别的场景 / 空＝缺席）。
var companionSceneDir = func(s *Server, scenePath, resource string) string {
	return s.resolveSceneDir(scenePath, resource)
}

// companionEquips 档案里的装备 → 外观档的穿着（槽位 / ItemType / EquipType 照档案）。
func companionEquips(items []companiondata.Equipped) []rolestate.EquipItem {
	equips := make([]rolestate.EquipItem, 0, len(items))
	for i, worn := range items {
		equips = append(equips, rolestate.EquipItem{
			Slot: worn.Slot, ConfigID: worn.Item.ConfigID, ItemType: worn.Item.ItemType,
			EquipType: worn.Item.EquipType, Seq: int64(i + 1), UID: "companion-001-" + worn.Item.ConfigID,
		})
	}
	return equips
}

// inScene 伙伴在不在某个场景里。
func (c *companionEntity) inScene(scene string) bool {
	return c != nil && c.scene != "" && c.scene == scene
}

// playerScene 玩家此刻的场景目录键。
func playerScene(pl *Player) string {
	pl.npcMu.Lock()
	defer pl.npcMu.Unlock()
	return pl.npcScene
}

// ---- 投影 ----

// companionSend 一帧发给全部观看者（锁外、事件循环上）；已标记下线的（机器人下场）顺手
// 摘掉——真人下线不回退 State，靠 companionLeave 摘。
func (s *Server) companionSend(c *companionEntity, frame []byte) {
	for key, w := range c.watchers {
		if w.State != PlOnline {
			delete(c.watchers, key)
			continue
		}
		s.sendToClientRaw(w, frame) // 主体是伙伴不是 w：不过本人镜像
	}
}

// companionGather 收集同场景的在线真人当观看者（机器人 / 化身不收帧）。
func (s *Server) companionGather(c *companionEntity) {
	c.watchers = map[uint64]*Player{}
	for _, pl := range s.players.Snapshot() {
		if pl.State != PlOnline || pl.bot != nil || playerScene(pl) != c.scene {
			continue
		}
		c.watchers[presenceKey(pl)] = pl
	}
}

// companionBuildFrame 建档帧（0x28 Type=2）：外观取档案档、位置取伙伴现值。
func (s *Server) companionBuildFrame(c *companionEntity) ([]byte, error) {
	state := c.state
	state.Position = c.pos
	return entergen.BystanderFrame(entergen.Context{
		Identity: entergen.Identity{ObjectID: c.ident.objectID, OwnerID: c.ident.ownerID},
		State:    state, RoleName: c.profile.Name,
	})
}

// companionShow 在现在的场景露面：对象号按场景取（同场景复用），同场景的在线玩家
// 都收进来，建档发给全体观看者。取不到对象号（场景序号用满 24 位，实际到不了）＝这次
// 不露面：场景清空、退场，等下一次换场景 / 回回程点再取号。
func (s *Server) companionShow(c *companionEntity) {
	if c.scene == "" {
		return
	}
	if c.identScene != c.scene {
		catalog := s.sceneNPCCatalog(c.scene)
		npcCatalogMu.Lock()
		objectID, ownerID, ok := catalog.ident.Alloc(1)
		npcCatalogMu.Unlock()
		if !ok {
			s.trace("companion: 场景 %s 取不到对象号，伙伴退场", c.scene)
			c.scene, c.watchers = "", nil
			return
		}
		c.ident, c.identScene = wireIdent{objectID: objectID, ownerID: ownerID}, c.scene
	}
	s.companionGather(c)
	frame, err := s.companionBuildFrame(c)
	if err != nil {
		s.trace("companion: 建档帧编码失败: %v", err)
		return
	}
	s.companionSend(c, frame)
}

// companionHide 让观看者拆掉它的对象（换场景前）。
func (s *Server) companionHide(c *companionEntity) {
	if c.identScene == "" {
		return
	}
	s.companionSend(c, entergen.SceneRemoveObjectFrame(c.ident.objectID, c.ident.ownerID))
	c.watchers = nil
}

// companionTransfer 搬到某个场景的某个位置。同场景＝不拆对象，一条停止记录落到新位
// （与真人同场景传送同形）；换场景＝旧场景拆对象，新场景重新取号建档。
func (s *Server) companionTransfer(c *companionEntity, scene string, pos [4]float64) {
	c.moving, c.walking = false, false
	if c.inScene(scene) && c.identScene == scene {
		c.pos = pos
		s.companionSend(c, s.companionStopFrame(c))
		return
	}
	s.companionHide(c)
	c.watchers = map[uint64]*Player{}
	c.scene, c.pos = scene, pos
	c.identScene = "" // 对象号按场景分，新场景重取
	s.companionShow(c)
}

// companionEnter 玩家进场（presenceEnter 头）：伙伴在同场景就建档给它。这个场景里
// 还没露过面时走 companionShow（取对象号、把同场景的在线玩家都收进来）；走着的时候
// 补一条这一程的行走记录。
func (s *Server) companionEnter(pl *Player) {
	c := s.companionOf()
	if c == nil || pl.bot != nil || pl.State != PlOnline || !c.inScene(playerScene(pl)) {
		return
	}
	c.watchers[presenceKey(pl)] = pl
	if c.identScene != c.scene {
		s.companionShow(c)
		return
	}
	if frame, err := s.companionBuildFrame(c); err == nil {
		s.sendToClientRaw(pl, frame)
	} else {
		s.trace("companion: 建档帧编码失败: %v", err)
	}
	if c.moving {
		s.sendToClientRaw(pl, s.companionWalkFrame(c))
	}
}

// companionLeave 玩家离场：从观看表摘掉（对象由切图的 0x0C / 下线清掉）。
func (s *Server) companionLeave(pl *Player) {
	if s.companion != nil {
		delete(s.companion.watchers, presenceKey(pl))
	}
}

// ---- 移动 ----

// companionGo 走向目的地：给观看者一条行走记录（0x21；目的地、速度、转向与真人行走
// 记录同形）。
func (s *Server) companionGo(c *companionEntity, dest [4]float64, speed float64) {
	c.dest, c.speed, c.moving = dest, speed, true
	dx, dz := dest[0]-c.pos[0], dest[2]-c.pos[2]
	heading := c.pos[3]
	if dx != 0 || dz != 0 {
		if heading = math.Atan2(dx, dz); heading < 0 {
			heading += 2 * math.Pi
		}
	}
	rotate := float32(math.Pi)
	if presenceTurn(c.pos[3], heading) < 0 {
		rotate = float32(-math.Pi)
	}
	c.pos[3] = heading
	c.turn = rotate
	s.companionSend(c, s.companionWalkFrame(c))
	c.walking = true
}

// companionWalkFrame 这一程的行走记录（0x21）：中途进场的观看者补一条，它才知道伙伴在走。
func (s *Server) companionWalkFrame(c *companionEntity) []byte {
	return entergen.ServerAllDestFrame([]entergen.AllDestEntry{{
		ObjectID: c.ident.objectID, OwnerID: c.ident.ownerID,
		DestX: float32(c.dest[0]), DestY: float32(c.dest[1]), DestZ: float32(c.dest[2]), DestOrient: float32(c.pos[3]),
		Speed: float32(c.speed), Rotate: c.turn, MoveFlags: presenceWalkFlags,
	}})
}

// companionStopFrame 停步记录（0x21）：目的地＝当前位置、速度 0、标志 0。
func (s *Server) companionStopFrame(c *companionEntity) []byte {
	return entergen.ServerAllDestFrame([]entergen.AllDestEntry{{
		ObjectID: c.ident.objectID, OwnerID: c.ident.ownerID,
		DestX: float32(c.pos[0]), DestY: float32(c.pos[1]), DestZ: float32(c.pos[2]), DestOrient: float32(c.pos[3]),
		MoveFlags: presenceStopFlags,
	}})
}

// companionHalt 停步记录（目的地＝当前位置、速度 0）。已经停着就不发。
func (s *Server) companionHalt(c *companionEntity) {
	c.moving = false
	if !c.walking {
		return
	}
	c.walking = false
	s.companionSend(c, s.companionStopFrame(c))
}

// ---- 跟随 ----

// companionLeaderHere 队长还在线、和伙伴在同一个场景。在线看名册不看 State：下线 / 被同号
// 重登顶掉的 Player 对象 State 不回退，光看它会一直当队长还在（跟着一个已下线的人走）。
func (s *Server) companionLeaderHere(c *companionEntity) bool {
	leader := c.leader
	return leader != nil && leader.State == PlOnline &&
		s.players.FindByConnect(leader.Conn1, leader.Conn2) == leader && c.inScene(playerScene(leader))
}

// companionBehind 队长身后 behind 米的落点。
func companionBehind(pl *Player, behind float64) [4]float64 {
	q := pl.roleState.Position
	return [4]float64{q[0] - math.Sin(q[3])*behind, q[1], q[2] - math.Cos(q[3])*behind, q[3]}
}

// companionFollowStep 跟随的一拍：先按速度推位置，再按离队长的距离决定走 / 跑 / 停 / 等。
func (s *Server) companionFollowStep(c *companionEntity) {
	if c.moving {
		dx, dy, dz := c.dest[0]-c.pos[0], c.dest[1]-c.pos[1], c.dest[2]-c.pos[2]
		d := math.Hypot(dx, dz)
		step := c.speed * companionStep.Seconds()
		if d <= step {
			c.pos = c.dest
			s.companionHalt(c)
		} else {
			k := step / d
			c.pos[0], c.pos[1], c.pos[2] = c.pos[0]+dx*k, c.pos[1]+dy*k, c.pos[2]+dz*k
		}
	}
	if c.status == companionIdle {
		return
	}
	if !s.companionLeaderHere(c) {
		// 队长下线 / 切图走了又没人带队换图：停下，等重新带。
		s.companionHalt(c)
		c.status = companionPaused
		return
	}
	if s.sceneSwitchInFlight(c.leader) {
		// 队长切图在途：它的位置已经是新场景的落点、场景还没换——原地等它换完（带队的
		// 话 teamReentryPush 会把伙伴搬过去；照新坐标在旧图里走 / 传送就错了）。
		s.companionHalt(c)
		return
	}
	q := c.leader.roleState.Position
	d := dist2D(c.pos[0], c.pos[2], q[0], q[2])
	rise := math.Abs(q[1] - c.pos[1])
	if rise <= companionMaxRise {
		c.riseAt = time.Time{}
	}
	private := c.leader.cloneInst != nil
	if private && (d > companionLostDist || rise > companionMaxRise) {
		// 私密本里掉远了 / 够不着：直接落到队长身后。
		s.companionTransfer(c, c.scene, companionBehind(c.leader, companionDropBehind))
		return
	}
	if d > companionLostDist {
		c.status = companionWaiting
		s.companionHalt(c)
		return
	}
	if c.status == companionWaiting {
		if d > companionFoundDist {
			return
		}
		c.status = companionFollowing
	}
	if d <= companionHaltDist {
		s.companionHalt(c)
		return
	}
	if d < companionGoDist && !c.moving {
		return // 滞回带里：走着的走完，站着的站着
	}
	if rise > companionMaxRise {
		// 公共图里高差过大：多半是队长在轻功腾空（位移上报连腾空的 Y 一起收）。先站着等；
		// 持续超过宽限才算真够不着——停跟随（参考服 Paused；要重新带）。
		if c.riseAt.IsZero() {
			c.riseAt = combatNow()
		}
		s.companionHalt(c)
		if combatNow().Sub(c.riseAt) >= companionRiseGrace {
			c.status = companionPaused
			s.trace("companion: 与队长高差 %.1f 持续过大，停跟随", rise)
		}
		return
	}
	tx, tz := q[0], q[2]
	if d > companionStopDist {
		tx = q[0] - (q[0]-c.pos[0])/d*companionStopDist
		tz = q[2] - (q[2]-c.pos[2])/d*companionStopDist
	}
	dest := [4]float64{tx, q[1], tz, c.pos[3]}
	speed := c.speed
	switch {
	case d >= companionRunDist:
		speed = companionRunSpeed
	case d <= companionWalkDist:
		speed = companionWalkSpeed
	case !c.moving:
		speed = companionWalkSpeed
	}
	if c.moving && dist2D(dest[0], dest[2], c.dest[0], c.dest[2]) < companionRetarget {
		return // 目的地没怎么挪：这一程走完再说
	}
	s.companionGo(c, dest, speed)
}

// companionFollow 让伙伴跟着 pl 走（独占：换队长直接顶掉）。
func (s *Server) companionFollow(pl *Player) bool {
	c := s.companionOf()
	if c == nil || !c.inScene(playerScene(pl)) {
		return false
	}
	c.leader, c.status = pl, companionFollowing
	s.companionKick(c)
	return true
}

// companionStopFollow 停跟随（伙伴留在原地）。
func (s *Server) companionStopFollow(c *companionEntity) {
	c.leader, c.status, c.riseAt = nil, companionIdle, time.Time{}
	s.companionHalt(c)
}

// companionSendHome 回回程点（退队 / 解散 / 带队的人下线 / gm companion home）。还在
// 队里就先离队（companionDetach：队保留，参考服 RemoveCompanion 同义）——只清 c.team
// 会留下队标，那支队从此请不进伙伴，它的 311 还会把伙伴从别人的队里摘走。
func (s *Server) companionSendHome(c *companionEntity) {
	if pl := c.team; pl != nil {
		s.companionDetach(pl)
	}
	s.companionStopFollow(c)
	if c.scene != c.home || c.pos != c.homePos {
		s.companionTransfer(c, c.home, c.homePos)
	}
}

// ---- 心跳 ----

// companionPulse 伙伴的一拍（挂在战斗时钟上）：跟着 / 走着时每 250ms 推位置；在队里时
// 每秒推一次队伍状态。没事做心跳就停，下一次带它 / 进队再起。
func (s *Server) companionPulse() {
	c := s.companion
	if c == nil {
		return
	}
	c.pulseOn = false
	s.companionFollowStep(c)
	now := combatNow()
	if c.team != nil && !now.Before(c.nextSlow) {
		c.nextSlow = now.Add(companionSlowStep)
		s.companionTeamTick(c)
	}
	if c.moving || c.status == companionFollowing || c.status == companionWaiting || c.team != nil {
		c.pulseOn = true
		s.after(companionStep, s.companionPulse)
	}
}

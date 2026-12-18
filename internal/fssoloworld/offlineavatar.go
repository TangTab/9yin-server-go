// offlineavatar.go 离线化身（设计书 §6.2–§6.4；裁决 A2＝只做本进程内下线的
// 玩家、A3＝延时 5 分钟 NINEYIN_OFFLINE_DELAY）。
//
// 化身是一个**没有连接的玩家对象**：State=PlShadow、Conn1 取合成 clientID
// 段（与离线邮件共号池）、不进 WorldPlayers（修炼 / 历练 tick 与在线快照都
// 碰不到它）。互见单向：同场景在线玩家的客户端上有它的对象（建档帧＋位移
// 记录＋动作帧），它自己不收任何帧——sendToClient 对 PlShadow 直接丢。
//
// 全部簿记在事件循环上读写（playerLeave / timerCheck / store 回执都在 reactor
// 单协程），不加锁；watchers 表持 presenceMu 同款语义（只在事件循环改）。
package fssoloworld

import (
	"math"
	"os"
	"strconv"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/offlinedata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
)

// offlineShadowState 化身会话态（内存，不落库——重启即失效，A2）。
type offlineShadowState struct {
	watchers  map[uint64]*Player // 看得到化身的在线玩家（presenceKey 键）
	stations  []offlinedata.Station
	idx       int // 当前站位游标
	nextAt    time.Time
	walking   bool
	lastSave  time.Time
	lastLive  time.Time // 上次历练转化拍
	buildSent bool      // 建档帧已广播（换活后重建）
}

// offlineAct 合成 clientID 的激活上下文（查档回执认领）。
type offlineAct struct {
	name string
}

// offlineDelayed 延时激活队列项。
type offlineDelayed struct {
	name string
	at   time.Time
}

// offlineBook 离线簿（Server.offline；零值可用，map 懒建——只在事件循环碰）。
type offlineBook struct {
	shadows map[string]*Player
	pending map[uint32]*offlineAct
	queue   []offlineDelayed
}

// offlineMax 全服化身上限（缺省 200；NINEYIN_OFFLINE_MAX）。
func offlineMax() int {
	if v, err := strconv.Atoi(os.Getenv("NINEYIN_OFFLINE_MAX")); err == nil && v > 0 {
		return v
	}
	return 200
}

// offlineSaveInterval 化身周期存档间隔。
var offlineSaveInterval = rule.Duration("Offline", "SaveInterval", "MS", 5*time.Minute, "离线化身的存档间隔")

// offlinePointStep 打工奖励点步进（表里「每 5 分钟」）。
var offlinePointStep = rule.Duration("Offline", "PointStep", "MS", 5*time.Minute, "离线历练点数的结算步长")

// offlineLiveStep 历练转化步进：与在线同用一个键（Faculty 的 LivepointStepSeconds）。
var offlineLiveStep = time.Duration(livepointStepSeconds) * time.Second

// ---- 下线登记（playerLeave 尾调用；事件循环） ----

// offlineSchedule 下线登记延时激活：可离线（开关 / 有档 / 非副本 / 场景有
// 可开打工）才入队。取消退出（没走到 playerLeave）什么都不留。
func (s *Server) offlineSchedule(p *Player) {
	if !offlineEnabled() || !p.haveRoleState || p.cloneInst != nil {
		return
	}
	if p.bot != nil {
		return // AI 玩家不下线登记（botlogin.go 红线 R5）：它没有真档可接管
	}
	catalog := s.offlineCatalogOf()
	sceneID, ok := s.offlineSceneIDOf(p)
	if catalog == nil || !ok || len(catalog.ReadyJobsForScene(sceneID)) == 0 {
		return
	}
	if p.roleState.Offline == nil {
		p.roleState.Offline = &rolestate.OfflineState{}
	}
	p.roleState.Offline.DownUnix = time.Now().Unix()
	s.offline.queue = append(s.offline.queue, offlineDelayed{name: p.Name, at: time.Now().Add(offlineDelay())})
	s.trace("offline: %s 下线，%v 后激活", p.Name, offlineDelay())
}

// ---- tick（timerCheck 每秒；事件循环） ----

// offlineTick 延时队列驱动＋化身打工循环。
func (s *Server) offlineTick(now time.Time) {
	if !offlineEnabled() {
		return
	}
	if len(s.offline.queue) > 0 {
		kept := s.offline.queue[:0]
		for _, item := range s.offline.queue {
			if now.After(item.at) {
				s.offlineActivate(item.name)
				continue
			}
			kept = append(kept, item)
		}
		s.offline.queue = kept
	}
	for _, shadow := range s.shadowSnapshot() {
		s.shadowTick(shadow, now)
	}
}

// shadowSnapshot 化身列表拷贝（遍历中可能换活重建，不遍历原 map）。
func (s *Server) shadowSnapshot() []*Player {
	out := make([]*Player, 0, len(s.offline.shadows))
	for _, shadow := range s.offline.shadows {
		out = append(out, shadow)
	}
	return out
}

// offlineActivate 延时到点：合成 clientID 按名查档（离线邮件同一条链，
// store 0x02 account 空串＝按名匹配，回执带 ACC1 真实账户）。
func (s *Server) offlineActivate(name string) {
	if _, exists := s.offline.shadows[name]; exists {
		return
	}
	if p := s.players.FindByName(name); p != nil {
		return // 已重连：不需要化身
	}
	if len(s.offline.shadows) >= offlineMax() {
		s.offlineEvict()
	}
	if s.offline.pending == nil {
		s.offline.pending = map[uint32]*offlineAct{}
	}
	if s.offline.shadows == nil {
		s.offline.shadows = map[string]*Player{}
	}
	id := offlineSynthClientBase + offlineMailCounter.Add(1)
	s.offline.pending[id] = &offlineAct{name: name}
	payload := buildLoadRoleStore(id, 0, uint32(s.cfg.ServerID), "", name)
	if !s.inner.SendToStore(0, 0, 0x02, payload) {
		delete(s.offline.pending, id)
		s.trace("offline: %s 查档发送失败", name)
	}
}

// offlineEvict 上限淘汰：最久没被打赏的（FeeCoolUntil / StartUnix 最小）先下场。
func (s *Server) offlineEvict() {
	var victim *Player
	for _, shadow := range s.offline.shadows {
		if victim == nil {
			victim = shadow
			continue
		}
		a, b := offlineInteractAt(victim), offlineInteractAt(shadow)
		if b.Before(a) {
			victim = shadow
		}
	}
	if victim != nil {
		s.trace("offline: 化身上限淘汰 %s", victim.Name)
		s.offlineTrusteeFinalize(&victim.roleState)
		s.offlineSaveShadow(victim) // 淘汰也先存档：距上次周期存档的积累不丢
		s.offlineRetire(victim)
	}
}

func offlineInteractAt(shadow *Player) time.Time {
	if off := shadow.roleState.Offline; off != nil {
		if off.FeeCoolUntil > 0 {
			return time.Unix(off.FeeCoolUntil, 0)
		}
		return time.Unix(off.StartUnix, 0)
	}
	return time.Now()
}

// offlineSpawn 查档回执（storeLoadEnter 合成段分流）：建档登场。
func (s *Server) offlineSpawn(clientID uint32, rest []byte) {
	act := s.offline.pending[clientID]
	delete(s.offline.pending, clientID)
	if act == nil {
		return
	}
	raw := parseRST1(rest)
	if raw == nil {
		s.trace("offline: %s 无 RST1（旧档），化身放弃", act.name)
		return
	}
	state, err := rolestate.UnmarshalRoleState(*raw)
	if err != nil {
		s.trace("offline: %s 档解析失败: %v", act.name, err)
		return
	}
	if p := s.players.FindByName(act.name); p != nil {
		return // 查档期间重连了：真玩家优先
	}
	if _, exists := s.offline.shadows[act.name]; exists {
		return
	}
	state.SP = 0
	refreshNeiGongBooks(s.neiGongCatalogOf(), &state)
	if state.Offline == nil {
		state.Offline = &rolestate.OfflineState{}
	}
	account := parseACC1(rest)
	shadow := &Player{
		Conn1:         clientID,
		Conn2:         0,
		Account:       account,
		Name:          act.name,
		State:         PlShadow,
		roleState:     state,
		haveRoleState: true,
	}
	if !s.shadowArmTrustee(shadow) && !s.shadowArmJob(shadow) {
		s.trace("offline: %s 选活失败（无可开打工），化身放弃", act.name)
		return
	}
	now := time.Now()
	state.Offline.Active = true
	if state.Offline.StartUnix == 0 {
		state.Offline.StartUnix = now.Unix()
		state.Offline.PointAt = now.Unix()
	}
	s.offline.shadows[act.name] = shadow
	s.shadowCollectWatchers(shadow)
	s.shadowBroadcastBuild(shadow)
	s.trace("offline: %s 化身登场 scene=%s job=%s 站位 %d 个 watchers=%d",
		act.name, shadow.npcScene, state.Offline.JobID,
		len(shadow.offlineSh.stations), len(shadow.offlineSh.watchers))
}

// shadowArmTrustee 修炼态落位（登场时优先于打工）：Trustee 在期＝站挂机点
// 不动（站位循环不跑，shadowTick 的修炼分支只攒点存档）。false＝无修炼或
// 已到期（顺手结算清档），回落打工。
func (s *Server) shadowArmTrustee(shadow *Player) bool {
	off := shadow.roleState.Offline
	tr := off.Trustee
	if tr == nil {
		return false
	}
	if tr.Settled { // 防御：结算过还残留（收尾路径都会清，不该到这）
		off.Trustee = nil
		return false
	}
	now := time.Now()
	if tr.StartUnix == 0 {
		tr.StartUnix = now.Unix()
		tr.EndUnix = now.Add(time.Duration(tr.Hours) * time.Hour).Unix()
	}
	if now.Unix() >= tr.EndUnix {
		s.trusteeSettle(&shadow.roleState, now) // 受理后隔了整个时长才激活
		off.Trustee = nil
		return false
	}
	catalog := s.offlineCatalogOf()
	if catalog != nil {
		if sceneID, ok := catalog.SceneIDOf(shadow.roleState.Resource); ok {
			if pts := catalog.TrusteePoints(sceneID); len(pts) > 0 {
				pt := pts[int(now.UnixNano()%int64(len(pts)))%len(pts)]
				shadow.roleState.Position = [4]float64{pt.X, pt.Y, pt.Z, pt.Orient}
			} // 无挂机点：站存档位不动
		}
	}
	shadow.offlineSh = &offlineShadowState{watchers: map[uint64]*Player{}}
	s.assignPlayerIdent(shadow)
	return true
}

// shadowArmJob 选活＋落位（登场与换活共用）。false＝无可开打工。
func (s *Server) shadowArmJob(shadow *Player) bool {
	catalog := s.offlineCatalogOf()
	if catalog == nil {
		return false
	}
	state := &shadow.roleState
	off := state.Offline
	sceneID, ok := catalog.SceneIDOf(state.Resource)
	if !ok {
		return false
	}
	ready := catalog.ReadyJobsForScene(sceneID)
	if len(ready) == 0 {
		return false
	}
	jobID := ""
	// 被卖身：干雇主的活（M9）。
	if off.Abducted && off.SoldJobID != "" {
		if _, has := catalog.Job(off.SoldJobID); has {
			jobID = off.SoldJobID
		}
	}
	// 周期内已选且仍可开：续用。
	if jobID == "" && off.JobID != "" {
		for _, job := range ready {
			if job.ID == off.JobID {
				jobID = off.JobID
				break
			}
		}
	}
	if jobID == "" {
		job := ready[offlineRNGIndex(ready, len(ready), time.Now().UnixNano())]
		jobID = job.ID
	}
	job, _ := catalog.Job(jobID)
	stations, ok := catalog.Stations(jobID)
	if !ok || len(stations) == 0 {
		return false
	}
	off.JobID, off.JobScene = jobID, sceneID
	off.JobSwitches = 0
	if off.StartUnix == 0 {
		off.StartUnix = time.Now().Unix() // 换活班次以登场时刻起算
	}
	// 场景与位置同步（化身所在＝打工场景）。
	state.Resource = job.Resource
	shadow.npcMu.Lock()
	shadow.npcScene = job.Resource
	shadow.npcMu.Unlock()
	if off.StationIdx < 0 || off.StationIdx >= len(stations) {
		off.StationIdx = 0
	}
	st := stations[off.StationIdx]
	state.Position = [4]float64{float64(st.X), float64(st.Y), float64(st.Z), float64(st.Orient)}
	shadow.offlineSh = &offlineShadowState{
		watchers: map[uint64]*Player{},
		stations: stations,
		idx:      off.StationIdx,
		nextAt:   time.Now().Add(time.Duration(st.DwellMs) * time.Millisecond),
	}
	s.assignPlayerIdent(shadow)
	return true
}

// shadowReArm 换活（NeedTime 到点 / 修炼到期）：拆除重建（工作服变了）。
func (s *Server) shadowReArm(shadow *Player) {
	s.shadowBroadcastRemove(shadow)
	if !s.shadowArmJob(shadow) {
		s.trace("offline: %s 换活失败，化身下场", shadow.Name)
		s.offlineSaveShadow(shadow) // 下场前存档：积累不丢
		s.offlineRetire(shadow)
		return
	}
	s.shadowCollectWatchers(shadow)
	s.shadowBroadcastBuild(shadow)
}

// shadowCollectWatchers 收同场景在线玩家为观看者（登场 / 换活 / 玩家进场后
// 由 offlineShadowsEnter 反向登记）。
func (s *Server) shadowCollectWatchers(shadow *Player) {
	shadow.npcMu.Lock()
	scene := shadow.npcScene
	shadow.npcMu.Unlock()
	presenceMu.Lock()
	defer presenceMu.Unlock()
	if shadow.offlineSh != nil {
		shadow.offlineSh.watchers = map[uint64]*Player{}
	}
	for _, other := range s.players.order {
		if other.State != PlOnline || other.presence.scene != scene {
			continue
		}
		shadow.offlineSh.watchers[presenceKey(other)] = other
	}
}

// offlineShadowsEnter 在线玩家进场（presenceEnter 之后调）：同场景化身的
// 建档帧发给它，互记观看。
func (s *Server) offlineShadowsEnter(pl *Player) {
	presenceMu.Lock()
	scene := pl.presence.scene
	presenceMu.Unlock()
	if scene == "" {
		return
	}
	for _, shadow := range s.offline.shadows {
		shadow.npcMu.Lock()
		shadowScene := shadow.npcScene
		shadow.npcMu.Unlock()
		if shadowScene != scene || shadow.offlineSh == nil {
			continue
		}
		shadow.offlineSh.watchers[presenceKey(pl)] = pl
		if frame, err := s.bystanderFrame(shadow); err == nil {
			s.sendToClient(pl, frame)
		}
	}
}

// offlineDropWatcher 玩家离场：从所有化身的观看表摘掉。
func (s *Server) offlineDropWatcher(pl *Player) {
	key := presenceKey(pl)
	for _, shadow := range s.offline.shadows {
		if shadow.offlineSh != nil {
			delete(shadow.offlineSh.watchers, key)
		}
	}
}

// shadowBroadcastBuild 建档帧给观看者。
func (s *Server) shadowBroadcastBuild(shadow *Player) {
	if shadow.offlineSh == nil {
		return
	}
	frame, err := s.bystanderFrame(shadow)
	if err != nil {
		s.trace("offline: %s 建档编码失败: %v", shadow.Name, err)
		return
	}
	shadow.offlineSh.buildSent = true
	for _, other := range shadowWatchersSnapshot(shadow) {
		s.sendToClient(other, frame)
	}
}

// shadowBroadcastRemove 拆除帧（0x0E）给观看者。
func (s *Server) shadowBroadcastRemove(shadow *Player) {
	if shadow.offlineSh == nil {
		return
	}
	id := shadow.wireIdent()
	frame := entergen.SceneRemoveObjectFrame(id.objectID, id.ownerID)
	for _, other := range shadowWatchersSnapshot(shadow) {
		s.sendToClient(other, frame)
	}
	shadow.offlineSh.buildSent = false
}

func shadowWatchersSnapshot(shadow *Player) []*Player {
	out := make([]*Player, 0, len(shadow.offlineSh.watchers))
	for _, other := range shadow.offlineSh.watchers {
		out = append(out, other)
	}
	return out
}

// shadowSend 帧发给全部观看者。
func (s *Server) shadowSend(shadow *Player, frame []byte) {
	for _, other := range shadowWatchersSnapshot(shadow) {
		s.sendToClient(other, frame)
	}
}

// shadowTick 化身打工循环（每秒）：站位推进、奖励点、历练转化、换活、存档。
func (s *Server) shadowTick(shadow *Player, now time.Time) {
	off := shadow.roleState.Offline
	sh := shadow.offlineSh
	if off == nil || sh == nil {
		return
	}
	catalog := s.offlineCatalogOf()

	// 离线修炼期内：站在挂机点不动（登场时已落位）；到时结算转打工。
	if tr := off.Trustee; tr != nil {
		if now.Unix() < tr.EndUnix {
			s.shadowAccrue(shadow, off, now)
			s.shadowSave(shadow, now)
			return
		}
		s.trusteeSettle(&shadow.roleState, now)
		off.Trustee = nil // 到期：转打工（换活重建）
		s.shadowReArm(shadow)
		return
	}

	// 站位推进：停留到点 → 行走 → 到达播动作停留 → ……
	if sh.nextAt.IsZero() || !now.Before(sh.nextAt) {
		if sh.walking {
			// 到达：停帧＋动作＋停留。
			st := sh.stations[sh.idx]
			pos := [4]float64{float64(st.X), float64(st.Y), float64(st.Z), float64(st.Orient)}
			shadow.roleState.Position = pos
			sh.walking = false
			id := shadow.wireIdent()
			s.shadowSend(shadow, entergen.ServerAllDestFrame([]entergen.AllDestEntry{{
				ObjectID: id.objectID, OwnerID: id.ownerID,
				DestX: st.X, DestY: st.Y, DestZ: st.Z, DestOrient: st.Orient,
			}}))
			if st.Action != "" {
				if act, err := entergen.NpcStateFrame(id.objectID, id.ownerID, st.Action); err == nil {
					s.shadowSend(shadow, act)
				}
			}
			sh.nextAt = now.Add(time.Duration(st.DwellMs) * time.Millisecond)
			off.StationIdx = sh.idx
		} else {
			// 停留结束：去下一站。
			sh.idx = (sh.idx + 1) % len(sh.stations)
			st := sh.stations[sh.idx]
			from := shadow.roleState.Position
			dist := dist2D(from[0], from[2], float64(st.X), float64(st.Z))
			id := shadow.wireIdent()
			s.shadowSend(shadow, entergen.ServerAllDestFrame([]entergen.AllDestEntry{{
				ObjectID: id.objectID, OwnerID: id.ownerID,
				DestX: st.X, DestY: st.Y, DestZ: st.Z, DestOrient: st.Orient,
				Speed: shadowWalkSpeed, MoveFlags: presenceWalkFlags,
			}}))
			sh.walking = true
			travel := time.Duration(dist / float64(shadowWalkSpeed) * float64(time.Second))
			if travel < time.Second {
				travel = time.Second
			}
			sh.nextAt = now.Add(travel)
			off.StationIdx = sh.idx
		}
	}

	// 换活：NeedTime（分钟）一个班次，到点同场景换一份。
	if job, ok := catalog.Job(off.JobID); ok && job.NeedTime > 0 {
		shiftEnd := time.Unix(off.StartUnix, 0).Add(time.Duration(off.JobSwitches+job.NeedTime) * time.Minute)
		if now.After(shiftEnd) {
			off.JobSwitches++
			// 同场景换活（CS_/CJ_ 无定义：候选里随机换一份，A18）。
			off.JobID = ""
			s.shadowReArm(shadow)
			return
		}
	}

	s.shadowAccrue(shadow, off, now)
	s.shadowSave(shadow, now)
}

// shadowWalkSpeed 化身步行速度（与外观基值 WalkSpeed 一致量级）。
var shadowWalkSpeed = rule.Float32("RoleSpeed", "ShadowWalkSpeed", "Value", float32(3.9), "离线化身行走速度（米/秒）")

// shadowAccrue 奖励点（每 5 分钟 +表值，钳上限）＋历练槽转化（100s 一拍，
// 只转化不累积——设计书 §6.6）。
func (s *Server) shadowAccrue(shadow *Player, off *rolestate.OfflineState, now time.Time) {
	catalog := s.offlineCatalogOf()
	if catalog != nil {
		cfg := catalog.Cfg()
		if off.PointAt == 0 {
			off.PointAt = now.Unix()
		}
		for steps := stepsOf(now.Sub(time.Unix(off.PointAt, 0)), offlinePointStep); steps > 0; steps-- {
			off.PointAt += int64(offlinePointStep / time.Second)
			if off.Points < int64(cfg.JobPointMax) {
				off.Points += int64(cfg.JobPoint)
				if off.Points > int64(cfg.JobPointMax) {
					off.Points = int64(cfg.JobPointMax)
				}
			}
		}
	}
	sh := shadow.offlineSh
	if sh == nil {
		return
	}
	if sh.lastLive.IsZero() {
		sh.lastLive = now
	}
	for steps := stepsOf(now.Sub(sh.lastLive), offlineLiveStep); steps > 0; steps-- {
		sh.lastLive = sh.lastLive.Add(offlineLiveStep)
		convertLivepoint(&shadow.roleState)
	}
}

// shadowSave 周期存档（合成段 0x04；接管 flush 走同一条）。
func (s *Server) shadowSave(shadow *Player, now time.Time) {
	sh := shadow.offlineSh
	if sh == nil {
		return
	}
	if !sh.lastSave.IsZero() && now.Sub(sh.lastSave) < offlineSaveInterval {
		return
	}
	sh.lastSave = now
	s.offlineSaveShadow(shadow)
}

// offlineSaveShadow 化身存档：序列化（血蓝 / buff 面照 sendRoleSave 的预处理）
// → store 0x04（合成 clientID；与真玩家的存档按 account+name 归并，接管读
// 回的就是化身存过的档）。
func (s *Server) offlineSaveShadow(shadow *Player) bool {
	state := shadow.roleState
	state.Buffs = persistedBuffs(state.Buffs, combatNow())
	state.BagAnchors = rolestate.FoldBagAnchorsForSave(state.BagAnchors, time.Now().Unix())
	rst1, err := rolestate.MarshalRoleState(state)
	if err != nil {
		s.trace("offline: %s 存档序列化失败: %v", shadow.Name, err)
		return false
	}
	payload := buildSaveStore(shadow.Conn1, shadow.Conn2, shadow.Account, shadow.Name,
		state.Position, []byte(rst1))
	if roleSaveObserver != nil {
		roleSaveObserver(payload)
	}
	return s.inner.SendToStore(0, 0, 0x04, payload)
}

// offlineRetire 化身下场（接管 / 淘汰 / 换活失败 / 关服）：拆对象。存档与
// 修炼收尾由调用方先做（四处调用点现在都走 save→retire）。
func (s *Server) offlineRetire(shadow *Player) {
	s.shadowBroadcastRemove(shadow)
	delete(s.offline.shadows, shadow.Name)
	if off := shadow.roleState.Offline; off != nil {
		off.Active = false
	}
	shadow.State = PlOffline
}

// offlineTakeover 真玩家 0x02 请求发出前调（msg.go clientChooseRole）：存档
// 先于查档走同一条 store 连接（TCP 序保证 store 先存后读）。拆对象；结算在
// 登录簇（offline.go M5）按 Offline 档做。
func (s *Server) offlineTakeover(name string) {
	shadow, ok := s.offline.shadows[name]
	if !ok {
		return
	}
	s.offlineTrusteeFinalize(&shadow.roleState) // 提前上线：按已过整小时结算
	s.offlineSaveShadow(shadow)
	s.offlineRetire(shadow)
	s.trace("offline: %s 上线接管，化身下场", name)
}

// offlineFlushAll 关服 / 测试收尾：全部化身存档下场。
func (s *Server) offlineFlushAll() {
	for _, shadow := range s.shadowSnapshot() {
		s.offlineTrusteeFinalize(&shadow.roleState)
		s.offlineSaveShadow(shadow)
		s.offlineRetire(shadow)
	}
}

// ---- 工具 ----

func dist2D(x1, z1, x2, z2 float64) float64 {
	return math.Sqrt((x2-x1)*(x2-x1) + (z2-z1)*(z2-z1))
}

// offlineRNGIndex 打工号列表 → [0,n) 下标（offlineRNGPick 同一防负下标口径）。
func offlineRNGIndex(jobs []offlinedata.Job, n int, seed int64) int {
	ids := make([]string, len(jobs))
	for i, job := range jobs {
		ids[i] = job.ID
	}
	return offlineRNGPick(ids, n, seed)
}

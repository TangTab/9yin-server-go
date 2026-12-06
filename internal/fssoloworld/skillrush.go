package fssoloworld

// skillrush.go 冲锋技（静态包 CanRush=1）的暂存 → 授予 → 落地链与配置参数判距
//（参考 docs/combat/冲锋技能规格书.md、9yin-go-server1-2433 rush_cast.go 与官服女号抓包）。
//
// 距离分带与配置合成：
//   - 直收带：3m 族（CastRange < 5）= CastRange + 0.5；6m 族（CastRange ≥ 5）= CastRange + 1.0；
//     空/地混层闸 |casterY − targetY| > 1.0m 不原地直收，改走冲锋链；
//   - 冲锋档位：|casterY − targetY| > 0.5m 走空中档（flag=2，3D 距离），否则地面档（flag=1，2D 距离）；
//   - 冲锋距离：rush_range.ini（GRushRange+GRushRangeAdd / ARushRange+ARushRangeAdd / WRushRange+WRushRangeAdd）
//     × skill_static.RushRange 技能静态上限 ＋ 面板加成（GRushRangeAdd / ARushRangeAdd / WRushRangeAdd）
//     ＋ skillpack 招式冲锋距离加成（GRushRange / ARushRange / WRushRange）；
//   - 冲锋动作三级解析：skill_lock_data（LockG/A/WRushAction）→ flow_config（G/A/WRushAction）
//     → skill_use_limit 套路武器位推导（101..108,129 → 1h..8h,29h）→ 兜底默认。
//   - 范围点地冲锋（CanRush + 无锁定目标 + 211 带地面点，如 hyjf07 / wtgf05）：
//     > 3.5m 且在冲锋距离内先发 c61 冲向地面点（AOI 广播），ETA 后落地并重放施放。

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

type rushTier int

const (
	rushTierGround rushTier = iota
	rushTierAir
	rushTierWater
)

const (
	// rushBindDistance c61 落点距目标的缺省贴身距离（Lock.BindDistance 缺席时）。
	rushBindDistance = 1.5
	// rushDestLift c61 落点相对目标高度的抬升（抓包 6.704 = 5.704 + 1.0；低→高空中档不抬升）。
	rushDestLift = 1.0
	// rushDirectBandExtraSix 6m 族（CastRange >= 5）直收带余量（规格 §二）。
	rushDirectBandExtraSix = 1.0
	// rushHeightLayerGate 空/地混层闸：直收带内高度差超过该值不原地直收（规格 §二）。
	rushHeightLayerGate = 1.0
	// rushAirborneThreshold 空中冲锋档高度差阈值（高→低与低→高双向对称 0.5m，规格 §二）。
	rushAirborneThreshold = 0.5
	// areaRushDirectDist 范围点地冲锋直收阈值（≤3.5m 直接施放，>3.5m 先冲刺，规格 §2.2）。
	areaRushDirectDist = 3.5

	// rush_range.ini 缺席时的全局冲锋距离默认基值与加成（与 entergen appearance/playerdata 同源）。
	defaultGroundRushBase = 5.0
	defaultGroundRushAdd  = 1.5
	defaultAirRushBase    = 8.0
	defaultAirRushAdd     = 6.5
	defaultWaterRushBase  = 8.0
	defaultWaterRushAdd   = 6.5

	// 冲刺档速缺省（LandRushSpeed / AirRushSpeed / WaterRushSpeed，m/s）。
	defaultGroundRushSpeed = 25.0
	defaultAirRushSpeed    = 15.0
	defaultWaterRushSpeed  = 25.0

	// defaultRushAction / defaultAirRushAction / defaultWaterRushAction 缺省动作名。
	defaultRushAction      = "qg_fastrun_0h_01"
	defaultAirRushAction   = "qg_fastruning_s_0h_01"
	defaultWaterRushAction = "swim_rush_0h_01"

	// c61 档位标志。
	rushDashFlagGround = 1
	rushDashFlagAir    = 2
	rushDashFlagWater  = 3

	// rushAirGrantFollowCode 空中 c61 授予后 +60ms 随帧 m707[29]（规格 §四）。
	rushAirGrantFollowCode = 29
	// rushAirGrantFollowDelay 空中授予随帧延迟。
	rushAirGrantFollowDelay = 60 * time.Millisecond
	// rushQinggongReleaseFlags 空中冲刺结束/取消时的轻功终结符 0x21 标志（规格 §5.2）。
	rushQinggongReleaseFlags = uint32(0xA0000700)
	// rushLandingWatch 授予后等待 m212 的最小兜底时长。
	rushLandingWatch = 1500 * time.Millisecond
)

// rushWeaponSlotByItemType 套路兵器 ItemType → 冲刺动作武器位（2433 skill_catalog.go 同表）。
var rushWeaponSlotByItemType = map[int32]int{
	101: 1, 102: 2, 103: 3, 104: 4,
	105: 5, 106: 6, 107: 7, 108: 8, 129: 29,
}

// stagedRush 冲锋暂存态（会话锁护）。
type stagedRush struct {
	def        skilldata.Definition
	seq        int
	target     uint64
	targetPos  [3]float64
	targetName string
	airborne   bool
	dashPos    [4]float32
	granted    bool
	expiry     *time.Timer
	landing    *time.Timer
	airFollow  *time.Timer
}

// rushDirectBand 单体冲锋技直收带上界：3m 族 CastRange+0.5、6m 族 CastRange+1.0（规格 §二）。
func rushDirectBand(def skilldata.Definition) float64 {
	if def.CastRange >= 5 {
		return def.CastRange + rushDirectBandExtraSix
	}
	return def.CastRange + rushDirectBandExtra
}

// rushIsAirborne 双向对称 0.5m 空中冲锋档判定（规格 §二 / 2433 rushChargeAirborne）。
func rushIsAirborne(casterY, targetY float64) bool {
	return math.Abs(casterY-targetY) > rushAirborneThreshold
}

func rushTierFor(casterY, targetY float64) rushTier {
	if rushIsAirborne(casterY, targetY) {
		return rushTierAir
	}
	return rushTierGround
}

func rushFlagFor(tier rushTier) int32 {
	switch tier {
	case rushTierAir:
		return rushDashFlagAir
	case rushTierWater:
		return rushDashFlagWater
	default:
		return rushDashFlagGround
	}
}

func rushDistance(x1, y1, z1, x2, y2, z2 float64, tier rushTier) float64 {
	dx, dz := x2-x1, z2-z1
	if tier == rushTierAir {
		dy := y2 - y1
		return math.Sqrt(dx*dx + dy*dy + dz*dz)
	}
	return math.Hypot(dx, dz)
}

// panelRushRangeDelta 从玩家面板读取冲锋距离加成的运行时变化量（扣掉登录默认基准，避免重复计入）。
func panelRushRangeDelta(panel map[string]float64, key string, defaultBase float64) float64 {
	if len(panel) == 0 {
		return 0
	}
	v, ok := panel[key]
	if !ok {
		return 0
	}
	return v - defaultBase
}

// rushBandRange 计算冲锋技在指定档位下的生效冲锋距离上限（全配置驱动）：
//
//	全局基准（rush_range.ini：GRushRange+Add / ARushRange+Add / WRushRange+Add）
//	→ 静态包技能冲锋距离（skill_static.RushRange：地面优先取之，空/水取较大值）
//	→ ＋ 面板冲锋距离加成（proppack GRushRangeAdd / ARushRangeAdd / WRushRangeAdd）
//	→ ＋ 招式参数包冲锋距离加成（skillpack GRushRange / ARushRange / WRushRange）。
func (s *Server) rushBandRange(pl *Player, def skilldata.Definition, tier rushTier) float64 {
	var cfg skilldata.RushRange
	if catalog := s.skillCatalog(); catalog != nil {
		cfg = catalog.RushRange()
	}
	var panel map[string]float64
	if pl != nil {
		panel = s.playerPanel(pl)
	}
	var base, panelDelta, skillAdd float64
	switch tier {
	case rushTierAir:
		if cfg.Air > 0 {
			base = cfg.Air + cfg.AirAdd
		} else {
			base = defaultAirRushBase + defaultAirRushAdd
		}
		if def.RushRange > base {
			base = def.RushRange
		}
		panelDelta = panelRushRangeDelta(panel, "ARushRangeAdd", defaultAirRushAdd)
		skillAdd = def.RushAirAdd
	case rushTierWater:
		if cfg.Water > 0 {
			base = cfg.Water + cfg.WaterAdd
		} else {
			base = defaultWaterRushBase + defaultWaterRushAdd
		}
		if def.RushRange > base {
			base = def.RushRange
		}
		panelDelta = panelRushRangeDelta(panel, "WRushRangeAdd", defaultWaterRushAdd)
		skillAdd = def.RushWaterAdd
	default:
		if cfg.Ground > 0 {
			base = cfg.Ground + cfg.GroundAdd
		} else {
			base = defaultGroundRushBase + defaultGroundRushAdd
		}
		if def.RushRange > 0 {
			base = def.RushRange
		}
		panelDelta = panelRushRangeDelta(panel, "GRushRangeAdd", defaultGroundRushAdd)
		skillAdd = def.RushGroundAdd
	}
	total := base + panelDelta + skillAdd
	if total < 0 {
		return 0
	}
	return total
}

// rushSpeed 冲锋档速（m/s）：基准档速 + 面板速度加成 + SkillRushSpeedAdd。
func (s *Server) rushSpeed(pl *Player, tier rushTier) float64 {
	var panel map[string]float64
	if pl != nil {
		panel = s.playerPanel(pl)
	}
	speed := defaultGroundRushSpeed
	switch tier {
	case rushTierAir:
		speed = defaultAirRushSpeed + panel["AirRushSpeedAdd"] + panel["SkillRushSpeedAdd"]
	case rushTierWater:
		speed = defaultWaterRushSpeed + panel["WaterRushSpeedAdd"] + panel["SkillRushSpeedAdd"]
	default:
		speed = defaultGroundRushSpeed + panel["LandRushSpeedAdd"] + panel["SkillRushSpeedAdd"]
	}
	return math.Max(speed, 5.0)
}

// rushWeaponSlot 按技能 UseLimit 从 skill_use_limit 推导套路兵器位（0 = 不可推导）。
func (s *Server) rushWeaponSlot(useLimit int) int {
	if useLimit <= 0 {
		return 0
	}
	ul := s.useLimitCatalog()
	if ul == nil {
		return 0
	}
	for _, itemType := range ul.NeedWeapons(strconv.Itoa(useLimit)) {
		if slot, ok := rushWeaponSlotByItemType[itemType]; ok {
			return slot
		}
	}
	return 0
}

// resolveRushAction 冲锋动作名解析（规格 §四 / 2433 三级解析）：
// ① 锁定包 LockG/A/WRushAction → ② 流程包 G/A/WRushAction →
// ③ UseLimit 套路武器位构造 → ④（空中）由地面动作推导 → ⑤ 缺省动作。
func (s *Server) resolveRushAction(def skilldata.Definition, tier rushTier) string {
	switch tier {
	case rushTierAir:
		if def.Lock.AirRushAction != "" {
			return def.Lock.AirRushAction
		}
		if def.Flow.ARushAction != "" {
			return def.Flow.ARushAction
		}
		if slot := s.rushWeaponSlot(def.UseLimit); slot > 0 {
			return fmt.Sprintf("qg_fastruning_s_%dh_01", slot)
		}
		ground := s.resolveRushAction(def, rushTierGround)
		if derived := strings.Replace(ground, "qg_fastrun", "qg_fastruning_s", 1); derived != ground {
			return derived
		}
		return defaultAirRushAction
	case rushTierWater:
		if def.Lock.WaterRushAction != "" {
			return def.Lock.WaterRushAction
		}
		if def.Flow.WRushAction != "" {
			return def.Flow.WRushAction
		}
		if slot := s.rushWeaponSlot(def.UseLimit); slot > 0 {
			return fmt.Sprintf("swim_rush_%dh_01", slot)
		}
		return defaultWaterRushAction
	default:
		if def.Lock.GroundRushAction != "" {
			return def.Lock.GroundRushAction
		}
		if def.Flow.GRushAction != "" {
			return def.Flow.GRushAction
		}
		if slot := s.rushWeaponSlot(def.UseLimit); slot > 0 {
			return fmt.Sprintf("qg_fastrun_%dh_01", slot)
		}
		return defaultRushAction
	}
}

// qinggongReleaseFrame 空中冲刺收尾的轻功终结符（0x21 空置条目，规格 §5.2）。
func qinggongReleaseFrame(ident wireIdent, x, y, z, orient float32) []byte {
	ident = ident.orFixed()
	return entergen.ServerAllDestFrame([]entergen.AllDestEntry{{
		ObjectID:   ident.objectID,
		OwnerID:    ident.ownerID,
		DestX:      x,
		DestY:      y,
		DestZ:      z,
		DestOrient: orient,
		Speed:      0,
		Motion3:    9.9,
		MoveFlags:  rushQinggongReleaseFlags,
	}})
}

// broadcastRushAOI 将施法者的裸 c61 冲锋帧广播给同场景其它在线玩家（群战.pcapng 规格 §四）。
func (s *Server) broadcastRushAOI(pl *Player, frame []byte) {
	if pl == nil || len(frame) == 0 || s.players == nil {
		return
	}
	pl.npcMu.Lock()
	scene := pl.npcScene
	pl.npcMu.Unlock()
	if scene == "" {
		return
	}
	for _, other := range s.players.Snapshot() {
		if other == pl || other.State != PlOnline {
			continue
		}
		other.npcMu.Lock()
		same := other.npcScene == scene
		other.npcMu.Unlock()
		if same {
			s.sendToClient(other, frame)
		}
	}
}

// liveTargetPos 查询目标 NPC 当前服务端实时坐标；未知对象（非场景 NPC）返回 false。
func (s *Server) liveTargetPos(pl *Player, key uint64) ([3]float64, bool) {
	if pl == nil || key == 0 {
		return [3]float64{}, false
	}
	pl.npcMu.Lock()
	scene := pl.npcScene
	pl.npcMu.Unlock()
	if scene == "" {
		return [3]float64{}, false
	}
	spawn, ok := s.findNPCSpawn(scene, uint32(key))
	if !ok || spawn.OwnerID != uint32(key>>32) {
		return [3]float64{}, false
	}
	pos, _ := s.sceneNPCCatalog(scene).targetPos(spawn)
	return [3]float64{pos[0], pos[1], pos[2]}, true
}

// clearStagedLocked 暂存收尾（换技/取消/超时共用，调用方持会话锁）：停表，
// 已授予则先还原授予对（空中档补轻功终结符），再三清 CurSkillID="" → m26 → PauseSkill=""。
func (s *Server) clearStagedLocked(ident wireIdent, st *combatState) [][]byte {
	stage := st.staged
	if stage == nil {
		return nil
	}
	if stage.expiry != nil {
		stage.expiry.Stop()
	}
	if stage.landing != nil {
		stage.landing.Stop()
	}
	if stage.airFollow != nil {
		stage.airFollow.Stop()
	}
	st.staged, st.curSkill, st.locked = nil, "", false
	b := &frameBuilder{ident: ident}
	if stage.granted {
		if stage.airborne {
			b.add(qinggongReleaseFrame(ident, stage.dashPos[0], stage.dashPos[1], stage.dashPos[2], stage.dashPos[3]), nil)
		}
		b.prop("CantMove", entergen.ByteValue(0))
		b.prop("CantParry", entergen.Int32Value(0))
	}
	b.prop("CurSkillID", entergen.StringValue(""))
	b.custom(26)
	b.prop("PauseSkill", entergen.StringValue(""))
	return b.frames
}

// expireStaged 暂存窗到期（PauseTime，抓包 30000）仍未进带授予：三清收尾。
func (s *Server) expireStaged(pl *Player, seq int) {
	st := &pl.combat
	st.mu.Lock()
	stage := st.staged
	if stage == nil || stage.seq != seq || stage.granted {
		st.mu.Unlock()
		return
	}
	skillID := stage.def.ID
	frames := s.clearStagedLocked(pl.wireIdent(), st)
	st.mu.Unlock()
	s.sendFrames(pl, frames)
	s.trace("skill %s staged rush expired seq=%d client=%d", skillID, seq, pl.Conn1)
}

// rushOnReport 位置上报驱动的进带判定（m15 行走 / m220 / 位移包共用）：
// 依据配置参数计算当前档位（地面 2D / 空中 3D）与冲锋距离上限（含静态 RushRange、
// 面板加成与招式包加成），进带即授予 c61 + AOI 广播。无暂存或已授予时即时返回。
func (s *Server) rushOnReport(pl *Player, x, y, z float64) {
	st := &pl.combat
	st.mu.Lock()
	if st.staged == nil || st.staged.granted {
		st.mu.Unlock()
		return
	}
	def := st.staged.def
	targetKey := st.staged.target
	targetPos := st.staged.targetPos
	seq := st.staged.seq
	st.mu.Unlock()

	if live, ok := s.liveTargetPos(pl, targetKey); ok {
		targetPos = live
	}
	tier := rushTierFor(y, targetPos[1])
	distance := rushDistance(x, y, z, targetPos[0], targetPos[1], targetPos[2], tier)
	maxRange := s.rushBandRange(pl, def, tier)
	if maxRange <= 0 || distance > maxRange {
		return
	}
	// 6m 族（CastRange >= 5）地面默认无冲锋带，仅在配置 RushRange 或加成把冲锋距离扩过直收带时授予（规格 §2.1）。
	if tier == rushTierGround && def.CastRange >= 5 && maxRange <= rushDirectBand(def) {
		return
	}
	action := s.resolveRushAction(def, tier)
	speed := s.rushSpeed(pl, tier)

	st.mu.Lock()
	stage := st.staged
	if stage == nil || stage.seq != seq || stage.granted {
		st.mu.Unlock()
		return
	}
	stage.targetPos = targetPos
	nowMS := filetimeMS(combatNow())
	st.ensureVitals(pl)
	s.ensureLiveLocked(st, pl)
	hpCost, mpCost, spCost, qgCost := effectiveSkillConsume(pl, st, def)
	if mpCost > st.mp {
		b := newFrameBuilder(pl)
		b.frames = append(b.frames, s.clearStagedLocked(b.ident, st)...)
		b.custom(707, entergen.CustomInt(useSkillResultBase+useSkillResultMPLess))
		st.mu.Unlock()
		s.sendFrames(pl, b.frames)
		return
	}
	if spCost > st.live.sp {
		b := newFrameBuilder(pl)
		b.frames = append(b.frames, s.clearStagedLocked(b.ident, st)...)
		b.custom(707, entergen.CustomInt(useSkillResultBase+useSkillResultSPLess))
		st.mu.Unlock()
		s.sendFrames(pl, b.frames)
		return
	}
	if hpCost > 0 && st.live.hp <= hpCost {
		b := newFrameBuilder(pl)
		b.frames = append(b.frames, s.clearStagedLocked(b.ident, st)...)
		b.custom(707, entergen.CustomInt(useSkillResultBase+useSkillResultHPLess))
		st.mu.Unlock()
		s.sendFrames(pl, b.frames)
		return
	}
	ident := pl.wireIdent()
	rowFrames, rows, err := writeCooldownRows(ident.objectID, ident.ownerID, st.cooldowns, def, nowMS)
	if err != nil {
		st.mu.Unlock()
		s.trace("skill %s rush grant cooldown rows encode failed client=%d: %v", def.ID, pl.Conn1, err)
		return
	}
	// 落点：目标身前 bind 距离，方向取自当前上报位（零向量时沿 +Z）。
	bind := def.Lock.BindDistance
	if bind <= 0 {
		bind = rushBindDistance
	}
	dx, dz := x-targetPos[0], z-targetPos[2]
	if norm := math.Hypot(dx, dz); norm > 1e-6 {
		dx, dz = dx/norm*bind, dz/norm*bind
	} else {
		dx, dz = 0, bind
	}
	destX, destZ := targetPos[0]+dx, targetPos[2]+dz
	destY := targetPos[1] + rushDestLift
	if tier == rushTierAir && y < targetPos[1] {
		// 低→高空中档落点取目标平面本体，不额外抬升 1.0（规格 §四）。
		destY = targetPos[1]
	}
	f32 := entergen.CustomFloat32
	b := newFrameBuilder(pl)
	b.custom(24, b.selfValue(), entergen.CustomInt(61),
		f32(float32(destX)), f32(float32(destY)),
		f32(float32(destZ)), entergen.CustomInt(rushFlagFor(tier)), entergen.CustomString(action))
	var c61Frame []byte
	if len(b.frames) > 0 {
		c61Frame = b.frames[0]
	}
	b.prop("CantMove", entergen.ByteValue(1))
	b.prop("CantParry", entergen.Int32Value(1))
	b.frames = append(b.frames, rowFrames...)
	st.cooldowns = rows
	if mpCost > 0 {
		b.prop("MPRatio", entergen.Int32Value(mpRatio(st.mp-mpCost, playerMaxMP(pl))))
		b.prop("MP", entergen.Int32Value(int32(st.mp-mpCost)))
	}
	st.mp -= mpCost
	if hpCost > 0 {
		st.live.hp = max(st.live.hp-hpCost, 1)
		b.prop("HPRatio", entergen.Int32Value(hpRatio(st.live.hp, st.live.maxHP)))
		b.prop("HP", entergen.Int32Value(int32(st.live.hp)))
	}
	if spCost > 0 {
		st.live.sp = max(st.live.sp-spCost, 0)
		b.prop("SP", entergen.Int32Value(int32(st.live.sp)))
	}
	if qgCost > 0 && st.qinggong > 0 {
		st.qinggong = max(st.qinggong-qgCost, 0)
		b.prop("QingGongPoint", entergen.Int32Value(int32(st.qinggong)))
	}
	st.lastTaoLu = def.TaoLu
	stage.granted, stage.airborne, st.locked = true, tier == rushTierAir, true
	stage.dashPos = [4]float32{float32(x), float32(y), float32(z), 0}
	dist3D := rushDistance(x, y, z, destX, destY, destZ, rushTierAir)
	watch := time.Duration(dist3D/speed*float64(time.Second)) + 500*time.Millisecond
	if watch < rushLandingWatch {
		watch = rushLandingWatch
	}
	// 落地兜底读玩家位置、排命中：投回事件循环（serialize.go）。
	stage.landing = time.AfterFunc(watch, func() { s.onEventLoop(func() { s.rushLandingFallback(pl, seq) }) })
	if tier == rushTierAir {
		stage.airFollow = time.AfterFunc(rushAirGrantFollowDelay, func() {
			s.onEventLoop(func() {
				if pl.State != PlOnline {
					return
				}
				st.mu.Lock()
				active := st.staged == stage && stage.seq == seq && stage.granted
				st.mu.Unlock()
				if !active {
					return
				}
				if frame, ferr := entergen.CustomMessageFrame(707, entergen.CustomInt(rushAirGrantFollowCode)); ferr == nil {
					s.sendToClient(pl, frame)
				}
			})
		})
	}
	st.mu.Unlock()
	s.sendFrames(pl, b.frames)
	s.broadcastRushAOI(pl, c61Frame)
	s.trace("skill %s rush granted dist=%.2f max=%.2f tier=%d action=%s dest=(%.2f,%.2f,%.2f) client=%d",
		def.ID, distance, maxRange, tier, action, destX, destY, destZ, pl.Conn1)
}

// tryPlanAreaGroundRushLocked 范围点地冲锋技（CanRush + 无锁定目标 + 211 带地面点，
// 如 CS_jh_hyjf07 / CS_sl_wtgf05，规格 §六）：≤3.5m 返回 handled=false 走直收；
// >3.5m 按配置距离判定，超距拒 9041，带内发 c61 + AOI 广播并在 ETA 后落地重放施放。
// 在途期间置 curSkill / castSeq / areaRush 防连按重入。调用方持 pl.combat.mu。
func (s *Server) tryPlanAreaGroundRushLocked(pl *Player, st *combatState, b *frameBuilder, def skilldata.Definition, cast skillCast) ([][]byte, func(), bool) {
	tier := rushTierFor(float64(cast.y), float64(cast.groundY))
	dist := rushDistance(float64(cast.x), float64(cast.y), float64(cast.z),
		float64(cast.groundX), float64(cast.groundY), float64(cast.groundZ), tier)
	if dist <= areaRushDirectDist {
		return nil, nil, false
	}
	maxRange := s.rushBandRange(pl, def, tier)
	if maxRange <= 0 || dist > maxRange {
		b.custom(707, entergen.CustomInt(useSkillResultBase+useSkillResultTooFar))
		s.trace("skill %s area rush out of range dist=%.2f max=%.2f client=%d", def.ID, dist, maxRange, pl.Conn1)
		frames, _ := b.done()
		return frames, nil, true
	}
	destY := float64(cast.groundY) + rushDestLift
	if tier == rushTierAir && float64(cast.y) < float64(cast.groundY) {
		destY = float64(cast.groundY)
	}
	action := s.resolveRushAction(def, tier)
	speed := s.rushSpeed(pl, tier)
	slack := 120 * time.Millisecond
	if tier == rushTierAir {
		slack = 250 * time.Millisecond
	}
	dist3D := rushDistance(float64(cast.x), float64(cast.y), float64(cast.z),
		float64(cast.groundX), destY, float64(cast.groundZ), rushTierAir)
	eta := time.Duration(dist3D/speed*float64(time.Second)) + slack
	if eta < 100*time.Millisecond {
		eta = 100 * time.Millisecond
	}
	f32 := entergen.CustomFloat32
	b.custom(24, b.selfValue(), entergen.CustomInt(61),
		f32(cast.groundX), f32(float32(destY)), f32(cast.groundZ),
		entergen.CustomInt(rushFlagFor(tier)), entergen.CustomString(action))
	if b.err != nil {
		return nil, nil, true
	}
	c61Frame := b.frames[len(b.frames)-1]
	orient := towardOrient(float64(cast.x), float64(cast.z), float64(cast.groundX), float64(cast.groundZ))
	facing := normalizeOrient(orient)
	airborne := tier == rushTierAir
	replay := cast
	replay.x, replay.y, replay.z, replay.orient = cast.groundX, cast.groundY, cast.groundZ, facing
	replay.hasGround = false
	replay.groundX, replay.groundY, replay.groundZ = 0, 0, 0
	if st.areaRush != nil {
		st.areaRush.Stop()
		st.areaRush = nil
	}
	st.castSeq++
	seq := st.castSeq
	st.curSkill, st.locked = def.ID, true
	st.areaRush = combatAfterFunc(eta, func() {
		s.onEventLoop(func() {
			if pl.State != PlOnline {
				return
			}
			st.mu.Lock()
			if st.castSeq != seq || st.curSkill != def.ID {
				st.mu.Unlock()
				return
			}
			st.areaRush, st.curSkill, st.locked = nil, "", false
			st.mu.Unlock()
			anchor := pl.roleState.Position
			ax, ay, az := float32(anchor[0]), float32(anchor[1]), float32(anchor[2])
			if ax == 0 && ay == 0 && az == 0 {
				ax, ay, az = cast.x, cast.y, cast.z
			}
			lb := newFrameBuilder(pl)
			if airborne {
				lb.add(qinggongReleaseFrame(pl.wireIdent(), ax, ay, az, facing), nil)
			}
			lb.custom(26)
			lb.location(ax, ay, az, facing)
			lb.custom(337, lb.selfValue(), f32(ax), f32(ay), f32(az), f32(facing), entergen.CustomInt(0))
			if lb.err == nil && len(lb.frames) > 0 {
				s.sendFrames(pl, lb.frames)
			}
			nextDef, ok := s.skillDefinition(pl, def.ID)
			if !ok {
				return
			}
			frames, follow := s.planSkillCast(pl, nextDef, replay)
			if len(frames) > 0 {
				s.sendFrames(pl, frames)
			}
			if follow != nil {
				follow()
			}
		})
	})
	s.trace("skill %s area rush dash dist=%.2f max=%.2f tier=%d action=%s eta=%s client=%d",
		def.ID, dist, maxRange, tier, action, eta, pl.Conn1)
	return b.frames, func() {
		s.broadcastRushAOI(pl, c61Frame)
	}, true
}

// rushLandingFrames 落地释放簇（锚 = 落点位）。调用方持会话锁。锁定技受理
// 即交手：三件套紧随 m26（官服技能4 包 20.538），首击只刷新关系行；返回的
// 广播项由调用方在帧发给本人之后交给 broadcastEngagement。
func (s *Server) rushLandingFrames(pl *Player, st *combatState, def skilldata.Definition, stage *stagedRush, pos [4]float32) (*frameBuilder, []engageBroadcast) {
	orient := towardOrient(float64(pos[0]), float64(pos[2]), stage.targetPos[0], stage.targetPos[2])
	facing := normalizeOrient(orient)
	f32 := entergen.CustomFloat32
	ident := pl.wireIdent()
	b := &frameBuilder{ident: ident}
	if stage.airborne {
		b.add(qinggongReleaseFrame(ident, pos[0], pos[1], pos[2], facing), nil)
	}
	b.prop("CantMove", entergen.ByteValue(0))
	b.prop("CantParry", entergen.Int32Value(0))
	b.location(pos[0], pos[1], pos[2], facing)
	b.prop("CurBreathState", entergen.Int32Value(0))
	b.prop("PauseSkill", entergen.StringValue(""))
	b.custom(26)
	engage := s.lockEngageLocked(pl, st, b, s.skillTargets(pl, def, rushCast(def, pos, stage.target)), combatNow())
	b.location(pos[0], pos[1], pos[2], facing)
	b.custom(337, b.selfValue(), f32(pos[0]), f32(pos[1]), f32(pos[2]), f32(facing), entergen.CustomInt(0))
	if stage.targetName != "" {
		b.prop("LastWGAttackNpc", entergen.StringValue(stage.targetName))
	}
	b.prop("LastWGHit", entergen.Float32Value(100))
	b.custom(24, targetValue(stage.target), entergen.CustomInt(40), entergen.CustomInt(1), b.selfValue())
	cast := skillCast{skill: def.ID, x: pos[0], y: pos[1], z: pos[2],
		targetID: uint32(stage.target), targetOwner: uint32(stage.target >> 32), hasTarget: true}
	b.custom(19, skillLockMessageValues(b.ident, def, def.ID, cast, stage.targetPos, orient)...)
	b.prop("CantMove", entergen.ByteValue(1))
	b.prop("CantParry", entergen.Int32Value(1))
	b.location(pos[0], pos[1], pos[2], facing)
	return b, engage
}

// settleRushLanding 落地收尾（调用方持会话锁）：消费暂存态，CurSkillID 保持
// 到出招锁到期由 finishCast 清。
func settleRushLanding(st *combatState, stage *stagedRush) (seq int) {
	if stage.landing != nil {
		stage.landing.Stop()
	}
	if stage.expiry != nil {
		stage.expiry.Stop()
	}
	if stage.airFollow != nil {
		stage.airFollow.Stop()
	}
	st.staged, st.curSkill, st.locked, st.castSeq = nil, stage.def.ID, true, stage.seq
	return stage.seq
}

// handleDashLanding C2S m212 冲锋到位申报 [212, x, y, z, 朝向, 尾]：位置收编，
// 有已授予的暂存则发落地簇；无暂存的 212 官服零回应（仅位置收编）。
func (s *Server) handleDashLanding(pl *Player, message entergen.CustomInbound) {
	values := message.Values
	if len(values) < 5 {
		return
	}
	var pos [4]float32
	for i := range pos {
		value, ok := finiteFloat(values[1+i])
		if !ok {
			return
		}
		pos[i] = value
	}
	pos64 := [4]float64{float64(pos[0]), float64(pos[1]), float64(pos[2]), float64(pos[3])}
	s.absorbPlayerPosition(pl, pos64)
	s.relayPlayerStop(pl, pos64) // 冲锋落位：看得到我的人收停止记录（presence.go）
	st := &pl.combat
	st.mu.Lock()
	stage := st.staged
	if stage == nil || !stage.granted {
		st.mu.Unlock()
		return
	}
	b, engage := s.rushLandingFrames(pl, st, stage.def, stage, pos)
	if b.err != nil {
		st.mu.Unlock()
		s.trace("skill %s rush landing encode failed client=%d: %v", stage.def.ID, pl.Conn1, b.err)
		return
	}
	def, target, seq := stage.def, stage.target, settleRushLanding(st, stage)
	st.mu.Unlock()
	s.sendFrames(pl, b.frames)
	s.broadcastEngagement(pl, engage)
	// 命中计划自落地起算（抓包：m19@207.777 → 判定 208.229/208.459/208.741）。
	lastHit := s.scheduleSkillHits(pl, def, rushCast(def, pos, target), def.ID, 0)
	s.scheduleFinish(pl, def, seq, true, lastHit)
	s.trace("skill %s rush landed seq=%d client=%d", def.ID, seq, pl.Conn1)
}

// rushCast 落地后的施放参数（命中计划的目标与出招位取自落地帧）。
func rushCast(def skilldata.Definition, pos [4]float32, target uint64) skillCast {
	return skillCast{skill: def.ID, x: pos[0], y: pos[1], z: pos[2], orient: pos[3],
		targetID: uint32(target), targetOwner: uint32(target >> 32), hasTarget: true}
}

// rushLandingFallback 授予后在兜底时间内未收到 m212：在玩家当前上报位就地释放（不写 bind 落点）。
func (s *Server) rushLandingFallback(pl *Player, seq int) {
	st := &pl.combat
	st.mu.Lock()
	stage := st.staged
	if stage == nil || stage.seq != seq || !stage.granted {
		st.mu.Unlock()
		return
	}
	reported := pl.roleState.Position
	pos := [4]float32{float32(reported[0]), float32(reported[1]), float32(reported[2]), float32(reported[3])}
	b, engage := s.rushLandingFrames(pl, st, stage.def, stage, pos)
	if b.err != nil {
		st.mu.Unlock()
		return
	}
	def, target, landed := stage.def, stage.target, settleRushLanding(st, stage)
	st.mu.Unlock()
	s.sendFrames(pl, b.frames)
	s.broadcastEngagement(pl, engage)
	lastHit := s.scheduleSkillHits(pl, def, rushCast(def, pos, target), def.ID, 0)
	s.scheduleFinish(pl, def, landed, true, lastHit)
	s.trace("skill %s rush landing fallback seq=%d client=%d", def.ID, landed, pl.Conn1)
}

// handleRushApproach C2S m220 冲锋接近上报 [220, x, y, z, 朝向]：位置收编
// （absorbPlayerPosition 尾部驱动进带判定）。
func (s *Server) handleRushApproach(pl *Player, message entergen.CustomInbound) {
	values := message.Values
	if len(values) < 5 {
		return
	}
	var pos [4]float64
	for i := range pos {
		value, ok := customFloat(values[1+i])
		if !ok {
			return
		}
		pos[i] = value
	}
	s.absorbPlayerPosition(pl, pos)
}

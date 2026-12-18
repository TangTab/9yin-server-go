package fssoloworld

// combathit.go 玩家技能的命中调度与结算（官服抓包逐帧定版，帧序见
// combat.go 文件头）。
//
// 命中节拍取用顺序：
//
//	① 招式表判定帧（ini/Action 产物；按 m20 下发的动作名查表）
//	② 流程包 HitTime / HitCount / LeadSepTime（NPC 的 default_normal_skill
//	   即此形：HitTime=1000）
//	③ 都没有 → 不结算（非伤害技）
//
// 分母击数（公式 HurtCount）= 计划击数。每击重新索敌（范围技以玩家当前
// 位为形状中心——2433 定案「技能期间进入范围的都要计算伤害」）。
//
// 锁序：玩家 combatState.mu → NPC npcFighter.mu；调 Lua 钩子/引擎前一律
// 放锁（脚本会经 nx_* 回到宿主取锁）。

import (
	"math"
	"math/rand/v2"
	"strconv"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/bufftrigger"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"

	"github.com/lizhanyin/9yin-server-go/internal/script"
)

// combatRoll 命中结算的随机源 [0,1)（未命中/暴击/区间掷值；测试可替换）。
var combatRoll = rand.Float64

// hitPlan 一次施放的命中计划。
type hitPlan struct {
	times   []time.Duration // 各击时刻（自施放/落地起）
	stagger []bool          // 各击的受击反应是否由服务端下发（产物 Stagger）
	action  string          // 命中动作名（命中硬直 buff buf_<动作> 用）
	hurt    int             // 分母击数（公式 HurtCount）
}

func (p hitPlan) valid() bool         { return len(p.times) > 0 }
func (p hitPlan) last() time.Duration { return p.times[len(p.times)-1] }

// staggers 第 index 击（1 基）的受击反应是否由服务端下发。
func (p hitPlan) staggers(index int) bool {
	return index >= 1 && index <= len(p.stagger) && p.stagger[index-1]
}

// skillHitPlan 命中计划：招式表判定帧 → 流程包 → 无。
func (s *Server) skillHitPlan(action string, def skilldata.Definition) hitPlan {
	if lua := s.combatLua(); lua.actions != nil && action != "" {
		if schedule, ok := lua.actions.Lookup(action); ok && len(schedule.HitsMS) > 0 {
			plan := hitPlan{hurt: len(schedule.HitsMS), stagger: schedule.Stagger, action: action}
			for _, ms := range schedule.HitsMS {
				plan.times = append(plan.times, time.Duration(ms)*time.Millisecond)
			}
			return plan
		}
	}
	if def.Flow.HitTimeMS <= 0 || def.DamageCalculate == 0 {
		return hitPlan{}
	}
	count := max(def.HitCount, 1)
	step := time.Duration(def.Flow.LeadSepTimeMS) * time.Millisecond
	if count > 1 && step <= 0 {
		step = time.Duration(def.Flow.HitTimeMS) * time.Millisecond / time.Duration(count)
	}
	plan := hitPlan{hurt: count, action: action}
	for i := 0; i < count; i++ {
		plan.times = append(plan.times, time.Duration(def.Flow.HitTimeMS)*time.Millisecond+time.Duration(i)*step)
	}
	return plan
}

// skillAction 施放时 m20 下发的动作名（招式表查表键；连招段按技能各自
// 轮转——与 planSkillCast 取 m20 动作同一计数器）。流程包没有命中动作的
// 技能回落锁定包的 HitAction（任务技能 musejuben_6/7/8/9 的逐级行没有
// Flow 列，动作在 skill_lock_data 里：CS_sl_lhq02 / CS_jz_xytf06 /
// CS_slzp_lzs07 / CS_sl_djgq06）。
func skillAction(st *combatState, def skilldata.Definition) string {
	actions := def.Flow.HitActions
	if len(actions) == 0 && def.Lock.HitAction != "" {
		actions = []string{def.Lock.HitAction}
	}
	if count := len(actions); count > 0 {
		if st.normalSteps == nil {
			st.normalSteps = map[string]int{}
		}
		action := actions[st.normalSteps[def.ID]%count]
		st.normalSteps[def.ID]++
		return action
	}
	return def.ID
}

// scheduleSkillHits 受理后登记命中计划，返回末击时刻（无计划返回 0）。
// base = 自受理到计划原点的偏移。
func (s *Server) scheduleSkillHits(pl *Player, def skilldata.Definition, cast skillCast, action string, base time.Duration) time.Duration {
	plan := s.skillHitPlan(action, def)
	if !plan.valid() {
		return 0
	}
	return s.scheduleHitPlan(pl, def, cast, plan, base)
}

// scheduleHitPlan 按命中计划登记各击（调用方已确认计划有效），返回末击时刻。
func (s *Server) scheduleHitPlan(pl *Player, def skilldata.Definition, cast skillCast, plan hitPlan, base time.Duration) time.Duration {
	if !combatEnabled() {
		return 0
	}
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	st.live.hits = 0
	if aux := s.auxByHandle(st.skillObj); aux == nil || aux.config != def.ID {
		st.skillObj = s.registerAux(&auxObject{kind: script.HelperSkill, config: def.ID, script: def.LuaScript,
			def: def, owner: playerHandle(pl), props: map[string]script.Value{}, records: map[string][][]script.Value{}}).ID
	}
	seq := st.castSeq
	for i := range plan.times {
		index := i + 1
		s.after(base+plan.times[i], func() { s.resolveSkillHit(pl, def, cast, plan, index, seq) })
	}
	return plan.last()
}

// castEndFrames 结束当前施放：清 CurSkillID；alsoTarget 时另清
// CurSkillTarget。自然收招只清 CurSkillID（抓包 217.239：CurSkillTarget
// 保持），被闪避收束时两者同清（抓包 220.371 / 226.276）。出招锁位
// （CantMove/CantParry）由收招定时器 finishCast 清。
func (s *Server) castEndFrames(pl *Player, def skilldata.Definition, sink *frameSink, alsoTarget bool) {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	active := st.curSkill == def.ID
	if !active {
		return
	}
	st.curSkill = ""
	sink.priv("CurSkillID", entergen.StringValue(""))
	if st.takeCanNoLimit() {
		sink.priv("CurSkillCanNoLimit", entergen.ByteValue(0))
	}
	if st.castAir {
		// 空中形态的施放收束补 CurIsAirSkill=0（finishCast 同序：紧跟 CurSkillID=""）。
		st.castAir = false
		sink.priv("CurIsAirSkill", entergen.ByteValue(0))
	}
	if alsoTarget {
		sink.priv("CurSkillTarget", entergen.ObjectValue(0, 0))
		st.curTarget = 0 // 「值变才发」的水印同步清零（下一次受理照常重发）
	}
	// 施放期间的自身 buff 随收招摘掉（抓包 738.115：CurSkillID="" → m169 摘
	// buf_fixed_red → BufferInfo3="" → CantBeSkillLocked=0）。
	for _, frame := range s.releaseSelfBuffLocked(pl, st) {
		sink.pri(frame, nil)
	}
}

// armCalmLocked 战斗活动刷新后排一次脱战检查（恰在最后一次活动
// playerLeaveFight 之后；调用方持 combatState.mu）。
func (s *Server) armCalmLocked(st *combatState, pl *Player, now time.Time) {
	at := now.Add(playerLeaveFight)
	if st.calmAt.Equal(at) {
		return
	}
	st.calmAt = at
	s.after(playerLeaveFight, func() { s.playerCalm(pl) })
}

// resolveSkillHit 第 index 击（1 基）。帧序（抓包 208.229 / 357.896 /
// 730.436 / 挑战包 442.392）：
//
//	[首击] 技能行 CurTargetCount=目标数（玩家 + NPC）→
//	       玩家目标（pvp.go hitPlayer，帧直接进主汇，排在 NPC 之前）→
//	       各 NPC 目标：攻击者 FP → SP → [首次交手：NPC.LogicState=1 → 关系行
//	       加行 → 玩家 LogicState=1 → m24 37] → 关系行刷新 → m24 17 →
//	       [受击动作 m18] → [m24 10 / MaxHits] → [m24 40]（击杀另见 hitNPC）→
//	[末击] 收招
//	m205[攻击者,技能,全部目标…]（玩家排在 NPC 前面：官服范围技 3011.322）→
//	非致死 NPC 的掉血 0x2D[HPRatio, HitHPRatio]（npcHurtAllProps）→
//	生存值 0x2D（攻方与受击的玩家；官服在 m205 之后 ~0.3s）
//
// 单目标的帧序细节在 hitNPC / hitPlayer；NPC 目标先入各自的子汇，命中确定后按上
// 次序合并。玩家目标闪避也算有效（施放不收束、进 m205：官服 tjj07 七拍全被闪、招
// 没断）；只有 NPC 目标、且全闪 / 已死亡才收束（抓包 220.371 / 226.276）。
func (s *Server) resolveSkillHit(pl *Player, def skilldata.Definition, cast skillCast, plan hitPlan, index, seq int) {
	st := &pl.combat
	st.mu.Lock()
	active := st.castSeq == seq && st.curSkill == def.ID
	s.ensureLiveLocked(st, pl)
	skillObj := st.skillObj
	st.mu.Unlock()
	if !active || pl.State != PlOnline {
		return
	}
	lua := s.combatLua()
	// 技能脚本钩子：命中之前（返回 0 = 不再结算）。
	if hook := lua.vm.Function(def.LuaScript, "skill_before_hit"); hook != nil {
		out, err := hook.Call(script.Ref(playerHandle(pl)),
			script.Ref(script.Handle{Kind: script.KindHelper, Helper: script.HelperSkill, ID: skillObj}))
		if err == nil && len(out) > 0 && out[0].Number() == 0 {
			return
		}
	}
	if stanceIsSelf(def) {
		// 自身架招没有打击目标，不进命中结算：只在末拍给自己挂架招 buff 后收招（stance.go）。
		// EffectType=3 里要选目标 / 锁定技的是格挡反击的打击技，照常走下面的命中结算。
		if index == len(plan.times) {
			sink := s.sinkFor(pl)
			s.stanceFrame(pl, def, sink)
			sink.flush()
		}
		return
	}
	if s.landsOnSelf(def, cast) {
		// 以自己为目标的非伤害普技（三环套月 / 天马行空这一类）：不索敌，末拍落在自己身上
		// （selfland.go）。受理时已按同一判定排好节拍，招式表没有判定节拍的按 500ms 兜底。
		if index == len(plan.times) {
			sink := s.sinkFor(pl)
			s.selfLandFrame(pl, def, sink)
			sink.flush()
		}
		return
	}

	players := s.skillPlayerTargets(pl, def, cast)
	targets := s.skillTargetsLimit(pl, def, cast, hitRoom(def, len(players)))
	sink := s.sinkFor(pl)
	stagger := plan.staggers(index)
	if index == 1 {
		view, row := skillView(pl, def)
		count := int32(len(players) + len(targets))
		// 记下这一行此刻下发的值（自身落点按它判 CurTargetCount 要不要发，selfland.go）；本分支
		// 照旧每次首击都发——官服是值变才发（队伍.pcapng A 线 31 帧），差一帧冗余，另案。
		st.mu.Lock()
		if st.tgtCount == nil {
			st.tgtCount = map[string]int32{}
		}
		st.tgtCount[def.ID] = count
		st.mu.Unlock()
		sink.pri(entergen.ObjectPropertyFrame(view, row, 1, []entergen.IndexedProperty{
			entergen.NamedProperty("CurTargetCount", entergen.Int32Value(count))}))
	}
	// 玩家目标：帧直接进主汇（排在 NPC 目标之前）；after 收帧汇冲掉之后才能做的事
	//（松架 / 摘 buff / 自动起身）。
	// 命中附带的受控（control.go）：这一击的受控行查一次（按出招人的等级），各目标共用。
	at := hitBeat{index, len(plan.times)}
	control := s.controlAt(def.ID, castSkillLevel(pl, def.ID), at, pl)
	var after []func()
	var struck []*Player
	for _, victim := range players {
		if s.hitPlayer(pl, def, victim, plan.hurt, len(players)+len(targets), skillObj, stagger, control, at, sink, &after) {
			struck = append(struck, victim)
		}
	}
	type landing struct {
		f      *npcFighter
		sink   *frameSink
		killed bool
	}
	var hit []landing
	for _, f := range targets {
		sub := s.sinkFor(pl)
		if landed, killed := s.hitNPC(pl, def, f, plan.hurt, len(players)+len(targets), skillObj, stagger, control, at, sub); landed {
			hit = append(hit, landing{f: f, sink: sub, killed: killed})
		} else {
			sink.absorb(sub) // 闪避等帧原位保留
		}
	}
	if len(hit) == 0 && len(struck) == 0 {
		// 本击无有效命中（目标闪避/已死亡）：非 NoLimit 招施放就此收束，CurSkillID
		// 与 CurSkillTarget 同清（抓包 220.371 / 226.276）；没带目标的招只清
		// CurSkillID（官服 B 线 3153.199：站在休克的人旁边空放范围技，3153.575
		// 只有 CurSkillID=""）。
		// NoLimit（可移动）招不提前收束（用户 2026-12-15 裁决「空放也锁」；官服
		// tjj07 七拍全被闪、招没断——pvp.go）：空放/被闪都撑到收招定时器，客户端
		// 动画期间 canNoLimit 一直在，格挡闸全程有效。空拍也不发下面的 m205 命中
		// 簇——官服 m205 全部带目标段，零目标形态没有样本，不造新方言。
		if !def.NoLimit {
			// 以自己为目标的招没有目标也清 CurSkillTarget（官服自身目标技收招一律清：队伍
			// 1295.194 / 3036.350 / 3044.395）。
			s.castEndFrames(pl, def, sink, cast.hasTarget || selfAimCast(def, cast))
		}
		sink.flush()
		for _, run := range after {
			run()
		}
		return
	}
	for _, item := range hit {
		sink.absorb(item.sink)
	}
	values := []entergen.CustomValue{sink.playerObject(), entergen.CustomString(def.ID)}
	for _, victim := range struck {
		values = append(values, playerValue(victim))
	}
	var killed []*npcFighter
	for _, item := range hit {
		values = append(values, sink.npcValue(item.f))
		if item.killed {
			killed = append(killed, item.f)
		}
	}
	sink.pubCustom(205, values...)
	sink.npcDeathAllProps(killed)
	// 非致死目标的掉血帧（官服完整引导-女 #6227：m205 之后 [目标: HPRatio, HitHPRatio]）。
	wounded := make([]*npcFighter, 0, len(hit))
	for _, item := range hit {
		if !item.killed {
			wounded = append(wounded, item.f)
		}
	}
	sink.npcHurtAllProps(wounded)
	// 生存值 0x2D：攻方与受击的玩家变了的那几项给对端（peermirror.go；机器人有自己的
	// 属性镜像）。
	s.vitalsMirror(pl, sink)
	for _, victim := range struck {
		s.vitalsMirror(victim, sink)
	}

	// 末击：收招（抓包 208.741：CurSkillID="" → [m169 挂 buff] →
	// CurSkillTarget=None → m189；非锁定技只清 CurSkillID）。
	if index == len(plan.times) {
		s.castEndFrames(pl, def, sink, false)
		if def.Script == skilldata.ScriptLock {
			var landed []*npcFighter
			for _, item := range hit {
				landed = append(landed, item.f)
			}
			s.emitLockBuff(sink, pl, def, landed)
			markSkillTarget(pl, 0)
			sink.priv("CurSkillTarget", entergen.ObjectValue(0, 0))
			sink.pubCustom(189, sink.playerObject())
		}
	}
	// 主动释放非锁定技打中存活目标且玩家当前未选中任何目标时，自动选中首个被命中的存活目标。
	if def.Script != skilldata.ScriptLock && !cast.hasTarget {
		for _, item := range hit {
			if !item.killed && !item.f.isDead() {
				s.autoSelectCombatTarget(pl, item.f, sink)
				break
			}
		}
	}
	sink.flush()
	for _, run := range after {
		run()
	}
}

// absorb 并入另一帧汇的帧与广播主体（保持次序）。
func (k *frameSink) absorb(other *frameSink) {
	k.frames = append(k.frames, other.frames...)
	for _, f := range other.subjects {
		k.subject(f)
	}
	other.frames = nil
}

// skillView 技能行视图对象（官服：View40 行 = 技能在 roleState.Skills 的
// 0 基下标 + 1；不在 View40 的普攻族落 View41 行 1——抓包 zs_normal_00）。
func skillView(pl *Player, def skilldata.Definition) (view, row uint32) {
	for i, learned := range pl.roleState.Skills {
		if learned.ConfigID == def.ID {
			return 40, uint32(i + 1)
		}
	}
	return 41, 1
}

// fighterBySpawn 场景内一条摆放的战斗体（对象号 + own 校验）。
func (s *Server) fighterBySpawn(scene string, key uint64) *npcFighter {
	spawn, ok := s.findNPCSpawn(scene, uint32(key))
	if !ok || spawn.OwnerID != uint32(key>>32) || !attackable(spawn) {
		return nil
	}
	return s.fighterFor(scene, spawn)
}

// skillTargets 本击的 NPC 结算目标：单体技取 m211 目标；范围技以玩家当前位
// 为中心按作用范围包（HitShape）与高度差重索敌，上限 HitCount。
func (s *Server) skillTargets(pl *Player, def skilldata.Definition, cast skillCast) []*npcFighter {
	room := -1
	if def.HitCount > 0 {
		room = def.HitCount
	}
	return s.skillTargetsLimit(pl, def, cast, room)
}

// skillTargetsLimit 同 skillTargets；范围技的 NPC 名额由 room 定（-1 不限——pvp.go
// hitRoom：人数上限先紧着玩家目标，余下的给 NPC）。
func (s *Server) skillTargetsLimit(pl *Player, def skilldata.Definition, cast skillCast, room int) []*npcFighter {
	pl.npcMu.Lock()
	scene := pl.npcScene
	pl.npcMu.Unlock()
	if scene == "" {
		return nil
	}
	if def.HitShape.Kind == 0 {
		if !cast.hasTarget {
			return nil
		}
		if f := s.fighterBySpawn(scene, cast.targetKey()); f != nil && !f.isDead() {
			return []*npcFighter{f}
		}
		return nil
	}
	origin := pl.roleState.Position
	var out []*npcFighter
	// 摆放表 + 本人生成的运行时对象（GM 训练木桩）一并索敌（gmdummy.go）。
	// 先按位置筛、命中才建战斗体：fighterFor 会为每条可打摆放懒建战斗体，
	// 几千只怪进场后第一次范围技会全建出来（monster.go targetPos）。
	catalog := s.sceneNPCCatalog(scene)
	for _, spawn := range s.skillTargetSpawns(pl, scene) {
		if !attackable(spawn) {
			continue
		}
		pos, dead := catalog.targetPos(spawn)
		if dead || !inShape(def, origin, pos) {
			continue
		}
		out = append(out, s.fighterFor(scene, spawn))
		if room >= 0 && len(out) >= room {
			break
		}
	}
	return out
}

// inShape 目标是否落在技能作用范围内（attack_hitshape：1 圆 / 3 扇形 /
// 4 矩形；高度差上限 HeightDiff）。
func inShape(def skilldata.Definition, origin, target [4]float64) bool {
	if def.HeightDiff > 0 && math.Abs(origin[1]-target[1]) > def.HeightDiff {
		return false
	}
	dx, dz := target[0]-origin[0], target[2]-origin[2]
	shape := def.HitShape
	switch shape.Kind {
	case 1:
		d := math.Hypot(dx, dz)
		return d >= shape.Para1 && d <= shape.Para2
	case 3, 4:
		// 朝向约定 atan2(dx, dz)：前向 (sin, cos)、右向 (cos, -sin)。
		sin, cos := math.Sin(float64(origin[3])), math.Cos(float64(origin[3]))
		forward, side := dx*sin+dz*cos, dx*cos-dz*sin
		if shape.Kind == 3 {
			if math.Hypot(dx, dz) > shape.Para2 {
				return false
			}
			half := shape.Para1 * 0.5 * math.Pi / 180
			return math.Abs(math.Atan2(side, forward)) <= half
		}
		return forward >= 0 && forward <= shape.Para2 && math.Abs(side) <= shape.Para1*0.5
	}
	return math.Hypot(dx, dz) <= shape.Para2
}

// hitNPC 对一个 NPC 结算一击；返回 (有效命中, 本击致死)（闪避/已死亡为假）。
// stagger = 本拍判定帧不带受击者动画（受击反应由服务端下发，见 combatreact.go）。
// control / pos = 这一击命中的受控行与它在招里的位置（control.go）。
//
// 单个目标的帧序（抓包 357.896 非致死 / 358.469 击杀 / 730.436 多目标）：
//
//	攻击者 FP → SP（每受击目标一对 +2）→
//	[首次交手：NPC.LogicState=1 → 关系行加行 → 玩家 LogicState=1 → m24 37] →
//	关系行刷新 → m24 17 →
//	非致死  [受击动作 m18 hurt_half] → [m24 10 / MaxHits] → [m24 40 特效]
//	击杀    摘 buff → 关系行删 → m24 29 → m18 hurt_half → [m24 10 / MaxHits]
//	        → [m24 40] → [m24 13]
//
// 锁定技的首次交手三件套已在受理簇里发过（combatcore.go lockEngageLocked），
// 首击只剩关系行刷新；m24 37 只跟真正的首次交手。
func (s *Server) hitNPC(pl *Player, def skilldata.Definition, f *npcFighter, hurt, count int, skillObj uint64, stagger bool,
	control *castControl, pos hitBeat, sink *frameSink) (bool, bool) {
	st := &pl.combat
	key := uint64(f.spawn.ObjectID) | uint64(f.spawn.OwnerID)<<32
	now := combatNow()
	st.mu.Lock()
	f.mu.Lock()
	if f.dead {
		f.mu.Unlock()
		st.mu.Unlock()
		return false, false
	}
	first := f.logic != logicFighting
	// 锁定技受理时已登记交手（lockEngageLocked）：这是首次命中——还手决策与
	// 只发首次的受击帧照常按首次交手算，交手三件套已在受理簇发过、这里不重发。
	debut := first || f.wakeDue
	f.wakeDue = false
	if first {
		f.logic = logicFighting
		if !f.heldLocked() {
			f.target = persistKey(pl.Conn1, pl.Conn2) // 延时指令在身的只进战斗态，不把玩家当对手
		}
	}
	f.fightAt = now
	f.hurtBy[persistKey(pl.Conn1, pl.Conn2)] = true // 近期攻击者（NPC 补刀时的击杀归属，npcduel.go）
	f.mu.Unlock()
	s.ensureLiveLocked(st, pl)
	entered := noteFightLocked(st, now)
	row := relationIndex(st.live.relations, key)
	added := row < 0
	if added {
		st.live.relations = append(st.live.relations, fightRelation{target: key, at: now})
		row = len(st.live.relations) - 1
	} else {
		// 交上手了：发现关系转普通关系（npcduel.go npcFoundPlayer）。
		st.live.relations[row].at, st.live.relations[row].found = now, false
	}
	s.armCalmLocked(st, pl, now)
	st.mu.Unlock()
	if debut {
		s.npcReact(f)
	}

	targetName := f.spawn.ConfigID
	result := s.rollHit(pl, def, f, hurt, count, skillObj)
	result = botPinDamage(pl, result) // AI 玩家 dmg=：每击固定伤害，只换数值（botconfig.go）
	// 新手副本里的暗器普攻：每击固定伤害（guidedart.go）。
	pin := guideDartPin(pl, def)
	if pin > 0 && !result.Miss {
		result.Damage = pin
	}
	if result.Miss {
		st.mu.Lock()
		comboMissLocked(&st.live)
		st.mu.Unlock()
		// 未命中不计得怒、不留连击；交手帧照发（被闪避也结仇）。
		sink.engageFrames(f, first, entered, added, row, key, now)
		// 闪避：抓包 226.276（锁定技另配 <技能>_dodge 动作、m707[14]）。
		sink.pubCustom(24, sink.npcValue(f), entergen.CustomInt(7), entergen.CustomInt(1),
			sink.playerObject(), entergen.CustomString(def.ID), entergen.CustomString(targetName),
			entergen.CustomString(pl.Name), entergen.CustomInt(100))
		if def.Script == skilldata.ScriptLock {
			dodge := def.Lock.DodgeAction
			if dodge == "" {
				dodge = def.ID + "_dodge"
			}
			sink.pubCustom(20, sink.npcValue(f), entergen.CustomString(dodge), sink.playerObject())
			sink.custom(707, entergen.CustomInt(useSkillResultDodged))
		}
		return false, false
	}

	spec := hitSpecOf(def.ID)
	dealt := int(result.Damage)
	var shown int // m24 17 记的伤害：缺省同实际掉血（固定伤害的暗器记配置值，见下）
	f.mu.Lock()
	if f.dead {
		f.mu.Unlock()
		if added {
			st.mu.Lock()
			if idx := relationIndex(st.live.relations, key); idx >= 0 {
				st.live.relations = append(st.live.relations[:idx], st.live.relations[idx+1:]...)
			}
			st.mu.Unlock()
		}
		return false, false
	}
	dealt = min(dealt, f.hp)
	if pin > 0 {
		// 固定伤害的暗器：m24 17 记配置值，不按剩余血截（官服这一帧记的也是公式值：一镖打死
		// 46 血的护院、帧里是 6）；别的命中照旧记实际掉血。
		shown = int(pin)
	} else {
		shown = dealt
	}
	f.hp -= dealt
	killed := f.hp <= 0
	var clearState, wasCasting bool
	if killed {
		clearState, wasCasting = killNpcLocked(f, now)
	} else {
		f.noteHurtLocked(dealt) // 淤血线（掉血帧在 m205 之后发：resolveSkillHit / skillflash.go channelWave）
	}
	f.mu.Unlock()
	var removals [][]byte
	if killed {
		removals = s.stripNpcBuffs(f)
	}
	st.mu.Lock()
	st.live.hits++
	record := comboHitLocked(&st.live, now)
	// 得怒/战意按受击目标计：一拍打几个目标就几对（女号包 730.436 一拍五
	// 目标五对；挑战包 77.273 双杀两对）。
	s.gainSPLocked(st, hitSPGain, sink)
	delRow := -1
	if killed {
		if row := relationIndex(st.live.relations, key); row >= 0 {
			delRow = row
			st.live.relations = append(st.live.relations[:row], st.live.relations[row+1:]...)
		}
	}
	st.mu.Unlock()
	sink.engageFrames(f, first, entered, added, row, key, now)
	sink.subject(f)
	// m24 17 的第 5 值是技能静态包的 DamageType（五个抓包 36 个技能逐一吻合：
	// 锦衣 hyjf 系 = 2、逍遥 / 清风 = 3、外功 = 0）；第 4 值官服偶有非零
	//（挑战包 hyjf08 的 204 / 598），语义未定，恒 0。
	sink.pubCustom(24, sink.npcValue(f), entergen.CustomInt(17), entergen.CustomInt(int32(shown)),
		entergen.CustomInt(0), entergen.CustomInt(int32(def.DamageType)), entergen.CustomString(def.ID),
		entergen.CustomString(string(def.Script)), entergen.CustomString(targetName),
		entergen.CustomString(pl.Name), entergen.CustomInt(int32(btoi(result.Crit))))
	for _, frame := range removals {
		sink.pub(frame, nil)
	}
	if delRow >= 0 {
		sink.relationDel(uint16(delRow))
	}
	if killed {
		sink.npcDeathClearFrames(f, clearState, wasCasting)
		sink.pubCustom(24, sink.npcValue(f), entergen.CustomInt(29), sink.playerObject(),
			entergen.CustomString(targetName), entergen.CustomString(pl.Name))
		// 受击动作由技能自己的帧序先行下发的（闪击通道波，skillflash.go）这里
		// 不再补发。
		if !spec.hurtSent {
			sink.pubCustom(18, sink.npcValue(f), entergen.CustomString("hurt_half"), entergen.CustomInt(0), sink.playerObject())
		}
	} else if stagger && !(spec.firstOnly && !debut) {
		// 受击动作：首次交手必发（把 NPC 从出生姿态里拉出来）；其余按技能
		// 事件包——每击发，或只靠 m24 40 的受击特效。
		sink.pubCustom(18, sink.npcValue(f), entergen.CustomString("hurt_half"), entergen.CustomInt(0), sink.playerObject())
	}
	st.mu.Lock()
	sink.comboFrames(&st.live, record)
	st.mu.Unlock()
	if !killed {
		// 命中附带的受控（control.go）：载体 buff → State → 打断 → 首击的命中硬直 buff → 位移。
		s.applyHitControl(sink, npcVictim(f), control, playerHandle(pl), pl, pl.roleState.Position, playerValue(pl), pos, false)
	}
	if stagger && spec.effect != "" {
		sink.pubCustom(24, sink.npcValue(f), entergen.CustomInt(40),
			entergen.CustomString(spec.effect), sink.playerObject())
	}
	if killed {
		if spec.deathMark {
			sink.pubCustom(24, sink.npcValue(f), entergen.CustomInt(13))
		}
		// 兵录：击杀按手持武器行记一次进度（升级即 0x13 原位写，binglu.go）。
		s.bingluKillProgress(pl, sink)
		s.afterNpcDeath(f, pl)
		s.taskKillProgress(pl, f, sink) // 任务杀怪步记进度（taskobjective.go）
	}
	// 事件触发（bufftrigger.go）：攻方的 hit，帧排在本击的命中簇之后；目标已死的不再给它挂状态。
	other := npcHandle(f)
	if killed {
		other = script.NullHandle
	}
	s.fireTriggers(sink, triggerEvent{event: bufftrigger.EventHit, owner: pl, other: other, skill: def.ID,
		dealt: dealt, crit: result.Crit, dmg: def.DamageType})
	if hook := s.combatLua().vm.Function(def.LuaScript, "skill_after_hit"); hook != nil {
		hook.Call(script.Ref(playerHandle(pl)),
			script.Ref(script.Handle{Kind: script.KindHelper, Helper: script.HelperSkill, ID: skillObj}),
			script.Ref(npcHandle(f)))
	}
	return true, killed
}

// rollHit 对 NPC 一次命中的结算：组好求值输入后与玩家目标共用 rollHitOn。
func (s *Server) rollHit(pl *Player, def skilldata.Definition, f *npcFighter, hurt, count int, skillObj uint64) script.HitResult {
	ctx := s.hitContext(playerCombatProps(pl, s), f.combatProps(), hurt, count,
		math.Hypot(pl.roleState.Position[0]-f.pos[0], pl.roleState.Position[2]-f.pos[2]), false)
	return s.rollHitOn(s.combatLua(), pl, def, skillObj, npcHandle(f), ctx, hurt)
}

// rollHitOn 一次命中对任意目标的结算（NPC 与玩家同一条：pvp.go hitPlayer 也走这里）：
// 技能脚本 get_damage（返回 5 系伤害）优先，否则伤害计算包 × 公式引擎（Lua），
// 引擎回退时走 Go 面板×倍率。调用方不持任何战斗锁（要调脚本）。
func (s *Server) rollHitOn(lua *combatLua, pl *Player, def skilldata.Definition, skillObj uint64, target script.Handle,
	ctx script.HitContext, hurt int) script.HitResult {
	// 兵录「增加伤害」：整招总量按段数分摊，防御后平加、不吃暴伤；一击只加一次（伤害
	// 计算行有多条时不能每条都加）。娃娃位（攻方 <系>FinalDamageAdd − 守方 <系>FinalDamageReduce，
	// 不为负）同为整招总量，同样分摊、同位平加；伤害系跟伤害计算行走（hitDamageSchool）。
	var entries []skilldata.DamageEntry
	if def.DamageCalculate != 0 && lua.skills != nil {
		entries = lua.skills.DamageCalculate(def.DamageCalculate)
	}
	binglu := s.bingluPerHit(pl, hurt)
	dollAdd, dollReduce := dollPerHit(ctx.Attacker, ctx.Target, hurt, hitDamageSchool(def, entries))
	if hook := lua.vm.Function(def.LuaScript, "get_damage"); hook != nil {
		if out, err := hook.Call(script.Ref(playerHandle(pl)),
			script.Ref(script.Handle{Kind: script.KindHelper, Helper: script.HelperSkill, ID: skillObj}),
			script.Ref(target)); err == nil && len(out) >= 5 {
			raw := 0.0
			for _, v := range out[:5] {
				raw += v.Number()
			}
			s.applySkillBonus(&ctx, pl, def, def.DamageType)
			ctx.PostDefenseAdd, ctx.DollAdd, ctx.DollReduce = binglu, dollAdd, dollReduce
			return lua.engine.Settle(ctx, raw)
		}
	}
	if def.DamageCalculate == 0 || lua.skills == nil {
		return script.HitResult{}
	}
	total, crit, fallback := 0.0, false, false
	// 招架（受击方在招架中，pvp.go hitPlayer）：引擎逐行判，聚合后要原样带回——此前
	// 这里把 Parried 丢了，玩家目标挨的招架击走成了普通命中。
	parried := ctx.Parrying
	var last skilldata.DamageEntry
	for _, entry := range entries {
		last = entry
		ctx.FormulaID, ctx.Params = entry.Formula, entry.Args
		applyDamageType(&ctx, entry.DamageType)
		s.applySkillBonus(&ctx, pl, def, entry.DamageType)
		result := lua.engine.CalcHit(ctx)
		if result.Fallback {
			fallback = true
			continue
		}
		if result.Miss {
			return result
		}
		total += result.Damage
		crit, parried = crit || result.Crit, parried || result.Parried
	}
	if fallback {
		// 引擎回退的那几行是没吃招架的面板值：招架只乘在它们身上（上面逐行的已乘过）。
		legacy := legacyDamage(ctx.Attacker, last, hurt)
		if parried {
			legacy = math.Max(1, math.Floor(legacy*parryPenetration))
		}
		total += legacy
	}
	// 娃娃位与兵录一样在行循环之后只加一次：取差、不为负（与 Lua settle 的
	// max(0, doll_add − doll_reduce) 同口径）。招架是结算管线的最末一步（Lua settle：
	// 平加之后才乘穿透比），这两处平加同样吃招架。
	adds := binglu + math.Max(0, dollAdd-dollReduce)
	if parried {
		adds = math.Floor(adds * parryPenetration)
	}
	return script.HitResult{Damage: total + adds, Parried: parried, Crit: crit}
}

// hitContext 组装每击求值输入（随机数宿主预掷）。对抗值先按外功系预选，按伤害
// 计算行的伤害系再换（applyDamageType）。
func (s *Server) hitContext(attacker, target map[string]float64, hurt, count int, distance float64, parrying bool) script.HitContext {
	ctx := script.HitContext{HurtCount: hurt, TargetCount: count, Attacker: attacker, Target: target,
		Distance: distance, Parrying: parrying}
	applyDamageSchool(&ctx, attacker, target, 0)
	for i := 0; i < 8; i++ {
		ctx.Rand = append(ctx.Rand, combatRoll())
	}
	if level := attacker["Level"]; level > 0 {
		ctx.SkillLevel = int(level)
	}
	return ctx
}

// damageSchool 一个伤害系在面板上的属性名族（设计书 §3.6.1）：命中 / 暴击值、防御、
// 破防（忽视）、爆伤加成、命中率 / 暴击率加成。下标是 damage_calculate 行的伤害系
// （skilldata.damageTypeCodes：0 外功、1 刚、2 柔、3 阴、4 阳）。
type damageSchool struct {
	hit, va         string // 命中值 / 暴击值（X＋XAdd 两位）
	def, pierce     string // 防御（两位）/ 破防（只有加成位）
	vaDamage        string // 爆伤加成（只有加成位；百分比）
	hitProb, vaProb string // 命中率加成 / 暴击率加成（只有加成位；百分比）
	mul             string // 伤害倍率（X＋XAdd 两位，基值 1.0）
	flat            string // skillpack 招式行的「每击伤害」参数名（与面板的外功 / 内功伤害同名，但只从招式行取——面板位没有官服样本）
	final           string // 娃娃位的前缀：<系>FinalDamageAdd / <系>FinalDamageReduce（整招总量）
}

var damageSchools = [...]damageSchool{
	{"PhyHit", "PhyVa", "PhyDef", "AIPhyDefAdd", "PhyVaDamageAdd", "PhyHitProbAdd", "PhyVaProbAdd", "PhyDamageMul", "PhyDamageAdd", "Phy"},
	{"MagicHit", "MagicVa", "StiDef", "AIStiDefAdd", "MagicVaDamageAdd", "MagicHitProbAdd", "MagicVaProbAdd", "StiDamageMul", "StiDamageAdd", "Sti"},
	{"MagicHit", "MagicVa", "JujDef", "AIJujDefAdd", "MagicVaDamageAdd", "MagicHitProbAdd", "MagicVaProbAdd", "JujDamageMul", "JujDamageAdd", "Juj"},
	{"MagicHit", "MagicVa", "NegDef", "AINegDefAdd", "MagicVaDamageAdd", "MagicHitProbAdd", "MagicVaProbAdd", "NegDamageMul", "NegDamageAdd", "Neg"},
	{"MagicHit", "MagicVa", "MasDef", "AIMasDefAdd", "MagicVaDamageAdd", "MagicHitProbAdd", "MagicVaProbAdd", "MasDamageMul", "MasDamageAdd", "Mas"},
}

// armorPiercePerPoint 1 点破防忽视多少点防御（攻略 §九：1:10——100 破防忽视 1000 外防）。
var armorPiercePerPoint = rule.Float("FightAttribute", "ArmorPiercePerPoint", "Value", 10, "1 点破防忽视多少点外防（攻略 1:10）")

// panelTotal 面板上某属性的总量：X 位＋XAdd 位（面板 map 的键是位名；没有加成位的
// 名字只有它自己）。
func panelTotal(props map[string]float64, name string) float64 {
	return props[name] + props[name+"Add"]
}

// applyDamageSchool 按伤害系预选对抗值与结算管线的外部加成（M5）。内功系（刚 / 柔 /
// 阴 / 阳）的分系防御面板上没有时回落通用内防 MagicDef（NPC 战斗行只有通用内防）。
// 比例类属性在面板上是百分数（5＝5%），这里换成小数。
func applyDamageSchool(ctx *script.HitContext, attacker, target map[string]float64, damageType int) {
	if damageType < 0 || damageType >= len(damageSchools) {
		damageType = 0
	}
	school := damageSchools[damageType]
	ctx.Accuracy = panelTotal(attacker, school.hit)
	ctx.CritValue = panelTotal(attacker, school.va)
	ctx.Defense = panelTotal(target, school.def)
	if damageType != 0 && ctx.Defense == 0 {
		ctx.Defense = panelTotal(target, "MagicDef")
	}
	ctx.Evasion = panelTotal(target, "Dodge")
	ctx.Resilience = panelTotal(target, "VaDef")
	ctx.HitBonus = attacker[school.hitProb] / 100
	ctx.DodgeBonus = target["DodgeProbAdd"] / 100
	ctx.CritBonus = attacker[school.vaProb] / 100
	ctx.CritReduction = target["VaDefProbAdd"] / 100
	ctx.CritDamageBonus = attacker[school.vaDamage] / 100
	ctx.CritDamageReduction = target["VaDamageDefAdd"] / 100
	ctx.Pierce = attacker[school.pierce] * armorPiercePerPoint
	// 伤害倍率：面板两位之和（倍率槽基值 1.0）；面板上没有这一位时按 1 计。
	ctx.DamageMul = panelTotal(attacker, school.mul)
	if ctx.DamageMul == 0 {
		ctx.DamageMul = 1
	}
}

// applyDamageType 按伤害系（外功/刚柔阴阳）换对抗值。
func applyDamageType(ctx *script.HitContext, damageType int) {
	applyDamageSchool(ctx, ctx.Attacker, ctx.Target, damageType)
}

// playerCombatProps 玩家战斗属性视图：登录面板数值 + 运行态生存值。
func playerCombatProps(pl *Player, s *Server) map[string]float64 {
	panel := s.playerPanel(pl)
	props := make(map[string]float64, len(panel)+6)
	for name, value := range panel {
		props[name] = value
	}
	st := &pl.combat
	st.mu.Lock()
	s.ensureLiveLocked(st, pl)
	props["HP"], props["MaxHP"] = float64(st.live.hp), float64(st.live.maxHP)
	props["MP"], props["MaxMP"] = float64(st.mp), float64(playerMaxMP(pl))
	props["SP"], props["MaxSP"] = float64(st.live.sp), float64(st.live.maxSP)
	st.mu.Unlock()
	return props
}

// legacyDamage 引擎回退面：基值 + 面板攻击区间×倍率，除以击数，保底 1。
func legacyDamage(props map[string]float64, entry skilldata.DamageEntry, hurt int) float64 {
	base, _ := strconv.ParseFloat(strings.TrimSpace(first(entry.Args)), 64)
	ratio := 1.0
	if len(entry.Args) > 1 {
		if value, err := strconv.ParseFloat(strings.TrimSpace(entry.Args[1]), 64); err == nil && value > 0 {
			ratio = value
		}
	}
	raw := base + ratio*(props["MinMeleeDamage"]+props["MaxMeleeDamage"])*0.15
	if hurt > 0 {
		raw /= float64(hurt)
	}
	return math.Max(1, math.Floor(raw))
}

func first(args []string) string {
	if len(args) > 0 {
		return args[0]
	}
	return ""
}

// emitLockBuff 锁定技末击给目标挂 buf_<技能>（抓包 208.741 的 m169：
// 到期 = 现在 + LifeTime，末位 = Category）。
func (s *Server) emitLockBuff(sink *frameSink, pl *Player, def skilldata.Definition, targets []*npcFighter) {
	lua := s.combatLua()
	if lua.skills == nil {
		return
	}
	buffID := "buf_" + def.ID
	if !lua.skills.BuffExists(buffID) {
		return
	}
	buff, err := lua.skills.Buff(buffID, def.Level)
	if err != nil || buff.LifeTimeMS <= 0 {
		return
	}
	if !rollBuffRatio(buff.EffectRatio) {
		return
	}
	for _, f := range targets {
		if f.isDead() {
			continue
		}
		debuff := combatBuff{id: buff.ID, level: def.Level, category: buff.Category,
			lua: buff.LuaScript, caster: playerHandle(pl), casterName: pl.Name}
		buffStaticOf(&debuff, buff)
		_, m169, _ := s.addBuff(npcHandle(f), debuff,
			time.Duration(buff.LifeTimeMS)*time.Millisecond, buff.EffectType, buff.EffectTimerMS, nil,
			s.combatLua().vm)
		sink.pub(m169, nil)
	}
}

// gainSPLocked 攻击者得怒/战意：FP → SP 成对 +（抓包帧序 FP 先于 SP；
// 调用方持 combatState.mu）。
func (s *Server) gainSPLocked(st *combatState, gain int, sink *frameSink) {
	live := &st.live
	if live.fp < live.maxSP {
		live.fp = min(live.fp+gain, live.maxSP)
		sink.priv("FP", entergen.Int32Value(int32(live.fp)))
	}
	if live.sp < live.maxSP {
		live.sp = min(live.sp+gain, live.maxSP)
		sink.priv("SP", entergen.Int32Value(int32(live.sp)))
	}
}

func (f *npcFighter) isDead() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.dead
}

func relationIndex(rows []fightRelation, target uint64) int {
	for i, row := range rows {
		if row.target == target {
			return i
		}
	}
	return -1
}

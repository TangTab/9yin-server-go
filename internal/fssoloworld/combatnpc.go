package fssoloworld

// combatnpc.go NPC 战斗 AI：仇恨 → 追击 → 起手 → 命中玩家 → 脱战回归；
// 尸体移除与重生。
//
// 官服抓包（女号包 196~232s）：
//
//	发现目标  NPC.LogicState=1 → 玩家关系行加行 → 玩家.LogicState=1 →
//	          m24[npc,37,"npc_foundplayer"]
//	追击      NPC.State="run"＋0x21 移动记录（目的地＋速度，客户端自己走；npcpursuit.go）
//	起手      NPC.CurSkillID=技能 → CurSkillTarget=玩家 → [0x1F] →
//	          m20[npc,动作,玩家,0,0.0]（动作 = 流程包 HitAction 轮转）
//	命中      m24[玩家,17,伤害,0,0,技能,"SkillNormal",玩家名,NPC名,0]
//	          → 玩家 HitHPRatio/HitHP → m205[npc,技能,玩家] → 收招
//	          （NPC.CurSkillID="" → CurSkillTarget=None → m189[npc]）
//	招架      m24[玩家,8,1,npc,技能,玩家名,NPC名] → 招架耐力 −5、怒 +2（用户裁决，官服帧 +4） →
//	          穿透伤害照走 m24 17
//	闪避      玩家 LastAttackerNpc/LastDodge → m24[玩家,7,1,npc,技能,…,100]
//	脱战      NPC.LogicState=0
//
// NPC 的 HP 不以属性帧下发，起手周期 npcAttackPeriod。

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/bufftrigger"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"

	"github.com/lizhanyin/9yin-server-go/internal/script"
)

// npcSkillRef NPC 可用的一个技能（战斗行技能列联查后的定义 + 起手动作）。
type npcSkillRef struct {
	def    skilldata.Definition
	action string
}

// npcSkills NPC 的技能表：战斗行 SkillID1..8（静态包号 → ConfigID）按
// SkillLevelN 取定义；全缺回落 default_normal_skill。
func (s *Server) npcSkills(f *npcFighter) []npcSkillRef {
	if f.skills != nil {
		return f.skills
	}
	lua := s.combatLua()
	var refs []npcSkillRef
	if lua.skills != nil && f.spawn.Combat != nil {
		row := f.spawn.Combat
		for i := 1; i <= 8; i++ {
			raw := strings.TrimSpace(row.Attrs["SkillID"+strconv.Itoa(i)])
			staticData, err := strconv.Atoi(raw)
			if err != nil || staticData <= 0 {
				continue
			}
			configID, ok := lua.skills.SkillIDByStaticData(staticData)
			if !ok {
				continue
			}
			def, err := lua.skills.Definition(configID, row.Int("SkillLevel"+strconv.Itoa(i)))
			if err != nil || def.DamageCalculate == 0 {
				continue
			}
			action := def.ID
			if len(def.Flow.HitActions) > 0 {
				action = def.Flow.HitActions[0]
			}
			refs = append(refs, npcSkillRef{def: def, action: action})
		}
	}
	if len(refs) == 0 && lua.skills != nil {
		if def, err := lua.skills.Definition("default_normal_skill", 1); err == nil {
			refs = append(refs, npcSkillRef{def: def, action: "atkhit1"})
		}
	}
	return refs
}

// npcWake NPC 进入战斗（被击/主动索敌）：登记关系并排下一拍决策。
func (s *Server) npcWake(f *npcFighter, target uint64) {
	f.mu.Lock()
	if f.dead {
		f.mu.Unlock()
		return
	}
	if f.heldLocked() {
		// 脚本的延时指令在身：只进战斗态，不把人当对手（到点按指令去打脚本指的那个，
		// npcduel.go npcHoldOrder）。记了对手的话，打它的人过一会儿关系超时就会把它
		// 脱战、延时指令跟着被静默取消。
		f.logic, f.fightAt = logicFighting, combatNow()
		f.mu.Unlock()
		return
	}
	f.logic = logicFighting
	f.target = target
	f.fightAt = combatNow()
	f.wakeDue = false // 决策在这里就排上了，首击不必再排（lockEngageLocked 留的标记作废）
	f.mu.Unlock()
	s.npcReact(f)
}

// npcReact 反应延迟后排一次决策（被击/发现目标后不立即还手）。
func (s *Server) npcReact(f *npcFighter) {
	if npcAIEnabled() {
		s.after(npcReactDelay, func() { s.npcThink(f) })
	}
}

// npcThink NPC 战斗决策一拍（反应延迟后、追击每拍、收招后各排一次）：对手是 NPC 的
// 走对打链；对玩家的走行为树 npc.melee（npcai.go），NINEYIN_NPC_TREE=off 走 12-16
// 之前的 if 链（npcThinkChain，真机对照用）。
func (s *Server) npcThink(f *npcFighter) {
	if s.npcDuelHeld(f) {
		return // 脚本的延时指令在身：到点才出手（npcduel.go npcEngageAfter）
	}
	if s.npcDuelTargeted(f) {
		s.npcDuelThink(f) // 对手是 NPC：另一条决策与命中链（npcduel.go）
		return
	}
	if npcTreeEnabled() {
		s.npcThinkTree(f)
		return
	}
	s.npcThinkChain(f)
}

// npcThinkChain 12-16 之前的 if 链（NINEYIN_NPC_TREE=off 时走）：目标失效/超时 →
// 脱战；超距 → 追击；贴身 → 起手。与 npc.melee 只差一处——「出招中」和「目标失效」
// 并在一处判（行为树设计书 Q3）。真机对照过就删。
func (s *Server) npcThinkChain(f *npcFighter) {
	pl := s.playerByKey(f.target)
	now := combatNow()
	f.mu.Lock()
	if passive(f.spawn) {
		// 不还手（CantAttack=1，训练木桩）：战斗态只用于交手帧，不决策。
		f.mu.Unlock()
		return
	}
	// 倒地（重伤 / 休克，pvp.go）的目标视同不在：NPC 脱战归位，不再追打。
	valid := pl != nil && pl.State == PlOnline && playerDownState(pl) == 0
	if valid {
		pl.npcMu.Lock()
		valid = pl.npcScene == f.scene
		pl.npcMu.Unlock()
	}
	if f.dead || f.logic != logicFighting || !valid || f.cast != nil {
		f.mu.Unlock()
		if f.logic == logicFighting && !f.dead {
			s.npcCalm(f, "target gone")
		}
		return
	}
	if npcControlledLocked(f) {
		// 受控在身（击晕 / 定身 / 击退在途……，control.go）：不动手，最后一个受控
		// 载体被摘时再接上（controlEnded）。
		f.mu.Unlock()
		return
	}
	if f.knockPending {
		// 受控位移在途（control.go knockNPC）：落定 / 客户端上报落点之前不动手——位移记录
		// 还在客户端演着（拉进 / 击退的滞空 1 秒，比它们的受控时长长），这里一追一出招，
		// 到点又被拉回记录终点。落定时 npcReact 接回（knockSettle / knockAdopted）。
		f.mu.Unlock()
		return
	}
	target := pl.roleState.Position
	dx, dz := target[0]-f.pos[0], target[2]-f.pos[2]
	distance := math.Hypot(dx, dz)
	// 目标拉开且久未交手 → 脱战回归（主动怪追警戒范围内的目标不算逃走，npcpursuit.go）。
	if now.Sub(f.fightAt) >= npcCalmDelay && distance > npcAttackRange*4 && !s.npcHoldsTarget(f, target) {
		f.mu.Unlock()
		s.npcCalm(f, "target escaped")
		return
	}
	sink := s.sinkFor(pl)
	if distance > npcAttackRange {
		if npcLeashed(f, target) {
			// 追出摆放的追击范围且目标更远：够不着，脱战归位（monster.go）。
			f.mu.Unlock()
			s.npcCalm(f, "chase range")
			return
		}
		if npcFixed(f) {
			// 固定不动的怪：不挪窝，原地转身盯着目标等它进身（npcpursuit.go）。
			// 朝向没变 npcFaceFrame 回 nil：空帧不能入汇（下发时越界）。
			if face := npcFaceFrame(f, target); face != nil {
				sink.add(face, nil, false)
			}
			f.mu.Unlock()
			s.after(npcChaseStep, func() { s.npcThink(f) })
			sink.flush()
			return
		}
		// 追击：向目标推进一步，位移经 0x21 移动记录广播（目的地＋速度），State=run。
		speed := npcRunSpeed(f)
		step := min(distance-2.0, speed*npcChaseStep.Seconds())
		if norm := math.Hypot(dx, dz); norm > 1e-6 {
			f.pos[0] += dx / norm * step
			f.pos[2] += dz / norm * step
			f.pos[3] = math.Atan2(dx, dz)
		}
		if !f.moving {
			f.moving = true
			sink.npcProp(f, "State", entergen.StringValue(enterRUN))
		}
		at := f.pos
		at[3] = npcHeading(f.pos, target)
		sink.subject(f)
		sink.add(npcMoveFrame(f, at, speed), nil, false)
		f.mu.Unlock()
		s.after(npcChaseStep, func() { s.npcThink(f) })
		sink.flush()
		return
	}
	// 贴身：固定不动的怪先转向目标（追过来的怪行进中就朝着目标了；官服迟谷 #4038 转身
	// 在 #4057 起手之前），再停步（State 清回、客户端走完最后一步停在服务端的位置上）。
	if npcFixed(f) {
		if face := npcFaceFrame(f, target); face != nil { // 朝向没变回 nil，空帧不入汇
			sink.add(face, nil, false)
		}
	}
	if f.moving {
		f.moving = false
		sink.subject(f)
		sink.npcProp(f, "State", entergen.StringValue(""))
	}
	// 过了起手间隔才起手。
	if now.Before(f.nextCast) {
		f.mu.Unlock()
		s.after(npcChaseStep, func() { s.npcThink(f) })
		sink.flush()
		return
	}
	refs := s.npcSkills(f)
	if len(refs) == 0 {
		f.mu.Unlock()
		sink.flush()
		return
	}
	f.step++
	ref := refs[(f.step-1)%len(refs)]
	if len(ref.def.Flow.HitActions) > 0 {
		ref.action = ref.def.Flow.HitActions[(f.step-1)%len(ref.def.Flow.HitActions)]
	}
	f.castSeq++
	f.cast = &npcCast{skill: ref.def, action: ref.action, seq: f.castSeq}
	f.cast.aux = s.registerAux(&auxObject{kind: script.HelperSkill, config: ref.def.ID, script: ref.def.LuaScript,
		def: ref.def, props: map[string]script.Value{}, records: map[string][][]script.Value{}}).ID
	f.nextCast = now.Add(npcAttackPeriod)
	f.fightAt = now
	ident := pl.wireIdent().orFixed()
	sink.subject(f)
	sink.npcProp(f, "CurSkillID", entergen.StringValue(ref.def.ID))
	sink.npcProp(f, "CurSkillTarget", entergen.ObjectValue(ident.objectID, ident.ownerID))
	sink.add(entergen.LocationFrame(f.spawn.ObjectID, f.spawn.OwnerID,
		float32(f.pos[0]), float32(f.pos[1]), float32(f.pos[2]), float32(f.pos[3])), nil, false)
	sink.pubCustom(20, sink.npcValue(f), entergen.CustomString(ref.action), sink.playerObject(),
		entergen.CustomInt(0), entergen.CustomFloat32(0))
	plan := s.skillHitPlan(ref.action, ref.def)
	seq := f.castSeq
	for i := range plan.times {
		index := i + 1
		s.after(plan.times[i], func() { s.npcResolveHit(f, seq, ref, plan, index) })
	}
	f.mu.Unlock()
	sink.flush()
}

// npcRunSpeed 追击速度（m/s）：战斗行 RunSpeed 是四分之一米单位（22 → 5.5 米/秒，官服
// 打手线上的速度），缺省 4.5。
func npcRunSpeed(f *npcFighter) float64 {
	speed := 4.5
	if f.spawn.Combat != nil {
		if value := f.spawn.Combat.Int("RunSpeed"); value > 0 {
			speed = float64(value) / npcSpeedUnit
		}
	}
	return math.Max(speed, 1.0)
}

// npcResolveHit NPC 一次起手的第 index 击（1 基）：对仇恨目标结算。
func (s *Server) npcResolveHit(f *npcFighter, seq int, ref npcSkillRef, plan hitPlan, index int) {
	pl := s.playerByKey(f.target)
	f.mu.Lock()
	active := !f.dead && f.cast != nil && f.castSeq == seq
	npcPos := f.pos
	f.mu.Unlock()
	if !active || pl == nil || pl.State != PlOnline {
		return
	}
	pl.npcMu.Lock()
	sceneOK := pl.npcScene == f.scene
	pl.npcMu.Unlock()
	if !sceneOK || playerDownState(pl) != 0 {
		// 倒地的人不挨 NPC 的打（在途的起手落到空处：官服只有 PvP 打倒的样本，
		// PvE 致死仍是 1 点保命，见下 applyHit）。
		return
	}

	now := combatNow()
	st := &pl.combat
	key := uint64(f.spawn.ObjectID) | uint64(f.spawn.OwnerID)<<32
	st.mu.Lock()
	s.ensureLiveLocked(st, pl)
	playerPos := pl.roleState.Position
	entered := noteFightLocked(st, now)
	relation := relationIndex(st.live.relations, key)
	if relation < 0 {
		st.live.relations = append(st.live.relations, fightRelation{target: key, at: now})
	} else {
		// 交上手了：发现关系转普通关系（npcduel.go npcFoundPlayer）。
		st.live.relations[relation].at, st.live.relations[relation].found = now, false
	}
	props := make(map[string]float64, len(s.playerPanel(pl))+6)
	for name, value := range s.playerPanel(pl) {
		props[name] = value
	}
	props["HP"], props["MaxHP"] = float64(st.live.hp), float64(st.live.maxHP)
	props["MP"], props["MaxMP"] = float64(st.mp), float64(playerMaxMP(pl))
	props["SP"], props["MaxSP"] = float64(st.live.sp), float64(st.live.maxSP) // 面板里的 SP 是进场值，怒气读会话态
	if level := s.playerPanel(pl)["Level"]; level > 0 {
		props["Level"] = level
	}
	maxParry := s.parryValueTotal(pl)
	st.mu.Unlock()
	pl.parryMu.Lock()
	parrying := pl.parrying && maxParry > 0
	pl.parryMu.Unlock()

	distance := math.Hypot(playerPos[0]-npcPos[0], playerPos[2]-npcPos[2])
	// 攻方 = NPC、守方 = 玩家。
	ctx := s.hitContext(f.combatProps(), props, plan.hurt, 1, distance, parrying)
	result := s.npcRoll(ref.def, ctx)
	class := string(ref.def.Script)
	if class == "" {
		class = string(skilldata.ScriptNormal)
	}

	sink := s.sinkFor(pl)
	sink.subject(f)
	st.mu.Lock()
	// 帧序按结果分形（抓包 218.058 / 225.883 / 223.954）：
	//
	//	闪避  LastAttackerNpc → LastDodge → m24 7 → 关系行
	//	招架  m24 8 → 关系行 → 怒 +2 → 招架耐力 −5 → 战意 +2 → HP
	//	命中  怒 +1 → HP → 关系行
	//
	// 其后（未闪避）m24 17。
	relationFrame := func() {
		s.armCalmLocked(st, pl, now)
		if relation < 0 {
			sink.relationAdd(uint16(len(st.live.relations)-1), key, now)
		} else {
			sink.relationTouch(uint16(relation), now)
		}
		if entered {
			sink.priv("LogicState", entergen.ByteValue(logicFighting))
		}
	}
	applyHit := func() []entergen.IndexedProperty {
		// PvE 不把玩家打倒：致命伤钳到 1 点（重伤 / 休克只有 PvP，pvp.go）；淤血线不下移
		// （官服淤血样本全是玩家打的）。
		st.live.hp = max(st.live.hp-int(result.Damage), 1)
		var props []entergen.IndexedProperty
		if r, ok := st.live.hpRatioChange(); ok {
			props = append(props, entergen.NamedProperty("HPRatio", entergen.Int32Value(r)))
		}
		return append(props, entergen.NamedProperty("HP", entergen.Int32Value(int32(st.live.hp))))
	}
	// parriedFrames 招架一击的生存值帧（怒 / 招架耐力 / 战意 / 血）：数值在锁里结、帧在
	// 锁外发——架招 buff 在身时格挡触发的后续 buff 簇排在它们之前（官服入序，stance.go）。
	var parriedFrames []entergen.IndexedProperty
	switch {
	case result.Miss:
		sink.priv("LastAttackerNpc", entergen.StringValue(f.spawn.ConfigID))
		sink.priv("LastDodge", entergen.Float32Value(10))
		sink.pubCustom(24, sink.playerObject(), entergen.CustomInt(7), entergen.CustomInt(1),
			sink.npcValue(f), entergen.CustomString(ref.def.ID), entergen.CustomString(pl.Name),
			entergen.CustomString(f.spawn.ConfigID), entergen.CustomInt(100))
		relationFrame()
	case result.Parried:
		sink.pubCustom(24, sink.playerObject(), entergen.CustomInt(8), entergen.CustomInt(1),
			sink.npcValue(f), entergen.CustomString(ref.def.ID), entergen.CustomString(pl.Name),
			entergen.CustomString(f.spawn.ConfigID))
		relationFrame()
		if st.live.sp < st.live.maxSP {
			st.live.sp = min(st.live.sp+parryTakenSPGain, st.live.maxSP)
			parriedFrames = append(parriedFrames, entergen.NamedProperty("SP", entergen.Int32Value(int32(st.live.sp))))
		}
		st.live.parry = max(st.live.parry-parryValuePerHit, 0)
		parriedFrames = append(parriedFrames,
			entergen.NamedProperty("ParryRatio", entergen.Int32Value(hpRatio(st.live.parry, int(maxParry)))),
			entergen.NamedProperty("ParryValue", entergen.Int32Value(int32(st.live.parry))))
		if st.live.fp < st.live.maxSP {
			st.live.fp = min(st.live.fp+parryFocusGain, st.live.maxSP)
			parriedFrames = append(parriedFrames, entergen.NamedProperty("FP", entergen.Int32Value(int32(st.live.fp))))
		}
		parriedFrames = append(parriedFrames, applyHit()...)
	default:
		if st.live.sp < st.live.maxSP {
			st.live.sp = min(st.live.sp+hitTakenSPGain, st.live.maxSP)
			sink.priv("SP", entergen.Int32Value(int32(st.live.sp)))
		}
		for _, p := range applyHit() {
			sink.priv(p.Name, p.Value)
		}
		relationFrame()
	}
	st.mu.Unlock()
	if result.Parried {
		// 架招 buff 在身：格挡触发的后续 buff 簇（没有架招 buff 时零帧）。
		s.stanceParryTrigger(pl, npcHandle(f), sink)
		for _, p := range parriedFrames {
			sink.priv(p.Name, p.Value)
		}
	}
	if !result.Miss {
		sink.pubCustom(24, sink.playerObject(), entergen.CustomInt(17), entergen.CustomInt(int32(result.Damage)),
			entergen.CustomInt(0), entergen.CustomInt(0), entergen.CustomString(ref.def.ID),
			entergen.CustomString(class), entergen.CustomString(pl.Name), entergen.CustomString(f.spawn.ConfigID),
			entergen.CustomInt(int32(btoi(result.Crit))))
	}
	// NPC 命中附带受控（破架等，control.go）：判定簇之后、m205 之前；破架技被招架的
	// 一击同样生效（帧序 jn1 3229-3247）。破架的松开簇直发玩家（不经本汇），所以玩家在
	// 格挡态时先把挂载簇发出去，保证官服帧序（挂 buf_CantParry → 摘 BuffInParry）；不在
	// 格挡态就不必拆包。
	if !result.Miss {
		at := hitBeat{index, len(plan.times)}
		// 受控行按 NPC 这一招的等级查（不是受击玩家的——它没学过就一律成了 1 级）。
		if control := s.controlAt(ref.def.ID, ref.def.Level, at, nil); control != nil {
			breaks := controlBreaksParry(control)
			s.applyHitControl(sink, playerVictim(pl), control, npcHandle(f), nil, npcPos, sink.npcValue(f), at, result.Parried)
			pl.parryMu.Lock()
			parrying := pl.parrying
			pl.parryMu.Unlock()
			if breaks && parrying {
				sink.flush()
				s.setParrying(pl, false)
			}
		}
	}
	// 事件触发（bufftrigger.go）：受击玩家的 dodge / behit / parry（架招 buff 的格挡触发已在上面）。
	event := bufftrigger.EventBeHit
	if result.Miss {
		event = bufftrigger.EventDodge
	} else if result.Parried {
		event = bufftrigger.EventParry
	}
	s.fireTriggers(sink, triggerEvent{event: event, owner: pl, other: npcHandle(f), skill: ref.def.ID,
		dealt: int(result.Damage), parried: result.Parried, crit: result.Crit, dmg: ref.def.DamageType})
	sink.pubCustom(205, sink.npcValue(f), entergen.CustomString(ref.def.ID), sink.playerObject())

	// 末击收招：NPC.State=""（追击过来时）→ CurSkillID="" →
	// CurSkillTarget=None → m189[npc]；隔一个起手周期再决策。
	if index == len(plan.times) {
		f.mu.Lock()
		if f.castSeq == seq {
			f.cast = nil
		}
		wasMoving := f.moving
		f.moving = false
		f.mu.Unlock()
		if wasMoving {
			sink.npcProp(f, "State", entergen.StringValue(""))
		}
		sink.npcProp(f, "CurSkillID", entergen.StringValue(""))
		sink.npcProp(f, "CurSkillTarget", entergen.ObjectValue(0, 0))
		sink.pubCustom(189, sink.npcValue(f))
		s.after(npcAttackPeriod-plan.last(), func() { s.npcThink(f) })
	}
	s.autoSelectCombatTarget(pl, f, sink)
	sink.flush()
	// 被挡下的那一击把格挡值打到 0：自动松架（parryvalue.go；用户 2026-12-02 裁决）——
	// 松开簇跟在本击的帧之后。
	s.releaseParryIfExhausted(pl)
}

// npcRoll NPC 一击的结算：伤害计算包 × 公式引擎，引擎回退走 Go 面。
func (s *Server) npcRoll(def skilldata.Definition, ctx script.HitContext) script.HitResult {
	lua := s.combatLua()
	if def.DamageCalculate == 0 || lua.skills == nil {
		return script.HitResult{Damage: 0}
	}
	total, miss, parried, crit, fallback := 0.0, false, false, false, false
	var last skilldata.DamageEntry
	for _, entry := range lua.skills.DamageCalculate(def.DamageCalculate) {
		last = entry
		ctx.FormulaID, ctx.Params = entry.Formula, entry.Args
		applyDamageType(&ctx, entry.DamageType)
		result := lua.engine.CalcHit(ctx)
		if result.Fallback {
			fallback = true
			continue
		}
		miss, parried = miss || result.Miss, parried || result.Parried
		crit = crit || result.Crit
		total += result.Damage
	}
	if miss {
		return script.HitResult{Miss: true}
	}
	if fallback {
		if ctx.Parrying {
			total += math.Max(1, math.Floor(legacyDamage(ctx.Attacker, last, ctx.HurtCount)*parryFactor))
		} else {
			total += legacyDamage(ctx.Attacker, last, ctx.HurtCount)
		}
	}
	return script.HitResult{Damage: total, Parried: parried, Crit: crit}
}

// npcCalm NPC 脱战：回常态、关系清空并走回出生点（出生点处回满血）。
func (s *Server) npcCalm(f *npcFighter, reason string) {
	f.mu.Lock()
	if f.dead || f.logic != logicFighting {
		f.mu.Unlock()
		return
	}
	prev, hadDuel := f.target, f.duel != nil // 先记下对手：下一行就清了
	f.logic, f.target, f.cast, f.fightAt = logicNormal, 0, nil, time.Time{}
	f.wakeDue = false
	if hadDuel {
		f.duel.calmLocked()
	}
	f.mu.Unlock()
	if npcTargetIsNPC(prev) {
		// 对手是 NPC：它没有别的对手就退出战斗态（npcduel.go）。
		if t := s.fighterByHandle(prev &^ npcTargetNPC); t != nil {
			s.npcDuelRelease(t)
		}
	}
	s.npcFoundReleased(f) // 被它发现过、还没交手的玩家：删关系行，同刻进警戒态
	s.npcBroadcast(f, npcProperty(f, "LogicState", entergen.ByteValue(logicNormal)))
	s.trace("combat: npc %s 脱战（%s）", f.spawn.ConfigID, reason)
	if !passive(f.spawn) {
		s.npcReturn(f) // 训练木桩不归位——也就不走出生点回满血
	}
}

// npcCalmFor 关系行超时后的对手脱战（combatcore.go relationCalm）：还在追打
// 该玩家、且 npcCalmDelay 内没有新交手（删行后又打上了的另起一轮，由那一轮的
// 计时收尾）才归位；已转去追打别人的不动。
func (s *Server) npcCalmFor(f *npcFighter, target uint64) {
	f.mu.Lock()
	mine := !f.dead && f.logic == logicFighting && f.target == target && combatNow().Sub(f.fightAt) >= npcCalmDelay
	f.mu.Unlock()
	if mine {
		s.npcCalm(f, "relation timeout")
	}
}

// npcBroadcast 给同场景看得见该 NPC 的全部玩家下发帧（空帧跳过：编码失败回的 nil
// 直接下发会越界）。
func (s *Server) npcBroadcast(f *npcFighter, frames ...[]byte) {
	for _, pl := range s.players.Snapshot() {
		if pl.State != PlOnline {
			continue
		}
		pl.npcMu.Lock()
		ok := pl.npcScene == f.scene && (pl.npcVisible == nil || pl.npcVisible[f.spawn.ObjectID])
		pl.npcMu.Unlock()
		if !ok {
			continue
		}
		for _, frame := range frames {
			if len(frame) == 0 {
				continue // 空帧不下发（sendToClientRaw 要读帧头）
			}
			s.sendToClient(pl, frame)
		}
	}
}

func npcProperty(f *npcFighter, name string, value entergen.PropertyValue) []byte {
	frame, err := entergen.ObjectPropertyFrame(f.spawn.ObjectID, f.spawn.OwnerID, 0,
		[]entergen.IndexedProperty{entergen.NamedProperty(name, value)})
	if err != nil {
		return nil
	}
	return frame
}

// npcReturn 走回出生点（每拍推进一步；到位后恢复姿态并回满血）。
func (s *Server) npcReturn(f *npcFighter) {
	f.mu.Lock()
	if f.dead || f.logic == logicFighting || (f.duel != nil && f.duel.travelOwned) {
		f.mu.Unlock()
		return // 脚本移动接管了（npcduel.go npcTravelTo）：归位链作废，不来回拽
	}
	home := [4]float64{float64(f.spawn.X), float64(f.spawn.Y), float64(f.spawn.Z), float64(f.spawn.Orient)}
	dx, dz := home[0]-f.pos[0], home[2]-f.pos[2]
	var frames [][]byte
	var removals [][]byte
	if math.Hypot(dx, dz) <= 0.5 {
		wasMoving := f.moving
		// 回满血前把身上的 buff 逐个摘掉（发 m169 摘帧），不静默清空。
		for _, buff := range f.buffs {
			removals = append(removals, s.buffFrame(false, npcHandle(f), buff))
		}
		f.clearBuffSourcesLocked()
		// 回满血前血确实少了（玩家打的、对打引擎打的都算——对打引擎的掉血帧不走比值缓存）：
		// 发一帧把血条补满。本来就满血、也没发过掉血帧的不发。
		wounded := f.hp < f.maxHPLocked() || f.hpShown >= 0
		f.pos, f.hp, f.buffs, f.moving = home, f.maxHPLocked(), nil, false
		f.bruise = 0
		if wounded {
			f.hpShown, f.hitShown = -1, -1
			frames = append(frames, npcAllProps(f,
				entergen.NamedProperty("HPRatio", entergen.Int32Value(100)),
				entergen.NamedProperty("HitHPRatio", entergen.Int32Value(100))))
		}
		rest := f.spawn.RestAction()
		if frame := npcProperty(f, "State", entergen.StringValue(rest)); frame != nil {
			frames = append(frames, frame)
		}
		if wasMoving { // 追击 / 归位途中到的家：停步记录跟在姿态之后（先状态后运动目的地）
			frames = append(frames, npcStopFrame(f, f.pos))
		}
	} else {
		step := min(math.Hypot(dx, dz), npcRunSpeed(f)*npcChaseStep.Seconds())
		f.pos[0] += dx / math.Hypot(dx, dz) * step
		f.pos[2] += dz / math.Hypot(dx, dz) * step
		f.pos[3] = math.Atan2(dx, dz)
		if !f.moving {
			f.moving = true
			frames = append(frames, npcProperty(f, "State", entergen.StringValue(enterRUN)))
		}
		at := f.pos
		at[3] = npcHeading(f.pos, home)
		frames = append(frames, npcMoveFrame(f, at, npcRunSpeed(f)))
		s.after(npcChaseStep, func() { s.npcReturn(f) })
	}
	f.mu.Unlock()
	s.npcBroadcast(f, append(frames, removals...)...)
}

// npcDeathCalm 死后 2s 退战斗逻辑态（官服女号包 / 挑战包实证：击杀约 +2.0s
// 后推 0x10 LogicState=0）。
func (s *Server) npcDeathCalm(f *npcFighter, deathSeq int) {
	f.mu.Lock()
	if !f.dead || (deathSeq > 0 && f.deathSeq != deathSeq) || f.logic == logicNormal {
		f.mu.Unlock()
		return
	}
	f.logic = logicNormal
	f.mu.Unlock()
	if frame := npcProperty(f, "LogicState", entergen.ByteValue(logicNormal)); frame != nil {
		s.npcBroadcast(f, frame)
	}
}

// npcCorpseRemove 尸体消失：先关掉所有正在看此掉落箱的玩家视图，再对看得见它的玩家发 0x0E 移除并清视口簿记。
func (s *Server) npcCorpseRemove(f *npcFighter, deathSeq int) {
	f.mu.Lock()
	skip := !f.dead || (deathSeq > 0 && f.deathSeq != deathSeq)
	f.mu.Unlock()
	if skip {
		return
	}
	s.clearNpcLoot(f)
	corpseKey := uint64(f.spawn.ObjectID) | uint64(f.spawn.OwnerID)<<32
	frame := entergen.SceneRemoveObjectFrame(f.spawn.ObjectID, f.spawn.OwnerID)
	for _, pl := range s.players.Snapshot() {
		if pl.State != PlOnline {
			continue
		}
		pl.npcMu.Lock()
		ok := pl.npcScene == f.scene && pl.npcVisible != nil && pl.npcVisible[f.spawn.ObjectID]
		if ok {
			delete(pl.npcVisible, f.spawn.ObjectID)
			delete(pl.npcMoveState, f.spawn.ObjectID)
			delete(pl.taskMarks, f.spawn.ObjectID)
		}
		pl.npcMu.Unlock()
		if ok {
			pl.combat.mu.Lock()
			if pl.combat.selected == corpseKey {
				pl.combat.selected = 0
			}
			pl.combat.mu.Unlock()
			s.sendToClient(pl, frame)
		}
	}
}

// npcRespawn 重生：回出生位满血，对同场景玩家重新物化。
func (s *Server) npcRespawn(f *npcFighter, deathSeq int) {
	f.mu.Lock()
	if !f.dead || (deathSeq > 0 && f.deathSeq != deathSeq) {
		f.mu.Unlock()
		return
	}
	f.mu.Unlock()
	s.clearNpcLoot(f)
	f.mu.Lock()
	if !f.dead || (deathSeq > 0 && f.deathSeq != deathSeq) {
		f.mu.Unlock()
		return
	}
	f.clearBuffSourcesLocked()
	f.dead, f.hp, f.buffs = false, f.maxHPLocked(), nil
	f.bruise, f.hpShown, f.hitShown = 0, -1, -1 // 重新物化：血条从头来（combatcore.go npcHurtAllProps）
	f.logic, f.target, f.cast, f.fightAt, f.moving = logicNormal, 0, nil, time.Time{}, false
	f.knockbacks, f.knockSeq = 0, f.knockSeq+1                              // 击退计数重来；死前的位移到位回调作废
	f.knockOpen, f.knockAdopted, f.knockPending = time.Time{}, false, false // 死前那段位移的落点上报也不再认
	f.ctrlState = ""
	f.duel = nil   // 对打状态从头来（npcduel.go）
	f.gather = nil // 采集点回场：次数簿记重来（lifegather.go）
	f.pos = [4]float64{float64(f.spawn.X), float64(f.spawn.Y), float64(f.spawn.Z), float64(f.spawn.Orient)}
	spawn := f.spawn
	f.mu.Unlock()
	s.markNpcDead(f, false) // 重生前清死亡态：物化路径重新认它（monster.go）
	frames, err := npcfeed.Frames([]npcfeed.Spawn{spawn}, npcForm())
	if err != nil {
		return
	}
	radius := npcRadius()
	for _, pl := range s.players.Snapshot() {
		if pl.State != PlOnline {
			continue
		}
		pl.npcMu.Lock()
		ok := pl.npcScene == f.scene
		if ok && radius > 0 && pl.npcVisible != nil {
			dx, dz := pl.npcPos[0]-float64(spawn.X), pl.npcPos[2]-float64(spawn.Z)
			ok = dx*dx+dz*dz <= radius*radius
		}
		if ok && pl.npcVisible != nil {
			pl.npcVisible[spawn.ObjectID] = true
			delete(pl.npcMoveState, spawn.ObjectID)
		}
		pl.npcMu.Unlock()
		if ok {
			for _, frame := range frames {
				s.sendToClient(pl, frame)
			}
		}
	}
}

// npcAggroTick 主动索敌（每秒）：战斗类 NPC 的警戒半径内有在线玩家即
// 进入战斗。半径：主动怪取摆放 WakeupRange，其余取战斗行 AlarmRange（分米），
// 都没有则不主动索敌（monster.go npcAggroRadius）。任务影像中的玩家不参与。
// 除了场景里的常驻怪，本人生成的任务怪（taskspawn.go）同样索敌——迟谷那一步
// 就是「头目出现在湖滩」、玩家进它的警戒范围它就打过来；木桩 / 踢馆怪 / 脚本
// 对象不在此列（照旧只在被打时还手）。
func (s *Server) npcAggroTick() {
	s.npcFoundTick() // 发现关系的核对（NPC 索敌关着时对手死了也要收）
	if !combatEnabled() || !npcAIEnabled() {
		return // 仇恨属于 NPC AI：NINEYIN_NPC_AI=off 的 A/B 开关关着时索敌也停
	}
	seen := map[string]bool{} // 模板 EnemyNpcRec 自动结仇按场景一眼（npcduel.go）
	for _, pl := range s.players.Snapshot() {
		if pl.State != PlOnline || s.npcTaskMoviePlaying(pl) {
			continue
		}
		pl.npcMu.Lock()
		scene := pl.npcScene
		pl.npcMu.Unlock()
		if scene == "" {
			continue
		}
		if !seen[scene] {
			seen[scene] = true
			s.npcEnemyRecTick(scene)
			s.npcDuelSweep(scene) // 打它的人已经不在了的，脱身（npcduel.go）
		}
		pos := pl.roleState.Position
		for _, spawn := range s.sceneNPCCatalog(scene).spawns {
			s.npcTryAggro(scene, spawn, pl, pos)
		}
		for _, spawn := range s.dynamic.taskSpawnsOf(persistKey(pl.Conn1, pl.Conn2), scene) {
			s.npcTryAggro(scene, spawn, pl, pos)
		}
	}
}

// npcTryAggro 怪的警戒半径内有这个玩家就把它叫起来（已死 / 已在战斗逻辑态的不动）。
func (s *Server) npcTryAggro(scene string, spawn npcfeed.Spawn, pl *Player, pos [4]float64) {
	if !attackable(spawn) || spawn.Combat == nil {
		return
	}
	radius := s.npcAggroRadius(spawn)
	if radius <= 0 {
		return
	}
	dx, dz := pos[0]-float64(spawn.X), pos[2]-float64(spawn.Z)
	if dx*dx+dz*dz > radius*radius {
		return
	}
	if f := s.fighterFor(scene, spawn); !f.isDead() && f.logicState() == logicNormal {
		// 延时指令在身的只进战斗态、不把玩家当对手（npcWake 里挡），发现簇照做。
		s.npcWake(f, persistKey(pl.Conn1, pl.Conn2))
		s.npcFoundPlayer(f, pl) // 发现那一刻就登记交手（npcduel.go）
	}
}

func (f *npcFighter) logicState() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.logic
}

// fights 仍在战斗态、追打的就是该玩家。
func (f *npcFighter) fights(target uint64) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return !f.dead && f.logic == logicFighting && f.target == target
}

const enterRUN = "run"

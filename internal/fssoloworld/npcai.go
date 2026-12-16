package fssoloworld

// npcai.go NPC 战斗决策的行为树 npc.melee（docs/combat/行为树系统设计书.md §3.4）：替换
// 12-16 之前 npcThink 里的 if 链（那份留着当 NINEYIN_NPC_TREE=off 的对照路）。
//
// 分支次序就是原来 if 链的判断次序，只改了一处：「出招中」从「目标失效」里拆出来
// （行为树设计书 Q3）——出招中被重入决策（buff 持续伤害走 npcWake → npcReact）时，
// 目标明明有效也不再按 target gone 脱战。
//
// 树不拥有时间：什么时候拍仍由宿主排（反应延迟 600ms、追击每 500ms、收招后一个
// 起手周期），一拍只回答「现在做什么」。回巢不进树——npcReturn 有自己的定时器链，
// 由 npcCalm 起头；进了树，战斗决策会抢在反应延迟之前。
//
// 一拍全程持 f.mu：条件叶纯读，动作叶只往黑板上记「要做什么」（脱战的原因、要不要
// 排下一拍）并把帧收进帧汇；解锁之后的事——脱战、排下一拍、发帧——由 npcThinkTree
// 按原来的次序做。

import (
	"math"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/behavior"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/script"
)

// npcBrain npc.melee 的黑板：NPC 战斗决策的一拍（事件循环上、持 f.mu）。
type npcBrain struct {
	s     *Server
	f     *npcFighter
	pl    *Player // 仇恨目标（下线 / 换图后指针还在，有效性由条件叶判）
	now   time.Time
	sink  *frameSink // 这一拍要发的帧（懒建；目标玩家是受众）
	calm  string     // 非空＝这一拍脱战，值是原因
	again bool       // 500ms 后再决策
}

// npcThinkTree 行为树决策一拍：整拍持 f.mu；收尾按原来的次序——解锁 → 脱战，或
// 排下一拍 → 发帧。
func (s *Server) npcThinkTree(f *npcFighter) {
	pl, now := s.playerByKey(f.target), combatNow()
	f.mu.Lock()
	if f.tree == nil {
		f.tree = npcMeleeTree()
	}
	br := &npcBrain{s: s, f: f, pl: pl, now: now}
	f.tree.Tick(br, now)
	f.mu.Unlock()
	if br.calm != "" {
		s.npcCalm(f, br.calm)
		return
	}
	if br.again {
		s.after(npcChaseStep, func() { s.npcThink(f) })
	}
	if br.sink != nil {
		br.sink.flush()
	}
}

// npcMeleeTree 建一棵 npc.melee（每个战斗体各建一份）。
//
//	Sel  不还手 → 不决策
//	｜ 目标失效（下线·换图·倒地，或自己已死亡 / 不在战斗态）→ 脱战
//	｜ 出招中 → 这一拍不决策
//	｜ 受控在身 / 受控位移在途 → 等接回（control.go）
//	｜ 久未交手且拉开 → 脱战
//	｜ 够不着（超出贴身距离）：追出拴绳 → 脱战 ｜ 固定不动 → 转身盯人 ｜ 追击
//	｜ 起手间隔未到 → 站定等
//	｜ 起手（没有可用招式＝什么都不做）
func npcMeleeTree() *behavior.Tree[*npcBrain] {
	return behavior.New(behavior.Sel(
		behavior.Seq(behavior.If(nbPassive), behavior.Do(nbIdle)),
		behavior.Seq(behavior.If(nbTargetGone), behavior.Do(nbCalm("target gone"))),
		behavior.Seq(behavior.If(nbCasting), behavior.Do(nbIdle)),
		behavior.Seq(behavior.If(nbControlled), behavior.Do(nbIdle)),
		behavior.Seq(behavior.If(nbKnockPending), behavior.Do(nbIdle)),
		behavior.Seq(behavior.If(nbEscaped), behavior.Do(nbCalm("target escaped"))),
		behavior.Seq(behavior.If(nbFar), behavior.Sel(
			behavior.Seq(behavior.If(nbLeashed), behavior.Do(nbCalm("chase range"))),
			behavior.Seq(behavior.If(nbFixed), behavior.Do(nbFace)),
			behavior.Do(nbChase))),
		behavior.Seq(behavior.If(nbCooling), behavior.Do(nbHold)),
		behavior.Do(nbCast),
	))
}

// ---- 条件叶（纯读；调用方持 f.mu） ----

func nbPassive(br *npcBrain) bool { return passive(br.f.spawn) }

// nbTargetGone 没有有效的仇恨目标：目标下线 / 换图 / 倒地，或自己已死亡 / 已不在战斗态。
// 倒地的目标视同不在：NPC 脱战归位，不再追打。
func nbTargetGone(br *npcBrain) bool {
	pl := br.pl
	valid := pl != nil && pl.State == PlOnline && playerDownState(pl) == 0
	if valid {
		pl.npcMu.Lock()
		valid = pl.npcScene == br.f.scene
		pl.npcMu.Unlock()
	}
	return br.f.dead || br.f.logic != logicFighting || !valid
}

func nbCasting(br *npcBrain) bool      { return br.f.cast != nil }
func nbControlled(br *npcBrain) bool   { return npcControlledLocked(br.f) }
func nbKnockPending(br *npcBrain) bool { return br.f.knockPending }

// nbEscaped 目标拉开且久未交手（主动怪的目标还在警戒范围内的不算逃走，npcpursuit.go）。
func nbEscaped(br *npcBrain) bool {
	target, distance := br.away()
	return br.now.Sub(br.f.fightAt) >= npcCalmDelay && distance > npcAttackRange*4 && !br.s.npcHoldsTarget(br.f, target)
}

func nbFar(br *npcBrain) bool     { _, d := br.away(); return d > npcAttackRange }
func nbLeashed(br *npcBrain) bool { t, _ := br.away(); return npcLeashed(br.f, t) }
func nbFixed(br *npcBrain) bool   { return npcFixed(br.f) }
func nbCooling(br *npcBrain) bool { return br.now.Before(br.f.nextCast) }

// away 目标的位置与离它的平面距离。
func (br *npcBrain) away() ([4]float64, float64) {
	target := br.pl.roleState.Position
	return target, math.Hypot(target[0]-br.f.pos[0], target[2]-br.f.pos[2])
}

// frames 这一拍的帧汇（没有就建）。
func (br *npcBrain) frames() *frameSink {
	if br.sink == nil {
		br.sink = br.s.sinkFor(br.pl)
	}
	return br.sink
}

// ---- 动作叶（当拍落定；调用方持 f.mu） ----

// nbIdle 这一拍不决策：不还手的、出招中的、受控在身的、受控位移在途的。
func nbIdle(br *npcBrain) behavior.Status { return behavior.Success }

// nbCalm 脱战：只记原因，解锁后由 npcThinkTree 调 npcCalm。
func nbCalm(reason string) func(*npcBrain) behavior.Status {
	return func(br *npcBrain) behavior.Status {
		br.calm = reason
		return behavior.Success
	}
}

// nbFace 固定不动的怪：不挪窝，原地转身盯着（朝向没变没有帧），500ms 后再看。
func nbFace(br *npcBrain) behavior.Status {
	target, _ := br.away()
	if face := npcFaceFrame(br.f, target); face != nil {
		br.frames().add(face, nil, false)
	}
	br.again = true
	return behavior.Success
}

// nbChase 追击：向目标推进一步，位移经 0x21 移动记录广播（目的地＋速度），State=run；
// 500ms 后再决策。
func nbChase(br *npcBrain) behavior.Status {
	f, sink := br.f, br.frames()
	target, distance := br.away()
	speed := npcRunSpeed(f)
	step := min(distance-2.0, speed*npcChaseStep.Seconds())
	dx, dz := target[0]-f.pos[0], target[2]-f.pos[2]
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
	br.again = true
	return behavior.Success
}

// nbHold 贴身但起手间隔未到：站定，500ms 后再看。
func nbHold(br *npcBrain) behavior.Status {
	br.stop()
	br.again = true
	return behavior.Success
}

// nbCast 起手：CurSkillID → CurSkillTarget → 0x1F → m20，命中按节拍定时结算；下一轮
// 决策由末击收招排（npcResolveHit）。没有可用招式＝什么都不做（Failure）。
func nbCast(br *npcBrain) behavior.Status {
	br.stop()
	refs := br.s.npcSkills(br.f)
	if len(refs) == 0 {
		return behavior.Failure
	}
	f, now, sink := br.f, br.now, br.frames()
	f.step++
	ref := refs[(f.step-1)%len(refs)]
	if len(ref.def.Flow.HitActions) > 0 {
		ref.action = ref.def.Flow.HitActions[(f.step-1)%len(ref.def.Flow.HitActions)]
	}
	f.castSeq++
	f.cast = &npcCast{skill: ref.def, action: ref.action, seq: f.castSeq}
	f.cast.aux = br.s.registerAux(&auxObject{kind: script.HelperSkill, config: ref.def.ID, script: ref.def.LuaScript,
		def: ref.def, props: map[string]script.Value{}, records: map[string][][]script.Value{}}).ID
	f.nextCast = now.Add(npcAttackPeriod)
	f.fightAt = now
	ident := br.pl.wireIdent().orFixed()
	sink.subject(f)
	sink.npcProp(f, "CurSkillID", entergen.StringValue(ref.def.ID))
	sink.npcProp(f, "CurSkillTarget", entergen.ObjectValue(ident.objectID, ident.ownerID))
	sink.add(entergen.LocationFrame(f.spawn.ObjectID, f.spawn.OwnerID,
		float32(f.pos[0]), float32(f.pos[1]), float32(f.pos[2]), float32(f.pos[3])), nil, false)
	sink.pubCustom(20, sink.npcValue(f), entergen.CustomString(ref.action), sink.playerObject(),
		entergen.CustomInt(0), entergen.CustomFloat32(0))
	plan := br.s.skillHitPlan(ref.action, ref.def)
	seq := f.castSeq
	for i := range plan.times {
		index := i + 1
		br.s.after(plan.times[i], func() { br.s.npcResolveHit(f, seq, ref, plan, index) })
	}
	return behavior.Success
}

// stop 贴身：固定不动的怪先转向目标（追过来的怪行进中就朝着目标了；官服迟谷 #4038
// 转身在 #4057 起手之前），再停步（State 清回，客户端走完最后一步停在服务端的位置上）。
func (br *npcBrain) stop() {
	f := br.f
	target, _ := br.away()
	if npcFixed(f) {
		if face := npcFaceFrame(f, target); face != nil { // 朝向没变回 nil，空帧不入汇
			br.frames().add(face, nil, false)
		}
	}
	if f.moving {
		f.moving = false
		sink := br.frames()
		sink.subject(f)
		sink.npcProp(f, "State", entergen.StringValue(""))
	}
}

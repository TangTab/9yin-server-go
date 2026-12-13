package fssoloworld

// combatdamage.go 通用伤害落地：脚本 nx_damage、buff 周期伤害与治疗都走
// 这里（命中链的玩家→NPC 一击在 combathit.go，有完整的帧簇）。
//
// 目标是 NPC：m24[npc,22,伤害,0,0,技能|buff,"Buffer",NPC名,攻击者名]（22 =
// buff 伤害，到施法者名为止），致死走击杀簇
// m24[npc,29,攻击者,NPC名,攻击者名] → m18 → [m24 13]；目标是玩家：HP 帧 →
// m24 17。

import (
	"github.com/lizhanyin/9yin-server-go/internal/entergen"

	"github.com/lizhanyin/9yin-server-go/internal/script"
)

// applyDamage 结算一次脚本发起的伤害（amount<0 = 治疗），返回实际伤害。
func (s *Server) applyDamage(attacker, defender script.Handle, result script.HitResult, src damageSource) float64 {
	amount := int(result.Damage)
	switch defender.Kind {
	case script.KindNPC:
		f := s.fighterByHandle(defender.ID)
		if f == nil {
			return 0
		}
		_, attackerName, attackerPlayer := s.identOf(attacker)
		sink := &frameSink{s: s}
		if attackerPlayer != nil {
			sink = s.sinkFor(attackerPlayer)
		}
		f.mu.Lock()
		if f.dead {
			f.mu.Unlock()
			return 0
		}
		healed := amount < 0
		dealt, killed := 0, false
		var clearState, wasCasting bool
		if healed {
			f.hp = min(f.hp-amount, f.maxHPLocked())
		} else {
			dealt = min(amount, f.hp)
			f.hp -= dealt
			if killed = f.hp <= 0; killed {
				clearState, wasCasting = killNpcLocked(f, combatNow())
			} else {
				f.noteHurtLocked(dealt) // 淤血线（掉血帧在伤害帧之后发，与技能命中同一条）
			}
		}
		f.mu.Unlock()
		if healed {
			// 回血也把血条带回去（掉血帧发出去过的怪才发，npcHurtAllProps 里判）；没有伤害帧。
			sink.npcHurtAllProps([]*npcFighter{f})
			sink.flush()
			return 0
		}
		if dealt <= 0 {
			return 0
		}
		sink.subject(f)
		// 到施法者名为止是 buff 伤害帧（22）；技能伤害帧（17）另有末位暴击
		// 标记——两份抓包 22 帧 22 条、17 帧 282 条，形态各自固定。
		values := []entergen.CustomValue{sink.npcValue(f), entergen.CustomInt(22), entergen.CustomInt(int32(dealt)),
			entergen.CustomInt(0), entergen.CustomInt(0), entergen.CustomString(src.skill), entergen.CustomString(src.class),
			entergen.CustomString(f.spawn.ConfigID), entergen.CustomString(attackerName)}
		if !src.byBuff {
			values[1] = entergen.CustomInt(17)
			values = append(values, entergen.CustomInt(int32(btoi(result.Crit))))
		}
		sink.pubCustom(24, values...)
		// 命令驱动的 buff 触发（luabuff.go）：攻击者 613 DAMAGETARGET、受击 NPC 614 BEDAMAGE。
		if !src.byBuff {
			s.fireBuffCommand(attacker, cmdDamageTarget, attacker, float64(dealt), 0)
		}
		if killed {
			// 击杀簇同 hitNPC（摘 buff → 清理状态/施法 → m24 29 → m18 → [m24 13] → 0x2D 死亡属性）。
			for _, frame := range s.stripNpcBuffs(f) {
				sink.pub(frame, nil)
			}
			sink.npcDeathClearFrames(f, clearState, wasCasting)
			sink.pubCustom(24, sink.npcValue(f), entergen.CustomInt(29), s.objectValue(attacker),
				entergen.CustomString(f.spawn.ConfigID), entergen.CustomString(attackerName))
			sink.pubCustom(18, sink.npcValue(f), entergen.CustomString("hurt_half"), entergen.CustomInt(0), s.objectValue(attacker))
			if hitSpecOf(src.skill).deathMark {
				sink.pubCustom(24, sink.npcValue(f), entergen.CustomInt(13))
			}
			s.afterNpcDeath(f, attackerPlayer)
			sink.npcDeathAllProps([]*npcFighter{f})
			s.taskKillProgress(attackerPlayer, f, sink) // 任务杀怪步记进度（死亡帧之后）
		} else {
			sink.npcHurtAllProps([]*npcFighter{f}) // 非致死：掉血帧（与技能命中同一条淤血线）
		}
		if killed && !src.byBuff {
			s.fireBuffCommand(attacker, cmdKillTarget, attacker, float64(dealt), 0)
		}
		sink.flush()
		if !killed && attackerPlayer != nil {
			s.npcWake(f, attacker.ID)
		}
		return float64(dealt)
	case script.KindPlayer:
		pl := s.playerByKey(defender.ID)
		if pl == nil {
			return 0
		}
		_, attackerName, _ := s.identOf(attacker)
		st := &pl.combat
		sink := s.sinkFor(pl)
		st.mu.Lock()
		s.ensureLiveLocked(st, pl)
		if st.live.down != 0 {
			// 倒地的人（重伤 / 休克，pvp.go）不掉血也不回血。
			st.mu.Unlock()
			return 0
		}
		dealt, bruise := 0, false
		if amount < 0 {
			// 回血吃淤血线（pvp.go）。
			st.live.hp = min(st.live.hp-amount, bruiseLine(&st.live))
		} else {
			dealt = min(amount, st.live.hp-1) // PvE 不把玩家打倒：保 1 点（倒地只有 PvP）
			st.live.hp -= dealt
			if attacker.Kind == script.KindPlayer && attacker != defender && dealt > 0 && st.live.hitHP > 0 {
				// 别的玩家造成的伤害（buff / 脚本）同样下移淤血线（pvp.go）。
				st.live.hitHP, bruise = max(st.live.hitHP-dealt/2, 0), true
			}
		}
		hp, hitHP := st.live.hp, st.live.hitHP
		// 比值帧只在跨档时发（pvp.go hpRatioChange）；要在锁里算，帧仍排在 m24 17 之后。
		var hitRatio int32
		hitRatioOK := false
		if bruise {
			hitRatio, hitRatioOK = st.live.hitRatioChange()
		}
		if r, ok := st.live.hpRatioChange(); ok {
			sink.priv("HPRatio", entergen.Int32Value(r))
		}
		sink.priv("HP", entergen.Int32Value(int32(hp)))
		st.mu.Unlock()
		if dealt > 0 {
			sink.custom(24, sink.playerObject(), entergen.CustomInt(17), entergen.CustomInt(int32(dealt)),
				entergen.CustomInt(0), entergen.CustomInt(0), entergen.CustomString(src.skill),
				entergen.CustomString(src.class), entergen.CustomString(pl.Name), entergen.CustomString(attackerName),
				entergen.CustomInt(int32(btoi(result.Crit))))
		}
		if bruise {
			if hitRatioOK {
				sink.priv("HitHPRatio", entergen.Int32Value(hitRatio))
			}
			sink.priv("HitHP", entergen.Int32Value(int32(hitHP)))
		}
		if !src.byBuff { // 玩家受击 614 BEDAMAGE（luabuff.go）
			s.fireBuffCommand(defender, cmdBeDamage, attacker, float64(dealt), 0)
			if dealt > 0 && attacker.Kind == script.KindNPC {
				s.autoSelectCombatTarget(pl, s.fighterByHandle(attacker.ID), sink)
			}
		}
		sink.flush()
		return float64(dealt)
	}
	return 0
}

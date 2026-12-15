package fssoloworld

// controllua.go 命中受控的 Lua 兜底：效果表里写了 Lua= 的行不走通用引擎，命中交给脚本
// （control.go 的补丁面——表能表达的不必写脚本，表表达不了的写这里）。
//
//	on_hit(self, skill, target, beat)   命中时调：self 出招的玩家、skill 这次施放的技能
//	                                    对象、target 受击者、beat 第几击（1 基）
//	nx_control(target, kind, ms)        脚本里给目标挂一处受控（种类 ID 见 ControlKind.xml；
//	                                    施法者取语境玩家；ms 时长毫秒，0 = 载体 buff 自带
//	                                    的生命期，再没有取种类缺省）
//	nx_get_hiteffect(skill)             查一招的效果行（表里怎么写的返回怎么写的；每行
//	                                    一张「列名 → 值」表：kind / enabled / durMS / chance /
//	                                    target / beat / buff / state / lua / cond / source / word
//	                                    / clause）
//
// NPC 打玩家的命中链没有 self（脚本以玩家为主体），不调脚本。

import (
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/hiteffect"
	"github.com/lizhanyin/9yin-server-go/internal/script"
)

// luaHitControl 指向兜底脚本的效果行：逐行调脚本的 on_hit。
func (s *Server) luaHitControl(v *controlVictim, control *castControl, attacker *Player, pos hitBeat) {
	if attacker == nil || control.skillObj == 0 {
		return
	}
	lua := s.combatLua()
	skill := script.Handle{Kind: script.KindHelper, Helper: script.HelperSkill, ID: control.skillObj}
	for _, e := range control.lua {
		fn := lua.vm.Function(e.Lua, "on_hit")
		if fn == nil {
			s.trace("combat: 兜底脚本 %s 没有 on_hit（%s 的 %s）", e.Lua, e.Skill, e.Kind)
			continue
		}
		prev := s.luaObjs.context()
		s.luaObjs.setContext(playerHandle(attacker))
		_, err := fn.Call(script.Ref(playerHandle(attacker)), script.Ref(skill), script.Ref(v.handle),
			script.Int(int64(pos.beat)))
		s.luaObjs.setContext(prev)
		if err != nil {
			s.trace("combat: 兜底脚本 %s on_hit 出错 client=%d: %v", e.Lua, attacker.Conn1, err)
		}
	}
}

// controlVictimOf 句柄对应的受控面（NPC / 玩家；别的类别或对象已不在返回 nil）。
func (s *Server) controlVictimOf(target script.Handle) *controlVictim {
	switch target.Kind {
	case script.KindNPC:
		if f := s.fighterByHandle(target.ID); f != nil {
			return npcVictim(f)
		}
	case script.KindPlayer:
		if pl := s.playerByKey(target.ID); pl != nil {
			return playerVictim(pl)
		}
	}
	return nil
}

// Control nx_control(target, 种类, 毫秒)：语境玩家给目标挂一处受控。载体用种类的兜底
// buff；位移类（击退 / 击飞）从语境玩家的位置推开。
func (w *combatWorld) Control(target script.Handle, kind string, ms int) bool {
	s := w.s
	self := s.luaObjs.context()
	caster := s.playerByKey(self.ID)
	if caster == nil || self.Kind != script.KindPlayer || kind == "" || ms < 0 {
		return false
	}
	v := s.controlVictimOf(target)
	if v == nil || !s.victimAlive(v) || s.hitEffects() == nil {
		return false
	}
	sink := s.sinkFor(caster)
	if v.npc != nil {
		sink.subject(v.npc)
	}
	s.applyControl(sink, v, kind, self, caster.roleState.Position, s.objectValue(self), ms)
	sink.flush()
	return true
}

// HitEffects nx_get_hiteffect(skill)：这个技能对象的效果行，全部都给（含关着的）。
func (w *combatWorld) HitEffects(skill script.Handle) []script.HitEffectRow {
	s := w.s
	aux := s.auxByHandle(skill.ID)
	cat := s.hitEffects()
	if aux == nil || aux.kind != script.HelperSkill || cat == nil {
		return nil
	}
	level := castSkillLevel(nil, aux.config)
	var out []script.HitEffectRow
	for _, e := range cat.All(aux.config, level) {
		out = append(out, script.HitEffectRow{
			"kind": script.String(e.Kind), "enabled": script.Bool(e.Enabled), "durMS": script.Int(int64(e.DurMS)),
			"chance": script.Int(int64(e.Chance)), "target": script.String(e.Target), "beat": script.String(e.Beat),
			"buff": script.String(e.Buff), "state": script.String(e.State), "lua": script.String(e.Lua),
			"cond": script.String(e.Cond), "source": script.String(e.Source), "word": script.String(e.Word),
			"clause": script.String(e.Clause),
		})
	}
	return out
}

// applyControl 给目标挂一处受控（nx_control；也是通用引擎之外唯一的入口）：种类按
// ControlKind.xml，载体用种类的兜底 buff。
func (s *Server) applyControl(sink *frameSink, v *controlVictim, kindID string, caster script.Handle,
	from [4]float64, attackerValue entergen.CustomValue, ms int) {
	cat := s.hitEffects()
	if cat == nil {
		return
	}
	kind, ok := cat.Kind(kindID)
	if !ok || !kind.Enabled {
		return
	}
	s.applyControlOne(sink, v, hiteffect.Effect{Skill: "nx_control", Kind: kindID, Enabled: true, DurMS: ms,
		Chance: 100, FromBeat: 1}, kind, caster, attackerValue, from, hitBeat{beat: 1})
}

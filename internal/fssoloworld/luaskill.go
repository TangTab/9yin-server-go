package fssoloworld

// luaskill.go 技能 → Lua：prepare / finish / break 三个钩子（黑金技能脚本契约，
// Res/lua/skill/SKILL常用函数.txt；before_hit / get_damage / after_hit 已在
// combathit.go）：
//
//	skill_prepare(self, skill, usetype, target, x, y, z)       受理之后、命中登记之前
//	skill_after_prepare(self, skill, usetype, target, x, y, z) 紧随其后
//	skill_finish(self, skill)                                   自然收招（finishCast）
//	skill_break(self, skill)                                    被打断（nx_break_any_flow / nx_stop）
//
// self＝玩家句柄、skill＝技能辅助对象句柄（st.skillObj；没有就现建，与命中链同
// 一个对象）；usetype 1＝技能道具链（m270）0＝招式（m211）；target＝目标句柄
// （没有＝空句柄）；x/y/z＝目标点（有目标取目标位，否则取施放位）。脚本路径
// 取技能对象身上的（建对象时的定义 LuaScript），收招 / 打断不重查目录。
//
// 钩子一律在 st.mu 之外调（钩子里 nx_query_property(self) 要进那把锁）。受理
// 之后还对施放者发 600 SKILL_BEGIN 命令（命令驱动的 buff，luabuff.go）。

import (
	"github.com/lizhanyin/9yin-server-go/internal/bufftrigger"
	"github.com/lizhanyin/9yin-server-go/internal/script"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

// ensureSkillAux 玩家当前施放的技能辅助对象（没有或换了技能就现建）。
func (s *Server) ensureSkillAux(pl *Player, def skilldata.Definition) (*auxObject, script.Handle) {
	st := &pl.combat
	st.mu.Lock()
	aux := s.auxByHandle(st.skillObj)
	if aux == nil || aux.config != def.ID {
		aux = &auxObject{kind: script.HelperSkill, config: def.ID, script: def.LuaScript,
			def: def, owner: playerHandle(pl), props: map[string]script.Value{}, records: map[string][][]script.Value{}}
		st.skillObj = s.registerAux(aux).ID
	}
	id := st.skillObj
	st.mu.Unlock()
	return aux, script.Handle{Kind: script.KindHelper, Helper: script.HelperSkill, ID: id}
}

// skillLuaCall 调技能脚本钩子（脚本路径取技能对象身上的；脚本缺席 / 无此函数＝
// 无事；出错只留痕）。
func (s *Server) skillLuaCall(pl *Player, aux *auxObject, skill script.Handle, fn string, extra ...script.Value) {
	lua := s.combatLua()
	if lua == nil || lua.vm == nil || aux == nil || aux.script == "" {
		return
	}
	f := lua.vm.Function(aux.script, fn)
	if f == nil {
		return
	}
	prev := s.luaObjs.context()
	s.luaObjs.setContext(playerHandle(pl))
	defer s.luaObjs.setContext(prev)
	args := append([]script.Value{script.Ref(playerHandle(pl)), script.Ref(skill)}, extra...)
	if _, err := f.Call(args...); err != nil {
		s.trace("skill lua: %s.%s 出错 client=%d: %v", aux.config, fn, pl.Conn1, err)
	}
}

// luaSkillTarget 目标句柄（按 wire 身份找 NPC 战斗体；没有＝空句柄）。
func (s *Server) luaSkillTarget(cast skillCast) (script.Handle, *npcFighter) {
	if !cast.hasTarget {
		return script.NullHandle, nil
	}
	if f := s.luaFighterByIdent(cast.targetID, cast.targetOwner); f != nil {
		return npcHandle(f), f
	}
	return script.NullHandle, nil
}

// luaFighterByIdent 按 wire 身份找 NPC 战斗体。
func (s *Server) luaFighterByIdent(objectID, ownerID uint32) *npcFighter {
	s.combatMu.Lock()
	defer s.combatMu.Unlock()
	for _, f := range s.fighters {
		if f.spawn.ObjectID == objectID && f.spawn.OwnerID == ownerID {
			return f
		}
	}
	return nil
}

// skillLuaPrepare 受理之后：skill_prepare → skill_after_prepare → 600 SKILL_BEGIN。
func (s *Server) skillLuaPrepare(pl *Player, def skilldata.Definition, cast skillCast) {
	aux, skill := s.ensureSkillAux(pl, def)
	useType, x, y, z := int64(0), float64(cast.x), float64(cast.y), float64(cast.z)
	if cast.item {
		useType = 1
	}
	target, fighter := s.luaSkillTarget(cast)
	if fighter != nil {
		fighter.mu.Lock()
		x, y, z = fighter.pos[0], fighter.pos[1], fighter.pos[2]
		fighter.mu.Unlock()
	}
	extra := []script.Value{script.Int(useType), script.Ref(target), script.Float(x), script.Float(y), script.Float(z)}
	s.skillLuaCall(pl, aux, skill, "skill_prepare", extra...)
	s.skillLuaCall(pl, aux, skill, "skill_after_prepare", extra...)
	s.fireBuffCommand(playerHandle(pl), cmdSkillBegin, playerHandle(pl), 0, 0)
	// 事件触发（bufftrigger.go）：出招的 cast，与 600 SKILL_BEGIN 同刻；帧走自己的汇。
	sink := s.sinkFor(pl)
	s.fireTriggers(sink, triggerEvent{event: bufftrigger.EventCast, owner: pl, other: target, skill: def.ID, dmg: def.DamageType})
	sink.flush()
}

// skillLuaFinish 自然收招（broken=false）/ 被打断（true）：skill_finish / skill_break
// （st.mu 之外调；技能对象还是当前施放的那个）。
func (s *Server) skillLuaFinish(pl *Player, def skilldata.Definition, broken bool) {
	if def.ID == "" {
		return
	}
	aux, skill := s.ensureSkillAux(pl, def)
	s.skillLuaCall(pl, aux, skill, map[bool]string{true: "skill_break", false: "skill_finish"}[broken])
}

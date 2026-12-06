package fssoloworld

// clonelua.go 副本玩法层（设计书 §十；M7）：引擎在 Go、玩法在脚本。
//
// 双路发射（六个点）：事件先上九阴事件总线（触发器管线可消费，events.go
// 的 OnClone* 族），再进 Lua 宿主回调——脚本按配置串路由：脚本根
// clone/<目录名>（如 clone/clone003）里的全局函数：
//
//	on_clone_enter(self, dir, level)
//	on_clone_npc_killed(self, config_id)
//	on_clone_stage_cleared(self, stage)   返回真值＝接管推进节奏（默认引擎
//	                                     不再自动揭示下一阶段；通关收尾不受
//	                                     接管抑制，防悬挂实例）
//	on_clone_col_cleared(self, col_id, progress)
//	on_clone_pass(self, dir, level)
//	on_clone_leave(self, dir, level)
//
// 能力面 nx_* 见 script.CloneHost（luahost_world.go 的实现）；实例内生成
// （§6.6.5）走 luaSpawnCloneInstance——脚本生成的对象进实例目录（揭示 /
// 关推进 / 死亡集同实例成员都看得见），不是玩家私有动态表。
//
// 钩子一律在 st.mu 外调（事件循环上执行；与 tasklua/luabuff 同纪律）。

import (
	"errors"
	"fmt"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/eventbus"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/script"
)

// cloneLuaKey 副本玩法脚本键（clone/<目录名>；脚本根有这份才发 Lua 路）。
func (s *Server) cloneLuaKey(dir string) string {
	key := "clone/" + strings.ToLower(dir)
	if s.luaHasScript(key) {
		return key
	}
	return ""
}

// cloneFire 事件总线半边（触发器管线；self＝语境玩家）。
func (s *Server) cloneFire(pl *Player, event string, args ...eventbus.Var) {
	s.firePlayerEvent(pl, event, args)
}

// cloneLua Lua 回调半边。返回（有脚本, 回调在, 返回值, 错误）——回调不在
// 时 ok=false（静默，最常见的没写脚本）。
func (s *Server) cloneLua(pl *Player, dir, fn string, args ...script.Value) (present bool, truthy bool) {
	key := s.cloneLuaKey(dir)
	if key == "" || pl == nil {
		return false, false
	}
	lua := s.combatLua()
	if lua == nil || lua.vm == nil {
		return false, false
	}
	f := lua.vm.Function(key, fn)
	if f == nil {
		return false, false
	}
	prev := s.luaObjs.context()
	s.luaObjs.setContext(playerHandle(pl))
	defer s.luaObjs.setContext(prev)
	out, err := f.Call(append([]script.Value{script.Ref(playerHandle(pl))}, args...)...)
	if err != nil {
		s.trace("clone lua: %s.%s 出错 client=%d: %v", key, fn, pl.Conn1, err)
		return true, false
	}
	return true, len(out) > 0 && out[0].Truthy()
}

// ---- 六个发射点 ----

// cloneEventEnter 进本成功（cloneEnterResume 尾）。
func (s *Server) cloneEventEnter(pl *Player, inst *cloneInstance) {
	s.cloneFire(pl, eventOnCloneEnter, inst.dir, inst.level)
	s.cloneLua(pl, inst.dir, "on_clone_enter", script.String(inst.dir), script.Int(int64(inst.level)))
}

// cloneEventNpcKilled 副本内 NPC 死亡（cloneOnNpcDeath；推进判定之前）。
// killer 可空（持续伤害致死）——回落实例首位成员做语境。
func (s *Server) cloneEventNpcKilled(inst *cloneInstance, killer *Player, configID string) {
	pl := killer
	if pl == nil {
		for _, member := range inst.members {
			pl = member
			break
		}
	}
	if pl == nil {
		return
	}
	s.cloneFire(pl, eventOnCloneNpcKilled, configID)
	s.cloneLua(pl, inst.dir, "on_clone_npc_killed", script.String(configID))
}

// cloneEventStageCleared 阶段肃清：Lua 回调返回真值＝接管推进节奏（不自动
// 揭示下一组、stageIdx 不前移——脚本自己管）。总线事件照发。
func (s *Server) cloneEventStageCleared(inst *cloneInstance, stage int) bool {
	pl := inst.firstMember()
	if pl == nil {
		return false
	}
	s.cloneFire(pl, eventOnCloneStageCleared, stage)
	_, truthy := s.cloneLua(pl, inst.dir, "on_clone_stage_cleared", script.Int(int64(stage)))
	return truthy
}

// cloneEventColCleared 关通关（推进之后）。
func (s *Server) cloneEventColCleared(inst *cloneInstance, colID string, progress int) {
	if pl := inst.firstMember(); pl != nil {
		s.cloneFire(pl, eventOnCloneColCleared, colID, progress)
		s.cloneLua(pl, inst.dir, "on_clone_col_cleared", script.String(colID), script.Int(int64(progress)))
	}
}

// cloneEventPass 通关（收尾不受接管抑制）。
func (s *Server) cloneEventPass(inst *cloneInstance) {
	if pl := inst.firstMember(); pl != nil {
		s.cloneFire(pl, eventOnClonePass, inst.dir, inst.level)
		s.cloneLua(pl, inst.dir, "on_clone_pass", script.String(inst.dir), script.Int(int64(inst.level)))
	}
}

// cloneEventLeave 离开／断线（销毁之前；此时实例目录还在，脚本还能读）。
func (s *Server) cloneEventLeave(pl *Player, inst *cloneInstance) {
	s.cloneFire(pl, eventOnCloneLeave, inst.dir, inst.level)
	s.cloneLua(pl, inst.dir, "on_clone_leave", script.String(inst.dir), script.Int(int64(inst.level)))
}

// firstMember 实例首位成员（单人一期就是本人；空＝nil）。
func (inst *cloneInstance) firstMember() *Player {
	for _, pl := range inst.members {
		return pl
	}
	return nil
}

// ---- 实例内生成（§6.6.5） ----

// luaSpawnCloneInstance 实例目录里生成一只（脚本 nx_create_obj 在实例语境
// 的路由目标）：对象号取实例目录 ident 续分、登记目录 owners、物化帧发已
// 入场的成员。Once 语义由脚本侧 LifeTime/ParentNpc 簿记（官服原件口径），
// 引擎只管「生在实例里、同实例成员都看得见」。
func (s *Server) luaSpawnCloneInstance(inst *cloneInstance, configID string, pos [4]float64) (npcfeed.Spawn, error) {
	root := npcfeed.ResolveRoot()
	if root == "" {
		return npcfeed.Spawn{}, errors.New("NPC 数据根缺席")
	}
	templates, combat, err := npcfeed.LoadStore(root)
	if err != nil {
		return npcfeed.Spawn{}, err
	}
	spawn, err := npcfeed.SpawnFromTemplate(templates, combat, configID, nil, nil, 0,
		float32(pos[0]), float32(pos[1]), float32(pos[2]), float32(pos[3]))
	if err != nil {
		return npcfeed.Spawn{}, err
	}
	catalog := s.sceneNPCCatalog(inst.key)
	if catalog.ident != nil {
		var ok bool
		if spawn.ObjectID, spawn.OwnerID, ok = catalog.ident.Alloc(npcfeed.SceneIdentNPCUnits); !ok {
			return npcfeed.Spawn{}, fmt.Errorf("实例 %s 序号越出官服形态上限", inst.key)
		}
	} else {
		var err2 error
		if spawn.ObjectID, spawn.OwnerID, err2 = s.dynamic.allocFixed(); err2 != nil {
			return npcfeed.Spawn{}, err2
		}
	}
	spawn.Once = true // 脚本生成的对象死一次就没（官服 LifeTime 簿记的引擎侧下限）
	catalog.combatMu.Lock()
	catalog.spawns = append(catalog.spawns, spawn)
	catalog.owners[spawn.ObjectID] = spawn.OwnerID
	catalog.combatMu.Unlock()
	frames, err := npcfeed.Frames([]npcfeed.Spawn{spawn}, npcForm())
	if err != nil {
		return npcfeed.Spawn{}, err
	}
	for _, member := range inst.membersSnapshot() {
		if member.State != PlOnline {
			continue
		}
		member.npcMu.Lock()
		entered := member.npcVisible != nil && member.npcScene == inst.key
		if entered {
			member.npcVisible[spawn.ObjectID] = true
		}
		member.npcMu.Unlock()
		if !entered {
			continue
		}
		for _, frame := range frames {
			s.sendToClient(member, frame)
		}
	}
	s.trace("clone lua: 实例 %s 生成 %s obj=%X（成员 %d）", inst.key, configID, spawn.ObjectID, len(inst.members))
	return spawn, nil
}

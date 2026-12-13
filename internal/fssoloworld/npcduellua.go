package fssoloworld

// npcduellua.go NPC 对打的 Lua 宿主面（script.NpcDuelHost / script.CountBeater）与
// 任务演出钩子。引擎在 npcduel.go，这里只做句柄解析与调用纪律。
//
//	nx_npc_fight(attacker, target [, delay]) attacker 去打 target（NPC 或玩家）；delay 毫秒
//	                                   后才出手（等的这段只发现、不出手）
//	nx_npc_fight_each(a, b [, delay])    互打
//	nx_npc_stop_fight(npc)             停手脱战
//	nx_npc_target(npc)                 当前的对手
//	nx_moveto(npc, x, y, z, orient)    NPC 跑到本场景的某点
//	nx_destroy_self(npc)               注销脚本建的 NPC 运行时对象
//	nx_add_countbeat(owner, "函数名", 间隔毫秒, 次数)
//	                                   到点调**发起调用的那份脚本**里的函数，收一个参数 owner
//
// 任务演出钩子（脚本定位与 tasklua.go 同一套候选名；脚本没定义就是没钩子；调用点在
// 任务流的 taskMu 段内——同 taskLuaHook，钩子里别调会再拿 taskMu 的接口）：
//
//	on_task_wait(player, taskid, step, count)   到点站定、出怪之前（taskspawn.go）
//	on_task_spawn(player, taskid, step, npc…)   怪刷出来之后，对象按序跟在后面

import (
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/script"
	"github.com/lizhanyin/9yin-server-go/internal/taskdata"
)

// ---- NpcDuelHost ----

// NpcFight nx_npc_fight / nx_npc_fight_each。delayMS > 0 时到点才出手（npcduel.go
// npcHoldOrder：等的这段只做发现、不出手）。目标是玩家时同索敌发现（登记交手、
// 发现簇）；目标能打就会还手，mutual 时双方立刻互为对手。
func (w *combatWorld) NpcFight(attacker, target script.Handle, mutual bool, delayMS int) bool {
	s := w.s
	if delayMS < 0 || delayMS > countBeatMaxMS {
		return false
	}
	delay := time.Duration(delayMS) * time.Millisecond
	a := s.fighterByHandle(attacker.ID)
	if a == nil || a.isDead() {
		return false
	}
	if target.Kind == script.KindNPC {
		return s.npcEngageAfter(a, s.fighterByHandle(target.ID), mutual, true, delay)
	}
	if passive(a.spawn) {
		// 打玩家走 npcThink 那条决策链，它见了不还手的直接返回、永不脱战：不还手的
		// 只能被脚本指去打 NPC。
		return false
	}
	if delay > 0 {
		return s.npcHoldOrder(a, delay, "去打玩家", func(*Server) bool { return w.npcFightPlayer(a, target) })
	}
	return w.npcFightPlayer(a, target)
}

// npcFightPlayer 让 a 去打这个玩家：同索敌发现（登记交手、发现簇）。原先在打 NPC
// 的，在途的起手作废、挨打的那只当拍脱身；在身的延时指令被这条新指令覆盖。
func (w *combatWorld) npcFightPlayer(a *npcFighter, target script.Handle) bool {
	s := w.s
	pl := w.playerOf(target)
	if pl == nil || pl.State != PlOnline || playerScene(pl) != a.scene {
		return false
	}
	s.npcHoldClear(a)
	s.npcDropCast(a)
	s.npcForgetNPC(a)
	woken := a.logicState() == logicNormal
	s.npcWake(a, persistKey(pl.Conn1, pl.Conn2))
	if woken {
		s.npcFoundPlayer(a, pl)
	}
	return true
}

// NpcStopFight nx_npc_stop_fight。
func (w *combatWorld) NpcStopFight(npc script.Handle) bool {
	f := w.s.fighterByHandle(npc.ID)
	if f == nil {
		return false
	}
	w.s.npcStopFight(f)
	return true
}

// NpcTarget nx_npc_target：当前的对手（玩家或 NPC；没有回空句柄）。
func (w *combatWorld) NpcTarget(npc script.Handle) script.Handle {
	f := w.s.fighterByHandle(npc.ID)
	if f == nil {
		return script.NullHandle
	}
	f.mu.Lock()
	target := f.target
	f.mu.Unlock()
	switch {
	case target == 0:
		return script.NullHandle
	case npcTargetIsNPC(target):
		if t := w.s.fighterByHandle(target &^ npcTargetNPC); t != nil && !t.isDead() {
			return npcHandle(t)
		}
	default:
		if pl := w.s.playerByKey(target); pl != nil {
			return playerHandle(pl)
		}
	}
	return script.NullHandle
}

// NpcMoveTo nx_moveto 认 NPC：跑到本场景的某点（服务端挪玩家位置的帧方言仍无样本，
// 玩家句柄照旧走 SceneActions.MoveTo）。
func (w *combatWorld) NpcMoveTo(npc script.Handle, x, y, z, orient float64) bool {
	f := w.s.fighterByHandle(npc.ID)
	if f == nil || f.isDead() {
		return false
	}
	return w.s.npcTravelTo(f, [4]float64{x, y, z, orient}, false)
}

// NpcDestroy nx_destroy_self 认 NPC：注销脚本建的运行时对象（发 0x0E）。摆放的
// 场景 NPC 不归脚本删；还在打人的先停手。
func (w *combatWorld) NpcDestroy(npc script.Handle) bool {
	s := w.s
	f := s.fighterByHandle(npc.ID)
	if f == nil {
		return false
	}
	if _, ok := s.dynamic.spawnOf(f.scene, f.spawn.ObjectID); !ok {
		return false
	}
	s.npcStopFight(f)
	return s.releaseDynamic(f.spawn.ObjectID, true)
}

// ---- CountBeater ----

const (
	// countBeatMinMS 心跳间隔下限（再短没有意义，也防脚本写出忙循环）。
	countBeatMinMS = 50
	// countBeatMaxMS 心跳间隔上限（10 分钟）。
	countBeatMaxMS = 10 * 60 * 1000
)

// AddCountBeat nx_add_countbeat(owner, 函数名, 间隔毫秒, 次数)：每隔 intervalMS 调一次
// key 脚本里的 callback，共 count 次（≤0＝一直跳；owner 不在了即停——玩家下线、
// NPC 注销）。callback 在发起调用的那份脚本的环境里找（script.VM.callingScript）；
// 找不到按失败。
func (w *combatWorld) AddCountBeat(owner script.Handle, key, callback string, intervalMS, count int) bool {
	s := w.s
	lua := s.combatLua()
	if lua == nil || lua.vm == nil || callback == "" || intervalMS < countBeatMinMS || intervalMS > countBeatMaxMS {
		return false
	}
	fn := lua.vm.Function(key, callback)
	if fn == nil {
		s.traceOnceLua("countbeat:"+key+":"+callback, "nx_add_countbeat 回调不在脚本里（%s.%s）", key, callback)
		return false
	}
	interval := time.Duration(intervalMS) * time.Millisecond
	left := count
	var beat func()
	beat = func() {
		if owner.Kind == script.KindPlayer && w.playerOf(owner) == nil {
			return // 归属它的玩家已经不在线：停
		}
		if owner.Kind == script.KindNPC && s.fighterByHandle(owner.ID) == nil {
			return // 归属它的 NPC 已经不在了（注销 / 换了战斗体）：停，别留一条永远跳的定时器
		}
		prev := s.luaObjs.context()
		if owner.Kind == script.KindPlayer {
			s.luaObjs.setContext(owner) // 钩子语境＝发起它的玩家（nx_create_obj 等按它取场景）
		}
		_, err := fn.Call(script.Ref(owner))
		s.luaObjs.setContext(prev)
		if err != nil {
			s.trace("lua host: nx_add_countbeat %s.%s 出错: %v", key, callback, err)
			return
		}
		if left > 0 {
			left--
			if left == 0 {
				return
			}
		}
		s.after(interval, beat)
	}
	s.after(interval, beat)
	return true
}

// ---- 任务演出钩子 ----

const (
	hookTaskWait  = "on_task_wait"
	hookTaskSpawn = "on_task_spawn"
)

// taskStageHook 调任务演出钩子：(player, taskid, step, extra…)。脚本定位同
// taskLuaHook（tasklua.go taskScriptKeys）：专属脚本没定义该函数＝无钩子。调用点
// 在任务流的 taskMu 段内——钩子里写任务流的调用照旧经 luaDefer 推迟。
func (s *Server) taskStageHook(pl *Player, task taskdata.Task, step int, fn string, extra ...script.Value) {
	lua := s.combatLua()
	if lua == nil || lua.vm == nil || pl == nil || !pl.haveRoleState || task.ID <= 0 {
		return
	}
	for _, key := range taskScriptKeys(task) {
		if !lua.vm.HasScript(key) {
			continue
		}
		f := lua.vm.Function(key, fn)
		if f == nil {
			return
		}
		args := append([]script.Value{script.Ref(playerHandle(pl)), script.Int(int64(task.ID)), script.Int(int64(step))}, extra...)
		prev := s.luaObjs.context()
		s.luaObjs.setContext(playerHandle(pl))
		_, err := f.Call(args...)
		s.luaObjs.setContext(prev)
		if err != nil {
			s.trace("task lua: %s.%s 出错 client=%d: %v", key, fn, pl.Conn1, err)
			return
		}
		s.trace("task lua: %s.%s task=%d step=%d client=%d", key, fn, task.ID, step, pl.Conn1)
		return
	}
}

// taskStageFire 发演出钩子（taskspawn.go 在任务段内调）。与 taskLuaHook 同纪律：
// 钩子本身就在 taskMu 段内跑，钩子里写任务流的调用照旧经 luaDefer 推迟。脚本没
// 定义这个钩子什么都不做。
func (s *Server) taskStageFire(pl *Player, task taskdata.Task, step int, fn string, extra ...script.Value) {
	s.taskStageHook(pl, task, step, fn, extra...)
}

// ---- 宿主能力面的编译期断言 ----

var (
	_ script.NpcDuelHost = (*combatWorld)(nil)
	_ script.CountBeater = (*combatWorld)(nil)
)

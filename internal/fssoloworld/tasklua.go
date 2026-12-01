package fssoloworld

// tasklua.go 任务 → Lua（黑金任务脚本契约，Res/lua/task/任务脚本编写教程.txt）：
//
//	Task_Accept_Condition(player, npc, taskid)   接取前判定：返回 0＝拒接
//	Task_After_Accept(player, npc, taskid)       接取簇下发完之后
//	Task_Complete_Condition(player, npc, taskid) 提交前判定：返回 0＝拒交
//	Task_After_Complete(player, npc, taskid)     完成簇下发完之后
//	on_complete_step(player, task_id, subFuncId, subFuncType, subFuncOrder)  一步记满之后
//	on_task_giveup / on_task_failed              放弃 / 失败（宿主没有放弃任务的入口，这两个
//	                                              暂无调用点，分派面已留）
//
// 脚本定位：任务表的 LuaScript 列写的是 task\task<id>.lua；宿主任务目录没有这一
// 列，按号推候选名 task/task<id> → task/task_<id> → task/task_s_<id> →
// task/task_o_<id>（语料里的三种变体），都没有回落缺省模板 task/task（官方
// 口径：没写专属脚本的任务都跑模板）。候选按脚本清单判存在（script.VM.HasScript，
// 不逐个读盘）。
//
// 出错口径：条件钩子出错按放行（fail-open——脚本坏了不该把任务流卡死），其余
// 钩子出错只留痕；脚本层自身的隔离（出错只禁用那一份脚本）在 script.VM。
//
// 调用点都在任务流的 taskMu 段内（taskrecord.go）：钩子里 nx_accept_task 一类
// 写任务流的调用经 luaDefer 推迟到本段之后，不自锁。

import (
	"strconv"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/script"
)

// taskLuaHooks 任务钩子名。
const (
	hookAcceptCondition = "Task_Accept_Condition"
	hookAfterAccept     = "Task_After_Accept"
	hookCompleteCond    = "Task_Complete_Condition"
	hookAfterComplete   = "Task_After_Complete"
	hookCompleteStep    = "on_complete_step"
	hookGiveUp          = "on_task_giveup"
	hookFailed          = "on_task_failed"
)

// taskScriptKeys 任务号的候选脚本键（见文件头）。
func taskScriptKeys(taskID int) []string {
	id := strconv.Itoa(taskID)
	return []string{"task/task" + id, "task/task_" + id, "task/task_s_" + id, "task/task_o_" + id, "task/task"}
}

// taskLuaHook 调任务钩子。npc 是触发它的 NPC（零值＝没有 NPC 上下文，脚本侧
// nx_exists(npc) 为假）。返回（钩子返回的整数, 是否调到了, 错误）。
func (s *Server) taskLuaHook(pl *Player, npc entergen.Identity, taskID int, fn string, extra ...script.Value) (int, bool, error) {
	lua := s.combatLua()
	if lua == nil || lua.vm == nil || pl == nil || !pl.haveRoleState {
		return 0, false, nil
	}
	for _, key := range taskScriptKeys(taskID) {
		if !lua.vm.HasScript(key) {
			continue
		}
		f := lua.vm.Function(key, fn)
		if f == nil {
			return 0, false, nil // 这份脚本没定义该函数＝无钩子（专属脚本是权威，不再回落模板）
		}
		npcValue := script.Ref(script.NullHandle)
		if npc.ObjectID != 0 {
			if h, ok := s.luaNpcHandle(npc); ok {
				npcValue = script.Ref(h)
			}
		}
		// (player, npc, taskid) 是四个 Task_* 钩子的参数表；on_complete_step /
		// on_task_giveup / on_task_failed 没有 npc：(player, taskid, …)。
		head := []script.Value{script.Ref(playerHandle(pl)), npcValue, script.Int(int64(taskID))}
		if fn == hookCompleteStep || fn == hookGiveUp || fn == hookFailed {
			head = []script.Value{script.Ref(playerHandle(pl)), script.Int(int64(taskID))}
		}
		args := append(head, extra...)
		prev := s.luaObjs.context()
		s.luaObjs.setContext(playerHandle(pl))
		out, err := f.Call(args...)
		s.luaObjs.setContext(prev)
		if err != nil {
			s.trace("task lua: %s.%s 出错 client=%d: %v", key, fn, pl.Conn1, err)
			return 0, true, err
		}
		result := int64(0)
		if len(out) > 0 {
			result = out[0].IntValue()
		}
		if fn == hookAfterAccept || fn == hookAfterComplete || fn == hookCompleteStep {
			s.trace("task lua: %s.%s task=%d client=%d", key, fn, taskID, pl.Conn1)
		}
		return int(result), true, nil
	}
	return 0, false, nil
}

// luaNpcHandle NPC 的 wire 身份 → 句柄（战斗体在表里才有）。
func (s *Server) luaNpcHandle(npc entergen.Identity) (script.Handle, bool) {
	s.combatMu.Lock()
	var found *npcFighter
	for _, f := range s.fighters {
		if f.spawn.ObjectID == npc.ObjectID && f.spawn.OwnerID == npc.OwnerID {
			found = f
			break
		}
	}
	s.combatMu.Unlock()
	if found == nil {
		return script.NullHandle, false
	}
	return npcHandle(found), true
}

// taskLuaAllow 条件钩子：返回 false＝拒。脚本缺席 / 出错按放行。
func (s *Server) taskLuaAllow(pl *Player, npc entergen.Identity, taskID int, fn string) bool {
	result, called, err := s.taskLuaHook(pl, npc, taskID, fn)
	if err != nil {
		return true
	}
	if called && result == 0 {
		s.trace("task lua: 任务 %d 被 %s 拒绝 client=%d", taskID, fn, pl.Conn1)
		return false
	}
	return true
}

// taskLuaAcceptCondition 接取前判定。
func (s *Server) taskLuaAcceptCondition(pl *Player, taskID int) bool {
	return s.taskLuaAllow(pl, entergen.Identity{}, taskID, hookAcceptCondition)
}

// taskLuaCompleteCondition 提交前判定。
func (s *Server) taskLuaCompleteCondition(pl *Player, npc entergen.Identity, taskID int) bool {
	return s.taskLuaAllow(pl, npc, taskID, hookCompleteCond)
}

// taskLuaAfterAccept 接取簇下发完之后。
func (s *Server) taskLuaAfterAccept(pl *Player, npc entergen.Identity, taskID int) {
	s.taskLuaHook(pl, npc, taskID, hookAfterAccept)
}

// taskLuaAfterComplete 完成簇下发完之后。
func (s *Server) taskLuaAfterComplete(pl *Player, npc entergen.Identity, taskID int) {
	s.taskLuaHook(pl, npc, taskID, hookAfterComplete)
}

// taskLuaCompleteStep 一步记满之后：(player, task_id, subFuncId, subFuncType, subFuncOrder)。
func (s *Server) taskLuaCompleteStep(pl *Player, npc entergen.Identity, taskID int, subFuncID, subFuncType, subFuncOrder int) {
	s.taskLuaHook(pl, npc, taskID, hookCompleteStep, script.Int(int64(subFuncID)), script.Int(int64(subFuncType)), script.Int(int64(subFuncOrder)))
}

// ---- 宿主能力面的编译期断言（internal/script 扩展面在 combatWorld / 玩家对象上齐了） ----

var (
	_ script.TaskHost     = (*combatWorld)(nil)
	_ script.IDResolver   = (*combatWorld)(nil)
	_ script.SceneActions = (*combatWorld)(nil)
	_ script.ClientUI     = (*combatWorld)(nil)
	_ script.MiscHost     = (*combatWorld)(nil)

	_ script.RecordTable   = (*playerObject)(nil)
	_ script.DataStore     = (*playerObject)(nil)
	_ script.Container     = (*playerObject)(nil)
	_ script.DataStore     = (*auxObject)(nil)
	_ script.ItemContainer = (*containerObject)(nil)
	_ script.Object        = (*itemObject)(nil)
)

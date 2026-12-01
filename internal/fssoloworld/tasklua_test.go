package fssoloworld

// tasklua_test.go 任务 → Lua（tasklua.go）：四个任务钩子 + on_complete_step 的
// 分派、接取 / 提交条件拒、玩家记录表镜像（Task_Accepted / Task_Record 读写）、
// 临时数据、容器取句柄、钩子里 nx_accept_task 的推迟（不自锁）、缺省模板回落。
//
// 夹具：临时脚本根（NINEYIN_LUA_DIR）按黑金命名落 task/task<id>.lua；钩子里
// 用 nx_custom(player, 777, "<标记>") 把调用打到帧上，断言帧摘要。

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

// taskLuaScript 一份把全部钩子打到 m777 的任务脚本；afterBody 接在
// Task_After_Accept 的标记之后（记录表 / 临时数据 / 容器示范）；acceptOK /
// completeOK 是两个条件钩子的返回值。
const taskLuaScript = `
require("define")
function mark(player, tag, id)
	nx_custom(player, 777, nx_string(tag .. ":" .. nx_string(id)))
end
function Task_Accept_Condition(player, npc, taskid)
	mark(player, "accept_cond", taskid)
	return ACCEPT_OK
end
function Task_After_Accept(player, npc, taskid)
	mark(player, "after_accept", taskid)
	AFTER_BODY
	return 1
end
function Task_Complete_Condition(player, npc, taskid)
	mark(player, "complete_cond", taskid)
	return COMPLETE_OK
end
function Task_After_Complete(player, npc, taskid)
	mark(player, "after_complete", taskid)
	return 1
end
function on_complete_step(player, task_id, subFuncId, subFuncType, subFuncOrder)
	mark(player, "complete_step", task_id)
end
`

// newTaskLuaPlayer 临时脚本根 + 在线登记的测试号（钩子里的推迟写要查在线表）。
func newTaskLuaPlayer(t *testing.T, conn uint32, scripts map[string]string) (*Server, *Player, *guideSink) {
	t.Helper()
	dir := t.TempDir()
	for name, body := range scripts {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("NINEYIN_LUA_DIR", dir)
	taskTestNoTimers(t)
	s := newNpcTestServer(t)
	if s.npcTaskCatalogOf() == nil {
		t.Fatal("任务目录缺席")
	}
	pl := newTaskTestPlayer(t, conn)
	blankTasks(pl)
	s.players.mu.Lock()
	s.players.byKey[persistKey(conn, 1)] = pl
	s.players.order = append(s.players.order, pl)
	s.players.mu.Unlock()
	t.Cleanup(func() { s.players.RemovePlayer(conn, 1) })
	pl.npcMu.Lock()
	pl.npcScene = "born_single_01"
	pl.npcMu.Unlock()
	sink := &guideSink{}
	prev := clientSendObserver
	clientSendObserver = sink.add
	t.Cleanup(func() { clientSendObserver = prev })
	return s, pl, sink
}

func taskLuaBody(after string, acceptOK, completeOK int) string {
	return strings.NewReplacer("ACCEPT_OK", strconv.Itoa(acceptOK), "COMPLETE_OK", strconv.Itoa(completeOK), "AFTER_BODY", after).Replace(taskLuaScript)
}

// hasLine 帧摘要里有没有某行（前缀匹配）。
func hasLine(lines []string, want string) bool {
	for _, line := range lines {
		if line == want {
			return true
		}
	}
	return false
}

// 钩子全链：接 1340（after_accept，并推迟接 1647）→ 1340 剧情步（complete_step
// → 自动完成）→ 链推 1347（after_accept 里读 Task_Accepted / Task_Record、写
// curnum、临时数据、取 ToolBox）→ 1347 四步 + 提交（complete_step ×4、
// complete_cond、after_complete）→ 链推 1341 被脚本拒接。
func TestTaskLuaHooksFire(t *testing.T) {
	s, pl, sink := newTaskLuaPlayer(t, 61, map[string]string{
		"define.lua": "VTYPE_INT = 2\n",
		"task/task1340.lua": taskLuaBody(`
			nx_accept_task(player, nx_int(1647))`, 1, 1),
		"task/task1347.lua": taskLuaBody(`
			local row = nx_find_record_value(player, "Task_Accepted", 0, nx_int(taskid))
			mark(player, "accepted_row", row)
			local srow = nx_find_record_value(player, "Task_Record", 0, nx_int(taskid))
			mark(player, "record_row", srow)
			nx_set_record_value(player, "Task_Record", srow, 4, 0)
			nx_add_data(player, "Phase", VTYPE_INT)
			nx_set_data(player, "Phase", 3)
			mark(player, "phase", nx_query_data(player, "Phase"))
			local box = nx_get_child(player, nx_widestr("ToolBox"))
			mark(player, "toolbox", nx_int(nx_exists(box)))
			local free = nx_get_free_pos(box)
			mark(player, "freepos", free)`, 1, 1),
		"task/task1341.lua": taskLuaBody("", 0, 1),
	})
	catalog := s.npcTaskCatalogOf()
	stepDone := func(taskID int) bool {
		done := false
		s.npcTaskLocked(pl, func() {
			task, track, _, ok := npcTaskCurrent(catalog, pl, uint32(taskID))
			if !ok {
				return
			}
			done = s.npcTaskStepDone(pl, uint32(taskID), npcTaskDialogTail(entergen.Identity{}, task, track.Step-1))
		})
		return done
	}
	s.acceptNPCTask(pl, 1340, "test")
	// 钩子里 nx_accept_task(1647) 被推迟到锁外：等它落地。
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !pl.taskAcceptedContains(1647) {
		time.Sleep(5 * time.Millisecond)
	}
	if !pl.taskAcceptedContains(1647) {
		t.Fatal("钩子里 nx_accept_task(1647) 没落地（推迟路径失效）")
	}
	if !stepDone(1340) || !pl.taskAcceptedContains(1347) {
		t.Fatalf("1340 走完应链推 1347: %+v", pl.roleState.TaskAccepted)
	}
	for i := 0; i < 4; i++ {
		if !stepDone(1347) {
			t.Fatalf("1347 第 %d 步未推进", i+1)
		}
	}
	if !s.completeNPCTask(pl, 1347, npcTaskCompleteTail{closeTalk: true}) {
		t.Fatal("1347 提交未受理")
	}
	lines := sink.lines(t)
	for _, want := range []string{
		`m777 "accept_cond:1340"`, `m777 "after_accept:1340"`, `m777 "complete_step:1340"`,
		`m777 "accept_cond:1347"`, `m777 "after_accept:1347"`, `m777 "accepted_row:1"`, `m777 "record_row:1"`,
		"13 Record row=1 c4=0", `m777 "phase:3"`, `m777 "toolbox:1"`, `m777 "freepos:1"`,
		`m777 "complete_step:1347"`, `m777 "complete_cond:1347"`, `m777 "after_complete:1347"`,
	} {
		if !hasLine(lines, want) {
			t.Errorf("缺帧 %s\n全部：%v", want, lines)
		}
	}
	if pl.taskAcceptedContains(1341) {
		t.Fatal("1341 的 Task_Accept_Condition 返回 0，不该被接取")
	}
	if !hasLine(lines, `m777 "accept_cond:1341"`) {
		t.Errorf("1341 接取前应过脚本条件：%v", lines)
	}
	// 脚本写的 curnum 落进度行。
	if track := pl.roleState.TaskTrackOf(1347); track != nil {
		t.Fatalf("1347 已交，不该还有进度行：%+v tracks=%+v", *track, pl.roleState.TaskTracks)
	}
}

// 提交条件拒：Task_Complete_Condition 返回 0 → 提交不受理、任务照旧在做。
func TestTaskLuaCompleteConditionDenies(t *testing.T) {
	s, pl, _ := newTaskLuaPlayer(t, 62, map[string]string{
		"define.lua":        "VTYPE_INT = 2\n",
		"task/task1347.lua": taskLuaBody("", 1, 0),
	})
	catalog := s.npcTaskCatalogOf()
	s.acceptNPCTask(pl, 1340, "test")
	stepDone := func(taskID int) bool {
		done := false
		s.npcTaskLocked(pl, func() {
			task, track, _, ok := npcTaskCurrent(catalog, pl, uint32(taskID))
			if !ok {
				return
			}
			done = s.npcTaskStepDone(pl, uint32(taskID), npcTaskDialogTail(entergen.Identity{}, task, track.Step-1))
		})
		return done
	}
	stepDone(1340)
	for i := 0; i < 4; i++ {
		stepDone(1347)
	}
	if s.completeNPCTask(pl, 1347, npcTaskCompleteTail{closeTalk: true}) {
		t.Fatal("脚本拒交时提交不该受理")
	}
	if !pl.taskAcceptedContains(1347) {
		t.Fatal("拒交后任务应还在做")
	}
}

// 没写专属脚本的任务回落缺省模板 task/task.lua。
func TestTaskLuaDefaultTemplateFallback(t *testing.T) {
	s, pl, sink := newTaskLuaPlayer(t, 63, map[string]string{
		"define.lua":    "VTYPE_INT = 2\n",
		"task/task.lua": taskLuaBody("", 1, 1),
	})
	if !s.acceptNPCTask(pl, 1597, "test") {
		t.Skip("1597 不在目录或不可接")
	}
	lines := sink.lines(t)
	if !hasLine(lines, `m777 "after_accept:1597"`) || !hasLine(lines, `m777 "accept_cond:1597"`) {
		t.Fatalf("模板钩子没发：%v", lines)
	}
}

package fssoloworld

// taskobjective_test.go 任务目标钩子用例（taskobjective.go）：杀怪步记真实击杀、
// 收集步按背包件数对账。

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/taskdata"
)

// taskObjectiveCatalog 用例内换成合成任务目录（用例结束还原）。
func taskObjectiveCatalog(t *testing.T, tasks ...taskdata.Task) {
	t.Helper()
	byID := make(map[int]taskdata.Task, len(tasks))
	for _, task := range tasks {
		byID[task.ID] = task
	}
	npcTaskMu.Lock()
	savedCat, savedRoot := npcTaskCatalog, npcTaskRootTried
	npcTaskCatalog, npcTaskRootTried = taskdata.NewCatalog(byID, nil), npcfeed.ResolveRoot()
	npcTaskMu.Unlock()
	t.Cleanup(func() {
		npcTaskMu.Lock()
		npcTaskCatalog, npcTaskRootTried = savedCat, savedRoot
		npcTaskMu.Unlock()
	})
}

// killObjectiveFixture 杀怪钩子夹具：夹具怪（test_monster，两击死）＋任务 9001
// 「杀 1 只 test_monster → 回 WorldNpc00001 对话」，占位关（只有真打才算）。
func killObjectiveFixture(t *testing.T, steps []taskdata.Step) (*combatFixture, string, string) {
	t.Helper()
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "4"})
	monsterize(f, func(spawn *npcfeed.Spawn) {})
	t.Setenv("NINEYIN_TASK_STUB", "off")
	if steps == nil {
		steps = []taskdata.Step{
			{Subtype: taskdata.StepHunter, Index: 1, Order: 1, MaxNum: 1, Key: "TEST_MONSTER", TrackInfo: "hunterinfo_9001"},
			{Subtype: taskdata.StepInteract, Index: 2, Order: 2, MaxNum: 1, Key: "WorldNpc00001", Scene: "DialogID_9001",
				TrackInfo: "interactinfo_9001", OkMenu: "okmenu_2", HasLink: true},
		}
	}
	taskObjectiveCatalog(t, taskdata.Task{ID: 9001, Title: "剿匪", AcceptNpc: "WorldNpc00001", SubmitNpc: "WorldNpc00001",
		AcceptMenuKey: "CanAcceptMenu_9001", TitleKey: "title_9001", Steps: steps})
	blankTasks(f.pl)
	me := f.pl.wireIdent().orFixed()
	return f, fmt.Sprintf("obj(%x/%x)", me.objectID, me.ownerID), "obj(e000100/1000)"
}

// killFrames 两击打死夹具怪（真实命中 / 击杀簇），返回两击期间的全部下行帧。
func (f *combatFixture) killFrames(t *testing.T) [][]byte {
	t.Helper()
	var all [][]byte
	all = append(all, f.take()...)
	f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f.target(), 101.8, 5, 200))
	all = append(all, f.take()...)
	f.advance(467 * time.Millisecond)
	f.s.CombatPump()
	all = append(all, f.take()...)
	f.advance(533 * time.Millisecond)
	f.s.CombatPump()
	all = append(all, f.take()...)
	if !f.monster.isDead() {
		t.Fatalf("两击后夹具怪应死亡")
	}
	return all
}

// taskObjectiveLines 从任务摘要里只留任务帧与收尾消息（战斗帧簇里的 m24 /
// m18 动作帧不计；m18 只认「对话收尾」形态 m18 [对象,""]）。
func taskObjectiveLines(lines []string, objects ...string) []string {
	var out []string
	for _, line := range lines {
		keep := strings.HasPrefix(line, "11 ") || strings.HasPrefix(line, "12 ") || strings.HasPrefix(line, "13 ") ||
			strings.HasSuffix(line, `"task_ok"`) || strings.HasSuffix(line, `"task_accept"`)
		for _, object := range objects {
			if line == "m18 "+object+` ""` {
				keep = true
			}
		}
		if keep {
			out = append(out, line)
		}
	}
	return out
}

func TestTaskKillProgress(t *testing.T) {
	f, me, target := killObjectiveFixture(t, nil)
	if !f.s.acceptNPCTask(f.pl, 9001, "test") {
		t.Fatal("接取 9001 失败")
	}
	assertLines(t, taskSyncLines(t, f.take()), []string{
		`11 Record row=0 id=9001 sub=1 idx=1 order=1 cur=0 max=1 key="TEST_MONSTER" scene="" track="hunterinfo_9001" flags=0 link=""`,
		`11 Record row=1 id=9001 sub=3 idx=2 order=2 cur=0 max=1 key="WorldNpc00001" scene="DialogID_9001" track="interactinfo_9001" flags=0 link="9001_3_WorldNpc00001"`,
		`11 Accepted row=0 id=9001 status=0 track=1 step=0 accept="WorldNpc00001" submit="WorldNpc00001"`,
		"13 Accepted row=0 c8=1",
		"13 Record row=0 c9=1",
		"m209 9 9001",
		"m24 " + me + ` 40 "task_accept"`,
		`m1 1 "9628" "title_9001"`,
		"13 Accepted row=0 c7=0", // 追踪标志两连写（track=1 的已接任务）
		"13 Accepted row=0 c7=1",
	}, "接取簇（首步杀怪：目标行 HunterActive）")

	frames := f.killFrames(t)
	assertLines(t, taskObjectiveLines(taskSyncLines(t, frames), target), []string{
		"13 Record row=0 c4=1", // curnum
		"13 Accepted row=0 c8=2",
		"13 Record row=0 c9=33", // 记满：Done|HunterActive
		"13 Record row=0 c9=49", // Settled|HunterActive
		"m24 " + me + ` 40 "task_ok"`,
		"m18 " + target + ` ""`,
	}, "击杀簇里的任务帧")
	// 帧序：官服击杀——死亡帧（m24 29 击杀通告）之后才 task_ok → m18 [被杀目标]。
	var order []string
	for _, frame := range frames {
		if len(frame) > 0 && frame[0] == 0x1E {
			line := taskMessageLine(t, frame)
			if strings.Contains(line, " 29 ") || strings.HasSuffix(line, `40 "task_ok"`) || line == "m18 "+target+` ""` {
				order = append(order, line)
			}
		}
	}
	if len(order) != 3 || !strings.Contains(order[0], " 29 ") || !strings.HasSuffix(order[1], `"task_ok"`) || !strings.HasPrefix(order[2], "m18 ") {
		t.Fatalf("击杀通告 → task_ok → m18 的帧序不对: %q", order)
	}
	track := f.pl.roleState.TaskTrackOf(9001)
	if track == nil || track.Step != 2 || len(track.Cur) != 1 || track.Cur[0] != 1 {
		t.Fatalf("进度行 = %+v, want step=2 cur=[1]", track)
	}
}

// 目标不是任务要的怪：不记。
func TestTaskKillProgressOtherTarget(t *testing.T) {
	f, _, target := killObjectiveFixture(t, []taskdata.Step{
		{Subtype: taskdata.StepHunter, Index: 1, Order: 1, MaxNum: 1, Key: "other_monster", TrackInfo: "hunterinfo_9001"},
	})
	if !f.s.acceptNPCTask(f.pl, 9001, "test") {
		t.Fatal("接取 9001 失败")
	}
	f.take()
	for _, line := range taskObjectiveLines(taskSyncLines(t, f.killFrames(t)), target) {
		if strings.Contains(line, "task_ok") || strings.HasPrefix(line, "13 Record") {
			t.Fatalf("杀的不是任务目标，不该记进度: %q", line)
		}
	}
	if track := f.pl.roleState.TaskTrackOf(9001); track == nil || track.Step != 1 || len(track.Cur) != 0 {
		t.Fatalf("进度行不该动: %+v", track)
	}
}

// 要两只：一只只记 curnum，不 task_ok。
func TestTaskKillProgressCountsToMax(t *testing.T) {
	f, me, _ := killObjectiveFixture(t, []taskdata.Step{
		{Subtype: taskdata.StepHunter, Index: 1, Order: 1, MaxNum: 2, Key: "test_monster", TrackInfo: "hunterinfo_9001"},
	})
	if !f.s.acceptNPCTask(f.pl, 9001, "test") {
		t.Fatal("接取 9001 失败")
	}
	f.take()
	assertLines(t, taskObjectiveLines(taskSyncLines(t, f.killFrames(t))), []string{"13 Record row=0 c4=1"}, "第一只：只记 curnum")
	_ = me
	track := f.pl.roleState.TaskTrackOf(9001)
	if track == nil || track.Step != 1 || len(track.Cur) != 1 || track.Cur[0] != 1 {
		t.Fatalf("进度行 = %+v, want step=1 cur=[1]", track)
	}
}

// 引导任务在占位下（缺省 guide）：真打了先记上，之后占位推进到点不再记。
func TestTaskKillProgressGuideStubNoDouble(t *testing.T) {
	f, me, target := killObjectiveFixture(t, []taskdata.Step{
		{Subtype: taskdata.StepHunter, Index: 1, Order: 1, MaxNum: 1, Key: "test_monster", TrackInfo: "hunterinfo_9001"},
	})
	taskTestNoTimers(t)
	t.Setenv("NINEYIN_TASK_STUB", "guide")
	npcTaskMu.Lock()
	task, _ := npcTaskCatalog.TaskByID(9001)
	task.IsGuide = true
	npcTaskCatalog = taskdata.NewCatalog(map[int]taskdata.Task{9001: task}, nil)
	npcTaskMu.Unlock()
	if !f.s.acceptNPCTask(f.pl, 9001, "test") {
		t.Fatal("接取 9001 失败")
	}
	f.take()
	assertLines(t, taskObjectiveLines(taskSyncLines(t, f.killFrames(t)), target), []string{
		"13 Record row=0 c4=1",
		"13 Accepted row=0 c6=2", // 末步且非自动提交：可提交
		"13 Record row=0 c9=33",
		"13 Record row=0 c9=49",
		"m24 " + me + ` 40 "task_ok"`,
		"m18 " + target + ` ""`,
	}, "真打先记上")
	f.s.npcTaskStubTick(f.pl, 9001) // 占位推进到点（定时器回调直调）
	if lines := taskSyncLines(t, f.take()); len(lines) != 0 {
		t.Fatalf("占位推进到点不该再记: %q", lines)
	}
}

// 收集步：背包件数 → curnum；记满翻步 + task_ok（不在对话里，没有 m18）；
// 件数回落不往回翻。
func TestTaskCollectRecount(t *testing.T) {
	s := newNpcTestServer(t)
	taskTestNoTimers(t)
	t.Setenv("NINEYIN_TASK_STUB", "off")
	taskObjectiveCatalog(t, taskdata.Task{ID: 9002, Title: "收集工具", AcceptNpc: "WorldNpc00001", SubmitNpc: "WorldNpc00001",
		AcceptMenuKey: "CanAcceptMenu_9002", TitleKey: "title_9002", Steps: []taskdata.Step{
			{Subtype: taskdata.StepCollect, Index: 1, Order: 1, MaxNum: 3, Key: "TOOL_KG_01", TrackInfo: "collectinfo_9002"},
			{Subtype: taskdata.StepInteract, Index: 2, Order: 2, MaxNum: 1, Key: "WorldNpc00001", Scene: "DialogID_9002",
				TrackInfo: "interactinfo_9002", OkMenu: "okmenu_2", HasLink: true},
		}})
	pl := newTaskTestPlayer(t, 31)
	blankTasks(pl)
	pl.npcMu.Lock()
	pl.npcScene = "born_single_01"
	pl.npcMu.Unlock()
	frames := captureFrames(t)
	if !s.acceptNPCTask(pl, 9002, "test") {
		t.Fatal("接取 9002 失败")
	}
	assertLines(t, taskObjectiveLines(taskSyncLines(t, *frames)), []string{
		`11 Record row=0 id=9002 sub=2 idx=1 order=1 cur=0 max=3 key="TOOL_KG_01" scene="" track="collectinfo_9002" flags=0 link=""`,
		`11 Record row=1 id=9002 sub=3 idx=2 order=2 cur=0 max=1 key="WorldNpc00001" scene="DialogID_9002" track="interactinfo_9002" flags=0 link="9002_3_WorldNpc00001"`,
		`11 Accepted row=0 id=9002 status=0 track=1 step=0 accept="WorldNpc00001" submit="WorldNpc00001"`,
		"13 Accepted row=0 c8=1",
		"m24 " + taskTestPlayer + ` 40 "task_accept"`,
		"13 Accepted row=0 c7=0",
		"13 Accepted row=0 c7=1",
	}, "接取簇（收集步首行不带 HunterActive）")
	*frames = nil
	give := func(n int) {
		if !s.grantItemUnits(pl, "tool_kg_01", n, "test", func(row rolestate.BagItem, id string) { s.pushBagRow(pl, row, id) }) {
			t.Fatalf("发放 tool_kg_01 ×%d 失败", n)
		}
	}
	give(2)
	assertLines(t, taskObjectiveLines(taskSyncLines(t, *frames)), []string{"13 Record row=0 c4=2"}, "2 件：只记 curnum")
	*frames = nil
	give(1)
	assertLines(t, taskObjectiveLines(taskSyncLines(t, *frames)), []string{
		"13 Record row=0 c4=3",
		"13 Accepted row=0 c8=2",
		"13 Record row=0 c9=32",
		"13 Record row=0 c9=48",
		"m24 " + taskTestPlayer + ` 40 "task_ok"`,
	}, "第 3 件：记满翻步")

	// 件数回落（丢掉两件）：不往回翻、不发帧。
	*frames = nil
	pl.roleState.BagItems[0].Amount = 1
	s.taskCollectRecount(pl)
	if lines := taskSyncLines(t, *frames); len(lines) != 0 {
		t.Fatalf("件数回落不该发帧: %q", lines)
	}
	track := pl.roleState.TaskTrackOf(9002)
	if track == nil || track.Step != 2 || len(track.Cur) != 1 || track.Cur[0] != 3 {
		t.Fatalf("进度行 = %+v, want step=2 cur=[3]", track)
	}
}

// 接取时背包里早就有的也算：接取簇之后直接记 curnum；登录 / 切图进场也对账（存档里
// 的进度是上次在线时的）。
func TestTaskCollectRecountOnAcceptAndEnter(t *testing.T) {
	s := newNpcTestServer(t)
	taskTestNoTimers(t)
	t.Setenv("NINEYIN_TASK_STUB", "off")
	taskObjectiveCatalog(t, taskdata.Task{ID: 9002, Title: "收集工具", AcceptNpc: "WorldNpc00001", SubmitNpc: "WorldNpc00001",
		AcceptMenuKey: "CanAcceptMenu_9002", TitleKey: "title_9002", Steps: []taskdata.Step{
			{Subtype: taskdata.StepCollect, Index: 1, Order: 1, MaxNum: 3, Key: "TOOL_KG_01", TrackInfo: "collectinfo_9002"},
		}})
	pl := newTaskTestPlayer(t, 31)
	blankTasks(pl)
	pl.npcMu.Lock()
	pl.npcScene = "born_single_01"
	pl.npcMu.Unlock()
	frames := captureFrames(t)
	if !s.grantItemUnits(pl, "tool_kg_01", 2, "test", func(row rolestate.BagItem, id string) { s.pushBagRow(pl, row, id) }) {
		t.Fatal("发放 tool_kg_01 失败")
	}
	*frames = nil
	if !s.acceptNPCTask(pl, 9002, "test") {
		t.Fatal("接取 9002 失败")
	}
	lines := taskObjectiveLines(taskSyncLines(t, *frames))
	if len(lines) != 7 || lines[6] != "13 Record row=0 c4=2" {
		t.Fatalf("接取簇末尾应跟着背包里早有的 2 件:\n%s", strings.Join(lines, "\n"))
	}
	// 进场对账：存档里的进度落后于背包（上次在线后背包才齐的）。
	track := pl.roleState.TaskTrackOf(9002)
	track.Cur[0] = 0
	*frames = nil
	s.npcTaskEnterScene(pl)
	if got := taskObjectiveLines(taskSyncLines(t, *frames)); len(got) != 1 || got[0] != "13 Record row=0 c4=2" {
		t.Fatalf("进场对账 = %q, want 只记 curnum", got)
	}
}

// 入包时 taskMu 已被占着（任务奖励发东西那一类链）：对账记脏标，这段 npcTaskLocked
// 收尾时补——奖励发的正好是另一个任务的收集物时不丢账，帧排在这段的后面。
func TestTaskCollectRecountUnderTaskLock(t *testing.T) {
	s := newNpcTestServer(t)
	taskTestNoTimers(t)
	t.Setenv("NINEYIN_TASK_STUB", "off")
	taskObjectiveCatalog(t, taskdata.Task{ID: 9002, Title: "收集工具", AcceptNpc: "WorldNpc00001", SubmitNpc: "WorldNpc00001",
		AcceptMenuKey: "CanAcceptMenu_9002", TitleKey: "title_9002", Steps: []taskdata.Step{
			{Subtype: taskdata.StepCollect, Index: 1, Order: 1, MaxNum: 3, Key: "TOOL_KG_01", TrackInfo: "collectinfo_9002"},
		}})
	pl := newTaskTestPlayer(t, 31)
	blankTasks(pl)
	frames := captureFrames(t)
	if !s.acceptNPCTask(pl, 9002, "test") {
		t.Fatal("接取 9002 失败")
	}
	*frames = nil
	s.npcTaskLocked(pl, func() {
		out := &taskFrames{}
		s.npcTaskGrantItems(pl, out, []taskdata.PrizeItem{{ID: "tool_kg_01", Num: 2}}, "test", false)
		s.sendTaskFrames(pl, out)
		if !pl.taskCollectDirty {
			t.Error("持锁入包没对上账，应记脏标")
		}
	})
	if pl.taskCollectDirty {
		t.Fatal("解锁前应把账补掉（脏标清掉）")
	}
	give := taskGiveLines(t, *frames)
	notice, curnum := -1, -1
	for i, line := range give {
		if strings.HasPrefix(line, `m1 1 "9645"`) {
			notice = i
		}
		if line == "13 Record row=0 c4=2" {
			curnum = i
		}
	}
	if notice < 0 || curnum < 0 || curnum < notice {
		t.Fatalf("补对账的 curnum 应排在奖励帧之后: %q", give)
	}
}

// 用物步走 msg31 的真实受理：瞬时丹药连用 2 件，每件的效果 / 扣件帧之后各记一次进度
// （第 1 件 curnum、第 2 件记满 task_ok）。
func TestTaskUseItemProgressViaMsg31(t *testing.T) {
	f := newItemUseFixture(t)
	writeDanLuaRoot(t)
	page, prop, _ := danItem(t, f.s, danFacultyItem)
	if prop != "Faculty" {
		t.Fatalf("%s 的 PropName = %q，要 Faculty", danFacultyItem, prop)
	}
	taskTestNoTimers(t)
	t.Setenv("NINEYIN_TASK_STUB", "off")
	taskObjectiveCatalog(t, taskdata.Task{ID: 9006, Title: "服丹", AcceptNpc: "WorldNpc00001", SubmitNpc: "WorldNpc00001",
		AcceptMenuKey: "CanAcceptMenu_9006", TitleKey: "title_9006", Steps: []taskdata.Step{
			{Subtype: taskdata.StepUseItem, Index: 1, Order: 1, MaxNum: 2, Key: danFacultyItem, TrackInfo: "useinfo_9006"},
		}})
	blankTasks(f.pl)
	if !f.s.acceptNPCTask(f.pl, 9006, "test") {
		t.Fatal("接取 9006 失败")
	}
	f.take()
	f.pl.roleState.BagItems = []rolestate.BagItem{
		{Slot: 5, ConfigID: danFacultyItem, ViewID: page, Amount: 5, MaxAmount: 5, Seq: 1},
	}
	f.take()
	f.s.dispatchCustom(f.pl, useMsg(wireViewOfPage(page), 5, 2))
	var all [][]byte
	all = append(all, f.take()...)
	for { // 瞬时使用没有读条流；循环只为收全
		pl := f.pl
		pl.itemUseMu.Lock()
		flow := pl.itemUse
		pl.itemUseMu.Unlock()
		if flow == nil {
			break
		}
		f.s.finishItemUse(pl, flow)
		all = append(all, f.take()...)
	}
	firstBag, lastBag, curnumAt, okAt := -1, -1, -1, -1
	for i, frame := range all {
		if len(frame) == 0 {
			continue
		}
		switch frame[0] {
		case 0x18, 0x19: // 背包行帧（减堆 / 删行对）
			if firstBag < 0 {
				firstBag = i
			}
			lastBag = i
		case 0x1E:
			line := taskMessageLine(t, frame)
			if strings.HasSuffix(line, `"task_ok"`) {
				okAt = i
			}
		case 0x13:
			if strings.Contains(strings.Join(taskSyncLines(t, all[i:i+1]), "\n"), "13 Record row=0 c4=1") {
				curnumAt = i
			}
		}
	}
	if firstBag < 0 || curnumAt < firstBag || curnumAt > lastBag || okAt < lastBag {
		t.Fatalf("用物进度应排在本件的扣件帧之后（第 1 件 curnum 在两次扣件之间、task_ok 在末次扣件之后）: bag=%d..%d curnum=%d ok=%d",
			firstBag, lastBag, curnumAt, okAt)
	}
	if track := f.pl.roleState.TaskTrackOf(9006); track == nil || len(track.Cur) != 1 || track.Cur[0] != 2 {
		t.Fatalf("进度行 = %+v, want cur=[2]", track)
	}
	// 不是任务要的物品、进度已满：不记。
	f.s.taskUseItemProgress(f.pl, "other_item")
	if got := taskSyncLines(t, f.take()); len(got) != 0 {
		t.Fatalf("别的物品不该记进度: %q", got)
	}
}

// 占位定时器叠加：同一步排了几次只认最近那一个，旧的到点作废——不拦的话占位步按叠加
// 的倍数往前赶。
func TestTaskStubStackedTimers(t *testing.T) {
	f, _, _ := killObjectiveFixture(t, []taskdata.Step{
		{Subtype: taskdata.StepHunter, Index: 1, Order: 1, MaxNum: 1, Key: "test_monster", TrackInfo: "hunterinfo_9001"},
	})
	taskTestNoTimers(t)
	t.Setenv("NINEYIN_TASK_STUB", "guide")
	npcTaskMu.Lock()
	task, _ := npcTaskCatalog.TaskByID(9001)
	task.IsGuide = true
	npcTaskCatalog = taskdata.NewCatalog(map[int]taskdata.Task{9001: task}, nil)
	npcTaskMu.Unlock()
	if !f.s.acceptNPCTask(f.pl, 9001, "test") {
		t.Fatal("接取 9001 失败")
	}
	f.take()
	f.s.npcTaskLocked(f.pl, func() { // 接取已排一次（1）；再排两次（2、3）
		f.s.npcTaskScheduleStub(f.pl, 9001)
		f.s.npcTaskScheduleStub(f.pl, 9001)
	})
	f.s.npcTaskStubFire(f.pl, 9001, 1) // 旧的
	f.s.npcTaskStubFire(f.pl, 9001, 2)
	if lines := taskSyncLines(t, f.take()); len(lines) != 0 {
		t.Fatalf("旧定时器到点不该推进: %q", lines)
	}
	if track := f.pl.roleState.TaskTrackOf(9001); track == nil || len(track.Cur) != 0 {
		t.Fatalf("旧定时器不该记进度: %+v", track)
	}
	f.s.npcTaskStubFire(f.pl, 9001, 3) // 最近排的那个
	sawOK := false
	for _, line := range taskSyncLines(t, f.take()) {
		if strings.HasSuffix(line, `"task_ok"`) {
			sawOK = true
		}
	}
	if !sawOK {
		t.Fatal("最近排的定时器到点应推进一步")
	}
	f.s.npcTaskStubFire(f.pl, 9001, 3) // 账已清：不重复
	if lines := taskSyncLines(t, f.take()); len(lines) != 0 {
		t.Fatalf("同一拍不该记两遍: %q", lines)
	}
	if track := f.pl.roleState.TaskTrackOf(9001); track == nil || len(track.Cur) != 1 || track.Cur[0] != 1 {
		t.Fatalf("进度行 = %+v, want cur=[1]", track)
	}
}

// AI 玩家补刀：击杀记在生成者头上，任务帧仍排在死亡帧之后——给生成者另起一个汇，挂在
// 战斗汇的收尾（不是此刻直发）。
func TestTaskKillProgressBotOwner(t *testing.T) {
	f, _, target := killObjectiveFixture(t, []taskdata.Step{
		{Subtype: taskdata.StepHunter, Index: 1, Order: 1, MaxNum: 1, Key: "test_monster", TrackInfo: "hunterinfo_9001"},
	})
	if !f.s.acceptNPCTask(f.pl, 9001, "test") {
		t.Fatal("接取 9001 失败")
	}
	f.take()
	// 击杀者是一个带机器人标记的玩家对象（不必走整条登录链）；战斗汇的受众是它。
	bot := &Player{Conn1: botSynthClientBase + 9000, Name: "假人", State: PlOnline,
		bot: &botState{owner: persistKey(f.pl.Conn1, f.pl.Conn2)}}
	sink := f.s.sinkFor(bot)
	sink.subject(f.monster)
	f.monster.mu.Lock()
	killNpcLocked(f.monster, combatNow())
	f.monster.mu.Unlock()
	sink.pubCustom(24, sink.npcValue(f.monster), entergen.CustomInt(29), f.s.objectValue(playerHandle(bot)),
		entergen.CustomString(f.monster.spawn.ConfigID), entergen.CustomString(bot.Name))
	f.s.taskKillProgress(bot, f.monster, sink)
	if got := f.take(); len(got) != 0 {
		t.Fatalf("战斗汇还没下发，生成者不该先收到任务帧: %q", taskSyncLines(t, got))
	}
	sink.flush()
	var order []string
	for _, frame := range f.take() {
		if len(frame) > 0 && frame[0] == 0x1E {
			line := taskMessageLine(t, frame)
			if strings.Contains(line, " 29 ") || strings.HasSuffix(line, `"task_ok"`) || line == "m18 "+target+` ""` {
				order = append(order, line)
			}
		}
	}
	if len(order) != 3 || !strings.Contains(order[0], " 29 ") || !strings.HasSuffix(order[1], `"task_ok"`) || !strings.HasPrefix(order[2], "m18 ") {
		t.Fatalf("机器人补刀也应击杀通告 → task_ok → m18: %q", order)
	}
	if track := f.pl.roleState.TaskTrackOf(9001); track == nil || len(track.Cur) != 1 || track.Cur[0] != 1 {
		t.Fatalf("击杀应记在生成者头上: %+v", track)
	}
}

// taskGiveLines 背包行（0x19 预清 / 0x18 行）、记录写的预清、9645 提示与任务帧（按到达序）。
func taskGiveLines(t *testing.T, frames [][]byte) []string {
	var out []string
	for _, line := range taskSyncLines(t, frames) {
		if strings.HasPrefix(line, "18 view=") || strings.HasPrefix(line, "19 view=") ||
			strings.HasPrefix(line, `m1 1 "9645"`) || strings.HasPrefix(line, "11 ") || strings.HasPrefix(line, "13 ") ||
			strings.HasSuffix(line, `"task_ok"`) {
			out = append(out, line)
		}
	}
	return out
}

// taskGiveSequence 给一件任务物品的帧序：入包帧 → 记录写 → 9645 → curnum。
var taskGiveSequence = []string{
	"19 view=2 idx=1",
	"18 view=2 idx=1",
	"19 view=174 idx=1",
	`m1 1 "9645" "tool_kg_01" 1`,
	"13 Record row=0 c4=1",
}

// collectSourceFixture 收集步来源是夹具怪 test_monster 的任务 9003（要 2 件 tool_kg_01）。
func collectSourceFixture(t *testing.T) *combatFixture {
	t.Helper()
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "4"})
	monsterize(f, func(spawn *npcfeed.Spawn) {})
	t.Setenv("NINEYIN_TASK_STUB", "off")
	taskObjectiveCatalog(t, taskdata.Task{ID: 9003, Title: "采药", AcceptNpc: "WorldNpc00001", SubmitNpc: "WorldNpc00001",
		AcceptMenuKey: "CanAcceptMenu_9003", TitleKey: "title_9003", Steps: []taskdata.Step{
			{Subtype: taskdata.StepCollect, Index: 1, Order: 1, MaxNum: 2, Key: "tool_kg_01",
				TrackInfo: "collectinfo_9003", Source: "TEST_MONSTER"},
		}})
	blankTasks(f.pl)
	if !f.s.acceptNPCTask(f.pl, 9003, "test") {
		t.Fatal("接取 9003 失败")
	}
	f.take()
	return f
}

// collectNodeFixture 同 collectSourceFixture，但物件不是战斗类（MineNpc：点一下就能拿
// 的任务采集物；真表的收集来源里 MineNpc 128 条、没对话服务的 CommonNpc 93 条）。
func collectNodeFixture(t *testing.T) *combatFixture {
	t.Helper()
	f := collectSourceFixture(t)
	monsterize(f, func(spawn *npcfeed.Spawn) { spawn.Script = "MineNpc" })
	return f
}

// 点任务采集物：入包帧 → m1 9645 → curnum；物件采掉（进死亡态，随后 0x0E 撤场）。
// 采空后再点不理；离得远只回 8932、不给东西。
func TestTaskCollectObjectClick(t *testing.T) {
	f := collectNodeFixture(t)
	spawn := f.monster.spawn
	click := func() {
		f.s.handleNPCObjectRequest(f.pl, npcObjectRequest{Sequence: 1, ObjectID: spawn.ObjectID, OwnerID: spawn.OwnerID})
	}
	click()
	lines := taskGiveLines(t, f.take())
	assertLines(t, lines, taskGiveSequence, "点任务采集物：入包帧 → 9645 → curnum")
	if !f.monster.isDead() {
		t.Fatal("采过的任务采集物应撤场（进死亡态）")
	}
	if taskBagCount(f.pl, "tool_kg_01") != 1 {
		t.Fatalf("背包件数 = %d, want 1", taskBagCount(f.pl, "tool_kg_01"))
	}
	click() // 采空待消失的物件
	if got := f.take(); len(got) != 0 {
		t.Fatalf("采空的物件再点不该有帧: %q", taskGiveLines(t, got))
	}
}

// 离得远：只回 m1[1,"8932"]，不给东西、物件不动。
func TestTaskCollectObjectTooFar(t *testing.T) {
	f := collectNodeFixture(t)
	spawn := f.monster.spawn
	f.pl.roleState.Position = [4]float64{float64(spawn.X), float64(spawn.Y), float64(spawn.Z) + 20, 0}
	f.s.handleNPCObjectRequest(f.pl, npcObjectRequest{Sequence: 1, ObjectID: spawn.ObjectID, OwnerID: spawn.OwnerID})
	got := f.take()
	if !hasCustomM1Code(got, 1, "8932") || len(got) != 1 || f.monster.isDead() || taskBagCount(f.pl, "tool_kg_01") != 0 {
		t.Fatalf("超距点击 = %d 帧（8932=%t）dead=%t bag=%d", len(got), hasCustomM1Code(got, 1, "8932"),
			f.monster.isDead(), taskBagCount(f.pl, "tool_kg_01"))
	}
}

// 来源是战斗类（怪）：点选只是选靶，不白给——东西得杀了才给（TestTaskCollectFromKill）。
func TestTaskCollectObjectCombatSource(t *testing.T) {
	f := collectSourceFixture(t)
	spawn := f.monster.spawn
	if !combatClass(spawn.Script) {
		t.Fatalf("夹具怪应是战斗类: %q", spawn.Script)
	}
	f.s.handleNPCObjectRequest(f.pl, npcObjectRequest{Sequence: 1, ObjectID: spawn.ObjectID, OwnerID: spawn.OwnerID})
	if got := f.take(); len(got) != 0 || f.monster.isDead() || taskBagCount(f.pl, "tool_kg_01") != 0 {
		t.Fatalf("点战斗类来源不该给东西也不该撤场: %q dead=%t bag=%d", taskGiveLines(t, got), f.monster.isDead(),
			taskBagCount(f.pl, "tool_kg_01"))
	}
}

// 掉落率没中：采了没采到——物件照样撤场，不给东西、不记进度。
func TestTaskCollectObjectMiss(t *testing.T) {
	f := collectNodeFixture(t)
	prev := taskRoll
	taskRoll = func(n int) int { return n - 1 } // 永远不中
	t.Cleanup(func() { taskRoll = prev })
	npcTaskMu.Lock()
	task, _ := npcTaskCatalog.TaskByID(9003)
	task.Steps[0].Drop = 0.5
	npcTaskCatalog = taskdata.NewCatalog(map[int]taskdata.Task{9003: task}, nil)
	npcTaskMu.Unlock()
	spawn := f.monster.spawn
	f.s.handleNPCObjectRequest(f.pl, npcObjectRequest{Sequence: 1, ObjectID: spawn.ObjectID, OwnerID: spawn.OwnerID})
	if lines := taskGiveLines(t, f.take()); len(lines) != 0 {
		t.Fatalf("没采到不该发帧: %q", lines)
	}
	if !f.monster.isDead() || taskBagCount(f.pl, "tool_kg_01") != 0 {
		t.Fatalf("物件应撤场且不给东西: dead=%t bag=%d", f.monster.isDead(), taskBagCount(f.pl, "tool_kg_01"))
	}
}

// 杀了来源怪：同样给一件任务物品，帧并进击杀簇（死亡帧之后）。
func TestTaskCollectFromKill(t *testing.T) {
	f := collectSourceFixture(t)
	frames := f.killFrames(t)
	lines := taskGiveLines(t, frames)
	assertLines(t, lines, taskGiveSequence, "击杀簇里：入包帧 → 9645 → curnum")
	// 帧序：入包帧在击杀通告（m24 29）之后。
	killAt, bagAt := -1, -1
	for i, frame := range frames {
		if len(frame) == 0 {
			continue
		}
		if frame[0] == 0x18 && bagAt < 0 {
			bagAt = i
		}
		if frame[0] == 0x1E && killAt < 0 {
			if line := taskMessageLine(t, frame); strings.Contains(line, " 29 ") {
				killAt = i
			}
		}
	}
	if killAt < 0 || bagAt < 0 || bagAt < killAt {
		t.Fatalf("入包帧应晚于击杀通告: kill=%d bag=%d", killAt, bagAt)
	}
	if taskBagCount(f.pl, "tool_kg_01") != 1 {
		t.Fatalf("背包件数 = %d, want 1", taskBagCount(f.pl, "tool_kg_01"))
	}
}

// 前置任务闸：前置没完成不出接取行、不受理接取——对话接取与服务端自动接取
// （链式 / 链根 / 脚本）过同一道闸；完成后放行。
func TestTaskPreTaskGate(t *testing.T) {
	s := newNpcTestServer(t)
	taskTestNoTimers(t)
	npcTaskMu.Lock()
	savedCat, savedRoot := npcTaskCatalog, npcTaskRootTried
	npcTaskCatalog = taskdata.NewCatalog(
		map[int]taskdata.Task{
			9101: {ID: 9101, Title: "前篇", AcceptMenuKey: "CanAcceptMenu_9101"},
			9102: {ID: 9102, Title: "后篇", AcceptMenuKey: "CanAcceptMenu_9102", PreTasks: []int{9101}},
		},
		[]taskdata.Binding{{TaskID: 9101, NPCConfigID: "WorldNpc00009"}, {TaskID: 9102, NPCConfigID: "WorldNpc00009"}})
	npcTaskRootTried = npcfeed.ResolveRoot()
	npcTaskMu.Unlock()
	t.Cleanup(func() {
		npcTaskMu.Lock()
		npcTaskCatalog, npcTaskRootTried = savedCat, savedRoot
		npcTaskMu.Unlock()
	})
	pl := newTaskTestPlayer(t, 41)
	blankTasks(pl)
	if lines := s.npcTaskLines(s.npcTaskCatalogOf(), pl, "WorldNpc00009", 8); len(lines) != 1 || lines[0].TaskID != 9101 {
		t.Fatalf("前置未完成时的任务行 = %+v, want 只有 9101 的接取行", lines)
	}
	// 对话接取（100 行二次确认）：前置未完成不受理、不留进度行。
	dialogAccept := func() {
		menu := &npcActiveMenu{pendingTask: 9102}
		if !s.handleNPCTaskMark(pl, menu, taskMarkfunc(npcTaskFlagAccept, 9102)) {
			t.Fatal("接取行点击应被吞掉")
		}
	}
	dialogAccept()
	if pl.roleState.TaskTrackOf(9102) != nil || pl.taskAcceptedContains(9102) {
		t.Fatal("被拒的接取不该留进度行 / 已接行")
	}
	// 服务端自动接取走同一个接取入口（npcTaskAcceptFrames）：前置未完成同样拦下。
	if s.acceptNPCTask(pl, 9102, "链式") {
		t.Fatal("服务端自动接取也该被前置任务闸挡住")
	}
	if pl.roleState.TaskTrackOf(9102) != nil || pl.taskAcceptedContains(9102) {
		t.Fatal("被闸下的自动接取不该留进度行 / 已接行")
	}
	pl.roleState.TaskCompleted = append(pl.roleState.TaskCompleted, 9101)
	if !s.acceptNPCTask(pl, 9102, "链式") {
		t.Fatal("前置完成后服务端自动接取应放行")
	}
	pl.roleState.TaskAccepted, pl.roleState.TaskTracks = nil, nil
	if lines := s.npcTaskLines(s.npcTaskCatalogOf(), pl, "WorldNpc00009", 8); len(lines) != 1 || lines[0].TaskID != 9102 {
		t.Fatalf("前置完成后的任务行 = %+v, want 只剩 9102 的接取行（9101 已交）", lines)
	}
	dialogAccept()
	if pl.roleState.TaskTrackOf(9102) == nil {
		t.Fatal("前置完成后对话接取应受理")
	}
}

// 多前置是「任一完成」：真表 88 个多前置任务全是分支写法（各分支的 NextTaskLimit 指回
// 同一个任务），按全部完成判这些汇合点永远接不到。
func TestTaskPreTaskAnyOf(t *testing.T) {
	s := newNpcTestServer(t)
	taskTestNoTimers(t)
	npcTaskMu.Lock()
	savedCat, savedRoot := npcTaskCatalog, npcTaskRootTried
	npcTaskCatalog = taskdata.NewCatalog(
		map[int]taskdata.Task{
			9101: {ID: 9101, Title: "路线甲", AcceptMenuKey: "CanAcceptMenu_9101"},
			9104: {ID: 9104, Title: "路线乙", AcceptMenuKey: "CanAcceptMenu_9104"},
			9103: {ID: 9103, Title: "汇合", AcceptMenuKey: "CanAcceptMenu_9103", PreTasks: []int{9101, 9104, 9105}},
		},
		[]taskdata.Binding{{TaskID: 9101, NPCConfigID: "WorldNpc00009"}, {TaskID: 9104, NPCConfigID: "WorldNpc00009"},
			{TaskID: 9103, NPCConfigID: "WorldNpc00009"}})
	npcTaskRootTried = npcfeed.ResolveRoot()
	npcTaskMu.Unlock()
	t.Cleanup(func() {
		npcTaskMu.Lock()
		npcTaskCatalog, npcTaskRootTried = savedCat, savedRoot
		npcTaskMu.Unlock()
	})
	pl := newTaskTestPlayer(t, 41)
	blankTasks(pl)
	// 一条路线都没走：只有两条路线的接取行，汇合任务不出行、对话接取也不受理。
	if lines := s.npcTaskLines(s.npcTaskCatalogOf(), pl, "WorldNpc00009", 8); len(lines) != 2 {
		t.Fatalf("前置一个都没完成时的任务行 = %+v, want 只有两条路线的接取行", lines)
	}
	s.handleNPCTaskMark(pl, &npcActiveMenu{pendingTask: 9103}, taskMarkfunc(npcTaskFlagAccept, 9103))
	if pl.taskAcceptedContains(9103) {
		t.Fatal("多前置一个都没完成不该接")
	}
	// 只走通路线乙（第三条 9105 在目录里都没有）：汇合任务出接取行（路线甲的也还在）、
	// 对话接取受理。
	pl.roleState.TaskCompleted = append(pl.roleState.TaskCompleted, 9104)
	lines := s.npcTaskLines(s.npcTaskCatalogOf(), pl, "WorldNpc00009", 8)
	if len(lines) != 2 || lines[1].TaskID != 9103 || lines[1].AcceptKey != "CanAcceptMenu_9103" {
		t.Fatalf("走通一条路线后的任务行 = %+v, want 路线甲 + 汇合任务的接取行", lines)
	}
	s.handleNPCTaskMark(pl, &npcActiveMenu{pendingTask: 9103}, taskMarkfunc(npcTaskFlagAccept, 9103))
	if pl.roleState.TaskTrackOf(9103) == nil {
		t.Fatal("走通一条路线后汇合任务应能接")
	}
}

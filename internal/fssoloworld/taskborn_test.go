package fssoloworld

// taskborn_test.go 引导接取横幅（m1 [2, Borninfo_<任务>_11]）与教学动画窗
// （m344）的下发位次（官服「初始账号登陆-完整引导-女」帧序；表见
// taskhint.go taskHintBorninfo / taskHintAcceptAnim / taskHintStepAnim）。

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

// bornLines 帧摘要：接取/完成簇里与横幅位次有关的帧——横幅与通知（m1）、引导
// 提示（m371）、教学动画窗（m344）、任务标记/事件（m209 15 除外、m24 task_*）、
// 目标行（0x11 Record）、记录格写（0x13 连续折成一行）。
func bornLines(t *testing.T, frames [][]byte) []string {
	t.Helper()
	var out []string
	run := 0
	flush := func() {
		if run > 0 {
			out = append(out, "13×"+strconv.Itoa(run))
			run = 0
		}
	}
	for _, f := range frames {
		switch f[0] {
		case 0x13:
			run++
			continue
		case 0x11, 0x12:
			if recordIndexOf(f) == 30 {
				flush()
				out = append(out, taskRecordLine(f))
			}
			continue
		case 0x1E:
			line := taskMessageLine(t, f)
			id := line
			if sp := strings.IndexByte(line, ' '); sp >= 0 {
				id = line[:sp]
			}
			keep := id == "m1" || id == "m371" || id == "m344" || id == "m8" ||
				(id == "m209" && !strings.HasPrefix(line, "m209 15 ")) ||
				(id == "m24" && strings.Contains(line, "task_"))
			if !keep {
				continue
			}
			flush()
			out = append(out, line)
		default:
			continue
		}
	}
	flush()
	return out
}

// assertAcceptBanner 接取簇位次（官服 1341 #2843..#2866、1342 #4415..#4442）：
// 上一任务的完成通知 → [簇首帧 lead] → 本任务的全部目标行 → 横幅（恰一条）→
// … → 接取标记 m209 9 → task_accept → title 通知。
func assertAcceptBanner(t *testing.T, lines []string, task int, prev int, lead []string, rows int) {
	t.Helper()
	title := fmt.Sprintf(`m1 1 "9631" "title_%d"`, prev)
	banner := fmt.Sprintf(`m1 2 "Borninfo_%d_11"`, task)
	accept := fmt.Sprintf("m209 9 %d", task)
	atTitle, atBanner, atAccept := indexOf(lines, title), indexOf(lines, banner), indexOf(lines, accept)
	if atTitle < 0 || atBanner < 0 || atAccept < 0 || !(atTitle < atBanner && atBanner < atAccept) {
		t.Fatalf("任务 %d 接取横幅位次应为 完成通知 → 目标行 → 横幅 → 接取标记: title=%d banner=%d accept=%d\n%s",
			task, atTitle, atBanner, atAccept, strings.Join(lines, "\n"))
	}
	assertLines(t, lines[atTitle+1:atTitle+1+len(lead)], lead, fmt.Sprintf("任务 %d 接取簇首", task))
	rowsFrom := atTitle + 1 + len(lead)
	if got := atBanner - rowsFrom; got != rows {
		t.Fatalf("任务 %d 横幅前应是 %d 行目标行, got %d\n%s", task, rows, got, strings.Join(lines[rowsFrom:atBanner], "\n"))
	}
	for _, line := range lines[rowsFrom:atBanner] {
		if !strings.HasPrefix(line, "11 Record row=") || !strings.Contains(line, fmt.Sprintf(" id=%d ", task)) {
			t.Fatalf("任务 %d 横幅前只能有本任务的目标行: %q", task, line)
		}
	}
	if n := strings.Count(strings.Join(lines, "\n"), banner); n != 1 {
		t.Fatalf("任务 %d 应恰一条接取横幅: %d 条", task, n)
	}
	if at := indexOf(lines[atAccept:], fmt.Sprintf(`m1 1 "9628" "title_%d"`, task)); at < 0 {
		t.Fatalf("任务 %d 接取标记后应有 title 通知\n%s", task, strings.Join(lines, "\n"))
	}
}

// TestTaskBorninfoAtAccept 引导链全程的接取横幅：1341、1342、1344 在上一任务的
// 完成簇里；1343 接取另带教学动画窗（官服 #5602 m371 → #5603 m344 → #5604 横幅）。
func TestTaskBorninfoAtAccept(t *testing.T) {
	s := newNpcTestServer(t)
	catalog := s.npcTaskCatalogOf()
	if catalog == nil {
		t.Fatal("任务目录缺席")
	}
	taskTestNoTimers(t)
	pl := newTaskTestPlayer(t, 25)
	blankTasks(pl)
	pl.npcMu.Lock()
	pl.npcScene = "born_single_01"
	pl.npcMu.Unlock()
	frames := captureFrames(t)
	stepDone := func(taskID int) {
		t.Helper()
		s.npcTaskLocked(pl, func() {
			task, track, _, ok := npcTaskCurrent(catalog, pl, uint32(taskID))
			if ok {
				s.npcTaskStepDone(pl, uint32(taskID), npcTaskDialogTail(entergen.Identity{}, task, track.Step-1))
			}
		})
	}

	// 1340 剧情步（自动提交）→ 1347 四步 → 提交：1341 接取簇。
	s.acceptNPCTask(pl, 1340, "进场")
	stepDone(1340)
	for i := 0; i < 4; i++ {
		stepDone(1347)
	}
	*frames = nil
	if !s.completeNPCTask(pl, 1347, npcTaskCompleteTail{closeTalk: true}) {
		t.Fatal("1347 提交未受理")
	}
	lines := bornLines(t, *frames)
	assertAcceptBanner(t, lines, 1341, 1347, nil, 2)
	// 横幅之后的接取簇（官服 #2865 m209 9 → task_accept → #2866 title）。
	tail := lines[indexOf(lines, `m1 2 "Borninfo_1341_11"`):]
	assertLines(t, tail[:6], []string{
		`m1 2 "Borninfo_1341_11"`,
		"13×2",
		"m209 9 1341",
		`m24 ` + taskTestPlayer + ` 40 "task_accept"`,
		`m1 1 "9628" "title_1341"`,
		"13×2",
	}, "1341 接取簇横幅之后")

	// 1341 两只占位 → 完成簇里 1342 接取。
	s.npcTaskStubTick(pl, 1341)
	*frames = nil
	s.npcTaskStubTick(pl, 1341)
	assertAcceptBanner(t, bornLines(t, *frames), 1342, 1341, nil, 5)

	// 1342 五步 → 提交：1343 接取簇。
	for i := 0; i < 5; i++ {
		stepDone(1342)
	}
	*frames = nil
	if !s.completeNPCTask(pl, 1342, npcTaskCompleteTail{closeTalk: true}) {
		t.Fatal("1342 提交未受理")
	}
	lead := []string{`m371 "anqi_help_jq01_4"`, `m344 "normal_anqi_attack" "skill"`}
	assertAcceptBanner(t, bornLines(t, *frames), 1343, 1342, lead, 4)

	// 1343 走完（杀怪×3 → 575 → 杀怪 → 末步杀怪自动提交）→ 1344 接取横幅
	// （官服 #7232）。
	for i := 0; i < 3; i++ {
		s.npcTaskStubTick(pl, 1343)
	}
	stepDone(1343)
	s.npcTaskStubTick(pl, 1343)
	*frames = nil
	s.npcTaskStubTick(pl, 1343)
	assertAcceptBanner(t, bornLines(t, *frames), 1344, 1343, nil, 5)
}

// TestTaskBorninfoStepAnimation 1347 末步 561：记录格×4 → 教学动画窗 m344 →
// m371 voice_xushijia_help → task_ok → 提交窗 → m8（官服 #2733..#2748）。
func TestTaskBorninfoStepAnimation(t *testing.T) {
	s := newNpcTestServer(t)
	catalog := s.npcTaskCatalogOf()
	if catalog == nil {
		t.Fatal("任务目录缺席")
	}
	taskTestNoTimers(t)
	pl := newTaskTestPlayer(t, 26)
	blankTasks(pl)
	pl.npcMu.Lock()
	pl.npcScene = "born_single_01"
	pl.npcMu.Unlock()
	frames := captureFrames(t)
	s.acceptNPCTask(pl, 1340, "进场")
	s.npcTaskLocked(pl, func() {
		task, track, _, ok := npcTaskCurrent(catalog, pl, 1340)
		if ok {
			s.npcTaskStepDone(pl, 1340, npcTaskDialogTail(entergen.Identity{}, task, track.Step-1))
		}
	})
	if !pl.taskAcceptedContains(1347) {
		t.Fatalf("1340 走完应链推 1347: %+v", pl.roleState.TaskAccepted)
	}
	for i := 0; i < 4; i++ {
		*frames = nil
		done := false
		s.npcTaskLocked(pl, func() {
			task, track, _, ok := npcTaskCurrent(catalog, pl, 1347)
			if ok {
				done = s.npcTaskStepDone(pl, 1347, npcTaskDialogTail(entergen.Identity{}, task, track.Step-1))
			}
		})
		if !done {
			t.Fatalf("1347 第 %d 步未推进", i+1)
		}
	}
	assertLines(t, bornLines(t, *frames), []string{
		"13×4",
		`m344 "" 5`,
		`m371 "voice_xushijia_help"`,
		"m24 " + taskTestPlayer + ` 40 "task_ok"`,
		`m209 2 obj(0/0) 201001347 1347 "complete_1347" "submit_1347" 0 "" 9`,
		"m8",
	}, "1347 步骤 561")
}

// TestTaskBorninfoTableAndOff 横幅表的键按 Borninfo_<任务>_11 成表且只收引导链
// 任务；1345／1346 抓包没走到也照发；NINEYIN_TASK_HINTS=off 时横幅与动画窗都不发。
func TestTaskBorninfoTableAndOff(t *testing.T) {
	for id, key := range taskHintBorninfo {
		if want := fmt.Sprintf("Borninfo_%d_11", id); key != want {
			t.Errorf("任务 %d 的横幅键 = %q, want %q", id, key, want)
		}
	}
	catalog := newNpcTestServer(t).npcTaskCatalogOf()
	for id := range taskHintBorninfo {
		task, ok := catalog.TaskByID(id)
		if !ok || !task.IsGuide {
			t.Errorf("任务 %d 不在引导链目录里，横幅表不该收它", id)
		}
	}
	for _, off := range []bool{false, true} {
		if off {
			t.Setenv("NINEYIN_TASK_HINTS", "off")
		}
		s := newNpcTestServer(t)
		pl := newTaskTestPlayer(t, 27)
		blankTasks(pl)
		pl.npcMu.Lock()
		pl.npcScene = "born_single_01"
		pl.npcMu.Unlock()
		frames := captureFrames(t)
		for _, id := range []int{1345, 1346, 1343} {
			*frames = nil
			accepted := false
			s.npcTaskLocked(pl, func() {
				out := s.taskFrameSink(pl)
				accepted = s.npcTaskAcceptFrames(pl, out, id)
				s.sendTaskFrames(pl, out)
			})
			if !accepted {
				t.Fatalf("任务 %d 接取失败", id)
			}
			joined := strings.Join(bornLines(t, *frames), "\n")
			banner := fmt.Sprintf(`m1 2 "Borninfo_%d_11"`, id)
			if got := strings.Count(joined, banner); (got > 0) == off || (!off && got != 1) {
				t.Fatalf("任务 %d 横幅（hints off=%v）条数不对:\n%s", id, off, joined)
			}
			anim := `m344 "normal_anqi_attack" "skill"`
			if got := strings.Count(joined, anim); (got > 0) == (off || id != 1343) {
				t.Fatalf("任务 %d 接取动画窗（hints off=%v）:\n%s", id, off, joined)
			}
		}
	}
}

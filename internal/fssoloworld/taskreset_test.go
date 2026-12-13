package fssoloworld

// taskreset_test.go 引导战斗任务的重置（taskreset.go）＋ 1343 缺省放开真刷怪。新手副本
// born_single_01 真数据：1343「攻克救火」接取 NPC＝funnpcborn003032（村口的赵子亟）。核：
// 护院三只刷在官服抓包的三个摆点上；真怪在场时走离场链任务被收掉（收在存档之前）、怪
// 没刷出来的不收；作废之后重置行只出在接取 NPC 上（可接标记跟着行走），首谈不再静默
// 重接；点行从头再接（时限重记、护院重刷、主窗重发、不重播接取影像）；限时到点之后
// 同样出重置行；开关关着回到原口径。

import (
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
)

const (
	// taskResetAcceptNPC 1343 的接取 NPC：村口的赵子亟（失败文案「村口（128，-85）处找赵子亟
	// 重置任务」，摆点 (128.1, 12.0, -85.9)）。
	taskResetAcceptNPC = "funnpcborn003032"
	// taskResetRow1343 重置行的 m6 摘要：funcid＝700×10⁶+1343，首键 ui_reset_task、次键
	// title_1343（「重置任务[{@0:task}]」的格式化参数）。
	taskResetRow1343 = `m6 700001343 "ui_reset_task" "title_1343"`
	// taskResetGuardID 1343 第一步 519 的猎杀目标（韩家护院）。
	taskResetGuardID = "Npcborn003005"
	// taskResetBossID 1343 末步 520 的猎杀目标（韩枫）。
	taskResetBossID = "bossborn003002"
)

// taskResetGuardSpots 官服抓包里 1343 接取后 4.3 秒建档的三只护院位置（完整引导-女：
// 309.333 接取 → 313.676 三只 Npcborn003005）。
var taskResetGuardSpots = [][3]float64{
	{113.0, 12.0, -121.6},
	{117.7, 12.0, -116.9},
	{105.9, 12.4, -122.3},
}

// taskResetSpawn 场景里指定配置号的首个摆放。
func taskResetSpawn(t *testing.T, s *Server, configID string) npcfeed.Spawn {
	t.Helper()
	for _, spawn := range s.sceneNPCCatalog(taskSpawnScene).spawns {
		if strings.EqualFold(spawn.ConfigID, configID) {
			return spawn
		}
	}
	t.Fatalf("场景 %s 里没有摆放 %s", taskSpawnScene, configID)
	return npcfeed.Spawn{}
}

// taskResetOpenMenu 玩家正开着这个 NPC 的主窗（菜单簿记）。
func taskResetOpenMenu(t *testing.T, pl *Player, spawn npcfeed.Spawn) {
	t.Helper()
	npcMenuMu.Lock()
	npcMenuState[pl.Conn1] = &npcActiveMenu{objectID: spawn.ObjectID, ownerID: spawn.OwnerID, at: time.Now()}
	npcMenuMu.Unlock()
	t.Cleanup(func() {
		npcMenuMu.Lock()
		delete(npcMenuState, pl.Conn1)
		npcMenuMu.Unlock()
	})
}

// npcMenuOf 玩家当前的活动菜单（taskResetOpenMenu 开的那一扇）。
func npcMenuOf(pl *Player) *npcActiveMenu {
	npcMenuMu.Lock()
	defer npcMenuMu.Unlock()
	return npcMenuState[pl.Conn1]
}

// taskResetAbandon 「真怪在场时下线再重登」之后的局面：这一场作废（只改档）、场上这一场
// 的怪清掉（离场链随运行时对象清）。走离场链本身的那条在 TestTaskResetExitDropsLiveBattle。
func taskResetAbandon(s *Server, pl *Player) {
	s.taskResetExitDrop(pl)
	s.taskSpawnDrop(pl)
	s.releasePlayerDummies(pl)
}

// taskResetMenu6 一批帧里的任务行 m6 摘要（"m6 <funcid> <文案键> <参数键>"）。
func taskResetMenu6(t *testing.T, frames [][]byte) []string {
	t.Helper()
	var out []string
	for _, frame := range frames {
		if len(frame) == 0 || frame[0] != 0x1E {
			continue
		}
		if line := taskMessageLine(t, frame); strings.HasPrefix(line, "m6 ") {
			out = append(out, line)
		}
	}
	return out
}

// taskResetMoviePlaying 接取引导影像在播。
func taskResetMoviePlaying(pl *Player) bool {
	pl.taskMu.Lock()
	defer pl.taskMu.Unlock()
	return pl.taskMovie != nil
}

// taskResetMovieSoon 把接取影像的排程延迟调短到 20ms 跑 fn（fn 返回后还原；排程时读的
// 是那一刻的值）。
func taskResetMovieSoon(t *testing.T, fn func()) {
	t.Helper()
	prev := npcTaskMovieDelay
	npcTaskMovieDelay = 20 * time.Millisecond
	defer func() { npcTaskMovieDelay = prev }()
	fn()
}

// taskResetWaitMovie 等排上的接取影像开播（最多三秒）。
func taskResetWaitMovie(t *testing.T, pl *Player) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !taskResetMoviePlaying(pl) && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
}

// 1343 缺省放开真刷怪（2026-12-13）：接取后 519 的三只护院刷出来，位置与官服抓包逐个
// 对得上、1 级标准强度；占位推进让位，杀了才记。
func TestTaskSpawnGuide1343GuardsAtOfficialSpots(t *testing.T) {
	s, pl, frames := newTaskSpawnFixture(t, 241)
	completePreTasks(s, pl, 1343)
	if !s.acceptNPCTask(pl, 1343, "test") {
		t.Fatal("接取 1343 失败")
	}
	monsters := taskSpawnLiveMonsters(s, pl)
	if len(monsters) != 3 {
		t.Fatalf("1343 接取后应刷出护院三只: %+v", monsters)
	}
	for _, spot := range taskResetGuardSpots {
		near := 0
		for _, m := range monsters {
			if math.Abs(float64(m.X)-spot[0]) < 0.2 && math.Abs(float64(m.Y)-spot[1]) < 0.2 && math.Abs(float64(m.Z)-spot[2]) < 0.2 {
				near++
			}
		}
		if near != 1 {
			t.Errorf("官服摆点 %v 附近应有护院一只，实得 %d: %+v", spot, near, monsters)
		}
	}
	for _, m := range monsters {
		if m.ConfigID != taskResetGuardID {
			t.Errorf("519 的怪应是 %s: %s", taskResetGuardID, m.ConfigID)
		}
		// 血上限 46：官服帧反推（taskspawn.go taskSpawnOfficialLife），不是 1 级标准表的 51——
		// 新手副本里固定 50 点的飞镖靠它一镖打死。
		if hp := s.fighterFor(taskSpawnScene, m).maxHPLocked(); hp != 46 {
			t.Errorf("%s 血上限 = %d, want 46（官服帧反推）", m.ConfigID, hp)
		}
		if n := taskSpawnFrameCount(*frames, m, 0x28); n != 1 {
			t.Errorf("%s 应物化一条: 0x28=%d", m.ConfigID, n)
		}
	}
	// 占位推进让位。
	s.npcTaskStubTick(pl, 1343)
	if track := pl.roleState.TaskTrackOf(1343); track.Step != 1 || len(track.Cur) != 0 {
		t.Fatalf("519 是真怪，占位推进不该记: %+v", track)
	}
	// 杀一只记一只。
	killTaskMonster(s, pl, s.fighterFor(taskSpawnScene, monsters[0]))
	if track := pl.roleState.TaskTrackOf(1343); track.Step != 1 || len(track.Cur) != 1 || track.Cur[0] != 1 {
		t.Fatalf("杀一只护院应记一只: %+v", track)
	}
	if live := taskSpawnLiveMonsters(s, pl); len(live) != 2 {
		t.Fatalf("杀完一只应剩两只: %+v", live)
	}
}

// 真怪在场时走离场链：可重置的引导战斗任务这一场作废——收在存档之前（离场那份档里
// 已经没有它）；没有真怪的在做的任务照留；怪随离场清掉。
func TestTaskResetExitDropsLiveBattle(t *testing.T) {
	s, pl, _ := newTaskSpawnFixture(t, 242)
	saves := captureRoleSaves(t)
	completePreTasks(s, pl, 1343)
	if !s.acceptNPCTask(pl, 1343, "test") {
		t.Fatal("接取 1343 失败")
	}
	// 另一个在做、场上没有真怪的任务（1345 单对话步）。
	completePreTasks(s, pl, 1345)
	if !s.acceptNPCTask(pl, 1345, "test") {
		t.Fatal("接取 1345 失败")
	}
	if n := len(taskSpawnLiveMonsters(s, pl)); n != 3 {
		t.Fatalf("离场前应有三只护院: %d", n)
	}
	before := len(*saves)
	s.leaveWorld(pl, false)
	if pl.taskAcceptedContains(1343) || pl.roleState.TaskTrackOf(1343) != nil {
		t.Fatalf("真怪在场时离场，1343 应按失败收掉: 已接=%+v track=%+v", pl.roleState.TaskAccepted, pl.roleState.TaskTrackOf(1343))
	}
	if !pl.taskAcceptedContains(1345) || pl.roleState.TaskTrackOf(1345) == nil {
		t.Errorf("没有真怪的在做的任务不该收: %+v", pl.roleState.TaskAccepted)
	}
	if len(*saves) <= before {
		t.Fatalf("离场应存一份档: 存档 %d 份（离场前 %d）", len(*saves), before)
	}
	if saved := savedRoleState(t, (*saves)[len(*saves)-1]); slices.Contains(saved.TaskAccepted, uint32(1343)) {
		t.Errorf("1343 应收在存档之前，离场那份档里还有它: %+v", saved.TaskAccepted)
	}
	if monsters := taskSpawnMonsters(s, pl); len(monsters) != 0 {
		t.Errorf("这一场的怪应随离场清掉: %+v", monsters)
	}
}

// 怪还没刷出来的不算开打：1341 第一步 522 等玩家到触发器里停下——这会儿离场，任务照留。
// 真怪一只不剩（1343 的三只护院杀完、翻到对话步）再走也一样：场上没有这一场的怪了。
func TestTaskResetExitKeepsUnstartedBattle(t *testing.T) {
	s, pl, _ := newTaskSpawnFixture(t, 243)
	taskSpawnAccept1341(t, s, pl) // 会话在、怪没刷
	s.leaveWorld(pl, false)
	if !pl.taskAcceptedContains(1341) {
		t.Fatalf("怪没刷出来的任务离场不该收: %+v", pl.roleState.TaskAccepted)
	}
	if track := pl.roleState.TaskTrackOf(1341); track == nil || track.Step != 1 {
		t.Fatalf("1341 应仍停在 522: %+v", track)
	}

	s, pl, _ = newTaskSpawnFixture(t, 252)
	completePreTasks(s, pl, 1343)
	if !s.acceptNPCTask(pl, 1343, "test") {
		t.Fatal("接取 1343 失败")
	}
	for _, m := range taskSpawnLiveMonsters(s, pl) {
		killTaskMonster(s, pl, s.fighterFor(taskSpawnScene, m))
	}
	if track := pl.roleState.TaskTrackOf(1343); track.Step != 2 {
		t.Fatalf("前置：护院杀完应翻到 575: %+v", track)
	}
	s.taskResetExitDrop(pl)
	if !pl.taskAcceptedContains(1343) {
		t.Fatalf("真怪一只不剩时下线不该收任务（接着做对话步）: %+v", pl.roleState.TaskAccepted)
	}
}

// 作废之后：重置行只出在任务自己的接取 NPC 上——行帧 funcid 700×10⁶+1343、首键
// ui_reset_task、次键 title_1343；同一任务绑定的别的 NPC（提交 NPC、步骤 NPC）和别的
// 赵子亟实例不出行，可接标记也只在接取 NPC 上。
func TestTaskResetRowOnlyOnAcceptNpc(t *testing.T) {
	s, pl, _ := newTaskSpawnFixture(t, 244)
	catalog := s.npcTaskCatalogOf()
	// 前置没齐（1342 没交）：不出。
	if line := taskLineOf(s.npcTaskLines(catalog, pl, taskResetAcceptNPC, 8), 1343); line != nil {
		t.Fatalf("前置没齐不该出行: %+v", line)
	}
	completePreTasks(s, pl, 1343)
	if !s.acceptNPCTask(pl, 1343, "test") {
		t.Fatal("接取 1343 失败")
	}
	taskResetAbandon(s, pl)
	lines := s.npcTaskLines(catalog, pl, taskResetAcceptNPC, 8)
	line := taskLineOf(lines, 1343)
	if line == nil || !line.Reset || line.Submit || line.StoryID != "" || line.AcceptKey != "" {
		t.Fatalf("接取 NPC 上应出 1343 的重置行: %+v", lines)
	}
	menu, err := npcTaskMenuFrames(lines)
	if err != nil {
		t.Fatal(err)
	}
	if got := taskResetMenu6(t, menu); !slices.Contains(got, taskResetRow1343) {
		t.Errorf("重置行帧 = %q, want %q", got, taskResetRow1343)
	}
	for _, npc := range []string{"funnpcborn003033", "funnpcborn003042", "funnpcborn003031", "funnpcborn003036"} {
		if line := taskLineOf(s.npcTaskLines(catalog, pl, npc, 8), 1343); line != nil {
			t.Errorf("%s 不该出 1343 的行: %+v", npc, line)
		}
	}
	// 可接标记：原先 1343「可放出」时绑定它的 NPC 都挂标记，现在只跟重置行走（3031 / 3036
	// 上是别的任务——1340 / 1341——的标记，与这里无关，不核）。
	for _, npc := range []string{"funnpcborn003033", "funnpcborn003042"} {
		if state := s.npcTaskMarkOf(catalog, pl, npc); state&npcTaskMarkAccept != 0 {
			t.Errorf("%s 不该出可接标记: state=%d", npc, state)
		}
	}
	if state := s.npcTaskMarkOf(catalog, pl, taskResetAcceptNPC); state&npcTaskMarkAccept == 0 {
		t.Errorf("接取 NPC 应出可接标记: state=%d", state)
	}
}

// 点重置行：从头再接——接取簇照常（回到第一步、时限重新起算、护院重刷在摆点上），主窗
// 重发（重置行翻掉）；已经在做的再点一次吞掉，不重复接取、不多刷。
func TestTaskResetClickRestarts(t *testing.T) {
	s, pl, frames := newTaskSpawnFixture(t, 245)
	completePreTasks(s, pl, 1343)
	if !s.acceptNPCTask(pl, 1343, "test") {
		t.Fatal("接取 1343 失败")
	}
	// 护院还在场上的时候下线：这一场作废。
	taskResetAbandon(s, pl)
	if live := taskSpawnLiveMonsters(s, pl); len(live) != 0 {
		t.Fatalf("作废之后场上不该有怪: %+v", live)
	}
	taskResetOpenMenu(t, pl, taskResetSpawn(t, s, taskResetAcceptNPC))
	*frames = nil
	s.handleNPCTaskMark(pl, npcMenuOf(pl), npcTaskFlagUncomplete*npcTaskFuncBase+1343)
	track := pl.roleState.TaskTrackOf(1343)
	if track == nil || track.Step != 1 || len(track.Cur) != 0 || !pl.taskAcceptedContains(1343) {
		t.Fatalf("点重置行应从头再接 1343: %+v 已接=%+v", track, pl.roleState.TaskAccepted)
	}
	if track.Deadline < time.Now().Unix()+9*60 {
		t.Errorf("重接之后 10 分钟时限应重新起算: 到期 %d", track.Deadline)
	}
	live := taskSpawnLiveMonsters(s, pl)
	if len(live) != 3 {
		t.Fatalf("重接后护院应重刷三只: %+v", live)
	}
	for _, m := range live {
		if n := taskSpawnFrameCount(*frames, m, 0x28); n != 1 {
			t.Errorf("%s 应重新物化一条: 0x28=%d", m.ConfigID, n)
		}
	}
	rows := taskResetMenu6(t, *frames)
	if slices.Contains(rows, taskResetRow1343) {
		t.Errorf("接上之后主窗重发不该再带重置行: %q", rows)
	}
	refreshed := false
	for _, frame := range *frames {
		if len(frame) > 0 && frame[0] == 0x1E && taskMessageLine(t, frame) == `m5 "task_`+taskResetAcceptNPC+`"` {
			refreshed = true
		}
	}
	if !refreshed {
		t.Errorf("接上之后主窗应重发（接取 NPC 的主窗）: %q", taskResetMenu6(t, *frames))
	}
	// 再点一次：已在做，吞掉。
	*frames = nil
	s.handleNPCTaskMark(pl, npcMenuOf(pl), npcTaskFlagUncomplete*npcTaskFuncBase+1343)
	if len(taskSpawnLiveMonsters(s, pl)) != 3 || pl.roleState.TaskTrackOf(1343) != track {
		t.Errorf("已在做的任务再点重置不该重复接取: 怪 %d 只", len(taskSpawnLiveMonsters(s, pl)))
	}
	for _, frame := range *frames {
		if frame[0] == 0x28 {
			t.Errorf("重复点击不该再刷怪: ops=% x", opOf(*frames))
			break
		}
	}
	// 从别的 NPC 发来的点击（不是接取 NPC）：不可重置，吞掉。
	taskResetAbandon(s, pl)
	taskResetOpenMenu(t, pl, taskResetSpawn(t, s, "funnpcborn003033"))
	if pl.taskAcceptedContains(1343) {
		t.Fatalf("前置：1343 应已作废")
	}
	s.handleNPCTaskMark(pl, npcMenuOf(pl), npcTaskFlagUncomplete*npcTaskFuncBase+1343)
	if pl.taskAcceptedContains(1343) || len(taskSpawnLiveMonsters(s, pl)) != 0 {
		t.Errorf("不是接取 NPC 上的点击不该重接: 已接=%+v", pl.roleState.TaskAccepted)
	}
}

// 作废之后点接取 NPC：不再首谈即接静默重接，出的是重置行（接取簇不在这个时候发）。
func TestTaskResetNoFirstTalkAutoAccept(t *testing.T) {
	s, pl, frames := newTaskSpawnFixture(t, 246)
	completePreTasks(s, pl, 1343)
	if !s.acceptNPCTask(pl, 1343, "test") {
		t.Fatal("接取 1343 失败")
	}
	taskResetAbandon(s, pl)
	*frames = nil
	s.sendNPCTalkMenu(pl, taskResetSpawn(t, s, taskResetAcceptNPC), nil)
	if pl.taskAcceptedContains(1343) || pl.roleState.TaskTrackOf(1343) != nil || len(taskSpawnMonsters(s, pl)) != 0 {
		t.Fatalf("首谈不该再静默重接: 已接=%+v 怪=%+v", pl.roleState.TaskAccepted, taskSpawnMonsters(s, pl))
	}
	rows := taskResetMenu6(t, *frames)
	if !slices.Contains(rows, taskResetRow1343) {
		t.Errorf("首谈主窗应带重置行: %q", rows)
	}
}

// 限时到点按失败收掉之后同样出重置行；交掉的不出；不在重置表里的链式任务（1344）
// 照旧首谈即接、不出重置行。开关关着＝原口径：到点收掉之后首谈即接静默重接。
func TestTaskResetRowAfterTimeLimit(t *testing.T) {
	s, pl, frames := newTaskSpawnFixture(t, 247)
	catalog := s.npcTaskCatalogOf()
	completePreTasks(s, pl, 1343)
	if !s.acceptNPCTask(pl, 1343, "test") {
		t.Fatal("接取 1343 失败")
	}
	s.npcTaskLocked(pl, func() {
		if s.npcTaskExpire(pl, time.Now()) != 0 {
			t.Fatal("没到点不该收")
		}
	})
	if line := taskLineOf(s.npcTaskLines(catalog, pl, taskResetAcceptNPC, 8), 1343); line != nil {
		t.Fatalf("在做的时候不该出重置行: %+v", line)
	}
	// 谓词本身：在做的不算可重置（出行的调用方先走已接分支，这里直接核谓词）。
	task1343 := catalogTask(catalog, 1343)
	if s.npcTaskResettable(pl, catalog, task1343, taskResetAcceptNPC) {
		t.Error("在做的任务不该判成可重置")
	}
	s.npcTaskLocked(pl, func() {
		if s.npcTaskExpire(pl, time.Now().Add(11*time.Minute)) != 1 {
			t.Fatal("到点应按失败收掉 1343")
		}
	})
	if line := taskLineOf(s.npcTaskLines(catalog, pl, taskResetAcceptNPC, 8), 1343); line == nil || !line.Reset {
		t.Fatalf("到点收掉之后应出重置行: %+v", line)
	}
	// 交掉的不出；交掉之后哪怕再来一下 700 域的点击（行已经没了）也不重接。
	pl.roleState.TaskCompleted = append(pl.roleState.TaskCompleted, 1343)
	if line := taskLineOf(s.npcTaskLines(catalog, pl, taskResetAcceptNPC, 8), 1343); line != nil {
		t.Fatalf("已交不该出重置行: %+v", line)
	}
	if s.npcTaskResettable(pl, catalog, task1343, taskResetAcceptNPC) {
		t.Error("已交的任务不该判成可重置")
	}
	taskResetOpenMenu(t, pl, taskResetSpawn(t, s, taskResetAcceptNPC))
	s.handleNPCTaskMark(pl, npcMenuOf(pl), npcTaskFlagUncomplete*npcTaskFuncBase+1343)
	if pl.taskAcceptedContains(1343) || pl.roleState.TaskTrackOf(1343) != nil || len(taskSpawnMonsters(s, pl)) != 0 {
		t.Errorf("已交的任务不该被 700 域的点击重接: 已接=%+v 怪=%+v", pl.roleState.TaskAccepted, taskSpawnMonsters(s, pl))
	}
	// 不在重置表里的链式任务照旧首谈即接：1344 绑在 3033 上。
	*frames = nil
	s.sendNPCTalkMenu(pl, taskResetSpawn(t, s, "funnpcborn003033"), nil)
	if !pl.taskAcceptedContains(1344) {
		t.Fatalf("1344 应照旧首谈即接: %+v", pl.roleState.TaskAccepted)
	}
	for _, row := range taskResetMenu6(t, *frames) {
		if strings.HasPrefix(row, "m6 70000") {
			t.Errorf("1344 不该出重置行: %q", row)
		}
	}

	// 开关关着：到点收掉之后首谈即接静默重接、不出重置行。
	t.Setenv("NINEYIN_TASK_RESET", "off")
	s, pl, frames = newTaskSpawnFixture(t, 248)
	completePreTasks(s, pl, 1343)
	if !s.acceptNPCTask(pl, 1343, "test") {
		t.Fatal("接取 1343 失败")
	}
	s.npcTaskLocked(pl, func() { s.npcTaskExpire(pl, time.Now().Add(11*time.Minute)) })
	*frames = nil
	s.sendNPCTalkMenu(pl, taskResetSpawn(t, s, taskResetAcceptNPC), nil)
	if !pl.taskAcceptedContains(1343) {
		t.Fatalf("开关关着应照旧首谈即接: %+v", pl.roleState.TaskAccepted)
	}
	if slices.Contains(taskResetMenu6(t, *frames), taskResetRow1343) {
		t.Errorf("开关关着不该出重置行: %q", taskResetMenu6(t, *frames))
	}
}

// 不在重置表里的引导刷怪任务（1349 末步的木桩）真怪在场时离场：照留——只有 1341 / 1343 /
// 1345 / 1346 这四场作废。
func TestTaskResetExitIgnoresOtherSpawnTasks(t *testing.T) {
	t.Setenv("NINEYIN_TASK_SPAWN_TASKS", "1341,1343,1349")
	s, pl, _ := newTaskSpawnFixture(t, 253)
	completePreTasks(s, pl, 1349)
	if !s.acceptNPCTask(pl, 1349, "test") {
		t.Fatal("接取 1349 失败")
	}
	// 三个对话步走完，木桩步成为当前步：木桩刷出来。
	for i := 0; i < 3; i++ {
		s.npcTaskLocked(pl, func() { s.npcTaskStepDone(pl, 1349, npcTaskStepTail{}) })
	}
	if track := pl.roleState.TaskTrackOf(1349); track.Step != 4 {
		t.Fatalf("前置：1349 应走到木桩步: %+v", track)
	}
	if live := taskSpawnLiveMonsters(s, pl); len(live) != 1 || live[0].ConfigID != "funnpcborn003043" {
		t.Fatalf("前置：场上应只有木桩: %+v", live)
	}
	s.taskResetExitDrop(pl)
	if !pl.taskAcceptedContains(1349) || pl.roleState.TaskTrackOf(1349) == nil {
		t.Fatalf("不在重置表里的任务离场不该收: 已接=%+v", pl.roleState.TaskAccepted)
	}
}

// 开关 NINEYIN_TASK_RESET=off：真怪在场时离场，任务照留（原口径）。
func TestTaskResetSwitchOffKeepsTaskOnExit(t *testing.T) {
	t.Setenv("NINEYIN_TASK_RESET", "off")
	s, pl, _ := newTaskSpawnFixture(t, 249)
	completePreTasks(s, pl, 1343)
	if !s.acceptNPCTask(pl, 1343, "test") {
		t.Fatal("接取 1343 失败")
	}
	s.leaveWorld(pl, false)
	if !pl.taskAcceptedContains(1343) || pl.roleState.TaskTrackOf(1343) == nil {
		t.Fatalf("开关关着离场不该收任务: %+v", pl.roleState.TaskAccepted)
	}
}

// 1341 作废之后在河滩的赵子亟（3036）上重置：从头再接（回到 522），不重播接取影像
// 474——同一条接取路径换成链式接取是会排影像的（对照组）。
func TestTaskReset1341NoMovie(t *testing.T) {
	// 对照组：链式接取 1341 排上接取影像。
	s, pl, _ := newTaskSpawnFixture(t, 250)
	completePreTasks(s, pl, 1341)
	taskResetMovieSoon(t, func() {
		s.npcTaskLocked(pl, func() {
			if !s.npcTaskAccept(pl, 1341, "链式接取") {
				t.Fatal("链式接取 1341 失败")
			}
		})
	})
	taskResetWaitMovie(t, pl)
	if !taskResetMoviePlaying(pl) {
		t.Fatal("对照组：链式接取 1341 应排上接取影像")
	}

	// 重置：打到第二步（迟谷在场）→ 作废 → 在 3036 上点重置行。
	s, pl, _ = newTaskSpawnFixture(t, 251)
	taskSpawnToBoss(t, s, pl) // 接上 1341、在触发器里停下刷出打手、杀掉 → 迟谷刷在湖滩
	if live := taskSpawnLiveMonsters(s, pl); len(live) != 1 {
		t.Fatalf("前置：场上应只有迟谷: %+v", live)
	}
	taskResetAbandon(s, pl)
	if pl.taskAcceptedContains(1341) {
		t.Fatal("迟谷在场时离场，1341 应按失败收掉")
	}
	catalog := s.npcTaskCatalogOf()
	home := taskResetSpawn(t, s, "funnpcborn003036")
	if line := taskLineOf(s.npcTaskLines(catalog, pl, "funnpcborn003036", 8), 1341); line == nil || !line.Reset {
		t.Fatalf("河滩的赵子亟上应出 1341 的重置行: %+v", line)
	}
	if line := taskLineOf(s.npcTaskLines(catalog, pl, "funnpcborn003031", 8), 1341); line != nil {
		t.Errorf("同一处摆点的 3031 不该出 1341 的行: %+v", line)
	}
	taskResetOpenMenu(t, pl, home)
	taskResetMovieSoon(t, func() { // 重置要是排影像，这一刻就排上了
		s.handleNPCTaskMark(pl, npcMenuOf(pl), npcTaskFlagUncomplete*npcTaskFuncBase+1341)
	})
	track := pl.roleState.TaskTrackOf(1341)
	if track == nil || track.Step != 1 || len(track.Cur) != 0 {
		t.Fatalf("点重置行应从头再接 1341: %+v", track)
	}
	if ss := pl.taskSpawns[1341]; ss == nil || ss.step != 522 {
		t.Fatalf("重接后应回到 522: %+v", ss)
	}
	// 人还站在触发器 2a 里：建会话这一下当场刷出打手（重登 / 接取时就在触发器里的口径），
	// 不是迟谷。
	if live := taskSpawnLiveMonsters(s, pl); len(live) != 1 || live[0].ConfigID != taskSpawnThugID {
		t.Fatalf("重接后应刷出 522 的打手一只: %+v", live)
	}
	time.Sleep(200 * time.Millisecond) // 排程延迟的十倍：对照组里影像早就排上了
	if taskResetMoviePlaying(pl) {
		t.Errorf("重置不该重播接取影像")
	}
}

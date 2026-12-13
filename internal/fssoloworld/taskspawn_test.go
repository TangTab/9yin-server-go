package fssoloworld

// taskspawn_test.go 任务刷怪（taskspawn.go）。新手副本 born_single_01 真数据：
// 1341「营救村民」第一步 522 的摆放表里只有两个区域触发器——玩家在点上停下才刷打手；
// 第二步 518 的迟谷摆在湖滩——这一步成为当前步就刷。核：路过不刷、杀了才记进度、
// 占位推进让位、步骤过了 / 切图 / 下线撤场、开关关掉或刷不出来时回到占位。

import (
	"encoding/binary"
	"fmt"
	"math"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/taskdata"
)

const (
	taskSpawnScene = "born_single_01"
	// 522 的区域触发器 museborn_ydtx_2a：圆心 (172, 6.2, -124)，半径 5。
	taskSpawnAnchorX, taskSpawnAnchorZ = 172, -124
	// 518 迟谷 bossborn003001 的摆点（摆放 WakeupRange 40 米）。
	taskSpawnBossX, taskSpawnBossZ = 155.131, -100.876

	taskSpawnThugID = "NpcBorn003011"  // 猎杀行 522 的 NpcId（打手）
	taskSpawnBossID = "bossborn003001" // 猎杀行 518 的 NpcId（迟谷）
)

var (
	// taskSpawnAway 两个 522 触发器、迟谷的警戒范围都不沾的站位。
	taskSpawnAway = [4]float64{100, 6, -60, 0}
	// taskSpawnThugSpot 触发器 2a 里（圆心北侧 1 米）。
	taskSpawnThugSpot = [4]float64{172, 6.2, -123, 0}
	// taskSpawnThugSpotOutside 离两个触发器都 6 米开外。
	taskSpawnThugSpotOutside = [4]float64{176, 6, -119, 0}
	// taskSpawnPassSpot / taskSpawnPassNext 另一个触发器 museborn_ydtx_2 里（圆心
	// (185.952, 5.458, -113.892)，半径 5）连着的两个位置——追踪栏的自动寻路从赵子亟
	// 那边跑向 (172,6,-124) 会斜穿这个圆：跑着过去的两条上报。
	taskSpawnPassSpot = [4]float64{186, 5.5, -114.5, 0}
	taskSpawnPassNext = [4]float64{185.3, 5.5, -115.1, 0}
)

// newTaskSpawnFixture 新手副本里已进场（视口簿记建好）的在线玩家，站在 taskSpawnAway。
// 站定之后的出怪等待关掉——这里核的是「停下」判据与刷怪 / 撤场，等待本身在
// npcduel_test.go（TestTaskSpawnWaitCueAndSpawn）。
func newTaskSpawnFixture(t *testing.T, conn uint32) (*Server, *Player, *[][]byte) {
	t.Helper()
	s := newNpcTestServer(t)
	taskTestNoTimers(t)
	t.Setenv("NINEYIN_LOOT_MODE", "off")
	t.Setenv("NINEYIN_TASK_SPAWN_WAIT", "0")
	if s.npcTaskCatalogOf() == nil {
		t.Fatal("任务目录缺席")
	}
	pl := newTaskSpawnPlayer(t, s, conn)
	blankTasks(pl)
	pl.npcMu.Lock()
	pl.npcScene, pl.npcVisible = taskSpawnScene, map[uint32]bool{}
	pl.npcMu.Unlock()
	pl.roleState.Position = taskSpawnAway
	return s, pl, captureFrames(t)
}

// newTaskSpawnPlayer 登记进玩家表的在线玩家（带真建号种子的角色态）。撤场的 0x0E /
// 视口簿记清理按玩家表找看得到这只怪的人，没登记的玩家收不到。用例结束后置离线。
func newTaskSpawnPlayer(t *testing.T, s *Server, conn uint32) *Player {
	t.Helper()
	state, err := rolestate.BuildRoleState(rolestate.DefaultBook, 1, "", 0)
	if err != nil {
		t.Fatalf("build role state: %v", err)
	}
	pl := s.players.AddPlayer(conn, 0, "")
	pl.State, pl.roleState, pl.haveRoleState = PlOnline, state, true
	pl.setWireIdent(wireIdent{0x350000F3, 0x0000102A})
	pl.posSaveAt = time.Now().Add(time.Hour) // 位移收编不触发存档（测试内网无连接）
	t.Cleanup(func() { pl.State = PlOffline })
	return pl
}

// taskSpawnStep 任务的某一步（步骤域行号）。
func taskSpawnStep(t *testing.T, s *Server, taskID, index int) taskdata.Step {
	t.Helper()
	for _, step := range catalogTask(s.npcTaskCatalogOf(), taskID).Steps {
		if step.Index == index {
			return step
		}
	}
	t.Fatalf("任务 %d 没有步骤 %d", taskID, index)
	return taskdata.Step{}
}

// taskSpawnAccept1341 走统一接取入口接上 1341（前置 1347 记已交），停在第一步 522。
func taskSpawnAccept1341(t *testing.T, s *Server, pl *Player) {
	t.Helper()
	completePreTasks(s, pl, 1341)
	if !s.acceptNPCTask(pl, 1341, "test") {
		t.Fatal("接取 1341 失败")
	}
	if track := pl.roleState.TaskTrackOf(1341); track == nil || track.Step != 1 {
		t.Fatalf("1341 应停在第一步 522: %+v", track)
	}
}

// taskSpawnMonsters 玩家场上的任务怪（尸体停留期内的也在内）。
func taskSpawnMonsters(s *Server, pl *Player) []npcfeed.Spawn {
	return s.dynamic.taskSpawnsOf(persistKey(pl.Conn1, pl.Conn2), taskSpawnScene)
}

// taskSpawnLiveMonsters 场上还活着的任务怪（已打死的、尸体还没清的不算）。
func taskSpawnLiveMonsters(s *Server, pl *Player) []npcfeed.Spawn {
	var out []npcfeed.Spawn
	for _, spawn := range taskSpawnMonsters(s, pl) {
		if f := s.existingFighter(taskSpawnScene, spawn.ObjectID); f == nil || !f.isDead() {
			out = append(out, spawn)
		}
	}
	return out
}

// assertTaskMonsterGone 怪已撤场：登记表、视口簿记里都没有它。
func assertTaskMonsterGone(t *testing.T, s *Server, pl *Player, spawn npcfeed.Spawn, what string) {
	t.Helper()
	if _, ok := s.dynamic.spawnOf(taskSpawnScene, spawn.ObjectID); ok {
		t.Errorf("%s：登记表里仍有 %s", what, spawn.ConfigID)
	}
	pl.npcMu.Lock()
	seen := pl.npcVisible[spawn.ObjectID]
	pl.npcMu.Unlock()
	if seen {
		t.Errorf("%s：视口簿记里仍有 %s", what, spawn.ConfigID)
	}
}

// taskSpawnFrameCount 下行帧里这只怪的 0x28 物化帧 / 0x0E 注销帧条数。
func taskSpawnFrameCount(frames [][]byte, spawn npcfeed.Spawn, op byte) int {
	n := 0
	for _, frame := range frames {
		if _, ok := taskSpawnFrameIs(frame, spawn, op); ok {
			n++
		}
	}
	return n
}

// taskSpawnFrameIndex 第一条这只怪的 op 帧的下标（没有返回 -1）。
func taskSpawnFrameIndex(frames [][]byte, spawn npcfeed.Spawn, op byte) int {
	for i, frame := range frames {
		if _, ok := taskSpawnFrameIs(frame, spawn, op); ok {
			return i
		}
	}
	return -1
}

// taskSpawnFrameIs 这帧是不是这只怪的 op 帧（0x28 物化：对象号 [10:14] / 拥有者
// [14:18]；0x0E 注销：[1:5] / [5:9]）。
func taskSpawnFrameIs(frame []byte, spawn npcfeed.Spawn, op byte) (int, bool) {
	objectAt, ownerAt := 1, 5
	if op != 0x0E {
		if op != 0x28 {
			return 0, false
		}
		objectAt, ownerAt = 10, 14
	}
	if len(frame) < ownerAt+4 || frame[0] != op {
		return 0, false
	}
	return 0, binary.LittleEndian.Uint32(frame[objectAt:]) == spawn.ObjectID &&
		binary.LittleEndian.Uint32(frame[ownerAt:]) == spawn.OwnerID
}

// killTaskMonster 走真击杀簇的次序记一杀（combathit.go 的死亡结算是同一个次序）：
// 战斗体切死亡态 → afterNpcDeath（掉落 / 清尸排程）→ taskKillProgress（记进当前
// 杀怪步，任务帧并进汇里）→ 汇下发。
func killTaskMonster(s *Server, pl *Player, f *npcFighter) {
	sink := s.sinkFor(pl)
	sink.subject(f)
	f.mu.Lock()
	killNpcLocked(f, combatNow())
	f.hp = 0
	f.mu.Unlock()
	s.afterNpcDeath(f, pl)
	s.taskKillProgress(pl, f, sink)
	sink.flush()
}

// taskSpawnRest 把会话的「停下」计时刻度拨到 dwell 之前（不真等时限）。
func taskSpawnRest(t *testing.T, pl *Player, dwell time.Duration) {
	t.Helper()
	pl.taskMu.Lock()
	defer pl.taskMu.Unlock()
	for _, ss := range pl.taskSpawns {
		ss.restAt = time.Now().Add(-2 * dwell)
	}
}

// taskSpawnStand 玩家在 pos 停下：第一条位移上报起计时，停够时限再来一条同位置的
// 上报（客户端站着约半秒一条）。
func taskSpawnStand(t *testing.T, s *Server, pl *Player, pos [4]float64) {
	t.Helper()
	s.absorbPlayerPosition(pl, pos)
	taskSpawnRest(t, pl, taskSpawnDwell)
	s.absorbPlayerPosition(pl, pos)
}

// taskSpawnToBoss 1341 走到第二步：接取 → 走进触发器 2a 停下刷出打手 → 杀掉，返回
// 场上的迟谷摆放。
func taskSpawnToBoss(t *testing.T, s *Server, pl *Player) npcfeed.Spawn {
	t.Helper()
	taskSpawnAccept1341(t, s, pl)
	taskSpawnStand(t, s, pl, taskSpawnThugSpot)
	for _, spawn := range taskSpawnMonsters(s, pl) {
		killTaskMonster(s, pl, s.fighterFor(taskSpawnScene, spawn))
	}
	if track := pl.roleState.TaskTrackOf(1341); track.Step != 2 || len(track.Cur) != 1 || track.Cur[0] != 1 {
		t.Fatalf("打手杀完应翻到 518: %+v", track)
	}
	live := taskSpawnLiveMonsters(s, pl)
	if len(live) != 1 || live[0].ConfigID != taskSpawnBossID {
		t.Fatalf("518 应只刷迟谷一只（活着的）: %+v", live)
	}
	return live[0]
}

// 到点刷怪＋步骤怪＋击杀记进度：1341 从接取走到完成、链推 1342。
func TestTaskSpawnGuide1341ReachThenKill(t *testing.T) {
	s, pl, frames := newTaskSpawnFixture(t, 41)
	taskSpawnAccept1341(t, s, pl)
	step522 := taskSpawnStep(t, s, 1341, 522)
	if step522.Key != taskSpawnThugID || npcTaskStepMax(step522) != 1 {
		t.Fatalf("猎杀行 522 应是打手一只: %+v", step522)
	}

	// 接取后：有会话、还没刷——522 只有两个区域触发器，人不在触发器里。
	ss := pl.taskSpawns[1341]
	if ss == nil || ss.step != 522 || ss.spawned || len(taskSpawnMonsters(s, pl)) != 0 {
		t.Fatalf("接取后应建会话且未刷怪: %+v monsters=%+v", ss, taskSpawnMonsters(s, pl))
	}
	if len(ss.plan.triggers) != 2 || len(ss.plan.monsters) != 0 || ss.plan.synth == nil ||
		ss.plan.synth.configID != taskSpawnThugID || ss.plan.synth.count != 1 {
		t.Fatalf("522 的方案应是两个触发器＋按猎杀行合成一只打手: %+v", ss.plan)
	}
	if immediate, scheduled := s.npcTaskAutoStepKind(pl, catalogTask(s.npcTaskCatalogOf(), 1341), step522); immediate || scheduled {
		t.Fatalf("刷得出真怪的步骤不该再占位推进: %t/%t", immediate, scheduled)
	}

	// 占位推进到点：这一步不是占位步，什么都不发生。
	s.npcTaskStubTick(pl, 1341)
	if track := pl.roleState.TaskTrackOf(1341); track.Step != 1 || len(track.Cur) != 0 {
		t.Fatalf("占位推进不该记进度: %+v", track)
	}

	// 不在触发器里的位移不刷。
	*frames = nil
	s.absorbPlayerPosition(pl, taskSpawnThugSpotOutside)
	if monsters := taskSpawnMonsters(s, pl); len(monsters) != 0 {
		t.Fatalf("不在触发器里不该刷怪: %+v", monsters)
	}

	// 跑着穿过触发器 2（自动寻路会路过的那个）不刷；刚进触发器 2a 的第一条上报也只起
	// 计时——到点认的是停下。
	s.absorbPlayerPosition(pl, taskSpawnPassSpot)
	s.absorbPlayerPosition(pl, taskSpawnPassNext)
	s.absorbPlayerPosition(pl, taskSpawnThugSpot)
	if monsters := taskSpawnMonsters(s, pl); len(monsters) != 0 {
		t.Fatalf("跑着穿过 / 刚进触发器不该刷怪: %+v", monsters)
	}

	// 在触发器 2a 里停下：打手现合成，围着触发器圆心刷在玩家那一侧。
	taskSpawnRest(t, pl, taskSpawnDwell)
	s.absorbPlayerPosition(pl, taskSpawnThugSpot)
	monsters := taskSpawnMonsters(s, pl)
	if len(monsters) != 1 || monsters[0].ConfigID != taskSpawnThugID {
		t.Fatalf("在触发器里停下后应刷一只打手: %+v", monsters)
	}
	thug := monsters[0]
	// 怪物族＋一次性对象：尸体停留按模板 DestroyTime 走（打手 5 秒 / 带掉落 30 秒，与摆点上
	// 的步骤怪同一口径）、停留期满注销。
	if !thug.Monster || !thug.Once {
		t.Errorf("合成的打手应是怪物族的一次性对象: Monster=%t Once=%t", thug.Monster, thug.Once)
	}
	if keep, loot := thug.CorpseKeepDelay(), thug.CorpseLootKeepDelay(); keep != 5*time.Second || loot != 30*time.Second {
		t.Errorf("打手尸体停留应按模板: 无掉落 %s / 带掉落 %s, want 5s / 30s", keep, loot)
	}
	if d := math.Hypot(float64(thug.X)-taskSpawnAnchorX, float64(thug.Z)-taskSpawnAnchorZ); math.Abs(d-taskSpawnRing) > 0.01 {
		t.Errorf("打手离触发器圆心 %.2f 米，应为 %.0f: (%.2f, %.2f, %.2f)", d, taskSpawnRing, thug.X, thug.Y, thug.Z)
	}
	if (float64(thug.Z)-taskSpawnAnchorZ)*(taskSpawnThugSpot[2]-taskSpawnAnchorZ) <= 0 {
		t.Errorf("打手应刷在玩家那一侧: z=%.2f（圆心 %d，玩家 %g）", thug.Z, taskSpawnAnchorZ, taskSpawnThugSpot[2])
	}
	pl.npcMu.Lock()
	seen := pl.npcVisible[thug.ObjectID]
	pl.npcMu.Unlock()
	if !seen || taskSpawnFrameCount(*frames, thug, 0x28) != 1 {
		t.Errorf("打手应进视口簿记并物化一条: seen=%t 0x28=%d ops=% x", seen, taskSpawnFrameCount(*frames, thug, 0x28), opOf(*frames))
	}
	// 强度按模板行等级（1 级）对齐，不是 FightID 280 那一行的 61 级数值（血 38056）。
	if hp := s.fighterFor(taskSpawnScene, thug).maxHPLocked(); hp != 51 {
		t.Errorf("打手血上限 = %d, want 51", hp)
	}
	if track := pl.roleState.TaskTrackOf(1341); track.Step != 1 || len(track.Cur) != 0 {
		t.Fatalf("刷怪不记进度: %+v", track)
	}
	// 再在触发器里走一步：一轮只刷一次。
	*frames = nil
	s.absorbPlayerPosition(pl, [4]float64{171, 6.2, -123.5, 0})
	if monsters := taskSpawnMonsters(s, pl); len(monsters) != 1 || monsters[0].ObjectID != thug.ObjectID {
		t.Fatalf("一轮只刷一次: %+v", monsters)
	}
	if ss := pl.taskSpawns[1341]; ss.spawned != true || ss.failed {
		t.Fatalf("会话态异常: %+v", ss)
	}

	// 杀掉打手 → 522 记满翻到 518：迟谷刷在摆点上，物化帧排在任务帧之后（不抢在
	// 死亡帧 / 任务帧前面）。
	*frames = nil
	killTaskMonster(s, pl, s.fighterFor(taskSpawnScene, thug))
	track := pl.roleState.TaskTrackOf(1341)
	if track.Step != 2 || len(track.Cur) != 1 || track.Cur[0] != 1 {
		t.Fatalf("打手杀完应翻到 518: %+v", track)
	}
	if ss := pl.taskSpawns[1341]; ss == nil || ss.step != 518 || !ss.spawned || len(ss.plan.monsters) != 1 || ss.plan.monsters[0].ConfigID != taskSpawnBossID {
		t.Fatalf("会话应切到 518（迟谷摆在摆点）: %+v", ss)
	}
	// 打手的尸体留在场上等清尸流程；活着的只有迟谷。
	if _, ok := s.dynamic.spawnOf(taskSpawnScene, thug.ObjectID); !ok {
		t.Errorf("打手尸体不该在换步时注销")
	}
	monsters = taskSpawnLiveMonsters(s, pl)
	if len(monsters) != 1 || monsters[0].ConfigID != taskSpawnBossID {
		t.Fatalf("518 应只刷迟谷一只: %+v", monsters)
	}
	boss := monsters[0]
	if math.Abs(float64(boss.X)-taskSpawnBossX) > 0.001 || math.Abs(float64(boss.Z)-taskSpawnBossZ) > 0.001 {
		t.Errorf("迟谷应刷在摆点上: (%.3f, %.3f, %.3f)", boss.X, boss.Y, boss.Z)
	}
	if hp := s.fighterFor(taskSpawnScene, boss).maxHPLocked(); hp != 126 {
		t.Errorf("迟谷血上限 = %d, want 126（9 级标准值）", hp)
	}
	okAt, bossAt := -1, taskSpawnFrameIndex(*frames, boss, 0x28)
	for i, frame := range *frames {
		if frame[0] == 0x1E && strings.Contains(taskMessageLine(t, frame), `"task_ok"`) {
			okAt = i
			break
		}
	}
	if okAt < 0 || bossAt < okAt {
		t.Errorf("迟谷的物化帧应排在 task_ok 之后: task_ok=%d 0x28=%d ops=% x", okAt, bossAt, opOf(*frames))
	}
	if n := taskSpawnFrameCount(*frames, thug, 0x0E); n != 0 {
		t.Errorf("打手尸体留给清尸流程，换步不提前注销: 0x0E=%d", n)
	}

	// 杀掉迟谷 → 1341 完成（末步自动提交）→ 链推 1342；会话撤、尸体不提前注销。
	*frames = nil
	killTaskMonster(s, pl, s.fighterFor(taskSpawnScene, boss))
	if pl.taskAcceptedContains(1341) || !pl.taskAcceptedContains(1342) {
		t.Fatalf("1341 完成后应链推 1342: %+v", pl.roleState.TaskAccepted)
	}
	if len(pl.taskSpawns) != 0 {
		t.Fatalf("1341 完成后会话应撤: %+v", pl.taskSpawns)
	}
	if n := taskSpawnFrameCount(*frames, boss, 0x0E); n != 0 {
		t.Errorf("迟谷尸体留给清尸流程: 0x0E=%d", n)
	}
}

// 步骤怪：1346 的杀怪步 521 目标是崔仁兴，摆放里另有八个杀手（护驾）。杀掉目标
// 这一步就过——还活着的护驾发 0x0E 撤掉，尸体不动。
func TestTaskSpawnStepDoneDespawnsLeftovers(t *testing.T) {
	t.Setenv("NINEYIN_TASK_SPAWN_TASKS", "1341,1346") // 1346 缺省不放开（见 taskspawn.go 文件头）
	s, pl, frames := newTaskSpawnFixture(t, 42)
	completePreTasks(s, pl, 1346)
	if !s.acceptNPCTask(pl, 1346, "test") {
		t.Fatal("接取 1346 失败")
	}
	// 第一步是事件步（占位推进）；过去之后杀怪步 521 成为当前步，怪刷在摆点上。
	if len(pl.taskSpawns) != 0 {
		t.Fatalf("事件步不该有刷怪会话: %+v", pl.taskSpawns)
	}
	s.npcTaskStubTick(pl, 1346)
	if track := pl.roleState.TaskTrackOf(1346); track.Step != 2 {
		t.Fatalf("事件步占位后应在杀怪步 521: %+v", track)
	}
	var boss, killers = npcfeed.Spawn{}, map[uint32]npcfeed.Spawn{}
	for _, spawn := range taskSpawnMonsters(s, pl) {
		if spawn.ConfigID == "bossborn003003" {
			boss = spawn
		} else {
			killers[spawn.ObjectID] = spawn
		}
		if !spawn.Once {
			t.Errorf("%s 应是一次性对象（任务怪不走摆放怪的重生）", spawn.ConfigID)
		}
	}
	if boss.ObjectID == 0 || len(killers) != 8 {
		t.Fatalf("521 应刷崔仁兴一只＋杀手八只: %+v", taskSpawnMonsters(s, pl))
	}

	*frames = nil
	killTaskMonster(s, pl, s.fighterFor(taskSpawnScene, boss))
	if track := pl.roleState.TaskTrackOf(1346); track.Step != 3 || len(track.Cur) != 2 || track.Cur[1] != 1 {
		t.Fatalf("崔仁兴杀掉应记满 521 翻到剧情步: %+v", track)
	}
	if len(pl.taskSpawns) != 0 {
		t.Fatalf("步骤过后会话应撤: %+v", pl.taskSpawns)
	}
	for _, killer := range killers {
		assertTaskMonsterGone(t, s, pl, killer, "步骤过后")
		if n := taskSpawnFrameCount(*frames, killer, 0x0E); n != 1 {
			t.Errorf("活着的杀手应发一条注销帧: %s 0x0E=%d", killer.ConfigID, n)
		}
	}
	if n := taskSpawnFrameCount(*frames, boss, 0x0E); n != 0 {
		t.Errorf("崔仁兴的尸体留给清尸流程: 0x0E=%d", n)
	}
}

// 任务影像在播不刷（官服 1341 的怪是 474 影像结束后才出现的）；影像收尾对账后
// 接着刷——人在触发器里，同样要停下才刷。
func TestTaskSpawnWaitsForMovie(t *testing.T) {
	s, pl, frames := newTaskSpawnFixture(t, 44)
	pl.roleState.Position = taskSpawnThugSpot // 接取时就站在触发器里
	completePreTasks(s, pl, 1341)
	s.npcTaskLocked(pl, func() { s.npcTaskStartMovie(pl, taskdata.Task{ID: 1341, AcceptMovie: 474}) })
	if !s.acceptNPCTask(pl, 1341, "test") {
		t.Fatal("接取 1341 失败")
	}
	if ss := pl.taskSpawns[1341]; ss == nil || ss.spawned || len(taskSpawnMonsters(s, pl)) != 0 {
		t.Fatalf("影像期间不该刷: %+v monsters=%+v", ss, taskSpawnMonsters(s, pl))
	}
	*frames = nil
	s.handleMovieMsg(pl, customMsg(806, customInt(474)), 806)
	if monsters := taskSpawnMonsters(s, pl); len(monsters) != 0 {
		t.Fatalf("影像刚结束还没停稳，不该立刻刷: %+v", monsters)
	}
	taskSpawnStand(t, s, pl, taskSpawnThugSpot)
	if monsters := taskSpawnMonsters(s, pl); len(monsters) != 1 || monsters[0].ConfigID != taskSpawnThugID {
		t.Fatalf("影像结束后停下应刷出打手: %+v", monsters)
	} else if taskSpawnFrameCount(*frames, monsters[0], 0x28) != 1 {
		t.Errorf("打手应物化一条: ops=% x", opOf(*frames))
	}
}

// 「到点」认停下不认路过：跑着穿过触发器不刷（追踪栏的自动寻路从赵子亟那边跑向
// (172,6,-124) 会斜穿另一个触发器 museborn_ydtx_2 的圆——跑着就刷的话打手落在半道上，
// 人跑到指定位置反而看不到怪）；在触发器里停下才刷。客户端站着不动、不再上报时由
// 每秒一眼放行。
func TestTaskSpawnWaitsForStop(t *testing.T) {
	s, pl, _ := newTaskSpawnFixture(t, 57)
	taskSpawnAccept1341(t, s, pl)
	ss := pl.taskSpawns[1341]
	// 追踪栏那一条：从赵子亟那边跑向 (172,6,-124)，在触发器 2 的圆里连报两条。
	s.absorbPlayerPosition(pl, taskSpawnPassSpot)
	if ss.restAt.IsZero() {
		t.Fatal("位移上报应起停下的计时")
	}
	s.absorbPlayerPosition(pl, taskSpawnPassNext)
	s.taskSpawnTick()
	if monsters := taskSpawnMonsters(s, pl); len(monsters) != 0 {
		t.Fatalf("跑着穿过触发器不该刷: %+v", monsters)
	}
	// 停在触发器 2 里也会刷——官服文案「如果附近没打手，请耐心等待」，两个触发器任选。
	taskSpawnStand(t, s, pl, taskSpawnPassNext)
	monsters := taskSpawnMonsters(s, pl)
	if len(monsters) != 1 || monsters[0].ConfigID != taskSpawnThugID {
		t.Fatalf("在触发器 2 里停下应刷出打手: %+v", monsters)
	}
	if d := math.Hypot(float64(monsters[0].X)-185.952, float64(monsters[0].Z)+113.892); math.Abs(d-taskSpawnRing) > 0.01 {
		t.Errorf("打手应围着触发器 2 的圆心 %.0f 米: %.2f", taskSpawnRing, d)
	}

	// 客户端不再上报（站着不动）：每秒一眼按更长的时限放行——一眼一秒、时限一秒半，
	// 第二眼不能把计时续回去。
	s, pl, _ = newTaskSpawnFixture(t, 58)
	taskSpawnAccept1341(t, s, pl)
	s.absorbPlayerPosition(pl, taskSpawnThugSpot)
	s.taskSpawnTick()
	if monsters := taskSpawnMonsters(s, pl); len(monsters) != 0 {
		t.Fatalf("刚注意到站位不该刷: %+v", monsters)
	}
	taskSpawnRest(t, pl, 500*time.Millisecond) // 第二眼：停了一秒（帮手拨的是两倍），还不够
	s.taskSpawnTick()
	if monsters := taskSpawnMonsters(s, pl); len(monsters) != 0 {
		t.Fatalf("没停够时限不该刷: %+v", monsters)
	}
	if rest := pl.taskSpawns[1341].restAt; time.Since(rest) >= taskSpawnIdleDwell {
		t.Fatalf("没等到时限的那一眼不该把计时续回去: 距上次换位置 %s", time.Since(rest))
	}
	taskSpawnRest(t, pl, 2*taskSpawnIdleDwell)
	s.taskSpawnTick()
	if monsters := taskSpawnMonsters(s, pl); len(monsters) != 1 {
		t.Fatalf("停够时限、客户端不再上报，每秒一眼应放行: %+v", monsters)
	}
}

// 步骤怪带着自己的警戒范围：迟谷 WakeupRange 40 米，玩家在触发器 2a 离它 28 米——
// 在范围内就索敌；范围外、NPC AI 关着时不索敌。
func TestTaskSpawnMonsterAggro(t *testing.T) {
	s, pl, _ := newTaskSpawnFixture(t, 45)
	boss := taskSpawnToBoss(t, s, pl)
	f := s.fighterFor(taskSpawnScene, boss)
	key := persistKey(pl.Conn1, pl.Conn2)
	if got := s.npcAggroRadius(boss); got != 40 {
		t.Fatalf("迟谷的警戒范围应取摆放的 WakeupRange 40: %v", got)
	}
	if d := math.Hypot(taskSpawnThugSpot[0]-taskSpawnBossX, taskSpawnThugSpot[2]-taskSpawnBossZ); d >= 40 {
		t.Fatalf("测试站位应在迟谷警戒范围内: %v", d)
	}
	// NPC AI 关着（A/B 开关）：不索敌。
	t.Setenv("NINEYIN_NPC_AI", "off")
	s.npcAggroTick()
	if f.fights(key) {
		t.Fatal("NINEYIN_NPC_AI=off 时任务怪不应索敌")
	}
	// 玩家在范围外：不索敌。
	t.Setenv("NINEYIN_NPC_AI", "on")
	pl.roleState.Position = taskSpawnAway
	s.npcAggroTick()
	if f.fights(key) {
		t.Fatal("范围外不应索敌")
	}
	// 在范围内：打过来。
	pl.roleState.Position = taskSpawnThugSpot
	s.npcAggroTick()
	if !f.fights(key) {
		t.Fatal("玩家进了警戒范围，迟谷应索敌")
	}
}

// 刷出来的怪都没了、这一步还没记满（漏记 / 被别的通路清掉）：没到间隔不重刷，到点
// 放行再刷一轮，不记进度。放行看两处——位移上报与每秒一眼（人站着不动、客户端不上报
// 也到得了）；到点刷怪的重刷同样要人在触发器里停下。
func TestTaskSpawnRespawnWhenAllGone(t *testing.T) {
	s, pl, _ := newTaskSpawnFixture(t, 46)
	taskSpawnAccept1341(t, s, pl)
	taskSpawnStand(t, s, pl, taskSpawnThugSpot)
	first := taskSpawnMonsters(s, pl)
	if len(first) != 1 {
		t.Fatalf("在触发器里停下应刷一只打手: %+v", first)
	}
	ss := pl.taskSpawns[1341]
	// setRest 到重刷间隔了，且「上一次换位置」距现在 d（0＝刚看过一眼，计时才起）。
	setRest := func(d time.Duration) {
		pl.taskMu.Lock()
		ss.respawnAt = time.Now().Add(-time.Second)
		ss.restAt = time.Now().Add(-d)
		pl.taskMu.Unlock()
	}
	for _, spawn := range first {
		s.releaseDynamic(spawn.ObjectID, true)
	}
	// 没到间隔：位移上报、每秒一眼都不重刷。
	s.absorbPlayerPosition(pl, taskSpawnThugSpot)
	s.taskSpawnTick()
	if monsters := taskSpawnMonsters(s, pl); len(monsters) != 0 {
		t.Fatalf("没到重刷间隔不该重刷: %+v", monsters)
	}
	// 到点了，但刚看过一眼、计时才起：先不刷。
	setRest(0)
	s.taskSpawnTick()
	if monsters := taskSpawnMonsters(s, pl); len(monsters) != 0 {
		t.Fatalf("间隔到了也要在触发器里停够时限: %+v", monsters)
	}
	// 停够时限：每秒一眼放行，再刷一轮；不记进度。
	setRest(2 * taskSpawnIdleDwell)
	s.taskSpawnTick()
	second := taskSpawnMonsters(s, pl)
	if len(second) != 1 || second[0].ConfigID != taskSpawnThugID {
		t.Fatalf("到点应再刷一轮（人还停在触发器里）: %+v", second)
	}
	if track := pl.roleState.TaskTrackOf(1341); track.Step != 1 || len(track.Cur) != 0 {
		t.Fatalf("重刷不记进度: %+v", track)
	}
	// 人已不在触发器里：间隔到了、也停下了，这一轮刷不出来，等他走回去。
	for _, spawn := range second {
		s.releaseDynamic(spawn.ObjectID, true)
	}
	setRest(2 * taskSpawnDwell)
	s.absorbPlayerPosition(pl, taskSpawnAway)
	s.taskSpawnTick()
	if monsters := taskSpawnMonsters(s, pl); len(monsters) != 0 {
		t.Fatalf("不在触发器里不该重刷: %+v", monsters)
	}
	// 走回触发器停下：重刷（位移上报那一条路）。
	taskSpawnStand(t, s, pl, taskSpawnThugSpot)
	if monsters := taskSpawnMonsters(s, pl); len(monsters) != 1 {
		t.Fatalf("走回触发器停下应重刷: %+v", monsters)
	}
}

// 进场 / 切场景 / 下线：没进场不建会话；站在触发器里进场当场刷；切走会话清、怪
// 注销，回来还在这一步就重新刷；下线一并清。
func TestTaskSpawnSceneLifecycle(t *testing.T) {
	s := newNpcTestServer(t)
	taskTestNoTimers(t)
	t.Setenv("NINEYIN_LOOT_MODE", "off")
	t.Setenv("NINEYIN_TASK_SPAWN_WAIT", "0")
	pl := newTaskSpawnPlayer(t, s, 47)
	blankTasks(pl)
	pl.roleState.Position = taskSpawnThugSpot // 人已经走到触发器里
	completePreTasks(s, pl, 1341)
	if !s.acceptNPCTask(pl, 1341, "test") {
		t.Fatal("接取 1341 失败")
	}
	if len(pl.taskSpawns) != 0 {
		t.Fatalf("没进场不该建会话: %+v", pl.taskSpawns)
	}
	frames := captureFrames(t)
	// enter 进一个场景：切图先落权威态（transferPlayer 同款——摆放目录按角色档里的场景
	// 解析），再走进场物化与进场景对账。
	enter := func(dir, resource string, pos [4]float64) {
		pl.roleState.Scene, pl.roleState.Resource, pl.roleState.Position = `ini\scene\`+dir, resource, pos
		for _, frame := range s.sceneNPCEnter(pl, resource, pos) {
			s.sendToClient(pl, frame)
		}
		s.npcTaskEnterScene(pl)
	}
	enter(taskSpawnScene, taskSpawnScene, taskSpawnThugSpot)
	first := taskSpawnMonsters(s, pl)
	if len(first) != 1 || taskSpawnFrameCount(*frames, first[0], 0x28) != 1 {
		t.Fatalf("站在触发器里进场应刷出打手一条物化: %+v", first)
	}

	// 切到烟雨庄：会话清、怪注销（客户端对象随 0x0C 重建，不发注销帧）；那边没有
	// 这一步的摆放，不建会话。
	enter("born03_YanYuZhuang", "born03", [4]float64{482.5, 13.7, 1008, 1.56})
	assertTaskMonsterGone(t, s, pl, first[0], "切场景")
	if len(pl.taskSpawns) != 0 {
		t.Fatalf("切场景后会话应清: %+v", pl.taskSpawns)
	}

	// 回到新手副本、还站在触发器里：任务还在这一步，重新刷。
	*frames = nil
	enter(taskSpawnScene, taskSpawnScene, taskSpawnThugSpot)
	again := taskSpawnMonsters(s, pl)
	if len(again) != 1 || taskSpawnFrameCount(*frames, again[0], 0x28) != 1 {
		t.Fatalf("回场后应重新刷出打手: %+v", again)
	}

	// 下线：会话与怪一并清。
	s.playerLeave(pl)
	assertTaskMonsterGone(t, s, pl, again[0], "下线")
	if pl.taskSpawns != nil {
		t.Fatalf("下线后会话应清: %+v", pl.taskSpawns)
	}
}

// 切图（transferPlayer）：还活着的任务怪先发 0x0E 清掉（排在 0x0C 之前），会话作废。
func TestTaskSpawnTransferAbandons(t *testing.T) {
	s, pl := newCustomTestServer(t)
	pl.State = PlOnline // 刚登记的玩家还没走登录
	t.Cleanup(func() { pl.State = PlOffline })
	taskTestNoTimers(t)
	t.Setenv("NINEYIN_LOOT_MODE", "off")
	t.Setenv("NINEYIN_TASK_SPAWN_WAIT", "0")
	blankTasks(pl)
	pl.roleState.Scene, pl.roleState.Resource = `ini\scene\`+taskSpawnScene, taskSpawnScene
	pl.npcScene, pl.npcVisible = taskSpawnScene, map[uint32]bool{}
	pl.roleState.Position = taskSpawnThugSpot
	completePreTasks(s, pl, 1341)
	if !s.acceptNPCTask(pl, 1341, "test") {
		t.Fatal("接取 1341 失败")
	}
	thugs := taskSpawnMonsters(s, pl)
	if len(thugs) != 1 {
		t.Fatalf("站在触发器里接取应刷出打手: %+v", thugs)
	}
	frames := captureFrames(t)
	dest, _ := resolveSceneDestination("born01")
	if err := s.transferPlayer(pl, dest, "test"); err != nil {
		t.Fatalf("切图: %v", err)
	}
	assertTaskMonsterGone(t, s, pl, thugs[0], "切图")
	if len(pl.taskSpawns) != 0 {
		t.Fatalf("切图后会话应作废: %+v", pl.taskSpawns)
	}
	removeAt, switchAt := taskSpawnFrameIndex(*frames, thugs[0], 0x0E), -1
	for i, frame := range *frames {
		if frame[0] == 0x0C {
			switchAt = i
			break
		}
	}
	if removeAt < 0 || switchAt < 0 || removeAt > switchAt {
		t.Errorf("打手的注销帧应在切图帧 0x0C 之前: 0x0E=%d 0x0C=%d ops=% x", removeAt, switchAt, opOf(*frames))
	}
}

// 开关 NINEYIN_TASK_SPAWN=off：整块关停，1341 两步回到占位推进。
func TestTaskSpawnSwitchOffFallsBackToStub(t *testing.T) {
	t.Setenv("NINEYIN_TASK_SPAWN", "off")
	s, pl, _ := newTaskSpawnFixture(t, 48)
	taskSpawnAccept1341(t, s, pl)
	s.absorbPlayerPosition(pl, taskSpawnThugSpot)
	if len(pl.taskSpawns) != 0 || len(taskSpawnMonsters(s, pl)) != 0 {
		t.Fatalf("开关关着不该建会话 / 刷怪: %+v", pl.taskSpawns)
	}
	s.npcTaskStubTick(pl, 1341)
	if track := pl.roleState.TaskTrackOf(1341); track.Step != 2 || len(track.Cur) != 1 {
		t.Fatalf("开关关着应照旧占位推进: %+v", track)
	}
	s.npcTaskStubTick(pl, 1341)
	if pl.taskAcceptedContains(1341) || !pl.taskAcceptedContains(1342) {
		t.Fatalf("占位走完应链推 1342: %+v", pl.roleState.TaskAccepted)
	}
}

// 没进场（视口簿记没建，没有地方物化）、不是引导链任务：不刷，照旧占位推进。
func TestTaskSpawnYieldsWhenNotApplicable(t *testing.T) {
	s := newNpcTestServer(t)
	taskTestNoTimers(t)
	pl := newTaskTestPlayer(t, 49)
	blankTasks(pl)
	pl.npcScene = taskSpawnScene // 只挂了场景名、没进场
	completePreTasks(s, pl, 1341)
	if !s.acceptNPCTask(pl, 1341, "test") {
		t.Fatal("接取 1341 失败")
	}
	s.absorbPlayerPosition(pl, taskSpawnThugSpot)
	if len(pl.taskSpawns) != 0 {
		t.Fatalf("没进场不该建会话: %+v", pl.taskSpawns)
	}
	s.npcTaskStubTick(pl, 1341)
	if track := pl.roleState.TaskTrackOf(1341); track.Step != 2 || len(track.Cur) != 1 {
		t.Fatalf("没进场应照旧占位推进: %+v", track)
	}

	// 非引导任务的同一步骤行（全树都有任务触发摆放，只对引导链生效）。
	s, pl, _ = newTaskSpawnFixture(t, 50)
	taskObjectiveCatalog(t, taskdata.Task{ID: 9003, Title: "非引导", AcceptNpc: "WorldNpc00001", SubmitNpc: "WorldNpc00001",
		AcceptMenuKey: "CanAcceptMenu_9003", TitleKey: "title_9003", Steps: []taskdata.Step{
			{Subtype: taskdata.StepHunter, Index: 522, Order: 1, MaxNum: 1, Key: taskSpawnThugID, TrackInfo: "hunterinfo_522"},
		}})
	blankTasks(pl)
	pl.roleState.Position = taskSpawnThugSpot
	if !s.acceptNPCTask(pl, 9003, "test") {
		t.Fatal("接取 9003 失败")
	}
	if len(pl.taskSpawns) != 0 || len(taskSpawnMonsters(s, pl)) != 0 {
		t.Fatalf("非引导任务不该刷: %+v", pl.taskSpawns)
	}
}

// 摆的怪里没有猎杀行要的那只（1343 的 523：目标是 cantsuccess，摆的是燃烧的房子）：
// 杀了也记不上，不算刷得出——照旧占位推进。
func TestTaskSpawnNeedsHuntTargetPlaced(t *testing.T) {
	t.Setenv("NINEYIN_TASK_SPAWN_TASKS", "1343")
	s, pl, _ := newTaskSpawnFixture(t, 51)
	completePreTasks(s, pl, 1343)
	if !s.acceptNPCTask(pl, 1343, "test") {
		t.Fatal("接取 1343 失败")
	}
	task := catalogTask(s.npcTaskCatalogOf(), 1343)
	step523 := taskSpawnStep(t, s, 1343, 523)
	if _, spawnable := s.taskSpawnPlanOf(taskSpawnScene, task, step523); spawnable {
		t.Fatalf("523 没有可杀的猎杀目标，不该判成刷得出: key=%q", step523.Key)
	}
	if placed := s.sceneNPCCatalog(taskSpawnScene).taskSpawnsFor(523); len(placed) == 0 {
		t.Fatal("523 在摆放表里应有行（否则这条用例没测到东西）")
	}
	// 519（护院三只＝目标）与 520（韩枫＝目标）照常刷得出。
	for _, index := range []int{519, 520} {
		step := taskSpawnStep(t, s, 1343, index)
		if plan, ok := s.taskSpawnPlanOf(taskSpawnScene, task, step); !ok || len(plan.monsters) == 0 {
			t.Errorf("步骤 %d 应刷得出: ok=%t %+v", index, ok, plan)
		}
	}
	// 1343 从 519 走到 523：519 的三只护院是真怪（占位让位），得杀了才过。
	if track := pl.roleState.TaskTrackOf(1343); track.Step != 1 || len(taskSpawnMonsters(s, pl)) != 3 {
		t.Fatalf("1343 接取后应刷出护院三只: %+v monsters=%+v", track, taskSpawnMonsters(s, pl))
	}
	s.npcTaskStubTick(pl, 1343)
	if track := pl.roleState.TaskTrackOf(1343); track.Step != 1 || len(track.Cur) != 0 {
		t.Fatalf("519 刷得出真怪，占位推进不该记: %+v", track)
	}
	for _, spawn := range taskSpawnMonsters(s, pl) {
		killTaskMonster(s, pl, s.fighterFor(taskSpawnScene, spawn))
	}
	// 交互步 575 走对话确认（这里直接记满），到 523。
	s.npcTaskLocked(pl, func() {
		s.npcTaskStepDone(pl, 1343, npcTaskStepTail{})
	})
	if track := pl.roleState.TaskTrackOf(1343); track.Step != 3 {
		t.Fatalf("交互步过后应在 523: %+v", track)
	}
	s.npcTaskStubTick(pl, 1343)
	if track := pl.roleState.TaskTrackOf(1343); track.Step != 4 || track.Cur[2] != 1 {
		t.Fatalf("523 应照旧占位推进到 520: %+v", track)
	}
	if live := taskSpawnLiveMonsters(s, pl); len(live) != 1 || live[0].ConfigID != "bossborn003002" {
		t.Fatalf("520 应刷出韩枫: %+v", live)
	}
}

// 刷失败（要物化时视口簿记已经没了——进场物化回退 npcEnterAborted 那种）：这一步
// 回到占位推进，任务不卡死；之后对账也不再试。
func TestTaskSpawnFailureFallsBackToStub(t *testing.T) {
	s, pl, _ := newTaskSpawnFixture(t, 52)
	taskSpawnAccept1341(t, s, pl)
	step522 := taskSpawnStep(t, s, 1341, 522)
	pl.npcMu.Lock()
	pl.npcVisible = nil
	pl.npcMu.Unlock()
	taskSpawnStand(t, s, pl, taskSpawnThugSpot)
	ss := pl.taskSpawns[1341]
	if ss == nil || !ss.failed || ss.spawned {
		t.Fatalf("刷失败应记在会话上: %+v", ss)
	}
	pl.npcMu.Lock()
	pl.npcVisible = map[uint32]bool{}
	pl.npcMu.Unlock()
	if immediate, scheduled := s.npcTaskAutoStepKind(pl, catalogTask(s.npcTaskCatalogOf(), 1341), step522); !scheduled || immediate {
		t.Fatalf("刷失败的步骤应回到占位推进: %t/%t", immediate, scheduled)
	}
	s.npcTaskLocked(pl, func() { s.taskSpawnSync(pl) })
	taskSpawnStand(t, s, pl, [4]float64{172, 6.2, -122.5, 0})
	if len(taskSpawnMonsters(s, pl)) != 0 {
		t.Fatalf("刷失败过的步骤不该再试: %+v", taskSpawnMonsters(s, pl))
	}
	s.npcTaskStubTick(pl, 1341)
	if track := pl.roleState.TaskTrackOf(1341); track.Step != 2 || len(track.Cur) != 1 {
		t.Fatalf("刷失败后应占位推进: %+v", track)
	}
	// 失败只压住它失败的那一步（522）：翻到 518 之后迟谷照常刷在摆点上。
	if ss := pl.taskSpawns[1341]; ss == nil || ss.failed || ss.step != 518 {
		t.Fatalf("会话应换到 518: %+v", ss)
	}
	if live := taskSpawnLiveMonsters(s, pl); len(live) != 1 || live[0].ConfigID != taskSpawnBossID {
		t.Fatalf("522 刷失败不该连累 518，迟谷应照常刷出: %+v", live)
	}
}

// taskSpawnSceneSeq 合成场景序号（数据根里不存在的摆放目录 → 空目录）。
var taskSpawnSceneSeq int64

// 合成场景（不依赖真档）：步骤怪刷在摆点上；只有触发器时按猎杀行合成；猎杀行要的
// 怪没有模板就不刷；目标排在护驾前面。
func TestTaskSpawnPlanSynthetic(t *testing.T) {
	t.Setenv("NINEYIN_TASK_SPAWN_TASKS", "9004")
	s, pl, _ := newTaskSpawnFixture(t, 53)
	scene := fmt.Sprintf("taskspawn_test_%d", atomic.AddInt64(&taskSpawnSceneSeq, 1))
	pl.npcMu.Lock()
	pl.npcScene = scene
	pl.npcMu.Unlock()
	if placed := s.sceneNPCCatalog(scene).taskSpawnsFor(0); placed != nil {
		t.Fatal("空目录不该有任务摆放")
	}
	row := func(id, script string, x, z float32) npcfeed.TaskSpawn {
		return npcfeed.TaskSpawn{StepID: 9004, StepType: npcfeed.TaskSubTypeHunter,
			Spawn: npcfeed.Spawn{ConfigID: id, Script: script, X: x, Y: 5, Z: z, Template: map[string]string{}}}
	}
	catalog := s.sceneNPCCatalog(scene)
	catalog.taskSpawns = map[int][]npcfeed.TaskSpawn{
		9004: {row("museborn_test", "CommonNpc", 100, 200), row("escort_test", "AttackNpc", 98, 198), row("target_test", "AttackNpc", 102, 202)},
	}
	guide := taskdata.Task{ID: 9004, IsGuide: true, Steps: []taskdata.Step{{Subtype: taskdata.StepHunter, Index: 9004, MaxNum: 1, Key: "target_test"}}}
	plan, ok := s.taskSpawnPlanOf(scene, guide, guide.Steps[0])
	if !ok || len(plan.monsters) != 2 || plan.monsters[0].ConfigID != "target_test" || plan.monsters[1].ConfigID != "escort_test" ||
		plan.synth != nil {
		t.Fatalf("步骤怪方案：目标排前、护驾随后，不再走触发器合成: ok=%t %+v", ok, plan)
	}
	// 目标排在护驾前面：刷怪上限只截护驾。
	var escorts []npcfeed.TaskSpawn
	for k := 0; k < taskSpawnCap+5; k++ {
		escorts = append(escorts, row(fmt.Sprintf("escort_%d", k), "AttackNpc", float32(k), 198))
	}
	catalog.taskSpawns[9004] = append([]npcfeed.TaskSpawn{row("target_test", "AttackNpc", 102, 202)}, escorts...)
	if plan, _ = s.taskSpawnPlanOf(scene, guide, guide.Steps[0]); len(plan.monsters) != taskSpawnCap || plan.monsters[0].ConfigID != "target_test" {
		t.Fatalf("刷怪上限 %d 只，目标不能被截掉: %d 只，头一只 %q", taskSpawnCap, len(plan.monsters), plan.monsters[0].ConfigID)
	}
	catalog.taskSpawns[9004] = []npcfeed.TaskSpawn{row("museborn_test", "CommonNpc", 100, 200)}
	// 猎杀行要的怪没摆：只剩触发器，现合成看模板——没有模板就不刷。
	missing := taskdata.Task{ID: 9004, IsGuide: true, Steps: []taskdata.Step{{Subtype: taskdata.StepHunter, Index: 9004, MaxNum: 1, Key: "no_such_monster"}}}
	if _, ok := s.taskSpawnPlanOf(scene, missing, missing.Steps[0]); ok {
		t.Fatal("没有猎杀目标、模板也合成不出，不该判成刷得出")
	}
}

// 放开范围：缺省 1341 与 1343（2026-12-13 起；此前只放 1341——第二段领了暗器之后屋顶
// 不出怪）；1346 这类没对过官服流程的照旧占位，NINEYIN_TASK_SPAWN_TASKS 放开之后才刷，
// 显式给了任务表就按表来。
func TestTaskSpawnDefaultTasks(t *testing.T) {
	s, pl, _ := newTaskSpawnFixture(t, 54)
	completePreTasks(s, pl, 1343)
	if !s.acceptNPCTask(pl, 1343, "test") {
		t.Fatal("接取 1343 失败")
	}
	if monsters := taskSpawnMonsters(s, pl); len(monsters) != 3 {
		t.Fatalf("1343 缺省应刷出 519 的护院三只: %+v", monsters)
	}
	s.npcTaskStubTick(pl, 1343)
	if track := pl.roleState.TaskTrackOf(1343); track.Step != 1 || len(track.Cur) != 0 {
		t.Fatalf("缺省放开的 519 是真怪，占位推进不该记: %+v", track)
	}

	s, pl, _ = newTaskSpawnFixture(t, 55)
	completePreTasks(s, pl, 1346)
	if !s.acceptNPCTask(pl, 1346, "test") {
		t.Fatal("接取 1346 失败")
	}
	s.npcTaskStubTick(pl, 1346) // 事件步 568 占位过去，杀怪步 521 成为当前步
	if ss := pl.taskSpawns[1346]; ss != nil || len(taskSpawnMonsters(s, pl)) != 0 {
		t.Fatalf("1346 缺省不该刷: %+v", ss)
	}
	s.npcTaskStubTick(pl, 1346)
	if track := pl.roleState.TaskTrackOf(1346); track.Step != 3 || track.Cur[1] != 1 {
		t.Fatalf("1346 缺省应照旧占位推进: %+v", track)
	}

	s, pl, _ = newTaskSpawnFixture(t, 57)
	t.Setenv("NINEYIN_TASK_SPAWN_TASKS", "1341")
	completePreTasks(s, pl, 1343)
	if !s.acceptNPCTask(pl, 1343, "test") {
		t.Fatal("接取 1343 失败")
	}
	if len(pl.taskSpawns) != 0 || len(taskSpawnMonsters(s, pl)) != 0 {
		t.Fatalf("显式任务表里没有 1343 就不该刷: %+v", pl.taskSpawns)
	}

	s, pl, _ = newTaskSpawnFixture(t, 58)
	t.Setenv("NINEYIN_TASK_SPAWN_TASKS", "guide")
	completePreTasks(s, pl, 1343)
	if !s.acceptNPCTask(pl, 1343, "test") {
		t.Fatal("接取 1343 失败")
	}
	if monsters := taskSpawnMonsters(s, pl); len(monsters) != 3 {
		t.Fatalf("放开后 519 应刷出护院三只: %+v", monsters)
	}
}

// 强度对齐的开关：关掉就用战斗行原值——打手的 FightID 280 是 61 级行（血 38056）。
func TestTaskSpawnLevelStatsSwitch(t *testing.T) {
	t.Setenv("NINEYIN_NPC_LEVEL_STATS", "off")
	s, pl, _ := newTaskSpawnFixture(t, 56)
	taskSpawnAccept1341(t, s, pl)
	taskSpawnStand(t, s, pl, taskSpawnThugSpot)
	monsters := taskSpawnMonsters(s, pl)
	if len(monsters) != 1 {
		t.Fatalf("在触发器里停下应刷一只打手: %+v", monsters)
	}
	if hp := s.fighterFor(taskSpawnScene, monsters[0]).maxHPLocked(); hp != 38056 {
		t.Errorf("开关关着应取战斗行原值: 血上限 = %d, want 38056", hp)
	}
}

// 官服帧反推的血上限（taskspawn.go taskSpawnOfficialLife）不依赖等级对齐：对齐开关关着、
// 战斗行等级本来就与模板行相同，护院都该是 46 血；配置号不分大小写；共享的战斗行不被改。
// （初版把换血写在等级对齐函数的后半段，那两种情形提前返回、46 不生效。）
func TestTaskSpawnOfficialLifeWithoutLevelAlignment(t *testing.T) {
	s, _, _ := newTaskSpawnFixture(t, 298)
	templates, combat, err := npcfeed.LoadStore(npcfeed.ResolveRoot())
	if err != nil {
		t.Fatalf("装载模板: %v", err)
	}
	spawn, err := npcfeed.SpawnFromTemplate(templates, combat, taskResetGuardID, nil, nil, 0, 100, 5, 100, 0)
	if err != nil {
		t.Fatalf("模板 %s: %v", taskResetGuardID, err)
	}
	fightID := strings.TrimSpace(spawn.Template["FightID"])
	raw := spawn.Combat.Int("MaxLife")
	if raw == 46 || combat[fightID].Int("MaxLife") != raw {
		t.Fatalf("前提：战斗行原值不是 46（实得 %d）", raw)
	}
	if got := s.taskSpawnLeveled(spawn).Combat.Int("MaxLife"); got != 46 {
		t.Fatalf("按等级对齐之后应换上官服血上限 46，实得 %d", got)
	}
	// 对齐开关关着：战斗行不按等级换，血上限照换。
	t.Setenv("NINEYIN_NPC_LEVEL_STATS", "off")
	got := s.taskSpawnLeveled(spawn).Combat
	if got.Int("MaxLife") != 46 || got.Int("Level") != spawn.Combat.Int("Level") {
		t.Fatalf("开关关着：等级取战斗行原值 %d、血上限 46，实得 %d / %d",
			spawn.Combat.Int("Level"), got.Int("Level"), got.Int("MaxLife"))
	}
	t.Setenv("NINEYIN_NPC_LEVEL_STATS", "")
	// 对齐不发生：战斗行等级本来就跟模板行相同。
	same := spawn
	same.Combat = &npcfeed.CombatRow{ID: spawn.Combat.ID, Attrs: map[string]string{}}
	for name, value := range spawn.Combat.Attrs {
		same.Combat.Attrs[name] = value
	}
	same.Combat.Attrs["Level"] = strings.TrimSpace(same.Template["Level"])
	if got := s.taskSpawnLeveled(same).Combat.Int("MaxLife"); got != 46 {
		t.Fatalf("等级本来就同：血上限也应换上 46，实得 %d", got)
	}
	// 配置号不分大小写（本文件按配置号找的惯例）。
	upper := spawn
	upper.ConfigID = strings.ToUpper(taskResetGuardID)
	if got := s.taskSpawnLeveled(upper).Combat.Int("MaxLife"); got != 46 {
		t.Fatalf("配置号大写也应命中: 实得 %d", got)
	}
	// 共享的战斗行没被改；传进来的那一行也没被改（换血上限写在抄的那一份上）。
	if combat[fightID].Int("MaxLife") != raw {
		t.Fatalf("共享的战斗行被改了: %d → %d", raw, combat[fightID].Int("MaxLife"))
	}
	if spawn.Combat.Int("MaxLife") != raw {
		t.Fatalf("传入的战斗行被改了: %d → %d", raw, spawn.Combat.Int("MaxLife"))
	}
}

// 摆的目标比猎杀行 Count 少（要杀两只、只摆一只）：任务怪都是一次性对象，杀掉之后
// 由会话到点再刷一轮——步骤不至于永远凑不够；再刷的同样是一次性对象，记满才过步。
func TestTaskSpawnShortfallRespawns(t *testing.T) {
	t.Setenv("NINEYIN_TASK_SPAWN_TASKS", "9005")
	s, pl, _ := newTaskSpawnFixture(t, 59)
	scene := fmt.Sprintf("taskspawn_test_%d", atomic.AddInt64(&taskSpawnSceneSeq, 1))
	pl.npcMu.Lock()
	pl.npcScene = scene
	pl.npcMu.Unlock()
	templates, combat, err := npcfeed.LoadStore(npcfeed.ResolveRoot())
	if err != nil {
		t.Fatalf("装载模板: %v", err)
	}
	row := func(id string, x float32) npcfeed.TaskSpawn {
		spawn, err := npcfeed.SpawnFromTemplate(templates, combat, id, nil, nil, 0, x, 5, 100, 0)
		if err != nil {
			t.Fatalf("模板 %s: %v", id, err)
		}
		return npcfeed.TaskSpawn{StepID: 9005, StepType: npcfeed.TaskSubTypeHunter, Spawn: spawn}
	}
	s.sceneNPCCatalog(scene).taskSpawns = map[int][]npcfeed.TaskSpawn{
		9005: {row(taskSpawnThugID, 100), row("Npcborn003005", 101)}, // 目标打手一只＋护院一只（护驾）
	}
	taskObjectiveCatalog(t, taskdata.Task{ID: 9005, IsGuide: true, AutoSubmit: true, AcceptNpc: "WorldNpc00001", SubmitNpc: "WorldNpc00001",
		AcceptMenuKey: "CanAcceptMenu_9005", TitleKey: "title_9005",
		Steps: []taskdata.Step{{Subtype: taskdata.StepHunter, Index: 9005, Order: 1, MaxNum: 2, Key: taskSpawnThugID, TrackInfo: "hunterinfo_522"}}})
	if !s.acceptNPCTask(pl, 9005, "test") {
		t.Fatal("接取 9005 失败")
	}
	monsters := func() []npcfeed.Spawn {
		return s.dynamic.taskSpawnsOf(persistKey(pl.Conn1, pl.Conn2), scene)
	}
	thugOf := func(spawns []npcfeed.Spawn) npcfeed.Spawn {
		for _, spawn := range spawns {
			if spawn.ConfigID == taskSpawnThugID {
				return spawn
			}
		}
		return npcfeed.Spawn{}
	}
	assertOnce := func(what string, spawns []npcfeed.Spawn) {
		t.Helper()
		for _, spawn := range spawns {
			if !spawn.Once {
				t.Errorf("%s：%s 应是一次性对象", what, spawn.ConfigID)
			}
		}
	}
	first := monsters()
	if len(first) != 2 || thugOf(first).ObjectID == 0 {
		t.Fatalf("步骤怪应刷在摆点上（打手＋护院）: %+v", first)
	}
	assertOnce("首轮", first)
	// 杀掉打手：记一杀，还差一只——步骤不过。
	killTaskMonster(s, pl, s.fighterFor(scene, thugOf(first)))
	if track := pl.roleState.TaskTrackOf(9005); track == nil || len(track.Cur) != 1 || track.Cur[0] != 1 {
		t.Fatalf("杀一只应记一杀、停在原步: %+v", track)
	}
	// 怪都没了、间隔没到：不重刷。
	for _, spawn := range first {
		s.releaseDynamic(spawn.ObjectID, true)
	}
	s.taskSpawnTick()
	if left := monsters(); len(left) != 0 {
		t.Fatalf("没到重刷间隔不该重刷: %+v", left)
	}
	// 到点：再刷一轮（摆点上的步骤怪不要人停下）；杀第二只才记满过步、会话撤。
	pl.taskMu.Lock()
	pl.taskSpawns[9005].respawnAt = time.Now().Add(-time.Second)
	pl.taskMu.Unlock()
	s.taskSpawnTick()
	second := monsters()
	if len(second) != 2 || thugOf(second).ObjectID == thugOf(first).ObjectID {
		t.Fatalf("到点应再刷一轮（新对象）: %+v", second)
	}
	assertOnce("重刷", second)
	if track := pl.roleState.TaskTrackOf(9005); len(track.Cur) != 1 || track.Cur[0] != 1 {
		t.Fatalf("重刷不记进度: %+v", track)
	}
	killTaskMonster(s, pl, s.fighterFor(scene, thugOf(second)))
	if pl.taskAcceptedContains(9005) || len(pl.taskSpawns) != 0 {
		t.Fatalf("第二只杀完应记满完成任务、会话撤: accepted=%t spawns=%+v", pl.taskAcceptedContains(9005), pl.taskSpawns)
	}
}

// AI 玩家不走任务刷怪（不会走到点上停下、也不打任务怪）：杀怪步照旧占位推进，别把
// 任务卡在「刷得出」的步骤上。
func TestTaskSpawnBotsKeepStub(t *testing.T) {
	s, pl, _ := newTaskSpawnFixture(t, 60)
	pl.bot = &botState{}
	pl.roleState.Position = taskSpawnThugSpot // 接取时就站在触发器里
	taskSpawnAccept1341(t, s, pl)
	if len(pl.taskSpawns) != 0 || len(taskSpawnMonsters(s, pl)) != 0 {
		t.Fatalf("AI 玩家不该建刷怪会话: %+v", pl.taskSpawns)
	}
	step522 := taskSpawnStep(t, s, 1341, 522)
	if immediate, scheduled := s.npcTaskAutoStepKind(pl, catalogTask(s.npcTaskCatalogOf(), 1341), step522); !scheduled || immediate {
		t.Fatalf("AI 玩家的杀怪步应照旧占位推进: %t/%t", immediate, scheduled)
	}
	// 站着不动、每秒一眼：都不刷。
	taskSpawnStand(t, s, pl, taskSpawnThugSpot)
	s.taskSpawnTick()
	if len(taskSpawnMonsters(s, pl)) != 0 {
		t.Fatalf("AI 玩家不该刷任务怪: %+v", taskSpawnMonsters(s, pl))
	}
	s.npcTaskStubTick(pl, 1341)
	if track := pl.roleState.TaskTrackOf(1341); track.Step != 2 || len(track.Cur) != 1 {
		t.Fatalf("AI 玩家应照旧占位推进: %+v", track)
	}
}

// 客户端进了触发器之后既不走动也不上报：只靠每秒一眼。一眼一秒、时限一秒半——第二眼
// （停了一秒出头）不能把计时续回去，续上就永远到不了；第三眼放行。这里真等时间过
// （拨表的用例钉不住「续回去」：续上的那一版在拨表的用例里也是绿的）。
func TestTaskSpawnTickWithoutReports(t *testing.T) {
	s, pl, _ := newTaskSpawnFixture(t, 61)
	taskSpawnAccept1341(t, s, pl)
	pl.roleState.Position = taskSpawnThugSpot // 人已经在触发器里，但没有位移上报
	s.taskSpawnTick()
	for glance := 1; glance <= 2; glance++ {
		time.Sleep(1050 * time.Millisecond)
		s.taskSpawnTick()
		if monsters := taskSpawnMonsters(s, pl); glance == 1 && len(monsters) != 0 {
			t.Fatalf("停了一秒出头，还不够时限: %+v", monsters)
		}
	}
	if monsters := taskSpawnMonsters(s, pl); len(monsters) != 1 || monsters[0].ConfigID != taskSpawnThugID {
		t.Fatalf("停够时限、全靠每秒一眼，应放行: %+v", monsters)
	}
}

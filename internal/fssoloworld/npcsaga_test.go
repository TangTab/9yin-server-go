package fssoloworld

// npcsaga_test.go 到点刷怪的等待（taskspawn.go taskSpawnWaited）与 1341 演出脚本整场
//（lua/task/task1341.lua 的仓内源；真模板：打手 NpcBorn003011 × 村民
// funnpcborn003004，真场景 born_single_01）。
//
// 时序依据（官服「初始账号登陆-完整引导-女」1341 那一场）：177.3 秒玩家在触发器圆心
// 停住（客户端停步上报；179.8 秒那帧 0x21 是服务端对原地转身的回显，不是停住的时刻）→
// 191.2 秒横幅「有村民从村口大门逃出来了，快去保护」→ 194.1 秒打手出现、194.7 秒村民
// 建档往村口大门跑 → 195.3 秒发现玩家 → 196.3 秒发现村民 → 197.8 秒去追 → 198.6 秒村民
// 到村口大门改道 → 202.0 秒开打 → 210.7 秒打手死 → 211.4 秒村民移除。

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/script"
)

// sagaText 任务夹具的下行帧 → 可读串：夹具玩家 me，其余对象按 names 取名。
func sagaText(pl *Player, names map[uint32]string, frames [][]byte) []string {
	me := pl.wireIdent()
	label := func(obj, own uint32) string {
		if obj == me.objectID && own == me.ownerID {
			return "me"
		}
		if name, ok := names[obj]; ok {
			return name
		}
		return fmt.Sprintf("o:%x/%x", obj, own)
	}
	return normalizeDuelText(normalizeRelationText(framesText(label, frames)))
}

// taskSpawnAgo 把会话的「停下」计时刻度拨到 ago 之前（到点等待从它起算）。
func taskSpawnAgo(t *testing.T, pl *Player, ago time.Duration) {
	t.Helper()
	pl.taskMu.Lock()
	defer pl.taskMu.Unlock()
	for _, ss := range pl.taskSpawns {
		ss.restAt = time.Now().Add(-ago)
	}
}

// sagaMarks 帧里的 m777 标记（脚本用 nx_custom 打的窄串）。
func sagaMarks(lines []string) []string {
	var out []string
	for _, line := range lines {
		if strings.HasPrefix(line, "m777(s:") {
			out = append(out, strings.TrimSuffix(strings.TrimPrefix(line, "m777(s:"), ")"))
		}
	}
	return out
}

// takeFrames 取走已捕获的下行帧。
func takeFrames(frames *[][]byte) [][]byte {
	got := *frames
	*frames = nil
	return got
}

// 到点刷怪的等待：玩家停住 13.9 秒发 on_task_wait、16.8 秒出怪并发 on_task_spawn（官服
// 1341 那一场 13.9 / 16.8 秒）；NINEYIN_TASK_SPAWN_WAIT 改等待时长（横幅仍在出怪前
// 2.9 秒）；中途挪出触发器作废重计；刷过一轮的不再等。
func TestTaskSpawnWaitCueAndSpawn(t *testing.T) {
	luaFixture(t, map[string]string{"task/task1341.lua": `
function on_task_wait(player, taskid, step, count)
    nx_custom(player, 777, nx_string("wait:" .. taskid .. ":" .. step .. ":" .. count))
end
function on_task_spawn(player, taskid, step, ...)
    nx_custom(player, 777, nx_string("spawn:" .. taskid .. ":" .. step .. ":" .. select("#", ...)))
end
`})
	s, pl, frames := newTaskSpawnFixture(t, 91)
	t.Setenv("NINEYIN_TASK_SPAWN_WAIT", "") // 缺省：停住 16.8 秒出怪
	taskSpawnAccept1341(t, s, pl)
	s.absorbPlayerPosition(pl, taskSpawnThugSpot) // 进触发器：起计时
	tick := func() []string {
		s.taskSpawnTick()
		return sagaMarks(sagaText(pl, nil, takeFrames(frames)))
	}

	if got := tick(); len(got) != 0 || len(taskSpawnMonsters(s, pl)) != 0 {
		t.Fatalf("刚站下不该有钩子也不该出怪: %v %v", got, taskSpawnMonsters(s, pl))
	}
	taskSpawnAgo(t, pl, 13800*time.Millisecond)
	if got := tick(); len(got) != 0 || len(taskSpawnMonsters(s, pl)) != 0 {
		t.Fatalf("13.8 秒：还没到出横幅的时候: %v %v", got, taskSpawnMonsters(s, pl))
	}
	taskSpawnAgo(t, pl, 13900*time.Millisecond)
	if got := tick(); strings.Join(got, ",") != "wait:1341:522:1" || len(taskSpawnMonsters(s, pl)) != 0 {
		t.Fatalf("13.9 秒：on_task_wait(玩家, 任务, 步骤, 只数)，还没出怪: %v %v", got, taskSpawnMonsters(s, pl))
	}
	*frames = nil
	taskSpawnAgo(t, pl, 16700*time.Millisecond)
	if got := tick(); len(got) != 0 || len(taskSpawnMonsters(s, pl)) != 0 {
		t.Fatalf("16.7 秒：横幅只发一次，还没出怪: %v %v", got, taskSpawnMonsters(s, pl))
	}
	taskSpawnAgo(t, pl, 16800*time.Millisecond)
	if got := tick(); strings.Join(got, ",") != "spawn:1341:522:1" || len(taskSpawnMonsters(s, pl)) != 1 {
		t.Fatalf("16.8 秒：出怪并发 on_task_spawn(玩家, 任务, 步骤, 刷出来的对象…): %v %v", got, taskSpawnMonsters(s, pl))
	}

	// 中途挪出触发器：这一轮的等待作废，回来重新计（横幅重发一次）。
	s, pl, frames = newTaskSpawnFixture(t, 92)
	t.Setenv("NINEYIN_TASK_SPAWN_WAIT", "")
	taskSpawnAccept1341(t, s, pl)
	s.absorbPlayerPosition(pl, taskSpawnThugSpot)
	taskSpawnAgo(t, pl, 15*time.Second)
	if got := tick(); strings.Join(got, ",") != "wait:1341:522:1" {
		t.Fatalf("15 秒应已出横幅: %v", got)
	}
	s.absorbPlayerPosition(pl, taskSpawnThugSpotOutside)
	s.absorbPlayerPosition(pl, taskSpawnThugSpot)
	if got := tick(); len(got) != 0 || len(taskSpawnMonsters(s, pl)) != 0 {
		t.Fatalf("离开再回来不该沿用旧的计时: %v %v", got, taskSpawnMonsters(s, pl))
	}
	taskSpawnAgo(t, pl, 2*time.Second)
	if got := tick(); len(got) != 0 || len(taskSpawnMonsters(s, pl)) != 0 {
		t.Fatalf("回来重新计：2 秒什么都不发: %v %v", got, taskSpawnMonsters(s, pl))
	}
	taskSpawnAgo(t, pl, 13900*time.Millisecond)
	if got := tick(); strings.Join(got, ",") != "wait:1341:522:1" {
		t.Fatalf("作废过的那一轮：横幅重新发一次: %v", got)
	}

	// 这一只没记进度就没了（漏杀、被别的路径清掉）：隔一轮再刷，不再等、也不再发横幅。
	taskSpawnAgo(t, pl, 16800*time.Millisecond)
	if got := tick(); strings.Join(got, ",") != "spawn:1341:522:1" {
		t.Fatalf("16.8 秒应出怪: %v", got)
	}
	for _, spawn := range taskSpawnMonsters(s, pl) {
		s.releaseDynamic(spawn.ObjectID, true)
	}
	pl.taskMu.Lock()
	pl.taskSpawns[1341].respawnAt = time.Now().Add(-time.Second)
	pl.taskMu.Unlock()
	*frames = nil
	taskSpawnAgo(t, pl, 2*time.Second) // 站定计时从头开始
	if got := tick(); strings.Join(got, ",") != "spawn:1341:522:1" || len(taskSpawnMonsters(s, pl)) != 1 {
		t.Fatalf("重刷的一轮不再等: %v %v", got, taskSpawnMonsters(s, pl))
	}

	// NINEYIN_TASK_SPAWN_WAIT 改等待时长：5 秒出怪，横幅仍在出怪前 2.9 秒。
	s, pl, frames = newTaskSpawnFixture(t, 93)
	t.Setenv("NINEYIN_TASK_SPAWN_WAIT", "5")
	taskSpawnAccept1341(t, s, pl)
	s.absorbPlayerPosition(pl, taskSpawnThugSpot)
	taskSpawnAgo(t, pl, 2100*time.Millisecond)
	if got := tick(); strings.Join(got, ",") != "wait:1341:522:1" || len(taskSpawnMonsters(s, pl)) != 0 {
		t.Fatalf("等待 5 秒：2.1 秒出横幅、还没出怪: %v %v", got, taskSpawnMonsters(s, pl))
	}
	taskSpawnAgo(t, pl, 4900*time.Millisecond)
	if got := tick(); len(got) != 0 || len(taskSpawnMonsters(s, pl)) != 0 {
		t.Fatalf("等待 5 秒：4.9 秒还没出怪: %v %v", got, taskSpawnMonsters(s, pl))
	}
	taskSpawnAgo(t, pl, 5*time.Second)
	if got := tick(); strings.Join(got, ",") != "spawn:1341:522:1" || len(taskSpawnMonsters(s, pl)) != 1 {
		t.Fatalf("等待 5 秒：5 秒出怪: %v %v", got, taskSpawnMonsters(s, pl))
	}

	// 等待被改得不足 2.9 秒（每秒一眼那一道要 1.5 秒才认出站定）：横幅跟出怪同一刻发，不漏。
	s, pl, frames = newTaskSpawnFixture(t, 96)
	t.Setenv("NINEYIN_TASK_SPAWN_WAIT", "1")
	taskSpawnAccept1341(t, s, pl)
	s.absorbPlayerPosition(pl, taskSpawnThugSpot)
	if got := tick(); len(got) != 0 {
		t.Fatalf("等待 1 秒：刚站下不该有钩子: %v", got)
	}
	taskSpawnAgo(t, pl, 1500*time.Millisecond)
	if got := tick(); strings.Join(got, ",") != "wait:1341:522:1,spawn:1341:522:1" || len(taskSpawnMonsters(s, pl)) != 1 {
		t.Fatalf("等待 1 秒：认出站定时横幅跟出怪同一刻发: %v %v", got, taskSpawnMonsters(s, pl))
	}
}

// 1341 演出脚本整场（仓内源 task1341.lua）：停住 13.9 秒只出横幅 → 16.8 秒打手出现（脚本
// 当场挂一条延时指令占着：缺省 2.2 秒后去打玩家）→ 下一眼打手「发现玩家」（! 特效、玩家
// 进战斗态）但不出手 → 17.4 秒村民才建档、从村里往村口大门跑，打手改指去打它（改指不
// 停手）→ 打手出现后 2.2 秒到点指名村民 → 1.57 秒的反应后去追 → 村民出村 3.7 秒跑进村口
// 大门改道往湖滩 → 开打 → 玩家打死打手 0.6 秒后村民撤掉。
// 村民比打手晚 0.6 秒出（官服 194.1 → 194.7）；横幅之后、打手出现之前村民不在场上。
func TestNpcDuelTask1341Script(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("testdata", "lua", "task", "task1341.lua"))
	if err != nil {
		t.Fatalf("读 1341 演出脚本: %v", err)
	}
	luaFixture(t, map[string]string{"task/task1341.lua": string(source)})
	s, pl, frames := newTaskSpawnFixture(t, 94)
	t.Setenv("NINEYIN_TASK_SPAWN_WAIT", "")
	// 任务刷怪的站定计时看真时钟（用例里拨 restAt）；战斗事件（延时指令、心跳、追击、
	// 村民的路上）看 combatNow：换成可拨的钟。
	clock := time.Now()
	prevNow := combatNow
	combatNow = func() time.Time { return clock }
	t.Cleanup(func() { combatNow = prevNow })
	assertNoSwallowed(t, s)
	taskSpawnAccept1341(t, s, pl)
	s.absorbPlayerPosition(pl, taskSpawnThugSpot)

	names := map[uint32]string{}
	pump := func(total time.Duration) []string {
		var out []string
		for ; total > 0; total -= 100 * time.Millisecond {
			clock = clock.Add(100 * time.Millisecond)
			s.CombatPump()
			out = append(out, sagaText(pl, names, takeFrames(frames))...)
		}
		return out
	}
	owned := func() []npcfeed.Spawn {
		return s.dynamic.ownedSpawns(persistKey(pl.Conn1, pl.Conn2), taskSpawnScene)
	}
	dynamicOf := func(configID string) (npcfeed.Spawn, bool) {
		for _, spawn := range owned() {
			if spawn.ConfigID == configID {
				return spawn, true
			}
		}
		return npcfeed.Spawn{}, false
	}

	takeFrames(frames) // 接任务那一簇不核

	// 13.8 秒：还没到出横幅的时候。
	taskSpawnAgo(t, pl, 13800*time.Millisecond)
	s.taskSpawnTick()
	if raw := takeFrames(frames); len(raw) != 0 || len(taskSpawnMonsters(s, pl)) != 0 {
		t.Fatalf("13.8 秒不该出横幅也不该出怪:\n%s", strings.Join(sagaText(pl, names, raw), " | "))
	}
	if _, ok := dynamicOf("funnpcborn003004"); ok {
		t.Fatal("13.8 秒村民不该在场上")
	}
	// 13.9 秒（官服 191.2 秒）：只有横幅。
	taskSpawnAgo(t, pl, 13900*time.Millisecond)
	s.taskSpawnTick()
	assertDuel(t, sagaText(pl, names, takeFrames(frames)), "m1(i:2,s:Borninfo_1341_12)")
	if _, ok := dynamicOf("funnpcborn003004"); ok {
		t.Fatal("出横幅这一刻村民还没出来")
	}
	// 16.7 秒：还没出怪。
	taskSpawnAgo(t, pl, 16700*time.Millisecond)
	s.taskSpawnTick()
	if raw := takeFrames(frames); len(raw) != 0 || len(taskSpawnMonsters(s, pl)) != 0 {
		t.Fatalf("16.7 秒不该出怪:\n%s", strings.Join(sagaText(pl, names, raw), " | "))
	}
	// 16.8 秒（官服 194.1 秒）：只有打手出现。脚本当场挂一条延时指令占着（缺省 2.2 秒后去
	// 打玩家）——延时在身，它发现玩家只做演出、不出手。警戒范围按模板 SpringRange 40。
	taskSpawnAgo(t, pl, 16800*time.Millisecond)
	s.taskSpawnTick()
	raw := takeFrames(frames)
	thugs := taskSpawnMonsters(s, pl)
	if len(thugs) != 1 || thugs[0].ConfigID != taskSpawnThugID {
		t.Fatalf("16.8 秒应刷出打手一只: %+v\n%s", thugs, strings.Join(sagaText(pl, names, raw), " | "))
	}
	thugSpawn := thugs[0]
	thug := s.fighterFor(taskSpawnScene, thugSpawn)
	names[thugSpawn.ObjectID] = "thug"
	bornAt := clock
	if _, born := dynamicOf("funnpcborn003004"); born {
		t.Fatal("打手出现这一刻村民还没出来（官服晚 0.6 秒建档）")
	}
	if got := s.npcAggroRadius(thugSpawn); got != 40 {
		t.Errorf("合成打手的警戒范围应取模板 SpringRange: %v", got)
	}
	assertDuel(t, sagaText(pl, names, raw), "op28")
	if !s.npcDuelHeld(thug) {
		t.Fatal("on_task_spawn 里脚本挂的 2.2 秒延时指令没排上")
	}

	// 下一眼索敌（官服 195.3 秒）：发现玩家的演出照做，但不把玩家当对手。
	s.npcAggroTick()
	found := sagaText(pl, names, takeFrames(frames))
	if i := slices.Index(found, "thug:LogicState=1"); i < 0 {
		t.Fatalf("打手出现后下一眼应发现玩家:\n%s", strings.Join(found, " | "))
	} else {
		assertDuel(t, found[i:],
			"thug:LogicState=1",
			fmt.Sprintf("me:rec114+row0{c0=obj(%d/%d),c1=T}", thugSpawn.ObjectID, thugSpawn.OwnerID),
			"me:LogicState=1", "m24(thug,i:37,s:npc_foundplayer)", "me:LastObject=thug", "me:AutoSelectObject=thug")
	}
	// 之后半秒打手不动（延时在身），村民还没出来。
	if got := pump(500 * time.Millisecond); len(got) != 0 {
		t.Fatalf("村民出来之前不该有帧（打手延时在身不动）:\n%s", strings.Join(got, " | "))
	}
	if _, born := dynamicOf("funnpcborn003004"); born {
		t.Fatal("村民应在打手出现 0.6 秒后才出来")
	}
	// 17.4 秒（官服 194.7 秒）：村民建档、往村口大门跑。打手这会儿只在「发现」的演出里
	// （没有对手），改指它去打村民不停手——没有 LogicState=0。（这一步手工推：帧要先知道
	// 村民是谁再转成可读串。）
	clock = clock.Add(100 * time.Millisecond)
	s.CombatPump()
	pending := takeFrames(frames)
	villager, ok := dynamicOf("funnpcborn003004")
	if !ok {
		t.Fatalf("打手出现 0.6 秒后村民应建档:\n%s", strings.Join(sagaText(pl, names, pending), " | "))
	}
	names[villager.ObjectID] = "villager"
	got := sagaText(pl, names, pending)
	assertDuel(t, got, "op28", "villager:State=run",
		"alldest(villager,150.500,6.800,-99.500,o=1.918,spd=3.5,m2=0.0,m3=0.0,f=0x1)")
	if lead := clock.Sub(bornAt); lead != 600*time.Millisecond {
		t.Errorf("村民应在打手出现 0.6 秒后出来（官服 194.1 → 194.7），实际 %s", lead)
	}
	// 到点之前打手不动；村民在路上（一条移动记录，客户端自己走）没有帧。
	if got = pump(1500 * time.Millisecond); len(got) != 0 {
		t.Fatalf("到点之前不该有帧（打手不动、村民在路上不发帧）:\n%s", strings.Join(got, " | "))
	}
	// 打手出现后 2.2 秒到点（官服 196.3 秒）：村民进战斗态、打手指名它（打手已在战斗态：
	// 不重发自己的战斗态）；村民照跑，这一刻不改道。
	got = pump(100 * time.Millisecond)
	if slices.Contains(got, "thug:LogicState=") || slices.Contains(got, "alldest(villager,") {
		t.Fatalf("到点这一步只有村民的战斗态与发现特效:\n%s", strings.Join(got, " | "))
	}
	assertDuel(t, got, "villager:LogicState=1", "m24(thug,i:37,s:npc_foundplayer)")
	if target := s.npcDuelTarget(thug); target == nil || target.spawn.ConfigID != "funnpcborn003004" {
		t.Fatalf("打手的对手应是村民: %v", target)
	}
	if lead := clock.Sub(bornAt); lead != 2200*time.Millisecond {
		t.Errorf("打手应在出现后 2.2 秒被指去打村民（官服 194.1 → 196.3），实际 %s", lead)
	}
	// 打手的反应 1.57 秒（官服 196.3 → 197.8 秒）：这之前没有帧。
	if got = pump(1500 * time.Millisecond); len(got) != 0 {
		t.Fatalf("打手动身之前不该有帧（村民在路上不发帧）:\n%s", strings.Join(got, " | "))
	}
	// 反应到了：打手指名对手（LastObject）、动身去追（官服 197.8 秒）。
	got = pump(100 * time.Millisecond)
	joined := strings.Join(got, " | ")
	for _, want := range []string{"allprop(thug:LastObject=villager)", "thug:State=run", "alldest(thug,"} {
		if !strings.Contains(joined, want) {
			t.Errorf("打手动身缺 %q:\n%s", want, joined)
		}
	}
	if lead := clock.Sub(bornAt); lead != 3800*time.Millisecond {
		t.Errorf("打手应在被指 1.57 秒后动身（实际到点的那一拍）: %s", lead)
	}
	// 村民出村 3.7 秒（打手出现后 4.3 秒；官服 198.6 秒）跑进村口大门改道：之前没有停步帧，
	// 这一步村民只有一条新的移动记录（朝向从村民当下位置算，离大门差半米，2.57–2.60；官服
	// 在大门口转身是 2.64）。打手已经在追，它自己的帧不算。
	got = pump(500 * time.Millisecond)
	var turns []string
	for _, line := range got {
		if strings.HasPrefix(line, "alldest(villager,") || strings.HasPrefix(line, "villager:") {
			turns = append(turns, line)
		}
	}
	if len(turns) != 1 || !strings.HasPrefix(turns[0], "alldest(villager,154.700,6.800,-107.100,o=2.5") ||
		!strings.HasSuffix(turns[0], ",spd=3.5,m2=0.0,m3=0.0,f=0x1)") {
		t.Fatalf("村民应在出村 3.7 秒改道，只有一条新的移动记录:\n%s", strings.Join(got, " | "))
	}
	if lead := clock.Sub(bornAt); lead != 4300*time.Millisecond {
		t.Errorf("村民应在出村 3.7 秒改道（官服 3.78–3.88 秒），实际 %s", lead)
	}

	// 追到湖滩开打（官服 197.8 → 202.0 秒）：打的是村民，不是玩家。
	var fight []string
	for i := 0; i < 150 && !slices.Contains(fight, "m205(thug,s:default_normal_skill,villager)"); i++ {
		fight = append(fight, pump(100*time.Millisecond)...)
	}
	joined = strings.Join(fight, " | ")
	for _, want := range []string{"thug:CurSkillTarget=villager",
		"m20(thug,s:atkhit1,villager,i:0,f:0.000)", "allprop(villager:AIEffect=,LastObject=thug)",
		"m205(thug,s:default_normal_skill,villager)", "allprop(villager:HPRatio="} {
		if !strings.Contains(joined, want) {
			t.Errorf("追打村民缺 %q", want)
		}
	}
	if strings.Contains(joined, "thug:CurSkillTarget=me") || strings.Contains(joined, "m24(me,i:17,") {
		t.Errorf("打手不该打玩家:\n%s", joined)
	}

	// 玩家打死打手（走真击杀簇）：0.6 秒后村民撤掉（官服 210.7 → 211.4 秒）。
	// on_complete_step 在击杀簇里同步发出，脚本当场排 0.6 秒的心跳。
	killTaskMonster(s, pl, thug)
	killedAt := clock
	var clear []string
	for len(clear) < 80 && villagerAlive(s, pl, villager) {
		clear = append(clear, pump(100*time.Millisecond)...)
	}
	if villagerAlive(s, pl, villager) {
		t.Fatalf("打手死后 0.6 秒村民应撤掉（on_complete_step → task1341_clear）:\n%s", strings.Join(clear, " | "))
	}
	if lead := clock.Sub(killedAt); lead != 600*time.Millisecond {
		t.Errorf("村民应在打手死后 0.6 秒撤（官服 0.63 秒），实际 %s", lead)
	}
	if !slices.Contains(clear, "op0E") {
		t.Errorf("撤村民应发 0x0E:\n%s", strings.Join(clear, " | "))
	}
	pl.npcMu.Lock()
	seen := pl.npcVisible[villager.ObjectID]
	pl.npcMu.Unlock()
	if seen {
		t.Error("村民撤掉后视口簿记里不该还有它")
	}
}

// nx_add_countbeat 归属的是 NPC：NPC 注销之后心跳就停，不留一条永远跳的定时器。
func TestNpcDuelCountBeatStopsWhenOwnerGone(t *testing.T) {
	luaFixture(t, map[string]string{"task/task1341.lua": `
CNT = 0
function beat(owner) return nx_add_countbeat(owner, "on_tick", 200, 0) end
function on_tick(owner) CNT = CNT + 1 end
function count() return CNT end
`})
	s, pl, frames := newTaskSpawnFixture(t, 95)
	clock := time.Now()
	prevNow := combatNow
	combatNow = func() time.Time { return clock }
	t.Cleanup(func() { combatNow = prevNow })
	taskSpawnAccept1341(t, s, pl)
	s.absorbPlayerPosition(pl, taskSpawnThugSpot)
	taskSpawnAgo(t, pl, 2*time.Second) // 站满空闲时限
	s.taskSpawnTick()                  // 不等：刷出打手（动态对象）
	monsters := taskSpawnMonsters(s, pl)
	if len(monsters) != 1 {
		t.Fatalf("应刷出打手一只: %+v", monsters)
	}
	thug := s.fighterFor(taskSpawnScene, monsters[0])
	takeFrames(frames)
	call := func(name string, args ...script.Value) string {
		t.Helper()
		out, ok, err := s.combatLua().vm.Call("task/task1341.lua", name, args...)
		if err != nil || !ok || len(out) == 0 {
			t.Fatalf("lua %s: ok=%t err=%v", name, ok, err)
		}
		if out[0].Kind == script.KindBool {
			return fmt.Sprint(out[0].Flag)
		}
		return fmt.Sprint(int(out[0].Number()))
	}
	pump := func(total time.Duration) {
		for ; total > 0; total -= 100 * time.Millisecond {
			clock = clock.Add(100 * time.Millisecond)
			s.CombatPump()
			takeFrames(frames)
		}
	}
	if got := call("beat", script.Ref(npcHandle(thug))); got != "true" {
		t.Fatalf("nx_add_countbeat 应回 true，实际 %s", got)
	}
	pump(650 * time.Millisecond)
	if got := call("count"); got != "3" {
		t.Fatalf("0.2 秒一次，0.65 秒应跳 3 次: %s", got)
	}
	// 打手注销：心跳到点不再调脚本。
	if !s.releaseDynamic(monsters[0].ObjectID, true) {
		t.Fatal("打手应注销")
	}
	pump(time.Second)
	if got := call("count"); got != "3" {
		t.Fatalf("归属它的 NPC 没了，心跳不该再跳: %s", got)
	}
}

// villagerAlive 村民还在场上（登记表里还有、没死）。
func villagerAlive(s *Server, pl *Player, villager npcfeed.Spawn) bool {
	spawn, ok := s.dynamic.spawnOf(taskSpawnScene, villager.ObjectID)
	if !ok {
		return false
	}
	f := s.fighterFor(taskSpawnScene, spawn)
	return f != nil && !f.isDead()
}

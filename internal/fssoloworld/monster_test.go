package fssoloworld

// monster_test.go 怪物生命周期（monster.go）：死亡窗口内不再物化、重生排期
// 与 gm ratio respawn、主动索敌、ChaseRange 脱战、范围技不滥建战斗体、
// 视口名额功能 NPC 优先、影像重发跳过死亡态。
//
// 夹具复用 combatFixture（可拨时钟 + 下行帧捕获）：那只合成怪在玩家面前
// 1 米处，monsterize 把它标成怪物族并补上摆放字段。

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/script"
)

// monsterize 夹具怪标成怪物族并补摆放字段（目录与战斗体两处的摆放同步）。
func monsterize(f *combatFixture, mutate func(spawn *npcfeed.Spawn)) {
	catalog := f.s.sceneNPCCatalog(f.scene)
	catalog.combatMu.Lock()
	spawn := catalog.spawns[0]
	if spawn.Template == nil {
		spawn.Template = map[string]string{}
	}
	mutate(&spawn)
	spawn.Monster = true
	catalog.spawns[0] = spawn
	catalog.combatMu.Unlock()
	f.monster.mu.Lock()
	f.monster.spawn = spawn
	f.monster.mu.Unlock()
}

// kill 两击打死夹具怪（MaxLife=4、每击 2），走真实命中 / 击杀簇。
func (f *combatFixture) kill(t *testing.T) string {
	t.Helper()
	f.take()
	f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f.target(), 101.8, 5, 200))
	f.take()
	f.pumpAs(467*time.Millisecond, f.monster)
	joined := strings.Join(f.pumpAs(533*time.Millisecond, f.monster), " | ")
	if !f.monster.isDead() {
		t.Fatalf("两击后应死亡:\n%s", joined)
	}
	return joined
}

func TestMonsterDeadWindowNotRematerialized(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "4"})
	t.Setenv("NINEYIN_NPC_RADIUS", "150")
	monsterize(f, func(spawn *npcfeed.Spawn) { spawn.Refresh = 30 * time.Second })
	catalog := f.s.sceneNPCCatalog(f.scene)
	id := f.monster.spawn.ObjectID
	pos := [4]float64{100, 5, 200, 0}

	// 活着：进场物化 / 视口对账都会发它。
	if frames, _ := f.s.sceneNPCViewFrames(f.scene, pos); len(frames) == 0 {
		t.Fatal("活怪进场应有物化帧")
	}
	f.pl.npcMu.Lock()
	f.pl.npcVisible = map[uint32]bool{} // 已进场（空视口）的玩家
	f.pl.npcMu.Unlock()
	f.s.npcReconcile(f.pl, pos)
	if !f.visible(id) {
		t.Fatal("活怪应进视口簿记")
	}

	// 打死：死亡态登记；进场物化与视口对账都不再发它。
	joined := f.kill(t)
	if !strings.Contains(joined, "m24(npc,i:29,") || !catalog.isDead(id) {
		t.Fatalf("击杀簇 / 死亡态登记异常: dead=%t\n%s", catalog.isDead(id), joined)
	}
	if frames, visible := f.s.sceneNPCViewFrames(f.scene, pos); len(frames) != 0 || visible[id] {
		t.Errorf("死亡窗口内进场不应物化该怪: %d 帧 visible=%t", len(frames), visible[id])
	}
	// 尸体停留期内对账不提前摘：玩家走动触发的视口对账不发 0x0E、簿记保持
	// （移除帧由 npcCorpseRemove 到点发）。
	f.s.npcReconcile(f.pl, [4]float64{101, 5, 201, 0})
	for _, frame := range f.take() {
		if len(frame) > 0 && frame[0] == 0x0E {
			t.Fatal("尸体停留期内视口对账不应提前移除尸体")
		}
	}
	if !f.visible(id) {
		t.Fatal("尸体停留期内应保持可见")
	}
	f.pl.npcMu.Lock()
	f.pl.npcVisible = map[uint32]bool{} // 视作新进场的玩家
	f.pl.npcMu.Unlock()
	f.s.npcReconcile(f.pl, pos)
	if f.visible(id) {
		t.Error("死亡窗口内视口对账不应重加该怪（此前出圈再入圈会冒出一只活怪）")
	}

	// 尸体停留后移除：原先看得见它的玩家收 0x0E、簿记清掉。
	f.pl.npcMu.Lock()
	f.pl.npcVisible[id] = true
	f.pl.npcMu.Unlock()
	if joined := strings.Join(f.pumpAs(corpseKeep, f.monster), " | "); !strings.Contains(joined, "op0E") {
		t.Errorf("尸体停留后应发移除帧:\n%s", joined)
	}
	if f.visible(id) || !catalog.isDead(id) {
		t.Errorf("移除后簿记应清、死亡态应保持: visible=%t dead=%t", f.visible(id), catalog.isDead(id))
	}

	// 20 秒（旧缺省总时长）时还没到 30 秒的刷新点：不重生。
	if joined := strings.Join(f.pumpAs(15*time.Second, f.monster), " | "); joined != "" || !f.monster.isDead() {
		t.Errorf("30s 刷新的怪 20s 时不应重生: dead=%t\n%s", f.monster.isDead(), joined)
	}
	// 30 秒：原地满血重生、清死亡态，对圈内玩家重新物化。
	joined = strings.Join(f.pumpAs(10*time.Second, f.monster), " | ")
	if f.monster.isDead() || catalog.isDead(id) || !strings.Contains(joined, "op28") || !f.visible(id) {
		t.Errorf("30s 应重生并重新物化: dead=%t catalogDead=%t visible=%t\n%s",
			f.monster.isDead(), catalog.isDead(id), f.visible(id), joined)
	}
	if hp := dummyHP(f.monster); hp != 4 {
		t.Errorf("重生应回满血: hp=%d", hp)
	}
}

func (f *combatFixture) visible(objectID uint32) bool {
	f.pl.npcMu.Lock()
	defer f.pl.npcMu.Unlock()
	return f.pl.npcVisible[objectID]
}

func TestMonsterRespawnDelay(t *testing.T) {
	f := newCombatFixture(t, 1, nil)
	resetRatios(t)
	delay := func(mutate func(*npcfeed.Spawn)) time.Duration {
		monsterize(f, func(spawn *npcfeed.Spawn) {
			*spawn = npcfeed.Spawn{Template: map[string]string{}}
			mutate(spawn)
		})
		return npcRespawnDelayOf(f.monster)
	}
	// 没给（既有口径不变）：尸体 5s + 15s。非怪物族也一样。
	if d := delay(func(*npcfeed.Spawn) {}); d != 20*time.Second {
		t.Errorf("没给刷新时间 = %v，应为 20s", d)
	}
	// 尸体停留取模板 DestroyTime1；刷新间隔从死亡起算。
	if d := delay(func(s *npcfeed.Spawn) { s.Template["DestroyTime1"] = "10" }); d != 25*time.Second {
		t.Errorf("DestroyTime1=10 没给刷新 = %v，应为 10s+15s", d)
	}
	if d := delay(func(s *npcfeed.Spawn) { s.Refresh, s.Template["DestroyTime1"] = 30*time.Second, "10" }); d != 30*time.Second {
		t.Errorf("RefreshTime=30s = %v，应为 30s", d)
	}
	// 重生不早于尸体移除。
	if d := delay(func(s *npcfeed.Spawn) { s.Refresh, s.Template["DestroyTime1"] = 5*time.Second, "10" }); d != 11*time.Second {
		t.Errorf("刷新 5s 短于尸体 10s 时 = %v，应为 11s", d)
	}
	// gm ratio respawn：摆放值与缺省 15s 同乘，尸体停留不变。
	respawnRatio.Store(100) // ×0.1
	if d := delay(func(s *npcfeed.Spawn) { s.Refresh = 30 * time.Second }); d != 6*time.Second {
		t.Errorf("×0.1 下 30s = %v，应为 3s 但不早于尸体移除（5s+1s）", d)
	}
	if d := delay(func(s *npcfeed.Spawn) { s.Template["DestroyTime1"] = "2"; s.Refresh = 30 * time.Second }); d != 3*time.Second {
		t.Errorf("×0.1 下 30s（尸体 2s）= %v，应为 3s", d)
	}
	if d := delay(func(*npcfeed.Spawn) {}); d != 6500*time.Millisecond {
		t.Errorf("×0.1 下缺省 = %v，应为 5s+1.5s", d)
	}
	respawnRatio.Store(2000) // ×2
	if d := delay(func(s *npcfeed.Spawn) { s.Refresh = 30 * time.Second }); d != time.Minute {
		t.Errorf("×2 下 30s = %v，应为 60s", d)
	}
}

func TestMonsterAggroWithinWakeupRange(t *testing.T) {
	key := func(f *combatFixture) uint64 { return persistKey(f.pl.Conn1, f.pl.Conn2) }
	fighting := func(f *combatFixture) bool {
		f.monster.mu.Lock()
		defer f.monster.mu.Unlock()
		return f.monster.logic == logicFighting && f.monster.target == key(f)
	}

	// NINEYIN_NPC_AI=off（夹具缺省）：仇恨属于 NPC AI，开关关着时不索敌。
	f := newCombatFixture(t, 1, nil)
	monsterize(f, func(spawn *npcfeed.Spawn) { spawn.Aggressive, spawn.Wake = true, 5 })
	f.s.npcAggroTick()
	if fighting(f) {
		t.Fatal("NINEYIN_NPC_AI=off 时不应索敌")
	}

	// 主动怪：玩家进警戒范围即开打。
	f = newCombatFixture(t, 1, nil)
	t.Setenv("NINEYIN_NPC_AI", "on")
	monsterize(f, func(spawn *npcfeed.Spawn) { spawn.Aggressive, spawn.Wake = true, 5 })
	f.s.npcAggroTick()
	if !fighting(f) {
		t.Fatal("主动怪在警戒范围内应索敌")
	}

	// 被动怪：站在警戒范围内也不动。
	f = newCombatFixture(t, 1, nil)
	monsterize(f, func(spawn *npcfeed.Spawn) { spawn.Aggressive, spawn.Wake = false, 5 })
	f.s.npcAggroTick()
	if fighting(f) {
		t.Fatal("被动怪不应主动索敌")
	}

	// 主动怪但玩家在警戒范围外。
	f = newCombatFixture(t, 3, nil)
	monsterize(f, func(spawn *npcfeed.Spawn) { spawn.Aggressive, spawn.Wake = true, 2 })
	f.s.npcAggroTick()
	if fighting(f) {
		t.Fatal("范围外不应索敌")
	}

	// 不还手（CantAttack）的主动怪不索敌；非怪物族摆放带了范围也不算。
	f = newCombatFixture(t, 1, nil)
	monsterize(f, func(spawn *npcfeed.Spawn) {
		spawn.Aggressive, spawn.Wake, spawn.Template["CantAttack"] = true, 5, "1"
	})
	f.s.npcAggroTick()
	if fighting(f) {
		t.Fatal("不还手的怪不应索敌")
	}
	f = newCombatFixture(t, 1, nil)
	catalog := f.s.sceneNPCCatalog(f.scene)
	catalog.combatMu.Lock()
	catalog.spawns[0].Monster, catalog.spawns[0].Aggressive, catalog.spawns[0].Wake = false, true, 5
	catalog.combatMu.Unlock()
	f.s.npcAggroTick()
	if fighting(f) {
		t.Fatal("非怪物族摆放的范围不应当警戒范围")
	}

	// 任务影像中的玩家不被索敌。
	f = newCombatFixture(t, 1, nil)
	t.Setenv("NINEYIN_NPC_AI", "on")
	monsterize(f, func(spawn *npcfeed.Spawn) { spawn.Aggressive, spawn.Wake = true, 5 })
	f.pl.taskMu.Lock()
	f.pl.taskMovie = &taskMovieState{movie: 473}
	f.pl.taskMu.Unlock()
	f.s.npcAggroTick()
	if fighting(f) {
		t.Fatal("影像中的玩家不应被索敌")
	}
	f.pl.taskMu.Lock()
	f.pl.taskMovie = nil
	f.pl.taskMu.Unlock()
	f.s.npcAggroTick()
	if !fighting(f) {
		t.Fatal("影像结束后应恢复索敌")
	}
}

func TestMonsterChaseRangeLeash(t *testing.T) {
	// npcLeashed 纯函数：出生点 (101, 5, 200)，追击范围 30。
	f := newCombatFixture(t, 1, nil)
	monsterize(f, func(spawn *npcfeed.Spawn) { spawn.Chase = 30 })
	leashed := func(pos, target float64) bool {
		f.monster.mu.Lock()
		defer f.monster.mu.Unlock()
		f.monster.pos[0] = pos
		return npcLeashed(f.monster, [4]float64{target, 5, 200, 0})
	}
	for _, c := range []struct {
		pos, target float64
		want        bool
		why         string
	}{{132, 141, true, "追出 30 且目标更远"}, {131, 141, false, "仍在追击范围内"},
		{132, 120, false, "目标往回跑：怪会折返截住"}, {180, 190, true, "远超范围"}} {
		if got := leashed(c.pos, c.target); got != c.want {
			t.Errorf("怪 %v 目标 %v（%s）= %t，应为 %t", c.pos, c.target, c.why, got, c.want)
		}
	}
	f.monster.mu.Lock()
	f.monster.spawn.Chase = 0
	got := npcLeashed(f.monster, [4]float64{1000, 5, 200, 0})
	f.monster.mu.Unlock()
	if got {
		t.Error("没给追击范围的不按 ChaseRange 脱战")
	}

	// npcThink：追出范围即脱战归位。
	t.Setenv("NINEYIN_NPC_AI", "on")
	f = newCombatFixture(t, 1, nil)
	monsterize(f, func(spawn *npcfeed.Spawn) { spawn.Chase, spawn.Aggressive, spawn.Wake = 30, true, 5 })
	f.s.npcAggroTick()
	f.take()
	f.monster.mu.Lock()
	f.monster.pos[0] = 101 + 31
	f.monster.mu.Unlock()
	f.pl.roleState.Position = [4]float64{101 + 40, 5, 200, 0}
	f.s.npcThink(f.monster)
	if f.monster.logicState() != logicNormal {
		t.Fatalf("追出 ChaseRange 应脱战: logic=%d", f.monster.logicState())
	}
}

func TestSkillTargetsNoEagerFighters(t *testing.T) {
	f := newCombatFixture(t, 1, nil) // 夹具怪在 1 米处（范围技射程内）
	catalog := f.s.sceneNPCCatalog(f.scene)
	def, cast, _ := f.castAs(t, areaSkill)
	// 目录里再放 60 只可打的怪，全在射程外（50 米起）。
	catalog.combatMu.Lock()
	for i := 0; i < 60; i++ {
		catalog.spawns = append(catalog.spawns, npcfeed.Spawn{ObjectID: 0x0E000200 + uint32(i), OwnerID: 0x1000,
			X: float32(150 + i), Y: 5, Z: 200, ConfigID: fmt.Sprintf("far_%d", i), Script: "AttackNpc",
			Template: map[string]string{}, Combat: &npcfeed.CombatRow{ID: "test", Attrs: map[string]string{"MaxLife": "100"}}})
	}
	catalog.combatMu.Unlock()
	targets := f.s.skillTargets(f.pl, def, cast)
	if len(targets) != 1 || targets[0] != f.monster {
		t.Fatalf("范围技目标 = %d 个（应只有射程内那只）", len(targets))
	}
	catalog.combatMu.Lock()
	fighters := len(catalog.combat)
	catalog.combatMu.Unlock()
	if fighters != 1 {
		t.Errorf("战斗体建了 %d 个：范围外的怪不应被 fighterFor 懒建出来", fighters)
	}
}

func TestViewportLimitFunctionalFirst(t *testing.T) {
	catalog := &npcCatalog{}
	for i := 0; i < 3; i++ { // 功能 NPC：10 / 20 / 30 米
		catalog.spawns = append(catalog.spawns, npcfeed.Spawn{ObjectID: uint32(100 + i), X: float32(10 * (i + 1)), Z: 0})
	}
	for i := 0; i < 5; i++ { // 怪：1~5 米，比功能 NPC 都近
		catalog.spawns = append(catalog.spawns, npcfeed.Spawn{ObjectID: uint32(200 + i), X: float32(i + 1), Z: 0, Monster: true})
	}
	catalog.setDead(201, true) // 2 米处那只怪在死亡窗口
	got := filterBySampledRadius(catalog, catalog.spawns, 0, 0, 100, 4, 0)
	var ids []uint32
	for _, spawn := range got {
		ids = append(ids, spawn.ObjectID)
	}
	if fmt.Sprint(ids) != "[100 101 102 200]" {
		t.Errorf("截断结果 = %v，应为功能 NPC 三只全保留 + 最近的一只怪（死亡窗口内的不发）", ids)
	}
	if got := filterBySampledRadius(catalog, catalog.spawns, 0, 0, 100, 0, 0); len(got) != 7 {
		t.Errorf("不截断时 = %d 条，应为 7（8 条去掉死亡窗口那只）", len(got))
	}
}

func TestTaskMovieRepushSkipsDead(t *testing.T) {
	f := newCombatFixture(t, 1, nil)
	catalog := f.s.sceneNPCCatalog(f.scene)
	id := f.monster.spawn.ObjectID
	catalog.setDead(id, true)
	f.pl.taskMu.Lock()
	f.pl.taskMovie = &taskMovieState{movie: 473}
	f.pl.taskMu.Unlock()
	f.pl.npcMu.Lock()
	f.pl.npcVisible = map[uint32]bool{id: true}
	f.pl.npcMu.Unlock()
	f.take()
	f.s.npcTaskMovieRepush(f.pl, 473)
	for _, frame := range f.take() {
		if len(frame) > 0 && frame[0] == 0x28 {
			t.Fatal("影像重发不应把死亡窗口内的怪当活的发出去")
		}
	}
	catalog.setDead(id, false)
	f.s.npcTaskMovieRepush(f.pl, 473)
	found := false
	for _, frame := range f.take() {
		if len(frame) > 0 && frame[0] == 0x28 {
			found = true
		}
	}
	if !found {
		t.Fatal("活着的怪影像重发应照发")
	}
}

// TestNpcDeadMarkOnFighterCatalog 死亡态登在战斗体所属的那份目录上：目录按
// 首次装载的键缓存，用别名键（born03 → born03_yanyuzhuang）装载后，按场景
// 名反查会另建一份目录——标记落在物化路径看不到的那份上。
func TestNpcDeadMarkOnFighterCatalog(t *testing.T) {
	s := newNpcTestServer(t)
	resetNpcCaches()
	t.Cleanup(resetNpcCaches)
	catalog := s.sceneNPCCatalog("born03")
	if len(catalog.spawns) == 0 {
		t.Skip("born03 真档缺席")
	}
	if catalog.dir == "born03" {
		t.Skip("born03 不是别名键，构造不出反查分叉")
	}
	spawn := catalog.spawns[len(catalog.spawns)-1]
	f := s.fighterFor("born03", spawn)
	npcCatalogMu.Lock()
	before := len(npcCatalogCache)
	npcCatalogMu.Unlock()

	s.markNpcDead(f, true)
	npcCatalogMu.Lock()
	after := len(npcCatalogCache)
	npcCatalogMu.Unlock()
	if !catalog.isDead(spawn.ObjectID) || after != before {
		t.Errorf("死亡态应登在战斗体所属的目录上且不另建目录: dead=%t 目录数 %d → %d",
			catalog.isDead(spawn.ObjectID), before, after)
	}
	s.markNpcDead(f, false)
	if catalog.isDead(spawn.ObjectID) {
		t.Error("清死亡态应落在同一份目录上")
	}
}

// TestMonsterKillClearsStateAndEmitsDeathAllProp 怪物在追击/起手中被击杀：
// 清 State="" / CurSkillID="" / CurSkillTarget=0 → m24 29 → m205 → 0x2D
// （HPRatio=0 / HitHPRatio=0 / Dead=1 / LastObject=0），2s 后推 LogicState=0。
func TestMonsterKillClearsStateAndEmitsDeathAllProp(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "2"})
	f.monster.mu.Lock()
	f.monster.moving = true
	f.monster.cast = &npcCast{seq: 1}
	f.monster.mu.Unlock()

	f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f.target(), 101, 5, 200))
	f.take()
	got := strings.Join(f.pump(467*time.Millisecond), " | ")
	for _, want := range []string{
		"npc:State=",
		"npc:CurSkillID=",
		"npc:CurSkillTarget=o:0/0",
		"m24(npc,i:29,me,s:test_monster,s:)",
		"allprop(npc:HPRatio=0,HitHPRatio=0,Dead=1,LastObject=o:0/0)",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("击杀帧缺 %q:\n%s", want, got)
		}
	}
	f.monster.mu.Lock()
	moving, casting := f.monster.moving, f.monster.cast != nil
	f.monster.mu.Unlock()
	if moving || casting {
		t.Fatalf("击杀后 moving/cast 应清空: moving=%t casting=%t", moving, casting)
	}
	calm := strings.Join(f.pump(npcCalmDelay), " | ")
	if !strings.Contains(calm, "npc:LogicState=0") {
		t.Fatalf("击杀 2s 后应推 NPC LogicState=0:\n%s", calm)
	}
}

// TestMonsterBuffDotKillEmitsDeathAllProp 脚本/buff 致死伤害同样走 0x2D 推
// Dead=1 / HPRatio=0 / HitHPRatio=0，避免客户端不播倒地与尸体循环动画。
func TestMonsterBuffDotKillEmitsDeathAllProp(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "10"})
	dealt := f.s.applyDamage(playerHandle(f.pl), npcHandle(f.monster),
		script.HitResult{Damage: 20}, damageSource{skill: "buf_test_dot", class: "Buffer", byBuff: true})
	if dealt != 10 || !f.monster.isDead() {
		t.Fatalf("buff 伤害应击杀怪物: dealt=%v dead=%t", dealt, f.monster.isDead())
	}
	got := strings.Join(combatText(f.s, f.pl, f.monster, f.take()), " | ")
	for _, want := range []string{
		"m24(npc,i:29,me,s:test_monster,s:)",
		"allprop(npc:HPRatio=0,HitHPRatio=0,Dead=1,LastObject=o:0/0)",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("buff 致死缺 %q:\n%s", want, got)
		}
	}
}

// TestPatrolSkipsDeadAndFightingMonster 巡逻怪在尸体停留期（仍在 visible）与
// 交战期，巡逻广播不再发 State=walk/stand 或 0x21 移动帧；重生脱战后恢复。
func TestPatrolSkipsDeadAndFightingMonster(t *testing.T) {
	route := &npcfeed.Route{PathID: "AI_mon_patrol", Waypoints: []npcfeed.Waypoint{
		{X: 0, Y: 0, Z: 0, Arrival: "stand", DwellMs: 1000},
		{X: 10, Y: 0, Z: 0, Arrival: "stand", DwellMs: 1000},
	}}
	spawn := npcfeed.Spawn{ObjectID: 0x0E000201, OwnerID: 0x2001, BornAction: "stand",
		Schedule: npcfeed.BuildSchedule(route, 2, 4, 0)}
	fighter := &npcFighter{spawn: spawn, logic: logicNormal}
	catalog := &npcCatalog{
		spawns: []npcfeed.Spawn{spawn},
		combat: map[uint32]*npcFighter{spawn.ObjectID: fighter},
	}
	visible := map[uint32]bool{spawn.ObjectID: true}
	moveState := map[uint32]string{}

	if frames := patrolFrames(catalog, visible, moveState, 2_000, nil); len(frames) == 0 {
		t.Fatal("活着的非交战巡逻怪应正常下发巡逻帧")
	}
	catalog.setDead(spawn.ObjectID, true)
	if frames := patrolFrames(catalog, visible, moveState, 3_000, nil); len(frames) != 0 {
		t.Fatalf("尸体停留期内不应再下发巡逻 State / 0x21 帧: got %d frames", len(frames))
	}
	if _, exists := moveState[spawn.ObjectID]; exists {
		t.Fatal("死亡后应清掉巡逻状态水位，重生时重新对齐")
	}
	catalog.setDead(spawn.ObjectID, false)
	fighter.mu.Lock()
	fighter.logic = logicFighting
	fighter.mu.Unlock()
	if frames := patrolFrames(catalog, visible, moveState, 4_000, nil); len(frames) != 0 {
		t.Fatalf("交战中的巡逻怪不应被巡逻广播覆写 State / 0x21: got %d frames", len(frames))
	}
	fighter.mu.Lock()
	fighter.logic = logicNormal
	fighter.mu.Unlock()
	if frames := patrolFrames(catalog, visible, moveState, 5_000, nil); len(frames) == 0 {
		t.Fatal("重生/脱战后应恢复巡逻帧下发")
	}
}

// TestPatrolMonsterKilledWithoutChaseClearsStateAndMoveWaterline 巡逻怪未进追击
// 直接被击杀：击杀前清 State=""（避免残留 walk），清尸与重生同步清
// pl.npcMoveState 水位，重生后巡逻首拍能重新下发 State。
func TestPatrolMonsterKilledWithoutChaseClearsStateAndMoveWaterline(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "2"})
	route := &npcfeed.Route{PathID: "AI_mon_walk", Waypoints: []npcfeed.Waypoint{
		{X: 100, Y: 5, Z: 200, Arrival: "stand", DwellMs: 1000},
		{X: 110, Y: 5, Z: 200, Arrival: "stand", DwellMs: 1000},
	}}
	sched := npcfeed.BuildSchedule(route, 2, 4, 0)
	monsterize(f, func(spawn *npcfeed.Spawn) { spawn.Schedule = sched })
	id := f.monster.spawn.ObjectID
	f.pl.npcMu.Lock()
	f.pl.npcVisible = map[uint32]bool{id: true}
	f.pl.npcMoveState = map[uint32]string{id: "walk"}
	f.pl.npcMu.Unlock()

	f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f.target(), 101, 5, 200))
	f.take()
	got := strings.Join(f.pump(467*time.Millisecond), " | ")
	if !strings.Contains(got, "npc:State=") {
		t.Fatalf("巡逻怪未追击原地被杀也应清 State=\"\":\n%s", got)
	}
	if strings.Count(got, "allprop(") != 1 {
		t.Fatalf("单次击杀应只发 1 帧 0x2D:\n%s", got)
	}
	f.pump(corpseKeep)
	f.pl.npcMu.Lock()
	_, kept := f.pl.npcMoveState[id]
	f.pl.npcMu.Unlock()
	if kept {
		t.Fatal("清尸后应清掉 pl.npcMoveState 水位")
	}
}

package fssoloworld

// clonelua_test.go M7 玩法层（clonelua.go）：六事件上总线（发射序与载荷）、
// clone/<目录> Lua 回调的阶段接管（on_clone_stage_cleared 真值＝不自动揭示）、
// 实例内生成（luaSpawnCloneInstance：进实例目录、同实例成员可见）。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/eventbus"
)

// TestCloneEventBusFires 六事件的总线发射序：Enter → NpcKilled（每杀一只）→
// StageCleared → ColCleared → Pass → Leave。
func TestCloneEventBusFires(t *testing.T) {
	s, pl, _ := entryFixture(t)
	var fired []string
	record := func(name string) eventbus.EventFn[*Server] {
		return func(_ *Server, _, _ eventbus.PersistID, args eventbus.VarList) {
			parts := []string{name}
			for _, v := range args {
				parts = append(parts, argText(v))
			}
			fired = append(fired, strings.Join(parts, ":"))
		}
	}
	bus := s.events()
	bus.OnEvent(eventClassPlayer, eventOnCloneEnter, record("Enter"))
	bus.OnEvent(eventClassPlayer, eventOnCloneNpcKilled, record("Kill"))
	bus.OnEvent(eventClassPlayer, eventOnCloneStageCleared, record("Stage"))
	bus.OnEvent(eventClassPlayer, eventOnCloneColCleared, record("Col"))
	bus.OnEvent(eventClassPlayer, eventOnClonePass, record("Pass"))
	bus.OnEvent(eventClassPlayer, eventOnCloneLeave, record("Leave"))

	dest, _ := s.cloneSceneDestination("progdun")
	if err := s.cloneEnter(pl, dest, 1, "test"); err != nil {
		t.Fatal(err)
	}
	inst := pl.cloneInst
	if pending := waitSwitchReady(t, s, pl); pending != nil {
		s.reentryReady(pl, pending)
	}
	catalog := s.sceneNPCCatalog(inst.key)
	trash1 := progSpawn(t, catalog, "TRASH1")
	progKill(s, s.fighterFor(inst.key, trash1)) // 阶段 1 肃清
	pboss := progSpawn(t, catalog, "PBOSS1")
	progKill(s, s.fighterFor(inst.key, pboss)) // 关 1
	fb1 := progSpawn(t, catalog, "FB1")
	progKill(s, s.fighterFor(inst.key, fb1)) // 关 2
	fb2 := progSpawn(t, catalog, "FB2")
	progKill(s, s.fighterFor(inst.key, fb2)) // 关 3 → 通关
	s.cloneLeave(pl, "test")

	want := []string{
		"Enter:progdun:1",
		"Kill:TRASH1", "Stage:1",
		"Kill:PBOSS1", "Col:1:1",
		"Kill:FB1", "Col:2:2",
		"Kill:FB2", "Col:3:3", "Pass:progdun:1",
		"Leave:progdun:1",
	}
	if len(fired) != len(want) {
		t.Fatalf("事件序: %v", fired)
	}
	for i := range want {
		if fired[i] != want[i] {
			t.Errorf("事件[%d]=%q want %q（全序 %v）", i, fired[i], want[i], fired)
		}
	}
}

// argText 总线参数的对照串。
func argText(v eventbus.Var) string {
	switch n := v.(type) {
	case string:
		return n
	case int:
		return itoaTest(n)
	}
	return "?"
}

func itoaTest(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [12]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// TestCloneStageTakeoverByLua clone/<目录> 脚本的 on_clone_stage_cleared
// 返回真值＝接管推进节奏：stageIdx 不前移、下一组不揭示。
func TestCloneStageTakeoverByLua(t *testing.T) {
	s, pl, _ := entryFixtureTree(t, func(root string) {
		dir := filepath.Join(root, "lua", "clone")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		script := "took = 0\n" +
			"function on_clone_stage_cleared(self, stage)\n  took = took + 1\n  return true\nend\n"
		if err := os.WriteFile(filepath.Join(dir, "progdun.lua"), []byte(script), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	dest, _ := s.cloneSceneDestination("progdun")
	if err := s.cloneEnter(pl, dest, 1, "test"); err != nil {
		t.Fatal(err)
	}
	inst := pl.cloneInst
	if pending := waitSwitchReady(t, s, pl); pending != nil {
		s.reentryReady(pl, pending)
	}
	catalog := s.sceneNPCCatalog(inst.key)
	trash1 := progSpawn(t, catalog, "TRASH1")
	trash2 := progSpawn(t, catalog, "TRASH2")
	progKill(s, s.fighterFor(inst.key, trash1))
	if inst.stageIdx != 0 {
		t.Fatalf("接管后 stageIdx 不应前移: %d", inst.stageIdx)
	}
	if !catalog.isHeld(trash2.ObjectID) {
		t.Error("接管后下一阶段组应保持 held（脚本管揭示）")
	}
	// 通关收尾不受接管抑制：杀 Boss 链照常通关。
	for _, boss := range []string{"PBOSS1", "FB1", "FB2"} {
		spawn := progSpawn(t, catalog, boss)
		progKill(s, s.fighterFor(inst.key, spawn))
	}
	if !inst.passed {
		t.Error("通关收尾不应被接管抑制")
	}
}

// TestCloneLuaInstanceSpawn 实例内生成：进实例目录（不是玩家私有动态表）、
// Once 语义、同实例成员立即可见。
func TestCloneLuaInstanceSpawn(t *testing.T) {
	s, pl, _ := entryFixture(t)
	dest, _ := s.cloneSceneDestination("progdun")
	if err := s.cloneEnter(pl, dest, 1, "test"); err != nil {
		t.Fatal(err)
	}
	inst := pl.cloneInst
	if pending := waitSwitchReady(t, s, pl); pending != nil {
		s.reentryReady(pl, pending)
	}
	before := len(s.sceneNPCCatalog(inst.key).spawns)
	protoBefore := len(s.sceneNPCCatalog("progdun").spawns)
	spawn, err := s.luaSpawnCloneInstance(inst, "TRASH1", [4]float64{15, 5, 25, 0})
	if err != nil {
		t.Fatal(err)
	}
	if !spawn.Once {
		t.Error("实例生成的对象应带 Once（死一次就没）")
	}
	catalog := s.sceneNPCCatalog(inst.key)
	if len(catalog.spawns) != before+1 {
		t.Fatalf("生成物应进实例目录: %d → %d", before, len(catalog.spawns))
	}
	if catalog.owners[spawn.ObjectID] != spawn.OwnerID {
		t.Error("生成物应登记目录 owners")
	}
	pl.npcMu.Lock()
	visible := pl.npcVisible[spawn.ObjectID]
	pl.npcMu.Unlock()
	if !visible {
		t.Error("已入场成员应立即可见生成物")
	}
	if _, dyn := func() (uint32, bool) {
		for id := range s.dynamic.ownedSet(persistKey(pl.Conn1, pl.Conn2)) {
			return id, true
		}
		return 0, false
	}(); dyn {
		t.Error("实例生成物不应进玩家私有动态表")
	}
	// 原型目录不受影响。
	if n := len(s.sceneNPCCatalog("progdun").spawns); n != protoBefore {
		t.Errorf("原型目录不应被实例生成改动: %d vs %d", n, protoBefore)
	}
}

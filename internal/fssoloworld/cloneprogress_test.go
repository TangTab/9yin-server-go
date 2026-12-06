package fssoloworld

// cloneprogress_test.go 揭示与推进引擎（cloneprogress.go）：难度过滤、
// 阶段揭示（肃清推进）、关推进（含补位 Boss 逐关揭示）、通关、副本内
// 不复活规则。

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clonedata"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
)

// writeProgressTree 合成副本 progdun：关 1 Boss PBOSS1 常驻摆放；小怪
// TRASH1（阶段 1）/ TRASH2（阶段 2）；关 2/3 的 Boss FB1/FB2 走补位表
// （FB1 anchor、FB2 path）。
func writeProgressTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write := func(rel, content string) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("share/clone/cloneinfo.ini", "[ini\\scene\\progdun]\nDesc=推进\nEasyPowerLevel=11\n")
	write("share/clone/clonecolset.ini", "[ini\\scene\\progdun]\nLevel_1_col=1,2,3\n")
	write("share/clone/clonecolinfo.ini",
		"[1]\ncol_boss=PBOSS1\nboss_drop=MuseBoss001,4/MuseBoss001,3/MuseBoss001,2/MuseBoss001,1\n"+
			"col_award=0,100,comb_TestAward,3/100,150,comb_TestAward,3/150,-1,comb_TestAward,3\n"+
			"col_livegroove=3000/4000/8000\n"+
			"[2]\ncol_boss=FB1\ncol_livegroove=4000/5000/8000\n[3]\ncol_boss=FB2\n")
	write("share/rule/door_data.ini",
		"[1001]\nTargetScene=ini\\scene\\progdun\nTargetX=1\nTargetY=2\nTargetZ=3\nTargetOrient=4\n")
	write("share/creator/npc_creator/progdun/attacknpc.xml", `
<root>
  <staticcreator>
    <item No="A" x="10" y="5" z="20" ay="1.5" id="PBOSS1" RefreshTime="-1.0"/>
    <item No="B" x="30" y="5" z="40" ay="0" id="TRASH1" RefreshTime="-1.0" NpcProgress="1"/>
    <item No="C" x="50" y="5" z="60" ay="0" id="TRASH2" RefreshTime="-1.0" NpcProgress="2"/>
    <item No="D" x="70" y="5" z="80" ay="0" id="OTHERMODE" RefreshTime="-1.0" CloneMode="2"/>
  </staticcreator>
</root>`)
	// 模板：bossnpc（补位 / 关 Boss）＋ attacknpc（小怪）两张 share 表。
	write("share/npc/npcconfig/clonenpc/bossnpc.txt",
		"NPC编号\tini注释名称\t脚本\t战斗编号\t模型\nSTRING\tSTRING\tSTRING\tSTRING\tSTRING\n"+
			"ID\tName\tscript\tFightID\tResource\n"+
			"PBOSS1\t关一王\tBossNpc\tC1\tnpc\\p1\nFB1\t补位王一\tBossNpc\tC1\tnpc\\f1\nFB2\t补位王二\tBossNpc\tC1\tnpc\\f2\n")
	write("share/npc/npcconfig/clonenpc/attacknpc.txt",
		"NPC编号\tini注释名称\t脚本\t战斗编号\t模型\nSTRING\tSTRING\tSTRING\tSTRING\tSTRING\n"+
			"ID\tName\tscript\tFightID\tResource\n"+
			"TRASH1\t小怪一\tAttackNpc\tC1\tnpc\\t1\nTRASH2\t小怪二\tAttackNpc\tC1\tnpc\\t2\n"+
			"OTHERMODE\t别档怪\tAttackNpc\tC1\tnpc\\o1\n")
	write("ini/Npc/NpcTemplate.xml",
		`<root><Property ID="C1" MaxLife="1000" Level="5"/></root>`)
	// 路线：progdun_001 首点 (100,5,200)（路线表须 ≥2 点才成线）。
	write("share/creator/mappath/progdun_001.ini",
		"[progdun_001]\r\nr=1,100.0,5.0,200.0,0,0,stand,nil,run,nil,0,\r\nr=2,110.0,5.0,210.0,0,0,stand,nil,run,nil,0,\r\n")
	// 补位表（磁盘行；A19 待确认也生效）。
	write("ini/Scene/clone_boss_spawn.xml",
		`<rows>`+
			`<row Scene="progdun" Boss="FB1" Level="" Pos="11,5,21,1" Confirm="待确认" Source="候选：测试"/>`+
			`<row Scene="progdun" Boss="FB2" Level="" Pos="path=progdun_001" Source="候选：测试"/>`+
			`</rows>`)
	t.Setenv("NINEYIN_DATA_ROOT", root)
	clonedata.ResetCache()
	// npcfeed 模板/战斗表是进程级首载锚定：整包跑时先被别的测试锚到
	// ../../testdata，这里的合成树会被拒载（FB1/FB2 模板缺席）——装载前
	// 清缓存，收尾再清（后续测试重新锚 testdata）。
	npcfeed.ResetStore()
	t.Cleanup(func() {
		clonedata.ResetCache()
		npcfeed.ResetStore()
		os.Unsetenv("NINEYIN_DATA_ROOT")
	})
	return root
}

// progressFixture 玩家已进 progdun 实例（就绪簇已驱动：npcScene＝实例键）。
func progressFixture(t *testing.T) (*Server, *Player, *cloneInstance) {
	t.Helper()
	writeProgressTree(t)
	s := newNpcTestServer(t)
	pl := s.players.AddPlayer(31, 0, "")
	pl.State, pl.haveRoleState = PlOnline, true
	pl.roleState.Scene = `ini\scene\born03_yanyuzhuang`
	pl.roleState.Resource = "born03_yanyuzhuang"
	pl.roleState.Position = [4]float64{100, 5, 200, 1.5}
	catalog := s.sceneNPCCatalog("born03_yanyuzhuang")
	pl.npcMu.Lock()
	pl.npcScene, pl.npcVisible = catalog.dir, map[uint32]bool{}
	pl.npcMu.Unlock()
	prevGap := sceneSwitchGap
	sceneSwitchGap = 5 * time.Millisecond
	t.Cleanup(func() { sceneSwitchGap = prevGap })

	dest := sceneDestination{Config: `ini\scene\progdun`, Resource: "progdun", Position: [4]float64{1, 2, 3, 4}}
	if err := s.cloneEnter(pl, dest, 1, "test"); err != nil {
		t.Fatalf("cloneEnter: %v", err)
	}
	inst := pl.cloneInst
	if pending := waitSwitchReady(t, s, pl); pending != nil {
		s.reentryReady(pl, pending)
	}
	pl.npcMu.Lock()
	scene := pl.npcScene
	pl.npcMu.Unlock()
	if scene != inst.key {
		t.Fatalf("npcScene=%q want %q", scene, inst.key)
	}
	return s, pl, inst
}

// progSpawn 实例目录里按 ConfigID 找摆放。
func progSpawn(t *testing.T, catalog *npcCatalog, configID string) npcfeed.Spawn {
	t.Helper()
	for i := range catalog.spawns {
		if catalog.spawns[i].ConfigID == configID {
			return catalog.spawns[i]
		}
	}
	t.Fatalf("摆放 %s 不在实例目录", configID)
	return npcfeed.Spawn{}
}

// progKill 走真实咽喉点顺序杀一只（cloneOnNpcDeath 先于 markNpcDead）。
func progKill(s *Server, f *npcFighter) {
	s.cloneOnNpcDeath(f, nil)
	s.markNpcDead(f, true)
}

func TestCloneRevealAndProgress(t *testing.T) {
	s, _, inst := progressFixture(t)
	catalog := s.sceneNPCCatalog(inst.key)
	if !catalog.instance {
		t.Fatal("实例目录没挂 instance 标志")
	}
	// ①难度过滤：CloneMode=2 的 OTHERMODE 不在档 1 实例里。
	for _, spawn := range catalog.spawns {
		if spawn.ConfigID == "OTHERMODE" {
			t.Error("难度 2 的摆放混进了档 1 实例")
		}
	}
	// 补位 Boss 已生成进目录。
	fb1 := progSpawn(t, catalog, "FB1")
	fb2 := progSpawn(t, catalog, "FB2")
	if fb1.X != 11 || fb1.Z != 21 {
		t.Errorf("FB1 补位坐标: %.1f,%.1f", fb1.X, fb1.Z)
	}
	if fb2.X != 100 || fb2.Z != 200 {
		t.Errorf("FB2 路线首点: %.1f,%.1f", fb2.X, fb2.Z)
	}
	// held：TRASH2（阶段 2 未揭示）、FB1/FB2（非当前关补位）。
	trash1 := progSpawn(t, catalog, "TRASH1")
	trash2 := progSpawn(t, catalog, "TRASH2")
	pboss := progSpawn(t, catalog, "PBOSS1")
	for id, name := range map[uint32]string{trash2.ObjectID: "TRASH2", fb1.ObjectID: "FB1", fb2.ObjectID: "FB2"} {
		if !catalog.isHeld(id) {
			t.Errorf("%s 应在 held 集", name)
		}
	}
	for id, name := range map[uint32]string{trash1.ObjectID: "TRASH1", pboss.ObjectID: "PBOSS1"} {
		if catalog.isHeld(id) {
			t.Errorf("%s 不应在 held 集", name)
		}
	}
	// 物化过滤：held 的不进 sceneNPCSpawns。
	visible := s.sceneNPCSpawns(inst.key, [4]float64{0, 0, 0, 0})
	saw := map[string]bool{}
	for _, spawn := range visible {
		saw[spawn.ConfigID] = true
	}
	if saw["TRASH2"] || saw["FB1"] || saw["FB2"] {
		t.Errorf("held 的摆放混进物化: %v", saw)
	}
	if !saw["TRASH1"] || !saw["PBOSS1"] {
		t.Errorf("应物化的缺失: %v", saw)
	}

	// ②阶段推进：杀 TRASH1（阶段 1 肃清）→ TRASH2 揭示。
	progKill(s, s.fighterFor(inst.key, trash1))
	if catalog.isHeld(trash2.ObjectID) {
		t.Error("阶段 1 肃清后 TRASH2 应揭示")
	}
	if inst.stageIdx != 1 {
		t.Errorf("stageIdx=%d want 1", inst.stageIdx)
	}

	// ③关推进：杀 PBOSS1（关 1）→ progress=1，FB1 揭示。
	progKill(s, s.fighterFor(inst.key, pboss))
	if inst.progress != 1 || inst.colIndex != 1 {
		t.Fatalf("progress=%d colIndex=%d want 1/1", inst.progress, inst.colIndex)
	}
	if catalog.isHeld(fb1.ObjectID) {
		t.Error("关 1 推进后 FB1 应揭示")
	}
	if !catalog.isHeld(fb2.ObjectID) {
		t.Error("FB2 仍应 held（关 3 未到）")
	}

	// 关 2：杀 FB1 → FB2 揭示；关 3：杀 FB2 → 通关。
	progKill(s, s.fighterFor(inst.key, fb1))
	if inst.progress != 2 || catalog.isHeld(fb2.ObjectID) {
		t.Fatalf("关 2 后 progress=%d FB2 held=%t", inst.progress, catalog.isHeld(fb2.ObjectID))
	}
	progKill(s, s.fighterFor(inst.key, fb2))
	if !inst.passed || inst.progress != 3 {
		t.Fatalf("通关态: passed=%t progress=%d", inst.passed, inst.progress)
	}
}

func TestCloneInstanceNoRespawn(t *testing.T) {
	s, _, inst := progressFixture(t)
	catalog := s.sceneNPCCatalog(inst.key)
	trash := progSpawn(t, catalog, "TRASH2")
	f := s.fighterFor(inst.key, trash)
	if got := npcRespawnDelayWithKeep(f, 0); got != 0 {
		t.Errorf("副本内没给刷新时间的怪不应重生（延迟 0）: %v", got)
	}
	f.spawn.Refresh = 30 * time.Second
	if got := npcRespawnDelayWithKeep(f, 0); got < 30*time.Second {
		t.Errorf("给了刷新时间应按表重生: %v", got)
	}
	// 世界场景目录维持「尸体停留＋15s」缺省。
	worldSpawn := npcfeed.Spawn{ObjectID: 0x0E00F000, ConfigID: "w", Script: "AttackNpc",
		Template: map[string]string{}, Combat: &npcfeed.CombatRow{ID: "w", Attrs: map[string]string{"MaxLife": "10"}}}
	wf := s.fighterFor("born03_yanyuzhuang", worldSpawn)
	if got := npcRespawnDelayWithKeep(wf, 0); got <= npcCorpseKeep(wf) {
		t.Errorf("世界场景没给刷新时间应有缺省重生: %v", got)
	}
}

func TestCloneFillRowLevelSpecific(t *testing.T) {
	// 补位行难度细分：精确行优先于通用行（clonedata.FillRow 已测；这里钉
	// fssoloworld 覆盖层的同语义）。
	s := newNpcTestServer(t)
	writeProgressTree(t)
	s.cloneFillUpsert(clonedata.FillRow{Scene: "progdun", Boss: "FB1", Level: "1", Pos: "1,1,1,1", Source: "精确档"})
	if row := s.cloneFillRowOf("progdun", "FB1", 1); row == nil || row.Level != "1" {
		t.Fatalf("精确行未命中: %+v", row)
	}
	if row := s.cloneFillRowOf("progdun", "FB1", 2); row == nil || row.Pos != "11,5,21,1" {
		t.Fatalf("档 2 应回落通用行: %+v", row)
	}
}

package fssoloworld

// clonereward_test.go M6 奖励（clonereward.go）：三段解析（boss_drop 首档 /
// col_award 用时落段 / livegroove 按难度取档）；关结算全链（通关包进包＋
// 历练入槽）；boss_drop 首档 roll 给尸体箱上货。

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// writeRewardFiles 合成根补奖励数据面：物品目录（share/item）＋item_boxes
// 的两个包（MuseBoss001＝boss_drop 首档、comb_TestAward＝通关包）。调用方
// 须再 t.Setenv("NINEYIN_ITEM_DIR", <root>/share/item)——否则
// resolveItemCatalog 先命中 testdata 的黑金构建产物（10 万行），合成件全
// 被过滤。
func writeRewardFiles(root string) {
	write := func(rel, content string) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			panic(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			panic(err)
		}
	}
	write("share/item/item_test_static.ini",
		"[RwdToken1]\nName=奖励券一\nItemType=32\nMaxAmount=99\n"+
			"[RwdToken2]\nName=奖励券二\nItemType=32\nMaxAmount=99\n")
	write("ini/Item/item_boxes.xml",
		`<ItemBoxes>`+
			`<Package id="MuseBoss001"><Item id="RwdToken1" min="1" max="2" weight="100"/></Package>`+
			`<Package id="comb_TestAward"><Item id="RwdToken2" min="1" max="1" weight="100"/></Package>`+
			`</ItemBoxes>`)
}

// assertCloneGrooveFrames 关结算发出去的历练帧：五级槽余额帧在前、m1 8055 提示
// 紧随（点数＝毫 / 1000），没有一级槽的余额帧。
func assertCloneGrooveFrames(t *testing.T, pl *Player, frames [][]byte, millis int32) {
	t.Helper()
	id := pl.entergenIdentity()
	groove5, err := entergen.TaskLiveGrooveFrame(id, 5, millis)
	if err != nil {
		t.Fatal(err)
	}
	groove1, _ := entergen.TaskLiveGrooveFrame(id, 1, millis)
	notice, _ := entergen.TaskLiveGrooveNotice(millis / 1000)
	at5 := -1
	for i, f := range frames {
		switch {
		case bytes.Equal(f, groove5):
			at5 = i
		case bytes.Equal(f, groove1):
			t.Fatalf("关结算不该写一级槽余额帧: % x", f)
		}
	}
	if at5 < 0 || at5+1 >= len(frames) || !bytes.Equal(frames[at5+1], notice) {
		t.Fatalf("关结算应有 LiveGroove_5=%d 余额帧紧随 m1 8055 %d: 发了 %d 帧，五级帧位置 %d", millis, millis/1000, len(frames), at5)
	}
}

// rewardFixture 奖励面夹具：合成根＋合成物品目录（钉 NINEYIN_ITEM_DIR）。
func rewardFixture(t *testing.T) (*Server, *Player, npcfeed.Spawn) {
	t.Helper()
	return entryFixtureTree(t, func(root string) {
		writeRewardFiles(root)
		t.Setenv("NINEYIN_ITEM_DIR", filepath.Join(root, "share", "item"))
	})
}

func TestCloneRewardParsers(t *testing.T) {
	if pack, n := cloneDropFirstTier("MuseBoss001,4/MuseBoss001,3/MuseBoss001,2/MuseBoss001,1"); pack != "MuseBoss001" || n != 4 {
		t.Errorf("boss_drop 首档: %q,%d", pack, n)
	}
	if pack, n := cloneDropFirstTier(""); pack != "" || n != 0 {
		t.Errorf("空 boss_drop: %q,%d", pack, n)
	}
	award := "0,100,pkg,3/100,150,pkgA,5/150,-1,pkgB,2"
	if pack, n := cloneAwardOf(award, 50); pack != "pkg" || n != 3 {
		t.Errorf("50s 落首段: %q,%d", pack, n)
	}
	if pack, n := cloneAwardOf(award, 100); pack != "pkgA" || n != 5 {
		t.Errorf("100s 落中段（下界含）: %q,%d", pack, n)
	}
	if pack, n := cloneAwardOf(award, 999); pack != "pkgB" || n != 2 {
		t.Errorf("999s 落末段: %q,%d", pack, n)
	}
	if pack, n := cloneAwardOf("", 10); pack != "" || n != 0 {
		t.Errorf("空 col_award: %q,%d", pack, n)
	}
	if got := cloneLiveGrooveOf("3000/4000/8000", 1); got != 3000 {
		t.Errorf("难度 1 档: %d", got)
	}
	if got := cloneLiveGrooveOf("3000/4000/8000", 3); got != 8000 {
		t.Errorf("难度 3 档: %d", got)
	}
	if got := cloneLiveGrooveOf("3000/4000/8000", 4); got != 8000 {
		t.Errorf("难度 4 取末档: %d", got)
	}
	if got := cloneLiveGrooveOf("", 2); got != 0 {
		t.Errorf("空 livegroove: %d", got)
	}
}

func TestCloneColRewardGrants(t *testing.T) {
	s, pl, _ := rewardFixture(t)
	dest, _ := s.cloneSceneDestination("progdun")
	if err := s.cloneEnter(pl, dest, 1, "test"); err != nil {
		t.Fatal(err)
	}
	inst := pl.cloneInst
	if pending := waitSwitchReady(t, s, pl); pending != nil {
		s.reentryReady(pl, pending)
	}
	catalog := s.sceneNPCCatalog(inst.key)
	// 关 1（PBOSS1）：livegroove 3000（难度 1 首档）入五级槽（官服 awardpack.ini
	// 的禁地挑战奖励只有 LiveGroove_5 非零）＋通关包 comb_TestAward×3
	//（item_boxes 包 RwdToken2 1..1——三 roll 最多 3 件）。
	boss := progSpawn(t, catalog, "PBOSS1")
	sent := captureFrames(t)
	progKill(s, s.fighterFor(inst.key, boss))
	if got := pl.roleState.LiveGrooves[5]; got != 3000 {
		t.Errorf("关 1 历练应 +3000 入五级槽: %d", got)
	}
	if pl.roleState.LiveGrooves[1] != 0 {
		t.Errorf("禁地历练不该进一级槽: %d", pl.roleState.LiveGrooves[1])
	}
	// 帧也记在五级槽：0x10 LiveGroove_5=3000 → m1 8055 3；没有写一级槽的余额帧。
	assertCloneGrooveFrames(t, pl, *sent, 3000)
	tokens2 := bagCount(&pl.roleState, "RwdToken2")
	if tokens2 != 3 {
		t.Errorf("通关包应发 3 件 RwdToken2: %d", tokens2)
	}
	if !inst.colStartedAt.After(inst.enterAt) && !inst.colStartedAt.Equal(inst.enterAt) {
		t.Error("关推进应重置 colStartedAt")
	}
	// 关 2（FB1）：该关 col_livegroove=4000/5000/8000 难度 1 → 4000。
	fb1 := progSpawn(t, catalog, "FB1")
	progKill(s, s.fighterFor(inst.key, fb1))
	if got := pl.roleState.LiveGrooves[5]; got != 7000 {
		t.Errorf("关 2 历练累计应 7000: %d", got)
	}
	// 关 3（FB2）：没配奖励（col_livegroove 缺席）→ 只推进。
	fb2 := progSpawn(t, catalog, "FB2")
	progKill(s, s.fighterFor(inst.key, fb2))
	if got := pl.roleState.LiveGrooves[5]; got != 7000 {
		t.Errorf("关 3 无奖励配置: %d", got)
	}
	if !inst.passed {
		t.Error("三关杀完应通关")
	}
}

// TestCloneBossLootGrants boss_drop 首档经 item_boxes <Package> roll 出产出
// （副本关 Boss；非 Boss / 世界场景返回空）。
func TestCloneBossLootGrants(t *testing.T) {
	s, pl, _ := rewardFixture(t)
	dest, _ := s.cloneSceneDestination("progdun")
	if err := s.cloneEnter(pl, dest, 1, "test"); err != nil {
		t.Fatal(err)
	}
	inst := pl.cloneInst
	if pending := waitSwitchReady(t, s, pl); pending != nil {
		s.reentryReady(pl, pending)
	}
	catalog := s.sceneNPCCatalog(inst.key)
	boss := s.fighterFor(inst.key, progSpawn(t, catalog, "PBOSS1"))
	grants := s.cloneBossLootGrants(boss)
	total := 0
	for _, g := range grants {
		if g.ConfigID != "RwdToken1" {
			t.Fatalf("boss_drop 包产出应是 RwdToken1: %+v", g)
		}
		total += g.Amount
	}
	if total < 4 || total > 8 {
		t.Errorf("MuseBoss001 ×4 roll（每 roll 1..2 件）应 4..8: %d", total)
	}
	// 非 Boss（小怪）与世界场景：空。
	trash := s.fighterFor(inst.key, progSpawn(t, catalog, "TRASH1"))
	if grants := s.cloneBossLootGrants(trash); grants != nil {
		t.Errorf("非 Boss 不应有 boss_drop: %+v", grants)
	}
	worldSpawn := npcfeed.Spawn{ObjectID: 0x0E00F000, ConfigID: "w", Script: "AttackNpc",
		Template: map[string]string{}, Combat: &npcfeed.CombatRow{ID: "w", Attrs: map[string]string{"MaxLife": "10"}}}
	wf := s.fighterFor("born03_yanyuzhuang", worldSpawn)
	if grants := s.cloneBossLootGrants(wf); grants != nil {
		t.Errorf("世界场景不应有 boss_drop: %+v", grants)
	}
	// 尸体箱上货（generateNpcLoot 的 clone 段；boss_drop 数据在时会建箱）。
	boss.mu.Lock()
	boss.dead = true
	pos := boss.pos
	boss.mu.Unlock()
	box := s.generateNpcLoot(boss, pl, 1, pos)
	if box == nil || box.itemCount() == 0 {
		t.Error("Boss 尸体箱应带上 boss_drop 产出")
	}
}

// bagCount 背包里某件总数。
func bagCount(st *rolestate.RoleState, configID string) int {
	n := 0
	for i := range st.BagItems {
		if st.BagItems[i].ConfigID == configID {
			n += st.BagItems[i].Amount
		}
	}
	return n
}

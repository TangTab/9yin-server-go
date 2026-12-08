package fssoloworld

// clonerecord_test.go M5 存档面（clonerecord.go）：检查点生命周期（进本建行
// → 关推进行 → 通关删行）、续打（不扣日次数、进度恢复）、C2S 131 重置
//（ResetCount＋在场拒绝）、C2S 140 刷新、每日次数上限（新开扣、超限拒）。

import (
	"crypto/md5"
	"encoding/hex"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// TestCloneRecRowCells 行七列的官服口径（暮色抓包 §五：c0＝SourceID、c1＝
// 实例 ID、c2＝32 位键 md5(账号|配置|难度)、c3＝进入时刻 FILETIME 毫秒、
// c4＝0、c5＝空、c6＝难度）。
func TestCloneRecRowCells(t *testing.T) {
	rec := cloneRecFixture()
	rec.Source, rec.InstID = 206, 2050
	cells := entergen.CloneRecRowCells(rec, "tester")
	if len(cells) != 7 {
		t.Fatalf("七列: %d", len(cells))
	}
	if got := *cells[0].Int; got != 206 {
		t.Errorf("col0 SourceID: %d", got)
	}
	if got := *cells[1].Int; got != 2050 {
		t.Errorf("col1 实例 ID: %d", got)
	}
	digest := md5.Sum([]byte("tester|ini\\scene\\progdun|1"))
	if cells[2].Text == nil || *cells[2].Text != hex.EncodeToString(digest[:]) {
		t.Errorf("col2 32 位键: %v", cells[2].Text)
	}
	if got := cells[3].Int64; got == nil || *got != 1699900000*1000+11644473600000 {
		t.Errorf("col3 进入时刻 FILETIME 毫秒: %v", got)
	}
	if cells[5].Text == nil || *cells[5].Text != "" {
		t.Errorf("col5 应为空: %v", cells[5].Text)
	}
	if got := *cells[6].Int; got != 1 {
		t.Errorf("col6 难度: %d", got)
	}
}

// cloneRecFixture 一条 100000 秒前进入、进度 2 的检查点。
func cloneRecFixture() rolestate.CloneRec {
	return rolestate.CloneRec{SceneID: 29, Config: `ini\scene\progdun`, Level: 1, Progress: 2,
		EnterAt: 1700000000 - 100000}
}

// TestCloneRecCheckpointLifecycle 进本建行 → 关推进行（重发）→ 通关删行；
// 续打恢复进度且不扣日次数。
func TestCloneRecCheckpointLifecycle(t *testing.T) {
	s, pl, _ := entryFixture(t)
	dump := entryCapture(t)
	def := s.cloneCatalog().ByDir("progdun")
	// 进本：新开建行、扣日次数 1。
	if _, ok := s.cloneRecEnter(pl, def, 1); !ok {
		t.Fatal("首次新开应放行")
	}
	if used := pl.roleState.CloneDailyUsed[`ini\scene\progdun|1`]; used != 1 {
		t.Fatalf("日次数应扣 1: %d", used)
	}
	if len(pl.roleState.CloneRecs) != 1 || pl.roleState.CloneRecs[0].Progress != 0 {
		t.Fatalf("检查点应已建: %+v", pl.roleState.CloneRecs)
	}
	// 真进实例走关推进（cloneRecAdvance 挂在 cloneAdvanceCol）。
	dest, _ := s.cloneSceneDestination("progdun")
	if err := s.cloneEnterResume(pl, dest, 1, 0, "test"); err != nil {
		t.Fatal(err)
	}
	inst := pl.cloneInst
	if pending := waitSwitchReady(t, s, pl); pending != nil {
		s.reentryReady(pl, pending)
	}
	idx147 := uint16(clientdata.MustRecordIndexByName("clone_rec_save"))
	// 重入簇不推检查点行（官服进本全量记录不含 147——暮色抓包 §三；行在
	// 存档点 cloneRecAdvance 推）。
	if n := entryPlayerRecordFrames(dump(), 0x11, idx147); n != 0 {
		t.Errorf("重入簇不应推检查点行: %d", n)
	}
	catalog := s.sceneNPCCatalog(inst.key)
	boss := progSpawn(t, catalog, "PBOSS1")
	progKill(s, s.fighterFor(inst.key, boss))
	if pl.roleState.CloneRecs[0].Progress != 1 {
		t.Fatalf("关推进应同步检查点进度: %+v", pl.roleState.CloneRecs[0])
	}
	// 存档点官服序：147 行之后 m1 [2,'15901',配置串]（「进度保存成功」）。
	tips := entryCustomFrames(dump(), 1)
	saved := false
	for _, tip := range tips {
		if len(tip.Values) == 4 && tip.Values[2].Text == "15901" &&
			tip.Values[1].Int32 == 2 && tip.Values[3].Text == def.Config {
			saved = true
		}
	}
	if !saved {
		t.Errorf("存档点应推 m1 [2,'15901',%s]: %d 帧 m1", def.Config, len(tips))
	}
	// 杀剩余两关 → 通关删行。
	for _, id := range []string{"FB1", "FB2"} {
		spawn := progSpawn(t, catalog, id)
		progKill(s, s.fighterFor(inst.key, spawn))
	}
	if len(pl.roleState.CloneRecs) != 0 {
		t.Fatalf("通关应删检查点: %+v", pl.roleState.CloneRecs)
	}
	// 通关后再新开：日次数扣到 2（通关删行后同一（配置,难度）再进＝新开）。
	if _, ok := s.cloneRecEnter(pl, def, 1); !ok {
		t.Fatal("第二次新开应放行")
	}
	if used := pl.roleState.CloneDailyUsed[`ini\scene\progdun|1`]; used != 2 {
		t.Fatalf("通关后新开应扣第 2 次: %d", used)
	}
}

// TestCloneRecResume 续打：有未过期行 → 不扣次数、进度恢复（实例
// progress/colIndex 初值、已通关关 Boss held）。
func TestCloneRecResume(t *testing.T) {
	s, pl, _ := entryFixture(t)
	def := s.cloneCatalog().ByDir("progdun")
	if _, ok := s.cloneRecEnter(pl, def, 1); !ok {
		t.Fatal("首次新开应放行")
	}
	pl.roleState.CloneRecs[0].Progress = 1
	dest, _ := s.cloneSceneDestination("progdun")
	if err := s.cloneEnterResume(pl, dest, 1, 1, "test"); err != nil {
		t.Fatal(err)
	}
	inst := pl.cloneInst
	if inst.progress != 1 || inst.colIndex != 1 {
		t.Fatalf("续打应恢复进度: %d/%d", inst.progress, inst.colIndex)
	}
	if pending := waitSwitchReady(t, s, pl); pending != nil {
		s.reentryReady(pl, pending)
	}
	// 已通关关的 Boss（PBOSS1 是关 1 摆放 Boss）held。
	catalog := s.sceneNPCCatalog(inst.key)
	pboss := progSpawn(t, catalog, "PBOSS1")
	if !catalog.isHeld(pboss.ObjectID) {
		t.Error("续打已通关关的 Boss 应 held")
	}
	if used := pl.roleState.CloneDailyUsed[`ini\scene\progdun|1`]; used != 1 {
		t.Errorf("续打不应再扣日次数: %d", used)
	}
}

// TestCloneRecDailyAndReset 每日上限（新开 3 次）＋ C2S 131（删行、
// ResetCount＋1、在场拒绝）＋ C2S 140 刷新。
func TestCloneRecDailyAndReset(t *testing.T) {
	s, pl, _ := entryFixture(t)
	dump := entryCapture(t)
	def := s.cloneCatalog().ByDir("progdun")
	send := func(id int32, values ...entergen.CustomValue) {
		t.Helper()
		frame, err := entergen.CustomMessageFrame(id, values...)
		if err != nil {
			t.Fatal(err)
		}
		s.clientCustom(pl, frame)
	}
	for round := 1; round <= cloneDailyLimit; round++ {
		if _, ok := s.cloneRecEnter(pl, def, 1); !ok {
			t.Fatalf("第 %d 次新开应放行", round)
		}
		// 131 重置：删行、ResetCount＋1。
		send(131, entergen.CustomString(def.Config), entergen.CustomInt(1))
		if len(pl.roleState.CloneRecs) != 0 {
			t.Fatalf("131 应删检查点行（第 %d 轮）", round)
		}
		if pl.roleState.CloneResetCount != round {
			t.Fatalf("ResetCount 应累加: %d want %d", pl.roleState.CloneResetCount, round)
		}
	}
	// ResetCount 0x10 属性帧（最后一次 131 推的）。
	if got := entryPropertyFrames(dump(), "ResetCount"); got != int32(pl.roleState.CloneResetCount) {
		t.Errorf("ResetCount 属性帧: got %d want %d", got, pl.roleState.CloneResetCount)
	}
	// 第 4 次新开：日次数满，拒。
	if _, ok := s.cloneRecEnter(pl, def, 1); ok {
		t.Error("第 4 次新开应被日次数拒绝")
	}
	// 翻日清零。
	pl.roleState.CloneDailyDay = "2000-01-01"
	if _, ok := s.cloneRecEnter(pl, def, 1); !ok {
		t.Error("翻日后应重新可进")
	}
	// 在场拒绝：进实例后 131 同（配置,难度）拒、行保留。
	dest, _ := s.cloneSceneDestination("progdun")
	if err := s.cloneEnter(pl, dest, 1, "test"); err != nil {
		t.Fatal(err)
	}
	if pending := waitSwitchReady(t, s, pl); pending != nil {
		s.reentryReady(pl, pending)
	}
	send(131, entergen.CustomString(def.Config), entergen.CustomInt(1))
	if len(pl.roleState.CloneRecs) != 1 {
		t.Error("在场 131 应拒绝，检查点保留")
	}
	if pl.roleState.CloneResetCount != cloneDailyLimit {
		t.Errorf("在场拒绝不应加 ResetCount: %d", pl.roleState.CloneResetCount)
	}
	// 140 刷新：删全部＋整推（当前 1 行 → 1 删 1 加，按增量断言）。
	idx147 := uint16(clientdata.MustRecordIndexByName("clone_rec_save"))
	delBefore := entryPlayerRecordFrames(dump(), 0x12, idx147)
	addBefore := entryPlayerRecordFrames(dump(), 0x11, idx147)
	send(140)
	if got := entryPlayerRecordFrames(dump(), 0x12, idx147) - delBefore; got != 1 {
		t.Errorf("140 应删一行: %d", got)
	}
	if got := entryPlayerRecordFrames(dump(), 0x11, idx147) - addBefore; got != 1 {
		t.Errorf("140 应重推一行: %d", got)
	}
	// ResetCount 上限：钉到 7 后 131 拒。
	pl.roleState.CloneResetCount = cloneMaxResetCount
	count := len(pl.roleState.CloneRecs)
	send(131, entergen.CustomString(def.Config), entergen.CustomInt(1))
	if len(pl.roleState.CloneRecs) != count || pl.roleState.CloneResetCount != cloneMaxResetCount {
		t.Error("ResetCount 到上限后 131 应拒绝")
	}
}

// entryPlayerRecordFrames 数玩家域（target=0）指定记录的 0x11/0x12 帧数。
func entryPlayerRecordFrames(sent [][]byte, opcode byte, recordIndex uint16) int {
	n := 0
	for _, frame := range sent {
		if len(frame) < 14 || frame[0] != opcode || frame[1] != 0 {
			continue
		}
		if binaryLittleUint16(frame[10:12]) == recordIndex {
			n++
		}
	}
	return n
}

// entryPropertyFrames 找 0x10 单属性帧里指定属性名的 int32 值（按 0x09 表
// 索引寻址，取最后一帧；找不到 -1）。
func entryPropertyFrames(sent [][]byte, name string) int32 {
	entry := clientdata.MustPlayerProperty(name)
	value := int32(-1)
	for _, frame := range sent {
		// 0x10 帧：[10][00][obj][own][count u16][idx u16][型 值]…（单属性帧
		// count=1，尾 4B 是 int32 线型的值）。
		if len(frame) < 18 || frame[0] != 0x10 || binaryLittleUint16(frame[10:12]) != 1 {
			continue
		}
		if binaryLittleUint16(frame[12:14]) != entry.Index {
			continue
		}
		value = int32(binaryLittleUint32(frame[len(frame)-4:]))
	}
	return value
}

func binaryLittleUint16(b []byte) uint16 { return uint16(b[0]) | uint16(b[1])<<8 }
func binaryLittleUint32(b []byte) uint32 {
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
}

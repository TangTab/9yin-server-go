package fssoloworld

// cloneforms_test.go 三张表运行期助手（cloneforms.go；2026-12-08 官服暮色
// 抓包落地）：363 计数行（加行 0x11＋m252 → 0x13 c2＋m252 → 计满同拍删行）、
// 362 行 1 阶段计时（加 / 删各配 m250）、365 预显示挡板（Block* 进本自动
// 登记、恒 held、开闸删首行）、通关战绩 148/149 递增。

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

// appendFile 往合成根的既有文件尾追加（entryFixtureTree 的 extra 回调用）。
func appendFile(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(content); err != nil {
		t.Fatal(err)
	}
}

// countGlobalRecordFrames 数全局域（target=2）指定记录的指定 op 帧数。
func countGlobalRecordFrames(sent [][]byte, opcode byte, recordIndex uint16) int {
	return entryRecordFrames(sent, opcode, recordIndex)
}

// TestCloneCountRowLifecycle 363：加行＋252 → 0x13 c2＋252 → 计满 0x13＋
// 0x12 同拍（官服救援村民 0→5 形）。
func TestCloneCountRowLifecycle(t *testing.T) {
	s, pl, _ := entryFixture(t)
	dump := entryCapture(t)
	dest, _ := s.cloneSceneDestination("progdun")
	if err := s.cloneEnter(pl, dest, 1, "test"); err != nil {
		t.Fatal(err)
	}
	inst := pl.cloneInst
	if pending := waitSwitchReady(t, s, pl); pending != nil {
		s.reentryReady(pl, pending)
	}
	idx363 := uint16(clientdata.MustRecordIndexByName("Count_Limit_Form_Rec"))
	if !s.cloneCountAdd(inst, "Person_count", "16103", 0, 5) {
		t.Fatal("加计数行应成功")
	}
	sent := dump()
	if n := countGlobalRecordFrames(sent, 0x11, idx363); n != 1 {
		t.Fatalf("应加一行: %d", n)
	}
	if got := entryCustomFrames(sent, 252); len(got) != 1 {
		t.Fatalf("加行后应发一次 252: %d", len(got))
	}
	// 逐次 +1：每次 0x13 c2＋252。
	for want := 1; want <= 4; want++ {
		if got := s.cloneCountInc(inst, "Person_count", 1); got != want {
			t.Fatalf("计数应 %d: %d", want, got)
		}
		if n := countGlobalRecordFrames(dump(), 0x13, idx363); n != want {
			t.Errorf("0x13 应 %d: %d", want, n)
		}
		if got := entryCustomFrames(dump(), 252); len(got) != want+1 {
			t.Errorf("252 应 %d: %d", want+1, len(got))
		}
	}
	// 计满：0x13 与 0x12 同拍，不再 252。
	before252 := len(entryCustomFrames(dump(), 252))
	if got := s.cloneCountInc(inst, "Person_count", 1); got != 5 {
		t.Fatalf("计满应 5: %d", got)
	}
	if n := countGlobalRecordFrames(dump(), 0x12, idx363); n != 1 {
		t.Errorf("计满应删行: %d", n)
	}
	if got := len(entryCustomFrames(dump(), 252)); got != before252 {
		t.Errorf("计满拍不应再 252: %d", got)
	}
	// 行已删，再 inc 无声拒绝。
	if got := s.cloneCountInc(inst, "Person_count", 1); got != -1 {
		t.Errorf("删行后 inc 应 -1: %d", got)
	}
}

// TestCloneStageTimerRow 362 行 1：加行＋250 → 删行＋250；行号 1、第 6 列＝1。
func TestCloneStageTimerRow(t *testing.T) {
	s, pl, _ := entryFixture(t)
	dump := entryCapture(t)
	dest, _ := s.cloneSceneDestination("progdun")
	if err := s.cloneEnter(pl, dest, 1, "test"); err != nil {
		t.Fatal(err)
	}
	inst := pl.cloneInst
	if pending := waitSwitchReady(t, s, pl); pending != nil {
		s.reentryReady(pl, pending)
	}
	idx362 := uint16(clientdata.MustRecordIndexByName("Time_Limit_Form_Rec"))
	if !s.cloneStageTimerAdd(inst, "Yeloukai001", 16108, 700, 1) {
		t.Fatal("加阶段计时应成功")
	}
	sent := dump()
	adds := cloneGlobalRowFrames(sent, 0x11, idx362) // 行 0（整本）＋行 1（阶段）
	if len(adds) != 2 {
		t.Fatalf("应有两条 362 行: %d", len(adds))
	}
	stage := adds[1]
	if row := u16(stage[12:14]); row != 1 {
		t.Errorf("阶段计时应加行 1: %d", row)
	}
	if got := entryCustomFrames(sent, 250); len(got) != 1 {
		t.Errorf("加行后应发一次 250: %d", len(got))
	}
	// 删行：0x12 行 1＋250。
	if !s.cloneStageTimerDel(inst) {
		t.Fatal("删阶段计时应成功")
	}
	sent = dump()
	dels := cloneGlobalRowFrames(sent, 0x12, idx362)
	if len(dels) != 1 || u16(dels[0][12:14]) != 1 {
		t.Fatalf("应删行 1: %d", len(dels))
	}
	if got := entryCustomFrames(sent, 250); len(got) != 2 {
		t.Errorf("删行后应再发一次 250: %d", len(got))
	}
}

// cloneGlobalRowFrames 收集全局域指定记录的帧（按 op）。
func cloneGlobalRowFrames(sent [][]byte, opcode byte, recordIndex uint16) [][]byte {
	var out [][]byte
	for _, frame := range sent {
		if len(frame) < 14 || frame[0] != opcode || frame[1] != 2 {
			continue
		}
		if u16(frame[10:12]) == recordIndex {
			out = append(out, frame)
		}
	}
	return out
}

func u16(b []byte) uint16 { return uint16(b[0]) | uint16(b[1])<<8 }
func u32(b []byte) uint32 {
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
}

// TestClonePrepShowBlocks 365：funcnpc 里的 Block* 摆放进本自动登记、恒
// held 不物化；开闸删首行、行序上移。
func TestClonePrepShowBlocks(t *testing.T) {
	s, pl, _ := entryFixtureTree(t, func(root string) {
		// 场景树补两道挡板（funcnpc：摆放类 FuncNpc）＋模板。
		appendFile(t, root, "share/creator/npc_creator/progdun/funcnpc.xml", `
<root>
  <staticcreator>
    <item No="B1" x="10" y="5" z="20" sx="1.5" sy="2.5" sz="0.75" ay="1" id="BlockProg001"/>
    <item No="B2" x="12" y="5" z="22" sx="3" sy="3" sz="3" ay="2" id="BlockProg002"/>
  </staticcreator>
</root>`)
		appendFile(t, root, "share/npc/npcconfig/clonenpc/bossnpc.txt",
			"BlockProg001\t挡板一\tFuncNpc\t\tnpc\\b1\nBlockProg002\t挡板二\tFuncNpc\t\tnpc\\b2\n")
	})
	dump := entryCapture(t)
	// progdun 原型目录缓存是进程级（按目录名）：前序用例的合成树没有挡板，
	// 先清掉再进本。
	npcCatalogMu.Lock()
	delete(npcCatalogCache, "progdun")
	npcCatalogMu.Unlock()
	dest, _ := s.cloneSceneDestination("progdun")
	if err := s.cloneEnter(pl, dest, 1, "test"); err != nil {
		t.Fatal(err)
	}
	inst := pl.cloneInst
	if pending := waitSwitchReady(t, s, pl); pending != nil {
		s.reentryReady(pl, pending)
	}
	if len(inst.prepRows) != 2 {
		t.Fatalf("两道挡板应进预显示簿记: %d", len(inst.prepRows))
	}
	if inst.prepRows[0].ConfigID != "BlockProg001" || inst.prepRows[0].Scale != [3]float32{1.5, 2.5, 0.75} {
		t.Errorf("挡板一缩放: %+v", inst.prepRows[0])
	}
	// 挡板恒 held（不是服务端对象）。
	catalog := s.sceneNPCCatalog(inst.key)
	if !catalog.isHeld(inst.prepRows[0].ObjectID) || !catalog.isHeld(inst.prepRows[1].ObjectID) {
		t.Error("Block* 摆放应恒 held")
	}
	// 行推：每道一行 0x11＋三格缩放 0x13。
	idx365 := uint16(clientdata.MustRecordIndexByName("prep_show_npc_rec"))
	sent := dump()
	if n := countGlobalRecordFrames(sent, 0x11, idx365); n != 2 {
		t.Errorf("应推两行 365: %d", n)
	}
	if n := countGlobalRecordFrames(sent, 0x13, idx365); n != 6 {
		t.Errorf("缩放逐格应 6 帧: %d", n)
	}
	// 开闸＝删首行；再开＝删第二行；第三次空手。
	if s.clonePrepShowShift(inst) == nil || s.clonePrepShowShift(inst) == nil {
		t.Fatal("两道闸都应能开")
	}
	if s.clonePrepShowShift(inst) != nil {
		t.Error("第三道闸应空手")
	}
	if n := countGlobalRecordFrames(dump(), 0x12, idx365); n != 2 {
		t.Errorf("开闸应删两行: %d", n)
	}
}

// TestClonePassRecordsIncrement 通关战绩：首通补 0x11 行（148/149）、值＝1；
// 二通走 0x13 c1 / 对应难度列。
func TestClonePassRecordsIncrement(t *testing.T) {
	s, pl, _ := entryFixture(t)
	dump := entryCapture(t)
	dest, _ := s.cloneSceneDestination("progdun")
	if err := s.cloneEnter(pl, dest, 1, "test"); err != nil {
		t.Fatal(err)
	}
	inst := pl.cloneInst
	if pending := waitSwitchReady(t, s, pl); pending != nil {
		s.reentryReady(pl, pending)
	}
	idx148 := entergen.CloneChallengeRecordIndex()
	idx149 := entergen.ClonePassLevelsRecordIndex()
	catalog := s.sceneNPCCatalog(inst.key)
	for _, boss := range []string{"PBOSS1", "FB1", "FB2"} {
		spawn := progSpawn(t, catalog, boss)
		progKill(s, s.fighterFor(inst.key, spawn))
	}
	if !inst.passed {
		t.Fatal("三关杀完应通关")
	}
	if len(pl.roleState.CloneChallenges) != 1 || pl.roleState.CloneChallenges[0].Count != 1 {
		t.Fatalf("首通 148 应建行 Count=1: %+v", pl.roleState.CloneChallenges)
	}
	if len(pl.roleState.ClonePassLevels) != 1 || pl.roleState.ClonePassLevels[0].Levels[0] != 1 {
		t.Fatalf("首通 149 应建行 档1=1: %+v", pl.roleState.ClonePassLevels)
	}
	// 首通是补行（进场整推没推过——rolestate 空表零帧）。
	if n := entryPlayerRecordFrames(dump(), 0x11, idx148); n != 1 {
		t.Errorf("首通 148 应补 0x11 行: %d", n)
	}
	if n := entryPlayerRecordFrames(dump(), 0x11, idx149); n != 1 {
		t.Errorf("首通 149 应补 0x11 行: %d", n)
	}
	// 离开再进（通关后人还在实例里——先回锚点）。
	if err := s.cloneLeave(pl, "test"); err != nil {
		t.Fatal(err)
	}
	waitSwitchQuiet(t, s, pl)
	// 二进：进场整推这次有两表各 1 行（按增量——离本回锚点的重入簇也整推）。
	before148 := entryPlayerRecordFrames(dump(), 0x11, idx148)
	before149 := entryPlayerRecordFrames(dump(), 0x11, idx149)
	if err := s.cloneEnter(pl, dest, 1, "test"); err != nil {
		t.Fatal(err)
	}
	inst = pl.cloneInst
	if pending := waitSwitchReady(t, s, pl); pending != nil {
		s.reentryReady(pl, pending)
	}
	sent := dump()
	if n := entryPlayerRecordFrames(sent, 0x11, idx148) - before148; n != 1 {
		t.Errorf("二进 148 整推应 1 行: %d", n)
	}
	if n := entryPlayerRecordFrames(sent, 0x11, idx149) - before149; n != 1 {
		t.Errorf("二进 149 整推应 1 行: %d", n)
	}
	catalog = s.sceneNPCCatalog(inst.key)
	for _, boss := range []string{"PBOSS1", "FB1", "FB2"} {
		spawn := progSpawn(t, catalog, boss)
		progKill(s, s.fighterFor(inst.key, spawn))
	}
	if got := entryPlayerRecordFrames(dump(), 0x13, idx148); got != 1 {
		t.Errorf("二通 148 应 0x13 一帧: %d", got)
	}
	if got := entryPlayerRecordFrames(dump(), 0x13, idx149); got != 1 {
		t.Errorf("二通 149 应 0x13 一帧: %d", got)
	}
	if pl.roleState.CloneChallenges[0].Count != 2 {
		t.Errorf("二通 Count 应 2: %d", pl.roleState.CloneChallenges[0].Count)
	}
}

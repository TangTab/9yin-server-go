package fssoloworld

// taskhintclose_test.go 「提示指向的物品被使用 → 推进帮助窗」（m435 [9]）。
// 现行客户端的技能书右键走预览窗分支，开完窗不推进帮助窗；官服靠下一条
// m371 顶掉，本服在物品被使用时发推进帧（itemuse.go / taskhint.go）。

import (
	"bytes"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

const helperNextHex = "1e020002b30100000209000000" // m435 [9]

// bagWireView 背包页 → 线缆视图号（bagViewIDOfWire 的反查）。
var bagWireView = map[int]int32{1: 2, 2: 121, 3: 123, 4: 125}

// helperNextCount 帧里推进帧的条数与首次下标。
func helperNextCount(t *testing.T, frames [][]byte) (n, first int) {
	t.Helper()
	want := mustHex(t, helperNextHex)
	first = -1
	for i, f := range frames {
		if bytes.Equal(f, want) {
			if first < 0 {
				first = i
			}
			n++
		}
	}
	return n, first
}

func TestTaskHelperNextFrameShape(t *testing.T) {
	got, err := entergen.TaskHelperNextFrame()
	if err != nil || !bytes.Equal(got, mustHex(t, helperNextHex)) {
		t.Fatalf("m435 [9] = % x, %v", got, err)
	}
}

// TestUseHintedItemAdvancesHelper 提示指向的书被使用：受理簇尾随推进帧
// （m25 → 行上锁 → State → State → m435 [9]）；读条结束没有别的提示顶过
// 帮助窗，尾段再推进一格兜底（排在 m26 之前）。记账用掉后再用不发。
func TestUseHintedItemAdvancesHelper(t *testing.T) {
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	st.BagItems = []rolestate.BagItem{
		{Slot: 5, ConfigID: "tbook_CS_jh_cqgf03", ItemType: 23, ViewID: 1, Amount: 1, MaxAmount: 1, Seq: 1},
	}
	f.s.npcTaskLocked(f.pl, func() {
		out := f.s.taskFrameSink(f.pl)
		f.s.npcTaskHintEmit(f.pl, out, hintOf("wuxue_help", "tbook_CS_jh_cqgf03"), "步骤 558 ")
		f.s.sendTaskFrames(f.pl, out)
	})
	if n, _ := helperNextCount(t, f.take()); n != 0 {
		t.Fatalf("发提示本身不应带推进帧: %d", n)
	}
	f.s.dispatchCustom(f.pl, useMsg(2, 5, 1))
	accept := f.take()
	if len(accept) != 5 {
		t.Fatalf("受理帧数 %d want 5（官服 4 帧＋推进帧）: % x", len(accept), accept)
	}
	if !bytes.Equal(accept[0], mustHex(t, officialUseFlow)) || !bytes.Equal(accept[1], mustHex(t, officialLock)) {
		t.Errorf("受理簇前两帧应仍是官服 m25 → 行上锁: % x | % x", accept[0], accept[1])
	}
	if n, first := helperNextCount(t, accept); n != 1 || first != 4 {
		t.Fatalf("受理簇应恰在末尾带一帧 m435 [9]: n=%d first=%d", n, first)
	}
	f.finish(t)
	tail := f.take()
	if len(tail) != 13 {
		t.Fatalf("尾段帧数 %d want 13（官服 10 帧＋推进帧＋九阴志笔记行＋m98 860）: % x", len(tail), tail)
	}
	if n, first := helperNextCount(t, tail); n != 1 || first != 0 {
		t.Fatalf("尾段应恰在最前带一帧 m435 [9]（先于同批的学会提示起跑）: n=%d first=%d", n, first)
	}
	if !bytes.Equal(tail[1], mustHex(t, officialFlowEnd)) {
		t.Errorf("推进帧之后应是官服 m26: % x", tail[1])
	}
	// 记账已用掉：再放一本同名的书（先清掉学会的招式，让使用能受理）再
	// 用——没有提示指向它，不发推进帧。
	st.Skills = nil
	st.BagItems = []rolestate.BagItem{
		{Slot: 5, ConfigID: "tbook_CS_jh_cqgf03", ItemType: 23, ViewID: 1, Amount: 1, MaxAmount: 1, Seq: 2},
	}
	f.s.dispatchCustom(f.pl, useMsg(2, 5, 1))
	if n, _ := helperNextCount(t, f.take()); n != 0 {
		t.Fatalf("提示已用掉，再用不应发推进帧: %d", n)
	}
	f.finish(t)
	if n, _ := helperNextCount(t, f.take()); n != 0 {
		t.Fatalf("提示已用掉，尾段不应发推进帧: %d", n)
	}
}

// TestUseItemHelperAdvanceOnlyForPointedItem 用的不是提示指向的那件、或
// 提示已被别的提示顶掉：不发推进帧。
func TestUseItemHelperAdvanceOnlyForPointedItem(t *testing.T) {
	for _, tc := range []struct {
		what  string
		hints []taskHint
		use   string
	}{
		{"用的是另一本书", []taskHint{hintOf("wuxue_help", "tbook_CS_jh_cqgf03")}, "tbook_CS_jh_cqgf02"},
		{"物品提示已被语音提示顶掉", []taskHint{hintOf("wuxue_help", "tbook_CS_jh_cqgf03"), hintOf("voice_xushijia_help", "")}, "tbook_CS_jh_cqgf03"},
		{"发放前提示已顶掉上一件的书", []taskHint{hintOf("wuxue_help", "tbook_CS_jh_cqgf03"), hintOf("add_item_yu_helper", "")}, "tbook_CS_jh_cqgf03"},
	} {
		f := newItemUseFixture(t)
		st := &f.pl.roleState
		st.BagItems = []rolestate.BagItem{
			{Slot: 5, ConfigID: tc.use, ItemType: 23, ViewID: 1, Amount: 1, MaxAmount: 1, Seq: 1},
		}
		f.s.npcTaskLocked(f.pl, func() {
			out := f.s.taskFrameSink(f.pl)
			for _, hint := range tc.hints {
				f.s.npcTaskHintEmit(f.pl, out, hint, "测试")
			}
			f.s.sendTaskFrames(f.pl, out)
		})
		f.take()
		f.s.dispatchCustom(f.pl, useMsg(2, 5, 1))
		accept := f.take()
		if len(accept) != 4 {
			t.Fatalf("%s：受理帧数 %d want 4（不发推进帧）: % x", tc.what, len(accept), accept)
		}
		f.finish(t)
		if n, _ := helperNextCount(t, f.take()); n != 0 {
			t.Fatalf("%s：尾段不应发推进帧: %d", tc.what, n)
		}
	}
}

// TestUseItemHelperAdvanceStopsWhenHintReplaced 读条期间来了别的提示（顶掉了
// 帮助窗）：读条结束不再补推进，免得把新提示推进一格。
func TestUseItemHelperAdvanceStopsWhenHintReplaced(t *testing.T) {
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	st.BagItems = []rolestate.BagItem{
		{Slot: 5, ConfigID: "tbook_CS_jh_cqgf03", ItemType: 23, ViewID: 1, Amount: 1, MaxAmount: 1, Seq: 1},
	}
	f.s.npcTaskLocked(f.pl, func() {
		out := f.s.taskFrameSink(f.pl)
		f.s.npcTaskHintEmit(f.pl, out, hintOf("wuxue_help", "tbook_CS_jh_cqgf03"), "步骤 558 ")
		f.s.sendTaskFrames(f.pl, out)
	})
	f.take()
	f.s.dispatchCustom(f.pl, useMsg(2, 5, 1))
	if n, _ := helperNextCount(t, f.take()); n != 1 {
		t.Fatalf("受理簇应带一帧推进: %d", n)
	}
	// 读条中玩家点了 NPC、下一步提示到了。
	f.s.npcTaskLocked(f.pl, func() {
		out := f.s.taskFrameSink(f.pl)
		f.s.npcTaskHintEmit(f.pl, out, hintOf("wuxue_help", "tbook_CS_jh_cqgf02"), "步骤 559 ")
		f.s.sendTaskFrames(f.pl, out)
	})
	f.take()
	f.finish(t)
	tail := f.take()
	if n, _ := helperNextCount(t, tail); n != 0 || !bytes.Equal(tail[0], mustHex(t, officialFlowEnd)) {
		t.Fatalf("读条期间有新提示时尾段不应补推进帧（应直接 m26）: n=%d first=% x", n, tail[0])
	}
}

// TestGuideStepItemHintDrivesHelperAdvance 走真实任务链：1347 步骤 558 发书
// 出提示 → 用这本书 → 受理簇带推进帧；步骤 561 的语音提示（非物品提示）
// 出过之后，再用之前剩下的书不发。
func TestGuideStepItemHintDrivesHelperAdvance(t *testing.T) {
	s := newNpcTestServer(t)
	catalog := s.npcTaskCatalogOf()
	if catalog == nil {
		t.Fatal("任务目录缺席")
	}
	if _, ok := s.itemCatalogOf().Definition("tbook_CS_jh_cqgf03"); !ok {
		t.Skip("物品目录缺席 tbook_CS_jh_cqgf03")
	}
	taskTestNoTimers(t)
	pl := newTaskTestPlayer(t, 28)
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
	s.acceptNPCTask(pl, 1340, "进场")
	stepDone(1340)
	stepDone(1347) // 558：发 tbook_CS_jh_cqgf03 → wuxue_help
	pl.itemHintMu.Lock()
	hinted := pl.itemHint
	pl.itemHintMu.Unlock()
	if hinted != "tbook_CS_jh_cqgf03" {
		t.Fatalf("步骤 558 后帮助窗应指向发的书: %q", hinted)
	}
	var view, slot int32 = -1, -1
	for _, item := range pl.roleState.BagItems {
		if item.ConfigID == "tbook_CS_jh_cqgf03" {
			view, slot = bagWireView[item.ViewID], int32(item.Slot)
		}
	}
	if view < 0 {
		t.Fatalf("背包里没有发的书: %+v", pl.roleState.BagItems)
	}
	*frames = nil
	s.dispatchCustom(pl, useMsg(view, slot, 1))
	if n, _ := helperNextCount(t, *frames); n != 1 {
		t.Fatalf("照提示用书，受理簇应带一帧推进: %d\n%s", n, dumpHex(*frames))
	}
	pl.itemHintMu.Lock()
	hinted = pl.itemHint
	pl.itemHintMu.Unlock()
	if hinted != "" {
		t.Fatalf("用掉后记账应清空: %q", hinted)
	}
}

func dumpHex(frames [][]byte) string {
	var out []byte
	for _, f := range frames {
		out = append(out, []byte("\n  ")...)
		out = append(out, []byte(hexEncode(f))...)
	}
	return string(out)
}

func hexEncode(b []byte) string {
	const digits = "0123456789abcdef"
	out := make([]byte, 0, len(b)*3)
	for i, x := range b {
		if i > 0 {
			out = append(out, ' ')
		}
		out = append(out, digits[x>>4], digits[x&0x0f])
	}
	return string(out)
}

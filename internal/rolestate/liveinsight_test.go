package rolestate

// liveinsight_test.go 通用历练（顿悟）落槽规则＝官服抓包重放。样本取自五份官服
// PCFR 共 31 发（tmp/attraudit/cap 与 go2 部署根 资料\ 的 pcapng，转储
// tools/pcapdump，解码工具 tmp/livepoint/grooves.py）：每发顿悟是「0x10
// LiveGroove_N +1000 → m1 [1,"30516",1] → m24 huodelilian」，只改一个槽。这里
// 按发顿悟前的五槽余额逐发重放（30 发；建号-05-轻功那一发的形状同完整引导-女
// 第 1 发，另见 fssoloworld/trigger_insight_test.go），断言落槽下标与入账毫数。

import "testing"

// insightStep 一发顿悟：grooves 是发之前的一至五级槽余额（下标 1..5），want 是
// 官服实际落的槽。
type insightStep struct {
	grooves [6]int32
	want    int
}

// insightReplay 逐发重放：每发先把五槽摆成抓包里的余额，再发 1 点顿悟。
func insightReplay(t *testing.T, name string, steps []insightStep) {
	t.Helper()
	s := &RoleState{}
	for i, step := range steps {
		s.LiveGrooves = step.grooves
		before := s.LiveGrooves
		groove, added := s.AddLiveInsight(1)
		if groove != step.want || added != 1000 {
			t.Fatalf("%s 第 %d 发落槽 %d（入 %d 毫），want 槽 %d（1000 毫）", name, i+1, groove, added, step.want)
		}
		for n := 1; n <= 5; n++ {
			want := before[n]
			if n == groove {
				want += 1000
			}
			if s.LiveGrooves[n] != want {
				t.Fatalf("%s 第 %d 发：槽 %d = %d, want %d（顿悟只该改落槽）", name, i+1, n, s.LiveGrooves[n], want)
			}
		}
	}
}

// TestAddLiveInsightGuideCapture 初始账号登陆-完整引导-女（端口 8032，923 秒）：
// 新号进场时五级已有 1 点（「初来此地」顿悟 30507），头四发依次补四 / 三 / 二 / 一级的
// 空槽；全非空后五级 15.2 点仍进五级，五级 62.4 点改入四级。
func TestAddLiveInsightGuideCapture(t *testing.T) {
	insightReplay(t, "完整引导-女", []insightStep{
		{[6]int32{0, 0, 0, 0, 0, 6000}, 4},               // 122.088
		{[6]int32{0, 0, 0, 0, 900, 5800}, 3},             // 130.284
		{[6]int32{0, 0, 0, 950, 5800, 15600}, 2},         // 262.874
		{[6]int32{0, 0, 5980, 5900, 5700, 15400}, 1},     // 422.749
		{[6]int32{0, 990, 5960, 5850, 5600, 15200}, 5},   // 456.668 五级未积压
		{[6]int32{0, 5950, 5880, 5650, 15200, 62400}, 4}, // 903.427 五级积压 → 四级
	})
}

// TestAddLiveInsightSkipCapture 跳过引导两份（建号-04 36.088 / 跳过引导-男
// 77.731）：跳过簇发完五档历练后五槽全非空，五级 32.8 / 33 点仍进五级。
func TestAddLiveInsightSkipCapture(t *testing.T) {
	insightReplay(t, "建号-04", []insightStep{{[6]int32{0, 5000, 5000, 10000, 15000, 32800}, 5}})
	insightReplay(t, "跳过引导-男", []insightStep{{[6]int32{0, 5000, 5000, 10000, 15000, 33000}, 5}})
}

// TestAddLiveInsightLongCapture 任务-入门3-跳过战斗引导（559 秒）：前四发仍是
// 四 → 三 → 二 → 一；之后五级 306 点积压，连发十发全进四级（四级从 0.6 点涨到
// 10.5 点都不改道——按余额找最小槽 / 按发数轮转都对不上）。
func TestAddLiveInsightLongCapture(t *testing.T) {
	// 476.541 之后十发连发时的固定部分：一 / 二级各 1 点、三级 0.85 点、五级积压 306 点。
	top := [6]int32{0, 0, 1000, 850, 0, 306579}
	steps := []insightStep{
		{[6]int32{0, 0, 0, 0, 0, 95719}, 4},         // 109.020
		{[6]int32{0, 0, 0, 0, 900, 95179}, 3},       // 204.949
		{[6]int32{0, 0, 0, 850, 600, 106579}, 2},    // 464.196
		{[6]int32{0, 0, 1000, 850, 600, 106579}, 1}, // 476.541
	}
	for i, g4 := range []int32{600, 1600, 2600, 3600, 4600, 5600, 6500, 7500, 8500, 9500} {
		grooves := top
		grooves[1], grooves[4] = 1000, g4
		if i >= 6 { // 519.935 的转化步之后：一 / 二 / 三级与五级各扣了一步
			grooves[1], grooves[2], grooves[3], grooves[5] = 990, 980, 800, 306379
		}
		steps = append(steps, insightStep{grooves, 4})
	}
	insightReplay(t, "任务-入门3", steps)
}

// TestAddLiveInsightTaskIntroCapture 任务-入门（2310 秒）：同一个四 → 三 → 二 →
// 一，全非空后五级 65 点积压，四发全进四级（四级每步转化 100 → 125 毫，是这份
// 抓包中途转化加成变了；五级余额取约值）。
func TestAddLiveInsightTaskIntroCapture(t *testing.T) {
	insightReplay(t, "任务-入门", []insightStep{
		{[6]int32{0, 0, 0, 0, 0, 62492}, 4},          // 542.119
		{[6]int32{0, 0, 0, 0, 600, 61692}, 3},        // 895.592
		{[6]int32{0, 0, 0, 950, 500, 63492}, 2},      // 1000.941
		{[6]int32{0, 0, 980, 900, 400, 65292}, 1},    // 1113.784
		{[6]int32{0, 1000, 980, 900, 400, 65292}, 4}, // 1116.915
		{[6]int32{0, 968, 915, 738, 1075, 66642}, 4}, // 1467.644
		{[6]int32{0, 968, 915, 738, 1950, 66417}, 4}, // 1470.203
		{[6]int32{0, 968, 915, 738, 2825, 66192}, 4}, // 1573.111
	})
}

// TestAddLiveInsightBacklogLine 积压线的两端（官服样本只能夹在 33～62 点之间），
// 以及都积压 / 全满 / 多点 / 坏参数。
func TestAddLiveInsightBacklogLine(t *testing.T) {
	s := &RoleState{LiveGrooves: [6]int32{0, 1000, 1000, 1000, 1000, InsightBacklogMillis - 1}}
	if groove, _ := s.AddLiveInsight(1); groove != 5 {
		t.Fatalf("五级差 1 毫到积压线应仍进五级: %d", groove)
	}
	s.LiveGrooves[5] = InsightBacklogMillis
	if groove, _ := s.AddLiveInsight(1); groove != 4 {
		t.Fatalf("五级到积压线应顺延四级: %d", groove)
	}
	// 都积压（五槽都 ≥ 线）：五 → 一 第一个未满槽。
	s.LiveGrooves = [6]int32{0, InsightBacklogMillis, InsightBacklogMillis, InsightBacklogMillis, InsightBacklogMillis, LiveGrooveCap}
	if groove, added := s.AddLiveInsight(1); groove != 4 || added != 1000 {
		t.Fatalf("都积压应落五 → 一 第一个未满槽: %d/%d", groove, added)
	}
	// 全满不入。
	s.LiveGrooves = [6]int32{0, LiveGrooveCap, LiveGrooveCap, LiveGrooveCap, LiveGrooveCap, LiveGrooveCap}
	if groove, added := s.AddLiveInsight(1); groove != 0 || added != 0 || s.HasLiveSpace() {
		t.Fatalf("全满不应入: %d/%d", groove, added)
	}
	// 多点：只落选中的槽，装不下的余量先往低档顺延；单次上限 999 点；非正不入。
	s.LiveGrooves = [6]int32{}
	if groove, added := s.AddLiveInsight(1000); groove != 5 || added != 999_000 {
		t.Fatalf("单次上限 999 点: %d/%d", groove, added)
	}
	// 空槽优先于「五级快满」：五级只差 2000 毫、四级空 → 仍进四级（官服新号进新场景那一发同形）。
	s.LiveGrooves = [6]int32{0, 0, 0, 0, 0, LiveGrooveCap - 2000}
	if groove, added := s.AddLiveInsight(5); groove != 4 || added != 5000 || s.LiveGrooves[4] != 5000 || s.LiveGrooves[5] != LiveGrooveCap-2000 {
		t.Fatalf("空槽应优先于快满的五级: %d/%d grooves=%v", groove, added, s.LiveGrooves)
	}
	// 选中槽装不下的余量先往低档：都积压时选中五级（只差 2000 毫），余 3000 进四级。
	s.LiveGrooves = [6]int32{0, InsightBacklogMillis, InsightBacklogMillis, InsightBacklogMillis, InsightBacklogMillis, LiveGrooveCap - 2000}
	if groove, added := s.AddLiveInsight(5); groove != 5 || added != 5000 || s.LiveGrooves[5] != LiveGrooveCap || s.LiveGrooves[4] != InsightBacklogMillis+3000 {
		t.Fatalf("选中槽装不下的余量应往低档顺延: %d/%d grooves=%v", groove, added, s.LiveGrooves)
	}
	// 选槽时跳过的积压五级不回头：五级积压 60 点、四级 0.8 点（未积压）选中四级，四级装满后
	// 余量进三级（同是积压槽、有空间），五级保持不动。
	s.LiveGrooves = [6]int32{0, InsightBacklogMillis, InsightBacklogMillis, InsightBacklogMillis, 800, 60_000}
	if groove, added := s.AddLiveInsight(999); groove != 4 || added != 999_000 ||
		s.LiveGrooves[4] != LiveGrooveCap || s.LiveGrooves[3] != InsightBacklogMillis+800 || s.LiveGrooves[5] != 60_000 {
		t.Fatalf("余量不该回头进被跳过的积压五级: %d/%d grooves=%v", groove, added, s.LiveGrooves)
	}
	// 低档也放不下才放高档：选中三级（只差 500），二 / 一级各收 500 后满了，余 3500 丢弃。
	s.LiveGrooves = [6]int32{0, LiveGrooveCap - 500, LiveGrooveCap - 500, LiveGrooveCap - 500, LiveGrooveCap, LiveGrooveCap}
	if groove, added := s.AddLiveInsight(5); groove != 3 || added != 1500 || s.LiveGrooves[3] != LiveGrooveCap || s.LiveGrooves[1] != LiveGrooveCap {
		t.Fatalf("余量先往低档、放不下丢弃: %d/%d grooves=%v", groove, added, s.LiveGrooves)
	}
	s.LiveGrooves = [6]int32{}
	for _, bad := range []int32{0, -3} {
		if groove, added := s.AddLiveInsight(bad); groove != 0 || added != 0 {
			t.Fatalf("%d 点不应入: %d/%d", bad, groove, added)
		}
	}
	// 空槽优先于「未积压」：五级只有 1 点（新号进第一个场景那一发「初来此地」）、四级空 →
	// 下一发进四级。
	s.LiveGrooves = [6]int32{5: 1000}
	if groove, _ := s.AddLiveInsight(1); groove != 4 {
		t.Fatalf("空槽应优先于未积压的五级: %d", groove)
	}
}

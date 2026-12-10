package fssoloworld

// jiuyinzhi_test.go 九阴志（jiuyinzhi.go）：770 各子令的应答帧、阶段策略、770/6 的官服
// 应答形（416/6 ＋ 每次进场第一次才有 419）、GM。

import (
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/jyzdata"
)

// jyzReset 阶段回到没设（缺省 4：前三章已完成、四内进行中），env 清掉；用例结束还原。
func jyzReset(t *testing.T) {
	t.Helper()
	t.Setenv(jyzStageEnv, "")
	jyzMu.Lock()
	savedStage, savedActive := jyzStage, jyzActive
	jyzStage, jyzActive = 0, -1
	jyzMu.Unlock()
	t.Cleanup(func() {
		jyzMu.Lock()
		jyzStage, jyzActive = savedStage, savedActive
		jyzMu.Unlock()
	})
}

// jyzFixture 内建八章的章节表（阶段见 jyzReset）。
func jyzFixture(t *testing.T) (*Server, *Player, *[][]byte) {
	t.Helper()
	jyzdata.Override(jyzdata.Builtin())
	t.Cleanup(jyzdata.ResetCache)
	jyzReset(t)
	s := newNpcTestServer(t)
	pl := newTaskTestPlayer(t, 51)
	return s, pl, captureFrames(t)
}

// jyzAsk 模拟客户端 C2S 770 [770, 玩家名, 子令, 参数…]（官服名字位是空串），返回应答的
// 自定义消息摘要。
func jyzAsk(t *testing.T, s *Server, pl *Player, out *[][]byte, sub int, args ...interface{}) []string {
	t.Helper()
	vals := []entergen.CustomInboundValue{customStr(""), customInt(int32(sub))}
	for _, v := range args {
		switch x := v.(type) {
		case int:
			vals = append(vals, customInt(int32(x)))
		case string:
			vals = append(vals, customStr(x))
		}
	}
	s.handleJiuYinzhiQuery(pl, customMsg(770, vals...))
	return jyzLines(t, out)
}

const jyzDomainLine = `m416 "DomainJiuYinZhi" `

// 打开流程（缺省阶段 4）：章节数 → 逐章取键干与状态 → 详情 → 查阶段。
func TestJiuYinZhiOpenFlow(t *testing.T) {
	s, pl, out := jyzFixture(t)
	// 三章已完成＋四内进行中 → 章节数 4。
	if got := jyzAsk(t, s, pl, out, 1); len(got) != 1 || got[0] != jyzDomainLine+"2 4" {
		t.Fatalf("打开 = %q, want 章节数 4", got)
	}
	for _, tc := range []struct {
		index int
		res   string
		state int
	}{
		{0, "sow_chapter_1", 2}, {2, "sow_chapter_3", 2}, {3, "sow_chapter_4", 1},
	} {
		want := jyzDomainLine + "3 " + itoa(tc.index) + ` "` + tc.res + `" ` + itoa(tc.state)
		if got := jyzAsk(t, s, pl, out, 2, tc.index); len(got) != 1 || got[0] != want {
			t.Fatalf("取第 %d 章 = %q, want %q", tc.index, got, want)
		}
	}
	// 已完成的章（第一章 3 个事件条目）：当前全 1。分号串带尾分号：客户端
	// parseEventString 把「段数 − 1」当有效条数。
	want := jyzDomainLine + `4 0 "0,1,2" 4 "1;1;1;" "1;1;1;" "1;1;1;" "0;0;0;" "" "0;0;0;"`
	if got := jyzAsk(t, s, pl, out, 3, 0); len(got) != 1 || got[0] != want {
		t.Fatalf("第一章详情 = %q, want %q", got, want)
	}
	// 进行中的章（第四章 6 个事件条目）：必要 / 上限各 1、当前全 0。
	want = jyzDomainLine + `4 3 "0,1,2,3,4,5" 5 "1;1;1;1;1;1;" "1;1;1;1;1;1;" "0;0;0;0;0;0;" "0;0;0;0;0;0;" "" "0;0;0;0;0;0;"`
	if got := jyzAsk(t, s, pl, out, 3, 3); len(got) != 1 || got[0] != want {
		t.Fatalf("第四章详情 = %q, want %q", got, want)
	}
	// 没开启的章（第五章起）/ 越界：不回。
	for _, index := range []int{4, 8} {
		if got := jyzAsk(t, s, pl, out, 2, index); len(got) != 0 {
			t.Fatalf("第 %d 章不该回: %q", index, got)
		}
	}
	// 查阶段（官服形）：416/6 ＋ 本次进场第一次才有 419。
	if got := jyzAsk(t, s, pl, out, 6); len(got) != 2 || got[0] != jyzDomainLine+"6" || got[1] != "m419 4" {
		t.Fatalf("查阶段 = %q, want 416/6 ＋ m419 4", got)
	}
	if got := jyzAsk(t, s, pl, out, 6); len(got) != 1 || got[0] != jyzDomainLine+"6" {
		t.Fatalf("重查阶段 = %q, want 只回 416/6", got)
	}
}

// 阶段策略：阶段 s 时前 s−1 章已完成，第 s 章进行中（active＝s）或未开启，再往后不下发。
func TestJiuYinZhiStagePolicy(t *testing.T) {
	s, pl, out := jyzFixture(t)
	set := func(stage, active int32) {
		jyzMu.Lock()
		jyzStage, jyzActive = stage, active
		jyzMu.Unlock()
	}
	// 起步值 env NINEYIN_JYZ_STAGE：没设 GM 时按它；非法回缺省 4。
	t.Setenv(jyzStageEnv, "6")
	if got := jyzAsk(t, s, pl, out, 1); len(got) != 1 || got[0] != jyzDomainLine+"2 6" {
		t.Fatalf("env 6：章节数 = %q, want 6", got)
	}
	t.Setenv(jyzStageEnv, "bogus")
	if got := jyzAsk(t, s, pl, out, 1); len(got) != 1 || got[0] != jyzDomainLine+"2 4" {
		t.Fatalf("env 非法：章节数 = %q, want 4", got)
	}
	set(3, 3) // 第二章已完成，第三章进行中
	if got := jyzAsk(t, s, pl, out, 1); len(got) != 1 || got[0] != jyzDomainLine+"2 3" {
		t.Fatalf("阶段 3 进行中：章节数 = %q, want 3", got)
	}
	for _, tc := range []struct{ index, state int }{{0, 2}, {1, 2}, {2, 1}} {
		if got := jyzAsk(t, s, pl, out, 2, tc.index); len(got) != 1 || !strings.HasSuffix(got[0], " "+itoa(tc.state)) {
			t.Fatalf("阶段 3 进行中：第 %d 章 = %q, want 状态 %d", tc.index, got, tc.state)
		}
	}
	// 进行中那章（7 个事件条目）：必要 / 上限各 1、当前全 0（没完成）、率先门派 / 依赖全 0，
	// 都带尾分号。
	if got := jyzAsk(t, s, pl, out, 3, 2); len(got) != 1 || got[0] != jyzDomainLine+
		`4 2 "0,1,2,3,4,5,6" 3 "1;1;1;1;1;1;1;" "1;1;1;1;1;1;1;" "0;0;0;0;0;0;0;" "0;0;0;0;0;0;0;" "" "0;0;0;0;0;0;0;"` {
		t.Fatalf("进行中那章的详情 = %q", got)
	}
	if got := jyzAsk(t, s, pl, out, 2, 3); len(got) != 0 {
		t.Fatalf("没开启的章不该下发: %q", got)
	}
	set(3, 0) // 第三章没开启：只下发前两章
	if got := jyzAsk(t, s, pl, out, 1); len(got) != 1 || got[0] != jyzDomainLine+"2 2" {
		t.Fatalf("阶段 3 没开启下一章：章节数 = %q, want 2", got)
	}
	set(3, 2) // active 只认 0 或等于阶段：别的值当没进行中的章
	if got := jyzAsk(t, s, pl, out, 1); len(got) != 1 || got[0] != jyzDomainLine+"2 2" {
		t.Fatalf("active 不等于阶段：章节数 = %q, want 2", got)
	}
	// 全部完成（章数 + 1）：八章都下发；419 夹到宝箱表末档 6，不然新宝箱格全锁。
	set(9, -1)
	if got := jyzAsk(t, s, pl, out, 1); len(got) != 1 || got[0] != jyzDomainLine+"2 8" {
		t.Fatalf("全部完成：章节数 = %q, want 8", got)
	}
	if got := jyzAsk(t, s, pl, out, 6); len(got) != 2 || got[1] != "m419 6" {
		t.Fatalf("全部完成的 419 = %q, want 夹到 6", got)
	}
	set(99, 0) // 超过章数 + 1 夹回去
	if got := jyzAsk(t, s, pl, out, 1); len(got) != 1 || got[0] != jyzDomainLine+"2 8" {
		t.Fatalf("阶段越界：章节数 = %q, want 8", got)
	}
}

// 官服应答形：登录 / 切图不主动推；每次进场后第一次 770/6 回 416/6 ＋ 419，之后重查只回
// 416/6；阶段变了下次查询把新阶段发出去。
func TestJiuYinZhiStepQuery(t *testing.T) {
	s, pl, out := jyzFixture(t)
	jyzEnterReset(pl)
	if lines := jyzLines(t, out); len(lines) != 0 {
		t.Fatalf("进场不该主动推阶段: %q", lines)
	}
	query := func() []string { return jyzAsk(t, s, pl, out, 6) }
	if got := query(); len(got) != 2 || got[0] != jyzDomainLine+"6" || got[1] != "m419 4" {
		t.Fatalf("第一次查 = %q, want 416/6 ＋ m419 4", got)
	}
	if got := query(); len(got) != 1 || got[0] != jyzDomainLine+"6" {
		t.Fatalf("同一次进场重查 = %q, want 只回 416/6", got)
	}
	jyzEnterReset(pl) // 退到选角再进 / 切图重入
	if got := query(); len(got) != 2 || got[1] != "m419 4" {
		t.Fatalf("重新进场后第一次查 = %q, want 416/6 ＋ m419 4", got)
	}
	jyzMu.Lock()
	jyzStage = 5
	jyzMu.Unlock()
	if got := query(); len(got) != 2 || got[1] != "m419 5" {
		t.Fatalf("阶段变了之后查 = %q, want 416/6 ＋ m419 5", got)
	}
	if got := query(); len(got) != 1 {
		t.Fatalf("阶段没再变时重查 = %q, want 只回 416/6", got)
	}
}

// 领奖子令：只留痕不回帧。
func TestJiuYinZhiAwardSilent(t *testing.T) {
	s, pl, out := jyzFixture(t)
	if got := jyzAsk(t, s, pl, out, 7, "award_1"); len(got) != 0 {
		t.Fatalf("领奖不该回帧: %q", got)
	}
}

func TestJiuYinZhiGM(t *testing.T) {
	jyzdata.Override(jyzdata.Builtin())
	t.Cleanup(jyzdata.ResetCache)
	jyzReset(t)
	_, _, out, gm := newGmDebugFixture(t)
	status := gm("jyz", "acct")
	for _, want := range []string{"目录 8 章", "下发 4 章", "阶段 4（设 0，env 未设，419 发 4）", "进行中章 4（设 -1）"} {
		if !strings.Contains(status, want) {
			t.Fatalf("status = %q, want %q", status, want)
		}
	}
	if got := jyzLines(t, out); len(got) != 0 {
		t.Fatalf("status 不该发帧: %q", got)
	}
	if out2 := gm("jyz", "acct", "stage", "5"); !strings.Contains(out2, "阶段 5（设 5，env 未设，419 发 5）") ||
		!strings.Contains(out2, "下发 5 章") {
		t.Fatalf("stage 5 = %q", out2)
	}
	if got := jyzLines(t, out); len(got) != 1 || got[0] != "m419 5" {
		t.Fatalf("设阶段应重推 419: %q", got)
	}
	// 阶段 7 超过宝箱表末档：416 章节按 7 走（六章完成＋第七章进行中），419 夹到 6。
	if out7 := gm("jyz", "acct", "stage", "7"); !strings.Contains(out7, "阶段 7（设 7，env 未设，419 发 6）") ||
		!strings.Contains(out7, "下发 7 章") {
		t.Fatalf("stage 7 = %q", out7)
	}
	if got := jyzLines(t, out); len(got) != 1 || got[0] != "m419 6" {
		t.Fatalf("阶段 7 的 419 应夹到 6: %q", got)
	}
	if out0 := gm("jyz", "acct", "active", "0"); !strings.Contains(out0, "进行中章 0（设 0）") ||
		!strings.Contains(out0, "下发 6 章") {
		t.Fatalf("active 0 = %q", out0)
	}
	if out3 := gm("jyz", "acct", "active", "7"); !strings.Contains(out3, "进行中章 7（设 7）") ||
		!strings.Contains(out3, "下发 7 章") {
		t.Fatalf("active 7 = %q", out3)
	}
	if out4 := gm("jyz", "acct", "active", "-1"); !strings.Contains(out4, "进行中章 7（设 -1）") {
		t.Fatalf("active -1 = %q", out4)
	}
	if outBack := gm("jyz", "acct", "stage", "0"); !strings.Contains(outBack, "阶段 4（设 0，env 未设，419 发 4）") {
		t.Fatalf("stage 0 应回缺省: %q", outBack)
	}
	if got := jyzLines(t, out); len(got) != 1 || got[0] != "m419 4" {
		t.Fatalf("回到缺省应重推 419: %q", got)
	}
	if out4 := gm("jyz", "acct", "bogus", "1"); !strings.Contains(out4, "usage") {
		t.Fatalf("未知子动作 = %q", out4)
	}
	if bad := gm("jyz", "acct", "stage", "x"); !strings.Contains(bad, "不是整数") {
		t.Fatalf("非整数 = %q", bad)
	}
}

// jyzLines 自定义消息摘要。
func jyzLines(t *testing.T, out *[][]byte) []string {
	t.Helper()
	var lines []string
	for _, frame := range *out {
		if len(frame) > 0 && frame[0] == 0x1E {
			lines = append(lines, taskMessageLine(t, frame))
		}
	}
	*out = nil
	return lines
}

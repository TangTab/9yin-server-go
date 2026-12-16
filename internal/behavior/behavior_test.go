package behavior

import (
	"testing"
	"time"
)

// t0 夹具时刻：时钟全由测试给，不用 sleep。
var t0 = time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)

// countNode 计数叶：按脚本依次返回；记 Tick 与 Halt 次数。
type countNode struct {
	script []Status
	calls  int
	halts  int
}

func (c *countNode) Tick(_ *Tree[struct{}], _ struct{}) Status {
	st := c.script[min(c.calls, len(c.script)-1)]
	c.calls++
	return st
}

func (c *countNode) Halt(*Tree[struct{}], struct{}) { c.halts++ }

// yes 读 *v 的条件叶。
func yes(v *bool) Node[struct{}] {
	return If[struct{}](func(struct{}) bool { return *v })
}

// TestSequenceRechecksEarlierGuards 12-07 的坑：第二个子节点在跑期间，第一个子节点
// （条件）每拍都重走；条件一翻，在跑的当拍让位。
func TestSequenceRechecksEarlierGuards(t *testing.T) {
	guard := true
	conds := 0
	slow := &countNode{script: []Status{Running}}
	tree := New(Seq[struct{}](
		If[struct{}](func(struct{}) bool { conds++; return guard }),
		slow,
	))
	for i := range 2 {
		if got := tree.Tick(struct{}{}, t0.Add(time.Duration(i)*time.Second)); got != Running {
			t.Fatalf("第 %d 拍应 Running，得到 %v", i+1, got)
		}
	}
	if conds != 2 {
		t.Fatalf("在跑期间前面的条件应每拍复检（走了 %d 次）", conds)
	}
	guard = false
	if got := tree.Tick(struct{}{}, t0.Add(2*time.Second)); got != Failure {
		t.Fatalf("条件翻了应 Failure，得到 %v", got)
	}
	if slow.halts != 1 {
		t.Fatalf("让位的动作应收一次 Halt（%d）", slow.halts)
	}
}

// TestSelectorPreemptionHaltsRunningBranch 前面的分支还不成立：在跑的接着跑、不收；
// 一成立：在跑的分支当拍收一次 Halt，之后不再 Tick、不再收。
func TestSelectorPreemptionHaltsRunningBranch(t *testing.T) {
	takeover := false
	slow := &countNode{script: []Status{Running}}
	tree := New(Sel[struct{}](yes(&takeover), slow))
	tree.Tick(struct{}{}, t0)
	if got := tree.Tick(struct{}{}, t0.Add(time.Second)); got != Running {
		t.Fatalf("前面的分支还不成立，应接着 Running，得到 %v", got)
	}
	if slow.calls != 2 || slow.halts != 0 {
		t.Fatalf("接着在跑不该收（calls=%d halts=%d）", slow.calls, slow.halts)
	}
	takeover = true
	if got := tree.Tick(struct{}{}, t0.Add(2*time.Second)); got != Success {
		t.Fatalf("前面的分支成立应 Success，得到 %v", got)
	}
	if slow.halts != 1 {
		t.Fatalf("在跑的分支应让位、收一次 Halt（%d）", slow.halts)
	}
	tree.Tick(struct{}{}, t0.Add(3*time.Second))
	if slow.calls != 2 || slow.halts != 1 {
		t.Fatalf("让位后不再 Tick、不再收（calls=%d halts=%d）", slow.calls, slow.halts)
	}
}

// TestHaltsGoDownTheChain 让位经组合节点往下传：嵌着的在跑叶子收得到，且只收一次；
// 回到它那一支时从头重走，叶子接着在跑。
func TestHaltsGoDownTheChain(t *testing.T) {
	takeover, always := false, true
	slow := &countNode{script: []Status{Running}}
	tree := New(Sel[struct{}](yes(&takeover), Seq[struct{}](yes(&always), slow)))
	if got := tree.Tick(struct{}{}, t0); got != Running {
		t.Fatalf("首拍应 Running，得到 %v", got)
	}
	takeover = true
	tree.Tick(struct{}{}, t0.Add(time.Second))
	if slow.halts != 1 {
		t.Fatalf("嵌在 Seq 里的在跑叶子应收到一次 Halt（%d）", slow.halts)
	}
	takeover = false
	if got := tree.Tick(struct{}{}, t0.Add(2*time.Second)); got != Running {
		t.Fatalf("回到它那一支应接着 Running，得到 %v", got)
	}
	if slow.calls != 2 || slow.halts != 1 {
		t.Fatalf("接着在跑不该再收（calls=%d halts=%d）", slow.calls, slow.halts)
	}

	// 反过来：Seq 前面的条件翻了，在跑的 Sel 经 Halt 收掉自己的在跑叶子。
	guard := true
	slow2 := &countNode{script: []Status{Running}}
	sure := Do[struct{}](func(struct{}) Status { return Success })
	tree2 := New(Seq[struct{}](yes(&guard), Sel[struct{}](slow2, sure)))
	tree2.Tick(struct{}{}, t0)
	guard = false
	if got := tree2.Tick(struct{}{}, t0.Add(time.Second)); got != Failure {
		t.Fatalf("条件翻了应 Failure，得到 %v", got)
	}
	if slow2.halts != 1 {
		t.Fatalf("嵌在 Sel 里的在跑叶子应收到一次 Halt（%d）", slow2.halts)
	}
}

// TestSequencePreemptsRunningSibling Seq 里在跑的子节点被前面的兄弟抢走：兄弟转
// Running、或兄弟 Failure，各收一次。
func TestSequencePreemptsRunningSibling(t *testing.T) {
	slow := &countNode{script: []Status{Running}}
	tree := New(Seq[struct{}](&countNode{script: []Status{Success, Running}}, slow))
	tree.Tick(struct{}{}, t0)
	if got := tree.Tick(struct{}{}, t0.Add(time.Second)); got != Running {
		t.Fatalf("前面的兄弟转 Running 应 Running，得到 %v", got)
	}
	if slow.halts != 1 {
		t.Fatalf("后面的在跑子节点应让位、收一次 Halt（%d）", slow.halts)
	}

	slow2 := &countNode{script: []Status{Running}}
	tree2 := New(Seq[struct{}](&countNode{script: []Status{Success, Failure}}, slow2))
	tree2.Tick(struct{}{}, t0)
	if got := tree2.Tick(struct{}{}, t0.Add(time.Second)); got != Failure {
		t.Fatalf("前面的兄弟 Failure 应 Failure，得到 %v", got)
	}
	if slow2.halts != 1 {
		t.Fatalf("后面的在跑子节点应让位、收一次 Halt（%d）", slow2.halts)
	}
}

// TestCooldownAndEveryUseHostClock 装饰器只看宿主给的 now；间隔内不 Tick 子节点。
func TestCooldownAndEveryUseHostClock(t *testing.T) {
	leaf := &countNode{script: []Status{Success}}
	cool := New(Cool[struct{}](50*time.Millisecond, leaf))
	if got := cool.Tick(struct{}{}, t0); got != Success {
		t.Fatalf("首次应放行，得到 %v", got)
	}
	if got := cool.Tick(struct{}{}, t0.Add(49*time.Millisecond)); got != Failure {
		t.Fatalf("冷却期内应 Failure，得到 %v", got)
	}
	if leaf.calls != 1 {
		t.Fatalf("冷却期内不应 Tick 子节点（calls=%d）", leaf.calls)
	}
	if got := cool.Tick(struct{}{}, t0.Add(50*time.Millisecond)); got != Success {
		t.Fatalf("冷却到点应放行，得到 %v", got)
	}

	probe := &countNode{script: []Status{Failure}}
	every := New(Every[struct{}](time.Second, probe))
	if got := every.Tick(struct{}{}, t0); got != Failure {
		t.Fatalf("到点应走一次子节点，得到 %v", got)
	}
	if got := every.Tick(struct{}{}, t0.Add(999*time.Millisecond)); got != Failure {
		t.Fatalf("间隔内应 Failure，得到 %v", got)
	}
	if probe.calls != 1 {
		t.Fatalf("间隔内不应 Tick 子节点（calls=%d）", probe.calls)
	}
	every.Tick(struct{}{}, t0.Add(time.Second))
	if probe.calls != 2 {
		t.Fatalf("间隔到点应再走一次（calls=%d）", probe.calls)
	}
}

// TestTimeoutHaltsAndResets 超时：收掉子节点、回 Failure；被抢占后重新计时。
func TestTimeoutHaltsAndResets(t *testing.T) {
	slow := &countNode{script: []Status{Running}}
	within := New(Within[struct{}](30*time.Millisecond, slow))
	if got := within.Tick(struct{}{}, t0); got != Running {
		t.Fatalf("未超时应透传 Running，得到 %v", got)
	}
	if got := within.Tick(struct{}{}, t0.Add(30*time.Millisecond)); got != Failure {
		t.Fatalf("超时应 Failure，得到 %v", got)
	}
	if slow.halts != 1 {
		t.Fatalf("超时应收掉子节点（halts=%d）", slow.halts)
	}

	slow2 := &countNode{script: []Status{Running}}
	takeover := false
	tree := New(Sel[struct{}](yes(&takeover), Within[struct{}](30*time.Millisecond, slow2)))
	tree.Tick(struct{}{}, t0)
	takeover = true
	tree.Tick(struct{}{}, t0.Add(10*time.Millisecond))
	if slow2.halts != 1 {
		t.Fatalf("被抢占应收掉子节点（halts=%d）", slow2.halts)
	}
	takeover = false
	if got := tree.Tick(struct{}{}, t0.Add(100*time.Millisecond)); got != Running {
		t.Fatalf("被抢占后应重新计时（重新开始 0ms，仍该 Running），得到 %v", got)
	}
	if slow2.halts != 1 {
		t.Fatalf("接着在跑不该再收（halts=%d）", slow2.halts)
	}
}

func TestRetryAndInverter(t *testing.T) {
	flakey := &countNode{script: []Status{Failure, Failure, Success}}
	if got := New(Retrying[struct{}](2, flakey)).Tick(struct{}{}, t0); got != Success {
		t.Fatalf("两次重试内应 Success，得到 %v", got)
	}
	never := false
	if got := New(Not[struct{}](yes(&never))).Tick(struct{}{}, t0); got != Success {
		t.Fatalf("取反应 Success，得到 %v", got)
	}
}

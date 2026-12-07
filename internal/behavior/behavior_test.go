package behavior

import (
	"testing"
	"time"
)

// countNode 计数叶：按脚本依次返回。
type countNode struct {
	script []Status
	calls  int
}

func (c *countNode) Tick(_ struct{}) Status {
	st := c.script[min(c.calls, len(c.script)-1)]
	c.calls++
	return st
}

func TestSequenceRunningResume(t *testing.T) {
	first := &countNode{script: []Status{Success, Success, Success}}
	slow := &countNode{script: []Status{Running, Success}}
	seq := Seq[struct{}](first, slow)
	if got := seq.Tick(struct{}{}); got != Running {
		t.Fatalf("第一拍应 Running，得到 %v", got)
	}
	// 第二拍从 Running 的子节点续跑：前面的兄弟不再执行。
	before := first.calls
	if got := seq.Tick(struct{}{}); got != Success {
		t.Fatalf("第二拍应 Success，得到 %v", got)
	}
	if first.calls != before {
		t.Fatalf("续跑不应重执行已成功的兄弟（%d -> %d）", before, first.calls)
	}
}

func TestSequenceFailureResets(t *testing.T) {
	fail := &countNode{script: []Status{Failure, Success}}
	seq := Seq[struct{}](fail, Cond[struct{}](func(struct{}) bool { return true }))
	if got := seq.Tick(struct{}{}); got != Failure {
		t.Fatalf("子 Failure 应整体 Failure，得到 %v", got)
	}
	if got := seq.Tick(struct{}{}); got != Success {
		t.Fatalf("复位后重跑应 Success，得到 %v", got)
	}
}

func TestSelectorSkipsAndResumes(t *testing.T) {
	first := &countNode{script: []Status{Failure}}
	slow := &countNode{script: []Status{Running, Failure, Success}}
	sel := Sel[struct{}](first, slow, Cond[struct{}](func(struct{}) bool { return true }))
	if got := sel.Tick(struct{}{}); got != Running {
		t.Fatalf("第一拍应 Running，得到 %v", got)
	}
	// 第二拍：Running 的子转 Failure，同拍继续试第三子（恒真条件）→ Success。
	if got := sel.Tick(struct{}{}); got != Success {
		t.Fatalf("第二拍应落到第三子 Success，得到 %v", got)
	}
	if first.calls != 1 {
		t.Fatalf("续跑不应重试已失败的兄弟（calls=%d）", first.calls)
	}
	if got := sel.Tick(struct{}{}); got != Success {
		t.Fatalf("复位后重跑应 Success，得到 %v", got)
	}
}

func TestCooldownGate(t *testing.T) {
	leaf := &countNode{script: []Status{Success}}
	cool := Cool[struct{}](50*time.Millisecond, leaf)
	if got := cool.Tick(struct{}{}); got != Success {
		t.Fatalf("首次应放行，得到 %v", got)
	}
	if got := cool.Tick(struct{}{}); got != Failure {
		t.Fatalf("冷却期内应 Failure，得到 %v", got)
	}
	if leaf.calls != 1 {
		t.Fatalf("冷却期内不应 Tick 子节点，calls=%d", leaf.calls)
	}
	time.Sleep(60 * time.Millisecond)
	if got := cool.Tick(struct{}{}); got != Success {
		t.Fatalf("冷却到点应放行，得到 %v", got)
	}
}

func TestTimeout(t *testing.T) {
	slow := &countNode{script: []Status{Running}}
	within := Within[struct{}](30*time.Millisecond, slow)
	if got := within.Tick(struct{}{}); got != Running {
		t.Fatalf("未超时应透传 Running，得到 %v", got)
	}
	time.Sleep(40 * time.Millisecond)
	if got := within.Tick(struct{}{}); got != Failure {
		t.Fatalf("超时应 Failure，得到 %v", got)
	}
	// 计时已复位：重新开始。
	if got := within.Tick(struct{}{}); got != Running {
		t.Fatalf("复位后应重新计时（Running），得到 %v", got)
	}
}

func TestRetryAndInverter(t *testing.T) {
	flakey := &countNode{script: []Status{Failure, Failure, Success}}
	if got := Retrying[struct{}](2, flakey).Tick(struct{}{}); got != Success {
		t.Fatalf("两次重试内应 Success，得到 %v", got)
	}
	always := Cond[struct{}](func(struct{}) bool { return false })
	if got := Not[struct{}](always).Tick(struct{}{}); got != Success {
		t.Fatalf("取反应 Success，得到 %v", got)
	}
}

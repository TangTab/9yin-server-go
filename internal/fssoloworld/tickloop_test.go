package fssoloworld

// tickloop_test.go 真实 tickLoop（非 ManualTick）下，TimerCheck 与 reactor
// 事件循环上的其它回调在同一协程串行执行——2026-11-29「每玩家锁」裁决的
// 落地形态：把定时器结算投回事件循环，而不是加互斥锁（roleContext 在
// combat.mu 下被调、sendRoleSave 47 处调用，互斥锁必然倒序或自死锁）。
//
// 本机没有 C 编译器、-race 不可用，这里用重入深度探测代替：tick 路径与
// Post 路径各自 enter/exit 一个共享探测位——若两条路径在不同协程上，高频下
// 必然出现同时占用（depth 2）。TestTimerCheckSeparateGoroutineIsDetectable
// 是对照组：把 tick 放回独立协程，同一个探测器必须能抓到重叠，证明探测器
// 有效、主用例不是恒真。

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// overlapProbe 重入深度探测：两条路径 enter/exit 同一个计数。
type overlapProbe struct {
	depth, maxDepth int32
	a, b            int32
}

func (p *overlapProbe) enter(which *int32) func() {
	atomic.AddInt32(which, 1)
	if d := atomic.AddInt32(&p.depth, 1); d > atomic.LoadInt32(&p.maxDepth) {
		atomic.SwapInt32(&p.maxDepth, d)
	}
	// 在占用期间停一下，给另一条路径制造重叠机会。
	time.Sleep(20 * time.Microsecond)
	return func() { atomic.AddInt32(&p.depth, -1) }
}

// TestTimerCheckRunsOnEventLoop 真实 tickLoop（投递模型）：timerCheck 与事件
// 循环上的其它回调串行，探测器永远看不到重叠。
func TestTimerCheckRunsOnEventLoop(t *testing.T) {
	old := tickInterval
	tickInterval = func() time.Duration { return 2 * time.Millisecond }
	t.Cleanup(func() { tickInterval = old })

	s := newNpcTestServer(t)
	// 测试基建的 server 不启动事件循环（ManualTick）；这里真启动它——
	// tickLoop 的投递与下面的 Post 都落在它上面。
	if err := s.r.Start(); err != nil {
		t.Fatal(err)
	}
	probe := &overlapProbe{}
	s.onTick = func() { probe.enter(&probe.a)() }

	// 「消息处理」源：直接往事件循环投递（与 C2S 处理同协程）。
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			s.r.Post(func() {
				atomic.AddInt32(&probe.b, 1)
				probe.enter(&probe.b)()
			})
			// 与 tick 同量级（2ms 一个）：高频轰炸会把事件循环排满，tick 的
			// 投递排不上（真实的事件循环延迟权衡，不在本用例的验证范围）。
			time.Sleep(2 * time.Millisecond)
		}
	}()
	s.opt.ManualTick = false
	s.ticker = time.NewTicker(tickInterval())
	go s.tickLoop()

	time.Sleep(300 * time.Millisecond)
	close(stop)
	wg.Wait()
	s.Stop() // 停 reactor（排空在途回调）与 ticker

	if a := atomic.LoadInt32(&probe.a); a < 20 {
		t.Fatalf("300ms 内 timerCheck 只跑了 %d 次，定时器不可靠", a)
	}
	if b := atomic.LoadInt32(&probe.b); b < 20 {
		t.Fatalf("事件循环回调只跑了 %d 次", b)
	}
	if d := atomic.LoadInt32(&probe.maxDepth); d != 1 {
		t.Fatalf("timerCheck 与事件循环回调出现重叠（最大深度 %d）——它们不在同一协程", d)
	}
}

// TestTimerCheckSeparateGoroutineIsDetectable 对照组：tick 在独立协程直接调
// timerCheck（旧模型），同一个探测器必须抓到重叠——证明探测器有效。
func TestTimerCheckSeparateGoroutineIsDetectable(t *testing.T) {
	probe := &overlapProbe{}
	var ticks int32
	// tick 源直接在独立协程里跑 timerCheck 的探测等价物（不启真 server：
	// 只验证「两条路径在不同协程 ⇒ 探测器能看到 depth 2」）。
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		tk := time.NewTicker(2 * time.Millisecond)
		defer tk.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tk.C:
				atomic.AddInt32(&ticks, 1)
				probe.enter(&probe.a)()
			}
		}
	}()
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			atomic.AddInt32(&probe.b, 1)
			probe.enter(&probe.b)()
			time.Sleep(200 * time.Microsecond)
		}
	}()
	time.Sleep(300 * time.Millisecond)
	close(stop)
	wg.Wait()
	if atomic.LoadInt32(&probe.maxDepth) < 2 {
		t.Fatalf("对照组应观测到重叠（最大深度 %d），否则探测器无效、主用例恒真", probe.maxDepth)
	}
}

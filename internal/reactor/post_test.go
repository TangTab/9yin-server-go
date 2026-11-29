package reactor

// post_test.go Post / Running：投递到事件循环串行执行、Running 三态、nil 安全。

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPostRunsOnEventLoopSerially(t *testing.T) {
	r := New()
	if err := r.Start(); err != nil {
		t.Fatal(err)
	}
	defer r.Stop()
	if !r.Running() {
		t.Fatal("Start 后应 Running")
	}
	var (
		mu       sync.Mutex
		order    []int
		inside   int32 // 当前正在事件循环里执行的回调数（恒应为 1）
		maxDepth int32
		done     sync.WaitGroup
	)
	for i := 0; i < 200; i++ {
		done.Add(1)
		i := i
		r.Post(func() {
			defer done.Done()
			if d := atomic.AddInt32(&inside, 1); d > atomic.LoadInt32(&maxDepth) {
				atomic.StoreInt32(&maxDepth, d)
			}
			mu.Lock()
			order = append(order, i)
			mu.Unlock()
			atomic.AddInt32(&inside, -1)
		})
	}
	done.Wait()
	if len(order) != 200 {
		t.Fatalf("投递 200 个只执行了 %d", len(order))
	}
	for i, v := range order {
		if v != i {
			t.Fatalf("应按投递序执行: order[%d]=%d", i, v)
		}
	}
	if maxDepth != 1 {
		t.Fatalf("事件循环上应有且只有一个回调在跑，最大深度 %d", maxDepth)
	}
	// 在事件循环里再 Post：排到当前回调之后，不自死锁。
	got := make(chan struct{})
	r.Post(func() { r.Post(func() { close(got) }) })
	select {
	case <-got:
	case <-time.After(2 * time.Second):
		t.Fatal("事件循环内 Post 应能执行")
	}
}

func TestPostAfterStopDroppedAndRunningFalse(t *testing.T) {
	r := New()
	if r.Running() {
		t.Fatal("未 Start 不应 Running")
	}
	r.Post(func() {}) // nil 安全之外：未 Start 的 post 会进缓冲，不 panic
	if err := r.Start(); err != nil {
		t.Fatal(err)
	}
	ran := make(chan struct{}, 1)
	r.Post(func() { ran <- struct{}{} })
	select {
	case <-ran:
	case <-time.After(2 * time.Second):
		t.Fatal("Start 后应执行")
	}
	r.Stop()
	if r.Running() {
		t.Fatal("Stop 后不应 Running")
	}
	// 停了之后投递：回调被丢弃，不 panic、不卡。
	r.Post(func() { t.Error("停了不应执行") })
	time.Sleep(50 * time.Millisecond)
}

func TestPostNilSafe(t *testing.T) {
	var r *Reactor
	r.Post(nil)
	r.Post(func() { t.Error("nil reactor 不应执行") })
	if r.Running() {
		t.Fatal("nil reactor 不应 Running")
	}
}

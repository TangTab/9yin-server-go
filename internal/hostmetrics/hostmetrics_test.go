package hostmetrics

import (
	"net"
	"os"
	"runtime"
	"sync"
	"testing"
	"time"
)

// TestSamplerOwnProcess 观察面板自己的进程：第二拍起 CPU% 有值；Windows
// 下工作集 / 线程数 / 启动时间 / 主机内存 / 磁盘卷都应读到。测试期间烧满
// 一个核，保证进程 / 整机 CPU% 确有非零可读（而不是恰好缺样或恒 0）。
func TestSamplerOwnProcess(t *testing.T) {
	if runtime.GOOS != "windows" { // 非 Windows 是桩实现：Procs() 恒空
		t.Skip("仅 Windows 有进程采样实现")
	}
	stop := make(chan struct{})
	var burn sync.WaitGroup
	burn.Add(1)
	go func() {
		defer burn.Done()
		x := 0.0
		for {
			select {
			case <-stop:
				return
			default:
			}
			for i := 0; i < 20_000_000; i++ {
				x += float64(i)
			}
		}
	}()
	defer func() {
		close(stop)
		burn.Wait()
	}()
	self := os.Getpid()
	s := NewSampler(150*time.Millisecond, func() map[string]int { return map[string]int{"self": self} })
	defer s.Close()
	if p := s.Procs()["self"]; p.PID != self {
		t.Fatalf("首拍应已观察到自身进程: %+v", p)
	}
	deadline := time.Now().Add(2 * time.Second)
	for s.Procs()["self"].CPU < 0 { // 第二拍才有 CPU%
		if time.Now().After(deadline) {
			t.Fatalf("第二拍后 CPU%% 仍缺样: %+v", s.Procs()["self"])
		}
		time.Sleep(50 * time.Millisecond)
	}
	p := s.Procs()["self"]
	if p.CPU < 0 || p.CPU > 100 {
		t.Fatalf("cpu%% 越界: %+v", p)
	}
	if runtime.GOOS != "windows" {
		return
	}
	if p.WorkingSet == 0 || p.Threads == 0 || p.StartTime == 0 {
		t.Fatalf("进程资源缺项: %+v", p)
	}
	if p.StartTime > time.Now().Unix() || p.StartTime < time.Now().Add(-time.Hour).Unix() {
		t.Fatalf("启动时间不合理: %d (%s)", p.StartTime, time.Unix(p.StartTime, 0))
	}
	h := s.Host()
	if h.Hostname == "" || h.OS == "" || h.Cores <= 0 || h.CPUPercent < 0 || h.CPUPercent > 100 {
		t.Fatalf("主机信息: %+v", h)
	}
	if h.MemTotal == 0 || h.MemAvail == 0 || h.MemAvail > h.MemTotal {
		t.Fatalf("物理内存: %+v", h)
	}
	if p.CPU <= 0 || h.CPUPercent <= 0 {
		t.Fatalf("烧核期间 CPU%% 应为正: proc %.3f host %.3f", p.CPU, h.CPUPercent)
	}
	if len(h.Disks) == 0 {
		t.Fatalf("磁盘卷为空: %+v", h)
	}
	for _, d := range h.Disks {
		if d.Total == 0 || d.Free > d.Total || d.Used+d.Free != d.Total {
			t.Fatalf("磁盘卷 %s: %+v", d.Drive, d)
		}
	}
	t.Logf("host: %s | %s | %s ×%d | cpu %.1f%% | mem %.1f/%.1f GB | disks %+v", h.Hostname, h.OS, h.CPUModel, h.Cores,
		h.CPUPercent, float64(h.MemAvail)/1e9, float64(h.MemTotal)/1e9, h.Disks)
	t.Logf("self: ws=%d MB threads=%d listen=%v", p.WorkingSet>>20, p.Threads, p.Listen)
}

// TestWatchResamples Watch 名单有变即补采一拍，不必等下个周期；名单没变不触发。
func TestWatchResamples(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("仅 Windows 有进程采样实现")
	}
	self := os.Getpid()
	s := NewSampler(time.Hour, nil)
	defer s.Close()
	s.Watch(map[string]int{"self": self})
	deadline := time.Now().Add(2 * time.Second)
	for s.Procs()["self"].PID != self {
		if time.Now().After(deadline) {
			t.Fatalf("Watch 后未补采: %+v", s.Procs())
		}
		time.Sleep(20 * time.Millisecond)
	}
	s.Watch(map[string]int{}) // 撤观察
	for deadline = time.Now().Add(2 * time.Second); len(s.Procs()) != 0; {
		if time.Now().After(deadline) {
			t.Fatalf("撤销观察后仍在快照里: %+v", s.Procs())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestListeningPortsOwnListener 监听表能把自己的监听口对回自己的 PID。
func TestListeningPortsOwnListener(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("仅 Windows 实现监听表")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := uint16(ln.Addr().(*net.TCPAddr).Port)
	if pid := ListeningPorts()[port]; pid != uint32(os.Getpid()) {
		t.Fatalf("端口 %d 的属主 = %d，应为自身 %d", port, pid, os.Getpid())
	}
}

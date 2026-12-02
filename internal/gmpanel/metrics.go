package gmpanel

import (
	"sync"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/hostmetrics"
)

// metrics.go 面板侧的两路后台采样（请求路径只读结果，不等待）：
//   - 进程资源：hostmetrics.Sampler 每拍向 resolver 要「服务名 → PID」——
//     托管子进程取 supervisor 记的 PID，外部进程按探活口的监听属主对回
//     （系统 TCP 监听表，不必起 netstat）；
//   - 在线人数历史：每 30s 问一次 world echo players，环形缓冲留 24h，供
//     总览的在线趋势图（面板进程生命周期内有效，重启清零）。

const (
	metricsInterval = 5 * time.Second
	histInterval    = 30 * time.Second
	histCap         = 24 * 60 * 2 // 30s 一点 × 24h
)

// svcPIDs 当前应观察的进程（见文件头）。
func (s *Server) svcPIDs() map[string]int {
	out := s.sup.managedPIDs()
	if len(out) == len(s.sup.specs) {
		return out // 全部托管：不必查监听表
	}
	owners := hostmetrics.ListeningPorts()
	for _, sp := range s.sup.specs {
		if _, ok := out[sp.Name]; ok {
			continue
		}
		if pid := owners[uint16(sp.ProbePort)]; pid > 0 {
			out[sp.Name] = int(pid)
		}
	}
	return out
}

// histPoint 在线趋势的一个采样点。
type histPoint struct {
	T int64 `json:"t"` // unix 秒
	V int   `json:"v"` // 在线人数；-1 = 当时 world 不可达（曲线断开）
}

// onlineHist 在线人数环形缓冲。
type onlineHist struct {
	mu     sync.Mutex
	points []histPoint
}

func (h *onlineHist) add(t, v int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.points = append(h.points, histPoint{T: t, V: int(v)})
	if len(h.points) > histCap {
		h.points = h.points[len(h.points)-histCap:]
	}
}

// snapshot 时间升序的副本（非 nil）。
func (h *onlineHist) snapshot() []histPoint {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]histPoint{}, h.points...)
}

// sampleOnline 当前在线人数；world 不可达 / 应答不可解析 = -1。
func (s *Server) sampleOnline() int {
	lines, err := s.worldCli().Command("players")
	if err != nil || len(lines) == 0 {
		return -1
	}
	return parsePlayerCounts(lines[0], map[string]any{})
}

// histLoop 在线人数采样循环（Start 起、Stop 停）。
func (s *Server) histLoop() {
	defer s.histWG.Done()
	s.hist.add(time.Now().Unix(), int64(s.sampleOnline())) // 启动即取一点
	t := time.NewTicker(histInterval)
	defer t.Stop()
	for {
		select {
		case <-s.histStop:
			return
		case ti := <-t.C:
			s.hist.add(ti.Unix(), int64(s.sampleOnline()))
		}
	}
}

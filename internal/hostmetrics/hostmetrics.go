// Package hostmetrics 主机与进程资源采样（面板「服务器信息 / 服务管理」的
// 数据源）：整机 CPU% / 物理内存 / 磁盘卷，以及一组受观察进程（调用方按
// 名字登记 PID）的 CPU% / 工作集 / 线程数 / 启动时间 / 监听端口。
//
// 采样在后台 goroutine 周期进行（CPU% 要两次采样求差），请求路径只读快照。
// Windows 实现只走标准库 syscall（kernel32 / psapi / iphlpapi），不引第三方
// 依赖；其它平台只有主机名 / Go 版本 / 逻辑处理器数，资源项报不可用。
package hostmetrics

import (
	"os"
	"runtime"
	"sort"
	"sync"
	"time"
)

// Disk 一个磁盘卷。
type Disk struct {
	Drive string `json:"drive"` // "C:"
	Total uint64 `json:"total"` // 字节
	Free  uint64 `json:"free"`  // 用户可用
	Used  uint64 `json:"used"`
}

// HostInfo 主机快照。
type HostInfo struct {
	Hostname   string  `json:"hostname"`
	OS         string  `json:"os"`        // 合并串 "Windows 11 Pro 24H2 (build 26300)"
	OSName     string  `json:"osName"`    // 产品名 "Windows 11 Pro"（面板拆开展示）
	OSDisplay  string  `json:"osDisplay"` // 显示版本 "24H2"
	CPUModel   string  `json:"cpuModel"`
	Cores      int     `json:"cores"`      // 逻辑处理器数
	CPUPercent float64 `json:"cpuPercent"` // 整机 0..100；不足两次采样 = -1
	MemTotal   uint64  `json:"memTotal"`   // 物理内存字节
	MemAvail   uint64  `json:"memAvail"`
	Disks      []Disk  `json:"disks"`
	GoVersion  string  `json:"goVersion"`
}

// hostStatic 进程生命周期内不变的主机事实（各平台 staticHost 填）。
type hostStatic struct {
	hostname string
	osFull   string // 合并串 "Windows 11 Pro 24H2 (build 26300)"
	osName   string // 产品名 "Windows 11 Pro"
	osDisp   string // 显示版本 "24H2"
	cpuModel string
	cores    int
}

// ProcInfo 一个受观察进程的资源快照。
type ProcInfo struct {
	PID        int     `json:"pid"`
	CPU        float64 `json:"cpu"`        // 占整机 CPU 的百分比 0..100；不足两次采样 = -1
	WorkingSet uint64  `json:"workingSet"` // 工作集（字节）
	Threads    int     `json:"threads"`
	StartTime  int64   `json:"startTime"` // 进程创建时间（unix 秒）；0 = 未知
	Listen     []int   `json:"listen"`    // 该进程监听的 TCP 端口（升序）
}

// Resolver 每个采样周期解析一次「名字 → PID」（PID 0 / 缺席 = 本轮不观察）。
type Resolver func() map[string]int

const diskRefreshEvery = 6 // 磁盘卷每 6 拍重读一次（默认 5s 一拍 = 30s）

// Sampler 后台采样器。
type Sampler struct {
	interval time.Duration
	mu       sync.Mutex
	host     HostInfo
	procs    map[string]ProcInfo
	want     map[string]int

	// 以下仅采样 goroutine 触碰（sample / sampleHost / sampleProcs 串行执行）
	resolve   Resolver
	prevHost  *hostSample
	prevProc  map[int]procSample
	lastDisks []Disk
	diskAge   int

	// 生命周期
	kick, stop chan struct{}
	once       sync.Once
	wg         sync.WaitGroup
}

type hostSample struct {
	idle, kernel, user uint64 // 100ns
	at                 time.Time
}

type procSample struct {
	cpu100ns  uint64
	startTime int64 // 同一 PID 的创建时间变了 = PID 被复用，差值作废
	at        time.Time
}

// NewSampler 起采样器：立即采一拍（CPU% 要等第二拍才有值），之后每
// interval 一拍。resolve 可为 nil。
func NewSampler(interval time.Duration, resolve Resolver) *Sampler {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	st := staticHost()
	s := &Sampler{
		interval: interval, resolve: resolve,
		procs: map[string]ProcInfo{}, want: map[string]int{},
		prevProc: map[int]procSample{},
		kick:     make(chan struct{}, 1), stop: make(chan struct{}),
		host: HostInfo{Hostname: st.hostname, OS: st.osFull, OSName: st.osName, OSDisplay: st.osDisp, CPUModel: st.cpuModel, Cores: st.cores,
			CPUPercent: -1, Disks: []Disk{}, GoVersion: runtime.Version()},
	}
	s.sample()
	s.wg.Add(1)
	go s.loop()
	return s
}

// Close 停采样。
func (s *Sampler) Close() {
	s.once.Do(func() { close(s.stop) })
	s.wg.Wait()
}

// Host 主机快照（副本）。
func (s *Sampler) Host() HostInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := s.host
	h.Disks = append([]Disk{}, s.host.Disks...)
	return h
}

// Procs 最近一拍的进程快照（按名字；缺席 = 该名字本轮没观察到进程）。
func (s *Sampler) Procs() map[string]ProcInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]ProcInfo, len(s.procs))
	for k, v := range s.procs {
		out[k] = v
	}
	return out
}

// Watch 登记要观察的进程；名单有变即触发一拍补样（不必等下个周期）。
func (s *Sampler) Watch(procs map[string]int) {
	s.mu.Lock()
	if samePids(s.want, procs) {
		s.mu.Unlock()
		return
	}
	s.want = clonePids(procs)
	s.mu.Unlock()
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

func (s *Sampler) loop() {
	defer s.wg.Done()
	t := time.NewTicker(s.interval)
	defer t.Stop()
	for {
		select {
		case <-s.stop:
			return
		case <-t.C:
		case <-s.kick:
		}
		s.sample()
	}
}

func (s *Sampler) sample() {
	h := s.sampleHost()
	s.mu.Lock()
	want := clonePids(s.want)
	resolve := s.resolve
	s.mu.Unlock()
	if resolve != nil { // 每拍重新解析（进程会启停、PID 会变）；与 Watch 名单合并，解析器优先
		for k, v := range resolve() {
			want[k] = v
		}
	}
	procs := s.sampleProcs(h.Cores, want)
	s.mu.Lock()
	s.host, s.procs = h, procs
	s.mu.Unlock()
}

func (s *Sampler) sampleHost() HostInfo {
	st := staticHost()
	h := HostInfo{Hostname: st.hostname, OS: st.osFull, OSName: st.osName, OSDisplay: st.osDisp, CPUModel: st.cpuModel, Cores: st.cores,
		CPUPercent: -1, Disks: append([]Disk{}, s.lastDisks...), GoVersion: runtime.Version()}
	if total, avail, ok := readMemory(); ok {
		h.MemTotal, h.MemAvail = total, avail
	}
	if s.diskAge <= 0 {
		if disks := readDisks(); len(disks) > 0 {
			s.lastDisks = disks
			h.Disks = append([]Disk{}, disks...)
		}
		s.diskAge = diskRefreshEvery - 1 // 本拍算第 1 拍：再过 5 拍到 0 再读 → 每 6 拍一次
	} else {
		s.diskAge--
	}
	if idle, kernel, user, ok := readSysTimes(); ok {
		cur := &hostSample{idle: idle, kernel: kernel, user: user, at: time.Now()}
		if p := s.prevHost; p != nil {
			if tot := (kernel - p.kernel) + (user - p.user); tot > 0 {
				busy := int64(tot) - int64(idle-p.idle)
				h.CPUPercent = clampPct(float64(busy) / float64(tot) * 100)
			}
		}
		s.prevHost = cur
	}
	return h
}

func (s *Sampler) sampleProcs(cores int, want map[string]int) map[string]ProcInfo {
	out := make(map[string]ProcInfo, len(want))
	seen := make(map[int]bool, len(want))
	if len(want) > 0 {
		threads := threadCounts()
		ports := listeningByPID()
		now := time.Now()
		done := make(map[int]ProcInfo, len(want)) // 同一 PID 挂多个名字时只读一次、共用差分（否则第二个名字的 Δ 恒为 0）
		for name, pid := range want {
			if pid <= 0 {
				continue
			}
			info, cached := done[pid]
			if !cached {
				cpu, ws, start, ok := readProc(pid)
				if !ok {
					done[pid] = ProcInfo{PID: 0} // 进程已退出 / 无权查询：本轮缺席（记下来，别名不再读）
					continue
				}
				seen[pid] = true
				info = ProcInfo{PID: pid, CPU: -1, WorkingSet: ws, Threads: threads[uint32(pid)],
					StartTime: start, Listen: ports[uint32(pid)]}
				if prev, ok := s.prevProc[pid]; ok && prev.startTime == start {
					if dw := now.Sub(prev.at).Nanoseconds() / 100; dw > 0 && cores > 0 {
						info.CPU = clampPct(float64(cpu-prev.cpu100ns) / float64(dw) / float64(cores) * 100)
					}
				}
				s.prevProc[pid] = procSample{cpu100ns: cpu, startTime: start, at: now}
				done[pid] = info
			}
			if info.PID > 0 {
				out[name] = info
			}
		}
	}
	for pid := range s.prevProc { // 名单空了也要清：不再观察的 PID 不留在差分表里
		if !seen[pid] {
			delete(s.prevProc, pid)
		}
	}
	return out
}

func clampPct(v float64) float64 {
	if v < 0 || v != v { // 负值（采样回绕）/ NaN
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func samePids(a, b map[string]int) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func clonePids(m map[string]int) map[string]int {
	out := make(map[string]int, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// listeningByPID 监听端口表按 PID 归并（未实现平台回空表）。
func listeningByPID() map[uint32][]int {
	ports := ListeningPorts()
	out := make(map[uint32][]int)
	for port, pid := range ports {
		out[pid] = append(out[pid], int(port))
	}
	for pid := range out {
		sort.Ints(out[pid])
	}
	return out
}

// hostnameOrUnknown os.Hostname 的兜底。
func hostnameOrUnknown() string {
	h, err := os.Hostname()
	if err != nil || h == "" {
		return "unknown"
	}
	return h
}

package gmpanel

// apiext_test.go 新接口面的回归：概览的 host / panel / metrics 装饰与并行探活、
// 在线历史采样、日志 tail（窗口 / CRLF / 半行）、行级判定、运行开关脱敏、
// 角色详情 DTO 的 JSON 键。夹具（fakeWorldEcho / newTestPanel / get）在
// gmpanel_test.go。

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestOverviewHostPanelMetrics(t *testing.T) {
	world, conns := fakeWorldEchoCounted(t)
	s := newTestPanel(t, world, nil)
	code, body := get(t, "http://"+s.Addr().String()+"/api/overview")
	if code != 200 {
		t.Fatalf("overview %d", code)
	}
	afterFirst := conns.Load() // status + players 两趟
	host, _ := body["host"].(map[string]any)
	for _, k := range []string{"hostname", "os", "cpuModel", "cores", "cpuPercent", "memTotal", "memAvail", "disks", "goVersion"} {
		if _, ok := host[k]; !ok {
			t.Errorf("overview.host 缺 %s: %v", k, host)
		}
	}
	panel, _ := body["panel"].(map[string]any)
	if panel["pid"] != float64(os.Getpid()) || panel["binDir"] == "" || panel["logDir"] == "" || panel["goVersion"] != runtime.Version() {
		t.Errorf("overview.panel = %v", panel)
	}
	if panel["startedAt"].(float64) < float64(time.Now().Add(-time.Minute).Unix()) {
		t.Errorf("panel.startedAt 不是本次启动时刻: %v", panel["startedAt"])
	}
	if body["dbConfigured"] != false || body["dbMs"] != float64(0) {
		t.Errorf("未配置 DSN: dbConfigured=%v dbMs=%v", body["dbConfigured"], body["dbMs"])
	}
	// 服务：只有 world 在跑（fake echo = 本测试进程，观察模式识别为 external）——
	// 它应带 metrics（监听表 → PID → 进程资源，PID 就是本进程）；其余全停的不带
	services, _ := body["services"].([]any)
	if len(services) == 0 {
		t.Fatal("services 为空")
	}
	worldSeen := false
	for _, it := range services {
		svc := it.(map[string]any)
		m, has := svc["metrics"].(map[string]any)
		switch svc["name"] {
		case "world":
			worldSeen = true
			if svc["state"] != "external" {
				t.Fatalf("world state %v（fake echo 在听探活口，应为 external）", svc["state"])
			}
			// 采样器 5s 一拍、名单由 resolver 每拍给：刚起的面板可能还没把 world 对回 PID，
			// 所以 metrics 允许缺席；一旦在，就必须是测试进程本体
			if has {
				if m["pid"] != float64(os.Getpid()) || m["workingSet"].(float64) <= 0 || m["threads"].(float64) <= 0 {
					t.Errorf("world metrics = %v（应为测试进程本体）", m)
				}
				listen, _ := m["listen"].([]any)
				if len(listen) != 1 || listen[0].(float64) != float64(world) {
					t.Errorf("world 监听口 = %v，应为探活口 %d", listen, world)
				}
			}
		default:
			// 其余服务用清单里的固定口：本机恰好有进程在听（比如真集群 / 别的测试
			// 夹具在跑）时会如实报 external——这里只断言一致性，不假设环境干净。
			switch svc["state"] {
			case "stopped":
				if has {
					t.Errorf("已停止的 %s 不应有 metrics: %v", svc["name"], m)
				}
			case "external":
				if has && m["pid"].(float64) <= 0 {
					t.Errorf("external 的 %s metrics 应带正 PID: %v", svc["name"], m)
				}
			default:
				t.Errorf("%s state %v（本测试不托管任何进程）", svc["name"], svc["state"])
			}
		}
	}
	if !worldSeen {
		t.Fatal("services 里没有 world")
	}
	// 1.5s 内重复请求回同一份（短缓存）：world echo 不再被问（数连接，不看秒级时间戳）
	get(t, "http://"+s.Addr().String()+"/api/overview")
	if n := conns.Load(); n != afterFirst {
		t.Errorf("短缓存未生效：world 连接数 %d → %d", afterFirst, n)
	}
}

// TestOverviewInvalidatedByActions 改状态的接口成功后清概览缓存：前端动作完成
// 即刷新，不能再拿到动作前那份。
func TestOverviewInvalidatedByActions(t *testing.T) {
	world, conns := fakeWorldEchoCounted(t)
	s := newTestPanel(t, world, nil)
	base := "http://" + s.Addr().String()
	get(t, base+"/api/overview")
	afterFirst := conns.Load()
	// 开关服 / 踢人：world 状态或在线数变了 → 下一次概览重建（再问 world 两趟）
	for _, tc := range []struct{ path, body string }{{"/api/world/close", `{}`}, {"/api/gm/kick", `{"name":"test001"}`}} {
		resp, err := http.Post(base+tc.path, "application/json", strings.NewReader(tc.body))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("%s %d", tc.path, resp.StatusCode)
		}
		before := conns.Load()
		get(t, base+"/api/overview")
		if got := conns.Load() - before; got < 2 {
			t.Errorf("%s 后的概览没有重建（world 只被问 %d 趟，应 ≥2）", tc.path, got)
		}
	}
	// gm raw 不清缓存（全局参数页每 5s 读一次 gm ratio，不该带出一轮探活）
	get(t, base+"/api/overview")
	cached := conns.Load()
	resp, err := http.Post(base+"/api/gm/raw", "application/json", strings.NewReader(`{"line":"gm ratio"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	get(t, base+"/api/overview")
	if got := conns.Load(); got != cached+1 { // 只有 gm raw 自己那一趟
		t.Errorf("gm raw 不应清概览缓存：连接 %d → %d（首拍 %d）", cached, got, afterFirst)
	}
}

// TestStatusAllProbesInParallel 服务全停时探活并行：注入会挂起的拨号，数最大
// 并发——串行实现下所有探活永远到不了「同时在拨」的服务数那么多。
func TestStatusAllProbesInParallel(t *testing.T) {
	sup := NewSupervisor(Config{Mode: "cluster", Members: 2})
	var mu sync.Mutex
	inflight, peak := 0, 0
	release := make(chan struct{})
	old := probeDial
	probeDial = func(string, time.Duration) (net.Conn, error) {
		mu.Lock()
		inflight++
		peak = max(peak, inflight)
		mu.Unlock()
		<-release
		mu.Lock()
		inflight--
		mu.Unlock()
		return nil, fmt.Errorf("refused")
	}
	t.Cleanup(func() { probeDial = old })
	done := make(chan []SvcState, 1)
	go func() { done <- sup.StatusAll() }()
	n := len(sup.specs)
	deadline := time.Now().Add(3 * time.Second)
	for {
		mu.Lock()
		p := peak
		mu.Unlock()
		if p == n {
			break
		}
		if time.Now().After(deadline) {
			close(release)
			t.Fatalf("最大并发 %d，应为 %d（探活没并行）", p, n)
		}
		time.Sleep(5 * time.Millisecond)
	}
	close(release)
	for i, st := range <-done {
		if st.State != "stopped" {
			t.Fatalf("spec %d = %s，应为 stopped", i, st.State)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if peak != n {
		t.Fatalf("最大并发 %d，应为 %d", peak, n)
	}
}

// TestSameOriginPOST 写接口只收同源的 JSON 请求：text/plain 的跨站表单、显式
// cross-site 一律拒；带 JSON 头的脚本照常进到处理器。
func TestSameOriginPOST(t *testing.T) {
	world := fakeWorldEcho(t)
	s := newTestPanel(t, world, nil)
	base := "http://" + s.Addr().String()
	post := func(ct, fetchSite string) int {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, base+"/api/svc/bogus", strings.NewReader(`{}`))
		if ct != "" {
			req.Header.Set("Content-Type", ct)
		}
		if fetchSite != "" {
			req.Header.Set("Sec-Fetch-Site", fetchSite)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if got := post("text/plain", ""); got != http.StatusUnsupportedMediaType {
		t.Errorf("text/plain POST = %d，应 415", got)
	}
	if got := post("", ""); got != http.StatusUnsupportedMediaType {
		t.Errorf("无 Content-Type POST = %d，应 415", got)
	}
	if got := post("application/json", "cross-site"); got != http.StatusForbidden {
		t.Errorf("cross-site POST = %d，应 403", got)
	}
	// 带头且非 cross-site：进到处理器（bogus 动作由处理器回 404）
	if got := post("application/json", "same-origin"); got != http.StatusNotFound {
		t.Errorf("JSON POST = %d，应进到处理器回 404", got)
	}
	if got := post("application/json; charset=utf-8", ""); got != http.StatusNotFound {
		t.Errorf("带 charset 的 JSON POST = %d，应进到处理器回 404", got)
	}
	// GET 不受限
	if code, _ := get(t, base+"/api/overview"); code != 200 {
		t.Errorf("GET overview = %d", code)
	}
}

// TestAPIPlayersNoReplyIs503 plist 首行没在空闲窗口内到（world 事件循环忙）时
// 回 503，不能回 200 加空名单——前端会拿空名单顶掉缓存、看着像没人在线。
func TestAPIPlayersNoReplyIs503(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			go func(nc net.Conn) {
				defer nc.Close()
				fmt.Fprint(nc, "welcome server 11\r") // 握手给，命令不应答
				buf := make([]byte, 256)
				nc.SetReadDeadline(time.Now().Add(5 * time.Second))
				nc.Read(buf)
				time.Sleep(1500 * time.Millisecond) // 超过面板 800ms 空闲窗口
			}(nc)
		}
	}()
	s := newTestPanel(t, ln.Addr().(*net.TCPAddr).Port, nil)
	code, body := get(t, "http://"+s.Addr().String()+"/api/players")
	if code != http.StatusServiceUnavailable {
		t.Fatalf("players %d %v，应 503", code, body)
	}
}

// TestStopIdempotent Stop 可重复调用（以前第二次 close 已关的 channel 会 panic）。
func TestStopIdempotent(t *testing.T) {
	s := newTestPanel(t, fakeWorldEcho(t), nil)
	s.Stop()
	s.Stop()
}

func TestAPIOnlineHist(t *testing.T) {
	world := fakeWorldEcho(t)
	s := newTestPanel(t, world, nil)
	base := "http://" + s.Addr().String()
	// histLoop 启动即取一点（fake echo 的 players 应答 online: 1）
	deadline := time.Now().Add(3 * time.Second)
	var points []any
	for time.Now().Before(deadline) {
		code, body := get(t, base+"/api/onlinehist")
		if code != 200 {
			t.Fatalf("onlinehist %d", code)
		}
		if body["interval"] != float64(30) {
			t.Fatalf("interval %v", body["interval"])
		}
		points, _ = body["points"].([]any)
		if len(points) >= 1 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(points) < 1 {
		t.Fatalf("启动后应立即采样一点: %v", points)
	}
	p := points[0].(map[string]any)
	if p["v"] != float64(1) {
		t.Fatalf("首点 v = %v（fake echo online: 1）", p["v"])
	}
	if p["t"].(float64) < float64(time.Now().Add(-time.Minute).Unix()) {
		t.Fatalf("首点时间不合理: %v", p["t"])
	}
	// 环形缓冲不越界
	h := &onlineHist{}
	for i := 0; i < histCap+5; i++ {
		h.add(int64(i), 3)
	}
	if got := len(h.snapshot()); got != histCap {
		t.Fatalf("环形缓冲长度 %d，应为 %d", got, histCap)
	}
}

func TestTailLines(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, lines []string, sep string) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(strings.Join(lines, sep)), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	// 1) 无尾换行、CRLF 行尾：取尾 n 行，\r 剥掉，回报文件大小
	var lines []string
	for i := 0; i < 500; i++ {
		lines = append(lines, fmt.Sprintf("line-%03d", i))
	}
	p := write("a.log", lines, "\r\n")
	got, size, err := tailLines(p, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 100 || got[0] != "line-400" || got[99] != "line-499" {
		t.Fatalf("tail %d head=%q tail=%q", len(got), got[0], got[len(got)-1])
	}
	if st, _ := os.Stat(p); size != st.Size() {
		t.Fatalf("size %d != %d", size, st.Size())
	}
	// 2) 大文件：64KB 起步窗口按 n×160 预放大（这里 320KB），不够再翻两番
	var big []string
	for i := 0; i < 3000; i++ {
		big = append(big, fmt.Sprintf("%05d %s", i, strings.Repeat("x", 100)))
	}
	p = write("b.log", big, "\n")
	got, _, err = tailLines(p, 2000)
	if err != nil || len(got) != 2000 || got[0] != "01000 "+strings.Repeat("x", 100) || got[1999] != "02999 "+strings.Repeat("x", 100) {
		t.Fatalf("大文件 tail: err=%v n=%d head=%q", err, len(got), got[0])
	}
	// 3) 行数不足 / 空文件：非 nil 空切片
	p = write("c.log", []string{"only"}, "\n")
	if got, _, _ = tailLines(p, 10); len(got) != 1 || got[0] != "only" {
		t.Fatalf("不足 n 行: %q", got)
	}
	p = write("d.log", nil, "\n")
	got, _, err = tailLines(p, 10)
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("空文件: err=%v got=%#v", err, got)
	}
	// 4) 窗口起点落在行中：首个残行丢弃
	head := strings.Repeat("h", 70000) // 一行就超起步窗口
	p = write("e.log", []string{head, "second", "third"}, "\n")
	if got, _, _ = tailLines(p, 2); len(got) != 2 || got[0] != "second" || got[1] != "third" {
		t.Fatalf("残行处理: n=%d %q", len(got), got)
	}
	// 5) 起步窗口真不够时翻两番（×4）：每行 30KB，64KB 只装 2 行，要 3 行
	var fat []string
	for i := 0; i < 10; i++ {
		fat = append(fat, fmt.Sprintf("%02d %s", i, strings.Repeat("y", 30000)))
	}
	p = write("f.log", fat, "\n")
	if got, _, _ = tailLines(p, 3); len(got) != 3 || !strings.HasPrefix(got[0], "07 ") || !strings.HasPrefix(got[2], "09 ") {
		t.Fatalf("窗口翻两番: n=%d head=%q", len(got), got[0])
	}
}

// TestLineLevel 行级判定只看关键字（与前端 data.js levelOf 同一张表：jstest/
// data_test.mjs 钉对）。"db_err=" 一类字段名不算 ERROR。
func TestLineLevel(t *testing.T) {
	cases := []struct {
		line, want string
	}{
		{"2026-12-02 14:02:11.482 world (world)echo client 127.0.0.1:49399 connected", "info"},
		{"2026-12-02 14:02:11.482 store frame error: write tcp 127.0.0.1:15200: connection reset by peer", "err"},
		{"2026-12-02 14:02:11.482 store dbconn: 连接被重置，退避重发 1/6（retry in 200ms）", "warn"},
		{"2026-12-02 14:02:11.482 world <info state=\"Opened\" database=\"OK\" db_err=\"0\" tick=\"75\" />", "info"},
		{"something failed", "err"},
		{"FATAL: x", "err"},
		{"panic: runtime error", "err"},
		{"操作失败", "err"},
		{"致命错误", "err"},
		{"warning: y", "warn"},
		{"Retry later", "warn"},
		{"timeout", "warn"},
		{"请求超时", "warn"},
		{"正在重试", "warn"},
		{"errors=0", "info"},
		{"role protect base = 0", "info"},
		{"(SoloWorld::DiscoveryWatch)等待发现：entry0", "info"},
	}
	for _, c := range cases {
		if got := lineLevel(c.line); got != c.want {
			t.Errorf("lineLevel(%q) = %s，应为 %s", c.line, got, c.want)
		}
	}
}

func TestAPILogsSummary(t *testing.T) {
	dir := t.TempDir()
	world := fakeWorldEcho(t)
	s := newTestPanel(t, world, func(c *Config) { c.LogDir = dir })
	// world 有日志（尾 400 行里 2 条 ERROR、1 条 WARN）；其它服没有文件
	var lines []string
	for i := 0; i < 402; i++ {
		lines = append(lines, fmt.Sprintf("2026-12-02 14:02:11.482 world role protect base = %d", i))
	}
	lines = append(lines,
		"2026-12-02 14:02:12.001 world frame error: boom",
		"2026-12-02 14:02:12.002 world echocli: quit 超时 3s，转强杀",
		"2026-12-02 14:02:12.003 world frame error: boom2",
	)
	// 前 400 行里放一条更早的 ERROR（应落在尾部 400 行窗口之外）
	lines[0] = "2026-12-02 14:02:10.000 world frame error: too-old"
	if err := os.WriteFile(filepath.Join(dir, "world-20261202.log"), []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	code, body := get(t, "http://"+s.Addr().String()+"/api/logs/summary")
	if code != 200 {
		t.Fatalf("summary %d", code)
	}
	rows, _ := body["logs"].([]any)
	if len(rows) == 0 {
		t.Fatal("logs 为空")
	}
	var worldRow map[string]any
	for _, it := range rows {
		if r := it.(map[string]any); r["name"] == "world" {
			worldRow = r
		} else if r["file"] != "" {
			t.Errorf("没日志文件的服务 file 应为空: %v", r)
		}
	}
	if worldRow == nil {
		t.Fatal("没有 world 行")
	}
	if worldRow["err"] != float64(2) || worldRow["warn"] != float64(1) {
		t.Errorf("world err/warn = %v/%v（尾部 400 行口径）", worldRow["err"], worldRow["warn"])
	}
	var recent []string
	for _, it := range worldRow["recent"].([]any) {
		recent = append(recent, it.(string))
	}
	if len(recent) != 3 || !strings.HasSuffix(recent[0], "boom") || !strings.Contains(recent[1], "超时") || !strings.HasSuffix(recent[2], "boom2") {
		t.Errorf("recent = %q（最近 3 条异常行，新的在后）", recent)
	}
	if worldRow["size"].(float64) <= 0 || worldRow["mtime"].(float64) <= 0 {
		t.Errorf("size/mtime 缺: %v", worldRow)
	}
}

func TestEnvMasking(t *testing.T) {
	cases := map[string]string{
		"root:s3cret@tcp(127.0.0.1:3306)/nx": "root:******@tcp(127.0.0.1:3306)/nx",
		// 口令里带 @：按最后一个 '@' 切（go-sql-driver ParseDSN 口径），不能漏尾巴
		"root:p@ssw0rd@tcp(127.0.0.1:3306)/nx": "root:******@tcp(127.0.0.1:3306)/nx",
		"user:p@ss@w0rd@tcp(db:3306)/schema":   "user:******@tcp(db:3306)/schema",
		"root:@tcp(127.0.0.1:3306)/nx":         "root:@tcp(127.0.0.1:3306)/nx", // 空口令没什么可掩，原样
		"tcp(127.0.0.1:3306)/nx":               "******",                       // 没有账号段的 DSN：整值打码
		"plainsecret":                          "******",
		"":                                     "",
	}
	for in, want := range cases {
		if got := maskEnvValue(in); got != want {
			t.Errorf("maskEnvValue(%q) = %q，应为 %q", in, got, want)
		}
	}
	for k, want := range map[string]bool{
		"NINEYIN_MYSQL_DSN": true, "SOME_PASSWORD": true, "X_PWD": true, "API_TOKEN": true, "NINEYIN_GM_TOKEN": true,
		"REDIS_AUTH": true, "API_KEY": true, "ACCESS_KEY": true, "PRIVATE_KEY": true, "DBPASSWORD": true, "db.secret": true,
		"MEMBERS": false, "NINEYIN_NPC_PUSH": false, "NINEYIN_SERVER_ROOT": false,
		"BYPASS": false, "PASSIVE": false, "KEYBOARD": false, "AUTHOR": false, "NINEYIN_ACT_RATIO": false, "NINEYIN_LIVEPOINT_RATIO": false,
	} {
		if got := secretEnvKey(k); got != want {
			t.Errorf("secretEnvKey(%q) = %v，应为 %v", k, got, want)
		}
	}
}

func TestAPIEnv(t *testing.T) {
	bin := t.TempDir()
	envText := "set \"NINEYIN_SERVER_ROOT=F:/Game/Online/9yin\"\r\n" +
		"set \"NINEYIN_MYSQL_DSN=root:s3cret@tcp(127.0.0.1:3306)/nx\"\r\n" +
		"set MEMBERS=2\r\n" +
		"rem not a set line\r\n" +
		"set \"NINEYIN_COMBAT=\"\r\n"
	if err := os.WriteFile(filepath.Join(bin, "env.server"), []byte(envText), 0o644); err != nil {
		t.Fatal(err)
	}
	world := fakeWorldEcho(t)
	s := newTestPanel(t, world, func(c *Config) { c.BinDir = bin })
	code, body := get(t, "http://"+s.Addr().String()+"/api/env")
	if code != 200 {
		t.Fatalf("env %d", code)
	}
	if !strings.HasSuffix(body["file"].(string), "env.server") {
		t.Fatalf("file %v", body["file"])
	}
	vars, _ := body["vars"].([]any)
	want := []struct {
		key, value string
		secret     bool
	}{
		{"NINEYIN_SERVER_ROOT", "F:/Game/Online/9yin", false},
		{"NINEYIN_MYSQL_DSN", "root:******@tcp(127.0.0.1:3306)/nx", true},
		{"MEMBERS", "2", false},
		{"NINEYIN_COMBAT", "", false},
	}
	if len(vars) != len(want) {
		t.Fatalf("vars = %v", vars)
	}
	for i, w := range want {
		v := vars[i].(map[string]any)
		if v["key"] != w.key || v["value"] != w.value {
			t.Errorf("vars[%d] = %v，应为 %v", i, v, w)
		}
		if secret := v["secret"].(bool); secret != w.secret { // 期望值写死，不拿被测函数自己算
			t.Errorf("vars[%d].secret = %v，应为 %v", i, secret, w.secret)
		}
	}
	if strings.Contains(fmt.Sprint(vars), "s3cret") {
		t.Fatal("DSN 口令不得原样下发")
	}
	// 没有 env.server：空表 + 空路径
	s2 := newTestPanel(t, world, func(c *Config) { c.BinDir = t.TempDir() })
	code, body = get(t, "http://"+s2.Addr().String()+"/api/env")
	if code != 200 || body["file"] != "" || len(body["vars"].([]any)) != 0 {
		t.Fatalf("无 env.server: %d %v", code, body)
	}
}

// TestRoleMetaAPIJSON 角色详情 DTO 的 JSON 键是 camelCase（Fssolostore.RoleMeta
// 没有 JSON 标签，直接编码会露出 Go 字段名 / 大写键——旧前端读 m.serverId 一类
// 键读到的是 undefined）。
func TestRoleMetaAPIJSON(t *testing.T) {
	b, err := json.Marshal(map[string]any{"meta": roleMetaAPI{
		Account: "a", Name: "n", UID: "u", ServerID: 1, TotalSec: 60, SceneID: 3, Location: "1,2,3", RoleIndex: 2, RoleStateBytes: 99,
		State: &roleSnapshot{Str: 3, Dex: 4, HP: 70, Money: 5, Skills: 2, NeiGong: 1, CurNeiGong: "ng_wd_001", Resource: "born03", Position: [4]float64{1, 2, 3, 4}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	meta := m["meta"].(map[string]any)
	for k, want := range map[string]any{
		"account": "a", "uid": "u", "serverId": float64(1), "totalSec": float64(60), "sceneId": float64(3),
		"location": "1,2,3", "roleIndex": float64(2), "roleStateBytes": float64(99),
	} {
		if meta[k] != want {
			t.Errorf("meta[%q] = %v，应为 %v", k, meta[k], want)
		}
	}
	for _, bad := range []string{"ServerID", "TotalSec", "RoleStateJSON", "Name"} {
		if _, ok := meta[bad]; ok {
			t.Errorf("meta 不应暴露 Go 字段名 %q: %s", bad, b)
		}
	}
	st := meta["state"].(map[string]any)
	if st["str"] != float64(3) || st["cur"] != "ng_wd_001" || st["resource"] != "born03" || st["money"] != float64(5) {
		t.Errorf("state = %v", st)
	}
	if !bytes.Contains(b, []byte(`"position":[1,2,3,4]`)) {
		t.Errorf("position = %s", b)
	}
	// 空存档 / 坏 JSON → state 缺席（omitempty）
	if roleSnapshotOf(nil) != nil || roleSnapshotOf([]byte("{bad")) != nil {
		t.Fatal("空存档 / 坏 JSON 应回 nil")
	}
}

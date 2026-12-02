package gmpanel

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/dbconn"
	"github.com/lizhanyin/9yin-server-go/internal/fssolostore"
	"github.com/lizhanyin/9yin-server-go/internal/hostmetrics"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/scenedata"
)

//go:embed web
var assets embed.FS

// routes API + 静态页装配。
func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/overview", s.apiOverview)
	mux.HandleFunc("/api/onlinehist", s.apiOnlineHist)
	mux.HandleFunc("/api/logs", s.apiLogs)
	mux.HandleFunc("/api/logs/summary", s.apiLogsSummary)
	mux.HandleFunc("/api/players", s.apiPlayers)
	mux.HandleFunc("/api/roles", s.apiRoles)
	mux.HandleFunc("/api/role", s.apiRoleDetail)
	mux.HandleFunc("/api/alerts", s.apiAlerts)
	mux.HandleFunc("/api/env", s.apiEnv)
	mux.Handle("/api/svc/", sameOriginPOST(http.HandlerFunc(s.apiSvc)))
	mux.HandleFunc("/api/gm/scenes", s.apiGMScenes)
	mux.Handle("/api/gm/", sameOriginPOST(http.HandlerFunc(s.apiGM)))
	mux.Handle("/api/world/", sameOriginPOST(http.HandlerFunc(s.apiWorld)))
	mountWeb(mux)
	return mux
}

// sameOriginPOST 改状态的接口只收同源的 JSON 请求。面板免鉴权只绑本机，但
// 浏览器里任何站点都能用 text/plain 表单跨站 POST（简单请求不过预检）——
// 操作员开着面板时访问到恶意页面就能 /api/svc/stopall。要求 Content-Type:
// application/json（跨站表单给不出；前端 fetch 与脚本都带）并拒绝显式
// cross-site 的 Sec-Fetch-Site。GET 不受限（跨站读响应本来就被同源策略挡住）。
func sameOriginPOST(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
				writeErr(w, http.StatusForbidden, fmt.Errorf("拒绝跨站请求"))
				return
			}
			if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
				writeErr(w, http.StatusUnsupportedMediaType, fmt.Errorf("写接口须带 Content-Type: application/json"))
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

/* ---------------- 通用 ---------------- */

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

// postBody 解析 {name}/{account} 单键 JSON 体。
func postBody(r *http.Request) map[string]string {
	var body map[string]string
	_ = json.NewDecoder(r.Body).Decode(&body)
	if body == nil {
		body = map[string]string{}
	}
	return body
}

// noCacheStatic 静态资源 no-cache（embed.FS 无 Last-Modified/ETag，
// 浏览器启发式缓存会把模块缓存死——wt1653 线实证坑，照搬 gmweb.go）。
func noCacheStatic(files http.FileSystem) http.Handler {
	fileServer := http.StripPrefix("/static/", http.FileServer(files))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		fileServer.ServeHTTP(w, r)
	})
}

// mountWeb "/" 直出 index.html，"/static/" 映射嵌入的 web/static。
func mountWeb(mux *http.ServeMux) {
	static, err := fs.Sub(assets, "web/static")
	if err != nil {
		return
	}
	mux.Handle("/static/", noCacheStatic(http.FS(static)))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		content, err := assets.ReadFile("web/index.html")
		if err != nil {
			http.Error(w, "panel index missing", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(content)
	})
}

/* ---------------- 概览 ---------------- */

// svcStateAPI 服务状态 + 资源快照（metrics 缺席 = 本轮没观察到进程：
// 未运行，或无权查询）。
type svcStateAPI struct {
	SvcState
	Metrics *hostmetrics.ProcInfo `json:"metrics,omitempty"`
}

// panelInfoAPI 面板进程自述。
type panelInfoAPI struct {
	PID       int    `json:"pid"`
	StartedAt int64  `json:"startedAt"` // unix 秒
	Exe       string `json:"exe"`
	ExeMtime  int64  `json:"exeMtime"` // exe 文件修改时间（unix 毫秒；构建时间口径）
	Addr      string `json:"addr"`
	BinDir    string `json:"binDir"`
	LogDir    string `json:"logDir"`
	Members   int    `json:"members"`
	GoVersion string `json:"goVersion"`
}

// overviewTTL /api/overview 短缓存：每轮都要拨全部未托管端口 + 问 world
// 两次（探活会在 world 日志里留 echo client 行），多开几个页签时 1.5s 内
// 的重复请求直接回上一份结果。
const overviewTTL = 1500 * time.Millisecond

func (s *Server) apiOverview(w http.ResponseWriter, r *http.Request) {
	s.ovMu.Lock()
	cached := s.ovBody != nil && time.Since(s.ovAt) < overviewTTL
	body := s.ovBody
	s.ovMu.Unlock()
	if !cached {
		// 构建串行（排队的请求拿第一个建好的那份，等价单飞），但不持 ovMu 构建、
		// 更不持锁写响应：构建最坏 2s，慢客户端没有 WriteTimeout，持锁会把所有
		// 页签的概览拖在一起。
		s.ovBuildMu.Lock()
		defer s.ovBuildMu.Unlock()
		s.ovMu.Lock()
		cached = s.ovBody != nil && time.Since(s.ovAt) < overviewTTL
		body = s.ovBody
		s.ovMu.Unlock()
		if !cached {
			body = s.buildOverview()
			s.ovMu.Lock()
			s.ovAt, s.ovBody = time.Now(), body
			s.ovMu.Unlock()
		}
	}
	writeJSON(w, http.StatusOK, body)
}

// invalidateOverview 改状态的接口成功后清缓存：前端动作完成即刷新，1.5s 内
// 再要概览不能还给动作前那份。
func (s *Server) invalidateOverview() {
	s.ovMu.Lock()
	s.ovBody = nil
	s.ovMu.Unlock()
}

// buildOverview 四路并发取数（world 状态 / world 人数 / 服务探活 / 库探活），
// 任一路落败只降级自己那一项。探活口不一定是立即拒连（防火墙 DROP、非回环
// 地址要等满超时）、world 不可达时 echo 要等满 2s 连接超时——并发后整包最坏
// 一个超时，而不是各路相加。
func (s *Server) buildOverview() map[string]any {
	var (
		wg                     sync.WaitGroup
		worldState, countsLine string
		worldAlive             bool
		online                 = -1
		svcs                   []svcStateAPI
		dbOK                   bool
		dbMs                   int64
	)
	wg.Add(4)
	go func() {
		defer wg.Done()
		if lines, err := s.worldCli().Command("status"); err == nil && len(lines) > 0 {
			worldAlive, worldState = true, lines[0]
		}
	}()
	go func() {
		defer wg.Done()
		if lines, err := s.worldCli().Command("players"); err == nil && len(lines) > 0 {
			countsLine = lines[0]
		}
	}()
	go func() {
		defer wg.Done()
		svcs = s.serviceStates()
	}()
	go func() {
		defer wg.Done()
		dbOK, dbMs = s.dbProbe()
	}()
	wg.Wait()
	world := map[string]any{"alive": worldAlive, "state": worldState}
	if countsLine != "" {
		online = parsePlayerCounts(countsLine, world)
	}
	body := map[string]any{
		"mode":         s.cfg.Mode,
		"services":     svcs,
		"world":        world,
		"online":       online,
		"db":           dbOK,
		"dbMs":         dbMs,
		"dbConfigured": s.cfg.DSN != "",
		"host":         s.metrics.Host(),
		"panel":        s.panelInfo(),
		"time":         time.Now().Format("15:04:05"),
	}
	return body
}

// serviceStates 服务清单 + 采样器最近一拍的进程资源。
func (s *Server) serviceStates() []svcStateAPI {
	st := s.sup.StatusAll()
	out := make([]svcStateAPI, len(st))
	procs := s.metrics.Procs()
	for i := range st {
		out[i] = svcStateAPI{SvcState: st[i]}
		if m, ok := procs[st[i].Name]; ok {
			mm := m
			out[i].Metrics = &mm
		}
	}
	return out
}

// dbProbe 库探活（未配置 DSN = 不可用、不计时）。
func (s *Server) dbProbe() (bool, int64) {
	if s.cfg.DSN == "" {
		return false, 0
	}
	t := time.Now()
	_, err := s.store()
	return err == nil, time.Since(t).Milliseconds()
}

func (s *Server) panelInfo() panelInfoAPI {
	addr := fmt.Sprintf("%s:%d", s.cfg.Addr, s.cfg.Port)
	if s.ln != nil { // 实际受面（动态口 / 缺省地址回填后的真实值）
		addr = s.ln.Addr().String()
	}
	info := panelInfoAPI{
		PID: os.Getpid(), StartedAt: s.startedAt.Unix(),
		Addr: addr, BinDir: s.cfg.BinDir, LogDir: s.sup.LogDir(),
		Members: s.cfg.Members, GoVersion: runtime.Version(),
	}
	if exe, err := os.Executable(); err == nil {
		info.Exe = exe
		if st, err := os.Stat(exe); err == nil {
			info.ExeMtime = st.ModTime().UnixMilli()
		}
	}
	return info
}

// parsePlayerCounts 解析 `player: N, online: N, offline: N, active: N,
// queuing: N`（echo players 应答），online 数回填 world["counts"]。
func parsePlayerCounts(line string, world map[string]any) int {
	world["counts"] = line
	for _, seg := range strings.Split(line, ",") {
		kv := strings.SplitN(strings.TrimSpace(seg), ":", 2)
		if len(kv) == 2 && strings.TrimSpace(kv[0]) == "online" {
			n, _ := strconv.Atoi(strings.TrimSpace(kv[1]))
			return n
		}
	}
	return -1
}

/* ---------------- 在线趋势 ---------------- */

func (s *Server) apiOnlineHist(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"interval": int64(histInterval.Seconds()),
		"points":   s.hist.snapshot(),
	})
}

/* ---------------- 日志 ---------------- */

func (s *Server) apiLogs(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	tail := 400
	if v, err := strconv.Atoi(r.URL.Query().Get("tail")); err == nil && v > 0 && v <= 5000 {
		tail = v
	}
	if s.sup.Spec(name) == nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("unknown service %q", name))
		return
	}
	path := s.sup.LatestLog(name)
	if path == "" {
		writeJSON(w, http.StatusOK, map[string]any{"name": name, "file": "", "size": 0, "lines": []string{}})
		return
	}
	lines, size, err := tailLines(path, tail)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"name": name, "file": path, "size": size, "lines": lines})
}

// tailLines 读文件尾部 n 行，返回行与文件大小。窗口从 64KB 起步、不够翻
// 四倍（上限 8MB）——整读在大日志上是白花钱。窗口起点落在行中时丢弃
// 首个残行；行尾 \r 剥掉（Windows 进程可能写 CRLF）；半行容忍（进程写侧
// 持有句柄不阻塞共享读）。
func tailLines(path string, n int) ([]string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, 0, err
	}
	size := st.Size()
	window := int64(64 << 10)
	if need := int64(n) * 160; need > window {
		window = need
	}
	const maxWindow = 8 << 20
	for {
		if window > size {
			window = size
		}
		buf := make([]byte, window)
		nr, err := f.ReadAt(buf, size-window)
		if err != nil && err != io.EOF {
			return nil, size, err
		}
		buf = buf[:nr] // Stat 与 ReadAt 之间文件被截短时回 n<len 加 EOF：只认读到的字节，零字节不进日志行
		data := buf
		if size-window > 0 {
			if i := bytes.IndexByte(data, '\n'); i >= 0 {
				data = data[i+1:]
			} else {
				data = nil
			}
		}
		lines := splitLogLines(data)
		if len(lines) >= n || window >= size || window >= maxWindow {
			if len(lines) > n {
				lines = lines[len(lines)-n:]
			}
			if lines == nil {
				lines = []string{}
			}
			return lines, size, nil
		}
		window = min(window*4, maxWindow)
	}
}

func splitLogLines(data []byte) []string {
	s := strings.TrimSuffix(string(data), "\n")
	if s == "" {
		return nil
	}
	parts := strings.Split(s, "\n")
	for i := range parts {
		parts[i] = strings.TrimSuffix(parts[i], "\r")
	}
	return parts
}

var (
	// logPrefixRe internal/logline 的行前缀（"2006-01-02 15:04:05.000 <server> "）。
	logPrefixRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}\.\d{3} \S+ `)
	// 行级判定只看关键字（仓库日志是散落的 fmt.Printf，没有级别字段）：
	// 宁可漏判不可误判——"db_err=" 一类字段名不算 ERROR。
	errRe  = regexp.MustCompile(`(?i)\b(error|fatal|panic|failed|failure)\b|失败|错误|致命`)
	warnRe = regexp.MustCompile(`(?i)\b(warn|warning|timeout|retry)\b|警告|超时|重试`)
)

// lineLevel 日志行的级别推断（去掉前缀后按关键字）。
func lineLevel(line string) string {
	msg := logPrefixRe.ReplaceAllString(line, "")
	switch {
	case errRe.MatchString(msg):
		return "err"
	case warnRe.MatchString(msg):
		return "warn"
	}
	return "info"
}

// logSummaryRow 一个服务的日志文件概况（尾部 400 行口径）。
type logSummaryRow struct {
	Name   string   `json:"name"`
	File   string   `json:"file"` // 空 = 没有日志文件（观察模式的服务不落盘）
	Size   int64    `json:"size"`
	Mtime  int64    `json:"mtime"` // unix 毫秒
	Err    int      `json:"err"`
	Warn   int      `json:"warn"`
	Recent []string `json:"recent"`          // 尾部最近的异常行（最多 3 条，新的在后）
	Error  string   `json:"error,omitempty"` // 尾部读失败的原因：计数为 0 不是「没有异常」
}

func (s *Server) apiLogsSummary(w http.ResponseWriter, r *http.Request) {
	rows := make([]logSummaryRow, 0, len(s.sup.Specs()))
	for _, sp := range s.sup.Specs() {
		row := logSummaryRow{Name: sp.Name, Recent: []string{}}
		if path := s.sup.LatestLog(sp.Name); path != "" {
			row.File = path
			if st, err := os.Stat(path); err == nil {
				row.Size, row.Mtime = st.Size(), st.ModTime().UnixMilli()
			}
			if lines, _, err := tailLines(path, 400); err == nil {
				for _, ln := range lines {
					switch lineLevel(ln) {
					case "err":
						row.Err++
						row.Recent = appendRecent(row.Recent, ln)
					case "warn":
						row.Warn++
						row.Recent = appendRecent(row.Recent, ln)
					}
				}
			} else {
				row.Error = err.Error()
			}
		}
		rows = append(rows, row)
	}
	writeJSON(w, http.StatusOK, map[string]any{"logs": rows})
}

func appendRecent(recent []string, line string) []string {
	recent = append(recent, line)
	if len(recent) > 3 {
		recent = recent[len(recent)-3:]
	}
	return recent
}

/* ---------------- 玩家（world echo plist） ---------------- */

// playerRow plist 行：account|name|state|scene|loginAt|activeAt[|sceneKey]。
type playerRow struct {
	Account  string `json:"account"`
	Name     string `json:"name"`
	State    string `json:"state"`
	Scene    int    `json:"scene"` // scenes.ini 场景号
	LoginAt  int64  `json:"loginAt"`
	ActiveAt int64  `json:"activeAt"`
	// SceneKey 第 7 字段：场景 resource 短名（born03）。旧 world 不发 → 空，
	// 前端退回显示场景号。
	SceneKey string `json:"sceneKey,omitempty"`
}

func (s *Server) apiPlayers(w http.ResponseWriter, r *http.Request) {
	lines, err := s.worldCli().Command("plist")
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, err)
		return
	}
	// plist 应答恒以 `player N` 计数头起头。没有它 = 首行没在面板的空闲窗口内到
	//（world 事件循环忙）或对端版本不含 plist——不能当成「没人在线」回空名单，
	// 前端会拿空名单顶掉缓存。
	if len(lines) == 0 || !strings.HasPrefix(lines[0], "player ") {
		writeErr(w, http.StatusServiceUnavailable, fmt.Errorf("world plist 无应答（事件循环忙或版本不含 plist）"))
		return
	}
	rows := make([]playerRow, 0, len(lines))
	for _, ln := range lines {
		if strings.HasPrefix(ln, "player ") {
			continue // 首行 `player N` 计数头
		}
		f := strings.Split(ln, "|")
		if len(f) < 6 {
			continue
		}
		row := playerRow{Account: f[0], Name: f[1], State: f[2]}
		row.Scene, _ = strconv.Atoi(f[3])
		row.LoginAt, _ = strconv.ParseInt(f[4], 10, 64)
		row.ActiveAt, _ = strconv.ParseInt(f[5], 10, 64)
		if len(f) >= 7 {
			row.SceneKey = f[6]
		}
		rows = append(rows, row)
	}
	writeJSON(w, http.StatusOK, map[string]any{"players": rows})
}

/* ---------------- 角色 / 告警（MySQL） ---------------- */

func (s *Server) apiRoles(w http.ResponseWriter, r *http.Request) {
	account := strings.TrimSpace(r.URL.Query().Get("account"))
	if account == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("account 参数必填"))
		return
	}
	db, err := s.store()
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, err)
		return
	}
	rows, err := db.SearchRoles(account)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if rows == nil {
		rows = []fssolostore.RoleRow{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"account": account, "roles": rows})
}

// roleMetaAPI 角色详情：nx_roles 元数据列 + role_state_json 解出的存档快照
//（Fssolostore.RoleMeta 没有 JSON 标签——直接编码会露出 Go 字段名）。
type roleMetaAPI struct {
	Account        string        `json:"account"`
	Name           string        `json:"name"`
	UID            string        `json:"uid"`
	ServerID       int           `json:"serverId"`
	TotalSec       int32         `json:"totalSec"`
	SceneID        int32         `json:"sceneId"`
	Location       string        `json:"location"`
	RoleIndex      int32         `json:"roleIndex"`
	RoleStateBytes int           `json:"roleStateBytes"`
	State          *roleSnapshot `json:"state,omitempty"` // 旧档 / 解析失败时缺席
}

// roleSnapshot 存档里的角色快照（与在线玩家的 gm state 快照同口径）。
type roleSnapshot struct {
	Str        int        `json:"str"`
	Dex        int        `json:"dex"`
	Ing        int        `json:"ing"`
	Spi        int        `json:"spi"`
	Sta        int        `json:"sta"`
	HP         int        `json:"hp"`
	MP         int        `json:"mp"`
	Parry      int        `json:"parry"`
	Money      int64      `json:"money"`
	Official   int64      `json:"official"`
	Gold       int64      `json:"gold"`
	Skills     int        `json:"skills"`
	NeiGong    int        `json:"neigong"`
	CurNeiGong string     `json:"cur"`
	Scene      string     `json:"scene"`
	Resource   string     `json:"resource"`
	Position   [4]float64 `json:"position"`
}

func roleSnapshotOf(raw []byte) *roleSnapshot {
	if len(raw) == 0 {
		return nil
	}
	st, err := rolestate.UnmarshalRoleState(string(raw))
	if err != nil {
		return nil
	}
	return &roleSnapshot{
		Str: st.Str, Dex: st.Dex, Ing: st.Ing, Spi: st.Spi, Sta: st.Sta,
		HP: st.HP, MP: st.MP, Parry: st.Parry,
		Money: st.Money, Official: st.OfficialSilver, Gold: st.Gold,
		Skills: len(st.Skills), NeiGong: len(st.NeiGong), CurNeiGong: st.CurNeiGong,
		Scene: st.Scene, Resource: st.Resource, Position: st.Position,
	}
}

func (s *Server) apiRoleDetail(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	account, name := strings.TrimSpace(q.Get("account")), strings.TrimSpace(q.Get("name"))
	serverID, _ := strconv.Atoi(q.Get("server"))
	if account == "" || name == "" || serverID == 0 {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("account/name/server 参数必填"))
		return
	}
	db, err := s.store()
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, err)
		return
	}
	state, meta, ok, err := db.LoadRole(account, name, serverID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if !ok {
		writeErr(w, http.StatusNotFound, fmt.Errorf("角色不存在"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"meta": roleMetaAPI{
		Account: meta.Account, Name: name, UID: meta.UID, ServerID: meta.ServerID,
		TotalSec: meta.TotalSec, SceneID: meta.SceneID, Location: meta.Location, RoleIndex: meta.Index,
		RoleStateBytes: len(state), State: roleSnapshotOf(state),
	}})
}

func (s *Server) apiAlerts(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if v, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && v > 0 && v <= 1000 {
		limit = v
	}
	db, err := s.store()
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, err)
		return
	}
	rows, err := db.RecentAlerts(limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if rows == nil {
		rows = []fssolostore.AlertRow{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"alerts": rows})
}

/* ---------------- 运行开关（env.server） ---------------- */

// envVarAPI env.server 的一行。Secret 键（DSN / 口令类）的值在服务端脱敏
// 后再下发——面板免鉴权只绑本机，也不把库口令送进浏览器。
type envVarAPI struct {
	Key    string `json:"key"`
	Value  string `json:"value"`
	Secret bool   `json:"secret"`
}

func (s *Server) apiEnv(w http.ResponseWriter, r *http.Request) {
	path, vars := loadEnvServer(s.cfg.BinDir)
	out := make([]envVarAPI, 0, len(vars))
	for _, kv := range vars {
		k, v, _ := strings.Cut(kv, "=")
		secret := secretEnvKey(k)
		if secret {
			v = maskEnvValue(v)
		}
		out = append(out, envVarAPI{Key: k, Value: v, Secret: secret})
	}
	writeJSON(w, http.StatusOK, map[string]any{"file": path, "vars": out})
}

// secretEnvKey 值不该原样进浏览器的键名（DSN / 口令 / 令牌类）。键名按
// _ - . 切成词段整词匹配，BYPASS / PASSIVE 这类开关词不会误中；口令类长词
//（PASSWORD / SECRET / TOKEN / CREDENTIAL）再按子串兜一次，DBPASSWORD 这种
// 连写也算。
func secretEnvKey(key string) bool {
	segs := strings.FieldsFunc(strings.ToUpper(key), func(r rune) bool { return r == '_' || r == '-' || r == '.' })
	for _, seg := range segs {
		switch seg {
		case "DSN", "PASS", "PASSWORD", "PASSWD", "PWD", "SECRET", "TOKEN", "KEY", "KEYS", "AUTH", "CREDENTIAL", "CREDENTIALS", "PRIVATE":
			return true
		}
		if strings.Contains(seg, "PASSWORD") || strings.Contains(seg, "SECRET") || strings.Contains(seg, "TOKEN") || strings.Contains(seg, "CREDENTIAL") {
			return true
		}
	}
	return false
}

// maskEnvValue 脱敏：DSN 形态 `user:pass@...` 只掩口令段（账号与地址保留，
// 便于认库；切法见 dbconn.RedactDSN——口令里可以带 '@'）；其它形态整值打码。
// 空值保持空。
func maskEnvValue(v string) string {
	if v == "" {
		return ""
	}
	if r := dbconn.RedactDSN(v); r != "******" {
		return r
	}
	return "******"
}

/* ---------------- 服务启停 ---------------- */

func (s *Server) apiSvc(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, fmt.Errorf("POST only"))
		return
	}
	action := strings.TrimPrefix(r.URL.Path, "/api/svc/")
	var msgs []string
	var err error
	switch action {
	case "start", "stop", "restart":
		name := postBody(r)["name"]
		var msg string
		switch action {
		case "start":
			msg, err = s.sup.Start(name)
		case "stop":
			msg, err = s.sup.Stop(name)
		default:
			msg, err = s.sup.Restart(name)
		}
		msgs = []string{msg}
	case "startall":
		msgs = s.sup.StartAll()
	case "stopall":
		msgs = s.sup.StopAll()
	default:
		writeErr(w, http.StatusNotFound, fmt.Errorf("unknown action %q", action))
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	s.invalidateOverview()
	writeJSON(w, http.StatusOK, map[string]any{"messages": msgs})
}

/* ---------------- GM 动作 ---------------- */

func (s *Server) apiGM(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, fmt.Errorf("POST only"))
		return
	}
	action := strings.TrimPrefix(r.URL.Path, "/api/gm/")
	body := postBody(r)
	switch action {
	case "raw":
		// GM 测试台透传：仅放行 world echo 的 `gm ` 前缀命令族
		//（gmcmd.go：state/set/items/item/money/tp/msg/view/flush/save…）。
		line := strings.TrimSpace(body["line"])
		if line == "" || !strings.HasPrefix(line, "gm ") {
			writeErr(w, http.StatusBadRequest, fmt.Errorf("仅允许 gm 前缀命令（gm state/set/money/tp/msg/view/flush/save …）"))
			return
		}
		lines, err := s.worldCli().Command(line)
		if err != nil {
			writeErr(w, http.StatusServiceUnavailable, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"lines": lines})
	case "kick":
		name := strings.TrimSpace(body["name"])
		if name == "" {
			writeErr(w, http.StatusBadRequest, fmt.Errorf("name 必填"))
			return
		}
		lines, err := s.worldCli().Command("kick " + name)
		if err != nil {
			writeErr(w, http.StatusServiceUnavailable, err)
			return
		}
		msg := strings.Join(lines, "；")
		if strings.Contains(msg, "not found") {
			writeErr(w, http.StatusNotFound, fmt.Errorf("玩家 %s 不在线或不存在", name))
			return
		}
		s.invalidateOverview() // 在线人数变了
		writeJSON(w, http.StatusOK, map[string]any{"message": msg})
	case "ban", "unban":
		account := strings.TrimSpace(body["account"])
		if account == "" {
			writeErr(w, http.StatusBadRequest, fmt.Errorf("account 必填"))
			return
		}
		status := 0 // AccountLogon 登录门 status=1；封号置 0
		if action == "unban" {
			status = 1
		}
		db, err := s.store()
		if err != nil {
			writeErr(w, http.StatusServiceUnavailable, err)
			return
		}
		ok, err := db.SetAccountStatus(account, status)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		if !ok {
			writeErr(w, http.StatusNotFound, fmt.Errorf("账号 %s 不存在", account))
			return
		}
		// 封号连带踢下线（在线账号不残留会话）；解封无需踢
		kickMsg := ""
		if status == 0 {
			if lines, err := s.worldCli().Command("kick " + account); err == nil {
				kickMsg = strings.Join(lines, "；")
			}
		}
		msg := "账号 " + account + " 已" + map[bool]string{true: "解封", false: "封禁"}[status == 1]
		if kickMsg != "" && !strings.Contains(kickMsg, "not found") {
			msg += "；" + kickMsg
		}
		s.invalidateOverview() // 封号联动踢下线，在线人数可能变了
		writeJSON(w, http.StatusOK, map[string]any{"message": msg})
	default:
		writeErr(w, http.StatusNotFound, fmt.Errorf("unknown action %q", action))
	}
}

/* ---------------- world 开关服 ---------------- */

func (s *Server) apiWorld(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, fmt.Errorf("POST only"))
		return
	}
	cmd := strings.TrimPrefix(r.URL.Path, "/api/world/")
	if cmd != "open" && cmd != "close" {
		writeErr(w, http.StatusNotFound, fmt.Errorf("unknown action %q", cmd))
		return
	}
	lines, err := s.worldCli().Command(cmd)
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, err)
		return
	}
	s.invalidateOverview() // world 状态变了
	writeJSON(w, http.StatusOK, map[string]any{"message": strings.Join(lines, "；")})
}

/* ---------------- GM 场景表 ---------------- */

// apiGMScenes GM 测试台「传送与场景」下拉数据：scenedata 场景/驿站表（与
// world 同一份内嵌生成表——下拉列的每个场景 world 都能解析，不再手维
// JS 预设表）。按类别分组、显示中文名；驿站供按点传送（gm scene <who>
// <key> x y z orient 的坐标覆盖）。
func (s *Server) apiGMScenes(w http.ResponseWriter, r *http.Request) {
	table := scenedata.Scenes()
	scenes := make([]map[string]any, 0, len(table))
	for _, sc := range table {
		waypoints := make([]map[string]any, 0, len(sc.Waypoints))
		for _, wp := range sc.Waypoints {
			waypoints = append(waypoints, map[string]any{
				"name": wp.Name, "title": wp.Title, "x": wp.X, "y": wp.Y, "z": wp.Z,
				"orient": wp.Orient, "kind": wp.Kind, "safe": wp.Safe,
			})
		}
		scenes = append(scenes, map[string]any{
			"key": sc.Resource, "name": sc.Name, "category": sc.Category,
			"categoryName": scenedata.CategoryName(sc.Category), "config": sc.Config,
			"landing": sc.Landing.Name, "waypoints": waypoints,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"scenes": scenes})
}

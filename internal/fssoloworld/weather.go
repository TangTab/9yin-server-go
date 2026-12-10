package fssoloworld

// weather.go 场景天气（参考服 cmd/protocol-probe weather.go 移植＋多人化＋随机化；
// 用户 2026-12-09：「天气系统改随机」）：
//
//	记录表 WeatherRec(361) 挂在全局域（entergen/mountplan.go：Sub 2），七列
//	[i32 GroupID, i32, i32, 窄串 时段TTID, 窄串 特效TXID, i64 到期, u16 类型]。
//	行 0 的 GroupID=-1 是全局回落行；到期列 0＝不失效。时段 TTID 必须非空——
//	客户端原生 ChangeWeatherEffect 路径会忽略首参（特效）为空的更新，晴天也
//	带一个时段（参考服实测口径：Born04_time006＝常规场景白天）。
//
//	进场	就绪簇之前给本人发一帧 0x11 整行加（场景此刻的天气；enter.go
//	        storeLoadEnter）；切图重入同理（0x0C 清场，全局域记录随场景重建；
//	        sceneswitch.go reentryReady）。位次同参考服：玩家建档与记录挂载
//	        之后、NPC 物化之前。
//	切换	自动轮换 / GM 改场景天气 → 同场景每个在线玩家一帧 0x13 逐格写
//	        （时段 / 特效 / 到期 / 类型四格，行 0）。
//	随机	每个场景键（玩家此刻所在的场景：世界场景按摆放目录、副本实例各一份，
//	        口径见 weatherKeyOf）第一次
//	        有人进场时掷一档初值；之后每个周期到点再掷一档（不与当前档重复）。
//	        周期＝基准 × [50%, 150%] 的随机抖动，各场景错开。池与权重见
//	        weatherRollPool（内建七档，晴天最常出现）。基准周期缺省 600 秒
//	        （weatherAutoDefault），env NINEYIN_WEATHER_AUTO=<秒|off> 或
//	        gm weather <who> auto <秒|off> 改；off＝固定晴天、只认 GM。
//	状态	进程级、不落库——重启重掷。没人在线的场景到点不换（等有人进场
//	        再排期，免得一进场就换天）。
//	目录	share/rule/weather/weatherchangeitem.ini（internal/weatherdata；内建
//	        七档别名 clear / light_rain / medium_rain / heavy_rain / light_snow /
//	        medium_snow / heavy_snow，另有表里的雾 / 沙尘 / 闪电 / 日月食等节，
//	        GM 可切、随机池只取七档常规天气）。
//	雨雪粒子还要求客户端画面设置里开天气、且用高或极高画质（参考服 GM 面板注）。
//
// 都在事件循环上跑（进场 / GM 命令投递后 / timerCheck）；簿记持 weather.mu，
// 发帧在锁外。

import (
	"fmt"
	"math/rand"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/weatherdata"
)

// weatherDayTimeID 常规场景的白天时段 TTID（场景没切过时段时的缺省）。
const weatherDayTimeID = "Born04_time006"

// weatherAutoEnv 自动轮换基准周期的环境变量（秒；off / 0＝关）。
const weatherAutoEnv = "NINEYIN_WEATHER_AUTO"

// weatherAutoDefault 自动轮换基准周期的缺省值（秒）：实际周期在它的一半到
// 一倍半之间随机。
const weatherAutoDefault = 600

// weatherAutoMax 自动轮换基准周期上限（秒）：防手误填成每秒切一次。
const weatherAutoMax = 24 * 3600

// weatherRollEntry 随机池的一档：键 → 权重。
type weatherRollEntry struct {
	key    string
	weight int
}

// weatherRollPool 随机池：晴天最常出现，大雪 / 大雨最少。
var weatherRollPool = []weatherRollEntry{
	{"clear", 6}, {"light_rain", 3}, {"medium_rain", 2}, {"heavy_rain", 1},
	{"light_snow", 2}, {"medium_snow", 1}, {"heavy_snow", 1},
}

// sceneWeather 一个场景此刻的天气。
type sceneWeather struct {
	preset    weatherdata.Preset
	timeID    string    // 时段 TTID（随带 Para 的档切换；不带的沿用）
	changedAt time.Time // 上次切换时刻
	next      time.Time // 下次自动轮换时刻（auto 关着＝零值）
}

// weatherBook 场景天气簿（Server.weather；mu 保护；零值可用——auto 为 0 时
// 固定晴天）。
type weatherBook struct {
	mu     sync.Mutex
	scenes map[string]*sceneWeather
	auto   time.Duration   // 自动轮换基准周期（0＝关）
	roll   func(n int) int // 掷点 [0, n)（档位 / 周期抖动共用；缺省 rand.IntN，测试可换定值）
}

// ---- 目录（进程级缓存，titleCatalogOf 同款 root 锚定） ----

var (
	weatherMu        sync.Mutex
	weatherRootTried string
	weatherCatalog   *weatherdata.Catalog
)

// weatherCatalogOf 天气目录（锚定数据根；缺表只剩内建七档——weatherdata.LoadRoot
// 不报错）。root 空时每次重试（数据根可能稍后才可解析）。
func (s *Server) weatherCatalogOf() *weatherdata.Catalog {
	weatherMu.Lock()
	defer weatherMu.Unlock()
	root := npcfeed.ResolveRoot()
	if root == "" {
		return weatherdata.LoadRoot("")
	}
	if root == weatherRootTried {
		return weatherCatalog
	}
	weatherRootTried, weatherCatalog = root, weatherdata.LoadRoot(root)
	if weatherCatalog.Missing {
		s.trace("weather: 天气表缺席（%s），只剩内建七档", weatherdata.FilePath())
	}
	return weatherCatalog
}

// weatherAutoFromEnv 自动轮换基准周期的缺省值：env 缺省 weatherAutoDefault；
// off / 0 / 非法负值＝关；超上限夹到上限。
func weatherAutoFromEnv() time.Duration {
	value := strings.ToLower(strings.TrimSpace(os.Getenv(weatherAutoEnv)))
	if value == "off" {
		return 0
	}
	if value == "" {
		return weatherAutoDefault * time.Second
	}
	seconds, err := strconv.Atoi(value)
	if err != nil || seconds <= 0 {
		return 0
	}
	return time.Duration(min(seconds, weatherAutoMax)) * time.Second
}

// ---- 帧（纯函数） ----

// weatherRowCells WeatherRec 行 0 的七格（参考服 sceneWeatherState.cells 同值）。
func weatherRowCells(w sceneWeather) []entergen.RecordCell {
	return []entergen.RecordCell{
		entergen.RecordInt(^uint32(0)), // GroupID：全局回落行
		entergen.RecordInt(0),          // 客户端原生读的上下文位（不分支）
		entergen.RecordInt(0),          // 保留整数位
		entergen.RecordString(w.timeID),
		entergen.RecordString(w.preset.TXID),
		entergen.RecordInt64(0), // 到期：0＝不失效
		entergen.RecordInt(w.preset.Type),
	}
}

// weatherAddFrame 0x11 整行加（全局域 target=2、obj/own=0；行 0）。
func weatherAddFrame(w sceneWeather) ([]byte, error) {
	return entergen.RecordAddCellsTargetFrame(2, 0, 0, clientdata.MustRecordIndexByName("WeatherRec"), weatherRowCells(w))
}

// weatherGridFrame 0x13 逐格写（行 0 的时段 / 特效 / 到期 / 类型四格）。
func weatherGridFrame(w sceneWeather) ([]byte, error) {
	return entergen.RecordGridTargetFrame(2, 0, 0, clientdata.MustRecordIndexByName("WeatherRec"), 0,
		entergen.GridString(3, w.timeID),
		entergen.GridString(4, w.preset.TXID),
		entergen.GridInt64(5, 0),
		entergen.GridInt(6, w.preset.Type),
	)
}

// ---- 状态 ----

// weatherKeyOf 玩家此刻的场景键：按 roleState 现解析（与 sceneNPCEnter 落给 npcScene
// 的是同一个式子，副本实例带实例号）。不读 npcScene——切图在途 / 重入簇里它还是旧场景
// 的（reentryReady 推天气行在 sceneNPCEnter 之前），读它会把旧场景的天气推到新场景。
// 小写归一。
func (s *Server) weatherKeyOf(pl *Player) string {
	return strings.ToLower(s.playerSceneKey(pl, pl.roleState.Resource))
}

// weatherSceneKeys 此刻每个在线真人所在的场景键（weatherKeyOf 的批量版，小写）。
// 场景键要读摆放目录树解析（resolveSceneDir），同场景的人只解析一次——频道投递、
// 天气轮换都是拿一个键去比对全部玩家，逐人现解析就是按人头付目录读（一次半毫秒，
// 几百人在线就是一条聊天几百次目录读）。
func (s *Server) weatherSceneKeys() map[*Player]string {
	type scenePair struct{ path, resource string }
	dirs := map[scenePair]string{}
	keys := map[*Player]string{}
	for _, pl := range s.players.Snapshot() {
		if pl.bot != nil || pl.State != PlOnline {
			continue
		}
		resource := pl.roleState.Resource
		pair := scenePair{pl.roleState.Scene, resource}
		dir, ok := dirs[pair]
		if !ok {
			dir = s.resolveSceneDir(pair.path, resource)
			dirs[pair] = dir
		}
		keys[pl] = strings.ToLower(playerSceneKeyIn(dir, pl, resource))
	}
	return keys
}

// weatherOf 场景此刻的天气；场景还没有天气（第一次有人进场）就在这里定初值——
// 自动轮换开着掷一档，关着是晴天——并排下一次轮换。返回副本。
func (s *Server) weatherOf(key string, now time.Time) sceneWeather {
	s.weather.mu.Lock()
	defer s.weather.mu.Unlock()
	if _, ok := s.weatherEntryLocked(key); ok {
		if s.weather.auto > 0 {
			w := s.weather.scenes[strings.ToLower(key)]
			if w.next.Before(now) {
				// 没人在线时到期没换过：重新排期，别让人一进场就撞上换天。
				s.weatherScheduleLocked(w, now)
			}
		}
		return *s.weather.scenes[strings.ToLower(key)]
	}
	var preset weatherdata.Preset
	if s.weather.auto > 0 {
		preset, _ = s.weatherCatalogOf().Lookup(s.weatherPick(weatherRollPool, ""))
	} else {
		preset = weatherdata.Clear()
	}
	return s.weatherApplyLocked(key, preset, now)
}

// weatherEntryLocked 场景在簿里的那一行（调用方持 weather.mu；没有不建）。
func (s *Server) weatherEntryLocked(key string) (*sceneWeather, bool) {
	if s.weather.scenes == nil {
		s.weather.scenes = map[string]*sceneWeather{}
	}
	w, ok := s.weather.scenes[strings.ToLower(key)]
	return w, ok
}

// weatherApplyLocked 把 preset 落到场景键上（调用方持 weather.mu）：带 Para 的档
// 换时段，不带的沿用；自动轮换开着就排下一次。返回落定后的天气（副本）。
func (s *Server) weatherApplyLocked(key string, preset weatherdata.Preset, now time.Time) sceneWeather {
	w, ok := s.weatherEntryLocked(key)
	if !ok {
		w = &sceneWeather{timeID: weatherDayTimeID}
		s.weather.scenes[strings.ToLower(key)] = w
	}
	if preset.TimeID != "" {
		w.timeID = preset.TimeID
	}
	w.preset, w.changedAt = preset, now
	if s.weather.auto > 0 {
		s.weatherScheduleLocked(w, now)
	}
	return *w
}

// weatherScheduleLocked 排下一次自动轮换（调用方持 weather.mu）：基准周期的
// 50%–150% 随机抖动。
func (s *Server) weatherScheduleLocked(w *sceneWeather, now time.Time) {
	w.next = now.Add(s.weather.auto * time.Duration(50+s.weatherN(101)) / 100)
}

// weatherN 掷点 [0, n)（n<=0 回 0）。
func (s *Server) weatherN(n int) int {
	if n <= 0 {
		return 0
	}
	if s.weather.roll != nil {
		return s.weather.roll(n)
	}
	return rand.Intn(n)
}

// weatherPick 按权重从 pool 里掷一个键、避开 exclude（池里只剩它时原样返回）。
func (s *Server) weatherPick(pool []weatherRollEntry, exclude string) string {
	total := 0
	for _, item := range pool {
		if item.key != exclude {
			total += item.weight
		}
	}
	if total <= 0 {
		return weatherdata.Clear().Key
	}
	pick := s.weatherN(total)
	for _, item := range pool {
		if item.key == exclude {
			continue
		}
		if pick < item.weight {
			return item.key
		}
		pick -= item.weight
	}
	return weatherdata.Clear().Key
}

// weatherEnterPush 进场 / 切图重入：给本人发一帧场景此刻的天气行。返回帧数。
func (s *Server) weatherEnterPush(pl *Player) int {
	w := s.weatherOf(s.weatherKeyOf(pl), time.Now())
	frame, err := weatherAddFrame(w)
	if err != nil {
		s.trace("weather: 行编码失败 client=%d: %v", pl.Conn1, err)
		return 0
	}
	s.sendToClient(pl, frame)
	return 1
}

// setSceneWeather 切场景天气：落簿 + 排下一次轮换 + 同场景每个在线真人一帧逐格写。
// 返回送达人数；source 是日志来源（gm / auto）。
func (s *Server) setSceneWeather(key string, preset weatherdata.Preset, source string) int {
	key = strings.ToLower(key)
	s.weather.mu.Lock()
	current := s.weatherApplyLocked(key, preset, time.Now())
	s.weather.mu.Unlock()
	frame, err := weatherGridFrame(current)
	if err != nil {
		s.trace("weather: 逐格帧编码失败 scene=%s: %v", key, err)
		return 0
	}
	sent := 0
	keys := s.weatherSceneKeys()
	for _, other := range s.players.Snapshot() {
		if keys[other] != key { // 不在线 / 机器人不在表里，取出来是空串
			continue
		}
		s.sendToClient(other, frame)
		sent++
	}
	s.trace("weather: scene=%s → %s（%s，送达 %d 人）", key, current.preset.String(), source, sent)
	return sent
}

// weatherReroll 给场景再掷一档（不与当前档重复）并下发；返回新档。
func (s *Server) weatherReroll(key string, source string) weatherdata.Preset {
	current := s.weatherOf(key, time.Now())
	catalog := s.weatherCatalogOf()
	preset, _ := catalog.Lookup(s.weatherPick(weatherRollPool, current.preset.Key))
	s.setSceneWeather(key, preset, source)
	return preset
}

// weatherTick 自动轮换（timerCheck 每秒）：到点且有人在线的场景再掷一档。没人在线的
// 到点场景摘掉排期（下次有人进场时 weatherOf 再排）——不摘的话它每秒都算到点，每秒
// 都得扫一遍玩家表。
func (s *Server) weatherTick(now time.Time) {
	s.weather.mu.Lock()
	if s.weather.auto <= 0 {
		s.weather.mu.Unlock()
		return
	}
	var due []string
	for key, w := range s.weather.scenes {
		if !w.next.IsZero() && !now.Before(w.next) {
			due = append(due, key)
		}
	}
	s.weather.mu.Unlock()
	if len(due) == 0 {
		return
	}
	// 这一拍到点的场景共用一份「谁在哪个场景」。
	occupancy := map[string]int{}
	for _, key := range s.weatherSceneKeys() {
		occupancy[key]++
	}
	for _, key := range due {
		if occupancy[key] > 0 {
			s.weatherReroll(key, "auto")
			continue
		}
		s.weather.mu.Lock()
		s.weather.scenes[key].next = time.Time{}
		s.weather.mu.Unlock()
	}
}

// weatherForget 场景没了（副本实例销毁）：天气簿里那一行一并删——实例号只增，留着就是
// 一行永远没人再进的排期。
func (s *Server) weatherForget(key string) {
	s.weather.mu.Lock()
	delete(s.weather.scenes, strings.ToLower(key))
	s.weather.mu.Unlock()
}

// ---- GM ----

// gmWeatherCommand gm weather <who> [key|set <key>|roll|list|status|auto [秒|off]]：
// 场景天气读数与测试动作。场景取目标玩家所在的那个；list 列全目录（GM 可切
// 表里的任意档，随机池只取七档常规天气）。
func (s *Server) gmWeatherCommand(nc net.Conn, pl *Player, who string, fields []string) {
	catalog := s.weatherCatalogOf()
	key := s.weatherKeyOf(pl)
	if len(fields) < 3 {
		fmt.Fprintf(nc, ">usage: gm weather %s <key|set <key>|roll|list|status|auto [秒|off]>\r", who)
		return
	}
	switch strings.ToLower(fields[2]) {
	case "list":
		for _, p := range catalog.All() {
			fmt.Fprintf(nc, ">%s\r", p.String())
		}
		fmt.Fprintf(nc, ">gm weather: %d 档（数据根 %s）\r", catalog.Len(), catalog.Root)
	case "status":
		s.weather.mu.Lock()
		auto := s.weather.auto
		s.weather.mu.Unlock()
		w := s.weatherOf(key, time.Now())
		autoText := "关（固定晴天，只认 GM）"
		if auto > 0 {
			autoText = fmt.Sprintf("基准 %s × 50%%–150%% 随机", auto)
		}
		nextText := "—"
		if !w.next.IsZero() {
			nextText = w.next.Format("15:04:05")
		}
		fmt.Fprintf(nc, ">gm weather %s: scene=%s %s；下次轮换 %s；自动轮换 %s（%s=%s）\r",
			who, key, w.preset.String(), nextText, autoText, weatherAutoEnv, os.Getenv(weatherAutoEnv))
	case "auto":
		s.weather.mu.Lock()
		defer s.weather.mu.Unlock()
		if len(fields) < 4 || strings.EqualFold(fields[3], "off") {
			s.weather.auto = 0
			for _, w := range s.weather.scenes {
				w.next = time.Time{}
			}
			fmt.Fprintf(nc, ">gm weather auto: off\r")
			return
		}
		seconds, err := strconv.Atoi(fields[3])
		if err != nil || seconds <= 0 || seconds > weatherAutoMax {
			fmt.Fprintf(nc, ">gm weather auto: bad seconds %q (1-%d)\r", fields[3], weatherAutoMax)
			return
		}
		s.weather.auto = time.Duration(seconds) * time.Second
		now := time.Now()
		for _, w := range s.weather.scenes {
			s.weatherScheduleLocked(w, now)
		}
		fmt.Fprintf(nc, ">gm weather auto: 基准 %ds（实际 %d–%ds 随机）\r", seconds, seconds/2, seconds+seconds/2)
	case "roll":
		preset := s.weatherReroll(key, "gm")
		fmt.Fprintf(nc, ">gm weather roll: scene=%s → %s（0x13）\r", key, preset.String())
	case "set":
		if len(fields) < 4 {
			fmt.Fprint(nc, ">usage: gm weather <who> set <key>\r")
			return
		}
		s.gmWeatherSet(nc, catalog, key, fields[3])
	default:
		s.gmWeatherSet(nc, catalog, key, fields[2])
	}
}

// gmWeatherSet 切场景天气（未知键回目录提示）。
func (s *Server) gmWeatherSet(nc net.Conn, catalog *weatherdata.Catalog, key, name string) {
	preset, ok := catalog.Lookup(name)
	if !ok {
		fmt.Fprintf(nc, ">gm weather: unknown key %q（gm weather <who> list 列全目录）\r", name)
		return
	}
	sent := s.setSceneWeather(key, preset, "gm")
	fmt.Fprintf(nc, ">gm weather: scene=%s → %s（送达 %d 人，0x13）\r", key, preset.String(), sent)
}

package fssoloworld

// weather.go 场景天气（参考服 cmd/protocol-probe weather.go 移植＋多人化＋随机化；
// 用户 2026-12-09：「天气系统改随机」）：
//
//	记录表 WeatherRec(361) 挂在全局域（entergen/mountplan.go：Sub 2），七列
//	[i32 GroupID, i32, i32, 窄串 时段TTID, 窄串 特效TXID, i64 到期, u16 类型]。
//	行 0 的 GroupID=-1 是全局回落行。时段 TTID 必须非空——客户端原生
//	ChangeWeatherEffect 路径会忽略首参（特效）为空的更新，晴天也带一个时段。
//
// 游戏内的时间（用户 2026-12-10「游戏内的时间没有走」；官服「队伍.pcapng」两条线互证）：
//	客户端原生 WeatherTimeManager 的时钟靠这张行走——时段是场景此刻在时段表里的那一段
//	（weatherchange.ini，按 maplist 场景号查），到期＝本时段结束时刻（时辰界后 1 秒，
//	FILETIME 毫秒）；到点服务端推两帧 0x13（先时段、后到期）换下一段。此前到期恒 0、
//	时段写死，客户端就停在进场景那一刻。
//	就绪簇另发 m496 [2, 年, 天气类型, 日, 时辰, 分, 时段TTID, 本时段剩余秒, ","]
//	（entergen.SceneTime）：切图重入必发，老号登录进普通场景也发，只有新建角色的第一次
//	进场不发。游戏历（1 刻 50 秒、1 时辰 6 刻、1 天 12 时辰＝现实 1 小时、1601 纪元）
//	见 internal/weatherdata/gametime.go。
//	地图配置	时段表第三列是这一时段的天气候选（weatherchangeitem.ini 的节名，重复出现＝
//	        加权；真实树只有 scene12–15 / 20–23 八张特殊图配了）。配了的地图天气按配置走
//	        （用户 2026-12-11「按配置下发」）：每段从候选里挑一档、没配的段是晴天，不参加
//	        自动轮换；GM 改的档到下一个时段界为止。其余地图照旧（进场掷一档、定时轮换）。
//
//	进场	就绪簇之前给本人发一帧 0x11 整行加（场景此刻的天气；enter.go
//	        storeLoadEnter）；切图重入同理（0x0C 清场，全局域记录随场景重建；
//	        sceneswitch.go reentryReady）。位次同参考服：玩家建档与记录挂载
//	        之后、NPC 物化之前。
//	切换	自动轮换 / GM 改场景天气 → 同场景每个在线玩家一帧 0x13 逐格写
//	        （时段 / 特效 / 到期 / 类型四格，行 0）。
//	随机	每个场景键（玩家此刻所在的场景：世界场景按摆放目录、副本实例各一份，
//	        口径见 weatherKeyOf）第一次
//	        有人进场时掷一档初值；之后每隔一个周期到点再掷一档（不与当前档重复）。
//	        周期是固定间隔（各场景从自己上一次切换的时刻各算各的，自然错开）。
//	        池与权重见 weatherRollPool（内建七档，晴天最常出现）。周期缺省 1800 秒
//	        ＝半小时一次（weatherAutoDefault；用户 2026-12-10「天气随时间而变化，
//	        先设置半小时一次，GM 设置可以改」），env NINEYIN_WEATHER_AUTO=<秒|off> 或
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

// weatherDayTimeID 场景不在时段表里时的缺省时段 TTID（参考服实测口径：
// Born04_time006＝常规场景白天）。
const weatherDayTimeID = "Born04_time006"

// weatherPeriodGrace 时段到期时刻比时辰界晚多少（官服到期值落在界后 0.1–1.8 秒：
// 队伍包 21:00:01.1 / 21:10:00.3 / 21:30:01.8）。
const weatherPeriodGrace = time.Second

// weatherAutoEnv 自动轮换周期的环境变量（秒；off / 0＝关）。
const weatherAutoEnv = "NINEYIN_WEATHER_AUTO"

// weatherAutoDefault 自动轮换周期的缺省值（秒）：半小时一次。
const weatherAutoDefault = 1800

// weatherAutoMax 自动轮换周期上限（秒）：防手误填成每秒切一次。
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

// sceneWeather 一个场景此刻的天气与时段。
type sceneWeather struct {
	preset     weatherdata.Preset
	timeID     string             // 时段 TTID：带 Para 的档是它的 Para，否则是场景此刻的时段
	changedAt  time.Time          // 上次切换时刻
	next       time.Time          // 下次自动轮换时刻（auto 关着＝零值）
	resource   string             // 场景资源名（查时段表；GM 直接设的键可能没有）
	period     weatherdata.Period // 此刻所在的时段（场景在时段表里才有）
	expire     time.Time          // 本时段到期（零值＝场景不在时段表里：到期列写 0、不换段）
	configured bool               // 地图配置了天气（时段表第三列；用户 2026-12-11「按配置下发」）：每段按配置挑一档，不参加轮换
}

// weatherBook 场景天气簿（Server.weather；mu 保护；零值可用——auto 为 0 时
// 固定晴天）。
type weatherBook struct {
	mu     sync.Mutex
	scenes map[string]*sceneWeather
	auto   time.Duration   // 自动轮换周期（0＝关）
	roll   func(n int) int // 掷点 [0, n)（档位用；缺省 rand.IntN，测试可换定值）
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

// weatherAutoFromEnv 自动轮换周期的缺省值：env 缺省 weatherAutoDefault；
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

// weatherRowCells WeatherRec 行 0 的七格（官服「队伍.pcapng」同形：GroupID=-1、
// 时段 / 特效 / 到期 / 类型四格是活值）。
func weatherRowCells(w sceneWeather) []entergen.RecordCell {
	return []entergen.RecordCell{
		entergen.RecordInt(^uint32(0)), // GroupID：全局回落行
		entergen.RecordInt(0),          // 客户端原生读的上下文位（不分支）
		entergen.RecordInt(0),          // 保留整数位
		entergen.RecordString(w.timeID),
		entergen.RecordString(w.preset.TXID),
		entergen.RecordInt64(weatherFileTime(w.expire)), // 到期：本时段何时结束（0＝不失效）
		entergen.RecordInt(w.preset.Type),
	}
}

// weatherFileTime FILETIME 毫秒（零值＝0，行里读作不失效）。
func weatherFileTime(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli() + weatherdata.FileTimeEpochMs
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
		entergen.GridInt64(5, weatherFileTime(w.expire)),
		entergen.GridInt(6, w.preset.Type),
	)
}

// weatherPeriodFrames 时段到期的两帧 0x13（官服形，队伍包 21:00:01 / 21:10:01 / 21:15:02 …：
// 先写时段、再写到期，各一帧）。
func weatherPeriodFrames(w sceneWeather) ([][]byte, error) {
	record := clientdata.MustRecordIndexByName("WeatherRec")
	first, err := entergen.RecordGridTargetFrame(2, 0, 0, record, 0, entergen.GridString(3, w.timeID))
	if err != nil {
		return nil, err
	}
	second, err := entergen.RecordGridTargetFrame(2, 0, 0, record, 0, entergen.GridInt64(5, weatherFileTime(w.expire)))
	if err != nil {
		return nil, err
	}
	return [][]byte{first, second}, nil
}

// weatherSceneTime 就绪簇 m496 子令 2 的值：游戏历取 now，年 / 日 / 时辰 / 分按
// weatherdata 的历法，剩余秒＝到本时段到期还剩多少（官服样本：到期 − 当时，向下取整）。
// 场景不在时段表里剩余秒为 0。
func weatherSceneTime(w sceneWeather, rule weatherdata.TimeRule, now time.Time) entergen.SceneTime {
	game := rule.At(now)
	left := int32(0)
	if d := w.expire.Sub(now); d > 0 {
		left = int32(d / time.Second)
	}
	return entergen.SceneTime{
		Year: int32(game.Year), Type: int32(w.preset.Type), Day: int32(game.Day),
		Hour: int32(game.Hour), Minute: int32(game.Minute), TTID: w.timeID, SecondsLeft: left,
	}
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
// 自动轮换开着掷一档，关着是晴天——并排下一次轮换。resource 是场景资源名（查时段表；
// 簿里已经记了资源名的场景可以传空）。返回副本。
func (s *Server) weatherOf(key, resource string, now time.Time) sceneWeather {
	s.weather.mu.Lock()
	defer s.weather.mu.Unlock()
	if w, ok := s.weatherEntryLocked(key); ok {
		if w.resource == "" {
			s.weatherBindLocked(w, resource, now)
			s.weatherConfigLocked(w, now)
		}
		if s.weatherAutoLocked(w) {
			if w.next.Before(now) {
				// 没人在线时到期没换过：重新排期，别让人一进场就撞上换天。
				s.weatherScheduleLocked(w, now)
			}
		}
		return s.weatherViewLocked(w, now)
	}
	w := &sceneWeather{resource: resource}
	s.weather.scenes[strings.ToLower(key)] = w
	s.weatherBindLocked(w, "", now)
	if s.weatherConfigLocked(w, now) {
		return *w // 地图配置了天气：初值按配置，不掷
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
// 换时段，不带的跟场景此刻的时段走；自动轮换开着就排下一次（地图配置了天气的不排）。
// 返回落定后的天气（副本）。
func (s *Server) weatherApplyLocked(key string, preset weatherdata.Preset, now time.Time) sceneWeather {
	w, ok := s.weatherEntryLocked(key)
	if !ok {
		w = &sceneWeather{}
		s.weather.scenes[strings.ToLower(key)] = w
	}
	if w.expire.IsZero() || !now.Before(w.expire) {
		s.weatherBindLocked(w, "", now)
	}
	w.preset, w.changedAt = preset, now
	switch {
	case preset.TimeID != "":
		w.timeID = preset.TimeID
	case w.period.TTID != "":
		w.timeID = w.period.TTID
	}
	if s.weatherAutoLocked(w) {
		s.weatherScheduleLocked(w, now)
	}
	return *w
}

// weatherBindLocked 给簿里的一行定下场景资源名与它此刻所在的时段（调用方持 weather.mu）：
// 时段与到期按 now 现算，档没带 Para 时段 TTID 就跟着时段走。场景不在时段表里（资源名
// 空、maplist / 时段表里没有、表里没覆盖当前时辰）＝没有时段：到期清零，时段 TTID 不动
// （空则补缺省）。地图配置了天气的行随之记下 configured、摘掉轮换排期。
func (s *Server) weatherBindLocked(w *sceneWeather, resource string, now time.Time) {
	if resource != "" {
		w.resource = resource
	}
	catalog := s.weatherCatalogOf()
	if w.configured = catalog.SceneWeatherConfigured(w.resource); w.configured {
		w.next = time.Time{}
	}
	period, expire, ok := catalog.PeriodAt(w.resource, now)
	if !ok {
		w.period, w.expire = weatherdata.Period{}, time.Time{}
		if w.timeID == "" {
			w.timeID = weatherDayTimeID
		}
		return
	}
	w.period, w.expire = period, expire.Add(weatherPeriodGrace)
	if w.preset.TimeID == "" {
		w.timeID = period.TTID
	}
}

// weatherConfigLocked 地图配置的天气（调用方持 weather.mu，weatherBindLocked 之后调）：时段表
// 里配了天气的地图按配置走——这一时段的候选（第三列，重复出现＝加权）里挑一档，没配的段是
// 晴天；时段 TTID 跟挑中的档（带 Para 用 Para，否则用时段）。返回是否接管（没配过天气的地图
// 不动）。
func (s *Server) weatherConfigLocked(w *sceneWeather, now time.Time) bool {
	if !w.configured {
		return false
	}
	presets := s.weatherCatalogOf().PeriodWeather(w.period)
	if len(presets) > 0 {
		w.preset = presets[s.weatherN(len(presets))]
	} else {
		w.preset = weatherdata.Clear()
	}
	w.timeID = w.period.TTID
	switch {
	case w.preset.TimeID != "":
		w.timeID = w.preset.TimeID
	case w.timeID == "":
		w.timeID = weatherDayTimeID
	}
	w.changedAt = now
	return true
}

// weatherAutoLocked 自动轮换对这一行是否生效（调用方持 weather.mu）：地图配置了天气的不参加
// ——它的天气每段按配置来，轮换会把配置的天气冲掉。
func (s *Server) weatherAutoLocked(w *sceneWeather) bool {
	return s.weather.auto > 0 && !w.configured
}

// weatherViewLocked 此刻该显示的天气（副本；调用方持 weather.mu）：时段已经到期就按 now
// 算到所在的那一段——只算不改簿，改簿与换段推送在 weatherTick（免得有人刚进场时把同场景
// 别人的那两帧吃掉）。地图配置了天气的行不读穿：换段要掷点，留给 tick（这一秒内仍按上一段给）。
func (s *Server) weatherViewLocked(w *sceneWeather, now time.Time) sceneWeather {
	v := *w
	if !w.configured && !w.expire.IsZero() && !now.Before(w.expire) {
		s.weatherBindLocked(&v, "", now)
	}
	return v
}

// weatherScheduleLocked 排下一次自动轮换（调用方持 weather.mu）：上次切换时刻起
// 一个周期（固定间隔，不抖动）。
func (s *Server) weatherScheduleLocked(w *sceneWeather, now time.Time) {
	w.next = now.Add(s.weather.auto)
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
	w := s.weatherOf(s.weatherKeyOf(pl), pl.roleState.Resource, time.Now())
	frame, err := weatherAddFrame(w)
	if err != nil {
		s.trace("weather: 行编码失败 client=%d: %v", pl.Conn1, err)
		return 0
	}
	s.sendToClient(pl, frame)
	return 1
}

// weatherSceneTimeOf 就绪簇 m496 子令 2 的值（场景此刻的天气与游戏历）。调用方在
// 老号登录 / 切图重入的就绪簇上把它挂进 Context.SceneTime。
func (s *Server) weatherSceneTimeOf(pl *Player, now time.Time) *entergen.SceneTime {
	w := s.weatherOf(s.weatherKeyOf(pl), pl.roleState.Resource, now)
	st := weatherSceneTime(w, s.weatherCatalogOf().TimeRule(), now)
	return &st
}

// weatherLoginSceneTime 登录就绪簇的 m496：老号发；身在新手场景（新建角色的第一次进场）
// 官服不发——nil。
func (s *Server) weatherLoginSceneTime(pl *Player, now time.Time) *entergen.SceneTime {
	if guideSceneOf(pl) {
		return nil
	}
	return s.weatherSceneTimeOf(pl, now)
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
	current := s.weatherOf(key, "", time.Now())
	catalog := s.weatherCatalogOf()
	preset, _ := catalog.Lookup(s.weatherPick(weatherRollPool, current.preset.Key))
	s.setSceneWeather(key, preset, source)
	return preset
}

// weatherTick 每秒（timerCheck）两件事：① 时段到期的场景换到下一段，场景里有人就推
// 两帧 0x13（官服形）；② 自动轮换：到点且有人在线的场景再掷一档。没人在线的到点场景
// 摘掉排期（下次有人进场时 weatherOf 再排）——不摘的话它每秒都算到点，每秒都得扫一遍
// 玩家表。
func (s *Server) weatherTick(now time.Time) {
	s.weather.mu.Lock()
	var due, expired []string
	for key, w := range s.weather.scenes {
		if s.weatherAutoLocked(w) && !w.next.IsZero() && !now.Before(w.next) {
			due = append(due, key)
		}
		if !w.expire.IsZero() && !now.Before(w.expire) {
			expired = append(expired, key)
		}
	}
	s.weather.mu.Unlock()
	if len(due) == 0 && len(expired) == 0 {
		return
	}
	// 这一拍到点的场景共用一份「谁在哪个场景」。
	keys := s.weatherSceneKeys()
	occupancy := map[string]int{}
	for _, key := range keys {
		occupancy[key]++
	}
	for _, key := range expired {
		s.weatherAdvance(key, keys, now)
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

// weatherAdvance 时段到期：簿里换到 now 所在的那一段，场景里有人就推两帧 0x13（时段、
// 到期）；没人的场景只改簿（等人进场时行里已是新时段）。地图配置了天气的段在这里换档：
// 档变了（挑中别的 / 回晴天）特效与类型也变，改发一帧四格逐格帧（GM 切天气同形）；挑中的
// 还是同一档就仍发两帧。
func (s *Server) weatherAdvance(key string, keys map[*Player]string, now time.Time) {
	s.weather.mu.Lock()
	w, ok := s.weatherEntryLocked(key)
	if !ok {
		s.weather.mu.Unlock()
		return
	}
	before := *w
	s.weatherBindLocked(w, "", now)
	configured := s.weatherConfigLocked(w, now)
	current := *w
	s.weather.mu.Unlock()
	sent := 0
	if !current.expire.IsZero() {
		frames, err := weatherPeriodFrames(current)
		if configured && before.preset != current.preset {
			var frame []byte
			if frame, err = weatherGridFrame(current); err == nil {
				frames = [][]byte{frame}
			}
		}
		if err != nil {
			s.trace("weather: 换段帧编码失败 scene=%s: %v", key, err)
		} else {
			for other, scene := range keys {
				if scene == key {
					for _, frame := range frames {
						s.sendToClient(other, frame)
					}
					sent++
				}
			}
		}
	}
	s.trace("weather: scene=%s 时段 → %s（到期 %s，送达 %d 人）", key, current.timeID,
		current.expire.Format("15:04:05"), sent)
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
		now := time.Now()
		w := s.weatherOf(key, pl.roleState.Resource, now)
		autoText := "关（固定晴天，只认 GM）"
		if auto > 0 {
			autoText = fmt.Sprintf("每 %ds 换一次", int(auto/time.Second))
		}
		nextText := "—"
		if !w.next.IsZero() {
			nextText = w.next.Format("15:04:05")
		}
		periodText := "无（场景不在时段表里）"
		if !w.expire.IsZero() {
			periodText = fmt.Sprintf("%s（时辰 %d–%d，%s 到期）", w.period.TTID, w.period.From, w.period.To, w.expire.Format("15:04:05"))
		}
		if w.configured {
			// 地图配置了天气：这一段的候选（没配＝晴天）；这种图不参加轮换。
			var names []string
			for _, p := range catalog.PeriodWeather(w.period) {
				names = append(names, p.Key)
			}
			if len(names) == 0 {
				names = []string{"（晴天）"}
			}
			periodText += "，地图配置候选 " + strings.Join(names, "/")
			autoText += "；本图按地图配置、不轮换"
		}
		game := catalog.TimeRule().At(now)
		fmt.Fprintf(nc, ">gm weather %s: scene=%s %s；时段 %s；游戏历 %d年%d月%d日 时辰%d 分%d；下次轮换 %s；自动轮换 %s（%s=%s，改：gm weather %s auto <秒|off>）\r",
			who, key, w.preset.String(), periodText, game.Year, game.Month, game.Day, game.Hour, game.Minute,
			nextText, autoText, weatherAutoEnv, os.Getenv(weatherAutoEnv), who)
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
			if s.weatherAutoLocked(w) {
				s.weatherScheduleLocked(w, now)
			}
		}
		fmt.Fprintf(nc, ">gm weather auto: 每 %ds 换一次（各场景从现在起重排；重启后回 %s 的值，没设＝缺省 %ds）\r", seconds, weatherAutoEnv, weatherAutoDefault)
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
	if s.weatherOf(key, "", time.Now()).configured {
		fmt.Fprintf(nc, ">gm weather: 这个地图配置了天气，GM 设的档到下一个时段界为止\r")
	}
}

package weatherdata

// gametime.go 游戏历与时段表（用户 2026-12-10「游戏内的时间没有走」，官服抓包
// 「队伍.pcapng」定版）。
//
// 客户端原生 WeatherTimeManager 的时钟靠两样东西走：进场的 WeatherRec 行（时段＋到期），到点
// 后服务端推 0x13 换下一段；进场的就绪簇再发一帧 m496 [2, 年, 天气类型, 日, 时辰, 分,
// 时段TTID, 本时段剩余秒, ","] 把游戏历对齐。本服此前行里的到期恒 0、时段写死，客户端就
// 停在进场景那一刻。
//
// 历法（weatherconfig.ini [TimeRule]，客户端同表）：以 1601-01-01（FILETIME 纪元）起算——
//
//	1 分（刻）＝Minute 秒（50）；1 时辰＝Hour 分（6）＝现实 5 分钟；
//	1 天＝Day 时辰（12）＝现实 1 小时；1 月＝Month 天（30）；1 年＝Year 月（12）＝现实 15 天。
//
// 官服 11 条 m496 样本（2026-11-10～12-08，tmp/gametime/m496samples.py）的年 / 日 / 时辰 /
// 分逐条对上。
//
// 时段表 weatherchange.ini：[场景号] 多行 r=起始时辰/结束时辰;时段TTID;天气候选。场景号＝
// maplist.ini [MapList] 里资源名对应的号（客户端 terrain/weather_set.lua get_scene_id 同款：
// 配置名查不到就用资源名）。第三列是 weatherchangeitem.ini 的节名、逗号分隔、重复出现＝加权
// （真实树 113 节里只有 9 张特殊图配了：scene12–15 / 20–23 / school13）；客户端 Lua 不读这一列
// （天气由服务端的行给），本服把它当这一时段的天气候选：每段从候选里挑一档（weather.go）。

import (
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"

	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

// FileTimeEpochMs 1601-01-01 相对 1970-01-01 的毫秒差（游戏历与 WeatherRec 到期列、m2 同一个纪元）。
const FileTimeEpochMs int64 = 11644473600000

// 数据根下三张表的相对路径。
const (
	timeRuleFile  = "share/rule/weather/weatherconfig.ini"
	periodFile    = "share/rule/weather/weatherchange.ini"
	sceneListFile = "share/rule/maplist.ini"
)

// TimeRule 游戏历规则（weatherconfig.ini [TimeRule]）。
type TimeRule struct {
	SecondPerMinute int // Minute：一分（刻）＝现实多少秒
	MinutePerHour   int // Hour：一时辰多少分
	HourPerDay      int // Day：一天多少时辰
	DayPerMonth     int // Month：一月多少天
	MonthPerYear    int // Year：一年多少月
}

// defaultTimeRule 客户端表的值（表缺席 / 某键没写时的缺省）。
var defaultTimeRule = TimeRule{SecondPerMinute: 50, MinutePerHour: 6, HourPerDay: 12, DayPerMonth: 30, MonthPerYear: 12}

// GameTime 游戏历时刻。
type GameTime struct {
	Year   int // 1601 起、1 基
	Month  int // 1..Year
	Day    int // 1..Month
	Hour   int // 时辰 0..Day-1
	Minute int // 分 0..Hour-1
	Second int // 分内秒 0..Minute-1
}

// At t 这一刻的游戏历时刻（日界 / 时辰界 / 分界都落在现实时间的整秒上，与机器时区无关）。
func (r TimeRule) At(t time.Time) GameTime {
	sec := (t.UnixMilli() + FileTimeEpochMs) / 1000
	m := sec / int64(r.SecondPerMinute)
	h := m / int64(r.MinutePerHour)
	d := h / int64(r.HourPerDay)
	mo := d / int64(r.DayPerMonth)
	return GameTime{
		Year:   int(mo/int64(r.MonthPerYear)) + 1,
		Month:  int(mo%int64(r.MonthPerYear)) + 1,
		Day:    int(d%int64(r.DayPerMonth)) + 1,
		Hour:   int(h % int64(r.HourPerDay)),
		Minute: int(m % int64(r.MinutePerHour)),
		Second: int(sec % int64(r.SecondPerMinute)),
	}
}

// shichenSec 一个时辰的现实秒数。
func (r TimeRule) shichenSec() int64 { return int64(r.SecondPerMinute) * int64(r.MinutePerHour) }

// PeriodEnd p 这一段在 t 所在游戏日里的结束时刻（＝下一段的起点；跨到次日也照算）。
func (r TimeRule) PeriodEnd(t time.Time, p Period) time.Time {
	sec := (t.UnixMilli() + FileTimeEpochMs) / 1000
	dayStart := sec - sec%(r.shichenSec()*int64(r.HourPerDay))
	return time.UnixMilli((dayStart+int64(p.To+1)*r.shichenSec())*1000 - FileTimeEpochMs)
}

// Period 时段表里的一段：时辰 From..To 都用 TTID；Weather 是这一段配置的天气候选（第三列
// 原样：weatherchangeitem.ini 的节名，逗号分隔，重复出现＝加权；空＝没配）。
type Period struct {
	From, To int
	TTID     string
	Weather  string
}

// readRootText 读数据根下的文本表（合法 UTF-8 直通，否则 GB18030 转码）；缺席 / 读败 ok=false。
func readRootText(root, rel string) (string, bool) {
	raw, err := res.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return "", false
	}
	if !utf8.Valid(raw) {
		if decoded, derr := simplifiedchinese.GB18030.NewDecoder().Bytes(raw); derr == nil {
			raw = decoded
		}
	}
	return string(raw), true
}

// loadRule 读 weatherconfig.ini [TimeRule]：只认五个键，没写的留缺省。
func (c *Catalog) loadRule(root string) {
	c.rule = defaultTimeRule
	if data, ok := readRootText(root, timeRuleFile); ok {
		_ = fskit.ParseItems([]byte(data), func(section, key, value string) error {
			if !strings.EqualFold(section, "TimeRule") {
				return nil
			}
			n, err := strconv.Atoi(strings.TrimSpace(value))
			if err != nil || n <= 0 {
				return nil
			}
			switch strings.ToLower(strings.TrimSpace(key)) {
			case "minute":
				c.rule.SecondPerMinute = n
			case "hour":
				c.rule.MinutePerHour = n
			case "day":
				c.rule.HourPerDay = n
			case "month":
				c.rule.DayPerMonth = n
			case "year":
				c.rule.MonthPerYear = n
			}
			return nil
		})
	}
}

// loadPeriods 读 maplist.ini（资源名 → 场景号）与 weatherchange.ini（场景号 → 时段表）。
func (c *Catalog) loadPeriods(root string) {
	c.sceneIDs, c.periods = map[string]int{}, map[int][]Period{}
	if data, ok := readRootText(root, sceneListFile); ok {
		_ = fskit.ParseItems([]byte(data), func(section, key, value string) error {
			if !strings.EqualFold(section, "MapList") {
				return nil
			}
			id, err := strconv.Atoi(strings.TrimSpace(key))
			if err != nil || id <= 0 {
				return nil
			}
			name := strings.ToLower(strings.TrimSpace(value))
			if _, dup := c.sceneIDs[name]; !dup { // 同名重复只认首见
				c.sceneIDs[name] = id
			}
			return nil
		})
	}
	if data, ok := readRootText(root, periodFile); ok {
		_ = fskit.ParseItems([]byte(data), func(section, key, value string) error {
			if !strings.EqualFold(strings.TrimSpace(key), "r") {
				return nil
			}
			id, err := strconv.Atoi(strings.TrimSpace(section))
			if err != nil || id <= 0 {
				return nil
			}
			fields := strings.Split(value, ";")
			if len(fields) < 2 {
				return nil
			}
			bounds := strings.Split(strings.TrimSpace(fields[0]), "/")
			if len(bounds) != 2 {
				return nil
			}
			from, err1 := strconv.Atoi(strings.TrimSpace(bounds[0]))
			to, err2 := strconv.Atoi(strings.TrimSpace(bounds[1]))
			ttid := strings.TrimSpace(fields[1])
			if err1 != nil || err2 != nil || from < 0 || to < from || ttid == "" {
				return nil
			}
			weather := ""
			if len(fields) >= 3 {
				weather = strings.TrimSpace(fields[2])
			}
			c.periods[id] = append(c.periods[id], Period{From: from, To: to, TTID: ttid, Weather: weather})
			return nil
		})
	}
}

// TimeRule 游戏历规则（nil 目录 / 表缺席 / 没装载过给客户端表的缺省）。
func (c *Catalog) TimeRule() TimeRule {
	if c == nil || c.rule.SecondPerMinute <= 0 {
		return defaultTimeRule
	}
	return c.rule
}

// PeriodAt 场景资源名在 t 这一刻所在的时段与它的结束时刻。ok=false：场景不在 maplist、
// 时段表里没有它的节、或表里没有覆盖当前时辰的段（这种场景的天气行到期写 0、不换段）。
func (c *Catalog) PeriodAt(resource string, t time.Time) (Period, time.Time, bool) {
	if c == nil {
		return Period{}, time.Time{}, false
	}
	rule := c.TimeRule()
	rows := c.periods[c.sceneIDs[strings.ToLower(strings.TrimSpace(resource))]]
	hour := rule.At(t).Hour
	for _, p := range rows {
		if hour >= p.From && hour <= p.To && p.To < rule.HourPerDay {
			return p, rule.PeriodEnd(t, p), true
		}
	}
	return Period{}, time.Time{}, false
}

// PeriodWeather 这一时段配置的天气候选（Period.Weather 逐个节名查本目录；表里没有的节名丢掉，
// 重复出现保留＝按出现次数加权）。没配 / 全都查不到给 nil。
func (c *Catalog) PeriodWeather(p Period) []Preset {
	if c == nil || p.Weather == "" {
		return nil
	}
	var out []Preset
	for _, name := range strings.Split(p.Weather, ",") {
		if preset, ok := c.Lookup(name); ok {
			out = append(out, preset)
		}
	}
	return out
}

// SceneWeatherConfigured 场景的时段表里配过天气（至少一段的候选里有本目录认得的节）——这种
// 地图的天气按配置走（每段从候选里挑一档，没配的段是晴天），不参加随机轮换；其余场景照旧。
func (c *Catalog) SceneWeatherConfigured(resource string) bool {
	if c == nil {
		return false
	}
	for _, p := range c.periods[c.sceneIDs[strings.ToLower(strings.TrimSpace(resource))]] {
		if p.Weather != "" && len(c.PeriodWeather(p)) > 0 {
			return true
		}
	}
	return false
}

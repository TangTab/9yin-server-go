package weatherdata

// weatherdata.go 场景天气目录：数据根装载（唯一来源，无内嵌兜底）。
//
//	share/rule/weather/weatherchangeitem.ini   [天气键] 节（实测 98 节）
//	    txid=效果ID,效果ID     客户端天气特效（逗号分隔多个；空＝晴天）
//	    type=N                 天气类型（0 晴 … 6 大雪，另有 7-9 沙尘 / 10-11 雾 /
//	                           12-13 日月食 / 15 / 17 闪电；脚本 GetWeatherType 口径）
//	    Para=时段TTID          天气时段（sceneparastore 下的后处理参数名；
//	                           空＝沿用场景当前时段）
//	    Tips=中文说明          （GM 回显用；空回落节名）
//	    1..12=三段值           （含义未考证，本仓不读）
//
// 散文件与 rep 层经 internal/mpq/res 路径式读取（titledata 同款：合法 UTF-8
// 直通，否则 GB18030 转码）。目录 nil 安全——Lookup 回落到内建七档别名。
//
// 同一个数据根下另读三张（gametime.go：游戏历与时段表）：
//   - share/rule/weather/weatherconfig.ini   [TimeRule] 游戏历规则
//   - share/rule/weather/weatherchange.ini   [场景号] r=起始时辰/结束时辰;时段TTID;特效表
//   - share/rule/maplist.ini                 [MapList] 场景号=资源名
//     三张任一缺席只影响时段推进（PeriodAt 给 ok=false），不影响上面的预设。
//
// 内建别名（参考服 cmd/protocol-probe weather.go weatherPresets 同值）：
// clear / light_rain / medium_rain / heavy_rain / light_snow / medium_snow /
// heavy_snow；前六个有特效的别名各指向表里的一节（light_rain → tq901），
// 表里有该节时按别名取到的就是那一节的完整档（带 Para）。

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// weatherFile 天气表在数据根下的相对路径。
const weatherFile = "share/rule/weather/weatherchangeitem.ini"

// FilePath 天气表在数据根下的相对路径（诊断面）。
func FilePath() string { return weatherFile }

// Preset 一档天气预设。
type Preset struct {
	Key     string // 目录键（节名；内建别名）
	Label   string // 中文名（Tips；空时＝键名）
	TXID    string // 天气特效 ID 串（逗号分隔；空＝晴天）
	Type    uint32 // 天气类型
	TimeID  string // 天气时段 TTID（空＝沿用当前时段）
	BuiltIn bool   // 内建别名（不在表里）
	// section 内建别名在表里对应的节名（light_rain → tq901）：表在时整节以表
	// 为准。只在装载期用，对外不可见。
	section string
}

// builtin 内建七档：值就是表里对应各节的真值（缺表也能直接下发）。
var builtin = []Preset{
	{Key: "clear", Label: "晴天", BuiltIn: true},
	{Key: "light_rain", Label: "小雨", TXID: "light_rain,light_smoke", Type: 1, TimeID: "Light_rain_001", section: "tq901", BuiltIn: true},
	{Key: "medium_rain", Label: "中雨", TXID: "middling_rain,middling_lightning,middling_smoke", Type: 2, TimeID: "Middling_rain_001", section: "tq902", BuiltIn: true},
	{Key: "heavy_rain", Label: "大雨", TXID: "heavy_rain,heavy_lightning,heavy_smoke", Type: 3, TimeID: "Heavy_rain_001", section: "tq903", BuiltIn: true},
	{Key: "light_snow", Label: "小雪", TXID: "light_snow,light_smoke", Type: 4, TimeID: "Light_snow_001", section: "tq904", BuiltIn: true},
	{Key: "medium_snow", Label: "中雪", TXID: "middling_snow,middling_smoke", Type: 5, TimeID: "Middling_snow_001", section: "tq905", BuiltIn: true},
	{Key: "heavy_snow", Label: "大雪", TXID: "heavy_snow,heavy_smoke/middling_snow,middling_smoke", Type: 6, TimeID: "Heavy_snow_001", section: "tq906", BuiltIn: true},
}

// Catalog 天气目录（装载一次，进程生命周期只读；nil 安全）。
type Catalog struct {
	presets []Preset          // 表节（键名序）＋内建别名（类型序）
	byKey   map[string]Preset // 小写键 → 预设
	Root    string            // 胜出的数据根（诊断面）
	Missing bool              // 天气表缺席（只剩内建七档）
	// 游戏历与时段表（gametime.go）：时段推进只对「在 maplist 里、时段表里有节」的场景生效。
	rule     TimeRule         // 零值＝没装载过（TimeRule() 给缺省）
	sceneIDs map[string]int   // 资源名（小写）→ 场景号
	periods  map[int][]Period // 场景号 → 时段表（文件序）
}

// Clear 晴天档（场景天气的初值）。
func Clear() Preset { return builtin[0] }

// LoadRoot 数据根装载。root 空或表缺席不报错——返回只带内建七档的目录并置
// Missing（天气是表现层功能，缺表不该挡启动）。
func LoadRoot(root string) *Catalog {
	c := &Catalog{byKey: map[string]Preset{}, Root: root}
	if strings.TrimSpace(root) == "" {
		c.Missing = true
	} else if raw, err := res.ReadFile(filepath.Join(root, filepath.FromSlash(weatherFile))); err != nil {
		c.Missing = true
	} else {
		if !utf8.Valid(raw) {
			if decoded, derr := simplifiedchinese.GB18030.NewDecoder().Bytes(raw); derr == nil {
				raw = decoded
			}
		}
		c.parse(string(raw))
	}
	c.loadRule(root)
	c.loadPeriods(root)
	c.finish()
	return c
}

// parse 解析天气表：[节] txid= / type= / Para= / Tips=。没有特效的节不进目录
// （参考服同口径：客户端原生路径会忽略首参为空的 WeatherRec 更新）。
func (c *Catalog) parse(text string) {
	var order []string
	byName := map[string]*Preset{}
	current := ""
	for line := range splitLines(text) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "//") || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			name := strings.TrimSpace(line[1 : len(line)-1])
			current = strings.ToLower(name)
			if current == "" {
				continue
			}
			if byName[current] == nil { // 同名重复节只认首见（官方 CIniFile 口径）
				byName[current] = &Preset{Key: name}
				order = append(order, current)
			}
			continue
		}
		preset := byName[current]
		if preset == nil {
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if !found {
			continue
		}
		key, value = strings.ToLower(strings.TrimSpace(key)), strings.TrimSpace(value)
		switch key {
		case "txid":
			preset.TXID = value
		case "type":
			t, _ := strconv.ParseUint(value, 10, 32)
			preset.Type = uint32(t)
		case "para":
			preset.TimeID = value
		case "tips":
			preset.Label = value
		}
	}
	for _, name := range order {
		preset := *byName[name]
		if preset.TXID == "" {
			continue
		}
		if preset.Label == "" {
			preset.Label = preset.Key
		}
		c.presets = append(c.presets, preset)
	}
	sort.Slice(c.presets, func(i, j int) bool { return c.presets[i].Key < c.presets[j].Key })
}

// finish 建索引：内建别名逐个落位——它在表里对应的节在位时整节以表为准
// （特效 / 类型 / 时段 / 带了 Tips 的中文名），键名与内建标记仍是别名的；其余表节
// 跟在后面。与别名同名的表节只留别名那一条。
func (c *Catalog) finish() {
	sections := map[string]Preset{}
	for _, p := range c.presets {
		sections[strings.ToLower(p.Key)] = p
	}
	merged := make([]Preset, 0, len(builtin)+len(c.presets))
	byKey := make(map[string]Preset, len(builtin)+len(c.presets))
	for _, p := range builtin {
		if section, ok := sections[p.section]; ok && p.section != "" {
			key, label := p.Key, p.Label
			p = section
			p.Key, p.BuiltIn, p.section = key, true, ""
			if section.Label == section.Key {
				p.Label = label // 表节没写 Tips：中文名留别名自己的
			}
		}
		merged = append(merged, p)
		byKey[strings.ToLower(p.Key)] = p
	}
	for _, p := range c.presets {
		if _, isAlias := byKey[strings.ToLower(p.Key)]; isAlias {
			continue
		}
		merged = append(merged, p)
		byKey[strings.ToLower(p.Key)] = p
	}
	c.presets, c.byKey = merged, byKey
}

// Lookup 按键取预设（大小写不敏感；nil 目录 / 未知键 ok=false）。
func (c *Catalog) Lookup(key string) (Preset, bool) {
	if c == nil {
		return Preset{}, false
	}
	p, ok := c.byKey[strings.ToLower(strings.TrimSpace(key))]
	return p, ok
}

// All 全量预设（GM 列举用；内建别名按类型序在前、表节按键名序在后；返回
// 内部切片，调用方勿改）。
func (c *Catalog) All() []Preset {
	if c == nil {
		return builtin
	}
	return c.presets
}

// Len 目录条数。
func (c *Catalog) Len() int { return len(c.All()) }

// splitLines 按行迭代（\r\n/\n）。
func splitLines(s string) func(func(string) bool) {
	return func(yield func(string) bool) {
		for len(s) > 0 {
			i := strings.IndexByte(s, '\n')
			var line string
			if i < 0 {
				line, s = s, ""
			} else {
				line, s = s[:i], s[i+1:]
			}
			line = strings.TrimSuffix(line, "\r")
			if !yield(line) {
				return
			}
		}
	}
}

// String 诊断面：键（中文 / 类型 / 特效 / 时段）。
func (p Preset) String() string {
	return fmt.Sprintf("%s（%s / type=%d / txid=%s / para=%s）", p.Key, p.Label, p.Type, p.TXID, p.TimeID)
}

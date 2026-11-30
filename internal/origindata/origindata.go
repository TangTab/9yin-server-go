package origindata

// origindata.go 身份（Origin）系统数据面：数据根装载（唯一来源＝服务端
// share/task/origin/ 自带表，无内嵌、无构建产物），四文件——
//
//	origin.ini       身份主表：[身份id] 节（ActiveConditions/GetConditions/
//	                 Level/Type1/Type2…；服务端只取 GetConditions——& 连接
//	                 的领取条件 ID，refresh_origin_condition 参数）
//	prize_item.ini   [身份id] r=<物品ConfigID>,<数量>（空占位 r=,1 / r= 丢弃；
//	                 缺数量=1）
//	prize_title.ini  [身份id] r=<称号id>（可多条，重复去重）
//	prize_prop.ini   [身份id] r=<属性名>,<数值>（repute_* 声望、其余
//	                 Faculty/MarryScore 等暂只留痕）
//
// 散文件与 rep 层经 internal/mpq/res 路径式读取（UTF-8/GBK 自适应）——
// 正式服 Res（origin/prize 全表在 data001.rep 层）、测试走 testdata 的
// b 层 rep（同在 b002）。origin.ini 缺席＝空目录（ensureAll 空转、领奖查
// 空表，安全降级）；prize 表缺席同理。

import (
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// Origin 一条身份（瘦面：仅服务端要用的字段）。
type Origin struct {
	ID    int32   `json:"id"`
	Group string  `json:"group,omitempty"` // Type2 分组键（school_wulin_1 等；GM 展示用）
	Get   []int32 `json:"get,omitempty"`   // 领取条件 ID（GetConditions & 拆分；refresh_origin_condition 参数）
}

// PrizeItem 一件物品奖励。
type PrizeItem struct {
	ConfigID string
	Amount   int32
}

// PrizeProp 一条属性奖励。
type PrizeProp struct {
	Name  string
	Value int32
}

// Catalog 身份目录 + 领奖表（nil 安全——查询面回落空）。
type Catalog struct {
	origins []Origin
	byID    map[int32]Origin
	items   map[int32][]PrizeItem
	titles  map[int32][]int32
	props   map[int32][]PrizeProp
	source  string // 装载来源（trace 用）
}

// Load 数据根装载：share/task/origin/ 四文件；文件缺席按空面降级
// （source 标 root/empty 供 trace）。
func Load(root string) *Catalog {
	c := &Catalog{
		byID:   map[int32]Origin{},
		items:  map[int32][]PrizeItem{},
		titles: map[int32][]int32{},
		props:  map[int32][]PrizeProp{},
	}
	if strings.TrimSpace(root) == "" {
		c.source = "empty"
		return c
	}
	dir := filepath.Join(root, "share", "task", "origin")
	c.origins = parseOrigins(readRoot(dir, "origin.ini"))
	for _, o := range c.origins {
		c.byID[o.ID] = o
	}
	parsePrizeItems(c.items, readRoot(dir, "prize_item.ini"))
	parsePrizeTitles(c.titles, readRoot(dir, "prize_title.ini"))
	parsePrizeProps(c.props, readRoot(dir, "prize_prop.ini"))
	c.source = root
	if len(c.origins) == 0 && len(c.items) == 0 && len(c.titles) == 0 {
		c.source = "empty"
	}
	return c
}

// parseOrigins origin.ini 主表：[id] 节 GetConditions=<c>&<c>…（领取条件）
// 与 Type2=<分组键>；其余字段（ActiveConditions/Level/Type1/3/4…）不取。
func parseOrigins(raw string) []Origin {
	var origins []Origin
	var current *Origin
	flush := func() {
		if current != nil && current.ID > 0 {
			origins = append(origins, *current)
		}
		current = nil
	}
	for line := range splitLines(raw) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "//") || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			flush()
			id, err := strconv.ParseInt(strings.TrimSpace(line[1:len(line)-1]), 10, 32)
			if err != nil {
				continue // 非数字节（注释/保留节）跳过
			}
			current = &Origin{ID: int32(id)}
			continue
		}
		if current == nil {
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if !found {
			continue
		}
		switch strings.TrimSpace(key) {
		case "GetConditions":
			for _, part := range strings.Split(value, "&") {
				if c, err := strconv.ParseInt(strings.TrimSpace(part), 10, 32); err == nil && c > 0 {
					current.Get = append(current.Get, int32(c))
				}
			}
		case "Type2":
			current.Group = strings.TrimSpace(value)
		}
	}
	flush()
	return origins
}

var (
	cacheMu   sync.Mutex
	cacheKey  string
	cacheInst *Catalog
)

// LoadCached 进程级缓存（按根串键；重复根直接返回）。
func LoadCached(root string) *Catalog {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	if cacheInst != nil && cacheKey == root {
		return cacheInst
	}
	cacheKey, cacheInst = root, Load(root)
	return cacheInst
}

// ResetCache 清缓存（测试缝）。
func ResetCache() {
	cacheMu.Lock()
	cacheKey, cacheInst = "", nil
	cacheMu.Unlock()
}

// Lookup 按身份 id 查目录条目。
func (c *Catalog) Lookup(id int32) (Origin, bool) {
	if c == nil {
		return Origin{}, false
	}
	o, ok := c.byID[id]
	return o, ok
}

// IDs 全部身份 id（ensureAllOriginsActivated 用；目录序）。
func (c *Catalog) IDs() []int32 {
	if c == nil {
		return nil
	}
	ids := make([]int32, len(c.origins))
	for i, o := range c.origins {
		ids[i] = o.ID
	}
	return ids
}

// Len 目录条数。
func (c *Catalog) Len() int {
	if c == nil {
		return 0
	}
	return len(c.origins)
}

// Source 装载来源（trace/GM 用）。
func (c *Catalog) Source() string {
	if c == nil {
		return "nil"
	}
	return c.source
}

// PrizeItems / PrizeTitles / PrizeProps 三张领奖表查询。
func (c *Catalog) PrizeItems(id int32) []PrizeItem {
	if c == nil {
		return nil
	}
	return c.items[id]
}

func (c *Catalog) PrizeTitles(id int32) []int32 {
	if c == nil {
		return nil
	}
	return c.titles[id]
}

func (c *Catalog) PrizeProps(id int32) []PrizeProp {
	if c == nil {
		return nil
	}
	return c.props[id]
}

// ---- 解析 ----

// parsePrizeItems r=<configID>,<数量>；返回是否读到有效内容。
func parsePrizeItems(out map[int32][]PrizeItem, raw string) bool {
	any := false
	sections(raw, func(id int32, key, value string) {
		if key != "r" {
			return
		}
		configID, amount, _ := strings.Cut(value, ",")
		configID = strings.TrimSpace(configID)
		if configID == "" {
			return // 空占位行（r=,1 / r=,）
		}
		n := int32(1)
		if v, err := strconv.ParseInt(strings.TrimSpace(amount), 10, 32); err == nil && v > 0 {
			n = int32(v)
		}
		out[id] = append(out[id], PrizeItem{ConfigID: configID, Amount: n})
		any = true
	})
	return any
}

// parsePrizeTitles r=<称号id>（重复去重）。
func parsePrizeTitles(out map[int32][]int32, raw string) bool {
	any := false
	sections(raw, func(id int32, key, value string) {
		if key != "r" {
			return
		}
		t, err := strconv.ParseInt(strings.TrimSpace(value), 10, 32)
		if err != nil || t <= 0 {
			return
		}
		for _, have := range out[id] {
			if have == int32(t) {
				return
			}
		}
		out[id] = append(out[id], int32(t))
		any = true
	})
	return any
}

// parsePrizeProps r=<属性名>,<数值>。
func parsePrizeProps(out map[int32][]PrizeProp, raw string) bool {
	any := false
	sections(raw, func(id int32, key, value string) {
		if key != "r" {
			return
		}
		name, num, _ := strings.Cut(value, ",")
		name = strings.TrimSpace(name)
		if name == "" {
			return
		}
		v, err := strconv.ParseInt(strings.TrimSpace(num), 10, 32)
		if err != nil {
			return
		}
		out[id] = append(out[id], PrizeProp{Name: name, Value: int32(v)})
		any = true
	})
	return any
}

// sections 逐节逐行回调：节头 [数字]=id（非数字节跳过），行 key=value
// （key 大小写不敏感、TrimSpace）。
func sections(raw string, visit func(id int32, key, value string)) {
	section := int64(-1)
	for line := range splitLines(raw) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "//") || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			id, err := strconv.ParseInt(strings.TrimSpace(line[1:len(line)-1]), 10, 32)
			if err != nil {
				section = -1
				continue
			}
			section = id
			continue
		}
		if section < 0 {
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if !found {
			continue
		}
		visit(int32(section), strings.ToLower(strings.TrimSpace(key)), strings.TrimSpace(value))
	}
}

// readRoot 数据根表读取（res 路径式；UTF-8 直通否则 GB18030）。缺席返回
// 空串（调用方按空面降级）。
func readRoot(dir, name string) string {
	raw, err := res.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return ""
	}
	if !utf8.Valid(raw) {
		if decoded, derr := simplifiedchinese.GB18030.NewDecoder().Bytes(raw); derr == nil {
			raw = decoded
		}
	}
	return string(raw)
}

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

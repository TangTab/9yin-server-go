// Package wujidata 武技表（share/skill/jingmai/wuji_info.ini、wuji.ini、
// wuji_activate.ini；客户端武技面板 form_wuxue_wuji_new.lua 读的是同一批档）。
//
//	wuji_info.ini  [wuji_wear_type]      武技类型 → 穿戴栏（1 连招 / 2 打断 → 栏 1；
//	                                     3 增强 → 栏 2；4 外观特效动作 → 栏 3 激活栏）
//	               [wuji_learn]         武技ID=名字,类型,所属技能StaticData,等级分组
//	               [wuji_level]         等级分组 → 武技ID 清单
//	               [wuji_default_learn] 默认学会的武技
//	wuji.ini       [wuji_info]          重置收费（修为）：ResetWuJi 清一栏 / ResetSlot
//	                                     重置全部格 / ResetSingle 清一格（ResetCost 与
//	                                     ResetSlot 同值、没有对应动作，不读）
//	               [wujibox_need]       格序 → 解锁要的武技点（64 格：1–6 免，7＝1，
//	                                     8–32＝2，33–58＝4，59–64＝8；合计 203）
//	wuji_activate.ini [wuji_action]     特效类武技 = 激活分组,技能StaticData,动作名
//	                  [wuji_group]      激活分组 → 武技清单（同组只能激活一个）
//	                  [wuji_replace_skill] 武技ID=被替换技能,条件ID,替换技能[,条件ID,替换技能…]
//
// 栏的格数（客户端写死）：栏 1 一页 8 格；栏 2 四页 × 16 格共 64 格（格下标跨页连续）。
// 数取自 form_wuxue_skill.lua（WUJI_NUM=8、WUJI_EFFECT_NUM=16、WUJI_PAGE_TOTAL_NUM=4，
// custom_handler.lua 的 on_wuji_msg 只派给它）；同目录的 form_wuxue_wuji_new.lua 是 8×3
// 的旧窗，没有任何入口引用，不算。
package wujidata

import (
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

// 数据文件（相对数据根）。
const (
	InfoFile     = "share/skill/jingmai/wuji_info.ini"
	ConfigFile   = "share/skill/jingmai/wuji.ini"
	ActivateFile = "share/skill/jingmai/wuji_activate.ini"
)

// 武技类型（wuji_learn 第 2 列）。
const (
	KindCombo     int32 = 1 // 连招
	KindInterrupt int32 = 2 // 打断
	KindEnhance   int32 = 3 // 增强
	KindEffect    int32 = 4 // 外观特效动作
)

// 栏。
const (
	BarCombo        int32 = 1  // 连招 / 打断穿戴栏（8 格）
	BarEnhance      int32 = 2  // 增强穿戴栏（4 页 × 16 格）
	BarEffect       int32 = 3  // 特效激活栏（位图，不下发格子）
	PageSlots             = 8  // 栏 1 每页格数
	EffectPageSlots       = 16 // 栏 2 每页格数
)

// BarSlots 各栏的格数（下标＝栏号）。真表 wujibox_need 正好 64 档，与栏 2 的 64 格对上。
var BarSlots = [...]int{0, PageSlots, 4 * EffectPageSlots, 0}

// Replace 一条替换：穿戴 / 激活这个武技后，技能 Skill 满足条件 Cond 时换成 Variant。
type Replace struct {
	Skill   string
	Cond    int32
	Variant string
}

// Def 一个武技。
type Def struct {
	ID       int32
	Name     string
	Kind     int32
	Static   int32
	Group    int32 // 等级分组（wuji_learn 第 4 列）
	Bar      int32 // 穿戴栏；特效类（栏 3）靠激活
	ActGroup int32 // 激活分组（wuji_action；同组只能激活一个）
	Replaces []Replace
}

// Catalog 武技目录。
type Catalog struct {
	defs           map[int32]*Def
	defaultLearned []int32
	slotNeed       map[int]int32
	variant        map[string]int32 // 替换技能 → 武技
	maxID          int32            // 最大的武技号（位图行数按它算）
	resetBar       int32
	resetSlots     int32
	resetSingle    int32
}

// Def 按 ID 取武技。
func (c *Catalog) Def(id int32) (Def, bool) {
	if c == nil || id == 0 {
		return Def{}, false
	}
	d := c.defs[id]
	if d == nil {
		return Def{}, false
	}
	return *d, true
}

// Len 武技条数。
func (c *Catalog) Len() int {
	if c == nil {
		return 0
	}
	return len(c.defs)
}

// DefaultLearned 默认学会的武技（wuji_default_learn 的 Learn 行）。
func (c *Catalog) DefaultLearned() []int32 {
	if c == nil {
		return nil
	}
	return append([]int32(nil), c.defaultLearned...)
}

// SlotNeed 第 slot 格（1 起）解锁要的武技点；表里没给按 0。
func (c *Catalog) SlotNeed(slot int) int32 {
	if c == nil {
		return 0
	}
	return c.slotNeed[slot]
}

// Cost 重置收费（修为）：bar＝清一栏、slots＝重置全部格、single＝清一格。
func (c *Catalog) Cost() (bar, slots, single int32) {
	if c == nil {
		return 0, 0, 0
	}
	return c.resetBar, c.resetSlots, c.resetSingle
}

// WuJiOfVariant 某个技能是不是武技的替换技能；是则返回武技 ID。
func (c *Catalog) WuJiOfVariant(skill string) (int32, bool) {
	if c == nil || skill == "" {
		return 0, false
	}
	id, ok := c.variant[strings.ToLower(skill)]
	return id, ok
}

// BitmapRows 已学 / 激活位图的行数：行＝(号−1)/32，0 行到最大号所在行都算上（空目录 0 行）。
// 每次都按整段行数推，客户端那张「行号 → 位图」的表才会被整段覆盖（只推有值的行，
// 取消到空时旧位留在客户端）。
func (c *Catalog) BitmapRows() int {
	if c == nil || c.maxID < 1 {
		return 0
	}
	return int((c.maxID-1)/32) + 1
}

// ActGroupMembers 激活分组里的全部武技（升序；同组互斥：激活一个要取消同组其余的）。
func (c *Catalog) ActGroupMembers(group int32) []int32 {
	if c == nil || group == 0 {
		return nil
	}
	var out []int32
	for id, d := range c.defs {
		if d.ActGroup == group {
			out = append(out, id)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// ---- 装载 ----

func read(root, rel string) []byte {
	data, err := res.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return nil
	}
	if !utf8.Valid(data) {
		if decoded, derr := simplifiedchinese.GB18030.NewDecoder().Bytes(data); derr == nil {
			data = decoded
		}
	}
	return data
}

// sections 把 INI 文本切成 节名 → 行（去掉 // 注释与空行；GBK 名字列不解码也不碍事）。
func sections(data []byte) map[string][]string {
	out := map[string][]string{}
	name := ""
	for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r", ""), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "//") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			name = strings.ToLower(strings.TrimSpace(line[1 : len(line)-1]))
			continue
		}
		if name != "" {
			out[name] = append(out[name], line)
		}
	}
	return out
}

func split(line string, n int) []string {
	if i := strings.IndexByte(line, '='); i >= 0 {
		line = line[i+1:]
	}
	fields := strings.Split(line, ",")
	for len(fields) < n {
		fields = append(fields, "")
	}
	return fields
}

func atoi(s string) int32 {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}
	return int32(n)
}

// Parse 从三份 INI 文本构建目录（文本可为 nil＝该档缺席）。
func Parse(info, config, activate []byte) *Catalog {
	c := &Catalog{defs: map[int32]*Def{}, slotNeed: map[int]int32{}, variant: map[string]int32{}}
	// 栏映射。
	bars := map[int32]int32{KindCombo: BarCombo, KindInterrupt: BarCombo, KindEnhance: BarEnhance, KindEffect: BarEffect}
	is := sections(info)
	for _, line := range is["wuji_wear_type"] {
		k, v, _ := strings.Cut(line, "=")
		if kind, bar := atoi(k), atoi(v); kind != 0 && bar != 0 {
			bars[kind] = bar
		}
	}
	// 武技清单。
	for _, line := range is["wuji_learn"] {
		id := atoi(strings.SplitN(line, "=", 2)[0])
		f := split(line, 4)
		if id == 0 {
			continue
		}
		d := &Def{ID: id, Name: strings.TrimSpace(f[0]), Kind: atoi(f[1]), Static: atoi(f[2]), Group: atoi(f[3])}
		d.Bar = bars[d.Kind]
		c.defs[id] = d
		if id > c.maxID {
			c.maxID = id
		}
	}
	// 默认学会。
	for _, line := range is["wuji_default_learn"] {
		if !strings.HasPrefix(strings.ToLower(line), "learn=") {
			continue
		}
		for _, field := range strings.Split(line[6:], ",") {
			if id := atoi(field); id != 0 {
				c.defaultLearned = append(c.defaultLearned, id)
			}
		}
	}
	// 收费与格价。
	cs := sections(config)
	for _, line := range cs["wuji_info"] {
		k, v, _ := strings.Cut(line, "=")
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "resetwuji":
			c.resetBar = atoi(v)
		case "resetslot":
			c.resetSlots = atoi(v)
		case "resetsingle":
			c.resetSingle = atoi(v)
		}
	}
	for _, line := range cs["wujibox_need"] {
		k, v, ok := strings.Cut(line, "=")
		if slot := atoi(k); ok && slot > 0 {
			c.slotNeed[int(slot)] = atoi(v)
		}
	}
	// 激活分组与替换技能。
	as := sections(activate)
	for _, line := range as["wuji_action"] {
		id := atoi(strings.SplitN(line, "=", 2)[0])
		if d := c.defs[id]; d != nil {
			d.ActGroup = atoi(split(line, 1)[0])
		}
	}
	// 替换技能：武技ID=被替换技能,条件ID,替换技能[,条件ID,替换技能…]——首格是被替换的
	// 技能，其后「条件, 替换技能」成对出现（换出来的变体可以有多个）。
	for _, line := range as["wuji_replace_skill"] {
		k, v, ok := strings.Cut(line, "=")
		d := c.defs[atoi(k)]
		if !ok || d == nil {
			continue
		}
		cells := strings.Split(v, ",")
		skill := strings.TrimSpace(cells[0])
		for i := 1; i+1 < len(cells); i += 2 {
			r := Replace{Skill: skill, Cond: atoi(cells[i]), Variant: strings.TrimSpace(cells[i+1])}
			d.Replaces = append(d.Replaces, r)
			if r.Variant != "" {
				c.variant[strings.ToLower(r.Variant)] = d.ID
			}
		}
	}
	return c
}

// ---- 进程级缓存（数据根锚定；Override 优先） ----

var (
	mu        sync.Mutex
	rootTried string
	cached    *Catalog
	override  *Catalog
)

// LoadRoot 读数据根下的三份档。
func LoadRoot(root string) *Catalog {
	if root == "" {
		return nil
	}
	return Parse(read(root, InfoFile), read(root, ConfigFile), read(root, ActivateFile))
}

// Cached 按数据根缓存一份（root 空时每次重读——数据根可能稍后才可解析）。
func Cached(root string) *Catalog {
	mu.Lock()
	defer mu.Unlock()
	if override != nil {
		return override
	}
	if root == "" || root != rootTried {
		cached = LoadRoot(root)
		rootTried = root
	}
	return cached
}

// Override 测试缝：非 nil 时目录直接用它。
func Override(c *Catalog) {
	mu.Lock()
	override = c
	mu.Unlock()
}

// ResetCache 清缓存与测试缝。
func ResetCache() {
	mu.Lock()
	rootTried, cached, override = "", nil, nil
	mu.Unlock()
}

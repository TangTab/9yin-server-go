// Package clonedata 副本（禁地 CloneScene）数据层：share\clone 三张表＋
// 入口门（door_data.ini）＋倒计时（timelimit.ini）＋服务端补位表
// （clone_boss_spawn.xml）的装载、查询与开放门槛。
//
// 设计书 docs/combat/副本系统模型设计书.md §四（数据源）与 §6.6（补位表）。
// 编码：share\clone\*.ini / door_data.ini / timelimit.ini 是 GBK（sharedata.
// ReadTextFile 自适应）；补位表 XML 是 UTF-8 服务端私有文件（缺省不存在＝
// 空表，不算装载失败）。
package clonedata

import (
	"errors"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/npcdata"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
)

// Col 一关（clonecolinfo 节）。
type Col struct {
	ID         string // 关号（节名）
	Boss       string // col_boss（空＝关链没写 Boss）
	BossDrop   string // boss_drop 首档「包名,数」（M6 再细分档位）
	Award      string // col_award 原文（区间→包名,数）
	LiveGroove string // col_livegroove 原文（三档）
}

// Level 一个难度档（cloneinfo 门槛 + clonecolset 关链）。
type Level struct {
	N          int // 1..4
	PowerLevel int // 实力门槛（cloneinfo；200＝该档未开放，A9 裁决口径）
	Cols       []Col
}

// EntryLanding 入口门落点（door_data.ini 的 [1000]+ 节）。
type EntryLanding struct {
	DoorSection int
	Pos         [4]float64
}

// Limit 整本倒计时（timelimit.ini 的 <基名>_timelimit 节）。
type Limit struct {
	Section string
	Title   int // Dest_Title（文案号）
	Timer   int // 秒
}

// Definition 一个副本配置。
type Definition struct {
	Config  string // ini\scene\clone003（表节名 / roleState.Scene 形态）
	Dir     string // clone003（摆放目录名）
	Desc    string
	SceneID int // scenes.ini 首节号（-1＝未收录）
	Levels  [5]*Level
	Entry   *EntryLanding
	Limit   *Limit
}

// Catalog 一份装载结果（按数据根缓存）。
type Catalog struct {
	root           string
	byConfig       map[string]*Definition // 配置串小写
	byDir          map[string]*Definition // 目录名小写
	defs           []*Definition
	fills          []FillRow // 补位表（clone_boss_spawn.xml）
	placedLock     sync.Mutex
	placedOnce     sync.Once
	placed         map[string]map[string]bool // 目录名小写 → 摆放过的模板 ID 集
	bossOnce       sync.Once
	bossAttrs      map[string]map[string]string // Boss 模板单表（bossnpc.txt；spawnfill.go）
	maxPlayersLock sync.Mutex
	maxPlayersOnce sync.Once
	maxPlayers     map[string][5]int // 配置串小写 → 各档 MaxPlayers（clonescenedesc.ini）
}

var (
	catalogMu    sync.Mutex
	catalogCache = map[string]*Catalog{}
)

// Of 按数据根取目录（缓存；装载失败或根缺席＝空目录，容缺不报错——
// 数据没铺的机器上副本入口自然全关）。
func Of(root string) *Catalog {
	if root == "" {
		return &Catalog{}
	}
	catalogMu.Lock()
	defer catalogMu.Unlock()
	key := strings.ToLower(filepath.Clean(root))
	if c, ok := catalogCache[key]; ok {
		return c
	}
	c, err := Load(root)
	if err != nil {
		c = &Catalog{root: root}
	}
	catalogCache[key] = c
	return c
}

// ResetCache 清目录缓存（测试面；含补位表重载）。
func ResetCache() {
	catalogMu.Lock()
	catalogCache = map[string]*Catalog{}
	catalogMu.Unlock()
}

// Load 全量装载（不缓存；一般走 Of）。
func Load(root string) (*Catalog, error) {
	c := &Catalog{root: root, byConfig: map[string]*Definition{}, byDir: map[string]*Definition{}}
	info, err := parseINI(filepath.Join(root, "share", "clone", "cloneinfo.ini"))
	if err != nil {
		return nil, err
	}
	colset, err := parseINI(filepath.Join(root, "share", "clone", "clonecolset.ini"))
	if err != nil {
		return nil, err
	}
	colinfo, err := parseINI(filepath.Join(root, "share", "clone", "clonecolinfo.ini"))
	if err != nil {
		return nil, err
	}
	doors, err := parseINI(filepath.Join(root, "share", "rule", "door_data.ini"))
	if err != nil {
		return nil, err
	}
	limits, err := parseINI(filepath.Join(root, "share", "rule", "timelimit.ini"))
	if err != nil {
		return nil, err
	}
	for config, keys := range info {
		def := &Definition{Config: config, SceneID: -1}
		def.Dir = lastSegment(config)
		def.Desc = keys["Desc"]
		if id, ok := npcdata.SceneIndexOfDir(root, def.Dir); ok {
			def.SceneID = int(id)
		}
		for n := 1; n <= 4; n++ {
			level := &Level{N: n}
			level.PowerLevel = atoiDefault(keys[levelKey(n)], 0)
			for _, colID := range splitList(colset[config][levelColKey(n)]) {
				col := Col{ID: colID}
				row := colinfo[colID]
				col.Boss = strings.TrimSpace(row["col_boss"])
				col.BossDrop = firstPack(row["boss_drop"])
				col.Award = strings.TrimSpace(row["col_award"])
				col.LiveGroove = strings.TrimSpace(row["col_livegroove"])
				level.Cols = append(level.Cols, col)
			}
			def.Levels[n] = level
		}
		def.Entry = entryLanding(doors, config)
		def.Limit = parseLimit(limits, def.Dir)
		c.byConfig[strings.ToLower(config)] = def
		c.byDir[strings.ToLower(def.Dir)] = def
		c.defs = append(c.defs, def)
	}
	c.fills = loadFills(filepath.Join(root, "ini", "Scene", "clone_boss_spawn.xml"))
	return c, nil
}

// ByConfig 按配置串查（大小写不敏感）。
func (c *Catalog) ByConfig(config string) *Definition { return c.byConfig[strings.ToLower(config)] }

// ByDir 按摆放目录名查（大小写不敏感）。
func (c *Catalog) ByDir(dir string) *Definition { return c.byDir[strings.ToLower(dir)] }

// Definitions 全部配置（cloneinfo 节序）。
func (c *Catalog) Definitions() []*Definition { return c.defs }

// Root 数据根。
func (c *Catalog) Root() string { return c.root }

// SourceIDOf 该难度的场景 SourceID（0x0B / clone_rec_save c0；暮色抓包
// §四）：scenes.ini 里 Script=CloneScene 的变体节按节号升序，难度 N 取第
// N 个（clone003 难度 3 → 206）。无变体回落 scenes.ini 首节号，再没有 -1。
func (c *Catalog) SourceIDOf(def *Definition, level int) int {
	if def == nil {
		return -1
	}
	if level < 1 {
		level = 1
	}
	variants := npcdata.CloneVariantIndexes(c.root, def.Dir)
	if len(variants) == 0 {
		return def.SceneID
	}
	if level > len(variants) {
		level = len(variants)
	}
	return variants[level-1]
}

// FillRows 补位表全行（clone_boss_spawn.xml 装载序）。
func (c *Catalog) FillRows() []FillRow { return c.fills }

// FillRow 查（目录, Boss, 难度）的生效行：难度精确行优先，空 Level 通用行
// 兜底（A19：候选与已确认同样生效——Confirm 只是标签）。
func (c *Catalog) FillRow(dir, boss string, level int) *FillRow {
	var generic *FillRow
	for i := range c.fills {
		row := &c.fills[i]
		if !strings.EqualFold(row.Scene, dir) || !strings.EqualFold(row.Boss, boss) {
			continue
		}
		lv := atoiDefault(row.Level, 0)
		if lv == level {
			return row
		}
		if lv == 0 && generic == nil {
			generic = row
		}
	}
	return generic
}

// placedOf 目录里摆放过的模板 ID 集（npcfeed 摆放档全行——含被 eligible
// 闸拦的 EventNpc 行；锚点解析要用它们）。
func (c *Catalog) placedOf(dir string) map[string]bool {
	c.placedOnce.Do(func() {
		c.placed = map[string]map[string]bool{}
	})
	key := strings.ToLower(dir)
	c.placedLock.Lock()
	set, ok := c.placed[key]
	c.placedLock.Unlock()
	if ok {
		return set
	}
	set = map[string]bool{}
	if placements, err := npcfeed.LoadPlacements(c.root, dir); err == nil {
		for _, p := range placements {
			set[strings.ToLower(p.ID)] = true
		}
	}
	c.placedLock.Lock()
	c.placed[key] = set
	c.placedLock.Unlock()
	return set
}

// BossOrigin 关 Boss 的来处：placed（摆放里，静态或刷新器）/ fill（补位行）
// / none（无——A18：不揭示、该档不开放，不回落）。
func (c *Catalog) BossOrigin(dir, boss string, level int) string {
	if boss == "" {
		return "none" // 关链没写 Boss（孔雀山庄困难 5 关那类）
	}
	if c.placedOf(dir)[strings.ToLower(boss)] {
		return "placed"
	}
	if row := c.FillRow(dir, boss, level); row != nil {
		return "fill"
	}
	return "none"
}

// LevelOpen 开放门槛（§6.3 五级解析里的门槛面）：入口落点在＋该档没被
// cloneinfo 标 200＋每关 Boss 有来处（placed / fill）。返回 false 时给出
// 第一条不过的原因。
func (c *Catalog) LevelOpen(def *Definition, level int) (bool, string) {
	if def == nil {
		return false, "unknown config"
	}
	if level < 1 || level > 4 || def.Levels[level] == nil {
		return false, "bad level"
	}
	if def.Entry == nil {
		return false, "无入口门落点（door_data）"
	}
	if def.Levels[level].PowerLevel >= 200 {
		return false, "该档未开放（cloneinfo 门槛 200）"
	}
	for _, col := range def.Levels[level].Cols {
		if origin := c.BossOrigin(def.Dir, col.Boss, level); origin == "none" {
			if col.Boss == "" {
				return false, "关 " + col.ID + " 关链没写 Boss"
			}
			return false, "关 " + col.ID + " 的 Boss " + col.Boss + " 无来处（不在摆放、无补位行）"
		}
	}
	return true, ""
}

// IsCloneScene 存档守卫：配置串是副本配置（登录回落出生点用，§6.4）。
func (c *Catalog) IsCloneScene(config string) bool { return c.ByConfig(config) != nil }

// MaxPlayersOf 菜单 cnt（A7＝clonescenedesc.ini 的 MaxPlayers，人数口径）：
// 客户端表 ini\ui\clonescene\clonescenedesc.ini，服务端数据根没铺时全部
// 回落 1（A7「不在列表里的副本发 1」）。按 ConfigID 匹配，MaxPlayers1..4。
func (c *Catalog) MaxPlayersOf(def *Definition, level int) int {
	if def == nil || level < 1 || level > 4 {
		return 1
	}
	c.maxPlayersOnce.Do(func() {
		c.maxPlayers = map[string][5]int{}
		rows, err := parseINI(filepath.Join(c.root, "ini", "ui", "clonescene", "clonescenedesc.ini"))
		if err != nil {
			return
		}
		for _, row := range rows {
			config := strings.TrimSpace(row["ConfigID"])
			if config == "" {
				continue
			}
			var levels [5]int
			for lv := 1; lv <= 4; lv++ {
				if n, err := strconv.Atoi(strings.TrimSpace(row["MaxPlayers"+strconv.Itoa(lv)])); err == nil && n > 0 {
					levels[lv] = n
				}
			}
			c.maxPlayers[strings.ToLower(config)] = levels
		}
	})
	c.maxPlayersLock.Lock()
	defer c.maxPlayersLock.Unlock()
	if levels, ok := c.maxPlayers[strings.ToLower(def.Config)]; ok && levels[level] > 0 {
		return levels[level]
	}
	return 1
}

// ---- 内部 ----

// parseINI 读一个 ini 到 {节 → {键 → 值}}（编码自适应；文件缺席＝空表）。
func parseINI(path string) (map[string]map[string]string, error) {
	data, err := sharedata.ReadTextFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return map[string]map[string]string{}, nil
		}
		return nil, err
	}
	out := map[string]map[string]string{}
	err = fskit.ParseItems(data, func(section, key, value string) error {
		if section == "" {
			return nil
		}
		if out[section] == nil {
			out[section] = map[string]string{}
		}
		out[section][key] = value
		return nil
	})
	return out, err
}

// entryLanding 找配置串对应的入口门落点：TargetScene 全等（大小写不敏感）
// 的 [1000]+ 节里号最小的一个。
func entryLanding(doors map[string]map[string]string, config string) *EntryLanding {
	best := -1
	var bestRow map[string]string
	for section, row := range doors {
		if !strings.EqualFold(strings.TrimSpace(row["TargetScene"]), config) {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSpace(section))
		if err != nil || n < 1000 {
			continue
		}
		if best < 0 || n < best {
			best, bestRow = n, row
		}
	}
	if best < 0 {
		return nil
	}
	x, xok := parseFloat(bestRow["TargetX"])
	y, yok := parseFloat(bestRow["TargetY"])
	z, zok := parseFloat(bestRow["TargetZ"])
	if !xok || !yok || !zok {
		return nil
	}
	landing := &EntryLanding{DoorSection: best, Pos: [4]float64{x, y, z, 0}}
	if o, ok := parseFloat(bestRow["TargetOrient"]); ok {
		landing.Pos[3] = o
	}
	return landing
}

// parseLimit <基名>_timelimit 节 → 倒计时（没有该节＝不限时，nil）。
func parseLimit(limits map[string]map[string]string, dir string) *Limit {
	row, ok := limits[dir+"_timelimit"]
	if !ok {
		return nil
	}
	timer, _ := strconv.Atoi(strings.TrimSpace(row["Timer"]))
	title, _ := strconv.Atoi(strings.TrimSpace(row["Dest_Title"]))
	return &Limit{Section: dir + "_timelimit", Title: title, Timer: timer}
}

// levelKey cloneinfo 的三档门槛键（数据只有三档；第 4 档门槛客户端走开关，
// 服务端 0＝不设实力门）。
func levelKey(n int) string {
	switch n {
	case 1:
		return "EasyPowerLevel"
	case 2:
		return "DifficultPowerLevel"
	case 3:
		return "HellPowerLevel"
	}
	return ""
}

// levelColKey clonecolset 的关链键（四档都有）。
func levelColKey(n int) string { return "Level_" + strconv.Itoa(n) + "_col" }

// lastSegment ini\scene\clone003 → clone003（\ 与 / 皆容）。
func lastSegment(path string) string {
	if i := strings.LastIndexAny(path, `\/`); i >= 0 {
		return path[i+1:]
	}
	return path
}

// splitList 逗号清单 → 去空段。
func splitList(v string) []string {
	var out []string
	for _, field := range strings.Split(v, ",") {
		if field = strings.TrimSpace(field); field != "" {
			out = append(out, field)
		}
	}
	return out
}

// firstPack boss_drop「包名,数/包名,数/…」取首档原文（M6 再解档位语义）。
func firstPack(v string) string {
	if field := strings.TrimSpace(v); field != "" {
		return strings.TrimSpace(strings.SplitN(field, "/", 2)[0])
	}
	return ""
}

// atoiDefault 容错整数。
func atoiDefault(v string, def int) int {
	if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
		return n
	}
	return def
}

// parseFloat 容错浮点（空串不算）。
func parseFloat(v string) (float64, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, false
	}
	f, err := strconv.ParseFloat(v, 64)
	return f, err == nil
}

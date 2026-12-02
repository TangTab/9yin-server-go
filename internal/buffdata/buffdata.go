// Package buffdata buff 定义的 share 直读目录（设计书 §4.3）：每个 buff 的两层
// 属性包与生命周期标志。
//
// 数据链（客户端 share 树，skill/ 下三张表）：
//
//	buff_new[ConfigID]          StaticData、@PropModifyPackRec——定义层属性包
//	buff_static[StaticData]     Category、LifeTimeType、EffectType、四个清除标志
//	                            （OffLineClear / DeadClear / EndFightClear / LeaveSceneClear）、
//	                            MinVarPropNo..MaxVarPropNo 等级档区间
//	buff_varprop[Min+Level−1]   @PropModifyPackRec——等级层属性包
//
// XML 产物（skilldata 的 buff_static.xml 等）没有修改包列（设计书缺陷 11），
// 属性包只能从 share 取；标志与 Category 两边同源，宿主仍用 skilldata 的定义，
// 这里只补属性包。包 ID 都指 modifypack 的 Prop 包（share/modifypack/proppack.ini）。
package buffdata

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
)

// Static buff 的静态信息：buff_new 的 StaticData 与 buff_static 行上的标志。
type Static struct {
	ConfigID   string
	StaticData int32
	Category   int
	// LifeTimeType 0 只计在线时间 / 1 计全部时间（含下线）。
	LifeTimeType int
	EffectType   int
	// 四个清除标志（设计书 §2.8；＝1 清除、＝0 保留）。
	OffLineClear    bool
	DeadClear       bool
	EndFightClear   bool
	LeaveSceneClear bool
}

type varRange struct{ min, max int32 }

// Catalog 一次装载得到的 buff 目录。
type Catalog struct {
	// Source 数据根。
	Source string
	// Stats 装载统计。
	Stats Stats

	statics  map[string]Static   // ConfigID → 静态信息
	byStatic map[int32]string    // StaticData → ConfigID（首见）
	ranges   map[int32]varRange  // StaticData → 等级档区间
	levels   map[int32]int32     // VarPropNo → Level 列（没有该列的行不入表）
	defPacks map[string][]string // ConfigID → 定义层包 ID（源表序）
	varPacks map[int32][]string  // VarPropNo → 等级层包 ID（源表序）
	// @SkillModifyPackRec 两层（技能参数包，指 modifypack 的 Skill 包；技能系统文档）：
	// 客户端树定义层 248 包 / 等级层 333 包——「某招式伤害提高 X%」「冷却缩短」这类挂在 buff 上的
	// 招式加成。
	defSkillPacks map[string][]string
	varSkillPacks map[int32][]string
}

// Stats 装载统计。
type Stats struct {
	Buffs        int      // buff_new 节数
	WithDefPack  int      // 带定义层属性包的 buff 数
	VarRows      int      // buff_varprop 的等级档行数
	WithVarPack  int      // 带等级层属性包的档数
	MissingFiles []string // 缺席的表（降级：相应的包与标志为空）
}

// Load 从数据根装载三张表。buff_new.ini 缺席返回错误；另两张缺席记入
// Stats.MissingFiles 降级运行（有定义层包、没有等级层包与标志）。
func Load(root string) (*Catalog, error) {
	c := &Catalog{Source: root,
		statics:       map[string]Static{},
		byStatic:      map[int32]string{},
		ranges:        map[int32]varRange{},
		levels:        map[int32]int32{},
		defPacks:      map[string][]string{},
		varPacks:      map[int32][]string{},
		defSkillPacks: map[string][]string{},
		varSkillPacks: map[int32][]string{},
	}
	path := filepath.Join(root, "share", "skill", "buff_new.ini")
	data, err := sharedata.ReadTextFile(path)
	if err != nil {
		return nil, fmt.Errorf("buffdata: 数据根缺 share/skill/buff_new.ini: %w", err)
	}
	if err := fskit.ParseItems(data, c.onBuffNew); err != nil {
		return nil, fmt.Errorf("buffdata: buff_new.ini: %w", err)
	}
	if err := c.load("buff_static.ini", c.onBuffStatic); err != nil {
		return nil, err
	}
	if err := c.load("buff_varprop.ini", c.onBuffVarProp); err != nil {
		return nil, err
	}
	c.Stats.Buffs, c.Stats.WithDefPack = len(c.statics), len(c.defPacks)
	c.Stats.VarRows, c.Stats.WithVarPack = len(c.levels), len(c.varPacks)
	return c, nil
}

// load 读 share/skill/<name> 并逐条目回调；文件缺席记入 MissingFiles。
func (c *Catalog) load(name string, cb func(section, key, value string) error) error {
	data, err := sharedata.ReadTextFile(filepath.Join(c.Source, "share", "skill", name))
	if err != nil {
		c.Stats.MissingFiles = append(c.Stats.MissingFiles, name)
		return nil
	}
	if err := fskit.ParseItems(data, cb); err != nil {
		return fmt.Errorf("buffdata: %s: %w", name, err)
	}
	return nil
}

func (c *Catalog) onBuffNew(section, key, value string) error {
	switch key {
	case "StaticData":
		// 官方按名查找只认首见；StaticData 同样首见。
		if _, exists := c.statics[section]; exists {
			return nil
		}
		id, err := strconv.ParseInt(strings.TrimSpace(value), 10, 32)
		if err != nil {
			return nil
		}
		c.statics[section] = Static{ConfigID: section, StaticData: int32(id)}
		c.byStatic[int32(id)] = section
	case "@PropModifyPackRec":
		c.defPacks[section] = append(c.defPacks[section], packIDs(value)...)
	case "@SkillModifyPackRec":
		c.defSkillPacks[section] = append(c.defSkillPacks[section], packIDs(value)...)
	}
	return nil
}

func (c *Catalog) onBuffStatic(section, key, value string) error {
	st, err := strconv.ParseInt(strings.TrimSpace(section), 10, 32)
	if err != nil {
		return nil
	}
	if key == "MinVarPropNo" || key == "MaxVarPropNo" {
		v, err := strconv.ParseInt(strings.TrimSpace(value), 10, 32)
		if err != nil {
			return nil
		}
		rng := c.ranges[int32(st)]
		if key == "MinVarPropNo" {
			rng.min = int32(v)
		} else {
			rng.max = int32(v)
		}
		c.ranges[int32(st)] = rng
		return nil
	}
	id, found := c.byStatic[int32(st)]
	if !found {
		return nil
	}
	info := c.statics[id]
	switch key {
	case "Category", "LifeTimeType", "EffectType":
		if v, err := strconv.Atoi(strings.TrimSpace(value)); err == nil {
			switch key {
			case "Category":
				info.Category = v
			case "LifeTimeType":
				info.LifeTimeType = v
			default:
				info.EffectType = v
			}
		}
	case "OffLineClear", "DeadClear", "EndFightClear", "LeaveSceneClear":
		flag := flagOf(value)
		switch key {
		case "OffLineClear":
			info.OffLineClear = flag
		case "DeadClear":
			info.DeadClear = flag
		case "EndFightClear":
			info.EndFightClear = flag
		default:
			info.LeaveSceneClear = flag
		}
	default:
		return nil
	}
	c.statics[id] = info
	return nil
}

func (c *Catalog) onBuffVarProp(section, key, value string) error {
	no, err := strconv.ParseInt(strings.TrimSpace(section), 10, 32)
	if err != nil {
		return nil
	}
	switch key {
	case "Level":
		if v, err := strconv.ParseInt(strings.TrimSpace(value), 10, 32); err == nil {
			c.levels[int32(no)] = int32(v)
		}
	case "@PropModifyPackRec":
		c.varPacks[int32(no)] = append(c.varPacks[int32(no)], packIDs(value)...)
	case "@SkillModifyPackRec":
		c.varSkillPacks[int32(no)] = append(c.varSkillPacks[int32(no)], packIDs(value)...)
	}
	return nil
}

// packIDs 逗号分隔的包 ID 列表（源表序，空白去掉）。
func packIDs(value string) []string {
	var out []string
	for _, part := range strings.Split(value, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// flagOf 标志列：非空且解析为非 0 即为真（数据里有 ' 1' 这类带空格的写法）。
func flagOf(value string) bool {
	v, err := strconv.ParseInt(strings.TrimSpace(value), 10, 32)
	return err == nil && v != 0
}

// Static 某 buff 的静态信息（buff_new 没有这个 ConfigID 时 ok=false）。
func (c *Catalog) Static(configID string) (Static, bool) {
	if c == nil {
		return Static{}, false
	}
	info, ok := c.statics[configID]
	return info, ok
}

// Packs 某 buff 在某一层的两层属性包 ID（都指 modifypack 的 Prop 包，源表序）：
//
//	definition  定义层——buff_new[ConfigID] 的 @PropModifyPackRec
//	level       等级层——buff_varprop 等级档行的 @PropModifyPackRec
//
// buff_new 没有这个 ConfigID 时 ok=false；等级档查不到时 level 为空（不是错误）。
// nil 目录一律 ok=false。
func (c *Catalog) Packs(configID string, level int) (definition, levelPacks []string, ok bool) {
	if c == nil {
		return nil, nil, false
	}
	return c.packsOf(configID, level, c.defPacks, c.varPacks)
}

// SkillPacks 某 buff 在某一层的两层技能参数包 ID（@SkillModifyPackRec，指 modifypack 的 Skill 包，
// 源表序）——挂在 buff 上的招式加成（定义层＝buff_new[ConfigID]、等级层＝buff_varprop 等级档行）。
// 查找规则同 Packs；nil 目录一律 ok=false。
func (c *Catalog) SkillPacks(configID string, level int) (definition, levelPacks []string, ok bool) {
	if c == nil {
		return nil, nil, false
	}
	return c.packsOf(configID, level, c.defSkillPacks, c.varSkillPacks)
}

// packsOf 两层包的通用查找：def / var 分别是某一类包（属性包或技能参数包）的定义层 / 等级层表。
func (c *Catalog) packsOf(configID string, level int, def map[string][]string, va map[int32][]string) (definition, levelPacks []string, ok bool) {
	if c == nil {
		return nil, nil, false
	}
	info, found := c.statics[configID]
	if !found {
		return nil, nil, false
	}
	if rng, found := c.ranges[info.StaticData]; found && level >= 1 {
		if no, found := c.levelRow(rng, int32(level)); found {
			levelPacks = va[no]
		}
	}
	return def[configID], levelPacks, true
}

// levelRow 等级档区间里某一等级的行号：等级档按等级顺排，先认偏移位
// （Min+Level−1）——该行没有 Level 列或 Level 相符即是；不符时按 Level 列在
// 区间里找（skilldata 的 pickVarProp 同款回落）。
func (c *Catalog) levelRow(rng varRange, level int32) (int32, bool) {
	if rng.min <= 0 {
		return 0, false
	}
	max := rng.max
	if max < rng.min {
		max = rng.min
	}
	if offset := rng.min + level - 1; offset <= max {
		if lv, has := c.levels[offset]; !has || lv == level {
			return offset, true
		}
	}
	for no := rng.min; no <= max; no++ {
		if c.levels[no] == level {
			return no, true
		}
	}
	return 0, false
}

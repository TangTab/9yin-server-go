// Package bingludata 兵录规则面：binglu_rank_rec 三张配置 INI 的装载、
// 兵器类型行映射、升级需求 / 伤害加成、扩充上限表。
//
// 记录形态（golden 登录抓包 #73/#74 实证）：挂载后紧跟一张 0x11 多行帧
// ——起始行 0、行数 12、三列 u16（等级 / 进度 / 上限），初始号 12 行全 0。
// 行号 = 兵器类型（客户端 form_binglu.lua binglu_list）：
//
//	unarmed=0 blade=1 sword=2 dagger=3 dblade=4 dsword=5 ddagger=6
//	lstaff=7 sstaff=8 （9=ditze 笛子无兵录，占位全 0） hidden=10 newweapon=11
//
// 上限列为 0 ＝ 未扩充：客户端回落 BingLuBaseInfo.ini 的 MaxLevel；非 0
// 才是 BingLuExpandInfo.ini 扩充后的上限。
//
// 配置（share/skill/binglu，share 直读）：
//
//	binglubaseinfo.ini   [unarmed] MaxLevel=10            基础上限
//	binglulevelinfo.ini  [blade] Level=<级别>,<升级经验>,<增加伤害>（同键多行）
//	bingluexpandinfo.ini [10] use_faculty / new_max_level / condition_id
//
// 规则移植参考服 G:\pojie\ai\9yin-go-server2 cmd/protocol-probe/binglu.go。
package bingludata

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
)

// 兵器类型行号（客户端 binglu_list）。
const (
	RowUnarmed   = 0
	RowBlade     = 1
	RowSword     = 2
	RowDagger    = 3
	RowDblade    = 4
	RowDsword    = 5
	RowDdagger   = 6
	RowLstaff    = 7
	RowSstaff    = 8
	RowDitze     = 9 // 笛子无兵录：占位行，恒全 0
	RowHidden    = 10
	RowNewWeapon = 11

	// RowCount 记录的稠密行数（官服帧实证 12 行）。
	RowCount = 12
)

var rowNames = [RowCount]string{
	"unarmed", "blade", "sword", "dagger", "dblade", "dsword", "ddagger",
	"lstaff", "sstaff", "ditze", "hidden", "newweapon",
}

// RowName 行号 → 兵器名；越界返回空串。
func RowName(row int) string {
	if row < 0 || row >= RowCount {
		return ""
	}
	return rowNames[row]
}

// RowByName 兵器名 → 行号（大小写不敏感）；未知返回 false。
func RowByName(name string) (int, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	for row, candidate := range rowNames {
		if candidate == name {
			return row, true
		}
	}
	return 0, false
}

// HasRecord 该行是否有兵录（笛子占位行没有）。
func HasRecord(row int) bool {
	return row >= 0 && row < RowCount && row != RowDitze
}

// RowForItemType 手持武器 ItemType（share/itemtype_define.lua）→ 兵录行。
// 徒手（<=0 或 100）归 unarmed；不在任何兵器区间返回 -1。
func RowForItemType(itemType int) int {
	switch {
	case itemType <= 0 || itemType == 100:
		return RowUnarmed
	case itemType >= 101 && itemType <= 108:
		return itemType - 100
	case itemType == 109: // 笛子无兵录
		return -1
	case itemType >= 110 && itemType <= 119: // 暗器
		return RowHidden
	case itemType >= 122 && itemType <= 130: // 奇门
		return RowNewWeapon
	default:
		return -1
	}
}

// LevelRow binglulevelinfo.ini 的一行：从 Level 升到下一级需要 Need（参考服
// 口径＝击杀数），当前等级的伤害加成 DamAdd。
type LevelRow struct {
	Level  int
	Need   int
	DamAdd int
}

// ExpandRow bingluexpandinfo.ini 的一节：当前上限 → 扩充后上限与代价。
type ExpandRow struct {
	UseFaculty  int
	NewMaxLevel int
	ConditionID int
}

// Catalog 兵录配置。
type Catalog struct {
	baseMax map[string]int
	levels  map[string][]LevelRow
	expand  map[int]ExpandRow
}

// Load 从数据根装载 share/skill/binglu 三张 INI。文件缺席返回错误（调用方
// 降级：兵录不推进）。
func Load(root string) (*Catalog, error) {
	catalog := &Catalog{
		baseMax: map[string]int{},
		levels:  map[string][]LevelRow{},
		expand:  map[int]ExpandRow{},
	}
	dir := filepath.Join(root, "share", "skill", "binglu")
	base, err := sharedata.ReadTextFile(filepath.Join(dir, "binglubaseinfo.ini"))
	if err != nil {
		return nil, fmt.Errorf("bingludata: 数据根缺 share/skill/binglu/binglubaseinfo.ini: %w", err)
	}
	err = fskit.ParseItems(base, func(section, key, value string) error {
		if key != "MaxLevel" || section == "" {
			return nil
		}
		parsed, perr := strconv.Atoi(strings.TrimSpace(value))
		if perr != nil {
			return fmt.Errorf("[%s] MaxLevel=%q: %w", section, value, perr)
		}
		catalog.baseMax[section] = parsed
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("bingludata: binglubaseinfo.ini: %w", err)
	}
	level, err := sharedata.ReadTextFile(filepath.Join(dir, "binglulevelinfo.ini"))
	if err != nil {
		return nil, fmt.Errorf("bingludata: 数据根缺 share/skill/binglu/binglulevelinfo.ini: %w", err)
	}
	err = fskit.ParseItems(level, func(section, key, value string) error {
		if key != "Level" || section == "" {
			return nil
		}
		parts := strings.Split(strings.TrimSpace(value), ",")
		if len(parts) < 3 {
			return fmt.Errorf("[%s] Level=%q: want <级别>,<升级经验>,<增加伤害>", section, value)
		}
		nums := make([]int, 3)
		for i, part := range parts[:3] {
			parsed, perr := strconv.Atoi(strings.TrimSpace(part))
			if perr != nil {
				return fmt.Errorf("[%s] Level=%q: %w", section, value, perr)
			}
			nums[i] = parsed
		}
		catalog.levels[section] = append(catalog.levels[section],
			LevelRow{Level: nums[0], Need: nums[1], DamAdd: nums[2]})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("bingludata: binglulevelinfo.ini: %w", err)
	}
	for name := range catalog.levels {
		rows := catalog.levels[name]
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].Level < rows[j].Level })
	}
	expand, err := sharedata.ReadTextFile(filepath.Join(dir, "bingluexpandinfo.ini"))
	if err != nil {
		return nil, fmt.Errorf("bingludata: 数据根缺 share/skill/binglu/bingluexpandinfo.ini: %w", err)
	}
	err = fskit.ParseItems(expand, func(section, key, value string) error {
		if section == "" {
			return nil
		}
		maxLevel, perr := strconv.Atoi(strings.TrimSpace(section))
		if perr != nil {
			return fmt.Errorf("[%s]: 节名应为当前上限: %w", section, perr)
		}
		row := catalog.expand[maxLevel]
		parsed, perr := strconv.Atoi(strings.TrimSpace(value))
		if perr != nil {
			return fmt.Errorf("[%s] %s=%q: %w", section, key, value, perr)
		}
		switch key {
		case "use_faculty":
			row.UseFaculty = parsed
		case "new_max_level":
			row.NewMaxLevel = parsed
		case "condition_id":
			row.ConditionID = parsed
		}
		catalog.expand[maxLevel] = row
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("bingludata: bingluexpandinfo.ini: %w", err)
	}
	return catalog, nil
}

// levelRows 该行的等级表（nil 目录 / 无配置返回 nil）。
func (c *Catalog) levelRows(row int) []LevelRow {
	if c == nil || !HasRecord(row) {
		return nil
	}
	return c.levels[rowNames[row]]
}

// BaseMax 该行的基础上限（BingLuBaseInfo.ini MaxLevel）；未配置返回 0。
func (c *Catalog) BaseMax(row int) int {
	if c == nil || !HasRecord(row) {
		return 0
	}
	return c.baseMax[rowNames[row]]
}

// MaxLevel 该行的有效上限：记录上限列非 0 取记录列（已扩充），否则取
// 基础上限（客户端 form_binglu.lua 同一回落）。
func (c *Catalog) MaxLevel(row, storedMax int) int {
	if storedMax > 0 {
		return storedMax
	}
	return c.BaseMax(row)
}

// Need 该行从 level 升一级所需的进度；0 ＝ 已到表的末级（或无配置）。
func (c *Catalog) Need(row, level int) int {
	for _, entry := range c.levelRows(row) {
		if entry.Level == level {
			return entry.Need
		}
	}
	return 0
}

// DamAdd 该行 level 级的伤害加成；无配置返回 0。
func (c *Catalog) DamAdd(row, level int) int {
	for _, entry := range c.levelRows(row) {
		if entry.Level == level {
			return entry.DamAdd
		}
	}
	return 0
}

// Expansion 从 maxLevel 可扩充到的下一档；无此档（已是最高上限）返回 false。
func (c *Catalog) Expansion(maxLevel int) (ExpandRow, bool) {
	if c == nil {
		return ExpandRow{}, false
	}
	row, ok := c.expand[maxLevel]
	if !ok || row.NewMaxLevel <= maxLevel {
		return ExpandRow{}, false
	}
	return row, true
}

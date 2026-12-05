// catalog.go 经脉档目录：jingmai_varprop（每脉每级一档）＋它引用的属性包。
//
//	share/skill/jingmai/jingmai_varprop.ini   [VarPropNo] Level=… @PropModifyPackRec=<包号>[,…]
//	                                          ＋ BufferID / BufferLevel / BufferCondition（416 档带的经脉 buff 位，官服 View45 行同名列）
//	share/modifypack/proppack.ini              属性包（modifypack 装载，行 r=,<属性名>,<值>,<mode>）
//
// 档号 VarPropNo = 1 ＋ 经脉号两位 ＋ 等级三位，是官服 View45 行的 VarPropNo 列
// 同一个值。每档挂 1~2 个属性包，包内容是该等级的总量（不是逐级增量）。
//
// 这份目录是经脉域里最小的「档 → 属性行」面：五维模型、View45 行的 MaxLevel
// （该脉的最高档）都从它取；完整的经脉目录（曲线、穴位、珍宝、条件）在
// internal/jingmaidata，内部复用本目录。
package fivedim

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
)

// Level 一档经脉（某脉某级）。
type Level struct {
	// VarPropNo 档号（jingmai_varprop 的节名）。
	VarPropNo int32
	// Level 等级（档行的 Level）。
	Level int32
	// PackIDs 该档 @PropModifyPackRec 引用的包号（源表序；同一包重复引用按次数留）。
	PackIDs []string
	// Rows 该档全部属性包的行（包序、行序同源表）。不落到五维槽的行也在这里。
	Rows []modifypack.Row
	// BufferID 档行的经脉 buff（官服 View45 行同名列下发；真实树 416 档带——
	// 阴维/冲脉 1-180 全档、阳维 138-180、12 逆经脉＋逆经筋的 216 顶档）。
	BufferID string
	// BufferLevel buff 档（阳维 152-165→2、166-179→3、180→4，其余恒 1；
	// [123216] 档缺该键，保持 0）。
	BufferLevel int32
	// BufferCondition 档行的条件 ID（逆脉 13 顶档全带：Type=3 NeiGongContainer，
	// 某内功修到 81 层；官服 View45 行同名列原样下发）。
	BufferCondition string
}

// Catalog 经脉档目录（进程级只读）。
type Catalog struct {
	levels map[int32]*Level
	// Source 数据根。
	Source string
	// Levels 收录的档数。
	Levels int
	// MissingPacks 档行引用了、但 proppack 里没有的包引用次数。
	MissingPacks int
}

// VarPropNoOf 经脉档号：1 ＋ 经脉号两位 ＋ 等级三位。客户端树全部 35 条经脉
// 7,326 档实测成立（节名拆出的等级与档行 Level 键逐档一致）。
func VarPropNoOf(staticData, level int32) int32 {
	return 100000 + staticData*1000 + level
}

// RowOf 按档号取档。
func (c *Catalog) RowOf(varPropNo int32) (*Level, bool) {
	if c == nil {
		return nil, false
	}
	level, ok := c.levels[varPropNo]
	return level, ok
}

// LevelOf 经脉号 StaticData 在 level 级的档。level ≤ 0 按 1 级（存档行省略等级
// 即刚开通的 1 级，与 View45 行的显示口径一致）。
func (c *Catalog) LevelOf(staticData, level int32) (*Level, bool) {
	if level <= 0 {
		level = 1
	}
	return c.RowOf(VarPropNoOf(staticData, level))
}

// Each 遍历全部档（顺序不定）；visit 返回 false 中止。
func (c *Catalog) Each(visit func(no int32, level *Level) bool) {
	if c == nil {
		return
	}
	for no, level := range c.levels {
		if !visit(no, level) {
			return
		}
	}
}

// Count 收录的档数。
func (c *Catalog) Count() int {
	if c == nil {
		return 0
	}
	return len(c.levels)
}

// Load 从数据根装载经脉档目录。jingmai_varprop.ini 或 proppack.ini 缺席返回
// 错误（调用方按「没有经脉数据」降级）。
func Load(root string) (*Catalog, error) {
	path := filepath.Join(root, "share", "skill", "jingmai", "jingmai_varprop.ini")
	data, err := sharedata.ReadTextFile(path)
	if err != nil {
		return nil, fmt.Errorf("fivedim: 读 share/skill/jingmai/jingmai_varprop.ini: %w", err)
	}
	packs, err := modifypack.Load(root, modifypack.Prop)
	if err != nil {
		return nil, err
	}
	c := &Catalog{levels: map[int32]*Level{}, Source: root}
	for _, group := range fskit.ParseSections(data) {
		no, err := strconv.ParseInt(strings.TrimSpace(group.Name), 10, 32)
		if err != nil {
			continue
		}
		if _, seen := c.levels[int32(no)]; seen {
			continue // 同名重复节只认首见（官方 CIniFile 口径）
		}
		level := &Level{VarPropNo: int32(no)}
		for i, key := range group.Keys {
			value := group.Values[i]
			switch key {
			case "Level":
				if parsed, err := strconv.ParseInt(strings.TrimSpace(value), 10, 32); err == nil {
					level.Level = int32(parsed)
				}
			case "@PropModifyPackRec":
				for _, id := range strings.Split(value, ",") {
					id = strings.TrimSpace(id)
					if id == "" {
						continue
					}
					level.PackIDs = append(level.PackIDs, id)
					pack, ok := packs.Prop(id)
					if !ok {
						c.MissingPacks++
						continue
					}
					level.Rows = append(level.Rows, pack.Rows...)
				}
			case "BufferID":
				level.BufferID = strings.TrimSpace(value)
			case "BufferLevel":
				if parsed, err := strconv.ParseInt(strings.TrimSpace(value), 10, 32); err == nil {
					level.BufferLevel = int32(parsed)
				}
			case "BufferCondition":
				level.BufferCondition = strings.TrimSpace(value)
			}
		}
		c.levels[level.VarPropNo] = level
	}
	c.Levels = len(c.levels)
	return c, nil
}

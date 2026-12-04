// Package qinggong 轻功数据目录：qgdefine.ini 的轻功动作定义（大轻功链动作
// qinggong_20..25 的消耗 / 参数 / BufferID）、QGSkill 技能三层联查（qgskill /
// qgskillstatic / qgskillprop，View46 轻功容器的行数据）、客户端索引表
// （ini/ui/wuxue/qinggong_type.ini）与大轻功套路映射（gj_qg_skill.ini）。
//
// 数据源（运行期读真实树，不落产物）：
//
//	<root>/share/skill/qinggong/qgdefine.ini      [qinggong_N] Type/UseType/Consume/BufferID/Para1/Para2…
//	<root>/share/skill/qinggong/qgskill.ini       [技能 ConfigID] script=QGSkill StaticData…
//	<root>/share/skill/qinggong/qgskillstatic.ini [StaticData] MinVarPropNo/MaxVarPropNo/QingGongName/QingGongType
//	<root>/share/skill/qinggong/qgskillprop.ini   [VarPropNo] Level/Consumedec/@PropModifyPackRec…
//	<root>/share/skill/qinggong/gj_qg_skill.ini   [QG] 激活轻功 → 冲刺技能族；[QG_TYPE] 轻功类型
//	<root>/share/skill/qinggong/qgactiverule.ini  [ng_*] r=技能（索引表缺席时的收录面回落）
//	<root>/share/faculty/wuxuelevelinfo.ini       [技能] r=层,修为（可选，升级修为）
//	<root>/share/faculty/wuxuebaseinfo.ini        [技能] nQuality/nWuXing（可选，View46 行的 Quality / WuXing 列）
//	<root>/ini/ui/wuxue/qinggong_type.ini         r=类别;技能;…（客户端轻功页索引，可缺席）
package qinggong

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
)

// 大轻功链动作号（qgdefine.ini Type / 节名 qinggong_N 的 N）。
const (
	TypeRise  = 20 // 腾跃（大跳）
	TypeRush1 = 21 // 一段冲刺
	TypeRush2 = 22 // 二段冲刺
	TypeRush3 = 23 // 三段冲刺
	TypeGlide = 24 // 滑翔
	TypeDive  = 25 // 急降
)

// HighCategoryID 高阶轻功类别（QingGongRec 行名；客户端 CheckLearn_QingGong
// 会把它换成 qinggong_21 再查记录集）。
const HighCategoryID = "qinggong_gaojie"

// HighRecordIDs 学会任一大轻功时 QingGongRec 要一并落的行：客户端按记录里的
// 动作名动态查 qgdefine.ini 取 Type（skill_use_limit 560/561/562 按
// CurQingGongType==20/24 判定），腾跃 / 三段冲刺 / 滑翔 / 急降缺一行，二段跳
// 就被初级轻功链（凌空踏虚）抢走。只写记录、不进 View46。
var HighRecordIDs = []string{"qinggong_20", "qinggong_21", "qinggong_22", "qinggong_23", "qinggong_24", "qinggong_25"}

// IsAdvancedType 是不是大轻功链动作号（20..25）。
func IsAdvancedType(n int) bool { return n >= TypeRise && n <= TypeDive }

// ActionNumber "qinggong_N" → N；不是这个形态 false。
func ActionNumber(id string) (int, bool) {
	suffix, ok := strings.CutPrefix(strings.TrimSpace(id), "qinggong_")
	if !ok || suffix == "" {
		return 0, false
	}
	n, err := strconv.Atoi(suffix)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

// Definition qgdefine.ini 的一节：一个轻功动作。Para 是客户端移动参数
// （腾跃 Para1=Z 初速 23；冲刺 Para1=速度、Para2=距离），Consume 是服务端
// 受理时要扣的轻功值。
type Definition struct {
	ID         string
	Type       int32
	UseType    int32
	Consume    int32
	CanDelete  bool
	BufferID   string
	ExistBufID string
	Para1      float32
	Para2      float32
	Name       string
}

// Catalog 轻功动作目录。
type Catalog struct {
	root  string
	byID  map[string]Definition
	order []string
}

// Load 读 <root>/share/skill/qinggong/qgdefine.ini。
func Load(root string) (*Catalog, error) {
	data, err := sharedata.ReadTextFile(filepath.Join(root, "share", "skill", "qinggong", "qgdefine.ini"))
	if err != nil {
		return nil, fmt.Errorf("qinggong: 读 share/skill/qinggong/qgdefine.ini: %w", err)
	}
	c := &Catalog{root: root, byID: map[string]Definition{}}
	var current *Definition
	err = fskit.ParseItems(data, func(section, key, value string) error {
		def, ok := c.byID[section]
		if !ok {
			def = Definition{ID: section}
			c.byID[section] = def
			c.order = append(c.order, section)
		}
		current = &def
		value = strings.TrimSpace(value)
		switch strings.TrimSpace(key) {
		case "Type":
			current.Type = atoi(value)
		case "UseType":
			current.UseType = atoi(value)
		case "Consume":
			current.Consume = atoi(value)
		case "CanDelete":
			current.CanDelete = atoi(value) == 1
		case "BufferID":
			current.BufferID = value
		case "ExistBufID":
			current.ExistBufID = value
		case "Para1":
			current.Para1 = atof(value)
		case "Para2":
			current.Para2 = atof(value)
		case "Name":
			current.Name = value
		default:
			return nil
		}
		c.byID[section] = *current
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("qinggong: share/skill/qinggong/qgdefine.ini: %w", err)
	}
	if len(c.byID) == 0 {
		return nil, fmt.Errorf("qinggong: %s 的 share/skill/qinggong/qgdefine.ini 没有节", root)
	}
	return c, nil
}

// Source 数据根。
func (c *Catalog) Source() string {
	if c == nil {
		return ""
	}
	return c.root
}

// Count 动作数。
func (c *Catalog) Count() int {
	if c == nil {
		return 0
	}
	return len(c.byID)
}

// IDs 节序（文件序）。
func (c *Catalog) IDs() []string {
	if c == nil {
		return nil
	}
	return append([]string(nil), c.order...)
}

// Lookup 按动作名取定义。
func (c *Catalog) Lookup(id string) (Definition, bool) {
	if c == nil {
		return Definition{}, false
	}
	def, ok := c.byID[strings.TrimSpace(id)]
	return def, ok
}

// RushSkillPrefix 空中冲刺技能名前缀（skill_new.ini 的普通技能
// qgskill_gj_air_rush_N_typM：N=段号 1..3、M=激活大轻功的套路号）。
const RushSkillPrefix = "qgskill_gj_air_rush_"

// RushSkillName 拼第 seg 段、套路 typ 的冲刺技能名。
func RushSkillName(seg, typ int) string {
	return fmt.Sprintf("%s%d_typ%d", RushSkillPrefix, seg, typ)
}

// ParseRushSkill 冲刺技能名 → (段号, 套路号)；不是这个形态 false。
func ParseRushSkill(id string) (seg, typ int, ok bool) {
	rest, found := strings.CutPrefix(strings.TrimSpace(id), RushSkillPrefix)
	if !found {
		return 0, 0, false
	}
	segText, typText, found := strings.Cut(rest, "_typ")
	if !found {
		return 0, 0, false
	}
	seg, errSeg := strconv.Atoi(segText)
	typ, errTyp := strconv.Atoi(typText)
	if errSeg != nil || errTyp != nil || seg < 1 || seg > 3 || typ < 1 {
		return 0, 0, false
	}
	return seg, typ, true
}

// RushSkillSegment 冲刺技能名的段号（0＝不是冲刺技能名）。
func RushSkillSegment(id string) int {
	seg, _, ok := ParseRushSkill(id)
	if !ok {
		return 0
	}
	return seg
}

// RewriteRushSegment 把上报名的段号换成服务端权威段数（客户端三段统一上报
// rush_1 模板名，段号不可信，只取 typM）。
func RewriteRushSegment(id string, seg int) string {
	rest, found := strings.CutPrefix(strings.TrimSpace(id), RushSkillPrefix)
	if !found {
		return id
	}
	if idx := strings.IndexByte(rest, '_'); idx >= 0 {
		return RushSkillPrefix + strconv.Itoa(seg) + rest[idx:]
	}
	return RushSkillPrefix + strconv.Itoa(seg)
}

// ---- 大轻功套路映射（gj_qg_skill.ini）----

// RushTable gj_qg_skill.ini：[QG] 激活的轻功技能 → 冲刺技能（套路号），
// [QG_TYPE] 轻功类型，[QG_SKILL] 冲刺技能清单。
type RushTable struct {
	typ    map[string]int    // QG_JH_gj_00N → N
	speeds map[string]string // QG_JH_gj_00N → qgskill_gj_air_rush_1_typN
	skills []string
}

// LoadRushTable 读 <root>/share/skill/qinggong/gj_qg_skill.ini。
func LoadRushTable(root string) (*RushTable, error) {
	data, err := sharedata.ReadTextFile(filepath.Join(root, "share", "skill", "qinggong", "gj_qg_skill.ini"))
	if err != nil {
		return nil, fmt.Errorf("qinggong: 读 share/skill/qinggong/gj_qg_skill.ini: %w", err)
	}
	t := &RushTable{typ: map[string]int{}, speeds: map[string]string{}}
	err = fskit.ParseItems(data, func(section, key, value string) error {
		value = strings.TrimSpace(value)
		switch section {
		case "QG":
			if seg, typ, ok := ParseRushSkill(value); ok && seg == 1 {
				t.speeds[strings.TrimSpace(key)] = value
				t.typ[strings.TrimSpace(key)] = typ
			}
		case "QG_TYPE":
			if n, err := strconv.Atoi(value); err == nil {
				t.typ[strings.TrimSpace(key)] = n
			}
		case "QG_SKILL":
			if strings.EqualFold(strings.TrimSpace(key), "r") && value != "" {
				t.skills = append(t.skills, value)
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("qinggong: share/skill/qinggong/gj_qg_skill.ini: %w", err)
	}
	return t, nil
}

// TypOf 已激活轻功技能（QG_JH_gj_00N）的套路号。
func (t *RushTable) TypOf(id string) (int, bool) {
	if t == nil {
		return 0, false
	}
	n, ok := t.typ[strings.TrimSpace(id)]
	return n, ok
}

// RushSkill 激活轻功 id 的第 seg 段冲刺技能名；套路号未知时给 typ1。
func (t *RushTable) RushSkill(id string, seg int) string {
	typ := 1
	if n, ok := t.TypOf(id); ok && n >= 1 {
		typ = n
	}
	return RushSkillName(seg, typ)
}

// Skills [QG_SKILL] 清单（文件序）。
func (t *RushTable) Skills() []string {
	if t == nil {
		return nil
	}
	return append([]string(nil), t.skills...)
}

// ---- 小工具 ----

func atoi(s string) int32 {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}
	return int32(n)
}

func atof(s string) float32 {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 32)
	if err != nil {
		return 0
	}
	return float32(f)
}

// sortedKeys 稳定遍历用。
func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Package modifypack 引擎「修改包」的装载器（服务端只读，直读客户端
// share 树的 share/modifypack）。
//
// 九阴把「装备 / buff / 内功 / 经脉…对对象的修改」统一做成包：一张表一种
// 包，对象上以 @…PackRec 键引用节号。行形态：
//
//	proppack.ini             r=,<属性名>,<值>,<mode>[,<条件ID>]        人物属性修改包
//	proppack_fornpcinit.ini  同上                                    NPC 实力包
//	skillpack.ini            r=<技能ID>,<参数名>,<值>,<mode>           技能参数修改包
//	buffpack.ini             r=<buff名>,<等级>,<参数名>,<值>,<mode>     buff 参数修改包
//	equippack.ini            r=<装备类型>,<子类>,<限定>,<属性名>,<值>,<mode>
//
// mode：0 直加；1 百分比（作用于行内属性名所指的那个槽自身）；2 按
// skill/damage_calculate.ini 的公式行求值，值位是公式行 ID。
//
// 值位除了常量，还可以是按当前属性值动态计算的算式（约千行，如
// r=,MasDefAdd,MasDef$+MasDefAdd$*0.005,0；从左到右顺序求值，见 expr.go）。
//
// 源表有不少手写脏行——带 + / % 的值、空 mode、属性名前多一个逗号、键名
// 粘连的裸行。本包的口径：值去 +/%、mode 位为空按直加并打标；解析不了的行
// 计入 Stats 并丢弃，不废整表。同名重复节与官方 CIniFile 一致，首见为准。
//
// 设计书：docs/combat/临时属性系统设计书.md §2.1–2.2、§2.10。
package modifypack

import (
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
)

// Kind 包的种类（一张表一种）。
type Kind int

const (
	// Prop 人物属性修改包（proppack.ini）——属性系统唯一消费的包。
	Prop Kind = iota
	// NpcInit NPC 实力包（proppack_fornpcinit.ini），行形态同 Prop。
	NpcInit
	// Skill 技能参数修改包（skillpack.ini），归技能系统。
	Skill
	// Buff buff 参数修改包（buffpack.ini），归 buff 系统。
	Buff
	// Equip 按装备类型生效的条件属性包（equippack.ini）。
	Equip

	kindCount
)

var kindFiles = [kindCount]string{
	Prop:    "proppack.ini",
	NpcInit: "proppack_fornpcinit.ini",
	Skill:   "skillpack.ini",
	Buff:    "buffpack.ini",
	Equip:   "equippack.ini",
}

// File 该种包的文件名（share/modifypack 下）。
func (k Kind) File() string {
	if k < 0 || k >= kindCount {
		return ""
	}
	return kindFiles[k]
}

func (k Kind) String() string {
	switch k {
	case Prop:
		return "proppack"
	case NpcInit:
		return "proppack_fornpcinit"
	case Skill:
		return "skillpack"
	case Buff:
		return "buffpack"
	case Equip:
		return "equippack"
	}
	return fmt.Sprintf("Kind(%d)", int(k))
}

// Mode 修改方式（源行 mode 位）。
type Mode uint8

const (
	// ModeAdd 直加：目标槽 += 值。
	ModeAdd Mode = 0
	// ModePercent 百分比：目标槽 *= 1 + 值/100。
	ModePercent Mode = 1
	// ModeFormula 按 skill/damage_calculate.ini 的公式行求值，Value 是公式行 ID。
	ModeFormula Mode = 2
)

func (m Mode) String() string {
	switch m {
	case ModeAdd:
		return "add"
	case ModePercent:
		return "percent"
	case ModeFormula:
		return "formula"
	}
	return fmt.Sprintf("Mode(%d)", int(m))
}

// Row 一行修改器。
type Row struct {
	// Target Skill：技能 ID；Buff：buff 名；Equip：装备类型。Prop / NpcInit 恒空。
	Target string
	// Sub Buff：等级；Equip：装备子类。
	Sub string
	// Scope Equip：限定（通常为空）。
	Scope string
	// Prop 被修改的属性 / 参数名，去首尾空白。
	Prop string
	// Value 常量值；ModePercent 时是百分数（-10 即 −10%），ModeFormula 时是
	// 公式行 ID。Expr 非空时 Value 无意义（为 0）。
	Value float64
	// Expr 值是按当前属性值动态计算的算式时（如 MasDef$+MasDefAdd$*0.005）
	// 的已解析形式；nil = 常量值。纯数字算式在装载期已算成 Value。
	Expr *Expr
	// Raw 值位原文：值不是常量时保留（值表达式，或技能 / buff / 装备包的
	// 字符串参数值）。
	Raw  string
	Mode Mode
	// ModeDefaulted 源行 mode 位为空，按直加处理。
	ModeDefaulted bool
	// Cond 行级条件 ID（share/rule 下的 condition 体系节号）；空 = 无条件。
	// 源表的占位 "0" 已归一为空。
	Cond string
	// Ord 节内行序（0 起）——溯源用。
	Ord int
}

// Pack 一个修改包（源表一节）。
type Pack struct {
	ID   string // 节名
	Kind Kind
	Rows []Row
	// Category 源节 PackCategory；BelongCategory 源节 BelongCategory。语义待核。
	Category       string
	BelongCategory string
	// Comment 源节 Comment（多行以 " | " 连接）。
	Comment string
}

// Stats 装载统计（下标为 Kind）。
type Stats struct {
	Packs [kindCount]int // 节数（不含被丢弃的重复节）
	Rows  [kindCount]int // 解析成功的 r 行
	// Skipped 解析失败被丢弃的行，按原因计数（short 字段不足 / value 值无法
	// 解析 / mode 无法解析 / prop 属性名为空）。
	Skipped [kindCount]map[string]int
	// ModeDefaulted mode 位为空、按直加处理的行。
	ModeDefaulted [kindCount]int
	// Percent / Formula mode 1 / mode 2 的行。
	Percent [kindCount]int
	Formula [kindCount]int
	// Expr 值是表达式（引用当前属性值）的行。
	Expr [kindCount]int
	// Cond 带条件 ID 的行。
	Cond [kindCount]int
	// DuplicateSections 被丢弃的同名重复节。
	DuplicateSections [kindCount]int
	// OtherKeys 节内 r / PackCategory / BelongCategory / Comment 之外的键
	// （多为写坏成裸行的注释）。
	OtherKeys [kindCount]int
	// Samples 被丢弃行的样本（"文件/节: 原文"），最多 sampleLimit 条。
	Samples []string
}

const sampleLimit = 32

// Set 一次装载得到的全部包。
type Set struct {
	byKind [kindCount]map[string]*Pack
	// Stats 装载统计。
	Stats Stats
	// Source 数据根。
	Source string
	// Missing 调用时要求、但数据根里没有的包类型（Prop 缺席是硬错误，不会走到这里）。
	Missing []Kind
}

// DefaultKinds Load 不指定种类时装载的包：人物属性包与 NPC 实力包。
var DefaultKinds = []Kind{Prop, NpcInit}

// Load 从数据根装载指定的包类型（kinds 为空取 DefaultKinds）。proppack.ini
// 缺席返回错误；其余缺席记入 Missing 降级运行。
func Load(root string, kinds ...Kind) (*Set, error) {
	if len(kinds) == 0 {
		kinds = DefaultKinds
	}
	set := &Set{Source: root}
	for i := range set.byKind {
		set.byKind[i] = map[string]*Pack{}
		set.Stats.Skipped[i] = map[string]int{}
	}
	loaded := [kindCount]bool{}
	for _, k := range kinds {
		if k < 0 || k >= kindCount {
			return nil, fmt.Errorf("modifypack: 未知包类型 %d", int(k))
		}
		if loaded[k] {
			continue
		}
		loaded[k] = true
		path := filepath.Join(root, "share", "modifypack", k.File())
		if _, err := res.Stat(path); err != nil {
			if k == Prop {
				return nil, fmt.Errorf("modifypack: 数据根缺 share/modifypack/%s: %w", k.File(), err)
			}
			set.Missing = append(set.Missing, k)
			continue
		}
		data, err := sharedata.ReadTextFile(path)
		if err != nil {
			return nil, fmt.Errorf("modifypack: 读 %s: %w", k.File(), err)
		}
		set.parse(k, data)
	}
	return set, nil
}

// Pack 按种类与节号取包。
func (s *Set) Pack(kind Kind, id string) (*Pack, bool) {
	if s == nil || kind < 0 || kind >= kindCount {
		return nil, false
	}
	pack, ok := s.byKind[kind][id]
	return pack, ok
}

// Prop 人物属性修改包的便捷入口，等价 Pack(Prop, id)。
func (s *Set) Prop(id string) (*Pack, bool) {
	return s.Pack(Prop, id)
}

// Count 某种包的节数。
func (s *Set) Count(kind Kind) int {
	if s == nil || kind < 0 || kind >= kindCount {
		return 0
	}
	return len(s.byKind[kind])
}

// Each 遍历某种包（顺序不定）；visit 返回 false 中止。
func (s *Set) Each(kind Kind, visit func(*Pack) bool) {
	if s == nil || kind < 0 || kind >= kindCount {
		return
	}
	for _, pack := range s.byKind[kind] {
		if !visit(pack) {
			return
		}
	}
}

// parse 解析一张包表（fskit.ParseSections＝官方 CIniFile 方言：整行与键
// rtrim、值 ltrim、节内重复键全保留、同名重复节各自成组）。
func (s *Set) parse(kind Kind, data []byte) {
	table := s.byKind[kind]
	stats := &s.Stats
	file := kind.File()
	skip := func(section, value, reason string) {
		stats.Skipped[kind][reason]++
		if len(stats.Samples) < sampleLimit {
			stats.Samples = append(stats.Samples, fmt.Sprintf("%s/%s: r=%s (%s)", file, section, value, reason))
		}
	}
	for _, group := range fskit.ParseSections(data) {
		name := strings.TrimSpace(group.Name)
		if name == "" {
			stats.OtherKeys[kind] += len(group.Keys) // 节前的裸键
			continue
		}
		if _, seen := table[name]; seen {
			// 与官方 CIniFile 一致：同名重复节只认首见。
			stats.DuplicateSections[kind]++
			continue
		}
		pack := &Pack{ID: name, Kind: kind}
		table[name] = pack
		stats.Packs[kind]++
		for i, key := range group.Keys {
			value := group.Values[i]
			switch key {
			case "r":
				row, reason := parseRow(kind, value)
				if reason != "" {
					skip(name, value, reason)
					continue
				}
				row.Ord = len(pack.Rows)
				pack.Rows = append(pack.Rows, row)
				stats.Rows[kind]++
				switch row.Mode {
				case ModeFormula:
					stats.Formula[kind]++
				case ModePercent:
					stats.Percent[kind]++
				}
				if row.ModeDefaulted {
					stats.ModeDefaulted[kind]++
				}
				if row.Expr != nil {
					stats.Expr[kind]++
				}
				if row.Cond != "" {
					stats.Cond[kind]++
				}
			case "PackCategory":
				pack.Category = strings.TrimSpace(value)
			case "BelongCategory":
				pack.BelongCategory = strings.TrimSpace(value)
			case "Comment", "comment":
				if text := strings.TrimSpace(value); text != "" {
					if pack.Comment != "" {
						pack.Comment += " | "
					}
					pack.Comment += text
				}
			default:
				stats.OtherKeys[kind]++
			}
		}
	}
}

// parseRow 按包类型解析一行 r= 的值。第二个返回值是丢弃原因，空串＝成功。
func parseRow(kind Kind, value string) (Row, string) {
	fields := strings.Split(value, ",")
	if kind == Prop || kind == NpcInit {
		// 属性行以空的目标位起头（r=,MaxHPAdd,…）；手写行会多打或少打逗号，
		// 前导空位一律剥掉。
		for len(fields) > 0 && strings.TrimSpace(fields[0]) == "" {
			fields = fields[1:]
		}
	}
	var row Row
	var valueText, modeText string
	switch kind {
	case Prop, NpcInit:
		if len(fields) < 3 {
			return row, "short"
		}
		row.Prop, valueText, modeText = fields[0], fields[1], fields[2]
		if len(fields) > 3 {
			row.Cond = condOf(fields[3])
		}
	case Skill:
		if len(fields) < 4 {
			return row, "short"
		}
		row.Target, row.Prop, valueText, modeText = strings.TrimSpace(fields[0]), fields[1], fields[2], fields[3]
	case Buff:
		if len(fields) < 5 {
			return row, "short"
		}
		row.Target, row.Sub = strings.TrimSpace(fields[0]), strings.TrimSpace(fields[1])
		row.Prop, valueText, modeText = fields[2], fields[3], fields[4]
	case Equip:
		if len(fields) < 6 {
			return row, "short"
		}
		row.Target, row.Sub, row.Scope = strings.TrimSpace(fields[0]), strings.TrimSpace(fields[1]), strings.TrimSpace(fields[2])
		row.Prop, valueText, modeText = fields[3], fields[4], fields[5]
	}
	row.Prop = strings.TrimSpace(row.Prop)
	if row.Prop == "" {
		return row, "prop"
	}
	text := strings.TrimSpace(valueText)
	if parsed, ok := parseValue(text); ok {
		row.Value = parsed
	} else if kind != Prop && kind != NpcInit {
		// 技能 / buff / 装备包的参数值可以是字符串：原文留在 Raw。
		if text == "" {
			return row, "value"
		}
		row.Raw = text
	} else {
		// 属性行的值必须是常量或值表达式。只有带 $（属性引用记号）的才算
		// 表达式——裸标识符多半是写坏的值，不能当成属性引用；不含字母的
		// 按纯数字算式算成常量。
		if text == "" || !strings.Contains(text, "$") && hasLetter(text) {
			return row, "value"
		}
		expr, err := ParseExpr(text)
		if err != nil {
			return row, "value"
		}
		if expr.IsConst() {
			row.Value = expr.Eval(nil)
		} else {
			row.Expr, row.Raw = expr, text
		}
	}
	mode, empty, ok := parseMode(modeText)
	if !ok {
		return row, "mode"
	}
	row.Mode, row.ModeDefaulted = mode, empty
	return row, ""
}

// hasLetter 含字母或任何非 ASCII 字符。
func hasLetter(s string) bool {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c >= 0x80 || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' {
			return true
		}
	}
	return false
}

// parseValue 值位清洗：去首尾空白、尾部的 %、首部的 +。
func parseValue(s string) (float64, bool) {
	s = strings.TrimSuffix(strings.TrimSpace(s), "%")
	s = strings.TrimPrefix(s, "+")
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

// parseMode mode 位：空 = 缺省（按直加，empty=true）；"0（装备用）" 这类带
// 批注的写法取前导数字；其余 0 / 1 / 2 之外无法解析。
func parseMode(s string) (mode Mode, empty, ok bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return ModeAdd, true, true
	}
	end := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	if end == 0 || end > 3 {
		return 0, false, false
	}
	n, err := strconv.ParseUint(s[:end], 10, 8)
	if err != nil || n > uint64(ModeFormula) {
		return 0, false, false
	}
	return Mode(n), false, true
}

// condOf 条件位：空与占位 "0" 都是无条件。
func condOf(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || s == "0" {
		return ""
	}
	return s
}

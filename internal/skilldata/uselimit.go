// uselimit.go 使用限制包（share/skill/skill_use_limit.ini，share 直读）。
//
// 每节一个限制包，被 skill_new 的 UseLimit 列按 id 引用。行方言 r=<op>,<属性>,<值>,<比较>,
// <参数>,<提示>：
//
//	[5]
//	Comment=必须使用双剑
//	PackCategory=2
//	r=0,ItemType,105,==,
//
// 两处消费：武器声明行（op 0 的 ItemType）给装备词条的兵器限制过滤（GM 模板装备：武器词条
// 只出声明了该 ItemType 的套路、护腕只出徒手与暗器类，NeedWeapons）；整包求值给 View40
// 技能行的 CanUse（Satisfied——官服大号 503 行对拍：UseLimit=2「单手剑」的 112 行全带
// CanUse、刀 / 匕首 / 双剑…的 150 行全不带，新号徒手招式带、暗器招式不带）。
package skilldata

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
)

// UseLimitCond 限制包的一行条件。
type UseLimitCond struct {
	Op      int    // op_type：0 自己属性 / 1 自己状态 / 3 目标一侧 / 4 队伍·阵法 / 7 通用条件
	Prop    string // 属性名（ItemType / LogicState / CurZhenFaID…）；op 4 / 7 时是子类号
	Value   string // 比较值（ItemType 可多值 105|106）
	Compare string // == / !=；空＝该行没有比较语义
	Arg     string
	Msg     string // 不成立时的提示键
}

// UseLimitPack 一节使用限制包。
type UseLimitPack struct {
	ID string
	// NeedWeaponTypes r 行声明的必需武器 ItemType（如 [5] → [105]）；
	// 空＝该包没有武器声明。
	NeedWeaponTypes []int32
	// Conds 全部 r 行（表序）。
	Conds []UseLimitCond
}

// UseLimitCatalog id → 限制包。
type UseLimitCatalog struct {
	// ByID 全部限制包（含无武器声明的节，判「已声明」要用）。
	ByID map[string]UseLimitPack
}

// LoadUseLimits 从数据根装载 share/skill/skill_use_limit.ini。
// 文件缺席返回错误（调用方降级，不致命）。
func LoadUseLimits(root string) (*UseLimitCatalog, error) {
	path := filepath.Join(root, "share", "skill", "skill_use_limit.ini")
	data, err := sharedata.ReadTextFile(path)
	if err != nil {
		return nil, fmt.Errorf("skilldata: 数据根缺 share/skill/skill_use_limit.ini: %w", err)
	}
	catalog := &UseLimitCatalog{ByID: map[string]UseLimitPack{}}
	cur := ""
	err = fskit.ParseItems(data, func(section, key, value string) error {
		if section == "" {
			return nil
		}
		if section != cur { // 首见建节（ParseItems 节名稳定，这里只防重入）
			cur = section
			if _, ok := catalog.ByID[section]; !ok {
				catalog.ByID[section] = UseLimitPack{ID: section}
			}
		}
		if key != "r" {
			return nil
		}
		pack := catalog.ByID[section]
		for _, t := range parseUseLimitWeaponTypes(value) {
			pack.NeedWeaponTypes = append(pack.NeedWeaponTypes, t)
		}
		pack.Conds = append(pack.Conds, parseUseLimitCond(value))
		catalog.ByID[section] = pack
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("skilldata: skill_use_limit.ini: %w", err)
	}
	return catalog, nil
}

// NeedWeapons 限制包 id 声明的必需武器 ItemType；id 空 / 未收录 / 无声明
// 都返回 nil。
func (c *UseLimitCatalog) NeedWeapons(id string) []int32 {
	if c == nil || id == "" {
		return nil
	}
	return c.ByID[id].NeedWeaponTypes
}

// parseUseLimitCond 一行 r 拆成条件（列不够的位留空）。
func parseUseLimitCond(raw string) UseLimitCond {
	cols := strings.Split(raw, ",")
	at := func(i int) string {
		if i < len(cols) {
			return strings.TrimSpace(cols[i])
		}
		return ""
	}
	cond := UseLimitCond{Prop: at(1), Value: at(2), Compare: at(3), Arg: at(4), Msg: at(5)}
	cond.Op, _ = strconv.Atoi(at(0))
	return cond
}

// UseLimitView 使用限制求值看得到的自己一侧状态。
type UseLimitView interface {
	// SelfProp 自己的属性 / 状态原值：ItemType 给手持武器与暗器的 ItemType（多值以 |
	// 连接，如 "102|113"）。没有这一项返回 false。
	SelfProp(name string) (string, bool)
}

// Satisfied 限制包在当前状态下成立（技能可用——View40 技能行的 CanUse）。包的 r 行全成立
// 才成立；id 空 / 未收录＝没有限制。只求自己一侧：op 0 / 1 按属性比较（求不了的属性按
// 成立）；op 3（目标一侧）没有目标按成立；op 4（队伍 / 阵法）按不成立；op 7（通用条件，
// condition.ini 的条件号 / buff 名）按成立——官服大号 503 行对拍：带 op 7 的 17 个包全部
// 成立，唯一不成立的是 [241]（op 4 ＋ UseZhenFaSkill）。
func (c *UseLimitCatalog) Satisfied(id string, view UseLimitView) bool {
	if c == nil || id == "" {
		return true
	}
	pack, ok := c.ByID[id]
	if !ok {
		return true
	}
	for _, cond := range pack.Conds {
		switch cond.Op {
		case 0, 1:
			if !useLimitCondHolds(cond, view) {
				return false
			}
		case 4:
			return false
		}
	}
	return true
}

// useLimitCondHolds 自己一侧的一行条件成立与否。
func useLimitCondHolds(cond UseLimitCond, view UseLimitView) bool {
	if view == nil {
		return true
	}
	current, ok := view.SelfProp(cond.Prop)
	if !ok {
		return true // 求不了的状态（阵法 / 轻功 / 坐骑…）按成立
	}
	switch cond.Compare {
	case "==", "!=", "":
	default:
		return true
	}
	if cond.Prop == "ItemType" {
		held := splitSet(current)
		want := splitSet(cond.Value)
		hit := len(held) > 0 && len(want) > 0
		if hit {
			hit = false
			for w := range want {
				if held[w] {
					hit = true
					break
				}
			}
		}
		if cond.Compare == "!=" {
			return !hit
		}
		return hit || len(want) == 0
	}
	equal := current == cond.Value
	if a, e1 := strconv.ParseInt(current, 10, 64); e1 == nil {
		if b, e2 := strconv.ParseInt(cond.Value, 10, 64); e2 == nil {
			equal = a == b
		}
	}
	if cond.Value == "" { // 没写比较值＝标志位：空 / 0 算相等
		equal = current == "" || current == "0"
	}
	switch cond.Compare {
	case "!=":
		return !equal
	case "==":
		return equal
	}
	return true
}

// splitSet 以 | 分隔的非空集合。
func splitSet(value string) map[string]bool {
	out := map[string]bool{}
	for _, tok := range strings.Split(value, "|") {
		if tok = strings.TrimSpace(tok); tok != "" {
			out[tok] = true
		}
	}
	return out
}

// parseUseLimitWeaponTypes 解析一行 r 的武器声明（方言 r=0,ItemType,105,==；
// 多值 105|106）。非武器声明行返回空。
func parseUseLimitWeaponTypes(raw string) []int32 {
	cols := strings.Split(raw, ",")
	if len(cols) < 3 {
		return nil
	}
	if strings.TrimSpace(cols[1]) != "ItemType" {
		return nil
	}
	op := ""
	if len(cols) >= 4 {
		op = strings.TrimSpace(cols[3])
	}
	if op != "" && !strings.HasPrefix(op, "==") {
		return nil
	}
	var out []int32
	for _, tok := range strings.Split(cols[2], "|") {
		if n, err := strconv.ParseInt(strings.TrimSpace(tok), 10, 32); err == nil && n > 0 {
			out = append(out, int32(n))
		}
	}
	return out
}

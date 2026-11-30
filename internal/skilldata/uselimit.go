// uselimit.go 使用限制包（share/skill/skill_use_limit.ini，share 直读）。
//
// 每节一个限制包，被 skill_new 的 UseLimit 列按 id 引用；本包只关心其中
// 的武器声明行（r=0,ItemType,<类型>[,==]，多值以 | 分隔），供装备词条的
// 兵器限制过滤（GM 模板装备：武器词条只出声明了该 ItemType 的套路、护腕
// 只出徒手与暗器类）。其余行（LogicState / CurNeiGong 等）语义属技能引擎，
// 这里不收。方言样本（官服表）：
//
//	[5]
//	Comment=必须使用双剑
//	PackCategory=2
//	r=0,ItemType,105,==,
package skilldata

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
)

// UseLimitPack 一节使用限制包（只收武器声明）。
type UseLimitPack struct {
	ID string
	// NeedWeaponTypes r 行声明的必需武器 ItemType（如 [5] → [105]）；
	// 空＝该包没有武器声明。
	NeedWeaponTypes []int32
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

package qinggong

// set.go 组装入口：qgdefine 动作目录 + QGSkill 三层目录 + 客户端页索引 +
// 大轻功套路映射一次装齐。收录面：
//
//	有页索引（ini/ui/wuxue/qinggong_type.ini）→ RestrictToIndex 按页序只留
//	  索引收录的技能（高阶页 6 项：没有 gj_005 / gj_007、门派前缀整批排除）；
//	无页索引（部署根常态）→ 剔门派前缀（QG_SL_/QG_WD_/…）后只留
//	  QingGongName == qinggong_gaojie 或出现在 qgactiverule.ini 行里的技能，
//	  按文件序。

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
)

// SectPrefixes 门派轻功前缀（页索引缺席时的整批排除面）。
var SectPrefixes = []string{"QG_SL_", "QG_WD_", "QG_EM_", "QG_GB_", "QG_JZ_", "QG_TM_", "QG_JL_", "QG_JY_"}

// Set 一棵数据根的大轻功目录全家。
type Set struct {
	Actions *Catalog      // qgdefine.ini（必需）
	Skills  *SkillCatalog // 三层联查（必需）
	Index   *Index        // 客户端页索引（可 nil＝缺席）
	Rush    *RushTable    // gj_qg_skill.ini（可 nil＝缺席）
	root    string
}

// LoadAll 组装入口。Actions / Skills 缺席报错；Index / Rush 缺席容忍。
func LoadAll(root string) (*Set, error) {
	actions, err := Load(root)
	if err != nil {
		return nil, err
	}
	skills, err := LoadSkills(root)
	if err != nil {
		return nil, err
	}
	index, err := LoadIndex(root)
	if err != nil {
		return nil, err
	}
	rush, err := LoadRushTable(root)
	if err != nil {
		rush = nil // 缺席容忍：套路映射回落 typ1
	}
	if index != nil {
		skills.RestrictToIndex(index)
	} else {
		rules, err := loadActiveRuleIDs(root)
		if err != nil {
			return nil, err
		}
		skills.ExcludePrefixes(SectPrefixes)
		keep := func(skill Skill) bool {
			if skill.QingGongName == HighCategoryID {
				return true
			}
			_, listed := rules[skill.ID]
			return listed
		}
		skills.filter(keep)
	}
	return &Set{Actions: actions, Skills: skills, Index: index, Rush: rush, root: root}, nil
}

// Source 数据根。
func (s *Set) Source() string {
	if s == nil {
		return ""
	}
	return s.root
}

// Skill 已学实例的技能行（目录里没有 → ok=false，调用方按旧行形处理）。
func (s *Set) Skill(id string) (Skill, bool) {
	if s == nil {
		return Skill{}, false
	}
	return s.Skills.Lookup(id)
}

// SkillLevelOf 已学实例的当前层（存档没记层的取目录初始层；目录里没有
// 该实例 → 0）。
func (s *Set) SkillLevelOf(id string, saved int32) int32 {
	skill, ok := s.Skill(id)
	if !ok {
		return 0
	}
	return skill.LevelOf(saved)
}

// RushSkillOf 已激活大轻功的冲刺技能名（套路映射缺席回落 typ1）。
func (s *Set) RushSkillOf(active string, seg int) string {
	if s == nil || s.Rush == nil {
		return RushSkillName(seg, 1)
	}
	return s.Rush.RushSkill(active, seg)
}

// TypOf 已激活大轻功的套路号。
func (s *Set) TypOf(id string) (int, bool) {
	if s == nil {
		return 0, false
	}
	return s.Rush.TypOf(id)
}

// loadActiveRuleIDs qgactiverule.ini 里出现过的技能名集合（[ng_*] 节的
// r 行：`r=QG_EM_001,QG_JH_02_001,…`）。文件缺席给空集。
func loadActiveRuleIDs(root string) (map[string]bool, error) {
	data, err := sharedata.ReadTextFile(filepath.Join(root, "share", "skill", "qinggong", "qgactiverule.ini"))
	if err != nil {
		return map[string]bool{}, nil
	}
	out := map[string]bool{}
	err = fskit.ParseItems(data, func(section, key, value string) error {
		if !strings.EqualFold(strings.TrimSpace(key), "r") {
			return nil
		}
		for _, field := range strings.FieldsFunc(value, func(r rune) bool {
			return r == ',' || r == ';' || r == ' ' || r == '\t'
		}) {
			if id := strings.TrimSpace(field); id != "" {
				out[id] = true
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("qinggong: qgactiverule.ini: %w", err)
	}
	return out, nil
}

// filter 按谓词过滤目录（保持页序 / 文件序）。
func (c *SkillCatalog) filter(keep func(Skill) bool) {
	if c == nil {
		return
	}
	order := make([]string, 0, len(c.order))
	for _, id := range c.order {
		if skill, ok := c.byID[id]; ok && keep(skill) {
			order = append(order, id)
		} else {
			delete(c.byID, id)
		}
	}
	c.order = order
}

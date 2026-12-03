package qinggong

// index.go 客户端轻功页索引（ini/ui/wuxue/qinggong_type.ini，部署根可缺席）：
// 每节 [qinggong_type_N] 是一页，r 行＝「类别;技能;技能;…」（首个分号前是
// 类别名）。View46 行序与 ActiveQGSkillRec 的被动行选择都按它（缺席时按
// qgactiverule.ini 的收录面回落，见 set.go）。

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
)

// Index 客户端页索引：类别页序 + 全部收录的技能（页序）+ 类别 → 技能。
type Index struct {
	categories []string
	skills     []string
	byCategory map[string][]string
}

// LoadIndex 读 <root>/ini/ui/wuxue/qinggong_type.ini；文件缺席返回 (nil, nil)
// （部署根没有 ui 目录是常态，调用方按回落面处理）。
func LoadIndex(root string) (*Index, error) {
	data, err := sharedata.ReadTextFile(filepath.Join(root, "ini", "ui", "wuxue", "qinggong_type.ini"))
	if err != nil {
		return nil, nil
	}
	idx := &Index{byCategory: map[string][]string{}}
	seen := map[string]bool{}
	err = fskit.ParseItems(data, func(section, key, value string) error {
		if !strings.EqualFold(strings.TrimSpace(key), "r") {
			return nil
		}
		fields := strings.Split(strings.ReplaceAll(strings.TrimSpace(value), "；", ";"), ";")
		category := ""
		for _, field := range fields {
			id := strings.TrimSpace(field)
			if id == "" {
				continue
			}
			if category == "" {
				category = id
				if !seen[category] {
					seen[category] = true
					idx.categories = append(idx.categories, category)
				}
				continue
			}
			if !seen[id] {
				seen[id] = true
				idx.skills = append(idx.skills, id)
			}
			idx.byCategory[category] = append(idx.byCategory[category], id)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("qinggong: ini/ui/wuxue/qinggong_type.ini: %w", err)
	}
	if len(idx.skills) == 0 {
		return nil, nil
	}
	return idx, nil
}

// Categories 页序类别名（qinggong_1 / qinggong_gaojie …）。
func (i *Index) Categories() []string {
	if i == nil {
		return nil
	}
	return append([]string(nil), i.categories...)
}

// Skills 全部收录技能（页序；跨页不重复）。
func (i *Index) Skills() []string {
	if i == nil {
		return nil
	}
	return append([]string(nil), i.skills...)
}

// SkillsByCategory 一页的技能（页内序）；类别不在索引里返回 nil。
func (i *Index) SkillsByCategory(category string) []string {
	if i == nil {
		return nil
	}
	return append([]string(nil), i.byCategory[strings.TrimSpace(category)]...)
}

// Has 技能是否被索引收录。
func (i *Index) Has(id string) bool {
	if i == nil {
		return false
	}
	for _, skill := range i.skills {
		if skill == id {
			return true
		}
	}
	return false
}

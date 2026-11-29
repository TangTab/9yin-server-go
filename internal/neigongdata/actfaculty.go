package neigongdata

// actfaculty.go 演武丹药表（share/faculty/actfacultyinfo.ini）：每行
//
//	r=<层>,<价格比>,<丹药1>,<丹药2>,<丹药3>
//
// 三张卡的基础值 = 后三列（客户端 faculty_query:GetBaseValue(武学, 层, 卡)，
// 演武窗三张丹药卡面数字）；价格比 = 第二列（GetPriceRatio）。官服帧实证
//（任务-入门 t=872..930，唐门一内）：1 层行 `1,11,10,40,130`，点第三张卡
// 费用 1430 = 11×130、收益 130×N（N 随机）；2 层行 `2,11,20,60,180`，费用
// 1980 = 11×180、收益 180×N。表里共 2290 节（含生活技能），只按 configId
// 查，不做前缀过滤。个别行尾多一个逗号（6 段），按前 5 段取。

import (
	"strings"
)

// ActFacultyRow 演武丹药行（某武学某一层）。
type ActFacultyRow struct {
	PriceRatio int32    // 价格比：费用 = PriceRatio × Base[卡]（文）
	Base       [3]int32 // 三张丹药卡的基础值（收益 = Base[卡] × 随机倍率）
}

// ActFacultyRow configId 的书在 level 层的演武行（表缺行/畸形行 ok=false）。
func (c *Catalog) ActFacultyRow(configID string, level int32) (ActFacultyRow, bool) {
	if c == nil {
		return ActFacultyRow{}, false
	}
	row, ok := c.actFaculty[configID][level]
	return row, ok
}

// loadActFaculty 解析 actfacultyinfo.ini（缺席降级空表：演武选卡按表缺行拒收）。
func (c *Catalog) loadActFaculty(path string) {
	_ = parseINI(path, func(section, key, value string) error {
		if key != "r" {
			return nil
		}
		parts := strings.Split(value, ",")
		if len(parts) < 5 {
			return nil
		}
		level, err := parseInt32(parts[0])
		if err != nil {
			return nil
		}
		row := ActFacultyRow{}
		if row.PriceRatio, err = parseInt32(parts[1]); err != nil {
			return nil
		}
		for i := 0; i < 3; i++ {
			if row.Base[i], err = parseInt32(parts[i+2]); err != nil {
				return nil
			}
		}
		if c.actFaculty[section] == nil {
			c.actFaculty[section] = map[int32]ActFacultyRow{}
		}
		c.actFaculty[section][level] = row
		return nil
	})
}

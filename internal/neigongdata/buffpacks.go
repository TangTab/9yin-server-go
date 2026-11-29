// buffpacks.go 运行内功的常驻 buff 层——内功三层来源（设计书 §4.1）里此前没接的
// 第三层。
//
// 内功每一层的档行（neigong_varprop）可以带 BufferID × BufferLevel：运行这本
// 内功到这一层，buff 就常驻在玩家身上（用户 2026-11-29 口径：运行后就有，一般
// 6 级起，以档行配置为准——客户端树实测 473 本里 321 本从 6 级起、53 本从 1 级
// 起、8 本 4~5 级起、91 本没有）。它的等级档在 buff_varprop：
//
//	buff_new[BufferID].StaticData → buff_static[StaticData].MinVarPropNo..MaxVarPropNo
//	                             → buff_varprop[Min + BufferLevel − 1].@PropModifyPackRec
//
// 常规宗派内功的常驻 buff 档只带 EventProcess（事件脚本，不归属性系统）；带属性
// 包的是特色内功（气桩功罡气 +5、明玉功移速、六合经暴击伤害、擒龙功每击伤害…）
// 和副本内功（万影镜天、夜访皇城）。客户端树实测：内功档行引用的 buff 等级档
// 1,690 个，带属性包的 101 个，共 66 个包、166 行、36 种属性。
package neigongdata

import "strconv"

// DeprecatedBuffPacks 废弃的常驻 buff 属性包（用户 2026-11-30 裁决）：擒龙功是内功、
// 不是伤害技能，在别的数据里不带伤害数据——它常驻 buff 上那组「每击伤害提高」的
// 公式行包（97481–97485，五系 DamageAdd → damage_calculate 30060–30064）是废弃数据，
// 运行擒龙功不生效。设计书 K25。
var DeprecatedBuffPacks = map[string]bool{
	"97481": true, "97482": true, "97483": true, "97484": true, "97485": true,
}

// IsDeprecatedBuffPack 某个常驻 buff 属性包是否已废弃（不计入、不下发）。
func IsDeprecatedBuffPack(id string) bool { return DeprecatedBuffPacks[id] }

// RunningPacks 运行书当前层的全部属性包 ID（@PropModifyPackRec，源表序）：
//
//	row   档行自己的包（资源四件为主；客户端树 1,709 个包只有 5 种属性名）
//	buff  档行 BufferID × BufferLevel 指向的常驻 buff 档上的包
//
// 档行查不到（StaticData 没有区间、层越界）返回 ok=false。档行没带 BufferID、或
// buff 目录缺行 / 层越界时 buff 为空——常驻 buff 不给属性，不是错误。
func (c *Catalog) RunningPacks(staticData, level int32) (row, buff []string, ok bool) {
	if c == nil {
		return nil, nil, false
	}
	entry, exists := c.ranges[staticData]
	if !exists || entry.min <= 0 || entry.max < entry.min {
		return nil, nil, false
	}
	var id int32
	var record VarProp
	for vid := entry.min; vid <= entry.max; vid++ {
		if candidate, found := c.varProps[vid]; found && candidate.Level == level {
			id, record, ok = vid, candidate, true
			break
		}
	}
	if !ok {
		return nil, nil, false
	}
	for _, pack := range c.varPacks[id] {
		row = append(row, strconv.FormatInt(int64(pack), 10))
	}
	if record.BufferID == "" || record.BufferLevel <= 0 {
		return row, nil, true
	}
	static, found := c.buffStatic[record.BufferID]
	if !found {
		return row, nil, true
	}
	rng, found := c.buffVarRanges[int32(static)]
	if !found || rng.min <= 0 || record.BufferLevel > rng.max-rng.min+1 {
		return row, nil, true
	}
	for _, pack := range c.buffVarPacks[rng.min+record.BufferLevel-1] {
		if !DeprecatedBuffPacks[pack] {
			buff = append(buff, pack)
		}
	}
	return row, buff, true
}

// BuffLevelRange 某 buff 的等级档数（buff_static 没有区间时 ok=false）——诊断与
// 测试用。
func (c *Catalog) BuffLevelRange(buffID string) (levels int32, ok bool) {
	if c == nil {
		return 0, false
	}
	static, found := c.buffStatic[buffID]
	if !found {
		return 0, false
	}
	rng, found := c.buffVarRanges[int32(static)]
	if !found || rng.min <= 0 || rng.max < rng.min {
		return 0, false
	}
	return rng.max - rng.min + 1, true
}

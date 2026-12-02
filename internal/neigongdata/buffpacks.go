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
	id, record, ok := c.runningRow(staticData, level)
	if !ok {
		return nil, nil, false
	}
	for _, pack := range c.varPacks[id] {
		row = append(row, strconv.FormatInt(int64(pack), 10))
	}
	if buffRow, found := c.buffLevelRow(record); found {
		for _, pack := range c.buffVarPacks[buffRow] {
			if !DeprecatedBuffPacks[pack] {
				buff = append(buff, pack)
			}
		}
	}
	return row, buff, true
}

// RunningSkillPacks 运行书当前层档行的 @SkillModifyPackRec（源表序）。按键名是技能
// 参数包，但客户端树里内功档 24,016 行全部指向 2893 / 2894 / 2895——不在
// skillpack.ini，落在 proppack 的「刚伤害 +965 / 970 / 975」（刚伤阶梯包 2701–2895
// 的末三档）。用户 2026-12-02 裁决按数据接进面板：宿主按「skillpack.ini 没有此节」
// 判成属性包后并进档行包（fssoloworld/attrformula.go）；真是技能参数包的不进容器。
// 档行查不到、档行没带时为 nil。
func (c *Catalog) RunningSkillPacks(staticData, level int32) []string {
	id, _, ok := c.runningRow(staticData, level)
	if !ok {
		return nil
	}
	return c.skillVarPacks[id]
}

// RunningEquipPacks 运行书当前层常驻 buff 档上的「按已穿武器类型生效」的条件属性包
// （buff_varprop 的 @EquipModifyPackRec → modifypack/equippack；如锦衣三内「使用双手剑类
// 武器时武器攻击力 +13」）。行生不生效由面板按已穿装备判定（entergen givePackRows）。
// 档行查不到、没带常驻 buff、或 buff 档不带条件包时为空。
func (c *Catalog) RunningEquipPacks(staticData, level int32) []string {
	_, record, ok := c.runningRow(staticData, level)
	if !ok {
		return nil
	}
	buffRow, found := c.buffLevelRow(record)
	if !found {
		return nil
	}
	return c.buffVarEquipPacks[buffRow]
}

// runningRow 运行书某一层的档行：行号与档行（StaticData 没有区间 / 层越界 ok=false）。
func (c *Catalog) runningRow(staticData, level int32) (id int32, record VarProp, ok bool) {
	if c == nil {
		return 0, VarProp{}, false
	}
	entry, exists := c.ranges[staticData]
	if !exists || entry.min <= 0 || entry.max < entry.min {
		return 0, VarProp{}, false
	}
	for vid := entry.min; vid <= entry.max; vid++ {
		if candidate, found := c.varProps[vid]; found && candidate.Level == level {
			return vid, candidate, true
		}
	}
	return 0, VarProp{}, false
}

// buffLevelRow 档行 BufferID × BufferLevel 指向的常驻 buff 等级档的行号（档行没带
// buff、buff 目录缺行 / 层越界 ok=false）。
func (c *Catalog) buffLevelRow(record VarProp) (int32, bool) {
	if record.BufferID == "" || record.BufferLevel <= 0 {
		return 0, false
	}
	static, found := c.buffStatic[record.BufferID]
	if !found {
		return 0, false
	}
	rng, found := c.buffVarRanges[int32(static)]
	if !found || rng.min <= 0 || record.BufferLevel > rng.max-rng.min+1 {
		return 0, false
	}
	return rng.min + record.BufferLevel - 1, true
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

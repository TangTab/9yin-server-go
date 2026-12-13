// internal_props.go 服务端内部属性登记表。
//
// 属性包里有一批属性名不在官服协议表里，也不是写错——它们只在服务端生效、
// 不下发给客户端（协议表是可同步属性的表）。语义取自所在包的中文注释
// （设计书 §2.4）。只登记语义清楚的；符号、刻度或作用不明的留在未解析，
// 等实现对应系统时再核实后追加。
//
// 槽号按登记顺序从 InternalBase 起。只能在末尾追加，不要插入或改序。
package attrdef

type internalDef struct {
	name string
	unit Unit
	note string
}

var internalDefs = []internalDef{
	{name: "MPConsumeMul", unit: UnitRatio, note: "内力消耗倍率修改（−1 = −100%）；技能系统消费"},
	{name: "QingGongConsumeMul", unit: UnitRatio, note: "轻功消耗倍率修改"},
	{name: "SPConsumeMul", unit: UnitRatio, note: "怒气消耗倍率修改"},
	{name: "HPConsumeMul", unit: UnitRatio, note: "气血消耗倍率修改"},
	{name: "CoolDownTimeMul", unit: UnitRatio, note: "冷却时间倍率修改；技能系统消费"},

	{name: "CantUseSkill", unit: UnitPoints, note: "禁用技能（瘫痪、狮子吼、不可攻击状态）；> 0 生效。协议表里只有反义的 CanUseSkill"},
	{name: "CantUseSkill1", unit: UnitPoints, note: "分通道禁用技能 1（无敌锁定）"},
	{name: "CantUseSkill2", unit: UnitPoints, note: "分通道禁用技能 2"},
	{name: "CantUseSkill3", unit: UnitPoints, note: "分通道禁用技能 3"},
	{name: "CantUseItem", unit: UnitPoints, note: "禁用道具；> 0 生效"},

	{name: "CantHitEffect", unit: UnitPoints, note: "霸体：免疫受击效果（倚天霸体、长风镖局霸体）"},
	{name: "CantDie", unit: UnitPoints, note: "不会死亡（傲寒六诀、帮会旗帜不死）"},
	{name: "Invisible", unit: UnitPoints, note: "隐身"},
	{name: "CantRun", unit: UnitPoints, note: "不可奔跑"},
	{name: "Protected", unit: UnitPoints, note: "摆摊保护：不能移动、轻功、技能、交易、物品"},
	{name: "IgnoreSheild", unit: UnitPercent, note: "穿透百分比（「30% 穿透」写 30）"},
	{name: "IgnoreSheilddef", unit: UnitPercent, note: "与 IgnoreSheild 并列的护盾穿透类属性；NPC 实力包里一律置 0，语义待核"},

	{name: "CantHitDownEffect", unit: UnitPoints, note: "免疫击倒（命中控制种类表 ControlKind.xml 的 Immune 位）"},
	{name: "CantHitOutEffect", unit: UnitPoints, note: "免疫击飞（同上）"},
	{name: "CantHitBackEffect", unit: UnitPoints, note: "免疫击退（同上）"},
}

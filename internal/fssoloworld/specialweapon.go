package fssoloworld

// specialweapon.go 特殊武器——各宗派的镇派兵器（13 把 *_leader_*_001）与倚天剑
// （sword_ytj_001）：词条按角色实力等级分档的兵器（装备系统模型设计书 §7.14）。
//
// 数据事实（部署根与仓内 testdata 同值；盘点见 2433 线
// docs/systems/镇派兵器与娃娃宝物随机属性.md §2）：
//
//	镇派兵器  @PropModifyPackRec=95258 / 95259 / 95252 / 95253（气血 / 内力 / 轻功值 /
//	          招架耐力上限），各 11 行、按实力点数 10 级波段（109141–109151）命中一行；
//	          另有 5–8 条 @SkillModifyPackRec（本门招式「威力增加 10 成」）
//	倚天剑    专属包 95510–95513，各 14 行、5 级波段（16524–16537）；条件是
//	          24545–24558 ＝ 波段 & 24559，24559 ＝ 华山论剑开关族（18418|18419|
//	          18420|18456|118500，五个 Type 19 场景函数门）；没有招式包
//
// 本仓的落点：
//
//	面板   四条属性走既有的装备来源（模板包的行交给容器，常量条件行由 condrule 求值）——
//	       实力点数变了跟着换波段（活算，不落实例；2433 线 zhenpaiDynamicValues 同口径）
//	倚天剑 华山论剑开关 24559 本服没有这个玩法，求值器登记为恒真（condrule.Load 的 allow）：
//	       只看波段
//	词条   行上挂模板包记录行＋EffectPackID（entergen.SetSpecialWeaponPacks）
//	换档   applyPowerLevel：面板变了补推
//
// 「特殊武器」按数据认，不写死名单：模板的属性包里有一个「每一行都带条件、条件求得了、
// 且只看实力点数」的包。定制兵器（60501 族）上的「镇派兵器（仅宗派战）」族（14884–
// 14887）条件是「波段 & 宗派战状态」（InteractStatus==173）——多看一个属性，不算，行为
// 不变；条件里掺了求不了的场景门的同理（Known 不认）。

import (
	"strconv"

	"github.com/lizhanyin/9yin-server-go/internal/condrule"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/equipdata"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
)

// specialWeaponSwitchCond 登记为恒真的玩法开关：倚天剑词条的华山论剑开关 24559（＝
// 18418|18419|18420|18456|118500，五个 Type 19 场景函数门）。登记它一个就够——五个叶子
// 只被它的公式引用，登记后公式不再展开。它另被 27595（＝ 110625 & 24559：proppack 14 行、
// skillpack 230 行的条件）引用，那一半 110625 是求不了的场景门，27595 登记前后都恒假。
const specialWeaponSwitchCond = "24559"

// strengthScaled 属性包是不是「按实力等级分档」的动态包：每一行都带条件，条件求得了，
// 且只看实力点数（恒真的开关不带属性名，不计）。求不了的叶子同样不带属性名——所以
// 「波段 & 求不了的场景门」要靠 Known 排除。调用方保证 pack / evaluator 非空。
func strengthScaled(pack *modifypack.Pack, evaluator *condrule.Evaluator) bool {
	if len(pack.Rows) == 0 {
		return false
	}
	for _, row := range pack.Rows {
		if !evaluator.Known(row.Cond) {
			return false
		}
		if props := evaluator.Props(row.Cond); len(props) != 1 || props[0] != "PowerLevel" {
			return false
		}
	}
	return true
}

// specialWeaponTable 特殊武器表：按装备目录 / 属性包集 / 条件求值器三样输入建一次。任一
// 输入换了（换数据根、测试重置目录）下一次取面重建。
type specialWeaponTable struct {
	catalog   *equipdata.Catalog
	packs     *modifypack.Set
	evaluator *condrule.Evaluator
	items     map[string]entergen.SpecialWeaponPacks
}

// specialWeaponsCached 上一次建的表；equipCatalogMu 保护（装备目录与求值器也在那把锁后面换）。
var specialWeaponsCached *specialWeaponTable

// specialWeaponPacksOf 特殊武器的模板包取面（entergen.SetSpecialWeaponPacks 登记）：
// ok=false＝不是特殊武器（或装备目录 / 属性包集 / 求值器还没就位）。表在第一次取面时才建，
// 不跟着装备目录装载时建——registerAttrSources 里 registerEquipPanel 先于
// modifypack.SetDefault，那会儿属性包集还没登记。
func specialWeaponPacksOf(configID string) (entergen.SpecialWeaponPacks, bool) {
	equipCatalogMu.Lock()
	catalog, packs, evaluator := equipCatalogCached, modifypack.Default(), condEvalCached
	table := specialWeaponsCached
	if table == nil || table.catalog != catalog || table.packs != packs || table.evaluator != evaluator {
		table = buildSpecialWeapons(catalog, packs, evaluator)
		specialWeaponsCached = table
	}
	equipCatalogMu.Unlock()
	found, ok := table.items[configID]
	return found, ok
}

// buildSpecialWeapons 按三样输入建表（调用方持 equipCatalogMu）；输入不全给空表。
func buildSpecialWeapons(catalog *equipdata.Catalog, packs *modifypack.Set, evaluator *condrule.Evaluator) *specialWeaponTable {
	table := &specialWeaponTable{catalog: catalog, packs: packs, evaluator: evaluator,
		items: map[string]entergen.SpecialWeaponPacks{}}
	if catalog != nil && packs != nil && evaluator != nil {
		catalog.Each(func(item equipdata.Item) bool {
			for _, pid := range item.Packs {
				if pack, found := packs.Prop(pid); found && strengthScaled(pack, evaluator) {
					effect, _ := strconv.Atoi(item.EffectPackID)
					table.items[item.ConfigID] = entergen.SpecialWeaponPacks{
						Props: item.Packs, Skills: item.SkillPacks, EffectPack: effect,
					}
					break
				}
			}
			return true
		})
	}
	return table
}

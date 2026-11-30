package treasure

import (
	"math/rand"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// StarOf 宝物稀有度（= 视图属性 CurGrandPropCounts；客户端 tooltip 画「稀有度」
// 行，副套路费用按它分档）：任一系凑齐 grand_prop_list 三件套 → 3 级，再按对应
// grand_prop_ex_list 逐件 +1（最高 5 级）；凑不出 → 有效词条条数封顶 2；未辨识恒 0。
func (t *Tables) StarOf(props []rolestate.TreasureProp) int32 {
	if t.addTaolu == nil || len(t.addTaolu.GrandPropList) == 0 || len(props) == 0 {
		return 0
	}
	owned := make(map[int32]bool, len(props))
	for _, row := range props {
		owned[row.ID] = true
	}
	best := int32(0)
	for i, group := range t.addTaolu.GrandPropList {
		complete := true
		for _, pid := range group {
			if !owned[pid] {
				complete = false
				break
			}
		}
		if !complete {
			continue
		}
		star := int32(len(group))
		if i < len(t.addTaolu.GrandPropExList) {
			for _, pid := range t.addTaolu.GrandPropExList[i] {
				if owned[pid] {
					star++
				}
			}
		}
		if star > best {
			best = star
		}
	}
	if best > 0 {
		return best
	}
	valid := map[int32]bool{}
	for _, group := range t.addTaolu.GrandPropList {
		for _, pid := range group {
			valid[pid] = true
		}
	}
	for _, group := range t.addTaolu.GrandPropExList {
		for _, pid := range group {
			valid[pid] = true
		}
	}
	count := int32(0)
	for pid := range owned {
		if valid[pid] {
			count++
		}
	}
	if count > starFallbackCap {
		count = starFallbackCap
	}
	return count
}

// SecondTaoLuSlots 副套路槽数（表缺席退缺省 4）。
func (t *Tables) SecondTaoLuSlots() int32 {
	if t.addTaolu == nil || t.addTaolu.Slots <= 0 {
		return SecondTaoLuDefaultSlots
	}
	return t.addTaolu.Slots
}

// OpenCostTiers / SetCostTiers 副套路开通 / 指定的分档定价（表缺席 nil）。
func (t *Tables) OpenCostTiers() []Tier {
	if t.addTaolu == nil {
		return nil
	}
	return t.addTaolu.OpenCost
}

func (t *Tables) SetCostTiers() []Tier {
	if t.addTaolu == nil {
		return nil
	}
	return t.addTaolu.SetCost
}

// SlotCost 某槽位开通/指定需要的火浣台数（按稀有度分档）；无定价 ok=false。
func (t *Tables) SlotCost(tiers []Tier, slot, star int32) (int32, bool) {
	if t.addTaolu == nil || slot <= 0 || len(tiers) == 0 {
		return 0, false
	}
	costID := tierValue(tiers, star)
	if costID <= 0 {
		return 0, false
	}
	n, ok := t.addTaolu.CostID[costID][slot]
	return n, ok && n > 0
}

// IsGupu 套路（数字 id）是否古谱武学（最多占 1 个副套路槽）。
func (t *Tables) IsGupu(taoluNum int32) bool {
	if t.addTaolu == nil || len(t.addTaolu.GupuNames) == 0 {
		return false
	}
	name, ok := t.taoluNameByNum[taoluNum]
	return ok && t.addTaolu.GupuNames[name]
}

// GupuSlotOf 已指定古谱武学的副套路槽号（0＝没有）：从已落库的技能行反查。
func (t *Tables) GupuSlotOf(skills []rolestate.TreasureSkill) int32 {
	if t.addTaolu == nil || len(t.addTaolu.GupuNames) == 0 {
		return 0
	}
	seen := map[int32]bool{}
	for _, s := range skills {
		if s.TaoLuType <= 0 || seen[s.TaoLuType] {
			continue
		}
		seen[s.TaoLuType] = true
		if name, ok := t.taoluNameByStore[s.ID]; ok && t.addTaolu.GupuNames[name] {
			return s.TaoLuType
		}
	}
	return 0
}

// TaoluSkillValue 按招式数值段与宝物等级掷值：段内一级一行（第 N 行＝等级 N），
// 与客户端「可洗练最大属性」列同口径；缺段退全局 5~80。
func (t *Tables) TaoluSkillValue(limitNo, level int32) float64 {
	rows := t.limitList[limitNo]
	if len(rows) == 0 {
		return float64(SkillMinValue + rand.Int31n(SkillMaxValue-SkillMinValue+1))
	}
	row := rows[limitRow(len(rows), level)]
	lo, hi := row[0], row[1]
	if hi <= lo {
		return float64(lo)
	}
	return float64(lo + rand.Int31n(hi-lo+1))
}

// TaoluRows 套路数字 id 下的招式段（按 skillstore 节号升序）。
func (t *Tables) TaoluRows(taoluNum int32) []TaoluSkillDef {
	return t.taoluRowsByNum[taoluNum]
}

// AnyTaoluTemplate 任意一个有招式段的套路模板号（洗炼池缺失时的兜底）。
func (t *Tables) AnyTaoluTemplate() (int32, bool) {
	nums := make([]int32, 0, len(t.taoluRowsByNum))
	for num, rows := range t.taoluRowsByNum {
		if len(rows) > 0 {
			nums = append(nums, num)
		}
	}
	if len(nums) == 0 {
		return 0, false
	}
	return nums[rand.Intn(len(nums))], true
}

// RollTaoluSkillRows 按模板号掷主套路技能行。want>0 封顶条数（套路指定 / 副套路
// 指定传 AssignSkillRows）；want<=0 整包该套路全部招式（技能洗炼）。
func (t *Tables) RollTaoluSkillRows(level, templateID, want int32) ([]rolestate.TreasureSkill, bool) {
	rows := t.taoluRowsByNum[templateID]
	if len(rows) == 0 {
		return nil, false
	}
	out := make([]rolestate.TreasureSkill, 0, len(rows))
	for _, def := range pickTaoluDefs(rows, want) {
		out = append(out, rolestate.TreasureSkill{ID: def.StoreIndex, Value: t.TaoluSkillValue(def.LimitListNo, level)})
	}
	return out, len(out) > 0
}

// pickTaoluDefs 从招式段里随机取 want 条（不足给全部；want<=0 给全部）。
func pickTaoluDefs(defs []TaoluSkillDef, want int32) []TaoluSkillDef {
	n := len(defs)
	if want > 0 && int(want) < n {
		n = int(want)
	}
	if n >= len(defs) {
		return append([]TaoluSkillDef(nil), defs...)
	}
	order := rand.Perm(len(defs))
	out := make([]TaoluSkillDef, 0, n)
	for _, i := range order[:n] {
		out = append(out, defs[i])
	}
	return out
}

// RefreshPool 技能洗炼门类的换套路池（文件缺失 nil：调用方退回任意套路）。
func (t *Tables) RefreshPool(skillType int32) *RefreshPool {
	return t.refreshPools[skillType]
}

// RefreshTemplateFor 按 0..9999 掷点挑模板号：先匹配核心区段，否则其它池等概率。
func (t *Tables) RefreshTemplateFor(pool *RefreshPool, roll int) (int32, bool) {
	if pool == nil {
		return 0, false
	}
	if roll < 0 {
		roll = 0
	}
	roll %= 10000
	for _, sp := range pool.Special {
		if int32(roll) >= sp[0] && int32(roll) <= sp[1] {
			return sp[2], true
		}
	}
	if len(pool.Other) == 0 {
		return 0, false
	}
	return pool.Other[roll%len(pool.Other)], true
}

// AssignCostFor 指定某套路需要的套路值：先查 [special_cost]，再按品阶查
// [normal_cost]；品阶查不到按最贵档收（绝不误判成免费）。模板号不在 [taolu]
// 里 ok=false。
func (t *Tables) AssignCostFor(templateID int32) (int32, bool) {
	name, ok := t.taoluNameByNum[templateID]
	if !ok {
		return 0, false
	}
	if cost, ok := t.specialCost[templateID]; ok {
		return cost, true
	}
	if grade, ok := t.gradeOfName[name]; ok {
		if cost, ok := t.normalCost[grade]; ok {
			return cost, true
		}
	}
	if t.normalCostMax > 0 {
		return t.normalCostMax, true
	}
	return 0, false
}

// UpgradeRuleFor 当前等级的精炼规则（只有 64/84/94/124 等档可升）。
func (t *Tables) UpgradeRuleFor(level int32) (UpgradeRule, bool) {
	rule, ok := t.upgrade[level]
	return rule, ok
}

// TaoluIDOf 主套路名（第一条主套路技能行所在套路的 ConfigID）；没有技能行返回
// 空串不下发——客户端 tooltip「套路加成」区保持空白。
func (t *Tables) TaoluIDOf(skills []rolestate.TreasureSkill) string {
	for _, row := range skills {
		if row.TaoLuType != 0 {
			continue
		}
		return t.store.ByIndex[row.ID].Taolu
	}
	return ""
}

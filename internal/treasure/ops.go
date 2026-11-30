package treasure

import (
	"sort"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// SyncCombat 由权威行重算战斗轨：Props＝每条属性行显示值对应的 proppack（无同值
// 包的行只有显示）。招式行不走 skillpack——宝物「每击伤害＋N」的掷值 N 是实例态、没有
// 对应的包，结算侧出招时按 CombatSkillAdds 现查；这里把 Skills 清空（2026-12-01 订正：
// 此前接的是 PackCategory=5「威力提升 1 成」包，固定 +10%，与 skillstore 的
// 「招式, 伤害分支」＋ limitelist 掷值不是一回事）。任何改动权威行的操作收尾都调它。
func (t *Tables) SyncCombat(st *rolestate.TreasureState, traits *rolestate.ItemTraits) {
	var props []string
	for _, p := range st.RandomProps {
		if id := t.PropPackOf(p.ID, p.Value); id != "" {
			props = append(props, id)
		}
	}
	traits.Props = props
	traits.Skills = nil

	// 行帧要发的派生位：主套路名与稀有度。
	if t.store != nil {
		st.TaoluID = t.TaoluIDOf(st.RandomSkills)
	}
	st.Star = t.StarOf(st.RandomProps)
}

// SkillAdd 宝物招式行给某一招的参数加成。
type SkillAdd struct {
	Skill string  // 招式 ConfigID（skillstore 的 SubSkill）
	Param string  // 伤害分支（PhyDamageAdd / StiDamageAdd…）
	Value float64 // 掷值 N（每击伤害）
}

// CombatSkillAdds 战斗轨的招式行：主套路行与当前激活副套路槽行，每条按 skillstore 的
// SubSkill 展开（一节可写多条，如无忌变体）——「每击伤害＋N」加到招式的 <系>DamageAdd
// 参数（skillstore「招式, 伤害分支」＋ limitelist 掷值；客户端伤害提示式里 ÷ 段数之后的
// SkillDamageAdd）。同一招被多行命中时各自相加。
func (t *Tables) CombatSkillAdds(st *rolestate.TreasureState) []SkillAdd {
	if t == nil || st == nil || t.store == nil {
		return nil
	}
	var out []SkillAdd
	for _, s := range st.RandomSkills {
		if !IsMainTaoluSkillRow(s) && s.TaoLuType != st.SecondTaoLuActive {
			continue // 未激活的副套路槽不参与加成
		}
		row, ok := t.store.ByIndex[s.ID]
		if !ok {
			continue
		}
		for _, sub := range row.SubSkills {
			if sub.Skill == "" || sub.DamageProp == "" {
				continue
			}
			out = append(out, SkillAdd{Skill: sub.Skill, Param: sub.DamageProp, Value: s.Value})
		}
	}
	return out
}

// KeptProps 属性洗炼保留的行：前 2 条 + 显式锁定行。
func KeptProps(props []rolestate.TreasureProp) []rolestate.TreasureProp {
	kept := make([]rolestate.TreasureProp, 0, len(props))
	for i, p := range props {
		if i < 2 || p.Lock != 0 {
			kept = append(kept, p)
		}
	}
	return kept
}

// PreviewResetValues 属性值重制的结果：行数与行种类不变，只重掷未锁定属性行的
// 数值与主套路招式行的数值（锁定行原样保留）。
func (t *Tables) PreviewResetValues(st *rolestate.TreasureState, level int32) ([]rolestate.TreasureProp, []rolestate.TreasureSkill) {
	props := append([]rolestate.TreasureProp(nil), st.RandomProps...)
	for i := range props {
		if props[i].Lock != 0 {
			continue
		}
		props[i].Value = t.PropRollValue(props[i].ID)
	}
	skills := append([]rolestate.TreasureSkill(nil), st.RandomSkills...)
	for i := range skills {
		if !IsMainTaoluSkillRow(skills[i]) {
			continue
		}
		skills[i].Value = t.SkillRollValue(skills[i], level)
	}
	return props, skills
}

// SetPropLock 锁定/解锁某一行（col2）；行号越界返回 false。
func SetPropLock(st *rolestate.TreasureState, row int32, lock bool) bool {
	if row < 0 || row >= int32(len(st.RandomProps)) {
		return false
	}
	if lock {
		st.RandomProps[row].Lock = 1
	} else {
		st.RandomProps[row].Lock = 0
	}
	return true
}

// ApplyUpgrade 精炼落库：等级写 QLV、进程档写 Step、实力限制写 ReqLevel。
func ApplyUpgrade(st *rolestate.TreasureState, traits *rolestate.ItemTraits, rule UpgradeRule) {
	traits.Level = int(rule.QLV)
	st.TersureLevel = rule.Step
	st.TersureReqLevel = rule.ReqLevel
}

// SaveMainSkills 技能替换：主套路行整体换成 rolled，副套路行原样保留。
func SaveMainSkills(st *rolestate.TreasureState, rolled []rolestate.TreasureSkill) {
	next := make([]rolestate.TreasureSkill, 0, len(rolled)+len(st.RandomSkills))
	next = append(next, rolled...)
	for _, row := range st.RandomSkills {
		if !IsMainTaoluSkillRow(row) {
			next = append(next, row)
		}
	}
	st.RandomSkills = next
}

// AddSecondTaolu 副套路开通：只能按顺序开下一槽；成功时若没有激活槽则激活它。
func AddSecondTaolu(st *rolestate.TreasureState, unlock, slots int32) bool {
	if unlock <= 0 || unlock > slots || unlock != st.SecondTaoLuCounts+1 {
		return false
	}
	st.SecondTaoLuCounts = unlock
	if st.SecondTaoLuActive <= 0 {
		st.SecondTaoLuActive = unlock
	}
	return true
}

// PreviewSecondTaolu 副套路指定：从套路的招式段里随机取 AssignSkillRows 条，Flag
// 记目标槽号（客户端按 col7 筛行）。
func (t *Tables) PreviewSecondTaolu(level, taoluNum, slot int32) []rolestate.TreasureTemp {
	defs := pickTaoluDefs(t.TaoluRows(taoluNum), AssignSkillRows)
	out := make([]rolestate.TreasureTemp, 0, len(defs))
	for _, def := range defs {
		out = append(out, rolestate.TreasureTemp{
			Type:  TempTypeSkill,
			ID:    def.StoreIndex,
			Value: t.TaoluSkillValue(def.LimitListNo, level),
			Flag:  slot,
		})
	}
	return out
}

// SecondTaoluPending 预览行里的目标槽号与待落库行（副套路替换用）；没有预览
// 返回 slot=0。
func SecondTaoluPending(temp []rolestate.TreasureTemp) (slot int32, pending []rolestate.TreasureTemp) {
	for _, row := range temp {
		if row.Type != TempTypeSkill || row.Flag <= 0 {
			continue
		}
		if slot == 0 {
			slot = row.Flag
		}
		pending = append(pending, row)
	}
	return slot, pending
}

// SaveSecondTaolu 副套路替换：同槽旧行整体换掉、预览行落库并激活该槽。
func SaveSecondTaolu(st *rolestate.TreasureState, slot int32, pending []rolestate.TreasureTemp) {
	skills := make([]rolestate.TreasureSkill, 0, len(st.RandomSkills)+len(pending))
	for _, row := range st.RandomSkills {
		if row.TaoLuType == slot {
			continue
		}
		skills = append(skills, row)
	}
	for _, row := range pending {
		skills = append(skills, rolestate.TreasureSkill{ID: row.ID, SkillID: row.SkillID, Value: row.Value, TaoLuType: slot})
	}
	st.RandomSkills = skills
	st.SecondTaoLuActive = slot
}

// AssignedSlots 已指定过套路的副套路槽号（升序）。
func AssignedSlots(skills []rolestate.TreasureSkill) []int32 {
	seen := map[int32]bool{}
	var out []int32
	for _, s := range skills {
		if s.TaoLuType > 0 && !seen[s.TaoLuType] {
			seen[s.TaoLuType] = true
			out = append(out, s.TaoLuType)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// ChangeSecondTaolu 副套路切换：在已指定套路的槽之间循环激活；返回 (旧, 新)。
func ChangeSecondTaolu(st *rolestate.TreasureState) (from, next int32, ok bool) {
	assigned := AssignedSlots(st.RandomSkills)
	if len(assigned) == 0 {
		return 0, 0, false
	}
	next = assigned[0]
	for _, s := range assigned {
		if s > st.SecondTaoLuActive {
			next = s
			break
		}
	}
	return st.SecondTaoLuActive, next, true
}

// MaxValues S2C 514 的「可重制最大值」列：RandomPropRec 行序 + 主套路
// RandomSkillRec 行序，逐行一个值。
func (t *Tables) MaxValues(st *rolestate.TreasureState, level int32) []int32 {
	values := make([]int32, 0, len(st.RandomProps)+len(st.RandomSkills))
	for _, row := range st.RandomProps {
		values = append(values, PropMaxValue(row.ID))
	}
	for _, row := range st.RandomSkills {
		if IsMainTaoluSkillRow(row) {
			values = append(values, t.SkillMaxValue(row, level))
		}
	}
	return values
}

// TempRows 由给定的属性行与招式行生成预览行（属性行在前、招式行在后）。
func TempRows(props []rolestate.TreasureProp, skills []rolestate.TreasureSkill) []rolestate.TreasureTemp {
	out := make([]rolestate.TreasureTemp, 0, len(props)+len(skills))
	for _, p := range props {
		out = append(out, rolestate.TreasureTemp{Type: TempTypeProp, ID: p.ID, Value: p.Value})
	}
	for _, s := range skills {
		out = append(out, rolestate.TreasureTemp{Type: TempTypeSkill, ID: s.ID, Value: s.Value})
	}
	return out
}

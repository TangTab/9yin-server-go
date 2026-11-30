package treasure

import (
	"math/rand"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// family 一个词条族：propID 是 propstore.ini 节号（RandomPropRec.ID），propName
// 是 propstore.ini 缺席时的 PropName 回落；dispMin/dispMax 是显示数值带
// （参考服按官服六/七品截图标定，非帧数据）。
type family struct {
	label            string
	propID           int32
	propName         string
	dispMin, dispMax int32
}

// families 随机属性池（32 族，参考服 treasureStatPacks 同表同序）。
var families = []family{
	{"气血上限", 0, "MaxHPAdd", 120, 500},
	{"内力上限", 1, "MaxMPAdd", 60, 300},
	{"气血恢复速率", 2, "HPUpSpeedAdd", 4, 30},
	{"内力恢复速率", 3, "MPUpSpeedAdd", 2, 20},
	{"招架耐力上限", 4, "MaxParryAdd", 60, 400},
	{"轻功值上限", 6, "MaxQingGongPointAdd", 1, 24},
	{"近身威力", 7, "MeleePowerAdd", 2, 20},
	{"远程威力", 8, "ShotPowerAdd", 2, 20},
	{"内功威力", 9, "MagicPowerAdd", 5, 20},
	{"外功暴击率", 14, "PhyVaProbAdd", 1, 3},
	{"内功暴击率", 17, "MagicVaProbAdd", 1, 3},
	{"外功命中率", 20, "PhyHitProbAdd", 1, 10},
	{"内功命中率", 22, "MagicHitProbAdd", 1, 10},
	{"闪避率", 24, "DodgeProbAdd", 1, 4},
	{"外功暴击伤害提高", 15, "PhyVaDamageAdd", 3, 14},
	{"内功暴击伤害提高", 18, "MagicVaDamageAdd", 3, 14},
	{"受到暴击伤害降低", 12, "VaDamageDefAdd", 2, 10},
	{"忽视内功化解", 47, "AIMagicParryAdd", 2, 7},
	{"外功防御忽视", 27, "AIPhyDefAdd", 4, 40},
	{"内功防御忽视", 38, "AIMagicDefAdd", 4, 40},
	{"外功招架忽视", 46, "AIPhyParryAdd", 1, 8},
	{"刚防御忽视", 39, "AIStiDefAdd", 2, 20},
	{"柔防御忽视", 40, "AIJujDefAdd", 2, 20},
	{"阴防御忽视", 41, "AINegDefAdd", 2, 20},
	{"阳防御忽视", 42, "AIMasDefAdd", 2, 20},
	{"外功防御", 25, "PhyDefAdd", 100, 1000},
	{"内功防御", 29, "MinMagicDefAdd", 50, 500},
	{"刚防御", 30, "StiDefAdd", 50, 500},
	{"柔防御", 32, "JujDefAdd", 50, 500},
	{"阴防御", 34, "NegDefAdd", 50, 500},
	{"阳防御", 36, "MasDefAdd", 50, 500},
	{"被暴击几率降低", 11, "VaDefProbAdd", 1, 4},
}

// familyIndex propstore 节号 → families 下标；-1＝不是词条族。
var familyIndex = func() map[int32]int {
	out := make(map[int32]int, len(families))
	for i, f := range families {
		out[f.propID] = i
	}
	return out
}()

// Roll 一次掷出的权威行集（战斗轨由 SyncCombat 从行派生）。
type Roll struct {
	RandomProps  []rolestate.TreasureProp
	RandomSkills []rolestate.TreasureSkill
}

// rollValue 掷一个显示值：优先取有战斗包的值（显示即生效），没有就在数值带内
// 随机一个只有显示的值。
func (t *Tables) rollValue(idx int) int32 {
	f := families[idx]
	if values := t.familyValue[f.propID]; len(values) > 0 {
		return values[rand.Intn(len(values))]
	}
	return f.dispMin + rand.Int31n(f.dispMax-f.dispMin+1)
}

// rollRow 掷一条属性行。
func (t *Tables) rollRow(idx int) rolestate.TreasureProp {
	return rolestate.TreasureProp{ID: families[idx].propID, Value: float64(t.rollValue(idx))}
}

// Roll 掷一套宝物词条：翡翠墨玉璜固定前两条（气血上限 + 招架耐力上限）＋随机补齐
// 到 AffixCount 条；其它宝物全随机。各族互不重复。招式行：翡翠随机一个套路
// 3~4 条，其它 3~5 条跨套路混合。
func (t *Tables) Roll(configID string) Roll {
	var out Roll
	used := make(map[int]bool, AffixCount)
	add := func(idx int) {
		if idx < 0 || used[idx] {
			return
		}
		used[idx] = true
		out.RandomProps = append(out.RandomProps, t.rollRow(idx))
	}
	if t.IsJade(configID) {
		add(familyIndex[0])
		add(familyIndex[4])
	}
	for _, idx := range rand.Perm(len(families)) {
		if len(out.RandomProps) >= AffixCount {
			break
		}
		add(idx)
	}
	out.RandomSkills = t.RollSkills(configID)
	return out
}

// RollSkills 掷招式行（col1 恒 0；数值取全局 5~80）。
func (t *Tables) RollSkills(configID string) []rolestate.TreasureSkill {
	if t.store == nil || len(t.store.Rows) == 0 {
		return nil
	}
	var picks []SkillstoreRow
	if t.IsJade(configID) && len(t.store.GroupNames) > 0 {
		taolu := t.store.GroupNames[rand.Intn(len(t.store.GroupNames))]
		idx := t.store.Groups[taolu]
		n := jadeSkillMin + rand.Intn(jadeSkillMax-jadeSkillMin+1)
		if n > len(idx) {
			n = len(idx)
		}
		order := rand.Perm(len(idx))
		for i := 0; i < n; i++ {
			picks = append(picks, t.store.Rows[idx[order[i]]])
		}
	} else {
		n := SkillMin + rand.Intn(SkillMax-SkillMin+1)
		order := rand.Perm(len(t.store.Rows))
		for i := 0; i < n && i < len(order); i++ {
			picks = append(picks, t.store.Rows[order[i]])
		}
	}
	rows := make([]rolestate.TreasureSkill, 0, len(picks))
	for _, row := range picks {
		// SkillID 必须为 0：非 0 整行被客户端原生 tooltip 跳过。
		rows = append(rows, rolestate.TreasureSkill{ID: row.Index, Value: float64(SkillMinValue + rand.Intn(SkillMaxValue-SkillMinValue+1))})
	}
	return rows
}

// apply 把掷出的行写进实例并重算战斗轨。
func (t *Tables) apply(st *rolestate.TreasureState, traits *rolestate.ItemTraits, r Roll) {
	st.RandomProps = r.RandomProps
	st.RandomSkills = r.RandomSkills
	t.SyncCombat(st, traits)
}

// Apply 给一件还没有权威行的宝物掷一套词条（入包烙印 / 登录自愈 / GM 重掷）。
func (t *Tables) Apply(configID string, traits *rolestate.ItemTraits) {
	if traits.Treasure == nil {
		traits.Treasure = &rolestate.TreasureState{}
	}
	t.apply(traits.Treasure, traits, t.Roll(configID))
}

// Ensure 存量自愈：权威行缺失或非法时重掷一次（此后稳定）。迁移史同参考服
// ensureTreasureDisplayRecords：属性行发成 proppack id / 技能行 col1 非 0 /
// 翡翠缺固定两条或主套路跨套路，都判为脏数据。返回是否重掷。
func (t *Tables) Ensure(st *rolestate.TreasureState, traits *rolestate.ItemTraits, configID string) bool {
	if st == nil {
		return false
	}
	stale := len(st.RandomProps) == 0
	for _, p := range st.RandomProps {
		if _, ok := familyIndex[p.ID]; !ok {
			stale = true
			break
		}
	}
	if !stale {
		for _, s := range st.RandomSkills {
			if s.SkillID != 0 {
				stale = true
				break
			}
		}
	}
	if !stale && t.IsJade(configID) {
		hasHP, hasParry := false, false
		for _, p := range st.RandomProps {
			switch p.ID {
			case 0:
				hasHP = true
			case 4:
				hasParry = true
			}
		}
		if !hasHP || !hasParry || !t.mainSkillsSingleTaolu(st.RandomSkills) {
			stale = true
		}
	}
	if !stale {
		return false
	}
	t.apply(st, traits, t.Roll(configID))
	return true
}

// mainSkillsSingleTaolu 只校验主套路行是否同一套路（副套路行是洗炼的合法结果，
// 不参与；洗过副套路的翡翠不能因此被重掷）。
func (t *Tables) mainSkillsSingleTaolu(rows []rolestate.TreasureSkill) bool {
	if t.store == nil {
		return false
	}
	taolu := ""
	main := 0
	for _, s := range rows {
		if !IsMainTaoluSkillRow(s) {
			continue
		}
		main++
		row, ok := t.store.ByIndex[s.ID]
		if !ok {
			return false
		}
		if taolu == "" {
			taolu = row.Taolu
		} else if taolu != row.Taolu {
			return false
		}
	}
	if main == 0 {
		return len(rows) > 0
	}
	return taolu != ""
}

// RerollStats 属性洗炼：保留 kept（前两条 + 锁定行）的族，其余族随机补齐到
// AffixCount 条。返回新增的属性行。
func (t *Tables) RerollStats(kept []rolestate.TreasureProp) []rolestate.TreasureProp {
	need := AffixCount - len(kept)
	if need <= 0 {
		return nil
	}
	used := make(map[int]bool, AffixCount)
	for _, p := range kept {
		if idx, ok := familyIndex[p.ID]; ok {
			used[idx] = true
		}
	}
	var props []rolestate.TreasureProp
	for _, idx := range rand.Perm(len(families)) {
		if len(props) >= need {
			break
		}
		if used[idx] {
			continue
		}
		used[idx] = true
		props = append(props, t.rollRow(idx))
	}
	return props
}

// PropMaxValue 某属性行的可重制最大值（同族显示带上界）。
func PropMaxValue(propID int32) int32 {
	if idx, ok := familyIndex[propID]; ok {
		return families[idx].dispMax
	}
	return 0
}

// PropRollValue 属性值重制：某属性行重掷显示值（优先有战斗包的值）。
func (t *Tables) PropRollValue(propID int32) float64 {
	idx, ok := familyIndex[propID]
	if !ok {
		return 0
	}
	return float64(t.rollValue(idx))
}

// PropPackOf 某显示值对应的战斗轨包 id（无同值包返回空）。
func (t *Tables) PropPackOf(propID int32, value float64) string {
	return t.familyPack[propID][int32(value)]
}

// SkillLimitRange 某招式（skillstore 节号）在宝物等级下的数值区间：limitelist
// 段内一级一行（第 N 行＝等级 N），越界钳到末行。段缺失 ok=false。
func (t *Tables) SkillLimitRange(storeIdx, level int32) (int32, int32, bool) {
	limitNo, ok := t.limitByStore[storeIdx]
	if !ok || limitNo <= 0 {
		return 0, 0, false
	}
	rows := t.limitList[limitNo]
	if len(rows) == 0 {
		return 0, 0, false
	}
	idx := limitRow(len(rows), level)
	lo, hi := rows[idx][0], rows[idx][1]
	if hi < lo {
		lo, hi = hi, lo
	}
	if hi <= 0 {
		return 0, 0, false
	}
	return lo, hi, true
}

// limitRow 等级 → 段内行号（level>0 取 level-1；越界钳位）。
func limitRow(n int, level int32) int {
	idx := 0
	if level > 0 {
		idx = int(level - 1)
	}
	if idx > n-1 {
		idx = n - 1
	}
	if idx < 0 {
		idx = 0
	}
	return idx
}

// SkillMaxValue 技能行「每击伤害+N」的可重制最大值（区间上界；缺段退 80）。
func (t *Tables) SkillMaxValue(row rolestate.TreasureSkill, level int32) int32 {
	if _, hi, ok := t.SkillLimitRange(row.ID, level); ok {
		return hi
	}
	return SkillMaxValue
}

// SkillRollValue 技能行按招式数值段掷值（缺段退全局 5~80）。
func (t *Tables) SkillRollValue(row rolestate.TreasureSkill, level int32) float64 {
	lo, hi := int32(SkillMinValue), int32(SkillMaxValue)
	if l, h, ok := t.SkillLimitRange(row.ID, level); ok {
		lo, hi = l, h
	}
	if hi <= lo {
		return float64(lo)
	}
	return float64(lo + rand.Int31n(hi-lo+1))
}

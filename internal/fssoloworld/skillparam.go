package fssoloworld

// skillparam.go 技能行参数面与运行时参数修改（消耗 / 冷却 / 射程 / 范围 / 伤害 / 冲锋 / HitCount）。
//
// View40 武学技能行的单属性帧（0x10 [View40, 行]）：
//   - 伤害系（官服就绪簇 A-登陆 #1835..#1843 实证）：<系>DamageMul（基值 1，mode 0 比例值、
//     mode 1 百分数 / 100）、<系>DamageAdd（基值 0，mode 0 直加＋宝物招式行掷值）；
//   - 消耗 / 冷却 / 射程 / 范围（基值取技能行配置 def，mode 0 直加、mode 1 百分数按基值缩放，
//     下限 0；摘除时复位到这一行自己的配置基值而非 0）；
//   - 冲锋距离加成（GRushRange / ARushRange / WRushRange，基值 0，米）。
//   - HitCount / IgnorCoolDown 不在官服属性表里，只在服务端运行时结算生效（不下发 View40 帧）。
//
// 取值与出招时 applySkillParamModifiers / applySkillBonus 同源（两处不一致，客户端提示式就和
// 结算对不上）。来源：装备（模板 @SkillModifyPackRec＋实例词条）、buff（buff_new / buff_varprop
// 两层的 @SkillModifyPackRec，同 buff 按包号去重）、异宝（每击伤害）。
//
// 推送面与面板同款（paneldelta.go）：登录整推 / 切图重入建基线，穿脱装备 / 宝物激活 / buff
// 挂摘后只推变化的 (行, 参数)；回到基值的推基值让客户端复位。

import (
	"math"
	"sort"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

type skillParamKind int

const (
	paramDamageMul skillParamKind = iota // 伤害倍率槽：基值 1，mode 0 直加、mode 1 值/100
	paramDamageAdd                       // 每击伤害：基值 0，只认 mode 0 直加 + 宝物掷值
	paramInt                             // 整型技能行参数（消耗 / 冷却）：基值取行定义，下限 0
	paramFloat                           // 浮点技能行参数（射程 / 范围）：基值取行定义，下限 0
	paramRushAdd                         // 技能冲锋距离加成（GRushRange / ARushRange / WRushRange）：基值 0
)

// skillParamSpec View40 技能行上会动的参数：名字、缺省基值与聚合口径，按 View40 行集的列序
// 排列（消耗 → 范围 → 冷却 → 五倍率 → 五每击 → 冲锋距离）。
type skillParamSpec struct {
	name string
	base float64
	kind skillParamKind
}

var skillParamSpecs = []skillParamSpec{
	// 消耗族
	{name: "AConsumeHP", kind: paramInt},
	{name: "AConsumeMP", kind: paramInt},
	{name: "AConsumeQGP", kind: paramInt},
	{name: "AConsumeSP", kind: paramInt},
	{name: "PConsumeHP", kind: paramInt},
	{name: "PConsumeMP", kind: paramInt},
	{name: "PConsumeQGP", kind: paramInt},
	{name: "ConsumeItemCount", kind: paramInt},
	{name: "ConsumeFaculty", kind: paramInt},
	// 射程 / 范围族
	{name: "TargetShapePara1", kind: paramFloat},
	{name: "TargetShapePara2", kind: paramFloat},
	{name: "HitShapePara1", kind: paramFloat},
	{name: "HitShapePara2", kind: paramFloat},
	// 冷却
	{name: "CoolDownTime", kind: paramInt},
	// 伤害倍率与每击
	{name: "PhyDamageMul", base: 1, kind: paramDamageMul},
	{name: "StiDamageMul", base: 1, kind: paramDamageMul},
	{name: "JujDamageMul", base: 1, kind: paramDamageMul},
	{name: "NegDamageMul", base: 1, kind: paramDamageMul},
	{name: "MasDamageMul", base: 1, kind: paramDamageMul},
	{name: "PhyDamageAdd", kind: paramDamageAdd},
	{name: "StiDamageAdd", kind: paramDamageAdd},
	{name: "JujDamageAdd", kind: paramDamageAdd},
	{name: "NegDamageAdd", kind: paramDamageAdd},
	{name: "MasDamageAdd", kind: paramDamageAdd},
	// 冲锋距离加成
	{name: "GRushRange", kind: paramRushAdd},
	{name: "ARushRange", kind: paramRushAdd},
	{name: "WRushRange", kind: paramRushAdd},
}

// skillParamSpecOf 参数名在 skillParamSpecs 里的条目（不是 View40 技能行参数返回 nil）。
func skillParamSpecOf(name string) *skillParamSpec {
	if i := skillParamOrder(name); i < len(skillParamSpecs) {
		return &skillParamSpecs[i]
	}
	return nil
}

// skillParamOrder 参数名在 skillParamSpecs 里的下标（不是 View40 技能行参数返回表长）。
func skillParamOrder(name string) int {
	for i := range skillParamSpecs {
		if skillParamSpecs[i].name == name {
			return i
		}
	}
	return len(skillParamSpecs)
}

// skillParamMod 同一参数的直加与百分比累积（mode 0 / mode 1）。
type skillParamMod struct {
	add float64
	pct float64
}

func applyFloatMod(base, add, pct float64) float64 {
	return math.Max(0, base*(1+pct/100)+add)
}

func applyIntMod(base int, add, pct float64) int {
	v := math.Round(float64(base)*(1+pct/100) + add)
	if v < 0 {
		return 0
	}
	return int(v)
}

func applyRatioInt(base int, mul float64) int {
	v := math.Round(float64(base) * math.Max(0, 1+mul))
	if v < 0 {
		return 0
	}
	return int(v)
}

// skillRowDefOf 取玩家某一行技能的基础配置定义（三层联查，目录缺席返回零值）。
func (s *Server) skillRowDefOf(skill rolestate.StarterSkill) skilldata.Definition {
	catalog := s.skillCatalog()
	if catalog == nil || skill.ConfigID == "" {
		return skilldata.Definition{}
	}
	level := skill.Level
	if level <= 0 {
		level = 1
	}
	def, err := catalog.RowDefinition(skill.ConfigID, level)
	if err != nil {
		return skilldata.Definition{}
	}
	return def
}

// skillParamBase 技能行某个参数的基础值（未叠任何 skillpack / 宝物前的配置列值）。
func skillParamBase(def skilldata.Definition, spec skillParamSpec) float64 {
	switch spec.name {
	case "AConsumeHP":
		return float64(def.Consume.HP)
	case "AConsumeMP":
		return float64(def.Consume.MP)
	case "AConsumeQGP":
		return float64(def.Consume.QingGong)
	case "AConsumeSP":
		return float64(def.Consume.SP)
	case "PConsumeHP":
		return def.Consume.PercentHP
	case "PConsumeMP":
		return def.Consume.PercentMP
	case "PConsumeQGP":
		return float64(def.Consume.PercentQGP)
	case "ConsumeItemCount":
		return float64(def.Consume.ItemCount)
	case "ConsumeFaculty":
		return float64(def.Consume.Faculty)
	case "TargetShapePara1":
		return def.TargetShape.Para1
	case "TargetShapePara2":
		return def.TargetShape.Para2
	case "HitShapePara1":
		return def.HitShape.Para1
	case "HitShapePara2":
		return def.HitShape.Para2
	case "CoolDownTime":
		return float64(def.CoolDownMS)
	default:
		return spec.base
	}
}

// skillParamResetValue 复位某一行某参数时应下发的基础值。
func (s *Server) skillParamResetValue(st *rolestate.RoleState, row int, spec skillParamSpec) float64 {
	if row >= 1 && row <= len(st.Skills) && (spec.kind == paramInt || spec.kind == paramFloat) {
		return skillParamBase(s.skillRowDefOf(st.Skills[row-1]), spec)
	}
	return spec.base
}

// applySkillParamModifiers 把已穿装备与身上 buff 的 skillpack 修改行（消耗 / 冷却 / 射程 /
// 范围 / 冲锋距离 / HitCount / IgnorCoolDown）以及面板内部倍率（*ConsumeMul / CoolDownTimeMul）
// 叠加到技能定义的副本上——不污染目录缓存，与 View40 参数下发同源。
func (s *Server) applySkillParamModifiers(st *rolestate.RoleState, def skilldata.Definition, panel map[string]float64) skilldata.Definition {
	if st != nil {
		bonuses := s.activeSkillBonus(st, def.ID)
		if len(bonuses) > 0 {
			mods := make(map[string]skillParamMod, len(bonuses))
			for _, b := range bonuses {
				if b.Raw != "" {
					continue
				}
				m := mods[b.Param]
				switch b.Mode {
				case modifypack.ModeAdd:
					m.add += b.Value
				case modifypack.ModePercent:
					m.pct += b.Value
				}
				mods[b.Param] = m
			}
			if m, ok := mods["AConsumeHP"]; ok {
				def.Consume.HP = applyIntMod(def.Consume.HP, m.add, m.pct)
			}
			if m, ok := mods["AConsumeMP"]; ok {
				def.Consume.MP = applyIntMod(def.Consume.MP, m.add, m.pct)
			}
			if m, ok := mods["AConsumeQGP"]; ok {
				def.Consume.QingGong = applyIntMod(def.Consume.QingGong, m.add, m.pct)
			}
			if m, ok := mods["AConsumeSP"]; ok {
				def.Consume.SP = applyIntMod(def.Consume.SP, m.add, m.pct)
			}
			if m, ok := mods["PConsumeHP"]; ok {
				def.Consume.PercentHP = float64(applyIntMod(int(math.Round(def.Consume.PercentHP)), m.add, m.pct))
			}
			if m, ok := mods["PConsumeMP"]; ok {
				def.Consume.PercentMP = float64(applyIntMod(int(math.Round(def.Consume.PercentMP)), m.add, m.pct))
			}
			if m, ok := mods["PConsumeQGP"]; ok {
				def.Consume.PercentQGP = applyIntMod(def.Consume.PercentQGP, m.add, m.pct)
			}
			if m, ok := mods["ConsumeItemCount"]; ok {
				def.Consume.ItemCount = applyIntMod(def.Consume.ItemCount, m.add, m.pct)
			}
			if m, ok := mods["ConsumeFaculty"]; ok {
				def.Consume.Faculty = applyIntMod(def.Consume.Faculty, m.add, m.pct)
			}
			if m, ok := mods["TargetShapePara1"]; ok {
				def.TargetShape.Para1 = applyFloatMod(def.TargetShape.Para1, m.add, m.pct)
			}
			if m, ok := mods["TargetShapePara2"]; ok {
				def.TargetShape.Para2 = applyFloatMod(def.TargetShape.Para2, m.add, m.pct)
				def.CastRange = def.TargetShape.Para2
			}
			if m, ok := mods["HitShapePara1"]; ok {
				def.HitShape.Para1 = applyFloatMod(def.HitShape.Para1, m.add, m.pct)
			}
			if m, ok := mods["HitShapePara2"]; ok {
				def.HitShape.Para2 = applyFloatMod(def.HitShape.Para2, m.add, m.pct)
			}
			if m, ok := mods["CoolDownTime"]; ok {
				def.CoolDownMS = applyIntMod(def.CoolDownMS, m.add, m.pct)
			}
			if m, ok := mods["IgnorCoolDown"]; ok && m.add > 0 {
				def.IgnorCoolDown = true
			}
			if m, ok := mods["GRushRange"]; ok {
				def.RushGroundAdd += m.add
				if m.pct != 0 && def.RushRange > 0 {
					def.RushGroundAdd += def.RushRange * m.pct / 100
				}
			}
			if m, ok := mods["ARushRange"]; ok {
				def.RushAirAdd += m.add
				if m.pct != 0 && def.RushRange > 0 {
					def.RushAirAdd += def.RushRange * m.pct / 100
				}
			}
			if m, ok := mods["WRushRange"]; ok {
				def.RushWaterAdd += m.add
				if m.pct != 0 && def.RushRange > 0 {
					def.RushWaterAdd += def.RushRange * m.pct / 100
				}
			}
			if m, ok := mods["HitCount"]; ok {
				base := def.HitCount
				def.HitCount = applyIntMod(base, m.add, m.pct)
				if base > 0 && def.HitCount < 1 {
					def.HitCount = 1
				}
			}
		}
	}
	if len(panel) > 0 {
		if mul := panel["HPConsumeMul"]; mul != 0 && def.Consume.HP > 0 {
			def.Consume.HP = applyRatioInt(def.Consume.HP, mul)
		}
		if mul := panel["MPConsumeMul"]; mul != 0 && def.Consume.MP > 0 {
			def.Consume.MP = applyRatioInt(def.Consume.MP, mul)
		}
		if mul := panel["SPConsumeMul"]; mul != 0 && def.Consume.SP > 0 {
			def.Consume.SP = applyRatioInt(def.Consume.SP, mul)
		}
		if mul := panel["QingGongConsumeMul"]; mul != 0 && def.Consume.QingGong > 0 {
			def.Consume.QingGong = applyRatioInt(def.Consume.QingGong, mul)
		}
		if mul := panel["CoolDownTimeMul"]; mul != 0 && def.CoolDownMS > 0 {
			def.CoolDownMS = applyRatioInt(def.CoolDownMS, mul)
		}
	}
	return def
}

// skillParamValues 玩家技能行上有加成的参数当前值，按行号升序、同行按 skillParamSpecs。
// 与基值相同的（没有加成、或正负抵消）不列。
func (s *Server) skillParamValues(st *rolestate.RoleState) []entergen.SkillParam {
	if len(st.Skills) == 0 {
		return nil
	}
	s.equipCatalogOf()
	adds := s.treasureSkillAdds(st)
	var out []entergen.SkillParam
	for index, skill := range st.Skills {
		if skill.ConfigID == "" {
			continue
		}
		mods := map[string]skillParamMod{}
		needDef := false
		for _, bonus := range s.activeSkillBonus(st, skill.ConfigID) {
			spec := skillParamSpecOf(bonus.Param)
			if bonus.Raw != "" || spec == nil {
				continue
			}
			if spec.kind == paramInt || spec.kind == paramFloat || (spec.kind == paramRushAdd && bonus.Mode == modifypack.ModePercent) {
				needDef = true
			}
			m := mods[spec.name]
			switch bonus.Mode {
			case modifypack.ModeAdd:
				m.add += bonus.Value
			case modifypack.ModePercent:
				m.pct += bonus.Value
			}
			mods[spec.name] = m
		}
		for _, add := range adds {
			if spec := skillParamSpecOf(add.Param); add.Skill == skill.ConfigID && spec != nil {
				m := mods[spec.name]
				m.add += add.Value
				mods[spec.name] = m
			}
		}
		if len(mods) == 0 {
			continue
		}
		var baseDef skilldata.Definition
		if needDef {
			baseDef = s.skillRowDefOf(skill)
		}
		for _, spec := range skillParamSpecs {
			m, ok := mods[spec.name]
			if !ok {
				continue
			}
			base := skillParamBase(baseDef, spec)
			var val float64
			switch spec.kind {
			case paramDamageMul:
				val = base + m.add + m.pct/100
			case paramDamageAdd:
				val = base + m.add // 每击只认直加行 + 宝物掷值（applySkillBonus 同款）
			case paramInt:
				val = float64(applyIntMod(int(math.Round(base)), m.add, m.pct))
			case paramFloat:
				val = applyFloatMod(base, m.add, m.pct)
			case paramRushAdd:
				val = base + m.add
				if m.pct != 0 && baseDef.RushRange > 0 {
					val += baseDef.RushRange * m.pct / 100
				}
			}
			if math.Abs(val-base) > 1e-6 {
				out = append(out, entergen.SkillParam{Row: index + 1, Param: spec.name, Value: val})
			}
		}
	}
	return out
}

// skillParamFrame 一条技能行参数的 0x10 [View40, 行] 单属性帧；编码失败记日志返回 nil。
func (s *Server) skillParamFrame(p entergen.SkillParam) []byte {
	frames, err := entergen.SkillParamFrames([]entergen.SkillParam{p})
	if err != nil {
		s.trace("skill param: %s=%g 帧编码失败: %v", p.Param, p.Value, err)
		return nil
	}
	return frames[0]
}

// skillParamSet 客户端认定的技能行参数（只记有加成的 (行, 参数, 值)）。
type skillParamSet map[entergen.SkillParam]bool

func skillParamSetOf(values []entergen.SkillParam) skillParamSet {
	set := make(skillParamSet, len(values))
	for _, v := range values {
		set[v] = true
	}
	return set
}

// markSkillParamsSynced 整推之后调用：客户端认定的技能行参数与 CanUse＝当前值
// （markPanelSynced 同位；CanUse 的基线与差分在 skillrows.go，View41 普攻容器
// 的 CanUse 基线同位建——normalattack.go）。
func (s *Server) markSkillParamsSynced(pl *Player) {
	pl.skillParamsSynced = skillParamSetOf(s.skillParamValues(&pl.roleState))
	pl.skillCanUseSynced = s.skillCanUseRows(&pl.roleState)
	pl.normalCanUseSynced = s.normalAttackCanUseRows(&pl.roleState)
}

// skillParamDeltaFrames 相对客户端认定的技能行参数，变化的 (行, 参数) 各一帧，并把
// 基线更新成当前值：先按行号推有加成的当前值（含值变了的），再按行号推回到基值的
// （倍率 1 / 每击 0 / 消耗·冷却·范围按该行配置基值复位）。没有变化返回 nil。
func (s *Server) skillParamDeltaFrames(pl *Player) [][]byte {
	cur := s.skillParamValues(&pl.roleState)
	curSet := skillParamSetOf(cur)
	type slot struct {
		row   int
		param string
	}
	present := make(map[slot]bool, len(cur))
	for _, p := range cur {
		present[slot{p.Row, p.Param}] = true
	}
	var frames [][]byte
	for _, p := range cur {
		if pl.skillParamsSynced[p] {
			continue
		}
		if frame := s.skillParamFrame(p); frame != nil {
			frames = append(frames, frame)
		}
	}
	var resets []entergen.SkillParam
	for p := range pl.skillParamsSynced {
		if present[slot{p.Row, p.Param}] {
			continue // 仍有加成：值变了的已在上面推过当前值
		}
		if spec := skillParamSpecOf(p.Param); spec != nil {
			resets = append(resets, entergen.SkillParam{
				Row:   p.Row,
				Param: p.Param,
				Value: s.skillParamResetValue(&pl.roleState, p.Row, *spec),
			})
		}
	}
	sort.Slice(resets, func(i, j int) bool {
		if resets[i].Row != resets[j].Row {
			return resets[i].Row < resets[j].Row
		}
		return skillParamOrder(resets[i].Param) < skillParamOrder(resets[j].Param)
	})
	for _, p := range resets {
		if frame := s.skillParamFrame(p); frame != nil {
			frames = append(frames, frame)
		}
	}
	pl.skillParamsSynced = curSet
	return frames
}

// learnedSkillParamFrames 新追加的技能行（index＝在 roleState.Skills 里的 0 基下标，行已
// 追加）上有加成的参数帧——跟在行帧与 MaxLevel / CanUse 之后、m141 之前（学会簇：
// View40 追加行 → MaxLevel → CanUse → m141 → m1；官服样本都是新号、没有宝物，零帧）。
// 这一行有加成才多出这几帧；同时记进客户端认定集。
func (s *Server) learnedSkillParamFrames(pl *Player, index int) [][]byte {
	if index < 0 || index >= len(pl.roleState.Skills) {
		return nil
	}
	var frames [][]byte
	for _, p := range s.skillParamValues(&pl.roleState) {
		if p.Row != index+1 {
			continue
		}
		if pl.skillParamsSynced == nil {
			pl.skillParamsSynced = skillParamSet{}
		}
		pl.skillParamsSynced[p] = true
		if frame := s.skillParamFrame(p); frame != nil {
			frames = append(frames, frame)
		}
	}
	return frames
}

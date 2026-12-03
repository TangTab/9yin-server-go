package fssoloworld

// skillparam.go 技能行参数面：View40 武学技能行的 <系>DamageMul / <系>DamageAdd 单属性帧。
//
// 官服就绪簇（A-登陆 19.203 #1835..#1843，A-切换武器与招架 16.627 #1816..#1824 同形）在
// 视图行集之后、玩家对象属性帧之前，按行号升序给有加成的技能行参数各发一帧 0x10
// [View40, 行]：27 / 366 行 PhyDamageMul=1.1，221 / 225 / 226 / 227 行 StiDamageAdd
// 130 / 77 / 59 / 114，159 / 162 / 163 行 JujDamageAdd 35 / 16 / 4。七行每击与异宝
// skillstore 的节一一对应（[519..522] CS_jh_xfz01 / 02 / 05 / 06,StiDamageAdd；[291 /
// 293 / 295] CS_jh_hyjf01 / 03 / 07,JujDamageAdd），同套路没掷到的 xfz 03 / 04 / 07、
// hyjf 02 / 05 / 08 没有帧——值＝宝物「招式附加伤害」掷值按技能汇总，没加成不发。技能
// 自己的逐级行 / 静态行、skillpack.ini 里都没有这些技能的 <系>DamageAdd 行。
//
// 取值与出招时 applySkillBonus 同源（两处不一致，客户端提示式就和结算对不上）：
//   - <系>DamageMul：1 ＋ Σ招式威力行（已穿装备＋身上 buff 的 skillpack；mode 0 比例值、
//     mode 1 百分数 / 100）；
//   - <系>DamageAdd：Σ每击直加行（装备＋buff 来源）＋ Σ已穿宝物招式行掷值（主套路行与
//     激活副套路槽行，treasure.CombatSkillAdds）。
//
// 来源：装备（模板 @SkillModifyPackRec＋实例词条）、buff（buff_new / buff_varprop 两层的
// @SkillModifyPackRec，按包号去重）、异宝。道具来源（tool_item 的 @SkillModifyPackRec）全是
// 镶嵌宝石（gem_*，ItemType 73「Enchase」）——随镶嵌进装备才生效，镶嵌玩法未建，不计。
//
// 推送面与面板同款（paneldelta.go）：登录整推 / 切图重入建基线，穿脱装备 / 宝物激活 / buff
// 挂摘后只推变化的 (行, 参数)。运行期的变更帧没有官服样本——两份抓包只有登录簇（A-切换
// 武器与招架 换的两把武器都没有招式加成，换装后零帧）；回到基值的推基值（倍率 1 /
// 每击 0）客户端才会复位。

import (
	"sort"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// skillParamSpec 技能行上会动的参数：名字与基值（倍率槽基值 1、每击基值 0），按 View40
// 行集的列序（skillViewRow：五个倍率在前）。官服样本都是单参数行，同一行多参数的
// 次序没有样本，按此表。
type skillParamSpec struct {
	name string
	base float64
}

var skillParamSpecs = []skillParamSpec{
	{"PhyDamageMul", 1}, {"StiDamageMul", 1}, {"JujDamageMul", 1}, {"NegDamageMul", 1}, {"MasDamageMul", 1},
	{"PhyDamageAdd", 0}, {"StiDamageAdd", 0}, {"JujDamageAdd", 0}, {"NegDamageAdd", 0}, {"MasDamageAdd", 0},
}

// skillParamSpecOf 参数名在 skillParamSpecs 里的条目（不是技能行参数返回 nil）。
func skillParamSpecOf(name string) *skillParamSpec {
	if i := skillParamOrder(name); i < len(skillParamSpecs) {
		return &skillParamSpecs[i]
	}
	return nil
}

// skillParamOrder 参数名在 skillParamSpecs 里的下标（不是技能行参数返回表长）。
func skillParamOrder(name string) int {
	for i := range skillParamSpecs {
		if skillParamSpecs[i].name == name {
			return i
		}
	}
	return len(skillParamSpecs)
}

// skillParamValues 玩家技能行上有加成的参数当前值，按行号升序、同行按 skillParamSpecs。
// 倍率＝1＋Σ、每击＝Σ；与基值相同的（没有加成、或正负抵消）不列。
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
		deltas := map[string]float64{}
		for _, bonus := range s.activeSkillBonus(st, skill.ConfigID) {
			spec := skillParamSpecOf(bonus.Param)
			if bonus.Raw != "" || spec == nil {
				continue
			}
			switch bonus.Mode {
			case modifypack.ModeAdd:
				deltas[spec.name] += bonus.Value
			case modifypack.ModePercent:
				if spec.base != 0 { // 每击只认直加行（applySkillBonus 同款）
					deltas[spec.name] += bonus.Value / 100
				}
			}
		}
		for _, add := range adds {
			if spec := skillParamSpecOf(add.Param); add.Skill == skill.ConfigID && spec != nil {
				deltas[spec.name] += add.Value
			}
		}
		for _, spec := range skillParamSpecs {
			if delta, ok := deltas[spec.name]; ok && delta != 0 {
				out = append(out, entergen.SkillParam{Row: index + 1, Param: spec.name, Value: spec.base + delta})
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
// （倍率 1 / 每击 0——这一行这一参数此刻没有任何加成）。没有变化返回 nil。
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
			resets = append(resets, entergen.SkillParam{Row: p.Row, Param: p.Param, Value: spec.base})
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

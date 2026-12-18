package fssoloworld

// combatgroups.go 结算管线的分组部件（设计书 §3.6.3，M5 第二批）：招式加成、宝物每击、
// 匹配乘区、兵录平加。每一击按伤害系在 rollHit 里现算，进 HitContext 的分组位，由
// Lua settle 按攻略 §十八「伤害组成」的次序合成：
//
//	(原值 × (1＋Σ招式威力) ＋ 每击伤害) × 伤害倍率 × (1＋匹配乘区)
//	  → × (1−防御减免) → 取整 → 暴击 → ＋ 兵录/段数 → 招架 → 保底
//
// 招式加成的两种形态都是 skillpack 里以招式为目标的行（skillstore 的 SubSkill 也写明
// 「招式, 伤害分支」）：<系>DamageMul＝招式威力（「威力提升 X 成」是比例值 mode 0、
// 「伤害提高 N%」是 mode 1 百分数，进同一个加法组——攻略实例里批注 / 护腕 / 赤目是加法）；
// <系>DamageAdd＝每击伤害（宝物「每击伤害＋N」，平加、不吃威力加成），只从招式行取——
// 面板同名的位不取（官服抓包里 <系>DamageAdd 只作为技能行自己的参数出现在 View40，玩家
// 对象上没有样本）。匹配乘区按招式自己的 ConfigID 查 wuxuebaseinfo（nFacultyType=2 的节
// 就是招式，不是 skill_static 的 TaoLu 标签）。兵录「增加伤害」是整招总量，按段数分摊、
// 防御后平加、不吃暴伤；娃娃位（<系>FinalDamageAdd 减守方 <系>FinalDamageReduce）同为
// 整招总量，同位分摊。

import (
	"github.com/lizhanyin/9yin-server-go/internal/bingludata"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/neigongdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
	"github.com/lizhanyin/9yin-server-go/internal/script"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
	"github.com/lizhanyin/9yin-server-go/internal/treasure"
)

// 匹配乘区（攻略 §五）：任一方太极 +16%，同阵 +20%，异阵 0。
var (
	matchSameCamp  = rule.Float("FightAttribute", "MatchSameCamp", "Value", 0.20, "五行匹配乘区：同阵 +20%（异阵 0）")
	matchWithTaiji = rule.Float("FightAttribute", "MatchWithTaiji", "Value", 0.16, "五行匹配乘区：任一方带太极 +16%")
)

// 套路 / 招式 nWuXing 的 1~4（设计书 K14；2026-12-02 拿 skilldata 的伤害系交叉 3,199 个
// 招式核实）：1 刚、2 柔、3 阴、4 阳——内功套路里码 N 就是技能伤害系 N，外功套路拿本阵
// 的码（不是内外功的划分：码 1 里有刚伤的锦衣 yzq，码 4 里有外功的锦衣 tdshs）；
// 5 / 6 / 7 与内功同码（太极 / 阴柔 / 阳刚）。
const (
	wuXingGang = int32(1)
	wuXingRou  = int32(2)
	wuXingYin  = int32(3)
	wuXingYang = int32(4)
)

// campOfWuXing 把 wuxuebaseinfo 的 nWuXing 归阵：刚、阳 → 阳刚；柔、阴 → 阴柔；太极
// 自成一阵；未知 0。
func campOfWuXing(wuXing int32) int32 {
	switch wuXing {
	case wuXingGang, wuXingYang, neigongdata.WuXingYangGang:
		return neigongdata.WuXingYangGang
	case wuXingRou, wuXingYin, neigongdata.WuXingYinRou:
		return neigongdata.WuXingYinRou
	case neigongdata.WuXingTaiji:
		return neigongdata.WuXingTaiji
	}
	return 0
}

// matchBonus 运行内功 × 招式的匹配乘区（小数）：任一方太极 16%；同阵（阳刚 × 阳刚、
// 阴柔 × 阴柔）20%；异阵或任一方未知 0。
func matchBonus(neiGong, taolu int32) float64 {
	ng, tl := campOfWuXing(neiGong), campOfWuXing(taolu)
	if ng == 0 || tl == 0 {
		return 0
	}
	if ng == neigongdata.WuXingTaiji || tl == neigongdata.WuXingTaiji {
		return matchWithTaiji
	}
	if ng == tl {
		return matchSameCamp
	}
	return 0
}

// applySkillBonus 给一次求值填分组位：
//   - AdditiveBonus：这一招的 <系>DamageMul 行（已穿装备＋身上 buff 的 skillpack，activeSkillBonus），
//     直加行取比例值、百分比行取值/100，同一加法组累加（裁决 Q-E8：不同招式分开、同一招式累加）；
//   - FlatDamage：这一招的 <系>DamageAdd 直加行（每击伤害；装备＋buff 来源）＋已穿宝物招式行的
//     掷值（treasure.CombatSkillAdds，主套路行与激活副套路槽行）。面板同名的 <系>DamageAdd
//     不取：官服抓包里它是技能行自己的参数（View40 行单属性帧，大号 7 个技能行刚
//     130 / 77 / 59 / 114、柔 35 / 16 / 4），玩家对象上没有样本——2026-12-02 审查时把
//     「面板位并进每击」撤回；内功档 2893–2895 进了面板但没有消费面，等有样本再定；
//   - DamageMul：面板 <系>DamageMul 两位之和（倍率槽基值 1.0；面板没有按 1）——招式行不
//     叠进来，威力加成只乘原值、不乘每击伤害；
//   - MatchBonus：运行内功（CurNeiGong，与登录帧 CurNeiGongWuXing 同源）× 招式 ConfigID 的五行。
func (s *Server) applySkillBonus(ctx *script.HitContext, pl *Player, def skilldata.Definition, damageType int) {
	if damageType < 0 || damageType >= len(damageSchools) {
		damageType = 0
	}
	school := damageSchools[damageType]
	ctx.DamageMul = panelTotal(ctx.Attacker, school.mul)
	if ctx.DamageMul == 0 {
		ctx.DamageMul = 1
	}
	var additive, flat float64
	for _, bonus := range s.activeSkillBonus(&pl.roleState, def.ID) {
		if bonus.Raw != "" {
			continue
		}
		switch bonus.Param {
		case school.mul:
			switch bonus.Mode {
			case modifypack.ModeAdd:
				additive += bonus.Value
			case modifypack.ModePercent:
				additive += bonus.Value / 100
			}
		case school.flat:
			if bonus.Mode == modifypack.ModeAdd {
				flat += bonus.Value
			}
		}
	}
	// 宝物招式行：每击伤害＋N 加到招式的 <系>DamageAdd（skillstore 的伤害分支）。
	for _, add := range s.treasureSkillAdds(&pl.roleState) {
		if add.Skill == def.ID && add.Param == school.flat {
			flat += add.Value
		}
	}
	ctx.AdditiveBonus, ctx.FlatDamage = additive, flat
	if catalog := s.neiGongCatalogOf(); catalog != nil {
		ctx.MatchBonus = matchBonus(catalog.WuXingOf(pl.roleState.CurNeiGong), catalog.WuXingOf(def.ID))
	}
}

// treasureSkillAdds 已穿戴宝物（槽 25–29）给招式的每击伤害加成——出招时现查权威行，
// 不经 ItemTraits.Skills（掷值是实例态，没有对应的包）。没有宝物规则表返回 nil。
func (s *Server) treasureSkillAdds(st *rolestate.RoleState) []treasure.SkillAdd {
	var worn int
	for i := range st.Equips {
		if st.Equips[i].ItemTraits.Treasure != nil {
			worn++
		}
	}
	if worn == 0 {
		return nil
	}
	tables := s.treasureTables()
	if tables == nil {
		return nil
	}
	var out []treasure.SkillAdd
	for i := range st.Equips {
		if ts := st.Equips[i].ItemTraits.Treasure; ts != nil {
			out = append(out, tables.CombatSkillAdds(ts)...)
		}
	}
	return out
}

// bingluDamage 手持武器那一行的兵录「增加伤害」（binglubaseinfo Level 行第 3 列）。
func (s *Server) bingluDamage(pl *Player) int {
	row := bingludata.RowForItemType(s.bingluWeaponItemType(pl))
	if !bingludata.HasRecord(row) {
		return 0
	}
	return s.bingluCatalogOf().DamAdd(row, pl.roleState.BingLuRowAt(row).Level)
}

// bingluPerHit 每击的兵录平加：整招总量按分母击数分摊（攻略实例与客户端伤害提示式
// 都是「＋兵录」后再 ÷ 段数）。
func (s *Server) bingluPerHit(pl *Player, hurt int) float64 {
	total := float64(s.bingluDamage(pl))
	if hurt > 1 {
		total /= float64(hurt)
	}
	return total
}

// dollPerHit 娃娃位的每击值：攻方 <系>FinalDamageAdd 与守方 <系>FinalDamageReduce 各按分母
// 击数分摊——整招总量，客户端伤害提示式把它与兵录放在同一括号再 ÷ 段数；单位是点
// （包 99445「九阳翡翠娃娃普通2属性加成」Add 1680 / Reduce 1680，99449 高级 2100）。两者
// 交给 Lua settle 的 doll_add / doll_reduce：取差、不为负，防御后平加、不吃暴伤。
// 用户 2026-12-02 裁决接进（Q-E10）。伤害系由 hitDamageSchool 给。
func dollPerHit(attacker, target map[string]float64, hurt, damageType int) (add, reduce float64) {
	if damageType < 0 || damageType >= len(damageSchools) {
		damageType = 0
	}
	prefix := damageSchools[damageType].final
	add, reduce = attacker[prefix+"FinalDamageAdd"], target[prefix+"FinalDamageReduce"]
	if hurt > 1 {
		add, reduce = add/float64(hurt), reduce/float64(hurt)
	}
	return add, reduce
}

// hitDamageSchool 这一击的伤害系（整招总量那几位按它取名）：伤害计算行自带的伤害系——
// 一条或多条一致时取它，与每击伤害、倍率、防御的取系同源；没有行（技能脚本 get_damage
// 路径、产物缺席）或多条行系别不一致时取技能自己的 DamageType。真实树 2,394 个带计算行
// 的技能里 10 个的技能系与行系不一致（如 CS_slqj_djgq03 技能标刚、行是外功）、1 个多条行
// 混杂（wx_jh_hjdf01 阴＋阳）。
func hitDamageSchool(def skilldata.Definition, entries []skilldata.DamageEntry) int {
	if len(entries) > 0 {
		same := true
		for _, entry := range entries[1:] {
			same = same && entry.DamageType == entries[0].DamageType
		}
		if same {
			return entries[0].DamageType
		}
	}
	return def.DamageType
}

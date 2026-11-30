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
// <系>DamageAdd＝每击伤害（宝物「每击伤害＋N」，平加、不吃威力加成）。匹配乘区按招式
// 自己的 ConfigID 查 wuxuebaseinfo（nFacultyType=2 的节就是招式，不是 skill_static 的
// TaoLu 标签）。兵录「增加伤害」是整招总量，按段数分摊、防御后平加、不吃暴伤。

import (
	"github.com/lizhanyin/9yin-server-go/internal/bingludata"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/neigongdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/script"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
	"github.com/lizhanyin/9yin-server-go/internal/treasure"
)

// 匹配乘区（攻略 §五）：任一方太极 +16%，同阵 +20%，异阵 0。
const (
	matchSameCamp  = 0.20
	matchWithTaiji = 0.16
)

// 套路 / 招式 nWuXing 的 1~4（门派数据反推，设计书 K14）：1 外功阳刚、2 外功阴柔、
// 3 内功阴柔、4 内功阳刚；5 / 6 / 7 与内功同码（太极 / 阴柔 / 阳刚）。
const (
	wuXingExtYang   = int32(1)
	wuXingExtYin    = int32(2)
	wuXingMagicYin  = int32(3)
	wuXingMagicYang = int32(4)
)

// campOfWuXing 把 wuxuebaseinfo 的 nWuXing 归阵：阳刚 / 阴柔 / 太极三阵；未知 0。
func campOfWuXing(wuXing int32) int32 {
	switch wuXing {
	case wuXingExtYang, wuXingMagicYang, neigongdata.WuXingYangGang:
		return neigongdata.WuXingYangGang
	case wuXingExtYin, wuXingMagicYin, neigongdata.WuXingYinRou:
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
//   - AdditiveBonus：这一招的 <系>DamageMul 行（已穿装备的 skillpack），直加行取比例值、
//     百分比行取值/100，同一加法组累加（裁决 Q-E8：不同招式分开、同一招式累加）；
//   - FlatDamage：这一招的 <系>DamageAdd 直加行（每击伤害）＋已穿宝物招式行的掷值
//     （treasure.CombatSkillAdds，主套路行与激活副套路槽行）；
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
	for _, bonus := range s.equippedSkillBonus(&pl.roleState, def.ID) {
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

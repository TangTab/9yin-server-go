package fssoloworld

// skillhide.go 伴生隐藏招式（<招式>_hide）。
//
// 官服样本（资料\初始账号登陆-任务-入门3-跳过战斗引导.pcapng，2001 线，学
// book_CS_xt_yjjxNN）：学会一招时，技能目录里有 <招式>_hide 行的，随之一起学会——
// 独立的 View40 行（紧跟主招行）、MaxLevel 同主招（书的生效上限 5），各自一套
// 「m141 → m1[2,"9491"] → note_wuxue_rec 行 → m98[860]」（#8819..#8834：主招 idx=18、
// 隐藏招 idx=19）。目录里没有这一行的招不发（yjjx 05 / 08、jtq 族逐条对上）。
//
// 主招抬修炼上限（页 / 篇）时已学的隐藏招抬到同一上限：没有官服样本，按「同一招的
// 变体、上限同主招」推定。

import (
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

// hideSuffix 隐藏变体的 ConfigID 尾缀。
const hideSuffix = "_hide"

// hidePartnerOf 招式的隐藏变体定义：技能目录里有 <ConfigID>_hide 且是招式才算。
func hidePartnerOf(catalog *skilldata.Catalog, id string) (skilldata.Definition, bool) {
	if catalog == nil {
		return skilldata.Definition{}, false
	}
	hide, err := catalog.Definition(id+hideSuffix, 1)
	if err != nil || hide.Script != skilldata.ScriptNormal && hide.Script != skilldata.ScriptLock {
		return skilldata.Definition{}, false
	}
	return hide, true
}

// hidePartnerRow 隐藏变体的学会行（上限同主招）。
func hidePartnerRow(hide skilldata.Definition, cap int) rolestate.StarterSkill {
	return rolestate.StarterSkill{
		ConfigID:   hide.ID,
		StaticData: hide.StaticData,
		ItemType:   hide.ItemType,
		Level:      1,
		MaxLevel:   cap,
		PauseTime:  float64(hide.PauseTimeMS),
	}
}

// planHideLearn 新学招式的伴生隐藏招式：目录有、玩家没学、本簇也没记 → 追加在主招
// 之后一起学会；已学的（老档只学了变体）只抬上限。
func (s *Server) planHideLearn(pl *Player, catalog *skilldata.Catalog, plan *itemUsePlan, id string, cap int) {
	hide, ok := hidePartnerOf(catalog, id)
	if !ok {
		return
	}
	if index := skillIndexOf(&pl.roleState, hide.ID); index >= 0 {
		planHideRaiseAt(plan, &pl.roleState, index, hide.ID, cap)
		return
	}
	for _, learn := range plan.learn {
		if learn.ConfigID == hide.ID {
			return
		}
	}
	plan.learn = append(plan.learn, hidePartnerRow(hide, cap))
}

// planHideRaise 主招抬修炼上限时，已学的隐藏变体抬到同一上限（只抬不降）。
func planHideRaise(st *rolestate.RoleState, catalog *skilldata.Catalog, plan *itemUsePlan, id string, cap int) {
	hide, ok := hidePartnerOf(catalog, id)
	if !ok {
		return
	}
	if index := skillIndexOf(st, hide.ID); index >= 0 {
		planHideRaiseAt(plan, st, index, hide.ID, cap)
	}
}

func planHideRaiseAt(plan *itemUsePlan, st *rolestate.RoleState, index int, configID string, cap int) {
	if cap > st.Skills[index].MaxLevel {
		plan.skillTicks = append(plan.skillTicks, skillRaise{index: index, configID: configID, cap: cap})
	}
}

// skillIndexOf 招式在 roleState.Skills 里的 0 基下标；没学 -1。
func skillIndexOf(st *rolestate.RoleState, configID string) int {
	for i := range st.Skills {
		if st.Skills[i].ConfigID == configID {
			return i
		}
	}
	return -1
}

// grantHidePartner 触发器授予路径的伴生隐藏招式（与 planHideLearn 同规则）：目录有、
// 没学 → 记档并返回它的行下标（调用方按主招同形发簇）；否则 -1。
func grantHidePartner(st *rolestate.RoleState, catalog *skilldata.Catalog, id string, cap int) int {
	hide, ok := hidePartnerOf(catalog, id)
	if !ok || skillIndexOf(st, hide.ID) >= 0 {
		return -1
	}
	row := hidePartnerRow(hide, cap)
	index := len(st.Skills)
	st.Skills = append(st.Skills, row)
	return index
}

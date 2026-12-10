// freshman.go 新手保护——江湖模式的开启门槛（2026-12-08）。
//
// 客户端江湖钮的提示（text/chineses/tips.idres：tips_pkmode_2）：「学习生活技能、阵法或修炼
// 内功（坐忘功修炼至十一层或其它内功修炼至五层）后开启」。层数客户端不算：form_main_player.lua
// 的 refresh_PK_mode 调原生 fight:IsFreshman，它只读玩家属性 FreshManProtect（>0 即新手，江湖
// 钮置灰；fxgamelogic.dll 0x1283fe90）。阵法本服没有；生活技能按「学过职业」判——学第一门
// 生活职业即脱离（拜师确认文案 ui_sh_xsbh_01「在学习此生活职业后将脱离新手保护」，
// fssoloworld/lifejob.go 学会后 syncFreshManProtect；单向标 FreshManLeft，放弃不回来），
// 内功按层数判。
//
// 标记：
//
//	FreshManSettled  规则已结算。建号即置（store 建号）——新号生下来就在保护里，修到门槛才脱离。
//	FreshManBoost    待结算。规则上线前的旧档没有 Settled，存储服取档时打上这个标并回写；世界服
//	                 装载时消费（fssoloworld/freshman.go freshManLoginPrepare：内功直接抬到达标，
//	                 用户 2026-12-08「存量测试对战的号直接设置内功达标」）并置 Settled。
//
// 两个标记都没有的档不设门（没经过存储服的旧档、测试夹具）。
package rolestate

const (
	// FreshManZuoWang 坐忘功的书号（再战江湖授予的那一本，fssoloworld/guide.go）。
	FreshManZuoWang = "ng_jh_001"
	// 坐忘功脱离新手保护的层数 / 其它内功脱离新手保护的层数。
	FreshManZuoWangLevel = 11
	FreshManOtherLevel   = 5
)

// NeiGongFreshManLevel 这本书脱离新手保护要到的层数：坐忘功十一层，其它内功五层。
func NeiGongFreshManLevel(book *NeiGongBook) int {
	if book.ConfigID == FreshManZuoWang {
		return FreshManZuoWangLevel
	}
	return FreshManOtherLevel
}

// NeiGongPassesFreshMan 这本书是否已到脱离新手保护的层数。
func NeiGongPassesFreshMan(book *NeiGongBook) bool {
	return book.ConfigID != "" && book.Level >= NeiGongFreshManLevel(book)
}

// FreshManPassed 有没有一门内功到了脱离新手保护的层数。
func FreshManPassed(st *RoleState) bool {
	for i := range st.NeiGong {
		if NeiGongPassesFreshMan(&st.NeiGong[i]) {
			return true
		}
	}
	return false
}

// FreshManProtected 是否在新手保护中：结算过，且没有内功到达门槛、也没学过生活职业
// （学过看单向标 FreshManLeft，不看眼下还剩几门——放弃到一门不剩也不回来）。
func FreshManProtected(st *RoleState) bool {
	return st.FreshManSettled && !st.FreshManLeft && !FreshManPassed(st)
}

package fssoloworld

// facultyskill.go 主修炼位的招式面（2026-12-06）。
//
// 主修炼位＝玩家属性 FacultyName。此前只有内修书能进（1006/1 选书），招式面板
// 「修炼」按钮发的 C2S 1006/1 [招式号] 被当别页流量静默掉；易筋丹 / 凤血丹一族
// （PropModifyPack PropName=CurFillValue，文案「对当前修炼武学增加 N 修为转换」，
// 带使用条件的公式里都有「当前修炼武学类型＝招式」这一条）就没有落点。
//
// 这里是招式这一支：选招式（FacultyName 记招式号）＋灌注（易筋丹 / 凤血丹；Lua 宿主
// nx_add_faculty_fill → facultyInfuse）——「最多增加 N」只灌到本层层顶，余量丢弃；灌满
// 升一层、进度归零。普通内修（1006/11 开始后每分钟修为转修炼度）不在这里：三种东西
// （内功书 / 招式 / 轻功）共用 facultytarget.go 的那一套，招式的层需求 / 速度 / 上限
// 从这里取。
//
// 团练位（ExtFacultyName / ExtCurLevel / ExtCurFillValue，1006/1 第 4 参 1＝设、
// 2＝清；form_wuxue_skill 的按钮提示 tips_btn_ext_tuanlian）不在这里，仍未建模。
//
// 帧序是本服口径〔假设〕——手头官服抓包只有内修书的（选书 / 整分钟结算 / 升级
// 拍），招式位没有样本：选招式照选书拍（资源批 → m191 13/23 → 行级增量 →
// 资源批 → m191 1），行帧换成 [View40,行]；灌注照演武 / 内修升级拍
// （行级增量 → 玩家进度面 → m1 8043 → 升层 → 行级增量 → m1 8006 → m98 861
// → m24 xl_level_up）。升层的行帧必须带新层行定义里变了的列（VarPropNo 一档，
// entergen.SkillRowLevelUpFrame）——技能定义按 (ConfigID, 层) 取档，只推层数的话
// 客户端这一行停在旧层。真机待验。

import (
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// facultySkillIndex 招式在 roleState.Skills 里的 0 基下标（没有 -1）。
func facultySkillIndex(st *rolestate.RoleState, configID string) int {
	if configID == "" {
		return -1
	}
	for i := range st.Skills {
		if st.Skills[i].ConfigID == configID {
			return i
		}
	}
	return -1
}

// facultySkillLevel 招式的层（存档 0 按 1 层）。
func facultySkillLevel(skill rolestate.StarterSkill) int {
	return max(skill.Level, 1)
}

// facultySkillTotal 招式当前层的修炼度需求：wuxuelevelinfo 当前级一行（View40 行
// TotalFillValue 同源）；曲线缺这一层回落建号种子 Total（可能过期，也可能为 0
// ＝灌不进去）。
func (s *Server) facultySkillTotal(skill rolestate.StarterSkill) int {
	if fill, ok := s.neiGongCatalogOf().LevelFill(skill.ConfigID, int32(facultySkillLevel(skill))); ok {
		return int(fill)
	}
	return skill.Total
}

// facultySkillMaxLevel 招式的修炼上限（MaxLevel；老行没记按目录满层）。
func (s *Server) facultySkillMaxLevel(skill rolestate.StarterSkill) int {
	if skill.MaxLevel > 0 {
		return skill.MaxLevel
	}
	catalog := s.skillCatalog()
	if catalog == nil {
		return facultySkillLevel(skill)
	}
	def, err := catalog.Definition(skill.ConfigID, 1)
	if err != nil || def.Levels <= 0 {
		return facultySkillLevel(skill)
	}
	return def.Levels
}

// facultySkillProgress 招式此刻的进度面（CurLevel / CurFillValue / TotalFillValue）。
func (s *Server) facultySkillProgress(skill rolestate.StarterSkill) (level, fill, total int) {
	return facultySkillLevel(skill), skill.Fill, s.facultySkillTotal(skill)
}

// facultySelectSkill 主修炼位选招式（C2S 1006/1 的 ConfigID 是已学招式）。
// 帧序照选书拍：在修中先推 State=0/Style=0 → m191 13/23 → [View40,行] 增量 →
// 资源批（FacultyName＋进度面）→ m191 1（客户端开内修面板）。没学过的招式
// 不受理（返回 false，调用方静默）。
func (s *Server) facultySelectSkill(pl *Player, configID string) bool {
	st := &pl.roleState
	index := facultySkillIndex(st, configID)
	if index < 0 {
		return false
	}
	wasAct := st.FacultyState == facultyStateConvert && st.FacultyStyle == facultyStyleAct
	st.FacultyName = configID
	facultyStop(st)
	st.FacultyLastAdvance = time.Now()
	s.sendFacultyState(pl)
	if wasAct {
		s.facultyPose(pl, false)
	}
	s.sendFacultyReset(pl)
	s.sendFacultySkillProgress(pl, index)
	s.sendFacultyState(pl)
	s.sendFrames(pl, [][]byte{mustFacultyMessage(1, 0)})
	s.trace("faculty: 主修炼位选招式 %s client=%d", configID, pl.Conn1)
	return true
}

// sendFacultySkillProgress 主修炼位的招式行级增量（[View40,行] CurFillValue）。
func (s *Server) sendFacultySkillProgress(pl *Player, index int) {
	if index < 0 || index >= len(pl.roleState.Skills) {
		return
	}
	frame, err := entergen.SkillProgressUpdateFrame(index+1, pl.roleState.Skills[index])
	if err != nil {
		s.trace("faculty: 招式 %s 行级增量帧编码失败: %v", pl.roleState.Skills[index].ConfigID, err)
		return
	}
	s.sendToClient(pl, frame)
}

// sendFacultySkillLevelUp 招式升层后的行级增量：新层行定义里变了的列（VarPropNo /
// 冷却 / 消耗 / 流程包号…）＋层数 / 进度（entergen.SkillRowLevelUpFrame）。before＝
// 升层前的技能行。
func (s *Server) sendFacultySkillLevelUp(pl *Player, index int, before rolestate.StarterSkill) {
	if index < 0 || index >= len(pl.roleState.Skills) {
		return
	}
	frame, err := entergen.SkillRowLevelUpFrame(pl.roleState, index+1, before, pl.roleState.Skills[index])
	if err != nil {
		s.trace("faculty: 招式 %s 升层行帧编码失败: %v", before.ConfigID, err)
		return
	}
	if frame != nil {
		s.sendToClient(pl, frame)
	}
}

// facultyInfuse 主修炼位灌入 amount 点修炼度（易筋丹 / 凤血丹）。内修书与招式
// 同一规则：「最多增加 N」——只灌到本层层顶，余量丢弃；灌满升一层、进度归零。
// 返回实灌点数；没选、已到修炼上限、曲线缺这一层 → 0，不动状态也不发帧。
//
// later：冷路径的活（面板重推 / 存档）交给它定时机——nil＝就地办；物品脚本钩子
// 里传 luaPostHook（脚本调用有 50ms 预算，luacultivation.go）。状态与轻帧当场落，
// 同一钩子里连着调两次也各算各的。
func (s *Server) facultyInfuse(pl *Player, amount int64, later func(func())) int {
	st := &pl.roleState
	if amount <= 0 || !pl.haveRoleState {
		return 0
	}
	if later == nil {
		later = func(fn func()) { fn() }
	}
	if book := facultyBookOf(st, st.FacultyName); book != nil {
		return s.facultyInfuseBook(pl, book, amount, later)
	}
	index := facultySkillIndex(st, st.FacultyName)
	if index < 0 {
		return s.facultyInfuseQingGong(pl, amount, later)
	}
	return s.facultyInfuseSkill(pl, index, amount, later)
}

// facultyInfuseStop 丹药灌注灌满升层时，灌注前在修中的停修：状态当场落、资源批当场发
// （轻帧——升层通知簇、弹窗这些走 later）。空闲时也发这一帧：面板的层 / 本层所需跟新层
// 走。内功书 / 招式 / 轻功三条灌注路径同一规则。
func (s *Server) facultyInfuseStop(pl *Player, wasConverting bool) {
	if wasConverting {
		facultyStop(&pl.roleState)
	}
	s.sendFacultyState(pl)
}

// facultyInfuseClose 丹药灌注灌满升层后的收尾（升层通知簇之后调）。灌注前在修中的照
// 各自的升级拍收——普通内修照内修升级拍（m191 13/23 → m191 14：客户端 faculty.lua
// on_msg → form_wuxue_faculty.on_msg_level_up 弹「继续修炼 / 更换武功」，满层第二值
// ＝1），演武照演武升级拍（m191 13/23、退出演武姿态，m191 14 只在满层时发）；空闲不弹。
func (s *Server) facultyInfuseClose(pl *Player, wasConverting, wasAct, maxLevel bool) {
	if !wasConverting {
		return
	}
	s.sendFacultyReset(pl)
	if wasAct {
		s.facultyPose(pl, false)
	}
	if !wasAct || maxLevel {
		s.sendFrames(pl, [][]byte{mustFacultyMessage(14, boolToInt(maxLevel))})
	}
}

// facultyInfuseSkill 招式位灌注。帧序：[View40,行] CurFillValue → 玩家进度面 →
// m1 8043「<武学>获得 N 点修为转化」；灌满再：升层 → 停修（在修中的，facultyInfuseStop）
// →（通知簇走 later，次序不变）[View40,行] 新层行帧（层数 / 进度＋逐级可变的 VarPropNo、
// 冷却、消耗、流程包号…里变了的列）→ m1 8006「成功修炼到 N 层」→ m98 861 → m24
// xl_level_up → 收尾（在修中的弹「继续修炼 / 更换武功」，facultyInfuseClose）→ 技能行
// 参数差分 → 存档。没灌满时存档走 later。
func (s *Server) facultyInfuseSkill(pl *Player, index int, amount int64, later func(func())) int {
	st := &pl.roleState
	skill := &st.Skills[index]
	if facultySkillLevel(*skill) >= s.facultySkillMaxLevel(*skill) {
		return 0
	}
	total := s.facultySkillTotal(*skill)
	if total <= skill.Fill {
		return 0
	}
	wasConverting, wasAct := st.FacultyState == facultyStateConvert, st.FacultyStyle == facultyStyleAct
	applied := int(min(amount, int64(total-skill.Fill)))
	topped := *skill
	topped.Fill += applied
	*skill = topped
	s.sendFacultySkillProgress(pl, index)
	s.sendFacultyProgress(pl)
	s.sendFacultyNotice(pl, noticeActGain, entergen.CustomString(skill.ConfigID), entergen.CustomInt(int32(applied)))
	if skill.Fill < total {
		later(func() { s.sendRoleSave(pl) })
		return applied
	}
	// 灌满：升一层、进度归零（内修书同款：余量丢弃）。存档层 0 按 1 层算（老档）。
	skill.Level = facultySkillLevel(*skill) + 1
	skill.Fill = 0
	configID, level := skill.ConfigID, skill.Level
	maxLevel := level >= s.facultySkillMaxLevel(*skill)
	s.facultyInfuseStop(pl, wasConverting)
	// 升层通知簇整体走 later：升层行帧要按新层现算行定义（技能行数据面——目录首次
	// 装载是冷路径，实测首载 0.1～0.8 秒，物品脚本钩子 50ms 的预算里碰不得，
	// luacultivation.go）；簇内次序不变——行帧（层数 / 进度＋VarPropNo 一档里变了的
	// 列）→ m1 8006「成功修炼到 N 层」→ m98 861 → m24 xl_level_up → 收尾 → 技能行
	// 参数差分（没有变化不出帧）→ 存档。
	later(func() {
		s.sendFacultyLevelUpRow(pl, facultyTarget{kind: facultyKindSkill, configID: configID, index: index, level: level},
			facultyLevelSnapshot{skill: topped}, false)
		s.facultyInfuseClose(pl, wasConverting, wasAct, maxLevel)
		s.facultyLevelUpExtras(pl, facultyTarget{kind: facultyKindSkill})
		s.sendRoleSave(pl)
	})
	s.trace("faculty: 招式 %s 灌注 %d → L%d%s client=%d", configID, applied, level,
		map[bool]string{true: "（满层）", false: ""}[maxLevel], pl.Conn1)
	return applied
}

// facultyInfuseBook 内修书位灌注（不带使用条件的易筋丹对内功书同样生效——
// PropName=CurFillValue 落的是主修炼位）。帧序：[View43,行] CurFillValue →
// 玩家进度面 → m1 8043；灌满再：升层 → [View43,行] →（在修中的）停修（facultyInfuseStop）
// →（later）穴位 / 实力点数联动、sendFacultyLevelUp 升级簇、收尾（facultyInfuseClose）
// ——普通内修照内修升级拍（m191 13/23 → m191 14「继续修炼 / 更换武功」），演武照演武
// 升级拍（m191 13/23、退出演武姿态，m191 14 只在满层时发）——存档。
func (s *Server) facultyInfuseBook(pl *Player, book *rolestate.NeiGongBook, amount int64, later func(func())) int {
	st := &pl.roleState
	if book.Level >= book.MaxLevel || book.Total <= book.Fill {
		return 0
	}
	slot := facultySlotOf(st, book.ConfigID)
	if slot == 0 {
		return 0
	}
	wasConverting, wasAct := st.FacultyState == facultyStateConvert, st.FacultyStyle == facultyStyleAct
	applied := int(min(amount, int64(book.Total-book.Fill)))
	topped := *book
	topped.Fill += applied
	book.Fill = topped.Fill
	s.sendFacultyBookRow(pl, slot, topped)
	s.sendFacultyProgress(pl)
	s.sendFacultyNotice(pl, noticeActGain, entergen.CustomString(book.ConfigID), entergen.CustomInt(int32(applied)))
	if book.Fill < book.Total {
		later(func() { s.sendRoleSave(pl) })
		return applied
	}
	// 灌满：升一层（余量丢弃）→ 新层书行帧；在修中的停修（facultyInfuseStop）。
	buffChanged := s.facultyLevelUp(st, book)
	s.sendFacultyBookRow(pl, slot, *book)
	maxLevel := book.Level >= book.MaxLevel
	s.facultyInfuseStop(pl, wasConverting)
	later(func() {
		s.neiGongChangedEvents(pl, nil)
		s.sendFacultyLevelUp(pl, slot, buffChanged)
		s.facultyInfuseClose(pl, wasConverting, wasAct, maxLevel)
		s.sendRoleSave(pl)
	})
	s.trace("faculty: 内功 %s 灌注 %d → L%d%s client=%d", book.ConfigID, applied, book.Level,
		map[bool]string{true: "（满层）", false: ""}[maxLevel], pl.Conn1)
	return applied
}

// sendFacultyBookRow 内功书行级增量帧（sendFacultyBookUpdate 的帧那一半）：穴位 /
// 实力点数联动（neiGongChangedEvents）不在这里——物品脚本钩子里那半要推迟到
// 钩子跑完之后。book 传快照（层顶值帧要发升层前的进度）。
func (s *Server) sendFacultyBookRow(pl *Player, slot uint16, book rolestate.NeiGongBook) {
	var neiGongLevel int32
	if row, ok := s.neiGongCatalogOf().VarPropRow(int32(book.StaticData), int32(book.Level)); ok {
		neiGongLevel = row.NeiGongLevel
	}
	frame, err := entergen.BookUpdateFrame(slot, book, neiGongLevel)
	if err != nil {
		s.trace("faculty: 行级增量帧编码失败 slot=%d: %v", slot, err)
		return
	}
	s.sendToClient(pl, frame)
}

// facultyTargetKind 主修炼位选的是什么：0 没选 / 1 内功书 / 2 招式 / 3 轻功（脚本按
// 「当前修炼武学类型」分支用——凤血丹的使用条件就是类型＝招式）。同 facultyTargetOf。
func (s *Server) facultyTargetKind(st *rolestate.RoleState) int {
	target, ok := s.facultyTargetOf(st)
	if !ok {
		return 0
	}
	return target.kind
}

package fssoloworld

// facultytarget.go 主修炼位的统一读写面（2026-12-06）。
//
// 主修炼位＝玩家属性 FacultyName。内功书 / 招式 / 轻功三个面板的「修炼」按钮发的是同一条
// C2S 1006/1 [号]，之后开的是同一个内修面板（form_wuxue_faculty.lua：只绑玩家属性
// FacultyName / Faculty / FacultyState / FacultyStyle / CurLevel / CurFillValue / TotalFillValue /
// FillSpeed；按号查到的武学对象只读 Level / MaxLevel 判「开始修炼」能不能点）。所以普通内修
// 对三种东西是同一套状态机、同一套帧序，只有「行帧」各走各的视图：
//
//	内功书  View43 行（BookUpdateFrame；升级簇 sendFacultyLevelUp——档位 / 面板 / 常驻 buff）
//	招式    View40 行（SkillProgressUpdateFrame；升层 SkillRowLevelUpFrame＋技能行参数差分）
//	轻功    View46 行（QingGongProgressUpdateFrame；升层 QingGongRowLevelUpFrame＋高阶池上限）
//
// 层需求与内修速度统一取 wuxuelevelinfo.ini 当前级一行（三族同表：ng_* / CS_* / QG_*；
// 速度 172）。官服样本只有内功书的内修（完整引导-女 t=545..916：选书 / 整分钟结算 /
// 升级拍）；招式 / 轻功的行帧是照书拍的同构推定（本服口径，真机待验）。
//
// 此前内修的开始 / 每分钟结算 / 升级拍三处只认内功书行：招式在主修炼位时 1006/11 被拒
// 「无可修炼书」，轻功面板的选择帧被当别页流量静默——「内功能修、招式 / 轻功不能」的根因。
//
// 演武（facultyact.go）同一天起也走这一套：演武表 actfacultyinfo.ini 三族都有行（ng_ 181 /
// CS_ 1923 / QG_* 5 节，列同形 r=层,价格比,卡1..3），客户端演武窗的三张卡是引擎按「主修炼位
// 的武学 × 当前层」从这张表读的，面板「演武」按钮不区分武学类型。
//
// 升层这件事有三条发帧路径——每分钟结算（facultyCapped）、丹药灌注（facultyInfuse*）、
// 演武选卡（handleFacultyActPay）——行帧与升层后补推走 sendFacultyLevelUpRow /
// facultyLevelUpExtras 两个公共函数，别在路径里按类型写分支。
//
// 没做：团练位（ExtFaculty*）。

import (
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// 主修炼位上选的是什么（facultyTarget.kind；脚本 nx_faculty_info 的 kind 同值）。
const (
	facultyKindNone     = 0
	facultyKindBook     = 1 // 内功书（View43 行）
	facultyKindSkill    = 2 // 招式（View40 行）
	facultyKindQingGong = 3 // 轻功实例（View46 行）
)

// facultyTarget 主修炼位上的东西在存档里的位置与这一刻的修炼面。值是快照；写回走
// facultyTargetAddFill / facultyTargetLevelUp（按 kind 落到各自的行）。
type facultyTarget struct {
	kind     int
	configID string
	slot     uint16 // 内功书：View43 行号（1 基）
	index    int    // 招式：Skills 下标；轻功：QingGongSkills 下标（行号＝index+1）
	level    int    // 当前层（招式存档层 0 按 1 层）
	maxLevel int
	fill     int // 本层已积
	total    int // 本层所需（层需求；曲线缺这一层 0）
}

// qingGongFacultyIndex 轻功实例在已学实例里的 0 基下标（没学 -1）。
func qingGongFacultyIndex(st *rolestate.RoleState, configID string) int {
	if configID == "" {
		return -1
	}
	for i, have := range st.QingGongSkills {
		if have == configID {
			return i
		}
	}
	return -1
}

// facultyTargetOf 主修炼位（FacultyName）此刻的修炼面：内功书 → 招式 → 轻功，都没对上
// ok=false（没选 / 选的东西已不在）。轻功要目录认得这个实例（层 / 上限从目录来）。
func (s *Server) facultyTargetOf(st *rolestate.RoleState) (facultyTarget, bool) {
	name := st.FacultyName
	if book := facultyBookOf(st, name); book != nil {
		return facultyTarget{kind: facultyKindBook, configID: book.ConfigID, slot: facultySlotOf(st, name),
			level: book.Level, maxLevel: book.MaxLevel, fill: book.Fill, total: book.Total}, true
	}
	if index := facultySkillIndex(st, name); index >= 0 {
		level, fill, total := s.facultySkillProgress(st.Skills[index])
		return facultyTarget{kind: facultyKindSkill, configID: name, index: index, level: level,
			maxLevel: s.facultySkillMaxLevel(st.Skills[index]), fill: fill, total: total}, true
	}
	if index := qingGongFacultyIndex(st, name); index >= 0 {
		if p, ok := entergen.QingGongProgressOf(st, name); ok {
			return facultyTarget{kind: facultyKindQingGong, configID: name, index: index,
				level: int(p.Level), maxLevel: int(p.MaxLevel), fill: int(p.Fill), total: int(p.Total)}, true
		}
	}
	return facultyTarget{}, false
}

// cultivatable 能不能普通内修：没满层，且（内功书以外）层需求查得到——招式 / 轻功的层需求
// 按曲线现算，查不到就没有「本层所需」，进度无处可去。
func (t facultyTarget) cultivatable() bool {
	return t.level < t.maxLevel && (t.kind == facultyKindBook || t.total > 0)
}

// facultySpeedOf 主修炼位当前层的普通内修速度（修炼度/分钟）：wuxuelevelinfo.ini 第三列
// （ng_* 172；客户端 faculty_query:GetFillSpeed 同源）× 地点加成（place.go：身处风水宝地
// 时按主修炼位武学的五行查加成表，向下取整）。加成表落的是需求刻度（较适合 +10 / 最适合
// +20 / 市 −8）：坐忘功（阴柔）在水宝地 172 → 206；官服帧的 172 → 180 是官服按客户端表
// 那一刻度（+5%）算的，机制相同、刻度不同。曲线缺这一级 / 目录缺席回退
// normalFacultyFillPerMinute，地点加成照乘。configID 不是主修炼位上的东西时回退且不加成
// （没有五行可查）。
func (s *Server) facultySpeedOf(st *rolestate.RoleState, configID string) int32 {
	base := int32(normalFacultyFillPerMinute)
	target, ok := s.facultyTargetOf(st)
	if !ok || target.configID != configID {
		return base
	}
	if speed, ok := s.neiGongCatalogOf().LevelSpeed(configID, int32(target.level)); ok {
		base = speed
	}
	return facultyScaleByPlace(base, s.placeTableOf().SpeedAdd(st.CurPlace, s.facultyWuXingOf(st, target)))
}

// facultyScaleByPlace 表速按地点加成放大：base × (100 + add) / 100，向下取整；加成 0 原样。
func facultyScaleByPlace(base, add int32) int32 {
	if add == 0 {
		return base
	}
	return max(base*(100+add)/100, 0)
}

// facultyWuXingOf 主修炼位武学的五行（1 刚 … 7 阳刚；地点加成按它查表——官服暮色样本：
// 运行内功阴柔、修炼招式 CS_jz_xytf03 阴，洞 × 阴＝5 → 180 对得上，按运行内功取是 3 → 177
// 对不上）：内功书取存档行 WuXing、缺则 wuxuebaseinfo nWuXing；招式 / 轻功取 nWuXing。
// 查不到 0（不加成）。
func (s *Server) facultyWuXingOf(st *rolestate.RoleState, target facultyTarget) int32 {
	if target.kind == facultyKindBook {
		if book := facultyBookOf(st, target.configID); book != nil && book.WuXing != 0 {
			return int32(book.WuXing)
		}
	}
	return s.neiGongCatalogOf().WuXingOf(target.configID)
}

// facultyTargetAddFill 本层进度加 n（调用方已从修为里等额扣过）；t.fill 同步。
func facultyTargetAddFill(st *rolestate.RoleState, t *facultyTarget, n int) {
	t.fill += n
	switch t.kind {
	case facultyKindBook:
		if t.slot >= 1 && int(t.slot) <= len(st.NeiGong) {
			st.NeiGong[t.slot-1].Fill = t.fill
		}
	case facultyKindSkill:
		if t.index >= 0 && t.index < len(st.Skills) {
			st.Skills[t.index].Fill = t.fill
		}
	case facultyKindQingGong:
		qingGongFillOf(st)[t.configID] = int32(t.fill)
	}
}

// qingGongFillOf 存档的轻功本层进度表（没有就建）。
func qingGongFillOf(st *rolestate.RoleState) map[string]int32 {
	if st.QingGongFill == nil {
		st.QingGongFill = map[string]int32{}
	}
	return st.QingGongFill
}

// facultyTargetLevelUp 升一层、进度归零（调用前层顶值帧已发）。内功书另走 facultyLevelUp
// （Total 取曲线、MaxPower+20、varprop 档随层重取；返回常驻 buff 是否变了）；招式 / 轻功
// 只动层与进度，层需求按曲线现算不落行。t 更新成升层后的修炼面。
func (s *Server) facultyTargetLevelUp(st *rolestate.RoleState, t *facultyTarget) (buffChanged bool) {
	switch t.kind {
	case facultyKindBook:
		if book := facultyBookOf(st, t.configID); book != nil {
			buffChanged = s.facultyLevelUp(st, book)
			t.level, t.fill, t.total = book.Level, book.Fill, book.Total
		}
	case facultyKindSkill:
		skill := &st.Skills[t.index]
		skill.Level = facultySkillLevel(*skill) + 1
		skill.Fill = 0
		t.level, t.fill, t.total = s.facultySkillProgress(*skill)
		t.maxLevel = s.facultySkillMaxLevel(*skill)
	case facultyKindQingGong:
		if st.QingGongLevel == nil {
			st.QingGongLevel = map[string]int32{}
		}
		st.QingGongLevel[t.configID] = int32(t.level + 1)
		qingGongFillOf(st)[t.configID] = 0
		t.level, t.fill, t.total = t.level+1, 0, 0
		if p, ok := entergen.QingGongProgressOf(st, t.configID); ok {
			t.level, t.fill, t.total = int(p.Level), int(p.Fill), int(p.Total)
		}
	}
	return buffChanged
}

// ---- 行帧 ----

// sendFacultyRowProgress 主修炼位的行级增量帧（CurFillValue）：内功书 [View43,行]、招式
// [View40,行]、轻功 [View46,行]（顺带本层所需）。已存在行的进度变化必须走属性增量——裸
// 0x18 对已存在行号不触发客户端 databinder 的 updateitem。
func (s *Server) sendFacultyRowProgress(pl *Player, t facultyTarget) {
	switch t.kind {
	case facultyKindBook:
		s.sendFacultyBookUpdate(pl, t.slot)
	case facultyKindSkill:
		s.sendFacultySkillProgress(pl, t.index)
	case facultyKindQingGong:
		frame, err := entergen.QingGongProgressUpdateFrame(t.index+1, int32(max(t.fill, 0)), int32(max(t.total, 0)))
		if err != nil {
			s.trace("faculty: 轻功 %s 行级增量帧编码失败: %v", t.configID, err)
			return
		}
		s.sendToClient(pl, frame)
	}
}

// facultyLevelSnapshot 升层前的行快照——招式 / 轻功的升层行帧要拿升层前后两套行属性逐列
// 比（变了的列带新值、变回零的列显式推 0）；内功书的升层帧不带前后比，用不到。
type facultyLevelSnapshot struct {
	skill rolestate.StarterSkill
	qing  rolestate.RoleState
}

// facultySnapshotOf 在升层**之前**调（层顶值已在进度里）。
func facultySnapshotOf(st *rolestate.RoleState, t facultyTarget) facultyLevelSnapshot {
	switch t.kind {
	case facultyKindSkill:
		if t.index >= 0 && t.index < len(st.Skills) {
			return facultyLevelSnapshot{skill: st.Skills[t.index]}
		}
	case facultyKindQingGong:
		return facultyLevelSnapshot{qing: rolestate.RoleState{
			QingGongLevel: map[string]int32{t.configID: st.QingGongLevel[t.configID]},
			QingGongFill:  map[string]int32{t.configID: st.QingGongFill[t.configID]},
		}}
	}
	return facultyLevelSnapshot{}
}

// sendFacultyLevelUpRow 升层后的行帧＋升级通知簇（不含停修 / 弹框收尾），按主修炼位的类型：
// 内功书＝新层书行 → sendFacultyLevelUp（档位 / 面板 / 常驻 buff → m1 8006 → m98 861 →
// m24）；招式＝新层技能行帧 → 同一招其余在档的形态行跟到同一层（skillFormsFollow，行帧）
// → m1 8006 → m98 861 → m24；轻功＝新层轻功行帧 → 同一簇。调用前已升层。
func (s *Server) sendFacultyLevelUpRow(pl *Player, t facultyTarget, before facultyLevelSnapshot, buffChanged bool) {
	switch t.kind {
	case facultyKindBook:
		s.sendFacultyBookUpdate(pl, t.slot)
		s.sendFacultyLevelUp(pl, t.slot, buffChanged)
	case facultyKindSkill:
		s.sendFacultySkillLevelUp(pl, t.index, before.skill)
		s.skillFormsFollow(pl, t.index)
		s.sendFacultyLevelUpNotice(pl, t.configID, t.level)
	case facultyKindQingGong:
		frame, err := entergen.QingGongRowLevelUpFrame(before.qing, pl.roleState, t.index+1, t.configID)
		if err != nil {
			s.trace("faculty: 轻功 %s 升层行帧编码失败: %v", t.configID, err)
		} else if frame != nil {
			s.sendToClient(pl, frame)
		}
		s.sendFacultyLevelUpNotice(pl, t.configID, t.level)
	}
}

// facultyLevelUpExtras 升层后按类型的补推：招式＝技能行参数差分（威力 / 冷却按新层重算），
// 轻功＝高阶池上限加成（秘策层）＋心法新层的属性效果（速度族加成位重推，qinggong.go
// pushQingGongPanel）；内功书没有（面板族在升级簇里）。
func (s *Server) facultyLevelUpExtras(pl *Player, t facultyTarget) {
	switch t.kind {
	case facultyKindSkill:
		s.sendFrames(pl, s.skillParamDeltaFrames(pl))
	case facultyKindQingGong:
		s.pushQingGongVitals(pl)
		s.pushQingGongPanel(pl)
	}
}

// facultySelectQingGong 主修炼位选轻功（C2S 1006/1 的号是已学轻功实例）。帧序照选书拍：
// 在修中先推 State=0/Style=0 → m191 13/23 → [View46,行] 进度 → 资源批（FacultyName＋
// 进度面）→ m191 1（客户端开内修面板）。没学过 / 目录不认的实例不受理（返回 false）。
func (s *Server) facultySelectQingGong(pl *Player, configID string) bool {
	st := &pl.roleState
	index := qingGongFacultyIndex(st, configID)
	if index < 0 {
		return false
	}
	p, ok := entergen.QingGongProgressOf(st, configID)
	if !ok {
		return false // 目录不认这个实例：层 / 上限无从取
	}
	target := facultyTarget{kind: facultyKindQingGong, configID: configID, index: index,
		level: int(p.Level), maxLevel: int(p.MaxLevel), fill: int(p.Fill), total: int(p.Total)}
	wasAct := st.FacultyState == facultyStateConvert && st.FacultyStyle == facultyStyleAct
	st.FacultyName = configID
	facultyStop(st)
	st.FacultyLastAdvance = time.Now()
	s.sendFacultyState(pl)
	if wasAct {
		s.facultyPose(pl, false)
	}
	s.sendFacultyReset(pl)
	s.sendFacultyRowProgress(pl, target)
	s.sendFacultyState(pl)
	s.sendFrames(pl, [][]byte{mustFacultyMessage(1, 0)})
	s.trace("faculty: 主修炼位选轻功 %s client=%d", configID, pl.Conn1)
	return true
}

// facultyInfuseQingGong 轻功位灌注（丹药 PropName=CurFillValue 落的是主修炼位，不分武学
// 类型）。规则与帧序同招式位（facultyInfuseSkill）：[View46,行] CurFillValue → 玩家进度面
// → m1 8043；灌满再：升层 → 停修（在修中的，facultyInfuseStop）→（通知簇走 later）
// [View46,行] 新层行帧 → m1 8006 → m98 861 → m24 xl_level_up → 收尾（在修中的弹
// 「继续修炼 / 更换武功」，facultyInfuseClose）→ 高阶池上限加成 → 存档。没选轻功 /
// 已到修炼上限 / 曲线缺这一层 → 0。
func (s *Server) facultyInfuseQingGong(pl *Player, amount int64, later func(func())) int {
	st := &pl.roleState
	target, ok := s.facultyTargetOf(st)
	if amount <= 0 || !ok || target.kind != facultyKindQingGong || !target.cultivatable() {
		return 0
	}
	wasConverting, wasAct := st.FacultyState == facultyStateConvert, st.FacultyStyle == facultyStyleAct
	applied := int(min(amount, int64(target.total-target.fill)))
	facultyTargetAddFill(st, &target, applied)
	s.sendFacultyRowProgress(pl, target)
	s.sendFacultyProgress(pl)
	s.sendFacultyNotice(pl, noticeActGain, entergen.CustomString(target.configID), entergen.CustomInt(int32(applied)))
	if target.fill < target.total {
		later(func() { s.sendRoleSave(pl) })
		return applied
	}
	level, maxLevel := target.level+1, target.level+1 >= target.maxLevel
	before := facultySnapshotOf(st, target)
	s.facultyTargetLevelUp(st, &target)
	s.facultyInfuseStop(pl, wasConverting)
	later(func() {
		s.sendFacultyLevelUpRow(pl, target, before, false)
		s.facultyInfuseClose(pl, wasConverting, wasAct, maxLevel)
		s.facultyLevelUpExtras(pl, target)
		s.sendRoleSave(pl)
	})
	s.trace("faculty: 轻功 %s 灌注 %d → L%d%s client=%d", target.configID, applied, level,
		map[bool]string{true: "（满层）", false: ""}[maxLevel], pl.Conn1)
	return applied
}

// facultyCapped 普通内修升到层顶（升级拍；官服 847.442，内功书样本——招式 / 轻功同构）：
//
//	行帧＋玩家进度面先推溢出值 → 升一层、余量丢弃（进度→0）→ 新层行帧＋升级通知簇
//	（sendFacultyLevelUpRow）→ 停修 State=0/Style=0 → m191 13/23/14（客户端弹「继续修炼 /
//	更换武功」，点继续才再发 11；满层 m191 14 第二值＝1）→ 升层后补推 → 存档。
func (s *Server) facultyCapped(pl *Player, target facultyTarget) {
	st := &pl.roleState
	// 层顶值：行帧 → 玩家进度面。
	s.sendFacultyRowProgress(pl, target)
	s.sendFacultyProgress(pl)
	before := facultySnapshotOf(st, target)
	buffChanged := s.facultyTargetLevelUp(st, &target)
	maxLevel := target.level >= target.maxLevel
	s.sendFacultyLevelUpRow(pl, target, before, buffChanged)
	facultyStop(st)
	s.sendFacultyState(pl)
	s.sendFacultyReset(pl)
	s.sendFrames(pl, [][]byte{mustFacultyMessage(14, boolToInt(maxLevel))})
	s.facultyLevelUpExtras(pl, target)
	s.sendRoleSave(pl)
	s.trace("faculty: 内修升级 %s → L%d%s client=%d", target.configID, target.level,
		map[bool]string{true: "（满层）", false: ""}[maxLevel], pl.Conn1)
}

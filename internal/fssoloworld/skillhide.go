package fssoloworld

// skillhide.go 一招的形态行：伴生隐藏招（<招式>_hide*，锁定技背后结算的那一招）与空中形态
// （<招式>_sky）。带序号的（CS_jh_csqns06_hide1 / CS_wxj_gyxhj05_hide_01）、形态再带形态的
// （CS_em_lbc03_sky_hide、CS_em_pxcyz08_hide_sky）都算同一招。
//
// 官服样本：
//   - 学书（资料\初始账号登陆-任务-入门3-跳过战斗引导.pcapng，2001 线，学
//     book_CS_xt_yjjxNN）：学会一招时，技能目录里有这一招形态行的随之一起学会——
//     独立的 View40 行（紧跟主招行）、MaxLevel 同主招（书的生效上限 5），各自一套
//     「m141 → m1[2,"9491"] → note_wuxue_rec 行 → m98[860]」（#8819..#8834：主招 idx=18、
//     隐藏招 idx=19）。目录里没有这一行的招不发（yjjx 05 / 08、jtq 族逐条对上）。
//   - 大号登录包（tmp/m5check/v40/dahao.json，503 行）：在档主招里目录有形态行的 62 个，
//     形态行全在的 60 个、一个都不在的 2 个（CS_jh_yybtbf08、CS_jh_zq05）、来一部分的 0 个；
//     主招在档的形态行 72 行（_sky 26 行、_hide 46 行；另 CS_jh_bxjf07_hide 主招不在档）层与
//     MaxLevel 与主招不同的 0 个（CS_jz_xytf02 L9/M13 的空中形态也是 L9/M13；CS_em_lbc03 连
//     _hide、_sky、_sky_hide 四行同层同上限）；形态行不带 CurFillValue / TotalFillValue，进度
//     只在主招行上。形态行多数不紧跟主招（紧跟 33、不紧跟 39）——行号相邻不是不变量；
//     CS_jh_zq04 / zq06 的隐藏招排在行 486 / 485（主招在 153 / 151），官服也给已学的主招
//     事后补形态行、排在末尾。
//   - 新号档（建号-04.json）：CS_jh_cqgf04_sky L1/M3 同主招；走完引导的档里引导授予的
//     CS_jh_cqgf05 后面紧跟 CS_jh_cqgf05_sky（都 L1、没有 MaxLevel 列）。
//
// 口径（用户 2026-12-11：「属于是一招的两种形态」，要跟着动）：形态行随主招学会、层与上限
// 跟主招走——学书（itemuse.go planLearnSkill）、触发器授予（triggerext.go）、机器人建档
// （botconfig.go）、GM 学套路（gmskilllearn.go）时一起学；升层时一起抬（skillFormsFollow）；
// 登录时把存量档对齐（skillFormLoginPrepare）。层不超过形态行自己的逐级行数。

import (
	"regexp"
	"sort"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

// skillFormRe 形态尾缀：_hide / _sky，可带序号。
var skillFormRe = regexp.MustCompile(`(?i)_(hide|sky)\d*(_\d+)?$`)

// 形态索引（进程级，跟着技能目录走）：本体 → 形态行定义（configID 自然序）、形态行 → 本体。
var skillFormIndex struct {
	mu      sync.Mutex
	catalog *skilldata.Catalog
	forms   map[string][]skilldata.Definition
	base    map[string]string
}

func catalogSkillForms(catalog *skilldata.Catalog) (forms map[string][]skilldata.Definition, base map[string]string) {
	skillFormIndex.mu.Lock()
	defer skillFormIndex.mu.Unlock()
	if skillFormIndex.catalog == catalog {
		return skillFormIndex.forms, skillFormIndex.base
	}
	forms, base = map[string][]skilldata.Definition{}, map[string]string{}
	isSkill := func(id string) bool {
		def, err := catalog.Definition(id, 1)
		return err == nil && (def.Script == skilldata.ScriptNormal || def.Script == skilldata.ScriptLock)
	}
	for _, id := range catalog.IDs() {
		if !skillFormRe.MatchString(id) {
			continue
		}
		def, err := catalog.Definition(id, 1)
		if err != nil || def.Script != skilldata.ScriptNormal && def.Script != skilldata.ScriptLock {
			continue
		}
		// 本体＝往上剥到目录里还有招式的最远一层（_sky_hide 的本体是 CS_em_lbc03，不是
		// CS_em_lbc03_sky）；上一级目录里没有的，这一行就不是谁的形态。
		root := id
		for loc := skillFormRe.FindStringIndex(root); loc != nil; loc = skillFormRe.FindStringIndex(root) {
			parent := root[:loc[0]]
			if !isSkill(parent) {
				break
			}
			root = parent
		}
		if root == id {
			continue
		}
		forms[root] = append(forms[root], def)
		base[id] = root
	}
	for root := range forms {
		list := forms[root]
		sort.Slice(list, func(i, j int) bool { return botNaturalLess(list[i].ID, list[j].ID) })
	}
	skillFormIndex.catalog, skillFormIndex.forms, skillFormIndex.base = catalog, forms, base
	return forms, base
}

// skillVariantsOf 招式的形态行定义（技能目录里有、招式类的 <招式>_hide* / <招式>_sky*）：
// configID 自然序；没有回 nil。
func skillVariantsOf(catalog *skilldata.Catalog, id string) []skilldata.Definition {
	if catalog == nil {
		return nil
	}
	forms, _ := catalogSkillForms(catalog)
	return forms[id]
}

// skillFormBaseOf 形态行 → 本体 configID（目录里没登记的回 false）。
func skillFormBaseOf(catalog *skilldata.Catalog, id string) (string, bool) {
	if catalog == nil {
		return "", false
	}
	_, base := catalogSkillForms(catalog)
	root, ok := base[id]
	return root, ok
}

// formRow 形态行的学会行（1 层、上限同主招）。
func formRow(form skilldata.Definition, cap int) rolestate.StarterSkill {
	return rolestate.StarterSkill{
		ConfigID:   form.ID,
		StaticData: form.StaticData,
		ItemType:   form.ItemType,
		Level:      1,
		MaxLevel:   cap,
		PauseTime:  float64(form.PauseTimeMS),
	}
}

// skillFamilyRows 一招在档的行下标（本体在前——在档时；形态行按 configID 自然序跟在后面）
// 与本体的行下标（不在档 -1）。
func skillFamilyRows(st *rolestate.RoleState, catalog *skilldata.Catalog, id string) (head int, rows []int) {
	if catalog == nil {
		return -1, nil
	}
	base := id
	if root, ok := skillFormBaseOf(catalog, id); ok {
		base = root
	}
	head = skillIndexOf(st, base)
	if head >= 0 {
		rows = append(rows, head)
	}
	for _, form := range skillVariantsOf(catalog, base) {
		if index := skillIndexOf(st, form.ID); index >= 0 {
			rows = append(rows, index)
		}
	}
	return head, rows
}

// planVariantLearn 新学招式的伴生形态行：目录有、玩家没学、本簇也没记 → 追加在主招之后
// 一起学会；已学的（老档只学了形态行）只抬上限。
func (s *Server) planVariantLearn(pl *Player, catalog *skilldata.Catalog, plan *itemUsePlan, id string, cap int) {
	for _, form := range skillVariantsOf(catalog, id) {
		if index := skillIndexOf(&pl.roleState, form.ID); index >= 0 {
			planVariantRaiseAt(plan, &pl.roleState, index, form.ID, cap)
			continue
		}
		planned := false
		for _, learn := range plan.learn {
			planned = planned || learn.ConfigID == form.ID
		}
		if !planned {
			plan.learn = append(plan.learn, formRow(form, cap))
		}
	}
}

// planVariantRaise 主招抬修炼上限时，已学的形态行抬到同一上限（只抬不降）。
func planVariantRaise(st *rolestate.RoleState, catalog *skilldata.Catalog, plan *itemUsePlan, id string, cap int) {
	for _, form := range skillVariantsOf(catalog, id) {
		if index := skillIndexOf(st, form.ID); index >= 0 {
			planVariantRaiseAt(plan, st, index, form.ID, cap)
		}
	}
}

func planVariantRaiseAt(plan *itemUsePlan, st *rolestate.RoleState, index int, configID string, cap int) {
	if cap > st.Skills[index].MaxLevel {
		plan.skillTicks = append(plan.skillTicks, skillRaise{index: index, configID: configID, cap: cap})
	}
}

// grantSkillVariants 触发器授予的伴生形态行（与 planVariantLearn 同规则）：目录有、没学 → 记档
// （1 层、上限 cap）并返回它的行下标；已学的不重复记。
func grantSkillVariants(st *rolestate.RoleState, catalog *skilldata.Catalog, id string, cap int) []int {
	var granted []int
	for _, form := range skillVariantsOf(catalog, id) {
		if skillIndexOf(st, form.ID) >= 0 {
			continue
		}
		granted = append(granted, len(st.Skills))
		st.Skills = append(st.Skills, formRow(form, cap))
	}
	return granted
}

// skillRowRaise 已学招式行抬到 level 层、上限抬到 cap（都是只抬不降）：上限记了（>0）且低于
// cap 的先发 MaxLevel 行级增量；层变了的进度归零、再发行级增量（SkillRowLevelUpFrame，升层
// 帧同一张）。返回层是否变了。
func (s *Server) skillRowRaise(pl *Player, index, level, cap int) bool {
	row := &pl.roleState.Skills[index]
	if row.MaxLevel > 0 && row.MaxLevel < cap {
		row.MaxLevel = cap
		if frame, err := skillMaxLevelFrame(index+1, cap); err != nil {
			s.trace("skill: %s 上限帧编码失败: %v", row.ConfigID, err)
		} else {
			s.sendToClient(pl, frame)
		}
	}
	if facultySkillLevel(*row) >= level {
		return false
	}
	before := *row
	row.Level, row.Fill = level, 0
	s.sendFacultySkillLevelUp(pl, index, before)
	return true
}

// skillFamilyTarget 一招在档各行的对齐目标（skillFormsFollow / skillFormLoginPrepare 共用）：
// 层取各行里最高的；上限以本体的为准（head < 0＝本体不在档，或本体没记上限的，取各行里最
// 高的）——形态行的上限跟本体走。
func skillFamilyTarget(st *rolestate.RoleState, rows []int, head int) (level, cap int) {
	for _, i := range rows {
		level = max(level, facultySkillLevel(st.Skills[i]))
		cap = max(cap, st.Skills[i].MaxLevel)
	}
	if head >= 0 && st.Skills[head].MaxLevel > 0 {
		cap = st.Skills[head].MaxLevel
	}
	return level, cap
}

// skillFormsFollow 一招的某一行升层之后，把同一招在档的各行都抬到同一层、同一上限（调用前
// 升层的那一行层已落）：目标层、目标上限取 skillFamilyTarget，只抬不降——刚升层的那一行通常
// 不动，别的形态行比它高的（直接修上去的）连它一起抬；层不超过各行自己的逐级行数（层号
// 高过逐级行数时取定义会悄悄回落首行）。返回层变了的行数。
func (s *Server) skillFormsFollow(pl *Player, index int) int {
	st := &pl.roleState
	catalog := s.skillCatalog()
	if catalog == nil || index < 0 || index >= len(st.Skills) {
		return 0
	}
	head, rows := skillFamilyRows(st, catalog, st.Skills[index].ConfigID)
	if len(rows) == 0 {
		return 0
	}
	level, cap := skillFamilyTarget(st, rows, head)
	changed := 0
	for _, i := range rows {
		def, err := catalog.Definition(st.Skills[i].ConfigID, 1)
		if err != nil {
			continue
		}
		to := min(level, def.Levels)
		rowCap := cap
		if i == head {
			// 本体：上限不因形态行而变，层高过自己的上限时才抬到层（行不能层高过上限）。
			rowCap = max(st.Skills[i].MaxLevel, to)
		}
		if s.skillRowRaise(pl, i, to, rowCap) {
			changed++
		}
	}
	return changed
}

// skillFormLoginPrepare 一招的形态行登录对齐（登录自愈，进场帧之前——View40 行按对齐后的
// 档建）：行在档、目录里有它的形态行的，这一招在档的各行对到同一个层、同一个上限（目标取
// skillFamilyTarget——本服此前升层不带动形态行，存量档都是本体高；直接修形态行升上去的，
// 本体跟上来），层不超过各行自己的逐级行数，层抬了进度归零；上限跟本体走（可降——形态行
// 的上限比本体高的压回本体的，但不低于自己的层；本体没记上限的不写）。没学的形态行补一行
// （追在末尾，层、上限同对齐后的本体）。上一级不在档的形态行（老档只学了变体）不动；排不
// 进玩家行段（785.. 是卡牌技能预留段）的不补。
func (s *Server) skillFormLoginPrepare(pl *Player) {
	catalog := s.skillCatalog()
	if catalog == nil {
		return
	}
	st := &pl.roleState
	count := len(st.Skills) // 循环体里会追加行：只看登录时已有的行（追加会让切片换底，别留行指针）
	for i := 0; i < count; i++ {
		forms := skillVariantsOf(catalog, st.Skills[i].ConfigID)
		if len(forms) == 0 {
			continue
		}
		head, err := catalog.Definition(st.Skills[i].ConfigID, 1) // 有形态行的行必在目录里
		if err != nil {
			continue
		}
		rows := []int{i}
		for _, form := range forms {
			if index := skillIndexOf(st, form.ID); index >= 0 {
				rows = append(rows, index)
			}
		}
		level, cap := skillFamilyTarget(st, rows, i)
		for _, form := range forms {
			to := min(level, form.Levels)
			if index := skillIndexOf(st, form.ID); index >= 0 {
				if facultySkillLevel(st.Skills[index]) < to {
					st.Skills[index].Level, st.Skills[index].Fill = to, 0
				}
				if cap > 0 && st.Skills[index].MaxLevel > 0 {
					st.Skills[index].MaxLevel = max(cap, to)
				}
				continue
			}
			if len(st.Skills) >= entergen.CardSkillViewBase-1 {
				break
			}
			row := formRow(form, cap)
			row.Level = to
			// 行帧编不出来的不落档（triggerSkillLearn 同规则）。
			if _, err := entergen.SkillRowFrame(*st, len(st.Skills), row); err != nil {
				s.trace("skill form: 形态行帧编码失败 %s: %v", form.ID, err)
				continue
			}
			st.Skills = append(st.Skills, row)
		}
		if to := min(level, head.Levels); facultySkillLevel(st.Skills[i]) < to {
			st.Skills[i].Level, st.Skills[i].Fill = to, 0
			if st.Skills[i].MaxLevel > 0 && st.Skills[i].MaxLevel < to {
				st.Skills[i].MaxLevel = to // 行不能层高过上限
			}
		}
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

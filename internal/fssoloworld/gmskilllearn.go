package fssoloworld

// gmskilllearn.go gm skill <who> learn <套路键|套路名|random> [层数|max]：给在线玩家整套
// 学会一套套路（面板「武学与修炼」的「学习套路」）。
//
// 套路与层数的口径＝AI 玩家的 taolu= / level=（botconfig.go）：套路取预设目录
// （botTaoluCatalog——skill_static TaoLu 分组的玩家招，按键或显示名选，random 各摇一套），
// 每招学到 min(要的层数, 该招可修炼满层)，留空 / max 是各招满层。区别只在落点：机器人是
// 登录前改克隆档、不发帧；这里是已经在线的真人，招式逐个下发——
//
//	没学的  学会簇（sendSkillLearned，学书 / 引导授予同形）：View40 追加行 → MaxLevel
//	        → CanUse → 参数帧 → m141 → m1[2,"9491"] → 九阴志来历行 → m98 860
//	已学的  层没变不动；层变了 → 行级增量（SkillRowLevelUpFrame，升层帧同一张）、修炼
//	        上限低于新层的抬上来（MaxLevel 行级增量，先发行帧）
//
// 一招的形态行（<招式>_hide* / _sky，skillhide.go）跟主招：新学的招，形态行紧跟在它后面
// 一起学会（上限同主招、自己一套学会簇）；已学的招，形态行改到主招这一层、没学的补上。
// 形态行的层不超过它自己的逐级行数——层号高过逐级行数时取定义会悄悄回落首行
// （skilldata.pickVarProp），停在它自己的最高层、回执里点名（真实数据根 559 个形态行里只有
// CS_jh_hjdf04_hide 一例：逐级 1 行，主招可修到 12）。
//
// 整套办完：改过层的 → 技能行参数差分（威力 / 冷却按新层重算，升层簇同款）；主修炼位上
// 的招式被改了层 → 在修的先停修（升级即停修）、进度面按新层重推；有变动才存档。
// OnLearnWuXue 只有学书那条路发（顿悟等奖励挂在它上面），引导授予不发——这里同引导授予。

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

// gmSkillLearn gm skill <who> learn <套路键|套路名|random> [层数|max]。
func (s *Server) gmSkillLearn(nc net.Conn, pl *Player, who, want string, rest []string) {
	if want == "" || len(rest) > 1 {
		fmt.Fprint(nc, ">usage: gm skill <who> learn <套路键|套路名|random> [层数|max]\r")
		return
	}
	level := ""
	if len(rest) == 1 {
		level = rest[0]
	}
	taolu, skills, wanted, err := s.gmSkillLearnResolve(want, level)
	if err != nil {
		fmt.Fprintf(nc, ">gm skill: %v\r", err)
		return
	}
	res := s.gmSkillLearnApply(pl, skills, wanted)

	levelText := "满层"
	if wanted > 0 {
		levelText = strconv.Itoa(wanted) + " 层"
	}
	head := fmt.Sprintf("gm skill %s: learn %s %d 招 → %s：新学 %d、改层 %d、已是 %d",
		who, gmNamedLabel(taolu.name, taolu.key), len(skills), levelText, res.learned, res.raised, res.kept)
	if res.forms > 0 {
		head += fmt.Sprintf("、伴生形态 %d", res.forms)
	}
	if res.skipped > 0 {
		head += fmt.Sprintf("；%d 招没学成", res.skipped)
	}
	if res.changed {
		if s.sendRoleSave(pl) {
			head += "（已存档）"
		} else {
			head += "（存档未发：store 未连接）"
		}
	}
	fmt.Fprintf(nc, ">%s\r", head)
	for _, line := range res.lines {
		fmt.Fprintf(nc, ">  %s\r", line)
	}
	s.trace("gm skill: %s learn %s → 新学 %d 改层 %d 已是 %d 形态行 %d 没学成 %d client=%d",
		who, taolu.key, res.learned, res.raised, res.kept, res.forms, res.skipped, pl.Conn1)
}

// gmSkillLearnResolve learn 的入参解析：套路与层数 → 这一只要学会的招（botProfileSkills：
// 招式、落到档上的层、修炼上限）。层数空 / max＝0（各招满层）；数字须 ≥ 1，超出某一招
// 可修炼满层的由 botProfileSkills 夹到满层。
func (s *Server) gmSkillLearnResolve(want, level string) (*botTaolu, []botProfileSkill, int, error) {
	wanted := 0
	if level != "" && !strings.EqualFold(level, "max") {
		n, err := strconv.Atoi(level)
		if err != nil || n < 1 {
			return nil, nil, 0, errors.New("层数须是 ≥ 1 的整数或 max（留空＝满层；超出该招可修炼满层的按满层）")
		}
		wanted = n
	}
	catalog := s.botTaoluCatalog()
	if catalog == nil {
		return nil, nil, 0, errors.New("没有技能目录（数据根缺 ini/Skill）：套路无从解析")
	}
	taolu := catalog.find(want)
	if taolu == nil {
		return nil, nil, 0, fmt.Errorf("未知套路 %q（gm bot taolus 列全部套路）", want)
	}
	skills, err := s.botProfileSkills(catalog, taolu, nil, wanted)
	if err != nil {
		return nil, nil, 0, err
	}
	return taolu, skills, wanted, nil
}

// gmSkillLearnResult 一次 learn 的结果（回执与存档判定用）。
type gmSkillLearnResult struct {
	lines       []string // 每招一行：新学 / 改层 / 已是 / 没学；形态行各一行（新学 / 改层 / 没补成），没跟到主招这一层的另起一行点名
	learned     int      // 新学的主招
	raised      int      // 已学且改了层的
	kept        int      // 已学且层没变的
	forms       int      // 随主招新学的形态行
	formsRaised int      // 已学、跟着主招改了层的形态行
	skipped     int      // 没学成的（View40 行已满 / 行帧编码失败）
	changed     bool
}

// gmSkillLearnApply 把一套套路落到在线玩家的档上并逐招下发。调用方在事件循环上、不持锁。
func (s *Server) gmSkillLearnApply(pl *Player, skills []botProfileSkill, wanted int) gmSkillLearnResult {
	st := &pl.roleState
	catalog := s.skillCatalog()
	res := gmSkillLearnResult{lines: make([]string, 0, len(skills))}
	// 已学且这次要改层的招：主修炼位可能是其中之一，开改之前先定下来。
	willChange := map[string]bool{}
	for _, sk := range skills {
		if index := skillIndexOf(st, sk.id); index >= 0 && facultySkillLevel(st.Skills[index]) != sk.level {
			willChange[sk.id] = true
		}
	}
	if st.FacultyState == facultyStateConvert && willChange[st.FacultyName] {
		// 主修炼位上的招式要改层：先停修（升级即停修）。帧序照选招式拍——状态帧 → 退
		// 演武姿态 → m191 13/23，排在行帧之前；不弹「继续修炼 / 更换武功」窗。
		wasAct := st.FacultyStyle == facultyStyleAct
		facultyStop(st)
		s.sendFacultyState(pl)
		if wasAct {
			s.facultyPose(pl, false)
		}
		s.sendFacultyReset(pl)
	}
	for _, sk := range skills {
		label := gmNamedLabel(sk.name, sk.id)
		// 要的层数高过这一招的可修炼满层：按满层学，行尾注明。
		clamped := ""
		if wanted > sk.level {
			clamped = fmt.Sprintf("（满层 %d）", sk.cap)
		}
		forms := skillVariantsOf(catalog, sk.id)
		if index := skillIndexOf(st, sk.id); index >= 0 {
			row := &st.Skills[index]
			if willChange[sk.id] {
				old := facultySkillLevel(*row)
				s.gmSkillSetLevel(pl, index, sk.level)
				res.lines = append(res.lines, fmt.Sprintf("改层 %s L%d→%d/M%d%s", label, old, sk.level, s.facultySkillMaxLevel(*row), clamped))
				res.raised++
			} else {
				res.lines = append(res.lines, fmt.Sprintf("已是 %s L%d/M%d%s", label, facultySkillLevel(*row), s.facultySkillMaxLevel(*row), clamped))
				res.kept++
			}
			// 已学的招：形态行改到主招这一层，没学的补上；上限跟着主招（老行没记上限的按目录
			// 满层——形态行落成显式值）。
			s.gmSkillLearnForms(pl, &res, sk, forms, s.facultySkillMaxLevel(*row))
			continue
		}
		// 新学：主招与它没学的形态行都要排得进 View40 的玩家行段——再往后 785.. 是风物志
		// 卡牌技能预留段（entergen.CardSkillViewBase）。
		unlearned := 0
		for _, form := range forms {
			if skillIndexOf(st, form.ID) < 0 {
				unlearned++
			}
		}
		if len(st.Skills)+1+unlearned > entergen.CardSkillViewBase-1 {
			res.lines = append(res.lines, "没学 "+label+"（View40 行已满）")
			res.skipped++
			continue
		}
		def, err := catalog.Definition(sk.id, 1)
		if err != nil {
			res.lines = append(res.lines, "没学 "+label+"（不在技能目录）")
			res.skipped++
			continue
		}
		row := rolestate.StarterSkill{ConfigID: def.ID, StaticData: def.StaticData, ItemType: def.ItemType,
			Level: sk.level, MaxLevel: sk.cap, PauseTime: float64(def.PauseTimeMS)}
		index := len(st.Skills)
		// 行帧编不出来的不落档（triggerSkillLearn 同规则）。
		if _, err := entergen.SkillRowFrame(pl.roleState, index, row); err != nil {
			s.trace("gm skill: 技能行帧编码失败 %s: %v", sk.id, err)
			res.lines = append(res.lines, "没学 "+label+"（行帧编码失败）")
			res.skipped++
			continue
		}
		st.Skills = append(st.Skills, row)
		s.sendSkillLearned(pl, index, row)
		res.lines = append(res.lines, fmt.Sprintf("新学 %s L%d/M%d%s", label, sk.level, sk.cap, clamped))
		res.learned++
		s.gmSkillLearnForms(pl, &res, sk, forms, sk.cap)
	}
	if res.raised+res.formsRaised > 0 {
		// 改了层的行：技能行参数差分（威力 / 冷却按新层重算；facultyLevelUpExtras 同款）。
		s.sendFrames(pl, s.skillParamDeltaFrames(pl))
		if willChange[st.FacultyName] {
			s.sendFacultyProgress(pl) // 进度面按新层重推（CurLevel / CurFillValue / TotalFillValue）
		}
	}
	res.changed = res.learned+res.raised+res.forms+res.formsRaised > 0
	return res
}

// gmSkillLearnForms 一招的形态行对到主招这次落定的层与上限：已学的改到 min(主招层, 形态行
// 逐级行数)——层变了发行级增量，上限低于主招上限的抬上来；没学的追加一行（紧跟在刚落的行
// 后面）＋学会簇。排不进玩家行段的点名没补成；逐级行数不够、没跟到主招这一层的点名。
func (s *Server) gmSkillLearnForms(pl *Player, res *gmSkillLearnResult, sk botProfileSkill, forms []skilldata.Definition, cap int) {
	st := &pl.roleState
	for _, form := range forms {
		to := min(sk.level, form.Levels)
		if index := skillIndexOf(st, form.ID); index >= 0 {
			if old := facultySkillLevel(st.Skills[index]); s.gmSkillSetLevel(pl, index, to) {
				res.lines = append(res.lines, fmt.Sprintf("形态 %s L%d→%d", form.ID, old, to))
				res.formsRaised++
			}
			s.skillRowRaise(pl, index, to, cap)
		} else if len(st.Skills) >= entergen.CardSkillViewBase-1 {
			res.lines = append(res.lines, "形态 "+form.ID+" 没补成（View40 行已满）")
		} else {
			row := formRow(form, cap)
			row.Level = to
			if _, err := entergen.SkillRowFrame(pl.roleState, len(st.Skills), row); err != nil {
				s.trace("gm skill: 形态行帧编码失败 %s: %v", form.ID, err)
				res.lines = append(res.lines, "形态 "+form.ID+" 没补成（行帧编码失败）")
				continue
			}
			index := len(st.Skills)
			st.Skills = append(st.Skills, row)
			s.sendSkillLearned(pl, index, row)
			res.lines = append(res.lines, fmt.Sprintf("新学形态 %s L%d/M%d", form.ID, to, cap))
			res.forms++
		}
		if to < sk.level {
			res.lines = append(res.lines, fmt.Sprintf("形态 %s 逐级只有 %d 行：停在 L%d", form.ID, form.Levels, to))
		}
	}
}

// gmSkillSetLevel 已学招式的层设成 level：层变了才动——进度归零、修炼上限低于新层的抬到
// 新层（MaxLevel 行级增量，先发行帧；老行没记上限的按目录满层，夹过的层超不出它，不
// 写），再发行级增量。返回层是否变了。
func (s *Server) gmSkillSetLevel(pl *Player, index, level int) bool {
	row := &pl.roleState.Skills[index]
	if facultySkillLevel(*row) == level {
		return false
	}
	before := *row
	row.Level, row.Fill = level, 0
	if row.MaxLevel > 0 && row.MaxLevel < level {
		row.MaxLevel = level
		if frame, err := skillMaxLevelFrame(index+1, level); err != nil {
			s.trace("gm skill: %s 上限帧编码失败: %v", row.ConfigID, err)
		} else {
			s.sendToClient(pl, frame)
		}
	}
	s.sendFacultySkillLevelUp(pl, index, before)
	return true
}

// gmNamedLabel 回执里一个名字的写法：显示名（configID / 键）；字表缺席、或显示名就是键的
// 只写键。
func gmNamedLabel(name, id string) string {
	if name == "" || name == id {
		return id
	}
	return name + "（" + id + "）"
}

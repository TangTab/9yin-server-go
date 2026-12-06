package fssoloworld

// skillmax.go 可修炼满层（配置）与轻功实例的修炼上限。
//
// 招式「最高能修炼到多少级」是配置：share/faculty/wuxuelevelinfo.ini 该招式一节的行数＋1。
// 曲线只列「还能升的层」（r=层,本层所需,速度）——满层那一行没有，所以满层＝行数＋1。
// 三族同一口径：内功 目录 36＝曲线 35＋1（301 门）、轻功 静态 5＝曲线 4＋1、招式 书的
// 最高上限＝曲线行数＋1（1,855 个目标）。官服大号 View40 行（tmp/m5check/v40）的
// MaxLevel 最高 13＝曲线 12＋1（22 行）、其次 12＝曲线 11＋1，没有一行到 20——目录
// 逐级行数（skill_static Min..MaxVarPropNo，一般 20）只是静态表预留行，不是可修炼层数。
//
// 落点（招式）：学书时书的上限夹到它、声明不了上限的书回落它（itemuse.go planLearnSkill）；
// 触发器授予（triggerext.go）；登录自愈把老档按目录逐级行数记下的 20 夹下来
// （skillMaxLoginPrepare）。没有曲线节的（NPC / 怪物招式）仍取目录逐级行数。
//
// 轻功实例的修炼上限记在存档 QingGongMaxLevel（页书逐页抬：通天步法 01 学会＝上限 1、
// 02 抬到 2…；官方顺序编码 condition.ini Type 3 QingGongContainer min=max=N-1）；没记＝
// 目录静态满层。View46 行 / 主修炼位上限 / QingGongContainer 门槛判定值都从这里取。

import (
	"github.com/lizhanyin/9yin-server-go/internal/itemdata"
	"github.com/lizhanyin/9yin-server-go/internal/qinggong"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// skillTrainMaxOf 招式的可修炼满层：wuxuelevelinfo.ini 行数＋1；没有节的取 fallback
// （目录逐级行数，至少 1）。
func (s *Server) skillTrainMaxOf(configID string, fallback int) int {
	if rows := s.neiGongCatalogOf().LevelRows(configID); rows > 0 {
		return rows + 1
	}
	return max(fallback, 1)
}

// skillMaxLoginPrepare 技能行修炼上限对齐配置（登录自愈，进场帧之前）：存档 MaxLevel
// 超过该招式可修炼满层的夹下来（老档按目录逐级行数记的 20）、没记的补满层；书抬上来
// 的上限（不超满层）不动。层已经超过满层的（GM 改过）上限跟着层走，不出「上限 < 层」。
// 技能目录缺席 / 招式不在目录的行不动。
func (s *Server) skillMaxLoginPrepare(pl *Player) {
	catalog := s.skillCatalog()
	if catalog == nil {
		return
	}
	st := &pl.roleState
	for i := range st.Skills {
		skill := &st.Skills[i]
		def, err := catalog.Definition(skill.ConfigID, 1)
		if err != nil {
			continue
		}
		maxLevel := s.skillTrainMaxOf(skill.ConfigID, def.Levels)
		if skill.Level > maxLevel {
			maxLevel = skill.Level
		}
		if skill.MaxLevel <= 0 || skill.MaxLevel > maxLevel {
			skill.MaxLevel = maxLevel
		}
	}
}

// qingGongMaxLevel 存档上限与目录静态满层取小：存档记了正数且低于静态满层才是页书
// 抬到的上限，其余一律静态满层（没记、老档、GM / 非页书学会的、静态表缩过的）。
func qingGongMaxLevel(stored, static int32) int32 {
	if stored > 0 && stored < static {
		return stored
	}
	return static
}

// qingGongMaxOf 轻功实例的修炼上限（int32；没学 / 目录缺席时是静态口径）：目录里有这个
// 实例＝存档上限夹到静态满层（qingGongMaxLevel）；目录里没有的取存档值（可能 0——
// 调用方按「上限无从解析」处置）。
func qingGongMaxOf(st *rolestate.RoleState, id string) int32 {
	stored := st.QingGongMaxLevel[id]
	if skill, ok := qingGongCatalogSet.Skill(id); ok {
		return qingGongMaxLevel(stored, skill.MaxLevel)
	}
	return stored
}

// qingGongLearn 轻功实例书的一个生效目标（预检产物）：学会这个实例，修炼上限落 cap。
type qingGongLearn struct {
	configID string
	cap      int // 本次落定的修炼上限（0＝声明不了上限：行按目录静态满层）
}

// planQingGongBook 轻功实例书目标预检（planLearnSkill 的实例分支）。已学：书把修炼上限
// 抬得更高才生效（页序 / 门槛同招式，bookTargetCap；抬上限记进 qingGongTicks）；未学：
// 学会、上限＝书的生效上限（夹到目录静态满层）。门槛不过 / 不按序 / 不抬上限 → 不生效，
// 门槛文案键带回 plan.deny（受理处回 m1[1, Desc]）。目录里没有的实例（门派一遍学会的
// 轻功，页索引没收）已学再用不生效；未学照旧学会（行只有 ConfigID）。
func (s *Server) planQingGongBook(pl *Player, def *itemdata.Definition, id string, plan *itemUsePlan) {
	st := &pl.roleState
	var skill qinggong.Skill
	inCatalog := false
	if set := s.qingGongCatalogOf(); set != nil {
		skill, inCatalog = set.Skill(id)
	}
	learned := qgLearned(st, id)
	if learned && !inCatalog {
		return
	}
	current := 0
	if learned {
		current = int(qingGongMaxOf(st, id))
	}
	cap, deny, ok := s.bookTargetCap(pl, def, id, int(skill.MaxLevel), current)
	if !ok {
		if plan.deny == "" {
			plan.deny = deny
		}
		return
	}
	if !learned {
		plan.qinggong = append(plan.qinggong, qingGongLearn{configID: id, cap: cap})
		return
	}
	if cap <= 0 {
		return
	}
	for i, have := range st.QingGongSkills {
		if have == id {
			plan.qgTicks = append(plan.qgTicks, skillRaise{index: i, configID: id, cap: cap})
			return
		}
	}
}

// setQingGongMax 记轻功实例的修炼上限（存档）。
func setQingGongMax(st *rolestate.RoleState, id string, maxLevel int32) {
	if st.QingGongMaxLevel == nil {
		st.QingGongMaxLevel = map[string]int32{}
	}
	st.QingGongMaxLevel[id] = maxLevel
}

// recordQingGongBookCap 轻功实例页书学会时把书落定的修炼上限记档（夹到目录静态满层）。
// cap≤0（声明不了上限）或目录里没有这个实例（旧行形只有 ConfigID）不记——行按静态口径。
func (s *Server) recordQingGongBookCap(st *rolestate.RoleState, id string, cap int) {
	if cap <= 0 {
		return
	}
	if skill, ok := qingGongCatalogSet.Skill(id); ok {
		setQingGongMax(st, id, qingGongMaxLevel(int32(cap), skill.MaxLevel))
	}
}

package fssoloworld

// gmqinggong.go 大轻功 GM 面（设计书 §十一）：
//
//	gm qinggong <who> learn <id>|all   学会（落 QingGongSkills / QingGongLevel；帧与道具
//	                                  书同学会路径——View46 追加行、被动追加
//	                                  ActiveQGSkillRec 行、第一个高阶补 QingGongRec 六行）
//	gm qinggong <who> active <id>      激活（同 217 子令 1）
//	gm qinggong <who> forget <id>      遗忘（同 217 子令 7）
//	gm qinggong <who> cap <id> <n>     把已学实例的修炼上限设成 n（页书逐页抬的那个值；改之前
//	                                  学会的实例存档没记上限、按静态满层——用它补）
//	gm qinggong <who> info             读数：已学 / 层 / 上限 / 激活 / 两池 / 链状态
//	gm yufeng <who> on|off             御风两段流起跑 / 清御风

import (
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

// gmQingGongCommand gm qinggong <who> <learn|active|forget|cap|info> …。
func (s *Server) gmQingGongCommand(nc net.Conn, pl *Player, who string, fields []string) {
	if s.qingGongCatalogOf() == nil {
		fmt.Fprint(nc, ">gm qinggong: 大轻功目录缺席（数据根缺 share/skill/qinggong）\r")
		return
	}
	if len(fields) < 3 {
		fmt.Fprint(nc, ">usage: gm qinggong <who> <learn <id>|all | active <id> | forget <id> | cap <id> <n> | info>\r")
		return
	}
	st := &pl.roleState
	switch fields[2] {
	case "learn":
		if len(fields) < 4 {
			fmt.Fprint(nc, ">usage: gm qinggong <who> learn <id>|all\r")
			return
		}
		var ids []string
		if fields[3] == "all" {
			for _, skill := range qingGongCatalogSet.Skills.All() {
				ids = append(ids, skill.ID)
			}
		} else {
			if _, ok := qingGongCatalogSet.Skill(fields[3]); !ok {
				fmt.Fprintf(nc, ">gm qinggong: %s 不在目录\r", fields[3])
				return
			}
			ids = []string{fields[3]}
		}
		added, sent := 0, 0
		for _, id := range ids {
			skill, ok := qingGongCatalogSet.Skill(id)
			if !ok {
				continue
			}
			frames := s.qgLearnSkill(pl, id, skill, true)
			if len(frames) == 0 {
				continue // 已学（qgLearnSkill 对已学实例零帧）
			}
			added++
			sent += len(frames)
			s.sendFrames(pl, frames)
		}
		if added == 0 {
			fmt.Fprintf(nc, ">gm qinggong %s: 已全部在学\r", who)
			return
		}
		s.sendRoleSave(pl)
		fmt.Fprintf(nc, ">gm qinggong %s: 学会 %d 项（下发 %d 帧：View46 行 / ActiveQGSkillRec 行 / QingGongRec 补行）\r",
			who, added, sent)
	case "active":
		if len(fields) < 4 {
			fmt.Fprint(nc, ">usage: gm qinggong <who> active <id>\r")
			return
		}
		if !qgLearned(st, fields[3]) {
			fmt.Fprintf(nc, ">gm qinggong: %s 未学（先 learn）\r", fields[3])
			return
		}
		s.qgHandleActiveOp(pl, qgOpActivate, fields[3])
		fmt.Fprintf(nc, ">gm qinggong %s: active %s → %s\r", who, fields[3], st.QingGongActive)
	case "forget":
		if len(fields) < 4 {
			fmt.Fprint(nc, ">usage: gm qinggong <who> forget <id>\r")
			return
		}
		s.qgHandleActiveOp(pl, qgOpForget, fields[3])
		fmt.Fprintf(nc, ">gm qinggong %s: forget %s（只能忘 qgdefine CanDelete=1 的条目）\r", who, fields[3])
	case "cap":
		// 修炼上限落档（QingGongMaxLevel，页书逐页抬的同一个值）＋ [View46,行] MaxLevel 行级增量。
		if len(fields) < 5 {
			fmt.Fprint(nc, ">usage: gm qinggong <who> cap <id> <n>\r")
			return
		}
		id := fields[3]
		n, err := strconv.Atoi(fields[4])
		skill, inCatalog := qingGongCatalogSet.Skill(id)
		if err != nil || !inCatalog || !qgLearned(st, id) || n < 1 || n > int(skill.MaxLevel) {
			fmt.Fprintf(nc, ">gm qinggong: %s 须是已学的目录实例，上限 1–%d\r", id, skill.MaxLevel)
			return
		}
		index, level := -1, qgSkillLevelOf(st, id)
		for i, have := range st.QingGongSkills {
			if have == id {
				index = i
				break
			}
		}
		if n < int(level) {
			fmt.Fprintf(nc, ">gm qinggong: %s 已是 %d 层，上限不能低于层（先 gm qinggong info 读数）\r", id, level)
			return
		}
		setQingGongMax(st, id, int32(n))
		if frame, err := entergen.QingGongMaxLevelFrame(index+1, int32(n)); err != nil {
			fmt.Fprintf(nc, ">gm qinggong %s: 上限帧编码失败: %v\r", who, err)
			return
		} else {
			s.sendFrames(pl, [][]byte{frame})
		}
		s.sendRoleSave(pl)
		fmt.Fprintf(nc, ">gm qinggong %s: cap %s → %d\r", who, id, n)
	case "info":
		link := qgLinkOf(pl)
		pl.combat.mu.Lock()
		pool, gj := pl.combat.qinggong, pl.combat.qinggongGJ
		pl.combat.mu.Unlock()
		var learned []string
		for _, id := range st.QingGongSkills {
			if level := qgSkillLevelOf(st, id); level > 0 {
				learned = append(learned, fmt.Sprintf("%s:L%d/M%d", id, level, qingGongMaxOf(st, id)))
			} else {
				learned = append(learned, id)
			}
		}
		active := st.QingGongActive
		if active == "" {
			active = "(未激活)"
		}
		fmt.Fprintf(nc, ">gm qinggong %s: 已学 %d 项 %s\r", who, len(learned), strings.Join(learned, " "))
		fmt.Fprintf(nc, ">激活=%s 高阶池=%d/%d 普通池=%d/150 链=curType:%d stage:%d rush:%s\r",
			active, gj, s.qgGJMax(st), pool, link.curType, link.stage, link.rushName)
	default:
		fmt.Fprintf(nc, ">gm qinggong: unknown sub %q\r", fields[2])
	}
}

// gmYufengCommand gm yufeng <who> <on|off>。
func (s *Server) gmYufengCommand(nc net.Conn, pl *Player, who string, fields []string) {
	if len(fields) < 3 || (fields[2] != "on" && fields[2] != "off") {
		fmt.Fprint(nc, ">usage: gm yufeng <who> <on|off>（on=走道具两段流：读条→蓄力开始；完成仍要客户端 249）\r")
		return
	}
	if fields[2] == "on" {
		s.gmYufengOn(pl)
		fmt.Fprintf(nc, ">gm yufeng %s: 读条 2s → 蓄力开始（等 249）\r", who)
		return
	}
	s.yufengEnd(pl, buffRideYufeng)
	fmt.Fprintf(nc, ">gm yufeng %s: 御风结束（真身删帧＋RideWindState=0＋3s 急降宽限）\r", who)
}

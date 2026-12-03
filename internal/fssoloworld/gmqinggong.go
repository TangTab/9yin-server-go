package fssoloworld

// gmqinggong.go 大轻功 GM 面（设计书 §十一）：
//
//	gm qinggong <who> learn <id>|all   学会（落 QingGongSkills / QingGongLevel，
//	                                  补 QingGongRec 六行，重推 View46 与
//	                                  ActiveQGSkillRec 整块）
//	gm qinggong <who> active <id>      激活（同 217 子令 1）
//	gm qinggong <who> forget <id>      遗忘（同 217 子令 7）
//	gm qinggong <who> info             读数：已学 / 层 / 激活 / 两池 / 链状态
//	gm yufeng <who> on|off             御风两段流起跑 / 清御风

import (
	"fmt"
	"net"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/qinggong"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// gmQingGongCommand gm qinggong <who> <learn|active|forget|info> …。
func (s *Server) gmQingGongCommand(nc net.Conn, pl *Player, who string, fields []string) {
	if s.qingGongCatalogOf() == nil {
		fmt.Fprint(nc, ">gm qinggong: 大轻功目录缺席（数据根缺 share/skill/qinggong）\r")
		return
	}
	if len(fields) < 3 {
		fmt.Fprint(nc, ">usage: gm qinggong <who> <learn <id>|all|active <id>|forget <id>|info>\r")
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
		added, firstHigh := 0, false
		for _, id := range ids {
			known := false
			for _, have := range st.QingGongSkills {
				if have == id {
					known = true
					break
				}
			}
			if known {
				continue
			}
			st.QingGongSkills = append(st.QingGongSkills, id)
			if skill, ok := qingGongCatalogSet.Skill(id); ok {
				if st.QingGongLevel == nil {
					st.QingGongLevel = map[string]int32{}
				}
				st.QingGongLevel[id] = skill.Level
				if skill.QingGongName == qinggong.HighCategoryID && !qingGongHighLearnedBefore(st, id) {
					// 学会第一个大轻功：QingGongRec 补六行（当刻一次性）。
					s.pushQingGongHighRecords(pl)
					firstHigh = true
				}
			}
			added++
		}
		if added == 0 {
			fmt.Fprintf(nc, ">gm qinggong %s: 已全部在学\r", who)
			return
		}
		s.repushQingGongViews(pl)
		s.sendRoleSave(pl)
		fmt.Fprintf(nc, ">gm qinggong %s: 学会 %d 项（高阶六行=%t；View46+ActiveQGSkillRec 已重推）\r",
			who, added, firstHigh)
	case "active":
		if len(fields) < 4 {
			fmt.Fprint(nc, ">usage: gm qinggong <who> active <id>\r")
			return
		}
		learned := false
		for _, have := range st.QingGongSkills {
			if have == fields[3] {
				learned = true
				break
			}
		}
		if !learned {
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
	case "info":
		link := qgLinkOf(pl)
		pl.combat.mu.Lock()
		pool, gj := pl.combat.qinggong, pl.combat.qinggongGJ
		pl.combat.mu.Unlock()
		var learned []string
		for _, id := range st.QingGongSkills {
			if level := qgSkillLevelOf(st, id); level > 0 {
				learned = append(learned, fmt.Sprintf("%s:L%d", id, level))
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

// qingGongHighLearnedBefore 除 exclude 外是否已学任一高阶（学会当刻判定用）。
func qingGongHighLearnedBefore(st *rolestate.RoleState, exclude string) bool {
	for _, id := range st.QingGongSkills {
		if id == exclude {
			continue
		}
		if skill, ok := qingGongCatalogSet.Skill(id); ok && skill.QingGongName == qinggong.HighCategoryID {
			return true
		}
	}
	return false
}

// repushQingGongViews 活对象上重建 View46（CreateView 自带重建）与
// ActiveQGSkillRec 整块（先倒序清 7 行再建——0x11 的行号是插入位，不清会翻倍）。
func (s *Server) repushQingGongViews(pl *Player) {
	frames, err := entergen.QingGongViewFrames(pl.roleState)
	if err == nil {
		s.sendFrames(pl, frames)
	}
	ident := pl.wireIdent()
	record := clientdata.MustRecordIndexByName("ActiveQGSkillRec")
	for _, frame := range entergen.RecordClearFrames(ident.objectID, ident.ownerID, record, 7) {
		s.sendToClient(pl, frame)
	}
	s.pushQingGongActiveRec(pl)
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

package fssoloworld

// gmskill.go 招式的 GM 面：修炼上限（页 / 篇书逐页抬的同一个值——存档行上的
// MaxLevel；itemuse.go 的 skillTicks 同款落点）与整套学套路：
//
//	gm skill <who> list                读数：行号（= View40 行）/ 招式 / 层 / 上限
//	gm skill <who> cap <configID> <n>  把已学招式的修炼上限设成 n（1–999 任意值，
//	                                  不夹目录曲线满层——书超满层维持夹，GM 例外；
//	                                  上限不能低于当前层）
//	gm skill <who> learn <套路> [层]   整套学会一套套路（AI 玩家的套路预设，按键 / 显示名
//	                                  选）；层空 / max＝各招满层，数字＝每招学到
//	                                  min(数字, 该招可修炼满层)；已学的改层、没学的新学
//	                                  （gmSkillLearn）
//
// cap 只推 [View40,行] MaxLevel 行级增量（页 / 篇书抬上限同帧形，skillrows.go
// skillMaxLevelFrame），层与进度不动，随后落档。

import (
	"fmt"
	"net"
	"strconv"
)

// gmSkillCommand gm skill <who> <list|cap <configID> <n>|learn <套路> [层]> …。
func (s *Server) gmSkillCommand(nc net.Conn, pl *Player, who string, fields []string) {
	if len(fields) < 3 {
		fmt.Fprint(nc, ">usage: gm skill <who> <list | cap <configID> <n 1-999> | learn <套路> [层数|max]>\r")
		return
	}
	st := &pl.roleState
	switch fields[2] {
	case "list":
		fmt.Fprintf(nc, ">gm skill %s: 已学 %d 招式（行号 = View40 行；L=层 M=上限，老行没记＝曲线满层）\r", who, len(st.Skills))
		for i, skill := range st.Skills {
			if skill.ConfigID == "" {
				continue
			}
			fmt.Fprintf(nc, "> [%d] %s L%d/M%d\r", i+1, skill.ConfigID, facultySkillLevel(skill), s.facultySkillMaxLevel(skill))
		}
	case "cap":
		if len(fields) < 5 {
			fmt.Fprint(nc, ">usage: gm skill <who> cap <configID> <n 1-999>\r")
			return
		}
		id := fields[3]
		n, err := strconv.Atoi(fields[4])
		index := facultySkillIndex(st, id)
		if err != nil || index < 0 || n < 1 || n > 999 {
			fmt.Fprint(nc, ">gm skill: cap 须是已学招式 configID，上限 1–999（gm skill <who> list 读已学清单）\r")
			return
		}
		if level := facultySkillLevel(st.Skills[index]); n < level {
			fmt.Fprintf(nc, ">gm skill: %s 已是 %d 层，上限不能低于层（先 gm skill <who> list 读数）\r", id, level)
			return
		}
		st.Skills[index].MaxLevel = n
		if frame, err := skillMaxLevelFrame(index+1, n); err != nil {
			fmt.Fprintf(nc, ">gm skill %s: 上限帧编码失败: %v\r", who, err)
			return
		} else {
			s.sendFrames(pl, [][]byte{frame})
		}
		s.sendRoleSave(pl)
		fmt.Fprintf(nc, ">gm skill %s: cap %s → %d（[View40,行%d] MaxLevel，已存档）\r", who, id, n, index+1)
	case "learn":
		if len(fields) < 4 {
			fmt.Fprint(nc, ">usage: gm skill <who> learn <套路键|套路名|random> [层数|max]\r")
			return
		}
		// 整套学套路（在线玩家；gmskilllearn.go）。
		s.gmSkillLearn(nc, pl, who, fields[3], fields[4:])
	default:
		fmt.Fprintf(nc, ">gm skill: unknown sub %q\r", fields[2])
	}
}

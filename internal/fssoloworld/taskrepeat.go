package fssoloworld

// taskrepeat.go 重复任务与任务时限（主表 RepeatType / RepeatPeriod / CountDayLimit、
// TimeLimitLength / TimeLimitClear / ClearDayHour）。
//
// 重复   已交的任务能不能再接：可重复（RepeatType≠0，且写了周期或每日次数上限；周期
//        0 的轮间不等——taskdata 的 Repeatable）、上一轮已到（上次接起 n 天 / n 小时
//        一轮——类型 3 字典没有说明，按 1 处理）、当日次数没满
//        （CountDayLimit，05:00 翻日）。再接时记一轮，之后与首次接取同一套流程；没有
//        轮次记录的（功能上线前交的）按已到算。放出（主窗接取行、头顶标记、gm task
//        offerable）与受理（npcTaskAcceptFrames）判的是同一道。
//
//        完成位缺省不清：① 官服完成位图只增不减——2026-12-12 扫过手里 32 份官服抓包的
//        解码档：登录重放 1,677 行、局内逐格写 56 次、置位 325 个，清位 0 次；② 真表有
//        76 条一次性任务把可重复任务列在前置里（叛师链 45502 ← 45501 等），清位会让它们
//        在日常重做期间被前置闸关掉，身份线里「已完成任务 X」的条件也跟着变；③ 客户端
//        对已接任务读的是已接行状态（fxgamelogic GetTaskStatus：先查 Task_Accepted 行，
//        没有行才看完成位），不清位不影响在做任务的显示。要试「再接即清位」开
//        NINEYIN_TASK_REPEAT_CLEARBIT。
// 时限   接取时记到期时刻（TaskTrack.Deadline）：TimeLimitLength 分钟；TimeLimitClear=1
//        的不按接起计时，到 ClearDayHour 点整（今天已过就是明天）。客户端表
//        TaskTimeLimitRec 一行一个在做的限时任务：接取在簇首加行、簇尾开倒计时窗
//        （m143），提交 / 放弃最先删行，登录按同一序重放（entergen tasktimelimit.go）。
//        帧序照官服引导抓包（1343 #4435/#4465/#5622、1346 #8389/#8416/#12526）。到点由
//        任务生命周期扫（taskLifeTick）按失败收尾：删目标行与已接行、删时限行、提示
//        「任务失败」、脚本 on_task_failed；完成位不动（没交过，之后还能再接）。离线
//        期间到点的在登录挂点（进场帧生成之前）直接收掉，只改档、不重放
//        （taskExpireLoginPrepare）。
//
// 开关   NINEYIN_TASK_REPEAT=off          已交的一律不能再接（回到功能上线前的口径）
//        NINEYIN_TASK_TIMELIMIT=off       不记时限、到点不收尾（已记的到期时刻留着不碰）
//        NINEYIN_TASK_REPEAT_CLEARBIT=on  再接时清完成位（缺省不清，见上）
//        前两块缺省都开。时限的帧序照官服引导抓包；重复任务官服抓包里没有样本，
//        真机对拍出问题可以关。

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
	"github.com/lizhanyin/9yin-server-go/internal/taskdata"
)

func taskRepeatEnabled() bool {
	return !strings.EqualFold(strings.TrimSpace(os.Getenv("NINEYIN_TASK_REPEAT")), "off")
}

func taskTimeLimitEnabled() bool {
	return !strings.EqualFold(strings.TrimSpace(os.Getenv("NINEYIN_TASK_TIMELIMIT")), "off")
}

// taskRepeatClearBit 再接可重复任务时清不清完成位（NINEYIN_TASK_REPEAT_CLEARBIT=on）。
// 缺省不清，缘由见文件头。
func taskRepeatClearBit() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("NINEYIN_TASK_REPEAT_CLEARBIT")), "on")
}

// taskDayLimitUnlimited CountDayLimit 到这个数就等于不限（字段注释「999 一类等于不限」）。
var taskDayLimitUnlimited = rule.Int("Task", "DayLimitUnlimited", "Value", 999, "每日次数「不限制」的占位值")

// taskRepeatPeriod 一轮的时长：类型 2 按小时，其余（1、3）按天。
func taskRepeatPeriod(task taskdata.Task) time.Duration {
	unit := 24 * float64(time.Hour)
	if task.RepeatType == 2 {
		unit = float64(time.Hour)
	}
	return time.Duration(task.RepeatPeriod * unit)
}

// taskDayLimit 每日接取次数上限（0＝不限）。
func taskDayLimit(task taskdata.Task) int {
	if task.DayLimit <= 0 || task.DayLimit >= taskDayLimitUnlimited {
		return 0
	}
	return task.DayLimit
}

// npcTaskRepeatOpen 已交的可重复任务此刻能不能再接（开关、轮次到了、当日次数没满）。
// 不是可重复任务的给 false。
func (s *Server) npcTaskRepeatOpen(pl *Player, task taskdata.Task, now time.Time) bool {
	if !taskRepeatEnabled() || !task.Repeatable() {
		return false
	}
	round, has := pl.roleState.TaskRoundOf(uint32(task.ID))
	if has && now.Unix() < round.Accepted+int64(taskRepeatPeriod(task)/time.Second) {
		return false
	}
	if limit := taskDayLimit(task); limit > 0 && round.DayKey == cloneDayKey(now) && round.DayCount >= limit {
		return false
	}
	return true
}

// npcTaskDone 已交且此刻不能再接——主窗接取行、头顶标记、gm task offerable 都看它。
func (s *Server) npcTaskDone(pl *Player, task taskdata.Task) bool {
	return pl.taskCompletedContains(uint32(task.ID)) && !s.npcTaskRepeatOpen(pl, task, combatNow())
}

// npcTaskRoundStart 接取可重复任务：记一轮（接起时刻、当日次数 +1）。调用方持 taskMu。
func npcTaskRoundStart(pl *Player, task taskdata.Task, now time.Time) {
	if !task.Repeatable() {
		return
	}
	id := uint32(task.ID)
	round, _ := pl.roleState.TaskRoundOf(id)
	if day := cloneDayKey(now); round.DayKey != day {
		round.DayKey, round.DayCount = day, 0
	}
	round.Accepted, round.DayCount = now.Unix(), round.DayCount+1
	pl.roleState.SetTaskRound(id, round)
}

// npcTaskDeadline 接取任务的到期时刻（unix 秒；0＝不限时）。主表 TimeLimitLength 分钟；
// TimeLimitClear=1 的不按接起计时——到 ClearDayHour 点整。
func npcTaskDeadline(task taskdata.Task, now time.Time) int64 {
	if !taskTimeLimitEnabled() {
		return 0
	}
	if task.TimeLimitClear == 1 && task.ClearDayHour >= 0 {
		next := time.Date(now.Year(), now.Month(), now.Day(), task.ClearDayHour, 0, 0, 0, now.Location())
		if !next.After(now) {
			next = next.AddDate(0, 0, 1)
		}
		return next.Unix()
	}
	if task.TimeLimit <= 0 {
		return 0
	}
	return now.Unix() + int64(task.TimeLimit)*60
}

// npcTaskTimeLimitRow 任务在客户端时限表里的行号（-1＝不限时 / 没在做）。序同登录重放
// （entergen TaskTimeLimitEntries：按接起时刻升序，同刻按任务号）；接取加行也按这个
// 行号加（客户端按下标插行），运行期表序才与登录重放一致。
func npcTaskTimeLimitRow(pl *Player, taskID uint32) int {
	for i, entry := range entergen.TaskTimeLimitEntries(&pl.roleState) {
		if entry.TaskID == taskID {
			return i
		}
	}
	return -1
}

// npcTaskTimeLimitRowFrame 限时任务的时限表加行（调用方已记下到期时刻）。
func npcTaskTimeLimitRowFrame(pl *Player, objectID, ownerID uint32, taskID uint32) ([]byte, error) {
	row := npcTaskTimeLimitRow(pl, taskID)
	track := pl.roleState.TaskTrackOf(taskID)
	entry := entergen.TaskTimeLimitEntry{TaskID: taskID, Begin: track.Time, End: track.Deadline}
	return entergen.TaskTimeLimitRowFrame(objectID, ownerID, uint16(row), entry)
}

// npcTaskExpire 到点的限时任务按失败收尾（调用方持 taskMu）：删目标行与已接行、删时限行
// （npcTaskDropFrames）、脚本 on_task_failed、提示「任务失败」、刷标记。返回收尾了几条。
func (s *Server) npcTaskExpire(pl *Player, now time.Time) int {
	if !taskTimeLimitEnabled() {
		return 0
	}
	var expired []uint32
	for _, track := range pl.roleState.TaskTracks {
		if track.Deadline > 0 && track.Deadline <= now.Unix() {
			expired = append(expired, track.TaskID)
		}
	}
	if len(expired) == 0 {
		return 0
	}
	catalog := s.npcTaskCatalogOf()
	out := s.taskFrameSink(pl)
	dropped := 0
	for _, tid := range expired {
		task, _ := catalog.TaskByID(int(tid))
		if !npcTaskDropFrames(pl, catalog, out, tid) {
			pl.roleState.RemoveTaskTrack(tid) // 不在已接表里的孤儿进度行：顺手清掉，免得每轮都撞上
			continue
		}
		dropped++
		s.taskLuaFailed(pl, task) // 脚本 on_task_failed（tasklua.go）
		s.trace("npc task: %d（%s）到期，按失败收尾 client=%d", tid, taskdata.StripRichText(task.Title), pl.Conn1)
	}
	if dropped == 0 {
		return 0
	}
	out.add(entergen.TaskFailedNoticeFrame())
	s.npcTaskMarkFrames(pl, out)
	s.sendTaskFrames(pl, out)
	s.sendRoleSave(pl)
	s.condChanged(pl, condSrcRec("Task_Accepted")) // 身份线里看「任务 X 在不在做」的条件
	return dropped
}

// taskExpireLoginPrepare 登录挂点（storeLoadEnter，进场帧生成之前）：离线期间到点的
// 限时任务直接收掉——只改档、不发帧。表还没重放，不重放它就没有那一行，免得登录先
// 出一窗倒计时、等下一轮定时扫（最多一分钟）才收；口径同过期的坐骑行（下发前删掉）。
// 不跑脚本 on_task_failed（在线到点的收尾才跑；官服任务脚本里定义它的只有个位数）。
// 返回收了几条。
func taskExpireLoginPrepare(state *rolestate.RoleState, now time.Time) int {
	if !taskTimeLimitEnabled() {
		return 0
	}
	expired := map[uint32]bool{}
	for _, track := range state.TaskTracks {
		if track.Deadline > 0 && track.Deadline <= now.Unix() {
			expired[track.TaskID] = true
		}
	}
	if len(expired) == 0 {
		return 0
	}
	state.TaskAccepted = slices.DeleteFunc(state.TaskAccepted, func(id uint32) bool { return expired[id] })
	kept := state.TaskTracks[:0:0]
	for _, track := range state.TaskTracks {
		if !expired[track.TaskID] {
			kept = append(kept, track)
		}
	}
	state.TaskTracks = kept
	return len(expired)
}

// gmTaskRepeatLine gm 读数：一条可重复任务的轮次与当日次数。
func (s *Server) gmTaskRepeatLine(pl *Player, task taskdata.Task, now time.Time) string {
	line := fmt.Sprintf("重复任务：一轮 %s", taskRepeatPeriod(task))
	if limit := taskDayLimit(task); limit > 0 {
		line += fmt.Sprintf("、每日 %d 次", limit)
	} else {
		line += "、每日不限次"
	}
	round, has := pl.roleState.TaskRoundOf(uint32(task.ID))
	last := time.Unix(round.Accepted, 0).Format(time.DateTime)
	switch {
	case !has:
		return line + "；没接过"
	case s.npcTaskRepeatOpen(pl, task, now):
		return line + fmt.Sprintf("；上次接起 %s，此刻可再接（今日 %d 次）", last, round.DayCount)
	case now.Unix() < round.Accepted+int64(taskRepeatPeriod(task)/time.Second):
		next := time.Unix(round.Accepted+int64(taskRepeatPeriod(task)/time.Second), 0).Format(time.DateTime)
		return line + fmt.Sprintf("；上次接起 %s，下一轮 %s（今日 %d 次）", last, next, round.DayCount)
	}
	return line + fmt.Sprintf("；上次接起 %s，今日 %d 次已满，05:00 翻日", last, round.DayCount)
}

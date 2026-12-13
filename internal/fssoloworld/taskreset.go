package fssoloworld

// taskreset.go 引导战斗任务的重置（2026-12-13）：1341 / 1343 / 1345 / 1346 没打完就离开
//（真怪在场时下线）或限时到点，这一场按失败收掉；重登后到各任务自己的接取 NPC（赵子亟
// 的四个实例）重置——主窗出「重置任务[任务名]」行，点一下从头再接。
//
// 数据面：
//   文案  客户端 systeminfo.idres：Borninfo_1341/1343/1345/1346_filed＝「由于您身受重伤，
//         任务将重新开启，您可以去…处找赵子亟重置任务」。四处地点正是四个任务接取 NPC
//         的摆点（born_single_01 摆放表）：河滩（193，-116）＝funnpcborn003036 (194.5,
//         5.6, -114.6)、村口（128，-85）＝funnpcborn003032 (128.1, 12.0, -85.9)、村北
//         入口（26，-108）＝funnpcborn003037 (26.4, 22.0, -108.9)、村长家门口（-13，
//         -108）＝funnpcborn003038 (-12.7, 23.3, -107.8)。界面文案 interface.idres：
//         ui_reset_task＝「重置任务[{@0:task}]」。
//   菜单  form_talk_data.lua g_menu_id：task_uncomplete=700（接取 100、提交 200、进行中
//         500 同一张表）→ 行 funcid＝700×10⁶+任务号，行文本双键同其余任务行（首键
//         ui_reset_task、次键 title_<任务号>），点击照任务行回 op0x07 FuncID。
//
// 规则：
//   作废    真怪在场时下线（leaveWorld 存档之前）这一场按失败收掉，只改档不发帧——官服
//           退出之后赵子亟出的是重置行（用户实测），也就是退出即作废、不是接着打。怪还
//           没刷出来的（1341 的 522 等玩家到触发器里停下）不算开打，任务照留。限时到点
//           的收尾照旧（taskrepeat.go npcTaskExpire），收掉之后同样出重置行。
//   重置行  任务在重置表里、未接未交、前置闸放行、点的是任务自己的接取 NPC。这四个任务
//           都没有接取文案、是链式目标：平时随前序提交接入；作废之后原先由「链根首谈」
//           静默重接（autoAcceptChainStarts），现在改走重置行。NPC 头顶的可接标记跟着
//           重置行走（npcTaskMarkOf），别的赵子亟实例不出。
//   点击    从头再接：接取簇照常（目标行、时限行、提示、刷怪对账——taskrecord.go），主窗
//           重发。不播接取影像（1341 的 474 是头一回的剧情；对话里播也会被半秒后的 m8
//           关掉）。
//
// 客户端这边（反编译源 tmp/lua_dec，2026-11-15 那一版）：form_talk.lua 的 select_menu 对
// 任何一行都是 game_visual:SelectMenu(npc, funcid)——700 行照任务行回 op0x07 FuncID；
// on_addmenu 拿第二个键当格式化参数（ui_reset_task 的 {@0:task}）；700 域归任务区、图标是
// 「未完成」那张（get_photo_form_funcid）；task_msg 子消息 4 的
// on_show_task_uncomplete_info(npc, task_id, menu_str) 是个空函数——点行之后客户端不期待
// 任何窗，直接重接就是对的。官服那一段没有抓包样本（九份里没有重置这一段）：作废之后
// 重登给不给提示不知道，这里不发。「身受重伤」这个触发本服不接：PvE 不把玩家打倒
//（combatnpc.go 致命伤钳到 1 点），这几场里到不了重伤；失败横幅 Borninfo_<任务号>_filed
// 因此也没有发的场合（表里留着对文案）。
//
// 开关  NINEYIN_TASK_RESET=off 回到原口径：首谈即接静默重接、真怪在场时下线任务照留。

import (
	"os"
	"slices"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/taskdata"
)

// taskResetEnv off＝回到原口径（首谈即接静默重接、真怪在场时下线任务照留）。
const taskResetEnv = "NINEYIN_TASK_RESET"

func taskResetEnabled() bool {
	return !strings.EqualFold(strings.TrimSpace(os.Getenv(taskResetEnv)), "off")
}

// taskResetGuide 可重置的引导战斗任务：任务号 → 失败横幅键（客户端 systeminfo.idres
// Borninfo_<任务号>_filed；文案里的地点＝接取 NPC 摆点，见文件头）。
var taskResetGuide = map[int]string{
	1341: "Borninfo_1341_filed", // 营救村民：河滩（193，-116）
	1343: "Borninfo_1343_filed", // 攻克救火：村口（128，-85）
	1345: "Borninfo_1345_filed", // 准备就绪：村北入口（26，-108）
	1346: "Borninfo_1346_filed", // 卧虎藏龙：村长家门口（-13，-108）
}

// npcTaskResettable 任务此刻在 configID 这个 NPC 上出不出重置行：在重置表里、未接未交、
// 前置闸放行、点的是任务自己的接取 NPC（见文件头「重置行」）。
func (s *Server) npcTaskResettable(pl *Player, catalog *taskdata.Catalog, task taskdata.Task, configID string) bool {
	if !taskResetEnabled() || catalog == nil {
		return false
	}
	if _, ok := taskResetGuide[task.ID]; !ok {
		return false
	}
	tid := uint32(task.ID)
	if pl.taskAcceptedContains(tid) || pl.taskCompletedContains(tid) ||
		!strings.EqualFold(strings.TrimSpace(task.AcceptNpc), strings.TrimSpace(configID)) {
		return false
	}
	return s.npcTaskAcceptable(pl, catalog, task)
}

// npcTaskReset 700 域点击：重置任务——从头再接（接取簇照常），接上之后主窗重发（重置行
// 翻掉）。此刻可不可重接在这里复核一遍：重复点击、状态已变的直接吞掉（接取入口
// 锁内还会再挡一次）。
func (s *Server) npcTaskReset(pl *Player, menu *npcActiveMenu, configID string, taskID int) {
	catalog := s.npcTaskCatalogOf()
	if task, ok := catalog.TaskByID(taskID); !ok || !s.npcTaskResettable(pl, catalog, task, configID) {
		s.trace("npc task: 重置 %d 此刻不可重置@%s client=%d", taskID, configID, pl.Conn1)
		return
	}
	if s.acceptNPCTask(pl, taskID, "重置任务") {
		s.refreshNPCTalkMenu(pl, menu)
	}
}

// taskResetExitDrop 真怪在场时下线（leaveWorld 存档之前）：可重置的引导战斗任务这一场按
// 失败收掉——只改档不发帧（人要离场；目标行 / 时限行随登录簇重建，不重放它就没有那一
// 行）。怪随运行时对象清（playerLeave → taskSpawnDrop / releasePlayerDummies）。怪还没
// 刷出来的会话（等玩家到触发器里停下、刷失败的）不算开打，任务照留。
func (s *Server) taskResetExitDrop(pl *Player) {
	if !taskResetEnabled() || !pl.haveRoleState {
		return
	}
	pl.taskMu.Lock()
	defer pl.taskMu.Unlock()
	var dropped []uint32
	for id, ss := range pl.taskSpawns {
		if _, ok := taskResetGuide[int(id)]; !ok || !ss.spawned || !pl.taskAcceptedContains(id) {
			continue
		}
		pl.roleState.TaskAccepted = pl.removeAcceptedTask(id)
		pl.roleState.RemoveTaskTrack(id)
		dropped = append(dropped, id)
	}
	if len(dropped) > 0 {
		slices.Sort(dropped)
		s.trace("npc task: 真怪在场时下线，%v 这一场按失败收掉（重登到接取 NPC 重置）client=%d", dropped, pl.Conn1)
	}
}

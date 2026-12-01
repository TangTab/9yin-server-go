package fssoloworld

// guide.go 新手引导选择流（官服女号「完整引导」/ 男号「跳过引导」两份抓包
// 定版；帧编码见 entergen/guide.go）：
//
//	进场（新手副本 born_single_01，进场簇 0x0B 前）
//	      m414 ["gamestep", 主步, 5] → 0x10 HelpStepID →（待选态先补 0x10
//	      FinishFreshmanRecStr 初值）
//	就绪（客户端 op09 之后，就绪簇收尾）
//	      待选态：m346 [2, 0] → m427 []（黑幕窗由这一帧弹出）→ 0x10
//	      CanntOperator=1（锁输入，等客户端点「初出茅庐／再战江湖」）
//	      → m390 [5, 0]（所有角色：之后追踪栏才显示）
//	C2S [972, 4]（初出茅庐）  0x10 CanntOperator=0 → 约 1 秒后自动接取引导链根
//	                          （1340 接取簇 + 接取影像，taskrecord/taskmovie）
//	                          → 开场剧情演出（影像 473）结束收尾后发操作模式
//	                          引导 m704（官服在选择窗那一拍发，本服按产品口径
//	                          挪到演出后）
//	C2S [972, 5]（再战江湖）   跳过簇（男号 #1612..#1989）：后续任务接取 → 复活点
//	                          → 引导链逐个置完成位 → 奖励（item_skipsp_001、
//	                          历练、江湖声望 700）→ 解锁 → 切出副本进鸡鸣驿
//	                          → 落位后的就绪收尾发操作模式引导 m704（该线没有
//	                          剧情演出）
//	C2S [950, 0, 步骤]        新手帮助步骤链推进：回写 0x10 HelpStepID
//
// 待选态只认「身在新手副本 + 引导阶段未定 + 引导链未开始」的角色；其余角色
// 行为不变（链根延时自动接取照旧）。黑幕窗是客户端 lua
// custom_handler.on_query_fresh_man（引擎按消息号 427 调 lua 全局函数）弹
// 的；点选经 0x0A 信封 [972, 步骤] 回传。服务端不设兜底，一直等点选
// （2026-11-28 去掉超时自动选：黑幕窗触发链已真机验证必弹，官服也无兜底）。

import (
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/taskdata"
)

// 引导阶段（客户端 SwitchManager 主步；C2S m972 回传同一值）。
const (
	guideStepNone   = 0 // 未定（旧档／新号待选）
	guideStepSingle = 4 // 初出茅庐：单机引导
	guideStepSkip   = 5 // 再战江湖：跳过引导、直接入江湖
	// guideStepSub m414 ["gamestep", 主步, 子步] 的子步（官服两号同为 5）。
	guideStepSub int32 = 5

	// guideScene 新手副本（单机引导场景）resource；新号默认出生地。
	guideScene = rolestate.GuideScene
	// guideHelpStepGuide / guideHelpStepSkip 新手帮助链起点（freshmanhelp.ini
	// 节名）：女号 "chengdu_00"（引导线）、男号 "jimingyi_00"（跳过 → 鸡鸣驿）。
	guideHelpStepGuide = "chengdu_00"
	guideHelpStepSkip  = "jimingyi_00"

	// 再战江湖落位：出生地（books.ini 剧本 → location.ini 节，2026-11-26
	// 建号.pcapng 定版）。guideSkipRelive 是男号抓包保底值（#1631
	// RelivePositon；属地复活点走 rolestate.ReliveOfScene）。
	guideSkipRelive = "4,693.908,24.694,404.35,3.611,ui_pos_ReliveCJ100101"

	guideSkipItem       = "item_skipsp_001" // 再战江湖奖励物品（#1695..#1698）
	guideSkipRepute     = "repute_jianghu"  // 江湖声望奖励（#1720..#1722）
	guideSkipReputeFlag = int32(2)          // 跳过奖励的声望行标志列（任务完成奖励是 1）

	// guideZuoWangGong 坐忘功：再战江湖学习的江湖内功（官服建号-04
	// 26.748s #455 View43 行 + m141 ["ng_jh_001","NeiGong"]）。
	guideZuoWangGong = "ng_jh_001"
)

// guideSitcrossSkill 打坐调息技能行（客户端 skill_static.ini [22]：
// StaticData=22、SkillType=2 非战斗切换技）：客户端把已学的 zs_default_01
// 识别为原生坐下/起立切换（sitcross.go，C2S 240 而非 211 战斗路线）。
// 官服抓包（建号.pcapng 男线再战江湖全流程）不推该行——此为本服跳线的
// 默认授予；建号基线不带（StarterSkills 无此行，快捷栏也不预置）。
var guideSitcrossSkill = rolestate.StarterSkill{
	ConfigID:   sitcrossSkillID,
	StaticData: 22,
	ItemType:   1000,
	Level:      1,
	MaxLevel:   1,
}

// guideHelpStepOf 出生地 resource → freshmanhelp 帮助链名（归纳文档 §5
// 表 + 官服抓包：男号鸡鸣驿 jimingyi_00 / 女号成都线 chengdu_00）。
// 未收录出生地（洛阳/悟明坡等）→ Freshman_End 直接结链。
func guideHelpStepOf(resource string) string {
	switch resource {
	case "born03":
		return "yanyuzhuang_00"
	case "born04":
		return "qiandengzhen_00"
	case "born01":
		return guideHelpStepSkip // jimingyi_00（官服男号实证）
	case "city05":
		return guideHelpStepGuide // chengdu_00（官服女号线）
	case "city02":
		return "suzhou_00"
	}
	return "Freshman_End"
}

// guideSkipReputeCount 江湖声望奖励值。
const guideSkipReputeCount int32 = 700

// guideSkipTasks 跳过后承接的江湖任务（按已接表行序）：1647「初入江湖」车夫
// 剧情、28111「近乡情怯」鸡鸣驿事件（男号 #1612..#1630）。
var guideSkipTasks = []int{1647, 28111}

// guideSkipDoneTasks 跳过时置完成位的任务（男号 #1674..#1694 逐位写序）：
// 1339「江湖名俊」＋新手引导链 1340~1349、1597。
var guideSkipDoneTasks = []int{1339, 1340, 1341, 1342, 1343, 1344, 1345, 1346, 1347, 1348, 1349, 1597}

// guideSkipLiveGrooves 历练奖励：LiveGroove 下标 → 累加值（男号 #1700..#1719；
// 提示点数＝累加值/1000）。官服第 5 档余额落到 33000 是因为新号登录基线已有
// 1000（女 #1367 / 男 #1461）；本服建号基线是 0，余额相应少 1000。
var guideSkipLiveGrooves = [][2]int32{{1, 5000}, {2, 5000}, {3, 10000}, {4, 15000}, {5, 32000}}

// guideStartDelay m972 [4] 之后到引导链根接取簇的间隔（女号 31.924s 点选
// → 32.969s 接取簇）。
var guideStartDelay = time.Second

// guideSceneOf 玩家是否身在新手副本。
func guideSceneOf(pl *Player) bool {
	return strings.EqualFold(strings.TrimSpace(pl.roleState.Resource), guideScene)
}

// guideDefaultStep 待选态的引导阶段（黑幕窗默认焦点）：官服女号 #437 发
// 4/5（初出茅庐）、男号（建号.pcapng 42.43s，book2）发 5/5（再战江湖）
// ——两样本与剧本无关、随性别。点选 m972 仍按玩家实际点的受理。
func guideDefaultStep(sex int) int {
	if sex == 2 {
		return guideStepSingle
	}
	return guideStepSkip
}

// guideEntryStep 进场簇下发的引导阶段（entergen.GuideEntryFrames 输入）：
// 已定＝存档 GameStep（重登落定态，官服重登同发）；待选且身在新手副本
// ＝性别默认；其余（副本外的存量号）0＝不进场面簇。
func guideEntryStep(pl *Player) int {
	if !pl.haveRoleState {
		return 0
	}
	if pl.roleState.GameStep != guideStepNone {
		return pl.roleState.GameStep
	}
	if guideSceneOf(pl) {
		return guideDefaultStep(pl.roleState.Sex)
	}
	return 0
}

// guideEntryChoicePending 进场簇的待选判据（guideEntryStep「待选」分支的
// 原条件，无锁——roleContext 的调用链有持 combatState.mu 的路径，进不了
// taskMu 做完整 guideChoicePending 核查）：身在新手副本且引导阶段未定。
// 已定档（含选过初出茅庐/再战江湖）不再发门控属性，避免重登重弹黑幕窗。
func guideEntryChoicePending(pl *Player) bool {
	return pl.haveRoleState && pl.roleState.GameStep == guideStepNone && guideSceneOf(pl)
}

// guideEntryHelpStep 进场簇的 HelpStepID：已入链用存档值（m950 推进过）；
// 待选副本号用出生地属地链（官服男号 book2 实证 idx129="yanyuzhuang_00"）。
// 旧档 Birth 字段缺席回落 guideHelpStepOf 的烟雨庄默认。
func guideEntryHelpStep(pl *Player) string {
	if !pl.haveRoleState {
		return ""
	}
	if pl.roleState.HelpStepID != "" {
		return pl.roleState.HelpStepID
	}
	if guideSceneOf(pl) {
		return guideHelpStepOf(pl.roleState.BirthResource)
	}
	return ""
}

// guideChoicePending 待选态：身在新手副本、引导阶段未定、引导链未开始
// （没有任何引导链任务的进度行，也没有非种子种下的引导链完成位）。
// 调用方持 taskMu。
func (s *Server) guideChoicePending(pl *Player) bool {
	if !pl.haveRoleState || pl.roleState.GameStep != guideStepNone || !guideSceneOf(pl) {
		return false
	}
	catalog := s.npcTaskCatalogOf()
	if catalog == nil {
		return false
	}
	_, seedCompleted := rolestate.SeedTaskIDs()
	seed := make(map[uint32]bool, len(seedCompleted))
	for _, id := range seedCompleted {
		seed[id] = true
	}
	isGuide := func(id uint32) bool {
		task, ok := catalog.TaskByID(int(id))
		return ok && task.IsGuide
	}
	for _, track := range pl.roleState.TaskTracks {
		if isGuide(track.TaskID) {
			return false
		}
	}
	for _, id := range pl.roleState.TaskCompleted {
		if !seed[id] && isGuide(id) {
			return false
		}
	}
	return true
}

// readyTail 就绪簇收尾（首次进场与切图重入共用）：引导阶段簇（m414/
// BornServerGameStep/HelpStepID）已在进场簇下发（entergen.GuideEntryFrames，
// m655 后、0x0B 前），此处是待选态弹窗帧＋锁输入（官服客户端 op09 后 40ms：
// m346 [2,0] → m427 → idx249=1，NPC 物化之后的就绪簇）+ 再战江湖线落位后的
// 操作模式引导 m704（该线没有剧情演出；每角色一次）+ 所有角色 m390（追踪栏
// 窗体进场预载后是隐藏的，只在它之后显示；官服 50.24s）。
func (s *Server) readyTail(pl *Player) {
	defer func() {
		if frame, err := entergen.TaskTrackRefreshFrame(); err != nil {
			s.trace("npc task: 追踪栏刷新帧编码失败 client=%d: %v", pl.Conn1, err)
		} else {
			s.sendToClient(pl, frame)
		}
		s.pushTaskTrackRefresh(pl)
	}()
	if !pl.haveRoleState {
		return
	}
	pending, operateGuide := false, false
	s.npcTaskLocked(pl, func() {
		inGuide := guideSceneOf(pl)
		if inGuide && pl.roleState.GameStep == guideStepNone {
			pending = s.guideChoicePending(pl)
			if pending && pl.roleState.HelpStepID == "" {
				pl.roleState.HelpStepID = guideHelpStepOf(pl.roleState.BirthResource)
			}
		}
		pl.guidePending = pending
		operateGuide = !pending && pl.roleState.GameStep == guideStepSkip && !pl.roleState.OperateGuideShown
	})
	if !pending {
		if operateGuide {
			s.npcTaskLocked(pl, func() { s.npcOperateModeGuide(pl, "再战江湖落位") })
		}
		return
	}
	// 黑幕窗弹出帧先于锁输入：427 上客户端 lua on_query_fresh_man 对
	// form_single_blackback ShowModal，随后锁输入等点选。
	if frames, err := entergen.FreshmanQueryFrames(); err != nil {
		s.trace("npc task guide: 黑幕窗弹出帧编码失败 client=%d: %v", pl.Conn1, err)
	} else {
		for _, frame := range frames {
			s.sendToClient(pl, frame)
		}
	}
	if frame, err := entergen.InputLockFrame(pl.entergenIdentity(), true); err == nil {
		s.sendToClient(pl, frame)
	}
	// 2026-11-28 去掉超时兜底：黑幕窗（form_single_blackback）触发链已在
	// 真机验证必弹（m427），自动选会把没操作的男号按性别默认再战江湖、
	// 传送出新手副本——官服也没有兜底，一直等 [972, 4]/[972, 5]。
	s.trace("npc task guide: 待选态 client=%d scene=%s（已发黑幕窗 m427 并锁输入，等 [972, 4]/[972, 5]，无兜底）",
		pl.Conn1, pl.roleState.Resource)
}

// npcOperateModeGuideDue 初出茅庐线的操作模式引导是否还没发：身在新手副本、
// 引导线已定初出茅庐、档内未发过。调用方持 taskMu。
func (s *Server) npcOperateModeGuideDue(pl *Player) bool {
	return pl.haveRoleState && !pl.roleState.OperateGuideShown && guideSceneOf(pl) && pl.roleState.GameStep == guideStepSingle
}

// npcOperateModeGuide 操作模式引导 m704（每角色一次，档内 OperateGuideShown）：
// 客户端 on_open_freshman_help → form_system_interface_guide，
// 「九阴特色模式和按键设置／传统3D操作模式和按键设置」两个单选项加说明——
// 只提醒有这个设置，不开设置窗本体。
//
// 官服位是就绪簇里 m427 之后（完整引导-女 #1419、跳过引导-男 #1560、建号
// #1374、建号-01 #1332），即选择窗弹出的那一拍。本服按产品口径挪到选择之后
// 的剧情演出结束（2026-11-28 真机反馈「移到剧情演出后，选择再战江湖的也要
// 发」）：
//
//	初出茅庐  新手副本里第一场任务影像（1340 接取影像 473，开场剧情演出）的
//	          收尾簇之后（taskmovie.go npcTaskMovieEnd）；影像关停时随接取直接发
//	再战江湖  切出副本落到出生地后的第一次就绪收尾（readyTail）——官服两份
//	          跳线抓包里该线选择后没有影像，直接 0x0B 切出
//
// 调用方持 taskMu。
func (s *Server) npcOperateModeGuide(pl *Player, why string) {
	if !pl.haveRoleState || pl.roleState.OperateGuideShown {
		return
	}
	frame, err := entergen.OperateModeGuideFrame()
	if err != nil {
		s.trace("npc task guide: 操作模式引导帧编码失败 client=%d: %v", pl.Conn1, err)
		return
	}
	pl.roleState.OperateGuideShown = true
	s.sendToClient(pl, frame)
	s.sendRoleSave(pl)
	s.trace("npc task guide: 操作模式引导 m704（%s，step=%d）client=%d", why, pl.roleState.GameStep, pl.Conn1)
}

// guideChoose 引导选择（C2S m972 与 gm guide 共用入口）：4＝初出茅庐，
// 5＝再战江湖。
func (s *Server) guideChoose(pl *Player, step int) {
	switch step {
	case guideStepSingle:
		s.guideBeginSingle(pl)
	case guideStepSkip:
		s.guideSkip(pl)
	default:
		s.trace("npc task guide: 未受理的选择 step=%d client=%d", step, pl.Conn1)
	}
}

// guideBeginSingle 初出茅庐：解锁输入，约 1 秒后自动接取本场景的引导链根。
func (s *Server) guideBeginSingle(pl *Player) {
	if !pl.haveRoleState {
		return
	}
	done := false
	s.npcTaskLocked(pl, func() {
		if !s.guideChoicePending(pl) {
			s.trace("npc task guide: 初出茅庐未受理（不在待选态）client=%d step=%d", pl.Conn1, pl.roleState.GameStep)
			return
		}
		pl.roleState.GameStep, pl.guidePending = guideStepSingle, false
		done = true
		s.trace("npc task guide: 初出茅庐 client=%d", pl.Conn1)
	})
	if !done {
		return
	}
	if frame, err := entergen.InputLockFrame(pl.entergenIdentity(), false); err == nil {
		s.sendToClient(pl, frame) // 官服 #1532：点选后 41ms 解锁
	}
	s.sendRoleSave(pl)
	// 定时器协程上不碰玩家状态：投回事件循环（serialize.go）。
	time.AfterFunc(guideStartDelay, func() {
		s.onEventLoop(func() {
			if pl.State != PlOnline || !guideSceneOf(pl) {
				return
			}
			s.npcAcceptSceneGuideRoots(pl)
		})
	})
}

// guideSkip 再战江湖：跳过簇 + 切出新手副本进出生地（books.ini 剧本 →
// location.ini 出生地节；官服男号抓包 → 鸡鸣驿只是 book5 个案）。
func (s *Server) guideSkip(pl *Player) {
	if !pl.haveRoleState {
		return
	}
	// 出生地：优先档内 Birth 字段（BuildRoleState 建档写入）；旧档缺席
	// 按剧本（外观串）重解析；链尽头回落默认烟雨庄。
	place := rolestate.Birthplace{}
	if pl.roleState.BirthScene != "" {
		place.Section, place.Scene = pl.roleState.BirthSection, pl.roleState.BirthScene
		place.Resource, place.Position = pl.roleState.BirthResource, pl.roleState.BirthPosition
	} else {
		place = rolestate.BirthplaceOf(pl.roleState.Book)
	}
	if place.Scene == "" {
		place = rolestate.BirthplaceOf(rolestate.DefaultBook)
	}
	done := false
	s.npcTaskLocked(pl, func() {
		switch {
		case pl.roleState.GameStep == guideStepSkip:
			s.trace("npc task guide: 再战江湖已办过 client=%d", pl.Conn1)
		case !s.guideChoicePending(pl):
			s.trace("npc task guide: 再战江湖未受理（不在待选态）client=%d step=%d 引导进度 %d 条",
				pl.Conn1, pl.roleState.GameStep, len(pl.roleState.TaskTracks))
		default:
			s.guideSkipFrames(pl, place)
			pl.roleState.GameStep, pl.guidePending = guideStepSkip, false
			done = true
		}
	})
	if !done {
		return
	}
	s.trace("npc task guide: 再战江湖 client=%d → 出生地 %s", pl.Conn1, place.Section)
	s.sendRoleSave(pl)
	dest := sceneDestination{Config: place.Scene, Resource: place.Resource}
	dest.Position = place.Position
	if err := s.transferPlayer(pl, dest, "guide skip"); err != nil {
		s.trace("npc task guide: 切出新手副本失败 client=%d: %v", pl.Conn1, err)
	}
}

// guideSkipFrames 跳过簇（改状态、下发；调用方持 taskMu）。帧序按男号抓包：
// 后续任务接取 → 复活点 → 引导链逐个置完成位 → 奖励 → 入江湖属性。
func (s *Server) guideSkipFrames(pl *Player, place rolestate.Birthplace) {
	id := pl.entergenIdentity()
	out := s.taskFrameSink(pl)
	// 1. 后续任务接取（行 + 接取通知，男号 #1612..#1630）。
	for _, taskID := range guideSkipTasks {
		s.npcTaskAcceptFrames(pl, out, taskID)
	}
	// 2. 复活点 → 出生地（#1631 官服男号=鸡鸣驿 ui_pos_ReliveCJ100101；
	//    属地化按 location.ini 同场景 ReliveCJ 节组串，缺席保底抓包值）。
	relive := guideSkipRelive
	if r, ok := rolestate.ReliveOfScene(place.Scene); ok {
		relive = r
	}
	pl.roleState.RelivePositon = relive
	out.add(entergen.ReliveFrame(id, relive))
	// 3. 引导链逐个置完成位（#1674..#1694；1346 置位后官服插一帧 m543）。
	completed := append([]uint32(nil), pl.roleState.TaskCompleted...)
	for n, taskID := range guideSkipDoneTasks {
		if n == 8 {
			out.add(entergen.SingleStepMarkFrame())
		}
		if pl.taskCompletedContains(uint32(taskID)) {
			continue
		}
		out.addAll(entergen.TaskCompletedSetFrames(id.ObjectID, id.OwnerID, uint32(taskID), completed))
		pl.roleState.TaskCompleted = append(pl.roleState.TaskCompleted, uint32(taskID))
		completed = append(completed, uint32(taskID))
	}
	// 4. 奖励：item_skipsp_001（GiveItemRec 行 + 入包 + m1 9645，#1695..#1698）
	//    → 历练（#1700..#1719）→ 江湖声望 700（#1720..#1727）。
	out.add(entergen.GiveItemRowFrame(id.ObjectID, id.OwnerID, 0, guideSkipItem, 1))
	s.npcTaskGrantItems(pl, out, []taskdata.PrizeItem{{ID: guideSkipItem, Num: 1}}, "npc task guide: 再战江湖奖励", false)
	for _, gain := range guideSkipLiveGrooves {
		total, _ := pl.roleState.AddLiveGroove(int(gain[0]), gain[1])
		out.addAll(entergen.LiveGrooveGainFrames(id, int(gain[0]), gain[1], total))
	}
	// 行操作驱动：新声望加行（标志列 2）、已有声望写数值格，帧由操作日志翻出。
	if _, _, _, ops, err := pl.roleState.ReputeAdd(guideSkipRepute, guideSkipReputeCount, guideSkipReputeFlag); err != nil {
		s.trace("guide skip repute add failed client=%d: %v", pl.Conn1, err)
	} else {
		out.addAll(entergen.RecordOpsFrames(0, id.ObjectID, id.OwnerID, entergen.RecordRepute, ops))
	}
	out.add(entergen.FunctionOpenNoticeFrame(177))
	out.add(entergen.TaskReputeNotice(guideSkipRepute, guideSkipReputeCount))
	out.addAll(entergen.LifeHelpUnlockFrames())
	// 4.5 学坐忘功＋开通十六经脉（官服建号-04 26.748s 簇：#455..#459
	//     ng_jh_001（View43 行 → m371 → m141 → m1）→ #468..#679 每脉
	//     （View45 行 → 0x10 MaxLevel=180 → m98 860 → m141 → m1）。
	//     运行内功静默切到坐忘功——官服不在簇内发 CurNeiGong/资源帧，由
	//     随后 0x0B 切出副本的整批属性重建携带。
	pointsSynced := pl.jingMai.points
	zuoWangLearned := s.guideLearnZuoWangGong(pl, out, id)
	s.guideOpenMeridians(pl, out)
	// 4.6 默认授予打坐调息技能行（本服跳线方言，官服不推；随随后
	//     0x0B 切出副本的整批重建下发，簇内不发帧）。
	s.guideGrantSitcross(pl)
	// 5. 入江湖：帮助链切到出生地对应 freshmanhelp 链 → PowerLevel/
	//    YinLevel → 解锁输入（#1946..#1948；官服男号=鸡鸣驿 jimingyi_00，
	//    链名按出生地 resource 映射，未收录的出生地直接结链 Freshman_End
	//    ——归纳文档 §5「非出生场景进入则置 Freshman_End」同义）。
	step := guideHelpStepOf(place.Resource)
	pl.roleState.HelpStepID = step
	out.add(entergen.HelpStepFrame(id, step))
	// 入江湖＝实力 1 级（PowerLevel 帧）。经脉域同步记档：每日真气配额按实力
	// 等级查 zhenqi.ini（jingmai.go）。引导簇内不发经脉帧——随 0x0B 切出副本
	// 的整批重建携带（JingMaiStateProps / JingMaiRecordFrames）。
	if pl.roleState.JingMaiState.PowerLevel < 1 {
		pl.roleState.JingMaiState.PowerLevel = 1
	}
	out.addAll(entergen.EnterWorldFrames(id))
	out.add(entergen.InputLockFrame(id, false))
	s.sendTaskFrames(pl, out)
	// 引导簇按官服逐帧定版，事件在整簇下发完之后才发（触发器管线挂在总线
	// 上，events.go）：新学坐忘功 → player:OnLearnNeiGong；点数四件变了 →
	// OnNeiGongPointsChanged。缺省触发器不含坐忘功，这里零帧。调用方持 taskMu。
	var learned []string
	if zuoWangLearned {
		learned = append(learned, guideZuoWangGong)
	}
	s.neiGongEvents(pl, learned, pointsSynced)
}

// guideLearnZuoWangGong 再战江湖学坐忘功（官服建号-04 #455..#459：View43
// 行 → m371 ["gong_help"] → m141 ["ng_jh_001","NeiGong"] → m1
// [2,"9491",id]）。书行数值 StarterSet 旧档同源（StaticData=1/Level=1/
// MaxLevel=36/Total=750），五维 Add 随 neigongdata 目录档行重取（档缺保
// 兜底 2/3/2/2/2——官服抓包原值）。已学（重复点选/gm 补发）只重发学会
// 簇，不再入档；返回本次是否新学（guideSkipFrames 据此在簇后发
// OnLearnNeiGong）。调用方持 taskMu。
func (s *Server) guideLearnZuoWangGong(pl *Player, out *taskFrames, id entergen.Identity) (learned bool) {
	st := &pl.roleState
	if equipBookOf(st, guideZuoWangGong) == nil {
		st.NeiGong = append(st.NeiGong, rolestate.NeiGongBook{
			ConfigID:   guideZuoWangGong,
			StaticData: 1,
			ItemType:   1002,
			Level:      1,
			MaxLevel:   36,
			Total:      750,
			Power:      120,
			MaxPower:   120,
			StrAdd:     2,
			StaAdd:     3,
			DexAdd:     2,
			IngAdd:     2,
			SpiAdd:     2,
			WuXing:     6, // 官服 ng_jh_001 行值（阴柔；目录刷新只在 0 时补）
		})
		refreshNeiGongBooks(s.neiGongCatalogOf(), st)
		out.add(entergen.NeiGongRowFrame(len(st.NeiGong)-1, st.NeiGong[len(st.NeiGong)-1]))
		// 学会后同步内功点数缓存并应用开穴规则。三才等级帧不在这发：跳线
		// 簇的官方形状是学书点无属性帧（男号 #455..#459），YinLevel 由簇尾
		// 入江湖属性对（#1946..#1947）与 0x0B 切图的整批重建携带——中途再
		// 推点数帧会与入江湖对重复。
		pl.jingMai.points = s.ngPointsOf(st)
		if sys := s.jingMaiSystemOf(); sys != nil {
			sys.ApplyOpenRules(st)
		}
		learned = true
	}
	if st.CurNeiGong == "" {
		st.CurNeiGong = guideZuoWangGong
	}
	// 修习（练功）：官服引导女 t=546..557 实证——学书后 FacultyName 选书、
	// FacultyState=2（转换中）+ FacultyStyle=1（普通内修），CurFillValue 从
	// 0 起步逐分钟累积（facultyTick 按曲线表速度结算：坐忘功 172/min，官服
	// 引导帧 t=607.391 CurFillValue 0→172）。
	if st.FacultyName == "" {
		st.FacultyName = guideZuoWangGong
		st.FacultyState = facultyStateConvert
		st.FacultyStyle = facultyStyleNormal
		st.FacultyFillSpeed = s.facultySpeedOf(st, guideZuoWangGong)
		st.FacultyLastAdvance = time.Now()
		// 修为种子：建号档修为 0，首分钟结算即「修为耗尽自动停修」。跳线
		// 压缩了引导期的历练转化（同簇已授 5 槽历练 67000 毫：100s 后每步
		// 补 ~266 修为，对每分钟 172 的等额消耗略有净流出，靠任务/补偿
		// 修为补）——垫 200 桥接首个 100s。
		if st.Faculty <= 0 {
			st.Faculty = 200
		}
	}
	// 面板/生存态跟新书（215 换书同口径）：白板→坐忘功上限只增不减，钳制
	// 无损；官方簇不发资源帧，重进整批（0x0B）带新 CurNeiGong/上限与当前
	// 血蓝（vitalsync.go：当前值保留不回满）。
	pl.combat.mu.Lock()
	pl.panel = nil
	s.syncVitalsLocked(pl, &pl.combat)
	if maxSP := int(entergen.RageCapOf(guideZuoWangGong)); maxSP > 0 {
		pl.combat.live.maxSP = maxSP
		pl.combat.live.sp = clampInt(pl.combat.live.sp, 0, maxSP)
	}
	pl.combat.mu.Unlock()
	out.add(entergen.CustomMessageFrame(371, entergen.CustomString("gong_help")))
	out.add(entergen.CustomMessageFrame(141,
		entergen.CustomString(guideZuoWangGong), entergen.CustomString("NeiGong")))
	out.add(entergen.CustomMessageFrame(1,
		entergen.CustomInt(2), entergen.CustomString("9491"), entergen.CustomString(guideZuoWangGong)))
	// 修炼资源批（sendFacultyState 同款＋FillSpeed＋进度面；0x10 多属性帧不进
	// 测试摘要序列）。
	facultyProps := []entergen.IndexedProperty{
		entergen.NamedProperty("FacultyName", entergen.StringValue(st.FacultyName)),
		entergen.NamedProperty("Faculty", entergen.Int32Value(st.Faculty)),
		entergen.NamedProperty("FacultyState", entergen.Int32Value(st.FacultyState)),
		entergen.NamedProperty("FacultyStyle", entergen.Int32Value(st.FacultyStyle)),
		entergen.NamedProperty("FillSpeed", entergen.Int32Value(st.FacultyFillSpeed)),
	}
	out.add(entergen.ObjectPropertyFrame(id.ObjectID, id.OwnerID, 0, append(facultyProps, facultyProgressProps(st)...)))
	s.trace("npc task guide: 再战江湖学坐忘功 %s（运行 %s 修炼 %s）client=%d",
		guideZuoWangGong, st.CurNeiGong, st.FacultyName, pl.Conn1)
	return learned
}

// guideGrantSitcross 再战江湖默认授予打坐调息（zs_default_01）技能行：
// StarterSkills 建号基线不带该行，缺的是技能本身（快捷栏不预置）。已学
// 时不动（幂等）。调用方持 taskMu；帧由随后 0x0B 切出副本的整批重建
// 携带（SkillViewFrames 每行带 CanUse）。
func (s *Server) guideGrantSitcross(pl *Player) {
	st := &pl.roleState
	for _, have := range st.Skills {
		if have.ConfigID == guideSitcrossSkill.ConfigID {
			return
		}
	}
	st.Skills = append(st.Skills, guideSitcrossSkill)
	s.trace("npc task guide: 再战江湖默认授予打坐调息技能 %s client=%d",
		guideSitcrossSkill.ConfigID, pl.Conn1)
}

// guideOpenMeridians 再战江湖开通十六经脉（官服建号-04 #468..#679：每脉
// View45 行 → 0x10 [View45,行] MaxLevel（按脉取上限：丹田与两条隐脉 180、
// 其余 216，裁决 Q10）→ m98 [860] → m141
// [id,"JingMai"] → m1 [2,"8303",id]；行集=rolestate.GuideMeridians 官服
// 照抄）。已开脉跳过（幂等）。调用方持 taskMu。
func (s *Server) guideOpenMeridians(pl *Player, out *taskFrames) {
	st := &pl.roleState
	opened := 0
	for _, m := range rolestate.GuideMeridians {
		known := false
		for i := range st.JingMai {
			if st.JingMai[i].ConfigID == m.ConfigID {
				known = true
				break
			}
		}
		if known {
			continue
		}
		index := len(st.JingMai)
		st.JingMai = append(st.JingMai, m)
		// 每脉帧簇（View45 行 → MaxLevel → m98 860 → m141 → m1）在 entergen.
		// JingMaiOpenedFrames；引导之外的开通（触发器）走同一个函数、不带 m98。
		out.addAll(entergen.JingMaiOpenedFrames(index, m, true))
		opened++
	}
	if opened > 0 {
		s.trace("npc task guide: 再战江湖开通经脉 %d 脉 client=%d", opened, pl.Conn1)
	}
}

// handleGuideChoice C2S m972 单机引导步骤：黑幕窗点选回传 [4]（初出茅庐）
// 或 [5]（再战江湖）。Lua 数值到线是 double（ExactInt32 兼容整型）。
func (s *Server) handleGuideChoice(pl *Player, message entergen.CustomInbound) {
	if len(message.Values) < 2 {
		return
	}
	step, ok := message.Values[1].ExactInt32()
	if !ok {
		s.trace("npc task guide: m972 参数非整数 client=%d", pl.Conn1)
		return
	}
	s.guideChoose(pl, int(step))
}

// handleHelpStep C2S m950 [0, "<下一步>"]：新手帮助步骤链推进——步骤名
// 存档并回写 0x10 HelpStepID（官服 #1792）。客户端按新步骤继续放动画、
// 开界面、亮特效（freshmanhelp.ini）。
func (s *Server) handleHelpStep(pl *Player, message entergen.CustomInbound) {
	if !pl.haveRoleState || len(message.Values) < 3 || (message.Values[2].Type != 6 && message.Values[2].Type != 7) {
		return
	}
	step := strings.TrimSpace(message.Values[2].Text)
	if step == "" {
		return
	}
	s.npcTaskLocked(pl, func() {
		pl.roleState.HelpStepID = step
		if frame, err := entergen.HelpStepFrame(pl.entergenIdentity(), step); err == nil {
			s.sendToClient(pl, frame)
		}
	})
	s.trace("npc task guide: 新手帮助步骤 %s client=%d", step, pl.Conn1)
	s.sendRoleSave(pl)
}

// gmGuideCommand gm guide 子命令：gm guide <who> <start|skip>——不等客户端
// 黑幕窗，直接走初出茅庐 / 再战江湖（真机联调入口）。
func (s *Server) gmGuideCommand(nc net.Conn, pl *Player, who string, fields []string) {
	if len(fields) < 3 {
		fmt.Fprint(nc, ">usage: gm guide <who> <start|skip> (start=初出茅庐进引导 skip=再战江湖跳过；需在新手副本待选态)\r")
		return
	}
	var step int
	var effect string
	switch fields[2] {
	case "start":
		step, effect = guideStepSingle, "解锁 → 1s 后接取引导链根"
	case "skip":
		step, effect = guideStepSkip, "跳过簇 → 鸡鸣驿"
	default:
		fmt.Fprintf(nc, ">gm guide: unknown action %q (start|skip)\r", fields[2])
		return
	}
	pending := false
	s.npcTaskLocked(pl, func() { pending = s.guideChoicePending(pl) })
	if !pending {
		fmt.Fprintf(nc, ">gm guide %s: not pending (scene=%s step=%d)——gm scene %s 新手引导 进副本\r",
			who, pl.roleState.Resource, pl.roleState.GameStep, who)
		return
	}
	s.guideChoose(pl, step)
	fmt.Fprintf(nc, ">gm guide %s: %s (%s)\r", who, fields[2], effect)
}

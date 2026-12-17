package fssoloworld

// guideexit.go 新手引导办结与出图的固定发放（两条线的收口；官服两份抓包定版）：
//
//	初出茅庐（完整引导-女，出生地成都）        再战江湖（跳过引导-男，出生地鸡鸣驿）
//	830.822  引导链尾 1346 完成簇               70.388  C2S m972 [5]
//	831.365  m8 → m104 [玩家, 472, 0]           70.428  回家任务 28111 接取簇
//	893.655  C2S m806 [472]                             → 车夫任务 1647 接取簇
//	893.703  CantBeAttack=0 → CantMove=0 → m107          → 0x10 RelivePositon=
//	         → 回家任务 34096 接取簇                             "4,693.908,…,ui_pos_ReliveCJ100101"
//	         → 车夫任务 1648 接取簇             70.4xx  … → 0x0C → 0x0B 出生地
//	         → 0x10 RelivePositon=
//	            "17,915.753,…,ui_pos_ReliveCJ101702"
//	893.750  0x0C → 0x0B 出生地
//
// 两条线同一口径：出图那一拍按出生地发「回家任务 → 车夫任务」、落出生地属地
// 复活点、切进出生地。流程全在触发器配置里（数据根 ini/event/trigger_default.xml；
// 词汇见 triggerext.go）：
//
//	再战江湖  player:OnGuideChoice{5} → guide_skip
//	            （任务接取 → 复活点 → 完成位 → 奖励 → 入江湖 → scene goto birthplace）
//	初出茅庐  引导链尾 1346 交掉 → player:OnGuideFinish → guide_end（movie play 472）
//	            → player:OnMovieEnd{472} → guide_end_done
//	            （任务接取 → 复活点 → scene goto birthplace）
//
// 这里只有两件事：发哪两张的判据，与 OnGuideFinish 的发射点。
//
// 「固定发放」按出生地取（剧本 → 出生地 books.ini → 该出生地的那两张），看任务
// 目录认，不写死（guideFixedOf）。触发器 task accept 行里写的任务号若属于这两族，
// 按玩家出生地换发同族那一张（guideResolveFixed）——配置里写抓包样本那一套即可：
//
//	剧本      出生地    场景   回家任务                车夫任务
//	book1/3   千灯镇    1     24105 近乡情怯→24001   1646 初入江湖
//	book2/8   烟雨庄    3     22096 生死一线→22001   1645
//	book4     成都      17    34096 近乡情怯→34001   1648
//	book5     鸡鸣驿    4     28111 近乡情怯→28001   1647
//	book6     洛阳      16    （数据里两张都没有）
//
// 官服在 1346 完成簇还冻结玩家并挂 buf_musejuben_yindao、收尾影像前更新
// FinishFreshmanRecStr（新手进度记录串）——本服不冻结、不建模这两个 buff 与
// 进度串（与接取影像的口径一致），没有做。

import (
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/taskdata"
)

// guideLineMain 主线任务线（accept_rec_line）：回家任务所在线。
const guideLineMain = 1

// guideFixedTasks 一个出生地的固定发放（0＝数据里这一出生地没有这一张）。
type guideFixedTasks struct {
	home     int // 回家任务：主线开场，后继落在出生地（近乡情怯 → 鬼魅黑影）
	coachman int // 车夫初始任务：进门派的前置，交予车夫（初入江湖）
}

// guideCoachmanTask 车夫初始任务的判据：引导线的链根，没有接取 NPC，交付给车夫
// （Trans 族：Transbron04A / Transcity05D …）。
func guideCoachmanTask(task taskdata.Task) bool {
	return task.ChainRoot && task.AcceptMenuKey == "" && task.Line == taskdata.LineGuide &&
		task.AcceptNpc == "" && strings.HasPrefix(strings.ToLower(task.SubmitNpc), "trans")
}

// guideHomeScene 回家任务的判据：主线的链根，自动提交，不经过 NPC（交互步点的是
// 出生地里的场景事件 NPC），后继是出生地主线的第一张。返回后继的交付场景——
// 回家任务落在哪个出生地（0＝不是回家任务）。
func guideHomeScene(catalog *taskdata.Catalog, task taskdata.Task) int {
	if !task.ChainRoot || task.AcceptMenuKey != "" || task.Line != guideLineMain || !task.AutoSubmit ||
		task.AcceptNpc != "" || task.SubmitNpc != "" || task.AutoAcceptID <= 0 {
		return 0
	}
	next, _ := catalog.TaskByID(task.AutoAcceptID)
	return next.SubmitScene
}

// guideFixedOf 出生地场景号 → 该出生地的回家任务与车夫任务。两张都是链根，只在
// 链根里认；同族多张命中取任务号最小的。nil 目录安全（两张都没有）。
func guideFixedOf(catalog *taskdata.Catalog, scene int) guideFixedTasks {
	var out guideFixedTasks
	if scene <= 0 {
		return out
	}
	for _, task := range catalog.ChainRootsFor(false) {
		if out.coachman == 0 && task.SubmitScene == scene && guideCoachmanTask(task) {
			out.coachman = task.ID
		}
		if out.home == 0 && guideHomeScene(catalog, task) == scene {
			out.home = task.ID
		}
	}
	return out
}

// guideFixed 玩家出生地的固定发放（剧本 → 出生地 → 场景号）。
func (s *Server) guideFixed(pl *Player) guideFixedTasks {
	place := s.guideBirthplace(pl)
	return guideFixedOf(s.npcTaskCatalogOf(), s.sceneGlobalIndexOf(place.Resource))
}

// guideResolveFixed 触发器 task accept 行的任务号按出生地换发同族任务：配置里写
// 的若是某一个出生地的车夫任务 / 回家任务（guide_skip 的 1647,28111 是鸡鸣驿那
// 一套），就换成本出生地的那一张；本出生地没有同族任务的（洛阳）去掉——别把
// 鸡鸣驿的回家任务发给洛阳人。其余任务号原样保留。
func (s *Server) guideResolveFixed(pl *Player, ids []int) []int {
	catalog := s.npcTaskCatalogOf()
	if catalog == nil {
		return ids
	}
	fixed := s.guideFixed(pl)
	out := make([]int, 0, len(ids))
	for _, id := range ids {
		if task, ok := catalog.TaskByID(id); ok {
			switch {
			case guideCoachmanTask(task):
				id = fixed.coachman
			case guideHomeScene(catalog, task) != 0:
				id = fixed.home
			}
		}
		if id > 0 {
			out = append(out, id)
		}
	}
	return out
}

// guideChainTail 引导链尾：是别的引导任务的后继（链式目标）、自己没有后继——
// 引导链从根一路走到头的最后一张（1346）。链根（1340/1339）与有后继的中间环
// 都不是。
func guideChainTail(task taskdata.Task) bool {
	return task.IsGuide && task.ChainDriven && task.AutoAcceptID == 0 && len(task.NextTasks) == 0
}

// guideLeaveDue 引导已办结、人却还在新手副本里（收尾影像在播 / 出图在途 / 断线
// 重登）。就绪收尾据此补发 OnGuideFinish，链根进场自动接取据此不接。
func guideLeaveDue(pl *Player) bool {
	return pl.haveRoleState && pl.roleState.GuideFinished && guideSceneOf(pl)
}

// guideFinish 引导链尾交掉：办结引导（档内 GuideFinished），约半秒后发
// player:OnGuideFinish——收尾影像、固定发放、出图由触发器配置接手（官服
// 830.822 完成簇 → 831.365 m104 [472]）。只有身在新手副本才算——链尾的完成位
// 是建号种子，GM 补交、别的场景里交掉都不触发；AI 玩家不支持跨场景传送，不办结
// （照旧留在副本里）。调用方持 taskMu。
func (s *Server) guideFinish(pl *Player, task taskdata.Task) {
	if pl.bot != nil || pl.roleState.GuideFinished || !guideSceneOf(pl) || !guideChainTail(task) {
		return
	}
	pl.roleState.GuideFinished = true
	s.guideEndSchedule(pl)
	s.trace("npc task guide: 引导链尾 %d 交掉，新手引导办结 client=%d", task.ID, pl.Conn1)
}

// guideEndSchedule 办结事件排到约半秒后（官服 1346 完成簇 830.822 → 影像
// 831.365）。链尾交掉与断线重登的就绪收尾共用。
func (s *Server) guideEndSchedule(pl *Player) {
	// 定时器协程上不碰玩家状态：投回事件循环（serialize.go）。
	s.afterReal(npcTaskMovieDelay, func() {
		s.onEventLoop(func() { s.guideEndDue(pl) })
	})
}

// guideEndDue 办结事件到期：还有影像在播（链尾恰好在上一场影像的收尾簇里交掉）
// 就过半秒再看——影像有 m806 / 位移 / 超时三种收尾，不会一直占着；没有就在
// taskMu 里发 player:OnGuideFinish（行为链里的任务接取要这把锁）。调用方不持
// taskMu。
func (s *Server) guideEndDue(pl *Player) {
	if pl.State != PlOnline {
		return
	}
	waiting := false
	s.npcTaskLocked(pl, func() {
		if !guideLeaveDue(pl) {
			return // 已经出图了（事件链办过 / GM 送走）
		}
		if pl.taskMovie != nil {
			waiting = true // movie play 一次只放一场：等这场收尾再发
			return
		}
		if report := s.firePlayerEventReported(pl, eventOnGuideFinish, nil); len(report.results) == 0 {
			s.trace("npc task guide: 引导已办结，但没有触发器接 player:OnGuideFinish——收尾影像 / 固定发放 / 出图都不办（检查 ini/event/trigger_default.xml 的 guide_end）client=%d",
				pl.Conn1)
		}
	})
	if waiting {
		s.guideEndSchedule(pl)
	}
}

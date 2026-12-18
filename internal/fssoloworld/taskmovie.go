package fssoloworld

// taskmovie.go 任务影像（主表 AcceptMovie → m104 [0/0, 影像号, 4]）的下发与
// 生命周期，按官服引导抓包（初始账号登陆-完整引导-女.pcapng，8032）定版。
//
// 引导链的「接取影像」不是一小段动画，而是一场**剧情副本**（客户端
// ini/movie/movie_clone003_<号>.ini → scenario 脚本：玩家被传到副本地点、
// 变成 NPC 演员、禁 ESC、结束后 restore_pos 传回原位；473 开场约 27 秒、
// 474 约 5 秒）。客户端进副本会清掉场景对象，所以官服在影像开始约 0.6 秒
// 后把视口内 NPC 的物化帧整批重发（33.486 m104 → 34.095 六帧 0x28），玩家
// 回到原位时 NPC 还在。只发影像不重发＝副本结束后 NPC 全没了（2026-11-26
// 真机「接取任务后目标 NPC 不见了」）。
//
// 官服时序：
//
//	  T+0.0    接取簇（官服同时置 CantMove/CantBeAttack=1 冻结玩家）
//	  T+0.5    m8 → m104 [0/0, 影像号, 4]
//	  T+1.1    m98 145 → 视口 NPC 物化帧重发
//	  影像结束  C2S m806 [影像号] → CantBeAttack=0 → CantMove=0 → m107
//	            →（初出茅庐线首场）操作模式引导 m704
//	            → 发 player:OnMovieEnd {影像号}（后续给任务 / 复活点 / 传送写在触发器
//	              配置里；引导收尾影像 472 之后接的就是出新手副本那一簇）
//
// 流程影像（不挂任务；触发器 movie play，triggerext.go）同一套在途态与收尾：m8 →
// m104 [玩家, 影像号, 0]（官服收尾影像 472 的形），结束后照发 player:OnMovieEnd
// ——「放完影像再给任务」的后续全在触发器配置里（guide_end / guide_end_done）。
//
// 本服差异：接取时不冻结（客户端不上报结束也不会把玩家卡住；影像期间的
// 位移上报不收编，等价于官服冻结时的服务端口径）；影像在途态有超时兜底，
// 行走态位移（state 7）视作玩家已不在副本里，立即结束在途态。
//
// 自动步（占位推进）在影像期间不推进，影像结束后接着走——官服 1341 的怪
// 物是在 474 影像结束之后才刷出来的。
//
// 开关：NINEYIN_TASK_MOVIE=off 不发接取影像（彻底不进副本）；
// NINEYIN_TASK_MOVIE_REPUSH_MS 影像后重发视口 NPC 的延迟（缺省 600，0＝不重发）。

import (
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/eventbus"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
	"github.com/lizhanyin/9yin-server-go/internal/taskdata"
)

// 客户端影像消息（client_custom_define.lua CLIENT_CUSTOMMSG_*_MOVIE）。
const (
	clientCustomBeforeEndMovie int32 = 805
	clientCustomEndMovie       int32 = 806
	clientCustomAgreeMovie     int32 = 807
)

// npcTaskMovieTimeout 影像在途态的超时兜底：客户端一直不上报结束时到点自动
// 收尾（官服最长的 472 约 62 秒，留足余量；测试可调短）。
var npcTaskMovieTimeout = rule.Duration("Task", "MovieTimeout", "MS", 3*time.Minute, "剧情影像播放的超时")

// taskMovieState 一次任务影像的在途态（Player.taskMovie；nil＝没有影像）。
type taskMovieState struct {
	movie      int
	started    time.Time
	resumeTask uint32 // 影像期间被压后的自动步所属任务（0＝无）
	// operateGuide 这场影像结束时要发操作模式引导（初出茅庐线的新手副本
	// 里、档内还没发过——第一场就是开场剧情演出 473）。
	operateGuide bool
}

// npcTaskMovieEnabled NINEYIN_TASK_MOVIE=off 关停任务影像。
func npcTaskMovieEnabled() bool {
	return strings.ToLower(strings.TrimSpace(os.Getenv("NINEYIN_TASK_MOVIE"))) != "off"
}

// npcTaskMovieRepushDelay 影像开始后重发视口 NPC 的延迟（官服 0.6 秒；0＝不重发）。
func npcTaskMovieRepushDelay() time.Duration {
	value := strings.TrimSpace(os.Getenv("NINEYIN_TASK_MOVIE_REPUSH_MS"))
	if value == "" {
		return 600 * time.Millisecond
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 0 {
		return 600 * time.Millisecond
	}
	return time.Duration(n) * time.Millisecond
}

// npcTaskMoviePlaying 玩家是否有任务影像在播。
func (s *Server) npcTaskMoviePlaying(pl *Player) bool {
	pl.taskMu.Lock()
	defer pl.taskMu.Unlock()
	return pl.taskMovie != nil
}

// npcTaskStartMovie 发影像：m8 → m104，置在途态，排视口重发与超时。调用方
// 持 taskMu。
func (s *Server) npcTaskStartMovie(pl *Player, task taskdata.Task) {
	if task.AcceptMovie <= 0 || pl.taskMovie != nil {
		return
	}
	pl.taskMovie = &taskMovieState{movie: task.AcceptMovie, started: time.Now(),
		operateGuide: s.npcOperateModeGuideDue(pl)}
	if closeTalk, err := entergen.TalkCloseFrame(); err == nil {
		s.sendToClient(pl, closeTalk)
	}
	frame, err := entergen.TaskAcceptMovieFrame(task.AcceptMovie)
	if err != nil {
		s.trace("npc task movie: 影像帧编码失败 %d: %v", task.AcceptMovie, err)
		pl.taskMovie = nil
		return
	}
	s.sendToClient(pl, frame)
	s.trace("npc task movie: 任务 %d 影像 %d 开始 client=%d", task.ID, task.AcceptMovie, pl.Conn1)
	if delay := npcTaskMovieRepushDelay(); delay > 0 {
		s.afterReal(delay, func() {
			if pl.State != PlOnline {
				return
			}
			s.npcTaskMovieRepush(pl, task.AcceptMovie)
		})
	}
	s.npcTaskMovieArmTimeout(pl, task.AcceptMovie)
}

// npcTaskMovieArmTimeout 影像在途态的超时兜底：到点影像还是这一场就自动收尾。
// 定时器协程上不碰玩家状态：投回事件循环（serialize.go）。调用方持 taskMu、
// 刚置好 pl.taskMovie。
func (s *Server) npcTaskMovieArmTimeout(pl *Player, movie int) {
	s.afterReal(npcTaskMovieTimeout, func() {
		s.onEventLoop(func() {
			if pl.State != PlOnline {
				return
			}
			s.npcTaskLocked(pl, func() {
				st := pl.taskMovie
				if st == nil || st.movie != movie || time.Since(st.started) < npcTaskMovieTimeout {
					return
				}
				s.trace("npc task movie: 影像 %d 超时未收到结束上报，自动收尾 client=%d", movie, pl.Conn1)
				s.npcTaskMovieEnd(pl, "超时")
			})
		})
	})
}

// npcTaskMoviePlay 起一场流程影像（不挂任务；触发器 movie play，triggerext.go）：
// 置在途态，m8 → m104 [玩家, 影像号, 0]，排超时兜底；收尾同任务影像
// （npcTaskMovieEnd：标志复位两帧 + m107 → player:OnMovieEnd）。不重发视口 NPC
// ——官服收尾影像 472（MovieMode=0，不出场景）之后没有重发。调用方持 taskMu、
// 已保证此刻没有影像在播。
func (s *Server) npcTaskMoviePlay(pl *Player, movie int) {
	pl.taskMovie = &taskMovieState{movie: movie, started: time.Now()}
	if closeTalk, err := entergen.TalkCloseFrame(); err == nil {
		s.sendToClient(pl, closeTalk)
	}
	frame, err := entergen.TaskMoviePlayFrame(pl.entergenIdentity(), movie)
	if err != nil {
		s.trace("npc task movie: 影像帧编码失败 %d: %v", movie, err)
		pl.taskMovie = nil
		return
	}
	s.sendToClient(pl, frame)
	s.trace("npc task movie: 影像 %d 开始 client=%d", movie, pl.Conn1)
	s.npcTaskMovieArmTimeout(pl, movie)
}

// npcTaskMovieRepush 影像开始后重发视口 NPC 的物化帧：客户端进副本会清掉
// 场景对象，官服在影像开始约 0.6 秒后整批重发。只重发服务端视口簿记里
// 仍可见的 NPC（与 npcReconcile 同一口径），不改簿记。
func (s *Server) npcTaskMovieRepush(pl *Player, movie int) {
	if !s.npcTaskMoviePlaying(pl) {
		return
	}
	pl.npcMu.Lock()
	scene, visible := pl.npcScene, pl.npcVisible
	pl.npcMu.Unlock()
	if scene == "" || len(visible) == 0 {
		return
	}
	catalog := s.sceneNPCCatalog(scene)
	spawns := make([]npcfeed.Spawn, 0, len(visible))
	for _, spawn := range catalog.spawns {
		// 死亡窗口内的不发（monster.go）：官服重发的是当时在场活着的对象。
		if visible[spawn.ObjectID] && !catalog.isDead(spawn.ObjectID) {
			spawns = append(spawns, spawn)
		}
	}
	if len(spawns) == 0 {
		return
	}
	spawns = sampleSpawns(applyResourceOverride(spawns), time.Now().UnixMilli())
	// 先发 0x0E 移除帧再重加：官服整批重发建立在客户端进副本自清对象
	// 的前提上（官服抓包重发前没有移除帧）；现行 fork 客户端对影像不清
	// 场景对象——盲重发一轮就在原位置叠一份（2026-11-28 真机「任务接
	// 取后原位置出现多个 NPC」，54905 抓包：473/474 两轮重发各 18 条同
	// ID 同坐标 0x28）。先删后加把重发做成幂等：客户端清没清都收敛为
	// 一份（移除不存在的对象是幂等 no-op）。
	for _, spawn := range spawns {
		s.sendToClient(pl, entergen.SceneRemoveObjectFrame(spawn.ObjectID, catalog.ownerOf(spawn.ObjectID)))
	}
	frames, err := npcfeed.Frames(spawns, npcForm())
	if err != nil {
		s.trace("npc task movie: 视口重发编码失败 client=%d: %v", pl.Conn1, err)
		return
	}
	for _, frame := range frames {
		s.sendToClient(pl, frame)
	}
	s.trace("npc task movie: 影像 %d 后重发视口 NPC %d 条（先删后加）client=%d", movie, len(spawns), pl.Conn1)
}

// npcTaskMovieEnd 影像收尾：清在途态，标志复位两帧 + m107，接上被压后的
// 自动步；初出茅庐线的首场影像（开场剧情演出）在这里发操作模式引导。末了发
// player:OnMovieEnd {影像号}——「放完影像再给任务 / 设复活点 / 传送」的后续写在
// 触发器配置里（triggerext.go）。调用方持 taskMu。
func (s *Server) npcTaskMovieEnd(pl *Player, how string) {
	st := pl.taskMovie
	if st == nil {
		return
	}
	pl.taskMovie = nil
	id := pl.entergenIdentity()
	for _, name := range []string{"CantBeAttack", "CantMove"} {
		if frame, err := entergen.TaskPlayerFlagFrame(id, name, 0); err == nil {
			s.sendToClient(pl, frame)
		}
	}
	if frame, err := entergen.TaskMovieEndFrame(); err == nil {
		s.sendToClient(pl, frame)
	}
	s.trace("npc task movie: 影像 %d 结束（%s，历时 %s）client=%d", st.movie, how, time.Since(st.started).Round(time.Second), pl.Conn1)
	if st.operateGuide {
		// 开场剧情演出结束 → 操作模式引导 m704（guide.go；官服在选择窗那一
		// 拍发，本服挪到这里）。超时／位移收尾同样算演出结束。
		s.npcOperateModeGuide(pl, "剧情演出结束")
	}
	if st.resumeTask != 0 {
		s.npcTaskAutoSteps(pl, st.resumeTask)
	}
	s.firePlayerEvent(pl, eventOnMovieEnd, eventbus.VarList{int32(st.movie)})
}

// handleMovieMsg C2S 影像消息：m806 [影像号] 影像结束 → 收尾簇；m805 将结束
// / m807 同意播放仅留痕。
func (s *Server) handleMovieMsg(pl *Player, message entergen.CustomInbound, sub int32) {
	movie := int32(0)
	if len(message.Values) >= 2 && message.Values[1].Type == 2 {
		movie = message.Values[1].Int32
	}
	if sub != clientCustomEndMovie {
		s.trace("npc task movie: 客户端影像消息 sub=%d 影像=%d（留痕）client=%d", sub, movie, pl.Conn1)
		return
	}
	s.npcTaskLocked(pl, func() {
		st := pl.taskMovie
		if st == nil {
			s.trace("npc task movie: 收到影像 %d 结束上报但没有在途影像 client=%d", movie, pl.Conn1)
			return
		}
		if movie != 0 && int32(st.movie) != movie {
			s.trace("npc task movie: 影像 %d 的结束上报与在途影像 %d 不符，忽略 client=%d", movie, st.movie, pl.Conn1)
			return
		}
		s.npcTaskMovieEnd(pl, "客户端上报结束")
	})
}

// npcTaskMovieDefer 影像在途时把任务的自动步压到影像结束后（返回 true＝已
// 压后，调用方不要再排推进）。调用方持 taskMu。
func (s *Server) npcTaskMovieDefer(pl *Player, taskID uint32) bool {
	st := pl.taskMovie
	if st == nil {
		return false
	}
	st.resumeTask = taskID
	return true
}

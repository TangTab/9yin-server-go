package fssoloworld

// events.go 九阴世界服的事件总线：官方 CEventCmdMnger/CEventBus 的 Go 面
// （internal/eventbus——2026-12-01 从 internal/fsgame 抽出，两个宿主各建一条，
// 六类注册面与分发语义同一份）。
//
// 宿主耦合两处，都在 newEventBus 里交回九阴侧：
//
//	类继承链上溯  九阴逻辑类树 logicclass（数据根 logic_class.xml：player →
//	             role …）；树缺席只按精确类名分发
//	心跳对象枚举  在线玩家（Players().Snapshot）
//
// 身份：Player 本就是 PERSISTID(conn1, conn2)——总线上的 self 用同一个值
// （playerEventID），eventPlayer 是官方 IKernel::GetGameObj 的对偶。
//
// 事件（类 player；前两个对齐官方 player 类生命周期，后两个是九阴扩展）：
//
//	OnEntry                  { }                       档装载完、进场帧未发（storeLoadEnter）；
//	                                                    静默：行为的帧丢弃，效果随进场 / 就绪
//	                                                    簇整推——只适合「登录准备」类规则
//	OnReady                   { }                       就绪簇尾（clientReady；切图重入不发）
//	OnLearnNeiGong            { id }                    新学一门内功书（抬上限不发）
//	OnNeiGongPointsChanged    { points, yin, yang, taiji }
//	                                                    内功点数四件真变了（学书 / 升层后）
//	OnLearnWuXue             { kind, id }               一本武学书写完（招式 / 内功 / 轻功书
//	                                                    通用；每本一次，抬上限也算）：kind＝
//	                                                    Skill / NeiGong / QingGong，id＝学会的
//	                                                    第一个。顿悟奖励等规则挂在它上面
//	                                                    （trigger.go；建号-05-轻功抓包）
//	OnGuideChoice            { step }                   引导场景里点了选择（4＝初出茅庐、5＝再战
//	                                                    江湖）。再战江湖整簇（任务接取→复活点→完成
//	                                                    位→奖励→入江湖）由触发器 guide_skip 配置发放
//	                                                    （triggerext.go；guide.go 只留流程）
//	OnCloneEnter             { dir, level }             进本成功（切图已排队；clonelua.go 双路
//	                                                    发射：总线＋clone/<目录> Lua 回调）
//	OnCloneNpcKilled         { configID }               副本内 NPC 死亡（推进判定之前）
//	OnCloneStageCleared      { stage }                  阶段组肃清（Lua 回调返回真值＝接管推进
//	                                                    节奏，默认引擎不再自动揭示下一组）
//	OnCloneColCleared        { colID, progress }        关通关（推进之后）
//	OnClonePass              { dir, level }             通关（收尾不受接管抑制）
//	OnCloneLeave             { dir, level }             离开／断线销毁之前
//
// 触发器管线挂在同一条总线上（trigger.go）。总线不分并发：注册在装配 / 首次
// 触发时，分发在事件循环上（收包协程、store 回执、就绪处理）。

import (
	"github.com/lizhanyin/9yin-server-go/internal/eventbus"
	"github.com/lizhanyin/9yin-server-go/internal/logicclass"
)

// player 类事件名。
const (
	eventClassPlayer            = "player"
	eventOnEntry                = "OnEntry"
	eventOnReady                = "OnReady"
	eventOnLearnNeiGong         = "OnLearnNeiGong"
	eventOnNeiGongPointsChanged = "OnNeiGongPointsChanged"
	eventOnLearnWuXue           = "OnLearnWuXue"
	eventOnGuideChoice          = "OnGuideChoice"
	eventOnCloneEnter           = "OnCloneEnter"
	eventOnCloneNpcKilled       = "OnCloneNpcKilled"
	eventOnCloneStageCleared    = "OnCloneStageCleared"
	eventOnCloneColCleared      = "OnCloneColCleared"
	eventOnClonePass            = "OnClonePass"
	eventOnCloneLeave           = "OnCloneLeave"
)

// playerEvents player 类上九阴侧会发的全部事件（触发器的「<族>」泛源按这张表
// 订阅；新增事件在这里登记一行）。
var playerEvents = []string{eventOnEntry, eventOnReady, eventOnLearnNeiGong, eventOnNeiGongPointsChanged,
	eventOnLearnWuXue, eventOnGuideChoice,
	eventOnCloneEnter, eventOnCloneNpcKilled, eventOnCloneStageCleared,
	eventOnCloneColCleared, eventOnClonePass, eventOnCloneLeave}

// newEventBus 九阴侧总线。
func newEventBus() *eventbus.Bus[*Server] {
	return eventbus.New[*Server](func(_ *Server, class string) (string, bool) {
		lc := logicclass.Resolve().Class(class)
		if lc == nil {
			return "", false
		}
		if lc.Parent == nil {
			return "", true // 根类：链到头
		}
		return lc.Parent.ID, true
	}, func(s *Server) []eventbus.PersistID {
		out := make([]eventbus.PersistID, 0)
		for _, pl := range s.players.Snapshot() {
			out = append(out, playerEventID(pl))
		}
		return out
	})
}

// events 九阴侧总线（New 装配；零值 Server 首次用到时懒建）。
func (s *Server) events() *eventbus.Bus[*Server] {
	s.eventsMu.Lock()
	defer s.eventsMu.Unlock()
	if s.eventBus == nil {
		s.eventBus = newEventBus()
	}
	return s.eventBus
}

// playerEventID 玩家在总线上的句柄（PERSISTID(conn1, conn2)）。
func playerEventID(pl *Player) eventbus.PersistID {
	return eventbus.MakePersistID(pl.Conn1, pl.Conn2)
}

// eventPlayer 官方 GetGameObj 对偶：句柄 → 在线玩家（不在＝nil）。
func (s *Server) eventPlayer(self eventbus.PersistID) *Player {
	return s.players.FindByConnect(self.ID(), self.Serial())
}

// firePlayerEvent 在 player 类上触发事件；返回命中的处理器数。首次触发时
// 装上触发器管线（trigger.go installTriggers）。
func (s *Server) firePlayerEvent(pl *Player, event string, args eventbus.VarList) int {
	if pl == nil {
		return 0
	}
	s.installTriggers()
	return s.events().FireEvent(s, eventClassPlayer, event, playerEventID(pl), eventbus.NullPersistID, args)
}

// firePlayerEntry player:OnEntry 的发射点专用（storeLoadEnter）：此刻档刚装载、
// 进场帧还没发、视图还没建——任何帧都早了。行为照常执行（改状态），帧收进暂存
// 后丢弃：效果随随后的进场簇 / 就绪簇整推下发（邮箱整表重放、View45 行集、
// 背包行都从 roleState 重建）。返回命中的处理器数。
func (s *Server) firePlayerEntry(pl *Player) int {
	n := 0
	s.collectFrames(pl, func() { n = s.firePlayerEvent(pl, eventOnEntry, nil) })
	return n
}

// neiGongChangedEvents 内功书集 / 层数变化后的统一收尾（学书、升层共用）：
// 经脉开穴与点数重推（jingMaiOnNeiGongChanged）→ 实力重算（syncPowerLevel）→
// 事件（neiGongEvents）。帧并入调用方的帧序（读条尾段 / 行级增量之后）。
func (s *Server) neiGongChangedEvents(pl *Player, learned []string) {
	synced := pl.jingMai.points // 变化前已同步的点数（jingMaiOnNeiGongChanged 才改它）
	s.jingMaiOnNeiGongChanged(pl)
	s.syncPowerLevel(pl)
	s.neiGongEvents(pl, learned, synced)
}

// neiGongEvents 内功变化的事件半边：learned 里每本新学的书发 OnLearnNeiGong
// （抬上限不算），内功点数四件与 synced 不同发 OnNeiGongPointsChanged。
// synced＝变化前已同步的点数（jingMai.points 缓存）。
func (s *Server) neiGongEvents(pl *Player, learned []string, synced ngPoints) {
	for _, id := range learned {
		s.firePlayerEvent(pl, eventOnLearnNeiGong, eventbus.VarList{id})
	}
	if now := pl.jingMai.points; now != synced {
		s.firePlayerEvent(pl, eventOnNeiGongPointsChanged, eventbus.VarList{now.phase, now.yin, now.yang, now.taiji})
	}
}

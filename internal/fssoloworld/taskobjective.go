package fssoloworld

// taskobjective.go 任务目标钩子：把玩家真正做了的事记进任务进度。
//
// 引导链之外的任务此前只有对话 / 剧情步是通的——杀怪步靠占位定时器
// （NINEYIN_TASK_STUB，taskrecord.go），收集步与用物步没有任何通路。这里挂
// 真实钩子，都在事件循环上跑，进度变更一律持 taskMu：
//
//	杀怪	击杀簇的最后一帧之后（hitNPC 与伤害结算两处）：已接任务的当前步是杀怪步
//	        且目标就是这只（步骤行 NpcId ＝ 摆放配置 ID，大小写不敏感）→ 记一次进度。
//	        帧序同官服击杀：task_ok → m18 [被杀目标]；任务帧走同一个战斗帧汇
//	        （Player.taskOut），排在死亡帧之后出线路。占位开关照旧——引导链任务的
//	        杀怪步在占位下仍定时推进，真打了就先记上，不会记两遍。
//	收集	进度＝背包里任务物品的件数（夹到目标次数、只增不减；taskCollectRecount）：
//	        入包两处（grantItemUnits / grantBagItemTraits）收尾对账、接取后、登录 /
//	        切图进场、提交前、开任务日志对账——不管物品是买的、生活职业采的、拾的
//	        还是任务给的。入包时 taskMu 已被占着的（任务奖励发的正好是另一个任务的
//	        收集物）记脏标，那段 npcTaskLocked 收尾时补。
//	收集来源	步骤行给了来源物件（CollectList.NpcId）的：点任务采集物（真表 128 条
//	        MineNpc、93 条没有对话服务的 CommonNpc 一类，taskCollectObject）或杀了来源
//	        怪（taskKillProgress）按掉落率（Droprate）给一件任务物品——入包帧 →
//	        m1 9645 → 任务帧；采集物采过撤场、隔摆放的刷新间隔回场。战斗类的来源
//	        只走击杀那一条。官服没有收集步的抓包样本。
//	前置	接取闸：前置任务（PreTaskLimit）满足才出接取行、对话接取才受理
//	        （npcTaskPreTasksDone——列了多个前置的是任一完成：真表 88 个多前置任务全是
//	        分支写法，官服抓包里大号 821 / 1313 / 1587 / 1477、小号 1309 / 1588 都只做了
//	        其中一条前置；其余接取限制不判）。链式 / 链根的服务端自动接取不设闸。
//	用物	msg31 这一件办成、效果帧发出之后（taskUseItemProgress）：已接任务的当前步是用物
//	        步且物品就是这件（步骤行 ItemID）→ 记一次进度（真表 1347 个用物步）。瞬时使用
//	        接在效果 / 扣件帧之后，带读条的接在读条收尾之后；读条断了的不记。专属受理
//	        分支（绑架迷药 / 坐骑 / 御风）不挂。

import (
	"math"
	"math/rand/v2"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/taskdata"
)

// taskRoll 掉落率掷点 [0, n)；测试可换定值。
var taskRoll = rand.IntN

// taskKillProgress 击杀挂钩（击杀簇之后、sink.flush 之前调；sink 给了就把任务帧并进
// 那个汇，nil＝直发）。AI 玩家补刀归它的生成者（掉落归属同一条口径）：任务帧经生成
// 者自己的汇、挂在战斗汇的收尾，仍排在死亡帧之后。
func (s *Server) taskKillProgress(killer *Player, f *npcFighter, sink *frameSink) {
	if f == nil {
		return
	}
	killer = s.botOwner(killer)
	if !taskHookReady(killer) {
		return
	}
	configID := strings.TrimSpace(f.spawn.ConfigID)
	if configID == "" {
		return
	}
	// 帧汇的受众必须是记进度的这个人：AI 玩家补刀时汇是机器人的（没有客户端），
	// 任务帧不能并进去。但也不能此刻直发生成者——那个汇还没 flush，死亡帧 / 击杀
	// 通告要等它 flush 才广播到生成者，直发就是任务帧抢在死亡帧前面（官服帧序是
	// task_ok → m18 排在死亡帧之后）。给生成者另起一个汇，挂在战斗汇的收尾下发。
	if sink != nil && sink.audience != killer {
		owner := s.sinkFor(killer)
		sink.afterFlush(owner.flush)
		sink = owner
	}
	s.npcTaskLocked(killer, func() {
		if len(killer.roleState.TaskTracks) == 0 {
			return
		}
		defer taskFramesVia(killer, sink)()
		catalog := s.npcTaskCatalogOf()
		target := entergen.Identity{ObjectID: f.spawn.ObjectID, OwnerID: f.spawn.OwnerID}
		var hit []uint32
		for _, id := range taskTrackIDs(killer) {
			_, track, step, ok := npcTaskCurrent(catalog, killer, id)
			if !ok || step.Subtype != taskdata.StepHunter || npcTaskStepDone(track, step) ||
				!strings.EqualFold(step.Key, configID) {
				continue
			}
			if s.npcTaskStepDone(killer, id, npcTaskStepTail{npc: target}) {
				hit = append(hit, id)
			}
		}
		if len(hit) > 0 {
			s.trace("npc task: 击杀 %s 记进任务 %v client=%d", configID, hit, killer.Conn1)
		}
		// 来源怪：收集步指定从这只身上拿任务物品的，杀了按掉落率给一件。
		var emit func([]byte, error)
		if sink != nil {
			emit = func(frame []byte, err error) { sink.pri(frame, err) }
		}
		var got []uint32
		for _, id := range taskTrackIDs(killer) {
			_, track, step, ok := npcTaskCurrent(catalog, killer, id)
			if !ok || !taskCollectFrom(step, track, configID) || taskBagCount(killer, step.Key) >= npcTaskStepMax(step) {
				continue
			}
			if given, _ := s.taskCollectGrant(killer, step, configID, emit); given {
				got = append(got, id)
			}
		}
		if len(got) > 0 {
			s.trace("npc task: 击杀 %s 给了任务物品，记进任务 %v client=%d", configID, got, killer.Conn1)
		}
	})
}

// taskUseItemProgress 用物挂钩（msg31 这一件办成、效果帧发出之后调；itemuse.go
// useItemOnce 的瞬时分支与 finishItemUse）：已接任务的当前步是用物步且物品就是这件
// （步骤行 ItemID，大小写不敏感）→ 记一次进度，记满走与杀怪相同的翻步 / 可提交 /
// task_ok 收尾（不在对话里，没有 m18）并接自动步。
func (s *Server) taskUseItemProgress(pl *Player, configID string) {
	if !taskHookReady(pl) || strings.TrimSpace(configID) == "" {
		return
	}
	s.npcTaskLocked(pl, func() {
		if len(pl.roleState.TaskTracks) == 0 {
			return
		}
		catalog := s.npcTaskCatalogOf()
		var hit []uint32
		for _, id := range taskTrackIDs(pl) {
			_, track, step, ok := npcTaskCurrent(catalog, pl, id)
			if !ok || step.Subtype != taskdata.StepUseItem || npcTaskStepDone(track, step) ||
				!strings.EqualFold(step.Key, configID) {
				continue
			}
			if s.npcTaskStepDone(pl, id, npcTaskStepTail{}) {
				hit = append(hit, id)
			}
		}
		if len(hit) > 0 {
			s.trace("npc task: 使用 %s 记进任务 %v client=%d", configID, hit, pl.Conn1)
		}
	})
}

// taskCollectRecount 收集步对账：已接任务的当前步是收集步的，进度记到背包里
// 该物品的件数（夹到目标次数、只增不减——件数回落不往回翻步，交任务时缺件
// 也照常提交，本仓口径）。件数没变不发帧；记满走与杀怪相同的翻步 / 可提交 /
// task_ok 收尾（没有 m18——不在对话里）。
//
// 触发：两处入包收尾（grantItemUnits / grantBagItemTraits——买、采、拾、开包、
// 奖励…都经它们）、接取后（背包里早就有的也算）、登录 / 切图进场（存档里的进度
// 是上次在线时的）、提交前、开任务日志。件数只增不减，多对一次账没有副作用。
func (s *Server) taskCollectRecount(pl *Player) {
	if !taskHookReady(pl) || pl.taskCollectHold {
		return
	}
	// 发放入包的调用链里有的已经持着 taskMu（任务奖励）——不重入；记一笔脏标，
	// 这段 npcTaskLocked 收尾时补对账（直接 Unlock 再 Lock 会把这段链的帧序冲散）。
	if !pl.taskMu.TryLock() {
		pl.taskCollectDirty = true
		return
	}
	defer pl.taskMu.Unlock()
	s.taskCollectRecountLocked(pl)
}

// taskCollectRecountLocked 同 taskCollectRecount；调用方持 taskMu。
func (s *Server) taskCollectRecountLocked(pl *Player) {
	if !taskHookReady(pl) || len(pl.roleState.TaskTracks) == 0 {
		return
	}
	catalog := s.npcTaskCatalogOf()
	var hit []uint32
	for _, id := range taskTrackIDs(pl) {
		_, track, step, ok := npcTaskCurrent(catalog, pl, id)
		if !ok || step.Subtype != taskdata.StepCollect || npcTaskStepDone(track, step) {
			continue
		}
		if s.npcTaskProgressTo(pl, id, npcTaskStepTail{}, taskBagCount(pl, step.Key)) {
			hit = append(hit, id)
		}
	}
	if len(hit) > 0 {
		s.trace("npc task: 收集对账记进任务 %v client=%d", hit, pl.Conn1)
	}
}

// taskCollectFrom 收集步的来源是否就是这只（当前步、未记满、来源指定且相符）。
func taskCollectFrom(step taskdata.Step, track *rolestate.TaskTrack, configID string) bool {
	return step.Subtype == taskdata.StepCollect && step.Source != "" && !npcTaskStepDone(track, step) &&
		strings.EqualFold(step.Source, configID)
}

// taskCollectObject 点击任务采集物（handleNPCObjectRequest 分流）：已接任务的
// 当前步是收集步、来源就是这个物件且背包里还没凑够 → 按掉落率给一件任务物品。
// 采过（给了东西，或采了没采到）物件撤场；背包放不下 / 物品没有目录条目时不撤
// （腾出空位再来）。返回是否按任务采集物处理了。
//
// 只管「点一下就能拿」的物件：战斗类（怪 / Boss——真表收集来源里 AttackNpc 418 条、
// BossNpc 11 条）的点选是选靶，东西得杀了才给（taskKillProgress）；不拦的话点一下
// 活怪就白拿一件、怪还会不带死亡帧地进死亡态撤场。采空待消失的不理；距离同摸尸 /
// 开箱（超距回 8932）。
func (s *Server) taskCollectObject(pl *Player, spawn npcfeed.Spawn) bool {
	if !taskHookReady(pl) || strings.TrimSpace(spawn.ConfigID) == "" || combatClass(spawn.Script) {
		return false
	}
	pl.npcMu.Lock()
	scene := pl.npcScene
	pl.npcMu.Unlock()
	exhausted := false
	if f := s.existingFighter(scene, spawn.ObjectID); f != nil && f.isDead() {
		exhausted = true
	}
	far := math.Hypot(pl.roleState.Position[0]-float64(spawn.X), pl.roleState.Position[2]-float64(spawn.Z)) > lootOpenMaxDistance
	handled, taken := false, false
	s.npcTaskLocked(pl, func() {
		if len(pl.roleState.TaskTracks) == 0 {
			return
		}
		catalog := s.npcTaskCatalogOf()
		for _, id := range taskTrackIDs(pl) {
			_, track, step, ok := npcTaskCurrent(catalog, pl, id)
			if !ok || !taskCollectFrom(step, track, spawn.ConfigID) {
				continue
			}
			handled = true
			if exhausted {
				break
			}
			if far {
				if frame, err := entergen.CustomMessageFrame(1, entergen.CustomInt(1), entergen.CustomString(gatherTipTooFar)); err == nil {
					s.sendToClient(pl, frame)
				}
				break
			}
			if taskBagCount(pl, step.Key) >= npcTaskStepMax(step) {
				s.taskCollectRecountLocked(pl) // 件数早够了只是行没跟上：对账即可
				break
			}
			given, miss := s.taskCollectGrant(pl, step, spawn.ConfigID, nil)
			taken = given || miss
			break // 一个物件只服务一个收集步
		}
	})
	if taken {
		s.taskCollectVanish(pl, spawn)
	}
	return handled
}

// taskCollectVanish 采过的任务采集物撤场：1 秒后 0x0E，隔摆放的刷新间隔回场
// （生活采集点同一套；没给刷新时间的回不来——与怪同口径）。
func (s *Server) taskCollectVanish(pl *Player, spawn npcfeed.Spawn) {
	pl.npcMu.Lock()
	scene := pl.npcScene
	pl.npcMu.Unlock()
	if f := s.fighterFor(scene, spawn); f != nil {
		s.exhaustGatherNode(f)
	}
}

// taskDropHit 收集步的掉落率判定：没给（0）＝必得；>1 当百分数（表里有 100 / 25
// 这种写法）。
func taskDropHit(rate float64) bool {
	if rate <= 0 {
		return true
	}
	if rate > 1 {
		rate /= 100
	}
	return rate >= 1 || taskRoll(1_000_000) < int(rate*1_000_000)
}

// taskCollectGrant 给一件任务物品：掷掉落率 → 入包 → m1 9645 → 对账。emit 给了
// 就把入包帧与提示也交给它（击杀路径：并进战斗帧汇），nil＝直发。given＝给了；
// miss＝采了没采到（掉落率没中）；两个都 false＝放不下 / 物品没有目录条目。
func (s *Server) taskCollectGrant(pl *Player, step taskdata.Step, source string, emit func([]byte, error)) (given, miss bool) {
	send := func(frame []byte, err error) {
		if err != nil {
			return
		}
		if emit != nil {
			emit(frame, nil)
			return
		}
		s.sendToClient(pl, frame)
	}
	if !taskDropHit(step.Drop) {
		s.trace("npc task: %s 没采到 %s（掉落率 %g）client=%d", source, step.Key, step.Drop, pl.Conn1)
		return false, true
	}
	pl.taskCollectHold = true // 入包帧与 9645 先出，任务帧随后（对账在下面显式做）
	granted := s.grantItemUnits(pl, step.Key, 1, "npc task: 收集 "+source, func(row rolestate.BagItem, _ string) {
		push, err := entergen.BagItemPushFrames(row)
		if err != nil {
			s.trace("npc task: %s 入包帧编码失败: %v", step.Key, err)
			return
		}
		for _, frame := range push {
			send(frame, nil)
		}
	})
	pl.taskCollectHold = false
	if !granted { // 目录缺席 / 背包放不下：留痕在 grantItemUnits；放不下提示腾空位
		if frame, err := lootBagFullFrame(); err == nil {
			send(frame, nil)
		}
		return false, false
	}
	if frame, err := entergen.TaskItemGainNotice(step.Key, 1); err == nil {
		send(frame, nil)
	} else {
		s.trace("npc task: 9645 帧编码失败: %v", err)
	}
	s.taskCollectRecountLocked(pl)
	return true, false
}

// taskBagCount 背包里某件的件数（与任务步骤行的拼写大小写不敏感）。
func taskBagCount(pl *Player, configID string) int {
	total := 0
	for i := range pl.roleState.BagItems {
		if strings.EqualFold(pl.roleState.BagItems[i].ConfigID, configID) {
			total += pl.roleState.BagItems[i].Amount
		}
	}
	return total
}

// taskHookReady 钩子的快速闸（不碰任务字段）：在线、有档。
func taskHookReady(pl *Player) bool {
	return pl != nil && pl.State == PlOnline && pl.haveRoleState
}

// taskTrackIDs 已接任务的号（拷贝：推进过程中链式接取会改这个切片）。
func taskTrackIDs(pl *Player) []uint32 {
	ids := make([]uint32, 0, len(pl.roleState.TaskTracks))
	for i := range pl.roleState.TaskTracks {
		ids = append(ids, pl.roleState.TaskTracks[i].TaskID)
	}
	return ids
}

// taskFramesVia 让这次推进产生的任务帧走战斗帧汇 sink（持 taskMu 期间调；
// 返回的函数在推进结束后调，恢复成进去之前的出口）。
func taskFramesVia(pl *Player, sink *frameSink) func() {
	prev := pl.taskOut
	pl.taskOut = sink
	return func() { pl.taskOut = prev }
}

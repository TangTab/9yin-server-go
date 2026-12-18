package fssoloworld

// taskspawn.go 任务刷怪（官服「任务触发生成」）：引导任务的杀怪步不再靠占位定时器，
// 按场景的任务触发摆放（npcfeed/taskspawn.go）给玩家现生成怪，杀了才记进度。
//
// 规则（数据驱动——各步的落点都出自新手副本 born_single_01 的摆放表与任务表）：
//
//	到点刷怪	这一步只摆了区域触发器（模板不是战斗类——1341 的 522：两个「无血条」
//	          CommonNpc，其中一个在 (172,6,-124)，正是追踪文案 hunterinfo_522 里
//	          「打手」超链接指的位置），怪本身（打手 NpcBorn003011）不在摆放表里。
//	          玩家在任一个触发器里停下（平面距离 ≤ radius，没给按 5 米）时按猎杀行
//	          现合成 Count 只、围着触发器中心刷出来；一轮只刷一次。
//	          认「停下」不认「路过」：追踪栏的自动寻路从赵子亟那边跑向 (172,6,-124)，
//	          直线正好穿过另一个触发器 museborn_ydtx_2 的圆——跑着过去就刷的话打手
//	          落在半道上，人跑到指定位置反而看不到怪。
//	          站定之后不是马上出怪（官服 1341 那一场：177.3 秒停住 → 191.2 秒横幅
//	          「有村民从村口大门逃出来了，快去保护」→ 194.1 秒打手出现）：出怪前
//	          taskSpawnCueLead 发一次 on_task_wait、出怪后发 on_task_spawn，演出
//	          （村民逃、打手去追打）由任务脚本在这两个钩子里排（npcduellua.go；
//	          lua/task/task1341.lua）。中途挪开就作废重计。
//	步骤怪	这一步在场景里摆了猎杀行要的那只怪（模板是战斗类）：1341 的 518＝迟谷
//	          摆在湖滩 (155,5.7,-101)、1343 的 519 护院×3 与 520 韩枫、1346 的 521
//	          崔仁兴、1349 的 534 木桩。这一步成为当前步就刷在摆点上；怪带着自己的
//	          警戒范围（迟谷 WakeupRange 40），玩家进了范围它会打过来。同一步里摆的
//	          别的可打行（521 的杀手×8）随目标一起刷，杀了不记进度。
//
// 摆了可打的行、却不是猎杀行要的那只（1343 的 523：目标是 cantsuccess，摆的是燃烧的
// 房子）不算刷得出——杀了也记不上。同时摆了怪和触发器的步骤（518）按怪走：官服文案
// 是「迟谷出现在湖滩」，怪就摆在湖滩；拿触发器当闸的话，玩家不路过那一片就永远不刷。
//
// 放开范围：缺省 1341「营救村民」与 1343「攻克救火」（官服流程都对过。1341：进触发器物化
// 打手 → 打手死后约 3 秒迟谷出现在湖滩摆点。1343：接取后 4.3 秒三只护院出现在屋顶三个
// 摆点 → 用暗器击杀 → 与 NPC 3042 对话领水桶 → 灭火（523 占位）→ 韩枫出现在摆点；完整
// 引导-女 309.3 接取 / 313.7 护院 / 402.1 韩枫。2026-12-13 起 1343 缺省放开，此前只放
// 1341、1343 整场占位——第二段领了暗器之后屋顶不出怪就是这个原因）。链上其余杀怪步
//（1346 / 1349）数据同构、规则通用，但官服那几场是带 NPC 助手的剧情战（1346 是八个
// 杀手＋崔仁兴），没对过之前照旧占位；NINEYIN_TASK_SPAWN_TASKS 追加任务号（guide＝全部
// 引导链任务）。刷不出来的杀怪步（没摆、没有猎杀目标、刷失败）照旧走占位推进
//（NINEYIN_TASK_STUB）。开关 NINEYIN_TASK_SPAWN=off 整块关停。AI 玩家不走这条路（它们
// 不会走到点上、也不打任务怪）。真怪在场时下线＝这一场作废、重登到接取 NPC 重置
//（taskreset.go）。
//
// 怪的强度：战斗行按 NPC 模板行的等级对齐（taskSpawnLeveled；npcfeed/levelstats.go）。
// 打手 / 护院是 1 级、迟谷 9 级，FightID 都指 280（61 级的尉迟九骏，血 38056）——官服
// 抓包里它们是各自等级的标准强度（51 / 126 血）。NINEYIN_NPC_LEVEL_STATS=off 关掉
// 对齐（战斗行原值）。
//
// 对象与可见性：与 GM 训练木桩 / 踢馆怪同一条动态对象路（对象号现取、登记进
// dynamic、只对本人物化、击杀走同一条战斗链）；都是一次性对象——尸体停留按模板
// DestroyTime 走、期满注销，不走摆放怪的重生（那条路按场景目录重物化）。刷出来的
// 不够这一步杀的（摆的目标比 Count 少、刷失败几只、漏记）由会话隔 taskSpawnRespawn
// 再刷一轮。进度由 taskKillProgress 按「猎杀行 NpcId＝被打死的怪」记。步骤过了
// （记满 / 交任务 / 放弃 / 失败）或玩家切图 / 下线就撤：还活着的发 0x0E 注销，尸体
// 留给清尸流程。
//
// 对账挂在 npcTaskLocked 段尾（任务状态变更的必经处）：按「每个在做任务的当前步」
// 重算。击杀簇里（任务帧汇还没下发）对账推到汇的收尾——此刻刷 / 撤的帧会抢在
// 死亡帧与任务帧前面（taskKillProgress 的帧序注释）。「停下」与「重刷」看两个地方：
// 位移上报（taskSpawnOnMove）与每秒一眼（taskSpawnTick，客户端站着不动时不一定
// 持续上报）。

import (
	"errors"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
	"github.com/lizhanyin/9yin-server-go/internal/script"
	"github.com/lizhanyin/9yin-server-go/internal/taskdata"
)

// 开关环境变量。
const (
	// taskSpawnEnv off＝任务杀怪步全部回到占位推进。
	taskSpawnEnv = "NINEYIN_TASK_SPAWN"
	// taskSpawnTasksEnv 放开真刷怪的任务号（逗号分隔；guide＝全部引导链任务）。
	taskSpawnTasksEnv = "NINEYIN_TASK_SPAWN_TASKS"
	// npcLevelStatsEnv off＝任务怪的战斗行不按等级对齐（战斗行原值）。
	npcLevelStatsEnv = "NINEYIN_NPC_LEVEL_STATS"
	// taskSpawnWaitEnv 到点站定之后多久出怪（秒；0＝站定就刷）。只管「围着触发器
	// 现合成」的那类步骤。
	taskSpawnWaitEnv = "NINEYIN_TASK_SPAWN_WAIT"
)

// taskSpawnDefaultTasks 缺省放开真刷怪的任务（见文件头「放开范围」）。
const taskSpawnDefaultTasks = "1341,1343"

func taskSpawnEnabled() bool { return os.Getenv(taskSpawnEnv) != "off" }

// taskSpawnWants 这个任务放没放开真刷怪。
func taskSpawnWants(task taskdata.Task) bool {
	list := strings.TrimSpace(os.Getenv(taskSpawnTasksEnv))
	if list == "" {
		list = taskSpawnDefaultTasks
	}
	if strings.EqualFold(list, "guide") {
		return true
	}
	for _, field := range strings.Split(list, ",") {
		if id, err := strconv.Atoi(strings.TrimSpace(field)); err == nil && id == task.ID {
			return true
		}
	}
	return false
}

var (
	// taskSpawnTriggerRadius 触发器行没给 radius 时的判定半径（米）。
	taskSpawnTriggerRadius = rule.Float("Task", "TriggerRadius", "Value", 5.0, "触发器行没给 radius 时的判定半径（米）")
	// taskSpawnRing 现合成的怪围着触发器中心站开的半径（米）。
	taskSpawnRing = rule.Float("Task", "Ring", "Value", 3.0, "现合成的怪围着触发器中心站开的半径（米）")
	// taskSpawnCap 一步最多刷几只（摆放行再多也只刷这么多）。
	taskSpawnCap = dummySpawnMax
	// taskSpawnRespawn 同一步两轮刷怪的最短间隔：刷出来的怪都没了、这一步还没记满
	// （摆的目标比 Count 少、刷失败几只、漏记、被别的通路清掉），到点再刷一轮，
	// 任务不至于卡在这一步。
	taskSpawnRespawn = rule.Duration("Task", "Respawn", "MS", 30*time.Second, "同一步两轮刷怪的最短间隔：刷出来的怪都没了、这一步还没记满")
	// taskSpawnDwell 位移上报这一道的「停下」时限：距上一次换位置过了这么久、这期间
	// 挪动不到 taskSpawnRestMove。客户端站着时约半秒一条停步上报。
	taskSpawnDwell = rule.Duration("Task", "Dwell", "MS", 400*time.Millisecond, "位移上报这一道的「停下」时限：距上一次换位置过了这么久、这期间挪动不到 taskSpawnRestMove")
	// taskSpawnIdleDwell 每秒一眼那一道的「停下」时限：没有位移上报佐证，要长一些。
	taskSpawnIdleDwell = rule.Duration("Task", "IdleDwell", "MS", 1500*time.Millisecond, "每秒一眼那一道的「停下」时限：没有位移上报佐证，要长一些")
	// taskSpawnRestMove 挪出这么远（米）就算还在走——慢走 1.5 米/秒，两条上报就超了。
	taskSpawnRestMove = rule.Float("Task", "RestMove", "Value", 0.3, "挪出这么远（米）就算还在走——慢走 1.5 米/秒，两条上报就超了")
	// taskSpawnWaitDefault 玩家停住之后多久出怪：官服 1341 那一场玩家 177.3 秒在触发
	// 器圆心停住（客户端停步上报）、194.1 秒打手出现，隔 16.8 秒（任务表里没有这个
	// 时长，是演出脚本的延时）。计时从停住那一下起算，不含「认出停下」的时限。
	taskSpawnWaitDefault = rule.Duration("Task", "WaitDefault", "MS", 16800*time.Millisecond, "玩家停住之后多久出怪：官服 1341 那一场玩家 177.3 秒在触发器圆心停住（客户端停步上报）、194.1 秒打手出现，隔 16.8 秒（任务表里没有这个时长，是演出脚本的延时）")
	// taskSpawnCueLead 出怪前多久发 on_task_wait（官服横幅 191.2 秒，在出怪前 2.9 秒）。
	taskSpawnCueLead = rule.Duration("Task", "CueLead", "MS", 2900*time.Millisecond, "出怪前多久发 on_task_wait（官服横幅 191.2 秒，在出怪前 2.9 秒）")
)

// taskSpawnWait 到点出怪的等待时长（NINEYIN_TASK_SPAWN_WAIT 秒；0＝不等）。
func taskSpawnWait() time.Duration {
	raw := strings.TrimSpace(os.Getenv(taskSpawnWaitEnv))
	if raw == "" {
		return taskSpawnWaitDefault
	}
	seconds, err := strconv.ParseFloat(raw, 64)
	if err != nil || seconds <= 0 {
		return 0
	}
	return time.Duration(seconds * float64(time.Second))
}

// taskSpawnTrigger 区域触发器（平面圆）。
type taskSpawnTrigger struct {
	x, y, z float64
	radius  float64
}

// taskSpawnSynth 没有步骤怪时按猎杀行现合成的怪。
type taskSpawnSynth struct {
	configID string
	count    int
}

// taskSpawnPlan 一个杀怪步在玩家所在场景的刷怪方案。
type taskSpawnPlan struct {
	monsters []npcfeed.Spawn    // 步骤怪：猎杀目标在前、护驾在后；对象号未定
	triggers []taskSpawnTrigger // 区域触发器；有它的步骤要玩家走到点上停下才刷
	synth    *taskSpawnSynth    // 没有步骤怪：按猎杀行现合成，围着触发器刷
}

// taskSpawnSession 一个任务当前杀怪步的刷怪进行态（Player.taskSpawns；nil＝没有）。
type taskSpawnSession struct {
	step  int    // 步骤域行号（Step.Index）
	scene string // 摆放目录名
	plan  taskSpawnPlan
	// spawned 这一轮已经刷出来了；failed 刷失败——这一步回到占位推进。
	spawned, failed bool
	objects         []uint32  // 已生成的对象号
	respawnAt       time.Time // 怪都没了且步未满时，这之后可以再刷一轮
	// restAt / restX / restZ 玩家上一次「换位置」的时刻与位置（到点刷怪判「停下」用；
	// 零值＝还没看过）。
	restAt time.Time
	restX  float64
	restZ  float64
	// waitCued / waited 到点等待：出怪前那一拍（on_task_wait）发过没有；这一轮等过
	// 没有（重刷的一轮不再等）。
	waitCued, waited bool
}

// taskSpawnPlanOf 杀怪步在 scene 里的刷怪方案；刷不出来返回 false。
//
// 步骤怪里必须有一只是猎杀行要的那只（NpcId）——杀了它才记得上进度。摆放表里
// 也有挂在这一步、却不是猎杀目标的可打行：521 的杀手八只（目标是崔仁兴）、523 的
// 燃烧的房子（目标写的是 cantsuccess，不是真怪）。前者随目标一起刷（护驾），后者
// 没有目标可杀就不算刷得出，照旧占位推进。
func (s *Server) taskSpawnPlanOf(scene string, task taskdata.Task, step taskdata.Step) (taskSpawnPlan, bool) {
	if !taskSpawnEnabled() || !task.IsGuide || !taskSpawnWants(task) || step.Subtype != taskdata.StepHunter || scene == "" {
		return taskSpawnPlan{}, false
	}
	var plan taskSpawnPlan
	var escorts []npcfeed.Spawn
	for _, ts := range s.sceneNPCCatalog(scene).taskSpawnsFor(step.Index) {
		if ts.StepType != npcfeed.TaskSubTypeHunter {
			continue
		}
		if !attackable(ts.Spawn) {
			if !combatClass(ts.Script) { // 非战斗类的行＝区域触发器
				radius := float64(ts.Radius)
				if radius <= 0 {
					radius = taskSpawnTriggerRadius
				}
				plan.triggers = append(plan.triggers, taskSpawnTrigger{x: float64(ts.X), y: float64(ts.Y), z: float64(ts.Z), radius: radius})
			}
			continue
		}
		if strings.EqualFold(ts.ConfigID, step.Key) {
			plan.monsters = append(plan.monsters, ts.Spawn)
		} else {
			escorts = append(escorts, ts.Spawn)
		}
	}
	if len(plan.monsters) > 0 {
		plan.monsters = append(plan.monsters, escorts...)
		plan.monsters = plan.monsters[:min(len(plan.monsters), taskSpawnCap)] // 目标排在护驾前面，截断只截护驾
		return plan, true
	}
	if len(plan.triggers) == 0 || !s.taskSpawnSynthOK(step.Key) {
		return taskSpawnPlan{}, false
	}
	plan.synth = &taskSpawnSynth{configID: strings.TrimSpace(step.Key), count: npcTaskStepMax(step)}
	return plan, true
}

// taskSpawnSynthOK 猎杀行要的怪能不能现合成（模板在、可打）。
func (s *Server) taskSpawnSynthOK(configID string) bool {
	configID = strings.TrimSpace(configID)
	root := npcfeed.ResolveRoot()
	if configID == "" || root == "" {
		return false
	}
	templates, combat, err := npcfeed.LoadStore(root)
	if err != nil {
		return false
	}
	spawn, err := npcfeed.SpawnFromTemplate(templates, combat, configID, nil, nil, 0, 0, 0, 0, 0)
	return err == nil && attackable(spawn)
}

// taskSpawnable 这一步此刻刷得出真怪（这一步刷失败过的除外）：刷得出就不再占位推进。
// 要人已经进场（视口簿记建好才有地方物化）。调用方持 taskMu。
func (s *Server) taskSpawnable(pl *Player, task taskdata.Task, step taskdata.Step) bool {
	if pl.bot != nil {
		return false
	}
	scene := playerScene(pl)
	if scene == "" || !s.npcEntered(pl) {
		return false
	}
	if ss := pl.taskSpawns[uint32(task.ID)]; ss != nil && ss.failed && ss.step == step.Index && ss.scene == scene {
		return false
	}
	_, ok := s.taskSpawnPlanOf(scene, task, step)
	return ok
}

// npcEntered 玩家的场景视口簿记建好了没（sceneNPCEnter 落地之后）。
func (s *Server) npcEntered(pl *Player) bool {
	pl.npcMu.Lock()
	defer pl.npcMu.Unlock()
	return pl.npcVisible != nil
}

// ---- 对账 ----

// taskSpawnReconcile 任务刷怪对账：任务状态变了之后调（npcTaskLocked 段尾、进场）。
// 调用方持 taskMu、在事件循环上。击杀簇里（任务帧汇还没下发）推到汇的收尾再做——
// 汇一次只下发一次，同一个汇只排一回。
func (s *Server) taskSpawnReconcile(pl *Player) {
	if !taskSpawnEnabled() || !pl.haveRoleState || pl.State != PlOnline || pl.bot != nil || s.sceneSwitchInFlight(pl) {
		return
	}
	if pl.taskOut != nil {
		if pl.taskSpawnFlushSink != pl.taskOut {
			pl.taskSpawnFlushSink = pl.taskOut
			pl.taskOut.afterFlush(func() {
				s.npcTaskLocked(pl, func() {
					pl.taskSpawnFlushSink = nil
					s.taskSpawnReconcile(pl) // 重走一遍前置判断：汇下发那一刻人可能已经不在线 / 在切图
				})
			})
		}
		return
	}
	s.taskSpawnSync(pl)
}

// taskSpawnSync 按「每个在做任务的当前步」重算：该有会话的建起来，步骤过了的撤掉。
// 建会话这一下人已经站在触发器里的（重登 / 接取时就在里面）当场刷；其余「到点」
// （走进触发器、停下）与「重刷」交给 taskSpawnPoll。调用方持 taskMu。
func (s *Server) taskSpawnSync(pl *Player) {
	scene := playerScene(pl)
	catalog := s.npcTaskCatalogOf()
	keep := map[uint32]bool{}
	if scene != "" && s.npcEntered(pl) && catalog != nil {
		for _, id := range taskTrackIDs(pl) {
			task, _, step, ok := npcTaskCurrent(catalog, pl, id)
			if !ok {
				continue
			}
			// 刷失败过的只压住它失败的那一步：占位推进翻到下一步之后，这一步照常建会话。
			if ss := pl.taskSpawns[id]; ss != nil && ss.failed && ss.step == step.Index && ss.scene == scene {
				keep[id] = true // 留在表里占位，这一步按占位推进
				continue
			}
			plan, spawnable := s.taskSpawnPlanOf(scene, task, step)
			if !spawnable {
				continue
			}
			ss := pl.taskSpawns[id]
			fresh := ss == nil || ss.step != step.Index || ss.scene != scene
			if fresh {
				if ss != nil {
					s.taskSpawnDespawn(pl, ss)
				}
				ss = &taskSpawnSession{step: step.Index, scene: scene, plan: plan}
				if pl.taskSpawns == nil {
					pl.taskSpawns = map[uint32]*taskSpawnSession{}
				}
				pl.taskSpawns[id] = ss
			}
			keep[id] = true
			if pl.taskMovie != nil {
				continue // 任务影像在播：官服的怪是影像结束后才刷的；影像收尾会对账
			}
			if ss.spawned || (ss.plan.synth != nil && !fresh) {
				continue // 在场上 / 等玩家到点停下：都由 taskSpawnPoll 放行
			}
			s.taskSpawnFire(pl, id, ss, pl.roleState.Position)
		}
	}
	for id, ss := range pl.taskSpawns {
		if !keep[id] {
			s.taskSpawnDespawn(pl, ss)
			delete(pl.taskSpawns, id)
		}
	}
}

// taskSpawnOnMove 玩家位移之后（position.go absorbPlayerPosition）。位移上报很密，
// 没有会话直接返回。调用方在事件循环上。
func (s *Server) taskSpawnOnMove(pl *Player, pos [4]float64) {
	if !taskSpawnEnabled() {
		return
	}
	pl.taskMu.Lock()
	defer pl.taskMu.Unlock()
	if len(pl.taskSpawns) == 0 || pl.State != PlOnline {
		return
	}
	s.taskSpawnPoll(pl, pos, taskSpawnDwell)
}

// taskSpawnTick 每秒一眼（timerCheck）：到点刷怪的会话等玩家停下，客户端站着不动、
// 不持续上报时也到得了；漏记的重刷到点也在这里放行。
func (s *Server) taskSpawnTick() {
	if !taskSpawnEnabled() {
		return
	}
	for _, pl := range s.players.Snapshot() {
		if pl.State != PlOnline || pl.bot != nil {
			continue
		}
		pl.taskMu.Lock()
		if len(pl.taskSpawns) != 0 {
			s.taskSpawnPoll(pl, pl.roleState.Position, taskSpawnIdleDwell)
		}
		pl.taskMu.Unlock()
	}
}

// taskSpawnPoll 位移上报 / 每秒一眼之后逐个会话看：刷出来的怪都没了、间隔也到了的
// 放行再刷一轮；到点刷怪的要玩家在触发器里停下（停下的时限见 dwell）。
// 调用方持 taskMu。
func (s *Server) taskSpawnPoll(pl *Player, pos [4]float64, dwell time.Duration) {
	now := time.Now()
	for _, id := range taskTrackIDs(pl) {
		ss := pl.taskSpawns[id]
		if ss == nil || ss.failed || pl.taskMovie != nil {
			continue
		}
		if ss.spawned {
			if now.Before(ss.respawnAt) || s.taskSpawnAnyAlive(ss) {
				continue
			}
			ss.spawned = false // 怪都没了、这一步还没记满：到点放行再刷一轮
		}
		if ss.plan.synth != nil {
			// 计时只在两种情况下（重新）起头：还没看过站位、挪出过 taskSpawnRestMove。
			// 每秒一眼没等到时限不能续上——一眼一秒、时限一秒半，续上就永远到不了。
			if ss.restAt.IsZero() || math.Hypot(pos[0]-ss.restX, pos[2]-ss.restZ) >= taskSpawnRestMove {
				ss.restAt, ss.restX, ss.restZ = now, pos[0], pos[2]
				ss.waitCued = false // 挪过窝：等待重新计，横幅到点重发
			}
			if now.Sub(ss.restAt) < dwell {
				continue
			}
		}
		s.taskSpawnFire(pl, id, ss, pos)
	}
}

// taskSpawnFire 按会话的方案刷怪。到点刷怪的步骤要玩家此刻在触发器里，不在就等；
// 站定之后还要等满 taskSpawnWait（出怪前 taskSpawnCueLead 发一次 on_task_wait）；
// 其余的刷在摆点上。刷完发 on_task_spawn(player, taskid, step, npc…)。调用方持 taskMu。
func (s *Server) taskSpawnFire(pl *Player, taskID uint32, ss *taskSpawnSession, pos [4]float64) {
	spawns := ss.plan.monsters
	if ss.plan.synth != nil {
		inside := -1
		for i := range ss.plan.triggers {
			if t := &ss.plan.triggers[i]; math.Hypot(pos[0]-t.x, pos[2]-t.z) <= t.radius {
				inside = i
				break
			}
		}
		if inside < 0 {
			ss.waitCued = false // 离开触发器：这一轮的等待作废，回来重新计
			return
		}
		if !s.taskSpawnWaited(pl, taskID, ss) {
			return
		}
		spawns = s.taskSpawnSynthSpawns(ss.plan.synth, &ss.plan.triggers[inside], pos)
	}
	// 都是一次性对象（与 GM 木桩 / 踢馆怪同一口径）：尸体停留期满注销，不走摆放怪的
	// 重生——那条路按场景目录重物化（npcRespawn），而动态对象只对本人物化。刷出来的
	// 不够这一步杀的（摆的目标比 Count 少、刷失败几只、漏记）由会话到点再刷一轮
	// （taskSpawnPoll）。
	for i := range spawns {
		spawns[i].Once = true
	}
	var objects []uint32
	for _, spawn := range spawns {
		id, err := s.taskSpawnOne(pl, s.taskSpawnLeveled(spawn))
		if err != nil {
			s.trace("task spawn: 任务 %d 步骤 %d 生成 %s 失败 client=%d: %v", taskID, ss.step, spawn.ConfigID, pl.Conn1, err)
			continue
		}
		objects = append(objects, id)
	}
	ss.objects = objects
	if len(objects) == 0 {
		// 一只都没刷出来：这一步回到占位推进，别让任务卡死。
		ss.failed = true
		return
	}
	ss.spawned = true
	ss.respawnAt = time.Now().Add(taskSpawnRespawn)
	s.trace("task spawn: 任务 %d 步骤 %d 刷怪 %d 只（%s）client=%d", taskID, ss.step, len(objects), spawns[0].ConfigID, pl.Conn1)
	s.taskSpawnHook(pl, taskID, ss, objects)
}

// taskSpawnWaited 到点等待走完没有（走完＝可以出怪）。等待从玩家上一次「换位置」
// 起算（taskSpawnPoll 的 restAt）：站着不动才累计，挪开过就重新计；重刷的一轮
// （waited）不再等。出怪前 taskSpawnCueLead 发一次 on_task_wait（等待被改得不足这么
// 长的，跟出怪同一刻发，不漏）。调用方持 taskMu。
func (s *Server) taskSpawnWaited(pl *Player, taskID uint32, ss *taskSpawnSession) bool {
	wait := taskSpawnWait()
	if wait <= 0 || ss.waited {
		return true
	}
	now := time.Now()
	if ss.restAt.IsZero() {
		ss.restAt = now
	}
	elapsed := now.Sub(ss.restAt)
	if !ss.waitCued && elapsed >= wait-taskSpawnCueLead {
		ss.waitCued = true
		if task, ok := s.npcTaskCatalogOf().TaskByID(int(taskID)); ok {
			s.taskStageFire(pl, task, ss.step, hookTaskWait, script.Int(int64(ss.plan.synth.count)))
		}
	}
	if elapsed >= wait {
		ss.waited = true
		return true
	}
	return false
}

// taskSpawnHook 刷怪之后的演出钩子 on_task_spawn(player, taskid, step, npc…)：刷出来
// 的对象按序跟在后面（句柄取战斗体——没建过的这里建）。脚本没定义就是没钩子。
func (s *Server) taskSpawnHook(pl *Player, taskID uint32, ss *taskSpawnSession, objects []uint32) {
	task, ok := s.npcTaskCatalogOf().TaskByID(int(taskID))
	if !ok {
		return
	}
	var npcs []script.Value
	for _, id := range objects {
		if spawn, ok := s.dynamic.spawnOf(ss.scene, id); ok {
			npcs = append(npcs, script.Ref(npcHandle(s.fighterFor(ss.scene, spawn))))
		}
	}
	s.taskStageFire(pl, task, ss.step, hookTaskSpawn, npcs...)
}

// taskSpawnOfficialLife 官服帧反推出来的任务怪血上限（按配置号）。等级标准表取的是同级的
// 普通强度行里的众数（1 级 MaxLife=51，482 行），个别怪官服不是这个数：
//
//	Npcborn003005 韩家护院（1343 第一步 519，1 级）＝46：官服完整引导-女 #6216–#6316
//	  第三只挨 16 / 8 / 8 / 8 / 6 死，逐击 0x2D 的 HPRatio 65 / 47 / 30 / 13、HitHPRatio
//	  82 / 73 / 65 / 56——只有上限 46 能同时对上（51 的话是 68 / 52 / 37 / 11）；
//	  前两只是一镖一个（#5934 / #5975）。暗器在新手副本里固定 50 点（guidedart.go）
//	  也靠这个数：51 血的话一镖剩 1 点、追出 5 米又归位回满，镖永远打不死。1341 的打手
//	  （NpcBorn003011）官服同样是 46（#3789–#3819：挨 8 / 8 / 8，HPRatio 82 / 65 / 47），
//	  这里没动它（1341 那一场是按 51 验过的，暗器在 1341 也用不上）。
var taskSpawnOfficialLife = map[string]int{
	"Npcborn003005": 46,
}

// taskSpawnLeveled 任务怪的战斗行按 NPC 模板行的等级对齐（npcfeed/levelstats.go）：
// 模板行等级与战斗行等级不同的，血上限 / 命中 / 闪避 / 防御 / 伤害换成那一级的标准值；
// 之后换上官服帧反推的血上限（taskSpawnOfficialLife）。没有战斗行原样返回。
func (s *Server) taskSpawnLeveled(spawn npcfeed.Spawn) npcfeed.Spawn {
	if spawn.Combat == nil {
		return spawn
	}
	if os.Getenv(npcLevelStatsEnv) != "off" {
		spawn = s.taskSpawnAligned(spawn)
	}
	// 官服帧反推的血上限与等级对齐是两件事：对齐没做（开关关着 / 等级本来就同 / 归纳不出
	// 标准表）也照换。配置号不分大小写（同本文件其余按配置号找的地方）；战斗行是共享的，先抄一份。
	for configID, life := range taskSpawnOfficialLife {
		if !strings.EqualFold(configID, spawn.ConfigID) || spawn.Combat.Int("MaxLife") == life {
			continue
		}
		row := *spawn.Combat
		row.Attrs = make(map[string]string, len(spawn.Combat.Attrs)+1)
		for name, value := range spawn.Combat.Attrs {
			row.Attrs[name] = value
		}
		row.Attrs["MaxLife"] = strconv.Itoa(life)
		spawn.Combat = &row
	}
	return spawn
}

// taskSpawnAligned 战斗行按等级对齐：模板行等级与战斗行等级不同的换成那一级的标准值；
// 等级相同、归纳不出标准表的原样返回（开关由调用方判）。
func (s *Server) taskSpawnAligned(spawn npcfeed.Spawn) npcfeed.Spawn {
	level, err := strconv.Atoi(strings.TrimSpace(spawn.Template["Level"]))
	if err != nil || level <= 0 || spawn.Combat.Int("Level") == level {
		return spawn
	}
	stats, err := npcfeed.LoadLevelStats(npcfeed.ResolveRoot())
	if err != nil {
		s.trace("task spawn: %s 战斗行按等级对齐不可用（用战斗行原值）: %v", spawn.ConfigID, err)
		return spawn
	}
	row := stats.AtLevel(*spawn.Combat, level)
	spawn.Combat = &row
	return spawn
}

// taskSpawnSynthSpawns 按猎杀行现合成 count 只怪，围着触发器中心 taskSpawnRing 米站开，
// 都面朝中心；头一只放在玩家那一侧。模板不可打的只数跳过。
func (s *Server) taskSpawnSynthSpawns(synth *taskSpawnSynth, anchor *taskSpawnTrigger, pos [4]float64) []npcfeed.Spawn {
	root := npcfeed.ResolveRoot()
	if root == "" {
		return nil
	}
	templates, combat, err := npcfeed.LoadStore(root)
	if err != nil {
		return nil
	}
	count := min(max(synth.count, 1), taskSpawnCap)
	base := 0.0
	if d := math.Hypot(pos[0]-anchor.x, pos[2]-anchor.z); d > 0.5 {
		base = math.Atan2(pos[0]-anchor.x, pos[2]-anchor.z)
	}
	var out []npcfeed.Spawn
	for k := 0; k < count; k++ {
		angle := base + float64(k)*2*math.Pi/float64(count)
		x, z := anchor.x+taskSpawnRing*math.Sin(angle), anchor.z+taskSpawnRing*math.Cos(angle)
		spawn, err := npcfeed.SpawnFromTemplate(templates, combat, synth.configID, nil, nil, 0,
			float32(x), float32(anchor.y), float32(z), float32(math.Atan2(anchor.x-x, anchor.z-z)))
		if err != nil || !attackable(spawn) {
			continue
		}
		// 怪物族：尸体停留按模板 DestroyTime 走，与摆点上的步骤怪同一口径。警戒范围：
		// 合成的摆放行没有 WakeupRange、战斗行没有 AlarmRange 的，按模板 SpringRange
		//（打手 40——官服 1341 那一场它出现 1.2 秒后发现玩家）。它去追村民是演出，由
		// 任务脚本指（on_task_spawn → nx_npc_fight 带延时，npcduellua.go）；指了之后
		// 只做发现、不打玩家。
		spawn.Monster = true
		if spawn.AggroRadius() <= 0 && spawn.Combat.Int("AlarmRange") <= 0 {
			if radius, err := strconv.Atoi(strings.TrimSpace(spawn.Template["SpringRange"])); err == nil && radius > 0 &&
				taskSpawnProactive(spawn.Template) {
				spawn.Aggressive, spawn.Wake = true, float32(radius)
			}
		}
		out = append(out, spawn)
	}
	return out
}

// taskSpawnProactive 模板是不是主动的（NotPositive 空或 0；判据同 npcfeed 摆放怪的
// aggressiveOf）。
func taskSpawnProactive(template map[string]string) bool {
	value := strings.TrimSpace(template["NotPositive"])
	return value == "" || value == "0"
}

// taskSpawnOne 把一只任务怪放进玩家的场景：对象号现取、登记成它的运行时对象
// （只有它看得到、离场随清）、物化帧即时下发（GM 木桩 / 踢馆怪同一条路）。
func (s *Server) taskSpawnOne(pl *Player, spawn npcfeed.Spawn) (uint32, error) {
	pl.npcMu.Lock()
	scene, entered := pl.npcScene, pl.npcVisible != nil
	pl.npcMu.Unlock()
	if scene == "" || !entered {
		return 0, errTaskSpawnNotEntered
	}
	var err error
	if spawn.ObjectID, spawn.OwnerID, err = s.allocDynamicIdent(scene); err != nil {
		return 0, err
	}
	frames, err := npcfeed.Frames([]npcfeed.Spawn{spawn}, npcForm())
	if err != nil {
		return 0, err
	}
	// 登记与视口簿记在同一把 npcMu 下落地：期间玩家已换场景则不落地。
	pl.npcMu.Lock()
	if pl.npcScene != scene || pl.npcVisible == nil {
		pl.npcMu.Unlock()
		return 0, errTaskSpawnNotEntered
	}
	s.dynamic.add(&dynamicObject{spawn: spawn, owner: persistKey(pl.Conn1, pl.Conn2), scene: scene, task: true})
	pl.npcVisible[spawn.ObjectID] = true
	pl.npcMu.Unlock()
	for _, frame := range frames {
		s.sendToClient(pl, frame)
	}
	return spawn.ObjectID, nil
}

var errTaskSpawnNotEntered = errors.New("角色尚未进入场景")

// taskSpawnAnyAlive 这一轮刷出来的怪还有没有留在场上的（尸体停留期内也算）。
func (s *Server) taskSpawnAnyAlive(ss *taskSpawnSession) bool {
	for _, id := range ss.objects {
		if _, ok := s.dynamic.spawnOf(ss.scene, id); ok {
			return true
		}
	}
	return false
}

// taskSpawnDespawn 撤一个会话的怪：还活着的发 0x0E 注销；尸体不动——留给死亡簇排好
// 的清尸流程（提前注销会让那次清尸回调作废，尸体永远留在客户端上），刚被打死的那只
// 更是还在 afterNpcDeath 的栈里。它们随后自己注销（一次性对象）。调用方持 taskMu。
func (s *Server) taskSpawnDespawn(pl *Player, ss *taskSpawnSession) {
	for _, id := range ss.objects {
		if f := s.existingFighter(ss.scene, id); f != nil && f.isDead() {
			continue
		}
		s.releaseDynamic(id, true)
	}
	ss.objects = nil
	ss.spawned = false
}

// taskSpawnAbort 切图前作废（帧还发得出去：还活着的怪发移除帧清掉，尸体随拥有者的
// 运行时对象在进场 / 下线时清）。
func (s *Server) taskSpawnAbort(pl *Player) {
	pl.taskMu.Lock()
	defer pl.taskMu.Unlock()
	for id, ss := range pl.taskSpawns {
		s.taskSpawnDespawn(pl, ss)
		delete(pl.taskSpawns, id)
	}
}

// taskSpawnDrop 进新场景 / 下线：会话态直接清，不发帧——怪随 releasePlayerDummies
// 一并注销（客户端对象随 0x0C 重建）。
func (s *Server) taskSpawnDrop(pl *Player) {
	pl.taskMu.Lock()
	pl.taskSpawns = nil
	pl.taskMu.Unlock()
}

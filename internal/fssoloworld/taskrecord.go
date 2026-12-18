package fssoloworld

// taskrecord.go 任务记录同步层：玩家任务进度（roleState.TaskAccepted /
// TaskTracks / TaskCompleted）↔ 客户端三张任务记录表的行级同步。帧序按
// 官服引导抓包（初始账号登陆-完整引导-女.pcapng，8032）逐簇定版；行编码
// 见 internal/entergen/taskrecords.go。
//
// 客户端行布局（服务端按同一规则推算行号；登录簇 entergen.taskRecordRows
// 同源）：
//
//	Task_Accepted  行号＝roleState.TaskAccepted 下标
//	Task_Record    每个有进度行的已接任务占 len(Steps) 行，按已接序拼接
//
// 事件簇（帧序即下发序）：
//
//	接取 T       0x11 Record row=start+i × n → 0x11 Accepted row=a（已接
//	            表已有该行——建号种子的功能门行——改为逐格写 track/time）
//	            → 0x13 step=1 →（首步杀怪）0x13 Record 首行 flags=1 →
//	            NPC 标记 → m209 [9,T] → m24 "task_accept" → m1 "9628"
//	一步完成    0x13 curnum →（非末步）0x13 step=k+1 ／（末步且非自动
//	            提交）0x13 status=2 → 0x13 flags=32+h → 0x13 flags=48+h →
//	            （下一步杀怪）0x13 下一行 flags=1 → NPC 标记 → m24 "task_ok"
//	            → m18 [NPC,""] →（末步非自动提交）m209 提交窗参数 → m8
//	完成 T       完成位图（缺行先 0x11 加行，再 0x13 写格）→ 0x12 Record
//	            row=start × n → 0x12 Accepted row=a → m209 [8,T] → m1 "9631"
//	            → NPC 标记 → 后继任务接取簇 → m24 "task_complete" → m18 → m8
//	放弃 T       0x12 Record row=start × n → 0x12 Accepted row=a → NPC 标记
//	            （tasklife.go；帧序没有抓包依据，复用完成簇的两种删行帧）
//	追踪列表    客户端 m327 [6,"id,…"] → 列表内的已接行 0x13 track=0 →
//	            track=1；不在列表里的追踪行 0x13 track=0
//
// h＝该步是杀怪步（flags 的两次写带位 1：33、49）。末步且自动提交的任务
// 不发 step/status/flags 写与 task_ok：curnum 之后直接进完成簇；完成簇的
// 收尾按场景取：对话窗内只发 m8，提交确认（201）发 m18 → m8，杀怪不发。
//
// 官服新号登录时三张任务表为空（登录簇不发任务行）；每环接取各发一条
// 已接行（小行明文 0x11、稍大走 LZ 0x29 单行批——两者等价，这里恒用
// 明文行）。奖励提示（m1 1303/9693/8055/9645…）与奖励发放未实现，不发。
//
// 占位推进：服务端没有 NPC 战斗/伤害、打坐/经脉、场景事件这些通路，
// 杀怪步、特殊步、无对话的事件交互步无从达成——NINEYIN_TASK_STUB =
// guide（缺省，只占位新手引导链任务）｜all｜off。刷得出真怪的杀怪步不在其列
// （taskspawn.go：按任务触发摆放现生成怪，杀了才记进度）。

import (
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
	"github.com/lizhanyin/9yin-server-go/internal/taskdata"
)

// NPC 任务标记位（m209 [15, obj, state]；官服引导抓包各簇取值归纳）。
const (
	npcTaskMarkDoing  uint32 = 1 // 当前步在此 NPC
	npcTaskMarkSubmit uint32 = 2 // 各步已完成待提交／任务待回此 NPC（当前步在别处）
	npcTaskMarkAccept uint32 = 4 // 此 NPC 有可接取的任务
	npcTaskMarkStory  uint32 = 8 // 当前步是此 NPC 的剧情步（与 1 同现＝9）
)

var (
	// npcTaskStubInterval 占位推进的间隔（杀怪逐只、事件步延迟；官服击杀
	// 间隔数秒到数十秒，这里取能看出追踪栏变化的短间隔）。
	npcTaskStubInterval = rule.Duration("Task", "StubInterval", "MS", 1500*time.Millisecond, "占位推进的间隔（杀怪逐只、事件步延迟）")
	// npcTaskMovieDelay 接取引导影像的下发延迟（官服约半秒后、m8 之后）。
	npcTaskMovieDelay = rule.Duration("Task", "MovieDelay", "MS", 500*time.Millisecond, "接取引导影像的下发延迟")
	// npcTaskGuideRootDelay 引导链根进场自动接取的延迟（官服 1340 在进场
	// 约 15 秒后自动接取；本服 NPC 物化后起算）。
	npcTaskGuideRootDelay = rule.Duration("Task", "GuideRootDelay", "MS", 5*time.Second, "引导链根进场后自动接取的延迟")
)

// ---- 行号推算（须与 entergen 登录簇的行推一致） ----

// npcTaskRecordRows 任务在客户端目标表里的起始行与行数；没有进度行的
// 任务不占行（ok=false）。
func npcTaskRecordRows(pl *Player, catalog *taskdata.Catalog, taskID uint32) (start uint16, count int, ok bool) {
	if catalog == nil {
		return 0, 0, false
	}
	for _, id := range pl.roleState.TaskAccepted {
		if pl.roleState.TaskTrackOf(id) == nil {
			continue
		}
		n := len(catalog.StepsForTask(int(id)))
		if id == taskID {
			return start, n, true
		}
		start += uint16(n)
	}
	return 0, 0, false
}

// npcTaskAcceptedRow 任务在客户端已接表里的行号（＝已接序下标）。
func npcTaskAcceptedRow(pl *Player, taskID uint32) (uint16, bool) {
	for i, id := range pl.roleState.TaskAccepted {
		if id == taskID {
			return uint16(i), true
		}
	}
	return 0, false
}

// npcTaskCurrent 任务的当前步：在目录里、有进度行、步序在范围内。
func npcTaskCurrent(catalog *taskdata.Catalog, pl *Player, taskID uint32) (task taskdata.Task, track *rolestate.TaskTrack, step taskdata.Step, ok bool) {
	if catalog == nil {
		return taskdata.Task{}, nil, taskdata.Step{}, false
	}
	task, inCatalog := catalog.TaskByID(int(taskID))
	track = pl.roleState.TaskTrackOf(taskID)
	if !inCatalog || track == nil || track.Step < 1 || track.Step > len(task.Steps) {
		return task, track, taskdata.Step{}, false
	}
	return task, track, task.Steps[track.Step-1], true
}

// npcTaskStepAtNpc 步骤的目标是否就是这个 NPC（NPC 目标类步骤按配置 ID
// 大小写不敏感比较）。
func npcTaskStepAtNpc(step taskdata.Step, configID string) bool {
	switch step.Subtype {
	case taskdata.StepInteract, taskdata.StepStory, taskdata.StepQuestion, taskdata.StepConvoy:
		return step.Key != "" && strings.EqualFold(strings.TrimSpace(step.Key), strings.TrimSpace(configID))
	}
	return false
}

// npcTaskStepMax 目标次数（缺省 1）。
func npcTaskStepMax(step taskdata.Step) int {
	if step.MaxNum > 0 {
		return step.MaxNum
	}
	return 1
}

// npcTaskSpawnOf 玩家当前场景里指定配置 ID 的首个摆放（没有返回 ok=false）。
func (s *Server) npcTaskSpawnOf(pl *Player, configID string) (npcfeed.Spawn, bool) {
	configID = strings.TrimSpace(configID)
	if configID == "" {
		return npcfeed.Spawn{}, false
	}
	pl.npcMu.Lock()
	scene := pl.npcScene
	pl.npcMu.Unlock()
	if scene == "" {
		return npcfeed.Spawn{}, false
	}
	for _, spawn := range s.sceneNPCCatalog(scene).spawns {
		if strings.EqualFold(spawn.ConfigID, configID) {
			return spawn, true
		}
	}
	return npcfeed.Spawn{}, false
}

// npcTaskSpawnIdentity 摆放对象的 wire 身份（没有摆放＝零值）。
func npcTaskSpawnIdentity(spawn npcfeed.Spawn, ok bool) entergen.Identity {
	if !ok {
		return entergen.Identity{}
	}
	return entergen.Identity{ObjectID: spawn.ObjectID, OwnerID: spawn.OwnerID}
}

// ---- 帧汇集 ----

// taskFrames 一次同步操作要下发的帧（按序）。编码失败只留痕：编码器错误
// 是程序缺陷，不在运行期分支。
type taskFrames struct {
	list [][]byte
	fail func(error)
}

func (t *taskFrames) add(frame []byte, err error) {
	if err != nil {
		if t.fail != nil {
			t.fail(err)
		}
		return
	}
	t.list = append(t.list, frame)
}

// extend 追加已编码好的帧（无错误形态的编码器，如删行帧）。
func (t *taskFrames) extend(frames [][]byte) {
	t.list = append(t.list, frames...)
}

func (t *taskFrames) addAll(frames [][]byte, err error) {
	if err != nil {
		t.add(nil, err)
		return
	}
	t.list = append(t.list, frames...)
}

func (s *Server) taskFrameSink(pl *Player) *taskFrames {
	return &taskFrames{fail: func(err error) {
		s.trace("npc task: 帧编码失败 client=%d: %v", pl.Conn1, err)
	}}
}

// sendTaskFrames 按序下发帧簇。击杀钩子在战斗帧汇里推进（Player.taskOut
// 非 nil）时帧进那个汇，跟着同一次击杀的死亡帧之后出线路。
func (s *Server) sendTaskFrames(pl *Player, out *taskFrames) {
	for _, frame := range out.list {
		if pl.taskOut != nil {
			pl.taskOut.pri(frame, nil)
			continue
		}
		s.sendToClient(pl, frame)
	}
}

// npcTaskLocked 串行化任务状态变更（消息线程与占位/影像定时器都会碰任务
// 进度）；下面各 *Frames 函数一律要求调用方持这把锁。段内入包没对上账的
// （任务奖励发的正好是别的任务的收集物）在解锁前补——帧排在这段的后面。
// 段内经 postAfterTaskLock 排下的锁外收尾（传送一类要再进这把锁的事；事件循环
// 没在跑时才走这里）在解锁后、回到调用方之前按序执行。
func (s *Server) npcTaskLocked(pl *Player, fn func()) {
	after := func() (after []func()) {
		pl.taskMu.Lock()
		defer pl.taskMu.Unlock()
		fn()
		if pl.taskCollectDirty {
			pl.taskCollectDirty = false
			s.taskCollectRecountLocked(pl)
		}
		s.taskSpawnReconcile(pl) // 任务刷怪对账（taskspawn.go）：步骤怪跟着当前步走
		after, pl.taskAfter = pl.taskAfter, nil
		return after
	}()
	for _, tail := range after {
		tail()
	}
}

// ---- NPC 任务标记 ----

// npcTaskMarkOf NPC 的任务标记（位义见 npcTaskMark* 常量）。可接位只认此刻
// 真会放出的任务（npcTaskOfferable：前置闸放行）。
func (s *Server) npcTaskMarkOf(catalog *taskdata.Catalog, pl *Player, configID string) uint32 {
	configID = strings.TrimSpace(configID)
	if catalog == nil || configID == "" {
		return 0
	}
	same := func(npc string) bool {
		return npc != "" && strings.EqualFold(strings.TrimSpace(npc), configID)
	}
	var state uint32
	for _, id := range pl.roleState.TaskAccepted {
		track := pl.roleState.TaskTrackOf(id)
		if track == nil {
			continue
		}
		task, ok := catalog.TaskByID(int(id))
		if !ok {
			continue
		}
		home := same(task.SubmitNpc)
		if entergen.TaskSubmittable(track, task.Steps) {
			// 可提交的标记跟着主窗的提交行走：NotShowMenu 带位 2 的任务不出提交行
			// （字典「2 不显示交任务菜单」），头顶也不出。
			if home && !task.AutoSubmit && !task.HidesSubmitMenu() {
				state |= npcTaskMarkSubmit
			}
			continue
		}
		if track.Step < 1 || track.Step > len(task.Steps) {
			continue
		}
		step := task.Steps[track.Step-1]
		switch at := npcTaskStepAtNpc(step, configID); {
		case at && step.Subtype == taskdata.StepStory:
			state |= npcTaskMarkDoing | npcTaskMarkStory
		case at:
			state |= npcTaskMarkDoing
		case home:
			state |= npcTaskMarkDoing | npcTaskMarkSubmit
		}
	}
	for _, task := range catalog.TasksForNPC(configID) {
		tid := uint32(task.ID)
		if pl.taskAcceptedContains(tid) || s.npcTaskDone(pl, task) {
			continue
		}
		if _, reset := taskResetGuide[task.ID]; reset && taskResetEnabled() {
			// 可重置的引导战斗任务：可接标记跟着重置行走，只出在它自己的接取 NPC 上
			//（taskreset.go）。
			if s.npcTaskResettable(pl, catalog, task, configID) {
				state |= npcTaskMarkAccept
				break
			}
			continue
		}
		if s.npcTaskOfferable(pl, catalog, task) {
			state |= npcTaskMarkAccept
			break // 这一段只置可接位：置上了，后面的任务不用再判
		}
	}
	return state
}

// npcTaskMarkFrames 玩家可见 NPC 的任务标记：只发与上次下发不同的 NPC。
func (s *Server) npcTaskMarkFrames(pl *Player, out *taskFrames) {
	s.npcTaskMarkFramesIf(pl, out, nil)
}

// npcTaskMarkFramesIf 同上；affected 非 nil 时是条件变更刷新（condchanged.go）——
// 只重判「有任务的接取门槛用到受影响条件」的 NPC，别的 NPC 的标记不会变，不重算。
func (s *Server) npcTaskMarkFramesIf(pl *Player, out *taskFrames, affected map[string]bool) {
	catalog := s.npcTaskCatalogOf()
	pl.npcMu.Lock()
	scene, visible := pl.npcScene, pl.npcVisible
	pl.npcMu.Unlock()
	if catalog == nil || visible == nil {
		return
	}
	type update struct {
		objectID, ownerID, state uint32
	}
	var updates []update
	for _, spawn := range s.sceneNPCCatalog(scene).spawns {
		if !visible[spawn.ObjectID] || affected != nil && !npcTouchedNPC(catalog, spawn.ConfigID, affected) {
			continue
		}
		state := s.npcTaskMarkOf(catalog, pl, spawn.ConfigID)
		pl.npcMu.Lock()
		last, known := pl.taskMarks[spawn.ObjectID]
		if known && last == state {
			pl.npcMu.Unlock()
			continue
		}
		if pl.taskMarks == nil {
			pl.taskMarks = make(map[uint32]uint32)
		}
		pl.taskMarks[spawn.ObjectID] = state
		pl.npcMu.Unlock()
		updates = append(updates, update{spawn.ObjectID, spawn.OwnerID, state})
	}
	for _, u := range updates {
		out.add(entergen.TaskMarkFrame(u.objectID, u.ownerID, u.state))
	}
}

// pushNPCTaskMarks 任务状态变更之外的时点（NPC 新进视口）补发标记。
func (s *Server) pushNPCTaskMarks(pl *Player) {
	if !pl.haveRoleState {
		return
	}
	s.npcTaskLocked(pl, func() {
		out := s.taskFrameSink(pl)
		s.npcTaskMarkFrames(pl, out)
		s.sendTaskFrames(pl, out)
	})
}

// ---- 接取 ----

// npcTaskAcceptFrames 接取簇（改状态、追加帧）。任务已在进度中返回
// false。已在已接表但没有进度行（建号种子的功能门行，如 1344）不重复
// 加行，改逐格写追踪标志/接取时刻。
func (s *Server) npcTaskAcceptFrames(pl *Player, out *taskFrames, taskID int) bool {
	catalog := s.npcTaskCatalogOf()
	task, inCatalog := catalog.TaskByID(taskID)
	tid := uint32(taskID)
	if !inCatalog || taskID <= 0 {
		return false
	}
	if pl.roleState.TaskTrackOf(tid) != nil {
		return false
	}
	// 前置闸（taskgate.go）：所有接取路径都从这里过——对话接取、链根首谈 /
	// 进场自动接取、链式接取、脚本 nx_accept_task、触发器 task accept。
	if why := s.npcTaskGate(pl, catalog, task); why != "" {
		s.trace("npc task: 接取 %d 被前置闸拦下（%s）client=%d", taskID, why, pl.Conn1)
		return false
	}
	if !s.taskLuaAcceptCondition(pl, task) {
		return false // 脚本 Task_Accept_Condition 拒接（tasklua.go）
	}
	// 已交的可重复任务：这一轮到了、今日次数没满才再接（taskrepeat.go；总开关关着
	// 一律不再接）。不可重复的已交任务照旧能接（链式后继的建号种子功能门行本来就是
	// 重新接的）。
	if pl.taskCompletedContains(tid) && task.Repeatable() && !s.npcTaskRepeatOpen(pl, task, combatNow()) {
		s.trace("npc task: 接取 %d 被拦——已交，这一轮还没到 / 今日次数已满 client=%d", taskID, pl.Conn1)
		return false
	}
	present := pl.taskAcceptedContains(tid)
	track := pl.roleState.EnsureTaskTrack(tid, time.Now().Unix())
	track.Tracked, track.Step, track.Cur = true, 1, nil
	if !present {
		pl.roleState.TaskAccepted = append(pl.roleState.TaskAccepted, tid)
	}

	id := pl.entergenIdentity()
	// 再接的任务记一轮；完成位缺省留着（官服完成位图只增不减，见 taskrepeat.go），
	// 开了 NINEYIN_TASK_REPEAT_CLEARBIT 才清（与置位同一种逐格写帧）。
	if task.Repeatable() && taskRepeatEnabled() {
		if taskRepeatClearBit() && s.taskCompletedClear(pl, tid) {
			out.add(entergen.TaskCompletedClearFrame(id.ObjectID, id.OwnerID, tid, pl.roleState.TaskCompleted))
		}
		npcTaskRoundStart(pl, task, combatNow())
	}
	// 限时任务记到期时刻，时限行加在簇首——早于接取提示与全部目标行（官服 1343
	// #4435 / 1346 #8389：TaskTimeLimitRec 加行 → 目标行 → m371 …）。开倒计时窗的
	// m143 在簇尾（函数末尾）。
	timed := false
	if track.Deadline = npcTaskDeadline(task, combatNow()); track.Deadline > 0 {
		out.add(npcTaskTimeLimitRowFrame(pl, id.ObjectID, id.OwnerID, tid))
		timed = true
	}
	start, _, _ := npcTaskRecordRows(pl, catalog, tid)
	stamp := time.Now().UnixNano()
	// 引导链任务的接取提示早于全部目标行（官服 1343 接取：m371 anqi_help_jq01_4 → …，
	// 完整引导-女 #5602；taskhint.go）；限时任务的时限行排在它前面（见上）。
	if task.IsGuide && taskHintsEnabled() {
		s.npcTaskHintEmit(pl, out, hintOf(taskHintAccept[taskID], ""), "接取")
		s.npcTaskAcceptAnim(pl, out, task)
	}
	// 新接任务的目标行是零进度行（官服加行 flags/curnum 皆 0，「杀怪步成为
	// 当前步」的 flags=1 随后由逐格写置位）；重登簇才按进度回填。
	for i, step := range task.Steps {
		out.add(entergen.TaskRecordRowFrame(id.ObjectID, id.OwnerID, start+uint16(i), tid, step,
			entergen.TaskRecordView{}, stamp+int64(i)*1024))
	}
	// 接取横幅：记录行之后、NPC 标记之前（官服 1341 #2848、1342 #4422——记录
	// 行／记录批之后；taskhint.go taskHintBorninfo）。
	s.npcTaskBorninfo(pl, out, task)
	rowA, _ := npcTaskAcceptedRow(pl, tid)
	if present {
		out.add(entergen.TaskAcceptedGridFrame(id.ObjectID, id.OwnerID, rowA, entergen.GridInt(entergen.TaskColTrack, 1)))
		out.add(entergen.TaskAcceptedGridFrame(id.ObjectID, id.OwnerID, rowA, entergen.GridInt64(entergen.TaskColTime, track.Time)))
	} else {
		out.add(entergen.TaskAcceptedRowFrame(id.ObjectID, id.OwnerID, rowA, task,
			entergen.TaskAcceptedView{Status: entergen.TaskStatusDoing, Tracked: true, Step: 0, Accepted: track.Time}))
	}
	if len(task.Steps) > 0 {
		out.add(entergen.TaskAcceptedGridFrame(id.ObjectID, id.OwnerID, rowA, entergen.GridInt(entergen.TaskColStep, 1)))
		if task.Steps[0].Subtype == taskdata.StepHunter {
			out.add(entergen.TaskRecordGridFrame(id.ObjectID, id.OwnerID, start,
				entergen.GridInt(entergen.RecordColFlags, entergen.TaskRecordFlagHunterActive)))
		}
	} else {
		// 没有步骤数据的任务没有可达成的目标：接取即可提交。
		out.add(entergen.TaskAcceptedGridFrame(id.ObjectID, id.OwnerID, rowA, entergen.GridInt(entergen.TaskColStatus, entergen.TaskStatusCanSubmit)))
	}
	s.npcTaskMarkFrames(pl, out)
	s.condChanged(pl, condSrcRec("Task_Accepted")) // 身份线里看「任务 X 在做」的条件
	out.addAll(entergen.TaskAcceptNoticeFrames(id, taskID))
	// 接取簇尾直写追踪列 track=0 → track=1（女号完整引导抓包 #1655-#1656，
	// m1 9628 之后、m8/影像之前）：追踪栏窗体只认 0x13 列写，不读挂载批的
	// 行内初值。此前改走 m390 → on_ready → m327 回写链，但 fork 客户端
	// 整条自定义上行都不发（2026-11-27 真机抓包 c2s 零 0x1E 帧），任务栏
	// 恒空——旧「#1557/1558 track 写格对拍证伪」系误判：那两帧实为 cooldown
	// 表帧。m390 保留（进场已验证可通），列写才是官服正解。
	out.add(entergen.TaskTrackRefreshFrame())
	out.add(entergen.TaskAcceptedGridFrame(id.ObjectID, id.OwnerID, rowA, entergen.GridInt(entergen.TaskColTrack, 0)))
	out.add(entergen.TaskAcceptedGridFrame(id.ObjectID, id.OwnerID, rowA, entergen.GridInt(entergen.TaskColTrack, 1)))
	if timed {
		// 开倒计时窗：官服在接取簇收尾之后单独一帧（1343 #4465，m8 之后 38ms；1346
		// #8416）。客户端 time_limit_show 关掉旧窗重开、按表里的行重列，参数是服务器
		// 时间（unix 秒），窗内每秒自己走。
		out.add(entergen.TaskTimeLimitShowFrame(combatNow().Unix()))
	}
	return true
}

// acceptNPCTask 接取任务并下发接取簇（链根进场景/首谈、100 行二次确认；
// AutoAcceptID 链推进在完成簇内走 npcTaskAcceptFrames）；返回是否新接。
func (s *Server) acceptNPCTask(pl *Player, taskID int, how string) bool {
	if !pl.haveRoleState {
		return false
	}
	accepted := false
	s.npcTaskLocked(pl, func() { accepted = s.npcTaskAccept(pl, taskID, how) })
	return accepted
}

// npcTaskAccept 接取并下发接取簇，接自动步（占位）与引导影像。调用方持
// taskMu。
func (s *Server) npcTaskAccept(pl *Player, taskID int, how string) bool {
	out := s.taskFrameSink(pl)
	if !s.npcTaskAcceptFrames(pl, out, taskID) {
		return false
	}
	s.sendTaskFrames(pl, out)
	task, _ := s.npcTaskCatalogOf().TaskByID(taskID)
	s.taskLuaAfterAccept(pl, entergen.Identity{}, task) // 脚本 Task_After_Accept（tasklua.go）
	// 收集步按背包件数对账：背包里早就有的（买好的、上回多拾的）接了就算数；脚本
	// 刚发的物品走的是脏标，一并在这里补上（taskobjective.go）。
	s.taskCollectRecountLocked(pl)
	s.trace("npc task: 接取 %d（%s，%d 步）client=%d（已接 %d）", taskID, how, len(task.Steps), pl.Conn1, len(pl.roleState.TaskAccepted))
	s.sendRoleSave(pl)
	s.npcTaskAutoSteps(pl, uint32(taskID))
	// 接取引导影像只在官服有样本的两种触发后播（进场自动接取、完成簇内的
	// 链式接取）；对话中接取 / 重置任务不播——半秒后的 m8 会把刚开的对话窗
	// 关掉（1341 头一回的剧情也不该在重置时重播）。
	if how != "链根首谈" && how != "对话接取" && how != "重置任务" {
		s.npcTaskScheduleMovie(pl, task)
	}
	return true
}

// npcTaskAcceptBatch 接一批任务（触发器 task accept、出新手副本的固定发放共用）：
// 逐张接取簇汇进同一次下发，接上的再发脚本 Task_After_Accept。已在进度中 /
// 被前置闸拦下 / 目录里没有的（含 0）跳过。返回是否有新接。调用方持 taskMu。
func (s *Server) npcTaskAcceptBatch(pl *Player, ids []int) bool {
	out := s.taskFrameSink(pl)
	var accepted []int
	for _, id := range ids {
		if s.npcTaskAcceptFrames(pl, out, id) {
			accepted = append(accepted, id)
		}
	}
	s.sendTaskFrames(pl, out)
	for _, id := range accepted {
		if task, ok := s.npcTaskCatalogOf().TaskByID(id); ok {
			s.taskLuaAfterAccept(pl, entergen.Identity{}, task)
		}
	}
	return len(accepted) > 0
}

// npcTaskScheduleMovie 接取引导影像（主表 AcceptMovie）：官服在接取约半秒
// 后先 m8 再 m104。到点时任务已不在进度中／玩家已离线则不发；影像是一场
// 客户端剧情副本，开始后的视口重发与结束收尾见 taskmovie.go。调用方持
// taskMu。
func (s *Server) npcTaskScheduleMovie(pl *Player, task taskdata.Task) {
	if task.AcceptMovie <= 0 {
		return
	}
	if !npcTaskMovieEnabled() {
		// 影像关停＝没有剧情演出可等：初出茅庐线的操作模式引导随接取直接发
		// （判据同影像路径：新手副本里、已定初出茅庐、未发过）。
		if s.npcOperateModeGuideDue(pl) {
			s.npcOperateModeGuide(pl, "影像关停，接取即发")
		}
		return
	}
	movie, taskID := task.AcceptMovie, uint32(task.ID)
	// 定时器协程上不碰玩家状态：投回事件循环（serialize.go）。
	s.afterReal(npcTaskMovieDelay, func() {
		s.onEventLoop(func() {
			if pl.State != PlOnline {
				return
			}
			s.npcTaskLocked(pl, func() {
				if pl.State != PlOnline || pl.roleState.TaskTrackOf(taskID) == nil || pl.taskMovie != nil {
					return
				}
				s.npcTaskStartMovie(pl, taskdata.Task{ID: int(taskID), AcceptMovie: movie})
			})
		})
	})
}

// ---- 步骤推进 ----

// npcTaskStepTail 一步完成后 task_ok 之后的收尾帧。
type npcTaskStepTail struct {
	npc       entergen.Identity // m18 [NPC,""] 的对象（零值不发 m18）
	submit    bool              // 末步且非自动提交：m18 后下发提交窗参数
	closeTalk bool              // 结尾 m8
}

// npcTaskDialogTail 对话窗内完成一步的收尾（剧情窗/交互确认窗）：末步且
// 非自动提交时紧接提交窗参数。
func npcTaskDialogTail(npc entergen.Identity, task taskdata.Task, stepIndex int) npcTaskStepTail {
	return npcTaskStepTail{npc: npc, submit: stepIndex == len(task.Steps)-1 && !task.AutoSubmit, closeTalk: true}
}

// npcTaskAdvanceStep 当前步记一次进度（＝记到「已记 +1」；帧序见
// npcTaskProgressTo）。返回是否记了进度。
func (s *Server) npcTaskAdvanceStep(pl *Player, taskID uint32, tail npcTaskStepTail) bool {
	next := 1
	if track := pl.roleState.TaskTrackOf(taskID); track != nil && track.Step >= 1 && track.Step <= len(track.Cur) {
		next = track.Cur[track.Step-1] + 1
	}
	return s.npcTaskProgressTo(pl, taskID, tail, next)
}

// npcTaskProgressTo 把当前步的进度记到 value（夹到目标次数；只增不减——
// 收集步按背包件数对账，件数回落不往回翻步）。进度未满只发 curnum（杀怪
// 逐只计数）；记满按官服帧序翻步／置可提交并发 task_ok 收尾；末步且自动
// 提交则 curnum 之后直接进完成簇。返回是否记了进度。
func (s *Server) npcTaskProgressTo(pl *Player, taskID uint32, tail npcTaskStepTail, value int) bool {
	if !pl.haveRoleState {
		return false
	}
	catalog := s.npcTaskCatalogOf()
	task, track, step, ok := npcTaskCurrent(catalog, pl, taskID)
	if !ok || npcTaskStepDone(track, step) {
		return false // 当前步已记满（末步翻可提交后步序仍指向它）：重复点击不重复记账
	}
	if why := s.npcTaskProgressBlocked(pl, task); why != "" {
		s.trace("npc task: 步进 %d 被进度声望门槛拦下（%s）client=%d", taskID, why, pl.Conn1)
		return false // 主表 ReputationLimit：接了之后声望跌到线下不记进度（taskgate.go）
	}
	k := track.Step - 1
	for len(track.Cur) <= k {
		track.Cur = append(track.Cur, 0)
	}
	value = min(value, npcTaskStepMax(step))
	if value <= track.Cur[k] {
		return false
	}
	track.Cur[k] = value
	start, _, _ := npcTaskRecordRows(pl, catalog, taskID)
	rowA, _ := npcTaskAcceptedRow(pl, taskID)
	id := pl.entergenIdentity()
	out := s.taskFrameSink(pl)
	full := track.Cur[k] >= npcTaskStepMax(step)
	var granted []taskdata.PrizeItem
	if full {
		// 一步记满：步骤奖励（InteractiveList GetItems/LostItems）在目标行
		// 写入之前发放（官服 1347 步骤 558：入包帧 + m1 9645 → 0x13 curnum）。
		granted = s.npcTaskStepReward(pl, out, step, task.IsGuide)
	}
	out.add(entergen.TaskRecordGridFrame(id.ObjectID, id.OwnerID, start+uint16(k),
		entergen.GridInt(entergen.RecordColCurNum, uint32(track.Cur[k]))))
	if !full {
		s.sendTaskFrames(pl, out)
		return true
	}
	if k == len(task.Steps)-1 && task.AutoSubmit {
		s.npcTaskStepHint(pl, out, task.ID, step, granted)
		s.sendTaskFrames(pl, out)
		s.taskLuaCompleteStep(pl, tail.npc, task, step.Index, step.Subtype, step.Order)
		return s.npcTaskCompleteFrames(pl, taskID, npcTaskCompleteTail{closeTalk: tail.closeTalk})
	}
	last := k == len(task.Steps)-1
	hunter := uint32(0)
	if step.Subtype == taskdata.StepHunter {
		hunter = entergen.TaskRecordFlagHunterActive
	}
	if !last {
		track.Step = k + 2
		out.add(entergen.TaskAcceptedGridFrame(id.ObjectID, id.OwnerID, rowA, entergen.GridInt(entergen.TaskColStep, uint32(track.Step))))
	} else {
		out.add(entergen.TaskAcceptedGridFrame(id.ObjectID, id.OwnerID, rowA, entergen.GridInt(entergen.TaskColStatus, entergen.TaskStatusCanSubmit)))
	}
	out.add(entergen.TaskRecordGridFrame(id.ObjectID, id.OwnerID, start+uint16(k),
		entergen.GridInt(entergen.RecordColFlags, entergen.TaskRecordFlagDone|hunter)))
	out.add(entergen.TaskRecordGridFrame(id.ObjectID, id.OwnerID, start+uint16(k),
		entergen.GridInt(entergen.RecordColFlags, entergen.TaskRecordFlagSettled|hunter)))
	if !last && task.Steps[k+1].Subtype == taskdata.StepHunter {
		out.add(entergen.TaskRecordGridFrame(id.ObjectID, id.OwnerID, start+uint16(k+1),
			entergen.GridInt(entergen.RecordColFlags, entergen.TaskRecordFlagHunterActive)))
	}
	s.npcTaskStepHint(pl, out, task.ID, step, granted)
	s.npcTaskMarkFrames(pl, out)
	out.add(entergen.TaskStepOkActionFrame(id))
	if tail.npc.ObjectID != 0 {
		out.add(entergen.TaskTalkEndObjectFrame(tail.npc))
	}
	if tail.submit {
		out.add(entergen.TaskSubmitFormFrame(tail.npc, task))
	}
	if tail.closeTalk {
		out.add(entergen.TalkCloseFrame())
	}
	s.sendTaskFrames(pl, out)
	s.taskLuaCompleteStep(pl, tail.npc, task, step.Index, step.Subtype, step.Order)
	s.trace("npc task: 步进 %d step=%d/%d（%s）client=%d", taskID, k+1, len(task.Steps), step.TrackInfo, pl.Conn1)
	s.sendRoleSave(pl)
	return true
}

// npcTaskStepDone 记一次当前步进度并接自动步（对话/剧情/占位各入口共用；
// 调用方持 taskMu）。返回是否记了进度。
func (s *Server) npcTaskStepDone(pl *Player, taskID uint32, tail npcTaskStepTail) bool {
	if !s.npcTaskAdvanceStep(pl, taskID, tail) {
		return false
	}
	s.npcTaskAutoSteps(pl, taskID)
	return true
}

// ---- 完成 ----

// npcTaskCompleteTail 完成簇的收尾。
type npcTaskCompleteTail struct {
	npc       entergen.Identity // 提交确认：m24 task_complete 后 m18 [NPC,""]
	closeTalk bool              // 对话中（剧情窗/交互确认窗/提交窗）：m8
}

// completeNPCTask 提交受理并下发完成簇（201 提交确认；末步自动提交走
// npcTaskAdvanceStep 内部）。任务不在已接表或尚不可提交（目标未完成时
// 客户端不该回 201）返回 false。
func (s *Server) completeNPCTask(pl *Player, taskID int, tail npcTaskCompleteTail) bool {
	if !pl.haveRoleState {
		return false
	}
	done := false
	s.npcTaskLocked(pl, func() {
		s.taskCollectRecountLocked(pl) // 提交前对账：收集步件数是刚入包的也认（taskobjective.go）
		catalog := s.npcTaskCatalogOf()
		task, track, _, _ := npcTaskCurrent(catalog, pl, uint32(taskID))
		_, accepted := npcTaskAcceptedRow(pl, uint32(taskID))
		if !accepted || !entergen.TaskSubmittable(track, task.Steps) {
			s.trace("npc task: 提交 %d 被拒（未接取或目标未完成）client=%d", taskID, pl.Conn1)
			return
		}
		if !s.taskLuaCompleteCondition(pl, tail.npc, task) {
			s.trace("npc task: 提交 %d 被脚本拒绝 client=%d", taskID, pl.Conn1)
			return
		}
		done = s.npcTaskCompleteFrames(pl, uint32(taskID), tail)
	})
	return done
}

// npcTaskCompleteFrames 提交闸 + 完成簇（改状态、下发、存档）：显式提交与自动
// 提交都从这里过。被提交闸拦下 / 任务不在已接表返回 false。
func (s *Server) npcTaskCompleteFrames(pl *Player, taskID uint32, tail npcTaskCompleteTail) bool {
	if !pl.haveRoleState {
		return false
	}
	catalog := s.npcTaskCatalogOf()
	if task, inCatalog := catalog.TaskByID(int(taskID)); inCatalog {
		if why := s.npcTaskSubmitGate(pl, catalog, task); why != "" {
			s.npcTaskSubmitBlocked(pl, catalog, task, why, tail)
			return false // 提交闸（taskgate.go）
		}
	}
	return s.npcTaskCompleteBody(pl, taskID, tail)
}

// npcTaskCompleteBody 完成簇本体，不过提交闸（调用方已经过过，或本来就不该过——
// GM 的 gm task done）。任务不在已接表返回 false。
func (s *Server) npcTaskCompleteBody(pl *Player, taskID uint32, tail npcTaskCompleteTail) bool {
	if !pl.haveRoleState {
		return false
	}
	catalog := s.npcTaskCatalogOf()
	rowA, accepted := npcTaskAcceptedRow(pl, taskID)
	if !accepted {
		return false
	}
	timeRow := npcTaskTimeLimitRow(pl, taskID) // 目标行删掉之前先取时限表的行号
	task, _ := catalog.TaskByID(int(taskID))
	start, count, _ := npcTaskRecordRows(pl, catalog, taskID)
	id := pl.entergenIdentity()
	completedBefore := append([]uint32(nil), pl.roleState.TaskCompleted...)

	pl.roleState.TaskAccepted = pl.removeAcceptedTask(taskID)
	pl.roleState.RemoveTaskTrack(taskID)
	if !pl.taskCompletedContains(taskID) {
		pl.roleState.TaskCompleted = append(pl.roleState.TaskCompleted, taskID)
	}

	out := s.taskFrameSink(pl)
	// 完成奖励（Prize 域奖励串：物品、碎银、声望、历练）在完成位图之前发放
	// （官服完成簇开头）。
	s.npcTaskCompleteReward(pl, out, task)
	if timeRow >= 0 {
		out.add(entergen.TaskTimeLimitDeleteFrame(id.ObjectID, id.OwnerID, uint16(timeRow)), nil) // 官服：奖励之后、完成位之前
	}
	out.addAll(entergen.TaskCompletedSetFrames(id.ObjectID, id.OwnerID, taskID, completedBefore))
	out.extend(entergen.TaskRecordDeleteFrames(id.ObjectID, id.OwnerID, start, count))
	out.add(entergen.TaskAcceptedDeleteFrame(id.ObjectID, id.OwnerID, rowA), nil)
	out.addAll(entergen.TaskCompleteNoticeFrames(int(taskID)))
	// 门派（school.go）：进门派任务完成即入门、离开指引链的链尾完成即离开——排在
	// 标记刷新与链式后继接取之前（后继的接取条件常看门派：拜入师门 41 的后继 1151
	// 要 School＝本门）。
	s.npcTaskSchoolOnComplete(pl, task, out)
	s.npcTaskMarkFrames(pl, out)
	next := s.npcTaskAcceptChain(pl, out, task)
	out.add(entergen.TaskCompleteActionFrame(id))
	if tail.npc.ObjectID != 0 {
		out.add(entergen.TaskTalkEndObjectFrame(tail.npc))
	}
	if tail.closeTalk {
		out.add(entergen.TalkCloseFrame())
	}
	s.sendTaskFrames(pl, out)
	// 脚本钩子（tasklua.go）：完成簇之后 Task_After_Complete，链式接上的后继再发
	// Task_After_Accept。
	s.taskLuaAfterComplete(pl, tail.npc, task)
	if next != 0 {
		if nextTask, ok := catalog.TaskByID(next); ok {
			s.taskLuaAfterAccept(pl, tail.npc, nextTask)
		}
	}
	if next != 0 {
		s.trace("npc task: 完成 %d → 链推进接取 %d client=%d（余 %d）", taskID, next, pl.Conn1, len(pl.roleState.TaskAccepted))
	} else {
		s.trace("npc task: 完成 %d client=%d（余 %d）", taskID, pl.Conn1, len(pl.roleState.TaskAccepted))
	}
	s.guideFinish(pl, task) // 引导链尾交掉：办结新手引导、排收尾影像（guideexit.go）
	s.sendRoleSave(pl)
	s.condChanged(pl, condSrcRec("Task_Completed"), condSrcRec("Task_Accepted")) // 身份线 / 剧情段 / 待交的自动提交
	if next != 0 {
		s.npcTaskAutoSteps(pl, uint32(next))
		if nextTask, ok := catalog.TaskByID(next); ok {
			s.npcTaskScheduleMovie(pl, nextTask)
		}
	}
	return true
}

// npcTaskSubmitBlocked 提交被提交闸拦下（taskgate.go）：显式提交（提交窗确认
// 201，tail 带 NPC）把没满足的那条条件说给玩家，窗不替客户端关——它的限制栏本来
// 就逐条列着；自动提交的任务停在「目标已满、等条件」，条件齐了由
// npcTaskSubmitRetry 补交。调用方持 taskMu。
func (s *Server) npcTaskSubmitBlocked(pl *Player, catalog *taskdata.Catalog, task taskdata.Task, cond string, tail npcTaskCompleteTail) {
	s.trace("npc task: 提交 %d 被提交闸拦下（条件 %s）client=%d", task.ID, cond, pl.Conn1)
	if tail.npc.ObjectID == 0 {
		return
	}
	frame, err := entergen.TaskConditionNoticeFrame(s.taskGateEvaluator(catalog).Desc(cond))
	if err != nil {
		s.trace("npc task: 提交条件提示编码失败 %d: %v", task.ID, err)
		return
	}
	if frame != nil {
		s.sendToClient(pl, frame)
	}
}

// npcTaskSubmitRetry 被提交闸拦下的自动提交任务补交：目标已满、此刻提交条件
// 不再拦的，走完成簇。条件变更（condchanged.go）与任务生命周期扫（P5 taskLifeTick）
// 调用；affected 非 nil 时只看提交条件落在受影响条件里的任务（条件号索引）。
// 返回是否有任务补交了。调用方持 taskMu。
func (s *Server) npcTaskSubmitRetry(pl *Player, catalog *taskdata.Catalog, affected map[string]bool) bool {
	if len(pl.roleState.TaskAccepted) == 0 {
		return false
	}
	evaluator := s.taskGateEvaluator(catalog)
	view := s.condViewOf(pl, catalog)
	done := false
	for _, id := range append([]uint32(nil), pl.roleState.TaskAccepted...) {
		task, inCatalog := catalog.TaskByID(int(id))
		track := pl.roleState.TaskTrackOf(id)
		if !inCatalog || track == nil || !task.AutoSubmit || len(task.SubmitLimits) == 0 {
			continue
		}
		// 没有步骤数据的自动提交任务接了即可交；其余要各步记满。
		if len(task.Steps) > 0 && !entergen.TaskSubmittable(track, task.Steps) {
			continue
		}
		if affected != nil && !condListTouches(task.SubmitLimits, affected) {
			continue
		}
		blocked := false
		for _, cond := range task.SubmitLimits {
			if evaluator.Blocked(view, cond) {
				blocked = true
				break
			}
		}
		if blocked {
			continue
		}
		if s.npcTaskCompleteFrames(pl, id, npcTaskCompleteTail{}) {
			done = true
		}
		view = s.condViewOf(pl, catalog) // 完成簇改了状态（奖励、后继接取）：取值面重取
	}
	return done
}

// npcTaskAcceptChain 任务的 AutoAcceptID 后继接取簇（追加到 out）。后继已在
// 进度中或目录里没有则不发；已交的后继（建号种子的功能门行，如引导链末环
// 1346）照常重新接取。返回新接的后继任务号（无则 0）。
func (s *Server) npcTaskAcceptChain(pl *Player, out *taskFrames, task taskdata.Task) int {
	next := task.AutoAcceptID
	if next <= 0 {
		return 0
	}
	if _, ok := s.npcTaskCatalogOf().TaskByID(next); !ok {
		return 0
	}
	if pl.roleState.TaskTrackOf(uint32(next)) != nil {
		return 0
	}
	if !s.npcTaskAcceptFrames(pl, out, next) {
		return 0
	}
	return next
}

// ---- 自动步与占位推进 ----

// npcTaskStub NINEYIN_TASK_STUB：guide（缺省，只占位新手引导链任务）｜all
// ｜off。占位对象＝服务端无从达成的步骤：杀怪步（无战斗通路）、特殊步
// （打坐/经脉等条件）、无对话的事件交互步。
func npcTaskStub() string {
	switch value := strings.ToLower(strings.TrimSpace(os.Getenv("NINEYIN_TASK_STUB"))); value {
	case "all":
		return "all"
	case "off", "0", "false":
		return "off"
	default:
		return "guide"
	}
}

// npcTaskStubbed 任务的自动步是否走占位。
func npcTaskStubbed(task taskdata.Task) bool {
	switch npcTaskStub() {
	case "all":
		return true
	case "off":
		return false
	}
	return task.IsGuide
}

// npcTaskAutoStepKind 当前步的自动推进方式：刷得出真怪的杀怪步不自动推进（杀了才
// 记进度，taskspawn.go）；其余占位对象里，特殊步到步即过，杀怪步与无对话的事件
// 交互步定时占位。两者都受占位开关约束。
func (s *Server) npcTaskAutoStepKind(pl *Player, task taskdata.Task, step taskdata.Step) (immediate, scheduled bool) {
	if step.Subtype == taskdata.StepHunter && s.taskSpawnable(pl, task, step) {
		return false, false
	}
	if !npcTaskStubbed(task) {
		return false, false
	}
	switch {
	case step.Subtype == taskdata.StepSpecial:
		return true, false
	case step.Subtype == taskdata.StepHunter:
		return false, true
	case step.Subtype == taskdata.StepInteract && step.Scene == "":
		return false, true
	}
	return false, false
}

// npcTaskAutoSteps 自动步推进（接取/步进后调用）：到步即过的特殊步连推到
// 第一个需要玩家操作的步；定时类排一次占位后返回。
func (s *Server) npcTaskAutoSteps(pl *Player, taskID uint32) {
	for {
		catalog := s.npcTaskCatalogOf()
		task, inCatalog := catalog.TaskByID(int(taskID))
		track := pl.roleState.TaskTrackOf(taskID)
		if !inCatalog || track == nil {
			return
		}
		if len(task.Steps) == 0 {
			// 没有步骤数据的自动提交任务：接取即可提交。
			if task.AutoSubmit {
				s.npcTaskCompleteFrames(pl, taskID, npcTaskCompleteTail{})
			}
			return
		}
		if track.Step < 1 || track.Step > len(task.Steps) {
			return
		}
		step := task.Steps[track.Step-1]
		if npcTaskStepDone(track, step) {
			return // 末步已记满、等玩家提交：没有可自动推进的步
		}
		immediate, scheduled := s.npcTaskAutoStepKind(pl, task, step)
		if (immediate || scheduled) && s.npcTaskMovieDefer(pl, taskID) {
			return // 接取影像（剧情副本）在播：影像结束后接着推
		}
		if scheduled {
			s.npcTaskScheduleStub(pl, taskID)
			return
		}
		if !immediate {
			return
		}
		home := npcTaskSpawnIdentity(s.npcTaskSpawnOf(pl, task.SubmitNpc))
		if !s.npcTaskAdvanceStep(pl, taskID, npcTaskDialogTail(home, task, track.Step-1)) {
			return
		}
	}
}

// npcTaskScheduleStub 占位定时器：到点时当前步仍是占位步才记一次进度
// （玩家离线/任务已变则作废），步进后再排下一步。
//
// 同一步可能被排好几次——真打了一记进度（npcTaskStepDone → npcTaskAutoSteps）、影像
// 结束再接、重登簇都会再排——只认最近排的那一个，旧的到点作废：不拦的话定时器叠加，
// 占位步按叠加的倍数往前赶。调用方持 taskMu、在事件循环上。
func (s *Server) npcTaskScheduleStub(pl *Player, taskID uint32) {
	if pl.taskStubSeq == nil {
		pl.taskStubSeq = map[uint32]uint32{}
	}
	pl.taskStubSeq[taskID]++
	seq := pl.taskStubSeq[taskID]
	// 定时器协程上不碰玩家状态：投回事件循环（serialize.go）。
	s.afterReal(npcTaskStubInterval, func() {
		s.onEventLoop(func() { s.npcTaskStubFire(pl, taskID, seq) })
	})
}

// npcTaskStubFire 占位定时器到点（事件循环上）：只认最近排的那一个。
func (s *Server) npcTaskStubFire(pl *Player, taskID, seq uint32) {
	if pl.State != PlOnline || pl.taskStubSeq[taskID] != seq {
		return // 离线 / 之后又排过新的：这一个作废
	}
	s.npcTaskStubTick(pl, taskID)
	if pl.taskStubSeq[taskID] == seq {
		delete(pl.taskStubSeq, taskID) // 这一拍没有再顺延：账清掉
	}
}

// npcTaskStubTick 占位推进一拍（定时器到点；测试直调）：当前步仍是占位步
// 才记一次进度，之后接自动步（多只怪／下一个占位步）。
func (s *Server) npcTaskStubTick(pl *Player, taskID uint32) {
	s.npcTaskLocked(pl, func() {
		if pl.State != PlOnline {
			return
		}
		task, track, step, ok := npcTaskCurrent(s.npcTaskCatalogOf(), pl, taskID)
		if !ok || npcTaskStepDone(track, step) {
			return
		}
		if _, scheduled := s.npcTaskAutoStepKind(pl, task, step); !scheduled {
			return
		}
		if pl.taskMovie != nil {
			s.npcTaskScheduleStub(pl, taskID) // 影像在播：这一拍顺延（结束后由收尾接上）
			return
		}
		s.trace("npc task: 占位推进 %d step=%d（%s）client=%d", taskID, step.Order, step.TrackInfo, pl.Conn1)
		if step.Subtype == taskdata.StepHunter {
			// 杀怪：官服帧序 task_ok → m18 [被杀目标]，不关对话。
			s.npcTaskStepDone(pl, taskID, npcTaskStepTail{npc: npcTaskSpawnIdentity(s.npcTaskSpawnOf(pl, step.Key))})
		} else {
			// 事件交互步：同对话窗收尾（m18 [任务 NPC] → m8）。
			home := npcTaskSpawnIdentity(s.npcTaskSpawnOf(pl, task.SubmitNpc))
			s.npcTaskStepDone(pl, taskID, npcTaskDialogTail(home, task, step.Order-1))
		}
	})
}

// ---- 追踪列表 ----

// npcTaskTraceList 解析客户端追踪列表 "id,id,…"（lua 拼串里会混进一个 0
// 占位，忽略）。
func npcTaskTraceList(list string) map[uint32]bool {
	tracked := make(map[uint32]bool)
	for _, field := range strings.Split(list, ",") {
		if id, err := strconv.Atoi(strings.TrimSpace(field)); err == nil && id > 0 {
			tracked[uint32(id)] = true
		}
	}
	return tracked
}

// pushTaskTrackRefresh 登录/切图就绪后直写在身任务的追踪列：官服登录段在
// 挂载批之后按行序连写 track=0、再连写 track=1（初始账号抓包 #601-#604，
// 仅追踪中的行）——追踪栏窗体只认 0x13 列写，挂载批的行内初值不足以让
// 任务栏显示（fork 客户端不走 m327 回报链，见接取簇尾注释）。
func (s *Server) pushTaskTrackRefresh(pl *Player) {
	if !pl.haveRoleState {
		return
	}
	s.npcTaskLocked(pl, func() {
		id := pl.entergenIdentity()
		rows := make([]uint16, 0, 4)
		for _, taskID := range pl.roleState.TaskAccepted {
			track := pl.roleState.TaskTrackOf(taskID)
			if track == nil || !track.Tracked {
				continue
			}
			if row, ok := npcTaskAcceptedRow(pl, taskID); ok {
				rows = append(rows, row)
			}
		}
		if len(rows) == 0 {
			return
		}
		out := s.taskFrameSink(pl)
		for _, row := range rows {
			out.add(entergen.TaskAcceptedGridFrame(id.ObjectID, id.OwnerID, row, entergen.GridInt(entergen.TaskColTrack, 0)))
		}
		for _, row := range rows {
			out.add(entergen.TaskAcceptedGridFrame(id.ObjectID, id.OwnerID, row, entergen.GridInt(entergen.TaskColTrack, 1)))
		}
		s.sendTaskFrames(pl, out)
	})
}

// handleTaskTraceList 客户端追踪列表（m327 [6,"id,…"]）回置追踪标志：列表
// 内的已接行按官服连写 track=0、track=1；原先追踪而不在列表里的写 0。
func (s *Server) handleTaskTraceList(pl *Player, list string) {
	if !pl.haveRoleState {
		return
	}
	s.npcTaskLocked(pl, func() {
		s.taskCollectRecountLocked(pl) // 开任务日志：收集步先对账（taskobjective.go）
		tracked := npcTaskTraceList(list)
		id := pl.entergenIdentity()
		out := s.taskFrameSink(pl)
		for _, taskID := range pl.roleState.TaskAccepted {
			track := pl.roleState.TaskTrackOf(taskID)
			if track == nil {
				continue
			}
			row, _ := npcTaskAcceptedRow(pl, taskID)
			if tracked[taskID] {
				track.Tracked = true
				out.add(entergen.TaskAcceptedGridFrame(id.ObjectID, id.OwnerID, row, entergen.GridInt(entergen.TaskColTrack, 0)))
				out.add(entergen.TaskAcceptedGridFrame(id.ObjectID, id.OwnerID, row, entergen.GridInt(entergen.TaskColTrack, 1)))
			} else if track.Tracked {
				track.Tracked = false
				out.add(entergen.TaskAcceptedGridFrame(id.ObjectID, id.OwnerID, row, entergen.GridInt(entergen.TaskColTrack, 0)))
			}
		}
		if len(out.list) == 0 {
			return
		}
		s.sendTaskFrames(pl, out)
		s.sendRoleSave(pl)
	})
}

// ---- 进场整理与链根接取 ----

// normalizeTaskTracks 进场时给「已接但没有进度行」的流程任务补进度行，并
// 把在身任务的断档追踪标志补回 true：旧流程只往已接表追加了任务号（没有
// 目标行/追踪标志，任务行也不出），且旧版接取时客户端回报链未闭合（追踪
// 栏窗体 m390 从未发过 → 客户端不上报 m327 → track 留 0），m390 重建追踪
// 栏后也没任务可显示。建号种子的功能门行（SeedTaskIDs）不是玩家接的任务，
// 不补。
func (s *Server) normalizeTaskTracks(pl *Player) {
	if !pl.haveRoleState {
		return
	}
	catalog := s.npcTaskCatalogOf()
	if catalog == nil {
		return
	}
	s.npcTaskLocked(pl, func() {
		seedAccepted, _ := rolestate.SeedTaskIDs()
		gate := make(map[uint32]bool, len(seedAccepted))
		for _, id := range seedAccepted {
			gate[id] = true
		}
		fixed := 0
		for _, id := range pl.roleState.TaskAccepted {
			if gate[id] {
				continue
			}
			track := pl.roleState.TaskTrackOf(id)
			if track == nil {
				if _, ok := catalog.TaskByID(int(id)); !ok {
					continue
				}
				track = pl.roleState.EnsureTaskTrack(id, 0)
				track.Tracked, track.Step = true, 1
				fixed++
			} else if !track.Tracked {
				track.Tracked = true
				fixed++
			}
		}
		if fixed > 0 {
			s.trace("npc task: 进场补任务进度行/追踪标志 %d 条 client=%d", fixed, pl.Conn1)
		}
	})
}

// npcAcceptSceneGuideRoots 新手引导链根的进场自动接取（官服：1340 进场约
// 15 秒后自动接取）。只认 IsGuide 链根里接取 NPC 摆放在当前场景的任务；
// 其余链根仍走首谈即接。已交过的不再接（引导是一次性的：重登进副本时在做的
// 链早走过根了），该出图的人（引导已办结却还在副本里，guideexit.go）也不接。
func (s *Server) npcAcceptSceneGuideRoots(pl *Player) {
	if !pl.haveRoleState || guideLeaveDue(pl) {
		return
	}
	catalog := s.npcTaskCatalogOf()
	if catalog == nil {
		return
	}
	pl.npcMu.Lock()
	scene := pl.npcScene
	pl.npcMu.Unlock()
	if scene == "" {
		return
	}
	placed := make(map[string]bool)
	for _, spawn := range s.sceneNPCCatalog(scene).spawns {
		placed[strings.ToLower(spawn.ConfigID)] = true
	}
	for _, task := range catalog.ChainRootsFor(true) {
		if !placed[strings.ToLower(task.AcceptNpc)] {
			continue
		}
		done := false
		s.npcTaskLocked(pl, func() { done = pl.taskCompletedContains(uint32(task.ID)) })
		if done && !task.Repeatable() {
			continue
		}
		if s.acceptNPCTask(pl, task.ID, "链根进场") {
			s.trace("npc task: 引导链根 %d 进场自动接取@%s client=%d", task.ID, scene, pl.Conn1)
		}
	}
}

// npcTaskEnterScene 进场景（NPC 物化之后）：补发 NPC 任务标记；延时接取本
// 场景的新手引导链根（官服 1340 在进场约 15 秒后自动接取；到点时按玩家
// 当时所在场景判定）。待选态（guide.go：等客户端黑幕窗点初出茅庐／再战
// 江湖）不排自动接取——点选后由 guideBeginSingle 接手。
func (s *Server) npcTaskEnterScene(pl *Player) {
	if pl.State != PlOnline || !pl.haveRoleState {
		return
	}
	pending := false
	s.npcTaskLocked(pl, func() {
		pending = pl.guidePending
		// 收集步按背包件数对账：存档里的进度是上次在线时的，这期间背包可能已经齐了
		// （taskobjective.go）。任务记录行在物化簇里已经推完，对账帧排在其后。
		s.taskCollectRecountLocked(pl)
	})
	s.pushNPCTaskMarks(pl)
	if pending {
		return
	}
	// 定时器协程上不碰玩家状态：投回事件循环（serialize.go）。
	s.afterReal(npcTaskGuideRootDelay, func() {
		s.onEventLoop(func() {
			if pl.State != PlOnline {
				return
			}
			s.npcAcceptSceneGuideRoots(pl)
		})
	})
}

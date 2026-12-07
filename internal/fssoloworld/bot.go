// bot.go AI 玩家的脑与命令族（docs/combat/AI玩家设计书.md §4.7 / §五 / §七）。
//
// 行为树只读世界状态、只产意图；意图经虚拟客户端（botnav.go 的 m15 与本文件
// 的 m431 / m211）从 dispatchCustom 进——和真人客户端同一条受理链，冷却 /
// 蓝耗 / 出招进行中的闸门原样生效，没有一条为机器人开的后门。
//
// 树的求值是**每拍无状态**的：动作叶一律当拍落定（Success / Failure），不返回
// Running。internal/behavior 的组合节点是记忆式的——子节点返回 Running 后，下拍
// 从它续跑、不再经过前面的条件叶；200ms 一拍的树上，这会让「队长走了 / 血量
// 见底 / 目标拉远」在一段动作进行期间全部不复检。所以这里把树当「带优先级的
// 每拍检查表」用：每拍从根重判，动作都是幂等的（设目的地 / 收步 / 出一招）。
//
// 拍频 botTickStep 挂战斗时钟（s.after → 事件循环）：与 GM 命令、战斗定时器
// 同一条线程，树内不加锁地读机器人 / 队长的会话态。
package fssoloworld

import (
	"encoding/binary"
	"fmt"
	"math"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/behavior"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

// ---- 参数（AI玩家设计书 §八；标注「推断」的没有证据、可调） ----

const (
	botTickStep      = 200 * time.Millisecond  // 行为树拍频（推断）
	botFirstTick     = 1200 * time.Millisecond // 登场到第一拍（参考仓同值）
	botReportStep    = 400 * time.Millisecond  // 位移上报间隔（推断）
	botWalkSpeed     = 6.0                     // 导航速度 m/s（参考仓同值）
	botArriveDist    = 0.6                     // 缺省到达半径 m
	botArriveSlack   = 0.01                    // 到站容差 m：位置经 m15 以 float32 上报，落点有 1e-6～1e-4 的舍入（见 botNavTick）
	botFollowStop    = 3.0                     // 跟随停距 m（推断）
	botFollowResume  = 4.5                     // 超过再跟 m（推断；与停距留滞回）
	botCombatStop    = 1.8                     // 「太远」阈值 m：要不大于最短射程的招（普攻射程 2）；可用招射程更短时跟着收（botCombatStopAt）
	botCombatFloor   = 0.8                     // 阈值收到再短的射程也不低于它 m（别站进怪的模型里）
	botApproachRatio = 0.7                     // 接近的停距＝阈值×它（留滞回，见 brActApproach）
	botSearchRadius  = 15.0                    // 打怪搜索半径 m（推断）
	botAssistLeash   = 25.0                    // 离队长超过它就不打了、先归队 m（推断）
	botAcquireStep   = time.Second             // 选怪最短间隔（没目标时不每拍扫场景）
	botTeleportDist  = 60.0                    // 离队长超过它直接落位 m（推断）
	botTeleportSide  = 2.0                     // 落位点：队长身侧几米（推断）
	botRetreatHP     = 0.30                    // 血量低于它停手、只跟随（推断）
	botCastInterval  = 1100 * time.Millisecond // 出招间隔（参考仓 GCD 同值；各招自身冷却另算）
	botSpawnAhead    = 3.0                     // 落位：生成者面朝 3m（推断）
	botOrbit         = 4.0                     // 多只环绕半径 m（推断）
	botPerPlayerMax  = 5                       // 单人生成上限（v1.0 同值）
	botServerMax     = 50                      // 全服上限（推断；NINEYIN_BOT_MAX）
)

// botMax 全服机器人上限（NINEYIN_BOT_MAX 覆盖）。
func botMax() int {
	if v, err := strconv.Atoi(os.Getenv("NINEYIN_BOT_MAX")); err == nil && v > 0 {
		return v
	}
	return botServerMax
}

// botMode 行为模式。
type botMode uint8

const (
	botFollow botMode = iota // 跟随队长
	botAssist                // 陪打：跟随＋打怪
	botFoe                   // 对打（M2：玩家打玩家，未实现）
)

func (m botMode) String() string {
	switch m {
	case botAssist:
		return "assist"
	case botFoe:
		return "foe"
	}
	return "follow"
}

// botState 机器人会话态（pl.bot；nil＝真人）。事件循环上读写，不落库。
type botState struct {
	owner       uint64 // 生成者（persistKey）
	leader      uint64 // 队长（persistKey）；跟随 / 协同的对象
	mode        botMode
	tree        behavior.Node[*botBrain]
	nav         botNav
	skills      []string  // 可用招式 ConfigID（懒建；解析规则见 botLearnSkills）
	reach       float64   // 可用招里最短的射程 m（0＝都是非范围技；botLearnSkills）
	seq         int       // 轮换游标
	nextCast    time.Time // 最早下一次出招
	nextAcquire time.Time // 最早下一次选怪
	target      uint64    // 当前 NPC 目标键（objectID | ownerID<<32）
	mirror      map[string]string
	retired     bool // 已下场（标记保留：在途定时器的帧仍要走机器人出口）
}

// botBrain 行为树黑板：树内只经它碰世界。
type botBrain struct {
	s   *Server
	bot *Player
	b   *botState
}

// botTick 机器人一拍：导航 → 树 → 属性镜像。自续下一拍。节拍全部取
// combatNow（战斗时钟）：与命中 / 收招同钟，测试可拨。
func (s *Server) botTick(bot *Player) {
	b := bot.bot
	if !bot.botLive() || bot.State != PlOnline {
		return // 已下场：心跳就此停
	}
	s.after(botTickStep, func() { s.botTick(bot) })
	brain := &botBrain{s: s, bot: bot, b: b}
	s.botNavTick(bot, b, combatNow(), brain.botCasting())
	b.tree.Tick(brain)
	s.botMirrorProps(bot, true)
}

// ---- 树装配 ----

// botBuildTree 按模式建树（代码定义；Q-B5）。每拍从根重判，见文件头。
//
//	跟随   队长不在 → 收步 ｜ 离队长远 → 跟上（超远直接落位）｜ 否则站定
//	陪打   队长不在 → 收步
//	       ｜ 血量够 且 离队长不远：
//	           有目标 → 出招中：站定 ｜ 超射程：接近 ｜ 能出：出一招 ｜ 否则等
//	           没目标 → 选怪（选不到落到下面的跟随）
//	       ｜ 离队长远 → 跟上 ｜ 否则站定
func botBuildTree(mode botMode) behavior.Node[*botBrain] {
	follow := behavior.Sel(
		behavior.Seq(behavior.If(brLeaderGone), behavior.Do(brActStop)),
		behavior.Seq(behavior.If(brLeaderFar), behavior.Do(brActFollow)),
		behavior.Do(brActStand),
	)
	if mode != botAssist {
		return follow
	}
	fight := behavior.Sel(
		behavior.Seq(behavior.If(brHasTarget), behavior.Sel(
			behavior.Seq(behavior.If(brCasting), behavior.Do(brActStand)),
			behavior.Seq(behavior.If(brTargetFar), behavior.Do(brActApproach)),
			behavior.Seq(behavior.If(brCastReady), behavior.Do(brActCast)),
			behavior.Do(brActStand),
		)),
		behavior.Do(brActAcquire), // 选不到（Failure）→ 落到下面的跟随
	)
	return behavior.Sel(
		behavior.Seq(behavior.If(brLeaderGone), behavior.Do(brActStop)),
		behavior.Seq(behavior.If(brHP_OK), behavior.If(brNearLeader), fight),
		behavior.Seq(behavior.If(brLeaderFar), behavior.Do(brActFollow)),
		behavior.Do(brActStand),
	)
}

// ---- 条件叶 ----

// botLeader 队长玩家（不在线 / 换场景＝无）。
func (br *botBrain) botLeader() *Player {
	leader := br.s.playerByKey(br.b.leader)
	if leader == nil || leader.State != PlOnline {
		return nil
	}
	br.bot.npcMu.Lock()
	botScene := br.bot.npcScene
	br.bot.npcMu.Unlock()
	leader.npcMu.Lock()
	leaderScene := leader.npcScene
	leader.npcMu.Unlock()
	if botScene == "" || leaderScene != botScene {
		return nil
	}
	return leader
}

// botLeaderDist 离队长的平面距离。
func (br *botBrain) botLeaderDist() float64 {
	p := br.bot.roleState.Position
	q := br.botLeader().roleState.Position
	return dist2D(p[0], p[2], q[0], q[2])
}

func brLeaderGone(br *botBrain) bool { return br.botLeader() == nil }

func brLeaderFar(br *botBrain) bool {
	return br.botLeader() != nil && br.botLeaderDist() > botFollowResume
}

// brNearLeader 打怪拴绳：离队长太远先归队。
func brNearLeader(br *botBrain) bool { return br.botLeaderDist() <= botAssistLeash }

// brHP_OK 血量不在停手线下。
func brHP_OK(br *botBrain) bool {
	st := &br.bot.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	return !st.live.ready || st.live.maxHP <= 0 ||
		float64(st.live.hp) > float64(st.live.maxHP)*botRetreatHP
}

// botCasting 出招进行中。
func (br *botBrain) botCasting() bool {
	st := &br.bot.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.curSkill != ""
}

func brCasting(br *botBrain) bool { return br.botCasting() }

// botTargetFighter 当前目标的战斗体（无 / 死 / 已撤＝nil，顺手清掉目标键）。
func (br *botBrain) botTargetFighter() *npcFighter {
	if br.b.target == 0 {
		return nil
	}
	br.bot.npcMu.Lock()
	scene := br.bot.npcScene
	br.bot.npcMu.Unlock()
	f := br.s.fighterBySpawn(scene, br.b.target)
	if f == nil || f.isDead() {
		br.b.target = 0
		return nil
	}
	return f
}

func brHasTarget(br *botBrain) bool { return br.botTargetFighter() != nil }

// botTargetDist 离目标的平面距离（目标已失效＝＋∞）。
func (br *botBrain) botTargetDist() float64 {
	f := br.botTargetFighter()
	if f == nil {
		return math.MaxFloat64
	}
	f.mu.Lock()
	dx, dz := f.pos[0]-br.bot.roleState.Position[0], f.pos[2]-br.bot.roleState.Position[2]
	f.mu.Unlock()
	return math.Hypot(dx, dz)
}

// botCombatStopAt 战斗里判「太远」的阈值：缺省 botCombatStop；可用招里有射程更
// 短的，收到那一招够得着的地方（不低于 botCombatFloor）——否则出了招也是超距被
// 拒。接近的停距＝它 × botApproachRatio（见 brActApproach）。
func (br *botBrain) botCombatStopAt() float64 {
	br.botLearnSkills()
	stop := botCombatStop
	if br.b.reach > 0 && br.b.reach < stop {
		stop = max(br.b.reach, botCombatFloor)
	}
	return stop
}

func brTargetFar(br *botBrain) bool { return br.botTargetDist() > br.botCombatStopAt() }

// brCastReady 出招闸：过了出招间隔、没在出招中、有冷却好、付得起消耗且够得着
// 目标的招。
func brCastReady(br *botBrain) bool {
	if combatNow().Before(br.b.nextCast) || br.botCasting() {
		return false
	}
	br.botLearnSkills()
	_, ok := botPickSkill(br, br.botTargetDist())
	return ok
}

// ---- 动作叶（幂等，当拍落定） ----

func brActStop(br *botBrain) behavior.Status {
	botStand(br.b)
	return behavior.Success
}

func brActStand(br *botBrain) behavior.Status {
	botStand(br.b)
	return behavior.Success
}

// brActFollow 跟上队长：超远直接落位到身旁，否则走过去。
func brActFollow(br *botBrain) behavior.Status {
	leader := br.botLeader()
	if leader == nil {
		return behavior.Failure
	}
	p := leader.roleState.Position
	if br.botLeaderDist() > botTeleportDist {
		br.s.botTeleport(br.bot, br.b, p)
		return behavior.Success
	}
	botWalkTo(br.b, p[0], p[2], botFollowStop)
	return behavior.Success
}

func brActApproach(br *botBrain) behavior.Status {
	f := br.botTargetFighter()
	if f == nil {
		return behavior.Failure
	}
	f.mu.Lock()
	x, z := f.pos[0], f.pos[2]
	f.mu.Unlock()
	// 停距要比「太远」的阈值小一截：两者相等时浮点噪声会让距离永远比阈值大一
	// 丁点——导航判到站、树又判太远、重设目的地，卡在怪的面前永远不出招。
	botWalkTo(br.b, x, z, br.botCombatStopAt()*botApproachRatio)
	return behavior.Success
}

// brActAcquire 选怪：队长的当前目标（最近选靶 / 交手中的怪）优先，否则
// botSearchRadius 内最近的怪。
//
// ① 队长的目标按键直接解析——findNPCSpawn 同时查摆放目录与运行时对象：GM
// 训练木桩是队长名下的动态对象，不在场景摆放里，扫目录扫不到它。不还手的也
// 接手（队长点名打木桩就是打木桩）；只要还在队长拴绳范围内就接，不管离机器人
// 多远。
// ② 自主选怪扫的是场景摆放（战斗体是懒建的——没人打过的怪不在战斗体表里）；
// 跳过不可攻击的、不还手的（木桩 / 功能 NPC——没点名不去惹）、离场的（死亡
// 窗口内的、未揭示的副本补位）。
func brActAcquire(br *botBrain) behavior.Status {
	b, bot := br.b, br.bot
	now := combatNow()
	if now.Before(b.nextAcquire) {
		return behavior.Failure
	}
	b.nextAcquire = now.Add(botAcquireStep)
	bot.npcMu.Lock()
	scene := bot.npcScene
	bot.npcMu.Unlock()
	if scene == "" {
		return behavior.Failure
	}

	var preferred []uint64
	var leaderPos [4]float64
	if leader := br.botLeader(); leader != nil {
		leaderPos = leader.roleState.Position
		st := &leader.combat
		st.mu.Lock()
		if st.selected != 0 {
			preferred = append(preferred, st.selected)
		}
		for _, rel := range st.live.relations {
			preferred = append(preferred, rel.target)
		}
		st.mu.Unlock()
	}
	for _, want := range preferred {
		f := br.s.fighterBySpawn(scene, want)
		if f == nil || f.isDead() {
			continue
		}
		f.mu.Lock()
		x, z := f.pos[0], f.pos[2]
		f.mu.Unlock()
		if dist2D(x, z, leaderPos[0], leaderPos[2]) <= botAssistLeash {
			br.botSetTarget(want)
			return behavior.Success
		}
	}

	pos := bot.roleState.Position
	catalog := br.s.sceneNPCCatalog(scene)
	type candidate struct {
		spawn npcfeed.Spawn
		x, z  float64
	}
	var near *candidate
	best := math.MaxFloat64
	for _, spawn := range catalog.spawns {
		if catalog.spawnGone(spawn.ObjectID) || !attackable(spawn) || passive(spawn) {
			continue
		}
		catalog.combatMu.Lock()
		f := catalog.combat[spawn.ObjectID]
		catalog.combatMu.Unlock()
		if f != nil && f.isDead() {
			continue
		}
		c := &candidate{spawn: spawn, x: float64(spawn.X), z: float64(spawn.Z)}
		if f != nil {
			f.mu.Lock()
			c.x, c.z = f.pos[0], f.pos[2]
			f.mu.Unlock()
		}
		if d := dist2D(c.x, c.z, pos[0], pos[2]); d <= botSearchRadius && d < best {
			best, near = d, c
		}
	}
	if near == nil {
		return behavior.Failure
	}
	br.botSetTarget(uint64(near.spawn.ObjectID) | uint64(near.spawn.OwnerID)<<32)
	return behavior.Success
}

// botSetTarget 记目标；目标变了才发 m431（经消息通道：受理通用，服务端记最近
// 选靶供 m211 回落；对非尸体目标它会回 m25 并起一个 5s 看门狗——帧进机器人
// 出口被丢，所以不在每拍重复发）。
func (br *botBrain) botSetTarget(key uint64) {
	if key == 0 || key == br.b.target {
		return
	}
	br.b.target = key
	var raw [8]byte
	binary.LittleEndian.PutUint32(raw[:], uint32(key))
	binary.LittleEndian.PutUint32(raw[4:], uint32(key>>32))
	br.s.dispatchCustom(br.bot, entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: clientCustomSelectTarget}, {Type: 8, Raw: raw},
	}})
}

// brActCast 出一招：m211（目标在 [10]；布局＝parseSkillCast 与测试的 castMessage
// 同形）。先收步——出招期间锁位。
func brActCast(br *botBrain) behavior.Status {
	skill, ok := botPickSkill(br, br.botTargetDist())
	if !ok {
		return behavior.Failure
	}
	f := br.botTargetFighter()
	if f == nil {
		return behavior.Failure
	}
	f.mu.Lock()
	tx, ty, tz := f.pos[0], f.pos[1], f.pos[2]
	f.mu.Unlock()
	pos := br.bot.roleState.Position
	botStand(br.b)
	dx, dz := tx-pos[0], tz-pos[2]
	var raw [8]byte
	binary.LittleEndian.PutUint32(raw[:], uint32(br.b.target))
	binary.LittleEndian.PutUint32(raw[4:], uint32(br.b.target>>32))
	f32 := func(v float64) entergen.CustomInboundValue {
		return entergen.CustomInboundValue{Type: 4, Float32: float32(v)}
	}
	br.s.dispatchCustom(br.bot, entergen.CustomInbound{Opcode: 0x0A, Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: clientCustomUseSkill}, {Type: 6, Text: skill},
		f32(pos[0]), f32(pos[1]), f32(pos[2]), f32(math.Atan2(dx, dz)),
		{Type: 4}, {Type: 4}, {Type: 4}, {Type: 6}, // 地面点（范围点地技才带）＋占位
		{Type: 8, Raw: raw},
		f32(tx), f32(ty), f32(tz),
	}})
	br.b.seq++
	br.b.nextCast = combatNow().Add(botCastInterval)
	return behavior.Success
}

// ---- 招式集 ----

// botLearnSkills 懒建可用招式集：档内已学（skillDefinition 同一条判定的入口）
// ＋带伤害包＋非锁定 / 非冲锋（锁定技与冲锋要 m220 / m212 申报，M1 不履约）。
func (br *botBrain) botLearnSkills() {
	if br.b.skills != nil {
		return
	}
	br.b.skills, br.b.reach = []string{}, 0
	for _, learned := range br.bot.roleState.Skills {
		def, ok := br.s.skillDefinition(br.bot, learned.ConfigID)
		if !ok || def.DamageCalculate == 0 || def.Script == skilldata.ScriptLock || def.CanRush {
			continue
		}
		br.b.skills = append(br.b.skills, def.ID)
		if def.TargetShape.Kind != 0 && (br.b.reach == 0 || def.CastRange < br.b.reach) {
			br.b.reach = def.CastRange
		}
	}
}

// botPickSkill 取下一招：按轮换序找第一个「这一拍发出去会被受理」的——与服务端
// 受理闸门同口径（skill.go planSkillCast）：冷却就绪、付得起消耗（蓝 / 怒气 /
// 气血不足的招不选——选了也会被 707 拒掉）、目标在这一招的射程带内。dist＝离
// 目标的平面距离。在树里就判掉，不靠被拒来试：被拒的应答进了机器人出口就被
// 丢掉，它自己不知道，白挥一招还占掉一个出招间隔。
func botPickSkill(br *botBrain, dist float64) (string, bool) {
	if len(br.b.skills) == 0 {
		return "", false
	}
	st := &br.bot.combat
	nowMS := filetimeMS(combatNow())
	st.mu.Lock()
	defer st.mu.Unlock()
	br.s.ensureLiveLocked(st, br.bot)
	st.ensureVitals(br.bot)
	for i := 0; i < len(br.b.skills); i++ {
		id := br.b.skills[(br.b.seq+i)%len(br.b.skills)]
		def, ok := br.s.skillDefinition(br.bot, id)
		if !ok || !botSkillInRange(def, dist) {
			continue
		}
		hpCost, mpCost, spCost, _ := effectiveSkillConsume(br.bot, st, def)
		if mpCost > st.mp || spCost > st.live.sp || hpCost > 0 && st.live.hp <= hpCost {
			continue
		}
		if reason := cooldownGate(st.cooldowns, st.lastTaoLu, def, nowMS); reason == "" {
			return id, true
		}
	}
	return "", false
}

// botSkillInRange 离目标 dist 处出这一招，会不会被射程闸门拒（planSkillCast 同
// 口径）：TargetShape.Kind 0＝非范围技，没有射程闸门；否则 dist 不得大于 CastRange
// （超距），圆（Kind 1）带最小半径 Para1 时不得小于它（太近）。扇形 / 矩形的 Para1
// 是角度 / 宽，不是下限。高度差闸门（HeightDiff）不在这里判——机器人不随地形。
func botSkillInRange(def skilldata.Definition, dist float64) bool {
	if def.TargetShape.Kind == 0 {
		return true
	}
	if dist > def.CastRange {
		return false
	}
	return def.TargetShape.Kind != 1 || def.TargetShape.Para1 <= 0 || dist >= def.TargetShape.Para1
}

// ---- GM 命令族 ----

// gmBotCommand gm bot <who> …（gmcmd.go case "bot"；命令体在事件循环上）。
//
//	gm bot <who> spawn [name=X] [mode=follow|assist] [n=1..5]
//	gm bot <who> clear / list
//	gm bot <who> follow [<队长>] / assist [<队长>]   切模式；队长缺省＝<who>
//	gm bot <who> dismiss <名>
//
// 对打（mode=foe）是 M2，未实现；设计书里的 skills= / taolu= / hp= / dmg= /
// tree=dump 也还没做——选项一律显式报错，不静默忽略。
func (s *Server) gmBotCommand(nc net.Conn, owner *Player, who string, fields []string) {
	sub := "spawn"
	if len(fields) >= 3 {
		sub = strings.ToLower(fields[2])
	}
	switch sub {
	case "clear":
		fmt.Fprintf(nc, ">gm bot %s: cleared %d bot(s)\r", who, s.botClear(owner))
		return
	case "list":
		s.gmBotList(nc, owner)
		return
	case "foe":
		fmt.Fprintf(nc, ">gm bot %s: 对打（玩家打玩家）是 M2，未实现\r", who)
		return
	case "follow", "assist":
		mode := botFollow
		if sub == "assist" {
			mode = botAssist
		}
		leader := persistKey(owner.Conn1, owner.Conn2)
		if len(fields) >= 4 {
			pl := s.players.FindByName(fields[3])
			if pl == nil {
				pl = s.players.FindByAccount(fields[3])
			}
			if pl == nil || pl.State != PlOnline || pl.bot != nil {
				fmt.Fprintf(nc, ">gm bot %s: 队长 %q 不在线\r", who, fields[3])
				return
			}
			leader = persistKey(pl.Conn1, pl.Conn2)
		}
		n := 0
		for _, bot := range s.botOwned(owner) {
			bot.bot.mode, bot.bot.leader, bot.bot.tree = mode, leader, botBuildTree(mode)
			n++
		}
		if n == 0 {
			fmt.Fprintf(nc, ">gm bot %s: no bots\r", who)
			return
		}
		fmt.Fprintf(nc, ">gm bot %s: %d bot(s) -> %s\r", who, n, sub)
		return
	case "dismiss":
		if len(fields) < 4 {
			fmt.Fprintf(nc, ">usage: gm bot <who> dismiss <名>\r")
			return
		}
		for _, bot := range s.botOwned(owner) {
			if bot.Name == fields[3] {
				s.botRetire(bot)
				fmt.Fprintf(nc, ">gm bot %s: dismissed %s\r", who, bot.Name)
				return
			}
		}
		fmt.Fprintf(nc, ">gm bot %s: %q not found\r", who, fields[3])
		return
	case "spawn":
	default:
		fmt.Fprintf(nc, ">usage: gm bot <who> [spawn|clear|list|follow|assist|dismiss] ...\r")
		return
	}
	// spawn 选项。
	name, count, mode := "", 1, botFollow
	for _, field := range fields[3:] {
		key, value, _ := strings.Cut(field, "=")
		switch strings.ToLower(key) {
		case "name":
			name = strings.ReplaceAll(value, "_", " ")
		case "mode":
			switch strings.ToLower(value) {
			case "assist":
				mode = botAssist
			case "follow", "":
				mode = botFollow
			case "foe":
				fmt.Fprintf(nc, ">gm bot %s: 对打（玩家打玩家）是 M2，未实现\r", who)
				return
			default:
				fmt.Fprintf(nc, ">gm bot %s: unknown mode %q\r", who, value)
				return
			}
		case "n":
			n, err := strconv.Atoi(value)
			if err != nil || n < 1 || n > botPerPlayerMax {
				fmt.Fprintf(nc, ">gm bot %s: n=%q 不在 1..%d\r", who, value, botPerPlayerMax)
				return
			}
			count = n
		case "skills", "taolu", "hp", "dmg", "tree":
			fmt.Fprintf(nc, ">gm bot %s: 选项 %s= 未实现（机器人目前只用档案里已学的招式）\r", who, key)
			return
		default:
			fmt.Fprintf(nc, ">gm bot %s: unknown option %q\r", who, field)
			return
		}
	}
	spawned := 0
	var names []string
	for i := 0; i < count; i++ {
		// 多只：环绕半径上按序散开角度。
		ahead, angle := botSpawnAhead, 0.0
		if i > 0 {
			ahead = botOrbit
			angle = float64(i) * (2 * math.Pi) / float64(max(count, 1))
		}
		bot, err := s.botSpawn(owner, mode, name, ahead, angle)
		if err != nil {
			fmt.Fprintf(nc, ">gm bot %s: %v\r", who, err)
			break
		}
		spawned++
		names = append(names, bot.Name)
	}
	fmt.Fprintf(nc, ">gm bot %s: spawned %d bot(s) mode=%s\r", who, spawned, mode)
	if len(names) > 0 {
		fmt.Fprintf(nc, ">%s\r", strings.Join(names, ", "))
	}
}

// gmBotList 场上机器人清单：>名|模式|状态|血/上限|目标|坐标。
func (s *Server) gmBotList(nc net.Conn, owner *Player) {
	bots := s.botOwned(owner)
	if len(bots) == 0 {
		fmt.Fprintf(nc, ">gm bot: no bots\r")
		return
	}
	for _, bot := range bots {
		b := bot.bot
		st := &bot.combat
		st.mu.Lock()
		hp, maxHP, casting := st.live.hp, st.live.maxHP, st.curSkill != ""
		st.mu.Unlock()
		state := "stand"
		if b.nav.hasDest {
			state = "walk"
		}
		if casting {
			state = "cast"
		}
		p := bot.roleState.Position
		fmt.Fprintf(nc, ">%s|%s|%s|%d/%d|%#x|(%d,%d)\r", bot.Name, b.mode, state, hp, maxHP, b.target, int(p[0]), int(p[2]))
	}
}

// botOwned 某生成者的在场机器人（快照序）。
func (s *Server) botOwned(owner *Player) []*Player {
	key := persistKey(owner.Conn1, owner.Conn2)
	var out []*Player
	for _, bot := range s.players.Snapshot() {
		if bot.botLive() && bot.bot.owner == key {
			out = append(out, bot)
		}
	}
	return out
}

// botClear 清除某生成者的全部机器人。
func (s *Server) botClear(owner *Player) int {
	n := 0
	for _, bot := range s.botOwned(owner) {
		s.botRetire(bot)
		n++
	}
	return n
}

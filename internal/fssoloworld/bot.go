// bot.go AI 玩家的脑与命令族（docs/combat/AI玩家设计书.md §4.7 / §五 / §七）。
//
// 行为树只读世界状态、只产意图；意图经虚拟客户端（botnav.go 的 m15 与本文件
// 的 m431 / m211 / m54 格挡 / m240 打坐）从 dispatchCustom 进——和真人客户端同一条
// 受理链，冷却 / 蓝耗 / 出招进行中的闸门原样生效，没有一条为机器人开的后门。
//
// 树每拍从根重判（internal/behavior 的组合节点是反应式的：前面的条件每拍复检，
// 在跑的分支被抢占时收 Halt；docs/combat/行为树系统设计书.md）。这里的动作叶
// 仍当拍落定（Success / Failure）、写成幂等的「确保型」——设目的地 / 收步 /
// 出一招；限频挂在装饰器上（出招间隔 Cool、选怪间隔 Every），叶子不记时刻。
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
	"github.com/lizhanyin/9yin-server-go/internal/rule"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

// ---- 参数（AI玩家设计书 §八；标注「推断」的没有证据、可调） ----

var (
	botTickStep      = rule.Duration("Bot", "TickStep", "MS", 200*time.Millisecond, "行为树拍频（推断）")
	botFirstTick     = rule.Duration("Bot", "FirstTick", "MS", 1200*time.Millisecond, "登场到第一拍（参考仓同值）")
	botReportStep    = rule.Duration("Bot", "ReportStep", "MS", 400*time.Millisecond, "位移上报间隔（推断）")
	botWalkSpeed     = rule.Float("Bot", "WalkSpeed", "Value", 6.0, "导航速度 m/s（参考仓同值）")
	botArriveDist    = rule.Float("Bot", "ArriveDist", "Value", 0.6, "缺省到达半径 m")
	botArriveSlack   = rule.Float("Bot", "ArriveSlack", "Value", 0.01, "到站容差 m：位置经 m15 以 float32 上报，落点有 1e-6～1e-4 的舍入（见 botNavTick）")
	botFollowStop    = rule.Float("Bot", "FollowStop", "Value", 3.0, "跟随停距 m（推断）")
	botFollowResume  = rule.Float("Bot", "FollowResume", "Value", 4.5, "超过再跟 m（推断；与停距留滞回）")
	botCombatStop    = rule.Float("Bot", "CombatStop", "Value", 1.8, "「太远」阈值 m：要不大于最短射程的招（普攻射程 2）；可用招射程更短时跟着收（botCombatStopAt）")
	botCombatFloor   = rule.Float("Bot", "CombatFloor", "Value", 0.8, "阈值收到再短的射程也不低于它 m（别站进怪的模型里）")
	botApproachRatio = rule.Float("Bot", "ApproachRatio", "Value", 0.7, "接近的停距＝阈值×它（留滞回，见 brActApproach）")
	botSearchRadius  = rule.Float("Bot", "SearchRadius", "Value", 15.0, "打怪搜索半径 m（推断）")
	botAssistLeash   = rule.Float("Bot", "AssistLeash", "Value", 25.0, "离队长超过它就不打了、先归队 m（推断）")
	botAcquireStep   = rule.Duration("Bot", "AcquireStep", "MS", time.Second, "选怪最短间隔（没目标时不每拍扫场景）")
	botTeleportDist  = rule.Float("Bot", "TeleportDist", "Value", 60.0, "离队长超过它直接落位 m（推断）")
	botTeleportSide  = rule.Float("Bot", "TeleportSide", "Value", 2.0, "落位点：队长身侧几米（推断）")
	botRetreatHP     = rule.Float("Bot", "RetreatHP", "Value", 0.30, "血量低于它停手、只跟随（推断）")
	botCastInterval  = rule.Duration("Bot", "CastInterval", "MS", 1100*time.Millisecond, "出招间隔（参考仓 GCD 同值；各招自身冷却另算）")
	botSpawnAhead    = rule.Float("Bot", "SpawnAhead", "Value", 3.0, "落位：生成者面朝 3m（推断）")
	botOrbit         = rule.Float("Bot", "Orbit", "Value", 4.0, "多只环绕半径 m（推断）")
	botPerPlayerMax  = rule.Int("Bot", "PerPlayerMax", "Value", 5, "单人生成上限（v1.0 同值）")
	botServerMax     = rule.Int("Bot", "ServerMax", "Value", 50, "全服上限（推断；NINEYIN_BOT_MAX）")
	botGuardLowHP    = rule.Float("Bot", "GuardLowHP", "Value", 0.5, "主进攻的分类只在血量不高于它时才架（推断）")
	botGuardParry    = int32(2 * parryValuePerHit) // 格挡值不低于它才举架：见底后回到够挡两击再架，不然每回 1 点就架一次、一击又见底（推断）
)

// botMax 全服机器人上限（NINEYIN_BOT_MAX 覆盖）。
func botMax() int {
	if v, err := strconv.Atoi(os.Getenv("NINEYIN_BOT_MAX")); err == nil && v > 0 {
		return v
	}
	return botServerMax
}

// botStyle 分类（gm bot style=）：架招的勤惰。
type botStyle uint8

const (
	botStyleNone    botStyle = iota // 不格挡（缺省）
	botStyleAttack                  // 主进攻：格挡少——血量吃紧才架
	botStyleDefense                 // 主防御：格挡多——对手一起手就架
)

func (s botStyle) String() string {
	switch s {
	case botStyleAttack:
		return "attack"
	case botStyleDefense:
		return "defense"
	}
	return "-"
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
	owner    uint64 // 生成者（persistKey）
	leader   uint64 // 队长（persistKey）；跟随 / 协同的对象
	mode     botMode
	style    botStyle // 分类：主进攻 / 主防御（架招分支的勤惰）
	tree     *behavior.Tree[*botBrain]
	nav      botNav
	skills   []string          // 可出招式 ConfigID（懒建；解析规则见 botLearnSkills）
	yunGong  map[string]string // 其中的运功：招式 ConfigID → 落在自己身上挂的 buff（botLearnSkills）
	skillSet []string          // 配置指定的出招范围（gm bot taolu= / skills=；nil＝档内已学的，botconfig.go）
	taolu    *botTaolu         // 配置的套路（清单显示用；没配 nil）
	dmg      int               // 每击固定伤害（gm bot dmg=N；0＝按公式）
	reach    float64           // 出招里最短的射程 m（0＝都是非范围技；botLearnSkills）
	seq      int               // 轮换游标
	target   uint64            // 当前 NPC 目标键（objectID | ownerID<<32）
	mirror   map[string]string
	retired  bool // 已下场（标记保留：在途定时器的帧仍要走机器人出口）
}

// botBrain 行为树黑板：树内只经它碰世界。guarded / sat 是这一拍的姿态声明（架招 /
// 打坐分支走过才置位），收尾时没声明的姿态收掉——见 botPostureSync。
type botBrain struct {
	s       *Server
	bot     *Player
	b       *botState
	guarded bool
	sat     bool
}

// botTick 机器人一拍：导航 → 树 → 姿态收尾 → 属性镜像。自续下一拍。节拍全部取
// combatNow（战斗时钟）：与命中 / 收招同钟，测试可拨。
func (s *Server) botTick(bot *Player) {
	b := bot.bot
	if !bot.botLive() || bot.State != PlOnline {
		return // 已下场：心跳就此停
	}
	s.after(botTickStep, func() { s.botTick(bot) })
	if playerDownState(bot) != 0 {
		// 倒地（重伤 / 休克，pvp.go）：不走导航与行为树，只镜像属性（对端看得到倒地
		// 态）；到点自动起身（hitPlayer 排的定时器）。
		s.botMirrorProps(bot, true)
		return
	}
	brain := &botBrain{s: s, bot: bot, b: b}
	now := combatNow()
	s.botNavTick(bot, b, now, brain.botCasting())
	b.tree.Tick(brain, now)
	brain.botPostureSync()
	s.botMirrorProps(bot, true)
}

// ---- 树装配 ----

// botBuildTree 按模式建树（代码定义；Q-B5）。每拍从根重判，见文件头。
//
//	跟随   队长不在 → 收步 ｜ 离队长远 → 跟上（超远直接落位）｜ 该架 → 架招 ｜ 该歇 → 打坐 ｜ 否则站定
//	陪打   队长不在 → 收步
//	       ｜ 血量够 且 离队长不远：
//	           有目标 → 出招中：站定 ｜ 该架 → 架招 ｜ 超射程：接近 ｜ 能出：出一招 ｜ 该歇 → 打坐 ｜ 否则站定
//	           没目标 → 选怪（选不到落到下面的跟随）
//	       ｜ 离队长远 → 跟上 ｜ 该架 → 架招 ｜ 该歇 → 打坐 ｜ 否则站定
//
// 架招（分类）、打坐（回血回蓝）是两个姿态分支，排在「跟上」之后——离队长远先归队。打坐也是
// 「有目标却出不了招」的兜底：蓝耗光的机器人对着活目标干站，脱战后坐下回蓝才打得下去。
func botBuildTree(mode botMode) *behavior.Tree[*botBrain] {
	guard := func() behavior.Node[*botBrain] {
		return behavior.Seq(behavior.If(brGuardWanted), behavior.Do(brActGuard))
	}
	rest := func() behavior.Node[*botBrain] {
		return behavior.Sel(
			behavior.Seq(behavior.If(brRestWanted), behavior.Do(brActSit)),
			behavior.Do(brActStand),
		)
	}
	follow := behavior.Sel(
		behavior.Seq(behavior.If(brLeaderGone), behavior.Do(brActStop)),
		behavior.Seq(behavior.If(brLeaderFar), behavior.Do(brActFollow)),
		guard(),
		rest(),
	)
	if mode != botAssist {
		return behavior.New(follow)
	}
	fight := behavior.Sel(
		behavior.Seq(behavior.If(brHasTarget), behavior.Sel(
			behavior.Seq(behavior.If(brCasting), behavior.Do(brActStand)),
			guard(),
			behavior.Seq(behavior.If(brTargetFar), behavior.Do(brActApproach)),
			behavior.Seq(behavior.If(brCastReady), behavior.Cool(botCastInterval, behavior.Do(brActCast))),
			rest(),
		)),
		behavior.Every(botAcquireStep, behavior.Do(brActAcquire)), // 选不到（Failure）→ 落到下面的跟随
	)
	return behavior.New(behavior.Sel(
		behavior.Seq(behavior.If(brLeaderGone), behavior.Do(brActStop)),
		behavior.Seq(behavior.If(brHP_OK), behavior.If(brNearLeader), fight),
		behavior.Seq(behavior.If(brLeaderFar), behavior.Do(brActFollow)),
		guard(),
		rest(),
	))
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

// brRestWanted 该歇了：脱战（没有战斗活动、不在战斗态）且血或蓝不满。战斗 / 脱战过渡
// 中服务端拒绝进入打坐（sitcross.go），这里先判掉，不每拍去撞。
func brRestWanted(br *botBrain) bool {
	st := &br.bot.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	if !st.live.ready || st.live.down != 0 || !st.live.fightAt.IsZero() || st.live.logic == logicFighting {
		return false
	}
	if st.live.hp > 0 && st.live.hp < st.live.maxHP {
		return true
	}
	return st.mpReady && st.mp < playerMaxMP(br.bot)
}

// brGuardWanted 该架了：分类不是「不格挡」、自己没在出招、格挡值够架且架得住（没有破架
// debuff），且打过它的对手里有正在起手的。主防御见起手就架；主进攻只在血量不高于
// botGuardLowHP 时才架。架不了的先在树里判掉——受理链拒了只留一行日志，机器人不知道，
// 每拍重发就是刷日志。
func brGuardWanted(br *botBrain) bool {
	if br.b.style == botStyleNone || br.botCasting() || !br.botThreatCasting() {
		return false
	}
	if br.b.style == botStyleAttack && br.botHPRatio() > botGuardLowHP {
		return false
	}
	return br.s.parryValue(br.bot) >= botGuardParry && br.s.canEnterParry(br.bot)
}

// botHPRatio 血量占上限的比例（生存态没建＝满血）。
func (br *botBrain) botHPRatio() float64 {
	st := &br.bot.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	if !st.live.ready || st.live.maxHP <= 0 {
		return 1
	}
	return float64(st.live.hp) / float64(st.live.maxHP)
}

// botThreatCasting 打到机器人头上的对手里有正在起手的：它的 NPC 目标，或关系表里
// （打过它的）NPC / 玩家。NPC 起手到首击有几百毫秒，200ms 一拍赶得上架。
// shortcut: 只看自己的目标和关系表里的对手——没打过它、也不是它目标的人起手不架。
func (br *botBrain) botThreatCasting() bool {
	bot := br.bot
	st := &bot.combat
	st.mu.Lock()
	keys := []uint64{br.b.target}
	for _, rel := range st.live.relations {
		keys = append(keys, rel.target)
	}
	st.mu.Unlock()
	bot.npcMu.Lock()
	scene := bot.npcScene
	bot.npcMu.Unlock()
	seen := map[uint64]bool{}
	for _, key := range keys {
		if key == 0 || seen[key] {
			continue
		}
		seen[key] = true
		if f := br.s.fighterBySpawn(scene, key); f != nil {
			f.mu.Lock()
			casting := f.cast != nil
			f.mu.Unlock()
			if casting {
				return true
			}
			continue
		}
		if other := br.s.playerTargetByKey(bot, key); other != nil {
			ost := &other.combat
			ost.mu.Lock()
			casting := ost.curSkill != ""
			ost.mu.Unlock()
			if casting {
				return true
			}
		}
	}
	return false
}

// botParrying 机器人此刻举着架。
func (br *botBrain) botParrying() bool {
	br.bot.parryMu.Lock()
	defer br.bot.parryMu.Unlock()
	return br.bot.parrying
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

// brCastReady 出招闸：没在出招中、受控位移不在途、有冷却好、付得起消耗且够得着
// 目标的招。出招间隔不在这判——挂在树上的 Cool。
func brCastReady(br *botBrain) bool {
	if br.botCasting() || br.s.playerInFlight(br.bot) {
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

// brActGuard 架招：站定举架（m54 按下；已经架着不重发）。
func brActGuard(br *botBrain) behavior.Status {
	br.guarded = true
	botStand(br.b)
	if !br.botParrying() {
		br.s.dispatchCustom(br.bot, botParryMessage(true))
	}
	return behavior.Success
}

// brActSit 坐下调息：m240 打坐，每跳回上限的一成、十秒回满（sitcross.go）；已经在坐不重发。
func brActSit(br *botBrain) behavior.Status {
	br.sat = true
	botStand(br.b)
	if !br.bot.sitting() {
		br.s.dispatchCustom(br.bot, botSitMessage(1))
	}
	return behavior.Success
}

// botPostureSync 一拍收尾：举架 / 打坐是保持型姿态，由走到的那条分支每拍重新声明
// （guarded / sat）；这一拍没声明的收掉——还架着就松架、还坐着就起立，和真人客户端走路 /
// 出招前先收姿态一样（位移上报不退坐，不收就带着坐姿走）。出招受理本来就先松架
// （parry.go releaseParryOnCastLocked），这里兜其余分支。
func (br *botBrain) botPostureSync() {
	if !br.sat && br.bot.sitting() {
		br.s.dispatchCustom(br.bot, botSitMessage(0))
	}
	if !br.guarded && br.botParrying() {
		br.s.dispatchCustom(br.bot, botParryMessage(false))
	}
}

// botParryMessage m54 手动格挡：fork 二值方言（0＝按下、非 0＝松开，parry.go）。
func botParryMessage(pressed bool) entergen.CustomInbound {
	value := int32(1)
	if pressed {
		value = 0
	}
	return entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: clientCustomParryState}, {Type: 2, Int32: value},
	}}
}

// botSitMessage m240 原生打坐：[240, 1] 坐下 / [240, 0] 起立。
func botSitMessage(start int32) entergen.CustomInbound {
	return entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: clientCustomSitCross}, {Type: 2, Int32: start},
	}}
}

// brActAcquire 选怪：队长的当前目标（最近选靶 / 交手中的怪）优先，否则
// botSearchRadius 内最近的怪。最短 botAcquireStep 一次（挂在树上的 Every）。
//
// ① 队长的目标按键直接解析——findNPCSpawn 同时查摆放目录与运行时对象：GM
// 训练木桩是队长名下的动态对象，不在场景摆放里，扫目录扫不到它。不还手的也
// 接手（队长点名打木桩就是打木桩）；只要还在队长拴绳范围内就接，不管离机器人
// 多远。
// ② 自主选怪扫的是场景摆放（战斗体是懒建的——没人打过的怪不在战斗体表里）；
// 跳过不可攻击的、不还手的（木桩 / 功能 NPC——没点名不去惹）、离场的（死亡
// 窗口内的、未揭示的副本补位）。
func brActAcquire(br *botBrain) behavior.Status {
	bot := br.bot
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
// 同形）。先收步——出招期间锁位。运功不带目标：自身目标的招 m211 不带目标才落在自己
// 身上（selfland.go selfAimCast）。
func brActCast(br *botBrain) behavior.Status {
	skill, ok := botPickSkill(br, br.botTargetDist())
	if !ok {
		return behavior.Failure
	}
	pos := br.bot.roleState.Position
	botStand(br.b)
	f32 := func(v float64) entergen.CustomInboundValue {
		return entergen.CustomInboundValue{Type: 4, Float32: float32(v)}
	}
	values := []entergen.CustomInboundValue{
		{Type: 2, Int32: clientCustomUseSkill}, {Type: 6, Text: skill},
		f32(pos[0]), f32(pos[1]), f32(pos[2]), f32(pos[3]),
		{Type: 4}, {Type: 4}, {Type: 4}, {Type: 6}, // 地面点（范围点地技才带）＋占位
	}
	if br.b.yunGong[skill] == "" {
		f := br.botTargetFighter()
		if f == nil {
			return behavior.Failure
		}
		f.mu.Lock()
		tx, ty, tz := f.pos[0], f.pos[1], f.pos[2]
		f.mu.Unlock()
		var raw [8]byte
		binary.LittleEndian.PutUint32(raw[:], uint32(br.b.target))
		binary.LittleEndian.PutUint32(raw[4:], uint32(br.b.target>>32))
		values[5] = f32(math.Atan2(tx-pos[0], tz-pos[2]))
		values = append(values, entergen.CustomInboundValue{Type: 8, Raw: raw}, f32(tx), f32(ty), f32(tz))
	}
	br.s.dispatchCustom(br.bot, entergen.CustomInbound{Opcode: 0x0A, Values: values})
	br.b.seq++
	return behavior.Success
}

// ---- 招式集 ----

// botLearnSkills 懒建可用招式集：档内已学（skillDefinition 同一条判定的入口；配置了
// taolu= / skills= 的只看配置的那一份 skillSet）＋可出（botSkillUnusable：带伤害包，或
// 运功；锁定 / 冲锋不出——它们要 m220 / m212 申报，M1 不履约）。
//
// 运功只在与出招同套路时才出：换套路要等上一招的共享冷却（cooldownGate「换套路共享
// 冷却」，常见 7 秒），跨套路出一次运功、之后的出招就锁 7 秒。只有运功没有出招时照出。
func (br *botBrain) botLearnSkills() {
	if br.b.skills != nil {
		return
	}
	br.b.skills, br.b.reach, br.b.yunGong = []string{}, 0, map[string]string{}
	source := br.b.skillSet
	if source == nil {
		source = make([]string, 0, len(br.bot.roleState.Skills))
		for _, learned := range br.bot.roleState.Skills {
			source = append(source, learned.ConfigID)
		}
	}
	type move struct {
		def  skilldata.Definition
		buff string // 非空＝运功：落在自己身上挂的 buff
	}
	var moves []move
	for _, id := range source {
		def, ok := br.s.skillDefinition(br.bot, id)
		if !ok || br.s.botSkillUnusable(def) != "" {
			continue
		}
		m := move{def: def}
		if bd, ok := br.s.botYunGong(def); ok {
			m.buff = bd.ID
		}
		moves = append(moves, m)
	}
	taolu := map[string]bool{} // 出招所在的套路
	for _, m := range moves {
		if m.buff == "" {
			taolu[m.def.TaoLu] = true
		}
	}
	for _, m := range moves {
		switch {
		case m.buff != "":
			if len(taolu) > 0 && !taolu[m.def.TaoLu] {
				continue
			}
			br.b.yunGong[m.def.ID] = m.buff
		case m.def.TargetShape.Kind != 0 && (br.b.reach == 0 || m.def.CastRange < br.b.reach):
			br.b.reach = m.def.CastRange
		}
		br.b.skills = append(br.b.skills, m.def.ID)
	}
}

// botPickSkill 取下一招：先找可出的运功（buff 不在身；不看射程——它落在自己身上），没有
// 再按轮换序找第一个「这一拍发出去会被受理」的——与服务端受理闸门同口径（skill.go
// planSkillCast）：冷却就绪、付得起消耗（蓝 / 怒气 / 气血不足的招不选——选了也会被 707
// 拒掉）、目标在这一招的射程带内。dist＝离目标的平面距离。在树里就判掉，不靠被拒来试：
// 被拒的应答进了机器人出口就被丢掉，它自己不知道，白挥一招还占掉一个出招间隔。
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
	for pass := 0; pass < 2; pass++ {
		for i := 0; i < len(br.b.skills); i++ {
			id := br.b.skills[(br.b.seq+i)%len(br.b.skills)]
			def, ok := br.s.skillDefinition(br.bot, id)
			if !ok {
				continue
			}
			if buff, yunGong := br.b.yunGong[id]; yunGong {
				if pass == 1 || botBuffActive(&st.live, buff) {
					continue
				}
			} else if pass == 0 || !botSkillInRange(def, dist) {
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
	}
	return "", false
}

// botBuffActive 身上挂着这一项 buff。
func botBuffActive(live *playerLive, buff string) bool {
	for _, b := range live.buffs {
		if b.id == buff {
			return true
		}
	}
	return false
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
//	                [taolu=套路] [skills=招式…] [level=N] [neigong=内功] [nglevel=N]
//	                [hp=N] [dmg=N] [style=attack|defense]
//	gm bot <who> clear / list
//	gm bot <who> follow [<队长>] / assist [<队长>]   切模式；队长缺省＝<who>
//	gm bot <who> dismiss <名>
//
// 套路 / 招式 / 内功 / 血量 / 伤害六个选项的含义与解析见 botconfig.go（目录查询
// gm bot taolus 在 gmcmd.go 里分流，不带目标）。分类 style=（主进攻 attack＝格挡少 /
// 主防御 defense＝格挡多，也认中文）是会话态，只在这里设。对打（mode=foe）是 M2，未实现；
// tree=dump 也还没做——给了就报错，不静默忽略。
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
		// 名字里的空格（name= 的下划线转来的）在这一行上占好几个字段：接回去比。
		name := strings.Join(fields[3:], " ")
		for _, bot := range s.botOwned(owner) {
			if bot.Name == name {
				s.botRetire(bot)
				fmt.Fprintf(nc, ">gm bot %s: dismissed %s\r", who, bot.Name)
				return
			}
		}
		fmt.Fprintf(nc, ">gm bot %s: %q not found\r", who, name)
		return
	case "spawn":
	default:
		fmt.Fprintf(nc, ">usage: gm bot <who> [spawn|clear|list|follow|assist|dismiss] ...\r")
		return
	}
	// spawn 选项。
	cfg, count := botConfig{mode: botFollow}, 1
	number := func(value string, lo, hi int, what string) (int, bool) {
		n, err := strconv.Atoi(value)
		if err != nil || n < lo || n > hi {
			fmt.Fprintf(nc, ">gm bot %s: %s=%q 不在 %d..%d\r", who, what, value, lo, hi)
			return 0, false
		}
		return n, true
	}
	for _, field := range fields[3:] {
		key, value, _ := strings.Cut(field, "=")
		what := strings.ToLower(key)
		switch what {
		case "name":
			cfg.name = strings.ReplaceAll(value, "_", " ")
		case "mode":
			switch strings.ToLower(value) {
			case "assist":
				cfg.mode = botAssist
			case "follow", "":
				cfg.mode = botFollow
			case "foe":
				fmt.Fprintf(nc, ">gm bot %s: 对打（玩家打玩家）是 M2，未实现\r", who)
				return
			default:
				fmt.Fprintf(nc, ">gm bot %s: unknown mode %q\r", who, value)
				return
			}
		case "style":
			// 分类：主进攻（格挡少）/ 主防御（格挡多）；英文键与中文都认。
			switch strings.ToLower(value) {
			case "attack", "主进攻":
				cfg.style = botStyleAttack
			case "defense", "主防御":
				cfg.style = botStyleDefense
			default:
				fmt.Fprintf(nc, ">gm bot %s: unknown style %q（attack|defense）\r", who, value)
				return
			}
		case "n":
			if n, ok := number(value, 1, botPerPlayerMax, "n"); ok {
				count = n
			} else {
				return
			}
		case "sex":
			// 克隆人性别与生成者一致（2026-12-08 用户裁决）：性别不做设置项，给了就拒、零生成。
			fmt.Fprintf(nc, ">gm bot %s: 性别不改（克隆人性别与生成者一致）\r", who)
			return
		case "taolu":
			cfg.taolu = value
		case "skills":
			cfg.skills = append(cfg.skills, value) // 可分几个 skills= 给（清单长时）
		case "level", "nglevel":
			// max / 0 / 空＝满层（缺省）；否则正整数——超出该招 / 该书的满层夹到满层。
			n := 0
			if value != "" && value != "0" && !strings.EqualFold(value, "max") {
				var ok bool
				if n, ok = number(value, 1, 999, what); !ok {
					return
				}
			}
			if what == "level" {
				cfg.level = n
			} else {
				cfg.ngLevel = n
			}
		case "neigong":
			cfg.neigong = value
		case "hp":
			if n, ok := number(value, 1, botValueMax, "hp"); ok {
				cfg.hp = n
			} else {
				return
			}
		case "dmg":
			if n, ok := number(value, 0, botValueMax, "dmg"); ok {
				cfg.dmg = n
			} else {
				return
			}
		case "tree":
			fmt.Fprintf(nc, ">gm bot %s: 选项 tree= 未实现\r", who)
			return
		default:
			fmt.Fprintf(nc, ">gm bot %s: unknown option %q\r", who, field)
			return
		}
	}
	// 选项先解析成可落档的设置：套路 / 招式 / 内功任何一项不认得都在这里报出来，
	// 生成零只（不静默少学）。
	profile, err := s.botProfileOf(cfg)
	if err != nil {
		fmt.Fprintf(nc, ">gm bot %s: %v\r", who, err)
		return
	}
	spawned := 0
	var names []string
	var used []*botProfile // 实际生成的每只各用了哪一份设置（random 每只各摇后互不相同；回执按它打）
	for i := 0; i < count; i++ {
		// taolu=random：第二只起每只各摇一套（显式列出的招沿用首只解析好的）；摇不出新的
		// 就沿用上一只的。
		if i > 0 {
			rolled, err := s.botRerollTaolu(cfg, profile)
			if err != nil {
				fmt.Fprintf(nc, ">gm bot %s: %v\r", who, err)
				break
			}
			if rolled != nil {
				profile = rolled
			}
		}
		// 多只：环绕半径上按序散开角度。
		ahead, angle := botSpawnAhead, 0.0
		if i > 0 {
			ahead = botOrbit
			angle = float64(i) * (2 * math.Pi) / float64(max(count, 1))
		}
		bot, err := s.botSpawnConfigured(owner, cfg, profile, ahead, angle)
		if err != nil {
			fmt.Fprintf(nc, ">gm bot %s: %v\r", who, err)
			break
		}
		spawned++
		names = append(names, bot.Name)
		used = append(used, profile)
	}
	style := ""
	if cfg.style != botStyleNone {
		style = " style=" + cfg.style.String()
	}
	fmt.Fprintf(nc, ">gm bot %s: spawned %d bot(s) mode=%s%s\r", who, spawned, cfg.mode, style)
	for _, line := range s.botReceiptBatch(used, names) {
		fmt.Fprintf(nc, ">%s\r", line)
	}
	if len(names) > 0 {
		fmt.Fprintf(nc, ">%s\r", strings.Join(names, ", "))
	}
}

// botValueMax hp= / dmg= 的上限（血量 / 伤害都是 int32 面上的数，留足余量）。
const botValueMax = 1_000_000_000

// gmBotList 场上机器人清单：
//
//	>名|模式|状态|血/上限|目标|坐标|可出招数|套路|内功号|内功名|层/上限|分类
//
// 套路是配置的套路键（没配 -）；内功是运行内功的现值（没学 -）；分类是 style= 的值
// （没配 -）。面板「AI 玩家」子页的状态表按这 12 列解析（data.js parseBotList）。
func (s *Server) gmBotList(nc net.Conn, owner *Player) {
	bots := s.botOwned(owner)
	if len(bots) == 0 {
		fmt.Fprintf(nc, ">gm bot: no bots\r")
		return
	}
	neiGong := s.neiGongCatalogOf()
	for _, bot := range bots {
		b := bot.bot
		st := &bot.combat
		st.mu.Lock()
		hp, maxHP, casting, sitting := st.live.hp, st.live.maxHP, st.curSkill != "", st.live.logic == logicSitcross
		st.mu.Unlock()
		bot.parryMu.Lock()
		parrying := bot.parrying
		bot.parryMu.Unlock()
		state := "stand"
		if b.nav.hasDest {
			state = "walk"
		}
		if parrying {
			state = "guard"
		}
		if sitting {
			state = "sit"
		}
		if casting {
			state = "cast"
		}
		p := bot.roleState.Position
		(&botBrain{s: s, bot: bot, b: b}).botLearnSkills()
		taolu := "-"
		if b.taolu != nil {
			taolu = b.taolu.key
		}
		ngID, ngName, ngLevel := "-", "-", "-"
		if book := runningBookOf(&bot.roleState); book != nil {
			ngID, ngName = book.ConfigID, ""
			if neiGong != nil {
				if meta, ok := neiGong.BookMetaOf(book.ConfigID); ok && meta.Name != "" {
					ngName = meta.Name
				}
			}
			ngLevel = fmt.Sprintf("%d/%d", max(book.Level, 1), max(book.MaxLevel, 1))
		}
		fmt.Fprintf(nc, ">%s|%s|%s|%d/%d|%#x|(%d,%d)|%d|%s|%s|%s|%s|%s\r", botCleanField(bot.Name), b.mode, state, hp, maxHP,
			b.target, int(p[0]), int(p[2]), len(b.skills), taolu, ngID, ngName, ngLevel, b.style)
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

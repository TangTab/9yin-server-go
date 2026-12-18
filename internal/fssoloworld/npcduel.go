package fssoloworld

// npcduel.go NPC 对打：NPC 的对手可以是 NPC，也可以是玩家（模型与官服帧证据见
// docs/combat/NPC对打系统模型设计书.md）。逻辑都在这里，谁打谁 / 互打由脚本配
//（npcduellua.go：nx_npc_fight / nx_npc_fight_each）或由被打还手、模板 EnemyNpcRec
// 带出来。
//
// 目标编码：npcFighter.target 原本只放玩家连接键，现在也可以放「npcTargetNPC |
// 战斗体句柄」。现有「是不是在打玩家 X」的比较对 NPC 目标自然为假。
//
// 官服帧序（初始账号登陆-完整引导-女，打手 35000154 × 村民 35000163）：
//
//	结仇      [攻方 LogicState=1] → 目标 LogicState=1 → m24[攻方,37,"npc_foundplayer"]
//	追击      0x2D 攻方 LastObject=目标 → State="run" → 0x21 移动记录（npcpursuit.go）
//	起手      CurSkillID → CurSkillTarget → [上一次起手后移动过：0x1F → m337] →
//	          m20[攻方,动作,目标,0,0]
//	命中      [首击 0x2D 目标 AIEffect="" LastObject=攻方] → [抬架 目标 InParry=1] →
//	          m205[攻方,技能,目标] → 收招（CurSkillID="" → CurSkillTarget=0 → m189）→
//	          0x2D 目标 HPRatio [/ BufferInfo1] / HitHPRatio（列序同官服 #3565 / #3623）
//	          没有 m24 17（伤害数字帧只进玩家自己的战斗）
//	破架      目标架着时攻方换 default_break_parry_skill：目标 InParry=0 → m205 →
//	          收招 → 0x2D 目标 LastParryTime（int64）/ ParryRatio / HPRatio /
//	          BufferInfo2 / BufferInfo1="" → 技能包应战（CurSkillID → CurSkillTarget
//	          → m20 → m205 → State="" → CurSkillID="" → CurSkillTarget=0）
//
// 帧按「说的是谁」分两路：说攻方的发给看得见攻方的玩家，说受击方的发给看得见
// 受击方的玩家（不走 frameSink 的多主体广播——同时看得见两个主体的玩家会重发）。
//
// 锁序同战斗链：不持 NPC 锁再拿玩家 npcMu / combatState.mu（npcBroadcast、
// playerByKey 一律在锁外调）；两个 NPC 的锁不嵌套。

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
	"github.com/lizhanyin/9yin-server-go/internal/script"
)

// npcTargetNPC NPC 目标在 npcFighter.target 里的标志位（连接键的高位是 conn1，
// 到不了 2^31，两种编码不会撞）。
const npcTargetNPC = uint64(1) << 63

const (
	// npcTravelMaxCoord 脚本移动坐标的量级上限（场景坐标远到不了这个数）。
	npcTravelMaxCoord = 100000.0

	// npcDuelBuffInParry / npcDuelBuffCantParry 两个 buff 的静态号（share/skill/
	// buff_new.ini：BuffInParry=4558、buf_CantParry=4560）。
	npcDuelBuffInParry   = 0x11CE
	npcDuelBuffCantParry = 0x11D0
	// npcDuelBreakSkill 目标架着时攻方换的破架技（combatreact.go npcHitSpecs 同名）。
	npcDuelBreakSkill = "default_break_parry_skill"

	// npcEnemyRecEnv on＝模板 EnemyNpcRec 自动结仇（缺省关，设计书 §十 #1）。
	npcEnemyRecEnv = "NINEYIN_NPC_ENEMY_REC"
)

var (
	// npcDuelParryAfter 不还手的受击方连续挨满几击抬架（官服样本：第 1 击掉血、
	// 第 2 击抬架且仍掉血、第 3 击被架住）。
	npcDuelParryAfter = rule.Int("Npc", "ParryAfter", "Value", 2, "不还手的受击方连续挨满几击抬架（官服样本：第 1 击掉血、第 2 击抬架且仍掉血、第 3 击被架住）")
	// npcDuelParryCost 被破架时扣的架值（百分比；官服破架后 ParryRatio=80）。
	npcDuelParryCost = rule.Int("Npc", "ParryCost", "Value", 20, "被破架时扣的架值（百分比；官服破架后 ParryRatio=80）")
	// npcDuelCantParry 破架后不能再架的时长（buf_CantParry：官服约 3 秒后清槽串）。
	npcDuelCantParry = rule.Duration("Npc", "CantParry", "MS", 3*time.Second, "破架后不能再架的时长（buf_CantParry：官服约 3 秒后清槽串）")
	// npcDuelCowerLead 破架的生存值帧到技能包应战起手之间（官服 #3720 → #3726）。
	npcDuelCowerLead = rule.Duration("Npc", "CowerLead", "MS", 170*time.Millisecond, "破架的生存值帧到技能包应战起手之间（官服 #3720 → #3726）")
	// npcDuelCowerHit 技能包应战的 m205 离起手的间隔（官服 #3728 → #3750）。
	npcDuelCowerHit = rule.Duration("Npc", "CowerHit", "MS", 140*time.Millisecond, "技能包应战的 m205 离起手的间隔（官服 #3728 → #3750）")
	// npcDuelDefaultHit 招式表与流程包都没有命中时刻时的命中时刻。
	npcDuelDefaultHit = rule.Duration("Npc", "DefaultHit", "MS", 1000*time.Millisecond, "招式表与流程包都没有命中时刻时的命中时刻")
	// npcDuelReach 命中判定离目标的最大平面距离（超出＝目标已跑开，落空）。
	npcDuelReach = npcAttackRange * 2
	// npcDuelTravelArrive 脚本移动的到位半径（米）。
	npcDuelTravelArrive = rule.Float("Npc", "TravelArrive", "Value", 0.5, "脚本移动的到位半径（米）")
	// npcDuelReactDelay 对手是 NPC 时的反应延迟：官服 1341 那一场打手 196.265 秒被指去
	// 打村民（村民进战斗态、打手做发现特效），197.839 秒才转身去追。对玩家的反应仍是
	// npcReactDelay（combat.go）。
	npcDuelReactDelay = rule.Duration("Npc", "DuelReactDelay", "MS", 1570*time.Millisecond, "对手是 NPC 时的反应延迟：官服 1341 那一场打手 196.265 秒被指去打村民（村民进战斗态、打手做发现特效），197.839 秒才转身去追")
	// npcTravelStep 脚本移动的推进节拍（比追击的 npcChaseStep 密）：客户端按移动记录自己
	// 走，服务端每拍推进一步、落后最多一步的量。100 毫秒一步最多差 0.35 米（500 毫秒
	// 差 1.75 米）——应战时下的坐标锚才不飘，到位后的停步帧也跟得紧（官服村民 13.5
	// 米、3.5 米每秒，3.86 秒到村口大门）。
	npcTravelStep = rule.Duration("Npc", "TravelStep", "MS", 100*time.Millisecond, "脚本移动的推进节拍（比追击的 npcChaseStep 密）：客户端按移动记录自己走，服务端每拍推进一步、落后最多一步的量")
	// npcDuelDamagePercent NPC 打 NPC 每击掉受击方血量上限的百分之几。先固定，不走公式
	// （用户裁决 12-13：官服 1341 那一场村民三次掉血都是 8%，本服按公式每击约 42%；
	// 后续再看情况）。
	npcDuelDamagePercent = rule.Float("Npc", "DamagePercent", "Value", 8, "NPC 打 NPC 每击掉受击方血量上限的百分之几")
)

func npcTargetIsNPC(target uint64) bool { return target&npcTargetNPC != 0 }

func npcTargetKey(handle uint64) uint64 { return npcTargetNPC | handle }

// npcDuelDamage NPC 打 NPC 的一击伤害：受击方血量上限的 npcDuelDamagePercent%（四舍五入，
// 至少 1）。命中 / 闪避 / 被架住照旧判定，只是公式算出来的伤害不取。
func npcDuelDamage(maxHP int) int {
	return max(int(math.Round(float64(maxHP)*npcDuelDamagePercent/100)), 1)
}

// npcObjectKey NPC 在 fight_relation_rec 里的对手键。
func npcObjectKey(f *npcFighter) uint64 {
	return uint64(f.spawn.ObjectID) | uint64(f.spawn.OwnerID)<<32
}

// npcDuel 战斗体的对打状态（f.mu 护；懒建）。
type npcDuel struct {
	// scripted 对手来自脚本指令：不被玩家的攻击抢走、不按警戒范围脱战。
	scripted bool
	// blocked 上一击被对手架住：下一击换破架技（官服 S#3658–#3712：先被架一下才换）。
	blocked bool
	// pending 已排了一次决策（决策循环去重）。
	pending bool
	// synced 上一次起手之后没移动过（官服：站定后的起手不再发 0x1F＋m337）。
	synced bool
	// lastObject 已下发 LastObject 的对手句柄（0＝还没发）。
	lastObject uint64
	// attacker 正在打它的 NPC（被动态；0＝没有）。
	attacker uint64
	// struck 这一轮挨过打（首击的 AIEffect / LastObject 帧只发一次）。
	struck bool
	// taken 这一轮连续挨的命中数（抬架判定）。
	taken int
	// bruise 淤血线（血量单位；每击下移伤害的一半）。
	bruise float64
	// parry / parryWas 正架着、这一轮架过（脱身时只在架过时发清架帧）。
	parry    bool
	parryWas bool
	// parryValue 架值（百分比）。
	parryValue int
	// cantParryUntil 破架 debuff 到期。
	cantParryUntil time.Time
	// cowerAt 上一次技能包应战的时刻；cowerSeq 在途的收尾回调作废用。
	cowerAt  time.Time
	cowerSeq int
	// travel 脚本移动（nx_moveto）；travelState 这一程下发过的 State。
	travel      *npcTravel
	travelState string
	// travelSeq 脚本移动的序号：一拍一步的步进链认它——没走完又下新的移动时，旧链到
	// 点即散，不会两条链并排推同一个 NPC。
	travelSeq int
	// travelOwned 脚本移动接过手：归位链作废——在途与到点之后都不再自己走回出生点
	// （combatnpc.go npcReturn），直到下一次脱战重新起归位链（calmLocked）。
	travelOwned bool
	// hold 脚本的延时指令（nx_npc_fight 第三个参数）：到点才去打 hold 里的对手，
	// 期间不出手。
	hold *npcHold
}

// npcHold 脚本的延时指令：到点时刻与序号（序号作废在途的到点回调；指令本体在
// npcHoldOrder 的闭包里）。
type npcHold struct {
	until time.Time
	seq   int
}

// npcTravel 脚本移动：目的地、速度、走还是跑。
type npcTravel struct {
	dest  [4]float64
	speed float64
	walk  bool
}

// duelLocked 取（懒建）对打状态。调用方持 f.mu。
func (f *npcFighter) duelLocked() *npcDuel {
	if f.duel == nil {
		f.duel = &npcDuel{synced: true} // 没挪过窝：客户端知道它在哪
	}
	return f.duel
}

// calmLocked 脱战时清掉这一轮的对手侧状态（决策循环的 pending 留着）。调用方持 f.mu。
func (d *npcDuel) calmLocked() {
	d.scripted, d.lastObject, d.attacker, d.blocked = false, 0, 0, false
	d.struck, d.taken, d.bruise = false, 0, 0
	d.parry, d.parryWas, d.parryValue = false, false, 0
	d.cantParryUntil = time.Time{}
	d.hold, d.travelOwned = nil, false // 脱战后重新起归位链（npcCalm → npcReturn）
}

// ---- 帧 ----

type duelFrame struct {
	npc  *npcFighter
	data []byte
}

// duelOut 按发起顺序逐帧下发的帧汇：每帧按它的主体（说谁）发给看得见它的玩家。
type duelOut struct {
	s      *Server
	frames []duelFrame
}

func (o *duelOut) to(npc *npcFighter, frames ...[]byte) {
	for _, data := range frames {
		if data != nil {
			o.frames = append(o.frames, duelFrame{npc: npc, data: data})
		}
	}
}

func (o *duelOut) flush() {
	for _, item := range o.frames {
		o.s.npcBroadcast(item.npc, item.data)
	}
	o.frames = nil
}

// npcCustomFrame 该 NPC 为主体的自定义消息。
func npcCustomFrame(f *npcFighter, messageID int32, values ...entergen.CustomValue) []byte {
	head := []entergen.CustomValue{entergen.CustomObject(f.spawn.ObjectID, f.spawn.OwnerID)}
	frame, err := entergen.CustomMessageFrame(messageID, append(head, values...)...)
	if err != nil {
		return nil
	}
	return frame
}

// npcAllProps 该 NPC 的一帧 0x2D（公开生存值）。
func npcAllProps(f *npcFighter, props ...entergen.IndexedProperty) []byte {
	frame, err := entergen.ServerAllPropFrame([]entergen.AllPropEntry{{
		ObjectID: f.spawn.ObjectID, OwnerID: f.spawn.OwnerID, Props: props,
	}})
	if err != nil {
		return nil
	}
	return frame
}

// npcAnchorFrame m337 坐标锚 [npc, x, y, z, 朝向, 0]。调用方持 f.mu。
func npcAnchorFrame(f *npcFighter) []byte {
	frame, err := entergen.CustomMessageFrame(337, entergen.CustomObject(f.spawn.ObjectID, f.spawn.OwnerID),
		entergen.CustomFloat32(float32(f.pos[0])), entergen.CustomFloat32(float32(f.pos[1])),
		entergen.CustomFloat32(float32(f.pos[2])), entergen.CustomFloat32(float32(f.pos[3])), entergen.CustomInt(0))
	if err != nil {
		return nil
	}
	return frame
}

// npcBuffSlot 槽串 "静态号,施法者对象,own,等级,到期,层数"（各段大写十六进制；
// 到期＝1601 纪元毫秒，0＝持久）。caster 为 nil＝自己挂的持久 buff。
func npcBuffSlot(static uint32, self, caster *npcFighter, expireAt time.Time) string {
	who := self
	if caster != nil {
		who = caster
	}
	var expiry int64
	if !expireAt.IsZero() {
		expiry = filetimeMS(expireAt)
	}
	return fmt.Sprintf("%X,%X,%X,1,%X,0", static, who.spawn.ObjectID, who.spawn.OwnerID, expiry)
}

// ---- 结仇 / 停手 ----

// npcEngage 让 a 去打 t。mutual＝互打（t 也立刻去打 a）；scripted＝脚本指令。
// 不还手的 NPC 只能由脚本指派去打别人。
func (s *Server) npcEngage(a, t *npcFighter, mutual, scripted bool) bool {
	if !npcAIEnabled() {
		return false // 关停开关也管对打（NINEYIN_NPC_AI=off：NPC 不自主出手）
	}
	if a == nil || t == nil || a == t || a.scene != t.scene || a.isDead() || t.isDead() {
		return false
	}
	if !scripted && passive(a.spawn) {
		return false // 被打还手 / 自动结仇：不还手的不出手
	}
	now := combatNow()

	// 在途的起手作废（发收招帧）：余击落到新对手身上时，对玩家那条命中链直接返回、
	// 不清起手，决策就再也接不回来（npcduellua.go npcFightPlayer 还会被它误判成
	// 「目标没了」而脱战）。
	if mutual {
		s.npcDropCast(t)
	}
	s.npcDropCast(a)

	// 先定受击方：它进战斗态、记下打它的人（官服 #3352 村民 LogicState=1）。
	t.mu.Lock()
	if t.dead {
		t.mu.Unlock()
		return false
	}
	tFirst := t.logic != logicFighting
	t.logic = logicFighting
	td := t.duelLocked()
	td.attacker = a.handle
	var tFrames [][]byte
	if mutual {
		td.scripted, td.blocked = scripted, false
		t.target, t.fightAt, t.wakeDue = npcTargetKey(a.handle), now, false
		tFrames = npcCancelTravelLocked(t)
	}
	t.mu.Unlock()

	a.mu.Lock()
	if a.dead {
		a.mu.Unlock()
		s.npcDuelDetach(a, t)
		return false
	}
	aFirst := a.logic != logicFighting
	prev := a.target
	a.logic, a.target, a.fightAt, a.wakeDue = logicFighting, npcTargetKey(t.handle), now, false
	d := a.duelLocked()
	d.scripted, d.blocked = scripted, false // synced 不动：结仇本身不挪窝，起手不必先对位置
	if scripted {
		d.hold = nil // 不带延时的新指令覆盖在身的延时指令（到点回调见 hold 为空即散）
	}
	aFrames := npcCancelTravelLocked(a)
	a.mu.Unlock()
	if prevNPC := prev &^ npcTargetNPC; npcTargetIsNPC(prev) && prevNPC != t.handle {
		// 改指：原先打的那只（自己没对手的）当拍脱身，不等每秒一眼的核对。
		if old := s.fighterByHandle(prevNPC); old != nil {
			s.npcDuelRelease(old)
		}
	}

	out := &duelOut{s: s}
	out.to(a, aFrames...)
	if aFirst {
		out.to(a, npcProperty(a, "LogicState", entergen.ByteValue(logicFighting)))
	}
	out.to(t, tFrames...)
	if tFirst {
		out.to(t, npcProperty(t, "LogicState", entergen.ByteValue(logicFighting)))
	}
	out.to(a, npcFoundFrame(a))
	out.flush()
	s.trace("combat: npc %s 去打 %s（mutual=%t scripted=%t）", a.spawn.ConfigID, t.spawn.ConfigID, mutual, scripted)
	s.npcDuelSchedule(a, npcDuelReactDelay)
	if mutual {
		s.npcDuelSchedule(t, npcDuelReactDelay)
	}
	return true
}

// npcFoundFrame 发现目标特效 m24[npc,37,"npc_foundplayer"]。
func npcFoundFrame(f *npcFighter) []byte {
	return npcCustomFrame(f, 24, entergen.CustomInt(37), entergen.CustomString("npc_foundplayer"))
}

// npcEngageAfter 让 a 去打 t；delay > 0 时到点才结仇（nx_npc_fight 的延时参数，
// 机制见 npcHoldOrder）。
func (s *Server) npcEngageAfter(a, t *npcFighter, mutual, scripted bool, delay time.Duration) bool {
	if delay <= 0 {
		return s.npcEngage(a, t, mutual, scripted)
	}
	if a == nil || t == nil || a == t || a.scene != t.scene || t.isDead() {
		return false
	}
	handle, what := t.handle, t.spawn.ConfigID
	return s.npcHoldOrder(a, delay, "去打 "+what, func(s *Server) bool {
		t := s.fighterByHandle(handle)
		return t != nil && s.npcEngage(a, t, mutual, scripted)
	})
}

// npcDropCast 作废在途的起手：余击作废（序号加一）、起手占的辅助对象摘掉、发收招
// 三帧。改指对手、脚本停手时用—— npcCalm 只是把起手静默清掉，客户端会留着半截
// 招式（CurSkillID 不清）。调用方不持 a.mu。
func (s *Server) npcDropCast(a *npcFighter) {
	a.mu.Lock()
	if a.cast == nil {
		a.mu.Unlock()
		return
	}
	aux := a.cast.aux
	a.cast, a.castSeq = nil, a.castSeq+1
	a.mu.Unlock()
	if aux != 0 {
		s.combatMu.Lock()
		delete(s.aux, aux)
		s.combatMu.Unlock()
	}
	s.npcBroadcast(a, npcDuelCastEnd(a)...)
}

// npcForgetNPC a 改去打别人（玩家）：与当下的 NPC 对手解绑，挨打的那只当拍脱身（不等
// 每秒一眼的核对）。调用方不持 a.mu。
func (s *Server) npcForgetNPC(a *npcFighter) {
	a.mu.Lock()
	if !npcTargetIsNPC(a.target) {
		a.mu.Unlock()
		return
	}
	prev := a.target &^ npcTargetNPC
	a.target = 0
	a.mu.Unlock()
	if t := s.fighterByHandle(prev); t != nil {
		s.npcDuelRelease(t)
	}
}

// npcHoldOrder 脚本的延时指令：delay 之后执行 order（返回 false＝对手没了，脱战）。
// 等待期间 a 不出手：索敌发现玩家的演出照做（npcWake 见延时在身只进战斗态、不把玩家
// 当对手），但不追不打玩家、玩家的
// 攻击也抢不走它（npcThink 见 npcDuelHeld 直接返回）。官服 1341 那一场就是这样：
// 打手 195.25 s 发现玩家，196.27 s 才被指去打村民，中间没有对玩家出过手。
// 真在打别人的先停手；再次下令覆盖上一条。
func (s *Server) npcHoldOrder(a *npcFighter, delay time.Duration, what string, order func(*Server) bool) bool {
	if !npcAIEnabled() || a == nil || a.isDead() {
		return false
	}
	// 只有真在打别人的（有对手、或起手中）才先停手。延时在身、只是被索敌发现了玩家的
	// 也在战斗态，可它没有对手也没起手——不算在打；停了它会把发现演出撤掉，到点再重做
	// 一遍（LogicState 1 → 0 → 1）。
	a.mu.Lock()
	busy := !a.dead && (a.target != 0 || a.cast != nil)
	a.mu.Unlock()
	if busy {
		s.npcStopFight(a)
	}
	a.mu.Lock()
	if a.dead {
		a.mu.Unlock()
		return false
	}
	d := a.duelLocked()
	if d.hold == nil {
		d.hold = &npcHold{}
	}
	d.hold.until = combatNow().Add(delay)
	d.hold.seq++
	seq := d.hold.seq
	a.mu.Unlock()
	s.trace("combat: npc %s 将在 %s 后%s", a.spawn.ConfigID, delay, what)
	s.after(delay, func() { s.npcHoldEnd(a, seq, order) })
	return true
}

// heldLocked 脚本的延时指令在身。调用方持 f.mu。
func (f *npcFighter) heldLocked() bool {
	return f.duel != nil && f.duel.hold != nil
}

// npcDuelHeld 这个战斗体身上有没有没到点的延时指令。调用方不持 f.mu。
func (s *Server) npcDuelHeld(f *npcFighter) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.heldLocked()
}

// npcHoldClear 撤销在身的延时指令（不带延时的新指令覆盖旧的）。调用方不持 a.mu。
func (s *Server) npcHoldClear(a *npcFighter) {
	a.mu.Lock()
	if a.duel != nil {
		a.duel.hold = nil
	}
	a.mu.Unlock()
}

// npcHoldEnd 延时到点：执行指令；没成（对手没了）就脱战——发现过玩家的，关系行
// 同刻删。
func (s *Server) npcHoldEnd(a *npcFighter, seq int, order func(*Server) bool) {
	a.mu.Lock()
	d := a.duel
	if d == nil || d.hold == nil || d.hold.seq != seq {
		a.mu.Unlock()
		return // 已被停手 / 改指作废
	}
	d.hold = nil
	dead := a.dead
	a.mu.Unlock()
	if dead {
		return
	}
	if !order(s) {
		s.npcCalm(a, "duel target gone")
	}
}

// npcCancelTravelLocked 作废脚本移动：State 清回＋停步记录（只在走着的路上发）。
// 调用方持 f.mu。
func npcCancelTravelLocked(f *npcFighter) [][]byte {
	d := f.duel
	if d == nil || d.travel == nil {
		return nil
	}
	d.travel, d.travelState = nil, ""
	if !f.moving {
		return nil
	}
	f.moving, d.synced = false, true // 停步记录带着当前位置：客户端此后知道它在哪
	return [][]byte{npcProperty(f, "State", entergen.StringValue("")), npcStopFrame(f, f.pos)}
}

// npcDuelSchedule 排下一次决策（在途的没跑之前不重复排）。
func (s *Server) npcDuelSchedule(f *npcFighter, delay time.Duration) {
	f.mu.Lock()
	d := f.duelLocked()
	if d.pending {
		f.mu.Unlock()
		return
	}
	d.pending = true
	f.mu.Unlock()
	s.after(delay, func() {
		f.mu.Lock()
		if d := f.duel; d != nil {
			d.pending = false
		}
		f.mu.Unlock()
		s.npcThink(f)
	})
}

// npcDuelTarget 攻方当下的 NPC 对手（已死 / 已注销＝没有）。
func (s *Server) npcDuelTarget(f *npcFighter) *npcFighter {
	f.mu.Lock()
	target := f.target
	f.mu.Unlock()
	if !npcTargetIsNPC(target) {
		return nil
	}
	t := s.fighterByHandle(target &^ npcTargetNPC)
	if t == nil || t.isDead() {
		return nil
	}
	return t
}

// npcStopFight 停手脱战（对手是 NPC 的由 npcCalm 顺手放它脱身）；身上的延时指令
// 一并撤销。
func (s *Server) npcStopFight(f *npcFighter) {
	f.mu.Lock()
	if f.duel != nil {
		f.duel.hold = nil
	}
	f.mu.Unlock()
	s.npcDropCast(f) // 在途的起手作废：收招帧排在脱战帧之前
	s.npcCalm(f, "stop fight")
}

// fightsNPC 仍在战斗态、打的就是这个战斗体。
func (f *npcFighter) fightsNPC(handle uint64) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return !f.dead && f.logic == logicFighting && f.target == npcTargetKey(handle)
}

// npcDuelReleaseVictimsSoon f 死了：正被它打着的不还手的 / 自己没对手的，下一拍脱身
// （排在击杀簇之后下发；每秒的 npcDuelSweep 兜底）。死亡簇的各条路都过
// afterNpcDeath，挂在那里。
func (s *Server) npcDuelReleaseVictimsSoon(f *npcFighter) {
	s.after(0, func() { s.npcDuelReleaseVictimsOf(f) })
}

// npcDuelReleaseVictimsOf 正被 f 打着的，当拍脱身。
func (s *Server) npcDuelReleaseVictimsOf(f *npcFighter) {
	for _, t := range s.sceneFighters(f.scene) {
		t.mu.Lock()
		mine := t.duel != nil && t.duel.attacker == f.handle
		t.mu.Unlock()
		if mine {
			s.npcDuelRelease(t)
		}
	}
}

// npcDuelSweep 每秒核对「被谁打着」的标记：打它的人已经没了 / 死了 / 不再打它，
// 就让它脱身。打人的一方死了没有别的路径通知不还手的受击方（它没有决策循环），
// 撤掉、注销同理。
func (s *Server) npcDuelSweep(scene string) {
	for _, t := range s.sceneFighters(scene) {
		t.mu.Lock()
		attacker := uint64(0)
		if t.duel != nil && !t.dead {
			attacker = t.duel.attacker
		}
		t.mu.Unlock()
		if attacker == 0 {
			continue
		}
		if a := s.fighterByHandle(attacker); a != nil && a.fightsNPC(t.handle) {
			continue
		}
		s.npcDuelRelease(t)
	}
}

// npcDuelDetach 解除 a 对 t 的敌对：a 的对手清掉，t 没有别的对手就退出战斗态。
func (s *Server) npcDuelDetach(a, t *npcFighter) {
	a.mu.Lock()
	if npcTargetIsNPC(a.target) && (a.target&^npcTargetNPC) == t.handle {
		a.target = 0
	}
	a.mu.Unlock()
	s.npcDuelRelease(t)
}

// npcDuelRelease 受击方脱身：打它的人不在了——退出战斗态、清架、清这一轮的挨打
// 计数。还在打别的对手（玩家或 NPC）的不动。
func (s *Server) npcDuelRelease(t *npcFighter) {
	t.mu.Lock()
	if t.dead || t.duel == nil {
		t.mu.Unlock()
		return
	}
	d := t.duel
	d.attacker, d.struck, d.taken, d.bruise = 0, false, 0, 0
	d.parry, d.parryValue, d.cantParryUntil = false, 0, time.Time{}
	var frames [][]byte
	if d.parryWas {
		frames = append(frames, npcProperty(t, "InParry", entergen.Int32Value(0)))
		d.parryWas = false
	}
	// 脚本移动着的（逃走途中被盯上又脱身）照走，不动它的 State。
	if d.travel == nil && t.logic == logicFighting && t.target == 0 {
		t.logic = logicNormal
		frames = append(frames, npcProperty(t, "LogicState", entergen.ByteValue(logicNormal)))
		if t.moving {
			t.moving = false
			frames = append(frames, npcProperty(t, "State", entergen.StringValue("")), npcStopFrame(t, t.pos))
		}
	}
	t.mu.Unlock()
	s.npcBroadcast(t, frames...)
}

// ---- 决策 ----

// npcDuelThink 对手是 NPC 的决策：对手没了 → 脱战；超距 → 追击；贴身 → 起手。
func (s *Server) npcDuelThink(f *npcFighter) {
	t := s.npcDuelTarget(f)
	if t == nil {
		s.npcDuelGone(f)
		return
	}
	now := combatNow()
	t.mu.Lock()
	tpos := t.pos
	parrying := t.duel != nil && t.duel.parry
	t.mu.Unlock()

	f.mu.Lock()
	if f.dead || f.logic != logicFighting || !npcTargetIsNPC(f.target) || f.cast != nil || npcControlledLocked(f) ||
		f.knockPending {
		// 受控在身（击晕 / 定身 / 击退在途……，control.go）或受控位移在途：不动手，最后一个受控
		// 载体被摘时 controlEnded → npcReact → npcThink、位移落定时 npcReact 把这条决策接回来。
		f.mu.Unlock()
		return
	}
	dx, dz := tpos[0]-f.pos[0], tpos[2]-f.pos[2]
	distance := math.Hypot(dx, dz)
	d := f.duelLocked()
	// 自动结的仇：对手跑出警戒范围且久未交手 → 脱战（脚本指的不脱战，停手靠脚本）。
	if !d.scripted && now.Sub(f.fightAt) >= npcCalmDelay && !s.npcHoldsTarget(f, tpos) {
		f.mu.Unlock()
		s.npcCalm(f, "duel target escaped")
		return
	}
	out := &duelOut{s: s}
	if d.lastObject != t.handle {
		d.lastObject = t.handle
		out.to(f, npcAllProps(f, entergen.NamedProperty("LastObject",
			entergen.ObjectValue(t.spawn.ObjectID, t.spawn.OwnerID))))
	}
	if distance > npcAttackRange {
		if npcFixed(f) {
			// 固定不动的：不挪窝，原地转身盯着（npcpursuit.go）。
			out.to(f, npcFaceFrame(f, tpos))
			f.mu.Unlock()
			out.flush()
			s.npcDuelSchedule(f, npcChaseStep)
			return
		}
		speed := npcRunSpeed(f)
		step := min(distance-2.0, speed*npcChaseStep.Seconds())
		if norm := math.Hypot(dx, dz); norm > 1e-6 {
			f.pos[0] += dx / norm * step
			f.pos[2] += dz / norm * step
		}
		if !f.moving {
			f.moving = true
			out.to(f, npcProperty(f, "State", entergen.StringValue(enterRUN)))
		}
		at := f.pos
		at[3] = npcHeading(f.pos, tpos)
		out.to(f, npcMoveFrame(f, at, speed))
		d.synced = false
		f.mu.Unlock()
		out.flush()
		s.npcDuelSchedule(f, npcChaseStep)
		return
	}
	// 贴身：转向 → 停步 → 过了起手间隔才起手。
	f.pos[3] = npcHeading(f.pos, tpos)
	if npcFixed(f) {
		out.to(f, npcFaceFrame(f, tpos))
	}
	if f.moving {
		f.moving = false
		out.to(f, npcProperty(f, "State", entergen.StringValue("")))
	}
	if now.Before(f.nextCast) {
		f.mu.Unlock()
		out.flush()
		s.npcDuelSchedule(f, npcChaseStep)
		return
	}
	ref := s.npcDuelSkill(f, parrying)
	if ref.def.ID == "" {
		f.mu.Unlock()
		out.flush()
		return
	}
	f.step++
	f.castSeq++
	f.cast = &npcCast{skill: ref.def, action: ref.action, seq: f.castSeq}
	f.cast.aux = s.registerAux(&auxObject{kind: script.HelperSkill, config: ref.def.ID, script: ref.def.LuaScript,
		def: ref.def, props: map[string]script.Value{}, records: map[string][][]script.Value{}}).ID
	f.nextCast = now.Add(npcAttackPeriod)
	f.fightAt = now
	out.to(f,
		npcProperty(f, "CurSkillID", entergen.StringValue(ref.def.ID)),
		npcProperty(f, "CurSkillTarget", entergen.ObjectValue(t.spawn.ObjectID, t.spawn.OwnerID)),
	)
	if !d.synced {
		// 上一次起手之后移动过：先对位置（0x1F）与坐标锚（m337），官服 #3481 / #3482。
		d.synced = true
		out.to(f, entergen.LocationFrame(f.spawn.ObjectID, f.spawn.OwnerID,
			float32(f.pos[0]), float32(f.pos[1]), float32(f.pos[2]), float32(f.pos[3])), npcAnchorFrame(f))
	}
	out.to(f, npcActionFrame(f, ref.action, t))
	seq := f.castSeq
	f.mu.Unlock()
	out.flush()
	plan := s.skillHitPlan(ref.action, ref.def)
	if !plan.valid() {
		plan = hitPlan{times: []time.Duration{npcDuelDefaultHit}, stagger: []bool{false}, action: ref.action, hurt: 1}
	}
	for i := range plan.times {
		index := i + 1
		s.after(plan.times[i], func() { s.npcDuelHit(f, seq, ref, plan, index) })
	}
}

// npcDuelSkill 这一击用什么：上一击被对手架住了就换破架技（官服打手：普通一击被
// 架住之后才换，S#3658 → #3707），否则按技能表轮转。调用方持 f.mu。
func (s *Server) npcDuelSkill(f *npcFighter, parrying bool) npcSkillRef {
	d := f.duelLocked()
	if !parrying {
		d.blocked = false
	} else if d.blocked {
		if ref, ok := s.npcBreakParrySkill(); ok {
			return ref
		}
	}
	refs := s.npcSkills(f)
	if len(refs) == 0 {
		return npcSkillRef{}
	}
	ref := refs[f.step%len(refs)]
	if hits := ref.def.Flow.HitActions; len(hits) > 0 {
		ref.action = hits[f.step%len(hits)]
	}
	return ref
}

// npcBreakParrySkill 破架技的定义与起手动作（b_atk2_2 一类）。
func (s *Server) npcBreakParrySkill() (npcSkillRef, bool) {
	lua := s.combatLua()
	if lua.skills == nil {
		return npcSkillRef{}, false
	}
	return npcSkillOf(lua, npcDuelBreakSkill, 1)
}

// npcPackSkill 模板技能包（SkillPackID＝"技能,等级,模式"）的首个技能与动作：不还手
// 的 NPC 用它应战（村民的 clone003_cunminpaolu / ty_quail）。
func (s *Server) npcPackSkill(f *npcFighter) (npcSkillRef, bool) {
	pack := strings.TrimSpace(f.spawn.Template["SkillPackID"])
	lua := s.combatLua()
	if pack == "" || lua.skills == nil {
		return npcSkillRef{}, false
	}
	fields := strings.Split(strings.Split(pack, ";")[0], ",")
	level := 1
	if len(fields) > 1 {
		if n, err := strconv.Atoi(strings.TrimSpace(fields[1])); err == nil && n > 0 {
			level = n
		}
	}
	return npcSkillOf(lua, strings.TrimSpace(fields[0]), level)
}

// npcSkillOf 技能定义与首个命中动作（没有命中动作用技能名）。
func npcSkillOf(lua *combatLua, configID string, level int) (npcSkillRef, bool) {
	def, err := lua.skills.Definition(configID, level)
	if err != nil {
		return npcSkillRef{}, false
	}
	action := def.ID
	if len(def.Flow.HitActions) > 0 {
		action = def.Flow.HitActions[0]
	}
	return npcSkillRef{def: def, action: action}, true
}

// npcActionFrame m20[npc, 动作, 目标, 0, 0]。
func npcActionFrame(f *npcFighter, action string, target *npcFighter) []byte {
	return npcCustomFrame(f, 20, entergen.CustomString(action),
		entergen.CustomObject(target.spawn.ObjectID, target.spawn.OwnerID),
		entergen.CustomInt(0), entergen.CustomFloat32(0))
}

// npcSkillHitFrame m205[npc, 技能, 目标]。
func npcSkillHitFrame(f *npcFighter, skill string, target *npcFighter) []byte {
	return npcCustomFrame(f, 205, entergen.CustomString(skill),
		entergen.CustomObject(target.spawn.ObjectID, target.spawn.OwnerID))
}

// npcDuelCastEnd 收招：CurSkillID="" → CurSkillTarget=None → m189[npc]。
func npcDuelCastEnd(f *npcFighter) [][]byte {
	return [][]byte{
		npcProperty(f, "CurSkillID", entergen.StringValue("")),
		npcProperty(f, "CurSkillTarget", entergen.ObjectValue(0, 0)),
		npcCustomFrame(f, 189),
	}
}

// ---- 命中 ----

// npcDuelHit 对 NPC 目标的一次起手的第 index 击（1 基）。
func (s *Server) npcDuelHit(f *npcFighter, seq int, ref npcSkillRef, plan hitPlan, index int) {
	f.mu.Lock()
	active := !f.dead && f.cast != nil && f.castSeq == seq
	apos := f.pos
	f.mu.Unlock()
	if !active {
		return
	}
	t := s.npcDuelTarget(f)
	if t == nil {
		s.npcDuelCastDone(f, seq, index == len(plan.times), plan)
		return
	}
	last := index == len(plan.times)
	now := combatNow()
	t.mu.Lock()
	tpos := t.pos
	parrying := t.duel != nil && t.duel.parry
	t.mu.Unlock()
	distance := math.Hypot(tpos[0]-apos[0], tpos[2]-apos[2])
	breaking := ref.def.ID == npcDuelBreakSkill
	blocked := parrying && !breaking
	if !blocked && distance > npcDuelReach {
		blocked = true // 目标已跑开：这一击落空
	}
	var result script.HitResult
	if !blocked {
		// 命中 / 闪避的判定同 NPC 打玩家（公式引擎；调脚本，不持锁）。伤害不取它的：
		// NPC 打 NPC 先固定（npcDuelDamage）。
		ctx := s.hitContext(f.combatProps(), t.combatProps(), plan.hurt, 1, distance, false)
		result = s.npcRoll(ref.def, ctx)
		blocked = result.Miss
	}
	// 被架住记在攻方身上：下一击换破架技（npcDuelSkill）。
	f.mu.Lock()
	f.duelLocked().blocked = blocked && parrying && !breaking
	f.mu.Unlock()

	// 结算受击方：锁里定状态，帧在锁外发。
	var hpProps, deathProps []entergen.IndexedProperty
	// m24 29 的第 4 参是击杀者的名字（官服 #3904：攻击者名）；NPC 没配名字给配置号。
	killerName := strings.TrimSpace(f.spawn.Template["Name"])
	if killerName == "" {
		killerName = f.spawn.ConfigID
	}
	var pre [][]byte
	var clearState, wasCasting bool
	var cantUntil time.Time
	parryValue, cower := 0, false
	var hurt []uint64
	killed, raise, broke := false, false, false
	if !blocked {
		t.mu.Lock()
		if t.dead {
			t.mu.Unlock()
			s.npcDuelCastDone(f, seq, last, plan)
			return
		}
		maxHP := t.maxHPLocked()
		d := t.duelLocked()
		if d.bruise <= 0 {
			d.bruise = float64(t.hp)
		}
		dealt := min(npcDuelDamage(maxHP), t.hp)
		t.hp -= dealt
		killed = t.hp <= 0
		if t.logic == logicFighting && !killed {
			t.fightAt = now // 挨着打＝还在交手：还手的一方不按「2 秒没交手」脱战（npcDuelThink）
		}
		if killed {
			clearState, wasCasting = killNpcLocked(t, now)
			for key := range t.hurtBy {
				hurt = append(hurt, key)
			}
		}
		if !d.struck {
			// 首击：停掉它自己的动作、看向攻击者；脚本移动到此为止。
			d.struck = true
			pre = npcCancelTravelLocked(t)
			pre = append(pre, npcAllProps(t,
				entergen.NamedProperty("AIEffect", entergen.StringValue("")),
				entergen.NamedProperty("LastObject", entergen.ObjectValue(f.spawn.ObjectID, f.spawn.OwnerID))))
		}
		d.taken++
		d.bruise = max(d.bruise-float64(dealt)/2, float64(t.hp))
		if !killed {
			hpProps = []entergen.IndexedProperty{
				entergen.NamedProperty("HPRatio", entergen.Int32Value(hpRatio(t.hp, maxHP))),
				entergen.NamedProperty("HitHPRatio", entergen.Int32Value(hpRatio(int(d.bruise), maxHP))),
			}
		}
		if passive(t.spawn) && !killed && !d.parry && now.After(d.cantParryUntil) && d.taken >= npcDuelParryAfter {
			// 抬架：这一击照常掉血，随后架住（官服 #3616 / #3623）。
			raise = true
			d.parry, d.parryWas, d.parryValue = true, true, 100
			// 列序同官服 #3623：HPRatio → BufferInfo1 → HitHPRatio。
			hpProps = []entergen.IndexedProperty{hpProps[0], entergen.NamedProperty("BufferInfo1",
				entergen.StringValue(npcBuffSlot(npcDuelBuffInParry, t, nil, time.Time{}))), hpProps[1]}
		}
		if breaking && d.parry {
			broke = true
			d.parry, d.parryWas = false, false
			d.parryValue = max(d.parryValue-npcDuelParryCost, 0)
			d.cantParryUntil = now.Add(npcDuelCantParry)
			d.taken = 0
			parryValue, cantUntil = d.parryValue, d.cantParryUntil
			cower = now.Sub(d.cowerAt) >= npcDuelCantParry
			hpProps = []entergen.IndexedProperty{
				// LastParryTime 线型 int64（属性表型 4；官服 #3720：d4 00 后 8 字节，
				// 高 4 字节为零——按 int32 编会让客户端把后面的列读串位）。
				entergen.NamedProperty("LastParryTime", entergen.Int64Value(now.Unix())),
				entergen.NamedProperty("ParryRatio", entergen.Int32Value(int32(parryValue))),
				entergen.NamedProperty("HPRatio", entergen.Int32Value(hpRatio(t.hp, maxHP))),
				entergen.NamedProperty("BufferInfo2", entergen.StringValue(npcBuffSlot(npcDuelBuffCantParry, t, f, cantUntil))),
				entergen.NamedProperty("BufferInfo1", entergen.StringValue("")),
			}
		}
		if killed {
			deathProps = []entergen.IndexedProperty{ // 同 npcDeathAllProps
				entergen.NamedProperty("HPRatio", entergen.Int32Value(0)),
				entergen.NamedProperty("HitHPRatio", entergen.Int32Value(0)),
				entergen.NamedProperty("Dead", entergen.ByteValue(1)),
				entergen.NamedProperty("LastObject", entergen.ObjectValue(0, 0)),
			}
		}
		t.mu.Unlock()
	}
	if raise {
		pre = append(pre, npcProperty(t, "InParry", entergen.Int32Value(1)))
	}
	if broke {
		pre = append(pre, npcProperty(t, "InParry", entergen.Int32Value(0)))
	}

	out := &duelOut{s: s}
	out.to(t, pre...)
	out.to(f, npcSkillHitFrame(f, ref.def.ID, t))
	if last {
		out.to(f, npcDuelCastEnd(f)...)
	}
	if killed {
		out.to(t, s.stripNpcBuffs(t)...)
		out.to(t, s.npcDuelDeathClear(t, clearState, wasCasting)...)
		out.to(t, npcCustomFrame(t, 24, entergen.CustomInt(29),
			entergen.CustomObject(f.spawn.ObjectID, f.spawn.OwnerID),
			entergen.CustomString(t.spawn.ConfigID), entergen.CustomString(killerName)))
		out.to(t, npcCustomFrame(t, 18, entergen.CustomString("hurt_half"),
			entergen.CustomInt(0), entergen.CustomObject(f.spawn.ObjectID, f.spawn.OwnerID)))
		// 被架住：不掉血、没有任何帧（官服第 3 次起手 S#3658–#3687）。
	} else if len(hpProps) > 0 {
		out.to(t, npcAllProps(t, hpProps...))
	}
	out.flush()
	s.npcDuelCastDone(f, seq, last, plan)
	if killed {
		credit := s.npcRecentAttacker(t, hurt)
		s.afterNpcDeath(t, credit)
		s.npcBroadcast(t, npcAllProps(t, deathProps...))
		if credit != nil {
			sink := s.sinkFor(credit)
			s.taskKillProgress(credit, t, sink) // 任务杀怪步记进度（死亡帧之后）
			sink.flush()
		}
		return
	}
	if broke {
		s.after(npcDuelCantParry, func() { s.npcCantParryEnd(t, cantUntil) })
		if cower {
			s.after(npcDuelCowerLead, func() { s.npcCower(t, f) })
		}
	}
	// 挨了打就还手：自己没对手的、能打的就去打攻击者（已有对手的不换；不还手的、
	// 关停开关由 npcEngage 挡下）。看的是「有没有对手」而不是「在不在战斗态」——结仇
	// 那一刻受击方就已经进了战斗态，按后者判它只会站着挨打。延时指令在身的到点按
	// 指令出手。
	t.mu.Lock()
	free := !t.dead && t.target == 0
	t.mu.Unlock()
	if free && !s.npcDuelHeld(t) {
		s.npcEngage(t, f, false, false)
	}
}

// npcDuelCastDone 一击结算完：末击清起手、隔一个起手周期再决策。
func (s *Server) npcDuelCastDone(f *npcFighter, seq int, last bool, plan hitPlan) {
	if !last {
		return
	}
	f.mu.Lock()
	if f.castSeq == seq {
		f.cast = nil
	}
	f.mu.Unlock()
	s.npcDuelSchedule(f, npcAttackPeriod-plan.last())
}

// npcDuelDeathClear 死亡前清理在途状态 / 施法属性（同 npcDeathClearFrames）。
func (s *Server) npcDuelDeathClear(t *npcFighter, clearState, wasCasting bool) [][]byte {
	var frames [][]byte
	if clearState {
		frames = append(frames, npcProperty(t, "State", entergen.StringValue("")))
	}
	if wasCasting {
		frames = append(frames,
			npcProperty(t, "CurSkillID", entergen.StringValue("")),
			npcProperty(t, "CurSkillTarget", entergen.ObjectValue(0, 0)))
	}
	return frames
}

// npcCantParryEnd 破架 debuff 到期：清 BufferInfo2 槽串（官服 #3858）。期间又被
// 破过架的由后一次收尾。
func (s *Server) npcCantParryEnd(t *npcFighter, until time.Time) {
	t.mu.Lock()
	skip := t.dead || t.duel == nil || !t.duel.cantParryUntil.Equal(until) || t.duel.parry
	t.mu.Unlock()
	if skip {
		return
	}
	s.npcBroadcast(t, npcAllProps(t, entergen.NamedProperty("BufferInfo2", entergen.StringValue(""))))
}

// npcCower 不还手的受击方用自己的技能包对攻击者放一次（官服 #3726–#3753）。
func (s *Server) npcCower(t, attacker *npcFighter) {
	a := s.fighterByHandle(attacker.handle)
	ref, ok := s.npcPackSkill(t)
	if a == nil || !ok || a.isDead() || t.isDead() {
		return
	}
	apos := a.positionOf()
	t.mu.Lock()
	if t.dead {
		t.mu.Unlock()
		return
	}
	d := t.duelLocked()
	d.cowerAt = combatNow()
	d.cowerSeq++
	seq := d.cowerSeq
	moved := !d.synced
	d.synced = true
	t.pos[3] = npcHeading(t.pos, apos)
	var frames [][]byte
	if moved {
		// 上一次起手之后挪过位置：先对位置与坐标锚（官服 #3851 / #3852）。
		frames = append(frames, entergen.LocationFrame(t.spawn.ObjectID, t.spawn.OwnerID,
			float32(t.pos[0]), float32(t.pos[1]), float32(t.pos[2]), float32(t.pos[3])), npcAnchorFrame(t))
	}
	t.mu.Unlock()
	head := [][]byte{
		npcProperty(t, "CurSkillID", entergen.StringValue(ref.def.ID)),
		npcProperty(t, "CurSkillTarget", entergen.ObjectValue(a.spawn.ObjectID, a.spawn.OwnerID)),
	}
	tail := append([][]byte{}, frames...)
	s.npcBroadcast(t, append(append(head, tail...), npcActionFrame(t, ref.action, a))...)
	s.after(npcDuelCowerHit, func() {
		t.mu.Lock()
		if t.dead || t.duel == nil || t.duel.cowerSeq != seq {
			t.mu.Unlock()
			return
		}
		// 收尾四帧（官服 #3750–#3753）：m205 → State="" → CurSkillID="" →
		// CurSkillTarget=0（没有 m189）。State 无条件清；还在脚本移动的连停步
		// 记录一起（npcCancelTravelLocked 已带 State=""）。
		end := npcCancelTravelLocked(t)
		if len(end) == 0 {
			end = append(end, npcProperty(t, "State", entergen.StringValue("")))
		}
		end = append(end,
			npcProperty(t, "CurSkillID", entergen.StringValue("")),
			npcProperty(t, "CurSkillTarget", entergen.ObjectValue(0, 0)))
		t.mu.Unlock()
		s.npcBroadcast(t, npcSkillHitFrame(t, ref.def.ID, a))
		s.npcBroadcast(t, end...)
	})
}

// npcRecentAttacker 最近打过它、还在场的玩家（击杀归属：NPC 补刀时掉落与任务进度
// 归他；没有＝没有）。keys 是死亡那一刻抄出来的攻击者键。
func (s *Server) npcRecentAttacker(t *npcFighter, keys []uint64) *Player {
	for _, key := range keys {
		if pl := s.playerByKey(key); pl != nil && pl.State == PlOnline && playerScene(pl) == t.scene {
			return pl
		}
	}
	return nil
}

// npcDuelGone 对手没了：最近打过它的玩家还在，就去打他；否则脱战。
func (s *Server) npcDuelGone(f *npcFighter) {
	if s.npcDuelTarget(f) != nil {
		return // 还在：照常打
	}
	f.mu.Lock()
	if f.dead || f.logic != logicFighting || !npcTargetIsNPC(f.target) {
		f.mu.Unlock()
		return
	}
	prev := f.target &^ npcTargetNPC
	hurt := make([]uint64, 0, len(f.hurtBy))
	for key := range f.hurtBy {
		hurt = append(hurt, key)
	}
	f.target = 0
	f.mu.Unlock()
	if t := s.fighterByHandle(prev); t != nil {
		s.npcDuelRelease(t)
	}
	for _, key := range hurt {
		if pl := s.playerByKey(key); pl != nil && pl.State == PlOnline && playerScene(pl) == f.scene {
			f.mu.Lock()
			f.target = key
			f.fightAt = combatNow()
			f.mu.Unlock()
			s.npcReact(f)
			return
		}
	}
	s.npcCalm(f, "duel target gone")
}

// positionOf 当前位。调用方不持 f.mu。
func (f *npcFighter) positionOf() [4]float64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.pos
}

// ---- 脚本移动 ----

// npcTravelTo 让 NPC 跑（walk＝走）到本场景的某点：服务端每拍推进一步位置，位移
// 经 0x21 移动记录下发（客户端自己走）。Fixed>0 的也照走（脚本指令）。有对手或
// 正在起手的不走——例外是不还手的身上挂着玩家对手（被玩家打过）：它本来就不拿这个
// 对手做任何事，不该挡住脚本移动（逃走的村民被玩家碰一下就站住不走）。被别人盯着
// 但自己没对手的（逃走的村民）照走。坐标不是有限数的拒绝（写进位置就再也纠正不
// 回来）。
func (s *Server) npcTravelTo(f *npcFighter, dest [4]float64, walk bool) bool {
	for _, v := range dest {
		if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > npcTravelMaxCoord {
			return false
		}
	}
	speed := npcWalkSpeed(f)
	state := "walk"
	if !walk {
		speed, state = npcTravelRunSpeed(f), enterRUN
	}
	f.mu.Lock()
	if f.dead || f.cast != nil || npcTravelBlocked(f) {
		f.mu.Unlock()
		return false
	}
	d := f.duelLocked()
	d.travelOwned = true // 脚本移动接管：在途的归位链作废（combatnpc.go npcReturn）
	var frames [][]byte
	if math.Hypot(dest[0]-f.pos[0], dest[2]-f.pos[2]) <= npcDuelTravelArrive {
		// 就在脚下：只对齐位置与朝向（停步记录），不起步。
		frames = npcCancelTravelLocked(f)
		f.pos = dest
		if f.moving {
			// 归位途中被叫到脚下（归位链随 travelOwned 作废）：跑姿收掉、停步记录跟在
			// 后面——不然它站着却一直算「移动中」，之后再走也不发 State=run。
			frames = append(frames, npcProperty(f, "State", entergen.StringValue("")))
			f.moving, d.synced = false, true
		}
		frames = append(frames, npcStopFrame(f, f.pos))
		f.mu.Unlock()
		s.npcBroadcast(f, frames...)
		return true
	}
	d.travel, d.synced = &npcTravel{dest: dest, speed: speed, walk: walk}, false // 在途：服务端位与客户端的目的地不一致
	d.travelSeq++
	seq := d.travelSeq
	if !f.moving || d.travelState != state {
		frames = append(frames, npcProperty(f, "State", entergen.StringValue(state)))
	}
	f.moving, d.travelState = true, state
	// 一条移动记录带着最终目的地与速度（官服村民：dest=(150.5,9.9,-99.5) speed=3.50），
	// 客户端自己走；服务端每拍推进一步位置，途中不再发记录，到位才发停步记录。
	at := dest
	at[3] = npcHeading(f.pos, dest)
	frames = append(frames, npcMoveFrame(f, at, speed))
	f.mu.Unlock()
	s.npcBroadcast(f, frames...)
	s.trace("combat: npc %s 脚本移动到 (%.1f, %.1f, %.1f) speed=%.2f", f.spawn.ConfigID, dest[0], dest[1], dest[2], speed)
	s.after(npcTravelStep, func() { s.npcTravelStep(f, seq) })
	return true
}

// npcTravelBlocked 脚本移动与身上的对手能不能并存：不还手的身上挂着玩家对手时可以
// （它不拿这个对手做任何事），其余有对手的都不行——npcTravelTo 拒绝新的移动、
// npcTravelStep 停掉在途的。
func npcTravelBlocked(f *npcFighter) bool {
	return f.target != 0 && !(passive(f.spawn) && !npcTargetIsNPC(f.target))
}

// npcTravelStep 脚本移动的一拍（seq＝这一程的序号，换过程就散）：这一拍走得完就是
// 到位。调用方不持 f.mu。
func (s *Server) npcTravelStep(f *npcFighter, seq int) {
	f.mu.Lock()
	d := f.duel
	if f.dead || d == nil || d.travel == nil || d.travelSeq != seq {
		f.mu.Unlock()
		return
	}
	if npcTravelBlocked(f) {
		// 被叫醒去打人（索敌 / 被玩家打 / 脚本改指）：脚本移动到此为止，之后的位移由
		// 追击发——两条链并排会把它来回拽，走完还会瞬移到脚本的目的地。客户端是照着
		// 目的地自己走的，先发收姿与停步记录叫停（npcCancelTravelLocked；追击起步时再
		// 重发 State=run，步行中的也就换回了跑姿）。
		frames := npcCancelTravelLocked(f)
		f.mu.Unlock()
		s.npcBroadcast(f, frames...)
		return
	}
	travel := d.travel
	dx, dz := travel.dest[0]-f.pos[0], travel.dest[2]-f.pos[2]
	distance := math.Hypot(dx, dz)
	if distance <= travel.speed*npcTravelStep.Seconds() {
		// 这一拍走得完：到位。位置取脚本给的点，朝向取行进方向（原地不动的取
		// 脚本给的朝向）；服务端位与客户端一致了。
		heading := f.pos[3]
		if distance > npcFaceEpsilon {
			heading = npcHeading(f.pos, travel.dest)
		}
		f.pos = travel.dest
		f.pos[3] = heading
		d.travel, d.travelState, f.moving, d.synced = nil, "", false, true
		frames := [][]byte{npcProperty(f, "State", entergen.StringValue("")), npcStopFrame(f, f.pos)}
		f.mu.Unlock()
		s.npcBroadcast(f, frames...)
		return
	}
	step := travel.speed * npcTravelStep.Seconds()
	f.pos[0] += dx / distance * step
	f.pos[2] += dz / distance * step
	f.pos[3] = npcHeading(f.pos, travel.dest)
	f.mu.Unlock()
	s.after(npcTravelStep, func() { s.npcTravelStep(f, seq) })
}

// npcWalkSpeed 步行速度（m/s）：模板 WalkSpeed，缺省 1.5。
func npcWalkSpeed(f *npcFighter) float64 {
	speed := 1.5
	if value := parseFloatOr0(f.spawn.Template["WalkSpeed"]); value > 0 {
		speed = value
	}
	return math.Max(speed, 0.3)
}

// npcTravelRunSpeed 脚本移动的跑步速度（m/s）：模板 RunSpeed（米/秒；村民 3.5，官服
// 线上 speed=3.50），模板没给再取战斗行（四分之一米，npcRunSpeed）。
func npcTravelRunSpeed(f *npcFighter) float64 {
	if value := parseFloatOr0(f.spawn.Template["RunSpeed"]); value > 0 {
		return math.Max(value, 1.0)
	}
	return npcRunSpeed(f)
}

// ---- 模板 EnemyNpcRec 自动结仇 ----

func npcEnemyRecEnabled() bool { return os.Getenv(npcEnemyRecEnv) == "on" }

// npcEnemyRec 模板的敌对 NPC 配置号列表（小写）。
func npcEnemyRec(f *npcFighter) []string {
	raw := strings.TrimSpace(f.spawn.Template["EnemyNpcRec"])
	if raw == "" {
		return nil
	}
	var list []string
	for _, item := range strings.Split(raw, ";") {
		if item = strings.ToLower(strings.TrimSpace(item)); item != "" {
			list = append(list, item)
		}
	}
	return list
}

// npcEnemyRecTick 模板 EnemyNpcRec 自动结仇（NINEYIN_NPC_ENEMY_REC=on）：能打的 NPC
// 警戒范围内有列表里的摆放 NPC 就去打它（挑最近的）。每秒一眼，按场景调。
func (s *Server) npcEnemyRecTick(scene string) {
	if !npcEnemyRecEnabled() {
		return
	}
	catalog := s.sceneNPCCatalog(scene)
	for _, f := range s.sceneFighters(scene) {
		enemies := npcEnemyRec(f)
		if len(enemies) == 0 || passive(f.spawn) || !attackable(f.spawn) {
			continue
		}
		f.mu.Lock()
		idle := !f.dead && f.logic == logicNormal
		home := [2]float64{float64(f.spawn.X), float64(f.spawn.Z)}
		f.mu.Unlock()
		if !idle {
			continue
		}
		radius := s.npcAggroRadius(f.spawn)
		if radius <= 0 {
			continue
		}
		// 只认摆放表里活着的（运行时对象不在表里：脚本建的由脚本指）。最近的那个才
		// 建战斗体——fighterFor 是懒建，挨个建会把一片都建出来。
		best, bestDistance := -1, 0.0
		for i := range catalog.spawns {
			spawn := &catalog.spawns[i]
			if !npcEnemyListHas(enemies, spawn.ConfigID) || spawn.ObjectID == f.spawn.ObjectID || catalog.isDead(spawn.ObjectID) {
				continue
			}
			distance := math.Hypot(float64(spawn.X)-home[0], float64(spawn.Z)-home[1])
			if distance > radius || (best >= 0 && distance >= bestDistance) {
				continue
			}
			best, bestDistance = i, distance
		}
		if best < 0 {
			continue
		}
		target := catalog.spawns[best]
		if t := s.fighterFor(scene, target); !t.isDead() {
			s.npcEngage(f, t, false, false)
		}
	}
}

func npcEnemyListHas(list []string, configID string) bool {
	configID = strings.ToLower(strings.TrimSpace(configID))
	for _, item := range list {
		if item == configID {
			return true
		}
	}
	return false
}

// ---- 发现目标与发现关系 ----

// npcFoundPlayer 索敌发现：官服把交手登记发在发现那一刻（打手 195.250 s）：
//
//	NPC.LogicState=1 → 玩家关系行加行 → 玩家.LogicState=1 → [NPC.State="" → 停步记录]
//	→ m24[NPC,37,"npc_foundplayer"] → 玩家没有选中目标时自动选中它
//
// 出生态不是空的（跑步出场一类）才发 State="" 与停步记录（女号包的发现簇没有这
// 两帧）。关系行记 found：只有发现、还没交手，不按 5 秒空闲超时回收
// （playerCalm 的删行判据、npcFoundReleased / npcFoundTick 的回收）。
func (s *Server) npcFoundPlayer(f *npcFighter, pl *Player) {
	if pl == nil || pl.State != PlOnline {
		return
	}
	key := npcObjectKey(f)
	now := combatNow()
	var birth [][]byte
	rest := f.spawn.RestAction() // 出生态不是「站」的（打手一类跑步出场）才发现时清回
	f.mu.Lock()
	if f.moving || f.spawn.State != "" || (rest != "" && rest != npcfeed.StandAction) {
		f.moving = false
		birth = append(birth, npcProperty(f, "State", entergen.StringValue("")), npcStopFrame(f, f.pos))
	}
	f.mu.Unlock()

	st := &pl.combat
	sink := s.sinkFor(pl)
	sink.subject(f)
	st.mu.Lock()
	s.ensureLiveLocked(st, pl)
	row, added := relationIndex(st.live.relations, key), false
	if row < 0 {
		st.live.relations = append(st.live.relations, fightRelation{target: key, at: now, found: true})
		row, added = len(st.live.relations)-1, true
	} else {
		// 已有关系（刚交过手还没超时）：刷新它，按普通关系走。
		st.live.relations[row].at, st.live.relations[row].found = now, false
	}
	entered := noteFightLocked(st, now)
	s.armCalmLocked(st, pl, now)
	st.mu.Unlock()

	sink.npcProp(f, "LogicState", entergen.ByteValue(logicFighting))
	if added {
		sink.relationAdd(uint16(row), key, now)
	} else {
		sink.relationTouch(uint16(row), now)
	}
	for _, frame := range birth {
		sink.pub(frame, nil)
	}
	if entered {
		sink.priv("LogicState", entergen.ByteValue(logicFighting))
	}
	sink.pubCustom(24, sink.npcValue(f), entergen.CustomInt(37), entergen.CustomString("npc_foundplayer"))
	s.autoSelectCombatTarget(pl, f, sink)
	sink.flush()
}

// npcFoundHeld 这条发现关系的对手还在战斗里（还在就不到期）。
func (s *Server) npcFoundHeld(row fightRelation) bool {
	if !row.found {
		return false
	}
	f := s.npcByKey(row.target)
	return f != nil && !f.isDead() && f.logicState() == logicFighting
}

// npcFoundReleased NPC 脱战：删掉所有玩家身上与它的发现关系；没有别的对手的玩家
// 同刻进警戒态（官服「对手归位与玩家进警戒态同一刻」）。
func (s *Server) npcFoundReleased(f *npcFighter) {
	s.npcFoundDrop(func(row fightRelation) bool { return row.found && row.target == npcObjectKey(f) })
}

// npcFoundDrop 在每个在线玩家身上删满足 drop 的发现关系行，随后各跑一次脱战检查。
// 离最后一次活动不满 3 秒的，那次检查发现那一刻已经排好（npcFoundPlayer），这里空过；
// 满了的（发现后一直没交手）就在这一拍退战斗态。
func (s *Server) npcFoundDrop(drop func(fightRelation) bool) {
	for _, pl := range s.players.Snapshot() {
		if pl.State != PlOnline {
			continue
		}
		st := &pl.combat
		st.mu.Lock()
		matched := false
		for _, row := range st.live.relations {
			matched = matched || drop(row)
		}
		if !matched {
			st.mu.Unlock()
			continue
		}
		b := newFrameBuilder(pl)
		dropRelationsLocked(pl, st, b, drop)
		st.mu.Unlock()
		s.sendFrames(pl, b.frames)
		s.playerCalm(pl)
	}
}

// npcFoundTick 每秒核对发现关系：对手死了 / 注销了 / 不在战斗态了就删行。
func (s *Server) npcFoundTick() {
	s.npcFoundDrop(func(row fightRelation) bool { return row.found && !s.npcFoundHeld(row) })
}

// npcDuelTargeted 这个战斗体当下的对手是不是 NPC。
func (s *Server) npcDuelTargeted(f *npcFighter) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return npcTargetIsNPC(f.target)
}

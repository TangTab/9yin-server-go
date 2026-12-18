package fssoloworld

// control.go 招式命中附带的受控：通用引擎。
//
// 数据不在代码里，在数据根 ini/Skill 的三张表（internal/hiteffect）：
//
//	ControlKind.xml        控制种类：封哪些动作、置哪些属性位、兜底载体 buff、State、
//	                       打断、位移参数
//	Skill_HitEffect.xml    一招（×等级）命中附带哪些控制：种类、时长、几率、拍号
//	HitEffect_Override.xml 手维护订正，按技能优先
//
// 受控的载体是 buff。命中把载体 buff 挂到受击者身上（招式族里对得上种类的 buff，没有
// 就用种类的兜底 buff），时长跟着它走；引擎在这个 buff 上打受控标记
// （combatBuff.ctrl）。于是：
//
//	服务端闸   出招 / 道具 / 轻功 / 行走上报看目标身上受控载体封了什么位
//	           （planSkillCast、useItemOnce、轻功受理、handleMovementUpload）
//	NPC        封位含出招 / 普攻 / 行走的受控在身时决策循环停摆（npcThink），最后一个
//	           载体被摘（到期 / 被摘 / 脱战清）时接回（controlEnded）
//	State      受控落地时推种类的 State（击晕 hurt_stun_2……），载体全部摘掉时复位；种类表写了
//	           StateMS 的到点先清。客户端收到非空 State 就直接播那个动作，它与受击帧是两套通道：
//	           位移受击（击退 / 击飞 / 击倒）不推 State——官服 155 条 c78 同刻没有 State，
//	           hurt_spitout 只跟 LogicState=121（重伤）一起出现
//	           机器人（AI 玩家）受击者的 State 走属性镜像（botmirror.go）：它的属性帧不出
//	           它的下行出口，照真人发 0x10 推得出去、清不回来（2026-12-13 真机）
//	击倒       不推 State：c56 → m24[受击者, 4, 攻击者, 1, 时长毫秒, 受击者朝向] → 受击者
//	           位置帧（官服群战包 156 条），倒地与起身由客户端按这一帧自己演
//	位移       帧按受击者分通道（官服两份包；种类表 Move 的 PlayerEvent / NoRecord）：
//	           真人 / 机器人  击退 c56 → c79[受击者, 79, 攻击者, "hurt_f_1_l"]
//	                          拉近 c56 → c79[受击者, 79, 攻击者, ""]
//	                          击飞 c56 → c78[受击者, 78, 攻击者, 动作, "", N, 1e8]
//	           NPC            击退 / 拉近 / 击飞 c56 → c78 → 位移记录（终点与运动方向），位移由
//	                          客户端演、演完上报落点（C2S m914 带对象句柄），服务端收下、回停止记录对
//	                          （女号包 757.405 拉进 → 758.179 上报 → 758.248 停止记录对；758.474 击飞
//	                          形态的震开 → 759.047 上报 → 759.132 停止记录对）；一直没上报的到点落
//	                          终点、发一条停止记录。NPC 吃击飞落定也是这一对——落地三条只有真人受击者
//	                          的样本（群战包），2026-12-14 订正 v1.7 把 NPC 也改成三条
//	           真人 / 机器人  击飞通道照发位移记录：落定发落地三条（knockLandingEntries，群战包六处）。
//	                          真人的落点靠它自己的上报，到点还没上报过才按服务端算的终点补一份；
//	                          c79 通道的真人（NoRecord）位移由受击者客户端演后上报，服务端不替它走。
//	                          机器人没有客户端替它演，照发记录、到点落终点
//
//	m24 13 不是位移帧，是客户端的「无效」飘字（hiteffect.Move 的注释）。击杀簇里那几处
//	（combatreact.go hitSpecs 的 deathMark）按抓包复原、不走这里；免控时发不发没有判据，没做。
//
// 三条命中链各一处接入：玩家打 NPC（combathit.go hitNPC）、NPC 打玩家
// （combatnpc.go npcResolveHit）、玩家打玩家（pvp.go hitPlayer）。帧形与证据强度见
// docs/combat/技能命中效果与控制建模.md。
//
// 单个受击者在一次命中里的帧序（女号包 731~800s 的任务技能「开太极」——击晕、拉进、
// 震开，逐帧复原）：
//
//	m169 挂载体 → [m169 摘 / 挂随行 buff……] → [State＝种类的 State] →
//	[打断在途施放：NPC  State="" → CurSkillID="" → m189 → c56
//	              玩家  CurSkillID="" → …（收招的清法，cancelCastLocked）] →
//	[首击：m169 挂命中硬直 buff] →
//	[位移：c56 → c78 | c79（真人 / 机器人）| c56 → c78 → 位移记录（NPC）→（客户端上报落点）停止记录对]
//
// 同一招对同一受击者的后续各击：载体已在身的先摘后挂（女号包 738.115：摘 41 → 挂 41，受控态
// 不复位、只续时长；737.115 那次载体已到期，只挂），随行 buff 先摘再挂，位移按效果行的起始拍
// 与变体。

import (
	"encoding/binary"
	"math"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/hiteffect"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
	"github.com/lizhanyin/9yin-server-go/internal/script"
	"github.com/lizhanyin/9yin-server-go/internal/skilldesc"
)

// knockSpeedMark c78 尾值：官服恒为 1e+08，客户端的 c78 处理函数不读它，含义未定。
const knockSpeedMark = 1e+08

// controlTag 受控标记：打在载体 buff 上（combatBuff.ctrl）。受控在不在、封什么，都从
// 目标身上的标记读——载体被摘（到期 / 被摘 / 脱战清 / 死亡清）受控就结束，不另排定时器。
type controlTag struct {
	kind   string          // 种类 ID
	block  hiteffect.Block // 封哪些动作
	move   bool            // 受控位移（击退 / 击飞）：位移期间照收行走上报
	state  string          // 受控期间推的 State（空 = 不推）
	lapsed bool            // 推过的 State 已经到点清过（StateMS）：之后对账不再把它算进「该显示什么」
}

// ---- 目录 ----

// hitEffectsOverride 测试缝：非 nil 时命中控制目录直接用它（不读数据根）。
var hitEffectsOverride *hiteffect.Catalog

var hitEffectsWarned atomic.Bool

// hitEffects 命中控制目录（进程级缓存，hiteffect.LoadDefault）；数据根里没有种类表或
// 表坏了返回 nil——没有任何受控生效，只 trace 一次。
func (s *Server) hitEffects() *hiteffect.Catalog {
	if hitEffectsOverride != nil {
		return hitEffectsOverride
	}
	cat, err := hiteffect.LoadDefault()
	if err == nil {
		return cat
	}
	if !hitEffectsWarned.Swap(true) {
		s.trace("combat: 命中控制表不可用，招式命中不带受控: %v", err)
	}
	return nil
}

// hitBeat 一击在招里的位置（受控查表用）：beat 1 基；beats 这一招的总击数（0 = 不知道，
// 「最后一击」的行不认）。
type hitBeat struct{ beat, beats int }

// castControl 一招打在某一击上的受控行（命中链入口查一次，各目标共用）。
type castControl struct {
	effects  []hiteffect.Effect // 走通用引擎的
	lua      []hiteffect.Effect // 指向兜底脚本的
	skillObj uint64             // 这次施放的技能脚本对象（兜底脚本的 skill 参数）
}

// beatOn 效果行的拍号对不对得上这一击：空 = 缺省拍（首击）；all 每击；last 末击；
// 数字 = 第几击。
func beatOn(beat string, pos hitBeat) bool {
	switch beat {
	case "":
		return pos.beat <= 1
	case skilldesc.BeatAll:
		return true
	case skilldesc.BeatLast:
		return pos.beats > 0 && pos.beat == pos.beats
	}
	n, err := strconv.Atoi(beat)
	return err == nil && n == pos.beat
}

// castSkillLevel 出招人这一招的等级：学过的取学到的等级（形态技 _hide / _sky 跟主招）；
// 没学过、或没有出招人（脚本查询）按 1 级。
func castSkillLevel(pl *Player, skill string) int {
	base := skill
	for _, mark := range []string{"_hide", "_sky"} {
		if i := strings.Index(base, mark); i > 0 {
			base = base[:i]
		}
	}
	if pl == nil {
		return 1
	}
	for i := range pl.roleState.Skills {
		if learned := pl.roleState.Skills[i]; (learned.ConfigID == skill || learned.ConfigID == base) && learned.Level > 0 {
			return learned.Level
		}
	}
	return 1
}

// controlAt 一招（按出招人的技能等级）打在指定一击上的受控行；作用对象只认受击者。
// 没有行返回 nil。caster 是出招的玩家（兜底脚本要它的施放对象；NPC 打人给 nil）——等级
// 必须是出招人的：NPC 打玩家时拿受击的玩家去查，玩家没学过这一招就一律按 1 级。
func (s *Server) controlAt(skill string, level int, pos hitBeat, caster *Player) *castControl {
	cat := s.hitEffects()
	if cat == nil {
		return nil
	}
	var out castControl
	for _, e := range cat.Controls(skill, level) {
		if e.Target == skilldesc.TargetVictim && beatOn(e.Beat, pos) {
			out.effects = append(out.effects, e)
		}
	}
	for _, e := range cat.LuaEffects(skill, level) {
		if e.Target == skilldesc.TargetVictim && beatOn(e.Beat, pos) {
			out.lua = append(out.lua, e)
		}
	}
	if out.effects == nil && out.lua == nil {
		return nil
	}
	if out.lua != nil && caster != nil { // 只有兜底脚本要它
		caster.combat.mu.Lock()
		if caster.combat.curSkill == skill {
			out.skillObj = caster.combat.skillObj
		}
		caster.combat.mu.Unlock()
	}
	return &out
}

// controlBreaksParry 这一击的受控里有没有破架行（受击者在招架中就松架）；没有受控行
// （nil）为假。
func controlBreaksParry(control *castControl) bool {
	if control == nil {
		return false
	}
	for _, e := range control.effects {
		if e.BreakParry {
			return true
		}
	}
	return false
}

// ---- 服务端闸 ----

// controlBlock 一串 buff 里受控载体封的动作位之和。
func controlBlock(buffs []combatBuff) (block hiteffect.Block) {
	for i := range buffs {
		if tag := buffs[i].ctrl; tag != nil {
			block |= tag.block
		}
	}
	return block
}

// playerControlled 玩家身上受控封的动作位（0 = 没受控）。调用方不持 combatState.mu。
//
// 不在这里建生存态：载体 buff 只挂在建好的生存态上（没建好就不可能有受控），闸不该
// 替玩家触发面板构建——那是进场的活，冷着的时候要整块现算（秒级）。
func (s *Server) playerControlled(pl *Player) hiteffect.Block {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	if !st.live.ready {
		return 0
	}
	return controlBlock(st.live.buffs)
}

// knockMoveGrace 受击者客户端演完一段受控位移的宽限（与认落点上报的 knockAdoptGrace 同一个数）：
// 位移窗口＝位移记录之后 MoveMS 这么长，再加它；过了窗口这一处受控还封着行走就照封。
var knockMoveGrace = knockAdoptGrace

// playerRooted 玩家被定在原地：身上有封行走的受控，且不在受控位移窗口里（击退 / 击飞 / 拉近是
// 客户端演的位移，落点靠受击者的行走上报，窗口里到的照收；窗口见 knockMoveGrace）。机器人
// 没有客户端替它演位移，不吃这个窗口。原先带位移的受控整个生命期都不封行走——击飞 7 秒、
// 开太极击晕 4 秒的载体挂着，晕着的人照样能走（2026-12-13 真机：被击飞的 AI 玩家一秒后就
// 朝玩家走回来）。
// 机器人受控位移在途（knockPending）视同被定住：没有客户端替它演，落定前推进了导航，到点也会被
// 落回记录终点（knockPlayerSettle）——落定不早于滞空时间之后（knockMS），可能比它的受控时长长。
// 同 playerControlled：不建生存态。
func (s *Server) playerRooted(pl *Player) bool {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	if !st.live.ready {
		return false
	}
	if pl.bot != nil && st.live.knockPending {
		return true
	}
	displacing := pl.bot == nil && !st.live.moveUntil.IsZero() && combatNow().Before(st.live.moveUntil)
	for i := range st.live.buffs {
		if tag := st.live.buffs[i].ctrl; tag != nil && tag.block&hiteffect.BlockMove != 0 && !(tag.move && displacing) {
			return true
		}
	}
	return false
}

// playerInFlight 受控位移在途（knockPlayer 起的那一段还没落定）。机器人出招前看它：位移是服务端
// 替它演的，半空里出的招到了点又会被落回记录终点。真人的出招闸不看它（位移由它的客户端演）。
func (s *Server) playerInFlight(pl *Player) bool {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.live.knockPending
}

// 三道闸的简写（调用点各自只关心一个位）。

// castControlledLocked 封出招的受控在身（出招闸）。调用方持 combatState.mu。
func castControlledLocked(st *combatState) bool {
	return controlBlock(st.live.buffs)&hiteffect.BlockSkill != 0
}

// itemControlled 封道具的受控在身（道具闸）。
func (s *Server) itemControlled(pl *Player) bool {
	return s.playerControlled(pl)&hiteffect.BlockItem != 0
}

// qgControlled 禁轻功的受控在身（轻功闸）。
func (s *Server) qgControlled(pl *Player) bool {
	return s.playerControlled(pl)&hiteffect.BlockQingGong != 0
}

// npcHeldBlock 让 NPC 决策循环停摆的动作位（出招 / 普攻 / 行走任一）。
const npcHeldBlock = hiteffect.BlockSkill | hiteffect.BlockAttack | hiteffect.BlockMove

// npcControlledLocked NPC 身上有让它停手的受控（封位含出招 / 普攻 / 行走的：击晕、定身、
// 封招、缴械、击退、击飞、击倒；只封招架 / 轻功的对 NPC 没有动作可封）。调用方持 f.mu。
func npcControlledLocked(f *npcFighter) bool {
	return controlBlock(f.buffs)&npcHeldBlock != 0
}

// ---- 受击者的受控面 ----

// controlVictim 受击者（NPC 与玩家二选一）：引擎对两种目标走同一份流程，差别都收在
// 这几个小函数里。
type controlVictim struct {
	handle script.Handle
	npc    *npcFighter
	pl     *Player
}

func npcVictim(f *npcFighter) *controlVictim {
	return &controlVictim{handle: npcHandle(f), npc: f}
}

func playerVictim(pl *Player) *controlVictim {
	return &controlVictim{handle: playerHandle(pl), pl: pl}
}

// shownState 此刻由受控推着的 State（空 = 没推）。
func (s *Server) shownState(v *controlVictim) string {
	if v.npc != nil {
		v.npc.mu.Lock()
		defer v.npc.mu.Unlock()
		return v.npc.ctrlState
	}
	st := &v.pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.live.ctrlState
}

// showState 推受控期间的 State 并记下它。
//
// 受击者是机器人（AI 玩家）时走属性镜像（botMirrorState）：它的属性帧不出它的下行出口
// （botmirror.go 只转白名单里的自定义消息，0x10 发出去就没了），看得到它的玩家读的是镜像。
// 原先照真人发——挂的时候帧在攻击者的帧汇里、带得到攻击者，摘的时候走机器人自己的帧汇，
// 于是击飞 / 倒地态推得出去、清不回来（2026-12-13 真机：State 推了 25 次，一次没清）。
func (s *Server) showState(sink *frameSink, v *controlVictim, state string) {
	if v.npc != nil {
		v.npc.mu.Lock()
		v.npc.ctrlState = state
		v.npc.mu.Unlock()
		sink.npcProp(v.npc, "State", entergen.StringValue(state))
		return
	}
	st := &v.pl.combat
	st.mu.Lock()
	s.ensureLiveLocked(st, v.pl)
	st.live.ctrlState = state
	st.mu.Unlock()
	if v.pl.bot != nil {
		s.botMirrorStateInto(sink, v.pl)
		return
	}
	sink.playerProp(v.pl, "State", entergen.StringValue(state))
}

// botStateText 机器人该显示的 State（属性镜像用）：受控期间推着的那个（ctrlState）优先，
// 其余是倒地态（pvp.go downStateText）。倒地的人 State 归倒地流程（重伤 hurt_spitout → 起身
// 清空），与真人受控的复位同一个口径（controlStateLapse / controlEndedInto）：身上还挂着受控
// 载体时被打成重伤，镜像显示的要是重伤态。
func botStateText(live *playerLive) string {
	if live.down == 0 && live.ctrlState != "" {
		return live.ctrlState
	}
	return downStateText(live.down, live.hurtShown)
}

// botMirrorState 机器人的 State 镜像（botMirrorProps 里只看 State 这一项）：此刻该显示的与
// 上次镜像的不同，就经 0x2D 推给看得到它的玩家，并把镜像基线对齐——下一拍 botMirrorProps
// 不会把它当成「变回去了」再推一遍。受控的 State 落地 / 到点 / 结束时调；手上有帧汇的走
// botMirrorStateInto（镜像帧排进汇里，与命中帧、受控帧簇同一个次序下发）。
func (s *Server) botMirrorState(bot *Player) {
	s.botMirrorStateInto(nil, bot)
}

// botMirrorStateInto 见 botMirrorState。sink 不为空时镜像帧进汇（victimFrame：受众直收、其余
// 对端在汇下发时直发），排在汇里已有的命中帧之后、受控帧簇之前——官服的次序（受击 → State
// → c56 / c79）；直接 presenceSend 会抢在汇里的帧之前到。
func (s *Server) botMirrorStateInto(sink *frameSink, bot *Player) {
	if bot.bot == nil {
		return
	}
	st := &bot.combat
	st.mu.Lock()
	ready := st.live.ready
	text := ""
	if ready {
		text = botStateText(&st.live)
	}
	st.mu.Unlock()
	if !ready {
		return
	}
	prop := entergen.NamedProperty("State", entergen.StringValue(text))
	wire := entergen.PropWire(prop)
	if bot.bot.mirror == nil {
		bot.bot.mirror = map[string]string{}
	}
	if bot.bot.mirror["State"] == wire {
		return
	}
	bot.bot.mirror["State"] = wire
	id := bot.wireIdent()
	frame, err := entergen.ServerAllPropFrame([]entergen.AllPropEntry{{
		ObjectID: id.objectID, OwnerID: id.ownerID, Props: []entergen.IndexedProperty{prop},
	}})
	if err != nil {
		s.trace("bot: %s State 镜像编码失败: %v", bot.Name, err)
		return
	}
	if sink != nil {
		sink.victimFrame(bot, frame, nil)
		return
	}
	s.presenceSend(bot, frame)
}

// presenceSendExcept presenceSend（发给看得到 pl 的全部客户端）但跳过 skip：帧是经帧汇直达
// 过 skip 的，再从别的路发一遍就是双份。
func (s *Server) presenceSendExcept(pl *Player, frame []byte, skip *Player) {
	if len(frame) == 0 {
		return
	}
	presenceMu.Lock()
	peers := make([]*Player, 0, len(pl.presence.peers))
	for _, other := range pl.presence.peers {
		peers = append(peers, other)
	}
	presenceMu.Unlock()
	for _, other := range peers {
		if other == skip || other.State != PlOnline {
			continue
		}
		if other.bot != nil { // 机器人对端照走出口（主体不是它，出口丢弃——红线 R1）
			s.sendToClient(other, frame)
			continue
		}
		s.sendToClientRaw(other, frame)
	}
}

// victimFrame 受击者（玩家主体）的公共帧，受控帧簇用：受众直收、次序在本汇里；主体是机器人
// （AI 玩家）时不走它的出口（出口会把主体是它自己的帧再转给受众一遍——PvP 命中帧双份的
// 来由），其余对端在本汇下发时直接发给它们。真人等同 player。
func (k *frameSink) victimFrame(who *Player, frame []byte, err error) {
	if err != nil {
		k.s.trace("combat: 帧编码失败: %v", err)
		return
	}
	k.frames = append(k.frames, combatFrame{data: frame, who: who, toSelf: true, toPeers: true, noMirror: who.bot != nil})
}

// victimCustom 受击者的公共自定义帧（victimFrame 的值表简写）。
func (k *frameSink) victimCustom(who *Player, messageID int32, values ...entergen.CustomValue) {
	frame, err := entergen.CustomMessageFrame(messageID, values...)
	k.victimFrame(who, frame, err)
}

// victimCasting 受击者是否正在出招。
func (s *Server) victimCasting(v *controlVictim) bool {
	if v.npc != nil {
		v.npc.mu.Lock()
		defer v.npc.mu.Unlock()
		return v.npc.cast != nil
	}
	st := &v.pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.curSkill != "" || st.staged != nil || st.channel != nil || st.locked
}

// victimAlive 受击者还能不能受控（延后生效的那一处到点时再看）。
func (s *Server) victimAlive(v *controlVictim) bool {
	if v.npc != nil {
		v.npc.mu.Lock()
		alive := !v.npc.dead
		v.npc.mu.Unlock()
		return alive
	}
	return v.pl.State == PlOnline && playerDownState(v.pl) == 0
}

// victimProp 受击者身上一个属性位的当前值：NPC 读属性容器，玩家读面板快照（内部属性
// 位——霸体 CantHitEffect——不在战斗面板视图里，直接读容器）。
func (s *Server) victimProp(v *controlVictim, name string) float64 {
	if v.npc != nil {
		return v.npc.combatProps()[name]
	}
	return currentPanelSnapshot(v.pl).Slot(name)
}

// controlImmune 受击者对这一种控制免疫：种类自己的免疫位（击退 CantHitBackEffect、击飞
// CantHitOutEffect、击倒 CantHitDownEffect）。霸体位 CantHitEffect 由 applyHitControl 一次
// 读好传进来（玩家读一次要现算整块面板）。
func (s *Server) controlImmune(v *controlVictim, kind hiteffect.Kind, armored bool) bool {
	if armored || kind.Immune == "" {
		return armored
	}
	return s.victimProp(v, kind.Immune) > 0
}

// ---- 落地 ----

// applyHitControl 一次命中落在受击者身上的受控（三条命中链共用；受击者活着才调）。
//
//	control        这一招打在这一击上的受控行（controlAt）
//	caster         攻击者（载体 buff 的施法者；击退 / 击飞从它推开，拉近拉向它）
//	attacker       攻击者是玩家时给上（延后生效的那一处另起帧汇用）；NPC 打人给 nil
//	from           攻击者的位置
//	attackerValue  位移帧里的攻击者对象
//	pos            这一击在招里的位置
//	parried        这一击被受击者招架住了：缺省不受控。例外两处——种类的 IgnoreParry
//	               （击飞：招架挡得住伤害、挡不住击飞）与效果行的 IgnoreParry（无视
//	               招架 / 破架技）；行里写了 Unparried（描述「未招架」）的照挡
func (s *Server) applyHitControl(sink *frameSink, v *controlVictim, control *castControl, caster script.Handle,
	attacker *Player, from [4]float64, attackerValue entergen.CustomValue, pos hitBeat, parried bool) {
	cat := s.hitEffects()
	if control == nil || cat == nil {
		return
	}
	armored := s.victimProp(v, "CantHitEffect") > 0 // 霸体：这一击的全部受控都免
	for _, e := range control.effects {
		kind, _ := cat.Kind(e.Kind)
		if parried && !e.IgnoreParry && !(kind.IgnoreParry && !e.Unparried) {
			s.trace("combat: %s 的 %s 被招架住，不落到受击者身上", e.Skill, e.Kind)
			continue
		}
		if s.controlImmune(v, kind, armored) {
			s.trace("combat: %v 免疫 %s（%s）", v.handle, e.Kind, e.Skill)
			continue
		}
		if e.Chance < 100 && combatRoll()*100 >= float64(e.Chance) {
			s.trace("combat: %s 的 %s 几率 %d%% 未中", e.Skill, e.Kind, e.Chance)
			continue
		}
		if e.DelayMS <= 0 {
			s.applyControlOne(sink, v, e, kind, caster, attackerValue, from, pos)
			continue
		}
		// 延后生效：到点再落，帧另起汇；受击者已死 / 已倒地就不落。
		s.after(time.Duration(e.DelayMS)*time.Millisecond, func() {
			if !s.victimAlive(v) {
				return
			}
			late := &frameSink{s: s}
			if attacker != nil {
				late = s.sinkFor(attacker)
			} else if v.pl != nil {
				late = s.sinkFor(v.pl)
			}
			if v.npc != nil {
				late.subject(v.npc)
			}
			s.applyControlOne(late, v, e, kind, caster, attackerValue, from, pos)
			late.flush()
		})
	}
	if len(control.lua) > 0 {
		s.luaHitControl(v, control, attacker, pos)
	}
}

// applyControlOne 一处受控落到受击者身上（帧序见文件头）。
func (s *Server) applyControlOne(sink *frameSink, v *controlVictim, e hiteffect.Effect, kind hiteffect.Kind,
	caster script.Handle, attackerValue entergen.CustomValue, from [4]float64, pos hitBeat) {
	lua := s.combatLua()
	if lua.skills == nil {
		return
	}
	// 位移：种类自带（击退 / 击飞 / 拉近），或效果行改的形态（任务技能「开太极」：击晕行上
	// Knock=pull / push，第 2、3 拍各一行）。
	move := kind.Move.Merge(e.Move)
	if e.Knock != "" {
		move.Kind = e.Knock
	}
	displace := move.Kind != "" && pos.beat >= e.FromBeat

	carrier := e.Buff
	if carrier == "" {
		carrier = kind.Buff
	}
	life := s.carrierLife(e, kind, carrier)
	tag := &controlTag{kind: kind.ID, block: kind.Block, move: displace, state: s.controlState(e, kind)}
	// 落地之前这个 NPC 是不是已经被别的受控停住（停过一次就推过空串，不重复推）。
	held := false
	if v.npc != nil {
		v.npc.mu.Lock()
		held = npcControlledLocked(v.npc)
		v.npc.mu.Unlock()
	}

	// 载体：挂上（已在身的重挂，只续时长——重挂前先补一条摘帧，carrierRegrant）。种类要的属性位里
	// 载体 buff 自己没带的补成合成行；受控不跨登录（下线即清——重挂回来的是没有受控标记的空壳）。
	rows := s.controlRows(carrier, kind)
	prev := s.carrierRegrant(sink, v.handle, carrier)
	granted := s.grantBuffWith(sink, v.handle, carrier, life, caster, lua.vm, func(buff *combatBuff) {
		buff.ctrl = tag
		buff.scriptRows = append(buff.scriptRows, rows...)
		buff.offLineClear = true
	})
	if prev != nil && !granted {
		// 载体已在身、这一次触发判定没过（部分几率的 buff）：身上的那一条照旧，刚补的摘帧收回不了——把那一条原样
		// 再挂回去，客户端看到的与服务端一致。官服没有这种样本。
		s.carrierFrame(sink, v.handle, *prev, true)
	}
	if !s.controlOn(v.handle, carrier) {
		return // 载体 buff 没定义或触发判定没过：这处受控不落地
	}
	// 随行 buff：首击全挂，其后每次先摘再挂（女号包 6000ms：重加 41 → 摘 42 → 挂 42）。
	for _, id := range e.Riders {
		if pos.beat > 1 {
			s.takeBuff(sink, v.handle, id)
		}
		s.grantBuff(sink, v.handle, id, 0, caster, lua.vm)
	}

	pushed := tag.state != "" && tag.state != s.shownState(v)
	if pushed {
		s.showState(sink, v, tag.state)
	} else if !held && v.npc != nil && tag.state == "" && !displace && kind.Block&npcHeldBlock != 0 {
		// 不推 State、又把它停住的受控（定身 / 击倒 / 封招）落在追击中的 NPC 身上：它的 State 还是
		// 追击时推的 run，决策循环一停位置就不再推进——不推空串，客户端让它原地跑步到受控结束。
		// 带位移的不推：位移期间它确实在动。
		s.standChasingNpc(sink, v)
	}
	if tag.state != "" && kind.StateMS > 0 {
		// 受控期间推的 State 到点就清（种类表 StateMS：短暂的受击反应态）。同一种受控在它保持期间
		// 又落一次时 State 没变、不重推，这里照样排：保持期从最后一次落地算。
		s.after(time.Duration(kind.StateMS)*time.Millisecond, func() { s.controlStateLapse(v, tag) })
	}
	// 本击随后有没有带 c56 的受控帧簇（位移 / 击倒）：有，c56 归那一簇，打断簇里不再发。
	cluster := displace || kind.Down != 0
	if kind.Interrupt && s.victimCasting(v) {
		s.interruptVictim(sink, v, pushed, cluster, kind.Block)
	}
	// 命中硬直 buff：首击挂到受击者身上的「被这一招打中」标记（抓包：buf_<命中动作> 3 秒）。
	if pos.beat == 1 && e.HitBuff != "" {
		s.grantBuff(sink, v.handle, e.HitBuff, time.Duration(e.HitBuffMS)*time.Millisecond, caster, lua.vm)
	}
	if kind.Down != 0 {
		s.downVictim(sink, v, attackerValue, life, kind)
	}
	if displace {
		s.knockVictim(sink, v, from, attackerValue, move)
	}
}

// controlStateLapse 受控期间推的 State 到点（种类表写了 StateMS 的：短暂的受击反应态，写明到点先清）：此刻还由这一处受控推着才动——换成身上别的受控该显示的（没有就复位），
// 受控本身照旧到期（到期时 controlEndedInto 对账，不再重发）。NPC 广播，真人走自己的帧汇，
// 机器人走属性镜像（见 showState）。
//
// 同一种受控在保持期间又落过一次的不动：载体重挂换掉了受控标记，身上那个与这一处 State 相同、
// 却不是这一处的，就是后一次——由它自己的定时器清（原先这里把它当成「别的受控该显示的」，
// 到点把同一个 State 原样再推一遍，等于清不掉）。
func (s *Server) controlStateLapse(v *controlVictim, tag *controlTag) {
	if v.npc == nil && v.pl.State != PlOnline {
		return // 下线了：载体标了下线即清，这里不用对账
	}
	if s.shownState(v) != tag.state {
		// 已经被别的受控换掉（或受控已结束）：保持期到点，之后对账不再算它——否则身上那个先到期时，
		// 会把这个过了保持期的 State 原样再推一遍。
		tag.lapsed = true
		return
	}
	// 对账看全表，不在同 State 的标记上停：标记的次序是头一次挂载体的次序（击飞 → 击晕 → 保持期内
	// 又击飞，击飞的标记排在击晕前面），原先走到同 State 的那一个就返回，排在它后面的击晕被漏掉，
	// 到点把 State 清成空串（身上还晕着）。想要的是身上别的受控里最后一个带 State 的（与
	// controlEndedInto 同口径）；后落的同一种受控（State 相同、不是这一处）在就什么都不动。
	want, reapplied := "", false
	s.withBuffs(v.handle, func(list *[]combatBuff) {
		for i := range *list {
			other := (*list)[i].ctrl
			if other == nil || other.state == "" || other.lapsed {
				continue
			}
			if other.state == tag.state {
				reapplied = reapplied || other != tag
				continue
			}
			want = other.state
		}
	})
	if reapplied {
		return
	}
	// 清过就记下：身上别的带 State 的受控先到期时（controlEndedInto 对账），不再把这个已经
	// 清掉的 State 原样再推一遍。
	tag.lapsed = true
	if v.npc != nil {
		f := v.npc
		f.mu.Lock()
		f.ctrlState = want
		f.mu.Unlock()
		s.npcBroadcast(f, npcProperty(f, "State", entergen.StringValue(want)))
		return
	}
	st := &v.pl.combat
	st.mu.Lock()
	s.ensureLiveLocked(st, v.pl)
	down := st.live.down != 0
	st.live.ctrlState = want
	st.mu.Unlock()
	if v.pl.bot != nil {
		sink := s.sinkFor(v.pl)
		s.botMirrorStateInto(sink, v.pl) // 倒地的人这里给出的是倒地态
		sink.flush()
		return
	}
	if down {
		return // 倒地的人 State 归倒地流程（重伤 hurt_spitout → 起身清空，pvp.go），这里只对账
	}
	sink := s.sinkFor(v.pl)
	sink.playerProp(v.pl, "State", entergen.StringValue(want))
	sink.flush()
}

// standChasingNpc 追击中（没在出招）的 NPC 停下：State 推空串。受控结束时 controlEndedInto 按
// 「还在追击」复位成 run。
func (s *Server) standChasingNpc(sink *frameSink, v *controlVictim) {
	f := v.npc
	f.mu.Lock()
	chasing := f.moving && f.cast == nil
	f.mu.Unlock()
	if chasing {
		sink.npcProp(f, "State", entergen.StringValue(""))
	}
}

// controlState 受控期间推的 State：效果行写了取行的；没写取种类缺省（击晕 hurt_stun_2 有抓包
// 依据）。都不写的（击倒、击退、击飞、定身……）不推——客户端收到非空 State 就直接播那个动作，
// 与 c78 / c79 的受击通道是两套：官服 155 条 c78、156 条击倒帧同刻没有 State 推送，倒地与浮空
// 由那几帧让客户端自己演（hurt\index.ini 的 hurtdown / hurtdownup 是客户端状态机自己接的）；
// 早先回落到载体 buff 的动作行（interactNN）没有依据（群战包勘误：交互动作与受控无关）。
func (s *Server) controlState(e hiteffect.Effect, kind hiteffect.Kind) string {
	if e.State != "" {
		return e.State
	}
	return kind.State
}

// downVictim 击倒帧簇（官服群战包 156 条，2026-12-13 晚补数）：c56 → m24[受击者, Down,
// 攻击者, 1, 受控时长毫秒, 受击者朝向] → 受击者的位置帧（朝向同上）。同刻不推 State，倒地与
// 起身由客户端按这一帧自己演（hurt\index.ini 的 hurtdown / hurtdownloop / hurtdownup 是客户端
// 自己接的动作，官服 156 条击倒帧前后没有任何 hurtdown* 的 State 推送）。
//
// 只在效果行的生效拍上发（缺省首击）：官服同一招的后续击不重发（jgjf06 首倒后 +0.2 秒的后续击 1 例
// 无帧；首倒后 1.1～1.4 秒打到倒地者身上的是接着出的 jgjf05，别的技能，也无帧）；倒地中再出一次招照发
// 一遍、时长照旧（qzjf04 在 +0.418 / +0.730 秒、txd08 在 +0.622 秒，同刻都有新的 m205）。
func (s *Server) downVictim(sink *frameSink, v *controlVictim, attacker entergen.CustomValue, life time.Duration, kind hiteffect.Kind) {
	ms := int32(min(max(life/time.Millisecond, 1), math.MaxInt32))
	if v.npc != nil {
		f := v.npc
		f.mu.Lock()
		pos := f.pos
		f.mu.Unlock()
		sink.pubCustom(24, sink.npcValue(f), entergen.CustomInt(56))
		sink.pubCustom(24, sink.npcValue(f), entergen.CustomInt(int32(kind.Down)), attacker,
			entergen.CustomInt(1), entergen.CustomInt(ms), entergen.CustomFloat32(float32(pos[3])))
		sink.pub(entergen.LocationFrame(f.spawn.ObjectID, f.spawn.OwnerID,
			float32(pos[0]), float32(pos[1]), float32(pos[2]), float32(pos[3])), nil)
		return
	}
	pl := v.pl
	pos := pl.roleState.Position
	sink.victimCustom(pl, 24, playerValue(pl), entergen.CustomInt(56))
	sink.victimCustom(pl, 24, playerValue(pl), entergen.CustomInt(int32(kind.Down)), attacker,
		entergen.CustomInt(1), entergen.CustomInt(ms), entergen.CustomFloat32(float32(pos[3])))
	id := pl.wireIdent().orFixed()
	sink.victimFrame(pl, entergen.LocationFrame(id.objectID, id.ownerID,
		float32(pos[0]), float32(pos[1]), float32(pos[2]), float32(pos[3])), nil)
}

// carrierLife 载体 buff 的挂载时长：效果行写了取行的（按种类上限截）；没写取 buff 自带
// 的生命期；再没有取种类缺省。必须是正数——0 生命期的 buff 挂上即到期。
func (s *Server) carrierLife(e hiteffect.Effect, kind hiteffect.Kind, carrier string) time.Duration {
	ms := 0
	if e.DurMS > 0 {
		ms = kind.Duration(e.DurMS, e.Brief)
	} else if lua := s.combatLua(); lua.skills != nil {
		if def, err := lua.skills.Buff(carrier, 1); err == nil {
			ms = def.LifeTimeMS
		}
	}
	if ms <= 0 {
		ms = kind.Duration(0, false)
	}
	if ms <= 0 {
		ms = 3000
	}
	return time.Duration(ms) * time.Millisecond
}

// controlRows 载体 buff 的属性包里没有、种类却要置位的属性位：补成合成行（兜底 buff
// buf_cant_disarm_01 自身没有属性行，缴械的 CantAttack 由这里给）。
func (s *Server) controlRows(carrier string, kind hiteffect.Kind) []rolestate.BuffScriptRow {
	have := s.buffControlProps(carrier)
	var rows []rolestate.BuffScriptRow
	for _, name := range kind.Props {
		if !have[name] {
			rows = append(rows, rolestate.BuffScriptRow{Prop: name, Value: 1})
		}
	}
	return rows
}

// buffControlProps buff 两层属性包（定义层 + 等级层）里置位的 Cant* 属性。
func (s *Server) buffControlProps(id string) map[string]bool {
	props := map[string]bool{}
	catalog, packs := s.buffCatalogOf(), modifypack.Default()
	if catalog == nil || packs == nil {
		return props
	}
	definition, level, ok := catalog.Packs(id, 1)
	if !ok {
		return props
	}
	seen := map[string]bool{}
	for _, group := range [2][]string{definition, level} {
		for _, pid := range group {
			if pid == "" || seen[pid] {
				continue
			}
			seen[pid] = true
			pack, found := packs.Prop(pid)
			if !found {
				continue
			}
			for _, row := range pack.Rows {
				if strings.HasPrefix(row.Prop, "Cant") && row.Value > 0 {
					props[row.Prop] = true
				}
			}
		}
	}
	return props
}

// controlOn 目标身上这一项 buff 在，且带着受控标记。
func (s *Server) controlOn(target script.Handle, id string) bool {
	on := false
	s.withBuffs(target, func(list *[]combatBuff) {
		for i := range *list {
			if (*list)[i].id == id && (*list)[i].ctrl != nil {
				on = true
			}
		}
	})
	return on
}

// carrierRegrant 受控载体已在受击者身上、这一击又落一次：挂之前补一条它的摘帧（m169 摘），返回身上原有的那一条
// （不在身返回 nil）。官服的形是先摘后挂——女号包 738.115（第三拍，载体 737.115 挂的还有 3 秒）：摘 41 → 挂 41 →
// 摘 42 → 挂 42；载体已到期的那次（737.115）只挂。只补这一帧，身上的载体不动：重挂沿用原槽、只续时长
// （addBuff），受控态与决策停摆都不因此中断（不走 takeBuff——那会把受控收尾、State 复位再推一遍）。
func (s *Server) carrierRegrant(sink *frameSink, target script.Handle, id string) *combatBuff {
	var prev *combatBuff
	s.withBuffs(target, func(list *[]combatBuff) {
		for i := range *list {
			if (*list)[i].id == id {
				taken := (*list)[i]
				prev = &taken
			}
		}
	})
	if prev == nil {
		return nil
	}
	s.carrierFrame(sink, target, *prev, false)
	return prev
}

// carrierFrame 受击者身上一条 buff 的挂 / 摘帧（m169）怎么发：目标是别的玩家只发本人，其余广播（与 grantBuffWith
// 同一口径）。
func (s *Server) carrierFrame(sink *frameSink, target script.Handle, buff combatBuff, add bool) {
	frame := s.buffFrame(add, target, buff)
	if pl := s.playerByKey(target.ID); target.Kind == script.KindPlayer && pl != nil && pl != sink.audience {
		sink.playerPrivate(pl, frame, nil)
		return
	}
	sink.pub(frame, nil)
}

// interruptVictim 受控落地时打断在途施放。pushed = 本击刚推过受控的 State；cluster = 本击随后
// 有受控帧簇（位移 / 击倒）；block = 这一处受控封着的动作位（玩家被打断锁定技的施放后，补推
// 受控仍封着的位）。
//
// NPC（抓包 731.440 的 350001e3）：正在出招 → State="" → CurSkillID="" → m189 → m24 56；
// 本击随后有受控帧簇时 c56 归那一簇，这里不发。出招对象清空、序号推进（余击与收招回调
// 落空）；决策循环不在这里接——受控结束时接（controlEnded）。
//
// 玩家：受击者自己线路上的帧没有官服样本，按收招的清法（cancelCastLocked）并补发
// skill_break 钩子。
func (s *Server) interruptVictim(sink *frameSink, v *controlVictim, pushed, cluster bool, block hiteffect.Block) {
	if v.npc != nil {
		s.interruptNpc(sink, v.npc, pushed, cluster)
		return
	}
	vst := &v.pl.combat
	vst.mu.Lock()
	locked := vst.locked
	frames, active, skillID := s.cancelCastLocked(v.pl, vst, true)
	vst.mu.Unlock()
	for _, frame := range frames {
		sink.playerPrivate(v.pl, frame, nil)
	}
	if active {
		if def, ok := s.skillDefinition(v.pl, skillID); ok {
			s.skillLuaFinish(v.pl, def, true) // skill_break（锁外）
		}
	}
	if !locked {
		return
	}
	// 锁定技的施放自己把 CantMove / CantParry 置了 1，收招的清法把它们清回 0——排在载体
	// 推的 CantMove=1 之后，客户端就成了「晕着却能走能招架」。受控还封着的位补推回去，等
	// 载体摘除时随它的属性行清掉。
	b := newFrameBuilder(v.pl)
	if block&hiteffect.BlockMove != 0 {
		b.prop("CantMove", entergen.ByteValue(1))
	}
	if block&hiteffect.BlockParry != 0 {
		b.prop("CantParry", entergen.Int32Value(1))
	}
	for _, frame := range b.frames {
		sink.playerPrivate(v.pl, frame, nil)
	}
}

func (s *Server) interruptNpc(sink *frameSink, f *npcFighter, pushed, cluster bool) {
	f.mu.Lock()
	if f.cast == nil {
		f.mu.Unlock()
		return
	}
	// 与 breakFlow 同款：出招对象清空、序号推进让余击落空。
	f.cast, f.castSeq = nil, f.castSeq+1
	if pushed {
		f.ctrlState = ""
	}
	f.mu.Unlock()
	if pushed {
		sink.npcProp(f, "State", entergen.StringValue(""))
	}
	sink.npcProp(f, "CurSkillID", entergen.StringValue(""))
	sink.pubCustom(189, sink.npcValue(f))
	if !cluster {
		sink.pubCustom(24, sink.npcValue(f), entergen.CustomInt(56))
	}
}

// ---- 受控位移 ----

// knockDest 受控位移的终点：沿「攻击者 → 受击者」连线。
//
//	击退 / 击飞  缺省从受击者站的地方再挪 move.Dist 米（招式描述「击退 N 米」：站多远都退 N 米）；
//	            DistAbs 停在离攻击者 move.Dist 处（女号包 738.115 的震开：停在 5.5 米外）
//	拉近        朝着攻击者挪，停在离攻击者 move.Dist 处；已经贴进 move.Dist 的照挪 move.Dist
//	            米——穿过攻击者停到另一侧（女号包 798.851 离玩家 0.17 米、0.34 米的两个目标
//	            各挪了 0.50 米）。所以挪的距离是 max(move.Dist, 离攻击者距离 − move.Dist)
//
// 贴身（离攻击者不到 5 厘米）无法定向：运动方向取攻击者朝向，拉近时就是拉到身前。
// 返回终点与运动方向（单位向量；原朝向原样带出来）：记录里的朝向是运动方向——击退 / 击飞
// 背朝攻击者，拉近朝着攻击者（女号包 737.174 拉进的五个目标、738.264 震开的五个目标，
// 起点连终点的方向与记录朝向逐一吻合），由 knockNPC / knockPlayer 用它算。
func knockDest(from, at [4]float64, move hiteffect.Move) (to [4]float64, mx, mz float64) {
	dx, dz := at[0]-from[0], at[2]-from[2]
	gap := math.Hypot(dx, dz)
	far := gap > 0.05
	if far {
		mx, mz = dx/gap, dz/gap
	} else {
		// 贴身无法定向：沿攻击者朝向。
		mx, mz = math.Sin(from[3]), math.Cos(from[3])
	}
	to = at
	switch {
	case move.Kind == hiteffect.MovePull:
		if far {
			mx, mz = -mx, -mz
		}
		travel := math.Max(move.Dist, gap-move.Dist)
		to[0], to[2] = at[0]+mx*travel, at[2]+mz*travel
	case move.DistAbs:
		to[0], to[2] = from[0]+mx*move.Dist, from[2]+mz*move.Dist
	default:
		to[0], to[2] = at[0]+mx*move.Dist, at[2]+mz*move.Dist
	}
	return to, mx, mz
}

// 停止记录对的两个标志：第一条 0xa、第二条 0x600（女号包 758.248 的 350001e8、738.481 的
// 四对；闪击落位的回显同一形）。
const (
	stopFlagNormalized = uint32(flashEchoFlagNormalized)
	stopFlagRaw        = uint32(flashEchoFlagRaw)
	// stopFlagLaunch 击飞落地三条的第三条：受击者落地是同帧三条 0xa / 0x600 / 0x700（官服群战包六处
	// 记录齐全的落地，如 819.675 击飞 → 820.122 落地、1644.109 → 1644.720；knockLandingEntries）。
	stopFlagLaunch = uint32(0x700)
)

// stopRecords NPC 受控位移落定的停止记录（0x21 单帧）：停止记录对——两条同在落定的位置、朝向都折到
// [0, 2π)（女号包 738.481 的 350001de 上报 −1.395、两条都是 4.89），跳起速度 / 重力取这个 NPC 此刻位移
// 的参数，标志 0xa / 0x600（第一条取种类表的 StopFlags，没写按 0xa）。位移形态不看：击飞形态的记录之后
// 也是这一对（女号包 758.474 震开 → 759.047 上报 → 759.132，7.8 / 30.4）。落地三条（knockLandingEntries）
// 只有真人受击者的样本（群战包），发给真人 / 机器人（knockStopRecord）——2026-12-14 订正 v1.7「NPC 吃
// 击飞落定也发三条」：官服对 NPC 没有这样发过。
func stopRecords(f *npcFighter, at [4]float64, move knockMoveParams) []byte {
	folded := at
	folded[3] = float64(normalizeOrient(float32(at[3])))
	return entergen.ServerAllDestFrame([]entergen.AllDestEntry{
		allDestRecord(f, folded, 0, 0, move.motion2, move.motion3, stopFlagOf(move)),
		allDestRecord(f, folded, 0, 0, move.motion2, move.motion3, stopFlagRaw)})
}

// knockFrames NPC 受控位移帧的值表（各一帧，消息号 24）：c56 → [怪, 78, 攻击者, "", "", N, 1e8]
// （带叠加计数 N；官服女号包的震开。官服的击飞函数 PlayHitOut 不分受击者类型，都走这一形）。
func knockFrames(victim, attacker entergen.CustomValue, count int) [][]entergen.CustomValue {
	return [][]entergen.CustomValue{{victim, entergen.CustomInt(56)},
		{victim, entergen.CustomInt(78), attacker, entergen.CustomString(""),
			entergen.CustomString(""), entergen.CustomInt(int32(count)), entergen.CustomFloat32(knockSpeedMark)}}
}

// knockPlayerFrames 真人 / 机器人受击者的位移帧（各一帧），按种类表的 PlayerEvent 分：
//
//	79（击退 / 拉近）c56 → [受击者, 79, 攻击者, 动作]（官服群战包 289 条：hurt_f_1_l | 空；拉近
//	                    CS_by_xhmdl04 打真人是动作空，1021.081）
//	其余（击飞）      c56 → [受击者, 78, 攻击者, 动作, "", N, 1e8]（官服群战包 378 条：空 = 客户端
//	                    缺省 hurtout → hurtouting，另有 hurtout1 / hurtout2）
func knockPlayerFrames(victim, attacker entergen.CustomValue, move hiteffect.Move, count int) [][]entergen.CustomValue {
	if move.PlayerEvent != 0 {
		return [][]entergen.CustomValue{{victim, entergen.CustomInt(56)},
			{victim, entergen.CustomInt(int32(move.PlayerEvent)), attacker, entergen.CustomString(move.Action)}}
	}
	return [][]entergen.CustomValue{{victim, entergen.CustomInt(56)},
		{victim, entergen.CustomInt(78), attacker, entergen.CustomString(move.Action),
			entergen.CustomString(""), entergen.CustomInt(int32(count)), entergen.CustomFloat32(knockSpeedMark)}}
}

// knockVictim 受控位移，帧按受击者分通道（种类表 Move 的通道两列）。
//
//	NPC   c56 → c78 → 位移记录，位移由客户端演、演完上报落点（knockAdopted 收下、回停止记录对），一直
//	      没上报的到点落终点、发一条停止记录（knockSettle）。位移形态不改变这两样
//	玩家  c56 → c78 | c79 给本人与对端；击飞通道（c78）照发位移记录（官服：真人的记录与 c78 同刻）。
//	      机器人没有客户端替它演，到点直接落终点、发停止记录（击飞是落地三条，其余一条）；真人的落点
//	      靠它自己的上报，到点还没上报过才按服务端算的终点补一份停止记录（knockPlayerSettle）；
//	      c79 通道的真人（NoRecord）位移由受击者客户端自驱后上报，服务端不替它走
func (s *Server) knockVictim(sink *frameSink, v *controlVictim, from [4]float64, attacker entergen.CustomValue, move hiteffect.Move) {
	if v.npc != nil {
		s.knockNPC(sink, v.npc, from, attacker, move)
		return
	}
	s.knockPlayer(sink, v.pl, from, attacker, move)
}

// knockMoveParams 一段受控位移的运动参数（npcFighter.knockMove）：落定时回停止记录沿用。
type knockMoveParams struct {
	motion2, motion3 float32
	stop             uint32  // 停止记录第一条的标志（种类表的 StopFlags；0 = 按 0xa）
	dir              float64 // 飞行朝向：位移记录里写的那个（带抛起的击飞折到 [0, 2π)，knockFlightOrient）
	land             bool    // 击飞（位移形态 launch）：真人 / 机器人受击者到点发落地三条（knockStopRecord）；NPC 不看它
}

// stopParams 这一段位移的运动参数：跳起速度 / 重力取位移记录的，标志取种类表的 StopFlags
// （758.248 的停止记录对与 757.405 的移动记录是同一组 4 / 8；759.132 与 758.474 是 7.8 / 30.4）。
// 落地三条跟着位移形态走、只发给真人 / 机器人：击飞（launch）才是它——不看通道（任务技能的拉进 /
// 震开走 c78 通道，NPC 落定是停止记录对）。
func stopParams(move hiteffect.Move, dir float64) knockMoveParams {
	return knockMoveParams{motion2: move.Motion2, motion3: move.Motion3, stop: move.StopFlags, dir: dir,
		land: move.Kind == hiteffect.MoveLaunch}
}

// knockFlightOrient 击飞位移记录里的朝向（飞行朝向）；落定后的朝向是它加 π（knockLandedOrient）。
//
//	带抛起的（跳起速度不为 0）  运动方向折到 [0, 2π)。官服群战包 32 条击飞记录里带抛起、又有起跳前位置的 14 条，
//	                            起点连终点的方向与记录朝向逐一吻合（误差 ≤ 0.03 弧度），朝向全在 [0, 2π)（如 6.02、5.93）
//	不抛起的（跳起速度 0）      受击者原来的朝向。官服这一族（重力 15、速度 0、终点离起点 0～10 米、转向 2π，群战包
//	                            10 条）的记录朝向就是受击者当时的朝向：761.196 受击者朝向 1.36、记录 1.36（运动方向
//	                            1.77）；819.675 受击者朝向 2.61、记录 2.61
//
// 2026-12-14 复审订正：v1.6 把带抛起的记录朝向定成了运动方向 + π（照效果表的 FaceType=0 翻转），与抓包相反
// ——FaceType 的 + π 只进发给受击者客户端的自定义，不进位移记录。其余位移形态（击退 / 拉近）的记录朝向是
// 运动方向的原值（女号包 737.174 拉进、738.264 震开的记录逐一吻合），不走这里。
func knockFlightOrient(dir, facing float64, popUp bool) float64 {
	if !popUp {
		return facing
	}
	return float64(normalizeOrient(float32(dir)))
}

// knockLandedOrient 击飞落定后的朝向：飞行朝向 + π 折到 [0, 2π)。落地三条里 0xa（停下）的朝向就是它——
// 受击者面朝攻击者、背朝飞行方向被击飞，落地后面朝攻击者（群战包 1644.109 → 1644.720：飞行 0.00、落地 0xa
// 是 3.14，1.2 秒后起身的 0x700 也是 −3.14）。NPC 受击者也是它：女号包 738.115 震开的五个怪，客户端上报
// 的落地朝向逐一等于各自记录朝向减 π（3.89 → 0.75、2.01 → −1.14、4.89 → 1.75）。
func knockLandedOrient(dir float64) float64 {
	return float64(normalizeOrient(float32(dir) + math.Pi))
}

// knockLandingEntries 击飞落地的三条记录（同帧）：标志 0xa / 0x600 / 0x700（第一条取种类表的 StopFlags），
// 速度 0，跳起速度 / 重力同飞行记录，都在落点。飞行朝向 d（位移记录里的朝向）折到 [0, 2π)：0xa 的朝向是
// d + π 折回 [0, 2π)，0x600 是 d − π 的原值（可以是负的），0x700 是 d。官服群战包六处记录齐全的落地：
//
//	飞行 4.68 → 1.54 /  1.54 / 4.68        飞行 2.61 → 5.75 / −0.53 / 2.61
//	飞行 5.93 → 2.77 /  2.77 / 5.91        飞行 0.00 → 3.14 / −3.14 / 0.00
//	飞行 6.04 → 2.89 /  2.89 / 6.04        飞行 0.47 → 3.62 / −2.67 / 0.47
//
// 0x700 的朝向与击飞记录的朝向相同，哪怕受击者没飞到记录的终点（1113.618 击飞朝向 2.12、终点外 5 米，
// 实际飞了 3.30 米，落地的 0x700 仍是 2.12）。
func knockLandingEntries(id wireIdent, at [4]float64, stop knockMoveParams) []entergen.AllDestEntry {
	d := float64(normalizeOrient(float32(stop.dir)))
	back, raw := at, at
	at[3] = d
	back[3] = knockLandedOrient(d)
	raw[3] = d - math.Pi
	return []entergen.AllDestEntry{
		knockEntry(id, back, stop.motion2, stop.motion3, stopFlagOf(stop)),
		knockEntry(id, raw, stop.motion2, stop.motion3, stopFlagRaw),
		knockEntry(id, at, stop.motion2, stop.motion3, stopFlagLaunch)}
}

// knockMS 这一段位移的服务端落定时刻（位移记录之后多久）：种类 / 效果行的 MoveMS。带抛起的（跳起
// 速度、重力都不为 0——击飞、击退、拉近的记录都是）落定不早于滞空时间（2 × 跳起速度 ÷ 重力）加
// knockLandGrace——受击者落地那一刻才有落点可认。缺省 15 / 30 滞空 1000 毫秒、MoveMS 1200，不受影响。
//
// 2026-12-15 订正：v1.7 起这个下限只给了击飞形态，拉进 / 击退的记录同样带 4 / 8（滞空 1000 毫秒）却按
// MoveMS 850 / 500 毫秒落定——按记录里的 4 / 8 算弧线还在半空（850 毫秒时离地约 0.5 米、500 毫秒正在最高点）
// 就被停止记录按到地上。官服拉进之后到第 3 拍震飞记录之间没有落地记录（群战包 1678.954 打真人：记录 +0.075 秒、第 3 拍
// +0.992 秒、震飞记录 +1.120 秒；女号包打 NPC 的落地记录只跟客户端上报走），所以开太极第 3 拍落在
// 落地那一刻、把拉进的落定顶掉（knockPlayerSettle 的 superseded / knockSettle 的代次）。
func knockMS(move hiteffect.Move) time.Duration {
	ms := time.Duration(move.MS) * time.Millisecond
	if move.Motion2 > 0 && move.Motion3 > 0 {
		if air := time.Duration(math.Ceil(2000*float64(move.Motion2)/float64(move.Motion3)))*time.Millisecond + knockLandGrace; air > ms {
			ms = air
		}
	}
	return ms
}

// knockLandGrace 击飞落地后到服务端落定的余量（knockMS）。官服群战包里落地三条晚于击飞记录 0.45～1.35 秒，
// 滞空 0.5～1.14 秒。
var knockLandGrace = rule.Duration("Control", "LandGrace", "MS", 200*time.Millisecond, "击飞落地后到服务端落定的余量")

// knockSpeed 位移记录的速度位：种类 / 效果行写了 Speed 取它；没写（0）按官服 2014 版击飞函数的算法推导
// ——受击者恰好在落地那一刻飞到终点：速度 = 距离 ÷ 滞空时间，滞空时间 = 2 × 跳起速度 ÷ 重力（FsGame.dll
// 的 PlayHitOut 调内核 Jump 时移动速度 = KnockFlyDistance ÷ (2 × KnockFlySpeed ÷ |GravityParam|)）。
//
// 现在的官服不是这样填的（2026-12-14 复审订正，早先写「群战包对得上」是错的）：群战包里击飞记录的终点
// 多数在起点外 5 米，速度却各不相同（0～12），量出来的落点是速度 × 滞空——5.5 × 0.6 = 3.30 米、1 × 0.53 =
// 0.53 米（起点可靠的两处），速度 0 的是原地抛起。也就是记录里的终点只是方向标，客户端实际水平位移 =
// 速度 × 滞空、不超过到终点的距离。按这个式子推导恰好让受击者飞满 Dist（本服的距离与速度自洽）；
// 行里另写了 Speed 与 Dist 的，按客户端的规则飞的是两者的小者。没有跳起速度的距离为 0 时速度是 0。
func knockSpeed(move hiteffect.Move, travel float64) float32 {
	if move.Speed != 0 {
		return move.Speed
	}
	if move.Motion2 <= 0 || move.Motion3 <= 0 {
		return 0
	}
	return float32(travel / (2 * float64(move.Motion2) / float64(move.Motion3)))
}

// knockRotate 位移记录的转向位：种类 / 效果行写了 Rotate 取它（弧度）；没写转一周 −2π。官服两种都有，
// 按招走：任务技能「开太极」的拉进记录是 −2π（女号包 737.174、757.405、782.369），第 3 拍击飞形态的
// 震开记录是 +2π（758.474）；群战包 32 条击飞记录 +2π 22 条、−2π 10 条。受击者顺着记录朝向头朝前飞、
// 转一周背着地（拉进头朝玩家、震开头朝外，落地后朝向是飞行朝向加 π），转向的正负决定转的方向。
func knockRotate(move hiteffect.Move) float32 {
	if move.Rotate != 0 {
		return move.Rotate
	}
	return float32(-2 * math.Pi)
}

// 认客户端上报的范围：落点离起点不超过这一段的长度再加 3 米（至少 6 米）；一段位移开始
// 后到到点再加 1.5 秒之内到的头一次上报才算它的落点（女号包：拉进记录后 0.77～1.03 秒到、
// 震开记录后 0.53～0.68 秒到）。
var (
	knockAdoptSlack = rule.Float("Control", "AdoptSlack", "Value", 3.0, "受控位移认客户端上报落点的余量：本段长度再加 3 米")
	knockAdoptMin   = rule.Float("Control", "AdoptMin", "Value", 6.0, "受控位移认客户端上报落点的最小范围（米）")
	knockAdoptGrace = rule.Duration("Control", "AdoptGrace", "MS", 1500*time.Millisecond, "受控位移到点后再等多久，其内的头一次上报才算落点")
)

func (s *Server) knockNPC(sink *frameSink, f *npcFighter, from [4]float64, attacker entergen.CustomValue, move hiteffect.Move) {
	f.mu.Lock()
	// knockbacks 自出生以来被击退的累计次数（c78 的 N；女号包 35000160 两次施放四拍为 1~4，
	// 重生归零）；knockSeq 位移代次（到点回调防串）。
	f.knockbacks++
	count, seq := f.knockbacks, f.knockSeq+1
	f.knockSeq = seq
	start := f.pos
	if f.knockPending {
		// 上一段还在途（没认过落点、也没到点）又挨了一段：从它的终点算起——官服按这个
		// 算（女号包 738.115 / 783.466 的震开：五个目标的方向都是「玩家 → 拉进终点」）。
		start = f.knockTo
	}
	f.mu.Unlock()
	ms := knockMS(move)
	to, mx, mz := knockDest(from, start, move)
	// 服务端落终点时的朝向与位移记录里的朝向：其余位移形态都是运动方向；击飞是飞行朝向与它加 π
	// （knockFlightOrient）。
	dir := math.Atan2(mx, mz)
	to[3] = dir
	if move.Kind == hiteffect.MoveLaunch {
		dir = knockFlightOrient(dir, start[3], move.Motion2 != 0)
		to[3] = knockLandedOrient(dir)
	}
	travel := math.Hypot(to[0]-start[0], to[2]-start[2])
	params := stopParams(move, dir)
	f.mu.Lock()
	// 这一段位移由客户端演、演完上报落点（knockAdopted）：到点之前（含到点后一小段）到的
	// 头一次上报才算；一直没等到上报才由定时到点落服务端算的终点。
	f.knockFrom, f.knockRange = start, max(knockAdoptMin, travel+knockAdoptSlack)
	f.knockMove = params
	f.knockOpen = combatNow().Add(ms + knockAdoptGrace)
	f.knockAdopted, f.knockPending, f.knockTo = false, true, to
	f.mu.Unlock()
	for _, values := range knockFrames(sink.npcValue(f), attacker, count) {
		sink.pubCustom(24, values...)
	}
	// 位移记录写终点与飞行朝向（女号包 737.174 / 738.264：拉进的终点在施法者身边、震开的在 5 米外）。在途
	// 服务端位置不动。转向取种类 / 效果行的 Rotate，没写 −2π（knockRotate）。
	at := to
	at[3] = dir
	sink.pub(entergen.ServerAllDestFrame([]entergen.AllDestEntry{
		allDestRecord(f, at, knockSpeed(move, travel), knockRotate(move), move.Motion2, move.Motion3, move.MoveFlags)}), nil)
	s.after(ms, func() { s.knockSettle(f, to, seq, params) })
}

// settleRecord 受控位移到点（客户端一直没上报落点）的那一条停止记录：标志 0，位置、朝向、跳起速度 / 重力
// 都与移动记录相同（女号包 738.045 的 350000fc 与 737.174 它自己的拉进记录只差速度、转向、标志三个字段；
// 这时 to 的朝向就是记录朝向）。击飞形态的 to 是落定后的朝向（飞行朝向加 π）。
func settleRecord(f *npcFighter, to [4]float64, move knockMoveParams) []byte {
	return entergen.ServerAllDestFrame([]entergen.AllDestEntry{
		allDestRecord(f, to, 0, 0, move.motion2, move.motion3, 0)})
}

// knockSettle 受控位移到点（knockMS 之后客户端一直没上报落点）：服务端位置落到终点，发停止记录
// （settleRecord 那一条。同一个形也收服务端自己演的位移，751.753 的 350001e3 / 35000160）。期间死过 /
// 又被位移过（代次不符）就不落；客户端上报过落点的以它的为准（上报时已经回过停止记录对）。
// 决策循环在途时停着（combatnpc.go npcThink 看 knockPending），这里落定了把它接回。
func (s *Server) knockSettle(f *npcFighter, to [4]float64, seq int, move knockMoveParams) {
	f.mu.Lock()
	if f.dead || f.knockSeq != seq || f.knockAdopted {
		f.mu.Unlock()
		return
	}
	f.pos, f.knockPending = to, false
	resume := f.logic == logicFighting && !npcControlledLocked(f) // 决策循环在途时停着（combatnpc.go npcThink）
	f.mu.Unlock()
	s.npcBroadcast(f, settleRecord(f, to, move))
	if resume {
		s.npcReact(f)
	}
}

// knockAdopted 客户端上报受控位移里这个 NPC 的落点（C2S m914 带对象句柄，
// skillflash.go handleZhaoshiEnd）：官服收下并回停止记录对（女号包 758.179 上报 → 758.248
// 回 350001e8；击飞形态的记录之后也是一对：758.474 震开 → 759.047 上报 → 759.132 回
// 35000160；到 800 秒为止五次施放里每段位移之后的头一次上报各回一对）。只认这个 NPC
// 正被服务端位移、落点离起点不远的那一段；一段位移只认头一次上报——它之后的上报不回
// （738.115 震开之后 738.190 / 738.264 到的拉进落点各回了一对，738.790 / 738.878 到的震开
// 落点没有回）。认过之后到点不再落服务端算的终点。返回是不是认了。
func (s *Server) knockAdopted(f *npcFighter, pos [4]float64) bool {
	f.mu.Lock()
	if f.dead || f.knockAdopted || f.knockOpen.IsZero() || combatNow().After(f.knockOpen) ||
		math.Hypot(pos[0]-f.knockFrom[0], pos[2]-f.knockFrom[2]) > f.knockRange {
		f.mu.Unlock()
		return false
	}
	f.pos, f.knockAdopted, f.knockPending = pos, true, false
	move := f.knockMove
	resume := f.logic == logicFighting && !npcControlledLocked(f) // 决策循环在途时停着（combatnpc.go npcThink）
	f.mu.Unlock()
	s.npcBroadcast(f, stopRecords(f, pos, move))
	if resume {
		s.npcReact(f)
	}
	return true
}

// objectIsPlayer m914 带的对象句柄（对象号 + 归属各 4 字节）是不是这个玩家自己。
func objectIsPlayer(pl *Player, handle entergen.CustomInboundValue) bool {
	return binary.LittleEndian.Uint32(handle.Raw[:4]) == pl.wireIdent().orFixed().objectID
}

// handleObjectPosition 客户端上报的「别的对象」的落点（C2S m914 带对象句柄）：只认受控
// 位移里的 NPC（knockAdopted）。句柄对不上它所在场景里任何一个在打的 NPC、或者那个 NPC
// 没在位移的，不动任何位置。
func (s *Server) handleObjectPosition(pl *Player, pos [4]float64, handle entergen.CustomInboundValue) {
	objectID, ownerID := binary.LittleEndian.Uint32(handle.Raw[:4]), binary.LittleEndian.Uint32(handle.Raw[4:])
	pl.npcMu.Lock()
	scene := pl.npcScene
	pl.npcMu.Unlock()
	if scene == "" || objectID == 0 {
		return
	}
	f := s.existingFighter(scene, objectID)
	if f == nil || f.spawn.OwnerID != ownerID {
		return
	}
	s.knockAdopted(f, pos)
}

func (s *Server) knockPlayer(sink *frameSink, victim *Player, from [4]float64, attacker entergen.CustomValue, move hiteffect.Move) {
	vst := &victim.combat
	ms := knockMS(move)
	vst.mu.Lock()
	s.ensureLiveLocked(vst, victim)
	vst.live.knocks++
	count := vst.live.knocks
	// 上一段还在途（没到点）又挨了一段：受击者从那一段开始一直没上报过的话，从上一段的终点算起（与 NPC
	// 同，knockNPC）；上报过的从它报的位置算。
	start, origin := victim.roleState.Position, victim.roleState.Position
	if vst.live.knockPending && start == vst.live.knockFrom {
		start = vst.live.knockTo
	}
	// 受控位移窗口（playerRooted）：窗口里带位移的受控不封行走——位移由受击者客户端演、落点靠它的行走
	// 上报。机器人没有客户端替它演，不吃这个窗口，到点直接落终点。
	vst.live.moveUntil = combatNow().Add(ms + knockMoveGrace)
	vst.mu.Unlock()
	for _, values := range knockPlayerFrames(playerValue(victim), attacker, move, count) {
		sink.victimCustom(victim, 24, values...)
	}
	if victim.bot == nil && move.NoRecord {
		// c79 通道的真人受击者（官服：击退 / 拉近的玩家线路只有 c56 → c79，同刻没有位移记录，位置只经
		// 0x2C 批同步）：位移由受击者客户端演，落点靠它的行走上报——服务端不替它走，不发位移记录，
		// 到点也没有停止记录。前一段在途的到点回调已被这一记作废（位移代次变了），在途标记一并清掉——
		// 不然受击者一直没动时，下一段位移会从那段没人收尾的旧终点算起。
		vst.mu.Lock()
		vst.live.knockPending = false
		vst.mu.Unlock()
		return
	}
	to, mx, mz := knockDest(from, start, move)
	// 服务端落终点时的朝向与位移记录里的朝向：其余位移形态都是运动方向；击飞是飞行朝向与它加 π
	// （knockFlightOrient）。
	dir := math.Atan2(mx, mz)
	to[3] = dir
	if move.Kind == hiteffect.MoveLaunch {
		dir = knockFlightOrient(dir, start[3], move.Motion2 != 0)
		to[3] = knockLandedOrient(dir)
	}
	params := stopParams(move, dir)
	vst.mu.Lock()
	vst.live.knockFrom, vst.live.knockTo, vst.live.knockPending = origin, to, true
	vst.mu.Unlock()
	// 位移记录写终点与飞行朝向：击飞通道真人与官服同形（记录与 c78 同刻），机器人受击者与 NPC 同形。
	// 受击者客户端照它自驱。帧走 victimFrame：受击者是机器人时不经它的出口再转一遍（受众会收到双份）。
	at := to
	at[3] = dir
	sink.victimFrame(victim, knockRecord(victim.wireIdent().orFixed(), at,
		knockSpeed(move, math.Hypot(to[0]-start[0], to[2]-start[2])), knockRotate(move), move.Motion2, move.Motion3, move.MoveFlags), nil)
	s.after(ms, func() { s.knockPlayerSettle(victim, to, origin, count, params) })
}

// knockPlayerSettle 玩家受控位移到位（knockMS）。机器人没有客户端替它走：位置直接落终点，发停止记录
// （knockStopRecord；击飞是落地三条）。真人到这一刻从这一串位移开始还没上报过，才认终点、发停止记录
// ——兜它的客户端没照记录演；上报过的以它的为准、不补：落地记录由它自己的上报回显 / 转发（官服群战包里
// 受击者的落地三条都晚于击飞记录 0.45～1.35 秒），服务端再按估算的终点发一份会和它实际落的地方对不上
// （官服实测离记录终点 0.04～4.47 米）。
//
// 停止记录走 victimFrame：机器人受击者的帧汇发不到它的对端（它的出口只转自定义消息），
// 原先发出去就没了——旁观的人看到它飞出去、没有落定（2026-12-13 真机）。
func (s *Server) knockPlayerSettle(victim *Player, to, origin [4]float64, count int, stop knockMoveParams) {
	vst := &victim.combat
	vst.mu.Lock()
	superseded := vst.live.knocks != count // 又被位移过：那一次的到位回调负责
	if !superseded {
		vst.live.knockPending = false
	}
	vst.mu.Unlock()
	if superseded || victim.State != PlOnline {
		return
	}
	if victim.bot == nil && victim.roleState.Position != origin {
		return
	}
	victim.roleState.Position = to
	sink := s.sinkFor(victim)
	sink.victimFrame(victim, knockStopRecord(victim.wireIdent().orFixed(), to, stop), nil)
	sink.flush()
}

// knockStopRecord 玩家 / 机器人受控位移到点的停止记录（entergen.ServerAllDestFrame）。to 是服务端算的终点
// （击飞的朝向是落定后的朝向，其余是运动方向），stop.dir 是飞行朝向（位移记录里写的那个）。
//
// 击飞（knockMoveParams.land）发落地三条（knockLandingEntries）：同帧三条，速度 0，跳起速度 / 重力与飞行
// 记录相同，都在落点。其余（c79 通道）发一条，标志 0xa（种类表的 StopFlags），朝向折到 [0, 2π)（官服
// 玩家自己的停止记录对第一条恒如此：764.992 的 3.73、第二条才是原值 −2.55）。c79 通道到点的帧没有官服样本。
func knockStopRecord(id wireIdent, to [4]float64, stop knockMoveParams) []byte {
	if stop.land {
		return entergen.ServerAllDestFrame(knockLandingEntries(id, to, stop))
	}
	settled := to
	settled[3] = float64(normalizeOrient(float32(to[3])))
	return knockRecord(id, settled, 0, 0, stop.motion2, stop.motion3, stopFlagOf(stop))
}

// knockEntry 玩家的停止记录（速度 0）。
func knockEntry(id wireIdent, at [4]float64, motion2, motion3 float32, flags uint32) entergen.AllDestEntry {
	return entergen.AllDestEntry{ObjectID: id.objectID, OwnerID: id.ownerID,
		DestX: float32(at[0]), DestY: float32(at[1]), DestZ: float32(at[2]), DestOrient: float32(at[3]),
		Motion2: motion2, Motion3: motion3, MoveFlags: flags}
}

// stopFlagOf 停止记录第一条的标志（没写按 0xa）。
func stopFlagOf(stop knockMoveParams) uint32 {
	if stop.stop == 0 {
		return stopFlagNormalized
	}
	return stop.stop
}

// knockRecord 玩家的 AllDest 记录（entergen.ServerAllDestFrame 的单条）。
func knockRecord(id wireIdent, at [4]float64, speed, rotate, motion2, motion3 float32, flags uint32) []byte {
	return entergen.ServerAllDestFrame([]entergen.AllDestEntry{{
		ObjectID: id.objectID, OwnerID: id.ownerID,
		DestX: float32(at[0]), DestY: float32(at[1]), DestZ: float32(at[2]), DestOrient: float32(at[3]),
		Speed: speed, Rotate: rotate, Motion2: motion2, Motion3: motion3, MoveFlags: flags}})
}

// allDestRecord NPC 的 AllDest 记录（entergen.ServerAllDestFrame 的单条）。
func allDestRecord(f *npcFighter, at [4]float64, speed, rotate, motion2, motion3 float32, flags uint32) entergen.AllDestEntry {
	return entergen.AllDestEntry{ObjectID: f.spawn.ObjectID, OwnerID: f.spawn.OwnerID,
		DestX: float32(at[0]), DestY: float32(at[1]), DestZ: float32(at[2]), DestOrient: float32(at[3]),
		Speed: speed, Rotate: rotate, Motion2: motion2, Motion3: motion3, MoveFlags: flags}
}

// ---- 受控结束 ----

// controlEnded 一项受控载体被摘之后（摘除簇已入汇 / 已发）：State 复位、NPC 接回决策
// 循环。sink 为 nil 时另起直发（到期 / 脚本摘除）。
func (s *Server) controlEnded(sink *frameSink, target script.Handle, removed combatBuff) {
	if removed.ctrl == nil {
		return
	}
	own := sink == nil
	if own {
		sink = &frameSink{s: s}
		if target.Kind == script.KindPlayer {
			if pl := s.playerByKey(target.ID); pl != nil {
				sink = s.sinkFor(pl)
			}
		} else if f := s.fighterByHandle(target.ID); f != nil {
			sink.subject(f)
		}
	}
	s.controlEndedInto(sink, target, removed.ctrl)
	if own {
		sink.flush()
	}
}

// controlEndedInto 见 controlEnded；帧进调用方给的汇（紧跟在摘除簇之后）。
func (s *Server) controlEndedInto(sink *frameSink, target script.Handle, tag *controlTag) {
	// 还在身的受控里最后一个带 State 的（到点清过的不算），决定现在该显示什么（空 = 复位）。
	want := ""
	s.withBuffs(target, func(list *[]combatBuff) {
		for i := range *list {
			if other := (*list)[i].ctrl; other != nil && other.state != "" && !other.lapsed {
				want = other.state
			}
		}
	})
	if target.Kind == script.KindPlayer {
		pl := s.playerByKey(target.ID)
		if pl == nil {
			return
		}
		st := &pl.combat
		st.mu.Lock()
		s.ensureLiveLocked(st, pl)
		shown, down := st.live.ctrlState, st.live.down != 0
		st.live.ctrlState = want
		st.mu.Unlock()
		if pl.bot != nil {
			s.botMirrorStateInto(sink, pl) // 机器人的 State 只到得了属性镜像（见 showState）
			return
		}
		// 倒地的人 State 归倒地流程（重伤 hurt_spitout → 起身清空），这里只对账。
		if !down && shown != want {
			sink.playerProp(pl, "State", entergen.StringValue(want))
		}
		return
	}
	f := s.fighterByHandle(target.ID)
	if f == nil {
		return
	}
	f.mu.Lock()
	shown, moving := f.ctrlState, f.moving
	// 被摘的是让它停手的受控、身上已没有别的：决策循环从这里接上（原先只在「打断时它
	// 正在出招」才接，站着挨了硬直的 NPC 硬直完了就再也不动）。
	free := !npcControlledLocked(f)
	resume := tag.block&npcHeldBlock != 0 && free && !f.dead && f.logic == logicFighting && f.cast == nil
	f.ctrlState = want
	f.mu.Unlock()
	if want == "" && moving && free {
		// 受控前在追击（State=run）：停手的受控都没了才复位成跑——还留着不推 State 的
		// （击晕完了定身还在），它仍旧站着。
		want = enterRUN
	}
	if shown != want {
		sink.npcProp(f, "State", entergen.StringValue(want))
	}
	if resume {
		s.npcReact(f)
	}
}

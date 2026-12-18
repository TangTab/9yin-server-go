package fssoloworld

// pvp.go 玩家对玩家：攻击门、玩家目标、命中链、重伤 / 休克、正当防卫、脱战（2026-12-09）。
// 官服帧依据 资料\队伍.pcapng 两条线逐帧定版（7073＝先动手的 A 羿楚楚 030358a6/00cbbc4d、
// 7072＝还手的 B 徐傠囃辭睼 03077e6e/00cc1128；进度 §129）。此前命中链只认 NPC
// （resolveSkillTarget / skillTargets 都查 NPC 目录），m211 点玩家没有任何应答。
//
// 攻击门   和平模式点玩家放单体技 → 清扫帧 → m1 [2,"8550"] → m1 [2,"9084"]，没有受理帧
//          （A 线 2513.293 / 2513.451）；范围技照放，过不了门的玩家目标不进结算（范围技在
//          和平模式下照放这一条没有样本）。江湖模式放行；正当防卫放行（B 全程和平，A 最后一次
//          动手 86s / 102s 之后 B 的两击都受理，文案走「正当防卫下」）。休克的人可以点：受理簇
//          照发、没有 m205 也没有命中帧（B 线 3153.199 / 3155.350 / 3157.500 三次）。
// 一击的帧序（两条线对出来的全局序；〔私〕只进本人线路）：
//
//	受击方关系行加 / 刷新〔私〕 → 受击方 LogicState=1 → 攻方关系行加 / 刷新〔私〕 →
//	攻方 LogicState=1 → 受击方还击关系表加 / 刷新〔私〕（对方是正当防卫就不记）→
//	闪避   攻方 FP+2 → m24[受击者,7,1,攻方,技能,受击者名,攻方名,102]
//	招架   m24[受击者,8,1,攻方,技能,受击者名,攻方名] → 受击者 SP+2 / 招架耐力 −5 / FP+2 / 血
//	       → m24[受击者,17,穿透后伤害,0,伤害系,技能,逻辑类,受击者名,攻方名,暴击] → 连击
//	命中   [m24 12 破架提示] → 攻方战意 / 怒 → 受击者血 → m24 17 →
//	       [受击者淤血线〔私〕] → m18 → [m24 10 连击〔私〕] →
//	       [破架：挂 buf_CantParry → 摘 BuffInParry → 松架簇，都只给受击者] → [m24 40 特效]
//	其后   m205[攻方,技能,目标…]（玩家排在 NPC 前面）；生存值另以 0x2D 给对端（peermirror.go）
//
// 得失    打人命中（对方没格挡）怒 +2，进攻方、正当防卫同值；战意只有进攻方 +3；目标闪避
//          FP+2；受击未招架 SP+1；招架 SP+2、FP+2、招架耐力 −5，攻方不得战意也不得怒、连击照记
//          （2911.494 第二击被招架后 m24[A,10,2]）。怒这四条是用户 2026-12-13 的裁决（进度
//          §173），与官服帧有两处不同：官服招架 SP+4、进攻方命中怒不动（A 线 2921.347 只有
//          FP=3；样本里正当防卫的一方同时是和平模式，两种读法分不开。§173 审查对过 A 线：
//          2911–2934 A 的怒气帧一帧没有、2934.912 脱战只推 FP=0，即这场怒气全程 0——不是
//          满怒不发；进攻方命中玩家的样本只有这一条）。
// 比值帧  HPRatio / HitHPRatio 只在比值跨档时发，HP / HitHP 每次变化都发（2916.118 跨档带
//          HPRatio，2918.842 / 2919.312 同档只发数值；hpRatioChange / hitRatioChange）。
// 淤血    HitHP＝回血上限：被玩家打中下移 ⌊实际掉的血 / 2⌋（6→3、9→4、4→2、2→1）；站立回血
//          回不到线上（战斗中照回）；脱战后淤血线随回血一起退；打坐无视线、把线抬到血量
//          （skill.go combatTick / sitcross.go）。
// 重伤    血打空：m24 17 → LogicState=121 → State="hurt_spitout" → m1 [2,30222|30220,目标名]
//          → m18 → m205；本人另收 CantAttack=1，淤血线＝上限一半（0x2D：HitHPRatio=50）。
//          3 秒后受击状态清空、怒气归零，人仍是重伤（B 线 3115.148 重伤 → 3118.219 State=""
//          → 3118.315 SP=0；injuryLingerEnd）。
// 休克    重伤后再中一招，没有 m24 17：m1 [2,30203|30207,目标名] → m24[攻方,15,1] →
//          [江湖阅历 / 戕屠值提示] → 攻方关系行删 → 攻方还击关系表里他的那一行删 →
//          m24[受击者,29,攻方,受击者名,攻方名] → LogicState=120 → m18 → m205；本人另收 Dead=1、
//          CantAttack=0、血 / 蓝 / 怒归零、淤血线 0，buff 清空（官服 3131.832 rec114 → rec115）。
//          休克的人再挨打什么都不发生（hurtPlayerLocked 兜底）。
// 脱战    最后一次活动 10s 关系行全删，再 2s 进警戒态（10.04s / 12.0～13.1s）；击杀后攻方 3s
//          进警戒态（combatcore.go playerCalm），倒着的人不进。
// 起身    gm relive（AI 玩家也可以）/ 机器人休克 30s 后自动：关系行删、血 / 淤血线 / 蓝回满、
//          Dead=0、CantAttack=0、State=""、LogicState=0、战意 / 怒归零；还击关系表留着
//          （起身后 120s 内还手仍是正当防卫）。
//
// 没有官服样本、按保守缺省做的（待裁决，进度 §129）：正当防卫时效（只观测到 ≥102s，取 120s）、
// 起身帧、受击方自己线路上的重伤 / 休克 帧（倒地那条线在 3058s 后没有内容）、还击关系表
// 是否随倒地清空（这里不清，倒地期间挨的不正当的打也照记）、新手保护目标的拒绝帧形（8551）、
// 和平模式下范围技照放、戕屠值 / 江湖阅历落账（官服另有 TotalGroupKarmaValue 两帧与
// GroupKarmaRec / KarmaExpRec / rec_acquaint 的格写，这里只发两条提示）、杀气、范围技人数
// 上限在玩家与 NPC 之间怎么分（先紧着玩家）与玩家之间超上限时先打谁（先近后远）、倒地的人
// 闪避（官服只有命中一种，这里重伤中必然命中）、红名、队友 / 好友保护、锁定技打玩家的闪避
// 附加帧与锁定 buff、破架技能不能越过招架判定（引擎照常判招架，只是挂 debuff 踢出格挡态）、
// 闪避判定帧 m24 7 的第二参（tjj07 五拍都是 1、2921.703 是 2 且攻方不得战意，单个样本没
// 解释，一律按 1 ＋ FP+2）、命中时官服发两帧 HP（2921.338：28266→28272、3012.088：848→849，
// 净掉血＝m24 17 的伤害，这里只发净值）、对端的 buff 槽（BufferInfo3–11 官服经 0x2D 可见，
// 这里没镜像；CantBeSkillLocked 两位官服在 0x2D，这里按 0x10 转）、m24 17 的第四参（官服
// 600，这里 0）、m24 12 的旁观者形、攻方命中簇里的经脉提示
// m1 [2,"8066"]（「战斗可以获得真气…」，经脉那一面的事，这里没发）。
//
// 看官服帧的坑：tmp/freshman/timeline.py 旧版把自定义值里的 float32（类型 4）当 int64 读，
// C2S m211 / m15 的坐标成了一个像指针的大整数——那不是目标，目标在值表末尾（类型 8 的
// 对象值，带的就是服务端对象键：A 点 B 的 tjj01 是 obj(03077e6e/00cc1128)）；要看原始字节
// 用 tmp/pvp/c2sraw.py。
import (
	"fmt"
	"math"
	"net"
	"sort"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/bufftrigger"
	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"

	"github.com/lizhanyin/9yin-server-go/internal/script"
)

// 系统提示与广播文案号（客户端 systeminfo.idres）。
const (
	pkTipPeace      = "8550"  // 和平攻击模式，不能攻击目标
	pkTipNoTarget   = "9084"  // 无法攻击该目标！
	pkTipProtected  = "8551"  // 目标处于保护阶段，不可参加战斗或活动.（帧形无样本，按 m1 [2, 码]）
	pkMsgInjury     = "30220" // 你将{@0:目标名}击为重伤
	pkMsgInjuryJust = "30222" // 正当防卫下，将{@0:目标名}击成重伤
	pkMsgDied       = "30207" // 你将{@0:目标名}攻克
	pkMsgDiedJust   = "30203" // 正当防卫下，将{@0:目标名}击成休克
	pkMsgKillExp    = "19638" // 您的江湖阅历值获得少量增加（击杀后 m1 [1, 码]）
	pkMsgKillKarma  = "90078" // 击杀事件 m1 [27, 码, 事件, 组]
	pkKarmaEvent    = "BaseEvent_1"
	pkKarmaGroup    = "group_karma_2"
)

const (
	// pkModeJianghu 江湖攻击模式（entergen.PKModeOf：1 和平 / 2 江湖）。
	pkModeJianghu byte = 2
	// pvpDodgeFlag m24 7 末位：玩家闪避是 102（NPC 闪避是 100）。
	pvpDodgeFlag = 102
	// pvpHurtSpitout 重伤的受击状态（State）。
	pvpHurtSpitout = "hurt_spitout"
)

var (
	// pvpJustifiedWindow 正当防卫时效：被打之后这么久以内还手不受攻击模式限制。官服只
	// 观测到 ≥86s（A 最后一次动手 → B 的两击 86s / 102s），没有到期的样本，取 120s。
	pvpJustifiedWindow = rule.Duration("pk", "JustifiedWindow", "MS", 120*time.Second, "正当防卫时效：被打之后这么久以内还手不受攻击模式限制")
	// playerPvPCalmDelay 玩家对手的关系行超时（官服 10.04s / 9.96s 删行）；NPC 对手仍是
	// playerCalmDelay（5s）。删行后照例再过 npcCalmDelay 进警戒态（12.0～13.1s）。
	playerPvPCalmDelay = rule.Duration("pk", "PlayerCalmDelay", "MS", 10*time.Second, "玩家对手的关系行超时（官服 10.04s / 9.96s 删行）；NPC 对手仍是 playerCalmDelay（5s）")
	// PvP 的战意得失（官服两条线逐帧）：进攻方命中 FP+3、目标闪避 FP+2（怒不动）。怒与
	// NPC 命中同值（combat.go）：打人命中 +2——官服只有正当防卫的一方命中 SP+2、进攻方
	// 怒不动，用户裁决进攻方同样 +2（进度 §173）。
	pvpAggressorFocus = rule.Int("pk", "AggressorFocus", "Value", 3, "PvP 中进攻方命中一次得的战意")
	pvpDodgeFocus     = rule.Int("pk", "DodgeFocus", "Value", 2, "PvP 中目标闪避一次得的战意")
	// parryPenetration 招架穿透比（与公式引擎 Lua settle 的 PARRY_FACTOR 同值）：多行伤害
	// 聚合路径（combathit.go rollHitOn）里后加的平加同样吃招架。
	parryPenetration = rule.Float("FightAttribute", "ParryPenetration", "Value", 0.10, "招架穿透比：多行伤害聚合路径里后加的平加同样吃招架")
	// pvpInjuryLinger 重伤之后受击状态保留多久：官服 3115.148 击成重伤 → 3118.219 State
	// 清空、3118.315 怒气归零，人仍是重伤（LogicState=121）。
	pvpInjuryLinger = rule.Duration("pk", "InjuryLinger", "MS", 3*time.Second, "重伤之后受击状态保留多久：官服 3115.148 击成重伤 → 3118.219 State 清空、3118.315 怒气归零，人仍是重伤（LogicState=121）")
	// botReliveDelay 机器人休克后自动起身的延迟（推断：真人起身的上行没有样本）。
	botReliveDelay = rule.Duration("Bot", "ReliveDelay", "MS", 30*time.Second, "机器人休克后自动起身的延迟（推断：真人起身的上行没有样本）")
)

// attackBack attack_back_rec（rec115 还击关系表，只给本人）的一行：打过我的那个人。
// 首次进攻加行 [对方对象, 关系字低字节, 对方名]，之后每次进攻刷新第 2 列；它是我正当防卫
// 的凭据；我把对方击成休克时他在我表里的那一行删掉（官服 3131.832 攻方线：rec114 删行后
// rec115 删行）。
type attackBack struct {
	pl *Player   // 对方（下线 / 重登即换对象，凭据随之失效）
	at time.Time // 最近一次进攻
}

// propEmitter 单属性帧的出口（0x10）：帧汇的 priv / playerPriv 各是一种。
type propEmitter func(name string, value entergen.PropertyValue)

// wireKeyOf 玩家此刻的对象键（obj | own<<32）——关系行与 m211 目标用的都是它。
func wireKeyOf(pl *Player) uint64 {
	id := pl.wireIdent()
	return uint64(id.objectID) | uint64(id.ownerID)<<32
}

// playerTargetByKey 对象键对应的在线玩家（真人或机器人）：须与 pl 同场景，不是 pl 自己。
func (s *Server) playerTargetByKey(pl *Player, key uint64) *Player {
	if key == 0 {
		return nil
	}
	pl.npcMu.Lock()
	scene := pl.npcScene
	pl.npcMu.Unlock()
	for _, other := range s.players.Snapshot() {
		if other == nil || other == pl || other.State != PlOnline || wireKeyOf(other) != key {
			continue
		}
		other.npcMu.Lock()
		same := other.npcScene == scene
		other.npcMu.Unlock()
		if same {
			return other
		}
	}
	return nil
}

// playerDownState 玩家的倒地态：0 正常 / logicInjury 重伤 / logicDied 休克。
func playerDownState(pl *Player) int {
	if pl == nil {
		return 0
	}
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.live.down
}

// playerDownSeq 倒地序号（每次倒地 / 起身递增：作废前一次的自动起身定时器）。
func playerDownSeq(pl *Player) int {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.live.downSeq
}

// pvpAttackTips 攻击门：attacker 此刻能不能打 target，打不了回系统提示的文案号（按官服次序），
// 能打回空。调用方不持 attacker 的 combatState.mu。
//
//	保护中的目标   8551（帧形无样本；保护中切不了江湖，正常也到不了这一步——只有 gm pk 设的号）；
//	江湖模式       放行；
//	正当防卫       放行（attacker 的还击关系表里有 target、还在时效内）；
//	其余（和平）   8550 → 9084。
//
// 目标已休克不算打不了（官服：受理簇照发、没有命中帧）；重伤的人照常过门——重伤后再中
// 一招才是休克。
func (s *Server) pvpAttackTips(attacker, target *Player) []string {
	st := &attacker.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	return s.pvpAttackTipsLocked(attacker, st, target)
}

// pvpAttackTipsLocked 同 pvpAttackTips，调用方持 attacker 的 combatState.mu（m211 受理链里
// 攻方的锁已在手）。这里会再拿 target 的 combatState.mu 读倒地态——全仓只有这一处两把
// 玩家锁嵌套（攻方 → 目标）。
func (s *Server) pvpAttackTipsLocked(attacker *Player, st *combatState, target *Player) []string {
	if attacker == target || playerDownState(target) == logicDied {
		return nil
	}
	if rolestate.FreshManProtected(&target.roleState) {
		return []string{pkTipProtected}
	}
	if entergen.PKModeOf(&attacker.roleState) == pkModeJianghu || justifiedLocked(st, target, combatNow()) {
		return nil
	}
	return []string{pkTipPeace, pkTipNoTarget}
}

// justifiedLocked attacker 打 target 是不是正当防卫：attacker 自己的还击关系表里有 target
// （target 之前不正当打过 attacker）、还在时效内。官服队伍.pcapng：A 打 B 时 B 线上
// rec115 加了 A 的行，之后和平模式的 B 打 A 两次都受理、文案走「正当防卫下」。
// 调用方持 attacker 的 combatState.mu。
func justifiedLocked(st *combatState, target *Player, now time.Time) bool {
	for _, row := range st.live.attackBack {
		if row.pl == target {
			return now.Sub(row.at) < pvpJustifiedWindow
		}
	}
	return false
}

// noteAggressionLocked 受击方登记一次进攻（调用方持 victim 的 combatState.mu）。首次加行、
// 之后刷新第 2 列（官服 2911.011 加行 0x50、此后每击 0x13 第 2 列＝关系字低字节）；过期的行
// 先删。
func (s *Server) noteAggressionLocked(victim *Player, vst *combatState, attacker *Player, now time.Time, sink *frameSink) {
	id := victim.wireIdent()
	record := clientdata.MustRecordIndexByName("attack_back_rec")
	for i := len(vst.live.attackBack) - 1; i >= 0; i-- {
		if now.Sub(vst.live.attackBack[i].at) >= pvpJustifiedWindow {
			sink.playerPrivate(victim, entergen.RecordDelRowFrame(id.objectID, id.ownerID, record, uint16(i)), nil)
			vst.live.attackBack = append(vst.live.attackBack[:i], vst.live.attackBack[i+1:]...)
		}
	}
	word := fightRelationWord(now)
	for i := range vst.live.attackBack {
		if vst.live.attackBack[i].pl == attacker {
			vst.live.attackBack[i].at = now
			frame, err := entergen.RecordGridFrame(id.objectID, id.ownerID, record, uint16(i), entergen.GridByte(1, byte(word)))
			sink.playerPrivate(victim, frame, err)
			return
		}
	}
	vst.live.attackBack = append(vst.live.attackBack, attackBack{pl: attacker, at: now})
	frame, err := entergen.RecordAddRowFrame(id.objectID, id.ownerID, record, uint16(len(vst.live.attackBack)-1), []entergen.RecordCell{
		entergen.RecordInt64(int64(wireKeyOf(attacker))), entergen.RecordByte(uint32(byte(word))),
		entergen.RecordString(attacker.Name),
	})
	sink.playerPrivate(victim, frame, err)
}

// hitRoom 范围技的人数上限（HitCount）先紧着玩家目标，余下的名额给 NPC；没有上限（HitCount
// 为 0）回 -1。官服样本 tjj07 一拍打 1 个玩家 + 2 只 NPC，没有上限被占满的样本。
func hitRoom(def skilldata.Definition, players int) int {
	if def.HitCount <= 0 {
		return -1
	}
	return max(def.HitCount-players, 0)
}

// skillPlayerTargets 本击可结算的玩家目标（pvp.go）：单体技取 m211 目标；范围技以玩家当前位
// 为中心按作用范围包索同场景的别的玩家，先近后远，上限 HitCount（超上限时的次序没有官服
// 样本）。过不了攻击门的、已休克的都不算（重伤的照打：重伤后再中一招是休克）。
func (s *Server) skillPlayerTargets(pl *Player, def skilldata.Definition, cast skillCast) []*Player {
	pl.npcMu.Lock()
	scene := pl.npcScene
	pl.npcMu.Unlock()
	if scene == "" {
		return nil
	}
	origin := pl.roleState.Position
	type nearby struct {
		pl   *Player
		dist float64
	}
	var found []nearby
	for _, other := range s.players.Snapshot() {
		if other == nil || other == pl || other.State != PlOnline {
			continue
		}
		other.npcMu.Lock()
		same := other.npcScene == scene
		other.npcMu.Unlock()
		if !same || playerDownState(other) == logicDied || len(s.pvpAttackTips(pl, other)) > 0 {
			continue
		}
		pos := other.roleState.Position
		if def.HitShape.Kind == 0 {
			if !cast.hasTarget || wireKeyOf(other) != cast.targetKey() {
				continue
			}
		} else if !inShape(def, origin, pos) {
			continue
		}
		found = append(found, nearby{other, math.Hypot(origin[0]-pos[0], origin[2]-pos[2])})
	}
	// 快照的次序是连接表的次序：按距离排定，人数上限截断时不随它抖。
	sort.Slice(found, func(i, j int) bool { return found[i].dist < found[j].dist })
	var out []*Player
	for _, n := range found {
		out = append(out, n.pl)
		if def.HitCount > 0 && len(out) >= def.HitCount {
			break
		}
	}
	return out
}

// hurtPlayerLocked 一次 PvP 伤害落在血上（调用方持 victim 的 combatState.mu）。返回实际掉的血
// 与倒地后的态（0 没倒 / logicInjury 重伤 / logicDied 休克）。
//
//	重伤  血打空 → 0 血、淤血线＝上限一半（官服 0x2D：HPRatio=0、HitHPRatio=50）；
//	休克  重伤后再中一招 → 不掉血，淤血线 0（HitHPRatio=0）；休克的人再挨打什么都不发生
//	      （回 0, 0；范围技的结算入口本就不选他，skillPlayerTargets，这里是兜底）；
//	淤血  淤血线下移 ⌊实际掉的血 / 2⌋，不低于 0。
func hurtPlayerLocked(live *playerLive, damage int) (lost, down int) {
	if live.down == logicDied {
		return 0, 0
	}
	lost = min(max(damage, 0), live.hp)
	live.hp -= lost
	if live.down == logicInjury {
		live.down, live.hitHP = logicDied, 0
		return 0, logicDied
	}
	live.hitHP = max(live.hitHP-lost/2, 0)
	if live.hp <= 0 {
		live.down, live.hp, live.hitHP = logicInjury, 0, live.maxHP/2
		return lost, logicInjury
	}
	return lost, 0
}

// hpRatioChange / hitRatioChange 血 / 淤血线的比值帧：官服只在比值跨档时发 HPRatio /
// HitHPRatio，数值帧（HP / HitHP）每次变化都发（队伍.pcapng B 线：2916.118 跨档带
// HPRatio=100，2918.842 / 2919.312 同档只发 HP；淤血线 2918.842 带 HitHPRatio、2919.312 /
// 2921.338 只发 HitHP）。调用方已把新值写进 live、持 combatState.mu；跨档回新比值。
func (live *playerLive) hpRatioChange() (int32, bool) {
	r := hpRatio(live.hp, live.maxHP)
	if r == live.hpShown {
		return 0, false
	}
	live.hpShown = r
	return r, true
}

func (live *playerLive) hitRatioChange() (int32, bool) {
	r := hpRatio(live.hitHP, live.maxHP)
	if r == live.hitShown {
		return 0, false
	}
	live.hitShown = r
	return r, true
}

// bruiseLine 回血能回到的那条线（淤血线）。线还没建过（0）、或人已倒地时不设线：线只由
// PvP 伤害下移，没建过就是「没有淤血」；休克的人血为 0、本来就不回血。
func bruiseLine(live *playerLive) int {
	if live.hitHP <= 0 || live.down != 0 {
		return live.maxHP
	}
	return min(live.hitHP, live.maxHP)
}

// gainRageLocked / gainFocusLocked 怒 / 战意加一点，到顶不发帧（调用方持 combatState.mu；
// emit 是这一位玩家自己的单属性帧出口）。
func gainRageLocked(st *combatState, gain int, emit propEmitter) {
	if gain <= 0 || st.live.sp >= st.live.maxSP {
		return // 不到怒（招架击、重伤中挨打）不发帧：官服受击帧簇里没有原值重发
	}
	st.live.sp = min(st.live.sp+gain, st.live.maxSP)
	emit("SP", entergen.Int32Value(int32(st.live.sp)))
}

func gainFocusLocked(st *combatState, gain int, emit propEmitter) {
	if gain <= 0 || st.live.fp >= st.live.maxSP {
		return
	}
	st.live.fp = min(st.live.fp+gain, st.live.maxSP)
	emit("FP", entergen.Int32Value(int32(st.live.fp)))
}

// noteComboLocked 攻方的连击记账：命中、被招架都算（官服 2911.494 第二击被招架后
// m24[A,10,2]；闪避不算——tjj07 七拍 B 全闪，A 的连击只随 NPC 涨）。回本击是否破连击纪录。
func noteComboLocked(st *combatState, now time.Time) bool {
	st.live.hits++
	return comboHitLocked(&st.live, now)
}

// damageVictim 受击者中了一击的本人那一面（调用方持受击方的 combatState.mu）：怒 +rage、掉血
// 与淤血、血帧（比值只在跨档时发）、自动选中攻方；倒地时记逻辑态与倒地序号。返回 m24 17
// 用的掉血、倒地后的态，以及淤血线帧（HitHPRatio 跨档才有，HitHP 每次都有；m24 17 之后
// 才发；没动回 nil）。
func (s *Server) damageVictim(victim *Player, vst *combatState, attacker uint64, dealt, rage int,
	sink *frameSink, vpriv propEmitter) (lost, fell int, bruise []entergen.IndexedProperty) {
	gainRageLocked(vst, rage, vpriv)
	before, hpBefore := vst.live.hitHP, vst.live.hp
	lost, fell = hurtPlayerLocked(&vst.live, dealt)
	if fell != 0 {
		// 倒地即战斗会话收束：脱战计时作废（倒着的人不该再进警戒态）；关系行留到起身时删。
		// 重伤的受击状态（State=hurt_spitout）由 injuryLingerEnd 到点清掉。
		vst.live.logic, vst.live.downSeq, vst.live.hurtShown = fell, vst.live.downSeq+1, fell == logicInjury
		vst.live.fightAt, vst.calmAt = time.Time{}, time.Time{}
	}
	if vst.live.hp != hpBefore {
		if r, ok := vst.live.hpRatioChange(); ok {
			vpriv("HPRatio", entergen.Int32Value(r))
		}
		vpriv("HP", entergen.Int32Value(int32(vst.live.hp)))
	}
	s.autoSelectAttackerLocked(victim, vst, attacker, sink)
	if vst.live.hitHP == before {
		return lost, fell, nil
	}
	if r, ok := vst.live.hitRatioChange(); ok {
		bruise = append(bruise, entergen.NamedProperty("HitHPRatio", entergen.Int32Value(r)))
	}
	return lost, fell, append(bruise, entergen.NamedProperty("HitHP", entergen.Int32Value(int32(vst.live.hitHP))))
}

// autoSelectAttackerLocked 受击者一个目标都没选时自动选中攻方（官服 2911.011：血帧之后
// LastObject / AutoSelectObject）。调用方持受击方的 combatState.mu。
func (s *Server) autoSelectAttackerLocked(victim *Player, vst *combatState, attacker uint64, sink *frameSink) {
	if vst.selected != 0 || attacker == 0 {
		return
	}
	vst.selected = attacker
	sink.playerPriv(victim, "LastObject", entergen.ObjectValue(uint32(attacker), uint32(attacker>>32)))
	sink.playerPriv(victim, "AutoSelectObject", entergen.ObjectValue(uint32(attacker), uint32(attacker>>32)))
}

// exitSitFrames 受击时正在打坐：进战斗态之后退坐（官服 3115.148：A LogicState=1 → … →
// A LogicState=0 → m24[A,41,"dazuo_old"] → A LogicState=1）。受击方的逻辑态已记成战斗态，
// 这里只发帧。样本只有命中那一种；招架 / 闪避各自紧跟判定帧。
func (k *frameSink) exitSitFrames(victim *Player) {
	k.playerProp(victim, "LogicState", entergen.ByteValue(logicNormal))
	k.playerCustom(victim, 24, playerValue(victim), entergen.CustomInt(msg24SitcrossExit), entergen.CustomString(sitcrossAction))
	k.playerProp(victim, "LogicState", entergen.ByteValue(logicFighting))
}

// breakNotice m24 [受击者,12,名,名,技能]：破架提示，两个名字随收帧的人换位——本人名在后
// （官服 2921：受击方线 (攻方名, 受击者名)，攻方线 (受击者名, 攻方名)）。
func breakNotice(victim *Player, first, second, skill string) ([]byte, error) {
	return entergen.CustomMessageFrame(24, playerValue(victim), entergen.CustomInt(12),
		entergen.CustomWideString(first), entergen.CustomWideString(second), entergen.CustomString(skill))
}

// pvpDownMessage 重伤 / 休克的系统提示：正当防卫走「正当防卫下」的文案。
func pvpDownMessage(justified bool, justCode, code string) string {
	if justified {
		return justCode
	}
	return code
}

// downStateText 倒地态对应的 State（机器人的属性镜像用，botmirror.go）：重伤后的
// pvpInjuryLinger 内是 hurt_spitout（到点清空，injuryLingerEnd），其余为空。
func downStateText(down int, hurtShown bool) string {
	if hurtShown && down == logicInjury {
		return pvpHurtSpitout
	}
	return ""
}

// injuryLingerEnd 重伤满 pvpInjuryLinger：受击状态清空、怒气归零，人仍是重伤（官服 B 线
// 3115.148 击成重伤 → 3118.219 State="" → 3118.315 SP=0）。期间休克 / 起身（倒地序号
// 变了）就什么都不做。本人线路上的帧没有官服样本，按对端收到的那两帧发。
func (s *Server) injuryLingerEnd(victim *Player, seq int) {
	if playerDownState(victim) != logicInjury || playerDownSeq(victim) != seq || victim.State != PlOnline {
		return
	}
	vst := &victim.combat
	vst.mu.Lock()
	if vst.live.down != logicInjury || vst.live.downSeq != seq || !vst.live.hurtShown {
		vst.mu.Unlock()
		return
	}
	vst.live.hurtShown = false
	b := newFrameBuilder(victim)
	b.prop("State", entergen.StringValue(""))
	frames := b.frames
	if vst.live.sp != 0 {
		vst.live.sp = 0
		sp := newFrameBuilder(victim)
		sp.prop("SP", entergen.Int32Value(0))
		frames = append(frames, sp.frames...)
	}
	vst.mu.Unlock()
	s.sendFrames(victim, frames)
	s.vitalsMirror(victim, nil)
}

// hitPlayer 对一个玩家结算一击，返回这一击算不算有效（闪避 / 招架 / 命中都算：施放继续、
// 进 m205）。帧序见文件头；帧直接进主汇（sink 的 audience＝攻方），玩家目标因此排在
// NPC 目标之前。after 收「帧汇冲掉之后才能做的事」（松架 / 摘 buff / 自动起身），由调用方
// 在 flush 之后依序执行。stagger＝本拍的受击动作由服务端下发（combatreact.go）；
// control / at＝这一击命中的受控行与它在招里的位置（control.go）。
func (s *Server) hitPlayer(pl *Player, def skilldata.Definition, victim *Player, hurt, count int, skillObj uint64,
	stagger bool, control *castControl, at hitBeat, sink *frameSink, after *[]func()) bool {
	now := combatNow()
	st := &pl.combat
	vst := &victim.combat
	akey, vkey := wireKeyOf(pl), wireKeyOf(victim)
	if vkey == 0 || akey == 0 || victim.State != PlOnline {
		return false
	}
	hitSpec := hitSpecOf(def.ID)
	// 破架行：招架中被它打中就松架，另发破架提示。
	breakParry := controlBreaksParry(control)
	vpriv := func(name string, value entergen.PropertyValue) { sink.playerPriv(victim, name, value) }

	// ---- 受击方：关系行、逻辑态（官服 2911.011 B 线：rec114 加行 → LogicState=1）----
	vst.mu.Lock()
	s.ensureLiveLocked(vst, victim)
	wasDown := vst.live.down
	wasSitting := vst.live.logic == logicSitcross
	entered := false
	if wasDown == 0 {
		if row := relationIndex(vst.live.relations, akey); row < 0 {
			vst.live.relations = append(vst.live.relations, fightRelation{target: akey, at: now})
			frame, err := relationAddFrame(victim.wireIdent(), uint16(len(vst.live.relations)-1), akey, now)
			sink.playerPrivate(victim, frame, err)
		} else {
			vst.live.relations[row].at = now
			frame, err := relationTouchFrame(victim.wireIdent(), uint16(row), now)
			sink.playerPrivate(victim, frame, err)
		}
		entered = noteFightLocked(vst, now)
		s.armCalmLocked(vst, victim, now)
	} else if wasDown == logicInjury {
		// 重伤中再挨打：不记交手，关系行那一位发的是它现在的逻辑态（官服 3131.832
		// 两次 LogicState=121）。
		sink.playerProp(victim, "LogicState", entergen.ByteValue(logicInjury))
	}
	vst.mu.Unlock()
	if entered || wasDown == logicInjury {
		logic := byte(logicFighting)
		if wasDown != 0 {
			logic = logicInjury
		}
		sink.playerProp(victim, "LogicState", entergen.ByteValue(logic))
	}

	// ---- 攻方：关系行、逻辑态（A 线：rec114 加行 → LogicState=1，后者对端也收）----
	st.mu.Lock()
	s.ensureLiveLocked(st, pl)
	// 正当防卫：我自己的还击关系表里有他（他不正当打过我）——这次动手不算新的进攻。
	justified := justifiedLocked(st, victim, now)
	if row := relationIndex(st.live.relations, vkey); row < 0 {
		st.live.relations = append(st.live.relations, fightRelation{target: vkey, at: now})
		sink.relationAdd(uint16(len(st.live.relations)-1), vkey, now)
	} else {
		st.live.relations[row].at = now
		sink.relationTouch(uint16(row), now)
	}
	if noteFightLocked(st, now) {
		sink.priv("LogicState", entergen.ByteValue(logicFighting))
	}
	s.armCalmLocked(st, pl, now)
	st.mu.Unlock()

	// ---- 受击方的还击关系表：攻方不是正当防卫才记（B 线：LogicState 帧之后 rec115 加 / 刷新）。
	// 受击者倒着（重伤中再挨打）也照记：倒地期间挨的不正当的打，起身后同样算正当防卫
	//（官服只有「防卫的一方击杀」那一种样本，受击者那条线没内容；按每次不正当进攻都登记
	// 处理，进度 §129）----
	if !justified {
		vst.mu.Lock()
		s.noteAggressionLocked(victim, vst, pl, now, sink)
		vst.mu.Unlock()
	}

	// ---- 结算（锁外调引擎；受击者在招架中按招架算）----
	maxParry := int(s.parryValueTotal(victim))
	victim.parryMu.Lock()
	parrying := victim.parrying
	victim.parryMu.Unlock()
	pos, vpos := pl.roleState.Position, victim.roleState.Position
	ctx := s.hitContext(playerCombatProps(pl, s), playerCombatProps(victim, s), hurt, count,
		math.Hypot(pos[0]-vpos[0], pos[2]-vpos[2]), parrying && maxParry > 0)
	result := botPinDamage(pl, s.rollHitOn(s.combatLua(), pl, def, skillObj, playerHandle(victim), ctx, hurt))
	dealt := int(result.Damage)
	if wasDown != 0 {
		// 倒着的人不闪避：重伤中中一招就是休克（官服 3131.832 只有命中一种；引擎照常掷
		// 闪避，躺着的人闪掉一招就永远打不成休克——没有倒地闪避的样本，按必然命中处理）。
		result.Miss, result.Parried = false, false
	}

	if result.Miss {
		// 闪避：攻方得战意 +2、不得怒；施放不收束（官服 tjj07：B 闪掉全部 7 拍、招没断）。
		st.mu.Lock()
		comboMissLocked(&st.live)
		gainFocusLocked(st, pvpDodgeFocus, sink.priv)
		st.mu.Unlock()
		sink.playerCustom(victim, 24, playerValue(victim), entergen.CustomInt(7), entergen.CustomInt(1), playerValue(pl),
			entergen.CustomString(def.ID), entergen.CustomWideString(victim.Name), entergen.CustomWideString(pl.Name),
			entergen.CustomInt(pvpDodgeFlag))
		if wasSitting {
			sink.exitSitFrames(victim)
		}
		// 受击者闪避开了（bufftrigger.go）：本汇冲掉之后用他自己的汇发。
		other, skill, dmg := playerHandle(pl), def.ID, def.DamageType
		*after = append(*after, func() {
			own := s.sinkFor(victim)
			s.fireTriggers(own, triggerEvent{event: bufftrigger.EventDodge, owner: victim, other: other, skill: skill, dmg: dmg})
			own.flush()
		})
		*after = append(*after, func() { s.releaseParryIfExhausted(victim) })
		return true
	}

	var lost, fell int
	var bruise []entergen.IndexedProperty
	record := false
	if result.Parried {
		// 招架：判定帧 → 受击者怒 +2（官服 +4，用户裁决）/ 招架耐力 −5 / 战意 +2 / 血（B 线 2911.011）。
		sink.playerCustom(victim, 24, playerValue(victim), entergen.CustomInt(8), entergen.CustomInt(1), playerValue(pl),
			entergen.CustomString(def.ID), entergen.CustomWideString(victim.Name), entergen.CustomWideString(pl.Name))
		if wasSitting {
			sink.exitSitFrames(victim)
		}
		vitals := len(sink.frames)
		vst.mu.Lock()
		gainRageLocked(vst, parryTakenSPGain, vpriv)
		vst.live.parry = max(vst.live.parry-parryValuePerHit, 0)
		vpriv("ParryRatio", entergen.Int32Value(hpRatio(vst.live.parry, maxParry)))
		vpriv("ParryValue", entergen.Int32Value(int32(vst.live.parry)))
		gainFocusLocked(vst, parryFocusGain, vpriv)
		lost, fell, bruise = s.damageVictim(victim, vst, akey, dealt, 0, sink, vpriv)
		vst.mu.Unlock()
		// 架招 buff 在身：格挡触发的后续 buff 簇（stance.go；没有架招 buff 时零帧），排在
		// 招架的生存值帧之前（官服入门 1543.803 / 队伍 1099.302：m24 8 → 关系行 → 后续簇 →
		// 怒 / 招架耐力 / 战意 / 血）。生存值帧要在锁内算，先入汇的这段整段后移。玩家打
		// 玩家没有官服样本，入序照被怪打的那两份。
		follow := len(sink.frames)
		s.stanceParryTrigger(victim, playerHandle(pl), sink)
		sink.rotateAfter(vitals, follow)
		// 被招架也算连击（官服 2911.494：m24 17 之后 m24[A,10,2]）；攻方不得战意也不得怒。
		st.mu.Lock()
		record = noteComboLocked(st, now)
		st.mu.Unlock()
	} else {
		// 破架提示 m24[受击者,12,…]：受击者本人一份、其余人（攻方与对端）一份。
		if breakParry {
			frame, err := breakNotice(victim, pl.Name, victim.Name, def.ID)
			sink.playerPrivate(victim, frame, err)
			frame, err = breakNotice(victim, victim.Name, pl.Name, def.ID)
			sink.peerProps(victim, frame, err)
		}
		// 命中：攻方先得。打人、对方没格挡 → 怒 +2，进攻方与正当防卫同值（用户裁决；官服
		// 只有正当防卫的一方 SP+2，B 线 3115.148）；战意只给进攻方 +3（A 线 2921.347：FP=3）。
		// 帧序 FP 先于 SP，与打怪同一对（combat.go hitSPGain）。
		st.mu.Lock()
		if !justified {
			gainFocusLocked(st, pvpAggressorFocus, sink.priv)
		}
		gainRageLocked(st, hitSPGain, sink.priv)
		record = noteComboLocked(st, now)
		st.mu.Unlock()
		if wasSitting {
			sink.exitSitFrames(victim)
		}
		vst.mu.Lock()
		// 重伤中再挨打的人不得怒（随后怒气归零）。
		rage := hitTakenSPGain
		if wasDown != 0 {
			rage = 0
		}
		lost, fell, bruise = s.damageVictim(victim, vst, akey, dealt, rage, sink, vpriv)
		vst.mu.Unlock()
	}

	// m24 17（休克没有这一帧）→ 受击者淤血线〔私〕。
	if fell != logicDied {
		sink.playerCustom(victim, 24, playerValue(victim), entergen.CustomInt(17), entergen.CustomInt(int32(lost)),
			entergen.CustomInt(0), entergen.CustomInt(int32(def.DamageType)), entergen.CustomString(def.ID),
			entergen.CustomString(string(def.Script)), entergen.CustomWideString(victim.Name),
			entergen.CustomWideString(pl.Name), entergen.CustomInt(int32(btoi(result.Crit))))
		for _, p := range bruise {
			vpriv(p.Name, p.Value)
		}
	}
	if fell == 0 && stagger {
		sink.playerCustom(victim, 18, playerValue(victim), entergen.CustomString("hurt_half"), entergen.CustomInt(0), playerValue(pl))
	}
	if fell == 0 {
		st.mu.Lock()
		sink.comboFrames(&st.live, record)
		st.mu.Unlock()
	}

	switch fell {
	case logicInjury:
		// 重伤（B 线 3115.148）：LogicState=121 → State → m1 → m18。
		sink.playerProp(victim, "LogicState", entergen.ByteValue(logicInjury))
		sink.playerProp(victim, "State", entergen.StringValue(pvpHurtSpitout))
		vpriv("CantAttack", entergen.ByteValue(1))
		sink.custom(1, entergen.CustomInt(2), entergen.CustomString(pvpDownMessage(justified, pkMsgInjuryJust, pkMsgInjury)),
			entergen.CustomWideString(victim.Name))
		sink.playerCustom(victim, 18, playerValue(victim), entergen.CustomString("hurt_half"), entergen.CustomInt(0), playerValue(pl))
		// 受击状态 3 秒后清空、怒气归零，人仍是重伤（官服 3118.219 State=""、3118.315
		// SP=0）；期间再倒一次（休克）或起身就作废。
		seq := playerDownSeq(victim)
		*after = append(*after, func() {
			s.after(pvpInjuryLinger, func() { s.injuryLingerEnd(victim, seq) })
		})
	case logicDied:
		// 休克（B 线 3131.832）。
		sink.custom(1, entergen.CustomInt(2), entergen.CustomString(pvpDownMessage(justified, pkMsgDiedJust, pkMsgDied)),
			entergen.CustomWideString(victim.Name))
		sink.custom(24, sink.playerObject(), entergen.CustomInt(15), entergen.CustomInt(1))
		// 官服在此落账戕屠值 / 江湖阅历（TotalGroupKarmaValue 两帧、GroupKarmaRec / KarmaExpRec
		// 的格写）并更新 rec_acquaint，规则没有样本：只发两条提示。
		sink.custom(1, entergen.CustomInt(1), entergen.CustomString(pkMsgKillExp))
		sink.custom(1, entergen.CustomInt(27), entergen.CustomString(pkMsgKillKarma),
			entergen.CustomString(pkKarmaEvent), entergen.CustomString(pkKarmaGroup))
		st.mu.Lock()
		if row := relationIndex(st.live.relations, vkey); row >= 0 {
			sink.relationDel(uint16(row))
			st.live.relations = append(st.live.relations[:row], st.live.relations[row+1:]...)
		}
		// 击杀后不再需要对他的正当防卫凭据：我表里他的那一行删掉（官服 rec114 删行后
		// rec115 删行）。
		record := clientdata.MustRecordIndexByName("attack_back_rec")
		for i := range st.live.attackBack {
			if st.live.attackBack[i].pl == victim {
				sink.pri(entergen.RecordDelRowFrame(sink.ident.objectID, sink.ident.ownerID, record, uint16(i)), nil)
				st.live.attackBack = append(st.live.attackBack[:i], st.live.attackBack[i+1:]...)
				break
			}
		}
		st.mu.Unlock()
		sink.playerCustom(victim, 24, playerValue(victim), entergen.CustomInt(29), playerValue(pl),
			entergen.CustomWideString(victim.Name), entergen.CustomWideString(pl.Name))
		sink.playerProp(victim, "LogicState", entergen.ByteValue(logicDied))
		sink.playerCustom(victim, 18, playerValue(victim), entergen.CustomString("hurt_half"), entergen.CustomInt(0), playerValue(pl))
		vst.mu.Lock()
		if !vst.mpReady {
			vst.ensureVitals(victim)
		}
		vst.live.sp, vst.mp = 0, 0
		vst.live.hitShown, vst.live.hurtShown = hpRatio(0, vst.live.maxHP), false
		vpriv("SP", entergen.Int32Value(0))
		vpriv("MPRatio", entergen.Int32Value(0))
		vpriv("MP", entergen.Int32Value(0))
		vpriv("Dead", entergen.ByteValue(1))
		vpriv("CantAttack", entergen.ByteValue(0))
		vpriv("HitHPRatio", entergen.Int32Value(0))
		vpriv("HitHP", entergen.Int32Value(0))
		vst.mu.Unlock()
	}
	if fell == 0 {
		// 命中附带的受控（control.go）：挂载簇在 m18 / 连击之后（官服 2921.338：m18 → CantParry=1 →
		// 槽串 → m169 挂 buf_CantParry → m169 摘 BuffInParry → 松架簇 → m24 40），都只给受击者本人。
		s.applyHitControl(sink, playerVictim(victim), control, playerHandle(pl), pl, pos, sink.playerObject(), at, result.Parried)
	}
	if fell == 0 && stagger && hitSpec.effect != "" {
		sink.playerCustom(victim, 24, playerValue(victim), entergen.CustomInt(40),
			entergen.CustomString(hitSpec.effect), playerValue(pl))
	}
	if fell != 0 {
		s.cancelCastOnFall(victim, sink)
	}
	// 事件触发（bufftrigger.go）：攻方的 hit 排在本汇末尾；受击者的 behit / parry 等本汇冲掉之后
	// 用他自己的汇发（直接回复的帧才排在他的受击帧之后）。倒地的受击者不再当载体。
	s.fireTriggers(sink, triggerEvent{event: bufftrigger.EventHit, owner: pl, other: playerHandle(victim),
		skill: def.ID, dealt: lost, parried: result.Parried, crit: result.Crit, dmg: def.DamageType})
	if fell == 0 {
		event := bufftrigger.EventBeHit
		if result.Parried {
			event = bufftrigger.EventParry
		}
		other, skill, dmg := playerHandle(pl), def.ID, def.DamageType
		dealt, parried, crit := lost, result.Parried, result.Crit
		*after = append(*after, func() {
			own := s.sinkFor(victim)
			s.fireTriggers(own, triggerEvent{event: event, owner: victim, other: other, skill: skill,
				dealt: dealt, parried: parried, crit: crit, dmg: dmg})
			own.flush()
		})
	}
	if hook := s.combatLua().vm.Function(def.LuaScript, "skill_after_hit"); hook != nil {
		hook.Call(script.Ref(playerHandle(pl)),
			script.Ref(script.Handle{Kind: script.KindHelper, Helper: script.HelperSkill, ID: skillObj}),
			script.Ref(playerHandle(victim)))
	}

	// ---- 帧汇冲掉之后 ----
	*after = append(*after, func() { s.releaseParryIfExhausted(victim) })
	if fell != 0 || breakParry {
		// 破架 / 倒地：还在招架中的受击者松架（松开簇跟在本击的帧之后）。
		*after = append(*after, func() { s.releaseParryIfHeld(victim) })
	}
	if fell == logicDied {
		*after = append(*after, func() { s.detachPlayerBuffsWhere(victim, func(combatBuff) bool { return true }) })
	}
	if fell != 0 && victim.bot != nil {
		seq := playerDownSeq(victim)
		*after = append(*after, func() {
			s.after(botReliveDelay, func() {
				if playerDownState(victim) != 0 && playerDownSeq(victim) == seq && victim.botLive() {
					s.relivePlayer(victim, "机器人自动起身")
				}
			})
		})
	}
	return true
}

// releaseParryIfHeld 受击者在招架中：松架（破架 / 倒地；松开簇由 setParrying 发）。
func (s *Server) releaseParryIfHeld(victim *Player) {
	victim.parryMu.Lock()
	parrying := victim.parrying
	victim.parryMu.Unlock()
	if parrying {
		s.setParrying(victim, false)
	}
}

// cancelCastOnFall 倒地时作废在途的施放 / 暂存冲锋 / 闪击通道。受击者自己线路上的帧没有
// 官服样本：按收招的清法发 CurSkillID="" → CurSkillTarget=0，出招锁位一并放开（收招
// 定时器见序号已变会空转，没人替它清）。帧只给受击者；其中夹着的公开状态位
// （CurSkillTarget / CurSkillCanNoLimit、摘 buff 的 CantBeSkillLocked）由帧汇经本人镜像
// 转给对端（combatcore.go deliver），与正常收招同一口径。
func (s *Server) cancelCastOnFall(victim *Player, sink *frameSink) {
	vst := &victim.combat
	vst.mu.Lock()
	frames, _, _ := s.cancelCastLocked(victim, vst, true)
	vst.mu.Unlock()
	for _, frame := range frames {
		sink.playerPrivate(victim, frame, nil)
	}
}

// cancelCastLocked 作废在途的施放 / 暂存冲锋 / 闪击通道（倒地、受控打断、脚本打断三条路
// 一个清法）。clearTarget = 连出招目标一并清（倒地 / 受控打断清 CurSkillTarget=0；脚本
// 打断 nx_break_any_flow 沿旧例只清出招对象）。返回要发给本人的帧、是否真有施放被
// 作废、被作废的技能。调用方持 combatState.mu；没有可作废的返回 nil。
func (s *Server) cancelCastLocked(victim *Player, vst *combatState, clearTarget bool) (frames [][]byte, active bool, skillID string) {
	skillID, active = vst.curSkill, vst.curSkill != ""
	if vst.curSkill == "" && vst.staged == nil && vst.channel == nil && !vst.locked {
		return nil, active, skillID
	}
	vst.castSeq++
	if vst.channel != nil {
		frames = append(frames, s.closeChannelLocked(victim, vst, vst.channel)...)
	}
	b := newFrameBuilder(victim)
	b.prop("CurSkillID", entergen.StringValue(""))
	if vst.takeCanNoLimit() {
		b.prop("CurSkillCanNoLimit", entergen.ByteValue(0))
	}
	if vst.castAir {
		vst.castAir = false
		b.prop("CurIsAirSkill", entergen.ByteValue(0))
	}
	if clearTarget {
		b.prop("CurSkillTarget", entergen.ObjectValue(0, 0))
		vst.curTarget = 0 // 「值变才发」的水印同步清零（下一次受理照常重发）
	}
	if vst.locked {
		b.prop("CantMove", entergen.ByteValue(0))
		b.prop("CantParry", entergen.Int32Value(0))
	}
	frames = append(frames, b.frames...)
	frames = append(frames, s.releaseSelfBuffLocked(victim, vst)...)
	vst.curSkill, vst.locked = "", false
	if stage := vst.staged; stage != nil {
		stopStageTimers(stage)
		dropRushSyncLocked(vst)
		vst.staged, vst.rushDash = nil, false
	}
	return frames, active, skillID
}

// relivePlayer 倒地起身（gm relive；机器人到点自动）。官服起身帧无样本，按状态复位发：
// 血 / 淤血线回满、Dead=0、CantAttack=0、State=""、LogicState=0，战斗会话收束。
func (s *Server) relivePlayer(pl *Player, reason string) {
	st := &pl.combat
	st.mu.Lock()
	if !st.live.ready || st.live.down == 0 {
		st.mu.Unlock()
		return
	}
	down := st.live.down
	st.live.down, st.live.downSeq = 0, st.live.downSeq+1
	st.live.hp, st.live.hitHP = st.live.maxHP, st.live.maxHP
	st.live.logic = logicNormal
	st.live.fightAt, st.calmAt = time.Time{}, time.Time{}
	// 战意 / 怒随常态归零（同 warnLocked 的次序：LogicState 在前）；原来不为 0 的补帧，
	// 不然内存值与客户端显示对不上。
	fpFrame, spFrame := st.live.fp > 0, st.live.sp > 0
	st.live.fp, st.live.sp = 0, 0
	st.live.hurtShown = false
	// 倒地期间留着的 fight_relation_rec 行此刻删（倒序），客户端的表跟着清。
	record := clientdata.MustRecordIndexByName("fight_relation_rec")
	id := pl.wireIdent().orFixed()
	var frames [][]byte
	for i := len(st.live.relations) - 1; i >= 0; i-- {
		frames = append(frames, entergen.RecordDelRowFrame(id.objectID, id.ownerID, record, uint16(i)))
	}
	// 关系行清掉；还击关系表留着（谁不正当打过我不因倒地作废，照 120s 时效过期）——起身后
	// 还手仍是正当防卫。
	st.live.relations = nil
	b := newFrameBuilder(pl)
	if r, ok := st.live.hitRatioChange(); ok {
		b.prop("HitHPRatio", entergen.Int32Value(r))
	}
	b.prop("HitHP", entergen.Int32Value(int32(st.live.hitHP)))
	if r, ok := st.live.hpRatioChange(); ok {
		b.prop("HPRatio", entergen.Int32Value(r))
	}
	b.prop("HP", entergen.Int32Value(int32(st.live.hp)))
	if down == logicDied {
		// 休克时蓝已归零：起身按回满发（起身帧无官服样本）。
		if !st.mpReady {
			st.ensureVitals(pl)
		}
		maxMP := playerMaxMP(pl)
		st.mp = maxMP
		b.prop("MPRatio", entergen.Int32Value(mpRatio(st.mp, maxMP)))
		b.prop("MP", entergen.Int32Value(int32(st.mp)))
		b.prop("Dead", entergen.ByteValue(0))
	}
	b.prop("CantAttack", entergen.ByteValue(0))
	b.prop("State", entergen.StringValue(""))
	b.prop("LogicState", entergen.ByteValue(logicNormal))
	if fpFrame {
		b.prop("FP", entergen.Int32Value(0))
	}
	if spFrame {
		b.prop("SP", entergen.Int32Value(0))
	}
	frames = append(frames, b.frames...)
	st.mu.Unlock()
	s.sendFrames(pl, frames)
	s.vitalsMirror(pl, nil)
	s.trace("pvp: %s 起身（%s）", pl.Name, reason)
}

// gmReliveCommand gm relive <who>：倒地（重伤 / 休克）的玩家直接起身（pvp.go relivePlayer）。
func (s *Server) gmReliveCommand(nc net.Conn, pl *Player, who string) {
	st := &pl.combat
	st.mu.Lock()
	down, hp, maxHP := st.live.down, st.live.hp, st.live.maxHP
	st.mu.Unlock()
	if down == 0 {
		fmt.Fprintf(nc, ">gm relive %s: 没有倒地（血 %d/%d）\r", who, hp, maxHP)
		return
	}
	s.relivePlayer(pl, "gm")
	fmt.Fprintf(nc, ">gm relive %s: 已起身\r", who)
}

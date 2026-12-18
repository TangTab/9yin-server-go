package fssoloworld

// combat.go 战斗接入层：战斗体状态、nx_* 对象视图、事件队列与 Lua World 适配。
//
// 官服帧方言取自 E:\Game\9yin\9yin-server-go2\资料\ 的抓包逐帧解码
// （tools/pcapevents dumprec）：女号完整引导包 195~232s / 345~400s、
// 挑战.pcapng 447~484s、技能4.pcapng 268s。要点：
//
//	战斗关系  NPC 仇恨/被击 → NPC.LogicState=1 → 玩家 fight_relation_rec
//	          （rec114，行=[对手, word]）加行 → 玩家.LogicState=1 →
//	          m24[npc,37,"npc_foundplayer"]；每次命中刷新该行（0x13）；
//	          对手死亡/脱战删行（0x12）。锁定技的三件套（除 m24 37）在受理簇
//	          里就发、首击不重发（combatcore.go lockEngageLocked）。
//	命中      技能行 CurTargetCount → 攻击者 FP/SP → 关系行刷新 →
//	          m24[目标,17,伤害,0,0,技能,逻辑类,目标名,攻击者名,暴击] →
//	          [第 2 击起 m24[攻击者,10,累计击数] + MaxHits] →
//	          [非普攻 m24[目标,40,"body_hit_3_self",攻击者]] → m205[攻击者,技能,目标…]。
//	击杀      m24[目标,17…] → 摘 buff → 关系行删 → [State=""/CurSkillID=""/CurSkillTarget=0]
//	          → m24[目标,29,攻击者,目标名,攻击者名] → m18[目标,"hurt_half",0,攻击者]
//	          → [m24[目标,13]] → m205 → 0x2D[目标:HPRatio=0,HitHPRatio=0,Dead=1,LastObject=0]
//	          → 2s 后 NPC.LogicState=0（客户端凭 Dead=1 触发 on_dead → diedown / diedownloop）。
//	闪避      m24[目标,7,1,攻击者,技能,目标名,攻击者名,100]（锁定技另配
//	          m20[目标,"<技能>_dodge",攻击者]）。
//	招架      m24[目标,8,1,攻击者,技能,目标名,攻击者名] → 招架耐力 −5 →
//	          m24[目标,17,穿透后伤害…]。
//	buff      m169[0 挂/1 摘,buffID,目标,施法者,目标名,施法者名,到期毫秒,Category]。
//
// NPC 非致死命中也经 0x2D 同步 HPRatio / HitHPRatio（官服完整引导-女 #6227 /
// #6241 / #6244 / #6278：m205 之后 [目标: HPRatio, HitHPRatio]，淤血线每击下移
// 实际掉血的一半、不低于当前血——combatcore.go npcHurtAllProps）；致死时经 0x2D
// 同步 HPRatio=0 / HitHPRatio=0 / Dead=1 / LastObject=0（官服女号包 / 挑战包
// 0x2D 实证）；玩家自己的实时 HP/HPRatio 属性帧只发给本人。
//
// 每击结算与技能钩子走 Lua 引擎（internal/script）：公式 → 未命中 → 暴击
// → 招架；引擎不可用时回退 Go 面板×倍率。NINEYIN_COMBAT=off 关停全部
// 结算（受理链照旧）。

import (
	"container/heap"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/attrspace"
	"github.com/lizhanyin/9yin-server-go/internal/behavior"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"

	"github.com/lizhanyin/9yin-server-go/internal/script"
)

// 逻辑态（share/logicstate_define.lua）。
const (
	logicNormal   = 0 // LS_NORMAL
	logicFighting = 1 // LS_FIGHTING
	// logicWarning LS_WARNING（拔刀）：脱战落到的状态、常驻不自动回 0（官服
	// 各包实证）；常态下出招与 Z 拔刀也进它（warning.go）。
	logicWarning = 2
	// logicSitcross LS_SITCROSS 原生打坐（sitcross.go）：坐姿动画由客户端
	// 负责，何时允许进入由服务端决定。
	logicSitcross = 102
	// logicInjury LS_SERIOUS_INJURY 重伤：气血被打空的玩家（pvp.go；官服
	// 队伍.pcapng 3115.148：LogicState=121、State=hurt_spitout、CantAttack=1）。
	logicInjury = 121
	// logicDied LS_DIED 休克：重伤后再中一招（3131.832：Dead=1、LogicState=120）。
	logicDied = 120
)

// 战斗节拍常量（抓包观测；标注推断处无直接帧证）。时长一律是
// time.Duration 类型——与裸毫秒/纳秒混用即编译报错。
const (
	// fightRelationLeadMS fight_relation_rec 第 2 列 = (now + 此值) 的低 16 位
	// （女号包 49 个样本对钟后中位 36862ms，抖动 ±50ms）。
	fightRelationLeadMS = 36860
)

var (
	// hitSPGain 打人命中一次（对方没格挡）攻击者得怒：打怪时战意与它成对同值（官服
	// FP/SP 成对帧，恒 +2；gainSPLocked），玩家打玩家只管怒（战意另见 pvpAggressorFocus）。
	hitSPGain = rule.Int("FightAttribute", "HitSPGain", "Value", 2, "打人命中一次（对方没格挡）攻击者得怒：打怪时战意与它成对同值（官服 FP/SP 成对帧，恒 +2；gainSPLocked），玩家打玩家只管怒（战意另见 pvpAggressorFocus）")
	// 怒气增长四条（用户 2026-12-13 裁决，进度 §173）：被打没格挡 +1、格挡 +2；打人对方
	// 格挡 0、没格挡 +2。格挡被揍这一条官服帧是 +4（抓包 225.883：19 → 23、队伍包
	// 2911.011），不照搬。
	hitTakenSPGain   = rule.Int("FightAttribute", "HitTakenSPGain", "Value", 1, "被打且没格挡一次，受击者得的怒气")
	parryTakenSPGain = rule.Int("FightAttribute", "ParryTakenSPGain", "Value", 2, "被打时格挡住一次，受击者得的怒气")
	// parryFocusGain 招架成功一次受击者得战意（官服 225.883 / 2911.011：FP+2）。与上面
	// 两个怒的常量分开：四条规则只管怒，改怒的数值不该带动战意。
	parryFocusGain   = rule.Int("FightAttribute", "ParryFocusGain", "Value", 2, "招架成功一次受击者得战意（官服 225.883 / 2911.011：FP+2）")
	parryValuePerHit = rule.Int("FightAttribute", "ParryValuePerHit", "Value", 5, "招架一次掉 5 点耐力（72 → 67）")
	// playerLeaveFight / playerCalmDelay 玩家脱战：最后一次战斗活动 3s 后
	// LogicState=2、FP/SP 清零（抓包 228.138 → 231.152/231.303；官服击杀段
	// 击杀 +3.0s）；对手还活着时玩家保持战斗态，活动停满 5s 才删关系行。
	// 警戒态常驻，不回 0（combatcore.go playerCalm）。
	playerLeaveFight = rule.Duration("FightAttribute", "PlayerLeaveFight", "MS", 3*time.Second, "玩家脱战：最后一次战斗活动这么久后退警戒态、怒气清零")
	playerCalmDelay  = rule.Duration("FightAttribute", "PlayerCalmDelay", "MS", 5*time.Second, "对手还活着时玩家保持战斗态；战斗活动停满这么久删关系行")
	// npcCalmDelay NPC 脱战（抓包 228.138 → 230.166）；也是关系行删除到
	// 对手归位、玩家进警戒态的间隔（官服技能1 包 641.855 → 643.910）。
	npcCalmDelay = rule.Duration("Npc", "CalmDelay", "MS", 2*time.Second, "NPC 脱战；也是关系行删除到对手归位、玩家进警戒态的间隔")
	// corpseKeep / npcRespawnDelay 尸体停留与重生（推断：抓包未覆盖）。
	corpseKeep      = rule.Duration("Npc", "CorpseKeep", "MS", 5*time.Second, "尸体停留时长")
	npcRespawnDelay = rule.Duration("Npc", "RespawnDelay", "MS", 15*time.Second, "怪死亡到重生之间的间隔（摆放 RefreshTime 缺席时的缺省；吃 gm ratio respawn 倍率）")
	// npcReactDelay NPC 被击/发现目标后的反应延迟（推断：抓包 215.577 发现
	// → 217.043 首次起手，其间含接近时间）。
	npcReactDelay = rule.Duration("Npc", "ReactDelay", "MS", 600*time.Millisecond, "NPC 被击 / 发现目标后的反应延迟")
	// npcAttackRange / npcAttackPeriod NPC 近身攻击距离与起手周期
	// （2433 审计 A6：周期 2200ms、近身 6m；按 3m 贴身取更贴近抓包）。
	npcAttackRange  = rule.Float("Npc", "AttackRange", "Value", 3.0, "NPC 近身攻击距离（米）")
	npcAttackPeriod = rule.Duration("Npc", "AttackPeriod", "MS", 2200*time.Millisecond, "NPC 近身攻击的起手周期")
	// npcChaseStep 追击/回归位置推进节拍。
	npcChaseStep = rule.Duration("Npc", "ChaseStep", "MS", 500*time.Millisecond, "追击/回归位置推进节拍")
	// parryFactor 招架穿透比（引擎回退面；Lua 引擎内同值）。
	parryFactor = rule.Float("FightAttribute", "ParryFactor", "Value", 0.10, "招架穿透比（引擎回退面；Lua 引擎内同值）")
	// combatPumpStep 战斗事件泵节拍。
	combatPumpStep = rule.Duration("FightAttribute", "CombatPumpStep", "MS", 50*time.Millisecond, "战斗事件泵节拍")
	// finishMargin 末击之后到收招的余量：盖过泵的节拍抖动，再加一帧
	// （抓包：CurSkillID 在末击帧之后才清）。
	finishMargin = combatPumpStep + 40*time.Millisecond
)

// combatEnabled NINEYIN_COMBAT=off 关停战斗结算。
func combatEnabled() bool { return os.Getenv("NINEYIN_COMBAT") != "off" }

// npcAIEnabled NINEYIN_NPC_AI=off 关停 NPC 战斗 AI（仇恨/追击/起手/脱战/对打；
// 玩家侧命中结算照常）——真机 A/B 开关：NPC 还手表现不对时不必回滚代码
// 即可对照。
func npcAIEnabled() bool { return os.Getenv("NINEYIN_NPC_AI") != "off" }

// npcTreeEnabled NINEYIN_NPC_TREE=off 让 NPC 战斗决策走 12-16 之前的 if 链
// （combatnpc.go npcThinkChain）——真机 A/B 开关；对照过就删旧链。
func npcTreeEnabled() bool { return os.Getenv("NINEYIN_NPC_TREE") != "off" }

// ---- 战斗体状态 ----

// combatBuff 战斗体身上的一项 buff。
type combatBuff struct {
	id       string // ConfigID
	level    int
	category int           // buff_static.Category（m169 末位）
	expireAt time.Time     // 到期时刻（m169 的时间值）
	lua      string        // 钩子脚本
	dotHP    float64       // ContinuePropertyRec：每次触发的 HP 增减
	handle   uint64        // 脚本建的 buff 对象句柄（锁定技挂的为 0）
	caster   script.Handle // 施法者

	// 通用通路的 buff 才填（buffpanel.go）：面板来源镜像、槽位与清除标志所需。
	casterName      string // 施法者名（存档 / m169 用）
	staticData      int    // buff_static 行号（BufferInfo 槽串首列）
	lifeTimeType    int    // 0 只计在线时间 / 1 计全部时间（含下线）
	offLineClear    bool   // 下线清除（=0 的跨登录保留，裁决 Q3）
	deadClear       bool   // 死亡清除（玩家死亡流程未接，暂无触发点）
	endFightClear   bool   // 脱战清除
	leaveSceneClear bool   // 离场清除
	slot            int    // 玩家身上的 BufferInfo 槽号（0＝没有分到）
	// equip 装备给的（套装凑件 / 单件特效包，equipbuff.go）：穿脱对账时摘挂，不吃清除标志、
	// 不存档（taozhuang.ini 表头：那张表不保存）。
	equip bool
	// overlay 叠加上限（逐级行 OverlayCount；0＝不叠层），stacks 当前层数（不叠层的恒 0）：
	// 叠层 buff 在身时再挂层数 +1 到上限、到期刷新，属性包与技能参数包按层数放大
	//（格挡触发的后续 buff，stance.go）。
	overlay int
	stacks  int
	// scriptRows 脚本挂 buff 时写的属性记录表行（非 HP；进面板来源，luabuff.go）
	// cmdSubs 脚本在 EventEffectRec 登记的命令号（COMMAND_*；命令驱动的 buffer_timer）
	// hits 计次型（EffectType 2）已计的事件数
	scriptRows []rolestate.BuffScriptRow
	cmdSubs    []int
	cmdLimit   int // EffectType 2 的事件次数上限（EffectTimer 当次数）
	hits       int
	// ctrl 受控标记：这项 buff 是命中受控的载体时非 nil（control.go）。
	ctrl *controlTag
	// ccmp / ccmpType 每拍的内力增减（BuffDefinition.CCMP / CCMPType；selfland.go buffTickMP）。
	ccmp     float64
	ccmpType int
	// cchp / cchpType 每拍的气血增减（BuffDefinition.CCHP / CCHPType；combatbuff.go buffTickFire）。
	cchp     float64
	cchpType int
	// periodMS 周期触发的间隔（EffectType=3 且 EffectTimer>0；0＝非周期），tickAt 下一拍
	// 的名义时刻（combatbuff.go）：到期与某一拍同刻时那一拍照发——官服三环套月 1 级
	// 4 秒 4 拍，第 4 拍与摘除同刻（队伍.pcapng 3040.416）。
	periodMS int
	tickAt   time.Time
}

// fightRelation fight_relation_rec 一行：对手对象 → 最近刷新时刻。
type fightRelation struct {
	target uint64
	at     time.Time
	// found 只有发现、还没交手的关系（索敌发现那一刻登记的，npcduel.go
	// npcFoundPlayer）：对手还在战斗态就不按空闲超时回收。
	found bool
}

// playerLive 玩家战斗生存态（combatState.mu 护；连接生命周期，不落库）。
type playerLive struct {
	ready       bool
	hp, maxHP   int
	sp, maxSP   int
	fp          int
	parry       int     // 格挡值（当前招架耐力）
	parryCredit float64 // 持架持续消耗的小数累积（parryvalue.go）
	// hitHP 淤血线（HitHP）：回血的上限，等于上限＝没有淤血。被玩家打中按实际掉血的
	// 一半下移（队伍.pcapng：6→3、9→4、4→2、2→1），脱战后随回血一起退回上限，
	// 打坐把它抬到血量（pvp.go / skill.go combatTick / sitcross.go）。
	// down：0 正常 / logicInjury 重伤 / logicDied 休克；downSeq 每次倒地 / 起身递增
	//（作废前一次的自动起身定时器）。
	hitHP   int
	down    int
	downSeq int
	// hpShown / hitShown 最近一次下发的血 / 淤血线比值：官服只在比值跨档时发 HPRatio /
	// HitHPRatio，数值帧（HP / HitHP）每次变化都发（队伍.pcapng 2916.118 / 2918.842 /
	// 2919.312 / 2921.646；pvp.go hpRatioChange / hitRatioChange）。
	hpShown, hitShown int32
	// hurtShown 重伤后的受击状态（State=hurt_spitout）还在身上：到点清空（pvp.go
	// injuryLingerEnd）；休克 / 起身也清。
	hurtShown bool
	// peerSeen 上次镜像给对端的公共生存值（线型字节；peermirror.go）。
	peerSeen map[string]string
	// attackBack 还击关系表（attack_back_rec）：打过我和最近一次的时刻，正当防卫的凭据
	//（pvp.go）。
	attackBack []attackBack
	// calmDelay 本场关系行的超时时长（玩家对手 10s / NPC 对手 5s；combatcore.go
	// playerCalm 排归位拍时记下，relationCalm 对拍用）。
	calmDelay    time.Duration
	logic        int
	fightAt      time.Time // 最近一次战斗活动（零值 = 非战斗）
	relations    []fightRelation
	hits         int       // 本次施放的累计命中数（脚本属性 Hits：逐击递增的公式用）
	combo        int       // 连击数（m24 10）：comboWindow 内连续命中累计
	comboAt      time.Time // 最近一次有效命中（零值 = 无连击）
	maxHits      int       // MaxHits：连击数的最高纪录（刷新才下发）
	attacker     uint64
	attackerName string
	buffs        []combatBuff
	// knocks 自进场以来被击退的累计次数（c78 的 N）；ctrlState 受控期间推着的 State
	//（空 = 没推；control.go）。
	knocks    int
	ctrlState string
	// moveUntil 受控位移窗口的截止（control.go knockPlayer）：窗口里带位移的受控不封行走——
	// 位移由受击者客户端演、落点靠它的行走上报；过了窗口照封（零 = 没在位移）。
	moveUntil time.Time
	// 受控位移在途（control.go knockPlayer；与 npcFighter 的同名三项同义）：knockPending 这一段还没到点，
	// knockFrom 这一段的起点、knockTo 它的终点——在途又挨了一段位移时，从这一段开始没上报过的从 knockTo
	// 算起，到点时按 knockFrom 判上报过没有。
	knockPending bool
	knockFrom    [4]float64
	knockTo      [4]float64
}

// npcCast NPC 一次起手。
type npcCast struct {
	skill  skilldata.Definition
	action string
	seq    int
	aux    uint64 // 技能脚本对象句柄（SelSkill 查询用）
}

// npcFighter NPC 战斗体（场景共享：同场景全部玩家看同一个；npcCatalog.combat）。
type npcFighter struct {
	mu       sync.Mutex
	handle   uint64
	spawn    npcfeed.Spawn
	scene    string
	pos      [4]float64 // 当前位（出生位起步，追击时推进）
	space    *attrspace.Space
	hp       int
	dead     bool
	deathAt  time.Time
	deathSeq int // 每次死亡递增：作废前一次死亡的脱战/清尸/重生定时器
	logic    int
	target   uint64 // 仇恨目标（玩家连接键，或 npcTargetNPC|战斗体句柄＝NPC；0 = 无）
	fightAt  time.Time
	wakeDue  bool // 锁定技受理时登记了交手、还手决策留到首击（combatcore.go lockEngageLocked）
	cast     *npcCast
	castSeq  int
	nextCast time.Time
	chaseAt  time.Time
	step     int
	buffs    []combatBuff
	hurtBy   map[uint64]bool // 近期攻击者（击杀归属）
	skills   []npcSkillRef   // 技能表（npcSkills 懒建）
	moving   bool            // 追击/回归中（State=run 已下发）
	// 受控位移（control.go）：knockbacks 自出生以来被击退的累计次数（c78 的 N，重生
	// 归零）；knockSeq 位移代次（到位回调防串，死亡 / 重生作废）。
	knockbacks int
	knockSeq   int
	// 受控位移期间客户端上报的落点（C2S m914 带对象句柄；control.go knockAdopted）：
	// knockOpen 可认的截止时刻（零 = 没在位移）、knockFrom / knockRange 起点与可认的
	// 距离、knockMove 回停止记录要的运动参数、knockAdopted 认过（到点不再落终点）；
	// knockPending / knockTo 这一段还在途（没认过落点、也没到点）与它的终点——在途又挨了
	// 一段位移时从它算起。
	knockOpen    time.Time
	knockFrom    [4]float64
	knockRange   float64
	knockMove    knockMoveParams
	knockAdopted bool
	knockPending bool
	knockTo      [4]float64
	// ctrlState 受控期间推着的 State（空 = 没推；control.go）。
	ctrlState string
	// luaData Lua 临时数据（nx_*_data；luahost.go；懒建）
	luaData map[string]script.DataEntry
	// luaBoxes Lua 容器视图缓存（ShopBox；luahost.go containerObject）
	luaBoxes map[string]script.Handle
	// catalog 所属场景目录（死亡态登记走它，monster.go；fighterFor 建体时挂上——
	// 不按场景名反查，目录按首次装载的键缓存，别名键会反查成另一份）
	catalog *npcCatalog
	// loot 死亡后挂接的怪物掉落箱（loot.go；f.mu 护；清尸/拾空/重生时清空）
	loot *npcLootBox
	// gather 采集点本轮刷新的次数簿记（lifegather.go；f.mu 护；重生时清）
	gather *gatherNodeState
	// duel NPC 对打状态（对手是 NPC 时的决策去重、受击方的格挡、脚本移动；
	// npcduel.go；f.mu 护；懒建）
	duel *npcDuel
	// bruise 淤血线（血量单位）：玩家打中后每击下移实际掉血的一半、不低于当前血，
	// HitHPRatio 给的就是它（combatcore.go noteHurtLocked）；0＝满血没建过。
	// 归位回满血 / 重生时清。f.mu 护。
	bruise float64
	// hpShown / hitShown 最近一次下发的血 / 淤血线比值（-1＝没发过）：比值没变不重发。
	hpShown, hitShown int32
	// tree 战斗决策的行为树 npc.melee（npcai.go；f.mu 护；首次决策时懒建）
	tree *behavior.Tree[*npcBrain]
}

// combatFrame 带可见性标记的下行帧：private 只发攻击者本人，public 同时
// 广播给同场景看得见该 NPC 的其它玩家。
//
// who / toSelf / toPeers 是玩家主体的帧（pvp.go：受击的玩家、官服给旁人看的
// 状态帧）：本人（audience）照收，主体 who 自己也收（toSelf——它才是受击者，
// m24 17 / m18 这些关于它的公共帧要进它自己的线路），互见的对端收（toPeers，
// 跳过 audience 与主体本人）。机器人主体不转对端（它的出口 botmirror.go 自己
// 会转）。who 为空＝老口径：公共帧只随 NPC 主体的可见性广播。
//
// noMirror（control.go victimFrame）：主体是机器人时不走它的出口，直接发给其余对端——
// 出口只转白名单里的帧（位移记录 0x21 不在内），而受众在帧汇下发时已经直收到一份，
// 经出口转的帧会再给它一遍。
type combatFrame struct {
	data     []byte
	private  bool
	who      *Player
	toSelf   bool
	toPeers  bool
	noMirror bool
}

// damageSource 一次伤害的来源描述（m24 17 的技能段）。
type damageSource struct {
	skill   string
	class   string // SkillNormal / SkillLock / Buffer
	crit    bool
	parried bool
	byBuff  bool
}

// ---- 事件队列 ----

type combatEvent struct {
	at  time.Time
	seq int
	run func()
}

type combatQueue struct {
	mu     sync.Mutex
	events []combatEvent
	seq    int
}

func (q *combatQueue) push(at time.Time, run func()) {
	q.mu.Lock()
	q.seq++
	heap.Push(q, combatEvent{at: at, seq: q.seq, run: run})
	q.mu.Unlock()
}

// drain 取出到期事件（at <= now）。
func (q *combatQueue) drain(now time.Time) []combatEvent {
	q.mu.Lock()
	defer q.mu.Unlock()
	var out []combatEvent
	for len(q.events) > 0 && !q.events[0].at.After(now) {
		out = append(out, heap.Pop(q).(combatEvent))
	}
	return out
}

func (q *combatQueue) Len() int { return len(q.events) }
func (q *combatQueue) Less(i, j int) bool {
	if !q.events[i].at.Equal(q.events[j].at) {
		return q.events[i].at.Before(q.events[j].at)
	}
	return q.events[i].seq < q.events[j].seq
}
func (q *combatQueue) Swap(i, j int) { q.events[i], q.events[j] = q.events[j], q.events[i] }
func (q *combatQueue) Push(x any)    { q.events = append(q.events, x.(combatEvent)) }
func (q *combatQueue) Pop() any {
	old := q.events
	n := len(old)
	event := old[n-1]
	q.events = old[:n-1]
	return event
}

// after 战斗时钟上的一次性事件（时长常量都是 time.Duration 类型，见上方
// 常量区）。
func (s *Server) after(d time.Duration, run func()) {
	s.combatQ.push(combatNow().Add(d), run)
}

// CombatPump 推进一次战斗事件（到点事件依次执行；测试手动驱动）。
func (s *Server) CombatPump() {
	for _, event := range s.combatQ.drain(combatNow()) {
		func() {
			defer func() {
				if r := recover(); r != nil {
					s.trace("combat: 事件处理异常已兜住: %v", r)
				}
			}()
			event.run()
		}()
	}
	// 大轻功两池 200ms 步进泵（qinggongland.go；与事件同在事件循环上）。
	s.qingGongPump(combatNow())
}

func (s *Server) combatPumpLoop() {
	ticker := time.NewTicker(combatPumpStep)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			// 战斗事件读玩家状态、写面板缓存（npcThink / npcResolveHit /
			// resolveSkillHit / channelTick）：与定时器同口径投回事件循环，
			// 不在泵协程上碰玩家（serialize.go）。
			s.onEventLoop(s.CombatPump)
		case <-s.pumpDone:
			return
		}
	}
}

// ---- 对象视图（nx_* 面） ----

// playerHandle 玩家句柄。
func playerHandle(pl *Player) script.Handle {
	return script.Handle{Kind: script.KindPlayer, ID: persistKey(pl.Conn1, pl.Conn2)}
}

// npcHandle NPC 句柄。
func npcHandle(f *npcFighter) script.Handle {
	return script.Handle{Kind: script.KindNPC, ID: f.handle}
}

// ---- 玩家对象视图 ----

type playerObject struct {
	s  *Server
	pl *Player
}

func (o *playerObject) Type() int      { return int(script.KindPlayer) }
func (o *playerObject) Config() string { return o.pl.Name }

// live 玩家运行态属性（生存值/逻辑态/当前技能）。
func (o *playerObject) live(name string) (script.Value, bool) {
	st := &o.pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	o.s.ensureLiveLocked(st, o.pl)
	live := &st.live
	switch name {
	case "HP":
		return script.Int(int64(live.hp)), true
	case "MaxHP":
		return script.Int(int64(live.maxHP)), true
	case "MP":
		return script.Int(int64(st.mp)), true
	case "MaxMP":
		return script.Int(int64(playerMaxMP(o.pl))), true
	case "SP":
		return script.Int(int64(live.sp)), true
	case "MaxSP":
		return script.Int(int64(live.maxSP)), true
	case "FP":
		return script.Int(int64(live.fp)), true
	case "ParryValue":
		return script.Int(int64(live.parry)), true
	case "MaxParry":
		return script.Int(int64(o.s.parryValueTotal(o.pl))), true
	case "LogicState":
		return script.Int(int64(live.logic)), true
	case "Hits":
		return script.Int(int64(live.hits)), true
	case "InParry":
		o.pl.parryMu.Lock()
		parrying := o.pl.parrying
		o.pl.parryMu.Unlock()
		return script.Bool(parrying), true
	case "CurSkillID":
		return script.String(st.curSkill), true
	case "CurSkill":
		if st.curSkill == "" || st.skillObj == 0 {
			return script.Nil(), false
		}
		return script.Ref(script.Handle{Kind: script.KindHelper, Helper: script.HelperSkill, ID: st.skillObj}), true
	case "TargetSkill":
		if st.targetSkill == 0 {
			return script.Nil(), false
		}
		return script.Ref(script.Handle{Kind: script.KindHelper, Helper: script.HelperSkill, ID: st.targetSkill}), true
	}
	return script.Nil(), false
}

func (o *playerObject) Query(name string) (script.Value, bool) {
	// 静态与条件属性不碰战斗面板（ensureLiveLocked 首次会懒加载全量内功与 buff
	// 目录，在 50ms 脚本调用预算内不应被 Type / Sex 一类查询触发）。
	switch name {
	case "Type":
		return script.Int(int64(script.KindPlayer)), true // TYPE_PLAYER（脚本 nx_query_property(target, "Type")）
	case "Name":
		return script.String(o.pl.Name), true
	case "Dead":
		// 休克（pvp.go）；重伤不算 Dead。
		st := &o.pl.combat
		st.mu.Lock()
		defer st.mu.Unlock()
		return script.Int(int64(btoi(st.live.ready && st.live.down == logicDied))), true
	}
	if v, ok := o.condProp(name); ok {
		return v, true
	}
	if v, ok := o.facultyProp(name); ok { // 修炼族静态属性（修为 / 主修炼位进度 / 当前经脉）
		return v, true
	}
	if v, ok := o.live(name); ok {
		return v, true
	}
	if value, ok := o.s.playerPanel(o.pl)[name]; ok {
		return script.Float(value), true
	}
	return script.Nil(), false
}

// condProp 物品脚本的条件开包（item/box/*，tools/boxgen 生成）按它分支的玩家状态：
// 统一取值面（condview.go，经 triggerProp）上的四个数值属性——Sex / PowerLevel /
// GameStep，VipStatus（名俊是否在期：玩家自己的名俊卡 / gm vip，或全服开关
// NINEYIN_LIVEPOINT_VIP＝全员名俊；vip.go vipActiveOf）；门派三件也走它（存档
// rolestate.SchoolState：无门派是空串——按门派分支的箱无门派不开，不白扣件）。
// 只放这几个名字出来：脚本按类型取值，别的属性不在这个面上（取不到＝脚本里的
// 「判不了」）。
func (o *playerObject) condProp(name string) (script.Value, bool) {
	switch name {
	case "Sex", "PowerLevel", "GameStep", "VipStatus":
		if v, ok := o.s.triggerProp(o.pl, name); ok {
			n, _ := strconv.ParseInt(v, 10, 64)
			return script.Int(n), true
		}
	case "School", "Force", "NewSchool":
		if v, ok := o.s.triggerProp(o.pl, name); ok {
			return script.String(v), true
		}
	}
	return script.Nil(), false
}

// Set 可写运行态（HP/MP/SP/FP/ParryValue/LogicState），变化即推帧。
func (o *playerObject) Set(name string, v script.Value) bool {
	st := &o.pl.combat
	st.mu.Lock()
	o.s.ensureLiveLocked(st, o.pl)
	live := &st.live
	b := newFrameBuilder(o.pl)
	switch name {
	case "HP":
		if live.down != 0 {
			// 倒地的人（重伤 / 休克，pvp.go）不掉血也不回血：脚本回血（buff / 物品）不改它，
			// 免得出现「血回上来了、人还躺着」。
			st.mu.Unlock()
			return true
		}
		// 回血吃淤血线（pvp.go）：脚本回血最多回到线上。
		live.hp = clampInt(int(v.Number()), 0, bruiseLine(live))
		if r, ok := live.hpRatioChange(); ok {
			b.prop("HPRatio", entergen.Int32Value(r))
		}
		b.prop("HP", entergen.Int32Value(int32(live.hp)))
	case "MP":
		st.mp = clampInt(int(v.Number()), 0, playerMaxMP(o.pl))
		b.prop("MPRatio", entergen.Int32Value(mpRatio(st.mp, playerMaxMP(o.pl))))
		b.prop("MP", entergen.Int32Value(int32(st.mp)))
	case "SP", "FP":
		if live.down == logicDied {
			// 休克的人血 / 蓝 / 怒归零（官服 3132.010：SP=0 MPRatio=0）：脚本加不回来。
			st.mu.Unlock()
			return true
		}
		if name == "SP" {
			live.sp = clampInt(int(v.Number()), 0, live.maxSP)
			b.prop("SP", entergen.Int32Value(int32(live.sp)))
		} else {
			live.fp = clampInt(int(v.Number()), 0, live.maxSP)
			b.prop("FP", entergen.Int32Value(int32(live.fp)))
		}
	case "ParryValue":
		live.parry = clampInt(int(v.Number()), 0, int(o.s.parryValueTotal(o.pl)))
		b.prop("ParryValue", entergen.Int32Value(int32(live.parry)))
	case "LogicState":
		live.logic = int(v.Number())
		if live.logic == logicNormal {
			live.fightAt = time.Time{}
		}
		b.prop("LogicState", entergen.ByteValue(byte(live.logic)))
	default:
		st.mu.Unlock()
		return false
	}
	st.mu.Unlock()
	o.s.sendFrames(o.pl, b.frames)
	return true
}

func (o *playerObject) Position() ([4]float64, bool) { return o.pl.roleState.Position, true }

// ---- NPC 对象视图 ----

type npcObject struct {
	s *Server
	f *npcFighter
}

func (o *npcObject) Type() int      { return int(script.KindNPC) }
func (o *npcObject) Config() string { return o.f.spawn.ConfigID }
func (o *npcObject) Script() string { return o.f.spawn.Script }

func (o *npcObject) Query(name string) (script.Value, bool) {
	f := o.f
	f.mu.Lock()
	defer f.mu.Unlock()
	switch name {
	case "HP":
		return script.Int(int64(f.hp)), true
	case "Type":
		return script.Int(int64(script.KindNPC)), true // TYPE_NPC
	case "ConfigID":
		return script.String(f.spawn.ConfigID), true
	case "Script":
		return script.String(f.spawn.Script), true
	case "WorldDropID":
		return script.String(strings.TrimSpace(f.spawn.Template["WorldDropID"])), true
	case "CantAttack":
		return script.Int(int64(btoi(passive(f.spawn)))), true
	case "Once":
		return script.Int(int64(btoi(f.spawn.Once))), true
	case "Monster":
		return script.Int(int64(btoi(f.spawn.Monster))), true
	case "Level":
		if f.spawn.Combat != nil {
			if lv := f.spawn.Combat.Int("Level"); lv > 0 {
				return script.Int(int64(lv)), true
			}
		}
		if lv, err := strconv.Atoi(strings.TrimSpace(f.spawn.Template["Level"])); err == nil && lv > 0 {
			return script.Int(int64(lv)), true
		}
		return script.Int(1), true
	case "Dead":
		return script.Int(int64(btoi(f.dead))), true
	case "LogicState":
		return script.Int(int64(f.logic)), true
	case "StopAI":
		return script.Int(0), true
	case "CurSkillID":
		if f.cast == nil {
			return script.String(""), true
		}
		return script.String(f.cast.skill.ID), true
	case "CurSkillTarget", "SelSkill":
		if f.cast == nil {
			return script.Nil(), false
		}
		if name == "SelSkill" {
			return script.Ref(script.Handle{Kind: script.KindHelper, Helper: script.HelperSkill, ID: f.cast.aux}), true
		}
		if pl := o.s.playerByKey(f.target); pl != nil {
			return script.Ref(playerHandle(pl)), true
		}
		return script.Nil(), false
	}
	if value, ok := f.propValueLocked(name); ok {
		return script.Float(value), true
	}
	return script.Nil(), false
}

func (o *npcObject) Set(name string, v script.Value) bool {
	f := o.f
	f.mu.Lock()
	defer f.mu.Unlock()
	switch name {
	case "HP":
		f.hp = clampInt(int(v.Number()), 0, f.maxHPLocked())
	case "LogicState":
		f.logic = int(v.Number())
		if f.logic == logicNormal {
			f.fightAt = time.Time{}
			f.target = 0
		}
	default:
		return false
	}
	return true
}

func (o *npcObject) Position() ([4]float64, bool) {
	o.f.mu.Lock()
	defer o.f.mu.Unlock()
	return o.f.pos, true
}

// ---- 辅助对象（技能/buff）视图 ----

// auxObject 技能或 buff 对象：技能只读（定义的字段），buff 可写（脚本
// nx_set_property 设 Level/LifeTime 等）并带记录表（DirectPropertyRec 等）。
type auxObject struct {
	mu      sync.Mutex
	kind    script.Helper
	config  string
	script  string // LuaScript（钩子脚本）
	def     skilldata.Definition
	props   map[string]script.Value
	records map[string][][]script.Value
	owner   script.Handle               // 技能：施法者；buff：Sender
	data    map[string]script.DataEntry // Lua 临时数据（nx_*_data；luahost.go；懒建）
}

func (o *auxObject) Type() int      { return int(script.KindHelper) }
func (o *auxObject) Config() string { return o.config }
func (o *auxObject) Script() string { return o.script }
func (o *auxObject) Position() ([4]float64, bool) {
	return [4]float64{}, false
}

func (o *auxObject) Query(name string) (script.Value, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.queryLocked(name)
}

// queryLocked 属性查询（调用方持 o.mu）：Sender → 可写属性表 → 技能静态
// 包列。锁内只调同样不加锁的 staticLocked（调加锁的 SkillStatic 会自锁）。
func (o *auxObject) queryLocked(name string) (script.Value, bool) {
	if name == "Sender" && o.owner.Valid() {
		return script.Ref(o.owner), true
	}
	if v, ok := o.props[name]; ok {
		return v, true
	}
	if name == "ConfigID" {
		return script.String(o.config), true // 技能对象也按属性给（脚本 nx_query_property(skill, "ConfigID")）
	}
	if o.kind == script.HelperSkill {
		return o.staticLocked(o.def, name)
	}
	return script.Nil(), false
}

func (o *auxObject) Set(name string, v script.Value) bool {
	if o.kind != script.HelperBuffer {
		return false
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.props[name] = v
	return true
}

// SkillStatic 技能静态包列（官服 Lua 按源表列名取技能对象属性）。
func (o *auxObject) SkillStatic(staticData int, column string) (script.Value, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.staticLocked(o.def, column)
}

// staticLocked 静态包列取值（调用方持 o.mu）。
func (o *auxObject) staticLocked(d skilldata.Definition, column string) (script.Value, bool) {
	switch column {
	case "EffectType":
		return script.Int(int64(d.EffectType)), true
	case "DamageType":
		return script.Int(int64(d.DamageType)), true
	case "IsDamage":
		return script.Int(int64(d.IsDamage)), true
	case "TargetType":
		return script.Int(int64(d.TargetType)), true
	case "LockType":
		return script.Int(int64(btoi(d.Lock.OK))), true
	case "LockSrcTime":
		return script.Int(int64(d.Lock.SrcTime)), true
	case "LockTargetTime":
		return script.Int(int64(d.Lock.TargetTime)), true
	case "LockRatio":
		return script.Int(int64(d.Lock.Ratio)), true
	case "LuaScript":
		return script.String(d.LuaScript), true
	case "TaoLu":
		return script.String(d.TaoLu), true
	case "CoolDownCategory":
		return script.Int(int64(d.CoolDownCategory)), true
	case "MinVarPropNo":
		return script.Int(int64(d.VarPropNo)), true
	case "Level":
		return script.Int(int64(d.Level)), true
	case "Hits", "HitCount":
		return script.Int(int64(d.HitCount)), true
	case "AConsumeMP":
		return script.Int(int64(d.Consume.MP)), true
	case "PConsumeMP":
		return script.Float(d.Consume.PercentMP), true
	}
	return script.Nil(), false
}

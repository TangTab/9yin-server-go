package fssoloworld

// skill.go C2S msg211 技能施放受理链（官服女号抓包逐帧定版，
// E:\Game\9yin\9yin-server-go2\资料\初始账号登陆-完整引导-女.pcapng 8032 线
// 197~398s 共 41 次施放）。技能配置来自 tools/datagen skill 构建产物
//（internal/skilldata 联查），本文件只管流程与帧序。
//
// 受理形态（按技能静态包与距离分流）：
//
//	普通技（SkillNormal）      [清扫] → CurSkillID → [CurSkillTarget] →
//	                          [CurSkillCanNoLimit=1] → 冷却行
//	                          → [MPRatio/MP] → 0x1F → m337 → m20
//	                          （CurSkillCanNoLimit 只在静态包 NoLimit=1 时发）
//	锁定技（SkillLock）直收带内 [清扫] → CurSkillID → CurSkillTarget → m284 →
//	                          冷却行 → MPRatio/MP → 0x1F → LastWGHit →
//	                          m24 目标 40 → m19 → CantMove/CantParry=1
//	锁定冲锋技带外             暂存簇（skillrush.go）：CurSkillID → [CurIsAirSkill=4] →
//	                          CurSkillTarget → m25 → PauseSkill → m707[15]；进带上报再发
//	                          c61 授予簇，m212 到位发落地簇
//	锁定冲锋技带内             受理即授（不等客户端的接近上报）：CurSkillID →
//	                          CurSkillTarget → c61 → CantMove/CantParry=1 → 冷却行 →
//	                          MPRatio/MP → m707[15]
//	范围点地冲锋技（带地面点） 领头 0x1F/m337 朝地面点 → CurSkillID → [c61 授予簇 →
//	                          m707[15]]，或直收簇（m20 尾带地面点）
//	闪击通道技（skillflash.go） [清扫] → CurSkillID → CurSkillTarget → 锁态链 →
//	                          冷却行 → 0x1F → m337 → m20（怒气不预扣，逐波扣）
//	超距（非冲锋）             [清扫] → m24 目标 80 [目标位 + 朝向]
//
// 闸门（顺序即官服语义）：
//	  - 出招进行中再按 → m707[9000+33]（其他技能正在使用中）；
//	  - 闪击通道技怒气不够扣一次 → 零应答（连清扫帧都没有）；
//	  - 冷却中 → 零应答（skillcooldown.go；客户端按冷却表自行拦键）；
//	  - MP 不足 → m707[9000+21]；
//	  - 需目标而无目标 → m707[9000+30]。
// 结果码 = 9000 + lua/skill/skill_error_define.lua 的 USESKILL_RESULT_*。
//
// 本阶段不含命中/伤害结算（需 NPC 战斗态：HP、仇恨、死亡），收招只清
// CurSkillID 与 CantMove/CantParry。

import (
	"encoding/binary"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

// C2S 自定义消息号。
const (
	clientCustomUseSkill     int32 = 211 // 技能施放
	clientCustomItemSkill    int32 = 270 // 技能道具施放（任务技能）[技能名]
	clientCustomDashLanding  int32 = 212 // 冲锋到位申报 [x, y, z, 朝向, 尾 1=冲刺/0=步行]
	clientCustomRushApproach int32 = 220 // 冲锋接近上报 [x, y, z, 朝向]
)

// 结果码 = useSkillResultBase + USESKILL_RESULT_*（skill_error_define.lua）。
// m211 链走 m707[码]；m270 技能道具链的多数拒绝是提示消息 m1[2,"码"]
// （女号包 721~815s 任务技能段 237 次施放的统计）。
const (
	useSkillResultBase              = 9000
	useSkillResultHPLess            = 20 // 气血不足
	useSkillResultMPLess            = 21 // 能量不足
	useSkillResultNoTarget          = 30 // 没有选择技能使用目标
	useSkillResultOtherSkillHitting = 33 // 其他技能正在使用中
	useSkillResultCooldown          = 9  // 技能在冷却中（m270：m1[2,"9009"]）
	useSkillResultTargetDead        = 16 // 对象已死亡（m270：m707[9016]）
	useSkillResultSPLess            = 22 // 战意不足
	// useSkillResultHitStun 受击硬直中：定义文件无此码，抓包 725.942 被击
	// （atkhit3）后 80ms 施放任务技能即回 m1[2,"9023"]。
	useSkillResultHitStun = 23
	// useSkillResultTooNear / TooFar 目标过滤距离错误（skill_error_define.lua 40 / 41）。
	useSkillResultTooNear = 40
	useSkillResultTooFar  = 41
	// useSkillStateNoTarget m270 无目标时紧跟 m1[2,"9030"] 的 m707（抓包
	// 722.992）。
	useSkillStateNoTarget = 7
	// useSkillStateStaged 暂存受理确认（m707[15]，抓包 206.558）。
	useSkillStateStaged = 15
	// useSkillResultDodged 目标闪避（抓包 226.276：锁定技被闪后的 m707[14]）。
	useSkillResultDodged = 14
)

// 出招锁缺省时长（抓包实测：普攻 473ms 收招；其余技能取流程包
// LockBuffTime 或锁定包 LockSrcTime）。
var (
	defaultNormalLockMS = rule.Int("Skill", "DefaultNormalLockTime", "MS", 500, "普通技受理后的锁定时长缺省")
	// rushDirectBandExtra 锁定技直收带 = castRange + 此值（抓包 2.41m 直收、
	// 5.34m 暂存）。
	rushDirectBandExtra = rule.Float("Skill", "RushDirectBandExtra", "Value", 0.5, "锁定技直收带 = castRange + 此值（抓包 2.41m 直收、 5.34m 暂存）")
	// defaultQingGongPoint 轻功点上限/初值（登录面板 QingGongPoint=150）。
	defaultQingGongPoint = rule.Int32("QingGong", "PoolBaseMax", "Value", 150, "轻功点上限/初值（登录面板 QingGongPoint=150）")
)

// combatNow 战斗会话时钟（冷却/闸门判定用；测试可替换）。收招等定时器
// 仍走真实时钟。
var combatNow = time.Now

// combatState 玩家战斗会话态（连接生命周期，不落库）。
type combatState struct {
	mu        sync.Mutex
	cooldowns []cooldownRow
	lastTaoLu string // 上一次受理技能的套路（换套路共享冷却闸）
	curSkill  string // 进行中的技能（空 = 无）
	castSkill string // 本次施放的技能号（命中引擎清了 curSkill 之后收招钩子还要它；luaskill.go）
	curTarget uint64 // 最近一次下发的 CurSkillTarget（0 = None）
	castSeq   int    // 施放序号（收招定时器防串）
	locked    bool   // CantMove/CantParry 置位中（锁定义簇 / 冲锋在途）
	staged    *stagedRush

	// tgtCount 各招上次下发的技能行 CurTargetCount（官服只在值变时发：队伍.pcapng A 线全量 31 帧
	// 逐一吻合；自身落点用它判「首次」——selfland.go。普通技照旧每次首击都发，只在这里记值）。
	tgtCount map[string]int32
	// trigCD 事件触发的引擎内冷却（bufftrigger.go）：行键 → 可再触发的时刻。st.mu 护。
	trigCD map[string]time.Time
	// trigCount 事件触发的计次（Count=N 的行）：行键 → 已计几次。st.mu 护。
	trigCount map[string]int
	// rushDash 冲锋在途（c61 已发、未落地）：期间的行进上报不回显（moveecho.go）。
	rushDash bool
	// rushSync 待发的冲刺同步条目（与下一条本人回显同帧下发）及其兜底单发定时器
	//（夹具时钟下定时器句柄为 nil）。
	rushSync   *entergen.AllDestEntry
	rushSyncAt *time.Timer
	// castAir 本次施放过空中形态（受理簇带过 CurIsAirSkill=4）：收招清 CurSkillID 后补 CurIsAirSkill=0。
	castAir bool
	// canNoLimit 本次施放受理时带了 CurSkillCanNoLimit=1（静态包 NoLimit：施法中不锁
	// 行动）：清 CurSkillID 的那一帧之后紧跟复位（takeCanNoLimit）。
	canNoLimit bool
	// channel 进行中的闪击通道（skillflash.go；nil = 无）。
	channel *channelState
	// selected 最近一次选靶（msg431）；m211 不带目标时回落。
	selected uint64
	// mpCredit/hpCredit 回复小数累积（站立五维公式速率）；qinggong 轻功点。
	mp       int
	mpReady  bool
	mpCredit float64
	hpCredit float64
	qinggong int
	// qinggongGJ 高阶轻功值池（大轻功链动作 20..25 扣它；独立于普通轻功值——
	// 扣错池会让两条同涨同跌）。回复 5 点/秒 200ms 步进（qinggong.go 泵）；
	// qinggongGJReady 首拍按上限（150＋层×20）置满。
	qinggongGJ      int
	qinggongGJReady bool
	// qgRegenNextAt / qgSitNextAt 两池 200ms 步进回复与打坐 2 秒加成的下一拍
	//（qinggongland.go qingGongPump；零值＝未排）；qgNotified 点数帧去重水位。
	qgRegenNextAt time.Time
	qgSitNextAt   time.Time
	qgNotified    map[string]int
	// qgRegenAcc 普通池回复的步数累计（满 qgRegenTickSteps 步＝3 秒回一档，官服分档）。
	qgRegenAcc int
	// rageRegen 怒气自动回复/秒（gmdebug.go gm rage；0 = 关闭）。
	rageRegen int
	// selfBuff 施放期间挂在玩家身上的自身 buff（技能事件包；收招时摘）。
	selfBuff *activeSelfBuff
	// buffSlots 身上通用 buff 占用的 BufferInfo 槽（槽号 → buff ConfigID；
	// buffpanel.go：取第一个空槽，摘除时释放）。
	buffSlots map[int]string
	// stance 在身的架招（出架招时记下主 buff 的 ConfigID；格挡成功时按它找后续 buff，
	// stance.go）。状态型只作索引：用时仍在战斗列表里核一遍在不在；效果型没有 buff，
	// 认这个记录本身。stanceLevel 是出招时的招式等级（后续 buff 的逐级行用）。
	stance      string
	stanceLevel int
	// normalSteps 技能 ID → 连招动作轮转下标（流程包 HitAction 列表；按
	// 技能各自轮转——别的技能施放不推进普攻的连招序号）。
	normalSteps map[string]int
	// live 战斗生存态 + 当前技能的脚本对象句柄（combat.go）。
	live        playerLive
	skillObj    uint64
	targetSkill uint64
	// calmAt 已排的脱战检查时刻（零值 = 无；combatcore.go armCalmLocked）。
	calmAt time.Time
}

// takeCanNoLimit 本次施放带 CurSkillCanNoLimit=1 且尚未复位：取走标记，调用方
// 紧跟着清 CurSkillID 的那一帧发 CurSkillCanNoLimit=0（官服末击收招：
// CurSkillID="" → CurSkillCanNoLimit=0，挑战包 tjj07 449.235；调用方持 st.mu）。
func (st *combatState) takeCanNoLimit() bool {
	if !st.canNoLimit {
		return false
	}
	st.canNoLimit = false
	return true
}

// skillCast m211 / m270 解码结果。
//
//	[211, 技能, x, y, z, 朝向, 0, 0, 0, "", [目标, 目标x, 目标y, 目标z]]
//	[270, 技能]
//
// item = m270 技能道具施放（任务技能）：消息不带坐标与目标，坐标取玩家
// 的服务端位置、目标回落最近选靶，两条入口此后走同一条受理链。
type skillCast struct {
	skill       string
	x, y, z     float32
	orient      float32
	groundX     float32
	groundY     float32
	groundZ     float32
	hasGround   bool
	targetID    uint32
	targetOwner uint32
	targetX     float32
	targetY     float32
	targetZ     float32
	hasTarget   bool
	item        bool
}

func (c skillCast) targetKey() uint64 {
	return uint64(c.targetID) | uint64(c.targetOwner)<<32
}

// finiteFloat TVarList 数值取有限 float32（f32/f64 双型）。
func finiteFloat(value entergen.CustomInboundValue) (float32, bool) {
	number, ok := customFloat(value)
	if !ok || math.IsNaN(number) || math.IsInf(number, 0) || math.Abs(number) > 100000 {
		return 0, false
	}
	return float32(number), true
}

// parseSkillCast m211 值表解码（短式 10 值 / 长式 14 值）。
func parseSkillCast(values []entergen.CustomInboundValue) (skillCast, bool) {
	var cast skillCast
	if len(values) < 6 || values[0].Type != 2 || values[0].Int32 != clientCustomUseSkill || values[1].Type != 6 {
		return cast, false
	}
	cast.skill = strings.TrimSpace(values[1].Text)
	if cast.skill == "" {
		return cast, false
	}
	var coords [4]float32
	for i := range coords {
		value, ok := finiteFloat(values[2+i])
		if !ok {
			return cast, false
		}
		coords[i] = value
	}
	cast.x, cast.y, cast.z, cast.orient = coords[0], coords[1], coords[2], coords[3]
	if len(values) >= 9 {
		gx, okX := finiteFloat(values[6])
		gy, okY := finiteFloat(values[7])
		gz, okZ := finiteFloat(values[8])
		if okX && okY && okZ && (gx != 0 || gy != 0 || gz != 0) {
			cast.groundX, cast.groundY, cast.groundZ, cast.hasGround = gx, gy, gz, true
		}
	}
	if len(values) >= 11 && values[10].Type == 8 {
		cast.targetID = binary.LittleEndian.Uint32(values[10].Raw[:])
		cast.targetOwner = binary.LittleEndian.Uint32(values[10].Raw[4:])
		cast.hasTarget = cast.targetKey() != 0
		if len(values) >= 14 {
			cast.targetX, _ = finiteFloat(values[11])
			cast.targetY, _ = finiteFloat(values[12])
			cast.targetZ, _ = finiteFloat(values[13])
		}
	}
	return cast, true
}

// ---- 帧构造小件（纯函数，测试可直调） ----

// frameBuilder 帧簇累加器：首个编码错误即止，调用方统一判错。ident=玩家
// wire ident（newFrameBuilder 按会话注入；零值回落 fork 固定身份——测试直构）。
type frameBuilder struct {
	frames [][]byte
	err    error
	ident  wireIdent
}

// newFrameBuilder 会话帧簇（ident 取玩家当前值）。
func newFrameBuilder(pl *Player) *frameBuilder {
	return &frameBuilder{ident: pl.wireIdent()}
}

// playerIdent 累加器 ident。
func (b *frameBuilder) playerIdent() wireIdent { return b.ident.orFixed() }

func (b *frameBuilder) add(frame []byte, err error) {
	if b.err != nil {
		return
	}
	if err != nil {
		b.err = err
		return
	}
	b.frames = append(b.frames, frame)
}

// prop 单属性 0x10 帧（玩家对象）。
func (b *frameBuilder) prop(name string, value entergen.PropertyValue) {
	ident := b.playerIdent()
	frame, err := entergen.ObjectPropertyFrame(ident.objectID, ident.ownerID, 0,
		[]entergen.IndexedProperty{entergen.NamedProperty(name, value)})
	b.add(frame, err)
}

// custom 0x1E 自定义帧。
func (b *frameBuilder) custom(messageID int32, values ...entergen.CustomValue) {
	frame, err := entergen.CustomMessageFrame(messageID, values...)
	b.add(frame, err)
}

// location 玩家 0x1F 位置帧。
func (b *frameBuilder) location(x, y, z, orient float32) {
	ident := b.playerIdent()
	b.add(entergen.LocationFrame(ident.objectID, ident.ownerID, x, y, z, orient), nil)
}

// selfValue 玩家对象值（自定义消息里的自身 obj）。
func (b *frameBuilder) selfValue() entergen.CustomValue {
	ident := b.playerIdent()
	return entergen.CustomObject(ident.objectID, ident.ownerID)
}

// targetValue 对象键 → 对象值（0 = None）。
func targetValue(key uint64) entergen.CustomValue {
	return entergen.CustomObject(uint32(key), uint32(key>>32))
}

// towardOrient 自 (x,z) 指向目标 (tx,tz) 的朝向 atan2(dx, dz)。
func towardOrient(x, z, tx, tz float64) float32 {
	return float32(math.Atan2(tx-x, tz-z))
}

// normalizeOrient 朝向折到 [0, 2π)。
func normalizeOrient(orient float32) float32 {
	value := float64(orient)
	for value < 0 {
		value += 2 * math.Pi
	}
	for value >= 2*math.Pi {
		value -= 2 * math.Pi
	}
	return float32(value)
}

// mpRatio 官服 MPRatio 口径（截断：52/55 → 94）。
func mpRatio(mp, maxMP int) int32 {
	if maxMP <= 0 {
		return 0
	}
	return int32(mp * 100 / maxMP)
}

// mpRegenPerSecond 站立 MP 回复速率：五维公式（罡气每 5 秒 +0.2 蓝，
// 官方逐点表——entergen.MPRegenPerSecond 同源；面板 Add 列同速）。
// 旧口径 ceil(上限/10)/2 随上限缩放，上限抬高后回复过快（病灶）。
func mpRegenPerSecond(pl *Player) float64 {
	_, _, _, _, spi := entergen.EffectiveFive(pl.roleState, derefBookOrZero(runningBookOf(&pl.roleState)))
	return entergen.MPRegenPerSecond(spi)
}

// hpRegenPerSecond 站立 HP 回复速率：体魄每 5 秒 +0.07 生命（同表）。
func hpRegenPerSecond(pl *Player) float64 {
	_, sta, _, _, _ := entergen.EffectiveFive(pl.roleState, derefBookOrZero(runningBookOf(&pl.roleState)))
	return entergen.HPRegenPerSecond(sta)
}

// ---- 技能配置入口 ----

var skillCatalogCache struct {
	mu      sync.Mutex
	loaded  bool
	catalog *skilldata.Catalog
	err     error
}

// skillDataRoots 技能产物数据根候选：数据根（npcfeed.ResolveRoot：
// NINEYIN_DATA_ROOT / 部署 Res / 仓库 testdata）之后再补仓内相对候选。
func skillDataRoots() []string {
	return skillDataRootsOf(npcfeed.ResolveRoot())
}

// skillDataRootsOf 同上，数据根由调用方给——手里已有的不必再探（取值面：
// condview.go，一个取值面只解析一次数据根）。
func skillDataRootsOf(root string) []string {
	var roots []string
	if root != "" {
		roots = append(roots, root)
	}
	return append(roots, "testdata", "../testdata", "../../testdata")
}

// skillCatalog 技能配置目录（进程级缓存）：首个含产物的数据根胜出；全缺
// 返回 nil（调用方按技能不可用处理，只 trace 一次不刷屏）。
func (s *Server) skillCatalog() *skilldata.Catalog {
	skillCatalogCache.mu.Lock()
	defer skillCatalogCache.mu.Unlock()
	if !skillCatalogCache.loaded {
		skillCatalogCache.loaded = true
		for _, root := range skillDataRoots() {
			catalog, err := skilldata.Load(root)
			if err == nil {
				skillCatalogCache.catalog = catalog
				s.trace("skill catalog loaded from %s", root)
				break
			}
			skillCatalogCache.err = err
		}
		if skillCatalogCache.catalog == nil {
			s.trace("skill catalog unavailable: %v（go run ./tools/datagen skill 构建）", skillCatalogCache.err)
		} else {
			// View40 技能行（skillrows.go）与 View41 普攻容器（normalattack.go）的数据面：
			// 目录有了才登记。
			entergen.SetSkillRowSource(s.skillRowInfo)
			entergen.SetNormalAttackRowSource(s.normalAttackRowIDs)
		}
	}
	return skillCatalogCache.catalog
}

// skillDefinition 按 ConfigID 取生效技能定义（等级取玩家已学等级，未学按 1 级；
// 叠加当前装备 / buff 的 skillpack 参数修改及面板内部倍率，不污染目录缓存）。
func (s *Server) skillDefinition(pl *Player, id string) (skilldata.Definition, bool) {
	catalog := s.skillCatalog()
	if catalog == nil {
		return skilldata.Definition{}, false
	}
	level := 1
	if pl != nil {
		for _, learned := range pl.roleState.Skills {
			if learned.ConfigID == id && learned.Level > 0 {
				level = learned.Level
				break
			}
		}
	}
	def, err := catalog.Definition(id, level)
	if err != nil {
		if pl != nil {
			s.trace("skill %s unavailable client=%d: %v", id, pl.Conn1, err)
		}
		return def, false
	}
	if pl != nil {
		def = s.applySkillParamModifiers(&pl.roleState, def, s.playerPanel(pl))
	}
	return def, true
}

// playerMaxMP MP 上限（entergen 登录面板同口径：白板 + 五维系数推导 Add
// ——DerivedMaxMP，书跟 CurNeiGong 匹配换书自动跟新书；无书=纯系数分量）。
func playerMaxMP(pl *Player) int {
	return int(entergen.DerivedMaxMP(pl.roleState, derefBookOrZero(runningBookOf(&pl.roleState))))
}

// ensureVitals 首次用到时按登录面板口径初始化会话 MP/轻功点（调用方持锁）。
// 当前蓝取存档持久值（CurMP 钳上限；0=未持久化按满值）。
func (st *combatState) ensureVitals(pl *Player) {
	if st.mpReady {
		return
	}
	maxMP := playerMaxMP(pl)
	mp := maxMP
	if pl.roleState.CurMP > 0 {
		mp = clampInt(pl.roleState.CurMP, 0, maxMP)
	}
	st.mp, st.mpReady, st.qinggong = mp, true, int(defaultQingGongPoint)
	// 高阶池登录置满（会话态，不存档）。
	st.qinggongGJ = int(defaultQingGongPoint)
}

// castLockMS 出招锁时长（CurSkillID 置位 → 收招；期间再按 → m707 9033）。
func castLockMS(def skilldata.Definition) time.Duration {
	ms := defaultNormalLockMS
	switch {
	case def.Script == skilldata.ScriptLock && def.Lock.SrcTime > 0:
		ms = def.Lock.SrcTime
	case def.Flow.LockBuffTimeMS > 0:
		ms = def.Flow.LockBuffTimeMS
	}
	return time.Duration(ms) * time.Millisecond
}

// skillTarget 技能目标的服务端口径（位置 + 朝向 + 名字）。
type skillTarget struct {
	pos    [3]float64
	orient float32 // 服务端记录的朝向（弧度，atan2(dx,dz) 约定）
	name   string
	known  bool
}

// resolveSkillTarget 目标的服务端实时位置/朝向/名字（玩家：pvp.go；NPC：摆放目录；
// 未知对象 known=false）。
func (s *Server) resolveSkillTarget(pl *Player, cast *skillCast) skillTarget {
	if !cast.hasTarget {
		return skillTarget{}
	}
	// 目标是玩家（pvp.go）：位置 / 朝向取对方的服务端记录，名字取角色名。
	if other := s.playerTargetByKey(pl, cast.targetKey()); other != nil {
		pos := other.roleState.Position
		return skillTarget{pos: [3]float64{pos[0], pos[1], pos[2]}, orient: float32(pos[3]), name: other.Name, known: true}
	}
	pl.npcMu.Lock()
	scene := pl.npcScene
	pl.npcMu.Unlock()
	spawn, ok := s.findNPCSpawn(scene, cast.targetID)
	if !ok || spawn.OwnerID != cast.targetOwner {
		return skillTarget{}
	}
	pos, _ := s.sceneNPCCatalog(scene).targetPos(spawn)
	return skillTarget{pos: [3]float64{pos[0], pos[1], pos[2]},
		orient: float32(pos[3]), name: spawn.ConfigID, known: true}
}

// effectiveSkillConsume 计算技能当次施放的生效消耗（直耗 + 百分比耗，均含 skillpack 与面板倍率）。
func effectiveSkillConsume(pl *Player, st *combatState, def skilldata.Definition) (hpCost, mpCost, spCost, qgCost int) {
	hpCost = def.Consume.HP
	if def.Consume.PercentHP > 0 && st.live.maxHP > 0 {
		hpCost += int(math.Floor(float64(st.live.maxHP) * def.Consume.PercentHP / 100))
	}
	mpCost = def.Consume.MP
	if def.Consume.PercentMP > 0 {
		if maxMP := playerMaxMP(pl); maxMP > 0 {
			mpCost += int(math.Floor(float64(maxMP) * def.Consume.PercentMP / 100))
		}
	}
	spCost = def.Consume.SP
	qgCost = def.Consume.QingGong
	if def.Consume.PercentQGP > 0 {
		qgCost += int(math.Floor(float64(defaultQingGongPoint) * float64(def.Consume.PercentQGP) / 100))
	}
	return max(hpCost, 0), max(mpCost, 0), max(spCost, 0), max(qgCost, 0)
}

// ---- 主入口 ----

// handleSkillCast C2S msg211 技能施放：判定与状态变更在会话锁内完成，只
// 产出「待发帧 + 发送后的动作」，锁外发送——每条出口同一收口。
func (s *Server) handleSkillCast(pl *Player, message entergen.CustomInbound) {
	cast, ok := parseSkillCast(message.Values)
	if !ok {
		s.trace("skill cast malformed client=%d", pl.Conn1)
		return
	}
	if cast.skill == rideStartSkill {
		// 骑术精通上马：与坐骑键（266[4]）同一条链（官服两通道受理簇逐帧
		// 相同；mount.go）。
		s.rideStartRequest(pl)
		return
	}
	def, ok := s.skillDefinition(pl, cast.skill)
	if !ok {
		return
	}
	if pl.openLoot != nil {
		s.closeCorpseLootBox(pl, true)
	}
	frames, followUp := s.planSkillCast(pl, def, cast)
	// 大轻功施技打断（官服：途中**使用**技能直接清除滑翔状态 buff；qinggonglink.go）
	//——只在受理之后：冷却 / 蓝耗 / 距离被拒的施放不算使用，不打断滑翔；清链
	// 帧先于受理帧（CurSkillID="" 在前，招式的在后）。
	if followUp != nil {
		s.breakQingGongForSkill(pl)
	}
	if len(frames) > 0 {
		s.sendFrames(pl, frames)
	}
	if followUp != nil {
		followUp()
	}
}

// handleItemSkillCast C2S m270 技能道具施放（任务技能）：[270, 技能名]。女号
// 包 721~815s 的任务战斗 237 次施放全走它、没有一次 m211。消息不带坐标与
// 目标：坐标取玩家的服务端位置，需目标的技能回落最近选靶，此后与 m211 同
// 一条受理链（差别见 planSkillCast 的 item 分支）。
func (s *Server) handleItemSkillCast(pl *Player, message entergen.CustomInbound) {
	if len(message.Values) < 2 || message.Values[1].Type != 6 {
		s.trace("item skill cast malformed client=%d", pl.Conn1)
		return
	}
	def, ok := s.skillDefinition(pl, message.Values[1].Text)
	if !ok {
		return
	}
	if pl.openLoot != nil {
		s.closeCorpseLootBox(pl, true)
	}
	pos := pl.roleState.Position
	cast := skillCast{skill: def.ID, item: true, x: float32(pos[0]), y: float32(pos[1]), z: float32(pos[2]),
		orient: float32(pos[3])}
	frames, followUp := s.planSkillCast(pl, def, cast)
	if followUp != nil {
		s.breakQingGongForSkill(pl) // 大轻功施技打断：只在受理后（同 handleSkillCast）
	}
	if len(frames) > 0 {
		s.sendFrames(pl, frames)
	}
	if followUp != nil {
		followUp()
	}
}

// resultText m1[2,"<结果码>"] 的码值（m270 链的提示消息形态）。
func resultText(code int) entergen.CustomValue {
	return entergen.CustomString(strconv.Itoa(useSkillResultBase + code))
}

// planSkillCast 受理规划（返回 nil, nil = 帧编码失败，零发送）。
//
// m270（cast.item）与 m211 的差别（女号包任务技能段）：
//
//	冷却中       m1[2,"9009"]（m211 零应答）
//	无目标       m1[2,"9030"] → m707[7]（m211：m707[9030]）
//	目标已死亡   m707[9016]
//	受理帧序     普通技：CurSkillID → 冷却行 → MP/SP → [自身 buff] → m20
//	             （没有 m211 的 0x1F 与 m337——消息不带坐标）
//	             锁定技：CurSkillID → [CurSkillTarget] → m284 → [首次交手：
//	             NPC.LogicState=1 → 关系行加行 → LogicState=1] → 冷却行 → MP
//	             → 0x1F（服务端位置）→ LastWGAttackNpc=目标名 → m24 40 → m19
//	             （技能名位是命中动作名）→ CantMove → CantParry
//	受理簇尾     常态（LogicState=0）下受理的出招，簇尾再补一帧 LogicState=2
//	             （拔刀；暂存冲锋的暂存簇同样带）——warning.go
func (s *Server) planSkillCast(pl *Player, def skilldata.Definition, cast skillCast) ([][]byte, func()) {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	b := newFrameBuilder(pl)
	nowMS := filetimeMS(combatNow())

	// 暂存中的冲锋技被新按键覆盖：三清（CurSkillID="" → m26 → PauseSkill=""）后按
	// 新技能重新分流（2433 参考 rearm 同序）。三清放在闸门全过之后——被冷却 / 消耗
	// 闸门拒掉的按键不能把在途的冲锋取消掉（蓝与冷却已结、落地簇却没了）；暂存技
	// 也不算「出招进行中」。
	rearm := st.staged != nil
	// 进行中的闪击通道被新按键覆盖（只在通道被脚本打断、出招态已清后才会
	// 走到）：先收束它的锁态链，再按新技能分流。
	if st.channel != nil {
		b.frames = append(b.frames, s.closeChannelLocked(pl, st, st.channel)...)
	}
	// m270 的冷却闸门先于出招闸门：施放途中再按同技能，官服回的是冷却提示
	// 而不是 9033（抓包 722.139 受理 → 722.286 再按 → 722.324 m1[2,"9009"]，
	// 其前没有清扫帧）。
	if cast.item {
		if reason := cooldownGate(st.cooldowns, st.lastTaoLu, def, nowMS); reason != "" {
			s.trace("skill %s blocked by %s client=%d", def.ID, reason, pl.Conn1)
			b.custom(1, entergen.CustomInt(2), resultText(useSkillResultCooldown))
			return b.done()
		}
	}
	// 出招进行中：其他技能正在使用中（暂存中的冲锋技让位给新按键）。
	if st.curSkill != "" && !rearm {
		b.custom(707, entergen.CustomInt(useSkillResultBase+useSkillResultOtherSkillHitting))
		return b.done()
	}
	// 重伤 / 休克中不出招：零应答（客户端按 CantAttack 自己拦键；官服没有倒地号出招的
	// 样本，pvp.go）。
	if st.live.down != 0 {
		s.trace("skill %s rejected: down(%d) client=%d", def.ID, st.live.down, pl.Conn1)
		return b.done()
	}
	// 受控中不出招（击晕 / 定身 / 封招 / 击倒……封出招的）：m1[2,"9023"]（抓包 725.942：
	// 被击硬直中 80ms 后出招的回码；control.go）。
	s.ensureLiveLocked(st, pl)
	if castControlledLocked(st) {
		s.trace("skill %s rejected: controlled client=%d", def.ID, pl.Conn1)
		b.custom(1, entergen.CustomInt(2), resultText(useSkillResultHitStun))
		return b.done()
	}
	// 闪击通道技：怒气不够扣一次的整条静默吞（挑战包 102~104s 怒气 0 四连按：
	// 零回帧，连冷却清扫都没有）。
	channel, isChannel := channelSpecs[def.ID]
	if isChannel {
		channel = s.effectiveChannelSpec(pl, def, channel)
		s.ensureLiveLocked(st, pl)
		if st.live.sp < channel.spPerWave {
			s.trace("skill %s channel swallowed sp=%d client=%d", def.ID, st.live.sp, pl.Conn1)
			return b.done()
		}
	}
	// 目标回落：需目标的技能在 m211 不带目标时取最近选靶（客户端先 m431
	// 再 m211）。自身范围技不回落——抓包里它们的 m20 目标恒为空、朝向取
	// 玩家自报朝向。
	if !cast.hasTarget && def.NeedsTarget() && st.selected != 0 {
		cast.targetID, cast.targetOwner = uint32(st.selected), uint32(st.selected>>32)
		cast.hasTarget = true
	}
	if cast.hasTarget {
		st.selected = cast.targetKey()
	}
	// 清扫对每次被处理的按键都发生，受理/拒绝同款。
	sweep, rows := sweepCooldowns(b.ident.objectID, b.ident.ownerID, st.cooldowns, def, nowMS)
	st.cooldowns = rows
	b.frames = append(b.frames, sweep...)

	// 冷却中：m211 零应答（客户端按冷却表自行拦键）；m270 提示冷却中。
	if reason := cooldownGate(st.cooldowns, st.lastTaoLu, def, nowMS); reason != "" {
		s.trace("skill %s blocked by %s client=%d", def.ID, reason, pl.Conn1)
		if cast.item {
			b.custom(1, entergen.CustomInt(2), resultText(useSkillResultCooldown))
		}
		return b.done()
	}
	// 消耗检查（MP / 战意 / 气血，均含直耗 + 百分比耗与 skillpack/面板修正）。
	st.ensureVitals(pl)
	s.ensureLiveLocked(st, pl)
	hpCost, mpCost, spCost, qgCost := effectiveSkillConsume(pl, st, def)
	if mpCost > st.mp {
		b.custom(707, entergen.CustomInt(useSkillResultBase+useSkillResultMPLess))
		return b.done()
	}
	if !isChannel && spCost > st.live.sp {
		b.custom(707, entergen.CustomInt(useSkillResultBase+useSkillResultSPLess))
		return b.done()
	}
	if hpCost > 0 && st.live.hp <= hpCost {
		b.custom(707, entergen.CustomInt(useSkillResultBase+useSkillResultHPLess))
		return b.done()
	}
	// 目标与射程。目标不在服务端目录时位置回落 m211 自报位（朝向无从得知，
	// 保持 0）。
	target := s.resolveSkillTarget(pl, &cast)
	if !target.known {
		target.pos = [3]float64{float64(cast.targetX), float64(cast.targetY), float64(cast.targetZ)}
	}
	needsTarget := def.NeedsTarget()
	distance := math.Hypot(target.pos[0]-float64(cast.x), target.pos[2]-float64(cast.z))
	if needsTarget && !cast.hasTarget {
		if cast.item {
			b.custom(1, entergen.CustomInt(2), resultText(useSkillResultNoTarget))
			b.custom(707, entergen.CustomInt(useSkillStateNoTarget))
		} else {
			b.custom(707, entergen.CustomInt(useSkillResultBase+useSkillResultNoTarget))
		}
		return b.done()
	}
	// 攻击门（pvp.go）点玩家的单体技、当前模式打不了 → 清扫帧之后只回提示（官服
	// 2513.293：m1 [2,"8550"] → m1 [2,"9084"]）。范围技不拦（无官服样本，按「照常受理、
	// 结算时逐个目标过门」处理）。
	if def.HitShape.Kind == 0 {
		if other := s.playerTargetByKey(pl, cast.targetKey()); other != nil {
			if tips := s.pvpAttackTipsLocked(pl, st, other); len(tips) > 0 {
				for _, tip := range tips {
					b.custom(1, entergen.CustomInt(2), entergen.CustomString(tip))
				}
				s.trace("skill %s rejected by attack gate client=%d tips=%v", def.ID, pl.Conn1, tips)
				return b.done()
			}
		}
	}
	if cast.item && cast.hasTarget && needsTarget {
		pl.npcMu.Lock()
		scene := pl.npcScene
		pl.npcMu.Unlock()
		if f := s.fighterBySpawn(scene, cast.targetKey()); f != nil && f.isDead() {
			b.custom(707, entergen.CustomInt(useSkillResultBase+useSkillResultTargetDead))
			return b.done()
		}
	}
	// 闸门全过：旧暂存此刻才三清（帧排在本按键的清扫帧之前，官服再武装同序）。
	if rearm {
		b.frames = append(s.clearStagedLocked(b.ident, st), b.frames...)
	}
	// 冲锋技（skillrush.go）先于射程闸门分流：地面直收带内直收；带内受理即授；带外暂存；
	// 离地近距直收（受理簇带 CurIsAirSkill=4）；范围点地（带地面点）领头一对朝地面点。
	areaGround := def.CanRush && !needsTarget && cast.hasGround
	airCast := false
	if cast.hasTarget && needsTarget {
		if def.CanRush {
			frames, follow, handled, air := s.planLockRushLocked(pl, st, b, def, cast, target, distance, nowMS)
			if handled {
				return frames, follow
			}
			airCast = air
		} else {
			if def.TargetShape.Kind == 1 && def.TargetShape.Para1 > 0 && distance < def.TargetShape.Para1 {
				b.custom(707, entergen.CustomInt(useSkillResultBase+useSkillResultTooNear))
				s.trace("skill %s too near dist=%.2f min=%.2f client=%d", def.ID, distance, def.TargetShape.Para1, pl.Conn1)
				return b.done()
			}
			heightExceeded := def.HeightDiff > 0 && math.Abs(target.pos[1]-float64(cast.y)) > def.HeightDiff
			if (def.TargetShape.Kind != 0 && distance > def.CastRange) || heightExceeded {
				// 超距：回目标当前的服务端位置与朝向，客户端据此接近。末位浮点是
				// 目标朝向——女号抓包 7 条拒绝帧均与此前该目标最近一条服务端位置
				// 记录（0x1F / 0x21 条目 / m337）的朝向逐位相同
				//（tools/pcapskill/reject80.py）。
				b.custom(24, targetValue(cast.targetKey()), entergen.CustomInt(80),
					entergen.CustomFloat32(float32(target.pos[0])), entergen.CustomFloat32(float32(target.pos[1])),
					entergen.CustomFloat32(float32(target.pos[2])), entergen.CustomFloat32(target.orient))
				s.trace("skill %s out of range dist=%.2f range=%.2f client=%d", def.ID, distance, def.CastRange, pl.Conn1)
				return b.done()
			}
		}
	} else if areaGround {
		if frames, follow, handled := s.planAreaRushLocked(pl, st, b, def, cast, nowMS); handled {
			return frames, follow
		}
	}
	if areaGround {
		// 直收的领头一对（官服 技能 55.586）：位置对朝地面点，在 CurSkillID 之前。
		s.areaLeadLocked(pl, b, cast)
	}

	// ---- 受理：冷却行在写入成功后才落会话 ----
	rowFrames, rows, err := writeCooldownRows(b.ident.objectID, b.ident.ownerID, st.cooldowns, def, nowMS)
	if err != nil {
		s.trace("skill %s cooldown rows encode failed client=%d: %v", def.ID, pl.Conn1, err)
		return nil, nil
	}
	// engage 锁定技受理簇里 NPC 进战斗态的公共帧：帧发给本人之后广播给旁人。
	var engage []engageBroadcast
	b.prop("CurSkillID", entergen.StringValue(def.ID))
	if airCast {
		// 离地直收（官服 技能4 166.968）：CurSkillID 之后带 CurIsAirSkill=4，收招清。
		b.prop("CurIsAirSkill", entergen.ByteValue(4))
	}
	st.castAir = airCast
	selfAim := !isChannel && selfAimCast(def, cast)
	if selfAim {
		// 以自己为目标、不带目标的招（TargetType 含「自己」位；自身架招同理）：官服受理簇带
		// CurSkillTarget=自己、判定帧清（架招：初始账号登陆-任务-入门 1037.157 / 1037.686，
		// stance.go；三环套月 / 天马行空：队伍 3035.482 / 3044.255，selfland.go）。要选目标的
		// 格挡反击打击技（也是 EffectType=3）照常带目标。
		id := b.playerIdent()
		b.skillTarget(uint64(id.objectID)|uint64(id.ownerID)<<32, st)
	} else {
		b.skillTarget(cast.targetKey(), st)
	}
	// 出招受理即松手动格挡：松开簇排在 CurSkillTarget 之后、冷却行之前（parry.go）。
	s.releaseParryOnCastLocked(pl, st, b)
	if def.NoLimit {
		// 静态包 NoLimit=1：施法中不锁行动（太极剑舞、暗器普攻这类可移动技）。
		// 客户端只认这个属性——动作播放链读它（fxgamelogic sub_12882660），不发
		// 就锁移动、角色定在出招位；静态列 UsingCanMove 客户端不读。官服受理簇
		// 紧跟 CurSkillID / CurSkillTarget（挑战包 hw_normal_fd 125.627、tjj07
		// 441.580）；抓包 322 次受理零反例：发的 38 次静态行 NoLimit 全是 1，没发
		// 的 284 次全是 0。
		st.canNoLimit = true
		b.prop("CurSkillCanNoLimit", entergen.ByteValue(1))
	}
	if def.Script == skilldata.ScriptLock {
		b.custom(284)
		if !isChannel {
			// 锁定技受理即交手（官服技能包 157.836）：三件套紧随 m284，首击只
			// 刷新关系行（combatcore.go lockEngageLocked）。闪击通道技的受理簇
			// 另按挑战包定版，不在此列。
			engage = s.lockEngageLocked(pl, st, b, s.skillTargets(pl, def, cast), combatNow())
		}
	}
	if isChannel {
		// 锁态链紧跟 CurSkillTarget（挑战包受理簇）。
		s.grantChannelLockLocked(b, st, pl, channel)
	}
	b.frames = append(b.frames, rowFrames...)
	st.cooldowns = rows
	if mpCost > 0 {
		b.prop("MPRatio", entergen.Int32Value(mpRatio(st.mp-mpCost, playerMaxMP(pl))))
		b.prop("MP", entergen.Int32Value(int32(st.mp-mpCost)))
	}
	st.mp -= mpCost
	if hpCost > 0 {
		st.live.hp = max(st.live.hp-hpCost, 1)
		if r, ok := st.live.hpRatioChange(); ok {
			b.prop("HPRatio", entergen.Int32Value(r))
		}
		b.prop("HP", entergen.Int32Value(int32(st.live.hp)))
		// 气血消耗同样下移淤血线（官服自损 284 → 淤血线 142；pvp.go）。
		if hitHP := max(st.live.hitHP-hpCost/2, 0); hitHP != st.live.hitHP {
			st.live.hitHP = hitHP
			if r, ok := st.live.hitRatioChange(); ok {
				b.prop("HitHPRatio", entergen.Int32Value(r))
			}
			b.prop("HitHP", entergen.Int32Value(int32(hitHP)))
		}
	}
	if qgCost > 0 && st.qinggong > 0 {
		st.qinggong = max(st.qinggong-qgCost, 0)
		b.prop("QingGongPoint", entergen.Int32Value(int32(st.qinggong)))
	}
	// 闪击通道技的怒气逐波扣（skillflash.go），受理时不预扣。
	if spCost > 0 && !isChannel {
		st.live.sp = max(st.live.sp-spCost, 0)
		b.prop("SP", entergen.Int32Value(int32(st.live.sp)))
	}
	// 施放期间的自身 buff（技能事件包）：属性位 → buff 槽串 → m169 挂载。
	if spec := hitSpecOf(def.ID).selfBuff; spec != nil && !isChannel {
		s.grantSelfBuffLocked(b, st, pl, *spec)
	}
	st.lastTaoLu, st.curSkill, st.castSkill = def.TaoLu, def.ID, def.ID // curTarget 由 skillTarget 维护
	st.castSeq++
	seq := st.castSeq

	// m20 动作名 = 招式表查表键（连招段按技能各自轮转）；闪击通道技取招式
	// 表该招的首段动作（qzj_07_1，与技能 id 不同名）。
	action := skillAction(st, def)
	if isChannel {
		action = s.channelAction(def)
	}
	orient := cast.orient
	if cast.hasTarget {
		orient = towardOrient(float64(cast.x), float64(cast.z), target.pos[0], target.pos[2])
	}
	if def.Script == skilldata.ScriptLock {
		st.locked = true
		b.location(cast.x, cast.y, cast.z, normalizeOrient(orient))
		if cast.item {
			b.prop("LastWGAttackNpc", entergen.StringValue(target.name))
		} else {
			b.prop("LastWGHit", entergen.Float32Value(100))
		}
		b.custom(24, targetValue(cast.targetKey()), entergen.CustomInt(40), entergen.CustomInt(1), b.selfValue())
		b.custom(19, skillLockMessageValues(b.ident, def, action, cast, target.pos, orient)...)
		b.prop("CantMove", entergen.ByteValue(1))
		b.prop("CantParry", entergen.Int32Value(1))
	} else {
		if !cast.item && !selfAim {
			// 自身目标技官服不回显位置（没有 0x1F / m337：队伍 3035.482 / 3044.255 / 1295.029）。
			b.location(cast.x, cast.y, cast.z, orient)
			b.custom(337, b.selfValue(), entergen.CustomFloat32(cast.x), entergen.CustomFloat32(cast.y),
				entergen.CustomFloat32(cast.z), entergen.CustomFloat32(orient), entergen.CustomInt(0))
		}
		aim := entergen.CustomObject(0, 0)
		switch {
		case selfAim:
			aim = b.selfValue() // m20 的目标位是自己（官服同上三处样本）
		case cast.hasTarget:
			aim = targetValue(cast.targetKey())
		}
		m20 := []entergen.CustomValue{b.selfValue(), entergen.CustomString(action), aim, entergen.CustomInt(0), entergen.CustomFloat32(0)}
		if areaGround {
			// 范围点地技的 m20 尾带点选地面点（官服 技能4 241.024）。
			m20 = append(m20, entergen.CustomFloat32(cast.groundX), entergen.CustomFloat32(cast.groundY),
				entergen.CustomFloat32(cast.groundZ))
		}
		b.custom(20, m20...)
	}
	drawWeaponOnCastLocked(b, st)
	locked := st.locked
	s.trace("skill %s accepted dist=%.2f mp=%d client=%d", def.ID, distance, st.mp, pl.Conn1)
	return b.frames, func() {
		s.broadcastEngagement(pl, engage)
		// 闪击通道技：波次由通道引擎驱动（逐波索敌 + c71），不走招式表判定帧。
		// 技能脚本 prepare 钩子 + 600 SKILL_BEGIN 命令（luaskill.go）。
		s.skillLuaPrepare(pl, def, cast)
		if isChannel {
			s.launchChannel(pl, def, cast, action, seq)
			return
		}
		// 命中计划在受理帧落地后登记（帧编码失败时不登记）；出招锁至少
		// 撑到末击（抓包：CurSkillID 在末击帧之后才清）。
		lastHit := s.scheduleSkillHits(pl, def, cast, action, 0)
		if lastHit == 0 && (stanceIsSelf(def) || s.landsOnSelf(def, cast)) {
			// 招式表没有这个动作的判定节拍、流程包也没写命中时间（带 buff 的架招里 41 个
			// 如此）：架招 / 落在自己身上的招没有打击目标，按常见架招的判定时刻（缠身
			// Hits=500ms）自己排一拍——不排的话 buff / 效果永远落不上。
			lastHit = s.scheduleHitPlan(pl, def, cast, hitPlan{times: []time.Duration{stanceFallbackHit}, action: action}, 0)
		}
		s.scheduleFinish(pl, def, seq, locked, lastHit)
	}
}

// combatAfterFunc 收招定时器的排定入口：线上恒为真实时钟；战斗夹具把它
// 换到战斗时钟上，收招与命中同钟，用例不随真实时间与机器负载漂移。
var combatAfterFunc = time.AfterFunc

// scheduleFinish 排收招定时器：castLockMS 与「末击 + 余量」取长者。余量
// 须盖过战斗泵的节拍抖动——命中由泵按 combatPumpStep 放行，可能晚于名义
// 时刻；收招一旦抢到末击前面，此刻受理的新施放会顶掉序号，末击被丢。
func (s *Server) scheduleFinish(pl *Player, def skilldata.Definition, seq int, locked bool, lastHit time.Duration) {
	lock := castLockMS(def)
	if lastHit+finishMargin > lock {
		lock = lastHit + finishMargin
	}
	combatAfterFunc(lock, func() { s.finishCast(pl, seq, locked) })
}

// skillTarget CurSkillTarget 帧——仅当目标变化时发（抓包：值变才推）。
func (b *frameBuilder) skillTarget(key uint64, st *combatState) {
	if key == st.curTarget {
		return
	}
	st.curTarget = key
	b.prop("CurSkillTarget", entergen.ObjectValue(uint32(key), uint32(key>>32)))
}

// markSkillTarget 不经 skillTarget、直接写了 CurSkillTarget 之后调用：把「值变才发」的水印
// 对齐到客户端此刻的值（坐骑技 / 大轻功段自管的受理簇）。发过 None 不清零的话，下一次对同一
// 个目标出招会漏发 CurSkillTarget。
func markSkillTarget(pl *Player, key uint64) {
	st := &pl.combat
	st.mu.Lock()
	st.curTarget = key
	st.mu.Unlock()
}

// done 收口：编码失败返回零帧。
func (b *frameBuilder) done() ([][]byte, func()) {
	if b.err != nil {
		return nil, nil
	}
	return b.frames, nil
}

// skillLockMessageValues m19 锁定段起始帧的值表（不含消息号；抓包
// 207.777/355.780 逐值，整帧 144 字节）：
// [攻击者, 目标, 技能名, 己方锁定ms, 目标锁定ms, 打击点1 xyz, 朝向,
// 锁定己方位移, 打击点2 xyz, 常量 2.6166286, 锁定对方位移, 0, 0.0, 1, 1,
// 0.0, 目标位 xyz]。打击点 = 出招位 / 目标位各沿攻击方向前进对应位移。
// 技能名位填命中动作名（锁定包 HitAction；常规锁定技与技能 ID 同名，任务
// 技能不同：抓包 728.313 的 m19 技能名位是 CS_sl_lhq02）。
func skillLockMessageValues(ident wireIdent, def skilldata.Definition, name string, cast skillCast, target [3]float64, orient float32) []entergen.CustomValue {
	ident = ident.orFixed()
	lock := def.Lock
	if lock.SrcTime <= 0 {
		lock.SrcTime = 1500
	}
	if lock.TargetTime <= 0 {
		lock.TargetTime = 1500
	}
	srcDist, targetDist := lock.SrcDist, lock.TargetDist
	dx, dz := math.Sin(float64(orient)), math.Cos(float64(orient))
	f32 := entergen.CustomFloat32
	return []entergen.CustomValue{
		entergen.CustomObject(ident.objectID, ident.ownerID), targetValue(cast.targetKey()), entergen.CustomString(name),
		entergen.CustomInt(int32(lock.SrcTime)), entergen.CustomInt(int32(lock.TargetTime)),
		f32(cast.x + float32(dx*srcDist)), f32(cast.y), f32(cast.z + float32(dz*srcDist)),
		f32(orient), f32(float32(srcDist)),
		f32(float32(target[0] + dx*targetDist)), f32(float32(target[1])), f32(float32(target[2] + dz*targetDist)),
		f32(2.6166286), f32(float32(targetDist)),
		entergen.CustomInt(0), f32(0), entergen.CustomInt(1), entergen.CustomInt(1), f32(0),
		f32(float32(target[0])), f32(float32(target[1])), f32(float32(target[2])),
	}
}

// finishCast 收招：锁定位先清，再清 CurSkillID（抓包：收招只清 CurSkillID，
// CurSkillTarget 保持）。序号不符 = 已被新一轮施放覆盖，丢弃。
func (s *Server) finishCast(pl *Player, seq int, locked bool) {
	st := &pl.combat
	st.mu.Lock()
	if st.castSeq != seq {
		st.mu.Unlock()
		return
	}
	b := newFrameBuilder(pl)
	if locked {
		b.prop("CantMove", entergen.ByteValue(0))
		b.prop("CantParry", entergen.Int32Value(0))
	}
	// CurSkillID 可能已由命中引擎在末击/闪避时清掉（combat.go）：只清
	// 尚未清的，出招锁位照常释放。
	if st.curSkill != "" {
		b.prop("CurSkillID", entergen.StringValue(""))
	}
	if st.takeCanNoLimit() {
		// 施法中不锁行动的标记随收招复位（CurSkillID="" 之后；末击已收束过的这里为空）。
		b.prop("CurSkillCanNoLimit", entergen.ByteValue(0))
	}
	if st.castAir {
		// 空中形态的施放收招补 CurIsAirSkill=0（官服 技能4 146 / 技能1 684：CurSkillID="" 之后）。
		st.castAir = false
		b.prop("CurIsAirSkill", entergen.ByteValue(0))
	}
	// 施放期间的自身 buff 随收招摘掉（CurSkillID 之后；命中链若已摘过则空）。
	b.frames = append(b.frames, s.releaseSelfBuffLocked(pl, st)...)
	finished := st.castSkill // 命中引擎可能已清 curSkill，收招钩子按本次施放的技能号
	st.castSkill = ""
	st.curSkill, st.locked = "", false
	st.mu.Unlock()
	s.sendFrames(pl, b.frames)
	if finished != "" {
		// skill_finish（luaskill.go）：收招定时器在线上跑在定时器协程上，钩子
		// 投回事件循环（VM 只在事件循环上用；事件循环没在跑时就地执行）。
		s.onEventLoop(func() {
			if def, ok := s.skillDefinition(pl, finished); ok {
				s.skillLuaFinish(pl, def, false)
			}
		})
	}
}

// combatTick 每秒站立回复（五维公式：MP=罡气 0.2·Spi/5s、HP=体魄
// 0.07·Sta/5s——面板 UpSpeed Add 列同速，小数累积进整数）。变化即推
// 单属性帧（MP 抓包 386.537/391.570/396.562 同形）。打坐中改走打坐回复
// （sitcross.go：HP/MP 各 ceil(上限/10)，10s 回满）。
func (s *Server) combatTick() {
	for _, pl := range s.players.Snapshot() {
		if pl.State != PlOnline {
			continue
		}
		// 扩容锚点到点（按天的 LeftTime／按小时的 Hardness 该推了）：清排期并投回
		// 事件循环推单属性帧（bagtoolbox.go anchorTick；roleState 只在事件循环上碰）。
		if deadline := pl.anchorDeadline.Load(); deadline != 0 && time.Now().Unix() >= deadline {
			pl := pl
			pl.anchorDeadline.Store(0)
			s.onEventLoop(func() { s.anchorTick(pl, time.Now().Unix()) })
		}
		st := &pl.combat
		st.mu.Lock()
		// 怒气自动回复（gm rage 的会话级速率；未开 = 零帧。不挂在 MP 会话
		// 态上：只开回复不放过技能的玩家也要走这一拍）。
		rage := s.rageRegenLocked(pl, st)
		if !st.mpReady {
			st.mu.Unlock()
			s.sendFrames(pl, rage)
			continue
		}
		maxMP := playerMaxMP(pl)
		var regen [][]byte
		if st.live.logic == logicSitcross {
			// 打坐回复接管本拍：站立回复的小数累积不参与。
			regen, st.mpCredit, st.hpCredit = s.sitTickLocked(pl, st, maxMP), 0, 0
		} else {
			before, mp := st.mp, st.mp
			credit := st.mpCredit + mpRegenPerSecond(pl)
			// 倒地的人（重伤 / 休克，pvp.go）蓝不回：休克时已归零。
			if st.live.down != 0 {
				credit = 0
			}
			for credit >= 1 && mp < maxMP {
				credit--
				mp++
			}
			if mp >= maxMP {
				// 满蓝不蓄小数：否则站久了之后花掉的蓝会一拍回满。
				credit = 0
			}
			st.mpCredit, st.mp = credit, mp
			if mp != before {
				regen = mpFrame(pl.wireIdent(), mp)
			}
			// 站立回血（体魄公式；战斗中量级可忽略——与面板 Add 列同速）。回血吃淤血线
			// （pvp.go）：血回到线上就停；脱战后（没有战斗活动、不在战斗态）淤血线跟着这一
			// 跳的回复一起退回上限（官服 ~5s 一拍：HP 与 HitHP 同涨，帧序 HitHPRatio →
			// HitHP → HPRatio → HP）。
			if st.live.ready && st.live.hp > 0 && st.live.hp < st.live.maxHP {
				hpBefore, hp := st.live.hp, st.live.hp
				lineHP := bruiseLine(&st.live)
				hpCredit := st.hpCredit + hpRegenPerSecond(pl)
				for hpCredit >= 1 && hp < lineHP {
					hpCredit--
					hp++
				}
				if hp >= st.live.maxHP {
					hpCredit = 0
				}
				hitBefore, hit := st.live.hitHP, st.live.hitHP
				outOfFight := st.live.fightAt.IsZero() && st.live.logic != logicFighting
				if hp == hit && hit < st.live.maxHP && outOfFight {
					lift := min(int(hpCredit), st.live.maxHP-hp)
					hpCredit -= float64(lift)
					hp, hit = hp+lift, hit+lift
				} else if hp >= lineHP {
					hpCredit = 0 // 停在线上不蓄小数：脱战后第一拍从零起算，不会一下补一大截
				}
				st.hpCredit, st.live.hp, st.live.hitHP = hpCredit, hp, hit
				if hp != hpBefore || hit != hitBefore {
					b := &frameBuilder{ident: pl.wireIdent()}
					if hit != hitBefore {
						if r, ok := st.live.hitRatioChange(); ok {
							b.prop("HitHPRatio", entergen.Int32Value(r))
						}
						b.prop("HitHP", entergen.Int32Value(int32(hit)))
					}
					if r, ok := st.live.hpRatioChange(); ok {
						b.prop("HPRatio", entergen.Int32Value(r))
					}
					b.prop("HP", entergen.Int32Value(int32(hp)))
					regen = append(regen, b.frames...)
				}
			}
		}
		st.mu.Unlock()
		s.sendFrames(pl, rage)
		s.sendFrames(pl, regen)
		// 血 / 怒变了的那几项经 0x2D 给对端（没变零帧；peermirror.go）。
		s.vitalsMirror(pl, nil)
		// 招架耐力：战斗中持架持续消耗、招架中不回复（parryvalue.go）；扣到 0 自动松架
		//（松开簇跟在 ParryValue 帧之后；每拍兜底）。脱架后每秒 +1 回到上限
		//（combatcore.go；抓包 226.834 起每秒 +1 回到上限）。
		if frames := s.parryDrain(pl); len(frames) > 0 {
			s.sendFrames(pl, frames)
		}
		s.releaseParryIfExhausted(pl)
		if frames := s.parryRegen(pl); len(frames) > 0 {
			s.sendFrames(pl, frames)
		}
		// 血 / 怒 / 招架耐力变了的那几项经 0x2D 给对端（没变零帧；peermirror.go）。
		// 排在招架耐力的回复 / 消耗之后：这一拍里变了的本拍就发，不留到下一拍。
		s.vitalsMirror(pl, nil)
	}
}

// mpFrame MP 单属性帧（ident=玩家 wire ident）。
func mpFrame(ident wireIdent, mp int) [][]byte {
	b := &frameBuilder{ident: ident}
	b.prop("MP", entergen.Int32Value(int32(mp)))
	return b.frames
}

// sendFrames 依序下行一批帧。
func (s *Server) sendFrames(pl *Player, frames [][]byte) {
	for _, frame := range frames {
		s.sendToClient(pl, frame)
	}
}

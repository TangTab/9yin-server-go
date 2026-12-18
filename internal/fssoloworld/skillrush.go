package fssoloworld

// skillrush.go 冲锋技（静态包 CanRush=1）的受理 → 授予 → 落地链。
//
// 口径取官服抓包（9yin-server-go2\资料\技能*.pcapng 七包，去重后 250 次按压 / 76 次授予；
// 转储与抽取脚本在 tmp/rushcheck）。docs/combat/冲锋技能规格书.md 是 2433 线按同批抓包加
// 真机裁决写的旧规格，两边不同处以抓包为准，只沿用规格里的两条真机裁决（见文末）。
//
// 档位（c61 的档位值 / 动作 / 同步条目形）看两件事，不看别的：玩家处于空中态（最近一条
// 位移上报是起跳 6 / 腾空 8 / 轻功布局 7，moveecho.go 的镜像；静止心跳 5 不改），或人比
// 目标高出 rushAirborneHeight 以上（站高处打低处也是空中档，官服技能1 154.297）。人低于
// 目标不算——坡地上走着打高 1.4~1.7m 的目标仍是地面档。
//
// 单体锁定技按压分流（R＝出招距离；地面档量 2D 距离，空中档量 3D 距离）。走向目标不由
// 服务端控制——接近段是客户端 / 玩家自己的位移（手动走，或客户端的「按下技能自动靠近」），
// 服务端不驱动、不补偿，只管冲锋：
//
//	地面    ≤ 直收带（3m 族 R+0.5 / 6m 族 R+1）直收
//	任意档  按压点在冲锋带内（地面：(直收带, 带上界]；空中：3D ≤ 空中冲锋距离）→ 受理即授：
//	        受理簇里直接接 c61 授予簇，没有 m25，不等客户端的任何上报
//	空中态  水平 ≤ R+2 且高差 ≤ HeightDiff → 直收（受理簇 CurSkillID 后带 CurIsAirSkill=4）
//	带外    暂存（官服 43m 也暂存——受理与距离解耦），等客户端自己的位移上报进带再授予；
//	        冷却 / 消耗在授予时结算
//
// 按压即带内即授是 2026-12-07 用户裁决，也与 2433 真机定案同向（本服登录方言下客户端没有
//「按下即走」，站立按压零 m15/m220 上报，单等上报＝地面带死）。官服同层带内首按是先暂存、
// 等它的接近上报才授予（17 例，暂存簇后约 75~225ms），只有再武装是即授形（技能4 187.197：
// CurSkillID → CurSkillTarget → c61 同一突发，不带 CurIsAirSkill=4）——本仓的带内按压取后者。
// 站在高处打低处（档位是空中、人不在空中态）不直收，带内按压同样受理即授（flag 2、不带
// CurIsAirSkill=4、落地不发轻功终结符；官服技能1 154.148 是带外按压暂存后 m220 到 6.2m
// 授予 flag 2）。
//
// 进带授予（带外暂存后）：任一位置上报（m15 / m220）落在冲锋带内即发 c61 授予簇。地面带
// 上限＝max(GRushRange+Add, 直收带+GRushRangeAdd)（3m 族 6.5、6m 族 8.5——hyjf02 在 8.11
// 授予、从不在 ≤6.5 授予），空中带上限＝ARushRange+Add；skill_static.RushRange 覆盖两档，
// 面板与 skillpack 加成照 rushBandRange。
//
// 授予簇：c61[落点, 档位, 动作] → CantMove=1 → CantParry=1 → 冷却行 → [MPRatio/MP] →
// [QingGongPoint]；裸 c61 同时广播 AOI；授予后排冲刺同步条目（moveecho.go）。落点＝目标身前
// 1.5m（官服各技恒 1.5，不用 skill_lock_data.BindDistance）、y＝目标 y+1.0（低→高空中档
// 官服无样本，沿用旧规格取目标平面）。
//
// 释放（m212 到位申报）：
//
//	已授予      落地簇（rushLandingFrames）：CantMove/CantParry 清 0 → 0x1F（落地位，取 m212
//	            自报朝向；官服 75 例全同）→ CurBreathState → PauseSkill="" → m26 → 出招对 …
//	            （出招对起才转向目标）
//	暂存未授予  步行落地簇（rushWalkInLocked）——带外按压后客户端自己走到位（6m 族常态：
//	            技能 884），没发过 c61，冷却 / 消耗此刻才结算；离目标仍超出冲锋带不释放
//
// 官服步行落地的出招位取它自己模拟的行走位，比 m212 自报位超前 0.1~0.8m（空中态则逐字
// 相同）；本仓取 m212 位，差在 1m 内。
//
// 暂存 30s 到期只清 CurSkillID（官服 技能 291：m25 的 30000ms 到点客户端自己收窗）。
//
// 范围点地冲锋（CanRush + 无锁定目标 + m211 带地面点，如 CS_jh_hyjf07）：点距 ≤3.5 直接收
//（受理簇领头一对 0x1F/m337 朝地面点，m20 尾带地面点）；(3.5, R+1.5] 受理即授（c61 冲向
// 地面点）；更远拒 m1[2,"9041"]（16.02 受理、16.99 起拒）。落地（m212）＝ CantMove/CantParry
// 清 0 → 0x1F（取 m212 朝向）→ m26 → 朝地面点的 0x1F/m337（无尾参）→ m20(地面点)，随后照常
// 排命中（官服 16 例里 10 例是这个形）。另 6 例在 m20 前多一对出招 0x1F/m337（尾参 0），
// 朝向＝客户端到位后紧接着的停步上报朝向——那条停步上报抢在落地簇之前到才出现，取决于
// 到达时序，本仓不仿。
//
// 沿用的真机裁决（2433）：空中落地 / 取消补轻功终结符 0x21（漏发＝穿云纵后续用不出）；
// 按压即带内即授。官服对每一拨行走上报都发的状态四连（586/645/646/750）不在本文件。

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

type rushTier int

const (
	rushTierGround rushTier = iota
	rushTierAir
	rushTierWater
)

const (

	// defaultRushAction / defaultAirRushAction / defaultWaterRushAction 缺省动作名。
	defaultRushAction      = "qg_fastrun_0h_01"
	defaultAirRushAction   = "qg_fastruning_s_0h_01"
	defaultWaterRushAction = "swim_rush_0h_01"

	// c61 档位标志。
	rushDashFlagGround = 1
	rushDashFlagAir    = 2
	rushDashFlagWater  = 3

	// 冲刺同步条目标志：0x47 冲锋样式 ＋ 地面跑 01 / 飞行 04。
	rushSyncFlagGround = uint32(0x4701)
	rushSyncFlagAir    = uint32(0x4704)

	// rushAirGrantFollowCode 空中 c61 授予后 +60ms 随帧 m707[29]（官服 19/76 次授予带，
	// 触发条件无从判定；沿用只对空中锁定冲锋发）。
	rushAirGrantFollowCode = 29
	// rushQinggongReleaseFlags 空中冲刺结束/取消时的轻功终结符 0x21 标志。
	rushQinggongReleaseFlags = uint32(0xA0000700)
)

var (
	// rushBindDistance c61 落点距目标的贴身距离（官服各技恒 1.5：表值 1 的 mzjf03、1.6 的
	// hsjf02 下发的都是 1.50）。
	rushBindDistance = rule.Float("QingGong", "BindDistance", "Value", 1.5, "c61 落点距目标的贴身距离（官服各技恒 1.5：表值 1 的 mzjf03、1.6 的 hsjf02 下发的都是 1.50）")
	// rushDestLift c61 落点相对目标的高度（全部样本含空中档都是 +1.0）。
	rushDestLift = rule.Float("QingGong", "DestLift", "Value", 1.0, "c61 落点相对目标的高度（全部样本含空中档都是 +1.0）")
	// rushDirectBandExtraSix 6m 族（CastRange >= 5）直收带余量。
	rushDirectBandExtraSix = rule.Float("QingGong", "DirectBandExtraSix", "Value", 1.0, "6m 族（CastRange >= 5）直收带余量")
	// rushAirborneHeight 人高于目标多少算空中档（米）。官服 72 次「最近一条地面态上报后
	// 授予」：人不高于目标 +0.74 的全是地面档（41 例 dy=0，另有 0.6 / 0.74 / 0.2），高 1.45
	// 起全是空中档（1.45 / 4.1 / 4.3 / 6.5，共 11 例）——站在高处打低处走空中冲锋。阈值取
	// 落点抬升 rushDestLift（人高过落点），落在样本区间 (0.74, 1.45] 内，是推定值。
	rushAirborneHeight = rule.Float("QingGong", "AirborneHeight", "Value", 1.0, "人高于目标多少算空中档（米）")
	// rushAirDirectExtra 离地直收的水平距离余量（官服界：出招距离 3 的技在水平
	// [4.89, 5.31) 之间由直收转受理即授）。
	rushAirDirectExtra = rule.Float("QingGong", "AirDirectExtra", "Value", 2.0, "离地直收的水平距离余量（官服界：出招距离 3 的技在水平[4.89, 5.31) 之间由直收转受理即授）")
	// areaRushDirectDist 范围点地直收阈值（≤3.5 直接收，3.95 起受理即授）。
	areaRushDirectDist = rule.Float("QingGong", "AreaRushDirectDist", "Value", 3.5, "范围点地直收阈值（≤3.5 直接收，3.95 起受理即授）")
	// areaRushRangeExtra 范围点地最远点距 = CastRange + 此值（+ skillpack / 面板加成）：
	// 官服 16.02 受理、16.99 起拒，CastRange=15；skill_static.RushRange=30 不是这道闸。
	areaRushRangeExtra = rule.Float("QingGong", "AreaRushRangeExtra", "Value", 1.5, "范围点地最远点距 = CastRange + 此值（+ skillpack / 面板加成）：官服 16.02 受理、16.99 起拒，CastRange=15；skill_static.RushRange=30 不是这道闸")
	// rush_range.ini 缺席时的全局冲锋距离默认基值与加成（与 entergen appearance/playerdata 同源）。
	defaultGroundRushBase = rule.Float("RoleSpeed", "GRushRange", "Value", 5.0, "rush_range.ini 缺席时的全局冲锋距离默认基值与加成（与 entergen appearance/playerdata 同源）")
	defaultGroundRushAdd  = rule.Float("RoleSpeed", "GRushRangeAdd", "Value", 1.5, "GRushRangeAdd")
	defaultAirRushBase    = rule.Float("RoleSpeed", "ARushRange", "Value", 8.0, "ARushRange")
	defaultAirRushAdd     = rule.Float("RoleSpeed", "ARushRangeAdd", "Value", 6.5, "ARushRangeAdd")
	defaultWaterRushBase  = rule.Float("RoleSpeed", "WRushRange", "Value", 8.0, "WRushRange")
	defaultWaterRushAdd   = rule.Float("RoleSpeed", "WRushRangeAdd", "Value", 6.5, "WRushRangeAdd")
	// 冲锋档速缺省（LandRushSpeed / AirRushSpeed / WaterRushSpeed，m/s；登录面板同值）。
	defaultGroundRushSpeed = rule.Float("RoleSpeed", "LandRushSpeed", "Value", 25.0, "冲锋档速缺省（LandRushSpeed / AirRushSpeed / WaterRushSpeed，m/s；登录面板同值）")
	defaultAirRushSpeed    = rule.Float("RoleSpeed", "AirRushSpeed", "Value", 15.0, "AirRushSpeed")
	defaultWaterRushSpeed  = rule.Float("RoleSpeed", "WaterRushSpeed", "Value", 25.0, "WaterRushSpeed")
	// 范围点地冲锋的同步条目速度（官服 hyjf07 逐包：地面 35、空中 25）。
	areaRushSpeedGround = rule.Float("QingGong", "AreaRushSpeedGround", "Value", 35.0, "范围点地冲锋的同步条目速度：地面（米/秒）")
	areaRushSpeedAir    = rule.Float("QingGong", "AreaRushSpeedAir", "Value", 25.0, "范围点地冲锋的同步条目速度：空中（米/秒）")
	// rushAirGrantFollowDelay 空中授予随帧延迟。
	rushAirGrantFollowDelay = rule.Duration("QingGong", "AirGrantFollowDelay", "MS", 60*time.Millisecond, "空中授予随帧延迟")
	// rushLandingWatch 授予后等 m212 的兜底时长下限。
	rushLandingWatch = rule.Duration("QingGong", "LandingWatch", "MS", 1500*time.Millisecond, "授予后等 m212 的兜底时长下限")
)

// rushSyncSpeeds 逐技冲刺同步条目速度（官服 0x21 同步条目逐包实测；任何表里都没有，登录面板
// LandRushSpeed / AirRushSpeed 恒 25 / 15）。0＝取缺省。
type rushSyncSpeeds struct{ ground, air float64 }

var rushSyncSpeedBySkill = map[string]rushSyncSpeeds{
	"CS_jh_hyjf02":      {ground: 29},
	"wuji_CS_jz_lyfh05": {ground: 55, air: 45},
}

// rushWeaponSlotByItemType 套路兵器 ItemType → 冲刺动作武器位（2433 skill_catalog.go 同表）。
var rushWeaponSlotByItemType = map[int32]int{
	101: 1, 102: 2, 103: 3, 104: 4,
	105: 5, 106: 6, 107: 7, 108: 8, 129: 29,
}

// stagedRush 冲锋暂存态（会话锁护）。
type stagedRush struct {
	def        skilldata.Definition
	seq        int
	target     uint64     // 锁定目标；0 = 范围点地
	targetPos  [3]float64 // 目标位 / 点选地面点
	targetName string
	ground     [3]float32 // 范围点地的点选地面点（m20 尾参）
	area       bool       // 范围点地冲锋
	airStage   bool       // 暂存受理时空中态（暂存簇带 CurIsAirSkill=4，清暂存补 CurIsAirSkill=0；受理即授不设）
	granted    bool
	airborne   bool       // 授予档位 = 空中（同步条目取空中形）
	airState   bool       // 授予时玩家处于空中态（落地 / 取消补轻功终结符；站高处打低处的空中档不补）
	dashPos    [4]float32 // 授予时的玩家上报位（朝向槽＝朝目标方向）
	dashDest   [3]float32 // c61 落点
	expiry     *time.Timer
	landing    *time.Timer
	airFollow  *time.Timer
}

// rushDirectBand 单体冲锋技直收带上界：3m 族 CastRange+0.5、6m 族 CastRange+1.0。
func rushDirectBand(def skilldata.Definition) float64 {
	if def.CastRange >= 5 {
		return def.CastRange + rushDirectBandExtraSix
	}
	return def.CastRange + rushDirectBandExtra
}

func rushTierFor(airborne bool) rushTier {
	if airborne {
		return rushTierAir
	}
	return rushTierGround
}

func rushFlagFor(tier rushTier) int32 {
	switch tier {
	case rushTierAir:
		return rushDashFlagAir
	case rushTierWater:
		return rushDashFlagWater
	default:
		return rushDashFlagGround
	}
}

func rushDistance(x1, y1, z1, x2, y2, z2 float64, tier rushTier) float64 {
	dx, dz := x2-x1, z2-z1
	if tier == rushTierAir {
		dy := y2 - y1
		return math.Sqrt(dx*dx + dy*dy + dz*dz)
	}
	return math.Hypot(dx, dz)
}

// rushAirDirect 离地直收：水平距离 ≤ 出招距离 + rushAirDirectExtra，且高差不超过
// HeightDiff（配置没给 HeightDiff 时不设高差闸）。
func rushAirDirect(def skilldata.Definition, dist2D, heightGap float64) bool {
	if dist2D > def.CastRange+rushAirDirectExtra {
		return false
	}
	return !(def.HeightDiff > 0 && heightGap > def.HeightDiff)
}

// panelRushRangeDelta 从玩家面板读取冲锋距离加成的运行时变化量（扣掉登录默认基准，避免重复计入）。
func panelRushRangeDelta(panel map[string]float64, key string, defaultBase float64) float64 {
	if len(panel) == 0 {
		return 0
	}
	v, ok := panel[key]
	if !ok {
		return 0
	}
	return v - defaultBase
}

// rushBandRange 计算冲锋技在指定档位下的生效冲锋距离上限（全配置驱动）：
//
//	全局基准（rush_range.ini：GRushRange+Add / ARushRange+Add / WRushRange+Add）
//	→ 地面带下不低于「直收带 + GRushRangeAdd」（6m 族直收带 7 已越过 6.5，带是 (7, 8.5]）
//	→ 静态包技能冲锋距离（skill_static.RushRange：地面 / 空中取覆盖，水中取较大值）
//	→ ＋ 面板冲锋距离加成（proppack GRushRangeAdd / ARushRangeAdd / WRushRangeAdd）
//	→ ＋ 招式参数包冲锋距离加成（skillpack GRushRange / ARushRange / WRushRange）。
func (s *Server) rushBandRange(pl *Player, def skilldata.Definition, tier rushTier) float64 {
	var cfg skilldata.RushRange
	if catalog := s.skillCatalog(); catalog != nil {
		cfg = catalog.RushRange()
	}
	var panel map[string]float64
	if pl != nil {
		panel = s.playerPanel(pl)
	}
	var base, panelDelta, skillAdd float64
	switch tier {
	case rushTierAir:
		if cfg.Air > 0 {
			base = cfg.Air + cfg.AirAdd
		} else {
			base = defaultAirRushBase + defaultAirRushAdd
		}
		if def.RushRange > 0 {
			base = def.RushRange
		}
		panelDelta = panelRushRangeDelta(panel, "ARushRangeAdd", defaultAirRushAdd)
		skillAdd = def.RushAirAdd
	case rushTierWater:
		if cfg.Water > 0 {
			base = cfg.Water + cfg.WaterAdd
		} else {
			base = defaultWaterRushBase + defaultWaterRushAdd
		}
		if def.RushRange > base {
			base = def.RushRange
		}
		panelDelta = panelRushRangeDelta(panel, "WRushRangeAdd", defaultWaterRushAdd)
		skillAdd = def.RushWaterAdd
	default:
		cfgBase, cfgAdd := defaultGroundRushBase+defaultGroundRushAdd, defaultGroundRushAdd
		if cfg.Ground > 0 {
			cfgBase, cfgAdd = cfg.Ground+cfg.GroundAdd, cfg.GroundAdd
		}
		base = math.Max(cfgBase, rushDirectBand(def)+cfgAdd)
		if def.RushRange > 0 {
			base = def.RushRange
		}
		panelDelta = panelRushRangeDelta(panel, "GRushRangeAdd", defaultGroundRushAdd)
		skillAdd = def.RushGroundAdd
	}
	total := base + panelDelta + skillAdd
	if total < 0 {
		return 0
	}
	return total
}

// rushBand 冲锋带 (直收带, 上限]；上限不越过直收带时 hi = 0（没有冲锋带）。
func (s *Server) rushBand(pl *Player, def skilldata.Definition, tier rushTier) (lo, hi float64) {
	lo, hi = rushDirectBand(def), s.rushBandRange(pl, def, tier)
	if hi <= lo {
		hi = 0
	}
	return lo, hi
}

// areaRushRange 范围点地冲锋的最远点距（2D，不分档）。
func (s *Server) areaRushRange(pl *Player, def skilldata.Definition, tier rushTier) float64 {
	var panel map[string]float64
	if pl != nil {
		panel = s.playerPanel(pl)
	}
	rangeAdd, skillAdd := def.RushGroundAdd, panelRushRangeDelta(panel, "GRushRangeAdd", defaultGroundRushAdd)
	if tier == rushTierAir {
		skillAdd, rangeAdd = def.RushAirAdd, panelRushRangeDelta(panel, "ARushRangeAdd", defaultAirRushAdd)
	}
	total := def.CastRange + areaRushRangeExtra + rangeAdd + skillAdd
	if total < 0 {
		return 0
	}
	return total
}

// rushSyncSpeed 冲刺同步条目速度（m/s）：逐技实测值 → 范围点地 35 / 25 → 面板档速
// （LandRushSpeed / AirRushSpeed 缺省 25 / 15）＋各自 Add ＋ SkillRushSpeedAdd。
func (s *Server) rushSyncSpeed(pl *Player, def skilldata.Definition, airborne, area bool) float64 {
	var panel map[string]float64
	if pl != nil {
		panel = s.playerPanel(pl)
	}
	speedKey, base := "LandRushSpeedAdd", defaultGroundRushSpeed
	if area {
		base = areaRushSpeedGround
	}
	if airborne {
		speedKey, base = "AirRushSpeedAdd", defaultAirRushSpeed
		if area {
			base = areaRushSpeedAir
		}
	}
	speed := base + panel[speedKey] + panel["SkillRushSpeedAdd"]
	if bySkill, ok := rushSyncSpeedBySkill[def.ID]; ok && !area {
		measured := bySkill.ground
		if airborne {
			measured = bySkill.air
		}
		if measured > 0 {
			speed = measured
		}
	}
	return math.Max(speed, 5.0)
}

// rushWeaponSlot 按技能 UseLimit 从 skill_use_limit 推导套路兵器位（0 = 不可推导）。
func (s *Server) rushWeaponSlot(useLimit int) int {
	if useLimit <= 0 {
		return 0
	}
	ul := s.useLimitCatalog()
	if ul == nil {
		return 0
	}
	for _, itemType := range ul.NeedWeapons(strconv.Itoa(useLimit)) {
		if slot, ok := rushWeaponSlotByItemType[itemType]; ok {
			return slot
		}
	}
	return 0
}

// resolveRushAction 冲锋动作名解析（三级解析）：
// ① 锁定包 LockG/A/WRushAction → ② 流程包 G/A/WRushAction →
// ③ UseLimit 套路武器位构造 → ④（空中）由地面动作推导 → ⑤ 缺省动作。
func (s *Server) resolveRushAction(def skilldata.Definition, tier rushTier) string {
	switch tier {
	case rushTierAir:
		if def.Lock.AirRushAction != "" {
			return def.Lock.AirRushAction
		}
		if def.Flow.ARushAction != "" {
			return def.Flow.ARushAction
		}
		if slot := s.rushWeaponSlot(def.UseLimit); slot > 0 {
			return fmt.Sprintf("qg_fastruning_s_%dh_01", slot)
		}
		ground := s.resolveRushAction(def, rushTierGround)
		if derived := strings.Replace(ground, "qg_fastrun", "qg_fastruning_s", 1); derived != ground {
			return derived
		}
		return defaultAirRushAction
	case rushTierWater:
		if def.Lock.WaterRushAction != "" {
			return def.Lock.WaterRushAction
		}
		if def.Flow.WRushAction != "" {
			return def.Flow.WRushAction
		}
		if slot := s.rushWeaponSlot(def.UseLimit); slot > 0 {
			return fmt.Sprintf("swim_rush_%dh_01", slot)
		}
		return defaultWaterRushAction
	default:
		if def.Lock.GroundRushAction != "" {
			return def.Lock.GroundRushAction
		}
		if def.Flow.GRushAction != "" {
			return def.Flow.GRushAction
		}
		if slot := s.rushWeaponSlot(def.UseLimit); slot > 0 {
			return fmt.Sprintf("qg_fastrun_%dh_01", slot)
		}
		return defaultRushAction
	}
}

// qinggongReleaseFrame 空中冲刺收尾的轻功终结符（0x21 空置条目）。
func qinggongReleaseFrame(ident wireIdent, x, y, z, orient float32) []byte {
	ident = ident.orFixed()
	return entergen.ServerAllDestFrame([]entergen.AllDestEntry{{
		ObjectID:   ident.objectID,
		OwnerID:    ident.ownerID,
		DestX:      x,
		DestY:      y,
		DestZ:      z,
		DestOrient: orient,
		Speed:      0,
		Motion3:    9.9,
		MoveFlags:  rushQinggongReleaseFlags,
	}})
}

// broadcastRushAOI 将施法者的裸 c61 冲锋帧广播给同场景其它在线玩家。
func (s *Server) broadcastRushAOI(pl *Player, frame []byte) {
	if pl == nil || len(frame) == 0 || s.players == nil {
		return
	}
	pl.npcMu.Lock()
	scene := pl.npcScene
	pl.npcMu.Unlock()
	if scene == "" {
		return
	}
	for _, other := range s.players.Snapshot() {
		if other == pl || other.State != PlOnline {
			continue
		}
		other.npcMu.Lock()
		same := other.npcScene == scene
		other.npcMu.Unlock()
		if same {
			s.sendToClient(other, frame)
		}
	}
}

// liveTargetPos 查询目标 NPC 当前服务端实时坐标；未知对象（非场景 NPC）返回 false。
func (s *Server) liveTargetPos(pl *Player, key uint64) ([3]float64, bool) {
	if pl == nil || key == 0 {
		return [3]float64{}, false
	}
	pl.npcMu.Lock()
	scene := pl.npcScene
	pl.npcMu.Unlock()
	if scene == "" {
		return [3]float64{}, false
	}
	spawn, ok := s.findNPCSpawn(scene, uint32(key))
	if !ok || spawn.OwnerID != uint32(key>>32) {
		return [3]float64{}, false
	}
	pos, _ := s.sceneNPCCatalog(scene).targetPos(spawn)
	return [3]float64{pos[0], pos[1], pos[2]}, true
}

// stopStageTimers 停掉暂存态名下的全部定时器（夹具时钟下句柄可能为 nil）。
func stopStageTimers(stage *stagedRush) {
	for _, timer := range []*time.Timer{stage.expiry, stage.landing, stage.airFollow} {
		if timer != nil {
			timer.Stop()
		}
	}
}

// dropRushSyncLocked 作废待发的冲刺同步条目（调用方持会话锁）。
func dropRushSyncLocked(st *combatState) {
	if st.rushSyncAt != nil {
		st.rushSyncAt.Stop()
	}
	st.rushSync, st.rushSyncAt = nil, nil
}

// clearStagedLocked 暂存收尾（换技/取消/授予被拒共用，调用方持会话锁）：停表，已授予则先
// 还原授予对（空中态补轻功终结符——授予档位是空中但人不在空中态的不补），再三清
// CurSkillID="" → [CurIsAirSkill=0] → m26 → PauseSkill=""（官服再武装同序；CurIsAirSkill=0
// 只在暂存簇带过 4 时发）。
func (s *Server) clearStagedLocked(ident wireIdent, st *combatState) [][]byte {
	stage := st.staged
	if stage == nil {
		return nil
	}
	stopStageTimers(stage)
	dropRushSyncLocked(st)
	st.staged, st.curSkill, st.locked, st.rushDash = nil, "", false, false
	b := &frameBuilder{ident: ident}
	if stage.granted {
		if stage.airState {
			b.add(qinggongReleaseFrame(ident, stage.dashPos[0], stage.dashPos[1], stage.dashPos[2], stage.dashPos[3]), nil)
		}
		b.prop("CantMove", entergen.ByteValue(0))
		b.prop("CantParry", entergen.Int32Value(0))
	}
	b.prop("CurSkillID", entergen.StringValue(""))
	if stage.airStage {
		b.prop("CurIsAirSkill", entergen.ByteValue(0))
	}
	b.custom(26)
	b.prop("PauseSkill", entergen.StringValue(""))
	return b.frames
}

// expireStaged 暂存窗到期（m25 的 30000ms）仍未授予：只清 CurSkillID（官服 技能 291，
// 105.873；m25 的窗由客户端自己收）。
func (s *Server) expireStaged(pl *Player, seq int) {
	st := &pl.combat
	st.mu.Lock()
	stage := st.staged
	if stage == nil || stage.seq != seq || stage.granted {
		st.mu.Unlock()
		return
	}
	skillID := stage.def.ID
	stopStageTimers(stage)
	dropRushSyncLocked(st)
	st.staged, st.curSkill, st.castAir = nil, "", false
	st.mu.Unlock()
	b := &frameBuilder{ident: pl.wireIdent()}
	b.prop("CurSkillID", entergen.StringValue(""))
	s.sendFrames(pl, b.frames)
	s.trace("skill %s staged rush expired seq=%d client=%d", skillID, seq, pl.Conn1)
}

// rushOnReport 位置上报驱动的进带判定（m15 / m220 / 位移包共用）：按档位（空中态，或人高于
// 目标）定地面 / 空中，地面量 2D、空中量 3D，落在冲锋带内即授予。无暂存或已授予时即时返回。
func (s *Server) rushOnReport(pl *Player, x, y, z float64) {
	if pl.rushHold {
		return // 到位申报的收编不触发（步行落地由 handleDashLanding 处理）
	}
	st := &pl.combat
	st.mu.Lock()
	stage := st.staged
	if stage == nil || stage.granted {
		st.mu.Unlock()
		return
	}
	def, targetKey, targetPos, seq := stage.def, stage.target, stage.targetPos, stage.seq
	st.mu.Unlock()

	if live, ok := s.liveTargetPos(pl, targetKey); ok {
		targetPos = live
	}
	airState := s.playerAirState(pl)
	tier := rushTierFor(s.playerAirborne(pl, y, targetPos[1]))
	_, hi := s.rushBand(pl, def, tier)
	if hi <= 0 {
		return
	}
	distance := rushDistance(x, y, z, targetPos[0], targetPos[1], targetPos[2], tier)
	if distance > hi || (tier == rushTierGround && distance <= rushDirectBand(def)) {
		return
	}
	s.grantStagedRush(pl, seq, tier, airState, x, y, z, targetPos)
}

// grantStagedRush 授予暂存中的冲锋：c61 授予簇 → AOI 广播 → 冲刺同步条目与落地兜底。
func (s *Server) grantStagedRush(pl *Player, seq int, tier rushTier, airState bool, x, y, z float64, targetPos [3]float64) {
	st := &pl.combat
	b := newFrameBuilder(pl)
	st.mu.Lock()
	stage := st.staged
	if stage == nil || stage.seq != seq || stage.granted {
		st.mu.Unlock()
		return
	}
	c61, ok := s.rushGrantLocked(pl, st, b, stage, tier, airState, x, y, z, targetPos, filetimeMS(combatNow()))
	st.mu.Unlock()
	if !ok {
		s.sendFrames(pl, b.frames)
		return
	}
	s.sendFrames(pl, b.frames)
	s.afterRushGrant(pl, seq, b.frames[c61])
	s.trace("skill %s rush granted tier=%d air=%t dist=%.2f dest=(%.2f,%.2f,%.2f) client=%d",
		stage.def.ID, tier, airState, rushDistance(x, y, z, targetPos[0], targetPos[1], targetPos[2], tier),
		stage.dashDest[0], stage.dashDest[1], stage.dashDest[2], pl.Conn1)
}

// rushConsumeLocked 授予 / 步行落地时结算冷却与消耗（调用方持会话锁、已过消耗闸门）：
// 冷却行 → [MPRatio/MP] → [HPRatio/HP] → [QingGongPoint] → [SP]，帧追加进 cost。
func (s *Server) rushConsumeLocked(pl *Player, st *combatState, cost *frameBuilder, def skilldata.Definition,
	hpCost, mpCost, spCost, qgCost int, nowMS int64) bool {
	rowFrames, rows, err := writeCooldownRows(cost.ident.objectID, cost.ident.ownerID, st.cooldowns, def, nowMS)
	if err != nil {
		s.trace("skill %s rush grant cooldown rows encode failed client=%d: %v", def.ID, pl.Conn1, err)
		return false
	}
	cost.frames = append(cost.frames, rowFrames...)
	st.cooldowns = rows
	if mpCost > 0 {
		cost.prop("MPRatio", entergen.Int32Value(mpRatio(st.mp-mpCost, playerMaxMP(pl))))
		cost.prop("MP", entergen.Int32Value(int32(st.mp-mpCost)))
	}
	st.mp -= mpCost
	if hpCost > 0 {
		st.live.hp = max(st.live.hp-hpCost, 1)
		if r, ok := st.live.hpRatioChange(); ok {
			cost.prop("HPRatio", entergen.Int32Value(r))
		}
		cost.prop("HP", entergen.Int32Value(int32(st.live.hp)))
		// 气血消耗同样下移淤血线（pvp.go；与 planSkillCast 的 hpCost 同口径）。
		if hitHP := max(st.live.hitHP-hpCost/2, 0); hitHP != st.live.hitHP {
			st.live.hitHP = hitHP
			if r, ok := st.live.hitRatioChange(); ok {
				cost.prop("HitHPRatio", entergen.Int32Value(r))
			}
			cost.prop("HitHP", entergen.Int32Value(int32(hitHP)))
		}
	}
	if qgCost > 0 && st.qinggong > 0 {
		st.qinggong = max(st.qinggong-qgCost, 0)
		cost.prop("QingGongPoint", entergen.Int32Value(int32(st.qinggong)))
	}
	if spCost > 0 {
		st.live.sp = max(st.live.sp-spCost, 0)
		cost.prop("SP", entergen.Int32Value(int32(st.live.sp)))
	}
	st.lastTaoLu = def.TaoLu
	return true
}

// rushShortCode 授予 / 步行落地时刻的消耗闸门（0＝够；末位是 m707 的结果位）。
func (s *Server) rushShortCode(pl *Player, st *combatState, def skilldata.Definition) (int, int, int, int, int) {
	st.ensureVitals(pl)
	s.ensureLiveLocked(st, pl)
	hpCost, mpCost, spCost, qgCost := effectiveSkillConsume(pl, st, def)
	switch {
	case mpCost > st.mp:
		return hpCost, mpCost, spCost, qgCost, useSkillResultMPLess
	case spCost > st.live.sp:
		return hpCost, mpCost, spCost, qgCost, useSkillResultSPLess
	case hpCost > 0 && st.live.hp <= hpCost:
		return hpCost, mpCost, spCost, qgCost, useSkillResultHPLess
	}
	return hpCost, mpCost, spCost, qgCost, 0
}

// rushBindPoint c61 落点：目标身前 rushBindDistance（方向取玩家当前上报位，零向量沿 +Z），
// y = 目标 y + rushDestLift；低→高空中档取目标平面。
func rushBindPoint(targetPos [3]float64, x, y, z float64, tier rushTier) (float64, float64, float64) {
	dx, dz := x-targetPos[0], z-targetPos[2]
	if norm := math.Hypot(dx, dz); norm > 1e-6 {
		dx, dz = dx/norm*rushBindDistance, dz/norm*rushBindDistance
	} else {
		dx, dz = 0, rushBindDistance
	}
	destY := targetPos[1] + rushDestLift
	if tier == rushTierAir && y < targetPos[1] {
		destY = targetPos[1]
	}
	return targetPos[0] + dx, destY, targetPos[2] + dz
}

// rushGrantLocked c61 授予簇（调用方持会话锁；stage 已挂在 st.staged 上且未授予）：
// c61 → CantMove=1 → CantParry=1 → 冷却行 → 消耗帧。此刻结算冷却与消耗，不够则三清暂存并回
// m707[码]，返回 false。返回 c61 帧在 b.frames 里的下标。
func (s *Server) rushGrantLocked(pl *Player, st *combatState, b *frameBuilder, stage *stagedRush, tier rushTier, airState bool,
	x, y, z float64, targetPos [3]float64, nowMS int64) (int, bool) {
	def := stage.def
	hpCost, mpCost, spCost, qgCost, code := s.rushShortCode(pl, st, def)
	cost := &frameBuilder{ident: b.ident}
	if code == 0 && !s.rushConsumeLocked(pl, st, cost, def, hpCost, mpCost, spCost, qgCost, nowMS) {
		code = -1
	}
	if code != 0 {
		b.frames = append(b.frames, s.clearStagedLocked(b.ident, st)...)
		if code > 0 {
			b.custom(707, entergen.CustomInt(int32(useSkillResultBase+code)))
		}
		return -1, false
	}
	destX, destY, destZ := rushBindPoint(targetPos, x, y, z, tier)
	action := s.resolveRushAction(def, tier)
	f32 := entergen.CustomFloat32
	c61 := len(b.frames)
	b.custom(24, b.selfValue(), entergen.CustomInt(61),
		f32(float32(destX)), f32(float32(destY)), f32(float32(destZ)),
		entergen.CustomInt(rushFlagFor(tier)), entergen.CustomString(action))
	b.prop("CantMove", entergen.ByteValue(1))
	b.prop("CantParry", entergen.Int32Value(1))
	b.frames = append(b.frames, cost.frames...)
	stage.granted, stage.airborne, stage.airState = true, tier == rushTierAir, airState
	stage.targetPos = targetPos
	stage.dashPos = [4]float32{float32(x), float32(y), float32(z),
		normalizeOrient(towardOrient(x, z, targetPos[0], targetPos[2]))}
	stage.dashDest = [3]float32{float32(destX), float32(destY), float32(destZ)}
	st.locked, st.rushDash = true, true
	return c61, true
}

// afterRushGrant 授予帧发出之后：裸 c61 广播 AOI，排冲刺同步条目与落地兜底。
func (s *Server) afterRushGrant(pl *Player, seq int, c61Frame []byte) {
	s.broadcastRushAOI(pl, c61Frame)
	s.armRushFollowups(pl, seq)
}

// armRushFollowups 授予后的随帧与兜底：冲刺同步条目（待与下一条本人回显同帧，rushSyncFlushDelay
// 内没有回显就单发）、落地兜底（m212 迟迟不到就在玩家上报位就地释放）、空中锁定冲锋的
// m707[29]。落地先到则同步条目作废（settleRushLanding）。
func (s *Server) armRushFollowups(pl *Player, seq int) {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	stage := st.staged
	if stage == nil || stage.seq != seq || !stage.granted {
		return
	}
	// 条目目的地＝c61 落点（地面档 Y 取目标平面）、角度朝目标、速度取逐技表；官服样本
	//（技能4 241.024 / 230.265）：dst=(c61 落点 x, 目标 y | c61 落点 y, c61 落点 z)。
	speed := s.rushSyncSpeed(pl, stage.def, stage.airborne, stage.area)
	destY := stage.targetPos[1]
	if stage.airborne {
		destY = float64(stage.dashDest[1])
	}
	orient := float64(stage.dashPos[3])
	rotate := 0.0
	if math.Hypot(stage.targetPos[0]-float64(stage.dashPos[0]), stage.targetPos[2]-float64(stage.dashPos[2])) > 0.05 {
		if presenceTurn(pl.move.face, orient) < 0 {
			rotate = -2 * math.Pi
		} else {
			rotate = 2 * math.Pi
		}
	}
	flags := rushSyncFlagGround
	if stage.airborne {
		flags = rushSyncFlagAir
	}
	st.rushSync = &entergen.AllDestEntry{
		DestX: stage.dashDest[0], DestY: float32(destY), DestZ: stage.dashDest[2],
		DestOrient: float32(orient), Speed: float32(speed), Rotate: float32(rotate),
		Motion2: pl.move.air[0], Motion3: pl.move.air[1], MoveFlags: flags,
	}
	pl.move.face = orient
	st.rushSyncAt = combatAfterFunc(rushSyncFlushDelay, func() {
		s.onEventLoop(func() { s.flushRushSync(pl, seq) })
	})
	dist3D := rushDistance(float64(stage.dashPos[0]), float64(stage.dashPos[1]), float64(stage.dashPos[2]),
		float64(stage.dashDest[0]), float64(stage.dashDest[1]), float64(stage.dashDest[2]), rushTierAir)
	watch := time.Duration(dist3D/speed*float64(time.Second)) + 500*time.Millisecond
	if watch < rushLandingWatch {
		watch = rushLandingWatch
	}
	stage.landing = combatAfterFunc(watch, func() {
		s.onEventLoop(func() { s.rushLandingFallback(pl, seq) })
	})
	if stage.airborne && !stage.area {
		stage.airFollow = combatAfterFunc(rushAirGrantFollowDelay, func() {
			s.onEventLoop(func() { s.rushAirGrantFollow(pl, seq) })
		})
	}
}

// rushAirGrantFollow 空中授予的随帧 m707[29]。
func (s *Server) rushAirGrantFollow(pl *Player, seq int) {
	if pl.State != PlOnline {
		return
	}
	st := &pl.combat
	st.mu.Lock()
	active := st.staged != nil && st.staged.seq == seq && st.staged.granted
	st.mu.Unlock()
	if !active {
		return
	}
	if frame, err := entergen.CustomMessageFrame(707, entergen.CustomInt(rushAirGrantFollowCode)); err == nil {
		s.sendToClient(pl, frame)
	}
}

// stageRushLocked 暂存受理簇（调用方持会话锁）：CurSkillID → [CurIsAirSkill=4] →
// [CurSkillTarget] → m25(30000,"skill_pause") → PauseSkill → m707[15] → [LogicState=2]。
// airborne＝受理时空中态（站高处打低处的空中档不带 CurIsAirSkill=4）。
func (s *Server) stageRushLocked(pl *Player, st *combatState, b *frameBuilder, def skilldata.Definition,
	cast skillCast, target skillTarget, airborne bool) *stagedRush {
	window := def.PauseTimeMS
	if window <= 0 {
		window = 30000
	}
	b.prop("CurSkillID", entergen.StringValue(def.ID))
	if airborne {
		b.prop("CurIsAirSkill", entergen.ByteValue(4))
	}
	b.skillTarget(cast.targetKey(), st)
	b.custom(25, entergen.CustomInt(int32(window)), entergen.CustomString("skill_pause"))
	b.prop("PauseSkill", entergen.StringValue(def.ID))
	b.custom(707, entergen.CustomInt(useSkillStateStaged))
	drawWeaponOnCastLocked(b, st)
	st.castSeq++
	stage := &stagedRush{def: def, seq: st.castSeq, target: cast.targetKey(),
		targetPos: target.pos, targetName: target.name, airStage: airborne}
	stage.expiry = combatAfterFunc(time.Duration(window)*time.Millisecond, func() {
		s.onEventLoop(func() { s.expireStaged(pl, stage.seq) })
	})
	st.staged, st.curSkill, st.castAir = stage, def.ID, airborne
	return stage
}

// planLockRushLocked 单体锁定冲锋技的按压分流（调用方持会话锁；冷却 / 消耗闸门已过）。
// 返回 handled＝本次按压到此为止（暂存 / 受理即授），否则 air＝空中态直收（走通用直收簇，
// CurSkillID 后带 CurIsAirSkill=4）。
func (s *Server) planLockRushLocked(pl *Player, st *combatState, b *frameBuilder, def skilldata.Definition,
	cast skillCast, target skillTarget, distance float64, nowMS int64) (frames [][]byte, follow func(), handled, air bool) {
	x, y, z := float64(cast.x), float64(cast.y), float64(cast.z)
	airState := s.playerAirState(pl)
	tier := rushTierFor(s.playerAirborne(pl, y, target.pos[1]))
	lo, hi := s.rushBand(pl, def, tier)
	if tier == rushTierGround && distance <= lo {
		return nil, nil, false, false // 地面直收带内
	}
	if airState && rushAirDirect(def, distance, math.Abs(target.pos[1]-y)) {
		return nil, nil, false, true // 空中态直收
	}
	// 按压点已在冲锋带内：受理簇里直接接 c61 授予簇，没有 m25。不等客户端的接近上报——
	// 走向目标由客户端 / 玩家自己控制，服务端只管冲锋（2026-12-07 用户裁决）。官服首按是
	// 先暂存、c61 在按压后 116~267ms（等它的接近上报，17 例），再武装才是这个形（技能4
	// 187.197：CurSkillID → CurSkillTarget → c61，同一突发）；2433 真机定案同向：本服登录
	// 方言下客户端没有「按下即走」，站立按压零 m15/m220 上报，单等上报＝地面带死。
	if pressDist := rushDistance(x, y, z, target.pos[0], target.pos[1], target.pos[2], tier); hi > 0 && pressDist <= hi {
		b.prop("CurSkillID", entergen.StringValue(def.ID))
		b.skillTarget(cast.targetKey(), st)
		st.castSeq++
		// 即授形全程不碰 CurIsAirSkill：受理不带 4，收招 / 清暂存也不补 0（官服技能4 60.697 /
		// 187.197 两例全同）。
		stage := &stagedRush{def: def, seq: st.castSeq, target: cast.targetKey(),
			targetPos: target.pos, targetName: target.name}
		st.staged, st.curSkill, st.castAir = stage, def.ID, false
		c61, ok := s.rushGrantLocked(pl, st, b, stage, tier, airState, x, y, z, target.pos, nowMS)
		if !ok {
			frames, _ = b.done()
			return frames, nil, true, false
		}
		b.custom(707, entergen.CustomInt(useSkillStateStaged))
		drawWeaponOnCastLocked(b, st)
		frames, _ = b.done()
		if b.err != nil {
			return nil, nil, true, false
		}
		s.trace("skill %s rush granted at press dist=%.2f tier=%d air=%t client=%d", def.ID, distance, tier, airState, pl.Conn1)
		return frames, func() { s.afterRushGrant(pl, stage.seq, frames[c61]) }, true, false
	}
	// 带外：暂存（冷却 / 消耗在授予时结算），等客户端自己的位移上报进带再授予。
	s.stageRushLocked(pl, st, b, def, cast, target, airState)
	s.trace("skill %s staged rush dist=%.2f air=%t tier=%d band=%.1f..%.1f client=%d",
		def.ID, distance, airState, tier, lo, hi, pl.Conn1)
	frames, follow = b.done()
	return frames, follow, true, false
}

// areaLeadTrustDist 领头位置对的取位信任半径：存档位离按压位超过它就不取存档位。
var areaLeadTrustDist = rule.Float("QingGong", "AreaLeadTrustDist", "Value", 3.0, "范围点地冲锋：领步点可信的距离（米）")

// areaLeadLocked 范围点地技受理簇领头的位置对：位置取服务端存档位（官服取它自己的位置，
// 与按压位差在零点几米内；没有存档位、或存档位离按压位超过 areaLeadTrustDist——上报没被
// 收编留下的旧位——取按压位，免得把人拽回旧位），朝向＝自此指向地面点；m337 无尾参
// （官服 技能4 241.024 / 230.265）。
func (s *Server) areaLeadLocked(pl *Player, b *frameBuilder, cast skillCast) {
	x, y, z := cast.x, cast.y, cast.z
	if p := pl.roleState.Position; pl.haveRoleState && (p[0] != 0 || p[1] != 0 || p[2] != 0) &&
		math.Hypot(p[0]-float64(cast.x), p[2]-float64(cast.z)) <= areaLeadTrustDist {
		x, y, z = float32(p[0]), float32(p[1]), float32(p[2])
	}
	orient := normalizeOrient(towardOrient(float64(x), float64(z), float64(cast.groundX), float64(cast.groundZ)))
	b.location(x, y, z, orient)
	b.custom(337, b.selfValue(), entergen.CustomFloat32(x), entergen.CustomFloat32(y),
		entergen.CustomFloat32(z), entergen.CustomFloat32(orient))
	pl.move.face = float64(orient) // 服务端给玩家下的朝向：此后起跳 / 腾空回显的角度取它
}

// planAreaRushLocked 范围点地冲锋技（CanRush + 无锁定目标 + 211 带地面点）的受理分流（调用方
// 持会话锁）：≤3.5 返回 handled=false 走直收；超最远点距拒 m1[2,"9041"]；其余受理即授。
func (s *Server) planAreaRushLocked(pl *Player, st *combatState, b *frameBuilder, def skilldata.Definition,
	cast skillCast, nowMS int64) (frames [][]byte, follow func(), handled bool) {
	gx, gy, gz := float64(cast.groundX), float64(cast.groundY), float64(cast.groundZ)
	dist := math.Hypot(gx-float64(cast.x), gz-float64(cast.z))
	if dist <= areaRushDirectDist {
		return nil, nil, false
	}
	airState := s.playerAirState(pl)
	tier := rushTierFor(s.playerAirborne(pl, float64(cast.y), gy))
	if maxRange := s.areaRushRange(pl, def, tier); dist > maxRange {
		b.custom(1, entergen.CustomInt(2), resultText(useSkillResultTooFar))
		s.trace("skill %s area rush out of range dist=%.2f max=%.2f client=%d", def.ID, dist, maxRange, pl.Conn1)
		frames, _ = b.done()
		return frames, nil, true
	}
	s.areaLeadLocked(pl, b, cast)
	b.prop("CurSkillID", entergen.StringValue(def.ID))
	b.skillTarget(0, st)
	st.castSeq++
	stage := &stagedRush{def: def, seq: st.castSeq, targetPos: [3]float64{gx, gy, gz},
		ground: [3]float32{cast.groundX, cast.groundY, cast.groundZ}, area: true}
	st.staged, st.curSkill, st.castAir = stage, def.ID, false
	c61, ok := s.rushGrantLocked(pl, st, b, stage, tier, airState, float64(cast.x), float64(cast.y), float64(cast.z),
		stage.targetPos, nowMS)
	if !ok {
		frames, _ = b.done()
		return frames, nil, true
	}
	b.custom(707, entergen.CustomInt(useSkillStateStaged))
	drawWeaponOnCastLocked(b, st)
	frames, _ = b.done()
	if b.err != nil {
		return nil, nil, true
	}
	s.trace("skill %s area rush dash dist=%.2f tier=%d client=%d", def.ID, dist, tier, pl.Conn1)
	return frames, func() { s.afterRushGrant(pl, stage.seq, frames[c61]) }, true
}

// rushLandingFrames 落地释放簇（锚 = 落地位）。调用方持会话锁。锁定技受理
// 即交手：三件套紧随 m26（官服技能4 包 20.538），首击只刷新关系行；返回的
// 广播项由调用方在帧发给本人之后交给 broadcastEngagement。
//
// 帧序（官服 62 例逐帧签名，tmp/rushcheck/q27.py）：
//
//	CantMove=0 → CantParry=0 → 0x1F（落地位，朝向＝m212 自报朝向归一到 [0,2π)——75 例
//	全同，官服技能1 154.665：m212 −0.48 → 0x1F 5.8026）→ CurBreathState=0 →
//	PauseSkill="" → m26 → [交手三件套] → 0x1F/m337（转向目标，尾参 0）→
//	[LastNG|WGAttackNpc] → m24 40 → m19 → CantMove=1 → CantParry=1 → 0x1F
//
// CurBreathState=0 与 LastNG / LastWGAttackNpc 官服是值变化才发的行（62 例落地里
// CurBreathState 只 2 例、Last 行 12 例；按技能分内 / 外功两行），本仓不建模这两个状态，
// 沿旧落地簇的写法恒发 CurBreathState=0（女号包 207.777 的形）与 LastWGHit。
func (s *Server) rushLandingFrames(pl *Player, st *combatState, def skilldata.Definition, stage *stagedRush, pos [4]float32) (*frameBuilder, []engageBroadcast) {
	orient := towardOrient(float64(pos[0]), float64(pos[2]), stage.targetPos[0], stage.targetPos[2])
	facing := normalizeOrient(orient)
	f32 := entergen.CustomFloat32
	ident := pl.wireIdent()
	b := &frameBuilder{ident: ident}
	if stage.airState {
		b.add(qinggongReleaseFrame(ident, pos[0], pos[1], pos[2], facing), nil)
	}
	b.prop("CantMove", entergen.ByteValue(0))
	b.prop("CantParry", entergen.Int32Value(0))
	b.location(pos[0], pos[1], pos[2], normalizeOrient(pos[3]))
	b.prop("CurBreathState", entergen.Int32Value(0))
	b.prop("PauseSkill", entergen.StringValue(""))
	b.custom(26)
	engage := s.lockEngageLocked(pl, st, b, s.skillTargets(pl, def, rushCast(def, pos, stage.target)), combatNow())
	b.location(pos[0], pos[1], pos[2], facing)
	b.custom(337, b.selfValue(), f32(pos[0]), f32(pos[1]), f32(pos[2]), f32(facing), entergen.CustomInt(0))
	if stage.targetName != "" {
		b.prop("LastWGAttackNpc", entergen.StringValue(stage.targetName))
	}
	b.prop("LastWGHit", entergen.Float32Value(100))
	b.custom(24, targetValue(stage.target), entergen.CustomInt(40), entergen.CustomInt(1), b.selfValue())
	cast := skillCast{skill: def.ID, x: pos[0], y: pos[1], z: pos[2],
		targetID: uint32(stage.target), targetOwner: uint32(stage.target >> 32), hasTarget: true}
	b.custom(19, skillLockMessageValues(b.ident, def, def.ID, cast, stage.targetPos, orient)...)
	b.prop("CantMove", entergen.ByteValue(1))
	b.prop("CantParry", entergen.Int32Value(1))
	b.location(pos[0], pos[1], pos[2], facing)
	return b, engage
}

// rushWalkInLocked 步行落地簇（调用方持会话锁；暂存未授予时收到 m212＝客户端自己走到了位，
// 官服技能 884）：PauseSkill="" → m26 → 交手三件套 → 冷却行 → MPRatio/MP → 0x1F → m337 →
// LastWGAttackNpc → LastWGHit → m24 40 → m19 → CantMove=1 → CantParry=1。冷却 / 消耗此刻才
// 结算，不够则三清暂存并回 m707[码]（返回 false）。
func (s *Server) rushWalkInLocked(pl *Player, st *combatState, b *frameBuilder, stage *stagedRush,
	pos [4]float32, nowMS int64) ([]engageBroadcast, bool) {
	def := stage.def
	hpCost, mpCost, spCost, qgCost, code := s.rushShortCode(pl, st, def)
	cost := &frameBuilder{ident: b.ident}
	if code == 0 && !s.rushConsumeLocked(pl, st, cost, def, hpCost, mpCost, spCost, qgCost, nowMS) {
		code = -1
	}
	if code != 0 {
		b.frames = append(b.frames, s.clearStagedLocked(b.ident, st)...)
		if code > 0 {
			b.custom(707, entergen.CustomInt(int32(useSkillResultBase+code)))
		}
		return nil, false
	}
	orient := towardOrient(float64(pos[0]), float64(pos[2]), stage.targetPos[0], stage.targetPos[2])
	facing := normalizeOrient(orient)
	f32 := entergen.CustomFloat32
	b.prop("PauseSkill", entergen.StringValue(""))
	b.custom(26)
	engage := s.lockEngageLocked(pl, st, b, s.skillTargets(pl, def, rushCast(def, pos, stage.target)), combatNow())
	b.frames = append(b.frames, cost.frames...)
	b.location(pos[0], pos[1], pos[2], facing)
	b.custom(337, b.selfValue(), f32(pos[0]), f32(pos[1]), f32(pos[2]), f32(facing), entergen.CustomInt(0))
	if stage.targetName != "" {
		b.prop("LastWGAttackNpc", entergen.StringValue(stage.targetName))
	}
	b.prop("LastWGHit", entergen.Float32Value(100))
	b.custom(24, targetValue(stage.target), entergen.CustomInt(40), entergen.CustomInt(1), b.selfValue())
	cast := skillCast{skill: def.ID, x: pos[0], y: pos[1], z: pos[2],
		targetID: uint32(stage.target), targetOwner: uint32(stage.target >> 32), hasTarget: true}
	b.custom(19, skillLockMessageValues(b.ident, def, def.ID, cast, stage.targetPos, orient)...)
	b.prop("CantMove", entergen.ByteValue(1))
	b.prop("CantParry", entergen.Int32Value(1))
	return engage, true
}

// rushAreaLandingLocked 范围点地冲锋的落地簇（调用方持会话锁；官服技能4 241.024 / 230.265，
// 16 例里 10 例是这个形）：CantMove=0 → CantParry=0 → 0x1F（落地位，取 m212 朝向）→ m26 →
// 朝地面点的 0x1F/m337（无尾参）→ m20(动作, 无目标, 0, 0.0, 地面点)。返回出招朝向与出招
// 动作名（命中计划用）。
func (s *Server) rushAreaLandingLocked(pl *Player, st *combatState, b *frameBuilder, stage *stagedRush,
	pos [4]float32) (float32, string) {
	def := stage.def
	f32 := entergen.CustomFloat32
	toward := normalizeOrient(towardOrient(float64(pos[0]), float64(pos[2]), float64(stage.ground[0]), float64(stage.ground[2])))
	b.prop("CantMove", entergen.ByteValue(0))
	b.prop("CantParry", entergen.Int32Value(0))
	b.location(pos[0], pos[1], pos[2], normalizeOrient(pos[3]))
	b.custom(26)
	b.location(pos[0], pos[1], pos[2], toward)
	b.custom(337, b.selfValue(), f32(pos[0]), f32(pos[1]), f32(pos[2]), f32(toward))
	action := skillAction(st, def)
	b.custom(20, b.selfValue(), entergen.CustomString(action), entergen.CustomObject(0, 0),
		entergen.CustomInt(0), entergen.CustomFloat32(0), f32(stage.ground[0]), f32(stage.ground[1]), f32(stage.ground[2]))
	return toward, action
}

// rushWalkInTooFar 步行落地的到位闸（调用方持会话锁）：目标在服务端目录里、且申报位离它仍
// 超出当前档位的冲锋带 → true（不释放）。目标已不在目录（死亡 / 消失）不设闸，照旧释放。
func (s *Server) rushWalkInTooFar(pl *Player, stage *stagedRush, pos [4]float64) bool {
	targetPos, ok := s.liveTargetPos(pl, stage.target)
	if !ok {
		return false
	}
	tier := rushTierFor(s.playerAirborne(pl, pos[1], targetPos[1]))
	_, hi := s.rushBand(pl, stage.def, tier)
	return hi > 0 && rushDistance(pos[0], pos[1], pos[2], targetPos[0], targetPos[1], targetPos[2], tier) > hi
}

// settleRushLanding 落地收尾（调用方持会话锁）：消费暂存态，CurSkillID 保持到出招锁
// 到期由 finishCast 清。
func settleRushLanding(st *combatState, stage *stagedRush) (seq int) {
	stopStageTimers(stage)
	dropRushSyncLocked(st)
	st.staged, st.curSkill, st.locked, st.rushDash, st.castSeq = nil, stage.def.ID, true, false, stage.seq
	return stage.seq
}

// handleDashLanding C2S m212 冲锋到位申报 [212, x, y, z, 朝向, 尾]：位置收编后有暂存则
// 已授予 → 落地簇、未授予 → 步行落地簇（尾值不参与判定；离目标仍超出冲锋带的不释放——
// 官服步行落地都在直收带内到位，半路松手 / 伪造的到位申报不能隔空出招）；无暂存的 212
// 官服零回应（仅位置收编）。
func (s *Server) handleDashLanding(pl *Player, message entergen.CustomInbound) {
	values := message.Values
	if len(values) < 5 {
		return
	}
	var pos [4]float32
	for i := range pos {
		value, ok := finiteFloat(values[1+i])
		if !ok {
			return
		}
		pos[i] = value
	}
	pos64 := [4]float64{float64(pos[0]), float64(pos[1]), float64(pos[2]), float64(pos[3])}
	// 暂存未授予时的到位申报＝客户端自己走到了位：这次收编不触发进带授予（没发过 c61）。
	st := &pl.combat
	st.mu.Lock()
	hold := st.staged != nil && !st.staged.granted
	st.mu.Unlock()
	pl.rushHold = hold
	s.absorbPlayerPosition(pl, pos64)
	pl.rushHold = false
	s.relayPlayerRelocate(pl, pos64) // 冲锋落位：看得到我的人先收 0x1F 再收停止记录（presence.go）

	nowMS := filetimeMS(combatNow())
	st.mu.Lock()
	stage := st.staged
	if stage == nil {
		st.mu.Unlock()
		return
	}
	facing := pos[3]
	b := &frameBuilder{ident: pl.wireIdent()}
	var engage []engageBroadcast
	var action string
	switch {
	case stage.granted && stage.area:
		facing, action = s.rushAreaLandingLocked(pl, st, b, stage, pos)
	case stage.granted:
		b, engage = s.rushLandingFrames(pl, st, stage.def, stage, pos)
		facing = normalizeOrient(towardOrient(float64(pos[0]), float64(pos[2]), stage.targetPos[0], stage.targetPos[2]))
	default:
		if s.rushWalkInTooFar(pl, stage, pos64) {
			s.trace("skill %s walk-in release refused: still out of rush band client=%d", stage.def.ID, pl.Conn1)
			st.mu.Unlock()
			return
		}
		var ok bool
		engage, ok = s.rushWalkInLocked(pl, st, b, stage, pos, nowMS)
		if !ok {
			st.mu.Unlock()
			s.sendFrames(pl, b.frames)
			return
		}
		facing = normalizeOrient(towardOrient(float64(pos[0]), float64(pos[2]), stage.targetPos[0], stage.targetPos[2]))
	}
	if b.err != nil {
		st.mu.Unlock()
		s.trace("skill %s rush landing encode failed client=%d: %v", stage.def.ID, pl.Conn1, b.err)
		return
	}
	def, target, area := stage.def, stage.target, stage.area
	seq := settleRushLanding(st, stage)
	st.mu.Unlock()
	s.notePlayerFacing(pl, float64(facing))
	s.sendFrames(pl, b.frames)
	s.broadcastEngagement(pl, engage)
	// 命中计划自落地起算（抓包：m19@207.777 → 判定 208.229/208.459/208.741）。
	var lastHit time.Duration
	if area {
		cast := skillCast{skill: def.ID, x: pos[0], y: pos[1], z: pos[2], orient: facing,
			groundX: stage.ground[0], groundY: stage.ground[1], groundZ: stage.ground[2], hasGround: true}
		lastHit = s.scheduleSkillHits(pl, def, cast, action, 0)
	} else {
		lastHit = s.scheduleSkillHits(pl, def, rushCast(def, pos, target), def.ID, 0)
	}
	s.scheduleFinish(pl, def, seq, true, lastHit)
	s.trace("skill %s rush landed seq=%d client=%d", def.ID, seq, pl.Conn1)
}

// rushCast 落地后的施放参数（命中计划的目标与出招位取自落地帧）。
func rushCast(def skilldata.Definition, pos [4]float32, target uint64) skillCast {
	return skillCast{skill: def.ID, x: pos[0], y: pos[1], z: pos[2], orient: pos[3],
		targetID: uint32(target), targetOwner: uint32(target >> 32), hasTarget: true}
}

// rushLandingFallback 授予后在兜底时间内未收到 m212：在玩家当前上报位就地释放（不写 bind 落点）。
func (s *Server) rushLandingFallback(pl *Player, seq int) {
	st := &pl.combat
	st.mu.Lock()
	stage := st.staged
	if stage == nil || stage.seq != seq || !stage.granted {
		st.mu.Unlock()
		return
	}
	reported := pl.roleState.Position
	pos := [4]float32{float32(reported[0]), float32(reported[1]), float32(reported[2]), float32(reported[3])}
	b := &frameBuilder{ident: pl.wireIdent()}
	var engage []engageBroadcast
	var action string
	facing := pos[3]
	if stage.area {
		facing, action = s.rushAreaLandingLocked(pl, st, b, stage, pos)
	} else {
		b, engage = s.rushLandingFrames(pl, st, stage.def, stage, pos)
		facing = normalizeOrient(towardOrient(float64(pos[0]), float64(pos[2]), stage.targetPos[0], stage.targetPos[2]))
	}
	if b.err != nil {
		st.mu.Unlock()
		return
	}
	def, target, area := stage.def, stage.target, stage.area
	seq = settleRushLanding(st, stage)
	st.mu.Unlock()
	s.notePlayerFacing(pl, float64(facing))
	s.sendFrames(pl, b.frames)
	s.broadcastEngagement(pl, engage)
	var lastHit time.Duration
	if area {
		lastHit = s.scheduleSkillHits(pl, def, skillCast{skill: def.ID, x: pos[0], y: pos[1], z: pos[2], orient: facing,
			groundX: stage.ground[0], groundY: stage.ground[1], groundZ: stage.ground[2], hasGround: true}, action, 0)
	} else {
		lastHit = s.scheduleSkillHits(pl, def, rushCast(def, pos, target), def.ID, 0)
	}
	s.scheduleFinish(pl, def, seq, true, lastHit)
	s.trace("skill %s rush landing fallback seq=%d client=%d", def.ID, seq, pl.Conn1)
}

// handleRushApproach C2S m220 冲锋接近上报 [220, x, y, z, 朝向]：位置收编
// （absorbPlayerPosition 尾部驱动进带判定）。
func (s *Server) handleRushApproach(pl *Player, message entergen.CustomInbound) {
	values := message.Values
	if len(values) < 5 {
		return
	}
	var pos [4]float64
	for i := range pos {
		value, ok := customFloat(values[1+i])
		if !ok {
			return
		}
		pos[i] = value
	}
	s.absorbPlayerPosition(pl, pos)
}

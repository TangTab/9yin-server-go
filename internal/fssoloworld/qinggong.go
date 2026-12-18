package fssoloworld

// qinggong.go 大轻功（高阶轻功）服务端状态机——数据目录登记、记录块整推、
// C2S 217 激活 / 关闭 / 遗忘、高阶轻功值池与链路受理（docs/combat/大轻功系统
// 模型设计书.md）。链路帧组见 qinggonglink.go；落地检测与自机航点见
// qinggongland.go；御风两段流见 yufeng.go。
//
// 消息号（线上自定义消息；参考仓文档的「728/729」是离线解码器把类型字节并进
// 消息号的误读，官服抓包 hex 逐字节解出正是 216/217）：
//
//	216 [216, "qinggong_N", 0|1]   链动作开始 / 结束上报（marker 只认 0/1）
//	217 [217, 1|2|7, id]           激活 / 关闭 / 遗忘
//	217 [217, 6, "qgskill_gj_air_rush_1_typM", float] 空中冲刺（段号不可信，只取 typM）
//	249 御风蓄力完成；1021 [1021, "buff名"] 移除 buff（yufeng.go）
//
// 状态放置：链路会话态在 Player（qinggongLink，事件循环串行）；高阶轻功值池
// 在 combatState.qinggongGJ（与普通池同层）。

import (
	"math"
	"strings"
	"sync"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/qinggong"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
)

// C2S 消息号。
const (
	clientCustomQingGongAction int32 = 216 // 链动作开始 / 结束上报
	clientCustomQingGongOp     int32 = 217 // 激活 / 关闭 / 遗忘 / 空中冲刺
	clientCustomYufengCharge   int32 = 249 // 御风蓄力完成
	clientCustomRemoveBuff     int32 = 1021
)

// 217 子令。
const (
	qgOpActivate int32 = 1
	qgOpClose    int32 = 2
	qgOpRush     int32 = 6
	qgOpForget   int32 = 7
)

// buff 名（Buffer.xml）。
const (
	buffQGGliding       = "buf_qg_gliding"        // 23070 滑翔 30s
	buffQGDive          = "buf_qg_dive"           // 23292 急降 10s
	buffRideYufeng      = "buf_ride_yufeng"       // 10293 御风真身
	buffRideYufengJinwu = "buf_ride_yufeng_jinwu" // 31117 金吾御风真身
	buffYufengReady     = "buf_ride_yufeng_ready" // 10532 准备 30s
)

// 速度对（MoveSpeed / RunSpeedAdd；附录 A）。链结束的回落值不在这里：御风在身
// 12.4/8.5，否则面板现值（qinggonglink.go qgRestSpeedFrames）。
var (
	yufengSpeed      = rule.Float("RoleSpeed", "YufengSpeed", "Value", 12.4, "御风行速度（米/秒）")
	yufengSpeedAdd   = rule.Float("RoleSpeed", "YufengSpeedAdd", "Value", 8.5, "御风行速度加成（米/秒）")
	airChainSpeed    = rule.Float("RoleSpeed", "AirChainSpeed", "Value", 14.4, "大轻功空中连段速度（米/秒）")
	airChainSpeedAdd = rule.Float("RoleSpeed", "AirChainSpeedAdd", "Value", 10.5, "大轻功空中连段速度加成（米/秒）")
)

// 时长常量（附录 A；官服毫秒级 pcap 实测）。
var (
	rush1DurationMS = rule.Int("QingGong", "Rush1Duration", "MS", 2950, "大轻功冲刺第一段时长")
	rush2DurationMS = rule.Int("QingGong", "Rush2Duration", "MS", 4623, "大轻功冲刺第二段时长")
	rush3DurationMS = rule.Int("QingGong", "Rush3Duration", "MS", 4850, "大轻功冲刺第三段时长")
	// rushEndOffsetMS 段结束定时器兜底偏移：官服时长从「段开始组发出」算起，
	// 本服发出到客户端真正播完还有网络＋调度延迟（实测约 1s）。
	rushEndOffsetMS = rule.Int("QingGong", "RushEndOffset", "MS", 1000, "段结束定时器兜底偏移：官服时长从「段开始组发出」算起，本服发出到客户端真正播完还有网络＋调度延迟（实测约 1s）")
	// rushMinDurationMS 客户端驱动提前收段的最小时长；rushTailMS 收段尾巴。
	rushMinDurationMS = rule.Int("QingGong", "RushMinDuration", "MS", 2750, "客户端驱动提前收段的最小时长")
	rushTailMS        = rule.Int("QingGong", "RushTail", "MS", 100, "收段尾巴")
	// rushGapMS 冲刺期间位置帧静默缺口阈值（正常帧间隔仅 130..260ms）。
	rushGapMS = rule.Int("QingGong", "RushGap", "MS", 1800, "冲刺期间位置帧静默缺口阈值（正常帧间隔仅 130..260ms）")
	// rushResumeAfterAcceptMS 段接受后至少经过多久才认恢复帧（假缺口防护）。
	rushResumeAfterAcceptMS = rule.Int("QingGong", "RushResumeAfterAccept", "MS", 1500, "段接受后至少经过多久才认恢复帧（假缺口防护）")
	// rushDedupeMS 冲刺上报去重窗口（官服冷却行 col2−col1＝1000ms 的段间冷却）。
	rushDedupeMS = rule.Int("QingGong", "RushDedupe", "MS", 900, "冲刺上报去重窗口（官服冷却行 col2−col1＝1000ms 的段间冷却）")
	// landSilenceMS 冲刺段接受后多久内不判落地（起跳瞬间心跳 y 本来就稳）。
	landSilenceMS = rule.Int("QingGong", "LandSilence", "MS", 1500, "冲刺段接受后多久内不判落地（起跳瞬间心跳 y 本来就稳）")
	// heartbeatPairMS 心跳对最小间隔（实测每 6s 一对、同对两成员 <1s）。
	heartbeatPairMS = rule.Int("QingGong", "HeartbeatPair", "MS", 3000, "心跳对最小间隔（实测每 6s 一对、同对两成员 <1s）")
	// 滑翔 / 急降 / 准备 buff 生命期与急降宽限。
	glidingBuffMS = rule.Int("QingGong", "GlidingBuff", "MS", 30000, "滑翔 buff 的生命期")
	diveBuffMS    = rule.Int("QingGong", "DiveBuff", "MS", 10000, "急降 buff 生命期")
	readyBuffMS   = rule.Int("QingGong", "ReadyBuff", "MS", 30000, "准备 buff 生命期")
	diveGraceMS   = rule.Int("QingGong", "DiveGrace", "MS", 3000, "急降宽限")
)

// 两池常量（§八）。
const (
	qgConsumeEpsilon = 1e-6
)

var (
	qgPoolBaseMax      = rule.Int32("QingGong", "PoolBaseMax", "Value", 150, "两条池的基线上限（0x0D / 物理流同值）")
	qgRegenStepMS      = rule.Int("QingGong", "RegenStep", "MS", 200, "轻功池回复的步进") // 200ms 步进
	qgSitBonusPeriodMS = rule.Int("QingGong", "SitBonusPeriod", "MS", 2000, "打坐给轻功池加成的周期")
	qgSitBonusBase     = rule.Int("QingGong", "SitBonusBase", "Value", 5, "打坐每 2 秒 +（5＋gjskill_001 层）")
	qgGJMaxAddPerLevel = rule.Int32("QingGong", "GJMaxAddPerLevel", "Value", 20, "高阶池上限 ＋20/层（gjskill_001）")
	// qgRegenMaxSteps 一拍最多结算的步数（长静默后不一次性补满）。
	qgRegenMaxSteps = rule.Int("QingGong", "RegenMaxSteps", "Value", 100, "一拍最多结算的步数（长静默后不一次性补满）")
	// qgRegenStep 回复步进时长：表里写了 0 / 负数按 1 毫秒（它当除数用）。
	qgRegenStep = max(time.Duration(qgRegenStepMS), 1) * time.Millisecond
	// qgRegenTickSteps 普通池一拍的步数＝3 秒（官服转储：回复帧间隔约 3.0 秒）。
	qgRegenTickSteps = int(3 * time.Second / qgRegenStep)
)

// qgEntry228Default 腾跃入场 m228 [19][20][6] 指令组开关（§十四.3 曾默认关：
// 官服两份抓包说法不一，跟着每 2 秒的状态刷新重复下发会把客户端反复切进
// 冲锋；真机出现「腾跃后不释放冲刺」再开）。
//
// 2026-12-14 改为默认开：真机取证（会话 62942，tmp/qgdeliver）三段漂移共
// 400+ 秒里按方向键客户端零输出——不进 EnterQingGong/fly_rush 态时，滑翔
// 移动器本地锁死链锚朝向、不吃方向键。客户端要靠 228=6 走 EnterQingGong
// 才进「服务端 0x21 喂位移」的飞行态（漂移改向的前提）。只在链首发一次的
// 既有节流不变。
const qgEntry228Default = true

// ---- 目录 ----

var (
	qingGongCatalogOnce sync.Once
	qingGongCatalogSet  *qinggong.Set
	// qgBuffPacksCached 大轻功目录数据根的 buff 参数包集（qinggonghold.go：按住型
	// 轻功每拍扣点时叠心法的 @BuffModifyPackRec）。
	qgBuffPacksCached *modifypack.Set
)

// qingGongCatalogOf 进程级大轻功目录（首个有产物的数据根胜出；缺席 nil 只
// trace 一次）。目录有了才登记 entergen 的三处数据面（View46 行 / QingGongRec
// 六行开关 / ActiveQGSkillRec 行源）。
func (s *Server) qingGongCatalogOf() *qinggong.Set {
	qingGongCatalogOnce.Do(func() {
		for _, root := range skillDataRoots() {
			set, err := qinggong.LoadAll(root)
			if err != nil {
				s.trace("qinggong catalog: %s: %v", root, err)
				continue
			}
			qingGongCatalogSet = set
			s.trace("qinggong catalog loaded from %s (skills=%d index=%v)",
				root, set.Skills.Count(), set.Index != nil)
			break
		}
		if qingGongCatalogSet == nil {
			return
		}
		entergen.SetQingGongRowSource(qingGongRowInfoOf)
		entergen.SetQingGongHighLearned(qingGongHighLearned)
		entergen.SetQingGongActiveSource(qingGongActiveRowsOf)
		// 轻功的层需求（View46 行的本层所需 / 主修炼位内修）同内功书、招式一张表。
		entergen.SetQingGongTotalSource(qingGongTotalOf)
		// 心法逐层效果（属性包）进面板：与 View46 行、QingGongRec 同一次登记——
		// 进场 0x0D 的速度族加成位按快照取，晚登记的话进程重启后第一个登录的号吃不到。
		entergen.SetQingGongPacks(qingGongPacksOf)
		// 心法的 buff 参数包（@BuffModifyPackRec → modifypack/buffpack.ini，按住型轻功
		// 的每拍轻功值消耗走它）；缺表＝空集（扣点只按 buff 逐级行的 CCQGP）。
		if packs, err := modifypack.Load(qingGongCatalogSet.Source(), modifypack.Buff); err == nil {
			qgBuffPacksCached = packs
		}
	})
	return qingGongCatalogSet
}

// qingGongPacksOf 已学轻功的属性包取面（entergen 登记面）：每个已学实例按存档层取
// qgskillprop 该层行的 @PropModifyPackRec——踏波行 DriftSpeedAdd、八步登空
// SndJumpSpeedAdd、追云赶月 AirRushDistAdd…都是速度族的加成位。目录里没有的实例、
// 该层没有属性包的（大轻功本体）不给。
func qingGongPacksOf(state rolestate.RoleState) []entergen.QingGongPackSource {
	set := qingGongCatalogSet
	if set == nil {
		return nil
	}
	var out []entergen.QingGongPackSource
	for _, id := range state.QingGongSkills {
		skill, ok := set.Skill(id)
		if !ok {
			continue
		}
		packs := skill.ModifyPacksAt(skill.LevelOf(state.QingGongLevel[id])).Prop
		if len(packs) == 0 {
			continue
		}
		out = append(out, entergen.QingGongPackSource{ID: id, Packs: packs})
	}
	return out
}

// qingGongTotalOf 轻功某层的本层修炼度需求（wuxuelevelinfo.ini 当前级一行——
// qgskillprop 没记升级修为，轻功的层需求只在这张表里）。内功目录没装载 / 曲线缺这一
// 层 false。只读已装载的目录（帧层钩子里调，不能在这里触发冷装载）。
func qingGongTotalOf(id string, level int32) (int32, bool) {
	return neiGongCatalogLoaded().LevelFill(id, level)
}

// qingGongRowInfoOf View46 行数据面（entergen 登记面）：savedLevel＝存档层（0＝没记过，
// 取目录初始层）。VarPropNo / Consumedec 跟着层走，Quality / WuXing 取 wuxuebaseinfo。
func qingGongRowInfoOf(id string, savedLevel int32) (entergen.QingGongSkillRowInfo, bool) {
	set := qingGongCatalogSet
	if set == nil {
		return entergen.QingGongSkillRowInfo{}, false
	}
	skill, ok := set.Skill(id)
	if !ok {
		return entergen.QingGongSkillRowInfo{}, false
	}
	level := skill.LevelOf(savedLevel)
	return entergen.QingGongSkillRowInfo{
		Level:      level,
		MaxLevel:   skill.MaxLevel,
		VarPropNo:  skill.VarPropNoAt(level),
		StaticData: skill.StaticData,
		ItemType:   skill.ItemType,
		ConsumeDec: skill.ModifyPacksAt(level).ConsumeDec,
		Quality:    skill.Quality,
		WuXing:     skill.WuXing,
	}, true
}

// qingGongHighLearned 已学任一高阶轻功（QingGongName == qinggong_gaojie）。
func qingGongHighLearned(state rolestate.RoleState) bool {
	set := qingGongCatalogSet
	if set == nil {
		return false
	}
	for _, id := range state.QingGongSkills {
		if skill, ok := set.Skill(id); ok && skill.QingGongName == qinggong.HighCategoryID {
			return true
		}
	}
	return false
}

// qgSkillLevelOf 已学实例的当前层（存档层权威化；目录缺席 0）。
func qgSkillLevelOf(state *rolestate.RoleState, id string) int32 {
	if set := qingGongCatalogSet; set != nil {
		if skill, ok := set.Skill(id); ok {
			return skill.LevelOf(state.QingGongLevel[id])
		}
	}
	return 0
}

// qgLearned 实例是否已学（ QingGongSkills 里有没有）。
func qgLearned(st *rolestate.RoleState, id string) bool {
	for _, have := range st.QingGongSkills {
		if have == id {
			return true
		}
	}
	return false
}

// qgActiveRows ActiveQGSkillRec 的行集（压实，官服大号 #430 / l.pcapng #285 形）：
// 已学的被动技能按学会序在前——学会即生效，大轻功本体（QingGongType 21）不占这里；
// 当前激活的大轻功本体在末行（col1＝21，客户端引擎按它取当前大轻功）。目录里没有
// 的实例不列。空集 nil。
func qgActiveRows(st *rolestate.RoleState) []entergen.QingGongActiveRow {
	set := qingGongCatalogSet
	if set == nil {
		return nil
	}
	var rows []entergen.QingGongActiveRow
	for _, id := range st.QingGongSkills {
		skill, ok := set.Skill(id)
		if !ok || skill.IsHighFlight() {
			continue
		}
		rows = append(rows, entergen.QingGongActiveRow{ConfigID: id, Type: byte(skill.QingGongType)})
	}
	if active := st.QingGongActive; active != "" && qgLearned(st, active) {
		if skill, ok := set.Skill(active); ok && skill.IsHighFlight() {
			rows = append(rows, entergen.QingGongActiveRow{ConfigID: active, Type: byte(skill.QingGongType)})
		}
	}
	return rows
}

// qingGongActiveRowsOf ActiveQGSkillRec 行源（entergen 登记面）。
func qingGongActiveRowsOf(state rolestate.RoleState) []entergen.QingGongActiveRow {
	return qgActiveRows(&state)
}

// qgPassiveCount 被动行数＝激活行的行号（被动在前、激活的大轻功末行）。学被动时新行
// 也插在这个位（把已有的激活行往下顶）；首次激活 / 切换 / 关闭都按它定位。要在改
// 已学实例之前取（新学的被动自己也算一行）。
func qgPassiveCount(st *rolestate.RoleState) int {
	set := qingGongCatalogSet
	if set == nil {
		return 0
	}
	n := 0
	for _, id := range st.QingGongSkills {
		if skill, ok := set.Skill(id); ok && !skill.IsHighFlight() {
			n++
		}
	}
	return n
}

// ActiveQGSkillRec 整块（登录 / 切图重入）由挂载计划发：MountPlan 里紧跟
// QingGongRec（entergen/mount.go activeQGSkillRows → QingGongActiveRecFrames）。
// 客户端记录表随 0x0C 重建，漏发则新连接激活态全丢；别在别处再手写一遍——
// 会翻倍。

// qgHighRecordFrames 学会第一个高阶轻功当刻，QingGongRec 缺的 qinggong_20..25 补行
// （官服登录态：十二个类别行之后跟这六行；运行期只在客户端还没有时追加到表尾——
// 同一批书里先学类别再学实例的场合，类别行已经落过就不重发）。只写记录、不进
// View46。返回帧（nil＝不缺）。
func (s *Server) qgHighRecordFrames(pl *Player) [][]byte {
	st := &pl.roleState
	ids := entergen.QingGongCategoryIDs(*st)
	have := make(map[string]bool, len(ids))
	for _, id := range ids {
		have[id] = true
	}
	ident := pl.wireIdent()
	record := clientdata.MustRecordIndexByName("QingGongRec")
	var frames [][]byte
	for _, high := range qinggong.HighRecordIDs {
		if have[high] {
			continue
		}
		frame, err := entergen.RecordAddRowFrame(ident.objectID, ident.ownerID, record,
			uint16(len(ids)), []entergen.RecordCell{entergen.RecordString(high)})
		if err != nil {
			s.trace("qinggong: QingGongRec 补行编码失败 client=%d: %v", pl.Conn1, err)
			break
		}
		frames = append(frames, frame)
		ids = append(ids, high)
	}
	return frames
}

// pushQingGongHighRecords qgHighRecordFrames 的直发形（GM 面）。
func (s *Server) pushQingGongHighRecords(pl *Player) int {
	frames := s.qgHighRecordFrames(pl)
	s.sendFrames(pl, frames)
	return len(frames)
}

// qgLearnSkill 学会一个轻功技能实例（道具书 / GM）：落「已学实例」（层取目录初始层，
// 以前记过层的保留），帧把登录态补齐到客户端——
//
//	目录里有且是第一个高阶（QingGongName == qinggong_gaojie）→ QingGongRec 补
//	    qinggong_20..25（缺的才补）
//	View46 追加行（行号＝在已学实例里的序，登录行族同形）
//	被动技能（不是大轻功本体）→ ActiveQGSkillRec 插一行（激活行之前）
//
// 大轻功本体（QingGongType 21）不自动进 ActiveQGSkillRec——那是激活位（C2S 217
// 子令 1，客户端「激活」按钮）。目录里没有的实例（页索引没收 / 目录缺席）只落
// 已学实例＋View46 行（ConfigID 单列的旧行形）。本函数只改内存态与产帧，不发帧
// 不落档；调用方排进自己的帧序。
func (s *Server) qgLearnSkill(pl *Player, id string, skill qinggong.Skill, known bool) [][]byte {
	st := &pl.roleState
	if qgLearned(st, id) {
		return nil
	}
	slot := qgPassiveCount(st) // 改已学实例之前取：被动新行插在激活行之前
	var frames [][]byte
	if known && skill.QingGongName == qinggong.HighCategoryID && !qingGongHighLearned(*st) {
		frames = append(frames, s.qgHighRecordFrames(pl)...)
	}
	st.QingGongSkills = append(st.QingGongSkills, id)
	if st.QingGongLevel == nil {
		st.QingGongLevel = map[string]int32{}
	}
	if _, recorded := st.QingGongLevel[id]; !recorded {
		st.QingGongLevel[id] = skill.LevelOf(0)
	}
	row, err := entergen.QingGongRowFrame(len(st.QingGongSkills), *st, id)
	if err != nil {
		s.trace("qinggong: View46 行编码失败 %s client=%d: %v", id, pl.Conn1, err)
	} else {
		frames = append(frames, row)
	}
	if known && !skill.IsHighFlight() {
		ident := pl.wireIdent()
		add, err := entergen.QingGongActiveAddFrame(ident.objectID, ident.ownerID, slot, id, byte(skill.QingGongType))
		if err != nil {
			s.trace("qinggong: ActiveQGSkillRec 行编码失败 %s client=%d: %v", id, pl.Conn1, err)
		} else {
			frames = append(frames, add)
		}
	}
	if known {
		// 心法的逐层效果当刻进面板（初始层的属性包：速度族加成位），帧排在行帧之后。
		frames = append(frames, s.collectFrames(pl, func() { s.pushQingGongPanel(pl) })...)
	}
	return frames
}

// qingGongLoginPrepare 大轻功登录自愈（档装载后、进场帧之前）：
//   - 旧口径把技能实例（QG_*）也当类别记进了 QingGongCategories（12-01「照 qinggong
//     接入」的试法——官服 QingGongRec 只有类别行，实例在 View46）：挪回已学实例；
//   - 类别 / 实例去重；
//   - 激活态指向没学或不是大轻功本体的实例时清空（压实行集里只有本体占激活位）。
func (s *Server) qingGongLoginPrepare(pl *Player) {
	if s.qingGongCatalogOf() == nil {
		return
	}
	st := &pl.roleState
	categories := make([]string, 0, len(st.QingGongCategories))
	seenCategory := map[string]bool{}
	for _, id := range st.QingGongCategories {
		if id == "" || seenCategory[id] {
			continue
		}
		seenCategory[id] = true
		if _, isSkill := qingGongCatalogSet.Skill(id); !isSkill {
			categories = append(categories, id)
			continue
		}
		// 实例行：挪成已学实例。
		if !qgLearned(st, id) {
			st.QingGongSkills = append(st.QingGongSkills, id)
			if st.QingGongLevel == nil {
				st.QingGongLevel = map[string]int32{}
			}
			if _, recorded := st.QingGongLevel[id]; !recorded {
				st.QingGongLevel[id] = qingGongCatalogSet.SkillLevelOf(id, 0)
			}
		}
		s.trace("qinggong: 登录自愈 %s 从类别行挪回已学实例 client=%d", id, pl.Conn1)
	}
	st.QingGongCategories = categories
	skills := make([]string, 0, len(st.QingGongSkills))
	seenSkill := map[string]bool{}
	for _, id := range st.QingGongSkills {
		if id == "" || seenSkill[id] {
			continue
		}
		seenSkill[id] = true
		skills = append(skills, id)
	}
	st.QingGongSkills = skills
	if st.QingGongActive != "" {
		skill, ok := qingGongCatalogSet.Skill(st.QingGongActive)
		if !ok || !skill.IsHighFlight() || !qgLearned(st, st.QingGongActive) {
			s.trace("qinggong: 登录自愈 清激活态 %q client=%d", st.QingGongActive, pl.Conn1)
			st.QingGongActive = ""
		}
	}
}

// pushQingGongVitals 高阶池登录 / 重入推送（§八：只发点数单属性帧，绝不发
// 全量 vital——全量包会重启客户端动作状态）。首拍按上限置满（150＋层×20）。
// 上限加成 0 不发这一位（官服大号登录没有 MaxGJQingGongPointAdd 帧——它没学
// 秘策）。
func (s *Server) pushQingGongVitals(pl *Player) int {
	s.qingGongCatalogOf()
	st := &pl.combat
	st.mu.Lock()
	s.ensureVitalsLocked(st, pl)
	if !st.qinggongGJReady {
		st.qinggongGJReady = true
		st.qinggongGJ = int(s.qgGJMax(&pl.roleState))
	}
	pool := st.qinggongGJ
	maxAdd := s.qgGJMaxAdd(&pl.roleState)
	st.mu.Unlock()
	props := []entergen.IndexedProperty{
		entergen.NamedProperty("GJQingGongPoint", entergen.Int32Value(int32(pool))),
		entergen.NamedProperty("MaxGJQingGongPoint", entergen.Int32Value(qgPoolBaseMax)),
	}
	if maxAdd > 0 {
		props = append(props, entergen.NamedProperty("MaxGJQingGongPointAdd", entergen.Int32Value(maxAdd)))
	}
	frame, err := playerPropertyFrame(pl, props...)
	if err != nil {
		s.trace("qinggong: vitals 编码失败 client=%d: %v", pl.Conn1, err)
		return 0
	}
	s.sendToClient(pl, frame)
	return 1
}

// qgSecretLevel 秘策（gjskill_001）的当前层，没学 0。高阶池上限加成（层 × 20）与打坐
// 加成（每 2 秒 ＋层）都从它来。目录里查得到的实例没学时层是目录初始层，不能直接取。
func qgSecretLevel(state *rolestate.RoleState) int32 {
	const secretSkill = "QG_JH_gjskill_001"
	if !qgLearned(state, secretSkill) {
		return 0
	}
	return qgSkillLevelOf(state, secretSkill)
}

// qgGJMaxAdd 高阶池上限加成＝秘策层 × 20（＝逐层属性包 MaxGJQingGongPointAdd）。
func (s *Server) qgGJMaxAdd(state *rolestate.RoleState) int32 {
	return qgSecretLevel(state) * qgGJMaxAddPerLevel
}

// qgGJMax 高阶池上限（150 ＋ 加成）。
func (s *Server) qgGJMax(state *rolestate.RoleState) int32 {
	return qgPoolBaseMax + s.qgGJMaxAdd(state)
}

// qgPackProps 心法属性包落到、又不在可推面的速度位（部署根实测就这四位：跳跃 / 踏波 /
// 冲刺速度 / 冲刺距离）。其余落点都在可推面，panelDeltaFrames 自己会推；
// MaxGJQingGongPointAdd 另走 pushQingGongVitals；DropHeightAdd 不在官服属性表里（只有
// DropHeightPub），容器解析不了、照旧跳过——它是客户端本地量。真数据根对拍钉住这个面
// （TestQingGongPackPropsRealRoot）：包里多出别的位要过目。
var qgPackProps = []string{"JumpSpeedAdd", "DriftSpeedAdd", "AirRushSpeedAdd", "LandRushDistAdd"}

// pushQingGongPanel 轻功心法的效果变了（学会 / 升层）之后重推面板。可推面走
// panelDeltaFrames（RunSpeedAdd 连带合速度 MoveSpeed）；qgPackProps 这几位只在 0x0D
// 物化帧里带、官服 0x10 没抓到过，在这里显式补变化的位——不补的话登录后升一层，
// 客户端的跳跃速度还停在旧值，重登才对。没有基线（pl.panelSynced 为 nil：没经过登录 /
// 切图整推的会话）不推——客户端还没有面板，随后的整推自带新来源。
func (s *Server) pushQingGongPanel(pl *Player) {
	synced := pl.panelSynced
	if synced == nil {
		return
	}
	frames := s.panelDeltaFrames(pl, false)
	for _, name := range qgPackProps {
		if synced.Slot(name) == pl.panelSynced.Slot(name) {
			continue
		}
		value := pl.panelSynced.Slot(name)
		if frame, err := playerPropertyFrame(pl, entergen.NamedProperty(name, entergen.ChangeProperty(name, value))); err == nil {
			frames = append(frames, frame)
		}
	}
	s.sendFrames(pl, frames)
}

// ---- C2S 217：激活 / 关闭 / 遗忘 ----

// handleQingGongOp C2S 217 [217, sub, id(, float)]。
func (s *Server) handleQingGongOp(pl *Player, message entergen.CustomInbound) {
	if !s.requireRoleState(pl, clientCustomQingGongOp) {
		return
	}
	if len(message.Values) < 3 || message.Values[1].Type != 2 {
		s.trace("qinggong op malformed client=%d values=%d", pl.Conn1, len(message.Values))
		return
	}
	sub := message.Values[1].Int32
	switch sub {
	case qgOpActivate, qgOpClose, qgOpForget:
		id, ok := qgCustomText(message.Values[2])
		if !ok {
			return
		}
		s.qgHandleActiveOp(pl, sub, strings.TrimSpace(id))
	case qgOpRush:
		// 空中冲刺：段号不可信（客户端三段统一上报 rush_1 模板名），只取 typM。
		// 第 4 个参数是客户端当前朝向——段开始坐标锚原样回显它（qgAcceptRush）。
		id, ok := qgCustomText(message.Values[2])
		if !ok {
			return
		}
		facing, hasFacing := qgRushFacing(message.Values)
		s.qgHandleAirRush(pl, strings.TrimSpace(id), facing, hasFacing)
	default:
		s.trace("qinggong op sub=%d unhandled client=%d", sub, pl.Conn1)
	}
}

// qgCustomText 自定义消息里的串参数（窄串 6 / 宽串 7 都收——与本仓其它处理器
// 同口径；参考仓 217 / 1021 也是两种都收）。
func qgCustomText(v entergen.CustomInboundValue) (string, bool) {
	if v.Type != 6 && v.Type != 7 {
		return "", false
	}
	return v.Text, true
}

// qgHandleActiveOp 子令 1 激活 / 2 关闭 / 7 遗忘。激活位是 ActiveQGSkillRec 的末行
// （被动行在前）：已有激活行时切换就 0x13 就地改这一行（被动行的行号不动）；第一次
// 激活 0x11 追加到被动行之后；关闭 0x12 删掉这一行——客户端记录回到「只剩被动行」，
// 与重登后的整块同形。单槽互斥由服务端保证——客户端 on_btn_active_click 只是 toggle，
// check_qgskill_is_avtive 按「ActiveQGSkillRec 任意行 col0 匹配」判，每激活一次就
// 追加一行会让历史激活全被判成激活态。只有大轻功本体（QingGongType 21）占激活位；
// 被动技能学会即生效，对它的激活 / 关闭不改任何东西。
func (s *Server) qgHandleActiveOp(pl *Player, sub int32, id string) {
	if s.qingGongCatalogOf() == nil {
		return
	}
	st := &pl.roleState
	switch sub {
	case qgOpActivate:
		skill, inCatalog := qingGongCatalogSet.Skill(id)
		if !qgLearned(st, id) || !inCatalog {
			s.trace("qinggong activate %s 未学/不在目录 client=%d", id, pl.Conn1)
			return
		}
		if !skill.IsHighFlight() {
			s.trace("qinggong activate %s 不是大轻功本体（type %d，被动技能学会即生效）忽略 client=%d",
				id, skill.QingGongType, pl.Conn1)
			return
		}
		if st.QingGongActive == id {
			return // 重复激活同一 id 不发帧
		}
		slot := qgPassiveCount(st)
		if st.QingGongActive != "" {
			s.qgActiveGridFrame(pl, slot, id, byte(skill.QingGongType))
		} else {
			s.qgActiveAddFrame(pl, slot, id, byte(skill.QingGongType))
		}
		st.QingGongActive = id
		s.sendRoleSave(pl)
		s.trace("qinggong activate %s (type %d, row %d) client=%d", id, skill.QingGongType, slot, pl.Conn1)
	case qgOpClose:
		if st.QingGongActive == "" {
			return
		}
		was := st.QingGongActive
		st.QingGongActive = ""
		ident := pl.wireIdent()
		s.sendToClient(pl, entergen.QingGongActiveDelFrame(ident.objectID, ident.ownerID, qgPassiveCount(st)))
		s.sendRoleSave(pl)
		s.trace("qinggong close (was %s) client=%d", was, pl.Conn1)
	case qgOpForget:
		// 只对 qgdefine.ini 里 CanDelete=1 的条目受理（实际只有 qinggong_9）；
		// QG_JH_* 在 qgdefine 无节 → 拒绝。
		def, ok := qingGongCatalogSet.Actions.Lookup(id)
		if !ok || !def.CanDelete {
			s.trace("qinggong forget %s 拒绝（qgdefine 无节或 CanDelete!=1）client=%d", id, pl.Conn1)
			return
		}
		if !qingGongCategoryKnown(st, id) {
			return
		}
		s.removeQingGongCategoryRow(pl, id) // 先按状态里的原始序定位行号发 0x12，再删状态
		st.QingGongCategories = removeString(st.QingGongCategories, id)
		s.sendRoleSave(pl)
		s.trace("qinggong forget %s client=%d", id, pl.Conn1)
	}
}

// qgActiveAddFrame ActiveQGSkillRec 在 row 插一行 [id, type]（首次激活 / 学被动）。
func (s *Server) qgActiveAddFrame(pl *Player, row int, configID string, typ byte) {
	id := pl.wireIdent()
	frame, err := entergen.QingGongActiveAddFrame(id.objectID, id.ownerID, row, configID, typ)
	if err != nil {
		s.trace("qinggong: 行 %d 追加编码失败 client=%d: %v", row, pl.Conn1, err)
		return
	}
	s.sendToClient(pl, frame)
}

// qgActiveGridFrame ActiveQGSkillRec 行 row 两格 0x13 覆写（切换激活的大轻功）。
func (s *Server) qgActiveGridFrame(pl *Player, row int, configID string, typ byte) {
	id := pl.wireIdent()
	frame, err := entergen.QingGongActiveGridFrame(id.objectID, id.ownerID, row, configID, typ)
	if err != nil {
		s.trace("qinggong: 行 %d 覆写编码失败 client=%d: %v", row, pl.Conn1, err)
		return
	}
	s.sendToClient(pl, frame)
}

// removeQingGongCategoryRow 删掉 QingGongRec 里的该类别行（0x12 按行号删；
// 行号＝类别在角色态里的原始序，与登录整推行序一致——六行高阶追加在类别
// 行之后，不受影响）。
func (s *Server) removeQingGongCategoryRow(pl *Player, id string) {
	st := &pl.roleState
	row := -1
	for i, have := range st.QingGongCategories {
		if have == id {
			row = i
			break
		}
	}
	if row < 0 {
		return
	}
	ident := pl.wireIdent()
	frame := entergen.RecordDelRowFrame(ident.objectID, ident.ownerID,
		clientdata.MustRecordIndexByName("QingGongRec"), uint16(row))
	s.sendToClient(pl, frame)
}

func removeString(list []string, id string) []string {
	out := list[:0]
	for _, item := range list {
		if item != id {
			out = append(out, item)
		}
	}
	return out
}

func qingGongCategoryKnown(st *rolestate.RoleState, id string) bool {
	for _, have := range st.QingGongCategories {
		if have == id {
			return true
		}
	}
	return false
}

// ---- 高阶点池 ----

// qgConsumeCost 实扣 ＝ ceil(基价 × (1＋QingGongConsumeMul) − 1e-6)。
func qgConsumeCost(base int32, mul float64) int32 {
	v := math.Ceil(float64(base)*(1+mul) - qgConsumeEpsilon)
	if v < 0 {
		return 0
	}
	return int32(v)
}

// qgSpendGJ 高阶池扣点，返回剩余点数：不足返回 false（拒绝——不回满，点不足
// 是硬门槛）。**不发帧**——点数单属性帧的位置各受理组不同（冲刺段在冷却行之后、
// 其余在受理帧之前），由调用方按官服帧序放（qgSpendFrames）。
func (s *Server) qgSpendGJ(pl *Player, base int32) (int, bool) {
	st := &pl.combat
	st.mu.Lock()
	s.ensureVitalsLocked(st, pl)
	if !st.qinggongGJReady {
		st.qinggongGJReady = true
		st.qinggongGJ = int(s.qgGJMax(&pl.roleState))
	}
	mul := s.playerPanel(pl)["QingGongConsumeMul"]
	cost := int(qgConsumeCost(base, mul))
	if st.qinggongGJ < cost {
		pool := st.qinggongGJ
		st.mu.Unlock()
		s.trace("qinggong: 高阶池不足 pool=%d cost=%d point=%d yufeng=%t client=%d",
			pool, cost, base, s.hasYufengBody(pl), pl.Conn1)
		return pool, false
	}
	st.qinggongGJ -= cost
	pool := st.qinggongGJ
	st.mu.Unlock()
	return pool, true
}

// qgSpendFrames 扣点后的点数单属性帧（只发点数，绝不发全量 vital——全量包会
// 重启客户端动作状态，按住空格时引擎每次重启后都允许再跳）。
func (s *Server) qgSpendFrames(pl *Player, pool int) [][]byte {
	if frame := s.qgPointFrame(pl, "GJQingGongPoint", pool); frame != nil {
		return [][]byte{frame}
	}
	return nil
}

// qgPointFrame 点数单属性帧（只发点数，绝不发全量 vital）。
func (s *Server) qgPointFrame(pl *Player, name string, value int) []byte {
	frame, err := playerPropertyFrame(pl, entergen.NamedProperty(name, entergen.Int32Value(int32(value))))
	if err != nil {
		return nil
	}
	return frame
}

// qgSpeedPairFrames 速度对（MoveSpeed / RunSpeedAdd 两帧）。
func (s *Server) qgSpeedPairFrames(pl *Player, speed, add float64) [][]byte {
	frames := make([][]byte, 0, 2)
	for _, item := range []struct {
		name  string
		value float64
	}{{"MoveSpeed", speed}, {"RunSpeedAdd", add}} {
		frame, err := playerPropertyFrame(pl, entergen.NamedProperty(item.name, entergen.Float32Value(float32(item.value))))
		if err == nil {
			frames = append(frames, frame)
		}
	}
	return frames
}

// qgHasBuff 玩家身上是否有该 buff（combatState.live.buffs 快照）。
func (s *Server) qgHasBuff(pl *Player, id string) bool {
	for _, buff := range s.buffsOf(playerHandle(pl)) {
		if buff.id == id {
			return true
		}
	}
	return false
}

// hasYufengBody 御风真身在身（普通 / 金吾两种真身都算——急降闸、链结束速度
// 对、御风结束清同一口径）。
func (s *Server) hasYufengBody(pl *Player) bool {
	return s.qgHasBuff(pl, buffRideYufeng) || s.qgHasBuff(pl, buffRideYufengJinwu)
}

// qgLinkOf 玩家的链路会话态（事件循环串行，无锁）。
func qgLinkOf(pl *Player) *qinggongLink { return &pl.qinggong }

// qgRushDurationMS 段位动画时长。
func qgRushDurationMS(stage int) int64 {
	switch stage {
	case 1:
		return int64(rush1DurationMS)
	case 2:
		return int64(rush2DurationMS)
	default:
		return int64(rush3DurationMS)
	}
}

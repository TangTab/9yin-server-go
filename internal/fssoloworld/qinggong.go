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

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/qinggong"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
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
const (
	yufengSpeed      = 12.4
	yufengSpeedAdd   = 8.5
	airChainSpeed    = 14.4
	airChainSpeedAdd = 10.5
)

// 时长常量（附录 A；官服毫秒级 pcap 实测）。
const (
	rush1DurationMS = 2950
	rush2DurationMS = 4623
	rush3DurationMS = 4850
	// rushEndOffsetMS 段结束定时器兜底偏移：官服时长从「段开始组发出」算起，
	// 本服发出到客户端真正播完还有网络＋调度延迟（实测约 1s）。
	rushEndOffsetMS = 1000
	// rushMinDurationMS 客户端驱动提前收段的最小时长；rushTailMS 收段尾巴。
	rushMinDurationMS = 2750
	rushTailMS        = 100
	// rushGapMS 冲刺期间位置帧静默缺口阈值（正常帧间隔仅 130..260ms）。
	rushGapMS = 1800
	// rushResumeAfterAcceptMS 段接受后至少经过多久才认恢复帧（假缺口防护）。
	rushResumeAfterAcceptMS = 1500
	// rushDedupeMS 冲刺上报去重窗口（官服冷却行 col2−col1＝1000ms 的段间冷却）。
	rushDedupeMS = 900
	// landSilenceMS 冲刺段接受后多久内不判落地（起跳瞬间心跳 y 本来就稳）。
	landSilenceMS = 1500
	// heartbeatPairMS 心跳对最小间隔（实测每 6s 一对、同对两成员 <1s）。
	heartbeatPairMS = 3000
	// 滑翔 / 急降 / 准备 buff 生命期与急降宽限。
	glidingBuffMS = 30000
	diveBuffMS    = 10000
	readyBuffMS   = 30000
	diveGraceMS   = 3000
)

// 两池常量（§八）。
const (
	qgPoolBaseMax      = 150 // 两条池的基线上限（0x0D / 物理流同值）
	qgRegenPerSecond   = 5   // 5 点/秒（官服 vital 695 序列 40→45→…→100 实证）
	qgRegenStepMS      = 200 // 200ms 步进
	qgSitBonusPeriodMS = 2000
	qgSitBonusBase     = 5  // 打坐每 2 秒 +（5＋gjskill_001 层）
	qgGJMaxAddPerLevel = 20 // 高阶池上限 ＋20/层（gjskill_001）
	qgConsumeEpsilon   = 1e-6
	// qgRegenMaxSteps 一拍最多结算的步数（长静默后不一次性补满）。
	qgRegenMaxSteps = 100
)

// qgEntry228Default 腾跃入场 m228 [19][20][6] 指令组开关（§十四.3 默认关：
// 官服两份抓包说法不一，跟着每 2 秒的状态刷新重复下发会把客户端反复切进
// 冲锋；真机出现「腾跃后不释放冲刺」再开）。
const qgEntry228Default = false

// ---- 目录 ----

var (
	qingGongCatalogOnce sync.Once
	qingGongCatalogSet  *qinggong.Set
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
	})
	return qingGongCatalogSet
}

// qingGongRowInfoOf View46 行数据面（entergen 登记面）。
func qingGongRowInfoOf(id string) (entergen.QingGongSkillRowInfo, bool) {
	set := qingGongCatalogSet
	if set == nil {
		return entergen.QingGongSkillRowInfo{}, false
	}
	skill, ok := set.Skill(id)
	if !ok {
		return entergen.QingGongSkillRowInfo{}, false
	}
	return entergen.QingGongSkillRowInfo{
		Name:           skill.Name,
		Level:          skill.Level,
		MaxLevel:       skill.MaxLevel,
		VarPropNo:      skill.VarPropNoAt(skill.Level),
		StaticData:     skill.StaticData,
		ItemType:       skill.ItemType,
		TotalFillValue: skill.UpgradeExpAt(skill.Level),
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

// qgActivePassiveRows ActiveQGSkillRec 的被动行（行号 → 技能；行 2 是激活槽）。
// col1 的类型值取目录 QingGongType（qingGongActiveRowsOf），这里只给行位与
// 缺目录回落值。
var qgActivePassiveRows = []struct {
	Row  int
	ID   string
	Type int32
}{
	{0, "QG_JH_02_001", 2},
	{1, "QG_JH_03_001", 3},
	{3, "QG_JH_04_001", 4},
	{4, "QG_JH_05_001", 5},
	{5, "QG_JH_06_001", 6},
	{6, "QG_JH_gjskill_001", 20},
}

// qingGongActiveRowsOf ActiveQGSkillRec 整块行源（entergen 登记面）：恒 7 行，
// 被动行只在该技能已学时填名（未学留空行占位，行号不能动），行 2＝当前激活槽。
func qingGongActiveRowsOf(state rolestate.RoleState) []entergen.QingGongActiveRow {
	if qingGongCatalogSet == nil {
		return nil
	}
	rows := make([]entergen.QingGongActiveRow, 7)
	learned := map[string]bool{}
	for _, id := range state.QingGongSkills {
		learned[id] = true
	}
	for _, passive := range qgActivePassiveRows {
		typ := passive.Type
		if skill, ok := qingGongCatalogSet.Skill(passive.ID); ok && skill.QingGongType > 0 {
			typ = skill.QingGongType
		}
		row := entergen.QingGongActiveRow{Type: byte(typ)}
		if learned[passive.ID] {
			row.ConfigID = passive.ID
		}
		rows[passive.Row] = row
	}
	// 行 2：当前激活的大轻功（col1＝目录 QingGongType；没有则 0）。
	if state.QingGongActive != "" && learned[state.QingGongActive] {
		if skill, ok := qingGongCatalogSet.Skill(state.QingGongActive); ok {
			rows[2] = entergen.QingGongActiveRow{ConfigID: state.QingGongActive, Type: byte(skill.QingGongType)}
		}
	}
	return rows
}

// pushQingGongActiveRec ActiveQGSkillRec 整块重发（登录就绪簇 / 切图重入；
// 客户端记录表随 0x0C 重建，漏发则新连接激活态全丢）。返回帧数。
func (s *Server) pushQingGongActiveRec(pl *Player) int {
	if s.qingGongCatalogOf() == nil {
		return 0
	}
	id := pl.wireIdent()
	frames, err := entergen.QingGongActiveRecFrames(id.objectID, id.ownerID, pl.roleState)
	if err != nil {
		s.trace("qinggong: ActiveQGSkillRec 编码失败 client=%d: %v", pl.Conn1, err)
		return 0
	}
	for _, frame := range frames {
		s.sendToClient(pl, frame)
	}
	return len(frames)
}

// pushQingGongHighRecords 学会第一个大轻功时补推 QingGongRec 六行（一次性；
// 类别行登录整推由 mount.go qingGongRows 追加，这里只管运行期习得当刻）。
func (s *Server) pushQingGongHighRecords(pl *Player) {
	id := pl.wireIdent()
	record := clientdata.MustRecordIndexByName("QingGongRec")
	for _, name := range qinggong.HighRecordIDs {
		frame, err := entergen.RecordAddCellsFrame(id.objectID, id.ownerID, record,
			[]entergen.RecordCell{entergen.RecordString(name)})
		if err != nil {
			s.trace("qinggong: QingGongRec 补推编码失败 client=%d: %v", pl.Conn1, err)
			return
		}
		s.sendToClient(pl, frame)
	}
}

// pushQingGongVitals 高阶池登录 / 重入推送（§八：只发点数单属性帧，绝不发
// 全量 vital——全量包会重启客户端动作状态）。首拍按上限置满（150＋层×20）。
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
	frame, err := playerPropertyFrame(pl,
		entergen.NamedProperty("GJQingGongPoint", entergen.Int32Value(int32(pool))),
		entergen.NamedProperty("MaxGJQingGongPoint", entergen.Int32Value(qgPoolBaseMax)),
		entergen.NamedProperty("MaxGJQingGongPointAdd", entergen.Int32Value(maxAdd)))
	if err != nil {
		s.trace("qinggong: vitals 编码失败 client=%d: %v", pl.Conn1, err)
		return 0
	}
	s.sendToClient(pl, frame)
	return 1
}

// qgGJMaxAdd 高阶池上限加成＝gjskill_001 层 × 20（未学 0）。
func (s *Server) qgGJMaxAdd(state *rolestate.RoleState) int32 {
	return qgSkillLevelOf(state, "QG_JH_gjskill_001") * qgGJMaxAddPerLevel
}

// qgGJMax 高阶池上限（150 ＋ 加成）。
func (s *Server) qgGJMax(state *rolestate.RoleState) int32 {
	return qgPoolBaseMax + s.qgGJMaxAdd(state)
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
		id, ok := qgCustomText(message.Values[2])
		if !ok {
			return
		}
		s.qgHandleAirRush(pl, strings.TrimSpace(id))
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

// qgHandleActiveOp 子令 1 激活 / 2 关闭 / 7 遗忘（§七：行 2 每会话只随整块
// 建一次，之后切换一律 0x13 覆写；单槽互斥由服务端保证——每激活一次就
// 0x11 追加一行会让历史激活全被判成激活态）。
func (s *Server) qgHandleActiveOp(pl *Player, sub int32, id string) {
	if s.qingGongCatalogOf() == nil {
		return
	}
	st := &pl.roleState
	switch sub {
	case qgOpActivate:
		learned := false
		for _, have := range st.QingGongSkills {
			if have == id {
				learned = true
				break
			}
		}
		skill, inCatalog := qingGongCatalogSet.Skill(id)
		if !learned || !inCatalog {
			s.trace("qinggong activate %s 未学/不在目录 client=%d", id, pl.Conn1)
			return
		}
		if st.QingGongActive == id {
			return // 重复激活同一 id 不发帧
		}
		st.QingGongActive = id
		s.qgActiveSlotFrame(pl, id, byte(skill.QingGongType))
		s.sendRoleSave(pl)
		s.trace("qinggong activate %s (type %d) client=%d", id, skill.QingGongType, pl.Conn1)
	case qgOpClose:
		if st.QingGongActive == "" {
			return
		}
		st.QingGongActive = ""
		s.qgActiveSlotFrame(pl, "", 0)
		s.sendRoleSave(pl)
		s.trace("qinggong close (was %s) client=%d", id, pl.Conn1)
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

// qgActiveSlotFrame 行 2 两格 0x13 覆写（激活 / 关闭切换的唯一应答形）。
func (s *Server) qgActiveSlotFrame(pl *Player, configID string, typ byte) {
	id := pl.wireIdent()
	frame, err := entergen.QingGongActiveGridFrame(id.objectID, id.ownerID, configID, typ)
	if err != nil {
		s.trace("qinggong: 行 2 覆写编码失败 client=%d: %v", pl.Conn1, err)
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
		return rush1DurationMS
	case 2:
		return rush2DurationMS
	default:
		return rush3DurationMS
	}
}

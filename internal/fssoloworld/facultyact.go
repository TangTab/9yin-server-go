package fssoloworld

// facultyact.go 演武（C2S 1006/21 开始、22 停、23 选卡）＋书升级通知簇＋演武
// 收益倍率。规则与帧序取自官服抓包（2026-11-29，资料\初始账号登陆-任务-入门
// .pcapng t=868..934，唐门一内 ng_tm_001 1→2 层共 16 张卡；解码工具
// tmp/faculty/tl.py）：
//
//	数据  share/faculty/actfacultyinfo.ini 行 r=<层>,<价格比>,<丹药1..3>
//	      （neigongdata.ActFacultyRow）：三张丹药卡的基础值＝后三列，
//	      费用＝价格比×卡面值（文；唐门一内 1 层第三张卡 11×130＝1430、
//	      2 层 11×180＝1980）。
//	收益  卡面值 × 随机倍率 N（「此药有几率使修炼效果加倍」，N 由服务端
//	      掷：官服 16 张卡 N∈{1,2,4,5,6,8,9}，按 1..9 等概率实现）× 全局
//	      倍率（gm actratio / env NINEYIN_ACT_RATIO，缺省 1＝官服原值）。
//	      修为与收益等额扣（官服每卡 Faculty −收益），倍率一并放大。
//	开始  P(State=0/Style=0) → m191 13/23 → P(State=2/LogicState=108/Style=2)
//	      → m191 22（客户端开演武窗）
//	选卡  P(CapitalTypeN) → P(ActCostSuiYin) → P(Faculty) → [View43,行]
//	      CurFillValue → P 进度面 → m1 [1,"8043",书,收益]「获得 N 点修为转化」
//	      → m1 [1,"8046",费用]「消耗碎银…」（费用 >0 才发）→ m191 24 收益
//	      （客户端播特效）。升到层顶的那张卡：先推层顶值 → 升级簇（书行
//	      档位 / 面板 / m1 8006 / m98 861 / m24 xl_level_up）→ 停演武（State=0
//	      /Style=0、LogicState=0）→ 余量进新层（官服 1040＝250 升层＋790 进
//	      2 层，演武升级不丢余量、不弹「继续修炼」窗）→ m1 8043/8046 →
//	      m191 24 → m191 13/23。
//	停    P(State=0/Style=0) → m191 13/23 → P(LogicState=0)
//
// 官服每张卡还推 ActionSpeed=0.1、退出推回 1.0，以及 TodayCapitalLeave1
//（今日剩余碎银额度）、首张卡 AssistantValue——本服未照发：动作速度压到
// 十分之一对本服移动/动画的影响没有验证过，漏一条恢复路径就会把人卡成慢
// 动作；日碎银额度未建模（ActDayValue 按「不限制」占位下发）。

import (
	"fmt"
	"math/rand/v2"
	"net"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

const (
	// logicFaculty LS_FACULTY 演武姿态（客户端 logicstate_define.lua；官服
	// 演武开始 LogicState=108、退出 0）。
	logicFaculty = 108
	// actFacultyRollMax 随机倍率上界：每张卡收益 = 卡面值 × N，N∈[1,上界]。
	actFacultyRollMax int32 = 9
	// 演武支付方式（m1006/23 第二参；form_wuxue_act.lua：碎银默认选中）。
	actPaySuiYin   int32 = 1 // 碎银 CapitalType1
	actPaySilver   int32 = 2 // 官银 CapitalType2
	actPayBindCard int32 = 4 // 银票（功能开关 ST_FUNCTION_ACTFACULTY_BIND_CARD，未建模）
	// 系统提示文案键（text/chineses/systeminfo.idres）。
	noticeActGain   = "8043" // <武学>获得 N 点修为转化
	noticeActCost   = "8046" // 消耗碎银 N
	noticeActCostIn = "8045" // 消耗银子（官银）N
	noticeLevelUp   = "8006" // <武学>成功修炼到 N 层
	noticeNoFaculty = "8059" // 修为不足
	// m24 子码 40＝姿态/动作进入（与打坐 dazuo_old 同码）；升级特效名。
	msg24PoseEnter int32 = 40
	actLevelUpMove       = "xl_level_up"
	// actDayUnlimited 演武每日额度的「不限制」占位（参考端 actDayUnlimited
	// Sentinel 同值；ActDayValueMax=0 → 演武页日额度显示「无限制」）。
	actDayUnlimited int32 = 999_999_999
	// actRatioEnv 演武收益倍率的持久层：倍率字面（"10"＝十倍、"1.5"），
	// 缺省 1；gm actratio 只改进程内热值，重启回这里。
	actRatioEnv = "NINEYIN_ACT_RATIO"
	// 倍率存千分比（1000＝1 倍），范围 0.001..1000 倍。
	actRatioDefault int32 = 1000
	actRatioMin     int32 = 1
	actRatioMax     int32 = 1_000_000
)

// actRoll 每张卡的随机倍率（测试缝）：返回 1..actFacultyRollMax。
var actRoll = func() int32 { return 1 + int32(rand.IntN(int(actFacultyRollMax))) }

// actFacultyRatio 演武收益倍率（千分比，1000＝官服原值）。缺省取 env
// NINEYIN_ACT_RATIO；gm actratio 热设（全服生效，不落盘）。
var actFacultyRatio atomic.Int32

func init() {
	actFacultyRatio.Store(parseActRatio(os.Getenv(actRatioEnv), actRatioDefault))
}

// parseActRatio 倍率字面 → 千分比（"10"→10000、"1.5"→1500）；空值/越界/
// 非数回 def。
func parseActRatio(text string, def int32) int32 {
	text = strings.TrimSpace(text)
	if text == "" {
		return def
	}
	value, err := strconv.ParseFloat(text, 64)
	if err != nil || value <= 0 {
		return def
	}
	permille := int32(value*1000 + 0.5)
	if permille < actRatioMin || permille > actRatioMax {
		return def
	}
	return permille
}

// formatActRatio 千分比 → 显示串（1000→"1"、1500→"1.5"、1234→"1.234"）。
func formatActRatio(permille int32) string {
	return strconv.FormatFloat(float64(permille)/1000, 'f', -1, 64)
}

// facultyGainOf 一张卡的收益：卡面值 × 随机倍率 × 全局倍率（四舍五入，保底
// 1——极小倍率下不让玩家白付丹药钱）。
func facultyGainOf(base int32) int64 {
	permille := int64(actFacultyRatio.Load())
	return max((int64(base)*int64(actRoll())*permille+500)/1000, 1)
}

// sendFacultyReset m191 13（普通内修退出）＋ m191 23（演武退出：客户端关
// 演武窗）。官服选书/开始/停/演武各拍的前导或收尾。
func (s *Server) sendFacultyReset(pl *Player) {
	s.sendFrames(pl, [][]byte{mustFacultyMessage(13, 0), mustFacultyMessage(23, 0)})
}

func mustFacultyMessage(sub, arg2 int32) []byte {
	frame, err := entergen.FacultyMessageFrame(sub, arg2)
	if err != nil {
		panic(err) // 常量参数编码，不可能失败
	}
	return frame
}

// sendFacultyNotice m1 [1,<文案键>,…] 系统提示（官服同形）。
func (s *Server) sendFacultyNotice(pl *Player, key string, args ...entergen.CustomValue) {
	values := append([]entergen.CustomValue{entergen.CustomInt(1), entergen.CustomString(key)}, args...)
	if frame, err := entergen.CustomMessageFrame(1, values...); err == nil {
		s.sendToClient(pl, frame)
	}
}

// facultyInFight 玩家是否在战斗 / 脱战过渡态。
func facultyInFight(pl *Player) bool {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.live.ready && (st.live.logic == logicFighting || st.live.logic == logicWarning)
}

// facultyInPose 玩家当前是否在演武姿态（会话态，不随档）。
func facultyInPose(pl *Player) bool {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.live.ready && st.live.logic == logicFaculty
}

// facultyReconcileAct 演武残留清理（facultyTick 每秒）：存档停在演武中
// （State=2/Style=2）而会话里已不在演武姿态——演武中掉线重登（状态随档
// 落盘，演武窗与姿态是会话态）、战斗把姿态顶掉——就停演武并补发状态帧，
// 否则客户端显示「演武中」却没有演武窗。
func (s *Server) facultyReconcileAct(pl *Player) {
	st := &pl.roleState
	if st.FacultyState != facultyStateConvert || st.FacultyStyle != facultyStyleAct || facultyInPose(pl) {
		return
	}
	facultyStop(st)
	s.sendFacultyState(pl)
	s.sendFacultyReset(pl)
	s.sendRoleSave(pl)
	s.trace("faculty: 清理演武残留（会话不在演武姿态）client=%d", pl.Conn1)
}

// facultyPose 演武姿态开关：LogicState=108 / 0 单帧，并同步生存态的 logic
// （与战斗状态机同一变量——受击、脱战照常把它顶成别的状态）。enter 在
// 战斗态拒绝（返回 false）；退出时已不在演武姿态则空转。
func (s *Server) facultyPose(pl *Player, enter bool) bool {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	s.ensureVitalsLocked(st, pl)
	if enter {
		if st.live.logic == logicFighting || st.live.logic == logicWarning {
			return false
		}
		st.live.logic = logicFaculty
	} else {
		if st.live.logic != logicFaculty {
			return true
		}
		st.live.logic = logicNormal
	}
	b := newFrameBuilder(pl)
	b.prop("LogicState", entergen.ByteValue(byte(st.live.logic)))
	s.sendFrames(pl, b.frames)
	return true
}

// handleFacultyActBegin 1006/21 演武开始（帧序见文件头）。战斗/脱战过渡中
// 拒收（演武时不能做其他活动），不改任何状态。
func (s *Server) handleFacultyActBegin(pl *Player) {
	st := &pl.roleState
	book := facultyBookOf(st, st.FacultyName)
	if book == nil || book.Level >= book.MaxLevel {
		s.trace("faculty: 无可修炼书拒收演武 begin client=%d", pl.Conn1)
		return
	}
	if facultyInFight(pl) {
		s.trace("faculty: 战斗中拒收演武 begin client=%d", pl.Conn1)
		return
	}
	// 在修（普通内修/演武）先停：State=0/Style=0 帧 → m191 13/23。
	facultyStop(st)
	s.sendFacultyState(pl)
	s.sendFacultyReset(pl)
	s.facultyBegin(pl, facultyStyleAct)
	s.sendFacultyState(pl)
	if !s.facultyPose(pl, true) {
		s.trace("faculty: 战斗中拒绝进入演武姿态 client=%d", pl.Conn1)
	}
	s.sendFrames(pl, [][]byte{mustFacultyMessage(22, 0)})
	// 演武页日额度显示（ActDayValue 族）：本服不限额，按占位下发；已耗
	// 碎银为今日累计。
	s.sendActDayProps(pl)
}

// handleFacultyActExit 1006/22 演武停：停修 → m191 13/23 → 退出演武姿态。
func (s *Server) handleFacultyActExit(pl *Player) {
	s.facultyExit(pl)
	s.sendFacultyState(pl)
	s.sendFacultyReset(pl)
	s.facultyPose(pl, false)
}

// sendActDayProps 演武日额度属性（参考端不限额口径：ActDayValue /
// ActDayValueLast＝占位、Max/Used＝0）＋今日已耗碎银。
func (s *Server) sendActDayProps(pl *Player) {
	st := &pl.roleState
	s.ensureActCostDay(st)
	for _, prop := range []struct {
		name  string
		value int32
	}{
		{"ActDayValue", actDayUnlimited},
		{"ActDayValueLast", actDayUnlimited},
		{"ActDayValueMax", 0},
		{"ActDayValueUsed", 0},
		{"ActCostSuiYin", st.ActCostSuiYin},
	} {
		if frame, err := playerPropertyFrame(pl,
			entergen.NamedProperty(prop.name, entergen.Int32Value(prop.value))); err == nil {
			s.sendToClient(pl, frame)
		}
	}
}

// ensureActCostDay 日切：已耗碎银所属日期不是今天 → 清零。
func (s *Server) ensureActCostDay(st *rolestate.RoleState) {
	today := time.Now().Format("2006-01-02")
	if st.ActCostDay != today {
		st.ActCostDay, st.ActCostSuiYin = today, 0
	}
}

// handleFacultyActPay 1006/23 选卡：card 0..2、payment 1|2|4（现网客户端以
// double 发枚举值，只接受精确整型）。规则与帧序见文件头。
func (s *Server) handleFacultyActPay(pl *Player, message entergen.CustomInbound) {
	st := &pl.roleState
	if len(message.Values) < 4 {
		return
	}
	card, cardOK := exactCustomInt(message.Values[2])
	payment, paymentOK := exactCustomInt(message.Values[3])
	if !cardOK || !paymentOK || card < 0 || card > 2 ||
		(payment != actPaySuiYin && payment != actPaySilver && payment != actPayBindCard) {
		return
	}
	if st.FacultyState != facultyStateConvert || st.FacultyStyle != facultyStyleAct {
		// UI 队列里延迟到达的过期选卡：静默（2433 线同款不拆线）。
		return
	}
	book := facultyBookOf(st, st.FacultyName)
	if book == nil || book.Level >= book.MaxLevel {
		return
	}
	row, ok := s.neiGongCatalogOf().ActFacultyRow(book.ConfigID, int32(book.Level))
	if !ok || row.Base[card] <= 0 {
		s.trace("faculty: 演武表缺行 %s L%d（actfacultyinfo.ini）client=%d", book.ConfigID, book.Level, pl.Conn1)
		return
	}
	fee := int64(row.PriceRatio) * int64(row.Base[card])
	// 资金：碎银 / 官银；银票未建模。不足静默（客户端同校验双保险）。
	var capital *int64
	switch payment {
	case actPaySuiYin:
		capital = &st.Money
	case actPaySilver:
		capital = &st.OfficialSilver
	}
	if capital == nil || *capital < fee {
		s.trace("faculty: 演武支付不足 payment=%d fee=%d client=%d", payment, fee, pl.Conn1)
		return
	}
	gain := facultyGainOf(row.Base[card])
	if int64(st.Faculty) < gain {
		s.sendFacultyNotice(pl, noticeNoFaculty)
		return
	}
	*capital -= fee
	if payment == actPaySuiYin {
		s.ensureActCostDay(st)
		st.ActCostSuiYin = int32(min(int64(st.ActCostSuiYin)+fee, int64(actDayUnlimited)))
	}
	slot := uint16(facultySlotOf(st, book.ConfigID))

	// 首段：收益先填到本层顶（存量档进度已 ≥ 本层总量时余量为 0，整张卡的
	// 收益走升级拍的余量段）。
	head := min(gain, max(int64(book.Total-book.Fill), 0))
	st.Faculty -= int32(head)
	book.Fill += int(head)
	capitalProp := "CapitalType1"
	if payment == actPaySilver {
		capitalProp = "CapitalType2"
	}
	if frame, err := playerPropertyFrame(pl,
		entergen.NamedProperty(capitalProp, entergen.Int64Value(*capital))); err == nil {
		s.sendToClient(pl, frame)
	}
	if payment == actPaySuiYin {
		if frame, err := playerPropertyFrame(pl,
			entergen.NamedProperty("ActCostSuiYin", entergen.Int32Value(st.ActCostSuiYin))); err == nil {
			s.sendToClient(pl, frame)
		}
	}
	// 修为余额单帧 → [View43,行] CurFillValue → 玩家进度面（官服 872.291 同序；
	// 资源批里的 Faculty 是幂等重发）。
	if frame, err := playerPropertyFrame(pl,
		entergen.NamedProperty("Faculty", entergen.Int32Value(st.Faculty))); err == nil {
		s.sendToClient(pl, frame)
	}
	s.sendFacultyBookUpdate(pl, slot)
	s.sendFacultyState(pl)

	if book.Fill < book.Total {
		s.sendFacultyCardResult(pl, book.ConfigID, gain, fee, payment)
		return
	}
	// 升级拍：书已到层顶（层顶值帧刚发过）→ 升级簇 → 停演武 → 余量进新层。
	rest := gain - head
	maxLevel := book.Level+1 >= book.MaxLevel
	s.facultyLevelUp(st, book)
	s.sendFacultyBookUpdate(pl, slot)
	s.sendFacultyLevelUp(pl, slot)
	facultyStop(st)
	s.sendFacultyState(pl)
	s.facultyPose(pl, false)
	if rest > 0 && !maxLevel {
		st.Faculty -= int32(rest)
		book.Fill = int(rest)
		if frame, err := playerPropertyFrame(pl,
			entergen.NamedProperty("Faculty", entergen.Int32Value(st.Faculty))); err == nil {
			s.sendToClient(pl, frame)
		}
		s.sendFacultyBookUpdate(pl, slot)
		s.sendFacultyProgress(pl)
	}
	s.sendFacultyCardResult(pl, book.ConfigID, gain, fee, payment)
	s.sendFacultyReset(pl)
	if maxLevel {
		s.sendFrames(pl, [][]byte{mustFacultyMessage(14, 1)})
	}
	s.trace("faculty: 演武升级 %s → L%d（收益 %d＝%d 升层＋%d 进新层）client=%d",
		book.ConfigID, book.Level, gain, head, rest, pl.Conn1)
}

// sendFacultyCardResult 选卡结果通知：m1 8043（收益）→ m1 8046/8045（碎银/银子
// 费用，>0 才发）→ m191 24 收益。
func (s *Server) sendFacultyCardResult(pl *Player, configID string, gain, fee int64, payment int32) {
	s.sendFacultyNotice(pl, noticeActGain, entergen.CustomString(configID), entergen.CustomInt(int32(gain)))
	if fee > 0 {
		costKey := noticeActCost
		if payment == actPaySilver {
			costKey = noticeActCostIn
		}
		s.sendFacultyNotice(pl, costKey, entergen.CustomInt(int32(fee)))
	}
	s.sendFrames(pl, [][]byte{mustFacultyMessage(24, int32(gain))})
}

// sendFacultyProgress 玩家进度面单发（CurLevel/CurFillValue/TotalFillValue/
// FillSpeed）——书已推进、资源批之外只要进度时用。
func (s *Server) sendFacultyProgress(pl *Player) {
	if frame, err := playerPropertyFrame(pl, facultyProgressProps(&pl.roleState)...); err == nil {
		s.sendToClient(pl, frame)
	}
}

// facultyLevelUp 升一层（普通内修与演武共用；调用前层顶值帧已发）：层数
// +1、进度归零（官服普通内修升级拍 860→0，余量丢弃——演武的余量由调用方
// 在之后填回）、Total 取 wuxuelevelinfo 曲线（缺行 +200 自然曲线）、
// MaxPower+20、Power 顶满、varprop 档随层重取（neigonguse.go applyVarPropRow
// ——登录刷新同口径；档缺保持原值）。
func (s *Server) facultyLevelUp(st *rolestate.RoleState, book *rolestate.NeiGongBook) {
	if book.Level >= book.MaxLevel {
		return
	}
	book.Level++
	book.Fill = 0
	catalog := s.neiGongCatalogOf()
	if total, ok := catalog.LevelTotal(book.ConfigID, int32(book.Level)); ok {
		book.Total = int(total)
	} else {
		book.Total += int(facultyNaturalTotalStep)
	}
	book.MaxPower += 20
	book.Power = book.MaxPower
	if row, ok := catalog.VarPropRow(int32(book.StaticData), int32(book.Level)); ok {
		applyVarPropRow(book, row, catalog)
	}
}

// sendFacultyLevelUp 升级通知簇（官服升级拍后半，普通内修与演武共用）：
// 调用前书已升层、新层书行帧已发。运行书则怒气上限专帧 → [View43,行] 档位
// 补充（VarPropNo＋五维 Add）→ 面板族（当前血蓝 / 加成位 / 推导位）→ m1 8006
// 「<武学>成功修炼到 N 层」→ m98 861 → m24 [自己,40,"xl_level_up"]。
func (s *Server) sendFacultyLevelUp(pl *Player, slot uint16) {
	st := &pl.roleState
	book := facultyBookOf(st, st.FacultyName)
	if book == nil {
		return
	}
	if st.CurNeiGong == book.ConfigID {
		if frame, err := playerPropertyFrame(pl, entergen.NamedProperty("MaxSP",
			entergen.Int32Value(entergen.RageCapOf(st.CurNeiGong)))); err == nil {
			s.sendToClient(pl, frame)
		}
	}
	if frame, err := entergen.ObjectPropertyFrame(uint32(entergen.ViewportNeiGong), uint32(slot), 1,
		[]entergen.IndexedProperty{
			entergen.NamedProperty("VarPropNo", entergen.Int32Value(int32(book.VarPropNo))),
			entergen.NamedProperty("StrAdd", entergen.Int32Value(int32(book.StrAdd))),
			entergen.NamedProperty("StaAdd", entergen.Int32Value(int32(book.StaAdd))),
			entergen.NamedProperty("DexAdd", entergen.Int32Value(int32(book.DexAdd))),
			entergen.NamedProperty("IngAdd", entergen.Int32Value(int32(book.IngAdd))),
			entergen.NamedProperty("SpiAdd", entergen.Int32Value(int32(book.SpiAdd))),
		}); err == nil {
		s.sendToClient(pl, frame)
	}
	s.pushLevelUpPanel(pl)
	s.sendFacultyNotice(pl, noticeLevelUp, entergen.CustomString(book.ConfigID), entergen.CustomInt(int32(book.Level)))
	if frame, err := entergen.FunctionOpenNoticeFrame(861); err == nil {
		s.sendToClient(pl, frame)
	}
	b := newFrameBuilder(pl)
	b.custom(24, b.selfValue(), entergen.CustomInt(msg24PoseEnter), entergen.CustomString(actLevelUpMove))
	s.sendFrames(pl, b.frames)
}

// ---- GM：演武收益倍率（全服，进程级热值）----

// gmActRatioCommand gm actratio <who> [倍率|reset]：读 / 设演武收益倍率
// （0.001..1000；reset＝回 env NINEYIN_ACT_RATIO）。只放大每张卡收益与等额
// 的修为消耗，费用不变；重启回 env。
func (s *Server) gmActRatioCommand(nc net.Conn, who string, fields []string) {
	const usage = ">usage: gm actratio <who> [倍率 0.001-1000 | reset]\r"
	if len(fields) == 2 {
		fmt.Fprintf(nc, ">gm actratio %s: 演武收益倍率=%s（env %s=%s；只放大收益与等额修为消耗，费用不变；热值重启回 env）\r",
			who, formatActRatio(actFacultyRatio.Load()), actRatioEnv, formatActRatio(parseActRatio(os.Getenv(actRatioEnv), actRatioDefault)))
		return
	}
	if fields[2] == "reset" {
		actFacultyRatio.Store(parseActRatio(os.Getenv(actRatioEnv), actRatioDefault))
	} else {
		permille, ok := parseActRatioStrict(fields[2])
		if !ok {
			fmt.Fprint(nc, usage)
			return
		}
		actFacultyRatio.Store(permille)
	}
	fmt.Fprintf(nc, ">gm actratio %s: 演武收益倍率=%s\r", who, formatActRatio(actFacultyRatio.Load()))
	s.trace("gm actratio: 演武收益倍率=%s（by %s）", formatActRatio(actFacultyRatio.Load()), who)
}

// parseActRatioStrict 倍率字面 → 千分比；非法/越界 ok=false。
func parseActRatioStrict(text string) (int32, bool) {
	value, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	if err != nil || value <= 0 {
		return 0, false
	}
	permille := int32(value*1000 + 0.5)
	if permille < actRatioMin || permille > actRatioMax {
		return 0, false
	}
	return permille, true
}

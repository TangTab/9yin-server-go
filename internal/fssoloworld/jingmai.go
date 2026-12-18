package fssoloworld

// jingmai.go 经脉系统的宿主接线。规则与状态在 internal/jingmai，帧在
// entergen/jingmai.go；这里负责目录登记、C2S 受理、每秒结算与 GM。
//
// C2S（客户端 client_custom_define.lua / form_wuxue_jingmai.lua /
// form_use_tonicitem.lua；官服抓包逐帧核对）：
//
//	150 [150, 1, "<经脉ID>"|""]  设 / 停修炼（custom_jingmai_wuji_msg）
//	    [150, 2]                刷新真气（经脉信息窗打开时发）→ 回八件套属性
//	161 [161, 1|2, "<经脉ID>"]   激活 / 取消激活（active_jingmai_rec 行）
//	160 [160, 1, "<珍宝ID>", <货币 1 碎银 / 2 银卡 / 4 银票>, <个数>]
//	                            服用奇珍（珍宝）：扣道具与药引钱 → 随机效果
//	                            → 经脉行 plug_record → m1 ×2 → m434 → m24 特效
//
// 应答帧序照官服：设修炼 → CurJingMai / LastJingMai 两帧 + m1 [1,1,"8203",名]；
// 激活 → 加成位单帧族 + m1 [1,1,"8207",名] + active_jingmai_rec 行；珍宝 →
// 背包扣件 → 扣钱帧 → plug_record → m1 [1,1,"8214",钱] → m1 [1,1,"82145",
// 属性,值] → m434 → m24 [玩家,40,特效名]；得真气 → [View45,行] CurFillValue →
// m1 [2,"8065",经脉,点数] → ZhenQiDayValue / ZhenQiDayLast → m435 [2]。
//
// 每秒结算（timerCheck → jingMaiTick）：修炼中的经脉按 wuxuelevelinfo 的速度
// （43 真气/分）累积真气（名俊按 vip_ratio 倍），攒满一批入账。官服战斗得气
// 的逐次折算另有规律（每击「获得 1~2 点」＋新手期「九阴志阶段额外获得」），
// 数据里没有公式——战斗得气不在本线，等对拍后接。

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/fivedim"
	"github.com/lizhanyin/9yin-server-go/internal/jingmai"
	"github.com/lizhanyin/9yin-server-go/internal/jingmaidata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
)

// C2S 自定义消息号与子令。
const (
	clientCustomJingMaiCultivate int32 = 150
	clientCustomTonicUse         int32 = 160
	clientCustomJingMaiActive    int32 = 161

	jingMaiSubSetCultivation int32 = 1
	jingMaiSubRefreshZhenQi  int32 = 2
	jingMaiSubActivate       int32 = 1
	jingMaiSubDeactivate     int32 = 2
	tonicSubUse              int32 = 1

	// 服用珍宝的货币类型（form_use_tonicitem.lua：碎银 / 银卡 / 银票）。
	tonicCapitalSilver     int32 = 1
	tonicCapitalSilverCard int32 = 2
	tonicCapitalBindCard   int32 = 4
)

var (
	// tonicUseMax 一次服用件数上限（客户端按持有量与余额限制，这里是防畸形）。
	tonicUseMax = rule.Int("Jingmai", "TonicUseMax", "Value", 1000, "一次服用件数上限（客户端按持有量与余额限制，这里是防畸形）")
	// jingMaiSaveInterval 修炼进度的存档节流（每秒结算只改进度，整档落库
	// 按此间隔；升层 / 停修 / 激活 / 珍宝等离散动作不受节流）。
	jingMaiSaveInterval = rule.Duration("Jingmai", "SaveInterval", "MS", 30*time.Second, "修炼进度的存档节流（每秒结算只改进度，整档落库按此间隔；升层 / 停修 / 激活 / 珍宝等离散动作不受节流）")
	// jingMaiTickBatch 修炼入账的批量大点数（攒满才入账并推帧；43 真气/分
	// ≈ 每 14 秒一批）。
	jingMaiTickBatch = rule.Int("Jingmai", "TickBatch", "Value", 10, "修炼入账的批量大点数（攒满才入账并推帧；43 真气/分≈ 每 14 秒一批）")
)

var (
	jingMaiSystemMu     sync.Mutex
	jingMaiSystemTried  string
	jingMaiSystemCached *jingmai.System
)

// jingMaiRoots 经脉目录的候选数据根（与内功 / 技能目录同源；测试可换）。
var jingMaiRoots = skillDataRoots

// jingMaiSystemOf 经脉系统（进程级缓存，数据根锚定同内功目录）。装载后把它
// 登记为三处的缺省：经脉系统本体、五维模型的经脉分量来源、经脉档目录
// （entergen 的 View45 行 MaxLevel 等取 fivedim.Default()）。全缺返回 nil。
func (s *Server) jingMaiSystemOf() *jingmai.System {
	roots := jingMaiRoots()
	key := strings.Join(roots, "\x00")
	jingMaiSystemMu.Lock()
	defer jingMaiSystemMu.Unlock()
	if key == jingMaiSystemTried {
		return jingMaiSystemCached
	}
	jingMaiSystemTried, jingMaiSystemCached = key, nil
	for _, root := range roots {
		cat, err := jingmaidata.Load(root)
		if err != nil {
			s.trace("jingmai catalog load failed from %s: %v", root, err)
			continue
		}
		sys := jingmai.New(cat)
		jingMaiSystemCached = sys
		jingmai.SetDefault(sys)
		fivedim.SetMeridian(sys)
		fivedim.SetDefault(cat.Levels)
		s.attachNeiGongPoints(sys)
		st := cat.Stats
		s.trace("jingmai catalog loaded from %s（经脉 %d 门槛 %d 穴位 %d 奇珍 %d 穴位道具 %d 条件 %d 公式行 %d；无法求值 %d；缺表 %v）",
			root, st.Meridians, st.Gates, st.XueWei, st.Tonics, st.XueWeiItems, st.Conditions, st.Formulas, st.UnsupportedCount, st.Missing)
		break
	}
	if jingMaiSystemCached == nil {
		s.trace("jingmai catalog unavailable（候选根 %v）：经脉玩法与五维经脉分量降级", roots)
		jingmai.SetDefault(nil)
		fivedim.SetMeridian(nil)
		fivedim.SetDefault(nil)
	}
	return jingMaiSystemCached
}

// resetJingMaiSystem 清缓存与登记（测试缝）。
func resetJingMaiSystem() {
	jingMaiSystemMu.Lock()
	jingMaiSystemTried, jingMaiSystemCached = "", nil
	jingMaiSystemMu.Unlock()
	jingmai.SetDefault(nil)
	fivedim.SetMeridian(nil)
	fivedim.SetDefault(nil)
}

// jingMaiBook 玩家运行书（加成位取值用）。
func jingMaiBook(st *rolestate.RoleState) rolestate.NeiGongBook {
	return derefBookOrZero(runningBookOf(st))
}

// ---- 加成变化后的收尾 ----

// unionNames 并集（保持 a 的序，b 的新名字接在后）。
func unionNames(a, b []string) []string {
	out := append([]string(nil), a...)
	for _, name := range b {
		found := false
		for _, v := range out {
			if v == name {
				found = true
				break
			}
		}
		if !found {
			out = append(out, name)
		}
	}
	return out
}

// jingMaiBonusChanged 经脉加成变化后的收尾（激活 / 取消 / 升层 / 珍宝）：面板
// 缓存作废 → 生存态上限对齐新值（当前血蓝保留不回满，215 换书同口径）→ 相对
// 客户端认定面板变化的位（推导位段在前、加成位段在后；加成归零的位也在
// diff 里——paneldelta.go）→ 资源当前值帧。names 为空＝经脉加成没有任何变化
// （内功回调没开出带加成的穴位之类）：只对齐生存态，不出帧。
func (s *Server) jingMaiBonusChanged(pl *Player, names []string) {
	vitals := s.syncVitals(pl)
	if len(names) == 0 {
		return
	}
	s.sendFrames(pl, s.panelDeltaFrames(pl, true))
	// 当前血蓝随新上限重推：上限抬了当前值不变，客户端血条比例才会跟着变
	//（此前生存态没建过就不推，之后打坐按满值建——「调息没有效果」）。
	s.sendFrames(pl, vitals)
}

// ---- 状态变更（C2S 与 GM 共用）----

// jingMaiSetCultivate 设 / 停修炼（""＝停）。帧序照官服 t=578.548。
func (s *Server) jingMaiSetCultivate(pl *Player, id string) {
	sys := s.jingMaiSystemOf()
	if sys == nil {
		if id != "" {
			s.trace("jingmai cultivate: 没有经脉目录 client=%d", pl.Conn1)
		}
		return
	}
	st := &pl.roleState
	oldNames := entergen.JingMaiBonusNames(*st)
	beforeActive := len(st.JingMaiState.Active)
	changed, err := sys.SetCultivating(st, id)
	if err != nil {
		s.trace("jingmai cultivate: %v（%s）client=%d", err, id, pl.Conn1)
		return
	}
	pl.jingMai.credit, pl.jingMai.cappedNoted = 0, false // 不整结构清零：points 缓存与 lastSave 水位要留
	id2 := pl.entergenIdentity()
	if id != "" {
		s.jingMaiProp(pl, "CurJingMai", entergen.StringValue(id))
		s.jingMaiProp(pl, "LastJingMai", entergen.StringValue(id))
		s.jingMaiCustom(pl, 1, entergen.CustomInt(1), entergen.CustomString("8203"), entergen.CustomString(id))
	} else {
		s.jingMaiProp(pl, "CurJingMai", entergen.StringValue(""))
	}
	// 首次开修自动激活：补激活行、加成位与「经脉已激活」提示。
	if len(st.JingMaiState.Active) != beforeActive {
		if frames, err := entergen.ActiveRewriteFrames(id2, beforeActive, *st); err == nil {
			s.sendFrames(pl, frames)
		}
		s.jingMaiCustom(pl, 1, entergen.CustomInt(1), entergen.CustomString("8207"), entergen.CustomString(id))
		s.jingMaiBonusChanged(pl, unionNames(oldNames, entergen.JingMaiBonusNames(*st)))
	}
	if changed {
		s.sendRoleSave(pl)
	}
}

// jingMaiActivate 激活 / 取消激活经脉。帧序照官服 t=566.881（激活：加成位
// 单帧族 + m1「经脉已激活」+ active_jingmai_rec 行）。
func (s *Server) jingMaiActivate(pl *Player, id string, on bool) {
	sys := s.jingMaiSystemOf()
	if sys == nil {
		s.trace("jingmai active: 没有经脉目录 client=%d", pl.Conn1)
		return
	}
	st := &pl.roleState
	oldNames := entergen.JingMaiBonusNames(*st)
	beforeActive := len(st.JingMaiState.Active)
	var err error
	if on {
		err = sys.Activate(st, id)
	} else {
		sys.Deactivate(st, id)
	}
	if err != nil {
		s.trace("jingmai active: %v（%s）client=%d", err, id, pl.Conn1)
		return
	}
	s.jingMaiBonusChanged(pl, unionNames(oldNames, entergen.JingMaiBonusNames(*st)))
	if frames, ferr := entergen.ActiveRewriteFrames(pl.entergenIdentity(), beforeActive, *st); ferr == nil {
		s.sendFrames(pl, frames)
	}
	if on {
		s.jingMaiCustom(pl, 1, entergen.CustomInt(1), entergen.CustomString("8207"), entergen.CustomString(id))
	}
	s.sendRoleSave(pl)
}

// jingMaiOpen 开通经脉：View45 追加行 + MaxLevel 帧（官服引导簇同形；notify
// 另带 m141 [id,"JingMai"] + m1 [2,"8303",id]——触发器行为 jingmai open 用，
// GM open 保持两帧）→ 总等级帧。返回是否新开通。不存档——调用方一次动作
// （可连开多条）结束后存。
func (s *Server) jingMaiOpen(pl *Player, id string, notify bool) bool {
	sys := s.jingMaiSystemOf()
	if sys == nil {
		return false
	}
	st := &pl.roleState
	added, err := sys.Open(st, id)
	if err != nil || !added {
		s.trace("jingmai open: %v（%s）added=%v", err, id, added)
		return false
	}
	index := len(st.JingMai) - 1
	m := st.JingMai[index]
	if notify {
		if frames, ferr := entergen.JingMaiOpenedFrames(index, m, false); ferr == nil {
			s.sendFrames(pl, frames)
		} else {
			s.trace("jingmai open: %s 开通帧簇编码失败: %v", id, ferr)
		}
	} else {
		if frame, ferr := entergen.JingMaiRowFrame(index, m); ferr == nil {
			s.sendToClient(pl, frame)
		}
		if frame, ferr := entergen.JingMaiMaxLevelFrame(index, m); ferr == nil {
			s.sendToClient(pl, frame)
		}
	}
	s.jingMaiPushTotalLevel(pl)
	return true
}

// jingMaiOpenXueWei 打通穴位（GM / 内功开穴规则）：每穴一条 View44 追加行，
// 有奖励的穴冲开后推武技点两帧（MaxWuJiPoint → WuJiPoint）。返回新打通的穴位。
func (s *Server) jingMaiOpenXueWei(pl *Player, ids ...string) []string {
	sys := s.jingMaiSystemOf()
	if sys == nil || len(ids) == 0 {
		return nil
	}
	st := &pl.roleState
	before := len(st.JingMaiState.XueWei)
	maxBefore, _ := sys.WuJiPointsOf(st)
	opened, err := sys.OpenXueWei(st, ids...)
	if err != nil {
		s.trace("jingmai xuewei: %v", err)
	}
	s.jingMaiPushXueWeiRows(pl, before, opened)
	s.jingMaiPushWuJi(pl, maxBefore)
	return opened
}

// jingMaiPushXueWeiRows 新打通的穴位各推一条 View44 追加行（before＝开穴前的
// 穴位数＝首行的 0 基行号）。
func (s *Server) jingMaiPushXueWeiRows(pl *Player, before int, opened []string) {
	for i, id := range opened {
		if frame, ferr := entergen.JingMaiXueWeiRowFrame(before+i, &pl.roleState, id); ferr == nil {
			s.sendToClient(pl, frame)
		}
	}
}

// jingMaiPushWuJi 武技点上限变了才推两帧（穴位冲开的奖励；MaxWuJiPoint →
// WuJiPoint）。maxBefore＝变化前的上限；调用方在改穴位集之前取。
func (s *Server) jingMaiPushWuJi(pl *Player, maxBefore int32) {
	max, _ := jingmai.WuJiPoints(&pl.roleState)
	if max == maxBefore {
		return
	}
	if frames, err := entergen.JingMaiWuJiFrames(pl.entergenIdentity(), pl.roleState); err == nil {
		s.sendFrames(pl, frames)
	}
}

// jingMaiPushRonghui 融汇升段的穴位各推一帧 [View44, 行] RonghuiLevel（行号＝
// 该穴在已打通穴位里的位置）。
func (s *Server) jingMaiPushRonghui(pl *Player, raised []string) {
	st := &pl.roleState
	for _, id := range raised {
		for i, opened := range st.JingMaiState.XueWei {
			if opened != id {
				continue
			}
			if frame, err := entergen.JingMaiXueWeiRonghuiFrame(i+1, jingmai.RonghuiLevelOf(st, id)); err == nil {
				s.sendToClient(pl, frame)
			}
			break
		}
	}
}

// jingMaiOnNeiGongChanged 已学内功的层数变化后：按开穴规则（xuewei_activerule）
// 打通穴位，新穴各推一条 View44 追加行、武技点随之重推；融汇升段的穴位刷新
// 行上的 RonghuiLevel；内功点数四件变了才重推，已激活跷脉 / 隐脉的公式加成位
// 按新分阵营点数重算（neigongpoints.go）。
func (s *Server) jingMaiOnNeiGongChanged(pl *Player) {
	st := &pl.roleState
	if sys := s.jingMaiSystemOf(); sys != nil {
		before := len(st.JingMaiState.XueWei)
		maxBefore, _ := sys.WuJiPointsOf(st)
		opened, raised := sys.ApplyOpenRulesDetailed(st)
		s.jingMaiPushXueWeiRows(pl, before, opened)
		s.jingMaiPushWuJi(pl, maxBefore)
		s.jingMaiPushRonghui(pl, raised)
		if len(opened) > 0 {
			s.trace("jingmai: 内功开穴 %v client=%d", opened, pl.Conn1)
		}
	}
	// 点数四件只在真变了才推（选书 / 刷新书行等不升层的路径不多发帧）。
	now := s.ngPointsOf(st)
	if now == pl.jingMai.points {
		return
	}
	oldNames := entergen.JingMaiBonusNames(*st)
	pl.jingMai.points = now
	s.onNeiGongPointsChanged(pl, oldNames)
}

// jingMaiLoginPrepare 登录装载后的经脉收尾：按已学内功的层数静默补开穴位
// （xuewei_activerule：存量档补漏）。只增不减；这里不发帧——穴位行随登录
// 就绪簇的 JingMaiXueWeiRows 整推。
func (s *Server) jingMaiLoginPrepare(pl *Player) {
	if !pl.haveRoleState {
		return
	}
	// 内功点数四件随进场 0x0D 下发（enter.go 的 NeiGongPoints 同源）；记入
	// 缓存，之后的内功层数变化只在与此不同时才重推。
	pl.jingMai.points = s.ngPointsOf(&pl.roleState)
	sys := s.jingMaiSystemOf()
	if sys == nil {
		return
	}
	if opened := sys.ApplyOpenRules(&pl.roleState); len(opened) > 0 {
		s.trace("jingmai: 登录按内功层数补开穴位 %v client=%d", opened, pl.Conn1)
	}
	// 经脉行的 buff 位按目录补齐（2026-12-04 起才随层写入，更早的存档没有；
	// 与上面的 refreshNeiGongBooks 同理）：登录 View45 行的三列随之下发。
	if sys.RefreshBufferRows(&pl.roleState) {
		s.trace("jingmai: 登录补齐经脉 buff 位 client=%d", pl.Conn1)
	}
}

// ---- 小工具 ----

func (s *Server) jingMaiProp(pl *Player, name string, value entergen.PropertyValue) {
	if frame, err := playerPropertyFrame(pl, entergen.NamedProperty(name, value)); err == nil {
		s.sendToClient(pl, frame)
	}
}

func (s *Server) jingMaiCustom(pl *Player, messageID int32, values ...entergen.CustomValue) {
	if frame, err := entergen.CustomMessageFrame(messageID, values...); err == nil {
		s.sendToClient(pl, frame)
	}
}

// jingMaiPushTotalLevel 经脉总等级帧（开通 / 升层后）。
func (s *Server) jingMaiPushTotalLevel(pl *Player) {
	s.jingMaiProp(pl, "JingMaiTotalLevel", entergen.Int32Value(jingmai.TotalLevel(&pl.roleState)))
}

// ---- C2S 150 修炼 ----

// handleJingMaiCultivate C2S 150：子令 1 设 / 停修炼，子令 2 刷新真气，子令 21–28 武技
// 面板（转 wuji.go handleWuJi）。
func (s *Server) handleJingMaiCultivate(pl *Player, message entergen.CustomInbound) {
	if len(message.Values) < 2 {
		s.trace("jingmai cultivate: 畸形 values=%d client=%d", len(message.Values), pl.Conn1)
		return
	}
	sub, ok := message.Values[1].ExactInt32()
	if !ok {
		return
	}
	switch sub {
	case jingMaiSubRefreshZhenQi:
		if frame, err := entergen.JingMaiPropsFrame(pl.entergenIdentity(), pl.roleState); err == nil {
			s.sendToClient(pl, frame)
		}
	case jingMaiSubSetCultivation:
		if len(message.Values) < 3 || message.Values[2].Type != 6 && message.Values[2].Type != 7 {
			s.trace("jingmai cultivate: 畸形 values=%d client=%d", len(message.Values), pl.Conn1)
			return
		}
		s.jingMaiSetCultivate(pl, strings.TrimSpace(message.Values[2].Text))
	case wujiSubRefresh, wujiSubOpenBox, wujiSubWear, wujiSubClearBar, wujiSubActivate, wujiSubCancel,
		wujiSubDelSlots, wujiSubClearOne:
		// 子令 21–28 是武技面板（wuji.go；与经脉共用这一条消息号）。
		s.handleWuJi(pl, sub, message.Values)
	default:
		s.trace("jingmai cultivate: 未受理子令 %d client=%d", sub, pl.Conn1)
	}
}

// ---- C2S 161 激活 ----

// handleJingMaiActive C2S 161 [161, 1 激活 / 2 取消, "<经脉ID>"]。
func (s *Server) handleJingMaiActive(pl *Player, message entergen.CustomInbound) {
	if len(message.Values) < 3 {
		s.trace("jingmai active: 畸形 values=%d client=%d", len(message.Values), pl.Conn1)
		return
	}
	sub, okSub := message.Values[1].ExactInt32()
	if message.Values[2].Type != 6 && message.Values[2].Type != 7 {
		okSub = false
	}
	id := strings.TrimSpace(message.Values[2].Text)
	if !okSub || id == "" || sub != jingMaiSubActivate && sub != jingMaiSubDeactivate {
		s.trace("jingmai active: 畸形 values=%d client=%d", len(message.Values), pl.Conn1)
		return
	}
	s.jingMaiActivate(pl, id, sub == jingMaiSubActivate)
}

// ---- C2S 160 服用珍宝 ----

// handleUseTonic C2S 160 [160, 1, 珍宝ID, 货币, 个数]。帧序照官服 t=640.68：
// 背包扣件 → 扣钱帧 → plug_record 行 → m1 花费 → m1 获得效果 → m434 → m24。
func (s *Server) handleUseTonic(pl *Player, message entergen.CustomInbound) {
	if !s.requireRoleState(pl, clientCustomTonicUse) {
		return
	}
	if len(message.Values) != 5 || message.Values[2].Type != 6 && message.Values[2].Type != 7 {
		s.trace("tonic use: 畸形 values=%d client=%d", len(message.Values), pl.Conn1)
		return
	}
	sub, okSub := message.Values[1].ExactInt32()
	capital, okCapital := message.Values[3].ExactInt32()
	count, okCount := message.Values[4].ExactInt32()
	item := strings.TrimSpace(message.Values[2].Text)
	if !okSub || !okCapital || !okCount || sub != tonicSubUse || item == "" || count < 1 || count > int32(tonicUseMax) {
		s.trace("tonic use: 越界 sub=%d capital=%d count=%d item=%s client=%d", sub, capital, count, item, pl.Conn1)
		return
	}
	var tier string
	switch capital {
	case tonicCapitalSilver:
		tier = jingmaidata.TierSuiYin
	case tonicCapitalSilverCard:
		tier = jingmaidata.TierYinZi
	default:
		// 银票（绑定卡）本服没有这个货币。
		s.trace("tonic use: 货币 %d 本服没有 item=%s client=%d", capital, item, pl.Conn1)
		return
	}
	sys := s.jingMaiSystemOf()
	if sys == nil {
		s.trace("tonic use: 没有经脉目录 item=%s client=%d", item, pl.Conn1)
		return
	}
	st := &pl.roleState
	tonic, _, err := sys.CheckTonic(st, item, tier)
	if err != nil {
		s.trace("tonic use: %v（%s %s）client=%d", err, item, tier, pl.Conn1)
		return
	}
	have := 0
	for i := range st.BagItems {
		if st.BagItems[i].ConfigID == item {
			have += st.BagItems[i].Amount
		}
	}
	if have < int(count) {
		s.trace("tonic use: %s 持有 %d 不足 %d client=%d", item, have, count, pl.Conn1)
		return
	}
	cost := tonic.UsePrice * int64(count)
	if capital == tonicCapitalSilver && st.Money < cost || capital == tonicCapitalSilverCard && st.OfficialSilver < cost {
		s.trace("tonic use: %s 药引钱不足（要 %d 文，货币 %d）client=%d", item, cost, capital, pl.Conn1)
		return
	}
	row := uint32(jingmai.RowIndex(st, tonic.JingMai))
	before := len(tonicRecordsOf(st, tonic.JingMai))

	// 扣道具（逐件；每件一簇扣件帧）→ 扣药引钱（碎银 / 银卡）回余额帧。官服序：
	// 背包删行 → CapitalType1 →（今日碎银额度记录 TodayCapitalLeave1——本服货币
	// 域没有这一项，不发）→ plug_record。
	for left := int(count); left > 0; left-- {
		index := -1
		for i := range st.BagItems {
			if st.BagItems[i].ConfigID == item && st.BagItems[i].Amount > 0 {
				index = i
				break
			}
		}
		if index < 0 {
			break
		}
		bagRow := st.BagItems[index]
		s.sendFrames(pl, s.consumeItemFrame(pl, index, int32(entergen.BagViewOf(bagRow.ViewID)), int32(bagRow.Slot)))
	}
	if capital == tonicCapitalSilver {
		st.Money -= cost
		s.pushMoneyFrame(pl)
	} else {
		st.OfficialSilver -= cost
		if frame, ferr := officialSilverFrame(pl); ferr == nil {
			s.sendToClient(pl, frame)
		}
	}
	res, err := sys.UseTonic(st, item, tier, int(count))
	if err != nil {
		// 预检已过，这里不应失败；真失败了钱和道具已扣——如实留痕。
		s.trace("tonic use: 预检通过但服用失败 %v（%s，已扣 %d 文与 %d 件）client=%d", err, item, cost, count, pl.Conn1)
		s.sendRoleSave(pl)
		return
	}
	id := pl.entergenIdentity()
	s.sendFrames(pl, entergen.PlugRecordRewriteFrames(tonic.JingMai, row, before, *st))
	s.jingMaiCustom(pl, 1, entergen.CustomInt(1), entergen.CustomString("8214"), entergen.CustomInt(int32(cost)))
	changedNames := make([]string, 0, len(tonic.Props))
	for _, prop := range tonic.Props {
		value, ok := res.Values[prop]
		if !ok {
			continue
		}
		s.jingMaiCustom(pl, 1, entergen.CustomInt(1), entergen.CustomString("82145"),
			entergen.CustomString(prop), entergen.CustomInt(int32(value)))
		changedNames = append(changedNames, prop)
	}
	s.jingMaiCustom(pl, entergen.ServerCustomUseTonic)
	// 服用特效：道具的 ToolUseEffect 原名（官服 t=640.680：m24 [玩家, 40, "qizhen_xlz"]）。
	if tonic.Effect != "" {
		s.jingMaiCustom(pl, entergen.ServerCustomEffect, entergen.CustomObject(id.ObjectID, id.OwnerID),
			entergen.CustomInt(40), entergen.CustomString(tonic.Effect))
	}
	if res.Changed && jingmai.IsActive(st, tonic.JingMai) {
		s.jingMaiBonusChanged(pl, changedNames)
	}
	s.sendRoleSave(pl)
	s.trace("tonic use: %s ×%d（%s，最大档 %d）→ %v client=%d", item, count, tier, res.MaxStep, res.Values, pl.Conn1)
}

// tonicRecordsOf 某经脉的珍宝记录条数。
func tonicRecordsOf(st *rolestate.RoleState, jingmaiID string) []rolestate.TonicRecord {
	var out []rolestate.TonicRecord
	for _, rec := range st.JingMaiState.Tonics {
		if rec.JingMai == jingmaiID {
			out = append(out, rec)
		}
	}
	return out
}

// ---- 每秒结算 ----

// jingMaiTick 经脉修炼结算（timerCheck 每秒）：修炼中的经脉按
// wuxuelevelinfo 的速度累积真气（不足 1 点的零头留在会话态），整点入账。
func (s *Server) jingMaiTick() {
	sys := s.jingMaiSystemOf()
	if sys == nil {
		return
	}
	for _, pl := range s.players.Snapshot() {
		if pl.State != PlOnline || !pl.haveRoleState {
			continue
		}
		s.jingMaiTickPlayer(pl, sys)
	}
}

// jingMaiTickPlayer 单个玩家的一秒结算。
func (s *Server) jingMaiTickPlayer(pl *Player, sys *jingmai.System) {
	st := &pl.roleState
	if st.JingMaiState.Cur == "" {
		pl.jingMai.credit = 0
		return
	}
	row := jingmai.Row(st, st.JingMaiState.Cur)
	m, ok := sys.Cat.Meridian(st.JingMaiState.Cur)
	if row == nil || !ok {
		return
	}
	zhenqi := sys.Cat.ZhenQiOf()
	speed := m.LevelOf(int32(row.Level)).Speed
	if speed <= 0 {
		return
	}
	mult := zhenqi.NoVIPRatio
	if pl.vip {
		mult = zhenqi.VIPRatio
	}
	if mult <= 0 {
		mult = 1
	}
	// 攒满一批再入账（官服的得真气提示是逐次事件——战斗每击一次；修炼的推送
	// 节奏没有抓到样本，逐点推会每 1.4 秒刷一条系统提示）。全服「真气获取
	// 倍率」（gm ratio zhenqi）放大累积速度；今日配额不放大。
	pl.jingMai.credit += float64(speed) * mult * float64(zhenqiRatio.Load()) / 1000 / 60
	if pl.jingMai.credit < float64(jingMaiTickBatch) {
		return
	}
	points := int64(pl.jingMai.credit)
	pl.jingMai.credit -= float64(points)
	res := s.jingMaiAccrue(pl, sys, points)
	if res.Applied <= 0 {
		return // 今日配额已用完 / 已修到上限：不累计零头（额度不受影响）
	}
	// 进度存档节流（sendRoleSave 是整档落库）；升层立即存。
	if now := time.Now(); res.Leveled || now.Sub(pl.jingMai.lastSave) >= jingMaiSaveInterval {
		pl.jingMai.lastSave = now
		s.sendRoleSave(pl)
	}
}

// jingMaiAccrue 把 points 点真气入账到修炼中的经脉并推帧（每秒结算与 GM
// zhenqi 共用）。帧序照官服得真气事件：升层 → [View45,行] Level/CurFillValue/
// TotalFillValue（＋JingMaiTotalLevel）；否则 [View45,行] CurFillValue → m1
// 「获得 N 点真气」→ 真气属性 → m435 [2]。入账为 0（配额用尽 / 经脉不在）不发帧。
func (s *Server) jingMaiAccrue(pl *Player, sys *jingmai.System, points int64) jingmai.Accrual {
	st := &pl.roleState
	before := jingmai.PropsOf(st)
	res := sys.Accrue(st, points)
	s.jingMaiAccrueFrames(pl, before, res)
	return res
}

// jingMaiAccrueFrames 一次已入账的真气结果的帧（jingMaiAccrue 的后半）。丹药经
// nx_add_zhenqi 入账时由宿主接口把它推迟到物品脚本钩子跑完之后再发
// （luacultivation.go luaPostHook）——状态已落、帧按结果补。
func (s *Server) jingMaiAccrueFrames(pl *Player, before jingmai.Props, res jingmai.Accrual) {
	st := &pl.roleState
	if res.Applied <= 0 {
		// 零吸纳（配额用尽，或已修到当前上限——「满层不再吸纳」）不推进度帧；
		// 但修到上限的提示仍要弹一次。
		s.jingMaiNoteCapped(pl, res)
		return
	}
	rowIndex := jingmai.RowIndex(st, res.Meridian)
	if res.Leveled {
		if frame, err := entergen.JingMaiLevelUpFrame(rowIndex, res.Fill, res.Level, res.Total); err == nil {
			s.sendToClient(pl, frame)
		}
		s.jingMaiPushTotalLevel(pl)
		pl.jingMai.cappedNoted = false
	} else if frame, err := entergen.JingMaiProgressFrame(rowIndex, res.Fill); err == nil {
		s.sendToClient(pl, frame)
	}
	if frames, err := entergen.JingMaiNotifyFrames(pl.entergenIdentity(), *st, res.Meridian, res.Applied,
		before.DayValue, before.DayLast); err == nil {
		s.sendFrames(pl, frames)
	}
	// 升层且该经脉已激活：加成位跟着变。
	if res.Leveled && jingmai.IsActive(st, res.Meridian) {
		s.jingMaiBonusChanged(pl, entergen.JingMaiBonusNames(*st))
	}
	s.jingMaiNoteCapped(pl, res)
}

// jingMaiNoteCapped 修到当前上限（被过关条件挡住或数据满层）：m435 [3, 名,
// 层]，每次修炼提示一次（零吸纳的入账也走这里——满层不再吸纳后 Capped 只会
// 出现在 Applied=0 的结果里）。
func (s *Server) jingMaiNoteCapped(pl *Player, res jingmai.Accrual) {
	if !res.Capped || pl.jingMai.cappedNoted || res.Meridian == "" {
		return
	}
	pl.jingMai.cappedNoted = true
	s.jingMaiCustom(pl, entergen.ServerCustomJingmaiMsg, entergen.CustomInt(3),
		entergen.CustomString(res.Meridian), entergen.CustomInt(res.Level))
}

// jingMaiLevelSet GM 直设某经脉的周天。
func (s *Server) jingMaiLevelSet(pl *Player, id string, level int32) string {
	sys := s.jingMaiSystemOf()
	st := &pl.roleState
	row := jingmai.Row(st, id)
	var m *jingmaidata.Meridian
	var ok bool
	if sys != nil {
		m, ok = sys.Cat.Meridian(id)
	}
	if sys == nil || row == nil || !ok {
		return fmt.Sprintf("%s 未开通", id)
	}
	oldNames := entergen.JingMaiBonusNames(*st)
	if level < 1 {
		level = 1
	}
	if level > m.MaxLevel {
		level = m.MaxLevel
	}
	row.Fill = 0
	sys.ApplyLevelRow(row, m, level)
	// 与结算升层同序：升层帧 → 总等级 → 加成位。
	if frame, err := entergen.JingMaiLevelUpFrame(jingmai.RowIndex(st, id), 0, level, int32(row.Total)); err == nil {
		s.sendToClient(pl, frame)
	}
	s.jingMaiPushTotalLevel(pl)
	if jingmai.IsActive(st, id) {
		s.jingMaiBonusChanged(pl, unionNames(oldNames, entergen.JingMaiBonusNames(*st)))
	}
	return fmt.Sprintf("%s 周天 %d/%d", id, level, m.MaxLevel)
}

// jingMaiResetSummary gm jingmai reset 的回执读数（复位前的规模）。
type jingMaiResetSummary struct {
	rows, xuewei, active, tonics, wuji int
	totalFrom, totalTo                 int32
}

// jingMaiReset 经脉数据复位到建号态（gm jingmai reset）：View45 行集＝再战江湖
// 十六脉 1 周天（rolestate.GuideMeridians 官服行原样），JingMaiState 整个清空：
// 修炼位 / 穴位与融汇段 / 激活与条数 / 真气日计数、追加与累积额度 / 珍宝记录 /
// 已花武技点；实力点数解除 GM 钉住并按已学内功重推（与登录装载同一条路，
// powerLevelLogin）。内功与其它面板来源不动。
//
// 客户端同步（不必重登）：经脉行上的珍宝记录行删净 → 已激活表删净 → View45
// 行集对齐（entergen.JingMaiRowsRestoreFrames）→ View44 穴位行删净 → 武技点
// 两项归零（原上限 > 0 才推）→ 八件套（＋今日剩余，变了才推）→ 实力两件（显示
// 值变了才推）→ 加成位与当前血蓝（jingMaiBonusChanged：激活 / 珍宝给的加成
// 全部收回）。
func (s *Server) jingMaiReset(pl *Player, sys *jingmai.System) jingMaiResetSummary {
	st := &pl.roleState
	js := &st.JingMaiState
	id := pl.entergenIdentity()
	oldNames := entergen.JingMaiBonusNames(*st)
	shownPower := s.powerLevelOf(pl)
	propsBefore := sys.Props(st)
	before := append([]rolestate.Meridian(nil), st.JingMai...)
	tonicsBefore := make([]int, len(before))
	for i := range before {
		tonicsBefore[i] = len(tonicRecordsOf(st, before[i].ConfigID))
	}
	wujiMax, _ := sys.WuJiPointsOf(st)
	sum := jingMaiResetSummary{
		rows: len(before), xuewei: len(js.XueWei), active: len(js.Active), tonics: len(js.Tonics),
		wuji: int(wujiMax), totalFrom: jingmai.TotalLevel(st),
	}

	// 存档复位。
	*js = rolestate.JingMaiState{}
	st.JingMai = append(st.JingMai[:0], rolestate.GuideMeridians...)
	pl.jingMai.credit, pl.jingMai.cappedNoted = 0, false
	s.powerLevelLogin(pl) // 解除钉住＋按已学内功重推；没学内功时留 0＝建号原值
	sum.totalTo = jingmai.TotalLevel(st)

	frames := make([][]byte, 0, 64)
	for i := range before {
		if tonicsBefore[i] > 0 {
			frames = append(frames, entergen.PlugRecordRewriteFrames(before[i].ConfigID, uint32(i+1), tonicsBefore[i], *st)...)
		}
	}
	if sum.active > 0 {
		if f, err := entergen.ActiveRewriteFrames(id, sum.active, *st); err == nil {
			frames = append(frames, f...)
		} else {
			s.trace("jingmai reset: 已激活表重写帧编码失败: %v", err)
		}
	}
	if f, err := entergen.JingMaiRowsRestoreFrames(before, st.JingMai); err == nil {
		frames = append(frames, f...)
	} else {
		s.trace("jingmai reset: 经脉行集复位帧编码失败: %v", err)
	}
	frames = append(frames, entergen.JingMaiXueWeiRowsRemoveFrames(sum.xuewei)...)
	s.sendFrames(pl, frames)

	// 武技点：复位后上限 0，entergen.JingMaiWuJiFrames 零帧——原上限 > 0 才显式归零。
	if sum.wuji > 0 {
		s.jingMaiProp(pl, "MaxWuJiPoint", entergen.Int32Value(0))
		s.jingMaiProp(pl, "WuJiPoint", entergen.Int32Value(0))
	}
	if frame, err := entergen.JingMaiPropsFrame(id, *st); err == nil {
		s.sendToClient(pl, frame)
	} else {
		s.trace("jingmai reset: 八件套帧编码失败: %v", err)
	}
	if propsAfter := sys.Props(st); propsAfter.DayLast != propsBefore.DayLast {
		s.jingMaiProp(pl, "ZhenQiDayLast", entergen.Int32Value(int32(propsAfter.DayLast)))
	}
	if power := s.powerLevelOf(pl); power != shownPower {
		if f, err := entergen.PowerLevelFrames(id, power); err == nil {
			s.sendFrames(pl, f)
		} else {
			s.trace("jingmai reset: 实力两件帧编码失败: %v", err)
		}
	}
	s.jingMaiBonusChanged(pl, oldNames)
	s.trace("jingmai reset: 经脉 %d→%d 条 总等级 %d→%d 穴位 %d→0 激活 %d→0 珍宝记录 %d→0 武技点 %d→0 实力 %d 级 client=%d",
		sum.rows, len(st.JingMai), sum.totalFrom, sum.totalTo, sum.xuewei, sum.active, sum.tonics, sum.wuji,
		st.JingMaiState.PowerLevel, pl.Conn1)
	return sum
}

// fiveSlash 五维紧凑写法「臂/息/身/罡/体」。
func fiveSlash(v fivedim.Values) string {
	return fmt.Sprintf("%s/%s/%s/%s/%s", fiveNum(v[fivedim.Str]), fiveNum(v[fivedim.Ing]), fiveNum(v[fivedim.Dex]),
		fiveNum(v[fivedim.Spi]), fiveNum(v[fivedim.Sta]))
}

func fiveNum(v float64) string {
	return fmt.Sprintf("%g", v)
}

// ---- GM ----

// gmFiveCommand gm five <who>：五维四来源读数（一行；序＝臂/息/身/罡/体）。
// running＝运行内功；add＝加成位（总量 − 基础数值）；applied/missing 是经脉
// 分量里已激活经脉的计数（missing＝已激活但没开通）。
func (s *Server) gmFiveCommand(nc net.Conn, pl *Player, who string) {
	s.jingMaiSystemOf() // 经脉分量来源就位（没装载时 Compute 走缺省目录 / 0）
	st := &pl.roleState
	book := runningBookOf(st)
	b := fivedim.Compute(st, book)
	running := "无"
	if book != nil {
		running = fmt.Sprintf("%s L%d", book.ConfigID, book.Level)
	}
	fmt.Fprintf(nc, ">gm five %s: running=%s base=%s equip=%s neigong=%s jingmai=%s total=%s add=%s applied=%d missing=%d deferred=%d\r",
		who, running, fiveSlash(b.Of(fivedim.Base)), fiveSlash(b.Of(fivedim.Equip)), fiveSlash(b.Of(fivedim.NeiGong)),
		fiveSlash(b.Of(fivedim.JingMai)), fiveSlash(b.Total()), fiveSlash(b.Add()),
		b.JingMaiStat.Applied, b.JingMaiStat.Missing, b.JingMaiStat.Deferred)
}

// gmJingMaiCommand gm jingmai <who> …：经脉系统的读数与测试动作。
//
//	info                                    读数一行（修炼 / 激活 / 真气 / 穴位 / 珍宝）
//	list                                     已开通经脉逐条（周天 / 进度 / 层上限）
//	open <经脉ID|all>                        开通（View45 追加行 + MaxLevel）
//	cultivate <经脉ID|->                     设 / 停修炼（与 C2S 150 同一条路）
//	activate|deactivate <经脉ID>             激活 / 取消激活（与 C2S 161 同一条路）
//	xuewei <穴位ID…>                         打通穴位（每穴一条 View44 行）
//	level <经脉ID> <周天>                    直设周天
//	actlimit <1-9>                           可同时激活的经脉条数
//	power [实力等级|auto]                     实力点数读数（PowerLevel / 称号 / 配额档）；给等级＝
//	                                        本次在线期间钉住、auto＝解除（powerlevel.go）
//	zhenqi <点数>                            真气入账到修炼中的经脉（记丹药追加额度）
//	tonic <珍宝ID> <suiyin|yinzi> [个数] [give]  服用奇珍（与 C2S 160 同一条路；
//	                                        give＝先发道具与药引钱，纯测试用）
//	item <穴位道具ID> [give]                 用一件穴位道具（灵枢遗策 / 穴位-N；与右键
//	                                        msg31 同一条路，读条 3800ms；give＝先发一件）
//	wujispent <点数>                        已花掉的武技点（穴位冲开的奖励；info 读
//	                                        wuji=剩余/上限）
//	reset                                   经脉数据复位到建号态（十六脉 1 周天；穴位 /
//	                                        激活 / 珍宝 / 真气 / 武技点清空），客户端
//	                                        视图同步（jingMaiReset）
func (s *Server) gmJingMaiCommand(nc net.Conn, pl *Player, who string, fields []string) {
	const usage = ">usage: gm jingmai <who> info | list | open <经脉ID|all> | cultivate <经脉ID|-> | " +
		"activate|deactivate <经脉ID> | xuewei <穴位ID…> | level <经脉ID> <周天> | actlimit <1-9> | " +
		"power [实力等级|auto] | zhenqi <点数> | tonic <珍宝ID> <suiyin|yinzi> [个数] [give] | " +
		"item <穴位道具ID> [give] | wujispent <点数> | reset\r"
	if len(fields) < 3 {
		fmt.Fprint(nc, usage)
		return
	}
	sys := s.jingMaiSystemOf()
	if sys == nil {
		fmt.Fprintf(nc, ">gm jingmai %s: 没有经脉目录（数据根缺 jingmai.ini）\r", who)
		return
	}
	st := &pl.roleState
	js := &st.JingMaiState
	arg := func(i int) string {
		if i >= len(fields) {
			return ""
		}
		return strings.TrimSpace(fields[i])
	}
	switch fields[2] {
	case "info":
		props := jingmai.PropsOf(st)
		wujiMax, wujiCur := jingmai.WuJiPoints(st)
		fmt.Fprintf(nc, ">gm jingmai %s: cur=%s active=[%s]/%d totalLevel=%d zhenqi=today %d/%d last %d extra %d bank %d xuewei=%d tonics=%d wuji=%d/%d bonus=%s\r",
			who, props.Cur, strings.Join(js.Active, ","), props.ActLimit, props.TotalLevel,
			props.DayValue, props.PLValue+props.ActValue, props.DayLast, props.ActValue, props.UnUsedValue,
			len(js.XueWei), len(js.Tonics), wujiCur, wujiMax, strings.Join(sys.Bonus(st).Names(), ","))
	case "list":
		if len(st.JingMai) == 0 {
			fmt.Fprintf(nc, ">gm jingmai %s: 未开通任何经脉\r", who)
			return
		}
		for i := range st.JingMai {
			m := &st.JingMai[i]
			state := "-"
			if jingmai.IsActive(st, m.ConfigID) {
				state = "active"
			}
			fmt.Fprintf(nc, ">%s %d/%d %s fill=%d/%d cap=%d\r",
				m.ConfigID, m.Level, entergen.JingMaiMaxLevelOf(*m), state, m.Fill, m.Total, sys.Cap(st, m.ConfigID))
		}
	case "open":
		id := arg(3)
		if id == "" {
			fmt.Fprint(nc, usage)
			return
		}
		before := len(st.JingMai)
		if id == "all" {
			sys.Cat.EachMeridian(func(m *jingmaidata.Meridian) bool {
				s.jingMaiOpen(pl, m.ConfigID, false)
				return true
			})
		} else {
			s.jingMaiOpen(pl, id, false)
		}
		s.sendRoleSave(pl)
		fmt.Fprintf(nc, ">gm jingmai open %s: 新开通 %d 条（共 %d 条，总等级 %d）\r",
			who, len(st.JingMai)-before, len(st.JingMai), jingmai.TotalLevel(st))
	case "cultivate":
		id := arg(3)
		if id == "" {
			fmt.Fprint(nc, usage)
			return
		}
		if id == "-" {
			id = ""
		}
		s.jingMaiSetCultivate(pl, id)
		fmt.Fprintf(nc, ">gm jingmai cultivate %s: cur=%s\r", who, js.Cur)
	case "activate", "deactivate":
		id := arg(3)
		if id == "" {
			fmt.Fprint(nc, usage)
			return
		}
		s.jingMaiActivate(pl, id, fields[2] == "activate")
		fmt.Fprintf(nc, ">gm jingmai %s %s: active=[%s]\r", fields[2], who, strings.Join(js.Active, ","))
	case "xuewei":
		if len(fields) < 4 {
			fmt.Fprint(nc, usage)
			return
		}
		opened := s.jingMaiOpenXueWei(pl, fields[3:]...)
		s.sendRoleSave(pl)
		fmt.Fprintf(nc, ">gm jingmai xuewei %s: 新打通 %d 穴（共 %d 穴）\r", who, len(opened), len(js.XueWei))
	case "level":
		id := arg(3)
		level, err := strconv.Atoi(arg(4))
		if id == "" || err != nil || jingmai.Row(st, id) == nil {
			fmt.Fprint(nc, usage)
			return
		}
		s.jingMaiLevelSet(pl, id, int32(level))
		s.sendRoleSave(pl)
		fmt.Fprintf(nc, ">gm jingmai level %s: %s 周天 %d（层上限 %d）\r", who, id,
			jingmai.Row(st, id).Level, sys.Cap(st, id))
	case "actlimit":
		limit, err := strconv.Atoi(arg(3))
		if err != nil || limit < 1 || int32(limit) > jingmai.ActLimitMax {
			fmt.Fprint(nc, usage)
			return
		}
		js.ActLimit = int32(limit)
		// 条数收紧后超出的已激活经脉从后往前摘。
		for len(js.Active) > limit {
			s.jingMaiActivate(pl, js.Active[len(js.Active)-1], false)
		}
		s.jingMaiProp(pl, "jmActCount", entergen.Int32Value(jingmai.ActLimitOf(st)))
		s.sendRoleSave(pl)
		fmt.Fprintf(nc, ">gm jingmai actlimit %s: %d（active=[%s]）\r", who, limit, strings.Join(js.Active, ","))
	case "power":
		// 实力点数＝已学内功单门最高点数自动推导；给等级＝钉住、auto＝解除
		//（powerlevel.go gmJingMaiPower）。
		s.gmJingMaiPower(nc, pl, sys, who, arg(3))
	case "zhenqi":
		points, err := strconv.ParseInt(arg(3), 10, 64)
		if err != nil || points < 1 || points > 10000000 {
			fmt.Fprint(nc, usage)
			return
		}
		if js.Cur == "" {
			fmt.Fprintf(nc, ">gm jingmai zhenqi %s: 没有修炼中的经脉（先 cultivate <经脉ID>）\r", who)
			return
		}
		sys.AddExtra(st, points) // 记丹药追加额度：今日配额不够也能入账
		res := s.jingMaiAccrue(pl, sys, points)
		if frame, ferr := entergen.JingMaiPropsFrame(pl.entergenIdentity(), *st); ferr == nil {
			s.sendToClient(pl, frame)
		}
		s.sendRoleSave(pl)
		fmt.Fprintf(nc, ">gm jingmai zhenqi %s: +%d → %s 入账 %d（周天 %d，进度 %d/%d）\r",
			who, points, res.Meridian, res.Applied, res.Level, res.Fill, res.Total)
	case "tonic":
		s.gmJingMaiTonic(nc, pl, sys, who, fields)
	case "item":
		// 穴位道具（灵枢遗策 / 穴位-N）：与右键 msg31 同一条受理链（itemxuewei.go）。
		s.gmJingMaiItem(nc, pl, sys, who, fields)
	case "wujispent":
		// 已花掉的武技点（武技面板开格的消耗在 wuji.go；这里直接改数，测试 WuJiPoint 显示用）。
		spent, err := strconv.Atoi(arg(3))
		if err != nil || spent < 0 {
			fmt.Fprint(nc, usage)
			return
		}
		if max, _ := jingmai.WuJiPoints(st); int32(spent) > max {
			spent = int(max)
		}
		js.WuJiSpent = int32(spent)
		if frames, ferr := entergen.JingMaiWuJiFrames(pl.entergenIdentity(), *st); ferr == nil {
			s.sendFrames(pl, frames)
		}
		s.sendRoleSave(pl)
		max, cur := jingmai.WuJiPoints(st)
		fmt.Fprintf(nc, ">gm jingmai wujispent %s: 已花 %d → WuJiPoint=%d/%d\r", who, spent, cur, max)
	case "reset":
		sum := s.jingMaiReset(pl, sys)
		s.sendRoleSave(pl)
		fmt.Fprintf(nc, ">gm jingmai reset %s: 已复位到建号态（再战江湖十六脉 1 周天）——经脉 %d→%d 条、总等级 %d→%d、"+
			"穴位 %d→0、激活 %d→0、珍宝记录 %d→0、武技点 %d→0；实力 %d 级；客户端视图已同步\r",
			who, sum.rows, len(st.JingMai), sum.totalFrom, sum.totalTo, sum.xuewei, sum.active, sum.tonics,
			sum.wuji, s.powerLevelOf(pl).Level)
	default:
		fmt.Fprint(nc, usage)
	}
}

// gmJingMaiTonic gm jingmai tonic <珍宝ID> <suiyin|yinzi> [个数] [give]：与
// 客户端 C2S 160 走同一个受理函数（帧序一致）。give＝先发道具与药引钱。
func (s *Server) gmJingMaiTonic(nc net.Conn, pl *Player, sys *jingmai.System, who string, fields []string) {
	const usage = ">usage: gm jingmai tonic <who> <珍宝ID> <suiyin|yinzi> [个数] [give]\r"
	if len(fields) < 5 {
		fmt.Fprint(nc, usage)
		return
	}
	item := strings.TrimSpace(fields[3])
	var capital int32
	var tier string
	switch strings.ToLower(fields[4]) {
	case "suiyin", "碎银":
		capital, tier = tonicCapitalSilver, jingmaidata.TierSuiYin
	case "yinzi", "银子", "银卡":
		capital, tier = tonicCapitalSilverCard, jingmaidata.TierYinZi
	default:
		fmt.Fprintf(nc, ">gm jingmai tonic %s: 价位 %q 不认识（suiyin / yinzi）\r", who, fields[4])
		return
	}
	count := 1
	if len(fields) >= 6 && fields[5] != "give" {
		if v, err := strconv.Atoi(fields[5]); err == nil && v >= 1 && v <= tonicUseMax {
			count = v
		}
	}
	tonic, maxStep, err := sys.CheckTonic(&pl.roleState, item, tier)
	if err != nil {
		fmt.Fprintf(nc, ">gm jingmai tonic %s: %s %v\r", who, item, err)
		return
	}
	st := &pl.roleState
	if fields[len(fields)-1] == "give" {
		cost := tonic.UsePrice * int64(count)
		viewID := 1
		if entry, ok := s.itemCatalogOf().Lookup(item); ok {
			viewID = entry.ViewID
		}
		_, push, gerr := s.grantBagItem(pl, item, count, viewID)
		if gerr != nil {
			fmt.Fprintf(nc, ">gm jingmai tonic %s: 发道具失败 %v\r", who, gerr)
			return
		}
		s.sendFrames(pl, push)
		if capital == tonicCapitalSilver {
			st.Money += cost
			s.pushMoneyFrame(pl)
		} else {
			st.OfficialSilver += cost
			if frame, ferr := officialSilverFrame(pl); ferr == nil {
				s.sendToClient(pl, frame)
			}
		}
	}
	s.handleUseTonic(pl, entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: clientCustomTonicUse}, {Type: 2, Int32: tonicSubUse},
		{Type: 6, Text: item}, {Type: 2, Int32: capital}, {Type: 2, Int32: int32(count)},
	}})
	records := tonicRecordsOf(st, tonic.JingMai)
	if len(records) == 0 {
		fmt.Fprintf(nc, ">gm jingmai tonic %s: %s ×%d 未服用（看服务日志 tonic use 行）\r", who, item, count)
		return
	}
	parts := make([]string, 0, len(records))
	for _, rec := range records {
		parts = append(parts, fmt.Sprintf("%s=%d(%s)", rec.Prop, rec.Value, rec.Item))
	}
	fmt.Fprintf(nc, ">gm jingmai tonic %s: %s ×%d（最大档 %d）→ %s\r", who, item, count, maxStep, strings.Join(parts, " "))
}

package fssoloworld

// lifegather.go 生活职业·采集（矿脉 / 树木 / 草药 / 毒草——MineNpc 可采类型；钓鱼在
// lifefishing.go，拜师在 lifejob.go）。数据面在 internal/lifedata（minenpc.txt 采集点行）。
//
// 客户端契约（minenpc.txt「采集范围 / 采集动作名 / 读条时间」列 + 参考服 mining.go 真机）：
//
//	点击采集物（op 0x07 FuncID=0；客户端 Lua 不发任何东西，引擎原生点击）
//	  → 0x10 LastObject + AutoSelectObject 双帧、LogicState=104（LS_GATHER）、
//	     State=采集动作（interact006 挖矿 / interact007 砍伐）
//	  → 工具挂件 S2C 309 [309,1,"<obj>-<own>","life_kg_01",1]（on_spy_msg →
//	     check_spy_effect：add=1 create_effect / 0 remove_effect）。不走 146/147
//	     （custom_start_inter_action 会让静态模型 ChangeState 报错——参考服真机）
//	  → S2C 25 读条 [25,f32 秒,"",""]（custom_begin_curse → form_main_curseloading），
//	     到点 / 打断 S2C 26 [26,""]（custom_end_curse）
//	  → 到点：State=""、LogicState 回落、摘挂件，采集物入包，m1 [2,"11710"]（获得[道具]×N）
//
// 门槛与提示全用官服 systeminfo.idres 编号文案：没学对应职业 11717–11721、等级不够
// 11723–11727、缺工具 1144、体力不足 1145、骑乘中 1146；熟练度 11707、扣体力 11712、
// 到瓶颈 11856。
//
// 采集物 → 道具（job_gather_drop.ini 的配方行 kg_gather / qf_gather / ys_gather /
// ds_gather 与 fishnpc 节归纳的通式）：采集点 <名>_<序号>npc01 → <名>_<序号>；矿脉另出
// 矿石 kuangshi_1_<序号>（kuangshi_1001npc01 铁矿 → kuangshi_1_1001 ＋ ore_1001）；
// 掉落表里有同名节的按节（CommonDrop 各一件，SepcialDrop 1/4）。
//
// 次数（minenpc.txt）：一个采集点一轮刷新里总共「最多可采集次数」，非名俊单人
// 「非vip采集次数」；采空的点 1 秒后消失（0x0E），隔刷新间隔回场（摆放 refreshtime，
// 没给按采集点行的刷新时间）。读条中位置偏离起采点 0.5 米打断（参考服口径），打断
// 退还次数、不给东西。
//
// 没接的：工具耐久（消耗工具耐久列）、采集成功加 buff（采集成功添加BUFF 列）、名俊
// 保护 buff、排行榜积分。

import (
	"fmt"
	"math"
	"math/rand"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/lifedata"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
)

// 消息号与时长。
const (
	serverSpyMsg     int32 = 309 // on_spy_msg：挂件特效增删
	serverBeginCurse int32 = 25  // custom_begin_curse：屏幕下方读条
	serverEndCurse   int32 = 26  // custom_end_curse：关读条
	// gatherGMNode gm life node 的缺省采集点：铁矿。
	gatherGMNode = "kuangshi_1001npc01"
)

var (
	// gatherVanishDelay 采集空的点从采空到消失（minenpc.txt「最大消失时间」1–3 秒）。
	gatherVanishDelay = rule.Duration("Life", "GatherVanishDelay", "MS", time.Second, "采集空的点从采空到消失（minenpc.txt「最大消失时间」1–3 秒）")
	// gatherMoveCancelDist 采集读条中位置偏离起采点超过它即打断（米；参考服口径）。
	gatherMoveCancelDist = rule.Float("Life", "GatherMoveCancelDist", "Value", 0.5, "采集读条中位置偏离起采点超过它即打断（米；参考服口径）")
	// gatherDefaultRange / gatherDefaultChannel / gatherNodeRefreshDefault 采集点行
	// 没给范围 / 读条时长 / 刷新时间时的回落值（官表常值：矿与树 2.5 米、读条 5000
	// 毫秒、刷新 20000 毫秒）。
	gatherDefaultRange       = rule.Float("Life", "GatherDefaultRange", "Value", 2.5, "采集点行没给范围时的回落半径（米；官表常值 2.5）")
	gatherDefaultChannel     = rule.Duration("Life", "GatherDefaultChannel", "MS", 5*time.Second, "采集读条时长的缺省")
	gatherNodeRefreshDefault = rule.Duration("Life", "GatherNodeRefreshDefault", "MS", 20*time.Second, "采集点刷新时间的缺省")
)

// 官服 systeminfo.idres 文案号。
const (
	gatherTipNoTool     = "1144"  // 缺少必要工具！
	gatherTipNoEne      = "1145"  // 体力不足！
	gatherTipRiding     = "1146"  // 正在骑乘，不可以采集
	gatherTipBusy       = "1123"  // 对不起，当前状态下无法施展动作！
	gatherTipExp        = "11707" // {job}的生活心得提升{N}点
	gatherTipEneCost    = "11712" // 扣除体力值{N}点
	gatherTipBottleneck = "11856" // 您的生活技艺遇到瓶颈，速去您的导师处寻求解惑吧
	gatherTipTooFar     = "8932"  // 我需要再靠近点
)

// 没学对应职业别碰（按采集物类型）：11717 矿 / 11718 树 / 11719 药草 / 11720 毒草 /
// 11721 鱼。
var gatherTipNoJob = map[int32]string{
	lifedata.NodeTypeMine: "11717", lifedata.NodeTypeTree: "11718", lifedata.NodeTypeHerb: "11719",
	lifedata.NodeTypeToxic: "11720", lifedata.NodeTypeFish: "11721", lifedata.NodeTypeFishTHD: "11721",
}

// 等级不够（同上排序）：11723 矿 / 11724 树 / 11725 药草 / 11726 毒草 / 11727 鱼。
var gatherTipLowLevel = map[int32]string{
	lifedata.NodeTypeMine: "11723", lifedata.NodeTypeTree: "11724", lifedata.NodeTypeHerb: "11725",
	lifedata.NodeTypeToxic: "11726", lifedata.NodeTypeFish: "11727", lifedata.NodeTypeFishTHD: "11727",
}

// lifeGatherEffect 职业采集时挂在手上的工具特效（ini/effect/effectcontent/lifeeffect.xml：
// life_kg_01 铲矿、life_qf_01 砍伐）；采草药没有对应挂件。
var lifeGatherEffect = map[string]string{"sh_kg": "life_kg_01", "sh_qf": "life_qf_01"}

// gatherFlavor 采集成功的随机感叹（systeminfo 11756 草药 / 11757 毒草 / 11758 砍伐 /
// 11759 挖矿）。发不发由 lifeFlavorChance 定（测试置 0）。
var gatherFlavor = map[int32]string{
	lifedata.NodeTypeMine: "11759", lifedata.NodeTypeTree: "11758",
	lifedata.NodeTypeHerb: "11756", lifedata.NodeTypeToxic: "11757",
}

// lifeFlavorChance 采集成功后附带随机感叹的概率（百分比）。var 便于测试置 0。
var lifeFlavorChance = rule.Int("Life", "LifeFlavorChance", "Value", 30, "采集成功后附带随机感叹的概率（百分比）")

// lifeRand 生活玩法的随机源（上钩时间 / 稀有掉落 / 感叹）。测试换成定种。
var lifeRand = rand.New(rand.NewSource(time.Now().UnixNano()))

// miningSession 一次进行中的采集读条（Player.life.mining；事件循环上读写）。
type miningSession struct {
	node     lifedata.GatherNode
	objectID uint32 // 被采的采集点
	effect   string // 这次挂上的工具特效名（空＝没挂）
	jobIdx   int    // 采集攒熟练度落在哪门职业上（-1＝采集点行没绑职业）
	scene    string
	anchor   [4]float64 // 起采点＝开读条时的站位（偏离它打断；不看首条位移——那一步走多远都不打断）
}

// gatherNodeState 采集点本轮刷新的次数簿记（npcFighter.gather；重生时清）。
type gatherNodeState struct {
	left   int            // 本轮还剩几次
	takers map[uint64]int // 玩家（persistKey）→ 本轮已采次数
}

// handleGatherNode 点击采集物（op 0x07 FuncID=0；handleNPCObjectRequest 分流）：鱼群走
// 钓鱼，其余走采集读条。不弹对话菜单。
func (s *Server) handleGatherNode(pl *Player, spawn npcfeed.Spawn) {
	if pl == nil || !pl.haveRoleState || pl.bot != nil {
		return
	}
	catalog := s.lifeCatalog()
	if catalog == nil {
		return
	}
	node, ok := catalog.Node(spawn.ConfigID)
	if !ok || !node.Gatherable() {
		s.trace("life gather: %s 没有可采的采集点行，不理 client=%d", spawn.ConfigID, pl.Conn1)
		return
	}
	if node.IsFishSchool() {
		s.handleFishSchool(pl, spawn, node)
		return
	}
	if len(lifeGatherYields(catalog, node)) == 0 {
		s.trace("life gather: %s 没有对应的采集物，不理 client=%d", spawn.ConfigID, pl.Conn1)
		return
	}
	if pl.life.mining != nil || pl.life.fishing != nil {
		return // 读条 / 钓鱼中再点，静默
	}
	if s.playerRiding(pl) {
		s.lifeTip(pl, gatherTipRiding)
		return
	}
	pl.npcMu.Lock()
	scene := pl.npcScene
	pl.npcMu.Unlock()
	if f := s.existingFighter(scene, spawn.ObjectID); f != nil && f.isDead() {
		return // 采空待消失的点
	}
	pos := pl.roleState.Position
	if dist := math.Hypot(pos[0]-float64(spawn.X), pos[2]-float64(spawn.Z)); dist > lifeGatherRange(node) {
		s.lifeTip(pl, gatherTipTooFar)
		return
	}
	st := &pl.roleState
	jobIdx := -1
	if node.Job != "" {
		if jobIdx = st.LifeJobIndex(node.Job); jobIdx < 0 {
			s.lifeTip(pl, gatherTipNoJob[node.NpcType])
			return
		}
		if node.JobLevel > 0 && st.Life.Jobs[jobIdx].Level < node.JobLevel {
			s.lifeTip(pl, gatherTipLowLevel[node.NpcType])
			return
		}
	}
	if job, known := catalog.Job(node.Job); known && job.Tool != "" && !hasBagItem(pl, job.Tool) {
		s.lifeTip(pl, gatherTipNoTool)
		return
	}
	s.lifeEneSync(pl)
	if st.Life.Ene < node.NeedEne {
		s.lifeTip(pl, gatherTipNoEne)
		return
	}
	// 占次数：一轮刷新的总量与单人量都在开读条时扣，打断退还。
	f := s.fighterFor(scene, spawn)
	reserved := false
	f.mu.Lock()
	if !f.dead {
		if f.gather == nil {
			f.gather = newGatherNodeState(node)
		}
		if f.spawn.Refresh <= 0 {
			f.spawn.Refresh = lifeNodeRefresh(node)
		}
		stock := f.gather
		if stock.left > 0 && stock.takers[persistKey(pl.Conn1, pl.Conn2)] < int(node.GatherLimit(s.lifeIsVip(pl))) {
			stock.left--
			stock.takers[persistKey(pl.Conn1, pl.Conn2)]++
			reserved = true
		}
	}
	left := 0
	if f.gather != nil {
		left = f.gather.left
	}
	f.mu.Unlock()
	if !reserved {
		s.trace("life gather: %s 本轮次数已尽 client=%d", spawn.ConfigID, pl.Conn1)
		return
	}

	// 开读条：退出打坐 / 摸尸，选中双帧，翻找态 + 采集动作 + 工具挂件 + 读条。
	s.exitSitcrossForAction(pl)
	if pl.openLoot != nil {
		s.closeCorpseLootBox(pl, true)
	}
	s.sendSelectTargetFrames(pl, spawn.ObjectID, spawn.OwnerID)
	pl.combat.mu.Lock()
	pl.combat.selected = uint64(spawn.ObjectID) | uint64(spawn.OwnerID)<<32
	pl.combat.mu.Unlock()
	m := &miningSession{node: node, objectID: spawn.ObjectID, jobIdx: jobIdx, scene: scene,
		anchor: pl.roleState.Position}
	pl.life.mining = m
	b := newFrameBuilder(pl)
	b.prop("LogicState", entergen.ByteValue(logicGather))
	b.prop("State", entergen.StringValue(lifeGatherAction(node)))
	if effect := lifeGatherEffect[node.Job]; effect != "" && m.jobIdx >= 0 {
		m.effect = effect
		b.custom(serverSpyMsg, enterGenSpyValues(pl, effect, true)...)
		pl.life.effect = effect
	}
	b.custom(serverBeginCurse, entergen.CustomFloat32(float32(lifeGatherChannel(node).Seconds())),
		entergen.CustomString(""), entergen.CustomString(""))
	s.sendFrames(pl, b.frames)
	s.after(lifeGatherChannel(node), func() { s.finishGather(pl, m) })
	s.trace("life gather: %s 开始采集 client=%d（读条 %s，剩 %d 次）", spawn.ConfigID, pl.Conn1, lifeGatherChannel(node), left)
}

// finishGather 读条到点：收动作、摘挂件、关读条，发采集物、攒熟练度、扣体力；采空
// 的点排消失与回场。
func (s *Server) finishGather(pl *Player, m *miningSession) {
	if pl.life.mining != m {
		return // 已被打断
	}
	pl.life.mining = nil
	s.sendLifeActionEnd(pl)
	st := &pl.roleState
	catalog := s.lifeCatalog()
	s.lifeEneSync(pl)
	if st.Life.Ene >= m.node.NeedEne {
		st.LifeEneSpend(m.node.NeedEne, time.Now())
		s.pushLifeEne(pl)
		if m.node.NeedEne > 0 {
			s.lifeTipInts(pl, gatherTipEneCost, int64(m.node.NeedEne))
		}
	}
	if catalog != nil {
		for _, id := range lifeGatherYields(catalog, m.node) {
			s.grantGatherItem(pl, id, 1)
		}
		if special := lifeGatherSpecial(catalog, m.node); special != "" {
			s.grantGatherItem(pl, special, 1)
		}
		s.lifeGainExp(pl, m.jobIdx, m.node.NpcType)
	}
	// 读条期间被别人采空的话这里就不再触发；否则本人这一下采空的排消失。
	pl.npcMu.Lock()
	scene := pl.npcScene
	pl.npcMu.Unlock()
	if f := s.existingFighter(m.scene, m.objectID); scene == m.scene && f != nil {
		f.mu.Lock()
		empty := !f.dead && f.gather != nil && f.gather.left <= 0
		f.mu.Unlock()
		if empty {
			s.exhaustGatherNode(f)
		}
	}
	s.sendRoleSave(pl)
	s.trace("life gather: %s 采集完成 client=%d", m.node.ConfigID, pl.Conn1)
}

// cancelGather 打断采集（位移超距 / 换场）：收动作、摘挂件、关读条，退还次数、不给东西。
func (s *Server) cancelGather(pl *Player, reason string) bool {
	m := pl.life.mining
	if m == nil {
		return false
	}
	pl.life.mining = nil
	s.sendLifeActionEnd(pl)
	s.refundGather(pl, m.scene, m.objectID)
	s.trace("life gather: %s 采集打断（%s）client=%d", m.node.ConfigID, reason, pl.Conn1)
	return true
}

// exhaustGatherNode 采集空：战斗体进死亡态（不发死亡帧——客户端看到的就是原样，1 秒
// 后 0x0E 撤掉），隔刷新间隔回场。
func (s *Server) exhaustGatherNode(f *npcFighter) {
	f.mu.Lock()
	if f.dead {
		f.mu.Unlock()
		return
	}
	f.hp = 0
	killNpcLocked(f, combatNow())
	deathSeq := f.deathSeq
	f.mu.Unlock()
	s.markNpcDead(f, true)
	spawn := f.spawn
	s.after(gatherVanishDelay, func() { s.npcCorpseRemove(f, deathSeq) })
	if spawn.Once {
		s.after(gatherVanishDelay, func() { s.releaseDynamic(spawn.ObjectID, false) }) // gm life node：采空即注销
		s.trace("life gather: %s 采空，一次性对象注销", spawn.ConfigID)
		return
	}
	delay := npcRespawnDelayWithKeep(f, gatherVanishDelay)
	if delay > 0 {
		s.after(delay, func() { s.npcRespawn(f, deathSeq) })
	}
	s.trace("life gather: %s 采空，%s 后回场", spawn.ConfigID, refreshText(delay))
}

// sendLifeActionEnd 采集 / 钓鱼收动作：摘挂件、LogicState 回落 + State=""、关读条。
func (s *Server) sendLifeActionEnd(pl *Player) {
	s.setLifeEffect(pl, "")
	s.sendLootCloseProps(pl)
	if frame, err := entergen.CustomMessageFrame(serverEndCurse, entergen.CustomString("")); err == nil {
		s.sendToClient(pl, frame)
	}
}

// setLifeEffect 切换玩家身上的生活工具挂件（309 通道：先删旧再建新；空＝只删）。
func (s *Server) setLifeEffect(pl *Player, effect string) {
	if pl.life.effect == effect {
		return
	}
	if pl.life.effect != "" {
		s.sendLifeEffect(pl, pl.life.effect, false)
		pl.life.effect = ""
	}
	if effect != "" {
		s.sendLifeEffect(pl, effect, true)
		pl.life.effect = effect
	}
}

// enterGenSpyValues 309 的参数体（不含消息号）：[1, "<obj>-<own>", 特效名, 增删]。
func enterGenSpyValues(pl *Player, effect string, add bool) []entergen.CustomValue {
	flag := int32(0)
	if add {
		flag = 1
	}
	ident := pl.wireIdent().orFixed()
	return []entergen.CustomValue{
		entergen.CustomInt(1), entergen.CustomString(fmt.Sprintf("%d-%d", ident.objectID, ident.ownerID)),
		entergen.CustomString(effect), entergen.CustomInt(flag),
	}
}

func (s *Server) sendLifeEffect(pl *Player, effect string, add bool) {
	frame, err := entergen.CustomMessageFrame(serverSpyMsg, enterGenSpyValues(pl, effect, add)...)
	if err != nil {
		s.trace("life: 挂件帧编码失败 client=%d: %v", pl.Conn1, err)
		return
	}
	s.sendToClient(pl, frame)
}

// ---- 采集点行的取值回落 ----

func lifeGatherRange(node lifedata.GatherNode) float64 {
	if node.Range > 0 {
		return node.Range
	}
	return gatherDefaultRange
}

func lifeGatherChannel(node lifedata.GatherNode) time.Duration {
	if node.ChannelMS > 0 {
		return time.Duration(node.ChannelMS) * time.Millisecond
	}
	return gatherDefaultChannel
}

func lifeGatherAction(node lifedata.GatherNode) string {
	if node.Action != "" {
		return node.Action
	}
	return "interact006"
}

func lifeNodeRefresh(node lifedata.GatherNode) time.Duration {
	if node.RefreshMS > 0 {
		return time.Duration(node.RefreshMS) * time.Millisecond
	}
	return gatherNodeRefreshDefault
}

// newGatherNodeState 一轮刷新的次数簿记（总量＝「最多可采集次数」，没给按 1）。
func newGatherNodeState(node lifedata.GatherNode) *gatherNodeState {
	left := int(node.MaxCount)
	if left <= 0 {
		left = 1
	}
	return &gatherNodeState{left: left, takers: map[uint64]int{}}
}

// lifeGatherYields 一次采集稳得的采集物（各一件）：掉落表里有同名节按 CommonDrop，否则
// 按通式 <名>_<序号>npc01 → <名>_<序号>（矿脉另出矿石）。没有规则回空。
func lifeGatherYields(catalog *lifedata.Catalog, node lifedata.GatherNode) []string {
	if drop, ok := catalog.GatherDrop(node.ConfigID); ok && len(drop.Common) > 0 {
		return drop.Common
	}
	base, ok := strings.CutSuffix(strings.ToLower(node.ConfigID), "npc01")
	if !ok || strings.HasSuffix(base, "_") {
		return nil
	}
	if rest, mining := strings.CutPrefix(base, "kuangshi_"); mining {
		if _, err := strconv.Atoi(rest); err != nil {
			return nil
		}
		return []string{"kuangshi_1_" + rest, "ore_" + rest}
	}
	return []string{base}
}

// lifeGatherSpecial 稀有采集物（掉落表 SepcialDrop 的头一件，1/4 概率；没有回空）。
func lifeGatherSpecial(catalog *lifedata.Catalog, node lifedata.GatherNode) string {
	drop, ok := catalog.GatherDrop(node.ConfigID)
	if !ok || len(drop.Special) == 0 || lifeRand.Intn(4) != 0 {
		return ""
	}
	return drop.Special[0]
}

// lifeGainExp 一次采集给职业攒熟练度：本级需求的 GetExpPercent%（job.ini [config]），
// 攒到本级需求即到瓶颈（11856 提示去找导师），之后不再涨。
func (s *Server) lifeGainExp(pl *Player, jobIdx int, npcType int32) {
	catalog := s.lifeCatalog()
	if catalog == nil || jobIdx < 0 || jobIdx >= len(pl.roleState.Life.Jobs) {
		return
	}
	row := &pl.roleState.Life.Jobs[jobIdx]
	if row.NextExp <= 0 || row.Exp >= row.NextExp {
		return
	}
	gain := max(catalog.GatherExp(row.NextExp), 1)
	full := false
	if row.Exp += gain; row.Exp >= row.NextExp {
		row.Exp, full = row.NextExp, true
	}
	ident := pl.wireIdent().orFixed()
	if frame, err := entergen.LifeJobRowUpdateFrame(ident.objectID, ident.ownerID, jobIdx, *row); err == nil {
		s.sendToClient(pl, frame)
	}
	s.lifeTipPair(pl, gatherTipExp, lifeNameText(catalog, row.ID), int64(gain))
	if full {
		s.lifeTip(pl, gatherTipBottleneck)
	}
	if flavor := gatherFlavor[npcType]; flavor != "" && lifeFlavorChance > 0 && lifeRand.Intn(100) < lifeFlavorChance {
		s.lifeTip(pl, flavor)
	}
}

// grantGatherItem 采集物入包（11710 获得[道具]×N；放不下回 8909 背包已满）。
func (s *Server) grantGatherItem(pl *Player, configID string, amount int) {
	if !s.grantItemUnits(pl, configID, amount, "life gather", func(item rolestate.BagItem, id string) {
		s.pushBagRow(pl, item, id)
		s.lifeTipPair(pl, jobTipItemGain, id, int64(item.Amount))
	}) {
		s.sendLootBagFull(pl)
	}
}

// lifeEneSync 结算体力懒回复（rolestate.LifeEneTick），回了就推 Ene。
func (s *Server) lifeEneSync(pl *Player) {
	if _, gained := pl.roleState.LifeEneTick(time.Now()); gained > 0 {
		s.pushLifeEne(pl)
	}
}

// pushLifeEne 体力属性（Ene / MaxEne）。
func (s *Server) pushLifeEne(pl *Player) {
	if frame, err := playerPropertyFrame(pl,
		entergen.NamedProperty("Ene", entergen.Int32Value(pl.roleState.Life.Ene)),
		entergen.NamedProperty("MaxEne", entergen.Int32Value(rolestate.LifeEneMax)),
	); err == nil {
		s.sendToClient(pl, frame)
	} else {
		s.trace("life: 体力属性帧编码失败 client=%d: %v", pl.Conn1, err)
	}
}

func (s *Server) lifeIsVip(pl *Player) bool {
	return s.vipActiveOf(&pl.roleState, rolestate.VipTypeNormal)
}

// hasBagItem 背包里有没有这件（按 configID，大小写不敏感）。
func hasBagItem(pl *Player, configID string) bool {
	for i := range pl.roleState.BagItems {
		if strings.EqualFold(pl.roleState.BagItems[i].ConfigID, configID) {
			return true
		}
	}
	return false
}

// lifeOnMove 位移上报钩子（position.go absorbPlayerPosition，位置收编之后）：采集读条
// 偏离起采点打断；钓鱼离岸太远收竿。
func (s *Server) lifeOnMove(pl *Player, pos [4]float64) {
	if m := pl.life.mining; m != nil {
		if math.Hypot(pos[0]-m.anchor[0], pos[2]-m.anchor[2]) > gatherMoveCancelDist {
			s.cancelGather(pl, "移动")
		}
	}
	s.fishingOnMove(pl, pos)
}

// lifeLeaveScene 换场 / 下线：会话态直接清（客户端对象随 0x0C 重建，不发收尾帧）。换场
// 挂在 sceneNPCEnter，下线挂在 playerLeave。
func (s *Server) lifeLeaveScene(pl *Player) {
	pl.life.mining = nil
	pl.life.fishing = nil
	pl.life.effect = ""
}

// lifeTipPair m1 [2, 编号, 串, 整数]——「获得[道具]×N」「{job}心得提升N点」这种一带串
// 一带数的文案（官服 8910 的 amount 参也是整型）。
func (s *Server) lifeTipPair(pl *Player, code, text string, number int64) {
	if frame, err := entergen.CustomMessageFrame(1, enterGenTipValues(code,
		entergen.CustomString(text), entergen.CustomInt(int32(number)))...); err == nil {
		s.sendToClient(pl, frame)
	}
}

// lifeTipInts m1 [2, 编号, 整数…]（{@0:ToInt} 这类占位）。
func (s *Server) lifeTipInts(pl *Player, code string, numbers ...int64) {
	values := make([]entergen.CustomValue, 0, len(numbers))
	for _, n := range numbers {
		values = append(values, entergen.CustomInt(int32(n)))
	}
	if frame, err := entergen.CustomMessageFrame(1, enterGenTipValues(code, values...)...); err == nil {
		s.sendToClient(pl, frame)
	}
}

func enterGenTipValues(code string, args ...entergen.CustomValue) []entergen.CustomValue {
	return append([]entergen.CustomValue{entergen.CustomInt(2), entergen.CustomString(code)}, args...)
}

// ---- GM ----

// gmLifeNode gm life node [采集点ID]：在玩家面前生成一个采集点（缺省铁矿；一次性
// 对象、只有一次可采——采空即注销）。
func (s *Server) gmLifeNode(nc net.Conn, pl *Player, configID string) {
	spawn, err := s.spawnGatherNode(pl, configID)
	if err != nil {
		fmt.Fprintf(nc, ">gm life node: %v\r", err)
		return
	}
	fmt.Fprintf(nc, ">gm life node: %s（%s）已生成在面前 obj=%X（%.1f, %.1f, %.1f）——点它采集\r",
		spawn.ConfigID, spawn.Template["Name"], spawn.ObjectID, spawn.X, spawn.Y, spawn.Z)
}

// spawnGatherNode 按模板 ID 在玩家面前生成一个采集点（物化帧即时下发，只有本人看得
// 见；一次性对象，只剩一次可采）。
func (s *Server) spawnGatherNode(pl *Player, configID string) (npcfeed.Spawn, error) {
	root := npcfeed.ResolveRoot()
	if root == "" {
		return npcfeed.Spawn{}, fmt.Errorf("NPC 数据根缺席")
	}
	templates, combat, err := npcfeed.LoadStore(root)
	if err != nil {
		return npcfeed.Spawn{}, err
	}
	spawn, err := npcfeed.SpawnFromTemplate(templates, combat, configID, nil, nil, 0, 0, 0, 0, 0)
	if err != nil {
		return npcfeed.Spawn{}, fmt.Errorf("模板 %s 缺席: %w", configID, err)
	}
	if !npcfeed.IsGatherScript(spawn.Script, spawn.Template) {
		return npcfeed.Spawn{}, fmt.Errorf("模板 %s 不是采集物（script=%s NpcType=%s）",
			configID, spawn.Script, spawn.Template["NpcType"])
	}
	owner := persistKey(pl.Conn1, pl.Conn2)
	pl.npcMu.Lock()
	scene, pos := pl.npcScene, pl.roleState.Position
	entered := pl.npcVisible != nil
	pl.npcMu.Unlock()
	if scene == "" || !entered {
		return npcfeed.Spawn{}, fmt.Errorf("角色尚未进入场景")
	}
	x, z, orient := dummySpot(pos, 0, 1)
	spawn.X, spawn.Y, spawn.Z, spawn.Orient = x, float32(pos[1]), z, orient
	spawn.Gather, spawn.Once = true, true
	if catalog := s.lifeCatalog(); catalog != nil {
		if node, ok := catalog.Node(configID); ok {
			spawn.Refresh = lifeNodeRefresh(node)
		}
	}
	if spawn.ObjectID, spawn.OwnerID, err = s.allocDynamicIdent(scene); err != nil {
		return npcfeed.Spawn{}, err
	}
	frames, err := npcfeed.Frames([]npcfeed.Spawn{spawn}, npcForm())
	if err != nil {
		return npcfeed.Spawn{}, err
	}
	pl.npcMu.Lock()
	if pl.npcScene != scene || pl.npcVisible == nil {
		pl.npcMu.Unlock()
		return npcfeed.Spawn{}, fmt.Errorf("角色已离开场景")
	}
	s.dynamic.add(&dynamicObject{spawn: spawn, owner: owner, scene: scene})
	pl.npcVisible[spawn.ObjectID] = true
	pl.npcMu.Unlock()
	if f := s.fighterFor(scene, spawn); f != nil { // 一次性：只剩一次可采
		f.gather = &gatherNodeState{left: 1, takers: map[uint64]int{}}
	}
	for _, frame := range frames {
		s.sendToClient(pl, frame)
	}
	s.trace("gm life node: client=%d scene=%s spawned %s obj=%X", pl.Conn1, scene, spawn.ConfigID, spawn.ObjectID)
	return spawn, nil
}

// gmLifeNear gm life near [米]：附近的采集点（序号｜名｜configID｜距离｜坐标｜剩余
// 次数），按距离升序。
func (s *Server) gmLifeNear(nc net.Conn, pl *Player, radius float64) {
	pl.npcMu.Lock()
	scene := pl.npcScene
	pl.npcMu.Unlock()
	if scene == "" {
		fmt.Fprint(nc, ">gm life near: 角色尚未进入场景\r")
		return
	}
	catalog := s.sceneNPCCatalog(scene)
	catalog.combatMu.Lock()
	spawns := append([]npcfeed.Spawn(nil), catalog.spawns...)
	catalog.combatMu.Unlock()
	// 本人生成的（gm life node）不在静态目录里，一并列入。
	spawns = append(spawns, s.dynamic.ownedSpawns(persistKey(pl.Conn1, pl.Conn2), scene)...)
	pos := pl.roleState.Position
	type row struct {
		d     float64
		spawn npcfeed.Spawn
	}
	var rows []row
	for _, spawn := range spawns {
		if !spawn.Gather {
			continue
		}
		if d := math.Hypot(pos[0]-float64(spawn.X), pos[2]-float64(spawn.Z)); d <= radius {
			rows = append(rows, row{d, spawn})
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].d < rows[j].d })
	fmt.Fprintf(nc, ">gm life near: %s 半径 %.0f 米内 %d 个采集点（场景目录共 %d 个）\r", scene, radius, len(rows), catalog.stats.Gathers)
	for i, r := range rows {
		if i >= chestGMNearLines {
			fmt.Fprintf(nc, ">…其余 %d 个略\r", len(rows)-chestGMNearLines)
			break
		}
		spawn := r.spawn
		fmt.Fprintf(nc, ">%d｜%s｜%s｜%.0f 米｜%.1f %.1f %.1f｜%s\r",
			i+1, spawn.Template["Name"], spawn.ConfigID, r.d, spawn.X, spawn.Y, spawn.Z,
			s.gatherStateText(scene, spawn))
	}
}

// gatherStateText 采集点此刻的状态（GM 读数）：采空待消失 / 剩 N 次 / 没动过＝满。
func (s *Server) gatherStateText(scene string, spawn npcfeed.Spawn) string {
	f := s.existingFighter(scene, spawn.ObjectID)
	if f == nil {
		return "满"
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case f.dead:
		return "采空"
	case f.gather != nil:
		return fmt.Sprintf("剩 %d 次", f.gather.left)
	}
	return "满"
}

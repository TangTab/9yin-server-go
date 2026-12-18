package fssoloworld

// cloneentry.go 副本客户端入口（设计书 §3.2/§7.1/§7.2/§7.5；M4；2026-12-08
// 按官服「江湖禁地-暮色」抓包修订进本链路——读条 / 0x0B 七属性 / 362 单推）：
//
//	点 CloneDoor（op0x07 首段分流）→ 214 custom_show_clone_menu
//	  （NPC PERSISTID＋配置串＋cnt/fun×4；cnt≤0 的档不显示，A7＝人数口径）
//	C2S 112 [112, NPC 对象, 难度] → 校验（NPC 在场且是 CloneDoor／档开放
//	  （感知补位覆盖层）／实力）→ 215 关菜单（先关再切图——窗体每秒
//	  GetSceneObj 校验，场景先拆会拿陈旧 PERSISTID；官服 84 列表路径不发）
//	C2S 84 [84, 4, 配置串, 难度] 列表进入（校验同上，无 NPC 对象一步）
//	C2S 84 [84, 5] 离开：不在场内零应答
//	读条（官服形）：门槛全过 → m25 [3000,'flow_prepare','transclone_flow']
//	  → 约 3 秒后服务端自发 m26 才切图（客户端无确认；cloneFlowDuration
//	  包级变量，测试可调短）。读条在途再点进本拒绝。
//	倒计时（官服形）：0x0B 之后、玩家 0x0D 之前推 Time_Limit_Form_Rec 行 0
//	  （全局域，第 6 列＝1，不配 250），全程只推这一次、不重推（暮色抓包
//	  §三差异 6——重入簇尾首推 / stage_main 重推两套已撤）。时间基准 m2
//	  custom_asyn_time 随就绪信息簇（entergen.ReadyInfoFrames）下发。
//
// 门槛复核用感知覆盖层的 gate（clonedata.LevelOpen 只看磁盘行——draft
// 覆盖层加 / 删的补位行这里要看得见）。

import (
	"encoding/binary"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clonedata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/npcdata"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
)

// C2S 消息号（client_custom_define.lua）。
const (
	clientCustomEntryClone  int32 = 112 // ENTRY_CLONE [112, NPC 对象, 难度]
	clientCustomRandomClone int32 = 84  // RANDOM_CLONE_SCENE [84, 子令, …]（4 进 / 5 离）
)

// cloneFlowDuration 进本读条时长（官服实测约 3.04 秒；包级变量：测试调短）。
var cloneFlowDuration = rule.Duration("Clone", "FlowDuration", "MS", 3*time.Second, "进本读条时长（官服实测约 3 秒）")

// cloneFlowState 一次读条在途（player.cloneFlow 挂点；m26 到点或断线摘除）。
type cloneFlowState struct {
	def    *clonedata.Definition
	level  int
	resume int
	source string
	at     time.Time
}

// ---- 入口 NPC → 菜单 ----

// cloneDoorDefinition 入口 NPC 的副本配置：模板 ID 形如 CloneDoorNpc00029，
// 尾号＝scenes.ini 节号 → Config 基名 → 副本定义（§4.2）。解析不出 nil。
func (s *Server) cloneDoorDefinition(configID string) *clonedata.Definition {
	i := len(configID)
	for i > 0 && configID[i-1] >= '0' && configID[i-1] <= '9' {
		i--
	}
	if i == len(configID) {
		return nil
	}
	idx := atoiDefault(configID[i:], -1)
	if idx <= 0 {
		return nil
	}
	base, ok := npcdata.SceneBaseOfIndex(npcfeed.ResolveRoot(), idx)
	if !ok || base == "" {
		return nil
	}
	return s.cloneCatalog().ByDir(base)
}

// cloneDoorMenu 点击 CloneDoor → 214。四个档里一个都不开的场景不发帧
// （客户端会弹空菜单）。返回是否已消费这次点击。
func (s *Server) cloneDoorMenu(pl *Player, spawn npcfeed.Spawn) bool {
	def := s.cloneDoorDefinition(spawn.ConfigID)
	if def == nil {
		s.trace("clone door: %s 尾号解析不到副本配置 client=%d", spawn.ConfigID, pl.Conn1)
		return true
	}
	power := s.powerLevelOf(pl).Level
	var pairs [8]int32
	any := false
	for lv := 1; lv <= 4; lv++ {
		open, why := s.cloneLevelOpen(def, lv)
		if open && int(power) >= def.Levels[lv].PowerLevel {
			pairs[2*(lv-1)] = int32(s.cloneCatalog().MaxPlayersOf(def, lv))
			any = true
		} else if open {
			s.trace("clone door: %s 档%d 实力 %d < %d client=%d", def.Dir, lv,
				power, def.Levels[lv].PowerLevel, pl.Conn1)
		} else {
			s.trace("clone door: %s 档%d 不开放（%s）client=%d", def.Dir, lv, why, pl.Conn1)
		}
		pairs[2*(lv-1)+1] = int32(lv)
	}
	if !any {
		return true
	}
	frame, err := entergen.CloneMenuFrame(spawn.ObjectID, spawn.OwnerID, def.Config, pairs)
	if err != nil {
		s.trace("clone door: 菜单帧编码失败 %s: %v", def.Dir, err)
		return true
	}
	s.sendToClient(pl, frame)
	s.trace("clone door: %s (%s) 菜单 cnt/fun=%v client=%d", spawn.ConfigID, def.Dir, pairs, pl.Conn1)
	return true
}

// ---- 门槛（感知覆盖层） ----

// cloneLevelOpen 开放门槛（§6.3）：clonedata.LevelOpen 的同款判据，但补位
// 行的来处经 s.cloneFillRowOf（覆盖层 draft 行直接生效、被删的行不算——
// A19；磁盘行仍是兜底）。
func (s *Server) cloneLevelOpen(def *clonedata.Definition, level int) (bool, string) {
	if def == nil {
		return false, "unknown config"
	}
	if level < 1 || level > 4 || def.Levels[level] == nil {
		return false, "bad level"
	}
	if len(def.Levels[level].Cols) == 0 {
		return false, "关链缺席（clonecolset 无该档）"
	}
	if def.Entry == nil {
		return false, "无入口门落点（door_data）"
	}
	if def.Levels[level].PowerLevel >= 200 {
		return false, "该档未开放（cloneinfo 门槛 200）"
	}
	for _, col := range def.Levels[level].Cols {
		if col.Boss == "" {
			return false, "关 " + col.ID + " 关链没写 Boss"
		}
		if s.cloneCatalog().BossOrigin(def.Dir, col.Boss, level) != "placed" &&
			s.cloneFillRowOf(def.Dir, col.Boss, level) == nil {
			return false, "关 " + col.ID + " 的 Boss " + col.Boss + " 无来处（不在摆放、无补位行）"
		}
	}
	return true, ""
}

// ---- C2S ----

// handleEntryClone C2S 112 [112, NPC 对象, 难度]：NPC 对象是授权边界——
// 只收「玩家当前场景里在场、且模板是 CloneDoor」的对象（只给难度不校验
// 对象＝从任何地方都能进任何本）。
func (s *Server) handleEntryClone(pl *Player, message entergen.CustomInbound) {
	if !s.requireRoleState(pl, clientCustomEntryClone) {
		return
	}
	if len(message.Values) < 3 || message.Values[1].Type != 8 {
		s.trace("clone entry reject: expected npc object + difficulty client=%d", pl.Conn1)
		return
	}
	obj := binary.LittleEndian.Uint32(message.Values[1].Raw[:4])
	own := binary.LittleEndian.Uint32(message.Values[1].Raw[4:])
	fun, ok := message.Values[2].ExactInt32()
	if !ok || fun < 1 || fun > 4 {
		s.trace("clone entry reject: bad difficulty client=%d", pl.Conn1)
		return
	}
	pl.npcMu.Lock()
	scene := pl.npcScene
	pl.npcMu.Unlock()
	spawn, found := s.findNPCSpawn(scene, obj)
	if !found || spawn.OwnerID != own || !strings.EqualFold(spawn.Script, "CloneDoor") {
		s.trace("clone entry reject: object=%d-%d 不是本场景的 CloneDoor client=%d", obj, own, pl.Conn1)
		return
	}
	def := s.cloneDoorDefinition(spawn.ConfigID)
	if def == nil {
		s.trace("clone entry reject: %s 尾号解析不到副本配置 client=%d", spawn.ConfigID, pl.Conn1)
		return
	}
	s.cloneEnterFromClientOpt(pl, def, int(fun), "custom 112", true)
}

// handleRandomClone C2S 84 [84, 子令, …]：4＝列表进入（配置串＋难度），
// 5＝离开（不在场内零应答）。
func (s *Server) handleRandomClone(pl *Player, message entergen.CustomInbound) {
	if !s.requireRoleState(pl, clientCustomRandomClone) {
		return
	}
	if len(message.Values) < 2 {
		return
	}
	sub, ok := message.Values[1].ExactInt32()
	if !ok {
		return
	}
	switch sub {
	case 4:
		if len(message.Values) < 4 || message.Values[2].Type != 6 {
			s.trace("clone 84-4 reject: expected config + difficulty client=%d", pl.Conn1)
			return
		}
		def := s.cloneCatalog().ByConfig(message.Values[2].Text)
		fun, ok := message.Values[3].ExactInt32()
		if def == nil {
			s.trace("clone 84-4 reject: unknown config %q client=%d", message.Values[2].Text, pl.Conn1)
			return
		}
		if !ok || fun < 1 || fun > 4 {
			s.trace("clone 84-4 reject: bad difficulty %d client=%d", fun, pl.Conn1)
			return
		}
		s.cloneEnterFromClient(pl, def, int(fun), "custom 84-4")
	case 5:
		if pl.cloneInst == nil {
			return // 不在场内零应答（§7.2）
		}
		if err := s.cloneLeave(pl, "custom 84-5"); err != nil {
			s.trace("clone 84-5 leave failed client=%d: %v", pl.Conn1, err)
		}
	default:
		s.trace("clone 84 unhandled sub=%d client=%d", sub, pl.Conn1)
	}
}

// cloneGateTip 门槛不过的系统提示 m1 [2, 文案号]（systeminfo.idres：
// 30013＝「当前难度尚未开放。」/ 80276＝「对不起，你实力不足，无法接取！」）。
func (s *Server) cloneGateTip(pl *Player, key string) {
	s.cloneGateTipValues(pl, key)
}

// cloneGateTipValues m1 [2, 文案号, 串参…]——官服带参形：4501（不是队长）
// / 15901（进度保存成功，参数＝配置串，暮色抓包 §三/§八）。messageID 由
// CustomMessageFrame 自身前置，这里只给参数。
func (s *Server) cloneGateTipValues(pl *Player, key string, args ...string) {
	values := []entergen.CustomValue{entergen.CustomInt(2), entergen.CustomString(key)}
	for _, arg := range args {
		values = append(values, entergen.CustomString(arg))
	}
	if frame, err := entergen.CustomMessageFrame(1, values...); err == nil {
		s.sendToClient(pl, frame)
	}
}

// cloneEnterFromClient 两条入口共用的进本执行器（§7.1 校验链＋官服读条）：
// 已在实例 / 读条在途拒；档开放（覆盖层感知）不过回 m1；实力不过回 m1；
// 过 → m25 读条 → cloneFlowDuration 后 m26 ＋ cloneEnterResume（closeMenu
// ＝112 菜单路径切图前先关菜单；84 列表路径官服全程不发 215）。
func (s *Server) cloneEnterFromClient(pl *Player, def *clonedata.Definition, level int, source string) {
	s.cloneEnterFromClientOpt(pl, def, level, source, false)
}

// cloneEnterFromClientOpt cloneEnterFromClient 的带参形（112 菜单路径关菜单）。
func (s *Server) cloneEnterFromClientOpt(pl *Player, def *clonedata.Definition, level int, source string, closeMenu bool) {
	if pl.cloneInst != nil {
		s.trace("clone entry reject: 已在实例 %s 里 client=%d", pl.cloneInst.key, pl.Conn1)
		return
	}
	if pl.cloneFlow != nil {
		s.trace("clone entry reject: 进本读条在途 client=%d", pl.Conn1)
		return
	}
	if open, why := s.cloneLevelOpen(def, level); !open {
		s.trace("clone entry reject %s 档%d: %s client=%d", def.Dir, level, why, pl.Conn1)
		s.cloneGateTip(pl, "30013")
		return
	}
	if need := def.Levels[level].PowerLevel; int(s.powerLevelOf(pl).Level) < need {
		s.trace("clone entry reject %s 档%d: 实力 %d < %d client=%d", def.Dir, level,
			s.powerLevelOf(pl).Level, need, pl.Conn1)
		s.cloneGateTip(pl, "80276")
		return
	}
	dest, ok := s.cloneSceneDestination(def.Dir)
	if !ok || dest.Position == [4]float64{} {
		s.trace("clone entry reject %s: 无入口落点 client=%d", def.Dir, pl.Conn1)
		return
	}
	// 检查点与日次数（§6.4）：有未过期行 → 续打不扣次；没有 → 新开扣次
	//（超限拒绝）。
	resume, ok2 := s.cloneRecEnter(pl, def, level)
	if !ok2 {
		s.trace("clone entry reject %s 档%d: 今日次数已满 client=%d", def.Dir, level, pl.Conn1)
		s.cloneGateTip(pl, "15900")
		return
	}
	// 112 菜单路径先关菜单再切图（参考仓教训，§3.2；官服 84 路径不发）。
	if closeMenu {
		if frame, err := entergen.CloneMenuCloseFrame(); err == nil {
			s.sendToClient(pl, frame)
		}
	}
	// 官服读条：m25 → cloneFlowDuration → m26 → 切图（客户端无确认）。
	flow, err := entergen.CustomMessageFrame(entergen.ServerCustomBeginCurse,
		entergen.CustomInt(3000), entergen.CustomString("flow_prepare"), entergen.CustomString("transclone_flow"))
	if err != nil {
		s.trace("clone flow: m25 编码失败 client=%d: %v", pl.Conn1, err)
		return
	}
	s.sendToClient(pl, flow)
	state := &cloneFlowState{def: def, level: level, resume: resume, source: source, at: time.Now()}
	pl.cloneFlow = state
	s.trace("clone flow: %s 档%d 读条 %s client=%d", def.Dir, level, cloneFlowDuration, pl.Conn1)
	s.afterReal(cloneFlowDuration, func() {
		s.onEventLoop(func() {
			if pl.cloneFlow != state {
				return // 已被断线 / 后续请求摘除
			}
			pl.cloneFlow = nil
			if end, err := entergen.CustomMessageFrame(entergen.ServerCustomEndCurse); err == nil {
				s.sendToClient(pl, end)
			}
			if err := s.cloneEnterResume(pl, dest, state.level, state.resume, state.source); err != nil {
				s.trace("clone enter failed %s 档%d client=%d: %v", state.def.Dir, state.level, pl.Conn1, err)
			}
		})
	})
}

// ---- 倒计时（§7.5；官服形：进场单推） ----

// cloneStartTimer 推倒计时行（全局域 Time_Limit_Form_Rec 行 0；进场簇里
// 0x0B 之后、玩家 0x0D 之前调）。官服全程只推一次、不配 250、通关不撤
// （暮色抓包 §三；本服离开 / 通关仍撤行——离开行为官服没拍到）。deadline
// ＝进本时刻＋Timer 秒。
func (s *Server) cloneStartTimer(pl *Player, inst *cloneInstance) {
	if inst == nil || inst.def == nil || inst.def.Limit == nil || !pl.haveRoleState || inst.timerRow {
		return
	}
	limit := inst.def.Limit
	deadline := inst.enterAt.Add(time.Duration(limit.Timer) * time.Second)
	frame, err := entergen.CloneTimeLimitRowFrame(limit.Section, limit.Title, limit.Timer, 1, deadline)
	if err != nil {
		s.trace("clone timer: 行编码失败 %s: %v", inst.key, err)
		return
	}
	s.sendToClient(pl, frame)
	inst.timerRow, inst.deadline = true, deadline
	s.trace("clone timer: %s 倒计时 %d 秒（%s）client=%d", inst.key, limit.Timer, limit.Section, pl.Conn1)
}

// cloneClearTimer 撤倒计时行＋刷新（通关 / 离开时；玩家还在场内才发得出）。
func (s *Server) cloneClearTimer(pl *Player, inst *cloneInstance) {
	if inst == nil || !inst.timerRow || pl == nil {
		return
	}
	s.sendToClient(pl, entergen.CloneTimeLimitRowDelFrame())
	if show, err := entergen.TimeLimitShowFrame(); err == nil {
		s.sendToClient(pl, show)
	}
	inst.timerRow = false
	s.trace("clone timer: %s 撤行 client=%d", inst.key, pl.Conn1)
}

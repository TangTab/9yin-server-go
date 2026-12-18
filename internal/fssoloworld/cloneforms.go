package fssoloworld

// cloneforms.go 副本场景三张表与场景属性的运行期助手（2026-12-08 官服
// 「江湖禁地-暮色」抓包落地；docs\official\暮色之村禁地进本与通关抓包定版.md
// §四/§五/§六）：
//
//	0x0F 五属性重推	进场就绪簇尾、记录行族之后（官服 +0.16 秒）
//	CloneUseTime 心跳	每 120 秒一条 0x0F（值 120、240…累进；实例销毁停）
//	365 prep_show	进本自动登记 Block* 前缀摆放（恒 held 不物化，客户端
//	                按行本地渲染挡板）；开闸＝删首行
//	363 计数行	加行＋m252、0x13 c2＋m252、完成删行（官服救援村民 0→5）
//	362 行 1 阶段计时	加行 / 删行后各发 m250（官服「惊动叶楼凯」700 秒）
//	148/149 战绩	通关递增（0x13 c1 / 对应难度列；行不在场先补 0x11）
//
// 都在事件循环上跑（进离场 / 死亡咽喉点 / 定时回调投递后），帧只发给
// 在实例场景里的在线成员。

import (
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
)

// cloneFrame （帧, err）二取一：err 非 nil 返回 nil（发送侧统一判 nil）。
func cloneFrame(frame []byte, err error) []byte {
	if err != nil {
		return nil
	}
	return frame
}

// cloneUseTimeInterval CloneUseTime 心跳周期（官服 120 秒一条）。
var cloneUseTimeInterval = rule.Duration("Clone", "UseTimeInterval", "MS", 120*time.Second, "CloneUseTime 心跳周期（官服 120 秒一条）")

// cloneInstSerialBase 0x0B ID / clone_rec_save c1 的实例序基（官服 2050＝
// 基 2000＋实例号 50；无数据源，按此口径）。
const cloneInstSerialBase = 2000

// cloneSceneInfoOf 实例 → 0x0B/0x0F 的三值（SourceID 按 scenes.ini 难度
// 变体节；Name＝cloneinfo Desc）。
func (s *Server) cloneSceneInfoOf(inst *cloneInstance) entergen.CloneSceneInfo {
	name := inst.dir
	if inst.def != nil && inst.def.Desc != "" {
		name = inst.def.Desc
	}
	return entergen.CloneSceneInfo{
		Name:     name,
		Config:   inst.config,
		Resource: inst.resource,
		ID:       int32(cloneInstSerialBase + inst.no),
		SourceID: uint16(s.cloneCatalog().SourceIDOf(inst.def, inst.level)),
		Level:    byte(inst.level),
	}
}

// cloneSceneEnterTail 进场就绪簇尾（sceneswitch.go reentryReady 末段）：
// 0x0F 五属性重推 → 预显示挡板行 365 → CloneUseTime 心跳起搏。
func (s *Server) cloneSceneEnterTail(pl *Player) {
	inst := pl.cloneInst
	if inst == nil || !strings.EqualFold(inst.resource, pl.roleState.Resource) {
		return
	}
	if frame, err := entergen.CloneScenePropFrame(entergen.CloneSceneInfoProps(s.cloneSceneInfoOf(inst))); err == nil {
		s.sendToClient(pl, frame)
	}
	s.clonePrepShowPush(pl, inst)
	s.cloneUseTimeStart(inst)
}

// clonePrepShowCollect 预显示挡板登记（cloneEnterResume 建实例后调）：
// 实例目录里 ConfigID 以 Block 开头的摆放进 prepRows（行序＝目录序）。
// 挡板由客户端按 365 行本地渲染（官服形：BlockClone003001 等四道门只在
// 记录里出现，不是服务端对象）——held 判定在 cloneApplyHolds（Block*
// 恒 held），开闸＝clonePrepShowShift。
func (s *Server) clonePrepShowCollect(inst *cloneInstance) {
	catalog := s.sceneNPCCatalog(inst.key)
	catalog.combatMu.Lock()
	defer catalog.combatMu.Unlock()
	for i := range catalog.spawns {
		if strings.HasPrefix(strings.ToLower(catalog.spawns[i].ConfigID), "block") {
			inst.prepRows = append(inst.prepRows, catalog.spawns[i])
		}
	}
}

// clonePrepShowPush 预显示挡板行（365）：Block* 前缀摆放逐行加（缩放先写
// 1.0 再 0x13 c6/c7/c8 补真实值——官服方言），行号＝prepRows 序。
func (s *Server) clonePrepShowPush(pl *Player, inst *cloneInstance) {
	for row, spawn := range inst.prepRows {
		frame, err := entergen.PrepShowRowFrame(uint16(row), spawn.ObjectID, spawn.OwnerID,
			spawn.ConfigID, spawn.X, spawn.Y, spawn.Z, spawn.Orient)
		if err != nil {
			s.trace("clone prepshow: 行编码失败 %s row=%d: %v", inst.key, row, err)
			continue
		}
		s.sendToClient(pl, frame)
		for _, col := range []int{6, 7, 8} {
			if grid, err := entergen.PrepShowScaleFrame(uint16(row), col, spawn.Scale[col-6]); err == nil {
				s.sendToClient(pl, grid)
			}
		}
	}
	if len(inst.prepRows) > 0 {
		s.trace("clone prepshow: %s 推 %d 道挡板 client=%d", inst.key, len(inst.prepRows), pl.Conn1)
	}
}

// clonePrepShowShift 开闸＝删首行（官服恒删行 0，行序上移；实例簿记同步）。
// 返回删掉的摆放（nil＝没有可开的闸）。
func (s *Server) clonePrepShowShift(inst *cloneInstance) *npcfeed.Spawn {
	if len(inst.prepRows) == 0 {
		return nil
	}
	spawn := inst.prepRows[0]
	inst.prepRows = inst.prepRows[1:]
	s.cloneSendMembers(inst, entergen.PrepShowRowDelFrame(0))
	s.trace("clone prepshow: %s 开闸 %s（余 %d）", inst.key, spawn.ConfigID, len(inst.prepRows))
	return &spawn
}

// cloneSendMembers 给实例里在场在线的成员发一帧。
func (s *Server) cloneSendMembers(inst *cloneInstance, frame []byte) {
	if frame == nil {
		return
	}
	for _, member := range inst.membersSnapshot() {
		if member.State != PlOnline || !strings.EqualFold(member.roleState.Resource, inst.resource) {
			continue
		}
		s.sendToClient(member, frame)
	}
}

// ---- CloneUseTime 心跳 ----

// cloneUseTimeStart 起搏（幂等）：每 cloneUseTimeInterval 一条 0x0F
// CloneUseTime（值累进），实例销毁停（cloneDestroyInstance 撤定时器）。
func (s *Server) cloneUseTimeStart(inst *cloneInstance) {
	if inst.useTimer != nil {
		return
	}
	inst.useTimer = time.AfterFunc(cloneUseTimeInterval, func() {
		s.onEventLoop(func() {
			inst.useTimer = nil
			if s.cloneInstanceOfKey(inst.key) != inst || len(inst.members) == 0 {
				return // 实例已销毁 / 已无人
			}
			inst.useTime += int64(cloneUseTimeInterval / time.Second)
			s.cloneSendMembers(inst, cloneFrame(entergen.CloneSceneUseTimeFrame(inst.useTime)))
			s.cloneUseTimeStart(inst)
		})
	})
}

// cloneStopTimers 停机撤销全部实例的心跳定时器（Server::Stop）：不撤的话 120 秒后
// 到点还会往成员发帧——测试里前一个用例的服务停了，它的心跳落进后一个用例的
// 帧捕获（TestUseBuffItemReadBar 偶发多一帧 0x0F 就是它）。
func (s *Server) cloneStopTimers() {
	s.cloneMu.Lock()
	defer s.cloneMu.Unlock()
	for _, inst := range s.cloneInsts {
		if inst.useTimer != nil {
			inst.useTimer.Stop()
			inst.useTimer = nil
		}
	}
}

// ---- 363 Count_Limit_Form_Rec ----

// cloneCountRow 一条计数行簿记（行号＝追加序；官服完成即删行）。
type cloneCountRow struct {
	Key   string
	Title string
	Cur   int
	Max   int
}

// cloneCountAdd 加计数行＋m252（已在该键上先删旧行）。title＝文案号。
func (s *Server) cloneCountAdd(inst *cloneInstance, key, title string, cur, max int) bool {
	for i := range inst.countRows {
		if strings.EqualFold(inst.countRows[i].Key, key) {
			s.cloneSendMembers(inst, entergen.CloneCountRowDelFrame(uint16(i)))
			inst.countRows = append(inst.countRows[:i], inst.countRows[i+1:]...)
			break
		}
	}
	row := cloneCountRow{Key: key, Title: title, Cur: cur, Max: max}
	inst.countRows = append(inst.countRows, row)
	s.cloneSendMembers(inst, cloneFrame(entergen.CloneCountRowFrame(uint16(len(inst.countRows)-1), key, title, cur, max)))
	s.cloneCountRefresh(inst)
	s.trace("clone count: %s 加行 %s %d/%d", inst.key, key, cur, max)
	return true
}

// cloneCountInc 计数＋delta：0x13 c2＋m252；到上限（官服「第 5 次同拍删行」）
// 或调用方显式 cloneCountRemove 时删行。返回新值（-1＝没有该键）。
func (s *Server) cloneCountInc(inst *cloneInstance, key string, delta int) int {
	for i := range inst.countRows {
		if !strings.EqualFold(inst.countRows[i].Key, key) {
			continue
		}
		inst.countRows[i].Cur += delta
		row := inst.countRows[i]
		if row.Cur >= row.Max {
			s.cloneSendMembers(inst, cloneFrame(entergen.CloneCountGridFrame(uint16(i), row.Cur)))
			s.cloneSendMembers(inst, entergen.CloneCountRowDelFrame(uint16(i)))
			inst.countRows = append(inst.countRows[:i], inst.countRows[i+1:]...)
			s.trace("clone count: %s %s 计满 %d/%d 删行", inst.key, key, row.Cur, row.Max)
			return row.Cur
		}
		s.cloneSendMembers(inst, cloneFrame(entergen.CloneCountGridFrame(uint16(i), row.Cur)))
		s.cloneCountRefresh(inst)
		return row.Cur
	}
	return -1
}

// cloneCountRemove 显式删计数行。
func (s *Server) cloneCountRemove(inst *cloneInstance, key string) bool {
	for i := range inst.countRows {
		if strings.EqualFold(inst.countRows[i].Key, key) {
			s.cloneSendMembers(inst, entergen.CloneCountRowDelFrame(uint16(i)))
			inst.countRows = append(inst.countRows[:i], inst.countRows[i+1:]...)
			return true
		}
	}
	return false
}

// cloneCountRefresh m252 计数窗刷新。
func (s *Server) cloneCountRefresh(inst *cloneInstance) {
	s.cloneSendMembers(inst, cloneFrame(entergen.CountLimitShowFrame()))
}

// ---- 362 行 1 阶段计时 ----

// cloneStageTimerAdd 阶段计时加行 1＋m250（官服「惊动叶楼凯」700 秒 /
// 「赵子亟狂暴」300 秒）。已在场先删再加。
func (s *Server) cloneStageTimerAdd(inst *cloneInstance, section string, title, seconds, tag int) bool {
	if inst.stageRow {
		s.cloneStageTimerDel(inst)
	}
	deadline := time.Now().Add(time.Duration(seconds) * time.Second)
	s.cloneSendMembers(inst, cloneFrame(entergen.CloneStageTimerRowFrame(section, title, seconds, tag, deadline)))
	inst.stageRow = true
	s.cloneSendMembers(inst, cloneFrame(entergen.TimeLimitShowFrame()))
	s.trace("clone stage timer: %s 加 %s %d 秒", inst.key, section, seconds)
	return true
}

// cloneStageTimerDel 撤阶段计时行 1＋m250。
func (s *Server) cloneStageTimerDel(inst *cloneInstance) bool {
	if !inst.stageRow {
		return false
	}
	s.cloneSendMembers(inst, entergen.CloneStageTimerRowDelFrame())
	inst.stageRow = false
	s.cloneSendMembers(inst, cloneFrame(entergen.TimeLimitShowFrame()))
	return true
}

// ---- 0x0F Progress（存档点） ----

// cloneProgressPush 存档点的 0x0F Progress（官服在 rec 147＋m1 15901 之后；
// 值＝已通关关数）。cloneAdvanceCol 每关都当存档点（本服无存档点表）。
func (s *Server) cloneProgressPush(inst *cloneInstance) {
	s.cloneSendMembers(inst, cloneFrame(entergen.CloneSceneProgressFrame(int32(inst.progress))))
}

// ---- 148 / 149 战绩 ----

// cloneChallengeIndexOf 战绩 148 里该配置的行号（-1＝无）。
func cloneChallengeIndexOf(state *rolestate.RoleState, config string) int {
	for i := range state.CloneChallenges {
		if strings.EqualFold(state.CloneChallenges[i].Config, config) {
			return i
		}
	}
	return -1
}

// clonePassLevelsIndexOf 战绩 149 里该配置的行号（-1＝无）。
func clonePassLevelsIndexOf(state *rolestate.RoleState, config string) int {
	for i := range state.ClonePassLevels {
		if strings.EqualFold(state.ClonePassLevels[i].Config, config) {
			return i
		}
	}
	return -1
}

// clonePassRecords 通关的战绩递增（cloneFinish 对每位成员调）：148 c1+1、
// 149 对应难度列 +1。进场已整推过两表——行在场走 0x13 逐格（官服形），
// 行不在场（本次首通）先补 0x11 整行。落档＋存档。
func (s *Server) clonePassRecords(pl *Player, inst *cloneInstance) {
	if !pl.haveRoleState || inst.def == nil {
		return
	}
	id := pl.wireIdent()
	config := inst.def.Config
	// 148：行在＝0x13 c1；不在＝0x11 补行（值直接就是 1）。
	if idx := cloneChallengeIndexOf(&pl.roleState, config); idx >= 0 {
		pl.roleState.CloneChallenges[idx].Count++
		s.sendToClient(pl, cloneFrame(entergen.CloneChallengeGridFrame(id.objectID, id.ownerID,
			uint16(idx), pl.roleState.CloneChallenges[idx].Count)))
	} else {
		pl.roleState.CloneChallenges = append(pl.roleState.CloneChallenges,
			rolestate.CloneChallenge{Config: config, Count: 1})
		idx := len(pl.roleState.CloneChallenges) - 1
		s.sendToClient(pl, cloneFrame(entergen.RecordAddRowTargetFrame(0, id.objectID, id.ownerID,
			entergen.CloneChallengeRecordIndex(), uint16(idx),
			entergen.CloneChallengeRowCells(config, 1, 0))))
	}
	// 149：同款，列＝难度。
	if idx := clonePassLevelsIndexOf(&pl.roleState, config); idx >= 0 {
		pl.roleState.ClonePassLevels[idx].Levels[inst.level-1]++
		s.sendToClient(pl, cloneFrame(entergen.ClonePassLevelsGridFrame(id.objectID, id.ownerID,
			uint16(idx), inst.level, pl.roleState.ClonePassLevels[idx].Levels[inst.level-1])))
	} else {
		var levels [4]int
		levels[inst.level-1] = 1
		pl.roleState.ClonePassLevels = append(pl.roleState.ClonePassLevels,
			rolestate.CloneSuccessLevel{Config: config, Levels: levels})
		idx := len(pl.roleState.ClonePassLevels) - 1
		s.sendToClient(pl, cloneFrame(entergen.RecordAddRowTargetFrame(0, id.objectID, id.ownerID,
			entergen.ClonePassLevelsRecordIndex(), uint16(idx),
			entergen.ClonePassLevelsRowCells(config, levels))))
	}
	s.sendRoleSave(pl)
}

package fssoloworld

// clonerecord.go 副本存档面（设计书 §6.4/§7.4；M5）：检查点行
//（clone_rec_save，官方 147——登录/重入随记录行族整推，见 entergen
// mount.go）、C2S 140（form_clone_guide 打开＝删全部行重推）、C2S 131
//（重置＝删行＋ResetCount+1）、每日次数（05:00 翻日，新开扣次、续打不扣）。
//
// 行号口径：客户端行号＝roleState.CloneRecs 切片序；一切增删改走
// 「0x12 删 ×旧行数 → 0x11 按新切片整推」的重发方言（与 140 同款，
// 参考仓 reset-refresh 镜像），重入簇的 MountSequenceFrames 也按切片序
// 整推——三处同序。

import (
	"strconv"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clonedata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
)

// C2S 消息号（client_custom_define.lua）。
const (
	clientCustomResetSaveClone   int32 = 131 // RESET_SAVE_CLONE [131, 配置串, 难度]
	clientCustomCaptainReset     int32 = 134 // CAPTAIN_RESET_SAVE_CLONE（队长重置，未做）
	clientCustomGetCloneLeaveMsg int32 = 140 // GET_LEAVE_TIME_CLONE（guide 打开刷新）
)

// cloneDailyLimit 每日新开上限（数据面无此表，缺省 3；§6.4）。
var cloneDailyLimit = rule.Int("Clone", "DailyLimit", "Value", 3, "副本每日新开上限（数据面无此表）")

// cloneMaxResetCount 重置次数上限（客户端 MAX_RESET_COUNT=7）。
var cloneMaxResetCount = rule.Int("Clone", "MaxResetCount", "Value", 7, "副本重置次数上限")

// cloneDayKey 每日次数的日键（05:00 翻日＝cloneaward_reset [Base]
// ResetTime=5,0：now-5h 的日期）。
func cloneDayKey(now time.Time) string {
	return now.Add(-5 * time.Hour).Format("2006-01-02")
}

// cloneRecIndexOf 存档切片里（配置, 难度）的下标（-1＝无）。
func cloneRecIndexOf(state *rolestate.RoleState, config string, level int) int {
	for i := range state.CloneRecs {
		if state.CloneRecs[i].Level == level && strings.EqualFold(state.CloneRecs[i].Config, config) {
			return i
		}
	}
	return -1
}

// cloneRecRepublish 重发全部检查点行：先按旧行数删光（行 0 反复删），再按
// 当前切片整推。
func (s *Server) cloneRecRepublish(pl *Player, oldCount int) {
	id := pl.wireIdent()
	for i := 0; i < oldCount; i++ {
		s.sendToClient(pl, entergen.CloneRecRowDelFrame(id.objectID, id.ownerID, 0))
	}
	for i, rec := range pl.roleState.CloneRecs {
		frame, err := entergen.CloneRecRowFrame(id.objectID, id.ownerID, uint16(i), rec, pl.Account)
		if err != nil {
			s.trace("clone rec: 行编码失败 %s/%d: %v", rec.Config, rec.Level, err)
			return
		}
		s.sendToClient(pl, frame)
	}
}

// cloneRecCount 当前行数（重发方言的旧行数参数）。
func cloneRecCount(pl *Player) int { return len(pl.roleState.CloneRecs) }

// cloneDailyCharge 新开扣日次数（续打不扣；§6.4）。翻日清零；超上限 false。
func (s *Server) cloneDailyCharge(pl *Player, def *clonedata.Definition, level int) bool {
	now := time.Now()
	day := cloneDayKey(now)
	if pl.roleState.CloneDailyDay != day {
		pl.roleState.CloneDailyDay = day
		pl.roleState.CloneDailyUsed = map[string]int{}
	}
	key := strings.ToLower(def.Config) + "|" + strconv.Itoa(level)
	used := pl.roleState.CloneDailyUsed[key]
	if used >= cloneDailyLimit {
		return false
	}
	if pl.roleState.CloneDailyUsed == nil {
		pl.roleState.CloneDailyUsed = map[string]int{}
	}
	pl.roleState.CloneDailyUsed[key] = used + 1
	return true
}

// cloneRecEnter 进本的检查点面（cloneEnterFromClient 过门槛后调）：有过期
// 行 → 续打（返回进度）；没有 → 扣日次数建新行（超限 false）。行帧不在这
// 里推——切图 0x0C 清玩家对象，重入簇的 MountSequenceFrames 会整推。
func (s *Server) cloneRecEnter(pl *Player, def *clonedata.Definition, level int) (resume int, ok bool) {
	now := time.Now()
	if idx := cloneRecIndexOf(&pl.roleState, def.Config, level); idx >= 0 {
		rec := &pl.roleState.CloneRecs[idx]
		if now.Unix() < rec.EnterAt+int64(entergen.CloneRecExpire/time.Second) {
			return rec.Progress, true // 续打：不扣日次数
		}
		// 过期（A5：7 天）：行删掉按新开走（行帧不用推——切图 0x0C 清
		// 玩家对象，重入簇整推的就是删后切片）。
		pl.roleState.CloneRecs = append(pl.roleState.CloneRecs[:idx], pl.roleState.CloneRecs[idx+1:]...)
		s.trace("clone rec: %s 档%d 检查点过期，按新开 client=%d", def.Dir, level, pl.Conn1)
	}
	if !s.cloneDailyCharge(pl, def, level) {
		return 0, false
	}
	pl.roleState.CloneRecs = append(pl.roleState.CloneRecs, rolestate.CloneRec{
		SceneID: def.SceneID, Config: def.Config, Level: level, Progress: 0, EnterAt: now.Unix(),
		Source: s.cloneCatalog().SourceIDOf(def, level), // 147 c0（官服 206；暮色抓包 §五）
	})
	s.trace("clone rec: %s 档%d 新开（日次数已扣）client=%d", def.Dir, level, pl.Conn1)
	return 0, true
}

// cloneRecAdvance 关推进的检查点更新（cloneAdvanceCol 里 progress++ 后调）：
// 同步行进度（实例序定格进 InstID）并重发；官服存档点另推 m1 15901
// 「进度保存成功」（暮色抓包 §八）。单人一期取实例首位成员。
func (s *Server) cloneRecAdvance(inst *cloneInstance) {
	var member *Player
	for _, pl := range inst.members {
		member = pl
		break
	}
	if member == nil || !member.haveRoleState {
		return
	}
	idx := cloneRecIndexOf(&member.roleState, inst.def.Config, inst.level)
	if idx < 0 {
		return
	}
	member.roleState.CloneRecs[idx].Progress = inst.progress
	member.roleState.CloneRecs[idx].InstID = cloneInstSerialBase + inst.no // 147 c1（官服 2050）
	s.cloneRecRepublish(member, cloneRecCount(member))
	s.cloneGateTipValues(member, "15901", inst.def.Config)
	s.sendRoleSave(member)
}

// cloneRecDelete 删行（通关 / 131 重置）＋重发。
func (s *Server) cloneRecDelete(pl *Player, config string, level int, why string) {
	idx := cloneRecIndexOf(&pl.roleState, config, level)
	if idx < 0 {
		return
	}
	old := cloneRecCount(pl)
	pl.roleState.CloneRecs = append(pl.roleState.CloneRecs[:idx], pl.roleState.CloneRecs[idx+1:]...)
	s.cloneRecRepublish(pl, old)
	s.sendRoleSave(pl)
	s.trace("clone rec: 删 %s 档%d（%s）client=%d", config, level, why, pl.Conn1)
}

// ---- C2S ----

// handleCloneGuideRefresh C2S 140：form_clone_guide 打开时刷新——删全部行
// 再整推（剩余时间列推行时现算，正好借此刷新）。
func (s *Server) handleCloneGuideRefresh(pl *Player) {
	old := cloneRecCount(pl)
	s.cloneRecRepublish(pl, old)
	s.trace("clone rec: guide 刷新 %d 行 client=%d", len(pl.roleState.CloneRecs), pl.Conn1)
}

// handleCloneReset C2S 131 [131, 配置串, 难度]：人还在该副本里拒绝；有该行
// 且 ResetCount<7 → 删行、ResetCount+1（0x10 属性）、整推。
func (s *Server) handleCloneReset(pl *Player, message entergen.CustomInbound) {
	if len(message.Values) < 3 || (message.Values[1].Type != 6 && message.Values[1].Type != 7) {
		s.trace("clone reset reject: expected config + level client=%d", pl.Conn1)
		return
	}
	config := strings.TrimSpace(message.Values[1].Text)
	level, ok := message.Values[2].ExactInt32()
	if !ok || level < 1 || level > 4 {
		s.trace("clone reset reject: bad level client=%d", pl.Conn1)
		return
	}
	if inst := pl.cloneInst; inst != nil && strings.EqualFold(inst.def.Config, config) && inst.level == int(level) {
		s.trace("clone reset reject: 人还在该副本里 client=%d", pl.Conn1)
		return
	}
	if cloneRecIndexOf(&pl.roleState, config, int(level)) < 0 {
		s.trace("clone reset ignore: %s 档%d 没有检查点 client=%d", config, level, pl.Conn1)
		return
	}
	if pl.roleState.CloneResetCount >= cloneMaxResetCount {
		s.trace("clone reset reject: ResetCount 已到上限 %d client=%d", cloneMaxResetCount, pl.Conn1)
		s.cloneGateTip(pl, "30013")
		return
	}
	s.cloneRecDelete(pl, config, int(level), "C2S 131 重置")
	pl.roleState.CloneResetCount++
	if err := s.pushCloneResetCount(pl); err != nil {
		s.trace("clone reset: ResetCount 推送失败 client=%d: %v", pl.Conn1, err)
	}
	s.sendRoleSave(pl)
}

// pushCloneResetCount 0x10 属性 ResetCount（客户端读 7-它显示剩余）。
func (s *Server) pushCloneResetCount(pl *Player) error {
	frame, err := playerPropertyFrame(pl,
		entergen.NamedProperty("ResetCount", entergen.Int32Value(int32(pl.roleState.CloneResetCount))))
	if err != nil {
		return err
	}
	s.sendToClient(pl, frame)
	return nil
}

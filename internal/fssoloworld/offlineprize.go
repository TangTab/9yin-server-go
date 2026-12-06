// offlineprize.go 离线结算与领奖（设计书 §6.6 / §7.2–7.4；裁决 A4＝满
// 1 小时才结算）。化身期间累积全在 roleState.Offline；登录时 offlineSettle
// 折算成待领清单（113 列出、824 逐项领、818 当日奖励），入账走各系统既有
// 口径（修为 / 潜能 / 碎银 / 历练槽），登录资源批整推、不另发帧。
package fssoloworld

import (
	"sort"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// 离线奖励的 prizeID（form_offline_prize.lua 的读法：1 打工钱「文」拆两 /
// 2 历练 ÷1000 显示「点」/ 5 碎银「文」/ 9 自身属性只有文案 / 10 修为 /
// 11 潜能）。
const (
	offlinePrizeJobMoney = 1
	offlinePrizeLive     = 2
	offlinePrizeSuiYin   = 5
	offlinePrizeFaculty  = 10
	offlinePrizeHold     = 11
)

// offlineSettle 登录结算：把离线时长折成待领清单（幂等——Prizes 已有待领
// 项则跳过；化身在场时接管路径先存档，同一份 Offline 到这里）。返回是否
// 列了奖励（登录簇决定发不发 113）。
func (s *Server) offlineSettle(pl *Player, now time.Time) bool {
	off := pl.roleState.Offline
	if off == nil || len(off.Prizes) > 0 {
		return false // 没离过线 / 上次的还没领完（不重复折算）
	}
	if off.DownUnix == 0 {
		return false
	}
	catalog := s.offlineCatalogOf()
	if catalog == nil {
		return false
	}
	elapsed := now.Unix() - off.DownUnix
	threshold := int64(1)
	if n := catalog.Cfg().GenPrizeHours; n > 1 {
		threshold = int64(n)
	}
	if elapsed < threshold*3600 {
		return false // 不满门槛：不结算不弹窗（历练转化在化身 tick 已做）
	}
	hours := elapsed / 3600
	comp := catalog.Comp(int(pl.roleState.JingMaiState.PowerLevel))
	prizes := map[int]int64{}
	if v := int64(comp.Faculty) * hours; v > 0 {
		prizes[offlinePrizeFaculty] = v
	}
	if v := int64(comp.HoldFaculty) * hours; v > 0 {
		prizes[offlinePrizeHold] = v
	}
	if v := (comp.SuiYin + comp.YinZi) * hours; v > 0 {
		prizes[offlinePrizeSuiYin] = v
	}
	if v := int64(comp.LiveGroove) * hours; v > 0 {
		prizes[offlinePrizeLive] = v // 毫历练（113 显示 ÷1000）
	}
	if v := off.Points + off.Douceur; v > 0 {
		prizes[offlinePrizeJobMoney] = v
	}
	// 当日奖励（离线跨了自然日才有；一期口径＝一小时碎银，A7 的简版）＋
	// 每日日志文案从场景池随机。
	if offlineDayOf(off.DownUnix, now) != offlineDayOf(now.Unix(), now) && off.DailyPrize == 0 {
		off.DailyPrize = comp.SuiYin
		off.DailyDateUnix = offlineDayStart(now).Unix()
		if pool := catalog.DailyDescPool(off.JobScene); len(pool) > 0 {
			off.DailyDesc = pool[int(offlineRNG(pool, now.UnixNano()))%len(pool)]
		}
	}
	// 奇遇：5% 掷一次，奖品按实力档（设计书 §6.6 推断口径）。
	if off.AdventureKey == "" && offlineRoll100(now, 5) {
		level := int(pl.roleState.JingMaiState.PowerLevel / 25)
		if level > 8 {
			level = 8
		}
		if prize := catalog.Adventure(level); prize != "" {
			off.AdventureKey = "AD_000_001"
			off.AdventureDate = now.Unix()
			off.AdventurePrize = prize
		}
	}
	if len(prizes) == 0 && off.DailyPrize == 0 {
		return false
	}
	off.Prizes = prizes
	return true
}

// offlineLoginPush 登录就绪簇尾：三张记录表整推＋113 领奖窗。空档零帧。
func (s *Server) offlineLoginPush(pl *Player, now time.Time) int {
	off := pl.roleState.Offline
	id := pl.wireIdent()
	sent := 0
	catalog := s.offlineCatalogOf()
	// 记录 331：当前打工一行（空打工零帧——挂载帧已建空表）。
	if catalog != nil && off != nil && off.JobID != "" {
		if job, ok := catalog.Job(off.JobID); ok {
			if frame, err := entergen.OfflineJobRowFrame(id.objectID, id.ownerID,
				off.JobID, job.SceneID, job.WorkCloth, 1, uint32(job.NeedTime)); err == nil && frame != nil {
				s.sendToClient(pl, frame)
				sent++
			}
		}
	}
	// 记录 332 / 333：重建为当前一行 / 最近 30 条（登录时客户端表空，oldRows=0）。
	if off != nil {
		for _, f := range entergen.OfflineLogRebuildFrames(id.objectID, id.ownerID, 0, off, now) {
			s.sendToClient(pl, f)
			sent++
		}
		for _, f := range entergen.OfflineInteractRebuildFrames(id.objectID, id.ownerID, 0, off.InteractLog, now) {
			s.sendToClient(pl, f)
			sent++
		}
	}
	// 113 领奖窗（offlineSettle 已折算）。
	if s.offlinePrizeList(pl, now) {
		sent++
	}
	return sent
}

// offlinePrizeList 113：date（周期起始 TDateTime 整数）、offTime（小时）、
// 每项 [prizeID, 数量, 0]。空清单零帧。
func (s *Server) offlinePrizeList(pl *Player, now time.Time) bool {
	off := pl.roleState.Offline
	if off == nil || len(off.Prizes) == 0 {
		return false
	}
	offTime := now.Unix() - off.DownUnix
	if offTime < 0 {
		offTime = 0
	}
	offTime /= 3600
	// 周期起点（没走过 819 的掉线 / 崩端没有周期行）回落下线时刻——否则 113 的
	// date 是 1970，客户端日期比较会显示成上古周期。
	cycle := off.CycleStartUnix
	if cycle == 0 {
		cycle = off.DownUnix
	}
	date := int32(entergen.DateDouble(time.Unix(cycle, 0)))
	values := []entergen.CustomValue{
		entergen.CustomInt(date),
		entergen.CustomInt(int32(offTime)),
	}
	ids := make([]int, 0, len(off.Prizes))
	for id := range off.Prizes {
		ids = append(ids, id)
	}
	sortInts(ids)
	values = append(values, entergen.CustomInt(int32(len(ids))))
	for _, id := range ids {
		values = append(values,
			entergen.CustomInt(int32(id)),
			entergen.CustomInt64(off.Prizes[id]),
			entergen.CustomInt(0), // 第三值客户端不读
		)
	}
	if frame, err := entergen.CustomMessageFrame(serverCustomShowOfflinePrize, values...); err == nil {
		s.sendToClient(pl, frame)
		return true
	}
	return false
}

// handleOfflinePrize C2S 824 [prizeID]：待领集合内且未领 → 入账。重复领 /
// 不在集合静默丢弃（客户端按钮已置灰，服务端不回帧）。
func (s *Server) handleOfflinePrize(pl *Player, message entergen.CustomInbound) {
	if !s.requireRoleState(pl, clientCustomGetOfflinePrize) {
		return
	}
	off := pl.roleState.Offline
	if off == nil || len(message.Values) < 2 {
		return
	}
	prizeID := int(message.Values[1].Int32)
	amount, pending := off.Prizes[prizeID]
	if !pending || !off.Claim(prizeID) {
		return
	}
	switch prizeID {
	case offlinePrizeFaculty:
		pl.roleState.Faculty += int32(amount)
	case offlinePrizeHold:
		pl.roleState.HoldFaculty += int32(amount)
	case offlinePrizeSuiYin:
		pl.roleState.Money += amount
	case offlinePrizeJobMoney:
		pl.roleState.Money += amount
		off.Points, off.Douceur = 0, 0
	case offlinePrizeLive:
		addLiveGrooves(&pl.roleState, amount)
	}
	delete(off.Prizes, prizeID)
	s.sendFacultyState(pl)
	s.sendRoleSave(pl)
	s.trace("offline: %s 领离线奖励 %d ×%d", pl.Name, prizeID, amount)
}

// handleOfflineDailyPrize C2S 818：当日奖励入账＋清「领取」位（重推 332）。
func (s *Server) handleOfflineDailyPrize(pl *Player) {
	if !s.requireRoleState(pl, clientCustomOfflineDailyPrize) {
		return
	}
	off := pl.roleState.Offline
	if off == nil || off.DailyPrize <= 0 || off.DailyClaimed {
		return
	}
	off.DailyClaimed = true
	pl.roleState.Money += off.DailyPrize
	id := pl.wireIdent()
	for _, f := range entergen.OfflineLogRebuildFrames(id.objectID, id.ownerID, 1, off, time.Now()) {
		s.sendToClient(pl, f)
	}
	s.sendFacultyState(pl)
	s.sendRoleSave(pl)
	s.trace("offline: %s 领当日奖励 %d 文", pl.Name, off.DailyPrize)
}

// addLiveGrooves 毫历练进五级槽，槽满往下一档顺延（5 → 1），全满丢弃——离线
// 打工给的是五级历练（用户 12-06 口径；offline_config_level.ini 201 节全是
// LiveGrooveType=5，档位＝槽下标，见进度 §102）。
func addLiveGrooves(st *rolestate.RoleState, millis int64) {
	for i := grooveCount; i >= 1 && millis > 0; i-- {
		room := int64(grooveCap) - int64(st.LiveGrooves[i])
		if room <= 0 {
			continue
		}
		take := millis
		if take > room {
			take = room
		}
		st.LiveGrooves[i] += int32(take)
		millis -= take
	}
}

// offlineRoll100 百分比掷（时间种；奖励概率面，无需密码学）。
func offlineRoll100(now time.Time, percent int) bool {
	return int(now.UnixNano()%100) < percent
}

func sortInts(v []int) { sort.Ints(v) }

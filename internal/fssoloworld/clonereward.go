package fssoloworld

// clonereward.go 副本奖励（设计书 §九；M6，A8 甲路径）：
//
//	boss_drop	首档「包名,数」→ Boss 尸体掉落箱（loot.go 现成箱子管线，
//	            包按 WorldDropID 口径走 lootRollTable，数＝roll 次数）
//	col_award	按本关用时落区间「包名,数」→ 直接进背包（grantItemUnits
//	            ＋0x19 行帧＋m1 获得提示；结算窗不做）
//	col_livegroove	按难度取三档之一 → AddLiveGroove（五级槽，钳上限）
//	col_repute	不做（声望未建模）
//
// 包数据是服务端私有的：lootRollTable 三级链（monster_drops → item_boxes
// <Package> → 旧 ini/Drop）都 misses 时零产出、只留痕——数据铺上即生效。

import (
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/script"
)

// cloneDropFirstTier boss_drop 首档「包名,数」（A8：四档怎么选未核，一期
// 恒取第一档）。形如 `MuseBoss001,4/MuseBoss001,3/…`；没配返回空。
func cloneDropFirstTier(raw string) (pack string, count int) {
	first, _, _ := strings.Cut(raw, "/")
	pack, n, ok := strings.Cut(strings.TrimSpace(first), ",")
	if !ok {
		return "", 0
	}
	return strings.TrimSpace(pack), atoiDefault(strings.TrimSpace(n), 0)
}

// cloneAwardOf col_award 按本关用时（秒）落段「包名,数」。形如
// `0,100,pkg,3/100,150,pkg,3/150,-1,pkg,3`（-1＝无上限）；没配或落不进
// 任何段返回空。
func cloneAwardOf(raw string, seconds int) (pack string, count int) {
	for _, segment := range strings.Split(raw, "/") {
		fields := strings.Split(strings.TrimSpace(segment), ",")
		if len(fields) != 4 {
			continue
		}
		low := atoiDefault(strings.TrimSpace(fields[0]), -1)
		high := atoiDefault(strings.TrimSpace(fields[1]), -1)
		if seconds < low {
			continue
		}
		if high >= 0 && seconds >= high {
			continue
		}
		return strings.TrimSpace(fields[2]), atoiDefault(strings.TrimSpace(fields[3]), 0)
	}
	return "", 0
}

// cloneLiveGrooveOf col_livegroove 按难度取档（`3000/4000/8000`：档 1..3，
// 难度 4 取末档；毫历练口径与任务奖励同）。
func cloneLiveGrooveOf(raw string, level int) int32 {
	tiers := strings.Split(raw, "/")
	if len(tiers) == 0 || strings.TrimSpace(raw) == "" {
		return 0
	}
	idx := level - 1
	if idx < 0 || idx >= len(tiers) {
		idx = len(tiers) - 1
	}
	return int32(atoiDefault(strings.TrimSpace(tiers[idx]), 0))
}

// ---- boss_drop → 尸体掉落箱 ----

// cloneBossLootGrants 副本关 Boss 的尸体箱产出（loot.go generateNpcLoot 里
// 调）：当前关 Boss（含已推进的那关——死亡推进先行）＋boss_drop 首档 →
// lootRollTable roll「数」次。非副本 / 非 Boss / 没配返回 nil。
func (s *Server) cloneBossLootGrants(f *npcFighter) []script.LootEntry {
	if f == nil || f.catalog == nil || !f.catalog.instance {
		return nil
	}
	inst := s.cloneInstanceOfKey(f.catalog.dir)
	if inst == nil || inst.def == nil || inst.level < 1 || inst.level > 4 || inst.def.Levels[inst.level] == nil {
		return nil
	}
	for _, col := range inst.def.Levels[inst.level].Cols {
		if !strings.EqualFold(col.Boss, f.spawn.ConfigID) {
			continue
		}
		pack, times := cloneDropFirstTier(col.BossDrop)
		if pack == "" || times <= 0 {
			return nil
		}
		var out []script.LootEntry
		for i := 0; i < times; i++ {
			entries, ok := s.lootRollTable(pack)
			if !ok {
				continue
			}
			out = append(out, entries...)
		}
		if len(out) == 0 {
			s.trace("clone reward: %s 的 boss_drop 包 %s 在掉落三级链零产出（数据未铺？）", f.spawn.ConfigID, pack)
		}
		return out
	}
	return nil
}

// ---- 关结算（col_award / col_livegroove） ----

// cloneColReward 关通关结算（cloneAdvanceCol 的关推进之后调；col＝刚打完
// 的那关）：本关用时落区间 → 通关包进包＋提示；历练按难度入五级槽。甲路径
// （直接进包），结算窗不做（§九）。
func (s *Server) cloneColReward(inst *cloneInstance, colIndex int) {
	if inst == nil || inst.def == nil || inst.level < 1 || inst.level > 4 || inst.def.Levels[inst.level] == nil {
		return
	}
	cols := inst.def.Levels[inst.level].Cols
	if colIndex < 0 || colIndex >= len(cols) {
		return
	}
	col := cols[colIndex]
	now := time.Now()
	elapsed := int(now.Sub(inst.colStartedAt).Seconds())
	if pack, times := cloneAwardOf(col.Award, elapsed); pack != "" && times > 0 {
		s.cloneGrantPack(inst, pack, times, col.ID)
	}
	if groove := cloneLiveGrooveOf(col.LiveGroove, inst.level); groove > 0 {
		s.cloneGrantLiveGroove(inst, groove)
	}
	inst.colStartedAt = now
}

// cloneGrantPack 通关包按次数 roll → 逐件进成员背包（放不下留痕跳过）。
func (s *Server) cloneGrantPack(inst *cloneInstance, pack string, times int, colID string) {
	grantTotals := map[string]int{}
	for i := 0; i < times; i++ {
		entries, ok := s.lootRollTable(pack)
		if !ok {
			continue
		}
		for _, entry := range entries {
			grantTotals[entry.ConfigID] += entry.Amount
		}
	}
	if len(grantTotals) == 0 {
		s.trace("clone reward: %s 关 %s 的通关包 %s 零产出（数据未铺？）", inst.key, colID, pack)
		return
	}
	for _, member := range inst.membersSnapshot() {
		if member.State != PlOnline || !member.haveRoleState {
			continue
		}
		for configID, total := range grantTotals {
			if !s.grantItemUnits(member, configID, total, "clone col award", func(row rolestate.BagItem, _ string) {
				s.pushBagRow(member, row, configID)
			}) {
				continue
			}
			if frame, err := entergen.TaskItemGainNotice(configID, total); err == nil {
				s.sendToClient(member, frame)
			}
		}
		s.sendRoleSave(member)
	}
	s.trace("clone reward: %s 关 %s 通关包 %s ×%d → %v", inst.key, colID, pack, times, grantTotals)
}

// cloneGrantLiveGroove 历练入五级槽（官服 share/Rule/cloneaward/awardpack.ini
// 的禁地挑战奖励只有 LiveGroove_5 非零；毫历练、钳上限），推属性帧＋获得提示。
func (s *Server) cloneGrantLiveGroove(inst *cloneInstance, groove int32) {
	const grooveIndex = 5
	for _, member := range inst.membersSnapshot() {
		if member.State != PlOnline || !member.haveRoleState {
			continue
		}
		total, ok := member.roleState.AddLiveGroove(grooveIndex, groove)
		if !ok {
			continue
		}
		id := member.entergenIdentity()
		if frame, err := entergen.TaskLiveGrooveFrame(id, grooveIndex, total); err == nil {
			s.sendToClient(member, frame)
		}
		if frame, err := entergen.TaskLiveGrooveNotice(groove / 1000); err == nil {
			s.sendToClient(member, frame)
		}
		s.sendRoleSave(member)
	}
}

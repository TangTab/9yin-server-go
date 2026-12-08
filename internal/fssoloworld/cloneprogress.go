package fssoloworld

// cloneprogress.go 副本揭示与推进引擎（设计书 §6.3／§6.6.3；M3）：
//
//	进本三道筛	①难度过滤（摆放行 CloneMode≠难度 → 本实例不存在）
//	            ②常驻 / 分阶（NpcProgress>0 的组按值升序揭示；值域有间隔时
//	              推进跳到下一个存在的值）
//	            ③续打已通关的关（关序 < 进度的关 Boss 不出现）
//	补位		原型摆放里没有的 col_boss，按补位表 / 覆盖层解析坐标，
//	            SpawnFromTemplate 生成进实例目录（held 到所在关成为当前关，
//	            或行上 NpcProgress 阶段揭示）
//	推进		阶段：当前已揭示最高阶段组里「可打的战斗 NPC」全灭 → 揭示
//	            下一组（立刻给成员推物化帧）；关：col_boss 死 → 关序 +1 →
//            （结算 M6 / 检查点 M5）→ 揭示下一关的补位 Boss
//	末关		Boss 死 → 通关（撤 held、标记 CloneProgress 满；离场／结算
//            窗在 M4/M6）
//
// 事件循环上运行（死亡咽喉点在 afterNpcDeath / combat pump；揭示推送只碰
// 成员玩家的帧通路）。

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clonedata"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
)

// atoiDefault 容错整数（clonedata 同名件的本地件）。
func atoiDefault(v string, def int) int {
	if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
		return n
	}
	return def
}

// cloneProgressState 实例的推进态（cloneInstance 内嵌；事件循环串行访问，
// 不加锁——死亡回调 / GM / 进离场都在泵线程或投递后执行）。
type cloneProgressState struct {
	def      *clonedata.Definition
	progress int   // 已通关关数（续打初值；通关＝关链长）
	colIndex int   // 当前关下标（0 起；=progress）
	stages   []int // NpcProgress 值域升序（去重；空＝不启用阶段引擎）
	stageIdx int   // 已揭示到的阶段下标（-1＝还没揭示任何阶段组）
	passed   bool  // 已通关
}

// clonePrepareInstance 进本揭示初始化（cloneEnter 建实例后、切图前调）：
// 建实例目录（难度过滤＋补位 Boss）→ 定 held 集 → 定阶段值域。
// 解析失败的补位行按 A18 处理（不揭示、留痕）——但门槛已在受理时挡过，
// 这里只防数据中途被改。
func (s *Server) clonePrepareInstance(inst *cloneInstance) {
	def := s.cloneCatalog().ByDir(inst.dir)
	inst.def = def
	level := inst.level
	proto := s.sceneNPCCatalog(inst.dir)

	catalog := &npcCatalog{
		dir:      inst.key,
		sceneID:  proto.sceneID,
		stats:    proto.stats,
		bind:     proto.bind,
		instance: true,
	}
	if proto.ident != nil {
		catalog.ident = npcfeed.SceneIdentFrom(proto.sceneID, proto.identBaseIndex, proto.identBaseSerial)
	}
	catalog.owners = make(map[uint32]uint32, len(proto.owners))
	spawns := make([]npcfeed.Spawn, 0, len(proto.spawns))
	for _, spawn := range proto.spawns {
		if spawn.CloneMode != 0 && spawn.CloneMode != level {
			continue // ①难度过滤
		}
		spawns = append(spawns, spawn)
	}
	// 补位 Boss：关链里不在摆放里的 col_boss（含覆盖层行）。
	if def != nil && def.Levels[level] != nil {
		root := npcfeed.ResolveRoot()
		templates, combat, _ := npcfeed.LoadStore(root)
		for _, col := range def.Levels[level].Cols {
			if col.Boss == "" {
				continue
			}
			row := s.cloneFillRowOf(inst.dir, col.Boss, level)
			if row == nil || placedIn(proto, col.Boss) {
				continue // 摆放里有的不走补位
			}
			pos, ok := s.cloneCatalog().ResolvePos(inst.dir, row.Pos)
			if !ok {
				s.trace("clone: 补位 %s 位置解析失败（Pos=%q），按 A18 不揭示", col.Boss, row.Pos)
				continue
			}
			spawn, serr := npcfeed.SpawnFromTemplate(templates, combat, col.Boss, nil, nil, 0,
				float32(pos.X), float32(pos.Y), float32(pos.Z), float32(pos.Orient))
			if serr != nil {
				s.trace("clone: 补位 %s 模板生成失败: %v", col.Boss, serr)
				continue
			}
			if catalog.ident != nil {
				spawn.ObjectID, spawn.OwnerID, _ = catalog.ident.Alloc(npcfeed.SceneIdentNPCUnits)
			} else {
				spawn.ObjectID, spawn.OwnerID, _ = s.dynamic.allocFixed()
			}
			spawn.NpcProgress = atoiDefault(row.NpcProgress, 0)
			if ms := atoiDefault(row.RefreshTime, 0); ms > 0 {
				spawn.Refresh = time.Duration(ms) * time.Millisecond
			}
			spawns = append(spawns, spawn)
			s.trace("clone: 补位 %s @%s (%.1f,%.1f,%.1f) obj=%X [%s]", col.Boss, inst.key,
				pos.X, pos.Y, pos.Z, spawn.ObjectID, row.Source)
		}
	}
	catalog.spawns = spawns
	for _, spawn := range spawns {
		catalog.owners[spawn.ObjectID] = spawn.OwnerID
		if spawn.NpcProgress > 0 {
			inst.stages = appendUniqueSorted(inst.stages, spawn.NpcProgress)
		}
	}
	// 挂进目录缓存（后续一切按场景键的查询都命中它）。
	npcCatalogMu.Lock()
	npcCatalogCache[strings.ToLower(inst.key)] = catalog
	npcCatalogMu.Unlock()

	// 阶段初值：揭示到首个阶段（含）；后续组进 held。
	inst.stageIdx = -1
	if len(inst.stages) > 0 {
		inst.stageIdx = 0
	}
	s.cloneApplyHolds(inst, catalog)
	s.trace("clone: 实例 %s 就绪 spawns=%d（阶段值域 %v；held %d）",
		inst.key, len(spawns), inst.stages, catalogHeldSnapshot(catalog))
}

// cloneApplyHolds 按 progress/colIndex/stageIdx 重算实例目录的 held 集：
// held＝⓪Block* 预显示挡板（365 行渲染，不是服务端对象——cloneforms.go）
// ①阶段组未揭示的 ②补位 Boss 未到所在关的 ③续打已通关关的 Boss
// （同 ID 复用后段关的除外——取它在关链里的最末下标比较）。幂等（重算覆盖）。
func (s *Server) cloneApplyHolds(inst *cloneInstance, catalog *npcCatalog) {
	if catalog == nil {
		catalog = s.sceneNPCCatalog(inst.key)
	}
	var currentBosses []string
	if inst.def != nil && inst.level >= 1 && inst.level <= 4 && inst.def.Levels[inst.level] != nil {
		cols := inst.def.Levels[inst.level].Cols
		if inst.colIndex < len(cols) {
			currentBosses = append(currentBosses, cols[inst.colIndex].Boss)
		}
	}
	held := make(map[uint32]struct{})
	for i := range catalog.spawns {
		spawn := &catalog.spawns[i]
		if strings.HasPrefix(strings.ToLower(spawn.ConfigID), "block") {
			held[spawn.ObjectID] = struct{}{} // ⓪预显示挡板恒 held
			continue
		}
		if spawn.NpcProgress > 0 && len(inst.stages) > 0 && inst.stageIdx >= 0 {
			// 揭示到的阶段：stages[stageIdx] 及以下的组都在场。
			if spawn.NpcProgress > inst.stages[inst.stageIdx] {
				held[spawn.ObjectID] = struct{}{}
				continue
			}
		}
		// 补位 Boss：不在「当前关 Boss」清单里 → held（摆在原型里的 Boss 是
		// 常驻摆放，走下面的续打判定）。
		if inst.def != nil && isFillSpawn(catalog, i) && !matchAnyFold(currentBosses, spawn.ConfigID) {
			held[spawn.ObjectID] = struct{}{}
			continue
		}
		// ③续打：这只 Boss 的全部关都已通关 → 不出现。
		if inst.progress > 0 {
			if last, idx := bossLastColIndexOf(inst, spawn.ConfigID); idx >= 0 && last < inst.colIndex {
				held[spawn.ObjectID] = struct{}{}
				continue
			}
		}
	}
	catalog.heldMu.Lock()
	catalog.held = held
	catalog.heldMu.Unlock()
}

// ---- 推进 ----

// cloneOnNpcDeath 击杀咽喉点（afterNpcDeath 首行）：先关推进、再查阶段肃清。
// 判定用「死亡这刻的摆放」——markNpcDead 还没发生（调用方随后做），阶段
// 判定里用 lastKilledObjectID 手动计这只。
func (s *Server) cloneOnNpcDeath(f *npcFighter, killer *Player) {
	if f == nil || f.catalog == nil || !f.catalog.instance {
		return
	}
	inst := s.cloneInstanceOfKey(f.catalog.dir)
	if inst == nil {
		return
	}
	lastKilledObjectID = f.spawn.ObjectID
	s.cloneEventNpcKilled(inst, killer, f.spawn.ConfigID) // 玩法层：推进判定之前
	s.cloneAdvanceCol(inst, f)
	s.cloneAdvanceStage(inst, f.catalog)
	lastKilledObjectID = 0
}

// cloneInstanceOfKey 场景键 → 实例（找不到 nil——已销毁的实例目录上迟到
// 的死亡回调）。
func (s *Server) cloneInstanceOfKey(key string) *cloneInstance {
	s.cloneMu.Lock()
	defer s.cloneMu.Unlock()
	return s.cloneInsts[key]
}

// cloneAdvanceCol 关推进：死的是当前关的 col_boss → 关序+1（结算 M6、
// 检查点 M5 接）→ 揭示下一关补位 Boss。末关 → 通关。
func (s *Server) cloneAdvanceCol(inst *cloneInstance, f *npcFighter) {
	if inst.def == nil || inst.passed {
		return
	}
	level := inst.def.Levels[inst.level]
	if level == nil || inst.colIndex >= len(level.Cols) {
		return
	}
	if !strings.EqualFold(level.Cols[inst.colIndex].Boss, f.spawn.ConfigID) {
		return
	}
	inst.progress++
	inst.colIndex++
	completedCol := level.Cols[inst.colIndex-1].ID
	s.trace("clone: %s 关推进 → %d/%d（Boss %s）", inst.key, inst.progress, len(level.Cols), f.spawn.ConfigID)
	s.cloneEventColCleared(inst, completedCol, inst.progress) // 玩法层（clonelua.go）
	s.cloneRecAdvance(inst)                                   // 检查点行同步＋m1 15901（clonerecord.go）
	s.cloneProgressPush(inst)                                 // 0x0F Progress（官服存档点序；cloneforms.go）
	s.cloneColReward(inst, inst.colIndex-1)                   // 关结算：通关包＋历练（clonereward.go；colStartedAt 在此重置）
	if inst.colIndex >= len(level.Cols) {
		s.cloneFinish(inst)
		return
	}
	s.cloneApplyHolds(inst, nil)
	// 新当前关的补位 Boss 立刻物化。
	catalog := s.sceneNPCCatalog(inst.key)
	var reveal []uint32
	boss := level.Cols[inst.colIndex].Boss
	catalog.combatMu.Lock()
	for i := range catalog.spawns {
		if strings.EqualFold(catalog.spawns[i].ConfigID, boss) && isFillSpawn(catalog, i) {
			reveal = append(reveal, catalog.spawns[i].ObjectID)
		}
	}
	catalog.combatMu.Unlock()
	s.cloneRevealSpawns(inst, reveal, catalog)
}

// cloneFinish 通关收尾（末关推进与 nx_clone_pass 共用）：标记、撤倒计时行、
// 删检查点行、撤全部 held、通关事件（收尾不受接管抑制——防悬挂实例）。
func (s *Server) cloneFinish(inst *cloneInstance) {
	inst.passed = true
	s.trace("clone: %s 通关（CloneProgress=%d）", inst.key, inst.progress)
	for _, member := range inst.membersSnapshot() {
		if member.State != PlOnline || !member.haveRoleState {
			continue
		}
		s.cloneClearTimer(member, inst)
		s.cloneRecDelete(member, inst.def.Config, inst.level, "通关")
		s.clonePassRecords(member, inst) // 148/149 战绩递增（cloneforms.go）
	}
	// 撤全部 held（补位 Boss 已无关可属；阶段组随通关全揭）。Block* 预显示
	// 挡板不撤——它们只在 365 行里（客户端本地渲染），物化成服务端对象会
	// 与残留行双重渲染（cloneforms.go clonePrepShowCollect）。
	catalog := s.sceneNPCCatalog(inst.key)
	catalog.heldMu.Lock()
	ids := make([]uint32, 0, len(catalog.held))
	for id := range catalog.held {
		ids = append(ids, id)
	}
	catalog.heldMu.Unlock()
	catalog.combatMu.Lock()
	reveal := make([]uint32, 0, len(ids))
	for _, id := range ids {
		for i := range catalog.spawns {
			if catalog.spawns[i].ObjectID == id && !strings.HasPrefix(strings.ToLower(catalog.spawns[i].ConfigID), "block") {
				reveal = append(reveal, id)
				break
			}
		}
	}
	catalog.combatMu.Unlock()
	s.cloneRevealSpawns(inst, reveal, catalog)
	s.cloneEventPass(inst) // 玩法层（clonelua.go）
}

// cloneAdvanceStage 阶段推进：已揭示的最高阶段组里「可打的战斗 NPC」全灭
// → 揭示下一组。死的这只算进「全灭」判定（调用时还没 markDead，手动计）。
// 玩法接管（§十）：on_clone_stage_cleared 返回真值＝脚本接管推进节奏——
// stageIdx 不前移、不自动揭示（脚本自己管）；通关收尾不受接管抑制。
func (s *Server) cloneAdvanceStage(inst *cloneInstance, catalog *npcCatalog) {
	if len(inst.stages) == 0 || inst.stageIdx >= len(inst.stages)-1 {
		return // 没启用 / 已是最高阶段
	}
	stage := inst.stages[inst.stageIdx]
	cleared := true
	for i := range catalog.spawns {
		spawn := &catalog.spawns[i]
		if spawn.NpcProgress != stage || !combatTargetable(*spawn) {
			continue
		}
		if catalog.isDead(spawn.ObjectID) {
			continue
		}
		if spawn.ObjectID == lastKilledObjectID {
			continue // 刚死的这只（markNpcDeath 随后才发生）
		}
		cleared = false
		break
	}
	if !cleared {
		return
	}
	if s.cloneEventStageCleared(inst, stage) {
		s.trace("clone: %s 阶段 %d 肃清被脚本接管（不自动揭示）", inst.key, stage)
		return
	}
	inst.stageIdx++
	s.trace("clone: %s 阶段推进 → %d（值 %d）", inst.key, inst.stageIdx, inst.stages[inst.stageIdx])
	var reveal []uint32
	next := inst.stages[inst.stageIdx]
	for i := range catalog.spawns {
		if catalog.spawns[i].NpcProgress == next {
			reveal = append(reveal, catalog.spawns[i].ObjectID)
		}
	}
	s.cloneRevealSpawns(inst, reveal, catalog)
}

// lastKilledObjectID 阶段判定的「刚死这只」标记（cloneOnNpcDeath 设、判定
// 完清零——单事件循环串行，无并发）。
var lastKilledObjectID uint32

// cloneRevealSpawns 揭示并物化：出 held、给在场成员推这批摆放的物化帧
// （站着不动的玩家也要马上看到——视口对账不驱动静止玩家）。
func (s *Server) cloneRevealSpawns(inst *cloneInstance, objectIDs []uint32, catalog *npcCatalog) {
	if len(objectIDs) == 0 {
		return
	}
	if catalog == nil {
		catalog = s.sceneNPCCatalog(inst.key)
	}
	catalog.reveal(objectIDs)
	nowMs := time.Now().UnixMilli()
	var spawns []npcfeed.Spawn
	catalog.combatMu.Lock()
	for _, id := range objectIDs {
		for i := range catalog.spawns {
			if catalog.spawns[i].ObjectID == id {
				spawns = append(spawns, catalog.spawns[i])
				break
			}
		}
	}
	catalog.combatMu.Unlock()
	spawns = sampleSpawns(spawns, nowMs)
	frames, err := npcfeed.Frames(spawns, npcForm())
	if err != nil {
		s.trace("clone: 揭示物化编码失败 %s: %v", inst.key, err)
		return
	}
	radius := npcRadius()
	for _, member := range inst.membersSnapshot() {
		if member.State != PlOnline {
			continue
		}
		member.npcMu.Lock()
		entered := member.npcVisible != nil && member.npcScene == inst.key
		member.npcMu.Unlock()
		if !entered {
			continue
		}
		for _, frame := range frames {
			s.sendToClient(member, frame)
		}
		member.npcMu.Lock()
		for _, spawn := range spawns {
			if radius <= 0 || dist2(member.npcPos, spawn) <= radius*radius {
				member.npcVisible[spawn.ObjectID] = true
			}
		}
		member.npcMu.Unlock()
	}
	s.trace("clone: %s 揭示 %d 条（成员 %d）", inst.key, len(spawns), len(inst.members))
}

// ---- 小件 ----

// placedIn 原型目录里有没有这只（按 ConfigID）。
func placedIn(proto *npcCatalog, configID string) bool {
	for i := range proto.spawns {
		if strings.EqualFold(proto.spawns[i].ConfigID, configID) {
			return true
		}
	}
	return false
}

// isFillSpawn 目录里第 i 条是不是补位生成（补位 Boss 不排在原型摆放里；
// 用「不在原型 spawns 里」判定——补位生成时目录还没被外部追加）。
func isFillSpawn(catalog *npcCatalog, i int) bool {
	proto := catalog.protoOf()
	if proto == nil {
		return false
	}
	return !placedIn(proto, catalog.spawns[i].ConfigID)
}

// protoOf 实例目录的原型（dir 字段去掉 '#N'）。
func (c *npcCatalog) protoOf() *npcCatalog {
	dir, no := sceneKeyParts(c.dir)
	if no == 0 {
		return nil
	}
	// 经缓存取原型（sceneNPCCatalog 会建）——这里避开锁序：直接查缓存。
	npcCatalogMu.Lock()
	proto := npcCatalogCache[strings.ToLower(dir)]
	npcCatalogMu.Unlock()
	return proto
}

// bossLastColIndexOf Boss 在关链里的最末下标（找不到 -1；同 Boss 复用后段
// 关时以末段计——续打判定用它）。
func bossLastColIndexOf(inst *cloneInstance, boss string) (last, first int) {
	first = -1
	if inst.def == nil || inst.level < 1 || inst.level > 4 || inst.def.Levels[inst.level] == nil {
		return -1, -1
	}
	for i, col := range inst.def.Levels[inst.level].Cols {
		if !strings.EqualFold(col.Boss, boss) {
			continue
		}
		if first < 0 {
			first = i
		}
		last = i
	}
	return last, first
}

// combatTargetable 可打的战斗 NPC（阶段肃清的计数口径）：战斗类脚本、
// 可被攻击、自己有战斗行（血量可归零）。
func combatTargetable(spawn npcfeed.Spawn) bool {
	return npcfeed.IsCombatScript(spawn.Script) && spawn.Combat != nil && attackable(spawn)
}

// matchAnyFold 等值命中（大小写不敏感）。
func matchAnyFold(list []string, v string) bool {
	for _, item := range list {
		if strings.EqualFold(item, v) {
			return true
		}
	}
	return false
}

// appendUniqueSorted 升序去重追加。
func appendUniqueSorted(values []int, v int) []int {
	idx := sort.SearchInts(values, v)
	if idx < len(values) && values[idx] == v {
		return values
	}
	values = append(values, 0)
	copy(values[idx+1:], values[idx:])
	values[idx] = v
	return values
}

// catalogHeldSnapshot held 集（trace 用）。
func catalogHeldSnapshot(catalog *npcCatalog) int {
	catalog.heldMu.RLock()
	defer catalog.heldMu.RUnlock()
	return len(catalog.held)
}

// membersSnapshot 成员快照。
func (inst *cloneInstance) membersSnapshot() []*Player {
	out := make([]*Player, 0, len(inst.members))
	for _, member := range inst.members {
		out = append(out, member)
	}
	return out
}

// dist2 玩家位置到摆放的平面距离平方（半径模式揭示入视口用）。
func dist2(pos [4]float64, spawn npcfeed.Spawn) float64 {
	dx, dz := pos[0]-float64(spawn.X), pos[2]-float64(spawn.Z)
	return dx*dx + dz*dz
}

// cloneInstanceInfo gm info 的推进面（clonescene.go 调）。
func (s *Server) cloneInstanceInfo(inst *cloneInstance) string {
	if inst.def == nil {
		return fmt.Sprintf("def缺席 spawns=%d", len(s.sceneNPCCatalog(inst.key).spawns))
	}
	level := inst.def.Levels[inst.level]
	cols := 0
	if level != nil {
		cols = len(level.Cols)
	}
	stage := "-"
	if len(inst.stages) > 0 && inst.stageIdx >= 0 {
		stage = fmt.Sprintf("%d/%d", inst.stageIdx+1, len(inst.stages))
	}
	return fmt.Sprintf("关 %d/%d 阶段 %s%s", inst.progress, cols, stage,
		map[bool]string{true: " 已通关", false: ""}[inst.passed])
}

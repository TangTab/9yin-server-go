package fssoloworld

// worldchest.go 野外开箱：点击场景里的宝箱（模板 script=BoxNpc；npcfeed chest.go
// 把随机组里的宝箱按 amount 选点进目录）→ 开盖 → 掉落箱视口（80）→ 逐格拾取
// → 拾空后消失、隔摆放的刷新间隔回场。
//
// 官服没有开箱的抓包样本（21 份流里 9 只宝箱只有建档 / 出视野帧），帧序按客户端
// 契约与本仓已对拍的摸尸方言拼——未真机：
//
//	点箱子（op 0x07 FuncID=0）
//	  → 0x10 LastObject + AutoSelectObject 双帧（点击应答，npc.pcapng 定版）
//	  → 0x2D HPRatio=0 / HitHPRatio=0 / Dead=1 / LastObject=0（+PickMember / CanPick=1）
//	     客户端由 Dead=1 触发 on_dead → diedown / diedownloop；箱模型的这两个动作
//	     就是开盖（itemnpc586-591 的 action.ini：diedown=open.xskt、
//	     diedownloop=openloop.xskt——参考服 chest_loot.go 从 obj_item.package 实证）
//	  → 摸尸开窗那一组（loot.go handleCorpseLootOpen）：m378 转向 → 0x15 建视图
//	     80 → 0x18 行 → LogicState=104 + State=interact017
//	  → C2S 380 拾取 / 382 关箱；拾空后 DestroyTime1 秒清尸，隔 refreshtime 回场
//
// 所以「开箱」在本仓就是一次击杀：箱内物走怪物掉落同一条链（generateNpcLoot →
// Lua on_npc_drop：模板 WorldDropID 查掉落三级链，查不到落兜底档），尸体停留 /
// 清尸 / 重生 / 副本击杀事件（cloneOnNpcDeath——副本里的箱子本就按「NPC 死亡」
// 触发玩法）全部复用。
//
// 官服的世界掉落包体是服务端私有的：两棵模板树 1,936 个宝箱 DropID 里手头数据
// 只解析得出 22 个，绝大多数箱子出的是兜底档。本仓口径：兜底档连掷到有为止
//（至多 3 次；gm loot off 照旧空手）——开不出东西的箱子不消耗；归属同怪物击杀，
// 开箱者专属。没给刷新时间（refreshtime=-1 / 缺席）的箱子开完不回（monster.go）。

import (
	"fmt"
	"math"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
)

const (
	// chestGMTemplate gm chest spawn 的缺省模板：镀银宝箱（官服技能5 抓包里
	// 物化过的那一只）。
	chestGMTemplate  = "BoxNpc10006"
	chestGMNearLines = 12
)

var (
	// chestLootAttempts 箱内物兜底档的连掷上限（概率全未中就再来一次）。
	chestLootAttempts = rule.Int("Loot", "LootAttempts", "Value", 3, "箱内物兜底档的连掷上限（概率全未中就再来一次）")
	// chestGMNearDefault / chestGMNearLines gm chest near 的缺省半径（米）与行数上限。
	chestGMNearDefault = rule.Float("Loot", "GMNearDefault", "Value", 60.0, "gm chest near 的缺省半径（米）")
)

// isWorldChest 摆放是否宝箱。
func isWorldChest(spawn npcfeed.Spawn) bool {
	return spawn.Chest || npcfeed.IsChestScript(spawn.Script)
}

// handleWorldChest 点击宝箱（op 0x07 FuncID=0；handleNPCObjectRequest 分流）。
func (s *Server) handleWorldChest(pl *Player, spawn npcfeed.Spawn) {
	if pl == nil || !pl.haveRoleState {
		return
	}
	pl.npcMu.Lock()
	scene := pl.npcScene
	pl.npcMu.Unlock()
	if f := s.existingFighter(scene, spawn.ObjectID); f != nil && f.isDead() {
		// 已开的箱：箱里还有东西就再开窗（幂等），空箱不理。
		s.handleCorpseLootOpen(pl, f)
		return
	}
	// 距离校验同摸尸：> 4.5m 回 m1[1,"8932"]。
	if dist := math.Hypot(pl.roleState.Position[0]-float64(spawn.X), pl.roleState.Position[2]-float64(spawn.Z)); dist > lootOpenMaxDistance {
		if frame, err := entergen.CustomMessageFrame(1, entergen.CustomInt(1), entergen.CustomString("8932")); err == nil {
			s.sendToClient(pl, frame)
		}
		return
	}
	s.sendSelectTargetFrames(pl, spawn.ObjectID, spawn.OwnerID)
	pl.combat.mu.Lock()
	pl.combat.selected = uint64(spawn.ObjectID) | uint64(spawn.OwnerID)<<32
	pl.combat.mu.Unlock()
	f := s.fighterFor(scene, spawn)
	f.mu.Lock()
	if f.dead {
		f.mu.Unlock()
		return
	}
	deathSeq, pos := f.deathSeq+1, f.pos
	f.mu.Unlock()
	box := s.rollChestLoot(f, pl, deathSeq, pos)
	if box == nil {
		s.trace("chest: %s 开不出东西，箱子不动 client=%d", spawn.ConfigID, pl.Conn1)
		return
	}
	// 开盖即「死」：期间已被别人打开 / 重生则作废这一次。
	f.mu.Lock()
	if f.dead || f.deathSeq+1 != deathSeq {
		f.mu.Unlock()
		s.unregisterLootBox(box.helperID)
		return
	}
	f.hp = 0
	killNpcLocked(f, combatNow())
	f.loot = box
	f.mu.Unlock()
	s.cloneOnNpcDeath(f, s.botOwner(pl))
	s.markNpcDead(f, true)
	s.npcDeathFollowUp(f, deathSeq, box)
	sink := s.sinkFor(pl)
	sink.npcDeathAllProps([]*npcFighter{f})
	sink.flush()
	s.handleCorpseLootOpen(pl, f)
	s.trace("chest: %s 开箱 %d 格 obj=%X client=%d", spawn.ConfigID, box.itemCount(), spawn.ObjectID, pl.Conn1)
}

// rollChestLoot 箱内物：怪物掉落链；兜底档概率全未中就再掷，至多 chestLootAttempts
// 次。gm loot off / 脚本引擎不可用时一次即空手。
func (s *Server) rollChestLoot(f *npcFighter, opener *Player, deathSeq int, pos [4]float64) *npcLootBox {
	return rollChestLoot(chestLootAttempts, func() *npcLootBox {
		return s.generateNpcLoot(f, opener, deathSeq, pos)
	}, currentLootMode() == "off")
}

// rollChestLoot 连掷：空手就再来，至多 attempts 次；off（gm loot off）一次即停。
func rollChestLoot(attempts int, roll func() *npcLootBox, off bool) *npcLootBox {
	for range attempts {
		box := roll()
		if box != nil || off {
			return box
		}
	}
	return nil
}

// isChestTarget 目标是宝箱或野生采集物（开过没开过都算）：都不是可攻击目标，点击
// 紧随的 m431 不该发 m25 锁输入（handleNPCSelectTarget，与尸体同一条）。
func (s *Server) isChestTarget(pl *Player, targetID, targetOwner uint32) bool {
	if pl == nil || targetID == 0 {
		return false
	}
	pl.npcMu.Lock()
	scene := pl.npcScene
	pl.npcMu.Unlock()
	spawn, ok := s.findNPCSpawn(scene, targetID)
	return ok && spawn.OwnerID == targetOwner && (isWorldChest(spawn) || spawn.Gather)
}

// ---- GM ----

// chestSpawn 按模板 ID 合成一条宝箱摆放（对象号未定；一次性对象——开完即注销）。
func chestSpawn(configID string, x, y, z, orient float32) (npcfeed.Spawn, error) {
	root := npcfeed.ResolveRoot()
	if root == "" {
		return npcfeed.Spawn{}, fmt.Errorf("NPC 数据根缺席")
	}
	templates, combat, err := npcfeed.LoadStore(root)
	if err != nil {
		return npcfeed.Spawn{}, err
	}
	spawn, err := npcfeed.SpawnFromTemplate(templates, combat, configID, nil, nil, 0, x, y, z, orient)
	if err != nil {
		return npcfeed.Spawn{}, err
	}
	if !isWorldChest(spawn) {
		return npcfeed.Spawn{}, fmt.Errorf("模板 %s 不是宝箱（script=%s）", configID, spawn.Script)
	}
	spawn.Chest = true
	return spawn, nil
}

// spawnChest 在玩家面前生成一只宝箱（物化帧即时下发，只有本人看得见）。
func (s *Server) spawnChest(pl *Player, configID string) (npcfeed.Spawn, error) {
	owner := persistKey(pl.Conn1, pl.Conn2)
	pl.npcMu.Lock()
	scene, pos := pl.npcScene, pl.roleState.Position
	entered := pl.npcVisible != nil
	pl.npcMu.Unlock()
	if scene == "" || !entered {
		return npcfeed.Spawn{}, fmt.Errorf("角色尚未进入场景")
	}
	x, z, orient := dummySpot(pos, 0, 1)
	spawn, err := chestSpawn(configID, x, float32(pos[1]), z, orient)
	if err != nil {
		return npcfeed.Spawn{}, err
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
	for _, frame := range frames {
		s.sendToClient(pl, frame)
	}
	s.trace("gm chest: client=%d scene=%s spawned %s obj=%X", pl.Conn1, scene, spawn.ConfigID, spawn.ObjectID)
	return spawn, nil
}

// chestState 箱子此刻的状态（GM 读数）。
func (s *Server) chestState(scene string, spawn npcfeed.Spawn) string {
	f := s.existingFighter(scene, spawn.ObjectID)
	if f == nil {
		return "未开"
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case !f.dead:
		return "未开"
	case f.loot != nil && f.loot.itemCount() > 0:
		return fmt.Sprintf("已开 %d 格", f.loot.itemCount())
	default:
		return "已拾空"
	}
}

// gmChestCommand gm chest <who> [spawn [模板ID] | near [米]]：真机验收用——在
// 玩家面前生成一只宝箱（缺省镀银宝箱；一次性，开完即注销）、列出附近的宝箱
// （坐标一并给出，gm tp 过去点）。
func (s *Server) gmChestCommand(nc net.Conn, pl *Player, who string, fields []string) {
	if len(fields) < 3 {
		fmt.Fprintf(nc, ">usage: gm chest %s <spawn [模板ID] | near [米]>\r", who)
		return
	}
	switch strings.ToLower(fields[2]) {
	case "spawn":
		configID := chestGMTemplate
		if len(fields) >= 4 {
			configID = fields[3]
		}
		spawn, err := s.spawnChest(pl, configID)
		if err != nil {
			fmt.Fprintf(nc, ">gm chest spawn: %v\r", err)
			return
		}
		fmt.Fprintf(nc, ">gm chest spawn: %s 已生成在面前 obj=%X（%.1f, %.1f, %.1f）——点它开箱\r",
			spawn.ConfigID, spawn.ObjectID, spawn.X, spawn.Y, spawn.Z)
	case "near":
		radius := chestGMNearDefault
		if len(fields) >= 4 {
			if v, err := strconv.ParseFloat(fields[3], 64); err == nil && v > 0 {
				radius = v
			} else {
				fmt.Fprintf(nc, ">gm chest near: 半径 %q 不是正数\r", fields[3])
				return
			}
		}
		s.gmChestNear(nc, pl, radius)
	default:
		fmt.Fprintf(nc, ">usage: gm chest %s <spawn [模板ID] | near [米]>\r", who)
	}
}

// gmChestNear 附近的宝箱（序号｜名｜configID｜距离｜坐标｜状态｜刷新），按距离升序。
func (s *Server) gmChestNear(nc net.Conn, pl *Player, radius float64) {
	pl.npcMu.Lock()
	scene := pl.npcScene
	pl.npcMu.Unlock()
	if scene == "" {
		fmt.Fprint(nc, ">gm chest near: 角色尚未进入场景\r")
		return
	}
	catalog := s.sceneNPCCatalog(scene)
	catalog.combatMu.Lock()
	spawns := append([]npcfeed.Spawn(nil), catalog.spawns...)
	catalog.combatMu.Unlock()
	// 本人生成的运行时宝箱（gm chest spawn）不在静态目录里，一并列入。
	spawns = append(spawns, s.dynamic.ownedSpawns(persistKey(pl.Conn1, pl.Conn2), scene)...)
	pos := pl.roleState.Position
	type row struct {
		d     float64
		spawn npcfeed.Spawn
	}
	var rows []row
	for _, spawn := range spawns {
		if !isWorldChest(spawn) {
			continue
		}
		if d := math.Hypot(pos[0]-float64(spawn.X), pos[2]-float64(spawn.Z)); d <= radius {
			rows = append(rows, row{d, spawn})
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].d < rows[j].d })
	fmt.Fprintf(nc, ">gm chest near: %s 半径 %.0f 米内 %d 只宝箱", scene, radius, len(rows))
	if stats := s.sceneNPCCatalog(scene).stats; stats.Chests > 0 {
		fmt.Fprintf(nc, "（场景共 %d 只）", stats.Chests)
	}
	fmt.Fprint(nc, "\r")
	for i, r := range rows {
		if i >= chestGMNearLines {
			fmt.Fprintf(nc, ">…其余 %d 只略\r", len(rows)-chestGMNearLines)
			break
		}
		spawn := r.spawn
		fmt.Fprintf(nc, ">%d｜%s｜%s｜%.0f 米｜%.1f %.1f %.1f｜%s｜刷新 %s\r",
			i+1, spawn.Template["Name"], spawn.ConfigID, r.d, spawn.X, spawn.Y, spawn.Z,
			s.chestState(scene, spawn), refreshText(spawn.Refresh))
	}
}

// refreshText 刷新间隔的人话（0＝开完不回）。
func refreshText(d time.Duration) string {
	if d <= 0 {
		return "不回"
	}
	return d.String()
}

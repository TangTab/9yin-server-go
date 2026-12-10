package fssoloworld

// monster.go 怪物生命周期（2026-12-02 野怪进场，docs/official/怪物生成与刷新.md）：
//
//	死亡态   死亡 → 尸体移除 → 重生之间，进场物化 / 视口对账 / 影像重发都不
//	         再把这条摆放当活的发出去（目录死亡集 npcCatalog.dead）。此前
//	         物化路径不看死亡态：死亡窗口里进场的玩家会看到一只「活怪」，
//	         半径模式下出圈再入圈也会被对账重加。
//	刷新     死亡到重生的时长 = 摆放 RefreshTime × gm ratio respawn（怪物重生
//	         间隔倍率）；摆放没给（-1 / 缺席）沿用既有推断口径「尸体停留 +
//	         15s」，同乘倍率。尸体停留取模板 DestroyTime1（没给 5s）。官服
//	         抓包未覆盖这一段，时序仍是推断。
//	索敌     主动怪（NotPositive=0，空值同 0；1 是被动怪——客户端脚本 0 红名 /
//	         1 黄名）按摆放 WakeupRange（米）；不还手（CantAttack）的怪与影像中
//	         的玩家不参与。其余摆放沿用战斗行 AlarmRange。
//	脱战     追出摆放 ChaseRange（离出生点）且目标更远 → 脱战归位。
//	范围技   先按位置筛、命中才建战斗体——fighterFor 会为每条可打摆放懒建
//	         战斗体，几千只怪进场后第一次 AoE 会全建出来。

import (
	"math"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
)

// ---- 死亡态 ----

// setDead 登记 / 清除目录内一条摆放的死亡态。
func (c *npcCatalog) setDead(objectID uint32, dead bool) {
	c.deadMu.Lock()
	defer c.deadMu.Unlock()
	if !dead {
		delete(c.dead, objectID)
		return
	}
	if c.dead == nil {
		c.dead = map[uint32]struct{}{}
	}
	c.dead[objectID] = struct{}{}
}

func (c *npcCatalog) isDead(objectID uint32) bool {
	c.deadMu.RLock()
	defer c.deadMu.RUnlock()
	_, dead := c.dead[objectID]
	return dead
}

// spawnGone 摆放是否已离场：死亡窗口内，或被未揭示的副本补位扣住（aliveSpawns
// 的单条版——逐条筛摆放时用，场景里有怪死亡时不必每次拷贝整张摆放表）。
func (c *npcCatalog) spawnGone(objectID uint32) bool {
	if c.isDead(objectID) {
		return true
	}
	c.heldMu.RLock()
	_, hidden := c.held[objectID]
	c.heldMu.RUnlock()
	return hidden
}

// aliveSpawns 滤掉死亡窗口内的摆放与未揭示的副本补位（两集都空＝零拷贝；
// held 语义见 cloneprogress.go——物化 / 半径过滤 / 对账都按「不存在」处理）。
func (c *npcCatalog) aliveSpawns(spawns []npcfeed.Spawn) []npcfeed.Spawn {
	c.deadMu.RLock()
	dead := c.dead
	c.deadMu.RUnlock()
	c.heldMu.RLock()
	held := c.held
	c.heldMu.RUnlock()
	if len(dead) == 0 && len(held) == 0 {
		return spawns
	}
	out := make([]npcfeed.Spawn, 0, len(spawns))
	for _, spawn := range spawns {
		if _, gone := dead[spawn.ObjectID]; gone {
			continue
		}
		if _, hidden := held[spawn.ObjectID]; hidden {
			continue
		}
		out = append(out, spawn)
	}
	return out
}

// markNpcDead 目录内摆放的死亡态登记（运行时生成的对象不在目录里，不登记）。
// 登在战斗体所属的那份目录上：目录按首次装载的键缓存（可能是别名键 born03），
// 按场景名反查会查成另一份。
func (s *Server) markNpcDead(f *npcFighter, dead bool) {
	if _, dynamic := s.dynamic.spawnOf(f.scene, f.spawn.ObjectID); dynamic {
		return
	}
	catalog := f.catalog
	if catalog == nil {
		catalog = s.sceneNPCCatalog(f.scene)
	}
	catalog.setDead(f.spawn.ObjectID, dead)
}

// ---- 刷新 ----

// npcCorpseKeep 尸体停留：怪物族取模板 DestroyTime1（列注释「无拾取物消失
// 时间」），其余与没给的都是 corpseKeep。
func npcCorpseKeep(f *npcFighter) time.Duration {
	if keep := f.spawn.CorpseKeepDelay(); keep > 0 {
		return keep
	}
	return corpseKeep
}

// npcRespawnDelayOf 死亡到重生的时长：摆放给了刷新时间就按它 × gm ratio
// respawn；没给沿用既有推断口径（尸体停留 + 15s，同乘倍率）。总不短于尸体
// 停留 + 1s（重生必在尸体移除之后）。
func npcRespawnDelayOf(f *npcFighter) time.Duration {
	return npcRespawnDelayWithKeep(f, npcCorpseKeep(f))
}

// npcRespawnDelayWithKeep 指定有效尸体停留时长（含掉落时为 max(DestroyTime2, DestroyTime1)）
// 计算重生延迟，保证重生恒 >= keep + 1s。副本实例目录：摆放没给刷新时间
// （-1 / 0 / 缺席）的怪**不复活**（§6.3——否则怪打完又刷回来、关卡永远清
// 不干净；世界场景维持「尸体停留＋15s」缺省）。宝箱没给刷新时间（refreshtime
// -1 / 缺席）同样不回——否则兜底档的箱子每半分钟白刷一回（worldchest.go）。
// 返回 0＝不排重生。
func npcRespawnDelayWithKeep(f *npcFighter, keep time.Duration) time.Duration {
	if keep <= 0 {
		keep = npcCorpseKeep(f)
	}
	base := f.spawn.Refresh
	catalog := f.catalog
	if base <= 0 {
		if f.spawn.Chest || (catalog != nil && catalog.instance) {
			return 0 // 宝箱 / 副本内没给刷新时间的不回
		}
		return keep + time.Duration(ratioScale(npcRespawnDelay.Milliseconds(), &respawnRatio))*time.Millisecond
	}
	scaled := time.Duration(ratioScale(base.Milliseconds(), &respawnRatio)) * time.Millisecond
	return max(scaled, keep+time.Second)
}

// ---- 索敌 / 脱战 ----

// npcAggroRadius 主动索敌半径（米）：主动怪取摆放的警戒范围 WakeupRange；
// 怪物族里不还手的不索敌；其余沿用战斗行 AlarmRange（分米）。
func (s *Server) npcAggroRadius(spawn npcfeed.Spawn) float64 {
	if spawn.Monster && passive(spawn) {
		return 0
	}
	if radius := spawn.AggroRadius(); radius > 0 {
		return radius
	}
	return float64(spawn.Combat.Int("AlarmRange")) / 10
}

// npcLeashed 追出摆放的 ChaseRange（离出生点的米数）且目标比怪离出生点更远
// ——再追也够不着，脱战归位。没给范围（≤0）的走原规则（npcCalmDelay 内未
// 交手且拉开 npcAttackRange*4）。调用方持 f.mu。
func npcLeashed(f *npcFighter, target [4]float64) bool {
	chase := float64(f.spawn.Chase)
	if chase <= 0 {
		return false
	}
	homeX, homeZ := float64(f.spawn.X), float64(f.spawn.Z)
	mine := math.Hypot(f.pos[0]-homeX, f.pos[2]-homeZ)
	// 目标往回跑（比怪更靠近出生点）时不算脱战：怪会折返截住。
	return mine > chase && math.Hypot(target[0]-homeX, target[2]-homeZ) > mine
}

// ---- 范围技目标位置 ----

// targetPos 目标当前位置：已有战斗体用它的（追击 / 归位后会离开摆放点），
// 否则用摆放坐标。dead = 已有战斗体且已死。只查不建。
func (c *npcCatalog) targetPos(spawn npcfeed.Spawn) (pos [4]float64, dead bool) {
	c.combatMu.Lock()
	f := c.combat[spawn.ObjectID]
	c.combatMu.Unlock()
	if f == nil {
		return [4]float64{float64(spawn.X), float64(spawn.Y), float64(spawn.Z), float64(spawn.Orient)}, false
	}
	f.mu.Lock()
	pos, dead = f.pos, f.dead
	f.mu.Unlock()
	return pos, dead
}

// isCombatControlled 巡逻跳过判据：战斗体已死亡、战斗中或追击/回归移动中时
// 由战斗循环接管位置与 State，巡逻广播不得再向尸体或交战怪推 walk/stand/0x21。
func (c *npcCatalog) isCombatControlled(objectID uint32) bool {
	c.combatMu.Lock()
	f := c.combat[objectID]
	c.combatMu.Unlock()
	if f == nil {
		return false
	}
	f.mu.Lock()
	controlled := f.dead || f.logic == logicFighting || f.moving
	f.mu.Unlock()
	return controlled
}

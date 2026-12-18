package fssoloworld

// npcpursuit.go NPC 追击规则（2026-12-13 订正；对官服「初始账号登陆-完整引导-女」与
// 真机 49922 局的 1341 刷怪）：
//
//	固定不动      模板 Fixed>0（「固定不动标记」，0x28 建档带 Fixed=1）的 NPC 不挪窝：目标
//	              够不着就原地转身盯着，进了身再打。迟谷与绝大多数 Boss 都带这个标记；
//	              官服那一场它发现玩家时（#4002）玩家离它 5.6 米，整场没挪一步，只在
//	              #4038 转了个身（0x21：目的地＝当前位置、速度 0、rotate=25.13、flags=1）。
//	够不着≠逃走   主动怪的目标还在它的警戒范围里（当初叫醒它的那个条件），追上去的这段
//	              时间不按「久未交手且拉开」脱战。原先 npcCalmDelay（2 秒）够不着就脱战
//	              归位，下一拍索敌又把它叫起来——来回踱步、每轮广播一次 LogicState=0
//	              （迟谷 WakeupRange 40、玩家在 28 米外：S#2087–#2199 追三步、退两步）。
//	移动记录      追击 / 归位的位移经 0x21 移动记录广播（目的地＝推进后的位置、速度＝
//	              追击速度、flags=1、rotate=+2π），客户端照速度自己走；0x1F 只在起手前
//	              同步一次。官服打手追村民就是这一种形（#3396 / #3441 / #3466：flags=1、
//	              5.5 米/秒），0x1F 只在起手前出现（#3481）。原先每半秒一条 0x1F——原地
//	              播跑步、半秒瞬移一步。
//	追击速度      战斗行 RunSpeed 是四分之一米单位：22 → 5.5 米/秒（官服打手跑的就是
//	              这张战斗行）。原先按十分之一米算成 2.2 米/秒，比玩家走路还慢。
//
// 目的地取推进后的位置（不往前多探）：客户端最多落后服务端一步（半秒的路），停手
// （起手 / 被硬直 / 死亡）后走完这一步停在服务端的位置上，不会冲过头。

import (
	"math"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
)

const (
	// npcMoveFlags / npcMoveRotate 追击、归位的移动记录（0x21 单条）的移动标志与转向槽：
	// 官服打手 #3396 flags=1、rotate=±2π（巡逻条目恒 +2π）。
	npcMoveFlags  = uint32(1)
	npcMoveRotate = float32(2 * math.Pi)
	// npcTurnRotate 原地转身记录的转向槽：官服迟谷 #4038 rotate=25.13（8π），号取最短
	// 转向的方向（打手 #3396：1.17 → 5.50 顺时针，rotate=-25.13）。
	npcTurnRotate = float32(8 * math.Pi)
)

var (
	// npcFaceEpsilon 朝向变化小于这个弧度不算转身。
	npcFaceEpsilon = rule.Float("Npc", "FaceEpsilon", "Value", 0.05, "朝向变化小于这个弧度不算转身")
	// npcSpeedUnit 战斗行 RunSpeed / WalkSpeed 的单位（四分之一米每秒）。
	npcSpeedUnit = rule.Float("Npc", "SpeedUnit", "Value", 4.0, "战斗行 RunSpeed / WalkSpeed 的单位（四分之一米每秒）")
)

// npcFixed 模板标了固定不动（Fixed>0）。调用方持 f.mu。
func npcFixed(f *npcFighter) bool {
	fixed, err := strconv.Atoi(strings.TrimSpace(f.spawn.Template["Fixed"]))
	return err == nil && fixed > 0
}

// npcHoldsTarget 主动怪的目标还在它的警戒范围里（离出生点不超过 WakeupRange——与索敌
// 判定 npcTryAggro 同一个条件）。被动怪与没给警戒范围的恒 false，照旧按超时脱战。
func (s *Server) npcHoldsTarget(f *npcFighter, target [4]float64) bool {
	radius := s.npcAggroRadius(f.spawn)
	if radius <= 0 {
		return false
	}
	dx, dz := target[0]-float64(f.spawn.X), target[2]-float64(f.spawn.Z)
	return dx*dx+dz*dz <= radius*radius
}

// npcHeading 从 from 朝向 to 的朝向，折到 [0, 2π)（官服 NPC 条目的朝向都在这个区间）。
// 两个点重合返回 from 的朝向。
func npcHeading(from, to [4]float64) float64 {
	dx, dz := to[0]-from[0], to[2]-from[2]
	if dx == 0 && dz == 0 {
		return from[3]
	}
	return math.Mod(math.Atan2(dx, dz)+2*math.Pi, 2*math.Pi)
}

// npcMoveFrame NPC 的一条移动记录（0x21）：目的地＝推进后的位置 at、速度 speed、
// flags=1。调用方持 f.mu。
func npcMoveFrame(f *npcFighter, at [4]float64, speed float64) []byte {
	return entergen.ServerAllDestFrame([]entergen.AllDestEntry{
		allDestRecord(f, at, float32(speed), npcMoveRotate, 0, 0, npcMoveFlags)})
}

// npcStopFrame 停步记录（0x21）：目的地＝当前位置、速度 0、标志 0（官服打手 #3338 站定）。
func npcStopFrame(f *npcFighter, at [4]float64) []byte {
	return entergen.ServerAllDestFrame([]entergen.AllDestEntry{allDestRecord(f, at, 0, 0, 0, 0, 0)})
}

// npcFaceFrame 固定不动的怪原地转向：朝向变了才发一条原地转身记录，并把朝向记到
// f.pos[3]；没变化返回 nil。调用方持 f.mu。
func npcFaceFrame(f *npcFighter, target [4]float64) []byte {
	heading := npcHeading(f.pos, target)
	turn := presenceTurn(f.pos[3], heading)
	if math.Abs(turn) < npcFaceEpsilon {
		return nil
	}
	f.pos[3] = heading
	rotate := npcTurnRotate
	if turn < 0 {
		rotate = -npcTurnRotate
	}
	return entergen.ServerAllDestFrame([]entergen.AllDestEntry{
		allDestRecord(f, f.pos, 0, rotate, 0, 0, npcMoveFlags)})
}

package npcfeed

// chest.go 野外宝箱摆放（模板 script=BoxNpc，NpcType 161）：进目录前的选点，
// 与宝箱行上才有值的字段。
//
// 摆放源是两个随机组档（白名单成员，load.go）：
//
//	gathernpc_creator.xml  112 个场景，8,872 项 / 53,633 个候选点——官服技能5
//	                       抓包 41.362 的镀银宝箱 BoxNpc10006 即出自姑苏这一档
//	boxnpc_creator.xml     36 个场景，739 项 / 1,081 个候选点
//
// 两档里同一刷新器还混着采集物（MineNpc 7,086 项，其中可采的六类 2026-12-09 起也
// 进目录——gather.go，同一套选点）、功能与事件族：宝箱只收模板 script=BoxNpc 的
// 项，其余照旧不发。静态档
//（gathernpc.xml 等）里的宝箱行不经这里，联查时同样按 BoxNpc 打标。
//
// 随机组按数据形读：一项每轮刷 amount 个实例。已摆点行（No=组:项:序，候选点
// 逐点成行）候选点多于 amount 时只取其中 amount 个（scene35 box_qjnormal_01：
// amount=1、候选点 32 个；adv124 boxnpc_nlb_ww004：amount=1、候选点 10 个），
// 少于 amount 时其余落在候选点的中心＋刷新器 radius 圆内。怪物族（monster.go）
// 是「已摆点逐点成实例」的简化口径，宝箱数量密度直接决定可刷量，按 amount 收。
//
// 选点确定性：种子取刷新器 No＋项 No，同一行每次装载给出同一组点。
//
// 闸门（join.eligible）：EventNpc / TaskSubId（任务触发生成）/ SubSceneNo（活动态，
// gathernpc_creator 的 8,771 个刷新器里 3,464 个带）不注册。

import (
	"fmt"
	"math"
	"math/rand"
	"slices"
	"strings"
)

// chestFiles 随机组摆放档（宝箱与野生采集物共用；白名单成员）。档内只收模板
// script=BoxNpc 的项与可采类型的 MineNpc（load.go keepRandom）。
var chestFiles = map[string]bool{
	"gathernpc_creator.xml": true,
	"boxnpc_creator.xml":    true,
}

// IsChestFile 摆放类别是否宝箱随机组档。
func IsChestFile(file string) bool { return chestFiles[file] }

// IsChestScript 模板物化类名是否宝箱。
func IsChestScript(scriptClass string) bool {
	return strings.EqualFold(strings.TrimSpace(scriptClass), "BoxNpc")
}

// applyChest 宝箱行的字段：Chest 标记、刷新间隔（摆放 refreshtime / RefreshTime）。
func applyChest(spawn *Spawn, p Placement) {
	spawn.Chest = true
	spawn.Refresh = refreshDelay(p.Attrs)
}

// chestGroupKey 已摆点行的组键（No 去掉末段「:序号」＝组:项）；没有两段冒号的
// 原样返回。
func chestGroupKey(p Placement) string {
	if i := strings.LastIndex(p.Attrs["No"], ":"); i >= 0 && strings.Contains(p.Attrs["No"][:i], ":") {
		return p.Attrs["No"][:i]
	}
	return p.Attrs["No"]
}

// pickChestSpots 同一随机项（宝箱 / 采集物）的候选点行 → 本轮出场的实例（amount 个）。amount ≤ 0
// 不出场。候选点够：确定性洗牌后取前 amount 个，再按文档序排回（目录序稳定）；
// 不够：候选点全上，缺的在候选点中心＋radius 圆内落点（圆内均匀，monster.go
// 同款；朝向没给时散开）。
func pickChestSpots(group []Placement) []Placement {
	if len(group) == 0 {
		return nil
	}
	amount := min(intOf(group[0].Attrs["amount"]), randomAmountMax)
	if amount <= 0 {
		return nil
	}
	key := chestGroupKey(group[0])
	rng := rand.New(rand.NewSource(int64(seedOf(key))))
	if len(group) >= amount {
		order := rng.Perm(len(group))[:amount]
		slices.Sort(order)
		out := make([]Placement, 0, amount)
		for _, idx := range order {
			out = append(out, group[idx])
		}
		return out
	}
	out := append([]Placement(nil), group...)
	base := group[0]
	var cx, cz float64
	for _, p := range group {
		cx, cz = cx+p.X, cz+p.Z
	}
	cx, cz = cx/float64(len(group)), cz/float64(len(group))
	radius, _ := parseCoord(base.Attrs["radius"])
	radius = max(radius, 0)
	ay, _ := parseCoord(base.Attrs["ay"])
	for k := len(group); k < amount; k++ {
		attrs := make(map[string]string, len(base.Attrs))
		for name, value := range base.Attrs {
			attrs[name] = value
		}
		inst := base
		inst.Attrs, inst.X, inst.Z, inst.AY = attrs, cx, cz, ay
		if radius > 0 {
			r := radius * math.Sqrt(rng.Float64())
			theta := 2 * math.Pi * rng.Float64()
			inst.X, inst.Z = cx+r*math.Cos(theta), cz+r*math.Sin(theta)
		}
		if ay == 0 {
			inst.AY = 2 * math.Pi * rng.Float64()
		}
		attrs["No"] = fmt.Sprintf("%s:%d", key, k+1)
		attrs["x"], attrs["z"] = formatCoord(inst.X), formatCoord(inst.Z)
		out = append(out, inst)
	}
	return out
}

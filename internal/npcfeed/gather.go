package npcfeed

// gather.go 野生采集物摆放（模板 script=MineNpc、NpcType 141/142/143/144/145/421：鱼群 /
// 矿脉 / 树木 / 草药 / 毒草）。点击采集的玩法在 fssoloworld/lifegather.go。
//
// 摆放源两处：
//
//	gathernpc_creator.xml  随机组档（与宝箱同一批刷新器，chest.go 同一套按 amount 选点）：
//	                       全树 MineNpc 7,086 项，可采的六类活量约 2,500（鱼群 879、矿 587、
//	                       毒草 360、草药 358、树木 344）；进目录接在随机组宝箱之后
//	                       （spawnRank 3，对象号不打扰既有 NPC / 怪 / 宝箱）
//	gathernpc.xml          静态档（本就在白名单里、对象号不动）：其中的采集物行只是
//	                       打 Gather 标
//
// 不收的 MineNpc：NpcType 153（GatherClone——「宝箱」「箱子」「止血草」…，四千多项，是
// 采集玩法副本里的物件，不常驻）、江湖采集 201/202、活动 109、家园作物（VegetablePlant /
// GardenPlant）、四象（SiXiangNpc）——不是可采类型，照旧不发（随机组档）或照旧当
// 普通物件（静态档）。

import (
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/lifedata"
)

// IsGatherScript 模板行是不是野生采集物（script=MineNpc ＋ 可采 NpcType；类型表见
// lifedata.NodeType*）。
func IsGatherScript(scriptClass string, attrs map[string]string) bool {
	if !strings.EqualFold(strings.TrimSpace(scriptClass), "MineNpc") {
		return false
	}
	return lifedata.GatherableType(int32(attrInt(attrs, "NpcType")))
}

// applyGather 采集物行的字段：Gather 标记、刷新间隔（摆放 RefreshTime / refreshtime；
// 0＝用采集点行的刷新时间，fssoloworld 侧回落）。
func applyGather(spawn *Spawn, p Placement) {
	spawn.Gather = true
	spawn.Refresh = refreshDelay(p.Attrs)
}

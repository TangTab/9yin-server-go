package entergen

// baganchor.go 背包扩容锚点行（扩展页 3/122/124/126）：script=Bag 扩容包
// 使用/拖入扩展格后落锚。行内容（2433 itemBagFrames 同源）：ConfigID +
// BeginPos=19+Σ前序 Boost + EndPos=18+累计 Boost（Word 线型）+ Hardiness=
// 剩余小时（Int32；永久 720）。客户端按锚点行 BeginPos..EndPos 渲染背包中段
// 扩展格（share/rule/newtoolbox.ini [Capacity] BaseCap=18/AddToolBoxCap=2）。
// 过期锚点不下发。
//
// 行推送与背包行同一成对方言（BagItemPushFrames：每槽 0x19 预清 + 0x18 行 +
// 镜像页清位——镜像清位防客户端计数器误删 add 行）；登录整推与运行期整刷
// 同一组帧，重登复现同一视图。

import (
	"fmt"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// BagExtViewOf 背包分类页 → 扩展页视图号（1 道具→3、2 装备→122、
// 3 材料→124、4 任务→126；未知 0）。
func BagExtViewOf(page int) uint16 {
	switch page {
	case 1:
		return 3
	case 2:
		return 122
	case 3:
		return 124
	case 4:
		return 126
	}
	return 0
}

// BagExtPageOf 扩展页视图号 → 背包分类页（逆映射；未知 0）。
func BagExtPageOf(view uint16) int {
	switch view {
	case 3:
		return 1
	case 122:
		return 2
	case 124:
		return 3
	case 126:
		return 4
	}
	return 0
}

// BagExtSlotCapacity 每页扩展格数上限（＝扩展页建视图容量 bagExtViewCapacity）。
// 宿主分配锚位时钳到这里：配置的 AddToolBoxCap 若更大，多出的锚点没有行位。
func BagExtSlotCapacity() int { return bagExtViewCapacity }

// bagAnchorRow 单锚点行（begin/end 由调用方按页内累计算好）。
func bagAnchorRow(anchor rolestate.BagAnchor, begin, end int, nowUnix int64) ([]byte, error) {
	return ViewAddFrame(BagExtViewOf(anchor.Page), uint16(anchor.Slot), []ViewProperty{
		{playerIdx("ConfigID"), StringValue(anchor.ConfigID)},
		{playerIdx("BeginPos"), WordValue(uint16(begin))},
		{playerIdx("EndPos"), WordValue(uint16(end))},
		{playerIdx("Hardiness"), Int32Value(int32(anchorHardinessHours(anchor, nowUnix)))},
	})
}

// anchorHardinessHours 锚点剩余小时（下限 0）。
func anchorHardinessHours(anchor rolestate.BagAnchor, nowUnix int64) int {
	if anchor.Expires <= 0 {
		return 720 // 永久锚点（2433 anchorHardiness 同值）
	}
	hours := int(anchor.Expires-nowUnix) / 3600
	if hours < 0 {
		hours = 0
	}
	return hours
}

// anchorLive 锚点是否仍有效（永久恒真）。
func anchorLive(anchor rolestate.BagAnchor, nowUnix int64) bool {
	return anchor.Expires <= 0 || anchor.Expires > nowUnix
}

// BagAnchorFrames 登录整推：只推有有效锚点的页（页序 1..4）。无锚点零帧——
// 与空背包零帧不变量、ReadyFrames 字节级快照兼容（新视图不需要清位）。
func BagAnchorFrames(state rolestate.RoleState, nowUnix int64) ([][]byte, error) {
	var frames [][]byte
	for page := 1; page <= 4; page++ {
		if !pageHasLiveAnchor(state.BagAnchors, page, nowUnix) {
			continue
		}
		rows, err := BagAnchorPageFrames(state.BagAnchors, page, nowUnix)
		if err != nil {
			return nil, err
		}
		frames = append(frames, rows...)
	}
	return frames, nil
}

// pageHasLiveAnchor 该页是否有未过期锚点。
func pageHasLiveAnchor(anchors []rolestate.BagAnchor, page int, nowUnix int64) bool {
	for _, anchor := range anchors {
		if anchor.Page == page && anchorLive(anchor, nowUnix) {
			return true
		}
	}
	return false
}

// BagAnchorPageFrames 一页扩展格整组（落锚/叠期后的运行期整刷；登录整推
// 复用）：槽 1..容量逐槽 0x19 预清 → 有效锚点则 0x18 行 → 镜像页清位；
// Begin=19+Σ前序、End=18+累计。只剩过期锚点的页只清不加。页号非 1..4
// 报错（不发视图号 0 的帧）。
func BagAnchorPageFrames(anchors []rolestate.BagAnchor, page int, nowUnix int64) ([][]byte, error) {
	ext := BagExtViewOf(page)
	if ext == 0 {
		return nil, fmt.Errorf("bag anchor page %d has no extension view", page)
	}
	mirror := bagMirrorOf(ext)
	var frames [][]byte
	cumulative := 0
	for slot := 1; slot <= bagExtViewCapacity; slot++ {
		frames = append(frames, ViewRemoveFrame(ext, uint16(slot)))
		for _, anchor := range anchors {
			if anchor.Page != page || anchor.Slot != slot || !anchorLive(anchor, nowUnix) {
				continue
			}
			row, err := bagAnchorRow(anchor, 19+cumulative, 18+cumulative+anchor.Boost, nowUnix)
			if err != nil {
				return nil, err
			}
			frames = append(frames, row)
			cumulative += anchor.Boost
			break
		}
		frames = append(frames, ViewRemoveFrame(mirror, uint16(slot)))
	}
	return frames, nil
}

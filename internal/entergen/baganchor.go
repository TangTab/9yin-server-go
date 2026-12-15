package entergen

// baganchor.go 背包扩容锚点行（扩展页 3/122/124/126）：script=Bag 扩容包
// 使用/拖入扩展格后落锚的行。口径＝两份官服抓包（2026-12-01）：
//
// 登录（资料\大号登陆.pcapng，S2C #1647/#1693/#1694/#1872/#1903/#1931）：
//   - 行是**完整物品行**：Type=8 + ConfigID + ItemType + TextureType + ViewID +
//     ColorLevel + UniqueID + Amount + MaxAmount + BindStatus + LogicPack +
//     ArtPack + [按天的包：ValidTime + BeginTime + ValidType] + IsMarketItem +
//     Level + BeginPos + EndPos + [Hardness>0] + MaxHardiness（零值省略）；
//   - 裸 0x18，无清位；过期锚点照发（Hardness 0 省略）。
//
// 运行期放置（资料\建号-05-轻功.pcapng，+74.816 起，msg30 拖入）：
//   - 0x18 行**不带** BeginTime/BeginPos/EndPos（其余同登录行，刚放置时
//     Hardness=MaxHardiness），随后每个属性各一帧 0x10 VIEWOBJ：BeginPos →
//     EndPos →（按天的包）BeginTime → LeftTime（剩余秒，2592000）；
//   - 之后按天的包每 60 秒推一帧 LeftTime（+59.9s 时 2591940）；更新都是
//     单属性帧，不重发行；
//   - 格位窗口按扩展格号固定：Begin=19+(格号-1)×36、End=Begin+Boost-1
//     （扩展格 2 的包 55..72，不是页内累计）。
//
// 无官服样本、按同一方言推的：按小时的包整小时变化时推 Hardness。同页第二个包
// **各占一个扩展格、不叠加**（官服 +74.816 落格 1=19..36、+75.467 落格 2=55..72）。
//
// 数据与算术在 rolestate/baganchor.go；受理链在 fssoloworld/bagtoolbox.go。

import (
	"time"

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

// packRow 扩容包行的字段面：背包页上的包行与扩展页上的锚点行**同一形态**
// （官服两处样本逐属性相同——建号-05-轻功 S #2778（道具页）与 +74.816 落位行），
// 只差格位/起算三项（锚点行才有，且运行期随后各发单属性帧）。
type packRow struct {
	configID, uid                               string
	itemType, textureType, viewID, colorLevel   int
	bind, logicPack, artPack                    int
	validTime, validType                        int // 按天的包才非零
	isMarketItem, level, hardness, maxHardiness int
}

// packRowBaseProps 行首到 Level：Type=8 + ConfigID + ItemType + TextureType +
// ViewID + ColorLevel + UniqueID + Amount + MaxAmount + [BindStatus] +
// [LogicPack] + [ArtPack] + [按天：ValidTime + [BeginTime] + ValidType] +
// [IsMarketItem] + Level（零值省略）。beginTime 非空且按天时插在 ValidTime 后。
func packRowBaseProps(r packRow, amount, maxAmount int, beginTime *int64) []ViewProperty {
	props := []ViewProperty{
		{playerIdx("Type"), ByteValue(8)},
		{playerIdx("ConfigID"), StringValue(r.configID)},
		{playerIdx("ItemType"), Int32Value(int32(r.itemType))},
		{playerIdx("TextureType"), Int32Value(int32(r.textureType))},
		{playerIdx("ViewID"), Int32Value(int32(r.viewID))},
		{playerIdx("ColorLevel"), Int32Value(int32(r.colorLevel))},
		{playerIdx("UniqueID"), StringValue(r.uid)},
		{playerIdx("Amount"), Int32Value(int32(amount))},
		{playerIdx("MaxAmount"), Int32Value(int32(maxAmount))},
	}
	for _, prop := range []struct {
		name  string
		value int
	}{{"BindStatus", r.bind}, {"LogicPack", r.logicPack}, {"ArtPack", r.artPack}} {
		if prop.value != 0 {
			props = append(props, ViewProperty{playerIdx(prop.name), Int32Value(int32(prop.value))})
		}
	}
	if r.validTime > 0 { // 按天的包才带计时
		props = append(props, ViewProperty{playerIdx("ValidTime"), Int32Value(int32(r.validTime))})
		if beginTime != nil {
			props = append(props, ViewProperty{playerIdx("BeginTime"), Int64Value(*beginTime)})
		}
		props = append(props, ViewProperty{playerIdx("ValidType"), Int32Value(int32(r.validType))})
	}
	if r.isMarketItem != 0 {
		props = append(props, ViewProperty{playerIdx("IsMarketItem"), Int32Value(int32(r.isMarketItem))})
	}
	return append(props, ViewProperty{playerIdx("Level"), ByteValue(byte(r.level))})
}

// packHardinessProps 行尾耐久族：[Hardness>0] + [MaxHardiness>0]（过期锚点
// Hardness 0 省略——官服登录行口径）。
func packHardinessProps(hardness, maxHardiness int) []ViewProperty {
	var props []ViewProperty
	if hardness > 0 {
		props = append(props, ViewProperty{playerIdx("Hardiness"), Int32Value(int32(hardness))})
	}
	if maxHardiness > 0 {
		props = append(props, ViewProperty{playerIdx("MaxHardiness"), Int32Value(int32(maxHardiness))})
	}
	return props
}

// bagAnchorRow 锚点行。login＝登录整推形态（行里带 BeginTime 与格位）；否则
// 是运行期放置形态（这三样随后各发单属性帧，见 BagAnchorPlaceFrames）。
func bagAnchorRow(anchor rolestate.BagAnchor, nowUnix int64, login bool) ([]byte, error) {
	var beginTime *int64
	if login {
		beginTime = &anchor.Begin
	}
	props := packRowBaseProps(packRow{
		configID: anchor.ConfigID, uid: anchor.UID,
		itemType: anchor.ItemType, textureType: anchor.TextureType, viewID: anchor.Page, colorLevel: anchor.ColorLevel,
		bind: anchor.Bind, logicPack: anchor.LogicPack, artPack: anchor.ArtPack,
		validTime: anchor.ValidTime, validType: anchor.ValidType,
		isMarketItem: anchor.IsMarketItem, level: anchor.Level,
	}, 1, 1, beginTime)
	if login {
		props = append(props,
			ViewProperty{playerIdx("BeginPos"), WordValue(uint16(anchor.BeginPos()))},
			ViewProperty{playerIdx("EndPos"), WordValue(uint16(anchor.EndPos()))},
		)
	}
	props = append(props, packHardinessProps(anchor.Hardness(nowUnix), anchor.MaxHardiness)...)
	return ViewAddFrame(BagExtViewOf(anchor.Page), uint16(anchor.Slot), props)
}

// BagPackStatic 扩容包（script=Bag、ItemType=31）在背包页上的行要带的模板
// 字段（宿主从物品目录取）。
type BagPackStatic struct {
	ItemType, TextureType, ViewID, ColorLevel int
	LogicPack, ArtPack                        int
	ValidTime, ValidType                      int // 按天的包才非零
	IsMarketItem, Level, MaxHardiness         int
}

// BagPackSource 扩容包模板钩子：非受理范围的包 ok=false（行照 bagItemViewRow
// 旧形态）。
var BagPackSource func(configID string) (BagPackStatic, bool)

// bagPackViewRow 背包页上的扩容包行（官服建号-05-轻功 S #2778/#2781/#2784…：
// 四个分类页同形）——与落位后的锚点行同一属性序，不带格位/起算；包还在背包里
// 计时没开始，Hardness＝MaxHardiness；从扩展页取下的包（PackRemain>0）按剩余
// 小时显示（向上取整，同锚点行 Hardness 口径）。客户端右键放包靠这行认ItemType=31/
// ViewID/耐久，缺属性右键不出请求（2026-12-01 真机：最小行右键零上行）。
func bagPackViewRow(item rolestate.BagItem, p BagPackStatic) []ViewProperty {
	uid := item.UID
	if uid == "" {
		uid = itemUIDOf(item.Seq, item.Slot)
	}
	amount := item.Amount
	if amount <= 0 {
		amount = 1
	}
	hardness := p.MaxHardiness
	if item.PackRemain > 0 {
		remain := item.PackRemain
		if p.ValidTime > 0 { // 按天的包记的是绝对到期 unix 秒（Expires 原值）
			remain -= time.Now().Unix()
		}
		if remain > 0 {
			hardness = int((remain + 3599) / 3600) // 向上取整，同锚点行 Hardness 口径
		}
	}
	props := packRowBaseProps(packRow{
		configID: item.ConfigID, uid: uid,
		itemType: p.ItemType, textureType: p.TextureType, viewID: p.ViewID, colorLevel: p.ColorLevel,
		bind: item.Bind, logicPack: p.LogicPack, artPack: p.ArtPack,
		validTime: p.ValidTime, validType: p.ValidType,
		isMarketItem: p.IsMarketItem, level: p.Level, maxHardiness: p.MaxHardiness,
	}, amount, maxAmountOf(item), nil)
	return append(props, packHardinessProps(hardness, p.MaxHardiness)...)
}

// anchorPropFrames 锚点视图对象上逐属性单帧（0x10 VIEWOBJ：objectID=扩展页、
// ownerID=格号）。属性顺序即帧序。
func anchorPropFrames(anchor rolestate.BagAnchor, props ...IndexedProperty) ([][]byte, error) {
	frames := make([][]byte, 0, len(props))
	for _, prop := range props {
		frame, err := ObjectPropertyFrame(uint32(BagExtViewOf(anchor.Page)), uint32(anchor.Slot), 1,
			[]IndexedProperty{prop})
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	return frames, nil
}

// BagAnchorFrames 登录整推：有锚点的页按格号逐行裸 0x18（过期锚点照发）；
// 无锚点零帧（与空背包零帧不变量、ReadyFrames 字节级快照兼容）。
func BagAnchorFrames(state rolestate.RoleState, nowUnix int64) ([][]byte, error) {
	var frames [][]byte
	for page := 1; page <= 4; page++ {
		for slot := 1; slot <= bagExtViewCapacity; slot++ {
			for _, anchor := range state.BagAnchors {
				if anchor.Page != page || anchor.Slot != slot {
					continue
				}
				row, err := bagAnchorRow(anchor, nowUnix, true)
				if err != nil {
					return nil, err
				}
				frames = append(frames, row)
			}
		}
	}
	return frames, nil
}

// BagAnchorPlaceFrames 新锚点落位（官服 +74.816..+74.900 帧序）：0x18 行（不带
// 格位/起算）→ BeginPos → EndPos →（按天的包）BeginTime → LeftTime。
func BagAnchorPlaceFrames(anchor rolestate.BagAnchor, nowUnix int64) ([][]byte, error) {
	row, err := bagAnchorRow(anchor, nowUnix, false)
	if err != nil {
		return nil, err
	}
	props := []IndexedProperty{
		NamedProperty("BeginPos", WordValue(uint16(anchor.BeginPos()))),
		NamedProperty("EndPos", WordValue(uint16(anchor.EndPos()))),
	}
	if anchor.ValidTime > 0 {
		props = append(props,
			NamedProperty("BeginTime", Int64Value(anchor.Begin)),
			NamedProperty("LeftTime", Int32Value(int32(anchor.LeftSeconds(nowUnix)))),
		)
	}
	frames, err := anchorPropFrames(anchor, props...)
	if err != nil {
		return nil, err
	}
	return append([][]byte{row}, frames...), nil
}

// BagAnchorUpdateFrames 到点后的属性更新（单属性帧，不重发行）：按天的
// 包推 LeftTime（剩余秒），按小时的包推 Hardness（剩余整小时；到 0 也推，
// 客户端据 Hardiness<=0 判过期）。
func BagAnchorUpdateFrames(anchor rolestate.BagAnchor, nowUnix int64) ([][]byte, error) {
	if !anchor.Timed() {
		return nil, nil
	}
	if anchor.ValidTime > 0 {
		return anchorPropFrames(anchor, NamedProperty("LeftTime", Int32Value(int32(anchor.LeftSeconds(nowUnix)))))
	}
	return anchorPropFrames(anchor, NamedProperty("Hardiness", Int32Value(int32(anchor.Hardness(nowUnix)))))
}

// BagAnchorRemoveFrames 删锚点：扩展页该格 0x19。
func BagAnchorRemoveFrames(page, slot int) []byte {
	return ViewRemoveFrame(BagExtViewOf(page), uint16(slot))
}

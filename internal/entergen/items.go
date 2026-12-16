package entergen

// 背包物品视图行（2433 线 inventory_frames.go itemCommonProps/pushBagItemFrames
// 口径）：行属性集按本仓 2433 属性表名解析（ConfigID/ItemType/Amount/
// MaxAmount/BindStatus/UniqueID——idx 与参考端 golden 表不同，名寻址免错位）；
// 行推送「0x19 预清 + 0x18 行」成对方言（客户端对重复 slot 行残留敏感）。

import (
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// 背包容器视图编号（2433 线 bagViewOf：ViewID 分类页 → wire 视图；
// 1 道具/2 装备/3 材料/4 任务，道具页=视图 2）。
const equipDollView uint16 = 1 // View1 纸娃娃（行号=身体槽位）

func bagViewOf(viewID int) uint16 {
	switch viewID {
	case 2:
		return 121 // 装备页
	case 3:
		return 123 // 材料页
	case 4:
		return 125 // 任务页
	default:
		return 2 // 道具页（ViewID 1）
	}
}

// BagViewOf 背包分类页 → wire 视图（bagViewOf 导出面：购销/移除等
// 服务端业务共用）。
func BagViewOf(viewID int) uint16 { return bagViewOf(viewID) }

// bagViewMirror 背包页视图 → 时装镜像页（2433 线 fashionMirror 同表）：
// 分类页 2/121/123/125 与扩展页 3/122/124/126 各有镜像；行推送成对清位
// 防客户端计数器误删 add 行。
var bagViewMirror = map[uint16]uint16{
	2: 174, 3: 175, 121: 176, 122: 177, 123: 178, 124: 179, 125: 180, 126: 181,
}

// bagMirrorOf 背包页视图 → 时装镜像页（无镜像页返回原视图）。
func bagMirrorOf(view uint16) uint16 {
	if mirror, ok := bagViewMirror[view]; ok {
		return mirror
	}
	return view
}

// BagMirrorOf 背包页视图 → 时装镜像页（导出面：服务端删行链镜像清位
// 共用；无镜像页返回原视图）。
func BagMirrorOf(view uint16) uint16 { return bagMirrorOf(view) }

// ViewRemoveFrame 0x19 视图删行：[19][u16 vid][u16 idx]（5B；行推送
// 预清/删除共用）。
func ViewRemoveFrame(viewID, objectIndex uint16) []byte {
	msg := make([]byte, 5)
	msg[0] = 0x19
	putU16(msg, 1, viewID)
	putU16(msg, 3, objectIndex)
	return msg
}

// ViewSwapFrame 0x2B 视图行交换：[2B][u16 vid][u16 a][u16 b]（7B，
// ServerViewChange）。官服整理背包的落位帧；包内 m30 挪到空格官服也只回
// 这一帧（a=源格，b=空格）。
func ViewSwapFrame(viewID, a, b uint16) []byte {
	msg := make([]byte, 7)
	msg[0] = 0x2B
	putU16(msg, 1, viewID)
	putU16(msg, 3, a)
	putU16(msg, 5, b)
	return msg
}

// BagRowRemoveFrames 背包行删行帧组（页清位 + 镜像页清位成对——2433
// 线 pushBagItemFrames 同款防回归形态；wire 视图号）。
func BagRowRemoveFrames(view, slot uint16) [][]byte {
	return [][]byte{ViewRemoveFrame(view, slot), ViewRemoveFrame(bagMirrorOf(view), slot)}
}

// BagWireViewOf 分类页 → 线上的视图号（bagViewOf 的导出名：宿主回放穿脱时用）。
func BagWireViewOf(viewID int) uint16 { return bagViewOf(viewID) }

// ItemStaticSource 物品目录静态联查钩子（宿主注入 itemdata Definition 的
// LogicPack/FuncPack/Level 映射）。官服背包行带 LogicPack/FuncPack（初始
// 账号抓包 ViewAdd 十项：…Amount MaxAmount LogicPack FuncPack）：客户端
// 删除闸门 game_hand.lua 在 custom_delete_item 前查行对象
// QueryProp("LogicPack") → STATIC_DATA_ITEM_LOGIC 的 CantDelete——行缺
// LogicPack 时客户端拦不住「不能丢弃」件，上行后服务端静默拒收＝看起来
// 「删不掉且无提示」。Level 是装备域描述键位（tips_func_equip
// get_desc_info 拼 desc_<ConfigID>_<Level>，目录真值——玉匣子 8；行发 0
// ＝描述键变 desc_…_0）。nil/未命中＝行不带 LogicPack/FuncPack、Level
// 回落 0（旧行为）。
var ItemStaticSource func(configID string) (logic, funcPack, level int)

// ItemArtPackFunc 装备外观包取面：装备 ConfigID → itemartstatic.ini 的节号。
type ItemArtPackFunc func(configID string) (int, bool)

var itemArtPack atomic.Pointer[ItemArtPackFunc]

// SetItemArtPack 登记装备外观包取面（nil＝撤销）。装备行帧的 ArtPack——客户端按它
// 查装备图标（官服戴帽抓包的纸娃娃行带 ArtPack=1304；官服行不发 Photo）。nil /
// 未命中＝行不带。
func SetItemArtPack(fn ItemArtPackFunc) {
	if fn == nil {
		itemArtPack.Store(nil)
		return
	}
	itemArtPack.Store(&fn)
}

// BlendSourceFunc 图纸取面：实例上绑的图纸 ConfigID → 外观包节号（行帧 ReplacePack
// 的值）。
type BlendSourceFunc func(blend string) (int, bool)

var blendSource atomic.Pointer[BlendSourceFunc]

// SetBlendSource 登记图纸取面（nil＝撤销）。nil / 未命中＝图纸不在目录里，按没绑处理。
func SetBlendSource(fn BlendSourceFunc) {
	if fn == nil {
		blendSource.Store(nil)
		return
	}
	blendSource.Store(&fn)
}

// blendArtOf 实例上绑的图纸 → 外观包节号；没绑 / 图纸不在目录里 / 宿主没登记给 0。
func blendArtOf(blend string) int {
	if blend == "" {
		return 0
	}
	fn := blendSource.Load()
	if fn == nil {
		return 0
	}
	art, ok := (*fn)(blend)
	if !ok || art <= 0 {
		return 0
	}
	return art
}

// appendLookSource 装备行帧的外观来源段（官服位序：在 EquipType 之前）：绑了图纸
// （blendArt > 0）发 ReplacePack + ReplaceID，否则发装备自己的 ArtPack（宿主登记了
// 外观包取面才有）。
func appendLookSource(props []ViewProperty, configID, blend string, blendArt int) []ViewProperty {
	if blendArt > 0 {
		return append(props,
			ViewProperty{playerIdx("ReplacePack"), Int32Value(int32(blendArt))},
			ViewProperty{playerIdx("ReplaceID"), StringValue(blend)},
		)
	}
	if fn := itemArtPack.Load(); fn != nil {
		if art, ok := (*fn)(configID); ok && art > 0 {
			props = append(props, ViewProperty{playerIdx("ArtPack"), Int32Value(int32(art))})
		}
	}
	return props
}

// appendPhoto 直发图标（原位序：装备域之后）；绑了图纸的件不发——客户端
// query_equip_photo_by_sex 里直发 Photo 优先级最高，会盖住 ReplacePack，图标得跟图纸走。
func appendPhoto(props []ViewProperty, photo string, blendArt int) []ViewProperty {
	if photo == "" || blendArt > 0 {
		return props
	}
	return append(props, ViewProperty{playerIdx("Photo"), StringValue(photo)})
}

// bagItemViewRow 背包行属性集（itemCommonProps 六项＋官服 LogicPack/
// FuncPack；Amount 下发实际堆叠数、UniqueID 实例身份——强化/随机属性
// 键控位，空串可省）。
func bagItemViewRow(item rolestate.BagItem) []ViewProperty {
	if BagPackSource != nil { // 扩容包＝官服整行形态（与锚点行同形），不走最小行/装备行
		if pack, ok := BagPackSource(item.ConfigID); ok {
			return bagPackViewRow(item, pack)
		}
	}
	uid := item.UID
	if uid == "" {
		uid = itemUIDOf(item.Seq, item.Slot)
	}
	var logic, funcPack, level int
	if ItemStaticSource != nil {
		logic, funcPack, level = ItemStaticSource(item.ConfigID)
	}
	level = itemLevelOf(item.ItemTraits, level)
	props := []ViewProperty{
		{playerIdx("ConfigID"), StringValue(item.ConfigID)},
		{playerIdx("ItemType"), Int32Value(int32(item.ItemType))},
		{playerIdx("Amount"), Int32Value(int32(item.Amount))},
		{playerIdx("MaxAmount"), Int32Value(int32(maxAmountOf(item)))},
		{playerIdx("BindStatus"), Int32Value(int32(item.Bind))},
		{playerIdx("UniqueID"), StringValue(uid)},
	}
	if logic > 0 {
		props = append(props, ViewProperty{playerIdx("LogicPack"), Int32Value(int32(logic))})
	}
	if funcPack > 0 {
		props = append(props, ViewProperty{playerIdx("FuncPack"), Int32Value(int32(funcPack))})
	}
	// 装备页行补装备域（2433 bagRowViewAdd 同款：EquipType 必须真值否则不渲染；
	// 其余缺省 Hardiness 族=100、ColorLevel=1、Level=0）。开光位与直列属性 / 套装号按
	// 官服行形态：不可开光的件不带开光位（equipbuild.go）。
	if item.ViewID == 2 {
		colorLevel := item.ColorLevel
		if colorLevel <= 0 {
			colorLevel = 1
		}
		hardiness, maxHardiness := instanceHardiness(item.ItemTraits)
		blendArt := blendArtOf(item.Blend)
		props = appendLookSource(props, item.ConfigID, item.Blend, blendArt)
		props = append(props, ViewProperty{playerIdx("EquipType"), StringValue(item.EquipType)})
		if static, ok := equipStaticAttrs(item.ConfigID); ok {
			props = append(props, static...)
		}
		props = appendEquipBuildProps(props, equipBuildOf(item.ConfigID, item.ItemTraits))
		props = append(props,
			ViewProperty{playerIdx("RecoverFlag"), ByteValue(0)},
			ViewProperty{playerIdx("ColorLevel"), Int32Value(int32(colorLevel))},
			ViewProperty{playerIdx("Hardiness"), Int32Value(hardiness)},
			ViewProperty{playerIdx("MaxHardiness"), Int32Value(maxHardiness)},
			ViewProperty{playerIdx("Level"), ByteValue(byte(level))},
		)
		props = appendPhoto(props, item.Photo, blendArt)
		props = appendAffixEffectProp(props, item.ConfigID, item.ItemTraits)
		if item.Treasure != nil && IsTreasureRow(item.ConfigID, item.EquipType, item.ItemType) {
			props = append(props, treasureViewProps(item.ConfigID, item.Treasure)...)
		}
	}
	return props
}

// appendAffixEffectProp 装备行的词条位与特效包位：实例自己的词条（模板前缀之外）发 PropBuilt
// 串；模板有特效包的发 EffectPackID（官服行同款——带模板值，模板没有就不带；两位各管各的，
// 可以同时带）。词条本身都在记录行上（itemRecordFrames）；别的件两位都不带。
func appendAffixEffectProp(props []ViewProperty, configID string, traits rolestate.ItemTraits) []ViewProperty {
	affixes := equipAffixesOf(configID, traits)
	if built := propBuiltOf(traits.Built, affixes.extraProps, affixes.extraSkills); built != "" {
		props = append(props, ViewProperty{playerIdx("PropBuilt"), StringValue(built)})
	}
	if fn := equipItems.Load(); fn != nil {
		if attrs, ok := (*fn)(configID); ok && attrs.EffectPack > 0 {
			props = append(props, ViewProperty{playerIdx("EffectPackID"), Int32Value(int32(attrs.EffectPack))})
		}
	}
	return props
}

// itemLevelOf 行帧 Level：实例等级（宝物精炼后写 QLV）> 目录真值 > 0；钳 0..255。
func itemLevelOf(t rolestate.ItemTraits, catalog int) int {
	level := catalog
	if t.Level > 0 {
		level = t.Level
	}
	if level < 0 || level > 255 {
		return 0
	}
	return level
}

// propBuiltOf 实例自己的词条在行帧上的串（物品行的 PropBuilt）：开光出来的词条（built，
// 按开的顺序记好的 "1,<属性包>" / "2,<招式包>"）优先；否则属性词条 "1,<proppack>;"、招式
// 词条 "2,<skillpack>;"，按实例里的引用次序。模板包不进这个串（它们只在记录行上）。
func propBuiltOf(built, props, skills []string) string {
	var b strings.Builder
	for _, token := range built {
		b.WriteString(token)
		b.WriteString(";")
	}
	if len(built) > 0 {
		return b.String()
	}
	for _, pid := range props {
		b.WriteString("1,")
		b.WriteString(pid)
		b.WriteString(";")
	}
	for _, pid := range skills {
		b.WriteString("2,")
		b.WriteString(pid)
		b.WriteString(";")
	}
	return b.String()
}

// instanceHardiness 实例属性面在行帧上的耐久：旧档零值回落 100 / 100。（开光位不在这里：
// 模板不可开光的件行上不带，可开光的走 equipBuildOf。）
func instanceHardiness(t rolestate.ItemTraits) (hardiness, maxHardiness int32) {
	hardiness, maxHardiness = int32(t.Hardiness), int32(t.MaxHardiness)
	if hardiness <= 0 {
		hardiness = 100
	}
	if maxHardiness <= 0 {
		maxHardiness = 100
	}
	return hardiness, maxHardiness
}

// itemUIDOf 实例身份合成（2433 itemUID 同形：md5 前 8 字节 hex=16 字符；
// Seq 全档唯一且随存档持久——重登稳定）——旧档行的回落；新获取的件在入包时
// 已经带了获取时生成的 UID（rolestate.NewItemUID）。
func itemUIDOf(seq int64, slot int) string {
	seed := fmt.Sprintf("bag:%d:%d", seq, slot)
	digest := md5.Sum([]byte(seed))
	return hex.EncodeToString(digest[:8])
}

// ItemUIDOf 装备 / 背包件在行帧上的实例身份（导出面：宿主按客户端回传的 uid 找件——
// 梳妆阁保存形象回传的就是行上的 UniqueID；旧档没 UID 的件按同一规则合成）。
func ItemUIDOf(uid string, seq int64, slot int) string {
	if uid != "" {
		return uid
	}
	return itemUIDOf(seq, slot)
}

// maxAmountOf 堆叠上限：行值（入包时取自物品模板行 MaxAmount——ini/Item
// 构建产物，itemdata 目录）> 无行值回落「与 Amount 等值、单件为 1」（物品
// 目录缺席/旧档行；客户端聚合显示不依赖此值）。
func maxAmountOf(item rolestate.BagItem) int {
	if item.MaxAmount > 0 {
		return item.MaxAmount
	}
	if item.Amount > 1 {
		return item.Amount
	}
	return 1
}

// ViewItemPushFrames 任意视窗（如 VIEWPORT_DROP_BOX=80）的单格物品同步帧：
// 0x18(viewID, slot, props) + 装备/宝物 0x11(target=1, obj=viewID, owner=slot)。
// 复用 bagItemViewRow(item) 与 itemRecordFrames；不发背包镜像页 0x19；
// 非装备行补发 ColorLevel（form_droppick.lua:254 全行着色依赖）。
func ViewItemPushFrames(viewID, slot uint16, item rolestate.BagItem) ([][]byte, error) {
	props := bagItemViewRow(item)
	colorIdx := playerIdx("ColorLevel")
	hasColor := false
	for _, p := range props {
		if p.Index == colorIdx {
			hasColor = true
			break
		}
	}
	if !hasColor {
		colorLevel := item.ColorLevel
		if colorLevel <= 0 {
			colorLevel = 1
		}
		props = append(props, ViewProperty{colorIdx, Int32Value(int32(colorLevel))})
	}
	row, err := ViewAddFrame(viewID, slot, props)
	if err != nil {
		return nil, err
	}
	records, err := itemRecordFrames(uint32(viewID), slot, item.ConfigID, item.EquipType, item.ItemType, item.ItemTraits)
	if err != nil {
		return nil, err
	}
	return append([][]byte{row}, records...), nil
}

// BagItemPushFrames 单件入包推送（三元组：0x19 预清 + 0x18 行 + 0x19
// 镜像页清位——2433 线 pushBagItemFrames 同款，镜像清位防客户端计数器
// 误删 add 行；GM 发放/后续拾取链共用；slot=行 objectIndex）。带词条的件
// 追加词条记录行（0x11 target=1，登录整推/穿脱回包同路——行对象每次重建
// 记录行都要重挂）。
func BagItemPushFrames(item rolestate.BagItem) ([][]byte, error) {
	view := bagViewOf(item.ViewID)
	slot := uint16(item.Slot)
	row, err := ViewAddFrame(view, slot, bagItemViewRow(item))
	if err != nil {
		return nil, err
	}
	out := [][]byte{ViewRemoveFrame(view, slot), row, ViewRemoveFrame(bagMirrorOf(view), slot)}
	records, err := itemRecordFrames(uint32(view), slot, item.ConfigID, item.EquipType, item.ItemType, item.ItemTraits)
	if err != nil {
		return nil, err
	}
	return append(out, records...), nil
}

// BagItemViewFrames 全背包行推送（Ready 段空容器族之后；空背包零帧）。
func BagItemViewFrames(state rolestate.RoleState) ([][]byte, error) {
	frames := make([][]byte, 0, len(state.BagItems)*2)
	for _, item := range state.BagItems {
		push, err := BagItemPushFrames(item)
		if err != nil {
			return nil, err
		}
		frames = append(frames, push...)
	}
	return frames, nil
}

// equipItemViewRow View1 纸娃娃行属性集（2433 线 equipmentViewAdd 同款：
// 通用 6 项 + EquipType 真值 + 精炼/耐久/品阶族；行号=身体槽位）。Level
// 取目录真值（bagItemViewRow 同口径：描述键 desc_<ConfigID>_<Level>）。
func equipItemViewRow(item rolestate.EquipItem) []ViewProperty {
	uid := item.UID
	if uid == "" {
		uid = itemUIDOf(item.Seq, item.Slot)
	}
	colorLevel := item.ColorLevel
	if colorLevel <= 0 {
		colorLevel = 1
	}
	var level int
	if ItemStaticSource != nil {
		_, _, level = ItemStaticSource(item.ConfigID)
	}
	level = itemLevelOf(item.ItemTraits, level)
	hardiness, maxHardiness := instanceHardiness(item.ItemTraits)
	props := []ViewProperty{
		{playerIdx("ConfigID"), StringValue(item.ConfigID)},
		{playerIdx("ItemType"), Int32Value(int32(item.ItemType))},
		{playerIdx("Amount"), Int32Value(1)},
		{playerIdx("MaxAmount"), Int32Value(1)},
		{playerIdx("BindStatus"), Int32Value(int32(item.Bind))},
		{playerIdx("UniqueID"), StringValue(uid)},
	}
	// 外观来源段：绑了图纸发 ReplacePack + ReplaceID（梳妆阁列表按 ReplaceID 认图纸），
	// 否则发装备自己的 ArtPack（官服戴帽抓包的纸娃娃行带 ArtPack=1304）。
	props = appendLookSource(props, item.ConfigID, item.Blend, blendArtOf(item.Blend))
	props = append(props, ViewProperty{playerIdx("EquipType"), StringValue(item.EquipType)})
	// 模板位：直列属性（外防 / 伤害区间）与套装号；开光位（官服纸娃娃行同款）。
	if static, ok := equipStaticAttrs(item.ConfigID); ok {
		props = append(props, static...)
	}
	props = appendEquipBuildProps(props, equipBuildOf(item.ConfigID, item.ItemTraits))
	props = append(props,
		ViewProperty{playerIdx("RecoverFlag"), ByteValue(0)},
		ViewProperty{playerIdx("ColorLevel"), Int32Value(int32(colorLevel))},
		ViewProperty{playerIdx("Hardiness"), Int32Value(hardiness)},
		ViewProperty{playerIdx("MaxHardiness"), Int32Value(maxHardiness)},
		ViewProperty{playerIdx("Level"), ByteValue(byte(level))},
	)
	props = appendAffixEffectProp(props, item.ConfigID, item.ItemTraits)
	if item.Treasure != nil && IsTreasureRow(item.ConfigID, item.EquipType, item.ItemType) {
		props = append(props, treasureViewProps(item.ConfigID, item.Treasure)...)
	}
	return props
}

// EquipRowFrame 单件纸娃娃行（穿戴帧组用：0x19 槽位清 + 本行成对）。
func EquipRowFrame(item rolestate.EquipItem) ([]byte, error) {
	return ViewAddFrame(equipDollView, uint16(item.Slot), equipItemViewRow(item))
}

// EquipRowPushFrames 单件纸娃娃行＋词条记录行（穿戴帧组用：0x19 槽位清 +
// 0x18 行 + 0x11 target=1 词条行——行对象重建后记录行都要重挂）。
func EquipRowPushFrames(item rolestate.EquipItem) ([][]byte, error) {
	row, err := EquipRowFrame(item)
	if err != nil {
		return nil, err
	}
	records, err := itemRecordFrames(uint32(equipDollView), uint16(item.Slot), item.ConfigID, item.EquipType, item.ItemType, item.ItemTraits)
	if err != nil {
		return nil, err
	}
	return append([][]byte{row}, records...), nil
}

// EquipViewFrames 全纸娃娃行推送（登录整推——2433 线 inventoryFrames
// 序：纸娃娃行先于背包行；空装备零帧）。
func EquipViewFrames(state rolestate.RoleState) ([][]byte, error) {
	frames := make([][]byte, 0, len(state.Equips))
	for _, item := range state.Equips {
		push, err := EquipRowPushFrames(item)
		if err != nil {
			return nil, err
		}
		frames = append(frames, push...)
	}
	return frames, nil
}

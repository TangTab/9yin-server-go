// treasureframe.go 异宝（宝物）的帧面：三张宝物记录行、预览行发布、记录格/
// 清表的 target=1 变体、视图重建后的 0x10 物品属性通知。
//
// 形态取自参考服（9yin-go-server2 item_records.go，真机跑通）；三张表的
// schema 走 0x0A 官方全表自足（RandomPropRec 6 列 / RandomSkillRec 4 列 /
// TempTersureRec 8 列，已与官方表逐字节核对同位同列型）。官服帧无样本
// （设计书 Q-E9 同源风险）。
//
// 记录行寻址方言：target=1、objectID=线视图、ownerID=背包/装备槽位。行加是
// 插行 0 语义——权威行与预览行都**倒序发射**，发完客户端行序与源表序一致。
package entergen

import (
	"encoding/binary"
	"fmt"
	"sync/atomic"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/doll"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/treasure"
)

// recordTargetItem 物品行记录的 target 位。
const recordTargetItem byte = 1

var (
	recordRandomProp  = clientdata.MustRecordIndexByName("RandomPropRec")
	recordRandomSkill = clientdata.MustRecordIndexByName("RandomSkillRec")
	recordTempTersure = clientdata.MustRecordIndexByName("TempTersureRec")

	// 宝物专属视图属性（官方 0x09 表原生名；HhtTaoluValue / TreasureStar 是
	// 参考服自造名，客户端零引用，不带）。
	propTaoLuValue          = playerIdx("TaoLuValue")
	propTaoLuID             = playerIdx("TaoLuID")
	propTersureType         = playerIdx("TersureType")
	propSecondTaoLuCounts   = playerIdx("SecondTaoLuCounts")
	propSecondTaoLuDisabled = playerIdx("SecondTaoLuDisabled")
	propSecondTaoLuActive   = playerIdx("SecondTaoLuActive")
	propSecondTaoLuAllow    = playerIdx("SecondTaoLuAllow")
	propCurGrandPropCounts  = playerIdx("CurGrandPropCounts")
	propReqLevel            = playerIdx("ReqLevel")

	propAmountIdx = playerIdx("Amount")
)

// TreasureStaticSource 宝物模板静态联查钩子（宿主注入 equipdata.Item.TersureType）；
// nil/未命中＝TersureType 发 0（客户端按普通宝物处理）。
var TreasureStaticSource func(configID string) (tersureType int)

// RecordRandomPropIndex RandomPropRec 的官方表下标（属性行锁定 0x13 用）。
func RecordRandomPropIndex() uint16 { return recordRandomProp }

// BagPageOfWireView 线视图号（主视图或镜像页）→ 背包分类页 1..4；未知 0。
// 客户端 688 请求里的 view 可能是镜像页（装备背包 121 的镜像 176）。
func BagPageOfWireView(wire uint16) int {
	for page := 1; page <= 4; page++ {
		if bagViewOf(page) == wire || bagMirrorOf(bagViewOf(page)) == wire {
			return page
		}
	}
	return 0
}

// IsTreasureRow 这行物品是不是宝物（ConfigID 前缀 / EquipType / ItemType 任一）。
func IsTreasureRow(configID, equipType string, itemType int) bool {
	return treasure.IsTreasure(configID, equipType, itemType)
}

// IsDollRow 这行物品是不是翡翠娃娃（internal/doll：ConfigID 前缀 / EquipType /
// ItemType 任一）。娃娃的权威行与宝物同一张 RandomPropRec（propstore 节号＋值），
// 只有基础属性行、没有招式行。
func IsDollRow(configID, equipType string, itemType int) bool {
	return doll.IsDoll(configID, equipType, itemType)
}

// DollPropNameFunc 娃娃属性行的 propstore 节号 → 面板属性名。
type DollPropNameFunc func(store int32) (string, bool)

// dollPropName 宿主注入的娃娃属性名取面（internal/doll.Tables.PropName）；
// nil＝没登记（娃娃实例的属性行不进面板）。
var dollPropName atomic.Pointer[DollPropNameFunc]

// SetDollPropName 登记 / 撤销娃娃属性名取面。
func SetDollPropName(fn DollPropNameFunc) {
	if fn == nil {
		dollPropName.Store(nil)
		return
	}
	dollPropName.Store(&fn)
}

// itemRecordFrames 一件物品的记录行集——宝物 / 翡翠娃娃走 RandomPropRec /
// RandomSkillRec / TempTersureRec（权威显示轨），且**不再**发 PropModifyPackRec /
// SkillModifyPackRec（两套同发客户端 tooltip 会把词条渲染两遍）；普通装备照旧。
// 实例没有词条的特殊武器（镇派兵器 / 倚天剑）：词条在模板上，模板包走同一条记录行
// 通道（实例已烙词条的仍以实例为准，与面板的「实例权威」同规则）。
func itemRecordFrames(objectID uint32, slot uint16, configID, equipType string, itemType int, traits rolestate.ItemTraits) ([][]byte, error) {
	if traits.Treasure != nil && (IsTreasureRow(configID, equipType, itemType) || IsDollRow(configID, equipType, itemType)) {
		return TreasureRecordFrames(objectID, slot, traits.Treasure)
	}
	props, skills := traits.Props, traits.Skills
	if len(props)+len(skills) == 0 {
		if packs, ok := specialWeaponPacksOf(configID); ok {
			props, skills = packs.Props, packs.Skills
		}
	}
	return ItemAffixRecordFrames(objectID, slot, props, skills)
}

// treasureViewProps 宝物行的专属视图属性；只对宝物调用（普通装备多发会让
// tooltip 带上宝物专属行）。
func treasureViewProps(configID string, st *rolestate.TreasureState) []ViewProperty {
	var tersureType int
	if TreasureStaticSource != nil {
		tersureType = TreasureStaticSource(configID)
	}
	props := []ViewProperty{
		{propTaoLuValue, Int32Value(st.TersureTaoLuValue)},
	}
	if st.TaoluID != "" {
		props = append(props, ViewProperty{propTaoLuID, StringValue(st.TaoluID)})
	}
	return append(props,
		ViewProperty{propTersureType, Int32Value(int32(tersureType))},
		ViewProperty{propSecondTaoLuCounts, Int32Value(st.SecondTaoLuCounts)},
		ViewProperty{propSecondTaoLuDisabled, Int32Value(st.SecondTaoLuDisabled)},
		ViewProperty{propSecondTaoLuActive, Int32Value(st.SecondTaoLuActive)},
		// Allow 恒 1：客户端靠它放开副套路入口。
		ViewProperty{propSecondTaoLuAllow, Int32Value(1)},
		ViewProperty{propCurGrandPropCounts, Int32Value(st.Star)},
		ViewProperty{propReqLevel, Int32Value(st.TersureReqLevel)},
	)
}

// TreasureRecordFrames 一件宝物的记录行集：RandomPropRec → RandomSkillRec（各
// 自倒序）→ TempTersureRec 预览行（先清后倒序；预览不属于权威记录，视图重建
// 会连同记录一起丢弃，必须在这里顺带重挂）。无权威行返回空集。
func TreasureRecordFrames(objectID uint32, slot uint16, st *rolestate.TreasureState) ([][]byte, error) {
	if st == nil {
		return nil, nil
	}
	var frames [][]byte
	for i := len(st.RandomProps) - 1; i >= 0; i-- {
		p := st.RandomProps[i]
		frame, err := RecordAddCellsTargetFrame(recordTargetItem, objectID, uint32(slot), recordRandomProp, []RecordCell{
			RecordInt(uint32(p.ID)), RecordDouble(p.Value), RecordInt(uint32(p.Lock)),
			RecordInt(uint32(p.Flag)), RecordInt(uint32(p.ReviseLevel)), RecordInt(uint32(p.RevisePower)),
		})
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	for i := len(st.RandomSkills) - 1; i >= 0; i-- {
		s := st.RandomSkills[i]
		frame, err := RecordAddCellsTargetFrame(recordTargetItem, objectID, uint32(slot), recordRandomSkill, []RecordCell{
			RecordInt(uint32(s.ID)), RecordInt(uint32(s.SkillID)), RecordDouble(s.Value), RecordInt(uint32(s.TaoLuType)),
		})
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	if len(st.Temp) > 0 {
		temp, err := TreasureTempFrames(objectID, slot, st.Temp)
		if err != nil {
			return nil, err
		}
		frames = append(frames, temp...)
	}
	return frames, nil
}

// TreasureTempFrames 发布预览行：有预览时 0x14 清表 + 倒序补行；无预览零帧。第 8 列
// （col7）走 treasure.TempSkillFlag——只有副套路指定的招式行带槽号（参考服这里
// 写死 0，副套路「指定后技能效果」永远空白，移植时修）。
func TreasureTempFrames(objectID uint32, slot uint16, rows []rolestate.TreasureTemp) ([][]byte, error) {
	frames := [][]byte{}
	if len(rows) > 0 {
		frames = append(frames, RecordClearTargetFrame(recordTargetItem, objectID, uint32(slot), recordTempTersure))
	}
	for i := len(rows) - 1; i >= 0; i-- {
		row := rows[i]
		frame, err := RecordAddCellsTargetFrame(recordTargetItem, objectID, uint32(slot), recordTempTersure, []RecordCell{
			RecordInt(uint32(row.Type)),
			RecordInt(uint32(row.ID)),
			RecordDouble(row.Value),
			RecordInt(uint32(row.SkillID)),
			RecordInt(uint32(row.Flag)),
			RecordInt(uint32(row.ReviseLevel)),
			RecordInt(uint32(row.RevisePower)),
			RecordInt(treasure.TempSkillFlag(row)),
		})
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	return frames, nil
}

// RecordClearTargetFrame 0x14 记录清表（12B）：[14][target][obj u32][own u32]
// [rec u16]。与 RecordMountFrame 的区别：sub≠0 时保留 obj/own（物品行寻址）。
func RecordClearTargetFrame(target byte, objectID, ownerID uint32, recordIndex uint16) []byte {
	msg := make([]byte, 12)
	msg[0] = 0x14
	msg[1] = target
	binary.LittleEndian.PutUint32(msg[2:], objectID)
	binary.LittleEndian.PutUint32(msg[6:], ownerID)
	binary.LittleEndian.PutUint16(msg[10:], recordIndex)
	return msg
}

// RecordGridTargetFrame 0x13 记录逐格写的 target 变体（官方冷却表方言的 16B
// 头：[13][target][obj][own][rec u16][格数 u16][行 u16]{[列 u8][值]}）；单格
// 更新时与参考服 serverRecordGridCellsTarget 字节相同。
func RecordGridTargetFrame(target byte, objectID, ownerID uint32, recordIndex, row uint16, cells ...RecordGridCell) ([]byte, error) {
	if target > 3 {
		return nil, fmt.Errorf("record target %d is invalid", target)
	}
	schema, ok := clientdata.RecordSchemaByIndex(int(recordIndex))
	if !ok {
		return nil, fmt.Errorf("record index %d outside official table", recordIndex)
	}
	if len(cells) == 0 {
		return nil, fmt.Errorf("record %q grid frame needs at least one cell", schema.Name)
	}
	for _, cell := range cells {
		if cell.Column < 0 || cell.Column >= len(schema.ColumnTypes) {
			return nil, fmt.Errorf("record %q grid column %d outside %d columns",
				schema.Name, cell.Column, len(schema.ColumnTypes))
		}
	}
	msg := make([]byte, 16, 16+len(cells)*9)
	msg[0] = 0x13
	msg[1] = target
	binary.LittleEndian.PutUint32(msg[2:], objectID)
	binary.LittleEndian.PutUint32(msg[6:], ownerID)
	binary.LittleEndian.PutUint16(msg[10:], recordIndex)
	binary.LittleEndian.PutUint16(msg[12:], uint16(len(cells)))
	binary.LittleEndian.PutUint16(msg[14:], row)
	for _, cell := range cells {
		msg = append(msg, byte(cell.Column))
		msg = appendRecordCell(msg, schema.ColumnTypes[cell.Column], &cell.Value)
	}
	return msg, nil
}

// TreasurePingFrame 视图重建后补发的「物品对象属性通知」（0x10，isViewObject=1，
// objectID=视图、ownerID=槽位，属性 Amount 取原值）。客户端表单把它当 updateitem
// 通知重取物品对象——缺这一帧表单仍挂在被 ViewRemove 销毁的旧对象上，随后
// 应答里 FindRecord("TempTersureRec") 落空＝「洗炼点了没反应」。时序严格：
// 记录行之后、S2C 应答之前。
func TreasurePingFrame(view, slot uint32, amount int32) ([]byte, error) {
	return ObjectPropertyFrame(view, slot, 1, []IndexedProperty{
		{Index: propAmountIdx, Value: Int32Value(amount)},
	})
}

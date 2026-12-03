package entergen

// qinggongframes.go 大轻功（高阶轻功）三处下发面的帧：
//
//	View46 行（10 列）   轻功卡图标 / 层数 / 效果行定位（qgskillprop.ini）
//	QingGongRec 六行     学会任一大轻功后追加 qinggong_20..25（mount.go）
//	ActiveQGSkillRec     7 行整块——col1=轻功系统类型，行 2＝当前激活槽
//	                    （客户端 MOD_GETSTR 硬编码按 [col=1, 值=21] 查）
//
// 目录事实（internal/qinggong，宿主登记进本包）由 fssoloworld 装载后注入；
// 未登记时 View46 保持旧行形（只 ConfigID）、记录块零帧。

import (
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// QingGongSkillRowInfo 一条轻功实例的 View46 行数据面（10 列里取自目录的部分；
// ConfigID 是行自身）。Name 空 → Name/ShowName 两列零省（参考仓两处条件分支）。
type QingGongSkillRowInfo struct {
	Name           string
	Level          int32
	MaxLevel       int32
	VarPropNo      int32 // 0 → 零省（客户端 tips 表缺它定位不到效果段）
	StaticData     int32
	ItemType       int32
	TotalFillValue int32
}

// QingGongRowSource View46 行数据面来源：按实例 ConfigID 给行数据；false＝
// 目录里没有（类别名等保持旧行形）。SetQingGongRowSource 由 fssoloworld 登记。
type QingGongRowSource func(id string) (QingGongSkillRowInfo, bool)

var (
	qingGongRowMu     sync.Mutex
	qingGongRowSource QingGongRowSource
)

// SetQingGongRowSource 登记 View46 行数据面（nil 撤销）。
func SetQingGongRowSource(source QingGongRowSource) {
	qingGongRowMu.Lock()
	qingGongRowSource = source
	qingGongRowMu.Unlock()
}

func qingGongRowInfoOf(id string) (QingGongSkillRowInfo, bool) {
	qingGongRowMu.Lock()
	source := qingGongRowSource
	qingGongRowMu.Unlock()
	if source == nil {
		return QingGongSkillRowInfo{}, false
	}
	return source(id)
}

// QingGongHighLearnedFn 「已学任一高阶轻功（QingGongName == qinggong_gaojie）」
// 判定源——QingGongRec 追加六行的开关（mount.go 登录整推；宿主登记）。
type QingGongHighLearnedFn func(state rolestate.RoleState) bool

var (
	qingGongHighMu       sync.Mutex
	qingGongHighLearned  QingGongHighLearnedFn
	qingGongActiveSource QingGongActiveSource
)

// SetQingGongHighLearned 登记高阶已学判定（nil 撤销＝按未学）。
func SetQingGongHighLearned(fn QingGongHighLearnedFn) {
	qingGongHighMu.Lock()
	qingGongHighLearned = fn
	qingGongHighMu.Unlock()
}

func qingGongHighOf(state rolestate.RoleState) bool {
	qingGongHighMu.Lock()
	fn := qingGongHighLearned
	qingGongHighMu.Unlock()
	return fn != nil && fn(state)
}

// QingGongActiveRow ActiveQGSkillRec 一行：col0＝技能实例名（未学留空占位，
// 行号不能动）、col1＝轻功系统类型（qgskillstatic QingGongType，不写死）。
type QingGongActiveRow struct {
	ConfigID string
	Type     byte
}

// QingGongActiveSource ActiveQGSkillRec 整块行源：恒 7 行（行 0..6，行 2＝
// 当前激活槽）。SetQingGongActiveSource 由 fssoloworld 登记。
type QingGongActiveSource func(state rolestate.RoleState) []QingGongActiveRow

// SetQingGongActiveSource 登记整块行源（nil 撤销＝零帧）。
func SetQingGongActiveSource(source QingGongActiveSource) {
	qingGongHighMu.Lock()
	qingGongActiveSource = source
	qingGongHighMu.Unlock()
}

func qingGongActiveRowsOf(state rolestate.RoleState) []QingGongActiveRow {
	qingGongHighMu.Lock()
	source := qingGongActiveSource
	qingGongHighMu.Unlock()
	if source == nil {
		return nil
	}
	return source(state)
}

// qingGongViewProps View46 单行属性集（官服 10 列序，参考仓真机跑通形）：
// ConfigID → [Name/ShowName 宽串（Name 空零省）] → Level → MaxLevel →
// [VarPropNo（0 零省）] → StaticData → ItemType → CurFillValue=0 →
// TotalFillValue。MaxLevel 是静态表最大层（官服 official_qg_new：八步登空 5、
// 大轻功 1），不是角色当前层——写成「已派发等级」会让全部轻功卡显示
// 「登峰造极」并隐藏修炼按钮。IsActive 不在官服 10 列里（激活态客户端读
// ActiveQGSkillRec），旧登录行的 IsActive=1 已去。
func qingGongViewProps(id string) []ViewProperty {
	props := []ViewProperty{{playerIdx("ConfigID"), StringValue(id)}}
	info, ok := qingGongRowInfoOf(id)
	if !ok {
		return props
	}
	if info.Name != "" {
		props = append(props,
			ViewProperty{playerIdx("Name"), WideValue(info.Name)},
			ViewProperty{playerIdx("ShowName"), WideValue(info.Name)})
	}
	// Level 官方表型是 byte（official_property_table 1472 Level 1），与 View40/41/43、
	// 背包、经脉行的 Level 列同口径写 ByteValue（其余整列都是 int32）。
	props = append(props,
		ViewProperty{playerIdx("Level"), ByteValue(byte(clampU8(int(info.Level))))},
		ViewProperty{playerIdx("MaxLevel"), Int32Value(info.MaxLevel)})
	if info.VarPropNo > 0 {
		props = append(props, ViewProperty{playerIdx("VarPropNo"), Int32Value(info.VarPropNo)})
	}
	return append(props,
		ViewProperty{playerIdx("StaticData"), Int32Value(info.StaticData)},
		ViewProperty{playerIdx("ItemType"), Int32Value(info.ItemType)},
		ViewProperty{playerIdx("CurFillValue"), Int32Value(0)},
		ViewProperty{playerIdx("TotalFillValue"), Int32Value(info.TotalFillValue)})
}

// QingGongRowFrame View46 单行（登录行族与学会追加行同形；index 1 基）。
func QingGongRowFrame(index int, id string) ([]byte, error) {
	return ViewAddFrame(ViewportQingGong, uint16(index), qingGongViewProps(id))
}

// QingGongActiveRecFrames ActiveQGSkillRec 7 行整块（一张 0x11 多行帧；
// 行源缺席零帧）。登录与每次切图重入都必须整块重发——客户端记录表随
// 0x0C 重建，漏发则新连接一帧都收不到、激活态全丢。
func QingGongActiveRecFrames(objectID, ownerID uint32, state rolestate.RoleState) ([][]byte, error) {
	rows := qingGongActiveRowsOf(state)
	if len(rows) == 0 {
		return nil, nil
	}
	record := clientdata.MustRecordIndexByName("ActiveQGSkillRec")
	cells := make([][]RecordCell, len(rows))
	for i, row := range rows {
		cells[i] = []RecordCell{RecordString(row.ConfigID), RecordByte(uint32(row.Type))}
	}
	frame, err := RecordAddCellsRowsFrame(objectID, ownerID, record, 0, cells)
	if err != nil {
		return nil, err
	}
	return [][]byte{frame}, nil
}

// QingGongActiveGridFrame 行 2 两格覆写（0x13）：激活 / 关闭切换的唯一应答
// 形——每个会话行 2 只随整块建一次，之后切换一律覆写，不删行不追加
// （每激活一次就 0x11 追加一行会让历史激活全被客户端判成激活态）。
func QingGongActiveGridFrame(objectID, ownerID uint32, configID string, typ byte) ([]byte, error) {
	return RecordGridFrame(objectID, ownerID, clientdata.MustRecordIndexByName("ActiveQGSkillRec"),
		2, GridString(0, configID), GridByte(1, typ))
}

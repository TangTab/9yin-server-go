package entergen

// qinggongframes.go 大轻功（高阶轻功）三处下发面的帧（官服 2026-12-01 大号登陆.pcapng
// #430 / #2066..#2071 逐字节定版，同形的还有 npc / 技能1 / 技能4 / 格挡 / 登陆2 /
// 登陆3 六份）：
//
//	QingGongRec         类别行（mount.go qingGongRows）：一张 0x11 多行帧，已学任一大轻功
//	                    时末尾追加 qinggong_20..25
//	ActiveQGSkillRec    压实行集（一张 0x11 多行帧）：已学的被动技能按学会序在前，
//	                    当前激活的大轻功本体在末行（col1＝21）；没有行零帧
//	                    （官服新号零帧、只学被动的号 4 行、带激活大轻功的号 5 行）
//	View46 行           轻功卡数据行：ConfigID → ItemType → VarPropNo → StaticData →
//	                    Level(byte) → [Consumedec] → MaxLevel → [Quality(byte)] → [WuXing]
//
// 客户端消费面（form_wuxue_qinggong.lua）：卡片按 View46 里 ConfigID＝技能名的行找
// （GetLearnID_QGSkill，找不到行＝未学、不渲染卡）；激活态按 ActiveQGSkillRec
// 任意行 col0＝技能名查（check_qgskill_is_avtive），引擎按 [col1=21] 取当前大轻功
// ——行号都不参与，行集可以压实。
//
// 目录事实（internal/qinggong，宿主登记进本包）由 fssoloworld 装载后注入；
// 未登记时 View46 保持旧行形（只 ConfigID）、记录块零帧。

import (
	"fmt"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// QingGongSkillRowInfo 一条轻功实例的 View46 行数据面（ConfigID 是行自身）。
// 官服样本：被动 QG_JH_06_001 五层＝ItemType 1005 / VarPropNo 600105 / StaticData 6001 /
// Level 5 / Consumedec 5 / MaxLevel 5 / Quality 2 / WuXing 5（九列）；大轻功本体
// QG_JH_gj_002＝ItemType 1005 / VarPropNo 107401 / StaticData 1074 / Level 1 /
// MaxLevel 1（六列——qgskillprop 没有 Consumedec 行、wuxuebaseinfo 没有节，三列零省）。
type QingGongSkillRowInfo struct {
	Level      int32
	MaxLevel   int32
	VarPropNo  int32 // 0 → 零省
	StaticData int32
	ItemType   int32
	ConsumeDec int32 // qgskillprop 该层的 Consumedec（0 → 零省）
	Quality    int32 // wuxuebaseinfo nQuality（byte；0 → 零省）
	WuXing     int32 // wuxuebaseinfo nWuXing（0 → 零省）
}

// QingGongRowSource View46 行数据面来源：按实例 ConfigID 与存档层（0＝没记过）给行
// 数据；false＝目录里没有（保持只含 ConfigID 的旧行形）。SetQingGongRowSource 由
// fssoloworld 登记。
type QingGongRowSource func(id string, savedLevel int32) (QingGongSkillRowInfo, bool)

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

func qingGongRowInfoOf(id string, savedLevel int32) (QingGongSkillRowInfo, bool) {
	qingGongRowMu.Lock()
	source := qingGongRowSource
	qingGongRowMu.Unlock()
	if source == nil {
		return QingGongSkillRowInfo{}, false
	}
	return source(id, savedLevel)
}

// QingGongTotalSource 轻功实例某层的本层修炼度需求（wuxuelevelinfo.ini 当前级一行——
// 轻功的层需求只在这张表里，qgskillprop 没记）；false＝曲线缺这一层。View46 行的
// CurFillValue / TotalFillValue 与主修炼位进度三值（cultivated.go）都从这里取所需。
// SetQingGongTotalSource 由 fssoloworld 登记（帧层不认 wuxuelevelinfo）。
type QingGongTotalSource func(id string, level int32) (total int32, ok bool)

var qingGongTotalMu sync.Mutex
var qingGongTotalSource QingGongTotalSource

// SetQingGongTotalSource 登记轻功层需求取面（nil 撤销）。
func SetQingGongTotalSource(source QingGongTotalSource) {
	qingGongTotalMu.Lock()
	qingGongTotalSource = source
	qingGongTotalMu.Unlock()
}

// QingGongProgress 轻功实例的修炼面（QingGongProgressOf）：层 / 上限 / 本层已积 / 本层所需。
type QingGongProgress struct {
	Level, MaxLevel int32
	Fill            int32 // 存档 QingGongFill
	Total           int32 // wuxuelevelinfo 当前级一行；0＝曲线缺这一层（满层 / 没给）
}

// qingGongMaxOf 轻功实例这一行的修炼上限：存档记了（页书逐页抬，QingGongMaxLevel）取
// 存档、夹到目录静态满层；没记＝静态满层（老档、GM / 非页书学会的）。
func qingGongMaxOf(state *rolestate.RoleState, id string, static int32) int32 {
	if stored := state.QingGongMaxLevel[id]; stored > 0 && stored < static {
		return stored
	}
	return static
}

// QingGongProgressOf 轻功实例的修炼面：层取 View46 行数据面（存档层权威化）、上限同源
// 再按存档的页书上限收（qingGongMaxOf）、本层已积取存档、本层所需取层需求取面（只在
// 没满层时取——满层的行没有「本层所需」，与官服满层样本同形：行里不带进度列）。
// 目录没登记（或目录里没有这个实例）→ ok=false（这一行不带进度，也进不了主修炼位）；
// 层需求没登记 / 曲线缺这一层只让 Total＝0。
func QingGongProgressOf(state *rolestate.RoleState, id string) (QingGongProgress, bool) {
	info, known := qingGongRowInfoOf(id, state.QingGongLevel[id])
	if !known {
		return QingGongProgress{}, false
	}
	out := QingGongProgress{Level: info.Level, MaxLevel: qingGongMaxOf(state, id, info.MaxLevel), Fill: state.QingGongFill[id]}
	if info.Level >= info.MaxLevel {
		return out, true
	}
	qingGongTotalMu.Lock()
	source := qingGongTotalSource
	qingGongTotalMu.Unlock()
	if source != nil {
		out.Total, _ = source(id, info.Level)
	}
	return out, true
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

// QingGongActiveRow ActiveQGSkillRec 一行：col0＝技能实例名，col1＝轻功系统类型
// （qgskillstatic QingGongType；大轻功本体 21）。
type QingGongActiveRow struct {
	ConfigID string
	Type     byte
}

// QingGongActiveSource ActiveQGSkillRec 行源：压实行集（已学被动在前、激活的大轻功
// 末行；空集零帧）。SetQingGongActiveSource 由 fssoloworld 登记。
type QingGongActiveSource func(state rolestate.RoleState) []QingGongActiveRow

// SetQingGongActiveSource 登记行源（nil 撤销＝零帧）。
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

// qingGongViewProps View46 单行属性集（官服列序，零值省列）：
// ConfigID → ItemType → [VarPropNo] → StaticData → Level → [Consumedec] → MaxLevel →
// [Quality] → [WuXing]。Level / Quality 官方表型是 byte（1472 / 2126）——行线型不带
// 类型标签，写成 int32 会让客户端从下一列起整体错位。MaxLevel 是静态表最大层
// （官服：江湖被动 5、大轻功本体 1），不是角色当前层。Name / ShowName /
// CurFillValue / TotalFillValue / IsActive 都不在官服行里（激活态客户端读
// ActiveQGSkillRec）。
func qingGongViewProps(id string, savedLevel int32) []ViewProperty {
	props := []ViewProperty{{playerIdx("ConfigID"), StringValue(id)}}
	info, ok := qingGongRowInfoOf(id, savedLevel)
	if !ok {
		return props
	}
	props = append(props, ViewProperty{playerIdx("ItemType"), Int32Value(info.ItemType)})
	if info.VarPropNo > 0 {
		props = append(props, ViewProperty{playerIdx("VarPropNo"), Int32Value(info.VarPropNo)})
	}
	props = append(props,
		ViewProperty{playerIdx("StaticData"), Int32Value(info.StaticData)},
		ViewProperty{playerIdx("Level"), ByteValue(byte(clampU8(int(info.Level))))})
	if info.ConsumeDec > 0 {
		props = append(props, ViewProperty{playerIdx("Consumedec"), Int32Value(info.ConsumeDec)})
	}
	props = append(props, ViewProperty{playerIdx("MaxLevel"), Int32Value(info.MaxLevel)})
	if info.Quality > 0 {
		props = append(props, ViewProperty{playerIdx("Quality"), ByteValue(byte(clampU8(int(info.Quality))))})
	}
	if info.WuXing > 0 {
		props = append(props, ViewProperty{playerIdx("WuXing"), Int32Value(info.WuXing)})
	}
	return props
}

// QingGongRowFrame View46 单行（index 1 基）。行形＝qingGongViewProps（存档层 0＝没记过
// 取目录初始层）＋本层已积 / 本层所需（qingGongRowProps）。登录行族与学会追加行同形。
func QingGongRowFrame(index int, state rolestate.RoleState, id string) ([]byte, error) {
	return ViewAddFrame(ViewportQingGong, uint16(index), qingGongRowProps(&state, id))
}

// qingGongRowProps 带进度的 View46 行属性集：qingGongViewProps 的列之后接 CurFillValue /
// TotalFillValue（非零才带——官服满层样本的行里没有这两列；轻功面板 show_all_level_
// faculty_progress 读的就是这两位）。目录或层需求没登记时只有 qingGongViewProps 的列。
// 修炼上限跟存档走（页书逐页抬）：qingGongViewProps 给的是目录静态满层，存档记了
// 较低上限的行改写成存档值。
func qingGongRowProps(state *rolestate.RoleState, id string) []ViewProperty {
	props := qingGongViewProps(id, state.QingGongLevel[id])
	if info, ok := qingGongRowInfoOf(id, state.QingGongLevel[id]); ok {
		if maxLevel := qingGongMaxOf(state, id, info.MaxLevel); maxLevel != info.MaxLevel {
			for i := range props {
				if props[i].Index == playerIdx("MaxLevel") {
					props[i].Value = Int32Value(maxLevel)
					break
				}
			}
		}
	}
	if p, ok := QingGongProgressOf(state, id); ok {
		if p.Fill > 0 {
			props = append(props, ViewProperty{playerIdx("CurFillValue"), Int32Value(p.Fill)})
		}
		if p.Total > 0 {
			props = append(props, ViewProperty{playerIdx("TotalFillValue"), Int32Value(p.Total)})
		}
	}
	return props
}

// QingGongProgressUpdateFrame View46 轻功行的行级增量（0x10 isView=1 view=46，owner＝
// 行号）：本层已积 CurFillValue（本层所需 >0 时一并带 TotalFillValue）。已存在行的进度
// 变化必须走属性增量——裸 0x18 对已存在行号不触发客户端 databinder 的 updateitem
// （BookUpdateFrame 注）。升层用 QingGongRowLevelUpFrame。
func QingGongProgressUpdateFrame(row int, fill, total int32) ([]byte, error) {
	if row < 1 || row > 0xFFFF {
		return nil, fmt.Errorf("entergen: 轻功行号越界 %d", row)
	}
	props := []IndexedProperty{NamedProperty("CurFillValue", Int32Value(max(fill, 0)))}
	if total > 0 {
		props = append(props, NamedProperty("TotalFillValue", Int32Value(total)))
	}
	return ObjectPropertyFrame(uint32(ViewportQingGong), uint32(row), 1, props)
}

// QingGongMaxLevelFrame 轻功行修炼上限的行级增量（寻址同 QingGongProgressUpdateFrame）：
// 页书抬上限后推 [View46,行] MaxLevel（登录行族与学会追加行按存档 QingGongMaxLevel 带
// 同一个值）。没有官服样本，帧形同招式抬上限（skillMaxLevelFrame）。
func QingGongMaxLevelFrame(row int, maxLevel int32) ([]byte, error) {
	if row < 1 || row > 0xFFFF {
		return nil, fmt.Errorf("entergen: 轻功行号越界 %d", row)
	}
	return ObjectPropertyFrame(uint32(ViewportQingGong), uint32(row), 1,
		[]IndexedProperty{NamedProperty("MaxLevel", Int32Value(max(maxLevel, 1)))})
}

// QingGongRowLevelUpFrame 轻功行升层后的行级增量（寻址同 QingGongProgressUpdateFrame）：
// 升层前后两份存档（层 / 本层进度）各算一套行属性，变了的列一帧带出——Level（byte）、
// VarPropNo、Consumedec 跟新层走，CurFillValue 归零、TotalFillValue 换新层的层需求（满层
// 显式推 0）。没有变化的列不出；一列都没变返回 (nil, nil)。升层不改修炼上限：before
// 多半是调用方拼的只带层 / 进度的快照（不带存档上限），由此比出的 MaxLevel 差异不是
// 升层带来的，剔掉——上限变化走 QingGongMaxLevelFrame。
func QingGongRowLevelUpFrame(before, after rolestate.RoleState, row int, id string) ([]byte, error) {
	if row < 1 || row > 0xFFFF {
		return nil, fmt.Errorf("entergen: 轻功行号越界 %d", row)
	}
	all := viewRowDelta(qingGongRowProps(&before, id), qingGongRowProps(&after, id))
	props := make([]IndexedProperty, 0, len(all))
	for _, prop := range all {
		if prop.Index != playerIdx("MaxLevel") {
			props = append(props, prop)
		}
	}
	if len(props) == 0 {
		return nil, nil
	}
	return ObjectPropertyFrame(uint32(ViewportQingGong), uint32(row), 1, props)
}

// QingGongActiveRecFrames ActiveQGSkillRec 整块（一张 0x11 多行帧；行源缺席或行集为空
// 零帧）。登录与每次切图重入都必须整块重发——客户端记录表随 0x0C 重建，漏发则新
// 连接一帧都收不到、激活态全丢。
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

func qingGongActiveCells(configID string, typ byte) []RecordCell {
	return []RecordCell{RecordString(configID), RecordByte(uint32(typ))}
}

// QingGongActiveAddFrame ActiveQGSkillRec 追加一行（0x11；row＝插入位——被动行之后、
// 激活行之前插被动，或表尾追加激活行）。学会被动技能 / 首次激活大轻功用。
func QingGongActiveAddFrame(objectID, ownerID uint32, row int, configID string, typ byte) ([]byte, error) {
	return RecordAddRowFrame(objectID, ownerID, clientdata.MustRecordIndexByName("ActiveQGSkillRec"),
		uint16(row), qingGongActiveCells(configID, typ))
}

// QingGongActiveGridFrame ActiveQGSkillRec 一行两格覆写（0x13）：已有激活行时切换到
// 另一个大轻功——末行 col0＝新实例、col1＝21 就地改，行号不动（被动行的行号保持）。
func QingGongActiveGridFrame(objectID, ownerID uint32, row int, configID string, typ byte) ([]byte, error) {
	return RecordGridFrame(objectID, ownerID, clientdata.MustRecordIndexByName("ActiveQGSkillRec"),
		uint16(row), GridString(0, configID), GridByte(1, typ))
}

// QingGongActiveDelFrame ActiveQGSkillRec 删一行（0x12；关闭激活＝删掉末行的激活行，
// 记录回到「只剩被动行」——与重登后的整块同形）。
func QingGongActiveDelFrame(objectID, ownerID uint32, row int) []byte {
	return RecordDelRowFrame(objectID, ownerID, clientdata.MustRecordIndexByName("ActiveQGSkillRec"), uint16(row))
}

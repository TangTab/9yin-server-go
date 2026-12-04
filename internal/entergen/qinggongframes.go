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

// QingGongRowFrame View46 单行（index 1 基；savedLevel＝存档层，0＝没记过取目录初始层）。
// 登录行族与学会追加行同形。
func QingGongRowFrame(index int, id string, savedLevel int32) ([]byte, error) {
	return ViewAddFrame(ViewportQingGong, uint16(index), qingGongViewProps(id, savedLevel))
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

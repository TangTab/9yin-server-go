package entergen

// originrecords.go 身份（Origin）位图四表的帧面。客户端 fxgamelogic 读法
// （server2 线逆向实证，现行客户端同族）：row = id>>5、bit = id&0x1F，
// 以「row < 表行数」判激活——故整表必须发满 344 行（含全零行），只发非零
// 行会让大 id 越界判「未激活」。
//
//	Origin_Active    已激活集合（登录补全=目录全集）
//	Origin_Notify    激活 ∪ 已领取（客户端防重复提示）
//	Origin_Completed 已领取身份（705）
//	Origin_Prized    已领奖（702 的去重键回显）
//
// 整表重放 = 0x14（挂载帧同形，语义即清表重建）+ 64 行/帧分片 0x11；单条
// 状态变化按行重算整行值后单帧覆盖写（幂等）。行帧走多行 0x11
// （[16B 头][rowCount×u32]，server2 serverRecordAddInt32Rows 同布局）。

import (
	"encoding/binary"
	"fmt"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
)

// 四表官方记录下标（official2433 表按名解析；导出供帧序断言同源）。
var (
	RecordOriginActive    = clientdata.MustRecordIndexByName("Origin_Active")
	RecordOriginNotify    = clientdata.MustRecordIndexByName("Origin_Notify")
	RecordOriginCompleted = clientdata.MustRecordIndexByName("Origin_Completed")
	RecordOriginPrized    = clientdata.MustRecordIndexByName("Origin_Prized")
)

const (
	// OriginBitmaskMaxID 位图覆盖的身份 id 上限（server2 MAX_ORIGIN_COUNT
	// 同源；目录最大 id 10737 在界内）。
	OriginBitmaskMaxID = 11000
	// OriginBitmaskRowCount 整表行数（11000/32+1）。
	OriginBitmaskRowCount = (OriginBitmaskMaxID + 31) / 32
	// originBitmaskChunk 每帧行数分片上限（server2 同款 64）。
	originBitmaskChunk = 64
)

// OriginBitmaskRows 身份集合 → 整表行值（len 恒 OriginBitmaskRowCount；
// 越界 id 静默丢弃）。
func OriginBitmaskRows(ids []int32) []uint32 {
	rows := make([]uint32, OriginBitmaskRowCount)
	for _, id := range ids {
		if id < 1 || int(id) >= OriginBitmaskMaxID {
			continue
		}
		rows[id>>5] |= 1 << uint(id&31)
	}
	return rows
}

// OriginBitmaskRowValue 单行值（id 所在行的整行重算；越界 id 返回该行
// 按 rest 计算的值——rest 里不含越界项）。
func OriginBitmaskRowValue(id int32, rest []int32) uint32 {
	if id < 0 || int(id) >= OriginBitmaskMaxID {
		return 0
	}
	value := uint32(1) << uint(id&31)
	for _, other := range rest {
		if other < 1 || int(other) >= OriginBitmaskMaxID {
			continue
		}
		if other>>5 == id>>5 {
			value |= 1 << uint(other&31)
		}
	}
	return value
}

// RecordAddInt32RowsFrame 多行 0x11（单列 int32 记录专用）：16B 头 +
// rowCount×u32，rowStart 起连续写。schema 非单列 int32 报错。
func RecordAddInt32RowsFrame(objectID, ownerID uint32, recordIndex uint16, rowStart int, values []uint32) ([]byte, error) {
	schema, ok := clientdata.RecordSchemaByIndex(int(recordIndex))
	if !ok {
		return nil, fmt.Errorf("record index %d outside official table", recordIndex)
	}
	if len(schema.ColumnTypes) != 1 || schema.ColumnTypes[0] != 3 {
		return nil, fmt.Errorf("record %q is not a single int32 column", schema.Name)
	}
	if len(values) == 0 || rowStart < 0 || rowStart+len(values) > 0xFFFF {
		return nil, fmt.Errorf("record %q rows %d..%d out of range", schema.Name, rowStart, rowStart+len(values))
	}
	msg := make([]byte, 16, 16+len(values)*4)
	msg[0] = 0x11
	msg[1] = 0
	binary.LittleEndian.PutUint32(msg[2:], objectID)
	binary.LittleEndian.PutUint32(msg[6:], ownerID)
	binary.LittleEndian.PutUint16(msg[10:], recordIndex)
	binary.LittleEndian.PutUint16(msg[12:], uint16(rowStart))
	binary.LittleEndian.PutUint16(msg[14:], uint16(len(values)))
	for _, v := range values {
		msg = binary.LittleEndian.AppendUint32(msg, v)
	}
	return msg, nil
}

// OriginBitmaskFrames 整表重放帧序：0x14（清表）→ 64 行/帧分片 0x11。
// rows 应来自 OriginBitmaskRows（len=344）。
func OriginBitmaskFrames(objectID, ownerID uint32, recordIndex uint16, rows []uint32) ([][]byte, error) {
	if len(rows) != OriginBitmaskRowCount {
		return nil, fmt.Errorf("bitmask rows len %d, want %d", len(rows), OriginBitmaskRowCount)
	}
	frames := [][]byte{RecordMountFrame(0, objectID, ownerID, recordIndex)}
	for start := 0; start < len(rows); start += originBitmaskChunk {
		end := min(start+originBitmaskChunk, len(rows))
		frame, err := RecordAddInt32RowsFrame(objectID, ownerID, recordIndex, start, rows[start:end])
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	return frames, nil
}

// OriginBitmaskRowFrame 单行覆盖写（某 id 状态变化后的整行重算重写）。
func OriginBitmaskRowFrame(objectID, ownerID uint32, recordIndex uint16, id int32, value uint32) ([]byte, error) {
	if id < 0 || int(id) >= OriginBitmaskMaxID {
		return nil, fmt.Errorf("origin id %d out of bitmask range", id)
	}
	return RecordAddInt32RowsFrame(objectID, ownerID, recordIndex, int(id>>5), []uint32{value})
}

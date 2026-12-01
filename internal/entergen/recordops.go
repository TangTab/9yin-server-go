package entergen

// recordops.go 行操作 → 协议行帧：把 prop.Record 的行操作日志翻成记录族帧
// （行号 = 服务端镜像的下标；不倒序重发、不整表重发）。
//
//	OpAppend / OpInsert  0x11 在该行号加一行并写满各列
//	OpModify / OpSet     0x13 逐格写（整行 / 给出的列）
//	OpDelete             0x12 删该行
//	OpClear              0x12 从尾行到 0 倒序删（快捷栏整表重建的清空方言）
//
// 寻址（target 位）：0 = 玩家对象记录（objectID / ownerID = 玩家线身份）；
// 1 = 物品行记录（objectID = 线视图、ownerID = 背包 / 装备槽位）。

import (
	"fmt"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/prop"
)

// RecordOpFrames 一条行操作的帧；recordIndex 是该表的官方 0x0A 下标
// （prop.Record.Index()）。
func RecordOpFrames(target byte, objectID, ownerID uint32, recordIndex uint16, op prop.RowOp) ([][]byte, error) {
	if target > 3 {
		return nil, fmt.Errorf("record target %d is invalid", target)
	}
	if _, ok := clientdata.RecordSchemaByIndex(int(recordIndex)); !ok {
		return nil, fmt.Errorf("record index %d outside official table", recordIndex)
	}
	if op.Row < 0 || op.Row > 0xFFFF {
		return nil, fmt.Errorf("record %d op %v row %d outside u16", recordIndex, op.Op, op.Row)
	}
	switch op.Op {
	case prop.OpAppend, prop.OpInsert:
		frame, err := recordAddRowFrame(target, objectID, ownerID, recordIndex, uint16(op.Row), op.Cells)
		if err != nil {
			return nil, err
		}
		return [][]byte{frame}, nil
	case prop.OpModify, prop.OpSet:
		cols := op.Cols
		if op.Op == prop.OpModify {
			cols = make([]int, len(op.Cells))
			for i := range cols {
				cols[i] = i
			}
		}
		if len(cols) == 0 || len(cols) != len(op.Cells) {
			return nil, fmt.Errorf("record %d op %v: %d columns for %d cells", recordIndex, op.Op, len(cols), len(op.Cells))
		}
		grid := make([]RecordGridCell, len(cols))
		for i, col := range cols {
			grid[i] = RecordGridCell{Column: col, Value: op.Cells[i]}
		}
		frame, err := RecordGridTargetFrame(target, objectID, ownerID, recordIndex, uint16(op.Row), grid...)
		if err != nil {
			return nil, err
		}
		return [][]byte{frame}, nil
	case prop.OpDelete:
		return [][]byte{recordDelRowTargetFrame(target, objectID, ownerID, recordIndex, uint16(op.Row))}, nil
	case prop.OpClear:
		frames := make([][]byte, 0, op.Row)
		for row := op.Row - 1; row >= 0; row-- {
			frames = append(frames, recordDelRowTargetFrame(target, objectID, ownerID, recordIndex, uint16(row)))
		}
		return frames, nil
	}
	return nil, fmt.Errorf("record %d op %v unknown", recordIndex, op.Op)
}

// RecordOpsFrames 多条行操作依次成帧。
func RecordOpsFrames(target byte, objectID, ownerID uint32, recordIndex uint16, ops []prop.RowOp) ([][]byte, error) {
	var frames [][]byte
	for _, op := range ops {
		part, err := RecordOpFrames(target, objectID, ownerID, recordIndex, op)
		if err != nil {
			return nil, err
		}
		frames = append(frames, part...)
	}
	return frames, nil
}

// DrainRecordOpFrames 取走 record 自上次以来的行操作并依次成帧。
func DrainRecordOpFrames(target byte, objectID, ownerID uint32, record *prop.Record) ([][]byte, error) {
	return RecordOpsFrames(target, objectID, ownerID, record.Index(), record.DrainOps())
}

// recordDelRowTargetFrame 0x12 删行的 target 变体（帧 +1 位；物品行寻址用）。
func recordDelRowTargetFrame(target byte, objectID, ownerID uint32, recordIndex, row uint16) []byte {
	frame := RecordDelRowFrame(objectID, ownerID, recordIndex, row)
	frame[1] = target
	return frame
}

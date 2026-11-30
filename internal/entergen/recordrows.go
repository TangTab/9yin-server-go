package entergen

// recordrows.go 多行 0x11 整行加的通用形（recordAddRowFrame 的多行推广：
// 一帧连续写 rowStart 起的若干整行）。官服样本：golden 登录抓包 #74
// binglu_rank_rec ——16B 头 + 12 行 × 3 列 u16 = 88B。

import (
	"encoding/binary"
	"fmt"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
)

// RecordAddCellsRowsFrame 0x11 多行整行加：[11][target=0][obj][own][rec]
// [起始行 u16][行数 u16]{各行按官方 schema 列型写满；缺尾列补零}。
func RecordAddCellsRowsFrame(objectID, ownerID uint32, recordIndex uint16, rowStart int, rows [][]RecordCell) ([]byte, error) {
	schema, ok := clientdata.RecordSchemaByIndex(int(recordIndex))
	if !ok {
		return nil, fmt.Errorf("record index %d outside official table", recordIndex)
	}
	if len(rows) == 0 || rowStart < 0 || rowStart+len(rows) > 0xFFFF {
		return nil, fmt.Errorf("record %q rows %d..%d out of range", schema.Name, rowStart, rowStart+len(rows))
	}
	colTypes := schema.ColumnTypes
	for _, cells := range rows {
		if len(cells) > len(colTypes) {
			return nil, fmt.Errorf("record %q has %d cells, want at most %d", schema.Name, len(cells), len(colTypes))
		}
	}
	msg := make([]byte, 16, 16+len(rows)*len(colTypes)*9)
	msg[0] = 0x11
	msg[1] = 0
	binary.LittleEndian.PutUint32(msg[2:], objectID)
	binary.LittleEndian.PutUint32(msg[6:], ownerID)
	binary.LittleEndian.PutUint16(msg[10:], recordIndex)
	binary.LittleEndian.PutUint16(msg[12:], uint16(rowStart))
	binary.LittleEndian.PutUint16(msg[14:], uint16(len(rows)))
	for _, cells := range rows {
		for column := range colTypes {
			if column < len(cells) {
				msg = appendRecordCell(msg, colTypes[column], &cells[column])
			} else {
				msg = appendRecordCell(msg, colTypes[column], nil)
			}
		}
	}
	return msg, nil
}

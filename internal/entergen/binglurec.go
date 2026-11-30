package entergen

// binglurec.go 兵录记录行（binglu_rank_rec：官方 447 表下标 178，三列 u16
// ＝等级 / 进度 / 上限；行号＝兵器类型 0..11，9 为笛子占位）。
//
//   - 整表（登录 / 0x0C 切图重入）：一张 0x11 多行帧——起始行 0、行数 12、
//     三列 u16（golden 登录抓包 #74 实证：16B 头 + 72B = 88B；初始号全 0）。
//     由 mount.go rowGenerators 按名登记，随挂载计划行推。
//   - 运行期单行（击杀进度 / 升级 / 扩上限）：0x13 逐格写三列（官服
//     fight_relation_rec 刷新 / cooldown_rec 同款原位写方言；行号固定，
//     不涉及 mailrecords.go 说的整表重建问题）。
//
// 上限列为 0 ＝ 未扩充（客户端回落 BingLuBaseInfo.ini 的 MaxLevel）。
// 规则移植参考服 G:\pojie\ai\9yin-go-server2 cmd/protocol-probe/binglu.go
//（参考服按 12 张单行 0x11 发、行号 23——下标是它那张表的位置，不能照搬）。

import (
	"fmt"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// RecordBingLuRank binglu_rank_rec 的官方表下标（导出供 fssoloworld 侧断言同源）。
var RecordBingLuRank = clientdata.MustRecordIndexByName("binglu_rank_rec")

// bingLuWord 列值钳到 u16（负值归零）。
func bingLuWord(v int) uint16 {
	if v <= 0 {
		return 0
	}
	if v > 0xFFFF {
		return 0xFFFF
	}
	return uint16(v)
}

// BingLuRowCells 一行兵录的三格（等级 / 进度 / 上限）。
func BingLuRowCells(entry rolestate.BingLuRow) []RecordCell {
	return []RecordCell{
		RecordInt(uint32(bingLuWord(entry.Level))),
		RecordInt(uint32(bingLuWord(entry.Fill))),
		RecordInt(uint32(bingLuWord(entry.Max))),
	}
}

// BingLuRowsFrame binglu_rank_rec 整表：一张 0x11 多行帧（起始行 0、12 行）。
// rows 须为稠密 12 行（rolestate.BingLuRows）。
func BingLuRowsFrame(objectID, ownerID uint32, rows []rolestate.BingLuRow) ([]byte, error) {
	if len(rows) != rolestate.BingLuRowCount {
		return nil, fmt.Errorf("binglu rows len %d, want %d", len(rows), rolestate.BingLuRowCount)
	}
	cells := make([][]RecordCell, len(rows))
	for i, entry := range rows {
		cells[i] = BingLuRowCells(entry)
	}
	return RecordAddCellsRowsFrame(objectID, ownerID, RecordBingLuRank, 0, cells)
}

// BingLuRowGridFrame 运行期单行原位更新：0x13 写第 row 行的三列。
func BingLuRowGridFrame(objectID, ownerID uint32, row int, entry rolestate.BingLuRow) ([]byte, error) {
	if row < 0 || row >= rolestate.BingLuRowCount {
		return nil, fmt.Errorf("binglu row %d outside 0..%d", row, rolestate.BingLuRowCount-1)
	}
	return RecordGridFrame(objectID, ownerID, RecordBingLuRank, uint16(row),
		GridWord(0, bingLuWord(entry.Level)),
		GridWord(1, bingLuWord(entry.Fill)),
		GridWord(2, bingLuWord(entry.Max)))
}

// bingluRows 挂载计划的行推：无档也发 12 行全零（客户端按行号 QueryRecord，
// 缺行即面板读不到；官服初始号同样整表下发）。
func bingluRows(ctx Context, recordIndex uint16) ([][]byte, error) {
	if recordIndex != RecordBingLuRank {
		return nil, fmt.Errorf("binglu generator bound to record %d, want %d", recordIndex, RecordBingLuRank)
	}
	frame, err := BingLuRowsFrame(ctx.Identity.ObjectID, ctx.Identity.OwnerID, ctx.State.BingLuRows())
	if err != nil {
		return nil, err
	}
	return [][]byte{frame}, nil
}

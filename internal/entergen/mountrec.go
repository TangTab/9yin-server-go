package entergen

// mountrec.go 新坐骑记录行（NewRideRec：官方表下标 310，列型
// [i32 坐骑号, i32 剩余整天数, f64 激活日, byte 勾选]；设计书 §四/§六）。
//
//   - 整表（登录 / 0x0C 切图重入）：每行一张 0x11 整行帧、显式行号（官服
//     场景重入 489.247 的形态：`0x11 NewRideRec row0 [9513, 6, 46350.0, 1]`）。
//     由 mount.go rowGenerators 按名登记，随挂载计划行推。
//   - 运行期：勾选＝0x13 单格 col3；首次骑上＝col1、col2 两帧 0x13（官服是
//     两帧，不是一帧两格）；过期删行＝0x12 + 其后行按新行号整行重发
//     （fssoloworld/mount.go）。
//
// 参考仓的 14 号下标、四 int32 单元、登录「全删重加」都不照搬（设计书 §十二）。

import (
	"fmt"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// RecordNewRide NewRideRec 的官方表下标（导出供 fssoloworld 侧断言同源）。
var RecordNewRide = clientdata.MustRecordIndexByName("NewRideRec")

// NewRideRowCells 一行坐骑的四格。
func NewRideRowCells(entry rolestate.OwnedMount) []RecordCell {
	return []RecordCell{
		RecordInt(uint32(entry.ArtPack)),
		RecordInt(uint32(entry.DaysLeft)),
		RecordDouble(entry.ActivatedDay),
		RecordByte(boolWord(entry.Selected)),
	}
}

// NewRideRowsFrames 整表：每行一张 0x11 整行帧（行号＝切片下标）。
func NewRideRowsFrames(objectID, ownerID uint32, mounts []rolestate.OwnedMount) ([][]byte, error) {
	frames := make([][]byte, 0, len(mounts))
	for row, entry := range mounts {
		frame, err := RecordAddRowFrame(objectID, ownerID, RecordNewRide, uint16(row), NewRideRowCells(entry))
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	return frames, nil
}

// NewRideSelectGrid 勾选格（0x13 col3）。
func NewRideSelectGrid(selected bool) RecordGridCell {
	return GridByte(3, boolByteOf(selected))
}

// NewRideDaysGrid 天数格（0x13 col1）。
func NewRideDaysGrid(days int32) RecordGridCell {
	return GridInt(1, uint32(days))
}

// NewRideDayGrid 激活日格（0x13 col2，f64 列）。
func NewRideDayGrid(day float64) RecordGridCell {
	return GridDouble(2, day)
}

// boolWord / boolByteOf 0 / 1。
func boolWord(b bool) uint32 {
	if b {
		return 1
	}
	return 0
}

func boolByteOf(b bool) byte {
	if b {
		return 1
	}
	return 0
}

// newRideRows 挂载计划的行推（登录 / 切图重入整表）。
func newRideRows(ctx Context, recordIndex uint16) ([][]byte, error) {
	if recordIndex != RecordNewRide {
		return nil, fmt.Errorf("new ride generator bound to record %d, want %d", recordIndex, RecordNewRide)
	}
	return NewRideRowsFrames(ctx.Identity.ObjectID, ctx.Identity.OwnerID, ctx.State.Mounts)
}

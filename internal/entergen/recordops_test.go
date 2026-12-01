package entergen

import (
	"bytes"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/prop"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// 行操作日志 → 帧，与既有手写帧逐字节相同（换驱动方式不换字节）。

func reputeCells(name string, count int32) []prop.Cell {
	return []prop.Cell{RecordString(name), RecordInt(uint32(count)), RecordInt(uint32(TaskReputeFlag))}
}

func TestRecordOpFramesAppendMatchesReputeRow(t *testing.T) {
	rec, err := prop.New("Repute_Record")
	if err != nil {
		t.Fatal(err)
	}
	row, err := rec.Append(reputeCells("shaolin", 5)...)
	if err != nil {
		t.Fatal(err)
	}
	if row != 0 {
		t.Fatalf("首行下标 = %d，期望 0", row)
	}
	ops := rec.DrainOps()
	if len(ops) != 1 || ops[0].Op != prop.OpAppend {
		t.Fatalf("操作日志 = %+v，期望一条 append", ops)
	}
	got, err := RecordOpFrames(0, 0x350000F3, 0x102A, rec.Index(), ops[0])
	if err != nil {
		t.Fatal(err)
	}
	want, err := TaskReputeRowFrame(0x350000F3, 0x102A, 0, "shaolin", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !bytes.Equal(got[0], want) {
		t.Fatalf("append 帧 = %x，期望 %x", got, want)
	}
}

func TestRecordOpFramesSetMatchesReputeCountAndBingLu(t *testing.T) {
	// Repute_Record：写列 1 == TaskReputeCountFrame。
	rec, err := prop.New("Repute_Record")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rec.Append(reputeCells("wudang", 1)...); err != nil {
		t.Fatal(err)
	}
	rec.DrainOps()
	if err := rec.Set(0, 1, RecordInt(9)); err != nil {
		t.Fatal(err)
	}
	got, err := RecordOpFrames(0, 7, 8, rec.Index(), rec.DrainOps()[0])
	if err != nil {
		t.Fatal(err)
	}
	want, err := TaskReputeCountFrame(7, 8, 0, 9)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !bytes.Equal(got[0], want) {
		t.Fatalf("set 帧 = %x，期望 %x", got, want)
	}

	// binglu_rank_rec：三列一起写 == BingLuRowGridFrame。
	bing, err := prop.New("binglu_rank_rec")
	if err != nil {
		t.Fatal(err)
	}
	zero := make([][]prop.Cell, rolestate.BingLuRowCount)
	for i := range zero {
		zero[i] = BingLuRowCells(rolestate.BingLuRow{})
	}
	if err := bing.Load(zero); err != nil {
		t.Fatal(err)
	}
	if bing.PendingOps() != 0 {
		t.Fatal("Load 不该记操作")
	}
	entry := rolestate.BingLuRow{Level: 2, Fill: 3, Max: 4}
	if err := bing.SetCells(5, []int{0, 1, 2}, BingLuRowCells(entry)); err != nil {
		t.Fatal(err)
	}
	got, err = RecordOpFrames(0, 7, 8, bing.Index(), bing.DrainOps()[0])
	if err != nil {
		t.Fatal(err)
	}
	want, err = BingLuRowGridFrame(7, 8, 5, entry)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !bytes.Equal(got[0], want) {
		t.Fatalf("兵录帧 = %x，期望 %x", got, want)
	}
}

func TestRecordOpFramesDeleteAndClear(t *testing.T) {
	rec, err := prop.New("title_rec")
	if err != nil {
		t.Fatal(err)
	}
	rows := [][]prop.Cell{
		{RecordInt(1), RecordByte(2), RecordInt64(3)},
		{RecordInt(4), RecordByte(5), RecordInt64(6)},
		{RecordInt(7), RecordByte(8), RecordInt64(9)},
	}
	if err := rec.Load(rows); err != nil {
		t.Fatal(err)
	}
	if err := rec.Delete(1); err != nil {
		t.Fatal(err)
	}
	if rec.Len() != 2 || rec.Row(1)[0].Int == nil || *rec.Row(1)[0].Int != 7 {
		t.Fatalf("删行后应前移：Len=%d row1=%v", rec.Len(), rec.Row(1))
	}
	got, err := RecordOpFrames(0, 7, 8, rec.Index(), rec.DrainOps()[0])
	if err != nil {
		t.Fatal(err)
	}
	if want := TitleDelRowFrame(7, 8, 1); len(got) != 1 || !bytes.Equal(got[0], want) {
		t.Fatalf("delete 帧 = %x，期望 %x", got, want)
	}

	// 物品行寻址：target=1 落在帧 +1 位。
	got, err = RecordOpFrames(1, 121, 3, rec.Index(), prop.RowOp{Op: prop.OpDelete, Row: 0})
	if err != nil {
		t.Fatal(err)
	}
	if want := TitleDelRowFrame(121, 3, 0); got[0][0] != 0x12 || got[0][1] != 1 || !bytes.Equal(got[0][2:], want[2:]) {
		t.Fatalf("target=1 删行帧 = %x", got[0])
	}

	// 清表：尾行到 0 倒序删。
	if n := rec.Clear(); n != 2 {
		t.Fatalf("Clear 返回 %d，期望 2", n)
	}
	got, err = DrainRecordOpFrames(0, 7, 8, rec)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !bytes.Equal(got[0], TitleDelRowFrame(7, 8, 1)) || !bytes.Equal(got[1], TitleDelRowFrame(7, 8, 0)) {
		t.Fatalf("clear 帧 = %x", got)
	}
	if got, _ := DrainRecordOpFrames(0, 7, 8, rec); len(got) != 0 {
		t.Fatalf("取过的操作不该重发：%x", got)
	}
}

func TestRecordOpFramesInsertAndModifyShape(t *testing.T) {
	rec, err := prop.New("Repute_Record")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rec.Append(reputeCells("a", 1)...); err != nil {
		t.Fatal(err)
	}
	if err := rec.Insert(0, reputeCells("b", 2)...); err != nil {
		t.Fatal(err)
	}
	if *rec.Row(0)[1].Int != 2 || *rec.Row(1)[1].Int != 1 {
		t.Fatalf("插行后应后移：%v", rec.Snapshot())
	}
	// 插行 = 在该行号加一行（RecordAddRowFrame 同字节）。
	insert, err := RecordOpFrames(0, 1, 1, rec.Index(), rec.DrainOps()[1])
	if err != nil {
		t.Fatal(err)
	}
	want, err := TaskReputeRowFrame(1, 1, 0, "b", 2)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(insert[0], want) {
		t.Fatalf("insert 帧 = %x，期望 %x", insert[0], want)
	}
	// 整行覆写 = 逐格写整行（三格）。
	if err := rec.Modify(1, reputeCells("c", 3)...); err != nil {
		t.Fatal(err)
	}
	modify, err := RecordOpFrames(0, 1, 1, rec.Index(), rec.DrainOps()[0])
	if err != nil {
		t.Fatal(err)
	}
	grid, err := RecordGridFrame(1, 1, RecordRepute, 1,
		RecordGridCell{Column: 0, Value: RecordString("c")},
		RecordGridCell{Column: 1, Value: RecordInt(3)},
		RecordGridCell{Column: 2, Value: RecordInt(uint32(TaskReputeFlag))})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(modify[0], grid) {
		t.Fatalf("modify 帧 = %x，期望 %x", modify[0], grid)
	}
}

func TestRecordOpFramesErrors(t *testing.T) {
	rec, err := prop.New("Repute_Record")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := RecordOpFrames(4, 1, 1, rec.Index(), prop.RowOp{Op: prop.OpDelete}); err == nil {
		t.Fatal("target>3 应报错")
	}
	if _, err := RecordOpFrames(0, 1, 1, rec.Index(), prop.RowOp{Op: prop.Op(9)}); err == nil {
		t.Fatal("未知操作应报错")
	}
	if _, err := RecordOpFrames(0, 1, 1, rec.Index(), prop.RowOp{Op: prop.OpSet, Cols: []int{0}}); err == nil {
		t.Fatal("列数/格数不等应报错")
	}
	if _, err := RecordOpFrames(0, 1, 1, rec.Index(), prop.RowOp{Op: prop.OpDelete, Row: 1 << 20}); err == nil {
		t.Fatal("行号越 u16 应报错")
	}
	if _, err := RecordOpFrames(0, 1, 1, 5000, prop.RowOp{Op: prop.OpDelete}); err == nil {
		t.Fatal("表下标越界应报错")
	}
}

package prop

import (
	"errors"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
)

func i32(v uint32) Cell  { return Cell{Int: &v} }
func i64(v int64) Cell   { return Cell{Int64: &v} }
func byt(v uint32) Cell  { return Cell{Byte: &v} }
func dbl(v float64) Cell { return Cell{Double: &v} }
func str(v string) Cell  { return Cell{Text: &v} }

func titleRows(n int) [][]Cell {
	var rows [][]Cell
	for i := 0; i < n; i++ {
		rows = append(rows, []Cell{i32(uint32(i + 1)), byt(2), i64(0)})
	}
	return rows
}

func TestNewAndSchema(t *testing.T) {
	rec, err := New("title_rec")
	if err != nil {
		t.Fatal(err)
	}
	if rec.Name() != "title_rec" || rec.Index() == 0 || string(rec.ColumnTypes()) != "\x03\x01\x04" {
		t.Fatalf("schema = %s/%d/%x", rec.Name(), rec.Index(), rec.ColumnTypes())
	}
	if rec.Len() != 0 || rec.PendingOps() != 0 || rec.DrainOps() != nil {
		t.Fatal("新表应为空且无操作")
	}
	if _, err := New("no_such_record"); err == nil {
		t.Fatal("缺名应报错")
	}
	// float32 列没有线型：建表即拒。
	bad, err := NewWithSchema(clientdata.RecordSchema{Name: "bad", ColumnTypes: []byte{3, 5}})
	if err == nil || bad != nil {
		t.Fatalf("float32 列应拒：%v %v", bad, err)
	}
}

func TestAppendLoadSnapshot(t *testing.T) {
	rec, err := New("title_rec")
	if err != nil {
		t.Fatal(err)
	}
	row, err := rec.Append(i32(7), byt(1), i64(9))
	if err != nil || row != 0 {
		t.Fatalf("Append = %d, %v", row, err)
	}
	if *rec.Row(0)[2].Int64 != 9 || rec.Row(1) != nil || rec.Row(-1) != nil {
		t.Fatalf("行读回错：%v", rec.Row(0))
	}
	// 读回的是拷贝：改它不影响表内。
	back := rec.Row(0)
	*back[0].Int = 99
	if *rec.Row(0)[0].Int != 7 {
		t.Fatal("Row 应返回拷贝")
	}
	// Load 整表替换、不记操作；出错时原表不动。
	if err := rec.Load([][]Cell{{i32(1)}}); !errors.Is(err, ErrCells) || len(rec.Snapshot()) != 1 {
		t.Fatalf("格数不符应拒且表不动：%v %v", err, rec.Snapshot())
	}
	if err := rec.Load(titleRows(3)); err != nil {
		t.Fatal(err)
	}
	if rec.Len() != 3 || rec.PendingOps() != 1 { // 仍只有之前那条 append
		t.Fatalf("Load 后 Len=%d ops=%d", rec.Len(), rec.PendingOps())
	}
}

func TestValidationRejectsMisplacedCarrier(t *testing.T) {
	rec, err := New("title_rec") // int32 / byte / int64
	if err != nil {
		t.Fatal(err)
	}
	for name, cells := range map[string][]Cell{
		"int32 列放 double": {dbl(1), byt(1), i64(1)},
		"byte 列放 int":     {i32(1), i32(1), i64(1)},
		"int64 列放 string": {i32(1), byt(1), str("x")},
		"少一格":             {i32(1), byt(1)},
	} {
		if _, err := rec.Append(cells...); !errors.Is(err, ErrCells) {
			t.Errorf("%s：应报 ErrCells，得 %v", name, err)
		}
	}
	if rec.Len() != 0 || rec.PendingOps() != 0 {
		t.Fatal("被拒的写入不该留行、不该记操作")
	}
	// 零值格放行（编码为零值）；串列没有「0 长度」形态——串列给别的载体
	// 拒收（2026-12-12：原先放行的 NullText 载体会编码成 0 长度窄串，客户端
	// 解码越界，已删）。
	text, err := New("Repute_Record") // str / int32 / int32
	if err != nil {
		t.Fatal(err)
	}
	if _, err := text.Append(Cell{}, Cell{}, Cell{}); err != nil {
		t.Fatalf("零值格应放行：%v", err)
	}
	if _, err := text.Append(i32(1), i32(1), i32(0)); !errors.Is(err, ErrCells) {
		t.Fatalf("串列给 int 载体应报 ErrCells，得 %v", err)
	}
}

func TestInsertModifySetDelete(t *testing.T) {
	rec, err := New("Repute_Record")
	if err != nil {
		t.Fatal(err)
	}
	if err := rec.Load(titleRowsLike(2)); err != nil {
		t.Fatal(err)
	}
	rec.DrainOps()
	// Set 一格；SetCells 多格；列越界 / 行越界各自报错且不记操作。
	if err := rec.Set(0, 1, i32(42)); err != nil {
		t.Fatal(err)
	}
	if err := rec.SetCells(1, []int{0, 2}, []Cell{str("x"), i32(5)}); err != nil {
		t.Fatal(err)
	}
	if err := rec.Set(0, 3, i32(1)); !errors.Is(err, ErrColumn) {
		t.Fatalf("列越界应报 ErrColumn：%v", err)
	}
	if err := rec.Set(9, 0, i32(1)); !errors.Is(err, ErrRowRange) {
		t.Fatalf("行越界应报 ErrRowRange：%v", err)
	}
	if err := rec.SetCells(0, []int{0}, nil); !errors.Is(err, ErrCells) {
		t.Fatalf("列数/格数不等应报 ErrCells：%v", err)
	}
	if err := rec.SetCells(0, []int{0, 1, 0}, []Cell{str("a"), i32(1), str("b")}); !errors.Is(err, ErrColumn) {
		t.Fatalf("同列重复应报 ErrColumn：%v", err)
	}
	ops := rec.DrainOps()
	if len(ops) != 2 || ops[0].Op != OpSet || ops[0].Cols[0] != 1 || ops[1].Cols[1] != 2 {
		t.Fatalf("操作日志 = %+v", ops)
	}
	if *rec.Row(0)[1].Int != 42 || *rec.Row(1)[0].Text != "x" || *rec.Row(1)[2].Int != 5 {
		t.Fatalf("写格结果错：%v", rec.Snapshot())
	}

	// Insert 在头部：后续行后移。
	if err := rec.Insert(0, str("n"), i32(1), i32(0)); err != nil {
		t.Fatal(err)
	}
	if rec.Len() != 3 || *rec.Row(0)[1].Int != 1 || *rec.Row(1)[1].Int != 42 {
		t.Fatalf("插行后应后移：%v", rec.Snapshot())
	}
	if err := rec.Insert(9, str("n"), i32(1), i32(0)); !errors.Is(err, ErrRowRange) {
		t.Fatalf("插入行越界应报错：%v", err)
	}
	// Modify 整行覆写。
	if err := rec.Modify(2, str("m"), i32(8), i32(0)); err != nil {
		t.Fatal(err)
	}
	if *rec.Row(2)[1].Int != 8 {
		t.Fatalf("整行覆写错：%v", rec.Row(2))
	}
	// Delete：后续行前移；尾删、头删都可。
	for _, row := range []int{0, 0, 0} {
		if err := rec.Delete(row); err != nil {
			t.Fatal(err)
		}
	}
	if rec.Len() != 0 {
		t.Fatalf("删空后 Len=%d", rec.Len())
	}
	if err := rec.Delete(0); !errors.Is(err, ErrRowRange) {
		t.Fatalf("空表删行应报错：%v", err)
	}
	// Clear：空表不记操作；非空记一条（Row = 原行数）。
	if n := rec.Clear(); n != 0 || rec.PendingOps() != 5 {
		t.Fatalf("空表 Clear = %d，操作数 %d", n, rec.PendingOps())
	}
	if err := rec.Load(titleRowsLike(4)); err != nil {
		t.Fatal(err)
	}
	rec.DrainOps()
	if n := rec.Clear(); n != 4 {
		t.Fatalf("Clear = %d", n)
	}
	if ops := rec.DrainOps(); len(ops) != 1 || ops[0].Op != OpClear || ops[0].Row != 4 {
		t.Fatalf("clear 操作 = %+v", ops)
	}
}

func TestOpString(t *testing.T) {
	if OpAppend.String() != "append" || OpClear.String() != "clear" || Op(0).String() != "op(0)" {
		t.Fatal("Op.String 错")
	}
}

// ---- 夹具 ----

// titleRowsLike Repute_Record 形状（str / int32 / int32）的 n 行。
func titleRowsLike(n int) [][]Cell {
	var rows [][]Cell
	for i := 0; i < n; i++ {
		rows = append(rows, []Cell{str("r"), i32(uint32(i)), i32(0)})
	}
	return rows
}

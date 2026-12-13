package prop

// record.go 一张记录表的行存储 + 行操作日志。

import (
	"errors"
	"fmt"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
)

// Cell 记录行的一格（六型载体；构造用 entergen.RecordInt / RecordDouble / …，
// 那边的 RecordCell 就是本类型的别名）。表对格按值持有：写入、读回、操作
// 日志三处互不共享指针，经指针改写读回的格不会波及表内。
//
// 串列没有「0 长度」形态：空串也是「长度 1（宽串 2）+ NUL」。客户端记录行
// 解码器对 0 长度串取 data[len-1] 验结尾 NUL 会越界读（2026-12-12 真机：1341
// 杀怪目标行 scene 列写成 0 长度，客户端当场崩），原先的 NullText 载体已删。
type Cell struct {
	Int      *uint32
	Int64    *int64
	Byte     *uint32
	Double   *float64
	Text     *string
	IsObject bool
}

// Op 行操作类型。
type Op uint8

const (
	OpAppend Op = iota + 1 // 尾部加行
	OpInsert               // 在 Row 处插入一行，后续行后移
	OpModify               // 整行覆写
	OpSet                  // 写格：Cols 与 Cells 对位
	OpDelete               // 删行，后续行前移
	OpClear                // 清表（Row = 清空前的行数）
)

// String 诊断用名字（与 fsgame 行操作日志同词）。
func (op Op) String() string {
	switch op {
	case OpAppend:
		return "append"
	case OpInsert:
		return "insert"
	case OpModify:
		return "modify"
	case OpSet:
		return "set"
	case OpDelete:
		return "delete"
	case OpClear:
		return "clear"
	}
	return fmt.Sprintf("op(%d)", uint8(op))
}

// RowOp 一条行操作：做了什么、在哪一行、写了哪些格。
type RowOp struct {
	Op    Op
	Row   int
	Cols  []int // OpSet 写的列号（与 Cells 对位）；整行操作为 nil
	Cells []Cell
}

// Record 一张记录表的服务端行镜像 + 行操作日志。
type Record struct {
	schema clientdata.RecordSchema
	rows   [][]Cell
	ops    []RowOp
}

// 三类写入错误（errors.Is 可判）。
var (
	ErrRowRange = errors.New("prop: 行号越界")
	ErrColumn   = errors.New("prop: 列号越界")
	ErrCells    = errors.New("prop: 格与 schema 列型不符")
)

// maxRows 行数的线型上限（0x11/0x12/0x13 的行号都是 u16）。
const maxRows = 0x10000

// New 按官方表名建空表：schema 取 clientdata 的 0x0A 表（按名查，不扫全表——
// 每次行变更都会建表）；缺名、或表的列型无法编码（float32 列没有线型）报错。
func New(name string) (*Record, error) {
	schema, ok := clientdata.RecordSchemaByName(name)
	if !ok {
		return nil, fmt.Errorf("prop: 记录表 %q 不在官方 0x0A 表里", name)
	}
	return NewWithSchema(schema)
}

// NewWithSchema 按给定 schema 建空表。
func NewWithSchema(schema clientdata.RecordSchema) (*Record, error) {
	for col, colType := range schema.ColumnTypes {
		switch colType {
		case 1, 2, 3, 4, 6, 7, 8, 9:
		default:
			return nil, fmt.Errorf("prop: 记录表 %q 第 %d 列列型 %d 无法编码", schema.Name, col, colType)
		}
	}
	return &Record{schema: schema}, nil
}

// Name 表名；Index 官方 0x0A 下标；ColumnTypes 官方列型码（拷贝）。
func (r *Record) Name() string        { return r.schema.Name }
func (r *Record) Index() uint16       { return r.schema.Index }
func (r *Record) ColumnTypes() []byte { return append([]byte(nil), r.schema.ColumnTypes...) }

// Len 行数。
func (r *Record) Len() int { return len(r.rows) }

// Row 第 i 行（越界 nil）。
func (r *Record) Row(i int) []Cell {
	if i < 0 || i >= len(r.rows) {
		return nil
	}
	return cloneRow(r.rows[i])
}

// Snapshot 全部行的拷贝（登录整表下发的数据源）。
func (r *Record) Snapshot() [][]Cell {
	out := make([][]Cell, len(r.rows))
	for i, row := range r.rows {
		out[i] = cloneRow(row)
	}
	return out
}

// Load 整表替换（不记操作：读档 / 登录镜像的行来源）。逐行校验；出错时原表不动。
func (r *Record) Load(rows [][]Cell) error {
	for i, cells := range rows {
		if err := r.checkRow(cells); err != nil {
			return fmt.Errorf("第 %d 行: %w", i, err)
		}
	}
	if len(rows) > maxRows {
		return fmt.Errorf("%w: %d 行超上限 %d", ErrRowRange, len(rows), maxRows)
	}
	loaded := make([][]Cell, len(rows))
	for i, cells := range rows {
		loaded[i] = cloneRow(cells)
	}
	r.rows = loaded
	return nil
}

// ---- 变更（写操作日志） ----

// Append 尾部加一行，返回新行下标。
func (r *Record) Append(cells ...Cell) (int, error) {
	if err := r.checkRow(cells); err != nil {
		return -1, err
	}
	if len(r.rows) >= maxRows {
		return -1, fmt.Errorf("%w: 表满 %d 行", ErrRowRange, maxRows)
	}
	row := cloneRow(cells)
	r.rows = append(r.rows, row)
	r.log(RowOp{Op: OpAppend, Row: len(r.rows) - 1, Cells: cloneRow(row)})
	return len(r.rows) - 1, nil
}

// Insert 在 row 处插入一行（row == Len 即尾部追加），后续行后移。
func (r *Record) Insert(row int, cells ...Cell) error {
	if err := r.checkRow(cells); err != nil {
		return err
	}
	if row < 0 || row > len(r.rows) || len(r.rows) >= maxRows {
		return fmt.Errorf("%w: 插入行 %d（现有 %d 行）", ErrRowRange, row, len(r.rows))
	}
	stored := cloneRow(cells)
	r.rows = append(r.rows, nil)
	copy(r.rows[row+1:], r.rows[row:])
	r.rows[row] = stored
	r.log(RowOp{Op: OpInsert, Row: row, Cells: cloneRow(stored)})
	return nil
}

// Modify 整行覆写。
func (r *Record) Modify(row int, cells ...Cell) error {
	if err := r.rowRange(row); err != nil {
		return err
	}
	if err := r.checkRow(cells); err != nil {
		return err
	}
	stored := cloneRow(cells)
	r.rows[row] = stored
	r.log(RowOp{Op: OpModify, Row: row, Cells: cloneRow(stored)})
	return nil
}

// Set 写一格。
func (r *Record) Set(row, col int, cell Cell) error {
	return r.SetCells(row, []int{col}, []Cell{cell})
}

// SetCells 写多格：cols 与 cells 对位（一帧逐格写）。同一列出现两次报错
// （两次写同列的格帧没有意义，多半是调用方拼错了列号）。
func (r *Record) SetCells(row int, cols []int, cells []Cell) error {
	if err := r.rowRange(row); err != nil {
		return err
	}
	if len(cols) == 0 || len(cols) != len(cells) {
		return fmt.Errorf("%w: 列数 %d / 格数 %d（须等长且非空）", ErrCells, len(cols), len(cells))
	}
	written := map[int]bool{}
	for i, col := range cols {
		if written[col] {
			return fmt.Errorf("%w: 列 %d 重复", ErrColumn, col)
		}
		written[col] = true
		if err := r.checkCell(col, cells[i]); err != nil {
			return err
		}
	}
	for i, col := range cols {
		r.rows[row][col] = cloneCell(cells[i])
	}
	r.log(RowOp{Op: OpSet, Row: row, Cols: append([]int(nil), cols...), Cells: cloneRow(cells)})
	return nil
}

// Delete 删行，后续行前移。
func (r *Record) Delete(row int) error {
	if err := r.rowRange(row); err != nil {
		return err
	}
	r.rows = append(r.rows[:row], r.rows[row+1:]...)
	r.log(RowOp{Op: OpDelete, Row: row})
	return nil
}

// Clear 清表，返回清空前的行数（空表清空不记操作）。
func (r *Record) Clear() int {
	n := len(r.rows)
	r.rows = nil
	if n > 0 {
		r.log(RowOp{Op: OpClear, Row: n})
	}
	return n
}

// ---- 操作日志 ----

// DrainOps 取走自上次以来的行操作（取后清空）。
func (r *Record) DrainOps() []RowOp {
	ops := r.ops
	r.ops = nil
	return ops
}

// PendingOps 未取走的行操作数（诊断面）。
func (r *Record) PendingOps() int { return len(r.ops) }

func (r *Record) log(op RowOp) { r.ops = append(r.ops, op) }

// cloneRow 行的深拷贝（格的指针字段另分配）。
func cloneRow(cells []Cell) []Cell {
	out := make([]Cell, len(cells))
	for i, c := range cells {
		out[i] = cloneCell(c)
	}
	return out
}

// cloneCell 格的深拷贝。
func cloneCell(c Cell) Cell {
	if c.Int != nil {
		v := *c.Int
		c.Int = &v
	}
	if c.Int64 != nil {
		v := *c.Int64
		c.Int64 = &v
	}
	if c.Byte != nil {
		v := *c.Byte
		c.Byte = &v
	}
	if c.Double != nil {
		v := *c.Double
		c.Double = &v
	}
	if c.Text != nil {
		v := *c.Text
		c.Text = &v
	}
	return c
}

// ---- 校验 ----

func (r *Record) rowRange(row int) error {
	if row < 0 || row >= len(r.rows) {
		return fmt.Errorf("%w: %d（现有 %d 行）", ErrRowRange, row, len(r.rows))
	}
	return nil
}

// checkRow 整行的格数与载体须合 schema。
func (r *Record) checkRow(cells []Cell) error {
	if len(cells) != len(r.schema.ColumnTypes) {
		return fmt.Errorf("%w: %s 要 %d 格，得 %d 格", ErrCells, r.schema.Name, len(r.schema.ColumnTypes), len(cells))
	}
	for col, cell := range cells {
		if err := r.checkCell(col, cell); err != nil {
			return err
		}
	}
	return nil
}

// checkCell 一格：列号在表内、载体是列型读的字段（零值格放行——编码为零值）。
func (r *Record) checkCell(col int, cell Cell) error {
	if col < 0 || col >= len(r.schema.ColumnTypes) {
		return fmt.Errorf("%w: %d（%s 共 %d 列）", ErrColumn, col, r.schema.Name, len(r.schema.ColumnTypes))
	}
	if cell == (Cell{}) {
		return nil
	}
	colType := r.schema.ColumnTypes[col]
	var ok bool
	switch colType {
	case 1: // byte
		ok = cell.Byte != nil
	case 2, 3: // word / int32
		ok = cell.Int != nil
	case 4, 9: // int64 / object
		ok = cell.Int64 != nil
	case 6: // f64
		ok = cell.Double != nil
	case 7, 8: // 窄串 / 宽串
		ok = cell.Text != nil
	}
	if !ok {
		return fmt.Errorf("%w: %s 第 %d 列（列型 %d）的格载体不符", ErrCells, r.schema.Name, col, colType)
	}
	return nil
}

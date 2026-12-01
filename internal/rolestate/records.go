package rolestate

// records.go 行操作驱动的记录表变更面：RoleState 上对应官方 0x0A 表的切片
// （BingLu → binglu_rank_rec、Reputes → Repute_Record）仍是存档与登录整表
// 下发的事实源；变更走 prop.Record——每次变更以切片当前行为底装入（不记
// 操作）→ fn 写行（写操作日志）→ 行投回切片——操作日志交给
// entergen.RecordOpsFrames 成帧。不留会话期镜像，切片与行镜像不会走散。
//
// 写入即按官方列型校验：错列、错载体在改档前就报错，切片不动。

import (
	"fmt"

	"github.com/lizhanyin/9yin-server-go/internal/prop"
)

// ReputeFlagTask 任务完成奖励的声望行标志列（官服行恒 1；再战江湖跳过引导
// 的奖励行是 2，由调用方给值）。
const ReputeFlagTask int32 = 1

// BingLuWord 兵录列值钳到 u16（负值归零）。
func BingLuWord(v int) uint16 {
	if v <= 0 {
		return 0
	}
	if v > 0xFFFF {
		return 0xFFFF
	}
	return uint16(v)
}

// BingLuRowCells 一行兵录的三格（等级 / 进度 / 上限；三列 u16 走 Int 载体）。
func BingLuRowCells(entry BingLuRow) []prop.Cell {
	level, fill, max := uint32(BingLuWord(entry.Level)), uint32(BingLuWord(entry.Fill)), uint32(BingLuWord(entry.Max))
	return []prop.Cell{{Int: &level}, {Int: &fill}, {Int: &max}}
}

// BingLuRowOf 三格还原一行兵录。
func BingLuRowOf(cells []prop.Cell) BingLuRow {
	word := func(i int) int {
		if i >= len(cells) || cells[i].Int == nil {
			return 0
		}
		return int(*cells[i].Int)
	}
	return BingLuRow{Level: word(0), Fill: word(1), Max: word(2)}
}

// ReputeCells 一行声望的三格（名称 / 数值 / 标志）。
func ReputeCells(r Repute) []prop.Cell {
	count, flag := uint32(r.Count), uint32(r.Flag)
	return []prop.Cell{prop.Cell{Text: &r.Name}, {Int: &count}, {Int: &flag}}
}

// BingLuSet 写一行兵录（行操作驱动）：一条 OpSet 写三列，行同时写回 BingLu。
// 行号须在稠密 12 行内（0..11）。三列线上是 u16：写回档的值按 u16 钳位
// （负值归零、超 65535 取 65535），写后 BingLu 恒为稠密 12 行。
func (st *RoleState) BingLuSet(row int, entry BingLuRow) ([]prop.RowOp, error) {
	rows := make([][]prop.Cell, BingLuRowCount)
	for i, cur := range st.BingLuRows() {
		rows[i] = BingLuRowCells(cur)
	}
	rec, err := recordChange("binglu_rank_rec", rows, func(rec *prop.Record) error {
		return rec.SetCells(row, []int{0, 1, 2}, BingLuRowCells(entry))
	})
	if err != nil {
		return nil, fmt.Errorf("binglu_rank_rec 行 %d: %w", row, err)
	}
	st.BingLu = make([]BingLuRow, BingLuRowCount)
	for i := range st.BingLu {
		st.BingLu[i] = BingLuRowOf(rec.Row(i))
	}
	return rec.DrainOps(), nil
}

// ReputeAdd 声望累加（行操作驱动）：已有同名行写数值格（一条 OpSet，标志列
// 不动）；没有则尾部加行（一条 OpAppend，标志列 = flag）。行同时写回
// Reputes。返回行下标、新数值、是否新加，以及交给 entergen.RecordOpsFrames
// 成帧的行操作。
func (st *RoleState) ReputeAdd(name string, count, flag int32) (row int, total int32, added bool, ops []prop.RowOp, err error) {
	rows := make([][]prop.Cell, len(st.Reputes))
	for i, r := range st.Reputes {
		rows[i] = ReputeCells(r)
	}
	rec, err := recordChange("Repute_Record", rows, func(rec *prop.Record) error {
		for i := 0; i < rec.Len(); i++ {
			cells := rec.Row(i)
			if cells[0].Text == nil || *cells[0].Text != name || cells[1].Int == nil {
				continue
			}
			sum := int32(*cells[1].Int) + count
			if err := rec.Set(i, 1, int32Cell(sum)); err != nil {
				return err
			}
			row, total, added = i, sum, false
			return nil
		}
		n, err := rec.Append(ReputeCells(Repute{Name: name, Count: count, Flag: flag})...)
		if err != nil {
			return err
		}
		row, total, added = n, count, true
		return nil
	})
	if err != nil {
		return 0, 0, false, nil, fmt.Errorf("Repute_Record %s: %w", name, err)
	}
	// 投回切片：表里的行都经 ReputeCells / Append 进来，三格载体恒非空。
	st.Reputes = make([]Repute, rec.Len())
	for i := range st.Reputes {
		cells := rec.Row(i)
		st.Reputes[i] = Repute{Name: *cells[0].Text, Count: int32(*cells[1].Int), Flag: int32(*cells[2].Int)}
	}
	return row, total, added, rec.DrainOps(), nil
}

// int32Cell int32 列的一格（线上按 u32 位型写，读回还原成 int32）。
func int32Cell(v int32) prop.Cell { u := uint32(v); return prop.Cell{Int: &u} }

// recordChange 以 rows 为底建表、fn 变更；返回含操作日志的表。fn 中途出错
// 即整体失败（调用方不投回，切片不动）。
func recordChange(name string, rows [][]prop.Cell, fn func(rec *prop.Record) error) (*prop.Record, error) {
	rec, err := prop.New(name)
	if err != nil {
		return nil, err
	}
	if err := rec.Load(rows); err != nil {
		return nil, err
	}
	if err := fn(rec); err != nil {
		return nil, err
	}
	return rec, nil
}

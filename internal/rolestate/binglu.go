package rolestate

// binglu.go 兵录行的档内读写面（RoleState.BingLu 的稠密切片访问；行帧与
// 规则分别在 entergen/binglurec.go、internal/bingludata）。

// BingLuRowCount binglu_rank_rec 的稠密行数（官服帧实证 12 行：0..8 九兵
// 器、9 笛子占位、10 暗器、11 奇门）。
const BingLuRowCount = 12

// BingLuRowAt 取一行兵录；无档 / 下标越界返回全零行。
func (st *RoleState) BingLuRowAt(row int) BingLuRow {
	if row < 0 || row >= len(st.BingLu) {
		return BingLuRow{}
	}
	return st.BingLu[row]
}

// SetBingLuRow 写一行兵录（切片按需增长到 row+1，中间补零行）。
func (st *RoleState) SetBingLuRow(row int, entry BingLuRow) {
	if row < 0 || row >= BingLuRowCount {
		return
	}
	for len(st.BingLu) <= row {
		st.BingLu = append(st.BingLu, BingLuRow{})
	}
	st.BingLu[row] = entry
}

// BingLuRows 全部稠密行（len=12；无档即 12 行全零——官服初始号帧形态）。
// 返回拷贝，改档走 SetBingLuRow。
func (st *RoleState) BingLuRows() []BingLuRow {
	rows := make([]BingLuRow, BingLuRowCount)
	copy(rows, st.BingLu)
	return rows
}

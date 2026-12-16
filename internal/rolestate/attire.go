package rolestate

// attire.go 梳妆阁图纸收藏的取值面（存档字段 AttireCollected / AttireCollectStrict 的语义）。
// 落账与收藏即用在 fssoloworld/attirecollect.go，记录表 blend_collect_rec 的帧在
// entergen/attireframes.go。

// AttireOwned 图纸 configID 的收藏件数（blend_collect_rec 的 OWNNUM）：记账的号
// （AttireCollectStrict）按存档，没收藏 0；存量号（建号时还没有记账，缺省）本性别图纸一律
// 视为收藏 1 件——2026-12-16 之前全解锁、收过什么无从得知，不能因为改了记账就把一身
// 「已收集」清成「未收集」；记了件的按记的件数。
func (st *RoleState) AttireOwned(configID string) int32 {
	own := st.AttireCollected[configID]
	if !st.AttireCollectStrict {
		own = max(own, 1)
	}
	return own
}

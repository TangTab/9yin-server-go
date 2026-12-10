package entergen

// wujirecords.go 武技的玩家记录 SecondWearWuJiRec（官方 196，单列 int32）：一行一个
// 穿在第二栏（增强栏）的武技号。
//
// 客户端条件表拿这张表判「武技 N 是否穿着」：condition.ini Type=4
// Name=SecondWearWuJiRec Para1=0 Para2=武技号（290 条），与 wuji_activate.ini
// [wuji_replace_skill] 的条件号一一对应（113969↔171、113949↔102）——「用了某招自动换成
// 武技变体技能 wuji_<招式>」全靠它，不推这张表第二栏穿了等于没穿。
//
// 官服没有这张表的帧样本（S2C 435 也零帧）。登录 / 切图随记录海整推（mount.go
// rowGenerators）；运行期穿戴变化由宿主按 memo 的旧行数倒序删后整推（cardframes.go
// RecordRebuildFrames，fssoloworld/wuji.go）。

// SecondWearWuJiRows 穿着的第二栏武技 → 记录行（格序即行序；0 值的空格不列）。
func SecondWearWuJiRows(worn []int32) [][]RecordCell {
	rows := make([][]RecordCell, 0, len(worn))
	for _, id := range worn {
		if id > 0 {
			rows = append(rows, []RecordCell{RecordInt(uint32(id))})
		}
	}
	return rows
}

// secondWearWuJiRows mount.go 的行推生成器：空表零帧。
func secondWearWuJiRows(ctx Context, recordIndex uint16) ([][]byte, error) {
	rows := SecondWearWuJiRows(ctx.State.WuJi.Slots[1])
	if len(rows) == 0 {
		return nil, nil
	}
	return RecordAddRowsFrames(ctx.Identity.ObjectID, ctx.Identity.OwnerID, recordIndex, 0, rows)
}

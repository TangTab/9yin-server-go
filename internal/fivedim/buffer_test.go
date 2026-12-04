package fivedim

// buffer_test.go 经脉档行的 buff 位（BufferID/BufferLevel/BufferCondition）
// 解析：合成夹具 + 真实 share 树对拍（416 档分布与四条锚点档，锚点出自
// 2026-12-04 对 jingmai_varprop.ini 的脚本核对）。

import "testing"

func TestLevelBufferFields(t *testing.T) {
	cat := loadFixture(t)
	first, ok := cat.RowOf(101001)
	if !ok {
		t.Fatal("档 101001 应存在")
	}
	if first.BufferID != "buf_jm_test" || first.BufferLevel != 1 || first.BufferCondition != "" {
		t.Errorf("1 级档 buff 位不符: %+v", first)
	}
	// 逆脉顶档形态：带条件、缺 BufferLevel 键（真实树 [123216] 同款，保持 0）。
	ni, ok := cat.RowOf(101003)
	if !ok {
		t.Fatal("档 101003 应存在")
	}
	if ni.BufferID != "buff_ni_test" || ni.BufferLevel != 0 || ni.BufferCondition != "202468" {
		t.Errorf("顶档 buff 位不符: %+v", ni)
	}
	// 没带 buff 位的档全空。
	plain, _ := cat.RowOf(101002)
	if plain.BufferID != "" || plain.BufferLevel != 0 || plain.BufferCondition != "" {
		t.Errorf("2 级档不应有 buff 位: %+v", plain)
	}
}

// TestRealJingMaiBufferColumns 真实树：416 档带 BufferID；阴维全档恒 1、阳维
// 152 级是 2、逆脉 216 顶档带条件、[123216] 缺 BufferLevel。
func TestRealJingMaiBufferColumns(t *testing.T) {
	cat := realCatalog(t)
	total := 0
	cat.Each(func(no int32, level *Level) bool {
		if level.BufferID != "" {
			total++
		}
		return true
	})
	if total != 416 {
		t.Errorf("带 BufferID 的档数 = %d, want 416", total)
	}
	for no, want := range map[int32]Level{
		115001: {BufferID: "buf_jm_yinwei", BufferLevel: 1},
		116152: {BufferID: "buf_jm_yangwei", BufferLevel: 2},
		121216: {BufferID: "buff_shoushaoyin_ni", BufferLevel: 1, BufferCondition: "202468"},
		123216: {BufferID: "buff_shoutaiyin_ni", BufferCondition: "202462"},
	} {
		row, ok := cat.RowOf(no)
		if !ok {
			t.Errorf("档 %d 应存在", no)
			continue
		}
		if row.BufferID != want.BufferID || row.BufferLevel != want.BufferLevel ||
			row.BufferCondition != want.BufferCondition {
			t.Errorf("档 %d buff 位 = (%s,%d,%s), want (%s,%d,%s)", no,
				row.BufferID, row.BufferLevel, row.BufferCondition,
				want.BufferID, want.BufferLevel, want.BufferCondition)
		}
	}
}

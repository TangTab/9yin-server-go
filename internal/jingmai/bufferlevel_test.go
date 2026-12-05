package jingmai

// bufferlevel_test.go 经脉 buff 位随层重取（ApplyLevelRow）：真实 share 树对拍。
// 官服大号登录 View45 逆脉行带 BufferID/BufferCondition/BufferLevel 三列
//（docs/combat/属性系统取证-官服0D与分层口径.md §7.1）——存档行同源随层写。

import (
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// ApplyLevelRow 把档行 buff 位随层写进存档行；没带 buff 位的层清空（升层跨过
// 阳维 138 级、或 GM 直设回落低层时）。
func TestApplyLevelRowBufferFields(t *testing.T) {
	sys := realSystem(t)
	for _, tc := range []struct {
		id           string
		level        int32
		bufferID     string
		bufferLevel  int32
		condition    string
		wantBuffered bool
	}{
		{"jm_yinwei", 1, "buf_jm_yinwei", 1, "", true},
		{"jm_yinwei", 180, "buf_jm_yinwei", 1, "", true},
		{"jm_yangwei", 137, "", 0, "", false},
		{"jm_yangwei", 152, "buf_jm_yangwei", 2, "", true},
		{"jm_yangwei", 180, "buf_jm_yangwei", 4, "", true},
		{"jm_shoushaoyin_ni", 216, "buff_shoushaoyin_ni", 1, "202468", true},
		// [123216] 档缺 BufferLevel 键：BufferID 带回、档位 0。
		{"jm_shoutaiyin_ni", 216, "buff_shoutaiyin_ni", 0, "202462", true},
	} {
		m, ok := sys.Cat.Meridian(tc.id)
		if !ok {
			t.Fatalf("经脉 %s 应在目录", tc.id)
		}
		row := rolestate.Meridian{ConfigID: tc.id, StaticData: int(m.StaticData)}
		sys.ApplyLevelRow(&row, m, tc.level)
		if row.Level != int(tc.level) || row.VarPropNo == 0 || row.Total < 0 {
			t.Errorf("%s %d 层基础位不符: %+v", tc.id, tc.level, row)
		}
		if tc.wantBuffered {
			if row.BufferID != tc.bufferID || row.BufferLevel != tc.bufferLevel || row.BufferCondition != tc.condition {
				t.Errorf("%s %d 层 buff 位 = (%s,%d,%s), want (%s,%d,%s)", tc.id, tc.level,
					row.BufferID, row.BufferLevel, row.BufferCondition, tc.bufferID, tc.bufferLevel, tc.condition)
			}
		} else if row.BufferID != "" {
			t.Errorf("%s %d 层不应带 buff 位: %+v", tc.id, tc.level, row)
		}
	}
}

// 开通回写：Open 建 1 级行即带档行 buff 位（阴维 1 级即带）。
func TestOpenWritesBufferFields(t *testing.T) {
	sys := realSystem(t)
	st := &rolestate.RoleState{}
	if _, err := sys.Open(st, "jm_yinwei"); err != nil {
		t.Fatal(err)
	}
	if row := Row(st, "jm_yinwei"); row.BufferID != "buf_jm_yinwei" || row.BufferLevel != 1 {
		t.Fatalf("开通 1 级即应带阴维 buff 位: %+v", row)
	}
}

// RefreshBufferRows 登录回填（真实树）：更早的存档行没有 buff 位，按目录补齐；
// 没有 buff 位的层上残留的旧值清空；层数 ≤ 0 按 1 层；只动这三个字段。
func TestRefreshBufferRows(t *testing.T) {
	sys := realSystem(t)
	st := &rolestate.RoleState{JingMai: []rolestate.Meridian{
		{ConfigID: "jm_yinwei", StaticData: 15, Level: 9, VarPropNo: 115009, Total: 700},
		{ConfigID: "jm_yangwei", StaticData: 16, Level: 152},
		{ConfigID: "jm_dantian", StaticData: 41, Level: 1, BufferID: "stale", BufferLevel: 3},
		{ConfigID: "jm_chong", StaticData: 17},
	}}
	if !sys.RefreshBufferRows(st) {
		t.Fatal("首次调用应报有改动")
	}
	want := []rolestate.Meridian{
		{ConfigID: "jm_yinwei", StaticData: 15, Level: 9, VarPropNo: 115009, Total: 700, BufferID: "buf_jm_yinwei", BufferLevel: 1},
		{ConfigID: "jm_yangwei", StaticData: 16, Level: 152, BufferID: "buf_jm_yangwei", BufferLevel: 2},
		{ConfigID: "jm_dantian", StaticData: 41, Level: 1},
		{ConfigID: "jm_chong", StaticData: 17, BufferID: "buf_jm_chong", BufferLevel: 1},
	}
	for i := range want {
		if st.JingMai[i] != want[i] {
			t.Errorf("行 %d 回填不符:\n got %+v\nwant %+v", i, st.JingMai[i], want[i])
		}
	}
	if sys.RefreshBufferRows(st) {
		t.Fatal("二次调用应无改动")
	}
}

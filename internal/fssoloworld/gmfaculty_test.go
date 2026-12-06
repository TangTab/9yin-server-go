package fssoloworld

// gmfaculty_test.go gm faculty（faculty.go gmFacultyCommand；面板「武学与修炼」
// 的「增加修为」）：加修为走 facultyAdd——潜能不动、夹 int32 上限防溢、推修炼
// 资源批；无参读数；越界与非数值拒收。

import (
	"math"
	"strings"
	"testing"
)

func TestGmFacultyCommand(t *testing.T) {
	_, pl, frames, gm := newGmDebugFixture(t)
	st := &pl.roleState
	st.Faculty, st.HoldFaculty = 1000, 77

	// 走分发：加 500 → 修为 1500、潜能不动；回执带新值。
	if out := gm("faculty", "acct", "500"); !strings.Contains(out, ">gm faculty acct: +500 修为 → faculty=1500 hold=77\r") {
		t.Fatalf("加修为回执: %q", out)
	}
	if st.Faculty != 1500 || st.HoldFaculty != 77 {
		t.Fatalf("Faculty=%d Hold=%d, want 1500/77", st.Faculty, st.HoldFaculty)
	}
	// 推过修炼资源批：Faculty / HoldFaculty 两位同批。
	batch := false
	for _, p := range sentProps(*frames) {
		if f, ok := p["Faculty"]; ok && f == 1500 && p["HoldFaculty"] == 77 {
			batch = true
		}
	}
	if !batch {
		t.Fatalf("应推修炼资源批（Faculty=1500 HoldFaculty=77）: %s", facultyOutline(*frames))
	}

	// 无参读数。
	if out := gm("faculty", "acct"); !strings.Contains(out, ">gm faculty acct: faculty=1500 hold=77\r") {
		t.Fatalf("读数回执: %q", out)
	}

	// 越界 / 非数值拒收：0、负数、超单次上限、小数、非数字——状态不动、不发帧。
	*frames = nil
	for _, bad := range []string{"0", "-5", "2000000001", "1.5", "abc"} {
		if out := gm("faculty", "acct", bad); !strings.HasPrefix(out, ">usage: gm faculty <who> [amount 1-2000000000]\r") {
			t.Fatalf("bad %q 应答: %q", bad, out)
		}
	}
	if st.Faculty != 1500 || len(*frames) != 0 {
		t.Fatalf("拒收不该动状态、不该发帧: Faculty=%d frames=%d", st.Faculty, len(*frames))
	}

	// 夹 int32 上限：余额接近上限时只加到上限，不溢出。
	st.Faculty = math.MaxInt32 - 100
	if out := gm("faculty", "acct", "5000"); !strings.Contains(out, ">gm faculty acct: +100 修为 → faculty=2147483647 hold=77\r") {
		t.Fatalf("夹上限回执: %q", out)
	}
	if st.Faculty != math.MaxInt32 {
		t.Fatalf("Faculty=%d, want MaxInt32", st.Faculty)
	}
}

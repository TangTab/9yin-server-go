package neigongdata

// actfaculty_test.go 演武丹药表（actfaculty.go）单测：夹具行解析 + 真档
// 官服锚点（任务-入门 抓包：唐门一内 1 层第三张卡费用 1430、2 层 1980）。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

// TestActFacultyRows 行解析：价格比与三卡基础值按列取；尾逗号行取前 5 段；
// 畸形行/缺行不收录。
func TestActFacultyRows(t *testing.T) {
	c, err := Load(writeTree(t, map[string]string{
		"share/faculty/wuxuebaseinfo.ini":  "[ng_a]\nnWuXing=6\n",
		"share/faculty/actfacultyinfo.ini": "[ng_a]\nr=1,11,10,40,130\nr=2,11,20,60,180,\nr=3,11,20\nr=x,11,20,60,180\nr=4,11,20,60,abc\n",
		"share/faculty/wuxuelevelinfo.ini": "[ng_a]\nr=1,750,172\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	row, ok := c.ActFacultyRow("ng_a", 1)
	if !ok || row.PriceRatio != 11 || row.Base != [3]int32{10, 40, 130} {
		t.Fatalf("ActFacultyRow(ng_a,1)=%+v,%v, want price 11 base [10 40 130]", row, ok)
	}
	// 尾逗号（6 段）行：前 5 段照收。
	if row, ok = c.ActFacultyRow("ng_a", 2); !ok || row.Base != [3]int32{20, 60, 180} {
		t.Fatalf("ActFacultyRow(ng_a,2) 尾逗号行=%+v,%v", row, ok)
	}
	for _, level := range []int32{3, 4, 5} {
		if _, ok := c.ActFacultyRow("ng_a", level); ok {
			t.Fatalf("ActFacultyRow(ng_a,%d) 畸形/缺行应 ok=false", level)
		}
	}
	if _, ok := c.ActFacultyRow("ng_absent", 1); ok {
		t.Fatal("未收录武学应 ok=false")
	}
	var nilCatalog *Catalog
	if _, ok := nilCatalog.ActFacultyRow("ng_a", 1); ok {
		t.Fatal("nil 目录应 ok=false")
	}
}

// TestActFacultyAbsent 表缺席不废目录（演武按缺行拒收）。
func TestActFacultyAbsent(t *testing.T) {
	c, err := Load(writeTree(t, map[string]string{
		"share/faculty/wuxuebaseinfo.ini": "[ng_a]\nnWuXing=6\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := c.ActFacultyRow("ng_a", 1); ok {
		t.Fatal("无 actfacultyinfo.ini 应 ok=false")
	}
}

// TestRealActFacultyOfficialAnchor 真档 actfacultyinfo.ini：官服 任务-入门
// 抓包唐门一内（ng_tm_001）——1 层第三张卡费用 1430＝11×130、2 层 1980＝
// 11×180；坐忘功（ng_jh_001）1 层价格比 0（演武免费）。
func TestRealActFacultyOfficialAnchor(t *testing.T) {
	root := strings.TrimSpace(os.Getenv("NINEYIN_DATA_ROOT"))
	if root == "" {
		root = filepath.Join("..", "..", "testdata")
	}
	if _, err := res.Stat(filepath.Join(root, "share", "faculty", "actfacultyinfo.ini")); err != nil {
		t.Skipf("数据根没有 share/faculty/actfacultyinfo.ini（%v）；设 NINEYIN_DATA_ROOT 指向带 share 的数据根", err)
	}
	c, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range []struct {
		book  string
		level int32
		row   ActFacultyRow
	}{
		{"ng_tm_001", 1, ActFacultyRow{PriceRatio: 11, Base: [3]int32{10, 40, 130}}},
		{"ng_tm_001", 2, ActFacultyRow{PriceRatio: 11, Base: [3]int32{20, 60, 180}}},
		{"ng_jh_001", 1, ActFacultyRow{PriceRatio: 0, Base: [3]int32{5, 10, 20}}},
		{"ng_nh_001", 1, ActFacultyRow{PriceRatio: 11, Base: [3]int32{40, 140, 420}}},
	} {
		row, ok := c.ActFacultyRow(a.book, a.level)
		if !ok || row != a.row {
			t.Errorf("ActFacultyRow(%s,%d)=%+v,%v, want %+v", a.book, a.level, row, ok, a.row)
		}
	}
	if fee := func() int32 { r, _ := c.ActFacultyRow("ng_tm_001", 1); return r.PriceRatio * r.Base[2] }(); fee != 1430 {
		t.Errorf("唐门一内 1 层第三张卡费用=%d, want 1430（官服 m1 8046）", fee)
	}
}

package neigongdata

// powerlevel_test.go 实力点数面单测：单门最高点数（官服 0x0D 锚点）、称号
// 阶梯（残表 / 算式回落 / 真档逐行一致）、档号。

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

// powerLevelTree 夹具：坐忘功 ng_zw（36 层，点数＝层数）＋唐门一内 ng_tm
// （36 层，L+6）；withTitles 给一张乱序的残表。
func powerLevelTree(t *testing.T, withTitles bool) *Catalog {
	t.Helper()
	var varprop strings.Builder
	for lv := 1; lv <= 36; lv++ {
		varprop.WriteString("[" + strconv.Itoa(101000+lv) + "]\nLevel=" + strconv.Itoa(lv) + "\nNeiGongLevel=" + strconv.Itoa(lv) + "\n")
		varprop.WriteString("[" + strconv.Itoa(202000+lv) + "]\nLevel=" + strconv.Itoa(lv) + "\nNeiGongLevel=" + strconv.Itoa(lv+6) + "\n")
	}
	files := map[string]string{
		"share/faculty/wuxuebaseinfo.ini":         "[ng_zw]\nnWuXing=6\n[ng_tm]\nnWuXing=6\n",
		"share/skill/neigong/neigong.ini":         "[mind_ng_zw]\nQName=ng_zw\nStaticData=1\n[mind_ng_tm]\nQName=ng_tm\nStaticData=2\n",
		"share/skill/neigong/neigong_static.ini":  "[1]\nMinVarPropNo=101001\nMaxVarPropNo=101036\n[2]\nMinVarPropNo=202001\nMaxVarPropNo=202036\n",
		"share/skill/neigong/neigong_varprop.ini": varprop.String(),
	}
	if withTitles {
		files["share/faculty/facultylevel.ini"] = "[config]\nr=10,2000000000,title002\nr=0,2000000000,title001\n" +
			"r=6,2000000000,title002\nr=11,2000000000,title003\nr=121,2000000000,title025\n"
	}
	c, err := Load(writeTree(t, files))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestPeakPointTakesHighestSingleBook(t *testing.T) {
	c := powerLevelTree(t, true)
	books := []Learned{
		{ConfigID: "ng_zw", Level: 2}, // 坐忘功 2 层＝2 分（StaticData 走目录）
		{ConfigID: "ng_tm", Level: 2}, // 唐门一内 2 层＝8 分
	}
	// 官服锚点：这个号 PowerLevel=8（Σ 是 10）——取最高单门。
	if p, ok := c.PeakPoint(books); !ok || p != 8 {
		t.Fatalf("PeakPoint=%d,%v want 8", p, ok)
	}
	// 唐门一内 1 层＝7 分（官服 0x10 PowerLevel=7）。
	books[1].Level = 1
	if p, ok := c.PeakPoint(books); !ok || p != 7 {
		t.Fatalf("唐门 1 层 PeakPoint=%d,%v want 7", p, ok)
	}
	// 只有坐忘功：2（官服 PowerLevel=2）。
	if p, ok := c.PeakPoint(books[:1]); !ok || p != 2 {
		t.Fatalf("仅坐忘功 PeakPoint=%d,%v want 2", p, ok)
	}
	// 超层数钳满层；重复书只计一次。
	if p, ok := c.PeakPoint([]Learned{{ConfigID: "ng_tm", Level: 99}, {ConfigID: "ng_tm", Level: 3}}); !ok || p != 42 {
		t.Fatalf("超层 PeakPoint=%d,%v want 42", p, ok)
	}
	// 一门都查不到点数：ok=false。
	if _, ok := c.PeakPoint([]Learned{{ConfigID: "ng_ghost", Level: 3}, {ConfigID: " ", StaticData: 1, Level: 2}}); ok {
		t.Fatal("目录外的书应 ok=false")
	}
	// 经脉开通心法不算内功：学进行集（借 1 号曲线，36 层＝36 分）也当没有。
	if p, ok := c.PeakPoint([]Learned{{ConfigID: "ng_jm_01", StaticData: 1, Level: 36}}); ok {
		t.Fatalf("开通心法不该算进实力点数: %d", p)
	}
	if p, ok := c.PeakPoint(append(books, Learned{ConfigID: "ng_jm_01", StaticData: 1, Level: 36})); !ok || p != 7 {
		t.Fatalf("带开通心法的 PeakPoint=%d,%v want 7", p, ok)
	}
	if _, ok := c.PeakPoint(nil); ok {
		t.Fatal("无书应 ok=false")
	}
	var none *Catalog
	if _, ok := none.PeakPoint(books); ok {
		t.Fatal("nil 目录应 ok=false")
	}
}

func TestTitleForLadder(t *testing.T) {
	c := powerLevelTree(t, true)
	// 残表按点数升序成阶梯；低于首档取首档，超过末档取末档。
	for points, want := range map[int32]string{
		-1: "title001", 0: "title001", 5: "title001", 6: "title002", 10: "title002",
		11: "title003", 120: "title003", 121: "title025", 240: "title025",
	} {
		if got := c.TitleFor(points); got != want {
			t.Errorf("TitleFor(%d)=%q want %q", points, got, want)
		}
	}
	if got := c.TitleFor(131); got != "title025" {
		t.Errorf("TitleFor(131)=%q want title025", got)
	}
}

func TestTitleForFallsBackToFormula(t *testing.T) {
	c := powerLevelTree(t, false) // 没有 facultylevel.ini
	// 算式＝真表阶梯，逐档锚点。
	for points, want := range map[int32]string{
		0: "title001", 5: "title001", 6: "title002", 36: "title008", 120: "title024", 121: "title025",
		135: "title025", 136: "title026", 150: "title026", 151: "title027", 225: "title031", 226: "title032",
		240: "title032", 300: "title032",
	} {
		if got := c.TitleFor(points); got != want {
			t.Errorf("TitleFor(%d)=%q want %q", points, got, want)
		}
		if got := DefaultTitleFor(points); got != want {
			t.Errorf("DefaultTitleFor(%d)=%q want %q", points, got, want)
		}
	}
	var none *Catalog
	if got := none.TitleFor(131); got != "title025" {
		t.Errorf("nil 目录 TitleFor(131)=%q want title025", got)
	}
}

func TestVarPropNoOf(t *testing.T) {
	c := powerLevelTree(t, true)
	for _, tc := range []struct {
		staticData, level, want int32
	}{
		{1, 2, 101002}, {2, 2, 202002}, // 坐忘功 L2 / 唐门一内 L2
		{1, 99, 101036}, {2, 0, 202001}, // 超层钳满层 / 0 层钳 1 层
	} {
		if got, ok := c.VarPropNoOf(tc.staticData, tc.level); !ok || got != tc.want {
			t.Errorf("VarPropNoOf(%d,%d)=%d,%v want %d", tc.staticData, tc.level, got, ok, tc.want)
		}
	}
	if _, ok := c.VarPropNoOf(999, 1); ok {
		t.Error("未知书应 ok=false")
	}
	var none *Catalog
	if _, ok := none.VarPropNoOf(1, 1); ok {
		t.Error("nil 目录应 ok=false")
	}
}

// TestRealFacultyLevelLadder 真档 facultylevel.ini 逐行：表的称号＝算式回落
// （数据根换版后不等，说明阶梯变了，DefaultTitleFor 要跟着改）；官服 0x0D
// 锚点（坐忘功 2 层＝2、唐门一内 1/2 层＝7/8、锦衣六内满层＝131）。
func TestRealFacultyLevelLadder(t *testing.T) {
	root := strings.TrimSpace(os.Getenv("NINEYIN_DATA_ROOT"))
	if root == "" {
		root = filepath.Join("..", "..", "testdata")
	}
	path := filepath.Join(root, "share", "faculty", "facultylevel.ini")
	if _, err := res.Stat(path); err != nil {
		t.Skipf("数据根没有 share/faculty/facultylevel.ini（%v）；设 NINEYIN_DATA_ROOT 指向带 share 的数据根", err)
	}
	c, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	rows := 0
	_ = parseINI(path, func(section, key, value string) error {
		if section != "config" || key != "r" {
			return nil
		}
		parts := strings.Split(value, ",")
		if len(parts) < 3 {
			return nil
		}
		power, err := parseInt32(parts[0])
		if err != nil {
			return nil
		}
		want := strings.TrimSpace(parts[2])
		rows++
		if got := c.TitleFor(power); got != want {
			t.Errorf("真表 %d 点：TitleFor=%q 表=%q", power, got, want)
		}
		if got := DefaultTitleFor(power); got != want {
			t.Errorf("真表 %d 点：算式=%q 表=%q（阶梯变了，DefaultTitleFor 要改）", power, got, want)
		}
		return nil
	})
	if rows < 200 {
		t.Fatalf("真档 facultylevel.ini 只读到 %d 行", rows)
	}
	for _, anchor := range []struct {
		configID string
		level    int32
		want     int32
	}{
		{"ng_jh_001", 2, 2},    // 坐忘功 2 层
		{"ng_tm_001", 1, 7},    // 唐门一内 1 层
		{"ng_tm_001", 2, 8},    // 唐门一内 2 层
		{"ng_jz_006", 49, 131}, // 锦衣六内满层
	} {
		peak, ok := c.PeakPoint([]Learned{{ConfigID: anchor.configID, Level: anchor.level}})
		if !ok || peak != anchor.want {
			t.Errorf("真档锚点 %s L%d：PeakPoint=%d,%v want %d", anchor.configID, anchor.level, peak, ok, anchor.want)
		}
	}
}

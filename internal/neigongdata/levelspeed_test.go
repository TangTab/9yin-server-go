package neigongdata

// levelspeed_test.go wuxuelevelinfo.ini 速度列（LevelSpeed）单测：夹具树
// 解析 + 真档官服锚点（FillSpeed=172）。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

// TestLevelSpeedColumn 第三列 = 该级内修速度；缺列/非正值/缺级不收录。
func TestLevelSpeedColumn(t *testing.T) {
	c, err := Load(writeTree(t, map[string]string{
		"share/faculty/wuxuebaseinfo.ini":  "[ng_a]\nnWuXing=6\n",
		"share/faculty/wuxuelevelinfo.ini": "[ng_a]\nr=1,750,172\nr=2,1650,172\nr=3,3000,0\nr=4,4850\n[ng_b]\nr=1,100,43\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if speed, ok := c.LevelSpeed("ng_a", 1); !ok || speed != 172 {
		t.Fatalf("LevelSpeed(ng_a,1)=%d,%v, want 172,true", speed, ok)
	}
	if speed, ok := c.LevelSpeed("ng_a", 2); !ok || speed != 172 {
		t.Fatalf("LevelSpeed(ng_a,2)=%d,%v, want 172,true", speed, ok)
	}
	if speed, ok := c.LevelSpeed("ng_b", 1); !ok || speed != 43 {
		t.Fatalf("LevelSpeed(ng_b,1)=%d,%v, want 43,true", speed, ok)
	}
	// 非正值 / 缺列 / 缺级 / 未收录书：ok=false。
	for _, tc := range []struct {
		book  string
		level int32
	}{{"ng_a", 3}, {"ng_a", 4}, {"ng_a", 9}, {"ng_absent", 1}, {"ng_absent", 0}} {
		if speed, ok := c.LevelSpeed(tc.book, tc.level); ok {
			t.Fatalf("LevelSpeed(%s,%d)=%d,true, want ok=false", tc.book, tc.level, speed)
		}
	}
	// total 列不受影响。
	if total, ok := c.LevelTotal("ng_a", 2); !ok || total != 1650 {
		t.Fatalf("LevelTotal(ng_a,2)=%d,%v, want 1650,true", total, ok)
	}
	var nilCatalog *Catalog
	if _, ok := nilCatalog.LevelSpeed("ng_a", 1); ok {
		t.Fatal("nil 目录应 ok=false")
	}
}

// TestRealLevelSpeedOfficialAnchor 真档 wuxuelevelinfo.ini：官服三份抓包的
// FillSpeed 下发值都是 172（完整引导-女 坐忘功 1→2 层、任务-入门 唐门一内
// 1 层、任务-入门2 唐门一内 4 层），表第三列须逐级对上。
func TestRealLevelSpeedOfficialAnchor(t *testing.T) {
	root := strings.TrimSpace(os.Getenv("NINEYIN_DATA_ROOT"))
	if root == "" {
		root = filepath.Join("..", "..", "testdata")
	}
	if _, err := res.Stat(filepath.Join(root, "share", "faculty", "wuxuelevelinfo.ini")); err != nil {
		t.Skipf("数据根没有 share/faculty/wuxuelevelinfo.ini（%v）；设 NINEYIN_DATA_ROOT 指向带 share 的数据根", err)
	}
	c, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	anchors := []struct {
		book  string
		level int32
		total int32
	}{
		{"ng_jh_001", 1, 750},
		{"ng_jh_001", 2, 1650},
		{"ng_jh_001", 6, 10300},
		{"ng_tm_001", 1, 8050},
		{"ng_tm_001", 4, 18100},
	}
	for _, a := range anchors {
		speed, ok := c.LevelSpeed(a.book, a.level)
		if !ok || speed != 172 {
			t.Errorf("LevelSpeed(%s,%d)=%d,%v, want 172,true（官服 FillSpeed）", a.book, a.level, speed, ok)
		}
		if total, ok := c.LevelTotal(a.book, a.level); !ok || total != a.total {
			t.Errorf("LevelTotal(%s,%d)=%d,%v, want %d,true（官服 TotalFillValue）", a.book, a.level, total, ok, a.total)
		}
	}
}

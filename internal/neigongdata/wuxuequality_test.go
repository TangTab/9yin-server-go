package neigongdata

// wuxuequality_test.go wuxuebaseinfo nQuality（QualityOf）与 wuxuelevelinfo 招式行（LevelFill）：
// 期望值取官服 View40 技能行（A-登陆 大号：CS_jh_hyjf07 L11 行 Quality=5 / TotalFillValue=2531800；
// CS_jh_xfz02 L12 行 Quality=3；初始账号登陆-完整引导-女：CS_jh_cqgf01 L1 行 Quality=1 /
// TotalFillValue=19950、taolu_zhenfa_wzyx 行 WuXing=5）。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

func TestQualityAndLevelFill(t *testing.T) {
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
	for id, want := range map[string]int32{"CS_jh_hyjf07": 5, "CS_jh_xfz02": 3, "CS_jh_cqgf01": 1, "ng_jh_001": 1} {
		if got := c.QualityOf(id); got != want {
			t.Errorf("QualityOf(%s) = %d, want %d", id, got, want)
		}
	}
	if got := c.QualityOf("no_such_wuxue"); got != 0 {
		t.Errorf("未收录应 0, got %d", got)
	}
	for _, tc := range []struct {
		id    string
		level int32
		want  int32
	}{
		{"CS_jh_hyjf07", 11, 2531800},
		{"CS_jh_cqgf01", 1, 19950},
		{"CS_jh_cqgf03", 2, 39850},
	} {
		if got, ok := c.LevelFill(tc.id, tc.level); !ok || got != tc.want {
			t.Errorf("LevelFill(%s, %d) = %d,%v want %d", tc.id, tc.level, got, ok, tc.want)
		}
	}
	if _, ok := c.LevelFill("CS_jh_cqgf04_sky", 1); ok {
		t.Errorf("空中变体没有等级表（官服行不带 TotalFillValue），应 ok=false")
	}
	// 内功书的曲线照旧。
	if got, ok := c.LevelFill("ng_jh_001", 1); !ok || got <= 0 {
		t.Errorf("ng_jh_001 L1 的修炼度应仍可取, got %d,%v", got, ok)
	}
	var nilCatalog *Catalog
	if nilCatalog.QualityOf("x") != 0 {
		t.Errorf("nil 目录应 0")
	}
	if _, ok := nilCatalog.LevelFill("x", 1); ok {
		t.Errorf("nil 目录应 ok=false")
	}
}

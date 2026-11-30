package neigongdata

// equippacks_test.go 内功常驻 buff 档上「按已穿武器类型生效」的条件属性包取面
//（RunningEquipPacks）。真实数据：锦衣三内 buf_ng_jz_003「使用双手剑类武器时武器攻击力
// +13 / 18 / 24 / 30」（tmp/attraudit/m4_rest3.out）。

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

func TestRunningEquipPacksRealData(t *testing.T) {
	root := strings.TrimSpace(os.Getenv("NINEYIN_DATA_ROOT"))
	if root == "" {
		root = filepath.Join("..", "..", "testdata")
	}
	if _, err := res.Stat(filepath.Join(root, "share", "skill", "buff_varprop.ini")); err != nil {
		t.Skipf("数据根没有 share/skill/buff_varprop.ini（%v）", err)
	}
	c, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	staticOf := func(q string) int32 {
		t.Helper()
		meta, ok := c.BookMetaOf(q)
		if !ok {
			t.Fatalf("BookMetaOf(%s) 未命中", q)
		}
		return meta.StaticData
	}
	jz := staticOf("ng_jz_003")
	// 该书 1–5 级没有常驻 buff，6–15 / 16–25 / 26–35 级分别挂 buf_ng_jz_003 的 1 / 2 / 3 档；
	// 每档两个条件包：单手剑（ItemType 102，包 83 / 88 / 94）与双手剑（105，包 422 / 423 / 424）。
	for level, want := range map[int32][]string{6: {"83", "422"}, 15: {"83", "422"}, 16: {"88", "423"}, 26: {"94", "424"}, 35: {"94", "424"}} {
		if got := c.RunningEquipPacks(jz, level); !reflect.DeepEqual(got, want) {
			t.Errorf("ng_jz_003 L%d 条件包 = %v, want %v", level, got, want)
		}
	}
	// 常规宗派内功（坐忘功）的常驻 buff 档没有条件包；没带 buff 的层、层越界 / nil 目录也是空。
	for _, level := range []int32{1, 5, 99} {
		if got := c.RunningEquipPacks(jz, level); len(got) != 0 {
			t.Errorf("ng_jz_003 L%d 不该有条件包: %v", level, got)
		}
	}
	// 常规宗派内功（坐忘功）的常驻 buff 档没有条件包；层越界 / nil 目录也是空。
	if got := c.RunningEquipPacks(staticOf("ng_jh_001"), 6); len(got) != 0 {
		t.Errorf("坐忘功不该有条件包: %v", got)
	}
	var nilCat *Catalog
	if got := nilCat.RunningEquipPacks(jz, 1); got != nil {
		t.Errorf("nil 目录 = %v, want nil", got)
	}
	// RunningPacks 不受影响（属性包照给）。
	row, buff, ok := c.RunningPacks(jz, 1)
	if !ok || len(row) == 0 {
		t.Errorf("RunningPacks(ng_jz_003, 1) = %v / %v / %t", row, buff, ok)
	}
}

package bodydata

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeBody 建只含小体格两张表的数据根。
func writeBody(t *testing.T, items, bodies string) string {
	t.Helper()
	root := t.TempDir()
	for name, text := range map[string]string{BodyItemFile: items, BodyTableFile: bodies} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// TestLoadRootParsesTables 两张表落位：体型药的 UseType / BodyType / Add 与体型的缩放。
func TestLoadRootParsesTables(t *testing.T) {
	bornHat := `obj\char\g_s_jianghu000\g_s_jianghu000_h`
	root := writeBody(t, strings.Join([]string{
		"//[item_config]",
		"[size_01]",
		"UseType=1",
		"Buff=",
		"BodyType=3",
		"Add=10",
		"[size_02]",
		"UseType=1",
		"BodyType=4",
		"Add=10",
		"[size_normal]",
		"UseType=3",
	}, "\r\n"), strings.Join([]string{
		"[3]",
		"Scale=0.75",
		"Decay=2",
		"BornHat=" + bornHat,
		"Time=4.1",
		"FaceID=53",
		"[4]",
		"Scale=0.75",
	}, "\n"))
	c := LoadRoot(root)
	if c.MissingItems || c.MissingBodies || c.Len() != 3 {
		t.Fatalf("Missing=%v/%v Len=%d", c.MissingItems, c.MissingBodies, c.Len())
	}
	item, ok := c.Item("Size_01")
	if !ok || item != (Item{ConfigID: "size_01", UseType: UseTypeMaintain, BodyType: TypeLoli, Add: 10}) {
		t.Fatalf("size_01 = %+v ok=%v", item, ok)
	}
	if item, ok := c.Item("size_normal"); !ok || item.UseType != UseTypeRestore || item.BodyType != 0 {
		t.Fatalf("size_normal = %+v", item)
	}
	if _, ok := c.Item("nope"); ok {
		t.Fatal("非体型药不该命中")
	}
	if got := c.Scale(TypeLoli); got != 0.75 {
		t.Fatalf("萝莉缩放 = %v", got)
	}
	if got := c.Scale(TypeShota); got != 0.75 {
		t.Fatalf("正太缩放 = %v", got)
	}
	if got := c.Scale(TypeFemale); got != 1 {
		t.Fatalf("常服缩放 = %v", got)
	}
	if body := c.Body(TypeLoli); body.Decay != 2 || body.FaceID != 53 || body.Time != 4.1 || body.BornHat != bornHat {
		t.Fatalf("[3] = %+v", body)
	}
	if ids := c.Items(); len(ids) != 3 || ids[0].ConfigID != "size_01" || ids[2].ConfigID != "size_normal" {
		t.Fatalf("Items 序 = %+v", ids)
	}
}

// TestLoadRootMissing 表缺席 / 根为空：不报错，缩放走内建兜底。
func TestLoadRootMissing(t *testing.T) {
	for _, c := range []*Catalog{LoadRoot(""), LoadRoot(t.TempDir()), nil} {
		if _, ok := c.Item("size_01"); ok || c.Len() != 0 {
			t.Fatalf("空目录不该有体型药")
		}
		if c.Scale(TypeLoli) != 0.75 || c.Scale(TypeMale) != 1 {
			t.Fatalf("内建缩放错：%v / %v", c.Scale(TypeLoli), c.Scale(TypeMale))
		}
	}
	c := LoadRoot("")
	if !c.MissingItems || !c.MissingBodies {
		t.Fatal("根为空该报缺席")
	}
}

// TestBodyRules 体型号与性别、小体格判定、新体型套装件。
func TestBodyRules(t *testing.T) {
	if NormalType(1) != TypeFemale || NormalType(0) != TypeMale {
		t.Fatal("常服体型按性别")
	}
	for _, tc := range []struct {
		bodyType int32
		sex      byte
		want     bool
	}{{TypeLoli, 1, true}, {TypeLoli, 0, false}, {TypeShota, 0, true}, {TypeShota, 1, false},
		{TypeFemale, 1, true}, {TypeMale, 0, true}, {0, 0, false}, {7, 0, false}} {
		if got := CompatibleWithSex(tc.bodyType, tc.sex); got != tc.want {
			t.Fatalf("CompatibleWithSex(%d,%d) = %v want %v", tc.bodyType, tc.sex, got, tc.want)
		}
	}
	if !Juvenile(TypeLoli) || !Juvenile(TypeShota) || Juvenile(TypeMale) {
		t.Fatal("小体格判定错")
	}
	if NewSuitConfig(TypeLoli) != "s_jianghu_1_g" || NewSuitConfig(TypeShota) != "s_jianghu_1_b" || NewSuitConfig(TypeMale) != "" {
		t.Fatal("新体型套装件错")
	}
}

// TestLoadRootRealTable 仓内真表（testdata 层）。
func TestLoadRootRealTable(t *testing.T) {
	root := "../../testdata"
	if _, err := os.Stat(filepath.Join(root, "b002.rep")); err != nil {
		t.Skip("testdata b002.rep 不在位")
	}
	c := LoadRoot(root)
	if c.MissingItems {
		t.Skip("体型药表不在 testdata 层里")
	}
	if c.Len() < 14 {
		t.Fatalf("真表体型药 %d 条，want >= 14", c.Len())
	}
	if item, ok := c.Item("size_01"); !ok || item.BodyType != TypeLoli || item.Add != 10 {
		t.Fatalf("size_01 = %+v", item)
	}
	if c.MissingBodies || c.Scale(TypeLoli) != 0.75 {
		t.Fatalf("缩放表：missing=%v scale=%v", c.MissingBodies, c.Scale(TypeLoli))
	}
}

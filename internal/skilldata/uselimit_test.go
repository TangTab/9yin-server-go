package skilldata

import (
	"os"
	"path/filepath"
	"testing"
)

func writeUseLimitRoot(t *testing.T, ini string) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "share", "skill")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "skill_use_limit.ini"), []byte(ini), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestLoadUseLimits(t *testing.T) {
	root := writeUseLimitRoot(t, "[1]\n"+
		"Comment=必须使用双剑\n"+
		"PackCategory=2\n"+
		"r=0,ItemType,105,==,\n"+
		"[2]\n"+
		"Comment=必须使用单刀或单剑\n"+
		"r=0,ItemType,101|102,==,\n"+
		"[3]\n"+
		"Comment=没有武器声明（逻辑状态类）\n"+
		"r=1,LogicState,240,!=,\n"+
		"[4]\n"+
		"Comment=非等值武器行\n"+
		"r=0,ItemType,105,>=,\n")
	catalog, err := LoadUseLimits(root)
	if err != nil {
		t.Fatalf("LoadUseLimits: %v", err)
	}
	if got := catalog.NeedWeapons("1"); len(got) != 1 || got[0] != 105 {
		t.Errorf("pack 1 NeedWeapons = %v, want [105]", got)
	}
	if got := catalog.NeedWeapons("2"); len(got) != 2 || got[0] != 101 || got[1] != 102 {
		t.Errorf("pack 2 NeedWeapons = %v, want [101 102]", got)
	}
	if got := catalog.NeedWeapons("3"); len(got) != 0 {
		t.Errorf("pack 3（非武器行）NeedWeapons = %v, want empty", got)
	}
	if got := catalog.NeedWeapons("4"); len(got) != 0 {
		t.Errorf("pack 4（非 == 行）NeedWeapons = %v, want empty", got)
	}
	if got := catalog.NeedWeapons("999"); len(got) != 0 {
		t.Errorf("未知 id NeedWeapons = %v, want empty", got)
	}
	if got := catalog.NeedWeapons(""); len(got) != 0 {
		t.Errorf("空 id NeedWeapons = %v, want empty", got)
	}
	var nilCatalog *UseLimitCatalog
	if got := nilCatalog.NeedWeapons("1"); got != nil {
		t.Errorf("nil catalog NeedWeapons = %v, want nil", got)
	}
}

func TestLoadUseLimitsMissing(t *testing.T) {
	if _, err := LoadUseLimits(t.TempDir()); err == nil {
		t.Fatal("缺表应返回错误（调用方降级）")
	}
}

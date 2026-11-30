package titledata

// 数据根装载单测：t.TempDir 夹具（类型表/名录/BOM/最长名）+ 仓库 testdata
// 的 b 层 rep 实读（title.ini 在 b002、裁剪 idres 在 b006）。

import (
	"os"
	"path/filepath"
	"testing"
)

// TestLoadRootFixture 夹具根：title.ini 类型 + idres 名录（BOM/最长名/
// 干扰行过滤）+ 表外 id 名称空。
func TestLoadRootFixture(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "share", "rule"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "text", "chineses"), 0o755); err != nil {
		t.Fatal(err)
	}
	titleIni := "[7]\nTitleType=3\n[1401]\nTitleType=1\n[注释节]\nTitleType=9\n"
	if err := os.WriteFile(filepath.Join(root, "share", "rule", "title.ini"), []byte(titleIni), 0o644); err != nil {
		t.Fatal(err)
	}
	// desc.idres 带 BOM；interface.idres 无 BOM；冲突取最长名；非匹配行过滤。
	desc := "\ufeffui_buffer_x=干扰行\nrole_title_7=农夫\n"
	iface := "role_title_1401=初入武林\nrole_title_1401=初入武林·新\n"
	if err := os.WriteFile(filepath.Join(root, "text", "chineses", "desc.idres"), []byte(desc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "text", "chineses", "interface.idres"), []byte(iface), 0o644); err != nil {
		t.Fatal(err)
	}

	c, err := LoadRoot(root)
	if err != nil {
		t.Fatalf("LoadRoot: %v", err)
	}
	if c.Len() != 2 {
		t.Fatalf("len = %d, want 2（类型表 ∪ 名录）", c.Len())
	}
	if got := c.TypeOf(7); got != 3 {
		t.Fatalf("7 type = %d, want 3", got)
	}
	if def, _ := c.Lookup(7); def.Name != "农夫" {
		t.Fatalf("7 name = %q (idres with BOM)", def.Name)
	}
	if def, _ := c.Lookup(1401); def.Name != "初入武林·新" {
		t.Fatalf("1401 name = %q, want longest", def.Name)
	}
	if got := c.TypeOf(8); got != 1 {
		t.Fatalf("off-table type = %d, want fallback 1", got)
	}
	if def, ok := c.Lookup(8); ok {
		t.Fatalf("off-table lookup ok=%v def=%+v, want !ok", ok, def)
	}
}

// TestLoadRootMissingSources 根下无任何源文件 → 报错（调用方按目录不可用
// 处理）。
func TestLoadRootMissingSources(t *testing.T) {
	if _, err := LoadRoot(t.TempDir()); err == nil {
		t.Fatal("LoadRoot on empty root should fail")
	}
	if _, err := LoadRoot(""); err == nil {
		t.Fatal("LoadRoot on empty path should fail")
	}
}

// TestLoadRootTestdataRep 仓库 testdata 的 b 层 rep 实读（regression：
// b002=title.ini、b006=裁剪 idres）。锚用真实表条目。
func TestLoadRootTestdataRep(t *testing.T) {
	c, err := LoadRoot(filepath.Join("..", "..", "testdata"))
	if err != nil {
		t.Fatalf("LoadRoot(testdata): %v（b 层 rep 缺称号源？）", err)
	}
	// title.ini 锚（真实表分布 {1,2,3,4,6}）。
	if got := c.TypeOf(1401); got != 1 {
		t.Fatalf("1401 type = %d, want 1", got)
	}
	if got := c.TypeOf(1); got != 2 {
		t.Fatalf("1 type = %d, want 2", got)
	}
	if got := c.TypeOf(1201); got != 3 {
		t.Fatalf("1201 type = %d, want 3", got)
	}
	// idres 名录锚（b006 裁剪件含这三条）。
	for id, want := range map[int32]string{1401: "初入武林", 1: "小沙弥", 1201: "搬石苦力"} {
		if def, ok := c.Lookup(id); !ok || def.Name != want {
			t.Fatalf("%d = %+v ok=%v, want name %q", id, def, ok, want)
		}
	}
}

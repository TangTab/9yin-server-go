package origindata

// 数据根装载单测：t.TempDir 夹具（origin.ini 主表 + 三张 prize 表方言）+
// 仓库 testdata 的 b 层 rep 实读（b002 的 share/task/origin 全表）。
// 锚语义对齐 server2 origin_prize_test。

import (
	"os"
	"path/filepath"
	"testing"
)

// TestLoadFixture 夹具根：origin.ini（GetConditions & 拆分/Type2/非数字节）
// + prize 表方言（空占位/多行 r/去重）。
func TestLoadFixture(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "share", "task", "origin")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"origin.ini": "[7]\nActiveConditions=1\nGetConditions=101&102\nType1=1\nType2=school_wulin_1\n" +
			"[注释节]\nGetConditions=1\n\n[8]\nGetConditions=103\n",
		"prize_item.ini":  "[7]\nr=tool_x,2\nr=,1\n\n[8]\nr=tool_y\n",
		"prize_title.ini": "[7]\nr=30021\nr=30021\n\n[8]\nr=1\n",
		"prize_prop.ini":  "[7]\nr=repute_jianghu,10\nr=Faculty,1000\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	c := Load(root)
	if c.Source() == "empty" {
		t.Fatal("fixture root should load")
	}
	if c.Len() != 2 {
		t.Fatalf("origins = %d, want 2（非数字节应跳过）", c.Len())
	}
	if o, ok := c.Lookup(7); !ok || o.Group != "school_wulin_1" || len(o.Get) != 2 || o.Get[0] != 101 || o.Get[1] != 102 {
		t.Fatalf("origin 7 = %+v ok=%v", o, ok)
	}
	items := c.PrizeItems(7)
	if len(items) != 1 || items[0].ConfigID != "tool_x" || items[0].Amount != 2 {
		t.Fatalf("7 items = %+v（空占位应丢弃）", items)
	}
	if items := c.PrizeItems(8); len(items) != 1 || items[0].Amount != 1 {
		t.Fatalf("8 items = %+v（缺数量=1）", items)
	}
	if titles := c.PrizeTitles(7); len(titles) != 1 || titles[0] != 30021 {
		t.Fatalf("7 titles = %v（重复应去重）", titles)
	}
	props := c.PrizeProps(7)
	if len(props) != 2 || props[0].Name != "repute_jianghu" || props[0].Value != 10 {
		t.Fatalf("7 props = %+v", props)
	}
}

// TestLoadEmpty 空根安全降级：空面目录、source=empty。
func TestLoadEmpty(t *testing.T) {
	c := Load("")
	if c.Source() != "empty" || c.Len() != 0 || len(c.IDs()) != 0 {
		t.Fatalf("empty load = %+v", c)
	}
	if _, ok := c.Lookup(1401); ok {
		t.Fatal("empty catalog should not resolve")
	}
	var nilc *Catalog
	if nilc.Len() != 0 || nilc.Source() != "nil" || nilc.PrizeTitles(1) != nil {
		t.Fatal("nil catalog should be query-safe")
	}
}

// TestLoadTestdataRep 仓库 testdata 的 b002 实读（regression：服务端
// share/task/origin 全表）。锚＝server2 origin_prize_test 同款。
func TestLoadTestdataRep(t *testing.T) {
	c := Load(filepath.Join("..", "..", "testdata"))
	if c.Source() == "empty" {
		t.Fatal("testdata b-rep origin sources missing（b002 打包漂移？）")
	}
	if c.Len() != 1197 {
		t.Fatalf("origins = %d, want 1197", c.Len())
	}
	if o, ok := c.Lookup(1401); !ok {
		t.Fatal("origin 1401 missing")
	} else {
		if len(o.Get) == 0 || o.Get[0] != 19499 {
			t.Fatalf("1401 get conds = %v, want [19499]", o.Get)
		}
		if o.Group != "school_wulin_1" {
			t.Fatalf("1401 group = %q", o.Group)
		}
	}
	items := c.PrizeItems(1401)
	if len(items) != 1 || items[0].ConfigID != "wumenpai01" || items[0].Amount != 1 {
		t.Fatalf("1401 items = %+v, want wumenpai01 x1", items)
	}
	if titles := c.PrizeTitles(1401); len(titles) != 1 || titles[0] != 1401 {
		t.Fatalf("1401 titles = %v, want [1401]", titles)
	}
	anyRepute := false
	for _, id := range c.IDs() {
		for _, p := range c.PrizeProps(id) {
			if p.Name == "repute_jianghu" {
				anyRepute = true
			}
		}
	}
	if !anyRepute {
		t.Fatal("prize_prop table has no repute_* entry（表解析漂移）")
	}
}

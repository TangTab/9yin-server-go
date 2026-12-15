package itemdata

// has_test.go Catalog.Has 的契约：与 Lookup 同口径（在册 ⇔ 取得到），且只查
// 索引——不回读文件、不进行缓存。病灶是装备兜底池拿 Lookup 做批量存在性
// 过滤（fssoloworld loot.go equipLootPoolOf）：工作集超过行缓存上限后每件
// 都是一次整档重读，部署树首杀卡死 18s。这里把「批量查在不在 = 零回读」
// 钉死，免得哪天又改回 Lookup。

import (
	"path/filepath"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

// TestHasMatchesLookup 两种来源下 Has 与 Lookup 同口径：在册的都查得到，
// 不在册的（空串 / 表头行 / 不存在的号 / 大小写不同的号）都查不到。
func TestHasMatchesLookup(t *testing.T) {
	catalog, err := LoadXML(fixtureProduct(t))
	if err != nil {
		t.Fatal(err)
	}
	present := []string{"yaopin_01", "dup_item", "inner_cloth", "no_view", "no_pack", "book_01"}
	absent := []string{"", "-1", "0", "yaopin_02", "YAOPIN_01", "x_1"}
	for _, id := range present {
		if !catalog.Has(id) {
			t.Errorf("XML 来源 %q 在册却 Has=false", id)
		}
		if _, ok := catalog.Lookup(id); !ok {
			t.Errorf("XML 来源 %q 在册却 Lookup 不到", id)
		}
	}
	for _, id := range absent {
		if catalog.Has(id) {
			t.Errorf("XML 来源 %q 不在册却 Has=true", id)
		}
		if _, ok := catalog.Lookup(id); ok {
			t.Errorf("XML 来源 %q 不在册却 Lookup 得到", id)
		}
	}

	dir := t.TempDir()
	writeProduct(t, dir, "tool_item.ini", "[x_1]\nItemType=5\nViewID=4\nscript=Equipment\nName=任务装备\n")
	iniCatalog, err := LoadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"x_1"} {
		if !iniCatalog.Has(id) {
			t.Errorf("ini 来源 %q 在册却 Has=false", id)
		}
	}
	for _, id := range []string{"", "X_1", "x_2"} {
		if iniCatalog.Has(id) {
			t.Errorf("ini 来源 %q 不在册却 Has=true", id)
		}
	}

	var nilCatalog *Catalog
	if nilCatalog.Has("x") {
		t.Error("nil 目录 Has 应为 false")
	}
}

// TestHasLeavesRowCacheUntouched Has 只查索引：全量反复查，行缓存一条不涨、
// 热行不被冲掉；对照 Lookup 会进缓存，证明断言不是空转。
func TestHasLeavesRowCacheUntouched(t *testing.T) {
	catalog, err := LoadXML(fixtureProduct(t))
	if err != nil {
		t.Fatal(err)
	}
	cache := &catalog.xml.cache
	if _, ok := catalog.Lookup("yaopin_01"); !ok {
		t.Fatal("yaopin_01 应可取")
	}
	before := len(cache.items)
	for round := 0; round < 3; round++ {
		for id := range catalog.xml.index {
			if !catalog.Has(id) {
				t.Fatalf("索引在册的 %q Has=false", id)
			}
		}
	}
	if got := len(cache.items); got != before {
		t.Fatalf("Has 走进了行缓存：%d → %d 条", before, got)
	}
	if _, _, ok := cache.get("yaopin_01"); !ok {
		t.Fatal("Has 冲掉了热行 yaopin_01")
	}
	if _, ok := catalog.Lookup("book_01"); !ok {
		t.Fatal("book_01 应可取")
	}
	if got := len(cache.items); got != before+1 {
		t.Fatalf("对照失效：Lookup 后缓存应 %d 条，得到 %d", before+1, got)
	}
}

// TestRepositoryProductHasCoversEveryRow 实档抽检（仓库产物，缺席跳过）：
// 流式扫全部模板档，每一行都 Has=true、去重后行数 = 索引条目数；全量 Has
// 之后行缓存仍是空的（零回读）。
func TestRepositoryProductHasCoversEveryRow(t *testing.T) {
	dir := filepath.Join("..", "..", "testdata", "ini", "Item")
	if info, err := res.Stat(filepath.Join(dir, filePathConfig)); err != nil || info.IsDir() {
		t.Skipf("仓库产物缺席（go run ./tools/datagen item 构建）: %v", err)
	}
	catalog, err := LoadXML(dir)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, file := range catalog.xml.files {
		catalog.EachByType(file.typ, func(def *Definition) {
			if !catalog.Has(def.ID()) {
				t.Errorf("模板行 %q 不在索引里", def.ID())
			}
			seen[def.ID()] = true
		})
	}
	if len(seen) != catalog.Count() {
		t.Errorf("流式扫到 %d 个号，索引 %d 条", len(seen), catalog.Count())
	}
	for id := range catalog.xml.index {
		if !seen[id] && catalog.Has(id) {
			t.Errorf("索引里的 %q 没被流式扫到", id)
		}
	}
	if n := len(catalog.xml.cache.items); n != 0 {
		t.Errorf("Has / EachByType 不应进行缓存，得到 %d 条", n)
	}
}

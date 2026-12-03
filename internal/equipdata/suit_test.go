package equipdata

// suit_test.go 整套服装（身份装 Suit / 时装 FashionCoat）的部位外观包解析：ArtPack→Cloth、
// HatArtPack / PlantsArtPack / ShoesArtPack 各部位，-1 哨兵与 0 当没有。

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSuitParts(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"share/item/equipment.ini": "" +
			"[shaolin01]\nEquipType=Suit\nItemType=180\nArtPack=5001\nHatArtPack=-1\nPlantsArtPack=5002\nShoesArtPack=-1\n" +
			"[festival_cloth_b01]\nEquipType=FashionCoat\nItemType=141\nArtPack=5001\nPlantsArtPack=-1\nShoesArtPack=-1\n" +
			"[cloth_b0001]\nEquipType=Cloth\nItemType=141\nArtPack=5001\n",
		"share/item/itemartstatic.ini": "" +
			"[-1]\nMaleModel=0\nFemaleModel=1\n" +
			"[5001]\nMaleModel=obj\\char\\b_suit\\b_cloth\nFemaleModel=obj\\char\\g_suit\\g_cloth\n" +
			"[5002]\nMaleModel=obj\\char\\b_suit\\b_pants\n",
	}
	for rel, text := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	c, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	// 套装：Cloth + Pants（帽 / 鞋的 -1 不算）。
	parts := c.SuitParts("shaolin01")
	if len(parts) != 2 || parts["Cloth"] != 5001 || parts["Pants"] != 5002 {
		t.Fatalf("套装部位=%v", parts)
	}
	looks, ok := c.SuitLooks("shaolin01", 1)
	if !ok || looks["Cloth"] != `obj\char\b_suit\b_cloth` || looks["Pants"] != `obj\char\b_suit\b_pants` {
		t.Fatalf("男装模型=%v %v", looks, ok)
	}
	// 女号：5002 没有女模型 → Look.Model 回落男模型（目录既有口径）。
	looks, _ = c.SuitLooks("shaolin01", 2)
	if len(looks) != 2 || looks["Cloth"] != `obj\char\g_suit\g_cloth` || looks["Pants"] != `obj\char\b_suit\b_pants` {
		t.Fatalf("女装模型=%v", looks)
	}
	// 时装外套：只有 Cloth；普通布衣也给 ArtPack 那一件（调用方按 EquipType 判）。
	if parts = c.SuitParts("festival_cloth_b01"); len(parts) != 1 || parts["Cloth"] != 5001 {
		t.Fatalf("时装外套部位=%v", parts)
	}
	if _, ok := c.SuitLooks("missing", 1); ok {
		t.Fatal("不存在的件应 ok=false")
	}
	if item, _ := c.Item("shaolin01"); item.HatArtPack != 0 || item.PlantsArtPack != 5002 {
		t.Fatalf("哨兵应归零：%+v", item)
	}
}

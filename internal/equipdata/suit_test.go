package equipdata

// suit_test.go 整套服装（身份装 Suit / 时装 FashionCoat）的部位外观包解析：ArtPack→Cloth、
// HatArtPack / PlantsArtPack / ShoesArtPack 各部位；这三列的 -1 / 0 / 缺列 / 正数按客户端试穿
// 逻辑分成「服装自带模型 / 保留身上的装备件 / 不渲染」三态（SuitParts 只给自带模型的部位，
// SuitHidden 给不渲染的部位）。

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestSuitParts(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"share/item/equipment.ini": "" +
			"[shaolin01]\nEquipType=Suit\nItemType=180\nArtPack=5001\nHatArtPack=-1\nPlantsArtPack=5002\nShoesArtPack=-1\n" +
			"[festival_cloth_b01]\nEquipType=FashionCoat\nItemType=141\nArtPack=5001\nPlantsArtPack=-1\nShoesArtPack=-1\n" +
			"[cloth_b0001]\nEquipType=Cloth\nItemType=141\nArtPack=5001\n" +
			// 时装外套天涯那类（真实树 138 件）：帽 / 鞋写 0＝保留身上原来的装备件，裤 -1＝不渲染。
			"[coat_keep]\nEquipType=FashionCoat\nItemType=141\nArtPack=5001\nHatArtPack=0\nPlantsArtPack=-1\nShoesArtPack=0\n" +
			// 三列都没写（真实树 6 件）：非整套，三个部位都保留装备件。
			"[coat_none]\nEquipType=FashionCoat\nItemType=141\nArtPack=5001\n" +
			// 整套写 0：同缺列，不渲染。
			"[suit_zero]\nEquipType=Suit\nItemType=180\nArtPack=5001\nHatArtPack=0\nPlantsArtPack=0\nShoesArtPack=0\n" +
			// ItemType 181（帮会套装那 5 件）：try_put_on 里它同 141，缺列＝保留装备件。
			"[suit_181]\nEquipType=Suit\nItemType=181\nArtPack=5001\n" +
			// 列 >0 但外观包不在表里：试穿里也是摘掉不挂 → 不渲染。
			"[coat_lostpack]\nEquipType=FashionCoat\nItemType=141\nArtPack=5001\nHatArtPack=7999\n",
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
	// -1 哨兵原样留着（SuitHidden 靠它判不渲染）。
	if item, _ := c.Item("shaolin01"); item.HatArtPack != -1 || item.PlantsArtPack != 5002 || item.ShoesArtPack != -1 {
		t.Fatalf("外观包列应带符号：%+v", item)
	}

	// 不渲染的部位（名字升序）。
	hiddenOf := func(configID string, sex int) []string {
		t.Helper()
		hidden, ok := c.SuitHidden(configID, sex)
		if !ok {
			t.Fatalf("%s 应在目录里", configID)
		}
		var names []string
		for name := range hidden {
			names = append(names, name)
		}
		slices.Sort(names)
		return names
	}
	for _, tc := range []struct {
		configID string
		sex      int
		want     []string
	}{
		{"shaolin01", 1, []string{"Hat", "Shoes"}},            // -1 不渲染；裤自带模型
		{"shaolin01", 2, []string{"Hat", "Shoes"}},            // 女号的裤回落男模型，算解析得出
		{"festival_cloth_b01", 1, []string{"Pants", "Shoes"}}, // 非整套：帽缺列＝保留装备件
		{"coat_keep", 1, []string{"Pants"}},                   // 0＝保留装备件（帽 / 鞋），-1＝不渲染（裤）
		{"coat_none", 1, nil},                                 // 全缺列：三个部位都保留装备件
		{"suit_zero", 1, []string{"Hat", "Pants", "Shoes"}},   // 整套的 0 同缺列：不渲染
		{"suit_181", 1, nil},                                  // 181 同 141：缺列＝保留装备件
		{"coat_lostpack", 1, []string{"Hat"}},                 // 外观包不在表里：不渲染
	} {
		if got := hiddenOf(tc.configID, tc.sex); !slices.Equal(got, tc.want) {
			t.Fatalf("%s sex=%d 不渲染部位=%v want %v", tc.configID, tc.sex, got, tc.want)
		}
	}
	if _, ok := c.SuitHidden("missing", 1); ok {
		t.Fatal("不存在的件应 ok=false")
	}
}

package itemdata

// propmodify_test.go 属性修改包取值：按列名取静态包列只看这一行引用到的包行
// （回归：曾扫整张包表，PropValue 取成随便哪一行的数）；PropModify 联查。

import (
	"testing"
)

func fixturePropModify(t *testing.T) *Catalog {
	t.Helper()
	dir := t.TempDir()
	writeProduct(t, dir, "path_config.xml", `<?xml version="1.0" encoding="utf-8"?>
<Object>
	<Property ID="1" Type="ItemUse" Path="ItemUse.xml"/>
</Object>
`)
	writeProduct(t, dir, "ItemUse.xml", `<?xml version="1.0" encoding="utf-8"?>
<Object>
	<Property ID="dan_xuelian" script="ToolItem" ItemType="8" Name="修为丹" FuncPack="101" PropModifyPack="3011"/>
	<Property ID="dan_yijin" script="ToolItem" ItemType="2006" Name="易筋丹" FuncPack="101" PropModifyPack="3010"/>
	<Property ID="dan_huiqi" script="ToolItem" ItemType="2009" Name="汇气丹" FuncPack="101" PropModifyPack="3255"/>
	<Property ID="dan_lost" script="ToolItem" ItemType="8" FuncPack="101" PropModifyPack="9999"/>
	<Property ID="dan_none" script="ToolItem" ItemType="8" FuncPack="101" PropName="RowLevel"/>
</Object>
`)
	writeProduct(t, dir, "item_func_static.xml", `<Object>
	<Property ID="-1" LuaScript="0" PrepareTime="2"/>
	<Property ID="0" LuaScript="6" PrepareTime="2"/>
	<Property ID="101" PrepareTime="0"/>
</Object>
`)
	writeProduct(t, dir, "item_prop_modify_static.xml", `<Object>
	<Property ID="-1" PropName="0" PropValue="2"/>
	<Property ID="0" PropName="6" PropValue="2"/>
	<Property ID="3010" PropName=" CurFillValue " PropValue="10000"/>
	<Property ID="3011" PropName="Faculty" PropValue="50000"/>
	<Property ID="3255" PropName="AddZhenQi" PropValue="60000"/>
</Object>
`)
	catalog, err := LoadXML(dir)
	if err != nil {
		t.Fatal(err)
	}
	if catalog.Source() != "xml:"+dir {
		t.Fatalf("应读构建产物: %s", catalog.Source())
	}
	return catalog
}

// ColumnOf 的静态包列只取这一行引用到的包行：三件丹各取各的 PropValue，重复调用
// 结果确定（扫全表时取到的是 map 迭代碰到的第一行）。
func TestColumnOfPropModifyUsesOwnRow(t *testing.T) {
	catalog := fixturePropModify(t)
	want := map[string]string{"dan_xuelian": "50000", "dan_yijin": "10000", "dan_huiqi": "60000"}
	names := map[string]string{"dan_xuelian": "Faculty", "dan_huiqi": "AddZhenQi"}
	for id, value := range want {
		def, ok := catalog.Definition(id)
		if !ok {
			t.Fatalf("%s 无模板行", id)
		}
		for i := 0; i < 32; i++ {
			got, ok := ColumnOf(def, "PropValue")
			if !ok || got != value {
				t.Fatalf("%s PropValue 第 %d 次 = %q ok=%v，要 %q", id, i, got, ok, value)
			}
		}
		if name, ok := names[id]; ok {
			if got, ok := ColumnOf(def, "PropName"); !ok || got != name {
				t.Fatalf("%s PropName = %q ok=%v，要 %q", id, got, ok, name)
			}
		}
		// 行属性优先于静态包列。
		if got, ok := ColumnOf(def, "FuncPack"); !ok || got != "101" {
			t.Fatalf("%s 行属性 FuncPack = %q ok=%v", id, got, ok)
		}
	}
	// 不带该包的行取不到包列；行属性里同名的列照旧行属性胜。
	none, _ := catalog.Definition("dan_none")
	if got, ok := ColumnOf(none, "PropValue"); ok {
		t.Fatalf("不带属性修改包的行不该取到 PropValue: %q", got)
	}
	if got, ok := ColumnOf(none, "PropName"); !ok || got != "RowLevel" {
		t.Fatalf("行属性 PropName 应胜出: %q ok=%v", got, ok)
	}
	if _, ok := ColumnOf(nil, "PropValue"); ok {
		t.Fatal("nil 定义不应取到列")
	}
}

func TestDefinitionPropModify(t *testing.T) {
	catalog := fixturePropModify(t)
	cases := []struct {
		id       string
		packID   int
		propName string
		value    int
	}{
		{"dan_xuelian", 3011, "Faculty", 50000},
		{"dan_yijin", 3010, "CurFillValue", 10000},
		{"dan_huiqi", 3255, "AddZhenQi", 60000},
	}
	for _, c := range cases {
		def, _ := catalog.Definition(c.id)
		pack, ok := def.PropModify()
		if !ok || pack.ID != c.packID || pack.PropName != c.propName || pack.PropValue != c.value {
			t.Errorf("%s PropModify = %+v ok=%v，要 %d/%s/%d", c.id, pack, ok, c.packID, c.propName, c.value)
		}
	}
	lost, _ := catalog.Definition("dan_lost")
	if pack, ok := lost.PropModify(); ok {
		t.Errorf("包表缺行的引用不应联查成功: %+v", pack)
	}
	none, _ := catalog.Definition("dan_none")
	if pack, ok := none.PropModify(); ok {
		t.Errorf("不带该包的行不应联查成功: %+v", pack)
	}
}

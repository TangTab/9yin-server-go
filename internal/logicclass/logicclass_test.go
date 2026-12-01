package logicclass

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// fixture 九阴形状的类树（族 → 叶子；player / npc 另两个根）。
const fixture = `<?xml version="1.0" encoding="utf-8"?>
<logicclass>
  <class id="player" type="TYPE_PLAYER" desc="角色"/>
  <class id="npc" type="TYPE_NPC" desc="NPC">
    <class id="FunctionNpc" desc="功能"/>
    <class id="AttackNpc" desc="战斗"/>
  </class>
  <class id="item" type="TYPE_ITEM" desc="物品">
    <class id="Equipment" desc="装备">
      <class id="Weapon" desc="武器"/>
      <class id="Treasure" desc="宝物"/>
    </class>
    <class id="Book" desc="书">
      <class id="SkillPage" desc="书页"/>
      <class id="NeiGongBook" desc="内功书"/>
    </class>
    <class id="CapitalItem" desc="钱"/>
    <class id="Material" desc="材料"/>
  </class>
</logicclass>`

func writeFixture(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), fileName)
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("写夹具: %v", err)
	}
	return path
}

func mustLoad(t *testing.T) *Tree {
	t.Helper()
	tree, err := Load(writeFixture(t))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return tree
}

func TestLoad(t *testing.T) {
	path := writeFixture(t)
	tree, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if tree.Len() != 13 {
		t.Fatalf("Len = %d，期望 13", tree.Len())
	}
	if got, want := tree.Roots(), []string{"player", "npc", "item"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Roots = %v，期望 %v", got, want)
	}
	root := tree.Class("item")
	if root == nil || root.Type != "TYPE_ITEM" || root.Desc != "物品" {
		t.Fatalf("Class(item) = %+v", root)
	}
	if tree.Class("Weapon").Parent.ID != "Equipment" || tree.Class("Equipment").Parent.ID != "item" {
		t.Fatalf("继承链错：Weapon → %s → %s", tree.Class("Weapon").Parent.ID, tree.Class("Equipment").Parent.ID)
	}
	if tree.Path() != path || tree.Source() != "logic_class:"+path {
		t.Fatalf("Path/Source = %q / %q", tree.Path(), tree.Source())
	}
	if _, err := Load(filepath.Join(t.TempDir(), "none.xml")); err == nil {
		t.Fatal("缺档应当报错")
	}
}

func TestQueries(t *testing.T) {
	tree := mustLoad(t)

	// 类名查找不分大小写（数据里 scene / Scene、CloneScene / cloneScene 并存）。
	for id, canonical := range map[string]string{"skillpage": "SkillPage", "NEIGONGBOOK": "NeiGongBook", "SkillPage": "SkillPage"} {
		if lc := tree.Class(id); lc == nil || lc.ID != canonical {
			t.Errorf("Class(%q) = %v，期望规范拼写 %s", id, lc, canonical)
		}
	}
	if tree.Class("nope") != nil || tree.Class("") != nil {
		t.Error("未登记 / 空名应为 nil")
	}
	cases := []struct {
		id, ancestor string
		want         bool
	}{
		{"SkillPage", "SkillPage", true},
		{"SkillPage", "Book", true},
		{"SkillPage", "item", true},
		{"SkillPage", "Equipment", false},
		{"SkillPage", "player", false},
		{"Nope", "item", false},
		{"", "item", false},
	}
	for _, c := range cases {
		if got := tree.IsA(c.id, c.ancestor); got != c.want {
			t.Errorf("IsA(%q, %q) = %v，期望 %v", c.id, c.ancestor, got, c.want)
		}
	}

	if got, want := tree.Chain("SkillPage"), []string{"SkillPage", "Book", "item"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Chain(SkillPage) = %v，期望 %v", got, want)
	}
	if tree.Chain("Nope") != nil {
		t.Errorf("Chain(未登记) = %v，期望 nil", tree.Chain("Nope"))
	}

	for _, tc := range []struct{ id, root, want string }{
		{"SkillPage", "item", "Book"},
		{"Book", "item", "Book"},
		{"item", "item", ""},
		{"Treasure", "item", "Equipment"},
		{"AttackNpc", "npc", "AttackNpc"},
		{"SkillPage", "npc", ""},
		{"Nope", "item", ""},
		{"SkillPage", "Nope", ""},
	} {
		if got := tree.Family(tc.id, tc.root); got != tc.want {
			t.Errorf("Family(%q, %q) = %q，期望 %q", tc.id, tc.root, got, tc.want)
		}
	}

	if got, want := tree.Classes("item"), []string{"item", "Equipment", "Weapon", "Treasure", "Book", "SkillPage", "NeiGongBook", "CapitalItem", "Material"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Classes(item) = %v，期望 %v", got, want)
	}
	if tree.Classes("Nope") != nil {
		t.Errorf("Classes(未登记) = %v，期望 nil", tree.Classes("Nope"))
	}
}

// 零值 Tree 上全部取值面可调（调用方不必先判空）。
func TestNilTree(t *testing.T) {
	var tree *Tree
	if tree.Len() != 0 || tree.Path() != "" || tree.Source() != "" || tree.Roots() != nil {
		t.Fatal("零值 Tree 的诊断面应为空")
	}
	if tree.Has("item") || tree.Class("item") != nil || tree.IsA("item", "item") ||
		tree.Chain("item") != nil || tree.Family("item", "item") != "" || tree.Classes("item") != nil {
		t.Fatal("零值 Tree 的查询面应全为空")
	}
}

func TestRegistry(t *testing.T) {
	tree := mustLoad(t)
	reg := NewRegistry[func() string](tree)

	if err := reg.On("Nope", nil); !errors.Is(err, ErrNotRegistered) {
		t.Fatalf("On(未登记) 应报 ErrNotRegistered，得 %v", err)
	}
	must := func(class string, h func() string) {
		t.Helper()
		if err := reg.On(class, h); err != nil {
			t.Fatalf("On(%s): %v", class, err)
		}
	}
	// 族上挂一次全族生效；叶子自己的处理更近；根上是缺省。
	must("item", func() string { return "default" })
	must("Book", func() string { return "learn" })
	must("NeiGongBook", func() string { return "neigong" })
	must("Material", func() string { return "material" })

	for _, tc := range []struct{ class, want, matched string }{
		{"SkillPage", "learn", "Book"},
		{"NeiGongBook", "neigong", "NeiGongBook"},
		{"Material", "material", "Material"},
		{"Treasure", "default", "item"},
		{"Nope", "", ""},
	} {
		h, matched, ok := reg.Resolve(tc.class)
		if tc.want == "" {
			if ok {
				t.Errorf("Resolve(%q) 不该命中，得 %q", tc.class, matched)
			}
			continue
		}
		if !ok || h() != tc.want || matched != tc.matched {
			t.Errorf("Resolve(%q) = (命中 %q, %v)，期望 (%q, true)", tc.class, matched, ok, tc.matched)
		}
	}

	// 后挂覆盖先挂。
	must("Book", func() string { return "learn2" })
	if h, matched, _ := reg.Resolve("SkillPage"); h() != "learn2" || matched != "Book" {
		t.Fatalf("后挂应覆盖：得 (%s, %q)", h(), matched)
	}
	if got := len(reg.Classes()); got != 4 {
		t.Fatalf("Classes = %d 个，期望 4", got)
	}
}

func TestResolveExplicitOverride(t *testing.T) {
	t.Setenv("NINEYIN_DATA_ROOT", "")
	reset()
	defer reset()

	// 缺档：负面缓存，nil；缺档不算解析错误。
	t.Setenv("NINEYIN_LOGIC_CLASS", filepath.Join(t.TempDir(), "none.xml"))
	if tree := Resolve(); tree != nil {
		t.Fatalf("缺档应为 nil，得 %s", tree.Source())
	}
	if err := ResolveError(); err != nil {
		t.Fatalf("缺档时 ResolveError 应为 nil，得 %v", err)
	}

	// 有档但解不动：nil + ResolveError 带路径（宿主据此记日志）。
	broken := filepath.Join(t.TempDir(), "broken.xml")
	if err := os.WriteFile(broken, []byte("<logicclass><class id=\"a\"></logicclass>"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NINEYIN_LOGIC_CLASS", broken)
	if tree := Resolve(); tree != nil {
		t.Fatalf("坏档应为 nil，得 %s", tree.Source())
	}
	if err := ResolveError(); err == nil || !strings.Contains(err.Error(), "broken.xml") {
		t.Fatalf("坏档 ResolveError 应带路径，得 %v", err)
	}

	// 显式覆盖指向夹具。
	t.Setenv("NINEYIN_LOGIC_CLASS", writeFixture(t))
	if tree := Resolve(); tree == nil || tree.Len() != 13 {
		t.Fatalf("显式覆盖应装载夹具，得 %v", tree)
	}
}

func TestResolveDataRoot(t *testing.T) {
	t.Setenv("NINEYIN_LOGIC_CLASS", "")
	reset()
	defer reset()

	// NINEYIN_DATA_ROOT 下的类树优先于仓内 testdata 回落（回落档是否存在取决于
	// 仓内状态，这里只断言优先级与缓存）。
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, fileName), []byte(fixture), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NINEYIN_DATA_ROOT", root)
	tree := Resolve()
	if tree == nil || tree.Path() != filepath.Join(root, fileName) {
		t.Fatalf("应从 NINEYIN_DATA_ROOT 装载，得 %v", tree)
	}
	// 同键重复解析走缓存（同一实例）。
	if again := Resolve(); again != tree {
		t.Fatal("同键应命中缓存")
	}
}

package modifypack

import "testing"

func TestDefaultSet(t *testing.T) {
	prev := Default()
	t.Cleanup(func() { SetDefault(prev) })
	SetDefault(nil)
	if Default() != nil {
		t.Fatal("撤销后 Default() 应为 nil")
	}
	// nil 上取包安全：返回 false。
	set := Default()
	if _, ok := set.Prop("1"); ok {
		t.Error("nil 包集取包应返回 false")
	}
	if set.Count(Prop) != 0 {
		t.Error("nil 包集计数应为 0")
	}
	root := writeTree(t, map[string]string{
		"share/modifypack/proppack.ini": "[1]\nr=,MaxHPAdd,40,0\n",
	})
	loaded, err := Load(root, Prop)
	if err != nil {
		t.Fatal(err)
	}
	SetDefault(loaded)
	if Default() != loaded {
		t.Error("Default() 应返回登记的同一份包集")
	}
	if p, ok := Default().Prop("1"); !ok || len(p.Rows) != 1 || p.Rows[0].Value != 40 {
		t.Errorf("缺省包集取包 1 = %v,%t", p, ok)
	}
}

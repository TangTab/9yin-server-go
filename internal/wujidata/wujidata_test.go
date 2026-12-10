package wujidata

import (
	"os"
	"testing"
)

const synthInfo = "// 类型 → 栏\r\n[wuji_wear_type]\r\n1=1\r\n2=1\r\n3=2\r\n4=3\r\n\r\n" +
	"// 学习\r\n[wuji_learn]\r\n1=wj_combo_x,1,0,0\r\n100=wj_z_q,3,0,5\r\n622=fwz_a,4,0,0\r\n\r\n" +
	"[wuji_default_learn]\r\nversion=5\r\nLearn=1,2,3\r\n"

const synthConfig = "[wuji_info]\nResetCost=100000\nResetWuJi=30000\nResetSlot=100000\nResetSingle=5000\n" +
	"[wujibox_need]\n1=0\n7=1\n8=2\n"

const synthActivate = "[wuji_action]\n622=1,3928,WJ_a\n[wuji_group]\n1=622\n" +
	"[wuji_replace_skill]\n100=CS_a,113949,wuji_CS_a,113949,wuji_CS_a_hide\n1=CS_x,113932,wuji_CS_x\n"

func TestParse(t *testing.T) {
	c := Parse([]byte(synthInfo), []byte(synthConfig), []byte(synthActivate))
	if c.Len() != 3 {
		t.Fatalf("武技条数 = %d, want 3", c.Len())
	}
	one, _ := c.Def(1)
	if one.Kind != KindCombo || one.Bar != BarCombo || one.Name != "wj_combo_x" || len(one.Replaces) != 1 ||
		one.Replaces[0] != (Replace{Skill: "CS_x", Cond: 113932, Variant: "wuji_CS_x"}) {
		t.Fatalf("武技 1 = %+v", one)
	}
	enh, _ := c.Def(100)
	if enh.Kind != KindEnhance || enh.Bar != BarEnhance || enh.Group != 5 || len(enh.Replaces) != 2 ||
		enh.Replaces[1] != (Replace{Skill: "CS_a", Cond: 113949, Variant: "wuji_CS_a_hide"}) {
		t.Fatalf("武技 100 = %+v（一条替换技能换出两个变体）", enh)
	}
	fx, _ := c.Def(622)
	if fx.Kind != KindEffect || fx.Bar != BarEffect || fx.ActGroup != 1 {
		t.Fatalf("武技 622 = %+v", fx)
	}
	if got := c.DefaultLearned(); len(got) != 3 || got[2] != 3 {
		t.Fatalf("默认学会 = %v, want [1 2 3]", got)
	}
	if c.SlotNeed(1) != 0 || c.SlotNeed(7) != 1 || c.SlotNeed(8) != 2 || c.SlotNeed(9) != 0 {
		t.Fatalf("格价 1/7/8/9 = %d/%d/%d/%d", c.SlotNeed(1), c.SlotNeed(7), c.SlotNeed(8), c.SlotNeed(9))
	}
	if bar, slots, single := c.Cost(); bar != 30000 || slots != 100000 || single != 5000 {
		t.Fatalf("收费 = %d/%d/%d", bar, slots, single)
	}
	if id, ok := c.WuJiOfVariant("WUJI_CS_A_HIDE"); !ok || id != 100 {
		t.Fatalf("变体 → 武技 = %d %v, want 100", id, ok)
	}
	if _, ok := c.WuJiOfVariant("CS_a"); ok {
		t.Fatal("被替换的本体技能不该当成变体")
	}
	if _, ok := c.Def(999); ok {
		t.Fatal("没有的武技不该取到")
	}
	// 位图行数按最大号（622）算：0 行到 19 行共 20 行；激活分组的成员升序。
	if c.BitmapRows() != 20 {
		t.Fatalf("位图行数 = %d, want 20", c.BitmapRows())
	}
	if members := c.ActGroupMembers(1); len(members) != 1 || members[0] != 622 {
		t.Fatalf("激活分组 1 = %v, want [622]", members)
	}
	if members := c.ActGroupMembers(99); len(members) != 0 {
		t.Fatalf("没有的分组 = %v", members)
	}
	var nilCatalog *Catalog
	if nilCatalog.Len() != 0 || nilCatalog.BitmapRows() != 0 || nilCatalog.ActGroupMembers(1) != nil {
		t.Fatal("nil 目录条数 / 位图行数应为 0，分组成员应为空")
	}
	if _, ok := nilCatalog.Def(1); ok {
		t.Fatal("nil 目录取武技应回 false")
	}
}

func TestCacheAndOverride(t *testing.T) {
	ResetCache()
	defer ResetCache()
	if c := Cached(t.TempDir()); c.Len() != 0 {
		t.Fatalf("缺档目录应为空: %d 条", c.Len())
	}
	Override(Parse([]byte(synthInfo), nil, nil))
	if c := Cached("whatever"); c.Len() != 3 {
		t.Fatalf("Override 应优先: %d 条", c.Len())
	}
}

// 真档（WUJI_TEST_ROOT＝带 share/skill/jingmai 的数据根）：条数、格价、收费、
// 一条换出两个变体的替换、默认学会的条数。
func TestRealRoot(t *testing.T) {
	root := os.Getenv("WUJI_TEST_ROOT")
	if root == "" {
		t.Skip("set WUJI_TEST_ROOT to run against the real data root")
	}
	c := LoadRoot(root)
	if c.Len() != 322 {
		t.Fatalf("武技条数 = %d, want 322", c.Len())
	}
	if len(c.DefaultLearned()) != 39 {
		t.Fatalf("默认学会 = %d 条, want 39", len(c.DefaultLearned()))
	}
	if c.SlotNeed(6) != 0 || c.SlotNeed(7) != 1 || c.SlotNeed(32) != 2 || c.SlotNeed(33) != 4 || c.SlotNeed(64) != 8 {
		t.Fatalf("格价 = %d/%d/%d/%d/%d", c.SlotNeed(6), c.SlotNeed(7), c.SlotNeed(32), c.SlotNeed(33), c.SlotNeed(64))
	}
	// 栏 2 的格数要盖住整张格价表（64 档）：少一格就是最后一档永远开不到。
	if BarSlots[1] != 8 || BarSlots[2] != 64 || c.SlotNeed(BarSlots[2]) == 0 || c.SlotNeed(BarSlots[2]+1) != 0 {
		t.Fatalf("栏格数 = %v（末格价 %d、再下一格价 %d）", BarSlots, c.SlotNeed(BarSlots[2]), c.SlotNeed(BarSlots[2]+1))
	}
	if bar, slots, single := c.Cost(); bar != 30000 || slots != 100000 || single != 5000 {
		t.Fatalf("收费 = %d/%d/%d", bar, slots, single)
	}
	d, ok := c.Def(102)
	if !ok || d.Kind != KindEnhance || d.Bar != BarEnhance || len(d.Replaces) != 2 {
		t.Fatalf("武技 102 = %+v %v", d, ok)
	}
	if id, ok := c.WuJiOfVariant("wuji_CS_gb_lhz08_hide"); !ok || id != 102 {
		t.Fatalf("变体 → 武技 = %d %v, want 102", id, ok)
	}
	// 最大号 2022：位图 0..63 共 64 行；激活分组 46 是 2003 / 2020 两个。
	if c.BitmapRows() != 64 {
		t.Fatalf("位图行数 = %d, want 64", c.BitmapRows())
	}
	if members := c.ActGroupMembers(46); len(members) != 2 || members[0] != 2003 || members[1] != 2020 {
		t.Fatalf("激活分组 46 = %v, want [2003 2020]", members)
	}
}

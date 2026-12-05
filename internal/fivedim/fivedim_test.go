package fivedim

// fivedim_test.go 五维模型单测（夹具经脉档目录）。真实 share 树的对拍在
// realdata_test.go。

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/attrdef"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// fixtureFiles 夹具：经脉 1 有 1、2 两级（2 级挂两个包，含一条倍率行），经脉 2
// 有 1 级，经脉 3 引用了不存在的包；另有一个节名不是数字的节与一个重复节。
// 经脉 1 的 1 级档带经脉 buff 位（真实树 416 档的形态：BufferID/BufferLevel），
// 3 级档是逆脉顶档形态（带 BufferCondition、缺 BufferLevel 键——真实树
// [123216] 同款）。
func fixtureFiles() map[string]string {
	return map[string]string{
		"share/skill/jingmai/jingmai_varprop.ini": "[101001]\nLevel=1\n@PropModifyPackRec=101\nBufferID=buf_jm_test\nBufferLevel=1\n" +
			"[101002]\nLevel=2\n@PropModifyPackRec=102,103\n[102001]\nLevel=1\n@PropModifyPackRec=201\n" +
			"[101003]\nLevel=3\nBufferID=buff_ni_test\nBufferCondition=202468\n" +
			"[103001]\nLevel=1\n@PropModifyPackRec=999\n[abc]\nLevel=1\n[101002]\nLevel=9\n",
		"share/modifypack/proppack.ini": "[101]\nr=,MaxHPAdd,10,0\nr=,StaAdd,2,0\n" +
			"[102]\nr=,MaxHPAdd,20,0\n[103]\nr=,StrAdd,3,0\nr=,StrMul,5,1\n" +
			"[201]\nr=,DexAdd,4,0\n",
	}
}

func loadFixture(t *testing.T) *Catalog {
	t.Helper()
	cat, err := Load(writeTree(t, fixtureFiles()))
	if err != nil {
		t.Fatalf("装载夹具目录: %v", err)
	}
	return cat
}

// fakeSource 测试用经脉分量来源。
type fakeSource struct {
	values Values
	stat   JingMaiStat
	calls  int
}

func (f *fakeSource) Five(*rolestate.RoleState) (Values, JingMaiStat) {
	f.calls++
	return f.values, f.stat
}

// withIsolates 撤销并恢复进程级登记（来源 / 缺省目录），用例里改了登记也不
// 留给后面的用例。
func withIsolates(t *testing.T, src MeridianSource, cat *Catalog) {
	t.Helper()
	oldSrc, oldCat := Meridian(), Default()
	SetMeridian(src)
	SetDefault(cat)
	t.Cleanup(func() {
		SetMeridian(oldSrc)
		SetDefault(oldCat)
	})
}

func TestCatalogLoad(t *testing.T) {
	cat := loadFixture(t)
	if cat.Count() != 5 || cat.Levels != 5 {
		t.Fatalf("档数 = %d / %d，要 5（重复节与节名非数字的节不收）", cat.Count(), cat.Levels)
	}
	if cat.MissingPacks != 1 {
		t.Fatalf("缺包引用 = %d，要 1", cat.MissingPacks)
	}
	if cat.Source == "" {
		t.Fatal("Source 空")
	}
	lv, ok := cat.LevelOf(1, 2)
	if !ok || lv.VarPropNo != 101002 || lv.Level != 2 {
		t.Fatalf("LevelOf(1,2) = %+v %v", lv, ok)
	}
	if len(lv.PackIDs) != 2 || lv.PackIDs[0] != "102" || lv.PackIDs[1] != "103" || len(lv.Rows) != 3 {
		t.Fatalf("2 级档 = 包 %v、行 %d", lv.PackIDs, len(lv.Rows))
	}
	// 等级 ≤ 0 按 1 级。
	if low, ok := cat.LevelOf(1, 0); !ok || low.VarPropNo != 101001 {
		t.Fatalf("LevelOf(1,0) = %+v %v，要 101001", low, ok)
	}
	if _, ok := cat.LevelOf(9, 1); ok {
		t.Fatal("LevelOf(9,1) 不该有档")
	}
	// 引用了缺包的档：档在、行空。
	if miss, ok := cat.RowOf(103001); !ok || len(miss.Rows) != 0 {
		t.Fatalf("103001 = %+v %v", miss, ok)
	}
	seen := 0
	cat.Each(func(no int32, level *Level) bool {
		if no != level.VarPropNo {
			t.Errorf("Each 的键 %d ≠ 档号 %d", no, level.VarPropNo)
		}
		seen++
		return true
	})
	if seen != 5 {
		t.Fatalf("Each 走了 %d 档", seen)
	}
	if VarPropNoOf(5, 180) != 105180 || VarPropNoOf(50, 1) != 150001 {
		t.Fatalf("VarPropNoOf = %d / %d", VarPropNoOf(5, 180), VarPropNoOf(50, 1))
	}
}

func TestCatalogNilAndMissing(t *testing.T) {
	var nilCat *Catalog
	if _, ok := nilCat.LevelOf(1, 1); ok || nilCat.Count() != 0 {
		t.Fatal("nil 目录不该有档")
	}
	nilCat.Each(func(int32, *Level) bool { t.Fatal("nil 目录 Each 不该进来"); return false })
	if _, err := Load(t.TempDir()); err == nil {
		t.Fatal("没有 jingmai_varprop.ini 该报错")
	}
	if Default() == nil { // 未登记就是 nil（SetDefault(nil) 同）
		t.Log("Default 未登记")
	}
}

func TestSlotOfDim(t *testing.T) {
	// 每维三种槽：加成位 XAdd、基础位 X、倍率位 XMul。
	names := [DimCount][3]string{
		{"StrAdd", "Str", "StrMul"}, {"IngAdd", "Ing", "IngMul"}, {"DexAdd", "Dex", "DexMul"},
		{"SpiAdd", "Spi", "SpiMul"}, {"StaAdd", "Sta", "StaMul"},
	}
	for d, set := range names {
		for i, name := range set {
			ref, ok := attrdef.Resolve(name)
			if !ok {
				t.Fatalf("协议表里没有 %s", name)
			}
			dim, base, add, mul := SlotOfDim(ref.Def.Slot)
			if dim != Dim(d) || base != (i == 1) || add != (i == 0) || mul != (i == 2) {
				t.Errorf("SlotOfDim(%s) = %v base=%v add=%v mul=%v", name, dim, base, add, mul)
			}
		}
	}
	// 不在五维上的属性：全 false。
	for _, name := range []string{"MaxHPAdd", "MaxParryAdd", "PhyPowerAdd"} {
		if ref, ok := attrdef.Resolve(name); ok {
			if dim, base, add, mul := SlotOfDim(ref.Def.Slot); dim != 0 || base || add || mul {
				t.Errorf("SlotOfDim(%s) = %v %v %v %v，要全 false", name, dim, base, add, mul)
			}
		}
	}
}

func TestComputeFourSources(t *testing.T) {
	src := &fakeSource{values: Values{15, 18, 17, 14, 4}, stat: JingMaiStat{Applied: 16}}
	withIsolates(t, src, nil)
	st := &rolestate.RoleState{Str: 3, Ing: 3, Dex: 3, Spi: 3, Sta: 3}
	book := &rolestate.NeiGongBook{ConfigID: "ng_jh_001", Level: 1, StrAdd: 2, StaAdd: 3, DexAdd: 2, IngAdd: 2, SpiAdd: 2}
	b := Compute(st, book)
	if src.calls != 1 {
		t.Fatalf("经脉来源被调 %d 次", src.calls)
	}
	// 序＝Str / Ing / Dex / Spi / Sta。
	want := map[Source]Values{
		Base:    {3, 3, 3, 3, 3},
		Equip:   {},
		NeiGong: {2, 2, 2, 2, 3},
		JingMai: {15, 18, 17, 14, 4},
	}
	for source, w := range want {
		if got := b.Of(source); got != w {
			t.Errorf("%s = %v，要 %v", source, got, w)
		}
	}
	if total := b.Total(); total != (Values{20, 23, 22, 19, 10}) {
		t.Errorf("Total = %v", total)
	}
	if add := b.Add(); add != (Values{17, 20, 19, 16, 7}) {
		t.Errorf("Add = %v", add)
	}
	if b.JingMaiStat.Applied != 16 {
		t.Errorf("JingMaiStat = %+v", b.JingMaiStat)
	}
	if b.Of(Source(9)) != (Values{}) {
		t.Error("越界来源该是零")
	}
	// 整数取值（四舍五入）。
	if v := b.Total(); v.Int32(Str) != 20 || b.Add().Int32(Sta) != 7 {
		t.Errorf("Int32 = %d / %d", v.Int32(Str), b.Add().Int32(Sta))
	}
}

func TestComputeEmpty(t *testing.T) {
	withIsolates(t, nil, nil)
	if b := Compute(nil, nil); b != (Breakdown{}) || b.Total() != (Values{}) {
		t.Fatalf("空存档 = %+v", b)
	}
	// 没有运行内功：内功分量 0，其余照算。
	b := Compute(&rolestate.RoleState{Str: 5}, nil)
	if b.Of(NeiGong) != (Values{}) || b.Total()[Str] != 5 || b.Add()[Str] != 0 {
		t.Fatalf("无书 = %v / %v", b.Of(NeiGong), b.Total())
	}
}

// TestComputeFallbackToDefaultCatalog 没登记经脉系统时按缺省档目录回退。
func TestComputeFallbackToDefaultCatalog(t *testing.T) {
	withIsolates(t, nil, loadFixture(t))
	st := &rolestate.RoleState{
		Str:          10,
		JingMai:      []rolestate.Meridian{{ConfigID: "jm_a", StaticData: 1, Level: 2}},
		JingMaiState: rolestate.JingMaiState{Active: []string{"jm_a"}},
	}
	b := Compute(st, nil)
	// 档 (1,2) = 包 102 + 103：MaxHPAdd 20、StrAdd 3、StrMul 5%（倍率位不计，计 Deferred）。
	if got := b.Of(JingMai); got != (Values{Str: 3}) {
		t.Errorf("经脉分量 = %v，要 Str 3", got)
	}
	if b.JingMaiStat != (JingMaiStat{Applied: 1, Deferred: 1}) {
		t.Errorf("JingMaiStat = %+v", b.JingMaiStat)
	}
	if b.Add() != (Values{Str: 3}) {
		t.Errorf("Add = %v", b.Add())
	}
}

// TestMeridianFiveOnlyActive 开通 ≠ 激活：只算已激活且已开通的经脉；珍宝记录
// 跟着经脉的激活状态走。
func TestMeridianFiveOnlyActive(t *testing.T) {
	cat := loadFixture(t)
	st := &rolestate.RoleState{
		JingMai: []rolestate.Meridian{
			{ConfigID: "jm_a", StaticData: 1, Level: 1},
			{ConfigID: "jm_b", StaticData: 2, Level: 1},
		},
		JingMaiState: rolestate.JingMaiState{
			Active: []string{"jm_a", "jm_ghost", "jm_a"},
			Tonics: []rolestate.TonicRecord{
				{JingMai: "jm_a", Prop: "StaAdd", Value: 4, Item: "qizhen_0101"},
				{JingMai: "jm_b", Prop: "StaAdd", Value: 9, Item: "qizhen_0201"},
				{JingMai: "jm_a", Prop: "MaxHPAdd", Value: 80, Item: "qizhen_0102"},
			},
		},
	}
	got, stat := MeridianFive(st, func(staticData, level int32) ([]modifypack.Row, bool) {
		lv, ok := cat.LevelOf(staticData, level)
		if !ok {
			return nil, false
		}
		return lv.Rows, true
	})
	// jm_a 1 级：StaAdd 2 ＋ 珍宝 StaAdd 4；jm_b 开通未激活不计；jm_ghost 激活未开通计 Missing。
	if got != (Values{Sta: 6}) {
		t.Errorf("五维 = %v，要 Sta 6", got)
	}
	if stat != (JingMaiStat{Applied: 1, Missing: 1}) {
		t.Errorf("stat = %+v", stat)
	}
	// 全部激活：jm_b 1 级 DexAdd 4 ＋ 珍宝 StaAdd 9。
	st.JingMaiState.Active = []string{"jm_a", "jm_b", "jm_ghost"}
	got, stat = MeridianFive(st, func(staticData, level int32) ([]modifypack.Row, bool) {
		lv, ok := cat.LevelOf(staticData, level)
		if !ok {
			return nil, false
		}
		return lv.Rows, true
	})
	if got != (Values{Dex: 4, Sta: 15}) {
		t.Errorf("五维 = %v，要 Dex 4 Sta 15", got)
	}
	if stat != (JingMaiStat{Applied: 2, Missing: 1}) {
		t.Errorf("stat = %+v", stat)
	}
	// 层超出目录：该层的属性行没有，珍宝照算。
	st.JingMai[0].Level = 9
	got, _ = MeridianFive(st, func(staticData, level int32) ([]modifypack.Row, bool) {
		lv, ok := cat.LevelOf(staticData, level)
		if !ok {
			return nil, false
		}
		return lv.Rows, true
	})
	if got != (Values{Dex: 4, Sta: 13}) {
		t.Errorf("五维 = %v，要 Dex 4 Sta 13", got)
	}
	// nil 状态 / nil 查表回调。
	if v, s := MeridianFive(nil, nil); v != (Values{}) || s != (JingMaiStat{}) {
		t.Errorf("nil 入参 = %v %+v", v, s)
	}
}

// TestMeridianFiveDeferred 非常量行（百分比 / 带条件 / 值表达式）落在五维槽
// 时不计，计 Deferred。
func TestMeridianFiveDeferred(t *testing.T) {
	rows := []modifypack.Row{
		{Prop: "StrAdd", Value: 1, Mode: modifypack.ModeAdd},
		{Prop: "IngAdd", Value: 2, Mode: modifypack.ModePercent},
		{Prop: "DexAdd", Value: 3, Mode: modifypack.ModeAdd, Cond: "10"},
		{Prop: "Spi", Value: 4, Mode: modifypack.ModeAdd},
		{Prop: "StaMul", Value: 0.1, Mode: modifypack.ModeAdd},
		{Prop: "MaxHPAdd", Value: 9, Mode: modifypack.ModePercent}, // 不在五维槽：不计 Deferred
	}
	st := &rolestate.RoleState{
		JingMai:      []rolestate.Meridian{{ConfigID: "jm_a", StaticData: 1, Level: 1}},
		JingMaiState: rolestate.JingMaiState{Active: []string{"jm_a"}},
	}
	got, stat := MeridianFive(st, func(int32, int32) ([]modifypack.Row, bool) { return rows, true })
	if got != (Values{Str: 1, Spi: 4}) {
		t.Errorf("五维 = %v，要 Str 1 Spi 4", got)
	}
	if stat != (JingMaiStat{Applied: 1, Deferred: 3}) {
		t.Errorf("stat = %+v", stat)
	}
	// PlainRow：mode 0、无条件、无值表达式。
	if !PlainRow(&rows[0]) || PlainRow(&rows[1]) || PlainRow(&rows[2]) {
		t.Error("PlainRow 判错")
	}
}

func TestSourceAndDimString(t *testing.T) {
	if Str.String() != "Str" || Sta.String() != "Sta" || Dim(9).String() != "Dim(9)" {
		t.Error("Dim.String")
	}
	if Base.String() != "base" || JingMai.String() != "jingmai" || Source(9).String() != "Source(9)" {
		t.Error("Source.String")
	}
	v := Values{1.5, 2, 0, 0, 0}
	if v.Int32(Str) != 2 || v.Int32(Ing) != 2 || v.String() == "" {
		t.Error("Values.Int32 / String")
	}
}

package jingmaidata

// formula_test.go 经脉公式目录：夹具解析（模板识别 / argv 取位 / 非经脉模板
// 不入）＋真实 share 树对拍（跷脉 / 隐脉 44 行系数）。

import (
	"os"
	"path/filepath"
	"testing"
)

// writeTree 夹具数据根。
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

func TestFormulaFixture(t *testing.T) {
	root := writeTree(t, map[string]string{
		"share/skill/jingmai/jingmai.ini":         "[jm_q]\nItemType=1003\nName=跷\nStaticData=13\nscript=JingMai\n",
		"share/skill/jingmai/jingmai_static.ini":  "[13]\nMinVarPropNo=113001\nMaxVarPropNo=113003\n",
		"share/skill/jingmai/jingmai_varprop.ini": "[113001]\nLevel=1\n@PropModifyPackRec=901\n[113002]\nLevel=2\n@PropModifyPackRec=902\n[113003]\nLevel=3\n@PropModifyPackRec=902\n",
		"share/modifypack/proppack.ini":           "[901]\nr=,MaxHPAdd,10,0\n[902]\nr=,MeleePowerAdd,77,2,\nr=,MaxHPAdd,10,0\n",
		"share/skill/formula.ini": "[1218]\nFormula=P1+((P2*P4)+(P3*P5))\nProp4=YinLevel\nProp5=TaijiLevel\n" +
			"[461]\nFormula=(P1+P2)*(P3*0.02+1)*3\nProp1=Str\n",
		"share/skill/damage_calculate.ini": "[77]\nComment=经脉阴ppo\nr=1218,PhyDamage,10,0.012,0.008,\n" +
			"[78]\nr=461,PhyDamage,1,2,3,\n[79]\nr=999,PhyDamage,1,2,3,\n",
	})
	c, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if !c.HasFormulas() {
		t.Fatal("公式表应装到")
	}
	by := c.MeridianFormulas("jm_q")
	if by == nil {
		t.Fatal("jm_q 应有公式")
	}
	// 1 层是平值包，没有公式行；2/3 层的 MeleePowerAdd 走 77。
	if _, ok := by[1]; ok {
		t.Fatal("1 层不应有公式")
	}
	for _, lv := range []int32{2, 3} {
		f, ok := by[lv]["MeleePowerAdd"]
		if !ok || f.ID != "77" || f.Template != 1218 || f.CampProp != PropYinLevel || f.TaijiProp != PropTaijiLevel {
			t.Fatalf("L%d MeleePowerAdd 公式异常: %+v %v", lv, f, ok)
		}
		if f.A != 10 || f.B != 0.012 || f.C != 0.008 || f.Comment != "经脉阴ppo" {
			t.Fatalf("argv 异常: %+v", f)
		}
		if _, ok := by[lv]["MaxHPAdd"]; ok {
			t.Fatal("平值行不应进公式表")
		}
	}
	if got := by[2]["MeleePowerAdd"].Eval(100, 50); got != 10+0.012*100+0.008*50 {
		t.Fatalf("Eval=%v", got)
	}
	if c.Stats.Formulas != 2 {
		t.Fatalf("Stats.Formulas=%d want 2", c.Stats.Formulas)
	}
}

func TestFormulaMissingTables(t *testing.T) {
	// 没有 formula.ini / damage_calculate.ini：降级，不建公式表。
	root := writeTree(t, map[string]string{
		"share/skill/jingmai/jingmai.ini":         "[jm_q]\nItemType=1003\nName=跷\nStaticData=13\nscript=JingMai\n",
		"share/skill/jingmai/jingmai_static.ini":  "[13]\nMinVarPropNo=113001\nMaxVarPropNo=113001\n",
		"share/skill/jingmai/jingmai_varprop.ini": "[113001]\nLevel=1\n@PropModifyPackRec=901\n",
		"share/modifypack/proppack.ini":           "[901]\nr=,MaxHPAdd,10,0\n",
	})
	c, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if c.HasFormulas() {
		t.Fatal("缺公式表应 HasFormulas=false")
	}
	if len(c.Stats.Missing) == 0 {
		t.Fatal("缺表应记入 Stats.Missing")
	}
}

// TestRealFormulas 真实数据：跷脉 / 隐脉的公式行与 2026-11-29 脚本对拍
// （tmp/ngpower/all1218.py）的 44 行系数一致。
func TestRealFormulas(t *testing.T) {
	c := realCatalog(t)
	if !c.HasFormulas() {
		t.Skip("数据根没有 share/skill/formula.ini 或 damage_calculate.ini")
	}
	type want struct {
		from  int32
		front string // 段首层的威力公式行号
	}
	cases := map[string]want{
		"jm_yinqiao":      {45, "29849"},
		"jm_yangqiao":     {45, "30022"},
		"jm_yinqiao_wei":  {45, "41474"},
		"jm_yangqiao_wei": {45, "41466"},
	}
	for id, w := range cases {
		by := c.MeridianFormulas(id)
		if by == nil {
			t.Fatalf("%s 没有公式行", id)
		}
		if _, ok := by[w.from-1]; ok {
			t.Errorf("%s 第 %d 层不应有公式", id, w.from-1)
		}
		// 找段首层的威力公式行号
		got := ""
		for _, prop := range []string{"MeleePowerAdd", "ShotPowerAdd", "MagicPowerAdd"} {
			if f, ok := by[w.from][prop]; ok {
				got = f.ID
				break
			}
		}
		if got != w.front {
			t.Errorf("%s L%d 威力公式行 %s，应为 %s（层集 %v）", id, w.from, got, w.front, keys(by))
		}
	}
	// 阴跷 L45：P1=10 P2=0.012 P3=0.008；hp 行 29843 P1=20 P2=0.12。
	f := c.MeridianFormulas("jm_yinqiao")[45]
	if ppo := f["MeleePowerAdd"]; ppo.A != 10 || ppo.B != 0.012 || ppo.C != 0.008 || ppo.CampProp != PropYinLevel {
		t.Errorf("阴跷 L45 威力公式异常: %+v", ppo)
	}
	if hp := f["MaxHPAdd"]; hp.ID != "29843" || hp.A != 20 || hp.B != 0.12 || hp.C != 0.08 {
		t.Errorf("阴跷 L45 血量公式异常: %+v", hp)
	}
	// 阳跷走 1219（YangLevel）。
	if y := c.MeridianFormulas("jm_yangqiao")[45]["MeleePowerAdd"]; y.Template != 1219 || y.CampProp != PropYangLevel {
		t.Errorf("阳跷 L45 应走阳模板: %+v", y)
	}
	// 段界（全包扫描 2026-11-29）：跷脉 45/90/135/180 分段，L225 单独一档
	//（38459 族）；隐脉 45/90/135/180。每段首层的公式行号逐一对拍。
	seg := []struct {
		lv   int32
		ppo  string
		a, b float64
	}{
		{90, "29853", 20, 0.024}, {135, "30018", 30, 0.06}, {180, "30020", 50, 0.12}, {225, "38459", 100, 0.12},
	}
	by := c.MeridianFormulas("jm_yinqiao")
	for _, w := range seg {
		f, ok := by[w.lv]["MeleePowerAdd"]
		if !ok || f.ID != w.ppo || f.A != w.a || f.B != w.b {
			t.Errorf("阴跷 L%d 威力公式 = %+v，应为 %s P1=%v P2=%v", w.lv, f, w.ppo, w.a, w.b)
		}
	}
	// 段内相邻层公式相同、段首层不同：L134 与 L135 分属两档。
	if by[134]["MeleePowerAdd"].ID != "29853" || by[135]["MeleePowerAdd"].ID != "30018" {
		t.Errorf("阴跷 L134/L135 段界异常: %s / %s", by[134]["MeleePowerAdd"].ID, by[135]["MeleePowerAdd"].ID)
	}
	// 公式包与平值包并存：段首层的平值行不在公式表里，但同层确有公式。
	if _, ok := c.MeridianFormulas("jm_yinqiao_wei")[180]; !ok {
		t.Error("阴跷·隐 L180 应有公式")
	}
	if c.Stats.Formulas != 2536 {
		t.Errorf("公式行 %d，应为 2536（45层×4属性×(2跷脉段和)…全包扫描值）", c.Stats.Formulas)
	}
	// 非跷脉经脉没有公式行。
	for _, id := range []string{"jm_shoushaoyin", "jm_dantian", "jm_zutaiyang"} {
		if c.MeridianFormulas(id) != nil {
			t.Errorf("%s 不应有公式行", id)
		}
	}
	t.Logf("公式行 %d", c.Stats.Formulas)
}

func keys(m map[int32]map[string]*Formula) []int32 {
	var out []int32
	for k := range m {
		out = append(out, k)
	}
	return out
}

package buffdata

// skillpacks_test.go 两层技能参数包取面（SkillPacks，buff 的 @SkillModifyPackRec）。

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

func TestSkillPacksFixture(t *testing.T) {
	root := writeTree(t, map[string]string{
		"share/skill/buff_new.ini": strings.Join([]string{
			"[buf_both]", "StaticData=1", "@SkillModifyPackRec=84",
			"[buf_def]", "StaticData=2", "@SkillModifyPackRec=85,86",
			"[buf_var]", "StaticData=3",
			"[buf_attr_only]", "StaticData=4", "@PropModifyPackRec=7210",
		}, "\n"),
		"share/skill/buff_static.ini": strings.Join([]string{
			"[1]", "MinVarPropNo=101", "MaxVarPropNo=102",
			"[2]", "MinVarPropNo=201", "MaxVarPropNo=202",
			"[3]", "MinVarPropNo=301", "MaxVarPropNo=302",
			"[4]", "MinVarPropNo=401", "MaxVarPropNo=402",
		}, "\n"),
		"share/skill/buff_varprop.ini": strings.Join([]string{
			"[101]", "Level=1", "@SkillModifyPackRec=84",
			"[102]", "Level=2", "@SkillModifyPackRec=87",
			"[201]", "Level=1", "@SkillModifyPackRec=88",
			"[301]", "Level=1", "@SkillModifyPackRec=89",
			"[401]", "Level=1", "@PropModifyPackRec=7210",
		}, "\n"),
	})
	c, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id          string
		level       int
		def, lv     []string
		description string
	}{
		{"buf_both", 1, []string{"84"}, []string{"84"}, "两层同指包 84（真实树 70 个 buff 的形态）"},
		{"buf_both", 2, []string{"84"}, []string{"87"}, "等级层换包"},
		{"buf_def", 1, []string{"85", "86"}, []string{"88"}, "定义层多包"},
		{"buf_var", 1, nil, []string{"89"}, "只有等级层"},
		{"buf_var", 5, nil, nil, "层越界：等级层为空"},
		{"buf_attr_only", 1, nil, nil, "只有属性包的 buff 没有技能参数包"},
	} {
		def, lv, ok := c.SkillPacks(tc.id, tc.level)
		if !ok {
			t.Errorf("%s: ok=false", tc.description)
			continue
		}
		if !reflect.DeepEqual(def, tc.def) || !reflect.DeepEqual(lv, tc.lv) {
			t.Errorf("%s: def=%v lv=%v, want def=%v lv=%v", tc.description, def, lv, tc.def, tc.lv)
		}
	}
	if _, _, ok := c.SkillPacks("no_such_buff", 1); ok {
		t.Errorf("未收录的 buff 应 ok=false")
	}
	// 属性包取面不受影响。
	if def, lv, _ := c.Packs("buf_attr_only", 1); !reflect.DeepEqual(def, []string{"7210"}) || !reflect.DeepEqual(lv, []string{"7210"}) {
		t.Errorf("Packs 应照旧: def=%v lv=%v", def, lv)
	}
	var nilCatalog *Catalog
	if _, _, ok := nilCatalog.SkillPacks("buf_both", 1); ok {
		t.Errorf("nil 目录应 ok=false")
	}
}

// TestSkillPacksRealData 真实树：两仪剑法的「令阳技能伤害提高5%」buff 定义层指包 84（skillpack
// [84]：wx_wd_lyjf03 / 04 PhyDamageMul +0.05）。
func TestSkillPacksRealData(t *testing.T) {
	root := strings.TrimSpace(os.Getenv("NINEYIN_DATA_ROOT"))
	if root == "" {
		root = "../../testdata"
	}
	if _, err := res.Stat(root + "/share/skill/buff_new.ini"); err != nil {
		t.Skipf("数据根没有 share/skill/buff_new.ini（%v）", err)
	}
	c, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	def, lv, ok := c.SkillPacks("buf_wx_wd_lyjf_yang", 1)
	if !ok || len(def) != 1 || def[0] != "84" {
		t.Fatalf("buf_wx_wd_lyjf_yang 定义层 = %v (level %v, ok %v), want [84]", def, lv, ok)
	}
	for _, pid := range lv {
		if pid != "84" {
			t.Errorf("等级层出现别的包 %s（两层同指 84 是已知形态；多了要重新核去重口径）", pid)
		}
	}
}

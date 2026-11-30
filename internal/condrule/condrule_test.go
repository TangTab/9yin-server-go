package condrule

// condrule_test.go 条件求值：夹具覆盖 Type 1 的三种比较、Not、公式优先级与括号、
// 取不到的属性；真实数据锚点出自装备包条件闭包审计（tmp/attraudit/m4_cond2.py）。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

type view map[string]string

func (v view) Prop(name string) (string, bool) {
	s, ok := v[name]
	return s, ok
}

func TestEvaluatorFixture(t *testing.T) {
	base := "" +
		"[1]\nType=1\nName=PowerLevel\nPara1=<>\nmin=1\nmax=10\n" +
		"[2]\nType=1\nName=PowerLevel\nPara1=<>\nmin=101\n" +
		"[3]\nType=1\nName=CurNeiGongWuXing\nPara1===\nmin=7\n" +
		"[4]\nType=1\nName=Sex\nPara1=!=\nmin=1\n" +
		"[5]\nType=1\nName=Sex\nPara1===\nmin=1\n" +
		"[6]\nType=1\nName=CurJingMai\nPara1===\nmin=jm_dantian\n" +
		"[7]\nType=9\nName=EquipBox\nPara1=ItemType\nmin=119\n" +
		"[8]\nType=1\nName=PowerLevel\nPara1=<>\nmin=1\nmax=10\nNot=1\n"
	e, err := Load(writeTree(t, map[string]string{
		"share/rule/condition.ini":         base,
		"share/rule/condition_formula.ini": "[100]\nFormula=1&3\n[101]\nFormula=3|7\n[102]\nFormula=1|2&3\n[103]\nFormula=(1|2)&3\n[104]\nFormula=4|5\n[105]\nFormula=8\n[106]\nFormula=7\n[107]\nFormula=6\n",
	}), []string{"100", "101", "102", "103", "104", "105", "106", "107", "1", "999"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		v    view
		want map[string]bool
	}{
		{"实力 5、阳刚", view{"PowerLevel": "5", "CurNeiGongWuXing": "7", "Sex": "1", "CurJingMai": "jm_dantian"},
			map[string]bool{"1": true, "2": false, "100": true, "101": true, "102": true, "103": true, "104": true, "105": false, "106": false, "107": true, "999": false}},
		{"实力 150、太极、女", view{"PowerLevel": "150", "CurNeiGongWuXing": "5", "Sex": "2", "CurJingMai": "jm_x"},
			map[string]bool{"1": false, "2": true, "100": false, "101": false, "102": false, "103": false, "104": true, "105": true, "106": false, "107": false}},
		// & 优先于 |：1|2&3 ＝ 1|(2&3)；(1|2)&3 另算。
		{"实力 150、阳刚", view{"PowerLevel": "150", "CurNeiGongWuXing": "7", "Sex": "1"},
			map[string]bool{"102": true, "103": true}},
		{"实力 150、阴柔", view{"PowerLevel": "150", "CurNeiGongWuXing": "6", "Sex": "1"},
			map[string]bool{"102": false, "103": false}},
	} {
		for id, want := range tc.want {
			if got := e.Satisfied(tc.v, id); got != want {
				t.Errorf("%s：Satisfied(%s) = %t, want %t", tc.name, id, got, want)
			}
		}
	}
	// 取不到的属性：不满足（Not=1 的反过来）。
	if e.Satisfied(view{}, "1") || !e.Satisfied(view{}, "105") {
		t.Error("属性取不到时：普通条件不满足、Not=1 的满足")
	}
	if e.Satisfied(view{"PowerLevel": "5"}, "") != true || e.Satisfied(view{"PowerLevel": "5"}, "0") != true {
		t.Error("空条件与占位 0 恒真")
	}
	if e.Stats.Unsupported != 2 || e.Stats.UnsupportedByKey["type 9/EquipBox"] != 1 || e.Stats.UnsupportedByKey["missing"] != 1 {
		t.Errorf("Stats = %+v", e.Stats)
	}
	var nilEval *Evaluator
	if nilEval.Satisfied(view{}, "1") {
		t.Error("nil 求值器应恒假")
	}
}

// TestEquipmentClosureRealData 装备包条件闭包的真实锚点：六伤武器的实力分档、按
// 运行内功五行的加成、格挡 buff 的恒真条件、求不了的 EquipBox / 场景函数。
func TestEquipmentClosureRealData(t *testing.T) {
	root := strings.TrimSpace(os.Getenv("NINEYIN_DATA_ROOT"))
	if root == "" {
		root = filepath.Join("..", "..", "testdata")
	}
	if _, err := res.Stat(filepath.Join(root, "share", "rule", "condition.ini")); err != nil {
		t.Skipf("数据根没有 share/rule/condition.ini（%v）", err)
	}
	direct := []string{"121225", "121226", "121233", "122314", "122315", "122316", "20216", "116233", "27595"}
	e, err := Load(root, direct)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		v    view
		want map[string]bool
	}{
		{"实力 5、阳刚", view{"PowerLevel": "5", "CurNeiGongWuXing": "7", "Sex": "1"},
			map[string]bool{
				"121225": false, // PowerLevel 1–10 & InteractStatus==173：InteractStatus 取不到 → 不满足
				"121226": false, // 11–20
				"122315": true,  // CurNeiGongWuXing==7 | InteractStatus==216
				"122314": false, // ==5
				"122316": false, // ==6
				"20216":  true,  // Sex!=1 | Sex==1
			}},
		{"实力 25、太极", view{"PowerLevel": "25", "CurNeiGongWuXing": "5", "Sex": "2"},
			map[string]bool{"121225": false, "122315": false, "122314": true, "122316": false, "20216": true}},
	} {
		for id, want := range tc.want {
			if got := e.Satisfied(tc.v, id); got != want {
				t.Errorf("%s：Satisfied(%s) = %t, want %t", tc.name, id, got, want)
			}
		}
	}
	// 求不了的一律不满足：Type 9 EquipBox、Type 19 场景函数。
	if e.Satisfied(view{"PowerLevel": "50"}, "116233") || e.Satisfied(view{"PowerLevel": "50"}, "27595") {
		t.Error("EquipBox / 场景函数条件求不了，应不满足")
	}
	if e.Stats.UnsupportedByKey["type 9/EquipBox"] != 1 || e.Stats.UnsupportedByKey["type 19/Func"] != 6 {
		t.Errorf("Stats = %+v", e.Stats)
	}
	if len(e.formulas) < 10000 || len(e.rows) < 10 {
		t.Errorf("规则表装载异常：公式 %d 条、基础条件 %d 条", len(e.formulas), len(e.rows))
	}
}

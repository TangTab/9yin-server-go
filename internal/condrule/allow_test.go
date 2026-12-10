package condrule

// allow_test.go 恒真条件（Load 的 allow）：本服没有的玩法开关按满足算，同一支里的
// 其它条件照常求值。形态取自倚天剑词条——条件是「实力 5 级波段 & 华山论剑开关族」，
// 开关族是五个 Type 19 场景函数门的或式。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

// yitianTree 倚天剑两个波段条件（1–5 / 6–10）与开关族的最小夹具。
func yitianTree(t *testing.T) string {
	t.Helper()
	return writeTree(t, map[string]string{
		"share/rule/condition.ini": "[16524]\nType=1\nName=PowerLevel\nPara1=<>\nmin=1\nmax=5\n" +
			"[16525]\nType=1\nName=PowerLevel\nPara1=<>\nmin=6\nmax=10\n" +
			"[18418]\nType=19\nName=Func\nPara1=48\nPara2=0\n[18419]\nType=19\nName=Func\nPara1=48\nPara2=1\n" +
			"[18420]\nType=19\nName=Func\nPara1=48\nPara2=2\n[18456]\nType=19\nName=Func\nPara1=48\nPara2=3\n" +
			"[118500]\nType=19\nName=Func\nPara1=48\nPara2=4\n",
		"share/rule/condition_formula.ini": "[24545]\nFormula=16524&24559\n[24546]\nFormula=16525&24559\n" +
			"[24559]\nFormula=18418|18419|18420|18456|118500\n",
	})
}

// hsljSwitch 倚天剑词条的华山论剑开关——只登记它一个（生产同款，fssoloworld 的
// specialWeaponSwitchCond）：五个叶子只被它的公式引用。
const hsljSwitch = "24559"

func TestAllowSwitchFollowsBand(t *testing.T) {
	direct := []string{"24545", "24546", "24559"}
	plain, err := Load(yitianTree(t), direct)
	if err != nil {
		t.Fatal(err)
	}
	allowed, err := Load(yitianTree(t), direct, hsljSwitch)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		power     string
		low, high bool
	}{
		{"5", true, false}, {"6", false, true}, {"10", false, true}, {"66", false, false}, {"0", false, false},
	} {
		v := view{"PowerLevel": tc.power}
		if plain.Satisfied(v, "24545") || plain.Satisfied(v, "24546") || plain.Satisfied(v, "24559") {
			t.Errorf("实力 %s：没登记恒真时开关族求不了，三支都该不满足", tc.power)
		}
		if got := allowed.Satisfied(v, "24545"); got != tc.low {
			t.Errorf("实力 %s：Satisfied(24545) = %t, want %t", tc.power, got, tc.low)
		}
		if got := allowed.Satisfied(v, "24546"); got != tc.high {
			t.Errorf("实力 %s：Satisfied(24546) = %t, want %t", tc.power, got, tc.high)
		}
		if !allowed.Satisfied(v, "24559") {
			t.Errorf("实力 %s：开关族本身应恒真", tc.power)
		}
		// 门槛口径：波段对上不拦，对不上才拦（开关族不参与拦截）。
		if want := !tc.low; allowed.Blocked(v, "24545") != want {
			t.Errorf("实力 %s：Blocked(24545) = %t, want %t", tc.power, !want, want)
		}
	}
	// 可求性：恒真后整支算可求。恒真的 24559 按叶子对待、公式不展开，五个叶子不进闭包——
	// 装载统计里不再有求不了的条件。
	for _, id := range direct {
		if plain.Known(id) || !allowed.Known(id) {
			t.Errorf("Known(%s)：没登记 %t / 登记 %t，want false / true", id, plain.Known(id), allowed.Known(id))
		}
	}
	// 依赖的玩家属性：波段 & 开关族只看实力点数（恒真的开关族不带属性名）；没登记时
	// 开关族的叶子求不了，也不带属性名——两种装载下都只有 PowerLevel（所以「只看
	// 实力点数」要配 Known 一起问，见 TestPropsListsClosure）。
	for _, e := range []*Evaluator{plain, allowed} {
		for _, id := range []string{"24545", "24546"} {
			if got := strings.Join(e.Props(id), ","); got != "PowerLevel" {
				t.Errorf("Props(%s) = %q, want PowerLevel", id, got)
			}
		}
		if got := e.Props("24559"); got != nil {
			t.Errorf("Props(24559) = %q, want 空（开关族没有玩家属性比较）", got)
		}
	}
	if plain.Stats.Unsupported != 5 || allowed.Stats.Unsupported != 0 {
		t.Errorf("Stats.Unsupported：没登记 %d / 登记 %d，want 5 / 0", plain.Stats.Unsupported, allowed.Stats.Unsupported)
	}
	if got := plain.Stats.UnsupportedByKey["type 19/Func"]; got != 5 {
		t.Errorf("没登记时按类型计数 = %d, want 5", got)
	}
}

func TestAllowOnlyListedConditions(t *testing.T) {
	direct := []string{"16524", "16525"}
	// 只登记高波段那一个基础条件：它恒真（不看属性、优先于条件本身），没登记的低波段照常求值。
	// 掺进去的空白 ID 不登记，不影响别的条件。
	e, err := Load(yitianTree(t), direct, "16525", " ", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []view{{"PowerLevel": "99"}, {}, {"PowerLevel": "abc"}} {
		if !e.Satisfied(v, "16525") || e.Blocked(v, "16525") || !e.Known("16525") {
			t.Errorf("登记为恒真的基础条件（属性 %v）：任何情况下满足、不拦、可求", v)
		}
	}
	if e.Satisfied(view{"PowerLevel": "99"}, "16524") || !e.Blocked(view{"PowerLevel": "99"}, "16524") {
		t.Error("没登记的条件照常求值：实力 99 不在 1–5，不满足且拦")
	}
	if !e.Satisfied(view{"PowerLevel": "3"}, "16524") || e.Blocked(view{"PowerLevel": "3"}, "16524") {
		t.Error("没登记的条件照常求值：实力 3 在 1–5，满足且不拦")
	}
	// 空白 ID 不登记：不影响别的条件。
	if e.allowed[""] {
		t.Error("空白 ID 不该登记")
	}
}

// TestPropsListsClosure 条件闭包的玩家属性名：并集、去重、升序；求不了的叶子不带。
func TestPropsListsClosure(t *testing.T) {
	e, err := Load(writeTree(t, map[string]string{
		"share/rule/condition.ini": "[1]\nType=1\nName=Sex\nPara1===\nmin=1\n[2]\nType=1\nName=PowerLevel\nPara1=<>\nmin=1\nmax=10\n" +
			"[3]\nType=1\nName=PowerLevel\nPara1=<>\nmin=11\nmax=20\n[4]\nType=19\nName=Func\nPara1=48\nPara2=0\n",
		"share/rule/condition_formula.ini": "[201]\nFormula=1&2\n[202]\nFormula=2|3\n[203]\nFormula=1&4\n[204]\nFormula=4\n",
	}), nil)
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{
		"1": "Sex", "2": "PowerLevel", "201": "PowerLevel,Sex", "202": "PowerLevel",
		"203": "Sex", "204": "", "999": "", "": "",
	} {
		if got := strings.Join(e.Props(id), ","); got != want {
			t.Errorf("Props(%q) = %q, want %q", id, got, want)
		}
	}
	// 203 = Sex & 求不了的场景门：属性名只有 Sex，但不可求——「只看得到的那几个属性」要配 Known 问。
	if e.Known("203") || !e.Known("201") {
		t.Errorf("Known：203（掺求不了的）%t / 201 %t，want false / true", e.Known("203"), e.Known("201"))
	}
	// 空条件 / 占位 "0"：给空，且不建树、不记求不了。
	before := len(e.nodes)
	unsupported := e.Stats.Unsupported
	for _, id := range []string{"", " ", "0"} {
		if got := e.Props(id); got != nil {
			t.Errorf("Props(%q) = %q, want 空", id, got)
		}
	}
	if len(e.nodes) != before || e.Stats.Unsupported != unsupported {
		t.Errorf("空条件不该建树 / 记求不了：节点 %d → %d，求不了 %d → %d",
			before, len(e.nodes), unsupported, e.Stats.Unsupported)
	}
	var nilEval *Evaluator
	if nilEval.Props("1") != nil {
		t.Error("nil 求值器应给空")
	}
}

// TestYitianSwordSwitchRealData 真实树：倚天剑 14 个波段条件（24545–24558）只被它自己的
// 四个属性包引用（95510–95513）；登记开关 24559 后按实力 5 级波段命中，没登记恒假。
// 开关另被 27595（＝ 110625 & 24559）引用：那一半是求不了的场景门，登记前后都恒假——
// 「登记无旁效」靠的是这一条，数据换了这里会红。
func TestYitianSwordSwitchRealData(t *testing.T) {
	root := strings.TrimSpace(os.Getenv("NINEYIN_DATA_ROOT"))
	if root == "" {
		root = filepath.Join("..", "..", "testdata")
	}
	if _, err := res.Stat(filepath.Join(root, "share", "rule", "condition.ini")); err != nil {
		t.Skipf("数据根没有 share/rule/condition.ini（%v）", err)
	}
	direct := []string{"24545", "24546", "24552", "24558"}
	plain, err := Load(root, direct)
	if err != nil {
		t.Fatal(err)
	}
	allowed, err := Load(root, direct, hsljSwitch)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		power                          string
		want45, want46, want52, want58 bool
	}{
		{"0", false, false, false, false}, // 波段从 1 点起
		{"5", true, false, false, false},
		{"6", false, true, false, false},
		{"35", false, false, false, false}, // 31–35 落在 24551
		{"36", false, false, true, false},
		{"66", false, false, false, true},
		{"240", false, false, false, true}, // 66+ 无上限
	} {
		v := view{"PowerLevel": tc.power}
		for id, want := range map[string]bool{"24545": tc.want45, "24546": tc.want46, "24552": tc.want52, "24558": tc.want58} {
			if plain.Satisfied(v, id) {
				t.Errorf("实力 %s：没登记恒真时 Satisfied(%s) 应为假", tc.power, id)
			}
			if got := allowed.Satisfied(v, id); got != want {
				t.Errorf("实力 %s：Satisfied(%s) = %t, want %t", tc.power, id, got, want)
			}
		}
	}
	if plain.Stats.UnsupportedByKey["type 19/Func"] != 5 || allowed.Stats.Unsupported != 0 {
		t.Errorf("Stats：没登记 %+v / 登记 %+v", plain.Stats, allowed.Stats)
	}
	// 27595 ＝ 110625 & 24559：登记开关后它仍然求不了、恒假（另一半 110625 是场景门）。
	v := view{"PowerLevel": "66"}
	for _, allow := range []string{"", hsljSwitch} {
		var e *Evaluator
		if allow == "" {
			e, err = Load(root, []string{"27595"})
		} else {
			e, err = Load(root, []string{"27595"}, allow)
		}
		if err != nil {
			t.Fatal(err)
		}
		if e.Satisfied(v, "27595") || e.Known("27595") || e.Blocked(v, "27595") {
			t.Errorf("27595（110625 & 24559，登记 %q）应恒假、不可求、不拦", allow)
		}
	}
}

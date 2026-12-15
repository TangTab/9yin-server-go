package actiondata

// 招式判定节拍产物测试：仓库根 testdata/ini/Action 的产物缺席即跳过。
// 期望值对拍官服女号抓包的命中节拍（tools/pcapevents dumprec）：
//
//	zs_normal_00_01  判定 467/1000ms（实测 487/1051，含链路延迟）
//	CS_jh_cqgf01     判定 433/600/900ms（实测 452/682/964）
//	CS_jh_cqgf04     变速折算 1280ms（实测 1277）

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func realCatalog(t *testing.T) *Catalog {
	t.Helper()
	catalog, err := LoadDir(filepath.Join("..", "..", "testdata", "ini", "Action"))
	if err != nil {
		t.Skipf("招式节拍产物缺席（go run ./tools/datagen action）: %v", err)
	}
	return catalog
}

func TestHitScheduleMatchesOfficialCapture(t *testing.T) {
	catalog := realCatalog(t)
	if catalog.Count() < 10000 {
		t.Fatalf("招式数 %d 异常（产物不完整？）", catalog.Count())
	}
	cases := map[string]struct {
		hits   []int
		frames []int
		acts   []string
	}{
		"zs_normal_00_01": {[]int{467, 1000}, []int{15, 29}, []string{"ptgj_0h_01", "ptgj_0h_05"}},
		"CS_jh_cqgf01":    {[]int{433, 600, 900}, []int{45}, []string{"tzcq_10"}},
		"CS_jh_cqgf04":    {[]int{1280}, []int{58}, []string{"CS_fight_0h_jb_16"}},
		"CS_jh_cqgf06":    {[]int{500, 1067}, []int{17, 30}, []string{"jb_0h_06", "jb_0h_02"}},
	}
	for action, want := range cases {
		got, ok := catalog.Lookup(action)
		if !ok {
			t.Errorf("招式 %s 缺席", action)
			continue
		}
		if !reflect.DeepEqual(got.HitsMS, want.hits) || !reflect.DeepEqual(got.Frames, want.frames) ||
			!reflect.DeepEqual(got.Actions, want.acts) {
			t.Errorf("招式 %s = %+v, want hits=%v frames=%v actions=%v",
				action, got, want.hits, want.frames, want.acts)
		}
	}
	// 无判定帧的 NPC 起手动作（流程包给 HitTime）与未知招式。
	if got, ok := catalog.Lookup("atkhit1"); !ok || len(got.HitsMS) != 0 || got.Length != 1500 {
		t.Errorf("atkhit1 = %+v, %t（应无判定帧、总长 1500ms）", got, ok)
	}
	if _, ok := catalog.Lookup("no_such_action"); ok {
		t.Error("未知招式应返回 false")
	}
}

// 进程级入口 Load：数据根在探测链上即返回同一目录（进程级缓存）。
func TestLoadUsesProcessCache(t *testing.T) {
	first, err := Load()
	if err != nil {
		t.Skipf("数据根不在探测链上: %v", err)
	}
	second, err := Load()
	if err != nil || first != second {
		t.Fatalf("Load 二次调用应复用进程级缓存: %v %p %p", err, first, second)
	}
}

// taijiProduct 开太极两行按生成器改读法之前的产物写（本体第 3 拍 7934；无为形态客户端表缺第 2 拍的
// 判定触发、只有两拍），外加一行不相干的招。
const taijiProduct = `<Object>` +
	`<Property ID="CS_wd_tjq08" Actions="fight_fzq_bz_03;Test0001;fight_0h_jb_10" Frames="140;65;58" ` +
	`Hits="333;6000;7934" Stagger="1;1;1" Length="8767"/>` +
	`<Property ID="wuji_CS_wd_tjq08" Actions="fight_fzq_bz_03;wuji_tjq08;fight_0h_jb_10" Frames="140;64;58" ` +
	`Hits="333;7900" Stagger="1;1" Length="8733"/>` +
	`<Property ID="zs_normal_00_01" Actions="ptgj_0h_01;ptgj_0h_05" Frames="15;29" Hits="467;1000" Length="1000"/>` +
	`</Object>`

func writeRoot(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, body := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func taijiRoot(t *testing.T, override string) string {
	t.Helper()
	files := map[string]string{"ini/Action/zhaoshi_hits.xml": taijiProduct}
	if override != "" {
		files["ini/Skill/HitBeats_Override.xml"] = override
	}
	return writeRoot(t, files)
}

// 仓内真实的命中节拍订正表叠在产物现状上：开太极两招的三拍都是 333 / 6000 / 7000（官服群战包），
// 无为形态从两拍补成三拍；其余列不动、不相干的招不动。
func TestBeatsOverrideRealTable(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "ini", "Skill", "HitBeats_Override.xml"))
	if err != nil {
		t.Fatalf("订正表缺席: %v", err)
	}
	catalog, err := load([]string{taijiRoot(t, "")})
	if err != nil {
		t.Fatal(err)
	}
	before, _ := catalog.Lookup("CS_wd_tjq08")
	if !reflect.DeepEqual(before.HitsMS, []int{333, 6000, 7934}) {
		t.Fatalf("前提：产物现状的第 3 拍应是 7934: %v", before.HitsMS)
	}
	if err := catalog.ApplyBeats(raw); err != nil {
		t.Fatalf("订正表应能叠上: %v", err)
	}
	if n, err := catalog.BeatsOverride(); err != nil || n != 2 {
		t.Fatalf("应叠上 2 行订正: %d %v", n, err)
	}
	for id, frames := range map[string][]int{"CS_wd_tjq08": {140, 65, 58}, "wuji_CS_wd_tjq08": {140, 64, 58}} {
		got, ok := catalog.Lookup(id)
		if !ok || !reflect.DeepEqual(got.HitsMS, []int{333, 6000, 7000}) ||
			!reflect.DeepEqual(got.Stagger, []bool{true, true, true}) ||
			!reflect.DeepEqual(got.Frames, frames) || len(got.Actions) != 3 {
			t.Errorf("%s = %+v，应三拍 333/6000/7000、各拍都下发受击反应、其余列不动", id, got)
		}
	}
	if got, _ := catalog.Lookup("CS_wd_tjq08"); got.Length != 8767 {
		t.Errorf("招式总长不该被动: %d", got.Length)
	}
	other, _ := catalog.Lookup("zs_normal_00_01")
	if !reflect.DeepEqual(other.HitsMS, []int{467, 1000}) || !reflect.DeepEqual(other.Stagger, []bool(nil)) {
		t.Errorf("没订正的招应原样: %+v", other)
	}
}

// 一行不合法就整表不落：产物照旧、订正行数记 0。
func TestBeatsOverrideRejectsBadRows(t *testing.T) {
	cases := map[string]struct{ row, want string }{
		"不在产物里":     {`<Property ID="no_such" Hits="1"/>`, "不在产物里"},
		"时刻不是整数":    {`<Property ID="CS_wd_tjq08" Hits="333;x;7000"/>`, "非负整数"},
		"时刻为负":      {`<Property ID="CS_wd_tjq08" Hits="333;-1"/>`, "非负整数"},
		"时刻空":       {`<Property ID="CS_wd_tjq08" Hits=""/>`, "非负整数"},
		"时刻不递增":     {`<Property ID="CS_wd_tjq08" Hits="333;7000;6000"/>`, "严格递增"},
		"时刻重复":      {`<Property ID="CS_wd_tjq08" Hits="333;6000;6000"/>`, "严格递增"},
		"Stagger 拍数不符": {`<Property ID="CS_wd_tjq08" Hits="333;6000;7000" Stagger="1;1"/>`, "对不上"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			catalog, err := load([]string{taijiRoot(t, "")})
			if err != nil {
				t.Fatal(err)
			}
			// 好行排在坏行前面：坏行一出来，好行也不能落。
			table := `<Object><Property ID="wuji_CS_wd_tjq08" Hits="333;6000;7000"/>` + c.row + `</Object>`
			err = catalog.ApplyBeats([]byte(table))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("应拒（%s）: %v", c.want, err)
			}
			if n, _ := catalog.BeatsOverride(); n != 0 {
				t.Fatalf("坏表不该落下任何一行: %d", n)
			}
			for id, hits := range map[string][]int{"CS_wd_tjq08": {333, 6000, 7934}, "wuji_CS_wd_tjq08": {333, 7900}} {
				if got, _ := catalog.Lookup(id); !reflect.DeepEqual(got.HitsMS, hits) {
					t.Errorf("拒掉之后 %s 应是产物原样: %v", id, got.HitsMS)
				}
			}
		})
	}
}

// Stagger 不写＝各拍都由服务端下发受击反应；写了按写的。
func TestBeatsOverrideStaggerDefault(t *testing.T) {
	for _, c := range []struct{ stagger string; want []bool }{
		{"", []bool{true, true, true}},
		{"1;0;1", []bool{true, false, true}},
	} {
		catalog, err := load([]string{taijiRoot(t, "")})
		if err != nil {
			t.Fatal(err)
		}
		row := `<Property ID="CS_wd_tjq08" Hits="333;6000;7000"`
		if c.stagger != "" {
			row += ` Stagger="` + c.stagger + `"`
		}
		if err := catalog.ApplyBeats([]byte(`<Object>` + row + `/></Object>`)); err != nil {
			t.Fatalf("Stagger=%q: %v", c.stagger, err)
		}
		if got, _ := catalog.Lookup("CS_wd_tjq08"); !reflect.DeepEqual(got.Stagger, c.want) {
			t.Errorf("Stagger=%q → %v，应 %v", c.stagger, got.Stagger, c.want)
		}
	}
}

// 数据根装载链路：产物装上之后叠同一数据根 ini/Skill/HitBeats_Override.xml；没有订正表就是产物原样；
// 订正表写坏了照用产物，错误留在目录上。
func TestLoadAppliesBeatsOverrideFromRoot(t *testing.T) {
	real, err := os.ReadFile(filepath.Join("..", "..", "testdata", "ini", "Skill", "HitBeats_Override.xml"))
	if err != nil {
		t.Fatalf("订正表缺席: %v", err)
	}
	for _, c := range []struct {
		name, override string
		hitsWuji       []int
		wantErr        bool
	}{
		{"有订正表", string(real), []int{333, 6000, 7000}, false},
		{"没有订正表", "", []int{333, 7900}, false},
		{"订正表写坏", `<Object><Property ID="no_such" Hits="1"/></Object>`, []int{333, 7900}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			catalog, err := load([]string{filepath.Join(t.TempDir(), "absent"), taijiRoot(t, c.override)})
			if err != nil {
				t.Fatal(err)
			}
			if n, err := catalog.BeatsOverride(); (err != nil) != c.wantErr || (n == 2) != (c.name == "有订正表") {
				t.Fatalf("订正行数 / 错误不对: %d %v", n, err)
			}
			if got, _ := catalog.Lookup("wuji_CS_wd_tjq08"); !reflect.DeepEqual(got.HitsMS, c.hitsWuji) {
				t.Errorf("wuji_CS_wd_tjq08 = %v，应 %v", got.HitsMS, c.hitsWuji)
			}
		})
	}
	// 产物缺席的数据根跳过；全缺报产物缺席。
	if _, err := load([]string{filepath.Join(t.TempDir(), "absent")}); err == nil || !strings.Contains(err.Error(), "产物缺席") {
		t.Fatalf("全缺应报产物缺席: %v", err)
	}
}

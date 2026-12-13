package hiteffect

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tables "github.com/lizhanyin/9yin-server-go/internal/hiteffect"
	"github.com/lizhanyin/9yin-server-go/internal/skilldesc"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// 种类表取首期口径里用得到的几种（兜底 buff 各不相同是装载器的要求）。
const testKinds = `<Object>
  <Property ID="stun" Name="击晕" Words="击晕|昏迷" Enabled="1" DefaultMS="3000" BriefMS="1500" MaxMS="20000"
            Block="move,skill" Props="CantMove,CantUseSkill,CantUseItem,CantUseQingGong,CantParry,CantAttack"
            Buff="buf_xuanyun" State="hurt_stun_2" Interrupt="1"/>
  <Property ID="root" Name="定身" Words="定身" Enabled="1" DefaultMS="3000" BriefMS="1500" MaxMS="20000"
            Block="move" Props="CantMove" Buff="buf_cant_cantmove_01"/>
  <Property ID="knockdown" Name="击倒" Words="击倒" Enabled="1" DefaultMS="2000" MaxMS="20000"
            Block="move" Props="CantMove,CantUseSkill,CantUseItem,CantUseQingGong,CantParry,CantAttack" Buff="buff_tm3nei_down"/>
  <Property ID="launch" Name="击飞" Words="击飞" Enabled="1" DefaultMS="1500" MaxMS="20000"
            Block="move" Props="CantMove,CantUseSkill,CantUseItem,CantUseQingGong,CantParry,CantAttack" Buff="buf_cant_flurry_01"
            Move="launch" Dist="3" MoveMS="1100" Speed="8" Motion2="5.5" Motion3="9.8" MoveFlags="0x1702" StopFlags="0xa" MoveAction="hurt_f_1_l"/>
  <Property ID="pull" Name="拉近" Words="拉近|拉至|牵引" Enabled="1" DefaultMS="850" MaxMS="20000"
            Block="move" Props="CantMove" Buff="buf_control_02"
            Move="pull" Dist="0.45" MoveMS="850" Speed="2" Motion2="4" Motion3="8" MoveFlags="0x2602" StopFlags="0xa"/>
</Object>
`

var (
	fullStun = []string{"CantMove", "CantUseSkill", "CantUseItem", "CantUseQingGong", "CantParry", "CantAttack"}
	fourStun = []string{"CantMove", "CantUseSkill", "CantUseItem", "CantParry"}
)

func propSet(names ...string) map[string]bool {
	out := map[string]bool{}
	for _, n := range names {
		out[n] = true
	}
	return out
}

// newTestGen 临时目录里铺种类表；buff 的属性行 / 生命期按给定的表取。
func newTestGen(t *testing.T, known, buffIDs []string, props map[string]map[string]bool, lives map[string]int) (*gen, *skilldesc.Matcher) {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "ini", "Skill"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "ini", "Skill", tables.KindFile), []byte(testKinds), 0o644); err != nil {
		t.Fatal(err)
	}
	kinds, err := tables.LoadKinds(root)
	if err != nil {
		t.Fatal(err)
	}
	m, err := skilldesc.NewMatcher(kinds.Vocab())
	if err != nil {
		t.Fatal(err)
	}
	g := newGen(kinds, known, buffIDs)
	g.propsOf = func(id string) map[string]bool { return props[id] }
	g.lifeOf = func(id string) int { return lives[id] }
	return g, m
}

func (g *gen) feed(texts map[string]string) {
	var sb strings.Builder
	for skill, text := range texts {
		sb.WriteString("desc_" + skill + "=" + text + "\r\n")
	}
	g.parseDescriptions([]byte(sb.String()))
}

func TestParseDescriptions(t *testing.T) {
	g, _ := newTestGen(t, []string{"CS_x_1", "skill_a"}, nil, nil, nil)
	g.feed(map[string]string{
		"CS_x_1": "自己带数字尾的技能", "skill_a_1": "一级", "skill_a_2": "二级", "skill_a_3": "三级",
	})
	// 技能 ID 自己带数字尾的（在技能对象行里查得到）整个当技能、不分等级。
	if text := g.desc["CS_x_1"][0]; text != "自己带数字尾的技能" || len(g.desc["CS_x_1"]) != 1 {
		t.Fatalf("CS_x_1 = %v", g.desc["CS_x_1"])
	}
	if len(g.desc["skill_a"]) != 3 || g.desc["skill_a"][2] != "二级" {
		t.Fatalf("skill_a = %v", g.desc["skill_a"])
	}
	if len(g.desc) != 2 {
		t.Fatalf("多出技能 %v", g.desc)
	}
}

func TestBuildRows(t *testing.T) {
	g, m := newTestGen(t,
		[]string{"skill_a", "skill_b", "skill_c", "skill_d", "skill_e", "skill_f", "wuji_skill_g"},
		[]string{"buf_skill_e", "buf_skill_f", "buf_skill_f_01", "buf_skill_g", "buf_skill_fx"},
		map[string]map[string]bool{
			"buf_skill_e":    propSet(fourStun...),
			"buf_skill_f":    propSet("CantMove", "CantUseSkill"), // 定身 + 封招：既不是定身也不够击晕
			"buf_skill_f_01": propSet("CantMove"),
			"buf_skill_g":    propSet(fullStun...),
		},
		map[string]int{"buf_skill_e": 5000})
	g.feed(map[string]string{
		"skill_a_1": "对目标造成伤害包并且昏迷3秒", "skill_a_2": "对目标造成伤害包并且昏迷3秒",
		"skill_b_1": "若目标存在“风”时使其定身2秒",
		"skill_c_1": "有一定几率击晕目标",
		"skill_d_1": "击倒目标", "skill_d_2": "造成伤害", "skill_d_3": "击飞目标",
		"skill_e_1":      "最后一击命中则给目标添加3秒的“昏迷”状态",
		"skill_f_1":      "使目标定身2秒",
		"wuji_skill_g_1": "并击飞目标",
	})
	rows, stats := g.build(m)
	bySkill := map[string][]tables.Effect{}
	for _, row := range rows {
		bySkill[row.Skill] = append(bySkill[row.Skill], row)
	}
	// 各等级相同：落一行 Level=0；没有招式族 buff 用兜底，时长取描述。
	a := bySkill["skill_a"]
	if len(a) != 1 || a[0].Level != 0 || a[0].Kind != "stun" || !a[0].Enabled || a[0].DurMS != 3000 || a[0].Buff != "" {
		t.Fatalf("skill_a = %+v", a)
	}
	// 带条件 / 几率没给数值：入表但关着，原因写在 Cond。
	b := bySkill["skill_b"]
	if len(b) != 1 || b[0].Enabled || b[0].Kind != "root" || !strings.HasPrefix(b[0].Cond, "带条件：") {
		t.Fatalf("skill_b = %+v", b)
	}
	c := bySkill["skill_c"]
	if len(c) != 1 || c[0].Enabled || c[0].Cond != "几率没给数值" || c[0].Chance != 0 {
		t.Fatalf("skill_c = %+v", c)
	}
	// 各等级不同：逐级落行，没有效果的等级落标记。
	d := bySkill["skill_d"]
	if len(d) != 3 || d[0].Kind != "knockdown" || d[0].Level != 1 || d[1].Kind != "*" || d[1].Enabled || d[1].Level != 2 ||
		d[2].Kind != "launch" || d[2].Level != 3 {
		t.Fatalf("skill_d = %+v", d)
	}
	// 招式族 buff 盖得住击晕（六位盖了四位）：用真 buff，时长取 buff 自带的生命期（盖过描述的 3 秒）。
	e := bySkill["skill_e"]
	if len(e) != 1 || e[0].Buff != "buf_skill_e" || e[0].DurMS != 5000 || e[0].Beat != skilldesc.BeatLast {
		t.Fatalf("skill_e = %+v", e)
	}
	// 同族里挑盖得住这一种类的：buf_skill_f 带了定身之外的位，取 buf_skill_f_01。
	f := bySkill["skill_f"]
	if len(f) != 1 || f[0].Buff != "buf_skill_f_01" || f[0].DurMS != 2000 {
		t.Fatalf("skill_f = %+v", f)
	}
	// wuji_ 变体的招式族按去掉前缀的技能名找。
	h := bySkill["wuji_skill_g"]
	if len(h) != 1 || h[0].Buff != "buf_skill_g" || h[0].Kind != "launch" || h[0].DurMS != 1500 {
		t.Fatalf("wuji_skill_g = %+v", h)
	}
	if stats.skills != 7 || stats.family != 3 || stats.fallback != 6 {
		t.Fatalf("统计 = %+v", stats)
	}
	// 判语按技能首等级计：skill_d 的第 3 级（击飞）不重复计。
	if stats.why["生效"] != 5 || stats.why["cond"] != 1 || stats.why["chance"] != 1 {
		t.Fatalf("判语分布 = %v", stats.why)
	}
}

func TestCarrierPicks(t *testing.T) {
	g, _ := newTestGen(t, []string{"s"}, []string{"buf_s", "buf_s_01", "buf_s_hide", "buf_sx", "buf_s_02"},
		map[string]map[string]bool{
			"buf_s":      propSet(fullStun...), // 击晕 6/6
			"buf_s_01":   propSet(fourStun...), // 击晕 4/6
			"buf_s_hide": propSet("CantMove"),
			"buf_sx":     propSet(fullStun...), // 前缀之后不是下划线：不是同族
			"buf_s_02":   propSet("CantUseQingGong", "CantMove"),
		}, nil)
	kinds := g.kinds
	stun, _ := kinds.Kind("stun")
	if got := g.carrier2("s", stun); got != "buf_s" {
		t.Fatalf("击晕应取盖得最多的 buf_s，得到 %q", got)
	}
	root, _ := kinds.Kind("root")
	if got := g.carrier2("s", root); got != "buf_s_hide" {
		t.Fatalf("定身应取只带 CantMove 的 buf_s_hide，得到 %q", got)
	}
	// 盖得不够（两位 / 六位）不算击晕的载体。
	g2, _ := newTestGen(t, []string{"s"}, []string{"buf_s"}, map[string]map[string]bool{"buf_s": propSet("CantMove", "CantUseSkill")}, nil)
	if got, outcome := g2.carrier("s", stun); got != "" || outcome != "招式族 buff 盖得不够" {
		t.Fatalf("盖得不够: %q / %q", got, outcome)
	}
	g3, _ := newTestGen(t, []string{"s"}, []string{"buf_s"}, map[string]map[string]bool{"buf_s": propSet("CantMove", "CantUseQingGong")}, nil)
	if got, outcome := g3.carrier("s", root); got != "" || outcome != "招式族 buff 带了种类之外的属性位" {
		t.Fatalf("带了之外的位: %q / %q", got, outcome)
	}
	if got, outcome := g3.carrier("none", root); got != "" || outcome != "没有招式族 buff" {
		t.Fatalf("没有族内 buff: %q / %q", got, outcome)
	}
}

func (g *gen) carrier2(skill string, kind tables.Kind) string {
	id, _ := g.carrier(skill, kind)
	return id
}

func TestRenderRoundTrip(t *testing.T) {
	g, m := newTestGen(t, []string{"q"}, nil, nil, nil)
	// 引号、&、换行都要在属性里活下来；Chance=0（几率没给数值）回读还是 0。
	g.feed(map[string]string{"q_1": "有一定几率<font color=\"#FF0000\">击晕</font>目标<br>并且 &amp; 定身"})
	rows, _ := g.build(m)
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "ini", "Skill"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "ini", "Skill", tables.KindFile), []byte(testKinds), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "ini", "Skill", tables.EffectFile), render(rows), 0o644); err != nil {
		t.Fatal(err)
	}
	cat, err := tables.Load(root)
	if err != nil {
		t.Fatalf("回读: %v", err)
	}
	got := cat.All("q", 1)
	if len(got) != 2 || got[0].Kind != "stun" || got[1].Kind != "root" {
		t.Fatalf("回读 = %+v", got)
	}
	if got[0].Enabled || got[0].Chance != 0 || got[0].Cond != "几率没给数值" {
		t.Fatalf("几率没给数值的行 = %+v", got[0])
	}
	if !got[1].Enabled || got[1].Chance != 100 || got[1].DurMS != 3000 {
		t.Fatalf("生效行 = %+v", got[1])
	}
	if got[1].Clause != "并且 & 定身" { // 去了标签、还原了转义；& 在属性里走一圈回来还是 &
		t.Fatalf("依据原文回读失真: %q", got[1].Clause)
	}
	for _, line := range strings.Split(string(render(rows)), "\n") {
		if strings.Contains(line, "<Property") && strings.Contains(line, "Chance=\"0\"") == false && strings.Contains(line, "Enabled=\"0\"") {
			t.Fatalf("关着的几率行要带 Chance=0: %s", line)
		}
	}
	v := verify(root, rows, len(rows))
	if len(v.Failures) > 0 || v.Rows != len(rows) {
		t.Fatalf("verify = %+v", v)
	}
}

// 位移的种类：描述写了「击飞 N 米」「牵引至周围 N 米区域内」的产物行带距离（落成 Dist
// 列，其余位移参数取种类缺省）；「周围 8 米的玩家」是作用范围，不带；拉进行照别的种类
// 一样落载体兜底与时长。
func TestDisplacementRows(t *testing.T) {
	g, m := newTestGen(t, []string{"skill_a", "skill_b", "skill_c", "skill_d", "skill_e"}, nil, nil, nil)
	g.feed(map[string]string{
		"skill_a_1": "击飞目标5米",
		"skill_b_1": "垂直向上击飞周围8米的玩家",
		"skill_c_1": "若玩家未招架则向上击飞30米",
		"skill_d_1": "将目标拉至身边",
		"skill_e_1": "并将周围10米都所有未格挡目标牵引至周围5米区域内",
	})
	rows, _ := g.build(m)
	bySkill := map[string]tables.Effect{}
	for _, row := range rows {
		if len(bySkill[row.Skill].Skill) != 0 {
			t.Fatalf("%s 应只有一行: %+v", row.Skill, rows)
		}
		bySkill[row.Skill] = row
	}
	if len(bySkill) != 5 {
		t.Fatalf("rows = %+v", rows)
	}
	for skill, want := range map[string]struct {
		kind       string
		dist       float64
		unparried  bool
		durMS      int
		kindColumn string // 产物里只带距离：形态与时长取种类缺省
	}{
		"skill_a": {"launch", 5, false, 1500, ""},
		"skill_b": {"launch", 0, false, 1500, ""},
		"skill_c": {"launch", 30, true, 1500, ""},
		"skill_d": {"pull", 0, false, 850, ""},
		"skill_e": {"pull", 5, true, 850, ""},
	} {
		row := bySkill[skill]
		if !row.Enabled || row.Kind != want.kind || row.Move.Dist != want.dist || row.Unparried != want.unparried ||
			row.DurMS != want.durMS || row.Move.Kind != "" || row.Move.MS != 0 || row.Move.Speed != 0 || row.Buff != "" {
			t.Errorf("%s = %+v, want %+v", skill, row, want)
		}
	}
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "ini", "Skill"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string][]byte{tables.KindFile: []byte(testKinds), tables.EffectFile: render(rows)} {
		if err := os.WriteFile(filepath.Join(root, "ini", "Skill", name), body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cat, err := tables.Load(root)
	if err != nil {
		t.Fatalf("回读: %v", err)
	}
	for skill, dist := range map[string]float64{"skill_a": 5, "skill_b": 0, "skill_c": 30, "skill_d": 0, "skill_e": 5} {
		got := cat.Controls(skill, 1)
		if len(got) != 1 || got[0].Move.Dist != dist {
			t.Errorf("%s 回读 = %+v, want Dist %v", skill, got, dist)
		}
	}
	if v := verify(root, rows, len(rows)); len(v.Failures) > 0 || v.Rows != len(rows) {
		t.Fatalf("verify = %+v", v)
	}
}

// 订正表顶掉同键的生成行、把某招整批关掉，不算产物坏了：回读只认不并订正表的产物，
// 订正行只计数；产物真丢了行、行数对不上照样报。
func TestVerifyWithOverrides(t *testing.T) {
	g, m := newTestGen(t, []string{"skill_a", "skill_b", "skill_c"}, nil, nil, nil)
	g.feed(map[string]string{"skill_a_1": "将目标拉至身边", "skill_b_1": "击飞目标", "skill_c_1": "击倒目标"})
	rows, _ := g.build(m)
	if len(rows) != 3 {
		t.Fatalf("rows = %+v", rows)
	}
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "ini", "Skill"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name string, body []byte) {
		if err := os.WriteFile(filepath.Join(root, "ini", "Skill", name), body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(tables.KindFile, []byte(testKinds))
	write(tables.EffectFile, render(rows))
	write(tables.OverrideFile, []byte(`<Object>
  <Property ID="skill_a" Level="0" Kind="pull" Enabled="0" Cond="测试关掉" Source="manual"/>
  <Property ID="skill_b" Level="0" Kind="*" Enabled="0"/>
</Object>
`))
	v := verify(root, rows, len(rows))
	if len(v.Failures) > 0 || v.Rows != len(rows) || v.Overrides != 2 {
		t.Fatalf("verify = %+v", v)
	}
	// 服务端的装法照旧并订正：关掉的行不生效、整批关的招零行。
	cat, err := tables.Load(root)
	if err != nil {
		t.Fatalf("并订正表: %v", err)
	}
	if len(cat.Controls("skill_a", 1)) != 0 || len(cat.All("skill_b", 1)) != 0 || len(cat.Controls("skill_c", 1)) != 1 {
		t.Fatalf("并表 = a %+v / b %+v / c %+v", cat.All("skill_a", 1), cat.All("skill_b", 1), cat.All("skill_c", 1))
	}
	// 产物丢了一招：逐行回读报缺席，行数也对不上。
	write(tables.EffectFile, render(rows[:2]))
	v = verify(root, rows, len(rows))
	if len(v.Failures) != 2 || !strings.Contains(v.Failures[0], "回读生成行 2 != 期望 3") ||
		!strings.Contains(v.Failures[1], "行 skill_c L0 knockdown 回读缺席") {
		t.Fatalf("产物缺行应报两项: %+v", v)
	}
	// 订正表自己坏了（关着的行没写原因）也要在并表那一次报出来。
	write(tables.EffectFile, render(rows))
	write(tables.OverrideFile, []byte(`<Object>
  <Property ID="skill_a" Level="0" Kind="pull" Enabled="0"/>
</Object>
`))
	if v = verify(root, rows, len(rows)); len(v.Failures) != 1 || !strings.Contains(v.Failures[0], "关着的行要写 Cond 说明原因") {
		t.Fatalf("订正表出错应报: %+v", v)
	}
}

func TestToUTF8(t *testing.T) {
	bom := []byte{0xEF, 0xBB, 0xBF}
	if got := toUTF8(append(bom, "击晕"...)); string(got) != "击晕" {
		t.Fatalf("BUF-8 带 BOM: %q", got)
	}
	gbk, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte("击晕"))
	if err != nil {
		t.Fatal(err)
	}
	if got := toUTF8(gbk); string(got) != "击晕" {
		t.Fatalf("GBK: %q", got)
	}
}

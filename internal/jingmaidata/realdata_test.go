package jingmaidata

// realdata_test.go 真实 share 树对拍：数据根取 env NINEYIN_DATA_ROOT，否则仓内
// testdata（rep 层）；没有经脉表时跳过。锚点出自 2026-11-29 对客户端树的
// 脚本核对（tmp/fivedim/b*.py）。
//
//	go test ./internal/jingmaidata -run Real -v

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/fivedim"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

func realRoot(t *testing.T) string {
	t.Helper()
	root := strings.TrimSpace(os.Getenv("NINEYIN_DATA_ROOT"))
	if root == "" {
		root = filepath.Join("..", "..", "testdata")
	}
	probe := filepath.Join(root, "share", "skill", "jingmai", "jingmai.ini")
	if _, err := res.Stat(probe); err != nil {
		t.Skipf("数据根没有 share/skill/jingmai/jingmai.ini（%v）；设 NINEYIN_DATA_ROOT 指向带 share 的数据根", err)
	}
	return root
}

func realCatalog(t *testing.T) *Catalog {
	t.Helper()
	c, err := Load(realRoot(t))
	if err != nil {
		t.Fatalf("装载经脉目录: %v", err)
	}
	st := c.Stats
	t.Logf("数据根 %s：经脉 %d（曲线行 %d、门槛 %d）穴位 %d 开穴规则 %d 档 %d（缺包引用 %d）奇珍 %d 上限行 %d 条件树 %d（无法求值 %d %v）缺表 %v",
		c.Source, st.Meridians, st.Levels, st.Gates, st.XueWei, st.OpenRules, st.VarProps, st.MissingPacks,
		st.Tonics, st.TonicCaps, st.Conditions, st.UnsupportedCount, st.UnsupportedByType, st.Missing)
	return c
}

// fakeView 测试用玩家状态：已开穴位、已学内功、已开通经脉、玩家属性、珍宝记录。
type fakeView struct {
	xuewei  map[string]bool
	neigong map[string]int32
	jingmai map[string]int32
	props   map[string]string
	plug    map[string]float64
}

func (v *fakeView) XueWei(id, _ string) (float64, bool) {
	if v.xuewei[id] {
		return 1, true
	}
	return 0, false
}

func (v *fakeView) NeiGong(id string) (float64, bool) {
	lv, ok := v.neigong[id]
	return float64(lv), ok
}

func (v *fakeView) JingMai(id string) (float64, bool) {
	lv, ok := v.jingmai[id]
	return float64(lv), ok
}

func (v *fakeView) PlayerProp(name string) (string, bool) {
	s, ok := v.props[name]
	return s, ok
}

func (v *fakeView) PlugValue(jingmai, prop string) (float64, bool) {
	vv, ok := v.plug[jingmai+"\x00"+prop]
	return vv, ok
}

func newFakeView() *fakeView {
	return &fakeView{xuewei: map[string]bool{}, neigong: map[string]int32{}, jingmai: map[string]int32{}, props: map[string]string{}, plug: map[string]float64{}}
}

func TestRealCatalogShape(t *testing.T) {
	c := realCatalog(t)
	if c.Count() != 35 {
		t.Errorf("经脉条数 %d，应为 35", c.Count())
	}
	if c.Stats.Meridians != 35 || c.Stats.XueWei != 301 || c.Stats.Tonics != 23 {
		t.Errorf("穴位 %d（应 301）奇珍 %d（应 23）", c.Stats.XueWei, c.Stats.Tonics)
	}
	if c.Stats.MissingPacks != 0 {
		t.Errorf("经脉档引用的属性包缺 %d 个", c.Stats.MissingPacks)
	}
	if len(c.Stats.Missing) > 0 {
		t.Errorf("经脉域的表缺席: %v", c.Stats.Missing)
	}
	// 档号公式逐档成立，档行 Level 等于档号末三位。
	if c.Stats.VarProps != 7326 {
		t.Errorf("经脉档 %d，应为 7326", c.Stats.VarProps)
	}
	c.Levels.Each(func(no int32, v *fivedim.Level) bool {
		static, level := (no-100000)/1000, no%1000
		if level < 1 || v.Level != level || VarPropNoOf(static, v.Level) != no {
			t.Fatalf("档 %d 与 Level=%d 对不上", no, v.Level)
		}
		return true
	})
	if c.Levels.Count() != 7326 || c.Stats.VarProps != 7326 {
		t.Errorf("经脉档目录 %d / %d，应为 7326", c.Levels.Count(), c.Stats.VarProps)
	}
	// 三档上限：正经 216、跷脉 225、其余 180。
	for id, want := range map[string]int32{"jm_shoushaoyin": 216, "jm_shoushaoyin_ni": 216, "jm_zutaiyang_jin": 216,
		"jm_yinqiao": 225, "jm_yangqiao": 225, "jm_dantian": 180, "jm_yinqiao_wei": 180, "jm_dai": 180} {
		m, ok := c.Meridian(id)
		if !ok || m.MaxLevel != want {
			t.Errorf("%s 数据上限 = %d（存在 %v），应为 %d", id, m.MaxLevel, ok, want)
		}
	}
	m, _ := c.Meridian("jm_shoushaoyin")
	if m.Name != "手少阴心经" || m.StaticData != 1 || m.MinVarPropNo != 101001 || m.ItemType != MeridianItemType {
		t.Errorf("手少阴目录行异常: %+v", m)
	}
	// 逐层曲线：第 1 层 10528 真气、速度 43/分；每 36 层一个穴位门槛。
	if lv := m.LevelOf(1); lv.Total != 10528 || lv.Speed != 43 || lv.Gate != "" {
		t.Errorf("手少阴 1 层 = %+v", lv)
	}
	for level, gate := range map[int32]string{9: "118868", 36: "118869", 72: "118870", 108: "118871", 144: "118872", 180: "118873"} {
		if lv := m.LevelOf(level); lv.Gate != gate {
			t.Errorf("手少阴 %d 层门槛 = %q，应为 %s", level, lv.Gate, gate)
		}
	}
	if lv := m.LevelOf(10); lv.Gate != "" {
		t.Errorf("手少阴 10 层不应有门槛: %+v", lv)
	}
	dantian, _ := c.Meridian("jm_dantian")
	if lv := dantian.LevelOf(1); lv.Total != 20100 {
		t.Errorf("丹田 1 层所需真气 = %d，应为 20100（官服 View45 行 TotalFillValue）", lv.Total)
	}
	// 正逆与互斥。
	if ni, _ := c.Meridian("jm_shoushaoyin_ni"); m.Convert != "jm_shoushaoyin_ni" || ni.Convert != "jm_shoushaoyin" {
		t.Errorf("正逆对应异常: %q / %q", m.Convert, ni.Convert)
	}
	if yq, _ := c.Meridian("jm_yinqiao"); len(yq.Excludes) != 1 || yq.Excludes[0] != "jm_yinqiao_wei" {
		t.Errorf("阴跷激活互斥 = %v", yq.Excludes)
	}
}

func TestRealVarProps(t *testing.T) {
	c := realCatalog(t)
	// 手少阴 1 级包 54001：逐层属性是该等级的总量。
	v, ok := c.VarProp(1, 1)
	if !ok || len(v.PackIDs) != 1 || v.PackIDs[0] != "54001" || len(v.Rows) != 6 {
		t.Fatalf("手少阴 1 级档异常: %+v %v", v, ok)
	}
	rows := map[string]float64{}
	for _, row := range v.Rows {
		rows[row.Prop] = row.Value
	}
	for name, want := range map[string]float64{"MaxParryAdd": 147, "MinMagicDefAdd": 5, "SpiAdd": 2, "StaAdd": 2, "MaxHPAdd": 85, "MaxMPAdd": 20} {
		if rows[name] != want {
			t.Errorf("54001 的 %s = %v，应为 %v", name, rows[name], want)
		}
	}
	for level, want := range map[int32]float64{6: 3, 36: 6, 108: 15, 180: 24, 216: 28} {
		v, ok := c.VarProp(1, level)
		if !ok {
			t.Fatalf("手少阴 %d 级档缺席", level)
		}
		var spi float64
		for _, row := range v.Rows {
			if row.Prop == "SpiAdd" {
				spi = row.Value
			}
		}
		if spi != want {
			t.Errorf("手少阴 %d 级 SpiAdd = %v，应为 %v（逐层总量，不累加）", level, spi, want)
		}
	}
	// 阴维 180 级档：每档 1~2 个属性包。
	if v, ok := c.VarProp(15, 180); !ok || len(v.PackIDs) == 0 || len(v.Rows) == 0 {
		t.Errorf("阴维 180 级档异常: %+v %v", v, ok)
	}
	if v, ok := c.VarPropByNo(101216); !ok || v.Level != 216 {
		t.Errorf("按档号取档异常: %+v %v", v, ok)
	}
	// 丹田 1 级档全目录属性包行都落不到五维槽（官服新号开通后五维 Add 不变）。
	if v, _ := c.VarProp(41, 1); v != nil {
		for _, row := range v.Rows {
			if row.Prop == "StaAdd" || row.Prop == "SpiAdd" || row.Prop == "StrAdd" {
				t.Errorf("丹田 1 级档不该有五维行 %s", row.Prop)
			}
		}
	}
}

func TestRealAcupointsAndRules(t *testing.T) {
	c := realCatalog(t)
	if a, ok := c.Acupoint("xw_0101"); !ok || a.Name != "极泉" || a.StaticData != 1 {
		t.Errorf("穴位 xw_0101 异常: %+v %v", a, ok)
	}
	rules := c.OpenRules("ng_cf_002")
	if len(rules) < 6 || rules[0].Level != 18 || rules[0].XueWei != "xw_2601" || rules[1].Level != 27 {
		t.Errorf("ng_cf_002 开穴规则异常: %+v", rules)
	}
	if c.Stats.OpenRules != 232 {
		t.Errorf("开穴规则 %d 条，应为 232（分号多穴行逐项计）", c.Stats.OpenRules)
	}
	// 混元功：25 层一口气开五条正经首穴；75 层开阴跷·交信；86 层把照海/申脉
	// 升融汇 2 段（前置＝该穴已开）。
	rules = c.OpenRules("ng_jh_108")
	var got25 []string
	for _, r := range rules {
		switch r.Level {
		case 25:
			got25 = append(got25, r.XueWei)
		case 75:
			if r.XueWei != "xw_1302" || r.Ronghui != 0 {
				t.Errorf("混元功 75 层规则异常: %+v", r)
			}
		case 86:
			if r.Ronghui != 2 || r.Cond == "" {
				t.Errorf("混元功 86 层融汇规则异常: %+v", r)
			}
			if r.XueWei != "xw_1301" && r.XueWei != "xw_1401" {
				t.Errorf("混元功 86 层穴位异常: %+v", r)
			}
		}
	}
	if len(got25) != 5 {
		t.Errorf("混元功 25 层应开 5 穴: %v", got25)
	}
	// 五行心法 75 层同开阴跷·照海＋阳跷·申脉（两条跷脉的 45 周天门）。
	rules = c.OpenRules("ng_jh_203")
	var got75 []string
	for _, r := range rules {
		if r.Level == 75 {
			got75 = append(got75, r.XueWei)
		}
	}
	if len(got75) != 2 || got75[0] != "xw_1301" || got75[1] != "xw_1401" {
		t.Errorf("五行心法 75 层应开 xw_1301+xw_1401: %v", got75)
	}
}

func TestRealConditions(t *testing.T) {
	c := realCatalog(t)
	view := newFakeView()
	// 空条件恒真；未知条件恒假。
	if !c.Satisfied(view, "") || !c.Satisfied(view, "0") || c.Satisfied(view, "99999999") {
		t.Fatal("空条件应恒真、未知条件应恒假")
	}
	// 公式 24911 = 17002&17003&17004：手太阴前三个穴位。
	if c.Satisfied(view, "24911") {
		t.Fatal("没开穴不应满足 24911")
	}
	for _, step := range []struct {
		opened []string
		want   bool
	}{{[]string{"xw_0301"}, false}, {[]string{"xw_0301", "xw_0302"}, false}, {[]string{"xw_0301", "xw_0302", "xw_0303"}, true}} {
		view.xuewei = map[string]bool{}
		for _, id := range step.opened {
			view.xuewei[id] = true
		}
		if got := c.Satisfied(view, "24911"); got != step.want {
			t.Errorf("开穴 %v 时 24911 = %v，应为 %v", step.opened, got, step.want)
		}
	}
	// 括号与混排：22821 = (9852&(30045|30088))|16095|16479、22825 = (6900|6901)&6624&10462
	// ——用「全不满足 / 只满足其中一支」核对解析不报错且结果随条件变化。
	view.xuewei = map[string]bool{}
	for _, id := range []string{"22452", "22821", "22825", "22928"} {
		if _, tree := c.condTree[id]; tree && c.Satisfied(view, id) {
			// 这些公式不在经脉域闭包里时没有树；有的话空状态不该满足。
			t.Errorf("空状态不该满足公式 %s", id)
		}
	}
	// 经脉域闭包内的条件树数量级，以及无法求值的占比。
	if c.Stats.Conditions < 300 {
		t.Errorf("条件树只有 %d 棵，偏少", c.Stats.Conditions)
	}
	// 无法求值的只能是 Func 类（奇经百年珍宝的高档门槛：函数 222 的区间判定，
	// 语义不在数据里）；别的类型出现即说明求值器漏了经脉域用到的条件。
	if c.Stats.UnsupportedCount > 80 {
		t.Errorf("无法求值的条件 %d 个，偏多: %v", c.Stats.UnsupportedCount, c.Stats.Unsupported)
	}
	// 其余是建在这些 Func 条件上的公式（公式本身没问题，只是叶子求不了）。公式数
	// 可以多于 Func 条件数——穴位道具（隐脉四件）的使用条件一条公式带两个 Func
	// 叶子（活动开启 + 九阴志事件开启）。
	for kind, n := range c.Stats.UnsupportedByType {
		if kind != "type 19" && kind != "formula" {
			t.Errorf("无法求值的条件里有 %d 个 %s（应只有 type 19 及其公式）: %v", n, kind, c.Stats.Unsupported)
		}
	}
	if c.Stats.UnsupportedByType["type 19"] == 0 || c.Stats.UnsupportedByType["formula"] == 0 {
		t.Errorf("无法求值的条件分布异常（既有 Func 条件、也有建在它上面的公式才对）: %v", c.Stats.UnsupportedByType)
	}
	// 内功容器 / 经脉容器 / 属性比较 / 珍宝记录四类基础条件各找一个样本。
	view.props["jmActCount"] = "3"
	if !c.Satisfied(view, "17368") || c.Satisfied(view, "17369") { // jmActCount == 3 / == 4
		t.Error("属性比较条件异常")
	}
	view.props["CurJingMai"] = "jm_dantian"
	if !c.Satisfied(view, "17632") { // CurJingMai == jm_dantian
		t.Error("串值属性比较异常")
	}
	view.xuewei = map[string]bool{"xw_1301": true}
	if !c.Satisfied(view, "107318") { // XueWeiContainer xw_1301 Level>=1
		t.Error("开穴后应满足 107318")
	}
	// Type 25：阴跷行珍宝记录 MaxHPAdd ≥ 1840。
	if c.Satisfied(view, "110458") {
		t.Error("没有珍宝记录不该满足 110458")
	}
	view.plug["jm_yangqiao\x00MaxHPAdd"] = 1840
	if !c.Satisfied(view, "110458") {
		t.Error("珍宝记录达标应满足 110458")
	}
}

func TestRealTonics(t *testing.T) {
	c := realCatalog(t)
	t1, ok := c.Tonic("qizhen_0101")
	if !ok || t1.JingMai != "jm_dantian" || len(t1.Props) != 1 || t1.Props[0] != "StaAdd" || t1.UsePrice != 10000 || t1.Name != "雪莲子" {
		t.Errorf("雪莲子定义异常: %+v %v", t1, ok)
	}
	if q, _ := c.Tonic("qizhen_0110"); q.UsePrice != 160000 || len(q.UseCondition) != 1 || q.UseCondition[0] != "107318" || len(q.Props) != 2 {
		t.Errorf("菩斯蛇胆定义异常: %+v", q)
	}
	if q, _ := c.Tonic("qizhen_0117"); q.Props[0] != "MaxParryAdd" || q.JingMai != "jm_shoujueyin" {
		t.Errorf("琥珀君王定义异常: %+v", q)
	}
	if got := len(c.TonicsOfMeridian("jm_yinqiao")); got != 2 {
		t.Errorf("阴跷的奇珍 %d 件，应为 2（菩斯蛇胆及其百年）", got)
	}
	// 档值表。
	for _, a := range []struct {
		step int32
		prop string
		want float64
	}{{30, "StaAdd", 30}, {30, "MaxHPAdd", 300}, {30, "MaxMPAdd", 200}, {30, "VaDefAdd", 38},
		{44, "StaAdd", 58}, {75, "MaxHPAdd", 1600}, {220, "MaxParryAdd", 10000}, {220, "PhyUnderstandValue", 100},
		{637, "MaxParryAdd", 3080}, {437, "MagicUnderstandValue", 200}} {
		if got, ok := c.StepValue(a.step, a.prop); !ok || got != a.want {
			t.Errorf("第 %d 档 %s = %v（%v），应为 %v", a.step, a.prop, got, ok, a.want)
		}
	}
	if _, ok := c.StepValue(30, "NoSuchProp"); ok {
		t.Error("不存在的属性不应有档值")
	}

	// 最大档：手太阴·玉蜂浆（qizhen_0104）按穴位数解锁。
	view := newFakeView()
	for _, tc := range []struct {
		opened int
		suiyin int32
		yinzi  int32
	}{
		{0, 15, 30}, {1, 15, 30}, {2, 15, 37}, {3, 20, 45}, {4, 20, 50}, {5, 30, 65}, {6, 40, 80},
	} {
		view.xuewei = map[string]bool{}
		for i := 1; i <= tc.opened; i++ {
			view.xuewei["xw_030"+string(rune('0'+i))] = true
		}
		if got, ok := c.TonicMaxStep(view, "jm_shoutaiyin", "qizhen_0104", TierSuiYin); !ok || got != tc.suiyin {
			t.Errorf("开 %d 穴：碎银档最大档 = %d（%v），应为 %d", tc.opened, got, ok, tc.suiyin)
		}
		if got, ok := c.TonicMaxStep(view, "jm_shoutaiyin", "qizhen_0104", TierYinZi); !ok || got != tc.yinzi {
			t.Errorf("开 %d 穴：银子档最大档 = %d（%v），应为 %d", tc.opened, got, ok, tc.yinzi)
		}
	}
	// 丹田·雪莲子：无条件 15 / 30。
	view = newFakeView()
	if got, _ := c.TonicMaxStep(view, "jm_dantian", "qizhen_0101", TierSuiYin); got != 15 {
		t.Errorf("雪莲子碎银档 = %d，应为 15", got)
	}
	if got, _ := c.TonicMaxStep(view, "jm_dantian", "qizhen_0101", TierYinZi); got != 30 {
		t.Errorf("雪莲子银子档 = %d，应为 30", got)
	}
	// 奇珍的使用条件：菩斯蛇胆要「照海」穴。
	if _, ok := c.Tonic("qizhen_0110"); ok {
		view.xuewei = map[string]bool{}
		if c.Satisfied(view, "qizhen_0110") { // 道具 ID 不是条件 ID，恒假
			t.Fatal("道具 ID 不应被当成条件")
		}
	}
	// 不存在的档位表 / 珍宝：无可用档。
	if _, ok := c.TonicMaxStep(view, "jm_dantian", "qizhen_9999", TierSuiYin); ok {
		t.Error("未知珍宝不应有可用档")
	}
	if steps := c.TonicSteps("jm_shoutaiyin", "qizhen_0104", TierYinZi); len(steps) != 6 || steps[0] != 30 || steps[5] != 80 {
		t.Errorf("玉蜂浆银子档档位表 = %v", steps)
	}
}

func TestRealZhenQi(t *testing.T) {
	c := realCatalog(t)
	z := c.ZhenQiOf()
	for level, want := range map[int32]int32{0: 100000, 1: 89040, 2: 90860, 36: 319340} {
		if got := z.QuotaFor(level); got != want {
			t.Errorf("实力等级 %d 的每日真气配额 = %d，应为 %d", level, got, want)
		}
	}
	if z.DamageRatio != 0.1 || z.LivepointRatio != 0.001 || z.LifepointRatio != 0.01 || z.VIPRatio != 5 || z.RandomMin != 0.8 || z.RandomMax != 1.2 {
		t.Errorf("真气系数异常: %+v", z)
	}
}

func TestNilCatalog(t *testing.T) {
	var c *Catalog
	if _, ok := c.Meridian("jm_dantian"); ok {
		t.Error("nil 目录不应取到经脉")
	}
	if _, ok := c.MeridianByStaticData(41); ok {
		t.Error("nil 目录不应按经脉号取到经脉")
	}
	if real, _ := realCatalog(t).MeridianByStaticData(41); real.ConfigID != "jm_dantian" {
		t.Error("按经脉号取经脉异常")
	}
	if _, ok := c.VarProp(1, 1); ok {
		t.Error("nil 目录不应取到档")
	}
	if _, ok := c.VarPropByNo(101001); ok {
		t.Error("nil 目录不应取到档")
	}
	if _, ok := c.Acupoint("xw_0101"); ok || c.AcupointCount() != 0 || c.OpenRules("ng_x") != nil {
		t.Error("nil 目录穴位访问异常")
	}
	if _, ok := c.Tonic("qizhen_0101"); ok || c.TonicCount() != 0 || c.TonicsOfMeridian("jm_dantian") != nil {
		t.Error("nil 目录奇珍访问异常")
	}
	if _, ok := c.StepValue(30, "StaAdd"); ok {
		t.Error("nil 目录不应有档值")
	}
	if _, ok := c.TonicMaxStep(newFakeView(), "jm_dantian", "qizhen_0101", TierSuiYin); ok {
		t.Error("nil 目录不应有可用档")
	}
	if steps := c.TonicSteps("a", "b", TierSuiYin); steps != nil {
		t.Error("nil 目录档位表应为空")
	}
	if c.Satisfied(newFakeView(), "0") || c.Count() != 0 {
		t.Error("nil 目录访问异常")
	}
	c.EachMeridian(func(*Meridian) bool { t.Error("nil 目录不应遍历"); return false })
	var nilView CondView
	if c.Satisfied(nilView, "0") {
		t.Error("nil 状态不应求值")
	}
	if (ZhenQi{}).QuotaFor(1) != 0 {
		t.Error("空配额表应返回 0")
	}
	if z := c.ZhenQiOf(); z.Quota != nil {
		t.Error("nil 目录真气表应为空")
	}
}

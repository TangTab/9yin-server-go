package jingmai

// realdata_test.go 真实 share 树上的状态机对拍：数据根取 env NINEYIN_DATA_ROOT，
// 否则仓内 testdata（rep 层）；没有经脉表时跳过。锚点出自 2026-11-29 的官服
// 建号抓包（跳过引导-男 / 完整引导-女）。
//
//	go test ./internal/jingmai -run Real -v

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/fivedim"
	"github.com/lizhanyin/9yin-server-go/internal/jingmaidata"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"github.com/lizhanyin/9yin-server-go/internal/neigongdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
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

// realSystem 真实目录的经脉系统（固定时钟 2026-11-23＝官服抓包日，真气日切
// 值 46349）。
func realSystem(t *testing.T) *System {
	t.Helper()
	cat, err := jingmaidata.Load(realRoot(t))
	if err != nil {
		t.Fatalf("装载经脉目录: %v", err)
	}
	if len(cat.Stats.Missing) > 0 {
		t.Fatalf("经脉域的表缺席: %v", cat.Stats.Missing)
	}
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.Local)
	sys := New(cat)
	sys.Now = func() time.Time { return now }
	sys.Rand = func(n int64) int64 { return 0 } // 珍宝随机恒取最小
	return sys
}

// openGuide 引导态：开通 16 脉（全 1 级）、学坐忘功。
func openGuide(t *testing.T, sys *System) *rolestate.RoleState {
	t.Helper()
	st := &rolestate.RoleState{
		NeiGong: []rolestate.NeiGongBook{{ConfigID: "ng_jh_001", StaticData: 1, ItemType: 1002, Level: 1, MaxLevel: 36}},
	}
	for _, m := range rolestate.GuideMeridians {
		if _, err := sys.Open(st, m.ConfigID); err != nil {
			t.Fatalf("开通 %s: %v", m.ConfigID, err)
		}
	}
	return st
}

func TestRealGuideState(t *testing.T) {
	sys := realSystem(t)
	st := openGuide(t, sys)
	if len(st.JingMai) != 16 || TotalLevel(st) != 16 {
		t.Fatalf("引导开通 %d 脉，总等级 %d", len(st.JingMai), TotalLevel(st))
	}
	// 开通 ≠ 激活：引导态没有任何已激活经脉，经脉加成全零。
	if bonus := sys.Bonus(st); len(bonus.Names()) != 0 {
		t.Fatalf("引导态经脉加成 = %v，要零", bonus.Names())
	}
	// 设修炼即自动激活（官服 t=578：设修炼 jm_shoushaoyin 前已有手动激活）。
	if _, err := sys.SetCultivating(st, "jm_shoushaoyin"); err != nil {
		t.Fatalf("设修炼: %v", err)
	}
	if !IsActive(st, "jm_shoushaoyin") || st.JingMaiState.Cur != "jm_shoushaoyin" || st.JingMaiState.Last != "jm_shoushaoyin" {
		t.Fatalf("修炼 / 激活态 = %q %q %v", st.JingMaiState.Cur, st.JingMaiState.Last, st.JingMaiState.Active)
	}
	// 手少阴 1 级档（包 54001）。
	bonus := sys.Bonus(st)
	for name, want := range map[string]float64{"MaxParryAdd": 147, "MinMagicDefAdd": 5, "SpiAdd": 2, "StaAdd": 2, "MaxHPAdd": 85, "MaxMPAdd": 20} {
		if got := bonus.Get(name); got != want {
			t.Errorf("加成 %s = %v，要 %v", name, got, want)
		}
	}
	// 激活 jm_zutaiyang_jin（官服完整引导-女 t=566.68）：MaxHPAdd +81、MaxMPAdd +19、
	// StiDefAdd 13、VaDefAdd 7、MagicHitAdd 4、PhyHitAdd 4。
	if err := sys.Activate(st, "jm_zutaiyang_jin"); err != nil {
		t.Fatalf("激活 jm_zutaiyang_jin: %v", err)
	}
	bonus = sys.Bonus(st)
	if got := bonus.Get("MaxHPAdd"); got != 85+81 {
		t.Errorf("两条激活 MaxHPAdd = %v，要 166", got)
	}
	if got := bonus.Get("StiDefAdd"); got != 13 || bonus.Get("VaDefAdd") != 7 {
		t.Errorf("jm_zutaiyang_jin 加成 StiDefAdd %v VaDefAdd %v", bonus.Get("StiDefAdd"), bonus.Get("VaDefAdd"))
	}
	if bonus.Applied != 2 {
		t.Errorf("applied = %d", bonus.Applied)
	}
	// 五维经脉分量（经 MeridianSource 取值面）：只有手少阴 1 级档带五维行
	//（SpiAdd 2 / StaAdd 2）；足太阳经筋的包没有五维行。
	v, stat := sys.Five(st)
	if v != (fivedim.Values{fivedim.Spi: 2, fivedim.Sta: 2}) || stat.Applied != 2 {
		t.Errorf("五维 = %v %+v", v, stat)
	}
	// 条数上限 3：第 4 条 ErrActLimit；取消一条后可再激活。
	if err := sys.Activate(st, "jm_zuyangming"); err != nil {
		t.Fatalf("第 3 条: %v", err)
	}
	if err := sys.Activate(st, "jm_dantian"); err != ErrActLimit {
		t.Errorf("第 4 条 = %v，要 ErrActLimit", err)
	}
	sys.Deactivate(st, "jm_shoushaoyin")
	if err := sys.Activate(st, "jm_dantian"); err != nil {
		t.Errorf("腾位后激活丹田: %v", err)
	}
	// 丹田 1 级档不带五维行（官服：丹田激活前后五维 Add 不变）；剩下的五维
	// 只有足阳明 1 级档的 StaAdd 2。
	if v, _ := sys.Five(st); v != (fivedim.Values{fivedim.Sta: 2}) {
		t.Errorf("五维 = %v，要 Sta 2（手少阴已取消，丹田无五维行）", v)
	}
}

// TestRealZuoWangGongRules 坐忘功的开穴规则只有一条：20 层开 xw_4101。
func TestRealZuoWangGongRules(t *testing.T) {
	sys := realSystem(t)
	if rules := sys.Cat.OpenRules("ng_jh_001"); len(rules) != 1 || rules[0].Level != 20 || rules[0].XueWei != "xw_4101" {
		t.Fatalf("坐忘功开穴规则 = %v", rules)
	}
	st := &rolestate.RoleState{NeiGong: []rolestate.NeiGongBook{{ConfigID: "ng_jh_001", Level: 1}}}
	for _, level := range []int{1, 19} {
		st.NeiGong[0].Level = level
		if opened := sys.ApplyOpenRules(st); len(opened) != 0 {
			t.Fatalf("坐忘功 %d 层开了 %v", level, opened)
		}
	}
	st.NeiGong[0].Level = 20
	if opened := sys.ApplyOpenRules(st); len(opened) != 1 || opened[0] != "xw_4101" {
		t.Fatalf("坐忘功 20 层开穴 = %v", opened)
	}
	if opened := sys.ApplyOpenRules(st); len(opened) != 0 {
		t.Fatalf("重复应用不该再开: %v", opened)
	}
}

func TestRealCapAndAccrue(t *testing.T) {
	sys := realSystem(t)
	st := openGuide(t, sys)
	if cap := sys.Cap(st, "jm_shoushaoyin"); cap != 9 {
		t.Errorf("无穴位时手少阴层上限 = %d，要 9（第 9 层要穴位）", cap)
	}
	// 逐穴试出第 9 层门槛要的穴位；开掉后上限到 36（下一个穴位门槛）。
	gate9 := ""
	sys.Cat.EachAcupoint(func(a *jingmaidata.Acupoint) bool {
		probe := *st
		probe.JingMaiState = rolestate.JingMaiState{XueWei: []string{a.ConfigID}}
		if sys.Cap(&probe, "jm_shoushaoyin") > 9 {
			gate9 = a.ConfigID
			return false
		}
		return true
	})
	if gate9 == "" {
		t.Fatal("301 个穴位里没有手少阴第 9 层门槛要的那个")
	}
	t.Logf("手少阴第 9 层门槛穴位 = %s", gate9)

	m, _ := sys.Cat.Meridian("jm_shoushaoyin")
	if _, err := sys.SetCultivating(st, "jm_shoushaoyin"); err != nil {
		t.Fatal(err)
	}
	// 新号（实力 0 级）配额 100000；入江湖后实力 1 级 → 89040（官服 ZQPLValue）。
	props := sys.Props(st)
	if props.PLValue != 100000 || props.DayLast != 100000 || props.DayTime != 46349 {
		t.Errorf("新号真气属性 = %+v", props)
	}
	st.JingMaiState.PowerLevel = 1
	if props = sys.Props(st); props.PLValue != 89040 || props.ActLimit != 3 {
		t.Errorf("实力 1 级真气属性 = %+v", props)
	}
	// 1 点真气：进度 1/10528，今日剩余 89039。
	res := sys.Accrue(st, 1)
	if res.Applied != 1 || res.Fill != 1 || res.Total != 10528 || res.QuotaLeft != 89039 {
		t.Errorf("入账 1 点 = %+v", res)
	}
	// 修到 9 层差 1 点、门槛穴位没开：进度停在第 9 层所需量上，Capped。
	// 「满层不再吸纳」：10 点里只有差的那 1 点进进度，其余 9 点退回今日配额。
	row := Row(st, "jm_shoushaoyin")
	row.Level, row.Fill = 9, int(m.LevelOf(9).Total)-1
	res = sys.Accrue(st, 10)
	if !res.Capped || res.Level != 9 || res.Fill != m.LevelOf(9).Total {
		t.Errorf("被穴位门槛挡住 = %+v", res)
	}
	if res.Applied != 1 || res.FromBank != 0 {
		t.Errorf("卡门时只应吸纳差的那 1 点，其余退回 = %+v", res)
	}
	if got := sys.Props(st).DayValue; got != 2 {
		t.Errorf("卡门后今日已得 = %d，要 2（1+1，9 点退回）", got)
	}
	// 已经卡住再入账：一点不扣。
	if res = sys.Accrue(st, 10); res.Applied != 0 || !res.Capped {
		t.Errorf("已卡门再入账应零吸纳 = %+v", res)
	}
	if got := sys.Props(st).DayValue; got != 2 {
		t.Errorf("已卡门再入账不应扣配额：今日已得 = %d，要 2", got)
	}
	// 开穴后放行：升到 10 层。
	if opened, err := sys.OpenXueWei(st, gate9); err != nil || len(opened) != 1 {
		t.Fatalf("开穴 %s: %v %v", gate9, opened, err)
	}
	res = sys.Accrue(st, 10)
	if res.Leveled != true || res.Level != 10 || res.Capped {
		t.Errorf("开穴后入账 = %+v", res)
	}
	if got := sys.Props(st).DayValue; got != 12 {
		t.Errorf("今日已得 = %d，要 12", got)
	}
	// 今日配额用尽后不再吸纳。
	st.JingMaiState.ZhenQiGain = 89040
	if res = sys.Accrue(st, 10); res.Applied != 0 || res.QuotaLeft != 0 {
		t.Errorf("配额用尽 = %+v", res)
	}
}

func TestRealTonic(t *testing.T) {
	sys := realSystem(t)
	st := openGuide(t, sys)
	// 丹田未开穴：玉蜂浆（qizhen_0101）碎银档最大 15、银子档最大 30。
	t.Logf("丹田奇珍: %v", sys.Cat.TonicsOfMeridian("jm_dantian"))
	max, ok := sys.Cat.TonicMaxStep(sys.View(st), "jm_dantian", "qizhen_0101", jingmaidata.TierSuiYin)
	if !ok || max != 15 {
		t.Fatalf("丹田 qizhen_0101 碎银档 = %d %v", max, ok)
	}
	res, err := sys.UseTonic(st, "qizhen_0101", jingmaidata.TierSuiYin, 3)
	if err != nil {
		t.Fatalf("服用: %v", err)
	}
	t.Logf("服用 ×3 = %+v", res)
	if res.MaxStep != 15 || res.Values["StaAdd"] != 1 {
		t.Errorf("结果 = %+v（随机恒最小 → 1）", res)
	}
	if value, ok := TonicValue(st, "jm_dantian", "StaAdd"); !ok || value != 1 {
		t.Errorf("记录 = %d %v", value, ok)
	}
	// 丹田没激活：珍宝效果不进加成。
	if bonus := sys.Bonus(st); bonus.Get("StaAdd") != 0 {
		t.Errorf("丹田未激活却有加成 StaAdd=%v", bonus.Get("StaAdd"))
	}
	if err := sys.Activate(st, "jm_dantian"); err != nil {
		t.Fatal(err)
	}
	if bonus := sys.Bonus(st); bonus.Get("StaAdd") != 1 {
		t.Errorf("丹田激活后加成 StaAdd=%v，要 1", bonus.Get("StaAdd"))
	}
}

// TestRealRonghuiOrderIndependent 融汇升段不受书序影响：15 门带 86 层融汇行
// 的江湖内功里 11 门不自己开照海/申脉；把它们排在开穴那门之前，单遍扫描会
// 在穴还没开时跳过升段（2026-11-29 审查 M1）。两遍后五行 75 层一开穴，
// 前面那门的升段就生效，跷脉上限 180 → 225。
func TestRealRonghuiOrderIndependent(t *testing.T) {
	sys := realSystem(t)
	for _, order := range [][]rolestate.NeiGongBook{
		{{ConfigID: "ng_jh_203", StaticData: realStatic(t, "ng_jh_203"), Level: 75}, {ConfigID: "ng_jh_108", StaticData: realStatic(t, "ng_jh_108"), Level: 86}},
		{{ConfigID: "ng_jh_108", StaticData: realStatic(t, "ng_jh_108"), Level: 86}, {ConfigID: "ng_jh_203", StaticData: realStatic(t, "ng_jh_203"), Level: 75}},
	} {
		st := newState()
		st.NeiGong = order
		for _, id := range []string{"jm_yinqiao", "jm_yangqiao"} {
			if _, err := sys.Open(st, id); err != nil {
				t.Fatal(err)
			}
		}
		Row(st, "jm_yinqiao").Level = 180
		Row(st, "jm_yangqiao").Level = 180
		// 45/90/145 门的其余穴（交信/睛明、地仓/风池）直接开齐，只留 45 门
		//（照海/申脉，由内功开）和 180 门（融汇）给规则。
		if _, err := sys.OpenXueWei(st, "xw_1302", "xw_1303", "xw_1402", "xw_1403"); err != nil {
			t.Fatal(err)
		}
		if cap := sys.Cap(st, "jm_yinqiao"); cap != 45 {
			t.Fatalf("开穴前阴跷上限 = %d，应为 45（L45 门的照海未开，停在 45）", cap)
		}
		opened, raised := sys.ApplyOpenRulesDetailed(st)
		// 五行 75 / 混元 25、75 还开别的穴（xw_0301 等），只断言跷脉两穴。
		for _, id := range []string{"xw_1301", "xw_1401"} {
			if !HasXueWei(st, id) {
				t.Fatalf("书序 %v：%s 未开（开穴 %v）", order[0].ConfigID, id, opened)
			}
		}
		if len(raised) != 2 {
			t.Fatalf("书序 %v：升段 %v，应为照海＋申脉 2 穴", order[0].ConfigID, raised)
		}
		if RonghuiOf(st, "xw_1301") != 2 || RonghuiOf(st, "xw_1401") != 2 {
			t.Fatalf("融汇段异常: %d / %d", RonghuiOf(st, "xw_1301"), RonghuiOf(st, "xw_1401"))
		}
		if cap := sys.Cap(st, "jm_yinqiao"); cap != 225 {
			t.Fatalf("融汇 2 段后阴跷上限 = %d，应为 225", cap)
		}
		if cap := sys.Cap(st, "jm_yangqiao"); cap != 225 {
			t.Fatalf("融汇 2 段后阳跷上限 = %d，应为 225", cap)
		}
		// 幂等
		if o, r := sys.ApplyOpenRulesDetailed(st); len(o) != 0 || len(r) != 0 {
			t.Fatalf("重复应用应无变化: %v %v", o, r)
		}
		// 对照：把融汇清掉 → 180 门过不去，上限回到 180（证明 225 是升段带来的）。
		st.JingMaiState.XueWeiRonghui = nil
		if cap := sys.Cap(st, "jm_yinqiao"); cap != 180 {
			t.Fatalf("无融汇时阴跷上限 = %d，应为 180", cap)
		}
	}
}

// realStatic 真目录里书的 StaticData（neigongdata 目录；存档缺该列时的回退值）。
func realStatic(t *testing.T, configID string) int {
	t.Helper()
	root := strings.TrimSpace(os.Getenv("NINEYIN_DATA_ROOT"))
	if root == "" {
		root = filepath.Join("..", "..", "testdata")
	}
	c, err := neigongdata.Load(root)
	if err != nil {
		t.Skipf("内功目录不可用: %v", err)
	}
	meta, ok := c.BookMetaOf(configID)
	if !ok {
		t.Fatalf("目录无 %s", configID)
	}
	return int(meta.StaticData)
}

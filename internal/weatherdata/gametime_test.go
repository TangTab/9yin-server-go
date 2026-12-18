package weatherdata

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// writeTimeTables 临时数据根下落游戏历要的表：三张时段表＋（可选）天气预设表（空串＝不落这张文件）。
func writeTimeTables(t *testing.T, config, periods, maplist, items string) string {
	t.Helper()
	root := t.TempDir()
	for rel, body := range map[string]string{timeRuleFile: config, periodFile: periods, sceneListFile: maplist, weatherFile: items} {
		if body == "" {
			continue
		}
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

// 真实树的形（客户端 share/rule）：[1] / [3] / [11] 是常规场景的八段，[13] 的时段带目录，
// [300] 是新手场景的五段。
const (
	timeRuleTable = `
// 昼夜天气系统配置
[TimeRule]
StartYear=0
SunDayStart=4
SunDayEnd=9
Year=12
Month=30
Day=12
Hour=6
Minute=50

[GlobleRule]
IsLua=0
`
	periodTable = `
[1]
r=0/1;Born04_time001;
r=2/2;Born04_time002;
r=3/3;Born04_time003;
r=4/5;Born04_time004;
r=6/6;Born04_time005;
r=7/8;Born04_time006;
r=9/9;Born04_time007;
r=10/11;Born04_time008;
TimeCount=8

[3]
r=0/1;Born04_time001;
r=2/2;Born04_time002;
r=3/3;Born04_time003;
r=4/5;Born04_time004;
r=6/6;Born04_time005;
r=7/8;Born04_time006;
r=9/9;Born04_time007;
r=10/11;Born04_time008;
TimeCount=8

[11]
r=0/1;Born04_time001;
r=2/2;Born04_time002;
r=3/3;Born04_time003;
r=4/5;Born04_time004;
r=6/6;Born04_time005;
r=7/8;Born04_time006;
r=9/9;Born04_time007;
r=10/11;Born04_time008;
TimeCount=8

[13]
r=0/1;scene13\Born04_time001;new815,xiyu_fog501
r=2/2;scene13\Born04_time002;new815,xiyu_fog501
r=3/3;scene13\Born04_time003;new915,xiyu_fog001
r=4/5;scene13\Born04_time004;new915
r=6/6;scene13\Born04_time005;new915
r=7/8;scene13\Born04_time006;new915
r=9/9;scene13\Born04_time007;new915
r=10/11;scene13\Born04_time008;new818
TimeCount=8

[300]
r=0/3;clone003_time4;
r=4/5;clone003_time1;
r=6/7;clone003_time2;
r=8/9;clone003_time3;
r=10/11;clone003_time4;
TimeCount=5
`
	sceneListTable = `
//场景列表
[MapList]
1=born04
3=born03
11=school07
13=city01
29=clone003
300=born_single_01
`
)

// TestGameTimeOfficialSamples 官服 m496 子令 2 的 11 条样本（2026-11-10～12-08 五份抓包；
// tmp/gametime/m496samples.py）：年 / 日 / 时辰 / 分按「1601 纪元、1 刻 50 秒、1 时辰 6 刻、
// 1 天 12 时辰、1 月 30 天、1 年 12 月」逐条对上。
func TestGameTimeOfficialSamples(t *testing.T) {
	for _, tc := range []struct {
		unix                  int64
		year, day, hour, part int
	}{
		{1794316969, 10370, 8, 4, 3},
		{1794317019, 10370, 8, 4, 4},
		{1795340985, 10371, 22, 9, 5},
		{1795367188, 10371, 30, 1, 1},
		{1795521631, 10371, 13, 0, 0},
		{1795522744, 10371, 13, 3, 4},
		{1796126919, 10371, 1, 1, 4},
		{1796734738, 10372, 19, 11, 4},
		{1796734795, 10372, 19, 11, 5},
		{1796736102, 10372, 20, 4, 2},
		{1796736633, 10372, 20, 6, 0},
	} {
		got := defaultTimeRule.At(time.Unix(tc.unix, 0))
		if got.Year != tc.year || got.Day != tc.day || got.Hour != tc.hour || got.Minute != tc.part {
			t.Fatalf("unix %d：游戏历 = %d年%d月%d日 %d:%d:%d，want 年 %d 日 %d 时辰 %d 分 %d",
				tc.unix, got.Year, got.Month, got.Day, got.Hour, got.Minute, got.Second, tc.year, tc.day, tc.hour, tc.part)
		}
	}
	// 月与分内秒：队伍包同一条的 m2 值 13441208338129 毫秒（20:58:58.129）＝ 10372 年 4 月 19 日。
	got := defaultTimeRule.At(time.UnixMilli(13441208338129 - FileTimeEpochMs))
	if got.Month != 4 || got.Second != 38 {
		t.Fatalf("月 / 分内秒 = %d / %d，want 4 / 38", got.Month, got.Second)
	}
	// 与机器时区无关：同一时刻换一个 Location 算出来一样。
	beijing := time.FixedZone("cst", 8*3600)
	here := defaultTimeRule.At(time.Unix(1796734738, 0).In(beijing))
	there := defaultTimeRule.At(time.Unix(1796734738, 0).In(time.FixedZone("x", -7*3600-1800)))
	if here != there || here.Day != 19 {
		t.Fatalf("游戏历随时区变了：%+v vs %+v", here, there)
	}
}

// TestPeriodAt 场景资源名 → maplist 场景号 → 时段表：此刻的时段与结束时刻。
func TestPeriodAt(t *testing.T) {
	c := LoadRoot(writeTimeTables(t, timeRuleTable, periodTable, sceneListTable, ""))
	if c.TimeRule() != defaultTimeRule {
		t.Fatalf("表里的规则 = %+v，want %+v", c.TimeRule(), defaultTimeRule)
	}
	// 队伍包：born03 20:58:58 → time008（时辰 10–11），21:00:00 日界换段；21:21:42 → time004。
	for _, tc := range []struct {
		unix     int64
		resource string
		period   Period
		endUnix  int64
	}{
		{1796734738, "born03", Period{10, 11, "Born04_time008", ""}, 1796734800},
		{1796736102, "Born03", Period{4, 5, "Born04_time004", ""}, 1796736600},
		{1796734738, "school07", Period{10, 11, "Born04_time008", ""}, 1796734800},
		{1796734738, "born_single_01", Period{10, 11, "clone003_time4", ""}, 1796734800},
		{1796734800, "city01", Period{0, 1, `scene13\Born04_time001`, "new815,xiyu_fog501"}, 1796735400}, // 第三列原样
	} {
		p, end, ok := c.PeriodAt(tc.resource, time.Unix(tc.unix, 0))
		if !ok || p != tc.period || end.Unix() != tc.endUnix {
			t.Fatalf("%s @ %d：时段 = %+v %v %v，want %+v %d（maplist %v；时段表节 %d 个，[1] = %v）",
				tc.resource, tc.unix, p, end, ok, tc.period, tc.endUnix, c.sceneIDs, len(c.periods), c.periods[1])
		}
	}
	// 查不到：不在 maplist；maplist 有号但时段表没节；没给资源名。
	for _, resource := range []string{"nowhere", "clone003", "", "   "} {
		if _, _, ok := c.PeriodAt(resource, time.Unix(1796734738, 0)); ok {
			t.Fatalf("%q 不该有时段", resource)
		}
	}
	// 表缺席：规则给缺省、场景没有时段；没装载过的目录同样。
	bare := LoadRoot(writeTimeTables(t, "", "", "", ""))
	if bare.TimeRule() != defaultTimeRule {
		t.Fatalf("缺表的规则 = %+v", bare.TimeRule())
	}
	if _, _, ok := bare.PeriodAt("born03", time.Unix(1796734738, 0)); ok {
		t.Fatal("没有 maplist 不该有时段")
	}
	var nilCatalog *Catalog
	if nilCatalog.TimeRule() != defaultTimeRule {
		t.Fatal("nil 目录的规则应给缺省")
	}
	if _, _, ok := nilCatalog.PeriodAt("born03", time.Now()); ok {
		t.Fatal("nil 目录不该有时段")
	}
	if rule := (&Catalog{}).TimeRule(); rule != defaultTimeRule {
		t.Fatalf("没装载过的目录规则 = %+v", rule)
	}
	// 规则读表：分改成 100 秒——刻的边界跟着变（20:58:58 落在时辰 5 分 38 秒），时段结束按
	// 新刻长算（一天的日界不变，还是现实整点）。
	slow := LoadRoot(writeTimeTables(t, "[TimeRule]\nYear=12\nMonth=30\nDay=12\nHour=6\nMinute=100\n", periodTable, sceneListTable, ""))
	if got := slow.TimeRule().At(time.Unix(1796734738, 0)); got.Second != 38 || got.Minute != 5 || got.Hour != 5 {
		t.Fatalf("100 秒一刻：时辰 / 分 / 分内秒 = %d / %d / %d，want 5 / 5 / 38", got.Hour, got.Minute, got.Second)
	}
	if p, end, ok := slow.PeriodAt("born03", time.Unix(1796734738, 0)); !ok || p != (Period{4, 5, "Born04_time004", ""}) || end.Unix() != 1796734800 {
		t.Fatalf("100 秒一刻的时段 = %+v %v %v", p, end, ok)
	}
}

// TestLoadRealRootPeriods 真实树（NINEYIN_WEATHER_ROOT 指向带 share 的数据根）：三张表都在、
// 队伍包三个场景的时段与抓包一致。
func TestLoadRealRootPeriods(t *testing.T) {
	root := os.Getenv("NINEYIN_WEATHER_ROOT")
	if root == "" {
		t.Skip("设 NINEYIN_WEATHER_ROOT 指向带 share 的数据根")
	}
	c := LoadRoot(root)
	t0 := time.Unix(1796734738, 0) // 2026-12-08 20:58:58（北京）
	for resource, want := range map[string]Period{
		"born03":         {10, 11, "Born04_time008", ""},
		"school07":       {10, 11, "Born04_time008", ""},
		"born_single_01": {10, 11, "clone003_time4", ""},
	} {
		p, end, ok := c.PeriodAt(resource, t0)
		if !ok || p != want || end.Unix() != 1796734800 {
			t.Fatalf("%s：时段 = %+v %v %v，want %+v", resource, p, end, ok, want)
		}
	}
	// 「时间与马车跨场景」包（2026-12-17，7074 线）两次进场的 m496：born02 21:32:19 在 time005
	// （剩 161 秒）、school03 21:46:43 在 time007（剩 198 秒）。
	for _, tc := range []struct {
		resource string
		at       int64
		want     Period
		end      int64
	}{
		{"born02", 1797514339, Period{6, 6, "Born04_time005", ""}, 1797514500},
		{"school03", 1797515203, Period{9, 9, "Born04_time007", ""}, 1797515400},
	} {
		p, end, ok := c.PeriodAt(tc.resource, time.Unix(tc.at, 0))
		if !ok || p != tc.want || end.Unix() != tc.end {
			t.Fatalf("%s：时段 = %+v %v %v，want %+v 到 %d", tc.resource, p, end, ok, tc.want, tc.end)
		}
	}
	if len(c.periods) < 100 || len(c.sceneIDs) < 150 {
		t.Fatalf("真实树：时段表 %d 节、maplist %d 个资源名", len(c.periods), len(c.sceneIDs))
	}
	// 配了天气的地图：时段表第三列是天气预设表的节名。真实树里 scene12–15 / 20–23 八张认得
	// （school13 配的 sh01301–03 预设表里没有，不算）；其余场景都没配。
	var configured []string
	for name := range c.sceneIDs {
		if c.SceneWeatherConfigured(name) {
			configured = append(configured, name)
		}
	}
	if len(configured) != 8 {
		t.Fatalf("真实树配了天气的地图 = %d 张 %v，want 8（scene12–15 / 20–23）", len(configured), configured)
	}
	p, _, _ := c.PeriodAt("scene12", t0) // 20:58:58 → scene12\Born04_time008：晚上小雨 / 晚上暴雨 / 暴雨 / 夜晚闪电
	if got := c.PeriodWeather(p); len(got) != 4 || got[0].Key != "beiyuan_rain501" || got[1].Key != "beiyuan_rain502" ||
		got[3].Key != "new818" || got[3].Type != 17 || got[3].TXID != "heavy_lightning" || got[0].TXID != "light_rain,light_smoke" {
		t.Fatalf("scene12 time008 的候选 = %v", got)
	}
	if got := c.PeriodWeather(Period{0, 1, "scene12\\Born04_time007", ""}); got != nil || c.SceneWeatherConfigured("school13") || c.SceneWeatherConfigured("born03") {
		t.Fatalf("没配的段 / 预设表里没有的节 / 没配的图：%v %v %v", got, c.SceneWeatherConfigured("school13"), c.SceneWeatherConfigured("born03"))
	}
	t.Logf("真实树：规则 %+v、时段表 %d 节、maplist %d 个资源名、配了天气的地图 %v", c.TimeRule(), len(c.periods), len(c.sceneIDs), configured)
}

// TestSceneWeatherConfigured 时段表第三列＝这一时段的天气候选（预设表的节名，重复出现＝加权）：
// 逐个查目录、表里没有的节名丢掉；配过天气的地图才按配置走。
func TestSceneWeatherConfigured(t *testing.T) {
	items := "[tq905]\ntxid=middling_snow,middling_smoke\ntype=5\nPara=Middling_snow_001\n"
	periods := "[3]\nr=0/1;Born04_time001;\nr=2/11;Born04_time002;light_rain,tq905,nosuch,light_rain\n" +
		"[11]\nr=0/1;Born04_time001;nosuch,other\nr=2/11;Born04_time002;tq905\n" +
		"[13]\nr=0/11;scene13\\Born04_time001;nosuch\n"
	c := LoadRoot(writeTimeTables(t, timeRuleTable, periods, sceneListTable, items))
	t0 := time.Unix(1796734738, 0) // 时辰 11
	// 候选：内建别名与表节都认，顺序与重复照配置（加权），查不到的丢掉。
	p, _, ok := c.PeriodAt("born03", t0)
	if got := c.PeriodWeather(p); !ok || len(got) != 3 || got[0].Key != "light_rain" || got[1].Key != "tq905" ||
		got[2].Key != "light_rain" || got[1].Type != 5 || got[1].TimeID != "Middling_snow_001" || got[0].Type != 1 {
		t.Fatalf("born03 time002 的候选 = %v（ok=%v）", got, ok)
	}
	// 没配的段 / 空结构 / nil 目录：没有候选。
	if p0, _, _ := c.PeriodAt("born03", time.Unix(1796734800, 0)); p0.Weather != "" || c.PeriodWeather(p0) != nil || c.PeriodWeather(Period{}) != nil {
		t.Fatalf("没配的段 = %+v，候选 %v / %v", p0, c.PeriodWeather(p0), c.PeriodWeather(Period{}))
	}
	// 配过天气的地图：born03（一段）、school07（time002 那段认得，time001 那段全是表里没有的节）；
	// city01 只配了表里没有的节、born_single_01 没配——都照旧（随机轮换）。
	for resource, want := range map[string]bool{"born03": true, "Born03": true, "school07": true, "city01": false, "born_single_01": false, "nowhere": false, "": false} {
		if got := c.SceneWeatherConfigured(resource); got != want {
			t.Fatalf("%q 配过天气 = %v，want %v", resource, got, want)
		}
	}
	// school07 的 time001：配了但预设表里没有 → 这一段没有候选（按晴天）。
	p11, _, _ := c.PeriodAt("school07", time.Unix(1796734800, 0))
	if p11.Weather != "nosuch,other" || c.PeriodWeather(p11) != nil {
		t.Fatalf("school07 time001 = %+v，候选 %v", p11, c.PeriodWeather(p11))
	}
	var nilCatalog *Catalog
	if nilCatalog.SceneWeatherConfigured("born03") || nilCatalog.PeriodWeather(Period{Weather: "clear"}) != nil {
		t.Fatal("nil 目录不该有配置的天气")
	}
}

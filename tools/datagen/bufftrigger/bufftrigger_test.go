package bufftrigger

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	tables "github.com/lizhanyin/9yin-server-go/internal/bufftrigger"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
	"github.com/lizhanyin/9yin-server-go/internal/skilldesc"
)

// bufftrigger_test.go 生成器：状态描述 → 行（挂哪个状态、冷却状态、逐级 / 全等级）、配置来的
// 招式行、产物回读。取值面用闭包现搭，不读真实数据根。

type fakeBuff struct {
	life    int
	lives   map[int]int // 逐级时长（有时优先于 life）
	visible bool
	event   int
	overlay int // 叠加上限
	harm    bool // IsDamage：状态栏当负面显示的
}

// fixture 一个小的状态世界：上清无极功式的族（载体 + 两个效果状态 + 两个冷却状态）。
func fixture(t *testing.T) (*gen, map[string]fakeBuff) {
	t.Helper()
	defs := map[string]fakeBuff{
		"buf_ng_t_001":     {visible: true, event: 7},
		"buf_ng_t_001_1":   {life: 6000, visible: true},
		"buf_ng_t_001_2":   {life: 10000, visible: true},
		"buf_ng_t_001_cd":  {visible: true, lives: map[int]int{1: 200000, 2: 150000}},
		"buf_ng_t_001_cd2": {life: 15000},
		"buf_shared_01":    {life: 5000, visible: true},
		"buf_dup_a":        {life: 5000, visible: true},
		"buf_dup_b":        {life: 5000, visible: true},
		"buf_CS_t_x01":     {life: 8000, visible: true},
		"buf_other":        {life: 3000, visible: true, event: 3},
	}
	ids := make([]string, 0, len(defs))
	for id := range defs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	g := newGen(ids)
	g.defOf = func(id string, level int) (skilldata.BuffDefinition, bool) {
		d, ok := defs[id]
		if !ok {
			return skilldata.BuffDefinition{}, false
		}
		life := d.life
		if d.lives != nil { // 逐级有时长的（冷却状态）
			life = d.lives[level]
		}
		return skilldata.BuffDefinition{Visible: d.visible, LifeTimeMS: life, EventProcess: d.event, OverlayCount: d.overlay, IsDamage: d.harm}, true
	}
	g.eventful = func(id string, levels int) bool { return defs[id].event != 0 }
	g.config = func(yield func(string, int, []configRow)) {}
	g.names = map[string]string{"buf_ng_t_001": "上清无极功", "buf_ng_t_001_1": "金丹渡劫", "buf_ng_t_001_2": "破盾",
		"buf_ng_t_001_cd": "丹气过盛", "buf_ng_t_001_cd2": "金丹回气", "buf_shared_01": "中毒", "buf_dup_a": "震伤", "buf_dup_b": "震伤"}
	for id, name := range g.names {
		g.byName[name] = append(g.byName[name], id)
	}
	g.descs = map[string]map[int]string{
		"buf_ng_t_001": {
			0: `<font color="#f9fc00">上清无极功</font><br/><font color="#FF3030">金丹渡劫</font>：气血低于30%时受到攻击，在6秒内快速恢复30%的最大气血值`,
			1: `<font color="#f9fc00">上清无极功</font><br/><font color="#FF3030">金丹渡劫</font>：气血低于30%时受到攻击，在6秒内快速恢复30%的最大气血值，200秒冷却<br/><font color="#FF3030">上清无极</font>：扶摇步法起跳速度+3`,
			2: `<font color="#f9fc00">上清无极功</font><br/><font color="#FF3030">金丹渡劫</font>：气血低于30%时受到攻击，在5秒内快速恢复30%的最大气血值，150秒冷却<br/><font color="#FF3030">上清无极</font>：扶摇步法起跳速度+4`,
		},
		"buf_other": {
			1: `<font color="#f9fc00">引劲</font><br/>攻击命中时有15%几率使目标陷入“中毒”状态，持续8秒`,
			2: `<font color="#f9fc00">引劲</font><br/>攻击命中时有15%几率使目标陷入“中毒”状态，持续8秒`,
		},
	}
	return g, defs
}

func rowsOf(rows []tables.Trigger, id string) []tables.Trigger {
	var out []tables.Trigger
	for _, r := range rows {
		if r.ID == id {
			out = append(out, r)
		}
	}
	return out
}

// 各等级冷却不同 → 逐级落行、每级先一行标记；冷却状态按文本的秒数对族里的 _cd（200 秒是
// 「丹气过盛」）；0 级总述不落行；属性行只进审计。
func TestBuildPerLevelWithCooldownState(t *testing.T) {
	g, _ := fixture(t)
	rows, stats := g.build()
	got := rowsOf(rows, "buf_ng_t_001")
	if len(got) != 4 { // 标记 + 行，两级
		t.Fatalf("应 2 级各一行标记一行触发，得 %d: %+v", len(got), got)
	}
	for i, want := range []struct{ level, cdms int }{{1, 200000}, {2, 150000}} {
		marker, row := got[i*2], got[i*2+1]
		if marker.Event != "*" || marker.Enabled || marker.Level != want.level {
			t.Errorf("等级 %d 的标记行不对: %+v", want.level, marker)
		}
		if !row.Enabled || row.Event != "behit" || row.Level != want.level || row.Cond != "hp<30" || row.Chance != 100 || row.Why != "" {
			t.Errorf("等级 %d 的行不对: %+v", want.level, row)
		}
		if row.Add != "buf_ng_t_001_1" || row.CD != "buf_ng_t_001_cd" || row.CDMS != want.cdms || row.Target != "self" || row.Source != "desc" {
			t.Errorf("等级 %d 应挂「金丹渡劫」、冷却挂「丹气过盛」: %+v", want.level, row)
		}
		if row.Heal != "" || row.MP != "" {
			t.Errorf("点名了状态，数值由状态带，不取描述里的直接回复: %+v", row)
		}
	}
	if stats.carriers != 2 || stats.carriersWithRows != 2 || stats.notEventful != 0 {
		t.Errorf("统计不对: %+v", stats)
	}
	if n := stats.noEvent["没有触发词（属性 / 被动）"]; n != 2 {
		t.Errorf("「上清无极」属性行两级各一条只进审计: %d", n)
	}
}

// 各等级相同 → 一行 Level=0；引号里的状态名族里没有，对全表唯一的同名状态；hit 的对手方是受击者。
func TestBuildLevelZeroAndNameLookup(t *testing.T) {
	g, _ := fixture(t)
	rows, _ := g.build()
	got := rowsOf(rows, "buf_other")
	if len(got) != 1 {
		t.Fatalf("应一行全等级行，得 %d: %+v", len(got), got)
	}
	row := got[0]
	if row.Level != 0 || row.Event != "hit" || row.Chance != 15 || row.Add != "buf_shared_01" || row.Target != "victim" || !row.Enabled || row.Word != "中毒" {
		t.Fatalf("行不对: %+v", row)
	}
}

func TestResolveState(t *testing.T) {
	g, _ := fixture(t)
	// 族内按显示名。
	if id, why := g.resolveState("buf_ng_t_001", "金丹渡劫", false, 1); id != "buf_ng_t_001_1" || why != "" {
		t.Errorf("族内: %q %q", id, why)
	}
	// 族里两个同名：定不了是哪个。
	g.names["buf_ng_t_001_2"] = "金丹渡劫"
	if id, why := g.resolveState("buf_ng_t_001", "金丹渡劫", false, 1); id != "" || !strings.Contains(why, "在族里对上几个状态") {
		t.Errorf("族里重名: %q %q", id, why)
	}
	g.names["buf_ng_t_001_2"] = "破盾"
	// 族里对不上：全表唯一。
	if id, why := g.resolveState("buf_other", "中毒", true, 1); id != "buf_shared_01" || why != "" {
		t.Errorf("全表唯一: %q %q", id, why)
	}
	// 重名对不上；名字对不上。
	if id, why := g.resolveState("buf_other", "震伤", true, 1); id != "" || !strings.Contains(why, "重名") {
		t.Errorf("重名: %q %q", id, why)
	}
	if id, why := g.resolveState("buf_other", "不存在", true, 1); id != "" || !strings.Contains(why, "对不上状态") {
		t.Errorf("对不上: %q %q", id, why)
	}
	// 冷却状态不当效果状态。
	if id, _ := g.resolveState("buf_ng_t_001", "丹气过盛", true, 1); id != "" {
		t.Errorf("冷却状态不该被点名挂上: %q", id)
	}
	// 族的根：buf_ng_t_001_cd2 的族是 buf_ng_t_001 一族。
	if fam := g.family("buf_ng_t_001_cd2"); len(fam) != 5 || fam[0] != "buf_ng_t_001" {
		t.Errorf("族: %v", fam)
	}
	// 载体自己不是挂上去的状态：描述点名的名字常常就是常驻被动机自己的显示名——族里同名的
	// 那一个才是它（buf_CS_by_xlxf05「招架成功后，自身获得“五岳排山惊天势”状态」→ _1）。
	g.names["buf_other"], g.names["buf_shared_01"] = "五岳排山惊天势", "五岳排山惊天势"
	g.byName["五岳排山惊天势"] = []string{"buf_other", "buf_shared_01"}
	if id, why := g.resolveState("buf_other", "五岳排山惊天势", true, 1); id != "buf_shared_01" || why != "" {
		t.Errorf("同名的取族内那一个、不取载体: %q %q", id, why)
	}
	// 族里只有载体自己对得上、全表也只有它：关着写明（buf_6nei_lcwh_zj_01「壮怀激烈」）。
	g.names["buf_shared_01"] = "中毒"
	g.byName["五岳排山惊天势"] = []string{"buf_other"}
	if id, why := g.resolveState("buf_other", "五岳排山惊天势", true, 1); id != "" || !strings.Contains(why, "只对上载体自己") {
		t.Errorf("只对上载体自己不该挂: %q %q", id, why)
	}
	// mind_ 孪生也是载体，不当状态。
	g.names["mind_buf_ng_t_001"] = "上清无极功"
	if id, why := g.resolveState("mind_buf_ng_t_001", "上清无极功", true, 1); id != "" || !strings.Contains(why, "只对上载体自己") {
		t.Errorf("mind_ 孪生不当状态: %q %q", id, why)
	}
}

// row 的三道闸：没点名的状态只在句子像挂状态时才拿族里唯一的候选顶（只说属性变化的照样关着）；
// 逐级行不带 EventProcess 的载体不入表；配置来的行几率必中。
func TestRowGuards(t *testing.T) {
	g, defs := fixture(t)
	defs["buf_solo"] = fakeBuff{visible: true, event: 11}
	defs["buf_solo_1"] = fakeBuff{life: 5000, visible: true}
	g.ids = append(g.ids, "buf_solo", "buf_solo_1")
	g.known["buf_solo"], g.known["buf_solo_1"] = true, true
	g.names["buf_solo"] = "破防"
	g.descs["buf_solo"] = map[int]string{1: `<font color="#f9fc00">破防</font><br/>格挡成功时降低目标8%内功防御`}
	g.descs["buf_flat"] = map[int]string{1: `<font color="#f9fc00">没有事件包</font><br/>被攻击时回复10点气血`}
	rows, _ := g.build()
	got := rowsOf(rows, "buf_solo")
	if len(got) != 1 || got[0].Add != "" || got[0].Enabled || got[0].Why != "挂哪个状态定不了" {
		t.Fatalf("只说属性变化的不拿族里唯一的状态顶: %+v", got)
	}
	if got := rowsOf(rows, "buf_flat"); len(got) != 0 {
		t.Fatalf("逐级行不带 EventProcess 的载体不入表: %+v", got)
	}
	// 配置来的行几率必中（0 是「提了没给数值」，永远不中）。
	g.config = func(yield func(string, int, []configRow)) {
		yield("CS_t_z", 1, []configRow{{add: "buf_CS_t_x01", source: "config"}})
	}
	rows, _ = g.build()
	if got := rowsOf(rows, "CS_t_z"); len(got) != 1 || got[0].Chance != 100 || !got[0].Enabled {
		t.Fatalf("配置来的行几率必中: %+v", got)
	}
	// 挂得上的才开：状态没有时长、又不叠层的（引擎不挂）关着写明；没时长但叠层的照开。
	defs["buf_perm"], defs["buf_perm_1"] = fakeBuff{visible: true, event: 12}, fakeBuff{visible: true}
	defs["buf_stack"], defs["buf_stack_1"] = fakeBuff{visible: true, event: 13}, fakeBuff{visible: true, overlay: 5}
	g.ids = append(g.ids, "buf_perm", "buf_perm_1", "buf_stack", "buf_stack_1")
	for _, id := range []string{"buf_perm", "buf_perm_1", "buf_stack", "buf_stack_1"} {
		g.known[id] = true
	}
	g.names["buf_perm"], g.names["buf_perm_1"] = "山", "山"
	g.names["buf_stack"], g.names["buf_stack_1"] = "花落", "花落"
	g.descs["buf_perm"] = map[int]string{1: `<font color="#f9fc00">山势</font><br/>招架成功时，自身获得“山”状态`}
	g.descs["buf_stack"] = map[int]string{1: `<font color="#f9fc00">花落</font><br/>每次受到攻击可获得一层“花落”状态`}
	rows, _ = g.build()
	if got := rowsOf(rows, "buf_perm"); len(got) != 1 || got[0].Enabled || got[0].Why != "状态没有时长、也不叠层，挂不上" || got[0].Add != "buf_perm_1" {
		t.Fatalf("挂不上的状态要关着写明: %+v", got)
	}
	if got := rowsOf(rows, "buf_stack"); len(got) != 1 || !got[0].Enabled || got[0].Add != "buf_stack_1" {
		t.Fatalf("没时长但叠层的照开: %+v", got)
	}
}

// 没点名的状态：族里只有一个可见、有时长的候选就是它；冷却状态按 LifeTime 对秒数，对不上
// 且有几个候选就不挂（只记 CDMS）。
func TestSoleStateAndCooldown(t *testing.T) {
	g, defs := fixture(t)
	if id := g.soleState("buf_ng_t_001", 1); id != "" {
		t.Errorf("族里有两个候选不该定: %q", id)
	}
	defs["buf_ng_t_001_2"] = fakeBuff{visible: false} // 破盾不可见：只剩金丹渡劫
	if id := g.soleState("buf_ng_t_001", 1); id != "buf_ng_t_001_1" {
		t.Errorf("唯一候选: %q", id)
	}
	if cd := g.cdOf("buf_ng_t_001", 1, 15000); cd != "buf_ng_t_001_cd2" {
		t.Errorf("15 秒对「金丹回气」: %q", cd)
	}
	if cd := g.cdOf("buf_ng_t_001", 1, 9999); cd != "" {
		t.Errorf("对不上又有几个候选就不挂: %q", cd)
	}
	if cd := g.cdOf("buf_other", 1, 5000); cd != "" {
		t.Errorf("族里没有冷却状态: %q", cd)
	}
}

// 三个新列：条件点名的自身状态对成 buff:<状态号>（对不上的按原文关着）；触发短语上的计次落
// Count；打来的那一击的伤害系落 dmg:N。Count 要进产物、回读也对得上。
func TestCondStateCountAndDmg(t *testing.T) {
	g, defs := fixture(t)
	defs["buf_cond"], defs["buf_cond_1"] = fakeBuff{visible: true, event: 21}, fakeBuff{life: 8000, visible: true}
	defs["buf_cnt"], defs["buf_dmg"] = fakeBuff{visible: true, event: 22}, fakeBuff{visible: true, event: 23}
	g.ids = append(g.ids, "buf_cond", "buf_cond_1", "buf_cnt", "buf_dmg")
	for _, id := range []string{"buf_cond", "buf_cond_1", "buf_cnt", "buf_dmg"} {
		g.known[id] = true
	}
	g.names["buf_cond_1"] = "天"
	g.descs["buf_cond"] = map[int]string{
		1: `<font color="#f9fc00">条件</font><br/>自身处于“天”时，招架成功则获得“金丹渡劫”状态`,
		2: `<font color="#f9fc00">条件</font><br/>处于“不存在”状态时受到攻击，回复自身5%内力`,
	}
	g.descs["buf_cnt"] = map[int]string{1: `<font color="#f9fc00">计</font><br/>7次出招后，则进入“中毒”状态（回气时间24秒）`}
	g.descs["buf_dmg"] = map[int]string{1: `<font color="#f9fc00">伤害系</font><br/>被刚伤害攻击时，回复1000点气血（90秒内只能触发一次）`}
	rows, _ := g.build()
	got := rowsOf(rows, "buf_cond")
	if len(got) != 4 { // 逐级不同：每级一行标记一行触发
		t.Fatalf("应 2 级各一行标记一行触发，得 %d: %+v", len(got), got)
	}
	if r := got[1]; !r.Enabled || r.Event != "parry" || r.Cond != tables.CondBuff+"buf_cond_1" || r.Add != "buf_ng_t_001_1" || r.Why != "" {
		t.Errorf("条件点名的自身状态对成 buff:，效果状态照挂: %+v", r)
	}
	if r := got[3]; r.Enabled || r.Event != "behit" || r.Why != "带条件：自身存在“不存在”" || r.MP != "5%max" {
		t.Errorf("对不上的按原文关着: %+v", r)
	}
	if got := rowsOf(rows, "buf_cnt"); len(got) != 1 || !got[0].Enabled || got[0].Count != 7 || got[0].Event != "cast" || got[0].Add != "buf_shared_01" {
		t.Errorf("计次落 Count: %+v", got)
	}
	if got := rowsOf(rows, "buf_dmg"); len(got) != 1 || !got[0].Enabled || got[0].Cond != tables.CondDmg+"1" || got[0].Heal != "1000" || got[0].CDMS != 90000 {
		t.Errorf("伤害系落 dmg:1: %+v", got)
	}
	// 渲染 → 服务端装载器回读：Count 带出来了。
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "ini", "Skill"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "ini", "Skill", tables.TriggerFile), render(rowsOf(rows, "buf_cnt")), 0o644); err != nil {
		t.Fatal(err)
	}
	cat, err := tables.Load(root)
	if err != nil {
		t.Fatalf("回读: %v", err)
	}
	if back := cat.For("buf_cnt", 1, "cast"); len(back) != 1 || !sameRow(back[0], rowsOf(rows, "buf_cnt")[0]) {
		t.Errorf("回读的行与生成的不符: %+v", back)
	}
}

// 配置来的招式行：伤害行点名的开着（缺省：命中、挂给受击者、几率 100）；同名状态行带着自己的对象 /
// 事件 / 条件 / 几率与依据原文；各等级相同的落一行。
func TestConfigSkillRows(t *testing.T) {
	g, _ := fixture(t)
	g.config = func(yield func(string, int, []configRow)) {
		for level := 1; level <= 3; level++ {
			yield("CS_t_x", level, []configRow{{add: "buf_CS_t_x01", addLevel: 6, source: "config"}})
		}
		yield("CS_t_y", 1, []configRow{{add: "buf_shared_01", addLevel: 2, source: "config"},
			{add: "buf_CS_t_x01", source: "config-name", target: skilldesc.TargetSelf, event: tables.EventCast,
				chance: 30, cond: tables.CondCrit, word: "同名", clause: "依据"}})
	}
	rows, stats := g.build()
	x := rowsOf(rows, "CS_t_x")
	if len(x) != 1 || x[0].Level != 0 || x[0].Add != "buf_CS_t_x01" || x[0].AddLevel != 6 || x[0].Target != "victim" || !x[0].Enabled || x[0].Source != "config" || x[0].Event != "hit" || x[0].Chance != 100 {
		t.Fatalf("三级相同的伤害行落一行全等级: %+v", x)
	}
	y := rowsOf(rows, "CS_t_y")
	if len(y) != 2 || y[0].Add != "buf_shared_01" || y[0].AddLevel != 2 || !y[0].Enabled || y[0].Level != 0 {
		t.Fatalf("伤害行: %+v", y)
	}
	if z := y[1]; !z.Enabled || z.Source != "config-name" || z.Target != "self" || z.Event != "cast" || z.Chance != 30 || z.Cond != "crit" || z.Why != "" ||
		z.Word != "同名" || z.Clause != "依据" {
		t.Fatalf("同名状态行带着自己的对象 / 事件 / 条件 / 几率与依据: %+v", z)
	}
	if stats.skillRows != 5 || len(stats.why) != 0 {
		t.Errorf("统计: %+v", stats)
	}
}

// 产物 → 装载器回读：逐字段一致；逐级的载体在高等级只认自己的行，描述没写到的等级回落。
func TestRenderRoundTrip(t *testing.T) {
	g, _ := fixture(t)
	rows, _ := g.build()
	root := t.TempDir()
	dir := filepath.Join(root, "ini", "Skill")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	data := render(rows)
	if err := os.WriteFile(filepath.Join(dir, tables.TriggerFile), data, 0o644); err != nil {
		t.Fatal(err)
	}
	cat, err := tables.LoadProduct(root)
	if err != nil {
		t.Fatalf("回读: %v\n%s", err, data)
	}
	if v := verify(root, rows, 3, 2); len(v.Failures) > 0 {
		t.Fatalf("verify: %v\n%s", v.Failures, data)
	}
	// 等级 3（描述只到 2 级）：回落到 2 级的行。
	all := cat.All("buf_ng_t_001", 3)
	if len(all) != 1 || all[0].CDMS != 150000 || all[0].CD != "buf_ng_t_001_cd" || !all[0].Enabled {
		t.Fatalf("等级 3 应回落 2 级: %+v", all)
	}
	if all := cat.All("buf_ng_t_001", 2); len(all) != 1 || all[0].CDMS != 150000 {
		t.Fatalf("等级 2 只认自己的行: %+v", all)
	}
	if all := cat.All("buf_other", 9); len(all) != 1 || all[0].Add != "buf_shared_01" {
		t.Fatalf("全等级行: %+v", all)
	}
	if v := verify(root, rows, 3, 1); len(v.Failures) == 0 {
		t.Fatal("标记数不对应报失败")
	}
	for _, want := range []string{`Cond="hp&lt;30"`, `Add="buf_ng_t_001_1"`, `CD="buf_ng_t_001_cd"`, `Target="victim"`, `Event="*" Enabled="0"`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("产物缺 %s", want)
		}
	}
}

// parseText：最长已知 ID 当前缀（buf_a_1 的 0 级不是 buf_a 的 1 级）；占位行跳过；套路状态的 _0 尾缀。
func TestParseText(t *testing.T) {
	g := newGen([]string{"buf_a", "buf_a_1", "buf_b"})
	g.parseText([]byte("buf_a=甲\nbuf_b=buf_b\ndesc_buf_a_1_0=乙的 0 级\ndesc_buf_a_1=甲的 1 级\ndesc_buf_b_3_0=丙的 3 级\ndesc_other_1=不是 buff 的键\n"))
	if g.names["buf_a"] != "甲" || g.names["buf_b"] != "" {
		t.Errorf("名字（值等于键名的是占位）: %v", g.names)
	}
	if g.descs["buf_a_1"][0] != "乙的 0 级" || g.descs["buf_a"][1] != "甲的 1 级" || g.descs["buf_b"][3] != "丙的 3 级" || len(g.descs["other"]) != 0 {
		t.Errorf("描述: %v", g.descs)
	}
}

// stateWanted：有挂状态的动词、或是带时长的属性变化才算；只说属性变化、又没时长的（「攻击时降低
// 目标内功防御」「增加5%消耗」）不定——那不该拿族里唯一的状态去顶。
func TestStateWanted(t *testing.T) {
	for _, tc := range []struct {
		clause string
		want   bool
	}{
		{"招架成功时，自身获得“小鹿”状态", true},
		{"每次格挡成功会获得1层冷血状态", true},
		{"格挡攻击时5秒内使【天姝咒】套路伤害提高5%", true},
		{"攻击时有19%概率降低目标8%内功防御", false},
		{"施展招式时增加5%消耗", false},
	} {
		if got := stateWanted(tc.clause); got != tc.want {
			t.Errorf("stateWanted(%q) = %v, want %v", tc.clause, got, tc.want)
		}
	}
}

// ---- 伤害动作 ----

// damageCodes：自己的 ID、去掉 mind_ / buf_ 前缀的、族里上一级的；再往上（门派那种两段的短码）
// 不要。记号要整个对上。
func TestDamageCodes(t *testing.T) {
	for _, tc := range []struct {
		carrier string
		want    string
	}{
		{"buf_ng_bh_001_01", "buf_ng_bh_001_01 ng_bh_001_01 buf_ng_bh_001 ng_bh_001"},
		{"mind_buf_ng_wd_002", "buf_ng_wd_002 ng_wd_002"},
		{"buff_parry0103", "buff_parry0103 parry0103"},
	} {
		if got := strings.Join(damageCodes(tc.carrier), " "); got != tc.want {
			t.Errorf("%s: %q != %q", tc.carrier, got, tc.want)
		}
	}
	if !tokenIn("buf_CS_sl_djgq05-造成x点刚性伤害", "buf_CS_sl_djgq05") || tokenIn("buf_a_1", "buf_a") {
		t.Error("记号前后不能是字母数字下划线")
	}
}

// commentLevel：「伤害1」「等级1」「Lv1」「1级」；没写是 0；尾巴上的招式码（-wx_jh_xl06）不当等级；
// 回血这类不是伤害的不取（-1）。
func TestCommentLevel(t *testing.T) {
	for comment, want := range map[string]int{
		"内丹术伤害1": 1, "【天心剑诀】取次花丛附加柔伤害L1": 1, "[五仙教]蛊神诀附加伤害 等级1": 1,
		"青壁何天诀-附加伤害Lv1": 1, "buf_x 12级": 12, "附加40点外功伤害-wx_jh_xl06": 0,
		"buf_CS_sl_djgq05-造成x点刚性伤害": 0, "buf_x回血1": -1, "buf_x减免伤害1": 1,
	} {
		if got := commentLevel(comment); got != want {
			t.Errorf("%q: %d != %d", comment, got, want)
		}
	}
}

// damageCalc：按注释点名（ID 或显示名）、等级、伤害系 / 点数找；只按显示名对上的要描述里有伤害系
// 或点数可核；同一等级恰有一条才算，其次没写等级的恰有一条；对不上、撞车都是 0。
func TestDamageCalc(t *testing.T) {
	g, _ := fixture(t)
	g.names["buf_cs_qc"], g.names["buf_ng_wd_002"] = "取次花丛", "内丹术"
	g.calcs = []damageRef{
		{33613, "【天心剑诀】取次花丛附加柔伤害L1", skilldata.DamageEntry{DamageType: 2, Args: []string{"16"}}},
		{33614, "【天心剑诀】取次花丛附加柔伤害L2", skilldata.DamageEntry{DamageType: 2, Args: []string{"18"}}},
		{6204, "内丹术伤害1", skilldata.DamageEntry{DamageType: 3, Args: []string{"0.02"}}},
		{2400, "buf_CS_sl_djgq05-造成x点刚性伤害", skilldata.DamageEntry{DamageType: 1, Args: []string{"0.5"}}},
		{9001, "buf_CS_sl_djgq05回血1", skilldata.DamageEntry{}},
	}
	for _, tc := range []struct {
		carrier string
		level   int
		spec    skilldesc.DamageSpec
		want    int
	}{
		{"buf_cs_qc", 1, skilldesc.DamageSpec{Type: 2, Points: "16"}, 33613}, // 显示名 + 伤害系、点数都对上
		{"buf_cs_qc", 2, skilldesc.DamageSpec{Type: 2}, 33614},
		{"buf_cs_qc", 3, skilldesc.DamageSpec{Type: 2}, 0},                          // 没有这一级的
		{"buf_cs_qc", 1, skilldesc.DamageSpec{Type: 0, Points: "16"}, 0},            // 伤害系不对
		{"buf_cs_qc", 1, skilldesc.DamageSpec{Type: 2, Points: "99"}, 0},            // 点数不对
		{"buf_ng_wd_002", 1, skilldesc.DamageSpec{Type: -1}, 0},                     // 只按显示名对上、描述没写可核的
		{"buf_ng_wd_002", 1, skilldesc.DamageSpec{Type: -1, Percent: "2"}, 6204},    // 「内力值 2% 的伤害」对实参 0.02
		{"buf_ng_wd_002", 1, skilldesc.DamageSpec{Type: -1, Percent: "3"}, 0},       // 百分比对不上
		{"buf_CS_sl_djgq05", 1, skilldesc.DamageSpec{Type: 1, Points: "0.5"}, 2400}, // 按 ID：回血那行不取
		{"mind_buf_CS_sl_djgq05", 7, skilldesc.DamageSpec{Type: -1}, 2400},          // mind_ 的孪生按去掉前缀的 ID
	} {
		if got, _ := g.damageCalc(tc.carrier, tc.level, tc.spec); got != tc.want {
			t.Errorf("%s L%d %+v: %d != %d", tc.carrier, tc.level, tc.spec, got, tc.want)
		}
	}
	// 同一级有两条点名的：撞车不取。
	g.calcs = append(g.calcs, damageRef{33699, "取次花丛附加柔伤害L1", skilldata.DamageEntry{DamageType: 2, Args: []string{"16"}}})
	if got, _ := g.damageCalc("buf_cs_qc", 1, skilldesc.DamageSpec{Type: 2, Points: "16"}); got != 0 {
		t.Errorf("撞车: %d", got)
	}
	// 注释点的是族里上一级的码：上一级不是状态就是它的；上一级自己就是状态时由它接，这里不接。
	g.calcs = []damageRef{{29536, "附加x点刚伤害-CS_ab_zf L10", skilldata.DamageEntry{DamageType: 1}}}
	spec := skilldesc.DamageSpec{Type: 1}
	if got, other := g.damageCalc("buf_CS_ab_zf_01", 10, spec); got != 29536 || other {
		t.Errorf("上一级不是状态: %d %v", got, other)
	}
	g.known["buf_CS_ab_zf"] = true
	if got, other := g.damageCalc("buf_CS_ab_zf_01", 10, spec); got != 0 || !other {
		t.Errorf("上一级自己是状态: %d %v", got, other)
	}
	if got, other := g.damageCalc("buf_CS_ab_zf", 10, spec); got != 29536 || other {
		t.Errorf("上一级自己接: %d %v", got, other)
	}
}

// 伤害动作落行（描述 → 解析器 → 行 → 产物 → 装载器）：真是「事件一发生就造成一次伤害」、对得上伤害
// 计算行的开着（Calc + 兜底脚本）；对不上的关着写「伤害计算行对不上」；不是伤害动作的改判原因
// （持续伤害…）；行上还挂着状态的不接。别的关行原因照留。
func TestDamageRows(t *testing.T) {
	g, defs := fixture(t)
	g.calcs = []damageRef{
		{33613, "【天心剑诀】取次花丛附加柔伤害L1", skilldata.DamageEntry{DamageType: 2, Args: []string{"16"}}},
		{2400, "buf_CS_sl_djgq05-造成x点刚性伤害", skilldata.DamageEntry{DamageType: 1, Args: []string{"0.5"}}},
	}
	for id, name := range map[string]string{"buf_cs_qc": "取次花丛", "buf_CS_sl_djgq05": "镇骨钳", "buf_win": "毒伤", "buf_none": "铁指", "buf_both": "穿针"} {
		defs[id] = fakeBuff{visible: true, event: 21}
		g.known[id] = true
		g.names[id] = name
	}
	g.descs["buf_cs_qc"] = map[int]string{1: `<font color="#f9fc00">取次花丛</font><br/>攻击时附加16点柔伤害（受近身威力和内功威力加成）`}
	g.descs["buf_CS_sl_djgq05"] = map[int]string{1: `<font color="#f9fc00">镇骨钳</font><br/>招架成功时，令对手受到刚性伤害`}
	g.descs["buf_win"] = map[int]string{1: `<font color="#f9fc00">毒伤</font><br/>受到攻击时额外附加30%伤害，持续20秒`}
	g.descs["buf_none"] = map[int]string{1: `<font color="#f9fc00">铁指</font><br/>成功招架，对目标造成伤害`}
	g.descs["buf_both"] = map[int]string{1: `<font color="#f9fc00">穿针</font><br/>攻击时使目标陷入“迟缓”状态，并对其造成16点柔伤害`}
	defs["buf_slow"], g.known["buf_slow"], g.names["buf_slow"] = fakeBuff{life: 5000, visible: true}, true, "迟缓"
	g.byName["迟缓"] = append(g.byName["迟缓"], "buf_slow")
	rows, stats := g.build()

	qc := rowsOf(rows, "buf_cs_qc")
	if len(qc) != 1 || qc[0].Calc != 33613 || qc[0].Lua != tables.ExtraDamageLua || !qc[0].Enabled || qc[0].Why != "" || qc[0].Event != "hit" || qc[0].Target != "victim" {
		t.Fatalf("对上伤害计算行的开着: %+v", qc)
	}
	if zg := rowsOf(rows, "buf_CS_sl_djgq05"); len(zg) != 1 || zg[0].Calc != 2400 || !zg[0].Enabled || zg[0].Event != "parry" || zg[0].Target != "attacker" {
		t.Fatalf("招架的反击伤害（打给攻击者）: %+v", zg)
	}
	win := rowsOf(rows, "buf_win")
	if len(win) == 0 {
		t.Fatal("一段时间里才生效的那句没入表")
	}
	for _, r := range win {
		if r.Enabled || !strings.HasPrefix(r.Why, skilldesc.DamageWindow) || r.Calc != 0 {
			t.Fatalf("一段时间里才生效的改判、不接: %+v", win)
		}
	}
	if none := rowsOf(rows, "buf_none"); len(none) != 1 || none[0].Enabled || none[0].Why != whyNoCalc || none[0].Calc != 0 {
		t.Fatalf("对不上的关着: %+v", none)
	}
	if both := rowsOf(rows, "buf_both"); len(both) != 1 || both[0].Enabled || both[0].Why != whyStateDamage || both[0].Add != "buf_slow" {
		t.Fatalf("又挂状态又伤害的不接: %+v", both)
	}
	if stats.lookup["伤害计算行（按注释对上）"] != 2 || stats.lookup["伤害行改判："+skilldesc.DamageWindow] != len(win) {
		t.Errorf("状态落点统计: %v", stats.lookup)
	}

	// 产物带着 Calc，装载器回读得到。
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "ini", "Skill"), 0o755); err != nil {
		t.Fatal(err)
	}
	data := render(rows)
	if err := os.WriteFile(filepath.Join(root, "ini", "Skill", tables.TriggerFile), data, 0o644); err != nil {
		t.Fatal(err)
	}
	cat, err := tables.LoadProduct(root)
	if err != nil {
		t.Fatalf("回读: %v\n%s", err, data)
	}
	if all := cat.All("buf_cs_qc", 1); len(all) != 1 || all[0].Calc != 33613 || all[0].Lua != tables.ExtraDamageLua {
		t.Fatalf("回读的行: %+v", all)
	}
	if !strings.Contains(string(data), `Lua="bufftrigger/extra_damage.lua" Calc="2400"`) {
		t.Errorf("产物缺 Calc: %s", data)
	}
}

package fssoloworld

// stance_test.go 架招：判定帧挂架招 buff（没有时限、只被别的架招 buff 替换）、架招 buff
// 在身时格挡成功触发的后续 buff（首挂 / 不叠层的再触发 / 叠层 / 挂给攻击者）、出任何招都
// 先松手动格挡。帧序对照官服三份抓包（stance.go 文件头）；文案用真实 string_buff_desc.idres
// 的原行。

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

// 架招用例的三个锚点招式（都抓包核实过）。
const (
	stanceJSC  = "CS_tm_jsc05"       // 缠身：后续 buf_CS_tm_jsc05_01（10 秒，不叠层）
	stanceQFJF = "CS_wd_qfjf05"      // 独清独醒：后续 buf_CS_wd_qfjf05_01（10 秒，叠 3 层；技能参数包 105 / 106 / 21740）
	stanceWUJI = "wuji_CS_jz_lyfh04" // 落尘啸武技：架招 buff buf_CS_jz_lyfh04_wj，后续给攻击者挂 buf_CS_jz_lyfh04_wj01（5 秒）
)

// ---- 解析 ----

// stanceCatalog 用例共用的技能目录（进程级缓存，首个用例装一次）。
func stanceCatalog(t *testing.T) *skilldata.Catalog {
	t.Helper()
	catalog := newPvpFixture(t).s.skillCatalog()
	if catalog == nil {
		t.Skip("技能构建产物缺席（go run ./tools/datagen skill）")
	}
	return catalog
}

func TestStanceMainBuffOf(t *testing.T) {
	catalog := stanceCatalog(t)
	for _, tc := range []struct{ skill, want string }{
		{stanceJSC, "buf_CS_tm_jsc05"},               // 本体同名
		{stanceWUJI, "buf_CS_jz_lyfh04_wj"},          // 武技变体有自己的 _wj
		{"wuji_CS_em_ynjf07", "buf_CS_em_ynjf07"},    // 武技变体用本体的
		{"CS_jh_mmqfj04_sky", "buf_CS_jh_mmqfj04"},   // _sky 形态行用本体的
		{"CS_em_lbc05_hide", "buf_CS_em_lbc05_hide"}, // _hide 形态行有自己的就用
		{"zs_normal_00", ""},                         // 不是架招
	} {
		got, ok := stanceMainBuffOf(catalog, tc.skill)
		if got != tc.want || ok != (tc.want != "") {
			t.Errorf("stanceMainBuffOf(%s) = %q,%t, want %q", tc.skill, got, ok, tc.want)
		}
	}
	if _, ok := stanceMainBuffOf(nil, stanceJSC); ok {
		t.Error("没有目录不应解析出架招 buff")
	}
}

func TestStanceCatalogIDs(t *testing.T) {
	catalog := stanceCatalog(t)
	seen := map[string]bool{}
	for _, id := range catalog.StanceSkillIDs() {
		seen[id] = true
		def, err := catalog.Definition(id, 1)
		if err != nil || def.EffectType != skilldata.SkillEffectTypeStance {
			t.Errorf("架招表里的 %s 不是 EffectType=3: %v %+v", id, err, def.EffectType)
		}
	}
	for _, id := range []string{stanceJSC, stanceWUJI} {
		if !seen[id] {
			t.Errorf("架招表缺 %s", id)
		}
	}
	if seen["zs_normal_00"] {
		t.Error("普攻不是架招")
	}
	if got := strings.Join(catalog.BuffIDsWithPrefix("buf_CS_tm_jsc05_"), ","); got != "buf_CS_tm_jsc05_01" {
		t.Errorf("buf_CS_tm_jsc05_ 族 = %q", got)
	}
	if got := catalog.BuffIDsWithPrefix("buf_CS_tm_jsc05_zz"); len(got) != 0 {
		t.Errorf("没有这个前缀应返回空: %v", got)
	}
}

// stanceIDres 真实 string_buff_desc.idres 的原行（2026-12-12 部署根），只留六个族用得上的。
const stanceIDres = "buf_CS_tm_jsc05=缠身\r\n" +
	"desc_buf_CS_tm_jsc05_0=<font color=\"#f9fc00\">缠身</font><br/>成功招架则使自己在一定时间内攻击附带阴伤害\r\n" +
	"buf_CS_tm_jsc05_01=缠身\r\n" +
	"desc_buf_CS_tm_jsc05_01_0=<font color=\"#f9fc00\">缠身</font><br/>使“金蛇刺”中的招式攻击附带阴伤害\r\n" +
	"buf_CS_jz_lyfh04_wj=落尘啸\r\n" +
	"desc_buf_CS_jz_lyfh04_wj_0=<font color=\"#f9fc00\">落尘啸</font><br/>招架成功，有几率使目标不能移动\r\n" +
	"buf_CS_cf_yjqf07=壮怀激烈\r\n" +
	"desc_buf_CS_cf_yjqf07_0=<font color=\"#f9fc00\">壮怀激烈</font><br/>成功招架敌人暴击，自身获得<font color=\"#FFAE00\">“壮怀激烈”</font>状态\r\n" +
	"buf_CS_cf_yjqf07_01=壮怀激烈\r\n" +
	"desc_buf_CS_cf_yjqf07_01_0=<font color=\"#f9fc00\">壮怀激烈</font><br/>受到伤害降低20%\r\n" +
	"buf_CS_cf_yjqf07_cd=壮怀激烈\r\n" +
	"desc_buf_CS_cf_yjqf07_cd_0=<font color=\"#f9fc00\">壮怀激烈</font><br/>调息时间\r\n" +
	"buf_CS_cf_yjqf07_hide=精忠\r\n" +
	"desc_buf_CS_cf_yjqf07_hide_0=desc_buf_CS_cf_yjqf07_hide_0\r\n" +
	"buf_CS_gm_txjj07=取次花丛\r\n" +
	"desc_buf_CS_gm_txjj07_0=<font color=\"#f9fc00\">取次花丛</font><br/>招架成功时，自身及周围队友获得“取次”状态：攻击时附加16点柔伤害（受近身威力和内功威力加成）\r\n" +
	"buf_CS_gm_txjj07_01=取次\r\n" +
	"desc_buf_CS_gm_txjj07_01_0=<font color=\"#f9fc00\">取次</font><br/>攻击时附加16点柔伤害（受近身威力和内功威力加成）\r\n" +
	"BUF_CS_DM_QYS06=虚怀若谷\r\n" +
	"desc_buf_CS_dm_qys06_0=<font color=\"#f9fc00\">虚怀若谷</font><br>每次招架给对方添加<font color=\"#FFAE00\">“虚怀若谷”</font>状态\r\n" +
	"buf_CS_dm_qys06_hide=虚怀若谷\r\n" +
	"desc_buf_CS_dm_qys06_hide_0=<font color=\"#f9fc00\">虚怀若谷</font><br>叠加到10层后清除此状态并消减5点怒气值。\r\n" +
	"buf_CS_em_yxc04=仙人指路\r\n" +
	"desc_buf_CS_em_yxc04_0=成功招架，降低攻击者体魄\r\n" +
	"buf_CS_em_yxc04_01=虚弱\r\n" +
	"desc_buf_CS_em_yxc04_01_0=体魄降低\r\n" +
	"buf_CS_wd_qfjf05=独清独醒\r\n" +
	"desc_buf_CS_wd_qfjf05_0=desc_buf_CS_wd_qfjf05_0\r\n" +
	"desc_buf_CS_wd_qfjf05_1=<font color=\"#f9fc00\">独清独醒</font><br/>剑气护体,招架攻击使得剑气更盛\r\n" +
	"buf_CS_wd_qfjf05_01=清风\r\n" +
	"desc_buf_CS_wd_qfjf05_01_0=desc_buf_CS_wd_qfjf05_01_0\r\n" +
	"desc_buf_CS_wd_qfjf05_01_1=<font color=\"#f9fc00\">清风</font><br/>清风剑气\r\n"

// writeStanceIDres 把文案表落成真文件的形态（UTF-8 带 BOM、CRLF），返回路径。
func writeStanceIDres(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "string_buff_desc.idres")
	if err := os.WriteFile(path, append([]byte("\xEF\xBB\xBF"), stanceIDres...), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestScanStanceTexts 一遍扫文案表：显示名、各层描述、占位行（值＝键）不留、键不分大小写、
// 只留 want 里的族。
func TestScanStanceTexts(t *testing.T) {
	want := map[string]bool{
		"buf_CS_tm_jsc05": true, "buf_CS_tm_jsc05_01": true, "buf_CS_wd_qfjf05": true, "buf_CS_wd_qfjf05_01": true,
		"BUF_CS_dm_qys06": true, "buf_CS_dm_qys06_hide": true,
	}
	table := scanStanceTexts(writeStanceIDres(t), want)
	if len(table) != 6 {
		t.Fatalf("留了 %d 个 buff 的文案, want 6: %v", len(table), table)
	}
	if table["buf_CS_gm_txjj07"] != nil {
		t.Error("不在 want 里的族不该留")
	}
	main := table["buf_CS_wd_qfjf05"]
	if main.name != "独清独醒" {
		t.Errorf("显示名 = %q", main.name)
	}
	// 0 层是占位行：不留；1 层是真描述。
	if _, ok := main.descs[0]; ok || main.descs[1] != "独清独醒 剑气护体,招架攻击使得剑气更盛" {
		t.Errorf("逐层描述 = %#v", main.descs)
	}
	if got := main.desc(0); got != "独清独醒 剑气护体,招架攻击使得剑气更盛" {
		t.Errorf("desc(0) 应回落到 1 层: %q", got)
	}
	if got := table["buf_CS_tm_jsc05_01"].desc(7); got != "缠身 使“金蛇刺”中的招式攻击附带阴伤害" {
		t.Errorf("desc(7) 应回落到 1 / 0 层: %q", got)
	}
	// <br> 不带斜杠也是换行；句末句号留着；键的大小写混写按原 ConfigID 归位。
	if got := table["BUF_CS_dm_qys06"].desc(0); got != "虚怀若谷 每次招架给对方添加 “虚怀若谷” 状态" {
		t.Errorf("desc = %q", got)
	}
	if got := table["buf_CS_dm_qys06_hide"].desc(0); got != "虚怀若谷 叠加到10层后清除此状态并消减5点怒气值。" {
		t.Errorf("desc = %q", got)
	}
	var none *stanceBuffText
	if none.desc(1) != "" {
		t.Error("没有文案返回空")
	}
	if scanStanceTexts(filepath.Join(t.TempDir(), "missing.idres"), want) != nil {
		t.Error("文件不存在返回 nil")
	}
}

func TestStancePlain(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{`<font color="#f9fc00">清风</font><br/>清风剑气`, "清风 清风剑气"},
		{`<font color="#f9fc00">虚怀若谷</font><br>叠加到10层后清除此状态并消减5点怒气值。`, "虚怀若谷 叠加到10层后清除此状态并消减5点怒气值。"},
		{`受到伤害降低20% &amp; 自身<span x="1">不动</span>`, "受到伤害降低20% & 自身 不动"},
		{"体魄降低", "体魄降低"},
	} {
		if got := stancePlain(tc.in); got != tc.want {
			t.Errorf("stancePlain(%s) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestResolveStanceFollowUp(t *testing.T) {
	catalog := stanceCatalog(t)
	family := []string{"buf_CS_tm_jsc05", "buf_CS_tm_jsc05_01", "buf_CS_jz_lyfh04_wj", "buf_CS_cf_yjqf07",
		"buf_CS_cf_yjqf07_01", "buf_CS_cf_yjqf07_cd", "buf_CS_cf_yjqf07_hide", "buf_CS_gm_txjj07",
		"buf_CS_gm_txjj07_01", "buf_CS_dm_qys06", "buf_CS_dm_qys06_hide", "buf_CS_em_yxc04",
		"buf_CS_em_yxc04_01", "buf_CS_wd_qfjf05", "buf_CS_wd_qfjf05_01"}
	want := map[string]bool{}
	for _, id := range family {
		want[id] = true
	}
	texts := scanStanceTexts(writeStanceIDres(t), want)
	for _, tc := range []struct {
		main, buff string
		attacker   bool
		note       string
	}{
		{"buf_CS_tm_jsc05", "buf_CS_tm_jsc05_01", false, "缠身：族内同显示名（②），给自己"},
		{"buf_CS_cf_yjqf07", "buf_CS_cf_yjqf07_01", false, "壮怀激烈：描述点名的状态（①）；同名的 _cd 是调息标记、不认；那句同时点了敌人和自身 → 给自己"},
		{"buf_CS_gm_txjj07", "buf_CS_gm_txjj07_01", false, "取次：描述点名的状态（①），给自己"},
		{"buf_CS_dm_qys06", "buf_CS_dm_qys06_hide", true, "虚怀若谷：点名的状态挂在 _hide 上；「给对方添加」→ 给攻击者"},
		{"buf_CS_em_yxc04", "buf_CS_em_yxc04_01", true, "仙人指路：显示名对不上，按 _01（③）；「降低攻击者体魄」→ 给攻击者"},
		{"buf_CS_wd_qfjf05", "buf_CS_wd_qfjf05_01", false, "独清独醒：0 层是占位、用 1 层的那句；按 _01（③），给自己"},
	} {
		got, ok := resolveStanceFollowUp(catalog, texts, tc.main)
		if !ok || got.buff != tc.buff || got.onAttacker != tc.attacker {
			t.Errorf("%s: %s = %+v,%t, want %s attacker=%t", tc.main, tc.note, got, ok, tc.buff, tc.attacker)
		}
	}
	for _, tc := range []struct {
		main, note string
	}{
		{"buf_CS_jz_lyfh04_wj", "落尘啸：_wj 族里没有后续 buff（真名是 buf_CS_jz_lyfh04_wj01，不在族前缀下）——解析不出，走抓包核实表"},
		{"buf_CS_em_ynjf07", "没有文案不猜"},
	} {
		if got, ok := resolveStanceFollowUp(catalog, texts, tc.main); ok {
			t.Errorf("%s: %s，不应解析出 %+v", tc.main, tc.note, got)
		}
	}
	// 没有描述里「招架 / 格挡」那一句的不认，哪怕族里有带时长的 _01。
	if got, ok := resolveStanceFollowUp(catalog, map[string]*stanceBuffText{
		"buf_CS_wd_qfjf05": {name: "独清独醒", descs: map[int]string{0: "独清独醒 剑气护体"}},
	}, "buf_CS_wd_qfjf05"); ok {
		t.Errorf("描述没写格挡触发不应解析: %+v", got)
	}
}

// TestStanceRulesOf 全量规则：抓包核实表打底，数据规则补其余，解析不出的记原因；
// 打击类不进架招分支；规则按数据根缓存。
func TestStanceRulesOf(t *testing.T) {
	f := newPvpFixture(t)
	resetStanceRules()
	t.Cleanup(resetStanceRules)
	texts := scanStanceTexts(writeStanceIDres(t), map[string]bool{
		"buf_CS_dm_qys06": true, "buf_CS_dm_qys06_hide": true, "buf_CS_em_ynjf07": true,
	})
	prev := stanceTextsOverride
	stanceTextsOverride = func(*skilldata.Catalog) (map[string]*stanceBuffText, map[string]*stanceBuffText) {
		return texts, nil
	}
	t.Cleanup(func() { stanceTextsOverride = prev })

	rules := f.s.stanceRulesOf()
	if got := rules.ruleOf("buf_CS_jz_lyfh04_wj").follows; len(got) != 1 || got[0].buff != "buf_CS_jz_lyfh04_wj01" || !got[0].onAttacker {
		t.Errorf("核实表里的落尘啸应保留: %+v", got)
	}
	if got := rules.ruleOf("buf_CS_dm_qys06").follows; len(got) != 1 || got[0].buff != "buf_CS_dm_qys06_hide" || !got[0].onAttacker {
		t.Errorf("主 buff 描述那套规则应补上虚怀若谷: %+v", got)
	}
	if rule := rules.ruleOf("buf_CS_em_ynjf07"); rule.kind != stanceState || len(rule.follows) != 0 || rule.reason == "" {
		t.Errorf("没有文案的架招应记进解析不出: %+v", rule)
	}
	// 打击类（要选目标 + 锁定技）：不进架招分支，身上挂着的也不算架招状态。
	for _, main := range []string{"buf_wx_jz_wyjf05", "buf_test_gb_dgbf06"} {
		if rule := rules.ruleOf(main); rule.kind != stanceNone || rules.states[main] || rules.effects[main] {
			t.Errorf("%s 应是打击类: %+v", main, rule)
		}
	}
	if !rules.states["buf_CS_tm_jsc05"] || !rules.states["buf_CS_wd_qfjf05"] || rules.effects["buf_CS_tm_jsc05"] {
		t.Errorf("缠身 / 独清独醒应是状态型: states=%v effects=%v", rules.states["buf_CS_tm_jsc05"], rules.effects)
	}
	if f.s.stanceRulesOf() != rules {
		t.Error("规则按数据根缓存")
	}
}

// TestStanceAudit 真实树的架招全表（分类、后续 buff、解析不出的原因）。平时跳过；
//
//	NINEYIN_DATA_ROOT=<部署 Res> NINEYIN_STANCE_AUDIT=<输出 tsv> go test ./internal/fssoloworld -run TestStanceAudit
//
// 把表导出来核对覆盖率与清单（2026-12-13 审查用）。
func TestStanceAudit(t *testing.T) {
	out := os.Getenv("NINEYIN_STANCE_AUDIT")
	if out == "" {
		t.Skip("NINEYIN_STANCE_AUDIT=<输出 tsv> 才跑")
	}
	f := newPvpFixture(t)
	resetStanceRules()
	rules := f.s.stanceRulesOf()
	catalog := f.s.skillCatalog()
	var lines []string
	lines = append(lines, "主 buff\t类别\t招式\t主数据\t后续\t依据\t原因\t触发句\t描述")
	for main, skills := range stanceMains(catalog) {
		rule := rules.ruleOf(main)
		data := ""
		if def, err := catalog.Buff(main, 1); err == nil {
			data = fmt.Sprintf("%dms/ov%d/c%d", def.LifeTimeMS, def.OverlayCount, def.Category)
		}
		var follows []string
		for _, follow := range rule.follows {
			text := follow.buff
			if follow.onAttacker {
				text += "→攻击者"
			}
			if follow.counter != "" {
				text += fmt.Sprintf("(计数%s满%d层)", follow.counter, follow.needs)
			}
			follows = append(follows, text)
		}
		skillText := rules.skillText
		desc := stanceSkillDesc(skillText, main, skills)
		lines = append(lines, strings.Join([]string{main, rule.kind.String(), strings.Join(skills, "+"), data,
			strings.Join(follows, " "), rule.via, rule.reason, stanceTriggerTail(desc), desc}, "\t"))
	}
	if err := os.WriteFile(out, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// ---- 出架招 ----

func TestStanceCastGrantsPersistentBuff(t *testing.T) {
	f := newStanceFixture(t)
	f.learn(f.b, "CS_wd_qfjf02", "CS_wd_qfjf03")
	f.drain()
	got := f.cast(f.b, stanceJSC, f.b)
	pvpCheck(t, "受理前两帧", got[:2], "b:CurSkillID="+stanceJSC, "b:CurSkillTarget=b")
	f.drain()
	f.pump(time.Second)
	// 官服入门 1037.088：CurTargetCount=1 → BufferInfoN → m169 挂 → m205 → 收招。架招没有
	// 打击目标，本人私有帧只有槽串与挂帧；旁人只收 m205 与收招。
	pvpCheck(t, "判定 b", f.take(f.b),
		"view41.1:CurTargetCount=1", "b:BufferInfo3=13DB,E000202,2002,1,0,0",
		"m169(i:0,s:buf_CS_tm_jsc05,b,b,s:丁戊己,s:丁戊己,i:T64,i:9)",
		"m205(b,s:"+stanceJSC+",b)", "b:CurSkillID=", "b:CurSkillTarget=o:0/0")
	pvpCheck(t, "判定 a", f.take(f.a), "m205(b,s:"+stanceJSC+",b)", "b:CurSkillTarget=o:0/0")
	pvpCheck(t, "判定 c", f.take(f.c), "m205(b,s:"+stanceJSC+",b)", "b:CurSkillTarget=o:0/0")
	// 没有时限：没有到期时刻；槽串末两段 0,0。
	buffs := f.s.buffsOf(playerHandle(f.b))
	if len(buffs) != 1 || buffs[0].id != "buf_CS_tm_jsc05" || !buffs[0].expireAt.IsZero() {
		t.Fatalf("架招 buff 应唯一且没有到期时刻: %+v", buffs)
	}
	if len(f.b.roleState.Buffs) != 1 || f.b.roleState.Buffs[0].ExpireAt != 0 || f.b.roleState.Buffs[0].Persistent {
		t.Fatalf("面板镜像应是下线即清的持久 buff: %+v", f.b.roleState.Buffs)
	}
	// 脱战不清：离开战斗之后架招 buff 还在（EndFightClear=0）。
	f.pump(20 * time.Second)
	f.drain()
	if buffs := f.s.buffsOf(playerHandle(f.b)); len(buffs) != 1 || buffs[0].id != "buf_CS_tm_jsc05" {
		t.Fatalf("脱战后架招 buff 应仍在: %+v", buffs)
	}
}

// TestStanceRecastAndSwitch 重出同一个：m169 摘 → 槽串清空 → 槽串 → m169 挂，不带
// CurTargetCount；换招：带 CurTargetCount=1，旧架招 buff 摘掉、身上只剩新的那一个。
func TestStanceRecastAndSwitch(t *testing.T) {
	f := newStanceFixture(t)
	_, pub := f.coolDowns(t, stanceJSC)
	f.stanceOf(f.b, stanceJSC)
	f.drain()
	f.pump(pub + time.Second)
	f.cast(f.b, stanceJSC, f.b)
	f.drain()
	f.pump(time.Second)
	pvpCheck(t, "重出 b", f.take(f.b),
		"m169(i:1,s:buf_CS_tm_jsc05,b,b,s:丁戊己,s:丁戊己,i:T64,i:9)", "b:BufferInfo3=",
		"b:BufferInfo3=13DB,E000202,2002,1,0,0",
		"m169(i:0,s:buf_CS_tm_jsc05,b,b,s:丁戊己,s:丁戊己,i:T64,i:9)",
		"m205(b,s:"+stanceJSC+",b)", "b:CurSkillID=", "b:CurSkillTarget=o:0/0")
	pvpCheck(t, "重出 a", f.take(f.a), "m205(b,s:"+stanceJSC+",b)", "b:CurSkillTarget=o:0/0")

	f.pump(pub + time.Second)
	f.cast(f.b, stanceQFJF, f.b)
	f.drain()
	f.pump(time.Second)
	pvpCheck(t, "换招 b", f.take(f.b),
		"view41.1:CurTargetCount=1",
		"m169(i:1,s:buf_CS_tm_jsc05,b,b,s:丁戊己,s:丁戊己,i:T64,i:9)", "b:BufferInfo3=",
		"b:BufferInfo3=165D,E000202,2002,1,0,0",
		"m169(i:0,s:buf_CS_wd_qfjf05,b,b,s:丁戊己,s:丁戊己,i:T64,i:9)",
		"m205(b,s:"+stanceQFJF+",b)", "b:CurSkillID=", "b:CurSkillTarget=o:0/0")
	buffs := f.s.buffsOf(playerHandle(f.b))
	if len(buffs) != 1 || buffs[0].id != "buf_CS_wd_qfjf05" || !buffs[0].expireAt.IsZero() {
		t.Fatalf("换招后身上只剩新的架招 buff: %+v", buffs)
	}
}

// TestStanceWujiVariant 武技变体出架招，挂它自己的 buf_<招式>_wj。
func TestStanceWujiVariant(t *testing.T) {
	f := newStanceFixture(t)
	f.drain()
	f.cast(f.b, stanceWUJI, f.b)
	f.drain()
	f.pump(time.Second)
	pvpCheck(t, "判定 b", f.take(f.b),
		"view41.1:CurTargetCount=1", "b:BufferInfo3=575E,E000202,2002,1,0,0",
		"m169(i:0,s:buf_CS_jz_lyfh04_wj,b,b,s:丁戊己,s:丁戊己,i:T64,i:9)",
		"m205(b,s:"+stanceWUJI+",b)", "b:CurSkillID=", "b:CurSkillTarget=o:0/0")
}

// ---- 格挡成功：后续 buff ----

// stanceExpiryRe 槽串里的到期时刻（1601 纪元毫秒的十六进制）随夹具时钟变，抹成 <exp>。
var stanceExpiryRe = regexp.MustCompile(`(BufferInfo\d=[0-9A-F]+,[0-9A-F]+,[0-9A-F]+,\d,)C[0-9A-F]+(,\d)$`)

// stanceLine 一条线路的帧序：抹到期时刻，去掉离开战斗时插进来的关系行删除 / 状态帧。
func stanceLine(parts []string) []string {
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		switch part {
		case "a:rec114-row0", "b:rec114-row0", "b:rec115-row0", "a:LogicState=2", "b:LogicState=2",
			"a:FP=0", "b:FP=0", "a:SP=0", "b:SP=0", "allprop(b:SP=0,FP=0)", "allprop(a:SP=0,FP=0)":
			continue
		}
		out = append(out, stanceExpiryRe.ReplaceAllString(part, "${1}<exp>${2}"))
	}
	return out
}

// strikeAgain 再挨一招：先等 a 的普攻冷却走完（个人 1.2 秒 / 组内公共 2 秒；strike 已走 1 秒）。
func (f *pvpFixture) strikeAgain() (a, b, c []string) {
	f.pump(1500 * time.Millisecond)
	return f.strike()
}

// TestStanceParryFollowUpNotStacking 缠身：不叠层的后续 buff——首挂 BufferInfoN → m169(0)
// 排在怒 / 招架耐力 / 血之前；在身时再触发 m169(1) → 槽串清空 → 槽串 → m169(0)（同一个
// 新到期时刻）；到期 m169(1) → 槽串清空（官服入门 1543.803 / 1547.511 / 1058.156）。
func TestStanceParryFollowUpNotStacking(t *testing.T) {
	f := newStanceFixture(t)
	f.stanceOf(f.b, stanceJSC)
	f.b.parryMu.Lock()
	f.b.parrying = true
	f.b.parryMu.Unlock()
	parried := "m24(b,i:8,i:1,a,s:zs_normal_00,w:丁戊己,w:甲乙丙)"
	hit := pvpHit("b", "a", 1)
	_, b, c := f.strike()
	pvpCheck(t, "首挂 b", stanceLine(b),
		"b:rec114+row0{c0=obj(234881537/8193),c1=T}", "b:LogicState=1", "a:LogicState=1",
		"b:rec115+row0{c0=obj(234881537/8193),c1=T,c2=甲乙丙}",
		parried, "b:BufferInfo4=13DC,E000202,2002,1,<exp>,0",
		"m169(i:0,s:buf_CS_tm_jsc05_01,b,b,s:丁戊己,s:丁戊己,i:T64,i:129)",
		"b:SP=2", "b:ParryRatio=93", "b:ParryValue=67", "b:FP=2", "b:HPRatio=99", "b:HP=999",
		hit, "m205(a,s:zs_normal_00,b)", "allprop(a:LastObject=b)",
		"b:rec114[0.1]=T", "b:rec115[0.1]=T",
		parried,
		"m169(i:1,s:buf_CS_tm_jsc05_01,b,b,s:丁戊己,s:丁戊己,i:T64,i:129)", "b:BufferInfo4=",
		"b:BufferInfo4=13DC,E000202,2002,1,<exp>,0",
		"m169(i:0,s:buf_CS_tm_jsc05_01,b,b,s:丁戊己,s:丁戊己,i:T64,i:129)",
		"b:SP=4", "b:ParryRatio=86", "b:ParryValue=62", "b:FP=4", "b:HP=998",
		hit, "m205(a,s:zs_normal_00,b)")
	if got := f.buffsTextOf(f.b); got != "buf_CS_tm_jsc05,0|buf_CS_tm_jsc05_01,10s" {
		t.Fatalf("后续 buff 不叠层：10 秒定时、层数 0，实得 %s", got)
	}
	// 旁人看不到本人私有帧：只有被招架的那两拍与受击。
	pvpHas(t, "c", c, parried, "allprop(b:SP=2,ParryRatio=93,FP=2,HPRatio=99,MPRatio=94,LastObject=b)")

	f.pump(12 * time.Second)
	pvpCheck(t, "到期 b", stanceLine(f.take(f.b)),
		"m169(i:1,s:buf_CS_tm_jsc05_01,b,b,s:丁戊己,s:丁戊己,i:T64,i:129)", "b:BufferInfo4=")
	if got := f.buffsTextOf(f.b); got != "buf_CS_tm_jsc05,0" {
		t.Fatalf("后续 buff 到期后只剩架招 buff: %s", got)
	}
}

// TestStanceParryFollowUpStacking 独清独醒：叠 3 层的后续 buff。首挂带技能参数变化位；在身
// 时再触发 m169(2) → 槽串（末段＝层数）→ 技能参数变化位，每层各算一份；叠满只刷新到期
// （官服队伍 1087.303 / 1102.806 / 1108.047）；到期槽串清空、参数复位。
func TestStanceParryFollowUpStacking(t *testing.T) {
	f := newStanceFixture(t)
	f.learn(f.b, "CS_wd_qfjf02", "CS_wd_qfjf03") // 技能包 106：CS_wd_qfjf03 的外 / 阴伤害 +20%／层
	f.stanceOf(f.b, stanceQFJF)
	f.b.parryMu.Lock()
	f.b.parrying = true
	f.b.parryMu.Unlock()
	parried := "m24(b,i:8,i:1,a,s:zs_normal_00,w:丁戊己,w:甲乙丙)"
	grant := "m169(i:0,s:buf_CS_wd_qfjf05_01,b,b,s:丁戊己,s:丁戊己,i:T64,i:33)"
	stack := "m169(i:2,s:buf_CS_wd_qfjf05_01,b,b,s:丁戊己,s:丁戊己,i:T64,i:33)"
	_ = grant
	_, b, _ := f.strike()
	pvpCheck(t, "击 1 b", stanceLine(b),
		"b:rec114+row0{c0=obj(234881537/8193),c1=T}", "b:LogicState=1", "a:LogicState=1",
		"b:rec115+row0{c0=obj(234881537/8193),c1=T,c2=甲乙丙}",
		parried, "view40.2:PhyDamageMul=1.200", "view40.2:NegDamageMul=1.200",
		"b:BufferInfo4=165E,E000202,2002,1,<exp>,1", grant,
		"b:SP=2", "b:ParryRatio=93", "b:ParryValue=67", "b:FP=2", "b:HPRatio=99", "b:HP=999",
		pvpHit("b", "a", 1), "m205(a,s:zs_normal_00,b)", "allprop(a:LastObject=b)",
		"b:rec114[0.1]=T", "b:rec115[0.1]=T",
		parried, stack, "b:BufferInfo4=165E,E000202,2002,1,<exp>,2",
		"view40.2:PhyDamageMul=1.400", "view40.2:NegDamageMul=1.400",
		"b:SP=4", "b:ParryRatio=86", "b:ParryValue=62", "b:FP=4", "b:HP=998",
		pvpHit("b", "a", 1), "m205(a,s:zs_normal_00,b)")
	if got := f.buffsTextOf(f.b); got != "buf_CS_wd_qfjf05,0|buf_CS_wd_qfjf05_01,10s×2/3" {
		t.Fatalf("击 1 后 2 层: %s", got)
	}
	sameParams(t, f.s.skillParamValues(&f.b.roleState), []entergen.SkillParam{
		{Row: 2, Param: "PhyDamageMul", Value: 1.4}, {Row: 2, Param: "NegDamageMul", Value: 1.4}})
	if got := strings.Join(f.s.buffSkillPacks(&f.b.roleState), ","); got != "105,105,106,106,21740,21740" {
		t.Fatalf("技能参数包每层各一份: %s", got)
	}

	// 第二招：3 层；叠满（OverlayCount=3）之后再触发层数不再涨。
	_, b, _ = f.strikeAgain()
	pvpCheck(t, "击 2 b", stanceLine(b),
		"b:rec114[0.1]=T", "b:rec115[0.1]=T",
		parried, stack, "b:BufferInfo4=165E,E000202,2002,1,<exp>,3",
		"view40.2:PhyDamageMul=1.600", "view40.2:NegDamageMul=1.600",
		"b:SP=6", "b:ParryRatio=79", "b:ParryValue=57", "b:FP=6", "b:HP=997",
		pvpHit("b", "a", 1), "m205(a,s:zs_normal_00,b)",
		"b:rec114[0.1]=T", "b:rec115[0.1]=T",
		parried, stack, "b:BufferInfo4=165E,E000202,2002,1,<exp>,3",
		"b:SP=8", "b:ParryRatio=72", "b:ParryValue=52", "b:FP=8", "b:HP=996",
		pvpHit("b", "a", 1), "m205(a,s:zs_normal_00,b)")
	if got := f.buffsTextOf(f.b); got != "buf_CS_wd_qfjf05,0|buf_CS_wd_qfjf05_01,10s×3/3" {
		t.Fatalf("击 2 后叠满 3 层: %s", got)
	}
	f.pump(12 * time.Second)
	pvpCheck(t, "到期 b", stanceLine(f.take(f.b)),
		"m169(i:1,s:buf_CS_wd_qfjf05_01,b,b,s:丁戊己,s:丁戊己,i:T64,i:33)", "b:BufferInfo4=",
		"view40.2:PhyDamageMul=1.000", "view40.2:NegDamageMul=1.000")
	if len(f.s.skillParamValues(&f.b.roleState)) != 0 || len(f.s.buffSkillPacks(&f.b.roleState)) != 0 {
		t.Error("到期后技能参数与技能包应复位")
	}
	// 两拍的到期时刻应是同一个时钟点之后的 10 秒：首挂之后只刷新过，到点只摘一次。
	if got := f.buffsTextOf(f.b); got != "buf_CS_wd_qfjf05,0" {
		t.Fatalf("到期后只剩架招 buff: %s", got)
	}
}

// TestStanceParryFollowUpOnAttacker 落尘啸：后续 buff 挂给攻击者——属性包（定身）与槽串
// 只发给他本人，m169 公共；在身时再触发摘了重挂；到期复位（官服技能.pcapng 830.017）。
func TestStanceParryFollowUpOnAttacker(t *testing.T) {
	f := newStanceFixture(t)
	f.stanceOf(f.b, stanceWUJI)
	f.b.parryMu.Lock()
	f.b.parrying = true
	f.b.parryMu.Unlock()
	parried := "m24(b,i:8,i:1,a,s:zs_normal_00,w:丁戊己,w:甲乙丙)"
	grant := "m169(i:0,s:buf_CS_jz_lyfh04_wj01,a,b,s:甲乙丙,s:丁戊己,i:T64,i:16393)"
	remove := "m169(i:1,s:buf_CS_jz_lyfh04_wj01,a,b,s:甲乙丙,s:丁戊己,i:T64,i:16393)"
	pinned := []string{"a:MoveSpeed=-15.600", "a:RunSpeedAdd=-19.500", "a:CantUseQingGong=1"}
	a, b, c := f.strike()
	pvpCheck(t, "首挂 a", stanceLine(a),
		"view41.1:CurTargetCount=1", "b:LogicState=1", "a:rec114+row0{c0=obj(234881538/8194),c1=T}", "a:LogicState=1",
		parried, pinned[0], pinned[1], pinned[2], "a:BufferInfo3=575F,E000201,2001,1,<exp>,0", grant,
		pvpHit("b", "a", 1), "a:MaxHits=1", "m205(a,s:zs_normal_00,b)",
		"allprop(b:SP=2,ParryRatio=93,FP=2,HPRatio=99,MPRatio=94,LastObject=b)",
		"a:rec114[0.1]=T",
		parried, remove, "a:BufferInfo3=", "a:MoveSpeed=3.900", "a:RunSpeedAdd=0.000", "a:CantUseQingGong=0",
		pinned[0], pinned[1], pinned[2], "a:BufferInfo3=575F,E000201,2001,1,<exp>,0", grant,
		pvpHit("b", "a", 1), "m24(a,i:10,i:2)", "a:MaxHits=2", "m205(a,s:zs_normal_00,b)",
		"allprop(b:SP=4,ParryRatio=86,FP=4)", "a:CurSkillID=")
	// 被招架的人（出架招的那个）身上没有后续 buff，他的线路里也没有攻击者的私有帧。
	pvpCheck(t, "首挂 b", b,
		"b:rec114+row0{c0=obj(234881537/8193),c1=T}", "b:LogicState=1", "a:LogicState=1",
		"b:rec115+row0{c0=obj(234881537/8193),c1=T,c2=甲乙丙}",
		parried, "b:SP=2", "b:ParryRatio=93", "b:ParryValue=67", "b:FP=2", "b:HPRatio=99", "b:HP=999",
		pvpHit("b", "a", 1), "m205(a,s:zs_normal_00,b)", "allprop(a:LastObject=b)",
		"b:rec114[0.1]=T", "b:rec115[0.1]=T",
		parried, "b:SP=4", "b:ParryRatio=86", "b:ParryValue=62", "b:FP=4", "b:HP=998",
		pvpHit("b", "a", 1), "m205(a,s:zs_normal_00,b)")
	pvpHas(t, "c", c, parried)
	if got := f.buffsTextOf(f.a); got != "buf_CS_jz_lyfh04_wj01,5s" {
		t.Fatalf("后续 buff 挂在攻击者身上、5 秒: %s", got)
	}
	if got := f.buffsTextOf(f.b); got != "buf_CS_jz_lyfh04_wj,0" {
		t.Fatalf("出架招的人身上只有架招 buff: %s", got)
	}

	a, b, _ = f.strikeAgain()
	pvpCheck(t, "再触发 a", stanceLine(a),
		"view41.1:CurTargetCount=1", "a:rec114[0.1]=T",
		parried, remove, "a:BufferInfo3=", "a:MoveSpeed=3.900", "a:RunSpeedAdd=0.000", "a:CantUseQingGong=0",
		pinned[0], pinned[1], pinned[2], "a:BufferInfo3=575F,E000201,2001,1,<exp>,0", grant,
		pvpHit("b", "a", 1), "m205(a,s:zs_normal_00,b)", "allprop(b:SP=6,ParryRatio=79,FP=6)",
		"a:rec114[0.1]=T",
		parried, remove, "a:BufferInfo3=", "a:MoveSpeed=3.900", "a:RunSpeedAdd=0.000", "a:CantUseQingGong=0",
		pinned[0], pinned[1], pinned[2], "a:BufferInfo3=575F,E000201,2001,1,<exp>,0", grant,
		pvpHit("b", "a", 1), "m24(a,i:10,i:2)", "m205(a,s:zs_normal_00,b)",
		"allprop(b:SP=8,ParryRatio=72,FP=8)", "a:CurSkillID=")
	if strings.Contains(strings.Join(b, " | "), "wj01") {
		t.Fatalf("出架招的人的线路里不该有挂给攻击者的后续 buff 帧: %s", strings.Join(b, " | "))
	}
	f.take(f.c)
	f.pump(12 * time.Second)
	pvpCheck(t, "到期 a", stanceLine(f.take(f.a)),
		remove, "a:BufferInfo3=", "a:MoveSpeed=3.900", "a:RunSpeedAdd=0.000", "a:CantUseQingGong=0")
	if got := f.buffsTextOf(f.a); got != "" {
		t.Fatalf("到期后攻击者身上不该再有后续 buff: %s", got)
	}
}

// TestStanceBuffDoesNotAutoParry 架招 buff 在身但没有按格挡键：被怪打是普通命中，
// 不触发后续 buff（官服队伍包 1092–1130）。
func TestStanceBuffDoesNotAutoParry(t *testing.T) {
	f := newStanceFixture(t)
	f.stanceOf(f.b, stanceJSC)
	a, b, _ := f.strike()
	pvpHas(t, "a", a, pvpHit("b", "a", 2))
	if strings.Contains(strings.Join(a, " | ")+strings.Join(b, " | "), "m24(b,i:8,") ||
		strings.Contains(strings.Join(b, " | "), "buf_CS_tm_jsc05_01") {
		t.Fatalf("没按格挡键不应招架、不应触发后续 buff:\n a: %s\n b: %s", strings.Join(a, " | "), strings.Join(b, " | "))
	}
	if got := f.buffsTextOf(f.b); got != "buf_CS_tm_jsc05,0" {
		t.Fatalf("身上应只有架招 buff: %s", got)
	}
}

// TestStanceParryFollowUpNpcAttacker 被怪打且招架成功：官服入序——m24 8 → 关系行 → 后续
// buff 簇 → 怒 / 招架耐力 / 战意 / 血 → m24 17（官服入门 1543.803）；10 秒到期摘除。
func TestStanceParryFollowUpNpcAttacker(t *testing.T) {
	f := newCombatFixture(t, 1, nil)
	t.Setenv("NINEYIN_NPC_AI", "on")
	f.s.handleSkillCast(f.pl, castMessage(stanceJSC, 100, 5, 200, 1.571, nil, 0, 0, 0))
	f.take()
	f.pump(500 * time.Millisecond)
	f.take()
	f.s.markPanelSynced(f.pl)
	setParrying(f.pl, true)
	setParryLive(f.pl, logicFighting, 67)
	f.s.npcWake(f.monster, persistKey(f.pl.Conn1, f.pl.Conn2))
	f.pump(npcReactDelay)
	got := strings.Join(f.pump(1000*time.Millisecond), " | ")
	order := []string{"m24(me,i:8,", "me:BufferInfo4=13DC,1,1,1,", "m169(i:0,s:buf_CS_tm_jsc05_01,me,me,",
		"me:SP=2", "me:ParryRatio=", "me:ParryValue=", "me:FP=2", "me:HP=", "m24(me,i:17,"}
	last := -1
	for _, part := range order {
		if at := strings.Index(got, part); at < 0 {
			t.Fatalf("缺 %q: %s", part, got)
		} else if at < last {
			t.Fatalf("%q 排错位: %s", part, got)
		} else {
			last = at
		}
	}
	buffs := f.s.buffsOf(playerHandle(f.pl))
	if len(buffs) != 2 || buffs[1].id != "buf_CS_tm_jsc05_01" {
		t.Fatalf("应带架招 buff 与后续 buff: %+v", buffs)
	}
	if life := buffs[1].expireAt.Sub(combatNow()); life < 9*time.Second || life > 10*time.Second {
		t.Fatalf("后续 buff 应约 10 秒: %v", life)
	}
	got = strings.Join(f.pump(11*time.Second), " | ")
	remove := strings.Index(got, "m169(i:1,s:buf_CS_tm_jsc05_01,")
	if remove < 0 || strings.Index(got[remove:], "me:BufferInfo4=") < 0 {
		t.Fatalf("到期应 m169 摘 → 槽串清空: %s", got)
	}
	if buffs := f.s.buffsOf(playerHandle(f.pl)); len(buffs) != 1 || buffs[0].id != "buf_CS_tm_jsc05" {
		t.Fatalf("到期后只剩架招 buff: %+v", buffs)
	}
}

// TestStanceTimedBuffWithoutJudgementRows 架招 buff 的时限跟数据走：逐级行写了 LifeTime 的
// 按它到期（反守为攻 5 秒），没写的才是持久。这一招的动作（CS_jh_ncd055）在招式表里没有
// 判定节拍、流程包也没写命中时间——按 500ms 兜底排一拍（带 buff 的架招里 41 个如此），不排
// 就永远挂不上。
func TestStanceTimedBuffWithoutJudgementRows(t *testing.T) {
	f := newStanceFixture(t)
	def, ok := f.s.skillDefinition(f.b, "CS_by_gxcj04")
	if !ok || def.EffectType != skilldata.SkillEffectTypeStance {
		t.Fatalf("CS_by_gxcj04 应是架招: %+v", def.EffectType)
	}
	if f.s.skillHitPlan("CS_jh_ncd055", def).valid() {
		t.Fatal("前提变了：CS_jh_ncd055 在招式表里有了判定节拍，这条用例要换招")
	}
	f.drain()
	f.cast(f.b, "CS_by_gxcj04", f.b)
	f.drain()
	f.pump(stanceFallbackHit - time.Millisecond)
	pvpCheck(t, "判定前", f.take(f.b))
	f.pump(time.Millisecond)
	pvpCheck(t, "判定 b", stanceLine(f.take(f.b)),
		"view41.1:CurTargetCount=1", "b:BufferInfo3=3FDD,E000202,2002,1,<exp>,0",
		"m169(i:0,s:buf_CS_by_gxcj04,b,b,s:丁戊己,s:丁戊己,i:T64,i:0)",
		"m205(b,s:CS_by_gxcj04,b)", "b:CurSkillID=", "b:CurSkillTarget=o:0/0")
	if got := f.buffsTextOf(f.b); got != "buf_CS_by_gxcj04,5s" {
		t.Fatalf("按数据的 5 秒到期: %s", got)
	}
	// 到点摘除；过了公共冷却再出是「首次」形态（带 CurTargetCount）。
	f.pump(8 * time.Second)
	pvpCheck(t, "到期 b", stanceLine(f.take(f.b)),
		"m169(i:1,s:buf_CS_by_gxcj04,b,b,s:丁戊己,s:丁戊己,i:T64,i:0)", "b:BufferInfo3=")
	if got := f.buffsTextOf(f.b); got != "" {
		t.Fatalf("到期后不该再有架招 buff: %q", got)
	}
}

// ---- 出招松手动格挡 ----

// TestCastReleasesManualParry 按住格挡时出招：受理簇里 CurSkillTarget 之后紧跟松开簇
// （m169 摘 → 槽串清空 → InParry=0 → 移速族 → InManualParry=0），格挡 buff 与槽位都放掉；
// 出招被拒（和解模式打人）不松。
func TestCastReleasesManualParry(t *testing.T) {
	f := newPvpFixture(t)
	press := func() {
		setParryLive(f.b, logicFighting, 67)
		sendM54(f.s, f.b, 3, 1) // 基调（零帧）
		sendM54(f.s, f.b, 3, 1+parryTokenDelta)
		f.drain()
	}
	release := []string{"m169(i:1,s:BuffInParry,b,b,s:丁戊己,s:丁戊己,i:T64,i:0)", "b:BufferInfo3=", "b:InParry=0",
		"b:MoveSpeed=3.900", "b:RunSpeedAdd=0.000", "b:ParryUpSpeedAdd=0", "b:InManualParry=0"}

	// 被拒的出招不松格挡（客户端还按着键）。
	press()
	got := f.cast(f.b, basicAttack, f.a)
	pvpCheck(t, "被拒", got, "m1(i:2,s:8550)", "m1(i:2,s:9084)")
	if !isParrying(f.b) || f.b.parrySlot == 0 {
		t.Fatal("出招被拒不应松手动格挡")
	}

	f.pump(time.Second)
	f.jianghu(f.b)
	got = f.cast(f.b, basicAttack, f.a)
	if len(got) < 9 || strings.Join(got[2:9], " | ") != strings.Join(release, " | ") {
		t.Fatalf("受理簇里 CurSkillTarget 之后应是松开簇:\n got: %s", strings.Join(got, " | "))
	}
	if isParrying(f.b) || f.b.parrySlot != 0 {
		t.Fatal("出招后应已松手动格挡、放掉槽位")
	}
	for _, buff := range f.s.buffsOf(playerHandle(f.b)) {
		if buff.id == parryBuffName {
			t.Fatal("出招后身上不该再有 BuffInParry")
		}
	}
	pvpBefore(t, "a", f.take(f.a), "b:CurSkillTarget=a", "b:InParry=0")

	// 出架招同样先松：官服形态的松开簇（CurSkillTarget 是自己）。先等普攻的公共冷却走完
	// （换套路共享冷却闸）。
	f.pump(3 * time.Second)
	press()
	got = f.cast(f.b, stanceJSC, f.b)
	pvpCheck(t, "架招受理前 9 帧", got[:9], append([]string{"b:CurSkillID=" + stanceJSC, "b:CurSkillTarget=b"}, release...)...)
	if isParrying(f.b) {
		t.Fatal("出架招后应已松手动格挡")
	}
}

// newStanceFixture 架招用例的 PvP 夹具：a 对 b 敌对，三个人的面板都已对基线（挂 buff 的
// 属性位变化帧才是纯增量）。
func newStanceFixture(t *testing.T) *pvpFixture {
	t.Helper()
	f := newPvpFixture(t)
	f.jianghu(f.a)
	for _, pl := range []*Player{f.a, f.b, f.c} {
		f.s.markPanelSynced(pl)
		f.s.markSkillParamsSynced(pl)
	}
	return f
}

// learn 学几招（View40 技能行），技能行参数对基线。
func (f *pvpFixture) learn(pl *Player, ids ...string) {
	pl.roleState.Skills = skillRows(ids...)
	f.s.markSkillParamsSynced(pl)
}

// coolDowns 一招的个人冷却 / 公共冷却（换套路要等公共冷却走完）。
func (f *pvpFixture) coolDowns(t *testing.T, skill string) (personal, public time.Duration) {
	t.Helper()
	def, err := f.s.skillCatalog().Definition(skill, 1)
	if err != nil {
		t.Fatal(err)
	}
	return time.Duration(def.CoolDownMS) * time.Millisecond, time.Duration(def.PublicCoolDownMS) * time.Millisecond
}

// stanceOf 出一招架招并放完判定帧，清空在途帧。
func (f *pvpFixture) stanceOf(pl *Player, skill string) {
	f.drain()
	f.cast(pl, skill, pl)
	f.drain()
	f.pump(time.Second)
	f.drain()
}

// buffsTextOf 身上通用 buff 的「ID,剩余整秒」清单（持久 buff 记 0；叠层带 层数/上限）。
func (f *pvpFixture) buffsTextOf(pl *Player) string {
	var parts []string
	for _, buff := range f.s.buffsOf(playerHandle(pl)) {
		part := buff.id + ",0"
		if !buff.expireAt.IsZero() {
			part = buff.id + "," + strconv.Itoa(int(buff.expireAt.Sub(combatNow())/time.Second)) + "s"
			if buff.overlay > 0 {
				part += "×" + strconv.Itoa(buff.stacks) + "/" + strconv.Itoa(buff.overlay)
			}
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, "|")
}

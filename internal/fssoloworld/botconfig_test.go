// botconfig_test.go AI 玩家设置（botconfig.go）：套路预设目录（只收玩家招 / 字表过滤 /
// 回落套路名 / 同名去重）、skills= 解析、选项校验、落到克隆档上、gm bot 的回执与清单、
// 每击固定伤害（docs/combat/AI玩家设计书.md §七 / §十二）。
package fssoloworld

import (
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/script"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

// botGM 走 echo 的 GM 命令通道发一条命令，收回全部应答（带 `>` 前缀的原样）。
func botGM(t *testing.T, s *Server, fields ...string) string {
	t.Helper()
	client, server := net.Pipe()
	defer client.Close()
	done := make(chan string, 1)
	go func() {
		out, _ := io.ReadAll(client)
		done <- string(out)
	}()
	(&EchoConsole{srv: s}).gmCommand(server, fields)
	server.Close()
	return <-done
}

// botLines 应答去掉行首 `>` 与行尾 \r 的各行（末尾的空串不要）。
func botLines(reply string) []string {
	var out []string
	for _, line := range strings.Split(reply, "\r") {
		if line = strings.TrimPrefix(line, ">"); line != "" {
			out = append(out, line)
		}
	}
	return out
}

func botSameList(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func botSkillIDs(entries []botSkillEntry) []string {
	out := make([]string, 0, len(entries))
	for _, sk := range entries {
		out = append(out, sk.id)
	}
	return out
}

func writeBotText(t *testing.T, root, rel, body string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// botCqgf 粗浅功夫八行（自然序；01a 是 01 的变体行——测试层没有字表、不按名字去重）
// 与各自的不出原因。
var (
	botCqgf = []string{"CS_jh_cqgf01", "CS_jh_cqgf01a", "CS_jh_cqgf02", "CS_jh_cqgf03", "CS_jh_cqgf04",
		"CS_jh_cqgf05", "CS_jh_cqgf06", "CS_jh_cqgf07"}
	botCqgfReason = map[string]string{"CS_jh_cqgf01": "锁定技", "CS_jh_cqgf01a": "冲锋技",
		"CS_jh_cqgf03": "无伤害包", "CS_jh_cqgf05": "锁定技"}
	botCqgfUsable = []string{"CS_jh_cqgf02", "CS_jh_cqgf04", "CS_jh_cqgf06", "CS_jh_cqgf07"}
)

// TestBotTaoluCatalog 套路预设目录（测试层数据根：没有客户端字表）。只收玩家招、
// 按 TaoLu 分组、招按自然序、可出 / 不出分列；AI 一招都出不出的套路不进预设。
func TestBotTaoluCatalog(t *testing.T) {
	s := newNpcTestServer(t)
	c := s.botTaoluCatalog()
	if c == nil {
		t.Fatal("测试层应有技能目录")
	}
	if c.skillName != nil {
		t.Fatal("测试层数据根没有招式字表，skillName 应为 nil")
	}
	if len(c.taolus) < 100 {
		t.Fatalf("预设套路 %d 个，测试层应有两百多个", len(c.taolus))
	}
	skills := s.skillCatalog()
	for i := range c.taolus {
		tl := &c.taolus[i]
		usable := 0
		for _, sk := range tl.skills {
			if botSkillVariant(sk.id) {
				t.Errorf("预设里的变体行 %s", sk.id)
			}
			lower := strings.ToLower(sk.id)
			if strings.HasPrefix(lower, "cs_single_") || strings.HasPrefix(lower, "cs_clone_") {
				t.Errorf("禁地临时招不该进预设：%s", sk.id)
			}
			if def, err := skills.Definition(sk.id, 1); err != nil || s.botSkillUnusable(def) != sk.reason {
				t.Errorf("%s 的不出原因与定义不符：preset=%q", sk.id, sk.reason)
			}
			if sk.reason == "" {
				usable++
			}
			if c.byID[lower] != sk.id {
				t.Errorf("byID[%s]=%q", lower, c.byID[lower])
			}
		}
		if usable == 0 {
			t.Errorf("套路 %s 一招都出不出，不该进预设", tl.key)
		}
		if tl.name != tl.key {
			t.Errorf("字表缺席时套路名应回落键：%s → %q", tl.key, tl.name)
		}
		if tl.key == strings.SplitN(tl.key, "_", 2)[0] {
			t.Errorf("只剩 ConfigID 首段的归组不该进预设：%s", tl.key)
		}
		if c.byKey[tl.key] != tl {
			t.Errorf("byKey[%s] 没有指回预设", tl.key)
		}
	}
	// 粗浅功夫：键不分大小写；招按自然序（01a 紧跟 01）；02 / 04 / 06 / 07 可出。
	tl := c.find("CS_JH_CQGF")
	if tl == nil || tl.key != "cs_jh_cqgf" {
		t.Fatalf("find(CS_JH_CQGF)=%v，want cs_jh_cqgf", tl)
	}
	if got := botSkillIDs(tl.skills); !botSameList(got, botCqgf) {
		t.Fatalf("粗浅功夫的招=%v，want %v", got, botCqgf)
	}
	for _, sk := range tl.skills {
		if sk.reason != botCqgfReason[sk.id] {
			t.Errorf("%s 不出原因=%q，want %q", sk.id, sk.reason, botCqgfReason[sk.id])
		}
	}
	if id, _ := c.skillID("cs_jh_cqgf04", nil); id != "CS_jh_cqgf04" {
		t.Fatalf("skillID=%q", id)
	}
	if random := c.find("random"); random == nil || c.byKey[random.key] != random {
		t.Fatal("random 应摇出预设里的一套")
	}
	if c.find("不存在的套路") != nil || c.find("") != nil {
		t.Fatal("认不得的套路应回 nil")
	}
	if id, _ := c.skillID("没有这一招", nil); id != "" {
		t.Fatalf("认不得的招式应回空，got %q", id)
	}
	// 字表缺席时 skills= 只认 ConfigID。
	if _, err := s.botProfileOf(botConfig{skills: []string{"猛虎推山"}}); err == nil {
		t.Fatal("没有字表时不该认得招式名")
	}
	// 目录查询的行方言：首行总数、每行 7 列、末行 end。
	lines := botLines(botGM(t, s, "bot", "taolus"))
	if len(lines) != len(c.taolus)+2 || !strings.HasPrefix(lines[0], fmt.Sprintf("gm bot taolus: %d 个套路", len(c.taolus))) {
		t.Fatalf("gm bot taolus 首行 / 行数：%d 行，首行 %q", len(lines), lines[0])
	}
	if lines[len(lines)-1] != "end" {
		t.Fatalf("末行应为 end：%q", lines[len(lines)-1])
	}
	for _, line := range lines[1 : len(lines)-1] {
		if fields := strings.Split(line, "|"); len(fields) != 7 {
			t.Errorf("gm bot taolus 的行应 7 列：%q", line)
		}
	}
	if !botHasLinePrefix(lines, "cs_jh_cqgf|cs_jh_cqgf|4|4|CS_jh_cqgf02:,CS_jh_cqgf04:,CS_jh_cqgf06:,CS_jh_cqgf07:|CS_jh_cqgf01::锁定技,CS_jh_cqgf01a::冲锋技,") {
		t.Fatalf("粗浅功夫的预设行：%q", lines)
	}
	// 末列＝武器类型（各招 UseLimit 声明的兵器归类，主武器在前）；清单按主武器排序——
	// 徒手（粗浅功夫）→ 单刀 → 单剑（太极剑）→ … 匕首（金蛇刺：匕首 6 招、飞镖 1 招）。
	if !botHasLinePrefix(lines, "cs_jh_cqgf|cs_jh_cqgf|4|4|CS_jh_cqgf02:,CS_jh_cqgf04:,CS_jh_cqgf06:,CS_jh_cqgf07:|") || !botHasLineSuffix(lines, "cs_jh_cqgf|", "|徒手") {
		t.Errorf("粗浅功夫的预设行（带武器类型列）：%q", lines)
	}
	if !botHasLinePrefix(lines, "cs_wd_tjj|cs_wd_tjj|") || c.find("cs_wd_tjj").weaponNames() != "单剑" {
		t.Errorf("太极剑的武器类型应为单剑：%q", c.find("cs_wd_tjj").weaponNames())
	}
	if !botHasLinePrefix(lines, "cs_tm_jsc|cs_tm_jsc|") || c.find("cs_tm_jsc").weaponNames() != "匕首/暗器" {
		t.Errorf("金蛇刺的武器类型应为主武器匕首在前：%q", c.find("cs_tm_jsc").weaponNames())
	}
	at := func(key string) int {
		for i, line := range lines {
			if strings.HasPrefix(line, key+"|") {
				return i
			}
		}
		return -1
	}
	if !(at("cs_jh_cqgf") < at("cs_base_pgd") && at("cs_base_pgd") < at("cs_wd_tjj") && at("cs_wd_tjj") < at("cs_tm_jsc")) {
		t.Errorf("清单应按主武器排序（徒手 → 单刀 → 单剑 → … 匕首）：徒手 %d、单刀 %d、单剑 %d、匕首 %d",
			at("cs_jh_cqgf"), at("cs_base_pgd"), at("cs_wd_tjj"), at("cs_tm_jsc"))
	}
	// 同一类里仍是键序
	for i := 1; i < len(c.taolus); i++ {
		if a, b := &c.taolus[i-1], &c.taolus[i]; a.weaponRank() == b.weaponRank() && a.key > b.key {
			t.Errorf("同类里应按键序：%s 排在 %s 前", b.key, a.key)
		}
	}
}

// TestBotTaoluWeapons 套路的武器类型（botTaoluWeapons）：各招声明归类的并集、主武器在前
// （招最多的一类，平手取招序在前的）、暗器亚类并成一类且一招只记一次、一招都没声明＝徒手、
// 使用限制表缺席＝ nil（行里空列）。
func TestBotTaoluWeapons(t *testing.T) {
	limits := &skilldata.UseLimitCatalog{ByID: map[string]skilldata.UseLimitPack{
		"1":   {ID: "1", NeedWeaponTypes: []int32{101}},
		"2":   {ID: "2", NeedWeaponTypes: []int32{102}},
		"3":   {ID: "3", NeedWeaponTypes: []int32{103}},
		"11":  {ID: "11", NeedWeaponTypes: []int32{111, 112, 113, 114, 115}}, // 暗器手法：一招声明五件
		"130": {ID: "130", NeedWeaponTypes: []int32{130}},                    // 表外的兵器
		"9":   {ID: "9"},                                                     // 没有武器声明的包（LogicState）
	}}
	skills := func(ids ...string) []botSkillEntry {
		out := make([]botSkillEntry, 0, len(ids))
		for _, id := range ids {
			out = append(out, botSkillEntry{id: id})
		}
		return out
	}
	for _, tc := range []struct {
		name    string
		skills  []botSkillEntry
		limitOf map[string]string
		want    string
	}{
		{"一招都没声明＝徒手", skills("a", "b"), nil, "徒手"},
		{"声明的包里没有武器行＝徒手", skills("a"), map[string]string{"a": "9"}, "徒手"},
		{"单武器", skills("a", "b", "c"), map[string]string{"a": "2", "b": "2", "c": "2"}, "单剑"},
		{"主武器＝招最多的一类", skills("a", "b", "c", "d"), map[string]string{"a": "1", "b": "1", "c": "1", "d": "3"}, "单刀/匕首"},
		{"一样多取招序在前的", skills("a", "b"), map[string]string{"a": "3", "b": "1"}, "匕首/单刀"},
		{"暗器亚类并成一类、一招只记一次", skills("a", "b", "c"), map[string]string{"a": "11", "b": "2", "c": "11"}, "暗器/单剑"},
		{"声明五件暗器的那一招比主武器时也只算一招", skills("a", "b", "c", "d"), map[string]string{"a": "11", "b": "2", "c": "2", "d": "2"}, "单剑/暗器"},
		{"表外的兵器按号命名", skills("a", "b", "c"), map[string]string{"a": "130", "b": "130", "c": "2"}, "兵器130/单剑"},
	} {
		got := botTaoluWeapons(limits, tc.skills, tc.limitOf)
		if names := (&botTaolu{weapons: got}).weaponNames(); names != tc.want {
			t.Errorf("%s：武器类型=%q，want %q", tc.name, names, tc.want)
		}
	}
	if got := botTaoluWeapons(nil, skills("a"), map[string]string{"a": "2"}); got != nil {
		t.Errorf("使用限制表缺席应回 nil，got %q", (&botTaolu{weapons: got}).weaponNames())
	}
	// 武器类型名与排序号：暗器亚类同一号、弓箭同一号、表外兵器按号。
	for itemType, want := range map[int32]string{
		101: "单刀/101", 108: "短棍/108", 111: "暗器/110", 117: "暗器/110", 119: "弓箭/119", 122: "重剑/122",
		123: "拳刃/123", 124: "笔/124", 125: "扇/125", 126: "琴/126", 127: "弓箭/119", 129: "长斧/129", 130: "兵器130/130",
	} {
		name, rank := botWeaponType(itemType)
		if got := name + "/" + strconv.Itoa(int(rank)); got != want {
			t.Errorf("botWeaponType(%d)=%s，want %s", itemType, got, want)
		}
	}
	// 徒手的排序号是 0：排在所有兵器前面（清单序见 TestBotTaoluCatalog）
	if got := botTaoluWeapons(limits, skills("a", "b"), nil); len(got) != 1 || got[0] != (botWeapon{name: botWeaponUnarmed}) {
		t.Errorf("一招都没声明的应只有徒手一项、排序号 0：%+v", got)
	}
	if (&botTaolu{}).weaponRank() != 1<<30 || (&botTaolu{}).weaponNames() != "" {
		t.Errorf("没算出武器类型的：排序号应排最后、行里空列")
	}
}

func botHasLinePrefix(lines []string, prefix string) bool {
	for _, line := range lines {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return false
}

// botHasLineSuffix 有没有一行以 prefix 开头、以 suffix 收尾。
func botHasLineSuffix(lines []string, prefix, suffix string) bool {
	for _, line := range lines {
		if strings.HasPrefix(line, prefix) && strings.HasSuffix(line, suffix) {
			return true
		}
	}
	return false
}

// TestBotTaoluCatalogNamed 字表在位（临时数据根铺 text/chineses）：没名字的行不收、
// 同招的变体行只留先到的、套路名先查 stringname 再查回落字表（长句不算套路名）。
func TestBotTaoluCatalogNamed(t *testing.T) {
	// 先按测试层（无字表）看一眼螳螂拳有哪些招：字表里给它们全登名字。
	before := newNpcTestServer(t).botTaoluCatalog()
	tlq := before.find("cs_jh_tlq")
	if tlq == nil || len(tlq.skills) == 0 {
		t.Skipf("测试层没有螳螂拳：%v", tlq)
	}
	names := "\xEF\xBB\xBF// 招式名\nCS_jh_cqgf01=舞花坐山\r\nCS_jh_cqgf02=猛虎推山\r\nCS_jh_cqgf04=猛虎推山\r\n" +
		"CS_jh_cqgf03=怀中抱月\nCS_jh_cqgf05=倒步七星\r\nCS_tanshe=弹射效果 测试\r\n; 分号注释\r\n" +
		"CS_wd_tjj04=燕子掠波\r\nCS_jh_dgjj02=挑灯看剑\r\n"
	for _, sk := range tlq.skills {
		names += sk.id + "=螳螂" + sk.id[len(sk.id)-2:] + "\r\n"
	}
	root := t.TempDir()
	writeBotText(t, root, "text/chineses/string_skill_desc.idres", names)
	writeBotText(t, root, "text/chineses/stringname.idres", "cs_jh_cqgf=粗浅功夫\r\n")
	writeBotText(t, root, "text/chineses/interface.idres", "CS_wd_tjj=太极剑\r\n")
	writeBotText(t, root, "text/chineses/desc.idres", "cs_jh_dgjj=无我剑诀\r\n")
	writeBotText(t, root, "text/chineses/desc2.idres", "cs_jh_tlq=这一行是一段很长的描述文字超过十六个字了\r\n")
	t.Setenv("NINEYIN_DATA_ROOT", root)
	resetNeiGongCatalog()
	t.Cleanup(resetNeiGongCatalog)
	resetBookOrder()
	t.Cleanup(resetBookOrder)
	resetItemCatalog()
	t.Cleanup(resetItemCatalog)
	resetBotTaoluCatalog()
	t.Cleanup(resetBotTaoluCatalog)
	s := newNpcTestServer(t)
	c := s.botTaoluCatalog()
	if c == nil || c.skillName == nil {
		t.Fatalf("字表在位：catalog=%v skillName=%v", c, c.skillName)
	}
	// 粗浅功夫：没登名字的 06 / 07 不进预设；02 与 04 同名只留 02（自然序在前的）。
	tl := c.find("粗浅功夫") // 套路显示名
	if tl == nil || tl.key != "cs_jh_cqgf" || tl.name != "粗浅功夫" {
		t.Fatalf("find(粗浅功夫)=%+v", tl)
	}
	if want := []string{"CS_jh_cqgf01", "CS_jh_cqgf02", "CS_jh_cqgf03", "CS_jh_cqgf05"}; !botSameList(botSkillIDs(tl.skills), want) {
		t.Fatalf("字表在位时粗浅功夫的招=%v，want %v", botSkillIDs(tl.skills), want)
	}
	if got := c.skillName.of("cs_JH_CQGF02"); got != "猛虎推山" { // 键不分大小写
		t.Fatalf("skillName=%q", got)
	}
	if got := c.bySkill["猛虎推山"]; !botSameList(got, []string{"CS_jh_cqgf02"}) {
		t.Fatalf("bySkill[猛虎推山]=%v", got)
	}
	if id, _ := c.skillID("猛虎推山", nil); id != "CS_jh_cqgf02" {
		t.Fatalf("按显示名取招=%q", id)
	}
	for _, dropped := range []string{"cs_jh_cqgf06", "cs_tanshe", "cs_single_huagmz", "cs_clone_gdj_003"} {
		if _, ok := c.byID[dropped]; ok {
			t.Errorf("%s 不该进预设索引", dropped)
		}
	}
	for _, tl := range c.taolus {
		for _, sk := range tl.skills {
			if sk.name == "" || strings.EqualFold(sk.name, sk.id) {
				t.Errorf("字表在位时没名字的行进了预设：%s", sk.id)
			}
		}
	}
	// 套路名回落：stringname 没登的依次查 interface / desc；长句不算套路名，显示键。
	for key, want := range map[string]string{"cs_wd_tjj": "太极剑", "cs_jh_dgjj": "无我剑诀", "cs_jh_tlq": "cs_jh_tlq"} {
		tl := c.find(key)
		if tl == nil || tl.name != want || c.find(want) != tl {
			t.Errorf("套路 %s 的名=%+v，want %q", key, tl, want)
		}
	}
	if tl := c.find("cs_wd_tjj"); tl == nil || !botSameList(botSkillIDs(tl.skills), []string{"CS_wd_tjj04"}) {
		t.Fatalf("太极剑只该剩登了名字的燕子掠波：%v", tl)
	}
}

// TestBotIDresSubset 字表取条目：BOM / 注释 / 重复键首见胜出 / 键不分大小写 / 档不在。
func TestBotIDresSubset(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.idres")
	if err := os.WriteFile(path, []byte("\xEF\xBB\xBF// 注释\r\n; 注释\r\nCS_A=甲\r\ncs_b=乙\r\nCS_A=丙\r\nnoeq\r\n=c\r\n  cs_c  =  丙  \r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := botIDresSubset(path, map[string]bool{"cs_a": true, "cs_b": true, "cs_c": true})
	want := map[string]string{"cs_a": "甲", "cs_b": "乙", "cs_c": "丙"}
	if len(got) != len(want) {
		t.Fatalf("got %v，want %v", got, want)
	}
	for key, value := range want {
		if got[key] != value {
			t.Errorf("[%s]=%q，want %q", key, got[key], value)
		}
	}
	if botIDresSubset(filepath.Join(t.TempDir(), "没有这张表.idres"), map[string]bool{"x": true}) != nil {
		t.Fatal("档不在应回 nil")
	}
}

// TestBotResolveSkills skills= 的招式串：ConfigID 与显示名都认、分隔符（含全角）、
// 名字里带顿号的招、重名招、预设清单外的行按 ConfigID 原样认。
func TestBotResolveSkills(t *testing.T) {
	dupe := &botTaolu{key: "k2", skills: []botSkillEntry{{id: "X_2", name: "同名"}}}
	cat := &botTaoluCatalog{
		byID: map[string]string{"skill_a": "Skill_a", "cs_jh_cqgf04": "CS_jh_cqgf04"},
		bySkill: map[string][]string{
			"猛虎推山": {"CS_jh_cqgf04"}, "同名": {"X_1", "X_2"}, "易骨伐髓（臂力、身法）": {"Y_1"},
		},
	}
	for _, tc := range []struct {
		name    string
		tokens  []string
		within  *botTaolu
		want    []string
		wantErr string
	}{
		{"ConfigID 不分大小写 + 显示名", []string{"Skill_A,猛虎推山"}, nil, []string{"Skill_a", "CS_jh_cqgf04"}, ""},
		{"全角逗号 / 分号 / 竖线 / 斜杠与空白", []string{"猛虎推山，Skill_A；CS_jh_cqgf04 | Skill_a / 猛虎推山"}, nil,
			[]string{"CS_jh_cqgf04", "Skill_a"}, ""},
		{"名字里带顿号的招", []string{"易骨伐髓（臂力、身法）、猛虎推山"}, nil, []string{"Y_1", "CS_jh_cqgf04"}, ""},
		{"顿号隔开的两招", []string{"猛虎推山、Skill_A"}, nil, []string{"CS_jh_cqgf04", "Skill_a"}, ""},
		{"分几个 skills= 给、去重保序", []string{"猛虎推山", "Skill_A,猛虎推山"}, nil, []string{"CS_jh_cqgf04", "Skill_a"}, ""},
		{"重名定不了", []string{"同名"}, nil, nil, "重名"},
		{"重名招在该套路里找", []string{"同名"}, dupe, []string{"X_2"}, ""},
		{"认不得", []string{"猛虎推山,没有这一招"}, nil, nil, "招式无法识别：没有这一招"},
	} {
		got, err := botResolveSkills(nil, cat, tc.tokens, tc.within)
		if tc.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("%s: err=%v，want 含 %q", tc.name, err, tc.wantErr)
			}
			continue
		}
		if err != nil || !botSameList(got, tc.want) {
			t.Errorf("%s: got %v, %v；want %v", tc.name, got, err, tc.want)
		}
	}
	if _, err := botResolveSkills(nil, cat, []string{"同名"}, nil); err == nil || !strings.Contains(err.Error(), "X_1、X_2") {
		t.Fatalf("重名应列出全部候选：%v", err)
	}
	// 预设清单外的行按 ConfigID 原样认（禁地散招不进预设，但配得出来）；内功不是招式。
	s := newNpcTestServer(t)
	skills := s.skillCatalog()
	if !botMoveByID(skills, "CS_jh_cqgf04") || botMoveByID(skills, "ng_wd_001") || botMoveByID(nil, "CS_jh_cqgf04") {
		t.Fatal("botMoveByID：招式 / 内功 / 无目录")
	}
	if got, err := botResolveSkills(skills, s.botTaoluCatalog(), []string{"CS_single_huagmz"}, nil); err != nil || !botSameList(got, []string{"CS_single_huagmz"}) {
		t.Fatalf("预设清单外的行应按 ConfigID 认：got %v, %v", got, err)
	}
	for _, bad := range []string{"ng_wd_001", "没有这一招"} {
		if _, err := botResolveSkills(skills, s.botTaoluCatalog(), []string{bad}, nil); err == nil {
			t.Fatalf("%s 应报错", bad)
		}
	}
}

// TestBotNaturalLess ConfigID 的自然序：数字段按数值比。
func TestBotNaturalLess(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"CS_x09", "CS_x10", true},
		{"CS_x9", "CS_x10", true},
		{"CS_x02", "CS_x10", true},
		{"CS_x10", "CS_x09", false},
		{"CS_x1", "CS_x1", false},
		{"CS_x1", "CS_x1a", true},
		{"CS_a2", "CS_b1", true},
	} {
		if got := botNaturalLess(tc.a, tc.b); got != tc.want {
			t.Errorf("botNaturalLess(%s, %s)=%v，want %v", tc.a, tc.b, got, tc.want)
		}
	}
}

// TestBotProfileOf gm bot spawn 的选项解析：套路 / 招式 / 层数 / 内功的各项口径，
// 任何一项不认得都报错。
func TestBotProfileOf(t *testing.T) {
	s := newNpcTestServer(t)
	ng := s.neiGongCatalogOf()
	meta, ok := ng.BookMetaOf("ng_wd_001")
	if !ok || meta.Name == "" {
		t.Fatalf("测试层应有内功 ng_wd_001：%+v %v", meta, ok)
	}
	maxLevel := int(ng.MaxLevelOf(meta.StaticData))
	if maxLevel < 10 {
		t.Fatalf("ng_wd_001 的数据满层=%d", maxLevel)
	}
	// 空配置：克隆档案原样。
	if p, err := s.botProfileOf(botConfig{}); err != nil || len(p.skills) != 0 || p.taolu != nil || p.neigong != "" || p.hp != 0 || p.dmg != 0 {
		t.Fatalf("空配置：%+v, %v", p, err)
	}
	// 只给套路：整套学会，AI 只出其中可出的。
	p, err := s.botProfileOf(botConfig{taolu: "cs_jh_cqgf", level: 3})
	if err != nil {
		t.Fatal(err)
	}
	var learned []string
	for _, sk := range p.skills {
		learned = append(learned, sk.id)
		if sk.level != 3 || sk.cap < 3 {
			t.Errorf("%s 层=%d 上限=%d，want 层 3", sk.id, sk.level, sk.cap)
		}
	}
	if !botSameList(learned, botCqgf) {
		t.Fatalf("整套学会的招=%v，want %v", learned, botCqgf)
	}
	if !botSameList(p.use, botCqgfUsable) {
		t.Fatalf("AI 可出的招=%v，want %v", p.use, botCqgfUsable)
	}
	if p.taolu == nil || p.taolu.key != "cs_jh_cqgf" {
		t.Fatalf("套路=%v", p.taolu)
	}
	receipt := strings.Join(s.botReceipt(p), "\n")
	for _, want := range []string{"套路=cs_jh_cqgf cs_jh_cqgf（8 招，AI 可出 4 招）", "已学=", "CS_jh_cqgf01a（冲锋技）", "不出="} {
		if !strings.Contains(receipt, want) {
			t.Errorf("回执缺 %q：%q", want, receipt)
		}
	}
	// 套路 + 显式招式：整套照学，只出列出的（保序；锁定技列了也学、但注明不出）。
	p, err = s.botProfileOf(botConfig{taolu: "cs_jh_cqgf", skills: []string{"CS_jh_cqgf01", "CS_jh_cqgf02"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.skills) != len(botCqgf) || !botSameList(p.use, []string{"CS_jh_cqgf01", "CS_jh_cqgf02"}) {
		t.Fatalf("套路＋招式：学会 %d 招，可出 %v", len(p.skills), p.use)
	}
	if p.skills[0].id != "CS_jh_cqgf01" || p.skills[0].unusable != "锁定技" {
		t.Fatalf("锁定技应学会并注明不出：%+v", p.skills[0])
	}
	// 只给招式：没有套路，回执的抬头是「招式=」。
	p, err = s.botProfileOf(botConfig{skills: []string{"cs_jh_cqgf04"}})
	if err != nil || p.taolu != nil || !botSameList(p.use, []string{"CS_jh_cqgf04"}) {
		t.Fatalf("只给招式：%+v, %v", p, err)
	}
	if receipt = strings.Join(s.botReceipt(p), "\n"); !strings.Contains(receipt, "招式=CS_jh_cqgf04 L") || strings.Contains(receipt, "不出=") {
		t.Fatalf("回执 %q", receipt)
	}
	// 层数：超出该招可修炼满层的夹到满层；缺省满层。
	_, cap := s.botSkillLevelOf("CS_wd_tjj04", 0)
	if cap < 2 {
		t.Fatalf("CS_wd_tjj04 可修炼满层=%d", cap)
	}
	for _, tc := range []struct{ wanted, want int }{{1, 1}, {2, 2}, {999, cap}, {0, cap}} {
		if got, _ := s.botSkillLevelOf("CS_wd_tjj04", tc.wanted); got != tc.want {
			t.Errorf("level=%d → %d，want %d", tc.wanted, got, tc.want)
		}
	}
	if p, err = s.botProfileOf(botConfig{skills: []string{"CS_wd_tjj04"}, level: 999}); err != nil || p.skills[0].level != cap {
		t.Fatalf("level=999：%+v, %v", p.skills, err)
	}
	// 内功：号或显示名都认；层缺省满层，超出夹到满层。
	for _, tc := range []struct {
		neigong string
		level   int
		want    int
	}{
		{"ng_wd_001", 0, maxLevel}, {meta.Name, 0, maxLevel}, {"NG_WD_001", 5, 5},
		{meta.Name, 999, maxLevel}, {meta.Name, 1, 1},
	} {
		p, err := s.botProfileOf(botConfig{neigong: tc.neigong, ngLevel: tc.level})
		if err != nil || p.neigong != "ng_wd_001" || p.ngName != meta.Name || p.ngLevel != tc.want || p.ngMax != maxLevel {
			t.Errorf("neigong=%s nglevel=%d：%+v, %v", tc.neigong, tc.level, p, err)
		}
	}
	p, err = s.botProfileOf(botConfig{hp: 5000, dmg: 7})
	if err != nil || p.hp != 5000 || p.dmg != 7 {
		t.Fatalf("hp / dmg：%+v, %v", p, err)
	}
	if receipt = strings.Join(s.botReceipt(p), "\n"); !strings.Contains(receipt, "血上限白板=5000") || !strings.Contains(receipt, "每击伤害=7") {
		t.Fatalf("回执 %q", receipt)
	}
	// 不认得的一律报错，不静默少学。
	for _, tc := range []struct {
		cfg  botConfig
		want string
	}{
		{botConfig{taolu: "没有这套"}, "未知套路"},
		{botConfig{skills: []string{"x"}}, "招式无法识别"},
		{botConfig{skills: []string{"ng_wd_001"}}, "招式无法识别：ng_wd_001"}, // 内功号不是招式
		{botConfig{neigong: "没有这门"}, "未知内功"},
		{botConfig{hp: -1}, "非负整数"},
		{botConfig{dmg: -1}, "非负整数"},
	} {
		if _, err := s.botProfileOf(tc.cfg); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%+v：err=%v，want 含 %q", tc.cfg, err, tc.want)
		}
	}
	// random：摇定的必是预设里的一套。
	if p, err = s.botProfileOf(botConfig{taolu: "random"}); err != nil || p.taolu == nil || s.botTaoluCatalog().byKey[p.taolu.key] != p.taolu {
		t.Fatalf("random：%+v, %v", p.taolu, err)
	}
}

// TestBotProfileApply 设置落到克隆档上：招式改层 / 新学（修炼上限＝可修炼满层）、
// 内功建书并设为运行内功、血上限白板；没配置的项不动。
func TestBotProfileApply(t *testing.T) {
	s := newNpcTestServer(t)
	meta, _ := s.neiGongCatalogOf().BookMetaOf("ng_wd_001")
	st := &rolestate.RoleState{HP: 300, CurHP: 120, Skills: []rolestate.StarterSkill{
		{ConfigID: "CS_jh_cqgf04", Level: 2, MaxLevel: 5, Fill: 300},
	}}
	p, err := s.botProfileOf(botConfig{taolu: "cs_jh_cqgf", level: 4, neigong: meta.Name, ngLevel: 6, hp: 5000})
	if err != nil {
		t.Fatal(err)
	}
	s.botProfileApply(p, st)
	if st.HP != 5000 || st.CurHP != 120 {
		t.Fatalf("血上限白板=%d CurHP=%d，want 5000 / 120（当前血是登场时归零的，botlogin.go）", st.HP, st.CurHP)
	}
	skills := s.skillCatalog()
	for _, sk := range p.skills {
		def, _ := skills.Definition(sk.id, 1)
		index := skillIndexOf(st, sk.id)
		if index < 0 {
			t.Errorf("%s 没学到档上", sk.id)
			continue
		}
		row := &st.Skills[index]
		if row.Level != 4 || row.MaxLevel < 4 || row.Fill != 0 {
			t.Errorf("%s 行=%+v，want 层 4、上限不低于 4、进度归零", sk.id, *row)
		}
		if sk.id == "CS_jh_cqgf04" { // 已学的行：改层不换行，修炼上限只抬不降（5 ≥ 4，维持）
			if row.MaxLevel != 5 {
				t.Errorf("已学的行修炼上限被改动：%+v", *row)
			}
		} else if row.StaticData != def.StaticData || row.ItemType != def.ItemType || row.MaxLevel != sk.cap {
			t.Errorf("%s 新学行=%+v，want 学书同形 StaticData=%d ItemType=%d 上限=%d",
				sk.id, *row, def.StaticData, def.ItemType, sk.cap)
		}
		for i, other := range st.Skills {
			if other.ConfigID == sk.id && i != index {
				t.Errorf("%s 占了两行", sk.id)
			}
		}
		// 伴生形态行（目录有这一招 <招式>_hide* / _sky 的才随之学会，skillhide.go）：层、上限
		// 跟主招；再授一次不重复记档（幂等）。
		for _, form := range skillVariantsOf(skills, sk.id) {
			index := skillIndexOf(st, form.ID)
			if index < 0 {
				t.Errorf("%s 的形态行 %s 没学到档上", sk.id, form.ID)
				continue
			}
			if row := st.Skills[index]; row.Level != 4 || row.MaxLevel < 4 {
				t.Errorf("%s 的形态行 %s =%+v，want 层 4、上限不低于 4", sk.id, form.ID, row)
			}
			if again := grantSkillVariants(st, skills, sk.id, sk.cap); len(again) != 0 {
				t.Errorf("%s 的形态行重复记档: %v", sk.id, again)
			}
		}
	}
	if book := equipBookOf(st, "ng_wd_001"); book == nil || st.CurNeiGong != "ng_wd_001" {
		t.Fatalf("内功书=%v 运行内功=%q", book, st.CurNeiGong)
	} else if book.Level != 6 || book.MaxLevel < 6 || book.MaxPower != bookBasePower+20*5 {
		t.Errorf("内功书=%+v，want 6 层（逐层升上去的终态）", *book)
	}
	// 没配置的项不动。
	plain, _ := s.botProfileOf(botConfig{dmg: 3})
	kept := &rolestate.RoleState{HP: 300, CurHP: 120, Skills: []rolestate.StarterSkill{{ConfigID: "CS_jh_cqgf04", Level: 2, MaxLevel: 5, Fill: 300}}}
	s.botProfileApply(plain, kept)
	if kept.HP != 300 || kept.CurHP != 120 || len(kept.Skills) != 1 || kept.Skills[0].Fill != 300 || kept.CurNeiGong != "" {
		t.Fatalf("没配置的项被动了：%+v", kept)
	}
}

// TestGmBotSpawnConfigured gm bot spawn 带设置生成：回执、克隆档、生成者档不动、
// list 的 12 列、机器人不存档；选项错了零生成；sex= 被拒（性别与生成者一致，裁决）。
func TestGmBotSpawnConfigured(t *testing.T) {
	f := newCombatFixture(t, 8, nil)
	bf := botOwnerPrep(t, f)
	f.take()
	s := f.s
	ng := s.neiGongCatalogOf()
	meta, _ := ng.BookMetaOf("ng_wd_001")
	maxLevel := int(ng.MaxLevelOf(meta.StaticData))
	ownerHP, ownerNeiGong := f.pl.roleState.HP, f.pl.roleState.CurNeiGong
	ownerSkills := append([]rolestate.StarterSkill(nil), f.pl.roleState.Skills...)
	got := botGM(t, s, "bot", "机器人主", "spawn", "taolu=cs_jh_cqgf", "neigong="+meta.Name,
		"hp=5000", "dmg=7", "level=2", "name=测试打手")
	for _, want := range []string{
		"gm bot 机器人主: spawned 1 bot(s) mode=follow",
		"套路=cs_jh_cqgf cs_jh_cqgf（8 招，AI 可出 4 招）",
		fmt.Sprintf("内功=ng_wd_001 %s L%d/%d（运行）", meta.Name, maxLevel, maxLevel),
		"血上限白板=5000", "每击伤害=7", "测试打手",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("回执缺 %q：%q", want, got)
		}
	}
	if !strings.HasSuffix(got, ">end\r") {
		t.Fatalf("回执应以 >end 收尾：%q", got)
	}
	bots := s.botOwned(f.pl)
	if len(bots) != 1 {
		t.Fatalf("应生成 1 只，got %d", len(bots))
	}
	bot := bots[0]
	if bot.Name != "测试打手" || bot.bot.dmg != 7 || bot.bot.taolu == nil || bot.bot.taolu.key != "cs_jh_cqgf" ||
		!botSameList(bot.bot.skillSet, botCqgfUsable) {
		t.Fatalf("机器人身上的设置：name=%q dmg=%d taolu=%v skills=%v", bot.Name, bot.bot.dmg, bot.bot.taolu, bot.bot.skillSet)
	}
	// 设置落在克隆出来的那一份档上。
	for _, id := range botCqgf {
		if index := skillIndexOf(&bot.roleState, id); index < 0 || bot.roleState.Skills[index].Level != 2 {
			t.Errorf("%s 应已学到克隆档上、2 层（index=%d）", id, index)
		}
	}
	if bot.roleState.CurNeiGong != "ng_wd_001" || bot.roleState.HP != 5000 {
		t.Fatalf("克隆档：运行内功=%q 血上限白板=%d", bot.roleState.CurNeiGong, bot.roleState.HP)
	}
	// 性别必须与生成者一致（2026-12-08 用户裁决）：克隆档连 Sex 带外观原样。
	if bot.roleState.Sex != f.pl.roleState.Sex {
		t.Fatalf("克隆档 Sex=%d，生成者=%d（性别必须一致）", bot.roleState.Sex, f.pl.roleState.Sex)
	}
	st := &bot.combat
	st.mu.Lock()
	maxHP := st.live.maxHP
	st.mu.Unlock()
	if maxHP < 5000 {
		t.Fatalf("总血量=%d，应不低于血上限白板 5000", maxHP)
	}
	// 生成者的档一个字段没动（机器人永不存档，设置也不回写）。
	if f.pl.roleState.HP != ownerHP || f.pl.roleState.CurNeiGong != ownerNeiGong || len(f.pl.roleState.Skills) != len(ownerSkills) {
		t.Fatalf("生成者的档被动了：HP %d→%d 内功 %q→%q 招 %d→%d", ownerHP, f.pl.roleState.HP,
			ownerNeiGong, f.pl.roleState.CurNeiGong, len(ownerSkills), len(f.pl.roleState.Skills))
	}
	// 生成者的档一个字段没动（机器人永不存档，设置也不回写）。
	if f.pl.roleState.HP != ownerHP || f.pl.roleState.CurNeiGong != ownerNeiGong || len(f.pl.roleState.Skills) != len(ownerSkills) {
		t.Fatalf("生成者的档被动了：HP %d→%d 内功 %q→%q 招 %d→%d", ownerHP, f.pl.roleState.HP,
			ownerNeiGong, f.pl.roleState.CurNeiGong, len(ownerSkills), len(f.pl.roleState.Skills))
	}
	// list：12 列（末列分类，没配 -）。
	var row []string
	for _, line := range botLines(botGM(t, s, "bot", "机器人主", "list")) {
		if strings.HasPrefix(line, "测试打手|") {
			row = strings.Split(line, "|")
		}
	}
	if len(row) != 12 {
		t.Fatalf("list 应 12 列：%v", row)
	}
	if row[1] != "follow" || row[6] != "4" || row[7] != "cs_jh_cqgf" || row[8] != "ng_wd_001" || row[9] != meta.Name || !regexp.MustCompile(`^\d+/\d+$`).MatchString(row[10]) || row[11] != "-" {
		t.Fatalf("list 行：%v", row)
	}
	if n := bf.saves.Load(); n != 0 {
		t.Fatalf("机器人不存档，存档 %d 次", n)
	}
	// 选项错了零生成（场上还是那一只）；sex= 一律拒绝（性别与生成者一致，裁决）。
	for _, tc := range [][2]string{
		{"taolu=x", "未知套路"}, {"skills=x", "招式无法识别"}, {"neigong=x", "未知内功"},
		{"level=abc", "不在"}, {"hp=0", "不在"}, {"dmg=-1", "不在"}, {"nglevel=0x", "不在"},
		{"sex=女", "性别不改"}, {"sex=random", "性别不改"},
	} {
		if got := botGM(t, s, "bot", "机器人主", "spawn", tc[0]); !strings.Contains(got, tc[1]) || len(s.botOwned(f.pl)) != 1 {
			t.Errorf("选项 %s 应报 %q 且零生成：%q", tc[0], tc[1], got)
		}
	}
	// 不带设置的生成照旧（克隆档案原样）。
	if got := botGM(t, s, "bot", "机器人主", "spawn", "name=白板", "mode=assist"); !strings.Contains(got, "spawned 1 bot(s) mode=assist") ||
		strings.Contains(got, "套路=") {
		t.Fatalf("白板生成：%q", got)
	}
	bots = s.botOwned(f.pl)
	if len(bots) != 2 {
		t.Fatalf("应 2 只，got %d", len(bots))
	}
	for _, b := range bots {
		if b.Name == "白板" && (b.bot.skillSet != nil || b.bot.taolu != nil || b.bot.dmg != 0 || b.roleState.HP != ownerHP || b.bot.mode != botAssist) {
			t.Fatalf("白板机器人应克隆档案原样：skills=%v taolu=%v dmg=%d", b.bot.skillSet, b.bot.taolu, b.bot.dmg)
		}
	}
	// 名字里的空格占好几个字段：解散按接回去的名字比；竖线不搅乱 list 的列（回执里
	// 的名字照原样）。
	for _, tc := range [][3]string{{"带_空格", "带 空格", "带 空格"}, {"甲|乙", "甲|乙", "甲｜乙"}} {
		if got := botGM(t, s, "bot", "机器人主", "spawn", "name="+tc[0]); !strings.Contains(got, ">"+tc[1]+"\r") {
			t.Fatalf("名字 %s 的回执：%q", tc[0], got)
		}
		if n := len(s.botOwned(f.pl)); n != 3 {
			t.Fatalf("名字 %s：应 3 只，got %d", tc[0], n)
		}
		var row []string
		for _, line := range botLines(botGM(t, s, "bot", "机器人主", "list")) {
			if fields := strings.Split(line, "|"); len(fields) == 12 && fields[0] == tc[2] {
				row = fields
			}
		}
		if len(row) != 12 || row[7] != "-" {
			t.Fatalf("名字 %q 的 list 行：%v", tc[2], row)
		}
		args := append([]string{"bot", "机器人主", "dismiss"}, strings.Split(tc[0], "_")...)
		if got := botGM(t, s, args...); !strings.Contains(got, "dismissed "+tc[1]) || len(s.botOwned(f.pl)) != 2 {
			t.Fatalf("解散 %q：%q", tc[1], got)
		}
	}
	if got := botGM(t, s, "bot", "机器人主", "clear"); !strings.Contains(got, "cleared 2 bot(s)") {
		t.Fatalf("清除：%q", got)
	}
}

// TestBotBuildCarriesSex 克隆人在生成者眼里的建档（0x28；走真实链：botSpawn → 无连接登录 →
// 首条活动消息 → presenceEnter）：女号的克隆人带 Sex=1，男号的不带——官服女性玩家建档形
// （群战包女 441 帧全带、男 1,151 帧全不带；entergen/bystander.go）。客户端对玩家对象没有 Sex
// 即按 0（男）处理：漏了它，女号的克隆人只有身体是女的、动作和头都是男的、模型变形（真机
// 2026-12-08 用户报）。性别恒等于生成者（同日用户裁决）。两例各自一台服务器，克隆人逐例下场
// （botSpawn 走 clientReady 挂的 30 秒兜底物化账随下场撤销，不留给后面的用例）。
func TestBotBuildCarriesSex(t *testing.T) {
	for _, tc := range []struct {
		label string
		owner rolestate.RoleState
	}{
		{"女号", rolestate.RoleState{Sex: 2, Appearance: []string{
			"", `icon\players\girl01_create.png`, "捏脸", "", `obj\char\g_hair\g_hair1`,
		}, Equips: rolestate.StarterEquips(2, "", 0)}},
		{"男号", rolestate.RoleState{Sex: 1, Appearance: []string{
			"", `icon\players\boy03_create.png`, "捏脸", "", `obj\char\b_hair\b_hair4`,
		}, Equips: rolestate.StarterEquips(1, "", 0)}},
	} {
		t.Run(tc.label, func(t *testing.T) {
			f := newCombatFixture(t, 8, nil)
			bf := botOwnerPrep(t, f)
			f.take()
			f.pl.roleState.Sex = tc.owner.Sex
			f.pl.roleState.Appearance = tc.owner.Appearance
			f.pl.roleState.Equips = tc.owner.Equips
			bot, err := bf.s.botSpawn(f.pl, botFollow, "", botSpawnAhead, 0)
			if err != nil {
				t.Fatalf("生成 %v", err)
			}
			defer bf.s.botRetire(bot)
			if bot.roleState.Sex != tc.owner.Sex {
				t.Fatalf("克隆档 Sex=%d，生成者=%d（性别必须一致）", bot.roleState.Sex, tc.owner.Sex)
			}
			id := bot.wireIdent()
			builds := presenceBuildsOf(f.take(), id)
			if len(builds) != 1 {
				t.Fatalf("生成者应收到克隆人的 1 份建档，得 %d", len(builds))
			}
			p := bot.roleState.Position
			got := presenceBuild(t, builds[0], id, [4]float32{float32(p[0]), float32(p[1]), float32(p[2]), float32(p[3])})
			if tc.owner.Sex == 2 {
				if got["Sex"] != "1" || got["BodyType"] != "1" || got["Photo"] != tc.owner.Appearance[1] ||
					got["Hair"] != tc.owner.Appearance[4] || !strings.HasPrefix(got["Cloth"], `obj\char\g_`) {
					t.Fatalf("克隆人建档应是女性形（Sex=1 BodyType=1 女照片 / 发型 / 衣）：%v", got)
				}
			} else if _, has := got["Sex"]; has || got["BodyType"] != "2" || !strings.HasPrefix(got["Cloth"], `obj\char\b_`) {
				t.Fatalf("男号克隆人建档不该带 Sex（官服男帧全不带）、BodyType=2：%v", got)
			}
			// 头发：建档带 Hair **和** Hat＝发型（没帽时帽位回填发型，官服无帽玩家的旁观者建档形；
			// 只带 Hair 是光头——真机 2026-12-08「AI 玩家模型没有头发」，TestPresenceHatBackfillsHair）。
			if got["Hair"] != tc.owner.Appearance[4] || got["Hat"] != tc.owner.Appearance[4] {
				t.Fatalf("克隆人建档应带 Hair 与 Hat＝生成者的发型 %q：%v", tc.owner.Appearance[4], got)
			}
		})
	}
}

// TestBotPinnedDamage 每击固定伤害（gm bot dmg=N）：只换数值——不按公式、不随暴击
// 变；闪避照旧；dmg=0 与真人不受影响。
func TestBotPinnedDamage(t *testing.T) {
	plain := &Player{}
	bot := &Player{bot: &botState{dmg: 7}}
	unpinned := &Player{bot: &botState{}}
	for _, tc := range []struct {
		name string
		pl   *Player
		in   script.HitResult
		want float64
	}{
		{"机器人命中", bot, script.HitResult{Damage: 123.5}, 7},
		{"机器人暴击", bot, script.HitResult{Damage: 300, Crit: true}, 7},
		{"机器人闪避不换", bot, script.HitResult{Damage: 123.5, Miss: true}, 123.5},
		{"dmg=0 按公式", unpinned, script.HitResult{Damage: 123.5}, 123.5},
		{"真人按公式", plain, script.HitResult{Damage: 123.5}, 123.5},
	} {
		if got := botPinDamage(tc.pl, tc.in); got.Damage != tc.want {
			t.Errorf("%s：伤害=%v，want %v", tc.name, got.Damage, tc.want)
		}
	}
	// 端到端：陪打机器人每击恒掉 N 点血。
	f := newCombatFixture(t, 8, nil)
	bf := botOwnerPrep(t, f)
	f.take()
	cfg := botConfig{mode: botAssist, dmg: 7}
	profile, err := f.s.botProfileOf(cfg)
	if err != nil {
		t.Fatal(err)
	}
	bot2, err := f.s.botSpawnConfigured(f.pl, cfg, profile, botSpawnAhead, 0)
	if err != nil {
		t.Fatalf("生成: %v", err)
	}
	bf.bot = bot2
	bf.pumpTs(8 * time.Second)
	f.monster.mu.Lock()
	hp := f.monster.hp
	f.monster.mu.Unlock()
	if hp >= 100 {
		t.Fatalf("陪打应打掉怪的血，hp=%d", hp)
	}
	if dealt := 100 - hp; dealt%7 != 0 {
		t.Fatalf("每击伤害应恒为 7，掉了 %d 点", dealt)
	}
}

// botLearnedIDs 一份设置里学会的招（ConfigID，落档序）。
func botLearnedIDs(p *botProfile) []string {
	out := make([]string, 0, len(p.skills))
	for _, sk := range p.skills {
		out = append(out, sk.id)
	}
	return out
}

// botTaoluIDs / botTaoluUsable 一套预设的全部招 / AI 可出的招（预设序）。
func botTaoluIDs(t *botTaolu) []string {
	var out []string
	for _, sk := range t.skills {
		out = append(out, sk.id)
	}
	return out
}

func botTaoluUsable(t *botTaolu) []string {
	var out []string
	for _, sk := range t.skills {
		if sk.reason == "" {
			out = append(out, sk.id)
		}
	}
	return out
}

// botExpectLearned 落到档上的学会清单：整套套路的在前，显式列出的跟在后面（已在套路里的不重复）。
func botExpectLearned(taolu *botTaolu, explicit []string) []string {
	out := botTaoluIDs(taolu)
	for _, id := range explicit {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// TestBotRerollTaolu taolu=random 每只各摇一套（2026-12-08 用户裁决；此前 botProfileOf 摇一次、
// 整批共用，与设计书 / 面板的「每只各摇一套」不符）：第二只起重摇套路，学会的招 / 可出的招换成
// 新套路的；skills= 显式列出的招沿用首只解析好的 ConfigID、不按新套路重解析；内功 / 血量 / 伤害
// 原样带过去；上一只那份一个字段不动。不是 random、上一只没配套路 → (nil, nil)（沿用上一只的）。
func TestBotRerollTaolu(t *testing.T) {
	s := newNpcTestServer(t)
	catalog := s.botTaoluCatalog()
	if catalog == nil || len(catalog.taolus) < 2 {
		t.Fatalf("测试层的套路预设要有至少两套才验得了各摇：%v", catalog)
	}
	ng := s.neiGongCatalogOf()
	meta, _ := ng.BookMetaOf("ng_wd_001")

	// 带显式招式：每只都只出这一招；学会的是「摇到那套的全部招＋这一招」。
	cfg := botConfig{taolu: "random", skills: []string{"CS_jh_cqgf04"}, neigong: meta.Name, hp: 5000, dmg: 7}
	first, err := s.botProfileOf(cfg)
	if err != nil {
		t.Fatal(err)
	}
	firstSkills := append([]botProfileSkill(nil), first.skills...)
	firstUse, firstKey := append([]string(nil), first.use...), first.taolu.key
	seen := map[string]bool{firstKey: true}
	for i := 0; i < 300; i++ {
		p, err := s.botRerollTaolu(cfg, first)
		if err != nil {
			t.Fatalf("第 %d 摇：%v", i, err)
		}
		if p == nil { // 摇出来还是首只那套：沿用（nil）
			continue
		}
		seen[p.taolu.key] = true
		if p.taolu == first.taolu || catalog.byKey[p.taolu.key] != p.taolu {
			t.Fatalf("第 %d 摇：摇出的应是目录里的另一套：%+v", i, p.taolu)
		}
		if !botSameList(p.use, []string{"CS_jh_cqgf04"}) || !botSameList(p.explicit, first.explicit) {
			t.Fatalf("%s：可出=%v 显式=%v，want 只出显式列的 CS_jh_cqgf04", p.taolu.key, p.use, p.explicit)
		}
		var learned []string
		for _, sk := range p.skills {
			learned = append(learned, sk.id)
			if sk.level < 1 || sk.cap < sk.level {
				t.Fatalf("%s：%+v 层 / 上限不对", p.taolu.key, sk)
			}
		}
		if !botSameList(learned, botExpectLearned(p.taolu, first.explicit)) {
			t.Fatalf("%s：学会=%v，want %v", p.taolu.key, learned, botExpectLearned(p.taolu, first.explicit))
		}
		// 与套路无关的设置原样带过去。
		if p.neigong != first.neigong || p.ngLevel != first.ngLevel || p.ngMax != first.ngMax || p.hp != 5000 || p.dmg != 7 {
			t.Fatalf("%s：内功 / 血量 / 伤害没带过来：%+v", p.taolu.key, p)
		}
		// 是新的一份：改它不动首只的。
		p.skills[0].level = -1
		p.use[0] = "x"
	}
	// 每一摇都独立摇（不是「整批换成另一套」）：300 摇里目录有几套就该见到几套（上限取 3，目录大时不必套套中）。
	if want := min(len(catalog.taolus), 3); len(seen) < want {
		t.Fatalf("摇 300 次只见到 %d 种套路（%v），want ≥%d——重摇不是每只独立摇", len(seen), seen, want)
	}
	if !slices.Equal(first.skills, firstSkills) || !botSameList(first.use, firstUse) || first.taolu.key != firstKey {
		t.Fatalf("首只那份被动了：skills=%v use=%v taolu=%s", first.skills, first.use, first.taolu.key)
	}

	// 不给 skills=：可出的就是摇到那套里可出的招，学会的就是那套的招。
	plain := botConfig{taolu: "random"}
	a, err := s.botProfileOf(plain)
	if err != nil {
		t.Fatal(err)
	}
	seen = map[string]bool{}
	for i := 0; i < 300; i++ {
		p, err := s.botRerollTaolu(plain, a)
		if err != nil {
			t.Fatal(err)
		}
		if p == nil {
			continue
		}
		seen[p.taolu.key] = true
		if !botSameList(p.use, botTaoluUsable(p.taolu)) || !botSameList(botLearnedIDs(p), botTaoluIDs(p.taolu)) || p.explicit != nil {
			t.Fatalf("%s：可出=%v 学会=%v，want 可出 %v", p.taolu.key, p.use, botLearnedIDs(p), botTaoluUsable(p.taolu))
		}
	}
	if want := min(len(catalog.taolus), 3); len(seen) < want {
		t.Fatalf("不配 skills= 时摇 300 次只见到 %d 种套路（%v），want ≥%d", len(seen), seen, want)
	}

	// 不是 random、上一只没配套路：沿用（nil, nil）。
	fixed, err := s.botProfileOf(botConfig{taolu: "cs_jh_cqgf"})
	if err != nil {
		t.Fatal(err)
	}
	only, err := s.botProfileOf(botConfig{skills: []string{"CS_jh_cqgf04"}})
	if err != nil || only.taolu != nil {
		t.Fatalf("只给招式：%+v %v", only, err)
	}
	for name, tc := range map[string]struct {
		cfg  botConfig
		prev *botProfile
	}{
		"定套路":     {botConfig{taolu: "cs_jh_cqgf"}, fixed},
		"没给套路":    {botConfig{}, fixed},
		"上一只没配套路": {botConfig{taolu: "random"}, only},
		"没有上一只":   {botConfig{taolu: "random"}, nil},
	} {
		if p, err := s.botRerollTaolu(tc.cfg, tc.prev); p != nil || err != nil {
			t.Errorf("%s：应沿用上一只的（nil, nil），得 %+v %v", name, p, err)
		}
	}
}

// TestGmBotSpawnRandomPerBot gm bot spawn taolu=random n>1：每只各摇一套——批里出现不同套路，每只
// 的可出招是自己摇到那套的可出招、克隆档上学会的也是那套的招；摇出不同套路时回执按只打
// 「名字=套路摘要」，各只相同的内功 / 血量只出一行，不再有整批一份的「已学=」。单只 random
// 的回执照旧一份。
func TestGmBotSpawnRandomPerBot(t *testing.T) {
	f := newCombatFixture(t, 8, nil)
	bf := botOwnerPrep(t, f)
	f.take()
	s := f.s
	if c := s.botTaoluCatalog(); c == nil || len(c.taolus) < 2 {
		t.Fatalf("测试层的套路预设要有至少两套才验得了各摇：%v", c)
	}
	ng := s.neiGongCatalogOf()
	meta, _ := ng.BookMetaOf("ng_wd_001")
	mixed := 0
	for batch := 0; batch < 24; batch++ {
		got := botGM(t, s, "bot", "机器人主", "spawn", "taolu=random", "n=5", "neigong="+meta.Name, "hp=5000")
		if !strings.Contains(got, "spawned 5 bot(s)") {
			t.Fatalf("第 %d 批：%q", batch, got)
		}
		bots := s.botOwned(f.pl)
		keys := map[string]bool{}
		for _, b := range bots {
			keys[b.bot.taolu.key] = true
		}
		if len(keys) < 2 {
			if strings.Contains(got, "每只各摇") {
				t.Fatalf("第 %d 批摇出来是同一套：回执应是一份，不该按只打：%q", batch, got)
			}
		} else {
			mixed++
			if mixed == 1 { // 头一批摇出不同套路的：回执逐只核对
				if !strings.Contains(got, ">套路=随机（每只各摇一套）\r") || strings.Contains(got, "已学=") {
					t.Fatalf("混套路的批次回执不对：%q", got)
				}
				for _, b := range bots {
					summary := fmt.Sprintf("%s %s（%d 招，AI 可出 %d 招）", b.bot.taolu.key, b.bot.taolu.name,
						len(b.bot.taolu.skills), len(botTaoluUsable(b.bot.taolu)))
					if !strings.Contains(got, ">"+b.Name+"="+summary+"\r") {
						t.Fatalf("回执缺 %q：%q", b.Name+"="+summary, got)
					}
					if !botSameList(b.bot.skillSet, botTaoluUsable(b.bot.taolu)) {
						t.Errorf("%s 的可出招=%v，want 摇到的 %s 的 %v", b.Name, b.bot.skillSet, b.bot.taolu.key, botTaoluUsable(b.bot.taolu))
					}
					for _, id := range botTaoluIDs(b.bot.taolu) {
						if skillIndexOf(&b.roleState, id) < 0 {
							t.Errorf("%s 的克隆档没学会 %s（套路 %s）", b.Name, id, b.bot.taolu.key)
						}
					}
				}
			}
		}
		if strings.Count(got, "血上限白板=5000") != 1 || strings.Count(got, "内功=ng_wd_001 ") != 1 {
			t.Fatalf("第 %d 批：各只相同的内功 / 血量应各出一行：%q", batch, got)
		}
		if got := botGM(t, s, "bot", "机器人主", "clear"); !strings.Contains(got, "cleared 5 bot(s)") {
			t.Fatalf("第 %d 批清除：%q", batch, got)
		}
	}
	if mixed == 0 {
		t.Fatal("24 批×5 只没有一批摇出不同套路——random 还是整批共用")
	}
	// 单只：回执照旧一份（套路一行＋已学）。
	got := botGM(t, s, "bot", "机器人主", "spawn", "taolu=random")
	if !strings.Contains(got, ">套路=") || !strings.Contains(got, "已学=") || strings.Contains(got, "每只各摇") {
		t.Fatalf("单只 random 的回执应照旧一份：%q", got)
	}
	// 定套路生成多只：各只同一套，回执仍是一份（带已学）——按只打只认「摇出了不同套路」。
	got = botGM(t, s, "bot", "机器人主", "spawn", "taolu=cs_jh_cqgf", "n=2")
	if !strings.Contains(got, "spawned 2 bot(s)") || !strings.Contains(got, ">套路=cs_jh_cqgf ") ||
		!strings.Contains(got, "已学=") || strings.Contains(got, "每只各摇") {
		t.Fatalf("定套路多只的回执应是一份：%q", got)
	}
	bf.s.botClear(f.pl)
}

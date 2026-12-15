package action

// action_test.go 构建器测试：招式表方言 → 判定时刻折算（分段累计、
// action_speed 变速、判定集 hitbreak ∪ hitback 同刻去重、变速复位不当
// 判定、触发帧是动作内的绝对帧），以及产物经服务端装载器回读一致。夹具
// 照抄客户端招式表的真实节（GBK + CRLF）。

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/actiondata"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// writeTree 落一份临时客户端资源根（ini/action）；行尾统一成 CRLF。
func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	client := t.TempDir()
	for name, body := range files {
		path := filepath.Join(client, "ini", "action", filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		body = strings.ReplaceAll(body, "\n", "\r\n")
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return client
}

// tableDir 客户端资源根下的招式表目录。
func tableDir(client string) string { return filepath.Join(client, "ini", "action") }

// gbk 客户端表是 GBK 编码：把夹具里的中文编成 GBK 字节串。
func gbk(t *testing.T, s string) string {
	t.Helper()
	out, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// 单段多判定帧（女号抓包锁定技 zhaoshi_player.ini [CS_jh_cqgf01]：判定帧
// 13/18/27 → 433/600/900ms，实测 452/682/964）。无清单时退回目录内全部
// zhaoshi_*.ini。
func TestHitTimesSingleSegment(t *testing.T) {
	dir := tableDir(writeTree(t, map[string]string{"zhaoshi_player.ini": `
[CS_jh_cqgf01]
1=tzcq_10;0;45;-1;-1;1
trigger_custom_1=1;trigger_effect;18;body_hit_3
trigger_custom_2=1;trigger_hitback;27;0.6,hurt_f_1_l,,0.2
trigger_custom_3=1;trigger_effect;28;head_hit_3
trigger_custom_4=1;trigger_play_sound;27;fight\hurt\hurt_0h_009
trigger_custom_5=1;trigger_hitback;18;0.3,hurt_f_1_s,,
trigger_custom_6=1;trigger_play_sound;18;fight\hurt\hurt_0h_007
trigger_custom_7=1;trigger_hitbreak;13;hurt_f_2_s,
trigger_custom_8=1;trigger_effect;13;body_hit_2
trigger_custom_9=1;trigger_play_sound;13;fight\hurt\hurt_0h_006
trigger_custom_10=1;trigger_play_sound;29;atk_05
trigger_custom_11=1;trigger_effect;1;cqgf01_01
Mark=518ffb5e
`}))
	files, warnings := includeFiles(dir)
	if len(files) != 1 || len(warnings) != 0 {
		t.Fatalf("清单文件 %v、告警 %v", files, warnings)
	}
	entries, triggers, _ := parse(files)
	if len(entries) != 1 || triggers != 3 {
		t.Fatalf("招式 %d 条、判定触发 %d: %+v", len(entries), triggers, entries)
	}
	if got := entries[0].hitTimes(); !reflect.DeepEqual(got, []int{433, 600, 900}) {
		t.Errorf("判定时刻 = %v, want [433 600 900]", got)
	}
	if got := entries[0].length(); got != 1500 {
		t.Errorf("总时长 = %d, want 1500", got)
	}
}

// 变速折算（[CS_jh_cqgf04]）：帧 28 起 ×0.5、32 起 ×2.5、46 复位 1 倍，
// 判定帧 38 → 1280ms（实测 1277）；复位触发不是判定帧。
func TestHitTimesFollowActionSpeed(t *testing.T) {
	dir := tableDir(writeTree(t, map[string]string{"zhaoshi_player.ini": `
[CS_jh_cqgf04]
1=CS_fight_0h_jb_16;0;58;-1;-1;1
trigger_custom_1=1;trigger_play_sound;38;fight\hurt\hurt_0h_009
trigger_custom_2=1;trigger_play_sound;28;fight\attack\att_0H_005
trigger_custom_3=1;trigger_play_sound;10;fight\attack\att_0H_014
trigger_custom_4=1;trigger_play_sound;18;fight\attack\att_0H_012
trigger_custom_5=1;trigger_camera_vibrate;41;hit_heavy
trigger_custom_6=1;trigger_action_speed;32; ,2.5,CS_fight_0h_jb_16
trigger_custom_7=1;trigger_action_speed;46; ,1,CS_fight_0h_jb_16
trigger_custom_8=1;trigger_action_speed;28; ,0.5,CS_fight_0h_jb_16
trigger_custom_9=1;trigger_hitbreak;38;,
trigger_custom_10=1;trigger_play_sound;41;atk_03
trigger_custom_11=1;trigger_effect;39;cqgf04_01
trigger_custom_12=1;trigger_effect;33;cqgf04_02
Mark=cd313b3894c3a0a905b314acdb2b1b99
`}))
	entries, triggers, _ := parse([]string{filepath.Join(dir, "zhaoshi_player.ini")})
	if triggers != 1 {
		t.Fatalf("判定触发应为 1（变速复位不计）: %d", triggers)
	}
	if got := entries[0].hitTimes(); !reflect.DeepEqual(got, []int{1280}) {
		t.Errorf("判定时刻 = %v, want [1280]", got)
	}
	// 28/30 + (32−28)/30/0.5 + (46−32)/30/2.5 + (58−46)/30 = 1787ms。
	if got := entries[0].length(); got != 1787 {
		t.Errorf("变速后总时长 = %d, want 1787", got)
	}
}

// 多段累计（zhaoshi_player_2.ini [zs_normal_00_01]，GBK 表头）：前段时长
// 是后段判定帧的起点；同刻的 hitbreak/hitback 只算一击；越界段号与超出
// 帧长的判定忽略；清单序在前的同名招式胜出；清单项缺席只告警。
func TestHitTimesAcrossSegments(t *testing.T) {
	dir := tableDir(writeTree(t, map[string]string{
		"zhaoshi_list.ini": "[include]\nfile1=ini\\action\\zhaoshi_player_2.ini\n" +
			"file2=ini\\action\\zhaoshi_npc.ini\nfile3=ini\\action\\missing.ini\n",
		"zhaoshi_player_2.ini": `
[zs_normal_00_01]
Name=` + gbk(t, "空手普攻01") + `
1=ptgj_0h_01;0;15;-1;0.2175;1
2=ptgj_0h_05;0;29;0.2175;-1;1
trigger_custom_1=1;trigger_hitbreak;14;hurt_l_1_s
trigger_custom_2=1;trigger_effect;14;head_qj_1
trigger_custom_3=2;trigger_hitbreak;15;hurt_f_2_s
trigger_custom_4=2;trigger_effect;15;abdomen_qj_2
trigger_custom_5=1;trigger_play_sound;14;fight\hurt\hurt_0h_006,
trigger_custom_6=2;trigger_play_sound;15;fight\hurt\hurt_0h_009,
trigger_custom_7=3;trigger_hitbreak;1;,
trigger_custom_8=2;trigger_hitback;40;,
trigger_custom_9=2;trigger_hitback;15;0.3,x,,
Mark=989adead203caa5ac0519b1199f92f17

[dupe]
1=a;0;10;-1;-1;1
`,
		"zhaoshi_npc.ini": `
[dupe]
1=b;0;99;-1;-1;1
trigger_custom_1=1;trigger_hitbreak;5;,
`,
	}))
	files, warnings := includeFiles(dir)
	if len(files) != 2 || len(warnings) != 1 || !strings.Contains(warnings[0], "missing.ini") {
		t.Fatalf("清单文件 %d、告警 %v", len(files), warnings)
	}
	entries, triggers, dropped := parse(files)
	if len(entries) != 2 {
		t.Fatalf("招式 %d 条: %+v", len(entries), entries)
	}
	// 判定触发按源表计（5 条，含 3 条越界后被忽略的）。
	if triggers != 5 {
		t.Fatalf("判定触发应为 5: %d", triggers)
	}
	// 播不到的只有那条超出段长的（40 > 29）；段号越界的不计。
	if dropped != (dropCounts{pastSegment: 1}) {
		t.Errorf("播不到的触发计数 = %+v, want 段长之外 1", dropped)
	}
	basic, dupe := entries[0], entries[1]
	if basic.id != "zs_normal_00_01" {
		t.Fatalf("招式序不符: %+v", entries)
	}
	if got := basic.hitTimes(); !reflect.DeepEqual(got, []int{467, 1000}) {
		t.Errorf("普攻判定时刻 = %v, want [467 1000]", got)
	}
	if got := basic.frameList(); !reflect.DeepEqual(got, []int{15, 29}) {
		t.Errorf("帧长 = %v, want [15 29]", got)
	}
	if basic.length() != 1467 {
		t.Errorf("总时长 = %d, want 1467", basic.length())
	}
	if dupe.source != "zhaoshi_player_2.ini" || !reflect.DeepEqual(dupe.frameList(), []int{10}) || len(dupe.hitTimes()) != 0 {
		t.Errorf("同名招式应取清单序首见: %+v", dupe)
	}
}

// 触发行写的是动作内的绝对帧（2026-12-15 订正）：一段从起始帧起播，触发帧减掉它才是
// 段内时刻——开太极 [CS_wd_tjq08] 第 3 段 `fight_0h_jb_10;28;58`、判定 33：官服第 3 拍在
// 施放后 7.0 秒（6833 ＋ 167；按相对帧是 7934）。起播之前的触发播不到、段长之外的不播
// （都计数进审计报告）；变速触发的帧同样减起始帧。
func TestTriggerFramesAreActionAbsolute(t *testing.T) {
	dir := tableDir(writeTree(t, map[string]string{"zhaoshi_player.ini": `
[CS_wd_tjq08]
1=fight_fzq_bz_03;0;140;-1;0.6375;1
2=Test0001;0;65;0.6375;0.12;1
3=fight_0h_jb_10;28;58;0.12;-1;1
trigger_custom_1=3;trigger_hitbreak;33; ,
trigger_custom_5=1;trigger_hitbreak;10; ,
trigger_custom_16=2;trigger_hitbreak;40; ,
Mark=54f32e335a6784792add557273561580

[shift_speed]
1=a;20;40;-1;-1;1
trigger_custom_1=1;trigger_action_speed;30; ,2,a
trigger_custom_2=1;trigger_hitbreak;25; ,
trigger_custom_3=1;trigger_hitbreak;60; ,
trigger_custom_4=1;trigger_hitbreak;19; ,
trigger_custom_5=1;trigger_hitbreak;61; ,

[dead_only]
1=a;10;10;-1;-1;1
trigger_custom_1=1;trigger_hitbreak;3; ,
`}))
	entries, triggers, dropped := parse([]string{filepath.Join(dir, "zhaoshi_player.ini")})
	if triggers != 8 {
		t.Fatalf("判定触发按源表计应为 8（含 3 条播不到的）: %d", triggers)
	}
	if dropped != (dropCounts{beforeStart: 2, pastSegment: 1}) {
		t.Errorf("播不到的触发计数 = %+v, want 起播之前 2 / 段长之外 1", dropped)
	}
	byID := map[string]*entry{}
	for _, e := range entries {
		byID[e.id] = e
	}
	// 前两段 4667 ＋ 2167；第 3 段 (33 − 28) × 33ms。
	if got := byID["CS_wd_tjq08"].hitTimes(); !reflect.DeepEqual(got, []int{333, 6000, 7001}) {
		t.Errorf("开太极判定时刻 = %v, want [333 6000 7001]", got)
	}
	if got := byID["CS_wd_tjq08"].length(); got != 8767 {
		t.Errorf("开太极总时长 = %d, want 8767", got)
	}
	// 第 30 帧（段内第 10 帧）起 2 倍速：25 → 段内第 5 帧 = 167ms；60 → 段内第 40 帧 = 333 ＋ 500；
	// 19 在起播之前、61 超出段长，都不播。
	if got := byID["shift_speed"].hitTimes(); !reflect.DeepEqual(got, []int{167, 833}) {
		t.Errorf("带起始帧的变速段判定时刻 = %v, want [167 833]", got)
	}
	if got := byID["shift_speed"].length(); got != 833 {
		t.Errorf("带起始帧的变速段总时长 = %d, want 833", got)
	}
	if got := byID["dead_only"].hitTimes(); len(got) != 0 {
		t.Errorf("起播之前的判定不该播: %v", got)
	}
	// Run 的审计报告带着这两个计数。
	out := t.TempDir()
	report := filepath.Join(out, "actiongen-report.json")
	if err := Run(Options{Client: filepath.Dir(filepath.Dir(dir)), Out: out, ReportPath: report, Verify: true}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	raw, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"triggers_before_start": 2`, `"triggers_past_segment": 1`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("审计报告应带 %s:\n%s", want, raw)
		}
	}
}

// 真实招式表（客户端资源根由环境变量 NINEYIN_ACTION_CLIENT 指定；没设就跳过）：官服抓包
// 对过拍时刻的四招在绝对帧读法下的判定时刻。开太极两招、CS_jh_tmjt02 见官服群战包
// （包注释），数字同 docs/combat/技能命中效果与控制建模.md v1.11。
func TestRealTreeCaptureVerifiedActions(t *testing.T) {
	client := strings.TrimSpace(os.Getenv("NINEYIN_ACTION_CLIENT"))
	if client == "" {
		t.Skip("没设 NINEYIN_ACTION_CLIENT（客户端资源根，含 ini/action）")
	}
	files, _ := includeFiles(filepath.Join(client, "ini", "action"))
	if len(files) == 0 {
		t.Skipf("招式表缺席 %s", client)
	}
	entries, _, _ := parse(files)
	got := map[string][]int{}
	for _, e := range entries {
		got[e.id] = e.hitTimes()
	}
	for id, want := range map[string][]int{
		"CS_wd_tjq08":      {333, 6000, 7001}, // 官服第 3 拍：m20 后 6.97～7.08 秒
		"wuji_CS_wd_tjq08": {333, 6967},       // 客户端表第 2 段没有判定触发（订正表补那一拍）
		"CS_jh_tmjt02":     {367, 1300},       // 官服拍间距 0.92 秒
		"wuji_CS_jy_dqd02": {200, 767},        // 官服首击 0.23 秒
	} {
		if !reflect.DeepEqual(got[id], want) {
			t.Errorf("%s 判定时刻 = %v, want %v", id, got[id], want)
		}
	}
}

// Run：落盘 + verify（产物经 actiondata 回读一致），报告可核；招式表
// 目录不可用或清单为空时报错而非静默产出。
func TestRunWritesVerifiableProduct(t *testing.T) {
	client := writeTree(t, map[string]string{"zhaoshi_player.ini": `
[k_atk3_1]
1=k_atk3_1;0;20;-1;-1;1
trigger_custom_1=1;trigger_hitbreak;10;,
`})
	out := t.TempDir()
	report := filepath.Join(out, "actiongen-report.json")
	if err := Run(Options{Client: client, Out: out, ReportPath: report, Verify: true}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	catalog, err := actiondata.LoadDir(filepath.Join(out, "ini", "Action"))
	if err != nil {
		t.Fatal(err)
	}
	got, ok := catalog.Lookup("k_atk3_1")
	if !ok || !reflect.DeepEqual(got.HitsMS, []int{333}) || got.Length != 667 {
		t.Fatalf("产物回读 = %+v", got)
	}
	if info, err := os.Stat(report); err != nil || info.Size() == 0 {
		t.Fatalf("审计报告缺席: %v", err)
	}
	empty := t.TempDir()
	if err := os.MkdirAll(filepath.Join(empty, "ini", "action"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string]string{
		"目录不可用": filepath.Join(client, "nope"),
		"清单为空":  empty,
	} {
		if err := Run(Options{Client: bad, Out: out, ReportPath: report}); err == nil {
			t.Errorf("%s：应报错", name)
		}
	}
}

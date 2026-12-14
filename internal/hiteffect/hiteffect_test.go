package hiteffect

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/skilldesc"
)

// writeTables 在临时目录里铺一套三张表（空串的文件不写），返回数据根。
func writeTables(t *testing.T, kind, effect, override string) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "ini", "Skill")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{KindFile: kind, EffectFile: effect, OverrideFile: override} {
		if text == "" {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

const miniKinds = `<Object>
  <Property ID="stun" Name="击晕" Words="击晕|昏迷" Enabled="1" DefaultMS="3000" BriefMS="1500" MaxMS="5000"
            Block="move,skill" Props="CantMove,CantUseSkill" Buff="buf_a" State="hurt_stun_2" Interrupt="1"/>
  <Property ID="root" Name="定身" Words="定身" Enabled="1" DefaultMS="2000" Block="move" Props="CantMove" Buff="buf_b"/>
  <Property ID="push" Name="击退" Words="击退" Enabled="0" DefaultMS="500" Block="move" Props="CantMove" Buff="buf_c"
            Move="push" Dist="3" MoveMS="500" Speed="2" Motion2="4" Motion3="8" MoveFlags="0x2602" StopFlags="10"/>
</Object>
`

func mustLoad(t *testing.T, kind, effect, override string) *Catalog {
	t.Helper()
	cat, err := Load(writeTables(t, kind, effect, override))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return cat
}

func TestLoadRealTables(t *testing.T) {
	root, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	cat, err := Load(root)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	var ids []string
	for _, k := range cat.Kinds() {
		ids = append(ids, k.ID)
		if !k.Enabled {
			t.Errorf("首期种类 %s 应默认开", k.ID)
		}
		if k.Buff == "" {
			t.Errorf("种类 %s 缺兜底 buff", k.ID)
		}
	}
	// 词表直接取自真实招式描述的普查：十个种类的顺序即文件序。
	if got := strings.Join(ids, ","); got != "stun,root,silence,banqinggong,noparry,disarm,push,launch,pull,knockdown" {
		t.Fatalf("种类 = %s", got)
	}
	stun, _ := cat.Kind("stun")
	if stun.State != "hurt_stun_2" || !stun.Interrupt || stun.DefaultMS != 3000 || stun.BriefMS != 1500 || stun.MaxMS != 20000 {
		t.Fatalf("stun = %+v", stun)
	}
	if stun.Block.String() != "move,skill,item,qinggong,parry,attack" {
		t.Fatalf("stun.Block = %s", stun.Block)
	}
	if strings.Join(stun.Props, ",") != "CantMove,CantUseSkill,CantUseItem,CantUseQingGong,CantParry,CantAttack" {
		t.Fatalf("stun.Props = %v", stun.Props)
	}
	push, _ := cat.Kind("push")
	if push.Move.Kind != MovePush || push.Move.MoveFlags != 0x2602 || push.Move.StopFlags != 0xa ||
		push.Move.Dist != 3 || push.Move.MS != 500 || push.Immune != "CantHitBackEffect" {
		t.Fatalf("push = %+v", stun)
	}
	// 位移帧按受击者分通道（官服两份包）：击退对真人 / 机器人走 c79（hurt_f_1_l），不发位移记录；
	// NPC 走 c56 → c78 → 位移记录。
	if push.Move.PlayerEvent != 79 || !push.Move.NoRecord || push.Move.Action != "hurt_f_1_l" || push.State != "" {
		t.Fatalf("push 的通道 = %+v", push)
	}
	// 击飞不推 State（hurt_spitout 是 LogicState=121 重伤的受击态，不归这里）：三种受击者同一条路
	// c56 → c78 → 位移记录（官服击飞函数 PlayHitOut 不分受击者类型，真人的记录与 c78 同刻，2026-12-14）。
	// 缺省物理取官服效果表 FuncNo 16 最常见的一组：跳起速度 15 / 重力 30、距离 2 米、1200ms 到点；速度
	// 不写（引擎按距离 ÷ 滞空时间推导）；标志 0x2602（0x1702 是玩家跳跃那一族，真机击飞播成了跳跃）。
	// 没有朝向列：位移记录的朝向恒是运动方向（2026-12-14 复审撤掉了照 FaceType 翻转的列——官服的
	// FaceType 只进给受击者客户端的自定义，群战包带抛起的击飞记录朝向全是运动方向）。
	launch, _ := cat.Kind("launch")
	if launch.Move.Kind != MoveLaunch || launch.Move.MoveFlags != 0x2602 || launch.Move.StopFlags != 0xa || launch.Move.Action != "" ||
		launch.Move.Dist != 2 || launch.Move.MS != 1200 || launch.Move.Motion2 != 15 || launch.Move.Motion3 != 30 ||
		launch.Move.Speed != 0 ||
		launch.State != "" || launch.StateMS != 0 || launch.Immune != "CantHitOutEffect" || !launch.IgnoreParry ||
		launch.Move.PlayerEvent != 0 || launch.Move.NoRecord {
		t.Fatalf("launch = %+v", launch)
	}
	if push.IgnoreParry || stun.IgnoreParry {
		t.Fatalf("只有击飞缺省不怕招架: push=%+v stun=%+v", push.IgnoreParry, stun.IgnoreParry)
	}
	// 拉近对真人 / 机器人走 c79（动作空，官服 CS_by_xhmdl04 打真人的形）、不发位移记录。
	pull, _ := cat.Kind("pull")
	if pull.Move.Kind != MovePull || pull.Move.Dist != 0.5 || pull.Move.MS != 850 || pull.Move.Speed != 2 ||
		pull.Move.Motion2 != 4 || pull.Move.Motion3 != 8 || pull.Move.MoveFlags != 0x2602 || pull.Move.StopFlags != 0xa ||
		pull.Move.PlayerEvent != 79 || !pull.Move.NoRecord || pull.Move.Action != "" ||
		pull.Block.String() != "move" || pull.Buff != "buf_control_02" || pull.State != "" || pull.Interrupt {
		t.Fatalf("pull = %+v", pull)
	}
	down, _ := cat.Kind("knockdown")
	if !down.Move.IsZero() || down.State != "" || down.Immune != "CantHitDownEffect" || down.Hurt != "" {
		t.Fatalf("knockdown = %+v", down)
	}
	if _, err := skilldesc.NewMatcher(cat.Vocab()); err != nil {
		t.Fatalf("种类表的词表编不出解析器: %v", err)
	}

	// 订正表里的抓包行：开太极一拍一行（击晕、拉进、击飞）。
	rows := cat.Controls("skill_musejuben_4", 1)
	if len(rows) != 3 {
		t.Fatalf("skill_musejuben_4 可生效行 = %+v, want 三拍各一行", rows)
	}
	e := rows[0]
	// 首拍的击晕要盖到第 2 拍（6000ms）：官服是 4000，2026-12-14 用户定「击晕直到拉进」。
	if e.Kind != "stun" || e.DurMS != 6000 || e.Buff != "buf_skill_musejuben_41" ||
		strings.Join(e.Riders, ",") != "buf_skill_musejuben_42" || e.HitBuff != "buf_CS_wd_tjq08" || e.HitBuffMS != 3000 ||
		e.Knock != "" || e.Beat != "1" || e.Source != "capture" {
		t.Fatalf("skill_musejuben_4 首击 = %+v", e)
	}
	if pull := rows[1]; pull.Knock != "pull" || pull.Beat != "2" || pull.Move.Dist != 0.5 || pull.Move.MS != 850 ||
		pull.Move.Speed != 2 || pull.Move.Rotate != 0 || pull.HitBuff != "" {
		t.Fatalf("skill_musejuben_4 拉进 = %+v", pull)
	}
	// 第 3 拍是击飞形态（launch），转向按官服写 +2π（女号包 758.474）。
	if blast := rows[2]; blast.Knock != "launch" || blast.Beat != "3" || !blast.Move.DistAbs || blast.Move.Dist != 5.5 ||
		blast.Move.MS != 700 || blast.Move.Speed != 8 || blast.Move.Motion2 != 7.8 || blast.Move.Motion3 != 30.4 ||
		math.Abs(float64(blast.Move.Rotate)-2*math.Pi) > 0.001 {
		t.Fatalf("skill_musejuben_4 击飞 = %+v", blast)
	}
	// 武学「开太极(古谱)」与无为形态（2026-12-15）：产物里「继而震飞」落在首击的击飞行被订正表顶成关着的
	// （同键：种类、缺省拍），订正表另加的三拍击晕是加行；两招相同。
	for _, skill := range []string{"CS_wd_tjq08", "wuji_CS_wd_tjq08"} {
		all := cat.All(skill, 1)
		if len(all) != 4 || all[0].Kind != "launch" || all[0].Enabled || all[0].Beat != "" || all[0].Word != "震飞" ||
			all[0].Clause != "继而震飞" || all[0].Cond == "" || all[0].Source != "manual" {
			t.Fatalf("%s 应是关着的首击击飞 + 三拍击晕: %+v", skill, all)
		}
		rows := cat.Controls(skill, 1)
		for i, want := range []struct {
			beat string
			dur  int
		}{{"1", 7000}, {"2", 2000}, {"3", 1500}} {
			if i >= len(rows) || rows[i].Beat != want.beat || rows[i].Kind != "stun" || rows[i].DurMS != want.dur ||
				rows[i].Buff != "buf_CS_wd_tjq08" || rows[i].HitBuff != "" || len(rows[i].Riders) != 0 || rows[i].Source != "capture" {
				t.Fatalf("%s 第 %s 拍的行 = %+v", skill, want.beat, rows)
			}
		}
		if pull := rows[1]; pull.Knock != "pull" || pull.Move.Dist != 0.5 || pull.Move.MS != 850 || pull.Move.Rotate != 0 {
			t.Fatalf("%s 拉进 = %+v", skill, pull)
		}
		// 第 3 拍击飞形态的转向不写：官服群战包 1686.141 的记录是 −2π（任务技能的样本是 +2π，各按各的）。
		if blast := rows[2]; blast.Knock != "launch" || !blast.Move.DistAbs || blast.Move.Dist != 5.5 || blast.Move.MS != 700 ||
			blast.Move.Speed != 8 || blast.Move.Motion2 != 7.8 || blast.Move.Motion3 != 30.4 || blast.Move.Rotate != 0 {
			t.Fatalf("%s 击飞 = %+v", skill, blast)
		}
	}
	for _, skill := range []string{"default_break_parry_skill", "CS_wd_tjj05"} {
		rows := cat.Controls(skill, 1)
		if len(rows) != 1 || rows[0].Kind != "noparry" || rows[0].DurMS != 3000 || rows[0].Buff != "buf_CantParry" ||
			!rows[0].BreakParry || !rows[0].IgnoreParry {
			t.Fatalf("%s = %+v, want 一处破架 3 秒", skill, rows)
		}
	}
	if total, overrides, _ := cat.Count(); total < 3 || overrides < 3 {
		t.Fatalf("行数 %d（订正 %d）", total, overrides)
	}
}

func TestMergeOverrides(t *testing.T) {
	effect := `<Object>
  <Property ID="s1" Level="0" Kind="stun" Enabled="1" DurMS="2000" Clause="a"/>
  <Property ID="s1" Level="0" Kind="root" Enabled="1" DurMS="1000" Clause="b"/>
  <Property ID="s2" Level="1" Kind="stun" Enabled="1" DurMS="1500" Clause="c"/>
  <Property ID="s2" Level="2" Kind="stun" Enabled="1" DurMS="2500" Clause="d"/>
  <Property ID="s3" Level="0" Kind="stun" Enabled="1" DurMS="800" Clause="e"/>
  <Property ID="s3" Level="0" Kind="root" Enabled="1" DurMS="900" Clause="f"/>
  <Property ID="s4" Level="0" Kind="stun" Enabled="1" DurMS="500"/>
  <Property ID="s4" Level="0" Kind="root" Enabled="1" DurMS="600"/>
  <Property ID="s5" Level="1" Kind="stun" Enabled="1" DurMS="100"/>
  <Property ID="s5" Level="2" Kind="stun" Enabled="1" DurMS="200"/>
</Object>
`
	override := `<Object>
  <!-- 同键顶替：改时长 -->
  <Property ID="s1" Level="0" Kind="stun" Enabled="1" DurMS="4000" Source="manual"/>
  <!-- 同键顶替：关行 -->
  <Property ID="s2" Level="1" Kind="stun" Enabled="0" Cond="测试关掉"/>
  <!-- 多出来的种类：加行 -->
  <Property ID="s2" Level="0" Kind="root" Enabled="1" DurMS="700"/>
  <!-- 整批关：只关 s3 的全部等级 -->
  <Property ID="s3" Level="0" Kind="*" Enabled="0"/>
  <!-- 只关一个等级 -->
  <Property ID="s4" Level="2" Kind="root" Enabled="0" Cond="只关 2 级"/>
  <!-- 全等级订正压过逐级行 -->
  <Property ID="s5" Level="0" Kind="stun" Enabled="1" DurMS="9000"/>
</Object>
`
	cat := mustLoad(t, miniKinds, effect, override)
	if cat.missing {
		t.Fatal("产物在，不该记缺席")
	}
	kinds := func(skill string, level int) string {
		var out []string
		for _, e := range cat.All(skill, level) {
			out = append(out, e.Kind+":"+itoa(e.DurMS)+":"+flagText(e.Enabled)+":"+e.Source)
		}
		return strings.Join(out, " ")
	}
	// s1：击晕行被订正成 4000（来源 manual），定身行照旧；顺序仍是产物序。
	if got := kinds("s1", 3); got != "stun:4000:1:manual root:1000:1:desc" {
		t.Fatalf("s1 = %s", got)
	}
	// s2：1 级的击晕关了（订正行整行顶替，没写的列是缺省），另加一处全等级的定身；
	// 2 级的击晕照旧。
	if got := kinds("s2", 1); got != "stun:0:0:override root:700:1:override" {
		t.Fatalf("s2 L1 = %s", got)
	}
	if got := kinds("s2", 2); got != "stun:2500:1:desc root:700:1:override" {
		t.Fatalf("s2 L2 = %s", got)
	}
	if got := len(cat.Controls("s2", 1)); got != 1 {
		t.Fatalf("s2 L1 可生效 = %d, want 只有定身", got)
	}
	// s3：整批关掉。
	// s4：只关 2 级的定身；1 级照旧，2 级的击晕（全等级行）照旧。
	if got := kinds("s4", 1); got != "stun:500:1:desc root:600:1:desc" {
		t.Fatalf("s4 L1 = %s", got)
	}
	if got := kinds("s4", 2); got != "stun:500:1:desc root:0:0:override" {
		t.Fatalf("s4 L2 = %s", got)
	}
	// s5：全等级订正压过逐级行——两个等级都取订正的。
	if got := kinds("s5", 1); got != "stun:9000:1:override" {
		t.Fatalf("s5 L1 = %s", got)
	}
	if got := kinds("s5", 2); got != "stun:9000:1:override" {
		t.Fatalf("s5 L2 = %s", got)
	}
	if got := kinds("s3", 1); got != "" {
		t.Fatalf("s3 = %q, want 空", got)
	}
	if total, overrides, _ := cat.Count(); total != 10 || overrides != 6 {
		t.Fatalf("行数 %d（订正 %d），want 10（订正 6）", total, overrides)
	}
	// 只读产物：订正一行都不并——被顶掉的 s1 击晕、被整批关掉的 s3 都还在，来源都是 desc。
	root := writeTables(t, miniKinds, effect, override)
	product, err := LoadProduct(root)
	if err != nil {
		t.Fatalf("LoadProduct: %v", err)
	}
	if got := func() string {
		var out []string
		product.Each(func(e Effect) bool {
			out = append(out, e.Skill+":"+e.Kind+":"+itoa(e.DurMS)+":"+e.Source)
			return true
		})
		return strings.Join(out, " ")
	}(); got != "s1:stun:2000:desc s1:root:1000:desc s2:stun:1500:desc s2:stun:2500:desc s3:stun:800:desc s3:root:900:desc "+
		"s4:stun:500:desc s4:root:600:desc s5:stun:100:desc s5:stun:200:desc" {
		t.Fatalf("产物 = %s", got)
	}
	if total, overrides, missing := product.Count(); total != 10 || overrides != 0 || missing {
		t.Fatalf("产物 Count = %d / %d / %v", total, overrides, missing)
	}
	// 产物缺席照样只记不下（订正表在也不改变这一点）。
	if only, err := LoadProduct(writeTables(t, miniKinds, "", override)); err != nil || !only.missing || len(only.All("s1", 1)) != 0 {
		t.Fatalf("只有订正表: err=%v missing=%v rows=%+v", err, only.missing, only.All("s1", 1))
	}
}

func TestLevelFallback(t *testing.T) {
	effect := `<Object>
  <Property ID="a" Level="0" Kind="stun" Enabled="1" DurMS="1000"/>
  <Property ID="b" Level="1" Kind="stun" Enabled="1" DurMS="1100"/>
  <Property ID="b" Level="3" Kind="stun" Enabled="1" DurMS="1300"/>
  <Property ID="c" Level="2" Kind="root" Enabled="1" DurMS="2200"/>
  <Property ID="d" Level="1" Kind="stun" Enabled="1" DurMS="4100"/>
  <Property ID="d" Level="2" Kind="*" Enabled="0"/>
  <Property ID="d" Level="3" Kind="stun" Enabled="1" DurMS="4300"/>
</Object>
`
	cat := mustLoad(t, miniKinds, effect, "")
	dur := func(skill string, level int) string {
		var out []string
		for _, e := range cat.All(skill, level) {
			out = append(out, itoa(e.DurMS))
		}
		return strings.Join(out, ",")
	}
	if dur("a", 7) != "1000" {
		t.Fatalf("全等级行应在任何等级生效: a L7 = %s", dur("a", 7))
	}
	if dur("b", 1) != "1100" || dur("b", 3) != "1300" || dur("b", 2) != "1100" || dur("b", 9) != "1300" {
		t.Fatalf("按层回落：b = L1 %s / L2 %s / L3 %s / L9 %s", dur("b", 1), dur("b", 2), dur("b", 3), dur("b", 9))
	}
	if dur("c", 1) != "" {
		t.Fatalf("只有 2 级行的技能在 1 级不该回落到它: %s", dur("c", 1))
	}
	// 产物里标了「这一等级没有效果」：不向低等级回落，往上照常回落到 3 级。
	if dur("d", 1) != "4100" || dur("d", 2) != "" || dur("d", 3) != "4300" || dur("d", 4) != "4300" {
		t.Fatalf("标记行：d = L1 %s / L2 %s / L3 %s / L4 %s", dur("d", 1), dur("d", 2), dur("d", 3), dur("d", 4))
	}
	if dur("none", 1) != "" || len(cat.Controls("none", 1)) != 0 {
		t.Fatal("表里没有的技能应零行")
	}
}

func TestProductMissingIsNotAnError(t *testing.T) {
	cat := mustLoad(t, miniKinds, "", "")
	if !cat.missing {
		t.Fatal("产物缺席应记下")
	}
	if total, overrides, missing := cat.Count(); total != 0 || overrides != 0 || !missing {
		t.Fatalf("Count = %d / %d / %v", total, overrides, missing)
	}
	if len(cat.Vocab()) != 2 {
		t.Fatalf("词表只收开着的种类，得到 %d 类", len(cat.Vocab()))
	}
	// 关着的种类：效果行即便开着也不生效。
	effect := `<Object><Property ID="x" Kind="push" Enabled="1"/></Object>`
	cat = mustLoad(t, miniKinds, effect, "")
	if len(cat.All("x", 1)) != 1 || len(cat.Controls("x", 1)) != 0 {
		t.Fatal("种类关着时它的问题行留着但不生效")
	}
}

func TestTableErrors(t *testing.T) {
	row := func(body string) string { return "<Object>" + body + "</Object>" }
	cases := []struct {
		name, kind, effect, override, want string
	}{
		{"效果行指向不存在的种类", miniKinds, row(`<Property ID="x" Kind="fly" Enabled="1"/>`), "", "种类 \"fly\""},
		{"关着的行要写原因", miniKinds, row(`<Property ID="x" Kind="stun" Enabled="0"/>`), "", "Cond"},
		{"通配只能用来关", miniKinds, row(`<Property ID="x" Kind="*" Enabled="1"/>`), "", "Kind=\"*\""},
		{"通配只能用来关", miniKinds, "", row(`<Property ID="x" Kind="*" Enabled="1"/>`), "Kind=\"*\""},
		{"位移种类要给距离与时长", strings.Replace(miniKinds, `Dist="3" MoveMS="500" `, "", 1), "", "", "Dist 与 MoveMS"},
		{"Block 不认识的词", strings.Replace(miniKinds, `Block="move,skill"`, `Block="move,jump"`, 1), "", "", "jump"},
		{"标志位不合法", strings.Replace(miniKinds, `MoveFlags="0x2602"`, `MoveFlags="0xzz"`, 1), "", "", "标志位"},
		{"时长不是整数", strings.Replace(miniKinds, `DefaultMS="3000"`, `DefaultMS="3s"`, 1), "", "", "DefaultMS"},
		{"Move 不认识的形态", strings.Replace(miniKinds, `Move="push"`, `Move="drag"`, 1), "", "", "Move"},
	}
	for _, c := range cases {
		_, err := Load(writeTables(t, c.kind, c.effect, c.override))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want 含 %q", c.name, err, c.want)
		}
	}
	// 开着的种类共用兜底 buff：后挂的会顶掉先挂的。
	_, err := Load(writeTables(t, strings.Replace(miniKinds, `Buff="buf_b"`, `Buff="buf_a"`, 1), "", ""))
	if err == nil || !strings.Contains(err.Error(), "共用兜底 Buff") {
		t.Errorf("共用兜底 buff: err = %v", err)
	}
	// 关着的种类可以缺兜底 buff。
	if cat := mustLoad(t, strings.Replace(miniKinds, `Props="CantMove" Buff="buf_c"`, `Props="CantMove"`, 1), "", ""); cat == nil {
		t.Fatal("关着的种类不该因缺 buff 报错")
	}
	if _, err := Load(filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Error("种类表缺席应报错")
	}
}

func TestEffectDefaults(t *testing.T) {
	effect := `<Object>
  <Property ID="x" Kind="stun" Enabled="1" Target="attacker" Beat="last" Unparried="1" Chance="35" FromBeat="3"
            Knock="pull" Dist="4" MoveMS="300"/>
  <Property ID="y" Kind="stun"/>
</Object>`
	cat := mustLoad(t, miniKinds, effect, "")
	x := cat.All("x", 1)[0]
	if x.Target != skilldesc.TargetAttacker || x.Beat != skilldesc.BeatLast || !x.Unparried || x.Chance != 35 ||
		x.FromBeat != 3 || x.Knock != "pull" || x.Move.Dist != 4 || x.Move.MS != 300 || x.Source != "desc" {
		t.Fatalf("x = %+v", x)
	}
	y := cat.All("y", 1)[0]
	if y.Target != skilldesc.TargetVictim || y.Beat != "" || y.Chance != 100 || y.FromBeat != 1 || y.Level != 0 ||
		y.Unparried || y.IgnoreParry || y.Enabled != true {
		t.Fatalf("缺省值 y = %+v", y)
	}
}

// Knock 只认 push / pull / launch；改了位移形态的行、位移的种类都要有距离与到位时长
// （行里没写取种类缺省）。
func TestKnockColumn(t *testing.T) {
	// 行里的位移列只是对种类的覆写（距离、时长、形态）；没写的留空，由引擎并入种类缺省。
	for _, c := range []struct {
		name, row, knock string
		flags            uint32
	}{
		{"击退行没写位移参数", `<Property ID="x" Kind="push" Enabled="1"/>`, "", 0},
		{"击退行改写击飞", `<Property ID="x" Kind="push" Enabled="1" Knock="launch" MoveFlags="0x1702"/>`, "launch", 0x1702},
	} {
		cat := mustLoad(t, strings.Replace(miniKinds, `Enabled="0"`, `Enabled="1"`, 1), `<Object>`+c.row+`</Object>`, "")
		rows := cat.Controls("x", 1)
		if len(rows) != 1 || rows[0].Knock != c.knock || rows[0].Move.MoveFlags != c.flags {
			t.Errorf("%s: 行 = %+v", c.name, rows)
		}
	}
	// 写错的行装载就报错：形态不认识；击晕行上改了形态却没给距离 / 到位时长（击晕种类
	// 自己没有位移参数可取）。
	for _, c := range []struct{ name, row, want string }{
		{"形态写错", `<Property ID="x" Kind="stun" Enabled="1" Knock="pushpull" Dist="4" MoveMS="300"/>`, "Knock 不认识"},
		{"击晕行上拉近没给距离", `<Property ID="x" Kind="stun" Enabled="1" Knock="pull"/>`, "位移要给 Dist 与 MoveMS"},
		{"击晕行上拉近没给时长", `<Property ID="x" Kind="stun" Enabled="1" Knock="pull" Dist="4"/>`, "位移要给 Dist 与 MoveMS"},
	} {
		_, err := Load(writeTables(t, miniKinds, `<Object>`+c.row+`</Object>`, ""))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		}
	}
	// 种类表的位移形态同样只认这三种；拉近的种类读得出来。
	for _, move := range []string{"", "push", "launch", "pull"} {
		kinds := strings.Replace(miniKinds, `Move="push"`, `Move="`+move+`"`, 1)
		if _, err := LoadKinds(writeTables(t, kinds, "", "")); err != nil {
			t.Errorf("种类 Move=%q: err = %v", move, err)
		}
	}
	if _, err := LoadKinds(writeTables(t, strings.Replace(miniKinds, `Move="push"`, `Move="pushpull"`, 1), "", "")); err == nil {
		t.Error("种类 Move=pushpull 应报错")
	}
}

func TestKindDuration(t *testing.T) {
	cat := mustLoad(t, miniKinds, "", "")
	stun, _ := cat.Kind("stun")
	// 描述写明 → 取描述的；超过上限按上限截。
	if got := stun.Duration(2000, false); got != 2000 {
		t.Fatalf("描述 2000 → %d", got)
	}
	if got := stun.Duration(9000, false); got != 5000 {
		t.Fatalf("描述 9000 应截到 MaxMS → %d", got)
	}
	if got := stun.Duration(0, true); got != 1500 {
		t.Fatalf("短暂 → %d", got)
	}
	if got := stun.Duration(0, false); got != 3000 {
		t.Fatalf("没写 → %d", got)
	}
	root, _ := cat.Kind("root")
	if got := root.Duration(0, true); got != 2000 {
		t.Fatalf("种类没给 BriefMS 时短暂回落 DefaultMS → %d", got)
	}
}

// 种类表的 StateMS（State 保持多久，毫秒；0 = 到受控结束）与 Down（受控开始时发的击倒帧
// 的 m24 子码；0 = 不发）：不写为 0，写了要是非负整数。
func TestStateMSAndDownColumns(t *testing.T) {
	for _, c := range []struct {
		name, attrs string
		stateMS     int
		down        int
	}{
		{"都不写", "", 0, 0},
		{"写了", ` StateMS="700" Down="4"`, 700, 4},
	} {
		kinds := strings.Replace(miniKinds, `Interrupt="1"`, `Interrupt="1"`+c.attrs, 1)
		stun, _ := mustLoad(t, kinds, "", "").Kind("stun")
		if stun.StateMS != c.stateMS || stun.Down != c.down || stun.State != "hurt_stun_2" {
			t.Errorf("%s: StateMS=%d Down=%d State=%q", c.name, stun.StateMS, stun.Down, stun.State)
		}
	}
	for _, c := range []struct{ name, attr, want string }{
		{"StateMS 是负数", ` StateMS="-1"`, "StateMS"},
		{"StateMS 不是整数", ` StateMS="0.7"`, "StateMS"},
		{"Down 是负数", ` Down="-4"`, "Down"},
		{"Down 不是整数", ` Down="4s"`, "Down"},
	} {
		kinds := strings.Replace(miniKinds, `Interrupt="1"`, `Interrupt="1"`+c.attr, 1)
		if _, err := Load(writeTables(t, kinds, "", "")); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want 含 %q", c.name, err, c.want)
		}
	}
}

// 位移帧的通道两列（PlayerEvent / NoRecord，见 Move）与动作名 MoveAction：种类行与效果行都读得出来；
// 效果行写了的换、没写的沿用种类的（引擎并入后用）；子码要是非负整数。
func TestMoveChannelColumns(t *testing.T) {
	kinds := strings.Replace(miniKinds, `Enabled="0"`, `Enabled="1"`, 1)
	kinds = strings.Replace(kinds, `Move="push" Dist="3"`, `Move="push" PlayerEvent="79" NoRecord="1" MoveAction="hurt_f_1_l" Dist="3"`, 1)
	cat := mustLoad(t, kinds, "", `<Object>
  <Property ID="s1" Kind="push" Dist="4"/>
  <Property ID="s2" Kind="push" Dist="2" PlayerEvent="80" MoveAction="hurt_f_2_l"/>
</Object>`)
	kind, _ := cat.Kind("push")
	if kind.Move.PlayerEvent != 79 || !kind.Move.NoRecord || kind.Move.Action != "hurt_f_1_l" {
		t.Fatalf("种类行的通道没读出来: %+v", kind.Move)
	}
	merged := func(skill string) Move {
		rows := cat.Controls(skill, 1)
		if len(rows) != 1 {
			t.Fatalf("%s 应有一行: %+v", skill, rows)
		}
		return kind.Move.Merge(rows[0].Move)
	}
	if got := merged("s1"); got != (Move{Kind: MovePush, Dist: 4, MS: 500, Speed: 2, Motion2: 4, Motion3: 8,
		MoveFlags: 0x2602, StopFlags: 10, Action: "hurt_f_1_l", PlayerEvent: 79, NoRecord: true}) {
		t.Fatalf("效果行没写通道应沿用种类的（并入后）: %+v", got)
	}
	// 行里写了子码 / 动作名的换，没写的（NoRecord）沿用。
	if got := merged("s2"); got.PlayerEvent != 80 || got.Action != "hurt_f_2_l" || !got.NoRecord || got.Dist != 2 {
		t.Fatalf("效果行写了子码与动作名应覆写种类的（并入后）: %+v", got)
	}
	for _, c := range []struct{ name, attr, want string }{
		{"PlayerEvent 是负数", ` PlayerEvent="-1"`, "PlayerEvent"},
		{"PlayerEvent 不是整数", ` PlayerEvent="79.0"`, "PlayerEvent"},
	} {
		bad := strings.Replace(miniKinds, `Dist="3"`, `Dist="3"`+c.attr, 1)
		if _, err := Load(writeTables(t, bad, "", "")); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("种类行%s: err = %v, want 含 %q", c.name, err, c.want)
		}
		rows := strings.Replace(miniKinds, `Enabled="0"`, `Enabled="1"`, 1)
		_, err := Load(writeTables(t, rows, "", `<Object>
  <Property ID="s1" Kind="push" Dist="4"`+c.attr+`/>
</Object>`))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("效果行%s: err = %v, want 含 %q", c.name, err, c.want)
		}
	}
}

// 没有朝向列（2026-12-14 复审撤掉了 FaceType）：种类行 / 效果行写了 FaceType 也不读，位移参数与没写的
// 完全相同。早先写 0 会把位移记录的朝向翻成运动方向 + π——与官服抓包相反（群战包带抛起的击飞记录朝向
// 全是运动方向），并入时还会把挂在击晕种类上的开太极拉进 / 震开一起翻掉。
func TestMoveIgnoresFaceTypeColumn(t *testing.T) {
	kinds := strings.Replace(miniKinds, `Enabled="0"`, `Enabled="1"`, 1)
	row := func(attr string) string {
		return "<Object>\n  <Property ID=\"s1\" Kind=\"push\" Dist=\"4\"" + attr + "/>\n</Object>"
	}
	base := mustLoad(t, kinds, "", row(""))
	merged := func(cat *Catalog) Move {
		t.Helper()
		kind, _ := cat.Kind("push")
		rows := cat.Controls("s1", 1)
		if len(rows) != 1 {
			t.Fatalf("s1 应有一行: %+v", rows)
		}
		return kind.Move.Merge(rows[0].Move)
	}
	want := merged(base)
	for _, attr := range []string{` FaceType="0"`, ` FaceType="1"`, ` FaceType="-1"`} {
		cat := mustLoad(t, strings.Replace(kinds, `Dist="3"`, `Dist="3"`+attr, 1), "", row(attr))
		if got := merged(cat); got != want {
			t.Errorf("写了%s 的位移参数 = %+v, want %+v", attr, got, want)
		}
	}
	if want.Kind != MovePush || want.Dist != 4 {
		t.Fatalf("前提：并入后应是挪 4 米的击退: %+v", want)
	}
}

// Rotate 列（位移记录的转向）：效果行写了取行的（弧度，原值，正负都认）；并入同其它位移列——行里
// 没写取种类的，都没写是 0（引擎按 −2π 发，fssoloworld 的 knockRotate）。
func TestMoveRotateColumn(t *testing.T) {
	kinds := strings.Replace(miniKinds, `Enabled="0"`, `Enabled="1"`, 1)
	row := func(attr string) string {
		return "<Object>\n  <Property ID=\"s1\" Kind=\"push\" Dist=\"4\"" + attr + "/>\n</Object>"
	}
	merged := func(cat *Catalog) Move {
		t.Helper()
		kind, _ := cat.Kind("push")
		rows := cat.Controls("s1", 1)
		if len(rows) != 1 {
			t.Fatalf("s1 应有一行: %+v", rows)
		}
		return kind.Move.Merge(rows[0].Move)
	}
	if got := merged(mustLoad(t, kinds, "", row(""))); got.Rotate != 0 {
		t.Fatalf("都没写 Rotate 应是 0: %+v", got)
	}
	for _, want := range []float64{6.283, -6.283} {
		cat := mustLoad(t, kinds, "", row(` Rotate="`+fmt.Sprint(want)+`"`))
		if got := merged(cat); math.Abs(float64(got.Rotate)-want) > 0.0005 {
			t.Fatalf("效果行 Rotate=%v 应原值进位移参数: %+v", want, got)
		}
	}
	withKind := strings.Replace(kinds, `ID="push"`, `ID="push" Rotate="6.283"`, 1)
	if got := merged(mustLoad(t, withKind, "", row(""))); math.Abs(float64(got.Rotate)-2*math.Pi) > 0.001 {
		t.Fatalf("行里没写应取种类的 Rotate: %+v", got)
	}
	if got := merged(mustLoad(t, withKind, "", row(` Rotate="-6.283"`))); got.Rotate >= 0 {
		t.Fatalf("行里写了应盖过种类的 Rotate: %+v", got)
	}
}

// 通道两列并入：子码写了才换，NoRecord 只能开。
func TestMoveMergeChannels(t *testing.T) {
	base := Move{Kind: MoveLaunch, Dist: 3, NoRecord: true}
	if got := base.Merge(Move{Dist: 5}); got.Dist != 5 || !got.NoRecord || got.PlayerEvent != 0 {
		t.Fatalf("效果行只写了距离，通道应原样带过去: %+v", got)
	}
	got := Move{Kind: MovePush}.Merge(Move{PlayerEvent: 79, NoRecord: true})
	if got.PlayerEvent != 79 || !got.NoRecord {
		t.Fatalf("效果行写了通道应覆写: %+v", got)
	}
	if got := base.Merge(Move{NoRecord: false}); !got.NoRecord {
		t.Fatalf("NoRecord 行里关不掉种类的: %+v", got)
	}
}

func TestMoveMerge(t *testing.T) {
	base := Move{Kind: MovePush, Dist: 5.3, MS: 850, Speed: 2, Motion2: 4, Motion3: 8, MoveFlags: 0x2602, StopFlags: 0xa}
	if !(Move{}.Merge(base) == base) {
		t.Fatal("零值上并入应得原样")
	}
	if got := base.Merge(Move{}); got != base {
		t.Fatal("并入零值应不变")
	}
	got := base.Merge(Move{Dist: 0.7, MS: 250, Speed: 8, Motion2: 7.8, Motion3: 30.4})
	want := Move{Kind: MovePush, Dist: 0.7, MS: 250, Speed: 8, Motion2: 7.8, Motion3: 30.4, MoveFlags: 0x2602, StopFlags: 0xa}
	if got != want {
		t.Fatalf("merge = %+v, want %+v", got, want)
	}
	// 距离的口径跟着距离走：覆写了 Dist 就连 DistAbs 一起换，没覆写 Dist 的口径不变。
	abs := base
	abs.DistAbs = true
	if got := abs.Merge(Move{Dist: 2}); got.DistAbs {
		t.Fatalf("覆写距离后口径应跟着换: %+v", got)
	}
	if got := abs.Merge(Move{MS: 250}); !got.DistAbs || got.Dist != 5.3 {
		t.Fatalf("没覆写距离时口径与距离都不变: %+v", got)
	}
}

// DistAbs 列读得出来；没写的行与种类行都是「再挪 Dist 米」。
func TestMoveDistAbsColumn(t *testing.T) {
	cat := mustLoad(t, strings.Replace(miniKinds, `Enabled="0"`, `Enabled="1"`, 1), "", `<Object>
  <Property ID="s1" Kind="push" Dist="4" DistAbs="1"/>
  <Property ID="s2" Kind="push" Dist="2"/>
</Object>`)
	if kind, _ := cat.Kind("push"); kind.Move.DistAbs {
		t.Fatalf("种类行没写 DistAbs: %+v", kind.Move)
	}
	if rows := cat.Controls("s1", 1); len(rows) != 1 || !rows[0].Move.DistAbs || rows[0].Move.Dist != 4 {
		t.Fatalf("效果行的 DistAbs 没读出来: %+v", rows)
	}
	if rows := cat.Controls("s2", 1); len(rows) != 1 || rows[0].Move.DistAbs || rows[0].Move.Dist != 2 {
		t.Fatalf("没写 DistAbs 的行应是「再挪 Dist 米」: %+v", rows)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var digits []byte
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	if neg {
		return "-" + string(digits)
	}
	return string(digits)
}

func flagText(on bool) string {
	if on {
		return "1"
	}
	return "0"
}

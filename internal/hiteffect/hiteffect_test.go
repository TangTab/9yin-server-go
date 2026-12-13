package hiteffect

import (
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
	// 词表直接取自真实招式描述的普查：九个种类的顺序即文件序。
	if got := strings.Join(ids, ","); got != "stun,root,silence,banqinggong,noparry,disarm,push,launch,knockdown" {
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
	launch, _ := cat.Kind("launch")
	if launch.Move.Kind != MoveLaunch || launch.Move.MoveFlags != 0x1702 || launch.Move.Action != "hurt_f_1_l" ||
		launch.State != "hurt_spitout" || launch.Immune != "CantHitOutEffect" {
		t.Fatalf("launch = %+v", launch)
	}
	down, _ := cat.Kind("knockdown")
	if !down.Move.IsZero() || down.State != "" || down.Immune != "CantHitDownEffect" || down.Hurt != "" {
		t.Fatalf("knockdown = %+v", down)
	}
	if _, err := skilldesc.NewMatcher(cat.Vocab()); err != nil {
		t.Fatalf("种类表的词表编不出解析器: %v", err)
	}

	// 订正表迁入的三条抓包行。
	rows := cat.Controls("skill_musejuben_4", 1)
	if len(rows) != 1 {
		t.Fatalf("skill_musejuben_4 可生效行 = %+v, want 一处击晕", rows)
	}
	e := rows[0]
	if e.Kind != "stun" || e.DurMS != 4000 || e.Buff != "buf_skill_musejuben_41" ||
		strings.Join(e.Riders, ",") != "buf_skill_musejuben_42" || e.HitBuff != "buf_CS_wd_tjq08" || e.HitBuffMS != 3000 ||
		e.Knock != "pushpull" || e.FromBeat != 2 || e.Source != "capture" {
		t.Fatalf("skill_musejuben_4 = %+v", e)
	}
	if e.Move.Dist != 5.3 || e.Move.MS != 850 || e.Alt.Dist != 0.7 || e.Alt.MS != 250 || e.Alt.Motion3 != 30.4 {
		t.Fatalf("推—拉的位移参数 = %+v / %+v", e.Move, e.Alt)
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
		{"Move 不认识的形态", strings.Replace(miniKinds, `Move="push"`, `Move="pull"`, 1), "", "", "Move"},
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
            Knock="pushpull" Dist="4" AltDist="1"/>
  <Property ID="y" Kind="stun"/>
</Object>`
	cat := mustLoad(t, miniKinds, effect, "")
	x := cat.All("x", 1)[0]
	if x.Target != skilldesc.TargetAttacker || x.Beat != skilldesc.BeatLast || !x.Unparried || x.Chance != 35 ||
		x.FromBeat != 3 || x.Knock != "pushpull" || x.Move.Dist != 4 || x.Alt.Dist != 1 || x.Source != "desc" {
		t.Fatalf("x = %+v", x)
	}
	y := cat.All("y", 1)[0]
	if y.Target != skilldesc.TargetVictim || y.Beat != "" || y.Chance != 100 || y.FromBeat != 1 || y.Level != 0 ||
		y.Unparried || y.IgnoreParry || y.Enabled != true {
		t.Fatalf("缺省值 y = %+v", y)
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

// DistAbs 列读得出来（主位移与拉回两套各写各的）；没写的行与种类行都是「再挪 Dist 米」。
func TestMoveDistAbsColumn(t *testing.T) {
	cat := mustLoad(t, strings.Replace(miniKinds, `Enabled="0"`, `Enabled="1"`, 1), "", `<Object>
  <Property ID="s1" Kind="push" Dist="4" DistAbs="1" Knock="pushpull" AltDist="1" AltDistAbs="1" AltMoveMS="100"/>
  <Property ID="s2" Kind="push" Dist="2"/>
</Object>`)
	if kind, _ := cat.Kind("push"); kind.Move.DistAbs {
		t.Fatalf("种类行没写 DistAbs: %+v", kind.Move)
	}
	if rows := cat.Controls("s1", 1); len(rows) != 1 || !rows[0].Move.DistAbs || rows[0].Move.Dist != 4 ||
		!rows[0].Alt.DistAbs || rows[0].Alt.Dist != 1 {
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

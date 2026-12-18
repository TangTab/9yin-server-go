package rule

// rule_test.go 规则表装载：缺省回落、覆盖、大小写与行内注释、GBK、时长、列表、坏值、
// 重复登记、生成的文件里的多余键、同名的文件、对具体目录对账（CheckDir）。

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/encoding/simplifiedchinese"
)

// withRoot 建一个数据根（ini/rule 下放 files），指过去并清缓存。
func withRoot(t *testing.T, files map[string][]byte) string {
	t.Helper()
	root := t.TempDir()
	for rel, raw := range files {
		path := filepath.Join(root, "ini", "rule", filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("NINEYIN_DATA_ROOT", root)
	reset()
	return root
}

func object(rows string) []byte {
	return []byte("<?xml version=\"1.0\" encoding=\"utf-8\"?>\n<Object>\n" + rows + "</Object>\n")
}

func TestNoTableFallsBackToDefaults(t *testing.T) {
	withRoot(t, nil)
	if got := Duration("Npc", "CorpseKeep", "MS", 5*time.Second, "尸体停留"); got != 5*time.Second {
		t.Fatalf("没有规则表时要回缺省，得到 %v", got)
	}
	if got := Float32("RoleSpeed", "RunSpeed", "Value", 3.9, "跑步速度"); got != 3.9 {
		t.Fatalf("没有规则表时要回缺省，得到 %v", got)
	}
	rep := Audit()
	if rep.Root != "" || rep.Entries != 2 || len(rep.Missing) != 2 || rep.Clean() {
		t.Fatalf("没有规则表时的对账不对：%+v", rep)
	}
	if !strings.Contains(rep.Summary(), "没找到 ini/rule") {
		t.Fatalf("摘要要说明没找到规则表：%s", rep.Summary())
	}
}

func TestTableOverridesAndIsCaseInsensitive(t *testing.T) {
	withRoot(t, map[string][]byte{
		"Npc.xml": object(`<Property ID="CorpseKeep" MS="7000" desc="尸体停留"/>` + "\n" +
			`<Property id="respawndelay" value="20"/>`),
	})
	if got := Duration("npc", "corpsekeep", "ms", 5*time.Second, "尸体停留"); got != 7*time.Second {
		t.Fatalf("CorpseKeep 要取表里的 7000 毫秒，得到 %v", got)
	}
	if got := Int32("NPC", "RespawnDelay", "Value", 15, "重生间隔"); got != 20 {
		t.Fatalf("RespawnDelay 要取表里的 20，得到 %v", got)
	}
	if got := Duration("Npc", "CorpseKeep", "MS", 5*time.Second, "尸体停留"); got != 7*time.Second {
		t.Fatalf("重复登记同一个键要回同一个值，得到 %v", got)
	}
	rep := Audit()
	if !rep.Clean() || rep.Entries != 2 || rep.Resolved != 2 || rep.Root == "" || len(rep.Files) != 1 {
		t.Fatalf("对账不对：%+v", rep)
	}
	// 表值与代码缺省不同的键要单列出来（启动日志靠它看见「接到了别处的旧表」）。
	if len(rep.Diff) != 2 || len(rep.Lines()) != 3 || !strings.Contains(rep.Lines()[2], "[异于缺省] NPC.xml: RespawnDelay.Value = 20（代码缺省 15）") {
		t.Fatalf("异于缺省的键要逐行列出来：%v", rep.Lines())
	}
}

// TestTestBinaryIgnoresCandidateTables 测试二进制（<包>.test）不读候选序里的表：数据根候选里
// 明明有一份也不读——取值是给人调的，测试固定走代码缺省，改表不会让测试变红。
// 显式给 NINEYIN_DATA_ROOT 的照读（上面几个用例都是这么读的）。
func TestTestBinaryIgnoresCandidateTables(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "Res", "ini", "rule")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Npc.xml"), object(`<Property ID="CorpseKeep" MS="7000"/>`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	t.Setenv("NINEYIN_DATA_ROOT", "")
	reset()
	if got := Duration("Npc", "CorpseKeep", "MS", 5*time.Second, ""); got != 5*time.Second {
		t.Fatalf("测试二进制读了候选序里的表（得到 %v），测试会跟着表里的取值变红", got)
	}
}

// TestOutOfRangeValuesFallBack 越界的数（超出 int32、NaN / Inf、溢出时长）当坏值：回缺省、报出来。
// 这些值有的会被拿去做除数，放进去了会崩进程。
func TestOutOfRangeValuesFallBack(t *testing.T) {
	withRoot(t, map[string][]byte{"T.xml": object(
		`<Property ID="A" I3="4294967297" F="NaN" FS="inf" D="1e20"/>`)})
	if Int32("T", "A", "I3", 7, "") != 7 || Float("T", "A", "F", 3, "") != 3 ||
		Float32("T", "A", "FS", 1, "") != 1 || Duration("T", "A", "D", time.Second, "") != time.Second {
		t.Fatal("越界的值要回缺省")
	}
	if rep := Audit(); len(rep.Bad) != 4 || rep.Resolved != 0 {
		t.Fatalf("四个越界值都要报出来：%+v", rep.Lines())
	}
}

func TestInlineCommentAndGBK(t *testing.T) {
	// 黑金 pk.xml 的写法：值后面跟 // 注释，文件是 GBK。
	gbk, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(
		"<?xml version=\"1.0\" encoding=\"gb2312\"?>\n<Object>\n<Property ID = \"ShaQi\" AttackPeaceValue = \"300 //攻击和平模式者杀气增加\"/>\n" +
			"</Object>\n"))
	if err != nil {
		t.Fatal(err)
	}
	withRoot(t, map[string][]byte{"pk.xml": gbk})
	if got := Int("pk", "ShaQi", "AttackPeaceValue", 0, "攻击和平模式者杀气增加"); got != 300 {
		t.Fatalf("值后面的行内注释要剥掉，得到 %v", got)
	}
}

func TestBadValueFallsBack(t *testing.T) {
	withRoot(t, map[string][]byte{"Npc.xml": object(
		`<Property ID="CorpseKeep" MS="abc"/>` + "\n" + `<Property ID="Range" Value=""/>` + "\n" + `<Property ID="Count" Value="2.5"/>`)})
	if got := Duration("Npc", "CorpseKeep", "MS", 5*time.Second, ""); got != 5*time.Second {
		t.Fatalf("坏值要回缺省，得到 %v", got)
	}
	if got := Float("Npc", "Range", "Value", 3.0, ""); got != 3.0 {
		t.Fatalf("空值要回缺省，得到 %v", got)
	}
	if got := Int("Npc", "Count", "Value", 7, ""); got != 7 {
		t.Fatalf("不是整数要回缺省，得到 %v", got)
	}
	rep := Audit()
	if len(rep.Bad) != 3 || rep.Resolved != 0 || rep.Clean() {
		t.Fatalf("三个坏值都要报出来：%+v", rep)
	}
	if rep.Bad[1].Bad != "(空)" {
		t.Fatalf("空值的原文要写成 (空)，得到 %q", rep.Bad[1].Bad)
	}
}

func TestKinds(t *testing.T) {
	withRoot(t, map[string][]byte{"T.xml": object(
		`<Property ID="A" F="0.5" D="1500" L="1,0.4,0.2" I3="3.0"/>`)})
	if got := Duration("T", "A", "F", 0, ""); got != 500*time.Microsecond {
		t.Fatalf("时长可带小数毫秒，得到 %v", got)
	}
	if got := Duration("T", "A", "D", 0, ""); got != 1500*time.Millisecond {
		t.Fatalf("时长按毫秒，得到 %v", got)
	}
	got := Floats("T", "A", "L", []float64{1}, "")
	if len(got) != 3 || got[1] != 0.4 {
		t.Fatalf("小数列表按逗号拆，得到 %v", got)
	}
	if Int32("T", "A", "I3", 0, "") != 3 {
		t.Fatal("3.0 写法的整数取值不对")
	}
	if got := FormatValue(kindDuration, 1500*time.Millisecond); got != "1500" {
		t.Fatalf("时长的表内写法要是毫秒，得到 %s", got)
	}
	if got := FormatValue(kindFloat32, float32(3.9)); got != "3.9" {
		t.Fatalf("单精度的表内写法不对，得到 %s", got)
	}
	if got := FormatValue(kindFloats, []float64{1, 0.4, 0.2}); got != "1,0.4,0.2" {
		t.Fatalf("列表的表内写法不对，得到 %s", got)
	}
}

func TestDuplicateRegisterPanics(t *testing.T) {
	withRoot(t, nil)
	Float("Npc", "CorpseKeep", "Value", 5, "")
	defer func() {
		if recover() == nil {
			t.Fatal("同一个键登记两次、缺省不同，要 panic")
		}
	}()
	Float("Npc", "CorpseKeep", "Value", 6, "")
}

func TestGeneratedFileStaleKeys(t *testing.T) {
	marker := "<!-- " + GeneratedMark + " 生成 -->\n"
	withRoot(t, map[string][]byte{
		"Gen.xml": append([]byte(marker), object(`<Property ID="Known" Value="1" desc="甲"/><Property ID="Extra" Value="2"/>`)...),
		"Old.xml": object(`<Property ID="Known" Value="9" Unused="7"/>`),
	})
	Int("Gen", "Known", "Value", 0, "")
	Int("Old", "Known", "Value", 0, "")
	rep := Audit()
	if len(rep.Stale) != 1 || rep.Stale[0] != "Gen.xml: extra.value" {
		t.Fatalf("只有生成的文件报多余键（desc 不算），得到 %v", rep.Stale)
	}
}

func TestDuplicateFileNameAcrossDirs(t *testing.T) {
	withRoot(t, map[string][]byte{
		"a/Dup.xml": object(`<Property ID="K" Value="1"/>`),
		"b/dup.xml": object(`<Property ID="K" Value="2"/>`),
	})
	if got := Int("Dup", "K", "Value", 0, ""); got != 1 {
		t.Fatalf("同名文件后读到的那个不读，得到 %v", got)
	}
	if rep := Audit(); len(rep.Broken) != 1 || !strings.Contains(rep.Broken[0], "同名") {
		t.Fatalf("同名文件要记进 Broken：%v", rep.Broken)
	}
}

func TestCheckDirAgainstAnotherRoot(t *testing.T) {
	rootA := withRoot(t, map[string][]byte{"Npc.xml": object(`<Property ID="CorpseKeep" MS="7000"/>`)})
	if got := Duration("Npc", "CorpseKeep", "MS", 5*time.Second, ""); got != 7*time.Second {
		t.Fatalf("进程装的是 A，得到 %v", got)
	}
	dirB := filepath.Join(t.TempDir(), "ini", "rule")
	if err := os.MkdirAll(dirB, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirB, "Npc.xml"), object(`<Property ID="CorpseKeep" MS="8000"/><Property ID="Ghost" MS="1"/>`), 0o644); err != nil {
		t.Fatal(err)
	}
	rep := CheckDir(dirB)
	if rep.Root != dirB || !rep.Clean() || rep.Resolved != 1 || len(rep.Missing) != 0 {
		t.Fatalf("按 B 对账：登记的键在 B 里有：%+v", rep)
	}
	if got := Duration("Npc", "CorpseKeep", "MS", 5*time.Second, ""); got != 7*time.Second {
		t.Fatal("按别的目录对账不能动进程里的生效值")
	}
	if rep := CheckDir(filepath.Join(rootA, "nope")); rep.Root != "" || len(rep.Missing) != 1 {
		t.Fatalf("目录不在时全是 Missing：%+v", rep)
	}
}

func TestUnreadableFileIsReportedNotFatal(t *testing.T) {
	withRoot(t, map[string][]byte{
		"Bad.xml":  []byte("<Object><Property ID=\"A\" Value=\"1\">"),
		"Good.xml": object(`<Property ID="K" Value="4"/>`),
	})
	if got := Int("Bad", "A", "Value", 0, ""); got != 0 {
		t.Fatalf("解不动的文件里的键要回缺省，得到 %v", got)
	}
	if got := Int("Good", "K", "Value", 0, ""); got != 4 {
		t.Fatalf("别的文件照常读，得到 %v", got)
	}
	rep := Audit()
	if len(rep.Broken) != 1 || !bytes.Contains([]byte(rep.Broken[0]), []byte("Bad.xml")) {
		t.Fatalf("解不动的文件要记进 Broken：%v", rep.Broken)
	}
}

package exchangedata

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeExchange 建一个只含兑换表的数据根。
func writeExchange(t *testing.T, text string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "share", "item"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "share", "item", "exchangeitem.ini"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

// TestLoadRootParsesTable 各键落位；配置串 11 域。
func TestLoadRootParsesTable(t *testing.T) {
	root := writeExchange(t, strings.Join([]string{
		"[1]",
		"ConditionType=0",
		"Item=pingzheng001,1;pingzheng002,2",
		"",
		"[15305]",
		"Condition2=109297",
		"Item=book_CS_jh_huodong202608_mark,1",
		"",
		"[13094]",
		"Condition=120958",
		"Prop=CapitalType2,100000",
		"",
		"[70001]",
		"Type=1",
		"AddValue=2000",
		"BindStatus=1",
		"Filters=107028,107230",
		"Item=stuff_jiebang_01,1;item_sjh_jxf,300",
		"Prop=SchoolContribute,40",
		"ConditionType=1",
		"Condition=933,1274",
		"Condition2=111404,111523",
	}, "\r\n"))
	c := LoadRoot(root)
	if c.Missing || c.Len() != 4 {
		t.Fatalf("Missing=%v Len=%d（root %s）", c.Missing, c.Len(), c.Root)
	}
	e, ok := c.Lookup(1)
	if !ok || e.ItemString() != "pingzheng001,1;pingzheng002,2" || e.ConditionType != 0 || len(e.Conditions) != 0 {
		t.Fatalf("[1] = %+v", e)
	}
	if e, ok := c.Lookup(15305); !ok || len(e.Conditions2) != 1 || e.Conditions2[0] != 109297 || len(e.Items) != 1 || e.Items[0].Count != 1 {
		t.Fatalf("[15305] = %+v", e)
	}
	if e, ok := c.Lookup(13094); !ok || len(e.Props) != 1 || e.Props[0] != (PropCost{"CapitalType2", 100000}) || e.Conditions[0] != 120958 {
		t.Fatalf("[13094] = %+v", e)
	}
	if _, ok := c.Lookup(999999); ok {
		t.Fatal("未知兑换号不该命中")
	}
	if _, ok := (*Catalog)(nil).Lookup(1); ok || (*Catalog)(nil).Len() != 0 {
		t.Fatal("nil 目录须安全")
	}

	big, _ := c.Lookup(70001)
	want := "1|2000|1|stuff_jiebang_01,1;item_sjh_jxf,300|1|0|1|933,1274|111404,111523|107028,107230|SchoolContribute,40"
	if got := big.ConfigString(); got != want {
		t.Fatalf("ConfigString = %q\n            want %q", got, want)
	}
	if n := strings.Count(big.ConfigString(), "|"); n != 10 {
		t.Fatalf("配置串分隔符 %d 个，want 10（11 域）", n)
	}
	// 无 BindStatus：ShowBind 域 0。
	plain, _ := c.Lookup(1)
	if got := plain.ConfigString(); got != "0||0|pingzheng001,1;pingzheng002,2|0|0|0||||" {
		t.Fatalf("[1] ConfigString = %q", got)
	}
}

// TestLoadRootDirtyValues 脏值不挡其余节：缺数量按 1 件、非正数量按 1 件、条件号
// 列表里的非法项跳过。
func TestLoadRootDirtyValues(t *testing.T) {
	root := writeExchange(t, "[5]\nItem=abc;x,0;y,-3\nCondition=12,zz,14\nProp=CapitalType1,notanumber\n")
	c := LoadRoot(root)
	e, ok := c.Lookup(5)
	if !ok {
		t.Fatal("[5] 缺席")
	}
	if len(e.Items) != 3 || e.Items[0] != (Cost{"abc", 1}) || e.Items[1] != (Cost{"x", 1}) || e.Items[2] != (Cost{"y", 1}) {
		t.Fatalf("Items = %+v", e.Items)
	}
	if len(e.Conditions) != 2 || e.Conditions[0] != 12 || e.Conditions[1] != 14 {
		t.Fatalf("Conditions = %v", e.Conditions)
	}
	if len(e.Props) != 1 || e.Props[0].Value != 0 {
		t.Fatalf("Props = %+v", e.Props)
	}
}

// TestLoadRootMissing 表缺席 / 根为空：不报错、空目录、Missing 置位。
func TestLoadRootMissing(t *testing.T) {
	for _, root := range []string{"", t.TempDir()} {
		c := LoadRoot(root)
		if !c.Missing || c.Len() != 0 {
			t.Fatalf("root %q: Missing=%v Len=%d", root, c.Missing, c.Len())
		}
	}
}

// TestLoadRootGBK GBK 表按 GB18030 转码后解析。
func TestLoadRootGBK(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "share", "item"), 0o755); err != nil {
		t.Fatal(err)
	}
	// "；" 的 GBK 字节夹在数量后是脏值；节里的半角分号才是分隔符。
	raw := append([]byte("[9]\r\nAddValue=abc\r\nItem=item_x,5;item_y,2\r\n"), 0xD6, 0xD0, 0xCE, 0xC4)
	if err := os.WriteFile(filepath.Join(root, "share", "item", "exchangeitem.ini"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	c := LoadRoot(root)
	if c.Missing {
		t.Fatal("GBK 表不该判缺席")
	}
	e, ok := c.Lookup(9)
	if !ok || len(e.Items) != 2 || e.Items[1] != (Cost{"item_y", 2}) {
		t.Fatalf("[9] = %+v", e)
	}
}

// TestLoadRootRealTable 仓内真表（testdata 层）：节数与几个已知节。
func TestLoadRootRealTable(t *testing.T) {
	root := "../../testdata"
	if _, err := os.Stat(filepath.Join(root, "b002.rep")); err != nil {
		t.Skip("testdata b002.rep 不在位")
	}
	c := LoadRoot(root)
	if c.Missing {
		t.Skip("兑换表不在 testdata 层里")
	}
	if c.Len() < 10586 {
		t.Fatalf("真表节数 %d，want >= 10586", c.Len())
	}
	if e, ok := c.Lookup(15305); !ok || e.Items[0] != (Cost{"book_CS_jh_huodong202608_mark", 1}) || e.Conditions2[0] != 109297 {
		t.Fatalf("[15305] = %+v", e)
	}
	if e, ok := c.Lookup(13094); !ok || e.Props[0] != (PropCost{"CapitalType2", 100000}) {
		t.Fatalf("[13094] = %+v", e)
	}
	if e, ok := c.Lookup(1); !ok || len(e.Items) != 2 || e.Items[1] != (Cost{"pingzheng002", 1}) {
		t.Fatalf("[1] = %+v", e)
	}
	if ids := c.IDs(); len(ids) != c.Len() {
		t.Fatalf("IDs %d ≠ Len %d", len(ids), c.Len())
	}
}

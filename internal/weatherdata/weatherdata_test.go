package weatherdata

import (
	"os"
	"path/filepath"
	"testing"
)

// writeFile 在临时数据根下落一份天气表（散文件直读）。
func writeFile(t *testing.T, body string) string {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, filepath.FromSlash(weatherFile))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

// TestLoadRootParsesTable 表在位：节按键名序进目录，Tips / Para / type 逐项取到；
// 内建别名 light_rain 指向的 tq901 节在表里——按别名取到的带表里的时段与类型。
func TestLoadRootParsesTable(t *testing.T) {
	root := writeFile(t, `
// 注释行
[tq901]
txid=light_rain,light_smoke
type=1
1=1000/1/1
Para=Light_rain_001
Tips=小雨

[tq903]
txid=heavy_rain,heavy_lightning,heavy_smoke
type=3
Para=Heavy_rain_001

[new913]
txid=middling_smoke
type=11
Para=Middling_fog_001
Tips=大雾

[tq999]
txid=
type=15

[tq_yueshi]
type=13
Tips=月食
`)
	c := LoadRoot(root)
	if c.Missing || c.Root != root {
		t.Fatalf("catalog: missing=%t root=%q", c.Missing, c.Root)
	}
	// 没有特效的节（tq999 / tq_yueshi）不进目录；节名大小写不敏感。
	for _, key := range []string{"tq999", "tq_yueshi"} {
		if _, ok := c.Lookup(key); ok {
			t.Fatalf("%s 没有特效却进了目录", key)
		}
	}
	rain, ok := c.Lookup("LIGHT_RAIN")
	if !ok {
		t.Fatal("light_rain 别名缺席")
	}
	if rain.TXID != "light_rain,light_smoke" || rain.Type != 1 || rain.TimeID != "Light_rain_001" || rain.Label != "小雨" || !rain.BuiltIn {
		t.Fatalf("light_rain = %+v", rain)
	}
	// 节名大小写不敏感：键按写进表里的大小写保留，查找不分大小写。
	heavy, ok := c.Lookup("TQ903")
	if !ok || heavy.Key != "tq903" || heavy.Type != 3 || heavy.TimeID != "Heavy_rain_001" || heavy.Label != "tq903" {
		t.Fatalf("tq903 = %+v ok=%t", heavy, ok)
	}
	fog, _ := c.Lookup("new913")
	if fog.Type != 11 || fog.Label != "大雾" || fog.BuiltIn {
		t.Fatalf("new913 = %+v", fog)
	}
	// 同名键：表节 tq901 与别名 light_rain 是两条；内建七档齐全。
	for _, key := range []string{"clear", "medium_rain", "heavy_rain", "light_snow", "medium_snow", "heavy_snow"} {
		if _, ok := c.Lookup(key); !ok {
			t.Fatalf("内建别名 %s 缺席", key)
		}
	}
	if n := c.Len(); n != 7+3 { // 七个别名＋tq901 / tq903 / new913
		t.Fatalf("Len = %d", n)
	}
	all := c.All()
	if all[0].Key != "clear" || all[6].Key != "heavy_snow" || all[7].Key != "new913" {
		t.Fatalf("All 序 = %v", all)
	}
}

// TestLoadRootGBK 表是 GBK 编码：转码后 Tips 读成中文。
func TestLoadRootGBK(t *testing.T) {
	root := writeFile(t, "")
	// "小雨" 的 GB18030 字节。
	body := append([]byte("[new901]\r\ntxid=light_rain,light_smoke\r\ntype=1\r\nTips="), 0xD0, 0xA1, 0xD3, 0xEA, '\r', '\n')
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(weatherFile)), body, 0o644); err != nil {
		t.Fatal(err)
	}
	c := LoadRoot(root)
	p, ok := c.Lookup("new901")
	if !ok || p.Label != "小雨" {
		t.Fatalf("new901 = %+v ok=%t", p, ok)
	}
}

// TestLoadRootMissing 表缺席 / 根为空：不报错，只剩内建七档，Missing 置位；nil
// 目录的 Lookup 回 false、All 回内建。
func TestLoadRootMissing(t *testing.T) {
	empty := LoadRoot(t.TempDir())
	if !empty.Missing || empty.Len() != 7 {
		t.Fatalf("empty root: missing=%t len=%d", empty.Missing, empty.Len())
	}
	// 缺表：内建档位自带表里的真值（特效 / 类型 / 时段），可直接下发。
	if p, ok := empty.Lookup("heavy_snow"); !ok || p.TXID != "heavy_snow,heavy_smoke/middling_snow,middling_smoke" || p.Type != 6 || p.TimeID != "Heavy_snow_001" {
		t.Fatalf("heavy_snow = %+v", p)
	}
	if p, ok := empty.Lookup("clear"); !ok || p.TXID != "" || p.Type != 0 || p.TimeID != "" {
		t.Fatalf("clear = %+v", p)
	}
	// 别名对应节在表里缺节时：保留内建真值。
	if p, ok := empty.Lookup("light_rain"); !ok || p.TXID != "light_rain,light_smoke" || p.TimeID != "Light_rain_001" || p.Label != "小雨" {
		t.Fatalf("light_rain = %+v", p)
	}
	if _, ok := empty.Lookup("tq901"); ok {
		t.Fatal("表缺席时 tq901 不该在目录里")
	}
	none := LoadRoot("")
	if !none.Missing || none.Len() != 7 {
		t.Fatalf("blank root: missing=%t len=%d", none.Missing, none.Len())
	}
	var nilCatalog *Catalog
	if _, ok := nilCatalog.Lookup("clear"); ok {
		t.Fatal("nil 目录 Lookup 应 false")
	}
	if len(nilCatalog.All()) != 7 || nilCatalog.Len() != 7 {
		t.Fatal("nil 目录 All 应是内建七档")
	}
	if Clear().Type != 0 || Clear().TXID != "" {
		t.Fatalf("Clear = %+v", Clear())
	}
}

// TestLoadRootRealTable 仓内 testdata 的真表（b002 层）：只在数据根在位时跑。
func TestLoadRootRealTable(t *testing.T) {
	root := "../../testdata"
	if _, err := os.Stat(filepath.Join(root, "b002.rep")); err != nil {
		t.Skip("testdata b002.rep 不在位")
	}
	c := LoadRoot(root)
	if c.Missing {
		t.Skip("天气表不在 testdata 层里")
	}
	if c.Len() < 98 {
		t.Fatalf("真表节数 %d，want >= 98", c.Len())
	}
	for key, want := range map[string]struct {
		typ   uint32
		ttid  string
		label string
	}{
		"light_rain":  {1, "Light_rain_001", "小雨"},
		"heavy_snow":  {6, "Heavy_snow_001", ""},
		"new913":      {11, "Middling_fog_001", "大雾"},
		"test_shabao": {9, "Heavy_sandstorm_001", "test_shabao"},
	} {
		p, ok := c.Lookup(key)
		if !ok {
			t.Fatalf("%s 缺席", key)
		}
		if p.Type != want.typ || p.TimeID != want.ttid {
			t.Fatalf("%s = %+v, want type=%d para=%s", key, p, want.typ, want.ttid)
		}
		if want.label != "" && p.Label != want.label {
			t.Fatalf("%s label=%q want %q", key, p.Label, want.label)
		}
	}
	if _, ok := c.Lookup("tq999"); ok {
		t.Fatal("tq999 没有特效，不该进目录")
	}
}

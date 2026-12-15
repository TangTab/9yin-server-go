package placedata

// placedata_test.go 风水宝地数据面：加成表 XML、宝地标记（真数据根的摆放 × 模板半径）、
// 城内判定的几何与位图查询、禁地 / 资源名识别。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// shippedSpeedAdd 仓内加成表的 35 格（需求表刻度：较适合 10 / 最适合 20 / 市 −8；位号 → 刚 柔 阴 阳
// 太极 阴柔 阳刚）。哪些格非 0 与客户端 placespeedadd.ini 逐格同形（客户端那张表管提示后缀）。
var shippedSpeedAdd = map[int32][7]int32{
	1: {10, 10, 10, 10, 20, 0, 0},
	2: {0, 10, 10, 0, 0, 20, 0},
	3: {20, 0, 20, 0, 10, 10, 10},
	4: {10, 0, 0, 10, 0, 0, 20},
	5: {0, 20, 0, 20, 10, 10, 10},
	6: {-8, -8, -8, -8, -8, -8, -8},
}

// clientSpeedAdd 客户端 share\faculty\placespeedadd.ini 的 35 格（官服刻度；与本表的非 0 格同形）。
var clientSpeedAdd = map[int32][7]int32{
	1: {3, 3, 3, 3, 5, 0, 0},
	2: {0, 3, 3, 0, 0, 5, 0},
	3: {5, 0, 5, 0, 3, 3, 3},
	4: {3, 0, 0, 3, 0, 0, 5},
	5: {0, 5, 0, 5, 3, 3, 3},
	6: {0, 0, 0, 0, 0, 0, 0},
}

func repoPath(elem ...string) string {
	abs, err := filepath.Abs(filepath.Join(append([]string{"..", ".."}, elem...)...))
	if err != nil {
		panic(err)
	}
	return abs
}

func assertShippedTable(t *testing.T, table *Table) {
	t.Helper()
	for place, row := range shippedSpeedAdd {
		for i, want := range row {
			if got := table.SpeedAdd(place, int32(i+1)); got != want {
				t.Fatalf("位号 %d × 五行 %d = %d，要 %d", place, i+1, got, want)
			}
		}
	}
	// 位号 1–5 的非 0 格与客户端表同形：客户端按它那张表决定提不提示「（山）」后缀，两表不同形就会出现
	// 「有加成却没后缀 / 没加成却有后缀」。「市」不比——客户端表那一行全 0（官服不减速度），本表按
	// 需求是 −8，提示里本来就没有「（市）」后缀、只显示「缓慢」。
	for place, row := range clientSpeedAdd {
		if place == PlaceShi {
			continue
		}
		for i, client := range row {
			if (client != 0) != (table.SpeedAdd(place, int32(i+1)) != 0) {
				t.Fatalf("位号 %d × 五行 %d：本表 %d、客户端表 %d——非 0 格不同形", place, i+1, table.SpeedAdd(place, int32(i+1)), client)
			}
		}
	}
	for _, tc := range [][2]int32{{0, 6}, {7, 1}, {2, 0}, {2, 8}, {-1, 1}} {
		if got := table.SpeedAdd(tc[0], tc[1]); got != 0 {
			t.Fatalf("越界 SpeedAdd(%d, %d) = %d，要 0", tc[0], tc[1], got)
		}
	}
	if names := strings.Join(table.Names[1:], ","); names != "山,水,洞,林,雪,市" {
		t.Fatalf("位号名 = %q", names)
	}
}

// TestParseTable 仓内那份加成表（testdata/ini/Faculty/PlaceSpeedAdd.xml）逐格＝需求表刻度、非 0 格
// 与客户端表同形，城镇类区域号与禁地位号读对。
func TestParseTable(t *testing.T) {
	raw, err := os.ReadFile(repoPath("testdata", "ini", Dir, File))
	if err != nil {
		t.Skipf("加成表散文件不在（%v）", err)
	}
	table, err := parseTable(raw)
	if err != nil {
		t.Fatalf("parseTable: %v", err)
	}
	assertShippedTable(t, table)
	for id := 10; id <= 18; id++ {
		if !table.CityInfo[id] {
			t.Fatalf("区域号 %d 应属城镇类", id)
		}
	}
	for _, id := range []int{2, 9, 19, 28, 51} {
		if table.CityInfo[id] {
			t.Fatalf("区域号 %d 不该属城镇类", id)
		}
	}
	if table.ClonePlace != PlaceDong {
		t.Fatalf("ClonePlace = %d，要 3（洞）", table.ClonePlace)
	}
}

// TestParseTableErrors 坏表逐类报错（行数、格数、格值、City、Clone）。
func TestParseTableErrors(t *testing.T) {
	const head = `<Object>` +
		`<Property ID="1" Name="山" Add="3,3,3,3,5,0,0"/>` +
		`<Property ID="2" Name="水" Add="0,3,3,0,0,5,0"/>` +
		`<Property ID="3" Name="洞" Add="5,0,5,0,3,3,3"/>` +
		`<Property ID="4" Name="林" Add="3,0,0,3,0,0,5"/>` +
		`<Property ID="5" Name="雪" Add="0,5,0,5,3,3,3"/>`
	cases := map[string]string{
		"少了市那一行":          head + `</Object>`,
		"格数不对":            head + `<Property ID="6" Name="市" Add="0,0,0"/>` + `</Object>`,
		"格值不是整数":          head + `<Property ID="6" Name="市" Add="0,0,0,0,0,0,x"/>` + `</Object>`,
		"位号越界":            head + `<Property ID="7" Name="?" Add="0,0,0,0,0,0,0"/>` + `</Object>`,
		"位号 0":            head + `<Property ID="0" Name="?" Add="0,0,0,0,0,0,0"/>` + `</Object>`,
		"格值过大":            head + `<Property ID="6" Add="0,0,0,0,0,0,1001"/>` + `</Object>`,
		"格值过小":            head + `<Property ID="6" Add="0,0,0,0,0,-101,0"/>` + `</Object>`,
		"City 不是整数":       head + `<Property ID="6" Add="0,0,0,0,0,0,0"/><City Info="10,abc"/>` + `</Object>`,
		"Clone 越界":        head + `<Property ID="6" Add="0,0,0,0,0,0,0"/><Clone Place="7"/>` + `</Object>`,
		"Clone 负数":        head + `<Property ID="6" Add="0,0,0,0,0,0,0"/><Clone Place="-1"/>` + `</Object>`,
		"City / Clone 不写": head + `<Property ID="6" Add="0,0,0,0,0,0,0"/>` + `</Object>`,
	}
	for name, text := range cases {
		table, err := parseTable([]byte(text))
		if name == "City / Clone 不写" {
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if table.ClonePlace != PlaceDong || !table.CityInfo[15] {
				t.Fatalf("%s: 应取缺省（禁地＝洞、城镇类 10–18）", name)
			}
			if table.SpeedAdd(1, 5) != 5 || table.SpeedAdd(3, 1) != 5 || table.SpeedAdd(5, 2) != 5 || table.SpeedAdd(6, 1) != 0 {
				t.Fatalf("%s: 六行读错: %+v", name, table.Add)
			}
			continue
		}
		if err == nil {
			t.Fatalf("%s: 应报错，得到 %+v", name, table)
		}
	}
	// 另一套刻度（客户端表的 3 / 5 / 0）也能装：换刻度只改表。
	other, err := parseTable([]byte(`<Object>` +
		`<Property ID="1" Name="山" Add="3,3,3,3,5,0,0"/>` +
		`<Property ID="2" Name="水" Add="0,3,3,0,0,5,0"/>` +
		`<Property ID="3" Name="洞" Add="5,0,5,0,3,3,3"/>` +
		`<Property ID="4" Name="林" Add="3,0,0,3,0,0,5"/>` +
		`<Property ID="5" Name="雪" Add="0,5,0,5,3,3,3"/>` +
		`<Property ID="6" Name="市" Add="0,0,0,0,0,0,0"/>` +
		`<City Info="14,16"/><Clone Place="0"/></Object>`))
	if err != nil {
		t.Fatalf("客户端刻度: %v", err)
	}
	if other.SpeedAdd(PlaceShui, 6) != 5 || other.SpeedAdd(PlaceShi, 1) != 0 || other.ClonePlace != 0 ||
		len(other.CityInfo) != 2 || !other.CityInfo[16] || other.CityInfo[10] {
		t.Fatalf("客户端刻度读错: %+v", other)
	}
}

// TestDefaultTable 表缺席：全 0、城镇类 10–18、禁地＝洞；nil 表一律 0。
func TestDefaultTable(t *testing.T) {
	table := DefaultTable()
	for place := int32(1); place <= 6; place++ {
		for wuxing := int32(1); wuxing <= 7; wuxing++ {
			if table.SpeedAdd(place, wuxing) != 0 {
				t.Fatalf("缺省表 (%d, %d) 应为 0", place, wuxing)
			}
		}
	}
	if table.ClonePlace != PlaceDong || len(table.CityInfo) != 9 || table.Name(PlaceShi) != "市" || table.Name(0) != "" {
		t.Fatalf("缺省表: %+v", table)
	}
	var nilTable *Table
	if nilTable.SpeedAdd(PlaceShan, 5) != 0 || nilTable.Name(PlaceShan) != "" {
		t.Fatal("nil 表应一律 0 / 空名")
	}
}

// TestLoadDefault 数据根下有表读表（候选里首个有表的根胜出）、没表回缺省、坏表回缺省并留错。
func TestLoadDefault(t *testing.T) {
	Reset()
	t.Cleanup(Reset)
	root := t.TempDir()
	t.Setenv("NINEYIN_DATA_ROOT", root)
	// 环境变量指的数据根里没表：这一步的缺省口径（禁地＝洞、城镇类 10–18）与后面会不会接到
	// 仓内散文件无关——仓里若铺着 testdata/ini/Faculty/PlaceSpeedAdd.xml，候选根会接上它。
	if table := LoadDefault(); table.ClonePlace != PlaceDong || !table.CityInfo[14] || table.CityInfo[2] {
		t.Fatalf("没表时的缺省口径不对: %+v", table)
	}
	if err := LoadDefaultError(); err != nil {
		t.Fatalf("没表不该留错: %v", err)
	}
	// 数据根里放一份带记号的表（山 × 太极＝1、水 × 阴柔＝7）：它排在候选首位，应压过仓内散文件。
	dir := filepath.Join(root, "ini", Dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	const marked = `<Object>` +
		`<Property ID="1" Name="山" Add="1,1,1,1,1,1,1"/>` +
		`<Property ID="2" Name="水" Add="0,0,0,0,0,7,0"/>` +
		`<Property ID="3" Name="洞" Add="0,0,0,0,0,0,0"/>` +
		`<Property ID="4" Name="林" Add="0,0,0,0,0,0,0"/>` +
		`<Property ID="5" Name="雪" Add="0,0,0,0,0,0,0"/>` +
		`<Property ID="6" Name="市" Add="0,0,0,0,0,0,0"/>` +
		`<City Info="14"/><Clone Place="3"/></Object>`
	if err := os.WriteFile(filepath.Join(dir, File), []byte(marked), 0o644); err != nil {
		t.Fatal(err)
	}
	Reset()
	table := LoadDefault()
	if table.SpeedAdd(PlaceShui, 6) != 7 || table.SpeedAdd(PlaceShan, 5) != 1 || table.SpeedAdd(PlaceShan, 1) != 1 ||
		table.SpeedAdd(PlaceDong, 1) != 0 || len(table.CityInfo) != 1 || !table.CityInfo[14] {
		t.Fatalf("应读数据根里那份带记号的表: 水×阴柔=%d 山×太极=%d 山×刚=%d 洞×刚=%d city=%v",
			table.SpeedAdd(PlaceShui, 6), table.SpeedAdd(PlaceShan, 5), table.SpeedAdd(PlaceShan, 1), table.SpeedAdd(PlaceDong, 1), table.CityInfo)
	}
	if err := LoadDefaultError(); err != nil {
		t.Fatalf("好表不该留错: %v", err)
	}
	// 再调一次走缓存（同一结果）。
	if again := LoadDefault(); again != table {
		t.Fatal("进程级缓存应返回同一张表")
	}
	if err := os.WriteFile(filepath.Join(dir, File), []byte("<Object><Property ID=\"1\" Add=\"1\"/></Object>"), 0o644); err != nil {
		t.Fatal(err)
	}
	Reset()
	if table := LoadDefault(); table.SpeedAdd(PlaceShui, 6) != 0 || table.SpeedAdd(PlaceShan, 5) != 0 || table.ClonePlace != PlaceDong {
		t.Fatalf("坏表应回缺省表: %+v", table)
	}
	if LoadDefaultError() == nil {
		t.Fatal("坏表应留错")
	}
}

// TestLoadMarkersBorn03 真数据根：烟雨庄 16 处标记（水 8 / 山 5 / 林 3），半径取模板 30。
func TestLoadMarkersBorn03(t *testing.T) {
	t.Setenv("NINEYIN_DATA_SOURCE", "")
	markers, err := LoadMarkers(repoPath("testdata"), "born03_yanyuzhuang")
	if err != nil {
		t.Skipf("摆放读不出来（数据根缺席）: %v", err)
	}
	byPlace := map[int32]int{}
	for _, m := range markers {
		byPlace[m.Place]++
		if m.Radius != 30 {
			t.Fatalf("%v 半径 = %v，要模板 SpringRange 30", m, m.Radius)
		}
		if m.X == 0 && m.Y == 0 && m.Z == 0 {
			t.Fatalf("标记坐标缺席: %+v", m)
		}
	}
	if len(markers) != 16 || byPlace[PlaceShui] != 8 || byPlace[PlaceShan] != 5 || byPlace[PlaceLin] != 3 || byPlace[PlaceDong] != 0 {
		t.Fatalf("烟雨庄标记 = %d %v，要 16（水 8 / 山 5 / 林 3）", len(markers), byPlace)
	}
	// 没有标记的场景回空。
	if empty, err := LoadMarkers(repoPath("testdata"), "clone003"); err != nil || len(empty) != 0 {
		t.Fatalf("clone003 标记 = %d（%v），要 0", len(empty), err)
	}
}

// TestResourceNames 摆放目录名 → 地图资源名；禁地识别。
func TestResourceNames(t *testing.T) {
	for dir, want := range map[string]string{
		"city02_suzhou": "city02", "Born03_Yanyuzhuang": "born03", "clone003": "clone003",
		"clone003_new": "clone003", "school06_emei": "school06", "": "", "x": "x",
	} {
		if got := ResourceOfDir(dir); got != want {
			t.Fatalf("ResourceOfDir(%q) = %q，要 %q", dir, got, want)
		}
	}
	for name, want := range map[string]bool{
		"clone003": true, "Clone003_Qy_Jlg": true, "clone003#7": true, "city02": false, "born03": false, "clonex": true, "adv011": false,
	} {
		if got := CloneResource(name); got != want {
			t.Fatalf("CloneResource(%q) = %v，要 %v", name, got, want)
		}
	}
	if ResolveTerrainDir("", "city02") != "" || ResolveTerrainDir(repoPath("testdata"), "") != "" {
		t.Fatal("空数据根 / 空资源名应回空")
	}
}

// quadAll 统一节点（四叉树压缩位图；节点首字节低 nibble＝类型，统一＝2，值在 0x10 位）：
// on＝全 1，否则全 0。
func quadAll(on bool) []byte {
	if on {
		return []byte{0x12}
	}
	return []byte{0x02}
}

// TestCityIn 城内判定的几何与位图查询（合成位图）：x → 列、z → 行，分区边界、地图边缘、
// 四叉分支只认其中的象限；nil 安全。
func TestCityIn(t *testing.T) {
	// 4×4 个分区、每区 4×4 格（格 1 米）、原点分区 (2, 2)：mapLeft = mapTop = −(2+0.5)×4 = −10。
	c, err := newCity(4, 4, 2, 2, 4, 1)
	if err != nil {
		t.Fatal(err)
	}
	// 分区 (行 1, 列 2)：left = 2×4−10 = −2，top = 1×4−10 = −6。
	c.zones[1*4+2] = []cityArea{{name: "area_t_cheng", bits: quadAll(true)}}
	for _, tc := range []struct {
		x, z float64
		want bool
	}{
		{-2, -6, true}, {1.999, -2.001, true}, {-0.5, -4, true}, // 分区内
		{2, -6, false}, {-2.001, -6, false}, {-2, -2, false}, // 出了分区（邻区没有区域）
		{-10, -6, false}, {-10.5, -4, false}, // 地图左缘 fx=0 / 左缘之外
		{6, 6, false}, {-100, -100, false}, // 全图之外
	} {
		if got := c.In(tc.x, tc.z); got != tc.want {
			t.Fatalf("In(%.3f, %.3f) = %v，要 %v", tc.x, tc.z, got, tc.want)
		}
	}
	if c.Zones() != 1 {
		t.Fatalf("Zones = %d", c.Zones())
	}
	// 分区 (0, 0)：left = top = −10；根节点是分支（首字节 0x10＝类型 0、子树尺寸宽度 1 字节，
	// 随后四个子树尺寸），四个子树按左上 / 右上 / 左下 / 右下——只有左上象限（x、z 都在
	// [−10, −8)）是 1。
	branch := []byte{0x10, 1, 1, 1, 1, 0x12, 0x02, 0x02, 0x02}
	c.zones[0] = []cityArea{{name: "area_t_gate", bits: branch}}
	if !c.In(-9.5, -9.5) {
		t.Fatal("左上象限应算城内")
	}
	for _, p := range [][2]float64{{-7.5, -9.5}, {-9.5, -7.5}, {-7.5, -7.5}} {
		if c.In(p[0], p[1]) {
			t.Fatalf("(%v, %v) 在其余象限，不该算城内", p[0], p[1])
		}
	}
	// 同一分区两个区域：落进任何一个都算（第一个全 0、第二个只有左上象限）。
	c.zones[1*4+2] = []cityArea{{name: "area_t_other", bits: quadAll(false)}, {name: "area_t_sub", bits: branch}}
	if !c.In(-1.9, -5.9) { // 分区 (1, 2) 的左上象限
		t.Fatal("两个区域：第二个命中就该算城内")
	}
	if c.In(0.5, -5.5) { // 分区 (1, 2) 的右上象限（x ∈ [0, 2)）：两个区域都不是 1
		t.Fatal("两个区域都不命中，不该算城内")
	}
	var nilCity *City
	if nilCity.In(0, 0) || nilCity.Zones() != 0 {
		t.Fatal("nil City 应一律 false / 0")
	}
	if _, err := newCity(0, 4, 2, 2, 4, 1); err == nil {
		t.Fatal("不合法的分区几何应报错")
	}
	if city, err := LoadCity(repoPath("testdata"), "city02", nil); err != nil || city != nil {
		t.Fatalf("cityInfo 空应回 (nil, nil)，得 %v / %v", city, err)
	}
}

// TestLoadCityNoTerrain 没有地块目录的资源回 (nil, nil)。
func TestLoadCityNoTerrain(t *testing.T) {
	root := t.TempDir()
	city, err := LoadCity(root, "nosuchscene", map[int]bool{14: true})
	if err != nil || city != nil {
		t.Fatalf("没有地块目录应回 (nil, nil)，得 %v / %v", city, err)
	}
}

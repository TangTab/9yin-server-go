// Package placedata 风水宝地（内修地点加成）的数据面。
//
// 三样东西，规则与官服帧证据见 docs/combat/风水宝地系统模型设计书.md：
//
//	加成表    数据根 ini/Faculty/PlaceSpeedAdd.xml（手维护）：宝地位号 × 武学五行 → 加成百分点；
//	          另记「城镇类」区域号（判「市」用）与禁地缺省位号
//	宝地标记  场景摆放里的 Fsbd_* 行（客户端 5 个 EventNpc 模板：山 1 / 水 2 / 洞 3 / 林 4 / 雪 5），
//	          圆心＝摆放坐标、半径＝模板 SpringRange（30 米）；npcfeed 把它们闸在物化之外，
//	          但摆放行与模板行照常装载，这里直接取
//	城内判定  场景的命名区域位图（map/ter/<资源名>/zone_*.region|.area）里类型属「城镇类」
//	          （share/area/areascene.ini 的 info → areainfo.ini）的那些，点落在其中任何一个里就算城内
//
// 仓内那份加成表落的是需求表刻度（较适合 +10 / 最适合 +20 / 市 −8，用户 2026-12-15 裁决；哪些格算
// 最适合 / 较适合与客户端 share/faculty/placespeedadd.ini 逐格同形——客户端那张表是另一个刻度 3 / 5 / 0，
// 只管提示里的「（山）」后缀，速度数值以本表为准）。表缺席时全 0（不加成，但「市」与禁地照常判出来、
// 照常下发 CurPlaceList）。
package placedata

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
)

// Dir / File 加成表在数据根 ini 下的位置（手维护表，与受控三张表同一套做法：仓内散文件、
// deploy.bat 铺到部署根）。
const (
	Dir  = "Faculty"
	File = "PlaceSpeedAdd.xml"
)

// 宝地位号（客户端 placespeedadd.ini 的节号、文案 ui_faculty_place_N）。
const (
	PlaceNone   int32 = 0
	PlaceShan   int32 = 1 // 山
	PlaceShui   int32 = 2 // 水
	PlaceDong   int32 = 3 // 洞
	PlaceLin    int32 = 4 // 林
	PlaceXue    int32 = 5 // 雪
	PlaceShi    int32 = 6 // 市
	placeCount        = 6
	wuxingCount       = 7 // 刚 柔 阴 阳 太极 阴柔 阳刚（wuxuebaseinfo.ini nWuXing 同序）
)

// Table 加成表。
type Table struct {
	Add        [placeCount + 1][wuxingCount + 1]int32 // [位号][五行] 加成百分点；越界 / 缺格 0
	Names      [placeCount + 1]string                 // 位号中文名（GM / 面板读数用）
	CityInfo   map[int]bool                           // areainfo 里算「城镇类」的区域号
	ClonePlace int32                                  // 禁地场景的缺省位号（0＝不判）
}

// SpeedAdd 位号 place 的宝地里，五行 wuxing 的武学加成（百分点）。位号 0 / 6 以外的
// 空格、越界都回 0。
func (t *Table) SpeedAdd(place, wuxing int32) int32 {
	if t == nil || place < 0 || place > placeCount || wuxing < 1 || wuxing > wuxingCount {
		return 0
	}
	return t.Add[place][wuxing]
}

// Name 位号中文名（0＝空串）。
func (t *Table) Name(place int32) string {
	if t == nil || place < 0 || place > placeCount {
		return ""
	}
	return t.Names[place]
}

// DefaultTable 表缺席时的表：不加成；城镇类取 areainfo.ini 的 10–18（鸡鸣驿 / 恶人谷 / 烟雨庄 /
// 千灯镇 / 燕京 / 苏州 / 金陵 / 洛阳 / 成都——苏州、洛阳的场景区域号沿用 14 / 16，整段一起收）；
// 禁地算「洞」（用户裁决）。
func DefaultTable() *Table {
	t := &Table{CityInfo: map[int]bool{}, ClonePlace: PlaceDong}
	for id, name := range []string{"", "山", "水", "洞", "林", "雪", "市"} {
		t.Names[id] = name
	}
	for id := 10; id <= 18; id++ {
		t.CityInfo[id] = true
	}
	return t
}

// tablePath 加成表在数据根下的路径：ini/Faculty/PlaceSpeedAdd.xml。
func tablePath(root string) string {
	return filepath.Join(root, "ini", Dir, File)
}

// LoadTable 装载一个数据根的加成表（文件在但坏了才报错）。
func LoadTable(root string) (*Table, error) {
	raw, err := res.ReadFile(tablePath(root))
	if err != nil {
		return nil, err
	}
	return parseTable(raw)
}

var cache struct {
	mu    sync.Mutex
	tried string
	table *Table
	err   error // 跳过的坏表（启动 trace 用）
}

// LoadDefault 数据根候选里首个有着加成表的；都没有回 DefaultTable；表在但坏了也回
// DefaultTable（错误留在 LoadDefaultError）。进程级缓存。
func LoadDefault() *Table {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	roots := Roots()
	key := strings.Join(roots, "\x00")
	if key == cache.tried {
		return cache.table
	}
	cache.tried, cache.table, cache.err = key, nil, nil
	for _, root := range roots {
		if _, err := res.Stat(tablePath(root)); err != nil {
			continue
		}
		table, err := LoadTable(root)
		if err != nil {
			cache.err = err
			break
		}
		cache.table = table
		return table
	}
	cache.table = DefaultTable()
	return cache.table
}

// LoadDefaultError LoadDefault 有没有跳过一份坏表（nil＝没有；调用前先调过 LoadDefault）。
func LoadDefaultError() error {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	return cache.err
}

// Reset 清进程级缓存（测试缝：换数据根 / 环境变量后强制重读）。
func Reset() {
	cache.mu.Lock()
	cache.tried, cache.table, cache.err = "", nil, nil
	cache.mu.Unlock()
}

// Roots 数据根候选（一律绝对路径——res 读不了带「..」的相对路径）：npcfeed.ResolveRoot
// （NINEYIN_DATA_ROOT / 部署 Res / 仓内 testdata）之后再补仓内相对候选。
func Roots() []string {
	var out []string
	if root := npcfeed.ResolveRoot(); root != "" {
		out = append(out, root)
	}
	for _, rel := range []string{"testdata", "../testdata", "../../testdata"} {
		if abs, err := filepath.Abs(rel); err == nil {
			out = append(out, abs)
		}
	}
	return out
}

// parseTable 加成表 XML：
//
//	<Property ID="1" Name="山" Add="3,3,3,3,5,0,0"/>   一行一个位号；Add 七格＝刚 柔 阴 阳 太极 阴柔 阳刚
//	<City Info="10,11,…"/>                            areainfo 里算城镇类的区域号
//	<Clone Place="3"/>                                禁地缺省位号
func parseTable(raw []byte) (*Table, error) {
	t := DefaultTable()
	for id := 1; id <= placeCount; id++ {
		t.Add[id] = [wuxingCount + 1]int32{}
	}
	decoder := xml.NewDecoder(bytes.NewReader(raw))
	seen := map[int32]bool{}
	for {
		tok, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", File, err)
		}
		start, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		attr := func(name string) (string, bool) {
			for _, a := range start.Attr {
				if a.Name.Local == name {
					return strings.TrimSpace(a.Value), true
				}
			}
			return "", false
		}
		switch start.Name.Local {
		case "Property":
			idText, _ := attr("ID")
			id, err := strconv.Atoi(idText)
			if err != nil || id < 1 || id > placeCount {
				return nil, fmt.Errorf("%s: Property ID=%q 不是 1..%d", File, idText, placeCount)
			}
			addText, _ := attr("Add")
			cells := strings.Split(addText, ",")
			if len(cells) != wuxingCount {
				return nil, fmt.Errorf("%s: 位号 %d 的 Add=%q 要 %d 格", File, id, addText, wuxingCount)
			}
			var row [wuxingCount + 1]int32
			for i, cell := range cells {
				v, err := strconv.Atoi(strings.TrimSpace(cell))
				if err != nil || v < -100 || v > 1000 {
					return nil, fmt.Errorf("%s: 位号 %d 的 Add=%q 第 %d 格不是 -100..1000 的整数", File, id, addText, i+1)
				}
				row[i+1] = int32(v)
			}
			t.Add[id] = row
			if name, ok := attr("Name"); ok && name != "" {
				t.Names[id] = name
			}
			seen[int32(id)] = true
		case "City":
			infoText, _ := attr("Info")
			cityInfo := map[int]bool{}
			for _, cell := range strings.Split(infoText, ",") {
				v, err := strconv.Atoi(strings.TrimSpace(cell))
				if err != nil {
					return nil, fmt.Errorf("%s: City Info=%q 有不是整数的格", File, infoText)
				}
				cityInfo[v] = true
			}
			t.CityInfo = cityInfo
		case "Clone":
			placeText, _ := attr("Place")
			v, err := strconv.Atoi(placeText)
			if err != nil || v < 0 || v > placeCount {
				return nil, fmt.Errorf("%s: Clone Place=%q 不是 0..%d", File, placeText, placeCount)
			}
			t.ClonePlace = int32(v)
		}
	}
	if len(seen) != placeCount {
		return nil, fmt.Errorf("%s: 要 %d 行 Property（位号 1..%d 各一行），实到 %d 行", File, placeCount, placeCount, len(seen))
	}
	return t, nil
}

// ---- 宝地标记 ----

// Marker 一处宝地标记：圆心＝摆放坐标，半径＝模板 SpringRange，Place＝位号。
type Marker struct {
	X, Y, Z float64
	Radius  float64
	Place   int32
}

// markerPlaces 摆放 / 模板 ID → 位号（客户端 eventnpc.txt 的五个 Fsbd_* 模板，键小写）。
var markerPlaces = map[string]int32{
	"fsbd_shan_01": PlaceShan,
	"fsbd_shui_01": PlaceShui,
	"fsbd_dong_01": PlaceDong,
	"fsbd_lin_01":  PlaceLin,
	"fsbd_xue_01":  PlaceXue,
}

// defaultMarkerRadius 模板行没给 SpringRange 时的半径（五个标记模板表值都是 30）。
const defaultMarkerRadius = 30.0

// LoadMarkers 一个场景摆放目录里的宝地标记（npcfeed.LoadPlacements 的 Fsbd_* 行 × 模板
// SpringRange）。摆放读不出来报错；场景没有标记回空。
func LoadMarkers(root, sceneDir string) ([]Marker, error) {
	placements, err := npcfeed.LoadPlacements(root, sceneDir)
	if err != nil {
		return nil, err
	}
	templates, _, err := npcfeed.LoadStore(root)
	if err != nil {
		templates = nil
	}
	var out []Marker
	for _, p := range placements {
		place, ok := markerPlaces[strings.ToLower(p.ID)]
		if !ok {
			continue
		}
		radius := defaultMarkerRadius
		if row, ok := templates[p.ID]; ok {
			if v, err := strconv.ParseFloat(strings.TrimSpace(row.Attrs["SpringRange"]), 64); err == nil && v > 0 {
				radius = v
			}
		}
		out = append(out, Marker{X: p.X, Y: p.Y, Z: p.Z, Radius: radius, Place: place})
	}
	return out, nil
}

// CloneResource 场景资源名是不是禁地（目录名前缀 clone，如 clone003 / clone003_new）。
// 传入的是摆放目录名或资源名都行。
func CloneResource(name string) bool {
	resource, _, _ := strings.Cut(strings.ToLower(name), "_")
	return strings.HasPrefix(resource, "clone")
}

// ResourceOfDir 摆放目录名 → 地图资源名（目录名首个下划线之前：city02_suzhou → city02；
// 不带下划线的目录名原样）。地块目录 map/ter 下按资源名分目录。
func ResourceOfDir(dir string) string {
	resource, _, _ := strings.Cut(strings.ToLower(dir), "_")
	return strings.ToLower(resource)
}

// sceneDirExists 地块目录在不在（terrain.ini 在才算）。res.Stat 对数据根内的路径走资源仓。
func sceneDirExists(dir string) bool {
	st, err := res.Stat(filepath.Join(dir, "terrain.ini"))
	return err == nil && !st.IsDir()
}

// ResolveTerrainDir 地块目录：数据根下 map/ter/<资源名>（现部署布局）优先，其次
// map/<资源名>（官服布局）；都没有回空串。
func ResolveTerrainDir(root, resource string) string {
	if root == "" || resource == "" {
		return ""
	}
	for _, rel := range []string{filepath.Join("map", "ter", resource), filepath.Join("map", resource)} {
		dir := filepath.Join(root, rel)
		if sceneDirExists(dir) {
			return dir
		}
	}
	return ""
}

// IsNotExist 路径不在（资源仓与散文件两种来源的 NotFound 归一）。
func IsNotExist(err error) bool { return errors.Is(err, os.ErrNotExist) }

package placedata

// city.go 城内判定（「市」）：用户裁决「通过区域判断，只要在城市内就算，城外算一般」。
//
// 客户端的命名区域按分区存在地块目录 map/ter/<资源名>/zone_<行>_<列>.region|.area 里（同为
// ARE0 块：一组「名字＋四叉树压缩位图」），区域名到 share/area/areascene.ini 查 info 号、再到
// areainfo.ini 查类型。城镇类（info 10–18：四大新手镇＋五大城市）的区域＝城内。苏州城里
// 「苏州城 / 城南码头 / 护城河…」是城镇类，「寒山寺 / 虎丘 / 太湖…」是郊外类（info 2）。
//
// 逐个命名区域查位图（不是只看 .area 的类型栅格）：城里的复活点 / 擂台这类小区域在类型
// 栅格里会盖掉底下的城市区域，逐个查位图就还是城内。
//
// 几何与查询照 fscollide（CSceneCollide3D）：x → 列、z → 行；
//
//	mapLeft = -(OriginCol+0.5)·zoneWorld   mapTop = -(OriginRow+0.5)·zoneWorld
//	zoneWorld = ZoneScale·UnitSize          区域格边长 = UnitSize（每区 ZoneScale × ZoneScale 格）

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/fscollide"
	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

// City 一个场景的城内判定：城镇类命名区域的位图，按分区分组。
type City struct {
	scale                         int // 每区分区边长（格）
	zoneRows, zoneCols            int
	unit, zoneWorld, invUnit      float64
	invZoneWorld, mapLeft, mapTop float64
	zones                         map[int][]cityArea // 分区下标（行×zoneCols＋列）→ 城镇类命名区域
}

// cityArea 一个城镇类命名区域的压缩位图（fscollide.QuadGetBit 的入参形）。
type cityArea struct {
	name string
	bits []byte
}

// LoadCity 装载一个场景的城内判定。cityInfo 空、地块目录缺席、场景里没有城镇类区域都回
// (nil, nil)——这个场景不判「市」；areascene.ini 读不出来报错。
func LoadCity(root, resource string, cityInfo map[int]bool) (*City, error) {
	if len(cityInfo) == 0 {
		return nil, nil
	}
	dir := ResolveTerrainDir(root, resource)
	if dir == "" {
		return nil, nil
	}
	c, err := loadGeometry(dir)
	if err != nil {
		return nil, err
	}
	info, err := loadAreaSceneInfo(root)
	if err != nil {
		return nil, err
	}
	c.zones = map[int][]cityArea{}
	for _, file := range terrainRegionFiles(dir, c.zoneRows, c.zoneCols) {
		regions, err := fscollide.LoadTerrainRegion(filepath.Join(dir, file.name), c.scale, false)
		if err != nil {
			continue // 坏文件跳过：少几块区域只是那一块判不成城内
		}
		for i := range regions.Area {
			name := strings.TrimRight(regions.Area[i].Name, "\x00")
			if len(regions.Area[i].Bits) == 0 || !cityInfo[info[strings.ToLower(name)]] {
				continue
			}
			if hasArea(c.zones[file.index], name) {
				continue
			}
			c.zones[file.index] = append(c.zones[file.index], cityArea{name: name, bits: regions.Area[i].Bits})
		}
	}
	if len(c.zones) == 0 {
		return nil, nil
	}
	return c, nil
}

// terrainZoneFile 一个分区区域文件（名＋分区下标）。
type terrainZoneFile struct {
	name  string
	index int
}

var zoneFileName = regexp.MustCompile(`^zone_(\d+)_(\d+)\.(region|area)$`)

// terrainRegionFiles 场景地块目录里的 zone_<行>_<列>.region|.area：先列目录（一次）；
// 列不出来（没权限一类）退回逐分区探测。
func terrainRegionFiles(dir string, zoneRows, zoneCols int) []terrainZoneFile {
	var out []terrainZoneFile
	if entries, err := res.ReadDir(dir); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			m := zoneFileName.FindStringSubmatch(strings.ToLower(e.Name()))
			if m == nil {
				continue
			}
			row, _ := strconv.Atoi(m[1])
			col, _ := strconv.Atoi(m[2])
			if row < zoneRows && col < zoneCols {
				out = append(out, terrainZoneFile{e.Name(), row*zoneCols + col})
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	for row := 0; row < zoneRows; row++ {
		for col := 0; col < zoneCols; col++ {
			for _, ext := range []string{"region", "area"} {
				name := fmt.Sprintf("zone_%d_%d.%s", row, col, ext)
				if st, err := res.Stat(filepath.Join(dir, name)); err == nil && !st.IsDir() {
					out = append(out, terrainZoneFile{name, row*zoneCols + col})
				}
			}
		}
	}
	return out
}

func hasArea(areas []cityArea, name string) bool {
	for i := range areas {
		if areas[i].name == name {
			return true
		}
	}
	return false
}

// loadGeometry terrain.ini [system] 的分区几何（fscollide LoadScene3D 同款缺省与换算）。
func loadGeometry(dir string) (*City, error) {
	raw, err := res.ReadFile(filepath.Join(dir, "terrain.ini"))
	if err != nil {
		return nil, fmt.Errorf("placedata: 读 terrain.ini 失败: %w", err)
	}
	values := map[string]string{}
	if err := fskit.ParseItems(raw, func(section, key, value string) error {
		if strings.EqualFold(section, "system") {
			values[key] = strings.TrimSpace(value)
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("placedata: terrain.ini: %w", err)
	}
	geti := func(k string, def int) int {
		if v, ok := values[k]; ok {
			if n, err := strconv.Atoi(v); err == nil {
				return n
			}
		}
		return def
	}
	getf := func(k string, def float64) float64 {
		if v, ok := values[k]; ok {
			if f, err := strconv.ParseFloat(v, 64); err == nil {
				return f
			}
		}
		return def
	}
	return newCity(geti("ZoneRows", 100), geti("ZoneCols", 100), geti("OriginRow", 50), geti("OriginCol", 50),
		geti("ZoneScale", 256), getf("UnitSize", 1))
}

// newCity 按分区几何建一个空的城内判定（装载与测试共用）。
func newCity(zoneRows, zoneCols, originRow, originCol, scale int, unit float64) (*City, error) {
	if zoneRows <= 0 || zoneRows > 0x100 || zoneCols <= 0 || zoneCols > 0x100 ||
		originRow >= zoneRows || originCol >= zoneCols || scale <= 0 || scale > 0x400 || unit <= 0 {
		return nil, fmt.Errorf("placedata: terrain.ini 分区几何不合法 rows=%d cols=%d origin=%d/%d scale=%d unit=%v",
			zoneRows, zoneCols, originRow, originCol, scale, unit)
	}
	c := &City{scale: scale, zoneRows: zoneRows, zoneCols: zoneCols, unit: unit}
	c.zoneWorld = float64(scale) * unit
	c.invUnit = 1 / unit
	c.invZoneWorld = 1 / c.zoneWorld
	c.mapLeft = -(float64(originCol) + 0.5) * c.zoneWorld
	c.mapTop = -(float64(originRow) + 0.5) * c.zoneWorld
	c.zones = map[int][]cityArea{}
	return c, nil
}

// loadAreaSceneInfo share/area/areascene.ini：区域名（小写）→ info 号。没写 info 的节不收。
func loadAreaSceneInfo(root string) (map[string]int, error) {
	raw, err := res.ReadFile(filepath.Join(root, "share", "area", "areascene.ini"))
	if err != nil {
		return nil, fmt.Errorf("placedata: 读 areascene.ini 失败: %w", err)
	}
	info := map[string]int{}
	section := ""
	if err := fskit.ParseItems(raw, func(sec, key, value string) error {
		if sec != "" {
			section = sec
		}
		if key == "info" {
			if n, err := strconv.Atoi(strings.TrimSpace(value)); err == nil {
				info[strings.ToLower(section)] = n
			}
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("placedata: areascene.ini: %w", err)
	}
	return info, nil
}

// Zones 有城镇类区域的分区数（GM 读数用）。
func (c *City) Zones() int {
	if c == nil {
		return 0
	}
	return len(c.zones)
}

// In 点 (x, z) 是否落在某个城镇类命名区域里（只看平面；nil 安全）。
func (c *City) In(x, z float64) bool {
	if c == nil {
		return false
	}
	fx := (x - c.mapLeft) * c.invZoneWorld
	fz := (z - c.mapTop) * c.invZoneWorld
	if fx <= 0 || fz <= 0 {
		return false
	}
	col, row := int(fx), int(fz)
	if row >= c.zoneRows || col >= c.zoneCols {
		return false
	}
	areas := c.zones[row*c.zoneCols+col]
	if len(areas) == 0 {
		return false
	}
	left := float64(col)*c.zoneWorld + c.mapLeft
	top := float64(row)*c.zoneWorld + c.mapTop
	ccol := int((x - left) * c.invUnit)
	crow := int((z - top) * c.invUnit)
	if crow < 0 || ccol < 0 || crow >= c.scale || ccol >= c.scale {
		return false
	}
	for i := range areas {
		if on, err := fscollide.QuadGetBit(c.scale, crow, ccol, areas[i].bits); err == nil && on {
			return true
		}
	}
	return false
}

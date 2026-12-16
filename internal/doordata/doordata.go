// Package doordata 门传送路线表（客户端 share/rule/door_data.ini 提取，
// tools/gen_door_routes 生成 door_routes.xml 后 go:embed——服务端零运行
// 时客户端依赖）。
//
// 两段数据：
//
//	路线（<Scene>/<Route>）  传送包节 → 源场景（SceneName=resource 短名）
//	                         触发圆（MoveTargetX/Y/Z + 半径，SpringRange 缺省
//	                         口径 8）+ 目的地（TargetScene 全路径 +
//	                         TargetX/Y/Z/Orient）。走近判定基线；只收带
//	                         SceneName 的节。
//	传送包索引（<Package>）  全部带 TargetScene 的节：包号 → MoveTarget +
//	                         目的地。场景里实际摆放的 Door NPC 按包号联查
//		（fssoloworld/portals.go），覆盖 SceneName 为空的节。
package doordata

import (
	_ "embed"
	"encoding/xml"
	"strings"
)

//go:embed door_routes.xml
var doorRoutesXML []byte

// Package 一个传送包（door_data.ini 的一个节）：触发点与目的地。
type Package struct {
	ID           string  `xml:"id,attr"`
	TriggerX     float64 `xml:"triggerX,attr"`
	TriggerY     float64 `xml:"triggerY,attr"`
	TriggerZ     float64 `xml:"triggerZ,attr"`
	TargetConfig string  `xml:"targetConfig,attr"`
	TargetX      float64 `xml:"targetX,attr"`
	TargetY      float64 `xml:"targetY,attr"`
	TargetZ      float64 `xml:"targetZ,attr"`
	TargetOrient float64 `xml:"targetOrient,attr"`
}

// HasTrigger 包配了 MoveTarget（非全零）。全零的包没有过门点，走近圆的
// 圆心取门 NPC 自己的摆放坐标。
func (p Package) HasTrigger() bool {
	return p.TriggerX != 0 || p.TriggerY != 0 || p.TriggerZ != 0
}

// Route 一条传送路线（传送包 + 源场景内的触发圆半径）。
type Route struct {
	Package
	Radius float64 `xml:"radius,attr"`
}

type sceneRoutesXML struct {
	Name  string  `xml:"name,attr"`
	Route []Route `xml:"Route"`
}

type doorRoutesDocXML struct {
	XMLName xml.Name         `xml:"DoorRoutes"`
	Scene   []sceneRoutesXML `xml:"Scene"`
	Package []Package        `xml:"Package"`
}

// routesByScene / packagesByID 装载缓存（进程单次）。
var routesByScene, packagesByID = func() (map[string][]Route, map[string]Package) {
	var doc doorRoutesDocXML
	if err := xml.Unmarshal(doorRoutesXML, &doc); err != nil {
		panic("doordata: door_routes.xml parse: " + err.Error())
	}
	// door_routes.xml 的 targetConfig 由 gen_door_routes 以 %q 写出、
	// 反斜杠成对（ini\\scene\\x）。还原成客户端 door_data.ini / gm
	// scene 的单反斜杠写法——切图 0x0B 的 ConfigID 原样下发。
	singleSlashes := func(config string) string {
		return strings.ReplaceAll(config, `\\`, `\`)
	}
	routes := make(map[string][]Route, len(doc.Scene))
	for _, scene := range doc.Scene {
		for _, r := range scene.Route {
			r.TargetConfig = singleSlashes(r.TargetConfig)
			routes[scene.Name] = append(routes[scene.Name], r)
		}
	}
	packages := make(map[string]Package, len(doc.Package))
	for _, p := range doc.Package {
		p.TargetConfig = singleSlashes(p.TargetConfig)
		packages[p.ID] = p
	}
	return routes, packages
}()

// PackageOf 传送包号 → 传送包（door_data.ini 节号；无此包或无目的地
// false）。
func PackageOf(id string) (Package, bool) {
	p, ok := packagesByID[id]
	return p, ok
}

// PackageCount 传送包索引条数（诊断/测试面）。
func PackageCount() int { return len(packagesByID) }

// RoutesForScene 源场景（resource 短名，如 city01）的全部路线（大小写
// 不敏感；无路线 nil）。
func RoutesForScene(resource string) []Route {
	resource = strings.TrimSpace(resource)
	for key, routes := range routesByScene {
		if strings.EqualFold(key, resource) {
			return routes
		}
	}
	return nil
}

// SceneCount 已装载源场景数（诊断/测试面）。
func SceneCount() int { return len(routesByScene) }

// RouteCount 路线总数。
func RouteCount() int {
	n := 0
	for _, routes := range routesByScene {
		n += len(routes)
	}
	return n
}

// ResourceOfConfig 场景配置路径 → resource 短名（2433 resourceForDoorScene
// 规则：city/school/born/scene 前缀截到首个 '_'，city02_SuZhou→city02；
// 其余（clone/adv 副本图）保持基名全形）。
func ResourceOfConfig(config string) string {
	seg := config
	if i := strings.LastIndexAny(seg, `\/`); i >= 0 {
		seg = seg[i+1:]
	}
	if i := strings.IndexByte(seg, '_'); i > 0 {
		head := seg[:i] // city02 / school10 / adv156 …
		for _, prefix := range []string{"city", "school", "born", "scene"} {
			if len(head) > len(prefix) && strings.EqualFold(head[:len(prefix)], prefix) {
				return head
			}
		}
	}
	return seg
}

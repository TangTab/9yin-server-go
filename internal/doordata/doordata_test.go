package doordata

// 门传送路线表装载单测：内嵌 door_routes.xml 的路径形态与规模锚点。

import (
	"strings"
	"testing"
)

// TestRouteTargetConfigSingleSlashes 路线目标路径 = 单反斜杠。源 XML 由
// gen_door_routes 以 %q 写出（反斜杠成对），装载时还原——切图 0x0B 的
// ConfigID 原样下发，形态须与 gm scene（ini\scene\born03_YanYuZhuang）及
// 客户端 door_data.ini 的 TargetScene 一致。
func TestRouteTargetConfigSingleSlashes(t *testing.T) {
	checked, id4 := 0, ""
	for scene, routes := range routesByScene {
		for _, r := range routes {
			checked++
			if strings.Contains(r.TargetConfig, `\\`) || !strings.HasPrefix(r.TargetConfig, `ini\scene\`) {
				t.Errorf("%s route %s targetConfig = %q", scene, r.ID, r.TargetConfig)
			}
			if r.ID == "4" {
				id4 = r.TargetConfig
			}
		}
	}
	if checked == 0 {
		t.Fatal("no routes loaded")
	}
	if id4 != `ini\scene\city02_SuZhou` {
		t.Fatalf("route 4 targetConfig = %q, want ini\\scene\\city02_SuZhou", id4)
	}
}

// TestRouteTableAnchors 规模锚点（door_data.ini 提取：113 条 / 44 场景）。
func TestRouteTableAnchors(t *testing.T) {
	if RouteCount() != 113 || SceneCount() != 44 {
		t.Fatalf("routes = %d scenes = %d, want 113 / 44", RouteCount(), SceneCount())
	}
}

// TestPackageIndex 传送包索引：带 TargetScene 的节全在——包括基线路线收不到
// 的两类（SceneName 为空、MoveTarget 全零）；与基线同包的数据逐字段一致；
// 目的地路径单反斜杠。
func TestPackageIndex(t *testing.T) {
	if PackageCount() != 446 {
		t.Fatalf("packages = %d, want 446", PackageCount())
	}
	// 恶人谷 → 昆仑派：SceneName 为空（基线丢弃）、MoveTarget 全零（触发圆
	// 取门 NPC 摆放坐标）。
	p, ok := PackageOf("2198")
	if !ok || p.TargetConfig != `ini\scene\school24_kunlun` || p.HasTrigger() {
		t.Fatalf("package 2198 = %+v ok=%v", p, ok)
	}
	if p.TargetX != 22.066 || p.TargetY != 13.686 || p.TargetZ != 147.366 || p.TargetOrient != -0.06 {
		t.Fatalf("package 2198 target = %+v", p)
	}
	// 烟雨庄 → 蓬莱岛：SceneName=born03 进了基线但 radius=0，索引里照有目的地。
	if p, ok := PackageOf("2075"); !ok || p.TargetConfig != `ini\scene\scene16` || p.HasTrigger() {
		t.Fatalf("package 2075 = %+v ok=%v", p, ok)
	}
	// 基线里的每条路线：索引同一包逐字段相同。
	checked := 0
	for scene, routes := range routesByScene {
		for _, r := range routes {
			p, ok := PackageOf(r.ID)
			if !ok {
				t.Errorf("%s route %s missing from package index", scene, r.ID)
				continue
			}
			if p != r.Package {
				t.Errorf("%s route %s ≠ package: %+v vs %+v", scene, r.ID, p, r.Package)
			}
			checked++
		}
	}
	if checked != RouteCount() {
		t.Fatalf("checked %d routes, want %d", checked, RouteCount())
	}
	// 金陵 ↔ 燕京来回包（落点落在回程门圆心的那一对）在索引里。
	for _, id := range []string{"30", "47"} {
		if _, ok := PackageOf(id); !ok {
			t.Errorf("package %s missing", id)
		}
	}
	if _, ok := PackageOf("no-such-package"); ok {
		t.Error("unknown package should miss")
	}
}

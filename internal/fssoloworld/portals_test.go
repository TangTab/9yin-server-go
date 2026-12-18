package fssoloworld

// 传送门单测：doordata 装载（入仓 XML）/resource 推导/传送包索引/圆判定
// 触发执行器/冷却/摆放的 Door NPC 路线/迟滞防弹跳。

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/doordata"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
)

func TestDoorDataLoaded(t *testing.T) {
	if doordata.SceneCount() == 0 || doordata.RouteCount() == 0 {
		t.Fatalf("door routes not loaded: scenes=%d routes=%d", doordata.SceneCount(), doordata.RouteCount())
	}
	// 出生场景应有可用路线（born03 烟雨庄——door_data 实测有就近门）。
	routes := doordata.RoutesForScene("born03")
	if len(routes) == 0 {
		t.Fatal("born03 has no door routes")
	}
	proximity := 0
	for _, r := range routes {
		if r.Radius > 0 {
			proximity++
		}
	}
	if proximity == 0 {
		t.Fatal("born03 has no proximity-capable routes")
	}
	if doordata.RoutesForScene("no-such-scene") != nil {
		t.Fatal("unknown scene should yield nil")
	}
}

func TestResourceOfConfig(t *testing.T) {
	cases := map[string]string{
		`ini\scene\city02_SuZhou`:      "city02",
		`ini\scene\born01_MoHeZhen`:    "born01",
		`ini\scene\school10_taohuadao`: "school10",
		`ini\scene\clone001`:           "clone001",       // 副本图全形
		`ini\scene\adv156_tianlun`:     "adv156_tianlun", // 江湖势力图全形
	}
	for config, want := range cases {
		if got := doordata.ResourceOfConfig(config); got != want {
			t.Fatalf("ResourceOfConfig(%q) = %q, want %q", config, got, want)
		}
	}
}

func TestCheckPortalTriggersTransfer(t *testing.T) {
	s, pl := newCustomTestServer(t)
	pinSceneBorn03(t, pl) // 路线取自 born03
	prevGap := sceneSwitchGap
	sceneSwitchGap = time.Millisecond
	t.Cleanup(func() { sceneSwitchGap = prevGap })

	// 数据驱动：取 born03 首条走近路线（radius>0），把玩家放到触发圆心。
	var route doordata.Route
	for _, r := range doordata.RoutesForScene("born03") {
		if r.Radius > 0 {
			route = r
			break
		}
	}
	if route.ID == "" {
		t.Fatal("born03 has no proximity route for test")
	}
	target := doordata.ResourceOfConfig(route.TargetConfig)
	sameScene := target == pl.roleState.Resource
	trigger := [4]float64{route.TriggerX, route.TriggerY, route.TriggerZ, 0}

	// 迟滞：零值未武装——站在圆里不触发；先在全部触发圆之外上报一次才武装。
	s.checkPortal(pl, trigger)
	if pl.portalArmed || pl.roleState.Resource != "born03" || s.sceneSwitchInFlight(pl) {
		t.Fatalf("unarmed portal fired: armed=%v resource=%s switching=%v",
			pl.portalArmed, pl.roleState.Resource, s.sceneSwitchInFlight(pl))
	}
	far := [4]float64{route.TriggerX + 500, route.TriggerY, route.TriggerZ + 500, 0}
	s.checkPortal(pl, far)
	if !pl.portalArmed {
		t.Fatal("portal not armed after a position outside every trigger circle")
	}

	s.checkPortal(pl, trigger)
	if sameScene {
		if pl.roleState.Position[0] != route.TargetX || pl.roleState.Position[2] != route.TargetZ {
			t.Fatalf("same-scene portal did not move player: %+v", pl.roleState.Position)
		}
	} else {
		if pl.roleState.Resource != target || !s.sceneSwitchInFlight(pl) {
			t.Fatalf("cross-scene portal not triggered: resource=%s switching=%v",
				pl.roleState.Resource, s.sceneSwitchInFlight(pl))
		}
		// 等切换 goroutine 收尾（gap=1ms），防状态泄漏到其他测试。
		deadline := time.Now().Add(2 * time.Second)
		for s.sceneSwitchInFlight(pl) && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
	}
	if pl.portalArmed {
		t.Fatal("portal must disarm after a transfer (hysteresis: leave the circles first)")
	}
}

// TestPlacedPortalRoutes 摆放的 Door NPC → 路线：圆心是门自己的摆放坐标
//（与门重叠即传，不看 MoveTarget）；半径取模板 SpringRange、封顶 doorOverlapRange
//（没配 / 离谱取 8）；关门（IsClose=1）与没有传送包的门不触发；非 Door 类不看。
func TestPlacedPortalRoutes(t *testing.T) {
	templates := map[string]npcfeed.TemplateRow{
		"DoorMoveTarget": {Script: "Door", Attrs: map[string]string{"DoorPackageID": "4", "SpringRange": "3", "IsClose": "0"}},
		"DoorNoMoveTarget": {Script: "door", Attrs: map[string]string{ // 类名不分大小写
			"DoorPackageID": " 2198 ", "SpringRange": "500", "IsClose": "0"}}, // SpringRange 离谱 → 8
		"DoorClosed":    {Script: "Door", Attrs: map[string]string{"DoorPackageID": "27", "SpringRange": "8", "IsClose": "1"}},
		"DoorNoPackage": {Script: "Door", Attrs: map[string]string{"DoorPackageID": "999999"}},
		"CloneDoor":     {Script: "CloneDoor", Attrs: map[string]string{"DoorPackageID": "1020"}},
		"CloneExit":     {Script: "Door", Attrs: map[string]string{"CloneDoorPackageID": "1021"}},
		"Common":        {Script: "CommonNpc", Attrs: map[string]string{"DoorPackageID": "4"}},
	}
	placements := []npcfeed.Placement{
		{ID: "Common", X: 900, Y: 1, Z: 900},
		{ID: "CloneDoor", X: 800, Y: 1, Z: 800},
		{ID: "CloneExit", X: 700, Y: 1, Z: 700},
		{ID: "DoorNoPackage", X: 600, Y: 1, Z: 600},
		{ID: "DoorClosed", X: 500, Y: 1, Z: 500},
		{ID: "Ghost", X: 400, Y: 1, Z: 400}, // 摆放了但模板缺席
		{ID: "DoorNoMoveTarget", X: 454.2, Y: 15.4, Z: 306.9},
		{ID: "DoorMoveTarget", X: 882.5, Y: 56.7, Z: 717.3},
	}
	routes, skipped := placedPortalRoutes(placements, templates)
	if len(routes) != 2 || skipped != 3 {
		t.Fatalf("routes=%+v skipped=%d, want 2 routes / 3 skipped", routes, skipped)
	}
	byID := map[string]portalRoute{}
	for _, r := range routes {
		byID[r.id] = r
	}
	withMove, withoutMove := byID["4"], byID["2198"]
	pkg4, _ := doordata.PackageOf("4")
	pkg2198, _ := doordata.PackageOf("2198")
	// 包 4（烟雨庄 → 苏州）：圆心 = 门自己的摆放坐标，不是门外 10 米的
	// MoveTarget；SpringRange 3 比 7 小，照模板。
	if withMove.id != "4" || withMove.target != pkg4 || withMove.radius != 3 ||
		withMove.triggerX != 882.5 || withMove.triggerY != 56.7 || withMove.triggerZ != 717.3 {
		t.Fatalf("placement route = %+v", withMove)
	}
	// 包 2198（恶人谷 → 昆仑派）：SpringRange 离谱取 8，封顶到 doorOverlapRange。
	if withoutMove.id != "2198" || withoutMove.target != pkg2198 || withoutMove.radius != doorOverlapRange ||
		withoutMove.triggerX != 454.2 || withoutMove.triggerY != 15.4 || withoutMove.triggerZ != 306.9 {
		t.Fatalf("placement route = %+v", withoutMove)
	}
	// 与门重叠即传：站在门模型处命中，出圆不命中。
	if !portalHit(882.5, 717.3, withMove.triggerX, withMove.triggerZ, withMove.radius) ||
		portalHit(882.5+withMove.radius+0.1, 717.3, withMove.triggerX, withMove.triggerZ, withMove.radius) {
		t.Fatal("door model must be inside its own circle")
	}
	if portalRadius("") != 8 || portalRadius("0") != 8 || portalRadius("-3") != 8 || portalRadius("100") != 100 || portalRadius(" 2 ") != 2 {
		t.Fatal("portalRadius fallbacks wrong")
	}
}

// TestPortalAtBaselineThenPlaced 圆判定取首个命中：基线在前（半径 0 的点击
// 专用路线不参与——那扇门的圆由摆放路线给），摆放路线在后。
func TestPortalAtBaselineThenPlaced(t *testing.T) {
	baseline := []doordata.Route{
		{Package: doordata.Package{ID: "2075", TargetConfig: `ini\scene\scene16`}, Radius: 0}, // MoveTarget 全零
		{Package: doordata.Package{ID: "4", TriggerX: 892.366, TriggerY: 55.34, TriggerZ: 718.45, TargetConfig: `ini\scene\city02_SuZhou`}, Radius: 8},
	}
	placed := []portalRoute{
		{id: "2075", triggerX: 792.75, triggerY: 2.468, triggerZ: 1824.25, radius: 8, target: doordata.Package{ID: "2075", TargetConfig: `ini\scene\scene16`}},
		{id: "4", triggerX: 892.366, triggerY: 55.34, triggerZ: 718.45, radius: 8, target: doordata.Package{ID: "4", TargetConfig: `ini\scene\city02_SuZhou`}},
	}
	if hit, ok := portalAt(baseline, placed, 0, 0); ok {
		t.Fatalf("world origin must not hit the radius-0 baseline route: %+v", hit)
	}
	if hit, ok := portalAt(baseline, placed, 892.366+8, 718.45); !ok || hit.id != "4" || hit.target.TargetConfig != `ini\scene\city02_SuZhou` {
		t.Fatalf("baseline hit = %+v ok=%v", hit, ok)
	}
	if hit, ok := portalAt(baseline, placed, 796, 1824.25); !ok || hit.id != "2075" {
		t.Fatalf("placed hit = %+v ok=%v", hit, ok)
	}
	if hit, ok := portalAt(baseline, placed, 796, 1832.26); ok { // 水平距 8.01
		t.Fatalf("outside the placed circle hit: %+v", hit)
	}
}

// seedPlacedPortals 把摆放路线种进玩家的场景目录（独占进程级目录缓存；键走
// playerSceneKey 同一解析）。
func seedPlacedPortals(t *testing.T, s *Server, pl *Player, placed []portalRoute) {
	t.Helper()
	resetNpcCatalog(t)
	key := strings.ToLower(s.playerSceneKey(pl, pl.roleState.Resource))
	npcCatalogMu.Lock()
	npcCatalogCache[key] = &npcCatalog{dir: key, portals: placed}
	npcCatalogMu.Unlock()
}

// sameScenePortal 同场景传送包：落点 (x, 2.468, z)。
func sameScenePortal(id string, x, z float64) doordata.Package {
	return doordata.Package{ID: id, TargetConfig: `ini\scene\born03_YanYuZhuang`, TargetX: x, TargetY: 2.468, TargetZ: z}
}

// TestCheckPortalCooldown 冷却：武装态下冷却窗内进圈不重复传送，窗口过了才
// 触发。落点就在同一个圆里的同场景门（gotodoor 族）靠迟滞不连触。
func TestCheckPortalCooldown(t *testing.T) {
	s, pl := newCustomTestServer(t)
	pinSceneBorn03(t, pl)
	// A：圆心 (100,100)，落点 (104,104) 仍在圆里。
	seedPlacedPortals(t, s, pl, []portalRoute{{id: "A", triggerX: 100, triggerZ: 100, radius: 8, target: sameScenePortal("A", 104, 104)}})
	at := func(x, z float64) [4]float64 { return [4]float64{x, 2.468, z, 0} }

	s.checkPortal(pl, at(400, 400)) // 圈外 → 武装
	before := pl.roleState.Position
	pl.portalCoolAt = time.Now().Add(time.Hour)
	s.checkPortal(pl, at(100, 100))
	if pl.roleState.Position != before || !pl.portalArmed {
		t.Fatalf("portal fired during cooldown: pos %+v → %+v armed=%v", before, pl.roleState.Position, pl.portalArmed)
	}
	pl.portalCoolAt = time.Time{}
	s.checkPortal(pl, at(100, 100))
	if pos := pl.roleState.Position; pos[0] != 104 || pos[2] != 104 {
		t.Fatalf("portal did not fire after the cooldown: %+v", pos)
	}
	// 落点还在 A 的圆里：冷却已清零也不连触（迟滞），走出圆才重新武装。
	s.checkPortal(pl, at(104, 104))
	if pos := pl.roleState.Position; pos[0] != 104 || pos[2] != 104 {
		t.Fatalf("same-scene endpoint inside its own circle re-fired: %+v", pos)
	}
}

// TestCheckPortalHysteresisNoBounce 迟滞防弹跳：A 门落点在 B 门的触发圆里
//（金陵 → 燕京包 47 的落点正是回程门包 30 的圆心）。落位后不触发，走出
// 全部触发圆才重新武装，再进 B 的圆才走 B。
func TestCheckPortalHysteresisNoBounce(t *testing.T) {
	s, pl := newCustomTestServer(t)
	pinSceneBorn03(t, pl)
	// A：圆心 (100,100) → 落 (200,200)；B：圆心 (200,200) → 落 (300,300)。
	seedPlacedPortals(t, s, pl, []portalRoute{
		{id: "A", triggerX: 100, triggerZ: 100, radius: 8, target: sameScenePortal("A", 200, 200)},
		{id: "B", triggerX: 200, triggerZ: 200, radius: 8, target: sameScenePortal("B", 300, 300)},
	})

	at := func(x, z float64) [4]float64 { return [4]float64{x, 2.468, z, 0} }
	// 走到 A 的圆心：触发，落到 (200,200)——B 的圆心。
	s.checkPortal(pl, at(0, 0))
	s.checkPortal(pl, at(100, 100))
	if pos := pl.roleState.Position; pos[0] != 200 || pos[2] != 200 {
		t.Fatalf("portal A did not land on (200,200): %+v", pos)
	}
	// 落位后冷却早已过期也不能被 B 送走（冷却清零，只靠迟滞）。
	pl.portalCoolAt = time.Time{}
	s.checkPortal(pl, at(200, 200))
	if pos := pl.roleState.Position; pos[0] != 200 || pos[2] != 200 {
		t.Fatalf("bounced back through portal B on landing: %+v", pos)
	}
	// 走出全部触发圆 → 武装（checkPortal 只做判定，位置由 absorbPlayerPosition
	// 收编——这里只看武装态）。
	s.checkPortal(pl, at(400, 400))
	if !pl.portalArmed {
		t.Fatal("portal not armed after a position outside every trigger circle")
	}
	// 再进 B 的圆：走 B。
	s.checkPortal(pl, at(200, 200))
	if pos := pl.roleState.Position; pos[0] != 300 || pos[2] != 300 {
		t.Fatalf("portal B did not fire after re-arming: %+v", pos)
	}
}

// TestClickDoorTransfers 点击门对象（op0x07）：站在门边点有传送包的门就传送、
// 不登记对话菜单；离门远了只回「我需要再靠近点」；关门只选中（不开菜单、
// 不传送）。门按摆放点种进场景目录——真机 2026-12-17：人就站在门模型处，
// 触发圆心在 10 米外，只有点击这条路能用。
func TestClickDoorTransfers(t *testing.T) {
	f := withCompanion(t)
	s, pl := f.s, f.pl
	pinSceneBorn03(t, pl)
	pl.npcScene = "born03"
	door := func(objectID uint32, attrs map[string]string) npcfeed.Spawn {
		return npcfeed.Spawn{ObjectID: objectID, OwnerID: objectID + 5, ConfigID: "DoorNpc00004",
			Script: "Door", X: 882.466, Y: 56.709, Z: 717.338, Template: attrs}
	}
	open := door(0x777, map[string]string{"DoorPackageID": "4", "IsClose": "0"})
	closed := door(0x888, map[string]string{"DoorPackageID": "4", "IsClose": "1"})
	resetNpcCatalog(t)
	npcCatalogMu.Lock()
	npcCatalogCache["born03"] = &npcCatalog{dir: "born03", spawns: []npcfeed.Spawn{open, closed}}
	npcCatalogMu.Unlock()
	at := func(dx float64) [4]float64 { // 离门 dx 米
		return [4]float64{float64(open.X) + dx, float64(open.Y), float64(open.Z), 0}
	}

	pl.roleState.Position = at(1)
	s.handleNPCObjectRequest(pl, npcObjectRequest{ObjectID: closed.ObjectID, OwnerID: closed.OwnerID})
	if pl.roleState.Resource != "born03" || s.sceneSwitchInFlight(pl) {
		t.Fatalf("closed door transferred: resource=%s switching=%v", pl.roleState.Resource, s.sceneSwitchInFlight(pl))
	}

	// 离门 30 米：不传、不开菜单，只回 m1[1,"8932"]。
	pl.roleState.Position = at(30)
	f.take()
	s.handleNPCObjectRequest(pl, npcObjectRequest{ObjectID: open.ObjectID, OwnerID: open.OwnerID})
	sent := f.take()
	if pl.roleState.Resource != "born03" || s.sceneSwitchInFlight(pl) ||
		!(len(sent) == 1 && customID(sent[0]) == 1 && bytes.Contains(sent[0], []byte("8932"))) {
		t.Fatalf("远距点击门应只回 8932：resource=%s switching=%v frames=%x", pl.roleState.Resource, s.sceneSwitchInFlight(pl), opOf(sent))
	}

	prevGap := sceneSwitchGap
	sceneSwitchGap = time.Millisecond
	t.Cleanup(func() { sceneSwitchGap = prevGap })
	pl.roleState.Position = at(2.2) // 真机站在门边点门的距离
	s.handleNPCObjectRequest(pl, npcObjectRequest{ObjectID: open.ObjectID, OwnerID: open.OwnerID})
	npcMenuMu.Lock()
	menu := npcMenuState[pl.Conn1]
	npcMenuMu.Unlock()
	if menu != nil || pl.roleState.Resource != "city02" || !s.sceneSwitchInFlight(pl) || pl.portalArmed {
		t.Fatalf("door click did not transfer: menu=%v resource=%s switching=%v armed=%v",
			menu, pl.roleState.Resource, s.sceneSwitchInFlight(pl), pl.portalArmed)
	}
	deadline := time.Now().Add(2 * time.Second)
	for s.sceneSwitchInFlight(pl) && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
}

// TestPortalRoutesRealRoot 真数据根对拍（NINEYIN_PORTAL_ROOT 指部署根 Res；未设
// skip）：场景目录装载时摆放在场景里的 Door NPC 出走近路线，圆心是门自己的
// 摆放坐标（与门重叠即传），半径取模板 SpringRange 封顶 doorOverlapRange；燕京
// 三个关门（27 / 28 / 29，传送门开关 IsClose=1）不出路线。点击烟雨庄「前往
// 苏州」门（DoorNpc00004，模板包号 4）即传送。
func TestPortalRoutesRealRoot(t *testing.T) {
	root := strings.TrimSpace(os.Getenv("NINEYIN_PORTAL_ROOT"))
	if root == "" {
		t.Skip("NINEYIN_PORTAL_ROOT 未设置（指部署根 Res 跑真数据根对拍）")
	}
	// 模板树与场景目录都是进程级缓存：本用例换根装载，结束后清掉还给后面的用例。
	npcfeed.ResetStore()
	t.Cleanup(npcfeed.ResetStore)
	t.Setenv("NINEYIN_DATA_ROOT", root)
	s, pl := newCustomTestServer(t)
	resetNpcCatalog(t)

	byID := func(dir string) map[string]portalRoute {
		out := map[string]portalRoute{}
		for _, r := range s.sceneNPCCatalog(dir).portals {
			out[r.id] = r
		}
		return out
	}
	erengu := byID("born02_erengu")
	door, ok := erengu["2198"]
	if !ok {
		t.Fatalf("恶人谷没有 2198（→ 昆仑派）的走近路线；有：%v", erengu)
	}
	placements, err := npcfeed.LoadPlacements(root, "born02_erengu")
	if err != nil {
		t.Fatal(err)
	}
	templates, _, err := npcfeed.LoadStore(root)
	if err != nil {
		t.Fatal(err)
	}
	var placed int
	for _, p := range placements {
		if tpl, ok := templates[p.ID]; ok && strings.TrimSpace(tpl.Attrs["DoorPackageID"]) == "2198" {
			placed++
			if door.triggerX != p.X || door.triggerY != p.Y || door.triggerZ != p.Z || door.radius != doorOverlapRange {
				t.Fatalf("2198 圆心应为门自己的摆放坐标 (%.3f,%.3f,%.3f) 半径 %v，实得 (%.3f,%.3f,%.3f) 半径 %.1f",
					p.X, p.Y, p.Z, doorOverlapRange, door.triggerX, door.triggerY, door.triggerZ, door.radius)
			}
		}
	}
	if placed != 1 {
		t.Fatalf("恶人谷摆放的 2198 门数 = %d, want 1", placed)
	}
	pkg, _ := doordata.PackageOf("2198")
	if door.target != pkg || !portalHit(door.triggerX, door.triggerZ, door.triggerX, door.triggerZ, door.radius) {
		t.Fatalf("2198 路线 = %+v", door)
	}
	for _, id := range []string{"2211", "2241", "2", "3", "2133"} {
		if _, ok := erengu[id]; !ok {
			t.Errorf("恶人谷缺走近路线 %s；有：%v", id, erengu)
		}
	}
	yanjing := byID("city01_yanjing")
	for _, id := range []string{"27", "28", "29"} {
		if r, ok := yanjing[id]; ok {
			t.Errorf("燕京 %s 是关门（IsClose=1），不该出路线：%+v", id, r)
		}
	}
	for _, id := range []string{"24", "25", "26", "30", "63", "2142"} {
		if _, ok := yanjing[id]; !ok {
			t.Errorf("燕京缺走近路线 %s；有：%v", id, yanjing)
		}
	}
	// 金陵 → 燕京（47）的落点在燕京回金陵门（30）的过门点圆（基线路线）里：
	// 迟滞存在的依据（摆放圆压着门模型，套不到落点）。
	var back doordata.Route
	for _, r := range doordata.RoutesForScene("city01") { // 基线按 resource 短名归组
		if r.ID == "30" {
			back = r
		}
	}
	if back.ID == "" {
		t.Fatal("燕京基线缺 30（→ 金陵）")
	}
	if r, ok := byID("city03_jinling")["47"]; !ok || !portalHit(r.target.TargetX, r.target.TargetZ, back.TriggerX, back.TriggerZ, back.Radius) {
		t.Fatalf("金陵 → 燕京 47 的落点应落在燕京回金陵门 30 的过门点圆里：47=%+v ok=%v 30=%+v", r, ok, back)
	}

	// 点击烟雨庄「前往苏州」门（DoorNpc00004，模板包号 4）即传送。
	pl.npcScene = "born03_yanyuzhuang"
	var doorSpawn npcfeed.Spawn
	for _, sp := range s.sceneNPCCatalog("born03_yanyuzhuang").spawns {
		if sp.ConfigID == "DoorNpc00004" {
			doorSpawn = sp
		}
	}
	if doorSpawn.ObjectID == 0 {
		t.Fatal("烟雨庄目录里没有 DoorNpc00004")
	}
	// 它的走近圆压着门模型（不是门外 10 米的 MoveTarget）：与门重叠即传——
	// 进门 7 米内命中、不用点击，7 米外不命中。
	if r, ok := byID("born03_yanyuzhuang")["4"]; !ok || r.radius != doorOverlapRange ||
		!portalHit(float64(doorSpawn.X)+doorOverlapRange-0.1, float64(doorSpawn.Z), r.triggerX, r.triggerZ, r.radius) ||
		portalHit(float64(doorSpawn.X)+doorOverlapRange+0.1, float64(doorSpawn.Z), r.triggerX, r.triggerZ, r.radius) {
		t.Fatalf("烟雨庄 4 号门的走近圆应以门为中心、%v 米：route=%+v door=(%.1f,%.1f)", doorOverlapRange, r, doorSpawn.X, doorSpawn.Z)
	}
	prevGap := sceneSwitchGap
	sceneSwitchGap = time.Millisecond
	t.Cleanup(func() { sceneSwitchGap = prevGap })
	pl.roleState.Position = [4]float64{float64(doorSpawn.X), float64(doorSpawn.Y), float64(doorSpawn.Z), 0} // 站到门边
	s.handleNPCObjectRequest(pl, npcObjectRequest{ObjectID: doorSpawn.ObjectID, OwnerID: doorSpawn.OwnerID})
	if pl.roleState.Resource != "city02" || !s.sceneSwitchInFlight(pl) {
		t.Fatalf("点击 DoorNpc00004 没有传去苏州：resource=%s switching=%v", pl.roleState.Resource, s.sceneSwitchInFlight(pl))
	}
	deadline := time.Now().Add(2 * time.Second)
	for s.sceneSwitchInFlight(pl) && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
}

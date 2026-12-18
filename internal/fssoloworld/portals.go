package fssoloworld

// portals.go 传送门走近触发（2433 portalAt 同构：X/Z 圆判定 + 2s 场景级
// 冷却）。路线两路合一：
//
//	基线  doordata.RoutesForScene（door_data.ini 按 SceneName 归组：圆心是
//	      包的 MoveTarget 过门点，主城大门的在门模型外 10~30 米；半径 0 = 包
//	      没配 MoveTarget，基线不参与圆判定）
//	摆放  场景里实际摆放的 Door NPC（npcCatalog.portals，场景目录装载时按模板
//	      DoorPackageID 联查 doordata 传送包索引）。圆心 = 门 NPC 自己的摆放
//	      坐标——与门重叠即传（参考仓 / 2433 的跨场景门圆心在 MoveTarget 上，
//	      站到门跟前不算重叠；没配 MoveTarget 的包在它们那里没有回落）。半径
//	      = 模板 SpringRange（0<r≤100，否则 8）封顶 doorOverlapRange；
//	      IsClose=1 的关门不触发。
//
// 执行器与 gm scene 共用 transferPlayer：同场景目标仅 0x1F，跨场景走完整
// 重入序列。
//
// 迟滞（Player.portalArmed）：传送落位后要先走出全部触发圆，路线才重新
// 武装。金陵 → 燕京（包 47）的落点正是燕京回金陵门（包 30）的圆心，没有
// 这道闸，场景加载过 2s 冷却后第一个位置包就把人送回去。
//
// 门点击路径（op0x07）＝npcinteract.go 的 Door 分支 → clickDoor：点门即传，
// 关门 / 没有传送包的门只选中。

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/doordata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
)

// portalCooldown 传送门触发冷却（2433 portalCooldown=2s：触发圆内连续位移
// 包不重复传送；同场景落点落在另一个触发圆里，下一拍不连触）。
const portalCooldown = 2 * time.Second

// portalRoute 场景里一条走近触发的传送路线。
type portalRoute struct {
	id                           string  // 传送包号（trace / 冷却留痕）
	triggerX, triggerY, triggerZ float64 // 触发圆心（只看 X/Z）
	radius                       float64
	target                       doordata.Package
}

// portalHit 触发圆判定：只看水平距（坡道 / 台阶上的门，MoveTarget 与门模型
// 有小高差——2433 portalAt 同款）。
func portalHit(x, z, cx, cz, radius float64) bool {
	dx, dz := x-cx, z-cz
	return dx*dx+dz*dz <= radius*radius
}

// placedPortalRoutes 场景摆放里 Script=Door 的 NPC → 走近路线（2433
// doorPortalRoute 同构）。skipped = 不触发的门数（传送门开关关着 IsClose=1，
// 或 door_data 里没有它的传送包——副本出口门的 CloneDoorPackageID 不在本路）。
func placedPortalRoutes(placements []npcfeed.Placement, templates map[string]npcfeed.TemplateRow) (routes []portalRoute, skipped int) {
	for _, p := range placements {
		tpl, ok := templates[p.ID]
		if !ok || !strings.EqualFold(strings.TrimSpace(tpl.Script), "Door") {
			continue
		}
		if strings.TrimSpace(tpl.Attrs["IsClose"]) == "1" {
			skipped++ // 传送门开关 = 关
			continue
		}
		pkg, ok := doordata.PackageOf(strings.TrimSpace(tpl.Attrs["DoorPackageID"]))
		if !ok {
			skipped++
			continue
		}
		// 与门重叠即传：圆心取门自己的摆放点，走进 doorOverlapRange 就传、不用
		// 点击。参考仓把跨场景门的圆心放在 door_data 的 MoveTarget 上，而主城
		// 大门的过门点在门模型外 10~30 米，站到门跟前不算重叠——过门点的圆由
		// 基线路线照旧给。半径取模板 SpringRange、封顶 doorOverlapRange。
		routes = append(routes, portalRoute{
			id: pkg.ID, triggerX: p.X, triggerY: p.Y, triggerZ: p.Z,
			radius: min(portalRadius(tpl.Attrs["SpringRange"]), doorOverlapRange), target: pkg,
		})
	}
	return routes, skipped
}

// portalRadius 模板 SpringRange（米）；没配或离谱（>100）取 8（2433
// portalTriggerRadius 同款）。
func portalRadius(springRange string) float64 {
	if r, err := strconv.ParseFloat(strings.TrimSpace(springRange), 64); err == nil && r > 0 && r <= 100 {
		return r
	}
	return 8
}

// loadScenePortals 场景目录装载时算一次摆放路线。摆放 / 模板读不出来留痕，
// 这个场景只剩基线路线。
func (s *Server) loadScenePortals(root, dir string) (routes []portalRoute, skipped int) {
	placements, err := npcfeed.LoadPlacements(root, dir)
	if err != nil {
		s.trace("portal routes: 场景 %s 摆放不可用（只剩基线路线）: %v", dir, err)
		return nil, 0
	}
	templates, _, err := npcfeed.LoadStore(root)
	if err != nil {
		s.trace("portal routes: 场景 %s 模板不可用（只剩基线路线）: %v", dir, err)
		return nil, 0
	}
	routes, skipped = placedPortalRoutes(placements, templates)
	return routes, skipped
}

// placedRoutesFor 玩家所在场景的摆放路线（场景目录缓存）。副本实例的目录是
// 原型目录的浅拷贝、不带路线（npc.instanceClone）：出口走 cloneLeave 回锚点，
// 不按 door_data 落点。
func (s *Server) placedRoutesFor(pl *Player) []portalRoute {
	return s.sceneNPCCatalog(s.playerSceneKey(pl, pl.roleState.Resource)).portals
}

// portalAt 首个命中触发圆的路线：基线在前（其中半径 0 的点击专用路线不
// 参与——同一扇门的圆由摆放路线给），摆放路线在后。
func portalAt(routes []doordata.Route, placed []portalRoute, x, z float64) (portalRoute, bool) {
	for i := range routes {
		r := routes[i]
		if r.Radius <= 0 || !portalHit(x, z, r.TriggerX, r.TriggerZ, r.Radius) {
			continue
		}
		return portalRoute{
			id: r.ID, triggerX: r.TriggerX, triggerY: r.TriggerY, triggerZ: r.TriggerZ,
			radius: r.Radius, target: r.Package,
		}, true
	}
	for i := range placed {
		if portalHit(x, z, placed[i].triggerX, placed[i].triggerZ, placed[i].radius) {
			return placed[i], true
		}
	}
	return portalRoute{}, false
}

// checkPortal 位移收编尾钩：首个命中触发圆的路线执行传送。切换在途由
// absorbPlayerPosition 前置守卫拦截（不会重入）。
func (s *Server) checkPortal(pl *Player, pos [4]float64) {
	if !pl.haveRoleState {
		return
	}
	if pl.bot != nil {
		return // AI 玩家不触发传送门（botlogin.go）：切图走随队语义，不走门
	}
	routes := doordata.RoutesForScene(pl.roleState.Resource)
	placed := s.placedRoutesFor(pl)
	if len(routes) == 0 && len(placed) == 0 {
		return
	}
	hit, inside := portalAt(routes, placed, pos[0], pos[2])
	if !pl.portalArmed {
		if !inside {
			pl.portalArmed = true // 走出全部触发圆才重新武装（迟滞，见文件头）
		}
		return
	}
	if !inside {
		return
	}
	now := time.Now()
	if now.Before(pl.portalCoolAt) {
		return
	}
	pl.portalCoolAt = now.Add(portalCooldown)
	_ = s.usePortal(pl, hit.target, "portal")
}

// usePortal 按传送包传送（走近触发与点击门共用）：同场景仅 0x1F、跨场景走完整
// 重入序列（transferPlayer）；成功后解除迟滞武装——落点常是对向门的圆心
// （见文件头迟滞）。失败已留痕，调用方不必再报。
func (s *Server) usePortal(pl *Player, pkg doordata.Package, how string) error {
	dest := sceneDestination{
		Config:   pkg.TargetConfig,
		Resource: doordata.ResourceOfConfig(pkg.TargetConfig),
		Position: [4]float64{pkg.TargetX, pkg.TargetY, pkg.TargetZ, pkg.TargetOrient},
	}
	from := pl.roleState.Resource
	if err := s.transferPlayer(pl, dest, how+":"+pkg.ID); err != nil {
		s.trace("portal %s transfer failed client=%d: %v", pkg.ID, pl.Conn1, err)
		return err
	}
	pl.portalArmed = false
	s.trace("portal %s client=%d %s → %s", pkg.ID, pl.Conn1, from, dest.Resource)
	return nil
}

// doorClickRange 点击门传送的最大水平距离（米；超距只回「我需要再靠近点」
// m1[1,"8932"]，摸尸 / 开箱超距同款）。
const doorClickRange = 2.5

// doorOverlapRange 与门重叠的范围（米）：走进门摆放点这么近就直接传送、
// 不用点击；也是摆放门走近圆的半径上限（模板 SpringRange 更小的照模板）。
const doorOverlapRange = 7

// clickDoor 点击门对象（op0x07，npcinteract.go）：站在门边（≤doorClickRange）
// 点有传送包、没关门的门即传送——门不走对话菜单（参考仓 portalRoute 同构，
// 但参考仓不判距离）；关门 / 没有传送包的门只选中。
// shortcut: 不判模板 ConditionID（传送门通过的条件包，带包号的门里一半有，
// 多是 200055＝函数门 220 取反）——参考仓与走近路径同样不判；官服判不判、
// 极性哪边都没有帧证据，定了再补。
func (s *Server) clickDoor(pl *Player, spawn npcfeed.Spawn) {
	if dist := math.Hypot(pl.roleState.Position[0]-float64(spawn.X), pl.roleState.Position[2]-float64(spawn.Z)); dist > doorClickRange {
		if frame, err := entergen.CustomMessageFrame(1, entergen.CustomInt(1), entergen.CustomString("8932")); err == nil {
			s.sendToClient(pl, frame)
		}
		return
	}
	pkg, ok := doordata.PackageOf(strings.TrimSpace(spawn.Template["DoorPackageID"]))
	if !ok || strings.TrimSpace(spawn.Template["IsClose"]) == "1" {
		s.sendSelectTargetFrames(pl, spawn.ObjectID, spawn.OwnerID)
		return
	}
	_ = s.usePortal(pl, pkg, "door")
}

package fssoloworld

// place.go 风水宝地（内修地点加成）。数据面在 internal/placedata，规则与官服帧证据见
// docs/combat/风水宝地系统模型设计书.md。
//
// 玩家属性 CurPlaceList（官方 0x09 表 768 位，串）＝玩家身处的宝地位号："" 无 / "1" 山 /
// "2" 水 / "3" 洞 / "4" 林 / "5" 雪 / "6" 市。客户端拿它配合武学五行显示修炼提示的
// 「（山）」后缀；服务端拿它给普通内修速度（facultySpeedOf）与演武转化量
// （facultyact.go）加成。
//
// 怎么判（用户裁决 2026-12-15）：标记 > 禁地 > 城内 > 无。
//
//	标记  场景摆放里的 Fsbd_* 行（山 / 水 / 洞 / 林 / 雪），到圆心的三维距离 ≤ 模板
//	      SpringRange（30 米）算在内；几个都在范围内取圆心最近的（跨类型圆心水平距
//	      不到 60 米的 10 对里 6 对高度差 60–123 米——山压在水正上方，只看水平会判错）
//	禁地  目录名 clone 开头的场景没有标记，整个场景算「洞」
//	城内  所在命名区域属城镇类（areainfo 10–18）算「市」，城外算无
//
// 什么时候重算（官服帧：36 份流四家族扫描 + 暮色 / 任务-入门时间线）——位移本身不触发，
// 旧值一直带着：
//
//	登录 / 切图   0x0D 带当前存的值（官服只有 0x0D 与单属性帧带它，多值 0x10 帧不带——人物
//	              数据批里不加）；切图后先带上一场景的旧值（暮色 #3846 在禁地里带 "6"）
//	内修开始      应答头两帧 CurPlaceList → FillSpeed（暮色 362.026："6" → ""，172 → 172
//	              数值相同也推）；宝地没变这两帧都不发（任务-入门 914.743 / 982.769）
//	整分钟结算    结算批之前：CurPlaceList（变了才带；任务-入门 68 组结算批里 3 组带）
//	              → FillSpeed（数值变了才带：1883.207 带、1703.184 / 1823.223 不带）
//	进场满 1 分钟 用户裁决「带上一场景的旧值、到期纠正（1 分钟）」：不在修的玩家到点也纠正
//
// 演武开始不重算（暮色 361.531 演武开始应答里没有 CurPlaceList，旧值 "6" 是紧接着的
// 内修开始才纠正的）；演武按存的值加成。

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/placedata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// placeFixDelay 进场后多久纠正旧值。
const placeFixDelay = time.Minute

// scenePlaces 一个场景的宝地数据面（按权威摆放目录缓存）。
type scenePlaces struct {
	markers []placedata.Marker
	city    cityTester // nil＝这个场景不判「市」
	clone   bool
}

// cityTester 城内判定面（placedata.City；测试给假件）。
type cityTester interface {
	In(x, z float64) bool
	Zones() int
}

// placeTableOf 加成表（测试缝优先，否则数据根 ini/Faculty/PlaceSpeedAdd.xml）。表在但读坏了
// 回缺省表（不加成），报一次 trace——每秒的 tick 都会走到这里，不重复报。
func (s *Server) placeTableOf() *placedata.Table {
	if s.placeTable != nil {
		return s.placeTable
	}
	table := placedata.LoadDefault()
	if err := placedata.LoadDefaultError(); err != nil {
		s.placeErrOnce.Do(func() { s.trace("place: 加成表读坏了，回缺省表（不加成）: %v", err) })
	}
	return table
}

// scenePlacesOf 场景键（摆放目录名，或目录名#实例号）→ 宝地数据面。空键 nil；装载
// 失败的成分各自按「没有」处理（宝地是加成面，不拦进场）。
func (s *Server) scenePlacesOf(key string) *scenePlaces {
	dir, _ := sceneKeyParts(key)
	if dir == "" {
		return nil
	}
	lower := strings.ToLower(dir)
	s.placeMu.Lock()
	if cached, ok := s.placeCache[lower]; ok {
		s.placeMu.Unlock()
		return cached
	}
	s.placeMu.Unlock()
	loaded := s.loadScenePlaces(dir)
	s.placeMu.Lock()
	if s.placeCache == nil {
		s.placeCache = map[string]*scenePlaces{}
	}
	if first, ok := s.placeCache[lower]; ok {
		loaded = first
	} else {
		s.placeCache[lower] = loaded
	}
	s.placeMu.Unlock()
	return loaded
}

// loadScenePlaces 从数据根装载一个摆放目录的宝地数据面（不写缓存）。
func (s *Server) loadScenePlaces(dir string) *scenePlaces {
	if s.placeResolve != nil {
		return s.placeResolve(dir)
	}
	sp := &scenePlaces{clone: placedata.CloneResource(dir)}
	root := npcfeed.ResolveRoot()
	if root == "" {
		return sp
	}
	markers, err := placedata.LoadMarkers(root, dir)
	if err != nil {
		s.trace("place: 场景 %s 摆放读不出来，宝地标记按 0 处: %v", dir, err)
	}
	sp.markers = markers
	if sp.clone {
		return sp
	}
	if city, err := placedata.LoadCity(root, placedata.ResourceOfDir(dir), s.placeTableOf().CityInfo); err != nil {
		s.trace("place: 场景 %s 城内判定不可用（不判「市」）: %v", dir, err)
	} else if city != nil { // (nil, nil)＝这个场景没有城镇类区域：别把 nil 指针包进接口
		sp.city = city
	}
	s.trace("place: 场景 %s 宝地标记 %d 处%s", dir, len(sp.markers),
		map[bool]string{true: "、城内区域已装", false: ""}[sp.city != nil])
	return sp
}

// placeOf 点 (x, y, z) 的宝地位号（纯函数；sp nil＝0）。
func placeOf(sp *scenePlaces, clonePlace int32, x, y, z float64) int32 {
	if sp == nil {
		return 0
	}
	best, bestDist := placedata.PlaceNone, 0.0
	for i := range sp.markers {
		m := &sp.markers[i]
		dx, dy, dz := x-m.X, y-m.Y, z-m.Z
		dist := dx*dx + dy*dy + dz*dz
		if dist > m.Radius*m.Radius {
			continue
		}
		if best == placedata.PlaceNone || dist < bestDist {
			best, bestDist = m.Place, dist
		}
	}
	if best != placedata.PlaceNone {
		return best
	}
	if sp.clone {
		return clonePlace
	}
	if sp.city.In(x, z) {
		return placedata.PlaceShi
	}
	return placedata.PlaceNone
}

// placeEvaluate 玩家此刻的宝地位号：gm place 钉住的值优先；没进场景（npcScene 空）＝0。
func (s *Server) placeEvaluate(pl *Player) int32 {
	if pl.placePin != nil {
		return *pl.placePin
	}
	pl.npcMu.Lock()
	scene := pl.npcScene
	pl.npcMu.Unlock()
	if scene == "" {
		return placedata.PlaceNone
	}
	sp := s.scenePlacesOf(scene)
	pos := pl.roleState.Position
	return placeOf(sp, s.placeTableOf().ClonePlace, pos[0], pos[1], pos[2])
}

// placeWire 位号的线上值（CurPlaceList 串）：0＝空串，其余十进制。
func placeWire(place int32) string {
	if place <= 0 {
		return ""
	}
	return strconv.Itoa(int(place))
}

// sendPlace CurPlaceList 单属性帧。
func (s *Server) sendPlace(pl *Player, place int32) {
	if frame, err := playerPropertyFrame(pl,
		entergen.NamedProperty("CurPlaceList", entergen.StringValue(placeWire(place)))); err == nil {
		s.sendToClient(pl, frame)
	} else {
		s.trace("place: CurPlaceList 帧编码失败: %v", err)
	}
}

// sendFacultyFillSpeed FillSpeed 单属性帧。
func (s *Server) sendFacultyFillSpeed(pl *Player) {
	if frame, err := playerPropertyFrame(pl,
		entergen.NamedProperty("FillSpeed", entergen.Int32Value(pl.roleState.FacultyFillSpeed))); err == nil {
		s.sendToClient(pl, frame)
	}
}

// placeApply 把宝地写成 want 并下发：CurPlaceList 单帧；速度跟着取新值——普通内修进行
// 中，或者这是内修开始的应答头（官服暮色 362.026：还没进修炼态就先推了 FillSpeed=172）。
// atBegin 时 FillSpeed 必推（数值相同也推）；其余时点只在速度数值变了才推（任务-入门
// 1883.207 带、1703.184 / 1823.223 不带）。
func (s *Server) placeApply(pl *Player, want int32, atBegin bool) {
	st := &pl.roleState
	st.CurPlace = want
	s.sendPlace(pl, want)
	speedChanged := false
	if atBegin || (st.FacultyState == facultyStateConvert && st.FacultyStyle == facultyStyleNormal) {
		if speed := s.facultySpeedOf(st, st.FacultyName); atBegin || speed != st.FacultyFillSpeed {
			st.FacultyFillSpeed = speed
			speedChanged = true
		}
	}
	if speedChanged {
		s.sendFacultyFillSpeed(pl)
	}
	s.trace("place: 宝地 → %d%s client=%d%s", want, placeLabel(s.placeTableOf(), want), pl.Conn1,
		map[bool]string{true: "（速度随之变为 " + strconv.Itoa(int(st.FacultyFillSpeed)) + "）", false: ""}[speedChanged])
}

// placeLabel 位号的读数文案（"山"；0＝"无"）。
func placeLabel(table *placedata.Table, place int32) string {
	if place == 0 {
		return "无"
	}
	return table.Name(place)
}

// placeReading gm state / 面板的读数：「2水」；没在宝地里「-」。
func placeReading(table *placedata.Table, place int32) string {
	if place == 0 {
		return "-"
	}
	return strconv.Itoa(int(place)) + table.Name(place)
}

// placeRefresh 重算宝地，变了才下发。
func (s *Server) placeRefresh(pl *Player, atBegin bool) bool {
	want := s.placeEvaluate(pl)
	if want == pl.roleState.CurPlace {
		return false
	}
	s.placeApply(pl, want, atBegin)
	return true
}

// placeExpire 进场满一分钟到期：纠正带过来的旧值（不在修的玩家也到点）。facultyTick
// 每秒调；placeFixAt 与 sceneNPCEnter 的写同用 npcMu——判到期与清排程放在同一段锁里，
// 中间若切图重排过，新排的不会被这里抹掉。
func (s *Server) placeExpire(pl *Player, now time.Time) {
	pl.npcMu.Lock()
	fixAt := pl.placeFixAt
	due := !fixAt.IsZero() && !now.Before(fixAt)
	if due {
		pl.placeFixAt = time.Time{}
	}
	pl.npcMu.Unlock()
	if !due {
		return
	}
	if s.placeRefresh(pl, false) {
		s.sendRoleSave(pl)
	}
}

// ---- GM ----

// gmPlaceCommand gm place <who> [0-6|auto]：读当前宝地 / 场景数据面 / 主修炼位武学在这一格
// 的加成；给值＝钉住（0 无 … 6 市，调试用），auto＝解除、回到按位置判。
func (s *Server) gmPlaceCommand(nc net.Conn, pl *Player, who string, fields []string) {
	const usage = ">usage: gm place <who> [0-6|auto]\r"
	st := &pl.roleState
	table := s.placeTableOf()
	scene := ""
	pl.npcMu.Lock()
	if pl.npcScene != "" {
		scene = pl.npcScene
	}
	pl.npcMu.Unlock()
	sp := s.scenePlacesOf(scene)
	markers, clone, cityZones := 0, false, 0
	if sp != nil {
		markers, clone, cityZones = len(sp.markers), sp.clone, sp.city.Zones()
	}
	reading := func() string {
		add := table.SpeedAdd(st.CurPlace, s.facultyWuXingOfTarget(st))
		return fmt.Sprintf("place=%d%s scene=%s markers=%d clone=%v cityZones=%d add=%d%% speed=%d",
			st.CurPlace, placeLabel(table, st.CurPlace), scene, markers, clone, cityZones, add, st.FacultyFillSpeed)
	}
	if len(fields) < 3 {
		pin := "auto"
		if pl.placePin != nil {
			pin = strconv.Itoa(int(*pl.placePin))
		}
		fmt.Fprintf(nc, ">gm place %s: %s pin=%s\r", who, reading(), pin)
		return
	}
	if value, err := strconv.Atoi(fields[2]); err == nil && value >= 0 && value <= 6 {
		pinned := int32(value)
		pl.placePin = &pinned
		s.placeApply(pl, pinned, false)
		fmt.Fprintf(nc, ">gm place %s: 钉住 %d%s（%s）\r", who, pinned, placeLabel(table, pinned), reading())
		return
	}
	if strings.EqualFold(fields[2], "auto") {
		pl.placePin = nil
		s.placeRefresh(pl, false)
		fmt.Fprintf(nc, ">gm place %s: 解除钉住，按位置判（%s）\r", who, reading())
		return
	}
	fmt.Fprint(nc, usage)
}

// facultyWuXingOfTarget 主修炼位武学的五行（地点加成按它查表）。没选 / 选的东西已不在
// 回 0（不加成）。
func (s *Server) facultyWuXingOfTarget(st *rolestate.RoleState) int32 {
	target, ok := s.facultyTargetOf(st)
	if !ok {
		return 0
	}
	return s.facultyWuXingOf(st, target)
}

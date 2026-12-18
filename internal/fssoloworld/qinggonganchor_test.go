package fssoloworld

// qinggonganchor_test.go 大轻功段开始坐标锚与 C2S 15 轻功布局回归（2026-12-04 晚真机
// 「第二段被拉回第一段起跳处」；会话抓包 127-0-0-1-58848、官服资料\战斗 抓包旁观视角
// #2609/#2610）。夹具与小工具沿用 qinggong_test.go / presence_test.go（同包）。

import (
	"encoding/binary"
	"math"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/qinggong"
)

// 真机抓包里的原帧（2026-12-04 22:4x，会话 58848）。整列（消息号 / moveID / state /
// 时间戳）是 int32，坐标域是浮点。
//
//	轻功布局（冲刺起始）[15, moveID, 7, x, y, z, tx, ty(=y+5), tz, speed, clock]
//	地面布局（行走）    [15, moveID, 7, x, y, z, tx, tz,        speed, orient, clock]
//	静止心跳            [15, moveID, 5, x, y, z, 0.0, 校验串, clock]
var (
	qgAnchorAirFrame    = [10]float64{17668, 7, 740.4697, 27.0895, 1027.9508, 740.5354, 32.0895, 986.7233, 8.1909, 14310859}
	qgAnchorGroundFrame = [10]float64{3841, 7, 741.8416, 10.1337, 1070.4662, 753.014, 1074.8452, 3.9, 3.14, 14101906}
)

// qgAnchorUpload 按样本拼一条 C2S 15（整列走 int32、其余 float64）。
func qgAnchorUpload(sample [10]float64) entergen.CustomInbound {
	i32 := func(v float64) entergen.CustomInboundValue {
		return entergen.CustomInboundValue{Type: 2, Int32: int32(v)}
	}
	f64 := func(v float64) entergen.CustomInboundValue {
		return entergen.CustomInboundValue{Type: 5, Float64: v}
	}
	s := sample
	return entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: clientCustomMovementUpload}, i32(s[0]), i32(s[1]), f64(s[2]), f64(s[3]), f64(s[4]),
		f64(s[5]), f64(s[6]), f64(s[7]), f64(s[8]), i32(s[9]),
	}}
}

// qgAnchorRushMsg C2S 217 子令 6；facing nil＝不带第 4 个参数。
func qgAnchorRushMsg(name string, facing *float64) entergen.CustomInbound {
	values := []entergen.CustomInboundValue{
		{Type: 2, Int32: clientCustomQingGongOp}, {Type: 2, Int32: qgOpRush}, {Type: 6, Text: name},
	}
	if facing != nil {
		values = append(values, entergen.CustomInboundValue{Type: 5, Float64: *facing})
	}
	return entergen.CustomInbound{Values: values}
}

// qgAnchorOf 段开始组里的坐标锚：m337 与它前一帧的 0x1F（必须紧挨、0x1F 在前、都在
// 段数之后、m20 之前）。返回 0x1F 与 m337 值表。
func qgAnchorOf(t *testing.T, frames [][]byte) ([]byte, []entergen.CustomInboundValue) {
	t.Helper()
	at337, at20 := qgFindCustom(frames, 337), qgFindCustom(frames, 20)
	if at337 < 1 || at20 <= at337 {
		t.Fatalf("段开始组应 0x1F → m337 → m20: %s", qgFrameOps(frames))
	}
	location := frames[at337-1]
	if len(location) != 25 || location[0] != 0x1F {
		t.Fatalf("m337 前一帧应是 25 字节 0x1F 位置帧: %x", location)
	}
	if rushAt, _, _ := qgaProp(t, frames, "AdvancedQGFlyRushs"); rushAt < 0 || rushAt >= at337-1 {
		t.Fatalf("段数应在坐标锚之前: rush@%d anchor@%d %s", rushAt, at337-1, qgFrameOps(frames))
	}
	return location, qgCustomValues(t, frames[at337])
}

// qgAnchorCheck 0x1F 与 m337 是同一份数据：对象号＝玩家、(x, y, z, 朝向)＝want，m337 尾 int 0。
func qgAnchorCheck(t *testing.T, pl *Player, location []byte, anchor []entergen.CustomInboundValue, want [4]float32) {
	t.Helper()
	ident := pl.wireIdent().orFixed()
	if obj, own := binary.LittleEndian.Uint32(location[1:]), binary.LittleEndian.Uint32(location[5:]); obj != ident.objectID || own != ident.ownerID {
		t.Fatalf("0x1F 对象号 = %08X/%08X, want %08X/%08X", obj, own, ident.objectID, ident.ownerID)
	}
	var got [4]float32
	for i := range got {
		got[i] = math.Float32frombits(binary.LittleEndian.Uint32(location[9+4*i:]))
	}
	if got != want {
		t.Fatalf("0x1F (x, y, z, 朝向) = %v, want %v", got, want)
	}
	// m337 值表：[337, obj, x, y, z, 朝向, 0]。
	if len(anchor) != 7 || anchor[0].Type != 2 || anchor[0].Int32 != 337 || anchor[6].Type != 2 || anchor[6].Int32 != 0 {
		t.Fatalf("m337 形态 = %+v", anchor)
	}
	if anchor[1].Type != 8 {
		t.Fatalf("m337 第 2 值应是对象: %+v", anchor[1])
	}
	if obj, own := binary.LittleEndian.Uint32(anchor[1].Raw[:]), binary.LittleEndian.Uint32(anchor[1].Raw[4:]); obj != ident.objectID || own != ident.ownerID {
		t.Fatalf("m337 对象号 = %08X/%08X", obj, own)
	}
	for i, name := range []string{"x", "y", "z", "朝向"} {
		if v, ok := customFloat(anchor[2+i]); !ok || float32(v) != want[i] {
			t.Fatalf("m337 %s = %v (ok=%t), want %v", name, v, ok, want[i])
		}
	}
}

// TestQingGongRushAnchorEchoesFacing 段开始坐标锚的朝向＝客户端 217/6 带上来的那个
// （官服原样回显），不看存档朝向。样本＝真机第二段：存档朝向已被污染成 13.0，客户端
// 请求的朝向是 3.125——此前发 13.0，客户端朝 13.0 rad（≡0.43）冲、折回第一段起跳处。
func TestQingGongRushAnchorEchoesFacing(t *testing.T) {
	s, pl := qgFixture(t)
	timers := &qgFakeTimers{}
	timers.install(t)
	qgSetPool(pl, 150)
	link := qgLinkOf(pl)
	link.curType, link.stage, link.typ = qinggong.TypeGlide, 1, 1
	link.lastRushAccept = time.Now().Add(-2 * time.Second)
	// 真机第二段受理时的存档位（坐标＝最近一次位移上报，朝向＝被速度污染的 13.0）。
	pl.roleState.Position = [4]float64{740.5446, 30.5107, 994.0475, 13.0}

	facing := 3.125
	frames := qgCapture(t, pl, func() { s.handleQingGongOp(pl, qgAnchorRushMsg("qgskill_gj_air_rush_1_typ1", &facing)) })
	location, anchor := qgAnchorOf(t, frames)
	qgAnchorCheck(t, pl, location, anchor, [4]float32{740.5446, 30.5107, 994.0475, 3.125})
	if link.stage != 2 || link.curType != qinggong.TypeRush2 {
		t.Fatalf("应受理为第二段: cur=%d stage=%d", link.curType, link.stage)
	}
}

// TestQingGongRushAnchorFacingFallback 客户端没带朝向（216 直发段上报 / 畸形帧）：回落到
// 相邻位移帧推算的朝向；一条位移都没有时回落存档朝向。
func TestQingGongRushAnchorFacingFallback(t *testing.T) {
	s, pl := qgFixture(t)
	timers := &qgFakeTimers{}
	timers.install(t)
	qgSetPool(pl, 300)
	link := qgLinkOf(pl)
	link.curType, link.stage = qinggong.TypeRise, 0
	pl.roleState.Position = [4]float64{10, 5, 20, 0.75}

	// 没带朝向、没有位移记录 → 存档朝向。
	frames := qgCapture(t, pl, func() { s.handleQingGongOp(pl, qgAnchorRushMsg("qgskill_gj_air_rush_1_typ1", nil)) })
	location, anchor := qgAnchorOf(t, frames)
	qgAnchorCheck(t, pl, location, anchor, [4]float32{10, 5, 20, 0.75})

	// 之后的位移：往 −z 走两帧 → 推算朝向 π；216 直发段上报（没有朝向参数）取它，
	// 坐标＝最近一帧（走帧带的 3.14 不参与）。
	qgCapture(t, pl, func() {
		s.handleMovementUpload(pl, qgAnchorUpload([10]float64{3841, 7, 100, 5, 100, 100, 99, 3.9, 3.14, 1}))
		s.handleMovementUpload(pl, qgAnchorUpload([10]float64{3841, 7, 100, 5, 99, 100, 98, 3.9, 3.14, 2}))
	})
	link.lastRushAccept = time.Now().Add(-2 * time.Second)
	link.curType, link.stage = qinggong.TypeGlide, 1
	frames = qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_21", 0)) })
	location, anchor = qgAnchorOf(t, frames)
	qgAnchorCheck(t, pl, location, anchor, [4]float32{100, 5, 99, float32(math.Atan2(0, -1))})
}

// TestQingGongRushFacingGarbage 第 4 个参数非有限 / 越界＝没带；float32 线型也收。
func TestQingGongRushFacingGarbage(t *testing.T) {
	head := []entergen.CustomInboundValue{{Type: 2, Int32: clientCustomQingGongOp}, {Type: 2, Int32: qgOpRush}, {Type: 6, Text: "x"}}
	for _, v := range []float64{math.NaN(), math.Inf(1), 21, -21} {
		if got, ok := qgRushFacing(append(append([]entergen.CustomInboundValue{}, head...),
			entergen.CustomInboundValue{Type: 5, Float64: v})); ok {
			t.Fatalf("%v 不应被当成朝向", got)
		}
	}
	if _, ok := qgRushFacing(head); ok {
		t.Fatal("缺参不应算带朝向")
	}
	if got, ok := qgRushFacing(append(append([]entergen.CustomInboundValue{}, head...),
		entergen.CustomInboundValue{Type: 4, Float32: 1.5})); !ok || got != 1.5 {
		t.Fatalf("float32 朝向 = %v ok=%t", got, ok)
	}
}

// TestMovementUploadQingGongLayoutKeepsOrientation 轻功布局位移帧（第 8 位是水平坐标）
// 收编坐标、不拿第 9 位（速度）当朝向；地面布局照旧取朝向；静止心跳不算轻功布局。
func TestMovementUploadQingGongLayoutKeepsOrientation(t *testing.T) {
	s, pl := qgFixture(t)
	pl.roleState.Position = [4]float64{741.8416, 10.1337, 1070.4662, 0.5}

	// 地面行走帧：坐标＋朝向都收。
	s.handleMovementUpload(pl, qgAnchorUpload(qgAnchorGroundFrame))
	if got := pl.roleState.Position; got != [4]float64{741.8416, 10.1337, 1070.4662, 3.14} {
		t.Fatalf("地面帧后位 = %v", got)
	}
	// 轻功帧：坐标收编，朝向不动（此前把 8.1909 当朝向写进去）。
	s.handleMovementUpload(pl, qgAnchorUpload(qgAnchorAirFrame))
	if got := pl.roleState.Position; got != [4]float64{740.4697, 27.0895, 1027.9508, 3.14} {
		t.Fatalf("轻功帧应收坐标、朝向不动: %v", got)
	}
	// 静止心跳：[8] 是时间戳（大数），不是轻功布局；朝向照旧不动。
	heartbeat := qgAnchorUpload(qgAnchorAirFrame)
	heartbeat.Values[2] = entergen.CustomInboundValue{Type: 2, Int32: 5}
	heartbeat.Values[7] = customStr("8A7BEA08F5434671B1EBBB0C9AE92783")
	heartbeat.Values[8] = customInt(14314921)
	s.handleMovementUpload(pl, heartbeat)
	if got := pl.roleState.Position; got != [4]float64{740.4697, 27.0895, 1027.9508, 3.14} {
		t.Fatalf("心跳帧后位 = %v", got)
	}
	// 判定函数本身（心跳的时间戳即便是浮点线型也不算——只对 state 7 判）。
	floatClock := qgAnchorUpload(qgAnchorAirFrame)
	floatClock.Values[2] = entergen.CustomInboundValue{Type: 2, Int32: 5}
	if !movementUploadQingGongLayout(qgAnchorUpload(qgAnchorAirFrame).Values) ||
		movementUploadQingGongLayout(qgAnchorUpload(qgAnchorGroundFrame).Values) ||
		movementUploadQingGongLayout(heartbeat.Values) || movementUploadQingGongLayout(floatClock.Values) {
		t.Fatal("布局判定：轻功帧应为真、地面帧 / 心跳帧应为假")
	}
}

// qgAnchorWaypoint 飞行窗口里唯一那条 0x21 的目的地四元组（条目布局 obj@3 own@7，
// x@11 y@15 z@19 朝向@23；y 取负）。
func qgAnchorWaypoint(t *testing.T, frames [][]byte, id wireIdent) [4]float32 {
	t.Helper()
	var waypoints [][]byte
	for _, frame := range frames {
		if frame[0] == 0x21 {
			waypoints = append(waypoints, frame)
		}
	}
	if len(waypoints) != 1 {
		t.Fatalf("应只回推一条 0x21: %s", qgFrameOps(frames))
	}
	return presenceEntry(t, waypoints[0], id).dest
}

// TestQingGongSelfWaypointAirLayoutTarget 自机航点回推：轻功布局帧的目的地取 (tx, tz)，
// 目标高度 ty 不进水平面（此前按「[7] 接近当前 y」认轻功布局，冲刺起始帧 ty＝y+5 认
// 不出来，32.09 被当成目的地 z 推给客户端）。
func TestQingGongSelfWaypointAirLayoutTarget(t *testing.T) {
	s, pl := qgFixture(t)
	link := qgLinkOf(pl)
	link.curType, link.stage = qinggong.TypeRush1, 1
	link.lastRushAccept = time.Now() // 静默期内：只有航点回推
	frames := qgCapture(t, pl, func() { s.qingGongOnMovement(pl, qgAnchorUpload(qgAnchorAirFrame)) })
	got := qgAnchorWaypoint(t, frames, pl.wireIdent().orFixed())
	want := [4]float32{740.5354, -27.0895, 986.7233, float32(math.Atan2(740.5354-740.4697, 986.7233-1027.9508))}
	for i, name := range []string{"DestX", "DestY", "DestZ", "DestOrient"} {
		if diff := float64(got[i]) - float64(want[i]); diff > 1e-3 || diff < -1e-3 {
			t.Fatalf("%s = %.4f, want %.4f", name, got[i], want[i])
		}
	}
}

// TestQingGongSelfWaypointHeartbeatKeepsHeading 静止心跳（state 5）既无目的地也无朝向：
// 航点＝原地、朝向取相邻位移帧推算的方向。此前 [6]=0.0 被当成「原地转向到 0」，飞行
// 窗口里每次心跳都把朝向推成 0。
func TestQingGongSelfWaypointHeartbeatKeepsHeading(t *testing.T) {
	s, pl := qgFixture(t)
	link := qgLinkOf(pl)
	link.curType, link.stage = qinggong.TypeGlide, 2
	link.lastRushAccept = time.Now()
	// 先朝 +x 移两帧（轻功布局，目的地在 +x）→ 推算朝向 π/2。
	qgCapture(t, pl, func() {
		s.qingGongOnMovement(pl, qgAnchorUpload([10]float64{13316, 7, 740, 30, 994, 750, 31, 994, 13, 1}))
		s.qingGongOnMovement(pl, qgAnchorUpload([10]float64{13316, 7, 745, 30, 994, 755, 31, 994, 13, 2}))
	})
	// 真机心跳原帧：15 20480 5 740.5446 30.5107 994.0475 0.0 <校验串> 14314921。
	heartbeat := customMsg(15, customInt(20480), customInt(5), customDouble(745), customDouble(30), customDouble(994),
		customDouble(0), customStr("8A7BEA08F5434671B1EBBB0C9AE92783"), customInt(14314921))
	frames := qgCapture(t, pl, func() { s.qingGongOnMovement(pl, heartbeat) })
	got := qgAnchorWaypoint(t, frames, pl.wireIdent().orFixed())
	want := [4]float32{745, -30, 994, float32(math.Atan2(1, 0))}
	if got != want {
		t.Fatalf("心跳航点 = %v, want %v（原地、朝向 π/2）", got, want)
	}
}

// TestPresenceRelaysQingGongLayoutWalk 旁观转发：state 7 的地面布局转一条行走记录（目的地 (tx, tz)、
// 朝向＝位移方向）；轻功布局是腾空移动，转本人回显的那一条物理记录（目的地＝上报的三维点、速度＝
// 上报速度、rotate 0、标志位＝客户端的移动 id），不按地面布局读它（那会把目标高度当目的地、
// 水平坐标当速度）。2026-12-18 订正：此前轻功布局零帧——旁观者眼里放轻功的人不动的来由。
func TestPresenceRelaysQingGongLayoutWalk(t *testing.T) {
	s, a, b := presencePair(t)
	// 样本帧在 (741, 1070) 一带：甲乙都挪到那里再进场（视口 50 米内，进场即互见）。
	a.roleState.Position = [4]float64{741.8416, 10.1337, 1070.4662, 3.14}
	b.roleState.Position = [4]float64{745, 10, 1072, 2}
	s.presenceEnter(a)
	s.presenceEnter(b)
	// 对照：地面行走帧转一条 0x21（目的地 (tx, tz)、朝向＝位移方向）。
	ground := cardCapture(t, b, func() { s.handleMovementUpload(a, qgAnchorUpload(qgAnchorGroundFrame)) })
	if len(ground) != 1 || ground[0][0] != 0x21 {
		t.Fatalf("地面行走帧应只转一条 0x21: %x", opOf(ground))
	}
	got := presenceEntry(t, ground[0], presenceIDA).dest
	want := [4]float32{753.014, 10.1337, 1074.8452, float32(math.Atan2(753.014-741.8416, 1074.8452-1070.4662))}
	for i, name := range []string{"DestX", "DestY", "DestZ", "DestOrient"} {
		if diff := float64(got[i]) - float64(want[i]); diff > 1e-3 || diff < -1e-3 {
			t.Fatalf("行走记录 %s = %.4f, want %.4f", name, got[i], want[i])
		}
	}
	// 轻功布局：一条物理记录——目的地＝上报的三维点、速度＝上报速度、rotate 0、角度取玩家朝向
	//（上一条地面行走的方向）、标志位＝移动 id 17668。
	air := cardCapture(t, b, func() { s.handleMovementUpload(a, qgAnchorUpload(qgAnchorAirFrame)) })
	if len(air) != 1 || air[0][0] != 0x21 {
		t.Fatalf("轻功布局位移帧应转一条 0x21 物理记录: %x", opOf(air))
	}
	e := presenceEntry(t, air[0], presenceIDA)
	if [3]float32(e.dest[:3]) != [3]float32{740.5354, 32.0895, 986.7233} || e.speed != 8.1909 || e.rotate != 0 || e.flags != 17668 {
		t.Fatalf("轻功布局记录=%+v", e)
	}
	if diff := float64(e.dest[3]) - float64(want[3]); diff > 1e-3 || diff < -1e-3 {
		t.Fatalf("轻功布局记录 DestOrient = %.4f, want %.4f（玩家朝向）", e.dest[3], want[3])
	}
	if a.roleState.Position != [4]float64{740.4697, 27.0895, 1027.9508, 3.14} {
		t.Fatalf("轻功帧坐标应收编: %v", a.roleState.Position)
	}
}

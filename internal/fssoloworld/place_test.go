package fssoloworld

// place_test.go 风水宝地（place.go）：判定规则、三个重算时点的帧序（对官服帧：暮色 362.026 /
// 2642.857、任务-入门 1703.184 / 1823.223 / 1883.207）、速度与演武转化量的加成、GM。

import (
	"encoding/binary"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/placedata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// fakeCity 城内假件：minX ≤ x < maxX 算城内。
type fakeCity struct{ minX, maxX float64 }

func (c *fakeCity) In(x, _ float64) bool { return x >= c.minX && x < c.maxX }
func (c *fakeCity) Zones() int           { return 3 }

// placeSpeedTable 仓内加成表的刻度（需求表：较适合 10 / 最适合 20 / 市 −8）。
func placeSpeedTable() *placedata.Table {
	table := placedata.DefaultTable()
	rows := map[int32][7]int32{
		1: {10, 10, 10, 10, 20, 0, 0}, 2: {0, 10, 10, 0, 0, 20, 0}, 3: {20, 0, 20, 0, 10, 10, 10},
		4: {10, 0, 0, 10, 0, 0, 20}, 5: {0, 20, 0, 20, 10, 10, 10}, 6: {-8, -8, -8, -8, -8, -8, -8},
	}
	for place, row := range rows {
		for i, v := range row {
			table.Add[place][i+1] = v
		}
	}
	return table
}

// placeSceneOf 测试场景：place_t 里水标记在原点、山标记压在上方 80 米、林标记在西边 500 米，
// 城内假件 100 ≤ x < 300；clone_t 是禁地；其余场景什么都没有。
func placeSceneOf(dir string) *scenePlaces {
	switch strings.ToLower(dir) {
	case "place_t":
		return &scenePlaces{markers: []placedata.Marker{
			{X: 0, Y: 0, Z: 0, Radius: 30, Place: placedata.PlaceShui},
			{X: 0, Y: 80, Z: 0, Radius: 30, Place: placedata.PlaceShan},
			{X: -500, Y: 0, Z: 0, Radius: 30, Place: placedata.PlaceLin},
		}, city: &fakeCity{minX: 100, maxX: 300}}
	case "clone_t":
		return &scenePlaces{clone: true}
	}
	return &scenePlaces{}
}

// placeFixture 主修炼位＝测试书 ng_fixture_001（不在曲线表 → 回退 200 / 分钟），五行阴柔
// （水 × 阴柔＝20、洞 / 雪 × 阴柔＝10、山 / 林 × 阴柔＝0、市 −8）。
type placeFixture struct {
	*itemUseFixture
}

const placeBaseSpeed = 200

func newPlaceFixture(t *testing.T) *placeFixture {
	t.Helper()
	f := newItemUseFixture(t)
	f.s.placeTable = placeSpeedTable()
	f.s.placeResolve = placeSceneOf
	st := &f.pl.roleState
	st.NeiGong = []rolestate.NeiGongBook{{
		ConfigID: "ng_fixture_001", StaticData: 0, ItemType: 1100,
		Level: 1, MaxLevel: 3, Total: 20000, MaxPower: 100, WuXing: 6,
	}}
	st.FacultyName, st.Faculty = "ng_fixture_001", 1_000_000
	return &placeFixture{f}
}

// enter 把玩家放进某个场景的某个位置（只改簿记，不走进场链）。
func (f *placeFixture) enter(scene string, x, y, z float64) {
	f.pl.npcMu.Lock()
	f.pl.npcScene = scene
	f.pl.npcMu.Unlock()
	f.pl.roleState.Position = [4]float64{x, y, z, 0}
}

// cultivate 置成普通内修进行中（速度按当前宝地取，时钟从现在起算）。
func (f *placeFixture) cultivate() {
	st := &f.pl.roleState
	st.FacultyState, st.FacultyStyle = facultyStateConvert, facultyStyleNormal
	st.FacultyFillSpeed = f.s.facultySpeedOf(st, st.FacultyName)
	st.FacultyLastAdvance = time.Now()
}

// placeFrame 单属性 0x10 帧的属性名与值（数值 / 串）；不是单属性帧 ok=false。
func placeFrame(frame []byte) (name string, num int32, text string, ok bool) {
	if len(frame) < 14 || frame[0] != 0x10 || frame[1] == 1 {
		return "", 0, "", false
	}
	if count := int(binary.LittleEndian.Uint16(frame[10:])); count != 1 {
		return "", 0, "", false
	}
	entry, known := clientdata.PropertyByIndex(int(binary.LittleEndian.Uint16(frame[12:])))
	if !known || len(frame) < 18 {
		return "", 0, "", false
	}
	switch entry.Type {
	case clientdata.WireInt32:
		return entry.Name, int32(binary.LittleEndian.Uint32(frame[14:])), "", true
	case clientdata.WireString:
		n := int(binary.LittleEndian.Uint32(frame[14:]))
		if len(frame) < 18+n {
			return "", 0, "", false
		}
		return entry.Name, 0, strings.TrimRight(string(frame[18:18+n]), "\x00"), true
	}
	return entry.Name, 0, "", false
}

// wantPlaceFrame 断言一帧是某个单属性帧（数值形 / 串形）。
func wantPlaceFrame(t *testing.T, frame []byte, wantName string, wantNum int32, wantText string) {
	t.Helper()
	name, num, text, ok := placeFrame(frame)
	if !ok || name != wantName || num != wantNum || text != wantText {
		t.Fatalf("单属性帧 = (%q, %d, %q, ok=%v)，要 (%q, %d, %q)", name, num, text, ok, wantName, wantNum, wantText)
	}
}

// TestPlaceOfRules 判定规则：标记（三维、取最近）> 禁地 > 城内 > 无。
func TestPlaceOfRules(t *testing.T) {
	sp := placeSceneOf("place_t")
	cases := []struct {
		name       string
		sp         *scenePlaces
		clonePlace int32
		x, y, z    float64
		want       int32
	}{
		{"标记内", sp, 3, 0, 0, 0, placedata.PlaceShui},
		{"半径边线 30 米算在内", sp, 3, 30, 0, 0, placedata.PlaceShui},
		{"出了半径", sp, 3, 30.01, 0, 0, placedata.PlaceNone},
		{"压在上方的山：只看水平会误判成山", sp, 3, 0, 55, 0, placedata.PlaceShan},
		{"压在上方的山：水边正下方不是山", sp, 3, 0, 0, 0, placedata.PlaceShui},
		{"山的半径外", sp, 3, 0, 45, 0, placedata.PlaceNone},
		{"城内（100 ≤ x < 300）没有标记", sp, 3, 200, 0, 0, placedata.PlaceShi},
		{"城外", sp, 3, 50, 0, 0, placedata.PlaceNone},
		{"城东缘之外", sp, 3, 300, 0, 0, placedata.PlaceNone},
		{"禁地整个场景算洞", placeSceneOf("clone_t"), 3, 0, 0, 0, placedata.PlaceDong},
		{"禁地缺省位号为 0＝不判", placeSceneOf("clone_t"), 0, 0, 0, 0, placedata.PlaceNone},
		{"没有数据面的场景", nil, 3, 0, 0, 0, placedata.PlaceNone},
	}
	for _, tc := range cases {
		if got := placeOf(tc.sp, tc.clonePlace, tc.x, tc.y, tc.z); got != tc.want {
			t.Fatalf("%s: placeOf = %d，要 %d", tc.name, got, tc.want)
		}
	}
	// 两个标记范围重叠：取圆心最近的；圆心等距取先装载的那个。
	overlap := &scenePlaces{markers: []placedata.Marker{
		{X: 0, Radius: 30, Place: placedata.PlaceShui}, {X: 40, Radius: 30, Place: placedata.PlaceLin},
	}}
	for x, want := range map[float64]int32{10: placedata.PlaceShui, 25: placedata.PlaceLin, 19.9: placedata.PlaceShui, 20.1: placedata.PlaceLin, 20: placedata.PlaceShui} {
		if got := placeOf(overlap, 3, x, 0, 0); got != want {
			t.Fatalf("重叠处 x=%v: placeOf = %d，要 %d", x, got, want)
		}
	}
	// 禁地里真有标记时标记优先。
	clone := &scenePlaces{clone: true, markers: []placedata.Marker{{X: 0, Radius: 30, Place: placedata.PlaceXue}}}
	if got := placeOf(clone, 3, 0, 0, 0); got != placedata.PlaceXue {
		t.Fatalf("禁地里的标记: %d，要 5（雪）", got)
	}
}

// TestPlaceRefreshFrames 变了才推 CurPlaceList；FillSpeed 跟不跟按官服帧：结算 / 到期时点只在
// 速度数值变了才推（任务-入门 1883.207 带、1703.184 / 1823.223 不带）；内修开始的应答头
// 数值相同也推（暮色 362.026）。
func TestPlaceRefreshFrames(t *testing.T) {
	f := newPlaceFixture(t)
	st := &f.pl.roleState
	// 空闲：只推 CurPlaceList，速度不碰。
	f.enter("place_t", 0, 0, 0)
	if !f.s.placeRefresh(f.pl, false) {
		t.Fatal("走进水宝地应判为变了")
	}
	got := f.take()
	if len(got) != 1 || st.CurPlace != placedata.PlaceShui || st.FacultyFillSpeed != 0 {
		t.Fatalf("空闲时下发 %d 帧 CurPlace=%d speed=%d，要 1 帧 / 2 / 0", len(got), st.CurPlace, st.FacultyFillSpeed)
	}
	wantPlaceFrame(t, got[0], "CurPlaceList", 0, "2")
	// 没变不推。
	if f.s.placeRefresh(f.pl, false) || len(f.take()) != 0 {
		t.Fatal("宝地没变不该下发")
	}
	// 普通内修中：水 × 阴柔＝20 → 240。
	f.cultivate()
	if st.FacultyFillSpeed != 240 {
		t.Fatalf("水宝地里速度 = %d，要 240", st.FacultyFillSpeed)
	}
	// 走到城外（无）：CurPlaceList → FillSpeed=200。
	f.enter("place_t", 50, 0, 0)
	f.s.placeRefresh(f.pl, false)
	got = f.take()
	if len(got) != 2 {
		t.Fatalf("出宝地应两帧，得 %d", len(got))
	}
	wantPlaceFrame(t, got[0], "CurPlaceList", 0, "")
	wantPlaceFrame(t, got[1], "FillSpeed", placeBaseSpeed, "")
	// 进「市」（−8 → 184）：两帧。
	f.enter("place_t", 200, 0, 0)
	f.s.placeRefresh(f.pl, false)
	got = f.take()
	if len(got) != 2 {
		t.Fatalf("进城应两帧，得 %d", len(got))
	}
	wantPlaceFrame(t, got[0], "CurPlaceList", 0, "6")
	wantPlaceFrame(t, got[1], "FillSpeed", 184, "")
	// 「市」→ 山：速度 184 → 200 变了，带 FillSpeed。
	f.enter("place_t", 0, 80, 0)
	f.s.placeRefresh(f.pl, false)
	got = f.take()
	if len(got) != 2 {
		t.Fatalf("市 → 山应两帧，得 %d", len(got))
	}
	wantPlaceFrame(t, got[0], "CurPlaceList", 0, "1")
	wantPlaceFrame(t, got[1], "FillSpeed", placeBaseSpeed, "")
	// 山 → 林：速度 200 没变——结算 / 到期时点不带 FillSpeed（官服 1823.223）。
	f.enter("place_t", -500, 0, 0)
	f.s.placeRefresh(f.pl, false)
	got = f.take()
	if len(got) != 1 {
		t.Fatalf("山 → 林速度没变应一帧，得 %d", len(got))
	}
	wantPlaceFrame(t, got[0], "CurPlaceList", 0, "4")
	// 同一处变化发生内修开始的应答头：FillSpeed 数值相同也推（官服暮色 362.026）。
	f.enter("place_t", 0, 80, 0)
	f.s.placeApply(f.pl, placedata.PlaceShan, true)
	got = f.take()
	if len(got) != 2 {
		t.Fatalf("内修开始应答头应两帧，得 %d", len(got))
	}
	wantPlaceFrame(t, got[0], "CurPlaceList", 0, "1")
	wantPlaceFrame(t, got[1], "FillSpeed", placeBaseSpeed, "")
}

// TestFacultyTickPlaceBeforeSettlement 结算到期的那一拍先重算宝地（官服暮色 2642.857：
// CurPlaceList → FillSpeed → 结算批，且这一拍就按新速度结算）；没到期时位移不触发。
func TestFacultyTickPlaceBeforeSettlement(t *testing.T) {
	f := newPlaceFixture(t)
	st := &f.pl.roleState
	f.enter("place_t", 500, 0, 0)
	f.cultivate()
	f.take()
	// 走进水宝地，但离整分钟还早：这一拍什么都不发。
	f.enter("place_t", 0, 0, 0)
	st.FacultyLastAdvance = time.Now().Add(-30 * time.Second)
	f.s.facultyTick()
	if got := f.take(); len(got) != 0 || st.CurPlace != 0 || st.FacultyFillSpeed != placeBaseSpeed {
		t.Fatalf("没到期不该重算：帧 %d CurPlace=%d speed=%d", len(got), st.CurPlace, st.FacultyFillSpeed)
	}
	// 到期：CurPlaceList → FillSpeed → 资源批 → [View43,行]，结算量＝新速度 240。
	st.FacultyLastAdvance = time.Now().Add(-time.Minute)
	f.s.facultyTick()
	got := f.take()
	wantOutline(t, got, "P", "P", "P", "V")
	wantPlaceFrame(t, got[0], "CurPlaceList", 0, "2")
	wantPlaceFrame(t, got[1], "FillSpeed", 240, "")
	if p := facultyProps(got[2]); p["CurFillValue"] != 240 || p["FillSpeed"] != 240 || p["Faculty"] != 1_000_000-240 {
		t.Fatalf("结算资源批 = %v，要 CurFillValue=240 FillSpeed=240 Faculty=999760", p)
	}
	if st.NeiGong[0].Fill != 240 || st.Faculty != 1_000_000-240 || st.CurPlace != placedata.PlaceShui {
		t.Fatalf("结算落点: fill=%d faculty=%d place=%d，要 240/999760/2", st.NeiGong[0].Fill, st.Faculty, st.CurPlace)
	}
	// 下一拍没到期：照旧不动。
	f.s.facultyTick()
	if len(f.take()) != 0 {
		t.Fatal("没到期不该再发")
	}
}

// TestPlaceExpireAfterEntry 进场满一分钟到期纠正旧值（不在修的玩家也到点）；没排 / 没到不动；
// 到过一次就清。
func TestPlaceExpireAfterEntry(t *testing.T) {
	f := newPlaceFixture(t)
	st := &f.pl.roleState
	f.enter("place_t", 0, 0, 0)
	saves := 0
	prev := roleSaveObserver
	roleSaveObserver = func([]byte) { saves++ }
	t.Cleanup(func() { roleSaveObserver = prev })
	now := time.Now()
	f.s.placeExpire(f.pl, now.Add(time.Hour))
	if got := f.take(); len(got) != 0 || st.CurPlace != 0 || saves != 0 {
		t.Fatalf("没排到期不该动：帧 %d CurPlace=%d 存档 %d", len(got), st.CurPlace, saves)
	}
	f.pl.placeFixAt = now.Add(placeFixDelay)
	f.s.placeExpire(f.pl, now.Add(placeFixDelay-time.Second))
	if got := f.take(); len(got) != 0 || st.CurPlace != 0 || saves != 0 {
		t.Fatalf("没到一分钟不该动：帧 %d CurPlace=%d 存档 %d", len(got), st.CurPlace, saves)
	}
	f.s.placeExpire(f.pl, now.Add(placeFixDelay))
	got := f.take()
	if len(got) != 1 || st.CurPlace != placedata.PlaceShui || saves != 1 {
		t.Fatalf("到期应纠正成一帧 CurPlaceList 并存一次档：帧 %d CurPlace=%d 存档 %d", len(got), st.CurPlace, saves)
	}
	wantPlaceFrame(t, got[0], "CurPlaceList", 0, "2")
	if !f.pl.placeFixAt.IsZero() {
		t.Fatal("到期后应清掉排程")
	}
	// 纠正后宝地没变的到期（比如 GM 又把值改回去了）：不存档。
	st.CurPlace = placedata.PlaceShui
	f.pl.placeFixAt = time.Now().Add(-time.Second)
	f.s.placeExpire(f.pl, time.Now())
	if got := f.take(); len(got) != 0 || saves != 1 {
		t.Fatalf("到期但宝地没变不该下发 / 存档：帧 %d 存档 %d", len(got), saves)
	}
	// facultyTick 每秒带着查：排程在过去就纠正。
	st.CurPlace = 0
	f.enter("clone_t", 0, 0, 0)
	f.pl.placeFixAt = time.Now().Add(-time.Second)
	f.s.facultyTick()
	got = f.take()
	if len(got) != 1 || st.CurPlace != placedata.PlaceDong {
		t.Fatalf("禁地到期应纠正成洞：帧 %d CurPlace=%d", len(got), st.CurPlace)
	}
	wantPlaceFrame(t, got[0], "CurPlaceList", 0, "3")
}

// TestSceneEnterArmsPlaceFix 进场簿记里排上一分钟后的到期纠正；进场那一刻不重算（带着
// 上一场景的旧值——用户裁决）。
func TestSceneEnterArmsPlaceFix(t *testing.T) {
	f := newPlaceFixture(t)
	st := &f.pl.roleState
	st.CurPlace = placedata.PlaceShi // 上一场景（城里）带过来的旧值
	before := time.Now()
	f.s.sceneNPCEnter(f.pl, "place_t", [4]float64{0, 0, 0, 0})
	f.pl.npcMu.Lock()
	fixAt := f.pl.placeFixAt
	f.pl.npcMu.Unlock()
	if fixAt.Before(before.Add(placeFixDelay-time.Second)) || fixAt.After(time.Now().Add(placeFixDelay+time.Second)) {
		t.Fatalf("进场后的到期时刻 %s 不在进场后一分钟附近（%s 起）", fixAt.Format("15:04:05.000"), before.Format("15:04:05.000"))
	}
	f.take()
	if st.CurPlace != placedata.PlaceShi {
		t.Fatalf("进场那一刻不该重算：CurPlace=%d，要 6", st.CurPlace)
	}
	// 到点纠正成人所在的（水）。
	f.pl.npcMu.Lock()
	f.pl.placeFixAt = time.Now().Add(-time.Second)
	f.pl.npcMu.Unlock()
	f.s.facultyTick()
	got := f.take()
	if len(got) != 1 || st.CurPlace != placedata.PlaceShui {
		t.Fatalf("进场到期应纠正：帧 %d CurPlace=%d", len(got), st.CurPlace)
	}
	wantPlaceFrame(t, got[0], "CurPlaceList", 0, "2")
	// 再进一次场（切图）：重新排。
	f.s.sceneNPCEnter(f.pl, "clone_t", [4]float64{0, 0, 0, 0})
	f.pl.npcMu.Lock()
	fixAt = f.pl.placeFixAt
	f.pl.npcMu.Unlock()
	f.take()
	if time.Until(fixAt) < placeFixDelay-time.Second {
		t.Fatalf("切图后应重新排一分钟：还有 %s 到期", time.Until(fixAt))
	}
}

// TestFacultyBeginRefreshesPlace 普通内修开始时重算：变了就是应答的头两帧 CurPlaceList →
// FillSpeed（官服暮色 362.026，旧的「市」带进禁地后在这里纠正）；没变不发（任务-入门 914.743）。
func TestFacultyBeginRefreshesPlace(t *testing.T) {
	f := newPlaceFixture(t)
	st := &f.pl.roleState
	st.CurPlace = placedata.PlaceShi // 上一场景带过来的旧值
	f.enter("place_t", 500, 0, 0)
	f.s.dispatchCustom(f.pl, customMsg(1006, customInt(11)))
	got := f.take()
	wantOutline(t, got, "P", "P", "m191 13 0", "m191 23 0", "P", "m1 1 '8044' 'ng_fixture_001' 2", "m191 12 0")
	wantPlaceFrame(t, got[0], "CurPlaceList", 0, "")
	wantPlaceFrame(t, got[1], "FillSpeed", placeBaseSpeed, "")
	if st.CurPlace != 0 || st.FacultyFillSpeed != placeBaseSpeed || st.FacultyState != facultyStateConvert {
		t.Fatalf("开始后: place=%d speed=%d state=%d", st.CurPlace, st.FacultyFillSpeed, st.FacultyState)
	}
	// 宝地没变：应答里没有这两帧。
	f.s.dispatchCustom(f.pl, customMsg(1006, customInt(12)))
	f.take()
	f.s.dispatchCustom(f.pl, customMsg(1006, customInt(11)))
	wantOutline(t, f.take(), "m191 13 0", "m191 23 0", "P", "m1 1 '8044' 'ng_fixture_001' 2", "m191 12 0")
}

// TestFacultySpeedPlaceBonus 速度加成按主修炼位武学的五行查表、向下取整：阴柔 × 水 +20%、
// 阴柔 × 洞 / 雪 +10%、市 −8%（需求表刻度）；真数据下坐忘功（ng_jh_001 阴柔，表速 172）
// 水 206 / 洞 189 / 市 158（官服按客户端表刻度是 180——机制同、刻度不同）。
func TestFacultySpeedPlaceBonus(t *testing.T) {
	f := newPlaceFixture(t)
	st := &f.pl.roleState
	for place, want := range map[int32]int32{0: 200, 1: 200, 2: 240, 3: 220, 4: 200, 5: 220, 6: 184} {
		st.CurPlace = place
		if got := f.s.facultySpeedOf(st, st.FacultyName); got != want {
			t.Fatalf("宝地 %d: 速度 = %d，要 %d", place, got, want)
		}
	}
	if got := facultyScaleByPlace(172, 20); got != 206 {
		t.Fatalf("172 × 1.2 = %d，要 206（向下取整）", got)
	}
	if got := facultyScaleByPlace(172, 10); got != 189 {
		t.Fatalf("172 × 1.1 = %d，要 189（向下取整）", got)
	}
	if got := facultyScaleByPlace(172, 5); got != 180 {
		t.Fatalf("172 × 1.05 = %d，要 180（官服帧的数）", got)
	}
	if got := facultyScaleByPlace(172, -8); got != 158 {
		t.Fatalf("172 × 0.92 = %d，要 158", got)
	}
	if got := facultyScaleByPlace(172, 0); got != 172 {
		t.Fatalf("加成 0 应原样: %d", got)
	}
	// 五行按主修炼位武学取，不看运行内功（官服暮色样本：主修招式阴、运行内功阴柔，洞里
	// 180 对的是主修位）：运行内功换成「刚」的书，水 × 阴柔照旧 240。
	st.CurNeiGong = "ng_other"
	st.NeiGong = append(st.NeiGong, rolestate.NeiGongBook{ConfigID: "ng_other", Level: 1, MaxLevel: 3, Total: 20000, WuXing: 1})
	st.CurPlace = placedata.PlaceShui
	if got := f.s.facultySpeedOf(st, st.FacultyName); got != 240 {
		t.Fatalf("运行内功为刚时在水里速度 = %d，要 240（按主修炼位阴柔）", got)
	}
	st.NeiGong = st.NeiGong[:1]
	// 真数据：坐忘功 ng_jh_001 阴柔、表速 172。
	catalog := f.s.neiGongCatalogOf()
	if speed, ok := catalog.LevelSpeed("ng_jh_001", 1); !ok || speed != 172 || catalog.WuXingOf("ng_jh_001") != 6 {
		t.Skipf("曲线表 / 五行表里没有 ng_jh_001 1 层（speed=%v ok=%v wuxing=%d）", speed, ok, catalog.WuXingOf("ng_jh_001"))
	}
	st.NeiGong = []rolestate.NeiGongBook{{ConfigID: "ng_jh_001", StaticData: 1, ItemType: 1002, Level: 1, MaxLevel: 36, Total: 750, WuXing: 6}}
	st.FacultyName = "ng_jh_001"
	for place, want := range map[int32]int32{0: 172, 2: 206, 3: 189, 5: 189, 6: 158} {
		st.CurPlace = place
		if got := f.s.facultySpeedOf(st, st.FacultyName); got != want {
			t.Fatalf("坐忘功 宝地 %d: 速度 = %d，要 %d", place, got, want)
		}
	}
	// 客户端提示档（form_tips_faculty.lua refresh_speed：不到表速 缓慢 / 相等 普通 / 不到 1.14 倍
	// 稍快 / 不到 2 倍 较快）：市 → 缓慢、较适合 → 稍快、最适合 → 较快。
	for place, tier := range map[int32]string{placedata.PlaceShi: "缓慢", placedata.PlaceDong: "稍快", placedata.PlaceShui: "较快"} {
		st.CurPlace = place
		speed := float64(f.s.facultySpeedOf(st, st.FacultyName))
		ratio := speed / 172
		got := "极快"
		switch {
		case ratio < 1:
			got = "缓慢"
		case ratio == 1:
			got = "普通"
		case ratio < 1.14:
			got = "稍快"
		case ratio < 2:
			got = "较快"
		}
		if got != tier {
			t.Fatalf("坐忘功在宝地 %d：速度 %g＝表速的 %.3f 倍，客户端会显示「%s」，要「%s」", place, speed, ratio, got, tier)
		}
	}
}

// TestActGainPlaceBonus 演武选卡的修为转化量乘地点加成（用户裁决：演武吃；官服无样本——
// 推定）：卡面 130 × 随机 1：水 × 阴柔 +20% → 156、市 −8% → 119（向下取整）、无宝地 → 130。
func TestActGainPlaceBonus(t *testing.T) {
	s, pl, frames := newActFixture(t)
	fixActRoll(t, 1)
	fixActRatio(t, 1000)
	s.placeTable = placeSpeedTable()
	s.placeResolve = placeSceneOf
	pl.npcMu.Lock()
	pl.npcScene = "place_t"
	pl.npcMu.Unlock()
	pl.roleState.Position = [4]float64{0, 0, 0, 0} // 人站在水宝地里
	st := &pl.roleState
	for _, tc := range []struct {
		place int32
		want  string
	}{
		{placedata.PlaceShui, "156"}, {placedata.PlaceShi, "119"}, {placedata.PlaceNone, "130"},
	} {
		st.CurPlace = tc.place
		startAct(t, s, pl, frames)
		st.Money, st.Faculty = 36688, 98681
		payCard(s, pl, 2, 1)
		wantOutline(t, *frames, "P", "P", "P", "V", "P",
			"m1 1 '8043' 'ng_act_001' "+tc.want, "m1 1 '8046' 1430", "m191 24 "+tc.want)
		if p := facultyProps((*frames)[4]); p["CurFillValue"] != float64(st.NeiGong[0].Fill) {
			t.Fatalf("宝地 %d：进度面 %v 与书行进度 %d 不一致", tc.place, p, st.NeiGong[0].Fill)
		}
		// 演武进行中宝地变了（到期纠正）：只推 CurPlaceList，FillSpeed 保持 0（演武态没有内修速度）。
		if tc.place == placedata.PlaceShui {
			*frames = nil
			st.CurPlace = placedata.PlaceDong
			if !s.placeRefresh(pl, false) {
				t.Fatal("演武中到期纠正应判为变了")
			}
			wantOutline(t, *frames, "P")
			wantPlaceFrame(t, (*frames)[0], "CurPlaceList", 0, "2")
			if st.FacultyFillSpeed != 0 || st.FacultyStyle != facultyStyleAct {
				t.Fatalf("演武中重算后 speed=%d style=%d，要 0 / 演武", st.FacultyFillSpeed, st.FacultyStyle)
			}
		}
		// 演武开始不重算宝地：玩家站在哪都按存的值加成。
		s.dispatchCustom(pl, customMsg(1006, customInt(22), customDouble(0)))
		*frames = nil
		st.NeiGong[0].Fill = 0
	}
	if gain := s.facultyPlaceGain(pl, 7); gain != 7 {
		t.Fatalf("无宝地 7 → %d，要 7", gain)
	}
	st.CurPlace = placedata.PlaceShui
	if gain := s.facultyPlaceGain(pl, 7); gain != 8 {
		t.Fatalf("水 7 × 1.2 → %d，要 8（向下取整）", gain)
	}
	st.CurPlace = placedata.PlaceShi
	if gain := s.facultyPlaceGain(pl, 7); gain != 6 {
		t.Fatalf("市 7 × 0.92 → %d，要 6", gain)
	}
	if gain := s.facultyPlaceGain(pl, 1); gain != 1 {
		t.Fatalf("保底 1：得 %d", gain)
	}
}

// TestGMPlace gm place 读数 / 钉住 / 解除；gm state 带 place 读数。
func TestGMPlace(t *testing.T) {
	f := newPlaceFixture(t)
	st := &f.pl.roleState
	ask := func(fields ...string) string {
		t.Helper()
		nc, peer := net.Pipe()
		defer peer.Close()
		go func() {
			// 分发器给的 fields 是 [子命令, who, 参数…]。
			f.s.gmPlaceCommand(nc, f.pl, "测试侠", append([]string{"place", "测试侠"}, fields...))
			nc.Close()
		}()
		var sb strings.Builder
		go func() { io.Copy(&sb, peer) }()
		time.Sleep(30 * time.Millisecond)
		nc.Close()
		time.Sleep(10 * time.Millisecond)
		return sb.String()
	}
	f.enter("place_t", 500, 0, 0)
	if out := ask(); !strings.Contains(out, "place=0无 scene=place_t markers=3 clone=false cityZones=3 add=0% speed=0 pin=auto") {
		t.Fatalf("读数异常: %q", out)
	}
	f.enter("place_t", 0, 0, 0)
	if out := ask(); !strings.Contains(out, "place=0无 scene=place_t markers=3") {
		t.Fatalf("读数异常（没重算时还是旧值）: %q", out)
	}
	if out := ask("2"); !strings.Contains(out, "钉住 2水") || !strings.Contains(out, "place=2水 scene=place_t") {
		t.Fatalf("钉住异常: %q", out)
	}
	wantPlaceFrame(t, f.take()[0], "CurPlaceList", 0, "2")
	if st.CurPlace != placedata.PlaceShui || f.pl.placePin == nil || *f.pl.placePin != 2 {
		t.Fatalf("钉住落点: place=%d pin=%v", st.CurPlace, f.pl.placePin)
	}
	if out := ask(); !strings.Contains(out, " pin=2") {
		t.Fatalf("读数应带 pin=2: %q", out)
	}
	// 钉住优先于位置：改钉在「洞」，人站在水宝地里，到期纠正 / 内修开始那一刻重算还是洞、不下发。
	if out := ask("3"); !strings.Contains(out, "钉住 3洞") {
		t.Fatalf("改钉异常: %q", out)
	}
	f.take()
	if f.s.placeRefresh(f.pl, false) || f.s.placeRefresh(f.pl, true) || len(f.take()) != 0 || st.CurPlace != placedata.PlaceDong {
		t.Fatalf("钉住后重算应仍是钉住的值: place=%d", st.CurPlace)
	}
	ask("2")
	f.take()
	// 解除：按位置判——人还在水宝地里，所以不变、不下发。
	if out := ask("auto"); !strings.Contains(out, "解除钉住，按位置判") || !strings.Contains(out, "place=2水") {
		t.Fatalf("解除异常: %q", out)
	}
	if f.pl.placePin != nil || len(f.take()) != 0 {
		t.Fatal("解除后应回到按位置判、宝地没变不下发")
	}
	// 钉在山再解除：人已走到城外 → 纠正成一帧。
	f.enter("place_t", 50, 0, 0)
	ask("1")
	wantPlaceFrame(t, f.take()[0], "CurPlaceList", 0, "1")
	ask("auto")
	got := f.take()
	if len(got) != 1 || st.CurPlace != 0 {
		t.Fatalf("解除后应纠正成无：帧 %d place=%d", len(got), st.CurPlace)
	}
	wantPlaceFrame(t, got[0], "CurPlaceList", 0, "")
	if out := ask("9"); !strings.Contains(out, "usage") {
		t.Fatalf("越界应回用法: %q", out)
	}
	// gm state：place 读数紧跟坐标。
	nc, peer := net.Pipe()
	go func() {
		f.s.gmStateCommand(nc, f.pl)
		nc.Close()
	}()
	state, _ := io.ReadAll(peer)
	peer.Close()
	if !strings.Contains(string(state), "place=-") {
		t.Fatalf("gm state 应带 place=-: %q", state)
	}
}

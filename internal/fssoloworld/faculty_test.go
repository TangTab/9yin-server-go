package fssoloworld

// faculty_test.go 修炼族（C2S 1006）+ 历练层 tick + 潜能赎回（C2S 235）
// 单测：选书/开始/停的应答帧序、整分钟结算与升级拍（层顶值先行、余量丢弃、
// 即停修、m191 13/23/14）、100s 步进累积/转化、询价；玩家进度面
//（CurFillValue 等）随资源批下发、曲线表速度 172 与修为等额消耗、自动停修
// 通知。演武见 facultyact_test.go。

import (
	"encoding/binary"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// newFacultyFixture 在线玩家 + 帧捕获（itemUseFixture 同款观察缝）。
func newFacultyFixture(t *testing.T) (*Server, *Player) {
	t.Helper()
	s, pl := newCustomTestServer(t)
	pl.State = PlOnline
	return s, pl
}

// facultyBook 测试书：ng_fixture_001（不在 StarterSet/曲线表——Total 走
// 自然曲线 +200，断言确定；StaticData=0 无 varprop 档）。槽位 = 末行。
func facultyBook() rolestate.NeiGongBook {
	return rolestate.NeiGongBook{
		ConfigID: "ng_fixture_001", StaticData: 0, ItemType: 1100,
		Level: 1, MaxLevel: 3, Total: 200, MaxPower: 100,
	}
}

// facultyOutline 帧流摘要：0x1E → "m<号> <值>…"（窄串带单引号、其余类型
// 记 #型），视图行 0x10（isView=1）→ V，玩家对象 0x10 → P。官服抓包的
// 解码输出（tmp/faculty/tl.py）同款读法。
func facultyOutline(frames [][]byte) []string {
	out := make([]string, 0, len(frames))
	for _, f := range frames {
		switch {
		case len(f) > 0 && f[0] == 0x1E:
			msg, err := entergen.ParseCustomMessage(f)
			if err != nil || len(msg.Values) == 0 {
				out = append(out, "m?")
				continue
			}
			parts := []string{"m" + facultyValueText(msg.Values[0])}
			for _, v := range msg.Values[1:] {
				parts = append(parts, facultyValueText(v))
			}
			out = append(out, strings.Join(parts, " "))
		case len(f) > 12 && f[0] == 0x10 && f[1] == 1:
			out = append(out, "V")
		case len(f) > 12 && f[0] == 0x10:
			out = append(out, "P")
		default:
			out = append(out, "x")
		}
	}
	return out
}

func facultyValueText(v entergen.CustomInboundValue) string {
	switch v.Type {
	case 2:
		return strconv.FormatInt(int64(v.Int32), 10)
	case 3:
		return strconv.FormatInt(v.Int64, 10)
	case 6, 7:
		return "'" + v.Text + "'"
	default:
		return "#" + strconv.Itoa(int(v.Type))
	}
}

// facultyProps 0x10 帧的数值属性（按属性表线型解）。
func facultyProps(frame []byte) map[string]float64 {
	return decodePropertyFrame(frame, 10)
}

// wantOutline 断言整段帧序。
func wantOutline(t *testing.T, got [][]byte, want ...string) {
	t.Helper()
	out := facultyOutline(got)
	if strings.Join(out, " | ") != strings.Join(want, " | ") {
		t.Fatalf("帧序 = %s\n     want %s", strings.Join(out, " | "), strings.Join(want, " | "))
	}
}

// assertLevelUpTick 升级拍的帧序（官服 完整引导-女 t=847.442 同形）：[V 层顶
// 值] [P 进度面] [V 新层书行] [V 档位补充] …面板族（全是玩家单属性帧，帧数
// 随面板实现变）… m1 8006 → m98 861 → m24 xl_level_up → P 停修 → m191 13 →
// 23 → 14。返回（层顶值书行帧、新层书行帧、停修资源批）。
func assertLevelUpTick(t *testing.T, got [][]byte, configID string, newLevel int32) (top, fresh, stop []byte) {
	t.Helper()
	out := facultyOutline(got)
	tail := []string{"m1 1 '8006' '" + configID + "' " + strconv.Itoa(int(newLevel)), "m98 861", "m24 #8 40 'xl_level_up'", "P", "m191 13 0", "m191 23 0"}
	if len(out) < 4+len(tail)+2 {
		t.Fatalf("升级拍帧数 %d: %s", len(out), strings.Join(out, " | "))
	}
	if head := strings.Join(out[:4], " | "); head != "V | P | V | V" {
		t.Fatalf("升级拍前缀 = %s, want V | P | V | V（层顶值书行 → 进度面 → 新层书行 → 档位补充）", head)
	}
	for _, o := range out[4 : len(out)-len(tail)-1] {
		if o != "P" {
			t.Fatalf("升级拍面板族混入 %q: %s", o, strings.Join(out, " | "))
		}
	}
	end := out[len(out)-len(tail)-1:]
	if strings.Join(end[:len(tail)], " | ") != strings.Join(tail, " | ") || !strings.HasPrefix(end[len(tail)], "m191 14 ") {
		t.Fatalf("升级拍尾部 = %s\n     want %s | m191 14 <满层?>", strings.Join(end, " | "), strings.Join(tail, " | "))
	}
	return got[0], got[2], got[len(out)-4]
}

// TestFacultySelectAndBegin 选书 → 开始 → 停 的应答帧序（官服 任务-入门
// 868.203 选书、869.315 开始；停按官服升级停修形状 State=0/Style=0 →
// m191 13/23）。
func TestFacultySelectAndBegin(t *testing.T) {
	s, pl := newFacultyFixture(t)
	st := &pl.roleState
	st.NeiGong = append(st.NeiGong, facultyBook())
	slot := uint16(len(st.NeiGong))
	frames := captureFrames(t)
	s.dispatchCustom(pl, customMsg(1006, customInt(1), customStr("ng_fixture_001")))
	got := *frames
	// 选书：停修资源批 → m191 13/23 → [View43,行] 增量帧 → 资源批（FacultyName
	// ＋进度面）→ m191 1（客户端开内修面板）。
	wantOutline(t, got, "P", "m191 13 0", "m191 23 0", "V", "P", "m191 1 0")
	if got[3][1] != 1 {
		t.Fatalf("书行帧 isView=%d, want 1", got[3][1])
	}
	if obj, own := binary.LittleEndian.Uint32(got[3][2:]), binary.LittleEndian.Uint32(got[3][6:]); obj != 43 || own != uint32(slot) {
		t.Fatalf("书行帧 obj/own=%d/%d, want 43/%d", obj, own, slot)
	}
	if p := facultyProps(got[4]); p["CurLevel"] != 1 || p["CurFillValue"] != 0 || p["TotalFillValue"] != 200 ||
		p["FillSpeed"] != 0 || p["FacultyState"] != 0 || p["FacultyStyle"] != 0 {
		t.Fatalf("选书资源批进度面 = %v, want CurLevel=1 CurFillValue=0 TotalFillValue=200 FillSpeed=0 State=0 Style=0", p)
	}
	if !frameContains([][]byte{got[4]}, []byte("ng_fixture_001")) {
		t.Fatalf("选书资源批未携 FacultyName: %x", got[4])
	}
	if st.FacultyName != "ng_fixture_001" || st.FacultyStyle != facultyStyleNone {
		t.Fatalf("选书状态: name=%q style=%d", st.FacultyName, st.FacultyStyle)
	}
	// 开始：m191 13/23 → State=2/Style=1/FillSpeed → m1 8044（正在冲的层＝
	// 当前层+1）→ m191 12。
	*frames = nil
	s.dispatchCustom(pl, customMsg(1006, customInt(11)))
	got = *frames
	wantOutline(t, got, "m191 13 0", "m191 23 0", "P", "m1 1 '8044' 'ng_fixture_001' 2", "m191 12 0")
	if p := facultyProps(got[2]); p["FacultyState"] != 2 || p["FacultyStyle"] != 1 || p["FillSpeed"] != 200 || p["CurFillValue"] != 0 {
		t.Fatalf("begin 资源批 = %v, want State=2 Style=1 FillSpeed=200 CurFillValue=0", p)
	}
	if st.FacultyState != 2 || st.FacultyStyle != 1 || st.FacultyFillSpeed != 200 {
		t.Fatalf("begin 状态落点: %+v", st)
	}
	// 停：State=0/Style=0/FillSpeed=0 → m191 13/23。
	*frames = nil
	s.dispatchCustom(pl, customMsg(1006, customInt(12)))
	got = *frames
	wantOutline(t, got, "P", "m191 13 0", "m191 23 0")
	if p := facultyProps(got[0]); p["FacultyState"] != 0 || p["FacultyStyle"] != 0 || p["FillSpeed"] != 0 {
		t.Fatalf("exit 资源批 = %v, want State=0 Style=0 FillSpeed=0", p)
	}
	if st.FacultyState != 0 || st.FacultyFillSpeed != 0 || st.FacultyStyle != facultyStyleNone {
		t.Fatalf("exit 状态落点: %+v", st)
	}
}

// TestFacultyTickLevelUp 整分钟结算到层顶＝升级拍（官服 完整引导-女
// t=847.442）：书行帧＋玩家 CurFillValue 先推层顶值 → 升一层、余量丢弃
// （860→0）→ 升级簇 → 停修 State=0/Style=0 → m191 13/23/14；修为与 fill
// 等额扣。点「继续修炼」（m1006/11）从新一层 0 起步。
func TestFacultyTickLevelUp(t *testing.T) {
	s, pl := newFacultyFixture(t)
	st := &pl.roleState
	st.NeiGong = append(st.NeiGong, facultyBook())
	st.Faculty = 1000
	st.FacultyName = "ng_fixture_001"
	st.FacultyState, st.FacultyStyle, st.FacultyFillSpeed = facultyStateConvert, facultyStyleNormal, normalFacultyFillPerMinute
	st.FacultyLastAdvance = time.Now().Add(-2 * time.Minute)
	frames := captureFrames(t)
	s.facultyTick()
	book := &st.NeiGong[0]
	// fill 400 到层顶（Total 200）→ 升一级：余量 200 丢弃，Total 取自然曲线 +200。
	if book.Level != 2 || book.Fill != 0 || book.Total != 400 || book.MaxPower != 120 || book.Power != 120 {
		t.Fatalf("升级拍书态: %+v", *book)
	}
	if st.Faculty != 600 {
		t.Fatalf("修为扣减=%d, want 600（fill 400 等额）", st.Faculty)
	}
	if st.FacultyState != facultyStateNone || st.FacultyStyle != facultyStyleNone || st.FacultyFillSpeed != 0 {
		t.Fatalf("升级后应停修: state=%d style=%d speed=%d", st.FacultyState, st.FacultyStyle, st.FacultyFillSpeed)
	}
	top, fresh, stop := assertLevelUpTick(t, *frames, "ng_fixture_001", 2)
	if v := facultyProps(top); v["CurFillValue"] != 400 || v["Level"] != 1 || v["TotalFillValue"] != 200 {
		t.Fatalf("层顶值书行帧 = %v, want CurFillValue=400 Level=1 TotalFillValue=200", v)
	}
	if p := facultyProps((*frames)[1]); p["CurFillValue"] != 400 {
		t.Fatalf("层顶值玩家进度面 = %v, want CurFillValue=400", p)
	}
	if v := facultyProps(fresh); v["CurFillValue"] != 0 || v["Level"] != 2 || v["TotalFillValue"] != 400 {
		t.Fatalf("新层书行帧 = %v, want CurFillValue=0 Level=2 TotalFillValue=400", v)
	}
	if _, ok := facultyProps((*frames)[3])["VarPropNo"]; !ok {
		t.Fatalf("档位补充帧应带 VarPropNo: %v", facultyProps((*frames)[3]))
	}
	p := facultyProps(stop)
	if p["FacultyState"] != 0 || p["FacultyStyle"] != 0 || p["FillSpeed"] != 0 ||
		p["CurLevel"] != 2 || p["CurFillValue"] != 0 || p["TotalFillValue"] != 400 || p["Faculty"] != 600 {
		t.Fatalf("停修资源批 = %v, want State=0 Style=0 FillSpeed=0 CurLevel=2 CurFillValue=0 TotalFillValue=400 Faculty=600", p)
	}
	// 升级弹窗点「继续修炼」：m1 8044 报正在冲的层（3）。
	*frames = nil
	s.dispatchCustom(pl, customMsg(1006, customInt(11)))
	wantOutline(t, *frames, "m191 13 0", "m191 23 0", "P", "m1 1 '8044' 'ng_fixture_001' 3", "m191 12 0")
	if st.FacultyState != facultyStateConvert || st.FacultyFillSpeed != normalFacultyFillPerMinute {
		t.Fatalf("继续修炼状态: state=%d speed=%d", st.FacultyState, st.FacultyFillSpeed)
	}
}

// TestFacultyTickMaxLevel 升到满层：同升级拍，m191 14 第二值＝1（客户端提示
// 「已提升至当前可修炼的最大阶层」，继续键禁用）；满层的书不再受理开始。
func TestFacultyTickMaxLevel(t *testing.T) {
	s, pl := newFacultyFixture(t)
	st := &pl.roleState
	book := facultyBook()
	book.Level, book.Total = 2, 400
	st.NeiGong = append(st.NeiGong, book)
	st.Faculty, st.FacultyName = 1000, book.ConfigID
	st.FacultyState, st.FacultyStyle, st.FacultyFillSpeed = facultyStateConvert, facultyStyleNormal, normalFacultyFillPerMinute
	st.FacultyLastAdvance = time.Now().Add(-2 * time.Minute)
	frames := captureFrames(t)
	s.facultyTick()
	if got := &st.NeiGong[0]; got.Level != 3 || got.Fill != 0 {
		t.Fatalf("满层书态: %+v", *got)
	}
	if st.FacultyState != facultyStateNone {
		t.Fatalf("满层后应停修: state=%d", st.FacultyState)
	}
	_, _, stop := assertLevelUpTick(t, *frames, book.ConfigID, 3)
	if p := facultyProps(stop); p["CurLevel"] != 3 || p["FacultyState"] != 0 {
		t.Fatalf("满层停修资源批 = %v, want CurLevel=3 State=0", p)
	}
	if last := facultyOutline(*frames)[len(*frames)-1]; last != "m191 14 1" {
		t.Fatalf("满层升级拍末帧 = %q, want m191 14 1", last)
	}
	*frames = nil
	s.dispatchCustom(pl, customMsg(1006, customInt(11)))
	if len(*frames) != 0 || st.FacultyState != facultyStateNone {
		t.Fatalf("满层书不应开始内修: frames=%d state=%d", len(*frames), st.FacultyState)
	}
}

// TestFacultySpeedFromCurve 速度取 wuxuelevelinfo.ini 第三列（官服 FillSpeed
// =172，客户端速度档位文案的基准）：开始内修 FillSpeed=172 并随资源批下发；
// 每分钟 fill +172、修为 −172（官服 完整引导-女 t=607.391 帧：CurFillValue
// 0→172、Faculty 1246→1074）；升级拍余量丢弃（t=847.442：860→0）。存量档
// 写死的 200 在下一拍 tick 归一并补推 FillSpeed 单帧。
func TestFacultySpeedFromCurve(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"share/faculty/wuxuebaseinfo.ini":  "[ng_curve_001]\nnWuXing=6\n",
		"share/faculty/wuxuelevelinfo.ini": "[ng_curve_001]\nr=1,750,172\nr=2,1650,172\n",
	}
	for name, body := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("NINEYIN_DATA_ROOT", root)
	resetNeiGongCatalog()
	t.Cleanup(resetNeiGongCatalog)

	s, pl := newFacultyFixture(t)
	st := &pl.roleState
	st.NeiGong = append(st.NeiGong, rolestate.NeiGongBook{
		ConfigID: "ng_curve_001", StaticData: 0, ItemType: 1100,
		Level: 1, MaxLevel: 3, Total: 750, MaxPower: 100,
	})
	st.Faculty = 1246
	s.dispatchCustom(pl, customMsg(1006, customInt(1), customStr("ng_curve_001")))
	frames := captureFrames(t)
	s.dispatchCustom(pl, customMsg(1006, customInt(11)))
	if st.FacultyFillSpeed != 172 {
		t.Fatalf("FillSpeed=%d, want 172（曲线表）", st.FacultyFillSpeed)
	}
	wantOutline(t, *frames, "m191 13 0", "m191 23 0", "P", "m1 1 '8044' 'ng_curve_001' 2", "m191 12 0")
	if p := facultyProps((*frames)[2]); p["FillSpeed"] != 172 || p["FacultyState"] != 2 || p["FacultyStyle"] != 1 {
		t.Fatalf("begin 资源批 = %v, want FillSpeed=172 State=2 Style=1", p)
	}
	// 整分钟（非升级）：资源批（Faculty＋进度面）→ 书行帧。
	st.FacultyLastAdvance = time.Now().Add(-time.Minute)
	*frames = nil
	s.facultyTick()
	book := &st.NeiGong[0]
	if book.Fill != 172 || st.Faculty != 1074 {
		t.Fatalf("一分钟结算 fill=%d faculty=%d, want 172/1074", book.Fill, st.Faculty)
	}
	wantOutline(t, *frames, "P", "V")
	if p := facultyProps((*frames)[0]); p["CurFillValue"] != 172 || p["TotalFillValue"] != 750 || p["CurLevel"] != 1 || p["FillSpeed"] != 172 || p["Faculty"] != 1074 {
		t.Fatalf("结算资源批 = %v, want CurFillValue=172 TotalFillValue=750 CurLevel=1 FillSpeed=172 Faculty=1074", p)
	}
	if v := facultyProps((*frames)[1]); v["CurFillValue"] != 172 {
		t.Fatalf("书行帧 = %v, want CurFillValue=172", v)
	}
	// 升级拍：688 + 172 = 860 ≥ 750 → 升 2 层，110 丢弃（官服 CurFillValue=0）。
	book.Fill, st.FacultyLastAdvance = 688, time.Now().Add(-time.Minute)
	*frames = nil
	s.facultyTick()
	if book.Level != 2 || book.Fill != 0 || book.Total != 1650 || st.Faculty != 902 {
		t.Fatalf("升级拍: %+v faculty=%d, want L2 fill 0 total 1650 faculty 902", *book, st.Faculty)
	}
	_, fresh, stop := assertLevelUpTick(t, *frames, "ng_curve_001", 2)
	if v := facultyProps(fresh); v["CurFillValue"] != 0 || v["Level"] != 2 || v["TotalFillValue"] != 1650 {
		t.Fatalf("升级拍书行帧 = %v, want CurFillValue=0 Level=2 TotalFillValue=1650", v)
	}
	if p := facultyProps(stop); p["CurLevel"] != 2 || p["CurFillValue"] != 0 || p["TotalFillValue"] != 1650 || p["FacultyState"] != 0 {
		t.Fatalf("升级拍停修资源批 = %v, want CurLevel=2 CurFillValue=0 TotalFillValue=1650 State=0", p)
	}

	// 存量档：旧版写死 200 的进行中内修 → 下一拍归一为表值并补推单帧。
	st.FacultyState, st.FacultyStyle, st.FacultyFillSpeed = facultyStateConvert, facultyStyleNormal, 200
	st.FacultyLastAdvance = time.Now()
	*frames = nil
	s.facultyTick()
	if st.FacultyFillSpeed != 172 {
		t.Fatalf("存量档速度未归一: %d", st.FacultyFillSpeed)
	}
	wantOutline(t, *frames, "P")
	if p := facultyProps((*frames)[0]); p["FillSpeed"] != 172 || len(p) != 1 {
		t.Fatalf("归一帧 = %v, want 单属性 FillSpeed=172", p)
	}
}

// TestFacultyStopNotifications 自动停修的两条路径都发状态帧，否则客户端一直
// 显示内修中而进度不动：修为耗尽、停在满层书上的存量档；修为少于一步按
// 余额推进，不停修。
func TestFacultyStopNotifications(t *testing.T) {
	s, pl := newFacultyFixture(t)
	st := &pl.roleState
	st.NeiGong = append(st.NeiGong, facultyBook())
	book := &st.NeiGong[0]
	st.FacultyName = book.ConfigID
	frames := captureFrames(t)
	begin := func() {
		st.FacultyState, st.FacultyStyle, st.FacultyFillSpeed = facultyStateConvert, facultyStyleNormal, normalFacultyFillPerMinute
		st.FacultyLastAdvance = time.Now().Add(-time.Minute)
	}
	assertStopped := func(frame []byte) {
		t.Helper()
		if p := facultyProps(frame); p["FacultyState"] != 0 || p["FacultyStyle"] != 0 || p["FillSpeed"] != 0 {
			t.Fatalf("停修资源批 = %v, want State=0 Style=0 FillSpeed=0", p)
		}
	}

	// 修为耗尽：不推进，停修状态帧照发。
	st.Faculty = 0
	begin()
	*frames = nil
	s.facultyTick()
	if book.Fill != 0 || book.Level != 1 {
		t.Fatalf("修为耗尽不应推进: %+v", *book)
	}
	wantOutline(t, *frames, "P")
	assertStopped((*frames)[0])

	// 修为少于一步：按余额推进（fill=余额），不停修。
	st.Faculty = 120
	begin()
	*frames = nil
	s.facultyTick()
	if book.Fill != 120 || st.Faculty != 0 || st.FacultyState != facultyStateConvert {
		t.Fatalf("余额推进: fill=%d faculty=%d state=%d, want 120/0/2", book.Fill, st.Faculty, st.FacultyState)
	}
	wantOutline(t, *frames, "P", "V")
	if p := facultyProps((*frames)[0]); p["CurFillValue"] != 120 || p["Faculty"] != 0 {
		t.Fatalf("余额推进资源批 = %v, want CurFillValue=120 Faculty=0", p)
	}

	// 停在满层书上的存量内修：到点即停修。
	st.Faculty, book.Fill, book.Level = 1000, 0, book.MaxLevel
	begin()
	*frames = nil
	s.facultyTick()
	if st.FacultyState != facultyStateNone || book.Fill != 0 {
		t.Fatalf("满层书应停修: state=%d fill=%d", st.FacultyState, book.Fill)
	}
	wantOutline(t, *frames, "P")
	assertStopped((*frames)[0])
}

// TestLivepointTick 历练层 100s 步进：累积 +1000 毫进五级槽（挂机给的历练是
// 五级历练）→ 转化 200 毫（70% 修为 / 30% 潜能）→ LiveGroove_1..5 单属性帧 +
// 资源批；五级满时累积顺延四级。
func TestLivepointTick(t *testing.T) {
	s, pl := newFacultyFixture(t)
	st := &pl.roleState
	st.LivepointLast = time.Now().Add(-time.Duration(livepointStepSeconds) * time.Second)
	frames := captureFrames(t)
	s.livepointTick()
	if st.LiveGrooves[5] != 800 || st.LiveGrooves[4] != 0 || st.LiveGrooves[1] != 0 {
		t.Fatalf("累积应进五级槽: grooves=%+v, want 五级 800（1000-200）、其余 0", st.LiveGrooves)
	}
	if st.Faculty != 140 || st.HoldFaculty != 60 {
		t.Fatalf("转化落点 Faculty=%d Hold=%d, want 140/60", st.Faculty, st.HoldFaculty)
	}
	got := *frames
	if len(got) != 5+1 { // 5 槽帧 + 资源批
		t.Fatalf("tick 帧数=%d, want 6: ops=% x", len(got), opOf(got))
	}
	for i := 0; i < 5; i++ {
		if got[i][0] != 0x10 {
			t.Fatalf("槽帧 %d 非 0x10: % x", i, got[i])
		}
	}
	// 五级已满：累积顺延四级（四级转化 100 毫 → 900）；五级这步只转化不累积。
	st.LiveGrooves = [6]int32{5: rolestate.LiveGrooveCap}
	st.LivepointLast = time.Now().Add(-time.Duration(livepointStepSeconds) * time.Second)
	captureFrames(t)
	s.livepointTick()
	if st.LiveGrooves[4] != 900 || st.LiveGrooves[5] != rolestate.LiveGrooveCap-200 {
		t.Fatalf("五级满时累积应顺延四级: grooves=%+v", st.LiveGrooves)
	}
}

// TestLivepointPrice 询价回 [235,1,500]；无黄金赎回静默。
func TestLivepointPrice(t *testing.T) {
	s, pl := newFacultyFixture(t)
	frames := captureFrames(t)
	s.dispatchCustom(pl, customMsg(235, customInt(1)))
	got := *frames
	if len(got) != 1 || got[0][0] != 0x1E || binary.LittleEndian.Uint32(got[0][4:]) != 235 {
		t.Fatalf("询价帧形态: % x", got)
	}
	if !frameContains(got, mustHex(t, "f4010000")) { // 500
		t.Fatalf("询价未携价 500: % x", got[0])
	}
	// 赎回：黄金余额 0 → 静默零帧。
	*frames = nil
	st := &pl.roleState
	st.HoldFaculty = 1000
	s.dispatchCustom(pl, customMsg(235, customInt(2), customInt(2)))
	if extra := *frames; len(extra) != 0 || st.Faculty != 0 || st.HoldFaculty != 1000 {
		t.Fatalf("无黄金赎回应静默: frames=%d faculty=%d hold=%d", len(extra), st.Faculty, st.HoldFaculty)
	}
}

// TestLivepointVipConvert 名俊无损（NINEYIN_LIVEPOINT_VIP=true → 全额
// 进修为，不进潜能——2433 -livepoint-vip 对应物）。
func TestLivepointVipConvert(t *testing.T) {
	t.Setenv("NINEYIN_LIVEPOINT_VIP", "true")
	st := &rolestate.RoleState{}
	st.LiveGrooves[1] = 1000
	convertLivepoint(st)
	if st.Faculty != 10 || st.HoldFaculty != 0 {
		t.Fatalf("名俊转化 Faculty=%d Hold=%d, want 10/0", st.Faculty, st.HoldFaculty)
	}
}

// TestGMLivepointCommands gm livepoint/holdfaculty/livespeed 三动作
// （2433 GM add_livepoint/set_hold_faculty/set_live_speed_power 对应物）。
func TestGMLivepointCommands(t *testing.T) {
	s, pl := newFacultyFixture(t)
	ask := func(fn func(net.Conn, *Player, string, []string), fields ...string) string {
		t.Helper()
		nc, peer := net.Pipe()
		defer peer.Close()
		go func() {
			fn(nc, pl, "测试侠", fields)
			nc.Close()
		}()
		var sb strings.Builder
		go func() { io.Copy(&sb, peer) }()
		time.Sleep(30 * time.Millisecond)
		nc.Close()
		time.Sleep(10 * time.Millisecond)
		return sb.String()
	}
	// 五级槽起往下填：100 点全进五级；读数标了档位序（一 → 五级）与单位。
	const label = "grooves(毫,一/二/三/四/五级)="
	if out := ask(s.gmLivepointCommand, "livepoint", "测试侠", "100"); !strings.Contains(out, label+"0/0/0/0/100000") {
		t.Fatalf("gm livepoint 100 落槽异常: %q", out)
	}
	if pl.roleState.LiveGrooves[5] != 100_000 || pl.roleState.LiveGrooves[1] != 0 {
		t.Fatalf("槽 5 = %d（槽 1 = %d）, want 100000/0", pl.roleState.LiveGrooves[5], pl.roleState.LiveGrooves[1])
	}
	// 五级只差 5 点：再发 10 点 → 五级填满、余 5 点进四级。
	pl.roleState.LiveGrooves[5] = rolestate.LiveGrooveCap - 5_000
	if out := ask(s.gmLivepointCommand, "livepoint", "测试侠", "10"); !strings.Contains(out, label+"0/0/0/5000/999000") {
		t.Fatalf("gm livepoint 五级满后应顺延四级: %q", out)
	}
	if out := ask(s.gmLivepointCommand, "livepoint", "测试侠"); !strings.Contains(out, label+"0/0/0/5000/999000") {
		t.Fatalf("gm livepoint 无参读数异常: %q", out)
	}
	if out := ask(s.gmHoldFacultyCommand, "holdfaculty", "测试侠", "12345"); !strings.Contains(out, "holdFaculty=12345") {
		t.Fatalf("gm holdfaculty 异常: %q", out)
	}
	if pl.roleState.HoldFaculty != 12345 {
		t.Fatalf("HoldFaculty = %d", pl.roleState.HoldFaculty)
	}
	if out := ask(s.gmLiveSpeedCommand, "livespeed", "测试侠", "50"); !strings.Contains(out, "liveSpeedPower=50%") {
		t.Fatalf("gm livespeed 异常: %q", out)
	}
	if pl.roleState.LiveSpeedPower != 50 {
		t.Fatalf("LiveSpeedPower = %d", pl.roleState.LiveSpeedPower)
	}
	// 越界：点数 0 拒收。
	pl.roleState.LiveGrooves = [6]int32{}
	ask(s.gmLivepointCommand, "livepoint", "测试侠", "0")
	if pl.roleState.LiveGrooves[5] != 0 {
		t.Fatalf("0 点不应入槽: %d", pl.roleState.LiveGrooves[5])
	}
}

// TestStepsOfZeroStepIsZero 步长被规则表填成 0 / 负数时不做除法（免得崩进程）：算 0 步。
func TestStepsOfZeroStepIsZero(t *testing.T) {
	if stepsOf(10*time.Minute, 0) != 0 || stepsOf(10*time.Minute, -time.Second) != 0 || stepsOf(10*time.Minute, 4*time.Minute) != 2 {
		t.Fatal("stepsOf：step ≤ 0 回 0 步，否则回 elapsed / step")
	}
}

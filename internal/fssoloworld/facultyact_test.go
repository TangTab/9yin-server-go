package fssoloworld

// facultyact_test.go 演武（C2S 1006/21 开始、22 停、23 选卡）与演武收益倍率
// 单测：帧序逐拍对官服抓包（资料\初始账号登陆-任务-入门.pcapng t=868..934，
// 唐门一内 ng_tm_001 1→2 层——本夹具的 ng_act_001 行值照抄该表前两层）；
// 费用＝价格比×卡面值、收益＝卡面值×随机倍率、修为等额扣；升级拍余量进
// 新层并收窗；各拒收路径；gm actratio。

import (
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// fixActRoll 钉住每张卡的随机倍率（测试缝）。
func fixActRoll(t *testing.T, n int32) {
	t.Helper()
	prev := actRoll
	actRoll = func() int32 { return n }
	t.Cleanup(func() { actRoll = prev })
}

// fixActRatio 钉住演武收益倍率（千分比）。
func fixActRatio(t *testing.T, permille int32) {
	t.Helper()
	prev := actFacultyRatio.Load()
	actFacultyRatio.Store(permille)
	t.Cleanup(func() { actFacultyRatio.Store(prev) })
}

// newActFixture 演武夹具：目录带 actfacultyinfo.ini（唐门一内前两层的官服
// 行）＋曲线；玩家学 ng_act_001 1 层（Total 8050），碎银/修为对齐官服抓包
// 第一张卡之前的量级。返回帧捕获。
func newActFixture(t *testing.T) (*Server, *Player, *[][]byte) {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"share/faculty/wuxuebaseinfo.ini":  "[ng_act_001]\nnWuXing=6\n",
		"share/faculty/wuxuelevelinfo.ini": "[ng_act_001]\nr=1,8050,172\nr=2,10950,172\nr=3,14300,172\n",
		"share/faculty/actfacultyinfo.ini": "[ng_act_001]\nr=1,11,10,40,130\nr=2,11,20,60,180,\n",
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
		ConfigID: "ng_act_001", StaticData: 0, ItemType: 1100,
		Level: 1, MaxLevel: 3, Total: 8050, MaxPower: 100,
	})
	st.FacultyName, st.Money, st.Faculty = "ng_act_001", 36688, 98681
	fixActRatio(t, actRatioDefault)
	return s, pl, captureFrames(t)
}

// startAct 选书 → 开始演武，清空捕获。
func startAct(t *testing.T, s *Server, pl *Player, frames *[][]byte) {
	t.Helper()
	s.dispatchCustom(pl, customMsg(1006, customInt(1), customStr("ng_act_001")))
	s.dispatchCustom(pl, customMsg(1006, customInt(21)))
	if pl.roleState.FacultyState != facultyStateConvert || pl.roleState.FacultyStyle != facultyStyleAct {
		t.Fatalf("演武未开始: state=%d style=%d", pl.roleState.FacultyState, pl.roleState.FacultyStyle)
	}
	*frames = nil
}

// assertOutlineAround 帧序＝前缀 head + 若干 middle（面板族帧数随实现变）+ 后缀 tail。
func assertOutlineAround(t *testing.T, got [][]byte, head, tail []string, middle string) []string {
	t.Helper()
	out := facultyOutline(got)
	if len(out) < len(head)+len(tail) {
		t.Fatalf("帧数 %d 不足: %s", len(out), strings.Join(out, " | "))
	}
	if h := strings.Join(out[:len(head)], " | "); h != strings.Join(head, " | ") {
		t.Fatalf("前缀 = %s\n     want %s", h, strings.Join(head, " | "))
	}
	if e := strings.Join(out[len(out)-len(tail):], " | "); e != strings.Join(tail, " | ") {
		t.Fatalf("后缀 = %s\n     want %s", e, strings.Join(tail, " | "))
	}
	for _, o := range out[len(head) : len(out)-len(tail)] {
		if o != middle {
			t.Fatalf("中段混入 %q（应全是 %q）: %s", o, middle, strings.Join(out, " | "))
		}
	}
	return out
}

// payCard 演武选卡（现网客户端以 double 发枚举值）。
func payCard(s *Server, pl *Player, card, payment float64) {
	s.dispatchCustom(pl, customMsg(1006, customInt(23), customDouble(card), customDouble(payment)))
}

// TestFacultyActBeginAndExit 演武开始/停的帧序（官服 870.629 / 934.349）：
// 开始＝State=0/Style=0 → m191 13/23 → State=2/Style=2 → LogicState=108 →
// m191 22；停＝State=0/Style=0 → m191 13/23 → LogicState=0。
func TestFacultyActBeginAndExit(t *testing.T) {
	s, pl, frames := newActFixture(t)
	st := &pl.roleState
	s.dispatchCustom(pl, customMsg(1006, customInt(1), customStr("ng_act_001")))
	wantOutline(t, *frames, "P", "m191 13 0", "m191 23 0", "V", "P", "m191 1 0")

	*frames = nil
	s.dispatchCustom(pl, customMsg(1006, customInt(21)))
	got := *frames
	wantOutline(t, got, "P", "m191 13 0", "m191 23 0", "P", "P", "m191 22 0", "P", "P", "P", "P", "P")
	if p := facultyProps(got[0]); p["FacultyState"] != 0 || p["FacultyStyle"] != 0 {
		t.Fatalf("演武开始前导停修帧 = %v, want State=0 Style=0", p)
	}
	if p := facultyProps(got[3]); p["FacultyState"] != 2 || p["FacultyStyle"] != 2 || p["FillSpeed"] != 0 {
		t.Fatalf("演武态资源批 = %v, want State=2 Style=2 FillSpeed=0", p)
	}
	if p := facultyProps(got[4]); p["LogicState"] != 108 || len(p) != 1 {
		t.Fatalf("演武姿态帧 = %v, want 单属性 LogicState=108", p)
	}
	// 演武页日额度：不限额占位＋今日已耗 0（顺序同发）。
	dayProps := []struct {
		name  string
		value float64
	}{
		{"ActDayValue", float64(actDayUnlimited)}, {"ActDayValueLast", float64(actDayUnlimited)},
		{"ActDayValueMax", 0}, {"ActDayValueUsed", 0}, {"ActCostSuiYin", 0},
	}
	for i, want := range dayProps {
		if p := facultyProps(got[6+i]); len(p) != 1 || p[want.name] != want.value {
			t.Fatalf("日额度帧 %d = %v, want 单属性 %s=%v", i, p, want.name, want.value)
		}
	}
	if st.FacultyState != facultyStateConvert || st.FacultyStyle != facultyStyleAct || st.FacultyFillSpeed != 0 {
		t.Fatalf("演武开始状态: %+v", st)
	}

	*frames = nil
	s.dispatchCustom(pl, customMsg(1006, customInt(22), customDouble(0)))
	got = *frames
	wantOutline(t, got, "P", "m191 13 0", "m191 23 0", "P")
	if p := facultyProps(got[0]); p["FacultyState"] != 0 || p["FacultyStyle"] != 0 || p["FillSpeed"] != 0 {
		t.Fatalf("演武停资源批 = %v, want State=0 Style=0 FillSpeed=0", p)
	}
	if p := facultyProps(got[3]); p["LogicState"] != 0 {
		t.Fatalf("退出演武姿态帧 = %v, want LogicState=0", p)
	}
	if st.FacultyState != facultyStateNone || st.FacultyStyle != facultyStyleNone {
		t.Fatalf("演武停状态: %+v", st)
	}
	// 演武中切回普通内修：先退姿态，开始应答前多一帧停修。
	startAct(t, s, pl, frames)
	*frames = nil
	s.dispatchCustom(pl, customMsg(1006, customInt(11)))
	wantOutline(t, *frames, "P", "P", "m191 13 0", "m191 23 0", "P", "m1 1 '8044' 'ng_act_001' 2", "m191 12 0")
	if st.FacultyStyle != facultyStyleNormal || st.FacultyFillSpeed != 172 {
		t.Fatalf("切回普通内修状态: style=%d speed=%d", st.FacultyStyle, st.FacultyFillSpeed)
	}
}

// TestFacultyActPayPerTable 选卡按表结算（官服 872.291 / 874.156 两张卡）：
// 费用＝价格比×卡面值（11×130＝1430 碎银）、收益＝卡面值×随机倍率（130×1、
// 130×9）、修为与收益等额扣、今日已耗碎银累加；通知 m1 8043（收益）→ m1
// 8046（费用）→ m191 24 收益。
func TestFacultyActPayPerTable(t *testing.T) {
	s, pl, frames := newActFixture(t)
	fixActRoll(t, 1)
	startAct(t, s, pl, frames)
	st := &pl.roleState
	book := &st.NeiGong[0]

	payCard(s, pl, 2, 1)
	wantOutline(t, *frames, "P", "P", "P", "V", "P",
		"m1 1 '8043' 'ng_act_001' 130", "m1 1 '8046' 1430", "m191 24 130")
	got := *frames
	if p := facultyProps(got[0]); p["CapitalType1"] != 35258 || len(p) != 1 {
		t.Fatalf("碎银帧 = %v, want 单属性 CapitalType1=35258", p)
	}
	if p := facultyProps(got[1]); p["ActCostSuiYin"] != 1430 || len(p) != 1 {
		t.Fatalf("已耗碎银帧 = %v, want 单属性 1430", p)
	}
	if p := facultyProps(got[2]); p["Faculty"] != 98551 || len(p) != 1 {
		t.Fatalf("修为帧 = %v, want 单属性 98551（−130）", p)
	}
	if v := facultyProps(got[3]); v["CurFillValue"] != 130 || v["Level"] != 1 {
		t.Fatalf("书行帧 = %v, want CurFillValue=130", v)
	}
	if p := facultyProps(got[4]); p["CurFillValue"] != 130 || p["TotalFillValue"] != 8050 || p["CurLevel"] != 1 || p["FacultyState"] != 2 {
		t.Fatalf("进度面 = %v, want CurFillValue=130 TotalFillValue=8050 CurLevel=1 State=2", p)
	}
	if st.Money != 35258 || st.Faculty != 98551 || book.Fill != 130 || st.ActCostSuiYin != 1430 {
		t.Fatalf("结算落点: money=%d faculty=%d fill=%d cost=%d", st.Money, st.Faculty, book.Fill, st.ActCostSuiYin)
	}
	if st.ActCostDay != time.Now().Format("2006-01-02") {
		t.Fatalf("已耗碎银日期 = %q", st.ActCostDay)
	}

	// 第二张卡：随机倍率 9 → 收益 1170。
	fixActRoll(t, 9)
	*frames = nil
	payCard(s, pl, 2, 1)
	wantOutline(t, *frames, "P", "P", "P", "V", "P",
		"m1 1 '8043' 'ng_act_001' 1170", "m1 1 '8046' 1430", "m191 24 1170")
	if st.Money != 33828 || st.Faculty != 97381 || book.Fill != 1300 || st.ActCostSuiYin != 2860 {
		t.Fatalf("第二张卡落点: money=%d faculty=%d fill=%d cost=%d", st.Money, st.Faculty, book.Fill, st.ActCostSuiYin)
	}

	// 换卡面：第一张丹药基础值 10 → 费用 11×10＝110、收益 10×9＝90。
	*frames = nil
	payCard(s, pl, 0, 1)
	wantOutline(t, *frames, "P", "P", "P", "V", "P",
		"m1 1 '8043' 'ng_act_001' 90", "m1 1 '8046' 110", "m191 24 90")
	if st.Money != 33718 || book.Fill != 1390 || st.ActCostSuiYin != 2970 {
		t.Fatalf("第一张卡落点: money=%d fill=%d cost=%d", st.Money, book.Fill, st.ActCostSuiYin)
	}

	// 官银支付：扣 CapitalType2、提示改 8045、不计入碎银已耗。
	st.OfficialSilver = 5000
	*frames = nil
	payCard(s, pl, 1, 2)
	wantOutline(t, *frames, "P", "P", "V", "P",
		"m1 1 '8043' 'ng_act_001' 360", "m1 1 '8045' 440", "m191 24 360")
	if p := facultyProps((*frames)[0]); p["CapitalType2"] != 4560 || p["CapitalType1"] != 0 {
		t.Fatalf("官银帧 = %v, want 单属性 CapitalType2=4560", p)
	}
	if st.OfficialSilver != 4560 || st.Money != 33718 || st.ActCostSuiYin != 2970 || book.Fill != 1750 {
		t.Fatalf("官银支付落点: official=%d money=%d cost=%d fill=%d", st.OfficialSilver, st.Money, st.ActCostSuiYin, book.Fill)
	}
}

// TestFacultyActPayLevelUpKeepsRemainder 升到层顶的那张卡（官服 895.670）：
// 收益 1040＝250 升层＋790 进新层——先推层顶值 → 升级簇 → 停演武（State=0/
// Style=0、LogicState=0）→ 余量 790 进 2 层 → m1 8043/8046 → m191 24 →
// m191 13/23（不弹「继续修炼」窗）。
func TestFacultyActPayLevelUpKeepsRemainder(t *testing.T) {
	s, pl, frames := newActFixture(t)
	fixActRoll(t, 8)
	startAct(t, s, pl, frames)
	st := &pl.roleState
	book := &st.NeiGong[0]
	book.Fill, st.Money, st.Faculty = 7800, 19528, 91011
	st.ActCostSuiYin, st.ActCostDay = 18590, time.Now().Format("2006-01-02")

	payCard(s, pl, 2, 1)
	got := *frames
	head := []string{"P", "P", "P", "V", "P", "V", "V"}
	tail := []string{
		"m1 1 '8006' 'ng_act_001' 2", "m98 861", "m24 #8 40 'xl_level_up'",
		// 停演武 → 退姿态 → 余量：修为帧 → 书行帧 → 进度面
		"P", "P", "P", "V", "P",
		"m1 1 '8043' 'ng_act_001' 1040", "m1 1 '8046' 1430", "m191 24 1040", "m191 13 0", "m191 23 0",
	}
	out := assertOutlineAround(t, got, head, tail, "P")
	n := len(out)
	if p := facultyProps(got[2]); p["Faculty"] != 90761 {
		t.Fatalf("首段修为帧 = %v, want 90761（−250 升层）", p)
	}
	if v := facultyProps(got[3]); v["CurFillValue"] != 8050 || v["Level"] != 1 {
		t.Fatalf("层顶值书行帧 = %v, want CurFillValue=8050 Level=1", v)
	}
	if p := facultyProps(got[4]); p["CurFillValue"] != 8050 || p["FacultyState"] != 2 {
		t.Fatalf("层顶值进度面 = %v, want CurFillValue=8050（仍在演武）", p)
	}
	if v := facultyProps(got[5]); v["CurFillValue"] != 0 || v["Level"] != 2 || v["TotalFillValue"] != 10950 {
		t.Fatalf("新层书行帧 = %v, want CurFillValue=0 Level=2 TotalFillValue=10950", v)
	}
	if _, ok := facultyProps(got[6])["VarPropNo"]; !ok {
		t.Fatalf("档位补充帧应带 VarPropNo: %v", facultyProps(got[6]))
	}
	stop, pose := got[n-10], got[n-9]
	if p := facultyProps(stop); p["FacultyState"] != 0 || p["FacultyStyle"] != 0 || p["FillSpeed"] != 0 || p["CurLevel"] != 2 || p["CurFillValue"] != 0 {
		t.Fatalf("停演武资源批 = %v, want State=0 Style=0 FillSpeed=0 CurLevel=2 CurFillValue=0", p)
	}
	if p := facultyProps(pose); p["LogicState"] != 0 {
		t.Fatalf("退姿态帧 = %v, want LogicState=0", p)
	}
	if p := facultyProps(got[n-8]); p["Faculty"] != 89971 || len(p) != 1 {
		t.Fatalf("余量修为帧 = %v, want 单属性 89971（−790）", p)
	}
	if v := facultyProps(got[n-7]); v["CurFillValue"] != 790 || v["Level"] != 2 {
		t.Fatalf("余量书行帧 = %v, want CurFillValue=790 Level=2", v)
	}
	if p := facultyProps(got[n-6]); p["CurFillValue"] != 790 || p["TotalFillValue"] != 10950 || p["CurLevel"] != 2 || p["FillSpeed"] != 0 || len(p) != 4 {
		t.Fatalf("余量进度面 = %v, want CurLevel=2 CurFillValue=790 TotalFillValue=10950 FillSpeed=0", p)
	}
	if book.Level != 2 || book.Fill != 790 || book.Total != 10950 || book.MaxPower != 120 {
		t.Fatalf("升级拍书态: %+v", *book)
	}
	if st.Faculty != 89971 || st.Money != 18098 || st.ActCostSuiYin != 20020 {
		t.Fatalf("升级拍落点: faculty=%d money=%d cost=%d", st.Faculty, st.Money, st.ActCostSuiYin)
	}
	if st.FacultyState != facultyStateNone || st.FacultyStyle != facultyStyleNone {
		t.Fatalf("升级后应停演武: state=%d style=%d", st.FacultyState, st.FacultyStyle)
	}
}

// TestFacultyActPayMaxLevel 演武升到满层：余量丢弃、停演武，m191 14 第二值＝1。
func TestFacultyActPayMaxLevel(t *testing.T) {
	s, pl, frames := newActFixture(t)
	fixActRoll(t, 8)
	startAct(t, s, pl, frames)
	st := &pl.roleState
	book := &st.NeiGong[0]
	book.Level, book.Total, book.Fill = 2, 10950, 10950-250
	st.Faculty = 999999
	*frames = nil
	payCard(s, pl, 2, 1)
	tail := []string{
		"m1 1 '8006' 'ng_act_001' 3", "m98 861", "m24 #8 40 'xl_level_up'",
		"P", "P",
		"m1 1 '8043' 'ng_act_001' 1440", "m1 1 '8046' 1980", "m191 24 1440", "m191 13 0", "m191 23 0", "m191 14 1",
	}
	assertOutlineAround(t, *frames, []string{"P", "P", "P", "V", "P", "V", "V"}, tail, "P")
	if book.Level != 3 || book.Fill != 0 || st.FacultyState != facultyStateNone {
		t.Fatalf("满层升级拍: %+v state=%d", *book, st.FacultyState)
	}
	// 满层的书不再受理演武。
	*frames = nil
	s.dispatchCustom(pl, customMsg(1006, customInt(21)))
	if len(*frames) != 0 {
		t.Fatalf("满层书不应开始演武: frames=%d", len(*frames))
	}
}

// TestFacultyActPayRejected 拒收路径：非演武态/银票未建模/表缺行/余额不足
// 静默零帧且不动账；修为不足回 m1 8059「修为不足」。
func TestFacultyActPayRejected(t *testing.T) {
	s, pl, frames := newActFixture(t)
	fixActRoll(t, 9)
	startAct(t, s, pl, frames)
	st := &pl.roleState
	book := &st.NeiGong[0]
	silent := func(why string) {
		t.Helper()
		if len(*frames) != 0 {
			t.Fatalf("%s 应静默: %s", why, strings.Join(facultyOutline(*frames), " | "))
		}
	}
	// 银票（payment=4）未建模。
	payCard(s, pl, 2, 4)
	silent("银票支付")
	// 卡号越界 / 支付方式越界 / 非整型。
	payCard(s, pl, 3, 1)
	silent("卡号越界")
	payCard(s, pl, 2, 3)
	silent("支付方式越界")
	payCard(s, pl, 2.5, 1)
	silent("非整型卡号")
	// 表缺行（4 层不在表里）。
	book.Level = 4
	payCard(s, pl, 2, 1)
	silent("表缺行")
	book.Level = 1
	// 碎银不足：不动账。
	st.Money = 1000
	payCard(s, pl, 2, 1)
	silent("碎银不足")
	if st.Money != 1000 || st.Faculty != 98681 || book.Fill != 0 || st.ActCostSuiYin != 0 {
		t.Fatalf("碎银不足不应动账: money=%d faculty=%d fill=%d cost=%d", st.Money, st.Faculty, book.Fill, st.ActCostSuiYin)
	}
	st.Money = 36688
	// 修为不足：收益 1170 > 修为 100 → m1 8059，不动账。
	st.Faculty = 100
	payCard(s, pl, 2, 1)
	wantOutline(t, *frames, "m1 1 '8059'")
	if st.Money != 36688 || st.Faculty != 100 || book.Fill != 0 {
		t.Fatalf("修为不足不应动账: money=%d faculty=%d fill=%d", st.Money, st.Faculty, book.Fill)
	}
	// 非演武态的过期选卡：静默。
	*frames = nil
	st.FacultyState, st.FacultyStyle = facultyStateConvert, facultyStyleNormal
	st.Faculty = 98681
	payCard(s, pl, 2, 1)
	silent("非演武态")
}

// TestActCostDayReset 已耗碎银按日清零（演武开始时下发的 ActCostSuiYin）。
func TestActCostDayReset(t *testing.T) {
	s, pl, frames := newActFixture(t)
	st := &pl.roleState
	st.ActCostSuiYin, st.ActCostDay = 22000, "2006-01-02"
	s.dispatchCustom(pl, customMsg(1006, customInt(21)))
	if st.ActCostSuiYin != 0 || st.ActCostDay != time.Now().Format("2006-01-02") {
		t.Fatalf("跨日未清零: cost=%d day=%q", st.ActCostSuiYin, st.ActCostDay)
	}
	// 演武开始的末 5 帧＝日额度属性，最后一帧 ActCostSuiYin。
	out := facultyOutline(*frames)
	if n := len(out); n < 5 || out[n-5] != "P" {
		t.Fatalf("演武开始帧序: %s", strings.Join(out, " | "))
	}
	if p := facultyProps((*frames)[len(out)-1]); len(p) != 1 || p["ActCostSuiYin"] != 0 {
		t.Fatalf("演武开始应下发清零后的 ActCostSuiYin: %v", p)
	}
}

// TestActRatio 演武收益倍率：解析、收益公式、只放大收益与等额修为消耗。
func TestActRatio(t *testing.T) {
	free := actRoll // 真随机倍率（下面的 fixActRoll 钉值之前取）
	for _, tc := range []struct {
		text string
		want int32
	}{
		{"", actRatioDefault}, {"1", 1000}, {"10", 10000}, {"1.5", 1500}, {"0.5", 500}, {"0.001", 1}, {"1000", 1000000},
		{"abc", actRatioDefault}, {"0", actRatioDefault}, {"-3", actRatioDefault}, {"2000", actRatioDefault},
	} {
		if got := parseActRatio(tc.text, actRatioDefault); got != tc.want {
			t.Errorf("parseActRatio(%q)=%d, want %d", tc.text, got, tc.want)
		}
	}
	for _, bad := range []string{"", "abc", "0", "-3", "2000", "0.0001"} {
		if _, ok := parseActRatioStrict(bad); ok {
			t.Errorf("parseActRatioStrict(%q) 应拒绝", bad)
		}
	}
	if got := formatActRatio(1000); got != "1" {
		t.Errorf("formatActRatio(1000)=%q", got)
	}
	if got := formatActRatio(1500); got != "1.5" {
		t.Errorf("formatActRatio(1500)=%q", got)
	}
	fixActRoll(t, 9)
	for _, tc := range []struct{ ratio, base, want int64 }{
		{1000, 130, 1170}, {10000, 130, 11700}, {1500, 130, 1755}, {500, 40, 180}, {1, 130, 1}, {1000, 10, 90},
		{1, 10, 1}, // 千分之一倍率舍入后保底 1 点
	} {
		fixActRatio(t, int32(tc.ratio))
		if got := facultyGainOf(int32(tc.base)); got != tc.want {
			t.Errorf("gain(base=%d, N=9, ratio=%d)=%d, want %d", tc.base, tc.ratio, got, tc.want)
		}
	}
	// 随机倍率取值范围 1..9 且全覆盖。
	seen := map[int32]bool{}
	for i := 0; i < 2000; i++ {
		n := free()
		if n < 1 || n > actFacultyRollMax {
			t.Fatalf("随机倍率 %d 越界", n)
		}
		seen[n] = true
	}
	if len(seen) != int(actFacultyRollMax) {
		t.Fatalf("随机倍率应覆盖 1..%d: %v", actFacultyRollMax, seen)
	}

	// 倍率放大收益与等额修为消耗：费用不变；修为不足即拒。
	s, pl, frames := newActFixture(t)
	fixActRoll(t, 1)
	fixActRatio(t, 10000)
	startAct(t, s, pl, frames)
	st := &pl.roleState
	st.Faculty = 1000
	payCard(s, pl, 2, 1)
	wantOutline(t, *frames, "m1 1 '8059'")
	if st.Money != 36688 {
		t.Fatalf("修为不足不应扣费: money=%d", st.Money)
	}
	st.Faculty = 98681
	*frames = nil
	payCard(s, pl, 2, 1)
	wantOutline(t, *frames, "P", "P", "P", "V", "P",
		"m1 1 '8043' 'ng_act_001' 1300", "m1 1 '8046' 1430", "m191 24 1300")
	if st.Money != 35258 || st.Faculty != 97381 {
		t.Fatalf("十倍收益落点: money=%d（费用应不变） faculty=%d（应 −1300）", st.Money, st.Faculty)
	}
}

// TestGMActRatioCommand gm actratio 读/设/reset 与越界用法。
func TestGMActRatioCommand(t *testing.T) {
	s, _, _ := newActFixture(t)
	t.Setenv(actRatioEnv, "2.5")
	fixActRatio(t, actRatioDefault)
	ask := func(fields ...string) string {
		t.Helper()
		nc, peer := net.Pipe()
		defer peer.Close()
		go func() {
			s.gmActRatioCommand(nc, "测试侠", fields)
			nc.Close()
		}()
		var sb strings.Builder
		go func() { io.Copy(&sb, peer) }()
		time.Sleep(30 * time.Millisecond)
		nc.Close()
		time.Sleep(10 * time.Millisecond)
		return sb.String()
	}
	if out := ask("actratio", "测试侠"); !strings.Contains(out, "演武收益倍率=1") || !strings.Contains(out, "env NINEYIN_ACT_RATIO=2.5") {
		t.Fatalf("读取异常: %q", out)
	}
	if out := ask("actratio", "测试侠", "10"); !strings.Contains(out, "演武收益倍率=10") || actFacultyRatio.Load() != 10000 {
		t.Fatalf("设置 10 异常: %q ratio=%d", out, actFacultyRatio.Load())
	}
	if out := ask("actratio", "测试侠", "0.5"); !strings.Contains(out, "演武收益倍率=0.5") || actFacultyRatio.Load() != 500 {
		t.Fatalf("设置 0.5 异常: %q ratio=%d", out, actFacultyRatio.Load())
	}
	for _, bad := range []string{"abc", "0", "2000", "1e3x"} {
		if out := ask("actratio", "测试侠", bad); !strings.HasPrefix(out, ">usage: gm actratio") || actFacultyRatio.Load() != 500 {
			t.Fatalf("非法倍率 %q 应回用法且不改值: %q ratio=%d", bad, out, actFacultyRatio.Load())
		}
	}
	if out := ask("actratio", "测试侠", "reset"); !strings.Contains(out, "演武收益倍率=2.5") || actFacultyRatio.Load() != 2500 {
		t.Fatalf("reset 应回 env: %q ratio=%d", out, actFacultyRatio.Load())
	}
}

// setFightPose 把玩家的战斗姿态置为指定 logic（生存态就地建起）。
func setFightPose(s *Server, pl *Player, logic int) {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	s.ensureVitalsLocked(st, pl)
	st.live.logic = logic
}

// setDrawn 警戒态（拔刀）：Z、常态出招、脱战落到的都是它，没有脱战计时。
// 脱战进警戒态时 fightAt 即清，所以它等同于只置逻辑态。
func setDrawn(s *Server, pl *Player) {
	setFightPose(s, pl, logicWarning)
}

// TestFacultyActResidueAndFightGuard 演武窗与姿态是会话态：存档停在演武中
// 而会话不在演武姿态（演武中掉线重登、战斗把姿态顶掉）→ 下一拍 tick 停
// 演武并补发状态帧；在姿态中则不动。战斗态（含对手还在、脱战计时没到头的
// 那段）拒收演武开始；警戒态（拔刀）不拦。
func TestFacultyActResidueAndFightGuard(t *testing.T) {
	s, pl, frames := newActFixture(t)
	st := &pl.roleState

	// 残留：登录装载出来的演武态。
	st.FacultyState, st.FacultyStyle = facultyStateConvert, facultyStyleAct
	s.facultyTick()
	if st.FacultyState != facultyStateNone || st.FacultyStyle != facultyStyleNone {
		t.Fatalf("演武残留未清理: state=%d style=%d", st.FacultyState, st.FacultyStyle)
	}
	wantOutline(t, *frames, "P", "m191 13 0", "m191 23 0")

	// 在姿态中：不动、零帧。
	startAct(t, s, pl, frames)
	s.facultyTick()
	wantOutline(t, *frames)
	if st.FacultyState != facultyStateConvert || st.FacultyStyle != facultyStyleAct {
		t.Fatalf("演武中不应被清理: state=%d style=%d", st.FacultyState, st.FacultyStyle)
	}

	// 战斗把姿态顶掉（受击 → 战斗态）：下一拍停演武。
	setFightPose(s, pl, logicFighting)
	s.facultyTick()
	if st.FacultyState != facultyStateNone || st.FacultyStyle != facultyStyleNone {
		t.Fatalf("被战斗打断后应停演武: state=%d style=%d", st.FacultyState, st.FacultyStyle)
	}
	wantOutline(t, *frames, "P", "m191 13 0", "m191 23 0")

	// 战斗态拒收演武开始：零帧、不改状态。对手还在时脱战计时会把玩家留在
	// 战斗态直到关系行超时（combatcore.go playerCalm），同样算战斗中。
	*frames = nil
	s.dispatchCustom(pl, customMsg(1006, customInt(21)))
	wantOutline(t, *frames)
	if st.FacultyState != facultyStateNone {
		t.Fatal("战斗中不应进入演武")
	}

	// 回常态后可正常开始。
	setFightPose(s, pl, logicNormal)
	*frames = nil
	s.dispatchCustom(pl, customMsg(1006, customInt(21)))
	wantOutline(t, *frames, "P", "m191 13 0", "m191 23 0", "P", "P", "m191 22 0", "P", "P", "P", "P", "P")
	if !facultyInPose(pl) {
		t.Fatal("常态开始演武应进入演武姿态")
	}

	// 警戒态（拔刀 / 脱战落到）不算战斗：拔着刀照常演武。
	setDrawn(s, pl)
	*frames = nil
	s.dispatchCustom(pl, customMsg(1006, customInt(21)))
	wantOutline(t, *frames, "P", "m191 13 0", "m191 23 0", "P", "P", "m191 22 0", "P", "P", "P", "P", "P")
	if !facultyInPose(pl) {
		t.Fatal("拔刀（警戒）态开始演武应进入演武姿态")
	}
}

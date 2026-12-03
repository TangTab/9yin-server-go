package fssoloworld

// globalratio_test.go 全服倍率（gm ratio）：echo 方言、三处结算点（历练转化 /
// 内修整分钟 / 经脉真气累积）确按倍率放大，以及与 gm actratio 同值。

import (
	"bufio"
	"math"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// resetRatios 用例结束后把六个倍率恢复到 env 缺省（其它用例默认倍率 1）。六个
// env 先清空：缺省值不随开发机 shell 里的 NINEYIN_*_RATIO 变。
func resetRatios(t *testing.T) {
	t.Helper()
	for _, sp := range ratioSpecs {
		t.Setenv(sp.env, "")
	}
	t.Cleanup(func() {
		for _, sp := range ratioSpecs {
			sp.value.Store(sp.envDefault())
		}
	})
}

// TestGmRatioCommand gm ratio 读 / 设 / reset / 非法入参；无人在册也能用
// （无目标玩家，分流在目标解析之前）；act 键与 gm actratio 是同一处值。
func TestGmRatioCommand(t *testing.T) {
	resetRatios(t)
	cfg := DefaultConfig()
	cfg.InnerAddr = "127.0.0.1"
	cfg.InnerPort = 0
	cfg.BroadPort = 0
	cfg.EchoAddr = "127.0.0.1"
	cfg.EchoPort = 0
	s := New(Options{Config: cfg, ManualTick: true})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	conn, err := net.DialTimeout("tcp", s.echo.ln.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	rd := bufio.NewReader(conn)
	rd.ReadString('\r') // welcome
	ask := func(line string) []string {
		t.Helper()
		conn.Write([]byte(line + "\r"))
		var out []string
		for {
			l, err := rd.ReadString('\r')
			if err != nil {
				t.Fatalf("%s: %v", line, err)
			}
			l = strings.TrimSpace(l)
			if l == ">end" {
				return out
			}
			if strings.HasPrefix(l, ">") {
				out = append(out, l[1:])
			}
		}
	}
	// 列全部：六项各一行 key=倍率 名称 env=名:缺省
	all := strings.Join(ask("gm ratio"), "\n")
	for _, want := range []string{
		"gm ratio: 6 项",
		"act=1 演武收益倍率 env=NINEYIN_ACT_RATIO:1",
		"livepoint=1 历练转化速度倍率 env=NINEYIN_LIVEPOINT_RATIO:1",
		"faculty=1 内修转化倍率 env=NINEYIN_FACULTY_RATIO:1",
		"zhenqi=1 真气获取倍率 env=NINEYIN_ZHENQI_RATIO:1",
		"respawn=1 怪物重生间隔倍率 env=NINEYIN_RESPAWN_RATIO:1",
		"drop=1 怪物掉落倍率 env=NINEYIN_DROP_RATIO:1",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("列全部缺 %q:\n%s", want, all)
		}
	}
	one := ask("gm ratio livepoint")
	if len(one) != 1 || !strings.HasPrefix(one[0], "gm ratio livepoint: 历练转化速度倍率=1（env NINEYIN_LIVEPOINT_RATIO=1；") {
		t.Fatalf("读单项 = %q", one)
	}
	if set := ask("gm ratio livepoint 10"); len(set) != 1 || set[0] != "gm ratio livepoint: 历练转化速度倍率=10" {
		t.Fatalf("设 = %q", set)
	}
	if livepointRatio.Load() != 10000 {
		t.Fatalf("livepointRatio = %d，应为 10000", livepointRatio.Load())
	}
	// act 键就是 gm actratio 的那个值
	ask("gm ratio act 2.5")
	if actFacultyRatio.Load() != 2500 {
		t.Fatalf("actFacultyRatio = %d，应为 2500", actFacultyRatio.Load())
	}
	// 非法入参只回用法行、不改值（多余参数也不静默忽略）
	for _, bad := range []string{"gm ratio bogus 1", "gm ratio livepoint 0", "gm ratio livepoint abc", "gm ratio zhenqi 1001", "gm ratio livepoint 2 extra", "gm ratio act reset now"} {
		if got := ask(bad); len(got) != 1 || !strings.HasPrefix(got[0], "usage: gm ratio") {
			t.Errorf("%s = %q，应为用法行", bad, got)
		}
	}
	if livepointRatio.Load() != 10000 || zhenqiRatio.Load() != 1000 {
		t.Fatalf("非法入参不应改值: livepoint=%d zhenqi=%d", livepointRatio.Load(), zhenqiRatio.Load())
	}
	if got := ask("gm ratio livepoint reset"); len(got) != 1 || got[0] != "gm ratio livepoint: 历练转化速度倍率=1" {
		t.Fatalf("reset = %q", got)
	}
}

// TestRatioLivepointConversion 历练转化速度倍率：放大每步的转化量（修为 / 潜能
// 同比例）。
func TestRatioLivepointConversion(t *testing.T) {
	resetRatios(t)
	run := func(ratio int32) (faculty, hold int32) {
		st := &rolestate.RoleState{}
		st.LiveGrooves[1] = 1_000_000 // 槽远大于一步的量
		livepointRatio.Store(ratio)
		if !convertLivepoint(st) {
			t.Fatal("convertLivepoint 应有转化")
		}
		return st.Faculty, st.HoldFaculty
	}
	// 1 倍：首槽 base 10 → 普通档 70% / 30%
	if faculty, hold := run(1000); faculty != 7 || hold != 3 {
		t.Fatalf("1 倍 = %d/%d，应为 7/3", faculty, hold)
	}
	if faculty, hold := run(10000); faculty != 70 || hold != 30 {
		t.Fatalf("10 倍 = %d/%d，应为 70/30", faculty, hold)
	}
	// 0.01 倍：首槽 base 10 算出 0.1 → 保底 1 点（截成 0 会每 100s 空推帧落库）
	if faculty, hold := run(10); faculty != 0 || hold != 1 {
		t.Fatalf("0.01 倍 = %d/%d，应为 0/1（保底转化 1 点，普通档 70%% 取整为 0）", faculty, hold)
	}
}

// TestRatioScale 千分比放大的取整口径：四舍五入、base > 0 保底 1、base ≤ 0 原样。
func TestRatioScale(t *testing.T) {
	one := atomic.Int32{}
	cases := []struct {
		base, permille, want int64
	}{
		{172, 1000, 172}, {172, 1, 1}, // 0.001 倍：0.172 → 保底 1（原口径截成 0 = 内修被停修）
		{10, 50, 1}, {10, 10, 1}, // 0.05 / 0.01 倍
		{1000, 1500, 1500}, {333, 1000, 333}, {1, 500, 1}, // 0.5 倍的 1 点：四舍五入进位
		{0, 10000, 0}, {-5, 1000, -5}, // base ≤ 0 原样
	}
	for _, c := range cases {
		one.Store(int32(c.permille))
		if got := ratioScale(c.base, &one); got != c.want {
			t.Errorf("ratioScale(%d, %d‰) = %d，应为 %d", c.base, c.permille, got, c.want)
		}
	}
}

// TestRatioFacultyConversion 内修转化倍率：放大整分钟结算进修度的量，修为
// 等额扣（书档足够大，不触升级拍）。
func TestRatioFacultyConversion(t *testing.T) {
	resetRatios(t)
	run := func(ratio int32) (faculty int32, fill int, stopped bool) {
		s, pl := newFacultyFixture(t)
		st := &pl.roleState
		st.NeiGong = append(st.NeiGong, rolestate.NeiGongBook{
			ConfigID: "ng_fixture_big", StaticData: 0, ItemType: 1100,
			Level: 1, MaxLevel: 3, Total: 100000, MaxPower: 100,
		})
		st.Faculty = 1000
		st.FacultyName = "ng_fixture_big"
		st.FacultyState, st.FacultyStyle, st.FacultyFillSpeed = facultyStateConvert, facultyStyleNormal, normalFacultyFillPerMinute
		st.FacultyLastAdvance = time.Now().Add(-time.Minute)
		captureFrames(t)
		facultyRatio.Store(ratio)
		s.facultyTick()
		return st.Faculty, int(st.NeiGong[0].Fill), st.FacultyState != facultyStateConvert
	}
	if faculty, fill, _ := run(1000); faculty != 800 || fill != 200 {
		t.Fatalf("1 倍：修为 %d 进度 %d，应为 800/200", faculty, fill)
	}
	if faculty, fill, _ := run(5000); faculty != 0 || fill != 1000 {
		t.Fatalf("5 倍：修为 %d 进度 %d，应为 0/1000", faculty, fill)
	}
	// 0.01 倍：200 算出 2，仍在修（截成 0 会被当成修为耗尽 → facultyStop 落档）
	if faculty, fill, stopped := run(10); faculty != 998 || fill != 2 || stopped {
		t.Fatalf("0.01 倍：修为 %d 进度 %d 停修=%v，应为 998/2 且仍在修", faculty, fill, stopped)
	}
	// 0.001 倍：保底 1
	if faculty, fill, stopped := run(1); faculty != 999 || fill != 1 || stopped {
		t.Fatalf("0.001 倍：修为 %d 进度 %d 停修=%v，应为 999/1 且仍在修", faculty, fill, stopped)
	}
}

// TestRatioZhenqiCredit 真气获取倍率：放大经脉修炼每秒累积的真气（43 真气/分
// × 10 → 一秒 7.17 点，仍不足一批 10 点不入账）。
func TestRatioZhenqiCredit(t *testing.T) {
	resetRatios(t)
	f := withJingMaiHost(t)
	s, pl := f.s, f.pl
	jingMaiGM(t, s, pl, "open", "jm_a")
	s.dispatchCustom(pl, cultivateMessage(1, "jm_a"))
	f.take()
	sys := s.jingMaiSystemOf()
	zhenqiRatio.Store(10000)
	s.jingMaiTickPlayer(pl, sys)
	if math.Abs(pl.jingMai.credit-43.0*10/60) > 1e-9 {
		t.Fatalf("10 倍一秒零头 = %v，应为 %v", pl.jingMai.credit, 43.0*10/60)
	}
	assertJM(t, f.take(), "")
}

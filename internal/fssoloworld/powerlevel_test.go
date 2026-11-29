package fssoloworld

// powerlevel_test.go 实力点数宿主接线单测：登录对齐、升层重推（官服锚点：
// 坐忘功 2 层＋唐门一内 2 层 → PowerLevel=8、Σ 是 10）、配额随档、GM 钉住 /
// 解除、无目录回落、书档补档点数。

import (
	"encoding/binary"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// withPowerLevelTree 夹具数据根：坐忘功 ng_zw（36 层，点数＝层数）＋唐门一内
// ng_tm（36 层，L+6）；称号阶梯 0-5 title001 / 6-10 title002 / 96-100 title020；
// 真气配额 0=100000、1=89040、2=90860、8=107660、9=111440、10=115500（真表
// 值）、100=1000000（夹具值）。结束后还原内功 / 经脉目录缓存。
func withPowerLevelTree(t *testing.T) {
	t.Helper()
	var varprop strings.Builder
	for lv := 1; lv <= 36; lv++ {
		varprop.WriteString("[" + strconv.Itoa(101000+lv) + "]\nLevel=" + strconv.Itoa(lv) + "\nNeiGongLevel=" + strconv.Itoa(lv) + "\n")
		varprop.WriteString("[" + strconv.Itoa(202000+lv) + "]\nLevel=" + strconv.Itoa(lv) + "\nNeiGongLevel=" + strconv.Itoa(lv+6) + "\n")
	}
	var ladder strings.Builder
	ladder.WriteString("[config]\n")
	for _, band := range []struct {
		from, to int
		title    string
	}{
		{0, 5, "title001"}, {6, 10, "title002"}, {96, 100, "title020"},
	} {
		for p := band.from; p <= band.to; p++ {
			ladder.WriteString("r=" + strconv.Itoa(p) + ",2000000000," + band.title + "\n")
		}
	}
	files := map[string]string{
		"share/faculty/wuxuebaseinfo.ini":         "[ng_zw]\nnWuXing=6\n[ng_tm]\nnWuXing=6\n",
		"share/faculty/facultylevel.ini":          ladder.String(),
		"share/skill/neigong/neigong.ini":         "[mind_ng_zw]\nQName=ng_zw\nStaticData=1\n[mind_ng_tm]\nQName=ng_tm\nStaticData=2\n",
		"share/skill/neigong/neigong_static.ini":  "[1]\nMinVarPropNo=101001\nMaxVarPropNo=101036\n[2]\nMinVarPropNo=202001\nMaxVarPropNo=202036\n",
		"share/skill/neigong/neigong_varprop.ini": varprop.String(),
		"share/skill/jingmai/jingmai.ini":         "[jm_a]\nItemType=1003\nName=甲经\nStaticData=1\nscript=JingMai\n",
		"share/skill/jingmai/zhenqi.ini":          "[power_zhenqi]\n0=100000\n1=89040\n2=90860\n8=107660\n9=111440\n10=115500\n100=1000000\n",
	}
	root := t.TempDir()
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
	resetJingMaiSystem()
	t.Cleanup(func() {
		resetNeiGongCatalog()
		resetJingMaiSystem()
	})
}

// powerLevelPlayer 已学坐忘功 2 层＋唐门一内 2 层；存档的实力等级是入江湖
// 记的 1。
func powerLevelPlayer(t *testing.T, s *Server) *Player {
	t.Helper()
	pl := s.players.AddPlayer(7, 0, "")
	pl.State, pl.haveRoleState = PlOnline, true
	pl.roleState.NeiGong = []rolestate.NeiGongBook{
		{ConfigID: "ng_zw", StaticData: 1, Level: 2, MaxLevel: 36},
		{ConfigID: "ng_tm", StaticData: 2, Level: 2, MaxLevel: 36},
	}
	pl.roleState.JingMaiState.PowerLevel = 1
	return pl
}

// powerFrames 下行 0x10 帧族 → 可读串：P{名=值,…}（视图对象帧前缀 V），
// 其余记 op；只认 byte / word / int32 / 窄串线型。
func powerFrames(t *testing.T, frames [][]byte) []string {
	t.Helper()
	out := make([]string, 0, len(frames))
	for _, f := range frames {
		if len(f) == 0 {
			out = append(out, "<空帧>")
			continue
		}
		if f[0] != 0x10 {
			out = append(out, "op"+strconv.FormatUint(uint64(f[0]), 16))
			continue
		}
		prefix := "P"
		if f[1] == 1 {
			prefix = "V"
		}
		var props []string
		for i, off := 0, 12; i < int(binary.LittleEndian.Uint16(f[10:])); i++ {
			entry, ok := clientdata.PropertyByIndex(int(binary.LittleEndian.Uint16(f[off:])))
			if !ok {
				t.Fatalf("未知属性 idx=%d", binary.LittleEndian.Uint16(f[off:]))
			}
			off += 2
			var value string
			switch entry.Type {
			case clientdata.WireByte:
				value = strconv.Itoa(int(f[off]))
				off++
			case clientdata.WireWord:
				value = strconv.Itoa(int(binary.LittleEndian.Uint16(f[off:])))
				off += 2
			case clientdata.WireInt32:
				value = strconv.Itoa(int(int32(binary.LittleEndian.Uint32(f[off:]))))
				off += 4
			case clientdata.WireString:
				length := int(binary.LittleEndian.Uint32(f[off:]))
				value = string(f[off+4 : off+4+length-1])
				off += 4 + length
			default:
				t.Fatalf("属性 %s 线型 %v 未覆盖", entry.Name, entry.Type)
			}
			props = append(props, entry.Name+"="+value)
		}
		out = append(out, prefix+"{"+strings.Join(props, ",")+"}")
	}
	return out
}

// powerGM 跑一条 gm jingmai power，回 echo 应答文本。
func powerGM(t *testing.T, s *Server, pl *Player, arg string) string {
	t.Helper()
	sys := s.jingMaiSystemOf()
	if sys == nil {
		t.Fatal("夹具经脉目录装载失败")
	}
	client, server := net.Pipe()
	defer client.Close()
	done := make(chan string, 1)
	go func() {
		out, _ := io.ReadAll(client)
		done <- string(out)
	}()
	s.gmJingMaiPower(server, pl, sys, "tester", arg)
	server.Close()
	return <-done
}

func TestPowerLevelLoginAlignsStoredLevel(t *testing.T) {
	withPowerLevelTree(t)
	s := newNpcTestServer(t)
	if s.neiGongCatalogOf() == nil {
		t.Fatal("夹具内功目录装载失败")
	}
	frames := captureFrames(t)
	pl := powerLevelPlayer(t, s)
	// 登录对齐：官服锚点 PowerLevel=8（Σ 是 10——取最高单门）；不发帧。
	s.powerLevelLogin(pl)
	if pl.roleState.JingMaiState.PowerLevel != 8 {
		t.Fatalf("登录后存档实力 = %d，要 8", pl.roleState.JingMaiState.PowerLevel)
	}
	want := entergen.PowerLevelInfo{Level: 8, Title: "title002"}
	if got := s.powerLevelOf(pl); got != want {
		t.Fatalf("powerLevelOf = %+v，要 %+v", got, want)
	}
	// 进场 0x0D 的两件同源。
	if ctx := s.roleContext(pl); ctx.PowerLevel != want {
		t.Fatalf("0x0D PowerLevel = %+v，要 %+v", ctx.PowerLevel, want)
	}
	// 已对齐：再同步不动、不发帧。
	s.syncPowerLevel(pl)
	if len(*frames) != 0 {
		t.Fatalf("登录对齐 / 已对齐不应发帧: %v", powerFrames(t, *frames))
	}
}

func TestSyncPowerLevelOnPeakChange(t *testing.T) {
	withPowerLevelTree(t)
	s := newNpcTestServer(t)
	frames := captureFrames(t)
	pl := powerLevelPlayer(t, s)
	s.powerLevelLogin(pl)
	if s.jingMaiSystemOf() == nil {
		t.Fatal("夹具经脉目录装载失败")
	}
	// 非最高单门升层（坐忘功 2→3）：实力不变，不发帧。
	pl.roleState.NeiGong[0].Level = 3
	s.syncPowerLevel(pl)
	if len(*frames) != 0 {
		t.Fatalf("实力不变不应发帧: %v", powerFrames(t, *frames))
	}
	// 最高单门升层（唐门一内 2→3）：实力 8→9、称号档不变、配额随档。
	pl.roleState.NeiGong[1].Level = 3
	s.syncPowerLevel(pl)
	want := "P{PowerLevel=9} | P{LevelTitle=title002} | P{ZQPLValue=111440} | P{ZhenQiDayLast=111440}"
	if got := strings.Join(powerFrames(t, *frames), " | "); got != want {
		t.Fatalf("帧序不符:\n got: %s\nwant: %s", got, want)
	}
	if pl.roleState.JingMaiState.PowerLevel != 9 {
		t.Fatalf("存档实力 = %d，要 9", pl.roleState.JingMaiState.PowerLevel)
	}

	// 升层帧链（faculty.go sendFacultyBookUpdate）：书行增量在前，实力 /
	// 称号 / 配额收尾；10 点换称号档。
	*frames = nil
	pl.roleState.NeiGong[1].Level = 4
	s.sendFacultyBookUpdate(pl, 2)
	got := powerFrames(t, *frames)
	if len(got) < 5 || !strings.HasPrefix(got[0], "V{") || !strings.Contains(got[0], "NeiGongLevel=10") {
		t.Fatalf("首帧应是 View43 书行增量（NeiGongLevel=10）: %v", got)
	}
	wantTail := "P{PowerLevel=10} | P{LevelTitle=title002} | P{ZQPLValue=115500} | P{ZhenQiDayLast=115500}"
	if tail := strings.Join(got[len(got)-4:], " | "); tail != wantTail {
		t.Fatalf("帧尾不符:\n got: %s\nwant: %s", tail, wantTail)
	}
}

func TestGmJingMaiPowerPinAndAuto(t *testing.T) {
	withPowerLevelTree(t)
	s := newNpcTestServer(t)
	frames := captureFrames(t)
	pl := powerLevelPlayer(t, s)
	s.powerLevelLogin(pl)
	// 查询：自动推导值。
	if got := powerGM(t, s, pl, ""); got != ">gm jingmai power tester: 实力 8 级 → 每日真气配额 107660（title002）\r" {
		t.Fatalf("查询应答 = %q", got)
	}
	// 钉住 100：实力 / 称号 / 配额落档并下发。
	*frames = nil
	want := ">gm jingmai power tester: 实力 100 级 → 每日真气配额 1000000（title020；GM 钉住，重登或 power auto 解除）\r"
	if got := powerGM(t, s, pl, "100"); got != want {
		t.Fatalf("钉住应答 = %q\nwant %q", got, want)
	}
	wantFrames := "P{PowerLevel=100} | P{LevelTitle=title020} | P{ZQPLValue=1000000} | P{ZhenQiDayLast=1000000}"
	if got := strings.Join(powerFrames(t, *frames), " | "); got != wantFrames {
		t.Fatalf("钉住帧序不符:\n got: %s\nwant: %s", got, wantFrames)
	}
	if pl.roleState.JingMaiState.PowerLevel != 100 || !pl.jingMai.powerPinned {
		t.Fatalf("钉住未落档: level=%d pinned=%v", pl.roleState.JingMaiState.PowerLevel, pl.jingMai.powerPinned)
	}
	// 钉住期间升层不推导（2433 set_power_level：覆盖优先）。
	pl.roleState.NeiGong[1].Level = 9
	*frames = nil
	s.syncPowerLevel(pl)
	if len(*frames) != 0 || s.powerLevelOf(pl).Level != 100 {
		t.Fatalf("钉住期间不应推导: %v / %+v", powerFrames(t, *frames), s.powerLevelOf(pl))
	}
	// auto：解除并按已学内功重算（唐门一内 9 层＝15）。
	*frames = nil
	if got := powerGM(t, s, pl, "auto"); got != ">gm jingmai power tester: 实力 15 级 → 每日真气配额 0（title002）\r" {
		t.Fatalf("auto 应答 = %q", got)
	}
	wantFrames = "P{PowerLevel=15} | P{LevelTitle=title002} | P{ZQPLValue=0} | P{ZhenQiDayLast=0}"
	if got := strings.Join(powerFrames(t, *frames), " | "); got != wantFrames {
		t.Fatalf("auto 帧序不符:\n got: %s\nwant: %s", got, wantFrames)
	}
	if pl.jingMai.powerPinned || pl.roleState.JingMaiState.PowerLevel != 15 {
		t.Fatalf("auto 未解除: pinned=%v level=%d", pl.jingMai.powerPinned, pl.roleState.JingMaiState.PowerLevel)
	}
	// 非法参数。
	if got := powerGM(t, s, pl, "x"); got != ">usage: gm jingmai power <who> [实力等级|auto]\r" {
		t.Fatalf("非法参数应答 = %q", got)
	}
	// 重登回落：新进场解除钉住、对齐推导值。
	powerGM(t, s, pl, "100")
	s.powerLevelLogin(pl)
	if info := s.powerLevelOf(pl); pl.jingMai.powerPinned || info.Level != 15 {
		t.Fatalf("重登应回落推导: pinned=%v %+v", pl.jingMai.powerPinned, info)
	}
}

func TestPowerLevelWithoutCatalogFallsBackToStored(t *testing.T) {
	// 目录缓存注入「已试且 nil」（在仓测试造不出真·缺目录态：fallback 根
	// ../../testdata 自带完整 share 树）。
	s := newNpcTestServer(t)
	neiGongCatalogMu.Lock()
	oldTried, oldCached := neiGongCatalogTried, neiGongCatalogCached
	neiGongCatalogTried = strings.Join(skillDataRoots(), "\x00")
	neiGongCatalogCached = nil
	neiGongCatalogMu.Unlock()
	t.Cleanup(func() {
		neiGongCatalogMu.Lock()
		neiGongCatalogTried, neiGongCatalogCached = oldTried, oldCached
		neiGongCatalogMu.Unlock()
	})
	frames := captureFrames(t)
	pl := powerLevelPlayer(t, s)
	// 没有目录：取存档的实力等级，称号按算式回落。
	want := entergen.PowerLevelInfo{Level: 1, Title: "title001"}
	if got := s.powerLevelOf(pl); got != want {
		t.Fatalf("powerLevelOf = %+v，要 %+v", got, want)
	}
	s.powerLevelLogin(pl)
	s.syncPowerLevel(pl)
	if pl.roleState.JingMaiState.PowerLevel != 1 || len(*frames) != 0 {
		t.Fatalf("无目录不应改动 / 发帧: level=%d frames=%v", pl.roleState.JingMaiState.PowerLevel, powerFrames(t, *frames))
	}
}

func TestRefreshNeiGongBooksFillsVarProp(t *testing.T) {
	withPowerLevelTree(t)
	s := newNpcTestServer(t)
	pl := s.players.AddPlayer(7, 0, "")
	pl.roleState.NeiGong = []rolestate.NeiGongBook{{ConfigID: "ng_tm", StaticData: 2, Level: 1, MaxLevel: 36}}
	c := s.neiGongCatalogOf()
	if !refreshNeiGongBooks(c, &pl.roleState) {
		t.Fatal("首次刷新应有变化")
	}
	book := pl.roleState.NeiGong[0]
	// 唐门一内 1 层：档点数 7（≠层数）、档号 202001（View43 书行同值）。
	if book.NeiGongLevel != 7 || book.VarPropNo != 202001 {
		t.Fatalf("书档 NeiGongLevel=%d VarPropNo=%d，要 7 / 202001", book.NeiGongLevel, book.VarPropNo)
	}
	if refreshNeiGongBooks(c, &pl.roleState) {
		t.Fatal("二次刷新不应有变化")
	}
}

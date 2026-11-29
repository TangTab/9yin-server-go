package fssoloworld

// gmngpoint_test.go gm ngpoint（内功点数计算器）单测：逐书行＋内功等级＋
// 三才等级（按 nWuXing 归阵、江湖×2 开关三档）、单门计算（未学可查/满层
// 附注/越界）、无目录降级。
// 夹具曲线照 docs/combat/内功点数计算.md 锚点形态：一内 L1=7、L30=36、
// 满层 42；江湖书 L1=33。

import (
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/neigongdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// withNgPointTree 夹具数据根＋内功目录就位（NINEYIN_DATA_ROOT 锚定
// skillDataRoots → ResolveRoot；结束后还原目录缓存）。
func withNgPointTree(t *testing.T) {
	t.Helper()
	var varprop strings.Builder
	for lv := 1; lv <= 36; lv++ {
		point := lv + 6 // 一内曲线 L+6：L1=7 … L36=42
		varprop.WriteString("[" + strconv.Itoa(101000+lv) + "]\nLevel=" + strconv.Itoa(lv) + "\nNeiGongLevel=" + strconv.Itoa(point) + "\n")
	}
	varprop.WriteString("[201001]\nLevel=1\nNeiGongLevel=33\n[201075]\nLevel=75\nNeiGongLevel=122\n[201086]\nLevel=86\nNeiGongLevel=134\n")
	files := map[string]string{
		"share/faculty/wuxuebaseinfo.ini": "[ng_em_001]\nnWuXing=6\n[ng_jh_201]\nnWuXing=7\n",
		"share/skill/neigong/neigong.ini": "[mind_ng_em_001]\nQName=ng_em_001\nName=气桩功\nStaticData=1008\n" +
			"[mind_ng_jh_201]\nQName=ng_jh_201\nName=无妄神功\nStaticData=2001\n",
		"share/skill/neigong/neigong_static.ini": "[1008]\nMinVarPropNo=101001\nMaxVarPropNo=101036\nBelongType=ng_mp_yr\n" +
			"[2001]\nMinVarPropNo=201001\nMaxVarPropNo=201086\nBelongType=ng_jh\n",
		"share/skill/neigong/neigong_varprop.ini": varprop.String(),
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
	t.Cleanup(resetNeiGongCatalog)
}

// ngPointGM 跑一条 gm ngpoint 命令，回 echo 应答文本。
func ngPointGM(t *testing.T, s *Server, pl *Player, args ...string) string {
	t.Helper()
	client, server := net.Pipe()
	defer client.Close()
	done := make(chan string, 1)
	go func() {
		out, _ := io.ReadAll(client)
		done <- string(out)
	}()
	s.gmNeiGongPointCommand(server, pl, "tester", append([]string{"ngpoint", "tester"}, args...))
	server.Close()
	return <-done
}

func TestGMNeiGongPointBooks(t *testing.T) {
	withNgPointTree(t)
	s := newNpcTestServer(t)
	if s.neiGongCatalogOf() == nil {
		t.Fatal("夹具内功目录装载失败")
	}
	pl := s.players.AddPlayer(7, 0, "")
	pl.State, pl.haveRoleState = PlOnline, true
	pl.roleState.NeiGong = []rolestate.NeiGongBook{
		{ConfigID: "ng_em_001", StaticData: 1008, Level: 30, MaxLevel: 36},
		{ConfigID: "ng_jh_201", StaticData: 2001, Level: 75, MaxLevel: 86},
		{ConfigID: "ng_ghost", Level: 5}, // 目录缺行：StaticData 兜不上 → ？行
	}
	restore := setJianghuDouble(neigongdata.JianghuDoubleMajor)
	defer restore()
	want := ">ng_em_001 气桩功 L30/36 阴 36\r" +
		">ng_jh_201 无妄神功 L75/86 阳 122 ×2\r" +
		">ng_ghost L5/0 - ？（varprop 档缺）\r" +
		">gm ngpoint tester: 内功等级 158（单倍 Σ）；三才等级（下发值，江湖×2=major）阴 36 + 阳 244 + 太极 0（未归类 0；翻倍 1 门）\r"
	if got := ngPointGM(t, s, pl); got != want {
		t.Fatalf("gm ngpoint 逐书应答不符:\n got: %q\nwant: %q", got, want)
	}
	// 开关 none：无妄（阳刚）不翻倍，阳 122。
	restoreNone := setJianghuDouble(neigongdata.JianghuDoubleNone)
	if got := ngPointGM(t, s, pl); !strings.Contains(got, ">ng_jh_201 无妄神功 L75/86 阳 122\r") ||
		!strings.Contains(got, "江湖×2=none）阴 36 + 阳 122 + 太极 0（未归类 0；翻倍 0 门）") {
		t.Fatalf("none 开关应答不符: %q", got)
	}
	restoreNone()
	// all：与 major 同（无妄在名单内，也是 ng_jh_ 族）。
	restoreAll := setJianghuDouble(neigongdata.JianghuDoubleAll)
	if got := ngPointGM(t, s, pl); !strings.Contains(got, "江湖×2=all）阴 36 + 阳 244") {
		t.Fatalf("all 开关应答不符: %q", got)
	}
	restoreAll()

	// 档行有洞（夹具只铺了 1/75/86）：L80 那一行档缺 → ？行、不入总（用户
	// 裁决「钳到数据满层」只对超出满层的层生效，洞仍是洞）。
	pl.roleState.NeiGong[1].Level = 80
	if got := ngPointGM(t, s, pl); !strings.Contains(got, ">ng_jh_201 无妄神功 L80/86 阳 ？（varprop 档缺）") ||
		!strings.Contains(got, "内功等级 36（") {
		t.Fatalf("档缺书应 ？ 行且不入总: %q", got)
	}
	// 超过数据满层 → 钳到满层计（86 层 = 134，×2 = 268；总 36+134=170）。
	pl.roleState.NeiGong[1].Level = 999
	if got := ngPointGM(t, s, pl); !strings.Contains(got, ">ng_jh_201 无妄神功 L999/86 阳 134 ×2\r") ||
		!strings.Contains(got, "内功等级 170（") ||
		!strings.Contains(got, "阳 268") {
		t.Fatalf("超层应钳到满层: %q", got)
	}

	// 白板：未学任何内功。
	pl.roleState.NeiGong = nil
	if got := ngPointGM(t, s, pl); got != ">gm ngpoint tester: 未学任何内功（总点数 0）\r" {
		t.Fatalf("无书应答不符: %q", got)
	}
}

func TestGMNeiGongPointOne(t *testing.T) {
	withNgPointTree(t)
	s := newNpcTestServer(t)
	if s.neiGongCatalogOf() == nil {
		t.Fatal("夹具内功目录装载失败")
	}
	pl := s.players.AddPlayer(7, 0, "")
	pl.State, pl.haveRoleState = PlOnline, true
	pl.roleState.NeiGong = []rolestate.NeiGongBook{
		{ConfigID: "ng_em_001", StaticData: 1008, Level: 30, MaxLevel: 36},
	}
	// 已学书缺层参：当前层 L30=36，附满层 42。
	if got := ngPointGM(t, s, pl, "ng_em_001"); got != ">gm ngpoint tester: ng_em_001 气桩功 L30/36 阴 = 36 分（满层 L36 = 42）\r" {
		t.Fatalf("单门（当前层）应答不符: %q", got)
	}
	// 指定层。
	if got := ngPointGM(t, s, pl, "ng_em_001", "1"); got != ">gm ngpoint tester: ng_em_001 气桩功 L1/36 阴 = 7 分（满层 L36 = 42）\r" {
		t.Fatalf("单门（L1）应答不符: %q", got)
	}
	// 满层：与所查层相同不附注。
	if got := ngPointGM(t, s, pl, "ng_em_001", "36"); got != ">gm ngpoint tester: ng_em_001 气桩功 L36/36 阴 = 42 分\r" {
		t.Fatalf("单门（满层）应答不符: %q", got)
	}
	// 未学书可查（neigong.ini 补 StaticData）。
	if got := ngPointGM(t, s, pl, "ng_jh_201", "86"); got != ">gm ngpoint tester: ng_jh_201 无妄神功 L86/86 江湖 = 134 分\r" {
		t.Fatalf("未学书应答不符: %q", got)
	}
	// 目录外书。
	if got := ngPointGM(t, s, pl, "ng_nope", "5"); got != ">gm ngpoint tester: ng_nope 目录缺行（neigong.ini 无 QName/StaticData）\r" {
		t.Fatalf("目录缺行应答不符: %q", got)
	}
	// 越界层。
	if got := ngPointGM(t, s, pl, "ng_em_001", "99"); got != ">gm ngpoint tester: ng_em_001 气桩功 L99/36 阴 = ？（varprop 档缺/越界）\r" {
		t.Fatalf("越界应答不符: %q", got)
	}
	// 层参非法（非正整数）：保持缺省当前层。
	if got := ngPointGM(t, s, pl, "ng_em_001", "x"); got != ">gm ngpoint tester: ng_em_001 气桩功 L30/36 阴 = 36 分（满层 L36 = 42）\r" {
		t.Fatalf("非法层参应答不符: %q", got)
	}
}

func TestGMNeiGongPointNoCatalog(t *testing.T) {
	// 目录缓存注入「已试且 nil」——在仓测试造不出真·缺目录态（fallback
	// 根 ../../testdata 自带完整 share 树，空 env 根也轮得到它）。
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
	pl := s.players.AddPlayer(7, 0, "")
	pl.State, pl.haveRoleState = PlOnline, true
	pl.roleState.NeiGong = []rolestate.NeiGongBook{{ConfigID: "ng_em_001", StaticData: 1008, Level: 30}}
	if got := ngPointGM(t, s, pl); got != ">gm ngpoint tester: 没有内功目录（数据根缺 share/skill/neigong）\r" {
		t.Fatalf("无目录应答不符: %q", got)
	}
}

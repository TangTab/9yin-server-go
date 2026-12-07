package fssoloworld

// gmngbooks_test.go gm ngbooks（内功点数计算器的全目录）单测：行协议、分组
// 行序（门派 → 势力 → 江湖）、怪物内功行不列、经脉开通心法不算内功不列、
// 曲线有洞记 x、翻倍位随 NINEYIN_JIANGHU_DOUBLE 开关、无目标解析（从
// EchoConsole.command 整条走）、无目录降级、真表分组计数。夹具沿用
// gmngpoint_test.go 的 withNgPointTree。

import (
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"github.com/lizhanyin/9yin-server-go/internal/neigongdata"
)

// ngBooksGM 从 echo 入口整条跑 `gm ngbooks`（分流在目标解析之前——"ngbooks"
// 不该被当成角色名），回应答文本。
func ngBooksGM(t *testing.T, s *Server) string {
	t.Helper()
	client, server := net.Pipe()
	defer client.Close()
	done := make(chan string, 1)
	go func() {
		out, _ := io.ReadAll(client)
		done <- string(out)
	}()
	(&EchoConsole{srv: s}).command(server, "gm ngbooks")
	server.Close()
	return <-done
}

func TestGMNeiGongBooks(t *testing.T) {
	withNgPointTree(t)
	s := newNpcTestServer(t)
	if s.neiGongCatalogOf() == nil {
		t.Fatal("夹具内功目录装载失败")
	}
	restore := setJianghuDouble(neigongdata.JianghuDoubleMajor)
	defer restore()

	emPoints := make([]string, 36)
	for lv := 1; lv <= 36; lv++ {
		emPoints[lv-1] = strconv.Itoa(lv + 6) // 一内曲线 L+6
	}
	// 无妄：夹具只铺了 L1 / L75 / L86 三行，其余是洞
	jhPoints := []string{"33"}
	for lv := 2; lv <= 86; lv++ {
		switch lv {
		case 75:
			jhPoints = append(jhPoints, "122")
		case 86:
			jhPoints = append(jhPoints, "134")
		default:
			jhPoints = append(jhPoints, "x")
		}
	}
	want := ">gm ngbooks: 3 门（江湖×2=major）\r" +
		">ng_em_001|气桩功|ng_em|峨眉|门派|阴|36|0|" + strings.Join(emPoints, ",") + "\r" +
		">ng_zz_001|无名势力功|ng_zz|ng_zz|势力|-|3|0|1,2,3\r" +
		">ng_jh_201|无妄神功|ng_jh|江湖|江湖|阳|86|1|" + strings.Join(jhPoints, ",") + "\r"
	// 夹具里的 ng_jm_01 阴跷脉开通心法（ng_ 族、School=ng_jh、有档区间）不算
	// 内功：不列、不进计数。
	if got := ngBooksGM(t, s); got != want {
		t.Fatalf("gm ngbooks 应答不符:\n got: %q\nwant: %q", got, want)
	}
	// 开关 none：计数头报现值，无妄（十大江湖）不再标翻倍；点数列不变。
	restoreNone := setJianghuDouble(neigongdata.JianghuDoubleNone)
	if got := ngBooksGM(t, s); !strings.HasPrefix(got, ">gm ngbooks: 3 门（江湖×2=none）\r") ||
		!strings.Contains(got, ">ng_jh_201|无妄神功|ng_jh|江湖|江湖|阳|86|0|33,") {
		t.Fatalf("none 开关应答不符: %q", got)
	}
	restoreNone()
}

func TestGMNeiGongBooksNoCatalog(t *testing.T) {
	// 同 TestGMNeiGongPointNoCatalog：目录缓存注入「已试且 nil」。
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
	if got := ngBooksGM(t, s); got != ">gm ngbooks: 没有内功目录（数据根缺 share/skill/neigong）\r" {
		t.Fatalf("无目录应答不符: %q", got)
	}
}

// TestGMNeiGongBooksRealData 真表对拍：190 门（门派 99 / 势力 39 / 江湖 52；
// 经脉开通心法 19 门不算内功、一门不列），每行九个字段、点数列长度＝满层，
// 分组行序 门派 → 势力 → 江湖（没有「其它」）；38 家门派 / 势力的显示名按
// 客户端字表 tips.idres 的归属行逐家对拍（gmSchoolNames 的镜像）。
func TestGMNeiGongBooksRealData(t *testing.T) {
	root := strings.TrimSpace(os.Getenv("NINEYIN_DATA_ROOT"))
	if root == "" {
		root = filepath.Join("..", "..", "testdata")
	}
	if _, err := res.Stat(filepath.Join(root, "share", "skill", "neigong", "neigong.ini")); err != nil {
		t.Skipf("数据根没有 share/skill/neigong/neigong.ini（%v）；设 NINEYIN_DATA_ROOT 指向带 share 的数据根", err)
	}
	// 归属行：tips.idres 35 家＋interface.idres 的天轮寺 / 青衣阁＋南海疆域（口头）
	wantNames := map[string]string{
		"ng_jh": "江湖",
		"ng_sl": "少林", "ng_wd": "武当", "ng_em": "峨眉", "ng_gb": "丐帮", "ng_jy": "锦衣卫", "ng_jz": "君子堂",
		"ng_jl": "极乐谷", "ng_tm": "唐门", "ng_kl": "昆仑派", "ng_mj": "明教", "ng_ts": "天山", "ng_wxp": "巫墟", "ng_xt": "刑天城",
		"ng_gm": "西山古墓", "ng_hs": "华山派", "ng_cf": "长风镖局", "ng_nl": "念萝坝", "ng_dm": "达摩派", "ng_qy": "青衣阁",
		"ng_tl": "天轮寺", "ng_tyhg": "天涯海阁", "ng_whz": "望辉洲", "ng_xmg": "星渺阁", "ng_sjy": "神机营", "ng_ssg": "神水宫",
		"ng_wx": "五仙教", "ng_bh": "帮会", "ng_bg": "长乐坊", "ng_xd": "血刀堂", "ng_th": "第一轩", "ng_yh": "移花宫",
		"ng_wg": "无根门", "ng_xj": "徐家庄", "ng_sj": "沈家堡", "ng_ws": "百兽庄",
		"ng_qfg": "晴芳宫", "ng_nh": "南海疆域",
	}
	t.Setenv("NINEYIN_DATA_ROOT", root)
	resetNeiGongCatalog()
	t.Cleanup(resetNeiGongCatalog)
	s := newNpcTestServer(t)
	got := ngBooksGM(t, s)
	if !strings.HasPrefix(got, ">gm ngbooks: 190 门（江湖×2=") {
		t.Fatalf("真表计数头不符: %.60q", got)
	}
	rank := map[string]int{"门派": 0, "势力": 1, "江湖": 2, "其它": 3}
	kinds, bySchool := map[string]int{}, map[string][]string{}
	lastRank := -1
	for _, line := range strings.Split(strings.TrimSuffix(got, "\r"), "\r")[1:] {
		fields := strings.Split(strings.TrimPrefix(line, ">"), "|")
		if len(fields) != 9 {
			t.Errorf("应九个字段: %q", line)
			continue
		}
		if neigongdata.IsJingMaiOpenBook(fields[0]) {
			t.Errorf("经脉开通心法不算内功，不该进目录: %q", line)
		}
		if want, ok := wantNames[fields[2]]; !ok || fields[3] != want {
			t.Errorf("门派 / 势力 %s 显示名应为 %q，得 %q", fields[2], want, fields[3])
		}
		maxLevel, err := strconv.Atoi(fields[6])
		if err != nil || strings.Count(fields[8], ",")+1 != maxLevel {
			t.Errorf("点数列长度应＝满层: %q", line)
		}
		if rank[fields[4]] < lastRank {
			t.Errorf("分组行序乱了（门派 → 势力 → 江湖 → 其它）: %q", line)
		}
		lastRank = rank[fields[4]]
		kinds[fields[4]]++
		bySchool[fields[2]] = append(bySchool[fields[2]], fields[3]+"："+fields[1])
	}
	if kinds["门派"] != 99 || kinds["势力"] != 39 || kinds["江湖"] != 52 || kinds["其它"] != 0 {
		t.Fatalf("分组计数不符: %v", kinds)
	}
	if len(bySchool) != len(wantNames) {
		t.Fatalf("真表应 %d 家（wantNames 全数出现），得 %d", len(wantNames), len(bySchool))
	}
	// 晴芳宫 / 南海疆域 / 长乐坊三家的书（用户对照，2026-12-07）。
	for school, want := range map[string]string{
		"ng_qfg": "晴芳宫：古仙籍",
		"ng_nh":  "南海疆域：蛰龙术",
		"ng_bg":  "长乐坊：大巧若拙经,长乐坊：物我同契功",
	} {
		if got := strings.Join(bySchool[school], ","); got != want {
			t.Errorf("%s 应为「%s」，得「%s」", school, want, got)
		}
	}
}

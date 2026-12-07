package neigongdata

// books_test.go 内功点数计算器目录面（Catalog.Books，books.go）：只收 ng_ 族
// 书行、按 configID 排序、整条点数曲线带出（有洞记 BookPointHole）、没有
// 档区间的书不列、经脉开通心法（ng_jm_*）不算内功不列；真表锚点对拍。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

func TestBooksListsPlayerCurves(t *testing.T) {
	c, err := Load(writeTree(t, map[string]string{
		"share/faculty/wuxuebaseinfo.ini": "[ng_b_001]\nnWuXing=7\n",
		"share/skill/neigong/neigong.ini": "[mind_ng_a_001]\nQName=ng_a_001\nName=甲功\nStaticData=1\nSchool=ng_a\n" +
			"[ng_b_001]\nQName=ng_b_001\nName=乙功\nStaticData=2\nSchool=ng_b\n" +
			"[ng_c_001]\nQName=ng_c_001\nName=丙功\nStaticData=3\nSchool=ng_c\n" +
			// 没有显示名的书：Name 空；行里没写 School
			"[ng_e_001]\nQName=ng_e_001\nStaticData=1\n" +
			// 经脉开通心法：挂在同一张学习包表上（ng_ 族、有档区间），但不算内功，不列
			"[ng_jm_01]\nQName=ng_jm_01\nName=阴跷脉开通心法\nStaticData=1\nSchool=ng_jh\n" +
			// 没有档区间的书：点数无从查起，不列
			"[ng_d_001]\nQName=ng_d_001\nName=丁功\nStaticData=4\nSchool=ng_d\n" +
			// NPC / 怪物内功行（QName 非 ng_ 族、显示名＝QName）与 QName=0 的残片：不列
			"[mind_buff_x_001]\nQName=buff_x_001\nName=buff_x_001\nStaticData=9\nSchool=ng_mind\n" +
			"[mind_0]\nQName=0\nName=残片\nStaticData=9\nSchool=ng_jh\n",
		"share/skill/neigong/neigong_static.ini": "[1]\nMinVarPropNo=1001\nMaxVarPropNo=1003\nBelongType=ng_mp_tj\n" +
			"[2]\nMinVarPropNo=2001\nMaxVarPropNo=2003\n" +
			"[3]\nMinVarPropNo=3001\nMaxVarPropNo=3003\n" +
			"[9]\nMinVarPropNo=9001\nMaxVarPropNo=9003\n",
		// 乙功三层齐；丙功缺 L2 那一行（曲线有洞）
		"share/skill/neigong/neigong_varprop.ini": "[1001]\nLevel=1\nNeiGongLevel=7\n[1002]\nLevel=2\nNeiGongLevel=9\n[1003]\nLevel=3\nNeiGongLevel=11\n" +
			"[2001]\nLevel=1\nNeiGongLevel=33\n[2002]\nLevel=2\nNeiGongLevel=34\n[2003]\nLevel=3\nNeiGongLevel=35\n" +
			"[3001]\nLevel=1\nNeiGongLevel=40\n[3003]\nLevel=3\nNeiGongLevel=44\n" +
			"[9001]\nLevel=1\nNeiGongLevel=1\n[9002]\nLevel=2\nNeiGongLevel=2\n[9003]\nLevel=3\nNeiGongLevel=3\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	books := c.Books()
	if len(books) != 4 {
		t.Fatalf("应列 4 门（甲乙丙 + 无名书），得 %d: %+v", len(books), books)
	}
	// 按 configID 字典序：ng_a_001、ng_b_001、ng_c_001、ng_e_001
	for i, id := range []string{"ng_a_001", "ng_b_001", "ng_c_001", "ng_e_001"} {
		if books[i].ConfigID != id {
			t.Fatalf("第 %d 行应为 %s，得 %+v", i, id, books[i])
		}
	}
	a, b, e := books[0], books[1], books[3]
	// 甲功：wuxuebaseinfo 没行，阵营由 BelongType（太极）推——与 campOf 同口径
	if a.Name != "甲功" || a.School != "ng_a" || a.StaticData != 1 || a.MaxLevel != 3 || a.Camp != WuXingTaiji || len(a.Points) != 3 || a.Points[0] != 7 || a.Points[2] != 11 {
		t.Fatalf("甲功目录行不符: %+v", a)
	}
	if b.Camp != WuXingYangGang || b.Points[1] != 34 {
		t.Fatalf("乙功：阵营取 nWuXing（阳刚）、L2=34: %+v", b)
	}
	// 丙功：曲线有洞的层记 BookPointHole，其余照列；没有 wuxing / BelongType → 未归类
	h := books[2]
	if len(h.Points) != 3 || h.Points[0] != 40 || h.Points[1] != BookPointHole || h.Points[2] != 44 || h.Camp != 0 {
		t.Fatalf("丙功：L2 档缺应记洞: %+v", h)
	}
	// 无名书：Name / School 为空，曲线照带（与甲功同一条）
	if e.Name != "" || e.School != "" || e.MaxLevel != 3 || e.Points[1] != 9 {
		t.Fatalf("无名书目录行不符: %+v", e)
	}
	var nilCatalog *Catalog
	if got := nilCatalog.Books(); got != nil {
		t.Fatalf("nil 目录应回 nil: %+v", got)
	}
}

// TestRealBooksAnchors 真表锚点（docs/combat/内功点数计算.md 的曲线表）：
// 峨眉一内气桩功 36 层 L1=7 / L30=36 / L36=42，江湖无妄神功 86 层 L1=33 /
// L75=122 / L86=151；NPC / 怪物内功行（buf_* / buff_*、QName=0）一门不列。
func TestRealBooksAnchors(t *testing.T) {
	root := strings.TrimSpace(os.Getenv("NINEYIN_DATA_ROOT"))
	if root == "" {
		root = filepath.Join("..", "..", "testdata")
	}
	if _, err := res.Stat(filepath.Join(root, "share", "skill", "neigong", "neigong.ini")); err != nil {
		t.Skipf("数据根没有 share/skill/neigong/neigong.ini（%v）；设 NINEYIN_DATA_ROOT 指向带 share 的数据根", err)
	}
	c, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	books := c.Books()
	if len(books) != 190 {
		t.Errorf("真表应列 190 门（门派 99 / 势力 39 / 江湖 52；经脉开通心法 19 门不算内功不列），得 %d", len(books))
	}
	byID := map[string]BookEntry{}
	for _, b := range books {
		byID[b.ConfigID] = b
		if !strings.HasPrefix(b.ConfigID, "ng_") || IsJingMaiOpenBook(b.ConfigID) || b.MaxLevel < 1 || len(b.Points) != int(b.MaxLevel) {
			t.Errorf("目录行不是 ng_ 族书（或混进了开通心法）或曲线长度与满层不符: %+v", b)
		}
	}
	for id, want := range map[string]struct {
		name, school string
		max          int32
		l1, mid, end int32
		midAt        int // mid 所在层（1 起）
	}{
		"ng_em_001":  {"气桩功", "ng_em", 36, 7, 36, 42, 30},
		"ng_jh_201":  {"无妄神功", "ng_jh", 86, 33, 122, 151, 75},
		"ng_jh_001":  {"坐忘功", "ng_jh", 42, 1, 30, 42, 30},
		"ng_sl_006":  {"苦行禅功", "ng_sl", 49, 67, 131, 131, 49},
		"ng_xj_001":  {"三清真气", "ng_xj", 108, 7, 47, 131, 41},
		"ng_wd_101":  {"会意功（武当）", "ng_wd", 5, 67, 105, 141, 3},
		"ng_jysg":    {"九阳神功", "ng_jh", 9, 48, 0, 160, 0},
		"ng_jh_507":  {"葵花宝典（第一重）", "ng_jh", 49, 63, 111, 111, 49},
		"ng_wxp_006": {"巫雷天章", "ng_wxp", 49, 67, 131, 131, 49},
	} {
		b, ok := byID[id]
		if !ok {
			t.Errorf("真表缺 %s", id)
			continue
		}
		if b.Name != want.name || b.School != want.school || b.MaxLevel != want.max || b.Points[0] != want.l1 || b.Points[want.max-1] != want.end {
			t.Errorf("%s 目录行不符: %+v", id, b)
		}
		if want.midAt > 0 && b.Points[want.midAt-1] != want.mid {
			t.Errorf("%s L%d = %d，want %d", id, want.midAt, b.Points[want.midAt-1], want.mid)
		}
	}
	for _, junk := range []string{"0", "buff_wyjts2_004", "buf_ng_shp_pt_001"} {
		if _, ok := byID[junk]; ok {
			t.Errorf("非玩家书 %s 不该进目录", junk)
		}
	}
	// 经脉开通心法（真表 ng_jm_01…ng_jm_19，各 1 层记 1 点）：不算内功，一门不列
	for i := 1; i <= 19; i++ {
		id := fmt.Sprintf("ng_jm_%02d", i)
		if _, ok := byID[id]; ok {
			t.Errorf("经脉开通心法 %s 不算内功，不该进目录", id)
		}
	}
}

// TestIsJingMaiOpenBook 开通心法的判定口径：按 QName 前缀 ng_jm_，首尾空白
// 不影响；内功书、空串、同前缀词的其它族一律不算。
func TestIsJingMaiOpenBook(t *testing.T) {
	for _, id := range []string{"ng_jm_01", "ng_jm_19", " ng_jm_05 "} {
		if !IsJingMaiOpenBook(id) {
			t.Errorf("%q 应是经脉开通心法", id)
		}
	}
	for _, id := range []string{"ng_em_001", "ng_jh_001", "ng_jm", "ng_jmx_01", "ng_j_01", "", "  "} {
		if IsJingMaiOpenBook(id) {
			t.Errorf("%q 不是经脉开通心法", id)
		}
	}
}

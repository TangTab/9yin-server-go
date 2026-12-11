package fssoloworld

// bookorder_test.go 页序 / 篇序（bookorder.go）：内功与武学的页（每页 +1、须按序）、
// 篇（按档位：先到上一篇档）、官方门槛行优先、概率表上限（单行固定 / 多行摇值只管
// 新学）、武学已学抬上限的 MaxLevel 行级增量；真实数据根核对（NINEYIN_BOOK_ROOT）。

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/itemdata"
	"github.com/lizhanyin/9yin-server-go/internal/neigongdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// 武学目标：仓内技能产物里的徒手招式（skillFixture 同源）。
const bookOrderSkill = "CS_jh_cqgf04"

// bookOrderFixture 书类微型产物（path_config 登记为 SkillBook 档）＋门槛表＋概率表，
// 挂在内功点数宿主上（ng_jh_201 目录满层 3；玩家已学 ng_x 1 层）。功能包无读条＝
// 瞬时使用。
//
// 内功 ng_jh_201：
//
//	页   bo_ng_p1（1）/ p2（2，官方门槛 8002＝[1,1]）/ p3（3，没写条件）/ p5（标称 5）
//	篇   bo_ng_rm（1，没写条件）/ zj（2，门槛 8004 缺节）/ gj（3，门槛 8004 缺节）
//	     bo_ng_gj_free（3，没写条件）/ bo_ng_school（3，门槛是门派类）
//	     bo_ng_tbl（无 SkillMaxLevel，概率表单行 1=2）/ bo_ng_roll（多行 1 | 3,4）
//	     bo_ng_none（都没有）
//
// 武学 CS_jh_cqgf04（目录满层＝逐级行数）：
//
//	页   bo_wx_p1（1）/ p2（2）/ p3（3，官方门槛 8001＝[2,2]）/ p4（4，门槛 8004 缺节）
//	     bo_wx_p5（5，没写条件）/ p6（6，门槛 8004 缺节）/ p7（7，官方门槛 8008＝[6,6]）
//	篇   bo_wx_rm（2，没写条件）/ jj（4，门槛 8004 缺节）/ bo_wx_gate（6，官方门槛 8005＝[3,5]）
//	     bo_wx_jj5（5，官方门槛 8009＝[4,4]——真实数据的进阶篇形态）；bo_wx_tbl（1=5）/
//	     bo_wx_roll（2 | 6）/ bo_wx_none
//	     bo_wx_six（6）/ bo_wx_seven（7）：script=SkillBook 的「某招 6 / 7」（条件号缺节、
//	     按篇序兜底——真实数据「蜻蜓点水6 / 7」的形态）
//
// 页与篇混用（页 5~7 与 bo_wx_jj5 / six / seven 是给 TestBookOrderChapterThenPage 的）。
//
// 内功 ng_z（目录满层 3）：页 bo_z_p1（1）/ bo_z_p2（2）；篇 bo_z_tbl（概率表单行 1=2，
// 没有别的篇垫它下面）/ bo_z_gj（3，门槛 8004 缺节）——高阶篇的下限只由表定篇提供。
//
// 内功 ng_x（目录满层 5）只有第 1、3 页（中间缺第 2 页）：bo_x_p1 / bo_x_p3——页序不许
// 跳；bo_x_p2t（2）script 写成 SkillBook、物品类型 2017——按物品类型算页。
//
// 轻功实例 QG_JH_04_001（目录静态满层 5；类别 qinggong_4 玩家已学）的页书——ItemType 27、
// script 写 SkillBook、SkillMaxLevel＝第几页（通天步法一类的形态）：
//
//	页   bo_qg_p1（1，官方门槛 8006＝Type 4 须已学 qinggong_4）/ p2（2，官方门槛 8007＝
//	     QingGongContainer [1,1]）/ p3（3，门槛 8004 缺节）/ p5（5，没写条件）
//	     bo_qg_tbl（没写上限，概率表单行 1=1——一遍学会的轻功书）
//
// 可修炼满层曲线 share/faculty/wuxuelevelinfo.ini：招式 7 行＝满层 8（目录逐级行数不止 8）、
// 轻功实例 4 行＝满层 5。bo_wx_big（标称 12，没写条件）用来验「书的上限夹到可修炼满层」。
// 页号超出满层的页 bo_wx_p9（9，没写条件）/ bo_qg_p7（轻功 7，没写条件）给
// TestBookOrderPageBeyondFull：页序按页号判，不拿夹到满层后的上限判。
func bookOrderFixture(t *testing.T) *skillFixture {
	t.Helper()
	f := withNeiGongPointHost(t)
	root := jingMaiRoots()[0]
	curve := ""
	for level := 1; level <= 7; level++ {
		curve += fmt.Sprintf("r=%d,%d,172\n", level, level*1000)
	}
	qgCurve := ""
	for level := 1; level <= 4; level++ {
		qgCurve += fmt.Sprintf("r=%d,%d,172\n", level, level*8000)
	}
	files := map[string]string{
		"share/rule/condition.ini": "[8001]\nType=3\nName=SkillContainer\nPara1=" + bookOrderSkill + "\nPara2=MaxLevel\nmin=2\nmax=2\n" +
			"[8002]\nType=3\nName=NeiGongContainer\nPara1=ng_jh_201\nPara2=MaxLevel\nmin=1\nmax=1\n" +
			"[8003]\nType=1\nName=School\nmin=school_wd\n" +
			"[8005]\nType=3\nName=SkillContainer\nPara1=" + bookOrderSkill + "\nPara2=MaxLevel\nmin=3\nmax=5\n" +
			"[8008]\nType=3\nName=SkillContainer\nPara1=" + bookOrderSkill + "\nPara2=MaxLevel\nmin=6\nmax=6\n" +
			"[8009]\nType=3\nName=SkillContainer\nPara1=" + bookOrderSkill + "\nPara2=MaxLevel\nmin=4\nmax=4\n" +
			"[8006]\nType=4\nName=QingGongRec\nPara1=0\nPara2=qinggong_4\nmin=0\nDesc=desc_qg_cat\n" +
			"[8007]\nType=3\nName=QingGongContainer\nPara1=QG_JH_04_001\nPara2=MaxLevel\nmin=1\nmax=1\nDesc=desc_qg_p2\n",
		"share/skill/skill_maxlevel.ini": "//配置规则：\n[bo_ng_tbl]\n1=2,,,,,,,,,,\n[bo_ng_tbl_dup]\n0.5=2,,,,,,,,,,\n0.5=2,,,,,,,,,,\n" +
			"[bo_ng_roll]\n0.5=1,,,,,,,,,,\n0.5=3,4,,,,,,,\n" +
			"[bo_wx_tbl]\n1=5,,,,,,,,,,\n[bo_wx_roll]\n0.5=2,,,,,,,,,,\n0.5=6,,,,,,,,,,\n[bo_z_tbl]\n1=2,,,,,,,,,,\n[bo_qg_tbl]\n1=1,,,,,,,,,,\n",
		"share/faculty/wuxuelevelinfo.ini":       "[" + bookOrderSkill + "]\n" + curve + "[QG_JH_04_001]\n" + qgCurve,
		"share/skill/qinggong/qgdefine.ini":      "[qinggong_4]\nName=八步登空\nType=4\nConsume=10\n",
		"share/skill/qinggong/qgskill.ini":       "[QG_JH_04_001]\nscript=QGSkill\nStaticData=4001\nItemType=1005\nQTypeID=5\nName=八步登空\n",
		"share/skill/qinggong/qgskillstatic.ini": "[4001]\nMinVarPropNo=400101\nMaxVarPropNo=400105\nQingGongName=qinggong_4\nQingGongType=4\n",
		"share/skill/qinggong/qgskillprop.ini":   "[400101]\nLevel=1\n[400102]\nLevel=2\n[400103]\nLevel=3\n[400104]\nLevel=4\n[400105]\nLevel=5\n",
		"share/skill/qinggong/qgactiverule.ini":  "[ng_test]\nr=QG_JH_04_001\n",
	}
	for name, body := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	resetBookGates()
	t.Cleanup(resetBookGates)
	resetBookOrder()
	t.Cleanup(resetBookOrder)
	// 曲线表是新写的：内功目录重装；轻功目录 / 技能目录是进程级缓存，换数据根要强制重装。
	resetNeiGongCatalog()
	qgResetCatalogs()
	t.Cleanup(func() {
		qgResetCatalogs()
		entergen.SetQingGongRowSource(nil)
		entergen.SetQingGongHighLearned(nil)
		entergen.SetQingGongActiveSource(nil)
		entergen.SetQingGongTotalSource(nil)
		entergen.SetSkillRowSource(nil)
		entergen.SetNormalAttackRowSource(nil)
	})

	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rows := ""
	for _, b := range []struct {
		id, script, pack, extra string
		itemType                int
	}{
		{"bo_ng_p1", "SkillPage", "1", ` SkillMaxLevel="1"`, 21},
		{"bo_ng_p2", "SkillPage", "1", ` SkillMaxLevel="2" UseCondition="8002"`, 21},
		{"bo_ng_p3", "SkillPage", "1", ` SkillMaxLevel="3"`, 21},
		{"bo_ng_p5", "SkillPage", "1", ` SkillMaxLevel="5"`, 21},
		{"bo_ng_rm", "SkillBook", "1", ` SkillMaxLevel="1"`, 21},
		{"bo_ng_zj", "SkillBook", "1", ` SkillMaxLevel="2" UseCondition="8004"`, 21},
		{"bo_ng_gj", "SkillBook", "1", ` SkillMaxLevel="3" UseCondition="8004"`, 21},
		{"bo_ng_gj_free", "SkillBook", "1", ` SkillMaxLevel="3"`, 21},
		{"bo_ng_school", "SkillBook", "1", ` SkillMaxLevel="3" UseCondition="8003"`, 21},
		{"bo_ng_tbl", "SkillBook", "1", "", 21},
		{"bo_ng_roll", "SkillBook", "1", "", 21},
		{"bo_ng_none", "SkillBook", "1", "", 21},
		{"bo_z_p1", "SkillPage", "3", ` SkillMaxLevel="1"`, 21},
		{"bo_z_p2", "SkillPage", "3", ` SkillMaxLevel="2"`, 21},
		{"bo_z_tbl", "SkillBook", "3", "", 21},
		{"bo_z_gj", "SkillBook", "3", ` SkillMaxLevel="3" UseCondition="8004"`, 21},
		{"bo_x_p1", "SkillPage", "4", ` SkillMaxLevel="1"`, 21},
		{"bo_x_p3", "SkillPage", "4", ` SkillMaxLevel="3"`, 21},
		{"bo_x_p2t", "SkillBook", "4", ` SkillMaxLevel="2"`, 2017},
		{"bo_wx_p1", "SkillPage", "2", ` SkillMaxLevel="1"`, 23},
		{"bo_wx_p2", "SkillPage", "2", ` SkillMaxLevel="2"`, 23},
		{"bo_wx_p3", "SkillPage", "2", ` SkillMaxLevel="3" UseCondition="8001"`, 23},
		{"bo_wx_p4", "SkillPage", "2", ` SkillMaxLevel="4" UseCondition="8004"`, 23},
		{"bo_wx_p5", "SkillPage", "2", ` SkillMaxLevel="5"`, 23},
		{"bo_wx_p6", "SkillPage", "2", ` SkillMaxLevel="6" UseCondition="8004"`, 23},
		{"bo_wx_p7", "SkillPage", "2", ` SkillMaxLevel="7" UseCondition="8008"`, 23},
		{"bo_wx_jj5", "SkillBook", "2", ` SkillMaxLevel="5" UseCondition="8009"`, 23},
		{"bo_wx_six", "SkillBook", "2", ` SkillMaxLevel="6" UseCondition="8004"`, 23},
		{"bo_wx_seven", "SkillBook", "2", ` SkillMaxLevel="7" UseCondition="8004"`, 23},
		{"bo_wx_rm", "SkillBook", "2", ` SkillMaxLevel="2"`, 23},
		{"bo_wx_jj", "SkillBook", "2", ` SkillMaxLevel="4" UseCondition="8004"`, 23},
		{"bo_wx_tbl", "SkillBook", "2", "", 23},
		{"bo_wx_gate", "SkillBook", "2", ` SkillMaxLevel="6" UseCondition="8005"`, 23},
		{"bo_wx_roll", "SkillBook", "2", "", 23},
		{"bo_wx_none", "SkillBook", "2", "", 23},
		{"bo_wx_big", "SkillBook", "2", ` SkillMaxLevel="12"`, 23},
		{"bo_wx_p9", "SkillPage", "2", ` SkillMaxLevel="9"`, 23},
		{"bo_qg_p7", "SkillBook", "5", ` SkillMaxLevel="7"`, 27},
		{"bo_qg_p1", "SkillBook", "5", ` SkillMaxLevel="1" UseCondition="8006"`, 27},
		{"bo_qg_p2", "SkillBook", "5", ` SkillMaxLevel="2" UseCondition="8007"`, 27},
		{"bo_qg_p3", "SkillBook", "5", ` SkillMaxLevel="3" UseCondition="8004"`, 27},
		{"bo_qg_p5", "SkillBook", "5", ` SkillMaxLevel="5"`, 27},
		{"bo_qg_tbl", "SkillBook", "5", "", 27},
	} {
		rows += fmt.Sprintf("\t<Property ID=%q script=%q ItemType=\"%d\" ViewID=\"1\" Name=%q FuncPack=\"1\" LearnSkillPack=%q%s/>\n",
			b.id, b.script, b.itemType, b.id, b.pack, b.extra)
	}
	write("path_config.xml", `<Object><Property ID="10" Type="SkillBook" Path="SkillBook.xml"/></Object>`)
	write("SkillBook.xml", "<Object>\n"+rows+"</Object>")
	write("item_learn_skill_static.xml", `<Object><Property ID="1" TragetID="ng_jh_201"/><Property ID="2" TragetID="`+bookOrderSkill+`"/>`+
		`<Property ID="3" TragetID="ng_z"/><Property ID="4" TragetID="ng_x"/><Property ID="5" TragetID="QG_JH_04_001"/></Object>`)
	write("item_func_static.xml", `<Object><Property ID="1"/></Object>`)
	t.Setenv("NINEYIN_ITEM_XML", dir)
	resetItemCatalog()
	f.pl.roleState.NeiGong = []rolestate.NeiGongBook{{ConfigID: "ng_x", Level: 1, MaxLevel: 5}}
	f.pl.roleState.QingGongCategories = []string{"qinggong_4"}
	f.s.jingMaiLoginPrepare(f.pl)
	f.take()
	return f
}

// pinBookRoll 摇值缝钉死：pick ∈ [0,1) 选概率行、index 选行内等级；测试结束还原。
func pinBookRoll(t *testing.T, pick float64, index int) {
	t.Helper()
	roll, rollInt := bookRoll, bookRollInt
	bookRoll, bookRollInt = func() float64 { return pick }, func(n int) int { return index }
	t.Cleanup(func() { bookRoll, bookRollInt = roll, rollInt })
}

// bagBooks 背包从第 5 格起依次放这些书。
func bagBooks(st *rolestate.RoleState, ids ...string) {
	st.BagItems = nil
	for i, id := range ids {
		st.BagItems = append(st.BagItems, bookRow(5+i, id, int64(i+1)))
	}
}

// useBook 用背包第 slot 格的书：返回是否受理；受理时这件必被扣掉，拒收时不动。
func useBook(t *testing.T, f *skillFixture, slot int32) bool {
	t.Helper()
	before := len(f.pl.roleState.BagItems)
	if before == 0 {
		t.Fatal("背包是空的（用例没放书）")
	}
	f.s.dispatchCustom(f.pl, useMsg(2, slot, 1))
	frames := f.take()
	used := len(frames) > 0
	want := before
	if used {
		want--
	}
	if len(f.pl.roleState.BagItems) != want {
		t.Fatalf("受理应扣 1 件、拒收不动: bag %d → %d（受理 %t）frames=% x", before, len(f.pl.roleState.BagItems), used, frames)
	}
	return used
}

func neigongCapOf(st *rolestate.RoleState, configID string) int {
	if book := equipBookOf(st, configID); book != nil {
		return book.MaxLevel
	}
	return 0
}

func skillMaxOf(st *rolestate.RoleState, configID string) int {
	for _, have := range st.Skills {
		if have.ConfigID == configID {
			return have.MaxLevel
		}
	}
	return 0
}

// 内功页序：未学只认第 1 页；已学恰好下一页（有官方门槛行的按门槛、没有的按页序）；
// 标称上限夹到目录满层。
func TestBookOrderNeiGongPages(t *testing.T) {
	f := bookOrderFixture(t)
	st := &f.pl.roleState

	bagBooks(st, "bo_ng_p3", "bo_ng_p1", "bo_ng_p2", "bo_ng_p5")
	if useBook(t, f, 5) || neigongCapOf(st, "ng_jh_201") != 0 {
		t.Fatalf("未学时用第 3 页应拒（页序：只能从第 1 页起）: cap=%d", neigongCapOf(st, "ng_jh_201"))
	}
	if !useBook(t, f, 6) || neigongCapOf(st, "ng_jh_201") != 1 {
		t.Fatalf("第 1 页应学会且上限 1: cap=%d", neigongCapOf(st, "ng_jh_201"))
	}
	if useBook(t, f, 5) || neigongCapOf(st, "ng_jh_201") != 1 {
		t.Fatalf("上限 1 时用第 3 页应拒（跳页）: cap=%d", neigongCapOf(st, "ng_jh_201"))
	}
	if !useBook(t, f, 7) || neigongCapOf(st, "ng_jh_201") != 2 {
		t.Fatalf("第 2 页应抬到 2（官方门槛 [1,1]）: cap=%d", neigongCapOf(st, "ng_jh_201"))
	}
	bagBooks(st, "bo_ng_p2")
	if useBook(t, f, 5) || neigongCapOf(st, "ng_jh_201") != 2 {
		t.Fatalf("上限 2 时再用第 2 页应拒（门槛 [1,1] 不过）: cap=%d", neigongCapOf(st, "ng_jh_201"))
	}
	bagBooks(st, "bo_ng_p3", "bo_ng_p5")
	if !useBook(t, f, 5) || neigongCapOf(st, "ng_jh_201") != 3 {
		t.Fatalf("第 3 页（无门槛行，页序兜底）应抬到 3: cap=%d", neigongCapOf(st, "ng_jh_201"))
	}
	if useBook(t, f, 6) || neigongCapOf(st, "ng_jh_201") != 3 {
		t.Fatalf("标称 5 页夹到目录满层 3、不抬上限应拒: cap=%d", neigongCapOf(st, "ng_jh_201"))
	}

	// 只有页、没有篇可垫的目标（ng_z）：页序照拦跳页——未学用第 2 页拒，第 1 页后第 2 页抬到 2。
	bagBooks(st, "bo_z_p2", "bo_z_p1")
	if useBook(t, f, 5) || neigongCapOf(st, "ng_z") != 0 {
		t.Fatalf("未学时用第 2 页应拒: cap=%d", neigongCapOf(st, "ng_z"))
	}
	if !useBook(t, f, 6) || neigongCapOf(st, "ng_z") != 1 {
		t.Fatalf("第 1 页应学会且上限 1: cap=%d", neigongCapOf(st, "ng_z"))
	}
	bagBooks(st, "bo_z_p2")
	if !useBook(t, f, 5) || neigongCapOf(st, "ng_z") != 2 {
		t.Fatalf("第 2 页应抬到 2: cap=%d", neigongCapOf(st, "ng_z"))
	}

	// 页有缺口（ng_x 只有第 1、3 页）：页序仍不许跳——上限 1 时用第 3 页拒（页不是篇，
	// 第 1 页不能当档位垫）。script 写成 SkillBook 的书页（bo_x_p2t，物品类型 2017）按
	// 物品类型算页：未学拒，第 1 页后它就是下一页。
	st.NeiGong[0].MaxLevel = 0
	bagBooks(st, "bo_x_p2t", "bo_x_p1", "bo_x_p3", "bo_x_p2t")
	if useBook(t, f, 5) || neigongCapOf(st, "ng_x") != 0 {
		t.Fatalf("未学时用第 2 页（script=SkillBook、类型 2017）应拒: cap=%d", neigongCapOf(st, "ng_x"))
	}
	if !useBook(t, f, 6) || neigongCapOf(st, "ng_x") != 1 {
		t.Fatalf("第 1 页应把 ng_x 抬到 1: cap=%d", neigongCapOf(st, "ng_x"))
	}
	if useBook(t, f, 7) || neigongCapOf(st, "ng_x") != 1 {
		t.Fatalf("缺第 2 页时用第 3 页应拒（跳页）: cap=%d", neigongCapOf(st, "ng_x"))
	}
	if !useBook(t, f, 8) || neigongCapOf(st, "ng_x") != 2 {
		t.Fatalf("第 2 页（类型 2017）应抬到 2: cap=%d", neigongCapOf(st, "ng_x"))
	}
}

// 内功篇序：写了条件号而条件表缺节的篇须先到上一篇档；没写条件的篇官方不限顺序
// （未学可直接用）；门派类门槛行在表里＝以它为准（整本直给）；概率表单行＝固定档。
func TestBookOrderNeiGongChapters(t *testing.T) {
	f := bookOrderFixture(t)
	st := &f.pl.roleState

	// 没写条件的高阶篇（同目标有更低的篇）：官方不限顺序——未学直接 3。
	bagBooks(st, "bo_ng_gj_free")
	if !useBook(t, f, 5) || neigongCapOf(st, "ng_jh_201") != 3 {
		t.Fatalf("没写条件的高阶篇应整本直给 3: cap=%d", neigongCapOf(st, "ng_jh_201"))
	}
	st.NeiGong = st.NeiGong[:1] // 撤回，重来

	// 门派篇：门槛行是门派类（本链不判 → 放行），有官方门槛行就不套篇序——未学直接 3。
	bagBooks(st, "bo_ng_school")
	if !useBook(t, f, 5) || neigongCapOf(st, "ng_jh_201") != 3 {
		t.Fatalf("门派篇应整本直给 3: cap=%d", neigongCapOf(st, "ng_jh_201"))
	}
	st.NeiGong = st.NeiGong[:1] // 撤回，重来

	bagBooks(st, "bo_ng_gj", "bo_ng_zj", "bo_ng_rm", "bo_ng_tbl")
	if useBook(t, f, 5) || neigongCapOf(st, "ng_jh_201") != 0 {
		t.Fatalf("未学时用高阶篇应拒（篇序：上一篇档 2）: cap=%d", neigongCapOf(st, "ng_jh_201"))
	}
	if useBook(t, f, 6) || neigongCapOf(st, "ng_jh_201") != 0 {
		t.Fatalf("未学时用中阶篇应拒（篇序：上一篇档 1）: cap=%d", neigongCapOf(st, "ng_jh_201"))
	}
	if !useBook(t, f, 7) || neigongCapOf(st, "ng_jh_201") != 1 {
		t.Fatalf("入门篇应学会且上限 1: cap=%d", neigongCapOf(st, "ng_jh_201"))
	}
	if useBook(t, f, 5) || neigongCapOf(st, "ng_jh_201") != 1 {
		t.Fatalf("上限 1 时用高阶篇应拒（须先到 2）: cap=%d", neigongCapOf(st, "ng_jh_201"))
	}
	if !useBook(t, f, 8) || neigongCapOf(st, "ng_jh_201") != 2 {
		t.Fatalf("概率表单行的篇（1=2）应抬到 2: cap=%d", neigongCapOf(st, "ng_jh_201"))
	}
	if !useBook(t, f, 5) || neigongCapOf(st, "ng_jh_201") != 3 {
		t.Fatalf("上限 2 时高阶篇应抬到 3: cap=%d", neigongCapOf(st, "ng_jh_201"))
	}

	// 上一篇档只由概率表单行的篇提供（ng_z：页 1 / 2、表定篇 1=2、上限 3 的篇）：上限 1 时
	// 高阶篇拒，表定篇抬到 2 后放行。
	bagBooks(st, "bo_z_p1")
	if !useBook(t, f, 5) || neigongCapOf(st, "ng_z") != 1 {
		t.Fatalf("第 1 页应把 ng_z 学会、上限 1: cap=%d", neigongCapOf(st, "ng_z"))
	}
	bagBooks(st, "bo_z_gj")
	if useBook(t, f, 5) || neigongCapOf(st, "ng_z") != 1 {
		t.Fatalf("上限 1 时用上限 3 的篇应拒（须先到表定篇的 2）: cap=%d", neigongCapOf(st, "ng_z"))
	}
	bagBooks(st, "bo_z_tbl")
	if !useBook(t, f, 5) || neigongCapOf(st, "ng_z") != 2 {
		t.Fatalf("表定篇（1=2）应抬到 2: cap=%d", neigongCapOf(st, "ng_z"))
	}
	bagBooks(st, "bo_z_gj")
	if !useBook(t, f, 5) || neigongCapOf(st, "ng_z") != 3 {
		t.Fatalf("上限 2 时上限 3 的篇应抬到 3: cap=%d", neigongCapOf(st, "ng_z"))
	}
}

// 整本摇值书（概率表多行）：上限＝摇值（夹目录满层），只管新学；摇值缝选定行与行内
// 等级。声明不了上限的旧书仍学会 1 层。
func TestBookOrderRolledAndLegacyBook(t *testing.T) {
	f := bookOrderFixture(t)
	st := &f.pl.roleState

	pinBookRoll(t, 0.3, 0) // 首行（1）
	bagBooks(st, "bo_ng_roll")
	if !useBook(t, f, 5) || neigongCapOf(st, "ng_jh_201") != 1 {
		t.Fatalf("摇值书首行应学会且上限 1: cap=%d", neigongCapOf(st, "ng_jh_201"))
	}
	bagBooks(st, "bo_ng_roll")
	if useBook(t, f, 5) || neigongCapOf(st, "ng_jh_201") != 1 {
		t.Fatalf("整本摇值书只管新学：已学再用应拒: cap=%d", neigongCapOf(st, "ng_jh_201"))
	}
	st.NeiGong = st.NeiGong[:1]

	pinBookRoll(t, 0.9, 1) // 次行（3,4）取 4 → 夹到目录满层 3
	bagBooks(st, "bo_ng_roll")
	if !useBook(t, f, 5) || neigongCapOf(st, "ng_jh_201") != 3 {
		t.Fatalf("摇值书次行应学会、夹到 3: cap=%d", neigongCapOf(st, "ng_jh_201"))
	}
	st.NeiGong = st.NeiGong[:1]

	bagBooks(st, "bo_ng_none")
	if !useBook(t, f, 5) || neigongCapOf(st, "ng_jh_201") != 1 {
		t.Fatalf("声明不了上限的书应学会 1 层（旧口径）: cap=%d", neigongCapOf(st, "ng_jh_201"))
	}
}

// 武学页序：学会时 MaxLevel＝书的上限（第 1 页＝1），已学按序抬上限，SkillContainer
// 门槛取技能行 MaxLevel，门槛行缺节时页序兜底。
func TestBookOrderSkillPages(t *testing.T) {
	f := bookOrderFixture(t)
	st := &f.pl.roleState
	skill, err := f.s.skillCatalog().Definition(bookOrderSkill, 1)
	if err != nil {
		t.Fatal(err)
	}
	if skill.Levels < 4 {
		t.Fatalf("夹具招式逐级行数 %d 不足以验证页序", skill.Levels)
	}

	bagBooks(st, "bo_wx_p3", "bo_wx_p1", "bo_wx_p2")
	if useBook(t, f, 5) || len(st.Skills) != 0 {
		t.Fatalf("未学时用第 3 页应拒: skills=%+v", st.Skills)
	}
	if !useBook(t, f, 6) || len(st.Skills) != rowsWithForms(f.s, bookOrderSkill) || st.Skills[0].ConfigID != bookOrderSkill ||
		st.Skills[0].Level != 1 || st.Skills[0].MaxLevel != 1 {
		t.Fatalf("第 1 页应学会、层数 1、上限 1: %+v", st.Skills)
	}
	if !useBook(t, f, 7) || skillMaxOf(st, bookOrderSkill) != 2 {
		t.Fatalf("第 2 页应抬上限到 2: max=%d", skillMaxOf(st, bookOrderSkill))
	}
	bagBooks(st, "bo_wx_p3")
	if !useBook(t, f, 5) || skillMaxOf(st, bookOrderSkill) != 3 {
		t.Fatalf("第 3 页（官方门槛 [2,2]）应抬到 3: max=%d", skillMaxOf(st, bookOrderSkill))
	}
	bagBooks(st, "bo_wx_p3")
	if useBook(t, f, 5) || skillMaxOf(st, bookOrderSkill) != 3 {
		t.Fatalf("上限 3 时再用第 3 页应拒（门槛 [2,2] 不过、也不抬上限）: max=%d", skillMaxOf(st, bookOrderSkill))
	}
	// 第 4 页的门槛 8004 在表里缺节 → 页序兜底：当前 3 → 4。
	bagBooks(st, "bo_wx_p4")
	if !useBook(t, f, 5) || skillMaxOf(st, bookOrderSkill) != 4 {
		t.Fatalf("第 4 页（门槛缺节，页序兜底）应抬到 4: max=%d", skillMaxOf(st, bookOrderSkill))
	}
	if st.Skills[0].Level != 1 || len(st.Skills) != rowsWithForms(f.s, bookOrderSkill) {
		t.Fatalf("页只抬上限、层数不动、不追加行: %+v", st.Skills)
	}
}

// 武学学会簇与抬上限的帧形：学会＝View40 追加行 → MaxLevel（书的上限）→ CanUse →
// m141 → m1 → 扣件对；抬上限＝只有 MaxLevel 行级增量＋扣件对。
func TestBookOrderSkillFrames(t *testing.T) {
	f := bookOrderFixture(t)
	st := &f.pl.roleState

	bagBooks(st, "bo_wx_p1")
	f.s.dispatchCustom(f.pl, useMsg(2, 5, 1))
	frames := f.take()
	learned, err := skillMaxLevelFrame(1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) < 6 || frames[0][0] != 0x18 || !containsFrame(frames, learned) {
		t.Fatalf("学会簇应 View40 追加行 + MaxLevel=1 帧: % x", frames)
	}
	if skillMaxOf(st, bookOrderSkill) != 1 {
		t.Fatalf("第 1 页学会上限应为 1: %+v", st.Skills)
	}

	bagBooks(st, "bo_wx_p2")
	f.s.dispatchCustom(f.pl, useMsg(2, 5, 1))
	frames = f.take()
	raised, err := skillMaxLevelFrame(1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) < 3 || !containsFrame(frames, raised) {
		t.Fatalf("抬上限应发行级增量 MaxLevel=2: % x", frames)
	}
	for _, frame := range frames {
		if frame[0] == 0x18 || frame[0] == 0x1e {
			t.Fatalf("抬上限不应有行新增 / 自定义通知（m141/m1）: % x", frame)
		}
	}
	if skillMaxOf(st, bookOrderSkill) != 2 || st.Skills[0].Level != 1 || len(st.Skills) != rowsWithForms(f.s, bookOrderSkill) || len(st.BagItems) != 0 {
		t.Fatalf("抬上限落账异常: %+v bag=%+v", st.Skills, st.BagItems)
	}
}

// 武学篇序与概率表：写了条件号而条件表缺节的进阶篇须先到入门篇的档；没写条件的篇不限
// 顺序；概率表单行＝固定档；整本摇值书只管新学；声明不了上限的书回落可修炼满层。
func TestBookOrderSkillChapters(t *testing.T) {
	f := bookOrderFixture(t)
	st := &f.pl.roleState
	skill, err := f.s.skillCatalog().Definition(bookOrderSkill, 1)
	if err != nil {
		t.Fatal(err)
	}

	bagBooks(st, "bo_wx_jj")
	if useBook(t, f, 5) || len(st.Skills) != 0 {
		t.Fatalf("未学时用进阶篇（门槛缺节）应拒（篇序：上一篇档 2）: skills=%+v", st.Skills)
	}
	bagBooks(st, "bo_wx_rm")
	if !useBook(t, f, 5) || skillMaxOf(st, bookOrderSkill) != 2 {
		t.Fatalf("入门篇应学会、上限 2: max=%d", skillMaxOf(st, bookOrderSkill))
	}
	bagBooks(st, "bo_wx_jj")
	if !useBook(t, f, 5) || skillMaxOf(st, bookOrderSkill) != 4 {
		t.Fatalf("进阶篇应抬到 4: max=%d", skillMaxOf(st, bookOrderSkill))
	}
	bagBooks(st, "bo_wx_p3")
	if useBook(t, f, 5) || skillMaxOf(st, bookOrderSkill) != 4 {
		t.Fatalf("上限 4 时第 3 页不抬上限应拒: max=%d", skillMaxOf(st, bookOrderSkill))
	}
	// 概率表单行＝固定档的篇（1=5）：在进阶篇（4）之上，上限 4 时抬到 5。
	bagBooks(st, "bo_wx_tbl")
	if !useBook(t, f, 5) || skillMaxOf(st, bookOrderSkill) != 5 {
		t.Fatalf("概率表单行的篇（1=5）应抬到 5: max=%d", skillMaxOf(st, bookOrderSkill))
	}
	st.Skills = nil

	// 没写条件的篇（表定 1=5，同目标有更低的入门 / 进阶篇）官方不限顺序：未学直接到 5。
	bagBooks(st, "bo_wx_tbl")
	if !useBook(t, f, 5) || len(st.Skills) != rowsWithForms(f.s, bookOrderSkill) || st.Skills[0].Level != 1 || skillMaxOf(st, bookOrderSkill) != 5 {
		t.Fatalf("没写条件的篇应未学直接到 5、层数 1: %+v", st.Skills)
	}
	st.Skills = nil

	pinBookRoll(t, 0.9, 0)
	bagBooks(st, "bo_wx_roll")
	if !useBook(t, f, 5) || skillMaxOf(st, bookOrderSkill) != 6 {
		t.Fatalf("摇值书次行应学会、上限 6: max=%d", skillMaxOf(st, bookOrderSkill))
	}
	bagBooks(st, "bo_wx_roll")
	if useBook(t, f, 5) || skillMaxOf(st, bookOrderSkill) != 6 {
		t.Fatalf("整本摇值书只管新学：已学再用应拒: max=%d", skillMaxOf(st, bookOrderSkill))
	}
	st.Skills = nil

	// 声明不了上限的书回落可修炼满层（曲线 7 行＋1＝8），不再是目录逐级行数。
	bagBooks(st, "bo_wx_none")
	if !useBook(t, f, 5) || skillMaxOf(st, bookOrderSkill) != 8 {
		t.Fatalf("声明不了上限的书应回落可修炼满层 8（目录逐级行数 %d）: max=%d", skill.Levels, skillMaxOf(st, bookOrderSkill))
	}
}

// 武学的 SkillContainer 门槛取技能行 MaxLevel：bo_wx_gate（上限 6）的门槛 [3,5]——
// 首档（没有官方门槛行时本可直接学），门槛行在表里就以它为准：0 / 2 拒、4 抬到 6。
func TestBookOrderSkillContainerGate(t *testing.T) {
	f := bookOrderFixture(t)
	st := &f.pl.roleState
	if skill, err := f.s.skillCatalog().Definition(bookOrderSkill, 1); err != nil || skill.Levels < 6 {
		t.Fatalf("夹具招式逐级行数不足 6: %v", err)
	}
	bagBooks(st, "bo_wx_gate")
	if useBook(t, f, 5) || len(st.Skills) != 0 {
		t.Fatalf("未学（上限 0 不在 [3,5]）应被 SkillContainer 门槛拒: %+v", st.Skills)
	}
	st.Skills = []rolestate.StarterSkill{{ConfigID: bookOrderSkill, Level: 1, MaxLevel: 2}}
	bagBooks(st, "bo_wx_gate")
	if useBook(t, f, 5) || skillMaxOf(st, bookOrderSkill) != 2 {
		t.Fatalf("上限 2 不在 [3,5] 应拒: max=%d", skillMaxOf(st, bookOrderSkill))
	}
	st.Skills[0].MaxLevel = 4
	bagBooks(st, "bo_wx_gate")
	if !useBook(t, f, 5) || skillMaxOf(st, bookOrderSkill) != 6 {
		t.Fatalf("上限 4 在 [3,5] 应抬到 6: max=%d", skillMaxOf(st, bookOrderSkill))
	}
}

// 页与篇混用（用户口径）：页只看当前上限、篇只看档位，谁先谁后都成立——
//
//	篇 → 页  没写条件的篇（表定 1=5）学会即上限 5；第 6 页抬到 6（层数不动）；第 7 页要等
//	        上限 6（跳页拒，官方门槛 [6,6] 同口径）；用过的页（5、6）与同一本篇不再抬上限。
//	页 → 篇  页学到 3 后没写条件的篇抬到 5；带官方门槛 [4,4] 的进阶篇要等上限 4（官方行
//	        优先）；页 4 → 进阶篇 5 → 第 6 页 6。
//	「某招 6 / 7」（条件号缺节、按篇序兜底）  篇 5 之后 6 可用、7 要等上限 6。
func TestBookOrderChapterThenPage(t *testing.T) {
	f := bookOrderFixture(t)
	st := &f.pl.roleState
	max := func() int { return skillMaxOf(st, bookOrderSkill) }

	bagBooks(st, "bo_wx_p7", "bo_wx_tbl", "bo_wx_p6")
	if useBook(t, f, 5) || len(st.Skills) != 0 {
		t.Fatalf("未学时用第 7 页应拒: skills=%+v", st.Skills)
	}
	if !useBook(t, f, 6) || len(st.Skills) != rowsWithForms(f.s, bookOrderSkill) || max() != 5 {
		t.Fatalf("没写条件的篇（表定 1=5）应学会、上限 5: %+v", st.Skills)
	}
	bagBooks(st, "bo_wx_p7", "bo_wx_p6", "bo_wx_tbl")
	if useBook(t, f, 5) || max() != 5 {
		t.Fatalf("篇抬到 5 后用第 7 页应拒（跳页）: max=%d", max())
	}
	if useBook(t, f, 7) || max() != 5 {
		t.Fatalf("上限 5 时再用同一本篇应拒（不抬上限）: max=%d", max())
	}
	if !useBook(t, f, 6) || max() != 6 || st.Skills[0].Level != 1 || len(st.Skills) != rowsWithForms(f.s, bookOrderSkill) {
		t.Fatalf("篇抬到 5 后第 6 页应抬到 6（层数不动、不追加行）: max=%d", max())
	}
	bagBooks(st, "bo_wx_p7", "bo_wx_p6", "bo_wx_p5")
	if useBook(t, f, 6) || max() != 6 {
		t.Fatalf("上限 6 时再用第 6 页应拒: max=%d", max())
	}
	if useBook(t, f, 7) || max() != 6 {
		t.Fatalf("上限 6 时用第 5 页应拒（不抬上限）: max=%d", max())
	}
	if !useBook(t, f, 5) || max() != 7 {
		t.Fatalf("第 7 页（官方门槛 [6,6]）应抬到 7: max=%d", max())
	}
	st.Skills = nil

	bagBooks(st, "bo_wx_p1", "bo_wx_p2", "bo_wx_p3", "bo_wx_tbl")
	for i, want := range []int{1, 2, 3} {
		if !useBook(t, f, int32(5+i)) || max() != want {
			t.Fatalf("第 %d 页应把上限抬到 %d: max=%d", i+1, want, max())
		}
	}
	bagBooks(st, "bo_wx_jj5", "bo_wx_tbl")
	if useBook(t, f, 5) || max() != 3 {
		t.Fatalf("上限 3 时用带官方门槛 [4,4] 的进阶篇应拒: max=%d", max())
	}
	if !useBook(t, f, 6) || max() != 5 {
		t.Fatalf("页学到 3 后没写条件的篇应抬到 5: max=%d", max())
	}
	st.Skills = nil

	bagBooks(st, "bo_wx_p1", "bo_wx_p2", "bo_wx_p3", "bo_wx_p4", "bo_wx_jj5", "bo_wx_p6")
	for i, want := range []int{1, 2, 3, 4} {
		if !useBook(t, f, int32(5+i)) || max() != want {
			t.Fatalf("第 %d 页应把上限抬到 %d: max=%d", i+1, want, max())
		}
	}
	if !useBook(t, f, 9) || max() != 5 {
		t.Fatalf("上限 4 时带官方门槛 [4,4] 的进阶篇应抬到 5: max=%d", max())
	}
	if !useBook(t, f, 10) || max() != 6 {
		t.Fatalf("进阶篇 5 之后第 6 页应抬到 6: max=%d", max())
	}
	st.Skills = nil

	bagBooks(st, "bo_wx_seven", "bo_wx_six", "bo_wx_tbl")
	if useBook(t, f, 5) || len(st.Skills) != 0 {
		t.Fatalf("未学时用「某招 7」应拒（篇序：上一篇档 6）: skills=%+v", st.Skills)
	}
	if useBook(t, f, 6) || len(st.Skills) != 0 {
		t.Fatalf("未学时用「某招 6」应拒（篇序：上一篇档 5）: skills=%+v", st.Skills)
	}
	if !useBook(t, f, 7) || max() != 5 {
		t.Fatalf("没写条件的篇应学会、上限 5: max=%d", max())
	}
	if useBook(t, f, 5) || max() != 5 {
		t.Fatalf("上限 5 时用「某招 7」应拒（跳档）: max=%d", max())
	}
	if !useBook(t, f, 6) || max() != 6 {
		t.Fatalf("上限 5 时用「某招 6」应抬到 6: max=%d", max())
	}
	if !useBook(t, f, 5) || max() != 7 {
		t.Fatalf("上限 6 时用「某招 7」应抬到 7: max=%d", max())
	}
}

// 页号超出可修炼满层的页（真实数据：金蝉脱壳 05 / 06、浮香暗度第九~十二页等 5 个目标）：
// 页序按页号判，不拿夹到满层后的上限判——满层前一格时夹后上限恰好是「当前 + 1」，不冒充
// 缺的那一页被用掉；页号等于当前 + 1 时上限已到满层，同样不生效。招式与轻功实例同口径。
func TestBookOrderPageBeyondFull(t *testing.T) {
	f := bookOrderFixture(t)
	st := &f.pl.roleState
	max := func() int { return skillMaxOf(st, bookOrderSkill) }

	bagBooks(st, "bo_wx_p9")
	if useBook(t, f, 5) || len(st.Skills) != 0 {
		t.Fatalf("未学时用第 9 页应拒（不是第 1 页）: skills=%+v", st.Skills)
	}
	bagBooks(st, "bo_wx_p1", "bo_wx_p2", "bo_wx_p3", "bo_wx_p4", "bo_wx_p5", "bo_wx_p6", "bo_wx_p7")
	for i, want := range []int{1, 2, 3, 4, 5, 6} {
		if !useBook(t, f, int32(5+i)) || max() != want {
			t.Fatalf("第 %d 页应把上限抬到 %d: max=%d", i+1, want, max())
		}
	}
	// 上限 6：第 9 页夹到满层 8、不是 7 → 跳页拒；第 7 页（官方门槛 [6,6]）→ 7。
	bagBooks(st, "bo_wx_p9", "bo_wx_p7")
	if useBook(t, f, 5) || max() != 6 {
		t.Fatalf("上限 6 时用第 9 页应拒（跳页）: max=%d", max())
	}
	if !useBook(t, f, 6) || max() != 7 {
		t.Fatalf("第 7 页（官方门槛 [6,6]）应抬到 7: max=%d", max())
	}
	// 上限 7＝满层 8 的前一格：夹后上限 8 恰好是当前 + 1，仍按页号拒——不冒充缺的第 8 页。
	bagBooks(st, "bo_wx_p9", "bo_wx_big")
	if useBook(t, f, 5) || max() != 7 {
		t.Fatalf("上限 7 时用第 9 页应拒（不冒充第 8 页）: max=%d", max())
	}
	if !useBook(t, f, 6) || max() != 8 {
		t.Fatalf("标称 12 的篇应把上限抬到可修炼满层 8: max=%d", max())
	}
	bagBooks(st, "bo_wx_p9")
	if useBook(t, f, 5) || max() != 8 {
		t.Fatalf("上限已是满层 8，第 9 页应无生效目标: max=%d", max())
	}

	// 轻功实例（静态满层 5）：上限 4 时第 7 页夹到 5，恰好是当前 + 1，同样拒。
	const qg = bookOrderQingGong
	st.QingGongSkills = []string{qg}
	st.QingGongMaxLevel = map[string]int32{qg: 4}
	bagBooks(st, "bo_qg_p7")
	if useBook(t, f, 5) || st.QingGongMaxLevel[qg] != 4 {
		t.Fatalf("轻功上限 4 时用第 7 页应拒（不冒充第 5 页）: max=%d", st.QingGongMaxLevel[qg])
	}
}

// reject：不成立时给出原因（trace 用）——无生效目标 / 页跳页 / 篇没到上一篇档；成立空串。
// 页序按页号（declared）判，不拿夹到满层后的上限（cap）判。
func TestBookOrderRejectReason(t *testing.T) {
	order := &bookOrder{targets: map[string][]bookTier{"t": {{cap: 5}, {cap: 6}, {cap: 6, page: true}, {cap: 7}}}}
	for _, c := range []struct {
		page, tiered bool
		declared     int // 0＝与 cap 相同
		cap, cur     int
		want         string
	}{
		{cap: 5, cur: 5, want: "无生效目标"},
		{cap: 5, cur: 13, want: "无生效目标"},
		{page: true, cap: 6, cur: 13, want: "无生效目标"},
		{page: true, cap: 6, cur: 5, want: ""},
		{page: true, tiered: true, cap: 6, cur: 5, want: ""},
		{page: true, cap: 6, cur: 4, want: "页不按序"},
		{page: true, cap: 7, cur: 5, want: "页不按序"},
		{cap: 7, tiered: true, cur: 5, want: "篇不按序"},
		{cap: 7, tiered: true, cur: 6, want: ""},
		{cap: 7, cur: 5, want: ""}, // 没写条件 / 有官方门槛行：这里不限顺序
		// 页号 9 超出满层、夹到 8：满层前一格（7）不冒充第 8 页；到满层无生效目标。
		{page: true, declared: 9, cap: 8, cur: 7, want: "页不按序：第 9 页、当前上限 7"},
		{page: true, declared: 9, cap: 8, cur: 8, want: "无生效目标"},
		{page: true, declared: 9, cap: 8, cur: 0, want: "页不按序"},
	} {
		declared := c.declared
		if declared == 0 {
			declared = c.cap
		}
		got := order.reject("t", c.page, c.tiered, declared, c.cap, c.cur)
		if c.want == "" && got != "" || c.want != "" && !strings.Contains(got, c.want) {
			t.Errorf("reject(page=%t tiered=%t declared=%d cap=%d cur=%d) = %q want 含 %q", c.page, c.tiered, declared, c.cap, c.cur, got, c.want)
		}
	}
}

// 真实数据根核对（页与篇混用，12-07 真机反馈的排查）：蜻蜓点水（CS_wd_tjj05，可修炼满层 13）
// 按线路抓取里用户用过的书逐本过 bookTargetCap——页 1 / 2 → tbook（上限 5）→ 第 6 页抬到 6、
// 第 7 页拒；缺节的「蜻蜓点水6 / 7」同理；页 3 后 tbook 抬到 5。燕子掠波（CS_wd_tjj04）登录
// 上限 13（老档 20 被登录自愈夹下来）：tbook（5）与第 6 页都无生效目标。want＝落定的上限
// （0＝不受理）。
func TestBookOrderChapterThenPageRealRoot(t *testing.T) {
	root := os.Getenv("NINEYIN_BOOK_ROOT")
	if root == "" {
		t.Skip("NINEYIN_BOOK_ROOT 未设（部署 Res 根）")
	}
	curve, err := neigongdata.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("NINEYIN_DATA_ROOT", root)
	resetBookGates()
	t.Cleanup(resetBookGates)
	resetBookOrder()
	t.Cleanup(resetBookOrder)
	s := &Server{opt: Options{Logf: func(string, ...any) {}}}
	catalog := s.itemCatalogOf()
	if catalog == nil {
		t.Fatal("物品目录缺席")
	}
	use := func(id string, cur int) (int, bool) {
		t.Helper()
		def, ok := catalog.Definition(id)
		if !ok {
			t.Fatalf("%s 不在产物里", id)
		}
		targets := def.LearnTargets()
		if len(targets) != 1 {
			t.Fatalf("%s 的学习目标应只有 1 个: %v", id, targets)
		}
		pl := &Player{}
		if cur > 0 {
			pl.roleState.Skills = []rolestate.StarterSkill{{ConfigID: targets[0], Level: 1, MaxLevel: cur}}
		}
		cap, _, ok := s.bookTargetCap(pl, def, targets[0], curve.LevelRows(targets[0])+1, cur)
		return cap, ok
	}
	for _, c := range []struct {
		item      string
		cur, want int
	}{
		{"book_CS_wd_gm_tjj0501", 0, 1},
		{"book_CS_wd_gm_tjj0502", 1, 2},
		{"book_CS_wd_tjj05_jj", 2, 0}, // 进阶篇官方门槛 [4,4]
		{"tbook_CS_wd_tjj05", 2, 5},
		{"tibook_CS_wd_tjj05", 5, 0},
		{"tbook_CS_wd_tjj05", 3, 5},
		{"book_CS_wd_tjj0505", 4, 5},
		{"book_CS_wd_tjj05_jj", 4, 5},
		{"book_CS_wd_gm_tjj0506", 5, 6},
		{"book_CS_wd_tjj0506", 5, 6},
		{"book_CS_wd_tjj0506_01", 5, 6},
		{"book_CS_wd_gm_tjj0507", 5, 0},
		{"book_CS_wd_tjj0507", 5, 0},
		{"book_CS_wd_tjj0507_01", 5, 0},
		{"book_CS_wd_gm_tjj0506", 6, 0},
		{"book_CS_wd_tjj0506", 6, 0},
		{"book_CS_wd_gm_tjj0507", 6, 7},
		{"book_CS_wd_tjj0507", 6, 7},
		// 抓包里 tbook 新学的犀牛望月（CS_wd_tjj06，上限 5）：同样第 6 页接得上、第 7 页拒。
		{"book_CS_wd_gm_tjj0606", 5, 6},
		{"book_CS_wd_gm_tjj0607", 5, 0},
		{"tbook_CS_wd_tjj04", 13, 0},
		{"book_CS_wd_gm_tjj0406", 13, 0},
		{"book_CS_wd_gm_tjj0406", 5, 6},
		// 12-07 第二轮抓包（会话 52374 / 61368）包里的另几本：天马行空 5/5，可修炼满层 5（曲线
		// 4 行、目录 5 行、页只出到第五页）——「天马行空6 / 7」夹到满层后无生效目标，第 5 页接在 4 后面。
		{"book_CS_wd_gm_tjj0205", 4, 5},
		{"book_CS_wd_tjj0206", 4, 0},
		{"book_CS_wd_tjj0206", 5, 0},
		{"book_CS_wd_tjj0206_bak_01", 5, 0},
		{"book_CS_wd_tjj0207", 5, 0},
		// 页号超出可修炼满层（金蝉脱壳满层 4、浮香暗度满层 8）：页序按页号判，满层前一格不
		// 冒充缺的那一页；到满层无生效目标。官方门槛行同口径（金蝉脱壳04 [3,3]）。
		{"book_CS_single_jctq04", 3, 4},
		{"book_CS_single_jctq05", 3, 0},
		{"book_CS_single_jctq05", 4, 0},
		{"book_CS_single_jctq06", 3, 0},
		{"book_CS_jh_jhsyd0506", 5, 6},
		{"book_CS_jh_jhsyd0509", 7, 0},
		{"book_CS_jh_jhsyd0509", 8, 0},
	} {
		cap, ok := use(c.item, c.cur)
		if cap != c.want || ok != (c.want > 0) {
			t.Errorf("%s 当前上限 %d: cap=%d ok=%t want %d", c.item, c.cur, cap, ok, c.want)
		}
	}
}

// parseMaxLevels：节＝物品、键＝概率、值＝等级列表；注释 / 非法行不收。
func TestParseMaxLevels(t *testing.T) {
	raw := []byte("//配置规则：\r\n[a]\r\n1=3,,,,,,,,,,\r\n[b]\r\n0.54=11,,,,,,,,,,\r\n0.5=10,11,12\r\n" +
		"[c]\r\nx=5\r\n[d]\r\n0.5=0,-1,abc\r\n[e]\r\n0.5=4\r\n")
	table := parseMaxLevels(raw)
	if len(table) != 3 {
		t.Fatalf("应只收 a/b/e 三节: %+v", table)
	}
	if rows := table["a"]; len(rows) != 1 || rows[0].weight != 1 || len(rows[0].levels) != 1 || rows[0].levels[0] != 3 {
		t.Errorf("a 异常: %+v", rows)
	}
	if rows := table["b"]; len(rows) != 2 || rows[0].weight != 0.54 || rows[0].levels[0] != 11 ||
		rows[1].weight != 0.5 || len(rows[1].levels) != 3 || rows[1].levels[2] != 12 {
		t.Errorf("b 异常（多行、行内多等级）: %+v", rows)
	}
}

// rollMaxLevel：单行＝固定（行内多等级等概率）；多行按概率选行；零权重行跳过。
func TestRollMaxLevel(t *testing.T) {
	rows := []maxLevelRow{{weight: 0.2, levels: []int{1}}, {weight: 0, levels: []int{9}}, {weight: 0.8, levels: []int{3, 4}}}
	pick, index := 0.0, 0
	roll, rollInt := bookRoll, bookRollInt
	bookRoll, bookRollInt = func() float64 { return pick }, func(n int) int { return index }
	t.Cleanup(func() { bookRoll, bookRollInt = roll, rollInt })
	for _, c := range []struct {
		pick  float64
		index int
		want  int
	}{
		{0, 0, 1}, {0.19, 0, 1}, {0.2, 0, 3}, {0.99, 0, 3}, {0.99, 1, 4},
	} {
		pick, index = c.pick, c.index
		if got := rollMaxLevel(rows); got != c.want {
			t.Errorf("rollMaxLevel(pick=%v,index=%d) = %d want %d", c.pick, c.index, got, c.want)
		}
	}
	pick, index = 0.5, 1
	if got := rollMaxLevel([]maxLevelRow{{weight: 0.5, levels: []int{7, 8}}}); got != 8 {
		t.Errorf("单行行内多等级按缝取: %d", got)
	}
	// 摇值落在全部权重之后（浮点误差 / 缝取 1）：取最后一个有权重的行，不取零权重行。
	pick, index = 1.0, 0
	if got := rollMaxLevel([]maxLevelRow{{weight: 0.2, levels: []int{1}}, {weight: 0.8, levels: []int{3}}, {weight: 0, levels: []int{9}}}); got != 3 {
		t.Errorf("阈值落在所有行之后应取最后一个有权重的行: %d want 3", got)
	}
}

// floor：上一篇档＝非页书里更低的最高档；没有更低的篇（首档）＝0——下面的页不算档位
// （入门篇与逐页并存，官方给入门篇不配门槛）；只有页的目标恒 0。
func TestBookOrderFloor(t *testing.T) {
	order := &bookOrder{targets: map[string][]bookTier{}}
	for cap := 1; cap <= 36; cap++ {
		order.targets["ng"] = append(order.targets["ng"], bookTier{cap: cap, page: true})
	}
	for _, cap := range []int{9, 18, 30, 36, 40, 43} {
		order.targets["ng"] = append(order.targets["ng"], bookTier{cap: cap})
	}
	for _, c := range []struct{ cap, want int }{
		{1, 0}, {9, 0}, {10, 9}, {18, 9}, {19, 18}, {30, 18}, {31, 30}, {36, 30}, {40, 36}, {43, 40},
	} {
		if got := order.floor("ng", c.cap); got != c.want {
			t.Errorf("floor(ng,%d) = %d want %d", c.cap, got, c.want)
		}
	}
	// 只有页（第 1..3 页齐全、第 9 页孤立）：页不是档位，恒 0。
	order.targets["sk"] = []bookTier{{cap: 1, page: true}, {cap: 2, page: true}, {cap: 3, page: true}, {cap: 9, page: true}}
	if got := order.floor("sk", 6); got != 0 {
		t.Errorf("只有页的目标: %d want 0", got)
	}
	if got := order.floor("none", 5); got != 0 {
		t.Errorf("无书目标: %d want 0", got)
	}
}

// allows：不抬上限恒拒；页恰好下一页（恒判）；非页只在「写了条件号、条件表缺节」
// （tiered）时先到上一篇档——有官方门槛行的以它为准，没写条件的不限顺序。
func TestBookOrderAllows(t *testing.T) {
	order := &bookOrder{targets: map[string][]bookTier{"t": {{cap: 2}, {cap: 3, page: true}, {cap: 5}}}}
	for _, c := range []struct {
		page, tiered bool
		cap, cur     int
		want         bool
	}{
		{page: true, cap: 1, cur: 0, want: true},                // 第 1 页新学
		{page: true, cap: 3, cur: 0, want: false},               // 未学跳页
		{page: true, cap: 3, cur: 2, want: true},                // 恰好下一页
		{page: true, cap: 3, cur: 1, want: false},               // 跳页
		{page: true, cap: 3, cur: 3, want: false},               // 不抬上限
		{page: true, cap: 3, cur: 4, want: false},               // 已超过
		{page: true, tiered: true, cap: 3, cur: 1, want: false}, // 页恒按序
		{cap: 5, cur: 0, want: true},                            // 没写条件 / 有官方门槛行：不限顺序
		{cap: 5, cur: 0, tiered: true, want: false},             // 缺节：须先到 2
		{cap: 5, cur: 1, tiered: true, want: false},
		{cap: 5, cur: 2, tiered: true, want: true},
		{cap: 5, cur: 4, tiered: true, want: true},
		{cap: 5, cur: 5, tiered: true, want: false}, // 不抬上限
		{cap: 2, cur: 0, tiered: true, want: true},  // 首档：没有更低的篇
		{page: true, cap: 6, cur: 5, want: true},    // 篇抬到 5 后第 6 页
		{page: true, cap: 7, cur: 5, want: false},   // 篇之后跳页
		{page: true, cap: 5, cur: 5, want: false},   // 篇已抬到 5：第 5 页不抬上限
	} {
		if got := order.allows("t", c.page, c.tiered, c.cap, c.cap, c.cur); got != c.want {
			t.Errorf("allows(page=%t tiered=%t cap=%d cur=%d) = %t want %t", c.page, c.tiered, c.cap, c.cur, got, c.want)
		}
	}
}

// 真实数据根核对（NINEYIN_BOOK_ROOT＝部署 Res）：官服帧证过的概率表值、篇序下限
// 对得上官方门槛、页的官方门槛窗口与页序同口径、整表装载耗时。
func TestBookOrderRealRoot(t *testing.T) {
	root := os.Getenv("NINEYIN_BOOK_ROOT")
	if root == "" {
		t.Skip("NINEYIN_BOOK_ROOT 未设（部署 Res 根）")
	}
	t.Setenv("NINEYIN_DATA_ROOT", root)
	catalog, err := itemdata.LoadXML(filepath.Join(root, "ini", "Item"))
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	order := buildBookOrder(catalog)
	elapsed := time.Since(start)
	if len(order.targets) < 2000 || len(order.maxLevels) < 20000 {
		t.Fatalf("书索引 / 概率表规模异常: targets=%d maxLevels=%d", len(order.targets), len(order.maxLevels))
	}
	// 官服帧证：ng_tbook_jh_001（引导坐忘功）学会帧 MaxLevel=20；tbook_CS_jh_cqgf03
	// （引导武学书）学会帧 MaxLevel=3。
	for id, want := range map[string]int{"ng_tbook_jh_001": 20, "tbook_CS_jh_cqgf03": 3, "book_CS_em_jdmz01_rm": 4, "book_CS_em_jdmz01_jj": 5} {
		def, ok := catalog.Definition(id)
		if !ok {
			t.Errorf("%s 不在产物里", id)
			continue
		}
		if cap, rolled := order.declaredCap(def); rolled || cap != want {
			t.Errorf("%s 生效上限 = %d（摇值 %t）, want %d", id, cap, rolled, want)
		}
	}
	// 整本摇值书：气桩功（0.54=11 … 0.001=36）缝在首行 → 11。
	if def, ok := catalog.Definition("ng_book_em_001"); ok {
		pinBookRoll(t, 0, 0)
		if cap, rolled := order.declaredCap(def); !rolled || cap != 11 {
			t.Errorf("ng_book_em_001 应为摇值书，首行 11: cap=%d rolled=%t", cap, rolled)
		}
	}
	// 篇序下限＝官方门槛 min 的那几档（气桩功 / 风雷降魔杖 / 混元功 / 花娇禁）。混元功 5th
	// （40，官方门槛 min=36）的下限来自同目标那本上限 36 的整本书；入门篇（9）是首档＝0。
	for _, c := range []struct {
		target string
		cap    int
		want   int
	}{
		{"ng_em_001", 18, 9}, {"ng_em_001", 30, 18}, {"ng_em_001", 36, 30},
		{"CS_jh_flxmz01", 6, 3}, {"CS_jh_flxmz01", 8, 6},
		{"ng_jh_108", 40, 36}, {"ng_jh_108", 43, 40},
		{"ng_em_001", 9, 0},
		{"CS_jh_mqc01", 3, 0},
	} {
		if got := order.floor(c.target, c.cap); got != c.want {
			t.Errorf("floor(%s,%d) = %d want %d", c.target, c.cap, got, c.want)
		}
	}
	// 全表普查：带官方上限门槛的页里「min=max=N-1」的占比（页序与之同口径）；篇的
	// 兜底下限不高于官方门槛 min 的占比（有官方门槛行时门槛优先，兜底只在缺行时用）。
	gates := map[string]bookGate{}
	if raw, err := os.ReadFile(filepath.Join(root, "share", "rule", "condition.ini")); err == nil {
		gates = parseBookGates(raw)
	}
	var pages, pagesSeq, chapters, chaptersWithin int
	catalog.EachByType(bookProductType, func(def *itemdata.Definition) {
		gate, hasGate := gates[strconv.Itoa(bookCondOf(def))]
		cap, rolled := order.declaredCap(def)
		if rolled || cap <= 0 || !hasGate || gate.kind != gateCap {
			return
		}
		for _, target := range def.LearnTargets() {
			if isSkillPageItem(def) {
				pages++
				if gate.min == cap-1 {
					pagesSeq++
				}
				continue
			}
			chapters++
			if order.floor(target, cap) <= gate.min {
				chaptersWithin++
			}
		}
	})
	t.Logf("真实根: targets=%d maxLevels=%d 装载 %v；官方页门槛 %d 行（min=N-1 %d）；官方篇门槛 %d 行（兜底下限 ≤ min %d）",
		len(order.targets), len(order.maxLevels), elapsed, pages, pagesSeq, chapters, chaptersWithin)
	if pages < 2000 || pagesSeq*100/pages < 99 {
		t.Errorf("官方页门槛与页序不同口径: %d/%d", pagesSeq, pages)
	}
	if chapters < 2000 || chaptersWithin*100/chapters < 95 {
		t.Errorf("篇序兜底与官方门槛 min 偏离过大: %d/%d", chaptersWithin, chapters)
	}
	if elapsed > 5*time.Second {
		t.Errorf("书档位索引装载过慢: %v", elapsed)
	}

	// 分流（bookTiered）：没写条件 / 有官方门槛行 → 不套篇序；写了条件号而表里缺节 →
	// 套；script 写成 SkillBook、物品类型 2017 的书页按类型进页族。
	resetBookGates()
	t.Cleanup(resetBookGates)
	server := &Server{}
	var plain, tiered, tieredBlocked, typedPages int
	catalog.EachByType(bookProductType, func(def *itemdata.Definition) {
		if isSkillPageItem(def) {
			if !strings.EqualFold(def.Script(), "SkillPage") {
				typedPages++
			}
			return
		}
		cap, rolled := order.declaredCap(def)
		if rolled || cap <= 0 {
			return
		}
		for _, target := range def.LearnTargets() {
			if !server.bookTiered(def) {
				plain++
				continue
			}
			tiered++
			if !order.allows(target, false, true, cap, cap, 0) {
				tieredBlocked++
			}
		}
	})
	t.Logf("真实根: 不套篇序 %d 行（没写条件或有官方门槛行）；条件号缺节 %d 行（未学被篇序拦 %d）；类型 2017 的 SkillBook 页 %d 行",
		plain, tiered, tieredBlocked, typedPages)
	if plain < 3000 || typedPages < 150 {
		t.Errorf("分流规模异常（不套篇序 %d 应 ≥3000；类型 2017 的页 %d 应 ≥150）", plain, typedPages)
	}
	if tiered < 500 || tieredBlocked == 0 || tieredBlocked >= tiered {
		t.Errorf("条件号缺节的非页书 %d 行（未学被拦 %d）与普查口径不符（≥500 行、部分被拦）", tiered, tieredBlocked)
	}
	// 逐本：梵心降魔入门篇（上限 4，没写条件；同目标有上限 3 的奇遇版）未学可用；飞弦
	// 羽经高阶篇（门槛 23542 缺节）未学 / 上限 29 拒、30 放行、36 不抬。
	for id, at := range map[string]map[int]bool{
		"book_CS_em_jdmz01_rm": {0: true, 4: false},
		"ng_book_em_003_gj":    {0: false, 29: false, 30: true, 36: false},
	} {
		def, ok := catalog.Definition(id)
		if !ok {
			t.Errorf("%s 不在产物里", id)
			continue
		}
		targets := def.LearnTargets()
		if len(targets) == 0 {
			t.Errorf("%s 没有学习目标", id)
			continue
		}
		cap, rolled := order.declaredCap(def)
		for cur, want := range at {
			if got := order.allows(targets[0], isSkillPageItem(def), server.bookTiered(def), cap, cap, cur); got != want || rolled {
				t.Errorf("%s（上限 %d）当前上限 %d: 可用 %t want %t", id, cap, cur, got, want)
			}
		}
	}
}

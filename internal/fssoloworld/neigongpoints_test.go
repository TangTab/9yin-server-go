package fssoloworld

// neigongpoints_test.go 内功点数的宿主接线：三才等级（YinLevel/YangLevel/
// TaijiLevel）随内功层数变化逐项推、只在真变了才推、设修炼不冲掉缓存、
// 跷脉公式加成位随点数重算。

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/jingmai"
	"github.com/lizhanyin/9yin-server-go/internal/neigongdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// withNeiGongPointHost 在经脉宿主夹具的数据根上叠加内功目录与经脉公式表：
//
//	ng_x       阴柔（nWuXing 6），5 层，点数 1..5
//	ng_jh_201  阳刚（nWuXing 7），3 层，点数 10/11/12，十大名单内（×2）
//	ng_z       太极（nWuXing 5），3 层，点数 20/21/22
//	jm_a 第 3 层的包换成公式行：威力 = 10 + 0.1·阴 + 0.05·太极（模板 1218）
func withNeiGongPointHost(t *testing.T) *skillFixture {
	t.Helper()
	f := withJingMaiHost(t)
	root := jingMaiRoots()[0]
	var varprop strings.Builder
	for lv := 1; lv <= 5; lv++ {
		varprop.WriteString("[" + strconv.Itoa(1000+lv) + "]\nLevel=" + strconv.Itoa(lv) + "\nNeiGongLevel=" + strconv.Itoa(lv) + "\n")
	}
	for i, base := range []int{2000, 3000} {
		for lv := 1; lv <= 3; lv++ {
			varprop.WriteString("[" + strconv.Itoa(base+lv) + "]\nLevel=" + strconv.Itoa(lv) + "\nNeiGongLevel=" + strconv.Itoa(10*(i+1)-1+lv) + "\n")
		}
	}
	files := map[string]string{
		"share/faculty/wuxuebaseinfo.ini": "[ng_x]\nnWuXing=6\n[ng_jh_201]\nnWuXing=7\n[ng_z]\nnWuXing=5\n",
		"share/skill/neigong/neigong.ini": "[mind_ng_x]\nQName=ng_x\nName=甲功\nStaticData=1\nscript=NeiGong\n" +
			"[mind_ng_jh_201]\nQName=ng_jh_201\nName=无妄\nStaticData=2\nscript=NeiGong\n" +
			"[mind_ng_z]\nQName=ng_z\nName=丙功\nStaticData=3\nscript=NeiGong\n",
		"share/skill/neigong/neigong_static.ini": "[1]\nMinVarPropNo=1001\nMaxVarPropNo=1005\n" +
			"[2]\nMinVarPropNo=2001\nMaxVarPropNo=2003\nBelongType=ng_jh\n" +
			"[3]\nMinVarPropNo=3001\nMaxVarPropNo=3003\n",
		"share/skill/neigong/neigong_varprop.ini": varprop.String(),
		"share/skill/formula.ini":                 "[1218]\nFormula=P1+((P2*P4)+(P3*P5))\nProp4=YinLevel\nProp5=TaijiLevel\n",
		"share/skill/damage_calculate.ini":        "[77]\nr=1218,PhyDamage,10,0.1,0.05,\n",
	}
	// jm_a 第 3 层的包是 99+3＝102：平值行＋公式行（威力，模板 1218）。
	files["share/modifypack/proppack.ini"] = "[102]\nr=,MaxHPAdd,30,0\nr=,StaAdd,6,0\nr=,MeleePowerAdd,77,2,\n"
	for name, body := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// 内功目录走 skillDataRoots（NINEYIN_DATA_ROOT）：锚到夹具根；经脉系统
	// 重置让公式表生效。
	t.Setenv("NINEYIN_DATA_ROOT", root)
	resetJingMaiSystem()
	resetNeiGongCatalog()
	t.Cleanup(func() { resetNeiGongCatalog() })
	if f.s.jingMaiSystemOf() == nil {
		t.Fatal("夹具经脉目录装载失败")
	}
	if f.s.neiGongCatalogOf() == nil {
		t.Fatal("夹具内功目录装载失败")
	}
	if !f.s.jingMaiSystemOf().Cat.HasFormulas() {
		t.Fatal("夹具公式表没装到")
	}
	return f
}

// TestHostNeiGongPointsPush 三才等级随内功层数变化推送；没变不推。
func TestHostNeiGongPointsPush(t *testing.T) {
	f := withNeiGongPointHost(t)
	s, pl := f.s, f.pl
	st := &pl.roleState
	restore := setJianghuDouble(neigongdata.JianghuDoubleMajor)
	defer restore()

	// 登录：ng_x 1 层（阴 1）。缓存＝当前值，登录准备不发帧。
	st.NeiGong = []rolestate.NeiGongBook{{ConfigID: "ng_x", Level: 1}}
	s.jingMaiLoginPrepare(pl)
	assertJM(t, f.take(), "")
	if got := s.neiGongPointsOf(st); got.Yin != 1 || got.Yang != 0 || got.Taiji != 0 {
		t.Fatalf("登录点数: %+v", got)
	}

	// 升到 3 层：阴 1 → 3，推三才三项。
	st.NeiGong[0].Level = 3
	s.jingMaiOnNeiGongChanged(pl)
	assertJM(t, f.take(), "P[1/1]{YinLevel=3} | P[1/1]{YangLevel=0} | P[1/1]{TaijiLevel=0}")

	// 层没变（选书 / 刷新书行也走这个回调）：零应答。
	s.jingMaiOnNeiGongChanged(pl)
	assertJM(t, f.take(), "")

	// 再学两门：无妄（阳刚，十大名单 → ×2）2 层 = 11×2 = 22；丙功（太极）1 层 = 20。
	st.NeiGong = append(st.NeiGong,
		rolestate.NeiGongBook{ConfigID: "ng_jh_201", Level: 2},
		rolestate.NeiGongBook{ConfigID: "ng_z", Level: 1})
	s.jingMaiOnNeiGongChanged(pl)
	assertJM(t, f.take(), "P[1/1]{YinLevel=3} | P[1/1]{YangLevel=22} | P[1/1]{TaijiLevel=20}")
	if got := s.NeiGongPointsOf(st); got.Total != 3+11+20 || got.Doubled != 1 {
		t.Fatalf("聚合: %+v", got)
	}

	// 开关切 none：无妄不再翻倍 → 阳 11。层没变但值变了，仍推。
	restoreNone := setJianghuDouble(neigongdata.JianghuDoubleNone)
	s.jingMaiOnNeiGongChanged(pl)
	assertJM(t, f.take(), "P[1/1]{YinLevel=3} | P[1/1]{YangLevel=11} | P[1/1]{TaijiLevel=20}")
	restoreNone()
}

// TestHostNeiGongPointsSurviveCultivate 设修炼不清点数缓存（整结构清零会让
// 下一次内功回调多发一串帧）。
func TestHostNeiGongPointsSurviveCultivate(t *testing.T) {
	f := withNeiGongPointHost(t)
	s, pl := f.s, f.pl
	st := &pl.roleState
	st.NeiGong = []rolestate.NeiGongBook{{ConfigID: "ng_x", Level: 2}}
	if _, err := s.jingMaiSystemOf().Open(st, "jm_a"); err != nil {
		t.Fatal(err)
	}
	s.jingMaiLoginPrepare(pl)
	f.take()
	s.jingMaiSetCultivate(pl, "jm_a")
	f.take()
	// 之后内功回调（层没变）必须零应答。
	s.jingMaiOnNeiGongChanged(pl)
	assertJM(t, f.take(), "")
}

// TestHostFormulaBonusFollowsPoints 已激活经脉的公式加成位随分阵营点数重算。
func TestHostFormulaBonusFollowsPoints(t *testing.T) {
	f := withNeiGongPointHost(t)
	s, pl := f.s, f.pl
	st := &pl.roleState
	sys := s.jingMaiSystemOf()
	st.NeiGong = []rolestate.NeiGongBook{{ConfigID: "ng_x", Level: 1}}
	if _, err := sys.Open(st, "jm_a"); err != nil {
		t.Fatal(err)
	}
	s.jingMaiLoginPrepare(pl)
	// jm_a 修到第 3 层（公式行所在层）并激活。
	st.JingMai[0].Level = 3
	if err := sys.Activate(st, "jm_a"); err != nil {
		t.Fatal(err)
	}
	f.take()
	// 阴 1：威力 10 + 0.1 = 10.1。
	if got := sys.Bonus(st).Get("MeleePowerAdd"); got != 10.1 {
		t.Fatalf("阴 1 时公式值 = %v，应为 10.1", got)
	}
	// 阴 5：10.5；回调要推加成位（MeleePowerAdd 在有加成的属性里）。
	st.NeiGong[0].Level = 5
	s.jingMaiOnNeiGongChanged(pl)
	frames := f.take()
	if got := sys.Bonus(st).Get("MeleePowerAdd"); got != 10.5 {
		t.Fatalf("阴 5 时公式值 = %v，应为 10.5", got)
	}
	text := strings.Join(jmText(t, frames), " | ")
	if !strings.Contains(text, "MeleePowerAdd=11") && !strings.Contains(text, "MeleePowerAdd=10") {
		t.Fatalf("点数变化后应重推威力加成位: %s", text)
	}
}

// TestHostAccrueCappedNoConsume 满层不再吸纳（2026-11-29 裁决）：撞上满层的
// 那次入账只吸纳差的那点、其余退回今日配额，「修到上限」提示弹一次；之后
// 的每秒结算零吸纳、零帧、配额不动。宿主夹具的曲线没有过关门，这里测的是
// 数据满层（卡门的行为在 jingmai 包 TestAccrue / TestRealCapAndAccrue）。
func TestHostAccrueCappedNoConsume(t *testing.T) {
	f := withJingMaiHost(t)
	s, pl := f.s, f.pl
	st := &pl.roleState
	sys := s.jingMaiSystemOf()
	jingMaiGM(t, s, pl, "open", "jm_a")
	s.dispatchCustom(pl, cultivateMessage(1, "jm_a"))
	f.take()
	// jm_a 共 9 层（夹具 r=<lv>,100×lv）。第 8 层进度 790、入 200：吸纳 10
	// 升到 9 层（顶层进度恒 0），其余 190 退回今日配额。
	row := jingmai.Row(st, "jm_a")
	row.Level, row.Fill = 8, 790
	gain0 := st.JingMaiState.ZhenQiGain

	res := s.jingMaiAccrue(pl, sys, 200)
	if res.Applied != 10 || !res.Capped || !res.Leveled || res.Level != 9 || res.Fill != 0 {
		t.Fatalf("撞上满层应只吸纳升层所需、其余退回: %+v", res)
	}
	if d := st.JingMaiState.ZhenQiGain - gain0; d != 10 {
		t.Fatalf("今日已得应只 +10（190 退回），实际 +%d", d)
	}
	text := strings.Join(jmText(t, f.take()), " | ")
	if !strings.Contains(text, "m435(i:3,s:jm_a,i:9)") {
		t.Fatalf("撞上满层应弹一次「修到上限」: %s", text)
	}

	// 已满层：再入账零吸纳、零帧、配额不动。
	gain := st.JingMaiState.ZhenQiGain
	res = s.jingMaiAccrue(pl, sys, 10)
	if res.Applied != 0 || !res.Capped {
		t.Fatalf("已满层应零吸纳: %+v", res)
	}
	assertJM(t, f.take(), "")
	if st.JingMaiState.ZhenQiGain != gain {
		t.Fatalf("已满层不应扣配额: %d → %d", gain, st.JingMaiState.ZhenQiGain)
	}
	// 每秒结算同样零帧、不扣。
	s.jingMaiTickPlayer(pl, sys)
	assertJM(t, f.take(), "")
	if st.JingMaiState.ZhenQiGain != gain {
		t.Fatalf("每秒结算满层时不应扣配额: %d → %d", gain, st.JingMaiState.ZhenQiGain)
	}
}

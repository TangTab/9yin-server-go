package jingmai

// bonus_formula_test.go 跷脉 / 隐脉特殊属性（经脉公式 1218 / 1219）求值：
// Bonus 对公式行按分阵营内功点数求值；没有公式表 / 没有点数提供者时的降级。

import (
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/jingmaidata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// formulaFiles 在通用夹具上加一条跷脉 jm_q（StaticData 13，4 层：L1-2 平值、
// L3-4 公式）与公式表。
func formulaFiles() map[string]string {
	files := fixtureFiles()
	levels := "r=1,100,43,\nr=2,150,43,\nr=3,200,43,\nr=4,250,43,\n"
	varprop, packs := "", ""
	for lv := 1; lv <= 4; lv++ {
		pk := 900 + lv
		varprop += "[11300" + itoa(lv) + "]\nLevel=" + itoa(lv) + "\n@PropModifyPackRec=" + itoa(pk) + "\n"
		if lv <= 2 {
			packs += "[" + itoa(pk) + "]\nr=,MaxHPAdd," + itoa(11*lv) + ",0\nr=,MeleePowerAdd,5,0\n"
		} else {
			packs += "[" + itoa(pk) + "]\nr=,MaxHPAdd,88,2,\nr=,MeleePowerAdd,77,2,\nr=,MagicPowerAdd,77,2,\n"
		}
	}
	files["share/skill/jingmai/jingmai.ini"] += "[jm_q]\nItemType=1003\nName=跷\nStaticData=13\nscript=JingMai\n"
	files["share/skill/jingmai/jingmai_static.ini"] += "[13]\nMinVarPropNo=113001\nMaxVarPropNo=113004\n"
	files["share/skill/jingmai/jingmai_varprop.ini"] += varprop
	files["share/faculty/wuxuelevelinfo.ini"] += "[jm_q]\n" + levels
	files["share/modifypack/proppack.ini"] = packs + "\n" + files["share/modifypack/proppack.ini"]
	files["share/skill/formula.ini"] = "[1218]\nFormula=P1+((P2*P4)+(P3*P5))\nSrc1=5\nSrc2=5\nSrc3=5\nSrc4=0\nSrc5=0\nProp4=YinLevel\nProp5=TaijiLevel\n"
	files["share/skill/damage_calculate.ini"] = "[77]\nComment=经脉阴ppo\nr=1218,PhyDamage,10,0.012,0.008,\n[88]\nComment=经脉阴hp\nr=1218,PhyDamage,20,0.12,0.08,\n"
	return files
}

func newFormulaSystem(t *testing.T) *System {
	t.Helper()
	cat, err := jingmaidata.Load(writeTree(t, formulaFiles()))
	if err != nil {
		t.Fatalf("装载夹具目录: %v", err)
	}
	return &System{Cat: cat, Now: func() time.Time { return fixed }}
}

func TestBonusFormulaEval(t *testing.T) {
	s := newFormulaSystem(t)
	st := newState()
	if _, err := s.Open(st, "jm_q"); err != nil {
		t.Fatal(err)
	}
	Row(st, "jm_q").Level = 3
	s.Activate(st, "jm_q")

	// 没有点数提供者：公式按 0 点求值＝只剩截距 P1。
	b := s.Bonus(st)
	if b.Get("MeleePowerAdd") != 10 || b.Get("MagicPowerAdd") != 10 || b.Get("MaxHPAdd") != 20 || b.Formula != 3 || b.Deferred != 0 {
		t.Fatalf("无点数提供者应只剩截距: Melee=%v Magic=%v HP=%v %+v", b.Get("MeleePowerAdd"), b.Get("MagicPowerAdd"), b.Get("MaxHPAdd"), b)
	}

	// 登记点数：阴 100、太极 50 → 威力 10+0.012·100+0.008·50 = 11.6；血量 20+0.12·100+0.08·50 = 36。
	s.SetPointsProvider(func(*rolestate.RoleState) CampPoints { return CampPoints{Yin: 100, Taiji: 50} })
	b = s.Bonus(st)
	if got := b.Get("MeleePowerAdd"); got != 11.6 {
		t.Fatalf("MeleePowerAdd=%v want 11.6", got)
	}
	if got := b.Get("MaxHPAdd"); got != 36 {
		t.Fatalf("MaxHPAdd=%v want 36", got)
	}
	// 阳阵营点数对阴跷（1218）无效。
	s.SetPointsProvider(func(*rolestate.RoleState) CampPoints { return CampPoints{Yang: 999} })
	if got := s.Bonus(st).Get("MeleePowerAdd"); got != 10 {
		t.Fatalf("阳点数不应影响阴跷公式: %v", got)
	}

	// 1-2 层是平值：不走公式。
	Row(st, "jm_q").Level = 2
	s.SetPointsProvider(func(*rolestate.RoleState) CampPoints { return CampPoints{Yin: 100} })
	b = s.Bonus(st)
	if b.Get("MaxHPAdd") != 22 || b.Get("MeleePowerAdd") != 5 || b.Formula != 0 {
		t.Fatalf("平值层不该走公式: %+v", b)
	}

	// 没激活不给。
	Row(st, "jm_q").Level = 4
	s.Deactivate(st, "jm_q")
	if b := s.Bonus(st); b.Get("MeleePowerAdd") != 0 {
		t.Fatal("没激活不该有公式加成")
	}
}

func TestBonusFormulaNoTables(t *testing.T) {
	// 夹具没有 formula.ini / damage_calculate.ini：公式行仍按 Deferred。
	s := newSystem(t)
	st := openedState(t, s)
	Row(st, "jm_a").Level = 1
	s.Activate(st, "jm_a")
	b := s.Bonus(st)
	if b.Formula != 0 || b.Get("MaxHPAdd") != 10 {
		t.Fatalf("无公式表时平值照给、公式行不计: %+v", b)
	}
	if s.Cat.HasFormulas() {
		t.Fatal("无公式表应 HasFormulas=false")
	}
}

func TestCampPointsNilSystem(t *testing.T) {
	var s *System
	if cp := s.CampPointsOf(nil); cp != (CampPoints{}) {
		t.Fatalf("nil 系统应零点数: %+v", cp)
	}
}

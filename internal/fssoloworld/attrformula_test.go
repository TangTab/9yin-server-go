package fssoloworld

// attrformula_test.go 属性包公式行（mode 2）的求值回调走真公式引擎的端到端：登录
// 装载登记取值面后，damage_calculate 行交给技能公式产物（skilldata 转译的 Lua 闭包）
// 求值，只算原值、不走结算管线。
//
// 真实数据：damage_calculate[30060] r=1039,MasDamage,35,0.013,, → formula[1039]
// P1+((P2+P3)*P4)，P2/P3＝MeleePower/MeleePowerAdd。位置实参按参数序号对位：35
// 落 P1、0.013 落在属性位 P2 被忽略、P4 落空——每击伤害＝35（设计书 K25）。
//
// 擒龙功常驻 buff 上引用这组行的属性包 97481–97485 是废弃数据（用户 2026-11-30
// 裁决：擒龙功是内功、不带伤害数据），数据层已滤掉——运行擒龙功的面板里五系
// DamageAdd 只有刚伤：它来自档行自己的 @SkillModifyPackRec（2893＝刚伤害 +965，
// 用户 2026-12-02 裁决接进），其余四系为 0；求值器本身在这里直接调。

import (
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

func TestAttrFormulaEvalDamageCalculate(t *testing.T) {
	s, pl := newCustomTestServer(t)
	resetNeiGongCatalog()
	t.Cleanup(resetNeiGongCatalog)
	if !s.storeLoadEnter(0, storeEnterPayload(pl)) {
		t.Fatal("storeLoadEnter rejected")
	}
	catalog := s.neiGongCatalogOf()
	if catalog == nil {
		t.Skip("数据根没有内功目录")
	}
	lua := s.combatLua()
	if lua.skills == nil || !lua.engine.Enabled() {
		t.Skip("数据根没有技能公式产物（公式引擎不可用）")
	}
	if _, ok := lua.skills.Formula(1039); !ok {
		t.Skip("技能公式产物没有 formula 1039")
	}
	if len(lua.skills.DamageCalculate(30060)) == 0 {
		t.Skip("技能公式产物没有 damage_calculate 30060")
	}

	// 求值器：以自身属性为输入（外功强度 5），常数 35 落 P1、系数落在属性位被忽略。
	self := func(name string) float64 {
		if name == "MeleePower" {
			return 5
		}
		return 0
	}
	got, ok := s.attrFormulaEval("30060", self)
	if !ok || got != 35 {
		t.Errorf("attrFormulaEval(30060) = %g,%t, want 35,true", got, ok)
	}
	for _, id := range []string{"0", "x"} {
		if v, ok := s.attrFormulaEval(id, self); ok || v != 0 {
			t.Errorf("attrFormulaEval(%q) = %g,%t, want 0,false（行不存在 / 不是行号）", id, v, ok)
		}
	}

	// 擒龙功 6 级：公式行包是废弃数据，运行后面板里五系 DamageAdd 除刚伤外都是 0、没有延后行；
	// 刚伤＝档行 @SkillModifyPackRec 指向的 proppack 里的 StiDamageAdd 直加行（用户 2026-12-02
	// 裁决接进；真实树 2893＝+965）。
	meta, ok := catalog.BookMetaOf("ng_gb_005")
	if !ok {
		t.Skip("数据根的内功目录没有擒龙功 ng_gb_005")
	}
	row, ok := catalog.VarPropRow(meta.StaticData, 6)
	if !ok {
		t.Skip("擒龙功 6 级档行查不到")
	}
	gang := 0.0
	for _, id := range catalog.RunningSkillPacks(meta.StaticData, 6) {
		if pack, found := modifypack.Default().Prop(id); found {
			for _, line := range pack.Rows {
				if line.Prop == "StiDamageAdd" && line.Mode == modifypack.ModeAdd {
					gang += line.Value
				}
			}
		}
	}
	pl.roleState.NeiGong = []rolestate.NeiGongBook{{ConfigID: "ng_gb_005", StaticData: int(meta.StaticData), ItemType: 1002,
		Level: 6, MaxLevel: 49, StrAdd: int(row.StrAdd), StaAdd: int(row.StaAdd), DexAdd: int(row.DexAdd),
		IngAdd: int(row.IngAdd), SpiAdd: int(row.SpiAdd), MaxHPAdd: int(row.MaxHPAdd), MaxMPAdd: int(row.MaxMPAdd),
		MaxParryAdd: int(row.MaxParryAdd), MinMagicDefAdd: int(row.MinMagicDefAdd)}}
	pl.roleState.CurNeiGong = "ng_gb_005"
	book := derefBookOrZero(runningBookOf(&pl.roleState))
	sn := entergen.PanelOf(pl.roleState, book).Snapshot()
	for _, name := range []string{"PhyDamageAdd", "StiDamageAdd", "JujDamageAdd", "NegDamageAdd", "MasDamageAdd"} {
		want := 0.0
		if name == "StiDamageAdd" {
			want = gang
		}
		if got := sn.Slot(name); got != want {
			t.Errorf("%s = %g, want %g（废弃的公式行包不生效；刚伤只来自档行的 @SkillModifyPackRec）", name, got, want)
		}
	}
	if st := sn.Stats(); st.Deferred != 0 {
		t.Errorf("Deferred = %d, want 0", st.Deferred)
	}
	// 资源四件照常来自档行包。
	if got := sn.Add("MaxHP"); got != float64(row.MaxHPAdd) {
		t.Errorf("MaxHPAdd = %g, want %d", got, row.MaxHPAdd)
	}
}

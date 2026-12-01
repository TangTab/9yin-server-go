package attrspace

// space_cond_test.go 带条件的行与延后行里的百分比（mode 1）按百分比落位。
//
// 2026-12-01 验证出：带条件的行此前一律延后，条件成立后被当成直加——
// `ParryUpSpeedAdd,-100,1,20216`（BuffInParry 的等级层包 12127）得到 −100，而不是
// 「X 位的 −100%」＝ −1（官服格挡帧值）；值表达式 / 公式行求出来的值也一样不分 mode
// 直加。proppack 里「mode 1 ＋ 条件」67 行、mode 1 的值表达式行 10 行。

import (
	"math"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
)

func TestConditionalPercentRows(t *testing.T) {
	board := func(visit func(string, float64)) {
		whiteBoard()(visit)
		visit("RunSpeed", 3.9)
		visit("ParryUpSpeed", 1)
	}
	row := func(prop string, v float64, mode modifypack.Mode, cond string) modifypack.Row {
		return modifypack.Row{Prop: prop, Value: v, Mode: mode, Cond: cond}
	}
	id := SourceID{Kind: KindBuff, Key: "b"}
	src := NewFuncSource(id, func(out *Mutations) {
		// 行都取自 share 树：[12127] 招架耐力恢复速度降低100%、[1511] 防御提升80%、
		// [96742] 血量减少10%（成对写）、[6346] 木减益 移速 -60%。
		out.Row(row("ParryUpSpeedAdd", -100, modifypack.ModePercent, "20216")) // 单写加成位：X 位 1 × −100%
		out.Row(row("PhyDef", -50, modifypack.ModePercent, "yes"))             // X 位：18 × 0.5
		out.Row(row("MaxHP", -10, modifypack.ModePercent, "yes"))              // 成对写：黄字 ×0.9
		out.Row(row("MaxHPAdd", -10, modifypack.ModePercent, "yes"))           //         绿字 ×0.9
		out.Row(row("MaxHPAdd", 40, modifypack.ModeAdd, "yes"))                //         绿字的直加 40
		out.Row(row("RunSpeedAdd", -60, modifypack.ModePercent, "no"))         // 条件不成立
		out.Row(row("StrAdd", 5, modifypack.ModeAdd, "no"))
	})

	// 没有条件求值器：全部 Deferred，面板不变。
	sn := Compute(board, nil, src)
	if got := sn.Slot("ParryUpSpeedAdd"); got != 0 {
		t.Errorf("无求值器 ParryUpSpeedAdd = %g, want 0", got)
	}
	if st := sn.Stats(); st.Deferred != 7 {
		t.Errorf("无求值器 Deferred = %d, want 7", st.Deferred)
	}

	sn = Compute(board, &EvalContext{Cond: func(cond string) bool { return cond != "no" }}, src)
	for _, tc := range []struct {
		name string
		want float64
	}{
		{"ParryUpSpeedAdd", -1},         // 官服格挡帧：ParryUpSpeedAdd=-1
		{"ParryUpSpeed", 1},             // 白板不动
		{"PhyDef", 9},                   // 18 × 0.5
		{"MaxHP", math.Round(97 * 0.9)}, // 97 = 70 + 2·Str + 7·Sta
		{"MaxHPAdd", 36},                // (0 + 40) × 0.9
		{"RunSpeedAdd", 0},              // 条件不成立
		{"StrAdd", 0},
	} {
		if got := sn.Slot(tc.name); got != tc.want {
			t.Errorf("%s = %g, want %g", tc.name, got, tc.want)
		}
	}
	if st := sn.Stats(); st.Deferred != 2 {
		t.Errorf("Deferred = %d, want 2（两条条件为假的行）", st.Deferred)
	}
	// 百分比行贡献到的位记 0 值分量（下发面据此补位）；直加行记实际分量。
	if part, ok := sn.Part(id, "ParryUpSpeedAdd"); !ok || part != 0 {
		t.Errorf("来源分量 ParryUpSpeedAdd = %g,%v；要 0,true", part, ok)
	}
	if part, _ := sn.Part(id, "MaxHPAdd"); part != 40 {
		t.Errorf("来源分量 MaxHPAdd = %g, want 40", part)
	}
}

// TestLatePercentRows 延后行里的百分比按 mode 1 落位：X 位上乘自身、加成位上单写取
// X 位的 p%、成对写乘加成位自身。mode 2（公式行）求出来的值按定义是直加。
func TestLatePercentRows(t *testing.T) {
	half, _ := modifypack.ParseExpr("25+25")
	pair, _ := modifypack.ParseExpr("10")
	id := SourceID{Kind: KindBuff, Key: "late"}
	src := NewFuncSource(id, func(out *Mutations) {
		out.Row(modifypack.Row{Prop: "MaxParry", Expr: half, Mode: modifypack.ModePercent, Cond: "yes"}) // X 位：72 × 1.5
		out.Row(modifypack.Row{Prop: "PhyDefAdd", Expr: half, Mode: modifypack.ModePercent})             // 单写加成位：PhyDef X 位 × 50%
		out.Row(modifypack.Row{Prop: "MaxMP", Expr: pair, Mode: modifypack.ModePercent})                 // 成对写（两半都是延后行）：
		out.Row(modifypack.Row{Prop: "MaxMPAdd", Expr: pair, Mode: modifypack.ModePercent})              //   黄字 ×1.1、绿字 ×1.1
		out.Row(modifypack.Row{Prop: "MaxMPAdd", Value: 10, Mode: modifypack.ModeAdd})
		out.Row(modifypack.Row{Prop: "MaxParryAdd", Value: 50, Mode: modifypack.ModeFormula})       // 公式行：结果直加
		out.Row(modifypack.Row{Prop: "StrAdd", Value: 7, Mode: modifypack.ModeFormula, Cond: "no"}) // 条件不成立
	})
	eval := &EvalContext{Expr: true, Cond: func(cond string) bool { return cond == "yes" },
		Formula: func(formulaID string, _ func(string) float64) (float64, bool) {
			switch formulaID {
			case "50":
				return 50, true
			case "7":
				return 7, true
			}
			return 0, false
		}}
	sn := Compute(whiteBoard(), eval, src)
	for _, tc := range []struct {
		name string
		want float64
	}{
		{"MaxParry", 108}, // 72 × (1 + 50/100)
		{"PhyDef", 18},    // 白板不动
		{"PhyDefAdd", 9},  // 单写加成位：PhyDef X 位 18 × 50%
		{"MaxMP", math.Round((40 + 4*3 + 3) * 1.1)}, // 55 × 1.1 = 60.5 → 61（整型槽四舍五入）
		{"MaxMPAdd", 11},    // (0 + 10) × 1.1
		{"MaxParryAdd", 50}, // 公式行的结果直加
		{"StrAdd", 0},
	} {
		if got := sn.Slot(tc.name); got != tc.want {
			t.Errorf("%s = %g, want %g", tc.name, got, tc.want)
		}
	}
	if st := sn.Stats(); st.Deferred != 1 {
		t.Errorf("Deferred = %d, want 1（条件为假的公式行）", st.Deferred)
	}
	if part, _ := sn.Part(id, "PhyDefAdd"); part != 0 {
		t.Errorf("百分比延后行的来源分量应为 0（百分比的分量不记直加）: %g", part)
	}
	if part, _ := sn.Part(id, "MaxParryAdd"); part != 50 {
		t.Errorf("来源分量 MaxParryAdd = %g, want 50（公式行）", part)
	}
}

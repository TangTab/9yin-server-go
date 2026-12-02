package attrspace

// space_cond_test.go 带条件的行与延后行里的百分比（mode 1）按百分比落位。
//
// 2026-12-01 验证出：带条件的行此前一律延后，条件成立后被当成直加——
// `ParryUpSpeedAdd,-100,1,20216`（BuffInParry 的等级层包 12127）得到 −100，而不是
// 「总量的 −100%」；值表达式 / 公式行求出来的值也一样不分 mode 直加。proppack 里
// 「mode 1 ＋ 条件」67 行、mode 1 的值表达式行 10 行。百分比的基数＝X＋XAdd 的和
//（用户 2026-12-02 裁决）。

import (
	"math"
	"os"
	"path/filepath"
	"strings"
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
		out.Row(row("ParryUpSpeedAdd", -100, modifypack.ModePercent, "20216")) // 加成位：总量 1 × −100%
		out.Row(row("PhyDef", -50, modifypack.ModePercent, "yes"))             // X 位：总量 18 × −50%
		out.Row(row("MaxHP", -10, modifypack.ModePercent, "yes"))              // 成对写（只算一次）：黄字 ×0.9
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
		{"ParryUpSpeedAdd", -1},            // 总量（X 位 1）× −100%
		{"ParryUpSpeed", 1},                // 白板不动
		{"PhyDef", 9},                      // 18 − 总量 18 × 50%
		{"MaxHP", math.Round(97 * 0.9)},    // 97 = 70 + 2·Str + 7·Sta；成对写只算一次：黄字 ×0.9
		{"MaxHPAdd", math.Round(40 * 0.9)}, // 绿字 ×0.9（合计 −10%）
		{"RunSpeedAdd", 0},                 // 条件不成立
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

// TestLatePercentRows 延后行里的百分比按 mode 1 落位，成对写的判定把延后行也算进去：
// 单写行基数是 X＋XAdd 的和（对面位上的延后行——直加或百分比——会改变基数或结果，两位
// 都要跟着重算）；成对写两半都是延后行时同样只算一次。mode 2（公式行）求出来的值按定义
// 是直加。
func TestLatePercentRows(t *testing.T) {
	half, _ := modifypack.ParseExpr("25+25")
	pair, _ := modifypack.ParseExpr("10")
	id := SourceID{Kind: KindBuff, Key: "late"}
	src := NewFuncSource(id, func(out *Mutations) {
		out.Row(modifypack.Row{Prop: "MaxParry", Expr: half, Mode: modifypack.ModePercent, Cond: "yes"}) // X 位单写：总量 (72 ＋ 50) × 50% 进黄字
		out.Row(modifypack.Row{Prop: "PhyDefAdd", Expr: half, Mode: modifypack.ModePercent})             // 加成位单写：PhyDef 总量 18 × 50%
		out.Row(modifypack.Row{Prop: "MaxMP", Expr: pair, Mode: modifypack.ModePercent})                 // 成对写（两半都是延后行，只算一次）：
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
		{"MaxParry", 72 + 0.5*(72+50)},  // 对面的延后公式行先落了 50，基数是两位的和
		{"PhyDef", 18},                  // 白板不动
		{"PhyDefAdd", 9},                // 加成位单写：PhyDef 总量 18 × 50%
		{"MaxMP", math.Round(55 * 1.1)}, // 55 = 40 + 4·Ing + 3；黄字 ×1.1 = 60.5 → 61
		{"MaxMPAdd", math.Round(10 * 1.1)},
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

// TestPairPacksCountOnce 成对写只算一次（用户 2026-12-02 裁决：「应该只算一次」）。直接吃
// 数据根里的 proppack：先钉 [96742] 血量减少10%＝MaxHP,-10,1 ＋ MaxHPAdd,-10,1——黄字绿字
// 各 ×0.9、合计 −10%（按「两行各取一次总量」读是 83/26＝−20%，与注释矛盾）；再把全表的
// 成对写（真实树 31 对：[12877] 气血下降50%、[95759] 所有防御增加100%、[14941] 万影最大
// 气血降低20%、龙门关五维……两行全部等值）逐对过一遍——两行等值时每一位都是 ×(1+p)。
// 数据根没有 proppack 时跳过。
func TestPairPacksCountOnce(t *testing.T) {
	root := strings.TrimSpace(os.Getenv("NINEYIN_DATA_ROOT"))
	if root == "" {
		root = filepath.Join("..", "..", "testdata")
	}
	set, err := modifypack.Load(root, modifypack.Prop)
	if err != nil {
		t.Skipf("数据根 %s 装不了 proppack（%v）", root, err)
	}
	pack, ok := set.Prop("96742")
	if !ok {
		t.Skipf("数据根 %s 没有 [96742]", root)
	}
	packSource := func(pack *modifypack.Pack) Source {
		return NewFuncSource(SourceID{Kind: KindBuff, Key: pack.ID}, func(out *Mutations) {
			for _, row := range pack.Rows {
				out.Row(row)
			}
		})
	}
	// 对面的位另有直加 40（内功资源加成的形态），成对写分摊到两位才看得出合计。
	addSource := func(prop string) Source {
		return NewFuncSource(SourceID{Kind: KindNeiGong, Key: "book"}, func(out *Mutations) { out.AddNamed(prop, 40) })
	}
	percent := map[string]float64{} // [96742] 的常量百分比行
	for _, row := range pack.Rows {
		if row.Mode == modifypack.ModePercent && row.Expr == nil && row.Cond == "" {
			percent[row.Prop] = row.Value
		}
	}
	if percent["MaxHP"] != -10 || percent["MaxHPAdd"] != -10 {
		t.Fatalf("[96742] 应是 MaxHP,-10,1 ＋ MaxHPAdd,-10,1 两条百分比行，装载得到 %v", percent)
	}
	sn := Compute(whiteBoard(), nil, packSource(pack), addSource("MaxHPAdd"))
	// 黄字 97 × 0.9 = 87.3 → 87；绿字 40 × 0.9 = 36；合计 123 ＝ (97 ＋ 40) × 0.9 取整。
	for _, tc := range []struct {
		name string
		want float64
	}{
		{"MaxHP", math.Round(97 * 0.9)},
		{"MaxHPAdd", math.Round(40 * 0.9)},
	} {
		if got := sn.Slot(tc.name); got != tc.want {
			t.Errorf("[96742] %s = %g, want %g（×0.9；按两行各取一次读是 −20%%）", tc.name, got, tc.want)
		}
		if got := sn.Percent(tc.name); got != -10 {
			t.Errorf("[96742] Percent(%s) = %g, want -10（该位上的百分比行）", tc.name, got)
		}
	}
	// 全表成对写：两行等值、常量、无条件 → 每一位 ×(1+p)。
	type pair struct {
		pack   *modifypack.Pack
		x, add string
		p      float64
	}
	var pairs []pair
	set.Each(modifypack.Prop, func(pack *modifypack.Pack) bool {
		pct := map[string]float64{}
		for _, row := range pack.Rows {
			if row.Mode == modifypack.ModePercent && row.Expr == nil && row.Cond == "" {
				pct[row.Prop] = row.Value
			}
		}
		for prop, p := range pct {
			if base := strings.TrimSuffix(prop, addSuffix); base != prop && pct[base] == p {
				pairs = append(pairs, pair{pack, base, prop, p})
			}
		}
		return true
	})
	if len(pairs) == 0 {
		t.Fatal("全表没有找到成对写（[96742] 自己就是一对）")
	}
	for _, pr := range pairs {
		base := Compute(whiteBoard(), nil, addSource(pr.add))
		with := Compute(whiteBoard(), nil, packSource(pr.pack), addSource(pr.add))
		for _, name := range []string{pr.x, pr.add} {
			want := base.Slot(name) * (1 + pr.p/100)
			if got := with.Slot(name); math.Abs(got-want) > 0.5+1e-9 {
				t.Errorf("[%s] %s,%g,1 ＋ %s,%g,1：%s = %g, want ≈ %g（基线 %g × (1＋p)）",
					pr.pack.ID, pr.x, pr.p, pr.add, pr.p, name, got, want, base.Slot(name))
			}
		}
	}
	t.Logf("成对写 %d 对全部只算一次", len(pairs))
}

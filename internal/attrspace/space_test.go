package attrspace

// space_test.go 容器的合成、缓存与 diff。锚点出自官服抓包（docs/combat/属性
// 系统取证-官服0D与分层口径.md §三、§4.2）：纯新号、运行坐忘功 1 / 2 级、
// 唐门一内、大号——X 位＝白板＋五维推导，XAdd 位＝包分量，总量＝两位之和。

import (
	"math"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/attrdef"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
)

// fiveAdd 五维加成位来源（臂 / 体 / 身 / 息 / 罡），内功 Source 的最小形态。
func fiveAdd(str, sta, dex, ing, spi float64) Source {
	return NewFuncSource(SourceID{Kind: KindNeiGong, Key: "book"}, func(out *Mutations) {
		out.AddNamed("StrAdd", str)
		out.AddNamed("StaAdd", sta)
		out.AddNamed("DexAdd", dex)
		out.AddNamed("IngAdd", ing)
		out.AddNamed("SpiAdd", spi)
	})
}

// resourceAdd 资源四件的加成位来源。
func resourceAdd(kind SourceKind, key string, hp, mp, parry, magicDef float64) Source {
	return NewFuncSource(SourceID{Kind: kind, Key: key}, func(out *Mutations) {
		out.AddNamed("MaxHPAdd", hp)
		out.AddNamed("MaxMPAdd", mp)
		out.AddNamed("MaxParryAdd", parry)
		out.AddNamed("MinMagicDefAdd", magicDef)
	})
}

// whiteBoard 建号白板：五维 3、HP 70、MP 40、招架 72、外防 18（三件布衣）、
// 外功伤害倍率基值 1.0。
func whiteBoard() Base {
	return func(visit func(string, float64)) {
		for _, name := range []string{"Str", "Sta", "Dex", "Ing", "Spi"} {
			visit(name, 3)
		}
		visit("MaxHP", 70)
		visit("MaxMP", 40)
		visit("MaxParry", 72)
		visit("PhyDef", 18)
		visit("PhyDamageMul", 1)
	}
}

func TestOfficialAnchors(t *testing.T) {
	for _, tc := range []struct {
		name string
		srcs []Source
		want map[string][2]float64 // 属性 → (X 位, XAdd 位)
		five attrdef.Five
	}{
		{
			name: "纯新号",
			want: map[string][2]float64{
				"MaxHP": {97, 0}, "MaxMP": {55, 0}, "MeleePower": {3, 0}, "ShotPower": {3, 0}, "MagicPower": {3, 0},
				"PhyHit": {3, 0}, "Dodge": {3, 0}, "PhyVa": {3, 0}, "VaDef": {2, 0}, "MinMagicDef": {1, 0},
				"MaxParry": {72, 0}, "PhyDef": {18, 0},
			},
			five: attrdef.Five{Str: 3, Ing: 3, Dex: 3, Spi: 3, Sta: 3},
		},
		{
			name: "运行 1 级坐忘功",
			srcs: []Source{fiveAdd(2, 3, 2, 2, 2), resourceAdd(KindNeiGong, "res", 40, 10, 0, 0)},
			want: map[string][2]float64{
				"MaxHP": {122, 40}, "MaxMP": {65, 10}, "MeleePower": {5, 0}, "ShotPower": {5, 0}, "MagicPower": {5, 0},
				"VaDef": {3, 0}, "MinMagicDef": {1, 0}, "Str": {3, 2}, "Sta": {3, 3},
			},
			five: attrdef.Five{Str: 5, Ing: 5, Dex: 5, Spi: 5, Sta: 6},
		},
		{
			name: "运行 2 级坐忘功",
			srcs: []Source{fiveAdd(3, 4, 2, 3, 2), resourceAdd(KindNeiGong, "res", 0, 0, 0, 0)},
			want: map[string][2]float64{
				"MaxHP": {131, 0}, "MaxMP": {69, 0}, "MeleePower": {6, 0}, "VaDef": {4, 0},
			},
			five: attrdef.Five{Str: 6, Ing: 6, Dex: 5, Spi: 5, Sta: 7},
		},
		{
			name: "唐门一内（五维加成 7/7/3/2/15）",
			srcs: []Source{fiveAdd(7, 7, 15, 3, 2), resourceAdd(KindNeiGong, "res", 461, 134, 0, 0)},
			want: map[string][2]float64{
				"MaxHP": {160, 461}, "MaxMP": {69, 134}, "MeleePower": {10, 0}, "ShotPower": {18, 0}, "MagicPower": {6, 0},
				"PhyHit": {18, 0}, "MagicHit": {5, 0}, "MagicVa": {5, 0}, "VaDef": {5, 0},
			},
			five: attrdef.Five{Str: 10, Ing: 6, Dex: 18, Spi: 5, Sta: 10},
		},
		{
			name: "大号（五维加成 341/483/931/254/160）",
			srcs: []Source{
				fiveAdd(341, 483, 160, 931, 254),
				resourceAdd(KindNeiGong, "res", 24125, 6355, 9486, 802),
				NewFuncSource(SourceID{Kind: KindEquip, Key: "cloth"}, func(out *Mutations) {
					out.AddNamed("MeleePowerAdd", 247)
					out.AddNamed("ShotPowerAdd", 181)
					out.AddNamed("MagicPowerAdd", 206)
					out.AddNamed("PhyHitAdd", 182)
					out.AddNamed("MagicHitAdd", 314)
					out.AddNamed("VaDefAdd", 164)
				}),
			},
			want: map[string][2]float64{
				"MaxHP": {4160, 24125}, "MaxMP": {4033, 6355}, "MeleePower": {344, 247}, "ShotPower": {163, 181},
				"MagicPower": {934, 206}, "PhyHit": {163, 182}, "MagicHit": {257, 314}, "Dodge": {163, 0},
				"PhyVa": {344, 0}, "MagicVa": {257, 0}, "VaDef": {243, 164}, "MinMagicDef": {51, 802},
			},
			five: attrdef.Five{Str: 344, Ing: 934, Dex: 163, Spi: 257, Sta: 486},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sn := Compute(whiteBoard(), nil, tc.srcs...)
			if got := sn.Five(); got != tc.five {
				t.Errorf("五维总量 = %+v, want %+v", got, tc.five)
			}
			for name, want := range tc.want {
				if x, a := sn.X(name), sn.Add(name); x != want[0] || a != want[1] {
					t.Errorf("%s = X %g / Add %g, want %g / %g", name, x, a, want[0], want[1])
				}
				if total := sn.Total(name); total != want[0]+want[1] {
					t.Errorf("%s 总量 = %g, want %g", name, total, want[0]+want[1])
				}
			}
			// 帧里出现的名字（Names）与两位读数一致。
			for _, name := range sn.Names() {
				if sn.Slot(name) == 0 {
					t.Errorf("Names 里有 0 值的 %s", name)
				}
			}
		})
	}
}

func TestMutationsRow(t *testing.T) {
	expr, err := modifypack.ParseExpr("Str$+StrAdd$*0.02")
	if err != nil {
		t.Fatal(err)
	}
	rows := []modifypack.Row{
		{Prop: "MaxHPAdd", Value: 85, Mode: modifypack.ModeAdd},                   // 直加
		{Prop: "PhyDef", Value: 200, Mode: modifypack.ModeAdd},                    // 写在 X 名下 → X 位
		{Prop: "MaxHPAdd", Value: 10, Mode: modifypack.ModePercent},               // 百分比：取 MaxHP 总量（X＋XAdd）的 10%
		{Prop: "StrAdd", Value: 38459, Mode: modifypack.ModeFormula},              // mode 2 → 延后
		{Prop: "StrAdd", Expr: expr, Mode: modifypack.ModeAdd},                    // 值表达式 → 延后
		{Prop: "MaxHPAdd", Value: 1500, Mode: modifypack.ModeAdd, Cond: "121225"}, // 带条件 → 延后
		{Prop: "MelePowerAdd", Value: 3, Mode: modifypack.ModeAdd},                // 别名 → MeleePowerAdd
		{Prop: "PhyVaProb", Value: -3, Mode: modifypack.ModeAdd},                  // 行写 X、表里只有 XAdd → 落加成位
		{Prop: "PhyDamageMul", Value: 0.1, Mode: modifypack.ModeAdd},              // 倍率槽：比例小数，不取整
		{Prop: "NoSuchProp", Value: 1, Mode: modifypack.ModeAdd},                  // 解析不了 → 跳过
		{Prop: "CantUseSkill", Value: 1, Mode: modifypack.ModeAdd},                // 内部属性
	}
	src := NewFuncSource(SourceID{Kind: KindMisc, Key: "rows"}, func(out *Mutations) {
		for _, row := range rows {
			out.Row(row)
		}
	})
	sn := Compute(whiteBoard(), nil, src)
	// 85 ＋（MaxHP X 位 97 ＋ 直加 85）× 10% = 103.2 → 103（百分比的基数＝X＋XAdd 的和）。
	if got := sn.Add("MaxHP"); got != 103 {
		t.Errorf("MaxHPAdd = %g, want 103（85 ＋ (97 ＋ 85) × 10%%）", got)
	}
	if got := sn.X("PhyDef"); got != 218 {
		t.Errorf("PhyDef = %g, want 218（白板 18 + 200）", got)
	}
	if got := sn.Add("MeleePower"); got != 3 {
		t.Errorf("别名 MelePowerAdd → MeleePowerAdd = %g, want 3", got)
	}
	if got := sn.Add("PhyVaProb"); got != -3 {
		t.Errorf("PhyVaProb 应落加成位 PhyVaProbAdd = %g, want -3", got)
	}
	if got := sn.Slot("PhyDamageMul"); math.Abs(got-1.1) > 1e-9 {
		t.Errorf("PhyDamageMul = %g, want 1.1（白板 1.0 ＋ 0.1，不取整）", got)
	}
	if st := sn.Stats(); st.Skipped != 1 || st.Deferred != 3 {
		t.Errorf("Stats = %+v, want Skipped 1 / Deferred 3", st)
	}
	var cant float64
	sn.EachInternal(func(def *attrdef.Def, value float64) {
		if def.Name == "CantUseSkill" {
			cant = value
		}
	})
	if cant != 1 {
		t.Errorf("内部属性 CantUseSkill = %g, want 1", cant)
	}
	for _, name := range sn.Names() {
		if name == "CantUseSkill" {
			t.Error("内部属性不该出现在 Names 里")
		}
	}
}

func TestPercentPairAndAddOnly(t *testing.T) {
	// 成对写：MaxHP 与 MaxHPAdd 各 −10%（两个槽彼此独立）；Str / StrAdd 各 +1%。
	src := NewFuncSource(SourceID{Kind: KindBuff, Key: "b"}, func(out *Mutations) {
		out.Row(modifypack.Row{Prop: "MaxHP", Value: -10, Mode: modifypack.ModePercent})
		out.Row(modifypack.Row{Prop: "MaxHPAdd", Value: -10, Mode: modifypack.ModePercent})
		out.Row(modifypack.Row{Prop: "Str", Value: 1, Mode: modifypack.ModePercent})
		out.Row(modifypack.Row{Prop: "StrAdd", Value: 1, Mode: modifypack.ModePercent})
	})
	sn := Compute(whiteBoard(), nil, src)
	if got := sn.X("MaxHP"); got != math.Round(97*0.9) {
		t.Errorf("MaxHP = %g, want %g", got, math.Round(97*0.9))
	}
	if got := sn.X("Str"); got != 3 {
		t.Errorf("Str = %g, want 3（3 × 1.01 = 3.03 → 3）", got)
	}
	// 只有 XAdd 位的名字是独立槽：Total 取不到 X 位，Add 位照常。
	only := NewFuncSource(SourceID{Kind: KindEquip, Key: "w"}, func(out *Mutations) {
		out.AddNamed("StiDamageAdd", 970)
	})
	sn = Compute(whiteBoard(), nil, only)
	if got := sn.Slot("StiDamageAdd"); got != 970 {
		t.Errorf("StiDamageAdd = %g, want 970", got)
	}
	// 解析不了的名字与 0 值贡献都不留痕。
	dud := NewFuncSource(SourceID{Kind: KindMisc, Key: "dud"}, func(out *Mutations) {
		out.AddNamed("Nope", 5)
		out.AddNamed("MaxHPAdd", 0)
	})
	sn = Compute(whiteBoard(), nil, dud)
	if got := sn.Add("MaxHP"); got != 0 {
		t.Errorf("0 值贡献不该改变 MaxHPAdd: %g", got)
	}
	if st := sn.Stats(); st.Skipped != 1 {
		t.Errorf("Skipped = %d, want 1", st.Skipped)
	}
}

// TestPercentSemantics mode 1 的落位（设计书 K27；行都取自 share 树 proppack.ini）。
// 单写的百分比行基数＝该属性 X 位与 XAdd 位直加部分的和（用户 2026-12-02 裁决），给目标槽
// 加总量的 p%；成对写（同一来源在两位上各写一行）只算一次——按两位各自的直加部分分摊：
//
//	单写加成位  [1511] 外功与内功防御提升80%  PhyDefAdd,80,1      → PhyDef 总量的 80% 进绿字
//	单写加成位  [6346] 木减益               RunSpeedAdd,-60,1    → RunSpeed 总量的 −60%
//	单写 X 位   [6355] 太极弑神式           PhyDef,-50,1         → PhyDef 总量的 −50% 进黄字
//	成对写      [96742] 血量减少10%         MaxHP,-10,1 ＋ MaxHPAdd,-10,1 → 黄字绿字各 ×0.9（合计 −10%）
//	孤立加成位  [6353] 太极斩月式           PhyDamageAdd,-15,1   → 没有 X 位，槽自身
//
// 官服帧锚点：BuffInParry 的 RunSpeedAdd,-70,1 ↔ 格挡帧 RunSpeedAdd=-2.73（RunSpeed 3.9、
// 加成位无直加时基数就是 X 位）。
func TestPercentSemantics(t *testing.T) {
	board := func(visit func(string, float64)) {
		whiteBoard()(visit)
		visit("RunSpeed", 3.9)
	}
	percent := func(key string, rows ...modifypack.Row) Source {
		return NewFuncSource(SourceID{Kind: KindBuff, Key: key}, func(out *Mutations) {
			for _, row := range rows {
				out.Row(row)
			}
		})
	}
	pct := func(prop string, v float64) modifypack.Row {
		return modifypack.Row{Prop: prop, Value: v, Mode: modifypack.ModePercent}
	}
	near := func(got, want float64) bool { return math.Abs(got-want) < 1e-6 }

	// 单写加成位：取该属性总量（X＋XAdd 的直加部分）的百分比；加成位没有直加时就是 X 位；
	// X 位为 0 的属性仍是 0。
	sn := Compute(board, nil, percent("def", pct("PhyDefAdd", 80), pct("MinMagicDefAdd", 80)))
	if got := sn.Add("PhyDef"); got != 14 { // 18 × 0.8 = 14.4 → 14
		t.Errorf("PhyDefAdd = %g, want 14（PhyDef 总量 18 × 80%%）", got)
	}
	if got := sn.Add("MinMagicDef"); got != 1 { // X 位 round(0.2 × 3) = 1 → 0.8 → 1
		t.Errorf("MinMagicDefAdd = %g, want 1", got)
	}
	if got := sn.X("PhyDef"); got != 18 {
		t.Errorf("PhyDef X 位被百分比行改动: %g, want 18", got)
	}
	if v, ok := sn.Part(SourceID{Kind: KindBuff, Key: "def"}, "PhyDefAdd"); !ok {
		t.Errorf("百分比行贡献到的位要留痕（下发面据此补位），Part = %g,%t", v, ok)
	}
	// 移速是 f32 槽：不取整。
	sn = Compute(board, nil, percent("slow", pct("RunSpeedAdd", -60)))
	if got := sn.Slot("RunSpeedAdd"); !near(got, 3.9*-0.6) {
		t.Errorf("RunSpeedAdd = %g, want %g（RunSpeed 3.9 × −60%%）", got, 3.9*-0.6)
	}
	// 加成位上另有直加时，基数是两位的和（用户 2026-12-02 裁决）：直加 0.7 ＋ (3.9 ＋ 0.7) × −60%。
	speed := NewFuncSource(SourceID{Kind: KindNeiGong, Key: "book"}, func(out *Mutations) { out.AddNamed("RunSpeedAdd", 0.7) })
	sn = Compute(board, nil, percent("slow", pct("RunSpeedAdd", -60)), speed)
	if got := sn.Slot("RunSpeedAdd"); !near(got, 0.7+(3.9+0.7)*-0.6) {
		t.Errorf("RunSpeedAdd = %g, want %g（直加 0.7 ＋ (3.9 ＋ 0.7) × −60%%）", got, 0.7+(3.9+0.7)*-0.6)
	}
	// X 位上的百分比：基数同样是总量；XAdd 没有直加时就是 X × (1 + p)。
	sn = Compute(board, nil, percent("x", pct("PhyDef", -50)))
	if got := sn.X("PhyDef"); got != 9 {
		t.Errorf("PhyDef = %g, want 9（18 × 0.5）", got)
	}
	// XAdd 另有直加时，写在 X 位上的百分比行也取两位的和：18 − (18 ＋ 200) × 50% = −91，总量减半。
	sn = Compute(board, nil, percent("x", pct("PhyDef", -50)), func() Source {
		return NewFuncSource(SourceID{Kind: KindEquip, Key: "w"}, func(out *Mutations) { out.AddNamed("PhyDefAdd", 200) })
	}())
	if got := sn.X("PhyDef"); got != -91 {
		t.Errorf("PhyDef = %g, want -91（18 − (18 ＋ 200) × 50%%）", got)
	}
	// 成对写（[96742] 血量减少10%）只算一次：两行合起来是对总量的一次百分比，按两位各自的
	// 直加部分分摊——黄字 97 × 0.9 → 87、绿字 40 × 0.9 → 36，合计 −10%。
	sn = Compute(board, nil, percent("pair", pct("MaxHP", -10), pct("MaxHPAdd", -10)),
		resourceAdd(KindNeiGong, "book", 40, 0, 0, 0))
	if got := sn.X("MaxHP"); got != 87 { // 97 × 0.9 = 87.3 → 87
		t.Errorf("MaxHP = %g, want 87", got)
	}
	if got := sn.Add("MaxHP"); got != 36 { // 40 × 0.9
		t.Errorf("MaxHPAdd = %g, want 36（40 × 0.9）", got)
	}
	// 同一来源只在加成位上写百分比（不是成对写）：基数仍是两位的和，40 ＋ (97 ＋ 40) × 10%。
	sn = Compute(board, nil, percent("single", pct("MaxHPAdd", 10)),
		resourceAdd(KindNeiGong, "book", 40, 0, 0, 0))
	if got := sn.Add("MaxHP"); got != 54 { // 40 + 13.7 = 53.7 → 54
		t.Errorf("MaxHPAdd = %g, want 54（40 ＋ (97 ＋ 40) × 10%%）", got)
	}
	// 孤立加成位（没有 X 位）：槽自身。
	sn = Compute(board, nil, percent("orphan", pct("PhyDamageAdd", -15)))
	if got := sn.Slot("PhyDamageAdd"); got != 0 {
		t.Errorf("PhyDamageAdd = %g, want 0（没有 X 位，0 × 0.85）", got)
	}
	sn = Compute(board, nil, percent("orphan", pct("PhyDamageAdd", -15)), func() Source {
		return NewFuncSource(SourceID{Kind: KindEquip, Key: "w"}, func(out *Mutations) { out.AddNamed("PhyDamageAdd", 20) })
	}())
	if got := sn.Slot("PhyDamageAdd"); got != 17 { // 20 × 0.85 = 17
		t.Errorf("PhyDamageAdd = %g, want 17（20 × 0.85）", got)
	}
}

func TestDeferredEval(t *testing.T) {
	expr, _ := modifypack.ParseExpr("Str$+StrAdd$*0.02")
	src := NewFuncSource(SourceID{Kind: KindJingMai, Key: "m"}, func(out *Mutations) {
		out.AddNamed("StrAdd", 100)
		out.Row(modifypack.Row{Prop: "StrAdd", Expr: expr, Mode: modifypack.ModeAdd}) // (3 + 100) × 0.02 = 2.06（顺序求值）
		out.Row(modifypack.Row{Prop: "MaxHPAdd", Value: 38462, Mode: modifypack.ModeFormula})
		out.Row(modifypack.Row{Prop: "MaxHPAdd", Value: 1500, Mode: modifypack.ModeAdd, Cond: "yes"})
		out.Row(modifypack.Row{Prop: "MaxHPAdd", Value: 99, Mode: modifypack.ModeAdd, Cond: "no"})
	})
	// 没有求值器：四条延后行全部 Deferred，只有直加的 100 生效。
	sn := Compute(whiteBoard(), nil, src)
	if got := sn.Add("Str"); got != 100 {
		t.Errorf("无求值器 StrAdd = %g, want 100", got)
	}
	if st := sn.Stats(); st.Deferred != 4 {
		t.Errorf("无求值器 Deferred = %d, want 4", st.Deferred)
	}
	// 有求值器：条件为真的行计入、为假的不计；公式行经回调（自身属性取延后行求值
	// 前的值）；那条表达式引用了自己所在的目标槽（StrAdd = Str$ + StrAdd$ × 2%），
	// 开关打开也不求值（K21）→ StrAdd 仍是 100。
	eval := &EvalContext{
		Expr: true,
		Formula: func(id string, self func(string) float64) (float64, bool) {
			if id != "38462" {
				return 0, false
			}
			// 公式以自身属性为输入：P1 ＋ (MeleePower ＋ MeleePowerAdd) × 0.1；这个
			// 来源给了 StrAdd 100，外功强度是 103 → 2140 ＋ 10.3。
			if self == nil || self("MeleePower") != 103 || self("MeleePowerAdd") != 0 {
				return 0, false
			}
			return 2140 + (self("MeleePower")+self("MeleePowerAdd"))*0.1, true
		},
		Cond: func(id string) bool { return id == "yes" },
	}
	sn = Compute(whiteBoard(), eval, src)
	if got := sn.Add("Str"); got != 100 {
		t.Errorf("自引用表达式行不该求值: StrAdd = %g, want 100", got)
	}
	if got := sn.Add("MaxHP"); got != 3650 {
		t.Errorf("MaxHPAdd = %g, want 3650（公式 2150.3 ＋ 条件行 1500，整型槽取整）", got)
	}
	if st := sn.Stats(); st.Deferred != 2 {
		t.Errorf("Deferred = %d, want 2（条件为假的那条 ＋ 自引用表达式那条）", st.Deferred)
	}
	if part, ok := sn.Part(SourceID{Kind: KindJingMai, Key: "m"}, "MaxHPAdd"); !ok || part != 3650.3 {
		t.Errorf("来源分量 MaxHPAdd = %g,%v want 3650.3", part, ok)
	}
}

// TestSelfReferencingExprNotEvaluated 引用自己目标槽的表达式行（StrAdd = Str$ +
// StrAdd$ × 2%「全属性加 2%」）取求值前还是求值后的累计值未定（K21）：开关打开
// 也不求值、计 Deferred；只引用别的属性的表达式（ShmTempPoint$ × 0.001）照常求值。
func TestSelfReferencingExprNotEvaluated(t *testing.T) {
	self, _ := modifypack.ParseExpr("Str$+StrAdd$*0.02")
	other, _ := modifypack.ParseExpr("MaxHP$*0.5")
	src := NewFuncSource(SourceID{Kind: KindNeiGong, Key: "b"}, func(out *Mutations) {
		out.AddNamed("StrAdd", 100)
		out.Row(modifypack.Row{Prop: "StrAdd", Expr: self, Mode: modifypack.ModeAdd})
		out.Row(modifypack.Row{Prop: "MaxHPAdd", Expr: other, Mode: modifypack.ModeAdd})
	})
	sn := Compute(whiteBoard(), &EvalContext{Expr: true}, src)
	if got := sn.Add("Str"); got != 100 {
		t.Errorf("自引用表达式行不该求值: StrAdd = %g, want 100", got)
	}
	// 取延后行求值前的 X 位：这个来源给了 StrAdd 100，MaxHP 的 X 位是 70＋2×103＋7×3
	// ＝ 297；MaxHPAdd 是整型槽，148.5 四舍五入成 149。
	if got := sn.Add("MaxHP"); got != 149 {
		t.Errorf("非自引用表达式行应求值: MaxHPAdd = %g, want 149（297 × 0.5 取整）", got)
	}
	if st := sn.Stats(); st.Deferred != 1 {
		t.Errorf("Deferred = %d, want 1（自引用的那条）", st.Deferred)
	}
}

func TestSpaceCacheAndDiff(t *testing.T) {
	space := New(whiteBoard())
	book := fiveAdd(2, 3, 2, 2, 2)
	space.Set(book)
	space.Set(resourceAdd(KindNeiGong, "res", 40, 10, 0, 0))
	first := space.Snapshot()
	if got := first.X("MaxHP"); got != 122 {
		t.Fatalf("MaxHP = %g, want 122", got)
	}
	// 版本没变：同一份快照。
	if again := space.Snapshot(); again != first {
		t.Fatal("没有标脏却重算了")
	}
	// 换书：同 ID 替换来源。
	space.Set(fiveAdd(3, 4, 2, 3, 2))
	second := space.Snapshot()
	if second == first {
		t.Fatal("换来源后没有重算")
	}
	if got := second.X("MaxHP"); got != 131 {
		t.Errorf("2 级 MaxHP = %g, want 131", got)
	}
	// diff：受推导影响的 X 位与变化的加成位，协议表序。
	changes := Diff(first, second)
	want := map[string]float64{
		"StrAdd": 3, "StaAdd": 4, "IngAdd": 3, // 2 级坐忘功：3/4/2/3/2
		"MeleePower": 6, "MagicPower": 6, "PhyVa": 6, "VaDef": 4, // 随五维总量变的推导位
		"MaxHP": 131, "MaxMP": 69,
	}
	if len(changes) != len(want) {
		t.Fatalf("diff = %+v, want %d 条", changes, len(want))
	}
	last := attrdef.Slot(0)
	for _, c := range changes {
		if want[c.Name] != c.Value {
			t.Errorf("diff 项 %s=%g 不在期望里（want %g）", c.Name, c.Value, want[c.Name])
		}
		if slot := slotOf(c.Name); slot < last {
			t.Errorf("diff 没按协议表序：%s 排在后面", c.Name)
		} else {
			last = slot
		}
	}
	// 摘掉运行书：加成位归 0 的变化照常出，推导位回到白板。
	space.Remove(SourceID{Kind: KindNeiGong, Key: "book"})
	for _, id := range space.SourceIDs() {
		space.Remove(id)
	}
	third := space.Snapshot()
	changes = Diff(second, third)
	if len(changes) == 0 {
		t.Fatal("摘掉来源后应有变化")
	}
	for _, c := range changes {
		if c.Name == "StrAdd" && c.Value != 0 {
			t.Errorf("摘掉来源后 StrAdd 应归 0, got %g", c.Value)
		}
	}
	if third.X("MaxHP") != 97 {
		t.Errorf("摘掉来源后 MaxHP = %g, want 97", third.X("MaxHP"))
	}
	// 空容器与 nil 容器都是空快照。
	var nilSpace *Space
	if nilSpace.Snapshot().Total("MaxHP") != 0 || len(Diff(nil, nil)) != 0 || len(empty.Names()) != 0 {
		t.Error("nil 容器应给空快照")
	}
}

func TestPartsAndSources(t *testing.T) {
	book := resourceAdd(KindNeiGong, "ng_jh_001", 40, 10, 0, 0)
	meridian := NewFuncSource(SourceID{Kind: KindJingMai, Key: "jm_zutaiyang_jin"}, func(out *Mutations) {
		out.AddNamed("MaxHPAdd", 81)
		out.AddNamed("StiDefAdd", 13)
	})
	sn := Compute(whiteBoard(), nil, fiveAdd(2, 3, 2, 2, 2), book, meridian)
	// 激活足太阳经筋：MaxHPAdd 40 → 121（官服完整引导-女 t=566.9）。
	if got := sn.Add("MaxHP"); got != 121 {
		t.Errorf("MaxHPAdd = %g, want 121", got)
	}
	ids := sn.Sources()
	if len(ids) != 3 || ids[0].Kind != KindNeiGong || ids[2].String() != "jingmai:jm_zutaiyang_jin" {
		t.Errorf("Sources = %v", ids)
	}
	if part, _ := sn.Part(SourceID{Kind: KindNeiGong, Key: "ng_jh_001"}, "MaxHPAdd"); part != 40 {
		t.Errorf("书分量 MaxHPAdd = %g, want 40", part)
	}
	if part, _ := sn.Part(SourceID{Kind: KindJingMai, Key: "jm_zutaiyang_jin"}, "MaxHPAdd"); part != 81 {
		t.Errorf("经脉分量 MaxHPAdd = %g, want 81", part)
	}
	if _, ok := sn.Part(SourceID{Kind: KindEquip, Key: "none"}, "MaxHPAdd"); ok {
		t.Error("没登记的来源不该有分量")
	}
	var meridianNames []string
	sn.EachPart(SourceID{Kind: KindJingMai, Key: "jm_zutaiyang_jin"}, func(def *attrdef.Def, _ float64) {
		meridianNames = append(meridianNames, def.Name)
	})
	if len(meridianNames) != 2 {
		t.Errorf("经脉分量属性 = %v", meridianNames)
	}
}

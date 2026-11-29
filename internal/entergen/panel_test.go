package entergen

// panel_test.go 统一面板两位取值的回归（2026-11-29 真机六项里的 1 / 2 / 3 / 4 / 5）。
//
// 官服锚点出自 docs/combat/属性系统取证-官服0D与分层口径.md §三、§4.2：
//
//	纯新号（五维 3×5）              MaxHP=97  MaxMP=55  MeleePower=3  VaDef=2  MinMagicDef=1  PhyDef=18
//	运行 1 级坐忘功（2/3/2/2/2）      MaxHP=122 MaxMP=65  MeleePower=5  VaDef=3  MaxHPAdd=40  MaxMPAdd=10
//
// 客户端人物面板黄字读 X 位、绿字读 XAdd 位（四系内防的黄字统一读 MinMagicDef）。

import (
	"strconv"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// zuoWangGong 1 级坐忘功的档行（官服「完整引导-女」t=557）。
var zuoWangGong = rolestate.NeiGongBook{ConfigID: "ng_jh_001", StaticData: 1, ItemType: 1002,
	Level: 1, MaxLevel: 36, StrAdd: 2, StaAdd: 3, DexAdd: 2, IngAdd: 2, SpiAdd: 2, MaxHPAdd: 40, MaxMPAdd: 10}

// withBook 给测试上下文挂运行书。
func withBook(t *testing.T, book rolestate.NeiGongBook) Context {
	t.Helper()
	ctx := testContext(t)
	ctx.State.NeiGong = []rolestate.NeiGongBook{book}
	ctx.State.CurNeiGong = book.ConfigID
	return ctx
}

// assertProps 逐属性比对（值以 int 比较；浮点槽按 0.1 容差）。
func assertProps(t *testing.T, where string, props map[string]string, want map[string]int32) {
	t.Helper()
	for name, w := range want {
		got, ok := props[name]
		if !ok {
			t.Errorf("%s 缺 %s，要 %d", where, name, w)
			continue
		}
		v, err := strconv.ParseFloat(got, 64)
		if err != nil || float32(v) != float32(w) {
			t.Errorf("%s %s = %q，要 %d", where, name, got, w)
		}
	}
}

// TestPanelOfficialAnchors 纯新号与运行坐忘功两档：0x0D、人物数据批、基础属性批
// 三处的两位取值与官服帧逐值相等；b-line 白板（威力 80 / 命中 50 / 闪避 35 /
// 暴击值 16、外防 60、四系内防 50）不再出帧。
func TestPanelOfficialAnchors(t *testing.T) {
	for _, tc := range []struct {
		name string
		book *rolestate.NeiGongBook
		want map[string]int32
	}{
		{name: "纯新号", want: map[string]int32{
			"MaxHP": 97, "MaxMP": 55, "MaxHPAdd": 0, "MaxMPAdd": 0, "MinMagicDefAdd": 0,
			"MeleePower": 3, "ShotPower": 3, "MagicPower": 3, "PhyHit": 3, "MagicHit": 3, "Dodge": 3, "PhyVa": 3, "MagicVa": 3,
			"MeleePowerAdd": 0, "ShotPowerAdd": 0, "MagicPowerAdd": 0, "PhyHitAdd": 0, "MagicHitAdd": 0, "DodgeAdd": 0, "PhyVaAdd": 0, "MagicVaAdd": 0,
			"VaDef": 2, "VaDefAdd": 0, "MinMagicDef": 1, "HitHP": 97, "HP": 97, "MP": 55,
		}},
		{name: "运行坐忘功", book: &zuoWangGong, want: map[string]int32{
			"MaxHP": 122, "MaxMP": 65, "MaxHPAdd": 40, "MaxMPAdd": 10, "MinMagicDefAdd": 0,
			"MeleePower": 5, "ShotPower": 5, "MagicPower": 5, "PhyHit": 5, "MagicHit": 5, "Dodge": 5, "PhyVa": 5, "MagicVa": 5,
			"MeleePowerAdd": 0, "ShotPowerAdd": 0, "MagicPowerAdd": 0, "PhyHitAdd": 0, "MagicHitAdd": 0, "DodgeAdd": 0, "PhyVaAdd": 0, "MagicVaAdd": 0,
			"VaDef": 3, "VaDefAdd": 0, "MinMagicDef": 1, "HitHP": 162, "HP": 162, "MP": 75,
			"StrAdd": 2, "StaAdd": 3, "DexAdd": 2, "IngAdd": 2, "SpiAdd": 2,
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := testContext(t)
			if tc.book != nil {
				ctx = withBook(t, *tc.book)
			}
			appearance, err := AppearanceFrame(ctx)
			if err != nil {
				t.Fatal(err)
			}
			vital, err := PlayerVitalBatchFrame(ctx)
			if err != nil {
				t.Fatal(err)
			}
			base, err := BasePropertyFrames(ctx)
			if err != nil || len(base) != 1 {
				t.Fatalf("基础属性批 = %d 帧 %v", len(base), err)
			}
			phyDef := EquipPhyDef(&ctx.State)
			want := map[string]int32{"PhyDef": phyDef}
			for k, v := range tc.want {
				want[k] = v
			}
			assertProps(t, "人物数据批", vitalProps(t, vital), want)
			// 0x0D 只带五维基础位，不带加成位（裁决 Q9：加成位由 0x10 推）。
			for _, name := range fiveAddProps[:] {
				delete(want, name)
			}
			assertProps(t, "0x0D", decodeAppearanceProps(t, appearance), want)
			for _, prop := range walkAppearanceProps(t, appearance) {
				if isFiveAdd(prop.name) {
					t.Errorf("0x0D 不该带五维加成位 %s", prop.name)
				}
			}
			// 基础属性批：上限与当前血蓝同 0x0D（此前发白板 70/40，把刚下发的当前
			// 血蓝盖回去——满血 162 的号血条停在 70，打坐没有东西可回）。
			assertProps(t, "基础属性批", vitalProps(t, base[0]), map[string]int32{
				"MaxHP": tc.want["MaxHP"], "MaxMP": tc.want["MaxMP"], "HP": tc.want["HP"], "MP": tc.want["MP"],
			})

			// 四系内防 X 位：0x0D 带零值，人物数据批不带（官服从不推；b-line 白板 50 已删）。
			for _, name := range []string{"StiDef", "JujDef", "NegDef", "MasDef"} {
				if got := decodeAppearanceProps(t, appearance)[name]; got != "0" {
					t.Errorf("0x0D %s = %q，要 0", name, got)
				}
				props, _ := decodeVitalProps(t, vital)
				if _, ok := props[name]; ok {
					t.Errorf("人物数据批不该带 %s（X 位恒 0，加成走 %sAdd）", name, name)
				}
			}
			// 外功招架 / 内功化解 50% 基值随物化帧走（官服 0x0D 两种形态都带）。
			for _, name := range []string{"PhyParryDamRes", "MagicParryDamRes"} {
				if got := decodeAppearanceProps(t, appearance)[name]; got != "50" {
					t.Errorf("0x0D %s = %q，要 50", name, got)
				}
			}
		})
	}
}

// TestPanelDexVersusSpi 五维各不相等时各推导位取对维：内功命中 / 内功暴击值跟
// 罡气（此前 0x0D 里误跟身法），远程威力 / 外功命中 / 闪避跟身法。
func TestPanelDexVersusSpi(t *testing.T) {
	ctx := testContext(t)
	ctx.State.Str, ctx.State.Sta, ctx.State.Dex, ctx.State.Ing, ctx.State.Spi = 10, 20, 30, 40, 50
	want := map[string]int32{
		"MeleePower": 10, "PhyVa": 10, "ShotPower": 30, "PhyHit": 30, "Dodge": 30,
		"MagicPower": 40, "MagicHit": 50, "MagicVa": 50, "VaDef": 10, "MinMagicDef": 10,
		"MaxHP": 70 + 2*10 + 7*20, "MaxMP": 40 + 4*40 + 50,
	}
	appearance, err := AppearanceFrame(ctx)
	if err != nil {
		t.Fatal(err)
	}
	assertProps(t, "0x0D", decodeAppearanceProps(t, appearance), want)
	vital, err := PlayerVitalBatchFrame(ctx)
	if err != nil {
		t.Fatal(err)
	}
	assertProps(t, "人物数据批", vitalProps(t, vital), want)
	derived := map[string]int32{}
	for _, spec := range DerivedAttributeValues(ctx.State) {
		derived[spec.Name] = spec.Value
	}
	for _, name := range []string{"MeleePower", "PhyVa", "ShotPower", "PhyHit", "Dodge", "MagicPower", "MagicHit", "MagicVa", "VaDef", "MinMagicDef", "MaxHP", "MaxMP"} {
		if derived[name] != want[name] {
			t.Errorf("推导位单帧族 %s = %d，要 %d", name, derived[name], want[name])
		}
	}
}

// TestPanelFiveAddKeepsBookPart 五维加成位＝内功＋经脉总量，经脉加成不再把内功
// 那一份盖掉（2026-11-29 真机：激活经脉后臂力加成从 14 掉到 11——同一帧里
// StrAdd 先发 14、又被「仅经脉分量」的 11 覆写）。资源 Add 位同理只含包分量。
func TestPanelFiveAddKeepsBookPart(t *testing.T) {
	sys := withJingMaiSystem(t)
	ctx := withBook(t, zuoWangGong)
	// 换上夹具经脉行（已开通 jm_a / jm_b；jm_a 1 级：MaxHPAdd 10、StaAdd 2），
	// 只激活 jm_a。
	opened := jmOpenState(sys)
	ctx.State.JingMai = opened.JingMai
	ctx.State.JingMaiState.Active = []string{"jm_a"}

	vital, err := PlayerVitalBatchFrame(ctx)
	if err != nil {
		t.Fatal(err)
	}
	props, counts := decodeVitalProps(t, vital)
	// StaAdd＝书 3＋经脉 2；体魄总量 8 → MaxHP＝70＋2×5＋7×8；MaxHPAdd＝书 40＋
	// 经脉 10（体魄的 ×7 推导在 X 位，不进 Add）。
	assertProps(t, "人物数据批", props, map[string]int32{
		"StrAdd": 2, "StaAdd": 5, "MaxHP": 136, "MaxHPAdd": 50, "VaDef": 4, "HP": 186,
	})
	for _, name := range fiveAddProps[:] {
		if counts[name] != 1 {
			t.Errorf("人物数据批 %s 出现 %d 次，要 1 次（重复即被覆写）", name, counts[name])
		}
	}
	appearance, err := AppearanceFrame(ctx)
	if err != nil {
		t.Fatal(err)
	}
	assertProps(t, "0x0D", decodeAppearanceProps(t, appearance), map[string]int32{
		"MaxHP": 136, "MaxHPAdd": 50, "VaDef": 4, "HP": 186,
	})
}

// TestBasePropertyKeepsPersistedVitals 基础属性批的当前血蓝取进场口径（存档
// 持久值，0＝满值），不再发白板 70/40。
func TestBasePropertyKeepsPersistedVitals(t *testing.T) {
	for _, tc := range []struct {
		name           string
		curHP, curMP   int
		wantHP, wantMP int32
	}{
		{name: "未持久化＝满值", curHP: 0, curMP: 0, wantHP: 162, wantMP: 75},
		{name: "存档半血半蓝", curHP: 100, curMP: 50, wantHP: 100, wantMP: 50},
		{name: "超上限钳制", curHP: 9999, curMP: 9999, wantHP: 162, wantMP: 75},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := withBook(t, zuoWangGong)
			ctx.CurHP, ctx.CurMP = tc.curHP, tc.curMP
			base, err := BasePropertyFrames(ctx)
			if err != nil || len(base) != 1 {
				t.Fatalf("基础属性批 = %d 帧 %v", len(base), err)
			}
			assertProps(t, "基础属性批", vitalProps(t, base[0]), map[string]int32{
				"MaxHP": 122, "MaxMP": 65, "HP": tc.wantHP, "MP": tc.wantMP,
			})
		})
	}
}

// TestCombatAttributeValuesTwoSlots 战斗面板单帧族：加成位只含包分量，推导位另成
// 一族（215 换书 / 书升级 / 经脉激活后跟着重推）。
func TestCombatAttributeValuesTwoSlots(t *testing.T) {
	ctx := withBook(t, zuoWangGong)
	adds := map[string]int32{}
	for _, spec := range CombatAttributeValues(ctx.State) {
		adds[spec.Name] = spec.Value
	}
	wantAdds := map[string]int32{"StrAdd": 2, "StaAdd": 3, "DexAdd": 2, "IngAdd": 2, "SpiAdd": 2,
		"MaxHPAdd": 40, "MaxMPAdd": 10, "MaxParryAdd": 0, "MinMagicDefAdd": 0}
	if len(adds) != len(wantAdds) {
		t.Errorf("加成位 %d 项: %v", len(adds), adds)
	}
	for name, want := range wantAdds {
		if adds[name] != want {
			t.Errorf("加成位 %s = %d，要 %d", name, adds[name], want)
		}
	}
}

// TestPanelNeiGongResourceAddsComputedPerLevel 运行内功的直接资源加成按**当前层**
// 现算，不读书档快照：登记了取值面就用它（坐忘功 L1 气血 40、L6 130），存档里的
// 值不参与；取值面查不到这本书这一层、或没登记时才回退存档值。2026-11-29 真机：
// 6 级坐忘功仍发 1 级补进档的 MaxHPAdd=40。
func TestPanelNeiGongResourceAddsComputedPerLevel(t *testing.T) {
	t.Cleanup(func() { SetNeiGongResources(nil) })
	book := zuoWangGong               // Level 1，存档快照 MaxHPAdd 40 / MaxMPAdd 10
	book.Level, book.MaxHPAdd = 6, 40 // 升到 6 级，存档快照没跟着变
	state := rolestate.RoleState{HP: 70, MP: 40, Str: 3, Sta: 3, Dex: 3, Ing: 3, Spi: 3}
	state.NeiGong, state.CurNeiGong = []rolestate.NeiGongBook{book}, book.ConfigID

	// 没登记取值面：回退书档里的存档值。
	if got := PanelOf(state, book).Add("MaxHPAdd"); got != 40 {
		t.Fatalf("未登记时应回退存档值: MaxHPAdd = %d", got)
	}
	// 登记：按当前层现算（坐忘功 L6 档：气血 130、内力 20、招架 0、内防 0）。
	SetNeiGongResources(func(b rolestate.NeiGongBook) (ResourceAdds, bool) {
		if b.ConfigID != "ng_jh_001" {
			return ResourceAdds{}, false
		}
		switch b.Level {
		case 1:
			return ResourceAdds{MaxHPAdd: 40, MaxMPAdd: 10}, true
		case 6:
			return ResourceAdds{MaxHPAdd: 130, MaxMPAdd: 20, MaxParryAdd: 30, MinMagicDefAdd: 4}, true
		}
		return ResourceAdds{}, false
	})
	panel := PanelOf(state, book)
	if got := panel.Add("MaxHPAdd"); got != 130 {
		t.Errorf("6 级 MaxHPAdd = %d，要 130（按当前层现算，不是存档的 40）", got)
	}
	if got := panel.Add("MaxMPAdd"); got != 20 {
		t.Errorf("6 级 MaxMPAdd = %d，要 20", got)
	}
	if got := panel.Add("MaxParryAdd"); got != 30 {
		t.Errorf("6 级 MaxParryAdd = %d，要 30", got)
	}
	if got := panel.Add("MinMagicDefAdd"); got != 4 {
		t.Errorf("6 级 MinMagicDefAdd = %d，要 4", got)
	}
	// 降回 1 级：现算值跟着层走。
	low := book
	low.Level = 1
	if got := PanelOf(state, low).Add("MaxHPAdd"); got != 40 {
		t.Errorf("1 级 MaxHPAdd = %d，要 40", got)
	}
	// 总上限＝X 位＋现算的加成位：6 级五维加成 5/8/4/5/4 → 总量 8/11/7/8/7 →
	// MaxHP X=163、MaxMP X=79。
	high := book
	high.StrAdd, high.StaAdd, high.DexAdd, high.IngAdd, high.SpiAdd = 5, 8, 4, 5, 4
	if hp, mp := DerivedMaxHP(state, high), DerivedMaxMP(state, high); hp != 163+130 || mp != 79+20 {
		t.Errorf("总上限 HP/MP = %d/%d，要 293/99", hp, mp)
	}
	// 登录帧带的加成位同源。
	state.NeiGong = []rolestate.NeiGongBook{high}
	vital, err := PlayerVitalBatchFrame(Context{Identity: Identity{ObjectID: 1, OwnerID: 1}, State: state})
	if err != nil {
		t.Fatal(err)
	}
	assertProps(t, "人物数据批", vitalProps(t, vital), map[string]int32{"MaxHPAdd": 130, "MaxMPAdd": 20, "MaxParryAdd": 30, "MinMagicDefAdd": 4})
	// 取值面查不到这本书这一层：回退存档值。
	unknown := high
	unknown.Level = 99
	if got := PanelOf(state, unknown).Add("MaxHPAdd"); got != 40 {
		t.Errorf("查不到档行时应回退存档值 40: MaxHPAdd = %d", got)
	}
	// 撤销：回到存档值。
	SetNeiGongResources(nil)
	if got := PanelOf(state, high).Add("MaxHPAdd"); got != 40 {
		t.Errorf("撤销后应回退存档值 40: MaxHPAdd = %d", got)
	}
}

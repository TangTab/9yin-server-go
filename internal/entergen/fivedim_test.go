package entergen

// fivedim_test.go 五维取值面单测：运行书的选择、EffectiveFive 与分量模型的
// 对应、登录各帧的五维两位（0x0D 与基础属性批发基础位，人物数据批与战斗面板
// 单帧族只发加成位）、激活的经脉进加成位、官服坐忘功锚点。

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/fivedim"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// vitalProps 0x10 帧的名→串值 map。
func vitalProps(t *testing.T, frame []byte) map[string]string {
	t.Helper()
	props, _ := decodeVitalProps(t, frame)
	return props
}

// fiveNames / fiveAddNames 五维的基础位（X）与加成位（XAdd）属性名，序同
// EffectiveFive 的返回（Str/Sta/Dex/Ing/Spi）。
var (
	fiveNames    = []string{"Str", "Sta", "Dex", "Ing", "Spi"}
	fiveAddNames = []string{"StrAdd", "StaAdd", "DexAdd", "IngAdd", "SpiAdd"}
)

// fiveAt 取一组属性里的五维第 d 维（add＝加成位，否则基础位），缺席报错。
func fiveAt(t *testing.T, props map[string]string, d int, add bool) int32 {
	t.Helper()
	names := fiveNames
	if add {
		names = fiveAddNames
	}
	v, err := strconv.Atoi(props[names[d]])
	if err != nil {
		t.Fatalf("属性 %s 缺席或非数值: %q", names[d], props[names[d]])
	}
	return int32(v)
}

// fiveRow 取一组属性里的五维（Str/Sta/Dex/Ing/Spi）。
func fiveRow(t *testing.T, props map[string]string) (str, sta, dex, ing, spi int32) {
	t.Helper()
	return fiveAt(t, props, 0, false), fiveAt(t, props, 1, false), fiveAt(t, props, 2, false),
		fiveAt(t, props, 3, false), fiveAt(t, props, 4, false)
}

// fiveOf 一组五维值按 Str/Sta/Dex/Ing/Spi 序取出。
func fiveOf(v fivedim.Values) [5]int32 {
	return [5]int32{v.Int32(fivedim.Str), v.Int32(fivedim.Sta), v.Int32(fivedim.Dex), v.Int32(fivedim.Ing), v.Int32(fivedim.Spi)}
}

func TestRunningBook(t *testing.T) {
	if book := RunningBook(rolestate.RoleState{}); book.ConfigID != "" {
		t.Fatalf("没有书应是零书, got %+v", book)
	}
	ctx := runningNeiGongContext(t) // 两本书，CurNeiGong=第二本
	if book := RunningBook(ctx.State); book.ConfigID != "ng_yh_001" {
		t.Errorf("运行书 = %s, want ng_yh_001", book.ConfigID)
	}
	// 未设或查无：回退首本。
	for _, cur := range []string{"", "ng_none"} {
		ctx.State.CurNeiGong = cur
		if book := RunningBook(ctx.State); book.ConfigID != "ng_wd_001" {
			t.Errorf("CurNeiGong=%q 应回退首本, got %s", cur, book.ConfigID)
		}
	}
}

func TestEffectiveFiveIsModelTotal(t *testing.T) {
	ctx := runningNeiGongContext(t)
	book := RunningBook(ctx.State)
	state := ctx.State
	str, sta, dex, ing, spi := EffectiveFive(state, book)
	if str != int32(state.Str+book.StrAdd) || sta != int32(state.Sta+book.StaAdd) ||
		dex != int32(state.Dex+book.DexAdd) || ing != int32(state.Ing+book.IngAdd) || spi != int32(state.Spi+book.SpiAdd) {
		t.Fatalf("白板 + 运行书 = %d/%d/%d/%d/%d", str, sta, dex, ing, spi)
	}
	b := FiveDim(state, book)
	total := b.Total()
	if str != total.Int32(fivedim.Str) || sta != total.Int32(fivedim.Sta) || dex != total.Int32(fivedim.Dex) ||
		ing != total.Int32(fivedim.Ing) || spi != total.Int32(fivedim.Spi) {
		t.Fatalf("EffectiveFive 与模型总量不一致: %v", total)
	}
	// 分量：基础位是白板、内功是运行书（不是首本）、装备占位 0、经脉 0。
	base, neigong := b.Of(fivedim.Base), b.Of(fivedim.NeiGong)
	if base.Int32(fivedim.Str) != int32(state.Str) || base.Int32(fivedim.Sta) != int32(state.Sta) {
		t.Errorf("基础数值分量 = %v", base)
	}
	if neigong.Int32(fivedim.Str) != 55 || neigong.Int32(fivedim.Ing) != 97 || neigong.Int32(fivedim.Dex) != 70 ||
		neigong.Int32(fivedim.Spi) != 67 || neigong.Int32(fivedim.Sta) != 57 {
		t.Errorf("内功分量 = %v, want 运行书 ng_yh_001 的 臂55/息97/身70/罡67/体57", neigong)
	}
	if b.Of(fivedim.Equip) != (fivedim.Values{}) || b.Of(fivedim.JingMai) != (fivedim.Values{}) {
		t.Errorf("装备占位与未激活经脉应为 0: %+v", b)
	}
	// 加成位 = 内功分量（官服 0x10 推给玩家的那五个 Add 位的取值）。
	if add := b.Add(); add != neigong {
		t.Errorf("加成位 = %v, want %v", add, neigong)
	}
}

// TestFiveDimTwoSlotsAcrossLoginFrames 登录各帧的五维两位（裁决 Q9，官服口径：
// 16 份抓包 0x0D 发 Str=3、0x10 只推 StrAdd）：0x0D 物化与基础属性批只发基础位
//（白板），人物数据批与战斗面板单帧族只发加成位（内功 + 装备 + 已激活经脉）；
// 两位之和＝EffectiveFive。战斗面板单帧族与 215 换书、书升级重推共用。
func TestFiveDimTwoSlotsAcrossLoginFrames(t *testing.T) {
	ctx := runningNeiGongContext(t)
	state := ctx.State
	total := fiveOf(FiveDim(state, RunningBook(state)).Total())
	baseVals := fiveOf(FiveDim(state, RunningBook(state)).Of(fivedim.Base))
	wantAdd := [5]int32{}
	for d := range total {
		wantAdd[d] = total[d] - baseVals[d]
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
		t.Fatalf("基础属性批: %d 帧, err=%v", len(base), err)
	}
	appearanceSet, vitalSet, baseSet := decodeAppearanceProps(t, appearance), vitalProps(t, vital), vitalProps(t, base[0])

	// 基础位：0x0D 与基础属性批＝白板；这两帧不带加成位。
	for name, props := range map[string]map[string]string{"0x0D": appearanceSet, "基础属性批": baseSet} {
		for d := range fiveNames {
			if got := fiveAt(t, props, d, false); got != baseVals[d] {
				t.Errorf("%s %s = %d, want 基础位 %d", name, fiveNames[d], got, baseVals[d])
			}
			if _, ok := props[fiveAddNames[d]]; ok {
				t.Errorf("%s 不该带加成位 %s（加成位只由 0x10 推）", name, fiveAddNames[d])
			}
		}
	}
	// 加成位：人物数据批＝总量 − 白板；不再用 X 位发总量（客户端两位相加会双计）。
	for d := range fiveNames {
		if got := fiveAt(t, vitalSet, d, true); got != wantAdd[d] {
			t.Errorf("人物数据批 %s = %d, want %d", fiveAddNames[d], got, wantAdd[d])
		}
		if _, ok := vitalSet[fiveNames[d]]; ok {
			t.Errorf("人物数据批不该带五维 X 位 %s: %q", fiveNames[d], vitalSet[fiveNames[d]])
		}
	}
	// 战斗面板单帧族：每帧一个属性，五维只有加成位。
	combat, err := CombatAttributeFrames(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int32{}
	for _, frame := range combat {
		name, value := decodePlayerPropNameValue(t, frame)
		n, err := strconv.Atoi(value)
		if err != nil {
			t.Fatalf("%s = %q", name, value)
		}
		got[name] = int32(n)
	}
	for d := range fiveNames {
		if _, ok := got[fiveNames[d]]; ok {
			t.Errorf("战斗面板单帧族不该推五维 X 位 %s（基础位在 0x0D）: %d", fiveNames[d], got[fiveNames[d]])
		}
		if got[fiveAddNames[d]] != wantAdd[d] {
			t.Errorf("战斗面板单帧 %s = %d, want %d", fiveAddNames[d], got[fiveAddNames[d]], wantAdd[d])
		}
	}
	// 取值面自洽：两位之和＝总量。
	astr, asta, adex, aing, aspi := AddFive(state, RunningBook(state))
	bstr, bsta, bdex, bing, bspi := BaseFive(state, RunningBook(state))
	wstr, wsta, wdex, wing, wspi := EffectiveFive(state, RunningBook(state))
	if astr+bstr != wstr || asta+bsta != wsta || adex+bdex != wdex || aing+bing != wing || aspi+bspi != wspi {
		t.Errorf("两位之和 ≠ 总量: add %d/%d/%d/%d/%d + base %d/%d/%d/%d/%d, total %d/%d/%d/%d/%d",
			astr, asta, adex, aing, aspi, bstr, bsta, bdex, bing, bspi, wstr, wsta, wdex, wing, wspi)
	}
}

// TestBasePropertyFramesCarriesBaseSlots 回归锚：基础属性批在人物数据批之后
// 到达，只带五维基础位（与 0x0D 同值）、不带加成位。旧版本批发纯白板 X 位、
// 人物数据批却把总量放在 X 位，后到的白板把五维盖回去；现在总量＝两位之和，
// 加成位不经过 X 位，本批后到无害。
func TestBasePropertyFramesCarriesBaseSlots(t *testing.T) {
	ctx := runningNeiGongContext(t)
	frames, err := BasePropertyFrames(ctx)
	if err != nil || len(frames) != 1 {
		t.Fatalf("基础属性批: %d 帧, err=%v", len(frames), err)
	}
	props := vitalProps(t, frames[0])
	white := [5]int32{int32(ctx.State.Str), int32(ctx.State.Sta), int32(ctx.State.Dex), int32(ctx.State.Ing), int32(ctx.State.Spi)}
	for d := range fiveNames {
		if got := fiveAt(t, props, d, false); got != white[d] {
			t.Errorf("基础属性批 %s = %d, want 白板 %d", fiveNames[d], got, white[d])
		}
		if _, ok := props[fiveAddNames[d]]; ok {
			t.Errorf("基础属性批不该带加成位 %s: %q", fiveAddNames[d], props[fiveAddNames[d]])
		}
	}
	// 没有内功：加成位 0，两位之和仍是白板。
	ctx.State.NeiGong, ctx.State.CurNeiGong = nil, ""
	frames, err = BasePropertyFrames(ctx)
	if err != nil {
		t.Fatal(err)
	}
	props = vitalProps(t, frames[0])
	astr, asta, adex, aing, aspi := AddFive(ctx.State, RunningBook(ctx.State))
	wstr, wsta, wdex, wing, wspi := EffectiveFive(ctx.State, RunningBook(ctx.State))
	str, sta, dex, ing, spi := fiveRow(t, props)
	if astr != 0 || asta != 0 || adex != 0 || aing != 0 || aspi != 0 {
		t.Errorf("无内功加成位应为 0: %d/%d/%d/%d/%d", astr, asta, adex, aing, aspi)
	}
	if str != wstr || str != int32(ctx.State.Str) || sta != wsta || dex != wdex || ing != wing || spi != wspi {
		t.Errorf("无内功基础属性批五维基础位 = %d/%d/%d/%d/%d, want 白板 %d/%d/%d/%d/%d",
			str, sta, dex, ing, spi, wstr, wsta, wdex, wing, wspi)
	}
}

// TestFiveDimActivatedMeridian 激活的经脉进五维加成位（人物数据批 / 战斗面板
// 单帧族的 StrAdd 等），只开通不计入；基础位（0x0D）不随经脉变。
func TestFiveDimActivatedMeridian(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"share/modifypack/proppack.ini":           "[60001]\nr=,StrAdd,10,0\nr=,DexAdd,14,0\nr=,MaxHPAdd,56,0\n",
		"share/skill/jingmai/jingmai_varprop.ini": "[142001]\nLevel=1\n@PropModifyPackRec=60001\n",
	}
	for name, body := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	catalog, err := fivedim.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	prev := fivedim.Default()
	t.Cleanup(func() { fivedim.SetDefault(prev) })
	fivedim.SetDefault(catalog)

	ctx := testContext(t)
	ctx.State.JingMai = []rolestate.Meridian{{ConfigID: "jm_yangqiao_wei", StaticData: 42, VarPropNo: 142001, Level: 1}}
	book := RunningBook(ctx.State)
	before := FiveDim(ctx.State, book).Total()
	// 加成位（人物数据批的 StrAdd 等）：只开通未激活，不含经脉。
	baseVals := FiveDim(ctx.State, book).Of(fivedim.Base)
	vital, err := PlayerVitalBatchFrame(ctx)
	if err != nil {
		t.Fatal(err)
	}
	props := vitalProps(t, vital)
	if got, want := fiveAt(t, props, 0, true), before.Int32(fivedim.Str)-baseVals.Int32(fivedim.Str); got != want {
		t.Fatalf("只开通未激活，加成位不该含经脉: StrAdd = %d, want %d", got, want)
	}
	if got, want := fiveAt(t, props, 2, true), before.Int32(fivedim.Dex)-baseVals.Int32(fivedim.Dex); got != want {
		t.Fatalf("只开通未激活，加成位不该含经脉: DexAdd = %d, want %d", got, want)
	}

	ctx.State.JingMaiState.Active = []string{"jm_yangqiao_wei"}
	after := FiveDim(ctx.State, book).Total()
	if after[fivedim.Str] != before[fivedim.Str]+10 || after[fivedim.Dex] != before[fivedim.Dex]+14 {
		t.Fatalf("激活后五维 = %v, want 在 %v 上加臂 10 / 身 14", after, before)
	}
	if after[fivedim.Ing] != before[fivedim.Ing] || after[fivedim.Spi] != before[fivedim.Spi] || after[fivedim.Sta] != before[fivedim.Sta] {
		t.Errorf("激活后其余三维不该变: %v → %v", before, after)
	}
	// 激活后加成位跟着变；基础位（0x0D）不动。
	vital, err = PlayerVitalBatchFrame(ctx)
	if err != nil {
		t.Fatal(err)
	}
	props = vitalProps(t, vital)
	if got, want := fiveAt(t, props, 0, true), after.Int32(fivedim.Str)-baseVals.Int32(fivedim.Str); got != want {
		t.Errorf("人物数据批未跟激活的经脉: StrAdd = %d, want %d", got, want)
	}
	if got, want := fiveAt(t, props, 2, true), after.Int32(fivedim.Dex)-baseVals.Int32(fivedim.Dex); got != want {
		t.Errorf("人物数据批未跟激活的经脉: DexAdd = %d, want %d", got, want)
	}
	appearance, err := AppearanceFrame(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := fiveAt(t, decodeAppearanceProps(t, appearance), 0, false); got != baseVals.Int32(fivedim.Str) {
		t.Errorf("激活经脉不该动 0x0D 的基础位: Str = %d, want %d", got, baseVals.Int32(fivedim.Str))
	}
}

// TestFiveDimOfficialZuoWangGongAnchor 官服锚点：白板 3 ＋ 坐忘功（档行直写）
// → 五维总量，与官服帧逐值相等。
//
//	跳过引导-男 t=80.248 #2452–#2462、完整引导-女 t=557.078：1 级（2/3/2/2/2）
//	  → 五维 臂5/体6/身5/息5/罡5，MeleePower=5、VaDef=3（round(0.5×6)）、
//	    MaxHP 位 122（= 70＋2·5＋7·6）、MaxMP 位 65（= 40＋4·5＋5）；书包
//	    MaxHPAdd 40 / MaxMPAdd 10 → 总上限 162 / 75。
//	完整引导-女 t=893.937：2 级（3/4/2/3/2）→ 臂6/体7/身5/息6/罡5，
//	  MeleePower=6、MaxHP 位 131。
func TestFiveDimOfficialZuoWangGongAnchor(t *testing.T) {
	ctx := testContext(t)
	ctx.State.NeiGong = []rolestate.NeiGongBook{{ConfigID: "ng_jh_001", StaticData: 1, ItemType: 1002,
		Level: 1, MaxLevel: 36, StrAdd: 2, StaAdd: 3, DexAdd: 2, IngAdd: 2, SpiAdd: 2, MaxHPAdd: 40, MaxMPAdd: 10}}
	ctx.State.CurNeiGong = "ng_jh_001"
	if ctx.State.HP != 70 || ctx.State.MP != 40 || ctx.State.Str != 3 || ctx.State.Sta != 3 {
		t.Fatalf("白板应为 HP70/MP40/五维 3（RoleBaseProp）: %+v", ctx.State)
	}
	// check 断言五维总量（臂/体/身/息/罡），并返回官服 X 位口径的上限
	//（白板 + 五维推导，不含书包分量）。
	check := func(want [5]int32) (xHP, xMP int32) {
		t.Helper()
		str, sta, dex, ing, spi := EffectiveFive(ctx.State, RunningBook(ctx.State))
		if got := [5]int32{str, sta, dex, ing, spi}; got != want {
			t.Errorf("五维 = 臂%d/体%d/身%d/息%d/罡%d, want %v（同序）", str, sta, dex, ing, spi, want)
		}
		xHP, xMP = int32(ctx.State.HP)+2*str+7*sta, int32(ctx.State.MP)+4*ing+spi
		book := ctx.State.NeiGong[0]
		if hp, mp := DerivedMaxHP(ctx.State, book), DerivedMaxMP(ctx.State, book); hp != xHP+int32(book.MaxHPAdd) || mp != xMP+int32(book.MaxMPAdd) {
			t.Errorf("总上限 HP/MP = %d/%d, want %d/%d", hp, mp, xHP+int32(book.MaxHPAdd), xMP+int32(book.MaxMPAdd))
		}
		return xHP, xMP
	}
	xHP, xMP := check([5]int32{5, 6, 5, 5, 5})
	if xHP != 122 || xMP != 65 {
		t.Errorf("X 位上限 HP/MP = %d/%d, want 122/65", xHP, xMP)
	}
	book := &ctx.State.NeiGong[0]
	book.Level, book.StrAdd, book.StaAdd, book.IngAdd = 2, 3, 4, 3
	if xHP, xMP = check([5]int32{6, 7, 5, 6, 5}); xHP != 131 || xMP != 69 {
		t.Errorf("2 级 X 位上限 HP/MP = %d/%d, want 131/69", xHP, xMP)
	}
}

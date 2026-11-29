package entergen

// panel_container_test.go 面板取值面改走属性容器（internal/attrspace）后的
// 对照：旧的手写算法（HEAD 3e819bf 的 Panel.X / Panel.Add，原样留作对照实现）
// 与容器快照在多种角色状态下逐名相等。容器或来源划分有改动时这里先红。

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/attrdef"
	"github.com/lizhanyin/9yin-server-go/internal/fivedim"
	"github.com/lizhanyin/9yin-server-go/internal/jingmai"
	"github.com/lizhanyin/9yin-server-go/internal/jingmaidata"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// legacyX 旧算法的 X 位：白板＋五维推导（推导分量四舍五入）＋装备直写。五维
// 自己的 X 位旧 Panel 没有定义（下发另走 BaseFive），这里对齐 BaseFive。
func legacyX(state rolestate.RoleState, book rolestate.NeiGongBook, name string) int32 {
	fd := FiveDim(state, book)
	five := fd.Total()
	for _, dim := range []fivedim.Dim{fivedim.Str, fivedim.Ing, fivedim.Dex, fivedim.Spi, fivedim.Sta} {
		if name == dim.String() {
			return fd.Of(fivedim.Base).Int32(dim)
		}
	}
	switch name {
	case "MaxHP":
		return legacyDerived(name, int32(state.HP), five)
	case "MaxMP":
		return legacyDerived(name, int32(state.MP), five)
	case "PhyDef":
		return EquipPhyDef(&state)
	case "MaxParry":
		return int32(state.Parry)
	}
	return legacyDerived(name, 0, five)
}

func legacyDerived(name string, white int32, five fivedim.Values) int32 {
	d, ok := attrdef.DerivationOf(name)
	if !ok {
		return white
	}
	v := attrdef.Five{Str: five[fivedim.Str], Ing: five[fivedim.Ing], Dex: five[fivedim.Dex], Spi: five[fivedim.Spi], Sta: five[fivedim.Sta]}
	return white + int32(math.Round(d.Eval(v)-d.Const))
}

// legacyAdd 旧算法的加成位：五维＝内功＋装备＋经脉总量；资源四件＝书＋经脉；
// 其余＝经脉。
func legacyAdd(state rolestate.RoleState, book rolestate.NeiGongBook, name string) int32 {
	fd := FiveDim(state, book)
	bonus := jingmai.BonusOf(&state)
	meridian := func(n string) int32 { return int32(math.Round(bonus.Get(n))) }
	switch name {
	case "StrAdd":
		return fd.Add().Int32(fivedim.Str)
	case "StaAdd":
		return fd.Add().Int32(fivedim.Sta)
	case "DexAdd":
		return fd.Add().Int32(fivedim.Dex)
	case "IngAdd":
		return fd.Add().Int32(fivedim.Ing)
	case "SpiAdd":
		return fd.Add().Int32(fivedim.Spi)
	}
	adds := bookResourceAdds(book)
	switch name {
	case "MaxHPAdd":
		return adds.MaxHPAdd + meridian(name)
	case "MaxMPAdd":
		return adds.MaxMPAdd + meridian(name)
	case "MaxParryAdd":
		return adds.MaxParryAdd + meridian(name)
	case "MinMagicDefAdd":
		return adds.MinMagicDefAdd + meridian(name)
	}
	return meridian(name)
}

// TestPanelMatchesLegacyAlgorithm 容器快照与旧手写算法逐名一致。
func TestPanelMatchesLegacyAlgorithm(t *testing.T) {
	t.Cleanup(func() { SetNeiGongResources(nil) })
	sys := withJingMaiSystem(t)
	opened := jmOpenState(sys)

	plain := testContext(t)
	states := []struct {
		name  string
		state rolestate.RoleState
	}{
		{"纯新号", plain.State},
		{"运行 1 级坐忘功", withBook(t, zuoWangGong).State},
		{"坐忘功＋只开通未激活", func() rolestate.RoleState {
			s := withBook(t, zuoWangGong).State
			s.JingMai = opened.JingMai
			return s
		}()},
		{"坐忘功＋激活 jm_a", func() rolestate.RoleState {
			s := withBook(t, zuoWangGong).State
			s.JingMai = opened.JingMai
			s.JingMaiState.Active = []string{"jm_a"}
			return s
		}()},
		{"坐忘功＋全激活＋白板改过", func() rolestate.RoleState {
			s := withBook(t, zuoWangGong).State
			s.JingMai = opened.JingMai
			s.JingMaiState.Active = []string{"jm_a", "jm_b"}
			s.Str, s.Sta, s.Dex, s.Ing, s.Spi, s.HP, s.MP, s.Parry = 10, 20, 30, 40, 50, 300, 200, 150
			return s
		}()},
	}
	// 登记按层现算的资源取值面（6 级坐忘功：气血 130 / 内力 20 / 招架 30 / 内防 4）。
	SetNeiGongResources(func(b rolestate.NeiGongBook) (ResourceAdds, bool) {
		if b.ConfigID != "ng_jh_001" || b.Level != 6 {
			return ResourceAdds{}, false
		}
		return ResourceAdds{MaxHPAdd: 130, MaxMPAdd: 20, MaxParryAdd: 30, MinMagicDefAdd: 4}, true
	})
	six := withBook(t, zuoWangGong).State
	six.NeiGong[0].Level = 6
	states = append(states, struct {
		name  string
		state rolestate.RoleState
	}{"6 级坐忘功（资源按层现算）", six})

	names := append([]string{}, derivedNames...)
	names = append(names, fixedAddNames...)
	names = append(names, "Str", "Sta", "Dex", "Ing", "Spi", "PhyDef", "MaxParry", "PhyParryDamRes", "RunSpeedAdd", "StiDefAdd")
	for _, st := range states {
		t.Run(st.name, func(t *testing.T) {
			book := RunningBook(st.state)
			panel := PanelOf(st.state, book)
			// 经脉加成到的全部属性也在对照范围内。
			for _, name := range jingmai.BonusOf(&st.state).Names() {
				if !containsName(names, name) {
					names = append(names, name)
				}
			}
			for _, name := range names {
				if isAddSlotName(name) {
					// 位名：两种传法给同一个值。
					x := strings.TrimSuffix(name, "Add")
					if got, want := panel.Add(name), legacyAdd(st.state, book, name); got != want {
						t.Errorf("Add %s = %d, 旧算法 %d", name, got, want)
					}
					if panel.Add(x) != panel.Add(name) {
						t.Errorf("Add(%s) = %d 与 Add(%s) = %d 不一致", x, panel.Add(x), name, panel.Add(name))
					}
					continue
				}
				addName := name + "Add"
				if _, ok := attrdef.Default().ByName(addName); !ok {
					continue
				}
				if got, want := panel.X(name), legacyX(st.state, book, name); got != want {
					t.Errorf("X %s = %d, 旧算法 %d", name, got, want)
				}
				if got, want := panel.Add(name), legacyAdd(st.state, book, addName); got != want {
					t.Errorf("Add %s = %d, 旧算法 %d", name, got, want)
				}
				if got, want := panel.Total(name), legacyX(st.state, book, name)+legacyAdd(st.state, book, addName); got != want {
					t.Errorf("Total %s = %d, 旧算法 %d", name, got, want)
				}
			}
			// 快照五维总量＝EffectiveFive（五维模型的总量）；来源就是三类。
			estr, esta, edex, eing, espi := EffectiveFive(st.state, book)
			if five := panel.Snapshot().Five(); five.Str != float64(estr) || five.Sta != float64(esta) ||
				five.Dex != float64(edex) || five.Ing != float64(eing) || five.Spi != float64(espi) {
				t.Errorf("快照五维 = %+v, want %d/%d/%d/%d/%d", five, estr, esta, edex, eing, espi)
			}
			if ids := panel.Snapshot().Sources(); len(ids) != 3 {
				t.Errorf("来源 = %v, want 内功 / 装备 / 经脉三类", ids)
			}
		})
	}
}

// deltaText 变化位序列的文本（名=值）。
func deltaText(values []PanelChange) string {
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = v.Name + "=" + strconv.FormatFloat(v.Value, 'g', -1, 64)
	}
	return strings.Join(parts, " | ")
}

// TestPanelDeltaOfficialTimeline 官服「完整引导-女」的运行内功时间线（取证文档
// §7.2）：登录 MaxHP=97 → 运行 1 级坐忘功推 MaxHPAdd=40、StrAdd=2、IngAdd=2、
// MaxHP=122 等变化的位 → 激活足太阳经筋推 MaxHPAdd 40→121、MaxMPAdd 10→29、
// StiDefAdd 13、PhyHitAdd 4、MagicHitAdd 4、VaDefAdd 7（proppack[58001]）。官服
// 同拍的 MaxSP=80 与 CurNeiGong 不归面板快照（MaxSP 专帧 / 资源批各走各的）；
// 没变的位（MinMagicDef）不出。
func TestPanelDeltaOfficialTimeline(t *testing.T) {
	ctx := testContext(t) // 白板五维 3、HP 70、MP 40
	fresh := PanelOf(ctx.State, RunningBook(ctx.State)).Snapshot()
	if x := fresh.X("MaxHP"); x != 97 {
		t.Fatalf("纯新号 MaxHP = %g, want 97", x)
	}
	ctx.State.NeiGong = []rolestate.NeiGongBook{{ConfigID: "ng_jh_001", StaticData: 1, ItemType: 1002, Level: 1, MaxLevel: 36,
		StrAdd: 2, StaAdd: 3, DexAdd: 2, IngAdd: 2, SpiAdd: 2, MaxHPAdd: 40, MaxMPAdd: 10}}
	ctx.State.CurNeiGong = "ng_jh_001"
	running := PanelOf(ctx.State, RunningBook(ctx.State)).Snapshot()
	adds, derived := PanelDelta(fresh, running)
	if got := deltaText(adds); got != "StrAdd=2 | StaAdd=3 | DexAdd=2 | IngAdd=2 | SpiAdd=2 | MaxHPAdd=40 | MaxMPAdd=10" {
		t.Errorf("运行坐忘功的加成位段 = %s", got)
	}
	// 五维 3 → 5（体魄 3 → 6）：威力 / 命中 / 闪避 / 暴击值都 3 → 5，VaDef 2 → 3；
	// MinMagicDef round(0.2×5) = 1 没变，不出。
	if got := deltaText(derived); got != "MaxHP=122 | MaxMP=65 | MeleePower=5 | ShotPower=5 | MagicPower=5 | PhyHit=5 | "+
		"MagicHit=5 | Dodge=5 | PhyVa=5 | MagicVa=5 | VaDef=3" {
		t.Errorf("运行坐忘功的推导位段 = %s", got)
	}

	// 激活足太阳经筋（真实 share 树；探不到经脉表则只验证到上一步）。
	root := strings.TrimSpace(os.Getenv("NINEYIN_DATA_ROOT"))
	if root == "" {
		root = filepath.Join("..", "..", "testdata")
	}
	if _, err := res.Stat(filepath.Join(root, "share", "skill", "jingmai", "jingmai_varprop.ini")); err != nil {
		t.Skipf("数据根没有经脉档表（%v）；激活经脉一段未验证", err)
	}
	cat, err := jingmaidata.Load(root)
	if err != nil {
		t.Fatalf("装载经脉目录: %v", err)
	}
	oldSrc, oldCat, oldSys := fivedim.Meridian(), fivedim.Default(), jingmai.Default()
	sys := jingmai.New(cat)
	sys.Rand = func(n int64) int64 { return 0 }
	jingmai.SetDefault(sys)
	fivedim.SetMeridian(sys)
	t.Cleanup(func() {
		jingmai.SetDefault(oldSys)
		fivedim.SetMeridian(oldSrc)
		fivedim.SetDefault(oldCat)
	})
	if _, err := sys.Open(&ctx.State, "jm_zutaiyang_jin"); err != nil {
		t.Fatalf("开通足太阳经筋: %v", err)
	}
	if err := sys.Activate(&ctx.State, "jm_zutaiyang_jin"); err != nil {
		t.Fatalf("激活足太阳经筋: %v", err)
	}
	opened := PanelOf(ctx.State, RunningBook(ctx.State)).Snapshot()
	adds, derived = PanelDelta(running, opened)
	if got := deltaText(adds); got != "PhyHitAdd=4 | MagicHitAdd=4 | VaDefAdd=7 | MaxHPAdd=121 | MaxMPAdd=29 | StiDefAdd=13" {
		t.Errorf("激活足太阳经筋的加成位段 = %s", got)
	}
	if len(derived) != 0 {
		t.Errorf("足太阳经筋不改五维，推导位段应为空: %s", deltaText(derived))
	}
}

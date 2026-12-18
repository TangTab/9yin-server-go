package entergen

// panel_buff_test.go 身上 buff 的两层属性包进面板（设计书 §4.3）：真实 share 树上的
// 锚点出自 2026-11-30 审计（tmp/attraudit/m3_dump.py）。取值面由宿主登记
// （SetBuffPacks），这里用 buffdata 目录直接登记。

import (
	"math"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/attrspace"
	"github.com/lizhanyin/9yin-server-go/internal/buffdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// newRealBuffHost 内功宿主 + buff 目录（buff 属性包取面已登记）。
func newRealBuffHost(t *testing.T) *realNeiGongHost {
	t.Helper()
	h := newRealNeiGongHost(t)
	catalog, err := buffdata.Load(h.root)
	if err != nil {
		t.Skipf("数据根装不了 buff 目录: %v", err)
	}
	prev := buffPacks.Load()
	t.Cleanup(func() { buffPacks.Store(prev) })
	SetBuffPacks(func(buff rolestate.ActiveBuff) ([]string, []string, bool) {
		return catalog.Packs(buff.ConfigID, buff.Level)
	})
	return h
}

func buff(id string, level int) rolestate.ActiveBuff {
	return rolestate.ActiveBuff{ConfigID: id, Level: level}
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-4 }

func TestBuffPacksInPanel(t *testing.T) {
	h := newRealBuffHost(t)
	book := rolestate.NeiGongBook{ConfigID: "ng_jh_001"}
	base := PanelOf(h.buffState(), book)
	slot := func(t *testing.T, p Panel, name string, want float64) {
		t.Helper()
		if got := p.Snapshot().Slot(name); !near(got, want) {
			t.Errorf("%s = %g, want %g", name, got, want)
		}
	}
	for _, tc := range []struct {
		name  string
		buffs []rolestate.ActiveBuff
		check func(t *testing.T, p Panel)
	}{
		{"buf_test_01：两层同指包 8530（外防 +3000 / 内防 +145），只算一份（用户 2026-12-02 裁决）",
			[]rolestate.ActiveBuff{buff("buf_test_01", 1)},
			func(t *testing.T, p Panel) {
				if got := p.Add("PhyDef") - base.Add("PhyDef"); got != 3000 {
					t.Errorf("PhyDefAdd 增量 = %d, want 3000（两层同指不去重会成 6000）", got)
				}
				if got := p.Add("MinMagicDef") - base.Add("MinMagicDef"); got != 145 {
					t.Errorf("MinMagicDefAdd 增量 = %d, want 145", got)
				}
			}},
		{"buf_schoolwar_gblhz06 ＋ 07：不同 buff 同指包 3710（外防 +50），各算一份",
			[]rolestate.ActiveBuff{buff("buf_schoolwar_gblhz06", 1), buff("buf_schoolwar_gblhz07", 1)},
			func(t *testing.T, p Panel) {
				if got := p.Add("PhyDef") - base.Add("PhyDef"); got != 100 {
					t.Errorf("PhyDefAdd 增量 = %d, want 100（两个来源各 +50）", got)
				}
			}},
		{"buf_CS_bg_wch01_quan 1 级（格挡触发的后续 buff，包 16567 外功命中 +3）",
			[]rolestate.ActiveBuff{buff("buf_CS_bg_wch01_quan", 1)},
			func(t *testing.T, p Panel) { slot(t, p, "PhyHitProbAdd", 3) }},
		{"buf_CS_bg_wch01_quan 叠 3 层：属性包每层各算一份",
			[]rolestate.ActiveBuff{{ConfigID: "buf_CS_bg_wch01_quan", Level: 1, Stacks: 3}},
			func(t *testing.T, p Panel) { slot(t, p, "PhyHitProbAdd", 9) }},
		{"buf_weak 6 级：移速 -60%（mode 1 单写加成位，取 RunSpeed 的 −60%）",
			[]rolestate.ActiveBuff{buff("buf_weak", 6)},
			func(t *testing.T, p Panel) {
				slot(t, p, "RunSpeedAdd", runSpeed*-0.6)
				slot(t, p, "MountRunSpeedAdd", 0) // 没有 MountRunSpeed 白板，取不到基数
			}},
		{"buf_weak 1 级：移速 -10%",
			[]rolestate.ActiveBuff{buff("buf_weak", 1)},
			func(t *testing.T, p Panel) { slot(t, p, "RunSpeedAdd", runSpeed*-0.1) }},
		{"buf_qg_fast 1 级：跑路速度 +3（mode 0）",
			[]rolestate.ActiveBuff{buff("buf_qg_fast", 1)},
			func(t *testing.T, p Panel) { slot(t, p, "RunSpeedAdd", 3) }},
		{"buf_qg_fast ＋ buf_weak：直加与百分比同在一个加成位上——百分比的基数是两位的和",
			[]rolestate.ActiveBuff{buff("buf_qg_fast", 1), buff("buf_weak", 6)},
			func(t *testing.T, p Panel) { slot(t, p, "RunSpeedAdd", 3+(runSpeed+3)*-0.6) }},
		{"buf_qg_light 6 级：重力加速度 -3",
			[]rolestate.ActiveBuff{buff("buf_qg_light", 6)},
			func(t *testing.T, p Panel) { slot(t, p, "GravityAdd", -3) }},
		{"buf_Clone017_camp 1 级：臂力 +300 进加成位、总量与推导位",
			[]rolestate.ActiveBuff{buff("buf_Clone017_camp", 1)},
			func(t *testing.T, p Panel) {
				if got := p.Add("Str") - base.Add("Str"); got != 300 {
					t.Errorf("StrAdd 增量 = %d, want 300", got)
				}
				if five, want := p.Snapshot().Five(), base.Snapshot().Five(); five.Str != want.Str+300 {
					t.Errorf("臂力总量 = %g, want %g", five.Str, want.Str+300)
				}
				if p.X("MaxHP") != base.X("MaxHP")+600 { // MaxHP = … + 2·Str
					t.Errorf("MaxHP = %d, want %d", p.X("MaxHP"), base.X("MaxHP")+600)
				}
			}},
		{"buf_lock1：不能移动 / 无法格档（布尔槽是来源之和）",
			[]rolestate.ActiveBuff{buff("buf_lock1", 1)},
			func(t *testing.T, p Panel) {
				slot(t, p, "CantMove", 1)
				slot(t, p, "CantParry", 1)
			}},
		{"buf_lock1 ＋ buf_CantParry：CantParry 是来源计数（官服读到过 2）",
			[]rolestate.ActiveBuff{buff("buf_lock1", 1), buff("buf_CantParry", 20)},
			func(t *testing.T, p Panel) { slot(t, p, "CantParry", 2) }},
		{"BuffInParry：InParry=1、RunSpeedAdd -70%；带条件的那行延后（没有条件求值器）",
			[]rolestate.ActiveBuff{buff("BuffInParry", 1)},
			func(t *testing.T, p Panel) {
				slot(t, p, "InParry", 1)
				slot(t, p, "RunSpeedAdd", runSpeed*-0.7)
				slot(t, p, "ParryUpSpeedAdd", 0)
				if st := p.Snapshot().Stats(); st.Deferred != 1 {
					t.Errorf("Deferred = %d, want 1（ParryUpSpeedAdd,-100,1 带条件 20216）", st.Deferred)
				}
			}},
		{"目录里没有的 buff：不给属性",
			[]rolestate.ActiveBuff{buff("no_such_buff", 1)},
			func(t *testing.T, p Panel) {
				if got := p.Add("PhyDef") - base.Add("PhyDef"); got != 0 {
					t.Errorf("PhyDefAdd 增量 = %d, want 0", got)
				}
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := h.buffState()
			st.Buffs = tc.buffs
			tc.check(t, PanelOf(st, book))
		})
	}
	// 取值面撤销：身上的 buff 不给属性。
	prev := buffPacks.Load()
	SetBuffPacks(nil)
	st := h.buffState()
	st.Buffs = []rolestate.ActiveBuff{buff("buf_test_01", 1)}
	if got := PanelOf(st, book).Add("PhyDef"); got != base.Add("PhyDef") {
		t.Errorf("撤销取面后 PhyDefAdd = %d, want %d", got, base.Add("PhyDef"))
	}
	buffPacks.Store(prev)
}

// buffState 白板号运行坐忘功 1 级（没有 buff）。
func (h *realNeiGongHost) buffState() rolestate.RoleState {
	st, _ := h.state("ng_jh_001", 1)
	st.Buffs = nil
	return st
}

// TestBuffSourceMarked buff 来源贡献到的位记在快照里（下发面据此补位、diff 据此重推）。
func TestBuffSourceMarked(t *testing.T) {
	h := newRealBuffHost(t)
	st := h.buffState()
	st.Buffs = []rolestate.ActiveBuff{buff("buf_weak", 6)}
	sn := PanelOf(st, rolestate.NeiGongBook{}).Snapshot()
	id := attrspace.SourceID{Kind: attrspace.KindBuff, Key: "buf_weak"}
	if v, ok := sn.Part(id, "RunSpeedAdd"); !ok || v != 0 {
		t.Errorf("Part(buf_weak, RunSpeedAdd) = %g,%t，want 0,true（百分比行记 0 值分量）", v, ok)
	}
	if _, ok := sn.Part(id, "PhyDefAdd"); ok {
		t.Error("没贡献到的位不该留痕")
	}
}

// TestChangePropertyBooleanClamp 字节型标志位下发 0 / 1（来源求和可能大于 1、也可能
// 为负），整型计数位（CantParry）照发；f32 槽不取整。
func TestChangePropertyBooleanClamp(t *testing.T) {
	for _, tc := range []struct {
		name string
		v    float64
		want PropertyValue
	}{
		{"CantMove", 2, ByteValue(1)},
		{"CantMove", 1, ByteValue(1)},
		{"CantMove", -1, ByteValue(0)},
		{"CantMove", 0, ByteValue(0)},
		{"CantParry", 2, Int32Value(2)},
		{"RunSpeedAdd", -2.34, Float32Value(-2.34)},
	} {
		if got := ChangeProperty(tc.name, tc.v); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("ChangeProperty(%s, %g) = %+v, want %+v", tc.name, tc.v, got, tc.want)
		}
	}
}

// TestSpeedWhiteBoardMatchesAppearance 容器白板的速度族 X 位与 0x0D 物化帧的常量同值。
func TestSpeedWhiteBoardMatchesAppearance(t *testing.T) {
	ctx := testContext(t)
	seen := map[string]PropertyValue{}
	for _, prop := range appearanceProps(ctx) {
		seen[prop.Name] = prop.Value
	}
	panel := PanelOf(ctx.State, rolestate.NeiGongBook{})
	for _, item := range speedWhiteBoard {
		v, ok := seen[item.name]
		if !ok {
			t.Errorf("0x0D 里没有 %s", item.name)
			continue
		}
		if v.Float32 != item.value {
			t.Errorf("0x0D 的 %s = %g，白板 %g", item.name, v.Float32, item.value)
		}
		if got := panel.Snapshot().X(item.name); !near(got, float64(item.value)) {
			t.Errorf("面板 %s X 位 = %g, want %g", item.name, got, item.value)
		}
	}
}

// TestBuffSlotArchiveAndLoginFrames 身上 buff 的槽串进 0x0D / 人物数据批（槽 1/2 写死、
// 4 运行内功、其余按分到的槽），登录 m169 两值帧逐个带上。
func TestBuffSlotArchiveAndLoginFrames(t *testing.T) {
	ctx := testContext(t)
	ctx.State.NeiGong, ctx.State.CurNeiGong = nil, "" // 没有运行内功 buff：登录 m169 只有组标志＋身上的 buff
	ctx.State.Buffs = []rolestate.ActiveBuff{
		{ConfigID: "buf_weak", Level: 6, StaticData: 1298, Slot: 3},
		{ConfigID: "buf_qg_fast", Level: 1, StaticData: 217, Slot: 5},
	}
	ctx.BuffSlots = map[int]string{3: "522,1,1,6,0,0", 5: "D9,1,1,1,0,0"}
	want := map[int]string{3: "522,1,1,6,0,0", 5: "D9,1,1,1,0,0", 6: "", 24: ""}
	for _, build := range []struct {
		name  string
		props func(Context) []IndexedProperty
	}{{"0x0D", appearanceProps}, {"人物数据批", playerVitalBatchProps}} {
		seen := map[string]string{}
		for _, prop := range build.props(ctx) {
			if strings.HasPrefix(prop.Name, "BufferInfo") {
				seen[prop.Name] = prop.Value.Text
			}
		}
		for slot, text := range want {
			if got := seen["BufferInfo"+strconv.Itoa(slot)]; got != text {
				t.Errorf("%s BufferInfo%d = %q, want %q", build.name, slot, got, text)
			}
		}
		for slot := 1; slot <= 2; slot++ { // 写死串照旧
			if got := seen["BufferInfo"+strconv.Itoa(slot)]; got == "" {
				t.Errorf("%s BufferInfo%d 的写死串丢了", build.name, slot)
			}
		}
	}
	frames, err := LoginBuffFrames(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 1+len(ctx.State.Buffs) { // 组标志 + 身上的 buff
		t.Fatalf("登录 m169 = %d 帧, want %d", len(frames), 2+len(ctx.State.Buffs))
	}
}

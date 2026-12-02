package entergen

// panel_deliver_test.go 来源贡献的下发面（M2-c）：内功常驻 buff 层的位移速 / 暴击
// 伤害 / 伤害倍率进 0x0D 与人物数据批（按协议线型编码、只推官服 0x10 推过的属性），
// 运行时 diff 也推这些位。真实数据根；特色内功的锚点见 panel_neigong_test.go。

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/attrdef"
	"github.com/lizhanyin/9yin-server-go/internal/attrspace"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// runningContext 真实数据根上运行某书某层的进场上下文。
func runningContext(t *testing.T, h *realNeiGongHost, qname string, level int32) Context {
	t.Helper()
	st, book := h.state(qname, level)
	ctx := testContext(t)
	ctx.State = st
	_ = book
	return ctx
}

// TestBuffLayerSlotsInEntryFrames 明玉功 6 级（移速 +0.7）：0x0D 里写死的速度加成位
// 改按快照取值（f32 槽）；人物数据批补同一个位。六合经 6 级：暴击伤害 MagicVaDamageAdd
// （官服推过）进人物数据批，PhyVaDamageAdd（官服没推过）只入快照。
func TestBuffLayerSlotsInEntryFrames(t *testing.T) {
	h := newRealNeiGongHost(t)

	ctx := runningContext(t, h, "ng_jz_002", 6)
	appearance, err := AppearanceFrame(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := decodeAppearanceProps(t, appearance)["RunSpeedAdd"]; got != "0.7" {
		t.Errorf("0x0D RunSpeedAdd = %q, want 0.7（明玉功 6 级常驻 buff）", got)
	}
	vital, err := PlayerVitalBatchFrame(ctx)
	if err != nil {
		t.Fatal(err)
	}
	vp, counts := decodeVitalProps(t, vital)
	if got := vp["RunSpeedAdd"]; got != "0.7" {
		t.Errorf("人物数据批 RunSpeedAdd = %q, want 0.7", got)
	}
	if counts["RunSpeedAdd"] != 1 {
		t.Errorf("人物数据批 RunSpeedAdd 出现 %d 次，want 1", counts["RunSpeedAdd"])
	}
	// 常规内功号：没有来源贡献的速度位仍是 0（两帧都固定发这个位）。
	plain := runningContext(t, h, "ng_jh_001", 1)
	vp, counts = decodeVitalProps(t, vitalFrame(t, plain))
	if got := vp["RunSpeedAdd"]; got != "0" {
		t.Errorf("常规内功的人物数据批 RunSpeedAdd = %q, want 0", got)
	}
	if got := decodeAppearanceProps(t, appearanceFrame(t, plain))["RunSpeedAdd"]; got != "0" {
		t.Errorf("常规内功 0x0D RunSpeedAdd = %q, want 0", got)
	}

	// 六合经 6 级：暴击伤害 +20%。
	ctx = runningContext(t, h, "ng_tm_002", 6)
	vp, _ = decodeVitalProps(t, vitalFrame(t, ctx))
	if got := vp["MagicVaDamageAdd"]; got != "20" {
		t.Errorf("人物数据批 MagicVaDamageAdd = %q, want 20", got)
	}
	if _, ok := vp["PhyVaDamageAdd"]; ok {
		t.Errorf("PhyVaDamageAdd 官服没推过，不该下发（只入快照）: %q", vp["PhyVaDamageAdd"])
	}
	if got := PanelOf(ctx.State, RunningBook(ctx.State)).Snapshot().Slot("PhyVaDamageAdd"); got != 20 {
		t.Errorf("快照 PhyVaDamageAdd = %g, want 20", got)
	}
}

// TestRatioSlotsInEntryFrames 伤害倍率：万影镜天副本内功 buff_wyjts2_004 的常驻 buff
// 「伤害提升 20%」（五系 DamageMul 直加 0.2）叠在基值 1.0 上——快照 1.2，人物数据批
// 按协议表序补这五个 f32 位；「最大气血降低 20%」是 mode 1 成对写（MaxHP ＋ MaxHPAdd
// 各 −20%）：成对写只算一次（用户 2026-12-02 裁决）——黄字、绿字各 ×0.8，合计 −20%。
func TestRatioSlotsInEntryFrames(t *testing.T) {
	h := newRealNeiGongHost(t)
	if _, ok := h.cat.BookMetaOf("buff_wyjts2_004"); !ok {
		t.Skip("neigong.ini 没有万影镜天 buff_wyjts2_004（数据版本不同）")
	}
	book, _ := h.book("buff_wyjts2_004", 6)
	ctx := testContext(t).State
	ctx.NeiGong = []rolestate.NeiGongBook{book}
	ctx.CurNeiGong = book.ConfigID
	panel := PanelOf(ctx, RunningBook(ctx))
	for _, name := range []string{"PhyDamageMul", "StiDamageMul", "JujDamageMul", "NegDamageMul", "MasDamageMul"} {
		if got := panel.Snapshot().Slot(name); got != 1.2 {
			t.Errorf("%s = %g, want 1.2（基值 1.0 ＋ 0.2）", name, got)
		}
	}
	five := panel.Snapshot().Five()
	wantHP := float64(int32(70 + 2*five.Str + 7*five.Sta)) // 百分比之前的 X 位
	addFlat, _ := panel.Snapshot().Part(attrspace.SourceID{Kind: attrspace.KindNeiGong, Key: book.ConfigID}, "MaxHPAdd")
	if wantX, wantAdd := math.Round(wantHP*0.8), math.Round(addFlat*0.8); float64(panel.X("MaxHP")) != wantX || float64(panel.Add("MaxHP")) != wantAdd {
		t.Errorf("MaxHP X/Add 位 = %d/%d, want %g/%g（%g / %g 各 ×0.8）",
			panel.X("MaxHP"), panel.Add("MaxHP"), wantX, wantAdd, wantHP, addFlat)
	}
	vp, counts := decodeVitalProps(t, vitalFrame(t, Context{State: ctx}))
	for _, name := range []string{"PhyDamageMul", "StiDamageMul", "JujDamageMul", "NegDamageMul", "MasDamageMul"} {
		if got := vp[name]; got != "1.2" {
			t.Errorf("人物数据批 %s = %q, want 1.2", name, got)
		}
		if counts[name] != 1 {
			t.Errorf("人物数据批 %s 出现 %d 次，want 1", name, counts[name])
		}
	}
}

// TestPanelDeltaCoversBuffLayerSlots 运行时 diff 覆盖常驻 buff 层的位：换到明玉功时
// 推 RunSpeedAdd；换走时归 0 照推；官服没推过的位（PhyVaDamageAdd）不出帧。
func TestPanelDeltaCoversBuffLayerSlots(t *testing.T) {
	h := newRealNeiGongHost(t)
	plain := runningContext(t, h, "ng_jh_001", 1).State
	mingyu := runningContext(t, h, "ng_jz_002", 6).State
	liuhe := runningContext(t, h, "ng_tm_002", 6).State
	adds, _ := PanelDelta(PanelOf(plain, RunningBook(plain)).Snapshot(), PanelOf(mingyu, RunningBook(mingyu)).Snapshot())
	var names []string
	for _, c := range adds {
		names = append(names, c.Name+"="+strconv.FormatFloat(c.Value, 'g', -1, 64))
	}
	if !containsChange(adds, "RunSpeedAdd", 0.7) {
		t.Errorf("换到明玉功的变化位缺 RunSpeedAdd=0.7: %s", strings.Join(names, " | "))
	}
	adds, _ = PanelDelta(PanelOf(mingyu, RunningBook(mingyu)).Snapshot(), PanelOf(plain, RunningBook(plain)).Snapshot())
	if !containsChange(adds, "RunSpeedAdd", 0) {
		t.Errorf("换走明玉功应推 RunSpeedAdd=0（归零照推）")
	}
	adds, _ = PanelDelta(PanelOf(plain, RunningBook(plain)).Snapshot(), PanelOf(liuhe, RunningBook(liuhe)).Snapshot())
	if !containsChange(adds, "MagicVaDamageAdd", 20) {
		t.Errorf("换到六合经的变化位缺 MagicVaDamageAdd=20")
	}
	for _, c := range adds {
		if c.Name == "PhyVaDamageAdd" {
			t.Errorf("PhyVaDamageAdd 官服没推过，diff 不该推")
		}
		if !attrdef.Pushable(c.Name) {
			t.Errorf("diff 推了白名单外的位 %s", c.Name)
		}
	}
}

func containsChange(changes []PanelChange, name string, want float64) bool {
	for _, c := range changes {
		if c.Name == name {
			return c.Value == want
		}
	}
	return false
}

func round64(v float64) float64 {
	if v-float64(int64(v)) >= 0.5 {
		return float64(int64(v)) + 1
	}
	return float64(int64(v))
}

func vitalFrame(t *testing.T, ctx Context) []byte {
	t.Helper()
	frame, err := PlayerVitalBatchFrame(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return frame
}

func appearanceFrame(t *testing.T, ctx Context) []byte {
	t.Helper()
	frame, err := AppearanceFrame(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return frame
}

// TestPanelDeltaDetailReportsSkipped 变了但没推的位（PhyVaDamageAdd 未标 realtime）
// 出现在 skipped 里；推了的位不在其中；PanelDelta 的前两返回值与 Detail 一致。
func TestPanelDeltaDetailReportsSkipped(t *testing.T) {
	h := newRealNeiGongHost(t)
	plain := runningContext(t, h, "ng_jh_001", 1).State
	liuhe := runningContext(t, h, "ng_tm_002", 6).State
	prev, cur := PanelOf(plain, RunningBook(plain)).Snapshot(), PanelOf(liuhe, RunningBook(liuhe)).Snapshot()
	adds, derived, skipped := PanelDeltaDetail(prev, cur)
	if !containsChange(adds, "MagicVaDamageAdd", 20) {
		t.Fatalf("推的变化位缺 MagicVaDamageAdd=20")
	}
	if !containsString(skipped, "PhyVaDamageAdd") {
		t.Errorf("变了但没推的 PhyVaDamageAdd 应在 skipped 里: %v", skipped)
	}
	for _, c := range adds {
		if containsString(skipped, c.Name) {
			t.Errorf("推了的位 %s 不该在 skipped 里", c.Name)
		}
	}
	for _, name := range skipped {
		if attrdef.Pushable(name) {
			t.Errorf("skipped 里的 %s 是可推的", name)
		}
	}
	adds2, derived2 := PanelDelta(prev, cur)
	if len(adds2) != len(adds) || len(derived2) != len(derived) {
		t.Fatalf("PanelDelta 与 Detail 的前两返回值应一致")
	}
	for i := range adds {
		if adds[i] != adds2[i] {
			t.Fatalf("adds[%d] 不一致: %+v vs %+v", i, adds[i], adds2[i])
		}
	}
	if _, _, none := PanelDeltaDetail(prev, nil); none != nil {
		t.Fatal("cur 为 nil 应全空")
	}
}

func containsString(list []string, want string) bool {
	for _, name := range list {
		if name == want {
			return true
		}
	}
	return false
}

package fssoloworld

// panelview_test.go 宿主面板视图的双路对拍：旧的 wire 回读（编码 0x0D 与人物
// 数据批两帧、再按线型解码）与 entergen.NumericPanel（直接取两帧的属性表）
// 在多种角色状态下逐键相等。playerPanel 改读属性表（2026-11-29，设计书 M1）
// 之后这里继续守着：属性表里任何一项的线型与协议表不一致、或两帧对同名列
// 的取值规则变了，都会在这里红。

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// wirePanel 旧的 wire 回读实现（原 playerPanel 的函数体，留作对照）。
func wirePanel(ctx entergen.Context) map[string]float64 {
	panel := map[string]float64{}
	if frame, err := entergen.AppearanceFrame(ctx); err == nil {
		for name, value := range decodePropertyFrame(frame, 61) {
			panel[name] = value
		}
	}
	if frame, err := entergen.PlayerVitalBatchFrame(ctx); err == nil {
		for name, value := range decodePropertyFrame(frame, 10) {
			if _, dup := panel[name]; !dup {
				panel[name] = value
			}
		}
	}
	return panel
}

// assertSamePanel 两份面板逐键相等（键集合与数值）。
func assertSamePanel(t *testing.T, where string, got, want map[string]float64) {
	t.Helper()
	names := make([]string, 0, len(want))
	for name := range want {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		v, ok := got[name]
		if !ok {
			t.Errorf("%s：缺 %s（旧回读 %g）", where, name, want[name])
			continue
		}
		if math.Abs(v-want[name]) > 1e-9 || (math.IsNaN(v) != math.IsNaN(want[name])) {
			t.Errorf("%s：%s = %g, 旧回读 %g", where, name, v, want[name])
		}
	}
	for name := range got {
		if _, ok := want[name]; !ok {
			t.Errorf("%s：多出 %s=%g（旧回读没有这个键）", where, name, got[name])
		}
	}
}

// TestNumericPanelMatchesWire 属性表视图与 wire 回读逐键一致。
func TestNumericPanelMatchesWire(t *testing.T) {
	s, pl := newCustomTestServer(t)
	book := rolestate.NeiGongBook{ConfigID: "ng_jh_001", StaticData: 1, ItemType: 1002, Level: 1, MaxLevel: 36,
		StrAdd: 2, StaAdd: 3, DexAdd: 2, IngAdd: 2, SpiAdd: 2, MaxHPAdd: 40, MaxMPAdd: 10, BuffID: "buf_ng_jh_001_1", BuffLevel: 1}
	states := []struct {
		name   string
		mutate func(st *rolestate.RoleState)
	}{
		{name: "建号态", mutate: func(*rolestate.RoleState) {}},
		{name: "运行坐忘功", mutate: func(st *rolestate.RoleState) {
			st.NeiGong = []rolestate.NeiGongBook{book}
			st.CurNeiGong = book.ConfigID
		}},
		{name: "白板与持久血蓝改过", mutate: func(st *rolestate.RoleState) {
			st.Str, st.Sta, st.Dex, st.Ing, st.Spi = 12, 34, 56, 78, 90
			st.HP, st.MP, st.Parry = 500, 300, 150
			st.CurHP, st.CurMP, st.Money = 321, 123, 987654321
			st.NeiGong = []rolestate.NeiGongBook{book}
			st.CurNeiGong = book.ConfigID
		}},
	}
	for _, tc := range states {
		t.Run(tc.name, func(t *testing.T) {
			st := pl.roleState
			tc.mutate(&st)
			pl.roleState = st
			ctx := s.roleContext(pl)
			wire := wirePanel(ctx)
			if len(wire) < 100 {
				t.Fatalf("面板键数 = %d（偏少，对照实现可能截断了）", len(wire))
			}
			assertSamePanel(t, "NumericPanel", entergen.NumericPanel(ctx), wire)
		})
	}
}

// TestPlayerPanelReadsPropertyTable playerPanel 直接取属性表（不再编码再解码）：
// wire 回读里的每个键值都相同，另外多出快照里官服没推的位（M5：结算要读得到）；
// 缓存行为不变。
func TestPlayerPanelReadsPropertyTable(t *testing.T) {
	s, pl := newCustomTestServer(t)
	ctx := s.roleContext(pl)
	assertPanelCoversWire(t, "playerPanel", s.playerPanel(pl), wirePanel(ctx), ctx)
	cached := pl.panel
	if cached == nil {
		t.Fatal("playerPanel 应缓存到 pl.panel")
	}
	s.playerPanel(pl)
	if pl.panel == nil || len(pl.panel) == 0 {
		t.Fatal("缓存被意外清掉")
	}
	// 换书后作废：重建的面板跟着变。
	pl.roleState.NeiGong = []rolestate.NeiGongBook{{ConfigID: "ng_jh_001", StaticData: 1, ItemType: 1002, Level: 1, MaxLevel: 36,
		StrAdd: 2, StaAdd: 3, DexAdd: 2, IngAdd: 2, SpiAdd: 2, MaxHPAdd: 40, MaxMPAdd: 10}}
	pl.roleState.CurNeiGong = "ng_jh_001"
	pl.panel = nil
	ctx = s.roleContext(pl)
	assertPanelCoversWire(t, "换书后", s.playerPanel(pl), wirePanel(ctx), ctx)
}

// TestPanelSyncedBaseline 客户端认定面板的基线（paneldelta.go）：登录整推后建立，
// 此后没有变化就零帧；面板变了只推变化位、推完基线跟上；切图重入（玩家对象随
// 0x0C 重建、整推重发）后基线重置为当前这一份。没经过整推的会话客户端一无所
// 知，非 0 的位全推。
func TestPanelSyncedBaseline(t *testing.T) {
	s, pl := newCustomTestServer(t)
	if pl.panelSynced != nil {
		t.Fatal("未经整推不该有基线")
	}
	// 没经过整推：非 0 的位全推（推导位 12 个全非 0；空手武器区间 20 / 35 是白板基值也推；
	// 加成位、外防全 0 不推）。
	if frames := s.panelDeltaFrames(pl, false); len(frames) != 14 {
		t.Fatalf("未整推会话首次推送 = %d 帧, want 14（推导位 12 ＋ 武器区间 2）: %s", len(frames), strings.Join(jmText(t, frames), " | "))
	}
	// 登录整推：基线建立，且与进场帧同源（基线里的值＝NumericPanel 的值）。
	if !s.storeLoadEnter(0, storeEnterPayload(pl)) {
		t.Fatal("storeLoadEnter rejected")
	}
	if pl.panelSynced == nil {
		t.Fatal("整推后应建立基线")
	}
	panel := entergen.NumericPanel(s.roleContext(pl))
	for _, name := range []string{"MaxHP", "MaxMP", "MeleePower", "VaDef", "PhyDef", "Str"} {
		if got, want := pl.panelSynced.X(name), panel[name]; got != want {
			t.Errorf("基线 %s = %g, 进场帧 %g", name, got, want)
		}
	}
	if frames := s.panelDeltaFrames(pl, false); len(frames) != 0 {
		t.Fatalf("整推后没有变化却推了 %d 帧: %s", len(frames), strings.Join(jmText(t, frames), " | "))
	}
	// 运行坐忘功（面板变了）：只推变化的位（官服运行内功后推的那几位），基线跟上。
	pl.roleState.NeiGong = []rolestate.NeiGongBook{{ConfigID: "ng_jh_001", StaticData: 1, ItemType: 1002, Level: 1, MaxLevel: 36,
		StrAdd: 2, StaAdd: 3, DexAdd: 2, IngAdd: 2, SpiAdd: 2, MaxHPAdd: 40, MaxMPAdd: 10}}
	pl.roleState.CurNeiGong = "ng_jh_001"
	pl.panel = nil
	frames := s.panelDeltaFrames(pl, false)
	// 帧挂会话 ident（进场已按场景分配官服形态）。
	id := pl.wireIdent()
	pid := fmt.Sprintf("P[%d/%d]", id.objectID, id.ownerID)
	assertJM(t, frames[:7], pid+"{StrAdd=2} | "+pid+"{StaAdd=3} | "+pid+"{DexAdd=2} | "+pid+"{IngAdd=2} | "+pid+"{SpiAdd=2} | "+
		pid+"{MaxHPAdd=40} | "+pid+"{MaxMPAdd=10}")
	assertJM(t, frames[7:], pid+"{MaxHP=122} | "+pid+"{MaxMP=65} | "+pid+"{MeleePower=5} | "+pid+"{ShotPower=5} | "+
		pid+"{MagicPower=5} | "+pid+"{PhyHit=5} | "+pid+"{MagicHit=5} | "+pid+"{Dodge=5} | "+pid+"{PhyVa=5} | "+
		pid+"{MagicVa=5} | "+pid+"{VaDef=3}")
	if frames := s.panelDeltaFrames(pl, false); len(frames) != 0 {
		t.Fatalf("推完基线没跟上，又推了 %d 帧", len(frames))
	}
	// 切图重入：玩家对象重建、整推重发之后基线重置——随后仍是零帧。
	prevGap := sceneSwitchGap
	sceneSwitchGap = time.Millisecond
	t.Cleanup(func() { sceneSwitchGap = prevGap })
	dest, ok := resolveSceneDestination("born01")
	if !ok {
		t.Fatal("born01 解析失败")
	}
	captureFrames(t)
	if err := s.transferPlayer(pl, dest, "test"); err != nil {
		t.Fatalf("transfer: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for s.pendingSceneSwitch(pl) == nil && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if s.pendingSceneSwitch(pl) == nil {
		t.Fatal("awaitReady not armed after gap")
	}
	s.clientReady(pl)
	if pl.panelSynced == nil {
		t.Fatal("切图重入后基线应重置（不该是 nil）")
	}
	if frames := s.panelDeltaFrames(pl, false); len(frames) != 0 {
		t.Fatalf("切图重入后不该再推面板位，却推了 %d 帧: %s", len(frames), strings.Join(jmText(t, frames), " | "))
	}
}

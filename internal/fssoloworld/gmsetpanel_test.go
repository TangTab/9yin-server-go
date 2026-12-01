package fssoloworld

// gmsetpanel_test.go gm set 改到面板输入的项（五维 / 招架上限 / 血蓝白板）之后跟面板
// 帧：当前血蓝 → 相对基线变化的推导位；战斗侧面板缓存作废。2026-12-01 验证：此前只发
// 一帧该五维，推导位不重推、pl.panel 不作废——gm set str 300 之后伤害公式读的还是旧面板。

import (
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

func TestGmSetFiveDimFollowsPanel(t *testing.T) {
	s, pl, frames, gm := newGmDebugFixture(t)
	resetNeiGongCatalog()
	t.Cleanup(resetNeiGongCatalog)
	if !s.storeLoadEnter(0, storeEnterPayload(pl)) {
		t.Fatal("storeLoadEnter rejected")
	}
	book := func() rolestate.NeiGongBook { return derefBookOrZero(runningBookOf(&pl.roleState)) }
	before := entergen.PanelOf(pl.roleState, book()).Snapshot()
	oldMaxHP := before.X("MaxHP")
	if cached := s.playerPanel(pl); cached == nil {
		t.Fatal("战斗侧面板缓存应已建立")
	}

	*frames = nil
	if got := gm("set", "acct", "str", "300"); !strings.Contains(got, "sent (0x10)") {
		t.Fatalf("gm set 应答: %q", got)
	}
	props := sentProps(*frames)
	find := func(name string) (float64, bool) {
		for _, p := range props {
			if v, ok := p[name]; ok {
				return v, true
			}
		}
		return 0, false
	}
	// 首帧仍是该项自己的 0x10（Str=300）。
	if len(props) == 0 || props[0]["Str"] != 300 {
		t.Fatalf("首帧应发 Str=300, got %v", props)
	}
	// 随后是推导位：MaxHP / 外功强度随五维总量变（与换书、书升级同一套面板 diff）；
	// 不受臂力影响的推导位（PhyHit 跟身法 / 息系）没变就不推。
	after := entergen.PanelOf(pl.roleState, book()).Snapshot()
	if after.X("MaxHP") == oldMaxHP {
		t.Fatalf("臂力 300 应抬高 MaxHP（基线 %g）", oldMaxHP)
	}
	for _, name := range []string{"MaxHP", "MeleePower"} {
		if v, ok := find(name); !ok || v != after.X(name) {
			t.Errorf("gm set str 后没有推 %s=%g（发了 %v）", name, after.X(name), props)
		}
	}
	if v, ok := find("PhyHit"); ok && v != before.X("PhyHit") {
		t.Errorf("PhyHit 不随臂力变，不该重推成 %g（基线 %g）", v, before.X("PhyHit"))
	}
	if _, ok := find("HP"); !ok {
		t.Errorf("应跟当前血蓝帧（保留不回满、钳进新上限）, got %v", props)
	}
	// 战斗侧缓存已作废：重建后读新面板。
	if pl.panel != nil {
		t.Errorf("gm set 后战斗侧面板缓存应作废")
	}
	if got := s.playerPanel(pl); got["Str"] != 300 || got["MaxHP"] != after.X("MaxHP") {
		t.Errorf("重建后的战斗侧面板 Str=%g MaxHP=%g，要 300 / %g", got["Str"], got["MaxHP"], after.X("MaxHP"))
	}
	// 基线已跟上：此后没有残留的变化位。
	if extra := s.panelDeltaFrames(pl, false); len(extra) != 0 {
		t.Errorf("基线没跟上，又推出 %d 帧", len(extra))
	}

	// 货币不涉及面板：只有自己那一帧。
	*frames = nil
	gm("set", "acct", "money", "5")
	if props := sentProps(*frames); len(props) != 1 || props[0]["CapitalType1"] != 5 {
		t.Errorf("gm set money 应只出一帧 CapitalType1=5, got %v", props)
	}
}

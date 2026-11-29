package fssoloworld

// paneldelta_slots_test.go 常驻 buff 层的位在宿主侧的下发与消费（M2-c，真实数据
// 根）：运行明玉功的号，战斗侧面板视图（NumericPanel）读得到 RunSpeedAdd=0.7；换书
// 的 diff 推移速位，f32 槽按线型编码（不是 int32 截断）；官服没推过的位不出帧。

import (
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// runningBookOfLevel 真实内功目录里某书某层的运行书档。
func runningBookOfLevel(t *testing.T, s *Server, qname string, level int32) rolestate.NeiGongBook {
	t.Helper()
	catalog := s.neiGongCatalogOf()
	if catalog == nil {
		t.Skip("数据根没有内功目录")
	}
	meta, ok := catalog.BookMetaOf(qname)
	if !ok {
		t.Skipf("数据根的内功目录没有 %s", qname)
	}
	row, ok := catalog.VarPropRow(meta.StaticData, level)
	if !ok {
		t.Skipf("%s L%d 档行查不到", qname, level)
	}
	return rolestate.NeiGongBook{ConfigID: qname, StaticData: int(meta.StaticData), ItemType: 1002, Level: int(level),
		StrAdd: int(row.StrAdd), StaAdd: int(row.StaAdd), DexAdd: int(row.DexAdd), IngAdd: int(row.IngAdd), SpiAdd: int(row.SpiAdd),
		MaxHPAdd: int(row.MaxHPAdd), MaxMPAdd: int(row.MaxMPAdd), MaxParryAdd: int(row.MaxParryAdd), MinMagicDefAdd: int(row.MinMagicDefAdd),
		BuffID: row.BufferID, BuffLevel: int(row.BufferLevel)}
}

func TestPanelDeltaPushesBuffLayerSlots(t *testing.T) {
	s, pl := newCustomTestServer(t)
	resetNeiGongCatalog()
	t.Cleanup(resetNeiGongCatalog)
	if !s.storeLoadEnter(0, storeEnterPayload(pl)) {
		t.Fatal("storeLoadEnter rejected")
	}
	zuowang := runningBookOfLevel(t, s, "ng_jh_001", 1)
	mingyu := runningBookOfLevel(t, s, "ng_jz_002", 6)
	liuhe := runningBookOfLevel(t, s, "ng_tm_002", 6)

	run := func(book rolestate.NeiGongBook) {
		pl.roleState.NeiGong = []rolestate.NeiGongBook{book}
		pl.roleState.CurNeiGong = book.ConfigID
		pl.panel = nil
	}
	// 基线：坐忘功 1 级（常驻 buff 档不带属性包）。
	run(zuowang)
	s.markPanelSynced(pl)

	// 换到明玉功 6 级：diff 推 RunSpeedAdd=0.7（f32 槽）与资源四件 / 五维 / 推导位。
	run(mingyu)
	frames := s.panelDeltaFrames(pl, false)
	var speed []float64
	for _, frame := range frames {
		if props := decodePropertyFrame(frame, 10); len(props) == 1 {
			if v, ok := props["RunSpeedAdd"]; ok {
				speed = append(speed, v)
			}
		}
	}
	if len(speed) != 1 || !nearly(speed[0], 0.7) {
		t.Fatalf("换到明玉功应推一帧 RunSpeedAdd=0.7（f32）: %v（共 %d 帧）", speed, len(frames))
	}
	// 战斗侧面板视图读得到。
	if got := s.playerPanel(pl)["RunSpeedAdd"]; !nearly(got, 0.7) {
		t.Errorf("面板视图 RunSpeedAdd = %v, want 0.7", got)
	}
	// 再推一次零帧。
	if again := s.panelDeltaFrames(pl, false); len(again) != 0 {
		t.Fatalf("没有变化却推了 %d 帧", len(again))
	}

	// 换到六合经 6 级：RunSpeedAdd 归 0 照推；MagicVaDamageAdd=20 推、PhyVaDamageAdd
	//（官服没推过）不出帧。
	run(liuhe)
	frames = s.panelDeltaFrames(pl, false)
	seen := map[string]float64{}
	for _, frame := range frames {
		if props := decodePropertyFrame(frame, 10); len(props) == 1 {
			for name, v := range props {
				seen[name] = v
			}
		}
	}
	if v, ok := seen["RunSpeedAdd"]; !ok || v != 0 {
		t.Errorf("换走明玉功应推 RunSpeedAdd=0: %v,%t", v, ok)
	}
	if v, ok := seen["MagicVaDamageAdd"]; !ok || v != 20 {
		t.Errorf("换到六合经应推 MagicVaDamageAdd=20: %v,%t", v, ok)
	}
	if _, ok := seen["PhyVaDamageAdd"]; ok {
		t.Error("PhyVaDamageAdd 官服没推过，diff 不该推")
	}
	if got := s.playerPanel(pl)["MagicVaDamageAdd"]; got != 20 {
		t.Errorf("面板视图 MagicVaDamageAdd = %v, want 20", got)
	}

}

// nearly f32 精度比较（0.7 过线后是 0.69999998…）。
func nearly(a, b float64) bool {
	d := a - b
	if d < 0 {
		d = -d
	}
	return d < 1e-5
}

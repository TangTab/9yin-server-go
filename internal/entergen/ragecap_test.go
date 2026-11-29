package entergen

// 怒气上限分档测试（ragecap.go）：档位表逐档锚点、官服帧四档、上限跟【运行】
// 内功走（人物数据大批 / 基础属性批两处 MaxSP 同源）。

import (
	"strconv"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

func TestNeiGongRageCapAddTiers(t *testing.T) {
	for _, tc := range []struct {
		configID string
		want     int32
	}{
		// 宗派：一内..六内、会意功（五内起封顶 80）。
		{"ng_wd_001", 40}, {"ng_wd_002", 50}, {"ng_wd_003", 60}, {"ng_wd_004", 70},
		{"ng_wd_005", 80}, {"ng_wd_006", 80}, {"ng_wd_101", 80},
		{"ng_sl_003", 60}, {"ng_jz_006", 80}, {"ng_wxp_101", 80},
		// 隐世：档位按段内位置（ng_xd/ng_gm 段一内是 _002）。
		{"ng_xd_002", 60}, {"ng_xd_001", 70}, {"ng_gm_002", 60},
		{"ng_dm_001", 60}, {"ng_dm_002", 70},
		// 势力。
		{"ng_xj_001", 40}, {"ng_sj_001", 60}, {"ng_ws_001", 60},
		{"ng_tl_001", 70}, {"ng_qy_001", 70}, {"ng_yh_001", 70}, {"ng_wg_001", 70}, {"ng_th_001", 70},
		// 江湖：坐忘功 +30，其余 +70。
		{"ng_jh_001", 30}, {"ng_jh_002", 70}, {"ng_jyzj", 70}, {"ng_jysg", 70}, {"ng_task_001", 70},
		// 无依据：不加成。
		{"", 0}, {"ng_bh_001", 0}, {"skill_001", 0}, {"ng_wd_007", 0}, {"ng_wd_1", 0},
	} {
		if got := neiGongRageCapAdd(tc.configID); got != tc.want {
			t.Errorf("neiGongRageCapAdd(%q) = %d, want %d", tc.configID, got, tc.want)
		}
	}
}

// TestRageCapOfficialAnchors 官服帧四档（取证文档 §7.3）：MaxSP = 50 + 运行
// 内功档位——无内功 50、坐忘功 80、唐门一内 90、锦衣六内 130。
func TestRageCapOfficialAnchors(t *testing.T) {
	for _, tc := range []struct {
		running string
		want    int32
	}{
		{running: "", want: 50},
		{running: "ng_jh_001", want: 80},
		{running: "ng_tm_001", want: 90},
		{running: "ng_jz_006", want: 130},
	} {
		ctx := testContext(t)
		if tc.running != "" {
			ctx.State.NeiGong = []rolestate.NeiGongBook{{ConfigID: tc.running, StaticData: 1, ItemType: 1002, Level: 1, MaxLevel: 36}}
			ctx.State.CurNeiGong = tc.running
		}
		if got := RageCap(ctx); got != tc.want {
			t.Errorf("运行 %q：RageCap = %d, want %d", tc.running, got, tc.want)
		}
		if got := RageCapOf(tc.running); got != tc.want {
			t.Errorf("RageCapOf(%q) = %d, want %d", tc.running, got, tc.want)
		}
	}
}

// TestRageCapFollowsRunningNeiGong 上限只看【运行】的那本（非叠加：会的书
// 再多也不累计）；CurNeiGong 悬空时与人物数据大批同法回落首本。白板
// 建号无书——书布局注入（授予链/换书落档形态）。
func TestRageCapFollowsRunningNeiGong(t *testing.T) {
	ctx := testContext(t)
	ctx.State.NeiGong = []rolestate.NeiGongBook{
		{ConfigID: "ng_wd_001", StaticData: 5, ItemType: 1002, Level: 30, MaxLevel: 36},
		{ConfigID: "ng_yh_001", StaticData: 114, ItemType: 1002, Level: 30, MaxLevel: 71},
	}
	ctx.State.CurNeiGong = "ng_wd_001"
	for _, tc := range []struct {
		running string
		want    int32
	}{
		{running: "ng_wd_001", want: 90},  // 武当一内：50 + 40
		{running: "ng_yh_001", want: 120}, // 移花宫（势力 +70）
		{running: "ng_none", want: 90},    // 悬空：回落首本
	} {
		ctx.State.CurNeiGong = tc.running
		if got := RageCap(ctx); got != tc.want {
			t.Fatalf("运行 %s：RageCap = %d, want %d", tc.running, got, tc.want)
		}
		vital, err := PlayerVitalBatchFrame(ctx)
		if err != nil {
			t.Fatal(err)
		}
		base, err := BasePropertyFrames(ctx)
		if err != nil || len(base) != 1 {
			t.Fatalf("基础属性批: %d 帧, err=%v", len(base), err)
		}
		want := strconv.Itoa(int(tc.want))
		for name, frame := range map[string][]byte{"人物数据大批": vital, "基础属性批": base[0]} {
			props, _ := decodeVitalProps(t, frame)
			if props["MaxSP"] != want {
				t.Errorf("运行 %s：%s MaxSP = %q, want %s", tc.running, name, props["MaxSP"], want)
			}
		}
	}

	// 坐忘功单独一本：80（旧表按 +10 算成 90，官服帧是 80）。
	ctx.State.NeiGong = []rolestate.NeiGongBook{{ConfigID: "ng_jh_001", StaticData: 1, ItemType: 1002, Level: 1, MaxLevel: 36}}
	ctx.State.CurNeiGong = "ng_jh_001"
	if got := RageCap(ctx); got != 80 {
		t.Fatalf("坐忘功 RageCap = %d, want 80", got)
	}

	// 无内功：基础位 50。
	ctx.State.NeiGong, ctx.State.CurNeiGong = nil, ""
	if got := RageCap(ctx); got != baseMaxSP || baseMaxSP != 50 {
		t.Fatalf("无内功 RageCap = %d, want %d", got, baseMaxSP)
	}
}

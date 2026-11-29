package jingmai

// wuji_test.go 武技点（穴位冲开的奖励）与穴位融汇等级的取值面：夹具＋真实
// 数据（官服大号 70 穴＝95、花掉 14 剩 81）。
//
//	go test ./internal/jingmai -run WuJi -v

import (
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/jingmaidata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// wujiFixtureFiles 夹具目录＋穴位档号与武技点表。
func wujiFixtureFiles() map[string]string {
	files := fixtureFiles()
	files["share/skill/xuewei/xuewei_static.ini"] = "[1]\nMinVarPropNo=1010101\nMaxVarPropNo=1010101\n[2]\nMinVarPropNo=1010102\nMaxVarPropNo=1010102\n"
	files["share/skill/jingmai/wuji.ini"] = "[wuji_info]\nResetCost=100000\n[xuewei_wuji]\nxw_1001=2\nxw_1002=1\n"
	return files
}

func newWuJiSystem(t *testing.T) *System {
	t.Helper()
	cat, err := jingmaidata.Load(writeTree(t, wujiFixtureFiles()))
	if err != nil {
		t.Fatalf("装载夹具目录: %v", err)
	}
	if cat.Stats.WuJiPointRows != 2 || cat.Stats.WuJiPointTotal != 3 {
		t.Fatalf("夹具武技点表 = %d 穴 / %d", cat.Stats.WuJiPointRows, cat.Stats.WuJiPointTotal)
	}
	now := fixed
	return &System{Cat: cat, Now: func() time.Time { return now }}
}

func TestWuJiPoints(t *testing.T) {
	s := newWuJiSystem(t)
	st := newState()
	if max, cur := s.WuJiPointsOf(st); max != 0 || cur != 0 {
		t.Fatalf("没开穴 = %d/%d", max, cur)
	}
	if _, err := s.OpenXueWei(st, "xw_1001", "xw_1002"); err != nil {
		t.Fatal(err)
	}
	if max, cur := s.WuJiPointsOf(st); max != 3 || cur != 3 {
		t.Fatalf("两穴 = %d/%d，要 3/3", max, cur)
	}
	// 重复打通不重复计。
	_, _ = s.OpenXueWei(st, "xw_1001")
	if max, _ := s.WuJiPointsOf(st); max != 3 {
		t.Fatalf("重复开穴后上限 = %d，要 3", max)
	}
	st.JingMaiState.WuJiSpent = 1
	if max, cur := s.WuJiPointsOf(st); max != 3 || cur != 2 {
		t.Fatalf("花掉 1 点 = %d/%d，要 3/2", max, cur)
	}
	st.JingMaiState.WuJiSpent = 9
	if max, cur := s.WuJiPointsOf(st); max != 3 || cur != 0 {
		t.Fatalf("花超了 = %d/%d，要 3/0", max, cur)
	}
	var nilSys *System
	if max, cur := nilSys.WuJiPointsOf(st); max != 0 || cur != 0 {
		t.Fatalf("nil 系统 = %d/%d", max, cur)
	}
}

// TestRonghuiLevelOf 已打通的穴位融汇等级至少 1（官服 View44 行带 RonghuiLevel=1；
// 门槛里有 RonghuiLevel>=1 的写法）；升过段取存档段。
func TestRonghuiLevelOf(t *testing.T) {
	s := newWuJiSystem(t)
	st := newState()
	if got := RonghuiLevelOf(st, "xw_1001"); got != 0 {
		t.Fatalf("未打通 = %d", got)
	}
	_, _ = s.OpenXueWei(st, "xw_1001")
	view := s.View(st)
	if got := RonghuiLevelOf(st, "xw_1001"); got != 1 {
		t.Fatalf("已打通 = %d，要 1", got)
	}
	if v, ok := view.XueWei("xw_1001", "RonghuiLevel"); !ok || v != 1 {
		t.Fatalf("条件求值面 RonghuiLevel = %v %v，要 1", v, ok)
	}
	// 夹具条件 17＝xw_1001 的 RonghuiLevel>=2：没升段不满足。
	if view.Satisfied("17") {
		t.Fatal("融汇 1 段不该过 RonghuiLevel>=2")
	}
	st.JingMaiState.XueWeiRonghui = map[string]int32{"xw_1001": 2}
	if got := RonghuiLevelOf(st, "xw_1001"); got != 2 || !s.View(st).Satisfied("17") {
		t.Fatalf("升段后 = %d", got)
	}
}

// TestRealWuJiPoints 官服大号（A-切换武器与招架）：70 穴＝MaxWuJiPoint 95，
// WuJiPoint 81（花掉 14）。
func TestRealWuJiPoints(t *testing.T) {
	root := realRoot(t)
	cat, err := jingmaidata.Load(root)
	if err != nil {
		t.Fatalf("装载经脉目录: %v", err)
	}
	s := New(cat)
	st := &rolestate.RoleState{JingMaiState: rolestate.JingMaiState{XueWei: []string{
		"xw_0801", "xw_0802", "xw_0905", "xw_1005", "xw_2801", "xw_0605", "xw_2802", "xw_2803", "xw_2901", "xw_2902",
		"xw_2904", "xw_2903", "xw_2905", "xw_0806", "xw_1105", "xw_0405", "xw_0305", "xw_0705", "xw_2701", "xw_2702",
		"xw_2703", "xw_2704", "xw_2705", "xw_1006", "xw_1106", "xw_0606", "xw_0706", "xw_0906", "xw_0406", "xw_0306",
		"xw_3201", "xw_0803", "xw_0701", "xw_0702", "xw_0703", "xw_0301", "xw_0302", "xw_0303", "xw_0601", "xw_0901",
		"xw_0902", "xw_0903", "xw_0602", "xw_0603", "xw_1001", "xw_1002", "xw_1003", "xw_1101", "xw_1102", "xw_1103",
		"xw_0401", "xw_0402", "xw_4101", "xw_0403", "xw_0804", "xw_0904", "xw_1004", "xw_0604", "xw_0704", "xw_0404",
		"xw_0805", "xw_0304", "xw_1104", "xw_2804", "xw_2706", "xw_2805", "xw_2906", "xw_2806", "xw_3202", "xw_3301",
	}}}
	if max, cur := s.WuJiPointsOf(st); max != 95 || cur != 95 {
		t.Fatalf("官服大号 70 穴 = %d/%d，要 95/95", max, cur)
	}
	st.JingMaiState.WuJiSpent = 14
	if max, cur := s.WuJiPointsOf(st); max != 95 || cur != 81 {
		t.Fatalf("花掉 14 点 = %d/%d，要 95/81", max, cur)
	}
	// 内功开穴规则开的穴同样计入：坐忘功 20 层开 xw_4101（首穴 3 点）。
	fresh := &rolestate.RoleState{NeiGong: []rolestate.NeiGongBook{{ConfigID: "ng_jh_001", Level: 20}}}
	if opened := s.ApplyOpenRules(fresh); len(opened) != 1 {
		t.Fatalf("坐忘功 20 层开穴 = %v", opened)
	}
	if max, cur := s.WuJiPointsOf(fresh); max != 3 || cur != 3 {
		t.Fatalf("坐忘功开 xw_4101 后 = %d/%d，要 3/3", max, cur)
	}
}

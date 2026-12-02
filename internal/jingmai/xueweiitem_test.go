package jingmai

// xueweiitem_test.go 穴位道具规则：夹具上的预检顺序与落账（条件 → 状态 → 修为），
// 真实树上的阳维二十四篇链与带脉三件。

import (
	"errors"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/jingmaidata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// itemFixtureFiles 夹具数据根 + 穴位道具六件（开穴无条件 / 开穴带条件 / 升重 ×2 /
// 条件含 Func / 目标不在目录）。条件 19＝穴一融汇恰 1 重、31＝恰 2 重、22＝10&14
// （含 Type 19）。
func itemFixtureFiles() map[string]string {
	files := fixtureFiles()
	files["share/item/tool_item.ini"] += "[xwtool_open]\nscript=XueWeiItem\nName=开穴一\nXueweiID=xw_1001\nCostFac=50\n" +
		"[xwtool_open_cond]\nscript=XueWeiItem\nName=开穴二\nXueweiID=xw_1002\nCostFac=30\nUseCondition=10\n" +
		"[xwtool_raise2]\nscript=XueWeiItem\nName=升重二\nXueweiID=xw_1001\nCostFac=20\nModifyType=1\nModifyLevel=2\nUseCondition=19\n" +
		"[xwtool_raise3]\nscript=XueWeiItem\nName=升重三\nXueweiID=xw_1001\nCostFac=20\nModifyType=1\nModifyLevel=3\n" +
		"[xwtool_func]\nscript=XueWeiItem\nName=活动件\nXueweiID=xw_1002\nCostFac=10\nUseCondition=22\n" +
		"[xwtool_bad]\nscript=XueWeiItem\nName=目标不在目录\nXueweiID=xw_none\nCostFac=10\n"
	files["share/rule/condition.ini"] += "[19]\nType=3\nName=XueWeiContainer\nPara1=xw_1001\nPara2=RonghuiLevel\nmin=1\nmax=1\n" +
		"[31]\nType=3\nName=XueWeiContainer\nPara1=xw_1001\nPara2=RonghuiLevel\nmin=2\nmax=2\n"
	return files
}

func itemSystem(t *testing.T) *System {
	t.Helper()
	cat, err := jingmaidata.Load(writeTree(t, itemFixtureFiles()))
	if err != nil {
		t.Fatalf("装载夹具目录: %v", err)
	}
	return &System{Cat: cat}
}

func TestXueWeiItemFixture(t *testing.T) {
	s := itemSystem(t)
	if s.Cat.XueWeiItemCount() != 6 {
		t.Fatalf("夹具穴位道具 %d 件，应为 6", s.Cat.XueWeiItemCount())
	}
	st := newState()
	st.Faculty = 100
	// 未知道具 / 目标穴位不在目录。
	if _, err := s.CheckXueWeiItem(st, "xueweitool_none"); !errors.Is(err, ErrXueWeiItemUnknown) {
		t.Errorf("未知道具应 ErrXueWeiItemUnknown，得 %v", err)
	}
	if _, err := s.CheckXueWeiItem(st, "xwtool_bad"); !errors.Is(err, ErrXueWeiItemUnknown) {
		t.Errorf("目标穴位不在目录应 ErrXueWeiItemUnknown，得 %v", err)
	}
	// 状态对得上、条件不满足：条件含无法求值的 Func 按不满足；条件号是外层那条。
	var cond *CondError
	if _, err := s.CheckXueWeiItem(st, "xwtool_func"); !errors.As(err, &cond) || cond.ID != "22" {
		t.Errorf("含 Func 的条件应按不满足拒（CondError 22），得 %v", err)
	}
	// 前置穴位没打通：开穴二被条件 10 拦下。
	if _, err := s.CheckXueWeiItem(st, "xwtool_open_cond"); !errors.As(err, &cond) || cond.ID != "10" {
		t.Errorf("穴一未打通时开穴二应被条件 10 拦下，得 %v", err)
	}
	// 状态检查排在条件前面：没打通就升重直接报没打通（哪怕条件位也会拦）。
	if _, err := s.UseXueWeiItem(st, "xwtool_raise2"); !errors.Is(err, ErrXueWeiNotOpen) {
		t.Errorf("没打通就升重应 ErrXueWeiNotOpen，得 %v", err)
	}
	if _, err := s.UseXueWeiItem(st, "xwtool_raise3"); !errors.Is(err, ErrXueWeiNotOpen) {
		t.Errorf("没打通就升重（不带条件）应 ErrXueWeiNotOpen，得 %v", err)
	}
	// 预检不动状态。
	if st.Faculty != 100 || len(st.JingMaiState.XueWei) != 0 {
		t.Fatalf("预检改了状态: Faculty=%d XueWei=%v", st.Faculty, st.JingMaiState.XueWei)
	}

	// 开穴一：无条件，修为 50。
	use, err := s.CheckXueWeiItem(st, "xwtool_open")
	if err != nil || !use.Open || use.Raise != 0 || use.Cost != 50 || use.Item.ConfigID != "xwtool_open" {
		t.Fatalf("开穴一预检异常: %+v %v", use, err)
	}
	use, err = s.UseXueWeiItem(st, "xwtool_open")
	if err != nil || !use.Open {
		t.Fatalf("开穴一落账异常: %+v %v", use, err)
	}
	if st.Faculty != 50 || !HasXueWei(st, "xw_1001") || RonghuiLevelOf(st, "xw_1001") != 1 {
		t.Fatalf("开穴一落账后状态异常: Faculty=%d XueWei=%v 融汇=%d", st.Faculty, st.JingMaiState.XueWei, RonghuiLevelOf(st, "xw_1001"))
	}
	if _, err := s.UseXueWeiItem(st, "xwtool_open"); !errors.Is(err, ErrXueWeiOpened) || st.Faculty != 50 {
		t.Errorf("已打通再用应 ErrXueWeiOpened 且不扣修为，得 %v Faculty=%d", err, st.Faculty)
	}
	// 开穴二：条件 10（穴一已打通）成立；修为 30 够。
	if use, err = s.UseXueWeiItem(st, "xwtool_open_cond"); err != nil || !HasXueWei(st, "xw_1002") || st.Faculty != 20 {
		t.Fatalf("开穴二异常: %+v %v Faculty=%d", use, err, st.Faculty)
	}
	// 升重三跳重：不带条件的升重件靠状态检查——融汇重必须恰为 ModifyLevel−1。
	if _, err = s.UseXueWeiItem(st, "xwtool_raise3"); !errors.Is(err, ErrXueWeiLevel) {
		t.Errorf("跳重应 ErrXueWeiLevel，得 %v", err)
	}
	if use, err = s.UseXueWeiItem(st, "xwtool_raise2"); err != nil || use.Raise != 2 || use.Open ||
		RonghuiLevelOf(st, "xw_1001") != 2 || st.Faculty != 0 {
		t.Fatalf("升重二异常: %+v %v 融汇=%d Faculty=%d", use, err, RonghuiLevelOf(st, "xw_1001"), st.Faculty)
	}
	// 不写条件的升重件：融汇重必须恰为 ModifyLevel−1（只升不降、不能跳）。
	st.Faculty = 1000
	if _, err = s.UseXueWeiItem(st, "xwtool_raise2"); !errors.Is(err, ErrXueWeiLevel) {
		t.Errorf("已是 2 重再升 2 应 ErrXueWeiLevel，得 %v", err)
	}
	if use, err = s.UseXueWeiItem(st, "xwtool_raise3"); err != nil || use.Raise != 3 || RonghuiLevelOf(st, "xw_1001") != 3 || st.Faculty != 980 {
		t.Fatalf("升重三异常: %+v %v 融汇=%d Faculty=%d", use, err, RonghuiLevelOf(st, "xw_1001"), st.Faculty)
	}
	// 修为不足排在状态与条件之后：状态对了但修为不够。
	st3 := newState()
	if _, err = s.UseXueWeiItem(st3, "xwtool_open"); !errors.Is(err, ErrNoFaculty) || len(st3.JingMaiState.XueWei) != 0 {
		t.Errorf("修为不足应 ErrNoFaculty 且不开穴，得 %v", err)
	}
	st3.Faculty = 49
	if _, err = s.UseXueWeiItem(st3, "xwtool_open"); !errors.Is(err, ErrNoFaculty) {
		t.Errorf("修为 49 < 50 应 ErrNoFaculty，得 %v", err)
	}
	st3.Faculty = 50
	if _, err = s.UseXueWeiItem(st3, "xwtool_open"); err != nil || st3.Faculty != 0 {
		t.Errorf("修为恰够应用掉，得 %v Faculty=%d", err, st3.Faculty)
	}
	// nil 系统。
	var nilSys *System
	if _, err = nilSys.CheckXueWeiItem(st3, "xwtool_open"); !errors.Is(err, ErrXueWeiItemUnknown) {
		t.Errorf("nil 系统应 ErrXueWeiItemUnknown，得 %v", err)
	}
}

// TestRealXueWeiItemChain 真实树：阳维二十四篇把整条经脉从 9 层解锁到 41 层；
// 带脉三件要带脉先开通；隐脉件被活动条件拦下；三个门槛穴没有道具。
func TestRealXueWeiItemChain(t *testing.T) {
	s := realSystem(t)
	st := &rolestate.RoleState{Faculty: 100_000_000}
	if _, err := s.Open(st, "jm_yangwei"); err != nil {
		t.Fatal(err)
	}
	if cap := s.Cap(st, "jm_yangwei"); cap != 9 {
		t.Fatalf("阳维未开穴时层上限 %d，应为 9（第 9 层门槛＝金门开通）", cap)
	}
	// 金门1 之前阳维没开通时用不了：条件 27115 的叶子 109272＝阳维 Level>=1。
	fresh := &rolestate.RoleState{Faculty: 100}
	if _, err := s.CheckXueWeiItem(fresh, "xueweitool_ywm_jm01"); err == nil {
		t.Error("阳维未开通时金门1 不该能用")
	}
	// 金门 1→4 重：层上限 9 → 17 → 25 → 33 → 41。
	for i, step := range []struct {
		item string
		cap  int32
	}{{"xueweitool_ywm_jm01", 17}, {"xueweitool_ywm_jm02", 25}, {"xueweitool_ywm_jm03", 33}, {"xueweitool_ywm_jm04", 41}} {
		use, err := s.UseXueWeiItem(st, step.item)
		if err != nil {
			t.Fatalf("%s: %v", step.item, err)
		}
		if i == 0 && !use.Open {
			t.Fatalf("金门1 应是开穴件: %+v", use)
		}
		if i > 0 && (use.Open || use.Raise != int32(i+1)) {
			t.Fatalf("金门%d 应升到 %d 重: %+v", i+1, i+1, use)
		}
		if cap := s.Cap(st, "jm_yangwei"); cap != step.cap {
			t.Fatalf("%s 后阳维层上限 %d，应为 %d", step.item, cap, step.cap)
		}
	}
	if got := RonghuiLevelOf(st, "xw_1601"); got != 4 {
		t.Fatalf("金门融汇重 %d，应为 4", got)
	}
	// 修为：1000 + 1420 + 2020 + 2870 = 7310。
	if spent := int64(100_000_000 - int64(st.Faculty)); spent != 7310 {
		t.Fatalf("阳维金门四篇共扣修为 %d，应为 7310", spent)
	}
	// 已 4 重：开穴件拒（已打通）、升重件拒（融汇重不是 3）。
	if _, err := s.UseXueWeiItem(st, "xueweitool_ywm_jm01"); !errors.Is(err, ErrXueWeiOpened) {
		t.Errorf("金门已开通再用金门1 应 ErrXueWeiOpened，得 %v", err)
	}
	if _, err := s.UseXueWeiItem(st, "xueweitool_ywm_jm04"); !errors.Is(err, ErrXueWeiLevel) {
		t.Errorf("金门已 4 重再用金门4 应 ErrXueWeiLevel，得 %v", err)
	}
	// 普通开穴件（不带条件）同样只靠状态把关。
	plain := &rolestate.RoleState{Faculty: 2_000_000}
	for i := 0; i < 2; i++ {
		_, err := s.UseXueWeiItem(plain, "xueweitool_0101")
		if i == 0 && err != nil {
			t.Fatalf("极泉: %v", err)
		}
		if i == 1 && !errors.Is(err, ErrXueWeiOpened) {
			t.Errorf("极泉已开通再用应 ErrXueWeiOpened，得 %v", err)
		}
	}
	if !HasXueWei(plain, "xw_0101") || plain.Faculty != 1_500_000 {
		t.Errorf("极泉开后状态异常: 打通 %v 修为 %d", HasXueWei(plain, "xw_0101"), plain.Faculty)
	}
	// 条件号（外层那条）：金门只有 2 重时阳交1 被 27116 拦下。
	var cond *CondError
	// 阳交1＝金门 4 重且阳交未打通 → 现在能用；金门没到 4 重时用不了。
	if _, err := s.UseXueWeiItem(st, "xueweitool_ywm_yj01"); err != nil {
		t.Fatalf("阳交1: %v", err)
	}
	early := &rolestate.RoleState{Faculty: 100_000_000, JingMai: st.JingMai[:1],
		JingMaiState: rolestate.JingMaiState{XueWei: []string{"xw_1601"}, XueWeiRonghui: map[string]int32{"xw_1601": 2}}}
	if _, err := s.CheckXueWeiItem(early, "xueweitool_ywm_yj01"); !errors.As(err, &cond) || cond.ID != "27116" {
		t.Errorf("金门只有 2 重时阳交1 应被 27116 拦下，得 %v", err)
	}
	// 带脉三件：带脉开通后可用；没开通时被 108943 拦下。
	if _, err := s.CheckXueWeiItem(&rolestate.RoleState{Faculty: 5_000_000}, "xueweitool_1801"); !errors.As(err, &cond) || cond.ID != "108943" {
		t.Errorf("带脉未开通时 xueweitool_1801 应被 108943 拦下，得 %v", err)
	}
	dai := &rolestate.RoleState{Faculty: 3_000_000}
	if _, err := s.Open(dai, "jm_dai"); err != nil {
		t.Fatal(err)
	}
	for i, item := range []string{"xueweitool_1801", "xueweitool_1802", "xueweitool_1803"} {
		if use, err := s.UseXueWeiItem(dai, item); err != nil || !use.Open {
			t.Fatalf("%s: %+v %v", item, use, err)
		}
		if cap := s.Cap(dai, "jm_dai"); int(cap) != []int{90, 135, 180}[i] {
			t.Fatalf("%s 后带脉层上限 %d", item, cap)
		}
	}
	if spent := int64(3_000_000 - int64(dai.Faculty)); spent != 3_000_000 {
		t.Fatalf("带脉三件共扣修为 %d，应为 300 万", spent)
	}
	// 隐脉四件：条件含「活动开启」（Type 19）→ 求值不了，按不满足拒。
	for _, item := range []string{"xueweitool_3201", "xueweitool_3301"} {
		if _, err := s.CheckXueWeiItem(&rolestate.RoleState{Faculty: 5_000_000}, item); !errors.As(err, &cond) || cond.ID != "29558" {
			t.Errorf("%s 应被 29558 拦下，得 %v", item, err)
		}
	}
	// 兑换凭证与三个没有道具的门槛穴。
	if _, err := s.CheckXueWeiItem(st, "xueweitool_duihuan_normal_01"); !errors.Is(err, ErrXueWeiItemUnknown) {
		t.Errorf("兑换凭证应 ErrXueWeiItemUnknown，得 %v", err)
	}
	for _, item := range []string{"xueweitool_1502", "xueweitool_1702", "xueweitool_4104"} {
		if _, err := s.CheckXueWeiItem(st, item); !errors.Is(err, ErrXueWeiItemUnknown) {
			t.Errorf("%s 数据里不存在，应 ErrXueWeiItemUnknown，得 %v", item, err)
		}
	}
}

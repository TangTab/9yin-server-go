package entergen

// panel_cond_test.go 带条件的属性行在条件求值器登记后的落位（2026-12-01 验证出的缺陷：
// 条件成立的 mode 1 行曾被当成直加——ParryUpSpeedAdd,-100,1 得到 −100 而不是「X 位的
// −100%」＝ −1）。求值器用与宿主 playerCondView 同口径的视图（只认 PowerLevel /
// CurNeiGongWuXing / Sex / Level）＋真 condrule，真实 share 树上的行。

import (
	"math"
	"strconv"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/buffdata"
	"github.com/lizhanyin/9yin-server-go/internal/condrule"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// condView 宿主 playerCondView 的同口径：条件求值器看得到的玩家属性。
type condView rolestate.RoleState

func (v condView) Prop(name string) (string, bool) {
	st := rolestate.RoleState(v)
	switch name {
	case "PowerLevel":
		return strconv.Itoa(int(st.JingMaiState.PowerLevel)), true
	case "CurNeiGongWuXing":
		return "0", true
	case "Sex":
		return strconv.Itoa(st.Sex), true
	case "Level":
		return "1", true // 建号等级（角色等级系统未建）
	}
	return "", false
}

func TestConditionalRowsWithEvaluator(t *testing.T) {
	h := newRealBuffHost(t)
	catalog, err := buffdata.Load(h.root)
	if err != nil {
		t.Skipf("数据根装不了 buff 目录: %v", err)
	}
	ev, err := condrule.Load(h.root, nil)
	if err != nil {
		t.Skipf("数据根装不了条件表: %v", err)
	}
	prev := condEval.Load()
	t.Cleanup(func() { condEval.Store(prev) })
	SetCondEval(func(id string, state rolestate.RoleState) bool { return ev.Satisfied(condView(state), id) })
	book := rolestate.NeiGongBook{ConfigID: "ng_jh_001"}

	// BuffInParry 1 级＝包 8583（InParry,1 ＋ RunSpeedAdd,-70,1）＋ 12127（ParryUpSpeedAdd,-100,1，
	// 条件 20216＝Sex!=1 | Sex==1，对任何性别恒真）。官服格挡帧：RunSpeedAdd=-2.73（3.9 × −70%）。
	//
	// ParryUpSpeedAdd：条件成立后按百分比落位（＝容器里 ParryUpSpeed X 位 × −100%），不再
	// 是直加的 −100。容器里这一位没有白板（speedWhiteBoard 不含它），所以值是 0。官服帧
	// 是 −1（m54 手动格挡）/ −3（非战斗格挡），登录 0x0D 又是 ParryUpSpeed=4——百分比的
	// 基数是 X 位还是白板定不了（设计书 K27 悬案①）；格挡的属性位仍由 parry.go 按官服
	// 帧手推，不走容器。
	st := h.buffState()
	st.Sex = 1
	st.Buffs = []rolestate.ActiveBuff{{ConfigID: "BuffInParry", Level: 1}}
	sn := PanelOf(st, book).Snapshot()
	if want := sn.X("ParryUpSpeed") * -1; sn.Slot("ParryUpSpeedAdd") != want {
		t.Errorf("ParryUpSpeedAdd = %g, want %g（X 位的 −100%%；直加会是 −100）", sn.Slot("ParryUpSpeedAdd"), want)
	}
	if got := sn.Slot("RunSpeedAdd"); math.Abs(got-runSpeed*-0.7) > 1e-4 {
		t.Errorf("RunSpeedAdd = %g, want %g", got, runSpeed*-0.7)
	}
	if st := sn.Stats(); st.Deferred != 0 {
		t.Errorf("Deferred = %d, want 0（20216 恒真）", st.Deferred)
	}

	// 心魔 BOSS 实力调整（包 96802）：MaxHPAdd,-50,1 挂「Level ≤ 42」（103504），等级恒报 1
	// → 生效，取 MaxHP X 位的 −50%（真数据上「条件成立的 mode 1 行按百分比」的锚点）；
	// 「Level 43–57」（103505）那一组不生效。
	if _, _, ok := catalog.Packs("buff_bossxl_xinmo_mxtn", 1); !ok {
		t.Skip("数据根没有 buff_bossxl_xinmo_mxtn（包 96802）")
	}
	base := PanelOf(h.buffState(), book).Snapshot()
	st = h.buffState()
	st.Buffs = []rolestate.ActiveBuff{{ConfigID: "buff_bossxl_xinmo_mxtn", Level: 1}}
	sn = PanelOf(st, book).Snapshot()
	if want := math.Round(-0.5 * base.X("MaxHP")); sn.Slot("MaxHPAdd") != want {
		t.Errorf("MaxHPAdd = %g, want %g（MaxHP X 位 %g 的 −50%%）", sn.Slot("MaxHPAdd"), want, base.X("MaxHP"))
	}
	if got := sn.Slot("PhyDamageMul"); got != 0.5 {
		t.Errorf("PhyDamageMul = %g, want 0.5（基值 1.0 − 0.5，mode 0 直加）", got)
	}
	if st := sn.Stats(); st.Deferred != 6 {
		t.Errorf("Deferred = %d, want 6（103505 那 6 行）", st.Deferred)
	}
}

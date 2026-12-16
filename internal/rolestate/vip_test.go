package rolestate

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

// 名俊续期：未开启＝now+N 天；在期＝从到期时刻续；过期后＝从 now 续；累计按次累加。
func TestVipAddDaysRenewsFromExpiry(t *testing.T) {
	var st RoleState
	now := int64(1_800_000_000)
	if got := st.VipAddDays(VipTypeNormal, 30, now); got != now+30*86400 {
		t.Fatalf("首次开通到期 = %d, want now+30d", got)
	}
	// 在期续期：从原到期时刻往后加，不是从 now。
	if got := st.VipAddDays(VipTypeNormal, 15, now+86400); got != now+45*86400 {
		t.Fatalf("在期续期到期 = %d, want now+45d", got)
	}
	if st.Vip.Total[1] != 45*86400 {
		t.Fatalf("累计 = %d, want 45d", st.Vip.Total[1])
	}
	// 过期后再开：从 now 续。
	late := now + 100*86400
	if got := st.VipAddDays(VipTypeNormal, 7, late); got != late+7*86400 {
		t.Fatalf("过期后续期到期 = %d, want late+7d", got)
	}
	if st.Vip.Total[1] != 52*86400 {
		t.Fatalf("累计 = %d, want 52d", st.Vip.Total[1])
	}
}

// 到期懒判与直关：End > now 才在期；直关清 End、累计保留；两型互不影响。
func TestVipActiveAndOff(t *testing.T) {
	var st RoleState
	now := int64(1_800_000_000)
	if st.VipActive(VipTypeNormal, now) {
		t.Fatal("未开启不该在期")
	}
	st.VipAddDays(VipTypeNormal, 30, now)
	if !st.VipActive(VipTypeNormal, now+30*86400-1) {
		t.Fatal("到期前应在期")
	}
	if st.VipActive(VipTypeNormal, now+30*86400) {
		t.Fatal("到期时刻起不在期")
	}
	if st.VipActive(VipTypeJingXiu, now) {
		t.Fatal("开了名俊不该连带精修在期")
	}
	st.VipOff(VipTypeNormal)
	if st.VipActive(VipTypeNormal, now) || st.Vip.End[1] != 0 {
		t.Fatalf("直关后 End 应为 0: %+v", st.Vip)
	}
	if st.Vip.Total[1] != 30*86400 {
		t.Fatalf("直关不该清累计: %d", st.Vip.Total[1])
	}
}

// 累计秒数对 int32 封顶（vip_info_rec 的 VIR_TOTAL_TIME 是 int32 列）。
func TestVipTotalCapsAtInt32(t *testing.T) {
	var st RoleState
	now := int64(1_800_000_000)
	for i := 0; i < 300; i++ { // 300×3650 天 ≈ 2957 年
		st.VipAddDays(VipTypeNormal, 3650, now)
	}
	if st.Vip.Total[1] != math.MaxInt32 {
		t.Fatalf("累计 = %d, want int32 上限 %d", st.Vip.Total[1], int64(math.MaxInt32))
	}
}

// 下发口径的累计天数（客户端 ui_vip_alltime「累计时间：N 天」直接显示；官服大号
// 包该列样本 38）：存档秒折算、封顶后仍取整、型越界 0。
func TestVipTotalDays(t *testing.T) {
	var st RoleState
	now := int64(1_800_000_000)
	if got := st.VipTotalDays(VipTypeNormal); got != 0 {
		t.Fatalf("未开启累计天数 = %d, want 0", got)
	}
	st.VipAddDays(VipTypeNormal, 30, now)
	st.VipAddDays(VipTypeNormal, 15, now)
	if got := st.VipTotalDays(VipTypeNormal); got != 45 {
		t.Fatalf("累计天数 = %d, want 45", got)
	}
	if got := st.VipTotalDays(VipTypeJingXiu); got != 0 {
		t.Fatalf("两型互不影响 = %d, want 0", got)
	}
	for i := 0; i < 300; i++ {
		st.VipAddDays(VipTypeNormal, 3650, now)
	}
	if got := st.VipTotalDays(VipTypeNormal); got != math.MaxInt32/86400 {
		t.Fatalf("封顶后累计天数 = %d, want %d", got, int64(math.MaxInt32/86400))
	}
	if got := st.VipTotalDays(0); got != 0 {
		t.Fatalf("型越界 = %d, want 0", got)
	}
}

// 型越界 / 非正天数：不动状态。
func TestVipRejectsBadInput(t *testing.T) {
	var st RoleState
	now := int64(1_800_000_000)
	for _, typ := range []int32{0, -1, 3, 99} {
		if got := st.VipAddDays(typ, 30, now); got != 0 {
			t.Errorf("型 %d 续期应返回 0, got %d", typ, got)
		}
		if st.VipActive(typ, now) {
			t.Errorf("型 %d 不该在期", typ)
		}
	}
	if got := st.VipAddDays(VipTypeNormal, 0, now); got != 0 || st.Vip.End[1] != 0 {
		t.Fatalf("0 天不该开通: end=%d", st.Vip.End[1])
	}
	if got := st.VipAddDays(VipTypeNormal, -5, now); got != 0 || st.Vip.End[1] != 0 {
		t.Fatalf("负天数不该开通: end=%d", st.Vip.End[1])
	}
	st.VipOff(0) // 不 panic 即可
	if st.Vip != (Vip{}) {
		t.Fatalf("坏输入不该改状态: %+v", st.Vip)
	}
}

// 存档往返：两型的到期 / 累计都落 JSON 并原样回来；旧档（无 vip 键）＝非 VIP。
func TestVipJSONRoundTrip(t *testing.T) {
	var st RoleState
	now := int64(1_800_000_000)
	st.VipAddDays(VipTypeNormal, 30, now)
	st.VipAddDays(VipTypeJingXiu, 7, now)
	raw, err := json.Marshal(&st)
	if err != nil {
		t.Fatal(err)
	}
	var back RoleState
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if back.Vip != st.Vip {
		t.Fatalf("往返后不一致: %+v vs %+v", back.Vip, st.Vip)
	}
	var old RoleState
	if err := json.Unmarshal([]byte(`{"sex":1}`), &old); err != nil {
		t.Fatal(err)
	}
	if old.Vip != (Vip{}) {
		t.Fatalf("旧档应无非 VIP 状态: %+v", old.Vip)
	}
}

// 全零不落盘（omitzero——结构体 / 定长数组上 omitempty 不起作用）：非 VIP、没存套装的号
// JSON 里没有这两个键；存了套装随档往返，槽数与记录表行数一致。
func TestVipAndAttireSuitsOmittedWhenZero(t *testing.T) {
	raw, err := json.Marshal(&RoleState{Sex: 1})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"vip"`) || strings.Contains(string(raw), `"attireSuits"`) {
		t.Fatalf("全零不应落盘: %s", raw)
	}
	st := RoleState{AttireSuits: [4]string{"", "Tab_b_cloth0001,Tab_b_helmet0001", "", ""}}
	st.VipAddDays(VipTypeNormal, 30, 1_800_000_000)
	raw, err = json.Marshal(&st)
	if err != nil {
		t.Fatal(err)
	}
	var back RoleState
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if back.AttireSuits != st.AttireSuits || back.Vip != st.Vip {
		t.Fatalf("往返后不一致: %+v %+v", back.AttireSuits, back.Vip)
	}
	if AttireSuitCount != 4 || len(st.AttireSuits) != AttireSuitCount {
		t.Fatalf("套装槽数 = %d / %d, want 4（blend_collect_suit 四行）", AttireSuitCount, len(st.AttireSuits))
	}
}

// offlinetrustee_test.go M7：811 校验链／扣费／812 退款、挂机点落位、
// 到期结算转打工、提前上线按整小时结算、最多升一级。
package fssoloworld

import (
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// trusteeInbound 构造 C2S 811 [小时, 每小时费用]。
func trusteeInbound(hours, worth int32) entergen.CustomInbound {
	return entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: clientCustomStartOfflineTrustee},
		{Type: 2, Int32: hours},
		{Type: 2, Int32: worth},
	}}
}

// trusteePlayer 名俊＋主修炼位有书的在线玩家。
func trusteePlayer(t *testing.T, s *Server, pl *Player) {
	t.Helper()
	pl.roleState.VipAddDays(rolestate.VipTypeNormal, 30, time.Now().Unix())
	pl.roleState.Gold = 1000
	pl.roleState.NeiGong = append(pl.roleState.NeiGong, rolestate.NeiGongBook{
		ConfigID: "ng_zuowanggong", StaticData: 2433, Level: 1, MaxLevel: 30,
		Total: 1000, MaxPower: 100, Power: 100,
	})
	pl.roleState.FacultyName = "ng_zuowanggong"
}

func TestStartAndEndTrustee(t *testing.T) {
	s, pl, _ := newOfflineTestPlayer(t, 260, "born04")
	trusteePlayer(t, s, pl)
	// 非名俊：拒绝。
	pl.roleState.VipOff(rolestate.VipTypeNormal)
	s.handleStartTrustee(pl, trusteeInbound(2, 25))
	if pl.roleState.Gold != 1000 || pl.roleState.Offline != nil {
		t.Fatal("非名俊不应受理")
	}
	pl.roleState.VipAddDays(rolestate.VipTypeNormal, 30, time.Now().Unix()) // 重挂名俊
	// 小时 / 档位越界：拒绝。
	for _, tc := range [][2]int32{{5, 25}, {0, 25}, {2, 30}, {2, 5}} {
		s.handleStartTrustee(pl, trusteeInbound(tc[0], tc[1]))
		if pl.roleState.Gold != 1000 {
			t.Fatalf("非法参数 %v 不应扣费", tc)
		}
	}
	// 黄金不足：拒绝。
	pl.roleState.Gold = 49
	s.handleStartTrustee(pl, trusteeInbound(2, 25))
	if pl.roleState.Gold != 49 || pl.roleState.Offline != nil {
		t.Fatal("黄金不足不应受理")
	}
	pl.roleState.Gold = 1000
	// 主修炼位没书：拒绝。
	pl.roleState.FacultyName = ""
	s.handleStartTrustee(pl, trusteeInbound(2, 25))
	if pl.roleState.Gold != 1000 {
		t.Fatal("无主修炼位不应受理")
	}
	pl.roleState.FacultyName = "ng_zuowanggong"
	// 合法：扣 25×2、写意图（未起算）。
	s.handleStartTrustee(pl, trusteeInbound(2, 25))
	if pl.roleState.Gold != 950 {
		t.Fatalf("黄金 = %d（应 950）", pl.roleState.Gold)
	}
	tr := pl.roleState.Offline.Trustee
	if tr == nil || tr.Hours != 2 || tr.Worth != 25 || tr.Ratio != 30 || tr.Paid != 50 || tr.StartUnix != 0 {
		t.Fatalf("修炼意图 = %+v", tr)
	}
	// 重复设：拒绝（先清不掉）。
	pl.roleState.Gold = 1000
	s.handleStartTrustee(pl, trusteeInbound(1, 10))
	if pl.roleState.Gold != 1000 {
		t.Fatal("已有待生效修炼不应重复受理")
	}
	// 812 撤销：退 50（受理时扣的）。
	s.handleEndTrustee(pl)
	if pl.roleState.Gold != 1050 || pl.roleState.Offline.Trustee != nil {
		t.Fatalf("撤销后黄金 = %d trustee = %+v", pl.roleState.Gold, pl.roleState.Offline.Trustee)
	}
	// 812 已起算：不受理。
	s.handleStartTrustee(pl, trusteeInbound(1, 10))
	pl.roleState.Offline.Trustee.StartUnix = time.Now().Unix()
	gold := pl.roleState.Gold
	s.handleEndTrustee(pl)
	if pl.roleState.Gold != gold || pl.roleState.Offline.Trustee == nil {
		t.Fatal("已起算的修炼不可撤销")
	}
}

func TestTrusteeArmAndExpiry(t *testing.T) {
	s := newNpcTestServer(t)
	shadow := newShadow(t, s, "修炼人甲")
	trusteePlayer(t, s, shadow) // 复用：书 + PowerLevel=0（速率钳 1 → 25）
	off := shadow.roleState.Offline
	// 起算意图：2 小时快档（50%）。
	off.Trustee = &rolestate.OfflineTrustee{Hours: 2, Worth: 40, Ratio: 50, Paid: 80}
	if !s.shadowArmTrustee(shadow) {
		t.Fatal("修炼态应落位")
	}
	if len(shadow.offlineSh.stations) != 0 {
		t.Fatal("修炼态不应带打工站位")
	}
	pos := shadow.roleState.Position
	if pos[0] < 430.4 || pos[0] > 430.6 {
		t.Fatalf("应站场景 1 挂机点: %v", pos)
	}
	if off.Trustee.StartUnix == 0 || off.Trustee.EndUnix <= off.Trustee.StartUnix {
		t.Fatalf("落位应起算: %+v", off.Trustee)
	}
	// 修炼期内 tick：不动、不结算。
	s.shadowTick(shadow, time.Now())
	if off.Trustee == nil || off.JobID != "" {
		t.Fatal("修炼期内不应转打工")
	}
	// 到期 tick：结算（2h × 25 × 50% = 25）＋转打工。
	later := time.Unix(off.Trustee.EndUnix+1, 0)
	s.shadowTick(shadow, later)
	if off.Trustee != nil {
		t.Fatal("到期应清修炼档")
	}
	if off.JobID != "LX_001_001" {
		t.Fatalf("到期应转打工: %s", off.JobID)
	}
	book := facultyBookOf(&shadow.roleState, "ng_zuowanggong")
	if book.Fill != 25 {
		t.Fatalf("修炼度 = %d（应 25）", book.Fill)
	}
}

func TestTrusteeSettleOneLevelCap(t *testing.T) {
	s := newNpcTestServer(t)
	shadow := newShadow(t, s, "修炼人乙")
	trusteePlayer(t, s, shadow)
	st := &shadow.roleState
	off := st.Offline
	book := &st.NeiGong[0]
	book.Fill = book.Total - 5 // 还差 5 就满层
	off.Trustee = &rolestate.OfflineTrustee{Hours: 4, Worth: 25, Ratio: 30, Paid: 100,
		StartUnix: time.Now().Add(-4 * time.Hour).Unix(), EndUnix: time.Now().Unix()}
	s.trusteeSettle(st, time.Now())
	if book.Level != 2 || book.Fill != 0 {
		t.Fatalf("应升一层余量丢: level=%d fill=%d", book.Level, book.Fill)
	}
	if !off.Trustee.Settled {
		t.Fatal("应标记已结算")
	}
	// 幂等。
	s.trusteeSettle(st, time.Now().Add(time.Hour))
	if book.Level != 2 {
		t.Fatal("重复结算不应再升级")
	}
	// 提前上线：只结已过整小时（1h59m → 1 小时）。
	shadow2 := newShadow(t, s, "修炼人丙")
	trusteePlayer(t, s, shadow2)
	st2 := &shadow2.roleState
	book2 := &st2.NeiGong[0]
	now := time.Now()
	st2.Offline.Trustee = &rolestate.OfflineTrustee{Hours: 2, Worth: 40, Ratio: 50, Paid: 80,
		StartUnix: now.Add(-(1*time.Hour + 59*time.Minute)).Unix(), EndUnix: now.Add(time.Minute).Unix()}
	s.trusteeSettle(st2, now)
	if book2.Fill != 12 { // 1h × 25 × 50% = 12
		t.Fatalf("提前上线结算 = %d（应 12）", book2.Fill)
	}
	// 未起算（重启丢化身）：零结算、无退款。
	shadow3 := newShadow(t, s, "修炼人丁")
	trusteePlayer(t, s, shadow3)
	st3 := &shadow3.roleState
	st3.Offline.Trustee = &rolestate.OfflineTrustee{Hours: 2, Worth: 40, Ratio: 50, Paid: 80}
	s.trusteeSettle(st3, time.Now())
	if st3.NeiGong[0].Fill != 0 || !st3.Offline.Trustee.Settled {
		t.Fatal("未起算应零结算")
	}
}

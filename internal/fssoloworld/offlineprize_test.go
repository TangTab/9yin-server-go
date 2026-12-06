// offlineprize_test.go M5：结算折算、113 清单、824 逐项入账、818 当日奖励。
package fssoloworld

import (
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

func TestOfflineSettleThresholdAndRows(t *testing.T) {
	s, pl, _ := newOfflineTestPlayer(t, 240, "born04")
	now := time.Now()
	off := &rolestate.OfflineState{
		DownUnix: now.Add(30 * time.Minute).Unix(), // 不满门槛
		Points:   1234,
	}
	pl.roleState.Offline = off
	if s.offlineSettle(pl, now) {
		t.Fatal("不满 1 小时不应结算")
	}
	// 满 3 小时：修为 / 潜能 / 碎银 / 历练 ×3，打工钱一项。
	off.DownUnix = now.Add(-(3*time.Hour + time.Minute)).Unix()
	pl.roleState.JingMaiState.PowerLevel = 30
	if !s.offlineSettle(pl, now) {
		t.Fatal("满 3 小时应结算")
	}
	want := map[int]int64{
		offlinePrizeFaculty:  594 * 3,
		offlinePrizeHold:     415 * 3,
		offlinePrizeSuiYin:   5254 * 3,
		offlinePrizeLive:     3967 * 3,
		offlinePrizeJobMoney: 1234,
	}
	for id, amount := range want {
		if got := off.Prizes[id]; got != amount {
			t.Fatalf("prize %d = %d（应 %d）", id, got, amount)
		}
	}
	// 幂等：再次结算不折算。
	if s.offlineSettle(pl, now) {
		t.Fatal("待领未清不应重复折算")
	}
}

func TestOfflineSettleDailyAndAdventure(t *testing.T) {
	s, pl, _ := newOfflineTestPlayer(t, 241, "born04")
	now := time.Now()
	off := &rolestate.OfflineState{DownUnix: now.Add(-26 * time.Hour).Unix(), JobScene: 13}
	pl.roleState.Offline = off
	pl.roleState.JingMaiState.PowerLevel = 200
	s.offlineSettle(pl, now)
	if off.DailyPrize != 12195 {
		t.Fatalf("跨日当日奖励 = %d（应＝一小时碎银 12195）", off.DailyPrize)
	}
	if off.DailyDateUnix == 0 {
		t.Fatal("当日奖励应带日期")
	}
}

func TestOfflinePrizeClaim(t *testing.T) {
	s, pl, sink := newOfflineTestPlayer(t, 242, "born04")
	now := time.Now()
	off := &rolestate.OfflineState{DownUnix: now.Add(-2 * time.Hour).Unix(), Points: 4000, Douceur: 500}
	pl.roleState.Offline = off
	pl.roleState.JingMaiState.PowerLevel = 0
	if !s.offlineSettle(pl, now) {
		t.Fatal("应结算")
	}
	sink.reset()
	s.offlinePrizeList(pl, now)
	// 113 参数：date、offTime=2、cnt、每项三元（抽验打工钱项存在）。
	values := findOfflineCustom(t, sink, serverCustomShowOfflinePrize)
	if values == nil {
		t.Fatal("应发 113")
	}
	if values[2].i32 != 2 {
		t.Fatalf("offTime = %d", values[2].i32)
	}
	facultyBefore := pl.roleState.Faculty
	moneyBefore := pl.roleState.Money
	liveBefore := grooveTotal(pl)
	// 领修为。
	s.handleOfflinePrize(pl, offlineInbound(clientCustomGetOfflinePrize, offlinePrizeFaculty))
	if pl.roleState.Faculty != facultyBefore+409*2 {
		t.Fatalf("修为 = %d（应 +%d）", pl.roleState.Faculty, 409*2)
	}
	// 重复领：静默不重复。
	s.handleOfflinePrize(pl, offlineInbound(clientCustomGetOfflinePrize, offlinePrizeFaculty))
	if pl.roleState.Faculty != facultyBefore+409*2 {
		t.Fatal("重复领不应再入账")
	}
	// 领打工钱：入碎银＋清累积。
	s.handleOfflinePrize(pl, offlineInbound(clientCustomGetOfflinePrize, offlinePrizeJobMoney))
	if pl.roleState.Money != moneyBefore+4500 || off.Points != 0 || off.Douceur != 0 {
		t.Fatalf("打工钱入账异常: money=%d points=%d douceur=%d", pl.roleState.Money, off.Points, off.Douceur)
	}
	// 领历练：进槽。
	s.handleOfflinePrize(pl, offlineInbound(clientCustomGetOfflinePrize, offlinePrizeLive))
	if grooveTotal(pl) <= liveBefore {
		t.Fatal("历练应进槽")
	}
}

func TestOfflineDailyPrizeClaim(t *testing.T) {
	s, pl, _ := newOfflineTestPlayer(t, 243, "born04")
	now := time.Now()
	off := &rolestate.OfflineState{DownUnix: now.Add(-26 * time.Hour).Unix(), JobScene: 13}
	pl.roleState.Offline = off
	pl.roleState.JingMaiState.PowerLevel = 0
	s.offlineSettle(pl, now)
	money := pl.roleState.Money
	s.handleOfflineDailyPrize(pl)
	if pl.roleState.Money != money+383 {
		t.Fatalf("当日奖励 = %d（应 +383）", pl.roleState.Money-money)
	}
	if !off.DailyClaimed {
		t.Fatal("应标记已领")
	}
	// 再领：拒绝。
	money = pl.roleState.Money
	s.handleOfflineDailyPrize(pl)
	if pl.roleState.Money != money {
		t.Fatal("已领再领不应入账")
	}
}

func grooveTotal(pl *Player) int64 {
	total := int64(0)
	for i := 1; i <= grooveCount; i++ {
		total += int64(pl.roleState.LiveGrooves[i])
	}
	return total
}

// offlineInbound 构造单 int 参数的 C2S 消息（sitcrossMessage 同式）。
func offlineInbound(id int32, arg int32) entergen.CustomInbound {
	return entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: id}, {Type: 2, Int32: arg},
	}}
}

func TestOfflineClaimedResetPerCycle(t *testing.T) {
	s, pl, _ := newOfflineTestPlayer(t, 274, "born04")
	off := &rolestate.OfflineState{Prizes: map[int]int64{offlinePrizeFaculty: 100}}
	pl.roleState.Offline = off
	s.handleOfflinePrize(pl, offlineInbound(clientCustomGetOfflinePrize, offlinePrizeFaculty))
	if pl.roleState.Faculty != 100 {
		t.Fatalf("第一期应入账: %d", pl.roleState.Faculty)
	}
	// 新周期：Claimed 清、同号可再领（否则上一周期的已领清单把新周期拒掉）。
	off.ResetCycle(1, 2)
	off.Prizes = map[int]int64{offlinePrizeFaculty: 50}
	s.handleOfflinePrize(pl, offlineInbound(clientCustomGetOfflinePrize, offlinePrizeFaculty))
	if pl.roleState.Faculty != 150 {
		t.Fatalf("新周期同号应可领: %d", pl.roleState.Faculty)
	}
}

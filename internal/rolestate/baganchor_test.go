package rolestate

// baganchor_test.go 扩容锚点的算术（baganchor.go）：格位窗口（官服：扩展格 1
// 从 19 起、扩展格 2 从 55 起）、按天/按小时两种计时的剩余与到期、到点时刻
//（按天＝自 Begin 起每 60 秒推 LeftTime；按小时＝剩余整小时变化）、存档折算
//（离线不计时）、读档起算。

import "testing"

const hour = int64(3600)

func TestBagAnchorWindow(t *testing.T) {
	for _, want := range []struct{ slot, boost, begin, end int }{
		{1, 18, 19, 36}, {2, 18, 55, 72}, {1, 12, 19, 30}, {2, 36, 55, 90},
	} {
		a := BagAnchor{Slot: want.slot, Boost: want.boost}
		if a.BeginPos() != want.begin || a.EndPos() != want.end {
			t.Fatalf("格 %d +%d → %d..%d, want %d..%d", want.slot, want.boost, a.BeginPos(), a.EndPos(), want.begin, want.end)
		}
	}
	a := BagAnchor{Slot: 2, Boost: 18}
	if !a.Covers(55) || !a.Covers(72) || a.Covers(54) || a.Covers(73) {
		t.Fatal("Covers 应含 55..72 两端且不含 54/73")
	}
}

// 按天的包：剩余整小时、到期；到点＝自 Begin 起每 60 秒一次（官服建号-05-轻功
// 抓包：放置 +59.9s 推 LeftTime=2591940），到期时刻最后一次。
func TestBagAnchorDayTiming(t *testing.T) {
	begin := int64(1_000_000)
	a := BagAnchor{MaxHardiness: 720, ValidTime: 30, ValidType: 2, Begin: begin, Expires: begin + 30*86400}
	now := begin
	if got := a.Hardness(now); got != 720 || a.LeftSeconds(now) != 2592000 {
		t.Fatalf("刚放置应 Hardness=720、LeftTime=2592000: %d %d", a.Hardness(now), a.LeftSeconds(now))
	}
	if a.NextChange(now) != now+60 || a.Due(now) {
		t.Fatalf("放置当刻不到点、下一次在 +60s: next=+%d due=%t", a.NextChange(now)-now, a.Due(now))
	}
	now = begin + 60
	if !a.Due(now) || a.LeftSeconds(now) != 2591940 {
		t.Fatalf("放置 60 秒后应到点且 LeftTime=2591940: due=%t left=%d", a.Due(now), a.LeftSeconds(now))
	}
	now = begin + 29*86400 + 61 // 29 天零 61 秒
	if got := a.NextChange(now); got != now+59 {
		t.Fatalf("到点应落在 Begin+60k 上：+59，实得 +%d", got-now)
	}
	if got := a.Hardness(now); got != 24 {
		t.Fatalf("剩 23 小时 59 分 Hardness=%d, want 24（向上取整）", got)
	}
	if a.Expired(now) {
		t.Fatal("未到期不应判过期")
	}
	// 到期前不足 60 秒：最后一次就排在到期时刻；到期后不再排。
	now = a.Expires - 30
	if got := a.NextChange(now); got != a.Expires {
		t.Fatalf("到期前 30 秒的下一次应是到期时刻: 差 %d", got-a.Expires)
	}
	if !a.Due(a.Expires) || a.LeftSeconds(a.Expires) != 0 {
		t.Fatal("到期那一秒应到点并推 LeftTime=0")
	}
	if !a.Expired(a.Expires) || a.Hardness(a.Expires) != 0 || a.NextChange(a.Expires) != 0 || a.NextChange(a.Expires+99) != 0 {
		t.Fatalf("到期应判过期、Hardness 0、不再排期")
	}
}

func TestBagAnchorHourTimingCountsOnlineOnly(t *testing.T) {
	login := int64(2_000_000)
	// 存档形态：剩 164 小时整、未在计时。
	a := BagAnchor{MaxHardiness: 168, RemainSec: 164 * hour}
	if a.Hardness(login+999*hour) != 164 {
		t.Fatal("未起算（离线）时剩余不应随时间减少")
	}
	anchors := []BagAnchor{a}
	StartBagAnchorClocks(anchors, login)
	if anchors[0].CountSince != login {
		t.Fatalf("读档后应从登录时刻起算, CountSince=%d", anchors[0].CountSince)
	}
	// 在线 2 小时：剩 162 小时。
	if got := anchors[0].Hardness(login + 2*hour); got != 162 {
		t.Fatalf("在线 2 小时后 Hardness=%d, want 162", got)
	}
	// 存档折算：剩余折进 RemainSec、清计时起点；原行不动。
	folded := FoldBagAnchorsForSave(anchors, login+2*hour)
	if folded[0].RemainSec != 162*hour || folded[0].CountSince != 0 {
		t.Fatalf("存档形态应已折算且未在计时: %+v", folded[0])
	}
	if anchors[0].CountSince != login || anchors[0].RemainSec != 164*hour {
		t.Fatalf("折算不得改动内存里的原行: %+v", anchors[0])
	}
	// 离线 100 天后再读档：剩余不变，重新起算。
	relogin := login + 2*hour + 100*86400
	reloaded := []BagAnchor{folded[0]}
	StartBagAnchorClocks(reloaded, relogin) // 传临时切片不会回写：要用变量接
	if got := reloaded[0].Hardness(relogin + hour); got != 161 {
		t.Fatalf("离线时间不应计入：离线 100 天后在线 1 小时 Hardness=%d, want 161", got)
	}
	// 向上取整：最后不足一小时显示 1，真正到期才归 0（客户端以 Hardness<=0 判过期）。
	last := BagAnchor{MaxHardiness: 100, RemainSec: hour - 1, CountSince: relogin}
	if last.Hardness(relogin) != 1 || last.Hardness(relogin+hour-1) != 0 || !last.Expired(relogin+hour-1) {
		t.Fatalf("向上取整的末小时: h(0)=%d h(end)=%d", last.Hardness(relogin), last.Hardness(relogin+hour-1))
	}
	// 已过期的不重新起算。
	done := []BagAnchor{{MaxHardiness: 100, RemainSec: 0}}
	StartBagAnchorClocks(done, relogin)
	if !done[0].Expired(relogin) || done[0].CountSince != 0 {
		t.Fatalf("已过期的包不应起算: %+v", done[0])
	}
}

// 按小时的包到点＝剩余小时数（向上取整）变化，即剩余跌破整小时的那一刻：剩余
// r=k·3600+s 时再过 s 秒（恰好整小时时下一个边界在 +3600 秒）；到期那一秒也到点。
func TestBagAnchorHourNextChangeAndDue(t *testing.T) {
	now := int64(5_000_000)
	// 表 5 秒前起的：此刻剩 24 小时差 5 秒。
	exact := BagAnchor{MaxHardiness: 100, RemainSec: 24 * hour, CountSince: now - 5}
	if got := exact.NextChange(now); got != now+3595 {
		t.Fatalf("剩 24 小时差 5 秒：下一个边界（跌破 24 小时）在 +3595 秒，实得 +%d", got-now)
	}
	if exact.Due(now) || !exact.Due(now+3595) {
		t.Fatalf("当刻不到点、跌破 24 小时那一秒到点: due(now)=%t due(now+3595)=%t", exact.Due(now), exact.Due(now+3595))
	}
	if got := exact.Hardness(now + 3594); got != 24 {
		t.Fatalf("还差 1 秒到边界 Hardness=%d, want 24（向上取整）", got)
	}
	if got := exact.Hardness(now + 3595); got != 23 {
		t.Fatalf("边界那一秒 Hardness=%d, want 23", got)
	}
	// 表刚起、剩余恰为整数小时：从这一秒起的下一个边界在整小时后（不会当下就再推一次）。
	fresh := BagAnchor{MaxHardiness: 100, RemainSec: 24 * hour, CountSince: now}
	if got := fresh.NextChange(now); got != now+3600 {
		t.Fatalf("恰好整小时起表：下一个边界在 +3600 秒，实得 +%d", got-now)
	}
	// 到期那一秒：推最后的 Hardness=0（剩 1 秒的包下一秒到期）。
	last := BagAnchor{MaxHardiness: 100, RemainSec: 1, CountSince: now}
	if last.Due(now) || !last.Due(now+1) || last.Hardness(now+1) != 0 || !last.Expired(now+1) {
		t.Fatalf("到期那一秒应到点且 Hardness=0: due(now)=%t due(now+1)=%t h(now+1)=%d", last.Due(now), last.Due(now+1), last.Hardness(now+1))
	}
	partial := BagAnchor{MaxHardiness: 100, RemainSec: 2*hour + 600, CountSince: now}
	if got := partial.NextChange(now); got != now+600 {
		t.Fatalf("剩 2 小时余 600 秒：下一次变化在 +600 秒，实得 +%d", got-now)
	}
	if partial.Hardness(now) != 3 || partial.Hardness(now+600) != 2 {
		t.Fatalf("2 小时余应显示 3、跌破 2 小时那一秒显示 2: %d %d", partial.Hardness(now), partial.Hardness(now+600))
	}
	// 停表 / 已过期 / 不计时：无到点。
	for _, a := range []BagAnchor{
		{MaxHardiness: 168, RemainSec: 3 * hour},
		{MaxHardiness: 168, RemainSec: 5, CountSince: now - 10},
		{},
	} {
		if a.NextChange(now) != 0 || a.Due(now) {
			t.Fatalf("不应有到点: %+v", a)
		}
	}
	// 全集里最早的到点。
	anchors := []BagAnchor{
		{MaxHardiness: 168, RemainSec: 3 * hour},                                             // 停表
		{MaxHardiness: 168, RemainSec: 2*hour + 600, CountSince: now},                        // +601
		{MaxHardiness: 720, ValidTime: 30, ValidType: 2, Begin: now, Expires: now + 40*hour}, // +60
	}
	if got := NextBagAnchorChange(anchors, now); got != now+60 {
		t.Fatalf("最早的到点应是 now+60，实得 +%d", got-now)
	}
}

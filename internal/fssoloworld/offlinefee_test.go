// offlinefee_test.go M6：816 校验链／扣钱／冷却／回礼 117、817 兑现、回礼池回落。
package fssoloworld

import (
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// feeInbound 构造 C2S 816 [目标名, 档, 名义]。
func feeInbound(name string, tier, feeType int32) entergen.CustomInbound {
	return entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: clientCustomOfflineInteract},
		{Type: 6, Text: name},
		{Type: 2, Int32: tier},
		{Type: 2, Int32: feeType},
	}}
}

// armFeeShadow 建一个在场化身并登记（打赏目标；born04 → LX_001_001，FeeType=1）。
func armFeeShadow(t *testing.T, s *Server, name string) *Player {
	t.Helper()
	shadow := newShadow(t, s, name)
	if !s.shadowArmJob(shadow) {
		t.Fatalf("%s 应可选活", name)
	}
	s.offline.shadows[name] = shadow
	t.Cleanup(func() { delete(s.offline.shadows, name) })
	return shadow
}

// pool1Gifts 夹具池 "1"（offline_interact_item.ini [1]）的 item→price。
var pool1Gifts = map[string]int64{
	"yaopin_10100": 38,
	"yaopin_10200": 92,
	"yaopin_10300": 231,
	"yaopin_00100": 387,
}

func TestOfflineInteractChain(t *testing.T) {
	s, pl, sink := newOfflineTestPlayer(t, 250, "born04")
	pl.Name = "打赏人甲"
	shadow := armFeeShadow(t, s, "打赏对象")
	off := shadow.roleState.Offline
	pl.roleState.Money = 500000
	sink.reset()
	s.handleOfflineInteract(pl, feeInbound("打赏对象", 0, 1))
	if pl.roleState.Money != 500000-100 {
		t.Fatalf("碎银 = %d（应 -100）", pl.roleState.Money)
	}
	if off.Douceur != 100 {
		t.Fatalf("打赏所得 = %d", off.Douceur)
	}
	if time.Now().Add(9*time.Minute).Unix() > off.FeeCoolUntil {
		t.Fatal("应进入约 10 分钟冷却")
	}
	if len(off.InteractLog) != 1 {
		t.Fatalf("交互记录 = %d 条", len(off.InteractLog))
	}
	entry := off.InteractLog[0]
	if entry.ID != "1" || entry.Text != "desc_interact_free_1" || entry.Name != "打赏人甲" {
		t.Fatalf("交互记录 = %+v", entry)
	}
	// 117 回礼窗：白送（1，价 0）/ 低价（2，价＝池行价）。
	values := findOfflineCustom(t, sink, serverCustomOfflineFeePrize)
	if values == nil {
		t.Fatal("应发 117")
	}
	if len(values) < 8 {
		t.Fatalf("117 参数数 = %d", len(values))
	}
	gift := values[2].text
	price, known := pool1Gifts[gift]
	if !known {
		t.Fatalf("回礼 %s 不在池 1", gift)
	}
	free := values[1].i32 == offlineGiftFree
	if free && values[5].i32 != 0 {
		t.Fatalf("白送应价 0: %d", values[5].i32)
	}
	if !free && values[1].i32 != offlineGiftPay {
		t.Fatalf("回礼型 = %d", values[1].i32)
	}
	if !free && int64(values[5].i32) != price {
		t.Fatalf("低价应价 %d: %d", price, values[5].i32)
	}
	if values[6].text != "打赏对象" {
		t.Fatalf("117 来源名 = %s", values[6].text)
	}
	// 会话挂起待答复，与 117 一致。
	if pl.offlineOffer == nil || pl.offlineOffer.item != gift || pl.offlineOffer.shadow != "打赏对象" {
		t.Fatalf("offer = %+v", pl.offlineOffer)
	}
	if pl.offlineOffer.free != free {
		t.Fatal("offer 白送位与 117 不一致")
	}

	// 冷却内再打赏：拒绝＋m1 文案，不动钱。
	sink.reset()
	money := pl.roleState.Money
	s.handleOfflineInteract(pl, feeInbound("打赏对象", 0, 1))
	if pl.roleState.Money != money {
		t.Fatal("冷却内不应扣钱")
	}
	deny := findOfflineCustom(t, sink, 1)
	if deny == nil || len(deny) < 3 || deny[2].text != "desc_buf_offline_fee_cd_0" {
		t.Fatalf("冷却拒绝应发 m1 文案: %+v", deny)
	}
}

func TestOfflineInteractValidation(t *testing.T) {
	s, pl, sink := newOfflineTestPlayer(t, 251, "born04")
	shadow := armFeeShadow(t, s, "校验对象")
	pl.roleState.Money = 500000
	cases := []struct {
		name    string
		message entergen.CustomInbound
	}{
		{"名义不符", feeInbound("校验对象", 0, 2)},  // LX_001_001 FeeType=1
		{"档越界", feeInbound("校验对象", 9, 1)},   // 0..8
		{"目标不在场", feeInbound("查无此人", 0, 1)}, // 静默
		{"参数不足", entergen.CustomInbound{Values: []entergen.CustomInboundValue{
			{Type: 2, Int32: clientCustomOfflineInteract}, {Type: 6, Text: "校验对象"},
		}}},
	}
	for _, tc := range cases {
		sink.reset()
		s.handleOfflineInteract(pl, tc.message)
		if pl.roleState.Money != 500000 {
			t.Fatalf("%s 不应扣钱", tc.name)
		}
		if findOfflineCustom(t, sink, serverCustomOfflineFeePrize) != nil {
			t.Fatalf("%s 不应发 117", tc.name)
		}
	}
	// 实力门槛：PL=0 只开前两档（tier+1)*10 ≤ PL+10）。
	sink.reset()
	s.handleOfflineInteract(pl, feeInbound("校验对象", 8, 1))
	if pl.roleState.Money != 500000 {
		t.Fatal("实力不够的高档不应扣钱")
	}
	// 离线修炼态不可打赏。
	shadow.roleState.Offline.Trustee = &rolestate.OfflineTrustee{}
	sink.reset()
	s.handleOfflineInteract(pl, feeInbound("校验对象", 0, 1))
	if pl.roleState.Money != 500000 {
		t.Fatal("修炼态不应可打赏")
	}
}

func TestOfflineFeePrizeClaim(t *testing.T) {
	s, pl, sink := newOfflineTestPlayer(t, 252, "born04")
	pl.roleState.Money = 100
	// 白送：直接入包。
	pl.offlineOffer = &offlineOffer{item: "yaopin_10100", num: 5, free: true,
		until: time.Now().Add(time.Minute), shadow: "打赏对象"}
	sink.reset()
	s.handleOfflineFeePrize(pl)
	if pl.roleState.Money != 100 {
		t.Fatalf("白送不应扣钱: %d", pl.roleState.Money)
	}
	if n := feeBagCount(pl, "yaopin_10100"); n != 5 {
		t.Fatalf("入包 = %d（应 5）", n)
	}
	if pl.offlineOffer != nil {
		t.Fatal("offer 应清")
	}
	// 低价卖：扣价入包。
	pl.offlineOffer = &offlineOffer{item: "yaopin_10200", num: 5, price: 92,
		until: time.Now().Add(time.Minute), shadow: "打赏对象"}
	s.handleOfflineFeePrize(pl)
	if pl.roleState.Money != 100-92 {
		t.Fatalf("低价应扣 92: %d", pl.roleState.Money)
	}
	if n := feeBagCount(pl, "yaopin_10200"); n != 5 {
		t.Fatalf("入包 = %d（应 5）", n)
	}
	// 钱不够：放弃，offer 清空可重新打赏。
	pl.offlineOffer = &offlineOffer{item: "yaopin_10300", num: 5, price: 231,
		until: time.Now().Add(time.Minute), shadow: "打赏对象"}
	pl.roleState.Money = 100
	s.handleOfflineFeePrize(pl)
	if pl.roleState.Money != 100 || feeBagCount(pl, "yaopin_10300") != 0 {
		t.Fatal("钱不够不应入包")
	}
	// 过期：不兑现。
	pl.offlineOffer = &offlineOffer{item: "yaopin_10100", num: 5, free: true,
		until: time.Now().Add(-time.Second), shadow: "打赏对象"}
	sink.reset()
	s.handleOfflineFeePrize(pl)
	if feeBagCount(pl, "yaopin_10100") != 5 || findOfflineCustom(t, sink, serverCustomOfflineFeePrize) != nil {
		t.Fatal("过期 offer 不应兑现")
	}
}

// feeBagCount 背包里某物的总数（与 clonereward_test 的 bagCount 不同物）。
func feeBagCount(pl *Player, configID string) int {
	total := 0
	for _, item := range pl.roleState.BagItems {
		if item.ConfigID == configID {
			total += item.Amount
		}
	}
	return total
}

func TestOfflineRollGiftFallback(t *testing.T) {
	s, _, _ := newOfflineTestPlayer(t, 253, "born04")
	catalog := s.offlineCatalogOf()
	now := time.Now()
	// 夹具只有池 1 / 2 / 13：组 3 / 4 缺节回落 "2"（数量 25 是池 2 的标志）。
	for _, spr := range []int{3, 4, 0, 9} {
		gift, ok := offlineRollGift(catalog, spr, now)
		if !ok {
			t.Fatalf("组 %d 应回落有礼", spr)
		}
		if gift.Count != 25 {
			t.Fatalf("组 %d 回落池 = %s×%d（应池 2）", spr, gift.Item, gift.Count)
		}
	}
}

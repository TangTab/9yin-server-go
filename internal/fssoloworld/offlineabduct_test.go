// offlineabduct_test.go M9：迷药使用→携带、就近贩卖→卖身为奴、
// 821 赎身（自赎 / 帮赎）、822 放弃、ShadowInfo.IsAbducted。
package fssoloworld

import (
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// useInbound 构造 C2S 31 [31, view, slot, count]。
func useInbound(view, slot int32) entergen.CustomInbound {
	return entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: 31}, {Type: 2, Int32: view},
		{Type: 2, Int32: slot}, {Type: 2, Int32: 1},
	}}
}

// giveMiyao 塞一件迷药进包（第 1 页），返回栏位。
func giveMiyao(t *testing.T, s *Server, pl *Player, configID string) int32 {
	t.Helper()
	item, _, err := s.grantBagItem(pl, configID, 1, 1)
	if err != nil {
		t.Fatalf("迷药入包: %v", err)
	}
	return int32(item.Slot)
}

// selectShadow 把化身的对象号设为绑匪选靶（msg431 等效）。
func selectShadow(pl *Player, shadow *Player) {
	id := shadow.wireIdent()
	pl.combat.mu.Lock()
	pl.combat.selected = uint64(id.objectID) | uint64(id.ownerID)<<32
	pl.combat.mu.Unlock()
}

func TestAbductUseAndCarry(t *testing.T) {
	s, pl, _ := newOfflineTestPlayer(t, 270, "born04")
	pl.Name = "绑匪甲"
	shadow := armFeeShadow(t, s, "猎物乙") // born04 → LX_001_001
	slot := giveMiyao(t, s, pl, "offitem_miyao05")
	view := int32(2)
	// 没选靶：静默，不扣件。
	s.handleUseItem(pl, useInbound(view, slot))
	if pl.offlineCarry != "" || feeBagCount(pl, "offitem_miyao05") != 1 {
		t.Fatal("没选靶不应消耗")
	}
	// 档位不够（PL=0 时 1 档也够 0<20——用已绑状态覆盖档位路径见下）；
	// 先验证成功路径：5 档对 PL 0。
	selectShadow(pl, shadow)
	s.handleUseItem(pl, useInbound(view, slot))
	off := shadow.roleState.Offline
	if !off.Abducted || off.AbductorBy != "绑匪甲" || pl.offlineCarry != "猎物乙" {
		t.Fatalf("绑架失败: abducted=%v by=%s carry=%s", off.Abducted, off.AbductorBy, pl.offlineCarry)
	}
	if feeBagCount(pl, "offitem_miyao05") != 0 {
		t.Fatal("迷药应消耗")
	}
	if len(off.InteractLog) == 0 || off.InteractLog[len(off.InteractLog)-1].ID != "abduct" {
		t.Fatalf("交互记录 = %+v", off.InteractLog)
	}
	// ShadowInfo 带 IsAbducted（0x28 / 0x0D 的值源）。
	if info := s.shadowInfoOf(shadow); info.IsAbducted != 1 {
		t.Fatalf("ShadowInfo.IsAbducted = %d", info.IsAbducted)
	}
	// 档位不够：低档对高实力目标拒绝。
	shadow2 := armFeeShadow(t, s, "猎物丙")
	shadow2.roleState.JingMaiState.PowerLevel = 50
	slot2 := giveMiyao(t, s, pl, "offitem_miyao01")
	selectShadow(pl, shadow2)
	s.handleUseItem(pl, useInbound(view, slot2))
	if shadow2.roleState.Offline.Abducted || pl.offlineCarry != "猎物乙" {
		t.Fatal("档位不够不应得手")
	}
	if feeBagCount(pl, "offitem_miyao01") != 1 {
		t.Fatal("档位不够不消耗（防试档）")
	}
}

func TestAbductSaleAndSlave(t *testing.T) {
	s, pl, _ := newOfflineTestPlayer(t, 271, "born04")
	pl.Name = "绑匪乙"
	shadow := armFeeShadow(t, s, "猎物丁")
	slot := giveMiyao(t, s, pl, "offitem_miyao05")
	selectShadow(pl, shadow)
	s.handleUseItem(pl, useInbound(2, slot))
	money := pl.roleState.Money
	// 远处：不成交。
	pl.roleState.Position = [4]float64{100, 157, 100, 0}
	s.offlineAbductSaleCheck(pl)
	if pl.roleState.Money != money || pl.offlineCarry == "" {
		t.Fatal("远离买家不应成交")
	}
	// 夹具买家 AbductNpc01（场景 1，431/157/25.5）就近：成交。
	pl.roleState.Position = [4]float64{431.5, 157.0, 26.0, 0}
	s.offlineAbductSaleCheck(pl)
	off := shadow.roleState.Offline
	if pl.offlineCarry != "" {
		t.Fatal("成交后应清携带")
	}
	if pl.roleState.Money != money+10000 { // PL=0 档 AbductSale=10000
		t.Fatalf("贩卖所得 = %d（应 +10000）", pl.roleState.Money-money)
	}
	if !off.Abducted || off.SoldJobID != "LX_001_020" {
		t.Fatalf("卖身为奴 = %+v", off)
	}
	// 下次换活走奴工：shadowArmJob 优先 SoldJobID。
	if !s.shadowArmJob(shadow) {
		t.Fatal("奴工换活失败")
	}
	if shadow.roleState.Offline.JobID != "LX_001_020" {
		t.Fatalf("奴工活 = %s（应 LX_001_020）", shadow.roleState.Offline.JobID)
	}
}

func TestOfflineSetFreeAndGiveup(t *testing.T) {
	s, pl, sink := newOfflineTestPlayer(t, 272, "born04")
	pl.Name = "侠士甲"
	pl.roleState.Money = 200000
	// 自赎：被卖身的玩家上线后 821 [2, ""]。
	pl.roleState.Offline = &rolestate.OfflineState{Abducted: true, SoldJobID: "LX_001_020"}
	setFreeInbound := entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: clientCustomOfflineSetFree}, {Type: 2, Int32: 2},
		{Type: 6, Text: ""},
	}}
	s.handleOfflineSetFree(pl, setFreeInbound)
	off := pl.roleState.Offline
	if off.Abducted || off.SoldJobID != "" || pl.roleState.Money != 200000-100 {
		t.Fatalf("自赎失败: %+v money=%d", off, pl.roleState.Money)
	}
	// 帮赎：离线化身（FreePay 按 PL 档；PL=0 → 100）。
	shadow := armFeeShadow(t, s, "被绑人戊")
	soff := shadow.roleState.Offline
	soff.Abducted, soff.SoldJobID, soff.AbductorBy = true, "LX_001_020", "绑匪丙"
	sink.reset()
	s.handleOfflineSetFree(pl, entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: clientCustomOfflineSetFree}, {Type: 2, Int32: 1},
		{Type: 6, Text: "被绑人戊"},
	}})
	if soff.Abducted || soff.SoldJobID != "" {
		t.Fatalf("帮赎失败: %+v", soff)
	}
	if pl.roleState.Money != 200000-200 {
		t.Fatalf("帮赎扣款 = %d", pl.roleState.Money)
	}
	// 822 放弃：目标自由、携带清空。
	pl.offlineCarry = "猎物己"
	shadow2 := armFeeShadow(t, s, "猎物己")
	shadow2.roleState.Offline.Abducted = true
	s.handleGiveupAbduct(pl)
	if pl.offlineCarry != "" || shadow2.roleState.Offline.Abducted {
		t.Fatal("放弃后目标应自由")
	}
}

func TestOfflineCarrierLeaveReleases(t *testing.T) {
	s, pl, _ := newOfflineTestPlayer(t, 273, "born04")
	pl.Name = "绑匪丁"
	shadow := armFeeShadow(t, s, "人质庚")
	slot := giveMiyao(t, s, pl, "offitem_miyao05")
	selectShadow(pl, shadow)
	s.handleUseItem(pl, useInbound(2, slot))
	if !shadow.roleState.Offline.Abducted {
		t.Fatal("应绑到")
	}
	// 绑匪掉线（playerLeave 全链）：携带清空＋人质释放。
	s.playerLeave(pl)
	if pl.offlineCarry != "" {
		t.Fatal("掉线应清携带")
	}
	if shadow.roleState.Offline.Abducted {
		t.Fatal("绑匪掉线应释放人质")
	}
	// 已卖身的（SoldJobID 非空）不是携带态：掉线释放不动它。
	sold := armFeeShadow(t, s, "奴工辛")
	sold.roleState.Offline.Abducted, sold.roleState.Offline.SoldJobID = true, "LX_001_020"
	pl.offlineCarry = "奴工辛"
	s.offlineReleaseCarry(pl)
	if !sold.roleState.Offline.Abducted || sold.roleState.Offline.SoldJobID == "" {
		t.Fatal("卖身态不应被携带释放清掉")
	}
}

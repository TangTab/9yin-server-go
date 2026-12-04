package fssoloworld

// vip_test.go 名俊/精修面回归（设计书 §六、§八）：玩家名俊转化无损、
// gm vip 读/设/关、名俊卡使用链（msg31 分流 → 扣件 + 行重推）、DIBAO
// 非名俊门。套装尾段（692）见 attire_test.go。

import (
	"encoding/binary"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// TestConvertLivepointPlayerVip 玩家名俊在期 → 无损（env 未开也生效）；
// 过期回落普通档 70/30。
func TestConvertLivepointPlayerVip(t *testing.T) {
	st := &rolestate.RoleState{}
	st.LiveGrooves[1] = 1000
	st.VipAddDays(rolestate.VipTypeNormal, 30, time.Now())
	convertLivepoint(st)
	if st.Faculty != 10 || st.HoldFaculty != 0 {
		t.Fatalf("名俊在期 Faculty=%d Hold=%d, want 10/0", st.Faculty, st.HoldFaculty)
	}
	// 关闭后回落 70/30。
	st2 := &rolestate.RoleState{}
	st2.LiveGrooves[1] = 1000
	st2.VipAddDays(rolestate.VipTypeNormal, 30, time.Now())
	st2.VipOff(rolestate.VipTypeNormal)
	convertLivepoint(st2)
	if st2.Faculty != 7 || st2.HoldFaculty != 3 {
		t.Fatalf("关闭后 Faculty=%d Hold=%d, want 7/3", st2.Faculty, st2.HoldFaculty)
	}
}

// TestGMVipCommand gm vip 读数 / 开启 / 关闭（行协议应答）。
func TestGMVipCommand(t *testing.T) {
	s, pl := newFacultyFixture(t)
	ask := func(fields ...string) string {
		t.Helper()
		nc, peer := net.Pipe()
		defer peer.Close()
		var sb strings.Builder
		done := make(chan struct{})
		go func() {
			io.Copy(&sb, peer)
			close(done)
		}()
		go func() {
			s.gmVipCommand(nc, pl, "测试侠", fields)
			nc.Close() // 写端关闭 → 读端 EOF，io.Copy 返回后再取串（happens-after）
		}()
		<-done
		return sb.String()
	}
	// 读数：两型未开启。
	if out := ask(); !strings.Contains(out, "名俊:未开启") || !strings.Contains(out, "精修:未开启") {
		t.Fatalf("读数=%q", out)
	}
	// 开启名俊 30 天（fields 与 echo 分发同形：[vip, who, 型, 天数]）。
	out := ask("vip", "测试侠", "mingjun", "30")
	if !strings.Contains(out, "名俊 +30 天") || !strings.Contains(out, "到期 ") {
		t.Fatalf("开启应答=%q", out)
	}
	if !pl.roleState.VipActive(rolestate.VipTypeNormal) {
		t.Fatal("名俊应在期")
	}
	if pl.roleState.VipActive(rolestate.VipTypeJingXiu) {
		t.Fatal("精修不应被带上")
	}
	// 用法错。
	if out := ask("vip", "测试侠", "tao", "30"); !strings.Contains(out, "usage") {
		t.Fatalf("未知型应回用法：%q", out)
	}
	if out := ask("vip", "测试侠", "mingjun", "0"); !strings.Contains(out, "usage") {
		t.Fatalf("天数 0 应回用法：%q", out)
	}
	// 关闭：end 清零累计保留。
	out = ask("vip", "测试侠", "jingxiu", "7")
	if !strings.Contains(out, "精修 +7 天") {
		t.Fatalf("精修开启应答=%q", out)
	}
	out = ask("vip", "测试侠", "jingxiu", "off")
	if !strings.Contains(out, "已关闭") || !strings.Contains(out, "604800") {
		t.Fatalf("关闭应答=%q", out)
	}
	if pl.roleState.VipEnd[rolestate.VipTypeJingXiu] != 0 ||
		pl.roleState.VipTotal[rolestate.VipTypeJingXiu] != 7*86400 {
		t.Fatalf("关闭后 end=%d total=%d", pl.roleState.VipEnd[rolestate.VipTypeJingXiu],
			pl.roleState.VipTotal[rolestate.VipTypeJingXiu])
	}
}

// vipRowFramesOf 数捕获帧里 vip_info_rec 的 0x11/0x12 帧数（行重推验证）。
func vipRowFramesOf(frames [][]byte) int {
	rec := clientdata.MustRecordIndexByName("vip_info_rec")
	n := 0
	for _, f := range frames {
		if (f[0] == 0x11 || f[0] == 0x12) && binary.LittleEndian.Uint16(f[10:12]) == rec {
			n++
		}
	}
	return n
}

// TestVipCardUse 名俊卡使用：msg31 分流（无目录行物品）→ 扣件 + 加天数 +
// vip_info_rec 行重推（倒序删 2 + 批量加 1）。
func TestVipCardUse(t *testing.T) {
	s, pl := newFacultyFixture(t)
	st := &pl.roleState
	st.BagItems = []rolestate.BagItem{
		{Slot: 5, ConfigID: "card_item_001", ItemType: 0, ViewID: 1, Amount: 2, MaxAmount: 10, Seq: 1},
	}
	frames := captureFrames(t)
	s.dispatchCustom(pl, useMsg(2, 5, 1))
	got := *frames
	if days := vipCardDays["card_item_001"]; days != 30 {
		t.Fatalf("夹具卡天数=%d", days)
	}
	if !st.VipActive(rolestate.VipTypeNormal) {
		t.Fatalf("使用后名俊应在期 end=%d", st.VipEnd[rolestate.VipTypeNormal])
	}
	if st.VipTotal[rolestate.VipTypeNormal] != 30*86400 {
		t.Fatalf("累计=%d", st.VipTotal[rolestate.VipTypeNormal])
	}
	if len(st.BagItems) != 1 || st.BagItems[0].Amount != 1 {
		t.Fatalf("应扣 1 件余 1：bag=%+v", st.BagItems)
	}
	if n := vipRowFramesOf(got); n != 3 { // 0x12×2 删 + 0x11×1 加
		t.Fatalf("vip 行重推帧数=%d want 3: ops=% x", n, opOf(got))
	}
	// 第二张：续期 30 天（累计 60 天）、余量删净行。
	*frames = nil
	s.dispatchCustom(pl, useMsg(2, 5, 1))
	if st.VipTotal[rolestate.VipTypeNormal] != 60*86400 || len(st.BagItems) != 0 {
		t.Fatalf("第二张应累计 60 天并删净行：total=%d bag=%d",
			st.VipTotal[rolestate.VipTypeNormal], len(st.BagItems))
	}
}

// TestVipCardDibaoGate 御赐名俊腰牌：官方描述「只有非江湖名俊才可右击使用」
// ——已名俊静默拒（不扣件不加天）；非名俊照常。
func TestVipCardDibaoGate(t *testing.T) {
	s, pl := newFacultyFixture(t)
	st := &pl.roleState
	st.BagItems = []rolestate.BagItem{
		{Slot: 5, ConfigID: vipCardDibao, ViewID: 1, Amount: 1, Seq: 1},
	}
	st.VipAddDays(rolestate.VipTypeNormal, 30, time.Now())
	before := st.VipEnd[rolestate.VipTypeNormal]
	frames := captureFrames(t)
	s.dispatchCustom(pl, useMsg(2, 5, 1))
	if extra := *frames; len(extra) != 0 {
		t.Fatalf("已名俊用 DIBAO 应静默零帧：% x", extra)
	}
	if len(st.BagItems) != 1 || st.VipEnd[rolestate.VipTypeNormal] != before {
		t.Fatalf("不应扣件不应加天：bag=%d end=%d（before=%d）", len(st.BagItems), st.VipEnd[rolestate.VipTypeNormal], before)
	}
	// 非名俊：照常受理（+7 天）。
	st.VipOff(rolestate.VipTypeNormal)
	*frames = nil
	s.dispatchCustom(pl, useMsg(2, 5, 1))
	if !st.VipActive(rolestate.VipTypeNormal) || len(st.BagItems) != 0 || vipRowFramesOf(*frames) != 3 {
		t.Fatalf("非名俊用 DIBAO 应受理：end=%d bag=%d", st.VipEnd[rolestate.VipTypeNormal], len(st.BagItems))
	}
}

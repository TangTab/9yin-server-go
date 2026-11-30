package fssoloworld

// 身份（Origin）链单测：702 领奖（物品+称号一次、PrizeGranted 幂等）、
// 705 领身份帧族、706 整表重放、784→640 乱斗门、登录补全激活、RST1 往返。
// 目录/领奖表走 testdata b 层 rep（b002 origin.ini/prize 表——服务端数据）。

import (
	"encoding/binary"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// originRowFrameOf 统计 0x11 单列 int32 记录行帧（origin 四表）。
func originRowFramesOf(frames [][]byte) map[uint16]int {
	out := map[uint16]int{}
	for _, f := range frames {
		if f[0] == 0x11 {
			out[recordIndexOf(f)]++
		}
	}
	return out
}

// keyedRouteOf 找字符串路由帧（0x1E 首值 type6 键名）。
func keyedRouteOf(frames [][]byte, key string) bool {
	for _, f := range frames {
		if f[0] != 0x1E || len(f) < 8 || f[3] != 6 {
			continue
		}
		n := int(binary.LittleEndian.Uint32(f[4:8]))
		if len(f) >= 8+n && string(f[8:8+n-1]) == key {
			return true
		}
	}
	return false
}

// TestOriginGetPrizeBagFullAtomic 背包满整单不发：不置 PrizeGranted、不落
// 称号/声望（腾位后重试全额到账——持久化口径：领奖位图只记「发齐」）。
func TestOriginGetPrizeBagFullAtomic(t *testing.T) {
	s, pl := newCustomTestServer(t)
	frames := captureFrames(t)
	// 塞满 wumenpai01 实际落包的分类页（目录条目带页标；一件一行，90 格
	// 全占即预检失败）。
	view := s.prizeItemViewID("wumenpai01")
	for slot := 1; slot <= 90; slot++ {
		pl.roleState.BagItems = append(pl.roleState.BagItems, rolestate.BagItem{
			Slot: slot, ConfigID: "filler", ViewID: view, Amount: 1,
		})
	}

	s.handleOriginGetPrizeCustom(pl, customMsg(clientCustomGetOriginPrize, customInt(1401)))

	if intSetHas(pl.roleState.OriginPrized, 1401) {
		t.Fatal("bag full must not mark prized")
	}
	if len(pl.roleState.Titles) != 0 || len(pl.roleState.Reputes) != 0 {
		t.Fatalf("bag full must grant nothing: titles=%d reputes=%d",
			len(pl.roleState.Titles), len(pl.roleState.Reputes))
	}
	if rowFrames := originRowFramesOf(*frames); len(rowFrames) != 0 {
		t.Fatalf("bag full pushed record frames %v", rowFrames)
	}
	if keyedRouteOf(*frames, "refresh_origin_condition") {
		t.Fatal("bag full must not reply refresh route（保持可重试）")
	}
	bags := 0
	for _, f := range *frames {
		if f[0] == 0x18 || f[0] == 0x19 {
			bags++
		}
	}
	if bags != 0 {
		t.Fatalf("bag full pushed %d bag frames", bags)
	}

	// 腾一格重试：整单全额到账并置位（wumenpai01 = 尾行）。
	pl.roleState.BagItems = pl.roleState.BagItems[:89]
	*frames = nil
	s.handleOriginGetPrizeCustom(pl, customMsg(clientCustomGetOriginPrize, customInt(1401)))
	tail := pl.roleState.BagItems[len(pl.roleState.BagItems)-1]
	if !intSetHas(pl.roleState.OriginPrized, 1401) || len(pl.roleState.Titles) != 1 || tail.ConfigID != "wumenpai01" {
		t.Fatalf("retry after free: prized=%v titles=%d bag tail=%+v",
			pl.roleState.OriginPrized, len(pl.roleState.Titles), tail)
	}
}

// TestOriginGetPrizeGrantsOnce 702 领奖：1401 单（wumenpai01×1 + 称号 1401）
// 全发、PrizeGranted 置位；重复 702 只回 refresh_origin_condition，零重发。
func TestOriginGetPrizeGrantsOnce(t *testing.T) {
	s, pl := newCustomTestServer(t)
	frames := captureFrames(t)

	s.handleOriginGetPrizeCustom(pl, customMsg(clientCustomGetOriginPrize, customInt(1401)))

	if len(pl.roleState.BagItems) != 1 || pl.roleState.BagItems[0].ConfigID != "wumenpai01" ||
		pl.roleState.BagItems[0].Amount != 1 {
		t.Fatalf("bag not granted: %+v", pl.roleState.BagItems)
	}
	if len(pl.roleState.Titles) != 1 || pl.roleState.Titles[0].ID != 1401 {
		t.Fatalf("title not granted: %+v", pl.roleState.Titles)
	}
	if !intSetHas(pl.roleState.OriginPrized, 1401) {
		t.Fatalf("prized not marked: %v", pl.roleState.OriginPrized)
	}
	rowFrames := originRowFramesOf(*frames)
	if rowFrames[entergen.RecordOriginPrized] != 1 {
		t.Fatalf("prized row frames = %d, want 1", rowFrames[entergen.RecordOriginPrized])
	}
	if !keyedRouteOf(*frames, "refresh_origin_condition") {
		t.Fatal("refresh_origin_condition route missing")
	}

	// 幂等：重复 702 只回条件刷新，物品/称号/位图行零重发。
	*frames = nil
	s.handleOriginGetPrizeCustom(pl, customMsg(clientCustomGetOriginPrize, customInt(1401)))
	if len(pl.roleState.BagItems) != 1 || len(pl.roleState.Titles) != 1 {
		t.Fatalf("double grant: bag=%d titles=%d", len(pl.roleState.BagItems), len(pl.roleState.Titles))
	}
	if rowFrames := originRowFramesOf(*frames); len(rowFrames) != 0 {
		t.Fatalf("idempotent 702 pushed record frames %v", rowFrames)
	}
	if !keyedRouteOf(*frames, "refresh_origin_condition") {
		t.Fatal("idempotent 702 should still reply refresh_origin_condition")
	}
}

// TestOriginGetCustom 705 领身份：激活+已领置位；get_origin_succeed 路由 +
// m1 11812 + Active/Notify/Completed 三行重写；不发奖（无物品/称号/Prized）。
func TestOriginGetCustom(t *testing.T) {
	s, pl := newCustomTestServer(t)
	frames := captureFrames(t)

	s.handleOriginGetCustom(pl, customMsg(clientCustomGetOrigin, customInt(1401)))

	if !intSetHas(pl.roleState.OriginActivated, 1401) || !intSetHas(pl.roleState.OriginGotten, 1401) {
		t.Fatalf("state: activated=%v gotten=%v", pl.roleState.OriginActivated, pl.roleState.OriginGotten)
	}
	if !keyedRouteOf(*frames, "get_origin_succeed") {
		t.Fatal("get_origin_succeed route missing")
	}
	// m1 11812 提示帧（0x1E 首值 int 1）。
	foundToast := false
	for _, f := range *frames {
		if f[0] == 0x1E && len(f) >= 8 && f[3] == 2 &&
			binary.LittleEndian.Uint32(f[4:8]) == 1 && strings.Contains(string(f), "11812") {
			foundToast = true
		}
	}
	if !foundToast {
		t.Fatal("m1 11812 toast missing")
	}
	rowFrames := originRowFramesOf(*frames)
	if rowFrames[entergen.RecordOriginActive] != 1 ||
		rowFrames[entergen.RecordOriginNotify] != 1 ||
		rowFrames[entergen.RecordOriginCompleted] != 1 ||
		rowFrames[entergen.RecordOriginPrized] != 0 {
		t.Fatalf("row frames = %v, want Active/Notify/Completed 各 1、Prized 0", rowFrames)
	}
	if len(pl.roleState.BagItems) != 0 || len(pl.roleState.Titles) != 0 {
		t.Fatal("705 must not grant prizes")
	}
}

// TestOriginRequireNotifyPush 706 打开界面：四表整表（各 0x14+6 片=7 帧）
// + m1 11800 refresh。
func TestOriginRequireNotifyPush(t *testing.T) {
	s, pl := newCustomTestServer(t)
	frames := captureFrames(t)

	s.handleOriginRequireNotifyCustom(pl, customMsg(clientCustomRequireNotifyOrigin))

	clears, chunks := 0, map[uint16]int{}
	for _, f := range *frames {
		if f[0] == 0x14 {
			clears++
		} else if f[0] == 0x11 {
			chunks[recordIndexOf(f)]++
		}
	}
	if clears != 4 {
		t.Fatalf("0x14 clears = %d, want 4", clears)
	}
	for _, rec := range []uint16{entergen.RecordOriginActive, entergen.RecordOriginNotify,
		entergen.RecordOriginCompleted, entergen.RecordOriginPrized} {
		if chunks[rec] != 6 {
			t.Fatalf("table %d chunks = %d, want 6", rec, chunks[rec])
		}
	}
	foundRefresh := false
	for _, f := range *frames {
		if f[0] == 0x1E && strings.Contains(string(f), "11800") && strings.Contains(string(f), "refresh") {
			foundRefresh = true
		}
	}
	if !foundRefresh {
		t.Fatal("m1 11800 refresh missing")
	}
}

// TestLuanDouOpenGate 784 sub=10 → 回数字路由 640 [10, index, originID?]；
// 其余 sub 静默。
func TestLuanDouOpenGate(t *testing.T) {
	s, pl := newCustomTestServer(t)
	frames := captureFrames(t)

	// 非 10 子码静默。
	s.handleLuanDouCustom(pl, customMsg(clientCustomLuanDou, customInt(7), customInt(3)))
	if len(*frames) != 0 {
		t.Fatalf("sub=7 pushed %d frames", len(*frames))
	}
	// [784, 10, 3] → 640 [10, 3]。
	s.handleLuanDouCustom(pl, customMsg(clientCustomLuanDou, customInt(10), customInt(3)))
	if len(*frames) != 1 {
		t.Fatalf("frames = %d, want 1", len(*frames))
	}
	f := (*frames)[0]
	if f[0] != 0x1E || f[3] != 2 || int32(binary.LittleEndian.Uint32(f[4:8])) != luandouOpenReplyID {
		t.Fatalf("reply = % x, want 0x1E int route 640", f)
	}
	// [784, 10, 3, 1401] → 640 [10, 3, 1401]。
	*frames = nil
	s.handleLuanDouCustom(pl, customMsg(clientCustomLuanDou, customInt(10), customInt(3), customInt(1401)))
	if len(*frames) != 1 {
		t.Fatalf("frames = %d, want 1", len(*frames))
	}
	if !strings.Contains(string((*frames)[0]), "\x00") { // 三参形长度应大于两参
		t.Fatal("originID param missing")
	}
	if len((*frames)[0]) <= len(f) {
		t.Fatalf("3-arg reply len %d <= 2-arg %d", len((*frames)[0]), len(f))
	}
}

// TestOriginLoginPrepare 登录补全激活=目录全集（1197，服务端 origin.ini），
// 只增不减（Gotten/Prized 不动）。
func TestOriginLoginPrepare(t *testing.T) {
	s, pl := newCustomTestServer(t)
	pl.roleState.OriginGotten = []int32{1401}
	pl.roleState.OriginPrized = []int32{1401}

	s.originLoginPrepare(pl)

	if len(pl.roleState.OriginActivated) != s.originCatalogOf().Len() {
		t.Fatalf("activated = %d, want %d", len(pl.roleState.OriginActivated), s.originCatalogOf().Len())
	}
	if !intSetHas(pl.roleState.OriginActivated, 1401) || !intSetHas(pl.roleState.OriginActivated, 1) {
		t.Fatal("activation set incomplete")
	}
	if len(pl.roleState.OriginGotten) != 1 || len(pl.roleState.OriginPrized) != 1 {
		t.Fatal("prepare must not touch gotten/prized")
	}
}

// TestOriginDomainRST1RoundTrip 身份域存档往返 + omitempty（旧档兼容）。
func TestOriginDomainRST1RoundTrip(t *testing.T) {
	state, err := rolestate.BuildRoleState(rolestate.DefaultBook, 1, "", 0)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	state.OriginActivated = []int32{1, 1401}
	state.OriginGotten = []int32{1401}
	state.OriginPrized = []int32{1401}
	state.OriginShowID = 1401
	raw, err := rolestate.MarshalRoleState(state)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	back, err := rolestate.UnmarshalRoleState(raw)
	if err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(back.OriginActivated) != 2 || back.OriginActivated[1] != 1401 ||
		len(back.OriginGotten) != 1 || len(back.OriginPrized) != 1 || back.OriginShowID != 1401 {
		t.Fatalf("回读不一致: %+v", back.OriginActivated)
	}

	fresh, err := rolestate.BuildRoleState(rolestate.DefaultBook, 1, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	rawFresh, err := rolestate.MarshalRoleState(fresh)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"originActivated", "originGotten", "originPrized", "originShowID"} {
		if strings.Contains(rawFresh, key) {
			t.Fatalf("空身份域应省略 %s: %s", key, rawFresh)
		}
	}
}

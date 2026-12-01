package entergen

// baganchor_test.go 扩容锚点行方言（baganchor.go）：扩展页 3/122/124/126 的行
// ＝ConfigID + BeginPos(19+Σ前序 Boost) + EndPos(18+累计) + Hardiness(剩余
// 小时；永久 720)；过期锚点不下发；行推送与背包行同一成对方言（每槽 0x19
// 预清 + 0x18 行 + 镜像页清位）；登录无锚点零帧（空背包零帧不变量）。

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// anchorRowFixed 锚点行里定宽属性的原值（按 idx 定位：ConfigID 串是 ASCII，
// 不会撞 idx 字节）。
func anchorRowFixed(t *testing.T, frame []byte, name string) int {
	t.Helper()
	idx := clientdata.MustPlayerProperty(name).Index
	needle := []byte{byte(idx), byte(idx >> 8)}
	for off := 7; off+3 < len(frame); off++ {
		if frame[off] == needle[0] && frame[off+1] == needle[1] {
			return int(binary.LittleEndian.Uint16(frame[off+2:]))
		}
	}
	t.Fatalf("锚点行缺属性 %s: % x", name, frame)
	return 0
}

func viewFrameHead(frame []byte) (op byte, view, idx int) {
	return frame[0], int(binary.LittleEndian.Uint16(frame[1:])), int(binary.LittleEndian.Uint16(frame[3:]))
}

func TestBagAnchorFrames(t *testing.T) {
	now := int64(1_800_000_000)
	state := rolestate.RoleState{BagAnchors: []rolestate.BagAnchor{
		{Page: 1, Slot: 2, ConfigID: "ITEMBAG_001", Boost: 6},                          // 永久（Expires 0）
		{Page: 1, Slot: 1, ConfigID: "SC_ITEMBAG_005", Boost: 18, Expires: now + 7200}, // 剩 2 小时
		{Page: 2, Slot: 1, ConfigID: "SC_EQUIPBAG_005", Boost: 18, Expires: now - 1},   // 过期：不下发
	}}
	frames, err := BagAnchorFrames(state, now)
	if err != nil {
		t.Fatal(err)
	}
	// 只推有有效锚点的页（页 2 只剩过期锚点 → 零帧）；页 1 两槽各一组
	// [预清 v3, 行 v3, 镜像清位 v175]。
	wantHeads := []struct {
		op          byte
		view, index int
	}{{0x19, 3, 1}, {0x18, 3, 1}, {0x19, 175, 1}, {0x19, 3, 2}, {0x18, 3, 2}, {0x19, 175, 2}}
	if len(frames) != len(wantHeads) {
		t.Fatalf("登录整推应 %d 帧，实得 %d: % x", len(wantHeads), len(frames), frames)
	}
	for i, want := range wantHeads {
		if op, view, index := viewFrameHead(frames[i]); op != want.op || view != want.view || index != want.index {
			t.Fatalf("第 %d 帧应 op=%02x view=%d idx=%d，实得 %02x/%d/%d", i, want.op, want.view, want.index, op, view, index)
		}
	}
	// 槽序：槽 1 在前；Begin/End 按页内累计（37..42 共 6 格）。
	for i, want := range []struct {
		row                   int
		begin, end, hardiness int
	}{{1, 19, 36, 2}, {4, 37, 42, 720}} {
		row := frames[want.row]
		if got := anchorRowFixed(t, row, "BeginPos"); got != want.begin {
			t.Fatalf("行 %d BeginPos=%d, want %d", i, got, want.begin)
		}
		if got := anchorRowFixed(t, row, "EndPos"); got != want.end {
			t.Fatalf("行 %d EndPos=%d, want %d", i, got, want.end)
		}
		if got := anchorRowFixed(t, row, "Hardiness"); got != want.hardiness {
			t.Fatalf("行 %d Hardiness=%d, want %d", i, got, want.hardiness)
		}
	}

	// 无锚点零帧（ReadyFrames 字节级快照不变量）。
	if empty, err := BagAnchorFrames(rolestate.RoleState{}, now); err != nil || len(empty) != 0 {
		t.Fatalf("无锚点应零帧: %d err=%v", len(empty), err)
	}

	// 运行期整刷＝登录推的同一组帧。
	refresh, err := BagAnchorPageFrames(state.BagAnchors, 1, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(refresh) != len(frames) {
		t.Fatalf("整刷应与登录同 %d 帧，实得 %d", len(frames), len(refresh))
	}
	for i := range refresh {
		if !bytes.Equal(refresh[i], frames[i]) {
			t.Fatalf("整刷第 %d 帧与登录不同: % x vs % x", i, refresh[i], frames[i])
		}
	}

	// 只剩过期锚点的页：只清不加（v122 与镜像 v177 各两槽）。
	cleared, err := BagAnchorPageFrames(state.BagAnchors, 2, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(cleared) != 4 {
		t.Fatalf("只剩过期锚点的页应 4 帧清位，实得 %d", len(cleared))
	}
	for i, want := range []struct{ view, index int }{{122, 1}, {177, 1}, {122, 2}, {177, 2}} {
		if op, view, index := viewFrameHead(cleared[i]); op != 0x19 || view != want.view || index != want.index {
			t.Fatalf("清位第 %d 帧异常: %02x/%d/%d", i, op, view, index)
		}
	}
	// 越界页报错，不发视图号 0 的帧。
	if _, err := BagAnchorPageFrames(nil, 7, now); err == nil {
		t.Fatal("越界页应报错")
	}
}

func TestBagExtViewMapping(t *testing.T) {
	for page, view := range map[int]uint16{1: 3, 2: 122, 3: 124, 4: 126} {
		if BagExtViewOf(page) != view || BagExtPageOf(view) != page {
			t.Fatalf("扩展页映射页 %d ↔ 视图 %d 不互逆", page, view)
		}
	}
	if BagExtViewOf(0) != 0 || BagExtPageOf(2) != 0 || BagExtSlotCapacity() != 2 {
		t.Fatalf("越界/容量异常: %d %d %d", BagExtViewOf(0), BagExtPageOf(2), BagExtSlotCapacity())
	}
}

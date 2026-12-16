package entergen

// attiregrid_test.go blend_collect_rec 收藏后的改格帧（BlendCollectGridFrames）线形与
// 行号取面（BlendCollectRowOf）：一帧一格——第 1 格 OWNNUM（int32）、第 3 格 ACTIVE
//（byte，OWN>0 才是 1）；行号＝登记的本性别图纸列表里的下标。

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// ownOfMap 存档收藏件数表 → 整推用的取面（没有的 0）。
func ownOfMap(owned map[string]int32) func(string) int32 {
	return func(configID string) int32 { return owned[configID] }
}

func TestBlendCollectRowOf(t *testing.T) {
	attireHooks(t, nil, nil, nil, func(sex int) []string {
		if sex == 2 {
			return []string{"Tab_g_cloth0001"}
		}
		return []string{"Tab_b_cloth0001", "Tab_b_helmet0001", "Tab_b_shoes0001"}
	})
	if row, ok := BlendCollectRowOf(1, "Tab_b_helmet0001"); !ok || row != 1 {
		t.Fatalf("帽图纸行号=%d,%t, want 1", row, ok)
	}
	if row, ok := BlendCollectRowOf(1, "Tab_b_shoes0001"); !ok || row != 2 {
		t.Fatalf("鞋图纸行号=%d,%t, want 2", row, ok)
	}
	if row, ok := BlendCollectRowOf(2, "Tab_g_cloth0001"); !ok || row != 0 {
		t.Fatalf("女图纸行号=%d,%t, want 0", row, ok)
	}
	for _, cfg := range []string{"Tab_g_cloth0001", "Tab_b_missing", ""} {
		if row, ok := BlendCollectRowOf(1, cfg); ok {
			t.Fatalf("%q 不是男号的图纸，不该有行号（得到 %d）", cfg, row)
		}
	}
	SetBlendCollectIDs(nil)
	if _, ok := BlendCollectRowOf(1, "Tab_b_helmet0001"); ok {
		t.Fatal("没登记取面不该有行号")
	}
}

func TestBlendCollectGridFrames(t *testing.T) {
	const obj, own = 0x2F05, 0x2F06
	head := []byte{0x13, 0x00}
	head = binary.LittleEndian.AppendUint32(head, obj)
	head = binary.LittleEndian.AppendUint32(head, own)
	head = binary.LittleEndian.AppendUint16(head, 179)
	head = binary.LittleEndian.AppendUint16(head, 1) // 一帧一格
	head = binary.LittleEndian.AppendUint16(head, 5) // 行 5

	// OWN=3：帧 1＝第 1 格 int32 3、帧 2＝第 3 格 byte 1。
	frames, err := BlendCollectGridFrames(obj, own, 5, 3)
	if err != nil || len(frames) != 2 {
		t.Fatalf("改格帧：%v %x", err, frames)
	}
	wantOwn := append(append([]byte{}, head...), 1, 3, 0, 0, 0)
	wantActive := append(append([]byte{}, head...), 3, 1)
	if !bytes.Equal(frames[0], wantOwn) || !bytes.Equal(frames[1], wantActive) {
		t.Fatalf("改格帧线形：%x %x want %x %x", frames[0], frames[1], wantOwn, wantActive)
	}
	// OWN=0 / 负值：OWN 写 0、ACTIVE 写 0。
	frames, err = BlendCollectGridFrames(obj, own, 5, -1)
	wantOwn[len(wantOwn)-4] = 0
	if err != nil || len(frames) != 2 || !bytes.Equal(frames[0], wantOwn) || !bytes.Equal(frames[1], append(append([]byte{}, head...), 3, 0)) {
		t.Fatalf("OWN=%d 改格帧：%v %x", -1, err, frames)
	}
	// 行号越界报错、不出帧。
	for _, row := range []int{-1, 0x10000} {
		if frames, err := BlendCollectGridFrames(obj, own, row, 1); err == nil || frames != nil {
			t.Fatalf("行号 %d 应报错：%v %x", row, err, frames)
		}
	}
}

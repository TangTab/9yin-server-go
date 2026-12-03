package entergen

// alldest_test.go 巡逻广播帧族字节形态：0x21 批量（44B 记录布局/
// rotate 槽）、0x10 State 翻转、0x0E 移除。

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"math"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// TestServerAllDestFrameLayout 0x21 帧：op | u16 count | count×44B；槽序
// id/own/xyz/orient/speed/rotate/motion2/motion3/flags。
func TestServerAllDestFrameLayout(t *testing.T) {
	if got := ServerAllDestFrame(nil); got != nil {
		t.Fatal("空集应返回 nil")
	}
	entries := []AllDestEntry{{
		ObjectID: 0x11000005, OwnerID: 0x00660005,
		DestX: 100.5, DestY: 2, DestZ: 200.25, DestOrient: 1.5,
		Speed: 1.25, Rotate: float32(2 * math.Pi), MoveFlags: 1,
	}, {
		ObjectID: 0x11000006, OwnerID: 0x00660006,
		DestX: 1, DestY: 2, DestZ: 3, DestOrient: 0,
		Speed: 0, MoveFlags: 0, // 停留条目：rotate 恒 0
	}}
	frame := ServerAllDestFrame(entries)
	if len(frame) != 3+2*44 {
		t.Fatalf("帧长 %d ≠ %d", len(frame), 3+2*44)
	}
	if frame[0] != 0x21 {
		t.Fatalf("op=%#x", frame[0])
	}
	if n := binary.LittleEndian.Uint16(frame[1:]); n != 2 {
		t.Fatalf("count=%d", n)
	}
	e0 := frame[3:]
	if id := binary.LittleEndian.Uint32(e0[0:]); id != 0x11000005 {
		t.Fatalf("slot0 id=%#x", id)
	}
	if own := binary.LittleEndian.Uint32(e0[4:]); own != 0x00660005 {
		t.Fatalf("slot1 own=%#x", own)
	}
	if x := math.Float32frombits(binary.LittleEndian.Uint32(e0[8:])); x != 100.5 {
		t.Fatalf("slot2 x=%v", x)
	}
	if speed := math.Float32frombits(binary.LittleEndian.Uint32(e0[24:])); speed != 1.25 {
		t.Fatalf("slot6 speed=%v", speed)
	}
	if rotate := math.Float32frombits(binary.LittleEndian.Uint32(e0[28:])); math.Abs(float64(rotate-2*math.Pi)) > 1e-6 {
		t.Fatalf("slot7 rotate=%v（应 2π）", rotate)
	}
	if flags := binary.LittleEndian.Uint32(e0[40:]); flags != 1 {
		t.Fatalf("slot10 flags=%d", flags)
	}
	e1 := frame[3+44:]
	if rotate := math.Float32frombits(binary.LittleEndian.Uint32(e1[28:])); rotate != 0 {
		t.Fatalf("停留条目 rotate=%v（应 0）", rotate)
	}
	if flags := binary.LittleEndian.Uint32(e1[40:]); flags != 0 {
		t.Fatalf("停留条目 flags=%d", flags)
	}
}

// TestNpcStateFrame 0x10 State 翻转帧：单属性 State=传入的动作名（walk /
// stand / 姿态动作名）；空状态拒绝。
func TestNpcStateFrame(t *testing.T) {
	walk, err := NpcStateFrame(0x11000005, 0x00660005, "walk")
	if err != nil {
		t.Fatal(err)
	}
	if walk[0] != 0x10 || walk[1] != 0 {
		t.Fatalf("op=%#x isView=%d", walk[0], walk[1])
	}
	if id := binary.LittleEndian.Uint32(walk[2:]); id != 0x11000005 {
		t.Fatalf("obj=%#x", id)
	}
	if n := binary.LittleEndian.Uint16(walk[10:]); n != 1 {
		t.Fatalf("属性数=%d", n)
	}
	if !contains(walk, "walk") {
		t.Fatal("walk 帧缺 walk 串")
	}
	stand, _ := NpcStateFrame(0x11000005, 0x00660005, "stand")
	if !contains(stand, "stand") {
		t.Fatal("stand 帧缺 stand 串")
	}
	pose, err := NpcStateFrame(0x11000005, 0x00660005, "ty_sitchair_drinkloop")
	if err != nil || !contains(pose, "ty_sitchair_drinkloop") {
		t.Fatalf("姿态 State 帧应带动作名: err=%v bytes=% x", err, pose)
	}
	if _, err := NpcStateFrame(0x11000005, 0x00660005, ""); err == nil {
		t.Fatal("空状态应拒绝（会把 NPC 置成空动作）")
	}
}

// TestSceneRemoveObjectFrame 0x0E 移除帧（9B）。
func TestSceneRemoveObjectFrame(t *testing.T) {
	frame := SceneRemoveObjectFrame(0x11000005, 0x00660005)
	if len(frame) != 9 || frame[0] != 0x0E {
		t.Fatalf("帧形态异常 len=%d op=%#x", len(frame), frame[0])
	}
	if id := binary.LittleEndian.Uint32(frame[1:]); id != 0x11000005 {
		t.Fatalf("obj=%#x", id)
	}
	if own := binary.LittleEndian.Uint32(frame[5:]); own != 0x00660005 {
		t.Fatalf("own=%#x", own)
	}
}

// TestServerAllPropFrameMatchesOfficialBytes 0x2D 多对象属性帧逐字节对拍：
// 官服女号包 #3162（击杀 35000154 后的死亡属性同步，57B）。
func TestServerAllPropFrameMatchesOfficialBytes(t *testing.T) {
	if got, err := ServerAllPropFrame(nil); err != nil || got != nil {
		t.Fatalf("空集应返回 nil: got=%x err=%v", got, err)
	}
	got, err := ServerAllPropFrame([]AllPropEntry{{
		ObjectID: 0x35000154,
		OwnerID:  0x000010cd,
		Props: []IndexedProperty{
			NamedProperty("HPRatio", Int32Value(0)),
			NamedProperty("Dead", ByteValue(1)),
			NamedProperty("LastObject", ObjectValue(0, 0)),
			NamedProperty("BufferInfo1", StringValue("")),
			NamedProperty("PickMember", WideValue("艾文")),
			NamedProperty("HitHPRatio", Int32Value(0)),
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	wantHex := strings.ReplaceAll(
		"2d 01 00 54 01 00 35 cd 10 00 00 06 00 "+
			"d7 01 00 00 00 00 "+
			"d2 01 01 "+
			"a0 01 00 00 00 00 00 00 00 00 "+
			"77 02 01 00 00 00 00 "+
			"3f 06 06 00 00 00 7e 82 87 65 00 00 "+
			"e4 01 00 00 00 00",
		" ", "")
	want, err := hex.DecodeString(wantHex)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("0x2D 字节不符:\n got: % x\nwant: % x", got, want)
	}
}

// TestDeleteViewFrameAndViewItemPushFrames 验证 0x16 DeleteViewFrame(80) 与
// ViewItemPushFrames(80, slot, item) 字节形态（非装备行带 ColorLevel、装备带词条 0x11、不发 0x19）。
func TestDeleteViewFrameAndViewItemPushFrames(t *testing.T) {
	del := DeleteViewFrame(80)
	if want := []byte{0x16, 0x50, 0x00}; !bytes.Equal(del, want) {
		t.Fatalf("DeleteViewFrame(80) = % x, want % x", del, want)
	}
	medFrames, err := ViewItemPushFrames(80, 1, rolestate.BagItem{
		ConfigID:   "yaopin_00100",
		ItemType:   1,
		Amount:     3,
		MaxAmount:  99,
		ViewID:     1,
		ColorLevel: 2,
		Slot:       1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(medFrames) != 1 {
		t.Fatalf("普通药品应仅 1 帧(0x18), got %d", len(medFrames))
	}
	if medFrames[0][0] != 0x18 || binary.LittleEndian.Uint16(medFrames[0][1:3]) != 80 || binary.LittleEndian.Uint16(medFrames[0][3:5]) != 1 {
		t.Fatalf("药品行帧头异常: % x", medFrames[0][:7])
	}
	colorIdx := playerIdx("ColorLevel")
	colorBytes := []byte{byte(colorIdx), byte(colorIdx >> 8), 0x02, 0x00, 0x00, 0x00}
	if !bytes.Contains(medFrames[0], colorBytes) {
		t.Fatalf("非装备行缺少 ColorLevel=2: % x", medFrames[0])
	}

	eqFrames, err := ViewItemPushFrames(80, 2, rolestate.BagItem{
		ConfigID:   "blade_10102",
		ItemType:   101,
		Amount:     1,
		MaxAmount:  1,
		ViewID:     2,
		EquipType:  "Weapon",
		Slot:       2,
		ItemTraits: rolestate.ItemTraits{ColorLevel: 4, Props: []string{"13047"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(eqFrames) < 2 {
		t.Fatalf("带词条装备应至少 2 帧(0x18 + 0x11), got %d", len(eqFrames))
	}
	if eqFrames[0][0] != 0x18 {
		t.Fatalf("首帧应 0x18, got %#x", eqFrames[0][0])
	}
	for _, f := range eqFrames {
		if f[0] == 0x19 {
			t.Fatalf("掉落视窗不应包含背包镜像页 0x19")
		}
	}
	if eqFrames[1][0] != 0x11 || eqFrames[1][1] != 1 || binary.LittleEndian.Uint32(eqFrames[1][2:6]) != 80 || binary.LittleEndian.Uint32(eqFrames[1][6:10]) != 2 {
		t.Fatalf("装备词条 0x11 target/obj/owner 异常: % x", eqFrames[1][:12])
	}
}

func contains(haystack []byte, needle string) bool {
	for i := 0; i+len(needle) <= len(haystack); i++ {
		match := true
		for j := range needle {
			if haystack[i+j] != needle[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

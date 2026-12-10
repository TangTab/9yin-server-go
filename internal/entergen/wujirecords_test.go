package entergen

// wujirecords_test.go 武技穿戴记录 SecondWearWuJiRec（wujirecords.go）：没穿零帧、
// 穿了按格序一张多行帧、空格不列。

import (
	"encoding/binary"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
)

func TestSecondWearWuJiRows(t *testing.T) {
	record := clientdata.MustRecordIndexByName("SecondWearWuJiRec")
	if record != 196 {
		t.Fatalf("SecondWearWuJiRec 记录号 = %d, want 196", record)
	}
	wujiFrames := func(frames [][]byte) [][]byte {
		var out [][]byte
		for _, f := range frames {
			if f[0] == 0x11 && binary.LittleEndian.Uint16(f[10:12]) == record {
				out = append(out, f)
			}
		}
		return out
	}
	// 两栏都没穿：零帧（栏 1 穿了也不进这张表）。
	ctx := testContext(t)
	ctx.State.WuJi.Slots[0] = []int32{1, 2}
	frames, err := MountSequenceFrames(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := wujiFrames(frames); len(got) != 0 {
		t.Fatalf("没穿第二栏不该推 SecondWearWuJiRec: %d 帧", len(got))
	}
	// 第二栏 [3, 空, 4]：一张多行帧，从第 0 行起两行，行体 3、4。
	ctx.State.WuJi.Slots[1] = []int32{3, 0, 4}
	frames, err = MountSequenceFrames(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := wujiFrames(frames)
	if len(got) != 1 {
		t.Fatalf("穿了两个应推一张 SecondWearWuJiRec: %d 帧", len(got))
	}
	block := got[0]
	if binary.LittleEndian.Uint16(block[12:14]) != 0 || binary.LittleEndian.Uint16(block[14:16]) != 2 {
		t.Fatalf("应从第 0 行起两行: start=%d rows=%d", binary.LittleEndian.Uint16(block[12:14]), binary.LittleEndian.Uint16(block[14:16]))
	}
	if v1, v2 := binary.LittleEndian.Uint32(block[16:]), binary.LittleEndian.Uint32(block[20:]); v1 != 3 || v2 != 4 {
		t.Fatalf("行体 = %d、%d, want 3、4", v1, v2)
	}
	// 只穿一格：一行。
	ctx.State.WuJi.Slots[1] = []int32{7}
	frames, _ = MountSequenceFrames(ctx)
	if got = wujiFrames(frames); len(got) != 1 || binary.LittleEndian.Uint16(got[0][14:16]) != 1 ||
		binary.LittleEndian.Uint32(got[0][16:]) != 7 {
		t.Fatalf("只穿一格应推一行 7: %d 帧", len(got))
	}
}

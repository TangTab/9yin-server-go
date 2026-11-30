package entergen

import (
	"encoding/binary"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
)

func TestItemAffixRecordFrames(t *testing.T) {
	frames, err := ItemAffixRecordFrames(121, 7, []string{"62992", "64531"}, []string{"3001"})
	if err != nil {
		t.Fatalf("ItemAffixRecordFrames: %v", err)
	}
	// 2 属性（倒序）+1 招式＝3 帧。
	if len(frames) != 3 {
		t.Fatalf("frames = %d, want 3", len(frames))
	}
	prop := clientdata.MustRecordIndexByName("PropModifyPackRec")
	skill := clientdata.MustRecordIndexByName("SkillModifyPackRec")
	// 属性帧倒序：先 64531 再 62992；招式帧最后。
	want := []struct {
		record uint16
		value  uint32
	}{
		{prop, 64531}, {prop, 62992}, {skill, 3001},
	}
	for i, w := range want {
		f := frames[i]
		if f[0] != 0x11 {
			t.Fatalf("frame %d opcode = %#x, want 0x11", i, f[0])
		}
		if f[1] != 1 {
			t.Fatalf("frame %d target = %d, want 1（物品行）", i, f[1])
		}
		if got := binary.LittleEndian.Uint32(f[2:]); got != 121 {
			t.Fatalf("frame %d objectID = %d, want 121", i, got)
		}
		if got := binary.LittleEndian.Uint32(f[6:]); got != 7 {
			t.Fatalf("frame %d ownerID = %d, want 7（槽位）", i, got)
		}
		if got := binary.LittleEndian.Uint16(f[10:]); got != w.record {
			t.Fatalf("frame %d record = %d, want %d", i, got, w.record)
		}
		if got := binary.LittleEndian.Uint16(f[12:]); got != 0 {
			t.Fatalf("frame %d row = %d, want 0", i, got)
		}
		if got := binary.LittleEndian.Uint16(f[14:]); got != 1 {
			t.Fatalf("frame %d 行数 = %d, want 1", i, got)
		}
		if got := binary.LittleEndian.Uint32(f[16:]); got != w.value {
			t.Fatalf("frame %d 列值 = %d, want %d", i, got, w.value)
		}
		if len(f) != 20 {
			t.Fatalf("frame %d 长度 = %d, want 20（16 头 + 单列 int32）", i, len(f))
		}
	}
}

func TestItemAffixRecordFramesEmpty(t *testing.T) {
	frames, err := ItemAffixRecordFrames(121, 1, nil, nil)
	if err != nil || len(frames) != 0 {
		t.Fatalf("空词条应返回空集, frames=%d err=%v", len(frames), err)
	}
}

func TestItemAffixRecordFramesBadID(t *testing.T) {
	if _, err := ItemAffixRecordFrames(121, 1, []string{"abc"}, nil); err == nil {
		t.Fatal("非十进制 id 应报错")
	}
	if _, err := ItemAffixRecordFrames(121, 1, nil, []string{"0"}); err == nil {
		t.Fatal("0 id 应报错")
	}
}

// target 位校验：>3 拒收。
func TestRecordAddCellsTargetFrameInvalid(t *testing.T) {
	if _, err := RecordAddCellsTargetFrame(4, 1, 1, recordGiveItem, []RecordCell{RecordInt(1)}); err == nil {
		t.Fatal("target=4 应报错")
	}
}

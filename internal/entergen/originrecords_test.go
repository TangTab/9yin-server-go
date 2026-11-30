package entergen

// 身份位图四表帧面单测：位算术（row=id>>5/bit=id&31）、整表 344 行分片
//（0x14 清表 + 64 行/帧 0x11）、单行覆盖写、多行帧字节布局。

import (
	"encoding/binary"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
)

// TestOriginRecordAnchors 四表官方下标锚。
func TestOriginRecordAnchors(t *testing.T) {
	for name, idx := range map[string]uint16{
		"Origin_Active": RecordOriginActive, "Origin_Notify": RecordOriginNotify,
		"Origin_Completed": RecordOriginCompleted, "Origin_Prized": RecordOriginPrized,
	} {
		if idx == 0 {
			t.Fatalf("%s index unresolved", name)
		}
		if _, ok := clientdata.RecordSchemaByIndex(int(idx)); !ok {
			t.Fatalf("%s idx=%d outside official table", name, idx)
		}
	}
}

// TestOriginBitmaskRows 位算术：id 1 → row0 bit1；id 33 → row1 bit1；
// 越界 id（0/负/≥11000）静默丢弃；行长恒 344。
func TestOriginBitmaskRows(t *testing.T) {
	rows := OriginBitmaskRows([]int32{1, 33, 35, 0, -5, OriginBitmaskMaxID, OriginBitmaskMaxID + 7})
	if len(rows) != OriginBitmaskRowCount || OriginBitmaskRowCount != 344 {
		t.Fatalf("rows len = %d, want 344", len(rows))
	}
	if rows[0] != 1<<1 {
		t.Fatalf("row0 = %#x, want bit1", rows[0])
	}
	if rows[1] != 1<<1|1<<3 {
		t.Fatalf("row1 = %#x, want bit1|bit3", rows[1])
	}
	// 单行重算与整表一致。
	if got := OriginBitmaskRowValue(33, []int32{1, 33, 35}); got != rows[1] {
		t.Fatalf("row value = %#x, want %#x", got, rows[1])
	}
}

// TestOriginBitmaskFrames 整表帧序：0x14 清表 + ceil(344/64)=6 片 0x11
// （末片 24 行）；首片字节布局（rec@10/rowStart@12/rowCount@14/行体）。
func TestOriginBitmaskFrames(t *testing.T) {
	rows := OriginBitmaskRows([]int32{1})
	frames, err := OriginBitmaskFrames(7, 8, RecordOriginActive, rows)
	if err != nil {
		t.Fatalf("frames: %v", err)
	}
	if len(frames) != 1+6 {
		t.Fatalf("frames = %d, want 7 (0x14 + 6 chunks)", len(frames))
	}
	if frames[0][0] != 0x14 || binary.LittleEndian.Uint16(frames[0][10:]) != RecordOriginActive {
		t.Fatalf("clear frame = % x", frames[0])
	}
	first := frames[1]
	if first[0] != 0x11 || len(first) != 16+64*4 {
		t.Fatalf("first chunk op=%#x len=%d, want 0x11/%d", first[0], len(first), 16+64*4)
	}
	if got := binary.LittleEndian.Uint32(first[2:]); got != 7 {
		t.Fatalf("objectID = %d", got)
	}
	if got := binary.LittleEndian.Uint16(first[10:]); got != RecordOriginActive {
		t.Fatalf("recordIndex = %d", got)
	}
	if got := binary.LittleEndian.Uint16(first[12:]); got != 0 {
		t.Fatalf("rowStart = %d", got)
	}
	if got := binary.LittleEndian.Uint16(first[14:]); got != 64 {
		t.Fatalf("rowCount = %d, want 64", got)
	}
	if got := binary.LittleEndian.Uint32(first[16:]); got != 1<<1 {
		t.Fatalf("row0 value = %#x", got)
	}
	last := frames[len(frames)-1]
	if got := binary.LittleEndian.Uint16(last[14:]); got != 344-5*64 {
		t.Fatalf("last chunk rows = %d, want %d", got, 344-5*64)
	}
}

// TestOriginBitmaskRowFrame 单行覆盖写：row=id>>5、整行值。
func TestOriginBitmaskRowFrame(t *testing.T) {
	frame, err := OriginBitmaskRowFrame(7, 8, RecordOriginPrized, 100, 0xABCD)
	if err != nil {
		t.Fatalf("row frame: %v", err)
	}
	if frame[0] != 0x11 || len(frame) != 16+4 {
		t.Fatalf("row frame = % x len=%d", frame[0], len(frame))
	}
	if got := binary.LittleEndian.Uint16(frame[12:]); got != 100>>5 {
		t.Fatalf("row = %d, want %d", got, 100>>5)
	}
	if got := binary.LittleEndian.Uint32(frame[16:]); got != 0xABCD {
		t.Fatalf("value = %#x", got)
	}
	if _, err := OriginBitmaskRowFrame(7, 8, RecordOriginPrized, OriginBitmaskMaxID+1, 1); err == nil {
		t.Fatal("out-of-range id should fail")
	}
}

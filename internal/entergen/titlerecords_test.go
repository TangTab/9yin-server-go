package entergen

// 头衔记录行单测：title_rec 官方下标锚（98）、official2433 三列方言
// [i32 称号ID, u8 分类, i64 到期毫秒] 的行体字节、空表零帧、0x12 删行。
// 列语义对照现行客户端 form_new_title.lua（col1==type 分页签、col0=称号ID）。

import (
	"encoding/binary"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// TestTitleRowFrameShape 16B 头 + 13B 行体（4+1+8），整帧 29B。
func TestTitleRowFrameShape(t *testing.T) {
	row := rolestate.TitleRow{ID: 30021, Type: 2, ExpireMs: 1700000000123}
	frame, err := TitleRowFrame(0x1105C0E3, 0x03DEFBAE, row)
	if err != nil {
		t.Fatalf("title row frame: %v", err)
	}
	if len(frame) != 29 {
		t.Fatalf("frame len = %d, want 29 (16B header + 4+1+8 row)", len(frame))
	}
	if frame[0] != 0x11 || frame[1] != 0 {
		t.Fatalf("op=%#x target=%d, want 0x11/0", frame[0], frame[1])
	}
	if got := binary.LittleEndian.Uint32(frame[2:]); got != 0x1105C0E3 {
		t.Fatalf("objectID = %#x", got)
	}
	if got := binary.LittleEndian.Uint32(frame[6:]); got != 0x03DEFBAE {
		t.Fatalf("ownerID = %#x", got)
	}
	if got := binary.LittleEndian.Uint16(frame[10:]); got != RecordTitle {
		t.Fatalf("recordIndex = %d, want %d", got, RecordTitle)
	}
	if RecordTitle != 98 { // 2433 线实测锚 + 本仓 bin 复核——官方表换代即警觉
		t.Fatalf("title_rec index = %d, official dialect anchor is 98", RecordTitle)
	}
	if got := binary.LittleEndian.Uint16(frame[12:]); got != 0 {
		t.Fatalf("firstRow = %d, want 0 (append)", got)
	}
	if got := binary.LittleEndian.Uint16(frame[14:]); got != 1 {
		t.Fatalf("rowCount = %d, want 1", got)
	}
	if got := binary.LittleEndian.Uint32(frame[16:]); got != 30021 {
		t.Fatalf("col0 titleId = %d, want 30021", got)
	}
	if frame[20] != 2 {
		t.Fatalf("col1 type = %d, want 2", frame[20])
	}
	if got := binary.LittleEndian.Uint64(frame[21:]); got != 1700000000123 {
		t.Fatalf("col2 expireMs = %d, want 1700000000123", got)
	}
}

// TestTitleRowFramesEmptyTable 空表零帧（登录/重入不下发）。
func TestTitleRowFramesEmptyTable(t *testing.T) {
	frames, err := TitleRowFrames(1, 1, nil)
	if err != nil || len(frames) != 0 {
		t.Fatalf("empty table: frames=%d err=%v, want 0/nil", len(frames), err)
	}
}

// TestTitleDelRowFrame 0x12 头（14B：rec@10、row@12）。
func TestTitleDelRowFrame(t *testing.T) {
	frame := TitleDelRowFrame(7, 8, 3)
	if frame[0] != 0x12 {
		t.Fatalf("op = %#x, want 0x12", frame[0])
	}
	if got := binary.LittleEndian.Uint16(frame[10:]); got != RecordTitle {
		t.Fatalf("recordIndex = %d", got)
	}
	if got := binary.LittleEndian.Uint16(frame[12:]); got != 3 {
		t.Fatalf("row = %d, want 3", got)
	}
}

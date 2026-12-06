package entergen

import (
	"encoding/binary"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

func TestOfflineRecordIndexes(t *testing.T) {
	if RecordOffLineJob != 331 || RecordOffLineJobLog != 332 || RecordOffLineInteractLog != 333 {
		t.Fatalf("官方下标 = %d/%d/%d（应 331/332/333）", RecordOffLineJob, RecordOffLineJobLog, RecordOffLineInteractLog)
	}
	schema, ok := clientdata.RecordSchemaByName("OffLineJob_Log")
	if !ok || len(schema.ColumnTypes) != 16 {
		t.Fatalf("332 列数 = %d", len(schema.ColumnTypes))
	}
	if schema.ColumnTypes[0] != 7 || schema.ColumnTypes[1] != 6 || schema.ColumnTypes[3] != 2 ||
		schema.ColumnTypes[6] != 8 || schema.ColumnTypes[11] != 6 || schema.ColumnTypes[12] != 7 {
		t.Fatalf("332 线型 = %v", schema.ColumnTypes)
	}
}

func TestDateDouble(t *testing.T) {
	// 1900-01-01 00:00（Local）＝ TDateTime 2.0。
	if got := DateDouble(time.Date(1900, 1, 1, 0, 0, 0, 0, time.Local)); got < 1.999 || got > 2.001 {
		t.Fatalf("1900-01-01 = %v", got)
	}
	// 2026-12-06 12:00：TDateTime＝46362.5（Excel 序列口径）。
	if got := DateDouble(time.Date(2026, 12, 6, 12, 0, 0, 0, time.Local)); got < 46362.49 || got > 46362.51 {
		t.Fatalf("2026-12-06 12:00 = %v", got)
	}
}

func TestOfflineJobRow(t *testing.T) {
	frame, err := OfflineJobRowFrame(1, 2, "LX_001_001", 1, "FBjianghu024", 1, 60)
	if err != nil {
		t.Fatal(err)
	}
	if frame == nil || frame[0] != 0x11 {
		t.Fatalf("331 行帧形态: % x", frame)
	}
	if got := binary.LittleEndian.Uint16(frame[10:]); got != 331 {
		t.Fatalf("记录号 = %d", got)
	}
	// 空打工号零帧。
	if frame, _ := OfflineJobRowFrame(1, 2, "", 1, "", 1, 60); frame != nil {
		t.Fatal("空打工号不应发行帧")
	}
}

func TestOfflineLogRowCells(t *testing.T) {
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.Local)
	off := &rolestate.OfflineState{
		JobID:          "LX_001_001",
		CycleStartUnix: now.Add(-2 * time.Hour).Unix(),
		CycleEndUnix:   now.Add(22 * time.Hour).Unix(),
		DailyDateUnix:  now.Unix(),
		DailyPrize:     1234,
		Douceur:        70000, // u16 线型：钳 65535
		DailyDesc:      "desc_offdaily_101",
		AdventureKey:   "AD_000_001",
	}
	cells := offlineLogCells(off, now)
	if len(cells) != 16 {
		t.Fatalf("列数 = %d", len(cells))
	}
	if *cells[0].Text != "LX_001_001" {
		t.Fatalf("ID = %q", *cells[0].Text)
	}
	if cells[3].Int == nil || *cells[3].Int != 65535 {
		t.Fatalf("打赏所得钳顶 = %v", cells[3].Int)
	}
	if cells[12].Text == nil || *cells[12].Text != "1234" {
		t.Fatalf("当日奖励 = %v", cells[12].Text)
	}
	if *cells[15].Text != "desc_offdaily_101" {
		t.Fatalf("当日文案 = %q", *cells[15].Text)
	}
	if got := cells[11].Double; got == nil || *got < 46362.39 || *got > 46362.43 {
		t.Fatalf("当日日期 = %v", cells[11].Double)
	}
	// 已领当日奖励 → 第 12 列空串（「领取」消失）。
	off.DailyClaimed = true
	if text := offlineLogCells(off, now)[12].Text; text != nil && *text != "" {
		t.Fatalf("已领当日奖励应清空: %q", *text)
	}

	// 重建帧序：倒序删 1 行旧（0x12）+ 推 1 行新（0x11）；空周期只删。
	frames := OfflineLogRebuildFrames(1, 2, 1, off, now)
	if len(frames) != 2 || frames[0][0] != 0x12 || frames[1][0] != 0x11 {
		t.Fatalf("重建帧数 = %d", len(frames))
	}
	if frames := OfflineLogRebuildFrames(1, 2, 2, nil, now); len(frames) != 2 {
		t.Fatalf("空周期帧数 = %d（2 行各一删帧）", len(frames))
	}
}

func TestOfflineInteractRows(t *testing.T) {
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.Local)
	log := []rolestate.OfflineInteract{}
	for i := 0; i < 40; i++ {
		log = append(log, rolestate.OfflineInteract{
			DateUnix: now.Add(-time.Duration(40-i) * time.Minute).Unix(),
			ID:       "id", Text: "desc_interact_1",
			Name: "张三", Para: "p1;p2",
		})
	}
	frames := OfflineInteractRebuildFrames(1, 2, 0, log, now)
	if len(frames) != 30 { // 客户端零行→零清帧；最近 30 行
		t.Fatalf("帧数 = %d（应 30）", len(frames))
	}
	first := frames[0] // 零清帧时首帧即第 0 行
	if first[0] != 0x11 || binary.LittleEndian.Uint16(first[10:]) != 333 {
		t.Fatalf("333 行帧形态: % x", first)
	}
	if binary.LittleEndian.Uint16(first[12:]) != 0 {
		t.Fatalf("首行行号 = %d", binary.LittleEndian.Uint16(first[12:]))
	}
	if frames := OfflineInteractRebuildFrames(1, 2, 0, nil, now); len(frames) != 0 {
		t.Fatalf("空日志帧数 = %d", len(frames))
	}
}

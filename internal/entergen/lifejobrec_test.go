package entergen

// lifejobrec_test.go 生活职业行（lifejobrec.go）：登录整块只在学过职业时发、拜师追加
// 一行、升级逐格改三列、放弃删行；行体九列的列序。

import (
	"encoding/binary"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

func TestLifeJobRows(t *testing.T) {
	record := RecordJobRec()
	if record != clientdata.MustRecordIndexByName("job_rec") {
		t.Fatalf("job_rec 记录号 = %d", record)
	}
	// 没学过职业：零行零帧。
	ctx := testContext(t)
	frames, err := MountSequenceFrames(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range frames {
		if f[0] == 0x11 && binary.LittleEndian.Uint16(f[10:12]) == record {
			t.Fatal("没学过生活职业不该推 job_rec 行")
		}
	}
	// 学过两门：一张多行帧，从第 0 行起两行，行体按学会序。
	ctx.State.Life.Jobs = []rolestate.LifeJob{
		{ID: "sh_kg", Level: 1, NextExp: 1200, Daily: 20},
		{ID: "sh_yf", Level: 3, Exp: 40, NextExp: 2880, Daily: 20},
	}
	frames, err = MountSequenceFrames(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var block []byte
	for _, f := range frames {
		if f[0] == 0x11 && binary.LittleEndian.Uint16(f[10:12]) == record {
			block = f
		}
	}
	if block == nil {
		t.Fatal("学过生活职业应推 job_rec 整块")
	}
	if binary.LittleEndian.Uint16(block[12:14]) != 0 || binary.LittleEndian.Uint16(block[14:16]) != 2 {
		t.Fatalf("应从第 0 行起两行: start=%d rows=%d", binary.LittleEndian.Uint16(block[12:14]), binary.LittleEndian.Uint16(block[14:16]))
	}
	// 第一行九列：串长（含 NUL）＝6、sh_kg、1、0、1200、0、0、20、20、0。
	body := block[16:]
	if size := binary.LittleEndian.Uint32(body); size != 6 || string(body[4:9]) != "sh_kg" || body[9] != 0 {
		t.Fatalf("首列串异常: size=%d %q", size, body[4:9])
	}
	cells := body[10:42]
	want := []uint32{1, 0, 1200, 0, 0, 20, 20, 0}
	for i, w := range want {
		if got := binary.LittleEndian.Uint32(cells[4*i:]); got != w {
			t.Errorf("首行第 %d 列 = %d，应 %d", i+1, got, w)
		}
	}
	// 第二行：sh_yf、3、40、2880；两行写完正好到帧尾。
	second := body[42:]
	if string(second[4:9]) != "sh_yf" || len(second) != 42 {
		t.Fatalf("第二行首列 = %q 长 %d", second[4:9], len(second))
	}
	for i, w := range []uint32{3, 40, 2880} {
		if got := binary.LittleEndian.Uint32(second[10+4*i:]); got != w {
			t.Errorf("第二行第 %d 列 = %d，应 %d", i+1, got, w)
		}
	}
}

func TestLifeJobRowFrames(t *testing.T) {
	record := RecordJobRec()
	job := rolestate.LifeJob{ID: "sh_kg", Level: 2, Exp: 7, NextExp: 2880, Daily: 20}
	add, err := LifeJobRowFrame(0x1000, 0x1, 1, job)
	if err != nil {
		t.Fatal(err)
	}
	if add[0] != 0x11 || add[1] != 0 || binary.LittleEndian.Uint32(add[2:6]) != 0x1000 ||
		binary.LittleEndian.Uint16(add[10:12]) != record || binary.LittleEndian.Uint16(add[12:14]) != 1 ||
		binary.LittleEndian.Uint16(add[14:16]) != 1 || string(add[20:25]) != "sh_kg" {
		t.Fatalf("追加行帧异常: % x", add[:40])
	}
	if _, err := LifeJobRowFrame(1, 1, 0x10000, job); err == nil {
		t.Fatal("行号越界应报错")
	}
	update, err := LifeJobRowUpdateFrame(0x1000, 0x1, 1, job)
	if err != nil {
		t.Fatal(err)
	}
	if update[0] != 0x13 || binary.LittleEndian.Uint16(update[10:12]) != record || binary.LittleEndian.Uint16(update[12:14]) != 3 ||
		binary.LittleEndian.Uint16(update[14:16]) != 1 || update[16] != 1 || binary.LittleEndian.Uint32(update[17:]) != 2 ||
		update[21] != 2 || binary.LittleEndian.Uint32(update[22:]) != 7 || update[26] != 3 || binary.LittleEndian.Uint32(update[27:]) != 2880 ||
		len(update) != 31 {
		t.Fatalf("逐格改帧异常: % x", update)
	}
	del, err := LifeJobRowDeleteFrame(0x1000, 0x1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if del[0] != 0x12 || binary.LittleEndian.Uint16(del[10:12]) != record || binary.LittleEndian.Uint16(del[12:14]) != 1 || len(del) != 14 {
		t.Fatalf("删行帧异常: % x", del)
	}
}

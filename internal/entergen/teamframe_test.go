package entergen

// teamframe_test.go 组队帧族单元面（docs\official\组队系统官服抓包定版.md 钉的
// 官服形状）：rec91 行十三列、0x14 卸表 12B、提示键映射、m396 键值对。

import (
	"strings"
	"testing"
)

// TestTeamRecRowCells 官服建队行形：十三列、c4=1、其余零值。
func TestTeamRecRowCells(t *testing.T) {
	cells := TeamRecRowCells("徐傠囃辭睼")
	if len(cells) != 13 {
		t.Fatalf("十三列: %d", len(cells))
	}
	if cells[0].Text == nil || *cells[0].Text != "徐傠囃辭睼" {
		t.Errorf("c0 队长名: %v", cells[0].Text)
	}
	if got := *cells[4].Byte; got != 1 {
		t.Errorf("c4 TEAMWORK 应 1: %d", got)
	}
	for i, col := range []int{2, 3, 7, 8} {
		if *cells[col].Byte != 0 {
			t.Errorf("c%d 应 0", i)
		}
	}
}

// TestTeamRecUnmountFrame 0x14 sub=0 12 字节官服形（对照抓包帧 #204）。
func TestTeamRecUnmountFrame(t *testing.T) {
	frame := TeamRecUnmountFrame(0x0e04d766, 0x072be4c6)
	want := []byte{0x14, 0x00, 0x66, 0xd7, 0x04, 0x0e, 0xc6, 0xe4, 0x2b, 0x07, 0x5b, 0x00}
	if len(frame) != 12 || string(frame) != string(want) {
		t.Fatalf("卸表帧官服形: % X", frame)
	}
}

// TestTeamPickTips 分配方式 / 品质下限文案键（官服 7323-7326/7364、7338-7342）。
func TestTeamPickTips(t *testing.T) {
	for mode, key := range map[byte]string{0: "7323", 1: "7324", 2: "7325", 3: "7326", 5: "7364"} {
		if got := TeamPickModeTip(mode); got != key {
			t.Errorf("模式 %d 文案: %s want %s", mode, got, key)
		}
	}
	if got := TeamPickModeTip(4); got != "" {
		t.Errorf("模式 4 无专属文案: %s", got)
	}
	for q, key := range map[byte]string{1: "7338", 2: "7339", 3: "7340", 4: "7341", 5: "7342"} {
		if got := TeamPickQualityTip(q); got != key {
			t.Errorf("品质 %d 文案: %s want %s", q, got, key)
		}
	}
}

// TestTeamStatusFramePairs m396 键值对序（1 X/2 Z f32、3/4 int、5 f32、6 串）。
func TestTeamStatusFramePairs(t *testing.T) {
	frame, err := TeamStatusFrame("测试侠", 327, 759, 100, 80, 42.5, "buff_a buff_b")
	if err != nil {
		t.Fatal(err)
	}
	msg, err := ParseCustomMessage(frame)
	if err != nil {
		t.Fatal(err)
	}
	// Values[0]=396；之后 [2, 名, (1,f32)(2,f32)(3,int)(4,int)(5,f32)(6,str)]。
	if len(msg.Values) != 15 {
		t.Fatalf("m396 应 15 个值: %d", len(msg.Values))
	}
	if msg.Values[4].Float32 != 327 || msg.Values[6].Float32 != 759 ||
		msg.Values[8].Int32 != 100 || msg.Values[10].Int32 != 80 || msg.Values[12].Float32 != 42.5 {
		t.Errorf("m396 键值对: %+v", msg.Values)
	}
	if msg.Values[14].Text != "buff_a buff_b" {
		t.Errorf("m396 buff 串: %q", msg.Values[14].Text)
	}
}

// TestNewTeamUniqueID 32 位十六进制且两次不同。
func TestNewTeamUniqueID(t *testing.T) {
	a, b := NewTeamUniqueID(), NewTeamUniqueID()
	if len(a) != 32 || len(b) != 32 || a == b {
		t.Fatalf("UniqueID: %q / %q", a, b)
	}
	if strings.ToUpper(a) != a {
		t.Errorf("应大写: %q", a)
	}
}

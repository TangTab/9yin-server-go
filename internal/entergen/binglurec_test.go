package entergen

// binglurec_test.go 兵录行帧：整表 0x11 多行帧与官服 golden 抓包 #74 逐字节
// 对拍、运行期 0x13 单行帧形状、挂载计划登记。

import (
	"encoding/binary"
	"os"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// goldenBingLuFrame golden 登录抓包里 binglu_rank_rec 的那张 0x11 帧。
func goldenBingLuFrame(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile("../fssoloworld/enter_golden.bin")
	if err != nil {
		t.Skipf("读不到 enter_golden.bin: %v", err)
	}
	for off := 0; off+4 <= len(raw); {
		n := int(binary.LittleEndian.Uint32(raw[off:]))
		if n <= 0 || off+4+n > len(raw) {
			break
		}
		frame := raw[off+4 : off+4+n]
		off += 4 + n
		if len(frame) >= 12 && frame[0] == 0x11 && frame[1] == 0 &&
			binary.LittleEndian.Uint16(frame[12:]) == 0 && binary.LittleEndian.Uint16(frame[14:]) == rolestate.BingLuRowCount {
			return append([]byte(nil), frame...)
		}
	}
	t.Skip("golden 抓包里没有 binglu_rank_rec 的 12 行 0x11 帧")
	return nil
}

// TestBingLuRowsFrameMatchesGolden 无档（12 行全零）生成的整表帧与官服帧
// 除 obj/own/rec 下标外逐字节相同。
func TestBingLuRowsFrameMatchesGolden(t *testing.T) {
	golden := goldenBingLuFrame(t)
	if got := RecordBingLuRank; got != 178 {
		t.Fatalf("binglu_rank_rec 官方 447 表下标 = %d, want 178", got)
	}
	if schema, _ := clientdata.RecordSchemaByIndex(int(RecordBingLuRank)); string(schema.ColumnTypes) != "\x02\x02\x02" {
		t.Fatalf("binglu_rank_rec 列型 = %v, want 三列 u16", schema.ColumnTypes)
	}
	// obj/own 取官服帧头里的值（7c 89 01 03 / c4 26 b9 01），头 12 字节可整体对拍。
	frame, err := BingLuRowsFrame(0x0301897C, 0x01B926C4, (&rolestate.RoleState{}).BingLuRows())
	if err != nil {
		t.Fatal(err)
	}
	if len(golden) != 88 || len(frame) != 88 {
		t.Fatalf("帧长 golden=%d ours=%d, want 88（16B 头 + 12×3×u16）", len(golden), len(frame))
	}
	// 头：op/target/obj/own 与官服同；rec 下标是各自表的位置（golden 344 表
	// =169，官方 447 表=178），不参与对拍。
	for i := 0; i < 10; i++ {
		if frame[i] != golden[i] {
			t.Fatalf("头第 %d 字节 = %02X, want %02X（官服）", i, frame[i], golden[i])
		}
	}
	if string(frame[12:]) != string(golden[12:]) {
		t.Fatalf("行区与官服不一致：\n ours   % X\n golden % X", frame[12:], golden[12:])
	}
}

func TestBingLuRowsFrameCarriesState(t *testing.T) {
	st := &rolestate.RoleState{}
	st.SetBingLuRow(1, rolestate.BingLuRow{Level: 3, Fill: 7, Max: 15}) // blade
	st.SetBingLuRow(11, rolestate.BingLuRow{Level: 70000, Fill: -1})    // newweapon：钳 u16
	frame, err := BingLuRowsFrame(1, 2, st.BingLuRows())
	if err != nil {
		t.Fatal(err)
	}
	if binary.LittleEndian.Uint16(frame[12:]) != 0 || binary.LittleEndian.Uint16(frame[14:]) != 12 {
		t.Fatalf("起始行/行数 = %d/%d, want 0/12", binary.LittleEndian.Uint16(frame[12:]), binary.LittleEndian.Uint16(frame[14:]))
	}
	cell := func(row, col int) uint16 {
		return binary.LittleEndian.Uint16(frame[16+(row*3+col)*2:])
	}
	if cell(0, 0) != 0 || cell(1, 0) != 3 || cell(1, 1) != 7 || cell(1, 2) != 15 {
		t.Fatalf("行值不对：unarmed=%d blade=%d/%d/%d", cell(0, 0), cell(1, 0), cell(1, 1), cell(1, 2))
	}
	if cell(9, 2) != 0 || cell(11, 0) != 0xFFFF || cell(11, 1) != 0 {
		t.Fatalf("占位行 / 钳值不对：ditze.max=%d newweapon=%d/%d", cell(9, 2), cell(11, 0), cell(11, 1))
	}
	// 越界行号忽略。
	st.SetBingLuRow(12, rolestate.BingLuRow{Level: 1})
	if len(st.BingLu) != 12 || st.BingLuRowAt(12) != (rolestate.BingLuRow{}) {
		t.Fatal("SetBingLuRow 越界应忽略")
	}
}

func TestBingLuRowGridFrameShape(t *testing.T) {
	frame, err := BingLuRowGridFrame(0x11, 0x22, 4, rolestate.BingLuRow{Level: 2, Fill: 3, Max: 15})
	if err != nil {
		t.Fatal(err)
	}
	// 13 00 [obj][own] [rec u16] [格数=3 u16] [行=4 u16] {列 u8 + u16}×3
	rec := RecordBingLuRank
	want := []byte{0x13, 0x00, 0x11, 0, 0, 0, 0x22, 0, 0, 0, byte(rec), byte(rec >> 8), 3, 0, 4, 0,
		0x00, 2, 0, 0x01, 3, 0, 0x02, 15, 0}
	if string(frame) != string(want) {
		t.Fatalf("0x13 单行帧 = % X\n want % X", frame, want)
	}
	if _, err := BingLuRowGridFrame(1, 2, 12, rolestate.BingLuRow{}); err == nil {
		t.Fatal("行号 12 越界应报错")
	}
}

// TestMountSequenceCarriesBingLu 挂载计划行推：恰一张 binglu_rank_rec 12 行帧
// （无档也发）。
func TestMountSequenceCarriesBingLu(t *testing.T) {
	ctx := testContext(t)
	frames, err := MountSequenceFrames(ctx)
	if err != nil {
		t.Fatal(err)
	}
	hits := 0
	for _, f := range frames {
		if f[0] == 0x11 && binary.LittleEndian.Uint16(f[10:]) == RecordBingLuRank {
			hits++
			if binary.LittleEndian.Uint16(f[14:]) != 12 || binary.LittleEndian.Uint32(f[2:]) != ctx.Identity.ObjectID {
				t.Fatalf("binglu 整表帧形状/对象不对: % X", f[:16])
			}
		}
	}
	if hits != 1 {
		t.Fatalf("挂载行推里 binglu_rank_rec 帧数 = %d, want 1", hits)
	}
}

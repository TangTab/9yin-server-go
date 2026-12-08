package entergen

// cloneentry_cells_test.go 官服暮色抓包（2026-12-07）钉的行 / 帧形状单元面：
// 362 行第 6 列＝1、363 计数行七列、365 预显示行九列、147 检查点行官服列、
// 0x0B 七属性 / 0x0F 五属性 / CloneEntrySceneFrame 字节序。

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// TestCloneTimeLimitRowCellsCol6 362 行第 6 列官服＝1（暮色抓包 §五；原 0）。
func TestCloneTimeLimitRowCellsCol6(t *testing.T) {
	cells := CloneTimeLimitRowCells("clone003_timelimit", 16498, 14400, 1,
		time.UnixMilli(13441121099855-11644473600000))
	if len(cells) != 8 {
		t.Fatalf("八列: %d", len(cells))
	}
	if got := *cells[6].Int; got != 1 {
		t.Errorf("第 6 列应 1: %d", got)
	}
	if got := *cells[0].Text; got != "clone003_timelimit" {
		t.Errorf("节名: %q", got)
	}
}

// TestCloneCountRowCells 363 计数行官服样本 ['Person_count','16103',0,1,”,1,-1]。
func TestCloneCountRowCells(t *testing.T) {
	cells := CloneCountRowCells("Person_count", "16103", 0, 1)
	if len(cells) != 7 {
		t.Fatalf("七列: %d", len(cells))
	}
	if *cells[0].Text != "Person_count" || *cells[1].Text != "16103" ||
		*cells[2].Int != 0 || *cells[3].Int != 1 || *cells[4].Text != "" ||
		*cells[5].Int != 1 || int32(*cells[6].Int) != -1 {
		t.Errorf("计数行官服形: %+v", cells)
	}
}

// TestPrepShowRowCells 365 预显示行九列：c0＝「obj-own 十进制」、c1＝模板、
// 2–5 坐标朝向、6–8 缩放先 1.0。
func TestPrepShowRowCells(t *testing.T) {
	cells := PrepShowRowCells(0x020008c1, 0x08c2, "BlockClone003001", 129.595, 11.81, -92.45, 5.043)
	if len(cells) != 9 {
		t.Fatalf("九列: %d", len(cells))
	}
	if got := *cells[0].Text; got != "33556673-2242" {
		t.Errorf("c0 obj-own: %q", got)
	}
	if got := *cells[1].Text; got != "BlockClone003001" {
		t.Errorf("c1 模板: %q", got)
	}
	if *cells[6].Double != 1 || *cells[7].Double != 1 || *cells[8].Double != 1 {
		t.Errorf("缩放应先 1.0: %v", cells[6:9])
	}
}

// TestCloneEntrySceneFrameShapeBytes 0x0B 七属性字节序（Name 宽串 / MaxVisuals
// =100 u16 / ConfigID / Resource / ID i32 / SourceID u16 / Level u8）。
func TestCloneEntrySceneFrameShapeBytes(t *testing.T) {
	frame, err := CloneEntrySceneFrame(Identity{Sequence: 3, ObjectID: 0x0200003d, OwnerID: 0x3d},
		CloneSceneInfo{Name: "暮色之村", Config: `ini\scene\clone003`, Resource: "clone003",
			ID: 2050, SourceID: 206, Level: 3})
	if err != nil {
		t.Fatal(err)
	}
	if frame[0] != 0x0B || binary.LittleEndian.Uint16(frame[13:15]) != 7 {
		t.Fatalf("0x0B 七属性: %d", binary.LittleEndian.Uint16(frame[13:15]))
	}
	// MaxVisuals(1468)=100：BC 05 64 00。
	if !bytes.Contains(frame, []byte{0xBC, 0x05, 0x64, 0x00}) {
		t.Error("缺 MaxVisuals=100")
	}
	// ID(1469)=2050=0x0802：BD 05 02 08 00 00。
	if !bytes.Contains(frame, []byte{0xBD, 0x05, 0x02, 0x08, 0x00, 0x00}) {
		t.Error("缺 ID=2050")
	}
	// SourceID(1470)=206=0x00CE：BE 05 CE 00。
	if !bytes.Contains(frame, []byte{0xBE, 0x05, 0xCE, 0x00}) {
		t.Error("缺 SourceID=206")
	}
	// Level(1472)=3：C0 05 03。
	if !bytes.Contains(frame, []byte{0xC0, 0x05, 0x03}) {
		t.Error("缺 Level=3")
	}
	// 0x0F 五属性重推不带 Name。
	props := CloneSceneInfoProps(CloneSceneInfo{Name: "暮色之村", Config: "c", Resource: "r",
		ID: 2050, SourceID: 206, Level: 3})
	if len(props) != 5 {
		t.Fatalf("0x0F 应五属性: %d", len(props))
	}
	f0f, err := CloneScenePropFrame(props)
	if err != nil {
		t.Fatal(err)
	}
	if f0f[0] != 0x0F || binary.LittleEndian.Uint16(f0f[1:3]) != 5 {
		t.Fatalf("0x0F 五属性: %d", binary.LittleEndian.Uint16(f0f[1:3]))
	}
}

// TestCloneRecRowCellsOfficial 147 检查点行官服列（c2＝md5 键、c3＝FILETIME 毫秒）。
func TestCloneRecRowCellsOfficial(t *testing.T) {
	cells := CloneRecRowCells(rolestate.CloneRec{
		Config: `ini\scene\clone003`, Level: 3, Progress: 1,
		EnterAt: 1704268140, Source: 206, InstID: 2050,
	}, "gusu")
	if len(cells) != 7 {
		t.Fatalf("七列: %d", len(cells))
	}
	if *cells[0].Int != 206 || *cells[1].Int != 2050 {
		t.Errorf("c0/c1: %d/%d", *cells[0].Int, *cells[1].Int)
	}
	if len(*cells[2].Text) != 32 {
		t.Errorf("c2 应 32 位十六进制: %q", *cells[2].Text)
	}
	if *cells[3].Int64 != 1704268140*1000+11644473600000 {
		t.Errorf("c3 FILETIME 毫秒: %d", *cells[3].Int64)
	}
	if *cells[5].Text != "" {
		t.Errorf("c5 应空: %q", *cells[5].Text)
	}
	if *cells[6].Int != 3 {
		t.Errorf("c6 难度: %d", *cells[6].Int)
	}
}

// TestCloneChallengeAndPassRows 148/149 行与整表帧形状。
func TestCloneChallengeAndPassRows(t *testing.T) {
	challenge, err := CloneChallengeRowsFrame(1, 2, []rolestate.CloneChallenge{
		{Config: `ini\scene\clone003`, Count: 215, Aux: 9501},
	})
	if err != nil {
		t.Fatal(err)
	}
	if challenge == nil {
		t.Fatal("148 应有一帧")
	}
	if challenge[0] != 0x11 || challenge[1] != 0 {
		t.Errorf("148 帧头: %02X %02X", challenge[0], challenge[1])
	}
	if n := binary.LittleEndian.Uint16(challenge[14:16]); n != 1 {
		t.Errorf("148 单行帧行数: %d", n)
	}
	pass, err := ClonePassLevelsRowsFrame(1, 2, []rolestate.CloneSuccessLevel{
		{Config: `ini\scene\clone003`, Levels: [4]int{54, 6, 42, 113}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if pass == nil {
		t.Fatal("149 应有一帧")
	}
	if n := binary.LittleEndian.Uint16(pass[14:16]); n != 1 {
		t.Errorf("149 单行帧行数: %d", n)
	}
	if c, _ := CloneChallengeRowsFrame(1, 2, nil); c != nil {
		t.Error("148 空表应零帧")
	}
	if p, _ := ClonePassLevelsRowsFrame(1, 2, nil); p != nil {
		t.Error("149 空表应零帧")
	}
}

package entergen

// powerlevel_test.go 实力点数帧面单测：0x0D 携带 PowerLevel / LevelTitle、
// 单属性帧族线型、View43 书行的档点数 / 档号。

import (
	"encoding/binary"
	"strconv"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// TestAppearanceFrameCarriesPowerLevel 0x0D 属性区带实力点数 / 称号（官服
// 重进形态 PowerLevel=2/8/131、登录形态 LevelTitle=title001）；取值由宿主
// 合成，这里只验透传。
func TestAppearanceFrameCarriesPowerLevel(t *testing.T) {
	ctx := testContext(t)
	for _, info := range []PowerLevelInfo{
		{Level: 2, Title: "title001"},
		{Level: 8, Title: "title002"},
		{Level: 131, Title: "title025"},
	} {
		ctx.PowerLevel = info
		frame, err := AppearanceFrame(ctx)
		if err != nil {
			t.Fatal(err)
		}
		props := decodeAppearanceProps(t, frame)
		if props["PowerLevel"] != strconv.Itoa(int(info.Level)) || props["LevelTitle"] != info.Title {
			t.Errorf("0x0D PowerLevel=%q LevelTitle=%q，要 %d / %q", props["PowerLevel"], props["LevelTitle"], info.Level, info.Title)
		}
	}
}

// TestPowerLevelFramesShape 两帧单属性 0x10：PowerLevel@210 int32、
// LevelTitle@803 窄串（官服明文 0x10 全是单属性帧）。
func TestPowerLevelFramesShape(t *testing.T) {
	frames, err := PowerLevelFrames(Identity{ObjectID: 7, OwnerID: 9}, PowerLevelInfo{Level: 131, Title: "title025"})
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 2 {
		t.Fatalf("帧数 %d，要 2", len(frames))
	}
	for _, f := range frames {
		if f[0] != 0x10 || f[1] != 0 || binary.LittleEndian.Uint32(f[2:]) != 7 || binary.LittleEndian.Uint32(f[6:]) != 9 {
			t.Fatalf("帧头异常 % x", f[:12])
		}
		if n := binary.LittleEndian.Uint16(f[10:]); n != 1 {
			t.Fatalf("属性数 %d，要单属性帧", n)
		}
	}
	power := clientdata.MustPlayerProperty("PowerLevel").Index
	title := clientdata.MustPlayerProperty("LevelTitle").Index
	if power != 210 || title != 803 {
		t.Fatalf("属性号 PowerLevel=%d LevelTitle=%d，要 210 / 803（官服表）", power, title)
	}
	// #1 PowerLevel：12B 头 + idx u16 + i32。
	if f := frames[0]; len(f) != 18 || binary.LittleEndian.Uint16(f[12:]) != power || int32(binary.LittleEndian.Uint32(f[14:])) != 131 {
		t.Fatalf("PowerLevel 帧异常 % x", f)
	}
	// #2 LevelTitle：12B 头 + idx u16 + u32 长度（含尾 NUL）+ 窄串。
	f := frames[1]
	if binary.LittleEndian.Uint16(f[12:]) != title || int(binary.LittleEndian.Uint32(f[14:])) != len("title025")+1 || string(f[18:len(f)-1]) != "title025" || f[len(f)-1] != 0 {
		t.Fatalf("LevelTitle 帧异常 % x", f)
	}
}

// TestBookViewRowCarriesVarProp 书行 NeiGongLevel / VarPropNo 取书档的档值
// （唐门一内 1 层：Level=1、NeiGongLevel=7）；没补过档回落层数 / 0（无目录
// 的建号档——坐忘功点数＝层数，官服建号行同值）。
func TestBookViewRowCarriesVarProp(t *testing.T) {
	row, err := NeiGongRowFrame(0, rolestate.NeiGongBook{
		ConfigID: "ng_tm_001", StaticData: 2, Level: 1, MaxLevel: 36, NeiGongLevel: 7, VarPropNo: 202001,
	})
	if err != nil {
		t.Fatal(err)
	}
	props := decodeViewRowProps(t, row)
	if props["Level"] != "1" || props["NeiGongLevel"] != "7" || props["VarPropNo"] != "202001" {
		t.Fatalf("书行 Level=%q NeiGongLevel=%q VarPropNo=%q，要 1 / 7 / 202001", props["Level"], props["NeiGongLevel"], props["VarPropNo"])
	}

	row, err = NeiGongRowFrame(0, rolestate.NeiGongBook{ConfigID: "ng_jh_001", StaticData: 1, Level: 2, MaxLevel: 36})
	if err != nil {
		t.Fatal(err)
	}
	props = decodeViewRowProps(t, row)
	if props["NeiGongLevel"] != "2" || props["VarPropNo"] != "0" {
		t.Fatalf("未补档书行 NeiGongLevel=%q VarPropNo=%q，要 2 / 0", props["NeiGongLevel"], props["VarPropNo"])
	}
}

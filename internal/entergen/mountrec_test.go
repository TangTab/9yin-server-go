package entergen

// mountrec_test.go NewRideRec 行帧钉字节（官服「初始账号登陆-任务-入门」
// 8032 线 489.247：0x11 NewRideRec row0 [9513, 6, 46350.0, 1]）。

import (
	"encoding/hex"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

func TestRecordNewRideIndex(t *testing.T) {
	if RecordNewRide != 310 {
		t.Fatalf("NewRideRec 官方下标 %d，要 310", RecordNewRide)
	}
}

func TestNewRideRowsFrames(t *testing.T) {
	mounts := []rolestate.OwnedMount{
		{ArtPack: 9513, DaysLeft: 6, ActivatedDay: 46350.0, Selected: true},
	}
	frames, err := NewRideRowsFrames(0x110fb0db, 0x05559a00, mounts)
	if err != nil {
		t.Fatalf("NewRideRowsFrames: %v", err)
	}
	if len(frames) != 1 {
		t.Fatalf("行帧数 %d，要 1", len(frames))
	}
	want, _ := hex.DecodeString(
		"1100" + "dbb00f11" + "009a5505" + "3601" + "0000" + "0100" +
			"29250000" + "06000000" + "00000000c0a1e640" + "01")
	if string(frames[0]) != string(want) {
		t.Fatalf("行帧字节\n got %x\nwant %x", frames[0], want)
	}
}

func TestNewRideGridFrames(t *testing.T) {
	// 勾选：0x13 col3=1（官服 454.178）。
	selectFrame, err := RecordGridFrame(1, 2, RecordNewRide, 0, NewRideSelectGrid(true))
	if err != nil {
		t.Fatal(err)
	}
	want, _ := hex.DecodeString("1300" + "01000000" + "02000000" + "3601" + "0100" + "0000" + "03" + "01")
	if string(selectFrame) != string(want) {
		t.Fatalf("勾选格字节\n got %x\nwant %x", selectFrame, want)
	}
	// 首次骑上：col1=6 与 col2=46350.0 两帧（官服 457.464）。
	daysFrame, err := RecordGridFrame(1, 2, RecordNewRide, 0, NewRideDaysGrid(6))
	if err != nil {
		t.Fatal(err)
	}
	wantDays, _ := hex.DecodeString("1300" + "01000000" + "02000000" + "3601" + "0100" + "0000" + "01" + "06000000")
	if string(daysFrame) != string(wantDays) {
		t.Fatalf("天数格字节\n got %x\nwant %x", daysFrame, wantDays)
	}
	dayFrame, err := RecordGridFrame(1, 2, RecordNewRide, 0, NewRideDayGrid(46350.0))
	if err != nil {
		t.Fatal(err)
	}
	wantDay, _ := hex.DecodeString("1300" + "01000000" + "02000000" + "3601" + "0100" + "0000" + "02" + "00000000c0a1e640")
	if string(dayFrame) != string(wantDay) {
		t.Fatalf("激活日格字节\n got %x\nwant %x", dayFrame, wantDay)
	}
}

// TestNewRideRowsGenerator 登录整推：行推生成器按名生效（MountPlan 尾项）。
func TestNewRideRowsGenerator(t *testing.T) {
	found := false
	for _, spec := range MountPlan {
		if spec.Name == "NewRideRec" {
			found = true
		}
	}
	if !found {
		t.Fatal("MountPlan 没有 NewRideRec")
	}
	if _, ok := rowGenerators["NewRideRec"]; !ok {
		t.Fatal("rowGenerators 没有 NewRideRec")
	}
	ctx := Context{Identity: Identity{ObjectID: 7, OwnerID: 8},
		State: rolestate.RoleState{Mounts: []rolestate.OwnedMount{{ArtPack: 9513, DaysLeft: 7}}}}
	frames, err := newRideRows(ctx, RecordNewRide)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 1 {
		t.Fatalf("行帧数 %d，要 1", len(frames))
	}
	// 无坐骑零帧。
	empty, err := newRideRows(Context{Identity: ctx.Identity}, RecordNewRide)
	if err != nil {
		t.Fatal(err)
	}
	if len(empty) != 0 {
		t.Fatalf("空坐骑行帧数 %d，要 0", len(empty))
	}
}

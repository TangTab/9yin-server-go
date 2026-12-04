package rolestate

// mounts_test.go 新坐骑存档域：插入序（NewRideRec 行序口径）与 JSON 往返。

import (
	"encoding/json"
	"testing"
)

func TestMountInsertOwnedKeepsOrder(t *testing.T) {
	st := &RoleState{}
	if !MountInsertOwned(st, OwnedMount{ArtPack: 9513, DaysLeft: 7}) {
		t.Fatal("首插应成功")
	}
	if MountInsertOwned(st, OwnedMount{ArtPack: 9513, DaysLeft: 30}) {
		t.Fatal("同号再插应拒绝")
	}
	if st.Mounts[0].DaysLeft != 7 {
		t.Fatalf("同号再插不应改动原行： %+v", st.Mounts[0])
	}
	MountInsertOwned(st, OwnedMount{ArtPack: 9600, DaysLeft: MountDaysPermanent})
	MountInsertOwned(st, OwnedMount{ArtPack: 9100, DaysLeft: 3, Selected: true})
	if len(st.Mounts) != 3 {
		t.Fatalf("行数 %d", len(st.Mounts))
	}
	want := []int32{9100, 9513, 9600}
	for i, id := range want {
		if st.Mounts[i].ArtPack != id {
			t.Fatalf("行序 [%d]=%d，要 %d（升序）：%v", i, st.Mounts[i].ArtPack, id, st.Mounts)
		}
	}
	if MountIndexOf(st, 9513) != 1 || MountIndexOf(st, 12345) != -1 {
		t.Fatalf("MountIndexOf: %d / %d", MountIndexOf(st, 9513), MountIndexOf(st, 12345))
	}
}

func TestMountsJSONRoundTrip(t *testing.T) {
	st := RoleState{Mounts: []OwnedMount{
		{ArtPack: 9513, DaysLeft: 6, ActivatedDay: 46350.0, Selected: true},
		{ArtPack: 9600, DaysLeft: MountDaysPermanent},
	}}
	blob, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	var back RoleState
	if err := json.Unmarshal(blob, &back); err != nil {
		t.Fatal(err)
	}
	if len(back.Mounts) != 2 {
		t.Fatalf("往返行数 %d", len(back.Mounts))
	}
	got := back.Mounts[0]
	if got.ArtPack != 9513 || got.DaysLeft != 6 || got.ActivatedDay != 46350.0 || !got.Selected {
		t.Fatalf("往返首行 %+v", got)
	}
	if back.Mounts[1].DaysLeft != MountDaysPermanent {
		t.Fatalf("永久天数往返 %d，要 %d", back.Mounts[1].DaysLeft, MountDaysPermanent)
	}
}

// TestMountPermanentConstant 与 mountdata.Permanent 同值（各放一份的钉对）。
func TestMountPermanentConstant(t *testing.T) {
	if MountDaysPermanent != -99 {
		t.Fatalf("MountDaysPermanent %d，要 -99", MountDaysPermanent)
	}
}

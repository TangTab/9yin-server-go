package rolestate

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/prop"
)

// BingLuSet：一条写三列的 OpSet；值按 u16 钳位写回；写后恒稠密 12 行；行号越界
// 报错且档不动。
func TestBingLuSet(t *testing.T) {
	var st RoleState
	ops, err := st.BingLuSet(3, BingLuRow{Level: -1, Fill: 70000, Max: 5})
	if err != nil {
		t.Fatalf("BingLuSet: %v", err)
	}
	if len(ops) != 1 || ops[0].Op != prop.OpSet || ops[0].Row != 3 || len(ops[0].Cols) != 3 {
		t.Fatalf("行操作 = %+v，期望一条写第 3 行三格的 OpSet", ops)
	}
	if ops[0].Cells[0].Int == nil || *ops[0].Cells[0].Int != 0 || *ops[0].Cells[1].Int != 0xFFFF || *ops[0].Cells[2].Int != 5 {
		t.Fatalf("操作里的格值应已钳位：%v", ops[0].Cells)
	}
	if len(st.BingLu) != BingLuRowCount || st.BingLu[3] != (BingLuRow{Level: 0, Fill: 0xFFFF, Max: 5}) || st.BingLu[2] != (BingLuRow{}) {
		t.Fatalf("写回档的行错：len=%d row3=%+v", len(st.BingLu), st.BingLu[3])
	}

	// 越界：报错、档不动、无操作。
	before := append([]BingLuRow(nil), st.BingLu...)
	if ops, err := st.BingLuSet(BingLuRowCount, BingLuRow{Level: 1}); !errors.Is(err, prop.ErrRowRange) || ops != nil {
		t.Fatalf("越界应报 ErrRowRange 且无操作：%v %v", ops, err)
	}
	if len(st.BingLu) != len(before) {
		t.Fatal("越界写入不该动档")
	}
	// 简写：越界静默忽略（原口径）。
	var fresh RoleState
	fresh.SetBingLuRow(BingLuRowCount, BingLuRow{Level: 1})
	if len(fresh.BingLu) != 0 {
		t.Fatal("SetBingLuRow 越界应忽略")
	}
}

// ReputeAdd：新声望加行（标志列取调用方给值）、已有声望写数值格且标志列不动；
// 行操作与档一致；旧档（无 flag 键）照常读。
func TestReputeAdd(t *testing.T) {
	var st RoleState
	row, total, added, ops, err := st.ReputeAdd("jianghu", 10, 2)
	if err != nil || row != 0 || total != 10 || !added {
		t.Fatalf("新声望：row=%d total=%d added=%v err=%v", row, total, added, err)
	}
	if len(ops) != 1 || ops[0].Op != prop.OpAppend || ops[0].Row != 0 || len(ops[0].Cols) != 0 {
		t.Fatalf("行操作 = %+v，期望一条 OpAppend", ops)
	}
	if cells := ops[0].Cells; *cells[0].Text != "jianghu" || int32(*cells[1].Int) != 10 || int32(*cells[2].Int) != 2 {
		t.Fatalf("加行的格：%v", cells)
	}
	if len(st.Reputes) != 1 || st.Reputes[0] != (Repute{Name: "jianghu", Count: 10, Flag: 2}) {
		t.Fatalf("写回档的行错：%+v", st.Reputes)
	}

	row, total, added, ops, err = st.ReputeAdd("jianghu", 5, 1)
	if err != nil || row != 0 || total != 15 || added {
		t.Fatalf("已有声望：row=%d total=%d added=%v err=%v", row, total, added, err)
	}
	if len(ops) != 1 || ops[0].Op != prop.OpSet || len(ops[0].Cols) != 1 || ops[0].Cols[0] != 1 || int32(*ops[0].Cells[0].Int) != 15 {
		t.Fatalf("行操作 = %+v，期望一条只写列 1 的 OpSet", ops)
	}
	if st.Reputes[0] != (Repute{Name: "jianghu", Count: 15, Flag: 2}) {
		t.Fatalf("累加不该动标志列：%+v", st.Reputes[0])
	}

	// 简写 AddRepute：标志列取任务奖励的 1。
	row, _, added = st.AddRepute("school", 3)
	if row != 1 || !added || st.Reputes[1].Flag != ReputeFlagTask {
		t.Fatalf("AddRepute 简写：row=%d added=%v %+v", row, added, st.Reputes)
	}

	// 旧档无 flag 键：读进为 0，照常可累加。
	var legacy RoleState
	if err := json.Unmarshal([]byte(`{"reputes":[{"name":"old","count":3}]}`), &legacy); err != nil {
		t.Fatal(err)
	}
	_, total, added, _, err = legacy.ReputeAdd("old", 1, 9)
	if err != nil || total != 4 || added || legacy.Reputes[0].Flag != 0 {
		t.Fatalf("旧档累加：total=%d added=%v err=%v %+v", total, added, err, legacy.Reputes)
	}
	blob, _ := json.Marshal(Repute{Name: "x", Count: 1})
	if string(blob) != `{"name":"x","count":1}` {
		t.Fatalf("标志为 0 时 JSON 不该带 flag 键：%s", blob)
	}
}

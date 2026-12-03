package entergen

// qinggongframes_test.go View46 10 列行、QingGongRec 六行、ActiveQGSkillRec
// 整块 / 行 2 覆写的用例（大轻功系统模型设计书 §六）。

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

func qingGongResetSources(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		SetQingGongRowSource(nil)
		SetQingGongHighLearned(nil)
		SetQingGongActiveSource(nil)
	})
}

func playerIdxBytes(name string) []byte {
	var buf [2]byte
	binary.LittleEndian.PutUint16(buf[:], clientdata.MustPlayerProperty(name).Index)
	return buf[:]
}

func TestQingGongRowFrameTenColumns(t *testing.T) {
	qingGongResetSources(t)
	SetQingGongRowSource(func(id string) (QingGongSkillRowInfo, bool) {
		if id != "QG_JH_gjskill_001" {
			return QingGongSkillRowInfo{}, false
		}
		return QingGongSkillRowInfo{Name: "秘策·云行九霄", Level: 1, MaxLevel: 5,
			VarPropNo: 700101, StaticData: 7001, ItemType: 1005, TotalFillValue: 79600}, true
	})
	props := qingGongViewProps("QG_JH_gjskill_001")
	order := []string{"ConfigID", "Name", "ShowName", "Level", "MaxLevel",
		"VarPropNo", "StaticData", "ItemType", "CurFillValue", "TotalFillValue"}
	if len(props) != len(order) {
		t.Fatalf("行属性数 = %d, want %d", len(props), len(order))
	}
	for i, name := range order {
		if props[i].Index != clientdata.MustPlayerProperty(name).Index {
			t.Fatalf("列 %d 应是 %s (idx %d)", i, name, props[i].Index)
		}
	}
	// Level 列线型＝官方表型 byte（与 View40 / 41 / 43 行同口径）。0x18 行帧是
	// idx＋裸值、不带类型标，写成 int32 客户端会从 MaxLevel 列起整体错位。
	if props[3].Value.Byte != 1 || props[3].Value.Int32 != 0 || props[3].Value.Int64 != 0 {
		t.Fatalf("Level 列应按 byte 写（Byte=%d Int32=%d Int64=%d）",
			props[3].Value.Byte, props[3].Value.Int32, props[3].Value.Int64)
	}
	if entry := clientdata.MustPlayerProperty("Level"); entry.TypeCode != 1 {
		t.Fatalf("官方表 Level 线型 = %d, want 1（byte）——线型变了这里要跟着改", entry.TypeCode)
	}
	// Name 空 → Name/ShowName 两列零省（8 列）。
	SetQingGongRowSource(func(string) (QingGongSkillRowInfo, bool) {
		return QingGongSkillRowInfo{Level: 1, MaxLevel: 1, VarPropNo: 107301,
			StaticData: 1073, ItemType: 1005}, true
	})
	if props := qingGongViewProps("QG_JH_gj_001"); len(props) != 8 {
		t.Fatalf("无名行属性数 = %d, want 8", len(props))
	}
	// VarPropNo 0 → 再零省一列（7 列）。
	SetQingGongRowSource(func(string) (QingGongSkillRowInfo, bool) {
		return QingGongSkillRowInfo{Level: 1, MaxLevel: 1, StaticData: 1073, ItemType: 1005}, true
	})
	if props := qingGongViewProps("x"); len(props) != 7 {
		t.Fatalf("无名无 VarPropNo 行属性数 = %d, want 7", len(props))
	}
	// 编码出口不报错。
	if _, err := QingGongRowFrame(1, "QG_JH_gjskill_001"); err != nil {
		t.Fatal(err)
	}
}

func TestQingGongRowFrameLegacyShape(t *testing.T) {
	qingGongResetSources(t)
	// 未登记数据面：旧行形（只 ConfigID，无 IsActive——官服 10 列没有它）。
	// 0x18 视图行帧是 7B 短帧头（op + vid + slot + count）。
	frame, err := QingGongRowFrame(2, "qinggong_gaojie")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(frame[7:], playerIdxBytes("ConfigID")) {
		t.Fatal("旧行形应含 ConfigID 列")
	}
	if bytes.Contains(frame[7:], playerIdxBytes("IsActive")) {
		t.Fatal("IsActive 已从 View46 行里去掉（官服激活态读 ActiveQGSkillRec）")
	}
}

func TestQingGongRecHighRows(t *testing.T) {
	qingGongResetSources(t)
	ctx := Context{State: rolestate.RoleState{QingGongCategories: []string{"qinggong_4"}},
		Identity: Identity{ObjectID: 1, OwnerID: 1}}
	record := clientdata.MustRecordIndexByName("QingGongRec")
	// 未登记 / 未学：只类别行。
	frames, err := qingGongRows(ctx, record)
	if err != nil || len(frames) != 1 {
		t.Fatalf("未学高阶时行数 = %d (err=%v)", len(frames), err)
	}
	// 已学：类别行 + 六行。
	SetQingGongHighLearned(func(rolestate.RoleState) bool { return true })
	frames, err = qingGongRows(ctx, record)
	if err != nil || len(frames) != 7 {
		t.Fatalf("已学高阶时行数 = %d (err=%v)", len(frames), err)
	}
	if last := frames[len(frames)-1]; !bytes.Contains(last, []byte("qinggong_25\x00")) {
		t.Fatalf("末行应含 qinggong_25: % x", last)
	}
}

func TestQingGongActiveRecBlock(t *testing.T) {
	qingGongResetSources(t)
	state := rolestate.RoleState{}
	// 未登记：零帧。
	frames, err := QingGongActiveRecFrames(1, 1, state)
	if err != nil || len(frames) != 0 {
		t.Fatalf("未登记行源应零帧, got %d (err=%v)", len(frames), err)
	}
	SetQingGongActiveSource(func(rolestate.RoleState) []QingGongActiveRow {
		return []QingGongActiveRow{
			{"", 2}, {"QG_JH_03_001", 3}, {"QG_JH_gj_001", 21},
			{"QG_JH_04_001", 4}, {"", 5}, {"", 6}, {"QG_JH_gjskill_001", 20},
		}
	})
	frames, err = QingGongActiveRecFrames(1, 1, state)
	if err != nil || len(frames) != 1 {
		t.Fatalf("整块应一张 0x11 多行帧, got %d (err=%v)", len(frames), err)
	}
	frame := frames[0]
	if frame[0] != 0x11 {
		t.Fatalf("op = %#x, want 0x11", frame[0])
	}
	if got := binary.LittleEndian.Uint16(frame[12:]); got != 0 {
		t.Fatalf("rowStart = %d, want 0", got)
	}
	if got := binary.LittleEndian.Uint16(frame[14:]); got != 7 {
		t.Fatalf("行数 = %d, want 7", got)
	}
	if !bytes.Contains(frame, []byte("QG_JH_gjskill_001\x00")) {
		t.Fatal("行 6 的 gjskill_001 缺席")
	}
	if !bytes.Contains(frame, []byte("QG_JH_gj_001\x00")) {
		t.Fatal("行 2 的激活槽缺席")
	}
}

func TestQingGongActiveGridFrame(t *testing.T) {
	frame, err := QingGongActiveGridFrame(1, 1, "QG_JH_gj_003", 21)
	if err != nil {
		t.Fatal(err)
	}
	if frame[0] != 0x13 {
		t.Fatalf("op = %#x, want 0x13", frame[0])
	}
	if got := binary.LittleEndian.Uint16(frame[14:]); got != 2 {
		t.Fatalf("行号 = %d, want 2", got)
	}
	if !bytes.Contains(frame, []byte("QG_JH_gj_003\x00")) {
		t.Fatal("col0 覆写值缺席")
	}
}

package entergen

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

func testContext(t *testing.T) Context {
	t.Helper()
	state, err := rolestate.BuildRoleState(rolestate.DefaultBook, 1, "icon\\players\\boy01_create.png", 0)
	if err != nil {
		t.Fatalf("build role state: %v", err)
	}
	return Context{
		Identity: Identity{ObjectID: 1, OwnerID: 1, Sequence: 0x2F05},
		Session:  Session{ClientIP: "1.2.3.4", ServerID: 7100037, ServerName: "侠骨丹心", Account: "lizy86", AccountID: 415016589},
		RoleName: "徐傠囃辭睼",
		State:    state,
	}
}

// TestEntrySceneFrameShape 0x0B 官方 5 属性形：idx178/1468=230/1447/1448/
// 1451=1，seq 注入（官方非常量实证）；Resource=born03（资源键真机实证，
// 尾段 YanYuZhuang 客户端开图报找不到地图文件）。
func TestEntrySceneFrameShape(t *testing.T) {
	frame, err := EntrySceneFrame(Identity{Sequence: 0x2F05, ObjectID: 1, OwnerID: 1},
		`ini\scene\born03_YanYuZhuang`, "born03")
	if err != nil {
		t.Fatal(err)
	}
	if frame[0] != 0x0B || binary.LittleEndian.Uint32(frame[1:]) != 0x2F05 {
		t.Fatalf("head: %x", frame[:8])
	}
	if binary.LittleEndian.Uint32(frame[5:]) != 1 || binary.LittleEndian.Uint32(frame[9:]) != 1 {
		t.Fatalf("obj/own: %x", frame[5:13])
	}
	if binary.LittleEndian.Uint16(frame[13:]) != 5 {
		t.Fatalf("attrs = %d", binary.LittleEndian.Uint16(frame[13:]))
	}
	if !bytes.Contains(frame, []byte("ini\\scene\\born03_YanYuZhuang\x00")) {
		t.Fatalf("config string missing: %x", frame)
	}
	// Resource 属性编码整段断言：idx1448(u16 LE a8 05) + len 7 + "born03\0"
	// ——资源键取 born03（尾段 YanYuZhuang 客户端开图报找不到地图文件）。
	if !bytes.Contains(frame, []byte{0xa8, 0x05, 0x07, 0x00, 0x00, 0x00, 'b', 'o', 'r', 'n', '0', '3', 0x00}) {
		t.Fatalf("resource prop must be born03: %x", frame)
	}
}

// TestRecordFrames 记录族：0x14 挂载 12B + 0x11 行（QingGongRec 单列串）。
func TestRecordFrames(t *testing.T) {
	rec := clientdata.MustRecordIndexByName("QingGongRec")
	mount := RecordMountFrame(0, 1, 1, rec)
	if len(mount) != 12 || mount[0] != 0x14 || mount[1] != 0 ||
		binary.LittleEndian.Uint16(mount[10:]) != rec {
		t.Fatalf("mount frame: %x", mount)
	}
	global := RecordMountFrame(2, 1, 1, clientdata.MustRecordIndexByName("WeatherRec"))
	if global[1] != 2 || binary.LittleEndian.Uint32(global[2:]) != 0 ||
		binary.LittleEndian.Uint32(global[6:]) != 0 {
		t.Fatalf("global mount frame: %x", global)
	}
	row, err := RecordAddCellsFrame(1, 1, rec, []RecordCell{RecordString("qinggong_1")})
	if err != nil {
		t.Fatal(err)
	}
	if row[0] != 0x11 || binary.LittleEndian.Uint16(row[10:]) != rec {
		t.Fatalf("row head: %x", row[:16])
	}
	if !bytes.Contains(row, []byte("qinggong_1\x00")) {
		t.Fatalf("row value: %x", row)
	}
}

// TestRecordFramesNarrowStringNeverZeroLength 窄串列的线型长度恒 ≥ 1（含结尾
// NUL）——线型里没有「0 长度串」。客户端记录行解码器（fxnet2.dll）读完长度
// 先取 data[len-1] 验结尾 NUL，长度 0 时读到缓冲区前 4GiB 处：地址没映射就
// 访问违例（2026-12-12 真机：1341 两行杀怪目标行的 scene 列是 0 长度串，客户端
// 当场崩）；官服九份抓包 58 行目标表的空串一律是「长度 1 + NUL」。
func TestRecordFramesNarrowStringNeverZeroLength(t *testing.T) {
	empty, word := "", "ab"
	for _, c := range []struct {
		name string
		cell *RecordCell
		want []byte
	}{
		{"缺省格", nil, []byte{1, 0, 0, 0, 0}},
		{"零值格", &RecordCell{}, []byte{1, 0, 0, 0, 0}},
		{"空串", &RecordCell{Text: &empty}, []byte{1, 0, 0, 0, 0}},
		{`"ab"`, &RecordCell{Text: &word}, []byte{3, 0, 0, 0, 'a', 'b', 0}},
	} {
		if got := appendRecordCell(nil, 7, c.cell); !bytes.Equal(got, c.want) {
			t.Errorf("窄串列%s = %x, want %x", c.name, got, c.want)
		}
	}
}

// TestAvatarFrame 化身 0x46：头布局 + 字段数覆盖（41 基础 + 5 技能×17
// 列；运行内功身份对只在 CurNeiGong 非空时出现——白板建号无书不带，
// 注入运行书后带）+ 女号 Photo 覆盖。
func TestAvatarFrame(t *testing.T) {
	ctx := testContext(t)
	frame, count := AvatarFrame(ctx, false)
	if frame[0] != 0x28 || frame[1] != 0x46 {
		t.Fatalf("head: %x", frame[:2])
	}
	bodyLen := binary.LittleEndian.Uint32(frame[6:])
	if int(bodyLen)+10 != len(frame) {
		t.Fatalf("body len %d vs frame %d", bodyLen, len(frame))
	}
	if binary.LittleEndian.Uint32(frame[10:]) != 1 || binary.LittleEndian.Uint32(frame[14:]) != 1 {
		t.Fatalf("obj/own: %x", frame[10:18])
	}
	if count != 41+5*17 {
		t.Fatalf("field count = %d (41 base + 5×17 rows)", count)
	}
	if bytes.Contains(frame, []byte("ng_wd_001")) {
		t.Fatal("白板建号无书不应带 CurNeiGong 身份对（idx655 只在运行书非空时出现）")
	}
	// 运行内功身份对：注入运行书（授予链/换书落档形态）后出现。
	ctx.State.NeiGong = []rolestate.NeiGongBook{{ConfigID: "ng_wd_001", StaticData: 5, ItemType: 1002, Level: 30, MaxLevel: 36}}
	ctx.State.CurNeiGong = "ng_wd_001"
	frame, count = AvatarFrame(ctx, false)
	if count != 41+5*17+1 {
		t.Fatalf("field count = %d (41 base + 5×17 rows + CurNeiGong)", count)
	}
	if !bytes.Contains(frame, []byte("ng_wd_001\x00")) {
		t.Fatal("CurNeiGong missing")
	}
	// literal-47 变体：头 + outlen 可读（与注入后的 46 帧同体长）。
	bodyLen = binary.LittleEndian.Uint32(frame[6:])
	f47, _ := AvatarFrame(ctx, true)
	if f47[0] != 0x28 || f47[1] != 0x47 || binary.LittleEndian.Uint32(f47[6:]) != bodyLen {
		t.Fatalf("47 head: %x", f47[:10])
	}
	// 门派：上一个门派与离开方式取存档（fssoloworld school.go）。没离开过门派时
	// LastSchool 仍是外服常量、LeaveSchoolType=0；离开过（如下山 2）换成存档的。
	entry, _ := clientdata.PlayerProperty("LeaveSchoolType")
	intField := func(value int32) []byte {
		return append(binary.LittleEndian.AppendUint16(nil, uint16(entry.Index)), binary.LittleEndian.AppendUint32(nil, uint32(value))...)
	}
	if !bytes.Contains(frame, []byte("school_junzita\x00")) || bytes.Contains(frame, intField(2)) {
		t.Fatal("没离开过门派：LastSchool 应是外服常量、LeaveSchoolType=0")
	}
	ctx.State.School.LastSchool, ctx.State.School.LeaveSchoolType = "school_shaolin", 2
	frame, _ = AvatarFrame(ctx, false)
	if !bytes.Contains(frame, []byte("school_shaolin\x00")) || bytes.Contains(frame, []byte("school_junzita\x00")) ||
		!bytes.Contains(frame, intField(2)) {
		t.Fatal("离开过门派：档案应带存档的 LastSchool 与 LeaveSchoolType")
	}
}

// TestSequenceShape 两段编排：PreReady 含 0x0B/化身/物理流；Ready 含
// 视图簇与 0x1F 尾帧。
func TestSequenceShape(t *testing.T) {
	ctx := testContext(t)
	now := time.Unix(1794415325, 0)
	pre, err := PreReadyFrames(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if pre[0][0] != 0x0B {
		t.Fatalf("pre head op = %#x", pre[0][0])
	}
	var hasAvatar bool
	physicsCount := 0
	for _, f := range pre {
		switch {
		case f[0] == 0x28 && f[1] == 0x46:
			hasAvatar = true
		case f[0] == 0x10 && len(f) >= 13:
			physicsCount++
		}
	}
	if !hasAvatar {
		t.Fatal("pre ready missing avatar 0x28/0x46")
	}
	if physicsCount < 36 {
		t.Fatalf("物理流 0x10 帧 = %d（应 ≥36）", physicsCount)
	}
	ready, err := ReadyFrames(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	last := ready[len(ready)-1]
	if last[0] != 0x1F || len(last) != 25 {
		t.Fatalf("ready tail = %#x len=%d（应 0x1F/25B 位置帧）", last[0], len(last))
	}
	// 白板建号无任务门：pre 不带 Task_Completed 位图行（有门档的行推
	// 覆盖见 TestMountSequenceFrames 注入段）。
	taskCompleted := clientdata.MustRecordIndexByName("Task_Completed")
	for _, f := range pre {
		if f[0] == 0x11 && f[1] == 0 && binary.LittleEndian.Uint16(f[10:]) == taskCompleted {
			t.Fatal("白板建号 pre 不应带 Task_Completed 位图行")
		}
	}
}

// TestCustomMessage TVarList：m655 六值形态。
func TestCustomMessage(t *testing.T) {
	frame, err := CustomMessageFrame(MsgServerIdentity,
		CustomInt(7100037), CustomInt(7100037), CustomWideString("侠骨丹心"),
		CustomInt(7100037), CustomString("lizy86"), CustomInt64(415016589))
	if err != nil {
		t.Fatal(err)
	}
	if frame[0] != 0x1E || binary.LittleEndian.Uint16(frame[1:]) != 7 {
		t.Fatalf("head: %x", frame[:3])
	}
}

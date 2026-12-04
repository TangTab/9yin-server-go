package entergen

// vipframes_test.go vip_info_rec / blend_collect_suit 行帧回归（设计书 §5、§八）：
// 官方 schema 钉死、行值位序、挂载行海带行、套装槽整推 / 改写 / 清表。

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// vipSchemas 两条官方 schema 钉死（列型漂移＝行帧字节全错，先红在这里）。
func TestVipRecordSchemas(t *testing.T) {
	vip, ok := clientdata.RecordSchemaByName("vip_info_rec")
	if !ok {
		t.Fatal("官方表无 vip_info_rec")
	}
	if vip.Index != 41 || !bytes.Equal(vip.ColumnTypes, []byte{1, 1, 4, 2, 3, 4, 3}) {
		t.Fatalf("vip_info_rec 官方形态变了：index=%d cols=%v", vip.Index, vip.ColumnTypes)
	}
	suit, ok := clientdata.RecordSchemaByName("blend_collect_suit")
	if !ok {
		t.Fatal("官方表无 blend_collect_suit")
	}
	if !bytes.Equal(suit.ColumnTypes, []byte{7}) {
		t.Fatalf("blend_collect_suit 列型=%v want [7]", suit.ColumnTypes)
	}
}

// vipRow 拆一条单行 0x11 帧的行体（16B 头之后按 [1 1 4 2 3 4 3] 定宽切）。
func vipRow(t *testing.T, frame []byte) []byte {
	t.Helper()
	const rowLen = 1 + 1 + 8 + 2 + 4 + 8 + 4
	if len(frame) != 16+rowLen {
		t.Fatalf("行帧长=%d want %d", len(frame), 16+rowLen)
	}
	return frame[16:]
}

func TestVipInfoRowFrames(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	st := &rolestate.RoleState{}
	st.VipAddDays(rolestate.VipTypeNormal, 30, now)
	st.VipAddDays(rolestate.VipTypeJingXiu, 7, now.Add(-8 * 86400 * time.Second)) // 已过期
	identity := Identity{ObjectID: 0x2F05, OwnerID: 0x2F06}
	frames, err := VipInfoRowFramesAt(identity, st, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 2 {
		t.Fatalf("帧数=%d want 2（名俊/精修各一行）", len(frames))
	}
	for i, frame := range frames {
		if frame[0] != 0x11 || frame[1] != 0 ||
			binary.LittleEndian.Uint32(frame[2:]) != 0x2F05 || binary.LittleEndian.Uint32(frame[6:]) != 0x2F06 ||
			binary.LittleEndian.Uint16(frame[10:]) != 41 ||
			binary.LittleEndian.Uint16(frame[12:]) != uint16(i) || binary.LittleEndian.Uint16(frame[14:]) != 1 {
			t.Fatalf("帧 %d 头形态错：%x", i, frame[:16])
		}
	}
	// 行 0＝名俊（在期）：type=1 status=1 end=now+30d total=30d。
	row := vipRow(t, frames[0])
	wantEnd := now.Unix() + 30*86400
	if row[0] != 1 || row[1] != 1 ||
		int64(binary.LittleEndian.Uint64(row[2:])) != wantEnd ||
		binary.LittleEndian.Uint16(row[10:]) != 0 ||
		int32(binary.LittleEndian.Uint32(row[12:])) != 30*86400 ||
		int64(binary.LittleEndian.Uint64(row[16:])) != 0 ||
		int32(binary.LittleEndian.Uint32(row[24:])) != 0 {
		t.Fatalf("名俊行值错：%x", row)
	}
	// 行 1＝精修（过期）：type=2 status=0 end 照发（历史到期秒）total=7d。
	row = vipRow(t, frames[1])
	if row[0] != 2 || row[1] != 0 ||
		int32(binary.LittleEndian.Uint32(row[12:])) != 7*86400 {
		t.Fatalf("精修行值错：%x", row)
	}
}

// 活对象重建：倒序删两行 + 一帧批量重加两行（RecordRebuildFrames 同语义）。
func TestVipInfoRebuildFrames(t *testing.T) {
	st := &rolestate.RoleState{}
	identity := Identity{ObjectID: 7, OwnerID: 9}
	frames, err := VipInfoRebuildFrames(identity, st)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 3 { // 2 删 + 1 帧批量加
		t.Fatalf("帧数=%d want 3", len(frames))
	}
	for i, row := range []int{1, 0} {
		frame := frames[i]
		if frame[0] != 0x12 || binary.LittleEndian.Uint16(frame[12:]) != uint16(row) ||
			binary.LittleEndian.Uint16(frame[10:]) != 41 {
			t.Fatalf("删行帧 %d 形态错：%x", i, frame)
		}
	}
	add := frames[2]
	if add[0] != 0x11 || binary.LittleEndian.Uint16(add[10:]) != 41 ||
		binary.LittleEndian.Uint16(add[12:]) != 0 || binary.LittleEndian.Uint16(add[14:]) != 2 {
		t.Fatalf("批量加行帧头形态错：%x", add[:16])
	}
	if rows := vipAddRows(t, add); rows != 2 {
		t.Fatalf("重加行数=%d want 2", rows)
	}
}

// vipAddRows 数多行 0x11 帧的行数（[1 1 4 2 3 4 3] 定宽 28B/行）。
func vipAddRows(t *testing.T, frame []byte) int {
	t.Helper()
	return (len(frame) - 16) / 28
}

// 挂载行海带 vip 两行（登录 / 切图重入的记录行族）。
func TestMountSequenceContainsVipRows(t *testing.T) {
	ctx := testContext(t)
	ctx.State.VipAddDays(rolestate.VipTypeNormal, 30, time.Unix(1_700_000_000, 0))
	frames, err := MountSequenceFrames(ctx)
	if err != nil {
		t.Fatal(err)
	}
	vip := 0
	for _, f := range frames {
		if f[0] == 0x11 && binary.LittleEndian.Uint16(f[10:12]) == 41 {
			vip++
		}
	}
	if vip != 2 {
		t.Fatalf("挂载行海 vip_info_rec 行数=%d want 2", vip)
	}
}

// 套装槽：恒推 4 行（含空槽）、0x13 单槽改写、清表 4 帧。
func TestBlendCollectSuitFrames(t *testing.T) {
	identity := Identity{ObjectID: 0x2F05, OwnerID: 0x2F05}
	st := &rolestate.RoleState{}
	st.AttireSuits[0] = "Tab_b_cloth0001,Tab_b_helmet0001"
	st.AttireSuits[2] = "Tab_b_pants0002"
	frames, err := BlendCollectSuitFrames(identity, st)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 1 {
		t.Fatalf("帧数=%d（4 行一帧）", len(frames))
	}
	frame := frames[0]
	if binary.LittleEndian.Uint16(frame[10:]) != clientdata.MustRecordIndexByName("blend_collect_suit") ||
		binary.LittleEndian.Uint16(frame[12:]) != 0 || binary.LittleEndian.Uint16(frame[14:]) != 4 {
		t.Fatalf("头形态错：%x", frame[:16])
	}
	rows := recordRowBodies(t, frame, clientdata.MustRecordIndexByName("blend_collect_suit"))
	if len(rows) != 4 {
		t.Fatalf("行数=%d want 4（空槽也推，行号恒在）", len(rows))
	}
	read := func(b []byte) string {
		ln := int(binary.LittleEndian.Uint32(b[:4]))
		return string(b[4 : 4+ln-1])
	}
	if read(rows[0]) != "Tab_b_cloth0001,Tab_b_helmet0001" || read(rows[1]) != "" || read(rows[2]) != "Tab_b_pants0002" || read(rows[3]) != "" {
		t.Fatalf("槽内容错：%q %q %q %q", read(rows[0]), read(rows[1]), read(rows[2]), read(rows[3]))
	}

	// 0x13 单槽改写 col0（[12:14]=格数 1、[14:16]=行号）。
	grid, err := BlendCollectSuitGridFrame(identity, 1, "Tab_g_cloth0003")
	if err != nil {
		t.Fatal(err)
	}
	if grid[0] != 0x13 || binary.LittleEndian.Uint16(grid[12:]) != 1 || binary.LittleEndian.Uint16(grid[14:]) != 1 {
		t.Fatalf("0x13 头形态错：%x", grid[:16])
	}
	if _, err := BlendCollectSuitGridFrame(identity, 4, "x"); err == nil {
		t.Fatal("槽 4 越界应拒")
	}

	// 清表：4 帧倒序 0x12。
	clears := BlendCollectSuitClearFrames(0x2F05, 0x2F06)
	if len(clears) != 4 {
		t.Fatalf("清表帧数=%d", len(clears))
	}
	for i, f := range clears {
		if f[0] != 0x12 || binary.LittleEndian.Uint16(f[12:]) != uint16(3-i) {
			t.Fatalf("清表帧 %d 形态错：%x", i, f)
		}
	}
}

// 就绪簇带套装 4 行（登录链；空槽也推）。
func TestReadyFramesContainSuitRows(t *testing.T) {
	ctx := testContext(t)
	frames, err := ReadyFrames(ctx, time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	suit := 0
	suitRec := clientdata.MustRecordIndexByName("blend_collect_suit")
	for _, f := range frames {
		if f[0] == 0x11 && binary.LittleEndian.Uint16(f[10:12]) == suitRec {
			suit++
		}
	}
	if suit != 1 {
		t.Fatalf("就绪簇 blend_collect_suit 帧数=%d want 1（4 行一帧恒推）", suit)
	}
}

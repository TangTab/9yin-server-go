package fssoloworld

// team_test.go 组队最小面（team.go；docs\official\组队系统官服抓包定版.md）：
// 建队簇（0x11 行＋m395＋属性块六条＋m681×2＋m1 三连＋三帧 0x13＋m396）、
// 分配方式 / 品质下限、解散与退队簇（清零＋0x14 卸表＋m395 4）、重入重推、
// 断线清队。

import (
	"encoding/binary"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

// teamFixture 一个站姑苏的在线玩家（带 roleState 与名字）。
func teamFixture(t *testing.T) (*Server, *Player) {
	t.Helper()
	s := newNpcTestServer(t)
	pl := s.players.AddPlayer(51, 0, "")
	pl.State, pl.haveRoleState = PlOnline, true
	pl.Name = "测试侠"
	pl.roleState.Scene = `ini\scene\city02_SuZhou`
	pl.roleState.Resource = "city02_SuZhou"
	pl.roleState.Position = [4]float64{327, 3.7, 759, 1.5}
	return s, pl
}

// teamSend 发一条自定义消息。
func teamSend(t *testing.T, s *Server, pl *Player, id int32, values ...entergen.CustomValue) {
	t.Helper()
	frame, err := entergen.CustomMessageFrame(id, values...)
	if err != nil {
		t.Fatal(err)
	}
	if !s.clientCustom(pl, frame) {
		t.Fatalf("m%d 被拒", id)
	}
}

// teamFramesOfType 数指定 op 的帧（全 target）。
func teamFramesOfType(sent [][]byte, opcode byte) int {
	n := 0
	for _, frame := range sent {
		if len(frame) > 0 && frame[0] == opcode {
			n++
		}
	}
	return n
}

// teamGridCells 收集 rec91 的 0x13 逐格写 (col, byte 值)。
func teamGridCells(sent [][]byte) [][2]int {
	idx := uint16(clientdata.MustRecordIndexByName("team_rec"))
	var out [][2]int
	for _, frame := range sent {
		if len(frame) < 17 || frame[0] != 0x13 || frame[1] != 0 {
			continue
		}
		if binary.LittleEndian.Uint16(frame[10:12]) != idx {
			continue
		}
		col := int(frame[16])
		val := int(frame[17]) // byte 列的值
		out = append(out, [2]int{col, val})
	}
	return out
}

// TestTeamCreateCluster 建队簇：帧形与官服序（0x11 行 → m395 → 0x10×6 →
// m681×2 → m1 三连 → 0x13 c1/c7/c9 → m396）。
func TestTeamCreateCluster(t *testing.T) {
	s, pl := teamFixture(t)
	dump := entryCapture(t)
	teamSend(t, s, pl, 310)
	if pl.team == nil {
		t.Fatal("m310 未建队")
	}
	team := pl.team
	if team.id != 1 || len(team.unique) != 32 {
		t.Fatalf("TeamID/UniqueID: %d/%q", team.id, team.unique)
	}
	sent := dump()
	idx := uint16(clientdata.MustRecordIndexByName("team_rec"))
	// 0x11 rec91 行 0 一条。
	n := 0
	for _, frame := range sent {
		if len(frame) >= 14 && frame[0] == 0x11 && frame[1] == 0 &&
			binary.LittleEndian.Uint16(frame[10:12]) == idx {
			n++
		}
	}
	if n != 1 {
		t.Errorf("应推一条 rec91 行: %d", n)
	}
	// 属性块六条（TeamID 352 / Captain 353 / PickMode 354 / Quality 355 /
	// MemberCount 359 / UniqueID 360）。
	for _, prop := range []uint16{352, 353, 354, 355, 359, 360} {
		if !teamHasPropFrame(sent, prop) {
			t.Errorf("缺属性 %d 帧", prop)
		}
	}
	// m395 [0, 名] 一条；m681 两条（[3,4]/[3,19]）；m396 一条。
	if got := entryCustomFrames(sent, 395); len(got) != 1 {
		t.Errorf("m395 应一条: %d", len(got))
	}
	reg := entryCustomFrames(sent, 681)
	if len(reg) != 2 {
		t.Fatalf("m681 应两条: %d", len(reg))
	}
	if reg[0].Values[1].Int32 != 3 || reg[0].Values[2].Int32 != 4 ||
		reg[1].Values[2].Int32 != 19 {
		t.Errorf("m681 建队形 [3,4]/[3,19]: %+v", reg)
	}
	if got := entryCustomFrames(sent, 396); len(got) != 1 {
		t.Errorf("m396 应一条: %d", len(got))
	} else {
		status := got[0]
		if status.Values[3].Int32 != 1 || status.Values[4].Float32 != 327 ||
			status.Values[5].Int32 != 2 || status.Values[6].Float32 != 759 {
			t.Errorf("m396 坐标键值对: %+v", status.Values)
		}
	}
	// m1 三连：7307（kind 2）→ 默认方式 7325（kind 1）→ 默认品质 7339（kind 1）。
	tips := entryCustomFrames(sent, 1)
	wantKeys := []string{"7307", "7325", "7339"}
	wantKind := []int32{2, 1, 1}
	for i, key := range wantKeys {
		found := false
		for _, tip := range tips {
			if len(tip.Values) >= 3 && tip.Values[2].Text == key && tip.Values[1].Int32 == wantKind[i] {
				found = true
			}
		}
		if !found {
			t.Errorf("建队 m1 三连缺 %s（kind %d）", key, wantKind[i])
		}
	}
	// 三帧 0x13：c1 场景 / c7 实力 / c9 称号（c7 是 byte 列可从 teamGridCells 验）。
	cells := teamGridCells(sent)
	hasC7 := false
	for _, c := range cells {
		if c[0] == 7 {
			hasC7 = true
		}
	}
	if !hasC7 {
		t.Error("建队应 0x13 补 c7 实力")
	}
}

// teamHasPropFrame 0x10 单属性帧里有没有该属性。
func teamHasPropFrame(sent [][]byte, prop uint16) bool {
	for _, frame := range sent {
		if len(frame) < 15 || frame[0] != 0x10 || frame[1] != 0 {
			continue
		}
		if binary.LittleEndian.Uint16(frame[10:12]) != 1 {
			continue // 只看单属性帧
		}
		if binary.LittleEndian.Uint16(frame[12:14]) == prop {
			return true
		}
	}
	return false
}

// TestTeamPickModeAndQuality 分配方式：0x10 prop354＋（≠3）c4 写 0→1 两帧＋m1
// 文案；模式 3 零 c4 帧。品质：只回 m1（官服形）。
func TestTeamPickModeAndQuality(t *testing.T) {
	s, pl := teamFixture(t)
	dump := entryCapture(t)
	teamSend(t, s, pl, 310)
	// 官服试遍 0/1/5/3/2：模式 3（队长分配）例外零 c4 帧。
	for _, mode := range []int32{0, 1, 5, 3, 2} {
		before := len(teamGridCells(dump()))
		teamSend(t, s, pl, 315, entergen.CustomInt(mode))
		cells := teamGridCells(dump())
		added := cells[before:]
		if mode == 3 {
			if len(added) != 0 {
				t.Errorf("模式 3 应零 c4 帧: %+v", added)
			}
		} else if len(added) != 2 || added[0] != [2]int{4, 0} || added[1] != [2]int{4, 1} {
			t.Errorf("模式 %d 应 c4 写 0→1 两帧: %+v", mode, added)
		}
	}
	if pl.team.pickMode != 2 {
		t.Errorf("最终模式应 2（队伍分配）: %d", pl.team.pickMode)
	}
	// 文案键逐档。
	for _, c := range []struct {
		mode int32
		key  string
	}{{0, "7323"}, {1, "7324"}, {5, "7364"}, {3, "7326"}, {2, "7325"}} {
		teamSend(t, s, pl, 315, entergen.CustomInt(c.mode))
		tips := entryCustomFrames(dump(), 1)
		last := tips[len(tips)-1]
		if last.Values[2].Text != c.key {
			t.Errorf("模式 %d 文案应 %s: %s", c.mode, c.key, last.Values[2].Text)
		}
	}
	// 品质 3 → 7340，只回 m1（无 0x10/0x13）。
	propsBefore := teamFramesOfType(dump(), 0x10)
	gridsBefore := len(teamGridCells(dump()))
	teamSend(t, s, pl, 314, entergen.CustomInt(3))
	if pl.team.pickQuality != 3 {
		t.Errorf("品质应 3: %d", pl.team.pickQuality)
	}
	if got := teamFramesOfType(dump(), 0x10); got != propsBefore {
		t.Errorf("品质变更不应推属性帧: %d→%d", propsBefore, got)
	}
	if got := len(teamGridCells(dump())); got != gridsBefore {
		t.Errorf("品质变更不应推 0x13: %d→%d", gridsBefore, got)
	}
	tips := entryCustomFrames(dump(), 1)
	if tips[len(tips)-1].Values[2].Text != "7340" {
		t.Errorf("品质 3 文案应 7340（铜）: %s", tips[len(tips)-1].Values[2].Text)
	}
}

// TestTeamDissolveAndLeave 解散与退队簇同形：属性块清零＋0x14 卸表＋m395 4＋
// m681 [4,4]/[4,19]＋m1；不在队里再发零应答。
func TestTeamDissolveAndLeave(t *testing.T) {
	s, pl := teamFixture(t)
	dump := entryCapture(t)
	send := func(id int32) {
		frame, err := entergen.CustomMessageFrame(id)
		if err != nil {
			t.Fatal(err)
		}
		s.clientCustom(pl, frame)
	}
	// 不在队里：m444/m312/m309/m314/m315 全零应答。
	for _, id := range []int32{444, 312, 309, 314, 315} {
		before := len(dump())
		send(id)
		if len(dump()) != before {
			t.Errorf("无队时 m%d 应零应答", id)
		}
	}
	// 建队 → 解散。
	teamSend(t, s, pl, 310)
	before := len(dump())
	send(444)
	sent := dump()[before:]
	idx := uint16(clientdata.MustRecordIndexByName("team_rec"))
	unmounted := false
	for _, frame := range sent {
		if len(frame) == 12 && frame[0] == 0x14 && frame[1] == 0 &&
			binary.LittleEndian.Uint16(frame[10:12]) == idx {
			unmounted = true
		}
	}
	if !unmounted {
		t.Error("解散应发 0x14 sub=0 rec=91 卸表帧")
	}
	// 属性块清零：TeamID=0（单属性帧 idx 352 值 0）。
	if !teamHasZeroProp(sent, 352) {
		t.Error("解散应清 TeamID=0")
	}
	if got := entryCustomFrames(sent, 395); len(got) != 1 || got[0].Values[1].Int32 != 4 {
		t.Errorf("解散应 m395 [4]: %+v", got)
	}
	reg := entryCustomFrames(sent, 681)
	if len(reg) != 2 || reg[0].Values[1].Int32 != 4 {
		t.Errorf("解散 m681 应 [4,4]/[4,19]: %+v", reg)
	}
	tips := entryCustomFrames(sent, 1)
	if tips[len(tips)-1].Values[2].Text != "7312" {
		t.Errorf("解散文案应 7312: %s", tips[len(tips)-1].Values[2].Text)
	}
	if pl.team != nil {
		t.Error("解散后应出队")
	}
	// 再建 → 退队（29351）。
	teamSend(t, s, pl, 310)
	before = len(dump())
	send(312)
	sent = dump()[before:]
	tips = entryCustomFrames(sent, 1)
	if tips[len(tips)-1].Values[2].Text != "29351" {
		t.Errorf("退队文案应 29351: %s", tips[len(tips)-1].Values[2].Text)
	}
	if pl.team != nil {
		t.Error("退队后应出队")
	}
}

// teamHasZeroProp 属性帧里该属性值是否为 0（[10 t obj4 own4 count2 idx2
// value]——int32 线型值在 [14:18]）。
func teamHasZeroProp(sent [][]byte, prop uint16) bool {
	for _, frame := range sent {
		if len(frame) < 18 || frame[0] != 0x10 || frame[1] != 0 {
			continue
		}
		if binary.LittleEndian.Uint16(frame[10:12]) != 1 ||
			binary.LittleEndian.Uint16(frame[12:14]) != prop {
			continue
		}
		if binary.LittleEndian.Uint32(frame[14:18]) == 0 {
			return true
		}
	}
	return false
}

// TestTeamReentryPush 在队切场景：重入簇重推 rec91 行（含现场景）与属性块。
func TestTeamReentryPush(t *testing.T) {
	s, pl := teamFixture(t)
	dump := entryCapture(t)
	prevGap := sceneSwitchGap
	sceneSwitchGap = 5 * time.Millisecond
	t.Cleanup(func() { sceneSwitchGap = prevGap })
	teamSend(t, s, pl, 310)
	// 同场景传送不走重入簇——切去出生村再回姑苏（世界场景往返）。
	dest := sceneDestination{Config: `ini\scene\born03_yanyuzhuang`, Resource: "born03_yanyuzhuang",
		Position: [4]float64{100, 5, 200, 1.5}}
	if err := s.transferPlayer(pl, dest, "test"); err != nil {
		t.Fatal(err)
	}
	if pending := waitSwitchReady(t, s, pl); pending != nil {
		s.reentryReady(pl, pending)
	}
	sent := dump()
	idx := uint16(clientdata.MustRecordIndexByName("team_rec"))
	rows := 0
	for _, frame := range sent {
		if len(frame) >= 14 && frame[0] == 0x11 && frame[1] == 0 &&
			binary.LittleEndian.Uint16(frame[10:12]) == idx {
			rows++
		}
	}
	if rows != 2 { // 建队 1 ＋ 重入 1
		t.Fatalf("建队＋重入应共 2 条 rec91 行: %d", rows)
	}
	if !teamHasPropFrame(sent, 352) {
		t.Error("重入应重推属性块")
	}
	// 重入行的 c1＝新场景（暮色包就绪簇 0x13 rec=91 c1 的本服对位——一步到位）。
	if scene := teamRowScene(t, sent, idx, 2); scene != `ini\scene\born03_yanyuzhuang` {
		t.Errorf("重入行 c1 应新场景: %q", scene)
	}
	// 断线清队（含 s.teams 表项——漏删会无限累积）。
	s.teamDropOnDisconnect(pl)
	if pl.team != nil || len(s.teams) != 0 {
		t.Errorf("断线应清队并删表项: team=%v teams=%d", pl.team, len(s.teams))
	}
}

// teamRowScene 解第 n 条 rec91 0x11 行的 c1 SCENE（布局 [11 t obj4 own4 rec2
// 行2 数2 列…]：c0 宽串 u32 长度（含 2B NUL）＋数据，随后 c1 窄串）。
func teamRowScene(t *testing.T, sent [][]byte, idx uint16, want int) string {
	t.Helper()
	n := 0
	for _, frame := range sent {
		if len(frame) < 22 || frame[0] != 0x11 || frame[1] != 0 ||
			binary.LittleEndian.Uint16(frame[10:12]) != idx {
			continue
		}
		n++
		if n != want {
			continue
		}
		nameLen := int(binary.LittleEndian.Uint32(frame[16:20]))
		off := 20 + nameLen // c0 宽串数据尾
		if off+4 > len(frame) {
			t.Fatalf("行帧太短: %d", len(frame))
		}
		sceneLen := int(binary.LittleEndian.Uint32(frame[off : off+4]))
		if sceneLen == 0 || off+4+sceneLen > len(frame) {
			t.Fatalf("c1 长度异常: %d", sceneLen)
		}
		return string(frame[off+4 : off+4+sceneLen-1]) // 去 NUL
	}
	t.Fatalf("没有第 %d 条 rec91 行", want)
	return ""
}

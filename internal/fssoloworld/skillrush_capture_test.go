package fssoloworld

// skillrush_capture_test.go 冲锋链与本人回显按官服抓包定版的回归
//（9yin-server-go2\资料\技能*.pcapng 七包；规则见 moveecho.go / skillrush.go 文件头）。

import (
	"encoding/binary"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

func rushF32(v float32) entergen.CustomInboundValue {
	return entergen.CustomInboundValue{Type: 4, Float32: v}
}

func rushI32(v int32) entergen.CustomInboundValue {
	return entergen.CustomInboundValue{Type: 2, Int32: v}
}

// rushWalkUpload C2S 15 地面走上报：[15, id, 7, x, y, z, tx, tz, 速度, 朝向]。
func rushWalkUpload(moveID uint32, x, y, z, tx, tz, speed, orient float32) entergen.CustomInbound {
	return entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		rushI32(clientCustomMovementUpload), rushI32(int32(moveID)), rushI32(moveStateMove),
		rushF32(x), rushF32(y), rushF32(z), rushF32(tx), rushF32(tz), rushF32(speed), rushF32(orient)}}
}

// rushStopUpload C2S 15 停步上报：[15, id, 4, x, y, z, 朝向, 时钟]。
func rushStopUpload(moveID uint32, x, y, z, orient float32) entergen.CustomInbound {
	return entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		rushI32(clientCustomMovementUpload), rushI32(int32(moveID)), rushI32(moveStateStop),
		rushF32(x), rushF32(y), rushF32(z), rushF32(orient), rushI32(15258671)}}
}

// rushTakeoffUpload C2S 15 起跳上报：[15, id, 6, x, y, z, tx, tz, 速度, 时钟]。
func rushTakeoffUpload(moveID uint32, x, y, z, tx, tz, speed float32) entergen.CustomInbound {
	return entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		rushI32(clientCustomMovementUpload), rushI32(int32(moveID)), rushI32(moveStateTakeoff),
		rushF32(x), rushF32(y), rushF32(z), rushF32(tx), rushF32(tz), rushF32(speed), rushI32(15258671)}}
}

// rushAirUpload C2S 15 腾空上报：[15, id, 8, x, y, z, tx, tz, 水平速度, 跳跃速度, 重力, i32, 时钟]。
func rushAirUpload(moveID uint32, x, y, z, tx, tz, hspeed, jump, gravity float32) entergen.CustomInbound {
	return entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		rushI32(clientCustomMovementUpload), rushI32(int32(moveID)), rushI32(moveStateAir),
		rushF32(x), rushF32(y), rushF32(z), rushF32(tx), rushF32(tz), rushF32(hspeed), rushF32(jump), rushF32(gravity),
		rushI32(4), rushI32(15258671)}}
}

// rushIdleUpload C2S 15 静止心跳：[15, id, 5, x, y, z, 0, 校验串, 时钟]。
func rushIdleUpload(moveID uint32, x, y, z float32) entergen.CustomInbound {
	return entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		rushI32(clientCustomMovementUpload), rushI32(int32(moveID)), rushI32(moveStateIdle),
		rushF32(x), rushF32(y), rushF32(z), rushF32(0),
		{Type: 6, Text: "8A7BEA08F5434671B1EBBB0C9AE92783"}, rushI32(15259218)}}
}

// allDestEntries 解出帧里的全部 0x21 条目（entergen.ServerAllDestFrame 布局）。
func allDestEntries(t *testing.T, frames [][]byte) []entergen.AllDestEntry {
	t.Helper()
	var out []entergen.AllDestEntry
	for _, frame := range frames {
		if len(frame) < 3 || frame[0] != 0x21 {
			continue
		}
		count := int(binary.LittleEndian.Uint16(frame[1:]))
		if 3+count*44 != len(frame) {
			t.Fatalf("0x21 帧长 %d 与条目数 %d 不符", len(frame), count)
		}
		for j := 0; j < count; j++ {
			at := 3 + j*44
			u32 := func(o int) uint32 { return binary.LittleEndian.Uint32(frame[at+o:]) }
			f32 := func(o int) float32 { return math.Float32frombits(u32(o)) }
			out = append(out, entergen.AllDestEntry{ObjectID: u32(0), OwnerID: u32(4),
				DestX: f32(8), DestY: f32(12), DestZ: f32(16), DestOrient: f32(20), Speed: f32(24),
				Rotate: f32(28), Motion2: f32(32), Motion3: f32(36), MoveFlags: u32(40)})
		}
	}
	return out
}

// sameAllDest 条目逐字段比对（浮点留 1e-3 容差）。
func sameAllDest(t *testing.T, got []entergen.AllDestEntry, want ...entergen.AllDestEntry) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("0x21 条目数 = %d, want %d\n got: %s", len(got), len(want), allDestText(got))
	}
	for i := range want {
		g, w := got[i], want[i]
		near := func(a, b float32) bool { return math.Abs(float64(a-b)) <= 1e-3 }
		if g.ObjectID != w.ObjectID || g.OwnerID != w.OwnerID || g.MoveFlags != w.MoveFlags ||
			!near(g.DestX, w.DestX) || !near(g.DestY, w.DestY) || !near(g.DestZ, w.DestZ) ||
			!near(g.DestOrient, w.DestOrient) || !near(g.Speed, w.Speed) || !near(g.Rotate, w.Rotate) ||
			!near(g.Motion2, w.Motion2) || !near(g.Motion3, w.Motion3) {
			t.Fatalf("0x21 条目 #%d 不符\n got: %s\nwant: %s", i, allDestText([]entergen.AllDestEntry{g}), allDestText([]entergen.AllDestEntry{w}))
		}
	}
}

func allDestText(entries []entergen.AllDestEntry) string {
	parts := make([]string, 0, len(entries))
	for _, e := range entries {
		parts = append(parts, fmt.Sprintf("{o:%d/%d dst=(%.3f,%.3f,%.3f) o=%.4f spd=%.3f rot=%.4f m=(%.3f,%.3f) f=%#x}",
			e.ObjectID, e.OwnerID, e.DestX, e.DestY, e.DestZ, e.DestOrient, e.Speed, e.Rotate, e.Motion2, e.Motion3, e.MoveFlags))
	}
	return strings.Join(parts, " ")
}

// assertSequence 各片段按序出现在 text 里（片段之间允许夹别的帧）。
func assertSequence(t *testing.T, text string, parts ...string) {
	t.Helper()
	at := 0
	for _, part := range parts {
		i := strings.Index(text[at:], part)
		if i < 0 {
			t.Fatalf("帧序里缺 %q（已对到偏移 %d）:\n got: %s", part, at, text)
		}
		at += i + len(part)
	}
}

// TestMoveEchoMirrorsUploads 本人回显方言（技能*.pcapng 1,836 条本人记录逐条对拍）：
// 标志位＝m15 的 id 原样回写；地面走取行进方向、rotate=±π；停步取上报朝向；起跳 / 腾空取
// 玩家朝向、rotate=0；尾双槽＝最近一条腾空上报的（跳跃速度, 重力）；静止心跳与手动格挡期间静默。
func TestMoveEchoMirrorsUploads(t *testing.T) {
	f := newSkillFixture(t)
	s, pl := f.s, f.pl
	pl.setWireIdent(wireIdent{objectID: 42, ownerID: 99})
	self := func(e entergen.AllDestEntry) entergen.AllDestEntry {
		e.ObjectID, e.OwnerID = 42, 99
		return e
	}

	// 地面走：目的地＝上报目的地、Y 取服务端位置、角度＝行进方向、速度、rotate=+π。
	s.handleMovementUpload(pl, rushWalkUpload(0x00000F01, 100, 5, 200, 101, 200, 4.5, 0.3))
	sameAllDest(t, allDestEntries(t, f.take()), self(entergen.AllDestEntry{
		DestX: 101, DestY: 5, DestZ: 200, DestOrient: float32(math.Pi / 2), Speed: 4.5, Rotate: float32(math.Pi), MoveFlags: 0x00000F01}))

	// 右转（东 → 北）：rotate 取最短转向的方向（−π）。
	s.handleMovementUpload(pl, rushWalkUpload(0x00000F01, 101, 5, 200, 101, 202, 4.5, 4.7))
	sameAllDest(t, allDestEntries(t, f.take()), self(entergen.AllDestEntry{
		DestX: 101, DestY: 5, DestZ: 202, Speed: 4.5, Rotate: float32(-math.Pi), MoveFlags: 0x00000F01}))

	// 停步：目的地＝上报位、角度＝上报朝向、速度 0。
	s.handleMovementUpload(pl, rushStopUpload(0xA0000700, 101, 5, 202, 1.25))
	sameAllDest(t, allDestEntries(t, f.take()), self(entergen.AllDestEntry{
		DestX: 101, DestY: 5, DestZ: 202, DestOrient: 1.25, MoveFlags: 0xA0000700}))

	// 起跳：角度取玩家朝向（1.25）、rotate=0。
	s.handleMovementUpload(pl, rushTakeoffUpload(0xA0002A03, 101, 5, 202, 103, 202, 3))
	sameAllDest(t, allDestEntries(t, f.take()), self(entergen.AllDestEntry{
		DestX: 103, DestY: 5, DestZ: 202, DestOrient: 1.25, Speed: 3, MoveFlags: 0xA0002A03}))

	// 腾空带 (5.5, 9.8)：本条与其后每条记录的尾双槽都带着。
	s.handleMovementUpload(pl, rushAirUpload(0x00002402, 101, 6, 202, 103, 202, 3, 5.5, 9.8))
	sameAllDest(t, allDestEntries(t, f.take()), self(entergen.AllDestEntry{
		DestX: 103, DestY: 6, DestZ: 202, DestOrient: 1.25, Speed: 3, Motion2: 5.5, Motion3: 9.8, MoveFlags: 0x00002402}))
	s.handleMovementUpload(pl, rushStopUpload(0xA0000700, 103, 5, 202, 1.25))
	sameAllDest(t, allDestEntries(t, f.take()), self(entergen.AllDestEntry{
		DestX: 103, DestY: 5, DestZ: 202, DestOrient: 1.25, Motion2: 5.5, Motion3: 9.8, MoveFlags: 0xA0000700}))

	// 静止心跳（state 5）：不回显。
	s.handleMovementUpload(pl, rushIdleUpload(0xA0004F00, 103, 5, 202))
	if got := f.take(); len(got) != 0 {
		t.Fatalf("静止心跳不应回显: %v", describeFrames(t, got, f.origin))
	}

	// 手动格挡期间整段静默（2433 真机：漂移被回显成行走记录会撤架势）。
	pl.parryMu.Lock()
	pl.parrying = true
	pl.parryMu.Unlock()
	s.handleMovementUpload(pl, rushWalkUpload(0x00000F01, 103, 5, 202, 104, 202, 0.3, 1.25))
	if got := f.take(); len(got) != 0 {
		t.Fatalf("手动格挡期间不应回显: %v", describeFrames(t, got, f.origin))
	}
	pl.parryMu.Lock()
	pl.parrying = false
	pl.parryMu.Unlock()

	// 没有方向的行进帧（目的地就是当前位置）：按停止记录的取法，角度取玩家朝向。
	s.handleMovementUpload(pl, rushWalkUpload(0x00000F01, 103, 5, 202, 103, 202, 0, 1.9))
	sameAllDest(t, allDestEntries(t, f.take()), self(entergen.AllDestEntry{
		DestX: 103, DestY: 5, DestZ: 202, DestOrient: 1.25, Motion2: 5.5, Motion3: 9.8, MoveFlags: 0x00000F01}))

	// 位移镜像：地面走 / 停步落地，起跳 / 腾空 / 轻功布局离地。
	pl.move = moveEchoState{}
	s.handleMovementUpload(pl, rushStopUpload(0xA0000700, 102, 5, 200, 0))
	f.take()
	if s.playerAirborne(pl, 5, 8) {
		t.Fatal("停步后应判落地")
	}
	// 高差 3m 的近距目标：档位仍看镜像，不看高度差。
	s.handleMovementUpload(pl, rushWalkUpload(0x00000F01, 102, 5, 200, 103, 200, 4.5, 0))
	f.take()
	if s.playerAirborne(pl, 5, 8) {
		t.Fatal("地面走（哪怕打着高 3m 的目标）应判落地")
	}
	s.handleMovementUpload(pl, rushAirUpload(0x00002402, 102, 5, 200, 103, 200, 3, 5.5, 9.8))
	f.take()
	if !s.playerAirborne(pl, 5, 5) {
		t.Fatal("腾空上报后应判离地（与目标高差无关）")
	}
}

// TestRushSyncEntry 冲刺同步条目（官服 c61 后 0~234ms 的 0x21 条目，0x4701 / 0x4704）：
// 目的地＝c61 落点（地面档 Y 取目标平面）、角度朝目标、速度取逐技表；与下一条本人回显同帧
// （同步条目在前）；其间没有回显则 rushSyncFlushDelay 兜底单发；落地先到就作废；冲锋在途
// 行进上报不回显、停步上报照回。
func TestRushSyncEntry(t *testing.T) {
	f := newCombatFixture(t, 6, map[string]string{"MaxLife": "9000"})
	s, pl := f.s, f.pl
	grant := func() {
		f.s.handleSkillCast(f.pl, castMessage(rushSkill, 97, 5, 200, 1.571, f.target(), 106, 5, 200))
		f.take()
		f.s.handleRushApproach(f.pl, moveMessage(220, 101.5, 5, 200, 0, nil))
		f.take()
	}
	syncWant := entergen.AllDestEntry{DestX: 104.5, DestY: 5, DestZ: 200, DestOrient: float32(math.Pi / 2),
		Speed: 25, Rotate: float32(2 * math.Pi), MoveFlags: 0x4701}

	// （起手 9m 带外暂存，4.5m 的接近上报进带授予，落点 104.5。）
	// 1. 下一条本人回显（停步）带上同步条目，同帧两条、同步在前。
	grant()
	s.handleMovementUpload(pl, rushStopUpload(0xA0000700, 104.5, 5, 200, 1.571))
	entries := allDestEntries(t, f.take())
	if len(entries) != 2 {
		t.Fatalf("同步条目应与下一条本人回显同帧（2 条）: %s", allDestText(entries))
	}
	entries[0].ObjectID, entries[0].OwnerID = 0, 0
	sameAllDest(t, entries[:1], syncWant)
	if entries[1].MoveFlags != 0xA0000700 || entries[1].Speed != 0 {
		t.Fatalf("第二条应是停步回显: %s", allDestText(entries[1:]))
	}
	tail := int32(1)
	s.handleDashLanding(pl, moveMessage(212, 104.5, 5, 200, 0, &tail))
	f.take()
	f.finish()

	// 2. 没有回显：rushSyncFlushDelay 兜底单发（独立 0x21、单条）。
	f2 := newCombatFixture(t, 6, map[string]string{"MaxLife": "9000"})
	// 镜像朝向 3.0（＞朝目标的 1.571）：转向号取最短转向的方向（−2π）。
	f2.s.handleMovementUpload(f2.pl, rushStopUpload(0xA0000700, 97, 5, 200, 3.0))
	f2.take()
	f2.s.handleSkillCast(f2.pl, castMessage(rushSkill, 97, 5, 200, 1.571, f2.target(), 106, 5, 200))
	f2.take()
	f2.s.handleRushApproach(f2.pl, moveMessage(220, 101.5, 5, 200, 0, nil))
	f2.take()
	f2.advance(rushSyncFlushDelay - time.Millisecond)
	f2.s.CombatPump()
	if got := f2.take(); len(got) != 0 {
		t.Fatalf("兜底时延之前不应单发: %v", got)
	}
	f2.advance(time.Millisecond)
	f2.s.CombatPump()
	syncNeg := syncWant
	syncNeg.Rotate = float32(-2 * math.Pi)
	entries = allDestEntries(t, f2.take())
	entries[0].ObjectID, entries[0].OwnerID = 0, 0
	sameAllDest(t, entries, syncNeg)

	// 3. 落地先到：同步条目作废，兜底时延到了也不发。
	f3 := newCombatFixture(t, 6, map[string]string{"MaxLife": "9000"})
	f3.s.handleSkillCast(f3.pl, castMessage(rushSkill, 97, 5, 200, 1.571, f3.target(), 106, 5, 200))
	f3.take()
	f3.s.handleRushApproach(f3.pl, moveMessage(220, 101.5, 5, 200, 0, nil))
	f3.take()
	f3.s.handleDashLanding(f3.pl, moveMessage(212, 104.5, 5, 200, 0, &tail))
	f3.take()
	f3.advance(rushSyncFlushDelay + time.Second)
	f3.s.CombatPump()
	f3.advance(rushSyncFlushDelay + time.Second)
	f3.s.CombatPump()
	if got := allDestEntries(t, f3.take()); len(got) != 0 {
		t.Fatalf("落地后不应再发同步条目: %s", allDestText(got))
	}
	f3.finish()

	// 4. 冲锋在途：行进上报不回显；停步上报照回（不带同步条目以外的内容）。
	f4 := newCombatFixture(t, 6, map[string]string{"MaxLife": "9000"})
	f4.s.handleSkillCast(f4.pl, castMessage(rushSkill, 97, 5, 200, 1.571, f4.target(), 106, 5, 200))
	f4.take()
	f4.s.handleRushApproach(f4.pl, moveMessage(220, 101.5, 5, 200, 0, nil))
	f4.take()
	f4.advance(rushSyncFlushDelay + time.Millisecond)
	f4.s.CombatPump()
	f4.take() // 同步条目已单发
	f4.s.handleMovementUpload(f4.pl, rushWalkUpload(0x00000F01, 104.5, 5, 200, 105, 200, 4.5, 1.571))
	if got := f4.take(); len(got) != 0 {
		t.Fatalf("冲锋在途的行进上报不应回显: %v", got)
	}
	f4.s.handleMovementUpload(f4.pl, rushStopUpload(0xA0000700, 104.5, 5, 200, 1.571))
	entries = allDestEntries(t, f4.take())
	if len(entries) != 1 || entries[0].MoveFlags != 0xA0000700 {
		t.Fatalf("冲锋在途的停步上报应照回: %s", allDestText(entries))
	}
	f4.s.handleDashLanding(f4.pl, moveMessage(212, 104.5, 5, 200, 0, &tail))
	f4.take()
	f4.finish()
}

// TestSkillRushInBandPressGrantsImmediately 带内按压按下即冲锋（2026-12-07 用户裁决：走向目标
// 不由服务端控制，服务端只管冲锋）：受理簇里直接接 c61 授予簇（CurSkillID → CurSkillTarget →
// c61 → CantMove/CantParry=1 → 冷却 / 消耗 → m707[15]），没有 m25 / PauseSkill，不等客户端的
// 接近上报、也没有补授定时器（形同官服再武装 技能4 187.197）。
func TestSkillRushInBandPressGrantsImmediately(t *testing.T) {
	f := newCombatFixture(t, 6, map[string]string{"MaxLife": "9000"}) // 怪在 (106,5,200)
	s, pl := f.s, f.pl
	s.handleSkillCast(pl, castMessage(rushSkill, 100, 5, 200, 1.571, f.target(), 106, 5, 200)) // 6m ∈ (3.5, 6.5]
	got := wantText(combatText(s, pl, f.monster, f.take()))
	if strings.Contains(got, "m25(") || strings.Contains(got, "PauseSkill=") {
		t.Fatalf("带内按压不应先暂存: %s", got)
	}
	assertSequence(t, got, "CurSkillID="+rushSkill, "CurSkillTarget=",
		"m24(me,i:61,f:104.500,f:6.000,f:200.000,i:1,s:qg_fastrun_0h_01) | me:CantMove=1 | me:CantParry=1", "m707(i:15)")
	pl.combat.mu.Lock()
	granted := pl.combat.staged != nil && pl.combat.staged.granted
	pl.combat.mu.Unlock()
	if !granted {
		t.Fatal("带内按压受理后应即处于已授予态")
	}
	// 其后客户端零上报：只剩冲刺同步条目按 rushSyncFlushDelay 单发（0x21），没有第二次授予。
	f.advance(rushSyncFlushDelay + time.Millisecond)
	s.CombatPump()
	if got := f.take(); len(got) != 1 || got[0][0] != 0x21 {
		t.Fatalf("带内按压后零上报只应单发同步条目: %s", wantText(combatText(s, pl, f.monster, got)))
	}
	// m212 到位：落地簇照发。
	tail := int32(1)
	s.handleDashLanding(pl, moveMessage(212, 104.5, 5, 200, 0, &tail))
	if got := wantText(combatText(s, pl, f.monster, f.take())); !strings.Contains(got, "m26()") || !strings.Contains(got, "m19(") {
		t.Fatalf("落地簇应照发: %s", got)
	}
	// 其后是照常的命中结算：整段里没有第二次授予。
	f.advance(3 * time.Second)
	s.CombatPump()
	if got := wantText(combatText(s, pl, f.monster, f.take())); strings.Contains(got, "i:61,") {
		t.Fatalf("带内按压只授予一次: %s", got)
	}
	f.finish()
}

// TestSkillRushApproachIsClientDriven 走向目标不由服务端控制：带外按压只回暂存簇；此后客户端
// 自己的走上报，服务端只按原样回显本人记录（标志位＝m15 的 id、目的地＝上报目的地），不排
// 任何服务端自己发起的驱动条目、不发 c61；上报进带那一刻才授予冲锋。
func TestSkillRushApproachIsClientDriven(t *testing.T) {
	f := newSkillFixture(t)
	s, pl := f.s, f.pl
	target := testTarget
	s.handleSkillCast(pl, castMessage(rushSkill, 94, 5, 200, 1.571, &target, 110, 5, 200)) // 16m 带外
	staged := strings.Join(describeFrames(t, f.take(), f.origin), " | ")
	assertSequence(t, staged, "CurSkillID="+rushSkill, "m25(i:30000,s:skill_pause) | PauseSkill="+rushSkill+" | m707(i:15)")
	if strings.Contains(staged, "i:61,") {
		t.Fatalf("带外按压不应授予: %s", staged)
	}
	// 客户端自己走近：14 / 11 / 8m 仍在带外——每条上报只换回它自己的回显。
	for _, x := range []float32{96, 99, 102} {
		s.handleMovementUpload(pl, rushWalkUpload(0x00000F01, x, 5, 200, 110, 200, 4.5, 1.571))
		frames := f.take()
		text := strings.Join(describeFrames(t, frames, f.origin), " | ")
		if strings.Contains(text, "i:61,") || strings.Contains(text, "f:0x470") {
			t.Fatalf("走近过程中服务端不该发 c61 / 冲刺同步条目: %s", text)
		}
		entries := allDestEntries(t, frames)
		if len(entries) != 1 || entries[0].MoveFlags != 0x00000F01 || entries[0].DestX != 110 {
			t.Fatalf("带外的走上报只应换回它自己的回显（x=%v）: %s", x, allDestText(entries))
		}
	}
	// 进带（5m）的那条上报才授予：从上报位起冲，落点＝目标身前 1.5m。
	s.handleMovementUpload(pl, rushWalkUpload(0x00000F01, 105, 5, 200, 110, 200, 4.5, 1.571))
	text := strings.Join(describeFrames(t, f.take(), f.origin), " | ")
	assertSequence(t, text, "m24(o:1/1,i:61,f:108.500,f:6.000,f:200.000,i:1,s:qg_fastrun_0h_01)", "CantMove=1 | CantParry=1")
	if state := f.combatStateText(); !strings.Contains(state, "staged=true locked=true") {
		t.Errorf("进带授予后会话态不符: %s", state)
	}
}

// TestSkillRushRearmDeniedPressKeepsRush 冲锋在途再按被闸门拒掉的技能（冷却中）：零应答，
// 在途的冲锋不取消，落地簇照发。
func TestSkillRushRearmDeniedPressKeepsRush(t *testing.T) {
	f := newCombatFixture(t, 6, map[string]string{"MaxLife": "9000"})
	s, pl := f.s, f.pl
	s.handleSkillCast(pl, castMessage(rushSkill, 97, 5, 200, 1.571, f.target(), 106, 5, 200))
	f.take()
	s.handleRushApproach(pl, moveMessage(220, 101.5, 5, 200, 0, nil))
	f.take()
	s.handleSkillCast(pl, castMessage(rushSkill, 104.5, 5, 200, 1.571, f.target(), 106, 5, 200))
	if got := f.take(); len(got) != 0 {
		t.Fatalf("冷却中的再按应零应答、不取消在途冲锋: %s", wantText(combatText(s, pl, f.monster, got)))
	}
	pl.combat.mu.Lock()
	staged, granted := pl.combat.staged != nil, pl.combat.staged != nil && pl.combat.staged.granted
	pl.combat.mu.Unlock()
	if !staged || !granted {
		t.Fatalf("在途冲锋应保持: staged=%t granted=%t", staged, granted)
	}
	tail := int32(1)
	s.handleDashLanding(pl, moveMessage(212, 104.5, 5, 200, 0, &tail))
	if got := wantText(combatText(s, pl, f.monster, f.take())); !strings.Contains(got, "m26()") {
		t.Fatalf("落地簇应照发: %s", got)
	}
	f.finish()
}

// TestSkillRushWalkInRelease 带外按压后客户端自己走到位（m212 尾值无关，官服技能 884）：
// 没发过 c61，走步行落地簇——冷却 / 消耗此刻才结算；到位位哪怕落在冲锋带内也不补发 c61。
func TestSkillRushWalkInRelease(t *testing.T) {
	f := newSkillFixture(t)
	s, pl := f.s, f.pl
	target := testTarget
	cast, _ := parseSkillCast(castMessage(rushSkill, 100, 5, 200, 1, &target, 110, 5, 200).Values)
	s.planSkillCast(pl, rushTestDef(t, s, pl, 0), cast)
	f.take()

	tail := int32(0)
	s.handleDashLanding(pl, moveMessage(212, 104.3, 5, 200, 0, &tail))
	landing := "loc(104.300,5.000,200.000,1.571)"
	f.assertFrames(t, f.take(),
		"PauseSkill= | m26() | "+cdInsert("0", "5828", "+0ms", "+6000ms", teamNone)+" | "+
			cdInsert("1", catWindow, "+0ms", "+1000ms", teamNone)+" | "+
			cdInsert("2", "50000", "+0ms", "+7000ms", "50124")+" | MPRatio=94 | MP=52 | QingGongPoint=140 | "+landing+" | "+
			"m337(o:1/1,f:104.300,f:5.000,f:200.000,f:1.571,i:0) | LastWGHit=100.000 | "+
			"m24("+testTargetText+",i:40,i:1,o:1/1) | "+
			"m19(o:1/1,"+testTargetText+",s:"+rushSkill+",i:1500,i:1500,f:105.170,f:5.000,f:200.000,f:1.571,"+
			"f:0.870,f:110.900,f:5.000,f:200.000,f:2.617,f:0.900,i:0,f:0.000,i:1,i:1,f:0.000,"+
			"f:110.000,f:5.000,f:200.000) | CantMove=1 | CantParry=1")
	if state := f.combatStateText(); state != `cur="CS_jh_cqgf01" rows=3 mp=52 qgp=140 staged=false locked=true` {
		t.Errorf("步行落地后会话态不符: %s", state)
	}
}

// rushTestDef 冲锋技定义（castRange=0 取原值）。
func rushTestDef(t *testing.T, s *Server, pl *Player, castRange float64) skilldata.Definition {
	t.Helper()
	def, ok := s.skillDefinition(pl, rushSkill)
	if !ok {
		t.Fatal("冲锋技定义缺席")
	}
	if castRange > 0 {
		def.CastRange = castRange
		def.TargetShape.Para2 = castRange
	}
	return def
}

// TestMoveEchoFlightLayoutAndMotionPacket 轻功布局的 state 7（目的地是三维点）按离地记、回显
// 目的地取 (tx, ty, tz)；67B 位移包只记镜像不回显。
func TestMoveEchoFlightLayoutAndMotionPacket(t *testing.T) {
	f := newSkillFixture(t)
	s, pl := f.s, f.pl
	pl.setWireIdent(wireIdent{objectID: 42, ownerID: 99})
	// 轻功布局：[6..8]＝目的地 xyz（tz 是坐标量级）、[9]＝速度。回显取空中形：目的地＝三维
	// 目的点、角度＝玩家朝向（2.5，不是航向）、rotate=0。
	s.handleMovementUpload(pl, rushStopUpload(0xA0000700, 100, 6, 200, 2.5))
	f.take()
	flight := entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		rushI32(clientCustomMovementUpload), rushI32(0x00000F01), rushI32(moveStateMove),
		rushF32(100), rushF32(6), rushF32(200), rushF32(101), rushF32(6.5), rushF32(202), rushF32(9), rushI32(6)}}
	s.handleMovementUpload(pl, flight)
	entries := allDestEntries(t, f.take())
	entries[0].ObjectID, entries[0].OwnerID = 0, 0
	sameAllDest(t, entries, entergen.AllDestEntry{DestX: 101, DestY: 6.5, DestZ: 202,
		DestOrient: 2.5, Speed: 9, MoveFlags: 0x00000F01})
	if !s.playerAirborne(pl, 5, 5) {
		t.Fatal("轻功布局的位移上报应判离地")
	}

	// 67B 位移包：不回显，但镜像照记（停步落地 + 朝向）。
	s.clientActivity(pl, motionPacketOf(moveStateStop, 101, 5, 202, 2.5))
	if got := f.take(); len(got) != 0 {
		t.Fatalf("67B 位移包不应回显: %v", describeFrames(t, got, f.origin))
	}
	if s.playerAirborne(pl, 5, 5) {
		t.Fatal("67B 停步包后应判落地")
	}
	s.handleMovementUpload(pl, rushTakeoffUpload(0xA0002A03, 101, 5, 202, 103, 202, 3))
	if entries = allDestEntries(t, f.take()); entries[0].DestOrient != 2.5 {
		t.Fatalf("67B 停步包的朝向应进镜像（起跳回显角度取它）: %s", allDestText(entries))
	}
	s.clientActivity(pl, motionPacketOf(moveStateStop, 101, 5, 202, 2.5))
	if got := f.take(); len(got) != 0 || s.playerAirborne(pl, 5, 5) {
		t.Fatalf("67B 停步包应落地且不回显: %v", describeFrames(t, got, f.origin))
	}
	s.clientActivity(pl, motionPacketOf(moveStateAir, 101, 6, 202, 2.5))
	if !s.playerAirborne(pl, 6, 6) {
		t.Fatal("67B 腾空包后应判离地")
	}
}

// TestRushSyncSpeedTable 冲刺同步条目速度：逐技实测表（hyjf02 地面 29、wuji_lyfh05 55/45）、
// 范围点地 35/25、其余取面板档速 25/15（＋面板 Add）。
func TestRushSyncSpeedTable(t *testing.T) {
	f := newSkillFixture(t)
	s, pl := f.s, f.pl
	for _, tc := range []struct {
		skill          string
		airborne, area bool
		want           float64
	}{
		{"CS_jz_lyfh02", false, false, 25}, {"CS_jz_lyfh02", true, false, 15},
		{"CS_jh_hyjf02", false, false, 29}, {"CS_jh_hyjf02", true, false, 15},
		{"wuji_CS_jz_lyfh05", false, false, 55}, {"wuji_CS_jz_lyfh05", true, false, 45},
		{"CS_jh_hyjf07", false, true, 35}, {"CS_jh_hyjf07", true, true, 25},
	} {
		if got := s.rushSyncSpeed(pl, skilldata.Definition{ID: tc.skill}, tc.airborne, tc.area); got != tc.want {
			t.Errorf("rushSyncSpeed(%s, air=%t, area=%t) = %v, want %v", tc.skill, tc.airborne, tc.area, got, tc.want)
		}
	}
	pl.panel = map[string]float64{"AirRushSpeedAdd": 5}
	if got := s.rushSyncSpeed(pl, skilldata.Definition{ID: "CS_jz_lyfh02"}, true, false); got != 20 {
		t.Errorf("面板 AirRushSpeedAdd=+5 后空中档速 = %v, want 20", got)
	}
}

// TestRushSyncEntryAir 空中档同步条目：0x4704、Y 取 c61 落点 y（目标 y+1）、速度取空中档、
// 尾双槽＝最近一条腾空上报的参数。
func TestRushSyncEntryAir(t *testing.T) {
	f := newCombatFixture(t, 6, map[string]string{"MaxLife": "9000"})
	s, pl := f.s, f.pl
	s.handleMovementUpload(pl, rushAirUpload(0x00002402, 100, 5, 200, 101, 200, 3, 5.5, 9.8))
	f.take()
	s.handleSkillCast(pl, castMessage(rushSkill, 100, 5, 200, 1.571, f.target(), 106, 5, 200))
	f.take()
	f.advance(rushSyncFlushDelay + time.Millisecond)
	s.CombatPump()
	entries := allDestEntries(t, f.take())
	entries[0].ObjectID, entries[0].OwnerID = 0, 0
	sameAllDest(t, entries, entergen.AllDestEntry{DestX: 104.5, DestY: 6, DestZ: 200, DestOrient: float32(math.Pi / 2),
		Speed: 15, Rotate: float32(2 * math.Pi), Motion2: 5.5, Motion3: 9.8, MoveFlags: 0x4704})
}

// TestRushStageVoidOnFightSessionEnd 切图 / 重进 / 下线收束战斗会话时在途的冲锋一并作废（不发帧）：
// 落地兜底、暂存到期到点都不再发帧。
func TestRushStageVoidOnFightSessionEnd(t *testing.T) {
	f := newCombatFixture(t, 6, map[string]string{"MaxLife": "9000"})
	s, pl := f.s, f.pl
	s.handleSkillCast(pl, castMessage(rushSkill, 97, 5, 200, 1.571, f.target(), 106, 5, 200)) // 9m 带外暂存
	f.take()
	s.endFightSession(pl, "test")
	pl.combat.mu.Lock()
	staged := pl.combat.staged != nil
	pl.combat.mu.Unlock()
	if staged {
		t.Fatal("战斗会话收束后暂存态应作废")
	}
	f.advance(rushLandingWatch + 31*time.Second)
	s.CombatPump()
	if got := wantText(combatText(s, pl, f.monster, f.take())); strings.Contains(got, "i:61,") || strings.Contains(got, "m26()") || strings.Contains(got, "CurSkillID=") {
		t.Fatalf("会话收束后到期不该再发帧: %s", got)
	}

	// 已授予的在途冲锋同样作废：落地兜底到点不发落地簇。
	f2 := newCombatFixture(t, 6, map[string]string{"MaxLife": "9000"})
	f2.s.handleSkillCast(f2.pl, castMessage(rushSkill, 97, 5, 200, 1.571, f2.target(), 106, 5, 200))
	f2.take()
	f2.s.handleRushApproach(f2.pl, moveMessage(220, 101.5, 5, 200, 0, nil))
	f2.take()
	f2.s.endFightSession(f2.pl, "test")
	f2.advance(rushLandingWatch + time.Second)
	f2.s.CombatPump()
	if got := wantText(combatText(f2.s, f2.pl, f2.monster, f2.take())); strings.Contains(got, "m26()") || strings.Contains(got, "m19(") {
		t.Fatalf("会话收束后落地兜底不该再发落地簇: %s", got)
	}
}

// TestSkillRushReportInsideDirectBandDoesNotGrant 暂存中的进带判定以直收带为下界（官服 76 次授予
// 里地面档最近 3.79m，没有直收带内授予的样本）：落到直收带内的上报不授予，等 m212 步行落地。
func TestSkillRushReportInsideDirectBandDoesNotGrant(t *testing.T) {
	f := newSkillFixture(t)
	s, pl := f.s, f.pl
	target := testTarget
	s.handleSkillCast(pl, castMessage(rushSkill, 97, 5, 200, 1, &target, 106, 5, 200))
	f.take()
	s.handleRushApproach(pl, moveMessage(220, 104.5, 5, 200, 0, nil)) // 距目标 1.5m（直收带内）
	if got := f.take(); len(got) != 0 {
		t.Fatalf("直收带内的上报不应授予 c61: %v", describeFrames(t, got, f.origin))
	}
	if state := f.combatStateText(); state != `cur="CS_jh_cqgf01" rows=0 mp=55 qgp=150 staged=true locked=false` {
		t.Errorf("直收带内的上报后应仍在暂存: %s", state)
	}
	tail := int32(0)
	s.handleDashLanding(pl, moveMessage(212, 104.5, 5, 200, 0, &tail))
	text := strings.Join(describeFrames(t, f.take(), f.origin), " | ")
	assertSequence(t, text, "PauseSkill= | m26()", "m19(")
	if strings.Contains(text, "i:61,") {
		t.Fatalf("m212 到位应走步行落地簇、不发 c61: %s", text)
	}
}

// TestSkillRushAirCastEndByLastHit 空中直收的施放由命中引擎在末击收束（castEndFrames）：
// CurSkillID="" 之后同样补 CurIsAirSkill=0。
func TestSkillRushAirCastEndByLastHit(t *testing.T) {
	f := newCombatFixture(t, 2, nil)
	f.s.handleMovementUpload(f.pl, rushAirUpload(0x00002402, 100, 5, 200, 101, 200, 3, 5.5, 9.8))
	f.take()
	f.s.handleSkillCast(f.pl, castMessage(rushSkill, 100, 5, 200, 1.571, f.target(), 102, 5, 200))
	f.take()
	if got := wantText(f.pump(time.Second)); !strings.Contains(got, "me:CurSkillID= | me:CurIsAirSkill=0") {
		t.Fatalf("末击收束应在 CurSkillID=\"\" 之后补 CurIsAirSkill=0: %s", got)
	}
}

// TestSkillRushAirDirectHeightGate 离地近距的高差闸：水平 ≤ 出招距离+2 但高差超过 HeightDiff 的不直收，
// 3D 在空中冲锋距离内照受理即授（flag=2）。
func TestSkillRushAirDirectHeightGate(t *testing.T) {
	f := newSkillFixture(t)
	s, pl := f.s, f.pl
	def, ok := s.skillDefinition(pl, rushSkill)
	if !ok {
		t.Fatal("冲锋技定义缺席")
	}
	if def.HeightDiff <= 0 {
		t.Skipf("%s 没配 HeightDiff（%v），离地直收不设高差闸", rushSkill, def.HeightDiff)
	}
	target := testTarget
	s.handleMovementUpload(pl, rushAirUpload(0x00002402, 100, 5, 200, 101, 200, 3, 5.5, 9.8))
	f.take()
	gap := float32(def.HeightDiff) + 1
	s.handleSkillCast(pl, castMessage(rushSkill, 100, 5, 200, 1, &target, 102, 5+gap, 200))
	text := strings.Join(describeFrames(t, f.take(), f.origin), " | ")
	if !strings.Contains(text, "i:61,") || strings.Contains(text, "m284()") || strings.Contains(text, "m25(") {
		t.Fatalf("高差超过 HeightDiff 的离地近距按压应受理即授而非直收: %s", text)
	}
	if !strings.Contains(text, ",i:2,s:qg_fastruning_s_0h_01)") {
		t.Fatalf("高→低空中档 c61 应带 flag=2 与空中动作: %s", text)
	}
}

// TestRushDirectBandBoundary 直收带分族边界：CastRange 5 起（6m 族）余量 1.0，以下（3m 族）0.5。
func TestRushDirectBandBoundary(t *testing.T) {
	for _, tc := range []struct {
		castRange, want float64
	}{{3, 3.5}, {4.99, 5.49}, {5, 6}, {6, 7}} {
		if got := rushDirectBand(skilldata.Definition{CastRange: tc.castRange}); math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("rushDirectBand(CastRange=%v) = %v, want %v", tc.castRange, got, tc.want)
		}
	}
}

// TestRushIdleHeartbeatKeepsAirState 静止心跳（state 5）不改位移镜像的空中态：客户端在空中
// 也照发心跳（官服技能4 20.538 起跳后 y=7.45 处两条；5 次心跳后按压官服仍判空中档）。
// m15 心跳与 67B 心跳包同口径；停步才落地。
func TestRushIdleHeartbeatKeepsAirState(t *testing.T) {
	f := newSkillFixture(t)
	s, pl := f.s, f.pl
	s.handleMovementUpload(pl, rushAirUpload(0x00002402, 100, 5, 200, 101, 200, 3, 5.5, 9.8))
	f.take()
	s.handleMovementUpload(pl, rushIdleUpload(0x00005000, 100, 5.6, 200))
	if got := f.take(); len(got) != 0 {
		t.Fatalf("静止心跳不应回显: %v", describeFrames(t, got, f.origin))
	}
	if !s.playerAirState(pl) || !s.playerAirborne(pl, 5.6, 5) {
		t.Fatal("腾空后的静止心跳不应把镜像翻回地面")
	}
	s.clientActivity(pl, motionPacketOf(moveStateIdle, 100, 5.7, 200, 0))
	if !s.playerAirState(pl) {
		t.Fatal("67B 心跳包同样不应改空中态")
	}

	// 心跳之后近距按压：仍是空中态直收（CurSkillID 后带 CurIsAirSkill=4）。
	target := testTarget
	s.handleSkillCast(pl, castMessage(rushSkill, 100, 5.7, 200, 1.571, &target, 102, 5, 200))
	text := strings.Join(describeFrames(t, f.take(), f.origin), " | ")
	assertSequence(t, text, "CurSkillID="+rushSkill+" | CurIsAirSkill=4")
	if strings.Contains(text, "m25(") || strings.Contains(text, "i:61,") {
		t.Fatalf("空中态近距按压应直收: %s", text)
	}

	// 没收到过上报时只有心跳：镜像记为落地（人从地面开始）。
	pl.move = moveEchoState{}
	s.handleMovementUpload(pl, rushIdleUpload(0x00005000, 100, 5, 200))
	f.take()
	if !pl.move.known || s.playerAirState(pl) {
		t.Fatalf("登录后首条心跳应把镜像记为落地: known=%t air=%t", pl.move.known, pl.move.airborne)
	}
	pl.move = moveEchoState{}
	s.clientActivity(pl, motionPacketOf(moveStateIdle, 100, 5, 200, 0))
	if !pl.move.known || s.playerAirState(pl) {
		t.Fatalf("67B 心跳包同样应把镜像记为落地: known=%t air=%t", pl.move.known, pl.move.airborne)
	}
	s.handleMovementUpload(pl, rushTakeoffUpload(0xA0002A03, 100, 5, 200, 103, 200, 3))
	f.take()
	s.handleMovementUpload(pl, rushStopUpload(0xA0000700, 100, 5, 200, 0))
	f.take()
	if s.playerAirState(pl) {
		t.Fatal("停步上报后应落地")
	}
}

// TestSkillRushGroundedAboveTargetAirTier 站在高处打低处（官服技能1 154.148：人停在坡上，
// 比目标高 1.45m）：档位是空中但不直收（水平在直收带内也不）；带内按压受理即授（flag 2、
// 空中动作；受理簇照地面形态不带 CurIsAirSkill=4、没有 m25），带外按压照地面形态暂存、
// 上报进带后同样按空中档授予；同步条目取空中形（0x4704、目的地 y＝落点 y、空中档速）；
// 人不在空中态，落地不发轻功终结符。
func TestSkillRushGroundedAboveTargetAirTier(t *testing.T) {
	f := newCombatFixture(t, 6, map[string]string{"MaxLife": "9000"}) // 怪在 (106,5,200)
	s, pl := f.s, f.pl
	s.handleMovementUpload(pl, rushStopUpload(0xA0000700, 100, 6.5, 200, 0)) // 停在高处（+1.5m）
	f.take()
	s.handleSkillCast(pl, castMessage(rushSkill, 100, 6.5, 200, 1.571, f.target(), 106, 5, 200)) // 水平 6m：空中带内
	granted := wantText(combatText(s, pl, f.monster, f.take()))
	assertSequence(t, granted, "CurSkillID="+rushSkill,
		"m24(me,i:61,f:104.500,f:6.000,f:200.000,i:2,s:qg_fastruning_s_0h_01) | me:CantMove=1 | me:CantParry=1", "m707(i:15)")
	if strings.Contains(granted, "m25(") || strings.Contains(granted, "CurIsAirSkill") {
		t.Fatalf("站高处的带内按压应受理即授（照地面形态、不带 CurIsAirSkill）: %s", granted)
	}
	f.advance(rushSyncFlushDelay + time.Millisecond)
	s.CombatPump()
	entries := allDestEntries(t, f.take())
	if len(entries) != 1 {
		t.Fatalf("同步条目应单发一条: %s", allDestText(entries))
	}
	entries[0].ObjectID, entries[0].OwnerID = 0, 0
	sameAllDest(t, entries, entergen.AllDestEntry{DestX: 104.5, DestY: 6, DestZ: 200,
		DestOrient: float32(math.Pi / 2), Speed: 15, Rotate: float32(2 * math.Pi), MoveFlags: 0x4704})
	// 在途被新按键覆盖：三清照发，但不补轻功终结符（人不在空中态）。
	s.handleSkillCast(pl, castMessage(areaSkill, 100, 6.5, 200, 1, nil, 0, 0, 0))
	frames := f.take()
	if got := allDestEntries(t, frames); len(got) != 0 {
		t.Fatalf("站高处打低处的空中档被覆盖时不发轻功终结符: %s", allDestText(got))
	}
	assertSequence(t, wantText(combatText(s, pl, f.monster, frames)), "me:CantMove=0 | me:CantParry=0 | me:CurSkillID= | m26() | me:PauseSkill= ")
	f.finish()

	// 带外按压（水平 20m、高 1.5m）：照地面形态暂存（不带 CurIsAirSkill=4）；客户端自己走近、
	// 上报进带（水平 5m）后按空中档授予（官服技能1 154.148 的形）。
	f4 := newCombatFixture(t, 6, map[string]string{"MaxLife": "9000"})
	f4.s.handleMovementUpload(f4.pl, rushStopUpload(0xA0000700, 86, 6.5, 200, 0))
	f4.take()
	f4.s.handleSkillCast(f4.pl, castMessage(rushSkill, 86, 6.5, 200, 1.571, f4.target(), 106, 5, 200))
	staged := wantText(combatText(f4.s, f4.pl, f4.monster, f4.take()))
	if !strings.Contains(staged, "m25(i:30000,s:skill_pause)") || strings.Contains(staged, "CurIsAirSkill") ||
		strings.Contains(staged, "i:61,") {
		t.Fatalf("站高处的带外按压应照地面形态暂存: %s", staged)
	}
	f4.s.handleRushApproach(f4.pl, moveMessage(220, 101, 6.5, 200, 0, nil))
	if grant := wantText(combatText(f4.s, f4.pl, f4.monster, f4.take())); !strings.Contains(grant,
		"m24(me,i:61,f:104.500,f:6.000,f:200.000,i:2,s:qg_fastruning_s_0h_01)") {
		t.Fatalf("人高于目标的进带授予应带 flag=2 与空中动作（落点 y＝目标 y+1）: %s", grant)
	}
	f4.finish()

	// 落地：同样没有轻功终结符（0x21），落地簇照发。
	f1 := newCombatFixture(t, 6, map[string]string{"MaxLife": "9000"})
	f1.s.handleMovementUpload(f1.pl, rushStopUpload(0xA0000700, 100, 6.5, 200, 0))
	f1.take()
	f1.s.handleSkillCast(f1.pl, castMessage(rushSkill, 100, 6.5, 200, 1.571, f1.target(), 106, 5, 200))
	f1.take()
	tail := int32(1)
	f1.s.handleDashLanding(f1.pl, moveMessage(212, 104.5, 5, 200, 0, &tail))
	frames = f1.take()
	if got := allDestEntries(t, frames); len(got) != 0 {
		t.Fatalf("站高处打低处的空中档落地不发轻功终结符: %s", allDestText(got))
	}
	if landed := wantText(combatText(f1.s, f1.pl, f1.monster, frames)); !strings.Contains(landed, "m26()") || !strings.Contains(landed, "m19(") {
		t.Fatalf("落地簇应照发: %s", landed)
	}
	f1.finish()

	// 水平 3m（直收带内）但高 1.5m：不直收，受理即授（flag 2）。
	f3 := newCombatFixture(t, 6, map[string]string{"MaxLife": "9000"})
	f3.s.handleMovementUpload(f3.pl, rushStopUpload(0xA0000700, 103, 6.5, 200, 0))
	f3.take()
	f3.s.handleSkillCast(f3.pl, castMessage(rushSkill, 103, 6.5, 200, 1.571, f3.target(), 106, 5, 200))
	near := wantText(combatText(f3.s, f3.pl, f3.monster, f3.take()))
	if !strings.Contains(near, "i:61,f:104.500,f:6.000,f:200.000,i:2,") || strings.Contains(near, "m284()") ||
		strings.Contains(near, "m25(") {
		t.Fatalf("站高处即使水平在直收带内也不直收，受理即授: %s", near)
	}
	f3.finish()
}

// TestSkillRushTierHeightBoundary 档位只看「人高于目标」：高 0.5m 仍是地面档（官服地面档最高
// 样本 +0.74），高 1.5m 起是空中档；人低于目标 1.5m 仍是地面档（坡地打高处）。按压受理与
// 带外暂存后的进带上报同一口径。
func TestSkillRushTierHeightBoundary(t *testing.T) {
	for _, tc := range []struct {
		playerY, targetY float32
		air              bool
	}{{4.0, 3.5, false}, {2.0, 3.5, false}, {5.0, 3.5, true}, {4.6, 3.5, true}} {
		want, other := ",i:1,s:qg_fastrun_0h_01)", ",i:2,s:qg_fastruning_s_0h_01)"
		if tc.air {
			want, other = other, want
		}
		// 带内按压（水平 6m）：受理即授，档位按按压位判。
		f := newSkillFixture(t)
		s, pl := f.s, f.pl
		s.handleMovementUpload(pl, rushStopUpload(0xA0000700, 100, tc.playerY, 200, 0))
		f.take()
		target := testTarget
		s.handleSkillCast(pl, castMessage(rushSkill, 100, tc.playerY, 200, 1.571, &target, 106, tc.targetY, 200))
		text := strings.Join(describeFrames(t, f.take(), f.origin), " | ")
		if !strings.Contains(text, want) || strings.Contains(text, other) {
			t.Fatalf("按压 人 y=%v 目标 y=%v：档位不符（want air=%t）: %s", tc.playerY, tc.targetY, tc.air, text)
		}
		// 带外暂存后进带上报（水平 5m）：同一口径。
		f2 := newSkillFixture(t)
		s, pl = f2.s, f2.pl
		s.handleMovementUpload(pl, rushStopUpload(0xA0000700, 100, tc.playerY, 200, 0))
		f2.take()
		s.handleSkillCast(pl, castMessage(rushSkill, 100, tc.playerY, 200, 1.571, &target, 116, tc.targetY, 200)) // 16m 带外
		f2.take()
		s.handleRushApproach(pl, moveMessage(220, 111, tc.playerY, 200, 0, nil))
		text = strings.Join(describeFrames(t, f2.take(), f2.origin), " | ")
		if !strings.Contains(text, want) || strings.Contains(text, other) {
			t.Fatalf("上报 人 y=%v 目标 y=%v：档位不符（want air=%t）: %s", tc.playerY, tc.targetY, tc.air, text)
		}
	}
}

// TestSkillRushAreaLeadTrustsNearbyStoredPosition 范围点地领头位置对：存档位离按压位 3m 内取存档位
// （官服取服务端自己的位置，与按压位差零点几米），更远（上报没被收编留下的旧位）取按压位。
func TestSkillRushAreaLeadTrustsNearbyStoredPosition(t *testing.T) {
	lead := func(stored [4]float64) string {
		f := newSkillFixture(t)
		s, pl := f.s, f.pl
		def, ok := s.skillDefinition(pl, areaSkill)
		if !ok {
			t.Fatal("定义缺席")
		}
		def.CanRush = true
		def.CastRange = 15
		pl.haveRoleState = true
		pl.roleState.Position = stored
		cast, _ := parseSkillCast(castGroundMessage(areaSkill, 100, 5, 200, 0, 102, 5, 200).Values)
		frames, _ := s.planSkillCast(pl, def, cast)
		text := strings.Join(describeFrames(t, frames, f.origin), " | ")
		f.take()
		return text
	}
	far := lead([4]float64{90, 5, 200, 0})
	if !strings.HasPrefix(far, "loc(100.000,5.000,200.000,1.571) | m337(o:1/1,f:100.000,") {
		t.Fatalf("存档位离按压位 10m：领头应取按压位: %s", far)
	}
	near := lead([4]float64{99.5, 5, 200.4, 0})
	if !strings.HasPrefix(near, "loc(99.500,5.000,200.400,1.729) | m337(o:1/1,f:99.500,") {
		t.Fatalf("存档位离按压位 0.5m：领头应取存档位: %s", near)
	}
}

// TestSkillRushWalkInRefusedWhenTooFar 暂存未授予时的到位申报要到位：离目标仍超出冲锋带
// （客户端半路松手 / 伪造的到位申报）不释放、暂存保留；走到带内再申报才走步行落地簇。
func TestSkillRushWalkInRefusedWhenTooFar(t *testing.T) {
	f := newCombatFixture(t, 6, map[string]string{"MaxLife": "9000"}) // 怪在 (106,5,200)
	s, pl := f.s, f.pl
	s.handleSkillCast(pl, castMessage(rushSkill, 90, 5, 200, 1.571, f.target(), 106, 5, 200)) // 16m 带外暂存
	f.take()
	tail := int32(0)
	s.handleDashLanding(pl, moveMessage(212, 116, 5, 200, 0, &tail)) // 离目标 10m > 冲锋带上限 6.5
	if got := wantText(combatText(s, pl, f.monster, f.take())); got != "" {
		t.Fatalf("隔空 10m 的到位申报不应出招: %s", got)
	}
	pl.combat.mu.Lock()
	staged, granted := pl.combat.staged != nil, pl.combat.staged != nil && pl.combat.staged.granted
	pl.combat.mu.Unlock()
	if !staged || granted {
		t.Fatalf("拒绝释放后暂存应保留: staged=%t granted=%t", staged, granted)
	}
	s.handleDashLanding(pl, moveMessage(212, 104.3, 5, 200, 0, &tail))
	text := wantText(combatText(s, pl, f.monster, f.take()))
	assertSequence(t, text, "me:PauseSkill= | m26()", "m19(")
	f.finish()
}

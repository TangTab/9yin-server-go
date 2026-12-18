package fssoloworld

// qinggongaudit_test.go 大轻功审计回归（2026-12-04）：每条用例钉一处审计订正。
// 夹具与小工具沿用 qinggong_test.go（同包）。

import (
	"encoding/binary"
	"math"
	"strconv"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/qinggong"
)

// ---- 小工具 ----

// qgaProp 帧序里首个带该属性的 0x10 帧的下标与值串。
func qgaProp(t *testing.T, frames [][]byte, name string) (int, string, bool) {
	t.Helper()
	for i, frame := range frames {
		if len(frame) < 12 || frame[0] != 0x10 {
			continue
		}
		if value, ok := cardFrameProps(t, frame)[name]; ok {
			return i, value, true
		}
	}
	return -1, "", false
}

// qgaSpeeds 帧序里的速度对（MoveSpeed / RunSpeedAdd）。
func qgaSpeeds(t *testing.T, frames [][]byte) (move, runAdd float64) {
	t.Helper()
	_, mv, okMove := qgaProp(t, frames, "MoveSpeed")
	_, ra, okAdd := qgaProp(t, frames, "RunSpeedAdd")
	if !okMove || !okAdd {
		t.Fatalf("缺速度对: %s", qgFrameOps(frames))
	}
	move, _ = strconv.ParseFloat(mv, 64)
	runAdd, _ = strconv.ParseFloat(ra, 64)
	return move, runAdd
}

func qgaNear(a, b float64) bool { return math.Abs(a-b) < 1e-3 }

// qgaGridRows 帧序里所有 0x13 格帧的行号（按帧序；行号在偏移 14）。
func qgaGridRows(frames [][]byte) []int {
	var rows []int
	for _, frame := range frames {
		if len(frame) >= 16 && frame[0] == 0x13 {
			rows = append(rows, int(binary.LittleEndian.Uint16(frame[14:])))
		}
	}
	return rows
}

// ---- 目录登记时机 ----

// 建帧入口自身完成登记：进程刚起、就绪簇之前建的登录帧就该带 View46 数据列、
// QingGongRec 高阶六行与 ActiveQGSkillRec 整块（此前只在就绪簇的整块重发里首次
// 装载，首个登录的号这三处都是空的）。
func TestQingGongCatalogReadyAtEntry(t *testing.T) {
	s, pl := qgFixture(t)
	// 模拟进程刚起：目录与 entergen 三处数据面都没登记。
	qgResetCatalogs()
	entergen.SetQingGongRowSource(nil)
	entergen.SetQingGongHighLearned(nil)
	entergen.SetQingGongActiveSource(nil)
	bare, err := entergen.QingGongViewFrames(pl.roleState)
	if err != nil {
		t.Fatal(err)
	}

	ctx := s.enterContext(pl, false) // 建帧入口
	// 断言只看证据、不在断言里调 qingGongCatalogOf（那一调自己就会触发装载）。
	if qingGongCatalogSet == nil {
		t.Fatal("建帧入口应完成大轻功目录装载")
	}
	// ① View46 行：目录数据面在位后行变宽（ConfigID → Name/Level/VarPropNo…）。
	fed, err := entergen.QingGongViewFrames(pl.roleState)
	if err != nil {
		t.Fatal(err)
	}
	if len(fed) != len(bare) {
		t.Fatalf("行数不应变: %d vs %d", len(fed), len(bare))
	}
	for i := 1; i < len(fed); i++ {
		if len(fed[i]) <= len(bare[i]) {
			t.Fatalf("View46 行 %d 应带目录数据列（bare=%d fed=%d 字节）", i, len(bare[i]), len(fed[i]))
		}
	}
	// ② QingGongRec：一张 0x11 多行帧，类别 1 行 ＋ 高阶六行。
	mount, err := entergen.MountSequenceFrames(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rec := clientdata.MustRecordIndexByName("QingGongRec")
	recRows, recFrames := 0, 0
	for _, frame := range mount {
		if len(frame) >= 16 && frame[0] == 0x11 && binary.LittleEndian.Uint16(frame[10:12]) == rec {
			recFrames++
			recRows += int(binary.LittleEndian.Uint16(frame[14:16]))
		}
	}
	if recFrames != 1 || recRows != 1+len(qinggong.HighRecordIDs) {
		t.Fatalf("QingGongRec 登录整推 = %d 张 / %d 行, want 1 张 / %d 行（类别 1 ＋ 高阶六行）",
			recFrames, recRows, 1+len(qinggong.HighRecordIDs))
	}
	// ③ ActiveQGSkillRec 行源在位：压实行集（夹具只学了秘策这一被动 → 1 行一张帧）。
	ident := pl.wireIdent()
	active, err := entergen.QingGongActiveRecFrames(ident.objectID, ident.ownerID, pl.roleState)
	if err != nil || len(active) != 1 {
		t.Fatalf("ActiveQGSkillRec 整块 = %d 帧 err=%v, want 1", len(active), err)
	}
	if got := binary.LittleEndian.Uint16(active[0][14:16]); got != 1 {
		t.Fatalf("ActiveQGSkillRec 行数 = %d, want 1", got)
	}
	// ④ 进场帧里 ActiveQGSkillRec 整块紧跟 QingGongRec（官服登录位 #428 → #430；由
	// 挂载计划发，兵录等别的记录块不夹在中间）。
	pre, err := entergen.PreReadyFrames(ctx, time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	atRec, atActive := -1, -1
	for i, frame := range pre {
		if len(frame) < 16 || frame[0] != 0x11 {
			continue
		}
		switch binary.LittleEndian.Uint16(frame[10:12]) {
		case rec:
			if atRec < 0 {
				atRec = i
			}
		case clientdata.MustRecordIndexByName("ActiveQGSkillRec"):
			atActive = i
		}
	}
	if atRec < 0 || atActive != atRec+1 {
		t.Fatalf("ActiveQGSkillRec 整块应在 QingGongRec 之后紧跟（rec=%d active=%d）", atRec, atActive)
	}
	// ⑤ 就绪簇里不再重复发整块（登录位只在进场帧；高阶池那一张 0x10 还在）。
	ready := qgCapture(t, pl, func() { s.clientReady(pl) })
	activeRec := clientdata.MustRecordIndexByName("ActiveQGSkillRec")
	blocks, pools := 0, false
	for _, frame := range ready {
		if len(frame) >= 16 && frame[0] == 0x11 && binary.LittleEndian.Uint16(frame[10:12]) == activeRec {
			blocks++
		}
		if len(frame) >= 12 && frame[0] == 0x10 {
			if _, ok := cardFrameProps(t, frame)["GJQingGongPoint"]; ok {
				pools = true
			}
		}
	}
	if blocks != 0 || !pools {
		t.Fatalf("就绪簇：ActiveQGSkillRec 整块 %d 张（want 0）、高阶池帧 %t（want true）", blocks, pools)
	}
}

// ---- 移速回落 ----

// 链清空的移速回落＝面板现值（RunSpeed＋RunSpeedAdd），不是官服样本里那个号的
// 4.3/0.4——写死会让用过大轻功的号移速永久漂移、带加速 buff 的号丢加速。
func TestQingGongClearRestoresPanelSpeed(t *testing.T) {
	s, pl := qgFixture(t)
	wantMove, wantAdd := parrySpeeds(currentPanelSnapshot(pl), false)
	if wantMove == 4.3 && wantAdd == 0.4 {
		t.Skip("夹具面板恰为官服样本值，区分不出")
	}
	link := qgLinkOf(pl)
	link.curType, link.stage = 24, 1
	frames := qgCapture(t, pl, func() { s.qgClearChain(pl, "审计") })
	move, add := qgaSpeeds(t, frames)
	if !qgaNear(move, float64(wantMove)) || !qgaNear(add, float64(wantAdd)) {
		t.Fatalf("链清空速度对 = %.3f/%.3f, want 面板现值 %.3f/%.3f", move, add, wantMove, wantAdd)
	}
	// 退出滑翔（216 qinggong_24 0）走同一条回落路径。
	link.curType, link.stage = 24, 1
	link.lastRushAccept = time.Now().Add(-2 * time.Second)
	frames = qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_24", 0)) })
	move, add = qgaSpeeds(t, frames)
	if !qgaNear(move, float64(wantMove)) || !qgaNear(add, float64(wantAdd)) {
		t.Fatalf("退出滑翔速度对 = %.3f/%.3f, want 面板现值 %.3f/%.3f", move, add, wantMove, wantAdd)
	}
}

// 御风在身：链清空写官服御风基线 12.4/8.5；御风结束要回面板现值（此前
// 12.4/8.5 发出去之后再没人改回来，客户端移速一直停在 12.4）。
func TestYufengEndRestoresPanelSpeed(t *testing.T) {
	s, pl := qgFixture(t)
	s.sendFrames(pl, s.yufengBodyAddFrames(pl, buffRideYufeng))
	if !s.hasYufengBody(pl) {
		t.Fatal("前置：真身应在身")
	}
	link := qgLinkOf(pl)
	link.curType, link.stage = 24, 1
	frames := qgCapture(t, pl, func() { s.qgClearChain(pl, "审计") })
	if move, add := qgaSpeeds(t, frames); move != yufengSpeed || add != yufengSpeedAdd {
		t.Fatalf("御风在身链清空速度对 = %.3f/%.3f, want %.1f/%.1f", move, add, yufengSpeed, yufengSpeedAdd)
	}
	frames = qgCapture(t, pl, func() {
		s.handleRemoveBuffCustom(pl, entergen.CustomInbound{Values: []entergen.CustomInboundValue{
			{Type: 2, Int32: clientCustomRemoveBuff}, {Type: 6, Text: buffRideYufeng},
		}})
	})
	if s.hasYufengBody(pl) {
		t.Fatal("真身应已移除")
	}
	wantMove, wantAdd := parrySpeeds(currentPanelSnapshot(pl), false)
	move, add := qgaSpeeds(t, frames)
	if !qgaNear(move, float64(wantMove)) || !qgaNear(add, float64(wantAdd)) {
		t.Fatalf("御风结束速度对 = %.3f/%.3f, want 面板现值 %.3f/%.3f", move, add, wantMove, wantAdd)
	}
}

// ---- 施技打断 ----

// 施技打断只在受理之后：冷却 / 出招中被拒的施放不算使用，不清链、不摘滑翔。
func TestQingGongSkillBreakOnlyOnAcceptedCast(t *testing.T) {
	s, pl := qgFixture(t)
	timers := &qgFakeTimers{}
	timers.install(t)
	link := qgLinkOf(pl)
	// 目标不在服务端目录：位置取 m211 自报的目标位（射程 2 内）。
	target := uint64(1)<<32 | 2
	cast := castMessage(basicAttack, 100, 5, 200, 1.571, &target, 101, 5, 200)

	link.curType, link.stage = 24, 1
	s.sendFrames(pl, s.qgAddBuffFrames(pl, buffQGGliding, glidingBuffMS, 1))
	s.handleSkillCast(pl, cast)
	if link.curType != 0 || s.qgHasBuff(pl, buffQGGliding) {
		t.Fatalf("受理的施放应清链摘滑翔: cur=%d", link.curType)
	}
	// 出招进行中再按 → 被拒（m707）：链与滑翔都不动。
	link.curType, link.stage = 24, 1
	s.sendFrames(pl, s.qgAddBuffFrames(pl, buffQGGliding, glidingBuffMS, 1))
	frames := qgCapture(t, pl, func() { s.handleSkillCast(pl, cast) })
	if qgFindCustom(frames, 707) < 0 {
		t.Fatalf("前置：第二按应被拒（m707）: %s", qgFrameOps(frames))
	}
	if link.curType != 24 || !s.qgHasBuff(pl, buffQGGliding) {
		t.Fatalf("被拒的施放不应打断大轻功: cur=%d gliding=%t", link.curType, s.qgHasBuff(pl, buffQGGliding))
	}
}

// ---- 冷却行 ----

// 固定行写入：空行 / 过期行 / 同类别行原地重写；被在期别类占着不覆盖、追加表尾。
func TestQingGongFixedCooldownRow(t *testing.T) {
	record := clientdata.MustRecordIndexByName("cooldown_rec")
	now := int64(1_000_000)
	entry := cooldownRow{category: 24044, start: now, end: now + 20000, team: cooldownTeamNone}
	live := cooldownRow{category: 22222, start: now, end: now + 60000, team: cooldownTeamNone}
	cases := []struct {
		name    string
		rows    []cooldownRow
		wantLen int
		wantAt  int // 新冷却的落位
		appends bool
	}{
		{"表比 36 短：补空行后追加", make([]cooldownRow, 3), 37, 36, true},
		{"行 36 恰是表尾：追加", make([]cooldownRow, 36), 37, 36, true},
		{"行 36 是空行：原地重写", make([]cooldownRow, 40), 40, 36, false},
		{"行 36 是过期行：原地重写",
			qgaRowsWith(40, 36, cooldownRow{category: 22222, start: now - 70000, end: now - 10000}), 40, 36, false},
		{"行 36 是同类别在期行：原地重写",
			qgaRowsWith(40, 36, cooldownRow{category: 24044, start: now - 5000, end: now + 15000}), 40, 36, false},
		{"行 36 被在期别类占着：追加表尾", qgaRowsWith(40, 36, live), 41, 40, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := &cooldownRowWriter{objectID: 9, ownerID: 1, record: record,
				rows: append([]cooldownRow(nil), tc.rows...)}
			if err := qgWriteFixedCooldownRow(w, 36, entry, now); err != nil {
				t.Fatal(err)
			}
			if len(w.rows) != tc.wantLen {
				t.Fatalf("表长 = %d, want %d", len(w.rows), tc.wantLen)
			}
			if got := w.rows[tc.wantAt]; got != entry {
				t.Fatalf("行 %d = %+v, want %+v", tc.wantAt, got, entry)
			}
			inserts := 0
			for _, frame := range w.frames {
				switch frame[0] {
				case 0x11:
					inserts++
				case 0x13:
					if row := int(binary.LittleEndian.Uint16(frame[14:])); row != tc.wantAt {
						t.Fatalf("格帧行号 = %d, want %d", row, tc.wantAt)
					}
				}
			}
			// 追加形：补空行（表长不足 36 时）各一张 0x11 ＋ 追加行一张；重写形零张。
			want := 0
			if tc.appends {
				want = 1 + max(36-len(tc.rows), 0)
			}
			if inserts != want {
				t.Fatalf("0x11 追加帧 = %d, want %d", inserts, want)
			}
			if tc.wantAt != 36 && w.rows[36] != live {
				t.Fatalf("行 36 的在期别类冷却被改写: %+v", w.rows[36])
			}
		})
	}
}

func qgaRowsWith(size, at int, row cooldownRow) []cooldownRow {
	rows := make([]cooldownRow, size)
	rows[at] = row
	return rows
}

// 御风冷却只写行 36：行 0/1 是动态行（任意技能的冷却），不照官服固定布局位
// 重写；行 36 被在期的别类冷却占着时不覆盖，追加到表尾。
func TestYufengCooldownKeepsDynamicRows(t *testing.T) {
	s, pl := qgFixture(t)
	timers := &qgFakeTimers{}
	timers.install(t)
	nowMS := filetimeMS(combatNow())
	foreign := func(category uint32) cooldownRow {
		return cooldownRow{category: category, start: nowMS, end: nowMS + 60000, team: cooldownTeamNone}
	}
	rows := make([]cooldownRow, 37)
	rows[0], rows[36] = foreign(11111), foreign(22222)
	pl.combat.mu.Lock()
	pl.combat.cooldowns = rows
	pl.combat.mu.Unlock()

	s.gmYufengOn(pl)
	timers.fireOne()                                        // 30ms：interact035
	frames := qgCapture(t, pl, func() { timers.fireOne() }) // 2s：蓄力开始组
	if got := qgaGridRows(frames); len(got) != 4 {
		t.Fatalf("蓄力开始组冷却格帧 = %v, want 行 37 四格: %s", got, qgFrameOps(frames))
	} else {
		for _, row := range got {
			if row != 37 {
				t.Fatalf("御风冷却只应写追加行 37，实际行 %d: %s", row, qgFrameOps(frames))
			}
		}
	}
	pl.combat.mu.Lock()
	got := append([]cooldownRow(nil), pl.combat.cooldowns...)
	pl.combat.mu.Unlock()
	if len(got) != 38 {
		t.Fatalf("冷却表 = %d 行, want 38", len(got))
	}
	if got[0] != foreign(11111) || got[36] != foreign(22222) {
		t.Fatalf("行 0 / 行 36 的别类在期冷却被改写: %+v / %+v", got[0], got[36])
	}
	if yufeng := got[37]; yufeng.category != yufengGMCoolCategory || yufeng.end-yufeng.start != int64(yufengDefaultCoolDownMS) {
		t.Fatalf("御风冷却行 = %+v", yufeng)
	}
}

// ---- 蓄力代次 ----

// 上一轮遗留的 30 秒超时 / 蓄力中定时器不能动新一轮；读条进行中不吃双读条。
func TestYufengStaleTimersSpareNextCharge(t *testing.T) {
	s, pl := qgFixture(t)
	timers := &qgFakeTimers{}
	timers.install(t)
	startCharge := func(step string) {
		before := len(timers.cbs)
		s.gmYufengOn(pl)
		s.gmYufengOn(pl) // 读条进行中：静默
		if len(timers.cbs) != before+2 {
			t.Fatalf("%s：读条应只排 30ms 与 2s 两个定时器（实际新增 %d）", step, len(timers.cbs)-before)
		}
		timers.fireOne() // 30ms：interact035
		timers.fireOne() // 2s：蓄力开始（排 RideWindState=2 与 30s 超时）
		if !pl.yufeng.charging {
			t.Fatalf("%s：前置，应在蓄力", step)
		}
	}
	startCharge("第一轮")
	// 第一轮蓄力开始时排的两个定时器（RideWindState=2 与 30s 超时）先摘出队列。
	stale := append([]func(){}, timers.cbs...)
	timers.cbs = nil
	s.handleYufengCharge(pl) // 完成：stale 两个的代次作废
	startCharge("第二轮")

	// 第一轮遗留的两个定时器此时才到点。
	for _, cb := range stale {
		cb()
	}
	if !pl.yufeng.charging || !s.qgHasBuff(pl, buffYufengReady) {
		t.Fatal("上一轮的 30 秒超时不能取消新一轮蓄力")
	}
	// 第二轮自己的定时器到点：照常取消。
	timers.fire()
	if pl.yufeng.charging || s.qgHasBuff(pl, buffYufengReady) {
		t.Fatal("本轮超时应取消蓄力并清 ready")
	}
}

// 金吾真身（buf_ride_yufeng_jinwu）与普通真身同一口径：链活跃期间忽略 1021，
// 链结束后走御风结束清。
func TestYufengRemoveJinwuBody(t *testing.T) {
	s, pl := qgFixture(t)
	remove := func() [][]byte {
		return qgCapture(t, pl, func() {
			s.handleRemoveBuffCustom(pl, entergen.CustomInbound{Values: []entergen.CustomInboundValue{
				{Type: 2, Int32: clientCustomRemoveBuff}, {Type: 6, Text: buffRideYufengJinwu},
			}})
		})
	}
	link := qgLinkOf(pl)
	link.curType, link.stage = 21, 1
	if frames := remove(); len(frames) != 0 {
		t.Fatalf("链活跃期间应忽略 1021 金吾真身移除: %s", qgFrameOps(frames))
	}
	link.curType, link.stage = 0, 0
	frames := remove()
	if _, value, ok := qgaProp(t, frames, "RideWindState"); !ok || value != "0" {
		t.Fatalf("链结束后 1021 金吾真身应走御风结束清（RideWindState=0）: %s", qgFrameOps(frames))
	}
	if link.yufengGraceAt.Before(time.Now()) {
		t.Fatal("应给 3 秒急降宽限")
	}
}

// ---- 落地 / 航点 ----

// 下降截停状态机随新段接受 / 链清复位（段动画期间位置帧静默，旧 y 样本已过时）。
func TestQingGongDescentTrackerReset(t *testing.T) {
	s, pl := qgFixture(t)
	timers := &qgFakeTimers{}
	timers.install(t)
	qgSetPool(pl, 150)
	link := qgLinkOf(pl)
	link.curType, link.stage = 20, 0
	link.descending, link.flatRun = true, 2
	s.handleQingGongOp(pl, qgRushMsg("qgskill_gj_air_rush_1_typ1"))
	if link.curType != 21 || link.descending || link.flatRun != 0 {
		t.Fatalf("新段接受应复位下降截停: cur=%d descending=%t flat=%d",
			link.curType, link.descending, link.flatRun)
	}
	link.descending, link.flatRun = true, 1
	s.qgClearChain(pl, "审计")
	if link.descending || link.flatRun != 0 {
		t.Fatalf("链清应复位下降截停: descending=%t flat=%d", link.descending, link.flatRun)
	}
}

// 自机航点 Motion3：地面帧叠重力 9.8，空中族帧（moveID 高位 0x70000000 起跳 /
// 0x20000000 空中位移 / 0xA0000000 高位变体——滑翔 / 下落位移帧与空中缓降心跳）
// 为 0。0xA 族漏认会让御风滑翔下落被叠 9.8 重力（客户端播跌落）。
func TestQingGongWaypointGravity(t *testing.T) {
	s, pl := qgFixture(t)
	link := qgLinkOf(pl)
	link.curType, link.stage = 20, 0
	frames := qgCapture(t, pl, func() {
		s.qingGongOnMovement(pl, qgMoveMsg(0x4C00, 5, 100, 5, 100, 110, 5.01, 0))
	})
	if got := qgaWaypointMotion3(t, frames); got != 9.8 {
		t.Fatalf("地面帧 Motion3 = %.2f, want 9.8", got)
	}
	// 0xA… 高位超过 int32 正值域，负数补码写法（botnav.go 同款）：空中缓降心跳
	// 0xA0004C00 / 滑翔位移帧 0xA0003404。
	for _, moveID := range []int32{0x70010005, 0x20010005, -0x5FFFB400, -0x5FFFCBFC} {
		frames = qgCapture(t, pl, func() {
			s.qingGongOnMovement(pl, qgMoveMsg(moveID, 5, 100, 60, 100, 110, 60.01, 90))
		})
		if got := qgaWaypointMotion3(t, frames); got != 0 {
			t.Fatalf("空中帧（moveID %#x）Motion3 = %.2f, want 0", moveID, got)
		}
	}
}

// qgaWaypointMotion3 0x21 帧首条目的 Motion3（条目：obj@3 own@7 x@11 y@15 z@19
// orient@23 speed@27 rotate@31 motion2@35 motion3@39）。
func qgaWaypointMotion3(t *testing.T, frames [][]byte) float32 {
	t.Helper()
	for _, frame := range frames {
		if len(frame) >= 3+44 && frame[0] == 0x21 {
			return mathFloat32(frame[39:43])
		}
	}
	t.Fatalf("缺 0x21 航点帧: %s", qgFrameOps(frames))
	return 0
}

// ---- 段开始组帧序 ----

// 段开始组按官服帧序：CurSkillID → … → 冷却行 → 扣点后的点数 → 段数。
func TestQingGongRushPointFrameOrder(t *testing.T) {
	s, pl := qgFixture(t)
	timers := &qgFakeTimers{}
	timers.install(t)
	qgSetPool(pl, 150)
	link := qgLinkOf(pl)
	link.curType, link.stage = 20, 0
	frames := qgCapture(t, pl, func() {
		s.handleQingGongOp(pl, qgRushMsg("qgskill_gj_air_rush_1_typ1"))
	})
	skillAt, skill, _ := qgaProp(t, frames, "CurSkillID")
	pointAt, point, _ := qgaProp(t, frames, "GJQingGongPoint")
	rushAt, _, _ := qgaProp(t, frames, "AdvancedQGFlyRushs")
	grids := qgaGridRows(frames)
	if len(grids) == 0 {
		t.Fatalf("段开始组缺冷却行: %s", qgFrameOps(frames))
	}
	lastGrid := -1
	for i, frame := range frames {
		if frame[0] == 0x13 {
			lastGrid = i
		}
	}
	if skill != "qgskill_gj_air_rush_1_typ1" || point != "125" || rushAt < 0 {
		t.Fatalf("段开始组属性帧: skill=%q point=%q rushAt=%d", skill, point, rushAt)
	}
	if !(skillAt < lastGrid && lastGrid < pointAt && pointAt < rushAt) {
		t.Fatalf("官服帧序 CurSkillID → 冷却行 → 点数 → 段数：skill@%d grid@%d point@%d rush@%d",
			skillAt, lastGrid, pointAt, rushAt)
	}
}

// ---- 两池泵 ----

func qgaFreezeCombatClock(t *testing.T) *time.Time {
	t.Helper()
	clock := time.Now()
	prev := combatNow
	combatNow = func() time.Time { return clock }
	t.Cleanup(func() { combatNow = prev })
	return &clock
}

// 长静默后一拍封顶 100 步，且积压丢弃（nextAt 不停在过去）。
func TestQingGongPoolStepCap(t *testing.T) {
	s, pl := qgFixture(t)
	clock := qgaFreezeCombatClock(t)
	qgCapture(t, pl, func() { s.CombatPump() }) // 首拍：置满、播种
	qgSetPool(pl, 50)
	*clock = clock.Add(60 * time.Second)
	qgCapture(t, pl, func() { s.CombatPump() })
	if got := qgPoolOf(pl); got != 50+qgRegenMaxSteps {
		t.Fatalf("60 秒静默后池 = %d, want %d（封顶 100 步）", got, 50+qgRegenMaxSteps)
	}
	*clock = clock.Add(time.Duration(qgRegenStepMS) * time.Millisecond)
	qgCapture(t, pl, func() { s.CombatPump() })
	if got := qgPoolOf(pl); got != 50+qgRegenMaxSteps+1 {
		t.Fatalf("积压丢弃后下一拍只结算一步，池 = %d", got)
	}
}

// 首拍播种点数帧去重水位：第一步正好到顶（149→150）的那一帧不被当成首拍吞掉。
func TestQingGongPoolFirstStepNotified(t *testing.T) {
	s, pl := qgFixture(t)
	clock := qgaFreezeCombatClock(t)
	qgCapture(t, pl, func() { s.CombatPump() })
	qgSetPool(pl, 149)
	pl.combat.mu.Lock()
	pl.combat.qgNotified, pl.combat.qgRegenNextAt = nil, time.Time{}
	pl.combat.mu.Unlock()
	qgCapture(t, pl, func() { s.CombatPump() }) // 首拍：播种（水位 149）
	*clock = clock.Add(time.Duration(qgRegenStepMS) * time.Millisecond)
	frames := qgCapture(t, pl, func() { s.CombatPump() })
	if _, value, ok := qgaProp(t, frames, "GJQingGongPoint"); !ok || value != "150" {
		t.Fatalf("149→150 的第一步应发点数帧（got %q ok=%t）: %s", value, ok, qgFrameOps(frames))
	}
}

// ---- 串参数线型 ----

// 窄串（6）/ 宽串（7）都收：217 三子令、217 子令 6、216、1021。
func TestQingGongWideStringParams(t *testing.T) {
	s, pl := qgFixture(t)
	timers := &qgFakeTimers{}
	timers.install(t)
	qgSetPool(pl, 150)
	wide := func(values []entergen.CustomInboundValue, at int) entergen.CustomInbound {
		values[at].Type = 7
		return entergen.CustomInbound{Values: values}
	}
	link := qgLinkOf(pl)

	frames := qgCapture(t, pl, func() { s.handleQingGongOp(pl, wide(qgOp(qgOpActivate, "QG_JH_gj_001").Values, 2)) })
	// 首次激活＝ActiveQGSkillRec 追加行（夹具一行被动 → 行 1），不是覆写。
	if pl.roleState.QingGongActive != "QG_JH_gj_001" || len(frames) != 1 || frames[0][0] != 0x11 ||
		qgRecordRowOf(frames[0]) != 1 {
		t.Fatalf("217 激活应收宽串: active=%q frames=%s", pl.roleState.QingGongActive, qgFrameOps(frames))
	}
	link.curType, link.stage = 20, 0
	qgCapture(t, pl, func() { s.handleQingGongOp(pl, wide(qgRushMsg("qgskill_gj_air_rush_1_typ1").Values, 2)) })
	if link.curType != 21 {
		t.Fatalf("217 子令 6 应收宽串段名: cur=%d", link.curType)
	}
	// 216：滑翔态里、冲刺窗口外的 qinggong_24 0＝退出滑翔（清链组）。规则 2 与轻身术的按下
	// 上报都会被窗口吞掉，先出窗。
	link.curType, link.lastRushAccept = 24, time.Now().Add(-2*time.Second)
	frames = qgCapture(t, pl, func() { s.handleQingGongAction(pl, wide(qgAction("qinggong_24", 0).Values, 1)) })
	if link.curType != 0 || len(frames) == 0 {
		t.Fatalf("216 应收宽串动作名: cur=%d frames=%s", link.curType, qgFrameOps(frames))
	}
	frames = qgCapture(t, pl, func() {
		s.handleRemoveBuffCustom(pl, entergen.CustomInbound{Values: []entergen.CustomInboundValue{
			{Type: 2, Int32: clientCustomRemoveBuff}, {Type: 7, Text: buffQGGliding},
		}})
	})
	if len(frames) == 0 {
		t.Fatalf("1021 应收宽串 buff 名（滑翔账本为空也发补删）: %s", qgFrameOps(frames))
	}
}

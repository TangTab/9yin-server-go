// controlfix_test.go 击飞 / 击倒真机订正（2026-12-13 晚）与位移通道订正（2026-12-14）的回归：
//
//	State 是短暂的受击反应态时（种类表 StateMS）：到点先清、受控照旧——拿只在测试里用的种类
//	flinch 验（产物表的种类里推 State 的只有击晕，不带 StateMS；位移受击不推 State）；
//	击倒发官服那一簇帧（c56 → m24[受击者, 4, 攻击者, 1, 时长毫秒, 朝向] → 受击者位置帧），
//	不推 State；
//	击飞落在真人 / 机器人身上：c56 → c78，不推 State；真人没有位移记录、不替它走；
//	击飞 / 击退 / 拉近落在 NPC 身上：c56 → c78 → 位移记录（2026-12-14 审查：m24 13 是「无效」
//	飘字，不是位移帧）；拉近落在真人 / 机器人身上：c56 → c79 动作空；
//	受击者是 AI 玩家时 State 只到得了属性镜像（0x2D）：挂得上也要清得掉，停止记录要到对端；
//	带位移的受控对行走的豁免只限位移窗口。
package fssoloworld

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/hiteffect"
)

// pvpLines 取走三个人的在途帧。
func pvpLines(f *pvpFixture) map[string][]string {
	return map[string][]string{"a": f.take(f.a), "b": f.take(f.b), "c": f.take(f.c)}
}

// flinchKinds 仓内种类表＋一个只在测试里用的种类 flinch：推 State（hurt_flinch）、StateMS=700。
// 载体用自身不带属性行的 buf_control_01（兜底载体一种一个种类，不与别的种类共用）。
func flinchKinds(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "ini", "Skill", hiteffect.KindFile))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Replace(string(raw), "</Object>",
		`  <Property ID="flinch" Name="测试受击反应" Enabled="1" DefaultMS="3000" MaxMS="20000"
            Block="skill" Props="CantUseSkill" Buff="buf_control_01" State="hurt_flinch" StateMS="700"/>
</Object>`, 1)
}

// withFlinch 换上带 flinch 种类的种类表＋订正表＋临时加的行。
func withFlinch(t *testing.T, extra string) *hiteffect.Catalog {
	t.Helper()
	return useHitEffects(t, mustLoadHitEffects(t, hitTablesDir(t, flinchKinds(t), overrideTable(t, extra))))
}

// ---- State 是短暂的受击反应态 ----

// 载体比 StateMS 短的受控（500ms）：到期已经清过 State，StateMS 到点不再重发。
func TestControlStateMSNotRepushedAfterControlEnds(t *testing.T) {
	f := newPvpFixture(t)
	withFlinch(t, `  <Property ID="zs_normal_00" Kind="flinch" Enabled="1" DurMS="500"/>`)
	f.jianghu(f.a)
	a, b, c := f.strike()
	f.drain()
	for name, line := range map[string][]string{"a": a, "b": b, "c": c} {
		pvpHas(t, name, line, "b:State=hurt_flinch")
	}
	// 载体 500ms 到期（夹具时钟 1500ms）：清 State、摘载体。
	f.pump(600 * time.Millisecond)
	expired := pvpLines(f)
	for name, line := range expired {
		pvpHas(t, "到期 "+name, line, "b:State=")
	}
	pvpHas(t, "到期 b", expired["b"], "m169(i:1,s:buf_control_01,b,a,s:丁戊己,s:甲乙丙")
	if f.s.playerControlled(f.b) != 0 {
		t.Fatal("到期后不该再受控")
	}
	// StateMS 到点（1700ms）：受控已经结束，不重发。
	f.pump(300 * time.Millisecond)
	for name, line := range pvpLines(f) {
		if pvpStateFrames(line) != 0 {
			t.Errorf("受控已结束，StateMS 到点不该再推 State（%s 线）:\n%s", name, strings.Join(line, " | "))
		}
	}
}

// 击晕中再落一处短暂的受击反应态：到点后换回身上还挂着的击晕的 State，不是清空。
func TestControlStateMSLapsesToOtherControl(t *testing.T) {
	f := newPvpFixture(t)
	withHitEffects(t, `  <Property ID="zs_normal_00" Kind="stun" Enabled="1" DurMS="6000"/>`)
	f.jianghu(f.a)
	f.strike()
	f.drain()
	if !f.s.playerControlledBy(f.b, "stun") {
		t.Fatal("b 应先被击晕")
	}
	f.pump(3 * time.Second) // a 收完第一招
	f.drain()
	withFlinch(t, `  <Property ID="zs_normal_00" Kind="flinch" Enabled="1" DurMS="3000"/>`)
	f.cast(f.a, basicAttack, f.b)
	f.drain()
	f.pump(time.Second)
	for name, line := range pvpLines(f) {
		pvpHas(t, "受击反应 "+name, line, "b:State=hurt_flinch")
	}
	f.pump(700 * time.Millisecond)
	for name, line := range pvpLines(f) {
		if joined := strings.Join(line, " | "); !pvpStateIs(line, "b:State=hurt_stun_2") || pvpStateFrames(line) != 1 {
			t.Errorf("%s 线：受击反应的 State 到点应换回击晕的:\n%s", name, joined)
		}
	}
	if !f.s.playerControlledBy(f.b, "stun") {
		t.Fatal("击晕的载体还要在")
	}
	// 击晕先到期（载体 6 秒）、受击反应态的载体还在（3 秒）：身上没有该显示的了——清空，不把
	// 到点清过的 hurt_flinch 再推一遍。
	f.pump(1400 * time.Millisecond)
	ended := pvpLines(f)
	for name, line := range ended {
		if joined := strings.Join(line, " | "); pvpStateFrames(line) != 1 || !pvpStateIs(line, "b:State=") {
			t.Errorf("%s 线：击晕到期应把 State 清空（只推一次）:\n%s", name, joined)
		}
	}
	pvpHas(t, "击晕到期 b", ended["b"], "m169(i:1,s:buf_xuanyun,")
	if f.s.playerControlledBy(f.b, "stun") || !f.s.playerControlledBy(f.b, "flinch") {
		t.Fatal("击晕到期了，受击反应态的载体还要在")
	}
	// 受击反应态的载体到期（它落地后 3 秒）：只摘载体。
	f.pump(1500 * time.Millisecond)
	for name, line := range pvpLines(f) {
		if pvpStateFrames(line) != 0 {
			t.Errorf("%s 线：载体到期不该再推 State:\n%s", name, strings.Join(line, " | "))
		}
	}
	if f.s.playerControlledBy(f.b, "stun") || f.s.playerControlledBy(f.b, "flinch") {
		t.Fatalf("两个载体都到期了，不该再受控（击晕 %v / 受击反应态 %v）",
			f.s.playerControlledBy(f.b, "stun"), f.s.playerControlledBy(f.b, "flinch"))
	}
}

// 受击反应态的保持期里又被击晕（State 换成击晕的）、击晕先到期：对账把 State 清空，不是把
// 过了保持期的受击反应态再推一遍。
func TestControlStateMSOverriddenThenOtherEnds(t *testing.T) {
	f := newPvpFixture(t)
	withFlinch(t, `  <Property ID="zs_normal_00" Kind="flinch" Enabled="1" DurMS="3000"/>`)
	f.jianghu(f.a)
	f.strike()
	f.drain()
	// 300ms 后又落一处击晕（直接走引擎）：State 换成 hurt_stun_2。
	f.pump(300 * time.Millisecond)
	f.drain()
	withTables(t, flinchKinds(t), `  <Property ID="zs_normal_00" Kind="stun" Enabled="1" DurMS="800"/>`)
	sink := f.s.sinkFor(f.a)
	f.s.applyHitControl(sink, playerVictim(f.b), f.s.controlAt(basicAttack, 1, hitBeat{1, 1}, f.a),
		playerHandle(f.a), f.a, f.a.roleState.Position, playerValue(f.a), hitBeat{1, 1}, false)
	sink.flush()
	for name, line := range pvpLines(f) {
		pvpHas(t, "击晕 "+name, line, "b:State=hurt_stun_2")
	}
	// 受击反应态的到点（它落地后 700ms，击晕落地后约 400ms）：显示的是击晕的，不动。
	f.pump(450 * time.Millisecond)
	for name, line := range pvpLines(f) {
		if pvpStateFrames(line) != 0 {
			t.Errorf("%s 线：显示的是击晕的 State，受击反应态到点不该动它:\n%s", name, strings.Join(line, " | "))
		}
	}
	// 击晕到期（它落地后 800ms）：清空——受击反应态的保持期已经过了，不换回它的。
	f.pump(400 * time.Millisecond)
	ended := pvpLines(f)
	for name, line := range ended {
		if joined := strings.Join(line, " | "); pvpStateFrames(line) != 1 || !pvpStateIs(line, "b:State=") {
			t.Errorf("%s 线：击晕到期应把 State 清空（只推一次）:\n%s", name, joined)
		}
	}
	pvpHas(t, "击晕到期 b", ended["b"], "m169(i:1,s:buf_xuanyun,")
	if f.s.playerControlledBy(f.b, "stun") || !f.s.playerControlledBy(f.b, "flinch") {
		t.Fatal("击晕到期了，受击反应态的载体还要在")
	}
	// 受击反应态的载体到期（3 秒）：只摘载体。
	f.pump(2500 * time.Millisecond)
	for name, line := range pvpLines(f) {
		if pvpStateFrames(line) != 0 {
			t.Errorf("%s 线：载体到期不该再推 State:\n%s", name, strings.Join(line, " | "))
		}
	}
	if f.s.playerControlled(f.b) != 0 {
		t.Fatal("两个载体都到期了，不该再受控")
	}
}

// 击晕 → 受击反应态 → 到点换回击晕的 State：换回时记下的「现在显示的」也是击晕的——击晕再落
// 一次（State 没变）不重推（原先到点只推了帧、没记，第二次落地把它当成变了，原样再推一遍）。
func TestControlStateMSLapseRecordsShownState(t *testing.T) {
	f := newPvpFixture(t)
	withHitEffects(t, `  <Property ID="zs_normal_00" Kind="stun" Enabled="1" DurMS="8000"/>`)
	f.jianghu(f.a)
	f.strike() // 击晕落地在夹具时钟 1000ms
	f.drain()
	land := func(kinds string, row string) {
		t.Helper()
		withTables(t, kinds, row)
		sink := f.s.sinkFor(f.a)
		f.s.applyHitControl(sink, playerVictim(f.b), f.s.controlAt(basicAttack, 1, hitBeat{1, 1}, f.a),
			playerHandle(f.a), f.a, f.a.roleState.Position, playerValue(f.a), hitBeat{1, 1}, false)
		sink.flush()
	}
	f.pump(300 * time.Millisecond) // 1300ms
	f.drain()
	land(flinchKinds(t), `  <Property ID="zs_normal_00" Kind="flinch" Enabled="1" DurMS="8000"/>`)
	for name, line := range pvpLines(f) {
		pvpHas(t, "受击反应态 "+name, line, "b:State=hurt_flinch")
	}
	f.pump(800 * time.Millisecond) // 2100ms：受击反应态到点（2000ms）
	for name, line := range pvpLines(f) {
		if joined := strings.Join(line, " | "); pvpStateFrames(line) != 1 || !pvpStateIs(line, "b:State=hurt_stun_2") {
			t.Errorf("%s 线：受击反应态到点应换回击晕的（只推一次）:\n%s", name, joined)
		}
	}
	land(flinchKinds(t), `  <Property ID="zs_normal_00" Kind="stun" Enabled="1" DurMS="8000"/>`)
	for name, line := range pvpLines(f) {
		if pvpStateFrames(line) != 0 {
			t.Errorf("%s 线：显示的已经是击晕的 State，再落一次不该重推:\n%s", name, strings.Join(line, " | "))
		}
	}
}

// 到点清过的受控（载体还在）不算进「该显示什么」：之后另一处受击反应态到点时清空，不换回那个
// 已经清掉的。
func TestControlStateMSLapseSkipsLapsed(t *testing.T) {
	f := newPvpFixture(t)
	withFlinch(t, `  <Property ID="zs_normal_00" Kind="flinch" Enabled="1" DurMS="8000"/>`)
	f.jianghu(f.a)
	f.strike() // 第一处落地在夹具时钟 1000ms，到点 1700ms
	f.drain()
	f.pump(300 * time.Millisecond) // 1300ms
	f.drain()
	// 第二处：同一种类，效果行另给了载体与 State。
	withTables(t, flinchKinds(t), `  <Property ID="zs_normal_00" Kind="flinch" Enabled="1" DurMS="8000" Buff="buf_control_02" State="hurt_flinch_y"/>`)
	sink := f.s.sinkFor(f.a)
	f.s.applyHitControl(sink, playerVictim(f.b), f.s.controlAt(basicAttack, 1, hitBeat{1, 1}, f.a),
		playerHandle(f.a), f.a, f.a.roleState.Position, playerValue(f.a), hitBeat{1, 1}, false)
	sink.flush()
	for name, line := range pvpLines(f) {
		pvpHas(t, "第二处 "+name, line, "b:State=hurt_flinch_y")
	}
	f.pump(500 * time.Millisecond) // 1800ms：第一处的到点（1700ms），显示的已是第二处的——不动
	for name, line := range pvpLines(f) {
		if pvpStateFrames(line) != 0 {
			t.Errorf("%s 线：显示的已是第二处的 State，第一处到点不该动它:\n%s", name, strings.Join(line, " | "))
		}
	}
	f.pump(300 * time.Millisecond) // 2100ms：第二处的到点（2000ms）
	for name, line := range pvpLines(f) {
		if joined := strings.Join(line, " | "); pvpStateFrames(line) != 1 || !pvpStateIs(line, "b:State=") {
			t.Errorf("%s 线：第二处到点应清空，不换回第一处已经清掉的 State（只推一次）:\n%s", name, joined)
		}
	}
	if !f.s.playerControlledBy(f.b, "flinch") {
		t.Fatal("State 清了两处的载体都还要在")
	}
}

// pvpStateFrames 一条线路上主体是 b 的 State 帧有几条。
func pvpStateFrames(line []string) int {
	return strings.Count(strings.Join(line, " | "), "b:State=")
}

// pvpStateIs 一条线路上有没有恰好这一帧 State（整帧比：`b:State=` 不匹配 `b:State=xxx`）。
func pvpStateIs(line []string, frame string) bool {
	for _, item := range line {
		if item == frame {
			return true
		}
	}
	return false
}

// newBotVictimFixture 战斗夹具＋一只机器人当受击者，完整命中控制目录。机器人克隆主人的
// 档，夹具里对象号与主人相同（都是兜底固定身份）——给主人换一个，帧文本里才分得开。
// 登场帧取空。
func newBotVictimFixture(t *testing.T) *botFixture {
	t.Helper()
	bf := newBotFixture(t, botFollow, 8)
	fullHitEffects(t)
	bf.pl.setWireIdent(wireIdent{objectID: 0x11000001, ownerID: 0x77})
	bf.take()
	return bf
}

// botText 主人收到的帧 → 可读串（机器人 bot、夹具主人 me、怪物 npc）。
func botText(f *botFixture, frames [][]byte) []string {
	me := f.pl.wireIdent().orFixed()
	bot := f.bot.wireIdent()
	npc := f.monster.spawn.ObjectID
	label := func(obj, own uint32) string {
		switch {
		case obj == me.objectID && own == me.ownerID:
			return "me"
		case obj == npc:
			return "npc"
		case obj == bot.objectID && own == bot.ownerID:
			return "bot"
		}
		return fmt.Sprintf("o:%d/%d", obj, own)
	}
	return normalizeRelationText(framesText(label, frames))
}

// botControl 让夹具主人给机器人落一处受控（技能的产物行、首击拍），返回主人收到的帧。
func botControl(t *testing.T, bf *botFixture, skill string) string {
	t.Helper()
	sink := bf.s.sinkFor(bf.pl)
	bf.s.applyHitControl(sink, playerVictim(bf.bot), bf.s.controlAt(skill, 1, hitBeat{1, 1}, bf.pl),
		playerHandle(bf.pl), bf.pl, bf.pl.roleState.Position, playerValue(bf.pl), hitBeat{1, 1}, false)
	sink.flush()
	return strings.Join(botText(bf, bf.take()), " | ")
}

// botPump 推进机器人节拍与战斗时钟，返回主人这一程收到的帧。
func botPump(bf *botFixture, d time.Duration) string {
	bf.pumpTs(d)
	return strings.Join(botText(bf, bf.take()), " | ")
}

// botStep 推进 100ms（不足一拍镜像），返回主人这一步收到的帧。
func botStep(bf *botFixture) string {
	bf.advance(100 * time.Millisecond)
	bf.s.CombatPump()
	return strings.Join(botText(bf, bf.take()), " | ")
}

// ---- 击飞：c56 → c78 → 位移记录（与 c78 同刻），不推 State ----

// 击飞落在玩家 b 身上：三条线都收 c56 → c78（动作空 = 客户端缺省 hurtout → hurtouting）→ 位移记录
// （官服：真人的击飞记录与 c78 同刻，2026-12-14 订正 v1.5「真人没有位移记录」），不推 State；记录按官服击飞
// 的形：终点离 b 2 米、朝向是运动方向（1.571）、速度推导 2、跳起速度 15 / 重力 30。受控照常（出招回 9023）；
// 位移窗口里行走上报照收、窗口过了照封；b 上报过位置——落地记录由它自己的上报回显 / 转发，到点服务端不补
// （官服实测受击者的落点离记录终点 0.04～4.47 米不等，按估算的终点补会对不上）、位置以它为准；载体到期只摘
// 载体，全程没有 State 帧。
func TestControlLaunchOnPlayer(t *testing.T) {
	f := newPvpFixture(t)
	withHitEffects(t, `  <Property ID="zs_normal_00" Kind="launch" Enabled="1" DurMS="3000"/>`)
	f.jianghu(f.a)
	a, b, c := f.strike()
	f.drain()
	record := "m24(b,i:56) | m24(b,i:78,a,s:,s:,i:1,f:100000000.000) | " +
		"alldest(b,103.000,5.000,200.000,o=1.571,spd=2.0,m2=15.0,m3=30.0,f=0x2602)"
	for name, line := range map[string][]string{"a": a, "b": b, "c": c} {
		pvpHas(t, name, line, record)
		if joined := strings.Join(line, " | "); pvpStateFrames(line) != 0 || strings.Count(joined, "alldest(b,") != 1 {
			t.Errorf("%s 线：真人受击者的击飞不推 State、位移记录一份:\n%s", name, joined)
		}
	}
	// strike 收尾那一刻（夹具时钟 1000ms）落的：位移到点 2200ms、位移窗口到 3700ms、载体 4000ms 到期。
	// 位移窗口里（位移 1200ms + 宽限 1500ms）：击飞的载体封着行走，但落点靠受击者的行走上报——照收。
	f.s.handleMovementUpload(f.b, makeWalkCustom(102, 5, 200))
	if pos := f.b.roleState.Position; pos[0] != 102 {
		t.Fatalf("击飞在途的行走上报应照收: %v", pos)
	}
	f.drain()
	if got := strings.Join(f.cast(f.b, basicAttack, f.a), " | "); got != "m1(i:2,s:9023)" {
		t.Fatalf("击飞在身出招应回 9023: %s", got)
	}
	f.drain()
	// 位移到点（1200ms）：b 上报过——不补落地记录（v1.6 在这里按估算的终点 103 补了落地三条，服务端认的位置
	// 却还是 102，两处对不上）。
	f.pump(1200 * time.Millisecond)
	for name, line := range pvpLines(f) {
		if joined := strings.Join(line, " | "); pvpStateFrames(line) != 0 || strings.Contains(joined, "alldest(b,") {
			t.Errorf("%s 线：上报过的受击者到点不该补落地记录、不该有 State 帧:\n%s", name, joined)
		}
	}
	if pos := f.b.roleState.Position; pos[0] != 102 {
		t.Fatalf("上报过的位置以客户端为准: %v", pos)
	}
	// 宽限期（位移到点后 1500ms）：受击者客户端演的落点上报还在路上——照收。
	f.pump(1000 * time.Millisecond)
	if f.s.playerRooted(f.b) {
		t.Fatal("宽限期内不该封行走")
	}
	f.s.handleMovementUpload(f.b, makeWalkCustom(103, 5, 200))
	if pos := f.b.roleState.Position; pos[0] != 103 {
		t.Fatalf("宽限期内击飞在途的行走上报应照收: %v", pos)
	}
	f.drain()
	// 窗口过了（3700ms）、载体还在：行走照封（m15 与 67B 位移包同一道闸）。
	f.pump(600 * time.Millisecond)
	if !f.s.playerRooted(f.b) {
		t.Fatal("位移窗口过了，击飞的载体还封着行走")
	}
	face := f.b.move.face
	f.s.handleMovementUpload(f.b, makeWalkCustom(104, 5, 200))
	f.s.clientActivity(f.b, motionPacket(105, 5, 200, 2.5))
	if pos := f.b.roleState.Position; pos != [4]float64{103, 5, 200, 0} || f.b.move.face != face {
		t.Fatalf("窗口过了的行走上报不该收编: %v face=%v", pos, f.b.move.face)
	}
	f.drain()
	// 载体到期（4000ms）：摘载体、放开属性位；全程没推过 State。
	f.pump(300 * time.Millisecond)
	expired := pvpLines(f)
	for name, line := range expired {
		if pvpStateFrames(line) != 0 {
			t.Errorf("到期不该推 State（%s 线）:\n%s", name, strings.Join(line, " | "))
		}
	}
	pvpHas(t, "到期 b", expired["b"], "m169(i:1,s:buf_cant_flurry_01,b,a,s:丁戊己,s:甲乙丙", "b:CantMove=0")
	if f.s.playerControlled(f.b) != 0 || f.s.playerRooted(f.b) {
		t.Fatal("到期后不该再受控")
	}
}

// 击飞落在真人身上、到点前一直没上报：兜底——到点认服务端算的终点（离 b 2 米，朝向背朝运动方向 4.712），
// 三条线都收落地三条（0xa / 0x600 / 0x700，官服真人击飞落地的形）。（c79 通道的击退不替真人走，见
// TestControlPushesPlayerWithoutReports。）
func TestControlLaunchOnPlayerWithoutReports(t *testing.T) {
	f := newPvpFixture(t)
	withHitEffects(t, `  <Property ID="zs_normal_00" Kind="launch" Enabled="1" DurMS="3000"/>`)
	f.jianghu(f.a)
	f.strike()
	f.drain()
	if pos := f.b.roleState.Position; pos[0] != 101 {
		t.Fatalf("击飞在途服务端位置不应变: %v", pos)
	}
	f.pump(1200 * time.Millisecond)
	land := landingTrio("b", 103, 5, 200, math.Pi/2, 15, 30)
	for name, line := range pvpLines(f) {
		if joined := strings.Join(line, " | "); pvpStateFrames(line) != 0 || !strings.Contains(joined, land) {
			t.Errorf("%s 线：没上报过的击飞到点应收落地三条、不该有 State 帧:\n got: %s\nwant 含: %s", name, joined, land)
		}
	}
	if pos := f.b.roleState.Position; pos[0] < 102.99 || pos[0] > 103.01 || pos[3] < 4.711 || pos[3] > 4.713 {
		t.Fatalf("没上报过的击飞到点应认终点 (103,5,200) 背朝运动方向: %v", pos)
	}
}

// relaunch 再给 b 落一处击飞（直接走引擎：a 的普攻还没收招）。
func relaunch(t *testing.T, f *pvpFixture) {
	t.Helper()
	sink := f.s.sinkFor(f.a)
	f.s.applyHitControl(sink, playerVictim(f.b), f.s.controlAt(basicAttack, 1, hitBeat{1, 1}, f.a),
		playerHandle(f.a), f.a, f.a.roleState.Position, playerValue(f.a), hitBeat{1, 1}, false)
	sink.flush()
}

// 真人击飞在途（没到点、也没上报过）又挨了一记：后一段从前一段的终点算起（103 → 105，与 NPC 同），c78 的
// N 累到 2；前一段的到点回调作废（不发记录、不落位置），后一段到点才落 105、发一次落地三条。
func TestControlLaunchOnPlayerChainsFromPendingDest(t *testing.T) {
	f := newPvpFixture(t)
	withHitEffects(t, `  <Property ID="zs_normal_00" Kind="launch" Enabled="1" DurMS="3000"/>`)
	f.jianghu(f.a)
	f.strike()
	f.drain()
	f.pump(300 * time.Millisecond)
	f.drain()
	relaunch(t, f)
	record := "m24(b,i:56) | m24(b,i:78,a,s:,s:,i:2,f:100000000.000) | " +
		"alldest(b,105.000,5.000,200.000,o=1.571,spd=2.0,m2=15.0,m3=30.0,f=0x2602)"
	for name, line := range pvpLines(f) {
		pvpHas(t, name, line, record)
	}
	// 前一段的到点时刻（strike 收尾后 1200ms）：作废，没有记录、位置不动。
	f.pump(900 * time.Millisecond)
	for name, line := range pvpLines(f) {
		if joined := strings.Join(line, " | "); strings.Contains(joined, "alldest(b,") {
			t.Errorf("%s 线：被后一段顶掉的到位回调不该发记录:\n%s", name, joined)
		}
	}
	if pos := f.b.roleState.Position; pos[0] != 101 {
		t.Fatalf("后一段到位之前服务端位置不该动: %v", pos)
	}
	// 后一段的到点（再 300ms）：落 105，落地三条一次。
	f.pump(300 * time.Millisecond)
	land := landingTrio("b", 105, 5, 200, math.Pi/2, 15, 30)
	for name, line := range pvpLines(f) {
		if joined := strings.Join(line, " | "); strings.Count(joined, "f=0x700") != 1 || !strings.Contains(joined, land) {
			t.Errorf("%s 线：后一段到点应收一次落地三条:\n got: %s\nwant 含: %s", name, joined, land)
		}
	}
	if pos := f.b.roleState.Position; pos[0] < 104.99 || pos[0] > 105.01 {
		t.Fatalf("后一段到点应落在 105: %v", pos)
	}
}

// 击飞在途受击者上报过位置（它的客户端在照记录演）：再挨的一记从它报的位置算起，不是前一段估算的终点。
func TestControlLaunchOnPlayerChainsFromReportedPosition(t *testing.T) {
	f := newPvpFixture(t)
	withHitEffects(t, `  <Property ID="zs_normal_00" Kind="launch" Enabled="1" DurMS="3000"/>`)
	f.jianghu(f.a)
	f.strike()
	f.drain()
	f.s.handleMovementUpload(f.b, makeWalkCustom(101.6, 5, 200))
	f.drain()
	f.pump(300 * time.Millisecond)
	f.drain()
	relaunch(t, f)
	record := "m24(b,i:78,a,s:,s:,i:2,f:100000000.000) | " +
		"alldest(b,103.600,5.000,200.000,o=1.571,spd=2.0,m2=15.0,m3=30.0,f=0x2602)"
	for name, line := range pvpLines(f) {
		pvpHas(t, name, line, record)
	}
}

// 真人击飞在途又挨了一记 c79 通道的位移（击退 / 拉近，真人没有记录）：前一段的到点回调作废，在途标记也要清。
// 之后人一直没动、再挨一记击飞——从它此刻站的地方（101）算起，不是那段没人收尾的旧终点（103）。
func TestControlLaunchAfterNoRecordKnockStartsFromPosition(t *testing.T) {
	f := newPvpFixture(t)
	// 拉近单独给一个只在引擎里直接落的行（不走 cast）：普攻不止一击，挂在它第 2 拍上的行会被这次出招自己带上。
	withHitEffects(t, "  <Property ID=\"zs_normal_00\" Kind=\"launch\" Enabled=\"1\" DurMS=\"3000\"/>\n"+
		"  <Property ID=\"pull_probe\" Kind=\"pull\" Enabled=\"1\" DurMS=\"3000\"/>")
	f.jianghu(f.a)
	f.strike()
	f.drain()
	f.pump(300 * time.Millisecond)
	f.drain()
	sink := f.s.sinkFor(f.a)
	f.s.applyHitControl(sink, playerVictim(f.b), f.s.controlAt("pull_probe", 1, hitBeat{1, 1}, f.a),
		playerHandle(f.a), f.a, f.a.roleState.Position, playerValue(f.a), hitBeat{1, 1}, false)
	sink.flush()
	for name, line := range pvpLines(f) {
		if joined := strings.Join(line, " | "); !strings.Contains(joined, "m24(b,i:79,a,s:)") || strings.Contains(joined, "alldest(b,") {
			t.Errorf("%s 线：c79 通道的拉近不该有位移记录:\n%s", name, joined)
		}
	}
	f.drain()
	relaunch(t, f)
	record := "m24(b,i:78,a,s:,s:,i:3,f:100000000.000) | " +
		"alldest(b,103.000,5.000,200.000,o=1.571,spd=2.0,m2=15.0,m3=30.0,f=0x2602)"
	for name, line := range pvpLines(f) {
		pvpHas(t, name, line, record)
	}
	// 到点（1300 + 1200ms）：落在 103。
	f.pump(1200 * time.Millisecond)
	land := landingTrio("b", 103, 5, 200, math.Pi/2, 15, 30)
	for name, line := range pvpLines(f) {
		if joined := strings.Join(line, " | "); !strings.Contains(joined, land) {
			t.Errorf("%s 线：到点应落在 103:\n got: %s\nwant 含: %s", name, joined, land)
		}
	}
}

// 效果行给了起手动作（官服 CS_sl_dmgf05 的 hurtout1）：玩家通道的 c78 带它；缺省动作空的由客户端
// 自己接（hurtout → hurtouting）。
func TestControlLaunchCarriesRowAction(t *testing.T) {
	f := newPvpFixture(t)
	withHitEffects(t, `  <Property ID="zs_normal_00" Kind="launch" Enabled="1" DurMS="3000" MoveAction="hurtout1"/>`)
	f.jianghu(f.a)
	a, b, c := f.strike()
	f.drain()
	for name, line := range map[string][]string{"a": a, "b": b, "c": c} {
		pvpHas(t, name, line, "m24(b,i:56) | m24(b,i:78,a,s:hurtout1,s:,i:1,f:100000000.000)")
	}
}

// State 保持期间（700ms）同一种受控又落一次：State 没变不重推，保持期从最后一次落地重新算——
// 第一次的到点什么都不动，第二次的到点清一次。原先第二次不排到点、第一次到点把同一个 State
// 原样再推一遍，等于清不掉。
func TestControlStateMSRetimedOnReapply(t *testing.T) {
	f := newPvpFixture(t)
	withFlinch(t, `  <Property ID="zs_normal_00" Kind="flinch" Enabled="1" DurMS="8000"/>`)
	f.jianghu(f.a)
	f.strike()
	f.drain()
	// 300ms 后又落一处（直接走引擎：a 的普攻还没收招）。
	f.pump(300 * time.Millisecond)
	f.drain()
	sink := f.s.sinkFor(f.a)
	f.s.applyHitControl(sink, playerVictim(f.b), f.s.controlAt(basicAttack, 1, hitBeat{1, 1}, f.a),
		playerHandle(f.a), f.a, f.a.roleState.Position, playerValue(f.a), hitBeat{1, 1}, false)
	sink.flush()
	for name, line := range pvpLines(f) {
		if pvpStateFrames(line) != 0 {
			t.Errorf("%s 线：State 没变不该重推:\n%s", name, strings.Join(line, " | "))
		}
	}
	// 第一次的到点（strike 收尾后 700ms）：什么都不动。
	f.pump(410 * time.Millisecond)
	for name, line := range pvpLines(f) {
		if pvpStateFrames(line) != 0 {
			t.Errorf("%s 线：保持期间又落过一次，第一次的到点不该推 State:\n%s", name, strings.Join(line, " | "))
		}
	}
	// 第二次的到点（再落后 700ms）：清一次。
	f.pump(300 * time.Millisecond)
	for name, line := range pvpLines(f) {
		if joined := strings.Join(line, " | "); pvpStateFrames(line) != 1 || !pvpStateIs(line, "b:State=") {
			t.Errorf("%s 线：State 应在最后一次落地 700ms 后清一次:\n%s", name, joined)
		}
	}
	if !f.s.playerControlledBy(f.b, "flinch") {
		t.Fatal("State 清了受控还要在")
	}
}

// 受击反应态 → 击晕 → 保持期内又落一次受击反应态：受控标记的次序是头一次挂载体的次序（受击
// 反应态在前、击晕在后）。最后一次的 State 到点要换回击晕的 hurt_stun_2，不能清空——原先对账
// 走到同 State 的那一个就返回，排在它后面的击晕被漏掉（身上还晕着，State 却清成空串）。
func TestControlStateMSLapseSeesControlListedAfterIt(t *testing.T) {
	f := newPvpFixture(t)
	withFlinch(t, `  <Property ID="zs_normal_00" Kind="flinch" Enabled="1" DurMS="8000"/>`)
	f.jianghu(f.a)
	f.strike()
	f.drain()
	// strike 收尾那一刻落的受击反应态：State 到点在 700ms 后。
	land := func(kind string) {
		t.Helper()
		f.pump(300 * time.Millisecond)
		f.drain()
		withTables(t, flinchKinds(t), fmt.Sprintf(`  <Property ID="zs_normal_00" Kind="%s" Enabled="1" DurMS="8000"/>`, kind))
		sink := f.s.sinkFor(f.a)
		f.s.applyHitControl(sink, playerVictim(f.b), f.s.controlAt(basicAttack, 1, hitBeat{1, 1}, f.a),
			playerHandle(f.a), f.a, f.a.roleState.Position, playerValue(f.a), hitBeat{1, 1}, false)
		sink.flush()
		pvpLines(f)
	}
	land("stun")   // +300ms：State 换成 hurt_stun_2
	land("flinch") // +600ms：State 换回 hurt_flinch，保持期从这一刻起 700ms
	if !f.s.playerControlledBy(f.b, "stun") || !f.s.playerControlledBy(f.b, "flinch") {
		t.Fatal("击晕与受击反应态的载体都要在")
	}
	// 第一次的到点（+700ms）：保持期间又落过，不动。
	f.pump(100 * time.Millisecond)
	for name, line := range pvpLines(f) {
		if pvpStateFrames(line) != 0 {
			t.Errorf("%s 线：第一次的到点不该推 State:\n%s", name, strings.Join(line, " | "))
		}
	}
	// 第二次的到点（+1300ms）：换回击晕的，只推一次。
	f.pump(600 * time.Millisecond)
	for name, line := range pvpLines(f) {
		if joined := strings.Join(line, " | "); pvpStateFrames(line) != 1 || !pvpStateIs(line, "b:State=hurt_stun_2") {
			t.Errorf("%s 线：State 到点应换回击晕的:\n%s", name, joined)
		}
	}
	if !f.s.playerControlledBy(f.b, "stun") || !f.s.playerControlledBy(f.b, "flinch") {
		t.Fatal("对账只动 State，两种受控都还要在")
	}
}

// ---- 击倒：官服帧簇 ----

// 击倒落在玩家 b 身上：三条线都收 c56 → m24[b, 4, a, 1, 时长, 朝向] → b 的位置帧，不推
// State；受控照常（出招回 9023、行走不收）；倒地中再挨击倒帧照发一遍；到期只摘载体。
func TestControlKnocksDownPlayer(t *testing.T) {
	f := newPvpFixture(t)
	withHitEffects(t, `  <Property ID="zs_normal_00" Kind="knockdown" Enabled="1" DurMS="6000"/>`)
	f.jianghu(f.a)
	a, b, c := f.strike()
	f.drain()
	cluster := "m24(b,i:56) | m24(b,i:4,a,i:1,i:6000,f:0.000) | loc(b,101.000,5.000,200.000,0.000)"
	for name, line := range map[string][]string{"a": a, "b": b, "c": c} {
		pvpHas(t, name, line, cluster)
		if pvpStateFrames(line) != 0 {
			t.Errorf("%s 线：击倒不推 State:\n%s", name, strings.Join(line, " | "))
		}
	}
	if got := strings.Join(f.cast(f.b, basicAttack, f.a), " | "); got != "m1(i:2,s:9023)" {
		t.Fatalf("击倒中出招应只回 9023: %s", got)
	}
	if !f.s.playerRooted(f.b) {
		t.Fatal("击倒没有位移：一开始就该封行走")
	}
	f.s.handleMovementUpload(f.b, makeWalkCustom(105, 5, 200))
	if pos := f.b.roleState.Position; pos != [4]float64{101, 5, 200, 0} {
		t.Fatalf("击倒中的行走上报不该收编: %v", pos)
	}
	// 倒地中再挨击倒：帧照发一遍（官服：倒地中再出一次招照发、时长照旧；同一招的后续击不发）。
	f.pump(3 * time.Second) // a 的第一招收完；b 的载体 7000ms 才到期
	f.drain()
	f.cast(f.a, basicAttack, f.b)
	f.drain()
	f.pump(time.Second)
	for name, line := range pvpLines(f) {
		pvpHas(t, "再挨 "+name, line, cluster)
	}
	// 到期（第二击之后 6 秒）：只摘载体，不推 State。
	f.pump(6100 * time.Millisecond)
	expired := pvpLines(f)
	for name, line := range expired {
		if pvpStateFrames(line) != 0 {
			t.Errorf("到期不该推 State（%s 线）:\n%s", name, strings.Join(line, " | "))
		}
	}
	pvpHas(t, "到期 b", expired["b"], "m169(i:1,s:buff_tm3nei_down,b,a,s:丁戊己,s:甲乙丙")
	if f.s.playerControlled(f.b) != 0 {
		t.Fatal("到期后不该再受控")
	}
}

// monsterHurtFrame 夹具怪满血挨了第一击之后的掉血帧（m205 之后发的 0x2D：血量比值＋淤血线比值，
// 官服完整引导-女 #6227；淤血线＝血＋实际掉血的一半，combatcore.go noteHurtLocked）。
func monsterHurtFrame(f *combatFixture) string {
	f.monster.mu.Lock()
	defer f.monster.mu.Unlock()
	maxHP := f.monster.maxHPLocked()
	return npcHurtFrame("npc", maxHP, f.monster.hp, maxHP-f.monster.hp, 0)
}

// 正在出招的 NPC 被击倒：打断簇把 c56 让给击倒帧簇（不重发）——
// m169 → CurSkillID="" → m189 → c56 → m24 4 → 位置帧 → m205 → 掉血帧。
func TestControlKnocksDownCastingNpc(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "900000"})
	fullHitEffects(t)
	t.Setenv("NINEYIN_NPC_AI", "on")
	f.engaged()
	knock, _ := f.s.skillDefinition(f.pl, "CS_wd_qfjf02")
	f.monster.mu.Lock()
	f.monster.cast = &npcCast{skill: knock, seq: 7}
	f.monster.mu.Unlock()

	got := strings.Join(hitOne(t, f, "CS_wd_qfjf02", 1, 1), " | ")
	want := "me:MaxHits=1 | m169(i:0,s:buff_tm3nei_down,npc,me,s:test_monster,s:,i:T64,i:1) | " +
		"npc:CurSkillID= | m189(npc) | m24(npc,i:56) | m24(npc,i:4,me,i:1,i:2000,f:0.000) | " +
		"loc(npc,101.000,5.000,200.000,0.000) | m205(me,s:CS_wd_qfjf02,npc) | " + monsterHurtFrame(f) + " | me:CurSkillID="
	if tail := from(got, "me:MaxHits=1"); tail != want {
		t.Fatalf("击倒打断出招的受击帧序不符:\n got: %s\nwant: %s", tail, want)
	}
	if f.monster.cast != nil || !npcFrozen(f.monster) {
		t.Fatalf("被击倒后应清空出招对象并停手: cast=%v frozen=%v", f.monster.cast, npcFrozen(f.monster))
	}
}

// 正在出招的 NPC 被击飞（带位移：打断簇里的 c56 归位移簇）：m169 → CurSkillID="" → m189 → c56 →
// c78 → 位移记录 → m205 → 掉血帧。（2026-12-14 审查：击飞对 NPC 不再只发 m24 13。）
func TestControlLaunchInterruptsCastingNpc(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "900000"})
	fullHitEffects(t)
	t.Setenv("NINEYIN_NPC_AI", "on")
	f.engaged()
	launch, _ := f.s.skillDefinition(f.pl, "CS_wd_tjq02")
	f.monster.mu.Lock()
	f.monster.cast = &npcCast{skill: launch, seq: 7}
	f.monster.mu.Unlock()

	got := strings.Join(hitOne(t, f, "CS_wd_tjq02", 1, 1), " | ")
	want := "me:MaxHits=1 | m169(i:0,s:buf_cant_flurry_01,npc,me,s:test_monster,s:,i:T64,i:25604) | " +
		"npc:CurSkillID= | m189(npc) | m24(npc,i:56) | m24(npc,i:78,me,s:,s:,i:1,f:100000000.000) | " +
		"alldest(npc,103.000,5.000,200.000,o=1.571,spd=2.0,m2=15.0,m3=30.0,f=0x2602) | m205(me,s:CS_wd_tjq02,npc) | " +
		monsterHurtFrame(f) + " | me:CurSkillID="
	if tail := from(got, "me:MaxHits=1"); !strings.HasPrefix(tail, want) {
		t.Fatalf("击飞打断出招的受击帧序不符:\n got: %s\nwant: %s", tail, want)
	}
	if f.monster.cast != nil || !npcFrozen(f.monster) {
		t.Fatalf("被击飞后应清空出招对象并停手: cast=%v frozen=%v", f.monster.cast, npcFrozen(f.monster))
	}
	if pos := f.npcPos(); pos != [4]float64{101, 5, 200, 0} {
		t.Fatalf("击飞在途时服务端位置不应变: %v", pos)
	}
}

// ---- 追击中的 NPC 被停住 ----

// startChase 让夹具怪物进入追击（玩家拉开到射程外，NPC 推 State=run 并朝玩家挪一步），返回这一步
// 的帧。
func startChase(t *testing.T, f *combatFixture) string {
	t.Helper()
	t.Setenv("NINEYIN_NPC_AI", "on")
	f.engaged()
	f.pl.roleState.Position = [4]float64{106, 5, 200, 0}
	f.s.npcThink(f.monster)
	return strings.Join(combatText(f.s, f.pl, f.monster, f.take()), " | ")
}

// 追击中的 NPC（State=run）被不推 State 的受控停住（定身 / 击倒）：落地推空串——决策循环一停位置就
// 不再推进，原先什么都不推，客户端让它原地跑步到受控结束；到期、身上没有别的停手受控时复位成跑。
// 带位移的不在此列（位移期间它确实在动），有 State 的走自己的 State。
func TestControlHeldChasingNpcStandsThenRuns(t *testing.T) {
	cases := []struct {
		skill   string
		stand   bool   // 落地推不推 State=""
		cluster string // 之后、m205 之前的受控帧簇（前缀）
		life    time.Duration
	}{
		{"CS_jh_xfz05", true, "", 5 * time.Second},
		{"CS_wd_qfjf02", true, "m24(npc,i:56) | m24(npc,i:4,me,i:1,i:2000,f:", 2 * time.Second},
		{"CS_jh_dldm07", false, "m24(npc,i:56) | m24(npc,i:78,me,s:,s:,i:1,f:100000000.000) | alldest(", 500 * time.Millisecond},
		{"CS_wd_tjq02", false, "m24(npc,i:56) | m24(npc,i:78,me,s:,s:,i:1,f:100000000.000) | alldest(", 1500 * time.Millisecond}, // 击飞带位移：不推空串
	}
	for _, c := range cases {
		f := newCombatFixture(t, 1, map[string]string{"MaxLife": "900000"})
		fullHitEffects(t)
		if chase := startChase(t, f); !strings.Contains(chase, "npc:State=run") {
			t.Fatalf("%s：前提，NPC 应进入追击: %s", c.skill, chase)
		}
		got := from(strings.Join(hitOne(t, f, c.skill, 1, 1), " | "), "m169(i:0,")
		got = got[strings.Index(got, ")")+1:]
		want := " | " + c.cluster
		if c.stand {
			want = " | npc:State= | " + c.cluster
		}
		if !strings.HasPrefix(got, want) {
			t.Errorf("%s：停住追击中的 NPC，载体之后的帧不符:\n got: %s\nwant 前缀: %s", c.skill, got, want)
		}
		if !strings.Contains(got, " | m205(me,s:"+c.skill+",npc)") {
			t.Errorf("%s：受控帧簇之后才是 m205: %s", c.skill, got)
		}
		// 受控期间决策照常被调到（追击节拍的定时器）：什么都不做。
		f.s.npcThink(f.monster)
		if extra := f.take(); len(extra) != 0 {
			t.Errorf("%s：受控期间不该有帧: %v", c.skill, combatText(f.s, f.pl, f.monster, extra))
		}
		if quiet := f.pump(c.life - 50*time.Millisecond); strings.Contains(strings.Join(quiet, " | "), "npc:State=") {
			t.Errorf("%s：受控期间不该再推 State: %v", c.skill, quiet)
		}
		end := strings.Join(f.pump(100*time.Millisecond), " | ")
		if tail := from(end, "m169(i:1,"); !strings.Contains(tail, ") | npc:State=run") {
			t.Errorf("%s：到期应摘载体并复位成跑（它还在追击）:\n got: %s", c.skill, end)
		}
	}
}

// 追击中的 NPC 先被击晕、晕还没完又被定身（落地不重复推 State）：击晕到期时定身还在——推空串，
// 不是 run（原先只要受控前在追击就复位成跑，定身中却原地跑步）；定身也到期了才复位成跑。
func TestControlChasingNpcRunsOnlyWhenNoHoldLeft(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "900000"})
	fullHitEffects(t)
	if chase := startChase(t, f); !strings.Contains(chase, "npc:State=run") {
		t.Fatalf("前提，NPC 应进入追击: %s", chase)
	}
	// 击晕的帧 hitOne 自己取走；定身这一击的帧从它的返回值看。
	hitOne(t, f, "CS_jh_xfz02", 1, 1) // 击晕 3 秒
	f.pump(time.Second)
	if got := strings.Join(hitOne(t, f, "CS_jh_xfz05", 1, 1), " | "); !strings.Contains(got, "m169(i:0,s:buf_cant_cantmove_01,") ||
		strings.Contains(got, "npc:State=") {
		t.Fatalf("已被击晕停住的 NPC 再被定身：只挂载体，不该推 State（击晕的 State 还该显示着）:\n got: %s", got)
	}
	// 击晕到期（首击后 3 秒）：定身还在，State 推空串。
	at := strings.Join(f.pump(2*time.Second), " | ")
	if !strings.Contains(at, "m169(i:1,s:buf_CS_jh_xfz02,") || !strings.HasSuffix(at, "npc:State=") {
		t.Fatalf("击晕到期、定身还在：应摘击晕载体并推空串:\n got: %s", at)
	}
	if !npcFrozen(f.monster) {
		t.Fatal("定身还在，NPC 应仍停手")
	}
	// 定身到期（首击后 6 秒）：停手的受控都没了，复位成跑。
	end := strings.Join(f.pump(3*time.Second), " | ")
	if !strings.Contains(end, "m169(i:1,s:buf_cant_cantmove_01,") || !strings.Contains(end, "npc:State=run") {
		t.Fatalf("定身到期：应摘载体并复位成跑:\n got: %s", end)
	}
	if npcFrozen(f.monster) {
		t.Fatal("到期后不该再停手")
	}
}

// ---- AI 玩家当受击者 ----

// 击晕落在 AI 玩家身上：看得到它的主人经属性镜像（0x2D）收到 State=hurt_stun_2，到期经
// 同一条路收回（原先复位走机器人自己的帧汇，0x10 出不了它的下游出口——推得出去、清不
// 回来）。全程没有主体是它的 0x10。
func TestControlBotVictimStateMirrorsAndClears(t *testing.T) {
	bf := newBotVictimFixture(t)
	// 落地时刻错开镜像拍半个步长：到期那一刻清没清，才看得出是不是在等下一拍。
	bf.advance(100 * time.Millisecond)
	bf.s.CombatPump()
	bf.take()
	if got := botControl(t, bf, "CS_jh_xfz02"); got != "allprop(bot:State=hurt_stun_2)" {
		t.Fatalf("机器人受击晕：主人应收到一条 State 镜像:\n got: %s", got)
	}
	if !bf.s.playerRooted(bf.bot) {
		t.Fatal("击晕中的机器人应封行走")
	}
	// 受控期间镜像拍不改它：直到到期前一刻，一帧没有（镜像拍 200 毫秒一次，落地后头一拍在
	// 1.1 秒后——拍里要是另算 State，会在这儿推一条复位）。
	for i := 1; i <= 29; i++ {
		if got := botStep(bf); got != "" {
			t.Fatalf("受控期间不该有帧（落地后 %d00ms）: %s", i, got)
		}
	}
	// 到期那一刻（3 秒）：镜像立即收回，不等下一拍。
	if got := botStep(bf); got != "allprop(bot:State=)" {
		t.Fatalf("击晕到期：主人应立即收到 State 复位的镜像:\n got: %s", got)
	}
	if bf.s.playerControlled(bf.bot) != 0 || bf.s.playerRooted(bf.bot) {
		t.Fatal("到期后不该再受控")
	}
}

// 击飞落在 AI 玩家身上（主人在 (100,5,200)、机器人 3 米外）：c56 / c78 / 位移记录主人只收一份
// （原先机器人出口再转一遍，双份），不推 State；位移记录同官服击飞的形（朝向是运动方向 1.571、速度推导 2、
// 跳起速度 15 / 重力 30；2026-12-14 复审订正 v1.6 的 4.712）；到点（1200ms）的落地三条到得了主人（原先发
// 出去就没了；三条 0xa / 0x600 / 0x700 是官服真人击飞落地的形：0xa 是飞行朝向 + π、0x600 是飞行朝向 − π 的
// 原值、0x700 是飞行朝向）；受控期间导航不推进；载体到期之后机器人照常跟上来。
func TestControlBotVictimLaunchReachesOwnerOnce(t *testing.T) {
	bf := newBotVictimFixture(t)
	land := "m24(bot,i:56) | m24(bot,i:78,me,s:,s:,i:1,f:100000000.000) | " +
		"alldest(bot,105.000,5.000,200.000,o=1.571,spd=2.0,m2=15.0,m3=30.0,f=0x2602)"
	if got := botControl(t, bf, "CS_wd_tjq02"); got != land {
		t.Fatalf("机器人被击飞：主人收到的帧不符:\n got: %s\nwant: %s", got, land)
	}
	if !bf.s.playerControlledBy(bf.bot, "launch") {
		t.Fatal("击飞在身：机器人应受控")
	}
	// 没推过 State，镜像拍也就没有东西要推：到位前一刻一帧没有。
	if got := botPump(bf, 1000*time.Millisecond); got != "" {
		t.Fatalf("位移到点之前不该有帧: %s", got)
	}
	// 位移到点（1200ms）：落地三条到主人，跳起速度 / 重力同飞行记录；机器人没有客户端替它演，位置直接落终点
	// （朝向背朝运动方向 4.712）。
	settle := landingTrio("bot", 105, 5, 200, math.Pi/2, 15, 30)
	if got := botPump(bf, 200*time.Millisecond); got != settle {
		t.Fatalf("击飞到点的落地三条不符:\n got: %s\nwant: %s", got, settle)
	}
	if pos := bf.bot.roleState.Position; pos[0] < 104.99 || pos[0] > 105.01 || pos[3] < 4.711 || pos[3] > 4.713 {
		t.Fatalf("机器人被击飞到点应落在 105、背朝运动方向: %v", pos)
	}
	// 载体到期（1500ms）之前：离主人 5 米，跟随本该起步——受控中导航不推进，一帧不走。
	if got := botPump(bf, 200*time.Millisecond); got != "" {
		t.Fatalf("受控期间机器人不该走: %s", got)
	}
	// 到期（1500ms）：导航接着走——朝主人的行走记录。
	walk := "alldest(bot,100.000,5.000,200.000,o=4.712,spd=6.0,m2=0.0,m3=0.0,f=0xf01)"
	if got := botPump(bf, 200*time.Millisecond); got != walk {
		t.Fatalf("载体到期不该有帧，之后机器人接着跟上主人（一条朝主人的行走记录）:\n got: %s\nwant: %s", got, walk)
	}
	// 之后：走到主人身旁停下——一步落到离主人 3 米处（跟随停距 botFollowStop：步长 = min(离主人距离 − 3, 2.4)，
	// 从 105 起是 2.0 米），站定记录。
	if got := botPump(bf, 2*time.Second); !strings.Contains(got, "alldest(bot,103.000,5.000,200.000,o=4.712,spd=0.0") {
		t.Fatalf("跟上来之后应在主人身旁停下: %s", got)
	}
	if pos := bf.bot.roleState.Position; pos[0] < 102.99 || pos[0] > 103.01 {
		t.Fatalf("停下时应离主人 3 米: %v", pos)
	}
	if bf.s.playerControlled(bf.bot) != 0 {
		t.Fatal("到期后不该再受控")
	}
}

// AI 玩家击飞在途（没到点）又挨了一记：后一段从前一段的终点算起（105 → 107，与 NPC、真人同），c78 的 N 累到
// 2；前一段的到点回调作废，后一段到点才落 107、发一次落地三条。（原先玩家 / 机器人没有在途续接，第二记从
// 服务端还停着的 103 算起、终点落在 105——头一记的终点。）
func TestControlBotLaunchChainsFromPendingDest(t *testing.T) {
	bf := newBotVictimFixture(t)
	first := "m24(bot,i:56) | m24(bot,i:78,me,s:,s:,i:1,f:100000000.000) | " +
		"alldest(bot,105.000,5.000,200.000,o=1.571,spd=2.0,m2=15.0,m3=30.0,f=0x2602)"
	if got := botControl(t, bf, "CS_wd_tjq02"); got != first {
		t.Fatalf("第一记击飞：主人收到的帧不符:\n got: %s\nwant: %s", got, first)
	}
	if got := botPump(bf, 400*time.Millisecond); got != "" {
		t.Fatalf("在途不该有帧: %s", got)
	}
	second := "m24(bot,i:56) | m24(bot,i:78,me,s:,s:,i:2,f:100000000.000) | " +
		"alldest(bot,107.000,5.000,200.000,o=1.571,spd=2.0,m2=15.0,m3=30.0,f=0x2602)"
	if got := botControl(t, bf, "CS_wd_tjq02"); got != second {
		t.Fatalf("在途又挨一记应从 105 再飞到 107:\n got: %s\nwant: %s", got, second)
	}
	// 前一段的到点（1200ms）：作废。后一段的到点（400 + 1200ms）：落 107，落地三条一次。
	if got := botPump(bf, 800*time.Millisecond); got != "" {
		t.Fatalf("被后一记顶掉的到位回调不该发记录: %s", got)
	}
	if pos := bf.bot.roleState.Position; pos[0] < 102.99 || pos[0] > 103.01 {
		t.Fatalf("后一记到位之前服务端位置不该动: %v", pos)
	}
	if got := botPump(bf, 400*time.Millisecond); got != landingTrio("bot", 107, 5, 200, math.Pi/2, 15, 30) {
		t.Fatalf("后一记到点的落地三条不符:\n got: %s", got)
	}
	if pos := bf.bot.roleState.Position; pos[0] < 106.99 || pos[0] > 107.01 {
		t.Fatalf("后一记到点应落在 107: %v", pos)
	}
}

// 击飞行的 MoveMS 写得比滞空短（300 毫秒，滞空 1000 毫秒）：服务端落定不早于滞空 + 200——到点在 1200ms，
// 不是 300ms（受击者落地才有落点可认）。位移窗口跟着到点算。
func TestControlBotLaunchSettleWaitsForLanding(t *testing.T) {
	bf := newBotVictimFixture(t)
	withHitEffects(t, `  <Property ID="CS_wd_tjq02" Kind="launch" Enabled="1" DurMS="1500" MoveMS="300"/>`)
	if got := botControl(t, bf, "CS_wd_tjq02"); !strings.Contains(got,
		"alldest(bot,105.000,5.000,200.000,o=1.571,spd=2.0,m2=15.0,m3=30.0,f=0x2602)") {
		t.Fatalf("前提：击飞的位移记录不符: %s", got)
	}
	if got := botPump(bf, 1000*time.Millisecond); got != "" {
		t.Fatalf("滞空没完（1000ms）不该落定: %s", got)
	}
	if got := botPump(bf, 200*time.Millisecond); got != landingTrio("bot", 105, 5, 200, math.Pi/2, 15, 30) {
		t.Fatalf("落定应在滞空 + 200ms（1200ms）:\n got: %s", got)
	}
}

// 击飞行的 MoveMS 写得比滞空短（300 毫秒，滞空 1000 毫秒）、真人在途一直没上报：服务端落定不早于滞空 + 200
// ——到点在 1200ms 不是 300ms；位移窗口也跟着到点算（到点后 1500ms 才封行走）。
func TestControlLaunchOnPlayerSettleWaitsForLanding(t *testing.T) {
	f := newPvpFixture(t)
	withHitEffects(t, `  <Property ID="zs_normal_00" Kind="launch" Enabled="1" DurMS="3000" MoveMS="300"/>`)
	f.jianghu(f.a)
	f.strike()
	f.drain()
	// strike 收尾那一刻（夹具时钟 1000ms）落的：按 MoveMS 是 1300ms 到点、2800ms 窗口；按滞空是 2200ms 到点、
	// 3700ms 窗口。
	f.pump(time.Second)
	for name, line := range pvpLines(f) {
		if joined := strings.Join(line, " | "); strings.Contains(joined, "alldest(b,") {
			t.Errorf("%s 线：滞空没完（2000ms）不该落定:\n%s", name, joined)
		}
	}
	f.pump(300 * time.Millisecond)
	land := landingTrio("b", 103, 5, 200, math.Pi/2, 15, 30)
	for name, line := range pvpLines(f) {
		if joined := strings.Join(line, " | "); !strings.Contains(joined, land) {
			t.Errorf("%s 线：落定应在滞空 + 200ms（2200ms）:\n got: %s\nwant 含: %s", name, joined, land)
		}
	}
	// 窗口：到点（2200ms）后 1500ms——拨到 3000ms（按 MoveMS 算的窗口 2800ms 已经过去）时载体还在（4000ms 到期），
	// 行走照收；拨到 4000ms 之前窗口都开着。
	f.pump(700 * time.Millisecond)
	if f.s.playerRooted(f.b) {
		t.Fatal("位移窗口按滞空算到 3700ms：3000ms 时不该封行走")
	}
}

// 任务技能「开太极」的拉进（订正行 Knock="pull"，走 c78 通道）落在 AI 玩家身上：到点（不早于滞空 1 秒 +
// 200ms）是停止记录一条，不是落地三条——落地三条只跟击飞走（v1.6 按通道判：c78 通道一律三条，挂在击晕
// 种类上的拉进 / 震开也被当成击飞）。
func TestControlQuestPullOnBotSettlesSingle(t *testing.T) {
	bf := newBotVictimFixture(t)
	sink := bf.s.sinkFor(bf.pl)
	bf.s.applyHitControl(sink, playerVictim(bf.bot), bf.s.controlAt("skill_musejuben_4", 1, hitBeat{2, 3}, bf.pl),
		playerHandle(bf.pl), bf.pl, bf.pl.roleState.Position, playerValue(bf.pl), hitBeat{2, 3}, false)
	sink.flush()
	record := "m24(bot,i:56) | m24(bot,i:78,me,s:,s:,i:1,f:100000000.000) | " +
		"alldest(bot,100.500,5.000,200.000,o=-1.571,spd=2.0,m2=4.0,m3=8.0,f=0x2602)"
	if got := strings.Join(botText(bf, bf.take()), " | "); !strings.HasSuffix(got, record) {
		t.Fatalf("开太极拉进 AI 玩家的帧不符:\n got: %s\nwant 结尾: %s", got, record)
	}
	settle := "alldest(bot,100.500,5.000,200.000,o=4.712,spd=0.0,m2=4.0,m3=8.0,f=0xa)"
	// 滞空 1 秒没到不落定（记录带 4 / 8；原按 MoveMS 850ms 落定）；在途机器人不推进导航，没有帧。
	if got := botPump(bf, 1000*time.Millisecond); got != "" {
		t.Fatalf("拉进滞空 1 秒没到不该落定:\n got: %s", got)
	}
	if got := botPump(bf, 250*time.Millisecond); got != settle {
		t.Fatalf("拉进到点应是一条停止记录:\n got: %s\nwant: %s", got, settle)
	}
}

// 任务技能「开太极」三段控制落在 AI 玩家身上（2026-12-14 用户定）：第 1 拍击晕（State 镜像、受控）；第 2 拍
// 拉进到离玩家 0.5 米处（记录朝外、转向 −2π；滞空 1 秒 + 200ms 才落定），载体已在身的重挂不中断受控（挂 / 摘帧
// 只发给受击者本人，机器人这条线看不到，真人那条线见 TestControlCarrierRegrantOnPlayer）；第 3 拍在 1 秒后
// 落在半空，把拉进顶掉（没有拉进的停止记录；官服群战包 1678.954 打真人就是这个形）：从拉进的终点朝外，
// 击飞形态，到点是落地三条（落定后背朝运动方向）。转向在原始字节里，见 TestControlQuestLaunchRecordRotatesForward。
func TestControlQuestThreeStagesOnBot(t *testing.T) {
	bf := newBotVictimFixture(t)
	stage := func(beat int) string {
		sink := bf.s.sinkFor(bf.pl)
		bf.s.applyHitControl(sink, playerVictim(bf.bot), bf.s.controlAt("skill_musejuben_4", 1, hitBeat{beat, 3}, bf.pl),
			playerHandle(bf.pl), bf.pl, bf.pl.roleState.Position, playerValue(bf.pl), hitBeat{beat, 3}, false)
		sink.flush()
		return strings.Join(botText(bf, bf.take()), " | ")
	}
	if got := stage(1); got != "allprop(bot:State=hurt_stun_2)" || !bf.s.playerControlledBy(bf.bot, "stun") {
		t.Fatalf("第 1 拍应击晕:\n got: %s", got)
	}
	pull := "alldest(bot,100.500,5.000,200.000,o=-1.571,spd=2.0,m2=4.0,m3=8.0,f=0x2602)"
	if got := stage(2); !strings.Contains(got, pull) || !bf.s.playerControlledBy(bf.bot, "stun") {
		t.Fatalf("第 2 拍拉进（载体已在身，重挂不中断受控）:\n got: %s\nwant 含: %s", got, pull)
	}
	// 拉进在途：滞空 1 秒 + 200ms 才到点，第 3 拍在 1 秒后就来（官服 7.0 秒）——落定之前没有停止记录
	// （官服拉进记录之后到震飞记录之间没有落地记录）。
	if got := botPump(bf, 850*time.Millisecond); got != "" {
		t.Fatalf("拉进滞空 1 秒没到不该落定:\n got: %s", got)
	}
	// 第 3 拍：拉进还在途，从它的终点 100.5 朝外飞到离玩家 5.5 米处。
	launch := "alldest(bot,105.500,5.000,200.000,o=1.571,spd=8.0,m2=7.8,m3=30.4,f=0x2602)"
	if got := stage(3); !strings.Contains(got, launch) || !bf.s.playerControlledBy(bf.bot, "stun") {
		t.Fatalf("第 3 拍击飞:\n got: %s", got)
	}
	// 到点不早于滞空 + 200ms（514 + 200 = 714ms）：落地三条，落定后背朝运动方向（4.712）。机器人夹具 200ms 一泵。
	// 拉进的到点时刻（第 2 拍后 1200ms，在这 600ms 里）已被第 3 拍顶掉：没有拉进的停止记录。
	if got := botPump(bf, 600*time.Millisecond); strings.Contains(got, "alldest(bot,") {
		t.Fatalf("滞空 + 200ms 没到不该落定、被顶掉的拉进到点不该发停止记录（600ms）: %s", got)
	}
	want := landingTrio("bot", 105.5, 5, 200, math.Pi/2, 7.8, 30.4)
	if got := botPump(bf, 200*time.Millisecond); got != want {
		t.Fatalf("击飞到点应是落地三条:\n got: %s\nwant: %s", got, want)
	}
}

// 武学「开太极(古谱)」（2026-12-15 真机反馈：用户放的是这一招）：三拍落在 AI 玩家身上与任务技能同一形——
// 第 1 拍击晕（State 镜像、受控），载体 7000ms 盖到第 2 拍；第 2 拍拉进到离玩家 0.5 米处（在途，被 1 秒后的
// 第 3 拍顶掉，没有停止记录）；第 3 拍击飞（落地三条）。主人挪到离机器人 6 米处（跟随停距 3 米之外）：不受控的话机器人下一拍就朝主人走
// （用户 23:47 的抓包里载体一到期机器人就走了）——受控期间一条位移记录都不该有，期满才接着跟上。
func TestControlTaijiSkillThreeStagesOnBot(t *testing.T) {
	bf := newBotVictimFixture(t)
	skill := "CS_wd_tjq08"
	bf.pl.roleState.Position = [4]float64{97, 5, 200, math.Pi / 2}
	stage := func(beat int) string {
		sink := bf.s.sinkFor(bf.pl)
		bf.s.applyHitControl(sink, playerVictim(bf.bot), bf.s.controlAt(skill, 1, hitBeat{beat, 3}, bf.pl),
			playerHandle(bf.pl), bf.pl, bf.pl.roleState.Position, playerValue(bf.pl), hitBeat{beat, 3}, false)
		sink.flush()
		return strings.Join(botText(bf, bf.take()), " | ")
	}
	if got := stage(1); got != "allprop(bot:State=hurt_stun_2)" || !bf.s.playerControlledBy(bf.bot, "stun") {
		t.Fatalf("第 1 拍应击晕:\n got: %s", got)
	}
	// 第 2 拍在 5667ms 之后：5.9 秒时还晕着，窗口里没有朝主人走的行走记录。
	if walk := botPump(bf, 5900*time.Millisecond); strings.Contains(walk, "alldest(bot,") || !bf.s.playerControlledBy(bf.bot, "stun") {
		t.Fatalf("击晕应盖到第 2 拍、其间不走动:\n got: %s", walk)
	}
	pull := "alldest(bot,97.500,5.000,200.000,o=-1.571,spd=2.0,m2=4.0,m3=8.0,f=0x2602)"
	if got := stage(2); !strings.Contains(got, pull) || !bf.s.playerControlledBy(bf.bot, "stun") {
		t.Fatalf("第 2 拍拉进（载体已在身，重挂不中断受控）:\n got: %s\nwant 含: %s", got, pull)
	}
	// 拉进在途：滞空 1 秒 + 200ms 才到点，第 3 拍在 1 秒后就来——落定之前没有停止记录、不走动。
	if got := botPump(bf, 1000*time.Millisecond); got != "" {
		t.Fatalf("拉进滞空 1 秒没到不该落定、在途不该走动:\n got: %s", got)
	}
	launch := "alldest(bot,102.500,5.000,200.000,o=1.571,spd=8.0,m2=7.8,m3=30.4,f=0x2602)"
	if got := stage(3); !strings.Contains(got, launch) || !bf.s.playerControlledBy(bf.bot, "stun") {
		t.Fatalf("第 3 拍击飞:\n got: %s", got)
	}
	// 位移窗口里导航照常 tick（封行走的是受控、窗口里不封）：机器人离主人只剩 0.5 米，导航发的是站定记录
	// （f=0x0）——不是走动。落定前不该有落地三条。
	if got := botPump(bf, 600*time.Millisecond); strings.Contains(got, "f=0xf01") || strings.Contains(got, "f=0xa)") {
		t.Fatalf("滞空 + 200ms 没到不该落定、受控期间不该走动（600ms）: %s", got)
	}
	if got := botPump(bf, 200*time.Millisecond); got != landingTrio("bot", 102.5, 5, 200, math.Pi/2, 7.8, 30.4) {
		t.Fatalf("击飞到点应是落地三条:\n got: %s", got)
	}
	// 落地后还封着（第 3 拍重挂的 1500ms 没满）：不走；期满镜像复位、机器人接着朝主人走。
	if got := botPump(bf, 600*time.Millisecond); strings.Contains(got, "f=0xf01") {
		t.Fatalf("落地后 1500ms 之前不该走动: %s", got)
	}
	resume := botPump(bf, 400*time.Millisecond)
	if !strings.Contains(resume, "allprop(bot:State=)") || !strings.Contains(resume, ",spd=6.0,") ||
		bf.s.playerControlledBy(bf.bot, "stun") {
		t.Fatalf("期满应复位 State 并接着跟上主人:\n got: %s", resume)
	}
}

// 武学「开太极(古谱)」与无为形态走真实出招链落在真人身上（官服群战包 25 次施放就是这个形：真人打真人）：a 出招、
// b 在 1 米内，按订正后的三拍推进——第 1 拍（333ms）b 自己的线上挂载体、推封位、置硬直态，a 线镜像 State；
// 第 2 拍（6000ms）先摘后挂 → c56 → c78 → 拉进记录；第 3 拍（7000ms，官服是第 2 拍后 1.0 秒；产物现状是本体
// 7934、无为形态缺这一拍，见命中节拍订正表）同上 → 击飞记录 → 落地三条。
// 位移走 c78 通道并带位移记录（官服这一招打真人就是 c78，不是拉近种类缺省的 c79 无记录）。
// 这一招耗战意：a 带 100；b 的血要够挨三下。
func TestControlTaijiSkillOnPlayer(t *testing.T) {
	for _, skill := range []string{"CS_wd_tjq08", "wuji_CS_wd_tjq08"} {
		t.Run(skill, func(t *testing.T) {
			f := newPvpFixture(t)
			fullHitEffects(t)
			f.jianghu(f.a)
			f.jianghu(f.b)
			st := &f.a.combat
			st.mu.Lock()
			f.s.ensureLiveLocked(st, f.a)
			st.live.sp = 100
			st.mu.Unlock()
			f.setHP(f.b, 100000, 100000)
			pos := f.a.roleState.Position
			f.s.handleSkillCast(f.a, castMessage(skill, float32(pos[0]), 5, float32(pos[2]), float32(math.Pi/2), nil, 0, 0, 0))
			f.drain()
			f.pump(400 * time.Millisecond)
			first := f.take(f.b)
			pvpHas(t, "b 首击", first, "b:CantMove=1", "m169(i:0,s:buf_CS_wd_tjq08,b,a,", "b:State=hurt_stun_2")
			if strings.Contains(strings.Join(first, " | "), "m24(b,i:56)") {
				t.Fatalf("首击不该有位移帧（官服首击只有伤害与硬直态）:\n%s", strings.Join(first, " | "))
			}
			pvpHas(t, "a 首击", f.take(f.a), "b:State=hurt_stun_2")
			f.take(f.c)
			if !f.s.playerControlledBy(f.b, "stun") {
				t.Fatal("首击后 b 应在击晕里")
			}

			f.pump(5700 * time.Millisecond) // 6100ms：第 2 拍 6000ms
			pvpHas(t, "b 拉进", f.take(f.b), "m169(i:1,s:buf_CS_wd_tjq08,b,a,", "m169(i:0,s:buf_CS_wd_tjq08,b,a,",
				"m24(b,i:56) | m24(b,i:78,a,s:,s:,i:1,f:100000000.000)",
				"alldest(b,100.500,5.000,200.000,o=-1.571,spd=2.0,m2=4.0,m3=8.0,f=0x2602)")
			pvpHas(t, "a 拉进", f.take(f.a), "m24(b,i:56) | m24(b,i:78,a,s:,s:,i:1,f:100000000.000)",
				"alldest(b,100.500,5.000,200.000,o=-1.571,spd=2.0,m2=4.0,m3=8.0,f=0x2602)")
			f.take(f.c)

			// 拉进在途：滞空 1 秒 + 200ms 才到点（6100 + 1200 = 7300ms），第 3 拍在 1 秒后就来——官服拉进
			// 记录之后到震飞记录之间没有落地记录（群战包 1678.954：记录 +0.075 秒、震飞记录 +1.120 秒）。
			// 原按 MoveMS 850ms 落定，6970ms 就有一条停止记录把目标按到地上。
			before := f.b.roleState.Position
			f.pump(870 * time.Millisecond) // 6970ms：第 3 拍之前
			for _, pl := range []*Player{f.b, f.a, f.c} {
				if got := strings.Join(f.take(pl), " | "); got != "" {
					t.Fatalf("拉进滞空 1 秒没到、第 3 拍之前不该有帧（原这里有拉进的停止记录）: %s", got)
				}
			}
			if pos := f.b.roleState.Position; pos != before {
				t.Fatalf("拉进在途服务端位置不该动: %v", pos)
			}
			if !f.s.playerControlledBy(f.b, "stun") {
				t.Fatal("拉进在途、第 3 拍之前 b 应还在击晕里（第 2 拍重挂的 2000ms 到 8100ms 才满）")
			}

			f.pump(40 * time.Millisecond) // 7010ms：第 3 拍 7000ms
			pvpHas(t, "b 击飞", f.take(f.b), "m169(i:1,s:buf_CS_wd_tjq08,b,a,", "m169(i:0,s:buf_CS_wd_tjq08,b,a,",
				"m24(b,i:56) | m24(b,i:78,a,s:,s:,i:2,f:100000000.000)",
				"alldest(b,105.500,5.000,200.000,o=1.571,spd=8.0,m2=7.8,m3=30.4,f=0x2602)")
			pvpHas(t, "a 击飞", f.take(f.a), "m24(b,i:56) | m24(b,i:78,a,s:,s:,i:2,f:100000000.000)",
				"alldest(b,105.500,5.000,200.000,o=1.571,spd=8.0,m2=7.8,m3=30.4,f=0x2602)")
			f.take(f.c)
			// 击飞不早于滞空 + 200ms 落定：落地三条，落定后背朝运动方向。定时从这一拍被处理的那一刻起算
			//（夹具把时钟拨到 7010ms 才处理第 3 拍：7010 + 714 = 7724ms）。
			// 7300ms 拉进的到点时刻被第 3 拍顶掉：没有停止记录；击飞自己滞空 + 200ms 没到也不落定。
			f.pump(690 * time.Millisecond) // 7700ms
			for _, pl := range []*Player{f.b, f.a, f.c} {
				if got := strings.Join(f.take(pl), " | "); got != "" {
					t.Fatalf("滞空 + 200ms 没到不该落定、被顶掉的拉进到点不该发停止记录: %s", got)
				}
			}
			f.pump(30 * time.Millisecond) // 7730ms
			for _, pl := range []*Player{f.b, f.a} {
				if got := strings.Join(f.take(pl), " | "); got != landingTrio("b", 105.5, 5, 200, math.Pi/2, 7.8, 30.4) {
					t.Fatalf("击飞到点应是落地三条:\n got: %s", got)
				}
			}
			f.take(f.c)
			// 第 3 拍重挂 1500ms（到 8510ms）：之前还晕着，过后摘载体、复位 State。
			f.pump(770 * time.Millisecond) // 8500ms
			if !f.s.playerControlledBy(f.b, "stun") {
				t.Fatal("击飞后 1500ms 之前 b 应还在击晕里")
			}
			f.pump(30 * time.Millisecond) // 8530ms
			pvpHas(t, "b 期满", f.take(f.b), "m169(i:1,s:buf_CS_wd_tjq08,b,a,", "b:State=")
			if f.s.playerControlledBy(f.b, "stun") {
				t.Fatal("期满后 b 不该再晕着")
			}
		})
	}
}

// 受控载体已在真人身上、同一招的后续一击又落一次：先摘后挂（官服 738.115：摘 41 → 挂 41）——受击者自己那条
// 线先收到摘帧再收到挂帧；不是只发一条挂帧（v1.7 之前）。受控全程在。
func TestControlCarrierRegrantOnPlayer(t *testing.T) {
	f := newPvpFixture(t)
	withHitEffects(t, `  <Property ID="zs_normal_00" Kind="stun" Enabled="1" Beat="all" DurMS="4000"/>`)
	f.jianghu(f.a)
	_, line, _ := f.strike()
	joined := strings.Join(line, " | ")
	add, del := "m169(i:0,s:buf_xuanyun,b,a,", "m169(i:1,s:buf_xuanyun,b,a,"
	if n := strings.Count(joined, add); n != 2 {
		t.Fatalf("普攻两击都该挂载体（第二击是重挂）: 挂帧 %d 条\n%s", n, joined)
	}
	if strings.Count(joined, del) != 1 {
		t.Fatalf("载体已在身的那一击应先补一条摘帧:\n%s", joined)
	}
	firstAdd := strings.Index(joined, add)
	atAdd, atDel := strings.Index(joined[firstAdd+1:], add)+firstAdd+1, strings.Index(joined, del)
	if atDel < firstAdd || atDel > atAdd {
		t.Fatalf("摘帧应跟在首击的挂帧之后、重挂的挂帧之前:\n%s", joined)
	}
	if f.s.playerControlled(f.b) == 0 {
		t.Fatal("重挂之后受控应还在")
	}
}

// 受控载体不在身上时落控：只发挂帧（官服 737.115：载体 735.450 已期满，只挂 41）。
func TestControlCarrierGrantWhenAbsentSendsAddOnly(t *testing.T) {
	f := newPvpFixture(t)
	withHitEffects(t, `  <Property ID="zs_normal_00" Kind="stun" Enabled="1" DurMS="500"/>`)
	f.jianghu(f.a)
	f.strike()
	f.pump(time.Second) // 载体 500ms 到期
	f.drain()
	f.cast(f.a, basicAttack, f.b)
	f.pump(time.Second)
	joined := strings.Join(f.take(f.b), " | ")
	if strings.Contains(joined, "m169(i:1,s:buf_xuanyun,b,a,") || strings.Count(joined, "m169(i:0,s:buf_xuanyun,b,a,") != 1 {
		t.Fatalf("载体已到期的那次命中只该发挂帧（首击一条）:\n%s", joined)
	}
}

// 载体已在身、重挂那一次触发判定没过（带部分几率的 buff：buf_wood_stun 18%）：身上的那一条照旧，刚补的摘帧
// 收回不了——把那一条原样再挂回去。受击者线上是摘 → 挂，受控不断（到期时刻还是头一次的）。
func TestControlCarrierRegrantRollFailedRestores(t *testing.T) {
	f := newPvpFixture(t)
	kinds := strings.Replace(flinchKinds(t), "</Object>",
		`  <Property ID="lucky" Name="测试部分几率载体" Enabled="1" DefaultMS="3000" MaxMS="20000"`+"\n"+
			`            Block="move" Props="CantMove" Buff="buf_wood_stun"/>`+"\n</Object>", 1)
	withTables(t, kinds, `  <Property ID="zs_normal_00" Kind="lucky" Enabled="1" Beat="all" DurMS="4000"/>`)
	// 必中且不闪避：0.15 × 100 = 15 < 18（buf_wood_stun 的触发几率），又高于闪避 / 招架的判定线。
	combatRoll = func() float64 { return 0.15 }
	f.jianghu(f.a)
	f.strike()
	if f.s.playerControlled(f.b) == 0 {
		t.Fatal("前提：头一次载体应挂上")
	}
	f.pump(time.Second) // 过了普攻的冷却（载体 4000ms 还在）
	f.drain()
	combatRoll = func() float64 { return 0.99 } // 触发判定不中
	f.cast(f.a, basicAttack, f.b)
	f.pump(time.Second)
	joined := strings.Join(f.take(f.b), " | ")
	del, add := "m169(i:1,s:buf_wood_stun,b,a,", "m169(i:0,s:buf_wood_stun,b,a,"
	if strings.Count(joined, del) != 2 || strings.Count(joined, add) != 2 ||
		strings.Index(joined, del) > strings.Index(joined, add) {
		t.Fatalf("判定没过的两击应各是摘 → 挂（把身上那一条挂回去）:\n%s", joined)
	}
	if f.s.playerControlled(f.b) == 0 {
		t.Fatal("判定没过受控也不该中断（身上那一条照旧）")
	}
}

// 短暂的受击反应态（种类表 StateMS）落在 AI 玩家身上：State 镜像挂得上、到点（700ms）经同一条
// 路立即清得掉，不等下一拍；受控照旧。
func TestControlBotVictimStateMSLapses(t *testing.T) {
	bf := newBotVictimFixture(t)
	// 落地时刻错开镜像拍半个步长：到点那一刻清没清，才看得出是不是在等下一拍。
	bf.advance(100 * time.Millisecond)
	bf.s.CombatPump()
	bf.take()
	withTables(t, flinchKinds(t), `  <Property ID="CS_jh_xfz02" Kind="flinch" Enabled="1" DurMS="3000"/>`)
	if got := botControl(t, bf, "CS_jh_xfz02"); got != "allprop(bot:State=hurt_flinch)" {
		t.Fatalf("机器人受击反应态：主人应收到一条 State 镜像:\n got: %s", got)
	}
	for i := 1; i <= 6; i++ {
		if got := botStep(bf); got != "" {
			t.Fatalf("到点之前不该有帧（落地后 %d00ms）: %s", i, got)
		}
	}
	if got := botStep(bf); got != "allprop(bot:State=)" {
		t.Fatalf("State 应在 700ms 到点立即经镜像复位:\n got: %s", got)
	}
	if !bf.s.playerControlledBy(bf.bot, "flinch") {
		t.Fatal("State 清了受控还要在")
	}
}

// 击退落在 AI 玩家身上（产物行 CS_jh_dldm07，主人 3 米外）：机器人照玩家通道收 c56 → c79（带
// 动作名），但它没有客户端替它演——位移记录照发、到点有停止记录（真人受击者两样都没有）。
func TestControlBotVictimPush(t *testing.T) {
	bf := newBotVictimFixture(t)
	land := "m24(bot,i:56) | m24(bot,i:79,me,s:hurt_f_1_l) | " +
		"alldest(bot,106.000,5.000,200.000,o=1.571,spd=2.0,m2=4.0,m3=8.0,f=0x2602)"
	if got := botControl(t, bf, "CS_jh_dldm07"); got != land {
		t.Fatalf("机器人被击退：主人收到的帧不符:\n got: %s\nwant: %s", got, land)
	}
	// 载体 500ms 到期，落定不早于滞空 1 秒 + 200ms（原按 MoveMS 500ms 落定）：到点之前没有帧。这一段验不出
	// 在途停手（夹具里机器人登场后 1 秒内不 tick、离主人在停距上）——那个见 TestControlBotHeldWhileKnockInFlight。
	// 机器人夹具 200ms 一泵：拨 1000ms 是到点前一刻。
	settle := "alldest(bot,106.000,5.000,200.000,o=1.571,spd=0.0,m2=4.0,m3=8.0,f=0xa)"
	if got := botPump(bf, 1000*time.Millisecond); got != "" {
		t.Fatalf("到点之前不该有帧: %s", got)
	}
	if got := botPump(bf, 200*time.Millisecond); !strings.Contains(got, settle) {
		t.Fatalf("击退到点的停止记录不符:\n got: %s\nwant: %s", got, settle)
	}
	if pos := bf.bot.roleState.Position; pos[0] < 105.99 || pos[0] > 106.01 {
		t.Fatalf("机器人被击退到点应落在 106: %v", pos)
	}
}

// 拉近落在 AI 玩家身上（产物行 CS_sl_lzs07「将目标拉至身边」，主人 3 米外；2026-12-14 审查）：机器人照
// 玩家通道收 c56 → c79（动作空，官服打真人的形），但它没有客户端替它演——位移记录照发（终点在主人
// 身前 0.5 米、朝着主人）、到点有停止记录（真人受击者两样都没有）。
func TestControlBotVictimPull(t *testing.T) {
	bf := newBotVictimFixture(t)
	land := "m24(bot,i:56) | m24(bot,i:79,me,s:) | " +
		"alldest(bot,100.500,5.000,200.000,o=-1.571,spd=2.0,m2=4.0,m3=8.0,f=0x2602)"
	if got := botControl(t, bf, "CS_sl_lzs07"); got != land {
		t.Fatalf("机器人被拉近：主人收到的帧不符:\n got: %s\nwant: %s", got, land)
	}
	// 载体 850ms 到期，落定不早于滞空 1 秒 + 200ms（原按 MoveMS 850ms 落定）：到期到落定之间不推进导航。
	// 机器人夹具 200ms 一泵：拨 1000ms 是到点前一刻。
	settle := "alldest(bot,100.500,5.000,200.000,o=4.712,spd=0.0,m2=4.0,m3=8.0,f=0xa)"
	if got := botPump(bf, 1000*time.Millisecond); got != "" {
		t.Fatalf("到点之前不该有帧: %s", got)
	}
	if got := botPump(bf, 200*time.Millisecond); !strings.Contains(got, settle) {
		t.Fatalf("拉近到点的停止记录不符:\n got: %s\nwant: %s", got, settle)
	}
	if pos := bf.bot.roleState.Position; pos[0] < 100.499 || pos[0] > 100.501 {
		t.Fatalf("机器人被拉近距离落在主人身前 0.5 米: %v", pos)
	}
}

// 击倒落在 AI 玩家身上：主人收击倒帧簇一份，不推 State。
func TestControlBotVictimKnockdown(t *testing.T) {
	bf := newBotVictimFixture(t)
	cluster := "m24(bot,i:56) | m24(bot,i:4,me,i:1,i:2000,f:1.571) | loc(bot,103.000,5.000,200.000,1.571)"
	if got := botControl(t, bf, "CS_wd_qfjf02"); got != cluster {
		t.Fatalf("机器人被击倒：主人收到的帧不符:\n got: %s\nwant: %s", got, cluster)
	}
	if !bf.s.playerRooted(bf.bot) {
		t.Fatal("击倒中的机器人应封行走")
	}
	// 到期（2 秒）：击倒没推过 State，镜像也没有东西要收回。
	if got := botPump(bf, 2500*time.Millisecond); got != "" {
		t.Fatalf("击倒到期不该有帧: %s", got)
	}
	if bf.s.playerControlled(bf.bot) != 0 {
		t.Fatal("到期后不该再受控")
	}
}

// 主人出普攻打中 AI 玩家（两击）：受击帧（m24 17）主人每击只收一份、与命中节拍 m205 同数——
// 帧汇下发时受众已经直收，机器人出口会转的只发给其余对端（原先经出口再转给受众一遍，双份）。
func TestControlBotVictimHitFramesReachOwnerOnce(t *testing.T) {
	bf := newBotVictimFixture(t)
	bf.pl.roleState.PKMode = 2
	pos := bf.pl.roleState.Position
	bf.bot.roleState.Position = [4]float64{pos[0] + 1, 5, pos[2], 0} // 普攻射程 2 米（登场在 3 米外）
	bf.s.handleSkillCast(bf.pl, castMessage(basicAttack, float32(pos[0]), 5, float32(pos[2]), float32(math.Pi/2),
		pvpKey(bf.bot), float32(pos[0]+1), 5, float32(pos[2])))
	bf.take()
	got := botPump(bf, time.Second)
	hits, beats := strings.Count(got, "m24(bot,i:17,"), strings.Count(got, "m205(me,s:zs_normal_00,bot)")
	if beats != 2 || hits != beats {
		t.Fatalf("普攻两击：受击帧主人每击只该收一份（与命中节拍同数）: 受击 %d / 节拍 %d\n%s", hits, beats, got)
	}
}

// 主人出「击晕＋拉近」的普攻打中 AI 玩家（任务技能「开太极」那种带 State 的受控同时带位移）：
// 主人线路上的次序与官服同一个——受击帧在前，State 镜像与位移帧簇紧随（镜像帧排进帧汇，不抢
// 在汇里的帧之前到）。位移受击（击飞 / 击退）自己不推 State，那种的次序见上一个。
func TestControlBotVictimStateMirrorsInOrder(t *testing.T) {
	bf := newBotVictimFixture(t)
	withHitEffects(t, `  <Property ID="zs_normal_00" Kind="stun" Enabled="1" DurMS="3000"`+
		` Knock="pull" Dist="0.5" MoveMS="850" Speed="2" Motion2="4" Motion3="8" MoveFlags="0x2602" StopFlags="0xa"/>`)
	bf.pl.roleState.PKMode = 2
	pos := bf.pl.roleState.Position
	bf.bot.roleState.Position = [4]float64{pos[0] + 1, 5, pos[2], 0}
	bf.s.handleSkillCast(bf.pl, castMessage(basicAttack, float32(pos[0]), 5, float32(pos[2]), float32(math.Pi/2),
		pvpKey(bf.bot), float32(pos[0]+1), 5, float32(pos[2])))
	bf.take()
	got := botPump(bf, time.Second)
	hit := strings.Index(got, "m24(bot,i:17,")
	state, c56, c78 := strings.Index(got, "allprop(bot:State=hurt_stun_2)"), strings.Index(got, "m24(bot,i:56)"),
		strings.Index(got, "m24(bot,i:78,me,s:,s:,i:1,f:100000000.000)")
	if !(hit >= 0 && hit < state && state < c56 && c56 < c78) {
		t.Fatalf("击中 AI 玩家：主人线路应是 受击帧 → State 镜像 → c56 → c78:\n%s", got)
	}
	if strings.Count(got, "m24(bot,i:56)") != 1 {
		t.Fatalf("c56 主人只该收一份:\n%s", got)
	}
}

// 受击晕的 AI 玩家被打成重伤：镜像换成重伤态，不是受控态（倒地的人 State 归倒地流程，与真人
// 受控的复位同一个口径）；重伤的受击态收掉后清空，不回到击晕态。
func TestControlBotVictimDownStateWinsMirror(t *testing.T) {
	bf := newBotVictimFixture(t)
	if got := botControl(t, bf, "CS_jh_xfz02"); got != "allprop(bot:State=hurt_stun_2)" {
		t.Fatalf("机器人受击晕：主人应收到一条 State 镜像:\n got: %s", got)
	}
	st := &bf.bot.combat
	st.mu.Lock()
	st.live.down, st.live.hurtShown = logicInjury, true
	st.mu.Unlock()
	bf.s.botMirrorState(bf.bot)
	if got := strings.Join(botText(bf, bf.take()), " | "); got != "allprop(bot:State=hurt_spitout)" {
		t.Fatalf("击晕中被打成重伤：镜像应是重伤态:\n got: %s", got)
	}
	st.mu.Lock()
	st.live.hurtShown = false
	st.mu.Unlock()
	bf.s.botMirrorState(bf.bot)
	if got := strings.Join(botText(bf, bf.take()), " | "); got != "allprop(bot:State=)" {
		t.Fatalf("重伤的受击态收掉：镜像应清空:\n got: %s", got)
	}
	if !bf.s.playerControlledBy(bf.bot, "stun") {
		t.Fatal("前提：击晕的载体还要在")
	}
}

// ---- 位移窗口 ----

// 击晕行上带拉近（任务技能「开太极」那种）：窗口里不封行走（拉近是客户端演的位移），
// 窗口过了封；不带位移的击晕从头封到尾。
func TestControlDisplacementWindowOnStunRow(t *testing.T) {
	for _, c := range []struct {
		name, knock string
		window      bool
	}{
		{"击晕带拉近", ` Knock="pull" Dist="0.5" MoveMS="850" Speed="2" Motion2="4" Motion3="8" MoveFlags="0x2602" StopFlags="0xa"`, true},
		{"击晕不带位移", "", false},
	} {
		f := newPvpFixture(t)
		withHitEffects(t, `  <Property ID="zs_normal_00" Kind="stun" Enabled="1" DurMS="4000"`+c.knock+`/>`)
		f.jianghu(f.a)
		f.strike()
		f.drain()
		if rooted := f.s.playerRooted(f.b); rooted == c.window {
			t.Errorf("%s：刚落地的 rooted = %v", c.name, rooted)
		}
		// 窗口跟着到点算：带拉近的到点是滞空 1 秒 + 200ms（原按 MoveMS 850ms），窗口到 3700ms。
		f.pump(2500 * time.Millisecond) // 3500ms：带拉近的窗口还开着；不带位移的一直封着
		if rooted := f.s.playerRooted(f.b); rooted != !c.window {
			t.Errorf("%s：2500ms 时 rooted = %v", c.name, rooted)
		}
		f.pump(300 * time.Millisecond) // 3800ms：窗口过了
		if rooted := f.s.playerRooted(f.b); !rooted {
			t.Errorf("%s：窗口过了应封行走", c.name)
		}
	}
}

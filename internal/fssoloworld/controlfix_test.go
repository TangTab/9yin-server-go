// controlfix_test.go 击飞 / 击倒真机订正（2026-12-13 晚）的回归：
//
//	击飞的 hurt_spitout 是短暂的受击反应态（种类表 StateMS）：到点先清、受控照旧；
//	击倒发官服那一簇帧（c56 → m24[受击者, 4, 攻击者, 1, 时长毫秒, 朝向] → 受击者位置帧），
//	不推 State；
//	受击者是 AI 玩家时 State 只到得了属性镜像（0x2D）：挂得上也要清得掉，停止记录要到对端；
//	带位移的受控对行走的豁免只限位移窗口。
package fssoloworld

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
)

// pvpLines 取走三个人的在途帧。
func pvpLines(f *pvpFixture) map[string][]string {
	return map[string][]string{"a": f.take(f.a), "b": f.take(f.b), "c": f.take(f.c)}
}

// 载体比 StateMS 短的击飞（500ms）：到期已经清过 State，StateMS 到点不再重发。
func TestControlLaunchStateNotRepushedAfterControlEnds(t *testing.T) {
	f := newPvpFixture(t)
	withHitEffects(t, `  <Property ID="zs_normal_00" Kind="launch" Enabled="1" DurMS="500"/>`)
	f.jianghu(f.a)
	a, b, c := f.strike()
	f.drain()
	for name, line := range map[string][]string{"a": a, "b": b, "c": c} {
		pvpHas(t, name, line, "b:State=hurt_spitout")
	}
	// 载体 500ms 到期（夹具时钟 1500ms）：清 State、摘载体。
	f.pump(600 * time.Millisecond)
	expired := pvpLines(f)
	for name, line := range expired {
		pvpHas(t, "到期 "+name, line, "b:State=")
	}
	pvpHas(t, "到期 b", expired["b"], "m169(i:1,s:buf_cant_flurry_01,b,a,s:丁戊己,s:甲乙丙")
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

// 击晕中再被击飞：hurt_spitout 到点后换回身上还挂着的击晕的 State，不是清空。
func TestControlLaunchStateLapsesToOtherControl(t *testing.T) {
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
	withHitEffects(t, `  <Property ID="zs_normal_00" Kind="launch" Enabled="1" DurMS="3000"/>`)
	f.cast(f.a, basicAttack, f.b)
	f.drain()
	f.pump(time.Second)
	for name, line := range pvpLines(f) {
		pvpHas(t, "击飞 "+name, line, "b:State=hurt_spitout")
	}
	f.pump(700 * time.Millisecond)
	for name, line := range pvpLines(f) {
		if joined := strings.Join(line, " | "); !strings.Contains(joined, "b:State=hurt_stun_2") || pvpStateFrames(line) != 1 {
			t.Errorf("%s 线：击飞的 State 到点应换回击晕的:\n%s", name, joined)
		}
	}
	if !f.s.playerControlledBy(f.b, "stun") {
		t.Fatal("击晕的载体还要在")
	}
}

// pvpStateFrames 一条线路上主体是 b 的 State 帧有几条。
func pvpStateFrames(line []string) int {
	return strings.Count(strings.Join(line, " | "), "b:State=")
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

// ---- 击飞：State 是短暂的受击反应态 ----

// 击飞落在玩家 b 身上：三条线都收 State=hurt_spitout → c56 → c79；StateMS=700 到点三条线
// 都收复位，受控照旧（出招回 9023）；到点三条线都收停止记录；位移窗口里行走上报照收、
// 窗口过了照封；载体到期只摘载体，State 不重发。
func TestControlLaunchStateLapsesOnPlayer(t *testing.T) {
	f := newPvpFixture(t)
	withHitEffects(t, `  <Property ID="zs_normal_00" Kind="launch" Enabled="1" DurMS="3000"/>`)
	f.jianghu(f.a)
	a, b, c := f.strike()
	f.drain()
	for name, line := range map[string][]string{"a": a, "b": b, "c": c} {
		pvpHas(t, name, line, "b:State=hurt_spitout", "m24(b,i:56)", "m24(b,i:79,a,s:hurt_f_1_l)")
		pvpBefore(t, name, line, "b:State=hurt_spitout", "m24(b,i:56)")
	}
	// strike 收尾那一刻（夹具时钟 1000ms）落的：State 到点 1700ms、位移到点 2100ms、
	// 位移窗口到 3600ms、载体 4000ms 到期。
	// 位移窗口里（位移 1100ms + 宽限 1500ms）：击飞的载体封着行走，但位移由客户端演、
	// 落点靠它的行走上报——照收。
	f.s.handleMovementUpload(f.b, makeWalkCustom(102, 5, 200))
	if pos := f.b.roleState.Position; pos[0] != 102 {
		t.Fatalf("击飞在途的行走上报应照收: %v", pos)
	}
	f.drain()
	f.pump(650 * time.Millisecond)
	for name, line := range pvpLines(f) {
		if joined := strings.Join(line, " | "); joined != "" {
			t.Fatalf("StateMS 之前不该有帧（%s 线）: %s", name, joined)
		}
	}
	f.pump(50 * time.Millisecond)
	for name, line := range pvpLines(f) {
		pvpHas(t, "到点 "+name, line, "b:State=")
	}
	if !f.s.playerControlledBy(f.b, "launch") {
		t.Fatal("State 清了受控还要在")
	}
	if got := strings.Join(f.cast(f.b, basicAttack, f.a), " | "); got != "m1(i:2,s:9023)" {
		t.Fatalf("State 清了出招仍应回 9023: %s", got)
	}
	f.drain()
	// 位移到点：三条线都收停止记录；上报过的位置以客户端为准。
	f.pump(400 * time.Millisecond)
	for name, line := range pvpLines(f) {
		pvpHas(t, "落地 "+name, line, "alldest(b,104.000,5.000,200.000,o=1.571,spd=0.0,m2=5.5,m3=9.8,f=0xa)")
	}
	if pos := f.b.roleState.Position; pos[0] != 102 {
		t.Fatalf("上报过的位置以客户端为准，到点不该覆盖: %v", pos)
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
	// 窗口过了、载体还在：行走照封（m15 与 67B 位移包同一道闸）。
	f.pump(500 * time.Millisecond)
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
	// 载体到期：摘载体、放开属性位；State 到点时清过，不重发。
	f.pump(450 * time.Millisecond)
	expired := pvpLines(f)
	for name, line := range expired {
		if pvpStateFrames(line) != 0 {
			t.Errorf("到期不该再推 State（%s 线）:\n%s", name, strings.Join(line, " | "))
		}
	}
	pvpHas(t, "到期 b", expired["b"], "m169(i:1,s:buf_cant_flurry_01,b,a,s:丁戊己,s:甲乙丙", "b:CantMove=0")
	if f.s.playerControlled(f.b) != 0 || f.s.playerRooted(f.b) {
		t.Fatal("到期后不该再受控")
	}
}

// 击飞的 State 保持期间（700ms）同一种受控又落一次：State 没变不重推，保持期从最后一次落地
// 重新算——第一次的到点什么都不动，第二次的到点清一次。原先第二次不排到点、第一次到点把
// 同一个 State 原样再推一遍，等于清不掉。
func TestControlLaunchStateRetimedOnReapply(t *testing.T) {
	f := newPvpFixture(t)
	withHitEffects(t, `  <Property ID="zs_normal_00" Kind="launch" Enabled="1" DurMS="8000"/>`)
	f.jianghu(f.a)
	f.strike()
	f.drain()
	// 300ms 后又落一处击飞（直接走引擎：a 的普攻还没收招）。
	f.pump(300 * time.Millisecond)
	f.drain()
	sink := f.s.sinkFor(f.a)
	f.s.applyHitControl(sink, playerVictim(f.b), f.s.controlAt(basicAttack, 1, hitBeat{1, 1}, f.a),
		playerHandle(f.a), f.a, f.a.roleState.Position, playerValue(f.a), hitBeat{1, 1}, false)
	sink.flush()
	for name, line := range pvpLines(f) {
		pvpHas(t, "再落 "+name, line, "m24(b,i:79,a,s:hurt_f_1_l)")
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
		if joined := strings.Join(line, " | "); pvpStateFrames(line) != 1 || !strings.Contains(joined, "b:State=") {
			t.Errorf("%s 线：击飞的 State 应在最后一次落地 700ms 后清一次:\n%s", name, joined)
		}
	}
	if !f.s.playerControlledBy(f.b, "launch") {
		t.Fatal("State 清了受控还要在")
	}
}

// 击飞 → 击晕 → 保持期内又落一次击飞：受控标记的次序是头一次挂载体的次序（击飞在前、击晕在后）。
// 最后一次击飞的 State 到点要换回击晕的 hurt_stun_2，不能清空——原先对账走到同 State 的那一个
// 就返回，排在它后面的击晕被漏掉（身上还晕着，State 却清成空串）。
func TestControlLaunchStateLapseSeesControlListedAfterIt(t *testing.T) {
	f := newPvpFixture(t)
	withHitEffects(t, `  <Property ID="zs_normal_00" Kind="launch" Enabled="1" DurMS="8000"/>`)
	f.jianghu(f.a)
	f.strike()
	f.drain()
	// strike 收尾那一刻落的击飞：State 到点在 700ms 后。
	land := func(kind string) {
		t.Helper()
		f.pump(300 * time.Millisecond)
		f.drain()
		withHitEffects(t, fmt.Sprintf(`  <Property ID="zs_normal_00" Kind="%s" Enabled="1" DurMS="8000"/>`, kind))
		sink := f.s.sinkFor(f.a)
		f.s.applyHitControl(sink, playerVictim(f.b), f.s.controlAt(basicAttack, 1, hitBeat{1, 1}, f.a),
			playerHandle(f.a), f.a, f.a.roleState.Position, playerValue(f.a), hitBeat{1, 1}, false)
		sink.flush()
		pvpLines(f)
	}
	land("stun")   // +300ms：State 换成 hurt_stun_2
	land("launch") // +600ms：State 换回 hurt_spitout，保持期从这一刻起 700ms
	if !f.s.playerControlledBy(f.b, "stun") || !f.s.playerControlledBy(f.b, "launch") {
		t.Fatal("击晕与击飞的载体都要在")
	}
	// 第一次击飞的到点（+700ms）：保持期间又落过，不动。
	f.pump(100 * time.Millisecond)
	for name, line := range pvpLines(f) {
		if pvpStateFrames(line) != 0 {
			t.Errorf("%s 线：第一次的到点不该推 State:\n%s", name, strings.Join(line, " | "))
		}
	}
	// 第二次的到点（+1300ms）：换回击晕的，只推一次。
	f.pump(600 * time.Millisecond)
	for name, line := range pvpLines(f) {
		if joined := strings.Join(line, " | "); pvpStateFrames(line) != 1 || !strings.Contains(joined, "b:State=hurt_stun_2") {
			t.Errorf("%s 线：击飞的 State 到点应换回击晕的:\n%s", name, joined)
		}
	}
	if !f.s.playerControlledBy(f.b, "stun") || !f.s.playerControlledBy(f.b, "launch") {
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

// 正在出招的 NPC 被击倒：打断簇把 c56 让给击倒帧簇（不重发）——
// m169 → CurSkillID="" → m189 → c56 → m24 4 → 位置帧 → m205。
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
		"loc(npc,101.000,5.000,200.000,0.000) | m205(me,s:CS_wd_qfjf02,npc) | me:CurSkillID="
	if tail := from(got, "me:MaxHits=1"); tail != want {
		t.Fatalf("击倒打断出招的受击帧序不符:\n got: %s\nwant: %s", tail, want)
	}
	if f.monster.cast != nil || !npcFrozen(f.monster) {
		t.Fatalf("被击倒后应清空出招对象并停手: cast=%v frozen=%v", f.monster.cast, npcFrozen(f.monster))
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

// 击飞落在 AI 玩家身上（主人在 (100,5,200)、机器人 3 米外）：State 镜像挂得上、700ms 清
// 得掉；c56 / c79 / 位移记录主人只收一份（原先机器人出口再转一遍，双份）；到点的停止记录
// 到得了主人（原先发出去就没了）；受控期间导航不推进；载体到期不再推 State，之后机器人
// 照常跟上来。
func TestControlBotVictimLaunchReachesOwnerOnce(t *testing.T) {
	bf := newBotVictimFixture(t)
	land := "allprop(bot:State=hurt_spitout) | m24(bot,i:56) | m24(bot,i:79,me,s:hurt_f_1_l) | " +
		"alldest(bot,106.000,5.000,200.000,o=1.571,spd=8.0,m2=5.5,m3=9.8,f=0x1702)"
	if got := botControl(t, bf, "CS_wd_tjq02"); got != land {
		t.Fatalf("机器人被击飞：主人收到的帧不符:\n got: %s\nwant: %s", got, land)
	}
	// StateMS=700。
	if got := botPump(bf, 800*time.Millisecond); got != "allprop(bot:State=)" {
		t.Fatalf("击飞的 State 应在 700ms 经镜像复位:\n got: %s", got)
	}
	if !bf.s.playerControlledBy(bf.bot, "launch") {
		t.Fatal("State 清了受控还要在")
	}
	// 位移到点（1100ms）：停止记录到主人；机器人没有客户端替它演，位置直接落终点。
	settle := "alldest(bot,106.000,5.000,200.000,o=1.571,spd=0.0,m2=5.5,m3=9.8,f=0xa)"
	if got := botPump(bf, 400*time.Millisecond); got != settle {
		t.Fatalf("击飞到点的停止记录不符:\n got: %s\nwant: %s", got, settle)
	}
	if pos := bf.bot.roleState.Position; pos[0] < 105.99 || pos[0] > 106.01 {
		t.Fatalf("机器人被击飞到点应落在 106: %v", pos)
	}
	// 载体到期（1500ms）之前：离主人 6 米，跟随本该起步——受控中导航不推进，一帧不走。
	if got := botPump(bf, 200*time.Millisecond); got != "" {
		t.Fatalf("受控期间机器人不该走: %s", got)
	}
	// 到期（1500ms）：State 已清过，不重发；导航接着走——朝主人的行走记录。
	walk := "alldest(bot,100.000,5.000,200.000,o=4.712,spd=6.0,m2=0.0,m3=0.0,f=0xf01)"
	if got := botPump(bf, 200*time.Millisecond); got != walk {
		t.Fatalf("载体到期不该有帧，之后机器人接着跟上主人（一条朝主人的行走记录）:\n got: %s\nwant: %s", got, walk)
	}
	// 之后：走到主人身旁停下。
	if got := botPump(bf, 2*time.Second); !strings.Contains(got, "alldest(bot,103.600,5.000,200.000,o=4.712,spd=0.0") {
		t.Fatalf("跟上来之后应在主人身旁停下: %s", got)
	}
	if bf.s.playerControlled(bf.bot) != 0 {
		t.Fatal("到期后不该再受控")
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

// 主人出带击飞的普攻打中 AI 玩家：主人线路上的次序与官服同一个——受击帧在前，State 镜像与
// 击飞帧簇紧随（镜像帧排进帧汇，不抢在汇里的帧之前到）。
func TestControlBotVictimStateMirrorsInOrder(t *testing.T) {
	bf := newBotVictimFixture(t)
	withHitEffects(t, `  <Property ID="zs_normal_00" Kind="launch" Enabled="1" DurMS="3000"/>`)
	bf.pl.roleState.PKMode = 2
	pos := bf.pl.roleState.Position
	bf.bot.roleState.Position = [4]float64{pos[0] + 1, 5, pos[2], 0}
	bf.s.handleSkillCast(bf.pl, castMessage(basicAttack, float32(pos[0]), 5, float32(pos[2]), float32(math.Pi/2),
		pvpKey(bf.bot), float32(pos[0]+1), 5, float32(pos[2])))
	bf.take()
	got := botPump(bf, time.Second)
	hit := strings.Index(got, "m24(bot,i:17,")
	state, c56, c79 := strings.Index(got, "allprop(bot:State=hurt_spitout)"), strings.Index(got, "m24(bot,i:56)"),
		strings.Index(got, "m24(bot,i:79,me,s:hurt_f_1_l)")
	if !(hit >= 0 && hit < state && state < c56 && c56 < c79) {
		t.Fatalf("击中 AI 玩家：主人线路应是 受击帧 → State 镜像 → c56 → c79:\n%s", got)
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
		f.pump(2500 * time.Millisecond)
		if rooted := f.s.playerRooted(f.b); !rooted {
			t.Errorf("%s：窗口过了应封行走", c.name)
		}
	}
}

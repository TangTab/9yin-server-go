package fssoloworld

// npcpursuit_test.go NPC 追击规则（npcpursuit.go）：固定不动的怪不挪窝、主动怪追
// 警戒范围内的目标不按超时脱战、位移经 0x21 移动记录、追击速度单位。

import (
	"encoding/hex"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
)

// npcPursuitKey 夹具玩家的键。
func npcPursuitKey(f *combatFixture) uint64 { return persistKey(f.pl.Conn1, f.pl.Conn2) }

// npcPump 按 100 毫秒一小步推进 total 这么久，收全程下行帧。夹具的 pump 是把时钟一步
// 跳到头再跑到点的定时器——一次 pump 6 秒，其间到点的回调全在 6 秒后的时刻上跑，
// 追击的 2 秒超时会当场判满；追击 / 归位要按真实的时间线一小步一小步走。
func npcPump(f *combatFixture, total time.Duration) string {
	var out []string
	for ; total > 0; total -= 100 * time.Millisecond {
		out = append(out, f.pump(100*time.Millisecond)...)
	}
	return strings.Join(out, " | ")
}

// 官服「初始账号登陆-完整引导-女」的三条 NPC 记录（44 字节条目原样）：
//
//	#3441 打手追村民途中的移动记录：目的地 (152.9, 6.2, -103.2)、5.5 米/秒、rotate=+2π、flags=1
//	#4038 迟谷原地转身：目的地＝当前位置、速度 0、rotate=+8π、flags=1
//	#4007 迟谷站定：目的地＝当前位置、速度 0、标志 0
//
// 本实现的记录生成器按同样的取值重编，应逐字节还原。
func TestNpcPursuitRecordsMatchOfficialBytes(t *testing.T) {
	f32 := func(bits uint32) float64 { return float64(math.Float32frombits(bits)) }
	thug := &npcFighter{spawn: npcfeed.Spawn{ObjectID: 0x35000154, OwnerID: 0x10cd},
		pos: [4]float64{f32(0x4318ea81), f32(0x40c7561b), f32(0xc2ce635e), 0}}
	at := thug.pos
	at[3] = f32(0x40b077cd)
	move := "21 01 00 54 01 00 35 cd 10 00 00 81 ea 18 43 1b 56 c7 40 5e 63 ce c2 cd 77 b0 40 00 00 b0 40 db 0f c9 40 00 00 00 00 00 00 00 00 01 00 00 00"
	if got := hex.EncodeToString(npcMoveFrame(thug, at, 5.5)); got != strings.ReplaceAll(move, " ", "") {
		t.Fatalf("移动记录与官服 #3441 不符\n got %s\nwant %s", got, move)
	}

	boss := &npcFighter{spawn: npcfeed.Spawn{ObjectID: 0x35000179, OwnerID: 0x10ea},
		pos: [4]float64{f32(0x431b2189), f32(0x40b7fe57), f32(0xc2c9c083), 2.15}}
	// 目标放在官服那条记录的朝向上（离怪 5 米）：转身记录应原样重现。
	heading := f32(0x4071723d)
	target := [4]float64{boss.pos[0] + 5*math.Sin(heading), boss.pos[1], boss.pos[2] + 5*math.Cos(heading), 0}
	turn := "21 01 00 79 01 00 35 ea 10 00 00 89 21 1b 43 57 fe b7 40 83 c0 c9 c2 3d 72 71 40 00 00 00 00 db 0f c9 41 00 00 00 00 00 00 00 00 01 00 00 00"
	if got := hex.EncodeToString(npcFaceFrame(boss, target)); got != strings.ReplaceAll(turn, " ", "") {
		t.Fatalf("原地转身记录与官服 #4038 不符\n got %s\nwant %s", got, turn)
	}
	if again := npcFaceFrame(boss, target); again != nil {
		t.Fatalf("朝向没变不该重发转身记录: % x", again)
	}

	// 打手 #3396 开跑前的那条：1.17 → 5.50 最短转向是顺时针，rotate 取负。
	thug.pos = [4]float64{f32(0x432c8425), f32(0x40c7561b), f32(0xc2f65f83), 1.17}
	heading = f32(0x40afe3dc)
	target = [4]float64{thug.pos[0] + 5*math.Sin(heading), thug.pos[1], thug.pos[2] + 5*math.Cos(heading), 0}
	turnBack := "21 01 00 54 01 00 35 cd 10 00 00 25 84 2c 43 1b 56 c7 40 83 5f f6 c2 dc e3 af 40 00 00 00 00 db 0f c9 c1 00 00 00 00 00 00 00 00 01 00 00 00"
	if got := hex.EncodeToString(npcFaceFrame(thug, target)); got != strings.ReplaceAll(turnBack, " ", "") {
		t.Fatalf("顺时针的原地转身记录与官服 #3396 不符\n got %s\nwant %s", got, turnBack)
	}

	at = boss.pos
	at[3] = f32(0x40096873)
	stop := "21 01 00 79 01 00 35 ea 10 00 00 89 21 1b 43 57 fe b7 40 83 c0 c9 c2 73 68 09 40 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00"
	if got := hex.EncodeToString(npcStopFrame(boss, at)); got != strings.ReplaceAll(stop, " ", "") {
		t.Fatalf("停步记录与官服 #4007 不符\n got %s\nwant %s", got, stop)
	}
}

func TestNpcFixedAndHoldsTarget(t *testing.T) {
	f := newCombatFixture(t, 28, nil)
	if npcFixed(f.monster) {
		t.Fatal("模板没标 Fixed 的不是固定不动")
	}
	for _, value := range []string{"1", "2"} {
		monsterize(f, func(spawn *npcfeed.Spawn) { spawn.Template["Fixed"] = value })
		if !npcFixed(f.monster) {
			t.Fatalf("Fixed=%s 应判固定不动", value)
		}
	}
	for _, value := range []string{"", "0", "-1", "x"} {
		monsterize(f, func(spawn *npcfeed.Spawn) { spawn.Template["Fixed"] = value })
		if npcFixed(f.monster) {
			t.Fatalf("Fixed=%q 不该判固定不动", value)
		}
	}

	// 主动怪：目标离出生点不超过警戒范围才算「还在索敌条件里」；被动怪恒 false。
	monsterize(f, func(spawn *npcfeed.Spawn) { spawn.Aggressive, spawn.Wake = true, 40 })
	if !f.s.npcHoldsTarget(f.monster, [4]float64{100, 5, 200, 0}) {
		t.Fatal("28 米处的目标在 40 米警戒范围内")
	}
	if f.s.npcHoldsTarget(f.monster, [4]float64{87, 5, 200, 0}) {
		t.Fatal("41 米处的目标已出警戒范围")
	}
	// 量的是离出生点的距离（索敌条件本身），不是离怪当前所在的距离：怪被引到远处后，
	// 目标还在出生点的警戒范围内就算数。
	monsterize(f, func(spawn *npcfeed.Spawn) { spawn.Wake = 10 })
	f.monster.mu.Lock()
	f.monster.pos[0] = 70
	f.monster.mu.Unlock()
	if !f.s.npcHoldsTarget(f.monster, [4]float64{120, 5, 200, 0}) {
		t.Fatal("目标离出生点 8 米（警戒 10 米）应算数，哪怕离怪当前所在 50 米")
	}
	if !f.s.npcHoldsTarget(f.monster, [4]float64{118, 5, 200, 0}) {
		t.Fatal("正好在警戒范围上（10 米）也算数")
	}
	if f.s.npcHoldsTarget(f.monster, [4]float64{117.9, 5, 200, 0}) {
		t.Fatal("出了警戒范围（10.1 米）不算")
	}
	monsterize(f, func(spawn *npcfeed.Spawn) { spawn.Aggressive = false })
	if f.s.npcHoldsTarget(f.monster, [4]float64{100, 5, 200, 0}) {
		t.Fatal("被动怪没有索敌条件")
	}
}

// 战斗行 RunSpeed 是四分之一米单位：22 → 5.5 米/秒（官服打手线上的速度）。
func TestNpcRunSpeedUnit(t *testing.T) {
	speed := func(combat map[string]string) float64 {
		return npcRunSpeed(&npcFighter{spawn: npcfeed.Spawn{Combat: &npcfeed.CombatRow{ID: "t", Attrs: combat}}})
	}
	for _, c := range []struct {
		want   float64
		combat map[string]string
	}{
		{5.5, map[string]string{"RunSpeed": "22"}}, // 官服打手线上的速度
		{7.0, map[string]string{"RunSpeed": "28"}},
		{4.5, map[string]string{"RunSpeed": ""}},
		{4.5, map[string]string{"RunSpeed": "abc"}},
		{1.0, map[string]string{"RunSpeed": "2"}}, // 下限 1 米/秒
	} {
		if got := speed(c.combat); got != c.want {
			t.Errorf("RunSpeed=%v 速度 = %v，应为 %v", c.combat, got, c.want)
		}
	}
	if got := npcRunSpeed(&npcFighter{}); got != 4.5 {
		t.Errorf("没有战斗行 = %v，应为缺省 4.5", got)
	}
}

// 固定不动的怪（迟谷：Fixed=1、WakeupRange 40）：玩家在 28 米外被它发现后它不挪窝，
// 只在朝向变了时发一条原地转身记录；不追、不脱战（没有 State=run、没有 0x1F、没有
// LogicState=0）。玩家走到它身边它照常起手，起手前的 0x1F 位置仍是出生点。
func TestNpcFixedMonsterHoldsGround(t *testing.T) {
	f := newCombatFixture(t, 28, map[string]string{"RunSpeed": "22", "MaxLife": "9000"})
	monsterize(f, func(spawn *npcfeed.Spawn) {
		spawn.Aggressive, spawn.Wake, spawn.Template["Fixed"] = true, 40, "1"
	})
	t.Setenv("NINEYIN_NPC_AI", "on")
	f.s.npcAggroTick()
	if !f.monster.fights(npcPursuitKey(f)) {
		t.Fatal("玩家在警戒范围内，固定不动的怪也应发现他")
	}
	f.take()
	got := npcPump(f, 8*time.Second)
	turn := "alldest(npc,128.000,5.000,200.000,o=4.712,spd=0.0,m2=0.0,m3=0.0,f=0x1)"
	if strings.Count(got, "alldest(npc") != 1 || !strings.Contains(got, turn) {
		t.Fatalf("8 秒里应只有一条原地转身记录（玩家在 -X 方向，顺时针转）:\n%s", got)
	}
	for _, unwanted := range []string{"npc:State=run", "loc(npc", "npc:LogicState=0", "npc:CurSkillID"} {
		if strings.Contains(got, unwanted) {
			t.Fatalf("目标够不着时固定不动的怪不该发 %q:\n%s", unwanted, got)
		}
	}
	if pos := f.npcPos(); pos[0] != 128 || pos[2] != 200 {
		t.Fatalf("固定不动的怪不该挪窝: %v", pos)
	}
	if f.monster.logicState() != logicFighting {
		t.Fatal("目标还在警戒范围内，不该脱战")
	}

	// 玩家走到它身边（换了一侧）：先朝他转身，照常起手，位置仍是出生点。
	f.pl.roleState.Position = [4]float64{128, 5, 198, 0}
	got = npcPump(f, 700*time.Millisecond)
	cast := "alldest(npc,128.000,5.000,200.000,o=3.142,spd=0.0,m2=0.0,m3=0.0,f=0x1) | npc:CurSkillID=default_normal_skill" +
		" | npc:CurSkillTarget=me | loc(npc,128.000,5.000,200.000,3.142)"
	if !strings.Contains(got, cast) {
		t.Fatalf("玩家进身后应先转身再原地起手（0x1F 位置＝出生点、朝向＝转身后的朝向）:\n%s", got)
	}
	if pos := f.npcPos(); pos[0] != 128 || pos[2] != 200 {
		t.Fatalf("起手不该挪窝: %v", pos)
	}

	// 玩家走出警戒范围：够不着也不再是「还在索敌条件里」，按超时脱战。
	f.pl.roleState.Position = [4]float64{87, 5, 200, 0}
	got = npcPump(f, 3*time.Second)
	if !strings.Contains(got, "npc:LogicState=0") || f.monster.logicState() != logicNormal {
		t.Fatalf("目标出了警戒范围应脱战:\n%s", got)
	}
}

// 主动怪追 28 米外的目标：2 秒够不着也不脱战，一路追到贴身才起手。位移全部经 0x21
// 移动记录（目的地＝推进后的位置、速度 5.5、flags=1），追击途中没有 0x1F；到位先停步
// （State 清回），起手前才同步一次位置；旁人同样收得到。
func TestNpcActiveMonsterKeepsChasingFarTarget(t *testing.T) {
	f := newCombatFixture(t, 28, map[string]string{"RunSpeed": "22", "MaxLife": "9000"})
	monsterize(f, func(spawn *npcfeed.Spawn) {
		spawn.Aggressive, spawn.Wake, spawn.Template["Fixed"] = true, 40, "0"
	})
	t.Setenv("NINEYIN_NPC_AI", "on")
	_, seen := f.bystander(t)
	f.s.npcAggroTick()
	f.take()
	got := npcPump(f, 7*time.Second) // 5.6 秒到位起手，之后在等下一手（7.8 秒）的窗口里
	if f.monster.logicState() != logicFighting {
		t.Fatalf("2 秒够不着也该接着追（目标在警戒范围内）:\n%s", got)
	}
	for _, unwanted := range []string{"npc:LogicState=0", "npc_foundplayer"} {
		if strings.Contains(got, unwanted) {
			t.Fatalf("追击途中不该发 %q:\n%s", unwanted, got)
		}
	}
	first := "npc:State=run | alldest(npc,125.250,5.000,200.000,o=4.712,spd=5.5,m2=0.0,m3=0.0,f=0x1)"
	if !strings.Contains(got, first) {
		t.Fatalf("第一步应是 State=run 后跟一条移动记录（半秒 2.75 米）:\n%s", got)
	}
	if strings.Count(got, "npc:State=run") != 1 {
		t.Fatalf("追击途中 State=run 只该发一次:\n%s", got)
	}
	if strings.Count(got, "npc:State= |") != 1 {
		t.Fatalf("到位停步的 State 清回只该发一次（等下一手时不重复）:\n%s", got)
	}
	moves := strings.Count(got, "spd=5.5,m2=0.0,m3=0.0,f=0x1)")
	if moves != 10 {
		t.Fatalf("28 米追到 2 米是 10 步 10 条移动记录，实得 %d:\n%s", moves, got)
	}
	if strings.Count(got, "loc(npc") != 1 || !strings.Contains(got, "npc:State= | npc:CurSkillID=default_normal_skill") {
		t.Fatalf("到位先停步，起手前同步一次位置（0x1F）:\n%s", got)
	}
	if last, cast := strings.LastIndex(got, "spd=5.5"), strings.Index(got, "npc:CurSkillID="); cast < last {
		t.Fatalf("起手之后不该再有移动记录:\n%s", got)
	}
	if pos := f.npcPos(); math.Abs(pos[0]-100) > npcAttackRange || pos[2] != 200 {
		t.Fatalf("应追到玩家身边: %v", pos)
	}
	by := strings.Join(combatText(f.s, f.pl, f.monster, *seen), " | ")
	if !strings.Contains(by, "npc:State=run") || !strings.Contains(by, "spd=5.5,m2=0.0,m3=0.0,f=0x1)") {
		t.Fatalf("同场景看得见它的旁人也该收到追击的状态与移动记录:\n%s", by)
	}
}

// 被动怪（被打才还手）没有索敌条件：照旧按「久未交手且拉开」脱战；归位的位移同样
// 经 0x21 移动记录，到家发姿态帧＋停步记录。
func TestNpcPassiveMonsterGivesUpAndWalksHome(t *testing.T) {
	f := newCombatFixture(t, 28, map[string]string{"RunSpeed": "22", "MaxLife": "9000"})
	t.Setenv("NINEYIN_NPC_AI", "on")
	f.s.npcWake(f.monster, npcPursuitKey(f))
	f.take()
	got := npcPump(f, 6*time.Second)
	if f.monster.logicState() != logicNormal || strings.Count(got, "npc:LogicState=0") != 1 {
		t.Fatalf("被动怪 2 秒够不着应脱战一次:\n%s", got)
	}
	// 0.6 / 1.1 / 1.6 秒各追一步（到 119.75），2.1 秒那一步超时脱战；归位 3 步回到 128。
	if strings.Count(got, "spd=5.5,m2=0.0,m3=0.0,f=0x1)") != 6 {
		t.Fatalf("追 3 步、归位 3 步，应各是一条移动记录:\n%s", got)
	}
	if !strings.Contains(got, "npc:LogicState=0 | alldest(npc,122.500,5.000,200.000,o=1.571,spd=5.5,m2=0.0,m3=0.0,f=0x1)") {
		t.Fatalf("脱战后归位第一步应朝出生点:\n%s", got)
	}
	home := "npc:State=stand | alldest(npc,128.000,5.000,200.000,o=0.000,spd=0.0,m2=0.0,m3=0.0,f=0x0)"
	if calm, back := strings.Index(got, "npc:LogicState=0"), strings.Index(got, home); calm < 0 || back < calm {
		t.Fatalf("脱战之后回到家应发姿态帧＋停步记录:\n%s", got)
	}
	if strings.Contains(got, "loc(npc") {
		t.Fatalf("归位途中不该有 0x1F:\n%s", got)
	}
	if pos := f.npcPos(); pos[0] != 128 || pos[2] != 200 {
		t.Fatalf("应回到出生点: %v", pos)
	}
}

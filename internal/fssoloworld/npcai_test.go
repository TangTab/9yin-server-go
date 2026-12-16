package fssoloworld

import (
	"strings"
	"testing"
	"time"
)

// npcFight 让怪盯上玩家、排一次决策，收下其后 5 秒的全部帧文本。行为树 / 旧链各跑
// 一遍（NINEYIN_NPC_TREE）；mid＝怪起手 / 追步之后插的动作（决策被重入就发生在这之后）。
// 泵按 100ms 一步：战斗泵一泵只跑一代定时器，自续的追击 / 命中要下一泵才可见。
func npcFight(t *testing.T, tree string, dx float64, mid func(f *combatFixture)) (*combatFixture, string) {
	t.Helper()
	f := newCombatFixture(t, dx, nil)
	t.Setenv("NINEYIN_NPC_AI", "on")
	t.Setenv("NINEYIN_NPC_TREE", tree)
	f.engaged()
	f.s.npcReact(f.monster)
	got := f.pump(npcReactDelay) // 反应延迟到点：贴身的起手、隔远的追一步
	if dx <= npcAttackRange && f.monster.cast == nil {
		t.Fatalf("前提：反应延迟后贴身的怪该起手: logic=%d", f.monster.logic)
	}
	if mid != nil {
		mid(f)
	}
	for range 50 {
		got = append(got, f.pump(100*time.Millisecond)...)
	}
	return f, strings.Join(got, " | ")
}

// TestNpcTreeMatchesChain 行为树与 12-16 的 if 链逐帧一致：贴身的（还手 → 命中 → 收招 →
// 下一个起手周期再决策）和隔着十米的（追击到贴身再起手）。
func TestNpcTreeMatchesChain(t *testing.T) {
	for _, dx := range []float64{1, 10} {
		_, on := npcFight(t, "on", dx, nil)
		_, off := npcFight(t, "off", dx, nil)
		if on != off {
			t.Fatalf("离怪 %.0f 米：行为树与旧链的帧不一致\n 树: %s\n旧链: %s", dx, on, off)
		}
		if dx > npcAttackRange && !strings.Contains(on, "npc:State=run") {
			t.Fatalf("前提：十米外该追击\n%s", on)
		}
	}
}

// TestNpcTreeMatchesChainStates 整场走不到的三个状态，摆好了各拍一次（决策被重入时才会
// 碰上）：目标没了、追出拴绳、贴身但起手间隔未到且还在走。树与旧链的帧、战斗态一致。
func TestNpcTreeMatchesChainStates(t *testing.T) {
	cases := []struct {
		name  string
		dx    float64
		setUp func(f *combatFixture)
		want  string
	}{
		{"目标没了", 1, func(f *combatFixture) {
			f.monster.target = 1 << 60 // 玩家总表里查不到的键
		}, "npc:LogicState=0"},
		{"追出拴绳", 10, func(f *combatFixture) {
			f.monster.spawn.Chase = 5
			f.monster.pos[0] = float64(f.monster.spawn.X) - 6 // 离出生点 6 米（超出 5 米的追击范围），目标离出生点更远
		}, "npc:LogicState=0"},
		{"间隔未到且还在走", 1, func(f *combatFixture) {
			f.monster.moving = true
			f.monster.nextCast = combatNow().Add(time.Second)
		}, "npc:State="},
	}
	for _, c := range cases {
		think := func(tree string) (string, int) {
			f := newCombatFixture(t, c.dx, nil)
			t.Setenv("NINEYIN_NPC_AI", "on")
			t.Setenv("NINEYIN_NPC_TREE", tree)
			f.engaged()
			c.setUp(f)
			f.s.npcThink(f.monster)
			return strings.Join(combatText(f.s, f.pl, f.monster, f.take()), " | "), f.monster.logic
		}
		on, onLogic := think("on")
		off, offLogic := think("off")
		if on != off || onLogic != offLogic {
			t.Fatalf("%s：行为树与旧链不一致\n 树: logic=%d %s\n旧链: logic=%d %s", c.name, onLogic, on, offLogic, off)
		}
		if !strings.Contains(on, c.want) {
			t.Fatalf("%s：前提没立住，帧里该有 %q\n%s", c.name, c.want, on)
		}
	}
}

// TestNpcTreeCastingSurvivesRethink 出招中被重入决策（buff 持续伤害走 npcWake → npcReact）、
// 目标还有效：行为树这一拍什么都不做——不脱战、不出第二招、不发帧，这一招照打
// （行为树设计书 Q3）；目标跑远了也不追。旧链按 target gone 脱战、这一招作废（12-16 之前）。
func TestNpcTreeCastingSurvivesRethink(t *testing.T) {
	const hit = "m24(me,i:17"
	rethink := func(f *combatFixture) {
		seq, pos := f.monster.castSeq, f.monster.pos
		f.s.npcThink(f.monster)
		if f.monster.castSeq != seq || f.monster.pos != pos || len(f.take()) != 0 {
			t.Fatalf("出招中被重入决策，这一拍不该做事: 出招序 %d→%d 位 %v→%v", seq, f.monster.castSeq, pos, f.monster.pos)
		}
	}
	if f, got := npcFight(t, "on", 1, rethink); f.monster.logic != logicFighting || !strings.Contains(got, hit) {
		t.Fatalf("出招中被重入决策，这一招该照打完: logic=%d\n%s", f.monster.logic, got)
	}
	npcFight(t, "on", 1, func(f *combatFixture) {
		f.pl.roleState.Position = [4]float64{110, 5, 200, 0} // 目标跑到十米外
		rethink(f)
		if f.monster.logic != logicFighting || f.monster.cast == nil {
			t.Fatalf("出招中目标跑远：该接着出完这一招，不追也不脱战: logic=%d cast=%v", f.monster.logic, f.monster.cast)
		}
	})
	if f, got := npcFight(t, "off", 1, func(f *combatFixture) { f.s.npcThink(f.monster) }); f.monster.logic == logicFighting || strings.Contains(got, hit) {
		t.Fatalf("旧链：出招中被重入决策应按 target gone 脱战、这一招作废: logic=%d\n%s", f.monster.logic, got)
	}
}

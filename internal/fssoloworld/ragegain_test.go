package fssoloworld

// ragegain_test.go 怒气增长四条（用户 2026-12-13 裁决，进度 §173）：
//
//	被打  没格挡被揍一下 +1；格挡状态被揍 +2
//	打人  对方格挡 0；对方没格挡 +2
//
// 打怪、打人两条命中链都按这四条验（combatnpc.go npcResolveHit、combathit.go hitNPC、
// pvp.go hitPlayer）。战意（FP）不在这四条里，各处照旧；这里顺带钉住它没跟着动。
// 规则的边界也钉：没打中（闪避）谁也不得怒；一拍打中几个目标按目标各算一份。

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

// propFrames 一条线路里某人自己的单属性帧取值，按发出的次序。别人眼里的对端镜像
// （0x2D 的 allprop）不算。
func propFrames(name, prop string, line []string) []int {
	prefix := name + ":" + prop + "="
	var out []int
	for _, part := range line {
		if !strings.HasPrefix(part, prefix) {
			continue
		}
		if n, err := strconv.Atoi(strings.TrimPrefix(part, prefix)); err == nil {
			out = append(out, n)
		}
	}
	return out
}

func sameInts(got, want []int) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range want {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// setRage 直接改会话怒气 / 战意（测试布景），返回怒气上限；镜像基线跟着重记，免得
// 布景本身被当成一次变化推给对端。
func setRage(s *Server, pl *Player, sp, fp int) (maxSP int) {
	st := &pl.combat
	st.mu.Lock()
	s.ensureLiveLocked(st, pl)
	st.live.sp, st.live.fp = min(sp, st.live.maxSP), min(fp, st.live.maxSP)
	st.live.peerSeen = vitalsBaseline(nil, s.vitalsProps(pl, st))
	maxSP = st.live.maxSP
	st.mu.Unlock()
	return maxSP
}

func rageOf(pl *Player) (sp, fp, maxSP int) {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.live.sp, st.live.fp, st.live.maxSP
}

// pumpSteps 按 100 毫秒一小步推进并收帧（一步跳到头时链式排进去的事件要再泵才到点）。
func pumpSteps(f *combatFixture, total time.Duration) []string {
	var out []string
	for d := 100 * time.Millisecond; d <= total; d += 100 * time.Millisecond {
		out = append(out, f.pump(100*time.Millisecond)...)
	}
	return out
}

// npcStrikes 让怪连着打两下：怪被叫起来后 npcReactDelay 起手、default_normal_skill
// 一秒落一击，下一手隔 npcAttackPeriod。返回两击各自窗口里的帧。
func npcStrikes(t *testing.T, f *combatFixture) (first, second []string) {
	t.Helper()
	t.Setenv("NINEYIN_NPC_AI", "on")
	f.s.npcWake(f.monster, persistKey(f.pl.Conn1, f.pl.Conn2))
	f.pump(npcReactDelay) // 起手
	return pumpSteps(f, time.Second), pumpSteps(f, npcAttackPeriod+time.Second)
}

// inOrder parts 按次序出现在 line 里（每个恰一次）。
func inOrder(t *testing.T, line string, got []string, parts ...string) {
	t.Helper()
	joined := strings.Join(got, " | ")
	last := -1
	for _, part := range parts {
		if at := strings.Index(joined, part); at < 0 {
			t.Errorf("%s 缺 %q：%s", line, part, joined)
			return
		} else if at <= last {
			t.Errorf("%s 里 %q 排错位：%s", line, part, joined)
			return
		} else {
			last = at
		}
	}
}

// ---- 打人 ----

// TestRageGainLandedHit 打人、对方没格挡：每击 +2。进攻方与正当防卫同值；战意照旧
// （打怪 FP+2、进攻方 FP+3、正当防卫不得战意）。
func TestRageGainLandedHit(t *testing.T) {
	t.Run("打怪", func(t *testing.T) {
		f := newCombatFixture(t, 1, nil)
		f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f.target(), 101, 5, 200))
		f.take()
		first := f.pump(467 * time.Millisecond)
		last := f.pump(533 * time.Millisecond) // 末拍与收招
		if got := propFrames("me", "SP", first); !sameInts(got, []int{2}) {
			t.Fatalf("首击的怒气帧 = %v, want [2]：%s", got, strings.Join(first, " | "))
		}
		if got := propFrames("me", "SP", last); !sameInts(got, []int{4}) {
			t.Fatalf("末击的怒气帧 = %v, want [4]（首击 +2、末击 +2）：%s", got, strings.Join(last, " | "))
		}
		if got := propFrames("me", "FP", last); !sameInts(got, []int{4}) {
			t.Fatalf("打怪的战意照旧成对 +2：%v", got)
		}
		if sp, fp, _ := rageOf(f.pl); sp != 4 || fp != 4 {
			t.Fatalf("内存怒 %d 战意 %d，都该是 4", sp, fp)
		}
	})
	t.Run("进攻方", func(t *testing.T) {
		f := newPvpFixture(t)
		f.jianghu(f.a)
		a, b, c := f.strike()
		if got := propFrames("a", "SP", a); !sameInts(got, []int{2, 4}) {
			t.Fatalf("进攻方命中两击的怒气帧 = %v, want [2 4]：%s", got, strings.Join(a, " | "))
		}
		if got := propFrames("a", "FP", a); !sameInts(got, []int{3, 6}) {
			t.Fatalf("进攻方的战意照旧 +3：%v", got)
		}
		inOrder(t, "a", a, "a:FP=3", "a:SP=2", "a:FP=6", "a:SP=4")
		// 对端眼里进攻方的怒也变了（0x2D 带上 SP）。
		pvpHas(t, "b", b, "allprop(a:SP=2,FP=3,LastObject=b)", "allprop(a:SP=4,FP=6)")
		pvpHas(t, "c", c, "allprop(a:SP=2,FP=3,LastObject=b)", "allprop(a:SP=4,FP=6)")
		if sp, _, _ := rageOf(f.a); sp != 4 {
			t.Fatalf("进攻方内存怒气 = %d, want 4", sp)
		}
	})
	t.Run("正当防卫", func(t *testing.T) {
		f := newPvpFixture(t)
		f.jianghu(f.a)
		f.strike()              // a 先动手；b（和平模式）还手算正当防卫
		setRage(f.s, f.b, 0, 0) // 从 0 起（a 那一招已让 b 挨了两下）
		if got := f.cast(f.b, basicAttack, f.a); !strings.Contains(strings.Join(got, " | "), "b:CurSkillID="+basicAttack) {
			t.Fatalf("正当防卫应受理：%s", strings.Join(got, " | "))
		}
		f.drain()
		f.pump(time.Second)
		b := f.take(f.b)
		if got := propFrames("b", "SP", b); !sameInts(got, []int{2, 4}) {
			t.Fatalf("正当防卫命中两击的怒气帧 = %v, want [2 4]：%s", got, strings.Join(b, " | "))
		}
		if got := propFrames("b", "FP", b); len(got) != 0 {
			t.Fatalf("正当防卫照旧不得战意：%v", got)
		}
		if sp, _, _ := rageOf(f.b); sp != 4 {
			t.Fatalf("防卫方内存怒气 = %d, want 4", sp)
		}
	})
}

// TestRageGainAttackerParried 打人、对方格挡：0。打人的一方不得怒（战意也照旧不得），
// 连击照记。
func TestRageGainAttackerParried(t *testing.T) {
	f := newPvpFixture(t)
	f.jianghu(f.a)
	f.b.parryMu.Lock()
	f.b.parrying = true
	f.b.parryMu.Unlock()
	a, b, _ := f.strike()
	for _, prop := range []string{"SP", "FP"} {
		if got := propFrames("a", prop, a); len(got) != 0 {
			t.Fatalf("对方格挡，打人的一方不该得%s：%v（%s）", prop, got, strings.Join(a, " | "))
		}
	}
	pvpHas(t, "a", a, "m24(a,i:10,i:2)") // 连击照记
	if sp, fp, _ := rageOf(f.a); sp != 0 || fp != 0 {
		t.Fatalf("对方格挡，打人的一方怒 %d 战意 %d，都该是 0", sp, fp)
	}
	if got := propFrames("b", "SP", b); !sameInts(got, []int{2, 4}) {
		t.Fatalf("格挡被打的一方两击的怒气帧 = %v, want [2 4]：%s", got, strings.Join(b, " | "))
	}
}

// TestRageGainAreaHit 范围技一拍打中几个目标：按目标各算一份——每个被打的玩家给攻方
// 一对（战意 +3、怒 +2）并自己 +1，每个怪给攻方一对（各 +2）；玩家目标排在怪的前面
// （官服 3011.322 的 m205 次序：玩家在前、怪在后）。
func TestRageGainAreaHit(t *testing.T) {
	f := newPvpFixture(t)
	f.jianghu(f.a)
	f.c.roleState.Position = [4]float64{103, 5, 200, 0} // 拉进范围技射程
	spawnCombatMonster(f.s, f.scene, 0x0E000101, 101.5, 5, 200, "400")
	f.castArea(f.a)
	f.drain()
	f.pump(2 * time.Second)
	a, b, c := f.take(f.a), f.take(f.b), f.take(f.c)
	if got := propFrames("a", "SP", a); !sameInts(got, []int{2, 4, 6}) {
		t.Fatalf("范围技打中两个玩家、一只怪，攻方怒气帧 = %v, want [2 4 6]：%s", got, strings.Join(a, " | "))
	}
	if got := propFrames("a", "FP", a); !sameInts(got, []int{3, 6, 8}) {
		t.Fatalf("战意照旧：玩家目标各 +3、怪 +2：%v：%s", got, strings.Join(a, " | "))
	}
	inOrder(t, "a", a, "a:FP=3", "a:SP=2", "a:FP=6", "a:SP=4", "a:FP=8", "a:SP=6", "m205(a,s:"+areaSkill+",b,c,npc)")
	if got := propFrames("b", "SP", b); !sameInts(got, []int{1}) {
		t.Fatalf("被打的玩家 b 怒气帧 = %v, want [1]：%s", got, strings.Join(b, " | "))
	}
	if got := propFrames("c", "SP", c); !sameInts(got, []int{1}) {
		t.Fatalf("被打的玩家 c 怒气帧 = %v, want [1]：%s", got, strings.Join(c, " | "))
	}
	if sp, _, _ := rageOf(f.a); sp != 6 {
		t.Fatalf("攻方内存怒气 = %d, want 6", sp)
	}
}

// ---- 没打中 ----

// forceDodge 让判定恒为闪避（夹具的随机数宿主；用例结束还原）。
func forceDodge(t *testing.T) {
	t.Helper()
	prev := combatRoll
	combatRoll = func() float64 { return 0 }
	t.Cleanup(func() { combatRoll = prev })
}

// TestRageGainDodge 没打中不算「揍」：闪避的一击谁也不得怒（官服 3011.322：B 闪掉 A 的
// 范围技，A 只有 FP+2）。按着格挡但这一下被闪开，不算格挡被揍。
func TestRageGainDodge(t *testing.T) {
	t.Run("打怪被闪", func(t *testing.T) {
		f := newCombatFixture(t, 1, map[string]string{"Dodge": "1000"})
		forceDodge(t)
		f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f.target(), 101, 5, 200))
		f.take()
		got := append(f.pump(2*time.Second), f.pump(time.Second)...)
		joined := strings.Join(got, " | ")
		if !strings.Contains(joined, "m24(npc,i:7,") {
			t.Fatalf("应判闪避：%s", joined)
		}
		if sp := propFrames("me", "SP", got); len(sp) != 0 {
			t.Fatalf("被闪掉的攻击不得怒：%v：%s", sp, joined)
		}
		if sp, _, _ := rageOf(f.pl); sp != 0 {
			t.Fatalf("内存怒气 = %d, want 0", sp)
		}
	})
	for _, tc := range []struct {
		name     string
		parrying bool
	}{{"没格挡", false}, {"按着格挡", true}} {
		t.Run("被怪打·闪开·"+tc.name, func(t *testing.T) {
			f := newCombatFixture(t, 1, nil)
			// 闪避率＝10%＋15%×(闪避−命中)/(闪避+1)：夹具角色身法为 0，闪避率被怪的命中压到
			// 0，随机数拨到 0 也闪不开。面板 Dodge＝Dex，且面板首次用到才缓存——先设身法。
			f.pl.roleState.Dex = 10000
			setRage(f.s, f.pl, 0, 0) // 先建生存态，再设格挡值
			setParryLive(f.pl, logicFighting, 72)
			setParrying(f.pl, tc.parrying)
			forceDodge(t)
			first, second := npcStrikes(t, f)
			got := append(first, second...)
			joined := strings.Join(got, " | ")
			if !strings.Contains(joined, "m24(me,i:7,") {
				t.Fatalf("应判闪避：%s", joined)
			}
			if strings.Contains(joined, "m24(me,i:8,") {
				t.Fatalf("闪开的一击不该判招架：%s", joined)
			}
			if sp := propFrames("me", "SP", got); len(sp) != 0 {
				t.Fatalf("被闪开的一击不得怒：%v：%s", sp, joined)
			}
			if sp, _, _ := rageOf(f.pl); sp != 0 {
				t.Fatalf("内存怒气 = %d, want 0", sp)
			}
		})
	}
	t.Run("打玩家被闪", func(t *testing.T) {
		f := newPvpFixture(t)
		f.jianghu(f.a)
		forceDodge(t)
		a, b, _ := f.strike()
		if got := propFrames("a", "SP", a); len(got) != 0 {
			t.Fatalf("被闪掉的攻击不得怒：%v：%s", got, strings.Join(a, " | "))
		}
		if got := propFrames("a", "FP", a); !sameInts(got, []int{2, 4}) {
			t.Fatalf("闪避时攻方的战意照旧 +2：%v", got)
		}
		if got := propFrames("b", "SP", b); len(got) != 0 {
			t.Fatalf("闪开的人不得怒：%v：%s", got, strings.Join(b, " | "))
		}
	})
}

// ---- 被打 ----

// TestRageGainTakenUnparried 被打、没格挡：每击 +1（被怪打、被玩家打同值）。
func TestRageGainTakenUnparried(t *testing.T) {
	t.Run("被怪打", func(t *testing.T) {
		f := newCombatFixture(t, 1, nil)
		first, second := npcStrikes(t, f)
		if got := propFrames("me", "SP", first); !sameInts(got, []int{1}) {
			t.Fatalf("没格挡被怪揍第一下的怒气帧 = %v, want [1]：%s", got, strings.Join(first, " | "))
		}
		if got := propFrames("me", "SP", second); !sameInts(got, []int{2}) {
			t.Fatalf("没格挡被怪揍第二下的怒气帧 = %v, want [2]：%s", got, strings.Join(second, " | "))
		}
		if sp, _, _ := rageOf(f.pl); sp != 2 {
			t.Fatalf("内存怒气 = %d, want 2", sp)
		}
	})
	t.Run("被玩家打", func(t *testing.T) {
		f := newPvpFixture(t)
		f.jianghu(f.a)
		_, b, _ := f.strike()
		if got := propFrames("b", "SP", b); !sameInts(got, []int{1, 2}) {
			t.Fatalf("没格挡被玩家揍两下的怒气帧 = %v, want [1 2]：%s", got, strings.Join(b, " | "))
		}
		if sp, _, _ := rageOf(f.b); sp != 2 {
			t.Fatalf("内存怒气 = %d, want 2", sp)
		}
	})
}

// TestRageGainTakenParried 被打、格挡状态：每击 +2（被怪打、被玩家打同值）；战意照旧
// +2、招架耐力照旧 −5。格挡状态下的非闪避击一律判招架（引擎 settle），所以「格挡状态
// 被揍」与「招架成功」是同一件事。
func TestRageGainTakenParried(t *testing.T) {
	t.Run("被怪打", func(t *testing.T) {
		f := newCombatFixture(t, 1, nil)
		setRage(f.s, f.pl, 0, 0) // 先建生存态（上限、血量），再设格挡值
		setParryLive(f.pl, logicFighting, 72)
		setParrying(f.pl, true)
		first, second := npcStrikes(t, f)
		if got := propFrames("me", "SP", first); !sameInts(got, []int{2}) {
			t.Fatalf("格挡被怪揍第一下的怒气帧 = %v, want [2]：%s", got, strings.Join(first, " | "))
		}
		if got := propFrames("me", "SP", second); !sameInts(got, []int{4}) {
			t.Fatalf("格挡被怪揍第二下的怒气帧 = %v, want [4]：%s", got, strings.Join(second, " | "))
		}
		if got := propFrames("me", "FP", first); !sameInts(got, []int{2}) {
			t.Fatalf("招架的战意照旧 +2：%v", got)
		}
		// 入序照官服 225.883：判定帧 → 关系行 → 怒 → 招架耐力 → 战意 → 血 → m24 17。
		inOrder(t, "me", first, "m24(me,i:8,", "me:rec114", "me:SP=2", "me:ParryRatio=", "me:ParryValue=",
			"me:FP=2", "me:HP=", "m24(me,i:17,")
		if sp, fp, _ := rageOf(f.pl); sp != 4 || fp != 4 {
			t.Fatalf("内存怒 %d 战意 %d，都该是 4", sp, fp)
		}
	})
	t.Run("被玩家打", func(t *testing.T) {
		f := newPvpFixture(t)
		f.jianghu(f.a)
		f.b.parryMu.Lock()
		f.b.parrying = true
		f.b.parryMu.Unlock()
		_, b, _ := f.strike()
		if got := propFrames("b", "SP", b); !sameInts(got, []int{2, 4}) {
			t.Fatalf("格挡被玩家揍两下的怒气帧 = %v, want [2 4]：%s", got, strings.Join(b, " | "))
		}
		if got := propFrames("b", "FP", b); !sameInts(got, []int{2, 4}) {
			t.Fatalf("招架的战意照旧 +2：%v", got)
		}
		if sp, _, _ := rageOf(f.b); sp != 4 {
			t.Fatalf("内存怒气 = %d, want 4", sp)
		}
	})
}

// nearCap 把怒气设到差 1 点到顶、战意设满（战意已满不再出帧，免得混进断言），返回怒气
// 上限。
func nearCap(s *Server, pl *Player) int {
	maxSP := setRage(s, pl, 0, 0)
	setRage(s, pl, maxSP-1, maxSP)
	return maxSP
}

// TestRageGainAtCap 到顶：差一点时只补到上限（+2 也只补 1），已满不发帧（官服受击帧簇
// 里没有原值重发）。四条规则各自的到顶都验；战意同理。
func TestRageGainAtCap(t *testing.T) {
	t.Run("格挡被怪打", func(t *testing.T) {
		f := newCombatFixture(t, 1, nil)
		maxSP := nearCap(f.s, f.pl)
		if maxSP < 3 {
			t.Fatalf("夹具的怒气上限 %d 太小，验不了到顶", maxSP)
		}
		setParryLive(f.pl, logicFighting, 72)
		setParrying(f.pl, true)
		first, second := npcStrikes(t, f)
		if got := propFrames("me", "SP", first); !sameInts(got, []int{maxSP}) {
			t.Fatalf("差 1 点到顶、格挡被揍 +2 应只补到上限：怒气帧 = %v, want [%d]：%s", got, maxSP, strings.Join(first, " | "))
		}
		if got := propFrames("me", "SP", second); len(got) != 0 {
			t.Fatalf("已满不该再发怒气帧：%v", got)
		}
		if got := propFrames("me", "FP", append(append([]string{}, first...), second...)); len(got) != 0 {
			t.Fatalf("战意已满不该发帧：%v", got)
		}
		if sp, _, _ := rageOf(f.pl); sp != maxSP {
			t.Fatalf("内存怒气 = %d, want %d", sp, maxSP)
		}
	})
	t.Run("被怪打", func(t *testing.T) {
		f := newCombatFixture(t, 1, nil)
		maxSP := nearCap(f.s, f.pl)
		first, second := npcStrikes(t, f)
		if got := propFrames("me", "SP", first); !sameInts(got, []int{maxSP}) {
			t.Fatalf("差 1 点到顶、被打 +1 恰到上限：怒气帧 = %v, want [%d]：%s", got, maxSP, strings.Join(first, " | "))
		}
		if got := propFrames("me", "SP", second); len(got) != 0 {
			t.Fatalf("已满不该再发怒气帧：%v", got)
		}
		if sp, _, _ := rageOf(f.pl); sp != maxSP {
			t.Fatalf("内存怒气 = %d, want %d", sp, maxSP)
		}
	})
	t.Run("打怪", func(t *testing.T) {
		f := newCombatFixture(t, 1, nil)
		maxSP := nearCap(f.s, f.pl)
		f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f.target(), 101, 5, 200))
		f.take()
		first := f.pump(467 * time.Millisecond) // 首击
		// 两拍的帧合起来看：首击把差的那 1 点补到上限，末击已满、不发。
		got := append(first, f.pump(533*time.Millisecond)...)
		if sp := propFrames("me", "SP", got); !sameInts(sp, []int{maxSP}) {
			t.Fatalf("差 1 点到顶、命中 +2 应只补到上限，第二击不再发：怒气帧 = %v, want [%d]：%s", sp, maxSP, strings.Join(got, " | "))
		}
		if fp := propFrames("me", "FP", got); len(fp) != 0 {
			t.Fatalf("战意已满不该发帧：%v", fp)
		}
		if sp, _, _ := rageOf(f.pl); sp != maxSP {
			t.Fatalf("内存怒气 = %d, want %d", sp, maxSP)
		}
	})
	t.Run("打人", func(t *testing.T) {
		f := newPvpFixture(t)
		f.jianghu(f.a)
		aMax, bMax := nearCap(f.s, f.a), nearCap(f.s, f.b)
		a, b, _ := f.strike()
		if got := propFrames("a", "SP", a); !sameInts(got, []int{aMax}) {
			t.Fatalf("攻方差 1 点到顶、命中 +2 应只补到上限，第二击不再发：怒气帧 = %v, want [%d]：%s", got, aMax, strings.Join(a, " | "))
		}
		if got := propFrames("a", "FP", a); len(got) != 0 {
			t.Fatalf("攻方战意已满不该发帧：%v", got)
		}
		if got := propFrames("b", "SP", b); !sameInts(got, []int{bMax}) {
			t.Fatalf("受击方差 1 点到顶、被打 +1 恰到上限：怒气帧 = %v, want [%d]：%s", got, bMax, strings.Join(b, " | "))
		}
		if sp, fp, _ := rageOf(f.a); sp != aMax || fp != aMax {
			t.Fatalf("攻方内存怒 %d 战意 %d，都该是 %d", sp, fp, aMax)
		}
		if sp, _, _ := rageOf(f.b); sp != bMax {
			t.Fatalf("受击方内存怒气 = %d, want %d", sp, bMax)
		}
	})
	t.Run("格挡被玩家打", func(t *testing.T) {
		f := newPvpFixture(t)
		f.jianghu(f.a)
		bMax := nearCap(f.s, f.b)
		f.b.parryMu.Lock()
		f.b.parrying = true
		f.b.parryMu.Unlock()
		_, b, _ := f.strike()
		if got := propFrames("b", "SP", b); !sameInts(got, []int{bMax}) {
			t.Fatalf("差 1 点到顶、格挡被揍 +2 应只补到上限，第二击不再发：怒气帧 = %v, want [%d]：%s", got, bMax, strings.Join(b, " | "))
		}
		if got := propFrames("b", "FP", b); len(got) != 0 {
			t.Fatalf("战意已满不该发帧：%v", got)
		}
		if sp, _, _ := rageOf(f.b); sp != bMax {
			t.Fatalf("内存怒气 = %d, want %d", sp, bMax)
		}
	})
}

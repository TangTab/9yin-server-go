package fssoloworld

// skillnolimit_test.go 静态包 NoLimit=1 的技能（施法中不锁行动：太极剑舞、
// 暗器普攻这类可移动技）的 CurSkillCanNoLimit 方言——官服挑战包：受理簇
// CurSkillID → CurSkillTarget → CurSkillCanNoLimit=1（hw_normal_fd 125.627；不带
// 目标的 tjj07 441.580 紧跟 CurSkillID），冷却行与 m20 在后；末击收招
// CurSkillID="" → CurSkillCanNoLimit=0（449.235）。
//
// 夹具 = skilldata 三层微型产物原样拷成数据根：hw_normal_fb 静态行 627 带
// NoLimit="1"，CS_jh_cqgf04（4404）不带。收招定时器不排（收尾由用例直接
// 驱动），命中走服务端手动时钟（不拨不触发）。

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	noLimitSkill  = "hw_normal_fb" // 静态行 627：NoLimit="1"，要目标
	limitedSkill  = "CS_jh_cqgf04" // 静态行 4404：不带 NoLimit，自身范围
	canNoLimitOn  = "CurSkillCanNoLimit=1"
	canNoLimitOff = "CurSkillCanNoLimit=0"
)

// writeNoLimitSkillTree 把 skilldata 的微型产物拷成数据根（ini/Skill）。
func writeNoLimitSkillTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	src := filepath.Join("..", "skilldata", "testdata", "Skill")
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		dst := filepath.Join(root, "ini", "Skill", rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		return os.WriteFile(dst, data, 0o644)
	})
	if err != nil {
		t.Fatalf("拷技能夹具: %v", err)
	}
	return root
}

// noLimitFixture 在线玩家 + 可拨会话时钟 + 下行帧捕获。
type noLimitFixture struct {
	s      *Server
	pl     *Player
	frames [][]byte
	origin time.Time // 时间偏移基准
	clock  time.Time // 会话时钟
}

func newNoLimitFixture(t *testing.T) *noLimitFixture {
	t.Helper()
	t.Setenv("NINEYIN_DATA_ROOT", writeNoLimitSkillTree(t))
	cardResetSkillCatalog() // 技能目录是进程级缓存：换数据根要重装
	t.Cleanup(cardResetSkillCatalog)
	s := newNpcTestServer(t)
	pl := s.players.AddPlayer(7, 0, "")
	pl.State, pl.haveRoleState = PlOnline, true
	pl.roleState.MP = 55
	f := &noLimitFixture{s: s, pl: pl}
	f.origin, f.clock = time.Unix(1_700_000_000, 0), time.Unix(1_700_000_000, 0)
	prevOut, prevNow, prevAfter := clientSendObserver, combatNow, combatAfterFunc
	// 观察器是包级的：只收本夹具玩家的帧。
	clientSendObserver = func(got *Player, frame []byte) {
		if got == pl {
			f.frames = append(f.frames, frame)
		}
	}
	combatNow = func() time.Time { return f.clock }
	combatAfterFunc = func(time.Duration, func()) *time.Timer { return nil } // 收招由用例直接驱动
	t.Cleanup(func() {
		clientSendObserver, combatNow, combatAfterFunc = prevOut, prevNow, prevAfter
		pl.combat.mu.Lock()
		pl.combat.castSeq++ // 作废遗留的命中定时器
		pl.combat.mu.Unlock()
	})
	return f
}

// cast m211 施放并取走受理下行；target 为空＝不带目标的短式。
func (f *noLimitFixture) cast(t *testing.T, skill string, target *uint64) []string {
	t.Helper()
	f.s.handleSkillCast(f.pl, castMessage(skill, 100, 5, 200, 1, target, 101, 5, 200))
	return f.take(t)
}

// take 取走已捕获的下行帧并转成帧序描述。
func (f *noLimitFixture) take(t *testing.T) []string {
	t.Helper()
	frames := f.frames
	f.frames = nil
	return describeFrames(t, frames, f.origin)
}

// finish 手动触发收招定时器（finishCast）并取走下行。
func (f *noLimitFixture) finish(t *testing.T) []string {
	t.Helper()
	st := &f.pl.combat
	st.mu.Lock()
	seq, locked := st.castSeq, st.locked
	st.mu.Unlock()
	f.s.finishCast(f.pl, seq, locked)
	return f.take(t)
}

// marked 会话是否记着「本次施放带了 CurSkillCanNoLimit=1」。
func (f *noLimitFixture) marked() bool {
	st := &f.pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.canNoLimit
}

// advance 拨会话时钟（跨过冷却）。
func (f *noLimitFixture) advance(d time.Duration) { f.clock = f.clock.Add(d) }

// trailIndex 帧序里首个等于 want 的下标（没有 = -1）。
func trailIndex(trail []string, want string) int {
	for i, got := range trail {
		if got == want {
			return i
		}
	}
	return -1
}

// trailHasPrefix 帧序里是否有以 prefix 开头的项（按属性名找，值不参与）。
func trailHasPrefix(trail []string, prefix string) bool {
	for _, got := range trail {
		if strings.HasPrefix(got, prefix) {
			return true
		}
	}
	return false
}

// 静态包 NoLimit=1：受理簇 CurSkillID → CurSkillTarget → CurSkillCanNoLimit=1，
// 冷却行与 m20 都在标记之后；不带 NoLimit 的技能受理簇没有这一帧。
func TestNoLimitSkillAcceptancePushesCanNoLimit(t *testing.T) {
	f := newNoLimitFixture(t)
	target := testTarget
	trail := f.cast(t, noLimitSkill, &target)
	at := trailIndex(trail, "CurSkillID="+noLimitSkill)
	want := []string{"CurSkillID=" + noLimitSkill, "CurSkillTarget=" + testTargetText, canNoLimitOn}
	if at < 0 || at+2 >= len(trail) || strings.Join(trail[at:at+3], " | ") != strings.Join(want, " | ") {
		t.Fatalf("受理簇应为 %s: %s", strings.Join(want, " → "), strings.Join(trail, " | "))
	}
	if !trailHasPrefix(trail[at+3:], "m20(") {
		t.Errorf("m20 应在标记之后: %s", strings.Join(trail, " | "))
	}
	if !f.marked() {
		t.Error("受理后会话应记下 CurSkillCanNoLimit=1")
	}

	// 对照：不带 NoLimit 的自身范围技，受理簇没有这一帧。
	f.finish(t)
	f.advance(10 * time.Second)
	plain := f.cast(t, limitedSkill, nil)
	if trailIndex(plain, "CurSkillID="+limitedSkill) < 0 {
		t.Fatalf("对照技能应被受理: %s", strings.Join(plain, " | "))
	}
	if trailHasPrefix(plain, "CurSkillCanNoLimit=") || f.marked() {
		t.Errorf("不带 NoLimit 的技能不应发 %s: %s", canNoLimitOn, strings.Join(plain, " | "))
	}
}

// 收尾复位：定时器收招、末击收束、被打断三条路径都在 CurSkillID="" 之后紧跟
// CurSkillCanNoLimit=0（官服 tjj07 末击 449.235 的序），且只发一次；对照技能
// 的收招没有这一帧。
func TestNoLimitSkillResetsCanNoLimit(t *testing.T) {
	f := newNoLimitFixture(t)
	target := testTarget
	assertReset := func(step string, trail []string) {
		t.Helper()
		if len(trail) < 2 || trail[0] != "CurSkillID=" || trail[1] != canNoLimitOff {
			t.Errorf("%s：应为 CurSkillID= → %s: %s", step, canNoLimitOff, strings.Join(trail, " | "))
		}
		if f.marked() {
			t.Errorf("%s：标记应复位", step)
		}
	}

	// 定时器收招（finishCast）。
	f.cast(t, noLimitSkill, &target)
	assertReset("定时器收招", f.finish(t))

	// 对照：不带 NoLimit 的技能收招没有这一帧。
	f.advance(10 * time.Second)
	f.cast(t, limitedSkill, nil)
	if trail := f.finish(t); trailHasPrefix(trail, "CurSkillCanNoLimit=") {
		t.Errorf("对照技能收招不应发 %s: %s", canNoLimitOff, strings.Join(trail, " | "))
	}

	// 末击收束（castEndFrames）：其后的收招定时器不再补发。
	f.advance(10 * time.Second)
	f.cast(t, noLimitSkill, &target)
	st := &f.pl.combat
	st.mu.Lock()
	seq := st.castSeq
	st.mu.Unlock()
	def, ok := f.s.skillDefinition(f.pl, noLimitSkill)
	if !ok {
		t.Fatal("技能定义缺席")
	}
	sink := f.s.sinkFor(f.pl)
	f.s.castEndFrames(f.pl, def, sink, false)
	sink.flush()
	assertReset("末击收束", f.take(t))
	f.s.finishCast(f.pl, seq, false)
	if trail := f.take(t); trailIndex(trail, "CurSkillID=") >= 0 || trailHasPrefix(trail, "CurSkillCanNoLimit=") {
		t.Errorf("末击已收束过的收招不应再发: %s", strings.Join(trail, " | "))
	}

	// 被打断（breakFlow）：无施放可打断时不发帧。
	f.advance(10 * time.Second)
	f.cast(t, noLimitSkill, &target)
	f.s.breakFlow(playerHandle(f.pl))
	assertReset("被打断", f.take(t))
	f.s.breakFlow(playerHandle(f.pl))
	if trail := f.take(t); len(trail) != 0 {
		t.Errorf("无施放可打断时不应发帧: %s", strings.Join(trail, " | "))
	}
}

// 空放/被闪不收束（用户 2026-12-15 裁决「空放也锁」）＋被打断即刻解锁：
// NoLimit 拍上无有效命中不清 CurSkillID（空击收束只对非 NoLimit——官服 tjj07
// 七拍全被闪招没断）；非 NoLimit 招照旧一击空掉就收束（官服 220.371 / 226.276 /
// B 线 3153.199）。受控/倒地/脚本打断三路共用的 cancelCastLocked 把
// CurSkillCanNoLimit 复位（被控停下技能要解锁，用户 2026-12-15）。
func TestNoLimitWhiffKeepsCastAndInterruptUnlocks(t *testing.T) {
	f := newNoLimitFixture(t)
	target := testTarget
	f.cast(t, noLimitSkill, &target)
	st := &f.pl.combat
	def, ok := f.s.skillDefinition(f.pl, noLimitSkill)
	if !ok {
		t.Fatal("技能定义缺席")
	}
	whiff := hitPlan{times: []time.Duration{600 * time.Millisecond, 1200 * time.Millisecond}, action: noLimitSkill, hurt: 2} // 第一拍非末拍：空击分支（末击收束是另一条路）
	st.mu.Lock()
	seq := st.castSeq
	st.mu.Unlock()
	f.s.resolveSkillHit(f.pl, def, skillCast{}, whiff, 1, seq)
	if trail := f.take(t); strings.Join(trail, " | ") != "CurTargetCount=0" {
		t.Fatalf("NoLimit 空拍只应发首拍 CurTargetCount（不发零目标 m205、不收束）: %s", strings.Join(trail, " | "))
	}
	if !f.marked() {
		t.Fatal("NoLimit 招空击不该收束：canNoLimit 应仍在（空放也锁）")
	}
	st.mu.Lock()
	cur := st.curSkill
	st.mu.Unlock()
	if cur != noLimitSkill {
		t.Fatalf("NoLimit 招空击不该清 CurSkillID: %q", cur)
	}

	// 对照：非 NoLimit 招一击空掉即收束（官服空放方言没改坏）。
	f.finish(t)
	f.advance(10 * time.Second)
	f.cast(t, limitedSkill, nil)
	limitedDef, ok := f.s.skillDefinition(f.pl, limitedSkill)
	if !ok {
		t.Fatal("对照技能定义缺席")
	}
	st.mu.Lock()
	seq = st.castSeq
	st.mu.Unlock()
	f.s.resolveSkillHit(f.pl, limitedDef, skillCast{}, hitPlan{times: []time.Duration{600 * time.Millisecond, 1200 * time.Millisecond}, action: limitedSkill, hurt: 2}, 1, seq)
	if trail := f.take(t); trailIndex(trail, "CurSkillID=") < 0 {
		t.Fatalf("非 NoLimit 招空击应收束: %s", strings.Join(trail, " | "))
	}

	// 被控打断（cancelCastLocked 是受控/倒地/脚本三路共用的清法）：
	// 在途的 NoLimit 施放即刻解锁——CurSkillID="" → CurSkillCanNoLimit=0。
	f.advance(10 * time.Second)
	f.cast(t, noLimitSkill, &target)
	st.mu.Lock()
	frames, active, _ := f.s.cancelCastLocked(f.pl, st, true)
	st.mu.Unlock()
	if !active {
		t.Fatal("在途施放应能被打断")
	}
	f.frames = frames
	trail := f.take(t)
	if trailIndex(trail, "CurSkillID=") < 0 || trailIndex(trail, canNoLimitOff) < 0 {
		t.Fatalf("打断应清 CurSkillID 并复位 CurSkillCanNoLimit: %s", strings.Join(trail, " | "))
	}
	if f.marked() {
		t.Fatal("打断后 canNoLimit 应即刻复位（被控解锁）")
	}
}

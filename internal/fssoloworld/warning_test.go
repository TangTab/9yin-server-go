package fssoloworld

// 拔刀 / 收刀（警戒态）测试：m292 翻转与单属性帧应答、常态出招簇尾拔刀、被拒
// 的出招与已在警戒 / 战斗态的出招不拔（官服帧形见 warning.go 文件头）。

import (
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

// logicOf 生存态的逻辑态，以及脱战计时是否还挂着（fightAt 未清）。
func logicOf(pl *Player) (int, bool) {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.live.logic, !st.live.fightAt.IsZero()
}

func warningMsg(values ...entergen.CustomInboundValue) entergen.CustomInbound {
	return customMsg(clientCustomChangeWarning, values...)
}

// Z 拔刀 → 收刀：各回一帧单属性 0x10 LogicState，服务端逻辑态同步；没进过
// 战斗会话的新号同样受理（生存态就地建起），不挂脱战计时。
func TestChangeWarningTogglesDrawnState(t *testing.T) {
	f := newSkillFixture(t)
	f.s.dispatchCustom(f.pl, warningMsg())
	f.assertFrames(t, f.take(), "LogicState=2")
	if logic, timing := logicOf(f.pl); logic != logicWarning || timing {
		t.Fatalf("拔刀后应落警戒态且不排脱战计时: logic=%d timing=%t", logic, timing)
	}
	f.s.dispatchCustom(f.pl, warningMsg())
	f.assertFrames(t, f.take(), "LogicState=0")
	if logic, _ := logicOf(f.pl); logic != logicNormal {
		t.Fatalf("收刀后应回常态: logic=%d", logic)
	}
}

// 别的逻辑态不受理：战斗(1)/打坐(102)/演武(108) 零帧、不改状态；带多余参数的
// 畸形消息同样零帧。
func TestChangeWarningIgnoredOutsideNormalAndWarning(t *testing.T) {
	f := newSkillFixture(t)
	for _, logic := range []int{logicFighting, logicSitcross, logicFaculty} {
		setFightPose(f.s, f.pl, logic)
		f.s.dispatchCustom(f.pl, warningMsg())
		f.assertFrames(t, f.take(), "")
		if got, _ := logicOf(f.pl); got != logic {
			t.Fatalf("逻辑态 %d 下 m292 不应改状态: %d", logic, got)
		}
	}
	setFightPose(f.s, f.pl, logicNormal)
	f.s.dispatchCustom(f.pl, warningMsg(customInt(1)))
	f.assertFrames(t, f.take(), "")
	if got, _ := logicOf(f.pl); got != logicNormal {
		t.Fatalf("畸形 m292 不应改状态: %d", got)
	}
}

// 脱战落到的警戒态里收刀（Z）：照翻回常态；脱战计时已清，不会再有定时帧把
// 它顶回别的状态；再按 Z 又是警戒态。
func TestChangeWarningSheatheAfterFight(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "4"})
	f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f.target(), 101, 5, 200))
	f.take()
	f.pump(467 * time.Millisecond)
	f.pump(533 * time.Millisecond) // 击杀
	f.pump(3 * time.Second)        // 击杀 3s → 警戒态
	if logic, timing := logicOf(f.pl); logic != logicWarning || timing {
		t.Fatalf("击杀 3s 后应落警戒态且脱战计时已清: logic=%d timing=%t", logic, timing)
	}
	f.s.dispatchCustom(f.pl, warningMsg())
	f.assertFrames(t, f.take(), "LogicState=0")
	if logic, timing := logicOf(f.pl); logic != logicNormal || timing {
		t.Fatalf("收刀后应回常态: logic=%d timing=%t", logic, timing)
	}
	if got := f.pump(10 * time.Second); strings.Contains(strings.Join(got, " | "), "me:LogicState=") {
		t.Fatalf("收刀后不应再有逻辑态帧: %v", got)
	}
	f.s.dispatchCustom(f.pl, warningMsg())
	f.assertFrames(t, f.take(), "LogicState=2")
}

// Z 拔刀后出招：客户端已在警戒态，受理簇不再带拔刀帧；战斗态出招同样不带。
func TestCastWhileWarningOrFightingHasNoDrawFrame(t *testing.T) {
	f := newSkillFixture(t)
	f.s.dispatchCustom(f.pl, warningMsg())
	f.take()
	f.s.handleSkillCast(f.pl, castMessage(areaSkill, 100, 5, 200, 1, nil, 0, 0, 0))
	got := strings.Join(describeFrames(t, f.take(), f.origin), " | ")
	if strings.Contains(got, "LogicState=") || !strings.Contains(got, "m20(") {
		t.Fatalf("拔刀后出招不应再带拔刀帧: %s", got)
	}
	if logic, _ := logicOf(f.pl); logic != logicWarning {
		t.Fatalf("警戒态出招后仍是警戒态: logic=%d", logic)
	}

	f = newSkillFixture(t)
	setFightPose(f.s, f.pl, logicFighting)
	f.s.handleSkillCast(f.pl, castMessage(areaSkill, 100, 5, 200, 1, nil, 0, 0, 0))
	got = strings.Join(describeFrames(t, f.take(), f.origin), " | ")
	if strings.Contains(got, "LogicState=") || !strings.Contains(got, "m20(") {
		t.Fatalf("战斗态出招不应带拔刀帧: %s", got)
	}
	if logic, _ := logicOf(f.pl); logic != logicFighting {
		t.Fatalf("战斗态出招后仍是战斗态: logic=%d", logic)
	}
}

// 被拒的出招不拔刀：常态下需目标的技能没选靶 → 只回 9030，逻辑态仍是常态。
func TestRejectedCastKeepsNormalState(t *testing.T) {
	f := newSkillFixture(t)
	f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1, nil, 0, 0, 0))
	f.assertFrames(t, f.take(), "m707(i:9030)")
	if logic, _ := logicOf(f.pl); logic != logicNormal {
		t.Fatalf("被拒的出招不应拔刀: logic=%d", logic)
	}
}

// m270 锁定技常态受理：受理即交手——三件套紧随 m284、首击只刷新关系行，进的是
// 战斗态，簇尾不补拔刀帧。官服没有常态起手锁定技的样本，按「首次交手」同理
// （官服技能包 157.793 是警戒态下起手，簇内同形）。
func TestLockItemSkillFromNormalEngages(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "9000"})
	f.giveSP(59)
	st := &f.pl.combat
	st.mu.Lock()
	st.selected = *f.target()
	st.mu.Unlock()
	f.s.handleItemSkillCast(f.pl, itemCastMessage("skill_musejuben_8"))
	got := stripRows(wantText(combatText(f.s, f.pl, f.monster, f.take())))
	if !strings.Contains(got, "m284() | "+f.engage()+" | me:SP=34 | ") {
		t.Fatalf("常态锁定技受理簇的三件套应紧随 m284:\n%s", got)
	}
	if strings.Contains(got, "LogicState=2") || strings.Contains(got, "npc_foundplayer") {
		t.Fatalf("锁定技受理簇不应带拔刀帧或 m24 37:\n%s", got)
	}
	if logic, timing := logicOf(f.pl); logic != logicFighting || !timing {
		t.Fatalf("受理后应落战斗态并排脱战计时: logic=%d timing=%t", logic, timing)
	}
	hp := f.hp()
	got = wantText(f.pump(1634 * time.Millisecond))
	want := wantText([]string{"view41.1:CurTargetCount=1", "me:FP=2", "me:SP=36", "me:rec114[0.1]=T",
		f.hit17("skill_musejuben_8", "SkillLock", hp-f.hp()), "me:MaxHits=1", "m205(me,s:skill_musejuben_8,npc)",
		npcHurtFrame("npc", 9000, 8650, 350, 0)})
	if got != want {
		t.Fatalf("首击应只刷新关系行、不重发交手帧:\n got: %s\nwant: %s", got, want)
	}
}

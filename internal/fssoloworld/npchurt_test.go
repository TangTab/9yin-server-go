package fssoloworld

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/script"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

// npchurt_test.go 怪物掉血帧（combatcore.go npcHurtAllProps）、新手副本暗器固定伤害
// （guidedart.go）、不在绑定表里的 NPC 上的步骤确认窗（npctask.go npcTaskStepWindow）。

// npcHurtEntry 掉血帧里一个对象的那一段（"npc:HPRatio=65,HitHPRatio=82"）。maxHP＝血上限、hp＝这一击
// 之后的血、dealt＝这一击实际掉血、bruise＝这一击之前的淤血线（0＝满血没建过）；算法同
// noteHurtLocked / hpRatioOf（淤血线带半点按浮点算比值再截断），这里是独立的算式。
func npcHurtEntry(label string, maxHP, hp, dealt int, bruise float64) string {
	if bruise <= 0 {
		bruise = float64(hp + dealt)
	}
	bruise = max(bruise-float64(dealt)/2, float64(hp))
	return fmt.Sprintf("%s:HPRatio=%d,HitHPRatio=%d", label, hp*100/maxHP, int(bruise*100/float64(maxHP)))
}

// npcHurtFrame 单个对象的掉血帧文本（"allprop(npc:HPRatio=65,HitHPRatio=82)"）。
func npcHurtFrame(label string, maxHP, hp, dealt int, bruise float64) string {
	return "allprop(" + npcHurtEntry(label, maxHP, hp, dealt, bruise) + ")"
}

// allprops 一批帧里的 0x2D 多对象属性帧（按序）。
func allprops(frames []string) []string {
	var out []string
	for _, text := range frames {
		if strings.HasPrefix(text, "allprop(") {
			out = append(out, text)
		}
	}
	return out
}

// hurtFixture 技能脚本按技能对象的 TestDamage 属性给伤害（只有外功一系）：每一击的伤害由用例
// 指定，用来逐击对官服的 HPRatio / HitHPRatio。
type hurtFixture struct {
	*combatFixture
	def  skilldata.Definition
	cast skillCast
	aux  *auxObject
}

func newHurtFixture(t *testing.T, maxLife string) *hurtFixture {
	t.Helper()
	luaFixture(t, map[string]string{
		"define.lua": "TYPE_PLAYER = 2\nTYPE_HELPER = 16\n",
		"skill/test_hurt.lua": `require("define")
function skill_before_hit(self, skill)
	if nx_type(self) ~= TYPE_PLAYER or nx_type(skill) ~= TYPE_HELPER then return 0 end
	return 1
end
function get_damage(self, skill, target)
	return nx_query_property(skill, "TestDamage"), 0, 0, 0, 0
end
`,
	})
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": maxLife})
	def, ok := f.s.skillDefinition(f.pl, basicAttack)
	if !ok {
		t.Fatal("普攻定义缺席")
	}
	def.LuaScript = `skill\test_hurt.lua`
	aux := &auxObject{kind: script.HelperSkill, config: def.ID, script: def.LuaScript, def: def,
		owner: playerHandle(f.pl), props: map[string]script.Value{}, records: map[string][][]script.Value{}}
	st := &f.pl.combat
	st.mu.Lock()
	st.skillObj = f.s.registerAux(aux).ID
	st.selected = uint64(f.monster.spawn.ObjectID) | uint64(f.monster.spawn.OwnerID)<<32
	st.mu.Unlock()
	return &hurtFixture{combatFixture: f, def: def, aux: aux,
		cast: skillCast{skill: def.ID, x: 100, y: 5, z: 200, orient: 1.571, targetID: f.monster.spawn.ObjectID,
			targetOwner: f.monster.spawn.OwnerID, hasTarget: true}}
}

// hit 打一击（伤害 dmg；不闪避不暴击），返回这一击的下行帧。
func (h *hurtFixture) hit(t *testing.T, dmg int) []string {
	t.Helper()
	h.aux.mu.Lock()
	h.aux.props["TestDamage"] = script.Int(int64(dmg))
	h.aux.mu.Unlock()
	st := &h.pl.combat
	st.mu.Lock()
	st.curSkill, st.castSeq = h.def.ID, st.castSeq+1
	seq := st.castSeq
	st.mu.Unlock()
	h.s.resolveSkillHit(h.pl, h.def, h.cast, hitPlan{times: []time.Duration{0}, hurt: 1}, 1, seq)
	return combatText(h.s, h.pl, h.monster, h.take())
}

// 怪物每挨一下都推掉血帧：官服完整引导-女 #6216–#6316，1343 第三只护院（46 血）挨
// 16 / 8 / 8 / 8 / 6，每次 m205 之后 0x2D [HPRatio, HitHPRatio]＝65/82、47/73、30/65、
// 13/56，末击是死亡帧（没有掉血帧）。淤血线每击下移实际掉血的一半、不低于当前血。
func TestNpcHurtFramesFollowOfficialGuardSequence(t *testing.T) {
	h := newHurtFixture(t, "46")
	for n, c := range []struct {
		dmg        int
		hp, bruise int
	}{{16, 65, 82}, {8, 47, 73}, {8, 30, 65}, {8, 13, 56}} {
		got := strings.Join(h.hit(t, c.dmg), " | ")
		want := "m205(me,s:zs_normal_00,npc) | allprop(npc:HPRatio=" + fmt.Sprint(c.hp) + ",HitHPRatio=" + fmt.Sprint(c.bruise) + ")"
		if !strings.Contains(got, want) {
			t.Fatalf("第 %d 击（%d 点）应在 m205 之后紧跟掉血帧 %s:\n got: %s", n+1, c.dmg, want, got)
		}
		props := allprops(strings.Split(got, " | "))
		if len(props) != 1 || !strings.Contains(props[0], "npc:HPRatio="+fmt.Sprint(c.hp)+",") {
			t.Fatalf("第 %d 击只发一帧掉血: %v", n+1, props)
		}
	}
	if hp := h.hp(); hp != 6 {
		t.Fatalf("四击后应剩 6 血: %d", hp)
	}
	// 末击 6：死亡帧。
	got := strings.Join(h.hit(t, 6), " | ")
	if !strings.Contains(got, "m205(me,s:zs_normal_00,npc) | allprop(npc:HPRatio=0,HitHPRatio=0,Dead=1,LastObject=o:0/0)") {
		t.Fatalf("末击致死应在 m205 之后发死亡帧:\n got: %s", got)
	}
	for _, p := range allprops(strings.Split(got, " | ")) {
		if !strings.Contains(p, "Dead=1") {
			t.Fatalf("致死的一击不发掉血帧: %v", allprops(strings.Split(got, " | ")))
		}
	}
	if hp := h.hp(); hp != 0 || !h.monster.isDead() {
		t.Fatalf("末击后应死亡: HP=%d dead=%t", hp, h.monster.isDead())
	}
}

// 比值没变不重发：1000 血挨 1 点，血 999 → 99、淤血线 999.5 → 99；再挨 1 点两样都还是 99。
func TestNpcHurtFrameNotResentWhenRatiosUnchanged(t *testing.T) {
	h := newHurtFixture(t, "1000")
	if got := allprops(h.hit(t, 1)); len(got) != 1 || got[0] != "allprop(npc:HPRatio=99,HitHPRatio=99)" {
		t.Fatalf("首击的掉血帧: %v", got)
	}
	if got := allprops(h.hit(t, 1)); len(got) != 0 {
		t.Fatalf("比值没变不重发: %v", got)
	}
	// 再挨 6 点：血 992 → 99 不变，淤血线 998.5 − 3 = 995.5 → 99 也不变。
	if got := allprops(h.hit(t, 6)); len(got) != 0 {
		t.Fatalf("比值还是没变，仍不重发: %v", got)
	}
	// 再挨 6 点：血 986 → 98，淤血线 992.5 → 99。
	if got := allprops(h.hit(t, 6)); len(got) != 1 || got[0] != "allprop(npc:HPRatio=98,HitHPRatio=99)" {
		t.Fatalf("血量比值变了要重发: %v", got)
	}
}

// NPC 走回出生点回满血：发过掉血帧的要把血条补满（HPRatio / HitHPRatio = 100）；之后重新掉血
// 照常发。没掉过血的发不发都一样——不发。重生（重新物化）后比值缓存清掉。
func TestNpcHurtFrameRefillsWhenNpcHealsAtHome(t *testing.T) {
	h := newHurtFixture(t, "100")
	if got := allprops(h.hit(t, 40)); len(got) != 1 || got[0] != "allprop(npc:HPRatio=60,HitHPRatio=80)" {
		t.Fatalf("首击的掉血帧: %v", got)
	}
	h.s.npcCalm(h.monster, "test")
	h.s.npcReturn(h.monster) // 夹具怪没挪过窝：一步到家、回满血
	got := combatText(h.s, h.pl, h.monster, h.take())
	joined := strings.Join(got, " | ")
	if !strings.Contains(joined, "allprop(npc:HPRatio=100,HitHPRatio=100)") || h.hp() != 100 {
		t.Fatalf("归位回满血应发血条补满帧:\n got: %s\n HP=%d", joined, h.hp())
	}
	if !strings.Contains(joined, "npc:LogicState=0") || strings.Index(joined, "npc:LogicState=0") > strings.Index(joined, "allprop(") {
		t.Fatalf("次序：先脱战（LogicState=0）后补满血: %s", joined)
	}
	// 重新掉血照常发（缓存已清）。
	if got := allprops(h.hit(t, 10)); len(got) != 1 || got[0] != "allprop(npc:HPRatio=90,HitHPRatio=95)" {
		t.Fatalf("回满后再掉血: %v", got)
	}

	// 没掉过血的归位：不发。
	fresh := newHurtFixture(t, "100")
	fresh.s.npcReturn(fresh.monster)
	if got := allprops(combatText(fresh.s, fresh.pl, fresh.monster, fresh.take())); len(got) != 0 {
		t.Fatalf("没掉过血的归位不该发: %v", got)
	}

	// 重生：清淤血线与比值缓存。
	h.hit(t, 100)
	if !h.monster.isDead() {
		t.Fatal("没打死")
	}
	h.s.npcRespawn(h.monster, 0)
	h.monster.mu.Lock()
	bruise, hpShown, hitShown := h.monster.bruise, h.monster.hpShown, h.monster.hitShown
	h.monster.mu.Unlock()
	if h.monster.isDead() || h.hp() != 100 || bruise != 0 || hpShown != -1 || hitShown != -1 {
		t.Fatalf("重生后应满血、淤血线与比值缓存清掉: dead=%t hp=%d bruise=%v shown=%d/%d",
			h.monster.isDead(), h.hp(), bruise, hpShown, hitShown)
	}
}

// 淤血线带半点：单数伤害的一半是 .5，按浮点算比值再截断（46 血挨 7：淤血线 42.5 → 92.39 → 92；
// 先把线截成整数 42 再算会低一格成 91）。比值是 0 的那一帧也要发得出去（缓存初值 -1，不与 0 混）。
func TestNpcHurtFrameBruiseHalfPointAndZeroRatio(t *testing.T) {
	h := newHurtFixture(t, "46")
	if got := allprops(h.hit(t, 7)); len(got) != 1 || got[0] != "allprop(npc:HPRatio=84,HitHPRatio=92)" {
		t.Fatalf("挨 7 点后: %v", got)
	}
	// 1000 血一击掉 995：剩 5 → 0，淤血线 1000 − 497.5 = 502.5 → 50——首击、比值 0，照发。
	h = newHurtFixture(t, "1000")
	if got := allprops(h.hit(t, 995)); len(got) != 1 || got[0] != "allprop(npc:HPRatio=0,HitHPRatio=50)" {
		t.Fatalf("比值 0 的首击: %v", got)
	}
	// 两样都是 0 的首击也要发得出去（缓存初值得是 -1，不能是 0）：只剩 5 血的怪挨 3 点，
	// 血 2 → 0，淤血线 5 − 1.5 = 3.5 → 0。
	h = newHurtFixture(t, "1000")
	h.monster.mu.Lock()
	h.monster.hp = 5
	h.monster.mu.Unlock()
	if got := allprops(h.hit(t, 3)); len(got) != 1 || got[0] != "allprop(npc:HPRatio=0,HitHPRatio=0)" {
		t.Fatalf("两样比值都是 0 的首击: %v", got)
	}
}

// 同一个 NPC 只有一条淤血线：对打引擎（npcduel.go）自己记的那条比这条高就接上去。
func TestNpcHurtFrameContinuesDuelBruise(t *testing.T) {
	h := newHurtFixture(t, "9000")
	h.monster.mu.Lock()
	h.monster.hp = 8000                     // 已经被对打引擎打到 8000
	h.monster.duel = &npcDuel{bruise: 8500} // 对打引擎记下的淤血线
	h.monster.mu.Unlock()
	// 玩家再打 2 点：血 7998 → 88，淤血线 8500 − 1 = 8499 → 94（不接那条线的话是 7999 → 88）。
	if got := allprops(h.hit(t, 2)); len(got) != 1 || got[0] != "allprop(npc:HPRatio=88,HitHPRatio=94)" {
		t.Fatalf("淤血线应接着对打引擎的那条走: %v", got)
	}
}

// 回血也把血条带回去（combatdamage.go 脚本 / buff 的治疗）：掉过血的怪回血后发新的比值，
// 满血为止；没掉过血的怪被治疗不发。走回出生点回满血看的是「回满之前血少没少」——
// 被对打引擎打掉血的怪（它的掉血帧不走比值缓存）一样补满。
// （夹具的帧捕获是全局的：中途再建夹具会把捕获接管过去，新夹具一律放在用例末尾。）
func TestNpcHurtFrameFollowsHeal(t *testing.T) {
	h := newHurtFixture(t, "100")
	h.hit(t, 40) // 60 / 80
	heal := func(f *hurtFixture, dmg int) []string {
		f.s.applyDamage(playerHandle(f.pl), npcHandle(f.monster), script.HitResult{Damage: float64(-dmg)},
			damageSource{class: "Buffer", byBuff: true})
		return allprops(combatText(f.s, f.pl, f.monster, f.take()))
	}
	if got := heal(h, 20); len(got) != 1 || got[0] != "allprop(npc:HPRatio=80,HitHPRatio=80)" {
		t.Fatalf("回 20 血后应发新比值: %v", got)
	}
	if got := heal(h, 30); len(got) != 1 || got[0] != "allprop(npc:HPRatio=100,HitHPRatio=100)" {
		t.Fatalf("回满后应发 100/100: %v", got)
	}
	if got := heal(h, 10); len(got) != 0 || h.hp() != 100 {
		t.Fatalf("已经满血再治疗不重发: %v HP=%d", got, h.hp())
	}
	// 被对打引擎打掉血的怪归位回满：也补满。它没走过 hitNPC、比值缓存还是初值——只认
	// 「发过掉血帧的怪」的旧判据会漏掉它。
	duelHit := newHurtFixture(t, "100")
	duelHit.monster.mu.Lock()
	duelHit.monster.hp = 70 // 对打引擎打掉的（它的掉血帧自己发，不走比值缓存）
	duelHit.monster.mu.Unlock()
	duelHit.s.npcReturn(duelHit.monster)
	if got := strings.Join(combatText(duelHit.s, duelHit.pl, duelHit.monster, duelHit.take()), " | "); !strings.Contains(got,
		"allprop(npc:HPRatio=100,HitHPRatio=100)") || duelHit.hp() != 100 {
		t.Fatalf("被对打引擎打掉血的怪归位应补满:\n got: %s\n HP=%d", got, duelHit.hp())
	}
	// 没掉过血的怪被治疗：不发。
	fresh := newHurtFixture(t, "100")
	if got := heal(fresh, 20); len(got) != 0 || fresh.hp() != 100 {
		t.Fatalf("没掉过血的怪被治疗不该发: %v HP=%d", got, fresh.hp())
	}
}

// 新手副本里的暗器普攻：每击固定 50（缺省），不与角色属性、飞镖自身伤害相关；别的场景、
// 别的技能、开关关着照旧走公式。致死的那一击 m24 17 记配置值（官服这一帧记的也是公式值）。
func TestGuideDartPinnedDamage(t *testing.T) {
	const hit50 = "m24(npc,i:17,i:50,i:0,i:0,s:hw_normal_fb,s:SkillNormal,s:test_monster,s:,i:0)"
	cast := func(f *combatFixture) string {
		f.s.handleSkillCast(f.pl, castMessage("hw_normal_fb", 100, 5, 200, 1.571, f.target(), 116, 5, 200))
		return strings.Join(f.pump(500*time.Millisecond), " | ")
	}
	inGuide := func() *combatFixture {
		f := newCombatFixture(t, 16, map[string]string{"MaxLife": "1000"})
		f.pl.roleState.Resource = guideScene
		return f
	}
	// notPinned 「没固定」的判据：帧里没有固定 50 的命中帧，掉血在 1–49 之间（这个夹具的公式值
	// 是个位数）。血没掉、或者反过来增了（Inf 那种溢出）都不算。
	notPinned := func(f *combatFixture, got string) bool {
		lost := 1000 - f.hp()
		return !strings.Contains(got, "i:17,i:50,") && lost >= 1 && lost < 50
	}
	// 新手副本：固定 50（1000 血 → 950 = 95，淤血线 975 = 97）。
	if got := cast(inGuide()); !strings.Contains(got, hit50+" | me:MaxHits=1 | m205(me,s:hw_normal_fb,npc) | allprop(npc:HPRatio=95,HitHPRatio=97)") {
		t.Fatalf("新手副本里的飞镖应固定 50:\n got: %s", got)
	}
	// 致死的一击记配置值：46 血的怪一镖打死，帧里是 50。
	f := newCombatFixture(t, 16, map[string]string{"MaxLife": "46"})
	f.pl.roleState.Resource = guideScene
	if got := cast(f); !strings.Contains(got, hit50) || !strings.Contains(got, "allprop(npc:HPRatio=0,HitHPRatio=0,Dead=1,LastObject=o:0/0)") {
		t.Fatalf("致死的一击应记 50 并跟死亡帧:\n got: %s", got)
	}
	// 暗器普攻一族都算（不只飞镖 hw_normal_fb）：hw_normal_jk 在新手副本里同样固定 50。
	f = inGuide()
	f.s.handleSkillCast(f.pl, castMessage("hw_normal_jk", 100, 5, 200, 1.571, f.target(), 116, 5, 200))
	if got := strings.Join(f.pump(600*time.Millisecond), " | "); !strings.Contains(got,
		"m24(npc,i:17,i:50,i:0,i:0,s:hw_normal_jk,s:SkillNormal,s:test_monster,s:,i:0)") || f.hp() != 950 {
		t.Fatalf("hw_normal_jk 也应固定 50:\n got: %s\n HP=%d", got, f.hp())
	}

	// 不在新手副本：走公式（这个夹具的飞镖公式值是个位数，远不到 50）。
	f = newCombatFixture(t, 16, map[string]string{"MaxLife": "1000"})
	f.pl.roleState.Resource = "other_scene"
	if got := cast(f); !notPinned(f, got) {
		t.Fatalf("别的场景的飞镖照旧走公式:\n got: %s\n HP=%d", got, f.hp())
	}
	// 开关 NINEYIN_GUIDE_DART_DAMAGE：0 / off / 负数 / 非有限值（NaN、Inf——ParseFloat 都收，
	// int(Inf) 溢出成负数会把怪的血加回去）＝不固定；给多少是多少。
	for _, c := range []struct{ value, hit string }{
		{"0", ""}, {"off", ""}, {"-1", ""}, {"NaN", ""}, {"Inf", ""}, {"1e400", ""},
		{"33", "m24(npc,i:17,i:33,i:0,i:0,s:hw_normal_fb,s:SkillNormal,s:test_monster,s:,i:0) | me:MaxHits=1 | m205(me,s:hw_normal_fb,npc) | allprop(npc:HPRatio=96,HitHPRatio=98)"},
	} {
		t.Setenv(guideDartEnv, c.value)
		f = inGuide()
		if got := cast(f); c.hit == "" {
			if !notPinned(f, got) {
				t.Fatalf("NINEYIN_GUIDE_DART_DAMAGE=%q 应不固定:\n got: %s\n HP=%d", c.value, got, f.hp())
			}
			continue
		} else if !strings.Contains(got, c.hit) {
			t.Fatalf("NINEYIN_GUIDE_DART_DAMAGE=%q:\n got: %s", c.value, got)
		}
	}
	t.Setenv(guideDartEnv, "")
	// 新手副本里的别的技能不固定。
	f = newCombatFixture(t, 1, map[string]string{"MaxLife": "1000"})
	f.pl.roleState.Resource = guideScene
	f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f.target(), 101, 5, 200))
	if got := strings.Join(f.pump(467*time.Millisecond), " | "); !notPinned(f, got) {
		t.Fatalf("普攻不固定:\n got: %s\n HP=%d", got, f.hp())
	}
}

// 1343 杀完三只护院找 funnpcborn003042 领水桶（官服完整引导-女 351.6：主窗只有 ui_exit，紧接
// 步骤确认窗 DialogID_575 / okmenu_575；确认后 m1 1 "9645" "useitem_museborn_2" 1 → task_ok → m8）。
// 这个 NPC 不在 1343 的绑定表里（绑定只收接取 / 提交 / 剧情 NPC）：步骤窗得按本人已接的
// 任务找当前交互步——此前只查绑定表，主窗后面没有步骤窗，水桶领不到。
func TestTaskStepWindowOnNpcWithoutBinding(t *testing.T) {
	s, pl, frames := newTaskSpawnFixture(t, 297)
	completePreTasks(s, pl, 1343)
	if !s.acceptNPCTask(pl, 1343, "test") {
		t.Fatal("接取 1343 失败")
	}
	npc := taskResetSpawn(t, s, "funnpcborn003042")
	catalog := s.npcTaskCatalogOf()
	if len(catalog.TasksForNPC(npc.ConfigID)) != 0 {
		t.Fatalf("前提：funnpcborn003042 不在绑定表里（实得 %d 条），否则这条用例测不到东西", len(catalog.TasksForNPC(npc.ConfigID)))
	}
	if task, _, ok := s.npcTaskStepWindow(catalog, pl, npc.ConfigID); ok || task.ID != 0 {
		t.Fatalf("519 还没打完，3042 上不该有步骤窗: %+v", task)
	}
	for _, spawn := range taskSpawnMonsters(s, pl) {
		killTaskMonster(s, pl, s.fighterFor(taskSpawnScene, spawn))
	}
	if track := pl.roleState.TaskTrackOf(1343); track.Step != 2 {
		t.Fatalf("护院杀完应在第二步 575: %+v", track)
	}
	task, step, ok := s.npcTaskStepWindow(catalog, pl, npc.ConfigID)
	if !ok || task.ID != 1343 || step.Index != 575 {
		t.Fatalf("575 是找 3042 对话，应有步骤窗: ok=%t %+v %+v", ok, task, step)
	}
	if mark := s.npcTaskMarkOf(catalog, pl, npc.ConfigID); mark&npcTaskMarkDoing == 0 {
		t.Fatalf("3042 头顶应有进行中标记: %b", mark)
	}
	// 别的 NPC 上不出这一窗。
	if task, _, ok := s.npcTaskStepWindow(catalog, pl, "funnpcborn003032"); ok || task.ID != 0 {
		t.Fatalf("步骤窗只出在 575 的目标 NPC 上: %+v", task)
	}

	// 点 NPC：主窗（只有离开）之后紧接步骤确认窗——与官服同形。
	got := taskMessageLines(t, taskTestClick(t, s, pl, npc, 0, frames))
	want := []string{"m4", `m5 "task_funnpcborn003042"`, `m6 600000000 "ui_exit"`, "m7",
		"m4", `m5 "DialogID_575"`, `m6 500001343 "okmenu_575"`, `m6 600000000 "ui_form_talk_leave"`, "m7"}
	if n := len(got); n != len(want) {
		t.Fatalf("应为主窗 + 步骤窗共 %d 帧，实得 %d:\n%s", len(want), n, strings.Join(got, "\n"))
	}
	for i := range want {
		if want[i] == "m7" {
			if !strings.HasPrefix(got[i], "m7 obj(") {
				t.Fatalf("第 %d 帧应是 m7 对象: %s", i, got[i])
			}
		} else if got[i] != want[i] {
			t.Fatalf("第 %d 帧 = %s, want %s", i, got[i], want[i])
		}
	}

	// 点确认行：发水桶（系统提示入包）→ task_ok → 关窗；任务进到 523。
	if taskBagCount(pl, "useitem_museborn_2") != 0 {
		t.Fatal("前提：背包里还没有水桶")
	}
	got = taskMessageLines(t, taskTestClick(t, s, pl, npc, taskMarkfunc(500, 1343), frames))
	joined := strings.Join(got, " | ")
	if !strings.HasPrefix(joined, `m1 1 "9645" "useitem_museborn_2" 1 | `) || !strings.Contains(joined, `40 "task_ok"`) {
		t.Fatalf("确认 575 应先发水桶再 task_ok:\n%s", joined)
	}
	if got[len(got)-1] != "m8" {
		t.Fatalf("确认后应关窗（末帧 m8）:\n%s", joined)
	}
	if taskBagCount(pl, "useitem_museborn_2") != 1 {
		t.Fatalf("确认后背包应有一只水桶: %d", taskBagCount(pl, "useitem_museborn_2"))
	}
	if track := pl.roleState.TaskTrackOf(1343); track.Step != 3 {
		t.Fatalf("确认后应进到 523: %+v", track)
	}
	// 575 过了：再点 3042 只有主窗；再点确认行不发第二只。
	got = taskMessageLines(t, taskTestClick(t, s, pl, npc, 0, frames))
	if n := len(got); n != 4 || got[1] != `m5 "task_funnpcborn003042"` {
		t.Fatalf("575 过后只剩主窗: %s", strings.Join(got, " | "))
	}
	taskTestClick(t, s, pl, npc, taskMarkfunc(500, 1343), frames)
	if taskBagCount(pl, "useitem_museborn_2") != 1 {
		t.Fatalf("重复点确认不该再发: %d", taskBagCount(pl, "useitem_museborn_2"))
	}
}

// taskMessageLines 一批帧里的自定义消息行（"m6 <funcid> <文案键>" 这种写法），非 0x1E 帧跳过。
func taskMessageLines(t *testing.T, frames [][]byte) []string {
	t.Helper()
	var out []string
	for _, frame := range frames {
		if len(frame) == 0 || frame[0] != 0x1E {
			continue
		}
		out = append(out, taskMessageLine(t, frame))
	}
	return out
}

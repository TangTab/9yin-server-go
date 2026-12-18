package fssoloworld

// bufftrigger_test.go 内功 / 招式事件触发的通用引擎（bufftrigger.go）：五个事件点、三类载体
// （招式 / 身上的 buff / 运行内功的常驻 buff）、条件、几率、冷却、挂状态与直接回复、Lua 兜底。
// 夹具同既有用例隔离了产物（npc_test.go newNpcTestServerLogf），这里的行都由 withTriggers 现铺。

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/bufftrigger"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// withTriggers 铺一张只有这些行的触发表并换上目录。
func withTriggers(t *testing.T, rows string) *bufftrigger.Catalog {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "ini", "Skill")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, bufftrigger.TriggerFile), []byte("<Object>\n"+rows+"\n</Object>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cat, err := bufftrigger.Load(root)
	if err != nil {
		t.Fatalf("触发表装载: %v", err)
	}
	prev := triggersOverride
	triggersOverride = cat
	t.Cleanup(func() { triggersOverride = prev })
	return cat
}

// fullTriggers 换上仓内完整目录（产物＋订正表）。
func fullTriggers(t *testing.T) *bufftrigger.Catalog {
	t.Helper()
	cat, err := bufftrigger.Load(filepath.Join("..", "..", "testdata"))
	if err != nil {
		t.Fatalf("触发表装载: %v", err)
	}
	prev := triggersOverride
	triggersOverride = cat
	t.Cleanup(func() { triggersOverride = prev })
	return cat
}

const (
	trigFollow  = "buf_CS_tm_jsc05_01"    // 缠身的后续状态：10 秒、不叠层
	trigCDState = "buf_CS_jz_lyfh04_wj01" // 落尘啸给攻击者的状态：5 秒（这里当冷却状态用）
)

// neigongOn 让 pl 运行一本常驻 buff 是 buffID（第 level 档）的内功。
func neigongOn(pl *Player, buffID string, level int) {
	pl.roleState.NeiGong = []rolestate.NeiGongBook{{ConfigID: "ng_trig_test", BuffID: buffID, BuffLevel: level}}
	pl.roleState.CurNeiGong = "ng_trig_test"
}

// carrierOn 给 pl 身上直接放一个载体 buff（不走目录）。
func carrierOn(f *pvpFixture, pl *Player, id string, level int) {
	st := &pl.combat
	st.mu.Lock()
	f.s.ensureLiveLocked(st, pl)
	st.live.buffs = append(st.live.buffs, combatBuff{id: id, level: level})
	st.mu.Unlock()
}

// buffLevelOf pl 身上 id 这一档的等级（没有 = 0）。
func buffLevelOf(f *pvpFixture, pl *Player, id string) int {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	f.s.ensureLiveLocked(st, pl)
	for i := range st.live.buffs {
		if st.live.buffs[i].id == id {
			return st.live.buffs[i].level
		}
	}
	return 0
}

// vitals b 的血与内力。
func (f *pvpFixture) vitals(pl *Player) (int, int) {
	hp, _, _ := f.hp(pl)
	return hp, f.mp(pl)
}

// strikeDelta 江湖模式下 a 普攻 b 一招（两拍），返回 b 的血 / 内力相对开打前的变化。rows 是
// 触发表的行（空串＝不装表）；setup 在开打前布景（给 b 挂载体、设血……）。同一布景用空表
// 跑一遍就是基线。
func strikeDelta(t *testing.T, rows string, setup func(f *pvpFixture)) (dHP, dMP int) {
	t.Helper()
	f := newPvpFixture(t)
	if rows != "" {
		withTriggers(t, rows)
	}
	f.jianghu(f.a)
	if setup != nil {
		setup(f)
	}
	hp0, mp0 := f.vitals(f.b)
	f.cast(f.a, basicAttack, f.b)
	f.drain()
	f.pump(1500 * time.Millisecond) // 两拍（467 / 1000 毫秒）都落地
	hp, mp := f.vitals(f.b)
	return hp - hp0, mp - mp0
}

func TestTriggerHitAddsStateToVictim(t *testing.T) {
	f := newPvpFixture(t)
	if !f.s.combatLua().skills.BuffExists(trigFollow) {
		t.Skip("夹具树里没有 " + trigFollow)
	}
	withTriggers(t, `<Property ID="zs_normal_00" Event="hit" Target="victim" Add="`+trigFollow+`"/>`)
	f.jianghu(f.a)
	a, b, _ := f.strike()
	at, bt := strings.Join(a, " | "), strings.Join(b, " | ")
	// 两拍都命中：同一个状态重挂，身上只有它一个，时长 10 秒。
	if got := f.buffsTextOf(f.b); got != trigFollow+",10s" {
		t.Fatalf("受击者身上应挂上状态: %q", got)
	}
	if got := f.buffsTextOf(f.a); got != "" {
		t.Fatalf("状态是给受击者的，出招的人不该有: %q", got)
	}
	if !strings.Contains(bt, "m169(i:0,s:"+trigFollow+",b,a,s:丁戊己,s:甲乙丙") {
		t.Fatalf("受击者线路应有状态的挂载帧:\n%s", bt)
	}
	if strings.Contains(at, "m169") {
		t.Fatalf("官服队伍包 2921.347：攻方线路上受击者的状态一帧都没有:\n%s", at)
	}
	// AddLevel 没写＝跟载体等级：载体 3 档，挂上去的状态也是 3 档。
	trigLv := "buf_ng_wd_003_1" // 上清无极功的金丹渡劫（有多档）
	f = newPvpFixture(t)
	if !f.s.combatLua().skills.BuffExists(trigLv) {
		t.Skip("夹具树里没有 " + trigLv)
	}
	withTriggers(t, `<Property ID="buf_carrier" Event="hit" Target="victim" Add="`+trigLv+`"/>`)
	f.jianghu(f.a)
	carrierOn(f, f.a, "buf_carrier", 3)
	f.strike()
	if got := buffLevelOf(f, f.b, trigLv); got != 3 {
		t.Fatalf("挂上去的状态应跟载体的等级（3）: %d", got)
	}
}

// hurtAndDrained 把 pl 的血设到 500/1000、内力设到 20/100（回复才看得出变化）。
func hurtAndDrained(f *pvpFixture, pl *Player) {
	f.setHP(pl, 500, 1000)
	f.setMPBase(pl, 100)
	f.setMP(pl, 20)
}

func TestTriggerCarriersAndRestore(t *testing.T) {
	rows := `
  <Property ID="buf_carrier" Event="behit" Heal="5%max"/>
  <Property ID="buf_ng_test" Event="behit" MP="10"/>`
	setup := func(f *pvpFixture) {
		carrierOn(f, f.b, "buf_carrier", 1)
		neigongOn(f.b, "buf_ng_test", 2)
		hurtAndDrained(f, f.b)
	}
	baseHP, baseMP := strikeDelta(t, "", setup)
	dHP, dMP := strikeDelta(t, rows, setup)
	// 两拍：每拍回 1000×5%＝50 血、10 内力——身上的 buff 与运行内功的常驻 buff 各一行。
	if dHP != baseHP+100 || dMP != baseMP+20 {
		t.Fatalf("身上的 buff 与运行内功的常驻 buff 都该触发：血 %d（基线 %d）内力 %d（基线 %d）", dHP, baseHP, dMP, baseMP)
	}
	// 回复帧进受击者自己的汇、排在受击帧之后。
	f := newPvpFixture(t)
	withTriggers(t, rows)
	f.jianghu(f.a)
	setup(f)
	f.cast(f.a, basicAttack, f.b)
	f.drain()
	f.pump(1500 * time.Millisecond)
	got := f.joined(f.b)
	// 受击者自己的汇：每一拍都是「掉血帧 → m24 17 → 回血帧」（回复排在那一击的受击帧之后）。
	if i, j := strings.LastIndex(got, "m24(b,i:17"), strings.LastIndex(got, "b:HP="); i < 0 || j < i {
		t.Fatalf("回复帧应排在受击帧之后:\n%s", got)
	}
	if n := strings.Count(got, "b:MP="); n != 2 {
		t.Fatalf("两拍各回一次内力（MP 帧 2 张），实得 %d:\n%s", n, got)
	}
	// 载体不在触发表里就不枚举。
	if dHP, _ := strikeDelta(t, `<Property ID="buf_other" Event="behit" Heal="5%max"/>`, setup); dHP != baseHP {
		t.Fatalf("别的载体的行不该触发: %d", dHP)
	}
	// 行关着的不生效；表里没有的事件不触发。
	off := `<Property ID="buf_carrier" Event="behit" Heal="5%max" Enabled="0" Why="关"/>
  <Property ID="buf_carrier" Event="parry" Heal="5%max"/>`
	if dHP, _ := strikeDelta(t, off, setup); dHP != baseHP {
		t.Fatalf("关着的行、别的事件不该触发: %d", dHP)
	}
}

func TestTriggerConditionsAndChance(t *testing.T) {
	low := func(f *pvpFixture) {
		neigongOn(f.b, "buf_ng_test", 1)
		f.setHP(f.b, 200, 1000)
		f.setMPBase(f.b, 100)
	}
	baseLowHP, _ := strikeDelta(t, "", low)
	// 气血 900/1000（没到 30%，又不在满血——回了血看得出来）：hp<30 不成立；气血 200/1000：两拍各回 100。
	hpCond := `<Property ID="buf_ng_test" Event="behit" Cond="hp&lt;30" Heal="100"/>`
	mid := func(f *pvpFixture) {
		neigongOn(f.b, "buf_ng_test", 1)
		f.setHP(f.b, 900, 1000)
		f.setMPBase(f.b, 100)
	}
	baseMidHP, _ := strikeDelta(t, "", mid)
	if dHP, _ := strikeDelta(t, hpCond, mid); dHP != baseMidHP {
		t.Fatalf("气血不低于 30%% 不该回血: %d（基线 %d）", dHP, baseMidHP)
	}
	if dHP, _ := strikeDelta(t, hpCond, low); dHP != baseLowHP+200 {
		t.Fatalf("气血低于 30%% 每拍回 100: %d（基线 %d）", dHP, baseLowHP)
	}
	// 内力的三个比较：40% 整归「高于」那一句（内丹术的两句互补）。
	f := newPvpFixture(t)
	neigongOn(f.b, "buf_ng_test", 1)
	f.setMPBase(f.b, 100)
	f.setMP(f.b, 39)
	if !f.s.triggerCondOK(f.b, bufftrigger.Trigger{Cond: "mp<40"}, triggerEvent{}) || f.s.triggerCondOK(f.b, bufftrigger.Trigger{Cond: "mp>40"}, triggerEvent{}) {
		t.Fatal("内力 39/100：低于 40 成立、高于 40 不成立")
	}
	f.setMP(f.b, 40)
	if f.s.triggerCondOK(f.b, bufftrigger.Trigger{Cond: "mp<40"}, triggerEvent{}) || !f.s.triggerCondOK(f.b, bufftrigger.Trigger{Cond: "mp>40"}, triggerEvent{}) {
		t.Fatal("内力 40/100：低于 40 不成立、高于 40 成立")
	}
	// 几率：掷点 0.99 对 50% 不中，0.01 中；没掷中不起冷却（下一次照常掷），掷中了才起。
	roll := triggerChanceRoll
	t.Cleanup(func() { triggerChanceRoll = roll })
	chance := `<Property ID="buf_ng_test" Event="behit" Chance="50" Heal="100" CDMS="60000"/>`
	triggerChanceRoll = func() float64 { return 0.99 }
	if dHP, _ := strikeDelta(t, chance, low); dHP != baseLowHP {
		t.Fatalf("没掷中不该回血: %d", dHP)
	}
	triggerChanceRoll = func() float64 { return 0.01 }
	if dHP, _ := strikeDelta(t, chance, low); dHP != baseLowHP+100 { // 第一拍掷中（回 100、起冷却），第二拍在冷却里
		t.Fatalf("掷中应回血并起冷却: %d", dHP)
	}
	// 提了几率没给数值的行（Chance=0）永远不中。
	triggerChanceRoll = func() float64 { return 0 }
	unknown := `<Property ID="buf_ng_test" Event="behit" Chance="0" Heal="100" Why="几率没给数值"/>`
	if dHP, _ := strikeDelta(t, unknown, low); dHP != baseLowHP {
		t.Fatalf("Chance=0 的行不该触发: %d", dHP)
	}
}

func TestTriggerCooldown(t *testing.T) {
	cooldown := func(f *pvpFixture) {
		neigongOn(f.b, "buf_ng_test", 1)
		f.setHP(f.b, 500, 1000)
	}
	baseHP, _ := strikeDelta(t, "", cooldown)
	// 引擎内冷却：CDMS——两拍只回一次。
	inner := `<Property ID="buf_ng_test" Event="behit" Heal="100" CDMS="4000"/>`
	if dHP, _ := strikeDelta(t, inner, cooldown); dHP != baseHP+100 {
		t.Fatalf("CDMS 冷却里第二拍不该触发: %d", dHP)
	}
	// 冷却状态：触发后挂上身，在身期间不再触发；到期后再挨打照常触发。
	f := newPvpFixture(t)
	if !f.s.combatLua().skills.BuffExists(trigCDState) {
		t.Skip("夹具树里没有 " + trigCDState)
	}
	withTriggers(t, `<Property ID="buf_ng_test" Event="behit" Heal="100" CD="`+trigCDState+`"/>`)
	f.jianghu(f.a)
	cooldown(f)
	hp0, _ := f.vitals(f.b)
	f.strike()
	hp, _ := f.vitals(f.b)
	if hp-hp0 != baseHP+100 {
		t.Fatalf("冷却状态在身时第二拍不该再触发: %d", hp-hp0)
	}
	if !f.s.buffOn(playerHandle(f.b), trigCDState) {
		t.Fatalf("触发后应挂上冷却状态: %s", f.buffsTextOf(f.b))
	}
	f.pump(6 * time.Second)
	f.drain()
	hp0, _ = f.vitals(f.b)
	f.strike()
	hp, _ = f.vitals(f.b)
	if hp-hp0 != baseHP+100 {
		t.Fatalf("冷却过了应再触发: %d", hp-hp0)
	}
}

func TestTriggerParryDodgeCast(t *testing.T) {
	f := newPvpFixture(t)
	withTriggers(t, `
  <Property ID="buf_ng_test" Event="behit" MP="10"/>
  <Property ID="buf_ng_test" Event="parry" MP="20"/>
  <Property ID="buf_ng_test" Event="dodge" MP="15"/>
  <Property ID="zs_normal_00" Event="hit" Cond="parried" MP="5"/>
  <Property ID="zs_normal_00" Event="cast" Heal="7"/>`)
	neigongOn(f.b, "buf_ng_test", 1)
	f.jianghu(f.a)
	hurtAndDrained(f, f.a)
	hurtAndDrained(f, f.b)
	// 出招即触发 cast（还没打到人）：行是出招的人的，回他自己的血。
	f.cast(f.a, basicAttack, f.b)
	if hp, _ := f.vitals(f.a); hp != 507 {
		t.Fatalf("出招的 cast 应回出招的人 7 点血: %d", hp)
	}
	f.setHP(f.a, 500, 1000)
	f.setMP(f.a, 20)
	f.drain()
	// 招架住两拍：parry ×2（+40），behit 不发（被招架的那一击不算被打中）；攻方的 hit 行
	// 写了「被招架」才成立（+5×2）。
	f.stanceParrying(f.b)
	f.pump(time.Second)
	if _, mp := f.vitals(f.b); mp != 20+40 {
		t.Fatalf("招架两拍应 +40 内力: %d", mp)
	}
	if _, mp := f.vitals(f.a); mp != 20+10 {
		t.Fatalf("攻方被招架的 hit 行应 +10 内力: %d", mp)
	}
	// 闪避两拍：dodge ×2（+30），parry / behit 都不发。
	f.pump(2 * time.Second)
	f.drain()
	roll := combatRoll
	t.Cleanup(func() { combatRoll = roll }) // 包级变量：不还原会带进后面的用例
	combatRoll = func() float64 { return 0 }
	f.strike()
	if _, mp := f.vitals(f.b); mp != 20+40+30 {
		t.Fatalf("闪避两拍应 +30 内力: %d", mp)
	}
}

// mpOf / setMPTo 打怪那条链（combatFixture）上玩家内力的读写（pvpFixture 的那两个是它的方法）。
func mpOf(s *Server, pl *Player) int {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	s.ensureLiveLocked(st, pl)
	st.ensureVitals(pl)
	return st.mp
}

func setMPTo(s *Server, pl *Player, mp int) {
	st := &pl.combat
	st.mu.Lock()
	s.ensureLiveLocked(st, pl)
	st.ensureVitals(pl)
	st.mp = clampInt(mp, 0, playerMaxMP(pl))
	st.live.peerSeen = vitalsBaseline(nil, s.vitalsProps(pl, st))
	st.mu.Unlock()
}

// 打怪那条链的两个事件点：我打中怪（combathit.go hitNPC）、怪打中我（combatnpc.go
// npcResolveHit）——两拍各回一次内力。
func TestTriggerNpcChain(t *testing.T) {
	f := newCombatFixture(t, 1, nil)
	withTriggers(t, `<Property ID="`+basicAttack+`" Event="hit" MP="7"/>`)
	f.pl.roleState.MP = 100
	f.s.markPanelSynced(f.pl)
	setMPTo(f.s, f.pl, 20)
	f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f.target(), 101, 5, 200))
	f.take()
	got := append(f.pump(2*time.Second), f.pump(time.Second)...)
	if mp := mpOf(f.s, f.pl); mp != 20+14 {
		t.Fatalf("打中怪两拍应各回 7 内力: %d\n%s", mp, strings.Join(got, " | "))
	}

	f = newCombatFixture(t, 1, nil)
	withTriggers(t, `<Property ID="buf_ng_test" Event="behit" MP="7"/>`)
	neigongOn(f.pl, "buf_ng_test", 1)
	f.pl.roleState.MP = 100
	f.s.markPanelSynced(f.pl)
	setMPTo(f.s, f.pl, 20)
	first, second := npcStrikes(t, f)
	got = append(first, second...)
	if mp := mpOf(f.s, f.pl); mp != 20+14 {
		t.Fatalf("被怪打中两下应各回 7 内力: %d\n%s", mp, strings.Join(got, " | "))
	}
}

// npcBuffsText 怪身上的状态（逗号隔开）。
func npcBuffsText(f *combatFixture) string {
	var out []string
	f.s.withBuffs(npcHandle(f.monster), func(list *[]combatBuff) {
		for i := range *list {
			out = append(out, (*list)[i].id)
		}
	})
	return strings.Join(out, ",")
}

// 给 NPC 挂状态的两种情形（生效行里 Target=victim 38 行、Target=attacker 96 行，打怪时对手方
// 就是怪）：我打中怪、怪身上挂上状态；怪打中我、怪身上挂上状态。
func TestTriggerAddsStateToNpc(t *testing.T) {
	f := newCombatFixture(t, 1, nil)
	if !f.s.combatLua().skills.BuffExists(trigFollow) {
		t.Skip("夹具树里没有 " + trigFollow)
	}
	withTriggers(t, `<Property ID="`+basicAttack+`" Event="hit" Target="victim" Add="`+trigFollow+`"/>`)
	f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f.target(), 101, 5, 200))
	f.take()
	f.pump(2 * time.Second)
	if got := npcBuffsText(f); got != trigFollow {
		t.Fatalf("打中怪：怪身上应挂上状态，实得 %q", got)
	}

	f = newCombatFixture(t, 1, nil)
	withTriggers(t, `<Property ID="buf_ng_test" Event="behit" Target="attacker" Add="`+trigFollow+`"/>`)
	neigongOn(f.pl, "buf_ng_test", 1)
	npcStrikes(t, f)
	if got := npcBuffsText(f); !strings.Contains(got, trigFollow) {
		t.Fatalf("被怪打中：怪身上应挂上状态，实得 %q", got)
	}
}

func TestTriggerSkipsStanceBuffsOnParry(t *testing.T) {
	buffs, skills := stanceClassTexts(t)
	f := newPvpFixture(t)
	stanceRulesWith(t, f.s, buffs, skills)
	if !f.s.stanceRulesOf().states["buf_CS_wd_qfjf05"] {
		t.Skip("夹具文案里没有状态型架招 buf_CS_wd_qfjf05")
	}
	withTriggers(t, `<Property ID="buf_CS_wd_qfjf05" Event="parry" MP="99"/>`)
	f.jianghu(f.a)
	f.setMPBase(f.b, 1000)
	f.setMP(f.b, 20)
	carrierOn(f, f.b, "buf_CS_wd_qfjf05", 1)
	f.stanceParrying(f.b)
	f.strike()
	if _, mp := f.vitals(f.b); mp != 20 {
		t.Fatalf("架招 buff 的格挡触发归 stance.go，这里不该再发: %d", mp)
	}
	// 别的事件照常（先松架，这一招才打得中）。
	withTriggers(t, `<Property ID="buf_CS_wd_qfjf05" Event="behit" MP="99"/>`)
	f.pump(2 * time.Second)
	f.b.parryMu.Lock()
	f.b.parrying = false
	f.b.parryMu.Unlock()
	f.cast(f.a, basicAttack, f.b)
	f.pump(1500 * time.Millisecond)
	if _, mp := f.vitals(f.b); mp != 20+198 {
		t.Fatalf("架招 buff 的 behit 行照常触发: %d", mp)
	}
}

func TestTriggerLuaFallback(t *testing.T) {
	luaFixture(t, map[string]string{"bufftrigger/t1.lua": `function on_trigger(self, carrier, event, other, skill, dealt, parried)
	nx_custom(self, 777, nx_string("on_trigger:" .. event .. ":" .. skill .. ":" .. nx_string(dealt)))
end
`})
	f := newPvpFixture(t)
	withTriggers(t, `<Property ID="zs_normal_00" Event="hit" Target="victim" Add="`+trigFollow+`" Lua="bufftrigger/t1.lua"/>`)
	f.jianghu(f.a)
	a, _, _ := f.strike()
	if got := strings.Join(a, " | "); !strings.Contains(got, "m777(s:on_trigger:hit:zs_normal_00:") {
		t.Fatalf("应调脚本的 on_trigger:\n%s", got)
	}
	if got := f.buffsTextOf(f.b); got != "" {
		t.Fatalf("指向脚本的行不走通用动作（Add 不挂）: %q", got)
	}
	// 脚本没有 on_trigger：留痕、不生效。
	withTriggers(t, `<Property ID="zs_normal_00" Event="hit" Lua="bufftrigger/none.lua" Add="`+trigFollow+`"/>`)
	f.pump(2 * time.Second)
	f.strike()
	if got := f.buffsTextOf(f.b); got != "" {
		t.Fatalf("没有 on_trigger 的脚本不该挂状态: %q", got)
	}
}

// dmgArgRe 兜底脚本上报的附加伤害帧：m777(s:<event>=<damage>:<damage_type>)。
var dmgArgRe = regexp.MustCompile(`m777\(s:(hit|behit)=([0-9.]+):([0-9]+)\)`)

// 伤害动作行（Calc）：引擎按那一条伤害计算行走招式命中的同一条结算，把伤害与伤害系传给
// on_trigger 的第 8、9 位；随 exe 带的 extra_damage.lua 把它打给对手方（hit：受击者，
// behit：攻击者；class "Buffer"），脚本根里有同名文件时以文件为准。
func TestTriggerExtraDamage(t *testing.T) {
	const calc = 33613 // 取次花丛附加柔伤害 L1：1307,JujDamage,16
	rows := `
  <Property ID="buf_exd" Event="hit" Target="victim" Lua="` + bufftrigger.ExtraDamageLua + `" Calc="` + strconv.Itoa(calc) + `"/>
  <Property ID="buf_exd" Event="behit" Target="attacker" Lua="` + bufftrigger.ExtraDamageLua + `" Calc="` + strconv.Itoa(calc) + `"/>`
	setup := func(f *pvpFixture) {
		if e := f.s.combatLua().skills.DamageCalculate(calc); len(e) != 1 || e[0].DamageType != 2 {
			t.Skipf("夹具产物里没有伤害计算行 %d", calc)
		}
		carrierOn(f, f.a, "buf_exd", 1)
	}
	// 随 exe 的脚本：出招的人带着载体，受击者多掉两拍各一份的附加伤害。
	baseHP, _ := strikeDelta(t, "", setup)
	dHP, _ := strikeDelta(t, rows, setup)
	if dHP >= baseHP {
		t.Fatalf("命中时该多打附加伤害: %d（基线 %d）", dHP, baseHP)
	}

	// 脚本根里的同名文件优先：记下引擎传进来的数，照样打出去。
	luaFixture(t, map[string]string{bufftrigger.ExtraDamageLua: `function on_trigger(self, carrier, event, other, skill, dealt, parried, damage, damage_type)
	nx_custom(self, 777, nx_string(event .. "=" .. nx_string(damage) .. ":" .. nx_string(damage_type)))
	if damage > 0 and nx_exists(other) then nx_damage(self, other, damage, damage_type) end
end
`})
	f := newPvpFixture(t)
	withTriggers(t, rows)
	f.jianghu(f.a)
	carrierOn(f, f.a, "buf_exd", 1)
	carrierOn(f, f.b, "buf_exd", 1) // 受击的人也带：behit 的那一份打回出招的人
	f.cast(f.a, basicAttack, f.b)
	f.drain()
	f.pump(1500 * time.Millisecond)
	a, b := f.take(f.a), f.take(f.b)
	sums := map[string]float64{}
	for _, line := range [][]string{a, b} {
		for _, m := range dmgArgRe.FindAllStringSubmatch(strings.Join(line, " | "), -1) {
			if m[3] != "2" {
				t.Errorf("伤害系该是柔（2）: %s", m[0])
			}
			v, _ := strconv.ParseFloat(m[2], 64)
			if v <= 0 {
				t.Errorf("附加伤害该是正数: %s", m[0])
			}
			sums[m[1]] += v
		}
	}
	if sums["hit"] == 0 || sums["behit"] == 0 {
		t.Fatalf("hit 与 behit 两行都该带伤害调脚本:\n%s\n%s", strings.Join(a, " | "), strings.Join(b, " | "))
	}
	// 打出去的数就是传进来的数：受击者多掉的血 = hit 的两份。
	if got := float64(baseHP - dHP); got != sums["hit"] {
		t.Fatalf("受击者多掉 %.0f，脚本收到 hit 共 %.0f", got, sums["hit"])
	}
	if at, bt := strings.Join(a, " | "), strings.Join(b, " | "); !strings.Contains(bt, "s:Buffer,s:丁戊己,s:甲乙丙") || !strings.Contains(at, "s:Buffer,s:甲乙丙,s:丁戊己") {
		t.Fatalf("附加伤害是 class \"Buffer\" 的伤害帧，各打在受击方线路上:\n%s\n%s", at, bt)
	}
}

func TestTriggerAmountAndCCHPDelta(t *testing.T) {
	for _, tc := range []struct {
		amount         string
		current, limit int
		want           int
	}{
		{"30", 100, 1000, 30}, {"2%max", 100, 331, 6}, {"2%cur", 250, 1000, 5}, {"150%max", 0, 1000, 1500},
		{"x", 1, 1, 0}, {"-5", 1, 1, 0}, {"0%max", 1, 1, 0},
	} {
		if got := triggerAmount(tc.amount, tc.current, tc.limit); got != tc.want {
			t.Errorf("triggerAmount(%q, %d, %d) = %d, want %d", tc.amount, tc.current, tc.limit, got, tc.want)
		}
	}
	// CCHP 的三种类型（同 CCMP）：定点、当前值的百分比、上限的百分比，符号跟列值。
	for _, tc := range []struct {
		cchp float64
		typ  int
		hp   int
		want int
	}{
		{5, 0, 999, 5}, {-42, 0, 999, -42}, {5, 1, 250, 12}, {-10, 2, 250, -100}, {30, 2, 250, 300},
	} {
		if got := cchpDelta(tc.cchp, tc.typ, tc.hp, 1000); got != tc.want {
			t.Errorf("cchpDelta(%v, %d, %d) = %d, want %d", tc.cchp, tc.typ, tc.hp, got, tc.want)
		}
	}
}

func TestTriggerProductLoads(t *testing.T) {
	cat := fullTriggers(t)
	total, _, missing := cat.Count()
	if missing {
		t.Skip("仓内还没有 Buff_Trigger.xml（go run ./tools/datagen bufftrigger）")
	}
	if total == 0 {
		t.Fatal("产物是空的")
	}
	// 产物里的行：挂的状态 / 冷却状态在 buff 目录里都有着，关着的行都写了原因。
	skills := newPvpFixture(t).s.combatLua().skills
	if skills == nil {
		t.Skip("技能构建产物缺席")
	}
	seen := map[string]bool{}
	enabled := 0
	cat.Each(func(r bufftrigger.Trigger) bool {
		seen[r.ID] = true
		if r.Event == "*" { // 等级标记：不是行
			return true
		}
		if !r.Enabled && r.Why == "" {
			t.Errorf("%s 的 %s 行关着但没写原因", r.ID, r.Event)
		}
		if r.Enabled {
			enabled++
			if r.Add == "" && r.Heal == "" && r.MP == "" && r.Lua == "" {
				t.Errorf("%s 的 %s 行开着却什么也不做", r.ID, r.Event)
			}
		}
		for _, id := range []string{r.Add, r.CD} {
			if id != "" && !skills.BuffExists(id) {
				t.Errorf("%s 的行引用了 buff 目录里没有的 %s", r.ID, id)
			}
		}
		return true
	})
	if len(seen) < 10 {
		t.Fatalf("载体只有 %d 个，产物不像全量", len(seen))
	}
	// 生效的行要落在千多条这一档（内功回复 / 招架叠层这类描述明确的几百条，加 2026-12-18 按裁决开的
	// 同名状态行七百多条）；载体里要有武当的内功。
	if enabled < 300 || enabled > 3000 {
		t.Fatalf("生效行 %d 不在预期范围", enabled)
	}
	for _, id := range []string{"buf_ng_wd_002", "buf_ng_wd_003", "buf_ng_th_001", "CS_jh_hyjf08"} {
		if !seen[id] {
			t.Errorf("产物里没有 %s 的行", id)
		}
	}
	// 内丹术 1 档：内力不足 40% 时打中回 2% 内力，几率 12；内力高于 40% 的附加伤害接上了伤害
	// 计算行 6204（内丹术伤害1：454,NegDamage,0.02——描述的「内力值 2%」对得上实参），4 秒冷却。
	rows := cat.All("buf_ng_wd_002", 1)
	var heal, extra *bufftrigger.Trigger
	for i := range rows {
		switch {
		case rows[i].MP != "":
			heal = &rows[i]
		case rows[i].Calc != 0:
			extra = &rows[i]
		}
	}
	if heal == nil || !heal.Enabled || heal.Chance != 12 || heal.Cond != "mp<40" || heal.MP != "2%max" {
		t.Errorf("内丹术 1 档的回复行不对: %+v", rows)
	}
	if extra == nil || !extra.Enabled || extra.Cond != "mp>40" || extra.Target != "victim" ||
		extra.Calc != 6204 || extra.Lua != bufftrigger.ExtraDamageLua || extra.CDMS != 4000 {
		t.Errorf("内丹术 1 档的附加伤害行应开着：接伤害计算行 6204、条件是内力高于 40%%、4 秒冷却: %+v", rows)
	}
	// 上清无极功 2 档：气血低于 30% 被打，挂金丹渡劫，冷却挂丹气过盛、150 秒。
	if rows := cat.All("buf_ng_wd_003", 2); len(rows) != 1 || !rows[0].Enabled || rows[0].Cond != "hp<30" ||
		rows[0].Add != "buf_ng_wd_003_1" || rows[0].CD != "buf_ng_wd_003_cd" || rows[0].CDMS != 150000 {
		t.Errorf("上清无极功 2 档的行不对: %+v", rows)
	}
}

// crit 机器条件：这一击是暴击才成立（hit / behit 两个事件点都带这一位）。
func TestTriggerCritCond(t *testing.T) {
	f := newPvpFixture(t)
	row := bufftrigger.Trigger{Cond: "crit"}
	if f.s.triggerCondOK(f.a, row, triggerEvent{}) {
		t.Fatal("不是暴击不该成立")
	}
	if !f.s.triggerCondOK(f.a, row, triggerEvent{crit: true}) {
		t.Fatal("暴击应成立")
	}
	// 「只对玩家」：对手是玩家才成立。
	row = bufftrigger.Trigger{Cond: "player"}
	if f.s.triggerCondOK(f.a, row, triggerEvent{}) || !f.s.triggerCondOK(f.a, row, triggerEvent{other: playerHandle(f.b)}) {
		t.Fatal("player 条件只认对手是玩家")
	}
}

// dmg / buff 两个条件与计次（Count）：dmg:N 只认这一招的伤害系（被打是打来的那一击；怪打人的
// 那条链也带）；buff:状态号 只认自身带着它；Count=N 是条件成立的事件计满 N 次才执行一次、执行后归零。
func TestTriggerDmgBuffCount(t *testing.T) {
	f := newPvpFixture(t)
	ok := func(cond string, ev triggerEvent) bool {
		return f.s.triggerCondOK(f.b, bufftrigger.Trigger{Cond: cond}, ev)
	}
	if !ok(bufftrigger.CondDmg+"0", triggerEvent{dmg: 0}) || ok(bufftrigger.CondDmg+"1", triggerEvent{dmg: 0}) || !ok(bufftrigger.CondDmg+"4", triggerEvent{dmg: 4}) {
		t.Fatal("dmg:N 只认这一招的伤害系")
	}
	carrierOn(f, f.b, "buf_cs_test_x", 1)
	if !ok(bufftrigger.CondBuff+"buf_cs_test_x", triggerEvent{}) || ok(bufftrigger.CondBuff+"buf_cs_test_y", triggerEvent{}) {
		t.Fatal("buff:状态号 只认自身带着它")
	}

	// 被玩家的普攻（外功）打中：dmg:0 成立、dmg:1 不成立。
	set := func(f *pvpFixture) {
		neigongOn(f.b, "buf_ng_test", 1)
		f.setHP(f.b, 500, 1000)
	}
	base, _ := strikeDelta(t, "", set)
	if dHP, _ := strikeDelta(t, `<Property ID="buf_ng_test" Event="behit" Cond="dmg:0" Heal="100"/>`, set); dHP != base+200 {
		t.Fatalf("外功那一击：dmg:0 应成立，两拍各回 100: %d（基线 %d）", dHP, base)
	}
	if dHP, _ := strikeDelta(t, `<Property ID="buf_ng_test" Event="behit" Cond="dmg:1" Heal="100"/>`, set); dHP != base {
		t.Fatalf("外功那一击不该过 dmg:1: %d（基线 %d）", dHP, base)
	}
	// 自身带着条件点名的状态才回血。
	withState := func(f *pvpFixture) {
		set(f)
		carrierOn(f, f.b, "buf_cs_test_x", 1)
	}
	row := `<Property ID="buf_ng_test" Event="behit" Cond="buff:buf_cs_test_x" Heal="100"/>`
	if dHP, _ := strikeDelta(t, row, withState); dHP != base+200 {
		t.Fatalf("带着状态：buff: 应成立: %d（基线 %d）", dHP, base)
	}
	if dHP, _ := strikeDelta(t, row, set); dHP != base {
		t.Fatalf("没带状态不该过 buff:: %d（基线 %d）", dHP, base)
	}
	// 计次：一轮两拍。Count=2 第二拍计满回一次；Count=3 两拍不够。
	for _, tc := range []struct {
		count, heal int
	}{{2, 100}, {3, 0}} {
		row := `<Property ID="buf_ng_test" Event="behit" Count="` + strconv.Itoa(tc.count) + `" Heal="100"/>`
		if dHP, _ := strikeDelta(t, row, set); dHP != base+tc.heal {
			t.Fatalf("Count=%d 两拍应回 %d: %d（基线 %d）", tc.count, tc.heal, dHP, base)
		}
	}
	// 两轮四拍、Count=3：第 3 拍计满回 100 并归零，第 4 拍重新计到 1——只回一次。
	fourBeats := func(rows string) int {
		f := newPvpFixture(t)
		if rows != "" {
			withTriggers(t, rows)
		}
		f.jianghu(f.a)
		set(f)
		hp0, _ := f.vitals(f.b)
		for i := 0; i < 2; i++ {
			f.pump(time.Second) // 过了普攻的组内公共冷却再出下一招
			f.cast(f.a, basicAttack, f.b)
			f.drain()
			f.pump(1500 * time.Millisecond)
		}
		hp, _ := f.vitals(f.b)
		return hp - hp0
	}
	if got, want := fourBeats(`<Property ID="buf_ng_test" Event="behit" Count="3" Heal="100"/>`), fourBeats("")+100; got != want {
		t.Fatalf("四拍 Count=3 应只回一次 100: %d（基线 +100 应为 %d）", got, want)
	}
}

// 怪打人那条链（combatnpc.go npcResolveHit）也带伤害系：怪的外功一击过 dmg:0、不过 dmg:1。
func TestTriggerNpcDmgCond(t *testing.T) {
	for _, tc := range []struct {
		cond string
		want int
	}{{"0", 14}, {"1", 0}} {
		f := newCombatFixture(t, 1, nil)
		withTriggers(t, `<Property ID="buf_ng_test" Event="behit" Cond="dmg:`+tc.cond+`" MP="7"/>`)
		neigongOn(f.pl, "buf_ng_test", 1)
		f.pl.roleState.MP = 100
		f.s.markPanelSynced(f.pl)
		setMPTo(f.s, f.pl, 20)
		npcStrikes(t, f)
		if mp := mpOf(f.s, f.pl); mp != 20+tc.want {
			t.Fatalf("怪的外功一击 dmg:%s 应 +%d 内力: %d", tc.cond, tc.want, mp-20)
		}
	}
}

// 产物端到端（真表 + 真目录）：内丹术 1 档内力不足 40% 时打中回 2% 内力（几率 12，这里掷中）；
// 上清无极功 2 档气血低于 30% 被打，挂金丹渡劫、冷却挂丹气过盛。
func TestTriggerProductEndToEnd(t *testing.T) {
	f := newPvpFixture(t)
	if !f.s.combatLua().skills.BuffExists("buf_ng_wd_003_1") || !f.s.combatLua().skills.BuffExists("buf_ng_wd_003_cd") {
		t.Skip("夹具树里没有上清无极功的后续状态")
	}
	cat := fullTriggers(t)
	if _, _, missing := cat.Count(); missing {
		t.Skip("仓内还没有 Buff_Trigger.xml（go run ./tools/datagen bufftrigger）")
	}
	f.jianghu(f.a)
	neigongOn(f.a, "buf_ng_wd_002", 1)
	neigongOn(f.b, "buf_ng_wd_003", 2)
	f.setMPBase(f.a, 100)
	f.setMP(f.a, 20)
	f.setHP(f.b, 250, 1000)
	roll := triggerChanceRoll
	triggerChanceRoll = func() float64 { return 0 } // 几率必中
	t.Cleanup(func() { triggerChanceRoll = roll })
	f.cast(f.a, basicAttack, f.b)
	f.drain()
	f.pump(1500 * time.Millisecond)
	if _, mp := f.vitals(f.a); mp <= 20 {
		t.Fatalf("内丹术：内力不足 40%% 时打中应回内力: %d", mp)
	}
	got := f.buffsTextOf(f.b)
	if !strings.Contains(got, "buf_ng_wd_003_1,") || !strings.Contains(got, "buf_ng_wd_003_cd,") {
		t.Fatalf("上清无极功：气血低于 30%% 被打应挂金丹渡劫与丹气过盛: %q", got)
	}
}

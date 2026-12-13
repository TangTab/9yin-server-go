package fssoloworld

// combat_flow_test.go 战斗流程用例：命中节拍与帧序、击杀、闪避、脱战、
// NPC 还手、Lua 钩子、关停开关。数值口径：夹具玩家 Str=3（官服新号面板
// MeleePower=3，见 §3.4 官服对拍表），普攻走公式 372 ⌊(5+3×0.1)/2⌋=2，锁定技
// 走公式 237 ⌊(25+3×0.3)/3⌋=8；怪物武器区间 10..20（掷值 20）。

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/script"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

const (
	hitNormal   = "m24(npc,i:17,i:2,i:0,i:0,s:zs_normal_00,s:SkillNormal,s:test_monster,s:,i:0)"
	relationAdd = "me:rec114+row0{c0=obj(%d/%d),c1=T}"
)

// aggro 首次交手簇（抓包 215.577）：怪物进战斗态 → 关系行加行 → 玩家进
// 战斗态 → 发现目标。
func (f *combatFixture) aggro() string {
	return "npc:LogicState=1 | " + fmt.Sprintf(relationAdd, f.monster.spawn.ObjectID, f.monster.spawn.OwnerID) +
		" | me:LogicState=1 | m24(npc,i:37,s:npc_foundplayer)"
}

// engage 锁定技受理簇里的交手三件套（官服技能包 157.836：m284 之后；没有
// m24 37）：怪物进战斗态 → 关系行加行 → 玩家进战斗态。
func (f *combatFixture) engage() string {
	return "npc:LogicState=1 | " + fmt.Sprintf(relationAdd, f.monster.spawn.ObjectID, f.monster.spawn.OwnerID) +
		" | me:LogicState=1"
}

// engaged 已在同该目标交手中（官服技能包 166.866：战斗态里再放锁定技，受理簇
// 不带交手三件套）：玩家战斗态＋关系行，怪物战斗态追打本人。
func (f *combatFixture) engaged() {
	st := &f.pl.combat
	st.mu.Lock()
	f.s.ensureLiveLocked(st, f.pl)
	now := combatNow()
	st.live.logic, st.live.fightAt = logicFighting, now
	key := *f.target()
	if relationIndex(st.live.relations, key) < 0 {
		st.live.relations = append(st.live.relations, fightRelation{target: key, at: now})
	}
	st.mu.Unlock()
	f.monster.mu.Lock()
	f.monster.logic, f.monster.target, f.monster.fightAt = logicFighting, persistKey(f.pl.Conn1, f.pl.Conn2), now
	f.monster.mu.Unlock()
}

// 普攻两击：节拍取招式表 zs_normal_00_01 的判定帧（467/1000ms），帧序
// 按抓包 216.675 / 217.239；首击带首次交手簇与得怒，末击收招。
func TestCombatBasicAttackHitsOnZhaoshiBeats(t *testing.T) {
	f := newCombatFixture(t, 1, nil)
	f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f.target(), 101, 5, 200))
	f.take()

	got := f.pump(467 * time.Millisecond)
	want := "view41.1:CurTargetCount=1 | me:FP=2 | me:SP=2 | " + f.aggro() + " | " + hitNormal +
		" | me:MaxHits=1 | m205(me,s:zs_normal_00,npc) | " + npcHurtFrame("npc", 100, 98, 2, 0)
	if strings.Join(got, " | ") != want {
		t.Fatalf("首击帧序不符:\n got: %s\nwant: %s", strings.Join(got, " | "), want)
	}
	if hp := f.hp(); hp != 98 {
		t.Fatalf("首击后怪物 HP = %d, want 98", hp)
	}
	if f.monster.logicState() != logicFighting {
		t.Fatal("受击后怪物应进入战斗态")
	}

	got = f.pump(533 * time.Millisecond)
	want = "me:FP=4 | me:SP=4 | me:rec114[0.1]=T | " + hitNormal +
		" | m24(me,i:10,i:2) | me:MaxHits=2 | m205(me,s:zs_normal_00,npc) | " + npcHurtFrame("npc", 100, 96, 2, 99) +
		" | me:CurSkillID="
	if strings.Join(got, " | ") != want {
		t.Fatalf("末击帧序不符:\n got: %s\nwant: %s", strings.Join(got, " | "), want)
	}
	if hp := f.hp(); hp != 96 {
		t.Fatalf("末击后怪物 HP = %d, want 96", hp)
	}
}

// 收招与命中同钟：两次驱动之间真实时间的流逝（机器负载、调度停顿）超过
// 出招锁时长，帧序也不变——收招定时器不走真实时钟。
func TestCombatFramesIgnoreRealTimeStall(t *testing.T) {
	f := newCombatFixture(t, 1, nil)
	def, ok := f.s.skillDefinition(f.pl, basicAttack)
	if !ok {
		t.Fatal("普攻定义缺席")
	}
	f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f.target(), 101, 5, 200))
	f.take()
	time.Sleep(castLockMS(def) + 200*time.Millisecond)

	got := f.pump(467 * time.Millisecond)
	want := "view41.1:CurTargetCount=1 | me:FP=2 | me:SP=2 | " + f.aggro() + " | " + hitNormal +
		" | me:MaxHits=1 | m205(me,s:zs_normal_00,npc) | " + npcHurtFrame("npc", 100, 98, 2, 0)
	if strings.Join(got, " | ") != want {
		t.Fatalf("真实时间流逝后的首击帧序不符:\n got: %s\nwant: %s", strings.Join(got, " | "), want)
	}
}

// 锁定技直收：判定帧 433/600/900ms（抓包 208.229/208.459/208.741），末击
// 收招后给目标挂 buf_<技能>（m169：+5000ms 到期、Category 73），到期摘除。
// 受理即交手：三件套在受理簇里（见 TestCombatLockEngagesOnAcceptance），首击
// 只刷新关系行（官服技能包 157.836 → 158.218）。
func TestCombatLockSkillHitsAndAttachesBuff(t *testing.T) {
	f := newCombatFixture(t, 2, nil)
	f.s.handleSkillCast(f.pl, castMessage(rushSkill, 100, 5, 200, 1.571, f.target(), 102, 5, 200))
	f.take()
	hit := "m24(npc,i:17,i:8,i:0,i:0,s:CS_jh_cqgf01,s:SkillLock,s:test_monster,s:,i:0)"

	got := f.pump(433 * time.Millisecond)
	want := "view41.1:CurTargetCount=1 | me:FP=2 | me:SP=2 | me:rec114[0.1]=T | " + hit +
		" | me:MaxHits=1 | m205(me,s:CS_jh_cqgf01,npc) | " + npcHurtFrame("npc", 100, 92, 8, 0)
	if strings.Join(got, " | ") != want {
		t.Fatalf("首击帧序不符:\n got: %s\nwant: %s", strings.Join(got, " | "), want)
	}
	got = f.pump(167 * time.Millisecond)
	want = "me:FP=4 | me:SP=4 | me:rec114[0.1]=T | " + hit + " | m24(me,i:10,i:2) | me:MaxHits=2 | m205(me,s:CS_jh_cqgf01,npc) | " +
		npcHurtFrame("npc", 100, 84, 8, 96)
	if strings.Join(got, " | ") != want {
		t.Fatalf("第 2 击帧序不符:\n got: %s\nwant: %s", strings.Join(got, " | "), want)
	}
	got = f.pump(300 * time.Millisecond)
	want = "me:FP=6 | me:SP=6 | me:rec114[0.1]=T | " + hit + " | m24(me,i:10,i:3) | me:MaxHits=3 | m205(me,s:CS_jh_cqgf01,npc) | " +
		npcHurtFrame("npc", 100, 76, 8, 92) +
		" | me:CurSkillID= | m169(i:0,s:buf_CS_jh_cqgf01,npc,me,s:test_monster,s:,i:T64,i:73)" +
		" | me:CurSkillTarget=o:0/0 | m189(me)"
	if strings.Join(got, " | ") != want {
		t.Fatalf("末击帧序不符:\n got: %s\nwant: %s", strings.Join(got, " | "), want)
	}
	if hp := f.hp(); hp != 100-24 {
		t.Fatalf("三击后怪物 HP = %d, want 76", hp)
	}
	// 到期摘除帧（同窗还会有玩家的脱战帧，见 TestCombatCalmDownAfterFight）。
	got = f.pump(5000 * time.Millisecond)
	joined := strings.Join(got, " | ")
	if !strings.Contains(joined, "m169(i:1,s:buf_CS_jh_cqgf01,npc,me,s:test_monster,s:,i:T64,i:73)") {
		t.Fatalf("buff 到期应发摘除帧: %v", got)
	}
	if len(f.s.buffsOf(npcHandle(f.monster))) != 0 {
		t.Fatal("buff 到期后应已摘除")
	}
}

// 击杀：末击致死走击杀簇（关系行删 → m24 29 → m18 → m205 → 0x2D 死亡属性），
// 2s 后退战斗态，尸体停留后移除并重生回满血。
func TestCombatKillEmitsDeathCluster(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "4"})
	f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f.target(), 101, 5, 200))
	f.take()
	f.pump(467 * time.Millisecond)

	got := f.pump(533 * time.Millisecond)
	// 首杀另发兵录行 0x13（binglu_test.go bingluFirstKillDesc：参考服形态，官服
	// 击杀抓包无此帧）。
	want := "me:FP=4 | me:SP=4 | me:rec114[0.1]=T | " + hitNormal +
		" | me:rec114-row0 | m24(npc,i:29,me,s:test_monster,s:) | m18(npc,s:hurt_half,i:0,me)" +
		" | m24(me,i:10,i:2) | me:MaxHits=2 | " + bingluFirstKillDesc() +
		" | m205(me,s:zs_normal_00,npc) | allprop(npc:HPRatio=0,HitHPRatio=0,Dead=1,LastObject=o:0/0) | me:CurSkillID="
	if strings.Join(got, " | ") != want {
		t.Fatalf("击杀帧序不符:\n got: %s\nwant: %s", strings.Join(got, " | "), want)
	}
	if !f.monster.isDead() || f.hp() != 0 {
		t.Fatal("击杀后怪物应死亡且 HP 归零")
	}
	// 死后 2s：NPC 退战斗逻辑态（官服实证 LogicState=0）。
	calm := f.pump(npcCalmDelay)
	if !strings.Contains(strings.Join(calm, " | "), "npc:LogicState=0") {
		t.Fatalf("击杀 2s 后应推 NPC LogicState=0: %v", calm)
	}
	f.pump(corpseKeep - npcCalmDelay)
	f.pump(npcRespawnDelay)
	if f.monster.isDead() || f.hp() != 4 {
		t.Fatalf("重生后应满血存活: dead=%t hp=%d", f.monster.isDead(), f.hp())
	}
}

// 闪避：怪物闪避远高于命中 → m24 7，施放就此收束、不计得怒、不掉血。
func TestCombatDodgeEndsCastWithoutDamage(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"Dodge": "1000"})
	roll := combatRoll
	combatRoll = func() float64 { return 0 }
	t.Cleanup(func() { combatRoll = roll })
	f.s.handleSkillCast(f.pl, castMessage(rushSkill, 100, 5, 200, 1.571, f.target(), 101, 5, 200))
	f.take()

	got := f.pump(433 * time.Millisecond)
	want := "view41.1:CurTargetCount=1 | me:rec114[0.1]=T | m24(npc,i:7,i:1,me,s:CS_jh_cqgf01,s:test_monster,s:,i:100)" +
		" | m20(npc,s:CS_jh_cqgf01_dodge,me) | m707(i:14) | me:CurSkillID= | me:CurSkillTarget=o:0/0"
	if strings.Join(got, " | ") != want {
		t.Fatalf("闪避帧序不符:\n got: %s\nwant: %s", strings.Join(got, " | "), want)
	}
	if f.hp() != 100 {
		t.Fatalf("闪避不应掉血: %d", f.hp())
	}
	// 后续击不结算；锁定技的出招锁位到收招定时器才释放（与命中同钟）。
	if got = f.pump(2 * time.Second); strings.Join(got, " | ") != "me:CantMove=0 | me:CantParry=0" {
		t.Fatalf("闪避收束后只应释放出招锁位、后续击不结算: %v", got)
	}
}

// 脱战（对手还活着）：玩家保持战斗态；最后一次战斗活动 5s 后关系行删除，再
// 2s 怪物脱战与玩家进警戒态同一刻（官服技能1 包 641.855 删行 → 643.910
// NPC.LogicState=0 → LogicState=2）。警戒态常驻、不回常态；Z 收刀回常态。
func TestCombatCalmDownAfterFight(t *testing.T) {
	f := newCombatFixture(t, 1, nil)
	f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f.target(), 101, 5, 200))
	f.take()
	f.pump(467 * time.Millisecond)
	f.pump(533 * time.Millisecond)

	if got := f.pump(3000 * time.Millisecond); len(got) != 0 {
		t.Fatalf("活动停满 3s 而对手还在：不该脱战: %v", got)
	}
	if logic, _ := logicOf(f.pl); logic != logicFighting {
		t.Fatalf("对手还在时玩家应保持战斗态: logic=%d", logic)
	}
	if !f.s.playerFighting(f.pl) {
		t.Fatal("对手还在、等关系行超时的这段仍是战斗中")
	}
	got := f.pump(2000 * time.Millisecond)
	if strings.Join(got, " | ") != "me:rec114-row0" {
		t.Fatalf("活动停满 5s 应只删关系行:\n got: %s", strings.Join(got, " | "))
	}
	got = f.pump(2000 * time.Millisecond)
	joined := strings.Join(got, " | ")
	if !strings.HasPrefix(joined, "npc:LogicState=0 | ") || !strings.HasSuffix(joined, "me:LogicState=2 | me:FP=0 | me:SP=0") {
		t.Fatalf("删行 2s 后怪物脱战、玩家同刻进警戒态:\n got: %s", joined)
	}
	if f.monster.logicState() != logicNormal {
		t.Fatal("关系行超时后怪物应脱战")
	}
	if logic, timing := logicOf(f.pl); logic != logicWarning || timing {
		t.Fatalf("脱战后应落警戒态且脱战计时已清: logic=%d timing=%t", logic, timing)
	}
	if f.s.playerFighting(f.pl) {
		t.Fatal("进了警戒态就不算战斗中")
	}
	// 警戒态常驻：不再回常态（官服各包脱战后没有回 0 的帧）。
	if got = f.pump(10 * time.Second); len(got) != 0 {
		t.Fatalf("警戒态不应自动回常态: %v", got)
	}
	f.s.dispatchCustom(f.pl, warningMsg())
	got = combatText(f.s, f.pl, f.monster, f.take())
	if strings.Join(got, " | ") != "me:LogicState=0" {
		t.Fatalf("Z 收刀应回常态: %v", got)
	}
	if logic, _ := logicOf(f.pl); logic != logicNormal {
		t.Fatalf("Z 收刀后逻辑态应回常态: %d", logic)
	}
	// 战斗判定面另含「还在战斗态」一支：关系行超时前 calmAt 可能已过（事件晚到），
	// 只要逻辑态还是 1 就算战斗中。
	setFightPose(f.s, f.pl, logicFighting)
	if !f.s.playerFighting(f.pl) {
		t.Fatal("战斗态应判战斗中")
	}
}

// 脱战（对手已击杀）：击杀当场删关系行，活动停满 3s 玩家进警戒态并清战意 /
// 怒气，此后常驻（官服技能 / 技能1 / 挑战包击杀段：击杀 +3.0s → LogicState=2，
// FP / SP 归零在后且各自一帧；全程不回 0）。
func TestCombatKillThenWarningPersists(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "4"})
	f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f.target(), 101, 5, 200))
	f.take()
	f.pump(467 * time.Millisecond)
	kill := f.pump(533 * time.Millisecond)
	if !strings.Contains(strings.Join(kill, " | "), "me:rec114-row0") || !f.monster.isDead() {
		t.Fatalf("末击应击杀并删关系行: %v", kill)
	}
	got := f.pump(2999 * time.Millisecond) // 其间只有尸体的 2s 退战斗态帧
	if strings.Contains(strings.Join(got, " | "), "me:") {
		t.Fatalf("击杀未满 3s 玩家不该脱战: %v", got)
	}
	got = f.pump(time.Millisecond)
	if strings.Join(got, " | ") != "me:LogicState=2 | me:FP=0 | me:SP=0" {
		t.Fatalf("击杀 3s 后进警戒态:\n got: %s", strings.Join(got, " | "))
	}
	if logic, timing := logicOf(f.pl); logic != logicWarning || timing {
		t.Fatalf("脱战后应落警戒态且脱战计时已清: logic=%d timing=%t", logic, timing)
	}
	// 警戒态常驻：此后只有尸体的移除 / 重生帧，没有回常态的帧。
	got = f.pump(30 * time.Second)
	if strings.Contains(strings.Join(got, " | "), "me:LogicState=") {
		t.Fatalf("警戒态不应自动回常态: %v", got)
	}
	if logic, _ := logicOf(f.pl); logic != logicWarning {
		t.Fatalf("30s 后应仍是警戒态: logic=%d", logic)
	}
	// 警戒态出招：不再补拔刀帧；首击把玩家顶回战斗态，战意 / 怒气从 0 起算
	// （脱战时确实清了会话值，不只是发了帧）。
	f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f.target(), 101, 5, 200))
	got = combatText(f.s, f.pl, f.monster, f.take())
	if strings.Contains(strings.Join(got, " | "), "LogicState=") {
		t.Fatalf("警戒态出招不应再带拔刀帧: %v", got)
	}
	got = f.pump(467 * time.Millisecond)
	joined := strings.Join(got, " | ")
	if !strings.Contains(joined, "me:FP=2 | me:SP=2 | ") || !strings.Contains(joined, "me:LogicState=1") {
		t.Fatalf("警戒态下的首击应顶回战斗态、战意怒气从头计:\n got: %s", joined)
	}
}

// 脱战进警戒态＝摘掉 EndFightClear 的 buff（buffpanel.go）：在身的脱战清 buff
// 随 3s 那一拍的 m169 摘帧一起走，别的 buff 不动。
func TestCombatWarningClearsEndFightBuff(t *testing.T) {
	luaFixture(t, map[string]string{"define.lua": "", "buf/plain.lua": `require("define")`})
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "4"})
	s := f.s
	s.markPanelSynced(f.pl)
	lua := s.combatLua().vm
	for _, buff := range []combatBuff{
		{id: "buf_weak", caster: playerHandle(f.pl), level: 6, staticData: 1298, endFightClear: true, expireAt: combatNow().Add(time.Hour)},
		{id: "buf_lock1", caster: playerHandle(f.pl), level: 1, staticData: 1, expireAt: combatNow().Add(time.Hour)},
	} {
		if _, m169, _ := s.addBuff(playerHandle(f.pl), buff, time.Hour, 1, 0, nil, lua); m169 == nil {
			t.Fatalf("挂 %s 失败", buff.id)
		}
	}
	f.take()
	f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f.target(), 101, 5, 200))
	f.take()
	f.pump(467 * time.Millisecond)
	f.pump(533 * time.Millisecond) // 击杀
	got := strings.Join(f.pump(3*time.Second), " | ")
	if !strings.Contains(got, "m169(i:1,s:buf_weak,me,") || !strings.Contains(got, "me:LogicState=2") {
		t.Fatalf("进警戒态时应摘 EndFightClear 的 buff:\n got: %s", got)
	}
	var ids []string
	for _, buff := range s.buffsOf(playerHandle(f.pl)) {
		ids = append(ids, buff.id)
	}
	if strings.Join(ids, ",") != "buf_lock1" {
		t.Fatalf("脱战后在身 = %v, want [buf_lock1]", ids)
	}
}

// 关系行超时只让还在追打本人的对手归位：已转去追打别人的怪物不动；删行时已没有
// 在追打本人的对手，也就没有要等的归位——本人删行同刻进警戒态，不再多等 2s。
func TestCombatRelationTimeoutKeepsNpcFightingOthers(t *testing.T) {
	f := newCombatFixture(t, 1, nil)
	f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f.target(), 101, 5, 200))
	f.take()
	f.pump(467 * time.Millisecond)
	f.pump(533 * time.Millisecond)
	// 怪物转去追打另一个玩家。
	f.monster.mu.Lock()
	f.monster.target = persistKey(99, 1)
	f.monster.mu.Unlock()

	got := strings.Join(f.pump(5*time.Second), " | ") // 3s 检查（行还在，等超时）→ 5s 删行
	if strings.Contains(got, "npc:LogicState=0") || f.monster.logicState() != logicFighting {
		t.Fatalf("追打别人的怪物不该被别人的脱战归位:\n got: %s", got)
	}
	if !strings.HasSuffix(got, "me:rec114-row0 | me:LogicState=2 | me:FP=0 | me:SP=0") {
		t.Fatalf("没有还在追打本人的对手：删行同刻进警戒态:\n got: %s", got)
	}
}

// 怪物在关系行超时前自己脱战了（追丢 / 超出追击范围）：行还在，照旧等 5s 删行；
// 删行时它已不在追打本人，本人同刻进警戒态（官服那 2s 是留给对手归位的）。
func TestCombatCalmSkipsWaitWhenNpcLeft(t *testing.T) {
	f := newCombatFixture(t, 1, nil)
	f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f.target(), 101, 5, 200))
	f.take()
	f.pump(467 * time.Millisecond)
	f.pump(533 * time.Millisecond)
	f.s.npcCalm(f.monster, "test")
	f.take()

	got := strings.Join(f.pump(5*time.Second), " | ") // 6.0s：3s 检查 → 5s 删行
	if !strings.Contains(got, "me:rec114-row0 | me:LogicState=2 | me:FP=0 | me:SP=0") || f.relations() != 0 {
		t.Fatalf("对手已自行脱战：删行同刻进警戒态，不等 2s:\n got: %s", got)
	}
	if logic, timing := logicOf(f.pl); logic != logicWarning || timing {
		t.Fatalf("应已落警戒态且计时已清: logic=%d timing=%t", logic, timing)
	}
}

// 删行后的那 2s 里怪物转去追打别人：归位拍不动它（只归位还在追打本人的），本人
// 照常进警戒态。
func TestCombatRelationReturnSparesNpcTurnedToOthers(t *testing.T) {
	f := newCombatFixture(t, 1, nil)
	f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f.target(), 101, 5, 200))
	f.take()
	f.pump(467 * time.Millisecond)
	f.pump(533 * time.Millisecond)
	if got := wantText(f.pump(5 * time.Second)); got != "me:rec114-row0" { // 6.0s：3s 检查 → 5s 删行，归位拍排在 8.0s
		t.Fatalf("对手还在追打本人：5s 只删关系行、等它归位:\n got: %s", got)
	}
	f.monster.mu.Lock()
	f.monster.target = persistKey(99, 1)
	f.monster.mu.Unlock()

	got := wantText(f.pump(2 * time.Second))
	if strings.Contains(got, "npc:LogicState=") || f.monster.logicState() != logicFighting {
		t.Fatalf("已转去追打别人的怪物不该被本人的归位拍带走:\n got: %s", got)
	}
	if !strings.HasSuffix(got, "me:LogicState=2 | me:FP=0 | me:SP=0") {
		t.Fatalf("本人应照常进警戒态:\n got: %s", got)
	}
}

// 关系行里的对手已被别人击杀：本人在活动停满 3s 那一拍顺手清掉这行并进警戒态
// （不必等 5s 超时）。
func TestCombatWarningPrunesRowsOfNpcKilledByOthers(t *testing.T) {
	f := newCombatFixture(t, 1, nil)
	f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f.target(), 101, 5, 200))
	f.take()
	f.pump(467 * time.Millisecond)
	if f.relations() != 1 {
		t.Fatalf("首击后应有关系行, got %d", f.relations())
	}
	// 另一个玩家把这只怪打死了（这里只置死亡态：击杀簇归那一位的交手）。
	f.monster.mu.Lock()
	killNpcLocked(f.monster, combatNow())
	f.monster.hp = 0
	f.monster.mu.Unlock()

	got := strings.Join(f.pump(4*time.Second), " | ")
	if !strings.HasSuffix(got, "me:rec114-row0 | me:LogicState=2 | me:FP=0 | me:SP=0") {
		t.Fatalf("已死对手的关系行应随 3s 那一拍清掉并进警戒态:\n got: %s", got)
	}
	if f.relations() != 0 {
		t.Fatalf("关系行应已清空, got %d", f.relations())
	}
}

// 关系行删除后的 2s 内又同这只怪交上手：归位那拍不动它（这场另起了一轮，由
// 新的计时收尾），本人也仍是战斗态；新一轮照常走完删行 → 归位 → 警戒态。
func TestCombatRelationTimeoutSparesNpcJustEngaged(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "9000"})
	cast := func() {
		f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f.target(), 101, 5, 200))
		f.take()
	}
	cast()
	f.pump(time.Second)     // 两击落地，最后一次活动 = 1.0s
	f.pump(5 * time.Second) // 6.0s：关系行超时删除；归位那拍排在 8.0s
	cast()                  // 立刻再打：两击在 7.5s 那次驱动里结算（活动记在驱动时刻），关系行重新加上
	f.pump(1500 * time.Millisecond)
	if got := strings.Join(f.pump(600*time.Millisecond), " | "); strings.Contains(got, "npc:LogicState=0") || strings.Contains(got, "me:LogicState=") {
		t.Fatalf("刚再交手的怪不该被上一轮的归位拍带走:\n got: %s", got)
	}
	if f.monster.logicState() != logicFighting || f.relations() != 1 {
		t.Fatalf("新一轮交战应还在: npc logic=%d relations=%d", f.monster.logicState(), f.relations())
	}
	if logic, _ := logicOf(f.pl); logic != logicFighting {
		t.Fatalf("本人应仍是战斗态: logic=%d", logic)
	}
	f.pump(3500 * time.Millisecond) // 10.5s 检查：对手还在，继续等关系行超时
	if got := strings.Join(f.pump(time.Second), " | "); got != "me:rec114-row0" {
		t.Fatalf("新一轮活动停满 5s（12.5s）应只删关系行:\n got: %s", got)
	}
	got := strings.Join(f.pump(2*time.Second), " | ") // 14.5s：怪物归位、玩家同刻进警戒态
	if !strings.Contains(got, "npc:LogicState=0") || !strings.HasSuffix(got, "me:LogicState=2 | me:FP=0 | me:SP=0") {
		t.Fatalf("新一轮应照常收尾:\n got: %s", got)
	}
}

// 锁定技受理即交手（官服技能包 157.836）：三件套紧随 m284——怪物进战斗态 →
// 关系行加行 → 玩家进战斗态，没有 m24 37、簇尾也不补拔刀帧；首击只刷新关系
// 行；怪物的还手决策留到首击（受理后 reaction 延迟内不起手）。
func TestCombatLockEngagesOnAcceptance(t *testing.T) {
	f := newCombatFixture(t, 2, map[string]string{"MaxLife": "9000"})
	t.Setenv("NINEYIN_NPC_AI", "on")
	f.s.handleSkillCast(f.pl, castMessage(rushSkill, 100, 5, 200, 1.571, f.target(), 102, 5, 200))
	got := stripRows(wantText(combatText(f.s, f.pl, f.monster, f.take())))
	if !strings.Contains(got, "m284() | "+f.engage()+" | me:MPRatio=") {
		t.Fatalf("锁定技受理簇的三件套应紧随 m284:\n got: %s", got)
	}
	if strings.Contains(got, "npc_foundplayer") || strings.Contains(got, "LogicState=2") {
		t.Fatalf("锁定技受理簇不应带 m24 37 或拔刀帧:\n got: %s", got)
	}
	if f.monster.logicState() != logicFighting {
		t.Fatal("受理后怪物应已进战斗态")
	}
	if logic, timing := logicOf(f.pl); logic != logicFighting || !timing {
		t.Fatalf("受理后玩家应落战斗态并排脱战计时: logic=%d timing=%t", logic, timing)
	}
	// 反应延迟 600ms 从首击（433ms）起算：受理后 1s 内怪物不起手；锁定硬直
	// 过后照常还手（首击后的决策由 combatcontrol 的硬直收尾接上）。
	if early := f.pump(time.Second); strings.Contains(strings.Join(early, " | "), "npc:CurSkillID") {
		t.Fatalf("锁定演出里怪物不该起手: %v", early)
	}
	f.take()
	got = wantText(f.pump(4 * time.Second))
	if !strings.Contains(got, "npc:CurSkillID=default_normal_skill | npc:CurSkillTarget=me") {
		t.Fatalf("首击后怪物应照常还手:\n got: %s", got)
	}
}

// bystander 同场景看得见怪物的另一个玩家：返回它与它收到的帧缓存（包级观察器
// 只收夹具玩家，这里包一层）。
func (f *combatFixture) bystander(t *testing.T) (*Player, *[][]byte) {
	t.Helper()
	other := f.s.players.AddPlayer(99, 1, "")
	other.State, other.haveRoleState = PlOnline, true
	other.npcScene, other.npcVisible = f.scene, map[uint32]bool{f.monster.spawn.ObjectID: true}
	seen := new([][]byte)
	base := clientSendObserver
	clientSendObserver = func(got *Player, frame []byte) {
		base(got, frame)
		if got == other {
			*seen = append(*seen, frame)
		}
	}
	t.Cleanup(func() { clientSendObserver = base })
	return other, seen
}

// 锁定技受理簇里 NPC 进战斗态那一帧是公共帧：本人之外，同场景看得见该 NPC 的
// 旁人也收（与首击交手簇的广播同口径）；已交手时不重发、旁人也就收不到。
func TestCombatLockEngagementReachesBystander(t *testing.T) {
	f := newCombatFixture(t, 2, map[string]string{"MaxLife": "9000"})
	_, seen := f.bystander(t)

	f.s.handleSkillCast(f.pl, castMessage(rushSkill, 100, 5, 200, 1.571, f.target(), 102, 5, 200))
	f.take()
	if got := wantText(combatText(f.s, f.pl, f.monster, *seen)); got != "npc:LogicState=1" {
		t.Fatalf("旁人应只收到 NPC 进战斗态那一帧:\n got: %s", got)
	}
	*seen = nil
	f.engaged()
	f.s.handleSkillCast(f.pl, castMessage(rushSkill, 100, 5, 200, 1.571, f.target(), 102, 5, 200))
	f.take()
	if len(*seen) != 0 {
		t.Fatalf("已交手的锁定技受理簇不该给旁人发帧: %v", combatText(f.s, f.pl, f.monster, *seen))
	}
}

// 暂存冲锋的落地释放簇同样受理即交手（官服技能4 包 20.538、技能1 包 96.802：
// m26 → NPC.LogicState=1 → 关系行加行 → LogicState=1 → 0x1F…）；首击只刷新关系
// 行；NPC 进战斗态那一帧同样广播给旁人。暂存那一刻还没交手，暂存簇尾的拔刀帧
// 照发（落地才进战斗态）。
func TestCombatRushLandingEngages(t *testing.T) {
	f := newCombatFixture(t, 6, map[string]string{"MaxLife": "9000"})
	_, seen := f.bystander(t)
	// 9m 带外暂存 → 4.5m 的接近上报进带授予（落点 104.5）→ m212 落地。
	f.s.handleSkillCast(f.pl, castMessage(rushSkill, 97, 5, 200, 1.571, f.target(), 106, 5, 200))
	got := wantText(combatText(f.s, f.pl, f.monster, f.take()))
	if !strings.HasSuffix(got, "m707(i:15) | me:LogicState=2") {
		t.Fatalf("常态下暂存簇尾应补拔刀帧:\n got: %s", got)
	}
	if f.monster.logicState() != logicNormal || f.relations() != 0 {
		t.Fatalf("暂存时还不该交手: npc logic=%d relations=%d", f.monster.logicState(), f.relations())
	}
	f.s.handleRushApproach(f.pl, moveMessage(220, 101.5, 5, 200, 0, nil))
	f.take()
	f.take()
	*seen = nil // 授予簇的 m24 c61 本来就广播（冲锋起手），只看落地簇
	tail := int32(1)
	f.s.handleDashLanding(f.pl, moveMessage(212, 104.5, 5, 200, 0, &tail))
	got = wantText(combatText(f.s, f.pl, f.monster, f.take()))
	if !strings.Contains(got, "m26() | "+f.engage()+" | loc(me,") {
		t.Fatalf("落地释放簇的三件套应紧随 m26:\n got: %s", got)
	}
	if strings.Contains(got, "npc_foundplayer") || strings.Contains(got, "LogicState=2") {
		t.Fatalf("落地释放簇不应带 m24 37 或拔刀帧:\n got: %s", got)
	}
	if got := wantText(combatText(f.s, f.pl, f.monster, *seen)); got != "npc:LogicState=1" {
		t.Fatalf("旁人应只收到 NPC 进战斗态那一帧:\n got: %s", got)
	}
	hit := "m24(npc,i:17,i:8,i:0,i:0,s:CS_jh_cqgf01,s:SkillLock,s:test_monster,s:,i:0)"
	got = wantText(f.pump(433 * time.Millisecond))
	want := wantText([]string{"view41.1:CurTargetCount=1", "me:FP=2", "me:SP=2", "me:rec114[0.1]=T", hit,
		"me:MaxHits=1", "m205(me,s:CS_jh_cqgf01,npc)", npcHurtFrame("npc", 9000, 8992, 8, 0)})
	if got != want {
		t.Fatalf("落地后首击应只刷新关系行:\n got: %s\nwant: %s", got, want)
	}
}

// 已在同目标交手中的锁定技（官服技能包 166.866）：受理簇不重发三件套，也不动
// 这只怪——不重登记「还手决策留到首击」、不刷它的交手时刻。
func TestCombatLockEngagedTargetNotRepeated(t *testing.T) {
	f := newCombatFixture(t, 2, map[string]string{"MaxLife": "9000"})
	f.engaged()
	before := f.monsterFightAt()
	f.s.handleSkillCast(f.pl, castMessage(rushSkill, 100, 5, 200, 1.571, f.target(), 102, 5, 200))
	got := stripRows(wantText(combatText(f.s, f.pl, f.monster, f.take())))
	if strings.Contains(got, "LogicState=1") || strings.Contains(got, "rec114") || !strings.Contains(got, "m284()") {
		t.Fatalf("已交手的锁定技受理簇不应重发交手帧:\n got: %s", got)
	}
	if n := f.relations(); n != 1 {
		t.Fatalf("关系行应仍是一行, got %d", n)
	}
	if f.wakePending() || !f.monsterFightAt().Equal(before) {
		t.Fatalf("已在交手中的怪不该被重新登记: wakeDue=%t fightAt=%v (want %v)", f.wakePending(), f.monsterFightAt(), before)
	}
}

// 打过一轮、还在交手中再放锁定技（官服技能包 166.866 受理 / 166.910 首击：FP →
// SP → 关系行刷新 → m24 17）：受理不重新登记等首击的标记，也不带三件套；首击只
// 刷新关系行。
func TestCombatLockRepeatKeepsNpcEngagement(t *testing.T) {
	f := newCombatFixture(t, 2, map[string]string{"MaxLife": "9000"})
	lock := func() string {
		f.s.handleSkillCast(f.pl, castMessage(rushSkill, 100, 5, 200, 1.571, f.target(), 102, 5, 200))
		return stripRows(wantText(combatText(f.s, f.pl, f.monster, f.take())))
	}
	if got := lock(); !strings.Contains(got, "m284() | "+f.engage()) {
		t.Fatalf("首次受理应带三件套:\n got: %s", got)
	}
	if !f.wakePending() {
		t.Fatal("首次受理后怪物应在等首击")
	}
	if got := wantText(f.pump(433 * time.Millisecond)); !strings.Contains(got, "me:rec114[0.1]=") || strings.Contains(got, "npc_foundplayer") {
		t.Fatalf("首击只刷新关系行、不带 m24 37:\n got: %s", got)
	}
	if f.wakePending() {
		t.Fatal("首击后等首击的标记应已消费")
	}
	// 冷却期间用普攻把交手续着（两击在 3.467 / 4.0s 落地；关系行 9.0s 才超时）。
	f.pump(2567 * time.Millisecond)
	f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f.target(), 101, 5, 200))
	f.take()
	f.pump(5500 * time.Millisecond) // 8.5s
	before := f.monsterFightAt()
	got := lock()
	if !strings.Contains(got, "m284()") || strings.Contains(got, "LogicState=1") || strings.Contains(got, "rec114") {
		t.Fatalf("再放时还在交手中：受理不带三件套:\n got: %s", got)
	}
	if f.wakePending() || !f.monsterFightAt().Equal(before) {
		t.Fatalf("再次受理不该重新登记: wakeDue=%t fightAt=%v (want %v)", f.wakePending(), f.monsterFightAt(), before)
	}
	if got := wantText(f.pump(433 * time.Millisecond)); !strings.HasPrefix(got, "view41.1:CurTargetCount=1 | me:FP=") ||
		!strings.Contains(got, "me:rec114[0.1]=") || strings.Contains(got, "npc:LogicState=1") || strings.Contains(got, "npc_foundplayer") {
		t.Fatalf("第二轮首击只刷新关系行:\n got: %s", got)
	}
}

// wakePending 怪物是否在等首击（锁定技受理时登记的交手，还手决策留到首击）。
func (f *combatFixture) wakePending() bool {
	f.monster.mu.Lock()
	defer f.monster.mu.Unlock()
	return f.monster.wakeDue
}

// monsterFightAt 怪物的交手时刻。
func (f *combatFixture) monsterFightAt() time.Time {
	f.monster.mu.Lock()
	defer f.monster.mu.Unlock()
	return f.monster.fightAt
}

// NPC 还手：受击后经反应延迟起手（CurSkillID/CurSkillTarget/m20），流程包
// HitTime=1000ms 落一击（抓包 217.043 → 218.058 的还手形态）。
func TestCombatNpcRetaliates(t *testing.T) {
	f := newCombatFixture(t, 1, nil)
	t.Setenv("NINEYIN_NPC_AI", "on")
	f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f.target(), 101, 5, 200))
	f.take()
	f.pump(467 * time.Millisecond)
	f.pump(533 * time.Millisecond)

	got := f.pump(67 * time.Millisecond) // 467 + 反应延迟 600 = 1067ms
	want := "npc:CurSkillID=default_normal_skill | npc:CurSkillTarget=me | loc(npc,101.000,5.000,200.000,0.000)" +
		" | m20(npc,s:atkhit1,me,i:0,f:0.000)"
	if strings.Join(got, " | ") != want {
		t.Fatalf("NPC 起手帧不符:\n got: %s\nwant: %s", strings.Join(got, " | "), want)
	}
	got = f.pump(1000 * time.Millisecond)
	want = "me:SP=5 | me:HPRatio=80 | me:HP=83 | me:rec114[0.1]=T" +
		" | m24(me,i:17,i:20,i:0,i:0,s:default_normal_skill,s:SkillNormal,s:,s:test_monster,i:0)" +
		" | m205(npc,s:default_normal_skill,me) | npc:CurSkillID= | npc:CurSkillTarget=o:0/0 | m189(npc)"
	if strings.Join(got, " | ") != want {
		t.Fatalf("NPC 命中帧不符:\n got: %s\nwant: %s", strings.Join(got, " | "), want)
	}
}

// luaFixture 落一份临时脚本根并把 NINEYIN_LUA_DIR 指过去：files 为相对根
// 的「路径 → 源」。
func luaFixture(t *testing.T, files map[string]string) {
	t.Helper()
	dir := t.TempDir()
	for name, source := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("NINEYIN_LUA_DIR", dir)
}

// hookCast 让玩家处于「普攻出招中」并挂上指定脚本的技能对象，返回定义、
// 施放参数与序号——直接驱动 resolveSkillHit 的钩子用例用。
func (f *combatFixture) hookCast(t *testing.T, luaScript string) (skilldata.Definition, skillCast, int) {
	t.Helper()
	def, ok := f.s.skillDefinition(f.pl, basicAttack)
	if !ok {
		t.Fatal("普攻定义缺席")
	}
	def.LuaScript = luaScript
	st := &f.pl.combat
	st.mu.Lock()
	st.curSkill, st.castSeq = def.ID, st.castSeq+1
	st.selected = uint64(f.monster.spawn.ObjectID) | uint64(f.monster.spawn.OwnerID)<<32
	st.skillObj = f.s.registerAux(&auxObject{kind: script.HelperSkill, config: def.ID, script: def.LuaScript,
		def: def, owner: playerHandle(f.pl), props: map[string]script.Value{}, records: map[string][][]script.Value{}}).ID
	seq := st.castSeq
	st.mu.Unlock()
	return def, skillCast{skill: def.ID, x: 100, y: 5, z: 200, orient: 1.571, targetID: f.monster.spawn.ObjectID,
		targetOwner: f.monster.spawn.OwnerID, hasTarget: true}, seq
}

// 技能脚本钩子（官方 skill_sample.lua 契约）：get_damage 给出的 5 系伤害
// 走引擎结算管线；skill_after_hit 里经 nx_* 建并挂 buff、读写对象属性。
func TestCombatSkillLuaHooks(t *testing.T) {
	luaFixture(t, map[string]string{
		"define.lua": "TYPE_PLAYER = 2\nTYPE_HELPER = 16\n",
		"skill/test_hook.lua": `require("define")
function skill_before_hit(self, skill)
	if nx_type(self) ~= TYPE_PLAYER or nx_type(skill) ~= TYPE_HELPER then return 0 end
	return 1
end
function get_damage(self, skill, target)
	local power = nx_query_property(self, "MeleePower") + nx_query_property(self, "MeleePowerAdd")
	local level = nx_query_property(skill, "Level")
	return power * level, 0, 0, 0, 0
end
function skill_after_hit(self, skill, target)
	nx_set_property(target, "LogicState", nx_int(1))
	local buffer = nx_create_from_config(nx_get_scene(), "buf_CS_jh_cqgf01")
	if nx_exists(buffer) then
		nx_set_property(buffer, "Level", nx_int(2))
		nx_add_buffer(target, self, buffer)
	end
end
`,
	})
	f := newCombatFixture(t, 1, nil)
	def, cast, seq := f.hookCast(t, `skill\test_hook.lua`)
	f.s.resolveSkillHit(f.pl, def, cast, hitPlan{times: []time.Duration{0}, hurt: 1}, 1, seq)

	got := combatText(f.s, f.pl, f.monster, f.take())
	// nx_add_buffer 在钩子里即时下发 m169 挂载帧；命中簇随后按序落地。
	want := "m169(i:0,s:buf_CS_jh_cqgf01,npc,me,s:test_monster,s:,i:T64,i:73)" +
		" | view41.1:CurTargetCount=1 | me:FP=2 | me:SP=2 | " + f.aggro() +
		" | m24(npc,i:17,i:3,i:0,i:0,s:zs_normal_00,s:SkillNormal,s:test_monster,s:,i:0) | me:MaxHits=1 | m205(me,s:zs_normal_00,npc) | " +
		npcHurtFrame("npc", 100, 97, 3, 0) +
		" | me:CurSkillID="
	if strings.Join(got, " | ") != want {
		t.Fatalf("钩子结算帧序不符:\n got: %s\nwant: %s", strings.Join(got, " | "), want)
	}
	if f.hp() != 97 {
		t.Fatalf("get_damage 给出 3（MeleePower 3 × 等级 1），怪物 HP = %d want 97", f.hp())
	}
	// skill_after_hit 里 nx_set_property(target, "LogicState", 1) 落到怪物上。
	if f.monster.logicState() != logicFighting {
		t.Fatal("skill_after_hit 经 nx_set_property 写入的 LogicState 应落到怪物上")
	}
	// nx_add_buffer 挂上的 buff：脚本没设 LifeTime → 取定义的 5000ms；到期摘除。
	if buffs := f.s.buffsOf(npcHandle(f.monster)); len(buffs) != 1 || buffs[0].id != "buf_CS_jh_cqgf01" || buffs[0].level != 2 {
		t.Fatalf("skill_after_hit 挂的 buff 不符: %+v", buffs)
	}
	got = f.pump(5000 * time.Millisecond)
	// 到期摘除帧（同窗会带玩家的脱战帧，见 TestCombatCalmDownAfterFight）。
	if !strings.Contains(strings.Join(got, " | "), "m169(i:1,s:buf_CS_jh_cqgf01,npc,me,s:test_monster,s:,i:T64,i:73)") {
		t.Fatalf("脚本挂的 buff 到期应发摘除帧: %v", got)
	}
	if len(f.s.buffsOf(npcHandle(f.monster))) != 0 {
		t.Fatal("脚本挂的 buff 到期后应已摘除")
	}
}

// 脚本打断：skill_after_hit 里 nx_break_any_flow(self) 清 CurSkillID 并顶掉
// 施放序号，其后的击不再结算。
func TestCombatScriptBreaksCast(t *testing.T) {
	luaFixture(t, map[string]string{"define.lua": "", "skill/test_break.lua": `require("define")
function skill_after_hit(self, skill, target)
	nx_break_any_flow(self)
end
`})
	f := newCombatFixture(t, 1, nil)
	def, cast, seq := f.hookCast(t, `skill\test_break.lua`)
	plan := hitPlan{times: []time.Duration{467 * time.Millisecond, time.Second}, hurt: 2}
	f.s.resolveSkillHit(f.pl, def, cast, plan, 1, seq)

	// 脚本发起的帧即时下发（同 TestCombatSkillLuaHooks），打断帧先于本击帧簇。
	got := combatText(f.s, f.pl, f.monster, f.take())
	want := "me:CurSkillID= | view41.1:CurTargetCount=1 | me:FP=2 | me:SP=2 | " + f.aggro() + " | " + hitNormal +
		" | me:MaxHits=1 | m205(me,s:zs_normal_00,npc) | " + npcHurtFrame("npc", 100, 98, 2, 0)
	if strings.Join(got, " | ") != want {
		t.Fatalf("打断帧序不符:\n got: %s\nwant: %s", strings.Join(got, " | "), want)
	}
	// 第 2 击带的是旧序号：不结算。
	f.s.resolveSkillHit(f.pl, def, cast, plan, 2, seq)
	if left := f.take(); len(left) != 0 || f.hp() != 98 {
		t.Fatalf("打断后后续击不应结算: %v HP=%d", combatText(f.s, f.pl, f.monster, left), f.hp())
	}
}

// buff 脚本钩子（官方 buf_testbuff_03.lua 同款写法）：周期型 buff 每跳
// buffer_timer 取 Sender 经 nx_damage_target 按 get_damage 结算伤害。m24 22
// 到施法者名为止，没有 17 帧那样的末位暴击标记（挑战包 22 帧）；到期摘除
// 后不再跳。
func TestCombatBuffScriptTicksDamage(t *testing.T) {
	luaFixture(t, map[string]string{"define.lua": "", "buf/test_dot.lua": `require("define")
function buffer_timer(self, buffer)
	local sender = nx_query_property(buffer, "Sender")
	nx_damage_target(sender, self, buffer)
	return 1
end
function get_damage(self, buffer, target)
	local buffer_level = nx_query_property(buffer, "Level")
	return 0, 20 + buffer_level * 2, 0, 0, 0
end
`})
	f := newCombatFixture(t, 1, nil)
	aux := f.s.registerAux(&auxObject{kind: script.HelperBuffer, config: "buf_CS_jh_cqgf01", script: `buf\test_dot.lua`,
		owner: playerHandle(f.pl), records: map[string][][]script.Value{},
		props: map[string]script.Value{"Level": script.Int(1), "LifeTime": script.Int(3500),
			"EffectType": script.Int(3), "EffectTimer": script.Int(1000)}})
	if !f.s.attachBuffAux(npcHandle(f.monster), playerHandle(f.pl), aux.ID) {
		t.Fatal("挂 buff 失败")
	}
	if got := f.pump(0); strings.Join(got, " | ") != "m169(i:0,s:buf_CS_jh_cqgf01,npc,me,s:test_monster,s:,i:T64,i:73)" {
		t.Fatalf("挂载应只发 m169 挂帧: %v", got)
	}

	// 1 级：20 + 1×2 = 22；攻击者是 Sender（玩家），100 → 78 → 56 → 34。
	// 每跳处理里才排下一跳，按一跳一步推进时钟（线上泵节拍远小于跳间隔）。每跳之后跟一帧
	// 掉血（淤血线每跳下移伤害的一半：89 → 78 → 67）。
	hit := "m24(npc,i:22,i:22,i:0,i:0,s:buf_CS_jh_cqgf01,s:Buffer,s:test_monster,s:)"
	var bruise float64 // 这一跳之前的淤血线（0＝满血）
	for n, hp := range []int{78, 56, 34} {
		if bruise <= 0 {
			bruise = 100
		}
		want := hit + " | " + npcHurtFrame("npc", 100, hp, 22, bruise)
		bruise = max(bruise-11, float64(hp))
		if got := f.pump(time.Second); strings.Join(got, " | ") != want || f.hp() != hp {
			t.Fatalf("第 %d 跳 = %v, HP = %d; want [%s], HP %d", n+1, got, f.hp(), want, hp)
		}
	}
	if got := f.pump(500 * time.Millisecond); strings.Join(got, " | ") !=
		"m169(i:1,s:buf_CS_jh_cqgf01,npc,me,s:test_monster,s:,i:T64,i:73)" {
		t.Fatalf("到期应只发 m169 摘帧: %v", got)
	}
	if got := f.pump(3 * time.Second); len(got) != 0 || f.hp() != 34 {
		t.Fatalf("到期后不应再跳: %v HP=%d", got, f.hp())
	}
}

// 技能钩子里经 nx_damage_target 进 buff 脚本（嵌套调用）后，技能脚本须
// 执行到底且不被禁用。VM 的嵌套调用曾摘掉外层上下文，外层脚本回到主循环
// 即崩溃、被误禁用（internal/script 的 TestNestedCallKeepsOuterContext）。
func TestCombatSkillHookSurvivesNestedBuffCall(t *testing.T) {
	luaFixture(t, map[string]string{"define.lua": "",
		"buf/test_dot.lua": `require("define")
function get_damage(self, buffer, target)
	return 0, 20 + nx_query_property(buffer, "Level") * 2, 0, 0, 0
end
`,
		"skill/test_nested.lua": `require("define")
function skill_after_hit(self, skill, target)
	local buffer = nx_find_buffer(target, "buf_CS_jh_cqgf01")
	nx_damage_target(self, target, buffer)
	nx_set_property(buffer, "Hits", nx_int(nx_query_property(buffer, "Hits") + 1))
end
`})
	f := newCombatFixture(t, 1, nil)
	// 先给怪物挂上带脚本的 buff（不计时），供技能钩子取用。
	dot := f.s.registerAux(&auxObject{kind: script.HelperBuffer, config: "buf_CS_jh_cqgf01", script: `buf\test_dot.lua`,
		owner: playerHandle(f.pl), records: map[string][][]script.Value{},
		props: map[string]script.Value{"Level": script.Int(1), "LifeTime": script.Int(10000), "Hits": script.Int(0)}})
	if !f.s.attachBuffAux(npcHandle(f.monster), playerHandle(f.pl), dot.ID) {
		t.Fatal("挂 buff 失败")
	}
	// 两次出招各一击：钩子里 buff 伤害 22、命中伤害 6。
	for n := 1; n <= 2; n++ {
		def, cast, seq := f.hookCast(t, `skill\test_nested.lua`)
		f.s.resolveSkillHit(f.pl, def, cast, hitPlan{times: []time.Duration{0}, hurt: 2}, 1, seq)
		f.take()
	}
	if got, _ := f.s.auxByHandle(dot.ID).Query("Hits"); got.IntValue() != 2 {
		t.Fatalf("技能钩子应两次都执行到底: Hits = %+v", got)
	}
	if f.hp() != 52 {
		t.Fatalf("两次出招后怪物 HP = %d, want 52（2×（22+2））", f.hp())
	}
}

// 公式引擎全量装载：仓库产物里的每条公式都装成引擎闭包、零跳过——全部
// 伤害包都走公式引擎，没有落回退面的；只有公式缺席才回退。
func TestCombatEngineInstallsAllFormulas(t *testing.T) {
	f := newSkillFixture(t)
	lua := f.s.combatLua()
	if lua.skills == nil || !lua.engine.Enabled() {
		t.Skip("公式引擎产物缺席（go run ./tools/datagen skill）")
	}
	installed, skipped := lua.engine.Installed()
	if want := len(lua.skills.Formulas()); installed != want || skipped != 0 {
		t.Errorf("引擎装载公式 %d 条（跳过 %d）, want %d 条", installed, skipped, want)
	}
	rolls := []float64{0.99, 0.99, 0.99}
	// 普攻公式按官服新号面板（MeleePower 3）复算：⌊(5+0.3)/2⌋=2。
	got := lua.engine.CalcHit(script.HitContext{FormulaID: 372, Params: []string{"5", "1", ""}, HurtCount: 2,
		Attacker: map[string]float64{"MeleePower": 3}, Rand: rolls})
	if got.Fallback || got.Damage != 2 {
		t.Errorf("公式 372 新号面板应得 2: %+v", got)
	}
	// 手修定版的 1116（P1 实参 + 四项强度×0.065）可求值。
	if got := lua.engine.CalcHit(script.HitContext{FormulaID: 1116, Params: []string{"100"}, Rand: rolls}); got.Fallback || got.Damage != 100 {
		t.Errorf("公式 1116 应得 100: %+v", got)
	}
	if got := lua.engine.CalcHit(script.HitContext{FormulaID: 1 << 30, Rand: rolls}); !got.Fallback || !lua.engine.Enabled() {
		t.Errorf("缺席公式应回退且引擎保持可用: %+v", got)
	}
}

// NINEYIN_COMBAT=off：受理链照旧，命中不结算；施放仍按出招锁到期收招
// （否则玩家卡在出招态）。
func TestCombatDisabledSkipsSettlement(t *testing.T) {
	t.Setenv("NINEYIN_COMBAT", "off")
	f := newCombatFixture(t, 1, nil)
	f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f.target(), 101, 5, 200))
	if len(f.take()) == 0 {
		t.Fatal("关停战斗不应影响受理帧")
	}
	if got := f.pump(2 * time.Second); strings.Join(got, " | ") != "me:CurSkillID=" {
		t.Fatalf("关停后除收招帧外不应有任何帧: %v", got)
	}
	if f.hp() != 100 {
		t.Fatalf("关停后不应掉血: %d", f.hp())
	}
}

// 跨场景离场＝这场打完了（combatcore.go endFightSession）：服务端逻辑态回常态
// （进场物化帧写的就是 LogicState=0）、战斗中的战意 / 怒气清零、关系行与脱战
// 计时清掉，离场簇里不发逻辑态帧。没在战斗里的战意 / 怒气原样带进新场景（重入
// 簇带会话怒气，TestEnterFramesCarrySessionRage）。
func TestSceneLeaveEndsFight(t *testing.T) {
	for _, tc := range []struct {
		name           string
		logic          int
		fight          bool
		wantFP, wantSP int
	}{{"战斗中", logicFighting, true, 0, 0}, {"警戒态", logicWarning, false, 3, 30}} {
		t.Run(tc.name, func(t *testing.T) {
			s, pl := newCustomTestServer(t)
			pl.State = PlOnline
			frames := captureFrames(t)
			st := &pl.combat
			st.mu.Lock()
			s.ensureLiveLocked(st, pl)
			st.live.logic, st.live.fp, st.live.sp = tc.logic, 3, 30
			if tc.fight {
				st.live.fightAt, st.calmAt = combatNow(), combatNow().Add(time.Second)
				st.live.relations = []fightRelation{{target: 1 << 32}}
			}
			st.mu.Unlock()
			prevGap := sceneSwitchGap
			sceneSwitchGap = time.Millisecond
			t.Cleanup(func() { sceneSwitchGap = prevGap })
			dest, ok := resolveSceneDestination("born01")
			if !ok {
				t.Fatal("born01 解析失败")
			}
			*frames = nil
			if err := s.transferPlayer(pl, dest, "test"); err != nil {
				t.Fatalf("transfer: %v", err)
			}
			// 异步段走真实时钟：机器负载重时给足余量（并行跑多份变异时 2s 偶发不够）。
			deadline := time.Now().Add(10 * time.Second)
			for s.pendingSceneSwitch(pl) == nil && time.Now().Before(deadline) {
				time.Sleep(time.Millisecond)
			}
			if s.pendingSceneSwitch(pl) == nil {
				t.Fatal("awaitReady not armed after gap")
			}
			st.mu.Lock()
			logic, timing, relations := st.live.logic, !st.live.fightAt.IsZero(), len(st.live.relations)
			fp, sp := st.live.fp, st.live.sp
			st.mu.Unlock()
			if logic != logicNormal || timing || relations != 0 || fp != tc.wantFP || sp != tc.wantSP {
				t.Fatalf("离场后战斗应已收束: logic=%d timing=%t relations=%d fp=%d sp=%d (want fp %d sp %d)",
					logic, timing, relations, fp, sp, tc.wantFP, tc.wantSP)
			}
			for _, props := range sentProps(*frames) {
				if _, has := props["LogicState"]; has {
					t.Fatalf("离场簇不该再发逻辑态帧: %v", props)
				}
			}
			s.clientReady(pl) // 放行重入，别把异步段留在屏障上
		})
	}
}

// pendingEngagement 锁定技只走到受理：怪物被拉进战斗态、等首击（这期间没有
// 决策循环，combatcore.go lockEngageLocked）。
func (f *combatFixture) pendingEngagement(t *testing.T) {
	t.Helper()
	f.s.handleSkillCast(f.pl, castMessage(rushSkill, 100, 5, 200, 1.571, f.target(), 102, 5, 200))
	f.take()
	f.monster.mu.Lock()
	defer f.monster.mu.Unlock()
	if f.monster.logic != logicFighting || !f.monster.wakeDue {
		t.Fatalf("受理后怪物应在等首击: logic=%d wakeDue=%t", f.monster.logic, f.monster.wakeDue)
	}
}

// 战斗会话收束的三个入口——下线（server.go playerLeave）、重新进场（enter.go
// storeLoadEnter：进场段写的是 LogicState=0）、跨场景离场（sceneswitch.go
// transferPlayer）：本人逻辑态回常态、脱战计时与关系行清掉，不发脱战帧；等首击
// 的对手没有决策循环，随收束就地脱战（否则会一直挂在战斗态）。重新进场后是
// 常态：常态出招的簇尾照旧补拔刀帧，首击照首次交手走全套。
func TestFightSessionEndReleasesPendingEngagement(t *testing.T) {
	enter := func(t *testing.T, f *combatFixture) {
		t.Helper()
		p := make([]byte, 12)
		binary.LittleEndian.PutUint32(p[0:], f.pl.Conn1)
		binary.LittleEndian.PutUint32(p[4:], f.pl.Conn2)
		binary.LittleEndian.PutUint32(p[8:], 1)
		if !f.s.storeLoadEnter(0, p) {
			t.Fatal("storeLoadEnter rejected")
		}
	}
	cases := []struct {
		name    string
		end     func(t *testing.T, f *combatFixture)
		reenter bool // 重新进场：其后验证常态出招
	}{
		{"下线", func(t *testing.T, f *combatFixture) { f.s.playerLeave(f.pl) }, false},
		{"重新进场", enter, true},
		{"跨场景离场", func(t *testing.T, f *combatFixture) {
			dest, ok := resolveSceneDestination("born01")
			if !ok {
				t.Skip("born01 解析失败（数据根缺席）")
			}
			// 异步段走真实时钟：留出余量，先读完同步离场簇再等它。
			prevGap := sceneSwitchGap
			sceneSwitchGap = 200 * time.Millisecond
			t.Cleanup(func() { sceneSwitchGap = prevGap })
			if err := f.s.transferPlayer(f.pl, dest, "test"); err != nil {
				t.Fatalf("transfer: %v", err)
			}
		}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newCombatFixture(t, 2, map[string]string{"MaxLife": "9000"})
			st := &f.pl.combat
			if tc.reenter {
				// 重新进场后要接着出招，手里不能留在途的招式：这里直接置成「受理过、
				// 等首击」的样子（lockEngageLocked 留下的状态）。
				now := combatNow()
				st.mu.Lock()
				f.s.ensureLiveLocked(st, f.pl)
				st.live.logic, st.live.fightAt, st.live.fp, st.live.sp = logicFighting, now, 4, 20
				st.calmAt = now.Add(time.Second)
				st.live.relations = []fightRelation{{target: *f.target()}}
				st.mu.Unlock()
				f.monster.mu.Lock()
				f.monster.logic, f.monster.target, f.monster.fightAt, f.monster.wakeDue = logicFighting, persistKey(f.pl.Conn1, f.pl.Conn2), now, true
				f.monster.mu.Unlock()
			} else {
				f.pendingEngagement(t)
			}
			// 本人已脱战落过警戒态（战意 / 怒气是那之前留下的）。
			st.mu.Lock()
			st.live.logic = logicWarning
			st.mu.Unlock()

			tc.end(t, f)
			got := wantText(combatText(f.s, f.pl, f.monster, f.take()))
			if !strings.Contains(got, "npc:LogicState=0") || f.monster.logicState() != logicNormal {
				t.Fatalf("等首击的对手应随战斗会话收束脱战:\n got: %s", got)
			}
			st.mu.Lock()
			logic, timing, relations := st.live.logic, !st.live.fightAt.IsZero(), len(st.live.relations)
			fp, sp := st.live.fp, st.live.sp
			st.mu.Unlock()
			if logic != logicNormal || timing || relations != 0 || fp != 0 || sp != 0 {
				t.Fatalf("战斗会话应收束: logic=%d timing=%t relations=%d fp=%d sp=%d", logic, timing, relations, fp, sp)
			}
			if strings.Contains(got, "me:LogicState=2") {
				t.Fatalf("收束不发脱战帧（警戒态帧）:\n got: %s", got)
			}
			switch tc.name {
			case "下线":
				// 收束本身不再给本人发帧（受理那一招的余击在 433ms 之后才结算，
				// 那是招式自己的事，与脱战计时无关）。
				if got := f.pump(400 * time.Millisecond); len(got) != 0 {
					t.Fatalf("收束后不该再有本人的脱战帧: %v", got)
				}
			case "跨场景离场":
				deadline := time.Now().Add(10 * time.Second)
				for f.s.pendingSceneSwitch(f.pl) == nil && time.Now().Before(deadline) {
					time.Sleep(time.Millisecond)
				}
				f.s.clientReady(f.pl) // 放行重入，别把异步段留在屏障上
			}
			if !tc.reenter {
				return
			}
			// 重新进场走完就绪（0x09），怪物还在视野里。
			f.s.clientReady(f.pl)
			f.take()
			f.pl.npcMu.Lock()
			f.pl.npcScene, f.pl.npcVisible = f.scene, map[uint32]bool{f.monster.spawn.ObjectID: true}
			f.pl.npcMu.Unlock()
			f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f.target(), 101, 5, 200))
			if got := wantText(combatText(f.s, f.pl, f.monster, f.take())); !strings.HasSuffix(got, "me:LogicState=2") {
				t.Fatalf("重新进场后是常态，出招簇尾应补拔刀帧:\n got: %s", got)
			}
			got = wantText(f.pump(467 * time.Millisecond))
			if !strings.Contains(got, "me:FP=2 | me:SP=2 | "+f.aggro()) {
				t.Fatalf("重新进场后的首击应照首次交手走全套:\n got: %s", got)
			}
		})
	}
}

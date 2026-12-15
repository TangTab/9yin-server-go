package fssoloworld

// combaticontrol_test.go 任务技能入口（m270）与命中受控：受理帧序与拒绝、
// 施放期间的自身 buff、skill_musejuben_4 的击晕 / 击退 / 打断、位移记录与
// 官服字节对拍。帧序依据见 skill.go（planSkillCast 的 item 分支）与
// control.go 的文件头（女号包 721~815s）；这一招的效果行在
// testdata/ini/Skill/HitEffect_Override.xml，夹具装的目录只含两张手维护表
// （skill_test.go newSkillFixture），所以这里的帧序与写死在 Go 里时逐字相同。

import (
	"encoding/hex"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

// itemCastMessage 构造 m270 值表 [270, 技能名]。
func itemCastMessage(skill string) entergen.CustomInbound {
	return entergen.CustomInbound{Opcode: 0x0A, Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: clientCustomItemSkill}, {Type: 6, Text: skill}}}
}

// giveSP 让玩家带上指定战意（任务技能的消耗是 SP）。
func (f *combatFixture) giveSP(sp int) {
	st := &f.pl.combat
	st.mu.Lock()
	f.s.ensureLiveLocked(st, f.pl)
	st.live.sp = sp
	st.mu.Unlock()
}

// fighting 置战斗态：女号包 721~815s 的任务技能都放在 719.750 LogicState=1
// 之后，受理簇因此不带常态出招的簇尾 LogicState=2（warning.go）。fightAt 留空，
// 普通技的首击照常走「首次交手」帧序。锁定技的受理即交手见 engaged。
func (f *combatFixture) fighting() {
	st := &f.pl.combat
	st.mu.Lock()
	f.s.ensureLiveLocked(st, f.pl)
	st.live.logic = logicFighting
	st.mu.Unlock()
}

// stripRows 去掉冷却表行帧（rec109）：受理用例只关心其余帧的次序。
func stripRows(text string) string {
	parts := strings.Split(text, " | ")
	out := parts[:0]
	for _, part := range parts {
		if !strings.HasPrefix(part, "me:rec109") {
			out = append(out, part)
		}
	}
	return strings.Join(out, " | ")
}

// m270 普通类任务技能（musejuben_2，耗 MP 7）：受理帧序 CurSkillID → 冷却行
// → MP → m20，没有 m211 的 0x1F 与 m337（抓包 722.139）；其后每击带受击
// 动作（判定帧 533 / 967ms）。
func TestItemSkillCastNormalSkillHasNoPositionFrames(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "2000"})
	f.fighting()
	f.s.handleItemSkillCast(f.pl, itemCastMessage("skill_musejuben_2"))
	got := stripRows(wantText(combatText(f.s, f.pl, f.monster, f.take())))
	want := "me:CurSkillID=skill_musejuben_2 | me:MPRatio=87 | me:MP=48 | m20(me,s:CS_jz_xytf03,o:0/0,i:0,f:0.000)"
	if got != want {
		t.Fatalf("m270 受理帧序不符:\n got: %s\nwant: %s", got, want)
	}
	hp := f.hp()
	got = wantText(f.pump(533 * time.Millisecond))
	want = wantText([]string{"view41.1:CurTargetCount=1", "me:FP=2", "me:SP=2", f.aggro(),
		f.hit17("skill_musejuben_2", "SkillNormal", hp-f.hp()), "m18(npc,s:hurt_half,i:0,me)", "me:MaxHits=1",
		"m205(me,s:skill_musejuben_2,npc)", npcHurtFrame("npc", 2000, 1750, 250, 0), "me:LastObject=npc", "me:AutoSelectObject=npc"})
	if got != want {
		t.Fatalf("m270 首击帧序不符:\n got: %s\nwant: %s", got, want)
	}
	hp = f.hp()
	got = wantText(f.pump(434 * time.Millisecond))
	want = wantText([]string{"me:FP=4", "me:SP=4", "me:rec114[0.1]=T", f.hit17("skill_musejuben_2", "SkillNormal", hp-f.hp()),
		"m18(npc,s:hurt_half,i:0,me)", "m24(me,i:10,i:2)", "me:MaxHits=2", "m205(me,s:skill_musejuben_2,npc)",
		npcHurtFrame("npc", 2000, 1500, 250, 1875), "me:CurSkillID="})
	if got != want {
		t.Fatalf("m270 末击帧序不符:\n got: %s\nwant: %s", got, want)
	}
}

// m270 锁定类任务技能（musejuben_8，耗 SP 25）：目标回落最近选靶，帧序同
// m211 锁定技直收，但没有 m337、LastWG 位是目标名、m19 技能名位是锁定包
// 的命中动作（抓包 769.504）；命中按该动作的判定帧结算。已在同该目标交手中
// （抓包 166.866 的形）：受理簇不带交手三件套，首击只刷新关系行。
func TestItemSkillCastLockSkillUsesLockPackageAction(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "9000"})
	f.giveSP(59)
	f.engaged()
	st := &f.pl.combat
	st.mu.Lock()
	st.selected = *f.target()
	st.mu.Unlock()
	f.s.handleItemSkillCast(f.pl, itemCastMessage("skill_musejuben_8"))
	got := stripRows(wantText(combatText(f.s, f.pl, f.monster, f.take())))
	want := wantText([]string{"me:CurSkillID=skill_musejuben_8", "me:CurSkillTarget=npc", "m284()", "me:SP=34",
		"loc(me,100.000,5.000,200.000,1.571)", "me:LastWGAttackNpc=test_monster", "m24(npc,i:40,i:1,me)",
		"m19(me,npc,s:CS_slzp_lzs07,i:3666,i:3666,f:104.660,f:5.000,f:200.000,f:1.571,f:4.660,f:106.100," +
			"f:5.000,f:200.000,f:2.617,f:5.100,i:0,f:0.000,i:1,i:1,f:0.000,f:101.000,f:5.000,f:200.000)",
		"me:CantMove=1", "me:CantParry=1"})
	if got != want {
		t.Fatalf("m270 锁定技受理帧序不符:\n got: %s\nwant: %s", got, want)
	}
	// CS_slzp_lzs07 的判定帧 1634 / 2167 / 2767 / 2967 / 3267 / 3667ms 都带受击者
	// 动画（Stagger=0）：命中帧之外不发受击帧（抓包 musejuben_8 4 次命中零受击帧）。
	hp := f.hp()
	got = wantText(f.pump(1634 * time.Millisecond))
	want = wantText([]string{"view41.1:CurTargetCount=1", "me:FP=2", "me:SP=36", "me:rec114[0.1]=T",
		f.hit17("skill_musejuben_8", "SkillLock", hp-f.hp()), "me:MaxHits=1", "m205(me,s:skill_musejuben_8,npc)",
		npcHurtFrame("npc", 9000, 8650, 350, 0)})
	if got != want {
		t.Fatalf("m270 锁定技首击帧序不符:\n got: %s\nwant: %s", got, want)
	}
}

// m270 的拒绝形态（女号包任务技能段统计）：冷却中 m1[2,"9009"]；出招中
// m707[9033]；锁定技没选靶 m1[2,"9030"] → m707[7]；战意不足 m707[9022]；
// 目标已死亡 m707[9016]。
func TestItemSkillCastRejections(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "9000"})
	f.giveSP(59)
	st := &f.pl.combat
	st.mu.Lock()
	st.selected = *f.target()
	st.mu.Unlock()

	f.s.handleItemSkillCast(f.pl, itemCastMessage("skill_musejuben_2"))
	f.take()
	f.s.handleItemSkillCast(f.pl, itemCastMessage("skill_musejuben_2"))
	if got := wantText(combatText(f.s, f.pl, f.monster, f.take())); got != "m1(i:2,s:9009)" {
		t.Fatalf("冷却中应提示 9009: %s", got)
	}
	f.s.handleItemSkillCast(f.pl, itemCastMessage("skill_musejuben_5"))
	if got := wantText(combatText(f.s, f.pl, f.monster, f.take())); got != "m707(i:9033)" {
		t.Fatalf("出招中应回 9033: %s", got)
	}
	f.pump(time.Second)

	f.pl.combat.mu.Lock()
	f.pl.combat.selected = 0
	f.pl.combat.mu.Unlock()
	f.s.handleItemSkillCast(f.pl, itemCastMessage("skill_musejuben_8"))
	if got := wantText(combatText(f.s, f.pl, f.monster, f.take())); got != "m1(i:2,s:9030) | m707(i:7)" {
		t.Fatalf("锁定技没选靶应提示 9030: %s", got)
	}

	f.giveSP(10)
	f.s.handleItemSkillCast(f.pl, itemCastMessage("skill_musejuben_4"))
	if got := wantText(combatText(f.s, f.pl, f.monster, f.take())); got != "m707(i:9022)" {
		t.Fatalf("战意不足应回 9022: %s", got)
	}

	f.giveSP(59)
	f.pl.combat.mu.Lock()
	f.pl.combat.selected = *f.target()
	f.pl.combat.mu.Unlock()
	f.monster.mu.Lock()
	f.monster.dead = true
	f.monster.mu.Unlock()
	f.s.handleItemSkillCast(f.pl, itemCastMessage("skill_musejuben_8"))
	if got := wantText(combatText(f.s, f.pl, f.monster, f.take())); got != "m707(i:9016)" {
		t.Fatalf("目标已死亡应回 9016: %s", got)
	}
}

// pushPullPlan skill_musejuben_4 的命中计划：命中动作 CS_wd_tjq08 的三拍按官服 333 / 6000 / 7000ms
// （订正表 HitBeats_Override.xml；产物现状是 7934），三拍都是 Stagger 拍。
func pushPullPlan() hitPlan {
	return hitPlan{times: []time.Duration{333 * time.Millisecond, 6000 * time.Millisecond, 7000 * time.Millisecond},
		stagger: []bool{true, true, true}, action: "CS_wd_tjq08", hurt: 3}
}

// 任务技能 musejuben_4「开太极」：受理簇带自身霸体（SP 扣 35 → 属性位 →
// BufferInfo3 → m169 buf_fixed_red → m20，抓包 731.152）；首击挂击晕 / 减速
// 与命中硬直 buff 并置硬直态（731.440）；第 2 拍 c56 → c78（N=1）把怪拉到身前
// 0.5m（737.115）、第 3 拍（N=2）击飞到 5.5m 外（738.115），位移经 AllDest
// 记录广播；客户端没上报落点的到点发一条停止记录；末击收招摘掉自身霸体（738.115）。
//
// 三段控制（2026-12-14 用户定）：首击击晕一直晕到第 2 拍拉进（官服是 4000 期满、怪在 736.200 就
// 开始出手；本服首拍写 6000，见 HitEffect_Override.xml）；载体已在身的重挂是官服 738.115 的形
// （摘 41 → 挂 41，受控态不中断）；第 3 拍是击飞形态——落定后的朝向是飞行朝向 + π（背朝施法者，
// 女号包五个怪的落地上报逐一如此），转向 +2π（758.474，逐字节对拍见
// TestAllDestRecordMatchesOfficialBytes）。
func TestQuestPushPullSkillControl(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "9000"})
	f.giveSP(44)
	f.fighting()
	f.s.handleItemSkillCast(f.pl, itemCastMessage("skill_musejuben_4"))
	got := stripRows(wantText(combatText(f.s, f.pl, f.monster, f.take())))
	want := "me:CurSkillID=skill_musejuben_4 | me:SP=9 | me:CantBeSkillLocked=1 | me:CantBeSkillMustLocked=1 | " +
		"me:BufferInfo3=21EA,1,1,1,C23009C1E20,0 | m169(i:0,s:buf_fixed_red,me,me,s:,s:,i:T64,i:0) | " +
		"m20(me,s:CS_wd_tjq08,o:0/0,i:0,f:0.000)"
	if got != want {
		t.Fatalf("musejuben_4 受理帧序不符:\n got: %s\nwant: %s", got, want)
	}

	def, _ := f.s.skillDefinition(f.pl, "skill_musejuben_4")
	st := &f.pl.combat
	st.mu.Lock()
	st.castSeq++ // 受理时登记的命中 / 收招定时器作废：各拍由本用例直接驱动
	seq := st.castSeq
	st.mu.Unlock()
	cast := skillCast{skill: def.ID, item: true, x: 100, y: 5, z: 200, orient: 1.571}
	plan := pushPullPlan()
	hit := func(beat int) string {
		f.s.resolveSkillHit(f.pl, def, cast, plan, beat, seq)
		return wantText(combatText(f.s, f.pl, f.monster, f.take()))
	}

	hp := f.hp()
	got = hit(1)
	want = wantText([]string{"view41.1:CurTargetCount=1", "me:FP=2", "me:SP=11", f.aggro(),
		f.hit17(def.ID, "SkillNormal", hp-f.hp()), "m18(npc,s:hurt_half,i:0,me)", "me:MaxHits=1",
		"m169(i:0,s:buf_skill_musejuben_41,npc,me,s:test_monster,s:,i:T64,i:134225921)",
		"m169(i:0,s:buf_skill_musejuben_42,npc,me,s:test_monster,s:,i:T64,i:4198405)",
		"npc:State=hurt_stun_2",
		"m169(i:0,s:buf_CS_wd_tjq08,npc,me,s:test_monster,s:,i:T64,i:8201)",
		"m205(me,s:skill_musejuben_4,npc)", npcHurtFrame("npc", 9000, 7834, 1166, 0), "me:LastObject=npc", "me:AutoSelectObject=npc"})
	if got != want {
		t.Fatalf("首击受控帧序不符:\n got: %s\nwant: %s", got, want)
	}
	hp = f.hp()
	got = hit(2)
	want = wantText([]string{"me:FP=4", "me:SP=13", "me:rec114[0.1]=T", f.hit17(def.ID, "SkillNormal", hp-f.hp()),
		"m18(npc,s:hurt_half,i:0,me)", "m24(me,i:10,i:2)", "me:MaxHits=2",
		"m169(i:1,s:buf_skill_musejuben_41,npc,me,s:test_monster,s:,i:T64,i:134225921)",
		"m169(i:0,s:buf_skill_musejuben_41,npc,me,s:test_monster,s:,i:T64,i:134225921)",
		"m169(i:1,s:buf_skill_musejuben_42,npc,me,s:test_monster,s:,i:T64,i:4198405)",
		"m169(i:0,s:buf_skill_musejuben_42,npc,me,s:test_monster,s:,i:T64,i:4198405)",
		"m24(npc,i:56)", "m24(npc,i:78,me,s:,s:,i:1,f:100000000.000)",
		"alldest(npc,100.500,5.000,200.000,o=-1.571,spd=2.0,m2=4.0,m3=8.0,f=0x2602)",
		"m205(me,s:skill_musejuben_4,npc)", npcHurtFrame("npc", 9000, 6668, 1166, 8417)})
	if got != want {
		t.Fatalf("第 2 拍拉进帧序不符:\n got: %s\nwant: %s", got, want)
	}
	// 拉进在途：服务端位置还没动；滞空（2×4÷8＝1 秒）加 200ms 之后才到点——0.85 秒时弧线还在
	// 半空（原按 MoveMS 850ms 落定，官服拉进之后到震飞记录之间没有落地记录），停在离玩家 0.5m 处、朝着玩家。
	if pos := f.npcPos(); pos != [4]float64{101, 5, 200, 0} {
		t.Fatalf("拉进在途时服务端位置不应变: %v", pos)
	}
	if got = wantText(f.pump(850 * time.Millisecond)); len(got) > 0 {
		t.Fatalf("拉进滞空 1 秒没到不该落定: %s", got)
	}
	if got = wantText(f.pump(350 * time.Millisecond)); got != stopRecord(100.5, 5, 200, -1.571, 4, 8) {
		t.Fatalf("拉进到点记录不符（停止记录一条）: %s", got)
	}
	if pos := f.npcPos(); pos[0] < 100.499 || pos[0] > 100.501 || pos[3] < -1.572 || pos[3] > -1.57 {
		t.Fatalf("拉进后服务端位置应为 (100.5,5,200) 朝着玩家: %v", pos)
	}

	hp = f.hp()
	got = hit(3)
	want = wantText([]string{"me:FP=6", "me:SP=15", "me:rec114[0.1]=T", f.hit17(def.ID, "SkillNormal", hp-f.hp()),
		"m18(npc,s:hurt_half,i:0,me)", "m24(me,i:10,i:3)", "me:MaxHits=3",
		"m169(i:1,s:buf_skill_musejuben_41,npc,me,s:test_monster,s:,i:T64,i:134225921)",
		"m169(i:0,s:buf_skill_musejuben_41,npc,me,s:test_monster,s:,i:T64,i:134225921)",
		"m169(i:1,s:buf_skill_musejuben_42,npc,me,s:test_monster,s:,i:T64,i:4198405)",
		"m169(i:0,s:buf_skill_musejuben_42,npc,me,s:test_monster,s:,i:T64,i:4198405)",
		"m24(npc,i:56)", "m24(npc,i:78,me,s:,s:,i:2,f:100000000.000)",
		"alldest(npc,105.500,5.000,200.000,o=1.571,spd=8.0,m2=7.8,m3=30.4,f=0x2602)",
		"m205(me,s:skill_musejuben_4,npc)", npcHurtFrame("npc", 9000, 5502, 1166, 7834), "me:CurSkillID=",
		"m169(i:1,s:buf_fixed_red,me,me,s:,s:,i:T64,i:0)", "me:BufferInfo3=",
		"me:CantBeSkillLocked=0", "me:CantBeSkillMustLocked=0"})
	if got != want {
		t.Fatalf("第 3 拍击飞与收招帧序不符:\n got: %s\nwant: %s", got, want)
	}
	// 击飞到点不早于滞空 + 200ms：7.8 / 30.4 滞空 514ms → 714ms，比 MoveMS 的 700 晚 14ms。
	if got = wantText(f.pump(700 * time.Millisecond)); len(got) > 0 {
		t.Fatalf("滞空 + 200ms 没到不该落定: %v", got)
	}
	// 客户端没上报落点：到点落终点、发一条停止记录，朝向是落定后的（飞行朝向 1.571 + π）。
	if got = wantText(f.pump(20 * time.Millisecond)); got != stopRecord(105.5, 5, 200, 4.712, 7.8, 30.4) {
		t.Fatalf("击飞到点记录不符（停止记录一条）: %s", got)
	}
	if pos := f.npcPos(); pos[0] < 105.49 || pos[0] > 105.51 || pos[3] < 4.711 || pos[3] > 4.713 {
		t.Fatalf("击飞后服务端位置应在离玩家 5.5m 处、朝向是落定后的（飞行朝向 + π）: %v", pos)
	}
	if buffs := f.s.buffsOf(playerHandle(f.pl)); len(buffs) != 0 {
		t.Fatalf("收招后玩家不应再带自身 buff: %+v", buffs)
	}
}

// 三段控制的第一段（2026-12-14 用户定）：首击击晕一直晕到第 2 拍拉进。首拍 333ms、第 2 拍 6000ms，
// 首拍的击晕写 6000ms——4.4 秒（官服的 4000 在这里早到期：735.450 期满、736.200 怪已开始出手）和 5.9 秒
// 怪都还晕着、还停着手、State 还是 hurt_stun_2；第 2 拍落在晕着的时候，载体重挂是官服 738.115 的形
// （摘 41 → 挂 41），受控不中断、State 不重推；之后（第 3 拍在官服是 7000ms、第 2 拍后 1.0 秒）还晕着，满 4000ms 才到期。
func TestQuestStunLastsUntilPull(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "9000"})
	f.giveSP(44)
	f.fighting()
	f.s.handleItemSkillCast(f.pl, itemCastMessage("skill_musejuben_4"))
	f.take()
	def, _ := f.s.skillDefinition(f.pl, "skill_musejuben_4")
	st := &f.pl.combat
	st.mu.Lock()
	st.castSeq++ // 受理时登记的命中 / 收招定时器作废：各拍由本用例直接驱动
	seq := st.castSeq
	st.mu.Unlock()
	cast := skillCast{skill: def.ID, item: true, x: 100, y: 5, z: 200, orient: 1.571}
	stunned := func(at string) {
		t.Helper()
		if !f.s.npcControlled(f.monster, "stun") || !npcFrozen(f.monster) || npcStateShown(f.monster) != "hurt_stun_2" {
			t.Fatalf("%s 怪应还晕着: 受控=%v 停手=%v State=%q", at, f.s.npcControlled(f.monster, "stun"),
				npcFrozen(f.monster), npcStateShown(f.monster))
		}
	}
	f.s.resolveSkillHit(f.pl, def, cast, pushPullPlan(), 1, seq)
	f.take()
	f.pump(4400 * time.Millisecond)
	f.take()
	stunned("4.4 秒")
	f.pump(1500 * time.Millisecond)
	f.take()
	stunned("5.9 秒")

	// 第 2 拍（6000ms）：载体已在身 → 摘 41 → 挂 41；State 没变不重推；拉进照发。
	f.s.resolveSkillHit(f.pl, def, cast, pushPullPlan(), 2, seq)
	got := wantText(combatText(f.s, f.pl, f.monster, f.take()))
	for _, want := range []string{
		"m169(i:1,s:buf_skill_musejuben_41,npc,me,s:test_monster,s:,i:T64,i:134225921) | " +
			"m169(i:0,s:buf_skill_musejuben_41,npc,me,s:test_monster,s:,i:T64,i:134225921)",
		"m24(npc,i:56) | m24(npc,i:78,me,s:,s:,i:1,f:100000000.000)",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("第 2 拍落在晕着的时候，载体重挂应先摘后挂:\n got: %s\nwant 含: %s", got, want)
		}
	}
	if strings.Contains(got, "npc:State=") {
		t.Fatalf("载体重挂不该动 State（官服 738.115 没有 State 帧）: %s", got)
	}
	// 第 2 拍重挂的击晕与第 3 拍无关（第 3 拍在官服是 7000ms、第 2 拍后 1.0 秒，由别的用例驱动）：到 7.8 秒还晕着，
	// 满 4000ms（9.9 秒）才期满。⚠️ 这一拨别跨过 7.9 秒：5.9 秒那拍之前排下的脱战归位检查（名义 7.0 秒）
	// 按处理时刻算，晚到 2 秒会把怪当成「久未交手」脱战归位、连载体一起清掉（夹具时钟的假象，真机按点到）。
	f.pump(1900 * time.Millisecond)
	f.take()
	stunned("7.8 秒")
	// 8.8 秒：第 2 拍重挂的 4000ms 要到 9.9 秒才满；首拍那 6000ms 的旧到期时刻（6.0 秒）已被重挂作废。
	if frames := strings.Join(f.pump(1000*time.Millisecond), " | "); frames != "" {
		t.Fatalf("9.9 秒之前击晕不该到期: %s", frames)
	}
	stunned("8.8 秒")
	// 过了 9.9 秒：摘载体、复位 State、接回决策循环。
	frames := strings.Join(f.pump(1200*time.Millisecond), " | ")
	if !strings.Contains(frames, "m169(i:1,s:buf_skill_musejuben_41,npc,me,s:test_monster,s:,i:T64,i:134225921)") ||
		!strings.Contains(frames, "npc:State=") {
		t.Fatalf("击晕期满应摘载体、复位 State: %s", frames)
	}
	if f.s.npcControlled(f.monster, "stun") || npcFrozen(f.monster) {
		t.Fatalf("期满后不该再晕着")
	}
}

// 受击者正在出招时被打断：首击 State="hurt_stun_2" → State="" → CurSkillID=""
// → m189 → m24 56（抓包 731.440 的 350001e3）；出招对象清空，硬直接束时
// 决策循环重新接上。
func TestQuestControlInterruptsCastingNpc(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "9000"})
	f.giveSP(44)
	f.s.handleItemSkillCast(f.pl, itemCastMessage("skill_musejuben_4"))
	f.take()
	def, _ := f.s.skillDefinition(f.pl, "skill_musejuben_4")
	st := &f.pl.combat
	st.mu.Lock()
	seq := st.castSeq
	st.mu.Unlock()
	f.monster.mu.Lock()
	f.monster.cast = &npcCast{skill: def, seq: 7}
	f.monster.mu.Unlock()

	cast := skillCast{skill: def.ID, item: true, x: 100, y: 5, z: 200, orient: 1.571}
	f.s.resolveSkillHit(f.pl, def, cast, pushPullPlan(), 1, seq)
	got := wantText(combatText(f.s, f.pl, f.monster, f.take()))
	want := " | npc:State=hurt_stun_2 | npc:State= | npc:CurSkillID= | m189(npc) | m24(npc,i:56) | " +
		"m169(i:0,s:buf_CS_wd_tjq08,npc,me,s:test_monster,s:,i:T64,i:8201) | m205(me,s:skill_musejuben_4,npc) | " +
		npcHurtFrame("npc", 9000, 7834, 1166, 0) +
		" | me:LastObject=npc | me:AutoSelectObject=npc"
	if !strings.HasSuffix(got, want) {
		t.Fatalf("打断出招的受击者帧序不符:\n got: %s\nwant 尾部: %s", got, want)
	}
	if f.monster.cast != nil {
		t.Fatal("被打断后 NPC 的出招对象应已清空")
	}
}

// npcPos 怪物战斗体的服务端位置快照。
func (f *combatFixture) npcPos() [4]float64 {
	f.monster.mu.Lock()
	defer f.monster.mu.Unlock()
	return f.monster.pos
}

// AllDest 记录与官服逐字节对拍，并核对本实现给开太极拉进发的就是这些记录：
//   - 女号包 757.405 的 0x21 帧：拉进的移动记录、它前一拍留下的停止记录；
//   - 737.174 批里 350000fc 的拉进记录与 738.045 帧里它的到点停止记录（客户端没上报落点）；
//   - 758.248 的 0x21 帧：上报落点之后回的停止记录对；738.481 批里 350001de 的那一对
//     （上报的朝向是负值，回的两条都是折过的）。
func TestAllDestRecordMatchesOfficialBytes(t *testing.T) {
	const moving = "21 03 00 e8 01 00 35 ca 11 00 00 15 fc 88 c2 bc c8 ed 41 85 37 f4 c2 8b 3a 81 40 00 00 00 40 db 0f c9 c0 00 00 80 40 00 00 00 41 02 26 00 00" +
		" 60 01 00 35 c4 11 00 00 e8 f3 88 c2 bc c8 ed 41 37 8b f2 c2 49 f3 5b 40 00 00 00 00 00 00 00 00 9a 99 f9 40 33 33 f3 41 00 00 00 00" +
		" 60 01 00 35 c4 11 00 00 eb 51 89 c2 bc c8 ed 41 3c c2 f3 c2 2d d9 5b 40 00 00 00 40 db 0f c9 c0 00 00 80 40 00 00 00 41 02 26 00 00"
	const stop = "21 02 00 e8 01 00 35 ca 11 00 00 5a 49 8b c2 bc c8 ed 41 3d 0e f6 c2 e6 94 65 3f 00 00 00 00 00 00 00 00 00 00 80 40 00 00 00 41 0a 00 00 00" +
		" e8 01 00 35 ca 11 00 00 5a 49 8b c2 bc c8 ed 41 3d 0e f6 c2 e6 94 65 3f 00 00 00 00 00 00 00 00 00 00 80 40 00 00 00 41 00 06 00 00"
	const fcPull = "21 01 00 fc 00 00 35 d9 11 00 00 fb 39 8e c2 bc c8 ed 41 73 00 f3 c2 2d 52 26 40 00 00 00 40 db 0f c9 c0 00 00 80 40 00 00 00 41 02 26 00 00"
	const fcSettle = "21 01 00 fc 00 00 35 d9 11 00 00 fb 39 8e c2 bc c8 ed 41 73 00 f3 c2 2d 52 26 40 00 00 00 00 00 00 00 00 00 00 80 40 00 00 00 41 00 00 00 00"
	const dePair = "21 02 00 de 01 00 35 4d 12 00 00 26 d0 8d c2 bc c8 ed 41 ed e0 f2 c2 6f 6a 9c 40 00 00 00 00 00 00 00 00 9a 99 f9 40 33 33 f3 41 0a 00 00 00" +
		" de 01 00 35 4d 12 00 00 26 d0 8d c2 bc c8 ed 41 ed e0 f2 c2 6f 6a 9c 40 00 00 00 00 00 00 00 00 9a 99 f9 40 33 33 f3 41 00 06 00 00"
	// 35000160 第 3 拍（击飞形态）：758.474 的记录（转向 +2π：db 0f c9 40）→ 759.047 上报落点 → 759.132 的停止记录对。
	const blastMove = "21 01 00 60 01 00 35 c4 11 00 00 e0 f9 8c c2 bc c8 ed 41 80 ee ff c2 c1 b4 5b 40 00 00 00 41 db 0f c9 40 9a 99 f9 40 33 33 f3 41 02 26 00 00"
	const blastPair = "21 02 00 60 01 00 35 c4 11 00 00 6a 80 8c c2 bc c8 ed 41 6a 59 fe c2 2f 27 95 3e 00 00 00 00 00 00 00 00 9a 99 f9 40 33 33 f3 41 0a 00 00 00" +
		" 60 01 00 35 c4 11 00 00 6a 80 8c c2 bc c8 ed 41 6a 59 fe c2 2f 27 95 3e 00 00 00 00 00 00 00 00 9a 99 f9 40 33 33 f3 41 00 06 00 00"
	// 按布局拆回条目（3 字节头 + 44 字节一条）。
	decode := func(t *testing.T, text string) ([]byte, []entergen.AllDestEntry) {
		t.Helper()
		raw, err := hex.DecodeString(strings.ReplaceAll(text, " ", ""))
		if err != nil {
			t.Fatal(err)
		}
		u32 := func(b []byte) uint32 { return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24 }
		f32 := func(b []byte) float32 { return math.Float32frombits(u32(b)) }
		var entries []entergen.AllDestEntry
		for at := 3; at+44 <= len(raw); at += 44 {
			e := raw[at:]
			entries = append(entries, entergen.AllDestEntry{ObjectID: u32(e), OwnerID: u32(e[4:]),
				DestX: f32(e[8:]), DestY: f32(e[12:]), DestZ: f32(e[16:]), DestOrient: f32(e[20:]),
				Speed: f32(e[24:]), Rotate: f32(e[28:]), Motion2: f32(e[32:]), Motion3: f32(e[36:]), MoveFlags: u32(e[40:])})
		}
		return raw, entries
	}
	f := newCombatFixture(t, 1, nil)
	for name, text := range map[string]string{"拉进移动记录": moving, "上报后的停止记录对": stop, "fc 拉进记录": fcPull,
		"fc 到点停止记录": fcSettle, "de 停止记录对": dePair, "60 击飞记录": blastMove, "60 击飞落点后的停止记录对": blastPair} {
		raw, entries := decode(t, text)
		// 用服务端编码器重编：应逐字节还原官服帧。
		if got := hex.EncodeToString(entergen.ServerAllDestFrame(entries)); got != hex.EncodeToString(raw) {
			t.Fatalf("%s: 重编字节与官服不符\n got %s\nwant %s", name, got, hex.EncodeToString(raw))
		}
	}
	// 本实现这一招用的运动参数与标志位 = 官服记录里的取值（订正行，HitEffect_Override.xml：
	// 一拍一行）。
	rows := f.s.hitEffects().Controls("skill_musejuben_4", 1)
	if len(rows) != 3 {
		t.Fatalf("开太极的订正行 = %+v", rows)
	}
	pull, blast := rows[1].Move, rows[2].Move
	if pull.Speed != 2 || pull.Motion2 != 4 || pull.Motion3 != 8 || pull.MoveFlags != 0x2602 || pull.StopFlags != 0xa ||
		rows[1].Knock != "pull" {
		t.Fatalf("拉进的运动参数与官服记录不符: %+v", rows[1])
	}
	// 第 3 拍是击飞形态，转向 +2π 取行里的 Rotate（官服 758.474 的记录：db 0f c9 40）。
	if blast.Speed != 8 || blast.Motion2 != 7.8 || blast.Motion3 != 30.4 || blast.MoveFlags != 0x2602 || blast.StopFlags != 0xa ||
		rows[2].Knock != "launch" || math.Abs(float64(blast.Rotate)-2*math.Pi) > 0.001 {
		t.Fatalf("击飞的运动参数与官服记录不符: %+v", rows[2])
	}
	// 种类表的击退缺省（ControlKind.xml）用的是同一组标志位。
	push, _ := f.s.hitEffects().Kind("push")
	if push.Move.MoveFlags != 0x2602 || push.Move.StopFlags != 0xa {
		t.Fatalf("击退种类的标志位 = %+v", push.Move)
	}

	of := func(e entergen.AllDestEntry) [4]float64 {
		return [4]float64{float64(e.DestX), float64(e.DestY), float64(e.DestZ), float64(e.DestOrient)}
	}
	// 同一个对象（350001e8）、同一个终点与运动方向：本实现的移动记录 = 官服那一条，
	// 上报落点后回的停止记录对 = 官服那一帧（758.179 上报 → 758.248）。
	_, movingEntries := decode(t, moving)
	_, stopEntries := decode(t, stop)
	f.monster.spawn.ObjectID, f.monster.spawn.OwnerID = movingEntries[0].ObjectID, movingEntries[0].OwnerID
	if got := allDestRecord(f.monster, of(movingEntries[0]), pull.Speed, float32(-2*math.Pi), pull.Motion2, pull.Motion3, pull.MoveFlags); got != movingEntries[0] {
		t.Fatalf("拉进的移动记录与官服不符:\n got %+v\nwant %+v", got, movingEntries[0])
	}
	raw, _ := decode(t, stop)
	if got := hex.EncodeToString(stopRecords(f.monster, of(stopEntries[0]), stopParams(pull, float64(stopEntries[0].DestOrient)))); got != hex.EncodeToString(raw) {
		t.Fatalf("拉进上报后的停止记录对与官服不符:\n got %s\nwant %s", got, hex.EncodeToString(raw))
	}
	// 350000fc（737.174 拉进 → 738.045 到点，中间没有落点上报）：到点的停止记录 = 官服那一条
	// （朝向同它的移动记录——拉进的记录朝向是运动方向；没有朝向列，2026-12-14 复审撤掉了照 FaceType 翻转的列）。
	_, fc := decode(t, fcPull)
	f.monster.spawn.ObjectID, f.monster.spawn.OwnerID = fc[0].ObjectID, fc[0].OwnerID
	if got := allDestRecord(f.monster, of(fc[0]), pull.Speed, float32(-2*math.Pi), pull.Motion2, pull.Motion3, pull.MoveFlags); got != fc[0] {
		t.Fatalf("fc 的拉进记录与官服不符:\n got %+v\nwant %+v", got, fc[0])
	}
	raw, _ = decode(t, fcSettle)
	if got := hex.EncodeToString(settleRecord(f.monster, of(fc[0]), stopParams(pull, float64(fc[0].DestOrient)))); got != hex.EncodeToString(raw) {
		t.Fatalf("fc 到点的停止记录与官服不符:\n got %s\nwant %s", got, hex.EncodeToString(raw))
	}
	// 350001de：738.466 上报落点（位置原样、朝向 −1.395），那时它在震开途中（7.8 / 30.4）；
	// 回的停止记录对两条的朝向都是 4.89（折到 [0, 2π)）。
	raw, _ = decode(t, dePair)
	f.monster.spawn.ObjectID, f.monster.spawn.OwnerID = 0x350001de, 0x124d
	uploaded := [4]float64{-70.90654, 29.723015, -121.43931, -1.3951931}
	if got := hex.EncodeToString(stopRecords(f.monster, uploaded, stopParams(blast, float64(uploaded[3])))); got != hex.EncodeToString(raw) {
		t.Fatalf("de 上报后的停止记录对与官服不符:\n got %s\nwant %s", got, hex.EncodeToString(raw))
	}
	// 35000160：第 3 拍击飞形态的记录 = 官服那一条（速度 8、转向 +2π、7.8 / 30.4、标志 0x2602）；
	// 客户端上报落点（朝向 0.29）之后回的是停止记录对——NPC 吃击飞不发落地三条（那是真人受击者的形，
	// 2026-12-14 订正 v1.7）。
	_, blastEntries := decode(t, blastMove)
	f.monster.spawn.ObjectID, f.monster.spawn.OwnerID = blastEntries[0].ObjectID, blastEntries[0].OwnerID
	if got := allDestRecord(f.monster, of(blastEntries[0]), blast.Speed, knockRotate(blast), blast.Motion2, blast.Motion3, blast.MoveFlags); got != blastEntries[0] {
		t.Fatalf("60 击飞的移动记录与官服不符:\n got %+v\nwant %+v", got, blastEntries[0])
	}
	raw, blastStop := decode(t, blastPair)
	if got := hex.EncodeToString(stopRecords(f.monster, of(blastStop[0]), stopParams(blast, float64(blastStop[0].DestOrient)))); got != hex.EncodeToString(raw) {
		t.Fatalf("60 击飞落点后的停止记录对与官服不符:\n got %s\nwant %s", got, hex.EncodeToString(raw))
	}
}

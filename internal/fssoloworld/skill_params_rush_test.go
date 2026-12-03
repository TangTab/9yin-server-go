package fssoloworld

// skill_params_rush_test.go 自动选中目标 + 技能参数（消耗 / 冷却 / 射程 / 冲锋 / HitCount）
// View40 参数面与运行时结算 + 冲锋配置距离/动作/加成/空中档/点地冲锋/AOI 广播回归测试。

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

func castGroundMessage(skill string, x, y, z, orient, gx, gy, gz float32) entergen.CustomInbound {
	return entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: clientCustomUseSkill},
		{Type: 6, Text: skill},
		{Type: 4, Float32: x}, {Type: 4, Float32: y}, {Type: 4, Float32: z}, {Type: 4, Float32: orient},
		{Type: 4, Float32: gx}, {Type: 4, Float32: gy}, {Type: 4, Float32: gz},
		{Type: 6, Text: ""},
	}}
}

func spawnCombatMonster(s *Server, scene string, objectID uint32, x, y, z float32, maxLife string) *npcFighter {
	catalog := s.sceneNPCCatalog(scene)
	spawn := npcfeed.Spawn{
		ObjectID: objectID, OwnerID: 0x1000, X: x, Y: y, Z: z,
		ConfigID: "test_monster", Script: "AttackNpc", Template: map[string]string{},
		Combat: &npcfeed.CombatRow{ID: "test", Attrs: map[string]string{
			"MaxLife": maxLife, "Level": "5", "MeleeWeaponDamageBase": "10",
			"MeleeWeaponDamageRand": "10", "Dodge": "3", "PhysicsAttackHit": "50",
		}},
	}
	catalog.combatMu.Lock()
	catalog.spawns = append(catalog.spawns, spawn)
	catalog.combatMu.Unlock()
	return s.fighterFor(scene, spawn)
}

// TestCombatAutoSelectOnPlayerSkillHit 主动释放非锁定技打中目标且当前未选中时自动选中；
// 已有选中目标（含待拾取死亡尸体）时绝不切换选中；锁定技不触发自动选中；一击致死不选中尸体；
// 尸体移除（0x0E）清选中后再次非锁定命中新活怪才重新自动选中。
func TestCombatAutoSelectOnPlayerSkillHit(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "400"})
	second := spawnCombatMonster(f.s, f.scene, 0x0E000101, 102, 5, 200, "400")
	key1 := uint64(f.monster.spawn.ObjectID) | uint64(f.monster.spawn.OwnerID)<<32
	key2 := uint64(second.spawn.ObjectID) | uint64(second.spawn.OwnerID)<<32

	f.s.handleSkillCast(f.pl, castMessage(areaSkill, 100, 5, 200, 1.571, nil, 0, 0, 0))
	f.take()
	got := strings.Join(f.pump(1280*time.Millisecond), " | ")
	if !strings.Contains(got, "me:LastObject=npc") || !strings.Contains(got, "me:AutoSelectObject=npc") {
		t.Fatalf("首次非锁定技命中应自动选中第 1 只活怪: %s", got)
	}
	f.pl.combat.mu.Lock()
	sel := f.pl.combat.selected
	f.pl.combat.mu.Unlock()
	if sel != key1 {
		t.Fatalf("combat.selected = %#x, want %#x", sel, key1)
	}

	// 已选中目标（即便原目标死亡留尸待拾取）时再次打中第 2 只怪：绝不切换选中。
	f.monster.mu.Lock()
	killNpcLocked(f.monster, combatNow())
	deathSeq := f.monster.deathSeq
	f.monster.mu.Unlock()
	f.pump(3200 * time.Millisecond)
	f.s.handleSkillCast(f.pl, castMessage(areaSkill, 100, 5, 200, 1.571, nil, 0, 0, 0))
	f.take()
	got = strings.Join(f.pump(1280*time.Millisecond), " | ")
	if strings.Contains(got, "LastObject=") || strings.Contains(got, "AutoSelectObject=") {
		t.Fatalf("已有选中目标时不应自动切换选中: %s", got)
	}
	f.pl.combat.mu.Lock()
	sel = f.pl.combat.selected
	f.pl.combat.mu.Unlock()
	if sel != key1 {
		t.Fatalf("原选中目标不应被切换: got %#x, want %#x", sel, key1)
	}

	// 尸体消失（npcCorpseRemove 发 0x0E 并清选中）后再命中第 2 只活怪 → 自动选中第 2 只。
	f.pl.npcMu.Lock()
	f.pl.npcVisible = map[uint32]bool{f.monster.spawn.ObjectID: true}
	f.pl.npcMu.Unlock()
	f.s.npcCorpseRemove(f.monster, deathSeq)
	f.take()
	f.pump(3200 * time.Millisecond)
	f.s.handleSkillCast(f.pl, castMessage(areaSkill, 100, 5, 200, 1.571, nil, 0, 0, 0))
	f.take()
	got = strings.Join(f.pump(1280*time.Millisecond), " | ")
	wantObj := fmt.Sprintf("o:%d/%d", second.spawn.ObjectID, second.spawn.OwnerID)
	if !strings.Contains(got, "me:LastObject="+wantObj) || !strings.Contains(got, "me:AutoSelectObject="+wantObj) {
		t.Fatalf("无选中态后再命中应自动选中新目标 %s: %s", wantObj, got)
	}
	f.pl.combat.mu.Lock()
	sel = f.pl.combat.selected
	f.pl.combat.mu.Unlock()
	if sel != key2 {
		t.Fatalf("自动选中后 combat.selected = %#x, want %#x", sel, key2)
	}

	// 锁定技命中不走非锁定自动选靶。
	fLock := newCombatFixture(t, 1, map[string]string{"MaxLife": "400"})
	lockDef, _ := fLock.s.skillDefinition(fLock.pl, rushSkill)
	fLock.pl.combat.mu.Lock()
	fLock.pl.combat.curSkill, fLock.pl.combat.castSeq = lockDef.ID, 1
	fLock.pl.combat.selected = 0
	fLock.pl.combat.mu.Unlock()
	lockCast := skillCast{skill: lockDef.ID, x: 100, y: 5, z: 200, orient: 1.571,
		targetID: fLock.monster.spawn.ObjectID, targetOwner: fLock.monster.spawn.OwnerID, hasTarget: true}
	fLock.s.resolveSkillHit(fLock.pl, lockDef, lockCast, hitPlan{times: []time.Duration{0}, hurt: 1}, 1, 1)
	lockText := strings.Join(combatText(fLock.s, fLock.pl, fLock.monster, fLock.take()), " | ")
	if strings.Contains(lockText, "me:LastObject=") || strings.Contains(lockText, "me:AutoSelectObject=") {
		t.Fatalf("锁定技不应触发非锁定技自动选中: %s", lockText)
	}

	// 一击致死不自动选中尸体。
	f2 := newCombatFixture(t, 1, map[string]string{"MaxLife": "1"})
	f2.s.handleSkillCast(f2.pl, castMessage(areaSkill, 100, 5, 200, 1.571, nil, 0, 0, 0))
	f2.take()
	got = strings.Join(f2.pump(1280*time.Millisecond), " | ")
	if strings.Contains(got, "me:LastObject=") || strings.Contains(got, "me:AutoSelectObject=") {
		t.Fatalf("一击致死不应选中已死亡尸体: %s", got)
	}
}

// TestCombatAutoSelectOnNpcAttacksPlayer 目标攻击玩家：进入战斗/起手不自动选中，
// 真正被攻击命中结算（npcResolveHit）后才自动选中；已有选中目标时绝不切换选中，
// 取消选中后被另一目标攻击才自动选中新攻击者。
func TestCombatAutoSelectOnNpcAttacksPlayer(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "400"})
	t.Setenv("NINEYIN_NPC_AI", "on")
	second := spawnCombatMonster(f.s, f.scene, 0x0E000101, 101.5, 5, 200, "400")
	key1 := uint64(f.monster.spawn.ObjectID) | uint64(f.monster.spawn.OwnerID)<<32
	key2 := uint64(second.spawn.ObjectID) | uint64(second.spawn.OwnerID)<<32

	// 怪物 1 进战斗起手（npcThink）：尚未打到玩家，不应自动选中。
	f.s.npcWake(f.monster, persistKey(f.pl.Conn1, f.pl.Conn2))
	got := strings.Join(f.pump(npcReactDelay), " | ")
	if strings.Contains(got, "me:LastObject=") || strings.Contains(got, "me:AutoSelectObject=") {
		t.Fatalf("怪物刚起手（未命中玩家）不应自动选中: %s", got)
	}
	f.pl.combat.mu.Lock()
	sel := f.pl.combat.selected
	f.pl.combat.mu.Unlock()
	if sel != 0 {
		t.Fatalf("起手阶段不应改写 selected: got %#x, want 0", sel)
	}

	// 怪物 1 攻击结算（HitTime=1000ms，玩家被攻击后）：自动选中怪物 1。
	got = strings.Join(f.pump(1000*time.Millisecond), " | ")
	if !strings.Contains(got, "me:LastObject=npc") || !strings.Contains(got, "me:AutoSelectObject=npc") {
		t.Fatalf("玩家被攻击后应自动选中攻击者: %s", got)
	}
	f.pl.combat.mu.Lock()
	sel = f.pl.combat.selected
	f.pl.combat.mu.Unlock()
	if sel != key1 {
		t.Fatalf("自动选中后 combat.selected = %#x, want %#x", sel, key1)
	}

	// 玩家已有选中目标（即便原目标已死留尸）：怪物 2 攻击玩家绝不切换选中。
	f.monster.mu.Lock()
	killNpcLocked(f.monster, combatNow())
	f.monster.mu.Unlock()
	f.s.npcWake(second, persistKey(f.pl.Conn1, f.pl.Conn2))
	got = strings.Join(f.pump(npcReactDelay+1000*time.Millisecond), " | ")
	if strings.Contains(got, "me:LastObject=") || strings.Contains(got, "me:AutoSelectObject=") {
		t.Fatalf("已有选中目标时其它目标攻击不得切换选中: %s", got)
	}
	f.pl.combat.mu.Lock()
	sel = f.pl.combat.selected
	f.pl.combat.mu.Unlock()
	if sel != key1 {
		t.Fatalf("原选中目标不应被切换: got %#x, want %#x", sel, key1)
	}

	// 玩家主动取消选中（selected=0）后，怪物 2 下一轮攻击命中 → 自动选中怪物 2。
	f.pl.combat.mu.Lock()
	f.pl.combat.selected = 0
	f.pl.combat.mu.Unlock()
	got = strings.Join(f.pump(npcAttackPeriod+1000*time.Millisecond), " | ")
	wantObj := fmt.Sprintf("o:%d/%d", second.spawn.ObjectID, second.spawn.OwnerID)
	if !strings.Contains(got, "me:LastObject="+wantObj) || !strings.Contains(got, "me:AutoSelectObject="+wantObj) {
		t.Fatalf("取消选中后被怪物 2 攻击应自动选中 %s: %s", wantObj, got)
	}
	f.pl.combat.mu.Lock()
	sel = f.pl.combat.selected
	f.pl.combat.mu.Unlock()
	if sel != key2 {
		t.Fatalf("选中后 combat.selected = %#x, want %#x", sel, key2)
	}
}

// TestSendSelectTargetUsesPlayerWireIdent sendSelectTargetFrames 按玩家真实 wireIdent 编码。
func TestSendSelectTargetUsesPlayerWireIdent(t *testing.T) {
	f := newSkillFixture(t)
	f.pl.setWireIdent(wireIdent{objectID: 42, ownerID: 99})
	f.s.sendSelectTargetFrames(f.pl, 123, 456)
	frames := f.take()
	if len(frames) != 2 {
		t.Fatalf("选中双帧数量 = %d, want 2", len(frames))
	}
	for i, frame := range frames {
		if len(frame) < 10 || frame[0] != 0x10 {
			t.Fatalf("帧 #%d 形态异常: % x", i, frame)
		}
		gotObj := binary.LittleEndian.Uint32(frame[2:6])
		gotOwn := binary.LittleEndian.Uint32(frame[6:10])
		if gotObj != 42 || gotOwn != 99 {
			t.Errorf("帧 #%d ident = (%d,%d), want (42,99)", i, gotObj, gotOwn)
		}
	}
}

// TestSkillParamResetToConfiguredBase 消耗 / 冷却 / 射程 / 范围 / 冲锋距离加成下发 View40，
// 摘除后按该行技能配置基值复位（不误复位为 0），且 Byte 型百分比消耗不被钳成 1。
func TestSkillParamResetToConfiguredBase(t *testing.T) {
	f := newCombatFixture(t, 1, nil)
	s, pl := f.s, f.pl
	def, ok := s.skillDefinition(pl, areaSkill)
	if !ok {
		t.Fatalf("技能 %s 定义缺席", areaSkill)
	}
	installSkillPacks(t, s, fmt.Sprintf("[92001]\n"+
		"r=%s,AConsumeMP,-1,0\n"+
		"r=%s,CoolDownTime,-1000,0\n"+
		"r=%s,TargetShapePara2,5,0\n"+
		"r=%s,HitShapePara2,2,0\n"+
		"r=%s,GRushRange,10,0\n"+
		"r=%s,PConsumeMP,25,0\n",
		areaSkill, areaSkill, areaSkill, areaSkill, areaSkill, areaSkill))
	pl.roleState.Skills = skillRows(areaSkill)
	s.markSkillParamsSynced(pl)

	// 穿上装备：下发生效值。
	pl.roleState.Equips = []rolestate.EquipItem{skillEquip("92001")}
	wantApplied := []entergen.SkillParam{
		{Row: 1, Param: "AConsumeMP", Value: float64(max(def.Consume.MP-1, 0))},
		{Row: 1, Param: "PConsumeMP", Value: 25},
		{Row: 1, Param: "TargetShapePara2", Value: def.TargetShape.Para2 + 5},
		{Row: 1, Param: "HitShapePara2", Value: def.HitShape.Para2 + 2},
		{Row: 1, Param: "CoolDownTime", Value: float64(max(def.CoolDownMS-1000, 0))},
		{Row: 1, Param: "GRushRange", Value: 10},
	}
	sameParams(t, s.skillParamValues(&pl.roleState), wantApplied)
	gotDelta := s.skillParamDeltaFrames(pl)
	wantFrames, err := entergen.SkillParamFrames(wantApplied)
	if err != nil {
		t.Fatal(err)
	}
	if len(gotDelta) != len(wantFrames) {
		t.Fatalf("穿戴差分帧数 = %d, want %d", len(gotDelta), len(wantFrames))
	}
	// 核实 PConsumeMP（WireByte）末字节 = 25，而非被 ChangeProperty 钳成 1。
	pcmpIdx := clientdata.MustPlayerProperty("PConsumeMP").Index
	foundPCMP := false
	for _, fr := range gotDelta {
		if len(fr) == 15 && binary.LittleEndian.Uint16(fr[12:14]) == pcmpIdx {
			foundPCMP = true
			if fr[14] != 25 {
				t.Fatalf("PConsumeMP Byte 值 = %d, want 25", fr[14])
			}
		}
	}
	if !foundPCMP {
		t.Fatal("差分中缺少 PConsumeMP 帧")
	}

	// 脱下装备：全部复位到配置基值（如 CoolDownTime=def.CoolDownMS，而非 0）。
	pl.roleState.Equips = nil
	gotReset := s.skillParamDeltaFrames(pl)
	wantReset, err := entergen.SkillParamFrames([]entergen.SkillParam{
		{Row: 1, Param: "AConsumeMP", Value: float64(def.Consume.MP)},
		{Row: 1, Param: "PConsumeMP", Value: def.Consume.PercentMP},
		{Row: 1, Param: "TargetShapePara2", Value: def.TargetShape.Para2},
		{Row: 1, Param: "HitShapePara2", Value: def.HitShape.Para2},
		{Row: 1, Param: "CoolDownTime", Value: float64(def.CoolDownMS)},
		{Row: 1, Param: "GRushRange", Value: 0},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(gotReset) != len(wantReset) {
		t.Fatalf("复位差分帧数 = %d, want %d", len(gotReset), len(wantReset))
	}
	for i := range wantReset {
		if !bytes.Equal(gotReset[i], wantReset[i]) {
			t.Errorf("复位帧 #%d = % x, want % x", i, gotReset[i], wantReset[i])
		}
	}
}

// TestSkillConsumeModifiersAndGates 消耗参数（AConsumeMP/SP/HP、mode 1 百分比、面板 MPConsumeMul，
// 以及冲锋授予时的 SP/HP 校验与扣除）。
func TestSkillConsumeModifiersAndGates(t *testing.T) {
	f := newCombatFixture(t, 1, nil)
	s, pl := f.s, f.pl
	installSkillPacks(t, s, fmt.Sprintf("[92101]\n"+
		"r=%s,AConsumeMP,-50,1\n"+
		"r=%s,AConsumeHP,10,0\n"+
		"r=%s,AConsumeSP,5,0\n",
		areaSkill, areaSkill, rushSkill))
	pl.roleState.Equips = []rolestate.EquipItem{skillEquip("92101")}
	pl.panel = nil

	// areaSkill 原 MP=3 → -50% 折算 2，另加 AConsumeHP=10。
	def, ok := s.skillDefinition(pl, areaSkill)
	if !ok {
		t.Fatal("定义缺席")
	}
	if def.Consume.MP != 2 || def.Consume.HP != 10 {
		t.Fatalf("消耗修改后 = MP:%d HP:%d, want MP:2 HP:10", def.Consume.MP, def.Consume.HP)
	}
	// HP 仅剩 10（<= hpCost 10）：拒 9020，防自杀。
	pl.combat.mu.Lock()
	s.ensureLiveLocked(&pl.combat, pl)
	pl.combat.live.hp = 10
	pl.combat.mu.Unlock()
	s.handleSkillCast(pl, castMessage(areaSkill, 100, 5, 200, 1, nil, 0, 0, 0))
	f.assertFrames(t, f.take(), "m707(i:9020)")

	// HP 充足（50）：受理并扣 MP=2、HP=10。
	pl.combat.mu.Lock()
	pl.combat.live.hp = 50
	pl.combat.mu.Unlock()
	s.handleSkillCast(pl, castMessage(areaSkill, 100, 5, 200, 1, nil, 0, 0, 0))
	text := strings.Join(describeFrames(t, f.take(), f.origin), " | ")
	if !strings.Contains(text, "MP=53") || !strings.Contains(text, "HP=40") {
		t.Fatalf("应扣生效 MP=2(→53) 与 HP=10(→40): %s", text)
	}
	f.finish()

	// 面板 MPConsumeMul = -0.5：生效 MP 再减半（2 → 1）。
	pl.panel = map[string]float64{"MPConsumeMul": -0.5}
	def, _ = s.skillDefinition(pl, areaSkill)
	if def.Consume.MP != 1 {
		t.Fatalf("叠 MPConsumeMul=-0.5 后 MP = %d, want 1", def.Consume.MP)
	}
	pl.panel = nil

	// 冲锋授予时校验并扣除 AConsumeSP=5：暂存阶段怒气够（先设 5），进带前被扣到 0 → 授予时拒 9022 并清暂存。
	target := testTarget
	pl.combat.mu.Lock()
	pl.combat.live.sp = 5
	pl.combat.mu.Unlock()
	f.advance(4 * time.Second)
	s.handleSkillCast(pl, castMessage(rushSkill, 100, 5, 200, 1, &target, 106, 5, 200))
	f.take()
	pl.combat.mu.Lock()
	pl.combat.live.sp = 2 // 进带前战意不足 5
	pl.combat.mu.Unlock()
	s.handleRushApproach(pl, moveMessage(220, 104.5, 5, 200, 0, nil))
	f.assertFrames(t, f.take(), "CurSkillID= | m26() | PauseSkill= | m707(i:9022)")
}

// TestSkillCooldownModifiersAndIgnoreFlags 冷却缩短（skillpack CoolDownTime、面板 CoolDownTimeMul）
// 与 IgnorCoolDown / NotPubCoolDown 标志。
func TestSkillCooldownModifiersAndIgnoreFlags(t *testing.T) {
	f := newCombatFixture(t, 1, nil)
	s, pl := f.s, f.pl
	installSkillPacks(t, s, fmt.Sprintf("[92201]\nr=%s,CoolDownTime,-2000,0\n[92202]\nr=%s,IgnorCoolDown,1,0\n",
		areaSkill, areaSkill))
	pl.roleState.Equips = []rolestate.EquipItem{skillEquip("92201")}
	pl.panel = nil

	// areaSkill 原 CD 3000ms → 减 2000ms 后 = 1000ms。
	s.handleSkillCast(pl, castMessage(areaSkill, 100, 5, 200, 1, nil, 0, 0, 0))
	text := strings.Join(describeFrames(t, f.take(), f.origin), " | ")
	if !strings.Contains(text, "+1000ms") {
		t.Fatalf("冷却缩短后个人 CD 应为 1000ms: %s", text)
	}
	f.finish()
	f.advance(1100 * time.Millisecond)
	s.handleSkillCast(pl, castMessage(areaSkill, 100, 5, 200, 1, nil, 0, 0, 0))
	if frames := f.take(); len(frames) == 0 {
		t.Fatal("1100ms 后缩短至 1000ms 的技能应已转好并受理")
	}
	f.finish()

	// 面板 CoolDownTimeMul = -0.5：1000ms → 500ms。
	pl.panel = map[string]float64{"CoolDownTimeMul": -0.5}
	def, _ := s.skillDefinition(pl, areaSkill)
	if def.CoolDownMS != 500 {
		t.Fatalf("CoolDownTimeMul=-0.5 后 CD = %d, want 500", def.CoolDownMS)
	}
	pl.panel = nil

	// IgnorCoolDown=1：在个人冷却期内依然放行。
	pl.roleState.Equips = []rolestate.EquipItem{skillEquip("92202")}
	s.handleSkillCast(pl, castMessage(areaSkill, 100, 5, 200, 1, nil, 0, 0, 0))
	if frames := f.take(); len(frames) == 0 {
		t.Fatal("IgnorCoolDown=1 应无视个人冷却放行")
	}

	// NotPubCoolDown=1：跳过公共冷却行写入与跨套路拦截。
	nowMS := filetimeMS(combatNow())
	rows := []cooldownRow{{category: cooldownSharedCategory, start: nowMS, end: nowMS + 7000, team: 50124}}
	d := skilldata.Definition{ID: "x", TaoLu: "other", CoolDownTeam: 50185, PublicCoolDownMS: 7000, CoolEffectType: 1, NotPubCoolDown: true}
	if reason := cooldownGate(rows, "taolu_a", d, nowMS); reason != "" {
		t.Fatalf("NotPubCoolDown 应跳过跨套路公共冷却，got %q", reason)
	}
	if _, ok := publicCooldownRow(d, nowMS); ok {
		t.Fatal("NotPubCoolDown 不应生成公共冷却行")
	}
}

// TestSkillRangeAndHitCountModifiers 射程 / 范围（TargetShapePara1/2、HitShapePara2）
// 与 HitCount（范围最大影响人数）参数修改并生效于施放与索敌。
func TestSkillRangeAndHitCountModifiers(t *testing.T) {
	f := newCombatFixture(t, 6, map[string]string{"MaxLife": "400"}) // 距玩家 6m（超出普攻 2m 与 areaSkill 5m）
	s, pl := f.s, f.pl
	target := f.target()

	// 普攻射程默认 2m：6m 处超距被拒 m24[80]。
	s.handleSkillCast(pl, castMessage(basicAttack, 100, 5, 200, 1.571, target, 106, 5, 200))
	if text := strings.Join(describeFrames(t, f.take(), f.origin), " | "); !strings.Contains(text, "m24(") || !strings.Contains(text, ",i:80,") {
		t.Fatalf("未扩程前 6m 应超距拒绝: %s", text)
	}

	// skillpack TargetShapePara2 +5m（2m → 7m）：6m 处受理。
	installSkillPacks(t, s, fmt.Sprintf("[92301]\nr=%s,TargetShapePara2,5,0\n"+
		"[92303]\nr=%s,HitShapePara2,10,0\nr=%s,HitCount,-9,0\n"+
		"[92304]\nr=%s,HitShapePara2,10,0\nr=%s,HitCount,5,0\n",
		basicAttack, areaSkill, areaSkill, areaSkill, areaSkill))
	pl.roleState.Equips = []rolestate.EquipItem{skillEquip("92301")}
	s.handleSkillCast(pl, castMessage(basicAttack, 100, 5, 200, 1.571, target, 106, 5, 200))
	if text := strings.Join(describeFrames(t, f.take(), f.origin), " | "); !strings.Contains(text, "CurSkillID="+basicAttack) {
		t.Fatalf("TargetShapePara2 +5m 后 6m 应受理: %s", text)
	}
	f.finish()

	// TargetShape.Kind=1 最小射程 TargetShapePara1=8m：6m 处被拒 9040（太近）。
	ringDef, _ := s.skillDefinition(pl, basicAttack)
	ringDef.TargetShape = skilldata.Shape{Kind: 1, Para1: 8, Para2: 15}
	ringDef.CastRange = 15
	f.advance(3 * time.Second)
	ringCast, _ := parseSkillCast(castMessage(basicAttack, 100, 5, 200, 1.571, target, 106, 5, 200).Values)
	ringFrames, _ := s.planSkillCast(pl, ringDef, ringCast)
	f.assertFrames(t, ringFrames, "cd-行0 | cd-行1 | m707(i:9040)")

	// HitShapePara2 扩范围 + HitCount 控最大人数：场景内摆 3 只 6~8.5m 外怪。
	spawnCombatMonster(s, f.scene, 0x0E000101, 108, 5, 200, "400")
	spawnCombatMonster(s, f.scene, 0x0E000102, 108.5, 5, 200, "400")
	// 未扩范围前：6~8.5m 均在 areaSkill 默认范围（5m）外 → 0 目标。
	pl.roleState.Equips = nil
	baseDef, _ := s.skillDefinition(pl, areaSkill)
	if got := len(s.skillTargets(pl, baseDef, skillCast{skill: areaSkill})); got != 0 {
		t.Fatalf("未扩范围前 6~8.5m 应命中 0 只怪，got %d", got)
	}
	// 扩范围 +10m 且 HitCount 降到 1（原 10 − 9 = 1）：只命中 1 只。
	pl.roleState.Equips = []rolestate.EquipItem{skillEquip("92303")}
	cap1Def, _ := s.skillDefinition(pl, areaSkill)
	if cap1Def.HitCount != 1 {
		t.Fatalf("HitCount 修改后 = %d, want 1", cap1Def.HitCount)
	}
	if got := len(s.skillTargets(pl, cap1Def, skillCast{skill: areaSkill})); got != 1 {
		t.Fatalf("HitCount=1 应限命中 1 只怪，got %d", got)
	}
	// 扩范围 +10m 且 HitCount +5（10 + 5 = 15）：3 只全命中。
	pl.roleState.Equips = []rolestate.EquipItem{skillEquip("92304")}
	capAllDef, _ := s.skillDefinition(pl, areaSkill)
	if capAllDef.HitCount != baseDef.HitCount+5 {
		t.Fatalf("HitCount = %d, want %d", capAllDef.HitCount, baseDef.HitCount+5)
	}
	if got := len(s.skillTargets(pl, capAllDef, skillCast{skill: areaSkill})); got != 3 {
		t.Fatalf("HitCount 充足应命中全部 3 只怪，got %d", got)
	}
}

// TestSkillRushRangeConfigAndBonuses 冲锋距离配置驱动：rush_range.ini 基准 +
// skill_static.RushRange + 面板 GRushRangeAdd/ARushRangeAdd + skillpack GRushRange/ARushRange。
func TestSkillRushRangeConfigAndBonuses(t *testing.T) {
	f := newSkillFixture(t)
	s, pl := f.s, f.pl

	baseDef, ok := s.skillDefinition(pl, rushSkill)
	if !ok {
		t.Fatal("冲锋技定义缺席")
	}
	if got := s.rushBandRange(pl, baseDef, rushTierGround); got != 6.5 {
		t.Fatalf("默认地面冲锋距离 = %.2f, want 6.5", got)
	}
	if got := s.rushBandRange(pl, baseDef, rushTierAir); got != 14.5 {
		t.Fatalf("默认空中冲锋距离 = %.2f, want 14.5", got)
	}

	// 1. skill_static.RushRange=20：18m 进带授予，21m 不授予。
	longDef := baseDef
	longDef.RushRange = 20
	if got := s.rushBandRange(pl, longDef, rushTierGround); got != 20 {
		t.Fatalf("RushRange=20 地面冲锋距离 = %.2f, want 20", got)
	}
	if got := s.rushBandRange(pl, longDef, rushTierAir); got != 20 {
		t.Fatalf("RushRange=20 空中冲锋距离 = %.2f, want 20", got)
	}

	// 2. 面板 GRushRangeAdd 加成 +10（1.5 → 11.5）：6.5 + 10 = 16.5m。
	pl.panel = map[string]float64{"GRushRangeAdd": 11.5, "ARushRangeAdd": 16.5}
	if got := s.rushBandRange(pl, baseDef, rushTierGround); got != 16.5 {
		t.Fatalf("面板 +10m 地面冲锋距离 = %.2f, want 16.5", got)
	}
	if got := s.rushBandRange(pl, baseDef, rushTierAir); got != 24.5 {
		t.Fatalf("面板 +10m 空中冲锋距离 = %.2f, want 24.5", got)
	}

	// 面板减益压到 ≤0：禁用冲锋。
	pl.panel = map[string]float64{"GRushRangeAdd": -20}
	if got := s.rushBandRange(pl, baseDef, rushTierGround); got != 0 {
		t.Fatalf("面板负加成应钳到 0，got %.2f", got)
	}
	pl.panel = nil

	// 3. skillpack GRushRange +10m：在 15m 上报即进带授予 c61（原 6.5m 不授予）。
	installSkillPacks(t, s, fmt.Sprintf("[92401]\nr=%s,GRushRange,10,0\nr=%s,ARushRange,10,0\n", rushSkill, rushSkill))
	pl.roleState.Equips = []rolestate.EquipItem{skillEquip("92401")}
	target := testTarget
	s.handleSkillCast(pl, castMessage(rushSkill, 100, 5, 200, 1, &target, 120, 5, 200))
	f.take()
	// 距目标 18m（> 16.5m）：不授予。
	s.handleRushApproach(pl, moveMessage(220, 102, 5, 200, 0, nil))
	if got := f.take(); len(got) != 0 {
		t.Fatalf("18m 超 16.5m 不应授予 c61: %v", describeFrames(t, got, f.origin))
	}
	// 距目标 15m（<= 16.5m）：进带授予 c61。
	s.handleRushApproach(pl, moveMessage(220, 105, 5, 200, 0, nil))
	text := strings.Join(describeFrames(t, f.take(), f.origin), " | ")
	if !strings.Contains(text, "m24(o:1/1,i:61,") {
		t.Fatalf("skillpack GRushRange +10m 后 15m 应授予 c61: %s", text)
	}
}

// TestSkillRushActionResolution 冲锋动作三级解析：Lock > Flow > UseLimit 武器位 > 空中推导 > 默认。
func TestSkillRushActionResolution(t *testing.T) {
	f := newSkillFixture(t)
	s := f.s

	// ① Lock 优先
	d := skilldata.Definition{
		Lock: skilldata.Lock{GroundRushAction: "qg_fastrun_5h_01", AirRushAction: "qg_fastruning_s_5h_01", WaterRushAction: "swim_rush_5h_01"},
		Flow: skilldata.Flow{GRushAction: "qg_fastrun_1h_01"},
	}
	if got := s.resolveRushAction(d, rushTierGround); got != "qg_fastrun_5h_01" {
		t.Errorf("Lock G = %q, want qg_fastrun_5h_01", got)
	}
	if got := s.resolveRushAction(d, rushTierAir); got != "qg_fastruning_s_5h_01" {
		t.Errorf("Lock A = %q, want qg_fastruning_s_5h_01", got)
	}
	if got := s.resolveRushAction(d, rushTierWater); got != "swim_rush_5h_01" {
		t.Errorf("Lock W = %q, want swim_rush_5h_01", got)
	}

	// ② Flow 回落 + 空中由地面推导
	d = skilldata.Definition{Flow: skilldata.Flow{GRushAction: "qg_fastrun_7h_01"}}
	if got := s.resolveRushAction(d, rushTierGround); got != "qg_fastrun_7h_01" {
		t.Errorf("Flow G = %q, want qg_fastrun_7h_01", got)
	}
	if got := s.resolveRushAction(d, rushTierAir); got != "qg_fastruning_s_7h_01" {
		t.Errorf("Flow A 推导 = %q, want qg_fastruning_s_7h_01", got)
	}

	// ③ UseLimit 武器位（单手剑 UseLimit=2 → ItemType 102 → 2h）
	if s.useLimitCatalog() != nil && len(s.useLimitCatalog().NeedWeapons("2")) > 0 {
		d = skilldata.Definition{UseLimit: 2}
		if got := s.resolveRushAction(d, rushTierGround); got != "qg_fastrun_2h_01" {
			t.Errorf("UseLimit=2 G = %q, want qg_fastrun_2h_01", got)
		}
		if got := s.resolveRushAction(d, rushTierAir); got != "qg_fastruning_s_2h_01" {
			t.Errorf("UseLimit=2 A = %q, want qg_fastruning_s_2h_01", got)
		}
	}

	// ④ 全缺回落默认
	d = skilldata.Definition{}
	if got := s.resolveRushAction(d, rushTierGround); got != defaultRushAction {
		t.Errorf("default G = %q, want %q", got, defaultRushAction)
	}
	if got := s.resolveRushAction(d, rushTierAir); got != defaultAirRushAction {
		t.Errorf("default A = %q, want %q", got, defaultAirRushAction)
	}
}

// TestSkillRushAirTierHeightGateAndAOI 混层闸（近距高度差 >1m 不直收而暂存带 CurIsAirSkill=4）、
// 空中档 3D 距离授予（flag=2 + 空中动作 + 低→高落点不抬升 + AOI 广播 + 落地 0x21 轻功终结符）。
func TestSkillRushAirTierHeightGateAndAOI(t *testing.T) {
	f := newSkillFixture(t)
	s, pl := f.s, f.pl
	// 同场景另一名在线观察者，验证 c61 AOI 广播。
	watcher := s.players.AddPlayer(8, 0, "")
	watcher.State = PlOnline
	pl.npcMu.Lock()
	pl.npcScene = "rush_aoi_scene"
	pl.npcMu.Unlock()
	watcher.npcMu.Lock()
	watcher.npcScene = "rush_aoi_scene"
	watcher.npcMu.Unlock()
	var watcherFrames [][]byte
	prevObs := clientSendObserver
	clientSendObserver = func(got *Player, frame []byte) {
		if got == watcher {
			watcherFrames = append(watcherFrames, frame)
		}
		prevObs(got, frame)
	}
	t.Cleanup(func() { clientSendObserver = prevObs })

	target := testTarget
	// 水平距离仅 2m（直收带 3.5m 内），但目标高出 3m（>1m 混层闸）：不直收，走暂存并发 CurIsAirSkill=4。
	s.handleSkillCast(pl, castMessage(rushSkill, 100, 5, 200, 1, &target, 102, 8, 200))
	stageText := strings.Join(describeFrames(t, f.take(), f.origin), " | ")
	if !strings.Contains(stageText, "CurIsAirSkill=4") || !strings.Contains(stageText, "PauseSkill="+rushSkill) {
		t.Fatalf("混层近距应暂存并带 CurIsAirSkill=4: %s", stageText)
	}

	// 低→高空中档上报（y=5 → 目标 y=8，3D 距离 √(10^2+3^2)≈10.44m ≤ 14.5m）：
	// flag=2，动作 qg_fastruning_s_0h_01，低→高落点 y=8.000（不抬升 +1.0），并向观察者裸广播 c61。
	s.handleRushApproach(pl, moveMessage(220, 92, 5, 200, 0, nil))
	grantText := strings.Join(describeFrames(t, f.take(), f.origin), " | ")
	if !strings.Contains(grantText, "m24(o:1/1,i:61,f:100.500,f:8.000,f:200.000,i:2,s:qg_fastruning_s_0h_01)") {
		t.Fatalf("低→高空中授予帧不符: %s", grantText)
	}
	if len(watcherFrames) != 1 {
		t.Fatalf("同场景观察者应收到 1 条裸 c61 广播，got %d", len(watcherFrames))
	}

	// 空中落地 m212：首帧补 0x21 轻功终结符，后跟 CantMove=0。
	tail := int32(1)
	s.handleDashLanding(pl, moveMessage(212, 100.5, 8, 200, 0, &tail))
	landFrames := f.take()
	if len(landFrames) == 0 || landFrames[0][0] != 0x21 {
		t.Fatalf("空中落地首帧应为 0x21 轻功终结符，got %d 帧 op=%#x", len(landFrames), func() byte {
			if len(landFrames) > 0 {
				return landFrames[0][0]
			}
			return 0
		}())
	}

	// 直收带分族验证：3m 族 = CastRange+0.5，6m 族 = CastRange+1.0。
	if got := rushDirectBand(skilldata.Definition{CastRange: 3}); got != 3.5 {
		t.Errorf("3m 族直收带 = %.2f, want 3.5", got)
	}
	if got := rushDirectBand(skilldata.Definition{CastRange: 6}); got != 7.0 {
		t.Errorf("6m 族直收带 = %.2f, want 7.0", got)
	}
}

// TestSkillAreaGroundRush 范围点地冲锋技（CanRush + !NeedsTarget + 地面点）：
// ≤3.5m 直接施放；(3.5m, RushRange] 发 c61 + AOI 广播；>RushRange 拒 9041。
func TestSkillAreaGroundRush(t *testing.T) {
	f := newSkillFixture(t)
	s, pl := f.s, f.pl
	def, ok := s.skillDefinition(pl, areaSkill)
	if !ok {
		t.Fatal("定义缺席")
	}
	def.CanRush = true
	def.RushRange = 20
	def.Flow.GRushAction = "qg_fastrun_2h_01"

	// 1. 距离 25m > RushRange 20m → 拒 9041。
	castFar, _ := parseSkillCast(castGroundMessage(areaSkill, 100, 5, 200, 0, 125, 5, 200).Values)
	frames, _ := s.planSkillCast(pl, def, castFar)
	f.assertFrames(t, frames, "m707(i:9041)")

	// 2. 距离 10m ∈ (3.5, 20] → 发 c61 冲向地面点 (110, 6.0, 200)，在途重按拒 9033。
	castMid, _ := parseSkillCast(castGroundMessage(areaSkill, 100, 5, 200, 0, 110, 5, 200).Values)
	frames, _ = s.planSkillCast(pl, def, castMid)
	f.assertFrames(t, frames, "m24(o:1/1,i:61,f:110.000,f:6.000,f:200.000,i:1,s:qg_fastrun_2h_01)")
	dupFrames, _ := s.planSkillCast(pl, def, castMid)
	f.assertFrames(t, dupFrames, "m707(i:9033)")

	// 清在途点地状态后测试近距直收。
	pl.combat.mu.Lock()
	if pl.combat.areaRush != nil {
		pl.combat.areaRush.Stop()
		pl.combat.areaRush = nil
	}
	pl.combat.curSkill, pl.combat.locked = "", false
	pl.combat.mu.Unlock()

	// 3. 距离 2m ≤ 3.5m → 直接执行，不发 c61。
	castNear, _ := parseSkillCast(castGroundMessage(areaSkill, 100, 5, 200, 0, 102, 5, 200).Values)
	frames, _ = s.planSkillCast(pl, def, castNear)
	text := strings.Join(describeFrames(t, frames, f.origin), " | ")
	if strings.Contains(text, "i:61,") || !strings.Contains(text, "CurSkillID="+areaSkill) {
		t.Fatalf("≤3.5m 应直接施放而非冲锋: %s", text)
	}
}

// TestSkillRushSixMeterFamilyNoDefaultGroundBand 6m 族（CastRange >= 5）无静态 RushRange / 加成时
// 地面不授予 c61（直收带 7m 已大于默认 6.5m）；加成把冲锋距离扩过直收带后才授予。
func TestSkillRushSixMeterFamilyNoDefaultGroundBand(t *testing.T) {
	f := newSkillFixture(t)
	s, pl := f.s, f.pl
	def, ok := s.skillDefinition(pl, rushSkill)
	if !ok {
		t.Fatal("定义缺席")
	}
	def.CastRange = 6
	def.TargetShape.Para2 = 6
	def.RushRange = 0
	target := testTarget

	// 距 10m 暂存。
	cast, _ := parseSkillCast(castMessage(rushSkill, 100, 5, 200, 1, &target, 110, 5, 200).Values)
	s.planSkillCast(pl, def, cast)
	f.take()
	// 走到 6m（<= 6.5m 默认地面冲锋，但 6m 族直收带 7m）：地面不授予 c61。
	s.handleRushApproach(pl, moveMessage(220, 104, 5, 200, 0, nil))
	if got := f.take(); len(got) != 0 {
		t.Fatalf("6m 族默认地面无冲锋带，不应授予 c61: %v", describeFrames(t, got, f.origin))
	}
	// 面板 GRushRangeAdd +5m（6.5 → 11.5 > 7.0）后：8m 处授予 c61。
	pl.panel = map[string]float64{"GRushRangeAdd": 6.5}
	s.handleRushApproach(pl, moveMessage(220, 102, 5, 200, 0, nil))
	text := strings.Join(describeFrames(t, f.take(), f.origin), " | ")
	if !strings.Contains(text, "m24(o:1/1,i:61,") {
		t.Fatalf("加成扩过 7m 直收带后 8m 应授予 c61: %s", text)
	}
}

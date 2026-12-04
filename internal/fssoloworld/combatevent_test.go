package fssoloworld

// combatevent_test.go 命中附带效果的行为测试：
//
//	· EffectRatio 触发成功率判定（rollBuffRatio）；
//	· NPC 破架技命中玩家：挂 buf_CantParry 并踢出格挡态（combatreact.go
//	  npcHitSpecs）。
//
// 技能事件包行不能驱动命中效果（m24 40 的特效名、buf_<动作> 都不在该行），
// 见 combatreact.go 文件头——那边没有可测的行为。

import (
	"strings"
	"testing"
	"time"
)

// EffectRatio：≤0 与 ≥100 必中；区间内按 combatRoll 判定。
func TestRollBuffRatio(t *testing.T) {
	for _, ratio := range []int{0, 100, 150} {
		if !rollBuffRatio(ratio) {
			t.Errorf("ratio=%d 应必中", ratio)
		}
	}
	prev := combatRoll
	combatRoll = func() float64 { return 0.49 }
	t.Cleanup(func() { combatRoll = prev })
	if !rollBuffRatio(50) {
		t.Error("roll=0.49 < 0.50 应命中")
	}
	if rollBuffRatio(40) { // 0.49*100=49 ≥ 40
		t.Error("roll=0.49 对 ratio=40 应不中")
	}
	combatRoll = func() float64 { return 0.99 }
	if rollBuffRatio(50) {
		t.Error("roll=0.99 对 ratio=50 应不中")
	}
}

// NPC 破架技（default_break_parry_skill，StaticData 7687）：玩家举架时被击
// ——被招架的一击（m24 8）同样挂 buf_CantParry（3s，caster=NPC）并踢出
// 格挡态（jn1 3229-3247 帧序：m24 8 → 判定簇 → CantParry 位 → 槽串 → m169
// 挂 → 摘 BuffInParry → 松开簇 → m205；146.284 挂、149.295 摘）；debuff
// 在身不能再举架，到期恢复。
func TestCombatNpcBreakParryDebuff(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "400",
		"SkillID1": "7687", "SkillLevel1": "1"})
	t.Setenv("NINEYIN_NPC_AI", "on")
	f.s.setParrying(f.pl, true)
	f.s.npcWake(f.monster, persistKey(f.pl.Conn1, f.pl.Conn2))
	// 起手（m20 b_atk2_2），随后判定帧 533ms 落地。
	f.pump(npcReactDelay)
	got := strings.Join(f.pump(600*time.Millisecond), " | ")
	if !strings.Contains(got, "m24(me,i:8,") {
		t.Fatalf("举架中被破架技击中应判招架（m24 8）: %s", got)
	}
	if !strings.Contains(got, "m169(i:0,s:buf_CantParry,me,npc") {
		t.Fatalf("命中后应挂 buf_CantParry（caster=NPC）: %s", got)
	}
	if !strings.Contains(got, "m169(i:1,s:BuffInParry,me,me") {
		t.Fatalf("挂 debuff 后应摘 BuffInParry: %s", got)
	}
	if !strings.Contains(got, "me:InParry=0") {
		t.Fatalf("挂 debuff 后应踢出格挡态: %s", got)
	}
	// 官服帧序：挂 buf_CantParry 在前，摘 BuffInParry 在后。
	attach, detach := strings.Index(got, "m169(i:0,s:buf_CantParry,"), strings.Index(got, "m169(i:1,s:BuffInParry,")
	if attach < 0 || detach < attach {
		t.Fatalf("次序应是挂 buf_CantParry → 摘 BuffInParry: %s", got)
	}
	buffs := f.s.buffsOf(playerHandle(f.pl))
	if len(buffs) != 1 || buffs[0].id != "buf_CantParry" {
		t.Fatalf("玩家应带 1 个破架 debuff: %+v", buffs)
	}
	if life := buffs[0].expireAt.Sub(combatNow()); life < 2*time.Second || life > 4*time.Second {
		t.Fatalf("破架 debuff 生命期应约 3s: %v", life)
	}
	f.pl.parryMu.Lock()
	parrying := f.pl.parrying
	f.pl.parryMu.Unlock()
	if parrying {
		t.Fatal("破架后不应仍在格挡态")
	}
	if f.s.canEnterParry(f.pl) {
		t.Fatal("CantParry 在身不能重新举架")
	}
	// 客户端长按会周期重发按压令牌：走真实入口同样被挡回——零帧、不进格挡态。
	sendM54(f.s, f.pl, 3, 1) // 基调（未格挡）
	sendM54(f.s, f.pl, 3, 1+parryTokenDelta)
	if got := strings.Join(combatText(f.s, f.pl, f.monster, f.take()), " | "); got != "" {
		t.Fatalf("CantParry 在身时按压应零帧: %s", got)
	}
	if isParrying(f.pl) {
		t.Fatal("CantParry 在身时按压不应进入格挡态")
	}
	// 到期摘除后恢复举架资格。夹具时钟一步拨到位：怪物的下一次起手落在
	// 2867ms、命中还要再过 533ms，在这个窗口之后，debuff 不会被重挂。
	got = strings.Join(f.pump(3100*time.Millisecond), " | ")
	if !strings.Contains(got, "m169(i:1,s:buf_CantParry,me,npc") {
		t.Fatalf("到期应发摘除帧: %s", got)
	}
	if buffs := f.s.buffsOf(playerHandle(f.pl)); len(buffs) != 0 {
		t.Fatalf("到期后应无 debuff: %+v", buffs)
	}
	if !f.s.canEnterParry(f.pl) {
		t.Fatal("debuff 消失后应恢复举架资格")
	}
	sendM54(f.s, f.pl, 3, 1+parryTokenDelta)
	if !isParrying(f.pl) {
		t.Fatalf("debuff 消失后按压应能举架: %s", strings.Join(combatText(f.s, f.pl, f.monster, f.take()), " | "))
	}
}

// 玩家没举架时被破架技命中（常态）：按命中结算（m24 17，不是 m24 8），同样
// 挂 buf_CantParry；没有格挡态可踢，不发 BuffInParry / InParry 帧。
func TestCombatNpcBreakParryDebuffNotParrying(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "400",
		"SkillID1": "7687", "SkillLevel1": "1"})
	t.Setenv("NINEYIN_NPC_AI", "on")
	f.s.npcWake(f.monster, persistKey(f.pl.Conn1, f.pl.Conn2))
	f.pump(npcReactDelay)
	got := strings.Join(f.pump(600*time.Millisecond), " | ")
	if !strings.Contains(got, "m24(me,i:17,") || strings.Contains(got, "m24(me,i:8,") {
		t.Fatalf("未举架应按命中结算: %s", got)
	}
	if !strings.Contains(got, "m169(i:0,s:buf_CantParry,me,npc") {
		t.Fatalf("命中后应挂 buf_CantParry: %s", got)
	}
	if strings.Contains(got, "BuffInParry") || strings.Contains(got, "me:InParry=") {
		t.Fatalf("没有格挡态就不该有松开簇: %s", got)
	}
	if f.s.canEnterParry(f.pl) {
		t.Fatal("debuff 在身不能举架")
	}
}

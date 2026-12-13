package fssoloworld

// npcduel_test.go NPC 对打（npcduel.go / npcduellua.go）：对手是 NPC 的帧序、互打与
// 击杀、不被玩家的攻击抢走目标、受击方的脱身、不还手一方的格挡 / 破架 / 技能包
// 应战、脚本延时指令（只发现不打）、发现目标簇与发现关系、Lua 接口。到点刷怪的
// 等待与 1341 演出脚本整场在 npcsaga_test.go。
//
// 帧序依据：官服「初始账号登陆-完整引导-女」1341 那一场打手 35000154 × 村民
// 35000163（docs/combat/NPC对打系统模型设计书.md §2，帧号 S#n 是双向合并序号）。
// 断言面同 combatText：攻方 a、受击方 b、夹具玩家 me；buff 槽串里的到期值归一为
// T64。

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/script"
)

// duelNpc 在夹具场景里再放一只 NPC（配置号 configID），返回它的战斗体。
func duelNpc(f *combatFixture, objectID uint32, configID string, x float64, scriptName string,
	template map[string]string, combat map[string]string) *npcFighter {
	catalog := f.s.sceneNPCCatalog(f.scene)
	if combat == nil {
		combat = map[string]string{}
	}
	if _, ok := combat["MaxLife"]; !ok {
		combat["MaxLife"] = "100000"
	}
	if template == nil {
		template = map[string]string{}
	}
	spawn := npcfeed.Spawn{ObjectID: objectID, OwnerID: 0x1000, X: float32(x), Y: 5, Z: 200,
		ConfigID: configID, Script: scriptName, Template: template,
		Combat: &npcfeed.CombatRow{ID: "test", Attrs: combat}}
	catalog.combatMu.Lock()
	catalog.spawns = append(catalog.spawns, spawn)
	catalog.combatMu.Unlock()
	return f.s.fighterFor(f.scene, spawn)
}

// duelVillager 不还手的村民形 NPC（CantAttack=1、带技能包、跑速 3.5 米/秒）。
func duelVillager(f *combatFixture, objectID uint32, x, hp float64) *npcFighter {
	return duelNpc(f, objectID, "test_villager", x, "CommonNpc",
		map[string]string{"CantAttack": "1", "Fixed": "1", "Name": "村民", "RunSpeed": "3.5",
			"SkillPackID": "default_normal_skill,1,0"},
		map[string]string{"MaxLife": fmt.Sprint(hp)})
}

// newDuelFixture 对打夹具：夹具怪当攻方 a（(100+dx,5,200)，5.5 米/秒，名字「打手」），
// 村民形的 b 在 (bX,5,200)。NPC AI 打开（newCombatFixture 缺省关着）。
func newDuelFixture(t *testing.T, dx, bX, villagerHP float64) (f *combatFixture, a, b *npcFighter) {
	t.Helper()
	f = newCombatFixture(t, dx, map[string]string{"RunSpeed": "22", "MaxLife": "9000"})
	t.Setenv("NINEYIN_NPC_AI", "")
	monsterize(f, func(spawn *npcfeed.Spawn) { spawn.Template["Name"] = "打手" })
	f.take()
	return f, f.monster, duelVillager(f, 0x0E000200, bX, villagerHP)
}

var duelExpiry = regexp.MustCompile(`BufferInfo\d=[0-9A-F]+,[0-9A-F]+,[0-9A-F]+,1,[0-9A-F]+`)

// duelText 下行帧 → 可读串：攻方 a、受击方 b、玩家 me。
func duelText(f *combatFixture, pl *Player, a, b *npcFighter, frames [][]byte) []string {
	me := pl.wireIdent().orFixed()
	label := func(obj, own uint32) string {
		switch {
		case obj == me.objectID && own == me.ownerID:
			return "me"
		case obj == a.spawn.ObjectID && own == a.spawn.OwnerID:
			return "a"
		case b != nil && obj == b.spawn.ObjectID && own == b.spawn.OwnerID:
			return "b"
		}
		return fmt.Sprintf("o:%d/%d", obj, own)
	}
	out := normalizeRelationText(framesText(label, frames))
	return normalizeDuelText(out)
}

// normalizeDuelText buff 槽串里的到期值随会话时钟变：归一为 T64（0＝持久 buff，原样
// 留着）。
func normalizeDuelText(out []string) []string {
	for i, text := range out {
		out[i] = duelExpiry.ReplaceAllStringFunc(text, func(slot string) string {
			if strings.HasSuffix(slot, ",0") {
				return slot
			}
			return slot[:strings.LastIndex(slot, ",")] + ",T64"
		})
	}
	return out
}

// assertDuel 帧序逐帧相等。
func assertDuel(t *testing.T, got []string, want ...string) {
	t.Helper()
	if strings.Join(got, " | ") != strings.Join(want, " | ") {
		t.Fatalf("帧序不符:\n got: %s\nwant: %s", strings.Join(got, " | "), strings.Join(want, " | "))
	}
}

// swallowGuard 给服务器的日志钩加一道闸：返回「战斗事件处理异常已兜住」的累计条数。
// CombatPump 会把事件处理里的 panic 兜住只留一行日志——用例里必须当失败，否则空帧
// 入汇一类的缺陷会被静默吞掉（固定不动的怪朝向没变时每拍兜一次，就是这样漏掉的）。
func swallowGuard(t *testing.T, s *Server) func() int {
	t.Helper()
	var mu sync.Mutex
	count := 0
	base := s.opt.Logf
	s.opt.Logf = func(format string, args ...any) {
		if strings.Contains(format, "事件处理异常已兜住") {
			mu.Lock()
			count++
			mu.Unlock()
		}
		base(format, args...)
	}
	t.Cleanup(func() { s.opt.Logf = base })
	return func() int {
		mu.Lock()
		defer mu.Unlock()
		return count
	}
}

// assertNoSwallowed 用例收尾时核：战斗事件处理里不许有被兜住的 panic。
func assertNoSwallowed(t *testing.T, s *Server) {
	t.Helper()
	swallowed := swallowGuard(t, s)
	t.Cleanup(func() {
		if n := swallowed(); n > 0 {
			t.Errorf("战斗事件处理里有 %d 处 panic 被兜住（看日志「事件处理异常已兜住」）", n)
		}
	})
}

// duelStepper 按 100 毫秒一小步推进对打（追击 / 起手要按真实的时间线一小步一小步
// 走，理由同 npcPump），每一步的帧都攒在 all 里。
type duelStepper struct {
	t    *testing.T
	f    *combatFixture
	a, b *npcFighter
	all  []string
	last []string // 最近一步的帧
}

func newDuelStepper(t *testing.T, f *combatFixture, a, b *npcFighter) *duelStepper {
	t.Helper()
	assertNoSwallowed(t, f.s)
	return &duelStepper{t: t, f: f, a: a, b: b}
}

func (d *duelStepper) step() []string {
	d.f.advance(100 * time.Millisecond)
	d.f.s.CombatPump()
	got := duelText(d.f, d.f.pl, d.a, d.b, d.f.take())
	d.all, d.last = append(d.all, got...), got
	return got
}

// until 推进到 marker 这一帧出现，返回它出现时的会话时钟（那一步的帧在 last）；limit 内
// 没出现就失败。
func (d *duelStepper) until(t *testing.T, marker string, limit time.Duration) time.Time {
	t.Helper()
	for elapsed := time.Duration(0); elapsed < limit; elapsed += 100 * time.Millisecond {
		if slices.Contains(d.step(), marker) {
			return *d.f.clock
		}
	}
	t.Fatalf("%.1f 秒内没等到 %q:\n%s", limit.Seconds(), marker, strings.Join(d.all, " | "))
	return time.Time{}
}

// pump 推进 total 这么久，返回这一段的帧串。
func (d *duelStepper) pump(total time.Duration) string {
	var out []string
	for ; total > 0; total -= 100 * time.Millisecond {
		out = append(out, d.step()...)
	}
	return strings.Join(out, " | ")
}

// tail 最近 n 帧。
func (d *duelStepper) tail(n int) []string {
	return d.all[max(len(d.all)-n, 0):]
}

const (
	duelEngage  = "b:LogicState=1 | m24(a,i:37,s:npc_foundplayer)"
	duelFound   = "m24(a,i:37,s:npc_foundplayer)"
	duelCastEnd = "a:CurSkillID= | a:CurSkillTarget=o:0/0 | m189(a)"
	// 破架帧（官服 S#3720）：LastParryTime 是 int64、架值 100 − 20、格挡 buff 清、
	// 挂 3 秒的 buf_CantParry。
	duelBreak2D   = "allprop(b:LastParryTime=T,ParryRatio=80,HPRatio=76,BufferInfo2=11D0,E000100,1000,1,T64,0,BufferInfo1=)"
	duelCowerHead = "b:CurSkillID=default_normal_skill | b:CurSkillTarget=a | m20(b,s:atkhit1,a,i:0,f:0.000)"
	duelCowerEnd  = "b:State= | b:CurSkillID= | b:CurSkillTarget=o:0/0"
)

// 打手 × 村民整段（官服 S#3479–#3858）：追击 → 起手（挪过窝带 0x1F＋m337）→ 击 1 →
// 起手 2 → 击 2 抬架 → 起手 3 被架住（只有命中帧与收招）→ 换破架技 → 破架帧 → 村民
// 技能包应战 → 破架 debuff 3 秒到期 → 重新抬架。全程没有给玩家的 m24 17；同时看得见
// 两边的旁人收到的帧一字不差、不重复。
func TestNpcDuelHitSequenceFollowsOfficial(t *testing.T) {
	f, a, b := newDuelFixture(t, 0, 108, 1000)
	other, seen := f.bystander(t)
	other.npcVisible[b.spawn.ObjectID] = true // 同时看得见攻受双方

	if !f.s.npcEngage(a, b, false, true) {
		t.Fatal("结仇失败")
	}
	// 结仇：官服 S#3352–#3354（攻方已在战斗态的那次没有第一帧）。
	assertDuel(t, duelText(f, f.pl, a, b, f.take()), "a:LogicState=1", duelEngage)

	d := newDuelStepper(t, f, a, b)
	// 反应 0.6 秒后动身：先指名对手，再跑（0x21 移动记录），到位停步。
	d.until(t, "a:State=", 4*time.Second)
	// 起手 1（挪过窝：0x1F → m337）→ 击 1：首击帧 → m205 → 收招 → 血量帧（淤血线
	// 下移伤害的一半：920 / 960；伤害先固定 8%，官服这一场是 91 / 95）。
	d.until(t, "allprop(b:HPRatio=92,HitHPRatio=96)", 4*time.Second)
	// 起手 2 只有三帧；击 2 抬架：这一击照常掉血，格挡 buff 槽串与血量同帧（列序
	// HPRatio → BufferInfo1 → HitHPRatio，官服 S#3623）。
	d.until(t, "allprop(b:HPRatio=84,BufferInfo1=11CE,E000200,1000,1,0,0,HitHPRatio=92)", 4*time.Second)
	// 起手 3 被架住：没有首击 / 抬架 / 血量帧；攻方换破架技（b_atk2_2，命中 0.2 秒）。
	brokeAt := d.until(t, duelBreak2D, 5*time.Second)
	assertDuel(t, d.all,
		"allprop(a:LastObject=b)",
		"a:State=run",
		"alldest(a,102.750,5.000,200.000,o=1.571,spd=5.5,m2=0.0,m3=0.0,f=0x1)",
		"alldest(a,105.500,5.000,200.000,o=1.571,spd=5.5,m2=0.0,m3=0.0,f=0x1)",
		"a:State=",
		"a:CurSkillID=default_normal_skill", "a:CurSkillTarget=b",
		"loc(a,105.500,5.000,200.000,1.571)", "m337(a,f:105.500,f:5.000,f:200.000,f:1.571,i:0)",
		"m20(a,s:atkhit1,b,i:0,f:0.000)",
		"allprop(b:AIEffect=,LastObject=a)", "m205(a,s:default_normal_skill,b)", duelCastEnd,
		"allprop(b:HPRatio=92,HitHPRatio=96)",
		"a:CurSkillID=default_normal_skill", "a:CurSkillTarget=b", "m20(a,s:atkhit2,b,i:0,f:0.000)",
		"b:InParry=1", "m205(a,s:default_normal_skill,b)", duelCastEnd,
		"allprop(b:HPRatio=84,BufferInfo1=11CE,E000200,1000,1,0,0,HitHPRatio=92)",
		"a:CurSkillID=default_normal_skill", "a:CurSkillTarget=b", "m20(a,s:atkhit3,b,i:0,f:0.000)",
		"m205(a,s:default_normal_skill,b)", duelCastEnd,
		"a:CurSkillID=default_break_parry_skill", "a:CurSkillTarget=b", "m20(a,s:b_atk2_2,b,i:0,f:0.000)",
		"b:InParry=0", "m205(a,s:default_break_parry_skill,b)", duelCastEnd,
		duelBreak2D)

	// 破架 170 毫秒后村民用自己的技能包应战（蜷缩），再 140 毫秒命中，收尾四帧
	// 没有 m189（官服 S#3726–#3753）。170 / 140 向上落到下一个 100 毫秒步。
	cowerAt := d.until(t, "m20(b,s:atkhit1,a,i:0,f:0.000)", time.Second)
	if lead := cowerAt.Sub(brokeAt); lead != 200*time.Millisecond {
		t.Errorf("技能包应战离破架 %s, want 200ms", lead)
	}
	assertDuel(t, d.tail(3), duelCowerHead)
	hitAt := d.until(t, "m205(b,s:default_normal_skill,a)", time.Second)
	if gap := hitAt.Sub(cowerAt); gap != 200*time.Millisecond {
		t.Errorf("技能包应战的命中离起手 %s, want 200ms", gap)
	}
	// 收尾 → 破架 debuff 在身，打手的下一击不抬架 → 3 秒到期清 BufferInfo2。
	clearedAt := d.until(t, "allprop(b:BufferInfo2=)", 3*time.Second)
	if life := clearedAt.Sub(brokeAt); life != 3*time.Second {
		t.Errorf("破架 debuff %s 后清槽, want 3s", life)
	}
	assertDuel(t, d.all[len(d.all)-13:],
		"m205(b,s:default_normal_skill,a)", duelCowerEnd,
		"a:CurSkillID=default_normal_skill", "a:CurSkillTarget=b", "m20(a,s:atkhit2,b,i:0,f:0.000)",
		"m205(a,s:default_normal_skill,b)", duelCastEnd,
		"allprop(b:HPRatio=68,HitHPRatio=84)", // 破架 debuff 在身：这一击不抬架
		"allprop(b:BufferInfo2=)")

	// debuff 过后重新计数：第 2 击重新抬架（血 68 → 60，淤血线 84 → 80）。
	d.until(t, "b:InParry=1", 6*time.Second)
	assertDuel(t, d.tail(9),
		"a:CurSkillID=default_normal_skill", "a:CurSkillTarget=b", "m20(a,s:atkhit3,b,i:0,f:0.000)",
		"b:InParry=1", "m205(a,s:default_normal_skill,b)", duelCastEnd,
		"allprop(b:HPRatio=60,BufferInfo1=11CE,E000200,1000,1,0,0,HitHPRatio=80)")

	if i := slices.IndexFunc(d.all, func(s string) bool { return strings.Contains(s, "i:17,") }); i >= 0 {
		t.Errorf("NPC 打 NPC 不该有给玩家的伤害数字帧 m24 17: %s", d.all[i])
	}
	// 同时看得见两边的旁人：从结仇起收到的帧与当事人一字不差（每个主体各发一次，
	// 不重发）。
	assertDuel(t, duelText(f, other, a, b, *seen), append([]string{"a:LogicState=1", "b:LogicState=1", duelFound}, d.all...)...)
}

// 互打：两只都能打的互为对手、各走各的起手；一方死后击杀簇同玩家击杀簇同形（m24 29
// 的击杀者给对象与名字），另一方对手没了就脱战归位。
func TestNpcDuelMutualFightAndKill(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"RunSpeed": "22", "MaxLife": "9000"})
	t.Setenv("NINEYIN_NPC_AI", "")
	monsterize(f, func(spawn *npcfeed.Spawn) { spawn.Template["Name"] = "打手" })
	a := f.monster
	b := duelNpc(f, 0x0E000200, "test_foe", 103, "AttackNpc", map[string]string{"Name": "恶霸"},
		map[string]string{"MaxLife": "100"})
	f.take()

	if !f.s.npcEngage(a, b, true, true) {
		t.Fatal("结仇失败")
	}
	assertDuel(t, duelText(f, f.pl, a, b, f.take()), "a:LogicState=1", duelEngage)

	d := newDuelStepper(t, f, a, b)
	// 反应 0.6 秒后双方各自起手（都没挪过窝：不先对位置）。
	d.until(t, "m20(b,s:atkhit1,a,i:0,f:0.000)", 2*time.Second)
	assertDuel(t, d.all,
		"allprop(a:LastObject=b)",
		"a:CurSkillID=default_normal_skill", "a:CurSkillTarget=b",
		"m20(a,s:atkhit1,b,i:0,f:0.000)",
		"allprop(b:LastObject=a)",
		"b:CurSkillID=default_normal_skill", "b:CurSkillTarget=a",
		"m20(b,s:atkhit1,a,i:0,f:0.000)")

	// 命中：先排的先结算（a 的那一击）；能打的受击方不抬架。伤害是对方血量上限的 8%
	//（恶霸 100 血掉 8、打手 9000 血掉 720：都是 92，淤血线 96）。
	d.until(t, "allprop(a:HPRatio=92,HitHPRatio=96)", 2*time.Second)
	assertDuel(t, d.all[8:],
		"allprop(b:AIEffect=,LastObject=a)", "m205(a,s:default_normal_skill,b)",
		"a:CurSkillID=", "a:CurSkillTarget=o:0/0", "m189(a)",
		"allprop(b:HPRatio=92,HitHPRatio=96)",
		"allprop(a:AIEffect=,LastObject=b)", "m205(b,s:default_normal_skill,a)",
		"b:CurSkillID=", "b:CurSkillTarget=o:0/0", "m189(b)",
		"allprop(a:HPRatio=92,HitHPRatio=96)")

	// 固定 8% 跟血量无关，多少血都要 13 击才打死：把恶霸的血拨到一击就死，看击杀簇
	//（起手中的致死先清起手）：清状态 → m24 29 → m18 → 死亡属性。恶霸自己那一击随死亡作废。
	b.mu.Lock()
	b.hp = npcDuelDamage(100)
	b.mu.Unlock()
	d.until(t, "allprop(b:HPRatio=0,HitHPRatio=0,Dead=1,LastObject=o:0/0)", 5*time.Second)
	assertDuel(t, d.tail(5),
		"b:CurSkillID=", "b:CurSkillTarget=o:0/0",
		"m24(b,i:29,a,s:test_foe,s:打手)",
		"m18(b,s:hurt_half,i:0,a)",
		"allprop(b:HPRatio=0,HitHPRatio=0,Dead=1,LastObject=o:0/0)")
	if !b.isDead() || dummyHP(b) != 0 {
		t.Errorf("恶霸应已死: dead=%t hp=%d", b.isDead(), dummyHP(b))
	}
	// 打手：对手没了就脱战（LogicState=0）、在出生位恢复站姿并回满血。
	d.until(t, "a:LogicState=0", 5*time.Second)
	if got := d.pump(time.Second); strings.Contains(got, "m205") || strings.Contains(got, "CurSkillID") {
		t.Errorf("对手死后不该再出手: %s", got)
	}
	if a.logicState() != logicNormal || dummyHP(a) != 9000 {
		t.Errorf("打手应脱战并回满血: logic=%d hp=%d", a.logicState(), dummyHP(a))
	}
}

// 玩家打正在打 NPC 的怪：伤害照常、交手帧照常（怪已在战斗态：不重发 LogicState=1、
// 不再发 m24 37），怪的对手不被抢走（官服 S#3771–#3864）；玩家打死它之后，挨打的
// 村民跟着脱身。
func TestNpcDuelPlayerHitDoesNotStealTarget(t *testing.T) {
	f, a, b := newDuelFixture(t, 1, 103, 100000)
	if !f.s.npcEngage(a, b, false, true) {
		t.Fatal("结仇失败")
	}
	d := newDuelStepper(t, f, a, b)
	d.until(t, "allprop(b:HPRatio=92,HitHPRatio=96)", 4*time.Second) // 等打手第一击落地

	// 玩家普攻打打手（它就在面前 1 米）。
	f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f.target(), 101, 5, 200))
	f.take()
	hp := f.hp()
	d.until(t, "m205(me,s:zs_normal_00,a)", 2*time.Second)
	assertDuel(t, d.tail(9),
		"view41.1:CurTargetCount=1", "me:FP=2", "me:SP=2",
		fmt.Sprintf("me:rec114+row0{c0=obj(%d/%d),c1=T}", a.spawn.ObjectID, a.spawn.OwnerID),
		"me:LogicState=1",
		"m24(a,i:17,i:2,i:0,i:0,s:zs_normal_00,s:SkillNormal,s:test_monster,s:,i:0)",
		"me:MaxHits=1", "m205(me,s:zs_normal_00,a)", npcHurtFrame("a", 9000, 8998, 2, 0))
	if f.hp() != hp-2 {
		t.Errorf("玩家这一击打手掉血 = %d, want 2", hp-f.hp())
	}
	if got := f.s.npcDuelTarget(a); got != b {
		t.Fatalf("玩家的攻击不该抢走怪的对手: got %v", got)
	}
	a.mu.Lock()
	hurt := a.hurtBy[persistKey(f.pl.Conn1, f.pl.Conn2)]
	a.mu.Unlock()
	if !hurt {
		t.Error("打过它的玩家应记进近期攻击者（击杀归属）")
	}
	// 打手照旧打村民。
	d.until(t, "m205(a,s:default_normal_skill,b)", 4*time.Second)
	if got := f.s.npcDuelTarget(a); got != b {
		t.Fatalf("打手应仍在打村民: got %v", got)
	}

	// 玩家打死打手：击杀簇照常；村民跟着脱身（排在击杀簇之后）。
	a.mu.Lock()
	a.hp = 2
	a.mu.Unlock()
	f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f.target(), 101, 5, 200))
	f.take()
	d.until(t, "b:LogicState=0", 2*time.Second)
	for _, want := range []string{"m24(a,i:17,i:2,i:0,i:0,s:zs_normal_00,s:SkillNormal,s:test_monster,s:,i:0)",
		"me:rec114-row0", "m24(a,i:29,me,s:test_monster,s:)", "m18(a,s:hurt_half,i:0,me)",
		"allprop(a:HPRatio=0,HitHPRatio=0,Dead=1,LastObject=o:0/0)"} {
		if !slices.Contains(d.all, want) {
			t.Errorf("玩家击杀簇缺 %q", want)
		}
	}
	death := slices.Index(d.all, "allprop(a:HPRatio=0,HitHPRatio=0,Dead=1,LastObject=o:0/0)")
	if release := slices.Index(d.all, "b:LogicState=0"); release < death {
		t.Errorf("村民脱身应排在打手的死亡属性之后: 死亡=%d 脱身=%d", death, release)
	}
	if b.logicState() != logicNormal {
		t.Errorf("打手死后村民应回常态: logic=%d", b.logicState())
	}
}

// 挨打的一方靠「打它的人在打它」这个标记撑着战斗态；打它的一方停手 / 死了（不经
// 钩子的死法），它都要脱身。
func TestNpcDuelVictimReleasedWhenAttackerGone(t *testing.T) {
	f, a, b := newDuelFixture(t, 1, 103, 100000)

	// 停手：攻受双方同刻回常态。
	if !f.s.npcEngage(a, b, false, true) {
		t.Fatal("结仇失败")
	}
	f.take()
	f.s.npcStopFight(a)
	// 挨打的先脱身，攻方再回常态、在出生位恢复站姿。
	assertDuel(t, duelText(f, f.pl, a, b, f.take()), "b:LogicState=0", "a:LogicState=0", "a:State=stand")
	if b.logicState() != logicNormal {
		t.Fatalf("村民应回常态: logic=%d", b.logicState())
	}

	// 打手死了、没走击杀钩子（每秒一眼核对兜底）。
	if !f.s.npcEngage(a, b, false, true) {
		t.Fatal("结仇失败")
	}
	f.take()
	if b.logicState() != logicFighting {
		t.Fatal("结仇后村民应在战斗态")
	}
	a.mu.Lock()
	killNpcLocked(a, combatNow())
	a.hp = 0
	a.mu.Unlock()
	if b.logicState() != logicFighting {
		t.Fatal("还没核对，村民仍在战斗态")
	}
	f.s.npcAggroTick()
	if got := strings.Join(duelText(f, f.pl, a, b, f.take()), " | "); got != "b:LogicState=0" {
		t.Fatalf("核对后村民应脱身:\n%s", got)
	}
}

// 脚本的延时指令（nx_npc_fight 第三个参数）：官服 1341 那一场打手 195.25 s 发现玩家、
// 196.27 s 才被指去打村民，中间没对玩家出过手、被玩家打也不回头。
func TestNpcDuelHoldDiscoversPlayerWithoutAttacking(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "9000"})
	t.Setenv("NINEYIN_NPC_AI", "")
	monsterize(f, func(spawn *npcfeed.Spawn) { spawn.Aggressive, spawn.Wake = true, 40 })
	f.take()
	a := f.monster
	b := duelVillager(f, 0x0E000200, 108, 1000)
	relation := fmt.Sprintf("me:rec114+row0{c0=obj(%d/%d),c1=T}", a.spawn.ObjectID, a.spawn.OwnerID)

	if !f.s.npcEngageAfter(a, b, false, true, 2200*time.Millisecond) {
		t.Fatal("延时指令没排上")
	}
	// 下一眼索敌：发现玩家的演出照做（官服 S#3327–#3338），但不把玩家当对手。
	f.s.npcAggroTick()
	assertDuel(t, duelText(f, f.pl, a, b, f.take()),
		"a:LogicState=1", relation, "me:LogicState=1", duelFound, "me:LastObject=a", "me:AutoSelectObject=a")

	d := newDuelStepper(t, f, a, b)
	if got := d.pump(500 * time.Millisecond); got != "" {
		t.Fatalf("延时期间不该出手:\n%s", got)
	}
	// 玩家打它：交手帧照常（普攻两击），它不还手、对手也不是玩家。
	f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f.target(), 101, 5, 200))
	f.take()
	d.until(t, "m205(me,s:zs_normal_00,a)", 2*time.Second)
	assertDuel(t, d.tail(8),
		"view41.1:CurTargetCount=1", "me:FP=2", "me:SP=2", "me:rec114[0.1]=T",
		"m24(a,i:17,i:2,i:0,i:0,s:zs_normal_00,s:SkillNormal,s:test_monster,s:,i:0)",
		"me:MaxHits=1", "m205(me,s:zs_normal_00,a)", npcHurtFrame("a", 9000, 8998, 2, 0))
	// 第 2 击：血 8996 → 99、淤血线 8999 → 99，与上一击相同——不重发。
	assertDuel(t, strings.Split(d.pump(700*time.Millisecond), " | "),
		"me:FP=4", "me:SP=4", "me:rec114[0.1]=T",
		"m24(a,i:17,i:2,i:0,i:0,s:zs_normal_00,s:SkillNormal,s:test_monster,s:,i:0)",
		"m24(me,i:10,i:2)", "me:MaxHits=2", "m205(me,s:zs_normal_00,a)", "me:CurSkillID=")
	a.mu.Lock()
	target := a.target
	a.mu.Unlock()
	if target != 0 {
		t.Fatalf("延时期间不该有对手: target=%#x", target)
	}
	// 2.2 秒到点：指去打村民（攻方已在战斗态，不重发 LogicState=1）——这一步只有村民
	// 的战斗态与发现特效两帧。
	d.until(t, "b:LogicState=1", time.Second)
	assertDuel(t, d.last, "b:LogicState=1", duelFound)
	if got := f.s.npcDuelTarget(a); got != b {
		t.Fatalf("到点应去打村民: got %v", got)
	}
}

// 延时指令在身、还没发现玩家的 NPC 被玩家打：交手帧照常（首次交手簇），被打后的还手
// 决策也压着——到点之前不出手；到点才去打脚本指的那个。
func TestNpcDuelHoldSilentWhenPlayerHits(t *testing.T) {
	f, a, b := newDuelFixture(t, 1, 103, 1000)
	if !f.s.npcEngageAfter(a, b, false, true, 2200*time.Millisecond) {
		t.Fatal("延时指令没排上")
	}
	d := newDuelStepper(t, f, a, b)
	f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f.target(), 101, 5, 200))
	f.take()
	d.until(t, "me:CurSkillID=", 3*time.Second) // 普攻两击打完收招
	i := slices.Index(d.all, "a:LogicState=1")
	if i < 0 {
		t.Fatalf("被打应照常进战斗态:\n%s", strings.Join(d.all, " | "))
	}
	assertDuel(t, d.all[i:i+4], "a:LogicState=1",
		fmt.Sprintf("me:rec114+row0{c0=obj(%d/%d),c1=T}", a.spawn.ObjectID, a.spawn.OwnerID),
		"me:LogicState=1", duelFound)
	// 到点：只有村民的战斗态与发现特效两帧。
	d.until(t, "b:LogicState=1", 2*time.Second)
	assertDuel(t, d.last, "b:LogicState=1", duelFound)
	// 到点之前它一帧出手的都没有，对手也不是玩家。
	i = slices.Index(d.all, "b:LogicState=1")
	for _, line := range d.all[:i] {
		if strings.HasPrefix(line, "a:CurSkill") || strings.HasPrefix(line, "m20(a,") || strings.HasPrefix(line, "m205(a,") {
			t.Fatalf("延时期间不该出手: %s", line)
		}
	}
	if got := f.s.npcDuelTarget(a); got != b {
		t.Fatalf("到点应去打村民: got %v", got)
	}
	d.until(t, "m205(a,s:default_normal_skill,b)", 4*time.Second)
}

// 不还手的（CantAttack=1）只能由脚本指派出手：挨打还手那条路（非脚本）轮不到它。
func TestNpcDuelPassiveOnlyByScript(t *testing.T) {
	f, a, b := newDuelFixture(t, 1, 103, 1000)
	if f.s.npcEngage(b, a, false, false) {
		t.Fatal("不还手的 NPC 不该自己出手")
	}
	if b.logicState() != logicNormal || f.s.npcDuelTarget(b) != nil {
		t.Fatalf("被拒后不该留战斗态或对手: logic=%d", b.logicState())
	}
	if got := duelText(f, f.pl, a, b, f.take()); len(got) != 0 {
		t.Fatalf("被拒不该发帧:\n%s", strings.Join(got, " | "))
	}
	if !f.s.npcEngage(b, a, false, true) {
		t.Fatal("脚本可以指派不还手的去打别人")
	}
}

// 不还手的不能被指去打玩家：对玩家的那条决策链见了不还手的直接返回、永不脱战。
func TestNpcDuelPassiveNeverSentToPlayer(t *testing.T) {
	f, a, b := newDuelFixture(t, 1, 103, 1000)
	loadDuelLua(t, f, `function fight(x, y, delay) return nx_npc_fight(x, y, delay) end`)
	call := luaCaller(t, f)
	player := script.Ref(playerHandle(f.pl))
	for _, delay := range []script.Value{script.Int(0), script.Int(500)} {
		if got := call("fight", script.Ref(npcHandle(b)), player, delay); got != "false" {
			t.Fatalf("不还手的不该被指去打玩家（延时 %v）: %s", delay, got)
		}
	}
	if b.logicState() != logicNormal || f.s.npcDuelHeld(b) || f.s.npcDuelTarget(b) != nil {
		t.Fatalf("被拒后不该留战斗态、延时指令或对手: logic=%d", b.logicState())
	}
	if got := duelText(f, f.pl, a, b, f.take()); len(got) != 0 {
		t.Fatalf("被拒不该发帧:\n%s", strings.Join(got, " | "))
	}
	if got := call("fight", script.Ref(npcHandle(a)), player); got != "true" {
		t.Fatalf("能打的可以被指去打玩家: %s", got)
	}
}

// 能打的挨了打就还手：停手回了常态的一方，再挨一下就重新结仇（非脚本），发战斗态与
// 发现特效，接着照常出手；挨着打就算还在交手，不会每隔 2 秒脱战一次再被还手帧拉回来。
func TestNpcDuelFightsBackWhenHit(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"RunSpeed": "22", "MaxLife": "9000"})
	t.Setenv("NINEYIN_NPC_AI", "")
	monsterize(f, func(spawn *npcfeed.Spawn) { spawn.Template["Name"] = "打手" })
	a := f.monster
	b := duelNpc(f, 0x0E000200, "test_foe", 103, "AttackNpc", map[string]string{"Name": "恶霸"},
		map[string]string{"MaxLife": "100000"})
	f.take()
	if !f.s.npcEngage(a, b, true, true) {
		t.Fatal("结仇失败")
	}
	d := newDuelStepper(t, f, a, b)
	d.until(t, "m20(b,s:atkhit1,a,i:0,f:0.000)", 2*time.Second)
	// 恶霸停手回常态：它这一招没收——先收招（客户端才放得下这半截招式），再脱战。打手
	// 这一招没收，落下的一击打到它身上。
	f.s.npcStopFight(b)
	assertDuel(t, duelText(f, f.pl, a, b, f.take()),
		"b:CurSkillID=", "b:CurSkillTarget=o:0/0", "m189(b)", "b:LogicState=0", "b:State=stand")
	d.until(t, "b:LogicState=1", 3*time.Second)
	assertDuel(t, d.last,
		"allprop(b:AIEffect=,LastObject=a)", "m205(a,s:default_normal_skill,b)",
		"a:CurSkillID=", "a:CurSkillTarget=o:0/0", "m189(a)",
		"allprop(b:HPRatio=92,HitHPRatio=96)", "b:LogicState=1", "m24(b,i:37,s:npc_foundplayer)")
	if got := f.s.npcDuelTarget(b); got != a {
		t.Fatalf("挨了打应还手去打打手: got %v", got)
	}
	d.until(t, "m205(b,s:default_normal_skill,a)", 5*time.Second)
	if got := d.pump(8 * time.Second); strings.Contains(got, "b:LogicState=0") || !strings.Contains(got, "m205(b,s:default_normal_skill,a)") {
		t.Fatalf("还上手了就该一直打下去，不该再脱战:\n%s", got)
	}
}

// 延时指令的撤销与落空：停手撤销、关停开关下排不上、到点对手没了就脱战并收回
// 发现关系。
func TestNpcDuelHoldCancelAndTargetGone(t *testing.T) {
	f, a, b := newDuelFixture(t, 1, 103, 1000)
	if !f.s.npcEngageAfter(a, b, false, true, time.Second) {
		t.Fatal("延时指令没排上")
	}
	f.s.npcStopFight(a)
	f.take()
	d := newDuelStepper(t, f, a, b)
	if got := d.pump(1500 * time.Millisecond); got != "" {
		t.Fatalf("停手后到点不该再去打:\n%s", got)
	}
	t.Setenv("NINEYIN_NPC_AI", "off")
	if f.s.npcEngageAfter(a, b, false, true, time.Second) || f.s.npcEngage(a, b, false, true) {
		t.Fatal("NINEYIN_NPC_AI=off 时对打与延时指令都不该排上")
	}
	t.Setenv("NINEYIN_NPC_AI", "")
	monsterize(f, func(spawn *npcfeed.Spawn) { spawn.Aggressive, spawn.Wake = true, 40 })
	if !f.s.npcEngageAfter(a, b, false, true, time.Second) {
		t.Fatal("延时指令没排上")
	}
	f.s.npcAggroTick()
	f.take() // 发现玩家（这一段不核）
	b.mu.Lock()
	killNpcLocked(b, combatNow())
	b.hp = 0
	b.mu.Unlock()
	f.s.npcAggroTick()
	f.take()
	// 到点：脱战、发现关系同刻删。
	droppedAt := d.until(t, "me:rec114-row0", 1500*time.Millisecond)
	assertDuel(t, d.tail(3), "me:rec114-row0", "a:LogicState=0", "a:State=stand")
	if n := f.relations(); n != 0 {
		t.Errorf("发现关系应已删: %d", n)
	}
	// 删行后玩家还在战斗态：最后一次活动（发现那一刻）3 秒整才退，即删行后 2 秒
	//（发现那一刻排下的那次检查，不靠删行重排）。
	if got := d.pump(1900 * time.Millisecond); strings.Contains(got, "LogicState") {
		t.Fatalf("删行后 2 秒内玩家不该退战斗态:\n%s", got)
	}
	if at := d.until(t, "me:LogicState=2", time.Second); at.Sub(droppedAt) != 2*time.Second {
		t.Errorf("玩家应在删行后 2 秒退战斗态，实际 %s", at.Sub(droppedAt))
	}
}

// 发现关系：索敌发现那一刻登记（官服 S#3327–#3338），只有发现、没交手的 12 秒里
// 关系行与战斗态都在（官服 195.25 → 207.84 s）；怪自己脱战时同刻删行、玩家进
// 警戒态；一旦交上手就回到 5 秒规则。
func TestNpcFoundRelationLifecycle(t *testing.T) {
	f := newCombatFixture(t, 28, map[string]string{"MaxLife": "9000"})
	t.Setenv("NINEYIN_NPC_AI", "")
	monsterize(f, func(spawn *npcfeed.Spawn) {
		spawn.Aggressive, spawn.Wake = true, 40
		spawn.Template["Fixed"] = "1" // 固定不动的怪：够不着就原地盯着，不追不打
	})
	f.take()
	a := f.monster
	b := duelVillager(f, 0x0E000200, 150, 1000)
	relation := fmt.Sprintf("me:rec114+row0{c0=obj(%d/%d),c1=T}", a.spawn.ObjectID, a.spawn.OwnerID)

	f.s.npcAggroTick()
	assertDuel(t, duelText(f, f.pl, a, b, f.take()),
		"a:LogicState=1", relation, "me:LogicState=1", duelFound, "me:LastObject=a", "me:AutoSelectObject=a")
	if n := f.relations(); n != 1 {
		t.Fatalf("发现应登记一行关系: %d", n)
	}
	// 12 秒没交手：关系行不删、战斗态不退（每秒的核对也收不走它）。
	d := newDuelStepper(t, f, a, b)
	for i := 0; i < 12; i++ {
		f.s.npcAggroTick()
		if got := d.pump(time.Second); strings.Contains(got, "rec114") || strings.Contains(got, "me:LogicState") {
			t.Fatalf("没交手的发现关系不该按 5 秒超时回收:\n%s", got)
		}
	}
	if n := f.relations(); n != 1 {
		t.Fatalf("12 秒后关系行应还在: %d", n)
	}
	// 玩家走出警戒范围：怪脱战，关系行同刻删、玩家同刻进警戒态。
	f.pl.roleState.Position = [4]float64{172, 5, 200, 0}
	f.s.npcCalm(a, "target escaped")
	assertDuel(t, duelText(f, f.pl, a, b, f.take()), "me:rec114-row0", "me:LogicState=2", "a:LogicState=0", "a:State=stand")
	if n := f.relations(); n != 0 {
		t.Fatalf("怪脱战后发现关系应删: %d", n)
	}

	// 交上手了就是普通关系：5 秒没活动照旧删行（木桩不还手，打完就静）。
	f2, a2, b2 := newDuelFixture(t, 1, 103, 1000)
	monsterize(f2, func(spawn *npcfeed.Spawn) { spawn.Template["CantAttack"] = "1" })
	st := &f2.pl.combat
	st.mu.Lock()
	f2.s.ensureLiveLocked(st, f2.pl)
	st.live.logic, st.live.fightAt = logicFighting, combatNow()
	st.live.relations = append(st.live.relations, fightRelation{target: *f2.target(), at: combatNow(), found: true})
	st.mu.Unlock()
	f2.take()
	f2.s.handleSkillCast(f2.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f2.target(), 101, 5, 200))
	f2.take()
	d2 := newDuelStepper(t, f2, a2, b2)
	d2.until(t, "m205(me,s:zs_normal_00,a)", 2*time.Second)
	if n := f2.relations(); n != 1 {
		t.Fatalf("交手后关系行应还在: %d", n)
	}
	d2.until(t, "me:rec114-row0", 7*time.Second)
}

// Lua 接口：nx_npc_target / nx_npc_stop_fight / nx_moveto 认 NPC / nx_add_countbeat。
func TestNpcDuelLuaAPI(t *testing.T) {
	f, a, b := newDuelFixture(t, 1, 103, 1000)
	loadDuelLua(t, f, `
BEATS = 0
function target(npc) return nx_npc_target(npc) end
function fight(x, y, delay) return nx_npc_fight(x, y, delay) end
function stop(npc) return nx_npc_stop_fight(npc) end
function moveto(npc, x, y, z, o) return nx_moveto(npc, x, y, z, o) end
function beat(owner, n) return nx_add_countbeat(owner, "on_beat", 500, n) end
function on_beat(owner) BEATS = BEATS + 1 end
function beats() return BEATS end
`)
	call := luaCaller(t, f)
	if got := call("target", script.Ref(npcHandle(a))); got != "null" {
		t.Fatalf("没有对手应回空对象: %s", got)
	}
	if got := call("fight", script.Ref(npcHandle(a)), script.Ref(npcHandle(b)), script.Int(0)); got != "true" {
		t.Fatalf("nx_npc_fight 应成功: %s", got)
	}
	if got := call("target", script.Ref(npcHandle(a))); got != npcHandle(b).String() {
		t.Fatalf("nx_npc_target 应回村民: %s", got)
	}
	// 有对手的不走。
	if got := call("moveto", script.Ref(npcHandle(a)), script.Float(120), script.Float(5), script.Float(200), script.Float(1)); got != "false" {
		t.Fatalf("有对手的不该走: %s", got)
	}
	if got := call("stop", script.Ref(npcHandle(a))); got != "true" {
		t.Fatalf("nx_npc_stop_fight 应成功: %s", got)
	}
	got := strings.Join(duelText(f, f.pl, a, b, f.take()), " | ")
	if !strings.Contains(got, "a:LogicState=0") || !strings.Contains(got, "b:LogicState=0") {
		t.Fatalf("停手后双方回常态:\n%s", got)
	}
	if got := call("target", script.Ref(npcHandle(a))); got != "null" {
		t.Fatalf("停手后对手应清: %s", got)
	}
	// nx_moveto 认 NPC：一条移动记录带最终目的地与模板跑速，客户端自己走；到位停步。
	if got := call("moveto", script.Ref(npcHandle(b)), script.Float(120), script.Float(5), script.Float(200), script.Float(1)); got != "true" {
		t.Fatalf("nx_moveto 认 NPC 应成功: %s", got)
	}
	assertDuel(t, duelText(f, f.pl, a, b, f.take()),
		"b:State=run", "alldest(b,120.000,5.000,200.000,o=1.571,spd=3.5,m2=0.0,m3=0.0,f=0x1)")
	d := newDuelStepper(t, f, a, b)
	d.until(t, "b:State=", 8*time.Second)
	assertDuel(t, d.tail(2), "b:State=", "alldest(b,120.000,5.000,200.000,o=1.571,spd=0.0,m2=0.0,m3=0.0,f=0x0)")
	if pos := b.positionOf(); pos[0] != 120 || pos[2] != 200 {
		t.Errorf("村民应走到 (120,5,200): %v", pos)
	}

	// nx_add_countbeat：到点调发起脚本里的函数，按次数停。
	if got := call("beat", script.Ref(playerHandle(f.pl)), script.Int(3)); got != "true" {
		t.Fatalf("nx_add_countbeat 应成功: %s", got)
	}
	d.pump(1700 * time.Millisecond)
	if got := call("beats"); got != "3" {
		t.Fatalf("0.5 秒 × 3 次后应跳满 3 次: %s", got)
	}
	d.pump(2 * time.Second)
	if got := call("beats"); got != "3" {
		t.Fatalf("次数到了不该再跳: %s", got)
	}
}

// ---- 审查订正：通用能力在别的场合会踩到的几处 ----

// playerHP 玩家会话里的当前血（combatFixture.hp 是那只怪的）。
func playerHP(pl *Player) int {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.live.hp
}

// 正在打玩家的 NPC 被脚本改指去打 NPC：在途的起手作废（收招三帧）、那一击不落到玩家
// 身上，接着照常去打脚本指的那个。原先对玩家那条命中链在对手换了之后直接返回、不清
// 起手也不排下一拍，决策见到「起手没完」就一直等——NPC 从此再不出手。
func TestNpcDuelReorderFromPlayerDropsCast(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"RunSpeed": "22", "MaxLife": "9000"})
	t.Setenv("NINEYIN_NPC_AI", "")
	monsterize(f, func(spawn *npcfeed.Spawn) {
		spawn.Aggressive, spawn.Wake = true, 40
		spawn.Template["Name"] = "打手"
	})
	f.take()
	a := f.monster
	b := duelVillager(f, 0x0E000200, 108, 1000)
	f.s.npcAggroTick()
	f.take()
	d := newDuelStepper(t, f, a, b)
	d.until(t, "m20(a,s:atkhit1,me,i:0,f:0.000)", 4*time.Second) // 对玩家起手（命中在 1 秒后）
	hp := playerHP(f.pl)
	f.take()

	// 改指村民：先收招，再指名（攻方已在战斗态：不重发自己的战斗态）。
	if !f.s.npcEngage(a, b, false, true) {
		t.Fatal("改指失败")
	}
	assertDuel(t, duelText(f, f.pl, a, b, f.take()),
		"a:CurSkillID=", "a:CurSkillTarget=o:0/0", "m189(a)", "b:LogicState=1", duelFound)
	// 照常去打村民；玩家不再挨那一击。
	d.until(t, "allprop(b:HPRatio=92,HitHPRatio=96)", 8*time.Second)
	if got := playerHP(f.pl); got != hp {
		t.Errorf("作废的那一击不该落到玩家身上: hp %d -> %d", hp, got)
	}
	if target := f.s.npcDuelTarget(a); target != b {
		t.Fatalf("对手应是村民: %v", target)
	}
	if got := d.pump(4 * time.Second); strings.Contains(got, "CurSkillTarget=me") || strings.Contains(got, "m24(a,i:17,") {
		t.Errorf("改指后不该再打玩家:\n%s", got)
	}
}

// 正在打 NPC 的 NPC 被脚本改指去打玩家：在途的起手作废（收招三帧排在最前），原先挨打
// 的那只当拍脱身，接着照常来打玩家。
func TestNpcDuelReorderToPlayerDropsCast(t *testing.T) {
	f, a, b := newDuelFixture(t, 1, 103, 100000)
	loadDuelLua(t, f, `function fight(x, y) return nx_npc_fight(x, y) end`)
	call := luaCaller(t, f)
	if !f.s.npcEngage(a, b, false, true) {
		t.Fatal("结仇失败")
	}
	f.take()
	d := newDuelStepper(t, f, a, b)
	d.until(t, "m20(a,s:atkhit1,b,i:0,f:0.000)", 4*time.Second)
	f.take()

	if got := call("fight", script.Ref(npcHandle(a)), script.Ref(playerHandle(f.pl))); got != "true" {
		t.Fatalf("改指去打玩家应成功: %s", got)
	}
	assertDuel(t, duelText(f, f.pl, a, b, f.take()),
		"a:CurSkillID=", "a:CurSkillTarget=o:0/0", "m189(a)", "b:LogicState=0")
	// 照常来打玩家：不卡着不出手，也没有误脱战。
	d.until(t, "a:CurSkillTarget=me", 3*time.Second)
	d.pump(3 * time.Second)
	joined := strings.Join(d.all, " | ")
	if !strings.Contains(joined, "m24(me,i:17,") || strings.Contains(joined, "a:LogicState=0") {
		t.Errorf("改指后应打到玩家且不脱战:\n%s", joined)
	}
	if got := dummyHP(b); got != 100000 {
		t.Errorf("作废的那一击不该落到村民身上: hp=%d", got)
	}
	if target := f.s.npcDuelTarget(a); target != nil {
		t.Fatalf("对手应是玩家: %v", target)
	}
}

// 互打的双方，一方起手中被再次下令：在途的起手作废，之后照常接着打。
func TestNpcDuelReorderMutualDropsCast(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"RunSpeed": "22", "MaxLife": "9000"})
	t.Setenv("NINEYIN_NPC_AI", "")
	monsterize(f, func(spawn *npcfeed.Spawn) { spawn.Template["Name"] = "打手" })
	a := f.monster
	b := duelNpc(f, 0x0E000200, "test_foe", 103, "AttackNpc", map[string]string{"Name": "恶霸"},
		map[string]string{"MaxLife": "100000"})
	f.take()
	if !f.s.npcEngage(a, b, true, true) {
		t.Fatal("结仇失败")
	}
	d := newDuelStepper(t, f, a, b)
	d.until(t, "m20(b,s:atkhit1,a,i:0,f:0.000)", 3*time.Second)
	f.take()

	if !f.s.npcEngage(a, b, true, true) {
		t.Fatal("再次下令失败")
	}
	// 双方都在起手中：各发收招三帧（受击方在前）；都已在战斗态，只有发现特效。
	assertDuel(t, duelText(f, f.pl, a, b, f.take()),
		"b:CurSkillID=", "b:CurSkillTarget=o:0/0", "m189(b)",
		"a:CurSkillID=", "a:CurSkillTarget=o:0/0", "m189(a)", duelFound)
	d.until(t, "m205(b,s:default_normal_skill,a)", 8*time.Second)
	d.until(t, "m205(a,s:default_normal_skill,b)", 8*time.Second)
}

// 改指另一个 NPC：在途的起手作废，原先挨打的那只当拍脱身（不等每秒一眼的核对），新
// 对手进战斗态；之后只打新对手。
func TestNpcDuelReorderReleasesOldVictim(t *testing.T) {
	f, a, b := newDuelFixture(t, 1, 103, 100000)
	c := duelVillager(f, 0x0E000300, 97, 100000)
	if !f.s.npcEngage(a, b, false, true) {
		t.Fatal("结仇失败")
	}
	d := newDuelStepper(t, f, a, b)
	d.until(t, "m20(a,s:atkhit1,b,i:0,f:0.000)", 4*time.Second)
	f.take()

	names := map[uint32]string{a.spawn.ObjectID: "a", b.spawn.ObjectID: "b", c.spawn.ObjectID: "c"}
	if !f.s.npcEngage(a, c, false, true) {
		t.Fatal("改指失败")
	}
	assertDuel(t, sagaText(f.pl, names, f.take()),
		"a:CurSkillID=", "a:CurSkillTarget=o:0/0", "m189(a)", "b:LogicState=0", "c:LogicState=1",
		"m24(a,i:37,s:npc_foundplayer)")
	// 之后只打新的：旧对手不再挨打。
	var all []string
	for i := 0; i < 80; i++ {
		f.advance(100 * time.Millisecond)
		f.s.CombatPump()
		all = append(all, sagaText(f.pl, names, f.take())...)
	}
	joined := strings.Join(all, " | ")
	for _, want := range []string{"allprop(a:LastObject=c)", "m20(a,s:atkhit1,c,i:0,f:0.000)",
		"m205(a,s:default_normal_skill,c)", "allprop(c:HPRatio="} {
		if !strings.Contains(joined, want) {
			t.Errorf("改指后打新对手缺 %q:\n%s", want, joined)
		}
	}
	for _, line := range all {
		if strings.HasPrefix(line, "b:") || strings.Contains(line, ",b,") || strings.Contains(line, ",b)") {
			t.Errorf("旧对手不该再挨打: %s", line)
		}
	}
	if b.logicState() != logicNormal {
		t.Errorf("旧对手应回常态: logic=%d", b.logicState())
	}
}

// 连续两次 nx_moveto：后一条接管前一条，只有一条步进链在推（不会两倍速）；到位时刻
// 按速度算（官服村民 13.5 米、3.5 米每秒 = 3.86 秒到村口大门），不提前、也不拖着。
func TestNpcDuelTravelRetargetKeepsSpeed(t *testing.T) {
	f, a, b := newDuelFixture(t, 1, 103, 1000)
	f.take()
	if !f.s.npcTravelTo(b, [4]float64{163, 5, 200, 1.571}, false) {
		t.Fatal("移动失败")
	}
	assertDuel(t, duelText(f, f.pl, a, b, f.take()), "b:State=run",
		"alldest(b,163.000,5.000,200.000,o=1.571,spd=3.5,m2=0.0,m3=0.0,f=0x1)")
	d := newDuelStepper(t, f, a, b)
	if got := d.pump(time.Second); got != "" {
		t.Fatalf("路上不该有帧:\n%s", got)
	}
	// 走出 3.5 米时改往正南 39.375 米（改道只有一条新的移动记录，State 已是 run 不重发）：
	// 按速度 11.25 秒走完，落不到整拍上。
	if !f.s.npcTravelTo(b, [4]float64{106.5, 5, 239.375, 3.14}, false) {
		t.Fatal("改道失败")
	}
	retargetAt := *f.clock
	assertDuel(t, duelText(f, f.pl, a, b, f.take()),
		"alldest(b,106.500,5.000,239.375,o=0.000,spd=3.5,m2=0.0,m3=0.0,f=0x1)")
	d.pump(2 * time.Second)
	// 之后 2 秒：从 (106.5, 200) 再走 7 米（两条链并排会走出一倍）。
	if pos := b.positionOf(); math.Abs(pos[0]-106.5) > 0.02 || math.Abs(pos[2]-207) > 0.02 {
		t.Errorf("改道后应按原速走: %v want (106.5, 5, 207)", pos)
	}
	// 11.25 秒走完：之前没有停步帧，到了下一拍（0.1 秒内）就停。
	if got := d.pump(9200 * time.Millisecond); strings.Contains(got, "b:State=") {
		t.Errorf("不该提前到位:\n%s", got)
	}
	d.until(t, "b:State=", 300*time.Millisecond)
	if late := f.clock.Sub(retargetAt) - 11250*time.Millisecond; late != 50*time.Millisecond {
		t.Errorf("到位停步应跟在实际到位后的下一拍（0.1 秒内）: 晚了 %s", late)
	}
	assertDuel(t, d.tail(2), "b:State=", "alldest(b,106.500,5.000,239.375,o=0.000,spd=0.0,m2=0.0,m3=0.0,f=0x0)")
	if pos := b.positionOf(); pos[0] != 106.5 || pos[2] != 239.375 {
		t.Errorf("村民应走到 (106.5,5,239.375): %v", pos)
	}
}

// 重生后对打状态从头来（npcRespawn 清 f.duel）：上一轮的首击标记、脚本移动不带到新
// 一轮——否则重生的 NPC 挨第一下不发首击帧，逃走途中死过的之后脱不了身。
func TestNpcDuelStateClearedOnRespawn(t *testing.T) {
	f, a, b := newDuelFixture(t, 1, 103, 1000)
	if !f.s.npcEngage(a, b, false, true) {
		t.Fatal("结仇失败")
	}
	d := newDuelStepper(t, f, a, b)
	d.until(t, "allprop(b:AIEffect=,LastObject=a)", 8*time.Second) // 第一轮的第一击（首击帧已发）
	if !f.s.npcTravelTo(b, [4]float64{103, 5, 260, 3.14}, false) {
		t.Fatal("村民应能继续逃")
	}
	f.take()

	// 逃走途中死了、重生：对打状态是干净的。
	b.mu.Lock()
	killNpcLocked(b, combatNow())
	b.hp = 0
	b.mu.Unlock()
	f.s.npcRespawn(b, 0)
	if b.isDead() {
		t.Fatal("应已重生")
	}
	b.mu.Lock()
	stale := b.duel
	b.mu.Unlock()
	if stale != nil {
		t.Fatalf("重生后不该带着上一轮的对打状态: %+v", stale)
	}
	f.take()

	// 第二轮：第一击照发首击帧。
	if !f.s.npcEngage(a, b, false, true) {
		t.Fatal("第二轮结仇失败")
	}
	d2 := newDuelStepper(t, f, a, b)
	d2.until(t, "allprop(b:AIEffect=,LastObject=a)", 8*time.Second)
	// 打手死了：村民脱身（上一轮的脚本移动已随重生作废，不会拦着它）。
	a.mu.Lock()
	killNpcLocked(a, combatNow())
	a.hp = 0
	a.mu.Unlock()
	f.s.npcAggroTick()
	if got := d2.pump(2 * time.Second); !strings.Contains(got, "b:LogicState=0") {
		t.Errorf("重生后的村民在打手死了之后应脱身:\n%s", got)
	}
	if b.logicState() != logicNormal {
		t.Errorf("村民应回常态: logic=%d", b.logicState())
	}
}

// npcBroadcast 直调（帧汇 flush、脱身、到位停步都走它）可能带上编码失败回的 nil：空帧
// 不下发（落线路那条 sendToClientRaw 要读帧头）。
func TestNpcBroadcastSkipsEmptyFrames(t *testing.T) {
	f, a, b := newDuelFixture(t, 1, 103, 1000)
	f.take()
	f.s.npcBroadcast(a, nil, []byte{}, npcFoundFrame(a))
	got := f.take()
	if len(got) != 1 {
		t.Fatalf("空帧不该下发: %d 帧", len(got))
	}
	assertDuel(t, duelText(f, f.pl, a, b, got), duelFound)
}

// 模板 EnemyNpcRec 自动结仇（NINEYIN_NPC_ENEMY_REC=on，缺省关）：能打的 NPC 警戒范围内
// 有列表里的摆放 NPC 就去打最近的那个；只给最近的那只建战斗体。
func TestNpcEnemyRecNearestOnly(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"RunSpeed": "22", "MaxLife": "9000"})
	t.Setenv("NINEYIN_NPC_AI", "")
	monsterize(f, func(spawn *npcfeed.Spawn) {
		spawn.Aggressive, spawn.Wake = true, 40
		spawn.Template["EnemyNpcRec"] = "test_villager;test_foe"
		spawn.Template["Name"] = "打手"
	})
	f.take()
	a := f.monster // (101, 5, 200)
	// 摆两只列表里的 NPC，先不建战斗体：近的在 104，远的在 108。
	catalog := f.s.sceneNPCCatalog(f.scene)
	near := npcfeed.Spawn{ObjectID: 0x0E000200, OwnerID: 0x1000, X: 104, Y: 5, Z: 200,
		ConfigID: "test_villager", Script: "CommonNpc",
		Template: map[string]string{"CantAttack": "1", "Fixed": "1", "Name": "村民"},
		Combat:   &npcfeed.CombatRow{ID: "test", Attrs: map[string]string{"MaxLife": "100000"}}}
	far := near
	far.ObjectID, far.X = 0x0E000300, 108
	catalog.combatMu.Lock()
	catalog.spawns = append(catalog.spawns, near, far)
	catalog.combatMu.Unlock()
	built := func(id uint32) *npcFighter {
		for _, x := range f.s.sceneFighters(f.scene) {
			if x.spawn.ObjectID == id {
				return x
			}
		}
		return nil
	}

	// 缺省关：一眼下去什么都不发生。
	f.s.npcEnemyRecTick(f.scene)
	if got := f.take(); len(got) != 0 || built(near.ObjectID) != nil || built(far.ObjectID) != nil {
		t.Fatalf("缺省不该自动结仇、也不该建战斗体: %d 帧", len(got))
	}
	t.Setenv("NINEYIN_NPC_ENEMY_REC", "on")
	f.s.npcEnemyRecTick(f.scene)
	victim := built(near.ObjectID)
	if victim == nil || built(far.ObjectID) != nil {
		t.Fatalf("应只给最近的建战斗体: near=%v far=%v", victim != nil, built(far.ObjectID) != nil)
	}
	assertDuel(t, duelText(f, f.pl, a, victim, f.take()), "a:LogicState=1", duelEngage)
	if target := f.s.npcDuelTarget(a); target != victim {
		t.Fatalf("应去打最近的: %v", target)
	}
	// 已在打的不重复结仇。
	f.take()
	f.s.npcEnemyRecTick(f.scene)
	if got := duelText(f, f.pl, a, victim, f.take()); len(got) != 0 {
		t.Errorf("已在打的不该重发:\n%s", strings.Join(got, " | "))
	}
}

// ---- 第二轮审查订正 ----

// 再次下令覆盖上一条：不带延时的新指令（改去打别的 NPC / 改去打玩家）把在身的延时指令
// 撤掉，旧指令到点不再把 NPC 拉回去。
func TestNpcDuelHoldOverriddenByNewOrder(t *testing.T) {
	f, a, b := newDuelFixture(t, 1, 103, 100000)
	c := duelVillager(f, 0x0E000300, 97, 100000)
	loadDuelLua(t, f, `function fight(x, y, d) return nx_npc_fight(x, y, d) end`)
	call := luaCaller(t, f)
	if got := call("fight", script.Ref(npcHandle(a)), script.Ref(npcHandle(b)), script.Int(3000)); got != "true" {
		t.Fatalf("延时指令应排上: %s", got)
	}
	if got := call("fight", script.Ref(npcHandle(a)), script.Ref(npcHandle(c)), script.Int(0)); got != "true" {
		t.Fatalf("新指令应成功: %s", got)
	}
	f.take()
	d := newDuelStepper(t, f, a, b)
	if got := d.pump(4 * time.Second); strings.Contains(got, "b:LogicState=1") {
		t.Fatalf("旧指令到点不该再去打 b:\n%s", got)
	}
	if target := f.s.npcDuelTarget(a); target != c {
		t.Fatalf("应一直打 c: %v", target)
	}

	// 改去打玩家的新指令同理。
	f2, a2, b2 := newDuelFixture(t, 1, 103, 100000)
	loadDuelLua(t, f2, `function fight(x, y, d) return nx_npc_fight(x, y, d) end`)
	call2 := luaCaller(t, f2)
	if got := call2("fight", script.Ref(npcHandle(a2)), script.Ref(npcHandle(b2)), script.Int(3000)); got != "true" {
		t.Fatalf("延时指令应排上: %s", got)
	}
	if got := call2("fight", script.Ref(npcHandle(a2)), script.Ref(playerHandle(f2.pl)), script.Int(0)); got != "true" {
		t.Fatalf("改去打玩家应成功: %s", got)
	}
	f2.take()
	d2 := newDuelStepper(t, f2, a2, b2)
	d2.until(t, "a:CurSkillTarget=me", 3*time.Second)
	if got := d2.pump(3 * time.Second); strings.Contains(got, "b:LogicState=1") || f2.s.npcDuelTarget(a2) != nil {
		t.Fatalf("旧指令到点不该再去打 b:\n%s", got)
	}
}

// 延时指令在身被玩家打：只进战斗态，不把玩家当对手（nx_npc_target 回空）；玩家之后不打
// 了，关系行超时也不会把它脱战，延时指令照常到点。三条路都走一遍：普攻（命中那一拍才
// 交手）、锁定技（受理那一拍就交手，combatcore.go lockEngageLocked）、范围技（命中时
// 按范围搜敌）。
func TestNpcDuelHoldSurvivesPlayerHits(t *testing.T) {
	for _, kind := range []string{"普攻", "锁定技", "范围技"} {
		f, a, b := newDuelFixture(t, 1, 103, 1000)
		loadDuelLua(t, f, `
function fight(x, y, d) return nx_npc_fight(x, y, d) end
function target(npc) return nx_npc_target(npc) end
`)
		call := luaCaller(t, f)
		if got := call("fight", script.Ref(npcHandle(a)), script.Ref(npcHandle(b)), script.Int(8000)); got != "true" {
			t.Fatalf("延时指令应排上: %s", got)
		}
		switch kind {
		case "普攻":
			f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f.target(), 101, 5, 200))
		case "锁定技":
			f.s.handleSkillCast(f.pl, castMessage(rushSkill, 100, 5, 200, 1.571, f.target(), 101, 5, 200))
		default:
			f.s.handleSkillCast(f.pl, castMessage(areaSkill, 100, 5, 200, 1.571, nil, 0, 0, 0))
		}
		if got := call("target", script.Ref(npcHandle(a))); got != "null" {
			t.Fatalf("%s：延时在身，打它的玩家不该成了它的对手: %s", kind, got)
		}
		f.take()
		d := newDuelStepper(t, f, a, b)
		if got := d.pump(6500 * time.Millisecond); strings.Contains(got, "a:LogicState=0") || !f.s.npcDuelHeld(a) {
			t.Fatalf("%s：玩家不打了，不该被关系超时脱战、延时指令不该丢:\n%s", kind, got)
		}
		d.until(t, "b:LogicState=1", 4*time.Second)
		assertDuel(t, d.last, "b:LogicState=1", duelFound)
		if got := d.pump(4 * time.Second); strings.Contains(got, "a:LogicState=0") {
			t.Fatalf("%s：到点去打村民之后也不该被关系超时脱战:\n%s", kind, got)
		}
	}
}

// 延时指令在身被别的 NPC 打：也不还手（与被玩家打一致），到点去打脚本指的那个。
func TestNpcDuelHoldHitByNPCDoesNotFightBack(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"RunSpeed": "22", "MaxLife": "9000"})
	t.Setenv("NINEYIN_NPC_AI", "")
	monsterize(f, func(spawn *npcfeed.Spawn) { spawn.Template["Name"] = "打手" })
	a := f.monster
	b := duelNpc(f, 0x0E000200, "test_foe", 103, "AttackNpc", map[string]string{"Name": "恶霸"},
		map[string]string{"MaxLife": "100000"})
	c := duelVillager(f, 0x0E000300, 97, 100000)
	f.take()
	if !f.s.npcEngageAfter(b, c, false, true, 6*time.Second) {
		t.Fatal("延时指令没排上")
	}
	if !f.s.npcEngage(a, b, false, true) {
		t.Fatal("结仇失败")
	}
	f.take()
	d := newDuelStepper(t, f, a, b)
	d.until(t, "m205(a,s:default_normal_skill,b)", 6*time.Second)
	d.pump(500 * time.Millisecond)
	if !f.s.npcDuelHeld(b) {
		t.Fatal("布景：这时延时指令还没到点")
	}
	if target := f.s.npcDuelTarget(b); target != nil {
		t.Fatalf("延时在身，挨了打也不该还手: %v", target)
	}
	for _, line := range d.all {
		if strings.HasPrefix(line, "b:CurSkill") || strings.HasPrefix(line, "m20(b,") || strings.HasPrefix(line, "m205(b,") {
			t.Fatalf("延时在身不该出手: %s", line)
		}
	}
	// 到点：去打脚本指的 c（c 在这个夹具里没有名字，按恶霸的发现特效那一帧认）。
	d.until(t, "m24(b,i:37,s:npc_foundplayer)", 8*time.Second)
	if target := f.s.npcDuelTarget(b); target != c {
		t.Fatalf("到点应去打 c: %v", target)
	}
}

// 非互打：能打的受击方挨了第一下就还手（自己没对手就去打攻击者）。原先还手判定看的是
// 「不在战斗态」，可受击方在结仇那一刻就已经进了战斗态——它只会站着挨打。
func TestNpcDuelNonMutualVictimFightsBack(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"RunSpeed": "22", "MaxLife": "9000"})
	t.Setenv("NINEYIN_NPC_AI", "")
	monsterize(f, func(spawn *npcfeed.Spawn) { spawn.Template["Name"] = "打手" })
	a := f.monster
	b := duelNpc(f, 0x0E000200, "test_foe", 103, "AttackNpc", map[string]string{"Name": "恶霸"},
		map[string]string{"MaxLife": "100000"})
	f.take()
	if !f.s.npcEngage(a, b, false, true) {
		t.Fatal("结仇失败")
	}
	assertDuel(t, duelText(f, f.pl, a, b, f.take()), "a:LogicState=1", duelEngage)
	d := newDuelStepper(t, f, a, b)
	d.until(t, "m205(a,s:default_normal_skill,b)", 8*time.Second)
	// 第一击落地：恶霸指名打手（已在战斗态：只有发现特效），掉血量上限的 8%（9000 血掉 720）。
	i := slices.Index(d.last, "m205(a,s:default_normal_skill,b)")
	if i < 0 {
		t.Fatalf("第一击应落到恶霸身上:\n%s", strings.Join(d.last, " | "))
	}
	assertDuel(t, d.last[i:], "m205(a,s:default_normal_skill,b)", "a:CurSkillID=", "a:CurSkillTarget=o:0/0", "m189(a)",
		"allprop(b:HPRatio=92,HitHPRatio=96)", "m24(b,i:37,s:npc_foundplayer)")
	d.until(t, "m205(b,s:default_normal_skill,a)", 8*time.Second)
	if target := f.s.npcDuelTarget(b); target != a {
		t.Fatalf("恶霸应还手去打打手: %v", target)
	}
}

// 脱战归位的路上被脚本 nx_moveto：归位链让位，只剩脚本移动一条链；到了脚本给的点就停
// 在那儿，不再自己走回出生点。
func TestNpcDuelReturnYieldsToTravel(t *testing.T) {
	// 打手追出去过（离出生点 6 米），脱战：归位链起——第一拍先走 2.75 米到 (104.25,5,200)，
	// 下一拍在 0.5 秒后。
	f, a, b := newDuelFixture(t, 1, 103, 1000)
	a.mu.Lock()
	a.pos = [4]float64{107, 5, 200, 0}
	a.mu.Unlock()
	if !f.s.npcEngage(a, b, false, true) {
		t.Fatal("结仇失败")
	}
	f.take()
	f.s.npcStopFight(a)
	f.take()
	if !f.s.npcTravelTo(a, [4]float64{108.25, 5, 210, 3.14}, false) {
		t.Fatal("归位途中也应能被脚本移动")
	}
	d := newDuelStepper(t, f, a, b)
	assertDuel(t, duelText(f, f.pl, a, b, f.take()), "a:State=run",
		"alldest(a,108.250,5.000,210.000,o=0.381,spd=5.5,m2=0.0,m3=0.0,f=0x1)")
	// 路上只有脚本这一条链：归位链那一拍到点时不来拽（没有朝出生点的移动记录）。
	var onRoad []string
	for i := 0; i < 40 && !slices.Contains(onRoad, "a:State="); i++ {
		onRoad = append(onRoad, d.step()...)
	}
	assertDuel(t, onRoad, "a:State=", "alldest(a,108.250,5.000,210.000,o=0.381,spd=0.0,m2=0.0,m3=0.0,f=0x0)")
	// 到位停住后不再动。
	if got := d.pump(3 * time.Second); got != "" {
		t.Fatalf("到了脚本给的点就该停住，不该再走回出生点:\n%s", got)
	}
	if pos := a.positionOf(); pos[0] != 108.25 || pos[2] != 210 {
		t.Errorf("应停在 (108.25,5,210): %v", pos)
	}

	// 归位链下一拍（0.5 秒后）还没到、脚本移动就结束了的两种：一步就走完的（半米出头）、
	// 就在脚下的（只对齐位置）。归位链同样作废，之后打了一轮再脱战才重新起。
	for _, tc := range []struct {
		name  string
		dest  [4]float64
		start []string // 下达那一刻下发的帧
		first []string // 脚本移动收尾时下发的帧
	}{
		{"一步就走完", [4]float64{104.77, 5, 200, 1.571},
			[]string{"a:State=run", "alldest(a,104.770,5.000,200.000,o=1.571,spd=5.5,m2=0.0,m3=0.0,f=0x1)"},
			[]string{"a:State=", "alldest(a,104.770,5.000,200.000,o=1.571,spd=0.0,m2=0.0,m3=0.0,f=0x0)"}},
		{"就在脚下", [4]float64{104.75, 5, 200, 1.571},
			[]string{"a:State=", "alldest(a,104.750,5.000,200.000,o=1.571,spd=0.0,m2=0.0,m3=0.0,f=0x0)"}, nil},
	} {
		f2, a2, b2 := newDuelFixture(t, 1, 103, 1000)
		a2.mu.Lock()
		a2.pos = [4]float64{107, 5, 200, 0}
		a2.mu.Unlock()
		if !f2.s.npcEngage(a2, b2, false, true) {
			t.Fatal("结仇失败")
		}
		f2.take()
		f2.s.npcStopFight(a2) // 归位链起：第一拍走到 (104.25,5,200)，下一拍在 0.5 秒后
		f2.take()
		if !f2.s.npcTravelTo(a2, tc.dest, false) {
			t.Fatalf("%s：归位途中也应能被脚本移动", tc.name)
		}
		assertDuel(t, duelText(f2, f2.pl, a2, b2, f2.take()), tc.start...)
		d2 := newDuelStepper(t, f2, a2, b2)
		if got := d2.step(); strings.Join(got, " | ") != strings.Join(tc.first, " | ") {
			t.Errorf("%s：脚本移动收尾的帧不对:\n got: %s\nwant: %s", tc.name, strings.Join(got, " | "), strings.Join(tc.first, " | "))
		}
		if got := d2.pump(3 * time.Second); got != "" {
			t.Errorf("%s：脚本移动走完之后归位链不该再起来:\n%s", tc.name, got)
		}
		if pos := a2.positionOf(); pos[0] != tc.dest[0] || pos[2] != 200 {
			t.Errorf("%s：应停在 (%.2f,5,200): %v", tc.name, tc.dest[0], pos)
		}

		// 之后打了一轮再脱战：归位链照常重新起，走回出生点（归位起步那一帧是脱战当场发的）。
		if !f2.s.npcEngage(a2, b2, false, true) {
			t.Fatal("结仇失败")
		}
		f2.take()
		f2.s.npcStopFight(a2)
		if got := d2.pump(3 * time.Second); !strings.Contains(got, "a:State=run") {
			t.Errorf("%s：再打一轮脱战后应重新归位:\n%s", tc.name, got)
		}
		if pos := a2.positionOf(); pos[0] != 101 || pos[2] != 200 {
			t.Errorf("%s：应回到出生点 (101,5,200): %v", tc.name, pos)
		}
	}
}

// 脚本移动途中被玩家打醒：脚本移动到此为止，之后的位移由追击发——原先移动链不停，
// 两条链并排：追击把它拉到玩家身边、移动链又把它推出去，每拍来回拽，站不住脚。
func TestNpcDuelTravelEndsWhenEngaged(t *testing.T) {
	// 夹具怪放在玩家身后（普攻是朝前的扇形，别把它捎上）。
	f := newCombatFixture(t, -2, map[string]string{"RunSpeed": "22", "MaxLife": "9000"})
	t.Setenv("NINEYIN_NPC_AI", "")
	monsterize(f, func(spawn *npcfeed.Spawn) { spawn.Template["Name"] = "打手" })
	a := f.monster
	b := duelNpc(f, 0x0E000200, "test_foe", 101, "AttackNpc", map[string]string{"Name": "恶霸"},
		map[string]string{"MaxLife": "100000"})
	f.take()
	if !f.s.npcTravelTo(b, [4]float64{140, 5, 200, 1.571}, false) {
		t.Fatal("移动失败")
	}
	// 刚起步（还在普攻射程内）就被玩家的普攻点名：受理那一拍登记交手。
	key := uint64(b.spawn.ObjectID) | uint64(b.spawn.OwnerID)<<32
	f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, &key, 101, 5, 200))
	f.take()
	d := newDuelStepper(t, f, a, b)
	// 第一击落地（0.5 秒，恶霸走出 1.8 米）就叫醒它：脚本移动当拍让路，先发收姿与停步
	// 记录叫停客户端（它是照着目的地自己走的），之后的位移由追击发。
	stop := "alldest(b,102.800,5.000,200.000,o=1.571,spd=0.0,m2=0.0,m3=0.0,f=0x0)"
	d.until(t, stop, 3*time.Second)
	if got := strings.Join(d.last, " | "); !strings.Contains(got, "b:State= | "+stop) {
		t.Fatalf("被叫醒后应先发收姿与停步记录叫停脚本移动:\n%s", got)
	}
	d.until(t, "b:CurSkillTarget=me", 8*time.Second) // 被叫醒：来打玩家
	// 之后站定了打：不再有移动记录（脚本的目的地 (140,5,200) 更是去都不该去）。
	var recent []string
	for i := 0; i < 60; i++ {
		got := d.step()
		if i >= 30 {
			recent = append(recent, got...)
		}
	}
	joined := strings.Join(d.all, " | ")
	if !strings.Contains(joined, "m20(b,s:atkhit1,me,") {
		t.Errorf("被叫醒后应站到玩家身边打:\n%s", joined)
	}
	if strings.Contains(joined, "alldest(b,140.000") {
		t.Errorf("被叫醒后不该再顺脚本的目的地走、更不该瞬移过去:\n%s", joined)
	}
	if late := strings.Join(recent, " | "); strings.Contains(late, "alldest(b,") {
		t.Errorf("被叫醒三秒之后不该还有移动记录（两条链并排才会来回拽）:\n%s", late)
	}
}

// 不还手的 NPC 被玩家打过之后仍然听脚本移动（它本来就不拿这个对手做任何事）。
func TestNpcDuelPassiveTravelWithPlayerTarget(t *testing.T) {
	// 木桩形的 b：战斗类（玩家打得着）但不还手；夹具怪放在玩家身后（普攻是朝前的扇形）。
	f := newCombatFixture(t, -2, map[string]string{"RunSpeed": "22", "MaxLife": "9000"})
	t.Setenv("NINEYIN_NPC_AI", "")
	monsterize(f, func(spawn *npcfeed.Spawn) { spawn.Template["Name"] = "打手" })
	a := f.monster
	b := duelNpc(f, 0x0E000200, "test_foe", 101.8, "AttackNpc",
		map[string]string{"Name": "木桩", "CantAttack": "1", "RunSpeed": "3.5"}, map[string]string{"MaxLife": "100000"})
	key := uint64(b.spawn.ObjectID) | uint64(b.spawn.OwnerID)<<32
	f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, &key, 101.8, 5, 200))
	f.take()
	d := newDuelStepper(t, f, a, b)
	d.until(t, "me:CurSkillID=", 3*time.Second) // 普攻两击打完收招
	if joined := strings.Join(d.all, " | "); !strings.Contains(joined, "m24(b,i:17,") {
		t.Fatalf("布景：玩家的普攻应打到它身上:\n%s", joined)
	}
	b.mu.Lock()
	targeted := b.target != 0
	b.mu.Unlock()
	if !targeted {
		t.Fatal("布景：它身上应挂着玩家对手")
	}
	if !f.s.npcTravelTo(b, [4]float64{103, 5, 230, 3.14}, false) {
		t.Fatal("不还手的身上挂着玩家对手，也该能被脚本移动")
	}
	assertDuel(t, duelText(f, f.pl, a, b, f.take()), "b:State=run",
		"alldest(b,103.000,5.000,230.000,o=0.040,spd=3.5,m2=0.0,m3=0.0,f=0x1)")
	d.until(t, "b:State=", 10*time.Second)
	if pos := b.positionOf(); pos[2] != 230 {
		t.Errorf("应走到 (103,5,230): %v", pos)
	}

	// 对照：不还手的在途被脚本指去打 NPC——那就不是「挂着对手没事做」了，脚本移动停，
	// 转身去打脚本指的那个。
	f2, a2, b2 := newDuelFixture(t, 1, 103, 1000)
	c2 := duelVillager(f2, 0x0E000300, 97, 100000)
	if !f2.s.npcTravelTo(b2, [4]float64{103, 5, 230, 3.14}, false) {
		t.Fatal("移动失败")
	}
	f2.take()
	d2 := newDuelStepper(t, f2, a2, b2)
	d2.pump(300 * time.Millisecond)
	if !f2.s.npcEngage(b2, c2, false, true) {
		t.Fatal("不还手的可以被指去打 NPC")
	}
	f2.take()
	d2.pump(6 * time.Second)
	if pos := b2.positionOf(); pos[2] >= 210 {
		t.Errorf("被指去打 NPC 之后不该接着往脚本的目的地走: %v", pos)
	}
}

// nx_moveto 的坐标不是有限数（NaN / 无穷大）或大得离谱：拒绝，不写进位置（写进去
// 之后的距离判定全是 NaN，再也纠正不回来）。
func TestNpcDuelTravelRejectsBadCoords(t *testing.T) {
	f, a, b := newDuelFixture(t, 1, 103, 1000)
	f.take()
	for _, dest := range [][4]float64{{math.NaN(), 5, 200, 0}, {103, math.Inf(1), 200, 0},
		{103, 5, 200, math.Inf(-1)}, {1e7, 5, 200, 0}} {
		if f.s.npcTravelTo(b, dest, false) {
			t.Errorf("该拒绝的坐标被接受: %v", dest)
		}
	}
	loadDuelLua(t, f, `function moveto(npc, x, y, z, o) return nx_moveto(npc, x, y, z, o) end`)
	call := luaCaller(t, f)
	for _, x := range []float64{math.NaN(), math.Inf(1), 1e7} {
		got := call("moveto", script.Ref(npcHandle(b)), script.Float(x), script.Float(5), script.Float(200), script.Float(0))
		if got != "false" {
			t.Errorf("nx_moveto 该拒绝 x=%v: %s", x, got)
		}
	}
	if got := duelText(f, f.pl, a, b, f.take()); len(got) != 0 {
		t.Fatalf("被拒不该发帧:\n%s", strings.Join(got, " | "))
	}
	if pos := b.positionOf(); pos != [4]float64{103, 5, 200, 0} {
		t.Errorf("被拒不该动位置: %v", pos)
	}
}

// nx_npc_fight 的延时超过上限按上限，不当成 0 立刻出手；负数、不是数字才按 0。
func TestNpcDuelDelayClamped(t *testing.T) {
	f, a, b := newDuelFixture(t, 1, 103, 1000)
	loadDuelLua(t, f, `function fight(x, y, d) return nx_npc_fight(x, y, d) end`)
	call := luaCaller(t, f)
	ah, bh := script.Ref(npcHandle(a)), script.Ref(npcHandle(b))
	for _, delay := range []script.Value{script.Int(600001), script.Float(1e18)} {
		if got := call("fight", ah, bh, delay); got != "true" {
			t.Fatalf("延时 %v 应排上: %s", delay, got)
		}
		if !f.s.npcDuelHeld(a) {
			t.Fatalf("延时 %v 超过上限应按上限排延时指令，不该立刻出手", delay)
		}
		a.mu.Lock()
		until := a.duel.hold.until
		a.mu.Unlock()
		if left := until.Sub(combatNow()); left != 10*time.Minute {
			t.Errorf("延时 %v 应取上限 10 分钟，实际 %s", delay, left)
		}
	}
	f.s.npcStopFight(a)
	f.take()
	for _, delay := range []script.Value{script.Int(-5), script.Float(math.NaN())} {
		if got := call("fight", ah, bh, delay); got != "true" {
			t.Fatalf("延时 %v 应成功: %s", delay, got)
		}
		if f.s.npcDuelHeld(a) {
			t.Fatalf("延时 %v 应按 0 立刻出手", delay)
		}
		f.s.npcStopFight(a)
		f.take()
	}
}

// ---- 同日：村民晚 0.6 秒出（缺省延时指令）＋ NPC 打 NPC 固定 8% ----

// 延时在身、已经「发现」了玩家的 NPC 又被下一条延时指令（改去打别的）：不停手。它只是
// 在发现的演出里（战斗态、没有对手、没起手），停了会把演出撤掉、到点再重做一遍
// （LogicState 1 → 0 → 1）。1341 的打手就是这样：出现当场挂一条缺省的延时指令，0.6 秒
// 后村民出来再改指。
func TestNpcDuelReorderHeldKeepsDiscovery(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"RunSpeed": "22", "MaxLife": "9000"})
	t.Setenv("NINEYIN_NPC_AI", "")
	monsterize(f, func(spawn *npcfeed.Spawn) {
		spawn.Aggressive, spawn.Wake = true, 40
		spawn.Template["Name"] = "打手"
	})
	f.take()
	a := f.monster
	b := duelVillager(f, 0x0E000200, 103, 1000)
	loadDuelLua(t, f, `function fight(x, y, d) return nx_npc_fight(x, y, d) end`)
	call := luaCaller(t, f)
	if got := call("fight", script.Ref(npcHandle(a)), script.Ref(playerHandle(f.pl)), script.Int(3000)); got != "true" {
		t.Fatalf("缺省的延时指令应排上: %s", got)
	}
	f.take()
	f.s.npcAggroTick() // 发现玩家：演出照做，但不把玩家当对手
	found := duelText(f, f.pl, a, b, f.take())
	if i := slices.Index(found, "a:LogicState=1"); i < 0 {
		t.Fatalf("应发现玩家:\n%s", strings.Join(found, " | "))
	} else {
		assertDuel(t, found[i:], "a:LogicState=1",
			fmt.Sprintf("me:rec114+row0{c0=obj(%d/%d),c1=T}", a.spawn.ObjectID, a.spawn.OwnerID),
			"me:LogicState=1", "m24(a,i:37,s:npc_foundplayer)", "me:LastObject=a", "me:AutoSelectObject=a")
	}
	// 改指（仍是延时）：当场不发任何帧。
	if got := call("fight", script.Ref(npcHandle(a)), script.Ref(npcHandle(b)), script.Int(1000)); got != "true" {
		t.Fatalf("改指的延时指令应排上: %s", got)
	}
	if got := duelText(f, f.pl, a, b, f.take()); len(got) != 0 {
		t.Fatalf("改指不该把发现演出撤掉:\n%s", strings.Join(got, " | "))
	}
	d := newDuelStepper(t, f, a, b)
	d.until(t, "b:LogicState=1", 3*time.Second)
	assertDuel(t, d.last, "b:LogicState=1", "m24(a,i:37,s:npc_foundplayer)")
	if target := f.s.npcDuelTarget(a); target != b {
		t.Fatalf("到点应去打村民: %v", target)
	}
	if got := d.pump(2 * time.Second); strings.Contains(got, "a:LogicState=0") || strings.Contains(got, "rec114-row") {
		t.Fatalf("改指前后打手不该脱战、玩家的发现关系行不该删:\n%s", got)
	}
}

// NPC 打 NPC 的伤害先固定：每击掉受击方血量上限的 8%（四舍五入，至少 1），不取公式的
// 结果（用户裁决 12-13：官服村民每击掉 8%，公式打村民每击约 42%）。
func TestNpcDuelDamageFixedPercent(t *testing.T) {
	for _, tc := range []struct {
		hp    float64
		first string // 第一击之后的生存值帧（淤血线下移这一击的一半）
	}{
		{1000, "allprop(b:HPRatio=92,HitHPRatio=96)"},
		{19, "allprop(b:HPRatio=89,HitHPRatio=94)"}, // 8% ＝ 1.52 → 2：17 / 19 ＝ 89，淤血线 18 / 19
		{5, "allprop(b:HPRatio=80,HitHPRatio=80)"},  // 8% ＝ 0.4 → 至少 1
	} {
		f, a, b := newDuelFixture(t, 1, 103, tc.hp)
		if !f.s.npcEngage(a, b, false, true) {
			t.Fatal("结仇失败")
		}
		d := newDuelStepper(t, f, a, b)
		d.until(t, tc.first, 6*time.Second)
		if tc.hp != 1000 {
			continue
		}
		// 第二击照常掉 8%、随后抬架（列序：HPRatio → BufferInfo1 → HitHPRatio）；第三击被架住
		// 不掉血；破架那一击又掉 8%。之后掉的血都是 80 的整数倍。
		d.pump(8 * time.Second)
		seen := strings.Join(d.all, "\n")
		for _, want := range []string{"allprop(b:HPRatio=84,BufferInfo1=", ",HitHPRatio=92)", ",ParryRatio=80,HPRatio=76,"} {
			if !strings.Contains(seen, want) {
				t.Errorf("缺 %q:\n%s", want, seen)
			}
		}
		if lost := 1000 - dummyHP(b); lost <= 0 || lost%80 != 0 {
			t.Errorf("每击应掉 80（血量上限的 8 个百分点）: 已掉 %d", lost)
		}
	}
}

// luaCaller 返回执行 duel/test 里某个函数的助手（首个返回值转可读串：对象给句柄串、
// 空对象给 null）。
func luaCaller(t *testing.T, f *combatFixture) func(name string, args ...script.Value) string {
	t.Helper()
	return func(name string, args ...script.Value) string {
		out, ok, err := f.s.combatLua().vm.Call("duel/test", name, args...)
		if err != nil {
			t.Fatalf("lua %s: %v", name, err)
		}
		if !ok {
			t.Fatalf("lua %s 缺席", name)
		}
		if len(out) == 0 {
			return ""
		}
		v := out[0]
		switch {
		case v.Kind == script.KindObject && !v.Obj.Valid():
			return "null"
		case v.Kind == script.KindObject:
			return v.Obj.String()
		case v.Kind == script.KindBool:
			return fmt.Sprint(v.Flag)
		}
		return fmt.Sprint(v.Number())
	}
}

// loadDuelLua 把一段脚本按钩子脚本的口径装进 VM（键 duel/test）。
func loadDuelLua(t *testing.T, f *combatFixture, source string) {
	t.Helper()
	if err := f.s.combatLua().vm.RunFileSource("duel/test", source); err != nil {
		t.Fatalf("装载测试脚本: %v", err)
	}
}

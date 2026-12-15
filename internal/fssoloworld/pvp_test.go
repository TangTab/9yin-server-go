package fssoloworld

// pvp_test.go 玩家对玩家（pvp.go）：帧序按官服 资料\队伍.pcapng 两条线逐帧定版（进度 §129）。
// 夹具＝同场景三个在线真人（攻方 a、受击方 b、旁观者 c，互见已建），可拨时钟，各人的
// 下行帧分别捕获。断言面沿用战斗夹具的方言（combat_test.go framesText）：本人 me、
// 别人按对象号取名；m24 17 的两个名字是宽串（w:）。
//
// 三条线各自能收到什么（官服 B 线关于 A 的全量清点）：别人的状态位是带对象号的 0x10
// （InParry / LogicState / CurSkillTarget / CurSkillCanNoLimit / State），别人的生存值是
// 0x2D 里变了的那几项（SP / ParryRatio / FP / HPRatio / HitHPRatio / MPRatio / CantAttack /
// Dead / LastObject；只有比值没有数值），受击者的私有位（HP / HitHP / SP / FP…）只在
// 它自己线路上。

import (
	"fmt"
	"io"
	"math"
	"net"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"github.com/lizhanyin/9yin-server-go/internal/script"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

var pvpSceneSeq int64

// 三个测试玩家的进场 ident；pvpIDN 合成怪物的对象号（属主 0x1000）。
var (
	pvpIDA = wireIdent{objectID: 0x0E000201, ownerID: 0x2001}
	pvpIDB = wireIdent{objectID: 0x0E000202, ownerID: 0x2002}
	pvpIDC = wireIdent{objectID: 0x0E000203, ownerID: 0x2003}
	pvpIDN = wireIdent{objectID: 0x0E000101}
)

// 关系行 / 还击关系表里的对象列（framesText 的写法）。
const (
	pvpKeyA = "obj(234881537/8193)"
	pvpKeyB = "obj(234881538/8194)"
)

// pvpHit m24 17：普攻 zs_normal_00 打在 victim 身上、掉 lost 点血（伤害按 a 的五维算，
// 与血量无关）；两个名字是宽串（受击者在前）。
func pvpHit(victim, attacker string, lost int) string {
	return fmt.Sprintf("m24(%s,i:17,i:%d,i:0,i:0,s:zs_normal_00,s:SkillNormal,w:%s,w:%s,i:0)",
		victim, lost, pvpTestName(victim), pvpTestName(attacker))
}

func pvpTestName(pl string) string {
	if pl == "a" {
		return "甲乙丙"
	}
	return "丁戊己"
}

// pvpSitIn 打坐进入的上行（m240 [240, 1]）。
func pvpSitIn() entergen.CustomInbound {
	return entergen.CustomInbound{Values: []entergen.CustomInboundValue{{Type: 2, Int32: 240}, {Type: 2, Int32: 1}}}
}

type pvpFixture struct {
	s       *Server
	a, b, c *Player
	scene   string
	out     map[*Player]*[][]byte
	clock   *time.Time
}

// newPvpFixture a 站 (100,5,200) 朝 +X，b 在它面前 1m（101,5,200），c 在 30m 外。三人血
// 1000/1000。名字带中文：m24 17 / m1 的名字位是宽串。
func newPvpFixture(t *testing.T) *pvpFixture {
	t.Helper()
	if _, err := res.Stat(filepath.Join("..", "..", "testdata", "ini", "Skill", "skill_static.xml")); err != nil {
		t.Skipf("技能构建产物缺席（go run ./tools/datagen skill）: %v", err)
	}
	s := newNpcTestServer(t)
	// 命中控制目录同 skill_test.go：只装两张手维护表（破架技的抓包帧序走订正行）。
	prevHitEffects := hitEffectsOverride
	hitEffectsOverride = handHitEffects(t)
	t.Cleanup(func() { hitEffectsOverride = prevHitEffects })
	prevRoll, prevAfter, prevNow, prevObs := combatRoll, combatAfterFunc, combatNow, clientSendObserver
	combatRoll = func() float64 { return 0.99 } // 不闪避、不暴击
	combatAfterFunc = func(d time.Duration, run func()) *time.Timer { s.after(d, run); return nil }
	now := time.Unix(1_700_000_000, 0)
	combatNow = func() time.Time { return now }
	f := &pvpFixture{s: s, out: map[*Player]*[][]byte{}, clock: &now}
	clientSendObserver = func(got *Player, frame []byte) {
		if sink := f.out[got]; sink != nil {
			*sink = append(*sink, frame)
		}
	}
	t.Cleanup(func() {
		combatRoll, combatAfterFunc, combatNow, clientSendObserver = prevRoll, prevAfter, prevNow, prevObs
		for _, pl := range []*Player{f.a, f.b, f.c} {
			if pl == nil {
				continue
			}
			// 作废遗留的真实时钟定时器。
			pl.combat.mu.Lock()
			pl.combat.castSeq++
			pl.combat.mu.Unlock()
		}
	})
	t.Setenv("NINEYIN_NPC_AI", "off")
	t.Setenv("NINEYIN_LOOT_MODE", "off")
	if lua := s.combatLua(); !lua.engine.Enabled() || lua.actions == nil {
		t.Skip("公式引擎或招式节拍产物缺席（go run ./tools/datagen skill action）")
	}
	f.scene = fmt.Sprintf("pvp_test_%d", atomic.AddInt64(&pvpSceneSeq, 1))
	f.a = f.join("甲乙丙", 1, pvpIDA, [4]float64{100, 5, 200, math.Pi / 2})
	f.b = f.join("丁戊己", 2, pvpIDB, [4]float64{101, 5, 200, 0})
	f.c = f.join("旁观者", 3, pvpIDC, [4]float64{130, 5, 200, 0})
	for _, pl := range []*Player{f.a, f.b, f.c} {
		s.presenceEnter(pl)
	}
	for _, pl := range []*Player{f.a, f.b, f.c} {
		f.setHP(pl, 1000, 1000)
	}
	f.drain()
	return f
}

func (f *pvpFixture) join(name string, conn uint32, id wireIdent, pos [4]float64) *Player {
	pl := f.s.players.AddPlayer(conn, 0, "")
	pl.State, pl.haveRoleState = PlOnline, true
	pl.posSaveAt = time.Now().Add(time.Hour)
	pl.roleState.Sex = 1
	pl.roleState.Str = 3
	pl.roleState.MP = 55
	pl.roleState.Position = pos
	f.s.players.SetupPlayerName(conn, 0, name)
	pl.npcScene = f.scene
	pl.setWireIdent(id)
	var frames [][]byte
	f.out[pl] = &frames
	return pl
}

// take 取走某个玩家已捕获的下行帧并转成可读串。
func (f *pvpFixture) take(pl *Player) []string {
	sink := f.out[pl]
	frames := *sink
	*sink = nil
	names := map[wireIdent]string{pvpIDA: "a", pvpIDB: "b", pvpIDC: "c"}
	label := func(obj, own uint32) string {
		if name, ok := names[wireIdent{objectID: obj, ownerID: own}]; ok {
			return name
		}
		if obj == pvpIDN.objectID {
			return "npc" // 合成怪物（spawnCombatMonster）
		}
		return fmt.Sprintf("o:%d/%d", obj, own)
	}
	return normalizeRelationText(framesText(label, frames))
}

// drain 丢掉三个人的全部在途帧。
func (f *pvpFixture) drain() {
	for _, pl := range []*Player{f.a, f.b, f.c} {
		f.take(pl)
	}
}

func (f *pvpFixture) advance(d time.Duration) { *f.clock = f.clock.Add(d) }

// pump 拨时钟并推进战斗事件（命中、收招、脱战都挂在战斗时钟上）。一次大跳里链式排进去
// 的后续事件（脱战：3s 检查 → 10s 删行 → 12s 警戒态）要再泵才到点：泵到没有到期事件为止。
func (f *pvpFixture) pump(d time.Duration) {
	f.advance(d)
	for f.s.CombatPump(); f.due(); f.s.CombatPump() {
	}
}

// due 战斗时钟上还有到期事件。
func (f *pvpFixture) due() bool {
	q := &f.s.combatQ
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.events) > 0 && !q.events[0].at.After(combatNow())
}

func pvpKey(pl *Player) *uint64 {
	key := wireKeyOf(pl)
	return &key
}

// cast 站在原地出招（zs_normal_00 是单体技：只作用于点选的目标），返回本人线路上的受理帧。
func (f *pvpFixture) cast(pl *Player, skill string, target *Player) []string {
	pos := pl.roleState.Position
	f.s.handleSkillCast(pl, castMessage(skill, float32(pos[0]), 5, float32(pos[2]), float32(math.Pi/2),
		pvpKey(target), float32(pos[0]+1), 5, float32(pos[2])))
	return f.take(pl)
}

// castArea 放自身范围技（不点目标；射程 5，站位的 1m 内都在范围内）。
func (f *pvpFixture) castArea(pl *Player) []string {
	pos := pl.roleState.Position
	f.s.handleSkillCast(pl, castMessage(areaSkill, float32(pos[0]), 5, float32(pos[2]), float32(math.Pi/2),
		nil, 0, 0, 0))
	return f.take(pl)
}

// strike a 出一招普攻打 b，放完两拍命中与收招；返回三人的帧序（受理帧不在内）。
func (f *pvpFixture) strike() (a, b, c []string) {
	f.cast(f.a, basicAttack, f.b)
	f.drain()
	f.pump(time.Second)
	return f.take(f.a), f.take(f.b), f.take(f.c)
}

func (f *pvpFixture) jianghu(pl *Player) { pl.roleState.PKMode = 2 }
func (f *pvpFixture) peace(pl *Player)   { pl.roleState.PKMode = 1 }

// setHP 直接改生存态（测试布景）；镜像基线跟着重记，免得布景本身被当成一次变化推给对端。
func (f *pvpFixture) setHP(pl *Player, hp, maxHP int) {
	st := &pl.combat
	st.mu.Lock()
	f.s.ensureLiveLocked(st, pl)
	st.ensureVitals(pl)
	st.live.hp, st.live.maxHP, st.live.hitHP = hp, maxHP, maxHP
	st.live.hpShown, st.live.hitShown = hpRatio(hp, maxHP), hpRatio(maxHP, maxHP)
	st.live.peerSeen = vitalsBaseline(nil, f.s.vitalsProps(pl, st))
	st.mu.Unlock()
}

func (f *pvpFixture) hp(pl *Player) (hp, hitHP, down int) {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.live.hp, st.live.hitHP, st.live.down
}

func (f *pvpFixture) joined(pl *Player) string { return strings.Join(f.take(pl), " | ") }

func want(parts ...string) string { return strings.Join(parts, " | ") }

// pvpCheck 一条线路的帧序与期望逐帧相同。
func pvpCheck(t *testing.T, line string, got []string, parts ...string) {
	t.Helper()
	if strings.Join(got, " | ") != want(parts...) {
		t.Errorf("%s 线帧序不符:\n got: %s\nwant: %s", line, strings.Join(got, " | "), want(parts...))
	}
}

func pvpHas(t *testing.T, line string, got []string, parts ...string) {
	t.Helper()
	joined := strings.Join(got, " | ")
	for _, part := range parts {
		if !strings.Contains(joined, part) {
			t.Errorf("%s 线缺 %q:\n got: %s", line, part, joined)
		}
	}
}

func pvpBefore(t *testing.T, line string, got []string, first, second string) {
	t.Helper()
	joined := strings.Join(got, " | ")
	if i, j := strings.Index(joined, first), strings.Index(joined, second); i < 0 || j < 0 || i > j {
		t.Errorf("%s 线 %q 应在 %q 之前:\n got: %s", line, first, second, joined)
	}
}

// pvpTips 攻击门的拒绝应答：冷却清扫帧（rec109 删行）之后的那几帧（官服 2513.293 也是
// 清扫在前、两条提示在后）。清扫有没有、删几行取决于冷却表此刻的状态，断言不看它。
func pvpTips(got []string) string {
	var tips []string
	for _, frame := range got {
		if strings.Contains(frame, ":rec109-row") {
			continue
		}
		tips = append(tips, frame)
	}
	return strings.Join(tips, " | ")
}

func pvpGm(t *testing.T, s *Server, fields ...string) string {
	t.Helper()
	client, server := net.Pipe()
	defer client.Close()
	done := make(chan string, 1)
	go func() {
		out, _ := io.ReadAll(client)
		done <- string(out)
	}()
	(&EchoConsole{srv: s}).gmCommand(server, fields)
	server.Close()
	return <-done
}

// ---- 攻击门 ----

// TestPvpPeaceGate 和平模式点玩家放单体技：清扫帧之后只回两条提示、没有受理帧（官服 A 线
// 2513.293；再按一次 2513.451 同样两条）。范围技不拦（无官服样本）：照常受理，过不了门的
// 玩家不进结算。
func TestPvpPeaceGate(t *testing.T) {
	f := newPvpFixture(t)
	f.peace(f.a)
	for press := 0; press < 2; press++ {
		f.pump(time.Second)
		if got := f.cast(f.a, basicAttack, f.b); pvpTips(got) != want("m1(i:2,s:8550)", "m1(i:2,s:9084)") {
			t.Fatalf("和平模式点玩家第 %d 次：%s", press+1, strings.Join(got, " | "))
		}
		if f.joined(f.b) != "" || f.joined(f.c) != "" {
			t.Fatalf("拒绝不该惊动别人：b=%s c=%s", f.joined(f.b), f.joined(f.c))
		}
	}
	// 范围技不拦（无官服样本，按「照常受理、逐个目标过门」处理）：b 和平模式打不了，
	// 不进结算；没带目标的招到拍只清 CurSkillID（官服 B 线 3153.199 → 3153.575），对端
	// 什么也收不到。
	f.pump(time.Second)
	if got := f.castArea(f.a); !strings.Contains(strings.Join(got, " | "), "a:CurSkillID="+areaSkill) {
		t.Fatalf("和平模式范围技应受理：%s", strings.Join(got, " | "))
	}
	f.drain()
	f.pump(2 * time.Second)
	pvpCheck(t, "a", f.take(f.a), "view41.1:CurTargetCount=0", "a:CurSkillID=")
	for _, pl := range []*Player{f.b, f.c} {
		if got := f.joined(pl); got != "" {
			t.Fatalf("和平模式范围技不该打中 b、也不该惊动别人：%s", got)
		}
	}
	if hp, _, _ := f.hp(f.b); hp != 1000 {
		t.Fatalf("b 掉血 %d", hp)
	}
}

// TestPvpFreshManTargetIsProtected 新手保护中的目标：江湖模式也打不了，只回 8551（帧形无样本，
// 按 m1 [2, 码]；进度 §129 待裁决）。
func TestPvpFreshManTargetIsProtected(t *testing.T) {
	f := newPvpFixture(t)
	f.jianghu(f.a)
	f.b.roleState.FreshManSettled = true
	if got := f.cast(f.a, basicAttack, f.b); pvpTips(got) != "m1(i:2,s:8551)" {
		t.Fatalf("保护中的目标：%s", pvpTips(got))
	}
}

// ---- 命中 / 招架 / 闪避的帧序 ----

// TestPvpLandedHitFrameOrder 进攻方命中（官服 A 线 2921.347 / B 线 2921.338 / 范围技 3011.322）：
//
//	a  首击 CurTargetCount → 受击者 LogicState=1 → 关系行加行 → 自己 LogicState=1 → FP+3 →
//	   SP+2（打人、对方没格挡）→ m24 17 → 连击 → m205；受击者的生存值 0x2D 跟在 m205 之后
//	b  关系行加行 → 自己 LogicState=1 → 攻方 LogicState=1 → 还击关系表加行 → SP+1 → 血 →
//	   自动选中攻方 → m24 17 → 淤血线 → m205。比值只在跨档时发：第二拍 998→996 仍是
//	   99%，只有 HP / HitHP 数值帧（官服 2918.842 / 2919.312）
//	c  旁观者只收公共帧，每帧一次；谁的私有帧都收不到
func TestPvpLandedHitFrameOrder(t *testing.T) {
	f := newPvpFixture(t)
	f.jianghu(f.a)
	a, b, c := f.strike()
	pvpCheck(t, "a", a,
		"view41.1:CurTargetCount=1", "b:LogicState=1", "a:rec114+row0{c0="+pvpKeyB+",c1=T}", "a:LogicState=1",
		"a:FP=3", "a:SP=2", pvpHit("b", "a", 2), "a:MaxHits=1", "m205(a,s:zs_normal_00,b)",
		"allprop(b:SP=1,HPRatio=99,HitHPRatio=99,LastObject=a)",
		"a:rec114[0.1]=T", "a:FP=6", "a:SP=4", pvpHit("b", "a", 2), "m24(a,i:10,i:2)", "a:MaxHits=2", "m205(a,s:zs_normal_00,b)",
		"allprop(b:SP=2)", "a:CurSkillID=")
	pvpCheck(t, "b", b,
		"b:rec114+row0{c0="+pvpKeyA+",c1=T}", "b:LogicState=1", "a:LogicState=1",
		"b:rec115+row0{c0="+pvpKeyA+",c1=T,c2=甲乙丙}", "b:SP=1", "b:HPRatio=99", "b:HP=998",
		"b:LastObject=a", "b:AutoSelectObject=a", pvpHit("b", "a", 2), "b:HitHPRatio=99", "b:HitHP=999",
		"m205(a,s:zs_normal_00,b)", "allprop(a:SP=2,FP=3,LastObject=b)",
		"b:rec114[0.1]=T", "b:rec115[0.1]=T", "b:SP=2", "b:HP=996", pvpHit("b", "a", 2), "b:HitHP=998",
		"m205(a,s:zs_normal_00,b)", "allprop(a:SP=4,FP=6)")
	pvpCheck(t, "c", c,
		"b:LogicState=1", "a:LogicState=1", pvpHit("b", "a", 2), "m205(a,s:zs_normal_00,b)", "allprop(a:SP=2,FP=3,LastObject=b)",
		"allprop(b:SP=1,HPRatio=99,HitHPRatio=99,LastObject=a)", pvpHit("b", "a", 2), "m205(a,s:zs_normal_00,b)",
		"allprop(a:SP=4,FP=6)", "allprop(b:SP=2)")
	if hp, hitHP, down := f.hp(f.b); hp != 996 || hitHP != 998 || down != 0 {
		t.Fatalf("b 血 %d 淤血线 %d 倒地 %d", hp, hitHP, down)
	}
}

// TestPvpParriedHitFrameOrder 受击者在招架：m24 8 → 受击者 SP+2 / 招架耐力 −5 / FP+2 / 血 →
// m24 17（穿透后 1 点）→ 连击 → m205；攻方不得战意也不得怒，但连击照记（官服 2911.011 /
// 2911.494：第二击被招架后 m24[A,10,2]）。怒的 +2 是用户裁决，官服帧是 +4。
func TestPvpParriedHitFrameOrder(t *testing.T) {
	f := newPvpFixture(t)
	f.jianghu(f.a)
	f.b.parryMu.Lock()
	f.b.parrying = true
	f.b.parryMu.Unlock()
	parried := "m24(b,i:8,i:1,a,s:zs_normal_00,w:丁戊己,w:甲乙丙)"
	a, b, _ := f.strike()
	pvpCheck(t, "a", a,
		"view41.1:CurTargetCount=1", "b:LogicState=1", "a:rec114+row0{c0="+pvpKeyB+",c1=T}", "a:LogicState=1",
		parried, pvpHit("b", "a", 1), "a:MaxHits=1", "m205(a,s:zs_normal_00,b)",
		"allprop(b:SP=2,ParryRatio=93,FP=2,HPRatio=99,LastObject=a)",
		"a:rec114[0.1]=T", parried, pvpHit("b", "a", 1), "m24(a,i:10,i:2)", "a:MaxHits=2", "m205(a,s:zs_normal_00,b)",
		"allprop(b:SP=4,ParryRatio=86,FP=4)", "a:CurSkillID=")
	pvpCheck(t, "b", b,
		"b:rec114+row0{c0="+pvpKeyA+",c1=T}", "b:LogicState=1", "a:LogicState=1",
		"b:rec115+row0{c0="+pvpKeyA+",c1=T,c2=甲乙丙}",
		parried, "b:SP=2", "b:ParryRatio=93", "b:ParryValue=67", "b:FP=2", "b:HPRatio=99", "b:HP=999",
		"b:LastObject=a", "b:AutoSelectObject=a", pvpHit("b", "a", 1), "m205(a,s:zs_normal_00,b)",
		"allprop(a:LastObject=b)",
		"b:rec114[0.1]=T", "b:rec115[0.1]=T", parried, "b:SP=4", "b:ParryRatio=86", "b:ParryValue=62",
		"b:FP=4", "b:HP=998", pvpHit("b", "a", 1), "m205(a,s:zs_normal_00,b)")
	if hp, hitHP, _ := f.hp(f.b); hp != 998 || hitHP != 1000 {
		t.Fatalf("招架不掉淤血线：血 %d 淤血线 %d", hp, hitHP)
	}
}

// TestPvpDodgeKeepsCast 目标闪避：攻方 FP+2（怒不动）→ m24[受击者,7,1,…,102]；施放不收束
// （官服范围技 3011.322：七拍全被闪、招没断、每拍进 m205）；受击者没有生存值变化。
func TestPvpDodgeKeepsCast(t *testing.T) {
	f := newPvpFixture(t)
	f.jianghu(f.a)
	combatRoll = func() float64 { return 0 }
	dodge := "m24(b,i:7,i:1,a,s:zs_normal_00,w:丁戊己,w:甲乙丙,i:102)"
	a, b, _ := f.strike()
	pvpCheck(t, "a", a,
		"view41.1:CurTargetCount=1", "b:LogicState=1", "a:rec114+row0{c0="+pvpKeyB+",c1=T}", "a:LogicState=1",
		"a:FP=2", dodge, "m205(a,s:zs_normal_00,b)",
		"a:rec114[0.1]=T", "a:FP=4", dodge, "m205(a,s:zs_normal_00,b)", "a:CurSkillID=")
	pvpCheck(t, "b", b,
		"b:rec114+row0{c0="+pvpKeyA+",c1=T}", "b:LogicState=1", "a:LogicState=1",
		"b:rec115+row0{c0="+pvpKeyA+",c1=T,c2=甲乙丙}", dodge, "m205(a,s:zs_normal_00,b)", "allprop(a:FP=2,LastObject=b)",
		"b:rec114[0.1]=T", "b:rec115[0.1]=T", dodge, "m205(a,s:zs_normal_00,b)", "allprop(a:FP=4)")
	if hp, hitHP, _ := f.hp(f.b); hp != 1000 || hitHP != 1000 {
		t.Fatalf("闪避不掉血：血 %d 淤血线 %d", hp, hitHP)
	}
}

// TestPvpAoePlayerBeforeNpc 范围技同时打中玩家与 NPC：玩家目标先结算，m205 里玩家排在 NPC
// 前面（官服 3011.322）。NPC 那一段的帧序归战斗夹具的用例管。
func TestPvpAoePlayerBeforeNpc(t *testing.T) {
	f := newPvpFixture(t)
	f.jianghu(f.a)
	spawnCombatMonster(f.s, f.scene, 0x0E000101, 101.5, 5, 200, "400")
	f.castArea(f.a)
	f.drain()
	f.pump(2 * time.Second)
	a := f.take(f.a)
	pvpBefore(t, "a", a, "view41.1:CurTargetCount=2", "b:LogicState=1")
	pvpBefore(t, "a", a, "b:LogicState=1", "a:rec114+row0")
	pvpBefore(t, "a", a, "a:LogicState=1", "m24(b,i:17,")
	pvpBefore(t, "a", a, "m24(b,i:17,", "npc:LogicState=1")
	pvpBefore(t, "a", a, "npc:LogicState=1", "m205(a,s:"+areaSkill+",b,npc)")
	if hp, _, _ := f.hp(f.b); hp >= 1000 {
		t.Fatalf("b 应掉血：%d", hp)
	}
	// 攻方的公共帧（LogicState=1）对端只收一份：本人镜像转过，不再进 NPC 广播那一份。
	if got := f.joined(f.c); strings.Count(got, "a:LogicState=1") != 1 {
		t.Fatalf("旁观者应收一份 a:LogicState=1：%s", got)
	}
}

// TestFrameSinkSubjectIsAudience 帧汇里主体就是本人（audience）的帧：私有帧只到本人，对端与
// 旁观者都收不到；公共帧本人一份、对端各一份（本人镜像转过，不重发）。
func TestFrameSinkSubjectIsAudience(t *testing.T) {
	f := newPvpFixture(t)
	prop := func(name string, value entergen.PropertyValue) []byte {
		frame, err := entergen.ObjectPropertyFrame(pvpIDA.objectID, pvpIDA.ownerID, 0,
			[]entergen.IndexedProperty{entergen.NamedProperty(name, value)})
		if err != nil {
			t.Fatal(err)
		}
		return frame
	}
	k := f.s.sinkFor(f.a)
	k.playerPrivate(f.a, prop("SP", entergen.Int32Value(7)), nil)
	k.player(f.a, prop("LogicState", entergen.ByteValue(1)), nil)
	k.flush()
	pvpCheck(t, "a", f.take(f.a), "a:SP=7", "a:LogicState=1")
	pvpCheck(t, "b", f.take(f.b), "a:LogicState=1")
	pvpCheck(t, "c", f.take(f.c), "a:LogicState=1")
}

// ---- 重伤 / 休克 / 起身 ----

// TestPvpInjuryThenDeathThenRelive 血打空 → 重伤；重伤后再中一招 → 休克（官服 B 线
// 3115.148 / 3131.832）；休克的人不出招、别人还能对他出招（没有命中帧）；gm relive 起身。
func TestPvpInjuryThenDeathThenRelive(t *testing.T) {
	f := newPvpFixture(t)
	f.jianghu(f.a)
	f.setHP(f.b, 3, 1000)
	a, b, _ := f.strike() // 第一拍 3→1，第二拍打空
	pvpCheck(t, "a", a,
		"view41.1:CurTargetCount=1", "b:LogicState=1", "a:rec114+row0{c0="+pvpKeyB+",c1=T}", "a:LogicState=1",
		"a:FP=3", "a:SP=2", pvpHit("b", "a", 2), "a:MaxHits=1", "m205(a,s:zs_normal_00,b)",
		"allprop(b:SP=1,HitHPRatio=99,LastObject=a)",
		"a:rec114[0.1]=T", "a:FP=6", "a:SP=4", pvpHit("b", "a", 1), "b:LogicState=121", "b:State=hurt_spitout",
		"m1(i:2,s:30220,w:丁戊己)", "m18(b,s:hurt_half,i:0,a)",
		"m205(a,s:zs_normal_00,b)", "allprop(b:SP=2,HitHPRatio=50,CantAttack=1)", "a:CurSkillID=")
	pvpCheck(t, "b", b,
		"b:rec114+row0{c0="+pvpKeyA+",c1=T}", "b:LogicState=1", "a:LogicState=1",
		"b:rec115+row0{c0="+pvpKeyA+",c1=T,c2=甲乙丙}", "b:SP=1", "b:HP=1",
		"b:LastObject=a", "b:AutoSelectObject=a", pvpHit("b", "a", 2), "b:HitHPRatio=99", "b:HitHP=999",
		"m205(a,s:zs_normal_00,b)", "allprop(a:SP=2,FP=3,LastObject=b)",
		"b:rec114[0.1]=T", "b:rec115[0.1]=T", "b:SP=2", "b:HP=0", pvpHit("b", "a", 1), "b:HitHPRatio=50", "b:HitHP=500",
		"b:LogicState=121", "b:State=hurt_spitout", "b:CantAttack=1", "m18(b,s:hurt_half,i:0,a)",
		"m205(a,s:zs_normal_00,b)", "allprop(a:SP=4,FP=6)")
	if hp, hitHP, down := f.hp(f.b); hp != 0 || hitHP != 500 || down != logicInjury {
		t.Fatalf("重伤：血 %d 淤血线 %d 倒地 %d", hp, hitHP, down)
	}
	// 倒着的人不出招：零应答。
	f.pump(2 * time.Second)
	if got := f.cast(f.b, basicAttack, f.a); len(got) != 0 {
		t.Fatalf("重伤中出招应零应答：%s", strings.Join(got, " | "))
	}
	// 重伤后再中一招 → 休克（a 不是正当防卫：b 的还击关系表里 a 的行照刷新——倒地期间
	// 挨的不正当的打也记，起身后仍可还手）。
	if got := f.cast(f.a, basicAttack, f.b); !strings.Contains(strings.Join(got, " | "), "a:CurSkillID=zs_normal_00") {
		t.Fatalf("对重伤的人出招应受理：%s", strings.Join(got, " | "))
	}
	f.drain()
	f.pump(time.Second)
	pvpCheck(t, "a", f.take(f.a),
		"view41.1:CurTargetCount=1", "b:LogicState=121", "b:LogicState=121", "a:rec114[0.1]=T", "a:FP=9", "a:SP=6",
		"m1(i:2,s:30207,w:丁戊己)", "m24(a,i:15,i:1)", "m1(i:1,s:19638)", "m1(i:27,s:90078,s:BaseEvent_1,s:group_karma_2)",
		"a:rec114-row0", "m24(b,i:29,a,w:丁戊己,w:甲乙丙)", "b:LogicState=120", "m18(b,s:hurt_half,i:0,a)",
		"m205(a,s:zs_normal_00,b)", "allprop(b:SP=0,HitHPRatio=0,MPRatio=0,CantAttack=0,Dead=1)",
		"a:CurSkillID=", "a:CurSkillTarget=o:0/0")
	pvpCheck(t, "b", f.take(f.b),
		"b:LogicState=121", "b:LogicState=121", "b:rec115[0.1]=T", "m24(b,i:29,a,w:丁戊己,w:甲乙丙)", "b:LogicState=120",
		"m18(b,s:hurt_half,i:0,a)", "b:SP=0", "b:MPRatio=0", "b:MP=0", "b:Dead=1",
		"b:CantAttack=0", "b:HitHPRatio=0", "b:HitHP=0",
		"m205(a,s:zs_normal_00,b)", "allprop(a:SP=6,FP=9)", "a:CurSkillTarget=o:0/0")
	if hp, hitHP, down := f.hp(f.b); hp != 0 || hitHP != 0 || down != logicDied {
		t.Fatalf("休克：血 %d 淤血线 %d 倒地 %d", hp, hitHP, down)
	}
	// 击杀后攻方 3s 进警戒态；受击者倒着：脱战计时已作废，过完 10s / 12s 也不删关系行、不进
	// 警戒态（它的线路上只该有攻方的镜像帧）。
	f.pump(14 * time.Second)
	pvpHas(t, "a", f.take(f.a), "a:LogicState=2")
	for _, frame := range f.take(f.b) {
		if strings.HasPrefix(frame, "b:") || strings.HasPrefix(frame, "allprop(b:") {
			t.Fatalf("休克的人不该脱战进警戒态：%s", frame)
		}
	}
	// 休克的人：别人还能对他出招（受理、没有命中帧、他的状态不变），自己仍然出不了招。
	if got := f.cast(f.a, basicAttack, f.b); !strings.Contains(strings.Join(got, " | "), "a:CurSkillID=zs_normal_00") {
		t.Fatalf("对休克的人出招应受理：%s", strings.Join(got, " | "))
	}
	f.drain()
	f.pump(time.Second)
	pvpCheck(t, "a", f.take(f.a), "view41.1:CurTargetCount=0", "a:CurSkillID=", "a:CurSkillTarget=o:0/0")
	if got := f.joined(f.b) + f.joined(f.c); strings.Contains(got, "m24(b,") || strings.Contains(got, "m205") {
		t.Fatalf("打休克的人不该有命中帧：%s", got)
	}
	if hp, hitHP, down := f.hp(f.b); hp != 0 || hitHP != 0 || down != logicDied {
		t.Fatalf("休克的人挨打后状态不该变：血 %d 淤血线 %d 倒地 %d", hp, hitHP, down)
	}
	if got := f.cast(f.b, basicAttack, f.a); len(got) != 0 {
		t.Fatalf("休克中出招应零应答：%s", strings.Join(got, " | "))
	}
	// gm relive 起身（起身帧无官服样本）：倒地期间留着的关系行删掉 → 血 / 淤血线 / 蓝回满、
	// Dead=0、CantAttack=0、State=""、LogicState=0；对端收比值与倒地位。
	if got := pvpGm(t, f.s, "relive", "丁戊己"); !strings.Contains(got, "已起身") {
		t.Fatalf("gm relive 应答：%q", got)
	}
	pvpCheck(t, "b", f.take(f.b),
		"b:rec114-row0", "b:HitHPRatio=100", "b:HitHP=1000", "b:HPRatio=100", "b:HP=1000",
		fmt.Sprintf("b:MPRatio=100 | b:MP=%d", playerMaxMP(f.b)), "b:Dead=0", "b:CantAttack=0", "b:State=", "b:LogicState=0")
	pvpHas(t, "c", f.take(f.c), "b:State= | b:LogicState=0",
		"allprop(b:HPRatio=100,HitHPRatio=100,MPRatio=100,Dead=0)") // CantAttack 休克时已回 0，没变不发
	if hp, hitHP, down := f.hp(f.b); hp != 1000 || hitHP != 1000 || down != 0 {
		t.Fatalf("起身后：血 %d 淤血线 %d 倒地 %d", hp, hitHP, down)
	}
	// 起身后的还手：a 不正当打过 b，b 的还击关系表里留着 a（120s 内）——和平模式也受理，
	// 且算正当防卫（SP+2，不是战意）。
	if got := f.cast(f.b, basicAttack, f.a); !strings.Contains(strings.Join(got, " | "), "b:CurSkillID=zs_normal_00") {
		t.Fatalf("起身后应能正当防卫：%s", strings.Join(got, " | "))
	}
	f.drain()
	f.pump(time.Second)
	pvpHas(t, "b", f.take(f.b), "b:SP=2")
}

// TestPvpInjuryLinger 重伤 3 秒后受击状态清空、怒气归零，人仍是重伤（官服 B 线
// 3115.148 击成重伤 → 3118.219 State="" → 3118.315 SP=0）。本人线路上的帧没有官服样本，
// 按对端收到的那两帧发。
func TestPvpInjuryLinger(t *testing.T) {
	f := newPvpFixture(t)
	f.jianghu(f.a)
	f.setHP(f.b, 3, 1000)
	f.strike()
	f.drain()
	f.pump(2 * time.Second)
	if f.joined(f.b)+f.joined(f.c) != "" {
		t.Fatal("重伤 2s 内不该有帧")
	}
	f.pump(1100 * time.Millisecond)
	pvpCheck(t, "b", f.take(f.b), "b:State=", "b:SP=0")
	pvpCheck(t, "c", f.take(f.c), "b:State=", "allprop(b:SP=0)")
	if _, _, down := f.hp(f.b); down != logicInjury {
		t.Fatalf("3s 后仍是重伤：%d", down)
	}
	if got := f.cast(f.b, basicAttack, f.a); len(got) != 0 {
		t.Fatalf("重伤中出招应零应答：%s", strings.Join(got, " | "))
	}
	// 到点之前休克：定时器作废，休克之后不该再发 State。
	if got := pvpGm(t, f.s, "relive", "丁戊己"); !strings.Contains(got, "已起身") {
		t.Fatalf("gm relive 应答：%q", got)
	}
	f.drain()
	f.pump(time.Second)
	f.setHP(f.b, 3, 1000)
	f.strike()
	f.drain()
	f.pump(time.Second)
	f.cast(f.a, basicAttack, f.b)
	f.drain()
	f.pump(4 * time.Second)
	if got := f.joined(f.b) + f.joined(f.c); strings.Contains(got, "b:State=") {
		t.Fatalf("休克后不该再清 State：%s", got)
	}
	if _, _, down := f.hp(f.b); down != logicDied {
		t.Fatalf("应已休克：%d", down)
	}
}

// TestPvpInjuryLingerStale 重伤 → 起身 → 3 秒内再次被击成重伤：上一次的定时器到点不该清
// 这一次的受击状态（倒地序号已变），第二次重伤满 3 秒才清。
func TestPvpInjuryLingerStale(t *testing.T) {
	f := newPvpFixture(t)
	f.jianghu(f.a)
	f.setHP(f.b, 3, 1000)
	f.strike() // 第二拍重伤（≈0.4s），定时器排在 ≈3.4s
	f.drain()
	f.pump(1600 * time.Millisecond) // a 的冷却（1.2s）已过
	if got := pvpGm(t, f.s, "relive", "丁戊己"); !strings.Contains(got, "已起身") {
		t.Fatalf("gm relive 应答：%q", got)
	}
	f.drain()
	f.setHP(f.b, 3, 1000)
	// ≈3.6s 再次重伤（收招前那一拍；定时器排在它之后 3s）。两次重伤的定时器分别在
	// ≈3～4s 与 ≈5.6～6.6s 之间到点。
	f.strike()
	f.pump(1200 * time.Millisecond) // ≈4.8s：第一次的定时器已到点（这次重伤还没满 3 秒）
	if got := f.joined(f.b) + f.joined(f.c); got != "" {
		t.Fatalf("起身前排的定时器不该清这一次的受击状态：%s", got)
	}
	f.pump(2500 * time.Millisecond) // ≈7.3s：第二次的到点
	pvpCheck(t, "b", f.take(f.b), "b:State=", "b:SP=0")
	pvpCheck(t, "c", f.take(f.c), "b:State=", "allprop(b:SP=0)")
}

// ---- 正当防卫 ----

// TestPvpJustifiedDefense 和平模式的人被江湖模式的打过之后还手：受理（官服 B 线 3115.148 /
// 3131.832，B 全程和平）；命中得怒 SP+2 而不是战意；他的还手不算新的进攻（对方表里不记他）；
// 受击者在打坐：进战斗态后退坐（LogicState=1 → 0 → m24 41 → 1）；击成重伤的文案走「正当防卫
// 下」；再击一招休克：攻方关系行删、还击关系表里他的行删；原先的进攻方再动手仍是进攻；
// 时效过了（120s）和平模式再被拒。
func TestPvpJustifiedDefense(t *testing.T) {
	f := newPvpFixture(t)
	f.jianghu(f.a)
	// 还没被打过：和平模式打不了。
	if got := f.cast(f.b, basicAttack, f.a); pvpTips(got) != want("m1(i:2,s:8550)", "m1(i:2,s:9084)") {
		t.Fatalf("没被打过就还手：%s", pvpTips(got))
	}
	// a 动手；停手后脱战、坐下（官服 3115.148 之前 A 的处境：打坐中）。之后又过了 86 秒 b 才
	// 还手（官服：A 最后一次动手到 B 的两击是 86s / 102s，时效至少这么长）。
	f.strike()
	f.pump(14 * time.Second)
	f.drain()
	f.pump(86 * time.Second)
	f.drain()
	f.setHP(f.a, 3, 1000)
	f.s.handleSitcross(f.a, pvpSitIn())
	if got := f.joined(f.a); got != "a:LogicState=102 | m24(a,i:40,s:dazuo_old)" {
		t.Fatalf("打坐进入：%s", got)
	}
	// b 还手：受理。
	if got := f.cast(f.b, basicAttack, f.a); !strings.Contains(strings.Join(got, " | "), "b:CurSkillID=zs_normal_00") {
		t.Fatalf("正当防卫应受理：%s", strings.Join(got, " | "))
	}
	f.drain()
	f.pump(time.Second)
	a, b := f.take(f.a), f.take(f.b)
	pvpCheck(t, "b", b,
		"view41.1:CurTargetCount=1", "a:LogicState=1", "b:rec114+row0{c0="+pvpKeyA+",c1=T}", "b:LogicState=1", "b:SP=2",
		"a:LogicState=0", "m24(a,i:41,s:dazuo_old)", "a:LogicState=1",
		pvpHit("a", "b", 2), "b:MaxHits=1", "m205(b,s:zs_normal_00,a)", "allprop(a:SP=1,HitHPRatio=99)",
		"b:rec114[0.1]=T", "b:SP=4",
		pvpHit("a", "b", 1), "a:LogicState=121", "a:State=hurt_spitout", "m1(i:2,s:30222,w:甲乙丙)",
		"m18(a,s:hurt_half,i:0,b)", "m205(b,s:zs_normal_00,a)",
		"allprop(a:SP=2,HitHPRatio=50,CantAttack=1)", "b:CurSkillID=")
	// 被还手的人（原先的进攻方）线路：自己的关系行加 / 刷新、得怒，但表里不记对方——对方是防卫。
	pvpCheck(t, "a", a,
		"a:rec114+row0{c0="+pvpKeyB+",c1=T}", "a:LogicState=1", "b:LogicState=1",
		"a:LogicState=0", "m24(a,i:41,s:dazuo_old)", "a:LogicState=1",
		"a:SP=1", "a:HP=1", pvpHit("a", "b", 2), "a:HitHPRatio=99", "a:HitHP=999",
		"m205(b,s:zs_normal_00,a)", "allprop(b:SP=2)",
		"a:rec114[0.1]=T", "a:SP=2", "a:HP=0", pvpHit("a", "b", 1), "a:HitHPRatio=50", "a:HitHP=500",
		"a:LogicState=121", "a:State=hurt_spitout", "a:CantAttack=1", "m18(a,s:hurt_half,i:0,b)",
		"m205(b,s:zs_normal_00,a)", "allprop(b:SP=4)")
	// 再击一招 → 休克（官服 B 线 3131.832：文案 30203 → m24 15 → 两条落账提示 → rec114 删行
	// → rec115 删行 → m24 29 → LogicState=120 → m18 → m205）。
	f.pump(2 * time.Second)
	f.drain()
	if got := f.cast(f.b, basicAttack, f.a); !strings.Contains(strings.Join(got, " | "), "b:CurSkillID=zs_normal_00") {
		t.Fatalf("对重伤的人出招应受理：%s", strings.Join(got, " | "))
	}
	f.drain()
	f.pump(time.Second)
	pvpCheck(t, "b", f.take(f.b),
		"view41.1:CurTargetCount=1", "a:LogicState=121", "a:LogicState=121", "b:rec114[0.1]=T", "b:SP=6",
		"m1(i:2,s:30203,w:甲乙丙)", "m24(b,i:15,i:1)", "m1(i:1,s:19638)", "m1(i:27,s:90078,s:BaseEvent_1,s:group_karma_2)",
		"b:rec114-row0", "b:rec115-row0", "m24(a,i:29,b,w:甲乙丙,w:丁戊己)", "a:LogicState=120",
		"m18(a,s:hurt_half,i:0,b)", "m205(b,s:zs_normal_00,a)",
		"allprop(a:SP=0,HitHPRatio=0,MPRatio=0,CantAttack=0,Dead=1)", "b:CurSkillID=", "b:CurSkillTarget=o:0/0")
	pvpCheck(t, "a", f.take(f.a),
		"a:LogicState=121", "a:LogicState=121", "m24(a,i:29,b,w:甲乙丙,w:丁戊己)", "a:LogicState=120",
		"m18(a,s:hurt_half,i:0,b)", "a:SP=0", "a:MPRatio=0", "a:MP=0", "a:Dead=1",
		"a:CantAttack=0", "a:HitHPRatio=0", "a:HitHP=0",
		"m205(b,s:zs_normal_00,a)", "allprop(b:SP=6)", "b:CurSkillTarget=o:0/0")
	// 击杀后攻方 3s 进警戒态。
	f.pump(4 * time.Second)
	pvpHas(t, "b", f.take(f.b), "b:LogicState=2")
	f.drain()
	// 原先的进攻方起身后（江湖模式不受门限）再动手：仍是进攻——战意 FP+3；打人命中的怒 +2
	// 进攻方与防卫方同值（用户裁决，官服帧进攻方怒不动）；b 的还击关系表重新记他
	// （b 击杀 a 的那一拍删过他的行：官服 3131.832 rec115 删行）。
	if got := pvpGm(t, f.s, "relive", "甲乙丙"); !strings.Contains(got, "已起身") {
		t.Fatalf("gm relive 应答：%q", got)
	}
	f.drain()
	if got := f.cast(f.a, basicAttack, f.b); !strings.Contains(strings.Join(got, " | "), "a:CurSkillID=zs_normal_00") {
		t.Fatalf("江湖模式出招应受理：%s", strings.Join(got, " | "))
	}
	f.drain()
	f.pump(time.Second)
	if got := f.joined(f.b); !strings.Contains(got, "b:rec115+row0{c0="+pvpKeyA+",c1=T,c2=甲乙丙}") {
		t.Fatalf("b 的还击关系表应重新加行：%s", got)
	}
	if got := f.joined(f.a); !strings.Contains(got, "a:FP=3 | a:SP=2") {
		t.Fatalf("原进攻方再动手应得战意与怒（FP+3、SP+2）：%s", got)
	}
	// 时效 120s：过了之后和平模式再被拒。
	f.pump(130 * time.Second)
	f.drain()
	if got := f.cast(f.b, basicAttack, f.a); pvpTips(got) != want("m1(i:2,s:8550)", "m1(i:2,s:9084)") {
		t.Fatalf("时效过了：%s", pvpTips(got))
	}
}

// ---- 脱战 ----

// TestPvpCalm 玩家对手的脱战（官服 10.04s / 9.96s 删行、12.0～13.1s 进警戒态）：3s 检查照旧
// 空转，10s 关系行全删，再 2s 双方进警戒态、战意 / 怒清零。
func TestPvpCalm(t *testing.T) {
	f := newPvpFixture(t)
	f.jianghu(f.a)
	f.strike()
	f.pump(3 * time.Second)
	if f.joined(f.a)+f.joined(f.b) != "" {
		t.Fatal("停手 3s 不该有任何帧")
	}
	f.pump(5 * time.Second)
	if f.joined(f.a)+f.joined(f.b) != "" {
		t.Fatal("NPC 对手是 5s 删行；玩家对手要等 10s")
	}
	f.pump(3 * time.Second)
	if got := f.joined(f.a); got != "a:rec114-row0" {
		t.Fatalf("10s 攻方删行：%s", got)
	}
	if got := f.joined(f.b); got != "b:rec114-row0" {
		t.Fatalf("10s 受击方删行：%s", got)
	}
	f.pump(2 * time.Second)
	pvpHas(t, "a", f.take(f.a), "a:LogicState=2", "a:FP=0", "a:SP=0", "allprop(b:SP=0)")
	pvpHas(t, "b", f.take(f.b), "b:LogicState=2", "b:SP=0", "a:LogicState=2")
	pvpHas(t, "c", f.take(f.c), "a:LogicState=2", "b:LogicState=2", "allprop(a:SP=0,FP=0)", "allprop(b:SP=0)")
}

// ---- 淤血与回血 ----

// TestPvpBruiseRegen 被打后淤血线低于上限：战斗中回血回不到线上；脱战后淤血线随回血
// 一起退（官服 3058.686：HitHPRatio → HitHP → HPRatio → HP）；打坐不看线、把线抬到血量。
func TestPvpBruiseRegen(t *testing.T) {
	f := newPvpFixture(t)
	f.jianghu(f.a)
	f.b.roleState.Sta = 100 // 回血 2.0/秒
	f.strike()
	if hp, hitHP, _ := f.hp(f.b); hp != 996 || hitHP != 998 {
		t.Fatalf("战后：血 %d 淤血线 %d", hp, hitHP)
	}
	for i := 0; i < 3; i++ {
		f.s.combatTick()
	}
	// 回到线上就停；996→998 比值没跨档，只有数值帧。
	if got := f.joined(f.b); got != "b:HP=998" {
		t.Fatalf("战斗中回血到线就停：%s", got)
	}
	if hp, hitHP, _ := f.hp(f.b); hp != 998 || hitHP != 998 {
		t.Fatalf("战斗中淤血线不退：血 %d 淤血线 %d", hp, hitHP)
	}
	// 脱战后：淤血线跟着这一跳的回复一起退回上限。
	f.pump(14 * time.Second)
	f.drain()
	f.s.combatTick()
	if got := f.joined(f.b); got != "b:HitHPRatio=100 | b:HitHP=1000 | b:HPRatio=100 | b:HP=1000" {
		t.Fatalf("脱战后淤血线随回血退回上限：%s", got)
	}
	// 再打一次，打坐：不看线，把线抬到血量。
	f.pump(12 * time.Second)
	f.drain()
	f.setHP(f.b, 1000, 1000)
	f.strike()
	f.pump(14 * time.Second)
	f.drain()
	f.s.handleSitcross(f.b, pvpSitIn())
	if got := f.joined(f.b); got != "b:LogicState=102 | m24(b,i:40,s:dazuo_old)" {
		t.Fatalf("打坐进入：%s", got)
	}
	f.s.combatTick()
	if got := f.joined(f.b); got != "b:HitHPRatio=100 | b:HitHP=1000 | b:HPRatio=100 | b:HP=1000 | m24(b,i:16,i:4,i:96,i:0,s:zs_default_01,s:SkillNormal,w:丁戊己,w:丁戊己)" {
		t.Fatalf("打坐抬淤血线：%s", got)
	}
}

// ---- 纯函数 ----

func TestPvpHurtPlayerLocked(t *testing.T) {
	cases := []struct {
		hp, maxHP, hitHP, down, damage int
		lost, downAfter, hitAfter      int
	}{
		{100, 100, 100, 0, 6, 6, 0, 97},               // 6→3
		{100, 100, 100, 0, 9, 9, 0, 96},               // 9→4
		{100, 100, 100, 0, 4, 4, 0, 98},               // 4→2
		{100, 100, 100, 0, 2, 2, 0, 99},               // 2→1
		{100, 100, 100, 0, 1, 1, 0, 100},              // 招架后的 1 点：淤血线不动
		{3, 100, 100, 0, 6, 3, logicInjury, 50},       // 血打空 → 重伤，淤血线＝上限一半
		{0, 100, 50, logicInjury, 6, 0, logicDied, 0}, // 重伤后再中一招 → 休克，淤血线 0
	}
	for i, c := range cases {
		live := playerLive{hp: c.hp, maxHP: c.maxHP, hitHP: c.hitHP, down: c.down}
		lost, down := hurtPlayerLocked(&live, c.damage)
		if lost != c.lost || down != c.downAfter || live.hp != c.hp-c.lost || live.hitHP != c.hitAfter || live.down != c.downAfter {
			t.Errorf("case %d: lost %d down %d hp %d hitHP %d downState %d", i, lost, down, live.hp, live.hitHP, live.down)
		}
	}
	// 休克的人再挨打：什么都不发生（回 0, 0，不重走休克那一簇）。
	dead := playerLive{hp: 0, maxHP: 100, hitHP: 0, down: logicDied}
	if lost, down := hurtPlayerLocked(&dead, 6); lost != 0 || down != 0 || dead.down != logicDied || dead.hitHP != 0 {
		t.Errorf("休克的人挨打：lost %d down %d 态 %+v", lost, down, dead)
	}
}

func TestPvpBruiseLineAndHitRoom(t *testing.T) {
	if got := bruiseLine(&playerLive{maxHP: 100, hitHP: 0}); got != 100 {
		t.Errorf("淤血线没建过＝没有淤血：%d", got)
	}
	if got := bruiseLine(&playerLive{maxHP: 100, hitHP: 40}); got != 40 {
		t.Errorf("淤血线：%d", got)
	}
	if got := bruiseLine(&playerLive{maxHP: 100, hitHP: 40, down: logicInjury}); got != 100 {
		t.Errorf("倒地不设线：%d", got)
	}
	if got := bruiseLine(&playerLive{maxHP: 100, hitHP: 140}); got != 100 {
		t.Errorf("线不超过上限：%d", got)
	}
	for _, c := range []struct {
		hitCount, players, room int
	}{{0, 0, -1}, {0, 2, -1}, {3, 1, 2}, {1, 1, 0}, {2, 5, 0}} {
		if got := hitRoom(skilldata.Definition{HitCount: c.hitCount}, c.players); got != c.room {
			t.Errorf("HitCount %d 玩家 %d：NPC 名额 %d", c.hitCount, c.players, got)
		}
	}
	if downStateText(logicInjury, true) != pvpHurtSpitout || downStateText(logicInjury, false) != "" ||
		downStateText(logicDied, true) != "" || downStateText(0, false) != "" {
		t.Error("倒地态的 State")
	}
	if pvpDownMessage(true, "just", "plain") != "just" || pvpDownMessage(false, "just", "plain") != "plain" {
		t.Error("击倒文案的选择")
	}
}

// TestPvpRatioChangeFrames 比值帧只在跨档时发（官服 2916.118 / 2918.842 / 2919.312）：血
// 1000→998 发 HPRatio=99，998→996 不发；淤血线同理。
func TestPvpRatioChangeFrames(t *testing.T) {
	live := playerLive{hp: 1000, maxHP: 1000, hitHP: 1000, hpShown: 100, hitShown: 100}
	live.hp, live.hitHP = 998, 999
	if r, ok := live.hpRatioChange(); !ok || r != 99 {
		t.Errorf("血跨档应发比值：%d %t", r, ok)
	}
	if r, ok := live.hitRatioChange(); !ok || r != 99 {
		t.Errorf("淤血线跨档应发比值：%d %t", r, ok)
	}
	live.hp, live.hitHP = 996, 998
	if _, ok := live.hpRatioChange(); ok {
		t.Error("血同档不该发比值")
	}
	if _, ok := live.hitRatioChange(); ok {
		t.Error("淤血线同档不该发比值")
	}
	live.hp = 0
	if r, ok := live.hpRatioChange(); !ok || r != 0 {
		t.Errorf("回到 0 档要发：%d %t", r, ok)
	}
}

// TestMirrorSelfFrame 本人镜像的白名单：主体是自己、单属性、属性号在公开状态位里的 0x10；
// 消息号在白名单里且主体是自己的自定义帧。Dead / CantAttack 官服走 0x2D（vitalsProps），
// 不按 0x10 再转一份。
func TestMirrorSelfFrame(t *testing.T) {
	f := newPvpFixture(t)
	prop := func(name string, value entergen.PropertyValue) []byte {
		frame, err := entergen.ObjectPropertyFrame(pvpIDA.objectID, pvpIDA.ownerID, 0,
			[]entergen.IndexedProperty{entergen.NamedProperty(name, value)})
		if err != nil {
			t.Fatal(err)
		}
		return frame
	}
	custom := func(id int32, values ...entergen.CustomValue) []byte {
		frame, err := entergen.CustomMessageFrame(id, values...)
		if err != nil {
			t.Fatal(err)
		}
		return frame
	}
	self := entergen.CustomObject(pvpIDA.objectID, pvpIDA.ownerID)
	other := entergen.CustomObject(pvpIDB.objectID, pvpIDB.ownerID)
	for name, frame := range map[string][]byte{
		"LogicState":         prop("LogicState", entergen.ByteValue(1)), // 15 字节：字节值单属性帧
		"InParry":            prop("InParry", entergen.Int32Value(0)),
		"CurSkillTarget":     prop("CurSkillTarget", entergen.ObjectValue(pvpIDB.objectID, pvpIDB.ownerID)),
		"CurSkillCanNoLimit": prop("CurSkillCanNoLimit", entergen.ByteValue(1)),
		"State":              prop("State", entergen.StringValue("hurt_spitout")),
		"CantBeSkillLocked":  prop("CantBeSkillLocked", entergen.ByteValue(1)),
		"m20":                custom(20, self, entergen.CustomString("x")),
		"m205":               custom(205, self, entergen.CustomString("x")),
		"m18":                custom(18, self, entergen.CustomString("hurt_half")),
		"m19":                custom(19, self, entergen.CustomString("x")),
		"m337":               custom(337, self, entergen.CustomFloat32(1), entergen.CustomFloat32(2), entergen.CustomFloat32(3), entergen.CustomFloat32(0.5), entergen.CustomInt(0)),
	} {
		if !mirrorSelfFrame(f.a, frame) {
			t.Errorf("%s 是本人公共帧，应镜像", name)
		}
		if mirrorSelfFrame(f.b, frame) {
			t.Errorf("%s 主体是 a，不该按 b 镜像", name)
		}
	}
	for name, frame := range map[string][]byte{
		"Dead":           prop("Dead", entergen.ByteValue(1)),           // 走 0x2D
		"CantAttack":     prop("CantAttack", entergen.ByteValue(1)),     // 走 0x2D
		"FP":             prop("FP", entergen.Int32Value(3)),            // 私有生存值
		"CurSkillID":     prop("CurSkillID", entergen.StringValue("x")), // 只给本人
		"BufferInfo3":    prop("BufferInfo3", entergen.StringValue("x")),
		"m1":             custom(1, entergen.CustomInt(2), entergen.CustomString("8550")),
		"m24":            custom(24, self, entergen.CustomInt(17)),
		"m169":           custom(169, entergen.CustomInt(0), entergen.CustomString("x"), self),
		"m20_about_b":    custom(20, other, entergen.CustomString("x")),
		"truncated_0x1e": custom(205)[:16],
		"too_short_0x10": prop("LogicState", entergen.ByteValue(1))[:12],
	} {
		if mirrorSelfFrame(f.a, frame) {
			t.Errorf("%s 不该镜像", name)
		}
	}
}

// ---- 2026-12-09 审查补例（进度 §129 审查记录）----

// TestPvpFallCancelsCastForPeers 受击者在出招途中被击倒：在途的施放作废（CurSkillID="" →
// CurSkillTarget=0 只给受击者），其中夹着的公开状态位对端也收得到（与攻方自己的收招帧
// 同一口径；此前这一路不过镜像，旁人眼里的受击者一直指着旧目标）。
func TestPvpFallCancelsCastForPeers(t *testing.T) {
	f := newPvpFixture(t)
	f.jianghu(f.a)
	f.jianghu(f.b)
	f.setHP(f.b, 2, 1000) // a 的第一拍就打空
	// b 先出招（两拍），a 紧跟着出招：同一拍里 b 的第一拍先结算，a 的第一拍把 b 击成重伤——
	// b 的第二拍还在途。
	f.s.handleSkillCast(f.b, castMessage(basicAttack, 101, 5, 200, 0, pvpKey(f.a), 100, 5, 200))
	f.s.handleSkillCast(f.a, castMessage(basicAttack, 100, 5, 200, float32(math.Pi/2), pvpKey(f.b), 101, 5, 200))
	f.drain()
	f.pump(time.Second)
	b := f.take(f.b)
	pvpBefore(t, "b", b, "b:LogicState=121", "b:CurSkillID=")
	pvpHas(t, "b", b, "b:CurSkillTarget=o:0/0")
	for _, pl := range []*Player{f.a, f.c} {
		if got := f.joined(pl); strings.Count(got, "b:CurSkillTarget=o:0/0") != 1 {
			t.Fatalf("倒地清招的 CurSkillTarget 对端应收一份：%s", got)
		}
	}
}

// TestPvpDownedAlwaysLands 重伤中的人不闪避：掷出闪避也算命中、直接休克（官服只有命中
// 一种；引擎照常掷，躺着的人闪掉一招就永远打不成休克）。
func TestPvpDownedAlwaysLands(t *testing.T) {
	f := newPvpFixture(t)
	f.jianghu(f.a)
	f.setHP(f.b, 3, 1000)
	f.strike()
	f.pump(2 * time.Second)
	f.drain()
	combatRoll = func() float64 { return 0 }
	if got := f.cast(f.a, basicAttack, f.b); !strings.Contains(strings.Join(got, " | "), "a:CurSkillID=zs_normal_00") {
		t.Fatalf("对重伤的人出招应受理：%s", strings.Join(got, " | "))
	}
	f.drain()
	f.pump(time.Second)
	if _, _, down := f.hp(f.b); down != logicDied {
		t.Fatalf("重伤中中一招应休克：%d", down)
	}
	a := f.take(f.a)
	pvpHas(t, "a", a, "m1(i:2,s:30207,w:丁戊己)")
	if got := strings.Join(a, " | ") + f.joined(f.b) + f.joined(f.c); strings.Contains(got, "m24(b,i:7,") {
		t.Fatalf("倒着的人不该闪避：%s", got)
	}
}

// TestPvpThirdPartyAggressionOnDowned 倒地期间挨第三方的打也记进还击关系表（官服只有
// 「防卫的一方击杀」一种样本）：起身后和平模式对他还手算正当防卫。
func TestPvpThirdPartyAggressionOnDowned(t *testing.T) {
	f := newPvpFixture(t)
	f.jianghu(f.a)
	f.jianghu(f.c)
	f.c.roleState.Position = [4]float64{102, 5, 200, 0}
	// a（江湖）把和平的 b 击成重伤。
	f.setHP(f.b, 3, 1000)
	f.strike()
	f.pump(2 * time.Second)
	f.drain()
	// c（江湖、没被 b 打过）对重伤的 b 出招 → 休克；b 的还击关系表加 c 的行。
	if got := f.cast(f.c, basicAttack, f.b); !strings.Contains(strings.Join(got, " | "), "c:CurSkillID=zs_normal_00") {
		t.Fatalf("对重伤的人出招应受理：%s", strings.Join(got, " | "))
	}
	f.drain()
	f.pump(time.Second)
	pvpHas(t, "b", f.take(f.b), "b:rec115+row1{c0=obj(234881539/8195),c1=T,c2=旁观者}", "b:LogicState=120")
	// 起身后 b（和平）还手 c：受理、正当防卫（SP+2）。
	if got := pvpGm(t, f.s, "relive", "丁戊己"); !strings.Contains(got, "已起身") {
		t.Fatalf("gm relive 应答：%q", got)
	}
	f.drain()
	if got := f.cast(f.b, basicAttack, f.c); !strings.Contains(strings.Join(got, " | "), "b:CurSkillID=zs_normal_00") {
		t.Fatalf("起身后应能对 c 正当防卫：%s", strings.Join(got, " | "))
	}
	f.drain()
	f.pump(time.Second)
	pvpHas(t, "b", f.take(f.b), "b:SP=2")
}

// TestPvpReliveZeroesFocus 起身时战意 / 怒归零，原来不为 0 的补帧（此前内存清了、帧没发，
// 客户端显示与内存对不上）。
func TestPvpReliveZeroesFocus(t *testing.T) {
	f := newPvpFixture(t)
	f.jianghu(f.a)
	f.setHP(f.b, 3, 1000)
	f.b.parryMu.Lock()
	f.b.parrying = true
	f.b.parryMu.Unlock()
	f.strike() // 两拍都被招架：b 得 SP+4 / FP+4，血 3→1
	f.b.parryMu.Lock()
	f.b.parrying = false
	f.b.parryMu.Unlock()
	f.pump(2 * time.Second)
	f.drain()
	if got := f.cast(f.a, basicAttack, f.b); !strings.Contains(strings.Join(got, " | "), "a:CurSkillID=zs_normal_00") {
		t.Fatalf("出招应受理：%s", strings.Join(got, " | "))
	}
	f.pump(4 * time.Second) // 第一拍重伤、第二拍休克；重伤的定时器到点空转
	f.drain()
	if got := pvpGm(t, f.s, "relive", "丁戊己"); !strings.Contains(got, "已起身") {
		t.Fatalf("gm relive 应答：%q", got)
	}
	b := f.take(f.b)
	pvpHas(t, "b", b, "b:LogicState=0", "b:FP=0")
	if strings.Contains(strings.Join(b, " | "), "b:SP=") {
		t.Fatalf("休克时怒已是 0，不该再发：%s", strings.Join(b, " | "))
	}
	pvpHas(t, "c", f.take(f.c), "allprop(b:FP=0,HPRatio=100,HitHPRatio=100,MPRatio=100,Dead=0)")
}

// TestPvpDownedPlayerCannotAct 倒地的人：蓝 / 怒不回、进不了打坐、脚本回血不动它、进不了
// 演武姿态（打坐那道「战斗中拒绝」的门靠脱战计时，倒地时计时已作废，拦不住）。
func TestPvpDownedPlayerCannotAct(t *testing.T) {
	f := newPvpFixture(t)
	f.jianghu(f.a)
	f.b.roleState.Spi = 100 // 蓝回得动（罡气每点 +1/25 每秒）
	f.setHP(f.b, 3, 1000)
	st := &f.b.combat
	st.mu.Lock()
	st.mp, st.rageRegen = 10, 5 // 蓝没满、gm rage 的回复速率开着
	st.mu.Unlock()
	f.strike() // 第二拍重伤
	f.pump(2 * time.Second)
	f.drain()
	f.s.combatTick()
	if got := f.joined(f.b); got != "" {
		t.Fatalf("倒地的人蓝 / 怒不该回：%s", got)
	}
	f.s.handleSitcross(f.b, pvpSitIn())
	if got := f.joined(f.b); got != "" {
		t.Fatalf("倒地的人进不了打坐：%s", got)
	}
	if hp, _, down := f.hp(f.b); hp != 0 || down != logicInjury {
		t.Fatalf("倒地的人状态被改：血 %d 倒地 %d", hp, down)
	}
	if ok := (&playerObject{s: f.s, pl: f.b}).Set("HP", script.Int(500)); !ok {
		t.Fatal("Set 应回 true（不报错，只是不改）")
	}
	if hp, _, down := f.hp(f.b); hp != 0 || down != logicInjury {
		t.Fatalf("脚本回血不该把倒地的人救起来：血 %d 倒地 %d", hp, down)
	}
	if f.s.facultyPose(f.b, true) {
		t.Fatal("倒地的人不该能进演武姿态")
	}
	if got := f.joined(f.b) + f.joined(f.c); got != "" {
		t.Fatalf("上面几件都不该发帧：%s", got)
	}
	// 再中一招 → 休克：脚本加怒 / 战意也加不回来。
	f.pump(2 * time.Second)
	if got := f.cast(f.a, basicAttack, f.b); !strings.Contains(strings.Join(got, " | "), "a:CurSkillID=zs_normal_00") {
		t.Fatalf("对重伤的人出招应受理：%s", strings.Join(got, " | "))
	}
	f.drain()
	f.pump(time.Second)
	if _, _, down := f.hp(f.b); down != logicDied {
		t.Fatalf("应已休克：%d", down)
	}
	obj := &playerObject{s: f.s, pl: f.b}
	obj.Set("SP", script.Int(5))
	obj.Set("FP", script.Int(5))
	st.mu.Lock()
	sp, fp := st.live.sp, st.live.fp
	st.mu.Unlock()
	if sp != 0 || fp != 0 {
		t.Fatalf("休克的人怒 / 战意该是 0：%d %d", sp, fp)
	}
}

// TestVitalsMirrorAfterParryTick 招架耐力的回复与生存值镜像同一拍：对端在那一拍就收得到
// ParryRatio（此前镜像排在回复之前，晚一拍）。
func TestVitalsMirrorAfterParryTick(t *testing.T) {
	f := newPvpFixture(t)
	f.jianghu(f.a)
	f.b.parryMu.Lock()
	f.b.parrying = true
	f.b.parryMu.Unlock()
	f.strike() // 两拍都被招架：招架耐力 72 → 62
	f.b.parryMu.Lock()
	f.b.parrying = false
	f.b.parryMu.Unlock()
	f.pump(14 * time.Second)
	f.drain()
	f.s.combatTick()
	pvpHas(t, "b", f.take(f.b), "b:ParryRatio=87", "b:ParryValue=63")
	pvpHas(t, "a", f.take(f.a), "ParryRatio=87")
	pvpHas(t, "c", f.take(f.c), "ParryRatio=87")
}

// TestGrantBuffAudience 给别的玩家挂 buff（破架）：整簇只到受击者（官服 2921.347 攻方线路
// 上一帧都没有）；给出招的人自己挂照旧——属性位私有、m169 公共（随 NPC 主体广播，老口径）。
func TestGrantBuffAudience(t *testing.T) {
	f := newPvpFixture(t)
	vm := f.s.combatLua().vm
	counts := func(k *frameSink) (public, private int) {
		for _, fr := range k.frames {
			if fr.private {
				private++
			} else {
				public++
			}
		}
		return
	}
	k := f.s.sinkFor(f.a)
	f.s.grantBuff(k, playerHandle(f.a), "buf_fixed_red", 3*time.Second, playerHandle(f.a), vm)
	public, private := counts(k)
	if public != 1 || private == 0 {
		t.Fatalf("自身 buff：属性位私有、m169 公共（老口径）——公共 %d 私有 %d", public, private)
	}
	k.flush()
	pvpHas(t, "a", f.take(f.a), "m169(")
	k = f.s.sinkFor(f.a)
	f.s.grantBuff(k, playerHandle(f.b), "buf_CantParry", 3*time.Second, playerHandle(f.a), vm)
	public, private = counts(k)
	if public != 0 || private == 0 {
		t.Fatalf("打玩家的破架 buff 应整簇私有——公共 %d 私有 %d", public, private)
	}
	for _, fr := range k.frames {
		if fr.who != f.b {
			t.Fatalf("破架 buff 的帧主体应是受击者：%+v", fr)
		}
	}
	k.flush()
	pvpHas(t, "b", f.take(f.b), "m169(")
	if got := f.joined(f.a) + f.joined(f.c); strings.Contains(got, "m169(") {
		t.Fatalf("破架 buff 的挂载簇只该到受击者：%s", got)
	}
}

// TestPvpAreaTargetsNearestFirst 范围技的玩家目标先近后远：人数上限截断时不随连接表次序抖。
func TestPvpAreaTargetsNearestFirst(t *testing.T) {
	f := newPvpFixture(t)
	f.jianghu(f.a)
	area := func(hitCount int) skilldata.Definition {
		return skilldata.Definition{HitCount: hitCount, HitShape: skilldata.Shape{Kind: 2, Para2: 50}}
	}
	if got := f.s.skillPlayerTargets(f.a, area(1), skillCast{}); len(got) != 1 || got[0] != f.b {
		t.Fatalf("上限 1 应打最近的 b：%v", got)
	}
	got := f.s.skillPlayerTargets(f.a, area(2), skillCast{})
	if len(got) != 2 || got[0] != f.b || got[1] != f.c {
		t.Fatalf("先近后远：%v", got)
	}
	f.b.roleState.Position = [4]float64{140, 5, 200, 0}
	got = f.s.skillPlayerTargets(f.a, area(2), skillCast{})
	if len(got) != 2 || got[0] != f.c || got[1] != f.b {
		t.Fatalf("换了位置次序要跟着换：%v", got)
	}
}

// TestPvpGmReliveBot gm relive 对 AI 玩家也放行（AI 玩家只放行少数 GM 命令，relive 在列）。
func TestPvpGmReliveBot(t *testing.T) {
	f := newPvpFixture(t)
	f.jianghu(f.a)
	f.setHP(f.b, 3, 1000)
	f.strike()
	// 只看这个指针非空（gmCommand 的 AI 玩家分流）；retired 让它的出口只丢不发。
	f.b.bot = &botState{retired: true}
	got := pvpGm(t, f.s, "relive", "丁戊己")
	f.b.bot = nil
	if !strings.Contains(got, "已起身") {
		t.Fatalf("gm relive 对 AI 玩家：%q", got)
	}
	if _, _, down := f.hp(f.b); down != 0 {
		t.Fatalf("应已起身：%d", down)
	}
}

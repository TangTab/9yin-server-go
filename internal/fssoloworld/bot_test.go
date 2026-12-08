// bot_test.go AI 玩家（botlogin/botnav/botmirror/bot.go）：无连接登录、
// 红线（存档 / 身份 / 出口 / 名额隔离）、走停上报与互见转发、镜像主体判定、
// 跟随 / 陪打行为、击杀归属、生命周期清除（docs/combat/AI玩家设计书.md §十二
// ＋ 2026-12-07 审查订正的回归）。
package fssoloworld

import (
	"encoding/binary"
	"io"
	"math"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

// botFixture 战斗夹具 + 一只机器人（克隆 owner 档进同一合成场景）+ 存档计数。
type botFixture struct {
	*combatFixture
	bot   *Player
	saves atomic.Int32
}

// botOwnerPrep 让战斗夹具的主人当得了生成者，并挂存档计数；不生成机器人。
// 机器人克隆 owner 档进 owner 的场景：把 Resource 指到合成场景目录，学一招自身
// 范围技（无目标也可放，供陪打树轮换）。夹具主人是直构的（不走物化链）：
// presence 没建。先建一次，机器人物化时两边才能互为对端（0x28 建档 / 0x21
// 行走 / 0x0E 拆除的收件人）。
func botOwnerPrep(t *testing.T, f *combatFixture) *botFixture {
	t.Helper()
	f.pl.roleState.Resource = f.scene
	f.pl.roleState.Skills = []rolestate.StarterSkill{{ConfigID: areaSkill, Level: 1}}
	f.s.players.SetupPlayerName(f.pl.Conn1, f.pl.Conn2, "机器人主")
	f.s.presenceEnter(f.pl)
	bf := &botFixture{combatFixture: f}
	prev := roleSaveObserver
	roleSaveObserver = func(payload []byte) { bf.saves.Add(1) }
	t.Cleanup(func() { roleSaveObserver = prev })
	return bf
}

// newBotFixture 战斗夹具 + 一只机器人（克隆 owner 档进同一合成场景）+ 存档计数。
func newBotFixture(t *testing.T, mode botMode, monsterDx float64) *botFixture {
	t.Helper()
	bf := botOwnerPrep(t, newCombatFixture(t, monsterDx, nil))
	bot, err := bf.s.botSpawn(bf.pl, mode, "", botSpawnAhead, 0)
	if err != nil {
		t.Fatalf("botSpawn: %v", err)
	}
	bf.bot = bot
	return bf
}

// pumpTs 步进推进战斗时钟（drain 是一次性快照，自续事件——心跳链、命中
// 定时——要靠下一次泵才可见：按 200ms 一泵推进）。
func (f *botFixture) pumpTs(d time.Duration) {
	const step = 200 * time.Millisecond
	for elapsed := time.Duration(0); elapsed < d; elapsed += step {
		f.advance(step)
		f.s.CombatPump()
	}
}

// botKey 机器人对象号。
func (f *botFixture) botKey() (uint32, uint32) {
	id := f.bot.wireIdent()
	return id.objectID, id.ownerID
}

// frameWith 帧头指定偏移处是这对对象号（0x21 行走记录 obj@3 / 0x2D 多对象
// 属性 obj@3 / 0x10 属性 obj@2 / 0x0E 拆除 obj@1）。
func frameWith(frames [][]byte, opcode byte, obj, own uint32, objAt int) bool {
	for _, frame := range frames {
		if len(frame) < objAt+8 || frame[0] != opcode {
			continue
		}
		if binary.LittleEndian.Uint32(frame[objAt:]) == obj &&
			binary.LittleEndian.Uint32(frame[objAt+4:]) == own {
			return true
		}
	}
	return false
}

// customWithSubject 收件人帧集里有没有以 (obj, own) 为主体的指定号自定义消息
// （主体＝消息号后第一个值）。
func customWithSubject(t *testing.T, frames [][]byte, id int32, obj, own uint32) bool {
	t.Helper()
	for _, frame := range frames {
		if len(frame) < 3 || frame[0] != 0x1E {
			continue
		}
		message, err := entergen.ParseCustomMessage(frame)
		if err != nil || len(message.Values) < 2 || message.Values[0].Type != 2 || message.Values[0].Int32 != id {
			continue
		}
		v := message.Values[1]
		if v.Type == 8 && binary.LittleEndian.Uint32(v.Raw[:]) == obj &&
			binary.LittleEndian.Uint32(v.Raw[4:]) == own {
			return true
		}
	}
	return false
}

// m20 出招广播帧：施法者＝(caster, casterOwn)，目标＝(target, targetOwn)。
func m20Frame(t *testing.T, caster, casterOwn, target, targetOwn uint32) []byte {
	t.Helper()
	frame, err := entergen.CustomMessageFrame(20, entergen.CustomObject(caster, casterOwn), entergen.CustomString("act"),
		entergen.CustomObject(target, targetOwn), entergen.CustomInt(0), entergen.CustomFloat32(0))
	if err != nil {
		t.Fatalf("m20 编码: %v", err)
	}
	return frame
}

func TestBotSpawnLogin(t *testing.T) {
	f := newBotFixture(t, botFollow, 8)
	bot := f.bot
	if bot.State != PlOnline || !bot.botLive() {
		t.Fatalf("机器人应在线且在场：state=%v bot=%v", bot.State, bot.bot)
	}
	if got := f.s.players.FindByConnect(bot.Conn1, bot.Conn2); got != bot {
		t.Fatalf("机器人不在玩家总表：%v", got)
	}
	if bot.Conn1 < botSynthClientBase {
		t.Fatalf("连接键应在合成段：client=%#x", bot.Conn1)
	}
	bot.npcMu.Lock()
	scene := bot.npcScene
	bot.npcMu.Unlock()
	if scene != f.scene {
		t.Fatalf("机器人场景=%q，want %q", scene, f.scene)
	}
	if id := bot.wireIdent(); id.objectID == 0 {
		t.Fatal("进场应分配 wire ident")
	}
	// 主人收到机器人的 0x28 Type=2 建档帧（互见）。
	f.pumpTs(2 * time.Second)
	if !frameOpcode(f.take(), 0x28, 0x46) {
		t.Fatal("主人应收到机器人的 0x28 0x46 建档帧")
	}
	// 名额：CountOnline 不含机器人；总表人数含（关服清场靠它判空）。
	if n := f.s.players.CountOnline(); n != 1 {
		t.Fatalf("CountOnline=%d，want 1（机器人不占名额）", n)
	}
	if n := f.s.players.Count(); n != 2 {
		t.Fatalf("Count=%d，want 2（总表人数含机器人）", n)
	}
}

func frameOpcode(frames [][]byte, opcode, mode byte) bool {
	for _, frame := range frames {
		if len(frame) >= 2 && frame[0] == opcode && frame[1] == mode {
			return true
		}
	}
	return false
}

func TestBotSaveIsolation(t *testing.T) {
	f := newBotFixture(t, botFollow, 8)
	// 走 5 秒：位移收编的 2s 节流存档会反复触发——必须全被红线 R3 挡住。
	f.pl.roleState.Position = [4]float64{140, 5, 200, math.Pi / 2}
	f.pumpTs(5 * time.Second)
	if n := f.saves.Load(); n != 0 {
		t.Fatalf("机器人全程不得落库，got %d 次 0x04", n)
	}
	if !f.s.sendRoleSave(f.bot) || f.saves.Load() != 0 {
		t.Fatal("直接存档也应被挡")
	}
	// 真人不受影响（无 store 连接的测试环境返回值可为 false，计数为准）。
	f.s.sendRoleSave(f.pl)
	if f.saves.Load() != 1 {
		t.Fatalf("真人存档应放行，got %d", f.saves.Load())
	}
}

func TestBotIdentityIsolation(t *testing.T) {
	f := newBotFixture(t, botFollow, 8)
	if got := f.s.players.FindByName("机器人主"); got != f.pl {
		t.Fatal("按名查真人应仍是真人")
	}
	if got := f.s.players.FindByName(f.bot.Name); got != f.bot {
		t.Fatalf("按名查机器人应命中机器人（name=%q）", f.bot.Name)
	}
	if !strings.HasPrefix(f.bot.Name, "机器人主的假人") {
		t.Fatalf("缺省名应为「<生成者名>的假人」，got %q", f.bot.Name)
	}
	// 账号独立且带 '#'：真人账号取不到这个形态，按账号查不会串到机器人。
	if f.bot.Account == "" || f.bot.Account == f.pl.Account || !strings.HasPrefix(f.bot.Account, "#bot") {
		t.Fatalf("机器人账号必须独立且带 # 前缀：bot=%q owner=%q", f.bot.Account, f.pl.Account)
	}
	if got := f.s.players.FindByAccount(f.bot.Account); got != f.bot {
		t.Fatal("按账号查机器人应命中机器人")
	}
	// 自定义名撞车加序号（撞的是在线真人的名）。
	second, err := f.s.botSpawn(f.pl, botFollow, "机器人主", botSpawnAhead, math.Pi)
	if err != nil {
		t.Fatalf("撞名生成: %v", err)
	}
	if second.Name != "机器人主2" {
		t.Fatalf("撞名应加序号：got %q", second.Name)
	}
	if got := f.s.players.FindByName("机器人主"); got != f.pl {
		t.Fatal("撞名生成后按名查真人应仍是真人")
	}
	// 名册里的离线角色同名也要避开（他随后上线会顶掉机器人的名字索引）；已删除
	// 角色的名可以复用。
	if f.s.names == nil {
		f.s.names = NewNameUid()
	}
	f.s.names.Add("离线侠", "uid-offline", false)
	f.s.names.Add("已删侠", "uid-deleted", true)
	third, err := f.s.botSpawn(f.pl, botFollow, "离线侠", botSpawnAhead, 0)
	if err != nil {
		t.Fatalf("撞名册生成: %v", err)
	}
	if third.Name != "离线侠2" {
		t.Fatalf("与名册里的离线角色撞名应加序号：got %q", third.Name)
	}
	fourth, err := f.s.botSpawn(f.pl, botFollow, "已删侠", botSpawnAhead, 0)
	if err != nil {
		t.Fatalf("已删名生成: %v", err)
	}
	if fourth.Name != "已删侠" {
		t.Fatalf("已删除角色的名应可复用：got %q", fourth.Name)
	}
}

// TestBotLeaveKeepsOthersIndex 机器人下场不得摘掉别人的名字 / 账号索引（审查
// 订正）：玩家总表的名字 / 账号索引是「后到者覆盖、移除时无条件删」——机器人
// 存活期间来了同名的（它存活期间新建的角色；顶号时新旧两个对象同理），它一下场
// 就把别人的索引摘了，之后按名查这个真人全查不到。
func TestBotLeaveKeepsOthersIndex(t *testing.T) {
	f := newBotFixture(t, botFollow, 8)
	name, account := f.bot.Name, f.bot.Account
	// 同名 / 同账号的后到者上线（只建总表项，不必走整条登录链）。
	late := f.s.players.AddPlayer(0x2000, 7, account)
	f.s.players.SetupPlayerName(0x2000, 7, name)
	if got := f.s.players.FindByName(name); got != late {
		t.Fatalf("前提不成立：后到者应顶掉名字索引：got %v", got)
	}
	if n := f.s.botClear(f.pl); n != 1 {
		t.Fatalf("清除应回收 1 只，got %d", n)
	}
	if got := f.s.players.FindByName(name); got != late {
		t.Fatalf("机器人下场摘掉了别人的名字索引：got %v", got)
	}
	if got := f.s.players.FindByAccount(account); got != late {
		t.Fatalf("机器人下场摘掉了别人的账号索引：got %v", got)
	}
}

func TestBotOutletIsolation(t *testing.T) {
	f := newBotFixture(t, botFollow, 8)
	// 出口契约：机器人的下行一帧都不许走到 observer 位（＝不会构造 entry
	// 载荷发给不存在的客户端）；主人的帧照旧进观察器。
	var leaked atomic.Int32
	prev := clientSendObserver
	clientSendObserver = func(got *Player, frame []byte) {
		if got == f.bot {
			leaked.Add(1)
			return
		}
		if prev != nil {
			prev(got, frame)
		}
	}
	t.Cleanup(func() { clientSendObserver = prev })
	f.pl.roleState.Position = [4]float64{140, 5, 200, math.Pi / 2}
	f.pumpTs(3 * time.Second)
	if n := leaked.Load(); n != 0 {
		t.Fatalf("机器人有 %d 帧漏到出口", n)
	}
}

// TestBotRetireDropsLateFrames 下场后红线 R1 仍成立：标记保留（只置 retired），
// 在途收招 / 命中定时器随后发来的帧只丢不走真人出口。
func TestBotRetireDropsLateFrames(t *testing.T) {
	f := newBotFixture(t, botFollow, 8)
	if n := f.s.botClear(f.pl); n != 1 {
		t.Fatalf("清除应回收 1 只，got %d", n)
	}
	if f.bot.botLive() || !f.bot.bot.retired || f.bot.State != PlOffline {
		t.Fatalf("下场后应 retired 且非在线：live=%v retired=%v state=%v",
			f.bot.botLive(), f.bot.bot.retired, f.bot.State)
	}
	var leaked atomic.Int32
	prev := clientSendObserver
	clientSendObserver = func(*Player, []byte) { leaked.Add(1) }
	t.Cleanup(func() { clientSendObserver = prev })
	obj, own := f.botKey()
	f.s.sendToClient(f.bot, []byte{0x10, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0})
	f.s.sendToClient(f.bot, m20Frame(t, obj, own, 0, 0))
	if leaked.Load() != 0 {
		t.Fatalf("已下场机器人的 %d 帧漏到真人出口", leaked.Load())
	}
	// 心跳不再自续：推进 3 秒，场上没有它的任何帧。
	f.pumpTs(3 * time.Second)
	if leaked.Load() != 0 {
		t.Fatalf("下场后心跳仍在跑（%d 帧）", leaked.Load())
	}
}

func TestBotMirrorSubjectRule(t *testing.T) {
	f := newBotFixture(t, botFollow, 8)
	f.take()
	obj, own := f.botKey()
	// 主体＝机器人（它自己出招）→ 转发给主人。
	f.s.sendToClient(f.bot, m20Frame(t, obj, own, 0, 0))
	if !customWithSubject(t, f.take(), 20, obj, own) {
		t.Fatal("主体是机器人的 m20 应镜像给主人")
	}
	// 主体＝NPC、机器人只是目标（NPC 起手广播，机器人作为目标收到）→ 不转发：
	// 这种帧 broadcastNPC 本来就直发给了真人，转发会双份。
	npc := f.monster.spawn
	f.s.sendToClient(f.bot, m20Frame(t, npc.ObjectID, npc.OwnerID, obj, own))
	if len(f.take()) != 0 {
		t.Fatal("NPC 为主体的 m20 不应经机器人出口再转一遍")
	}
}

// TestBotMirrorProps 属性镜像走 0x2D（与互见外观增量同通道）；登场只记基线，
// 没变化不重推。
func TestBotMirrorProps(t *testing.T) {
	f := newBotFixture(t, botFollow, 8)
	obj, own := f.botKey()
	f.pumpTs(2 * time.Second)
	if frameWith(f.take(), 0x2D, obj, own, 3) {
		t.Fatal("登场后属性没变，不该重推 0x2D")
	}
	st := &f.bot.combat
	st.mu.Lock()
	st.live.hp = st.live.maxHP / 2
	st.mu.Unlock()
	f.pumpTs(600 * time.Millisecond)
	if !frameWith(f.take(), 0x2D, obj, own, 3) {
		t.Fatal("血量变化应经 0x2D 镜像给主人")
	}
}

func TestBotFollowWalkStop(t *testing.T) {
	f := newBotFixture(t, botFollow, 8)
	f.take() // 清掉建档帧
	f.pl.roleState.Position = [4]float64{130, 5, 200, math.Pi / 2}
	f.pumpTs(8 * time.Second)
	// 走到停距之内并停。
	if dx := math.Abs(f.bot.roleState.Position[0] - 130); dx > botFollowResume {
		t.Fatalf("机器人应跟到主人附近，dx=%.1f", dx)
	}
	if f.bot.bot.nav.hasDest {
		t.Fatalf("到达后应停（nav 无目的地）：dest=%v pos=%v", f.bot.bot.nav.dest, f.bot.roleState.Position)
	}
	// 主人收到它的行走记录（0x21，条目首字段＝对象号）。
	obj, own := f.botKey()
	if !frameWith(f.take(), 0x21, obj, own, 3) {
		t.Fatal("主人应收到机器人的行走记录（0x21）")
	}
}

// TestBotFollowTeleport 队长跑出 botTeleportDist：直接落位到身旁，不再干走。
func TestBotFollowTeleport(t *testing.T) {
	f := newBotFixture(t, botFollow, 60)
	f.take()
	f.pl.roleState.Position = [4]float64{180, 5, 200, 0}
	f.pumpTs(3 * time.Second)
	p, q := f.bot.roleState.Position, f.pl.roleState.Position
	if d := dist2D(p[0], p[2], q[0], q[2]); d > botFollowResume {
		t.Fatalf("超远应落位到队长身旁，dist=%.1f", d)
	}
	obj, own := f.botKey()
	if !frameWith(f.take(), 0x21, obj, own, 3) {
		t.Fatal("落位应给主人收一条停止记录（0x21）")
	}
}

func TestBotAssistCastsAndMirror(t *testing.T) {
	f := newBotFixture(t, botAssist, 8)
	f.take()
	st := &f.bot.combat
	var castPos [4]float64
	sawCast := false
	for i := 0; i < 40; i++ { // 8 秒，逐拍看
		f.pumpTs(200 * time.Millisecond)
		st.mu.Lock()
		casting := st.curSkill != ""
		st.mu.Unlock()
		if !casting {
			continue
		}
		// 出招期间锁位：位置不许变（真人客户端出招中不能移动）。
		p := f.bot.roleState.Position
		if sawCast && p != castPos {
			t.Fatalf("出招期间不应移动：%v -> %v", castPos, p)
		}
		castPos, sawCast = p, true
	}
	if !sawCast {
		t.Fatal("陪打应出过招")
	}
	// 选靶经消息通道（m431）：服务端最近选靶已记。
	if got := f.bot.combat.selected; got != *f.target() {
		t.Fatalf("机器人选靶=%#x，want %#x", got, *f.target())
	}
	// 出招经消息通道（m211）：怪掉血。
	f.monster.mu.Lock()
	hp := f.monster.hp
	f.monster.mu.Unlock()
	if hp >= 100 {
		t.Fatalf("陪打应打掉怪的血，hp=%d", hp)
	}
	// 镜像：主人（互见对端）收到 m20 出招广播（施法者＝机器人）。
	obj, own := f.botKey()
	if !customWithSubject(t, f.take(), 20, obj, own) {
		t.Fatal("主人应收到机器人的 m20 出招广播（镜像白名单）")
	}
}

// TestBotAcquireUnfoughtSpawn 选怪扫的是场景摆放：没人打过、还没建战斗体的怪
// 也要选得到（审查订正——此前扫战斗体表，夹具恰好预建了怪所以没暴露）。
func TestBotAcquireUnfoughtSpawn(t *testing.T) {
	f := newBotFixture(t, botAssist, 60) // 夹具怪在 60m 外（搜索半径之外）
	catalog := f.s.sceneNPCCatalog(f.scene)
	spawn := npcfeed.Spawn{ObjectID: 0x0E000200, OwnerID: 0x1000, X: 105, Y: 5, Z: 200,
		ConfigID: "test_monster_2", Script: "AttackNpc", Template: map[string]string{},
		Combat: &npcfeed.CombatRow{ID: "test2", Attrs: map[string]string{"MaxLife": "100", "Level": "5"}}}
	catalog.combatMu.Lock()
	catalog.spawns = append(catalog.spawns, spawn)
	catalog.combatMu.Unlock()
	f.pumpTs(4 * time.Second)
	want := uint64(spawn.ObjectID) | uint64(spawn.OwnerID)<<32
	if f.bot.bot.target != want {
		t.Fatalf("应选中没打过怪（未建战斗体）：target=%#x want=%#x", f.bot.bot.target, want)
	}
	fighter := f.s.fighterBySpawn(f.scene, want)
	if fighter == nil {
		t.Fatal("选中的怪应能建出战斗体")
	}
	fighter.mu.Lock()
	hp := fighter.hp
	fighter.mu.Unlock()
	if hp >= 100 {
		t.Fatalf("应打到它：hp=%d", hp)
	}
}

// TestBotAssistTakesLeaderDummy 队长正在打的木桩，机器人接手也打得动（审查
// 订正）：GM 训练木桩是队长名下的运行时对象（不在场景摆放目录里）且不还手——
// 此前选怪只扫摆放目录又排除不还手的，范围技的索敌也只带本人的运行时对象，
// 「放个木桩、自己开打、看它帮忙」这条最顺手的路两处都断。队长没点名时，
// 自主选怪仍不惹木桩。
func TestBotAssistTakesLeaderDummy(t *testing.T) {
	f := newDummyFixture(t) // 主人站 (100,5,200) 朝 +X；场景目录是空的
	bf := botOwnerPrep(t, f)
	dummy := npcfeed.Spawn{X: 103, Y: 5, Z: 200, ConfigID: "test_stake", Script: "AttackNpc",
		Template: map[string]string{"CantAttack": "1"},
		Combat:   &npcfeed.CombatRow{ID: "test3", Attrs: map[string]string{"MaxLife": "1000000", "Level": "5"}}}
	var err error
	if dummy.ObjectID, dummy.OwnerID, err = f.s.allocDynamicIdent(f.scene); err != nil {
		t.Fatalf("动态对象号: %v", err)
	}
	owner := persistKey(f.pl.Conn1, f.pl.Conn2)
	f.s.dynamic.add(&dynamicObject{spawn: dummy, owner: owner, scene: f.scene})
	f.pl.npcMu.Lock()
	f.pl.npcVisible[dummy.ObjectID] = true // 同 spawnDummies：只对生成者可见
	f.pl.npcMu.Unlock()
	t.Cleanup(func() { f.s.releaseDynamic(dummy.ObjectID, false) })
	if !passive(dummy) || !attackable(dummy) {
		t.Fatalf("夹具：木桩应不还手且可被攻击：passive=%t attackable=%t", passive(dummy), attackable(dummy))
	}

	// 机器人落在主人身后（离木桩 6m）。
	bot, err := f.s.botSpawn(f.pl, botAssist, "", botSpawnAhead, math.Pi)
	if err != nil {
		t.Fatalf("botSpawn: %v", err)
	}
	bf.bot = bot
	bf.pumpTs(3 * time.Second)
	if bot.bot.target != 0 {
		t.Fatalf("队长没点名时不该自主去打木桩：target=%#x", bot.bot.target)
	}

	// 队长点选木桩——与真人客户端同一条 m431。
	key := uint64(dummy.ObjectID) | uint64(dummy.OwnerID)<<32
	var raw [8]byte
	binary.LittleEndian.PutUint32(raw[:], dummy.ObjectID)
	binary.LittleEndian.PutUint32(raw[4:], dummy.OwnerID)
	f.s.dispatchCustom(f.pl, entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: clientCustomSelectTarget}, {Type: 8, Raw: raw}}})
	bf.pumpTs(6 * time.Second)
	if bot.bot.target != key {
		t.Fatalf("应接手队长的木桩：target=%#x want=%#x", bot.bot.target, key)
	}
	if hp := dummyHP(f.s.fighterFor(f.scene, dummy)); hp >= 1000000 {
		t.Fatalf("范围技应打得到生成者的木桩：hp=%d", hp)
	}
}

// TestBotNavArriveSlack 到站判定要留容差（审查订正）：最后一步恰好走到离目的地
// 一个停距处，位置经 m15 以 float32 上报、收编时舍入，落点约有一半的概率比停距
// 远一丁点——判不到站就会在队长身边原地再走两拍（0.8s）才靠卡住规则收步。
// 下面这组坐标就是那样的一步（两端都是线上的 float32 值）：舍入后离目的地
// 3.00000096 m（停距 3）。
func TestBotNavArriveSlack(t *testing.T) {
	f := newBotFixture(t, botFollow, 8)
	b := f.bot.bot
	const stop = 3.0
	// 目的地＝队长的位置，也是经 m15 收编的 float32 值。
	dest := [2]float64{float64(float32(150.3)), float64(float32(200.7))}
	f.bot.roleState.Position = [4]float64{float64(float32(146.3)), 5, float64(float32(200.1)), 0}
	botWalkTo(b, dest[0], dest[1], stop)
	now := combatNow()
	f.s.botNavTick(f.bot, b, now, false) // 最后一步：走掉「距离 − 停距」
	p := f.bot.roleState.Position
	rem := dist2D(p[0], p[2], dest[0], dest[1])
	// 前提：舍入让落点比停距远一丁点（上界不取 botArriveSlack——容差被改没时
	// 要红在下面「应到站」那条上）。
	if rem <= stop || rem > stop+0.001 {
		t.Fatalf("前提不成立：最后一步后离目的地 %.9f m，应在 (%.1f, %.3f)", rem, stop, stop+0.001)
	}
	if !b.nav.hasDest {
		t.Fatal("前提不成立：这一步之后导航还没到站")
	}
	// 下一次上报必须判到站，而不是原地再走两拍等卡住规则。
	f.s.botNavTick(f.bot, b, now.Add(botReportStep), false)
	if b.nav.hasDest || !b.nav.stopDue {
		t.Fatalf("最后一步之后应到站：hasDest=%v stuck=%d", b.nav.hasDest, b.nav.stuck)
	}
}

// TestBotSkillRange 选招的射程口径与受理闸门一致（审查订正）：服务端除了冷却 /
// 消耗，还按每一招自己的射程带把关（太近 / 超距），被拒的应答进了机器人出口就
// 被丢掉——在树里就判掉，不靠被拒来试。可用招射程都比缺省阈值短时，「太远」的
// 阈值跟着收到够得着的地方（不低于 botCombatFloor）。
func TestBotSkillRange(t *testing.T) {
	circle := func(cast, minRadius float64) skilldata.Definition {
		return skilldata.Definition{TargetShape: skilldata.Shape{Kind: 1, Para1: minRadius, Para2: cast}, CastRange: cast}
	}
	sector := skilldata.Definition{TargetShape: skilldata.Shape{Kind: 3, Para1: 90, Para2: 4}, CastRange: 4}
	for _, tc := range []struct {
		name string
		def  skilldata.Definition
		dist float64
		want bool
	}{
		{"非范围技没有射程闸门", skilldata.Definition{}, 50, true},
		{"射程内", circle(2, 0), 1.8, true},
		{"超距", circle(2, 0), 2.01, false},
		{"太近（圆的最小半径）", circle(5, 3), 2.9, false},
		{"最小半径边上", circle(5, 3), 3, true},
		{"扇形的 Para1 是角度、不是下限", sector, 1, true},
		{"扇形超距", sector, 4.5, false},
	} {
		if got := botSkillInRange(tc.def, tc.dist); got != tc.want {
			t.Errorf("%s: botSkillInRange(dist=%v)=%v，want %v", tc.name, tc.dist, got, tc.want)
		}
	}

	// skills 先置成空表：botCombatStopAt 会先懒建招式集，这里只测阈值这一段。
	br := &botBrain{b: &botState{skills: []string{}}}
	for _, tc := range []struct {
		reach, want float64
	}{{0, botCombatStop}, {5, botCombatStop}, {1.2, 1.2}, {0.3, botCombatFloor}} {
		br.b.reach = tc.reach
		if got := br.botCombatStopAt(); got != tc.want {
			t.Errorf("最短射程 %v：「太远」阈值=%v，want %v", tc.reach, got, tc.want)
		}
	}
}

func TestBotLowHPDoesNotFight(t *testing.T) {
	f := newBotFixture(t, botFollow, 8)
	// 切到陪打模式，但血量压到停手线下：只跟随、不选怪不出招。
	f.bot.bot.mode, f.bot.bot.tree = botAssist, botBuildTree(botAssist)
	f.bot.bot.target = 0
	st := &f.bot.combat
	st.mu.Lock()
	st.live.hp = st.live.maxHP / 10
	st.mu.Unlock()
	f.pumpTs(4 * time.Second)
	if f.bot.bot.target != 0 {
		t.Fatalf("低血量应停手只跟随，target=%#x", f.bot.bot.target)
	}
	f.monster.mu.Lock()
	hp := f.monster.hp
	f.monster.mu.Unlock()
	if hp < 100 {
		t.Fatalf("低血量不应出招，怪掉血了 hp=%d", hp)
	}
}

// TestBotKillCreditToOwner 机器人补刀的掉落归属是生成者——箱子绑在机器人名下
// 真人捡不了（审查订正）。
func TestBotKillCreditToOwner(t *testing.T) {
	resetLootTestGlobals(t)
	f := newLootFixture(t, "5", map[string]string{}, true, false)
	t.Setenv("NINEYIN_LOOT_MODE", "always")
	// 只测归属归一：击杀者是一个带机器人标记的玩家对象（不必走整条登录链）。
	bot := &Player{Conn1: botSynthClientBase + 9000, Name: "假人", State: PlOnline,
		bot: &botState{owner: persistKey(f.pl.Conn1, f.pl.Conn2)}}
	if got := f.s.botOwner(bot); got != f.pl {
		t.Fatalf("机器人的归属真人应是生成者：%v", got)
	}
	// 击杀路径的前半段（切死亡态）照走，掉落箱才会挂到尸体上。
	f.monster.mu.Lock()
	killNpcLocked(f.monster, combatNow())
	f.monster.mu.Unlock()
	f.s.afterNpcDeath(f.monster, bot)
	f.monster.mu.Lock()
	box := f.monster.loot
	f.monster.mu.Unlock()
	if box == nil {
		t.Fatal("always 模式应产出掉落箱")
	}
	defer f.s.unregisterLootBox(box.helperID)
	if got := box.pickMemberString(); got != f.pl.Name {
		t.Fatalf("机器人补刀的箱子应归生成者：%q，want %q", got, f.pl.Name)
	}
}

func TestBotSpawnGuards(t *testing.T) {
	f := newBotFixture(t, botFollow, 8)
	if _, err := f.s.botSpawn(f.bot, botFollow, "", 1, 0); err == nil || !strings.Contains(err.Error(), "生成者不能是机器人") {
		t.Fatalf("生成者是机器人应拒绝：err=%v", err)
	}
	// 生成者在副本实例内：克隆档的副本场景会被进场自愈回落到出生点，机器人会
	// 挂在别的场景——拒绝。
	saved := f.pl.cloneInst
	f.pl.cloneInst = &cloneInstance{}
	_, err := f.s.botSpawn(f.pl, botFollow, "", 1, 0)
	f.pl.cloneInst = saved
	if err == nil || !strings.Contains(err.Error(), "副本实例内") {
		t.Fatalf("生成者在副本内应拒绝：err=%v", err)
	}
	// 跨场景传送：要客户端回 op09 才收尾，机器人不支持；也不能停在切图在途。
	err = f.s.transferPlayer(f.bot, sceneDestination{Config: `ini\scene\other`, Resource: "other",
		Position: [4]float64{1, 2, 3, 0}}, "test")
	if err == nil || !strings.Contains(err.Error(), "AI 玩家") {
		t.Fatalf("机器人跨场景传送应拒绝：err=%v", err)
	}
	if f.s.sceneSwitchInFlight(f.bot) {
		t.Fatal("拒绝后不能停在切图在途（位移上报会全丢）")
	}
	// 同场景落位不受影响（gm tp 同款）。
	pos := f.bot.roleState.Position
	if err := f.s.transferPlayer(f.bot, sceneDestination{Config: "same", Resource: f.scene,
		Position: [4]float64{pos[0] + 1, pos[1], pos[2], pos[3]}}, "test"); err != nil {
		t.Fatalf("同场景落位应放行：%v", err)
	}
}

func TestBotLifecycle(t *testing.T) {
	f := newBotFixture(t, botFollow, 8)
	f.take()
	// 生成者清除：拆对象帧（0x0E）给主人。
	if n := f.s.botClear(f.pl); n != 1 {
		t.Fatalf("清除应回收 1 只，got %d", n)
	}
	if f.s.players.FindByConnect(f.bot.Conn1, f.bot.Conn2) != nil {
		t.Fatal("清除后不在玩家总表")
	}
	obj, own := f.botKey()
	if !frameWith(f.take(), 0x0E, obj, own, 1) {
		t.Fatal("主人应收到 0x0E 拆除帧")
	}
	// 生成者下线：机器人一并下场。
	bot2, err := f.s.botSpawn(f.pl, botFollow, "二号", botSpawnAhead, 0)
	if err != nil {
		t.Fatalf("二次生成: %v", err)
	}
	f.s.playerLeave(f.pl)
	if f.s.players.FindByConnect(bot2.Conn1, bot2.Conn2) != nil || bot2.botLive() {
		t.Fatal("生成者下线后机器人应下场")
	}
	if f.bot.bot == nil {
		t.Fatal("下场后标记应保留（只置 retired）")
	}
	// 场景重进（重新进场 / 切图）：同款清除。
	f.s.players.AddPlayer(f.pl.Conn1, f.pl.Conn2, f.pl.Account)
	f.s.players.SetupPlayerName(f.pl.Conn1, f.pl.Conn2, f.pl.Name)
	f.pl.State = PlOnline
	bot3, err := f.s.botSpawn(f.pl, botFollow, "三号", botSpawnAhead, 0)
	if err != nil {
		t.Fatalf("三次生成: %v", err)
	}
	f.s.sceneNPCEnter(f.pl, f.scene, f.pl.roleState.Position)
	if f.s.players.FindByConnect(bot3.Conn1, bot3.Conn2) != nil {
		t.Fatal("场景重进后机器人应清除")
	}
}

func TestGmBotCommand(t *testing.T) {
	f := newBotFixture(t, botFollow, 8)
	f.s.botClear(f.pl)
	gm := func(fields ...string) string {
		t.Helper()
		client, server := net.Pipe()
		defer client.Close()
		done := make(chan string, 1)
		go func() {
			out, _ := io.ReadAll(client)
			done <- string(out)
		}()
		(&EchoConsole{srv: f.s}).gmCommand(server, fields)
		server.Close()
		return <-done
	}
	if got := gm("bot", "机器人主", "spawn", "n=2"); !strings.Contains(got, "spawned 2 bot(s)") {
		t.Fatalf("生成应答: %q", got)
	}
	if got := gm("bot", "机器人主", "list"); !strings.Contains(got, "机器人主的假人") {
		t.Fatalf("清单应答: %q", got)
	}
	if got := gm("bot", "机器人主", "assist"); !strings.Contains(got, "-> assist") {
		t.Fatalf("切模式应答: %q", got)
	}
	if got := gm("bot", "机器人主", "clear"); !strings.Contains(got, "cleared 2 bot(s)") {
		t.Fatalf("清除应答: %q", got)
	}
	for _, tc := range [][2]string{
		{"mode=wat", "unknown mode"},
		{"mode=foe", "M2"},
		{"skills=x", "招式无法识别"}, // 套路 / 招式 / 内功 / 血量 / 伤害选项的用例在 botconfig_test.go
		{"tree=dump", "未实现"},
		{"wat=1", "unknown option"},
	} {
		if got := gm("bot", "机器人主", "spawn", tc[0]); !strings.Contains(got, tc[1]) {
			t.Fatalf("选项 %s 应报 %q：%q", tc[0], tc[1], got)
		}
	}
	if got := gm("bot", "机器人主", "foe"); !strings.Contains(got, "M2") {
		t.Fatalf("对打应答: %q", got)
	}
	// 别的 GM 命令不能落到机器人头上（克隆档不落库；切图类还会让它的位移
	// 上报停摆）：只放行 state 与 bot。
	bot, err := f.s.botSpawn(f.pl, botFollow, "", botSpawnAhead, 0)
	if err != nil {
		t.Fatalf("生成: %v", err)
	}
	if got := gm("dummy", bot.Name, "100"); !strings.Contains(got, "AI 玩家") || !strings.HasSuffix(got, ">end\r") {
		t.Fatalf("对机器人的其它 GM 命令应拒绝: %q", got)
	}
	if got := gm("state", bot.Name); strings.Contains(got, "AI 玩家") {
		t.Fatalf("gm state 对机器人应放行: %q", got)
	}
	if n := len(f.s.dynamic.ownedSet(persistKey(bot.Conn1, bot.Conn2))); n != 0 {
		t.Fatalf("被拒的命令不应留下副作用（生成了 %d 只木桩）", n)
	}
}

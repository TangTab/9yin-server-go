package fssoloworld

// clonescene_test.go 副本实例维 M1（clonescene.go）：场景键、实例目录浅拷贝
// 的隔离（spawns 同源 / ident·死亡集·战斗体独立）、进本—离开生命周期
//（切图在途→就绪→npcScene 挂实例键）、同资源两实例互不可见、存档锚点、
// 断线销毁。世界场景行为零变化由整包既有测试保证（npc/ident/presence 族）。

import (
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
)

// newCloneFixture 单人世界场景夹具：玩家站在合成世界场景 W（born03 别名键
// 之外的独立目录，空摆放），roleState 指向它。切图间隙调短。
func newCloneFixture(t *testing.T) (*Server, *Player) {
	t.Helper()
	s := newNpcTestServer(t)
	pl := s.players.AddPlayer(11, 0, "")
	pl.State, pl.haveRoleState = PlOnline, true
	pl.roleState.Scene = `ini\scene\born03_yanyuzhuang`
	pl.roleState.Resource = "born03_yanyuzhuang"
	pl.roleState.Position = [4]float64{100, 5, 200, 1.5}
	catalog := s.sceneNPCCatalog(pl.roleState.Resource)
	pl.npcMu.Lock()
	pl.npcScene, pl.npcVisible = catalog.dir, map[uint32]bool{}
	pl.npcMu.Unlock()
	prevGap := sceneSwitchGap
	sceneSwitchGap = 5 * time.Millisecond
	t.Cleanup(func() { sceneSwitchGap = prevGap })
	return s, pl
}

// waitSwitchReady 轮询等切图就绪屏障挂起（0x0B 发出；间隙回调里的首次
// 目录装载可能比间隙本身慢，睡固定时长会抢跑）。
func waitSwitchReady(t *testing.T, s *Server, pl *Player) *sceneSwitchState {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if pending := s.pendingSceneSwitch(pl); pending != nil {
			return pending
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("就绪屏障未挂起（0x0B 未发）")
	return nil
}

// waitSwitchQuiet 等就绪屏障出现并驱动完重入（leave 回世界场景后的收尾）。
func waitSwitchQuiet(t *testing.T, s *Server, pl *Player) {
	t.Helper()
	if pending := waitSwitchReady(t, s, pl); pending != nil {
		s.reentryReady(pl, pending)
	}
}

func TestSceneKeyRoundtrip(t *testing.T) {
	for _, key := range []string{"clone003", "clone003#7", "born03_yanyuzhuang#1024"} {
		dir, no := sceneKeyParts(key)
		if got := sceneKeyOf(dir, no); got != key {
			t.Errorf("sceneKeyParts/Of 往返: %q → (%q,%d) → %q", key, dir, no, got)
		}
	}
	if dir, no := sceneKeyParts("clone003#x"); dir != "clone003#x" || no != 0 {
		t.Errorf("非数字实例号应按世界场景处理: %q → (%q,%d)", "clone003#x", dir, no)
	}
	if dir, no := sceneKeyParts("clone#3#4"); dir != "clone#3" || no != 4 {
		t.Errorf("多 '#' 取末段: (%q,%d)", dir, no)
	}
}

func TestInstanceCatalogClone(t *testing.T) {
	s := newNpcTestServer(t)
	proto := s.sceneNPCCatalog("clone_m2_proto")
	spawn := npcfeed.Spawn{ObjectID: 0x0E000102, OwnerID: 0x1002, X: 10, Y: 5, Z: 20,
		ConfigID: "test_monster", Script: "AttackNpc", Template: map[string]string{}}
	proto.combatMu.Lock()
	proto.spawns = append(proto.spawns, spawn)
	proto.combatMu.Unlock()
	proto.owners = map[uint32]uint32{spawn.ObjectID: spawn.OwnerID}
	proto.ident = npcfeed.NewSceneIdent(29)
	proto.identBaseIndex, proto.identBaseSerial = proto.ident.Base()

	a := s.sceneNPCCatalog("clone_m2_proto#1")
	b := s.sceneNPCCatalog("clone_m2_proto#2")
	if a == proto || b == proto || a == b {
		t.Fatalf("实例目录应是各自独立的克隆: %p %p %p", proto, a, b)
	}
	if len(a.spawns) != 1 || a.spawns[0].ObjectID != spawn.ObjectID || a.dir != "clone_m2_proto#1" {
		t.Fatalf("实例 spawns 应复制原型: len=%d dir=%s", len(a.spawns), a.dir)
	}
	if a.sceneID != proto.sceneID {
		t.Errorf("实例 sceneID 应沿用原型: %d vs %d", a.sceneID, proto.sceneID)
	}
	if a.owners[spawn.ObjectID] != spawn.OwnerID {
		t.Errorf("实例 owners 应拷贝原型")
	}
	// 死亡集 / 战斗体独立：A 里打死不影响原型与 B。
	a.setDead(spawn.ObjectID, true)
	if proto.isDead(spawn.ObjectID) || b.isDead(spawn.ObjectID) {
		t.Error("实例死亡集泄漏到原型或别的实例")
	}
	fake := &npcFighter{handle: 1}
	a.combatMu.Lock()
	if a.combat == nil {
		a.combat = map[uint32]*npcFighter{}
	}
	a.combat[spawn.ObjectID] = fake
	a.combatMu.Unlock()
	b.combatMu.Lock()
	bHas := b.combat[spawn.ObjectID] != nil
	b.combatMu.Unlock()
	if bHas {
		t.Error("实例战斗体表泄漏到别的实例")
	}
	// ident 独立：实例取号不动原型与别的实例的计数器。
	objA, _, _ := a.ident.Alloc(1)
	objA2, _, _ := a.ident.Alloc(1)
	if objA == objA2 {
		t.Error("同实例两次取号不应重复")
	}
	objB, _, _ := b.ident.Alloc(1)
	if objB != objA {
		t.Errorf("各实例应从同一起点独立取号: %X vs %X", objB, objA)
	}
	if idx, _ := proto.ident.Base(); idx != proto.identBaseIndex {
		t.Errorf("实例取号推进了原型计数器: %d", idx)
	}
	// 实例追加摆放（补位 Boss 用）不写回原型底层数组。
	a.combatMu.Lock()
	a.spawns = append(a.spawns, npcfeed.Spawn{ObjectID: 0x0E000999})
	a.combatMu.Unlock()
	if n := len(proto.spawns); n != 1 {
		t.Errorf("实例追加摆放写回了原型: %d", n)
	}
}

func TestCloneEnterLeaveLifecycle(t *testing.T) {
	s, pl := newCloneFixture(t)
	dest := sceneDestination{
		Config: `ini\scene\clonezone001`, Resource: "clonezone001",
		Position: [4]float64{30, 5, -40, 2},
	}
	if err := s.cloneEnter(pl, dest, 1, "test"); err != nil {
		t.Fatalf("cloneEnter: %v", err)
	}
	inst := pl.cloneInst
	if inst == nil || inst.no == 0 || inst.key != "clonezone001#1" {
		t.Fatalf("实例键不对: %+v", inst)
	}
	if inst.anchor.resource != "born03_yanyuzhuang" || inst.anchor.position != [4]float64{100, 5, 200, 1.5} {
		t.Errorf("锚点应定格进本前位置: %+v", inst.anchor)
	}
	if pl.roleState.Resource != "clonezone001" || pl.roleState.Position != [4]float64{30, 5, -40, 2} {
		t.Errorf("roleState 应已指向副本: %s %+v", pl.roleState.Resource, pl.roleState.Position)
	}
	// 同资源再进：拒绝（先离开）。
	if err := s.cloneEnter(pl, dest, 2, "test"); err == nil {
		t.Error("在实例里再进应拒绝")
	}
	// 间隙后的就绪簇把 npcScene 落成实例键。
	s.reentryReady(pl, waitSwitchReady(t, s, pl))
	pl.npcMu.Lock()
	scene := pl.npcScene
	pl.npcMu.Unlock()
	if scene != "clonezone001#1" {
		t.Fatalf("reentry 后 npcScene 应是实例键, got %q", scene)
	}
	// 进本不写开图位：玩家级位图仍是进本前那份的语义（这里钉「没点亮副本位」
	// ——位图内容不含 sceneID 变更即可，具体位判断在 M2 数据层测）。
	// 离开：回锚点、销毁实例。
	if err := s.cloneLeave(pl, "test"); err != nil {
		t.Fatalf("cloneLeave: %v", err)
	}
	if pl.cloneInst != nil {
		t.Error("离开后 cloneInst 应清空")
	}
	if pl.roleState.Resource != "born03_yanyuzhuang" || pl.roleState.Position != [4]float64{100, 5, 200, 1.5} {
		t.Errorf("离开后 roleState 应回锚点: %s %+v", pl.roleState.Resource, pl.roleState.Position)
	}
	s.cloneMu.Lock()
	n := len(s.cloneInsts)
	s.cloneMu.Unlock()
	if n != 0 {
		t.Errorf("实例表应已清空: %d", n)
	}
	waitSwitchQuiet(t, s, pl)
	pl.npcMu.Lock()
	scene = pl.npcScene
	pl.npcMu.Unlock()
	if strings.Contains(scene, "#") {
		t.Errorf("回世界后 npcScene 不应再挂实例键: %q", scene)
	}
	// 实例目录出缓存。
	npcCatalogMu.Lock()
	_, cached := npcCatalogCache["clonezone001#1"]
	npcCatalogMu.Unlock()
	if cached {
		t.Error("销毁后实例目录应出缓存")
	}
}

func TestCloneTwoInstancesIsolated(t *testing.T) {
	s, a := newCloneFixture(t)
	b := s.players.AddPlayer(12, 0, "")
	b.State, b.haveRoleState = PlOnline, true
	b.roleState.Scene = a.roleState.Scene
	b.roleState.Resource = a.roleState.Resource
	b.roleState.Position = [4]float64{105, 5, 205, 0}
	bc := s.sceneNPCCatalog(b.roleState.Resource)
	b.npcMu.Lock()
	b.npcScene, b.npcVisible = bc.dir, map[uint32]bool{}
	b.npcMu.Unlock()

	dest := sceneDestination{Config: `ini\scene\clonezone001`, Resource: "clonezone001",
		Position: [4]float64{30, 5, -40, 2}}
	if err := s.cloneEnter(a, dest, 1, "test"); err != nil {
		t.Fatalf("A 进本: %v", err)
	}
	if err := s.cloneEnter(b, dest, 1, "test"); err != nil {
		t.Fatalf("B 进本: %v", err)
	}
	if a.cloneInst == b.cloneInst || a.cloneInst.no == b.cloneInst.no {
		t.Fatalf("两人应是两个实例: %d vs %d", a.cloneInst.no, b.cloneInst.no)
	}
	waitSwitchQuiet(t, s, a)
	waitSwitchQuiet(t, s, b)
	// 互见按场景键分组：同资源不同实例 → 互不可见。
	presenceMu.Lock()
	peersA, peersB := len(a.presence.peers), len(b.presence.peers)
	sceneA, sceneB := a.presence.scene, b.presence.scene
	presenceMu.Unlock()
	if peersA != 0 || peersB != 0 {
		t.Errorf("不同实例不应互见: A=%d B=%d", peersA, peersB)
	}
	if sceneA == sceneB || !strings.Contains(sceneA, "#") || !strings.Contains(sceneB, "#") {
		t.Errorf("互见分组应挂实例键: %q vs %q", sceneA, sceneB)
	}
	// 世界场景里的第三者与实例里的人也互不可见（场景键不同）。
	c := s.players.AddPlayer(13, 0, "")
	c.State = PlOnline
	presenceMu.Lock()
	c.presence = presenceState{scene: "born03_yanyuzhuang", peers: map[uint64]*Player{}}
	presenceMu.Unlock()
	s.presenceEnter(c)
	presenceMu.Lock()
	peersC := len(c.presence.peers)
	presenceMu.Unlock()
	if peersC != 0 {
		t.Errorf("世界场景的第三者不应看到实例里的人: %d", peersC)
	}
}

func TestCloneSaveAnchor(t *testing.T) {
	s, pl := newCloneFixture(t)
	dest := sceneDestination{Config: `ini\scene\clonezone001`, Resource: "clonezone001",
		Position: [4]float64{30, 5, -40, 2}}
	if err := s.cloneEnter(pl, dest, 3, "test"); err != nil {
		t.Fatalf("cloneEnter: %v", err)
	}
	pl.roleState.Position = [4]float64{55, 6, -66, 0} // 本内走动后的运行期位置
	var payload []byte
	prev := roleSaveObserver
	roleSaveObserver = func(got []byte) { payload = append([]byte(nil), got...) }
	t.Cleanup(func() { roleSaveObserver = prev })
	s.sendRoleSave(pl) // 测试内网无 store：SendToStore 失败，载荷经观察缝断言
	if payload == nil {
		t.Fatal("存档载荷未产生")
	}
	body := string(payload)
	if !strings.Contains(body, `born03_yanyuzhuang`) {
		t.Errorf("落库应带锚点场景: %q", body[:min(len(body), 200)])
	}
	if strings.Contains(body, "clonezone001") {
		t.Errorf("落库不应落副本场景: %q", body[:min(len(body), 200)])
	}
	// 运行期权威态不被存档改写。
	if pl.roleState.Resource != "clonezone001" || pl.roleState.Position[0] != 55 {
		t.Errorf("存档改写了运行期权威态: %s %+v", pl.roleState.Resource, pl.roleState.Position)
	}
}

func TestCloneDisconnectDestroys(t *testing.T) {
	s, pl := newCloneFixture(t)
	dest := sceneDestination{Config: `ini\scene\clonezone001`, Resource: "clonezone001",
		Position: [4]float64{30, 5, -40, 2}}
	if err := s.cloneEnter(pl, dest, 1, "test"); err != nil {
		t.Fatalf("cloneEnter: %v", err)
	}
	s.cloneLeaveOnDisconnect(pl)
	if pl.cloneInst != nil {
		t.Error("断线后 cloneInst 应清空")
	}
	s.cloneMu.Lock()
	n := len(s.cloneInsts)
	s.cloneMu.Unlock()
	if n != 0 {
		t.Errorf("断线后实例表应清空: %d", n)
	}
}

func TestCloneGmCommandEnterLeave(t *testing.T) {
	s, pl := newCloneFixture(t)
	s.players.SetupPlayerName(pl.Conn1, pl.Conn2, "谁")
	gm := func(fields ...string) string {
		t.Helper()
		client, server := net.Pipe()
		defer client.Close()
		done := make(chan struct{})
		go func() {
			(&EchoConsole{srv: s}).gmCommand(server, fields)
			server.Close()
			close(done)
		}()
		out, _ := io.ReadAll(client)
		<-done
		return string(out)
	}
	got := gm("clone", "谁", "enter", "clonezone001", "1", "30", "5", "-40")
	if pl.cloneInst == nil {
		t.Fatalf("gm clone enter 未建实例: %s", got)
	}
	if !strings.Contains(got, "clonezone001#1") || !strings.HasSuffix(got, ">end\r") {
		t.Errorf("进本应答: %q", got)
	}
	waitSwitchQuiet(t, s, pl) // 进本就绪后才谈离开（在途切换会被拒——真机同理）
	got = gm("clone", "谁", "info")
	if !strings.Contains(got, "anchor=") {
		t.Errorf("info 应带锚点: %q", got)
	}
	got = gm("clone", "谁", "leave")
	if pl.cloneInst != nil || !strings.Contains(got, "switching") {
		t.Errorf("leave 未生效: %q", got)
	}
	got = gm("clone", "谁", "insts")
	if !strings.Contains(got, "(none)") {
		t.Errorf("leave 后 insts 应为空: %q", got)
	}
}

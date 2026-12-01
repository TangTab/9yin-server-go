package eventbus

import (
	"strconv"
	"strings"
	"testing"
)

// fakeHost 非 fsgame 的宿主：类表（子→父）+ 对象列，验证总线不依赖任何内核类型。
type fakeHost struct {
	parents map[string]string
	objs    []PersistID
}

func newFakeHost() (*fakeHost, *Bus[*fakeHost]) {
	h := &fakeHost{parents: map[string]string{
		"role": "player", "AttackNpc": "npc", "player": "", "npc": "",
	}}
	bus := New[*fakeHost](func(k *fakeHost, class string) (string, bool) {
		p, ok := k.parents[class]
		return p, ok
	}, func(k *fakeHost) []PersistID { return k.objs })
	return h, bus
}

func TestEventInheritanceAndCount(t *testing.T) {
	h, bus := newFakeHost()
	const role = PersistID(7)
	var seen []string
	bus.OnEvent("player", "OnEntry", func(_ *fakeHost, self, from PersistID, args VarList) {
		seen = append(seen, "player")
		if self != role || from != NullPersistID || len(args) > 0 && args.Int(0) != 3 {
			t.Errorf("实参透传错位 self=%v from=%v args=%v", self, from, args)
		}
	})
	bus.OnEvent("role", "OnEntry", func(_ *fakeHost, _, _ PersistID, _ VarList) { seen = append(seen, "role") })
	bus.OnEvent("npc", "OnEntry", func(_ *fakeHost, _, _ PersistID, _ VarList) { seen = append(seen, "npc") })
	// role 继承 player：先自身（role）后祖先（player）——类链上溯多播。
	if n := bus.FireEvent(h, "role", "OnEntry", role, NullPersistID, VarList{int32(3)}); n != 2 {
		t.Fatalf("role:OnEntry 应命中 2 个处理器 n=%d", n)
	}
	if strings.Join(seen, ",") != "role,player" {
		t.Fatalf("类链多播序 = %v，want role,player", seen)
	}
	// player 只收自己那一层。
	seen = nil
	if n := bus.FireEvent(h, "player", "OnEntry", role, NullPersistID, nil); n != 1 || strings.Join(seen, ",") != "player" {
		t.Fatalf("player:OnEntry n=%d seen=%v", n, seen)
	}
	// 未登记的类：只按精确名分发一次，不再上溯。
	seen = nil
	bus.OnEvent("Ghost", "OnEntry", func(_ *fakeHost, _, _ PersistID, _ VarList) { seen = append(seen, "ghost") })
	if n := bus.FireEvent(h, "Ghost", "OnEntry", role, NullPersistID, nil); n != 1 || len(seen) != 1 {
		t.Fatalf("未登记类应只命中自身 n=%d seen=%v", n, seen)
	}
	// 类级回调同一条链，收到的 class 恒为触发的类。
	var classes []string
	bus.OnClassEvent("player", "OnCreateClass", func(_ *fakeHost, class string) { classes = append(classes, class) })
	bus.FireClassEvent(h, "role", "OnCreateClass")
	if len(classes) != 1 || classes[0] != "role" {
		t.Fatalf("类级回调应带触发类 role：%v", classes)
	}
}

func TestCommandChannels(t *testing.T) {
	h, bus := newFakeHost()
	var log []string
	bus.OnCommand("player", 100, func(_ *fakeHost, _, _ PersistID, _ VarList) { log = append(log, "custom") })
	bus.OnIntCommand("player", 100, func(_ *fakeHost, _, _ PersistID, _ VarList) { log = append(log, "int") })
	bus.OnIntCommand("player", 200, func(_ *fakeHost, _, _ PersistID, _ VarList) { log = append(log, "int2") })
	bus.OnCommand("role", 200, func(_ *fakeHost, _, _ PersistID, _ VarList) { log = append(log, "rolecustom") })

	// DispatchCommand：custom 通道优先（单播），命中即止——int 不跑。
	if !bus.DispatchCommand(h, "role", 100, 1, NullPersistID, nil) || strings.Join(log, ",") != "custom" {
		t.Fatalf("custom 优先单播 log=%v", log)
	}
	// role 层的 custom 先于祖先 player 的 int。
	log = nil
	if !bus.DispatchCommand(h, "role", 200, 1, NullPersistID, nil) || strings.Join(log, ",") != "rolecustom" {
		t.Fatalf("子类 custom 应先命中 log=%v", log)
	}
	// DispatchIntCommand：命令通道多播（注册序），未命中回落 custom。
	bus.OnIntCommand("player", 300, func(_ *fakeHost, _, _ PersistID, _ VarList) { log = append(log, "a") })
	bus.OnIntCommand("player", 300, func(_ *fakeHost, _, _ PersistID, _ VarList) { log = append(log, "b") })
	log = nil
	if !bus.DispatchIntCommand(h, "role", 300, 1, NullPersistID, nil) || strings.Join(log, ",") != "a,b" {
		t.Fatalf("int 多播按注册序 log=%v", log)
	}
	log = nil
	if !bus.DispatchIntCommand(h, "role", 100, 1, NullPersistID, nil) || strings.Join(log, ",") != "int" {
		t.Fatalf("int 通道应命中 player:100 log=%v", log)
	}
	log = nil
	if bus.DispatchCommand(h, "npc", 999, 1, NullPersistID, nil) || len(log) != 0 {
		t.Fatalf("未登记命令应未命中 log=%v", log)
	}
	// 字符串命令：类链单播，返回是否命中。
	bus.OnStringCommand("player", "chat", func(_ *fakeHost, _, _ PersistID, _ VarList) { log = append(log, "chat") })
	log = nil
	if !bus.DispatchStringCommand(h, "role", "chat", 1, NullPersistID, nil) || strings.Join(log, ",") != "chat" {
		t.Fatalf("字符串命令类链单播 log=%v", log)
	}
	if bus.DispatchStringCommand(h, "role", "nope", 1, NullPersistID, nil) {
		t.Fatal("未登记的字符串命令不应命中")
	}
}

func TestHeartBeatsCriticalsRecHooks(t *testing.T) {
	h, bus := newFakeHost()
	h.objs = []PersistID{1, 2}
	var beats []string
	bus.HeartBeat("M::HB_A", func(_ *fakeHost, self PersistID, n int32) {
		beats = append(beats, "A:"+strconv.Itoa(int(self))+":"+strconv.Itoa(int(n)))
	})
	bus.HeartBeat("M::HB_B", func(_ *fakeHost, self PersistID, _ int32) {
		beats = append(beats, "B:"+strconv.Itoa(int(self)))
	})
	bus.TickHeartBeats(h, 1)
	// 心跳为主序、对象为次序；拍数透传。
	if strings.Join(beats, ",") != "A:1:1,A:2:1,B:1,B:2" {
		t.Fatalf("心跳泵序 = %v", beats)
	}
	if names := bus.HeartBeatNames(); strings.Join(names, ",") != "M::HB_A,M::HB_B" {
		t.Fatalf("心跳名 %v", names)
	}

	// 临界：类链多播，带属性名与旧值。
	var crits []string
	bus.Critical("player", "Level", func(_ *fakeHost, self PersistID, prop string, old Var) {
		crits = append(crits, prop+"="+old.(string))
	})
	bus.FireCritical(h, "role", "Level", 1, "9")
	if strings.Join(crits, ",") != "Level=9" {
		t.Fatalf("临界通知 %v", crits)
	}
	// 记录钩子：按记录名，不走类链。
	var recs []string
	bus.RecHook("TaskRec", func(_ *fakeHost, self PersistID, record string, op, row int32) {
		recs = append(recs, record)
	})
	bus.FireRecHook(h, 1, "TaskRec", 1, 0)
	if len(recs) != 1 {
		t.Fatalf("记录钩子 %v", recs)
	}
	// 没有对象枚举器：心跳泵空转不崩；没有继承源：只分发自身。
	bare := New[*fakeHost](nil, nil)
	bare.HeartBeat("x", func(*fakeHost, PersistID, int32) { t.Fatal("空对象枚举器不应驱动心跳") })
	bare.TickHeartBeats(h, 1)
	bare.OnEvent("player", "E", func(*fakeHost, PersistID, PersistID, VarList) {})
	if n := bare.FireEvent(h, "role", "E", 1, NullPersistID, nil); n != 0 {
		t.Fatalf("无继承源时 role 不应上溯到 player n=%d", n)
	}
}

func TestSourceMatches(t *testing.T) {
	cases := []struct {
		source, class, event string
		want                 bool
	}{
		{"player", "player", "OnReady", true},
		{"player:OnReady", "player", "OnReady", true},
		{"player:OnReady", "player", "OnEntry", false},
		{"player:OnReady|player:OnEntry", "player", "OnEntry", true},
		{" player:OnReady | player:OnEntry ", "player", "OnEntry", true},
		{"", "player", "OnReady", false},
		{"npc", "player", "OnReady", false},
		{"player", "role", "OnReady", false},
	}
	for _, c := range cases {
		c := c
		if got := SourceMatches(c.source, c.class, c.event); got != c.want {
			t.Errorf("SourceMatches(%q,%q,%q)=%v want %v", c.source, c.class, c.event, got, c.want)
		}
	}
	evs := SourceEvents("player:OnReady|player|npc:kill")
	if !evs["player"]["OnReady"] || !evs["player"][""] || !evs["npc"]["kill"] || len(evs) != 2 {
		t.Fatalf("SourceEvents = %v", evs)
	}
}

func TestPersistIDAndVarList(t *testing.T) {
	id := MakePersistID(7, 3)
	if id.ID() != 7 || id.Serial() != 3 || !id.Valid() || NullPersistID.Valid() {
		t.Fatalf("PersistID 组装/拆解错位 %v", id)
	}
	var l VarList
	l.Append(int32(5)).Append("x").Append(id)
	if l.Len() != 3 || l.Int(0) != 5 || l.String(1) != "x" || l.Object(2) != id || l.Int(9) != 0 {
		t.Fatalf("VarList 取值错位 %v", l)
	}
	if s := New[int](nil, nil).String(); !strings.HasPrefix(s, "Bus{events=0 cmds=0 heartbeats=0 criticals=0 rechoks=0}") {
		t.Fatalf("String = %q", s)
	}
}

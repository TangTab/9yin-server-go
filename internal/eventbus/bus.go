package eventbus

import "fmt"

// 六类回调签名（对应官方注册面；第一参恒为宿主上下文 K——官方 IKernel*）。

// ClassCallbackFn 类级回调（AddClassCallback；官方首事件 "OnCreateClass"，
// 类 schema 就绪时触发一次，模块在此声明类属性/记录——Go 面即装载 struct XML）。
type ClassCallbackFn[K any] func(k K, class string)

// EventFn 事件回调（AddEventCallback：类 + 事件名 → 处理器；
// 形参 (kernel, self, from, args) 对齐官方
// int fn(IKernel*, PERSISTID const&, PERSISTID const&, IVarList const&)）。
type EventFn[K any] func(k K, self, from PersistID, args VarList)

// CmdFn 整型命令回调（AddIntCustomHook/AddIntCommandHook：类 + 命令号 → 处理器；
// 客户端整型命令是玩家操作的主入口，PlayerBase 命令 0xC/0x33E/0x35C/0x3F7 等）。
type CmdFn[K any] func(k K, self, from PersistID, args VarList)

// HeartBeatFn 心跳（DeclareHeartBeat：命名定时器，官方按场景节拍驱动）。
type HeartBeatFn[K any] func(k K, self PersistID, beats int32)

// CriticalFn 临界变量回调（DeclareCritical：类属性变更即触发，
// 形参对齐 int fn(IKernel*, PERSISTID const&, char const*, IVar const&)）。
type CriticalFn[K any] func(k K, self PersistID, prop string, old Var)

// RecHookFn 记录钩子（DeclareRecHook：记录行变更触发；
// 官方 int fn(IKernel*, PERSISTID const&, int op, int row, int col)）。
type RecHookFn[K any] func(k K, self PersistID, record string, op, row int32)

// Bus 六类回调总线（官方 CEventCmdMnger + CKernel 注册面的等价物）。
// 命名心跳为全局单例；类事件按 (类,事件) 多播；命令按 (类,命令号) 单播——
// 官方分两条注册/分发通道：AddIntCustomHook（客户端 custom 通道）与
// AddIntCommandHook（命令通道），两表独立（同号不冲突，如 0x138 既登记
// TeamModule::OnCustomLeave（custom）又登记 FriendModule::OnTransDecTicketRes
// （command））；字符串命令（AddCommandHook，如 "chat"）按 (类,命令名) 单播。
//
// K 是宿主上下文：parent / objects 两个构造参数把「类继承链上溯」与
// 「心跳泵的对象枚举」交回宿主，总线自身不认识任何内核类型。
type Bus[K any] struct {
	classEvents map[string][]ClassCallbackFn[K] // (类|事件) → 类级回调
	events      map[string][]EventFn[K]         // (类|事件) → 事件回调
	customCmds  map[string]map[int32]CmdFn[K]   // 类 → 命令号 → AddIntCustomHook 处理器（单播）
	intCmds     map[string]map[int32][]CmdFn[K] // 类 → 命令号 → AddIntCommandHook 处理器（多播：0x268 击杀广播被 Friend/Fight/Buffer/QuestCriteria/Achievement 五模块同注册定案）
	strCmds     map[string]CmdFn[K]             // (类|命令名) → 处理器（字符串命令）
	heartbeats  []namedBeat[K]
	criticals   map[string][]CriticalFn[K] // (类|属性) → 回调
	recHooks    map[string][]RecHookFn[K]  // 记录名（或 Class::Name）→ 回调

	// parent 类继承链上溯（原 k.Class(c).Parent）：返回父类名；ok=false＝类未
	// 登记，链到此为止。nil＝没有继承（只分发 class 自身）。
	parent func(k K, class string) (parent string, ok bool)
	// objects 心跳泵的对象枚举（原直接遍历 k.objects）；nil＝心跳泵空转。
	objects func(k K) []PersistID
}

type namedBeat[K any] struct {
	name string
	fn   HeartBeatFn[K]
}

func busKey(class, name string) string { return class + "\x00" + name }

// New 建一条总线。parent / objects 的语义见 Bus；都可 nil。
func New[K any](parent func(k K, class string) (string, bool), objects func(k K) []PersistID) *Bus[K] {
	return &Bus[K]{
		classEvents: make(map[string][]ClassCallbackFn[K]),
		events:      make(map[string][]EventFn[K]),
		customCmds:  make(map[string]map[int32]CmdFn[K]),
		intCmds:     make(map[string]map[int32][]CmdFn[K]),
		strCmds:     make(map[string]CmdFn[K]),
		criticals:   make(map[string][]CriticalFn[K]),
		recHooks:    make(map[string][]RecHookFn[K]),
		parent:      parent,
		objects:     objects,
	}
}

// OnClassEvent 类级回调注册（AddClassCallback(class, event, fn)）。
func (b *Bus[K]) OnClassEvent(class, event string, fn ClassCallbackFn[K]) {
	b.classEvents[busKey(class, event)] = append(b.classEvents[busKey(class, event)], fn)
}

// OnEvent 事件回调注册（AddEventCallback(class, event, fn)）。
func (b *Bus[K]) OnEvent(class, event string, fn EventFn[K]) {
	b.events[busKey(class, event)] = append(b.events[busKey(class, event)], fn)
}

// OnCommand 类命令注册（AddIntCustomHook(class, cmd, fn)；单播，后注册覆盖——
// 官方同名命令由装载序决定唯一处理器）。
func (b *Bus[K]) OnCommand(class string, cmd int32, fn CmdFn[K]) {
	if _, ok := b.customCmds[class]; !ok {
		b.customCmds[class] = make(map[int32]CmdFn[K])
	}
	b.customCmds[class][cmd] = fn
}

// OnIntCommand 命令通道注册（AddIntCommandHook(class, cmd, fn)；与
// OnCommand 分表且多播——官方 0x268 击杀通知由五个模块同注册，
// 分发按注册序全量调用）。
func (b *Bus[K]) OnIntCommand(class string, cmd int32, fn CmdFn[K]) {
	if _, ok := b.intCmds[class]; !ok {
		b.intCmds[class] = make(map[int32][]CmdFn[K])
	}
	b.intCmds[class][cmd] = append(b.intCmds[class][cmd], fn)
}

// OnStringCommand 字符串命令注册（AddCommandHook/AddCustomHook(class, name, fn)；
// 客户端字符串命令通道，如聊天发送 "chat"）。
func (b *Bus[K]) OnStringCommand(class, name string, fn CmdFn[K]) {
	b.strCmds[busKey(class, name)] = fn
}

// DispatchStringCommand 字符串命令路由（类继承链上溯；返回是否命中）。
func (b *Bus[K]) DispatchStringCommand(k K, class, name string, self, from PersistID, args VarList) bool {
	hit := false
	b.walk(k, class, func(c string) bool {
		if fn, ok := b.strCmds[busKey(c, name)]; ok {
			fn(k, self, from, args)
			hit = true
		}
		return hit
	})
	return hit
}

// HeartBeat 心跳注册（DeclareHeartBeat(name, fn)）。
func (b *Bus[K]) HeartBeat(name string, fn HeartBeatFn[K]) {
	b.heartbeats = append(b.heartbeats, namedBeat[K]{name: name, fn: fn})
}

// Critical 临界注册（DeclareCritical(class, prop, fn)）。
func (b *Bus[K]) Critical(class, prop string, fn CriticalFn[K]) {
	k := busKey(class, prop)
	b.criticals[k] = append(b.criticals[k], fn)
}

// RecHook 记录钩子注册（DeclareRecHook(name, fn)）。
func (b *Bus[K]) RecHook(name string, fn RecHookFn[K]) {
	b.recHooks[name] = append(b.recHooks[name], fn)
}

// walk 沿类继承链自 class 起上溯（含自身），逐类调 visit；visit 返回 true 中止。
func (b *Bus[K]) walk(k K, class string, visit func(class string) bool) {
	for c := class; c != ""; {
		if visit(c) {
			return
		}
		if b.parent == nil {
			return
		}
		parent, ok := b.parent(k, c)
		if !ok {
			return
		}
		c = parent
	}
}

// FireClassEvent 触发类级回调（类继承链上溯多播：role 事件 player 类也收）。
func (b *Bus[K]) FireClassEvent(k K, class, event string) {
	b.walk(k, class, func(c string) bool {
		for _, fn := range b.classEvents[busKey(c, event)] {
			fn(k, class)
		}
		return false
	})
}

// FireEvent 触发事件（类继承链上溯多播；返回命中的处理器数）。
func (b *Bus[K]) FireEvent(k K, class, event string, self, from PersistID, args VarList) int {
	n := 0
	b.walk(k, class, func(c string) bool {
		for _, fn := range b.events[busKey(c, event)] {
			fn(k, self, from, args)
			n++
		}
		return false
	})
	return n
}

// DispatchCommand 整型命令路由（custom 通道优先——单播，未命中回落
// 命令通道——多播；类继承链上溯；返回是否命中）。
func (b *Bus[K]) DispatchCommand(k K, class string, cmd int32, self, from PersistID, args VarList) bool {
	if b.walkCustom(k, class, cmd, self, from, args) {
		return true
	}
	return b.DispatchIntCommand(k, class, cmd, self, from, args)
}

// DispatchIntCommand 命令通道路由（多播全量，注册序调用——官方 0x268
// 击杀广播五模块同收语义；未命中回落 custom 通道）。
func (b *Bus[K]) DispatchIntCommand(k K, class string, cmd int32, self, from PersistID, args VarList) bool {
	hit := false
	b.walk(k, class, func(c string) bool {
		if m := b.intCmds[c]; m != nil {
			if fns, ok := m[cmd]; ok {
				for _, fn := range fns {
					fn(k, self, from, args)
				}
				hit = true
			}
		}
		return hit
	})
	if hit {
		return true
	}
	return b.walkCustom(k, class, cmd, self, from, args)
}

// walkCustom custom 通道遍历（单播，后注册覆盖）。
func (b *Bus[K]) walkCustom(k K, class string, cmd int32, self, from PersistID, args VarList) bool {
	hit := false
	b.walk(k, class, func(c string) bool {
		if m := b.customCmds[c]; m != nil {
			if fn, ok := m[cmd]; ok {
				fn(k, self, from, args)
				hit = true
			}
		}
		return hit
	})
	return hit
}

// FireCritical 属性变更通知（类继承链上溯多播）。
func (b *Bus[K]) FireCritical(k K, class, prop string, self PersistID, old Var) {
	b.walk(k, class, func(c string) bool {
		for _, fn := range b.criticals[busKey(c, prop)] {
			fn(k, self, prop, old)
		}
		return false
	})
}

// FireRecHook 记录行变更通知。
func (b *Bus[K]) FireRecHook(k K, self PersistID, record string, op, row int32) {
	for _, fn := range b.recHooks[record] {
		fn(k, self, record, op, row)
	}
}

// TickHeartBeats 心跳泵：对每个存活对象驱动全部命名心跳一拍
// （官方按 FxCore 定步泵驱动；beats 为累计拍数）。没有对象枚举器时空转。
func (b *Bus[K]) TickHeartBeats(k K, beats int32) {
	if b.objects == nil {
		return
	}
	for _, hb := range b.heartbeats {
		for _, o := range b.objects(k) {
			hb.fn(k, o, beats)
		}
	}
}

// HeartBeatNames 已注册心跳名（测试与对照用）。
func (b *Bus[K]) HeartBeatNames() []string {
	out := make([]string, 0, len(b.heartbeats))
	for _, hb := range b.heartbeats {
		out = append(out, hb.name)
	}
	return out
}

// String 总线注册面概览。
func (b *Bus[K]) String() string {
	n := 0
	for _, m := range b.customCmds {
		n += len(m)
	}
	for _, m := range b.intCmds {
		n += len(m)
	}
	return fmt.Sprintf("Bus{events=%d cmds=%d heartbeats=%d criticals=%d rechoks=%d}",
		len(b.events), n, len(b.heartbeats), len(b.criticals), len(b.recHooks))
}

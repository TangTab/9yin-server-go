package fsgame

import "github.com/lizhanyin/9yin-server-go/internal/eventbus"

// 六类回调签名（对应官方注册面；第一参恒为 Kernel）。类型本体在
// internal/eventbus（2026-12-01 总线与宿主解耦：Bus[K] 泛化，九阴世界服
// fssoloworld 另建一条 Bus[*Server]）；这里是 K=*Kernel 的实例化别名——
// 模块里 func(k *Kernel, self, from PersistID, args VarList) 字面量照旧满足
// EventFn，分发语义（类链多播 / custom 单播→命令通道多播回落 / 心跳 /
// 临界 / 记录钩子）逐条同款。
type (
	// ClassCallbackFn 类级回调（AddClassCallback；官方首事件 "OnCreateClass"，
	// 类 schema 就绪时触发一次，模块在此声明类属性/记录——Go 面即装载 struct XML）。
	ClassCallbackFn = eventbus.ClassCallbackFn[*Kernel]
	// EventFn 事件回调（AddEventCallback：类 + 事件名 → 处理器；
	// 形参 (kernel, self, from, args) 对齐官方
	// int fn(IKernel*, PERSISTID const&, PERSISTID const&, IVarList const&)）。
	EventFn = eventbus.EventFn[*Kernel]
	// CmdFn 整型命令回调（AddIntCustomHook/AddIntCommandHook：类 + 命令号 → 处理器；
	// 客户端整型命令是玩家操作的主入口，PlayerBase 命令 0xC/0x33E/0x35C/0x3F7 等）。
	CmdFn = eventbus.CmdFn[*Kernel]
	// HeartBeatFn 心跳（DeclareHeartBeat：命名定时器，官方按场景节拍驱动）。
	HeartBeatFn = eventbus.HeartBeatFn[*Kernel]
	// CriticalFn 临界变量回调（DeclareCritical：类属性变更即触发，
	// 形参对齐 int fn(IKernel*, PERSISTID const&, char const*, IVar const&)）。
	CriticalFn = eventbus.CriticalFn[*Kernel]
	// RecHookFn 记录钩子（DeclareRecHook：记录行变更触发；
	// 官方 int fn(IKernel*, PERSISTID const&, int op, int row, int col)）。
	RecHookFn = eventbus.RecHookFn[*Kernel]
	// Bus 六类回调总线（官方 CEventCmdMnger + CKernel 注册面的等价物）：
	// 命名心跳为全局单例；类事件按 (类,事件) 多播；命令按 (类,命令号) 单播——
	// AddIntCustomHook（客户端 custom 通道）与 AddIntCommandHook（命令通道）
	// 两表独立（同号不冲突，如 0x138 既登记 TeamModule::OnCustomLeave（custom）
	// 又登记 FriendModule::OnTransDecTicketRes（command））；字符串命令
	// （AddCommandHook，如 "chat"）按 (类,命令名) 单播。
	Bus = eventbus.Bus[*Kernel]
)

// NewBus 创建空总线：类链上溯走 Kernel.Class（logic_class.xml 的父类），心跳泵
// 枚举 Kernel 的对象表。
func NewBus() *Bus {
	return eventbus.New[*Kernel](func(k *Kernel, class string) (string, bool) {
		cd := k.Class(class)
		if cd == nil {
			return "", false
		}
		return cd.Parent, true
	}, (*Kernel).ObjectsSnapshot)
}

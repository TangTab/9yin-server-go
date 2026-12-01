// Package eventbus 回调总线：官方 CEventCmdMnger + CKernel 注册面的 Go 面，
// 与宿主内核解耦——internal/fsgame（黑金同构的玩法层复刻）与
// internal/fssoloworld（九阴世界服）各建一条，六类注册面与分发语义同一份。
//
// 由 fsgame/eventbus.go、fsgame/varlist.go、fsgame/stagemods.go 的词汇类型
// 抽出（2026-12-01）：
//
//	VarList / PersistID / Var        回调与命令的参数列、对象弱引用句柄
//	Bus[K]                           六类回调总线；K＝宿主上下文（官方 IKernel*）
//	StageTrigger / StageCondition / StageBehavior
//	                                 触发器词汇（官方 stagemodule 管线的定义面）
//
// 原版长在 fsgame.Kernel 上的两处耦合改成构造参数：
//
//	parent(k, class)  类继承链上溯（原 k.Class(c).Parent）——事件 / 命令 /
//	                  临界沿类链多播，子类对象收到祖先类上登记的回调
//	objects(k)        心跳泵的对象枚举（原直接遍历 k.objects）
//
// 分发语义（与 fsgame 逐行同款）：
//
//	OnEvent          事件回调（AddEventCallback(class, event, fn)）：类链多播
//	OnCommand        客户端整型命令（AddIntCustomHook）：custom 通道单播，未命中
//	                 回落命令通道
//	OnIntCommand     命令通道（AddIntCommandHook）：多播，未命中回落 custom 通道
//	OnStringCommand  字符串命令（AddCommandHook / AddCustomHook(class, name)）：单播
//	HeartBeat        命名心跳（DeclareHeartBeat）：TickHeartBeats 对 objects 逐个驱动
//	Critical         临界变量（DeclareCritical）：属性变更通知，类链多播
//	RecHook          记录钩子（DeclareRecHook）：记录行变更通知
//
// 总线不做并发保护：注册在装配期、分发在宿主事件循环上，与官方同构。
package eventbus

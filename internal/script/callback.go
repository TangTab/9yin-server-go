package script

// callback.go 宿主回调语境识别：VM 上的回调深度计数。
//
// 约定：VM 只在事件循环上使用（fssoloworld 全部玩家状态都投回 reactor 单协
// 程，见 host-concurrency 模型）。因此「cbDepth > 0」当且仅当当前协程正在
// 执行某个 nx_* 宿主回调——而回调只由 VM 在持锁协程上同步调起。宿主代码在
// 回调里再发起脚本调用（任务钩子里 nx_accept_task → 链式接取又发
// Task_After_Accept；物品 on_use 里 nx_use_skill_to_target → 技能钩子）时，
// Func.Call 据此跳过加锁，不再自锁。语义与 Reentrant 同，只是不必逐个回调
// 入口手工传递调用面。
//
// 不变量：任何**不在事件循环上**的协程都不得使用带 World 的 VM（否则计数
// 分不出持锁协程）。需要从编外协程调脚本时先 onEventLoop 投回。

import lua "github.com/yuin/gopher-lua"

// inCallback 当前协程是否正在宿主回调里（VM 锁已由外层调用持有）。
func (vm *VM) inCallback() bool { return vm.cbDepth > 0 }

// wrap 把一个 nx_* 实现包成回调语境感知的版本：进出回调各记一笔深度。
// 回调里 L.RaiseError 以 panic 展开错误——defer 保证深度复原。
func (vm *VM) wrap(fn lua.LGFunction) lua.LGFunction {
	return func(L *lua.LState) int {
		vm.cbDepth++
		defer func() { vm.cbDepth-- }()
		return fn(L)
	}
}

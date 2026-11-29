package modifypack

import "sync/atomic"

// default.go 进程级缺省包集：进场帧生成（entergen）不带数据根，来源展开包行时
// 从这里取。宿主在数据根确定后装载一次并登记（与 fivedim.SetDefault 同一模式）。

var defaultSet atomic.Pointer[Set]

// SetDefault 登记进程级缺省包集（nil＝撤销）。
func SetDefault(set *Set) { defaultSet.Store(set) }

// Default 进程级缺省包集；未登记为 nil。nil 上调用 Pack / Prop 安全（返回 false）。
func Default() *Set { return defaultSet.Load() }

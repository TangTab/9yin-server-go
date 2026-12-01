package script

// compat.go Lua 5.0 方言垫片：黑金服务端脚本是 5.0 时代写的，本 VM 是
// gopher-lua（5.1 方言）。只垫语料里实际用到的差异：
//
//	table.getn(t)   5.0 的取长度（5.1 起是 #t）；四域 15 份脚本在用
//	table.setn(t,n) 5.0 的设长度；5.1 起无操作
//
// 5.0 函数内的隐式局部 arg（EventCheck.lua / gm.lua 的 vararg 读法）不垫：
// 四域脚本零使用，且 5.1 无法在函数体内注入局部——那两份文件不在本宿主的
// 装载面内。

import lua "github.com/yuin/gopher-lua"

// registerCompat 登记 5.0 兼容函数（宿主已有的不覆盖）。
func (vm *VM) registerCompat() {
	L := vm.l
	table, ok := L.GetGlobal("table").(*lua.LTable)
	if !ok {
		return
	}
	if table.RawGetString("getn") == lua.LNil {
		table.RawSetString("getn", L.NewFunction(func(L *lua.LState) int {
			if L.GetTop() == 0 {
				L.Push(lua.LNumber(0))
				return 1
			}
			L.Push(lua.LNumber(L.ObjLen(L.Get(1))))
			return 1
		}))
	}
	if table.RawGetString("setn") == lua.LNil {
		table.RawSetString("setn", L.NewFunction(func(L *lua.LState) int { return 0 }))
	}
}

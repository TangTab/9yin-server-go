package script

// api_cultivation.go 修炼族宿主能力面（丹药脚本 item/propmodify/* 用）。
//
// 签名是本仓口径——官服接口参考（Res/lua/可以直接使用的LUA接口.txt 等）里没有
// 这几个函数：官服的 PropModifyPack 道具是引擎直接 IncProp 目标属性，不走脚本。
//
//	nx_faculty_info(player)         → kind, level, fill, total, maxLevel
//	    主修炼位（玩家属性 FacultyName）：kind 0 没选 / 1 内功书 / 2 招式；
//	    level 层、fill 本层已积、total 本层所需、maxLevel 修炼上限。
//	nx_add_faculty(player, n)       → granted   修为 +n（已满 / 非法 0）
//	nx_add_faculty_fill(player, n)  → applied   主修炼位修炼度 +n（没选 / 已到上限 0）
//	nx_add_zhenqi(player, n [, free]) → applied   当前修炼经脉真气 +n（没在修经脉 0）；
//	    free 真值＝不占今日真气额度（汇气丹「不消耗玩家真气上限」一类；缺省占额度）

// 宿主没实现 CultivationHost 时按失败返回（0 / 全 0），留痕一次。

import lua "github.com/yuin/gopher-lua"

// CultivationHost 修炼族宿主能力面（实现 fssoloworld/luacultivation.go）。
type CultivationHost interface {
	// FacultyInfo 主修炼位：kind 0 没选 / 1 内功书 / 2 招式；层 / 本层已积 /
	// 本层所需 / 修炼上限。
	FacultyInfo(self Handle) (kind, level, fill, total, maxLevel int)
	// AddFaculty 修为加 n，返回实入账。
	AddFaculty(self Handle, n int64) int64
	// AddFacultyFill 主修炼位修炼度加 n，返回实灌。
	AddFacultyFill(self Handle, n int64) int64
	// AddZhenQi 当前修炼经脉真气加 n，返回实入账；free＝不占今日真气额度。
	AddZhenQi(self Handle, n int64, free bool) int64
}

// cultivationHost 取修炼族能力面（缺席留痕一次、返回 nil）。
func (vm *VM) cultivationHost(want string) CultivationHost {
	if h, ok := vm.world.(CultivationHost); ok {
		return h
	}
	vm.absent(want, "CultivationHost")
	return nil
}

// fnFacultyInfo nx_faculty_info(player) → kind, level, fill, total, maxLevel。
func (vm *VM) fnFacultyInfo(L *lua.LState) int {
	kind, level, fill, total, maxLevel := 0, 0, 0, 0, 0
	if h := vm.cultivationHost("nx_faculty_info"); h != nil {
		if self, valid := toHandle(L, 1); valid {
			kind, level, fill, total, maxLevel = h.FacultyInfo(self)
		}
	}
	L.Push(lua.LNumber(kind))
	L.Push(lua.LNumber(level))
	L.Push(lua.LNumber(fill))
	L.Push(lua.LNumber(total))
	L.Push(lua.LNumber(maxLevel))
	return 5
}

// fnAddAmount nx_add_*（self, n）→ 实入账的公共形：n 非正数不调宿主。
func (vm *VM) fnAddAmount(want string, call func(h CultivationHost, self Handle, n int64) int64) lua.LGFunction {
	return func(L *lua.LState) int {
		applied := int64(0)
		if h := vm.cultivationHost(want); h != nil {
			if self, valid := toHandle(L, 1); valid {
				if n := argValue(L, 2).Number(); n > 0 {
					applied = call(h, self, int64(n))
				}
			}
		}
		L.Push(lua.LNumber(applied))
		return 1
	}
}

// fnAddZhenQi nx_add_zhenqi(player, n [, free]) → 实入账；第三参真值＝不占今日额度。
func (vm *VM) fnAddZhenQi(L *lua.LState) int {
	applied := int64(0)
	if h := vm.cultivationHost("nx_add_zhenqi"); h != nil {
		if self, valid := toHandle(L, 1); valid {
			if n := argValue(L, 2).Number(); n > 0 {
				applied = h.AddZhenQi(self, int64(n), argValue(L, 3).Truthy())
			}
		}
	}
	L.Push(lua.LNumber(applied))
	return 1
}

// registerCultivation 登记修炼族（registerExt 调）。
func (vm *VM) registerCultivation() {
	for name, fn := range map[string]lua.LGFunction{
		"nx_faculty_info":     vm.fnFacultyInfo,
		"nx_add_faculty":      vm.fnAddAmount("nx_add_faculty", CultivationHost.AddFaculty),
		"nx_add_faculty_fill": vm.fnAddAmount("nx_add_faculty_fill", CultivationHost.AddFacultyFill),
		"nx_add_zhenqi":       vm.fnAddZhenQi,
	} {
		vm.l.SetGlobal(name, vm.l.NewFunction(vm.wrap(fn)))
	}
}

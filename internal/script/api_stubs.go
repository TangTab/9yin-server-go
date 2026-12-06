package script

// api_stubs.go 显式桩：四域脚本（Res/lua）会调、但宿主没有对应模型的 nx_*。
// 与 __index 的静默兜底不同：这里按名字登记、留痕一次「无宿主模型」，返回
// 失败——日志里看得出是「没做」而不是「没登记」。
//
// 清单（2026-12-01 语料）：小游戏 start/stop_game、入门派 join_school、切磋
// 打断 break_qiecuo、组队长 is_team_captain、坐骑 7 个、NPC 动作 motion、配方
// 与碎片合成 3 个、随机词条 add_ranpro、客栈绑定坐标 gotopos。这些系统在宿主
// 侧都没有模型，补了模型再把对应名字挪进扩展面。

import lua "github.com/yuin/gopher-lua"

// nxUnimplemented 桩名单：名字 → 缺的宿主模型。
var nxUnimplemented = map[string]string{
	"nx_start_game":            "小游戏",
	"nx_stop_game":             "小游戏",
	"nx_join_school":           "入门派",
	"nx_break_qiecuo":          "切磋打断",
	"nx_is_team_captain":       "组队",
	"nx_go_ride":               "坐骑",
	"nx_go_ride_spurt":         "坐骑",
	"nx_is_riding":             "坐骑",
	"nx_get_down_ride":         "坐骑",
	"nx_end_ride_spurt":        "坐骑",
	"nx_del_special_mount":     "坐骑",
	"nx_dn_special_ride":       "坐骑",
	"nx_motion":                "NPC 动作",
	"nx_learn_formula":         "配方",
	"nx_add_formula_to_player": "配方",
	"nx_fragment_compose":      "碎片合成",
	"nx_add_ranpro":            "随机词条",
	"nx_gotopos":               "客栈绑定坐标",
	"nx_set_clone_pass_score":  "副本评分（一期不算分，设计书 §九）",
	"nx_set_reward_rand_count": "副本奖励随机数（A8 未裁决，设计书 §九）",
}

// registerStubs 登记显式桩（registerExt 调用）。
func (vm *VM) registerStubs() {
	for name, model := range nxUnimplemented {
		vm.l.SetGlobal(name, vm.l.NewFunction(vm.wrap(func(L *lua.LState) int {
			vm.traceOnce("stub:"+name, "script: %s 无宿主模型（%s），调用按失败处理", name, model)
			L.Push(lua.LBool(false))
			return 1
		})))
	}
}

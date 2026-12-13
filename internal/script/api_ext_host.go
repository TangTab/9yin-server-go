package script

// api_ext_host.go nx_* 扩展面里经宿主能力面落地的部分（任务 / 容器 / 场景 /
// 界面 / 杂项）。每个函数：取对象或句柄 → 断言能力面 → 调用；能力缺席按
// 失败返回并留痕一次（absent）。签名见 api_ext.go 头注释。

import (
	"strconv"
	"strings"

	lua "github.com/yuin/gopher-lua"
)

// ---- 任务 ----

// taskAPINames 任务流调用族的名字（留痕用）。
var taskAPINames = map[string]string{"accept": "nx_accept_task", "autosubmit": "nx_auto_submit_task",
	"testaccept": "nx_test_accept_task", "doing": "nx_is_doing_task", "trigger": "nx_trigger_task"}

// fnTaskCall 任务流的单参调用族（self, taskID）→ bool：accept / autosubmit /
// testaccept / doing / trigger。
func (vm *VM) fnTaskCall(op string) lua.LGFunction {
	return func(L *lua.LState) int {
		ok := false
		if h, has := vm.world.(TaskHost); has {
			if self, valid := toHandle(L, 1); valid {
				id := int(argValue(L, 2).Number())
				switch op {
				case "accept":
					ok = h.AcceptTask(self, id)
				case "autosubmit":
					ok = h.AutoSubmitTask(self, id)
				case "testaccept":
					ok = h.TestAcceptTask(self, id)
				case "doing":
					ok = h.IsDoingTask(self, id)
				default:
					ok = h.TriggerTask(self, id)
				}
			}
		} else {
			vm.absent(taskAPINames[op], "TaskHost")
		}
		L.Push(lua.LBool(ok))
		return 1
	}
}

func (vm *VM) fnCompletedTaskTimes(L *lua.LState) int {
	n := 0
	if h, has := vm.world.(TaskHost); has {
		if self, valid := toHandle(L, 1); valid {
			n = h.CompletedTaskTimes(self, int(argValue(L, 2).Number()))
		}
	} else {
		vm.absent("nx_get_completed_task_times", "TaskHost")
	}
	L.Push(lua.LNumber(n))
	return 1
}

func (vm *VM) fnRefreshTaskFlag(L *lua.LState) int {
	ok := false
	if h, has := vm.world.(TaskHost); has {
		if self, valid := toHandle(L, 1); valid {
			ok = h.RefreshTaskFlag(self)
		}
	} else {
		vm.absent("nx_refresh_task_flag", "TaskHost")
	}
	L.Push(lua.LBool(ok))
	return 1
}

// fnRecordFlag nx_test_record_flag / nx_set_record_flag(obj, recname, pos)：表当
// 标志位用——pos 是任务号。
// fnJoinSchool nx_join_school(player, 门派代码) → bool：拜入门派——官服
// lua/task/task_baishi.lua 的 Task_After_Complete 调它。
func (vm *VM) fnJoinSchool(L *lua.LState) int {
	ok := false
	if h, has := vm.world.(TaskHost); has {
		if self, valid := toHandle(L, 1); valid {
			ok = h.JoinSchool(self, strings.TrimSpace(argValue(L, 2).Text))
		}
	} else {
		vm.absent("nx_join_school", "TaskHost")
	}
	L.Push(lua.LBool(ok))
	return 1
}

func (vm *VM) fnRecordFlag(op string) lua.LGFunction {
	return func(L *lua.LState) int {
		ok := false
		if h, has := vm.world.(TaskHost); has {
			if self, valid := toHandle(L, 1); valid {
				record, id := L.CheckString(2), int(argValue(L, 3).Number())
				if op == "test" {
					ok = h.TestRecordFlag(self, record, id)
				} else {
					ok = h.SetRecordFlag(self, record, id)
				}
			}
		} else {
			vm.absent("nx_"+op+"_record_flag", "TaskHost")
		}
		L.Push(lua.LBool(ok))
		return 1
	}
}

// ---- 容器 ----

func (vm *VM) itemContainer(L *lua.LState, idx int, want string) ItemContainer {
	obj := vm.object(L, idx)
	if obj == nil {
		return nil
	}
	if box, ok := obj.(ItemContainer); ok {
		return box
	}
	vm.absent(want, "ItemContainer")
	return nil
}

// fnGetItem nx_get_item(container, pos) → 物品句柄（1 基格位）。
func (vm *VM) fnGetItem(L *lua.LState) int {
	if box := vm.itemContainer(L, 1, "nx_get_item"); box != nil {
		if h, ok := box.GetItem(int(argValue(L, 2).Number())); ok {
			L.Push(toLua(L, Ref(h)))
			return 1
		}
	}
	L.Push(lua.LNil)
	return 1
}

func (vm *VM) fnGetFreePos(L *lua.LState) int {
	pos := 0
	if box := vm.itemContainer(L, 1, "nx_get_free_pos"); box != nil {
		pos = box.FreePos()
	}
	L.Push(lua.LNumber(pos))
	return 1
}

func (vm *VM) fnFindItemPos(L *lua.LState) int {
	pos := 0
	if box := vm.itemContainer(L, 1, "nx_find_item_pos"); box != nil {
		pos = box.FindItemPos(L.CheckString(2))
	}
	L.Push(lua.LNumber(pos))
	return 1
}

// fnContainerPlace nx_container_placeitem(container, item) → bool。
func (vm *VM) fnContainerPlace(L *lua.LState) int {
	ok := false
	if box := vm.itemContainer(L, 1, "nx_container_placeitem"); box != nil {
		if item, valid := toHandle(L, 2); valid {
			ok = box.Place(item)
		}
	}
	L.Push(lua.LBool(ok))
	return 1
}

// fnPlaceItem nx_place(item, container) → bool（参数序与 placeitem 相反）。
func (vm *VM) fnPlaceItem(L *lua.LState) int {
	ok := false
	if box := vm.itemContainer(L, 2, "nx_place"); box != nil {
		if item, valid := toHandle(L, 1); valid {
			ok = box.Place(item)
		}
	}
	L.Push(lua.LBool(ok))
	return 1
}

func (vm *VM) fnContainerItemCount(L *lua.LState) int {
	n := 0
	if box := vm.itemContainer(L, 1, "nx_container_get_itemcount"); box != nil {
		n = box.ItemCount(L.CheckString(2))
	}
	L.Push(lua.LNumber(n))
	return 1
}

func (vm *VM) fnContainerFindItem(L *lua.LState) int {
	if box := vm.itemContainer(L, 1, "nx_container_find_item"); box != nil {
		if h, ok := box.FindItem(L.CheckString(2)); ok {
			L.Push(toLua(L, Ref(h)))
			return 1
		}
	}
	L.Push(lua.LNil)
	return 1
}

func (vm *VM) fnContainerCanPlace(L *lua.LState) int {
	ok := false
	if box := vm.itemContainer(L, 1, "nx_container_can_placeitem"); box != nil {
		if item, valid := toHandle(L, 2); valid {
			ok = box.CanPlace(item)
		}
	}
	L.Push(lua.LBool(ok))
	return 1
}

// fnContainerTestPlace nx_container_testplace_items(container, spec…) → 1/0：
// 每个 spec 是「id amount maxamt bind」或用 | / ; 连起来的多件（gift.lua 的
// 写法），全部放得下才 1。逐件按当前背包查（后面的件看不到前面的件将占的位）。
func (vm *VM) fnContainerTestPlace(L *lua.LState) int {
	box := vm.itemContainer(L, 1, "nx_container_testplace_items")
	if box == nil {
		L.Push(lua.LNumber(0))
		return 1
	}
	for i := 2; i <= L.GetTop(); i++ {
		for _, part := range strings.FieldsFunc(L.CheckString(i), func(r rune) bool { return r == '|' || r == ';' }) {
			fields := strings.Fields(part)
			if len(fields) < 2 {
				continue
			}
			num, err := strconv.Atoi(fields[1])
			if err != nil || num <= 0 {
				num = 1
			}
			if !box.CanPlaceUnits(fields[0], num) {
				L.Push(lua.LNumber(0))
				return 1
			}
		}
	}
	L.Push(lua.LNumber(1))
	return 1
}

// grantSpecs nx_container_cangive_items / nx_container_give_items 的规格实参：
// 每个实参一个「id amount」串（或用 | / ; 连起来的多件，同 testplace），同号合并。
func grantSpecs(L *lua.LState) []ItemGrant {
	var out []ItemGrant
	at := map[string]int{}
	for i := 2; i <= L.GetTop(); i++ {
		for _, part := range strings.FieldsFunc(L.CheckString(i), func(r rune) bool { return r == '|' || r == ';' }) {
			fields := strings.Fields(part)
			if len(fields) < 2 {
				continue
			}
			num, err := strconv.Atoi(fields[1])
			if err != nil || num <= 0 {
				num = 1
			}
			if pos, ok := at[fields[0]]; ok {
				out[pos].Amount += num
				continue
			}
			at[fields[0]] = len(out)
			out = append(out, ItemGrant{ConfigID: fields[0], Amount: num})
		}
	}
	return out
}

// itemGiver 第 1 位的容器有整单发放面才给；没有（非工具箱）留痕一次。
func (vm *VM) itemGiver(L *lua.LState, want string) ItemGiver {
	if obj := vm.object(L, 1); obj != nil {
		if giver, ok := obj.(ItemGiver); ok {
			return giver
		}
		vm.absent(want, "ItemGiver")
	}
	return nil
}

func pushFlag(L *lua.LState, ok bool) {
	n := 0
	if ok {
		n = 1
	}
	L.Push(lua.LNumber(n))
}

// fnContainerCanGive nx_container_cangive_items(container, spec…) → 1/0：整单容量
// 预检（放不下整单 0）。没有规格按 0。
func (vm *VM) fnContainerCanGive(L *lua.LState) int {
	ok := false
	if giver := vm.itemGiver(L, "nx_container_cangive_items"); giver != nil {
		if grants := grantSpecs(L); len(grants) > 0 {
			ok = giver.CanGiveItems(grants)
		}
	}
	pushFlag(L, ok)
	return 1
}

// fnContainerGive nx_container_give_items(container, spec…) → 1/0：整单发放。
func (vm *VM) fnContainerGive(L *lua.LState) int {
	ok := false
	if giver := vm.itemGiver(L, "nx_container_give_items"); giver != nil {
		if grants := grantSpecs(L); len(grants) > 0 {
			ok = giver.GiveItems(grants)
		}
	}
	pushFlag(L, ok)
	return 1
}

func (vm *VM) fnGetCapacity(L *lua.LState) int {
	n := -1
	if box := vm.itemContainer(L, 1, "nx_get_capacity"); box != nil {
		n = box.Capacity()
	}
	L.Push(lua.LNumber(n))
	return 1
}

// fnGetIndex nx_get_index(item) → 在容器里的格位（不在 0）。
func (vm *VM) fnGetIndex(L *lua.LState) int {
	idx := 0
	if obj := vm.object(L, 1); obj != nil {
		if p, ok := obj.(Parented); ok {
			idx = p.Index()
		}
	}
	L.Push(lua.LNumber(idx))
	return 1
}

// fnParent nx_parent(item) → 所在容器句柄。
func (vm *VM) fnParent(L *lua.LState) int {
	if obj := vm.object(L, 1); obj != nil {
		if p, ok := obj.(Parented); ok {
			if h, ok := p.Parent(); ok {
				L.Push(toLua(L, Ref(h)))
				return 1
			}
		}
	}
	L.Push(lua.LNil)
	return 1
}

// fnGetAvalContainer nx_get_avalcontainer(self, VIEWPORT_x) → 容器句柄。
func (vm *VM) fnGetAvalContainer(L *lua.LState) int {
	if obj := vm.object(L, 1); obj != nil {
		if ext, ok := obj.(ContainerExt); ok {
			if h, ok := ext.AvalContainer(int(argValue(L, 2).Number())); ok {
				L.Push(toLua(L, Ref(h)))
				return 1
			}
		} else {
			vm.absent("nx_get_avalcontainer", "ContainerExt")
		}
	}
	L.Push(lua.LNil)
	return 1
}

// ---- 场景 ----

func (vm *VM) sceneActions(want string) SceneActions {
	if actions, ok := vm.world.(SceneActions); ok {
		return actions
	}
	vm.absent(want, "SceneActions")
	return nil
}

func (vm *VM) fnSwitchLocate(L *lua.LState) int {
	ok := false
	if actions := vm.sceneActions("nx_switch_locate"); actions != nil {
		if self, valid := toHandle(L, 1); valid {
			ok = actions.SwitchLocate(self, int(argValue(L, 2).Number()), argValue(L, 3).Number(),
				argValue(L, 4).Number(), argValue(L, 5).Number(), argValue(L, 6).Number())
		}
	}
	L.Push(lua.LBool(ok))
	return 1
}

func (vm *VM) fnSwitchSubscene(L *lua.LState) int {
	ok := false
	if actions := vm.sceneActions("nx_switch_to_subscene"); actions != nil {
		if self, valid := toHandle(L, 1); valid {
			ok = actions.SwitchToSubscene(self, int(argValue(L, 2).Number()))
		}
	}
	L.Push(lua.LBool(ok))
	return 1
}

func (vm *VM) fnSwitchBorn(L *lua.LState) int {
	ok := false
	if actions := vm.sceneActions("nx_switch_born"); actions != nil {
		if self, valid := toHandle(L, 1); valid {
			ok = actions.SwitchBorn(self, int(argValue(L, 2).Number()))
		}
	}
	L.Push(lua.LBool(ok))
	return 1
}

func (vm *VM) fnGoHome(L *lua.LState) int {
	ok := false
	if actions := vm.sceneActions("nx_go_home"); actions != nil {
		if self, valid := toHandle(L, 1); valid {
			ok = actions.GoHome(self)
		}
	}
	L.Push(lua.LBool(ok))
	return 1
}

func (vm *VM) fnMoveTo(L *lua.LState) int {
	ok := false
	self, valid := toHandle(L, 1)
	x, y, z, orient := argValue(L, 2).Number(), argValue(L, 3).Number(), argValue(L, 4).Number(), argValue(L, 5).Number()
	if valid && self.Kind == KindNPC {
		// NPC 对象：跑到本场景的某点（对打面的脚本动作；服务端挪玩家位置的帧方言仍无样本）。
		if host := vm.npcDuelHost("nx_moveto"); host != nil {
			ok = host.NpcMoveTo(self, x, y, z, orient)
		}
		L.Push(lua.LBool(ok))
		return 1
	}
	if actions := vm.sceneActions("nx_moveto"); actions != nil {
		if valid {
			ok = actions.MoveTo(self, x, y, z, orient)
		}
	}
	L.Push(lua.LBool(ok))
	return 1
}

// fnCreateObj nx_create_obj(config, capacity, x, y, z, orient) → 对象句柄。
func (vm *VM) fnCreateObj(L *lua.LState) int {
	if actions := vm.sceneActions("nx_create_obj"); actions != nil {
		if h, ok := actions.CreateObj(L.CheckString(1), int(argValue(L, 2).Number()), argValue(L, 3).Number(),
			argValue(L, 4).Number(), argValue(L, 5).Number(), argValue(L, 6).Number()); ok {
			L.Push(toLua(L, Ref(h)))
			return 1
		}
	}
	L.Push(lua.LNil)
	return 1
}

func (vm *VM) fnGetSceneID(L *lua.LState) int {
	id := 0
	if actions := vm.sceneActions("nx_get_scene_id"); actions != nil {
		id = actions.SceneID()
	}
	L.Push(lua.LNumber(id))
	return 1
}

func (vm *VM) fnFindSceneID(L *lua.LState) int {
	id := -1
	if actions := vm.sceneActions("nx_find_scene_id"); actions != nil {
		id = actions.FindSceneID(L.CheckString(1))
	}
	L.Push(lua.LNumber(id))
	return 1
}

func (vm *VM) fnSceneConfig(L *lua.LState) int {
	config := ""
	if actions := vm.sceneActions("nx_get_scene_config"); actions != nil {
		config = actions.SceneConfig(int(argValue(L, 1).Number()))
	}
	L.Push(lua.LString(config))
	return 1
}

func (vm *VM) fnSceneExists(L *lua.LState) int {
	exists := false
	if actions := vm.sceneActions("nx_scene_exists"); actions != nil {
		exists = actions.SceneConfig(int(argValue(L, 1).Number())) != ""
	}
	L.Push(lua.LBool(exists))
	return 1
}

// idTable 对象号表（脚本用 nx_object(list[i]) 取句柄）。
func idTable(L *lua.LState, ids []uint64) *lua.LTable {
	table := L.NewTable()
	for i, id := range ids {
		table.RawSetInt(i+1, lua.LNumber(id))
	}
	return table
}

func (vm *VM) fnGroupChildList(L *lua.LState) int {
	var ids []uint64
	if actions := vm.sceneActions("nx_group_child_list"); actions != nil {
		ids = actions.GroupChildList(L.CheckString(1), int(argValue(L, 2).Number()))
	}
	L.Push(idTable(L, ids))
	return 1
}

func (vm *VM) fnPointList(L *lua.LState) int {
	// nx_get_point_list(center, x, z, range, TYPE_*, max, binvisible)
	var ids []uint64
	if actions := vm.sceneActions("nx_get_point_list"); actions != nil {
		if center, valid := toHandle(L, 1); valid {
			ids = actions.PointList(center, argValue(L, 2).Number(), argValue(L, 3).Number(), argValue(L, 4).Number(),
				int(argValue(L, 5).Number()), int(argValue(L, 6).Number()), int(argValue(L, 7).Number()))
		}
	}
	L.Push(idTable(L, ids))
	return 1
}

func (vm *VM) fnHideNpcToSelf(L *lua.LState) int {
	ok := false
	if actions := vm.sceneActions("nx_hide_npc_to_self"); actions != nil {
		self, validSelf := toHandle(L, 1)
		npc, validNpc := toHandle(L, 2)
		if validSelf && validNpc {
			ok = actions.HideNpcToSelf(self, npc)
		}
	}
	L.Push(lua.LBool(ok))
	return 1
}

func (vm *VM) scenePlayerNames(L *lua.LState) []string {
	if actions := vm.sceneActions("nx_get_scene_players"); actions != nil {
		return actions.ScenePlayerNames(int(argValue(L, 1).Number()))
	}
	return nil
}

// fnScenePlayers nx_get_scene_players(scene_id) → 玩家名表（0＝全部场景）。
func (vm *VM) fnScenePlayers(L *lua.LState) int {
	table := L.NewTable()
	for i, name := range vm.scenePlayerNames(L) {
		table.RawSetInt(i+1, lua.LString(name))
	}
	L.Push(table)
	return 1
}

func (vm *VM) fnScenePlayerCount(L *lua.LState) int {
	L.Push(lua.LNumber(len(vm.scenePlayerNames(L))))
	return 1
}

func (vm *VM) fnFindPlayer(L *lua.LState) int {
	if actions := vm.sceneActions("nx_find_player"); actions != nil {
		if h, ok := actions.FindPlayer(L.CheckString(1)); ok {
			L.Push(toLua(L, Ref(h)))
			return 1
		}
	}
	L.Push(lua.LNil)
	return 1
}

// fnCommandToScene nx_command_toscene(scene_id, cmdid, ...)：向整个场景发命令。
func (vm *VM) fnCommandToScene(L *lua.LState) int {
	vm.absent("nx_command_toscene", "SceneActions")
	L.Push(lua.LNumber(0))
	return 1
}

// ---- 界面 ----

func (vm *VM) clientUI(want string) ClientUI {
	if ui, ok := vm.world.(ClientUI); ok {
		return ui
	}
	vm.absent(want, "ClientUI")
	return nil
}

func (vm *VM) uiSelfTarget(want string, pick func(ClientUI, Handle, Handle) bool) lua.LGFunction {
	// (self[, target])：target 缺省为空句柄。
	return func(L *lua.LState) int {
		ok := false
		if ui := vm.clientUI(want); ui != nil {
			if self, valid := toHandle(L, 1); valid {
				target, _ := toHandle(L, 2)
				ok = pick(ui, self, target)
			}
		}
		L.Push(lua.LBool(ok))
		return 1
	}
}

func (vm *VM) fnBeginMenu(L *lua.LState) int {
	return vm.uiSelfTarget("nx_begin_menu", ClientUI.BeginMenu)(L)
}

func (vm *VM) fnEndMenu(L *lua.LState) int {
	return vm.uiSelfTarget("nx_end_menu", ClientUI.EndMenu)(L)
}

func (vm *VM) uiSelfString(want string, pick func(ClientUI, Handle, string) bool) lua.LGFunction {
	return func(L *lua.LState) int {
		ok := false
		if ui := vm.clientUI(want); ui != nil {
			if self, valid := toHandle(L, 1); valid {
				ok = pick(ui, self, L.CheckString(2))
			}
		}
		L.Push(lua.LBool(ok))
		return 1
	}
}

func (vm *VM) fnAddMenuTitle(L *lua.LState) int {
	return vm.uiSelfString("nx_add_title", ClientUI.AddMenuTitle)(L)
}

// fnAddMenuItem nx_add_menu(opplayer, funcid, stringid)。
func (vm *VM) fnAddMenuItem(L *lua.LState) int {
	ok := false
	if ui := vm.clientUI("nx_add_menu"); ui != nil {
		if self, valid := toHandle(L, 1); valid {
			ok = ui.AddMenuItem(self, int(argValue(L, 2).Number()), L.CheckString(3))
		}
	}
	L.Push(lua.LBool(ok))
	return 1
}

// fnCloseMenu nx_close_menu(opplayer)。
func (vm *VM) fnCloseMenu(L *lua.LState) int {
	return vm.uiSelfTarget("nx_close_menu", func(ui ClientUI, self, _ Handle) bool { return ui.CloseMenu(self) })(L)
}

func (vm *VM) viewportCall(want string, pick func(ClientUI, Handle, int) bool) lua.LGFunction {
	return func(L *lua.LState) int {
		ok := false
		if ui := vm.clientUI(want); ui != nil {
			if self, valid := toHandle(L, 1); valid {
				ok = pick(ui, self, int(argValue(L, 2).Number()))
			}
		}
		L.Push(lua.LBool(ok))
		return 1
	}
}

// fnRemoveViewport nx_remove_viewport(opplayer, viewid)。
func (vm *VM) fnRemoveViewport(L *lua.LState) int {
	return vm.viewportCall("nx_remove_viewport", ClientUI.RemoveViewport)(L)
}

// fnFindViewport nx_find_viewport(opplayer, viewid) → 是否已打开。
func (vm *VM) fnFindViewport(L *lua.LState) int {
	return vm.viewportCall("nx_find_viewport", ClientUI.FindViewport)(L)
}

// fnAddViewport nx_add_viewport(opplayer, viewid, container)：打开一个容器视图。
func (vm *VM) fnAddViewport(L *lua.LState) int {
	ok := false
	if ui := vm.clientUI("nx_add_viewport"); ui != nil {
		self, validSelf := toHandle(L, 1)
		box, validBox := toHandle(L, 3)
		if validSelf && validBox {
			ok = ui.AddViewport(self, int(argValue(L, 2).Number()), box)
		}
	}
	L.Push(lua.LBool(ok))
	return 1
}

// fnBeginMovie nx_beigin_movie(self, npc, movieID)。
func (vm *VM) fnBeginMovie(L *lua.LState) int {
	ok := false
	if ui := vm.clientUI("nx_beigin_movie"); ui != nil {
		if self, valid := toHandle(L, 1); valid {
			npc, _ := toHandle(L, 2)
			ok = ui.BeginMovie(self, npc, int(argValue(L, 3).Number()))
		}
	}
	L.Push(lua.LBool(ok))
	return 1
}

func (vm *VM) effectCall(want string, pick func(ClientUI, Handle, string) bool) lua.LGFunction {
	return func(L *lua.LState) int {
		ok := false
		if ui := vm.clientUI(want); ui != nil {
			if self, valid := toHandle(L, 1); valid {
				ok = pick(ui, self, L.CheckString(2))
			}
		}
		L.Push(lua.LBool(ok))
		return 1
	}
}

// fnCustomEffect nx_custom_effect(self, "effectname")：挂一个客户端特效。
func (vm *VM) fnCustomEffect(L *lua.LState) int {
	return vm.effectCall("nx_custom_effect", ClientUI.CustomEffect)(L)
}

// fnDestroyEffect nx_custom_destory_effect(self, "effectname")：撤掉客户端特效
// （官方拼写就是 destory）。
func (vm *VM) fnDestroyEffect(L *lua.LState) int {
	return vm.effectCall("nx_custom_destory_effect", ClientUI.DestroyEffect)(L)
}

// ---- 杂项 ----

func (vm *VM) fnIsOwnedOrigin(L *lua.LState) int {
	ok := false
	if h, has := vm.world.(MiscHost); has {
		if self, valid := toHandle(L, 1); valid {
			ok = h.IsOwnedOrigin(self, int(argValue(L, 2).Number()))
		}
	} else {
		vm.absent("nx_is_owned_origin", "MiscHost")
	}
	L.Push(lua.LBool(ok))
	return 1
}

// fnCommand nx_command(obj, target, cmdid, ...) → 处理器数（命令通道）。
func (vm *VM) fnCommand(L *lua.LState) int {
	n := 0
	if h, has := vm.world.(MiscHost); has {
		self, validSelf := toHandle(L, 1)
		target, validTarget := toHandle(L, 2)
		if validSelf && validTarget {
			n = h.Command(self, target, int(argValue(L, 3).Number()), argValues(L, 4)...)
		}
	} else {
		vm.absent("nx_command", "MiscHost")
	}
	L.Push(lua.LNumber(n))
	return 1
}

// fnItemStaticQuery nx_item_static_query(item, "Item_xxx") → 值。
func (vm *VM) fnItemStaticQuery(L *lua.LState) int {
	v := Value{Kind: KindInt}
	if h, has := vm.world.(MiscHost); has {
		if item, valid := toHandle(L, 1); valid {
			if got, found := h.ItemStatic(item, L.CheckString(2)); found {
				v = got
			}
		}
	} else {
		vm.absent("nx_item_static_query", "MiscHost")
	}
	L.Push(toLua(L, v))
	return 1
}

// fnConfigProperty nx_get_config_property(configid, prop) → 值（物品未创建时查）。
func (vm *VM) fnConfigProperty(L *lua.LState) int {
	v := Value{Kind: KindInt}
	if h, has := vm.world.(MiscHost); has {
		if got, found := h.ConfigProperty(L.CheckString(1), L.CheckString(2)); found {
			v = got
		}
	} else {
		vm.absent("nx_get_config_property", "MiscHost")
	}
	L.Push(toLua(L, v))
	return 1
}

func (vm *VM) fnItemCanUse(L *lua.LState) int {
	ok := false
	if h, has := vm.world.(MiscHost); has {
		item, validItem := toHandle(L, 1)
		target, _ := toHandle(L, 2)
		if validItem {
			ok = h.ItemCanUse(item, target)
		}
	} else {
		vm.absent("nx_canuse", "MiscHost")
	}
	L.Push(lua.LBool(ok))
	return 1
}

func (vm *VM) fnItemDecPKValue(L *lua.LState) int {
	ok := false
	if h, has := vm.world.(MiscHost); has {
		if self, valid := toHandle(L, 1); valid {
			ok = h.ItemDecPKValue(self)
		}
	} else {
		vm.absent("nx_item_decpkvalue", "MiscHost")
	}
	L.Push(lua.LBool(ok))
	return 1
}

// ---- 怪物掉落（LootHost） ----

func (vm *VM) lootHost(want string) LootHost {
	if h, ok := vm.world.(LootHost); ok {
		return h
	}
	vm.absent(want, "LootHost")
	return nil
}

// fnLootRollTable nx_loot_roll_table(drop_id) → { {id=..., amount=...}, ... } | nil。
// 宿主 ok=true 即「该掉落包有真实配置」：即便本次概率全未中（空产出）也回空表，
// 让脚本能区分「表在但没掉」与「无表」（nil）——后者才走随机兜底。
func (vm *VM) fnLootRollTable(L *lua.LState) int {
	if h := vm.lootHost("nx_loot_roll_table"); h != nil {
		dropID := strings.TrimSpace(argValue(L, 1).Text)
		if dropID != "" {
			if rows, ok := h.LootRollTable(dropID); ok {
				tbl := L.NewTable()
				for i, entry := range rows {
					row := L.NewTable()
					row.RawSetString("id", lua.LString(entry.ConfigID))
					row.RawSetString("amount", lua.LNumber(entry.Amount))
					tbl.RawSetInt(i+1, row)
				}
				L.Push(tbl)
				return 1
			}
		}
	}
	L.Push(lua.LNil)
	return 1
}

// fnLootPickEquip nx_loot_pick_equip(grade, color) → string | nil。
func (vm *VM) fnLootPickEquip(L *lua.LState) int {
	if h := vm.lootHost("nx_loot_pick_equip"); h != nil {
		grade := int(argValue(L, 1).Number())
		color := int(argValue(L, 2).Number())
		if id, ok := h.LootPickEquip(grade, color); ok && id != "" {
			L.Push(lua.LString(id))
			return 1
		}
	}
	L.Push(lua.LNil)
	return 1
}

// fnLootPickMedicine nx_loot_pick_medicine(kind, tier) → string | nil。
func (vm *VM) fnLootPickMedicine(L *lua.LState) int {
	if h := vm.lootHost("nx_loot_pick_medicine"); h != nil {
		kind := strings.TrimSpace(argValue(L, 1).Text)
		tier := int(argValue(L, 2).Number())
		if id, ok := h.LootPickMedicine(kind, tier); ok && id != "" {
			L.Push(lua.LString(id))
			return 1
		}
	}
	L.Push(lua.LNil)
	return 1
}

// fnLootItemValid nx_loot_item_valid(config_id) → bool。
func (vm *VM) fnLootItemValid(L *lua.LState) int {
	ok := false
	if h := vm.lootHost("nx_loot_item_valid"); h != nil {
		if id := strings.TrimSpace(argValue(L, 1).Text); id != "" {
			ok = h.LootItemValid(id)
		}
	}
	L.Push(lua.LBool(ok))
	return 1
}

// fnLootGetParam nx_loot_get_param(key) → value | nil。
func (vm *VM) fnLootGetParam(L *lua.LState) int {
	if h := vm.lootHost("nx_loot_get_param"); h != nil {
		if key := strings.TrimSpace(argValue(L, 1).Text); key != "" {
			if val, ok := h.LootGetParam(key); ok {
				L.Push(toLua(L, val))
				return 1
			}
		}
	}
	L.Push(lua.LNil)
	return 1
}

// fnLootAddItem nx_loot_add_item(dropbox, config_id, amount) → bool。
func (vm *VM) fnLootAddItem(L *lua.LState) int {
	ok := false
	if h := vm.lootHost("nx_loot_add_item"); h != nil {
		if box, valid := toHandle(L, 1); valid {
			id := strings.TrimSpace(argValue(L, 2).Text)
			amount := int(argValue(L, 3).Number())
			if id != "" && amount > 0 {
				ok = h.LootAddItem(box, id, amount)
			}
		}
	}
	L.Push(lua.LBool(ok))
	return 1
}

// fnLootSetOwner nx_loot_set_owner(dropbox, members_tbl [, alloc_mode, team_id]) → bool。
func (vm *VM) fnLootSetOwner(L *lua.LState) int {
	ok := false
	if h := vm.lootHost("nx_loot_set_owner"); h != nil {
		if box, valid := toHandle(L, 1); valid {
			var members []string
			switch v := L.Get(2).(type) {
			case *lua.LTable:
				for i := 1; i <= v.Len(); i++ {
					if s, isStr := v.RawGetInt(i).(lua.LString); isStr {
						if name := strings.TrimSpace(string(s)); name != "" {
							members = append(members, name)
						}
					}
				}
			case lua.LString:
				if name := strings.TrimSpace(string(v)); name != "" {
					members = append(members, name)
				}
			}
			allocMode := int(argValue(L, 3).Number())
			teamID := uint64(0)
			if tid := argValue(L, 4).IntValue(); tid > 0 {
				teamID = uint64(tid)
			}
			ok = h.LootSetOwner(box, members, allocMode, teamID)
		}
	}
	L.Push(lua.LBool(ok))
	return 1
}

// fnLootHasScript nx_loot_has_script(key) → bool。
func (vm *VM) fnLootHasScript(L *lua.LState) int {
	ok := false
	if h := vm.lootHost("nx_loot_has_script"); h != nil {
		if key := strings.TrimSpace(argValue(L, 1).Text); key != "" {
			ok = h.LootHasScript(key)
		}
	}
	L.Push(lua.LBool(ok))
	return 1
}

// ---- 副本玩法（CloneHost；签名本仓口径，官服原件签名未核） ----

func (vm *VM) cloneHost(want string) CloneHost {
	if h, ok := vm.world.(CloneHost); ok {
		return h
	}
	vm.absent(want, "CloneHost")
	return nil
}

// fnCloneScene nx_clone_scene(self, config, level) → bool：走客户端同一进本
// 执行器（门槛 / 日次数 / 检查点续打全套）。
func (vm *VM) fnCloneScene(L *lua.LState) int {
	ok := false
	if h := vm.cloneHost("nx_clone_scene"); h != nil {
		if self, valid := toHandle(L, 1); valid {
			ok = h.CloneScene(self, strings.TrimSpace(argValue(L, 2).Text), int(argValue(L, 3).Number()))
		}
	}
	L.Push(lua.LBool(ok))
	return 1
}

// fnCloneClose nx_close_clone(self) → bool：离开回锚点。
func (vm *VM) fnCloneClose(L *lua.LState) int {
	ok := false
	if h := vm.cloneHost("nx_close_clone"); h != nil {
		if self, valid := toHandle(L, 1); valid {
			ok = h.CloneClose(self)
		}
	}
	L.Push(lua.LBool(ok))
	return 1
}

// fnClonePass nx_clone_pass(self) → bool：强制通关收尾（不受接管抑制）。
func (vm *VM) fnClonePass(L *lua.LState) int {
	ok := false
	if h := vm.cloneHost("nx_clone_pass"); h != nil {
		if self, valid := toHandle(L, 1); valid {
			ok = h.ClonePass(self)
		}
	}
	L.Push(lua.LBool(ok))
	return 1
}

// fnCloneMaxNum nx_get_clone_maxnum(config, level) → int。
func (vm *VM) fnCloneMaxNum(L *lua.LState) int {
	n := 0
	if h := vm.cloneHost("nx_get_clone_maxnum"); h != nil {
		n = h.CloneMaxNum(strings.TrimSpace(argValue(L, 1).Text), int(argValue(L, 2).Number()))
	}
	L.Push(lua.LNumber(n))
	return 1
}

// fnCloneMaxPlayers nx_get_clone_maxplayers(config, level) → int。
func (vm *VM) fnCloneMaxPlayers(L *lua.LState) int {
	n := 1
	if h := vm.cloneHost("nx_get_clone_maxplayers"); h != nil {
		n = h.CloneMaxPlayers(strings.TrimSpace(argValue(L, 1).Text), int(argValue(L, 2).Number()))
	}
	L.Push(lua.LNumber(n))
	return 1
}

// fnCloneProtoSceneID nx_get_proto_scene_id(config) → int（-1＝未收录）。
func (vm *VM) fnCloneProtoSceneID(L *lua.LState) int {
	id := -1
	if h := vm.cloneHost("nx_get_proto_scene_id"); h != nil {
		id = h.CloneProtoSceneID(strings.TrimSpace(argValue(L, 1).Text))
	}
	L.Push(lua.LNumber(id))
	return 1
}

// fnCloneSetEnterCount nx_set_clone_enter_count(self, n) → bool。
func (vm *VM) fnCloneSetEnterCount(L *lua.LState) int {
	ok := false
	if h := vm.cloneHost("nx_set_clone_enter_count"); h != nil {
		if self, valid := toHandle(L, 1); valid {
			ok = h.CloneSetEnterCount(self, int(argValue(L, 2).Number()))
		}
	}
	L.Push(lua.LBool(ok))
	return 1
}

// fnCloneClearTimes nx_clear_clone_times(self) → bool。
func (vm *VM) fnCloneClearTimes(L *lua.LState) int {
	ok := false
	if h := vm.cloneHost("nx_clear_clone_times"); h != nil {
		if self, valid := toHandle(L, 1); valid {
			ok = h.CloneClearTimes(self)
		}
	}
	L.Push(lua.LBool(ok))
	return 1
}

// fnCloneReloadConfig nx_reload_clone_config()。
func (vm *VM) fnCloneReloadConfig(L *lua.LState) int {
	if h := vm.cloneHost("nx_reload_clone_config"); h != nil {
		h.CloneReloadConfig()
	}
	L.Push(lua.LBool(true))
	return 1
}

// fnCloneStageTimer nx_clone_stage_timer(self, section, titleKey, seconds) → bool：
// 362 行 1 阶段计时（加行＋m250）。
func (vm *VM) fnCloneStageTimer(L *lua.LState) int {
	ok := false
	if h := vm.cloneHost("nx_clone_stage_timer"); h != nil {
		if self, valid := toHandle(L, 1); valid {
			ok = h.CloneStageTimer(self, strings.TrimSpace(argValue(L, 2).Text),
				strings.TrimSpace(argValue(L, 3).Text), int(argValue(L, 4).Number()))
		}
	}
	L.Push(lua.LBool(ok))
	return 1
}

// fnCloneStageTimerClose nx_clone_stage_timer_close(self) → bool：撤阶段计时行。
func (vm *VM) fnCloneStageTimerClose(L *lua.LState) int {
	ok := false
	if h := vm.cloneHost("nx_clone_stage_timer_close"); h != nil {
		if self, valid := toHandle(L, 1); valid {
			ok = h.CloneStageTimerClose(self)
		}
	}
	L.Push(lua.LBool(ok))
	return 1
}

// fnCloneCountAdd nx_clone_count_add(self, key, titleKey, cur, max) → bool：
// 363 计数行（加行＋m252）。
func (vm *VM) fnCloneCountAdd(L *lua.LState) int {
	ok := false
	if h := vm.cloneHost("nx_clone_count_add"); h != nil {
		if self, valid := toHandle(L, 1); valid {
			ok = h.CloneCountAdd(self, strings.TrimSpace(argValue(L, 2).Text),
				strings.TrimSpace(argValue(L, 3).Text),
				int(argValue(L, 4).Number()), int(argValue(L, 5).Number()))
		}
	}
	L.Push(lua.LBool(ok))
	return 1
}

// fnCloneCountInc nx_clone_count_inc(self, key[, delta=1]) → int（-1＝无行）。
func (vm *VM) fnCloneCountInc(L *lua.LState) int {
	n := -1
	if h := vm.cloneHost("nx_clone_count_inc"); h != nil {
		if self, valid := toHandle(L, 1); valid {
			delta := 1
			if L.GetTop() >= 3 {
				delta = int(argValue(L, 3).Number())
			}
			if delta == 0 {
				delta = 1
			}
			n = h.CloneCountInc(self, strings.TrimSpace(argValue(L, 2).Text), delta)
		}
	}
	L.Push(lua.LNumber(n))
	return 1
}

// fnCloneCountRemove nx_clone_count_remove(self, key) → bool：删计数行。
func (vm *VM) fnCloneCountRemove(L *lua.LState) int {
	ok := false
	if h := vm.cloneHost("nx_clone_count_remove"); h != nil {
		if self, valid := toHandle(L, 1); valid {
			ok = h.CloneCountRemove(self, strings.TrimSpace(argValue(L, 2).Text))
		}
	}
	L.Push(lua.LBool(ok))
	return 1
}

// fnClonePrepShowShift nx_clone_prepshow_open(self) → bool：开闸＝365 删首行。
func (vm *VM) fnClonePrepShowShift(L *lua.LState) int {
	ok := false
	if h := vm.cloneHost("nx_clone_prepshow_open"); h != nil {
		if self, valid := toHandle(L, 1); valid {
			ok = h.ClonePrepShowShift(self)
		}
	}
	L.Push(lua.LBool(ok))
	return 1
}

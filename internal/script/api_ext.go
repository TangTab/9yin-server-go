package script

// api_ext.go nx_* 扩展面：任务 / 物品 / buff / 技能四域脚本（Res/lua 同构）
// 用到、战斗子集（api.go）之外的宿主函数。能力面一律是可选接口（World 或
// Object 上的类型断言）：宿主没实现的面 → 「能力缺席」留痕一次、按失败返回
// （脚本不中断）；宿主没有对应模型的 API 登记为显式桩（api_stubs.go）。
//
// 签名以 Res/lua/*.txt 接口参考为准（可以直接使用的LUA接口.txt / SKILL常用
// 函数.txt / BUFF常用函数.txt），并以四域语料的实际调用形核对。
//
// 纯脚本侧（不经宿主）的函数也在这里：串拆分 / 时间 / 毫秒计时 / 位置串解包
// / 属性类型与位标志 / 回显。

import (
	"strconv"
	"strings"
	"time"

	lua "github.com/yuin/gopher-lua"
)

// ---- 对象侧能力面 ----

// RecordTable 可读写记录表（Recorder 的扩展）。RecordCols / RowValues 取不到
// 时返回 false / -1（宿主的镜像表没列定义）。
type RecordTable interface {
	Recorder
	// HasRecord 记录表存在（nx_find_record）。
	HasRecord(record string) bool
	// FindRecordValue 在 col 列上找值等于 v 的行号（-1＝无）。
	FindRecordValue(record string, col int, v Value) int
	// SetRecordValue 写一格。
	SetRecordValue(record string, row, col int, v Value) bool
	// RemoveRecordRow 删一行（其后行前移）。
	RemoveRecordRow(record string, row int) bool
	// ClearRecord 清空。
	ClearRecord(record string) bool
	// RowValues 一行的全部格（nx_query_record_row_values）；没有该行 false。
	RowValues(record string, row int) ([]Value, bool)
	// RecordCols 列数（nx_get_record_cols；未知 -1）。
	RecordCols(record string) int
}

// RecordLister 有记录表名单的对象（nx_get_record_list）。
type RecordLister interface{ RecordNames() []string }

// PropLister 有属性名单的对象（nx_get_property_list）。
type PropLister interface{ PropertyNames() []string }

// DataEntry 临时数据槽（带声明类型：nx_query_data 未赋值时回该类型零值）。
type DataEntry struct {
	Kind  ValueKind
	Value Value
}

// DataStore 有临时数据的对象（nx_add_data / nx_find_data / nx_query_data /
// nx_set_data / nx_remove_data / nx_get_data_type：玩家的 Gameing / Tasking_Id /
// Effect，技能对象的 Phase / BeginTime，buff 的 IncSpeedRatio）。
type DataStore interface {
	// TempData 对象的临时数据表（lazily 建；返回的表归调用方直接读写）。
	TempData() map[string]DataEntry
}

// ItemContainer 容器对象（ToolBox / EquipBox / ShopBox / OtherSkillContainer…）
// 的能力面。
type ItemContainer interface {
	// Items 全部物品句柄（按格位序；nx_get_child_list / nx_get_item_count）。
	Items() []Handle
	// Capacity 容量（格位数；nx_get_capacity）。
	Capacity() int
	// FreePos 第一个空格位（1 基；0＝满；nx_get_free_pos）。
	FreePos() int
	// FindItemPos 按 ConfigID 找格位（0＝没有；nx_find_item_pos）。
	FindItemPos(configID string) int
	// GetItem 取格位上的物品（pos 1 基；nx_get_item）。
	GetItem(pos int) (Handle, bool)
	// ItemCount 按 ConfigID 计件（nx_container_get_itemcount）。
	ItemCount(configID string) int
	// FindItem 按 ConfigID 取第一件（nx_container_find_item）。
	FindItem(configID string) (Handle, bool)
	// CanPlace 放不放得下（nx_container_can_placeitem）。
	CanPlace(item Handle) bool
	// CanPlaceUnits 按 ConfigID 放 num 件放不放得下（nx_container_testplace_items）。
	CanPlaceUnits(configID string, num int) bool
	// Place 放入（nx_container_placeitem / nx_place）。
	Place(item Handle) bool
}

// ItemGrant 一件发放物（配置号 × 件数）。
type ItemGrant struct {
	ConfigID string
	Amount   int
}

// ItemGiver 容器的整单发放面（条件开包脚本 item/box/* 用；工具箱实现，其余容器
// 缺席）。testplace 逐件独立查、看不到前面的件将占的位，整单发放要的是另一对：
//
//	CanGiveItems 整单容量预检：全部放得下才 true（纯读）
//	GiveItems    整单发放：预检不过整单不发、返回 false
type ItemGiver interface {
	CanGiveItems(grants []ItemGrant) bool
	GiveItems(grants []ItemGrant) bool
}

// ContainerExt 玩家对象上按名取容器之外的容器面（nx_get_avalcontainer）。
type ContainerExt interface {
	// AvalContainer 某视口下第一个还有空位的容器。
	AvalContainer(viewport int) (Handle, bool)
}

// Parented 有父容器的物品（nx_parent / nx_get_index）。
type Parented interface {
	// Parent 所在容器；不在容器里 false。
	Parent() (Handle, bool)
	// Index 在容器里的格位（1 基；不在 0）。
	Index() int
}

// ---- World 侧能力面 ----

// TaskHost 任务流（nx_accept_task 族 / nx_trigger_task / 记录标志位）。
type TaskHost interface {
	AcceptTask(self Handle, taskID int) bool
	AutoSubmitTask(self Handle, taskID int) bool
	// TestAcceptTask 能不能接（条件判定，不改状态）。
	TestAcceptTask(self Handle, taskID int) bool
	IsDoingTask(self Handle, taskID int) bool
	CompletedTaskTimes(self Handle, taskID int) int
	RefreshTaskFlag(self Handle) bool
	// TestRecordFlag 任务号在不在记录表里（nx_test_record_flag(player,
	// "Task_Completed", id)：表当标志位用）。
	TestRecordFlag(self Handle, record string, taskID int) bool
	// SetRecordFlag 把任务号当标志位写进记录表（nx_set_record_flag）。
	SetRecordFlag(self Handle, record string, taskID int) bool
	TriggerTask(self Handle, taskID int) bool
	// JoinSchool 拜入门派（nx_join_school(player, 门派代码)）。
	JoinSchool(self Handle, school string) bool
}

// SceneActions 场景动作（nx_switch_locate 族 / nx_create_obj / 对象号列表 /
// 场景号查询）。场景号是 location 口径的数字号（普通场景 < 1024，副本 ≥ 1024）。
type SceneActions interface {
	// SceneID 当前场景的数字号（nx_get_scene_id）：取钩子语境里玩家的场景。
	SceneID() int
	// FindSceneID 配置名 → 场景号（-1 无；nx_find_scene_id）。
	FindSceneID(config string) int
	// SceneConfig 场景号 → 配置名（空＝无；nx_get_scene_config）。
	SceneConfig(sceneID int) string
	SwitchLocate(self Handle, sceneID int, x, y, z, orient float64) bool
	SwitchToSubscene(self Handle, sceneID int) bool
	SwitchBorn(self Handle, sceneID int) bool
	GoHome(self Handle) bool
	// MoveTo 本场景内挪位置（nx_moveto）。
	MoveTo(self Handle, x, y, z, orient float64) bool
	// CreateObj 在场景里建一个 NPC 对象（nx_create_obj(config, capacity, x, y, z, o)）。
	CreateObj(configID string, capacity int, x, y, z, orient float64) (Handle, bool)
	// GroupChildList 分组场景里某组的对象号列表（nx_group_child_list）。
	GroupChildList(groupID string, types int) []uint64
	// PointList 中心点周围的对象号列表（nx_get_point_list）。
	PointList(center Handle, x, z, radius float64, types, limit, flag int) []uint64
	// HideNpcToSelf 对玩家隐藏 NPC（nx_hide_npc_to_self）。
	HideNpcToSelf(self Handle, npc Handle) bool
	// ScenePlayerNames 场景里的玩家名（0＝全部场景；nx_get_scene_players）。
	ScenePlayerNames(sceneID int) []string
	// FindPlayer 按名字找在线玩家（nx_find_player）。
	FindPlayer(name string) (Handle, bool)
}

// ClientUI 客户端界面动作（菜单 / 视口 / 影像 / 特效）。
type ClientUI interface {
	// BeginMenu 开始一个菜单（nx_begin_menu(opplayer, target)）。
	BeginMenu(self Handle, target Handle) bool
	AddMenuTitle(self Handle, text string) bool
	AddMenuItem(self Handle, funcID int, text string) bool
	// EndMenu 结束菜单并下发（nx_end_menu(opplayer, target)）。
	EndMenu(self Handle, target Handle) bool
	CloseMenu(self Handle) bool
	AddViewport(self Handle, viewport int, box Handle) bool
	RemoveViewport(self Handle, viewport int) bool
	FindViewport(self Handle, viewport int) bool
	// BeginMovie 放一段剧情影像（nx_beigin_movie(self, npc, movieID)）。
	BeginMovie(self Handle, npc Handle, movieID int) bool
	CustomEffect(self Handle, name string) bool
	DestroyEffect(self Handle, name string) bool
}

// MiscHost 杂项（身份 / 命令通道 / 物品 / 配置）。
type MiscHost interface {
	// IsOwnedOrigin 玩家是否拥有身份（nx_is_owned_origin(player, origin_id)）。
	IsOwnedOrigin(self Handle, originID int) bool
	// Command 命令通道（nx_command(obj, target, cmdid, ...)），返回处理器数。
	Command(self, target Handle, cmdID int, args ...Value) int
	// ItemStatic 物品静态包按列名取值（nx_item_static_query(item, "Item_xxx")）。
	ItemStatic(item Handle, column string) (Value, bool)
	// ItemCanUse 物品当前能不能用（nx_canuse(item, target)）。
	ItemCanUse(item Handle, target Handle) bool
	// ItemDecPKValue 消 PK 值道具（nx_item_decpkvalue(target)）。
	ItemDecPKValue(self Handle) bool
	// ConfigProperty 物品未创建时按配置号取属性（nx_get_config_property(configid, prop)）。
	ConfigProperty(configID string, prop string) (Value, bool)
}

// LootEntry 掉落表抽取的一条原始产出（物品 ID × 数量）。
type LootEntry struct {
	ConfigID string
	Amount   int
}

// LootHost 怪物掉落宿主能力面（nx_loot_* 原语的后端，见怪物掉落与拾取系统设计书 §3.1）。
type LootHost interface {
	// LootRollTable 查真实掉落表（优先级：monster_drops.xml → item_boxes.xml <Package> →
	// 经 itemdata 过滤的 ini/Drop/*.xml）。未命中或无合法九阴物品时返回 nil, false。
	LootRollTable(dropID string) ([]LootEntry, bool)
	// LootPickEquip 从预索引装备池按 (grade, colorLevel) 随机抽一件合法常规装备 ConfigID。
	LootPickEquip(grade, colorLevel int) (string, bool)
	// LootPickMedicine 从预索引红蓝药池按 (kind, tier) 随机抽一件药品 ConfigID。
	LootPickMedicine(kind string, tier int) (string, bool)
	// LootItemValid 校验 ConfigID 是否在当前九阴物品目录中存在。
	LootItemValid(configID string) bool
	// LootGetParam 读 GM 全局掉落热参数（"mode" / "ratio"）。
	LootGetParam(key string) (Value, bool)
	// LootAddItem 向掉落箱（dropbox 句柄）追加物品，上限 16 格。
	LootAddItem(dropbox Handle, configID string, amount int) bool
	// LootSetOwner 设置掉落箱的拾取归属（members 单人长度 1 无尾逗号，组队多人逗号拼接）。
	LootSetOwner(dropbox Handle, members []string, allocMode int, teamID uint64) bool
	// LootHasScript 检查脚本根里是否存在指定掉落脚本键（如 "drop/npc/bossworld002"）。
	LootHasScript(key string) bool
}

// CloneHost 副本玩法宿主能力面（nx_clone_* / nx_get_clone_* 原语的后端，
// 见副本系统模型设计书 §十；实现 fssoloworld/luahost_world.go）。签名是本仓
// 口径（官服原件签名未核，脚本也是本仓自写）。
type CloneHost interface {
	// CloneScene nx_clone_scene(self, config, level)：走客户端同一进本执行器
	//（门槛 / 日次数 / 检查点续打全套）。
	CloneScene(self Handle, config string, level int) bool
	// CloneClose nx_close_clone(self)：离开回锚点。
	CloneClose(self Handle) bool
	// ClonePass nx_clone_pass(self)：强制通关收尾（不受接管抑制）。
	ClonePass(self Handle) bool
	// CloneMaxNum nx_get_clone_maxnum(config, level)：该档每日新开上限。
	CloneMaxNum(config string, level int) int
	// CloneMaxPlayers nx_get_clone_maxplayers(config, level)：菜单 cnt 口径
	//（clonescenedesc MaxPlayers，人数）。
	CloneMaxPlayers(config string, level int) int
	// CloneProtoSceneID nx_get_proto_scene_id(config)：scenes.ini 首节号
	//（-1＝未收录）。
	CloneProtoSceneID(config string) int
	// CloneSetEnterCount nx_set_clone_enter_count(self, n)：当日剩余新开次数
	// 改成 n（口径未核：作用在该玩家当日全部副本档上）。
	CloneSetEnterCount(self Handle, n int) bool
	// CloneClearTimes nx_clear_clone_times(self)：清当日次数。
	CloneClearTimes(self Handle) bool
	// CloneReloadConfig nx_reload_clone_config()：副本数据层缓存清空重载
	//（补位表落盘后不用重启）。
	CloneReloadConfig()
	// ---- 三张表（2026-12-08 官服暮色抓包落地，fssoloworld/cloneforms.go） ----
	// CloneStageTimer nx_clone_stage_timer(self, section, titleKey, seconds)：
	// 362 行 1 阶段计时（加行＋m250；官服「惊动叶楼凯」700 秒形）。
	CloneStageTimer(self Handle, section, titleKey string, seconds int) bool
	// CloneStageTimerClose nx_clone_stage_timer_close(self)：撤阶段计时行＋m250。
	CloneStageTimerClose(self Handle) bool
	// CloneCountAdd nx_clone_count_add(self, key, titleKey, cur, max)：363
	// 计数行（加行＋m252；官服救援村民 Person_count 0/5 形）。
	CloneCountAdd(self Handle, key, titleKey string, cur, max int) bool
	// CloneCountInc nx_clone_count_inc(self, key[, delta=1])：计数＋delta
	//（0x13 c2＋m252；计满同拍删行）。返回新值（-1＝没有该键）。
	CloneCountInc(self Handle, key string, delta int) int
	// CloneCountRemove nx_clone_count_remove(self, key)：删计数行。
	CloneCountRemove(self Handle, key string) bool
	// ClonePrepShowShift nx_clone_prepshow_open(self)：开闸＝365 删首行
	//（官服恒删首行；挡板行进本自动登记）。
	ClonePrepShowShift(self Handle) bool
}

// registerExt 登记扩展面（register 调用）。
func (vm *VM) registerExt() {
	L := vm.l
	for name, fn := range map[string]lua.LGFunction{
		// 记录
		"nx_find_record": vm.fnFindRecord, "nx_find_record_value": vm.fnFindRecordValue,
		"nx_set_record_value": vm.fnSetRecordValue, "nx_remove_record_row": vm.fnRemoveRecordRow,
		"nx_clear_record": vm.fnClearRecord, "nx_add_taskrecord_row_values": vm.fnAddRecordRow,
		"nx_add_record_row": vm.fnAddRecordRow, "nx_get_record_cols": vm.fnRecordCols,
		"nx_get_record_coltype": vm.fnRecordColType, "nx_query_record_row_values": vm.fnRecordRowValues,
		"nx_set_record_row_values": vm.fnSetRecordRowValues, "nx_get_record_list": vm.fnRecordList,
		// 临时数据
		"nx_add_data": vm.fnAddData, "nx_find_data": vm.fnFindData, "nx_query_data": vm.fnQueryData,
		"nx_set_data": vm.fnSetData, "nx_remove_data": vm.fnRemoveData, "nx_get_data_type": vm.fnDataType,
		// 属性名单 / 位标志
		"nx_get_property_list": vm.fnPropertyList,
		"nx_set_property_flag": vm.fnPropertyFlag("set"), "nx_clear_property_flag": vm.fnPropertyFlag("clear"),
		"nx_test_property_flag": vm.fnPropertyFlag("test"),
		// 任务
		"nx_accept_task": vm.fnTaskCall("accept"), "nx_auto_submit_task": vm.fnTaskCall("autosubmit"),
		"nx_test_accept_task": vm.fnTaskCall("testaccept"), "nx_is_doing_task": vm.fnTaskCall("doing"),
		"nx_get_completed_task_times": vm.fnCompletedTaskTimes, "nx_refresh_task_flag": vm.fnRefreshTaskFlag,
		"nx_test_record_flag": vm.fnRecordFlag("test"), "nx_set_record_flag": vm.fnRecordFlag("set"),
		"nx_trigger_task": vm.fnTaskCall("trigger"), "nx_join_school": vm.fnJoinSchool,
		// 容器
		"nx_get_item": vm.fnGetItem, "nx_get_free_pos": vm.fnGetFreePos, "nx_find_item_pos": vm.fnFindItemPos,
		"nx_container_placeitem": vm.fnContainerPlace, "nx_place": vm.fnPlaceItem,
		"nx_container_get_itemcount": vm.fnContainerItemCount, "nx_container_find_item": vm.fnContainerFindItem,
		"nx_get_container_fromconfigid": vm.fnGetChild, "nx_get_child_list": vm.fnGetChildList,
		"nx_get_avalcontainer": vm.fnGetAvalContainer, "nx_container_can_placeitem": vm.fnContainerCanPlace,
		"nx_container_testplace_items": vm.fnContainerTestPlace, "nx_get_capacity": vm.fnGetCapacity,
		"nx_container_cangive_items": vm.fnContainerCanGive, "nx_container_give_items": vm.fnContainerGive,
		"nx_get_index": vm.fnGetIndex, "nx_parent": vm.fnParent,
		// 场景
		"nx_switch_locate": vm.fnSwitchLocate, "nx_switch_to_subscene": vm.fnSwitchSubscene,
		"nx_switch_born": vm.fnSwitchBorn, "nx_go_home": vm.fnGoHome, "nx_create_obj": vm.fnCreateObj,
		"nx_get_scene_id": vm.fnGetSceneID, "nx_find_scene_id": vm.fnFindSceneID,
		"nx_get_scene_config": vm.fnSceneConfig, "nx_scene_exists": vm.fnSceneExists,
		"nx_group_child_list": vm.fnGroupChildList, "nx_get_point_list": vm.fnPointList,
		"nx_hide_npc_to_self": vm.fnHideNpcToSelf, "nx_get_scene_player_count": vm.fnScenePlayerCount,
		"nx_get_scene_players": vm.fnScenePlayers, "nx_find_player": vm.fnFindPlayer,
		"nx_command_toscene": vm.fnCommandToScene, "nx_get_location": vm.fnGetLocation, "nx_moveto": vm.fnMoveTo,
		// 副本（CloneHost；签名本仓口径）
		"nx_clone_scene": vm.fnCloneScene, "nx_close_clone": vm.fnCloneClose, "nx_clone_pass": vm.fnClonePass,
		"nx_get_clone_maxnum": vm.fnCloneMaxNum, "nx_get_clone_maxplayers": vm.fnCloneMaxPlayers,
		"nx_get_proto_scene_id": vm.fnCloneProtoSceneID, "nx_set_clone_enter_count": vm.fnCloneSetEnterCount,
		"nx_clear_clone_times": vm.fnCloneClearTimes, "nx_reload_clone_config": vm.fnCloneReloadConfig,
		"nx_clone_stage_timer": vm.fnCloneStageTimer, "nx_clone_stage_timer_close": vm.fnCloneStageTimerClose,
		"nx_clone_count_add": vm.fnCloneCountAdd, "nx_clone_count_inc": vm.fnCloneCountInc,
		"nx_clone_count_remove": vm.fnCloneCountRemove, "nx_clone_prepshow_open": vm.fnClonePrepShowShift,
		// 界面
		"nx_begin_menu": vm.fnBeginMenu, "nx_add_menu": vm.fnAddMenuItem, "nx_add_title": vm.fnAddMenuTitle,
		"nx_ex_add_title": vm.fnAddMenuTitle, "nx_end_menu": vm.fnEndMenu, "nx_close_menu": vm.fnCloseMenu,
		"nx_add_viewport": vm.fnAddViewport, "nx_remove_viewport": vm.fnRemoveViewport,
		"nx_find_viewport": vm.fnFindViewport, "nx_beigin_movie": vm.fnBeginMovie,
		"nx_custom_effect": vm.fnCustomEffect, "nx_custom_destory_effect": vm.fnDestroyEffect,
		"nx_custom_byken": vm.fnCustom,
		// 杂项（纯脚本侧）
		"nx_msgbox": vm.fnLog("msgbox"), "nx_trace": vm.fnLog("trace"), "nx_echo": vm.fnEcho,
		"nx_get_year_month_day": vm.fnYearMonthDay, "nx_get_day_of_week": vm.fnDayOfWeek,
		"nx_get_hour_minute_second": vm.fnHourMinSec, "nx_get_property_type": vm.fnPropertyType,
		"nx_split_string": vm.fnSplitString, "nx_split_comma_string": vm.fnSplitString,
		"nx_get_ticks": vm.fnGetTicks, "nx_query": vm.fnQueryProperty,
		// 杂项（宿主）
		"nx_is_owned_origin": vm.fnIsOwnedOrigin, "nx_command": vm.fnCommand,
		"nx_item_static_query": vm.fnItemStaticQuery, "nx_canuse": vm.fnItemCanUse,
		"nx_item_decpkvalue": vm.fnItemDecPKValue, "nx_get_config_property": vm.fnConfigProperty,
		// 怪物掉落（宿主）
		"nx_loot_roll_table": vm.fnLootRollTable, "nx_loot_pick_equip": vm.fnLootPickEquip,
		"nx_loot_pick_medicine": vm.fnLootPickMedicine, "nx_loot_item_valid": vm.fnLootItemValid,
		"nx_loot_get_param": vm.fnLootGetParam, "nx_loot_add_item": vm.fnLootAddItem,
		"nx_loot_set_owner": vm.fnLootSetOwner, "nx_loot_has_script": vm.fnLootHasScript,
	} {
		L.SetGlobal(name, L.NewFunction(vm.wrap(fn)))
	}
	vm.registerCultivation() // 修炼族（丹药脚本；api_cultivation.go）
	vm.registerNpcDuel()     // NPC 对打（nx_npc_*；api_npcduel.go）
	vm.registerStubs()
}

// traceOnce 一次性留痕（键稳定即只记一次）。
func (vm *VM) traceOnce(key, format string, args ...any) {
	if vm.once[key] {
		return
	}
	vm.once[key] = true
	vm.trace(format, args...)
}

// absent 能力缺席：留痕一次，返回 false。
func (vm *VM) absent(want, what string) bool {
	vm.traceOnce("absent:"+what+":"+want, "script: %s 未实现宿主能力面（%s 调用按失败处理）", what, want)
	return false
}

// ---- 记录 ----

func (vm *VM) recordTable(L *lua.LState, idx int, want string) RecordTable {
	obj := vm.object(L, idx)
	if obj == nil {
		return nil
	}
	if table, ok := obj.(RecordTable); ok {
		return table
	}
	vm.absent(want, "RecordTable")
	return nil
}

func (vm *VM) fnFindRecord(L *lua.LState) int {
	found := false
	if table := vm.recordTable(L, 1, "nx_find_record"); table != nil {
		found = table.HasRecord(L.CheckString(2))
	}
	L.Push(lua.LBool(found))
	return 1
}

func (vm *VM) fnFindRecordValue(L *lua.LState) int {
	// nx_find_record_value(obj, record, col, value) → 行号（-1 无）
	row := -1
	if table := vm.recordTable(L, 1, "nx_find_record_value"); table != nil {
		row = table.FindRecordValue(L.CheckString(2), int(argValue(L, 3).Number()), argValue(L, 4))
	}
	L.Push(lua.LNumber(row))
	return 1
}

func (vm *VM) fnSetRecordValue(L *lua.LState) int {
	// nx_set_record_value(obj, record, row, col, value)
	done := false
	if table := vm.recordTable(L, 1, "nx_set_record_value"); table != nil {
		done = table.SetRecordValue(L.CheckString(2), int(argValue(L, 3).Number()), int(argValue(L, 4).Number()), argValue(L, 5))
	}
	L.Push(lua.LBool(done))
	return 1
}

func (vm *VM) fnRemoveRecordRow(L *lua.LState) int {
	done := false
	if table := vm.recordTable(L, 1, "nx_remove_record_row"); table != nil {
		done = table.RemoveRecordRow(L.CheckString(2), int(argValue(L, 3).Number()))
	}
	L.Push(lua.LBool(done))
	return 1
}

func (vm *VM) fnClearRecord(L *lua.LState) int {
	done := false
	if table := vm.recordTable(L, 1, "nx_clear_record"); table != nil {
		done = table.ClearRecord(L.CheckString(2))
	}
	L.Push(lua.LBool(done))
	return 1
}

func (vm *VM) fnRecordCols(L *lua.LState) int {
	cols := -1
	if table := vm.recordTable(L, 1, "nx_get_record_cols"); table != nil {
		cols = table.RecordCols(L.CheckString(2))
	}
	L.Push(lua.LNumber(cols))
	return 1
}

func (vm *VM) fnRecordColType(L *lua.LState) int {
	// 按该列已有值推断；表里没值回 VTYPE_UNKNOWN。
	vtype := 0
	if table := vm.recordTable(L, 1, "nx_get_record_coltype"); table != nil {
		record, col := L.CheckString(2), int(argValue(L, 3).Number())
		for row := 0; row < table.RecordRows(record); row++ {
			if v, ok := table.QueryRecord(record, row, col); ok {
				vtype = vtypeOf(v)
				break
			}
		}
	}
	L.Push(lua.LNumber(vtype))
	return 1
}

func (vm *VM) fnRecordRowValues(L *lua.LState) int {
	// nx_query_record_row_values(obj, record, row) → 值表（1 基）
	table := L.NewTable()
	if rec := vm.recordTable(L, 1, "nx_query_record_row_values"); rec != nil {
		if values, ok := rec.RowValues(L.CheckString(2), int(argValue(L, 3).Number())); ok {
			for i, v := range values {
				table.RawSetInt(i+1, toLua(L, v))
			}
		}
	}
	L.Push(table)
	return 1
}

func (vm *VM) fnSetRecordRowValues(L *lua.LState) int {
	// nx_set_record_row_values(obj, record, row, v1, v2, …)：逐格写。
	done := false
	if rec := vm.recordTable(L, 1, "nx_set_record_row_values"); rec != nil {
		record, row := L.CheckString(2), int(argValue(L, 3).Number())
		for i, v := range argValues(L, 4) {
			done = rec.SetRecordValue(record, row, i, v) || done
		}
	}
	L.Push(lua.LBool(done))
	return 1
}

func (vm *VM) fnRecordList(L *lua.LState) int {
	table := L.NewTable()
	if obj := vm.object(L, 1); obj != nil {
		if lister, ok := obj.(RecordLister); ok {
			for i, name := range lister.RecordNames() {
				table.RawSetInt(i+1, lua.LString(name))
			}
		}
	}
	L.Push(table)
	return 1
}

// ---- 临时数据 ----

func dataKindOf(v Value) ValueKind {
	switch v.Kind {
	case KindInt, KindFloat:
		return KindInt
	case KindString, KindWide:
		return KindString
	case KindObject:
		return KindObject
	}
	return KindInt
}

func zeroOf(kind ValueKind) Value {
	switch kind {
	case KindString:
		return String("")
	case KindObject:
		return Nil()
	case KindBool:
		return Bool(false)
	}
	return Int(0)
}

// dataStore 取对象的临时数据表（第一个参数是对象；没有能力面返回 nil）。
func (vm *VM) dataStore(L *lua.LState) map[string]DataEntry {
	obj := vm.object(L, 1)
	if obj == nil {
		return nil
	}
	if store, ok := obj.(DataStore); ok {
		return store.TempData()
	}
	vm.absent("nx_*_data", "DataStore")
	return nil
}

// vtypeKind VTYPE_* 码（define.lua）→ 值类别。
func vtypeKind(code int) ValueKind {
	switch code {
	case 1:
		return KindBool
	case 2, 3:
		return KindInt
	case 4, 5:
		return KindFloat
	case 6:
		return KindString
	case 7:
		return KindWide
	case 8:
		return KindObject
	}
	return KindInt
}

func (vm *VM) fnAddData(L *lua.LState) int {
	// nx_add_data(obj, key[, type])：声明一个槽，已存在返回 false。type 是
	// VTYPE_* 码（数字）；也接受直接给值（对象 / 串）按值类别声明。
	ok := false
	if data := vm.dataStore(L); data != nil {
		key := L.CheckString(2)
		if _, exists := data[key]; !exists {
			decl := argValue(L, 3)
			kind := KindInt
			if decl.Kind == KindObject || decl.Kind == KindString || decl.Kind == KindWide {
				kind = dataKindOf(decl)
			} else if L.GetTop() >= 3 {
				kind = vtypeKind(int(decl.Number()))
			}
			data[key] = DataEntry{Kind: kind, Value: zeroOf(kind)}
			ok = true
		}
	}
	L.Push(lua.LBool(ok))
	return 1
}

func (vm *VM) fnFindData(L *lua.LState) int {
	exists := false
	if data := vm.dataStore(L); data != nil {
		_, exists = data[L.CheckString(2)]
	}
	L.Push(lua.LBool(exists))
	return 1
}

func (vm *VM) fnQueryData(L *lua.LState) int {
	v := Nil()
	if data := vm.dataStore(L); data != nil {
		if entry, exists := data[L.CheckString(2)]; exists {
			v = entry.Value
		}
	}
	L.Push(toLua(L, v))
	return 1
}

func (vm *VM) fnSetData(L *lua.LState) int {
	ok := false
	if data := vm.dataStore(L); data != nil {
		key := L.CheckString(2)
		v := argValue(L, 3)
		kind := dataKindOf(v)
		if entry, exists := data[key]; exists {
			kind = entry.Kind
		}
		data[key] = DataEntry{Kind: kind, Value: v}
		ok = true
	}
	L.Push(lua.LBool(ok))
	return 1
}

func (vm *VM) fnRemoveData(L *lua.LState) int {
	ok := false
	if data := vm.dataStore(L); data != nil {
		key := L.CheckString(2)
		if _, exists := data[key]; exists {
			delete(data, key)
			ok = true
		}
	}
	L.Push(lua.LBool(ok))
	return 1
}

func (vm *VM) fnDataType(L *lua.LState) int {
	vtype := 0
	if data := vm.dataStore(L); data != nil {
		if entry, exists := data[L.CheckString(2)]; exists {
			vtype = int(vtypeOf(entry.Value))
		}
	}
	L.Push(lua.LNumber(vtype))
	return 1
}

// ---- 属性名单 / 位标志 ----

func (vm *VM) fnPropertyList(L *lua.LState) int {
	table := L.NewTable()
	if obj := vm.object(L, 1); obj != nil {
		if lister, ok := obj.(PropLister); ok {
			for i, name := range lister.PropertyNames() {
				table.RawSetInt(i+1, lua.LString(name))
			}
		}
	}
	L.Push(table)
	return 1
}

// fnPropertyFlag 属性位标志（整数属性当 32 个标志位用）：set 置位、clear 清位、
// test 测试位；位号 0..31。
func (vm *VM) fnPropertyFlag(op string) lua.LGFunction {
	return func(L *lua.LState) int {
		ok := false
		if obj := vm.object(L, 1); obj != nil {
			name, bit := L.CheckString(2), int(argValue(L, 3).Number())
			if bit < 0 || bit > 31 {
				L.Push(lua.LBool(false))
				return 1
			}
			if cur, found := obj.Query(name); found {
				mask := int64(1) << uint(bit)
				value := cur.IntValue()
				switch op {
				case "set":
					ok = obj.Set(name, Int(value|mask))
				case "clear":
					ok = obj.Set(name, Int(value&^mask))
				default:
					ok = value&mask != 0
				}
			}
		}
		L.Push(lua.LBool(ok))
		return 1
	}
}

// ---- 纯脚本侧 ----

// splitTable 按 delims 里的任一字符拆串（空串拆成空表）。
func splitTable(L *lua.LState, text, delims string) *lua.LTable {
	table := L.NewTable()
	if text == "" || delims == "" {
		return table
	}
	set := map[rune]bool{}
	for _, r := range delims {
		set[r] = true
	}
	i := 0
	start := 0
	for pos, r := range text {
		if set[r] {
			i++
			table.RawSetInt(i, lua.LString(text[start:pos]))
			start = pos + len(string(r))
		}
	}
	i++
	table.RawSetInt(i, lua.LString(text[start:]))
	return table
}

// fnSplitString nx_split_string(info, delims) → 串表；nx_split_comma_string(info)
// 同（分隔固定逗号）。
func (vm *VM) fnSplitString(L *lua.LState) int {
	delims := ","
	if L.GetTop() >= 2 {
		delims = L.CheckString(2)
	}
	L.Push(splitTable(L, L.CheckString(1), delims))
	return 1
}

func (vm *VM) fnYearMonthDay(L *lua.LState) int {
	y, m, d := time.Now().Date()
	L.Push(lua.LNumber(y))
	L.Push(lua.LNumber(int(m)))
	L.Push(lua.LNumber(d))
	return 3
}

func (vm *VM) fnDayOfWeek(L *lua.LState) int {
	L.Push(lua.LNumber(int(time.Now().Weekday())))
	return 1
}

func (vm *VM) fnHourMinSec(L *lua.LState) int {
	h, m, s := time.Now().Clock()
	L.Push(lua.LNumber(h))
	L.Push(lua.LNumber(m))
	L.Push(lua.LNumber(s))
	return 3
}

// fnGetTicks nx_get_ticks() 毫秒计时（脚本用来算时间差）。
func (vm *VM) fnGetTicks(L *lua.LState) int {
	L.Push(lua.LNumber(time.Now().UnixMilli()))
	return 1
}

// vtypeOf 值 → VTYPE_*（define.lua）。
func vtypeOf(v Value) int {
	switch v.Kind {
	case KindBool:
		return 1
	case KindInt:
		return 2
	case KindFloat:
		return 5
	case KindString:
		return 6
	case KindWide:
		return 7
	case KindObject:
		return 8
	}
	return 0
}

// fnPropertyType nx_get_property_type(obj, propname) → VTYPE_*。
func (vm *VM) fnPropertyType(L *lua.LState) int {
	vtype := 0
	if obj := vm.object(L, 1); obj != nil {
		if v, ok := obj.Query(L.CheckString(2)); ok {
			vtype = vtypeOf(v)
		}
	}
	L.Push(lua.LNumber(vtype))
	return 1
}

// fnGetLocation nx_get_location("scene,x,y,z,orient") → 5 值（不足补 0）。
func (vm *VM) fnGetLocation(L *lua.LState) int {
	parts := strings.Split(L.CheckString(1), ",")
	for i := 0; i < 5; i++ {
		if i < len(parts) {
			if n, err := strconv.ParseFloat(strings.TrimSpace(parts[i]), 64); err == nil {
				L.Push(lua.LNumber(n))
				continue
			}
		}
		L.Push(lua.LNumber(0))
	}
	return 5
}

// fnLog 服务端日志（nx_msgbox 官方是服务端 Windows 弹窗、nx_trace 写 Trace
// 文件；宿主都进日志）。
func (vm *VM) fnLog(tag string) lua.LGFunction {
	return func(L *lua.LState) int {
		var parts []string
		for i := 1; i <= L.GetTop(); i++ {
			v := argValue(L, i)
			if v.Kind == KindString || v.Kind == KindWide {
				parts = append(parts, v.Text)
			} else {
				parts = append(parts, strconv.FormatFloat(v.Number(), 'g', -1, 64))
			}
		}
		vm.trace("script: %s %s", tag, strings.Join(parts, " "))
		return 0
	}
}

// fnEcho nx_echo(string)：回显进日志。
func (vm *VM) fnEcho(L *lua.LState) int { return vm.fnLog("echo")(L) }

// fnGetChildList nx_get_child_list(obj[, classtype]) → 子对象句柄表（按格位
// 序；classtype 按 TYPE_* 位过滤，缺省不过滤）。
func (vm *VM) fnGetChildList(L *lua.LState) int {
	table := L.NewTable()
	if obj := vm.object(L, 1); obj != nil {
		if box, ok := obj.(ItemContainer); ok {
			classType := 0
			if L.GetTop() >= 2 {
				classType = int(argValue(L, 2).Number())
			}
			i := 0
			for _, h := range box.Items() {
				if classType != 0 && int(h.Kind)&classType == 0 {
					continue
				}
				i++
				table.RawSetInt(i, toLua(L, Ref(h)))
			}
		} else if _, ok := obj.(Container); !ok {
			vm.absent("nx_get_child_list", "ItemContainer")
		}
	}
	L.Push(table)
	return 1
}

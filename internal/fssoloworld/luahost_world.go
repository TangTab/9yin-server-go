package fssoloworld

// luahost_world.go Lua 宿主侧 World 能力面（internal/script 的 TaskHost /
// IDResolver / SceneActions / ClientUI / MiscHost）在 combatWorld 上的落地。
//
// 帧方言有官服样本的照发（对话菜单 m4/m5/m6/m7、关窗 m8、剧情影像、切图）；
// 没有样本的只记账不发帧并留痕一次（视窗开关 / 客户端特效）；宿主没有模型的
// （副本场景、对玩家隐藏 NPC、消 PK 值）按失败返回并留痕一次。

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/clonedata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/eventbus"
	"github.com/lizhanyin/9yin-server-go/internal/npcdata"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/script"
	"github.com/lizhanyin/9yin-server-go/internal/taskdata"
)

// ---- 对象号反查 ----

// ByID 对象号 → 句柄：列表类函数（nx_group_child_list / nx_get_point_list）给
// 出的就是宿主句柄号（NPC 战斗体号 / 玩家连接键 / 辅助对象号），按类别解析。
func (w *combatWorld) ByID(kind script.Kind, id uint64) (script.Handle, bool) {
	s := w.s
	switch kind {
	case script.KindNPC:
		if f := s.fighterByHandle(id); f != nil {
			return npcHandle(f), true
		}
	case script.KindPlayer:
		if pl := s.playerByKey(id); pl != nil {
			return playerHandle(pl), true
		}
	case script.KindItem:
		if _, ok := s.luaObjs.lookup(script.Handle{Kind: script.KindItem, ID: id}); ok {
			return script.Handle{Kind: script.KindItem, ID: id}, true
		}
	}
	// 不限类别：NPC → 玩家 → 宿主侧对象 → 辅助对象。
	if f := s.fighterByHandle(id); f != nil {
		return npcHandle(f), true
	}
	if pl := s.playerByKey(id); pl != nil {
		return playerHandle(pl), true
	}
	h := script.Handle{Kind: script.KindItem, ID: id}
	if _, ok := s.luaObjs.lookup(h); ok {
		return h, true
	}
	if aux := s.auxByHandle(id); aux != nil {
		return script.Handle{Kind: script.KindHelper, Helper: aux.kind, ID: id}, true
	}
	return script.NullHandle, false
}

// playerOf 玩家句柄 → 玩家。
func (w *combatWorld) playerOf(h script.Handle) *Player {
	if h.Kind != script.KindPlayer {
		return nil
	}
	return w.s.playerByKey(h.ID)
}

// ---- 任务流 ----

func (w *combatWorld) AcceptTask(self script.Handle, taskID int) bool {
	pl := w.playerOf(self)
	if pl == nil || taskID <= 0 {
		return false
	}
	w.s.luaDefer(pl, func() { w.s.npcTaskAccept(pl, taskID, "lua") })
	return true
}

func (w *combatWorld) AutoSubmitTask(self script.Handle, taskID int) bool {
	pl := w.playerOf(self)
	if pl == nil || taskID <= 0 {
		return false
	}
	// completeNPCTask 自带 npcTaskLocked。
	w.s.luaDeferPlain(pl, func() { w.s.completeNPCTask(pl, taskID, npcTaskCompleteTail{closeTalk: true}) })
	return true
}

func (w *combatWorld) TestAcceptTask(self script.Handle, taskID int) bool {
	pl := w.playerOf(self)
	if pl == nil {
		return false
	}
	catalog := w.s.npcTaskCatalogOf()
	if catalog == nil {
		return false
	}
	if _, ok := catalog.TaskByID(taskID); !ok {
		return false
	}
	return !pl.taskAcceptedContains(uint32(taskID))
}

func (w *combatWorld) IsDoingTask(self script.Handle, taskID int) bool {
	pl := w.playerOf(self)
	return pl != nil && pl.taskAcceptedContains(uint32(taskID)) && pl.roleState.TaskTrackOf(uint32(taskID)) != nil
}

// CompletedTaskTimes 完成次数（位图只有 0/1：重复任务次数没建模）。
func (w *combatWorld) CompletedTaskTimes(self script.Handle, taskID int) int {
	pl := w.playerOf(self)
	if pl != nil && pl.taskCompletedContains(uint32(taskID)) {
		return 1
	}
	return 0
}

func (w *combatWorld) RefreshTaskFlag(self script.Handle) bool {
	pl := w.playerOf(self)
	if pl == nil {
		return false
	}
	w.s.luaDefer(pl, func() {
		out := w.s.taskFrameSink(pl)
		w.s.npcTaskMarkFrames(pl, out)
		w.s.sendTaskFrames(pl, out)
	})
	return true
}

func (w *combatWorld) TestRecordFlag(self script.Handle, record string, taskID int) bool {
	pl := w.playerOf(self)
	if pl == nil {
		return false
	}
	switch record {
	case luaRecCompleted:
		return pl.taskCompletedContains(uint32(taskID))
	case luaRecAccepted:
		return pl.taskAcceptedContains(uint32(taskID))
	}
	for _, values := range pl.overlayRows(record) {
		if len(values) > 0 && values[0].IntValue() == int64(taskID) {
			return true
		}
	}
	return false
}

func (w *combatWorld) SetRecordFlag(self script.Handle, record string, taskID int) bool {
	switch record {
	case luaRecCompleted:
		pl := w.playerOf(self)
		if pl == nil {
			return false
		}
		out := w.s.taskFrameSink(pl)
		w.s.triggerTaskDone(pl, out, []int{taskID}, "")
		w.s.sendTaskFrames(pl, out)
		return true
	case luaRecAccepted:
		return w.AcceptTask(self, taskID)
	}
	return false
}

// TriggerTask 触发任务：进行中记一步；否则接取。
func (w *combatWorld) TriggerTask(self script.Handle, taskID int) bool {
	pl := w.playerOf(self)
	if pl == nil || taskID <= 0 {
		return false
	}
	if w.IsDoingTask(self, taskID) {
		w.s.luaDefer(pl, func() { w.s.npcTaskStepDone(pl, uint32(taskID), npcTaskStepTail{}) })
	} else {
		w.s.luaDefer(pl, func() { w.s.npcTaskAccept(pl, taskID, "lua") })
	}
	return true
}

// ---- 场景 ----

func (w *combatWorld) SceneID() int {
	if h := w.s.luaObjs.context(); h.Kind == script.KindPlayer {
		if pl := w.playerOf(h); pl != nil {
			return w.s.sceneGlobalIndexOf(pl.roleState.Resource)
		}
	}
	return 0
}

func (w *combatWorld) FindSceneID(config string) int {
	root := npcfeed.ResolveRoot()
	if root == "" {
		return -1
	}
	return npcdata.FindSceneIndex(root, config)
}

func (w *combatWorld) SceneConfig(sceneID int) string {
	root := npcfeed.ResolveRoot()
	if root == "" {
		return ""
	}
	base, _ := npcdata.SceneBaseOfIndex(root, sceneID)
	return base
}

// sceneDest 场景号 → 切图目的地（scenes.ini Config 基名 + resource）。坐标全零
// （nx_switch_born / 不带坐标的切换）时取场景表的默认落点（gm scene 同一张表），
// 不然会把人放到原点。
func (w *combatWorld) sceneDest(sceneID int, pos [4]float64) (sceneDestination, bool) {
	root := npcfeed.ResolveRoot()
	if root == "" {
		return sceneDestination{}, false
	}
	base, ok := npcdata.SceneBaseOfIndex(root, sceneID)
	if !ok {
		return sceneDestination{}, false
	}
	resource, _ := npcdata.SceneResourceOfIndex(root, sceneID)
	dest := sceneDestination{Config: `ini\scene\` + base, Resource: resource, Position: pos}
	if pos == [4]float64{} {
		if preset, ok := resolveSceneDestination(resource); ok && preset.Position != [4]float64{} {
			dest.Position = preset.Position
		}
	}
	return dest, true
}

func (w *combatWorld) SwitchLocate(self script.Handle, sceneID int, x, y, z, orient float64) bool {
	pl := w.playerOf(self)
	if pl == nil {
		return false
	}
	dest, ok := w.sceneDest(sceneID, [4]float64{x, y, z, orient})
	if !ok {
		w.s.trace("lua host: nx_switch_locate 场景号 %d 不在 scenes.ini client=%d", sceneID, pl.Conn1)
		return false
	}
	if err := w.s.transferPlayer(pl, dest, "lua switch_locate"); err != nil {
		w.s.trace("lua host: nx_switch_locate 切图失败 client=%d: %v", pl.Conn1, err)
		return false
	}
	return true
}

func (w *combatWorld) SwitchToSubscene(self script.Handle, sceneID int) bool {
	pl := w.playerOf(self)
	if pl == nil {
		return false
	}
	// 副本 / 分组场景没建模：场景号 ≥ 1024 的克隆场景切不进去。
	w.s.traceOnceLua("subscene", "nx_switch_to_subscene 副本场景未建模（场景号 %d）client=%d", sceneID, pl.Conn1)
	return false
}

func (w *combatWorld) SwitchBorn(self script.Handle, sceneID int) bool {
	return w.SwitchLocate(self, sceneID, 0, 0, 0, 0)
}

// GoHome 回最近绑定点（RelivePositon 串「场景号,x,y,z,o,键」；没有 → 回出生地）。
func (w *combatWorld) GoHome(self script.Handle) bool {
	pl := w.playerOf(self)
	if pl == nil {
		return false
	}
	if relive := pl.roleState.RelivePositon; relive != "" {
		if dest := w.s.luaReliveDest(relive); dest.Config != "" {
			return w.s.transferPlayer(pl, dest, "lua go_home") == nil
		}
	}
	place := w.s.guideBirthplace(pl)
	dest := sceneDestination{Config: place.Scene, Resource: place.Resource, Position: place.Position}
	return w.s.transferPlayer(pl, dest, "lua go_home") == nil
}

// luaReliveDest 复活点串 → 目的地（场景号在 scenes.ini 里才有）。
func (s *Server) luaReliveDest(relive string) sceneDestination {
	parts := strings.Split(relive, ",")
	if len(parts) < 5 {
		return sceneDestination{}
	}
	var vals [4]float64
	for i := 0; i < 4; i++ {
		vals[i] = parseFloatOr0(parts[i+1])
	}
	w := &combatWorld{s: s}
	dest, _ := w.sceneDest(int(parseFloatOr0(parts[0])), vals)
	return dest
}

// MoveTo 本场景内挪位置（与 gm move 同一条路）。
func (w *combatWorld) MoveTo(self script.Handle, x, y, z, orient float64) bool {
	pl := w.playerOf(self)
	if pl == nil {
		return false
	}
	// 服务端挪玩家位置的帧方言没有样本（位置由客户端上报）：只留痕、返回失败。
	w.s.traceOnceLua("moveto", "nx_moveto 服务端挪位置的帧方言无样本 client=%d", pl.Conn1)
	_ = orient
	return false
}

// CreateObj 在玩家场景里建一个 NPC 对象（与 GM 训练木桩同一条动态对象路）。
// 副本实例语境改走实例目录（§6.6.5：进揭示 / 关推进 / 死亡集，同实例成员
// 都看得见——不是玩家私有动态表）。
func (w *combatWorld) CreateObj(configID string, capacity int, x, y, z, orient float64) (script.Handle, bool) {
	h := w.s.luaObjs.context()
	pl := w.playerOf(h)
	if pl == nil {
		return script.NullHandle, false
	}
	if inst := pl.cloneInst; inst != nil {
		pl.npcMu.Lock()
		scene := pl.npcScene
		pl.npcMu.Unlock()
		if scene == inst.key {
			spawn, err := w.s.luaSpawnCloneInstance(inst, configID, [4]float64{x, y, z, orient})
			if err != nil {
				w.s.trace("lua host: nx_create_obj %s 实例生成失败 client=%d: %v", configID, pl.Conn1, err)
				return script.NullHandle, false
			}
			return npcHandle(w.s.fighterFor(scene, spawn)), true
		}
	}
	spawn, err := w.s.luaSpawnDynamic(pl, configID, [4]float64{x, y, z, orient})
	if err != nil {
		w.s.trace("lua host: nx_create_obj %s 失败 client=%d: %v", configID, pl.Conn1, err)
		return script.NullHandle, false
	}
	pl.npcMu.Lock()
	scene := pl.npcScene
	pl.npcMu.Unlock()
	return npcHandle(w.s.fighterFor(scene, spawn)), true
}

// luaSpawnDynamic 在玩家场景里按模板建一个运行时对象（与 GM 训练木桩同一条
// 动态对象路：对象号取动态段、登记 dynamic、物化帧即时下发）。
func (s *Server) luaSpawnDynamic(pl *Player, configID string, pos [4]float64) (npcfeed.Spawn, error) {
	root := npcfeed.ResolveRoot()
	if root == "" {
		return npcfeed.Spawn{}, errors.New("NPC 数据根缺席")
	}
	templates, combat, err := npcfeed.LoadStore(root)
	if err != nil {
		return npcfeed.Spawn{}, err
	}
	spawn, err := npcfeed.SpawnFromTemplate(templates, combat, configID, nil, nil, 0,
		float32(pos[0]), float32(pos[1]), float32(pos[2]), float32(pos[3]))
	if err != nil {
		return npcfeed.Spawn{}, err
	}
	pl.npcMu.Lock()
	scene := pl.npcScene
	entered := pl.npcVisible != nil
	pl.npcMu.Unlock()
	if scene == "" || !entered {
		return npcfeed.Spawn{}, errors.New("角色尚未进入场景")
	}
	// 与 GM 训练木桩同一个场上上限（同一张动态对象表、同一个释放路径）。
	if owner := persistKey(pl.Conn1, pl.Conn2); len(s.dynamic.ownedSet(owner)) >= dummySpawnMax {
		return npcfeed.Spawn{}, fmt.Errorf("场上动态对象已达上限 %d", dummySpawnMax)
	}
	if spawn.ObjectID, spawn.OwnerID, err = s.allocDynamicIdent(scene); err != nil {
		return npcfeed.Spawn{}, err
	}
	frames, err := npcfeed.Frames([]npcfeed.Spawn{spawn}, npcForm())
	if err != nil {
		return npcfeed.Spawn{}, err
	}
	pl.npcMu.Lock()
	if pl.npcScene != scene || pl.npcVisible == nil {
		pl.npcMu.Unlock()
		return npcfeed.Spawn{}, errors.New("角色已离开场景")
	}
	s.dynamic.add(&dynamicObject{spawn: spawn, owner: persistKey(pl.Conn1, pl.Conn2), scene: scene})
	pl.npcVisible[spawn.ObjectID] = true
	pl.npcMu.Unlock()
	for _, frame := range frames {
		s.sendToClient(pl, frame)
	}
	s.trace("lua host: nx_create_obj %s client=%d scene=%s obj=%X", configID, pl.Conn1, scene, spawn.ObjectID)
	return spawn, nil
}

// GroupChildList 分组场景没建模：按语境玩家所在场景的全部 NPC 给（types 过滤）。
func (w *combatWorld) GroupChildList(groupID string, types int) []uint64 {
	h := w.s.luaObjs.context()
	pl := w.playerOf(h)
	if pl == nil {
		return nil
	}
	w.s.traceOnceLua("group", "nx_group_child_list 分组场景未建模，按当前场景全部 NPC 给（group=%q）", groupID)
	return w.s.sceneNpcIDs(pl, types)
}

// PointList 中心点周围对象（复用 Around：同场景半径内 NPC + 自己）。
func (w *combatWorld) PointList(center script.Handle, x, z, radius float64, types, limit, flag int) []uint64 {
	list := w.Around(center, radius, types, limit)
	ids := make([]uint64, 0, len(list))
	for _, h := range list {
		ids = append(ids, h.ID)
	}
	return ids
}

func (w *combatWorld) HideNpcToSelf(self, npc script.Handle) bool {
	pl := w.playerOf(self)
	if pl == nil {
		return false
	}
	w.s.traceOnceLua("hide", "nx_hide_npc_to_self 未建模 client=%d", pl.Conn1)
	return false
}

func (w *combatWorld) ScenePlayerNames(sceneID int) []string {
	s := w.s
	var names []string
	for _, pl := range s.players.Snapshot() {
		if sceneID != 0 && s.sceneGlobalIndexOf(pl.roleState.Resource) != sceneID {
			continue
		}
		names = append(names, pl.Name)
	}
	return names
}

func (w *combatWorld) FindPlayer(name string) (script.Handle, bool) {
	for _, pl := range w.s.players.Snapshot() {
		if strings.EqualFold(pl.Name, name) {
			return playerHandle(pl), true
		}
	}
	return script.NullHandle, false
}

// sceneNpcIDs 语境玩家场景里的 NPC 战斗体号（按 TYPE_* 位过滤）。
func (s *Server) sceneNpcIDs(pl *Player, types int) []uint64 {
	pl.npcMu.Lock()
	scene := pl.npcScene
	pl.npcMu.Unlock()
	if scene == "" {
		return nil
	}
	var ids []uint64
	for _, f := range s.sceneFighters(scene) {
		if types != 0 && int(script.KindNPC)&types == 0 {
			continue
		}
		ids = append(ids, f.handle)
	}
	return ids
}

// ---- 界面 ----

// BeginMenu 开始对话菜单草稿（m4）。
func (w *combatWorld) BeginMenu(self, target script.Handle) bool {
	pl := w.playerOf(self)
	if pl == nil {
		return false
	}
	_ = target // m4 不带对象；对象在 nx_end_menu 的 m7 里
	if frame, err := entergen.CustomMessageFrame(4); err == nil {
		w.s.sendToClient(pl, frame)
	}
	return true
}

// AddMenuTitle 标题行（m5 [textID]）。
func (w *combatWorld) AddMenuTitle(self script.Handle, text string) bool {
	pl := w.playerOf(self)
	if pl == nil {
		return false
	}
	if frame, err := entergen.CustomMessageFrame(5, entergen.CustomString(text)); err == nil {
		w.s.sendToClient(pl, frame)
	}
	return true
}

// AddMenuItem 菜单项（m6 [funcID, textID]）。
func (w *combatWorld) AddMenuItem(self script.Handle, funcID int, text string) bool {
	pl := w.playerOf(self)
	if pl == nil {
		return false
	}
	if frame, err := entergen.CustomMessageFrame(6, entergen.CustomInt(int32(funcID)), entergen.CustomString(text)); err == nil {
		w.s.sendToClient(pl, frame)
	}
	return true
}

// EndMenu 结束菜单：尾项「离开」+ m7 [NPC 对象]（npcCinematicTalkMenu 同形）。
func (w *combatWorld) EndMenu(self, target script.Handle) bool {
	pl := w.playerOf(self)
	if pl == nil {
		return false
	}
	if frame, err := entergen.CustomMessageFrame(6, entergen.CustomInt(600000000), entergen.CustomString("ui_exit")); err == nil {
		w.s.sendToClient(pl, frame)
	}
	obj, owner := pl.wireIdent().objectID, pl.wireIdent().ownerID
	if npc, ok := w.s.npcIdentOf(target); ok {
		obj, owner = npc.ObjectID, npc.OwnerID
	}
	if frame, err := entergen.CustomMessageFrame(7, entergen.CustomObject(obj, owner)); err == nil {
		w.s.sendToClient(pl, frame)
	}
	return true
}

// CloseMenu 关对话窗（m8）。
func (w *combatWorld) CloseMenu(self script.Handle) bool {
	pl := w.playerOf(self)
	if pl == nil {
		return false
	}
	if frame, err := entergen.TalkCloseFrame(); err == nil {
		w.s.sendToClient(pl, frame)
	}
	return true
}

// AddViewport 开视窗：只记账（视窗开关的帧方言没有样本，留痕一次）。
func (w *combatWorld) AddViewport(self script.Handle, viewport int, box script.Handle) bool {
	pl := w.playerOf(self)
	if pl == nil {
		return false
	}
	pl.luaState().viewed[viewport] = true
	w.s.traceOnceLua("viewport", "nx_add_viewport 视窗开关的帧方言无样本，只记账（view=%d）", viewport)
	return true
}

func (w *combatWorld) RemoveViewport(self script.Handle, viewport int) bool {
	pl := w.playerOf(self)
	if pl == nil {
		return false
	}
	delete(pl.luaState().viewed, viewport)
	return true
}

func (w *combatWorld) FindViewport(self script.Handle, viewport int) bool {
	pl := w.playerOf(self)
	return pl != nil && pl.luaState().viewed[viewport]
}

// BeginMovie 剧情影像（taskmovie 同一条路）。
func (w *combatWorld) BeginMovie(self script.Handle, npc script.Handle, movieID int) bool {
	pl := w.playerOf(self)
	if pl == nil || movieID <= 0 {
		return false
	}
	w.s.luaDefer(pl, func() { w.s.npcTaskStartMovie(pl, taskdata.Task{ID: 0, AcceptMovie: movieID}) })
	return true
}

// CustomEffect / DestroyEffect 客户端特效：帧方言无样本，只留痕。
func (w *combatWorld) CustomEffect(self script.Handle, name string) bool {
	w.s.traceOnceLua("effect", "nx_custom_effect 特效帧方言无样本，不发帧（%s）", name)
	return true
}

func (w *combatWorld) DestroyEffect(self script.Handle, name string) bool {
	w.s.traceOnceLua("effect", "nx_custom_destory_effect 特效帧方言无样本，不发帧（%s）", name)
	return true
}

// ---- 杂项 ----

func (w *combatWorld) IsOwnedOrigin(self script.Handle, originID int) bool {
	pl := w.playerOf(self)
	if pl == nil {
		return false
	}
	for _, id := range pl.roleState.OriginGotten {
		if int(id) == originID {
			return true
		}
	}
	return false
}

// Command 命令通道：在 target 的类链上派发整型命令（eventbus.DispatchIntCommand）。
func (w *combatWorld) Command(self, target script.Handle, cmdID int, args ...script.Value) int {
	pl := w.playerOf(target)
	if pl == nil {
		return 0
	}
	from := eventbus.NullPersistID
	if src := w.playerOf(self); src != nil {
		from = playerEventID(src)
	}
	vars := make(eventbus.VarList, 0, len(args))
	for _, a := range args {
		vars = append(vars, scriptValueToVar(a))
	}
	handled := w.s.events().DispatchIntCommand(w.s, eventClassPlayer, int32(cmdID), playerEventID(pl), from, vars)
	return btoi(handled)
}

// ItemStatic 物品静态包列。
func (w *combatWorld) ItemStatic(item script.Handle, column string) (script.Value, bool) {
	obj, ok := w.s.worldLookup(item)
	if !ok {
		return script.Nil(), false
	}
	return obj.Query(column)
}

// ItemCanUse 物品能不能用（itemuselua.go 的 can_use + Go 预检）。
func (w *combatWorld) ItemCanUse(item, target script.Handle) bool {
	pl := w.playerOf(target)
	if pl == nil {
		return false
	}
	obj, ok := w.s.worldLookup(item)
	if !ok {
		return false
	}
	it, ok := obj.(*itemObject)
	if !ok {
		return false
	}
	return w.s.luaItemCanUse(pl, it)
}

func (w *combatWorld) ItemDecPKValue(self script.Handle) bool {
	w.s.traceOnceLua("decpk", "nx_item_decpkvalue PK 值未建模，按失败处理")
	return false
}

func (w *combatWorld) ConfigProperty(configID string, prop string) (script.Value, bool) {
	def, ok := w.s.itemCatalogOf().Definition(configID)
	if !ok {
		return script.Nil(), false
	}
	return itemDefinitionValue(def, prop)
}

// scriptValueToVar script 值 → 总线变量。
func scriptValueToVar(v script.Value) any {
	switch v.Kind {
	case script.KindString, script.KindWide:
		return v.Text
	case script.KindObject:
		return v.Obj.ID
	}
	return int32(v.Number())
}

// worldLookup 句柄 → 对象（VM 同一张表）。
func (s *Server) worldLookup(h script.Handle) (script.Object, bool) {
	return (&combatWorld{s: s}).Lookup(h)
}

// npcIdentOf NPC 句柄的 wire 身份。
func (s *Server) npcIdentOf(h script.Handle) (entergen.Identity, bool) {
	if f := s.fighterByHandle(h.ID); f != nil {
		return entergen.Identity{ObjectID: f.spawn.ObjectID, OwnerID: f.spawn.OwnerID}, true
	}
	return entergen.Identity{}, false
}

// parseFloatOr0 串转浮点（失败 0）。
func parseFloatOr0(s string) float64 {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0
	}
	return f
}

// ---- 副本玩法（script.CloneHost；clonelua.go 玩法层的 nx_* 面） ----

// CloneScene nx_clone_scene(self, config, level)：走客户端同一进本执行器。
// 受理即真（读条在途实例还没建——官服 m25→3 秒→m26 形）。
func (w *combatWorld) CloneScene(self script.Handle, config string, level int) bool {
	pl := w.playerOf(self)
	if pl == nil {
		return false
	}
	def := w.s.cloneCatalog().ByConfig(config)
	if def == nil {
		return false
	}
	w.s.cloneEnterFromClient(pl, def, level, "lua nx_clone_scene")
	return pl.cloneInst != nil || pl.cloneFlow != nil
}

// CloneClose nx_close_clone(self)：离开回锚点。
func (w *combatWorld) CloneClose(self script.Handle) bool {
	pl := w.playerOf(self)
	if pl == nil || pl.cloneInst == nil {
		return false
	}
	return w.s.cloneLeave(pl, "lua nx_close_clone") == nil
}

// ClonePass nx_clone_pass(self)：强制通关收尾。
func (w *combatWorld) ClonePass(self script.Handle) bool {
	pl := w.playerOf(self)
	if pl == nil {
		return false
	}
	inst := pl.cloneInst
	if inst == nil || inst.passed || inst.def == nil {
		return false
	}
	if level := inst.def.Levels[inst.level]; level != nil {
		inst.progress, inst.colIndex = len(level.Cols), len(level.Cols)
	}
	w.s.cloneFinish(inst)
	return true
}

// CloneMaxNum nx_get_clone_maxnum：每日新开上限（缺省 3）。
func (w *combatWorld) CloneMaxNum(config string, level int) int {
	_ = config
	_ = level
	return cloneDailyLimit
}

// CloneMaxPlayers nx_get_clone_maxplayers：菜单 cnt 口径（人数）。
func (w *combatWorld) CloneMaxPlayers(config string, level int) int {
	if def := w.s.cloneCatalog().ByConfig(config); def != nil {
		return w.s.cloneCatalog().MaxPlayersOf(def, level)
	}
	return 1
}

// CloneProtoSceneID nx_get_proto_scene_id：scenes.ini 首节号（-1＝未收录）。
func (w *combatWorld) CloneProtoSceneID(config string) int {
	if def := w.s.cloneCatalog().ByConfig(config); def != nil {
		return def.SceneID
	}
	return -1
}

// CloneSetEnterCount nx_set_clone_enter_count(self, n)：当日剩余新开次数改成
// n（口径未核：作用在该玩家当日全部副本档上）。
func (w *combatWorld) CloneSetEnterCount(self script.Handle, n int) bool {
	pl := w.playerOf(self)
	if pl == nil || n < 0 {
		return false
	}
	if pl.roleState.CloneDailyUsed == nil {
		pl.roleState.CloneDailyUsed = map[string]int{}
	}
	for key := range pl.roleState.CloneDailyUsed {
		pl.roleState.CloneDailyUsed[key] = max(cloneDailyLimit-n, 0)
	}
	return true
}

// CloneClearTimes nx_clear_clone_times(self)：清当日次数。
func (w *combatWorld) CloneClearTimes(self script.Handle) bool {
	pl := w.playerOf(self)
	if pl == nil {
		return false
	}
	pl.roleState.CloneDailyDay, pl.roleState.CloneDailyUsed = "", nil
	return true
}

// CloneReloadConfig nx_reload_clone_config()：副本数据层缓存重载。
func (w *combatWorld) CloneReloadConfig() {
	clonedata.ResetCache()
	w.s.cloneCatalog()
}

// ---- 三张表（nx_clone_stage_timer / count / prepshow；cloneforms.go） ----

// cloneInstOf self 玩家所在的副本实例（nil → 调用方回 false）。
func (w *combatWorld) cloneInstOf(self script.Handle) *cloneInstance {
	pl := w.playerOf(self)
	if pl == nil {
		return nil
	}
	return pl.cloneInst
}

// CloneStageTimer nx_clone_stage_timer(self, section, titleKey, seconds)：
// 362 行 1 阶段计时。
func (w *combatWorld) CloneStageTimer(self script.Handle, section, titleKey string, seconds int) bool {
	inst := w.cloneInstOf(self)
	if inst == nil || seconds <= 0 {
		return false
	}
	title := 0
	if n, err := strconv.Atoi(titleKey); err == nil {
		title = n
	}
	w.s.cloneStageTimerAdd(inst, section, title, seconds, 1)
	return true
}

// CloneStageTimerClose nx_clone_stage_timer_close(self)：撤阶段计时行。
func (w *combatWorld) CloneStageTimerClose(self script.Handle) bool {
	inst := w.cloneInstOf(self)
	return inst != nil && w.s.cloneStageTimerDel(inst)
}

// CloneCountAdd nx_clone_count_add(self, key, titleKey, cur, max)：363 计数行。
func (w *combatWorld) CloneCountAdd(self script.Handle, key, titleKey string, cur, max int) bool {
	inst := w.cloneInstOf(self)
	if inst == nil || key == "" || max <= 0 {
		return false
	}
	return w.s.cloneCountAdd(inst, key, titleKey, cur, max)
}

// CloneCountInc nx_clone_count_inc(self, key[, delta])：计数递增（计满删行）。
func (w *combatWorld) CloneCountInc(self script.Handle, key string, delta int) int {
	inst := w.cloneInstOf(self)
	if inst == nil {
		return -1
	}
	return w.s.cloneCountInc(inst, key, delta)
}

// CloneCountRemove nx_clone_count_remove(self, key)：删计数行。
func (w *combatWorld) CloneCountRemove(self script.Handle, key string) bool {
	inst := w.cloneInstOf(self)
	return inst != nil && w.s.cloneCountRemove(inst, key)
}

// ClonePrepShowShift nx_clone_prepshow_open(self)：开闸＝365 删首行。
func (w *combatWorld) ClonePrepShowShift(self script.Handle) bool {
	inst := w.cloneInstOf(self)
	if inst == nil {
		return false
	}
	return w.s.clonePrepShowShift(inst) != nil
}

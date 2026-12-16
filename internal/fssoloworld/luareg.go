package fssoloworld

// luareg.go Lua 宿主侧对象注册表：容器（ToolBox / EquipBox / ShopBox / 技能容器）
// 与物品（背包行 / 新建未放置）不是技能 / buff 那种 auxObject，单独一张表；与
// aux 共用 Server.nextHandle 取号。Lookup（combatworld.go）先查 aux 再查这里。
// 还放钩子语境（luaCtx：nx_get_scene_id 这类无参「当前场景」取当前玩家）。

import (
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/script"
)

// luaObjectRegistry 宿主侧对象注册表（零值可用）。
type luaObjectRegistry struct {
	mu   sync.Mutex
	objs map[uint64]script.Object
	// ctx 钩子语境里的「当前玩家」句柄（钩子分派器进出时设置 / 复原）。
	ctx script.Handle
	// buffCmdDepth 命令驱动 buff 触发的嵌套深度（luabuff.go；只在事件循环上用）。
	buffCmdDepth int
	// triggerDepth 事件触发引擎的嵌套深度（bufftrigger.go；只在事件循环上用）：行上的动作
	// 调到脚本、脚本又打出一次命中时，嵌套里的那一次不再枚举。
	triggerDepth int
}

// inBuffCmd 当前是否嵌套在命令驱动的 buff 触发里。
func (r *luaObjectRegistry) inBuffCmd() bool { return r.buffCmdDepth > 0 }

// inTrigger 当前是否嵌套在事件触发的动作里。
func (r *luaObjectRegistry) inTrigger() bool { return r.triggerDepth > 0 }

// register 登记一个对象，返回句柄（ID 由调用方在 combatMu 下取号）。
func (r *luaObjectRegistry) register(h script.Handle, obj script.Object) script.Handle {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.objs == nil {
		r.objs = map[uint64]script.Object{}
	}
	r.objs[h.ID] = obj
	return h
}

// lookup 按句柄取对象。
func (r *luaObjectRegistry) lookup(h script.Handle) (script.Object, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	obj, ok := r.objs[h.ID]
	return obj, ok && obj.Type() == int(h.Kind)
}

// remove 注销。
func (r *luaObjectRegistry) remove(h script.Handle) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.objs, h.ID)
}

// context 当前语境玩家句柄。
func (r *luaObjectRegistry) context() script.Handle {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.ctx
}

// setContext 设置语境玩家。
func (r *luaObjectRegistry) setContext(h script.Handle) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ctx = h
}

// nextID 取一个新号（与 aux 共用 Server.nextHandle；combatMu 下自增）。
func (s *Server) nextID() uint64 {
	s.combatMu.Lock()
	defer s.combatMu.Unlock()
	s.nextHandle++
	return s.nextHandle
}

// registerLuaObject 登记宿主侧对象（容器 / 物品）。owner 非 nil 时记进它的会话
// （下线时 releaseLuaObjects 整批注销，注册表只增不减）。
func (s *Server) registerLuaObject(owner *Player, kind script.Kind, helper script.Helper, obj script.Object) script.Handle {
	h := script.Handle{Kind: kind, Helper: helper, ID: s.nextID()}
	if withID, ok := obj.(interface{ setID(uint64) }); ok {
		withID.setID(h.ID)
	}
	s.luaObjs.register(h, obj)
	if owner != nil {
		owner.luaState().objects[h] = true
	}
	return h
}

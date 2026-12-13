package script

// api_npcduel.go NPC 对打面（nx_npc_*）：NPC 的对手可以是 NPC 也可以是玩家，
// 逻辑在 Go 里（fssoloworld/npcduel.go），谁打谁 / 互打由脚本配。
//
//	nx_npc_fight(attacker, target [, delay])       attacker 去打 target（NPC 或玩家）
//	nx_npc_fight_each(a, b [, delay])              互打：双方立刻互为对手
//	nx_npc_stop_fight(npc)                         停手脱战
//	nx_npc_target(npc)                             当前的对手（没有回空对象）
//
// delay（毫秒，可省）> 0＝过这么久才出手；等的这段不出手（索敌发现玩家的演出照做、
// 不被玩家的攻击抢走），再次下令覆盖上一条，nx_npc_stop_fight 撤销。
//
// 签名是本仓口径（官服原件没有对应 API：官服的 NPC 打 NPC 只靠模板 EnemyNpcRec
// 与 AI，见 docs/combat/NPC对打系统模型设计书.md）。官服已有的两个函数这次认
// NPC 对象，后端也在 NpcDuelHost 上：
//
//	nx_moveto(npc, x, y, z, orient)      NPC 跑到本场景的某点（api_ext_host.go fnMoveTo）
//	nx_destroy_self(npc)                 注销脚本建的 NPC 对象（api.go fnDestroy）

import (
	"math"

	lua "github.com/yuin/gopher-lua"
)

// NpcDuelHost NPC 对打与 NPC 脚本动作的宿主能力面。
type NpcDuelHost interface {
	// NpcFight attacker 去打 target（NPC 或玩家）。mutual＝互打：target 是 NPC 时
	// 双方立刻互为对手；否则 target 能打就在挨打时自己还手。delayMS > 0＝到点才出手。
	NpcFight(attacker, target Handle, mutual bool, delayMS int) bool
	// NpcStopFight npc 停手脱战（没有对手也是成功）。
	NpcStopFight(npc Handle) bool
	// NpcTarget npc 当前的对手（玩家或 NPC；没有 → NullHandle）。
	NpcTarget(npc Handle) Handle
	// NpcMoveTo npc 跑到本场景的某点。
	NpcMoveTo(npc Handle, x, y, z, orient float64) bool
	// NpcDestroy 注销脚本建的 NPC 运行时对象。
	NpcDestroy(npc Handle) bool
}

// npcDuelHost World 的对打能力面（没有 → 能力缺席留痕一次、返回 nil）。
func (vm *VM) npcDuelHost(want string) NpcDuelHost {
	host, ok := vm.world.(NpcDuelHost)
	if !ok {
		vm.absent(want, "NpcDuelHost")
		return nil
	}
	return host
}

// npcDelayMS 第 3 参的延时毫秒（可省＝立刻出手）；不是数字、负数按 0，超过上限按
// 上限（按 0 会让一条写错的指令变成「立刻出手」）。
func npcDelayMS(L *lua.LState) int {
	ms := argValue(L, 3).Number()
	if math.IsNaN(ms) || ms < 0 {
		return 0
	}
	return int(min(ms, npcDelayMaxMS))
}

// npcDelayMaxMS 延时出手的上限（10 分钟）。
const npcDelayMaxMS = 10 * 60 * 1000

// npcDuel pick 取两个对象句柄（都得是 NPC）与延时交给宿主。
func (vm *VM) npcDuel(want string, pick func(NpcDuelHost, Handle, Handle, int) bool) lua.LGFunction {
	return func(L *lua.LState) int {
		ok := false
		if host := vm.npcDuelHost(want); host != nil {
			a, aOK := toHandle(L, 1)
			b, bOK := toHandle(L, 2)
			if aOK && bOK && a.Kind == KindNPC && b.Kind == KindNPC {
				ok = pick(host, a, b, npcDelayMS(L))
			}
		}
		L.Push(lua.LBool(ok))
		return 1
	}
}

// registerNpcDuel 登记对打面（registerExt 调用）。
func (vm *VM) registerNpcDuel() {
	L := vm.l
	for name, fn := range map[string]lua.LGFunction{
		"nx_npc_fight":      vm.fnNpcFight,
		"nx_npc_fight_each": vm.npcDuel("nx_npc_fight_each", func(h NpcDuelHost, a, b Handle, delay int) bool { return h.NpcFight(a, b, true, delay) }),
		"nx_npc_stop_fight": vm.fnNpcStopFight,
		"nx_npc_target":     vm.fnNpcTarget,
	} {
		L.SetGlobal(name, L.NewFunction(vm.wrap(fn)))
	}
}

// fnNpcFight nx_npc_fight(attacker, target [, delay]) → bool。
func (vm *VM) fnNpcFight(L *lua.LState) int {
	ok := false
	if host := vm.npcDuelHost("nx_npc_fight"); host != nil {
		a, aOK := toHandle(L, 1)
		b, bOK := toHandle(L, 2)
		if aOK && bOK && a.Kind == KindNPC && (b.Kind == KindNPC || b.Kind == KindPlayer) {
			ok = host.NpcFight(a, b, false, npcDelayMS(L))
		}
	}
	L.Push(lua.LBool(ok))
	return 1
}

// fnNpcStopFight nx_npc_stop_fight(npc) → bool。
func (vm *VM) fnNpcStopFight(L *lua.LState) int {
	ok := false
	if host := vm.npcDuelHost("nx_npc_stop_fight"); host != nil {
		if h, valid := toHandle(L, 1); valid && h.Kind == KindNPC {
			ok = host.NpcStopFight(h)
		}
	}
	L.Push(lua.LBool(ok))
	return 1
}

// fnNpcTarget nx_npc_target(npc) → 对手句柄（没有回空对象）。
func (vm *VM) fnNpcTarget(L *lua.LState) int {
	target := NullHandle
	if host := vm.npcDuelHost("nx_npc_target"); host != nil {
		if h, valid := toHandle(L, 1); valid && h.Kind == KindNPC {
			target = host.NpcTarget(h)
		}
	}
	L.Push(toLua(L, Ref(target)))
	return 1
}

package fssoloworld

// itemuselua.go 物品 → Lua（黑金物品脚本契约，Res/lua/item）：功能包 LuaScript 列
// 指向的脚本里
//
//	can_use(item, target)   能不能用：返回 0＝不可用（受理前过；不读条不扣件）
//	on_use(item, target)    使用效果（官服注释：返回 0 成功 / 1 失败——语料里两种
//	                        写法都有，宿主不看返回值，只看脚本有没有自己扣件）
//
// 走到 Lua 的只有「Go 没有效果面」的物品：武学书 / 钱袋 / 扩容包 / 固定清单的礼盒
// 这些官服对齐过的类照旧走 Go 预检（itemclass.go 的类树分派优先）；类树没挂预检、或
// script 未登记时按数据形态也判不出的，再看 LuaScript 有没有 on_use。例外是条件
// 开包箱（item/box/<箱号>，luaItemKey）：Box 族预检见到它就让位。
//
// 扣件契约：宿主在效果之后扣 1 件（msg31 读条链同一条 consumeItemFrame）；脚本
// 自己 nx_inc_property(item, "Amount", -1) 扣过的，宿主不再扣（官服
// use_item_disappear 的写法）。on_use 的帧（nx_custom / nx_sysinfo / 技能 / buff）
// 收进读条尾段，排在扣件帧之前。
//
// 物品对象（itemobject.go）上的属性面：Amount / MaxAmount / ConfigID / ItemType /
// ViewID / Slot / CurrentUseNumber + 模板行属性 + 静态包列（Skill1 / TriggerTaskID /
// Para1… / Disappear …，itemdata.ColumnOf）。

import (
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/itemdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/script"
)

// itemLuaScript 物品的 Lua 脚本键（功能包 LuaScript 列；空＝没有）。
func itemLuaScript(def *itemdata.Definition) string {
	pack, ok := def.FuncPack()
	if !ok {
		return ""
	}
	return strings.TrimSpace(pack.LuaScript)
}

// boxScriptDir 条件开包脚本的目录键（item/box/<箱号>，tools/boxgen 按描述里的
// 条件分支生成，共用 box_runtime.lua）。
const boxScriptDir = "item/box/"

// luaItemKey 物品走 Lua 的脚本键（空＝没有脚本）：
//   - 条件开包脚本 item/box/<箱号> 优先——Box 族的固定清单 / 权重包表达不了
//     「按门派 / 性别 / 阶段分支」，脚本根里有这份的箱，开包让给脚本；
//   - 其次功能包 LuaScript 列（明写的优先于约定）；
//   - 最后属性修改包的约定键 item/propmodify/<PropName>（修为丹 / 易筋丹 /
//     凤血丹 / 汇气丹一族；itempropmodify.go）。
func (s *Server) luaItemKey(def *itemdata.Definition) string {
	if key := boxScriptDir + strings.ToLower(def.ID()); s.luaHasScript(key) {
		return key
	}
	if key := itemLuaScript(def); key != "" {
		return key
	}
	return s.luaPropModifyKey(def)
}

func (s *Server) luaHasScript(key string) bool {
	lua := s.combatLua()
	return lua != nil && lua.vm != nil && lua.vm.HasScript(key)
}

// planLuaItemUse Lua 使用预检：脚本有 on_use 才成立；can_use 返回 0 不成立。
func (s *Server) planLuaItemUse(pl *Player, item rolestate.BagItem, def *itemdata.Definition) (itemUsePlan, bool) {
	key := s.luaItemKey(def)
	if key == "" {
		return itemUsePlan{}, false
	}
	lua := s.combatLua()
	if lua == nil || lua.vm == nil || !lua.vm.HasScript(key) {
		return itemUsePlan{}, false
	}
	if strings.HasPrefix(key, propModifyScriptDir) {
		// 属性修改包一族（修为丹 / 易筋丹 / 凤血丹 / 汇气丹）：物品行使用条件与
		// 「当前修炼武学类型」门槛先过，不过带着文案键拒收（itempropmodify.go）。
		if pass, desc := s.propModifyGate(pl, def, key); !pass {
			return itemUsePlan{deny: desc}, false
		}
	}
	if fn := lua.vm.Function(key, "can_use"); fn != nil {
		if ok := s.luaItemScriptAllow(fn, s.luaBagItemHandleBySeq(pl, item.Seq), pl); !ok {
			s.trace("item use: %s 脚本 can_use 拒绝 client=%d", item.ConfigID, pl.Conn1)
			return itemUsePlan{}, false
		}
	}
	if lua.vm.Function(key, "on_use") == nil {
		return itemUsePlan{}, false
	}
	return itemUsePlan{lua: key}, true
}

// luaItemScriptAllow 跑 can_use(item, player)：返回 0＝拒。
func (s *Server) luaItemScriptAllow(fn *script.Func, item script.Handle, pl *Player) bool {
	prev := s.luaObjs.context()
	s.luaObjs.setContext(playerHandle(pl))
	defer s.luaObjs.setContext(prev)
	out, err := fn.Call(script.Ref(item), script.Ref(playerHandle(pl)))
	return err == nil && (len(out) == 0 || out[0].IntValue() != 0)
}

// luaBagItemHandleBySeq 按 Seq 取背包行句柄（没有行＝空句柄）。
func (s *Server) luaBagItemHandleBySeq(pl *Player, seq int64) script.Handle {
	for i := range pl.roleState.BagItems {
		if pl.roleState.BagItems[i].Seq == seq {
			return s.luaBagItemHandle(pl, i)
		}
	}
	return script.NullHandle
}

// luaItemUseAtFinish 脚本物品带读条时的读条结束段：返回 nil＝不是这种情形（调用方
// 照常在受理时落定——只剩瞬时使用）。非 nil 时受理处不跑效果、不扣件、不起冷却、不绑，
// 读条结束（finishItemUse）再跑：（属性修改包脚本先按此刻的状态复核，itempropmodify.go
// propModifyRecheck——读条期间修炼位换了 / 灌满了的作废并回文案）on_use 效果帧 →
// 使用绑定（效果落定即绑，同步帧排在扣件帧之前）→ 冷却行 → 扣件（脚本自扣过的不再扣）；
// on_use 跑不起来或出错且没扣件 → 整次作废（不发效果帧、不扣件、不起冷却、不绑）。读条
// 中途走动 / 腾空打断（itemuse.go interruptItemUse）时这一段不跑，同样作废。连续使用
// （count > 1）时一件一条读条流，这里只管这一件——没扣件就不会接下一件（finishItemUse）。
func (s *Server) luaItemUseAtFinish(pl *Player, item rolestate.BagItem, plan *itemUsePlan,
	readBar bool, category, coolDownMS int, nowMS int64) func() [][]byte {
	if plan.lua == "" || !readBar {
		return nil
	}
	return func() [][]byte {
		if strings.HasPrefix(plan.lua, propModifyScriptDir) {
			// 读条期间状态可能变了：受理时的门槛与脚本 can_use 按读条结束时的状态再过
			// 一遍，不过＝作废（不扣件、不起冷却），文案照发。
			if pass, frames := s.propModifyRecheck(pl, item, plan.lua); !pass {
				s.trace("item use: %s 读条结束时条件已不满足，本次使用作废（不扣件）client=%d", item.ConfigID, pl.Conn1)
				return frames
			}
		}
		b := newFrameBuilder(pl)
		s.applyLuaItemUse(pl, item, plan, b)
		if plan.skipUse {
			s.trace("item use: %s 脚本 on_use 未生效，本次使用作废（不扣件）client=%d", item.ConfigID, pl.Conn1)
			return nil
		}
		out := b.frames
		out = append(out, s.bindUseCommittedBySeq(pl, item.Seq)...)
		if category > 0 && coolDownMS > 0 {
			out = append(out, s.startItemCooldown(pl, category, coolDownMS, nowMS)...)
		}
		if !plan.luaConsumed {
			out = append(out, s.consumeItemBySeq(pl, item.Seq)...)
		}
		s.sendRoleSave(pl)
		return out
	}
}

// consumeItemBySeq 按 Seq 重定位背包行再扣 1 件（读条期间行下标可能变了：任务奖励
// 入包、GM 发物都会挪行；受理时记的 index 不能用到读条结束）。行已不在＝不扣。
func (s *Server) consumeItemBySeq(pl *Player, seq int64) [][]byte {
	if i := bagRowBySeq(&pl.roleState, seq); i >= 0 {
		row := &pl.roleState.BagItems[i]
		return s.consumeItemCountFrame(pl, i, int32(entergen.BagViewOf(row.ViewID)), int32(row.Slot), 1)
	}
	s.trace("item use: 读条结束扣件时行（seq=%d）已不在背包 client=%d", seq, pl.Conn1)
	return nil
}

// applyLuaItemUse 跑 on_use：帧收进本批（排在扣件帧之前）；脚本自己扣了件的
// 记 plan.luaConsumed，宿主不再扣。钩子跑不起来（脚本在预检后被禁用）或跑出错
// 且没扣件 → plan.skipUse：整次使用作废（不读条、不扣件——不能让玩家白吃一件）。
// 本仓自写的两族脚本（条件开包 item/box/*、属性修改包 item/propmodify/*）约定
// 返回非 0＝没生效（读条期间背包满 / 无命中分支 / 修炼位满了），同样作废不扣件
// ——不能靠 error() 拒收，否则 VM 会把脚本永久禁用。
func (s *Server) applyLuaItemUse(pl *Player, item rolestate.BagItem, plan *itemUsePlan, b *frameBuilder) {
	lua := s.combatLua()
	if lua == nil || lua.vm == nil {
		plan.skipUse = true
		return
	}
	fn := lua.vm.Function(plan.lua, "on_use")
	if fn == nil {
		plan.skipUse = true
		return
	}
	h := s.luaBagItemHandleBySeq(pl, item.Seq)
	before := s.luaItemAmount(pl, item.Seq)
	var hookErr error
	boxRefused := false
	b.frames = append(b.frames, s.collectFrames(pl, func() {
		prev := s.luaObjs.context()
		s.luaObjs.setContext(playerHandle(pl))
		defer s.luaObjs.setContext(prev)
		// 钩子里的宿主接口可以把发帧登记成后手（luacultivation.go luaPostHook）：登记口
		// 只在这次脚本调用期间开着，调用一返回（出错、宿主函数 panic 展开也一样）就
		// 关上并把登记的办掉——状态已经改了，帧照发，客户端不能停在旧状态；也不能让
		// 登记口开着漏到别的钩子里去。
		pl.luaState().postOpen = true
		defer s.runLuaPostHooks(pl)
		out, err := fn.Call(script.Ref(h), script.Ref(playerHandle(pl)))
		if err != nil {
			hookErr = err
			s.trace("item use: %s 脚本 on_use 出错 client=%d: %v", item.ConfigID, pl.Conn1, err)
			return
		}
		if (strings.HasPrefix(plan.lua, boxScriptDir) || strings.HasPrefix(plan.lua, propModifyScriptDir)) &&
			len(out) > 0 && out[0].IntValue() != 0 {
			boxRefused = true
		}
	})...)
	after := s.luaItemAmount(pl, item.Seq)
	plan.luaConsumed = after < before
	if (hookErr != nil || boxRefused) && !plan.luaConsumed {
		plan.skipUse = true
	}
	if plan.luaConsumed {
		s.trace("item use: %s 脚本自扣 %d 件 client=%d", item.ConfigID, before-after, pl.Conn1)
	}
}

// luaItemAmount 背包行当前件数（行已不在＝0）。
func (s *Server) luaItemAmount(pl *Player, seq int64) int {
	for i := range pl.roleState.BagItems {
		if pl.roleState.BagItems[i].Seq == seq {
			return pl.roleState.BagItems[i].Amount
		}
	}
	return 0
}

// luaItemCanUse nx_canuse(item, target)：模板在目录、件数为正；脚本 can_use 返回 0
// 才拒。
func (s *Server) luaItemCanUse(pl *Player, it *itemObject) bool {
	if _, ok := s.itemCatalogOf().Lookup(it.configID); !ok || it.amount() <= 0 {
		return false
	}
	def, ok := it.definition()
	if !ok {
		return true
	}
	key := s.luaItemKey(def)
	if key == "" {
		return true
	}
	lua := s.combatLua()
	if lua == nil || lua.vm == nil || !lua.vm.HasScript(key) {
		return true
	}
	if fn := lua.vm.Function(key, "can_use"); fn != nil {
		return s.luaItemScriptAllow(fn, script.Handle{Kind: script.KindItem, ID: it.id}, pl)
	}
	return true
}

// setAmount 写物品件数：少＝扣件（减堆三元组 / 删行对）；多＝加件（入包三元
// 组）；0＝删行。新建未放置的物品只改模板件数。
func (o *itemObject) setAmount(n int) bool {
	if !o.placed {
		if n < 0 {
			return false
		}
		o.amountNew = n
		return true
	}
	row := o.bagRow()
	if row == nil || n < 0 {
		return false
	}
	index := -1
	for i := range o.pl.roleState.BagItems {
		if o.pl.roleState.BagItems[i].Seq == o.seq {
			index = i
			break
		}
	}
	if index < 0 {
		return false
	}
	cur := o.pl.roleState.BagItems[index].Amount
	if n < cur {
		if frames := o.s.consumeItemCountFrame(o.pl, index, int32(entergen.BagViewOf(o.pl.roleState.BagItems[index].ViewID)), int32(row.Slot), cur-n); len(frames) > 0 {
			o.s.sendFrames(o.pl, frames)
		}
		return true
	}
	if n > cur {
		return o.s.grantItemUnits(o.pl, o.configID, n-cur, "lua item amount", func(granted rolestate.BagItem, _ string) {
			if push, err := entergen.BagItemPushFrames(granted); err == nil {
				o.s.sendFrames(o.pl, push)
			}
		})
	}
	return true
}

// setID 注册后回填句柄号（registerLuaObject 调）。
func (o *itemObject) setID(id uint64) { o.id = id }

// ---- nx_use_skill_to_target ----

// UseSkillToTarget 让 self 对 target 施放技能（m270 技能道具链同一条受理：坐标
// 取玩家服务端位置；带目标时把目标的 wire 身份填进 cast）。skill 是技能辅助
// 对象（nx_create_from_config / 技能容器里的）。
func (w *combatWorld) UseSkillToTarget(self, skill, target script.Handle) bool {
	s := w.s
	pl := w.playerOf(self)
	if pl == nil {
		return false
	}
	aux := s.auxByHandle(skill.ID)
	if aux == nil || aux.kind != script.HelperSkill {
		return false
	}
	def := aux.def
	pos := pl.roleState.Position
	cast := skillCast{skill: def.ID, item: true, x: float32(pos[0]), y: float32(pos[1]), z: float32(pos[2]),
		orient: float32(pos[3])}
	if target.Kind == script.KindNPC {
		if f := s.fighterByHandle(target.ID); f != nil {
			cast.targetID, cast.targetOwner, cast.hasTarget = f.spawn.ObjectID, f.spawn.OwnerID, true
		}
	}
	frames, followUp := s.planSkillCast(pl, def, cast)
	if len(frames) > 0 {
		s.sendFrames(pl, frames)
	}
	if followUp != nil {
		followUp()
	}
	return true
}

var _ script.SkillCaster = (*combatWorld)(nil)

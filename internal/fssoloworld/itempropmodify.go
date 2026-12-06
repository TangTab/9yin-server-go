package fssoloworld

// itempropmodify.go 属性修改包道具（tool_item 行 PropModifyPack →
// item_prop_modify_static [PropName, PropValue]）走物品脚本：官服是引擎直接给
// 目标属性加值，本服按 PropName 约定脚本键，效果写在脚本里（用户 2026-12-06
// 「添加各种雪莲果 / 易筋丹 / 凤血丹 / 汇气丹的使用（Lua）」）。
//
//	item/propmodify/faculty       修为（雪莲果——本数据里叫修为丹 additem_00xx）
//	item/propmodify/curfillvalue  当前修炼武学的修炼度（易筋丹 / 凤血丹）
//	item/propmodify/addzhenqi     当前修炼经脉的真气（汇气丹 / 真气丹）
//
// 数值不写死：脚本读 nx_query_property(item, "PropValue")。脚本根里没有这份
// 脚本的 PropName 照旧没有效果面（受理处拒收）。
//
// 受理前两道门（都在 planLuaItemUse 的这一条路由上，过了才跑脚本 can_use）：
//   - 物品行 UseCondition 里求得了且不满足的部分（itemUseGate，buff 物品同口径）；
//   - 修炼度一族另认场景函数门 Func 106「当前修炼武学类型＝Para2」：凤血丹
//     （115988 Para2=2）与带条件的混元易筋丹（公式里 & 了 118441）要求当前修炼
//     的是招式，不是就拒（m1 [1,"1223"]）。公式经 & / | 组合出来的要求见
//     facultyKindRequired；别的函数、带括号的公式求不了 → 不限（不拦）。
//
// 带读条的（三族里七十多件有 PrepareTime）：读条结束时按那一刻的状态把这两道门与
// 脚本 can_use 再过一遍（propModifyRecheck，itemuselua.go luaItemUseAtFinish）——
// 受理时是招式、读条期间换成了内功书的话，on_use 落的是换过之后的那一个。

import (
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/condrule"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/itemdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// propModifyScriptDir 属性修改包脚本的目录键（item/propmodify/<PropName 小写>）。
const propModifyScriptDir = "item/propmodify/"

// propModifyScriptCurFillValue 修炼度一族的脚本键（「当前修炼武学类型」门槛只对它）。
const propModifyScriptCurFillValue = propModifyScriptDir + "curfillvalue"

// luaPropModifyKey 属性修改包的脚本键（行不带该包、PropName 空、脚本根里没有这份
// 脚本 → 空串）。
func (s *Server) luaPropModifyKey(def *itemdata.Definition) string {
	pack, ok := def.PropModify()
	if !ok || pack.PropName == "" {
		return ""
	}
	key := propModifyScriptDir + strings.ToLower(pack.PropName)
	if !s.luaHasScript(key) {
		return ""
	}
	return key
}

// propModifyGate 属性修改包路由的受理前门槛：过＝(true, "")；不过＝(false, 文案键)。
func (s *Server) propModifyGate(pl *Player, def *itemdata.Definition, key string) (bool, string) {
	if pass, desc := s.itemUseGate(pl, def); !pass {
		return false, desc
	}
	if key != propModifyScriptCurFillValue {
		return true, ""
	}
	required := s.facultyKindRequired(def.Int("UseCondition"))
	actual := s.facultyTargetKind(&pl.roleState)
	if required != 0 && actual != 0 && actual != required {
		s.trace("item use: %s 要求当前修炼武学类型＝%d，现在是 %d client=%d", def.ID(), required, actual, pl.Conn1)
		return false, tipsItemConditionFail
	}
	return true, ""
}

// propModifyRecheck 属性修改包脚本带读条时、读条结束的复核：受理时的两道门槛与脚本
// can_use 按此刻的状态再过一遍（读条那几十秒里修炼位可能换成了别的武学、灌满了、
// 经脉修炼位可能撤了）。过＝(true, nil)；不过＝(false, 要发的帧)——整次作废（不扣件、
// 不起冷却），帧是门槛文案或脚本 can_use 自己发的提示（没有就是 nil）。
func (s *Server) propModifyRecheck(pl *Player, item rolestate.BagItem, key string) (bool, [][]byte) {
	def, ok := s.itemCatalogOf().Definition(item.ConfigID)
	if !ok {
		return true, nil
	}
	if pass, desc := s.propModifyGate(pl, def, key); !pass {
		b := newFrameBuilder(pl)
		b.custom(1, entergen.CustomInt(1), entergen.CustomString(desc))
		return false, b.frames
	}
	lua := s.combatLua()
	if lua == nil || lua.vm == nil {
		return true, nil
	}
	fn := lua.vm.Function(key, "can_use")
	if fn == nil {
		return true, nil
	}
	allowed := false
	// can_use 里的提示（nx_sysinfo）收进返回的帧，排在读条结束段（m26 → 解锁）之后。
	frames := s.collectFrames(pl, func() {
		allowed = s.luaItemScriptAllow(fn, s.luaBagItemHandleBySeq(pl, item.Seq), pl)
	})
	if allowed {
		return true, nil
	}
	s.trace("item use: %s 读条结束时脚本 can_use 拒绝 client=%d", item.ConfigID, pl.Conn1)
	return false, frames
}

// facultyKindRequired 使用条件对「当前修炼武学类型」的要求：0 不限 / 1 内功 /
// 2 招式。只认场景函数门 Func 106（Para2＝类型）与它经不带括号的公式组合出来的：
// & 支里有要求就取那个（支间冲突按招式——数据里没有这种写法）；| 支要每一支都
// 要求同一类型才算。别的函数、别的类型、带括号的公式、条件表缺席 → 不限。
func (s *Server) facultyKindRequired(cond int) int {
	if cond <= 0 {
		return 0
	}
	s.equipCatalogOf()
	if condEvalCached == nil {
		return 0
	}
	return facultyKindOf(condEvalCached, strconv.Itoa(cond), 0)
}

// facultyKindOf 一个条件（场景函数门或公式）对当前修炼武学类型的要求。
func facultyKindOf(e *condrule.Evaluator, id string, depth int) int {
	if depth > 16 {
		return 0
	}
	if funcID, arg, ok := e.SceneFunc(id); ok {
		if funcID != "106" {
			return 0
		}
		switch strings.TrimSpace(arg) {
		case "1":
			return 1
		case "2":
			return 2
		}
		return 0
	}
	formula, ok := e.Formula(id)
	if !ok || strings.ContainsAny(formula, "()") {
		return 0
	}
	kind, first := 0, true
	for _, alt := range strings.Split(formula, "|") {
		altKind := 0
		for _, leaf := range strings.Split(alt, "&") {
			leaf = strings.TrimSpace(leaf)
			if leaf == "" {
				continue
			}
			if k := facultyKindOf(e, leaf, depth+1); k > altKind {
				altKind = k
			}
		}
		if first {
			kind, first = altKind, false
			continue
		}
		if kind != altKind {
			return 0 // 各支要求不一致（含某一支不限）：不限
		}
	}
	return kind
}

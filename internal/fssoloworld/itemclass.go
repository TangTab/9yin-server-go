package fssoloworld

// itemclass.go 按类分派（九阴逻辑类树 logic_class.xml，internal/logicclass）：
// 行为处理挂在族上，取用时沿 script 的继承链找最近登记的处理——族上挂一次
// 全族生效（BossNpc 继承 AttackNpc 的战斗判定、SkillPage 继承 LearnBook 的
// 使用预检），族上没挂的落缺省。类树缺席（数据根没有 logic_class.xml）或
// script 未登记时按原字符串 / 数据形态判定回落，行为不变。
//
// 新增一类物品的行为＝在类树里把它挂到对应族下（数据改动，不改代码）；
// internal/logicclass 的一致性测试会在新数据的 script 没登记时先红。

import (
	"strings"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/itemdata"
	"github.com/lizhanyin/9yin-server-go/internal/logicclass"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
)

// logicTreeOf 类树来源（进程级缓存；测试可换）。
var logicTreeOf = logicclass.Resolve

// traceLogicClass 启动期记一笔类树来源。类树缺席或解不动时按类分派整套回落
// 原判定——行为不坏，但要看得见是哪一种。
func (s *Server) traceLogicClass() {
	if tree := logicTreeOf(); tree != nil {
		s.trace("logic class: 类树 %s（%d 类，根 %v）", tree.Source(), tree.Len(), tree.Roots())
		return
	}
	if err := logicclass.ResolveError(); err != nil {
		s.trace("logic class: 类树解析失败，按类分派回落数据形态判定: %v", err)
		return
	}
	s.trace("logic class: 数据根无 logic_class.xml，按类分派回落数据形态判定")
}

// classIsA script 是否属于 ancestor 族：类树在、script 与族都已登记 → 类树
// （不分大小写）；否则 legacy（原字符串判定）。族本身不在树里也回落——类树
// 被手改缺了 AttackNpc 时，不能让「少一个类」变成整族 NPC 不可攻击。
func classIsA(script, ancestor string, legacy func(string) bool) bool {
	script = strings.TrimSpace(script)
	if tree := logicTreeOf(); tree != nil && tree.Has(script) && tree.Has(ancestor) {
		return tree.IsA(script, ancestor)
	}
	return legacy(script)
}

// classPath script 的继承链（自身→根，"SkillPage/LearnBook/item"）——诊断用；
// 类树缺席或未登记时就是 script 本身。
func classPath(script string) string {
	if tree := logicTreeOf(); tree != nil {
		if chain := tree.Chain(script); chain != nil {
			return strings.Join(chain, "/")
		}
	}
	return script
}

// ---- NPC 战斗类 ----

// combatClass 可进入战斗的 NPC 逻辑类：AttackNpc 族（含 BossNpc 与并入的
// 守宝 / 世界首领等）。判据只有一处——npcfeed.IsCombatScript，注册闸门与
// 巡逻互斥同用；类树缺席或缺族时那边按原两个字面量回落。
func combatClass(scriptClass string) bool {
	return npcfeed.IsCombatScript(scriptClass)
}

// ---- 物品使用效果预检 ----

// itemUsePlanner 一个类的使用效果预检：给出读条结束时落定的效果；不成立 false。
type itemUsePlanner func(s *Server, pl *Player, def *itemdata.Definition) (itemUsePlan, bool)

// itemUsePlannerClasses 效果预检挂的类（类树里的族名）：顺序即挂载序。
//
// ⚠️ 必挂的类在类树里缺任何一个，处理表整套作废、回落数据形态判定（itemUseRegistry）。
// 后加的类标 optional：类树里没有它时只是这一类走不到族上预检——planItemUse 见
// script 未登记就按数据形态回落（planItemUseByData 里有它的兜底）——不作废整张
// 表。旧部署根的 Res/logic_class.xml 没跟上代码时，别把已对齐官服的几族一起拖回
// 数据形态（礼盒在数据形态下是拒收的）。
var itemUsePlannerClasses = []struct {
	class   string
	planner itemUsePlanner
	// optional 类树里可以没有（缺了只影响这一类）。
	optional bool
}{
	{"LearnBook", planLearnBookItems, false}, // SkillBook / SkillPage / SkillScroll：学会目标
	{"CapitalItem", planCapitalItems, false}, // 钱袋：碎银入账
	{"BagExpand", planBagExpandItems, false}, // Bag：背包扩容
	{"Box", planBoxItems, false},             // BoxItem / CompensateItem：开包发物（itembox 配置；itembox.go）
	{"XueWeiItem", planXueWeiItems, true},    // 灵枢遗策 / 穴位-N：打通穴位 / 升融汇重（itemxuewei.go）
	{"CardItem", planCardItems, true},        // 风物志卡牌道具：使用＝获得对应风物志（card.go）
	{"PointItem", planVipItems, true},        // 名俊卡（CardType 0/2/3）：江湖名俊续期（vip.go）
	{"VipItem", planVipItems, true},          // VIP 道具（VipAddDays）：江湖名俊续期（vip.go）
}

// itemUsePartialFaceClasses 预检只管族里一种物品的族：预检不成立（金券不是名俊卡、
// 对不上卡号的卡牌道具）时这一族没有别的 Go 效果面，planItemUse 接着看显式 buff 列与
// 物品脚本。其余族预检不成立就是整件不受理（书全学会了、开包配置不可用）。
var itemUsePartialFaceClasses = []string{"CardItem", "PointItem", "VipItem"}

var (
	itemUseOnce   sync.Once
	itemUsePlans  *logicclass.Registry[itemUsePlanner]
	itemUseMiss   []string // 类树里没有的必挂族（数据与代码脱节）：首次使用时 trace 一次
	itemUseTraced bool
)

// itemUseRegistry 效果预检处理表（进程级，挂在类树的族上）。类树缺席、或类树
// 缺任一必挂的族 → nil：此时整套回落数据形态判定（不半套生效——半套会把缺族
// 那一边的物品整族拒收）。
func itemUseRegistry() *logicclass.Registry[itemUsePlanner] {
	itemUseOnce.Do(func() {
		tree := logicTreeOf()
		if tree == nil {
			return
		}
		reg := logicclass.NewRegistry[itemUsePlanner](tree)
		for _, entry := range itemUsePlannerClasses {
			if err := reg.On(entry.class, entry.planner); err != nil && !entry.optional {
				itemUseMiss = append(itemUseMiss, entry.class)
			}
		}
		if len(itemUseMiss) > 0 {
			return
		}
		itemUsePlans = reg
	})
	return itemUsePlans
}

// resetItemUseRegistry 清处理表（测试缝：换了类树后强制重建）。
func resetItemUseRegistry() {
	itemUseOnce = sync.Once{}
	itemUsePlans, itemUseMiss, itemUseTraced = nil, nil, false
}

// traceItemUseMiss 类树缺族时提示一次（行为：整套回落数据形态判定）。
func (s *Server) traceItemUseMiss() {
	if itemUseTraced || len(itemUseMiss) == 0 {
		return
	}
	itemUseTraced = true
	s.trace("logic class: 类树 %s 缺族 %v，物品使用预检整套回落数据形态判定（类树与代码脱节）",
		logicTreeOf().Source(), itemUseMiss)
}

// planLearnBookItems 武学书族：学习包目标里有可生效的（招式 / 内功 / 轻功）才成立。
func planLearnBookItems(s *Server, pl *Player, def *itemdata.Definition) (itemUsePlan, bool) {
	targets := def.LearnTargets()
	if len(targets) == 0 {
		return itemUsePlan{}, false
	}
	return s.planLearnSkill(pl, def, targets)
}

// planCapitalItems 钱袋：碎银币种（CapitalType=1）且面值 > 0。
func planCapitalItems(s *Server, pl *Player, def *itemdata.Definition) (itemUsePlan, bool) {
	if def.Int("CapitalType") != capitalTypeSilver {
		return itemUsePlan{}, false
	}
	value := def.Int("CapitalValue")
	if value <= 0 {
		return itemUsePlan{}, false
	}
	return itemUsePlan{capital: int64(value)}, true
}

// planBagExpandItems 扩容包（无功能包瞬时生效）：扩哪页＝包行 ViewID；扩展格
// 满且无同包锚点可叠加 → 不可生效（防扣件白吃）。
func planBagExpandItems(s *Server, pl *Player, def *itemdata.Definition) (itemUsePlan, bool) {
	if s.bagPackBoostOf(def) <= 0 {
		return itemUsePlan{}, false
	}
	if page := bagPackPageOf(def); s.bagAnchorFeasible(pl, def, page) {
		return itemUsePlan{bagExpand: page}, true
	}
	return itemUsePlan{}, false
}

// planItemUseByData 类树缺席 / script 未登记时的效果预检：按模板行数据形态
// 判定（原口径，顺序：穴位道具 → 学习包 → 钱袋 → 扩容包 → 风物志卡牌 → 名俊卡
// / VIP 道具 → 显式 buff 列）。别的效果面成立时显式 buff 列叠加进去（与类树路径同）。
func (s *Server) planItemUseByData(pl *Player, def *itemdata.Definition) (itemUsePlan, bool) {
	plan, ok := s.planItemUseByDataFace(pl, def)
	if ok {
		s.mergeItemBuffs(pl, def, &plan)
	}
	return plan, ok
}

func (s *Server) planItemUseByDataFace(pl *Player, def *itemdata.Definition) (itemUsePlan, bool) {
	if def.Script() == scriptXueWeiItem {
		return planXueWeiItems(s, pl, def)
	}
	if targets := def.LearnTargets(); len(targets) > 0 {
		return s.planLearnSkill(pl, def, targets)
	}
	if plan, ok := planCapitalItems(s, pl, def); ok && def.Script() == scriptCapitalItem {
		return plan, true
	}
	if plan, ok := planBagExpandItems(s, pl, def); ok {
		return plan, true
	}
	if plan, ok := planCardItems(s, pl, def); ok {
		return plan, true
	}
	if plan, ok := planVipItems(s, pl, def); ok || plan.deny != "" {
		return plan, ok // 门槛不过：带着文案键拒收，不再往下看
	}
	return s.planBuffItems(pl, def)
}

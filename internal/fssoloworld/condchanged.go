package fssoloworld

// condchanged.go 条件变更索引与合并刷新。
//
// 接取闸放不放、提交闸拦不拦、身份激活不激活，都看玩家状态；状态一变，这些结论
// 可能翻。各变更点报一句「哪些取值来源变了」（condChanged），这里合并去抖，到点
// 只重判用到这些来源的条件——按条件号索引走，不做全量重算：
//
//	来源键   属性比较 prop:<属性名> ｜ 记录类 rec:<表 / 容器名>（与 condrule 的
//	          读法同词：ToolBox、NeiGongContainer、Repute_Record、Task_Completed…）
//	          ｜ 函数门 func:<号> ｜ 时间窗 time ｜ 任意 *（来源不明：全量）
//	索引     来源键 → 直接条件号（任务 AcceptLimit / SubmitLimit 引用的那一层）
//	刷新     只重判「有任务的门槛落在受影响条件号上」的 NPC 的任务标记；提交条件
//	          落在受影响条件号上的自动提交任务补交；身份线（originrule.go）
//
// 没有变更点可挂的来源（时间窗）与漏挂的，由任务生命周期扫每分钟的全量兜底
// （taskLifeTick）收口。任务自身的事件（接取 / 完成 / 放弃）走任务簇里的全量
// 标记刷新，不经过这里。

import (
	"slices"
	"sync"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/condrule"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
	"github.com/lizhanyin/9yin-server-go/internal/taskdata"
)

// 取值来源键的固定部分（拼法见 condSrcProp / condSrcRec / condSrcFunc）。
const (
	// condSrcAny 来源不明（或任务完成位这类不走求值器的门槛变了）：全量重判。
	condSrcAny = "*"
	// condSrcTime 时间窗条件（日期段 / 时刻段 / 星期段）。
	condSrcTime = "time"
	// condSrcRepute 声望记录：Repute_Record 的数值与等级，也是接取闸的声望门槛
	// （主表 AcceptReputationLimit）与进度声望门槛读的那张表。
	condSrcRepute = "rec:Repute_Record"
	// condSrcVip 名俊状态：VipStatus 属性比较，也是接取闸的名俊门槛（主表 NeedVip）。
	condSrcVip = "prop:VipStatus"
	// condGateRepute / condGateVip 「虚拟条件号」：声望 / 名俊两道接取门槛不走求值器，
	// 索引里各记一个号，任务是否用到它只看自己有没有写那一列。
	condGateRepute = "#repute"
	condGateVip    = "#vip"
	// condGateSchool 拜师任务的专闸（主表 EnterSchool：已有门派不能再拜，school.go）：
	// 看的是 School / NewSchool 两个属性，同样记一个虚拟条件号。
	condGateSchool = "#school"
)

// condChangedDelay 去抖窗口：窗口内的多次变更合成一次刷新（连着完成任务、连着
// 学技能时每个变更点各报一次）。
var condChangedDelay = rule.Duration("World", "CondChangedDelay", "MS", 700*time.Millisecond, "条件变更的去抖窗口：窗口内的多次变更合成一次刷新")

func condSrcProp(name string) string { return "prop:" + name }
func condSrcRec(table string) string { return "rec:" + table }
func condSrcFunc(id string) string   { return "func:" + id }

// condIndex 条件号索引：来源键 → 直接条件号。由求值器建一次、按目录缓存；只收
// 求值器认得的读法（求不了的叶子来源不明，也不可能在运行期翻）。
type condIndex struct {
	bySource map[string]map[string]bool
}

var (
	condIndexMu  sync.Mutex
	condIndexCat *taskdata.Catalog
	condIndexVal *condIndex
)

// condIndexOf 任务目录的条件号索引（接取与提交条件；目录换了重建）。
func (s *Server) condIndexOf(catalog *taskdata.Catalog) *condIndex {
	if catalog == nil {
		return nil
	}
	evaluator := s.taskGateEvaluator(catalog)
	condIndexMu.Lock()
	defer condIndexMu.Unlock()
	if condIndexCat == catalog {
		return condIndexVal
	}
	condIndexCat, condIndexVal = catalog, buildCondIndex(evaluator, catalog.AcceptLimitIDs())
	return condIndexVal
}

// dropCondIndex 测试用：丢掉按目录指针缓存的条件号索引（同 dropGateEvaluator 的理由：
// 夹具目录的地址会被下一个用例的新目录复用）。
func dropCondIndex() {
	condIndexMu.Lock()
	condIndexCat, condIndexVal = nil, nil
	condIndexMu.Unlock()
}

// buildCondIndex 给一批直接条件号建索引：逐号展开闭包，每个叶子按类型归到来源键。
func buildCondIndex(evaluator *condrule.Evaluator, direct []string) *condIndex {
	index := &condIndex{bySource: make(map[string]map[string]bool)}
	if evaluator == nil {
		return index
	}
	// 叶子的来源只归一次类；同一个叶子被几个直接条件号共用时，每个号都要记到它的来源下。
	sources := make(map[string][]string, len(direct))
	for _, id := range direct {
		for _, leafID := range evaluator.Leaves(id) {
			srcs, done := sources[leafID]
			if !done {
				if leaf, ok := evaluator.Leaf(leafID); ok {
					srcs = condLeafSources(leaf)
				}
				sources[leafID] = srcs
			}
			for _, src := range srcs {
				set := index.bySource[src]
				if set == nil {
					set = make(map[string]bool)
					index.bySource[src] = set
				}
				set[id] = true
			}
		}
	}
	return index
}

// condLeafSources 一个叶子条件读哪些来源（类型号同 condrule：1 属性比较、19 函数门、
// 21/22/23 时间窗；其余带表名的记录类——容器 / 记录行 / 位图，读得了读不了都按
// 表名记）。
func condLeafSources(leaf condrule.Leaf) []string {
	switch leaf.Type {
	case "1":
		if leaf.Name != "" {
			return []string{condSrcProp(leaf.Name)}
		}
	case "19":
		if leaf.Para[0] != "" {
			return []string{condSrcFunc(leaf.Para[0])}
		}
	case "21", "22", "23":
		return []string{condSrcTime}
	}
	if leaf.Name != "" {
		return []string{condSrcRec(leaf.Name)}
	}
	return nil
}

// affected 这一窗里变了哪些直接条件号（条件号索引查表）。返回 nil＝全量重判（来源
// 不明，或带了 *）。声望 / 名俊两道不走求值器的门槛各记一个虚拟条件号。
func (index *condIndex) affected(sources map[string]bool) map[string]bool {
	if sources[condSrcAny] || index == nil {
		return nil
	}
	var affected map[string]bool
	add := func(id string) {
		if affected == nil {
			affected = make(map[string]bool)
		}
		affected[id] = true
	}
	for src := range sources {
		for id := range index.bySource[src] {
			add(id)
		}
	}
	if sources[condSrcRepute] {
		add(condGateRepute)
	}
	if sources[condSrcVip] {
		add(condGateVip)
	}
	if sources[condSrcProp("School")] || sources[condSrcProp("NewSchool")] {
		add(condGateSchool)
	}
	return affected
}

// condListTouches 条件号列表里有没有落在受影响集合里的（nil 集＝都不算）。
func condListTouches(ids []string, affected map[string]bool) bool {
	for _, id := range ids {
		if affected[id] {
			return true
		}
	}
	return false
}

// npcTaskTouches 任务的接取门槛（条件号 + 声望 / 名俊 / 拜师三道虚拟号）是否落在
// 受影响集合里。
func npcTaskTouches(task taskdata.Task, affected map[string]bool) bool {
	return condListTouches(task.AcceptLimits, affected) ||
		affected[condGateRepute] && len(task.ReputeLimits) > 0 ||
		affected[condGateVip] && task.NeedVip ||
		affected[condGateSchool] && task.EnterSchool
}

// npcTouchedNPC 绑定到这个 NPC 的任务里，有没有哪个的接取门槛落在受影响集合里。
// 没有的 NPC 可接标记不会变，条件变更刷新跳过它。
func npcTouchedNPC(catalog *taskdata.Catalog, configID string, affected map[string]bool) bool {
	for _, task := range catalog.TasksForNPC(configID) {
		if npcTaskTouches(task, affected) || task.Repeatable() {
			return true // 可重复任务还会随时间到了再放出（taskrepeat.go）：定时扫要重判它
		}
	}
	return false
}

// condChanged 条件取值可能变了：sources＝变了哪些来源（condSrc* 拼的键；拿不准
// 给 condSrcAny）。窗口内的多次报数合并成一次刷新（condRefresh）。
func (s *Server) condChanged(pl *Player, sources ...string) {
	if pl == nil || !pl.haveRoleState || len(sources) == 0 {
		return
	}
	pl.npcMu.Lock()
	if pl.condSrcs == nil {
		pl.condSrcs = make(map[string]bool, len(sources))
	}
	for _, src := range sources {
		pl.condSrcs[src] = true
	}
	waiting := pl.condTimer
	pl.condTimer = true
	pl.npcMu.Unlock()
	if waiting {
		return
	}
	r := s.reactorOf()
	if r == nil || !r.Running() {
		return // 事件循环没起（测试基建的 ManualTick 形态）：不排定时器，用例自己调 condRefresh
	}
	// 定时器协程上不碰玩家状态：到点投回事件循环（serialize.go）。
	s.afterReal(condChangedDelay, func() {
		r.Post(func() {
			if pl.State != PlOnline {
				pl.npcMu.Lock()
				pl.condSrcs, pl.condTimer = nil, false
				pl.npcMu.Unlock()
				return
			}
			s.condRefresh(pl)
		})
	})
}

// condRefresh 去抖到点（事件循环上；测试直调）：取走这一窗的来源，按条件号索引
// 只重判受影响的——NPC 任务标记、被提交闸拦下的自动提交任务。
func (s *Server) condRefresh(pl *Player) {
	pl.npcMu.Lock()
	sources := pl.condSrcs
	pl.condSrcs, pl.condTimer = nil, false
	pl.npcMu.Unlock()
	if len(sources) == 0 || !pl.haveRoleState {
		return
	}
	if catalog := s.npcTaskCatalogOf(); catalog != nil {
		affected := s.condIndexOf(catalog).affected(sources)
		s.npcTaskLocked(pl, func() {
			out := s.taskFrameSink(pl)
			s.npcTaskMarkFramesIf(pl, out, affected)
			s.sendTaskFrames(pl, out)
			s.npcTaskSubmitRetry(pl, catalog, affected)
		})
	}
	s.condRefreshOrigins(pl, sources)
}

// condRefreshOrigins 身份线的刷新（originrule.go）：表达式条件号落在受影响范围里的
// 身份重判。sources nil＝定时扫（用索引里除热来源外的全部来源）。
func (s *Server) condRefreshOrigins(pl *Player, sources map[string]bool) {
	if originAllMode() {
		return
	}
	rules := s.originRulesOf()
	if len(rules.exprs) == 0 {
		return
	}
	if sources == nil {
		sources = rules.sweptSources()
	}
	atoms := rules.affectedAtoms(sources)
	if atoms != nil && len(atoms) == 0 {
		return
	}
	s.originRefresh(pl, atoms)
}

// condChangedAll 来源不明：下一次刷新全量重判。
func (s *Server) condChangedAll(pl *Player) {
	s.condChanged(pl, condSrcAny)
}

// condNeiGongSources 内功书集 / 层数变化的来源（events.go neiGongChangedEvents）：
// 内功容器本身，加跟着它走的几个属性与经脉穴位（按内功层数补开穴位）。
var condNeiGongSources = []string{
	condSrcRec("NeiGongContainer"), condSrcProp("CurNeiGong"), condSrcProp("CurNeiGongWuXing"),
	condSrcProp("Book"), condSrcProp("PhaseNeiGongLevel"), condSrcProp("jmActCount"),
	condSrcProp("JingMaiTotalLevel"), condSrcProp("CurJingMai"), condSrcProp("LastJingMai"),
	condSrcRec("JingMaiContainer"), condSrcRec("XueWeiContainer"),
}

// condHotSources 挂了变更点、一变就报的热来源：定时扫不重复管它们。其余来源——
// 时间窗、背包、装备、buff、武学、轻功、生活职业、克隆、卡牌、开图、剧情段、门规
// 值、各路函数门……变更点太散（背包增减散在几十处）或没有变更点（时间），都归定时扫
// （tasklife.go taskLifeSweep）。新增来源不用登记：不在热表里的自动被扫到。
var condHotSources = slices.Concat(
	[]string{condSrcRepute, condSrcVip, condSrcProp("PowerLevel")},
	condNeiGongSources, schoolSources,
)

// sweptAffected 定时扫用的受影响条件号：索引里除热来源外的全部来源。
func (index *condIndex) sweptAffected() map[string]bool {
	sources := make(map[string]bool, len(index.bySource))
	for src := range index.bySource {
		sources[src] = true
	}
	for _, src := range condHotSources {
		delete(sources, src)
	}
	return index.affected(sources)
}

// activitySwitchesSet 换一套开着的活动开关（函数门 27），并让在线玩家按新开关重判
// 带这种条件的任务。GM switch 子命令用；启动装载走 setActivitySwitches。
func (s *Server) activitySwitchesSet(ids []string) {
	setActivitySwitches(ids)
	for _, pl := range s.players.Snapshot() {
		s.condChanged(pl, condSrcFunc("27"))
	}
}

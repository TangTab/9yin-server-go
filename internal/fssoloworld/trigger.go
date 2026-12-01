package fssoloworld

// trigger.go 触发器管线（官方 stagemodule：docs/official/FsGame全解与Go复刻.md
// §7.14），宿主是九阴世界服。结构照官方：
//
//	TriggerData      登记面：触发器定义（数据根 ini/event 配置装载 / Go 代码 Register）
//	源触发器         按 Source 在总线（events.go）上订阅 player 类事件，命中
//	                 SourceMatches 的触发器进 Fire
//	Fire             单发闸 → 条件链（全过）→ 行为链预检（全有或全无）→ 行为链执行
//	条件 / 行为      九阴宿主的 Processor（官方八 Processor 方言换成九阴面）
//
// 与官方的两处差异：
//   - 单发闸是**每玩家一次**：官方 StageTrigger.Fires 是每触发器一次的全局计数
//     （世界事件口径）；九阴的触发器全是玩家域，台账落档 RoleState.TriggerFired，
//     行为链全部成功才记。
//   - 行为链先预检后执行：任一行为预检不过，整条触发器这次不触发、不记台账，
//     下次同类事件再试（避免「前半发了、后半失败、重试重复发」）。
//
// 配置：数据根 ini/event/trigger_default.xml（仓内先落散文件、并入资源层后经
// res 读，两种布局同一相对路径；NINEYIN_TRIGGER 显式指定别的文件）。**没有
// 内嵌回落**——缺档或解析失败即零触发器，启动期与首次发事件时各报一次错。
// enabled="false" 的规则不生效。格式见 internal/config/trigger.go。
//
// 事件参数（OnLearnNeiGong {id}；OnNeiGongPointsChanged {points, yin, yang,
// taiji}；OnLearnWuXue {kind, id}）。条件 kind：prop（玩家属性）/ arg（事件参数）/
// book（事件携带的书）/ learned（已学书集里有满足的书）/ rule（rule/condition.ini
// 条件号）/ chance（按概率过，value＝百分数）。行为 kind：jingmai open / item give /
// mail send / common set|add / livepoint add（发历练＋提示＋特效）。
// kind：jingmai open / item give / mail send / common set|add。词汇细节见各函数。

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/condrule"
	"github.com/lizhanyin/9yin-server-go/internal/config"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/eventbus"
	"github.com/lizhanyin/9yin-server-go/internal/itemdata"
	"github.com/lizhanyin/9yin-server-go/internal/jingmai"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// triggerEnv 触发器配置的显式路径环境变量。
const triggerEnv = "NINEYIN_TRIGGER"

// triggerRelPath 配置在数据根下的相对路径（ini\event\trigger_default.xml）：仓内
// 先落散文件、并入资源层后经 res 读，两种布局同一相对路径。
var triggerRelPath = filepath.Join("ini", "event", "trigger_default.xml")

// triggerRoll chance 条件的掷点（rand.IntN 同义：返回 [0, n)）；变量是为了测试能
// 确定化（npc_test.go 夹具换成永不命中）。
var triggerRoll = rand.IntN

// 行为缺省文案。
const (
	triggerMailTitle   = "系统邮件"
	triggerMailItemTag = "物品奖励"
	triggerMailBagFull = "背包已满，奖励改以邮件附件发放。"
)

// ---- 配置解析（进程级缓存；配置静态，不重试） ----

var (
	triggerRulesMu     sync.Mutex
	triggerRulesTried  string
	triggerRulesCached []*eventbus.StageTrigger
	triggerRulesSource string // 生效的配置文件
	triggerRulesErr    error  // 缺档 / 解析失败的原因
)

// triggerRules 触发器定义（文件序；enabled="false" 的不收）。来源：
// NINEYIN_TRIGGER 显式路径 > 数据根 ini/event/trigger_default.xml。没有回落——
// 缺档或解析失败即零触发器，原因留给 triggerRulesInfo。缓存键 = 环境变量 +
// 数据根。
func triggerRules() []*eventbus.StageTrigger {
	key := strings.TrimSpace(os.Getenv(triggerEnv)) + "\x00" + npcfeed.ResolveRoot()
	triggerRulesMu.Lock()
	defer triggerRulesMu.Unlock()
	if key == triggerRulesTried {
		return triggerRulesCached
	}
	triggerRulesTried, triggerRulesCached, triggerRulesSource, triggerRulesErr = key, nil, "", nil
	path := triggerFilePath()
	if path == "" {
		triggerRulesErr = fmt.Errorf("数据根 %s 下没有 %s", npcfeed.ResolveRoot(), triggerRelPath)
		return nil
	}
	doc, err := config.LoadTrigger(path)
	if err != nil {
		triggerRulesErr = fmt.Errorf("%s: %w", path, err)
		return nil
	}
	triggerRulesSource = path
	for i := range doc.Triggers {
		if def := &doc.Triggers[i]; def.Enabled {
			triggerRulesCached = append(triggerRulesCached, stageTriggerOf(def))
		}
	}
	return triggerRulesCached
}

// triggerRulesInfo 生效的配置文件（缺档空串）与缺档 / 解析失败原因。
func triggerRulesInfo() (source string, err error) {
	triggerRules()
	triggerRulesMu.Lock()
	defer triggerRulesMu.Unlock()
	return triggerRulesSource, triggerRulesErr
}

// resetTriggerRules 清配置缓存（测试缝：换环境变量 / 数据根后强制重解析）。
func resetTriggerRules() {
	triggerRulesMu.Lock()
	triggerRulesTried, triggerRulesCached, triggerRulesSource, triggerRulesErr = "", nil, "", nil
	triggerRulesMu.Unlock()
}

// triggerFilePath 配置文件：NINEYIN_TRIGGER 显式路径（不查存在性，读不到由
// LoadTrigger 报）> 数据根 ini/event/trigger_default.xml（经 res.Stat：散文件与
// 资源层都算在；缺席空串）。
func triggerFilePath() string {
	if path := strings.TrimSpace(os.Getenv(triggerEnv)); path != "" {
		return path
	}
	root := npcfeed.ResolveRoot()
	if root == "" {
		return ""
	}
	path := filepath.Join(root, triggerRelPath)
	if _, err := res.Stat(path); err != nil {
		return ""
	}
	return path
}

// traceTriggerConfig 启动期记一行触发器配置的装载结果（New 调用）：缺档 / 解析
// 失败在这里就报出来，不等第一个事件。
func (s *Server) traceTriggerConfig() {
	source, err := triggerRulesInfo()
	if err != nil {
		s.trace("trigger: 触发器配置不可用，触发器管线空转：%v", err)
		return
	}
	s.trace("trigger: 触发器 %d 条（%s）", len(triggerRules()), source)
}

// stageTriggerOf 配置定义 → 登记词汇（深拷贝）。
func stageTriggerOf(def *config.TriggerDef) *eventbus.StageTrigger {
	t := &eventbus.StageTrigger{ID: def.ID, Source: def.Source, Once: def.Once}
	for _, c := range def.Conditions {
		t.Conditions = append(t.Conditions, eventbus.StageCondition{
			Kind: c.Kind, Prop: c.Prop, Op: c.Op, Value: c.Value, Text: c.Text})
	}
	for i := range def.Behaviors {
		b := &def.Behaviors[i]
		nb := eventbus.StageBehavior{Kind: b.Kind, Op: b.Op, Prop: b.Prop, Value: b.Value, Text: b.Text, Deliver: b.Deliver}
		for _, it := range b.Items {
			nb.Items = append(nb.Items, eventbus.StageItem{ID: it.ID, Num: it.Num})
		}
		t.Behaviors = append(t.Behaviors, nb)
	}
	return t
}

// cloneTriggers 每服各持一份定义（Fires 才不串）。
func cloneTriggers(rules []*eventbus.StageTrigger) []*eventbus.StageTrigger {
	out := make([]*eventbus.StageTrigger, 0, len(rules))
	for _, t := range rules {
		c := *t
		c.Conditions = append([]eventbus.StageCondition(nil), t.Conditions...)
		c.Behaviors = append([]eventbus.StageBehavior(nil), t.Behaviors...)
		out = append(out, &c)
	}
	return out
}

// ---- 登记面（每服一份；官方 TriggerDataModule） ----

// triggerHost 每服的触发器运行态（Server.trigger；mu 保护）。
type triggerHost struct {
	mu sync.Mutex
	on bool // 源触发器已订阅
	// data 登记面（官方 triggers：ID → 定义；这里保文件序）。
	data []*eventbus.StageTrigger
	// subs 已订阅的 (类\x00事件)。
	subs map[string]bool
	// eval rule 类条件的求值器与「已建过」标记（见 triggerCondEvaluator）。
	eval      *condrule.Evaluator
	evalTried bool
	// reports 进行中的「带结果回传」触发（firePlayerEventReported 的栈，triggerext.go）：
	// fireTrigger 把每个触发器的结果记进栈顶。只在事件循环上用；mu 只保护栈本身。
	reports []*triggerReport
}

// installTriggers 源触发器订阅（每服一次）：player 类的全部事件，加上触发器
// Source 里另行写明的事件。首次发事件时调用；之后 triggerRegister 带来的新
// 事件名会补订。
func (s *Server) installTriggers() {
	s.trigger.mu.Lock()
	defer s.trigger.mu.Unlock()
	if s.trigger.on {
		return
	}
	s.trigger.on = true
	s.trigger.subs = map[string]bool{}
	s.trigger.data = cloneTriggers(triggerRules())
	if source, err := triggerRulesInfo(); err != nil {
		s.trace("trigger: 触发器配置不可用（%v），触发器管线空转（%d 条）", err, len(s.trigger.data))
	} else {
		s.trace("trigger: 触发器 %d 条（%s）", len(s.trigger.data), source)
	}
	for _, ev := range playerEvents {
		s.subscribeTriggerEvent(eventClassPlayer, ev)
	}
	for _, t := range s.trigger.data {
		subscribeTriggerSource(t.Source, s.subscribeTriggerEvent)
	}
}

// subscribeTriggerEvent 订阅一个 (类, 事件) 到触发器派发（调用方持 trigger.mu）。
func (s *Server) subscribeTriggerEvent(class, event string) {
	key := class + "\x00" + event
	if event == "" || s.trigger.subs[key] {
		return
	}
	s.trigger.subs[key] = true
	s.events().OnEvent(class, event, func(k *Server, self, _ eventbus.PersistID, args eventbus.VarList) {
		s.dispatchTrigger(class, event, self, args)
	})
}

// subscribeTriggerSource Source 里精确写明的 (类, 事件) 逐个订阅；「<族>」泛源
// 的事件名为空——player 类已整表订阅，其余类九阴侧不发事件。
func subscribeTriggerSource(source string, sub func(class, event string)) {
	for class, evs := range eventbus.SourceEvents(source) {
		for ev := range evs {
			sub(class, ev)
		}
	}
}

// triggerRegister 登记一个触发器（官方 TriggerDataModule.Register；配置装载与
// Go 代码共用）。同 id 原位覆盖（Source 换了也补订）；新事件名补订。装配期 /
// 事件循环上调用——与总线分发同一协程（总线注册面不分并发）。
func (s *Server) triggerRegister(t *eventbus.StageTrigger) {
	s.installTriggers()
	s.trigger.mu.Lock()
	defer s.trigger.mu.Unlock()
	for i, have := range s.trigger.data {
		if have.ID == t.ID {
			s.trigger.data[i] = t
			subscribeTriggerSource(t.Source, s.subscribeTriggerEvent)
			return
		}
	}
	s.trigger.data = append(s.trigger.data, t)
	subscribeTriggerSource(t.Source, s.subscribeTriggerEvent)
}

// triggerReset 清空登记面（测试缝）：下一次 installTriggers 按当前配置重新装载。
// 总线上的订阅不撤——处理函数只查登记面，空表零派发。
func (s *Server) triggerReset() {
	s.trigger.mu.Lock()
	s.trigger.data, s.trigger.on, s.trigger.subs = nil, false, nil
	s.trigger.eval, s.trigger.evalTried = nil, false
	s.trigger.mu.Unlock()
}

// triggerList 登记面快照（文件序）。
func (s *Server) triggerList() []*eventbus.StageTrigger {
	s.trigger.mu.Lock()
	defer s.trigger.mu.Unlock()
	return append([]*eventbus.StageTrigger(nil), s.trigger.data...)
}

// triggerByID 按号取触发器；未登记 nil。
func (s *Server) triggerByID(id string) *eventbus.StageTrigger {
	for _, t := range s.triggerList() {
		if t.ID == id {
			return t
		}
	}
	return nil
}

// dispatchTrigger 源触发器派发（官方 TriggerPlayerEvent.dispatch 同款）：命中
// SourceMatches 的触发器按登记序进 Fire。
func (s *Server) dispatchTrigger(class, event string, self eventbus.PersistID, args eventbus.VarList) {
	pl := s.eventPlayer(self)
	if pl == nil || !pl.haveRoleState {
		return
	}
	for _, t := range s.triggerList() {
		if eventbus.SourceMatches(t.Source, class, event) {
			s.fireTrigger(pl, t, event, args, false)
		}
	}
}

// ---- Fire ----

// fireTrigger 官方 TriggerBaseModule.Fire 的九阴口径：单发闸（每玩家台账）→
// 条件链 → 行为链预检 → 行为链执行 → 记台账。force 跳过单发闸（GM fire），
// 触发成功照常记账。返回是否触发。
func (s *Server) fireTrigger(pl *Player, t *eventbus.StageTrigger, event string, args eventbus.VarList, force bool) bool {
	st := &pl.roleState
	if !force && t.Once && triggerFiredHas(st, t.ID) {
		s.triggerRecord(pl, t.ID, "已触发过（单发闸）")
		return false
	}
	if !s.triggerConditions(pl, t, event, args) {
		s.triggerRecord(pl, t.ID, "条件未过")
		return false
	}
	plan := newTriggerPlan(pl) // 资源账按行为顺序累计（邮箱封位 / 背包模拟）
	for i := range t.Behaviors {
		if err := s.stageCheck(pl, &t.Behaviors[i], plan); err != nil {
			s.trace("trigger: %s 预检不过（%s.%s）：%v client=%d", t.ID, t.Behaviors[i].Kind, t.Behaviors[i].Op, err, pl.Conn1)
			s.triggerRecord(pl, t.ID, fmt.Sprintf("预检不过（%s.%s）：%v", t.Behaviors[i].Kind, t.Behaviors[i].Op, err))
			return false
		}
	}
	t.Fires++
	changed, failed := false, ""
	for i := range t.Behaviors {
		done, err := s.stageExecute(pl, t.ID, &t.Behaviors[i])
		if err != nil {
			failed = fmt.Sprintf("%s.%s: %v", t.Behaviors[i].Kind, t.Behaviors[i].Op, err)
			break
		}
		changed = changed || done
	}
	if failed != "" {
		// 预检已过还失败＝实现问题：如实留痕、不记台账（下次同类事件再试）。
		s.trace("trigger: %s 行为链执行失败（%s），不记台账 client=%d", t.ID, failed, pl.Conn1)
	} else {
		if t.Once {
			triggerFiredAdd(st, t.ID)
		}
		s.trace("trigger: %s 触发（%s%s）client=%d", t.ID, eventLabel(event),
			map[bool]string{true: "", false: "，无状态变化"}[changed], pl.Conn1)
	}
	if changed {
		s.sendRoleSave(pl)
	}
	s.triggerRecord(pl, t.ID, failed)
	return failed == ""
}

// triggerRecord 把本次触发结果记进进行中的回传报告（没有匹配的报告＝无事）。
func (s *Server) triggerRecord(pl *Player, id, failed string) {
	s.trigger.mu.Lock()
	defer s.trigger.mu.Unlock()
	for i := len(s.trigger.reports) - 1; i >= 0; i-- {
		if r := s.trigger.reports[i]; r.pl == pl {
			r.results = append(r.results, triggerResult{ID: id, Err: failed})
			return
		}
	}
}

func eventLabel(event string) string {
	if event == "" {
		return "GM 强制"
	}
	return eventClassPlayer + ":" + event
}

// ---- 条件 ----

// triggerConditions 条件链全过才真。
func (s *Server) triggerConditions(pl *Player, t *eventbus.StageTrigger, event string, args eventbus.VarList) bool {
	for _, c := range t.Conditions {
		if !s.triggerCond(pl, c, event, args) {
			return false
		}
	}
	return true
}

// triggerCond 单条条件。op：= == != > >= < <=（两边都是数按数值比，否则按串比；
// 右值里 "|" 为或）。不认识的 kind / op 按不满足（配置写错不该把奖励发出去）。
func (s *Server) triggerCond(pl *Player, c eventbus.StageCondition, event string, args eventbus.VarList) bool {
	switch c.Kind {
	case "prop":
		cur, ok := s.triggerProp(pl, c.Prop)
		return ok && condCompare(cur, c.Op, condValue(c))
	case "arg":
		cur, ok := eventArg(event, args, c.Prop)
		return ok && condCompare(cur, c.Op, condValue(c))
	case "book":
		return event == eventOnLearnNeiGong && args.Len() > 0 && s.bookFilter(pl, args.String(0), c.Text)
	case "learned":
		for _, b := range pl.roleState.NeiGong {
			if s.bookFilter(pl, b.ConfigID, c.Text) {
				return true
			}
		}
		return false
	case "chance":
		// 百分数（value 或 text，可带小数 / %）：掷 [0,100) 落在 [0, p) 才过。
		pct, ok := triggerPercent(c)
		return ok && float64(triggerRoll(triggerChanceScale)) < pct*triggerChanceScale/100
	case "rule":
		e := s.triggerCondEvaluator()
		return e != nil && e.Satisfied(triggerView{s: s, pl: pl}, c.Prop)
	}
	return false
}

// condValue 条件右值：text 优先，否则 value。
func condValue(c eventbus.StageCondition) string {
	if c.Text != "" {
		return c.Text
	}
	return strconv.Itoa(int(c.Value))
}

// condCompare 六则比较。
func condCompare(cur, op, want string) bool {
	switch op {
	case "=", "==", "!=":
		eq := false
		for _, alt := range strings.Split(want, "|") {
			if alt = strings.TrimSpace(alt); alt != "" && valueEquals(cur, alt) {
				eq = true
				break
			}
		}
		if op == "!=" {
			return !eq
		}
		return eq
	case ">", ">=", "<", "<=":
		a, errA := strconv.ParseFloat(strings.TrimSpace(cur), 64)
		b, errB := strconv.ParseFloat(strings.TrimSpace(want), 64)
		if errA != nil || errB != nil { // 非数：按字典序
			switch op {
			case ">":
				return cur > want
			case ">=":
				return cur >= want
			case "<":
				return cur < want
			default:
				return cur <= want
			}
		}
		switch op {
		case ">":
			return a > b
		case ">=":
			return a >= b
		case "<":
			return a < b
		default:
			return a <= b
		}
	}
	return false
}

// valueEquals 相等：都是数按数值比（"010" == "10"），否则按串比。
func valueEquals(cur, want string) bool {
	if cur == want {
		return true
	}
	a, errA := strconv.ParseFloat(strings.TrimSpace(cur), 64)
	b, errB := strconv.ParseFloat(strings.TrimSpace(want), 64)
	return errA == nil && errB == nil && a == b
}

// eventArg 事件参数按名取值。
func eventArg(event string, args eventbus.VarList, name string) (string, bool) {
	if args.Len() == 0 {
		return "", false
	}
	switch event {
	case eventOnLearnNeiGong:
		if name == "id" {
			return args.String(0), true
		}
	case eventOnLearnWuXue:
		switch name {
		case "kind":
			return args.String(0), true
		case "id":
			return args.String(1), true
		}
	case eventOnGuideChoice:
		if name == "step" {
			// 参数是 int32（VarList.String 只认字符串，数值要自己格式化）。
			return strconv.FormatInt(args.Int64(0), 10), true
		}
	case eventOnNeiGongPointsChanged:
		for i, key := range []string{"points", "yin", "yang", "taiji"} {
			if name == key {
				return strconv.Itoa(int(args.Int(i))), true
			}
		}
	}
	return "", false
}

// triggerProp 玩家属性取值面（条件 prop 与 rule 的 View.Prop 同源）：
// PhaseNeiGongLevel/points、YinLevel/yin、YangLevel/yang、TaijiLevel/taiji、
// PowerLevel、GameStep、Sex，加 GM 白名单属性（str/dex/ing/spi/sta/parry/money/
// official/gold）。取不到 ok=false。
func (s *Server) triggerProp(pl *Player, name string) (string, bool) {
	st := &pl.roleState
	switch name {
	case "PhaseNeiGongLevel", "points":
		return strconv.Itoa(int(s.ngPointsOf(st).phase)), true
	case "YinLevel", "yin":
		return strconv.Itoa(int(s.ngPointsOf(st).yin)), true
	case "YangLevel", "yang":
		return strconv.Itoa(int(s.ngPointsOf(st).yang)), true
	case "TaijiLevel", "taiji":
		return strconv.Itoa(int(s.ngPointsOf(st).taiji)), true
	case "PowerLevel":
		return strconv.Itoa(int(s.powerLevelOf(pl).Level)), true
	case "GameStep":
		return strconv.Itoa(st.GameStep), true
	case "Sex":
		return strconv.Itoa(st.Sex), true
	}
	if v, ok := gmPropCurrent(pl, name); ok {
		return strconv.FormatInt(v, 10), true
	}
	return "", false
}

// triggerView condrule 的条件求值面（Type 1 玩家属性比较）。
type triggerView struct {
	s  *Server
	pl *Player
}

func (v triggerView) Prop(name string) (string, bool) { return v.s.triggerProp(v.pl, name) }

// triggerCondEvaluator rule 类条件的求值器（internal/condrule：condition.ini
// Type 1 + condition_formula 公式树），只为登记面引用到的条件号建闭包；只建一次
// （之后 triggerRegister 的新条件号要重算得先 triggerReset）。
func (s *Server) triggerCondEvaluator() *condrule.Evaluator {
	s.trigger.mu.Lock()
	defer s.trigger.mu.Unlock()
	if s.trigger.eval != nil || s.trigger.evalTried {
		return s.trigger.eval
	}
	s.trigger.evalTried = true
	direct, seen := []string(nil), map[string]bool{}
	for _, t := range s.trigger.data {
		for _, c := range t.Conditions {
			if c.Kind == "rule" && c.Prop != "" && !seen[c.Prop] {
				seen[c.Prop] = true
				direct = append(direct, c.Prop)
			}
		}
	}
	roots := skillDataRoots() // 与内功书门槛（bookGateOf）同一组数据根
	if len(direct) == 0 || len(roots) == 0 {
		return nil
	}
	e, err := condrule.Load(roots[0], direct)
	if err != nil {
		s.trace("trigger: 条件表装载失败（rule 类条件恒不满足）：%v", err)
		return nil
	}
	s.trigger.eval = e
	return e
}

// bookFilter 过滤串「属性 op 值,…」（AND；op 为 = 或 !=，值里 "|" 为或）。属性：
// id / family（QName 前缀族，如 ng_jh）/ belong（neigong_static BelongType）/
// staticData。空过滤串匹配任何书。
func (s *Server) bookFilter(pl *Player, configID, filter string) bool {
	for _, pair := range strings.Split(filter, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		key, want, op := cutFilter(pair)
		cur, ok := s.bookAttr(pl, configID, key)
		if !ok || !condCompare(cur, op, want) {
			return false
		}
	}
	return true
}

func cutFilter(pair string) (key, want, op string) {
	if k, w, ok := strings.Cut(pair, "!="); ok {
		return strings.TrimSpace(k), strings.TrimSpace(w), "!="
	}
	k, w, _ := strings.Cut(pair, "=")
	return strings.TrimSpace(k), strings.TrimSpace(w), "="
}

// bookAttr 一门内功书的属性（bookFilter 的取值面）。
func (s *Server) bookAttr(pl *Player, configID, name string) (string, bool) {
	switch name {
	case "id":
		return configID, true
	case "family":
		return bookFamily(configID), true
	case "staticData", "belong":
		c := s.neiGongCatalogOf()
		if c == nil {
			return "", false
		}
		meta, ok := c.BookMetaOf(configID)
		if !ok {
			return "", false
		}
		if name == "staticData" {
			return strconv.Itoa(int(meta.StaticData)), true
		}
		return c.BelongTypeOf(meta.StaticData), true
	}
	return "", false
}

// bookFamily 内功 QName 的前缀族：最后一个下划线之前（ng_jh_201 → ng_jh；
// ng_mp_wd_01 → ng_mp_wd）；没有下划线就是整个 id。neigongdata/point.go 的
// 「ng_jh_ 族、剔除坐忘功」同口径。
func bookFamily(configID string) string {
	if i := strings.LastIndexByte(configID, '_'); i > 0 {
		return configID[:i]
	}
	return configID
}

// gmPropCurrent GM 白名单属性的当前值（gm set 的读面对偶）。
func gmPropCurrent(pl *Player, prop string) (int64, bool) {
	st := &pl.roleState
	switch strings.ToLower(prop) {
	case "str":
		return int64(st.Str), true
	case "dex":
		return int64(st.Dex), true
	case "ing":
		return int64(st.Ing), true
	case "spi":
		return int64(st.Spi), true
	case "sta":
		return int64(st.Sta), true
	case "parry":
		return int64(st.Parry), true
	case "money":
		return st.Money, true
	case "official":
		return st.OfficialSilver, true
	case "gold":
		return st.Gold, true
	}
	return 0, false
}

// ---- 行为 ----

// triggerPlan 行为链预检的资源账。预检全部在执行前做，后面的行为要看到前面
// 行为**将**占用的量（否则链中执行期失败 → 不记台账 → 下次重试把前面的重复
// 发）：letters 是链内将新增的信件数；sim 是背包模拟态（浅拷贝 roleState +
// BagItems 副本），give 按链内顺序在上面占位——用的是 grantItemUnits 预检 /
// 落包的同一对纯函数与同一放置口径，模拟说放得下、执行时才真放得下。
type triggerPlan struct {
	lettersHave int // 预检开始时已有的信件数
	letters     int // 链内已订的信位数
	sim         rolestate.RoleState
}

func newTriggerPlan(pl *Player) *triggerPlan {
	p := &triggerPlan{lettersHave: len(pl.roleState.Letters), sim: pl.roleState}
	p.sim.BagItems = append([]rolestate.BagItem(nil), pl.roleState.BagItems...)
	return p
}

// roomLeft 邮箱还剩几封位（扣掉链内已订的）。
func (p *triggerPlan) roomLeft() int { return mailBoxCap - p.lettersHave - p.letters }

// mail 预订 n 封信位；不够返回 false。
func (p *triggerPlan) mail(n int) bool {
	if p.roomLeft() < n {
		return false
	}
	p.letters += n
	return true
}

// give 模拟发放 total 件（deliver 见 StageBehavior.Deliver）：mail → 只订一封信
// 位；bag / auto → 背包放得下就在 sim 上落包；放不下时 bag 报错、auto 转邮件
// （这件一封，与 stageExecute 同款），邮箱不够时 err。
func (p *triggerPlan) give(configID string, entry itemdata.Entry, total int, deliver string) error {
	if deliver == "mail" {
		if !p.mail(1) {
			return fmt.Errorf("物品 %s 走邮件、邮箱剩 %d 封位", configID, p.roomLeft())
		}
		return nil
	}
	if !bagFitsUnits(&p.sim, configID, entry, total) {
		if deliver == "bag" {
			return fmt.Errorf("物品 %s 背包放不下（deliver=bag 不转邮件）", configID)
		}
		if !p.mail(1) {
			return fmt.Errorf("物品 %s 背包放不下、邮箱剩 %d 封位", configID, p.roomLeft())
		}
		return nil
	}
	simPlaceUnits(&p.sim, configID, entry, total)
	return nil
}

// bagFitsUnits 整单能否放进背包（grantItemUnits 的容量预检同一对纯函数）。
func bagFitsUnits(st *rolestate.RoleState, configID string, entry itemdata.Entry, total int) bool {
	newRows := bagRowsFor(entry, total-bagStackRoom(st, configID, entry, total))
	return st.FreeBagSlots(entry.ViewID) >= newRows
}

// simPlaceUnits 在模拟背包上按 grantItemUnits 的落包口径放置 total 件：先补
// 同 configID 同分类页的未满行（上限取模板行 MaxAmount），再开新行。
func simPlaceUnits(sim *rolestate.RoleState, configID string, entry itemdata.Entry, total int) {
	remaining := total
	for i := range sim.BagItems {
		row := &sim.BagItems[i]
		if remaining == 0 || row.ConfigID != configID || row.ViewID != entry.ViewID {
			continue
		}
		take := remaining
		if entry.MaxAmount > 0 {
			take = max(min(take, entry.MaxAmount-row.Amount), 0)
		}
		row.Amount += take
		row.MaxAmount = entry.MaxAmount
		remaining -= take
	}
	for remaining > 0 {
		take := remaining
		if entry.MaxAmount > 0 {
			take = min(take, entry.MaxAmount)
		}
		sim.BagItems = append(sim.BagItems, rolestate.BagItem{
			Slot: sim.FreeBagSlot(entry.ViewID), ConfigID: configID, ViewID: entry.ViewID,
			Amount: take, MaxAmount: entry.MaxAmount,
		})
		remaining -= take
	}
}

// stageCheck 行为预检（不动任何真实状态；资源占用记在 plan 上）：op 不认识 /
// 条目不在目录 / 容量不够 / 属性不在白名单都报错。
func (s *Server) stageCheck(pl *Player, b *eventbus.StageBehavior, plan *triggerPlan) error {
	st := &pl.roleState
	switch b.Kind {
	case "jingmai":
		if b.Op != "open" {
			return fmt.Errorf("jingmai 不认识 op %q（只有 open）", b.Op)
		}
		if strings.EqualFold(b.Prop, "guide") {
			return nil // prop=guide：按 rolestate.GuideMeridians 官服 16 行开通（triggerext.go）
		}
		ids := triggerIDs(b.Text)
		if len(ids) == 0 {
			return errors.New("jingmai open 没写经脉")
		}
		sys := s.jingMaiSystemOf()
		for _, id := range ids {
			if jingmai.Row(st, id) != nil {
				continue
			}
			if sys == nil {
				return errors.New("没有经脉目录")
			}
			if _, ok := sys.Cat.Meridian(id); !ok {
				return fmt.Errorf("经脉目录里没有 %s", id)
			}
		}
		return nil
	case "item":
		if b.Op != "give" {
			return fmt.Errorf("item 不认识 op %q（只有 give）", b.Op)
		}
		if len(b.Items) == 0 {
			return errors.New("item give 没写物品")
		}
		for _, it := range b.Items {
			if it.Num <= 0 {
				return fmt.Errorf("物品 %s 件数 %d 非正", it.ID, it.Num)
			}
			entry, ok := s.itemCatalogOf().Lookup(it.ID)
			if !ok {
				return fmt.Errorf("物品 %s 无目录条目", it.ID)
			}
			if err := plan.give(it.ID, entry, int(it.Num), b.Deliver); err != nil {
				return err
			}
		}
		return nil
	case "mail":
		if b.Op != "send" {
			return fmt.Errorf("mail 不认识 op %q（只有 send）", b.Op)
		}
		title := b.Prop
		if title == "" {
			title = triggerMailTitle
		}
		if len([]rune(title)) > mailTitleLimit || len([]rune(b.Text)) > mailContentLimit {
			return errors.New("标题 / 正文超长")
		}
		// 客户端只读附件的第一个 Object：每件物品一封，纯文本信一封。
		if need := max(1, len(b.Items)); !plan.mail(need) {
			return fmt.Errorf("邮箱剩 %d 封位，要 %d 封", plan.roomLeft(), need)
		}
		return nil
	case "common":
		if b.Op != "set" && b.Op != "add" {
			return fmt.Errorf("common 不认识 op %q（set / add）", b.Op)
		}
		if _, ok := gmPropWhiteList[strings.ToLower(b.Prop)]; !ok {
			return fmt.Errorf("属性 %q 不在 GM 白名单", b.Prop)
		}
		if b.Value < 0 {
			return errors.New("值不能为负")
		}
		return nil
	case "livepoint":
		if b.Op == "groove" {
			return s.stageCheckExt(pl, b, plan) // 按槽加历练（triggerext.go）
		}
		if b.Op != "add" {
			return fmt.Errorf("livepoint 不认识 op %q（add / groove）", b.Op)
		}
		if b.Value <= 0 || b.Value > 999 {
			return fmt.Errorf("历练 %d 点不在 1..999", b.Value)
		}
		for index := 1; index < len(st.LiveGrooves); index++ {
			if st.LiveGrooves[index] < rolestate.LiveGrooveCap {
				return nil
			}
		}
		return errors.New("历练槽已满")
	}
	return s.stageCheckExt(pl, b, plan)
}

// stageExecute 行为执行（预检已过）。返回是否有状态变化；报错即截断行为链、
// 不记台账。
func (s *Server) stageExecute(pl *Player, triggerID string, b *eventbus.StageBehavior) (bool, error) {
	switch b.Kind {
	case "jingmai":
		if strings.EqualFold(b.Prop, "guide") {
			// 引导形：GuideMeridians 官服 16 行，每脉 View45 行 → MaxLevel → m98 860
			// → m141 → m1（官服建号-04 #468..#679；triggerext.go）。
			out := s.taskFrameSink(pl)
			before := len(pl.roleState.JingMai)
			s.guideOpenMeridians(pl, out)
			s.sendTaskFrames(pl, out)
			return len(pl.roleState.JingMai) > before, nil
		}
		// 每脉帧簇：View45 行 → MaxLevel → m141 → m1（官服引导簇每脉的形状，去
		// m98 860；entergen.JingMaiOpenedFrames）→ 总等级帧（jingMaiOpen 自带）。
		opened := 0
		for _, id := range triggerIDs(b.Text) {
			if s.jingMaiOpen(pl, id, true) {
				opened++
			}
		}
		return opened > 0, nil
	case "item":
		given := false
		for _, it := range b.Items {
			mail := b.Deliver == "mail"
			if !mail {
				// GiveItemRec 行（prop=record）只随真正入包的那一件发：放在入包帧之前、
				// 入包成功的第一行上——放不下转邮件的不发（邮件走 0x11 信件行）。
				preSent := false
				if s.grantItemUnits(pl, it.ID, int(it.Num), "trigger "+triggerID, func(row rolestate.BagItem, _ string) {
					if !preSent {
						preSent = true
						s.triggerItemPre(pl, b, it.ID, it.Num)
					}
					if push, err := entergen.BagItemPushFrames(row); err == nil {
						s.sendFrames(pl, push)
					} else {
						s.trace("trigger %s: 物品 %s 入包帧编码失败: %v", triggerID, row.ConfigID, err)
					}
				}) {
					given = true
					s.triggerItemPost(pl, b, it.ID, it.Num)
					continue
				}
				if b.Deliver == "bag" {
					// 只入包：预检已保证放得下，到这里＝实现问题，如实报错截链。
					return given, fmt.Errorf("物品 %s 入包失败（deliver=bag 不转邮件）", it.ID)
				}
			}
			// deliver=mail，或 auto 下背包放不下（预检已保证邮箱有位）：转邮件，每件一封。
			if err := s.deliverLetterOnline(pl, NewGMLetter(triggerMailItemTag, triggerMailBagFull,
				entergen.AppendixXML(it.ID, int(it.Num)))); err != nil {
				return given, fmt.Errorf("物品 %s 入包失败、转邮件也失败: %w", it.ID, err)
			}
			given = true
		}
		return given, nil
	case "mail":
		title := b.Prop
		if title == "" {
			title = triggerMailTitle
		}
		// 客户端 form_mail_read.lua 只读附件的第一个 Object：每件物品一封。
		if len(b.Items) == 0 {
			if err := s.deliverLetterOnline(pl, NewGMLetter(title, b.Text, "")); err != nil {
				return false, err
			}
			return true, nil
		}
		for _, it := range b.Items {
			if err := s.deliverLetterOnline(pl, NewGMLetter(title, b.Text,
				entergen.AppendixXML(it.ID, int(it.Num)))); err != nil {
				return true, err
			}
		}
		return true, nil
	case "common":
		// 与 gm set 同一条路（面板基线 → 写 → 属帧 → 跟推）。
		v := int64(b.Value)
		if b.Op == "add" {
			cur, _ := gmPropCurrent(pl, b.Prop)
			v += cur
		}
		prop := strings.ToLower(b.Prop)
		spec := gmPropWhiteList[prop]
		if spec.after != nil {
			s.ensurePanelBaseline(pl)
		}
		spec.apply(pl, v)
		if frame, err := spec.frame(pl); err == nil {
			s.sendToClient(pl, frame)
		}
		if spec.after != nil {
			s.sendFrames(pl, spec.after(s, pl))
		}
		return true, nil
	case "livepoint":
		if b.Op == "groove" {
			return s.stageExecuteExt(pl, triggerID, b)
		}
		// 按序填槽（AddLivePoints：GM 历练 / 历练药同一条），每个变了的槽推一帧
		// LiveGroove_N，随后提示与特效（官服顿悟帧序：建号-05-轻功 +114.663：
		// LiveGroove_4=1000 → m1[1,"30516",1] → m24[玩家,1,1] → m24[玩家,40,"huodelilian"]）。
		before := pl.roleState.LiveGrooves // 数组：赋值即拷贝
		if pl.roleState.AddLivePoints(b.Value) == 0 {
			return false, nil
		}
		id := pl.entergenIdentity()
		for index := 1; index < len(before); index++ {
			if total := pl.roleState.LiveGrooves[index]; total != before[index] {
				if frame, err := entergen.TaskLiveGrooveFrame(id, index, total); err == nil {
					s.sendToClient(pl, frame)
				} else {
					s.trace("trigger: LiveGroove_%d 帧编码失败: %v", index, err)
				}
			}
		}
		if b.Text != "" {
			if frame, err := entergen.CustomMessageFrame(1, entergen.CustomInt(1), entergen.CustomString(b.Text), entergen.CustomInt(b.Value)); err == nil {
				s.sendToClient(pl, frame)
			}
		}
		if b.Text != "" || b.Prop != "" {
			if frame, err := entergen.CustomMessageFrame(24, entergen.CustomObject(id.ObjectID, id.OwnerID), entergen.CustomInt(1), entergen.CustomInt(1)); err == nil {
				s.sendToClient(pl, frame)
			}
		}
		if b.Prop != "" {
			if frame, err := entergen.CustomMessageFrame(24, entergen.CustomObject(id.ObjectID, id.OwnerID), entergen.CustomInt(40), entergen.CustomString(b.Prop)); err == nil {
				s.sendToClient(pl, frame)
			}
		}
		return true, nil
	}
	return s.stageExecuteExt(pl, triggerID, b)
}

// triggerIDs 逗号清单（裁空白、去空项）。
func triggerIDs(text string) []string {
	var out []string
	for _, id := range strings.Split(text, ",") {
		if id = strings.TrimSpace(id); id != "" {
			out = append(out, id)
		}
	}
	return out
}

// ---- 单发台账 ----

func triggerFiredHas(st *rolestate.RoleState, id string) bool {
	for _, v := range st.TriggerFired {
		if v == id {
			return true
		}
	}
	return false
}

func triggerFiredAdd(st *rolestate.RoleState, id string) {
	if !triggerFiredHas(st, id) {
		st.TriggerFired = append(st.TriggerFired, id)
	}
}

func triggerFiredRemove(st *rolestate.RoleState, id string) {
	for i, v := range st.TriggerFired {
		if v == id {
			st.TriggerFired = append(st.TriggerFired[:i], st.TriggerFired[i+1:]...)
			return
		}
	}
}

// ---- GM ----

// gmTriggerCommand gm trigger <who> list | fire <触发器号> | reset <触发器号|*>：
// 读登记面与台账 / 强制触发（跳过单发闸；不带事件上下文，arg / book 类条件按
// 不满足；触发成功照常记账）/ 清台账。
func (s *Server) gmTriggerCommand(nc net.Conn, pl *Player, who string, fields []string) {
	const usage = ">usage: gm trigger <who> list | fire <触发器号> | reset <触发器号|*>\r"
	if len(fields) < 3 {
		fmt.Fprint(nc, usage)
		return
	}
	s.installTriggers()
	arg := func(i int) string {
		if i >= len(fields) {
			return ""
		}
		return strings.TrimSpace(fields[i])
	}
	switch fields[2] {
	case "list":
		for _, t := range s.triggerList() {
			fmt.Fprintf(nc, ">%s source=%s once=%v fired=%v fires=%d cond=%d behavior=%d\r",
				t.ID, t.Source, t.Once, triggerFiredHas(&pl.roleState, t.ID), t.Fires, len(t.Conditions), len(t.Behaviors))
		}
		fmt.Fprintf(nc, ">gm trigger %s: 台账 [%s]\r", who, strings.Join(pl.roleState.TriggerFired, ","))
	case "fire":
		t := s.triggerByID(arg(3))
		if t == nil {
			fmt.Fprintf(nc, ">gm trigger %s: 没有触发器 %q\r", who, arg(3))
			return
		}
		ok := s.fireTrigger(pl, t, "", nil, true)
		fmt.Fprintf(nc, ">gm trigger %s fire %s: 触发=%v（不带事件上下文；单发触发器触发成功即记账）\r", who, t.ID, ok)
	case "reset":
		if id := arg(3); id == "*" {
			pl.roleState.TriggerFired = nil
		} else if id != "" {
			triggerFiredRemove(&pl.roleState, id)
		} else {
			fmt.Fprint(nc, usage)
			return
		}
		s.sendRoleSave(pl)
		fmt.Fprintf(nc, ">gm trigger %s reset: 台账 [%s]\r", who, strings.Join(pl.roleState.TriggerFired, ","))
	default:
		fmt.Fprint(nc, usage)
	}
}

// triggerChanceScale 掷点的刻度（百万分之一；0..999999）。
const triggerChanceScale = 1_000_000

// triggerPercent chance 条件的百分数：text 优先（可带 % 或小数），否则 value。
func triggerPercent(c eventbus.StageCondition) (float64, bool) {
	text := strings.TrimSpace(c.Text)
	if text == "" {
		text = strconv.Itoa(int(c.Value))
	}
	pct, err := strconv.ParseFloat(strings.TrimSuffix(text, "%"), 64)
	if err != nil || pct < 0 {
		return 0, false
	}
	return pct, true
}

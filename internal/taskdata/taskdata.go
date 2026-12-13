// Package taskdata 装载任务域（数据根带客户端 share/task 与文案档时直读，
// 否则读 tools/datagen npc 生成的 <数据根>/ini/Quest XML）并建立任务目录：
// 任务主表给出任务行与接取/交付 NPC，SubFunction × 各步骤域给出步骤行
// （Task_Record 目标行的来源），SubFunction × StoryTaskList 给出剧情段绑定。
// 任务 ID 与客户端文案键同一体系。装载入口 LoadQuest。
package taskdata

import (
	"regexp"
	"sort"
	"strings"
)

// 任务线号与引导链（task_define.lua task_line_*）。
const (
	// LineGuide 引导线（accept_rec_line）：新手引导链 1340→…→1597/1648。
	LineGuide = 9
	// GuideSearchID 新手引导链的 SearchID（1340~1349、1597 同属此链；官服
	// 进场约 6 秒后自动接取链首 1340）。
	GuideSearchID = "s980301"
)

// 步骤子类型（Task_Record.task_rec_subtype；task_define.lua subtype_*）。
const (
	StepHunter   = 1 // 杀怪
	StepCollect  = 2 // 采集
	StepInteract = 3 // 交互（对话）
	StepConvoy   = 4 // 护送
	StepQuestion = 5 // 问答
	StepStory    = 6 // 剧情
	StepUseItem  = 7 // 用物
	StepSpecial  = 8 // 特殊（服务端条件，成为当前步即完成）
	StepUnmapped = 0 // 无子类型常量（choose 等）——不出目标行
)

// Step 任务的一步：客户端 Task_Record 目标行的来源（任务追踪栏按步骤行
// 显示目标文案与进度 curnum/maxnum）。字段对应 task_define.lua 的
// task_rec_* 列；官服引导抓包杀怪/交互/剧情/特殊四类行逐列定版，其余
// 类型按同构类推。
type Step struct {
	Subtype   int    // 子类型（StepHunter…StepSpecial）
	Index     int    // 步骤行 ID（剧情＝剧情组 ID；特殊＝SpecialType）
	Order     int    // 步骤序（1 起，SubFunction.Order）
	MaxNum    int    // 目标次数（杀怪 Count／采集 Count／用物 ProCount；其余 1）
	Key       string // NPC／怪物／物品配置 ID
	Scene     string // 交互步＝DialogID 键；其余空（线上同为「长度 1 + NUL」的空串）
	TrackInfo string // 目标文案键（hunterinfo_…／interactinfo_…／storyinfo_…）
	OkMenu    string // 交互步确认行文案键（InteractiveList.OkMenu，okmenu_<步骤号>）
	HasLink   bool   // 带超链接串 "<任务号>_<子类型>_<Key>"（无则空串）
	// 步骤奖励／扣除（InteractiveList.GetItems / LostItems；"物品-数量|…"
	// 或 "物品;物品"，见 ParseItemSpec）。交互步记满时发放。
	GetItems  string
	LostItems string

	// Source / Drop 收集步的来源（CollectList 的 NpcId / Droprate）：来源是任务
	// 采集物（MineNpc NpcType 153）或怪——点它 / 杀它按掉落率给一件任务物品；
	// 空＝不限来源（背包里凑够就算）。Drop 0＝表里没给，按必得；>1 当百分数。
	Source string
	Drop   float64
}

// Task 是目录里的一个任务（任务主表行）。
type Task struct {
	ID    int
	Title string // 客户端显示文本（构建时按 TitleId 解析）；没有文案的行不进目录

	// 主表列——Task_Accepted 已接记录行的来源（task_define.lua
	// accept_rec_* 列；除场景/线号外都是客户端文案键，不是文本）。
	Line           int // 任务线（accept_rec_line）
	SearchID       string
	TitleKey       string // TitleId
	TargetKey      string // TaskTargetId
	ContextKey     string // ContextId
	AcceptNpc      string // 接取 NPC
	SubmitNpc      string // 交付 NPC
	AcceptScene    int    // 接取场景
	SubmitScene    int    // 交付场景
	SubmitNpcEx    string // SubmitNpcEx 键
	CompleteDialog string // CompleteDialogId（"complete_<ID>;submit_<ID>"）
	Prize          string // 奖励串（Prize 域同号行；accept_rec_prize_base）
	Steps          []Step // 步骤行（nil＝无步骤数据）
	AcceptMovie    int    // AcceptMovie：接取后客户端播放的引导影像号（官服 m104 [0, 影像号, 4]；0＝无）

	// IsGuide 新手引导链任务（SearchID＝GuideSearchID）。
	IsGuide bool

	// AcceptMenuKey 接取行文案键——空＝客户端没有接取文案，官服不发 100
	// 接取行（多样本抓包实证 `100081264 CanAcceptMenu_81264 title_81264`
	// 只出现在有该键的任务上），只能服务端自动接取：链根任务进场景/
	// 首谈即接、前序任务提交后按 AutoAcceptID 链式接取。
	AcceptMenuKey string
	// ChainRoot 链根任务：无前置任务、无接取文案，且不是任何任务的
	// AutoAcceptID 目标——服务端自动接取（官服引导链首环 1340 在进场
	// 约 15 秒后自动接取、车夫的 1648 进城即接；本服另保留首谈即接）。
	ChainRoot bool
	// ChainDriven 链式目标：是某任务 AutoAcceptID 的任务（前序提交后自动接取）；
	// ChainFrom 是这些前序任务号。前序提交是它的隐式前置——真表 1894 条链式
	// 目标里 214 条没写 PreTaskLimit，其中 86 条带接取文案（「武林大会（二）」
	// 「偷懒的工人（二）」这类续篇），不认链的话对谁都直接可接。
	ChainDriven bool
	ChainFrom   []int
	// AutoAcceptID 本任务提交后服务端自动接取的任务。
	AutoAcceptID int
	// AutoSubmit 目标达成即自动提交（剧情任务＝剧情走完）。
	AutoSubmit bool

	// PreTasks 前置任务（主表 PreTaskLimit，分号分隔）：列了多个的是任一完成即可接
	// （分支写法——各分支的 NextTaskLimit 指回同一个任务；真表 88 个多前置任务无不
	// 如此；官服抓包实证：大号做完 821 时前置 820 / 827 只做了 820）。
	PreTasks []int
	// NextTasks 后续任务（主表 NextTaskLimit；只装载——后继接取另看 AutoAcceptID）。
	// 离开门派的指引链靠它往后走：fssoloworld school.go 从指引任务顺着第一条
	// 后继走到链尾。
	NextTasks []int

	// AcceptLimits 接取条件（主表 AcceptLimit，分号分隔）：rule/condition.ini 的
	// 条件号（公式号按 condition_formula.ini 展开），全部满足才可接——客户端
	// form_task_main task_limit_info 对 accept_rec_accept_limit 逐条
	// CanSatisfyCondition，一条不满足即不可接。真表七成半的任务带它（江湖声望、
	// 实力分档、门派 / 性别、已交任务…），是比前置任务更宽的一道闸。
	AcceptLimits []string
	// ReputeLimits 声望门槛（主表 AcceptReputationLimit："声望名|数值;…"）：
	// Repute_Record 该声望的数值 ≥ 数值（接取窗声望条显示的就是它）。
	ReputeLimits []ReputeLimit
	// ProgressReputes 进度声望门槛（主表 ReputationLimit："声望名|数值;…"；字段字典
	// 「声望限制新，接任务后无法完成进度」）：接了之后声望跌到线下的，目标进度不记。
	// 已接行第 22 列（accept_rec_repute_limit）客户端在提交窗里画的就是这一列，没写
	// 的声望回落 ReputeLimits。真表 77 行。
	ProgressReputes []ReputeLimit
	// NeedVip 主表 NeedVip＝1：江湖名俊才可接（accept_rec_vip，客户端
	// VipStatus 为 0 即不可接）。
	NeedVip bool

	// ---- 提交与生命周期列（主表；列只在 buildCatalog 一处读）----

	// SubmitLimits 提交条件（SubmitLimit 与 SubmitLimitNew 两列，分号分隔的条件号）：
	// 提交受理前过门槛口径——求得了且确实不满足的才拦，求不了的不拦（接取闸反过来，
	// 是严口径：见 fssoloworld taskgate.go）。
	SubmitLimits []string
	// Script 主表 TaskScript 列（如 task\active\task195.lua）：任务的专属脚本；空＝按号
	// 猜名（fssoloworld tasklua.go）。真表 246 行写了。
	Script string
	// RepeatType 重复类型（字段字典）：0 不重复 / 1 接任务起 RepeatPeriod 天一轮 /
	// 2 接任务起 RepeatPeriod 小时一轮 / 3 字典没有说明（真表 266 行，按 1 处理）。
	RepeatType int
	// RepeatPeriod 重复周期（RepeatPeriod；天或小时，可以是小数——真表一行 0.25）。
	RepeatPeriod float64
	// DayLimit 每日接取次数上限（CountDayLimit；0 不限，999 一类等于不限）。
	DayLimit int
	// TimeLimit 任务时限（TimeLimitLength，分钟；0 没有）。TimeLimitClear=1 的十行
	// 不按接起计时：到 ClearDayHour 点整清。
	TimeLimit      int
	TimeLimitClear int
	ClearDayHour   int
	// CanGiveup 能放弃（主表 CanGiveup：0 不能、1 能——与已接行第 11 列同极性：
	// 新手引导链 1340~1347、「拜入师门」41 都是 0；客户端那格为 0 时提示 9657
	// 「此任务不可放弃」。真表另有 2 行写 4，按能放弃）。
	CanGiveup bool
	// ShareType 分享类型（ShareType 列原样；分享未接）。
	ShareType int
	// Plot 所属剧情段号（Plot 列；0 没有）。
	Plot int
	// NotShowMenu 不显示的菜单（按位：1 接任务菜单、2 交任务菜单）。
	NotShowMenu int
	// TaskItemIDs 主表 TaskItemList（分号分隔的任务号；真表 1752 行，样例「送信·支」
	// 75771 写的就是自己的号）：用法没有字典说明，只装载。
	TaskItemIDs []int
	// EnterSchool 入门任务（EnterSchool=1，真表 39 行）：完成即拜入门派——门派取
	// task_school_lead.ini 的 EnterTaskList（fssoloworld school.go；官服
	// lua/task/task_baishi.lua 的 Task_After_Complete 调 nx_join_school）。已有门派
	// 的不能再接（npcTaskEntryGate）。
	EnterSchool bool
	// DramaAccept / DramaSubmit 接取 / 提交的剧情段键（原样；未接）。
	DramaAccept, DramaSubmit string
	// SceneID / SubFunction 任务场景号与步骤域指针（原样）。
	SceneID     int
	SubFunction string
	// Tiaozhan 挑战时限（TiaozhanTime，秒；0 没有）：已接行第 26 / 27 列
	// tiaozhan_begin / tiaozhan_time，客户端据此判能不能放弃。真表 19 行。
	Tiaozhan int
}

// dayLimitUnlimited CountDayLimit 到这个数就等于不限（字段注释「999 一类等于不限」）。
const dayLimitUnlimited = 999

// Repeatable 可重复任务：RepeatType ≠ 0，且写了周期（接起 n 天 / n 小时一轮）或每日
// 次数上限。周期 0 的轮与轮之间不等，只受每日次数约束（真表「解救人质」每日 20 次
// 这一类，真表 45 条）。周期 0 又没有每日上限的（真表 312 条：战场战绩类的记录任务、
// 带声望奖励的对话任务）按一次性处理——无间隔又无上限的可重复任务在本服的闸口径下能
// 无限刷，官服拿什么限没有依据，先不放开。
func (t Task) Repeatable() bool {
	return t.RepeatType != 0 && (t.RepeatPeriod > 0 || t.DayLimit > 0 && t.DayLimit < dayLimitUnlimited)
}

// HidesAcceptMenu 主表 NotShowMenu 带位 1：NPC 主窗不出这个任务的接取行。
func (t Task) HidesAcceptMenu() bool { return t.NotShowMenu&1 != 0 }

// HidesSubmitMenu 主表 NotShowMenu 带位 2：NPC 主窗不出这个任务的提交行。
func (t Task) HidesSubmitMenu() bool { return t.NotShowMenu&2 != 0 }

// ShowReputes 已接行第 22 列（accept_rec_repute_limit）的条目：进度声望门槛
// （ReputationLimit）优先，没写的声望回落接取门槛（AcceptReputationLimit），同一
// 声望只出一条。
func (t Task) ShowReputes() []ReputeLimit {
	if len(t.ProgressReputes) == 0 {
		return t.ReputeLimits
	}
	out := append([]ReputeLimit(nil), t.ProgressReputes...)
	for _, limit := range t.ReputeLimits {
		dup := false
		for _, have := range out {
			if have.Name == limit.Name {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, limit)
		}
	}
	return out
}

// ReputeLimit 一条声望门槛（主表 AcceptReputationLimit 的一项）。
type ReputeLimit struct {
	Name  string // 声望名（Repute_Record 行名，如 repute_jianghu）
	Count int64  // 需要的数值
}

// Gated 是否带接取门槛（前置任务 / 链式前序 / 接取条件 / 声望 / 名俊 / 拜师）——
// 没有的任务不过求值器。
func (t Task) Gated() bool {
	return len(t.PreTasks) > 0 || len(t.ChainFrom) > 0 || len(t.AcceptLimits) > 0 || len(t.ReputeLimits) > 0 ||
		t.NeedVip || t.EnterSchool
}

// Binding 记录一条 NPC↔任务关联。Source 标记数据来源：主表的接取/提交
// NPC 为 "quest-accept" / "quest-submit"；剧情段为 "storytasklist"。
// storytasklist 的**每行即剧情的一段**
// （同 StoryID 多行按行序为段序——引导抓包 story_482_1..5 与源表
// 5 行互证）：StoryID=剧情行 ID；ContextID/TitleID=该段窗的 m5 标题键
// （story_<sid>_N）与续行文本键（storymenu_<sid>_N）；LeaveTextID=离行
// 文本键（9607）。键本身，非文本。
type Binding struct {
	TaskID      int
	NPCConfigID string
	SceneID     string
	StoryID     string
	ContextID   string
	TitleID     string
	LeaveTextID string
	Source      string
}

// Catalog 是去重并索引后的任务目录。零值与 nil 接收者安全，
// 查询返回空结果（与 npcfunc.Registry 的约定一致）。
type Catalog struct {
	tasks    map[int]Task
	bindings []Binding
	byNPC    map[string][]Binding
	byTask   map[int][]Binding
	// plots 剧情段 → 关键任务（share/task/plot.ini；接取条件 Plot_Completed 的来源）。
	// 没有这张表为空。
	plots map[int][]int
}

// NewCatalog 组装目录：绑定按（规范化后的 NPC 配置 ID, 任务 ID,
// 剧情行 ID, 段上下文键）去重——同一剧情的多段行（storytasklist 合法
// 形态，story_<sid>_N）全部保留、行序即段序，同一 NPC 的绑定按任务
// ID 升序（稳定排序保段序）。非法条目（非正任务 ID、空 NPC ID）丢弃。
func NewCatalog(tasks map[int]Task, bindings []Binding) *Catalog {
	c := &Catalog{
		tasks:    make(map[int]Task, len(tasks)),
		bindings: make([]Binding, 0, len(bindings)),
		byNPC:    make(map[string][]Binding),
		byTask:   make(map[int][]Binding),
	}
	for id, task := range tasks {
		if id <= 0 {
			continue
		}
		task.ID = id
		c.tasks[id] = task
	}
	seen := make(map[Binding]bool, len(bindings))
	for _, binding := range bindings {
		binding.NPCConfigID = strings.TrimSpace(binding.NPCConfigID)
		binding.StoryID = strings.TrimSpace(binding.StoryID)
		binding.ContextID = strings.TrimSpace(binding.ContextID)
		if binding.TaskID <= 0 || binding.NPCConfigID == "" {
			continue
		}
		key := Binding{TaskID: binding.TaskID, NPCConfigID: normalize(binding.NPCConfigID),
			StoryID: binding.StoryID, ContextID: binding.ContextID}
		if seen[key] {
			continue
		}
		seen[key] = true
		c.bindings = append(c.bindings, binding)
		c.byNPC[key.NPCConfigID] = append(c.byNPC[key.NPCConfigID], binding)
		c.byTask[binding.TaskID] = append(c.byTask[binding.TaskID], binding)
	}
	for _, list := range c.byNPC {
		sort.SliceStable(list, func(i, j int) bool { return list[i].TaskID < list[j].TaskID })
	}
	return c
}

func (c *Catalog) TaskByID(id int) (Task, bool) {
	if c == nil {
		return Task{}, false
	}
	task, ok := c.tasks[id]
	return task, ok
}

// StepsForTask 任务的步骤行（步骤序升序）；无步骤数据或目录里没有该
// 任务返回 nil。
func (c *Catalog) StepsForTask(taskID int) []Step {
	if c == nil {
		return nil
	}
	return c.tasks[taskID].Steps
}

// BindingsForNPC 返回该 NPC（按配置 ID，大小写不敏感）的全部绑定，
// 按任务 ID 升序。
func (c *Catalog) BindingsForNPC(configID string) []Binding {
	if c == nil {
		return nil
	}
	source := c.byNPC[normalize(configID)]
	return append([]Binding(nil), source...)
}

// TasksForNPC 返回该 NPC 绑定的任务，按任务 ID 升序。
// 只有绑定、目录里没有该任务的行不计入（见 BindingsForNPC）；同一任务多条
// 剧情行只返回一次。
func (c *Catalog) TasksForNPC(configID string) []Task {
	if c == nil {
		return nil
	}
	bindings := c.byNPC[normalize(configID)]
	tasks := make([]Task, 0, len(bindings))
	seen := make(map[int]bool, len(bindings))
	for _, binding := range bindings {
		if seen[binding.TaskID] {
			continue
		}
		if task, ok := c.tasks[binding.TaskID]; ok {
			tasks = append(tasks, task)
			seen[binding.TaskID] = true
		}
	}
	return tasks
}

// StoryBindingFor 返回该 NPC 该任务的剧情绑定（storytasklist 来源、
// 首个带 StoryID 的行；无剧情行返回 ok=false）。
func (c *Catalog) StoryBindingFor(configID string, taskID int) (Binding, bool) {
	if c == nil {
		return Binding{}, false
	}
	for _, binding := range c.byNPC[normalize(configID)] {
		if binding.TaskID == taskID && binding.StoryID != "" {
			return binding, true
		}
	}
	return Binding{}, false
}

// StoryBindingsFor 返回该 NPC 该任务的全部剧情段（行序即段序；
// 无剧情行返回空）。
func (c *Catalog) StoryBindingsFor(configID string, taskID int) []Binding {
	if c == nil {
		return nil
	}
	var segments []Binding
	for _, binding := range c.byNPC[normalize(configID)] {
		if binding.TaskID == taskID && binding.StoryID != "" {
			segments = append(segments, binding)
		}
	}
	return segments
}

// ChainRootsFor 可由服务端自动接取的链根任务，按任务 ID 升序：无前置、
// 无接取文案、不是链式接取目标（有接取文案的任务走对话行由玩家接取）。
// guideOnly 只取新手引导链。nil 接收者安全。
func (c *Catalog) ChainRootsFor(guideOnly bool) []Task {
	if c == nil {
		return nil
	}
	tasks := make([]Task, 0, 16)
	for _, task := range c.tasks {
		if !task.ChainRoot || task.AcceptMenuKey != "" || (guideOnly && !task.IsGuide) {
			continue
		}
		tasks = append(tasks, task)
	}
	sort.Slice(tasks, func(i, j int) bool { return tasks[i].ID < tasks[j].ID })
	return tasks
}

// AcceptLimitIDs 目录里全部接取条件号与提交条件号（去重、升序）——规则表求值器
// 只为它们（及其公式闭包）建树。nil 接收者安全。
func (c *Catalog) AcceptLimitIDs() []string {
	if c == nil {
		return nil
	}
	set := make(map[string]bool)
	for _, task := range c.tasks {
		for _, id := range task.AcceptLimits {
			set[id] = true
		}
		for _, id := range task.SubmitLimits {
			set[id] = true
		}
	}
	ids := make([]string, 0, len(set))
	for id := range set {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// EachTask 遍历目录里的全部任务（任务号升序）；fn 返回 false 即停。nil 接收者
// 安全。
func (c *Catalog) EachTask(fn func(Task) bool) {
	if c == nil {
		return
	}
	ids := make([]int, 0, len(c.tasks))
	for id := range c.tasks {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		if !fn(c.tasks[id]) {
			return
		}
	}
}

// NPCsForTask 返回绑定到该任务的 NPC 配置 ID（保留原文大小写）。
func (c *Catalog) NPCsForTask(id int) []string {
	if c == nil {
		return nil
	}
	bindings := c.byTask[id]
	npcs := make([]string, 0, len(bindings))
	for _, binding := range bindings {
		npcs = append(npcs, binding.NPCConfigID)
	}
	return npcs
}

// Count 返回目录里的任务数。
func (c *Catalog) Count() int {
	if c == nil {
		return 0
	}
	return len(c.tasks)
}

// BindingCount 返回去重后的绑定数。
func (c *Catalog) BindingCount() int {
	if c == nil {
		return 0
	}
	return len(c.bindings)
}

// BoundNPCCount 返回有任务绑定的 NPC 数。
func (c *Catalog) BoundNPCCount() int {
	if c == nil {
		return 0
	}
	return len(c.byNPC)
}

var (
	richTextTag   = regexp.MustCompile(`<[^>]*>`)
	whitespaceRun = regexp.MustCompile(`\s+`)
)

// StripRichText 去除客户端富文本标记（<font …>、</font>、<br> 等）并
// 压缩空白，供日志与脚本展示；原文仍保留在 Task 字段里。
func StripRichText(text string) string {
	return strings.TrimSpace(whitespaceRun.ReplaceAllString(richTextTag.ReplaceAllString(text, " "), " "))
}

// normalize 与 npcfunc 相同：NPC 配置 ID 大小写不敏感。
func normalize(value string) string { return strings.ToLower(strings.TrimSpace(value)) }

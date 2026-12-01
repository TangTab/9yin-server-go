package eventbus

import "strings"

// 触发器词汇（官方 stagemodule 管线的定义面：TriggerDataModule 登记的
// StageTrigger——源事件 + 条件链 + 行为链 + 单发闸）。官方 loadres 全空，
// 定义经 Lua / API 运行时注入；fsgame 与 fssoloworld 两个宿主各挂自己的
// 条件 / 行为处理器（八 Processor 方言），词汇同一份。
//
// 九阴宿主（internal/fssoloworld/trigger.go）的两处扩展：
//   - StageCondition.Text   串值比较 / 过滤串（官方只有 int32 的 Value）
//   - StageBehavior.Items   物品清单（发物品 / 邮件附件）
//   - SourceMatches 的 Source 支持 "|" 多源

// StageTrigger 触发器定义（运行时注入面——官方经 Lua 脚本组装）。
type StageTrigger struct {
	ID         string           // 触发器号
	Source     string           // 源事件（player/npc/scene/area/buffer/item 六族 + 事件名；"|" 多源）
	Once       bool             // 单发
	Fires      int              // 已触发次数（宿主口径：官方 fsgame 按触发器计；九阴按玩家台账）
	Conditions []StageCondition // 条件链（全过才触发）
	Behaviors  []StageBehavior  // 行为链（按序执行）
}

// StageCondition 条件（八 Processor 的 Condition/Comparision 方言词汇）。
type StageCondition struct {
	Kind  string // prop/record/level/count…
	Prop  string
	Op    string // = != > >= < <=
	Value int32
	// Text 串值 / 过滤串（九阴扩展：book / learned 类条件写「属性=值,…」）。
	Text string
}

// StageItem 行为携带的一件物品（ID + 件数）。
type StageItem struct {
	ID  string
	Num int32
}

// StageBehavior 行为（八 Processor 方言词汇）。
type StageBehavior struct {
	Kind  string // ai/clone/common/record/property/object/notice/buff（九阴另有 jingmai/item/mail）
	Op    string // 子操作（如 set/add/summon/notice）
	Prop  string
	Value int32
	Text  string
	// Items 物品清单（九阴扩展：item give / mail send）。
	Items []StageItem
	// Deliver 物品发放方式（九阴扩展，item give 用）：auto（缺省＝入包，放不下
	// 转邮件）/ bag（只入包，放不下整条不触发）/ mail（只发邮件）。
	Deliver string
}

// SourceMatches 触发器的 Source 是否命中本次 (class, event)。官方方言
// 「<族>」＝该族全部事件，「<族>:<事件>」＝精确；九阴扩展 "|" 分隔多源
// （任一命中即中）。空 Source 不命中任何事件。
func SourceMatches(source, class, event string) bool {
	for _, alt := range strings.Split(source, "|") {
		alt = strings.TrimSpace(alt)
		if alt == "" {
			continue
		}
		if alt == class || alt == class+":"+event {
			return true
		}
	}
	return false
}

// SourceEvents Source 里精确写出的 (类, 事件) 对（登记源触发器时据此在总线
// 上订阅）；「<族>」泛源返回类名 + 空事件——宿主订阅该族全部事件时用。
func SourceEvents(source string) map[string]map[string]bool {
	out := map[string]map[string]bool{}
	for _, alt := range strings.Split(source, "|") {
		alt = strings.TrimSpace(alt)
		if alt == "" {
			continue
		}
		class, event, _ := strings.Cut(alt, ":")
		class, event = strings.TrimSpace(class), strings.TrimSpace(event)
		if class == "" {
			continue
		}
		if out[class] == nil {
			out[class] = map[string]bool{}
		}
		out[class][event] = true
	}
	return out
}

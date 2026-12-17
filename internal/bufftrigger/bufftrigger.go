// Package bufftrigger 内功 / 招式「事件触发」的只读装载：一个载体（buff 或招式）在某个
// 事件下按几率触发的效果表。
//
// 两张表都在数据根的 ini/Skill 下（Object/Property XML，一行一条）：
//
//	Buff_Trigger.xml           tools/datagen bufftrigger 的产物：按 buff / 招式描述解析，
//	                           数值取配置（状态逐级行的 LifeTime、冷却状态的 LifeTime、
//	                           damage_calculate 行点名的状态与等级）
//	Buff_Trigger_Override.xml  手维护订正，与产物同格式、按载体优先
//
// 官服把这类逻辑放在服务端专有的 EventProcess 表里（buff 逐级行只留编号），客户端树
// 拿不到；这里的行是按描述文本与配置重建的。描述解析在离线生成时做（internal/
// skilldesc 的 buffdesc），服务端运行期只读产物，Go 只留通用引擎（internal/fssoloworld
// 的 bufftrigger.go）。产物缺席时只有订正表里的行生效。
package bufftrigger

import (
	"encoding/xml"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/hiteffect"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"github.com/lizhanyin/9yin-server-go/internal/skilldesc"
)

// 表文件名（相对数据根的 ini/Skill，与命中受控三张表同目录）。
const (
	Dir          = hiteffect.Dir
	TriggerFile  = "Buff_Trigger.xml"
	OverrideFile = "Buff_Trigger_Override.xml"
)

// 事件（Trigger.Event）。引擎在这几个时刻对载体枚举行；载体身上别的时刻不触发。
const (
	EventHit   = "hit"   // 我打中了一个目标（招式命中；含被招架住的——那种 Cond 写 parried 才认）
	EventBeHit = "behit" // 我被打中
	EventParry = "parry" // 我招架住了别人的攻击
	EventCast  = "cast"  // 我开始出招
	EventDodge = "dodge" // 我闪避开了别人的攻击
)

// ExtraDamageLua 伤害动作行的兜底脚本（行上 Calc 非零）：引擎随 exe 带一份，脚本根里有
// 同名文件时以它为准。引擎先把伤害算好（triggerDamage），再调 on_trigger(self, carrier,
// event, other, skill, dealt, parried, damage, damage_type)，脚本 nx_damage 打出去。
const ExtraDamageLua = "bufftrigger/extra_damage.lua"

// 机器可判的条件（Trigger.Cond，逗号分隔）。表里写了这里没有的词，装载时报错——
// 表达不了的条件写进 Why 关着行，或改走 Lua。
const (
	CondUnparried = "unparried" // 这一击没被招架住
	CondParried   = "parried"   // 这一击被招架住了
	CondPlayer    = "player"    // 对方（目标 / 攻击者）是玩家
	CondCrit      = "crit"      // 这一击是暴击（hit / behit 两个事件点带这一位；招架住的、闪开的不可能是暴击）
	CondHPBelow   = "hp<"       // 自身气血低于 N%：hp<30
	CondMPBelow   = "mp<"       // 自身内力低于 N%
	CondMPAbove   = "mp>"       // 自身内力高于 N%
	CondDmg       = "dmg:"      // 这一击的伤害系：dmg:0 外功 / 1 刚 / 2 柔 / 3 阴 / 4 阳（被打是打来的那一击，打人是自己这一招的）
	CondBuff      = "buff:"     // 自身带着某个状态：buff:buf_xxx
)

// Trigger 一行（Buff_Trigger.xml / Buff_Trigger_Override.xml）。
type Trigger struct {
	ID    string // 载体：buff 的 ConfigID，或招式的 ConfigID
	Level int    // 载体等级；0 = 全部等级

	Event        string
	Enabled      bool
	Chance       int    // 百分比；缺省 100
	Cond         string // 机器可判的条件（见 Cond*）
	Why          string // 关着的原因（Enabled=false 时必写）
	Target       string // Add 的作用对象：skilldesc.TargetSelf（缺省）/ TargetAttacker / TargetVictim
	Add          string // 要挂的状态（ConfigID）
	AddLevel     int    // Add 的等级；0 = 跟载体等级
	DurMS        int    // 覆写 Add 的时长；0 = 状态逐级行的 LifeTime
	Heal         string // 直接回血：N 点 / N%max / N%cur
	MP           string // 直接回内力：同上
	CD           string // 冷却状态：在身期间这一行不再触发（时长取它逐级行的 LifeTime）
	CDMS         int    // 冷却毫秒（没写 CD 时的引擎内冷却）
	Count        int    // 满 N 次才执行（条件成立的事件每来一次计一次，执行后归零）；0 = 每次都判
	Lua          string // 兜底脚本（非空时调 on_trigger，不走通用动作）
	Calc         int    // 伤害计算行（Skill_DamageCalculate 的行号：公式号、伤害系、实参都在那一行）；引擎按招式命中的同一条结算，把伤害传给 on_trigger
	Source       string // desc 生成 / manual 人工
	Word, Clause string // 依据原文

	ord int // 同键的第几行（装载时编）

	fromOverride bool // 来自订正表（装载时编）：同键的序号产物、订正各数各的
}

// ResetOrd 清掉装载时按文件次序编的同键序号（生成器回读比对用）。
func (t *Trigger) ResetOrd() { t.ord = 0 }

// CondList 机器条件的列表（去空）。
func (t Trigger) CondList() []string {
	var out []string
	for _, part := range strings.Split(t.Cond, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// triggerKey 行键：事件、作用对象、挂的状态。同一载体在一个事件下可以有几行（挂不同的
// 状态、给不同的对象），同键的才互相顶替；ord 是同键的第几行（装载时编）。
type triggerKey struct{ event, target, add string }

func keyOf(t Trigger) triggerKey { return triggerKey{t.Event, t.Target, t.Add} }

// Catalog 两张表并好的一份只读目录。
type Catalog struct {
	triggers  map[string][]Trigger
	overrides int
	missing   bool // 产物缺席（只有订正行）
}

// All 一个载体某一等级的全部行（含关着的；引擎与审计用）。等级逐条回落（同 hiteffect
// 的效果行）：本等级的行 > 全部等级（Level=0）的行 > 低于它的最高等级的行；同键（事件、
// 对象、状态、同键序号）只留一条。产物在某一等级放了 Event="*" 的标记行（这一等级没有
// 触发）时，这一等级只认自己的行。
func (c *Catalog) All(id string, level int) []Trigger {
	if c == nil {
		return nil
	}
	all := c.triggers[id]
	if level < 1 {
		level = 1
	}
	exactOnly := false
	for _, t := range all {
		exactOnly = exactOnly || (t.Event == "*" && t.Level == level)
	}
	// score：本等级的行最大；全等级行记作 level（压过任何更低的等级）；其余记自己的等级。
	score := func(t Trigger) int {
		if t.Level == level {
			return 1 << 30
		}
		if t.Level == 0 {
			return level
		}
		return t.Level
	}
	type rowKey struct {
		triggerKey
		ord int
	}
	// 同键先出现的留着位置，后来的只在分更高时顶替内容。
	chosen, best := map[rowKey]int{}, map[rowKey]int{}
	var out []Trigger
	for _, t := range all {
		if t.Event == "*" || t.Level > level || (exactOnly && t.Level != level) {
			continue
		}
		k, sc := rowKey{keyOf(t), t.ord}, score(t)
		if at, seen := chosen[k]; seen {
			if best[k] >= sc {
				continue
			}
			out[at], best[k] = t, sc
			continue
		}
		out = append(out, t)
		chosen[k], best[k] = len(out)-1, sc
	}
	return out
}

// For 一个载体某一等级在某事件下该当生效的行（开着的；走脚本的与走通用动作的都在）。
func (c *Catalog) For(id string, level int, event string) []Trigger {
	var out []Trigger
	for _, t := range c.All(id, level) {
		if t.Enabled && t.Event == event {
			out = append(out, t)
		}
	}
	return out
}

// Has 载体有没有任何行（任意等级、含关着的）：没有的载体引擎不必枚举。
func (c *Catalog) Has(id string) bool {
	if c == nil {
		return false
	}
	return len(c.triggers[id]) > 0
}

// IDs 有行的载体 ConfigID（字典序）。
func (c *Catalog) IDs() []string {
	out := make([]string, 0, len(c.triggers))
	for id := range c.triggers {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// Each 遍历全部行（载体字典序、文件序；含关着的行与标记行）；visit 返回 false 中止。
func (c *Catalog) Each(visit func(Trigger) bool) {
	for _, id := range c.IDs() {
		for _, t := range c.triggers[id] {
			if !visit(t) {
				return
			}
		}
	}
}

// Count 行总数（生成＋订正，并表之后）；Overrides 其中来自订正表的行数；ProductMissing
// 产物缺席。
func (c *Catalog) Count() (total, overrides int, productMissing bool) {
	if c == nil {
		return 0, 0, true
	}
	for _, rows := range c.triggers {
		total += len(rows)
	}
	return total, c.overrides, c.missing
}

// ---- 装载 ----

// Load 装载一个数据根的 ini/Skill：产物缺席不算错（只有订正行生效）；订正表缺席也
// 不算错。目录里同 ID 的行首见胜出。
func Load(root string) (*Catalog, error) { return load(root, true) }

// LoadProduct 只装载生成产物、不并订正表（生成器回读产物用）。
func LoadProduct(root string) (*Catalog, error) { return load(root, false) }

func load(root string, withOverrides bool) (*Catalog, error) {
	cat := &Catalog{triggers: map[string][]Trigger{}}
	dir := filepath.Join(root, filepath.FromSlash(Dir))
	raw, err := res.ReadFile(filepath.Join(dir, filepath.FromSlash(TriggerFile)))
	if err != nil {
		cat.missing = true
	} else if err := cat.loadTriggers(raw, false); err != nil {
		return nil, fmt.Errorf("bufftrigger: %s: %w", TriggerFile, err)
	}
	if withOverrides {
		if raw, err = res.ReadFile(filepath.Join(dir, filepath.FromSlash(OverrideFile))); err == nil {
			if err := cat.loadTriggers(raw, true); err != nil {
				return nil, fmt.Errorf("bufftrigger: %s: %w", OverrideFile, err)
			}
		}
	}
	return cat, nil
}

var cache struct {
	mu    sync.Mutex
	tried string
	cat   *Catalog
	err   error // 最近一次 LoadDefault 的装载错（LoadErr）
}

// LoadDefault 数据根候选（hiteffect.Roots）里首个有着产物的；进程级缓存。哪个根都没有
// 时返回空目录（没有任何触发生效），不算错。
func LoadDefault() *Catalog {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	roots := hiteffect.Roots()
	cacheKey := strings.Join(roots, "\x00")
	if cacheKey == cache.tried {
		return cache.cat
	}
	cache.tried, cache.cat, cache.err = cacheKey, &Catalog{triggers: map[string][]Trigger{}}, nil
	for _, root := range roots {
		if _, err := res.Stat(filepath.Join(root, filepath.FromSlash(Dir), filepath.FromSlash(TriggerFile))); err != nil {
			continue
		}
		if cat, err := Load(root); err == nil {
			cache.cat = cat
		} else {
			cache.err = err
		}
		return cache.cat
	}
	return cache.cat
}

// Empty 空目录（没有任何触发生效）：测试夹具用它把既有用例同产物隔开。
func Empty() *Catalog { return &Catalog{} }

// Reset 清进程级缓存（测试缝：换数据根后强制重读）。
func Reset() {
	cache.mu.Lock()
	cache.tried, cache.cat = "", nil
	cache.mu.Unlock()
}

// LoadErr 最近一次 LoadDefault 的装载错（产物或订正表哪一行写坏了；nil＝没错）。出错时目录是
// 空的——没有任何触发生效；调用方拿它留痕，别让「改了表没反应」变成哑巴。
func LoadErr() error {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	return cache.err
}

// ---- 解析 ----

// propertyRows 一行一行的属性表（Object/Property XML）：元素名 Property 的全部属性。
func propertyRows(raw []byte) ([]map[string]string, error) {
	decoder := xml.NewDecoder(strings.NewReader(string(raw)))
	var out []map[string]string
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "Property" {
			continue
		}
		row := make(map[string]string, len(start.Attr))
		for _, a := range start.Attr {
			row[a.Name.Local] = a.Value
		}
		out = append(out, row)
	}
}

func (c *Catalog) loadTriggers(raw []byte, override bool) error {
	rows, err := propertyRows(raw)
	if err != nil {
		return err
	}
	for _, r := range rows {
		t, err := parseTrigger(r, override)
		if err != nil {
			return fmt.Errorf("载体 %s: %w", r["ID"], err)
		}
		c.put(t, override)
	}
	return nil
}

func parseTrigger(r map[string]string, override bool) (Trigger, error) {
	t := Trigger{ID: strings.TrimSpace(r["ID"]), Event: strings.ToLower(strings.TrimSpace(r["Event"])),
		Enabled: flag(r["Enabled"], true), Target: strings.TrimSpace(r["Target"]), Add: strings.TrimSpace(r["Add"]),
		Heal: strings.TrimSpace(r["Heal"]), MP: strings.TrimSpace(r["MP"]), CD: strings.TrimSpace(r["CD"]),
		Lua: strings.TrimSpace(r["Lua"]), Cond: strings.TrimSpace(r["Cond"]), Why: r["Why"],
		Word: r["Word"], Clause: r["Clause"], Source: strings.TrimSpace(r["Source"])}
	var err error
	if t.ID == "" {
		return t, fmt.Errorf("缺 ID")
	}
	if t.Source == "" {
		if override {
			t.Source = "manual"
		} else {
			t.Source = "desc"
		}
	}
	wildcard := false
	switch t.Event {
	case "*":
		// 产物里是「这一等级没有触发」的标记，订正表里是整批关；都只能关。
		if t.Enabled {
			return t, fmt.Errorf("Event=\"*\" 只用来关行")
		}
		wildcard = true
	case EventHit, EventBeHit, EventParry, EventCast, EventDodge:
	default:
		return t, fmt.Errorf("Event %q 不认识", t.Event)
	}
	for _, item := range []struct {
		name string
		to   *int
	}{{"Level", &t.Level}, {"AddLevel", &t.AddLevel}, {"DurMS", &t.DurMS}, {"CDMS", &t.CDMS}, {"Count", &t.Count}, {"Calc", &t.Calc}} {
		if *item.to, err = nonNegative(r[item.name], item.name); err != nil {
			return t, err
		}
	}
	if strings.TrimSpace(r["Chance"]) == "" {
		t.Chance = 100 // 没写 = 必中；显式写 0 是「提了几率没给数值」（关着的行）
	} else if t.Chance, err = nonNegative(r["Chance"], "Chance"); err != nil {
		return t, err
	}
	if t.Target == "" {
		t.Target = skilldesc.TargetSelf
	}
	if wildcard {
		return t, nil
	}
	if !knownTarget(t.Target) {
		return t, fmt.Errorf("Target %q 不认识", t.Target)
	}
	if strings.Contains(t.Add, ",") {
		return t, fmt.Errorf("Add 一行只挂一个状态（要挂几个写几行）")
	}
	for _, cond := range t.CondList() {
		if !knownCond(cond) {
			return t, fmt.Errorf("Cond %q 不认识", cond)
		}
	}
	if !validAmount(t.Heal) || !validAmount(t.MP) {
		return t, fmt.Errorf("Heal / MP 只认「N」「N%%max」「N%%cur」")
	}
	if !t.Enabled && t.Why == "" {
		return t, fmt.Errorf("关着的行要写 Why 说明原因")
	}
	return t, nil
}

func knownTarget(target string) bool {
	return target == skilldesc.TargetSelf || target == skilldesc.TargetAttacker || target == skilldesc.TargetVictim
}

// knownCond 机器条件的词：固定词，或「hp<30」「mp>40」这类带数的比较。
func knownCond(cond string) bool {
	for _, fixed := range []string{CondUnparried, CondParried, CondPlayer, CondCrit} {
		if cond == fixed {
			return true
		}
	}
	for _, prefix := range []string{CondHPBelow, CondMPBelow, CondMPAbove} {
		if rest, ok := strings.CutPrefix(cond, prefix); ok {
			_, err := strconv.Atoi(rest)
			return err == nil
		}
	}
	if rest, ok := strings.CutPrefix(cond, CondDmg); ok {
		n, err := strconv.Atoi(rest)
		return err == nil && n >= 0 && n <= 4
	}
	return strings.HasPrefix(cond, CondBuff) && len(cond) > len(CondBuff)
}

// validAmount 直接回复的写法：N 点，或 N%max（上限的百分比）、N%cur（当前值的百分比）。
func validAmount(s string) bool {
	if s == "" {
		return true
	}
	if strings.HasSuffix(s, "%max") || strings.HasSuffix(s, "%cur") {
		s = strings.TrimSuffix(strings.TrimSuffix(s, "%max"), "%cur")
	}
	_, err := strconv.ParseFloat(s, 64)
	return err == nil
}

// put 并入一行。override（订正表）：整批关行只留别的等级、这一档的标记留着（不回落低档）；
// 同事件同对象的行以它为准（键含同键序号）。
func (c *Catalog) put(t Trigger, override bool) {
	t.fromOverride = override
	atLevel := func(level int) Trigger {
		same := t
		same.Level = level
		return same
	}
	rows := c.triggers[t.ID]
	if t.Event == "*" {
		if !override {
			c.triggers[t.ID] = append(rows, t) // 产物里的标记：这一等级没有触发，挡住回落
			return
		}
		c.overrides++
		var kept []Trigger // 整批关：Level=0 是全部等级
		for _, old := range rows {
			if t.Level != 0 && old.Level != t.Level {
				kept = append(kept, old)
			}
		}
		if t.Level != 0 {
			kept = append(kept, t) // 这一档的标记留着：没有触发，也不回落低档
		}
		c.triggers[t.ID] = kept
		return
	}
	if override {
		c.overrides++
	}
	t.ord = sameKeyBefore(rows, t)
	if override && t.Level == 0 {
		// 全等级的订正：同键的逐级行逐个顶替（各自保留等级）——否则逐级行会压过它。之后照旧
		// 顶替 / 追加全等级的那一行（产物不会同时有全等级行与逐级行，手写的订正表可能遇到）。
		replaced := false
		for i := range rows {
			if keyOf(rows[i]) == keyOf(t) && rows[i].ord == t.ord && rows[i].Level != 0 {
				rows[i] = atLevel(rows[i].Level)
				replaced = true
			}
		}
		if !replaced {
			// 加行：载体是逐级的（有等级标记）时，有标记的每一档各落一行——全等级行在有标记的档被挡掉。
			for _, old := range rows {
				if old.Event == "*" && old.Level != 0 {
					rows = append(rows, atLevel(old.Level))
				}
			}
		}
	}
	for i := range rows {
		if keyOf(rows[i]) == keyOf(t) && rows[i].ord == t.ord && rows[i].Level == t.Level {
			rows[i] = t
			c.triggers[t.ID] = rows
			return
		}
	}
	c.triggers[t.ID] = append(rows, t)
}

// sameKeyBefore 同一来源、同一等级里这一行前面还有几行同键（事件、对象、状态）：订正表
// 里同键的第 n 行顶替产物里同键的第 n 行。
func sameKeyBefore(rows []Trigger, t Trigger) int {
	ord := 0
	for _, old := range rows {
		if keyOf(old) == keyOf(t) && old.Level == t.Level && old.fromOverride == t.fromOverride {
			ord++
		}
	}
	return ord
}

// ---- 取值助手 ----

// flag 缺省值：缺席或空取 fallback；其余 1 / true / yes 为真。
func flag(s string, fallback bool) bool {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return fallback
	}
	return s == "1" || s == "true" || s == "yes"
}

func nonNegative(s, name string) (int, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("%s=%q 不是非负整数", name, s)
	}
	return n, nil
}

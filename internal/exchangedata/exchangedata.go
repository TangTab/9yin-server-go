package exchangedata

// exchangedata.go 兑换表目录：share/item/exchangeitem.ini（[兑换ID] 节，实测
// 10586 节；每节的键至多出现一次）。商店里 capitalType=3 的货位按 shop.ini 第 8
// 列（exchangeID）指向这里的一节：
//
//	Item=id,count;id,count   需消耗的物品（全部交齐才能兑）
//	Prop=属性名,数值         需消耗的数值属性（CapitalType1 碎银 / CapitalType2
//	                           官银；其余是门派贡献、舞值、各职业技艺点等特殊货币）
//	Condition=条件ID         客户端本地判定的条件（form_exchange 里
//	                           condition_manager:CanSatisfyCondition，按玩家属性着色）
//	Condition2=条件ID,…     服务端判定的条件（开窗后 C2S 69 问、S2C 508 按
//	                           (条件ID, 是否显示, 是否满足) 三元组答）
//	ConditionType=0|1       多条件的关系（form_exchange 的「且 / 或」文案：0 且 1 或）
//	Filters=条件ID           含义未考证（落配置串第 10 域：在其中的条件不参与
//	                           「满足即隐藏」——见 ConfigString）
//	Type=0|1|2|3            兑换类型（form_exchange：1＝帮会建筑，另收 AddValue
//	                           的帮会建筑价；2 / 3 未考证）
//	AddValue=数值            帮会建筑附加价
//	BindStatus=1            兑出的物品绑定
//
// 散文件与 rep 层经 internal/mpq/res 路径式读取（weatherdata 同款：合法 UTF-8
// 直通，否则 GB18030 转码）。目录 nil 安全。

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// exchangeFile 兑换表在数据根下的相对路径。
const exchangeFile = "share/item/exchangeitem.ini"

// FilePath 兑换表在数据根下的相对路径（诊断面）。
func FilePath() string { return exchangeFile }

// Cost 一条物品消耗：Count 件 Item。
type Cost struct {
	Item  string
	Count int32
}

// PropCost 一条属性消耗：Prop 属性名要有 Value。本仓只认三币（CapitalType0..2，
// 按余额扣款）；其余属性（门派贡献 / 舞值…）没有建模，见到了整节拒兑——不是「只校验」
// （fssoloworld/npcexchange.go）。
type PropCost struct {
	Prop  string
	Value int64
}

// Entry 一节兑换定义。
type Entry struct {
	ID            string
	Type          int32
	AddValue      string
	BindStatus    int32
	Items         []Cost
	Props         []PropCost
	ConditionType int32
	Conditions    []int32
	Conditions2   []int32
	Filters       []int32
}

// Catalog 兑换目录（装载一次，进程生命周期只读；nil 安全）。
type Catalog struct {
	byID    map[string]*Entry
	Root    string // 胜出的数据根 / 显式档路径（诊断面）
	Missing bool   // 兑换表缺席
}

// Load 读显式的一份兑换表（env NINEYIN_EXCHANGE_INI；读不到报错——显式指名
// 的档缺席应当场知道）。
func Load(path string) (*Catalog, error) {
	raw, err := res.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("exchangedata: read %s: %w", path, err)
	}
	if !utf8.Valid(raw) {
		if decoded, derr := simplifiedchinese.GB18030.NewDecoder().Bytes(raw); derr == nil {
			raw = decoded
		}
	}
	c := &Catalog{byID: map[string]*Entry{}, Root: path}
	c.parse(string(raw))
	return c, nil
}

// LoadRoot 数据根装载。root 空或表缺席不报错——返回空目录并置 Missing（兑换是
// 表现层功能之上的玩法，缺表只让兑换货位不可兑，不该挡启动）。
func LoadRoot(root string) *Catalog {
	c := &Catalog{byID: map[string]*Entry{}, Root: root}
	if strings.TrimSpace(root) == "" {
		c.Missing = true
		return c
	}
	raw, err := res.ReadFile(filepath.Join(root, filepath.FromSlash(exchangeFile)))
	if err != nil {
		c.Missing = true
		return c
	}
	if !utf8.Valid(raw) {
		if decoded, derr := simplifiedchinese.GB18030.NewDecoder().Bytes(raw); derr == nil {
			raw = decoded
		}
	}
	c.parse(string(raw))
	return c
}

// parse 解析兑换表（INI 方言；脏值整行跳过，不挡其余节）。
func (c *Catalog) parse(text string) {
	var current *Entry
	for line := range splitLines(text) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "//") || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			id := strings.TrimSpace(line[1 : len(line)-1])
			if id == "" {
				current = nil
				continue
			}
			if _, dup := c.byID[id]; dup { // 同名重复节只认首见（官方 CIniFile 口径）
				current = nil
				continue
			}
			current = &Entry{ID: id}
			c.byID[id] = current
			continue
		}
		if current == nil {
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if !found {
			continue
		}
		key, value = strings.ToLower(strings.TrimSpace(key)), strings.TrimSpace(value)
		switch key {
		case "item":
			current.Items = parseCosts(value)
		case "prop":
			current.Props = parsePropCosts(value)
		case "condition":
			current.Conditions = parseInts(value)
		case "condition2":
			current.Conditions2 = parseInts(value)
		case "filters":
			current.Filters = parseInts(value)
		case "conditiontype":
			current.ConditionType = atoi32(value)
		case "type":
			current.Type = atoi32(value)
		case "addvalue":
			current.AddValue = value
		case "bindstatus":
			current.BindStatus = atoi32(value)
		}
	}
}

// parseCosts "id,count;id,count" → 物品消耗（缺数量的按 1 件；空段跳过）。
func parseCosts(value string) []Cost {
	var costs []Cost
	for _, part := range strings.Split(value, ";") {
		id, count, found := strings.Cut(strings.TrimSpace(part), ",")
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		n := int32(1)
		if found {
			if v, err := strconv.ParseInt(strings.TrimSpace(count), 10, 32); err == nil && v > 0 {
				n = int32(v)
			}
		}
		costs = append(costs, Cost{Item: id, Count: n})
	}
	return costs
}

// parsePropCosts "属性名,数值" → 属性消耗（单条；值非法的按 0）。
func parsePropCosts(value string) []PropCost {
	name, raw, _ := strings.Cut(value, ",")
	name = strings.TrimSpace(name)
	if name == "" {
		return nil
	}
	v, _ := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	return []PropCost{{Prop: name, Value: v}}
}

// parseInts "id,id,…" → 条件号列表（非法项跳过）。
func parseInts(value string) []int32 {
	var out []int32
	for _, part := range strings.Split(value, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(part)); err == nil {
			out = append(out, int32(n))
		}
	}
	return out
}

// atoi32 十进制整数（非法按 0）。
func atoi32(value string) int32 {
	n, _ := strconv.Atoi(strings.TrimSpace(value))
	return int32(n)
}

// splitLines 按行迭代（\r\n/\n）。
func splitLines(s string) func(func(string) bool) {
	return func(yield func(string) bool) {
		for len(s) > 0 {
			i := strings.IndexByte(s, '\n')
			var line string
			if i < 0 {
				line, s = s, ""
			} else {
				line, s = s[:i], s[i+1:]
			}
			line = strings.TrimSuffix(line, "\r")
			if !yield(line) {
				return
			}
		}
	}
}

// Lookup 按兑换号取节（号即节名；nil 目录 / 未知号 ok=false）。
func (c *Catalog) Lookup(id int32) (*Entry, bool) {
	if c == nil {
		return nil, false
	}
	e, ok := c.byID[strconv.Itoa(int(id))]
	return e, ok
}

// Len 目录条数。
func (c *Catalog) Len() int {
	if c == nil {
		return 0
	}
	return len(c.byID)
}

// IDs 全部兑换号（键名升序；GM 列举用）。
func (c *Catalog) IDs() []string {
	if c == nil {
		return nil
	}
	ids := make([]string, 0, len(c.byID))
	for id := range c.byID {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// ItemString 物品消耗的表值形（"id,count;id,count"；诊断面）。
func (e *Entry) ItemString() string {
	items := make([]string, len(e.Items))
	for i, cost := range e.Items {
		items[i] = cost.Item + "," + strconv.Itoa(int(cost.Count))
	}
	return strings.Join(items, ";")
}

// ConfigString 开窗配置串：客户端 exchange_item_manager:InitCurExchangeData 的
// 入参（FxGameLogic.dll 反汇编定版——按 `|` 切开必须正好 11 域，否则整串作废）：
//
//	0 Type  1 AddValue  2 BindStatus  3 Item(id,count;…)  4 ShowBind
//	5 ExchangeBind  6 ConditionType  7 Condition(id,…)  8 Condition2(id,…)
//	9 Filters(id,…)  10 Prop(name,value;…)
//
// 第 7 / 8 域是条件号列表，第 9 域（Filters）里的号在客户端取条件列表时标记为 0
// （恒显示），其余标 1（满足即隐藏）。ShowBind / ExchangeBind 表里没有对应键：
// 兑出物绑定时 ShowBind=1 让兑换窗显示绑定说明，ExchangeBind 恒 0（说明文案取
// ui_gpsd_bdfc_002 那条）。
func (e *Entry) ConfigString() string {
	props := make([]string, len(e.Props))
	for i, cost := range e.Props {
		props[i] = cost.Prop + "," + strconv.FormatInt(cost.Value, 10)
	}
	showBind := int32(0)
	if e.BindStatus > 0 {
		showBind = 1
	}
	fields := []string{
		strconv.Itoa(int(e.Type)),
		e.AddValue,
		strconv.Itoa(int(e.BindStatus)),
		e.ItemString(),
		strconv.Itoa(int(showBind)),
		"0",
		strconv.Itoa(int(e.ConditionType)),
		joinInts(e.Conditions),
		joinInts(e.Conditions2),
		joinInts(e.Filters),
		strings.Join(props, ";"),
	}
	return strings.Join(fields, "|")
}

// joinInts 逗号拼接（空列表＝空串）。
func joinInts(values []int32) string {
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = strconv.Itoa(int(v))
	}
	return strings.Join(parts, ",")
}

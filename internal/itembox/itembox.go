// Package itembox 礼盒内容物配置：2433 线（official-2433-b-line）开包三源的
// 仓内配置形态——tools/boxgen（boxgen.py build / itemboxes）生成数据根的
// ini/Item/item_boxes.xml（仓内先落 testdata/ 散文件，验证后并入 b006.rep 层；部署根
// 同位），服务端经资源仓读，运行时零对 share/drop 的依赖。
//
// 三块：
//   - Box       箱 → 固定全发清单（按箱子描述文案重建的对照，优先级最高）；
//     条目两种：Item 道具行（占包位）与 Special 特殊行（名俊天数 / 修为 /
//     真气 / 碎银——公告口径的直发值，不占包位）；
//   - Package   DropID → 带权条目（每次 roll 按权重抽 1 条，数量 Min..Max
//     均匀取，同物品合并；不支持特殊行）；
//   - Fallback  缺包兜底阶梯——引用到的包不在 Package 里时用它 roll；空表
//     即「未配置的箱拒收」。
//
// 没有内置回落：文件不在 / 解不动，Resolve 返回错误并负面缓存，使用链开包
// 一律拒收（宿主启动期与每次使用各留一笔痕）。
//
// 解析序（logicclass.Resolve 同款的自包含规则）：
//
//	NINEYIN_ITEM_BOXES  配置文件显式覆盖
//	数据根 ini/Item/item_boxes.xml（NINEYIN_DATA_ROOT / 部署 Res / 仓内
//	                          testdata 候选，首个有档的胜出）
//
// 键一律小写比较（ItemBox 行 ID 1,231 个含大写）。箱 → DropID 的映射不在
// 本表（模板行 DropID / CompensateItemRec 自带）；使用链接线见
// internal/fssoloworld/itembox.go。
package itembox

import (
	"encoding/xml"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

const (
	// relPath 配置在数据根的位置：与 ini/Item 的物品模板档同目录。
	relPath = "ini/Item/item_boxes.xml"
	// explicitEnv 配置文件显式覆盖；dataRootEnv 数据根显式指定。
	explicitEnv = "NINEYIN_ITEM_BOXES"
	dataRootEnv = "NINEYIN_DATA_ROOT"
)

// Reward 箱内容对照的一条：固定发 Amount 件（源表 min=max，2433 取 max）。
// Kind 非空＝特殊行（官网公告的「名俊 N 天 / 修为 / 真气 / 碎银」口径，
// tool_item.xml 产物面没有对应道具可引）：Item 空、Amount 语义随 Kind
// （vip＝天数、faculty/zhenqi＝点数、money＝两）。
type Reward struct {
	Item   string
	Amount int
	Kind   string
}

// Entry 权重包的一条：按 Weight 抽中后数量在 Min..Max 均匀取。
type Entry struct {
	Item   string
	Min    int
	Max    int
	Weight int
}

// Grant 一次开包落定的一件发放（Kind 语义同 Reward）。
type Grant struct {
	Item   string
	Amount int
	Kind   string
}

// specialKinds 特殊行白名单（kind → 语义注释）。权重包不支持特殊行——
// 概率特殊发放不在配置面（公告里概率项都进了 Package 的道具条目）。
var specialKinds = map[string]string{
	"vip":     "江湖名俊天数",
	"faculty": "修为点数",
	"zhenqi":  "真气点数",
	"money":   "碎银两数",
}

// specialKindNames 白名单的展示串（报错用；maps.Keys 是迭代器，直接 %v 打出来是地址）。
var specialKindNames = strings.Join(slices.Sorted(maps.Keys(specialKinds)), ", ")

// maxSpecialAmount 特殊行数量上限：名俊天数落 int32，四类统一按它设界。
const maxSpecialAmount = math.MaxInt32

// Table 解析后的配置表（只读；零值/nil 的查询恒空）。
type Table struct {
	path     string
	boxes    map[string][]Reward
	packages map[string][]Entry
	fallback []Entry
}

// Size 表规模（诊断面）。Specials 是特殊行条数（含在 Rewards 里）。
type Size struct {
	Boxes       int
	Rewards     int
	Specials    int
	Packages    int
	Entries     int
	FallbackLen int
}

// ---- XML 方言 ----

type rewardXML struct {
	ID     string `xml:"id,attr"`
	Amount int    `xml:"amount,attr"`
}

// specialXML Box 下的特殊行：<Special kind="vip" amount="30"/>——与 <Item>
// 并列，固定全发，不占包位。
type specialXML struct {
	Kind   string `xml:"kind,attr"`
	Amount int    `xml:"amount,attr"`
}

type entryXML struct {
	ID     string `xml:"id,attr"`
	Min    int    `xml:"min,attr"`
	Max    int    `xml:"max,attr"`
	Weight int    `xml:"weight,attr"`
}

type itemBoxesDoc struct {
	XMLName xml.Name `xml:"ItemBoxes"`
	Box     []struct {
		ID      string       `xml:"id,attr"`
		Item    []rewardXML  `xml:"Item"`
		Special []specialXML `xml:"Special"`
	} `xml:"Box"`
	Package []struct {
		ID   string     `xml:"id,attr"`
		Item []entryXML `xml:"Item"`
	} `xml:"Package"`
	Fallback struct {
		Item []entryXML `xml:"Item"`
	} `xml:"Fallback"`
}

// Parse 解析生成器产物。配置是生成物，坏行响亮失败（不静默丢条目）：
// 重复键、空 ID、非正数量/权重、区间倒置都是错误。
func Parse(data []byte) (*Table, error) {
	var doc itemBoxesDoc
	if err := xml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("item_boxes.xml: %w", err)
	}
	table := &Table{
		boxes:    make(map[string][]Reward, len(doc.Box)),
		packages: make(map[string][]Entry, len(doc.Package)),
	}
	for _, box := range doc.Box {
		key := strings.ToLower(box.ID)
		if key == "" {
			return nil, fmt.Errorf("item_boxes.xml: Box 缺 id")
		}
		if _, dup := table.boxes[key]; dup {
			return nil, fmt.Errorf("item_boxes.xml: Box %q 重复", box.ID)
		}
		list := make([]Reward, 0, len(box.Item)+len(box.Special))
		for _, item := range box.Item {
			if item.ID == "" || item.Amount < 1 {
				return nil, fmt.Errorf("item_boxes.xml: Box %q 条目 %q 数量 %d 非法", box.ID, item.ID, item.Amount)
			}
			list = append(list, Reward{Item: item.ID, Amount: item.Amount})
		}
		for _, sp := range box.Special {
			if _, ok := specialKinds[sp.Kind]; !ok {
				return nil, fmt.Errorf("item_boxes.xml: Box %q 特殊行 kind %q 不在白名单 %s", box.ID, sp.Kind, specialKindNames)
			}
			if sp.Amount < 1 || sp.Amount > maxSpecialAmount {
				return nil, fmt.Errorf("item_boxes.xml: Box %q 特殊行 %s 数量 %d 非法", box.ID, sp.Kind, sp.Amount)
			}
			list = append(list, Reward{Kind: sp.Kind, Amount: sp.Amount})
		}
		table.boxes[key] = list
	}
	for _, pack := range doc.Package {
		key := strings.ToLower(pack.ID)
		if key == "" {
			return nil, fmt.Errorf("item_boxes.xml: Package 缺 id")
		}
		if _, dup := table.packages[key]; dup {
			return nil, fmt.Errorf("item_boxes.xml: Package %q 重复", pack.ID)
		}
		list, err := parseEntries("Package "+pack.ID, pack.Item)
		if err != nil {
			return nil, err
		}
		table.packages[key] = list
	}
	fallback, err := parseEntries("Fallback", doc.Fallback.Item)
	if err != nil {
		return nil, err
	}
	table.fallback = fallback
	return table, nil
}

func parseEntries(where string, items []entryXML) ([]Entry, error) {
	list := make([]Entry, 0, len(items))
	for _, item := range items {
		if item.ID == "" || item.Weight < 1 || item.Min < 1 || item.Max < item.Min {
			return nil, fmt.Errorf("item_boxes.xml: %s 条目 %+v 非法（须 id 非空、weight≥1、min≥1、max≥min）", where, item)
		}
		list = append(list, Entry{Item: item.ID, Min: item.Min, Max: item.Max, Weight: item.Weight})
	}
	return list, nil
}

// Load 读数据根下的配置文件并解析（经资源仓：散文件与 b00N.rep 层同一视图）。
func Load(path string) (*Table, error) {
	data, err := res.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("itembox: 读 %s: %w", path, err)
	}
	table, err := Parse(data)
	if err != nil {
		return nil, fmt.Errorf("itembox: %s: %w", path, err)
	}
	table.path = path
	return table, nil
}

// Source 来源描述（"item_boxes:<路径>"；Parse 直解的表为 "item_boxes:"）。
func (t *Table) Source() string {
	if t == nil {
		return ""
	}
	return "item_boxes:" + t.path
}

// ---- 解析（进程级缓存） ----

var (
	mu      sync.Mutex
	tried   string
	cached  *Table
	loadErr error
)

// Resolve 配置表（进程级缓存）：NINEYIN_ITEM_BOXES 显式覆盖 > 各数据根候选
// 下的 ini/Item/item_boxes.xml（首个有档的胜出）。没有内置回落——缺档 /
// 解不动都返回错误并负面缓存（配置静态，不逐次重读）；缓存键 = 两个环境变量。
func Resolve() (*Table, error) {
	explicit, dataRoot := env(explicitEnv), env(dataRootEnv)
	key := explicit + "\x00" + dataRoot
	mu.Lock()
	defer mu.Unlock()
	if key == tried {
		return cached, loadErr
	}
	tried, cached, loadErr = key, nil, nil
	var candidates []string
	if explicit != "" {
		candidates = []string{explicit}
	} else {
		for _, dir := range dataRoots() {
			candidates = append(candidates, filepath.Join(dir, filepath.FromSlash(relPath)))
		}
	}
	for _, path := range candidates {
		if _, err := res.Stat(path); err != nil {
			continue
		}
		cached, loadErr = Load(path) // 有档但解不动：负面缓存，不逐次重读
		return cached, loadErr
	}
	loadErr = fmt.Errorf("itembox: 数据根没有 %s（礼盒开包一律拒收；python -I tools/boxgen/boxgen.py itemboxes 生成后放到数据根；%s 未设时找 Res / 仓内 testdata）",
		relPath, dataRootEnv)
	return nil, loadErr
}

// reset 清缓存（测试缝：换环境变量 / 夹具后强制重解析）。
func reset() {
	mu.Lock()
	tried, cached, loadErr = "", nil, nil
	mu.Unlock()
}

// dataRoots 数据根候选（按优先序；logicclass.dataRoots 同款）。
func dataRoots() []string {
	var out []string
	if v := env(dataRootEnv); v != "" {
		out = append(out, v)
	}
	return append(out, "Res", "../Res", "../../Res", ".", "..", "../..",
		"testdata", "../testdata", "../../testdata")
}

func env(name string) string { return strings.TrimSpace(os.Getenv(name)) }

// ---- 取值面 ----

// Contents 箱的内容对照（箱 configId，不分大小写）；无则 nil。返回拷贝。
func (t *Table) Contents(boxID string) []Reward {
	if t == nil {
		return nil
	}
	list, ok := t.boxes[strings.ToLower(strings.TrimSpace(boxID))]
	if !ok {
		return nil
	}
	return append([]Reward(nil), list...)
}

// Pack 权重包（DropID，不分大小写）；无则 nil。返回拷贝。
func (t *Table) Pack(dropID string) []Entry {
	if t == nil {
		return nil
	}
	list, ok := t.packages[strings.ToLower(strings.TrimSpace(dropID))]
	if !ok {
		return nil
	}
	return append([]Entry(nil), list...)
}

// Fallback 缺包兜底阶梯（空表＝缺包的箱拒收）。返回拷贝。
func (t *Table) Fallback() []Entry {
	if t == nil {
		return nil
	}
	return append([]Entry(nil), t.fallback...)
}

// Size 表规模。
func (t *Table) Size() Size {
	if t == nil {
		return Size{}
	}
	size := Size{Boxes: len(t.boxes), Packages: len(t.packages), FallbackLen: len(t.fallback)}
	for _, list := range t.boxes {
		size.Rewards += len(list)
		for _, reward := range list {
			if reward.Kind != "" {
				size.Specials++
			}
		}
	}
	for _, list := range t.packages {
		size.Entries += len(list)
	}
	return size
}

// ---- 抽取（2433 DropPacks.roll 同算法，rolls 恒 1；差别只在区间宽度为 1
// 时不掷第 2 次——2433 恒掷两次、结果丢掉，分布等价） ----

// Fixed 内容对照转发放清单（固定全发；特殊行按 Kind 原样透传）。
func Fixed(list []Reward) []Grant {
	out := make([]Grant, 0, len(list))
	for _, reward := range list {
		out = append(out, Grant{Item: reward.Item, Amount: reward.Amount, Kind: reward.Kind})
	}
	return out
}

// Roll 单次抽取：按权重抽 1 条（rnd 第 1 掷在 [0,1) 落到累计权重区间），
// 数量 Min + rnd 第 2 掷 × (Max-Min+1) 取整并夹回区间。无有效权重 / rnd
// 为 nil 返回 nil。
func Roll(entries []Entry, rnd func() float64) []Grant {
	total := 0
	for i := range entries {
		total += entries[i].Weight
	}
	if total <= 0 || rnd == nil {
		return nil
	}
	cursor := int(rnd() * float64(total))
	index := len(entries) - 1
	for i := range entries {
		cursor -= entries[i].Weight
		if cursor < 0 {
			index = i
			break
		}
	}
	picked := entries[index]
	amount := picked.Min
	if spread := picked.Max - picked.Min + 1; spread > 1 {
		amount += int(rnd() * float64(spread))
		amount = max(min(amount, picked.Max), picked.Min)
	}
	return []Grant{{Item: picked.Item, Amount: amount}}
}

// Merge 把 more 并进 grants：同物品数量相加（原地改 grants 的元素），新物品
// 追加在后，顺序按首见。
// Merge 同件合并（数量相加、首见顺序）。按 Item＋Kind 认件：特殊行的 Item 都是
// 空串，只看 Item 会把名俊天数和修为点数并成一条。
func Merge(grants []Grant, more ...Grant) []Grant {
	out := grants
	for _, grant := range more {
		merged := false
		for i := range out {
			if out[i].Item == grant.Item && out[i].Kind == grant.Kind {
				out[i].Amount += grant.Amount
				merged = true
				break
			}
		}
		if !merged {
			out = append(out, grant)
		}
	}
	return out
}

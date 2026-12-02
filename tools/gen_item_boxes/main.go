// gen_item_boxes 礼盒内容物配置生成器：2433 线（official-2433-b-line）的
// 开包三源 → 数据根 ini/Item/item_boxes.xml（仓内先落 testdata/ 散文件，
// 验证后并入 b006.rep 层；服务端经资源仓读，没有内置回落——缺档开包一律
// 拒收并报错）。
//
// 源（-root 数据根，缺省正式部署 go2 的 Res——两分支共用）：
//
//	share/drop/box_contents.json  箱 → 固定全发清单（tools/boxgen/boxgen.py 按客户端
//	                              desc 描述还原；解不出的箱沿用 2433 线旧表的 legacy 条目。
//	                              还原产物落仓内 testdata/share/drop/，用 -contents 指过去）
//	share/drop/drops_mvp.json     DropID → 带权条目；只保留被箱类行引用到的包
//	                              （全量 5,328 包里 NPC 掉落占绝大多数）
//	ini/Item/ItemBox.xml          箱类模板行：引用集 = DropID ∪ CompensateItemRec
//	                              的 ref（`<条件Id>,<ref>;…`）
//
// 按条件分支 / 随机取一的箱不在这张表里：tools/boxgen 给它们生成物品脚本
// lua/item/box/<箱号>.lua（共用 box_runtime.lua），Box 族预检见到脚本就让位
// （internal/fssoloworld/itembox.go）。
//
// 缺包兜底阶梯在 2433 是 Go 常量（cmd/protocol-probe/item_drop_packs.go
// dropFallbackLadder，箱包偏高档），这里照抄进 <Fallback>——运行时引用到的
// 包不在配置里就用它 roll；清空即「未配置的箱拒收不扣件」。
//
// 口径：键一律小写（ItemBox 行 ID 1,231 个含大写；box_contents 有 5 个键
// 仅大小写不同）；开出物 ID 按模板行规范大小写（物品目录查找是精确匹配，
// 大小写不符运行时发不出）。条目校验同 2433 装载器：包条目 item 非空且
// weight>0、min≥1、max≥min、max≤999；箱条目 item 非空且数量 ≥1——2433
// 另把数量 >999 的箱条目静默丢弃，实际数据里那是正经内容（演武丹×2000、
// 暗器弹药×100000），本表照录，放不放得下由使用链的整单容量预检判。
//
// 箱子互含成环的条目剔除（dropBoxCycles）：2433 重建表里有 2 个箱子把自身
// 列进了内容物——开了扣 1 件又发回自身，无限刷（一个还搭着稀世珍宝箱）。
//
// 输出按键排序，同一份源两次生成逐字节一致；XML 头带三份源的 md5。
//
// 用法：go run ./tools/gen_item_boxes [-root <Res>] [-out <xml>]
package main

import (
	"bytes"
	"crypto/md5"
	"encoding/json"
	"encoding/xml"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type rewardJSON struct {
	Item string `json:"item"`
	Min  int    `json:"min"`
	Max  int    `json:"max"`
}

type entryJSON struct {
	Item   string `json:"item"`
	Min    int    `json:"min"`
	Max    int    `json:"max"`
	Weight int    `json:"weight"`
}

// fallbackLadder 2433 DropPacks 缺包兜底阶梯（item_drop_packs.go
// dropFallbackLadder 原样）。
var fallbackLadder = []entryJSON{
	{"yaopin_00100", 1, 2, 50},
	{"yaopin_00300", 1, 2, 30},
	{"yaopin_00500", 1, 1, 15},
	{"yaopin_00700", 1, 1, 5},
}

func main() {
	root := flag.String("root", `E:/Game/9yin/9yin-server-go2/Res`, "数据根（含 share/drop 与 ini/Item）")
	out := flag.String("out", "", "输出 XML（默认 testdata/ini/Item/item_boxes.xml）")
	contentsFlag := flag.String("contents", "", "箱内容对照 JSON（默认 <root>/share/drop/box_contents.json；tools/boxgen 的还原产物在仓内 testdata/share/drop/）")
	flag.Parse()
	if *out == "" {
		exe, err := os.Getwd() // go run 时 cwd=仓库根
		if err != nil {
			fatal(err)
		}
		*out = filepath.Join(exe, "testdata", "ini", "Item", "item_boxes.xml")
	}

	contentsPath := *contentsFlag
	if contentsPath == "" {
		contentsPath = filepath.Join(*root, "share", "drop", "box_contents.json")
	}
	packsPath := filepath.Join(*root, "share", "drop", "drops_mvp.json")
	itemDir := filepath.Join(*root, "ini", "Item")
	boxPath := filepath.Join(itemDir, "ItemBox.xml")
	contentsRaw, packsRaw := readAll(contentsPath), readAll(packsPath)

	var contents struct {
		Boxes map[string][]rewardJSON `json:"boxes"`
	}
	mustJSON(contentsRaw, contentsPath, &contents)
	var packs struct {
		Packages map[string][]entryJSON `json:"packages"`
	}
	mustJSON(packsRaw, packsPath, &packs)

	// 模板行：全物品 ID（开出物规范大小写 / 目录缺席统计）+ 箱类引用集。
	canonical := map[string]string{} // 小写 ID → 模板行原样
	files, _ := filepath.Glob(filepath.Join(itemDir, "*.xml"))
	for _, file := range files {
		for _, id := range templateIDs(readAll(file)) {
			canonical[strings.ToLower(id)] = id
		}
	}
	referenced := map[string]bool{}
	boxRaw, boxErr := os.ReadFile(boxPath)
	// ItemBox.xml 缺席就不按引用过滤（权重包保留全量），并记下来提示。
	filter := boxErr == nil
	if filter {
		referenced = boxReferences(boxRaw)
	}
	stats := report{canonical: canonical}

	// 箱内容对照：键小写，条目按源表顺序；键按序处理——小写后撞键的合并
	// 顺序才不随 map 迭代序漂。
	boxes := map[string][]rewardJSON{}
	for _, key := range sortedKeys(contents.Boxes) {
		var kept []rewardJSON
		for _, reward := range contents.Boxes[key] {
			if reward.Item == "" || reward.Max < 1 {
				stats.boxDropped++
				continue
			}
			kept = append(kept, rewardJSON{Item: stats.itemID(reward.Item), Max: reward.Max})
		}
		if len(kept) == 0 {
			continue
		}
		lower := strings.ToLower(key)
		if _, clash := boxes[lower]; clash {
			stats.boxMerged++
		}
		boxes[lower] = append(boxes[lower], kept...)
	}
	for _, dropped := range dropBoxCycles(boxes) {
		stats.cycles = append(stats.cycles, dropped)
	}
	for _, list := range boxes {
		stats.boxEntries += len(list)
	}
	stats.boxes = len(boxes)

	// 权重包：只保留被箱类行引用到的（键按序处理，撞键先到者胜）。
	packages := map[string][]entryJSON{}
	for _, key := range sortedKeys(packs.Packages) {
		list := packs.Packages[key]
		stats.packsRead++
		stats.packEntriesRead += len(list)
		if filter && !referenced[strings.ToLower(key)] {
			continue
		}
		var kept []entryJSON
		for _, entry := range list {
			if entry.Item == "" || entry.Weight <= 0 || entry.Min < 1 || entry.Max < entry.Min || entry.Max > 999 {
				stats.packDropped++
				continue
			}
			kept = append(kept, entryJSON{Item: stats.itemID(entry.Item), Min: entry.Min, Max: entry.Max, Weight: entry.Weight})
		}
		if len(kept) == 0 {
			continue
		}
		lower := strings.ToLower(key)
		if _, clash := packages[lower]; clash {
			stats.packClash++ // 小写撞键（运行时查表不分大小写，只能留一份）：先到者胜
			continue
		}
		packages[lower] = kept
		stats.packEntries += len(kept)
	}
	stats.packs = len(packages)
	stats.referenced = len(referenced)
	for ref := range referenced {
		if _, ok := packages[ref]; !ok {
			stats.packsMissing++
		}
	}
	for i := range fallbackLadder {
		fallbackLadder[i].Item = stats.itemID(fallbackLadder[i].Item)
	}

	var b strings.Builder
	b.WriteString("<?xml version=\"1.0\" encoding=\"utf-8\"?>\n")
	b.WriteString("<!-- 礼盒内容物配置（tools/gen_item_boxes 生成；请勿手改）：share/drop/box_contents.json\n")
	b.WriteString("     （箱 → 固定全发，tools/boxgen 按客户端 desc 描述还原）+ drops_mvp.json 中被箱类行引用的权重包 +\n")
	b.WriteString("     缺包兜底阶梯。键小写；\n")
	b.WriteString("     箱条目数量照录源表（含 >999 的大额条目），放不放得下由使用链整单容量预检判；\n")
	fmt.Fprintf(&b, "     箱子互含成环的条目剔除 %d 条（源表重建缺陷，开了会无限刷）。 -->\n", len(stats.cycles))
	fmt.Fprintf(&b, "<ItemBoxes boxes=\"%d\" entries=\"%d\" packages=\"%d\" packEntries=\"%d\" source=%q>\n",
		stats.boxes, stats.boxEntries, stats.packs, stats.packEntries,
		fmt.Sprintf("box_contents.json md5=%x; drops_mvp.json md5=%x; ItemBox.xml md5=%x",
			md5.Sum(contentsRaw), md5.Sum(packsRaw), md5.Sum(boxRaw)))
	for _, key := range sortedKeys(boxes) {
		fmt.Fprintf(&b, "  <Box id=\"%s\">\n", attr(key))
		for _, reward := range boxes[key] {
			fmt.Fprintf(&b, "    <Item id=\"%s\" amount=\"%d\"/>\n", attr(reward.Item), reward.Max)
		}
		b.WriteString("  </Box>\n")
	}
	for _, key := range sortedKeys(packages) {
		fmt.Fprintf(&b, "  <Package id=\"%s\">\n", attr(key))
		for _, entry := range packages[key] {
			fmt.Fprintf(&b, "    <Item id=\"%s\" min=\"%d\" max=\"%d\" weight=\"%d\"/>\n", attr(entry.Item), entry.Min, entry.Max, entry.Weight)
		}
		b.WriteString("  </Package>\n")
	}
	b.WriteString("  <Fallback>\n")
	for _, entry := range fallbackLadder {
		fmt.Fprintf(&b, "    <Item id=\"%s\" min=\"%d\" max=\"%d\" weight=\"%d\"/>\n", attr(entry.Item), entry.Min, entry.Max, entry.Weight)
	}
	b.WriteString("  </Fallback>\n")
	b.WriteString("</ItemBoxes>\n")

	// 目录可能只在层里（ini/Item 散目录平时不存在），写出前建好。
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		fatal(err)
	}
	if err := os.WriteFile(*out, []byte(b.String()), 0o644); err != nil {
		fatal(err)
	}
	if boxErr != nil {
		fmt.Printf("item boxes: %s 不可读（%v）——权重包未按引用过滤，保留全量\n", boxPath, boxErr)
	}
	fmt.Printf("item boxes: 箱 %d（条目 %d，丢弃无效 %d，键合并 %d，成环剔除 %d）\n",
		stats.boxes, stats.boxEntries, stats.boxDropped, stats.boxMerged, len(stats.cycles))
	for _, cycle := range stats.cycles {
		fmt.Printf("item boxes:   成环剔除 %s\n", cycle)
	}
	fmt.Printf("item boxes: 箱类引用 %d 个 → 权重包命中 %d / 缺失 %d（读入 %d 包 %d 条目，丢弃无效条目 %d，小写撞键 %d）\n",
		stats.referenced, stats.packs, stats.packsMissing, stats.packsRead, stats.packEntriesRead, stats.packDropped, stats.packClash)
	fmt.Printf("item boxes: 开出物 %d 种，大小写规范化 %d 处，模板行缺席 %d 种\n",
		len(stats.items), stats.rewritten, len(stats.missing))
	if len(stats.missing) > 0 {
		sort.Strings(stats.missing)
		fmt.Printf("item boxes: 模板行缺席的开出物（运行时跳过不发）：%s\n", strings.Join(stats.missing, " "))
	}
	fmt.Printf("item boxes: → %s\n", *out)
}

// report 生成统计（开出物 ID 规范化与目录缺席计数）。
type report struct {
	canonical       map[string]string // 小写 ID → 模板行原样
	items           map[string]bool
	rewritten       int
	missing         []string
	cycles          []string // 成环剔除的「箱 → 物品」
	boxes           int
	boxEntries      int
	boxDropped      int
	boxMerged       int
	packs           int
	packEntries     int
	packDropped     int
	packClash       int
	packsRead       int
	packEntriesRead int
	referenced      int
	packsMissing    int
}

// itemID 开出物 ID 按模板行规范大小写；模板里没有的原样保留（运行时跳过）。
func (r *report) itemID(id string) string {
	if r.items == nil {
		r.items = map[string]bool{}
	}
	fixed, ok := r.canonical[strings.ToLower(id)]
	if !ok {
		fixed = id
	} else if fixed != id {
		r.rewritten++
	}
	if !r.items[fixed] {
		r.items[fixed] = true
		if !ok {
			r.missing = append(r.missing, id)
		}
	}
	return fixed
}

// boxReferences ItemBox.xml 的箱类引用集（小写）：DropID ∪ CompensateItemRec
// 的 ref 列表（`<条件Id>,<ref>;…`）。
func boxReferences(data []byte) map[string]bool {
	refs := map[string]bool{}
	eachProperty(data, func(attrs map[string]string) {
		if id := strings.TrimSpace(attrs["DropID"]); id != "" {
			refs[strings.ToLower(id)] = true
		}
		for _, pair := range strings.Split(attrs["CompensateItemRec"], ";") {
			if comma := strings.Index(pair, ","); comma >= 0 {
				if ref := strings.TrimSpace(pair[comma+1:]); ref != "" {
					refs[strings.ToLower(ref)] = true
				}
			}
		}
	})
	return refs
}

// templateIDs 模板档全部行 ID。
func templateIDs(data []byte) []string {
	var ids []string
	eachProperty(data, func(attrs map[string]string) {
		if id := attrs["ID"]; id != "" {
			ids = append(ids, id)
		}
	})
	return ids
}

// eachProperty 流式读 Object/Property 档的行属性（只认 Property 元素）。
func eachProperty(data []byte, visit func(map[string]string)) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			return
		}
		if err != nil {
			fatal(fmt.Errorf("模板档解析: %w", err))
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "Property" {
			continue
		}
		attrs := make(map[string]string, len(start.Attr))
		for _, attr := range start.Attr {
			if _, seen := attrs[attr.Name.Local]; !seen {
				attrs[attr.Name.Local] = attr.Value // 同名首见胜出（itemdata scanAttributes 同口径）
			}
		}
		visit(attrs)
	}
}

// sortedKeys map 的键排序（同一份源两次生成逐字节一致）。
func sortedKeys[V any](table map[string]V) []string {
	keys := make([]string, 0, len(table))
	for key := range table {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// dropBoxCycles 剔除箱子互含成环的条目：内容物里的箱子若能沿内容物回到本箱
// （含直接列出自身的），这条就是环——开了扣 1 件又发回自身，无限刷。2433
// 重建表里有 2 个：金猪送福礼包内含自身（还搭着一个稀世珍宝箱）、大明祈福
// 奖励包（1）只含自身 ×10（模板未标堆叠上限，十来次就溢出）。原地改 boxes，
// 剔空的箱一并删；返回「箱 → 物品」。
func dropBoxCycles(boxes map[string][]rewardJSON) []string {
	reaches := make(map[string]map[string]bool, len(boxes)) // 箱 → 经内容物可达的箱
	var walk func(from, at string)
	walk = func(from, at string) {
		for _, reward := range boxes[at] {
			next := strings.ToLower(reward.Item)
			if _, isBox := boxes[next]; !isBox || reaches[from][next] {
				continue
			}
			reaches[from][next] = true
			walk(from, next)
		}
	}
	for from := range boxes {
		reaches[from] = map[string]bool{}
		walk(from, from)
	}
	var dropped []string
	for box, list := range boxes {
		kept := list[:0]
		for _, reward := range list {
			if reaches[strings.ToLower(reward.Item)][box] {
				dropped = append(dropped, box+" → "+reward.Item)
				continue
			}
			kept = append(kept, reward)
		}
		if len(kept) == 0 {
			delete(boxes, box)
			continue
		}
		boxes[box] = kept
	}
	sort.Strings(dropped)
	return dropped
}

// attr XML 属性值：本表的值只有 ASCII 标识符与整数，出现要转义的字符（引号 /
// 尖括号 / & / 控制字符）直接报错——%q 的转义口径与 XML 不同，不拿它冒充。
func attr(value string) string {
	if strings.ContainsAny(value, "\"<>&") || strings.IndexFunc(value, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0 {
		fatal(fmt.Errorf("属性值 %q 含需转义字符", value))
	}
	return value
}

func readAll(path string) []byte {
	data, err := os.ReadFile(path)
	if err != nil {
		fatal(err)
	}
	return data
}

func mustJSON(data []byte, path string, v any) {
	if err := json.Unmarshal(data, v); err != nil {
		fatal(fmt.Errorf("%s: %w", path, err))
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "gen_item_boxes:", err)
	os.Exit(1)
}

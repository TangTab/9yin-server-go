package fssoloworld

// gmitemsearch.go GM 物品检索（2433 线 gm_item_catalog.go 的目录面移植，
// 数据源改用本仓 itemdata 设计态装载）：share/item 的四张物品模板源表进程
// 缓存一次（其余 80+ 档是静态包/兑换/合成表，节不是物品——整目录装载会满页
// 无名数值节），内联名不是中文的行查 stringname.idres 补显示名（客户端物品
// 名的同一张表）。名称/ConfigID 子串匹配（不分大小写）+ 分类页过滤。客户端
// 文案名与内联名不一致的行（玲珑装备箱=机关箱这类，desc2/stringname 两张
// 文案表）记成别名——只进匹配面，检索按客户端叫法也命中。行协议
// `configID|name|view|equipType|maxAmount`——gm items（echo）与面板
// 「货币与物品」子页的发放搜索、「邮件」附件选行共用；数据根缺 share/item
// 时空目录（搜索零行，回执带提示）。

import (
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unicode"

	"github.com/lizhanyin/9yin-server-go/internal/itemdata"
	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
)

// gmItemRow 一条检索结果（echo 行协议的取值面）。
type gmItemRow struct {
	ConfigID  string
	Name      string
	Alias     string // 客户端文案名（≠显示名时才记）——只进匹配面，行协议不下发
	ViewID    int
	EquipType string
	MaxAmount int
}

// gmItemTemplateFiles 物品模板源表（tools/datagen/item mapping.go 的
// templateSources 同表）：share/item 里只有这四档的节是物品（其余档的节
// 是静态包行 / 兑换合成表——数值节名居多、无 Name，整目录装载会让检索
// 首屏满页 configID 当名字）。四档全缺（测试夹具 / 异构根）时调用方回退
// 整目录装载（旧口径）。
var gmItemTemplateFiles = []string{"tool_item.ini", "equipment.ini", "tool_item_hw.ini", "giftbox.ini"}

var (
	gmItemSearchMu     sync.Mutex
	gmItemSearchTried  string
	gmItemSearchCached []gmItemRow // 按 ConfigID 排序（输出确定序）
)

// gmItemSearchIndex 检索目录（进程级缓存，skillCatalog 同款数据根锚定）。
func (s *Server) gmItemSearchIndex() []gmItemRow {
	roots := skillDataRoots()
	key := strings.Join(roots, "\x00")
	gmItemSearchMu.Lock()
	defer gmItemSearchMu.Unlock()
	if key == gmItemSearchTried {
		return gmItemSearchCached
	}
	gmItemSearchTried, gmItemSearchCached = key, nil
	for _, root := range roots {
		dir := filepath.Join(root, "share", "item")
		entries := gmItemTemplateEntries(dir)
		if entries == nil {
			catalog, err := itemdata.LoadDir(dir)
			if err != nil {
				continue
			}
			entries = make(map[string]itemdata.Entry, catalog.Count())
			catalog.Each(func(entry itemdata.Entry) {
				if _, dup := entries[entry.ConfigID]; !dup {
					entries[entry.ConfigID] = entry
				}
			})
		}
		names := gmItemNameTable(root, entries)
		aliases := gmItemAliasTable(root)
		rows := make([]gmItemRow, 0, len(entries))
		for _, entry := range entries {
			if entry.ViewID < 1 || entry.ViewID > 4 {
				continue // 身份装内件不进检索（2433 线同口径）
			}
			name := gmItemDisplayName(entry, names)
			alias := aliases[entry.ConfigID]
			pure, spec := gmAliasSplitSpec(alias)
			switch {
			case pure == "" || pure == name:
				alias = ""
			case strings.HasPrefix(name, pure) || strings.HasPrefix(pure, name):
				// 同源只差规格尾缀（「优质收藏箱（30天）」vs「优质收藏箱」）：
				// 不叠双名，纯名进匹配面即可。
				alias = pure
			case gmSpecIsShopDuration(spec):
				// desc2 商城规格短名（「玲珑装备箱(720时·玄)」）叠双名显示
				// 「机关箱（玲珑装备箱）」——真实根上实测只有 71 行、全是
				// 扩容包族；其余异名量大且混键值错位（4.6 万行），不叠只进匹配。
				name = name + "（" + pure + "）"
				alias = pure
			default:
				alias = pure
			}
			rows = append(rows, gmItemRow{
				ConfigID:  entry.ConfigID,
				Name:      name,
				Alias:     alias,
				ViewID:    entry.ViewID,
				EquipType: entry.EquipType,
				MaxAmount: entry.MaxAmount,
			})
		}
		sort.Slice(rows, func(i, j int) bool { return rows[i].ConfigID < rows[j].ConfigID })
		gmItemSearchCached = rows
		s.trace("gm item search catalog: %d 行（%s/share/item 模板源表；显示名字表 %d 条）", len(rows), root, len(names))
		break
	}
	if gmItemSearchCached == nil {
		s.trace("gm item search catalog unavailable（候选根 %v）：检索空结果", roots)
	}
	return gmItemSearchCached
}

// gmItemTemplateEntries 模板源表装载（同 ID 首档胜出，序 = gmItemTemplateFiles；
// 行内 ViewID/script/EquipType 的页归并同 LoadFile）。四档一个都没载到回 nil。
func gmItemTemplateEntries(dir string) map[string]itemdata.Entry {
	var entries map[string]itemdata.Entry
	for _, name := range gmItemTemplateFiles {
		loaded, err := itemdata.LoadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		if entries == nil {
			entries = make(map[string]itemdata.Entry, len(loaded))
		}
		for id, entry := range loaded {
			if _, dup := entries[id]; dup {
				continue
			}
			entries[id] = entry
		}
	}
	return entries
}

// gmItemNameTable 显示名字表（键 = ConfigID）：只给内联名不是中文的行兜底，
// 数据根的 text/chineses/stringname.idres（equiptaolu / treasure 同源同款）。
// 全部行都有中文名时不读字表（回空表）；表缺席回 nil（码名 / 空名原样，面板
// 回落 configID）。
func gmItemNameTable(root string, entries map[string]itemdata.Entry) map[string]string {
	want := make(map[string]bool, 64)
	for id, entry := range entries {
		if !gmItemNameIsCJK(entry.Name) {
			want[id] = true
		}
	}
	if len(want) == 0 {
		return map[string]string{}
	}
	raw, _, err := sharedata.ReadIDres(filepath.Join(root, "text", "chineses", "stringname.idres"))
	if err != nil {
		return nil
	}
	names := make(map[string]string, len(want))
	var lowered map[string]string // 大小写回落表（只收 lower 后 ≠ 原键的表键；按需建）
	for id := range want {
		if name := raw[id]; name != "" {
			names[id] = name
			continue
		}
		if lowered == nil {
			lowered = make(map[string]string, len(raw))
			for k, v := range raw {
				if lk := strings.ToLower(k); lk != k {
					if _, dup := lowered[lk]; !dup {
						lowered[lk] = v
					}
				}
			}
		}
		if name := lowered[strings.ToLower(id)]; name != "" {
			names[id] = name
		}
	}
	return names
}

// gmItemAliasTable 客户端文案别名表（键 = ConfigID）：stringname（名字表）
// 全收、desc2（描述表）只收「名字样」的短值（≤32 字、无换行 / 句读——描述
// 整段不收，免得检索命中过宽；「玲珑收藏箱(720时·玄)」这类商城短名收），
// stringname 优先。显示名与内联名不一致的行靠它让「客户端叫法」也能搜到
// （玲珑装备箱=机关箱 / 玲珑物件盒=精致物件盒 / 玲珑收藏箱=精致收藏箱）。
// 两张表都缺席回 nil。
func gmItemAliasTable(root string) map[string]string {
	aliases := map[string]string{}
	merged := false
	for _, table := range [...]string{"stringname.idres", "desc2.idres"} {
		raw, _, err := sharedata.ReadIDres(filepath.Join(root, "text", "chineses", table))
		if err != nil {
			continue
		}
		merged = true
		for id, value := range raw {
			if value == "" {
				continue
			}
			if table == "desc2.idres" && !gmAliasNameLike(value) {
				continue
			}
			if _, dup := aliases[id]; !dup {
				aliases[id] = value
			}
		}
	}
	if !merged {
		return nil
	}
	return aliases
}

// gmAliasNameLike desc2 的值像不像一个名字（而不是整段描述）：≤32 字、
// 不含换行与句读标点（全角括号 / 间隔号不算——「玲珑收藏箱(720时·玄)」是名）。
func gmAliasNameLike(value string) bool {
	if len([]rune(value)) > 32 {
		return false
	}
	return !strings.ContainsAny(value, "\r\n。；，、！？：")
}

// gmAliasSplitSpec 别名拆「纯名＋尾部规格段」：「玲珑收藏箱(720时·玄)」→
// （玲珑收藏箱，(720时·玄)）；没有尾部括号段时 spec 空、纯名＝原值。
func gmAliasSplitSpec(alias string) (pure, spec string) {
	if alias == "" {
		return "", ""
	}
	runes := []rune(alias)
	if runes[len(runes)-1] != ')' && runes[len(runes)-1] != '）' {
		return alias, ""
	}
	for i := len(runes) - 2; i > 0; i-- {
		if runes[i] == '(' || runes[i] == '（' {
			return strings.TrimSpace(string(runes[:i])), string(runes[i:])
		}
	}
	return alias, ""
}

// gmSpecIsShopDuration 规格段是不是商城时长规格（去括号后以数字起、含「时」
// ——「(720时·玄)」「(48小时)」是；「（第一层）」不是）。
func gmSpecIsShopDuration(spec string) bool {
	if len(spec) < 2 {
		return false
	}
	inner := strings.Trim(spec, "()（）")
	if inner == "" || !strings.Contains(inner, "时") {
		return false
	}
	first := []rune(inner)[0]
	return first >= '0' && first <= '9'
}

// gmItemDisplayName 检索行显示名：内联名是中文即用它（两处都有时以内联为准，
// 与既有显示一致）；空 / 码名查字表；仍没有原样回。
func gmItemDisplayName(entry itemdata.Entry, names map[string]string) string {
	if gmItemNameIsCJK(entry.Name) {
		return entry.Name
	}
	if names != nil {
		if name := names[entry.ConfigID]; name != "" {
			return name
		}
	}
	return entry.Name
}

// gmItemNameIsCJK 名字里有没有汉字（设计态 ini 的显示名是中文；码名 / 空名
// 要走字表兜底）。
func gmItemNameIsCJK(name string) bool {
	for _, r := range name {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

// resetGMItemSearch 清检索缓存（测试缝）。
func resetGMItemSearch() {
	gmItemSearchMu.Lock()
	gmItemSearchTried, gmItemSearchCached = "", nil
	gmItemSearchMu.Unlock()
}

// gmItemSearch 纯函数检索：query 对 Name/Alias（客户端文案名）/ConfigID
// 子串匹配（不分大小写），viewID 0=全部页；limit 钳 [1, 300]。
func gmItemSearch(rows []gmItemRow, query string, viewID, limit int) []gmItemRow {
	if limit < 1 {
		limit = 50
	}
	if limit > 300 {
		limit = 300
	}
	query = strings.ToLower(strings.TrimSpace(query))
	matched := make([]gmItemRow, 0, limit)
	for _, row := range rows {
		if viewID != 0 && row.ViewID != viewID {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(row.Name), query) &&
			!strings.Contains(strings.ToLower(row.Alias), query) &&
			!strings.Contains(strings.ToLower(row.ConfigID), query) {
			continue
		}
		matched = append(matched, row)
		if len(matched) >= limit {
			break
		}
	}
	return matched
}

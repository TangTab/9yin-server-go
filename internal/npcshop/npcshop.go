// Package npcshop 商店目录装载：share/trade/shop.ini（GBK ini 方言，
// 2433 loadShopCatalogSection 同源数据——9yin-server-go2 Res 定版）。
//
// 方言要点：节头 [Shop_*]；NameID/PageInfo=Page1,Page2/Type 三元数据键；
// 物品行用刻意重复的数字键（通常 0=），CSV 列序（≥7 列）：
//
//	0=configID 1=amount 2=capitalType 3=price 4=(未用) 5=page 6=position
//	7=exchangeID(可选) 8=conditionID(可选)
//
// capitalType 0=黄金 1=碎银 2=官银（客户端 CAPITAL_TYPE_SILVER_CARD 位）3=兑换
// （三价全 0，成本走 share/item/exchangeitem.ini 的 exchangeID 节）。带兑换号的行
// 一律是兑换位（Item.Exchange），不论币种与标价。
//
// 货位坐标＝**货架序**（节内物品行的出现序，每页 10 格）：客户端 form_shop
// 纯按视图对象序号分页（第 index 个对象落在 index%10-1 格），回购时回
// (curpage 从 0 起, 格号+1)。表里的 page / position 列与货架序并不一致——
// 2026-12-09 统计 1447 节里 822 节按列算会撞同一对象序号、964 节有空洞
// （page=0 行、跳号、翻页续排混用），所以这两列只留作诊断（Item.Page /
// Item.Position 原样保留），不参与定位。
package npcshop

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// Item 一条出售条目（Page / Position 是表里的原列，只作诊断——定位走货架序，
// 见包注释）。
type Item struct {
	ConfigID    string
	Amount      int32
	CapitalType int32
	Price       int32
	Page        int32
	Position    int32
	ExchangeID  int32
	ConditionID int32
}

// ShopPageSize 商店每页的货位数（客户端 form_shop 的固定分页）。
const ShopPageSize int32 = 10

// Exchange 这一行是不是兑换位（exchangeID>0，不论 capitalType）：成本全在
// share/item/exchangeitem.ini 的兑换节里，客户端 form_shop 见 ExchangeData>0 就走兑换窗
// 而不走购买。真表 1447 节里有 25 行是碎银 / 官银币种却带兑换号——其中 16 行标价 0
// （代价只写在兑换节里，如帮会模绝仙子的内功书页），按标价卖就是白拿。
func (item *Item) Exchange() bool {
	return item != nil && item.ExchangeID > 0
}

// Section 一个商店节。
type Section struct {
	ID       string
	NameID   string
	Type     int32
	Pages    int32  // 货架页数（每页 10 格）与 PageInfo 页签数的较大者
	Items    []Item // 货架序；第 i 行＝第 i/10 页第 i%10 格（页从 0 起）
	pageInfo int32  // PageInfo 页签数
}

// Listing 按客户端回传的货位坐标取货：page 是 0 起的当前页、pos 是 1 起的格号。
func (s *Section) Listing(page, pos int32) (*Item, bool) {
	if s == nil || page < 0 || pos < 1 || pos > ShopPageSize {
		return nil, false
	}
	index := int(page)*int(ShopPageSize) + int(pos-1)
	if index >= len(s.Items) {
		return nil, false
	}
	return &s.Items[index], true
}

// Catalog 全档目录。
type Catalog struct {
	sections map[string]*Section
	silver   map[string]int64 // 小写 configID → 全档最低碎银单价（标价 / amount，至少 1；Parse 建）
}

// Section 按 ShopID 取节。
func (c *Catalog) Section(id string) (*Section, bool) {
	if c == nil {
		return nil, false
	}
	sec, ok := c.sections[id]
	return sec, ok
}

// Count 节数（诊断面）。
func (c *Catalog) Count() int {
	if c == nil {
		return 0
	}
	return len(c.sections)
}

// Sections 全部商店节（ShopID 升序；nil 目录回空。GM 检索用，调用方勿改）。
func (c *Catalog) Sections() []*Section {
	if c == nil {
		return nil
	}
	out := make([]*Section, 0, len(c.sections))
	for _, section := range c.sections {
		out = append(out, section)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// LowestSilver 该物品在全档商店里的最低碎银单价（碎银货 CapitalType=1 的标价摊到
// 单件；同一物品多家卖取最低）。商店不卖它、或只拿黄金 / 官银 / 兑换卖 → false。
// 回购定价封顶用（fssoloworld/npcshop.go shopSellUnit）。nil 目录回 false。
func (c *Catalog) LowestSilver(configID string) (int64, bool) {
	if c == nil {
		return 0, false
	}
	lowest, ok := c.silver[strings.ToLower(strings.TrimSpace(configID))]
	return lowest, ok
}

// Load 读 shop.ini（合法 UTF-8 直通，否则 GBK 转码——与 npcgen toUTF8
// 同款自适应）。
func Load(path string) (*Catalog, error) {
	raw, err := res.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("npcshop: read %s: %w", path, err)
	}
	if !utf8.Valid(raw) {
		if decoded, derr := simplifiedchinese.GB18030.NewDecoder().Bytes(raw); derr == nil {
			raw = decoded
		}
	}
	return Parse(raw)
}

// Parse 解析已解码字节。
func Parse(raw []byte) (*Catalog, error) {
	catalog := &Catalog{sections: map[string]*Section{}}
	var current *Section
	for lineNo, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "//") || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			id := strings.TrimSpace(line[1 : len(line)-1])
			if id == "" {
				current = nil
				continue
			}
			current = &Section{ID: id}
			catalog.sections[id] = current
			continue
		}
		if current == nil {
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if !found {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		switch key {
		case "NameID":
			current.NameID = value
			continue
		case "PageInfo":
			current.pageInfo = int32(strings.Count(value, ",") + 1)
			continue
		case "Type":
			if v, perr := strconv.ParseInt(value, 10, 32); perr == nil {
				current.Type = int32(v)
			}
			continue
		}
		// 物品行：数字键（重复的 0= 等）。
		if _, perr := strconv.ParseInt(key, 10, 32); perr != nil {
			continue
		}
		item, ierr := parseItem(current.ID, lineNo+1, value)
		if ierr != nil {
			return nil, ierr
		}
		current.Items = append(current.Items, item)
	}
	// 页数＝货架页数（每页 10 格）与 PageInfo 页签数的较大者；至少 1 页。
	// 顺手摊一张全档碎银单价表（回购定价用）。
	catalog.silver = make(map[string]int64)
	for _, section := range catalog.sections {
		pages := (int32(len(section.Items)) + ShopPageSize - 1) / ShopPageSize
		section.Pages = max(pages, section.pageInfo, 1)
		for i := range section.Items {
			item := &section.Items[i]
			if item.Exchange() || item.CapitalType != 1 || item.Price <= 0 {
				continue
			}
			unit := max(int64(item.Price)/int64(max(item.Amount, 1)), 1)
			key := strings.ToLower(item.ConfigID)
			if old, ok := catalog.silver[key]; !ok || unit < old {
				catalog.silver[key] = unit
			}
		}
	}
	if len(catalog.sections) == 0 {
		return nil, fmt.Errorf("npcshop: 无商店节")
	}
	return catalog, nil
}

// parseItem 物品行 CSV（列序见包注释；脏行整档报错——商店数据静态，
// 早失败优于静默缺货）。
func parseItem(sectionID string, lineNo int, value string) (Item, error) {
	parts := strings.Split(value, ",")
	if len(parts) < 7 {
		return Item{}, fmt.Errorf("npcshop: 节 %s 行 %d: 物品列 %d < 7", sectionID, lineNo, len(parts))
	}
	col := func(i int, name string) (int32, error) {
		v, err := strconv.ParseInt(strings.TrimSpace(parts[i]), 10, 32)
		if err != nil {
			return 0, fmt.Errorf("npcshop: 节 %s 行 %d: %s 列 %q: %w", sectionID, lineNo, name, parts[i], err)
		}
		return int32(v), nil
	}
	amount, err := col(1, "amount")
	if err != nil {
		return Item{}, err
	}
	capitalType, err := col(2, "capitalType")
	if err != nil {
		return Item{}, err
	}
	price, err := col(3, "price")
	if err != nil {
		return Item{}, err
	}
	page, err := col(5, "page")
	if err != nil {
		return Item{}, err
	}
	position, err := col(6, "position")
	if err != nil {
		return Item{}, err
	}
	if page < 0 {
		// 页列只作诊断，负值归零。
		page = 0
	}
	if position < 0 {
		return Item{}, fmt.Errorf("npcshop: 节 %s 行 %d: position=%d 越界", sectionID, lineNo, position)
	}
	item := Item{
		ConfigID:    strings.TrimSpace(parts[0]),
		Amount:      amount,
		CapitalType: capitalType,
		Price:       price,
		Page:        page,
		Position:    position,
	}
	opt := func(i int) int32 {
		if i >= len(parts) {
			return 0
		}
		v, err := strconv.ParseInt(strings.TrimSpace(parts[i]), 10, 32)
		if err != nil {
			return 0
		}
		return int32(v)
	}
	item.ExchangeID = opt(7)
	item.ConditionID = opt(8)
	return item, nil
}

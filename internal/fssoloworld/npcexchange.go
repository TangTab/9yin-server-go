package fssoloworld

// npcexchange.go NPC 兑换商店（商店里带兑换号的货位，npcshop.Item.Exchange；2026-12-09）：
//
//	开窗	View61 行带 ExchangeData=兑换号（npcShopViewFrames）。客户端 form_shop
//	        见 ExchangeData>0，双击货位不走购买确认框而走兑换窗：C2S 64
//	        [64, viewid, bindindex, shopid, page, pos] → S2C 557
//	        [557, viewid, bindindex, shopid, page, pos, 配置串]
//	        （custom_handler.lua on_open_shop_exchange_form → form_exchange
//	        show_form → exchange_item_manager:InitCurExchangeData(配置串)；配置
//	        串 11 域的格式见 exchangedata.Entry.ConfigString）。
//	条件	兑换窗开出来时客户端追问 C2S 69 [69, 兑换号] → S2C 508
//	        [508, (条件号, 显示位, 满足位)×n]——Condition2 那组条件的服端判定。
//	成交	确认 → C2S 79 [79, shopid, page, pos, 份数]：货位必须是带兑换号的
//	        兑换位 → 兑换节 → 核材料（Item 各行）与货币（Prop 的三币）→
//	        发货预检 → 收料 → 扣币 → 发货（ConfigID × Amount × 份数；
//	        BindStatus=1 发绑定件）→ 背包行帧 + 货币帧 → 落档。帧整批暂存、
//	        按扣料 → 货币 → 发货的序一起落线路。
//
// 不做的（都是本仓没有的面）：Condition / Condition2 不校验——无条件引擎，508
// 一律回「满足」（Condition 那组客户端本地判定，只管红绿着色）；Prop 里非三币
// 的属性（门派贡献 / 舞值 / 技艺点…，真表 1632 节）拒兑并 trace；Type=1 帮会
// 建筑的 AddValue 附加价、VipRebate 折扣不算。都在事件循环上跑。代价只挂在这两头
// 上的节（材料货币一个没写的白拿节、帮会建筑附加价节）拒兑也不开窗——shopExchangeBlocked。

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/exchangedata"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/npcshop"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
)

const (
	clientCustomRequestShopExchangeForm int32 = 64  // CLIENT_CUSTOMMSG_REQUEST_SHOP_EXCHANGE_FORM
	clientCustomRequestConditionShop    int32 = 69  // CLIENT_CUSTOMMSG_REQUEST_CONDITION_SHOP
	clientCustomExchangeFromShop        int32 = 79  // CLIENT_CUSTOMMSG_EXCHANGE_FROM_SHOP
	serverCustomOpenShopExchangeForm    int32 = 557 // on_open_shop_exchange_form
	serverCustomConditionDetails        int32 = 508 // on_condition_details
)

var (
	// shopExchangeMaxCount 单次兑换份数上限（兑换窗数量框夹在 View61 行的
	// MaxAmount=99 内；服务端同闸）。
	shopExchangeMaxCount = rule.Int32("Shop", "ExchangeMaxCount", "Value", 99, "单次兑换份数上限（兑换窗数量框夹在 View61 行的 MaxAmount=99 内；服务端同闸）")
)

// ---- 三币读写面（购销 / 兑换共用；字段口径见 currency.go） ----

// shopCapitalName 币种中文名（0 黄金 / 1 碎银 / 2 官银；日志用）。
func shopCapitalName(capitalType int32) string {
	switch capitalType {
	case 0:
		return "黄金"
	case 1:
		return "碎银"
	case 2:
		return "官银"
	}
	return "币种 " + strconv.Itoa(int(capitalType))
}

// shopBalance 某币种余额（未知币种 -1：永远付不起）。
func shopBalance(st *rolestate.RoleState, capitalType int32) int64 {
	switch capitalType {
	case 0:
		return st.Gold
	case 1:
		return st.Money
	case 2:
		return st.OfficialSilver
	}
	return -1
}

// shopCanPay 余额够不够付 cost（零元购只认三币）。
func shopCanPay(st *rolestate.RoleState, capitalType int32, cost int64) bool {
	switch capitalType {
	case 0, 1, 2:
		return cost <= 0 || shopBalance(st, capitalType) >= cost
	}
	return false
}

// shopPay 扣款（调用方先 shopCanPay）。
func shopPay(st *rolestate.RoleState, capitalType int32, cost int64) {
	switch capitalType {
	case 0:
		st.Gold -= cost
	case 1:
		st.Money -= cost
	case 2:
		st.OfficialSilver -= cost
	}
}

// shopCapitalOfProp 兑换表 Prop= 的属性名 → 币种（只认三币；其余是未建模的
// 特殊货币）。
func shopCapitalOfProp(prop string) (int32, bool) {
	switch prop {
	case "CapitalType0":
		return 0, true
	case "CapitalType1":
		return 1, true
	case "CapitalType2":
		return 2, true
	}
	return -1, false
}

// pushCapitalFrame 某币种的余额帧（0x10 单属性；未知币种不发）。
func (s *Server) pushCapitalFrame(pl *Player, capitalType int32) {
	var frame []byte
	var err error
	switch capitalType {
	case 0:
		frame, err = goldFrame(pl)
	case 1:
		frame, err = moneyFrame(pl)
	case 2:
		frame, err = officialSilverFrame(pl)
	default:
		return
	}
	if err != nil {
		s.trace("npc shop: %s帧编码失败: %v", shopCapitalName(capitalType), err)
		return
	}
	s.sendToClient(pl, frame)
}

// ---- 兑换目录（进程级缓存，shopCatalogOf 同款 root 锚定模式） ----

var (
	exchangeMu        sync.Mutex
	exchangeRootTried string
	exchangeCatalog   *exchangedata.Catalog
)

// exchangeCatalogOf 兑换目录（shopCatalogOf 同款 root 锚定缓存）：env
// NINEYIN_EXCHANGE_INI 显式档 > 数据根 share/item/exchangeitem.ini。缺表只剩
// 空目录——exchangedata.LoadRoot 不报错。root 空时每次重试。
func (s *Server) exchangeCatalogOf() *exchangedata.Catalog {
	exchangeMu.Lock()
	defer exchangeMu.Unlock()
	root := npcfeed.ResolveRoot()
	if root == "" {
		return exchangedata.LoadRoot("")
	}
	if root == exchangeRootTried {
		return exchangeCatalog
	}
	exchangeRootTried = root
	exchangeCatalog = nil
	if v := strings.TrimSpace(os.Getenv("NINEYIN_EXCHANGE_INI")); v != "" {
		if catalog, err := exchangedata.Load(filepath.Clean(v)); err == nil {
			exchangeCatalog = catalog
			return catalog
		}
	}
	exchangeCatalog = exchangedata.LoadRoot(root)
	if exchangeCatalog.Missing {
		s.trace("npc exchange: 兑换表缺席（%s），兑换货位不可兑", exchangedata.FilePath())
	}
	return exchangeCatalog
}

// resetExchangeCatalog 清兑换目录缓存（测试缝；换数据根后强制重装载）。
func resetExchangeCatalog() {
	exchangeMu.Lock()
	exchangeRootTried, exchangeCatalog = "", nil
	exchangeMu.Unlock()
}

// shopExchangeListing 兑换货位定位：店铺节 → 货架序 → 必须是带兑换号的兑换位
// （不论币种：Item.Exchange）→ 兑换节。失败已 trace。
func (s *Server) shopExchangeListing(shopID string, page, pos int32) (*exchangedata.Entry, *npcshop.Item, bool) {
	section, ok := s.shopCatalogOf().Section(shopID)
	if !ok {
		s.trace("npc exchange: %s 无目录节 page=%d pos=%d", shopID, page, pos)
		return nil, nil, false
	}
	listing, ok := section.Listing(page, pos)
	if !ok {
		s.trace("npc exchange: %s 无货位 page=%d pos=%d", shopID, page, pos)
		return nil, nil, false
	}
	if !listing.Exchange() {
		s.trace("npc exchange: %s page=%d pos=%d 是 %s（capitalType=%d 没有兑换号），不是兑换位",
			shopID, page, pos, listing.ConfigID, listing.CapitalType)
		return nil, nil, false
	}
	entry, ok := s.exchangeCatalogOf().Lookup(listing.ExchangeID)
	if !ok {
		s.trace("npc exchange: %s %s 的兑换号 %d 不在兑换表里", shopID, listing.ConfigID, listing.ExchangeID)
		return nil, nil, false
	}
	return entry, listing, true
}

// handleShopExchangeForm C2S 64：回 S2C 557 开兑换窗（配置串＝兑换节）。
func (s *Server) handleShopExchangeForm(pl *Player, message entergen.CustomInbound) {
	v := message.Values
	if len(v) != 6 || v[3].Type != 6 {
		s.trace("npc exchange form: 畸形 values=%d client=%d", len(v), pl.Conn1)
		return
	}
	viewID, okView := v[1].ExactInt32()
	bindIndex, okBind := v[2].ExactInt32()
	page, okPage := v[4].ExactInt32()
	pos, okPos := v[5].ExactInt32()
	if !okView || !okBind || !okPage || !okPos {
		s.trace("npc exchange form: 参数非整数 client=%d", pl.Conn1)
		return
	}
	shopID := strings.TrimSpace(v[3].Text)
	entry, _, ok := s.shopExchangeListing(shopID, page, pos)
	if !ok {
		return
	}
	if why := shopExchangeBlocked(entry); why != "" {
		s.trace("npc exchange form: %s 兑换号 %s %s，不开窗 client=%d", shopID, entry.ID, why, pl.Conn1)
		return
	}
	frame, err := entergen.CustomMessageFrame(serverCustomOpenShopExchangeForm,
		entergen.CustomInt(viewID), entergen.CustomInt(bindIndex), entergen.CustomString(shopID),
		entergen.CustomInt(page), entergen.CustomInt(pos), entergen.CustomString(entry.ConfigString()))
	if err != nil {
		s.trace("npc exchange form: 557 帧编码失败: %v", err)
		return
	}
	s.sendToClient(pl, frame)
	s.trace("npc exchange form: %s page=%d pos=%d → 兑换号 %s client=%d", shopID, page, pos, entry.ID, pl.Conn1)
}

// handleShopConditionDetails C2S 69 [69, 兑换号]：回 S2C 508 的 Condition2 判定
// 三元组 (条件号, 显示位=1, 满足位)。无条件引擎：一律回满足（与成交侧不校验
// 一致）；没有 Condition2 的节不回。
func (s *Server) handleShopConditionDetails(pl *Player, message entergen.CustomInbound) {
	v := message.Values
	if len(v) != 2 {
		s.trace("npc exchange condition: 畸形 values=%d client=%d", len(v), pl.Conn1)
		return
	}
	index, ok := v[1].ExactInt32()
	if !ok {
		return
	}
	entry, ok := s.exchangeCatalogOf().Lookup(index)
	if !ok || len(entry.Conditions2) == 0 {
		return
	}
	values := make([]entergen.CustomValue, 0, len(entry.Conditions2)*3)
	for _, cond := range entry.Conditions2 {
		values = append(values, entergen.CustomInt(cond), entergen.CustomInt(1), entergen.CustomInt(1))
	}
	frame, err := entergen.CustomMessageFrame(serverCustomConditionDetails, values...)
	if err != nil {
		s.trace("npc exchange condition: 508 帧编码失败: %v", err)
		return
	}
	s.sendToClient(pl, frame)
}

// shopBagCount 背包里某件的 total（各分类页合计；id 与表同拼写）。
func shopBagCount(st *rolestate.RoleState, configID string) int {
	total := 0
	for i := range st.BagItems {
		if st.BagItems[i].ConfigID == configID {
			total += st.BagItems[i].Amount
		}
	}
	return total
}

// shopSimTake 在背包副本上扣 n 件 configID（调用方保证够）：尾行起扣、扣空的行
// 移除——发货预检用，真背包走 shopConsume。
func shopSimTake(items *[]rolestate.BagItem, configID string, n int) {
	for i := len(*items) - 1; i >= 0 && n > 0; i-- {
		row := &(*items)[i]
		if row.ConfigID != configID || row.Amount <= 0 {
			continue
		}
		take := min(row.Amount, n)
		row.Amount -= take
		n -= take
		if row.Amount == 0 {
			*items = append((*items)[:i], (*items)[i+1:]...)
		}
	}
}

// shopConsume 按 exchangeitem 的 Item= 清单扣料并推扣件帧（调用方先核过数量）。
// 尾行起扣：删行不影响更小下标。
func (s *Server) shopConsume(pl *Player, items []exchangedata.Cost, count int32) {
	st := &pl.roleState
	for _, cost := range items {
		left := int(cost.Count) * int(count)
		for i := len(st.BagItems) - 1; i >= 0 && left > 0; i-- {
			row := st.BagItems[i]
			if row.ConfigID != cost.Item || row.Amount <= 0 {
				continue
			}
			take := min(row.Amount, left)
			wire := int32(entergen.BagViewOf(row.ViewID))
			s.sendFrames(pl, s.consumeItemCountFrame(pl, i, wire, int32(row.Slot), take))
			left -= take
		}
	}
}

// shopExchangeBlocked 这一节本仓兑不了的缘故（""＝能兑）。Condition / Condition2 不校验、
// 帮会建筑的 AddValue 不算——真表里有一批节代价只挂在这两头上，材料货币一个没写：
// 照兑就是白拿（单次最多 99 件）。两头都空的节没据说它该白给，一并拒。
func shopExchangeBlocked(entry *exchangedata.Entry) string {
	if len(entry.Items) == 0 && len(entry.Props) == 0 {
		return "没写材料也没写货币（代价只挂在没设防的条件上，白拿）"
	}
	if entry.Type == 1 && strings.TrimSpace(entry.AddValue) != "" {
		return "帮会建筑附加价节（AddValue=" + entry.AddValue + "，本仓不算这个价）"
	}
	return ""
}

// handleShopExchange C2S 79 [79, shopid, page, pos, 份数]：兑换成交。
func (s *Server) handleShopExchange(pl *Player, message entergen.CustomInbound) {
	v := message.Values
	if len(v) != 5 || v[1].Type != 6 {
		s.trace("npc exchange: 畸形 values=%d client=%d", len(v), pl.Conn1)
		return
	}
	shopID := strings.TrimSpace(v[1].Text)
	page, okPage := v[2].ExactInt32()
	pos, okPos := v[3].ExactInt32()
	count, okCount := v[4].ExactInt32()
	if !okPage || !okPos || !okCount || count < 1 || count > shopExchangeMaxCount {
		s.trace("npc exchange: %s 越界 page=%d pos=%d count=%d client=%d", shopID, page, pos, count, pl.Conn1)
		return
	}
	entry, listing, ok := s.shopExchangeListing(shopID, page, pos)
	if !ok {
		return
	}
	if why := shopExchangeBlocked(entry); why != "" {
		s.trace("npc exchange: %s 兑换号 %s %s，拒兑 client=%d", shopID, entry.ID, why, pl.Conn1)
		return
	}
	st := &pl.roleState
	// 核料（纯读）：材料 / 货币逐项核，缺哪项记哪项。
	for _, cost := range entry.Items {
		if need := int(cost.Count) * int(count); shopBagCount(st, cost.Item) < need {
			s.trace("npc exchange: %s %s ×%d 需 %s ×%d 现有 %d client=%d",
				shopID, listing.ConfigID, count, cost.Item, need, shopBagCount(st, cost.Item), pl.Conn1)
			return
		}
	}
	for _, pc := range entry.Props {
		capital, ok := shopCapitalOfProp(pc.Prop)
		if !ok {
			s.trace("npc exchange: %s %s 要 %s=%d，属性未建模拒兑 client=%d",
				shopID, listing.ConfigID, pc.Prop, pc.Value, pl.Conn1)
			return
		}
		if !shopCanPay(st, capital, pc.Value*int64(count)) {
			s.trace("npc exchange: %s %s ×%d 需%s %d 现有 %d client=%d",
				shopID, listing.ConfigID, count, shopCapitalName(capital), pc.Value*int64(count),
				shopBalance(st, capital), pl.Conn1)
			return
		}
	}
	target, ok := s.itemCatalogOf().Lookup(listing.ConfigID)
	if !ok {
		s.trace("npc exchange: %s 兑出物 %s 无目录条目拒兑 client=%d", shopID, listing.ConfigID, pl.Conn1)
		return
	}
	units := max(listing.Amount, 1)
	// 发货预检：在副本上先把料扣掉再试放（扣料腾出的格子算数）。放不下整单不动。
	sim := rolestate.RoleState{BagItems: slices.Clone(st.BagItems)}
	for _, cost := range entry.Items {
		shopSimTake(&sim.BagItems, cost.Item, int(cost.Count)*int(count))
	}
	if !bagFitsUnits(&sim, listing.ConfigID, target, int(units)*int(count)) {
		s.trace("npc exchange: %s %s ×%d 背包放不下（已计扣料腾位）client=%d",
			shopID, listing.ConfigID, count, pl.Conn1)
		return
	}

	// 成交：下行暂存，扣料 → 货币 → 发货整批一起落线路。
	var out [][]byte
	prevSink := pl.outSink
	pl.outSink = &out
	s.shopConsume(pl, entry.Items, count)
	for _, pc := range entry.Props {
		if capital, ok := shopCapitalOfProp(pc.Prop); ok {
			shopPay(st, capital, pc.Value*int64(count))
			s.pushCapitalFrame(pl, capital)
		}
	}
	granted := s.grantItemUnits(pl, listing.ConfigID, int(units)*int(count), "npc exchange", func(item rolestate.BagItem, id string) {
		if entry.BindStatus > 0 { // 兑出物绑定：新行与并进去的堆叠行一起绑
			item.Bind = 1
			for i := range st.BagItems {
				if st.BagItems[i].ConfigID == id && st.BagItems[i].UID == item.UID {
					st.BagItems[i].Bind = 1
				}
			}
		}
		s.pushBagRow(pl, item, id)
	})
	pl.outSink = prevSink
	if !granted { // 预检已过还失败＝口径脱节：料与币已经在上面扣了，记下来
		s.trace("npc exchange: %s %s ×%d 入包失败（预检已过，口径脱节）client=%d",
			shopID, listing.ConfigID, count, pl.Conn1)
	}
	s.sendFrames(pl, out)
	s.sendRoleSave(pl)
	s.trace("npc exchange: %s %s ×%d ← %s（兑换号 %s）client=%d",
		shopID, listing.ConfigID, count, entry.ItemString(), entry.ID, pl.Conn1)
}

// gmShopCommand gm shop <who> [open <shopID> | info <shopID> | find <configID 子串> |
// exchange <兑换号>]：给 <who> 开任意店铺窗、看货架、按物品找店、看兑换节。
func (s *Server) gmShopCommand(nc net.Conn, pl *Player, who string, fields []string) {
	if len(fields) < 3 {
		fmt.Fprintf(nc, ">usage: gm shop %s <open <shopID> | info <shopID> | find <configID 子串> | exchange <兑换号>>\r", who)
		return
	}
	switch strings.ToLower(fields[2]) {
	case "open":
		if len(fields) < 4 {
			fmt.Fprint(nc, ">usage: gm shop <who> open <shopID>\r")
			return
		}
		if !s.openNPCShopView(pl, fields[3]) {
			fmt.Fprintf(nc, ">gm shop open: %s 开窗失败（见 world 日志）\r", fields[3])
			return
		}
		fmt.Fprintf(nc, ">gm shop open: %s 已给 %s 开窗（View61）\r", fields[3], who)
	case "info":
		s.gmShopInfo(nc, fields)
	case "find":
		s.gmShopFind(nc, fields)
	case "exchange":
		if len(fields) < 4 {
			fmt.Fprint(nc, ">usage: gm shop <who> exchange <兑换号>\r")
			return
		}
		index, err := strconv.Atoi(fields[3])
		entry, ok := s.exchangeCatalogOf().Lookup(int32(index))
		if err != nil || !ok {
			fmt.Fprintf(nc, ">gm shop exchange: 兑换号 %q 不在表里（共 %d 节）\r", fields[3], s.exchangeCatalogOf().Len())
			return
		}
		fmt.Fprintf(nc, ">gm shop exchange %s: 消耗 %s", entry.ID, entry.ItemString())
		for _, pc := range entry.Props {
			fmt.Fprintf(nc, " %s=%d", pc.Prop, pc.Value)
		}
		fmt.Fprintf(nc, "；绑定 %d；条件 %v / %v；配置串 %s\r",
			entry.BindStatus, entry.Conditions, entry.Conditions2, entry.ConfigString())
	default:
		fmt.Fprintf(nc, ">usage: gm shop %s <open <shopID> | info <shopID> | find <configID 子串> | exchange <兑换号>>\r", who)
	}
}

// gmShopInfo 一家店的货架（货架序｜页｜格｜configID｜每份数｜币种｜单价｜兑换号）。
func (s *Server) gmShopInfo(nc net.Conn, fields []string) {
	if len(fields) < 4 {
		fmt.Fprint(nc, ">usage: gm shop <who> info <shopID>\r")
		return
	}
	section, ok := s.shopCatalogOf().Section(fields[3])
	if !ok {
		fmt.Fprintf(nc, ">gm shop info: 无店铺节 %q（共 %d 节）\r", fields[3], s.shopCatalogOf().Count())
		return
	}
	fmt.Fprintf(nc, ">gm shop info %s: %d 品 %d 页 type=%d\r", section.ID, len(section.Items), section.Pages, section.Type)
	for i := range min(len(section.Items), 60) {
		item := &section.Items[i]
		fmt.Fprintf(nc, ">%d｜页 %d 格 %d｜%s ×%d｜%s｜价 %d｜兑换 %d\r",
			i+1, i/int(npcshop.ShopPageSize), i%int(npcshop.ShopPageSize)+1,
			item.ConfigID, item.Amount, shopCapitalName(item.CapitalType), item.Price, item.ExchangeID)
	}
	if len(section.Items) > 60 {
		fmt.Fprintf(nc, ">…余 %d 品略\r", len(section.Items)-60)
	}
}

// gmShopFind 按物品 configID 子串找卖它的店（至多 30 条）。
func (s *Server) gmShopFind(nc net.Conn, fields []string) {
	if len(fields) < 4 {
		fmt.Fprint(nc, ">usage: gm shop <who> find <configID 子串>\r")
		return
	}
	needle := strings.ToLower(fields[3])
	hits := 0
	for _, section := range s.shopCatalogOf().Sections() {
		for i := range section.Items {
			if !strings.Contains(strings.ToLower(section.Items[i].ConfigID), needle) {
				continue
			}
			hits++
			if hits > 30 {
				continue
			}
			item := &section.Items[i]
			fmt.Fprintf(nc, ">%s｜页 %d 格 %d｜%s ×%d｜%s｜价 %d｜兑换 %d\r",
				section.ID, i/int(npcshop.ShopPageSize), i%int(npcshop.ShopPageSize)+1,
				item.ConfigID, item.Amount, shopCapitalName(item.CapitalType), item.Price, item.ExchangeID)
		}
	}
	more := ""
	if hits > 30 {
		more = "（只列前 30）"
	}
	fmt.Fprintf(nc, ">gm shop find: %q 共 %d 条%s\r", fields[3], hits, more)
}

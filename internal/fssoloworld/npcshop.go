package fssoloworld

// npcshop.go 商店/仓库 View 受理（菜单 mark 805000000/807000000）：
//
//	商店  关对话（m8×2）→ 0x15 建 View61（ShopID/PageNum/PageCount/
//	     ShopType 四属性）→ 0x18 逐物品行（ConfigID/Amount/MaxAmount/
//	     SellPrice0..2 按币种入槽、ExchangeData）——2433 openShopLocked 帧
//	     配方移植，属性索引按名解析（clientdata 0x09 表）。货位坐标＝货架序
//	     （每页 10 格；npcshop 包注释）；兑换位走 npcexchange.go。
//	仓库  关对话 → 0x15 建 View4（容量 18；form_depot 无 Lua 层接收器，
//	     表单由客户端对 SERVER_CREATE_VIEW 原生处理打开——2433 定案）。
//
// 数据链：商店目录 share/trade/shop.ini（npcshop 包，GBK）；ShopID 来自
// NpcConfig 模板行业务列（npcgen 2026-11-23 折叠：商店ID/仓库ID 等七列
// 直通）与 NpcType 结构域回落（npcinteract.go 两级提取）。

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/itemdata"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/npcshop"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
)

const (
	npcShopViewport  uint16 = 61 // form_shop.lua 从 View61 createview 回调取商店设置
	npcShopCapacity  uint16 = 100
	npcDepotViewport uint16 = 4
	npcDepotCapacity uint16 = 18 // share/Rule/depotbox.ini StartCap（2433 同值）
)

var (
	npcShopMaxBuy = rule.Int32("Shop", "ShopMaxBuy", "Value", 99, "商店单次购买数量上限（界面闸 99）")
)

// ---- 商店目录（进程级缓存，npcTaskCatalogOf 同款 root 锚定模式） ----

var (
	npcShopMu        sync.Mutex
	npcShopRootTried string
	npcShopCatalog   *npcshop.Catalog
)

// shopCatalogOf 商店目录（npcTaskCatalogOf 同款 root 锚定缓存）：
// env NINEYIN_SHOP_INI 显式档 > 数据根 share/trade/shop.ini。缺档负面
// 缓存（进程级，不重试——商店数据静态）。
func (s *Server) shopCatalogOf() *npcshop.Catalog {
	npcShopMu.Lock()
	defer npcShopMu.Unlock()
	root := npcfeed.ResolveRoot()
	if root == npcShopRootTried {
		return npcShopCatalog
	}
	npcShopRootTried = root
	npcShopCatalog = nil
	if root == "" {
		return nil
	}
	if v := strings.TrimSpace(os.Getenv("NINEYIN_SHOP_INI")); v != "" {
		if catalog, err := npcshop.Load(filepath.Clean(v)); err == nil {
			npcShopCatalog = catalog
			return catalog
		}
	}
	if catalog, err := npcshop.Load(filepath.Join(root, "share", "trade", "shop.ini")); err == nil {
		npcShopCatalog = catalog
	}
	return npcShopCatalog
}

// openNPCShopView 商店开窗（mark 805000000）。返回是否成功开窗。
func (s *Server) openNPCShopView(pl *Player, shopID string) bool {
	catalog := s.shopCatalogOf()
	if catalog == nil {
		s.trace("npc shop: 商店目录缺席（NINEYIN_SHOP_INI / share/trade/shop.ini），ShopID=%s 不开窗", shopID)
		return false
	}
	section, ok := catalog.Section(shopID)
	if !ok {
		s.trace("npc shop: ShopID=%s 无目录节（%d 节），不开窗", shopID, catalog.Count())
		return false
	}
	frames, err := npcShopViewFrames(shopID, section)
	if err != nil {
		s.trace("npc shop: %s 帧编码失败: %v", shopID, err)
		return false
	}
	for _, frame := range frames {
		s.sendToClient(pl, frame)
	}
	s.trace("npc shop: %s 开窗（%d 品，%d 页，type=%d）client=%d",
		shopID, len(section.Items), section.Pages, section.Type, pl.Conn1)
	return true
}

// openNPCDepotView 仓库开窗（mark 807000000）。
func (s *Server) openNPCDepotView(pl *Player) {
	frame, err := entergen.CreateViewFrame(npcDepotViewport, npcDepotCapacity, nil)
	if err != nil {
		s.trace("npc depot: 帧编码失败: %v", err)
		return
	}
	s.sendToClient(pl, frame)
	s.trace("npc depot: 开窗 client=%d", pl.Conn1)
}

// npcShopViewFrames 商店视口帧族（纯函数，测试面）：0x15 建视图带四
// 属性 + 每物品一条 0x18。货位坐标＝货架序（npcshop 包注释）：第 i 行的
// objectIndex=i+1，客户端按它分页（每页 10 格）、回购时回 (页-1, 格+1)。
// capitalType 3=兑换类三价全 0，行上带 ExchangeData=兑换号——form_shop 见
// ExchangeData>0 走兑换窗（C2S 64 → S2C 557 → C2S 79，npcexchange.go）而不走
// 购买确认框。
func npcShopViewFrames(shopID string, section *npcshop.Section) ([][]byte, error) {
	propIdx := func(name string) uint16 { return clientdata.MustPlayerProperty(name).Index }
	// 视图容量盖得住货架（2026-12-09 真表最大的店 164 行），不小于 100。
	capacity := uint16(max(int(npcShopCapacity), (len(section.Items)+int(npcshop.ShopPageSize)-1)/int(npcshop.ShopPageSize)*int(npcshop.ShopPageSize)))
	create, err := entergen.CreateViewFrame(npcShopViewport, capacity, []entergen.ViewProperty{
		{Index: propIdx("ShopID"), Value: entergen.StringValue(shopID)},
		{Index: propIdx("PageNum"), Value: entergen.Int32Value(npcshop.ShopPageSize)},
		{Index: propIdx("PageCount"), Value: entergen.Int32Value(section.Pages)},
		{Index: propIdx("ShopType"), Value: entergen.Int32Value(section.Type)},
	})
	if err != nil {
		return nil, err
	}
	frames := make([][]byte, 0, 1+len(section.Items))
	frames = append(frames, create)
	for i := range section.Items {
		item := &section.Items[i]
		// 兑换位（带兑换号，不论币种）：客户端见 ExchangeData>0 走兑换窗、不按标价买。
		exchangeData := int32(0)
		if item.Exchange() {
			exchangeData = item.ExchangeID
		}
		props := []entergen.ViewProperty{
			{Index: propIdx("ConfigID"), Value: entergen.StringValue(item.ConfigID)},
			{Index: propIdx("Amount"), Value: entergen.Int32Value(item.Amount)},
			{Index: propIdx("SellPrice0"), Value: entergen.Int32Value(0)},
			{Index: propIdx("SellPrice1"), Value: entergen.Int32Value(0)},
			{Index: propIdx("SellPrice2"), Value: entergen.Int32Value(0)},
			{Index: propIdx("MaxAmount"), Value: entergen.Int32Value(npcShopMaxBuy)},
			{Index: propIdx("ExchangeData"), Value: entergen.Int32Value(exchangeData)},
		}
		switch {
		case item.Exchange():
			// 兑换位：三价全 0（成本在兑换窗里按 exchangeitem 列）。
		case item.CapitalType == 0:
			props[2].Value = entergen.Int32Value(item.Price)
		case item.CapitalType == 1:
			props[3].Value = entergen.Int32Value(item.Price)
		case item.CapitalType == 2:
			props[4].Value = entergen.Int32Value(item.Price)
		}
		row, err := entergen.ViewAddFrame(npcShopViewport, uint16(i+1), props)
		if err != nil {
			return nil, err
		}
		frames = append(frames, row)
	}
	return frames, nil
}

// ---- 购销受理（msg70/71，2433 shop_buy.go fork 同名 handler 复刻） ----

const (
	clientCustomShopBuy  int32 = 70
	clientCustomShopSell int32 = 71
)

var (
	// shopBuyMaxCount 购买数量上限（fork CMPL count,0x62=98；View61 行
	// MaxAmount=99 的服务端闸）。
	shopBuyMaxCount = rule.Int32("Shop", "ShopBuyMaxCount", "Value", 98, "购买数量上限（服务端闸）")
	// shopSellUnitSilver fork 固定出售单价上限（碎银/件）：实际单价再拿商店最低
	// 售价封顶，见 shopSellUnit。
	shopSellUnitSilver = int64(rule.Int("Shop", "ShopSellUnitSilver", "Value", 10, "出售单价上限（碎银 / 件）"))
)

// shopSellUnit 出售单价（碎银/件）：fork 的固定 10，再拿该物品在商店表里的最低碎银
// 售价封顶——真表 shop.ini 有 500 来种 1–9 碎银的货，按 10 收就是买了卖、无限刷碎银
// （2026-12-09 审查）。商店不收的货（表里没有 / 只拿黄金官银或兑换卖）照旧 10。
func (s *Server) shopSellUnit(configID string) int64 {
	if unit, ok := s.shopCatalogOf().LowestSilver(configID); ok && unit < shopSellUnitSilver {
		return unit
	}
	return shopSellUnitSilver
}

// 物品目录解析见 itemcatalog.go（ini/Item 构建产物优先，设计态 ini 回退）。

// handleShopBuy msg70 [70, shopId str, page, pos, count]：货架序货位
// （section.Listing：第 page*10+pos-1 行，与开窗 objectIndex 同坐标系）→
// 按 capitalType 验资扣款（0 黄金 Gold / 1 碎银 Money / 2 官银
// OfficialSilver；npcexchange.go 三币面）→ 入包（同类同页行内叠堆优先，否则
// 新行）→ 该币种余额帧 → 落档。兑换位（带兑换号，Item.Exchange）只认 msg79。
func (s *Server) handleShopBuy(pl *Player, message entergen.CustomInbound) {
	if len(message.Values) < 5 {
		s.trace("npc shop buy: 畸形 values=%d client=%d", len(message.Values), pl.Conn1)
		return
	}
	shopID, ok := customStringAt(message, 1)
	if !ok {
		s.trace("npc shop buy: shopId 非串 client=%d", pl.Conn1)
		return
	}
	page, pageOK := message.Values[2].ExactInt32()
	pos, posOK := message.Values[3].ExactInt32()
	count, countOK := message.Values[4].ExactInt32()
	if !pageOK || !posOK || !countOK || page < 0 || pos < 1 || count < 1 || count > shopBuyMaxCount {
		s.trace("npc shop buy: %s 越界 page=%d pos=%d count=%d client=%d", shopID, page, pos, count, pl.Conn1)
		return
	}
	catalog := s.shopCatalogOf()
	section, ok := catalog.Section(shopID)
	if !ok {
		s.trace("npc shop buy: %s 无目录节 client=%d", shopID, pl.Conn1)
		return
	}
	listing, ok := section.Listing(page, pos)
	if !ok {
		s.trace("npc shop buy: %s 无货位 page=%d pos=%d client=%d", shopID, page, pos, pl.Conn1)
		return
	}
	// 兑换位只认 msg79 兑换链（npcexchange.go：按 exchangeitem 校验、收走材料再
	// 发货）——直接拿 msg70 买它一律拒。看兑换号不看币种：真表有 16 行碎银 / 官银
	// 币种、标价 0 而代价写在兑换节里（帮会内功书页之类），按标价买就是白拿。
	if listing.Exchange() {
		s.trace("npc shop buy: %s %s 是兑换位（exchangeID=%d capitalType=%d），须走 msg79 client=%d",
			shopID, listing.ConfigID, listing.ExchangeID, listing.CapitalType, pl.Conn1)
		return
	}
	if listing.CapitalType == 3 {
		s.trace("npc shop buy: %s %s 是兑换币种却没有兑换号（exchangeID=0），死货位 client=%d",
			shopID, listing.ConfigID, pl.Conn1)
		return
	}
	units := max(listing.Amount, 1)
	cost := int64(listing.Price) * int64(count)
	switch listing.CapitalType {
	case 0, 1, 2:
		// 先验资再入包：余额不足 / 满包 / 物品未知都一件不动、一分不扣。
		// 标价 ≤ 0 的普通货位是坏数据（真表没有）——不白给。
		if listing.Price <= 0 || !shopCanPay(&pl.roleState, listing.CapitalType, cost) {
			s.trace("npc shop buy: %s %s x%d 需%s %d 现有 %d client=%d",
				shopID, listing.ConfigID, count, shopCapitalName(listing.CapitalType), cost,
				shopBalance(&pl.roleState, listing.CapitalType), pl.Conn1)
			return
		}
		if !s.grantShopItemUnits(pl, listing.ConfigID, units*count) {
			return // 满包/物品未知（已 trace）；不扣款
		}
		shopPay(&pl.roleState, listing.CapitalType, cost)
	default:
		s.trace("npc shop buy: %s %s capitalType=%d 未知币种拒收 client=%d",
			shopID, listing.ConfigID, listing.CapitalType, pl.Conn1)
		return
	}
	s.pushCapitalFrame(pl, listing.CapitalType)
	s.sendRoleSave(pl)
	s.trace("npc shop buy: %s %s x%d（单价 %d）→ %s余 %d client=%d",
		shopID, listing.ConfigID, count, listing.Price, shopCapitalName(listing.CapitalType),
		shopBalance(&pl.roleState, listing.CapitalType), pl.Conn1)
}

// grantShopItemUnits 商店购货入包（行变化即时推送）。
func (s *Server) grantShopItemUnits(pl *Player, configID string, total int32) bool {
	return s.grantItemUnits(pl, configID, int(total), "npc shop buy", func(item rolestate.BagItem, id string) {
		s.pushBagRow(pl, item, id)
	})
}

// bagStackRoom 容量预检用：同 configID 同分类页的未满行还能叠多少件（至多
// want）。上限取行 MaxAmount，行未标取模板行 MaxAmount，都未标＝不设限。
// 纯读，不动背包（grantItemUnits 入包前同一口径）。
func bagStackRoom(st *rolestate.RoleState, configID string, entry itemdata.Entry, want int) int {
	room := 0
	for i := range st.BagItems {
		if room >= want {
			break
		}
		row := &st.BagItems[i]
		if row.ConfigID != configID || row.ViewID != entry.ViewID {
			continue
		}
		capacity := row.MaxAmount
		if capacity <= 0 {
			capacity = entry.MaxAmount
		}
		if capacity > 0 {
			room += max(min(want-room, capacity-row.Amount), 0)
		} else {
			room = want
		}
	}
	return min(room, want)
}

// bagRowsFor 数量 amount 开新行要占几个空位：模板行 MaxAmount（未标＝不设限，
// 一行）。
func bagRowsFor(entry itemdata.Entry, amount int) int {
	if amount <= 0 {
		return 0
	}
	if entry.MaxAmount <= 0 {
		return 1
	}
	return (amount + entry.MaxAmount - 1) / entry.MaxAmount
}

// grantItemUnits 发放 total 件：同 configID 同分类页的未满行先叠堆
// （上限 = 模板行 MaxAmount；目录缺席/未标不设限），满了开新行——不可堆叠
// 物（MaxAmount=1）逐件成行；新行查物品目录取 ItemType 真值、页标与
// MaxAmount 入档。先做容量预检：放不下整单则一件不发、返回 false（调用方
// 据此不扣款——避免「部分入包不收费」）。每条变化的背包行交给 sink（what
// 是日志前缀）：购销链即时推送，任务奖励链先攒帧、按官服帧序下发。
// 服饰卡牌道具跟着发它的头发图纸（cardhair.go），图纸行也交给 sink。
func (s *Server) grantItemUnits(pl *Player, configID string, total int, what string, sink func(rolestate.BagItem, string)) bool {
	return s.grantItemUnitsFrom(pl, configID, total, what, sink, "")
}

// grantItemUnitsFrom 同 grantItemUnits；box 是这件东西出自的礼盒（开礼盒的两条路传箱子号，
// 空＝不是开礼盒得的）——礼盒里的卡牌道具跟着发的头发图纸按礼盒说明写的张数发（cardhair.go）。
func (s *Server) grantItemUnitsFrom(pl *Player, configID string, total int, what string, sink func(rolestate.BagItem, string), box string) bool {
	st := &pl.roleState
	entry, ok := s.itemCatalogOf().Lookup(configID)
	if !ok {
		s.trace("%s: 物品 %s 无目录条目拒发", what, configID)
		return false
	}
	// 预检：现有行还能叠多少、余量要开几个新行。
	newRows := bagRowsFor(entry, int(total)-bagStackRoom(st, configID, entry, int(total)))
	if free := st.FreeBagSlots(entry.ViewID); free < newRows {
		s.trace("%s: %s x%d 分类页 %d 空位不足（需 %d 行，余 %d）",
			what, configID, total, entry.ViewID, newRows, free)
		return false
	}
	// 落包：先补未满行，再开新行。
	pickupBound := s.bindTypeOf(configID) == bindTypePickup // 拾取绑定件：补进来的行也绑
	remaining := int(total)
	for i := range st.BagItems {
		row := &st.BagItems[i]
		if remaining == 0 || row.ConfigID != configID || row.ViewID != entry.ViewID {
			continue
		}
		take := remaining
		if entry.MaxAmount > 0 {
			take = max(min(take, entry.MaxAmount-row.Amount), 0)
		}
		row.Amount += take
		row.MaxAmount = entry.MaxAmount
		if pickupBound {
			row.Bind = 1
		}
		remaining -= take
		if take > 0 {
			sink(*row, configID)
		}
	}
	for remaining > 0 {
		take := remaining
		if entry.MaxAmount > 0 {
			take = min(take, entry.MaxAmount)
		}
		traits := s.itemTraitsOf(configID) // 品质 / 耐久 / 开光取装备模板（share 目录）
		if traits.ColorLevel == 0 {
			traits.ColorLevel = entry.ColorLevel
		}
		now := time.Now().Unix()
		item := rolestate.BagItem{
			Slot:       st.FreeBagSlot(entry.ViewID),
			ConfigID:   configID,
			ItemType:   entry.ItemType,
			Amount:     take,
			ViewID:     entry.ViewID,
			Seq:        st.NextItemSeq(),
			UID:        st.NewItemUID(now), // 获取时生成实例唯一 ID（裁决 Q-E7）
			EquipType:  entry.EquipType,
			Photo:      entry.Photo,
			MaxAmount:  entry.MaxAmount,
			ItemTraits: traits,
		}
		s.bindOnGrant(&item)   // 拾取绑定件入包即绑（itembind.go）：行帧自带 BindStatus=1
		s.treasureStamp(&item) // 开包 / 购销开出的宝物与 grantBagItem 同口径：入包即掷词条
		st.BagItems = append(st.BagItems, item)
		remaining -= take
		sink(item, configID)
	}
	s.taskCollectRecount(pl) // 收集步按背包件数对账（taskobjective.go）
	// 服饰卡牌道具跟着发它的头发图纸（cardhair.go）：出自礼盒的按礼盒说明写的张数发。
	s.grantCardHair(pl, configID, total, box, sink)
	return true
}

// pushBagRow 背包行成对推送（0x19 预清 + 0x18 行；编码失败只记日志）。
func (s *Server) pushBagRow(pl *Player, item rolestate.BagItem, configID string) {
	push, err := entergen.BagItemPushFrames(item)
	if err != nil {
		s.trace("bag row: 帧编码失败 %s: %v", configID, err)
		return
	}
	for _, f := range push {
		s.sendToClient(pl, f)
	}
}

// handleShopSell msg71 [71, 类别页, 槽位(1 起), 数量, configID str]：
// 槽位打中行 → 校验 configID/数量 → 扣件（清行 0x19 / 减堆 0x19+0x18）→
// 碎银入账（单价 shopSellUnit）→ 三币回帧 → 落档。
func (s *Server) handleShopSell(pl *Player, message entergen.CustomInbound) {
	if len(message.Values) < 5 {
		s.trace("npc shop sell: 畸形 values=%d client=%d", len(message.Values), pl.Conn1)
		return
	}
	category, catOK := message.Values[1].ExactInt32()
	idx, idxOK := message.Values[2].ExactInt32()
	count, countOK := message.Values[3].ExactInt32()
	if !catOK || !idxOK || !countOK || idx < 1 || count < 1 {
		s.trace("npc shop sell: 越界 category=%d idx=%d count=%d client=%d", category, idx, count, pl.Conn1)
		return
	}
	if category < 1 || category > 4 {
		category = 1 // fork 缺省分支：落道具页
	}
	configID, _ := customStringAt(message, 4) // 校验用，缺席放行
	st := &pl.roleState
	rowIdx := -1
	for i := range st.BagItems {
		if st.BagItems[i].ViewID == int(category) && st.BagItems[i].Slot == int(idx) {
			rowIdx = i
			break
		}
	}
	if rowIdx < 0 {
		s.trace("npc shop sell: 无行 view=%d idx=%d client=%d", category, idx, pl.Conn1)
		return
	}
	row := &st.BagItems[rowIdx]
	if configID != "" && configID != row.ConfigID {
		s.trace("npc shop sell: 过期格 configID=%s 应为 %s view=%d idx=%d", configID, row.ConfigID, category, idx)
		return
	}
	if row.Amount < int(count) {
		s.trace("npc shop sell: %s x%d 超堆 %d", row.ConfigID, count, row.Amount)
		return
	}
	// 帧先编好再动账（编码失败一件不动、一分不给）；单价要在删行前取：删行会盖写
	// row 指的格子。
	configID, unit := row.ConfigID, s.shopSellUnit(row.ConfigID)
	wire := entergen.BagViewOf(int(category))
	var frames [][]byte
	if row.Amount == int(count) {
		frames = entergen.BagRowRemoveFrames(wire, uint16(idx))
	} else {
		kept := *row
		kept.Amount -= int(count)
		push, err := entergen.BagItemPushFrames(kept)
		if err != nil {
			s.trace("npc shop sell: 减堆帧编码失败 %s: %v", configID, err)
			return
		}
		frames = push
	}
	row.Amount -= int(count)
	if row.Amount == 0 {
		st.BagItems = append(st.BagItems[:rowIdx], st.BagItems[rowIdx+1:]...)
	}
	for _, f := range frames {
		s.sendToClient(pl, f)
	}
	proceeds := unit * int64(count)
	pl.roleState.Money += proceeds
	s.pushMoneyFrame(pl)
	s.sendRoleSave(pl)
	s.trace("npc shop sell: %s x%d → 碎银 +%d（单价 %d，余 %d）client=%d",
		configID, count, proceeds, unit, pl.roleState.Money, pl.Conn1)
}

// pushMoneyFrame 碎银三币回帧（CapitalType1 0x10 单属性——gmcmd
// moneyFrame 同帧型，购销共用）。
func (s *Server) pushMoneyFrame(pl *Player) {
	frame, err := entergen.ObjectPropertyFrame(1, 1, 0, []entergen.IndexedProperty{
		entergen.NamedProperty("CapitalType1", entergen.Int64Value(pl.roleState.Money)),
	})
	if err != nil {
		s.trace("npc shop: 碎银帧编码失败: %v", err)
		return
	}
	s.sendToClient(pl, frame)
}

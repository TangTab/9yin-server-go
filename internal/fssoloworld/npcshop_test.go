package fssoloworld

// npcshop_test.go 商店/仓库 View 单测：帧族形态（View61 四属性+逐物品
// 0x18 行）、模板业务列贯通（npcgen 折叠后的 ShopID/DepotID）、菜单
// mark 路由（缺目录安全降级）。

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/npcshop"
)

func TestNPCShopViewFrames(t *testing.T) {
	// 表里的 page / position 列故意写乱（page=0、跳页）：货位坐标只看货架序。
	section := &npcshop.Section{ID: "Shop_yaopin_00101", NameID: "药堂", Type: 0, Pages: 1, Items: []npcshop.Item{
		{ConfigID: "drug_hp_small", Amount: 99, CapitalType: 0, Price: 500, Page: 0, Position: 0},
		{ConfigID: "exchange_token", Amount: 1, CapitalType: 3, Page: 2, Position: 0, ExchangeID: 13094},
		{ConfigID: "drug_mp_small", Amount: 1, CapitalType: 2, Price: 800, Page: 1, Position: 7},
	}}
	frames, err := npcShopViewFrames("Shop_yaopin_00101", section)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 4 { // create + 3 行
		t.Fatalf("帧数 = %d, want 4", len(frames))
	}
	create := frames[0]
	if create[0] != 0x15 {
		t.Fatalf("建视图 op = %#x", create[0])
	}
	if vid := binary.LittleEndian.Uint16(create[1:]); vid != 61 {
		t.Fatalf("视口 = %d, want 61", vid)
	}
	if cap := binary.LittleEndian.Uint16(create[3:]); cap != 100 {
		t.Fatalf("视图容量 = %d, want 100", cap)
	}
	if !containsASCII(create, "Shop_yaopin_00101") {
		t.Fatalf("建视图缺 ShopID 串: % x", create)
	}
	// 行帧：op 0x18、视口 61、objectIndex＝货架序（1 起，连续——不看表列）。
	for i, row := range frames[1:] {
		if row[0] != 0x18 {
			t.Fatalf("行 %d op = %#x", i, row[0])
		}
		if vid := binary.LittleEndian.Uint16(row[1:]); vid != 61 {
			t.Fatalf("行 %d 视口 = %d", i, vid)
		}
		if idx := binary.LittleEndian.Uint16(row[3:]); idx != uint16(i+1) {
			t.Fatalf("行 %d objectIndex = %d, want %d", i, idx, i+1)
		}
	}
	row0 := decodePropsAt(t, frames[1], 5, 7)
	if row0["ConfigID"] != "drug_hp_small" || row0["SellPrice0"] != "500" || row0["SellPrice1"] != "0" ||
		row0["ExchangeData"] != "0" || row0["MaxAmount"] != "99" {
		t.Fatalf("行 0 = %v", row0)
	}
	row1 := decodePropsAt(t, frames[2], 5, 7)
	if row1["ConfigID"] != "exchange_token" || row1["SellPrice0"] != "0" || row1["SellPrice1"] != "0" ||
		row1["SellPrice2"] != "0" || row1["ExchangeData"] != "13094" {
		t.Fatalf("兑换行 = %v（三价全 0 + ExchangeData＝兑换号）", row1)
	}
	if row2 := decodePropsAt(t, frames[3], 5, 7); row2["SellPrice2"] != "800" {
		t.Fatalf("官银行 = %v", row2)
	}
	// 大店：视图容量盖得住货架（164 行 → 170）。
	big := &npcshop.Section{ID: "Shop_big", Items: make([]npcshop.Item, 164)}
	for i := range big.Items {
		big.Items[i] = npcshop.Item{ConfigID: "x", Page: 1}
	}
	bigFrames, err := npcShopViewFrames("Shop_big", big)
	if err != nil {
		t.Fatal(err)
	}
	if cap := binary.LittleEndian.Uint16(bigFrames[0][3:]); cap != 170 || len(bigFrames) != 165 {
		t.Fatalf("大店容量 = %d 帧 %d, want 170 / 165", cap, len(bigFrames))
	}
	if idx := binary.LittleEndian.Uint16(bigFrames[164][3:]); idx != 164 {
		t.Fatalf("末行 objectIndex = %d, want 164", idx)
	}
}

func containsASCII(frame []byte, s string) bool {
	for i := 0; i+len(s) <= len(frame); i++ {
		if string(frame[i:i+len(s)]) == s {
			return true
		}
	}
	return false
}

func TestNPCServicesFromFoldedColumns(t *testing.T) {
	// npcgen 2026-11-23 折叠后的真实档：胡大勇（Shop_weapon_00401）/
	// 金四爷（DepotID=1）业务列直通 npcServicesOf。
	services := npcServicesOf(map[string]string{"ShopID": "Shop_weapon_00401", "NpcType": "62"})
	if len(services) != 1 || services[0].mark != npcMarkShop || services[0].value != "Shop_weapon_00401" {
		t.Fatalf("商店列贯通异常: %+v", services)
	}
	services = npcServicesOf(map[string]string{"DepotID": "1", "NpcType": "67"})
	if len(services) != 1 || services[0].mark != npcMarkDepot || services[0].value != "1" {
		t.Fatalf("仓库列贯通异常: %+v", services)
	}
	// mark 匹配（npcMenuServiceByFuncID）。
	if _, ok := npcMenuServiceByFuncID(services, 807000000); !ok {
		t.Fatal("仓库 mark 807000000 未匹配")
	}
	if _, ok := npcMenuServiceByFuncID(nil, 805000000); ok {
		t.Fatal("空服务列不应匹配")
	}
	// born03 目录贯通：再生后模板行携带 ShopID（npcfeed 联查 → 服务列）。
	s := newNpcTestServer(t)
	found := 0
	for _, sp := range s.sceneNPCCatalog("born03_yanyuzhuang").spawns {
		if sp.ConfigID == "FuncNpc00051" {
			found++
			svc := npcServicesOf(sp.Template)
			if len(svc) != 1 || svc[0].mark != npcMarkShop || svc[0].value != "Shop_weapon_00401" {
				t.Fatalf("胡大勇目录服务异常: %+v", svc)
			}
		}
	}
	if found == 0 {
		t.Fatal("born03 目录未找到 FuncNpc00051（再生档异常）")
	}
}

func TestNPCShopMarkRouting(t *testing.T) {
	// mark 805000000：无目录/缺节安全降级（trace 留痕不 panic），目录
	// 命中走帧族（sendToClient 空 inner 扇出，零连接安全）。
	s := newNpcTestServer(t)
	pl := &Player{Conn1: 7, State: PlOnline}
	if s.openNPCShopView(pl, "Shop_nope") {
		t.Fatal("缺目录不应开窗")
	}
	// NINEYIN_SHOP_INI 指向夹具档 → 命中开窗。
	dir := t.TempDir()
	fixture := filepath.Join(dir, "shop.ini")
	if err := os.WriteFile(fixture, []byte("[Shop_weapon_00401]\nNameID=铁匠铺\nType=0\n0=sword_iron_001,1,0,2500,0,1,0,,\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NINEYIN_SHOP_INI", fixture)
	// 进程级缓存按 root 锚定：测试 Server 与前次调用同 root，需重置。
	npcShopMu.Lock()
	npcShopRootTried = ""
	npcShopMu.Unlock()
	if !s.openNPCShopView(pl, "Shop_weapon_00401") {
		t.Fatal("目录命中应开窗")
	}
	// 仓库开窗（无数据依赖）。
	s.openNPCDepotView(pl) // 无 panic 即过（帧走空 inner）
	// 菜单路由：服务 mark → 关对话+开窗（end-to-end 分支进入）。
	menu := &npcActiveMenu{
		objectID: 5, ownerID: 6,
		services: npcServicesOf(map[string]string{"ShopID": "Shop_weapon_00401", "NpcType": "62"}),
	}
	npcMenuMu.Lock()
	npcMenuState[pl.Conn1] = menu
	npcMenuMu.Unlock()
	if !s.handleNPCMenuSelect(pl, npcObjectRequest{ObjectID: 5, OwnerID: 6, FuncID: 805000000}) {
		t.Fatal("商店 mark 应已受理")
	}
	npcMenuMu.Lock()
	_, still := npcMenuState[pl.Conn1]
	npcMenuMu.Unlock()
	if still {
		t.Fatal("商店开窗后菜单应清除")
	}
}

func TestNPCShopBuySell(t *testing.T) {
	// 购：碎银扣款+叠堆/新行+存档；卖：扣件+碎银入账。
	s := newNpcTestServer(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "shop.ini"),
		[]byte("[Shop_yaopin_00101]\nNameID=药堂\nType=0\n0=yaopin_00100,1,1,8,0,1,0,0,0\n0=yaopin_00300,1,1,40,0,1,1,0,0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	itemDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(itemDir, "tool_item.ini"),
		[]byte("[yaopin_00100]\nItemType=1\nMaxAmount=30\n\n[yaopin_00300]\nItemType=2\nMaxAmount=30\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NINEYIN_SHOP_INI", filepath.Join(dir, "shop.ini"))
	t.Setenv("NINEYIN_ITEM_DIR", itemDir)
	npcShopMu.Lock()
	npcShopRootTried = ""
	npcShopMu.Unlock()
	resetItemCatalog()

	pl := &Player{Conn1: 11, State: PlOnline}
	pl.roleState.Money = 1000
	pl.haveRoleState = true

	// 买 2 件 yaopin_00100（单价 8）：新行 view1 slot1 type1。
	s.handleShopBuy(pl, shopMsg("Shop_yaopin_00101", 0, 1, 2))
	if len(pl.roleState.BagItems) != 1 {
		t.Fatalf("购后行数 = %d, want 1", len(pl.roleState.BagItems))
	}
	item := pl.roleState.BagItems[0]
	if item.ConfigID != "yaopin_00100" || item.Amount != 2 || item.ViewID != 1 || item.ItemType != 1 {
		t.Fatalf("新行异常: %+v", item)
	}
	if pl.roleState.Money != 1000-16 {
		t.Fatalf("碎银 = %d, want 984", pl.roleState.Money)
	}
	// 再买 3 件：同 configID 叠堆。
	s.handleShopBuy(pl, shopMsg("Shop_yaopin_00101", 0, 1, 3))
	if len(pl.roleState.BagItems) != 1 || pl.roleState.BagItems[0].Amount != 5 {
		t.Fatalf("叠堆异常: %+v", pl.roleState.BagItems)
	}
	if pl.roleState.Money != 1000-16-24 {
		t.Fatalf("叠堆购后碎银 = %d, want 960", pl.roleState.Money)
	}
	// 余额不足拒：单价 40 x 98。
	s.handleShopBuy(pl, shopMsg("Shop_yaopin_00101", 0, 2, 98))
	if pl.roleState.Money != 960 || pl.roleState.BagItems[0].Amount != 5 {
		t.Fatalf("余额不足不应动账: money=%d items=%+v", pl.roleState.Money, pl.roleState.BagItems)
	}
	// 卖 4 件：减堆 + 碎银 4×8（出售单价拿商店售价 8 封顶，不按固定 10）。
	s.handleShopSell(pl, sellMsg(1, 1, 4, "yaopin_00100"))
	if len(pl.roleState.BagItems) != 1 || pl.roleState.BagItems[0].Amount != 1 {
		t.Fatalf("出售后行异常: %+v", pl.roleState.BagItems)
	}
	if pl.roleState.Money != 960+32 {
		t.Fatalf("出售后碎银 = %d, want 992", pl.roleState.Money)
	}
	// 卖清余量：行移除；买卖一轮不赚不亏。
	s.handleShopSell(pl, sellMsg(1, 1, 1, ""))
	if len(pl.roleState.BagItems) != 0 {
		t.Fatalf("清售后行数 = %d, want 0", len(pl.roleState.BagItems))
	}
	if pl.roleState.Money != 1000 {
		t.Fatalf("清售后碎银 = %d, want 1000", pl.roleState.Money)
	}
}

// TestNPCShopExchangeRowAnyCurrency 带兑换号的货位不论币种都是兑换位（真表 16 行官银 /
// 碎银币种、标价 0、代价写在兑换节里）：开窗行带 ExchangeData、三价全 0；msg70 买不动、
// msg79 按兑换节收钱发货。标价 ≤ 0 的普通货位是坏数据，不白给。回购价拿商店最低售价
// 封顶：4 碎银的货买了卖不赚（商店不收的货照旧 10）。
func TestNPCShopExchangeRowAnyCurrency(t *testing.T) {
	s := newNpcTestServer(t)
	dir := t.TempDir()
	files := map[string]string{
		"shop.ini": strings.Join([]string{
			"[Shop_excmix]", "NameID=混合测试", "Type=0",
			"0=ngpage_1,1,2,0,0,1,0,9001,0",    // 官银币种标价 0，代价在兑换节
			"0=pose_1,1,2,100000,0,1,1,9002,0", // 官银标价 100000 + 兑换号（兑换节里同价）
			"0=odd_free,1,1,0,0,1,2,0",         // 碎银币种标价 0、没兑换号：坏数据
			"0=token_silver,1,1,4,0,1,3,0",     // 碎银 4
			"",
		}, "\n"),
		"exchangeitem.ini": "[9001]\nProp=CapitalType2,1000000\n\n[9002]\nProp=CapitalType2,100000\n",
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	itemDir := t.TempDir()
	parts := make([]string, 0, 16)
	for _, id := range []string{"ngpage_1", "pose_1", "odd_free", "token_silver"} {
		parts = append(parts, "["+id+"]", "ItemType=1", "MaxAmount=30", "")
	}
	if err := os.WriteFile(filepath.Join(itemDir, "tool_item.ini"), []byte(strings.Join(parts, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NINEYIN_SHOP_INI", filepath.Join(dir, "shop.ini"))
	t.Setenv("NINEYIN_EXCHANGE_INI", filepath.Join(dir, "exchangeitem.ini"))
	t.Setenv("NINEYIN_ITEM_DIR", itemDir)
	resetShopCachesForTest()
	t.Cleanup(resetShopCachesForTest)

	pl := exchangeTestPlayer()
	st := &pl.roleState
	st.Money, st.OfficialSilver = 100, 1_000_000
	frames := captureFrames(t)

	// 开窗行：兑换位带 ExchangeData、三价全 0（标价列只给兑换窗复述用）。
	section, ok := s.shopCatalogOf().Section("Shop_excmix")
	if !ok {
		t.Fatal("缺 Shop_excmix 节")
	}
	view, err := npcShopViewFrames("Shop_excmix", section)
	if err != nil {
		t.Fatal(err)
	}
	if row := decodePropsAt(t, view[1], 5, 7); row["ExchangeData"] != "9001" || row["SellPrice2"] != "0" {
		t.Fatalf("官银兑换位行 = %v", row)
	}
	if row := decodePropsAt(t, view[2], 5, 7); row["ExchangeData"] != "9002" || row["SellPrice2"] != "0" {
		t.Fatalf("带标价的兑换位行 = %v", row)
	}
	if row := decodePropsAt(t, view[4], 5, 7); row["ExchangeData"] != "0" || row["SellPrice1"] != "4" {
		t.Fatalf("普通行 = %v", row)
	}

	// msg70：兑换位买不动（标价 0 的不白拿，标价 100000 的也不按标价卖）；坏数据行不白给。
	for _, pos := range []int32{1, 2, 3} {
		s.dispatchCustom(pl, shopMsg("Shop_excmix", 0, pos, 1))
	}
	if st.OfficialSilver != 1_000_000 || len(st.BagItems) != 0 || len(*frames) != 0 {
		t.Fatalf("msg70 不该买到兑换位 / 标价 0 的货：官银=%d items=%+v frames=%d",
			st.OfficialSilver, st.BagItems, len(*frames))
	}

	// C2S 64：兑换窗照开，配置串＝兑换节。
	s.dispatchCustom(pl, exchangeFormMsg(61, 1, "Shop_excmix", 0, 1))
	entry, ok := s.exchangeCatalogOf().Lookup(9001)
	if !ok {
		t.Fatal("兑换表缺 9001")
	}
	if len(*frames) != 1 {
		t.Fatalf("64 应答 %d 帧，want 1", len(*frames))
	}
	vals, decoded := decodeCustomFrame((*frames)[0])
	if !decoded || vals[len(vals)-1].text != entry.ConfigString() {
		t.Fatalf("557 = %+v，配置串 want %q", vals, entry.ConfigString())
	}
	// msg79：按兑换节收官银 100 万（刚好够）→ 发货；再兑第二行官银不够 → 整单不动。
	*frames = nil
	s.dispatchCustom(pl, shopExchangeMsg("Shop_excmix", 0, 1, 1))
	if st.OfficialSilver != 0 || shopBagCount(st, "ngpage_1") != 1 {
		t.Fatalf("兑换后: 官银=%d items=%+v", st.OfficialSilver, st.BagItems)
	}
	*frames = nil
	s.dispatchCustom(pl, shopExchangeMsg("Shop_excmix", 0, 2, 1))
	if st.OfficialSilver != 0 || shopBagCount(st, "pose_1") != 0 || len(*frames) != 0 {
		t.Fatalf("官银不够不该成交：官银=%d pose_1=%d frames=%d",
			st.OfficialSilver, shopBagCount(st, "pose_1"), len(*frames))
	}

	// 回购价封顶：4 碎银的货买了卖回 4（原固定 10，买卖一轮净赚 6）；商店不收的照旧 10。
	if unit := s.shopSellUnit("Token_Silver"); unit != 4 {
		t.Fatalf("token_silver 出售单价 = %d, want 4", unit)
	}
	if unit := s.shopSellUnit("ngpage_1"); unit != shopSellUnitSilver {
		t.Fatalf("商店不收的货出售单价 = %d, want %d", unit, shopSellUnitSilver)
	}
	s.dispatchCustom(pl, shopMsg("Shop_excmix", 0, 4, 5))
	if st.Money != 80 {
		t.Fatalf("买 5 件后碎银 = %d, want 80", st.Money)
	}
	sellRow := func(configID string, count int32) {
		t.Helper()
		for _, row := range st.BagItems {
			if row.ConfigID == configID {
				s.dispatchCustom(pl, sellMsg(int32(row.ViewID), int32(row.Slot), count, configID))
				return
			}
		}
		t.Fatalf("背包里没有 %s", configID)
	}
	sellRow("token_silver", 5)
	if st.Money != 100 {
		t.Fatalf("5 件卖回后碎银 = %d, want 100（不赚不亏）", st.Money)
	}
	sellRow("ngpage_1", 1)
	if st.Money != 110 || len(st.BagItems) != 0 {
		t.Fatalf("商店不收的货卖 10：碎银=%d items=%+v", st.Money, st.BagItems)
	}
}

// shopMsg msg70 线形（[70, shopId, page, pos, count]）。
func shopMsg(shopID string, page, pos, count int32) entergen.CustomInbound {
	return entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: 70},
		{Type: 6, Text: shopID},
		{Type: 2, Int32: page},
		{Type: 2, Int32: pos},
		{Type: 2, Int32: count},
	}}
}

// sellMsg msg71 线形（[71, category, idx, count, configID]）。
func sellMsg(category, idx, count int32, configID string) entergen.CustomInbound {
	return entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: 71},
		{Type: 2, Int32: category},
		{Type: 2, Int32: idx},
		{Type: 2, Int32: count},
		{Type: 6, Text: configID},
	}}
}

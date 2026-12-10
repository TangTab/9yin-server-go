package fssoloworld

// npcexchange_test.go NPC 兑换商店（npcexchange.go）：C2S 64 → S2C 557 配置串、
// C2S 69 → S2C 508 条件三元组、C2S 79 成交（核料 → 扣料 → 扣币 → 发货 → 绑定）
// 与各类拒兑（材料不足 / 余额不足 / 未建模属性 / 非兑换位 / 越界）、发货预检
// 的扣料腾位、三币购买（msg70 的 0 黄金 / 2 官银）、GM shop 命令方言。

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/exchangedata"
	"github.com/lizhanyin/9yin-server-go/internal/npcshop"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

const exchangeTestShop = "Shop_test_exchange"

// exchangeFixTables 三张夹具表（店铺 / 兑换 / 物品目录）挂到 env 并重置进程级
// 缓存；用例收尾再重置一遍，免得夹具目录留给后面的用例。
//
// 货架（货架序，客户端回传的格号＝货架序+1）：0 medal_x(兑换 5001) 1 medal_gold
// (5002) 2 medal_bind(5003) 3 medal_free(5004) 4 medal_unmodeled(5005)
// 5 token_silver(碎银 50) 6 token_gold(黄金 7) 7 token_card(官银 9)。表里的
// page / position 列故意写乱。
func exchangeFixTables(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"shop.ini": strings.Join([]string{
			"[" + exchangeTestShop + "]",
			"NameID=兑换测试",
			"Type=1",
			"0=medal_x,1,3,0,0,1,0,5001,0",
			"0=medal_gold,1,3,0,0,2,0,5002,0",
			"0=medal_bind,1,3,0,0,0,0,5003,0",
			"0=medal_free,1,3,0,0,1,5,5004,0",
			"0=medal_unmodeled,1,3,0,0,1,9,5005,0",
			"0=token_silver,1,1,50,0,1,1,0",
			"0=token_gold,1,0,7,0,1,2,0",
			"0=token_card,1,2,9,0,1,3,0",
			"",
		}, "\n"),
		"exchangeitem.ini": strings.Join([]string{
			"[5001]",
			"Item=mat_a,2;mat_b,1",
			"",
			"[5002]",
			"Item=mat_a,1",
			"Prop=CapitalType0,10",
			"",
			"[5003]",
			"BindStatus=1",
			"Condition=933",
			"Condition2=111404,111523",
			"ConditionType=1",
			"Filters=111523",
			"Item=mat_b,3",
			"Prop=CapitalType1,100",
			"",
			"[5004]",
			"",
			"[5005]",
			"Prop=SchoolContribute,40",
			"",
		}, "\n"),
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	itemDir := t.TempDir()
	items := []string{"medal_x", "medal_gold", "medal_bind", "medal_free", "medal_unmodeled",
		"token_silver", "token_gold", "token_card", "mat_a", "mat_b"}
	parts := make([]string, 0, len(items)*3)
	for _, id := range items {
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
}

// resetShopCachesForTest 清店铺 / 兑换 / 物品三份进程级目录缓存。
func resetShopCachesForTest() {
	npcShopMu.Lock()
	npcShopRootTried = ""
	npcShopMu.Unlock()
	resetExchangeCatalog()
	resetItemCatalog()
}

// exchangeTestPlayer 有 roleState 的在线真人。
func exchangeTestPlayer() *Player {
	pl := &Player{Conn1: 11, State: PlOnline}
	pl.haveRoleState = true
	return pl
}

// exchangeFormMsg C2S 64 线形（[64, viewid, bindindex, shopid, page, pos]）。
func exchangeFormMsg(viewID, bindIndex int32, shopID string, page, pos int32) entergen.CustomInbound {
	return customMsg(64, customInt(viewID), customInt(bindIndex), customStr(shopID), customInt(page), customInt(pos))
}

// shopExchangeMsg C2S 79 线形（[79, shopid, page, pos, 份数]）。
func shopExchangeMsg(shopID string, page, pos, count int32) entergen.CustomInbound {
	return customMsg(79, customStr(shopID), customInt(page), customInt(pos), customInt(count))
}

// bagRowConfigIDs 捕获帧里背包行 0x18（非 View61）的 ConfigID 按序。
func bagRowConfigIDs(t *testing.T, frames [][]byte) []string {
	t.Helper()
	var out []string
	for _, f := range frames {
		if len(f) < 7 || f[0] != 0x18 {
			continue
		}
		view := int(f[1]) | int(f[2])<<8
		if view == int(npcShopViewport) {
			continue
		}
		out = append(out, decodePropsAt(t, f, 5, 7)["ConfigID"])
	}
	return out
}

// capitalFrames 捕获帧里 0x10 余额帧的 (币种属性名, 值) 按序。
func capitalFrames(t *testing.T, frames [][]byte) [][2]string {
	t.Helper()
	var out [][2]string
	for _, f := range frames {
		if len(f) < 12 || f[0] != 0x10 {
			continue
		}
		for name, value := range decodePropsAt(t, f, 10, 12) {
			out = append(out, [2]string{name, value})
		}
	}
	return out
}

// TestNPCExchangeFormAndConditions C2S 64 → S2C 557（回显五参 + 配置串）；非兑换位 /
// 未知店零应答；C2S 69 → S2C 508 三元组，没有 Condition2 的节不回。
func TestNPCExchangeFormAndConditions(t *testing.T) {
	s := newNpcTestServer(t)
	exchangeFixTables(t)
	pl := exchangeTestPlayer()
	frames := captureFrames(t)

	s.dispatchCustom(pl, exchangeFormMsg(61, 3, exchangeTestShop, 0, 3))
	if len(*frames) != 1 {
		t.Fatalf("64 应答 %d 帧，want 1", len(*frames))
	}
	vals, ok := decodeCustomFrame((*frames)[0])
	want := []customVal{
		{kind: 2, i32: 557}, {kind: 2, i32: 61}, {kind: 2, i32: 3},
		{kind: 6, text: exchangeTestShop}, {kind: 2, i32: 0}, {kind: 2, i32: 3},
		{kind: 6, text: "0||1|mat_b,3|1|0|1|933|111404,111523|111523|CapitalType1,100"},
	}
	if !ok || !reflect.DeepEqual(vals, want) {
		t.Fatalf("557 = %+v（ok=%v）\nwant %+v", vals, ok, want)
	}
	*frames = nil
	// 非兑换位（碎银货位）/ 未知店 / 畸形：零应答。
	s.dispatchCustom(pl, exchangeFormMsg(61, 6, exchangeTestShop, 0, 6))
	s.dispatchCustom(pl, exchangeFormMsg(61, 1, "Shop_nope", 0, 1))
	s.dispatchCustom(pl, customMsg(64, customInt(61)))
	if len(*frames) != 0 {
		t.Fatalf("非兑换位应零应答，实发 %d 帧", len(*frames))
	}

	s.dispatchCustom(pl, customMsg(69, customInt(5003)))
	if len(*frames) != 1 {
		t.Fatalf("508 应答 %d 帧，want 1", len(*frames))
	}
	vals, ok = decodeCustomFrame((*frames)[0])
	want = []customVal{
		{kind: 2, i32: 508}, {kind: 2, i32: 111404}, {kind: 2, i32: 1}, {kind: 2, i32: 1},
		{kind: 2, i32: 111523}, {kind: 2, i32: 1}, {kind: 2, i32: 1},
	}
	if !ok || !reflect.DeepEqual(vals, want) {
		t.Fatalf("508 = %+v", vals)
	}
	*frames = nil
	s.dispatchCustom(pl, customMsg(69, customInt(5001))) // 没有 Condition2
	s.dispatchCustom(pl, customMsg(69, customInt(999999)))
	if len(*frames) != 0 {
		t.Fatalf("无 Condition2 / 未知号不该回，实发 %d 帧", len(*frames))
	}
}

// TestNPCExchangeDeal 成交与拒兑：材料 / 货币逐项核，缺任一项整单不动；成交帧
// 序＝扣料 → 货币 → 发货；BindStatus 发绑定件；免费节；未建模属性拒；msg70 买
// 不了兑换位、msg79 兑不了普通货位；份数越界拒。
func TestNPCExchangeDeal(t *testing.T) {
	s := newNpcTestServer(t)
	exchangeFixTables(t)
	pl := exchangeTestPlayer()
	st := &pl.roleState
	frames := captureFrames(t)
	seed := func(configID string, slot, amount int) {
		st.BagItems = append(st.BagItems, rolestate.BagItem{
			Slot: slot, ConfigID: configID, ItemType: 1, ViewID: 1, Seq: int64(slot), Amount: amount, MaxAmount: 30})
	}

	// 没材料：整单不动、零帧。
	s.dispatchCustom(pl, shopExchangeMsg(exchangeTestShop, 0, 1, 1))
	if len(st.BagItems) != 0 || len(*frames) != 0 {
		t.Fatalf("材料不足不该动：items=%+v frames=%d", st.BagItems, len(*frames))
	}

	// mat_a ×3、mat_b ×2；兑 1 份 5001（mat_a 2 + mat_b 1 → medal_x 1）。
	seed("mat_a", 1, 3)
	seed("mat_b", 2, 2)
	s.dispatchCustom(pl, shopExchangeMsg(exchangeTestShop, 0, 1, 1))
	if shopBagCount(st, "mat_a") != 1 || shopBagCount(st, "mat_b") != 1 || shopBagCount(st, "medal_x") != 1 {
		t.Fatalf("成交后背包: %+v", st.BagItems)
	}
	if got := bagRowConfigIDs(t, *frames); !reflect.DeepEqual(got, []string{"mat_a", "mat_b", "medal_x"}) {
		t.Fatalf("行帧序 = %v，want 扣料 mat_a、mat_b 在前、发货 medal_x 在后", got)
	}
	// 再兑 2 份：mat_a 要 4 只有 1 → 拒，零帧。
	*frames = nil
	s.dispatchCustom(pl, shopExchangeMsg(exchangeTestShop, 0, 1, 2))
	if shopBagCount(st, "mat_a") != 1 || len(*frames) != 0 {
		t.Fatalf("材料不足的 2 份不该成交：mat_a=%d frames=%d", shopBagCount(st, "mat_a"), len(*frames))
	}

	// 5002：mat_a 1 + 黄金 10/份。黄金 0 → 拒；给 25 后 2 份（mat_a 要 2）→ 拒；
	// 1 份 → 黄金 15、mat_a 行删净。
	s.dispatchCustom(pl, shopExchangeMsg(exchangeTestShop, 0, 2, 1))
	if shopBagCount(st, "mat_a") != 1 || st.Gold != 0 || len(*frames) != 0 {
		t.Fatalf("黄金不足不该成交：gold=%d frames=%d", st.Gold, len(*frames))
	}
	st.Gold = 25
	s.dispatchCustom(pl, shopExchangeMsg(exchangeTestShop, 0, 2, 2))
	if st.Gold != 25 || shopBagCount(st, "medal_gold") != 0 {
		t.Fatalf("2 份材料不够不该扣黄金：gold=%d", st.Gold)
	}
	*frames = nil
	s.dispatchCustom(pl, shopExchangeMsg(exchangeTestShop, 0, 2, 1))
	if st.Gold != 15 || shopBagCount(st, "mat_a") != 0 || shopBagCount(st, "medal_gold") != 1 {
		t.Fatalf("黄金兑换后: gold=%d items=%+v", st.Gold, st.BagItems)
	}
	if got := capitalFrames(t, *frames); !reflect.DeepEqual(got, [][2]string{{"CapitalType0", "15"}}) {
		t.Fatalf("货币帧 = %v，want 黄金 15", got)
	}

	// 5003：mat_b 3 + 碎银 100/份，兑出物绑定。补 mat_b ×3（另一行）。
	seed("mat_b", 3, 3)
	st.Money = 150
	s.dispatchCustom(pl, shopExchangeMsg(exchangeTestShop, 0, 3, 2)) // mat_b 要 6 只有 4
	if st.Money != 150 {
		t.Fatalf("材料不够不该扣碎银：money=%d", st.Money)
	}
	*frames = nil
	s.dispatchCustom(pl, shopExchangeMsg(exchangeTestShop, 0, 3, 1))
	if st.Money != 50 || shopBagCount(st, "mat_b") != 1 || shopBagCount(st, "medal_bind") != 1 {
		t.Fatalf("绑定兑换后: money=%d mat_b=%d items=%+v", st.Money, shopBagCount(st, "mat_b"), st.BagItems)
	}
	bound := false
	for _, row := range st.BagItems {
		if row.ConfigID == "medal_bind" && row.Bind == 1 {
			bound = true
		}
	}
	if !bound {
		t.Fatalf("BindStatus=1 的兑出物没绑: %+v", st.BagItems)
	}
	// 行帧里 medal_bind 自带 BindStatus=1、货币帧 CapitalType1=50。
	sawBound, sawMoney := false, false
	for _, f := range *frames {
		if len(f) >= 7 && f[0] == 0x18 {
			props := decodePropsAt(t, f, 5, 7)
			if props["ConfigID"] == "medal_bind" && props["BindStatus"] == "1" {
				sawBound = true
			}
		}
	}
	for _, kv := range capitalFrames(t, *frames) {
		if kv == [2]string{"CapitalType1", "50"} {
			sawMoney = true
		}
	}
	if !sawBound || !sawMoney {
		t.Fatalf("绑定行帧 %v / 碎银帧 %v", sawBound, sawMoney)
	}

	// 5004 空节（材料货币都没写）：白拿，拒——兑不出，窗也不开（真表里这种节挂在世界
	// NPC 的店上，单次最多 99 件）。
	*frames = nil
	s.dispatchCustom(pl, shopExchangeMsg(exchangeTestShop, 0, 4, 1))
	s.dispatchCustom(pl, exchangeFormMsg(61, 5, exchangeTestShop, 0, 4))
	if shopBagCount(st, "medal_free") != 0 || len(*frames) != 0 {
		t.Fatalf("白拿节应拒: medal_free=%d frames=%d", shopBagCount(st, "medal_free"), len(*frames))
	}
	// 5005 未建模属性：拒。
	*frames = nil
	s.dispatchCustom(pl, shopExchangeMsg(exchangeTestShop, 0, 5, 1))
	if shopBagCount(st, "medal_unmodeled") != 0 || len(*frames) != 0 {
		t.Fatalf("未建模属性不该兑：frames=%d", len(*frames))
	}
	// msg70 买兑换位：拒（兑换位只认 79）。
	before := shopBagCount(st, "medal_x")
	s.dispatchCustom(pl, shopMsg(exchangeTestShop, 0, 1, 1))
	if shopBagCount(st, "medal_x") != before || len(*frames) != 0 {
		t.Fatalf("msg70 不该买到兑换位：medal_x=%d frames=%d", shopBagCount(st, "medal_x"), len(*frames))
	}
	// msg79 兑普通货位：拒。
	s.dispatchCustom(pl, shopExchangeMsg(exchangeTestShop, 0, 6, 1))
	if shopBagCount(st, "token_silver") != 0 || len(*frames) != 0 {
		t.Fatalf("msg79 不该兑普通货位：frames=%d", len(*frames))
	}
	// 份数越界 / 未知店 / 空货位：拒。
	for _, msg := range []entergen.CustomInbound{
		shopExchangeMsg(exchangeTestShop, 0, 1, 0), shopExchangeMsg(exchangeTestShop, 0, 1, 100),
		shopExchangeMsg("Shop_nope", 0, 1, 1), shopExchangeMsg(exchangeTestShop, 3, 1, 1),
	} {
		s.dispatchCustom(pl, msg)
	}
	if len(*frames) != 0 {
		t.Fatalf("越界不该有帧：%d", len(*frames))
	}
}

// TestNPCExchangeFullBagNeedsHeadroom 发货预检：分类页塞满时，扣料腾不出发货
// 要的行就拒；扣空一行腾出格子就成交。
func TestNPCExchangeFullBagNeedsHeadroom(t *testing.T) {
	s := newNpcTestServer(t)
	exchangeFixTables(t)
	pl := exchangeTestPlayer()
	st := &pl.roleState
	frames := captureFrames(t)
	// 分类页 1 的格子全用顶满的 medal_x 堆（每行 30＝夹具模板上限，发货叠不进
	// 去）占住，只留最后一格放 mat_a。
	for slot := 1; st.FreeBagSlots(1) > 1; slot++ {
		st.BagItems = append(st.BagItems, rolestate.BagItem{
			Slot: slot, ConfigID: "medal_x", ItemType: 1, ViewID: 1, Seq: int64(slot), Amount: 30, MaxAmount: 30})
	}
	st.BagItems = append(st.BagItems, rolestate.BagItem{
		Slot: len(st.BagItems) + 1, ConfigID: "mat_a", ItemType: 1, ViewID: 1,
		Seq: int64(len(st.BagItems) + 1), Amount: 2, MaxAmount: 30})
	st.Gold = 100
	// 5002（mat_a 1 + 黄金 10 → medal_gold）：mat_a 减到 1、行不删，页内没有
	// 空位给 medal_gold 开新行 → 整单不动。
	s.dispatchCustom(pl, shopExchangeMsg(exchangeTestShop, 0, 2, 1))
	if shopBagCount(st, "mat_a") != 2 || st.Gold != 100 || shopBagCount(st, "medal_gold") != 0 || len(*frames) != 0 {
		t.Fatalf("腾不出格子不该成交：mat_a=%d gold=%d items=%d frames=%d",
			shopBagCount(st, "mat_a"), st.Gold, len(st.BagItems), len(*frames))
	}
	// mat_a 只剩 1 件：扣掉即删行、腾出那一格 → 成交。
	last := len(st.BagItems) - 1
	st.BagItems[last].Amount = 1
	s.dispatchCustom(pl, shopExchangeMsg(exchangeTestShop, 0, 2, 1))
	if shopBagCount(st, "mat_a") != 0 || st.Gold != 90 || shopBagCount(st, "medal_gold") != 1 {
		t.Fatalf("扣料腾位后该成交：mat_a=%d gold=%d medal_gold=%d",
			shopBagCount(st, "mat_a"), st.Gold, shopBagCount(st, "medal_gold"))
	}
}

// TestNPCShopBuyCurrencies msg70 三币：0 黄金 / 1 碎银 / 2 官银各扣各的、各推各的
// 余额帧；余额不足一件不动。
func TestNPCShopBuyCurrencies(t *testing.T) {
	s := newNpcTestServer(t)
	exchangeFixTables(t)
	pl := exchangeTestPlayer()
	st := &pl.roleState
	frames := captureFrames(t)
	st.Money, st.Gold, st.OfficialSilver = 100, 100, 100

	s.dispatchCustom(pl, shopMsg(exchangeTestShop, 0, 6, 2)) // token_silver ×2 = 碎银 100
	s.dispatchCustom(pl, shopMsg(exchangeTestShop, 0, 7, 3)) // token_gold ×3 = 黄金 21
	s.dispatchCustom(pl, shopMsg(exchangeTestShop, 0, 8, 2)) // token_card ×2 = 官银 18
	if st.Money != 0 || st.Gold != 79 || st.OfficialSilver != 82 {
		t.Fatalf("三币 = %d/%d/%d, want 0/79/82", st.Money, st.Gold, st.OfficialSilver)
	}
	if got := capitalFrames(t, *frames); !reflect.DeepEqual(got, [][2]string{
		{"CapitalType1", "0"}, {"CapitalType0", "79"}, {"CapitalType2", "82"}}) {
		t.Fatalf("余额帧 = %v", got)
	}
	// 碎银花光后再买：拒，不动货。
	*frames = nil
	s.dispatchCustom(pl, shopMsg(exchangeTestShop, 0, 6, 1))
	if shopBagCount(st, "token_silver") != 2 || len(*frames) != 0 {
		t.Fatalf("余额不足不该成交：token_silver=%d frames=%d", shopBagCount(st, "token_silver"), len(*frames))
	}
	// 越界：页外格 / 0 件 / 超量 / 未知店。
	for _, msg := range []entergen.CustomInbound{
		shopMsg(exchangeTestShop, 1, 1, 1), shopMsg(exchangeTestShop, 0, 9, 1), shopMsg(exchangeTestShop, 0, 10, 1),
		shopMsg(exchangeTestShop, 0, 6, 0), shopMsg(exchangeTestShop, 0, 6, 99),
		shopMsg("Shop_nope", 0, 1, 1),
	} {
		s.dispatchCustom(pl, msg)
	}
	if len(*frames) != 0 {
		t.Fatalf("越界不该有帧：%d", len(*frames))
	}
}

// TestShopSimTake 扣料腾位的模拟扣：尾行起扣、扣空的行移除、不够时扣到空为止。
func TestShopSimTake(t *testing.T) {
	items := []rolestate.BagItem{
		{ConfigID: "a", Amount: 2}, {ConfigID: "b", Amount: 5}, {ConfigID: "a", Amount: 4},
	}
	shopSimTake(&items, "a", 5) // 尾行的 a 4 + 首行的 a 1
	if len(items) != 2 || items[0].ConfigID != "a" || items[0].Amount != 1 || items[1].Amount != 5 {
		t.Fatalf("模拟扣 = %+v", items)
	}
	shopSimTake(&items, "a", 9) // 不够：能扣的扣光
	if len(items) != 1 || items[0].ConfigID != "b" {
		t.Fatalf("不够时的模拟扣 = %+v", items)
	}
	shopSimTake(&items, "zzz", 1)
	if len(items) != 1 {
		t.Fatalf("扣不存在的物品不该动背包: %+v", items)
	}
}

// TestNPCShopGMCommand gm shop：info / find / exchange / open 的回显方言。
func TestNPCShopGMCommand(t *testing.T) {
	exchangeFixTables(t)
	_, _, frames, gm := newGmDebugFixture(t)
	info := gm("shop", "acct", "info", exchangeTestShop)
	for _, want := range []string{"8 品 1 页 type=1", "1｜页 0 格 1｜medal_x ×1｜币种 3｜价 0｜兑换 5001",
		"6｜页 0 格 6｜token_silver ×1｜碎银｜价 50｜兑换 0"} {
		if !strings.Contains(info, want) {
			t.Fatalf("info 缺 %q:\n%s", want, info)
		}
	}
	if got := gm("shop", "acct", "find", "medal_"); !strings.Contains(got, "共 5 条") || !strings.Contains(got, exchangeTestShop+"｜页 0 格 2｜medal_gold") {
		t.Fatalf("find = %q", got)
	}
	got := gm("shop", "acct", "exchange", "5003")
	if !strings.Contains(got, "消耗 mat_b,3 CapitalType1=100") || !strings.Contains(got, "绑定 1") ||
		!strings.Contains(got, "0||1|mat_b,3|1|0|1|933|111404,111523|111523|CapitalType1,100") {
		t.Fatalf("exchange = %q", got)
	}
	if got := gm("shop", "acct", "exchange", "999999"); !strings.Contains(got, "不在表里") {
		t.Fatalf("exchange 未知号 = %q", got)
	}
	if got := gm("shop", "acct", "open", exchangeTestShop); !strings.Contains(got, "已给 acct 开窗") {
		t.Fatalf("open = %q", got)
	}
	if len(*frames) != 9 { // 0x15 + 8 行
		t.Fatalf("open 发了 %d 帧，want 9", len(*frames))
	}
	if got := gm("shop", "acct", "open", "Shop_nope"); !strings.Contains(got, "开窗失败") {
		t.Fatalf("open 未知店 = %q", got)
	}
	if got := gm("shop", "acct", "info", "Shop_nope"); !strings.Contains(got, "无店铺节") {
		t.Fatalf("info 未知店 = %q", got)
	}
	if got := gm("shop", "acct"); !strings.Contains(got, "usage") {
		t.Fatalf("裸命令 = %q", got)
	}
	// nil 安全：店铺节缺省时 Listing 不 panic。
	var none *npcshop.Section
	if _, ok := none.Listing(0, 1); ok {
		t.Fatal("nil 节不该有货位")
	}
}

// TestShopExchangeBlocked 兑不了的节：材料货币都没写的白拿节、帮会建筑附加价节
// （Type=1 带 AddValue——本仓不算这个价）；写了材料或三币的照兑。
func TestShopExchangeBlocked(t *testing.T) {
	mat := []exchangedata.Cost{{Item: "mat_a", Count: 1}}
	coin := []exchangedata.PropCost{{Prop: "CapitalType1", Value: 5}}
	for _, c := range []struct {
		name  string
		entry exchangedata.Entry
		block bool
	}{
		{"全空", exchangedata.Entry{}, true},
		{"只挂条件", exchangedata.Entry{Conditions: []int32{204307}}, true},
		{"帮会建筑附加价", exchangedata.Entry{Type: 1, AddValue: "10000000", Items: mat}, true},
		{"写了材料", exchangedata.Entry{Items: mat, Conditions: []int32{933}}, false},
		{"写了货币", exchangedata.Entry{Props: coin}, false},
	} {
		if got := shopExchangeBlocked(&c.entry) != ""; got != c.block {
			t.Errorf("%s: 拒=%v, want %v", c.name, got, c.block)
		}
	}
}

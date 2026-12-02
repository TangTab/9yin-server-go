package fssoloworld

// treasureentry_test.go 火浣台服务入口：optiontalk 兑换行解析、NPC 菜单行与对话帧、
// 选择路由（开窗 / 兑换）、冷却、C2S 111 兑换窗、condrule.Known。合成数据树。

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// writeTreasureEntryTree 在宝物合成树上补入口相关的表。4484 页族照官服
// 样本（免费领取 19239 冷却 86400 / 2、6、15 火浣台三档 / 凭证档）；另加一页
// 用可求条件（9001＝男号）验证「能求的须满足」。
func writeTreasureEntryTree(t *testing.T) string {
	t.Helper()
	root := writeTreasureHostTree(t)
	files := map[string]string{
		"share/rule/optiontalk_npc.ini": "[operation_manage]\nDialogID=4484\n[npc_operation_manage1]\nDialogID=4913\n[fake_treasure_npc]\nDialogID=4484\n",
		"share/rule/optiontalk_dialog_pack.ini": strings.Join([]string{
			"[4484]", "MenuID=wx_menu_346", "NextPage=4488,4485,4486,4487,4490", "ConditionSet=24900,24899,24899,24899,24899", "TitleID=wx_title_346", "",
			"[4488]", "MenuID=wx_menu_347", "Option=giveitem|wx_menu_351|treasure_hht_1*1|19239|86400|||", "",
			"[4485]", "MenuID=wx_menu_348", "Option=giveitem|wx_menu_352|treasure_hht_2*1|201228|||gn_Procon_001*2|", "",
			"[4486]", "MenuID=wx_menu_349", "Option=giveitem|wx_menu_352|treasure_hht_3*1|201228|||gn_Procon_001*6|", "",
			"[4487]", "MenuID=wx_menu_350", "Option=giveitem|wx_menu_352|treasure_hht_4*1|201228|||gn_Procon_001*15/hecheng_treasure_10003*1|", "",
			"[4490]", "MenuID=wx_menu_360", "Option=task|title_x|1||||,giveitem|wx_menu_361|treasure_hht_1*1|9001|||gn_Procon_001*1|", "",
			// 运营补偿专员：手机绑定礼包页（与火浣台无关，不能混进来）。
			"[4913]", "MenuID=menu_om_bc_01", "NextPage=4914", "",
			"[4914]", "MenuID=menu_om_bc_02", "Option=giveitem|menu_om_bc_02|box_phone_bind_02*1|102436|36000|||", "",
		}, "\n"),
		"share/item/item_exchange.ini": "[gn_Procon_001]\nclear_atb_003=2\nghost_dst=2\n[cap_src]\ncap_dst=1000000\n",
		// 201228 / 19323 是官服同款的 Type 19 函数门（求不了）；200205 全树无定义。
		"share/rule/condition.ini": strings.Join([]string{
			"[19239]", "Type=1", "Name=SuperVipStatus", "TargetType=0", "Para1=!=", "min=0", "",
			"[201228]", "Type=19", "Name=Func", "TargetType=0", "Para1=27", "Para2=2899", "",
			"[19323]", "Type=19", "Name=Func", "TargetType=0", "Para1=27", "Para2=1021", "",
			"[9001]", "Type=1", "Name=Sex", "Para1=<>", "min=1", "max=1", "",
		}, "\n"),
		"share/rule/condition_formula.ini": "[0]\nComment=none\n\n[24900]\nFormula=19239&19323\n\n[24899]\nFormula=200205&19323\n",
		// 物品目录单独一个目录：宿主树的 share/item/equipment.ini 里也有 [gn_Procon_001]
		// （ItemType=0、文件级页标 2），同目录装载时它先命中会盖掉这里的定义。
		"share/item-entry/tool_item.ini": "[gn_Procon_001]\nItemType=1\nMaxAmount=999\nViewID=1\n\n" +
			"[clear_atb_003]\nItemType=1\nMaxAmount=99\nViewID=1\n\n" +
			"[treasure_hht_1]\nItemType=2102\nViewID=1\n\n[treasure_hht_2]\nItemType=2102\nViewID=1\n\n" +
			"[treasure_hht_3]\nItemType=2102\nViewID=1\n\n[treasure_hht_4]\nItemType=2102\nViewID=1\n\n" +
			"[hecheng_treasure_10003]\nItemType=1\nMaxAmount=99\nViewID=1\n\n" +
			"[cap_src]\nItemType=1\nMaxAmount=999\nViewID=1\n\n[cap_dst]\nItemType=1\nMaxAmount=999\nViewID=1\n",
	}
	for rel, content := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("NINEYIN_ITEM_DIR", filepath.Join(root, "share", "item-entry"))
	resetItemCatalog()
	return root
}

func treasureEntryFixture(t *testing.T) (*Server, *Player) {
	t.Helper()
	root := writeTreasureEntryTree(t)
	t.Setenv("NINEYIN_DATA_ROOT", root)
	resetEquipCatalog()
	resetTreasureTables()
	resetTreasureEntryTables()
	t.Cleanup(func() { resetEquipCatalog(); resetTreasureTables(); resetTreasureEntryTables() })
	s := newNpcTestServer(t)
	pl := s.players.AddPlayer(9, 0, "")
	pl.State, pl.haveRoleState = PlOnline, true
	pl.posSaveAt = time.Now().Add(time.Hour)
	pl.npcMu.Lock()
	pl.npcScene = "treasure-entry"
	pl.npcMu.Unlock()
	return s, pl
}

const (
	treasureEntryScene  = "treasure-entry"
	treasureEntryObject = 0x03000101
)

// addTreasureEntryNPC 登记一个运行时摆放（运营管理专员）。
func addTreasureEntryNPC(s *Server, configID string) {
	s.dynamic.add(&dynamicObject{scene: treasureEntryScene, spawn: npcfeed.Spawn{
		ObjectID: treasureEntryObject, OwnerID: treasureEntryObject, ConfigID: configID,
		Script: "commonnpc", Template: map[string]string{},
	}})
}

func bagCountOf(pl *Player, configID string) int32 {
	return treasureCountOf(&pl.roleState, configID)
}

// customMessageID 0x1E 帧的消息号（首值）；不是数值路由帧给 -1。
func customMessageID(f []byte) int32 {
	if vals := customInts(f); len(vals) > 0 {
		return vals[0]
	}
	return -1
}

// treasureRowOf 背包里某件的行（没有 nil）。
func treasureRowOf(pl *Player, configID string) *rolestate.BagItem {
	for i := range pl.roleState.BagItems {
		if pl.roleState.BagItems[i].ConfigID == configID {
			return &pl.roleState.BagItems[i]
		}
	}
	return nil
}

func TestTreasureEntryParseGiveItem(t *testing.T) {
	row, ok := parseTreasureGiveItem("giveitem|wx_menu_351|treasure_hht_1*1|19239|86400|||", "wx_menu_347", "24900")
	if !ok {
		t.Fatal("免费领取行应可解析")
	}
	if row.Key != "wx_menu_347" || row.TextID != "wx_menu_351" || row.Condition != "19239/24900" || row.Cooldown != 86400 {
		t.Fatalf("行字段错位（入口闸门应并进条件）: %+v", row)
	}
	if len(row.Give.order) != 1 || row.Give.order[0] != "treasure_hht_1" || row.Give.count["treasure_hht_1"] != 1 || len(row.Cost.order) != 0 {
		t.Fatalf("给物 / 消耗异常: %+v", row)
	}
	row, ok = parseTreasureGiveItem("giveitem|wx_menu_352|treasure_hht_4*1|201228|||gn_Procon_001*1/hecheng_treasure_10003*1|||||", "wx_menu_350", "24899")
	if !ok {
		t.Fatal("凭证兑换行应可解析")
	}
	if row.Cooldown != 0 || row.Condition != "201228/24899" || strings.Join(row.Cost.order, ",") != "gn_Procon_001,hecheng_treasure_10003" ||
		row.Cost.count["gn_Procon_001"] != 1 || row.Cost.count["hecheng_treasure_10003"] != 1 {
		t.Fatalf("消耗清单异常: %+v", row)
	}
	// 没有行自身条件时入口闸门独自成条件；占位 0 不并。
	if row, ok := parseTreasureGiveItem("giveitem|t|a*1|||||b*1|", "k", " 7 "); !ok || row.Condition != "7" {
		t.Fatalf("入口闸门独自成条件异常: %+v %v", row, ok)
	}
	if row, ok := parseTreasureGiveItem("giveitem|t|a*1|0|||||b*1|", "k", "0"); !ok || row.Condition != "0" {
		t.Fatalf("占位条件异常: %+v %v", row, ok)
	}
	if _, ok := parseTreasureGiveItem("task|title_10002|10002|659/746||||", "x", ""); ok {
		t.Fatal("非 giveitem 行不应算兑换行")
	}
	// 件数缺省 1；重复件累加。
	g := parseTreasureGive("a/b*3/a*2")
	if strings.Join(g.order, ",") != "a,b" || g.count["a"] != 3 || g.count["b"] != 3 {
		t.Fatalf("清单解析异常: %+v", g)
	}
}

func TestTreasureEntryTablesLoad(t *testing.T) {
	s, _ := treasureEntryFixture(t)
	tables := s.treasureEntryTables()
	if tables == nil {
		t.Fatal("入口表应可装载")
	}
	// 行序＝根页 NextPage 序：4488 / 4485 / 4486 / 4487 / 4490（同页里的 task 行不算）。
	want := []string{"wx_menu_347", "wx_menu_348", "wx_menu_349", "wx_menu_350", "wx_menu_360"}
	if len(tables.rows) != len(want) {
		t.Fatalf("兑换行数 = %d, want %d: %+v", len(tables.rows), len(want), tables.rows)
	}
	for i, key := range want {
		if tables.rows[i].Key != key {
			t.Fatalf("行 %d 键 = %s, want %s", i, tables.rows[i].Key, key)
		}
		if text := tables.texts[npcMarkTreasureGiveBase+uint16(i)]; text != key {
			t.Fatalf("mark %#x 文案键 = %q, want %q", npcMarkTreasureGiveBase+uint16(i), text, key)
		}
	}
	if rate := tables.rates["gn_procon_001"]["clear_atb_003"]; rate != 2 {
		t.Fatalf("兑换比率 = %d, want 2", rate)
	}
	// 模板按 DialogID 认：同指 4484 的两个在列，4913 的不在。
	if !tables.npcs["operation_manage"] || !tables.npcs["fake_treasure_npc"] || tables.npcs["npc_operation_manage1"] || len(tables.npcs) != 2 {
		t.Fatalf("模板集合异常: %v", tables.npcs)
	}
	// 入口闸门（根页 ConditionSet）与行自身条件并入。
	if tables.rows[0].Condition != "19239/24900" || tables.rows[1].Condition != "201228/24899" || tables.rows[4].Condition != "9001/24899" {
		t.Fatalf("条件合并异常: %q %q %q", tables.rows[0].Condition, tables.rows[1].Condition, tables.rows[4].Condition)
	}
	// 条件求值器：Type 1 可求，Type 19 活动函数门与含它的公式求不了。
	s.equipCatalogOf()
	if condEvalCached == nil {
		t.Fatal("条件求值器应可用")
	}
	if !condEvalCached.Known("19239") || condEvalCached.Known("201228") || !condEvalCached.Known("") {
		t.Fatal("condrule.Known 口径异常")
	}
	if condEvalCached.Known("24900") || condEvalCached.Known("24899") || condEvalCached.Known("200205") {
		t.Fatal("含求不了子条件的公式 / 全树无定义的条件不应可求")
	}
}

// TestTreasureEntryRealRoot 真实树装载（部署根 / 客户端 resources）：DialogID＝4484 的
// 模板只有 operation_manage（运营管理专员），npc_operation_manage1（运营补偿专员，4913）
// 不在列；五条兑换行（免费青铜 / 2、6、15 火浣台三档 / 1 火浣台＋凭证的翡翠档）。
// NINEYIN_TREASURE_ENTRY_ROOT 未设时跳过。
func TestTreasureEntryRealRoot(t *testing.T) {
	root := os.Getenv("NINEYIN_TREASURE_ENTRY_ROOT")
	if root == "" {
		t.Skip("NINEYIN_TREASURE_ENTRY_ROOT 未设")
	}
	tables := loadTreasureEntryTables(root)
	want := []string{"wx_menu_347", "wx_menu_348", "wx_menu_349", "wx_menu_350", "wx_menu_353"}
	if len(tables.rows) != len(want) {
		t.Fatalf("真实树兑换行 %d 条, want %d: %+v", len(tables.rows), len(want), tables.rows)
	}
	for i, key := range want {
		if tables.rows[i].Key != key {
			t.Fatalf("真实树行 %d 键 = %s, want %s（全部：%+v）", i, tables.rows[i].Key, key, tables.rows)
		}
	}
	// 部署根与客户端树的 optiontalk_npc.ini 都只有运营管理专员指 4484；运营补偿专员
	//（4913）不能在列。
	if !tables.npcs["operation_manage"] || tables.npcs["npc_operation_manage1"] {
		t.Fatalf("真实树模板集合异常: %v", tables.npcs)
	}
	if r := tables.rows[1]; r.Give.count["treasure_hht_2"] != 1 || r.Cost.count["gn_Procon_001"] != 2 {
		t.Fatalf("白银档异常: %+v", r)
	}
	if r := tables.rows[4]; r.Give.count["treasure_hht_4"] != 1 || r.Cost.count["gn_Procon_001"] != 1 || r.Cost.count["hecheng_treasure_10003"] != 1 {
		t.Fatalf("凭证档异常: %+v", r)
	}
	if tables.rows[0].Cooldown != 86400 || !strings.Contains(tables.rows[0].Condition, "19239") || !strings.Contains(tables.rows[0].Condition, "24900") {
		t.Fatalf("免费档异常: %+v", tables.rows[0])
	}
	if rate := tables.rates["gn_procon_001"]["clear_atb_003"]; rate != 2 {
		t.Fatalf("真实树兑换比率 = %d, want 2", rate)
	}
}

func TestTreasureMenuRowsAndFrames(t *testing.T) {
	s, pl := treasureEntryFixture(t)
	if services := s.treasureMenuServices(pl, "FuncNpc00058"); services != nil {
		t.Fatalf("无关 NPC 不应有火浣台行: %+v", services)
	}
	if services := s.treasureMenuServices(pl, "npc_operation_manage1"); services != nil {
		t.Fatalf("运营补偿专员（4913）不应挂火浣台行: %+v", services)
	}
	// 同指 4484 的别的模板也挂（按数据认，不写死名字）；模板名不分大小写。
	if services := s.treasureMenuServices(pl, " FAKE_TREASURE_NPC "); len(services) != 6 {
		t.Fatalf("同指 4484 的模板菜单行数 = %d, want 6", len(services))
	}
	services := s.treasureMenuServices(pl, "operation_manage")
	// 三个开窗行 + 可见的兑换行：4488（至尊名俊，19239 不满足）与 4490（限男号，测试号
	// Sex=0 不满足）不发；201228 / 24899 含 Type 19 活动函数门，求不了不拦。
	if len(services) != 6 {
		t.Fatalf("菜单行数 = %d, want 6: %+v", len(services), services)
	}
	for i, want := range []int32{tersureFuncUpgrade, tersureFuncReset, tersureFuncRefresh,
		treasureExchangeFuncBase + 1, treasureExchangeFuncBase + 2, treasureExchangeFuncBase + 3} {
		if got, _ := treasureMenuFuncID(services[i].mark); got != want {
			t.Fatalf("行 %d funcID = %d, want %d", i, got, want)
		}
	}
	if npcTalkFuncID(npcMarkTreasureUpgrade) != tersureFuncUpgrade || npcTalkFuncID(npcMarkTreasureGiveBase+1) != treasureExchangeFuncBase+1 {
		t.Fatal("npcTalkFuncID 未接入火浣台 mark 族")
	}
	if npcTalkTextID(npcMarkTreasureRefresh) != "ui_treasure_reset_open" || npcTalkTextID(npcMarkTreasureGiveBase+1) != "wx_menu_348" {
		t.Fatal("npcTalkTextID 未接入火浣台 mark 族")
	}
	if npcTalkFuncID(npcMarkShop) != 805000000 || npcTalkTextID(npcMarkShop) != "ui_shop" {
		t.Fatal("既有 mark 族映射漂移")
	}
	// 对话帧：m4 / m5 / m6×行 / m6 离开 / m7；文案键与 funcID 逐行对上。
	frames, err := npcCinematicTalkMenu(treasureEntryObject, treasureEntryObject, "operation_manage", services, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 4+len(services) {
		t.Fatalf("帧数 = %d, want %d", len(frames), 4+len(services))
	}
	for i, svc := range services {
		f := frames[2+i]
		funcID, _ := treasureMenuFuncID(svc.mark)
		text, _ := treasureMenuTextID(svc.mark)
		if vals, ok := findCustom([][]byte{f}, 6); !ok || len(vals) != 2 || vals[1] != funcID {
			t.Fatalf("m6 行 %d funcID 异常: %v", i, vals)
		}
		if !bytes.Contains(f, []byte(text)) {
			t.Fatalf("m6 行 %d 缺文案键 %s: %x", i, text, f)
		}
	}
	// 男号多看得见 9001 行。
	pl.roleState.Sex = 1
	if services := s.treasureMenuServices(pl, "operation_manage"); len(services) != 7 {
		t.Fatalf("男号菜单行数 = %d, want 7", len(services))
	}
}

func TestTreasureMenuSelectWindow(t *testing.T) {
	s, pl := treasureEntryFixture(t)
	addTreasureEntryNPC(s, "operation_manage")
	if !s.handleNPCObjectRequest(pl, parseReq(t, treasureEntryObject, treasureEntryObject, 0)) {
		t.Fatal("首段应消费")
	}
	npcMenuMu.Lock()
	menu := npcMenuState[pl.Conn1]
	npcMenuMu.Unlock()
	if menu == nil || len(menu.services) != 6 {
		t.Fatalf("活动菜单异常: %+v", menu)
	}
	for _, funcID := range []int32{tersureFuncUpgrade, tersureFuncReset, tersureFuncRefresh} {
		npcMenuMu.Lock()
		npcMenuState[pl.Conn1] = menu
		npcMenuMu.Unlock()
		var frames [][]byte
		frames = captureTreasureFrames(t, pl, func() {
			if !s.handleNPCObjectRequest(pl, parseReq(t, treasureEntryObject, treasureEntryObject, funcID)) {
				t.Fatal("选择应消费")
			}
		})
		if vals, ok := findCustom(frames, customShowTersure); !ok || len(vals) != 2 || vals[1] != funcID {
			t.Fatalf("开窗应答异常: %v %v", vals, ok)
		}
		closed := 0
		for _, f := range frames {
			if customMessageID(f) == 8 {
				closed++
			}
		}
		if closed != 2 {
			t.Fatalf("关对话 m8 应两条，得 %d", closed)
		}
		npcMenuMu.Lock()
		_, still := npcMenuState[pl.Conn1]
		npcMenuMu.Unlock()
		if still {
			t.Fatal("开窗后菜单簿记应清")
		}
	}
}

func TestTreasureMenuSelectExchange(t *testing.T) {
	s, pl := treasureEntryFixture(t)
	addTreasureEntryNPC(s, "operation_manage")
	for i := 0; i < 8; i++ {
		if _, _, err := s.grantBagItem(pl, "gn_Procon_001", 1, 1); err != nil {
			t.Fatal(err)
		}
	}
	selectRow := func(funcID int32) [][]byte {
		t.Helper()
		npcMenuMu.Lock()
		npcMenuState[pl.Conn1] = &npcActiveMenu{objectID: treasureEntryObject, ownerID: treasureEntryObject,
			services: s.treasureMenuServices(pl, "operation_manage")}
		npcMenuMu.Unlock()
		var frames [][]byte
		frames = captureTreasureFrames(t, pl, func() {
			if !s.handleNPCObjectRequest(pl, parseReq(t, treasureEntryObject, treasureEntryObject, funcID)) {
				t.Fatal("选择应消费")
			}
		})
		return frames
	}
	// 2 火浣台 → 未辨识的白银墨玉璜（箱：入包不掷词条，开出来才掷）。
	frames := selectRow(treasureExchangeFuncBase + 1)
	if bagCountOf(pl, "gn_Procon_001") != 6 || bagCountOf(pl, "treasure_hht_2") != 1 {
		t.Fatalf("白银档兑换后: 火浣台 %d 白银 %d", bagCountOf(pl, "gn_Procon_001"), bagCountOf(pl, "treasure_hht_2"))
	}
	if box := treasureRowOf(pl, "treasure_hht_2"); box == nil || box.Treasure != nil {
		t.Fatalf("未辨识的宝物是箱，不应掷词条: %+v", box)
	}
	if frameIndexOf(frames, 0x18) < 0 {
		t.Fatal("给物入包行帧缺失")
	}
	// 6 火浣台 → 黄金。
	selectRow(treasureExchangeFuncBase + 2)
	if bagCountOf(pl, "gn_Procon_001") != 0 || bagCountOf(pl, "treasure_hht_3") != 1 {
		t.Fatalf("黄金档兑换后: 火浣台 %d 黄金 %d", bagCountOf(pl, "gn_Procon_001"), bagCountOf(pl, "treasure_hht_3"))
	}
	// 15 火浣台 + 凭证的翡翠档不足：1843 提示、背包不动。
	frames = selectRow(treasureExchangeFuncBase + 3)
	if bagCountOf(pl, "treasure_hht_4") != 0 {
		t.Fatal("消耗不足不应给翡翠")
	}
	if idx := frameIndexOfCustom(frames, 1); idx < 0 || !bytes.Contains(frames[idx], []byte("1843")) {
		t.Fatalf("消耗不足应提示 1843: %x", frames)
	}
}

func frameIndexOfCustom(frames [][]byte, messageID int32) int {
	for i, f := range frames {
		if customMessageID(f) == messageID {
			return i
		}
	}
	return -1
}

func TestTreasureExchangeCooldown(t *testing.T) {
	s, pl := treasureEntryFixture(t)
	row := treasureExchangeRow{Key: "wx_menu_347", Cooldown: 86400, Give: parseTreasureGive("treasure_hht_1*1")}
	s.treasureExchange(pl, row)
	if bagCountOf(pl, "treasure_hht_1") != 1 || pl.roleState.TreasureClaims["wx_menu_347"] <= time.Now().Unix() {
		t.Fatalf("首次领取应给物并记冷却: %d %v", bagCountOf(pl, "treasure_hht_1"), pl.roleState.TreasureClaims)
	}
	if s.treasureRowAllowed(pl, row) {
		t.Fatal("冷却中不可用")
	}
	s.treasureExchange(pl, row)
	if bagCountOf(pl, "treasure_hht_1") != 1 {
		t.Fatal("冷却中不应再给")
	}
	// 冷却随存档走（重登不能绕过）。
	raw, err := rolestate.MarshalRoleState(pl.roleState)
	if err != nil {
		t.Fatal(err)
	}
	back, err := rolestate.UnmarshalRoleState(raw)
	if err != nil {
		t.Fatal(err)
	}
	if back.TreasureClaims["wx_menu_347"] != pl.roleState.TreasureClaims["wx_menu_347"] {
		t.Fatalf("冷却时刻存档往返不一致: %v vs %v", back.TreasureClaims, pl.roleState.TreasureClaims)
	}
	pl.roleState.TreasureClaims["wx_menu_347"] = time.Now().Unix() - 1
	if !s.treasureRowAllowed(pl, row) {
		t.Fatal("冷却到期应可用")
	}
	// 能求的条件须满足：限男号的行。
	sexRow := treasureExchangeRow{Key: "wx_menu_360", Condition: "9001", Give: parseTreasureGive("treasure_hht_1*1")}
	pl.roleState.Sex = 2
	if s.treasureRowAllowed(pl, sexRow) {
		t.Fatal("女号不应可用限男号的行")
	}
	pl.roleState.Sex = 1
	if !s.treasureRowAllowed(pl, sexRow) {
		t.Fatal("男号应可用限男号的行")
	}
	// 背包满：给物页放不下 → 127063 提示、不扣消耗（填充到 89 行，再把火浣台塞进
	// 最后一格 → 90 行整页满）。
	for len(pl.roleState.BagItems) < 89 {
		if _, _, err := s.grantBagItem(pl, "filler_item", 1, 1); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := s.grantBagItem(pl, "gn_Procon_001", 5, 1); err != nil {
		t.Fatal(err)
	}
	if pl.roleState.FreeBagSlots(1) != 0 {
		t.Fatalf("预期能量页满，空格 %d", pl.roleState.FreeBagSlots(1))
	}
	costRow := treasureExchangeRow{Key: "wx_menu_348", Give: parseTreasureGive("treasure_hht_2*1"), Cost: parseTreasureGive("gn_Procon_001*1")}
	var frames [][]byte
	frames = captureTreasureFrames(t, pl, func() { s.treasureExchange(pl, costRow) })
	if idx := frameIndexOfCustom(frames, 1); idx < 0 || !bytes.Contains(frames[idx], []byte("127063")) {
		t.Fatalf("背包满应提示 127063: %x", frames)
	}
	if bagCountOf(pl, "gn_Procon_001") != 5 || bagCountOf(pl, "treasure_hht_2") != 0 {
		t.Fatalf("背包满不应扣消耗 / 给物: 火浣台 %d 白银 %d", bagCountOf(pl, "gn_Procon_001"), bagCountOf(pl, "treasure_hht_2"))
	}
}

func TestHandleItemExchange(t *testing.T) {
	s, pl := treasureEntryFixture(t)
	if _, _, err := s.grantBagItem(pl, "gn_Procon_001", 5, 1); err != nil {
		t.Fatal(err)
	}
	s.handleItemExchange(pl, exchangeMsg("gn_Procon_001", 3, "clear_atb_003"))
	if bagCountOf(pl, "gn_Procon_001") != 2 || bagCountOf(pl, "clear_atb_003") != 6 {
		t.Fatalf("兑换后: 火浣台 %d 浣金鼎 %d", bagCountOf(pl, "gn_Procon_001"), bagCountOf(pl, "clear_atb_003"))
	}
	// 无比例的配方：提示不可兑换，背包不动。
	var frames [][]byte
	frames = captureTreasureFrames(t, pl, func() { s.handleItemExchange(pl, exchangeMsg("clear_atb_003", 1, "gn_Procon_001")) })
	if idx := frameIndexOfCustom(frames, 1); idx < 0 || !bytes.Contains(frames[idx], []byte("huohuan_exchange_cannot")) {
		t.Fatalf("无比例应提示不可兑换: %x", frames)
	}
	// 源件不足：1843，不动背包。
	frames = captureTreasureFrames(t, pl, func() { s.handleItemExchange(pl, exchangeMsg("gn_Procon_001", 9, "clear_atb_003")) })
	if idx := frameIndexOfCustom(frames, 1); idx < 0 || !bytes.Contains(frames[idx], []byte("1843")) {
		t.Fatalf("源件不足应提示 1843: %x", frames)
	}
	if bagCountOf(pl, "gn_Procon_001") != 2 || bagCountOf(pl, "clear_atb_003") != 6 {
		t.Fatal("源件不足不应动背包")
	}
	// 比例表有、物品目录没有的目标件：同样是不可兑换（不是背包空间的事）。
	frames = captureTreasureFrames(t, pl, func() { s.handleItemExchange(pl, exchangeMsg("gn_Procon_001", 1, "ghost_dst")) })
	if idx := frameIndexOfCustom(frames, 1); idx < 0 || !bytes.Contains(frames[idx], []byte("huohuan_exchange_cannot")) || bagCountOf(pl, "gn_Procon_001") != 2 {
		t.Fatalf("目标件不在目录应提示不可兑换且不动背包: %x", frames)
	}
}

// TestTreasureEntryGiveSpan 兑换行 mark 段宽（64）：超出的行装载得到，但拿不到可选中的
// funcID——菜单行那边据此截断，不发选不中的行。
func TestTreasureEntryGiveSpan(t *testing.T) {
	root := t.TempDir()
	var pack strings.Builder
	pack.WriteString("[4484]\nMenuID=wx_menu_346\nNextPage=")
	for i := 0; i < 70; i++ {
		if i > 0 {
			pack.WriteString(",")
		}
		fmt.Fprintf(&pack, "%d", 5000+i)
	}
	pack.WriteString("\n")
	for i := 0; i < 70; i++ {
		fmt.Fprintf(&pack, "[%d]\nMenuID=menu_%d\nOption=giveitem|menu_%d|treasure_hht_1*1|||||\n\n", 5000+i, i, i)
	}
	for rel, body := range map[string]string{
		"share/rule/optiontalk_npc.ini":         "[operation_manage]\nDialogID=4484\n",
		"share/rule/optiontalk_dialog_pack.ini": pack.String(),
	} {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	tables := loadTreasureEntryTables(root)
	if len(tables.rows) != 70 || tables.rows[69].Key != "menu_69" {
		t.Fatalf("70 条兑换行应全部装载: %d", len(tables.rows))
	}
	if id, ok := treasureMenuFuncID(npcMarkTreasureGiveBase + npcMarkTreasureGiveSpan - 1); !ok || id != treasureExchangeFuncBase+int32(npcMarkTreasureGiveSpan-1) {
		t.Fatalf("段内末行 funcID 异常: %d %v", id, ok)
	}
	if _, ok := treasureMenuFuncID(npcMarkTreasureGiveBase + npcMarkTreasureGiveSpan); ok {
		t.Fatal("段外 mark 不应有 funcID")
	}
}

// exchangeMsg C2S 111 [111, src, src_num, dest]。
func exchangeMsg(src string, num int32, dst string) entergen.CustomInbound {
	return entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: clientCustomItemExchange}, {Type: 6, Text: src}, {Type: 2, Int32: num}, {Type: 6, Text: dst},
	}}
}

// TestTreasureExchangeAtomicity 兑换的整单原子性：多件给物共用空位预检、堆叠口径与
// 落包同源、给物有目录缺口整单拒绝、111 单次件数上限——任何一环不成立都不动消耗。
func TestTreasureExchangeAtomicity(t *testing.T) {
	s, pl := treasureEntryFixture(t)
	cost := parseTreasureGive("gn_Procon_001*1")
	// 页 1 填到 89 行（其中一行是 5/999 的火浣台）：只剩 1 个空位。
	if _, _, err := s.grantBagItem(pl, "gn_Procon_001", 5, 1); err != nil {
		t.Fatal(err)
	}
	for len(pl.roleState.BagItems) < 89 {
		if _, _, err := s.grantBagItem(pl, "filler_item", 1, 1); err != nil {
			t.Fatal(err)
		}
	}
	if free := pl.roleState.FreeBagSlots(1); free != 1 {
		t.Fatalf("预检前空位 = %d, want 1", free)
	}
	// 两件不可堆叠的给物只要 1 个空位放不下：127063、一件不发、消耗不扣（逐件预检会在
	// 第一件发出后才在第二件上失败——整单预检就是为了不发那半单）。
	var frames [][]byte
	frames = captureTreasureFrames(t, pl, func() {
		s.treasureExchange(pl, treasureExchangeRow{Key: "two", Give: parseTreasureGive("treasure_hht_2*1/treasure_hht_3*1"), Cost: cost})
	})
	if idx := frameIndexOfCustom(frames, 1); idx < 0 || !bytes.Contains(frames[idx], []byte("127063")) {
		t.Fatalf("两件给物一个空位应提示 127063: %x", frames)
	}
	if bagCountOf(pl, "treasure_hht_2") != 0 || bagCountOf(pl, "treasure_hht_3") != 0 || bagCountOf(pl, "gn_Procon_001") != 5 {
		t.Fatal("整单放不下时不应发件也不应扣消耗")
	}
	// 给物是可堆叠件且现有行有余量：页只剩 1 个空位也放得下，叠进现有行不开新行。
	s.treasureExchange(pl, treasureExchangeRow{Key: "stack", Give: parseTreasureGive("gn_Procon_001*3"), Cost: treasureGive{}})
	if bagCountOf(pl, "gn_Procon_001") != 8 || len(pl.roleState.BagItems) != 89 {
		t.Fatalf("堆叠给物应并入现有行: 火浣台 %d 行数 %d", bagCountOf(pl, "gn_Procon_001"), len(pl.roleState.BagItems))
	}
	// 页满（90 行）后，不可堆叠的给物放不下；堆叠给物仍可以。
	for len(pl.roleState.BagItems) < 90 {
		if _, _, err := s.grantBagItem(pl, "filler_item", 1, 1); err != nil {
			t.Fatal(err)
		}
	}
	frames = captureTreasureFrames(t, pl, func() {
		s.treasureExchange(pl, treasureExchangeRow{Key: "full", Give: parseTreasureGive("treasure_hht_2*1"), Cost: cost})
	})
	if idx := frameIndexOfCustom(frames, 1); idx < 0 || !bytes.Contains(frames[idx], []byte("127063")) || bagCountOf(pl, "gn_Procon_001") != 8 {
		t.Fatalf("页满应提示 127063 且不扣消耗: 火浣台 %d", bagCountOf(pl, "gn_Procon_001"))
	}
	s.treasureExchange(pl, treasureExchangeRow{Key: "stack-full", Give: parseTreasureGive("gn_Procon_001*2"), Cost: treasureGive{}})
	if bagCountOf(pl, "gn_Procon_001") != 10 || len(pl.roleState.BagItems) != 90 {
		t.Fatalf("页满时堆叠给物仍应并入现有行: 火浣台 %d 行数 %d", bagCountOf(pl, "gn_Procon_001"), len(pl.roleState.BagItems))
	}
	// 给物有目录缺口：整单拒绝（不能付了消耗少拿东西），消耗不动。
	s.treasureExchange(pl, treasureExchangeRow{Key: "gap", Give: parseTreasureGive("no_such_item*1/treasure_hht_2*1"), Cost: cost})
	if bagCountOf(pl, "gn_Procon_001") != 10 || bagCountOf(pl, "treasure_hht_2") != 0 {
		t.Fatal("给物有目录缺口应整单拒绝")
	}
	// 消耗不足：1843，不动背包。
	frames = captureTreasureFrames(t, pl, func() {
		s.treasureExchange(pl, treasureExchangeRow{Key: "short", Give: parseTreasureGive("gn_Procon_001*1"), Cost: parseTreasureGive("gn_Procon_001*11")})
	})
	if idx := frameIndexOfCustom(frames, 1); idx < 0 || !bytes.Contains(frames[idx], []byte("1843")) || bagCountOf(pl, "gn_Procon_001") != 10 {
		t.Fatalf("消耗不足应提示 1843 且不动背包: 火浣台 %d", bagCountOf(pl, "gn_Procon_001"))
	}
	// 111：比例被手改成大数时超过单次件数上限，整单不发不扣。
	if _, _, err := s.grantBagItem(pl, "cap_src", 2, 4); err != nil {
		t.Fatal(err)
	}
	s.handleItemExchange(pl, exchangeMsg("cap_src", 2, "cap_dst"))
	if bagCountOf(pl, "cap_src") != 2 || bagCountOf(pl, "cap_dst") != 0 {
		t.Fatalf("超过单次上限不应兑换: src %d dst %d", bagCountOf(pl, "cap_src"), bagCountOf(pl, "cap_dst"))
	}
}

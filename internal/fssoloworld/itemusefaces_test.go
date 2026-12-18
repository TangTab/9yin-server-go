package fssoloworld

// itemusefaces_test.go msg31 使用链的三个新效果面：风物志卡牌道具（使用＝获得对应风物志）、
// 名俊卡 / VIP 道具（使用＝江湖名俊续期）、显式 buff 列的消耗品（使用＝挂 buff）。
// 夹具＝坐骑世界树（技能三层 / buff 族产物 / 假定时器）＋物品微型产物（NINEYIN_ITEM_XML）；
// 风物志那组换卡牌合成树（card.ini + 卡牌道具节）。类树两组都走：useFaceDataShape＝类树
// 缺席、整套按数据形态判定，useFaceLogicTree＝按类分派。注意夹具默认带着 testdata 的类树
// （处理表也按它建），不装不卸既不是数据形态、也没有新族的预检——别拿它当「数据形态」。

import (
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/condrule"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/itemdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// ---- 夹具 ----

// useFaceBuffRows 加进坐骑世界树 buff 族产物的三个测试 buff（真实树的形态：菜肴
// buf_test_food＝对象行自带 1 小时；酒 buf_test_wine＝45 秒；伴随 buff buf_test_limit
// 没有生命期）＋周期型 buf_test_tick（作用类型 3、每秒触发、5 秒）。
const (
	useFaceBuffFood  = "buf_test_food"
	useFaceBuffWine  = "buf_test_wine"
	useFaceBuffLimit = "buf_test_limit"
	useFaceBuffTick  = "buf_test_tick"
	useFaceFoodMS    = 3600000
	useFaceWineMS    = 45000
)

var useFaceBuffTables = map[string]string{
	"ini/Skill/Buff_New/Buffer.xml": "" +
		"\t<Property ID=\"buf_test_food\" StaticData=\"95001\" LifeTime=\"3600000\"/>\n" +
		"\t<Property ID=\"buf_test_wine\" StaticData=\"95003\" LifeTime=\"45000\"/>\n" +
		"\t<Property ID=\"buf_test_limit\" StaticData=\"95002\"/>\n" +
		"\t<Property ID=\"buf_test_tick\" StaticData=\"95004\" LifeTime=\"5000\" EffectTimer=\"1000\"/>\n",
	"ini/Skill/buff_static.xml": "" +
		"\t<Property ID=\"95001\" Category=\"1\"/>\n" +
		"\t<Property ID=\"95002\" Category=\"1\"/>\n" +
		"\t<Property ID=\"95003\" Category=\"1\"/>\n" +
		"\t<Property ID=\"95004\" Category=\"1\" EffectType=\"3\"/>\n",
}

// useFaceItems 物品微型产物：名俊卡三档 / 金券 / VIP 道具（无功能包）/ 带显式 buff 列的
// 消耗品（瞬时 / 读条 / 酒＋伴随 buff）/ 几种该拒的。功能包 101＝瞬时、2＝瞬时、
// 1269＝读条 3 秒、1182＝读条 10 秒。
const useFaceItems = `<Object>
	<Property ID="card_item_001" script="PointItem" ItemType="16" ViewID="1" Name="名俊卡（30天）" FuncPack="101" CardType="0" MaxAmount="1"/>
	<Property ID="card_item_005" script="PointItem" ItemType="16" ViewID="1" Name="江湖名俊卡（30天）" FuncPack="101" CardType="2" CardValue="30" MaxAmount="1"/>
	<Property ID="card_item_x" script="PointItem" ItemType="16" ViewID="1" Name="名俊卡（7天）" FuncPack="101" CardType="0" MaxAmount="1"/>
	<Property ID="VIP_CARD_DIBAO" script="PointItem" ItemType="16" ViewID="1" Name="江湖名俊卡（7天）" FuncPack="101" CardType="3" CardValue="7" UseCondition="18800" MaxAmount="1"/>
	<Property ID="gold_item_001" script="PointItem" ItemType="16" ViewID="1" Name="金券（5金）" FuncPack="101" CardType="1" MaxAmount="1"/>
	<Property ID="sd_021" script="VipItem" ItemType="15" ViewID="4" Name="7天江湖明俊" VipAddDays="7" MaxAmount="1"/>
	<Property ID="buff_instant" script="ToolItem" ItemType="213" ViewID="1" Name="刺探奖励" FuncPack="2" BufferID="buf_test_wine" MaxAmount="20"/>
	<Property ID="buff_food" script="CaiYaoItem" ItemType="2101" ViewID="1" Name="血豆腐" FuncPack="1269" UseSkillPack="4465" AddBufferList="buf_test_food" MaxAmount="200"/>
	<Property ID="buff_wine" script="Wine" ItemType="77" ViewID="3" Name="富水春" FuncPack="1182" Bufferid="buf_test_wine,buf_test_limit" MaxAmount="30"/>
	<Property ID="buff_unknown" script="ToolItem" ItemType="1" ViewID="1" Name="列了不存在的 buff" FuncPack="2" AddBufferList="no_such_buff"/>
	<Property ID="buff_eternal" script="ToolItem" ItemType="1" ViewID="1" Name="只列了没生命期的 buff" FuncPack="2" AddBufferList="buf_test_limit"/>
	<Property ID="buff_poison" script="Poison" ItemType="1" ViewID="1" Name="毒药" FuncPack="2" Buffid="buf_test_wine"/>
	<Property ID="buff_tick" script="ToolItem" ItemType="1" ViewID="1" Name="周期药" FuncPack="2" BufferID="buf_test_tick" MaxAmount="20"/>
	<Property ID="buff_cond" script="ToolItem" ItemType="1" ViewID="1" Name="带使用条件的药" FuncPack="2" BufferID="buf_test_wine" UseCondition="18800" MaxAmount="20"/>
	<Property ID="gold_buff" script="PointItem" ItemType="16" ViewID="1" Name="金券（带 buff 列）" FuncPack="101" CardType="1" BufferID="buf_test_wine" MaxAmount="1"/>
	<Property ID="box_buff" script="BoxItem" ItemType="2102" ViewID="1" Name="鸿运当头礼盒" FuncPack="1269" BufferID="buf_test_wine" MaxAmount="1"/>
	<Property ID="card_vip_buff" script="PointItem" ItemType="16" ViewID="1" Name="带 buff 列的名俊卡" FuncPack="101" CardType="2" CardValue="7" BufferID="buf_test_wine" MaxAmount="1"/>
	<Property ID="plain_tool" script="ToolItem" ItemType="1" ViewID="1" Name="普通道具" FuncPack="2"/>
</Object>`

// useFaceFuncPacks 功能包产物（118＝风物志卡牌 / 书类的 1500ms life_ss_01）。
const useFaceFuncPacks = `<Object><Property ID="101"/><Property ID="2"/>` +
	`<Property ID="1269" PrepareAction="interact053" PrepareTime="3000"/>` +
	`<Property ID="1182" PrepareAction="offact289" PrepareTime="10000"/>` +
	`<Property ID="118" PrepareAction="life_ss_01" PrepareTime="1500"/></Object>`

// writeUseFaceItemTree 物品微型产物（NINEYIN_ITEM_XML）。
func writeUseFaceItemTree(t *testing.T, items string) {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"path_config.xml":           `<Object><Property ID="1" Type="ItemUse" Path="ItemUse.xml"/></Object>`,
		"ItemUse.xml":               items,
		"item_func_static.xml":      useFaceFuncPacks,
		"item_use_skill_static.xml": `<Object><Property ID="4465" SkillID="csmeiwei" SkillLevel="1"/></Object>`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("NINEYIN_ITEM_XML", dir)
	resetItemCatalog()
}

// useFaceDef 按属性拼一行物品模板（只取行属性面的用例用）。
func useFaceDef(t *testing.T, attrs map[string]string) *itemdata.Definition {
	t.Helper()
	dir := t.TempDir()
	row := `<Object><Property`
	for _, key := range []string{"ID", "script", "ItemType", "Name", "CardType", "CardValue", "VipAddDays",
		"AddBufferList", "BufferID", "Bufferid", "Buffid"} {
		if value, ok := attrs[key]; ok {
			row += ` ` + key + `="` + value + `"`
		}
	}
	row += `/></Object>`
	for name, body := range map[string]string{
		"path_config.xml": `<Object><Property ID="1" Type="ItemUse" Path="ItemUse.xml"/></Object>`,
		"ItemUse.xml":     row,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	catalog, err := itemdata.LoadXML(dir)
	if err != nil {
		t.Fatal(err)
	}
	def, ok := catalog.Definition(attrs["ID"])
	if !ok {
		t.Fatalf("物品 %s 没进目录", attrs["ID"])
	}
	return def
}

// useFaceFixture 坐骑世界树（技能三层 / buff 族产物）＋物品微型产物＋假定时器。
func useFaceFixture(t *testing.T) (*Server, *Player, *qgFakeTimers) {
	t.Helper()
	root := writeMountWorldTree(t)
	for rel, rows := range useFaceBuffTables {
		path := filepath.Join(root, filepath.FromSlash(rel))
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(strings.Replace(string(data), "</Object>", rows+"</Object>", 1)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("NINEYIN_DATA_ROOT", root)
	writeUseFaceItemTree(t, useFaceItems)
	mountResetCatalogs()
	t.Cleanup(mountResetCatalogs)
	s := newNpcTestServer(t)
	pl := s.players.AddPlayer(9, 0, "")
	pl.State, pl.haveRoleState, pl.entryReady = PlOnline, true, true
	pl.roleState.Sex = 1
	timers := &qgFakeTimers{}
	timers.install(t)
	return s, pl, timers
}

// useFaceLogicTree 把三个新类与消耗品类挂进类树（类树路径的分派）。
func useFaceLogicTree(t *testing.T) {
	t.Helper()
	withLogicTree(t, `<logicclass>
	<class id="item" type="TYPE_ITEM">
		<class id="Capital"><class id="CapitalItem"/><class id="PointItem" desc="点数"/></class>
		<class id="Task"><class id="VipItem" desc="VIP"/></class>
		<class id="Title"><class id="CardItem" desc="卡牌"/></class>
		<class id="Consumable" desc="消耗品"><class id="CaiYaoItem"/><class id="Poison"/><class id="Wine"/></class>
		<class id="Box"><class id="BoxItem"/><class id="CompensateItem"/></class>
		<class id="BagExpand"><class id="Bag"/></class>
		<class id="LearnBook"><class id="SkillBook"/></class>
		<class id="XueWeiItem"/>
		<class id="ToolItem"/>
	</class>
</logicclass>`)
}

// useFaceDataShape 类树缺席：整套按数据形态判定。处理表按类树缓存（sync.Once），清掉
// 重建才会跟着类树一起空。
func useFaceDataShape(t *testing.T) {
	t.Helper()
	withoutLogicTree(t)
	resetItemUseRegistry()
	t.Cleanup(resetItemUseRegistry)
}

// useFaceBag 背包放一件。
func useFaceBag(pl *Player, slot int32, configID string, itemType int32, amount int) {
	pl.roleState.BagItems = []rolestate.BagItem{
		{Slot: int(slot), ConfigID: configID, ItemType: int(itemType), ViewID: 1, Amount: amount, MaxAmount: 99, Seq: int64(slot)},
	}
}

// useFaceBusy 读条进行中。
func useFaceBusy(pl *Player) bool {
	pl.itemUseMu.Lock()
	defer pl.itemUseMu.Unlock()
	return pl.itemUse != nil
}

// useFaceFinish 手动驱动读条结束。
func useFaceFinish(t *testing.T, s *Server, pl *Player) {
	t.Helper()
	pl.itemUseMu.Lock()
	flow := pl.itemUse
	pl.itemUseMu.Unlock()
	if flow == nil {
		t.Fatal("无进行中的读条流")
	}
	s.finishItemUse(pl, flow)
}

func useFaceText(t *testing.T, frames [][]byte) string {
	t.Helper()
	return strings.Join(jmText(t, frames), " | ")
}

// useFaceCondEval 换上只含条件 18800（Type 1 VipStatus != 1「非江湖名俊」）的规则表：
// 先让装备目录按本夹具根解析一次（之后不再重置），再替换条件求值器；测试结束还原。
func useFaceCondEval(t *testing.T, s *Server) {
	t.Helper()
	s.equipCatalogOf()
	rule := t.TempDir()
	if err := os.MkdirAll(filepath.Join(rule, "share", "rule"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"condition_formula.ini": "[9001]\nFormula=18800\n",
		"condition.ini":         "[18800]\nType=1\nName=VipStatus\nTargetType=0\nPara1=!=\nmin=1\nDesc=desc_condition_18800\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(rule, "share", "rule", name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	evaluator, err := condrule.Load(rule, nil)
	if err != nil {
		t.Fatal(err)
	}
	equipCatalogMu.Lock()
	prev := condEvalCached
	condEvalCached = evaluator
	equipCatalogMu.Unlock()
	t.Cleanup(func() {
		equipCatalogMu.Lock()
		condEvalCached = prev
		equipCatalogMu.Unlock()
	})
}

// ---- 名俊卡 / VIP 道具 ----

// 名俊卡（瞬时）：vip_info_rec 三格改写 → VipStatus 属性位 → 扣件；天数按表 / CardValue /
// 名字里的「N天」；在期从到期时刻续；VIP 道具无功能包也受理。数据形态与类树两条路都走。
func TestUseVipCards(t *testing.T) {
	for _, byTree := range []bool{false, true} {
		name := "数据形态"
		if byTree {
			name = "类树"
		}
		t.Run(name, func(t *testing.T) {
			s, pl, _ := useFaceFixture(t)
			if byTree {
				useFaceLogicTree(t)
			} else {
				useFaceDataShape(t)
			}
			st := &pl.roleState
			now := combatNow().Unix()
			take := captureSents(t)

			useFaceBag(pl, 5, "card_item_001", 16, 1)
			s.dispatchCustom(pl, useMsg(2, 5, 1))
			if got := useFaceText(t, take()); got != "op13 | op13 | op13 | P[1/1]{VipStatus=1} | bag- | bag-" {
				t.Fatalf("名俊卡使用帧序:\n got: %s", got)
			}
			if end := st.Vip.End[1]; end < now+30*86400 || end > combatNow().Unix()+30*86400 {
				t.Fatalf("名俊到期 = %d, want now+30d", end)
			}
			if st.Vip.Total[1] != 30*86400 || st.Vip.End[2] != 0 {
				t.Fatalf("累计 / 精修不该被改: %+v", st.Vip)
			}
			if len(st.BagItems) != 0 {
				t.Fatalf("单件用完应删行: %+v", st.BagItems)
			}

			// 江湖名俊卡（CardValue=30）：在期从到期时刻续。
			end := st.Vip.End[1]
			useFaceBag(pl, 6, "card_item_005", 16, 2)
			s.dispatchCustom(pl, useMsg(2, 6, 1))
			if got := useFaceText(t, take()); got != "op13 | op13 | op13 | P[1/1]{VipStatus=1} | bag- | row2/6 | bag-" {
				t.Fatalf("江湖名俊卡帧序:\n got: %s", got)
			}
			if st.Vip.End[1] != end+30*86400 || st.BagItems[0].Amount != 1 {
				t.Fatalf("应从到期时刻续 30 天并扣 1 件: end=%d want=%d bag=%+v", st.Vip.End[1], end+30*86400, st.BagItems)
			}

			// 表里没登记的名俊卡：名字里的「N天」。
			end = st.Vip.End[1]
			useFaceBag(pl, 7, "card_item_x", 16, 1)
			s.dispatchCustom(pl, useMsg(2, 7, 1))
			take()
			if st.Vip.End[1] != end+7*86400 {
				t.Fatalf("名字里的天数应生效: +%d", st.Vip.End[1]-end)
			}

			// VIP 道具（无功能包）：瞬时受理，任务页（ViewID 4）。
			end = st.Vip.End[1]
			st.BagItems = []rolestate.BagItem{{Slot: 1, ConfigID: "sd_021", ItemType: 15, ViewID: 4, Amount: 1, MaxAmount: 1, Seq: 9}}
			s.dispatchCustom(pl, useMsg(int32(entergen.BagViewOf(4)), 1, 1))
			if got := useFaceText(t, take()); got != "op13 | op13 | op13 | P[1/1]{VipStatus=1} | bag- | bag-" {
				t.Fatalf("VIP 道具帧序:\n got: %s", got)
			}
			if st.Vip.End[1] != end+7*86400 || len(st.BagItems) != 0 {
				t.Fatalf("VIP 道具应 +7 天并扣件: +%d bag=%+v", st.Vip.End[1]-end, st.BagItems)
			}

			// 金券（加黄金，未接）：拒收不扣件。
			useFaceBag(pl, 8, "gold_item_001", 16, 1)
			s.dispatchCustom(pl, useMsg(2, 8, 1))
			if got := take(); len(got) != 0 || st.Gold != 0 || len(st.BagItems) != 1 {
				t.Fatalf("金券应拒收: frames=%d gold=%d bag=%+v", len(got), st.Gold, st.BagItems)
			}
		})
	}
}

// 御赐名俊腰牌（UseCondition=18800「非江湖名俊」）：不在期可用；已在期拒——单帧
// m1[1, Desc]，不扣件。
func TestUseVipCardUseCondition(t *testing.T) {
	s, pl, _ := useFaceFixture(t)
	useFaceLogicTree(t)
	st := &pl.roleState
	useFaceCondEval(t, s)

	take := captureSents(t)
	useFaceBag(pl, 3, "VIP_CARD_DIBAO", 16, 1)
	s.dispatchCustom(pl, useMsg(2, 3, 1))
	if got := useFaceText(t, take()); !strings.Contains(got, "P[1/1]{VipStatus=1}") || len(st.BagItems) != 0 {
		t.Fatalf("非名俊应可用腰牌: %s bag=%+v", got, st.BagItems)
	}
	if !st.VipActive(rolestate.VipTypeNormal, combatNow().Unix()) {
		t.Fatal("用后应在期")
	}
	// 已在期：拒 + 提示文案键，不扣件。
	useFaceBag(pl, 3, "VIP_CARD_DIBAO", 16, 1)
	s.dispatchCustom(pl, useMsg(2, 3, 1))
	if got := useFaceText(t, take()); got != "m1(i:1,s:desc_condition_18800)" {
		t.Fatalf("名俊在期用腰牌应回 m1[1, Desc]: %s", got)
	}
	if len(st.BagItems) != 1 || st.BagItems[0].Amount != 1 {
		t.Fatalf("被拒不该扣件: %+v", st.BagItems)
	}
}

// 同一张腰牌走数据形态（类树缺席）：门槛不过同样回 m1[1, Desc]——数据形态链上每一环回落
// （名俊预检 → buff 预检 → 物品脚本）都要把拒收提示带下去，不能变成零应答。
func TestUseVipCardUseConditionByData(t *testing.T) {
	s, pl, _ := useFaceFixture(t)
	useFaceDataShape(t)
	st := &pl.roleState
	useFaceCondEval(t, s)
	take := captureSents(t)
	useFaceBag(pl, 3, "VIP_CARD_DIBAO", 16, 1)
	s.dispatchCustom(pl, useMsg(2, 3, 1))
	if got := useFaceText(t, take()); !strings.Contains(got, "P[1/1]{VipStatus=1}") || len(st.BagItems) != 0 {
		t.Fatalf("数据形态：非名俊应可用腰牌: %s bag=%+v", got, st.BagItems)
	}
	useFaceBag(pl, 3, "VIP_CARD_DIBAO", 16, 1)
	s.dispatchCustom(pl, useMsg(2, 3, 1))
	if got := useFaceText(t, take()); got != "m1(i:1,s:desc_condition_18800)" {
		t.Fatalf("数据形态：名俊在期用腰牌应回 m1[1, Desc]: %s", got)
	}
	if len(st.BagItems) != 1 {
		t.Fatalf("被拒不该扣件: %+v", st.BagItems)
	}
}

// gm vip：读数 / 开通续期（即时改格＋属性位）/ 关闭；历练转化按玩家名俊无损；条件求值面。
func TestGmVipCommand(t *testing.T) {
	s, pl, _ := useFaceFixture(t)
	st := &pl.roleState
	run := func(fields ...string) string {
		t.Helper()
		client, server := net.Pipe()
		defer client.Close()
		done := make(chan string, 1)
		go func() {
			out, _ := io.ReadAll(client)
			done <- string(out)
		}()
		s.gmVipCommand(server, pl, "tester", fields)
		server.Close()
		return <-done
	}
	if out := run("vip", "tester"); !strings.Contains(out, "名俊 未开启") || !strings.Contains(out, "精修 未开启") {
		t.Fatalf("读数: %q", out)
	}
	take := captureSents(t)
	out := run("vip", "tester", "mingjun", "30")
	if !strings.Contains(out, "+30 天") {
		t.Fatalf("开通回执: %q", out)
	}
	if got := useFaceText(t, take()); got != "op13 | op13 | op13 | P[1/1]{VipStatus=1}" {
		t.Fatalf("开通帧序:\n got: %s", got)
	}
	now := combatNow().Unix()
	if !st.VipActive(rolestate.VipTypeNormal, now) || st.Vip.End[1] < now+30*86400 {
		t.Fatalf("开通后应在期 30 天: %+v", st.Vip)
	}
	// 历练转化：名俊在期无损全进修为。
	st.LiveGrooves[1] = 1000
	before := st.Faculty
	convertLivepoint(st)
	if st.Faculty-before != 10 || st.HoldFaculty != 0 {
		t.Fatalf("名俊在期应无损: faculty+%d hold=%d", st.Faculty-before, st.HoldFaculty)
	}
	// 关闭：在期位回 0，累计保留。
	take()
	out = run("vip", "tester", "mingjun", "off")
	if !strings.Contains(out, "已关闭") {
		t.Fatalf("关闭回执: %q", out)
	}
	if got := useFaceText(t, take()); got != "op13 | op13 | op13 | P[1/1]{VipStatus=0}" {
		t.Fatalf("关闭帧序:\n got: %s", got)
	}
	if st.VipActive(rolestate.VipTypeNormal, now) || st.Vip.Total[1] != 30*86400 {
		t.Fatalf("关闭后不在期、累计保留: %+v", st.Vip)
	}
	st.LiveGrooves[1] = 1000
	before = st.Faculty
	convertLivepoint(st)
	if st.Faculty-before != 7 || st.HoldFaculty != 3 {
		t.Fatalf("非名俊应 70/30: faculty+%d hold=%d", st.Faculty-before, st.HoldFaculty)
	}
	// 精修开通落在行 1、SuperVipStatus 位；坏参数回 usage。
	take()
	run("vip", "tester", "jingxiu", "7")
	if got := useFaceText(t, take()); got != "op13 | op13 | op13 | P[1/1]{SuperVipStatus=1}" {
		t.Fatalf("精修开通帧序:\n got: %s", got)
	}
	if out := run("vip", "tester", "mingjun", "0"); !strings.Contains(out, "usage") {
		t.Fatalf("0 天应回 usage: %q", out)
	}
	if out := run("vip", "tester", "nope", "3"); !strings.Contains(out, "usage") {
		t.Fatalf("未知型应回 usage: %q", out)
	}
	// 条件求值面：名俊在期看玩家自己的（精修不算）。
	if s.vipActiveOf(st, rolestate.VipTypeJingXiu) != true || s.vipActiveOf(st, rolestate.VipTypeNormal) {
		t.Fatalf("条件面: 名俊 %v 精修 %v", s.vipActiveOf(st, rolestate.VipTypeNormal), s.vipActiveOf(st, rolestate.VipTypeJingXiu))
	}
	view := s.stateCondView(st)
	if v, _ := view.Prop("SuperVipStatus"); v != "1" {
		t.Fatalf("SuperVipStatus = %q, want 1", v)
	}
	if v, _ := view.Prop("VipStatus"); v != "0" {
		t.Fatalf("VipStatus = %q, want 0", v)
	}
	// gm state 快照行（面板 parseState 按空格切 key=value：段内不带空格）。
	if got, want := vipBrief(st, rolestate.VipTypeNormal, now)+";"+vipBrief(st, rolestate.VipTypeJingXiu, now),
		"名俊:未开启;精修:剩7d0h(到"+time.Unix(st.Vip.End[2], 0).Format("2006-01-02_15:04:05")+")"; got != want {
		t.Fatalf("gm state 的 vip 行:\n got: %q\nwant: %q", got, want)
	}
}

// vipItemDays 的数据面：天数三来源（CardValue / VipAddDays / 名字「N天」）、金券与
// 未知类 0——不另立天数表，官方 CardType=0 行（card_item_001..004）名字都带天数。
func TestVipItemDays(t *testing.T) {
	def := func(attrs map[string]string) *itemdata.Definition { return useFaceDef(t, attrs) }
	if got := vipItemDays(def(map[string]string{"ID": "a", "script": "PointItem", "CardType": "0", "Name": "随便"})); got != 0 {
		t.Fatalf("名字里没写天数的名俊卡 = %d, want 0", got)
	}
	if got := vipItemDays(def(map[string]string{"ID": "card_item_003", "script": "pointitem", "CardType": "0", "Name": "名俊卡"})); got != 0 {
		t.Fatalf("名字不带天数的 CardType=0 不该另立表取 60 = %d, want 0", got)
	}
	if got := vipItemDays(def(map[string]string{"ID": "card_item_003", "script": "PointItem", "CardType": "0", "Name": "名俊卡（60天）"})); got != 60 {
		t.Fatalf("名字里的天数 = %d, want 60", got)
	}
	if got := vipItemDays(def(map[string]string{"ID": "c", "script": "PointItem", "CardType": "3", "CardValue": "7"})); got != 7 {
		t.Fatalf("CardValue = %d, want 7", got)
	}
	if got := vipItemDays(def(map[string]string{"ID": "d", "script": "PointItem", "CardType": "1", "Name": "金券（5金）"})); got != 0 {
		t.Fatalf("金券 = %d, want 0", got)
	}
	if got := vipItemDays(def(map[string]string{"ID": "e", "script": "VipItem", "VipAddDays": "3"})); got != 3 {
		t.Fatalf("VipAddDays = %d, want 3", got)
	}
	if got := vipItemDays(def(map[string]string{"ID": "f", "script": "ToolItem", "VipAddDays": "3"})); got != 0 {
		t.Fatalf("别的类不该认 = %d", got)
	}
}

// ---- 显式 buff 列的消耗品 ----

// 瞬时使用的 buff 物品：挂 buff（槽串 → m169）→ 扣件；身上的 buff 进战斗列表与面板镜像。
func TestUseBuffItemInstant(t *testing.T) {
	s, pl, _ := useFaceFixture(t)
	useFaceLogicTree(t)
	st := &pl.roleState
	take := captureSents(t)
	useFaceBag(pl, 4, "buff_instant", 213, 1)
	useAt := combatNow() // 生命期锚：使用前一刻（挂上之后的帧解码耗时不吃余量）
	s.dispatchCustom(pl, useMsg(2, 4, 1))
	got := useFaceText(t, take())
	if !strings.Contains(got, "m169(i:0,s:"+useFaceBuffWine) || !strings.HasSuffix(got, "bag- | bag-") {
		t.Fatalf("瞬时 buff 物品帧序:\n got: %s", got)
	}
	live := s.buffsOf(playerHandle(pl))
	if len(live) != 1 || live[0].id != useFaceBuffWine {
		t.Fatalf("身上应挂着 %s: %+v", useFaceBuffWine, live)
	}
	// 锚在使用前一刻＋上界 2 秒余量：受理链（dispatch→addBuff）实测 10–110ms、
	// 忙机更久；旧的「锚在断言时刻」写法被帧解码耗时吃余量——合并时那例
	// 「偶发红未定位」就是它。错常数仍会被抓：40 / 50 秒档都在窗外。
	if life := live[0].expireAt.Sub(useAt); life <= useFaceWineMS*time.Millisecond-time.Second || life > useFaceWineMS*time.Millisecond+2*time.Second {
		t.Fatalf("生命期应约 45 秒: %v", life)
	}
	if live[0].slot == 0 || !strings.Contains(got, "BufferInfo") {
		t.Fatalf("buff 应分到槽并推槽串: slot=%d %s", live[0].slot, got)
	}
	if len(st.BagItems) != 0 {
		t.Fatalf("用完应删行: %+v", st.BagItems)
	}
	if len(st.Buffs) != 1 || st.Buffs[0].ConfigID != useFaceBuffWine {
		t.Fatalf("面板镜像应跟上: %+v", st.Buffs)
	}
	// 再用一件：同 ConfigID 重挂＝刷新时长，不叠第二个。
	useFaceBag(pl, 4, "buff_instant", 213, 1)
	s.dispatchCustom(pl, useMsg(2, 4, 1))
	take()
	if live := s.buffsOf(playerHandle(pl)); len(live) != 1 {
		t.Fatalf("同 buff 重挂不该叠: %+v", live)
	}
}

// 带读条的 buff 物品：受理时只起读条——不挂 buff、不扣件；读条结束才挂 buff → 冷却 → 扣件
// （脚本物品同一纪律）。酒＋伴随 buff：伴随 buff 没有生命期，取本件里最长的（酒劲 45 秒）。
func TestUseBuffItemReadBar(t *testing.T) {
	s, pl, _ := useFaceFixture(t)
	useFaceLogicTree(t)
	st := &pl.roleState
	take := captureSents(t)
	st.BagItems = []rolestate.BagItem{{Slot: 2, ConfigID: "buff_wine", ItemType: 77, ViewID: 3, Amount: 1, MaxAmount: 30, Seq: 2}}
	s.dispatchCustom(pl, useMsg(int32(entergen.BagViewOf(3)), 2, 1))
	if got := useFaceText(t, take()); got != "m25(i:10000,s:flow_prepare,s:useitem_flow) | V123/2{LockStatus=1} | P[1/1]{State=stand} | P[1/1]{State=offact289}" {
		t.Fatalf("受理帧序:\n got: %s", got)
	}
	if live := s.buffsOf(playerHandle(pl)); len(live) != 0 {
		t.Fatalf("受理时不该挂 buff（读条那一段不占酒劲）: %+v", live)
	}
	// 受理不扣件：扣件与挂 buff 一起在读条结束落定——读条中途流断了整次作废，不让玩家
	// 白吃一件（TestUseBuffItemReadBarInterrupted）。
	if len(st.BagItems) != 1 || !useFaceBusy(pl) {
		t.Fatalf("受理不扣件、读条进行中: bag=%+v busy=%v", st.BagItems, useFaceBusy(pl))
	}
	useFaceFinish(t, s, pl)
	got := useFaceText(t, take())
	if !strings.HasPrefix(got, "m26() | P[1/1]{State=} | V123/2{LockStatus=0} | ") || !strings.HasSuffix(got, "bag- | bag-") {
		t.Fatalf("读条结束帧序:\n got: %s", got)
	}
	if !strings.Contains(got, "m169(i:0,s:"+useFaceBuffWine) || !strings.Contains(got, "m169(i:0,s:"+useFaceBuffLimit) {
		t.Fatalf("酒与伴随 buff 都要挂: %s", got)
	}
	live := s.buffsOf(playerHandle(pl))
	if len(live) != 2 {
		t.Fatalf("身上应挂两个 buff: %+v", live)
	}
	for _, buff := range live {
		if life := buff.expireAt.Sub(combatNow()); life <= useFaceWineMS*time.Millisecond-time.Second {
			t.Fatalf("%s 生命期 %v，伴随 buff 也该随酒劲 45 秒", buff.id, life)
		}
	}
	if len(st.BagItems) != 0 || useFaceBusy(pl) {
		t.Fatalf("读条结束应扣件并清读条: bag=%+v busy=%v", st.BagItems, useFaceBusy(pl))
	}

	// 菜肴（3 秒读条）：读条中再点静默；结束后挂 buff。
	useFaceBag(pl, 5, "buff_food", 2101, 1)
	s.dispatchCustom(pl, useMsg(2, 5, 1))
	if got := useFaceText(t, take()); got != "m25(i:3000,s:flow_prepare,s:useitem_flow) | V2/5{LockStatus=1} | P[1/1]{State=stand} | P[1/1]{State=interact053}" {
		t.Fatalf("菜肴受理帧序:\n got: %s", got)
	}
	s.dispatchCustom(pl, useMsg(2, 5, 1))
	if extra := take(); len(extra) != 0 {
		t.Fatalf("读条进行中应零应答: %v", useFaceText(t, extra))
	}
	useFaceFinish(t, s, pl)
	if got := useFaceText(t, take()); !strings.Contains(got, "m169(i:0,s:"+useFaceBuffFood) {
		t.Fatalf("菜肴读条结束应挂 buff: %s", got)
	}
	live = s.buffsOf(playerHandle(pl))
	if len(live) != 3 {
		t.Fatalf("身上应挂三个 buff: %+v", live)
	}
}

// 读条 buff 物品的三种中断：读条中途流被清掉（下线 / 切图）→ 读条结束段不跑，件还在、没
// buff；读条结束行已不在背包 → 照发收尾帧但不挂 buff、没东西可扣；读条期间行挪了位置
// （下标 / 格位变了、Seq 没变）→ 读条结束按 Seq 找到，扣在新位置。
func TestUseBuffItemReadBarInterrupted(t *testing.T) {
	start := func(t *testing.T, s *Server, pl *Player, take func() [][]byte) {
		t.Helper()
		pl.roleState.BagItems = []rolestate.BagItem{{Slot: 2, ConfigID: "buff_wine", ItemType: 77, ViewID: 3, Amount: 1, MaxAmount: 30, Seq: 2}}
		s.dispatchCustom(pl, useMsg(int32(entergen.BagViewOf(3)), 2, 1))
		take()
		if !useFaceBusy(pl) {
			t.Fatal("应起读条")
		}
	}
	noBuff := func(t *testing.T, s *Server, pl *Player) {
		t.Helper()
		if live := s.buffsOf(playerHandle(pl)); len(live) != 0 {
			t.Fatalf("不该挂 buff: %+v", live)
		}
	}
	// 流被清掉：finishItemUse 空转。
	s, pl, _ := useFaceFixture(t)
	useFaceLogicTree(t)
	take := captureSents(t)
	start(t, s, pl, take)
	pl.itemUseMu.Lock()
	flow := pl.itemUse
	pl.itemUse = nil
	pl.itemUseMu.Unlock()
	s.finishItemUse(pl, flow)
	if extra := take(); len(extra) != 0 || len(pl.roleState.BagItems) != 1 || useFaceBusy(pl) {
		t.Fatalf("流被清掉后读条结束段不该跑: frames=%v bag=%+v busy=%v", useFaceText(t, extra), pl.roleState.BagItems, useFaceBusy(pl))
	}
	noBuff(t, s, pl)

	// 行已不在背包：收尾帧照发，不挂 buff、没东西可扣。
	start(t, s, pl, take)
	pl.roleState.BagItems = nil
	useFaceFinish(t, s, pl)
	if got := useFaceText(t, take()); got != "m26() | P[1/1]{State=} | V123/2{LockStatus=0}" {
		t.Fatalf("行没了只发收尾帧: %s", got)
	}
	noBuff(t, s, pl)

	// 行挪了位置：前面进了一件别的东西、自己也换了格位；读条结束按 Seq 找到再扣。
	start(t, s, pl, take)
	wine := pl.roleState.BagItems[0]
	wine.Slot = 9
	pl.roleState.BagItems = []rolestate.BagItem{
		{Slot: 4, ConfigID: "buff_instant", ItemType: 213, ViewID: 1, Amount: 1, MaxAmount: 20, Seq: 77},
		wine,
	}
	useFaceFinish(t, s, pl)
	got := useFaceText(t, take())
	if !strings.Contains(got, "m169(i:0,s:"+useFaceBuffWine) || !strings.HasSuffix(got, "bag- | bag-") {
		t.Fatalf("行挪了位置读条结束仍应挂 buff 并扣件: %s", got)
	}
	if len(pl.roleState.BagItems) != 1 || pl.roleState.BagItems[0].ConfigID != "buff_instant" {
		t.Fatalf("应按 Seq 扣掉酒、留下另一件: %+v", pl.roleState.BagItems)
	}
	if live := s.buffsOf(playerHandle(pl)); len(live) != 2 {
		t.Fatalf("身上应挂两个 buff: %+v", live)
	}
}

// 周期型 buff（作用类型 3、每秒触发）：作用类型 / 触发间隔取 buff 定义——挂上后排到期事件与
// 触发事件两件，非周期型只排到期一件（与技能通路 grantBuff 同参）。
func TestUseBuffItemUsesDefinitionEffectType(t *testing.T) {
	s, pl, _ := useFaceFixture(t)
	useFaceLogicTree(t)
	take := captureSents(t)
	useFaceBag(pl, 4, "buff_instant", 213, 1)
	before := s.combatQ.Len()
	s.dispatchCustom(pl, useMsg(2, 4, 1))
	take()
	if plain := s.combatQ.Len() - before; plain != 1 {
		t.Fatalf("非周期型只排到期一件，得 %d", plain)
	}
	useFaceBag(pl, 4, "buff_tick", 1, 1)
	before = s.combatQ.Len()
	s.dispatchCustom(pl, useMsg(2, 4, 1))
	if got := useFaceText(t, take()); !strings.Contains(got, "m169(i:0,s:"+useFaceBuffTick) {
		t.Fatalf("周期药应挂 buff: %s", got)
	}
	if got := s.combatQ.Len() - before; got != 2 {
		t.Fatalf("周期型应排到期＋触发两件事件，得 %d", got)
	}
}

// buff 物品的使用条件（增强药 / 擂台道具的行上带 UseCondition）：不过回 m1[1, Desc]，不读条
// 不扣件；过了照常挂。类树与数据形态两条路都拦。
func TestUseBuffItemUseCondition(t *testing.T) {
	for _, byTree := range []bool{false, true} {
		s, pl, _ := useFaceFixture(t)
		if byTree {
			useFaceLogicTree(t)
		} else {
			useFaceDataShape(t)
		}
		st := &pl.roleState
		useFaceCondEval(t, s)
		take := captureSents(t)
		useFaceBag(pl, 3, "buff_cond", 1, 1)
		s.dispatchCustom(pl, useMsg(2, 3, 1))
		if got := useFaceText(t, take()); !strings.Contains(got, "m169(i:0,s:"+useFaceBuffWine) || len(st.BagItems) != 0 {
			t.Fatalf("tree=%v 非名俊应可用: %s bag=%+v", byTree, got, st.BagItems)
		}
		st.Vip.End[rolestate.VipTypeNormal] = time.Now().Add(time.Hour).Unix()
		useFaceBag(pl, 3, "buff_cond", 1, 1)
		s.dispatchCustom(pl, useMsg(2, 3, 1))
		if got := useFaceText(t, take()); got != "m1(i:1,s:desc_condition_18800)" {
			t.Fatalf("tree=%v 条件不过应回 m1[1, Desc]: %s", byTree, got)
		}
		if len(st.BagItems) != 1 || len(s.buffsOf(playerHandle(pl))) != 1 {
			t.Fatalf("tree=%v 条件不过不扣件、不挂 buff: bag=%+v", byTree, st.BagItems)
		}
	}
}

// 族预检只管族里一种物品：金券（PointItem CardType=1）不是名俊卡，预检不成立时回到显式
// buff 列（挂预检之前这几类就走这条路），不被族预检整件拒掉；没有 buff 列的金券照旧不受理。
func TestUsePartialFaceFallsBack(t *testing.T) {
	s, pl, _ := useFaceFixture(t)
	useFaceLogicTree(t)
	take := captureSents(t)
	useFaceBag(pl, 3, "gold_buff", 16, 1)
	s.dispatchCustom(pl, useMsg(2, 3, 1))
	if got := useFaceText(t, take()); !strings.Contains(got, "m169(i:0,s:"+useFaceBuffWine) || len(pl.roleState.BagItems) != 0 {
		t.Fatalf("带 buff 列的金券应挂 buff: %s bag=%+v", got, pl.roleState.BagItems)
	}
	useFaceBag(pl, 3, "gold_item_001", 16, 1)
	s.dispatchCustom(pl, useMsg(2, 3, 1))
	if extra := take(); len(extra) != 0 || len(pl.roleState.BagItems) != 1 {
		t.Fatalf("金券仍不该受理: %v bag=%+v", useFaceText(t, extra), pl.roleState.BagItems)
	}
}

// 礼盒开包另送 buff（红包 / 鸿运当头礼盒这一类，BoxItem 行上带 BufferID）：类树下开包面先
// 成立，显式 buff 列叠加进去，不是纯 buff 面。给法是官服两段式（itemboxopen.go）：箱子拾空
// 才扣，开包行 / 挂 buff 都在读条结束随开箱帧落定；拾取入包、拾空扣件。
func TestUseBoxItemMergesBuffColumns(t *testing.T) {
	s, pl, _ := useFaceFixture(t)
	useFaceLogicTree(t)
	withBoxTable(t, `<ItemBoxes><Box id="box_buff"><Item id="buff_instant" amount="1"/></Box></ItemBoxes>`)
	take := captureSents(t)
	useFaceBag(pl, 6, "box_buff", 2102, 1)
	s.dispatchCustom(pl, useMsg(2, 6, 1))
	if got := useFaceText(t, take()); got != "m25(i:3000,s:flow_prepare,s:useitem_flow) | V2/6{LockStatus=1} | P[1/1]{State=stand} | P[1/1]{State=interact053}" {
		t.Fatalf("受理只起读条: %s", got)
	}
	st := &pl.roleState
	if bagCountOf(pl, "box_buff") != 1 || bagCountOf(pl, "buff_instant") != 0 || len(s.buffsOf(playerHandle(pl))) != 0 {
		t.Fatalf("受理时不落账（箱子拾空才扣，buff 读条结束才挂）: bag=%+v live=%+v", st.BagItems, s.buffsOf(playerHandle(pl)))
	}
	// 读条结束段：m169 挂 → 开箱（行 OpenBox=1 → 建视图 80 → 开出件在视图里）。
	useFaceFinish(t, s, pl)
	rest := useFaceText(t, take())
	if !strings.Contains(rest, "m169(i:0,s:"+useFaceBuffWine) || strings.Contains(rest, "bag-") {
		t.Fatalf("读条结束段应挂 buff 并开箱、不扣件: %s", rest)
	}
	box := pl.openLoot
	if box == nil || box.item == nil || len(box.slots) != 1 || box.slots[1].ConfigID != "buff_instant" {
		t.Fatalf("读条结束应把开出的件出到掉落箱: %+v", box)
	}
	if len(s.buffsOf(playerHandle(pl))) != 1 || bagCountOf(pl, "box_buff") != 1 {
		t.Fatal("读条结束：buff 已挂、箱子还在（拾空才扣）")
	}
	// 拾取：入包 → m1 8910 → 扣件。
	s.dispatchCustom(pl, pickMsg(1))
	take()
	if bagCountOf(pl, "buff_instant") != 1 || bagCountOf(pl, "box_buff") != 0 || pl.openLoot != nil {
		t.Fatalf("拾空后开出的件入包、箱子扣掉: bag=%+v", st.BagItems)
	}
}

// 叠加面在两条分派路上都成立：名俊卡行上带 buff 列 → 名俊续期与挂 buff 同一次受理（不是
// 纯 buff 面，不延后）。
func TestUseMergedBuffsOnVipCard(t *testing.T) {
	for _, byTree := range []bool{false, true} {
		s, pl, _ := useFaceFixture(t)
		if byTree {
			useFaceLogicTree(t)
		} else {
			useFaceDataShape(t)
		}
		take := captureSents(t)
		useFaceBag(pl, 3, "card_vip_buff", 16, 1)
		s.dispatchCustom(pl, useMsg(2, 3, 1))
		got := useFaceText(t, take())
		if !strings.Contains(got, "P[1/1]{VipStatus=1}") || !strings.Contains(got, "m169(i:0,s:"+useFaceBuffWine) ||
			!strings.HasSuffix(got, "bag- | bag-") {
			t.Fatalf("tree=%v 应同时续名俊、挂 buff、扣件: %s", byTree, got)
		}
		if !pl.roleState.VipActive(rolestate.VipTypeNormal, combatNow().Unix()) || len(s.buffsOf(playerHandle(pl))) != 1 {
			t.Fatalf("tree=%v 名俊应在期、buff 应挂着", byTree)
		}
	}
}

// 该拒的：列了 buff 表里没有的 buff / 只列了没生命期的 buff / 毒药的 Buffid 列（涂在武器上
// 的毒，不是使用即挂）/ 没有任何效果面的道具。都不读条、不扣件、零应答。
func TestUseBuffItemRejected(t *testing.T) {
	for _, id := range []string{"buff_unknown", "buff_eternal", "buff_poison", "plain_tool"} {
		s, pl, _ := useFaceFixture(t)
		useFaceLogicTree(t)
		st := &pl.roleState
		take := captureSents(t)
		useFaceBag(pl, 1, id, 1, 1)
		s.dispatchCustom(pl, useMsg(2, 1, 1))
		if got := take(); len(got) != 0 || len(st.BagItems) != 1 || useFaceBusy(pl) {
			t.Fatalf("%s 应拒收: frames=%d bag=%+v busy=%v", id, len(got), st.BagItems, useFaceBusy(pl))
		}
		if live := s.buffsOf(playerHandle(pl)); len(live) != 0 {
			t.Fatalf("%s 不该挂 buff: %+v", id, live)
		}
	}
}

// itemBuffIDs：三列逗号 / 分号混隔、去重保序；毒药 / 比赛用物不认。
func TestItemBuffIDs(t *testing.T) {
	def := func(attrs map[string]string) *itemdata.Definition { return useFaceDef(t, attrs) }
	got := itemBuffIDs(def(map[string]string{"ID": "a", "script": "ToolItem", "AddBufferList": "a;b,c", "BufferID": "b", "Bufferid": " d,"}))
	if strings.Join(got, ",") != "a,b,c,d" {
		t.Fatalf("itemBuffIDs = %v, want a,b,c,d", got)
	}
	if itemBuffIDs(def(map[string]string{"ID": "b", "script": "Poison", "Buffid": "a", "AddBufferList": "b"})) != nil {
		t.Fatal("毒药不该认")
	}
	if itemBuffIDs(def(map[string]string{"ID": "c", "script": "ToolItem", "Buffid": "a"})) != nil {
		t.Fatal("Buffid 是毒药列，别的类不认")
	}
}

// ---- 风物志卡牌道具 ----

// 风物志卡牌道具右键：读条（官服书类同款 118＝1500ms life_ss_01）；受理只起读条，读完才
// 收进收集集并扣件：读条结束 CardRec 位图重建 → 扣件帧。已收集（持有即解锁）也受理——
// 道具是激活凭证。
func TestUseCardItemActivatesCard(t *testing.T) {
	t.Run("类树", func(t *testing.T) { useFaceCardItemCase(t, false) })
	t.Run("数据形态", func(t *testing.T) { useFaceCardItemCase(t, true) })
}

func useFaceCardItemCase(t *testing.T, dataShape bool) {
	t.Helper()
	t.Setenv("NINEYIN_DATA_ROOT", writeCardTree(t))
	if dataShape {
		useFaceDataShape(t)
	} else {
		useFaceLogicTree(t)
	}
	resetEquipCatalog()
	resetAttireCatalog()
	resetCardCatalog()
	cardResetSkillCatalog()
	t.Cleanup(func() {
		resetEquipCatalog()
		resetAttireCatalog()
		resetCardCatalog()
		cardResetSkillCatalog()
	})
	writeUseFaceItemTree(t, `<Object>
	<Property ID="card_item_10005" script="CardItem" ItemType="88" ViewID="1" Name="测试剑卡" FuncPack="118" CardID="5" MaxAmount="1"/>
	<Property ID="not_card_item" script="ToolItem" ItemType="1" ViewID="1" Name="带 CardID 但不是卡牌道具" FuncPack="2" CardID="5"/>
</Object>`)
	s := newNpcTestServer(t)
	pl := s.players.AddPlayer(9, 0, "")
	pl.State, pl.haveRoleState = PlOnline, true
	pl.roleState.Sex = 1
	st := &pl.roleState
	take := captureSents(t)
	cardRec := strconv.Itoa(int(clientdata.MustRecordIndexByName("CardRec")))

	useFaceBag(pl, 3, "card_item_10005", 88, 1)
	s.dispatchCustom(pl, useMsg(2, 3, 1))
	if got := useFaceText(t, take()); got != "m25(i:1500,s:flow_prepare,s:useitem_flow) | V2/3{LockStatus=1} | P[1/1]{State=stand} | P[1/1]{State=life_ss_01}" {
		t.Fatalf("卡牌道具受理帧序:\n got: %s", got)
	}
	// 受理只起读条：收集 / 扣件都还没落（读完才落定）。
	if len(st.Cards.Collected) != 0 || len(st.BagItems) != 1 {
		t.Fatalf("受理时不应落定: cards=%+v bag=%+v", st.Cards.Collected, st.BagItems)
	}
	useFaceFinish(t, s, pl)
	if got := useFaceText(t, take()); got != "m26() | P[1/1]{State=} | V2/3{LockStatus=0} | rec+[1/1 "+cardRec+" 行0] | bag- | bag-" {
		t.Fatalf("卡牌道具读条结束帧序:\n got: %s", got)
	}
	if len(st.Cards.Collected) != 1 || st.Cards.Collected[0] != 5 || len(st.BagItems) != 0 {
		t.Fatalf("读完应收进收集集、扣件: cards=%+v bag=%+v", st.Cards.Collected, st.BagItems)
	}

	// 已收集的（持有即解锁）：照常受理、读完扣件；位图重建前先把客户端旧行删净。
	pl.cosmetic.rows.cardRec = 1
	useFaceBag(pl, 3, "card_item_10005", 88, 1)
	s.dispatchCustom(pl, useMsg(2, 3, 1))
	take()
	useFaceFinish(t, s, pl)
	if got := useFaceText(t, take()); got != "m26() | P[1/1]{State=} | V2/3{LockStatus=0} | rec-[1/1 "+cardRec+" 行0] | rec+[1/1 "+cardRec+" 行0] | bag- | bag-" {
		t.Fatalf("已收集卡的读条结束帧序:\n got: %s", got)
	}
	if len(st.Cards.Collected) != 1 || len(st.BagItems) != 0 {
		t.Fatalf("已收集不重复收、道具照样消耗: cards=%+v bag=%+v", st.Cards.Collected, st.BagItems)
	}

	// 带 CardID 但不是卡牌道具（ItemType 不是 88）：目录映射不认，拒收。
	useFaceBag(pl, 3, "not_card_item", 1, 1)
	s.dispatchCustom(pl, useMsg(2, 3, 1))
	if got := take(); len(got) != 0 || len(st.BagItems) != 1 {
		t.Fatalf("非卡牌道具应拒收: %s", useFaceText(t, got))
	}
}

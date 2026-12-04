package fssoloworld

// itembinduse_test.go 使用绑定（逻辑包 BindType=3）各使用族的效果落定点（itembind.go
// bindUseCommitted）：御风道具（不扣件，行同步帧必须发）/ 新坐骑激活与宝箱钥匙 /
// 通用效果面；被拦下的使用不绑。夹具＝坐骑世界树（newMountFixture）＋带逻辑包的
// 物品微型产物（writeBindUseItemTree）。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// ---- 夹具 ----

// writeBindUseItemTree 带逻辑包的物品微型产物（NINEYIN_ITEM_XML；装在坐骑夹具之后
// 覆盖它那一份）。逻辑包号与真实 item_logic_pack.xml 同：2 拾取绑定 / 3 装备绑定 /
// 41 使用绑定。功能包 6168＝御风读条（无冷却列：冷却闸不参与），2＝瞬时使用。
func writeBindUseItemTree(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"path_config.xml": `<Object><Property ID="1" Type="ItemUse" Path="ItemUse.xml"/></Object>`,
		"ItemUse.xml": `<Object>
	<Property ID="yufeng_use" script="FunctionItem" ItemType="2155" ViewID="1" Name="御风道具" FuncPack="6168" LogicPack="41" ValidTime="30" ValidType="2" MaxAmount="1"/>
	<Property ID="yufeng_pickup" script="FunctionItem" ItemType="2155" ViewID="1" Name="御风神水（10天）" FuncPack="6168" LogicPack="2" ValidTime="10" ValidType="2" MaxAmount="1"/>
	<Property ID="yufeng_equip" script="FunctionItem" ItemType="2155" ViewID="1" Name="装备绑定的御风道具" FuncPack="6168" LogicPack="3" ValidTime="10" ValidType="2" MaxAmount="1"/>
	<Property ID="mount_use" script="Mount" ItemType="200" ViewID="1" Name="雪鹿" IsNewRideItem="1" ArtPack="9513" ValidTime="7" ValidType="2" MountType="4" LogicPack="41" MaxAmount="1"/>
	<Property ID="chest_wheel" script="Mount" ItemType="200" ViewID="1" Name="玄机仙轮" IsNewRideItem="1" ArtPack="9568" ValidTime="30" ValidType="2" MountType="1" MaxAmount="1"/>
	<Property ID="key_wheel" script="ToolItem" ItemType="1200" ViewID="1" Name="玄机仙轮钥匙" LogicPack="41" MaxAmount="9"/>
	<Property ID="bag_use" script="CapitalItem" ItemType="37" ViewID="1" Name="钱袋" FuncPack="2" CapitalType="1" CapitalValue="500" LogicPack="41" MaxAmount="9"/>
</Object>`,
		"item_func_static.xml": `<Object><Property ID="6168"/><Property ID="2"/></Object>`,
		"item_logic_pack.xml": `<Object>
	<Property ID="2" BindType="1" SpecialItem="0" CantDepot="0" CantExchange="0" CantDelete="0" CantChuck="0" CantMove="0" CantSell="0" DropRatio="0"/>
	<Property ID="3" BindType="2" SpecialItem="0" CantDepot="0" CantExchange="0" CantDelete="0" CantChuck="0" CantMove="0" CantSell="0" DropRatio="0"/>
	<Property ID="41" BindType="3" SpecialItem="0" CantDepot="0" CantExchange="0" CantDelete="0" CantChuck="0" CantMove="0" CantSell="0" DropRatio="0"/>
</Object>`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("NINEYIN_ITEM_XML", dir)
	resetItemCatalog()
}

// bindUseFixture 坐骑世界树（技能三层 / 坐骑表 / 假定时器）＋带逻辑包的物品树。
func bindUseFixture(t *testing.T) (*Server, *Player) {
	t.Helper()
	s, pl, _ := newMountFixture(t)
	writeBindUseItemTree(t)
	if got := s.bindTypeOf("yufeng_use"); got != bindTypeUse {
		t.Fatalf("夹具 yufeng_use 绑定类型 = %d, want 使用绑定 3（物品树没换上？）", got)
	}
	return s, pl
}

// assertJMPrefix 帧序的前一段逐帧相符（后面还有帧不管）。
func assertJMPrefix(t *testing.T, frames [][]byte, want string) {
	t.Helper()
	if len(frames) < strings.Count(want, " | ")+1 {
		t.Fatalf("帧数不够:\n got: %s\nwant: %s", strings.Join(jmText(t, frames), " | "), want)
	}
	assertJM(t, frames[:strings.Count(want, " | ")+1], want)
}

func yufengReadText() string {
	return "m25(i:2000,s:flow_prepare,s:useitem_flow) | P[1/1]{State=stand}"
}

// ---- 御风道具（不扣件）----

// 御风道具（使用绑定）：六道检查全过 → 有效期启动＋绑定。这件使用不扣件，行同步帧
// V2/1{BindStatus=1} 必须发、排在读条帧之前——缺了它客户端行还是 0，下次右键照弹
// 确认窗。拾取 / 装备绑定的件不在使用时绑；已绑的件再受理不重发。
func TestUseBindYufengAccepted(t *testing.T) {
	s, pl := bindUseFixture(t)
	st := &pl.roleState
	st.BagItems = []rolestate.BagItem{
		{Slot: 1, ConfigID: "yufeng_use", ItemType: 2155, ViewID: 1, Amount: 1, MaxAmount: 1, Seq: 1},
		{Slot: 2, ConfigID: "yufeng_pickup", ItemType: 2155, ViewID: 1, Amount: 1, MaxAmount: 1, Seq: 2},
		{Slot: 3, ConfigID: "yufeng_equip", ItemType: 2155, ViewID: 1, Amount: 1, MaxAmount: 1, Seq: 3},
	}
	take := captureSents(t)
	s.dispatchCustom(pl, useMsg(2, 1, 1))
	assertJM(t, take(), "V2/1{BindStatus=1} | "+yufengReadText())
	if row := st.BagItems[0]; row.Bind != 1 || row.Amount != 1 {
		t.Fatalf("受理后应绑定且不扣件: %+v", row)
	}
	if st.YufengValidUntil == 0 {
		t.Fatal("受理应启动按天有效期")
	}
	// 读条进行中再点：静默。
	s.dispatchCustom(pl, useMsg(2, 1, 1))
	if got := take(); len(got) != 0 {
		t.Fatalf("读条进行中应零应答: %v", jmText(t, got))
	}
	// 拾取绑定 / 装备绑定的件：照常受理，但不绑、没有同步帧。
	pl.yufeng = yufengFlow{}
	s.dispatchCustom(pl, useMsg(2, 2, 1))
	assertJM(t, take(), yufengReadText())
	pl.yufeng = yufengFlow{}
	s.dispatchCustom(pl, useMsg(2, 3, 1))
	assertJM(t, take(), yufengReadText())
	if st.BagItems[1].Bind != 0 || st.BagItems[2].Bind != 0 {
		t.Fatalf("拾取 / 装备绑定件不该在使用时绑: %+v", st.BagItems[1:])
	}
	// 已绑的件再受理（幂等）：不重发同步帧。
	pl.yufeng = yufengFlow{}
	s.dispatchCustom(pl, useMsg(2, 1, 1))
	assertJM(t, take(), yufengReadText())
	if st.BagItems[0].Bind != 1 {
		t.Fatalf("再受理后 Bind = %d, want 1", st.BagItems[0].Bind)
	}
}

// 被拦下的使用不绑：战斗中只回 m1[2,11607]；有效期已过的死件扣件拒绝。
func TestUseBindYufengRejected(t *testing.T) {
	s, pl := bindUseFixture(t)
	st := &pl.roleState
	st.BagItems = []rolestate.BagItem{
		{Slot: 1, ConfigID: "yufeng_use", ItemType: 2155, ViewID: 1, Amount: 1, MaxAmount: 1, Seq: 1},
	}
	take := captureSents(t)
	pl.combat.mu.Lock()
	pl.combat.calmAt = combatNow().Add(time.Minute)
	pl.combat.mu.Unlock()
	s.dispatchCustom(pl, useMsg(2, 1, 1))
	assertJM(t, take(), "m1(i:2,s:11607)")
	if row := st.BagItems[0]; row.Bind != 0 || row.Amount != 1 {
		t.Fatalf("战斗中被拒的使用不该绑、不该扣: %+v", row)
	}
	pl.combat.mu.Lock()
	pl.combat.calmAt = time.Time{}
	pl.combat.mu.Unlock()
	// 有效期已过：扣件、拒绝，件都没了无所谓绑。
	st.YufengValidUntil = 1
	s.dispatchCustom(pl, useMsg(2, 1, 1))
	assertJM(t, take(), "bag- | bag-")
	if len(st.BagItems) != 0 || st.YufengValidUntil != 0 {
		t.Fatalf("过期死件应被扣掉: %+v until=%d", st.BagItems, st.YufengValidUntil)
	}
}

// ---- 新坐骑（扣件）----

// 使用绑定的坐骑道具（雪鹿 / 高跷…逻辑包 41）：右键只弹 m240 确认窗不绑（取消就
// 不绑）；266[1] 激活才绑，同步帧排在扣件帧之前。
func TestUseBindMountActivation(t *testing.T) {
	s, pl := bindUseFixture(t)
	st := &pl.roleState
	st.BagItems = []rolestate.BagItem{
		{Slot: 13, ConfigID: "mount_use", ItemType: 200, ViewID: 1, Amount: 1, MaxAmount: 1, Seq: 1},
	}
	take := captureSents(t)
	s.dispatchCustom(pl, useMsg(2, 13, 1))
	assertJM(t, take(), "m240(i:1,i:9513,i:7)")
	if row := st.BagItems[0]; row.Bind != 0 {
		t.Fatalf("右键只弹确认窗，确认前不该绑: %+v", row)
	}
	s.dispatchCustom(pl, rideMsg(266, customInt(1)))
	assertJMPrefix(t, take(), fmt.Sprintf("rec+[1/1 %d 行0] | m1(i:2,s:%s,s:new_MOUNT_6_009,i:7) | V2/13{BindStatus=1} | bag-",
		entergen.RecordNewRide, rideTipGained))
	if len(st.BagItems) != 0 {
		t.Fatalf("激活后道具应被消耗: %+v", st.BagItems)
	}
}

// 使用绑定的钥匙开宝箱：扣 1 把，余量行的 0x18 自带 BindStatus=1。
func TestUseBindMountChestKey(t *testing.T) {
	s, pl := bindUseFixture(t)
	st := &pl.roleState
	st.BagItems = []rolestate.BagItem{
		{Slot: 7, ConfigID: "key_wheel", ItemType: 1200, ViewID: 1, Amount: 2, MaxAmount: 9, Seq: 1},
	}
	take := captureSents(t)
	s.dispatchCustom(pl, rideMsg(266, customInt(3), customInt(9568)))
	got := take()
	assertJMPrefix(t, got, fmt.Sprintf("rec+[1/1 %d 行0] | m1(i:2,s:%s,s:new_MOUNT_9_001,i:30) | V2/7{BindStatus=1} | bag- | row2/7 | bag-",
		entergen.RecordNewRide, rideTipGained))
	if row := st.BagItems[0]; row.Amount != 1 || row.Bind != 1 {
		t.Fatalf("开箱后应扣 1 把且已绑: %+v", row)
	}
	if value, ok := sentBindStatus(t, got, "key_wheel"); !ok || value != 1 {
		t.Errorf("余量行帧 BindStatus = %d,%t, want 1", value, ok)
	}
}

// ---- 通用效果面（扣件）----

// 使用绑定的堆叠件走通用效果面（瞬时使用的钱袋）：受理即绑，效果帧 → 同步帧 → 扣件帧，
// 余量行 0x18 自带 BindStatus=1；已绑之后再用不重发；最后一件删行。
func TestUseBindGenericConsume(t *testing.T) {
	s, pl := bindUseFixture(t)
	st := &pl.roleState
	st.BagItems = []rolestate.BagItem{
		{Slot: 5, ConfigID: "bag_use", ItemType: 37, ViewID: 1, Amount: 3, MaxAmount: 9, Seq: 1},
	}
	take := captureSents(t)
	s.dispatchCustom(pl, useMsg(2, 5, 1))
	got := take()
	assertJMPrefix(t, got, "P[1/1]{CapitalType1=500} | V2/5{BindStatus=1} | bag- | row2/5 | bag-")
	if row := st.BagItems[0]; row.Amount != 2 || row.Bind != 1 {
		t.Fatalf("受理后应扣 1 件且已绑: %+v", row)
	}
	if value, ok := sentBindStatus(t, got, "bag_use"); !ok || value != 1 {
		t.Errorf("余量行帧 BindStatus = %d,%t, want 1", value, ok)
	}
	s.dispatchCustom(pl, useMsg(2, 5, 1))
	if got := take(); len(jmText(t, got)) == 0 || jmText(t, got)[0] != "P[1/1]{CapitalType1=1000}" {
		t.Fatalf("已绑的件再用不该重发同步帧: %v", jmText(t, got))
	}
	s.dispatchCustom(pl, useMsg(2, 5, 1))
	assertJM(t, take(), "P[1/1]{CapitalType1=1500} | bag- | bag-")
	if len(st.BagItems) != 0 {
		t.Fatalf("最后一件用完应删行: %+v", st.BagItems)
	}
}

// ---- 真实目录 ----

// 真实目录里使用绑定（BindType=3）落在逻辑包 41 / 43 / 84 / 86：御风道具
// ride_windrunner_001 与御风神水（永久）在其上；御风神水（N天）/ 金乌丹是逻辑包 2＝
// 拾取绑定（发放时就绑，使用不弹窗）。
func TestBindTypeOfUseBoundItems(t *testing.T) {
	s := newNpcTestServer(t)
	if s.itemCatalogOf() == nil {
		t.Skip("数据根没有物品目录")
	}
	for id, want := range map[string]int{
		"ride_windrunner_001":       bindTypeUse,
		"ride_huodong_forever_2020": bindTypeUse,
		"ride_windrunner_003":       bindTypePickup,
		"ride_windrunner_jinwu001":  bindTypePickup,
		"MOUNT_6_009_yj":            bindTypeUse,
		"box_item_zhanling_dy_001":  bindTypeUse,
	} {
		if got := s.bindTypeOf(id); got != want {
			t.Errorf("%s 绑定类型 = %d, want %d", id, got, want)
		}
	}
}

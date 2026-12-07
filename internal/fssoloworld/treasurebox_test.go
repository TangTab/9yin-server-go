package fssoloworld

// treasurebox_test.go 「未辨识的宝物」箱 → 开出成品链：兑换给的 treasure_hht_N 是
// BoxItem（ItemType 2102），入包不掷词条；C2S 31 开箱走 itembox 配置包，开出的
// treasure_31xxx 入箱即烙词条（拾取入包时带着走，与 grantBagItem 同口径）。

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/treasure"
)

// treasureBoxProduct 微型物品构建产物：火浣台、未辨识翡翠箱（瞬时）、开出的成品。
func treasureBoxProduct(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("path_config.xml", `<Object><Property ID="1" Type="ItemUse" Path="ItemUse.xml"/></Object>`)
	write("ItemUse.xml", `<Object>
		<Property ID="gn_Procon_001" script="ToolItem" ItemType="1150" ViewID="1" Name="属性转换道具" MaxAmount="1000" FuncPack="2"/>
		<Property ID="treasure_hht_4" script="BoxItem" ItemType="2102" ViewID="1" Name="翡翠墨玉璜" MaxAmount="1" FuncPack="2" DropID="treasure_hht_4"/>
		<Property ID="treasure_31111" script="Equipment" ItemType="146" EquipType="Treasure" ViewID="2" Name="翡翠墨玉璜" MaxAmount="1" Level="64"/>
	</Object>`)
	write("item_func_static.xml", `<Object><Property ID="2"/></Object>`)
	t.Setenv("NINEYIN_ITEM_XML", dir)
	resetItemCatalog()
	// 类树须带齐必挂族（缺一族整套预检回落数据形态判定）——与 boxProduct 同一棵。
	withLogicTree(t, `<logicclass>
	<class id="item" type="TYPE_ITEM">
		<class id="LearnBook"><class id="SkillBook"/></class>
		<class id="CapitalItem"/>
		<class id="BagExpand"><class id="Bag"/></class>
		<class id="Box"><class id="BoxItem"/><class id="CompensateItem"/></class>
	</class>
</logicclass>`)
}

func TestTreasureIsNotBox(t *testing.T) {
	if treasure.IsTreasure("treasure_hht_4", "", 2102) || treasure.IsTreasure("treasure_hht_4", "Treasure", 2103) {
		t.Fatal("未辨识的宝物箱不应算宝物")
	}
	if !treasure.IsTreasure("treasure_abc", "", 0) || !treasure.IsTreasure("x", "Treasure", 0) || !treasure.IsTreasure("x", "", 146) {
		t.Fatal("宝物判定漂移")
	}
}

func TestTreasureBoxOpensIntoStampedTreasure(t *testing.T) {
	t.Setenv("NINEYIN_DATA_ROOT", writeTreasureHostTree(t))
	treasureBoxProduct(t)
	resetEquipCatalog()
	resetTreasureTables()
	resetTreasureEntryTables()
	t.Cleanup(func() { resetEquipCatalog(); resetTreasureTables(); resetTreasureEntryTables() })
	withBoxTable(t, `<ItemBoxes><Package id="treasure_hht_4"><Item id="treasure_31111" min="1" max="1" weight="1"/></Package></ItemBoxes>`)
	f := newItemUseFixture(t)
	pl := f.pl
	// 兑换 / GM 给的是未辨识箱：不掷词条。
	if _, _, err := f.s.grantBagItem(pl, "treasure_hht_4", 1, 1); err != nil {
		t.Fatal(err)
	}
	box := treasureRowOf(pl, "treasure_hht_4")
	if box == nil || box.Treasure != nil {
		t.Fatalf("未辨识的宝物是箱，不应掷词条: %+v", box)
	}
	if box.ItemType != treasure.ItemTypeGivenBoxItem || box.ViewID != 1 {
		t.Fatalf("箱行形态异常: %+v", box)
	}
	// 右键开箱（C2S 31，视图取线视图号）。给法是官服两段式（itemboxopen.go）：开出的成品
	// 先在掉落箱视图里、入箱即烙好词条，拾取才入包、拾空才扣箱。
	f.s.dispatchCustom(pl, useMsg(int32(entergen.BagViewOf(box.ViewID)), int32(box.Slot), 1))
	f.take()
	if bagCountOf(pl, "treasure_hht_4") != 1 || pl.openLoot == nil {
		t.Fatalf("开箱后箱子应还在（拾空才扣）、成品应在掉落箱里: bag=%+v open=%v", pl.roleState.BagItems, pl.openLoot)
	}
	f.s.dispatchCustom(pl, pickMsg(1))
	f.take()
	if bagCountOf(pl, "treasure_hht_4") != 0 || pl.openLoot != nil {
		t.Fatalf("拾空后箱应已消耗: bag=%+v", pl.roleState.BagItems)
	}
	got := treasureRowOf(pl, "treasure_31111")
	if got == nil {
		t.Fatal("开箱应开出成品")
	}
	if got.Treasure == nil || len(got.Treasure.RandomProps) == 0 || len(got.Treasure.RandomSkills) == 0 {
		t.Fatalf("开出的宝物应入包即掷词条: %+v", got)
	}
	if got.ViewID != 2 || got.EquipType != "Treasure" {
		t.Fatalf("成品应落装备页并带 EquipType: %+v", got)
	}
}

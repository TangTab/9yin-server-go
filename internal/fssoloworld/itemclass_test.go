package fssoloworld

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/logicclass"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// withLogicTree 换掉进程级类树并重建使用预检处理表（测试缝）。战斗类判据在
// npcfeed（IsCombatScript）里另有一份类树来源，一并换，两边看同一棵树。
func withLogicTree(t *testing.T, xml string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "logic_class.xml")
	if err := os.WriteFile(path, []byte(xml), 0o644); err != nil {
		t.Fatal(err)
	}
	tree, err := logicclass.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	of := func() *logicclass.Tree { return tree }
	old := logicTreeOf
	logicTreeOf = of
	restoreFeed := npcfeed.SetLogicTreeOf(of)
	resetItemUseRegistry()
	t.Cleanup(func() {
		logicTreeOf = old
		restoreFeed()
		resetItemUseRegistry()
	})
}

// withoutLogicTree 两边的类树都置空（类树缺席的回落路径）。
func withoutLogicTree(t *testing.T) {
	t.Helper()
	none := func() *logicclass.Tree { return nil }
	old := logicTreeOf
	logicTreeOf = none
	restoreFeed := npcfeed.SetLogicTreeOf(none)
	t.Cleanup(func() {
		logicTreeOf = old
		restoreFeed()
	})
}

// 钱袋族的分派：同一个 script（SilverNote），在仓内类树里未登记 → 按数据形态
// 回落（不是 CapitalItem 字面量 → 拒收）；换一棵把它挂在 CapitalItem 族下的
// 类树 → 族上的预检生效，不改代码就入账。
func TestItemUseDispatchByFamily(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("path_config.xml", `<Object><Property ID="1" Type="ItemUse" Path="ItemUse.xml"/></Object>`)
	write("ItemUse.xml", `<Object>
	<Property ID="silver_note" script="SilverNote" ItemType="37" ViewID="1" Name="银票" FuncPack="2" CapitalType="1" CapitalValue="300"/>
	<Property ID="box_x" script="BoxItem" ItemType="2102" ViewID="1" Name="礼盒" FuncPack="2" DropID="drop_x"/>
</Object>`)
	write("item_func_static.xml", `<Object><Property ID="2"/></Object>`)
	t.Setenv("NINEYIN_ITEM_XML", dir)
	resetItemCatalog()

	f := newItemUseFixture(t)
	st := &f.pl.roleState
	st.BagItems = []rolestate.BagItem{{Slot: 3, ConfigID: "silver_note", ItemType: 37, ViewID: 1, Amount: 1, Seq: 1}}

	// 仓内类树：SilverNote 未登记 → 数据形态回落 → 拒收。
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	if frames := f.take(); len(frames) != 0 || st.Money != 0 || len(st.BagItems) != 1 {
		t.Fatalf("未登记类应按数据形态拒收：frames=%d money=%d bag=%d", len(frames), st.Money, len(st.BagItems))
	}

	// 挂到 CapitalItem 族下：族上的预检生效（瞬时使用＝入账帧 + 扣件对）。
	withLogicTree(t, `<logicclass>
	<class id="item" type="TYPE_ITEM">
		<class id="CapitalItem" desc="货币">
			<class id="SilverNote" desc="银票"/>
		</class>
		<class id="Box" desc="礼盒"><class id="BoxItem"/></class>
		<class id="BagExpand" desc="扩容"><class id="Bag"/></class>
		<class id="LearnBook" desc="书"><class id="SkillPage"/></class>
	</class>
</logicclass>`)
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	frames := f.take()
	if st.Money != 300 || len(st.BagItems) != 0 {
		t.Fatalf("族上挂的预检应入账：money=%d bag=%+v", st.Money, st.BagItems)
	}
	if len(frames) != 3 {
		t.Fatalf("瞬时钱袋应 3 帧（入账 + 扣件对），得 %d: % x", len(frames), frames)
	}

	// 礼盒族挂了开包预检（itembox.go）：drop_x 缺包走兜底阶梯，开出的药不在本
	// 夹具目录里 → 全部不可发 → 拒收，不回落。
	st.BagItems = []rolestate.BagItem{{Slot: 3, ConfigID: "box_x", ItemType: 2102, ViewID: 1, Amount: 1, Seq: 2}}
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	if frames := f.take(); len(frames) != 0 || len(st.BagItems) != 1 {
		t.Fatalf("开出物全不在目录的礼盒应拒收：frames=%d bag=%d", len(frames), len(st.BagItems))
	}
}

// 类树缺族：预检处理表不半套生效——已登记的钱袋也整套回落数据形态判定
// （原来会被当成「族上没挂」拒收）。
func TestItemUseFallsBackWhenTreeLacksFamily(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"path_config.xml":      `<Object><Property ID="1" Type="ItemUse" Path="ItemUse.xml"/></Object>`,
		"ItemUse.xml":          `<Object><Property ID="money_bag" script="CapitalItem" ItemType="37" ViewID="1" Name="钱袋" FuncPack="2" CapitalType="1" CapitalValue="500"/></Object>`,
		"item_func_static.xml": `<Object><Property ID="2"/></Object>`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("NINEYIN_ITEM_XML", dir)
	resetItemCatalog()

	// 类树里有 CapitalItem / SkillBook 这两个类，却没有要挂的 LearnBook 族。
	withLogicTree(t, `<logicclass>
	<class id="item" type="TYPE_ITEM">
		<class id="CapitalItem"/>
		<class id="Book"><class id="SkillBook"/></class>
		<class id="BagExpand"><class id="Bag"/></class>
	</class>
</logicclass>`)
	if itemUseRegistry() != nil {
		t.Fatal("类树缺族时处理表不该生效")
	}
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	st.BagItems = []rolestate.BagItem{{Slot: 3, ConfigID: "money_bag", ItemType: 37, ViewID: 1, Amount: 1, Seq: 1}}
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	if frames := f.take(); st.Money != 500 || len(frames) != 3 {
		t.Fatalf("缺族应回落数据形态判定（钱袋入账 3 帧）：money=%d frames=%d", st.Money, len(frames))
	}
}

// NPC 战斗类：类树在就按 AttackNpc 族（含 BossNpc、不分大小写）；类树缺席按
// 原两个字面量回落。
func TestCombatClassByTree(t *testing.T) {
	withLogicTree(t, `<logicclass>
	<class id="npc" type="TYPE_NPC">
		<class id="AttackNpc"><class id="BossNpc"/></class>
		<class id="GuardTreasureNpc"/>
	</class>
</logicclass>`)
	for script, want := range map[string]bool{
		"AttackNpc": true, "BossNpc": true, "bossnpc": true, " attacknpc ": true,
		"GuardTreasureNpc": false, "CommonNpc": false,
	} {
		if got := combatClass(script); got != want {
			t.Errorf("combatClass(%q) = %v，期望 %v", script, got, want)
		}
	}
	withoutLogicTree(t)
	for script, want := range map[string]bool{"attacknpc": true, "BOSSNPC": true, "GuardTreasureNpc": false} {
		if got := combatClass(script); got != want {
			t.Errorf("类树缺席 combatClass(%q) = %v，期望 %v", script, got, want)
		}
	}
	if got := classPath("AttackNpc"); got != "AttackNpc" {
		t.Errorf("类树缺席 classPath = %q", got)
	}

	// 类树在、但缺 AttackNpc 这个族：按原字面量回落（不能让整族 NPC 不可攻击）。
	withLogicTree(t, `<logicclass><class id="npc" type="TYPE_NPC"><class id="CommonNpc"/></class></logicclass>`)
	for script, want := range map[string]bool{"attacknpc": true, "BOSSNPC": true, "AttackNpc": true, "GuardTreasureNpc": false} {
		if got := combatClass(script); got != want {
			t.Errorf("类树缺 AttackNpc 族 combatClass(%q) = %v，期望 %v", script, got, want)
		}
	}
}

// 仓内类树：数据上与 AttackNpc / BossNpc 同签名的类已并入战斗族；数据说不该
// 并的（宠物：混着仓库 / 商店服务行且半数不可攻击；火炮：无 AI 模板）不在。
func TestCombatClassRepoTree(t *testing.T) {
	for script, want := range map[string]bool{
		"AttackNpc": true, "BossNpc": true,
		"NewWorldBossNpc": true, "GuardTreasureNpc": true, "QianJiuWarNpc": true, "SuperBookFacultyNpc": true,
		"PlayActNpc": true, "TransBookDiscipleNpc": true, "AvatarNpc": true, "RidingBattleArcherNpc": true,
		"PetNpc": false, "DriveNpc": false, "CommonNpc": false, "ConvoyNpc": false, "EventNpc": false,
	} {
		if got := combatClass(script); got != want {
			t.Errorf("仓内类树 combatClass(%q) = %v，期望 %v", script, got, want)
		}
	}
}

package fssoloworld

// itembox_test.go 礼盒 / 补偿包开包发物：箱内容对照（固定全发、优先于
// DropID）、权重包 roll、缺包兜底、CompensateItem 逐 ref roll 与合并、拒收面
// （无引用 / 开出物全不在目录 / 兜底空表 / 背包放不下整单）、部分不可发跳过、
// 箱子自身的条目跳过；以及真实构建产物上的冒烟（产物缺席跳过）。

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/itembox"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// 微型构建产物：三件可发物 + 各形态的箱。FuncPack 1 = 读条 1000ms，2 = 瞬时。
func boxProduct(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("path_config.xml", `<Object><Property ID="1" Type="ItemUse" Path="ItemUse.xml"/></Object>`)
	write("ItemUse.xml", `<Object>
	<Property ID="gift_a" script="ToolItem" ItemType="1200" ViewID="1" Name="物品甲" MaxAmount="10" FuncPack="2"/>
	<Property ID="gift_b" script="ToolItem" ItemType="1200" ViewID="1" Name="物品乙" MaxAmount="1" FuncPack="2"/>
	<Property ID="gift_c" script="ToolItem" ItemType="1200" ViewID="1" Name="物品丙" MaxAmount="99" FuncPack="2"/>
	<Property ID="gift_d" script="ToolItem" ItemType="1200" ViewID="4" Name="物品丁" MaxAmount="10" FuncPack="2"/>
	<Property ID="box_fixed" script="BoxItem" ItemType="2102" ViewID="1" Name="固定箱" MaxAmount="1" FuncPack="1"/>
	<Property ID="box_both" script="BoxItem" ItemType="2102" ViewID="1" Name="对照优先箱" MaxAmount="1" FuncPack="1" DropID="pack_a"/>
	<Property ID="box_pack" script="BoxItem" ItemType="2102" ViewID="1" Name="权重包箱" MaxAmount="1" FuncPack="1" DropID="pack_a"/>
	<Property ID="box_pack_nowait" script="BoxItem" ItemType="2102" ViewID="1" Name="瞬时权重包箱" MaxAmount="1" FuncPack="2" DropID="pack_a"/>
	<Property ID="box_missing" script="BoxItem" ItemType="2102" ViewID="1" Name="缺包箱" MaxAmount="1" FuncPack="1" DropID="pack_none"/>
	<Property ID="comp_box" script="CompensateItem" ItemType="2000" ViewID="1" Name="补偿包" MaxAmount="1" FuncPack="1" CompensateItemRec="1,pack_a;2,pack_b"/>
	<Property ID="comp_dup" script="CompensateItem" ItemType="2000" ViewID="1" Name="重复引用补偿包" MaxAmount="1" FuncPack="1" CompensateItemRec="1,pack_a;2, pack_a"/>
	<Property ID="box_bare" script="BoxItem" ItemType="2102" ViewID="1" Name="无引用箱" MaxAmount="1" FuncPack="1"/>
	<Property ID="box_unknown" script="BoxItem" ItemType="2102" ViewID="1" Name="全未知箱" MaxAmount="1" FuncPack="1"/>
	<Property ID="box_partial" script="BoxItem" ItemType="2102" ViewID="1" Name="部分未知箱" MaxAmount="1" FuncPack="1"/>
	<Property ID="box_bulk" script="BoxItem" ItemType="2102" ViewID="1" Name="大额箱" MaxAmount="1" FuncPack="1"/>
	<Property ID="box_special" script="BoxItem" ItemType="2102" ViewID="1" Name="混装箱" MaxAmount="1" FuncPack="2"/>
	<Property ID="box_special_wait" script="BoxItem" ItemType="2102" ViewID="1" Name="带读条的混装箱" MaxAmount="1" FuncPack="1"/>
	<Property ID="box_vip_only" script="BoxItem" ItemType="2102" ViewID="1" Name="纯特殊行箱" MaxAmount="1" FuncPack="2"/>
	<Property ID="box_gate" script="BoxItem" ItemType="2102" ViewID="1" Name="非名俊箱" MaxAmount="1" FuncPack="1" UseCondition="18800"/>
</Object>`)
	write("item_func_static.xml", `<Object><Property ID="1" PrepareTime="1000"/><Property ID="2"/></Object>`)
	t.Setenv("NINEYIN_ITEM_XML", dir)
	// 本文件钉的是「整单直接入包」口径（NINEYIN_BOX_OPEN=direct）；缺省的官服两段式
	//（掉落箱视图 + m380 逐格拾取）在 itemboxopen_test.go。
	t.Setenv("NINEYIN_BOX_OPEN", "direct")
	resetItemCatalog()
	withLogicTree(t, boxTestLogicTree)
}

// boxTestLogicTree 微型类树：物品使用预检按逻辑类挂载要的几个族齐全（缺族会整套
// 回落数据形态判定）。
const boxTestLogicTree = `<logicclass>
	<class id="item" type="TYPE_ITEM">
		<class id="LearnBook"><class id="SkillBook"/></class>
		<class id="CapitalItem"/>
		<class id="BagExpand"><class id="Bag"/></class>
		<class id="Box"><class id="BoxItem"/><class id="CompensateItem"/></class>
	</class>
</logicclass>`

const boxTestTable = `<ItemBoxes>
  <Box id="box_fixed"><Item id="gift_a" amount="2"/><Item id="gift_b" amount="1"/></Box>
  <Box id="box_both"><Item id="gift_a" amount="1"/></Box>
  <Box id="box_unknown"><Item id="ghost" amount="1"/></Box>
  <Box id="box_partial"><Item id="gift_a" amount="2"/><Item id="ghost" amount="1"/></Box>
  <Box id="box_bulk"><Item id="gift_c" amount="150"/><Item id="gift_c" amount="100"/><Item id="gift_d" amount="5"/></Box>
  <Box id="box_special"><Item id="gift_a" amount="1"/><Special kind="vip" amount="30"/><Special kind="money" amount="500"/><Special kind="faculty" amount="2000000"/></Box>
  <Box id="box_special_wait"><Item id="gift_a" amount="1"/><Special kind="vip" amount="30"/><Special kind="money" amount="500"/><Special kind="faculty" amount="2000000"/></Box>
  <Box id="box_vip_only"><Special kind="vip" amount="7"/></Box>
  <Package id="pack_a"><Item id="gift_a" min="1" max="1" weight="1"/><Item id="gift_b" min="2" max="3" weight="3"/></Package>
  <Package id="pack_b"><Item id="gift_a" min="1" max="1" weight="1"/><Item id="ghost" min="1" max="1" weight="1"/></Package>
  <Fallback><Item id="gift_c" min="1" max="2" weight="1"/></Fallback>
</ItemBoxes>`

// withBoxTable 换入微型配置表（测试缝）。
func withBoxTable(t *testing.T, xml string) {
	t.Helper()
	table, err := itembox.Parse([]byte(xml))
	if err != nil {
		t.Fatal(err)
	}
	old := itemBoxTable
	itemBoxTable = func() (*itembox.Table, error) { return table, nil }
	t.Cleanup(func() { itemBoxTable = old })
}

// withBoxTableError 让配置缝报错（缺档 / 解不动；没有内置回落）。
func withBoxTableError(t *testing.T, err error) {
	t.Helper()
	old := itemBoxTable
	itemBoxTable = func() (*itembox.Table, error) { return nil, err }
	t.Cleanup(func() { itemBoxTable = old })
}

// withBoxRoll 桩开包掷点（按序取值，用尽回 0.5）；返回调用计数。
func withBoxRoll(t *testing.T, values ...float64) *int {
	t.Helper()
	calls := 0
	index := 0
	old := boxRoll
	boxRoll = func() float64 {
		value := 0.5
		if index < len(values) {
			value = values[index]
		}
		index++
		calls++
		return value
	}
	t.Cleanup(func() { boxRoll = old })
	return &calls
}

// seedBag 背包放一件箱（slot 3）；fill 是分类页 1 上占位的行数。
func seedBag(st *rolestate.RoleState, configID string, fill int) {
	st.BagItems = nil
	for i := 1; i <= fill; i++ {
		slot := i
		if slot >= 3 {
			slot++
		}
		st.BagItems = append(st.BagItems, rolestate.BagItem{Slot: slot, ConfigID: "filler", ItemType: 1200, ViewID: 1, Amount: 1, MaxAmount: 1, Seq: int64(slot)})
	}
	st.BagItems = append(st.BagItems, rolestate.BagItem{Slot: 3, ConfigID: configID, ItemType: 2102, ViewID: 1, Amount: 1, MaxAmount: 1, Seq: 100})
}

// amounts 背包里各物品的数量（同物品多行相加）。
func amounts(st *rolestate.RoleState) map[string]int {
	out := map[string]int{}
	for _, row := range st.BagItems {
		out[row.ConfigID] += row.Amount
	}
	return out
}

// assertOpcodes 帧序按操作码核对（两位十六进制一帧）。
func assertOpcodes(t *testing.T, frames [][]byte, want string) {
	t.Helper()
	var got strings.Builder
	for _, frame := range frames {
		fmt.Fprintf(&got, "%02x", frame[0])
	}
	if got.String() != want {
		t.Fatalf("帧序异常: 得 %s 期望 %s（%d 帧）", got.String(), want, len(frames))
	}
}

// 固定清单箱：全发、不掷点；受理 = 读条流 + 行锁（读完才落定：入包在读条结束段）；结束
// = m26 → 清态 → 解锁 → 入包行帧 → 扣件对。
func TestUseItemBoxFixedContents(t *testing.T) {
	boxProduct(t)
	withBoxTable(t, boxTestTable)
	rolls := withBoxRoll(t)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	seedBag(st, "box_fixed", 0)

	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	assertOpcodes(t, f.take(), "1e1010")
	if !f.busy() {
		t.Fatal("读条箱应进入读条态")
	}
	if got := amounts(st); got["box_fixed"] != 1 || len(got) != 1 {
		t.Fatalf("受理时不应落定（读完才落定）: %v", got)
	}
	f.finish(t)
	frames := f.take()
	assertOpcodes(t, frames, "1e1010"+"191819"+"191819"+"1919")
	if !frameContains(frames[4:5], []byte("gift_a")) || !frameContains(frames[7:8], []byte("gift_b")) {
		t.Fatalf("入包行帧应携物品 ID: % x", frames)
	}
	if string(frames[9]) != string(mustHex(t, "1902000300")) || string(frames[10]) != string(mustHex(t, "19ae000300")) {
		t.Fatalf("扣件删行对异常: %x %x", frames[9], frames[10])
	}
	if *rolls != 0 {
		t.Fatalf("固定清单不应掷点: %d", *rolls)
	}
	if got := amounts(st); len(got) != 2 || got["gift_a"] != 2 || got["gift_b"] != 1 {
		t.Fatalf("开包后背包异常: %v", got)
	}
}

// 箱内容对照优先于 DropID：有对照就按对照发，不碰权重包。
func TestUseItemBoxContentsBeatsDropPack(t *testing.T) {
	boxProduct(t)
	withBoxTable(t, boxTestTable)
	rolls := withBoxRoll(t, 0.99, 0)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	seedBag(st, "box_both", 0)
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	f.finish(t)
	f.take()
	if got := amounts(st); got["gift_a"] != 1 || len(got) != 1 {
		t.Fatalf("应只发对照清单: %v", got)
	}
	if *rolls != 0 {
		t.Fatalf("对照命中不应掷点: %d", *rolls)
	}
}

// 带读条的箱读完才入包：读条期间背包被别的东西占满 → 读条结束时复核容量，放不下＝作废
// （只有收尾三帧，不部分发放、不扣箱）。
func TestUseItemBoxReadBarCapacityRecheck(t *testing.T) {
	boxProduct(t)
	withBoxTable(t, boxTestTable)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	seedBag(st, "box_fixed", 86) // 87 行，箱的开出物占 2 格：受理时放得下
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	assertOpcodes(t, f.take(), "1e1010")
	if !f.busy() {
		t.Fatal("读条箱应进入读条态")
	}
	// 读条期间别的物品进了包（拾取 / 任务奖励）：只剩 1 个空位。
	for _, slot := range []int{88, 89} {
		st.BagItems = append(st.BagItems, rolestate.BagItem{Slot: slot, ConfigID: "filler", ItemType: 1200, ViewID: 1,
			Amount: 1, MaxAmount: 1, Seq: int64(slot)})
	}
	f.finish(t)
	assertOpcodes(t, f.take(), "1e1010")
	if got := amounts(st); got["box_fixed"] != 1 || got["gift_a"] != 0 || got["gift_b"] != 0 || got["filler"] != 88 || f.busy() {
		t.Fatalf("读条期间放不下了应作废（不开包、不扣箱）: %v busy=%t", got, f.busy())
	}
	// 腾出格子后重新右键：照常读完入包。
	st.BagItems = st.BagItems[:len(st.BagItems)-2]
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	assertOpcodes(t, f.take(), "1e1010")
	f.finish(t)
	assertOpcodes(t, f.take(), "1e1010"+"191819"+"191819"+"1919")
	if got := amounts(st); got["box_fixed"] != 0 || got["gift_a"] != 2 || got["gift_b"] != 1 || f.busy() {
		t.Fatalf("腾出格子后应正常开包扣箱: %v busy=%t", got, f.busy())
	}
}

// 权重包：第 1 掷选条目、第 2 掷定数量（pack_a：gift_a 1..1 w1 / gift_b 2..3
// w3）。掷点在预检（受理）时就定了；带读条的箱读完才入包（入包帧在读条结束段）；瞬时箱
// （功能包无 PrepareTime）无读条流，入包帧 + 扣件对即发。
func TestUseItemBoxWeightedPack(t *testing.T) {
	boxProduct(t)
	withBoxTable(t, boxTestTable)
	rolls := withBoxRoll(t, 0, 0.99, 0.5)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	seedBag(st, "box_pack", 0)
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	assertOpcodes(t, f.take(), "1e1010")
	if got := amounts(st); got["box_pack"] != 1 || len(got) != 1 || *rolls != 1 {
		t.Fatalf("受理时只掷点定内容、不应入包: %v rolls=%d", got, *rolls)
	}
	f.finish(t)
	assertOpcodes(t, f.take(), "1e1010"+"191819"+"1919")
	if got := amounts(st); got["gift_a"] != 1 || len(got) != 1 {
		t.Fatalf("r=0 应抽到 gift_a×1: %v", got)
	}

	seedBag(st, "box_pack_nowait", 0)
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	if f.busy() {
		t.Fatal("瞬时箱不应进读条态")
	}
	assertOpcodes(t, f.take(), "191819"+"191819"+"191819"+"1919") // gift_b 不可堆叠 ×3 → 三行
	if got := amounts(st); got["gift_b"] != 3 || len(got) != 1 {
		t.Fatalf("r=0.99 应抽到 gift_b×3（2+int(0.5×2)）: %v", got)
	}
	if *rolls != 3 {
		t.Fatalf("两次开包应掷 1+2 次（区间宽 1 不掷第 2 次）: %d", *rolls)
	}
}

// 缺包 → 兜底阶梯；兜底空表 → 拒收不扣件。
func TestUseItemBoxMissingPackFallsBack(t *testing.T) {
	boxProduct(t)
	withBoxTable(t, boxTestTable)
	rolls := withBoxRoll(t, 0.5, 0.9)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	seedBag(st, "box_missing", 0)
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	f.finish(t)
	f.take()
	if got := amounts(st); got["gift_c"] != 2 || len(got) != 1 {
		t.Fatalf("缺包应走兜底 gift_c×2: %v", got)
	}
	if *rolls != 2 {
		t.Fatalf("兜底应掷 2 次: %d", *rolls)
	}

	withBoxTable(t, `<ItemBoxes><Package id="pack_x"><Item id="gift_a" min="1" max="1" weight="1"/></Package></ItemBoxes>`)
	seedBag(st, "box_missing", 0)
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	if frames := f.take(); len(frames) != 0 || f.busy() || amounts(st)["box_missing"] != 1 {
		t.Fatalf("兜底空表应拒收不扣件: frames=%d busy=%t bag=%v", len(frames), f.busy(), amounts(st))
	}
}

// CompensateItem：每个 ref 各 roll 一次，同物品合并；重复 ref 只 roll 一次。
func TestUseItemCompensateRollsEachRef(t *testing.T) {
	boxProduct(t)
	withBoxTable(t, boxTestTable)
	// pack_a 抽 gift_b×2（r=0.99, 0），pack_b 抽 gift_a×1（r=0，区间宽 1 不掷第 2 次）。
	rolls := withBoxRoll(t, 0.99, 0, 0)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	seedBag(st, "comp_box", 0)
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	f.finish(t)
	f.take()
	if got := amounts(st); got["gift_a"] != 1 || got["gift_b"] != 2 || len(got) != 2 {
		t.Fatalf("补偿包应两 ref 各发一次: %v", got)
	}
	if *rolls != 3 {
		t.Fatalf("应掷 2+1 次: %d", *rolls)
	}

	// 合并：两包都抽 gift_a（pack_b 的 gift_a w1 / ghost w1，r=0 落首条）→ gift_a×2 一行。
	rolls = withBoxRoll(t, 0, 0)
	seedBag(st, "comp_box", 0)
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	f.finish(t)
	f.take()
	if got := amounts(st); got["gift_a"] != 2 || len(got) != 1 || *rolls != 2 {
		t.Fatalf("同物品应合并: %v rolls=%d", got, *rolls)
	}

	rolls = withBoxRoll(t, 0.99, 0)
	seedBag(st, "comp_dup", 0)
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	f.finish(t)
	f.take()
	if got := amounts(st); got["gift_b"] != 2 || len(got) != 1 || *rolls != 2 {
		t.Fatalf("重复 ref 应只 roll 一次: %v rolls=%d", got, *rolls)
	}
}

// 拒收面：无引用无对照 / 开出物全不在目录 → 零帧、不读条、不扣件。
func TestUseItemBoxRejectsWithoutContents(t *testing.T) {
	boxProduct(t)
	withBoxTable(t, boxTestTable)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	for _, configID := range []string{"box_bare", "box_unknown"} {
		seedBag(st, configID, 0)
		f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
		if frames := f.take(); len(frames) != 0 || f.busy() || amounts(st)[configID] != 1 || len(st.BagItems) != 1 {
			t.Fatalf("%s 应拒收: frames=%d busy=%t bag=%v", configID, len(frames), f.busy(), amounts(st))
		}
	}
}

// 部分开出物不在目录：跳过那件，其余照发，照常消耗。
func TestUseItemBoxSkipsUnknownItems(t *testing.T) {
	boxProduct(t)
	withBoxTable(t, boxTestTable)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	seedBag(st, "box_partial", 0)
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	assertOpcodes(t, f.take(), "1e1010")
	f.finish(t)
	assertOpcodes(t, f.take(), "1e1010"+"191819"+"1919")
	if got := amounts(st); got["gift_a"] != 2 || len(got) != 1 {
		t.Fatalf("应只发可发的 gift_a: %v", got)
	}
}

// 容量整单预检：box_bulk = gift_c×150 + gift_c×100（上限 99：150 → 99+51，
// 100 → 把 51 补到 99 再开 52，共 3 行）+ gift_d×5（任务页 1 行）。道具页空位
// 不足 3 → 拒收不扣件、零帧；够则照发，拆行与预检推演一致。
func TestUseItemBoxCapacityAllOrNothing(t *testing.T) {
	boxProduct(t)
	withBoxTable(t, boxTestTable)
	rolls := withBoxRoll(t)
	f := newItemUseFixture(t)
	st := &f.pl.roleState

	seedBag(st, "box_bulk", 87) // 道具页余 2 空位
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	if frames := f.take(); len(frames) != 0 || f.busy() || amounts(st)["box_bulk"] != 1 || len(st.BagItems) != 88 {
		t.Fatalf("放不下整单应拒收: frames=%d busy=%t bag=%d", len(frames), f.busy(), len(st.BagItems))
	}

	seedBag(st, "box_bulk", 86) // 道具页余 3 空位
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	f.finish(t)
	f.take()
	var rows [3]int
	task := 0
	for _, row := range st.BagItems {
		if row.ConfigID == "gift_c" {
			for i := range rows {
				if rows[i] == 0 {
					rows[i] = row.Amount
					break
				}
			}
		}
		if row.ConfigID == "gift_d" {
			task += row.Amount
		}
	}
	if rows != [3]int{99, 99, 52} || task != 5 || len(st.BagItems) != 86+3+1 {
		t.Fatalf("大额箱应按上限拆行 99/99/52 + 任务页 5: %v task=%d rows=%d", rows, task, len(st.BagItems))
	}
	if *rolls != 0 {
		t.Fatalf("固定清单不应掷点: %d", *rolls)
	}
}

// 配置成环的运行时兜底（手改配置绕过生成器）：开出物是箱子自身的条目跳过
// ——否则开了扣 1 件又发回自身，无限刷；剔空则拒收不扣件。
func TestUseItemBoxSkipsSelfReference(t *testing.T) {
	boxProduct(t)
	withBoxTable(t, `<ItemBoxes>
  <Box id="box_pack"><Item id="box_pack" amount="10"/><Item id="gift_a" amount="1"/></Box>
  <Box id="box_missing"><Item id="Box_Missing" amount="3"/></Box>
</ItemBoxes>`)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	seedBag(st, "box_pack", 0)
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	assertOpcodes(t, f.take(), "1e1010")
	f.finish(t)
	assertOpcodes(t, f.take(), "1e1010"+"191819"+"1919")
	if got := amounts(st); got["gift_a"] != 1 || got["box_pack"] != 0 || len(got) != 1 {
		t.Fatalf("应只发 gift_a、箱子消耗、不发回自身: %v", got)
	}

	seedBag(st, "box_missing", 0)
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	if frames := f.take(); len(frames) != 0 || f.busy() || amounts(st)["box_missing"] != 1 {
		t.Fatalf("只剩自身的箱应拒收不扣件: frames=%d busy=%t bag=%v", len(frames), f.busy(), amounts(st))
	}
}

// 特殊行（公告口径的名俊天数 / 修为 / 碎银）：道具行照发；特殊行各走原生挂点
// （vip 帧并入批、修为直发进度帧、碎银属性位），不占包位、不查物品目录。
func TestUseItemBoxSpecialRows(t *testing.T) {
	boxProduct(t)
	withBoxTable(t, boxTestTable)
	withBoxRoll(t)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	seedBag(st, "box_special", 0)
	money0, faculty0 := st.Money, st.Faculty

	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	frames := f.take()
	if f.busy() {
		t.Fatal("瞬时箱不应进读条态")
	}
	if got := amounts(st); got["gift_a"] != 1 || got["box_special"] != 0 {
		t.Fatalf("道具行应照发、箱子消耗: %v", got)
	}
	if st.Money != money0+500 {
		t.Fatalf("碎银特殊行应入账: %d → %d", money0, st.Money)
	}
	if st.Faculty != faculty0+2000000 {
		t.Fatalf("修为特殊行应入账: %d → %d", faculty0, st.Faculty)
	}
	if end := st.Vip.End[rolestate.VipTypeNormal]; end <= 0 || st.Vip.Total[rolestate.VipTypeNormal] < 30*86400 {
		t.Fatalf("名俊特殊行应续期 30 天: %+v", st.Vip)
	}
	// 末尾是扣件删行对（与道具箱同口径）。
	if len(frames) < 2 || string(frames[len(frames)-2]) != string(mustHex(t, "1902000300")) ||
		string(frames[len(frames)-1]) != string(mustHex(t, "19ae000300")) {
		t.Fatalf("扣件删行对应在帧序末尾: % x", frames)
	}
}

// 纯特殊行的箱：背包塞满也能开——特殊行不占包位（预检只看道具行）。
func TestUseItemBoxSpecialOnlyWithFullBag(t *testing.T) {
	boxProduct(t)
	withBoxTable(t, boxTestTable)
	withBoxRoll(t)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	seedBag(st, "box_vip_only", 89) // 道具页无空位
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	if f.busy() {
		t.Fatal("瞬时箱不应进读条态")
	}
	f.take()
	if got := amounts(st); got["box_vip_only"] != 0 {
		t.Fatalf("纯特殊行箱应照常消耗: %v", got)
	}
	if end := st.Vip.End[rolestate.VipTypeNormal]; end <= 0 {
		t.Fatalf("名俊特殊行应落账: %+v", st.Vip)
	}
}

// 配置不可用（缺档 / 解不动）：没有内置回落——开包拒收、零帧、不读条、不
// 扣件；配置缝给了 nil 表又没给原因也一样拒收，不死。
func TestUseItemBoxConfigUnavailable(t *testing.T) {
	boxProduct(t)
	withBoxTableError(t, errors.New("数据根没有 ini/Item/item_boxes.xml"))
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	for _, configID := range []string{"box_pack", "box_fixed"} {
		seedBag(st, configID, 0)
		f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
		if frames := f.take(); len(frames) != 0 || f.busy() || amounts(st)[configID] != 1 || len(st.BagItems) != 1 {
			t.Fatalf("配置不可用时 %s 应拒收不扣件: frames=%d busy=%t bag=%v", configID, len(frames), f.busy(), amounts(st))
		}
	}
	withBoxTableError(t, nil)
	seedBag(st, "box_pack", 0)
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	if frames := f.take(); len(frames) != 0 || f.busy() || amounts(st)["box_pack"] != 1 {
		t.Fatalf("nil 表应拒收不扣件: frames=%d busy=%t bag=%v", len(frames), f.busy(), amounts(st))
	}
}

// 真实构建产物 + 数据根配置表上的冒烟（仓内 testdata/ini/Item 产物缺席时
// 跳过；NINEYIN_ITEM_XML 可指向数据根产物）：惊鸿礼盒按对照逐件照发、不多
// 不少；成都奇遇（CompensateItem 双 ref，两个包都在配置里）各 roll 一次发药，
// 箱 ID 含大写——验证生成器规范过的开出物 ID 在目录里查得到、入包帧编得出。
func TestUseItemBoxRealCatalog(t *testing.T) {
	dir := os.Getenv("NINEYIN_ITEM_XML")
	if dir == "" {
		dir = filepath.Join("..", "..", "testdata", "ini", "Item")
	}
	if _, err := res.Stat(filepath.Join(dir, "path_config.xml")); err != nil {
		t.Skipf("构建产物缺席（go run ./tools/datagen item）: %v", err)
	}
	t.Setenv("NINEYIN_ITEM_XML", dir)
	resetItemCatalog()
	withBoxRoll(t, 0, 0, 0, 0)
	table, err := itembox.Resolve() // 数据根 ini/Item/item_boxes.xml（仓内 testdata 散文件）
	if err != nil {
		t.Fatal(err)
	}
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	// 惊鸿礼盒 UseCondition=17545「江湖名俊」：开包面过物品行使用条件（itembox.go），夹具给名俊在期。
	st.Vip.End[rolestate.VipTypeNormal] = combatNow().Unix() + 86400
	open := func(configID string) map[string]int {
		st.BagItems = []rolestate.BagItem{{Slot: 3, ConfigID: configID, ItemType: 2102, ViewID: 1, Amount: 1, MaxAmount: 1, Seq: 1}}
		f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
		if f.busy() {
			f.finish(t)
		}
		pickAllItemBox(t, f) // 缺省两段式：右键开的窗客户端自动全部拾取（倒序连发 m380）
		f.take()
		got := amounts(st)
		delete(got, configID)
		return got
	}
	got := open("box_chinajoy_2026_giftbox")
	for _, reward := range table.Contents("box_chinajoy_2026_giftbox") {
		if got[reward.Item] != reward.Amount {
			t.Fatalf("惊鸿礼盒对照 %s×%d 未照发: %v", reward.Item, reward.Amount, got)
		}
		delete(got, reward.Item)
	}
	if len(got) != 0 {
		t.Fatalf("惊鸿礼盒多发: %v", got)
	}
	// 两包 r=0 各落首条：qy_chengdu_009 → yaopin_00100（1..3）×1，box_qycdu_009 → yaopin_00300（1..2）×1。
	if got := open("Box_qycdu_009"); got["yaopin_00100"] != 1 || got["yaopin_00300"] != 1 || len(got) != 2 {
		t.Fatalf("成都奇遇应两包各发一件: %v", got)
	}
	// 条件开包脚本（仓内 testdata/lua/item/box/box_20160603_txlh_fc_001.lua 体型丹药礼盒）：
	// 按玩家 Sex 分支发不同的体型丹（男 size_02×4，女 size_01×4）。
	st.Sex = 1
	if got := open("box_20160603_txlh_fc_001"); got["size_02"] != 4 || len(got) != 1 {
		t.Fatalf("体型丹药礼盒（男）应发 size_02×4: %v", got)
	}
	st.Sex = 0
	if got := open("box_20160603_txlh_fc_001"); got["size_01"] != 4 || len(got) != 1 {
		t.Fatalf("体型丹药礼盒（女）应发 size_01×4: %v", got)
	}
}

// TestUseItemBoxLuaScriptBySexAndCapacity 条件开包脚本优先于固定对照表：
// 脚本根里有 item/box/<箱号> 的箱让给 Lua，按玩家 Sex 分支整单发物；背包放不下时
// can_use 拒收（不读条、不扣件、不发半单）；读条期间背包变满时 on_use 返回 1 作废
// 不扣件且不禁用脚本（清出空位后再次打开仍可正常发物）；pick 多选一按最坏情况预检。
func TestUseItemBoxLuaScriptBySexAndCapacity(t *testing.T) {
	boxProduct(t)
	withBoxTable(t, boxTestTable)
	runtimeSrc, err := os.ReadFile(filepath.Join("..", "..", "tools", "boxgen", "box_runtime.lua"))
	if err != nil {
		t.Fatal(err)
	}
	writeLuaRoot(t, map[string]string{
		"define":                     "TYPE_PLAYER = 2\n",
		"share/server_custom_define": "TIPSTYPE_TIPSINFO = 2\n",
		"item/box/box_runtime":       string(runtimeSrc),
		"item/box/box_fixed": `
			require("item/box/box_runtime")
			local RULE = {
				on = "sex",
				branches = {
					{ when = { prop = "Sex", eq = 1 }, grants = { { "gift_a", 3 }, { "gift_b", 1 } } },
					{ when = { prop = "Sex", eq = 0 }, grants = { { "gift_c", 5 } } },
				},
			}
			function can_use(item, target) return BoxRuntime.can_use(item, target, RULE) end
			function on_use(item, target) return BoxRuntime.on_use("box_fixed", item, target, RULE) end
		`,
		// pick 两个候选：gift_a×1 只需 1 格，gift_c×150 需 2 格（MaxAmount=99）。
		"item/box/box_pack": `
			require("item/box/box_runtime")
			local RULE = {
				on = "pick",
				branches = {
					{ when = "else", pick = { { "gift_a", 1 }, { "gift_c", 150 } } },
				},
			}
			function can_use(item, target) return BoxRuntime.can_use(item, target, RULE) end
			function on_use(item, target) return BoxRuntime.on_use("box_pack", item, target, RULE) end
		`,
	})
	f := newItemUseFixture(t)
	st := &f.pl.roleState

	// 男号：按脚本走（gift_a×3 + gift_b×1），而不是 boxTestTable 里的固定项（gift_a×2 + gift_b×1）。
	st.Sex = 1
	seedBag(st, "box_fixed", 0)
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	if !f.busy() {
		t.Fatal("带读条的条件箱应进读条")
	}
	f.finish(t)
	f.take()
	if got := amounts(st); got["gift_a"] != 3 || got["gift_b"] != 1 || len(got) != 2 {
		t.Fatalf("男号应按脚本发 gift_a×3 + gift_b×1 并扣箱: %v", got)
	}

	// 女号：gift_c×5。
	st.Sex = 0
	seedBag(st, "box_fixed", 0)
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	f.finish(t)
	f.take()
	if got := amounts(st); got["gift_c"] != 5 || len(got) != 1 {
		t.Fatalf("女号应按脚本发 gift_c×5 并扣箱: %v", got)
	}

	// 背包只剩 1 空位（gift_a×3 + gift_b×1 需要 2 格）：整单放不下，can_use 拒绝、不读条、不扣箱。
	st.Sex = 1
	seedBag(st, "box_fixed", 88)
	f.take()
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	if f.busy() {
		t.Fatal("放不下整单不应进读条")
	}
	if got := amounts(st); got["box_fixed"] != 1 || got["gift_a"] != 0 || got["gift_b"] != 0 {
		t.Fatalf("放不下时不应扣箱也不应发半单: %v", got)
	}

	// 读条期间背包被塞满 → on_use 返回 1：不扣箱、不发半单，且脚本不被禁用（清出空位后再开仍成功）。
	st.Sex = 1
	seedBag(st, "box_fixed", 87) // 2 空位，can_use 通过进读条
	f.take()
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	if !f.busy() {
		t.Fatal("2 空位应通过 can_use 进入读条")
	}
	st.BagItems = append(st.BagItems, rolestate.BagItem{Slot: 90, ConfigID: "filler", ItemType: 1200, ViewID: 1, Amount: 1, MaxAmount: 1, Seq: 999})
	f.finish(t)
	f.take()
	if got := amounts(st); got["box_fixed"] != 1 || got["gift_a"] != 0 || got["gift_b"] != 0 {
		t.Fatalf("读条期间背包满时应作废不扣箱: %v", got)
	}
	// 清空再开：验证脚本没有被 VM 禁用。
	seedBag(st, "box_fixed", 0)
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	if !f.busy() {
		t.Fatal("on_use 拒收后不应禁用脚本，清出空位后应可再开")
	}
	f.finish(t)
	f.take()
	if got := amounts(st); got["gift_a"] != 3 || got["gift_b"] != 1 {
		t.Fatalf("再次打开应正常发物: %v", got)
	}

	// pick 最坏情况预检：剩 1 空位时 gift_c×150 放不下 → can_use 必须稳定拒收。
	seedBag(st, "box_pack", 88)
	f.take()
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	if f.busy() || amounts(st)["box_pack"] != 1 {
		t.Fatalf("pick 存在大件放不下时 can_use 应稳定拒收: busy=%v bag=%v", f.busy(), amounts(st))
	}

	// 未命中任何支（Sex=9）且无 fallback：can_use 拒绝、不扣箱。
	st.Sex = 9
	seedBag(st, "box_fixed", 0)
	f.take()
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	if f.busy() || amounts(st)["box_fixed"] != 1 {
		t.Fatalf("无命中支时应拒收不扣箱: busy=%v bag=%v", f.busy(), amounts(st))
	}
}

// TestAllRepoBoxLuaScriptsLoad 校验仓内 testdata/lua/item/box/ 下全部生成的条件开包
// 脚本都能在真实 script.VM 中无错编译装载，且导出 can_use 与 on_use。
func TestAllRepoBoxLuaScriptsLoad(t *testing.T) {
	dir := filepath.Join("..", "..", "testdata", "lua", "item", "box")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Skipf("仓内条件开包脚本目录缺席: %v", err)
	}
	f := newItemUseFixture(t)
	lua := f.s.combatLua()
	if lua == nil || lua.vm == nil {
		t.Fatal("combatLua VM 不可用")
	}
	count := 0
	for _, ent := range entries {
		name := ent.Name()
		if ent.IsDir() || !strings.HasSuffix(name, ".lua") || name == "box_runtime.lua" {
			continue
		}
		key := boxScriptDir + strings.TrimSuffix(name, ".lua")
		if lua.vm.Function(key, "can_use") == nil {
			t.Fatalf("%s 缺少 can_use 或装载失败", key)
		}
		if lua.vm.Function(key, "on_use") == nil {
			t.Fatalf("%s 缺少 on_use 或装载失败", key)
		}
		count++
	}
	if count == 0 {
		t.Fatal("未找到任何生成的条件开包脚本")
	}
	t.Logf("全部 %d 份条件开包 Lua 脚本装载通过", count)
}

// TestPlayerCondProps 玩家对象条件属性面：静态与条件属性直出，不触发战斗面板加载。
func TestPlayerCondProps(t *testing.T) {
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	st.Sex = 1
	st.GameStep = 3
	obj := &playerObject{s: f.s, pl: f.pl}

	checkInt := func(name string, want int64) {
		t.Helper()
		v, ok := obj.Query(name)
		if !ok || v.IntValue() != want {
			t.Errorf("%s: ok=%v val=%v want=%d", name, ok, v, want)
		}
	}
	checkInt("Type", 2)
	checkInt("Dead", 0)
	checkInt("Sex", 1)
	checkInt("PowerLevel", int64(f.s.powerLevelOf(f.pl).Level))
	checkInt("GameStep", 3)

	t.Setenv("NINEYIN_LIVEPOINT_VIP", "")
	checkInt("VipStatus", 0)
	t.Setenv("NINEYIN_LIVEPOINT_VIP", "true")
	checkInt("VipStatus", 1)

	for _, name := range []string{"School", "Force", "NewSchool"} {
		v, ok := obj.Query(name)
		if !ok || v.Text != "" {
			t.Errorf("%s: ok=%v val=%q want empty string", name, ok, v.Text)
		}
	}
}

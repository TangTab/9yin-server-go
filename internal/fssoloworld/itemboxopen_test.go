package fssoloworld

// itemboxopen_test.go 礼盒开箱官服两段式（itemboxopen.go）：开箱帧（行 OpenBox=1 →
// 建视图 80 → 行）、m380 逐格拾取（0x19 → 背包行 → m1 8910）、拾空才扣箱（末格 →
// 0x16 → 入包 → m1 → 扣件）、背包满留箱（m1 8909）、超过一页续推、关箱结算（没拾的
// 直接入包 / 放不下转邮件，续推队列里的行一并结算）、按 MaxAmount 分格、连用只开
// 一件、特殊行随开箱落账、堆叠箱只扣一件、使用条件、读条中断不扣箱、开着的箱再开
// 别的箱、NINEYIN_BOX_OPEN=direct 回旧口径。

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// 官服原始帧（资料\初始账号登陆-任务-入门3-跳过战斗引导.pcapng 2001 线 67.119 /
// 492.240）：建视图 80 容量 16、删视图、视图 80 删第 1 格。
const (
	officialView80Create = "15500010000000"
	officialView80Delete = "165000"
	officialView80Remove = "1950000100"
)

// openBoxFlag 行 OpenBox=1 帧的官服形（2001 线 67.119 `10 01 02 00 00 00 01 00 00 00
// 01 00 b8 06 01 00 00 00`：视图 2、槽 1、属性下标 0x06b8）。行号与属性下标随会话
// 变，按夹具填回——其余逐字节是官服的。
func openBoxFlag(t *testing.T, view, slot uint16) []byte {
	t.Helper()
	frame := mustHex(t, "100102000000010000000100b80601000000")
	binary.LittleEndian.PutUint16(frame[2:4], view)
	binary.LittleEndian.PutUint32(frame[6:10], uint32(slot))
	binary.LittleEndian.PutUint16(frame[12:14], clientdata.MustPlayerProperty("OpenBox").Index)
	return frame
}

func pickMsg(slot int32) entergen.CustomInbound {
	return entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: clientCustomPickupDropItem}, {Type: 2, Int32: slot},
	}}
}

func closeBoxMsg() entergen.CustomInbound {
	return entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: clientCustomCloseDropBox},
	}}
}

// view80Rows 一批帧里视图 80 上的 0x18 行（格号，按帧序）。
func view80Rows(t *testing.T, frames [][]byte) []int {
	t.Helper()
	var rows []int
	for _, frame := range frames {
		if frame[0] != 0x18 {
			continue
		}
		if binary.LittleEndian.Uint16(frame[1:3]) != viewportDropBox {
			t.Fatalf("0x18 行不在视图 80 上: %x", frame)
		}
		rows = append(rows, int(binary.LittleEndian.Uint16(frame[3:5])))
	}
	return rows
}

// openItemBox 右键开箱并走完读条（受理帧＝读条流 + 行锁 + stand）；返回读条结束那一批帧。
func openItemBox(t *testing.T, f *itemUseFixture) [][]byte {
	t.Helper()
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	assertOpcodes(t, f.take(), "1e1010")
	f.finish(t)
	return f.take()
}

// pickAllItemBox 替客户端「全部拾取」：倒序连发 m380，直到箱空（超过一页的箱拾完
// 一页再发一轮）。一轮下来一件没拾＝卡住了，直接判死。
func pickAllItemBox(t *testing.T, f *itemUseFixture) {
	t.Helper()
	for round := 0; round < 8; round++ {
		box := f.pl.openLoot
		if box == nil {
			return
		}
		if box.item == nil {
			t.Fatal("pickAllItemBox 只用于礼盒箱")
		}
		before := len(box.slots) + len(box.item.queue)
		for slot := int32(dropBoxCapacity); slot >= 1; slot-- {
			f.s.dispatchCustom(f.pl, pickMsg(slot))
		}
		if box = f.pl.openLoot; box != nil && len(box.slots)+len(box.item.queue) >= before {
			t.Fatalf("一轮 m380 没拾到东西: 箱内 %d 格 + 续推 %d 行", len(box.slots), len(box.item.queue))
		}
	}
	if f.pl.openLoot != nil {
		t.Fatal("八轮还没拾空")
	}
}

func twoStepMode(t *testing.T) {
	t.Helper()
	t.Setenv("NINEYIN_BOX_OPEN", "") // boxProduct 里设了 direct；空＝缺省两段式
}

// 官服帧位逐段对拍：受理＝读条流（东西不发、箱子不扣、箱不挂）；读条结束＝
// m26 → 清态 → 解锁 → 行 OpenBox=1 → 0x15 建视图 80 → 0x18 × N；拾取一格＝
// 0x19(80, 槽) → 背包行 → m1 8910；拾空＝末格 0x19 → 0x16 → 入包 → m1 → 扣件。
func TestItemBoxOpenTwoStepFlow(t *testing.T) {
	boxProduct(t)
	twoStepMode(t)
	withBoxTable(t, boxTestTable)
	rolls := withBoxRoll(t)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	seedBag(st, "box_fixed", 0)

	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	assertOpcodes(t, f.take(), "1e1010")
	if got := amounts(st); got["box_fixed"] != 1 || len(got) != 1 {
		t.Fatalf("受理时不落账（东西在读条结束才出箱、箱子拾空才扣）: %v", got)
	}
	if !f.busy() {
		t.Fatal("读条箱应进入读条态")
	}
	if f.pl.openLoot != nil {
		t.Fatal("读条没走完不该挂箱")
	}

	f.finish(t)
	frames := f.take()
	assertOpcodes(t, frames, "1e1010"+"10"+"15"+"18"+"18")
	if !bytes.Equal(frames[3], openBoxFlag(t, 2, 3)) {
		t.Fatalf("行 OpenBox=1 帧不符官服: %x", frames[3])
	}
	if !bytes.Equal(frames[4], mustHex(t, officialView80Create)) {
		t.Fatalf("建视图 80 帧不符官服: %x", frames[4])
	}
	if rows := view80Rows(t, frames[5:]); !reflect.DeepEqual(rows, []int{1, 2}) {
		t.Fatalf("视图 80 的行应在格 1 / 2: %v", rows)
	}
	if !frameContains(frames[5:6], []byte("gift_a")) || !frameContains(frames[6:7], []byte("gift_b")) {
		t.Fatalf("视图 80 的行应携物品 ID: %x", frames[5:])
	}
	box := f.pl.openLoot
	if box == nil || box.item == nil || box.corpse != nil {
		t.Fatalf("读条结束应把礼盒箱挂到玩家身上: %+v", box)
	}
	if got := amounts(st); got["box_fixed"] != 1 || len(got) != 1 {
		t.Fatalf("开箱后东西还没入包、箱子没扣: %v", got)
	}

	// 拾第 2 格（gift_b，不可堆叠 → 新开一行）。
	f.s.dispatchCustom(f.pl, pickMsg(2))
	frames = f.take()
	assertOpcodes(t, frames, "19"+"191819"+"1e")
	if !bytes.Equal(frames[0], mustHex(t, "1950000200")) {
		t.Fatalf("视图 80 删行帧异常: %x", frames[0])
	}
	if !frameContains(frames[1:4], []byte("gift_b")) || !frameContains(frames[4:5], []byte("8910")) ||
		!frameContains(frames[4:5], []byte("gift_b")) || gotNoticeAmount(t, frames[4]) != 1 {
		t.Fatalf("拾取应入包并回 m1[2,8910,gift_b,1]: %x", frames)
	}
	if got := amounts(st); got["gift_b"] != 1 || got["box_fixed"] != 1 || f.pl.openLoot != box {
		t.Fatalf("拾一格后箱子应还开着、箱子没扣: %v", got)
	}

	// 拾第 1 格（gift_a ×2）：末格 → 0x16 → 入包 → m1 → 扣件。
	f.s.dispatchCustom(f.pl, pickMsg(1))
	frames = f.take()
	assertOpcodes(t, frames, "19"+"16"+"191819"+"1e"+"1919")
	if !bytes.Equal(frames[0], mustHex(t, officialView80Remove)) || !bytes.Equal(frames[1], mustHex(t, officialView80Delete)) {
		t.Fatalf("拾空帧序应是 0x19(80,1) → 0x16: %x %x", frames[0], frames[1])
	}
	if !frameContains(frames[2:5], []byte("gift_a")) || !frameContains(frames[5:6], []byte("gift_a")) ||
		gotNoticeAmount(t, frames[5]) != 2 {
		t.Fatalf("末格拾取应入包并回 m1 8910（数量 2）: %x", frames)
	}
	if string(frames[6]) != string(mustHex(t, "1902000300")) || string(frames[7]) != string(mustHex(t, "19ae000300")) {
		t.Fatalf("拾空后扣件删行对异常: %x %x", frames[6], frames[7])
	}
	if got := amounts(st); !reflect.DeepEqual(got, map[string]int{"gift_a": 2, "gift_b": 1}) {
		t.Fatalf("拾空后背包异常: %v", got)
	}
	if f.pl.openLoot != nil {
		t.Fatal("拾空后箱应撤")
	}
	if *rolls != 0 {
		t.Fatalf("固定清单不应掷点: %d", *rolls)
	}
	// 箱已撤：再来的 m380 静默。
	f.s.dispatchCustom(f.pl, pickMsg(1))
	if frames := f.take(); len(frames) != 0 {
		t.Fatalf("箱撤后的 m380 应静默: %x", frames)
	}
}

// 背包满：放不下的那格留在箱里、回 m1[2,"8909"]、箱子不扣（官服 459.739 七本书
// 留在箱里）；腾出空位再拾得动，拾空照常收尾。
func TestItemBoxPickBagFullKeepsRow(t *testing.T) {
	boxProduct(t)
	twoStepMode(t)
	withBoxTable(t, boxTestTable)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	seedBag(st, "box_fixed", 88) // 道具页 90 格：88 占位 + 箱子，余 1 空位
	openItemBox(t, f)

	f.s.dispatchCustom(f.pl, pickMsg(1)) // gift_a 占最后那个空位
	if frames := f.take(); len(frames) != 5 {
		t.Fatalf("第一格应正常拾取: %x", frames)
	}
	f.s.dispatchCustom(f.pl, pickMsg(2)) // gift_b 放不下
	frames := f.take()
	if len(frames) != 1 || !frameContains(frames, []byte("8909")) {
		t.Fatalf("背包满应只回 m1[2,8909]: %x", frames)
	}
	box := f.pl.openLoot
	if box == nil || box.item == nil || len(box.slots) != 1 || box.slots[2].ConfigID != "gift_b" {
		t.Fatalf("放不下的应留在箱里第 2 格: %+v", box)
	}
	if got := amounts(st); got["gift_b"] != 0 || got["gift_a"] != 2 || got["box_fixed"] != 1 {
		t.Fatalf("背包满时箱子不该扣: %v", got)
	}

	st.BagItems = append(st.BagItems[:0], st.BagItems[2:]...) // 腾出两格
	f.s.dispatchCustom(f.pl, pickMsg(2))
	assertOpcodes(t, f.take(), "19"+"16"+"191819"+"1e"+"1919")
	if got := amounts(st); got["gift_b"] != 1 || got["box_fixed"] != 0 || f.pl.openLoot != nil {
		t.Fatalf("腾出空位后应拾得动并收尾: %v", got)
	}
}

// gotNoticeAmount 拾取获得提示 m1[2,"8910",configID,amount] 的数量列（官服 2001 线
// 457.339 门派武学箱：数量是这一格的件数）。ParseCustomMessage 的 Values[0] 是消息号。
func gotNoticeAmount(t *testing.T, frame []byte) int32 {
	t.Helper()
	message, err := entergen.ParseCustomMessage(frame)
	if err != nil || len(message.Values) != 5 || message.Values[0].Int32 != 1 || message.Values[1].Int32 != 2 ||
		message.Values[2].Text != "8910" || message.Values[4].Type != 2 {
		t.Fatalf("拾取获得提示帧异常: %x %v", frame, err)
	}
	return message.Values[4].Int32
}

// withPagesBox 换入「两页箱」微型产物：20 件不可堆叠物 + 箱子（FuncPack 1 读条 1000ms）。
func withPagesBox(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("path_config.xml", `<Object><Property ID="1" Type="ItemUse" Path="ItemUse.xml"/></Object>`)
	var items strings.Builder
	items.WriteString(`<Object>`)
	for i := 1; i <= 20; i++ {
		items.WriteString(`<Property ID="p` + twoDigits(i) + `" script="ToolItem" ItemType="1200" ViewID="1" MaxAmount="1"/>`)
	}
	items.WriteString(`<Property ID="box_pages" script="BoxItem" ItemType="2102" ViewID="1" Name="两页箱" MaxAmount="1" FuncPack="1"/></Object>`)
	write("ItemUse.xml", items.String())
	write("item_func_static.xml", `<Object><Property ID="1" PrepareTime="1000"/><Property ID="2"/></Object>`)
	t.Setenv("NINEYIN_ITEM_XML", dir)
	resetItemCatalog()
	withLogicTree(t, boxTestLogicTree)
	var table strings.Builder
	table.WriteString(`<ItemBoxes><Box id="box_pages">`)
	for i := 1; i <= 20; i++ {
		table.WriteString(`<Item id="p` + twoDigits(i) + `" amount="1"/>`)
	}
	table.WriteString(`</Box></ItemBoxes>`)
	withBoxTable(t, table.String())
	twoStepMode(t)
}

// 箱里的行超过一页（窗口 16 格）：一页拾到只剩最后一格、后面还有时，先把下一页
// 推进其余空格，再摘这一格——视图不重建、中间不出现空视图。
func TestItemBoxOpenPages(t *testing.T) {
	withPagesBox(t)

	f := newItemUseFixture(t)
	st := &f.pl.roleState
	seedBag(st, "box_pages", 0)
	frames := openItemBox(t, f)
	if got := len(frames); got != 3+2+16 {
		t.Fatalf("首屏应是 读条结束 3 帧 + OpenBox + 建视图 + 16 行: %d", got)
	}
	if rows := view80Rows(t, frames[5:]); len(rows) != 16 || rows[0] != 1 || rows[15] != 16 {
		t.Fatalf("首屏应是格 1..16: %v", rows)
	}
	if left := len(f.pl.openLoot.item.queue); left != 4 {
		t.Fatalf("续推队列应剩 4 行: %d", left)
	}
	// 客户端全部拾取：倒序 16..2（15 格，每格 0x19 → 入包 → m1）。
	for slot := int32(16); slot >= 2; slot-- {
		f.s.dispatchCustom(f.pl, pickMsg(slot))
		assertOpcodes(t, f.take(), "19"+"191819"+"1e")
	}
	// 第 1 格是这一页最后一格：下一页 4 行先上（格 2..5），再摘这一格。
	f.s.dispatchCustom(f.pl, pickMsg(1))
	frames = f.take()
	assertOpcodes(t, frames, "18"+"18"+"18"+"18"+"19"+"191819"+"1e")
	if rows := view80Rows(t, frames[:4]); !reflect.DeepEqual(rows, []int{2, 3, 4, 5}) {
		t.Fatalf("下一页应推进格 2..5（第 1 格还占着）: %v", rows)
	}
	for i, want := range []string{"p17", "p18", "p19", "p20"} {
		if !frameContains(frames[i:i+1], []byte(want)) {
			t.Fatalf("续推第 %d 行应是 %s: %x", i, want, frames[i])
		}
	}
	if !bytes.Equal(frames[4], mustHex(t, officialView80Remove)) {
		t.Fatalf("续推之后才摘第 1 格: %x", frames[4])
	}
	if f.pl.openLoot == nil {
		t.Fatal("还有后续行，箱不该撤")
	}
	pickAllItemBox(t, f)
	f.take()
	if got := len(st.BagItems); got != 20 || amounts(st)["box_pages"] != 0 || f.pl.openLoot != nil {
		t.Fatalf("两页都拾完应有 20 件、箱子扣掉: rows=%d bag=%v", got, amounts(st))
	}
	for i := 1; i <= 20; i++ {
		if amounts(st)["p"+twoDigits(i)] != 1 {
			t.Fatalf("p%s 应各 1 件: %v", twoDigits(i), amounts(st))
		}
	}
}

func twoDigits(n int) string {
	return string([]byte{byte('0' + n/10), byte('0' + n%10)})
}

// 关箱（m382；位移 / 出招 / 切图 / 下线同一个入口）：0x16 → 扣件 → 没拾的直接
// 入包 → m1 8910。放不下的那行转邮件（每件一封，邮件行帧排在最后）。
func TestItemBoxCloseSettlesLeftovers(t *testing.T) {
	boxProduct(t)
	twoStepMode(t)
	withBoxTable(t, boxTestTable)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	seedBag(st, "box_fixed", 0)
	openItemBox(t, f)
	f.s.dispatchCustom(f.pl, pickMsg(2)) // 先拾 gift_b
	f.take()

	f.s.dispatchCustom(f.pl, closeBoxMsg())
	frames := f.take()
	assertOpcodes(t, frames, "16"+"1919"+"191819"+"1e")
	if !bytes.Equal(frames[0], mustHex(t, officialView80Delete)) {
		t.Fatalf("关箱应先撤视图: %x", frames[0])
	}
	if string(frames[1]) != string(mustHex(t, "1902000300")) || string(frames[2]) != string(mustHex(t, "19ae000300")) {
		t.Fatalf("关箱后箱子照扣: %x %x", frames[1], frames[2])
	}
	if !frameContains(frames[3:6], []byte("gift_a")) || !frameContains(frames[6:7], []byte("gift_a")) {
		t.Fatalf("没拾的 gift_a 应直接入包并回 m1 8910: %x", frames)
	}
	if got := amounts(st); !reflect.DeepEqual(got, map[string]int{"gift_a": 2, "gift_b": 1}) || f.pl.openLoot != nil {
		t.Fatalf("关箱后背包异常: %v", got)
	}

	// 背包塞满：扣掉箱子腾出的那一格给 gift_a，gift_b 放不下 → 转邮件。
	seedBag(st, "box_fixed", 89)
	if got := len(st.BagItems); got != 90 {
		t.Fatalf("夹具应把道具页占满: %d", got)
	}
	openItemBox(t, f)
	f.s.dispatchCustom(f.pl, closeBoxMsg())
	frames = f.take()
	assertOpcodes(t, frames, "16"+"1919"+"191819"+"1e"+"11")
	if got := amounts(st); got["gift_a"] != 2 || got["gift_b"] != 0 || got["box_fixed"] != 0 {
		t.Fatalf("gift_a 应入包、gift_b 不在包里、箱子扣掉: %v", got)
	}
	if len(st.Letters) != 1 || !strings.Contains(st.Letters[0].Appendix, "gift_b") {
		t.Fatalf("放不下的 gift_b 应转邮件: %+v", st.Letters)
	}
	if f.pl.openLoot != nil {
		t.Fatal("关箱后箱应撤")
	}
}

// 特殊行（名俊天数 / 碎银 / 修为）不是物品、上不了视图：读条结束随开箱帧直接落账；
// 道具行仍走视图、拾空才扣箱。瞬时箱（功能包无 PrepareTime）没有读条流。
func TestItemBoxSpecialRowsWithTwoStep(t *testing.T) {
	boxProduct(t)
	twoStepMode(t)
	withBoxTable(t, boxTestTable)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	seedBag(st, "box_special", 0)
	money0, faculty0 := st.Money, st.Faculty

	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	frames := f.take()
	if f.busy() {
		t.Fatal("瞬时箱不应进读条态")
	}
	n := len(frames)
	if n < 3 || !bytes.Equal(frames[n-3], openBoxFlag(t, 2, 3)) ||
		!bytes.Equal(frames[n-2], mustHex(t, officialView80Create)) ||
		!frameContains(frames[n-1:], []byte("gift_a")) {
		t.Fatalf("帧序末尾应是 行 OpenBox=1 → 0x15 → 视图 80 行: %x", frames)
	}
	if got := amounts(st); !reflect.DeepEqual(got, map[string]int{"box_special": 1}) {
		t.Fatalf("道具行还在箱里、箱子没扣: %v", got)
	}
	if st.Money != money0+500 || st.Faculty != faculty0+2000000 {
		t.Fatalf("特殊行应随开箱落账: 碎银 %d → %d 修为 %d → %d", money0, st.Money, faculty0, st.Faculty)
	}
	if end := st.Vip.End[rolestate.VipTypeNormal]; end <= 0 {
		t.Fatalf("名俊特殊行应续期: %+v", st.Vip)
	}
	f.s.dispatchCustom(f.pl, pickMsg(1))
	assertOpcodes(t, f.take(), "19"+"16"+"191819"+"1e"+"1919")
	if got := amounts(st); !reflect.DeepEqual(got, map[string]int{"gift_a": 1}) {
		t.Fatalf("拾空后背包异常: %v", got)
	}
}

// 堆叠的箱子：一次开一件，拾空只扣一件（余量行的减堆三元组）。
func TestItemBoxStackConsumesOne(t *testing.T) {
	boxProduct(t)
	twoStepMode(t)
	withBoxTable(t, boxTestTable)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	st.BagItems = []rolestate.BagItem{{Slot: 3, ConfigID: "box_fixed", ItemType: 2102, ViewID: 1, Amount: 2, MaxAmount: 5, Seq: 100}}
	openItemBox(t, f)
	f.s.dispatchCustom(f.pl, pickMsg(2))
	assertOpcodes(t, f.take(), "19"+"191819"+"1e")
	f.s.dispatchCustom(f.pl, pickMsg(1))
	assertOpcodes(t, f.take(), "19"+"16"+"191819"+"1e"+"191819") // 余量行：减堆三元组，不是删行对
	if got := amounts(st); !reflect.DeepEqual(got, map[string]int{"box_fixed": 1, "gift_a": 2, "gift_b": 1}) {
		t.Fatalf("堆叠箱拾空应只扣一件: %v", got)
	}
	// 再开第二件。
	openItemBox(t, f)
	pickAllItemBox(t, f)
	f.take()
	if got := amounts(st); !reflect.DeepEqual(got, map[string]int{"gift_a": 4, "gift_b": 2}) {
		t.Fatalf("第二件开完背包异常: %v", got)
	}
}

// 箱子开着时再开别的箱：前一箱先关（没拾的直接入包、箱子扣掉、帧在前），新箱的
// 读条收尾与开箱帧在后。
func TestItemBoxReopenClosesPrevious(t *testing.T) {
	boxProduct(t)
	twoStepMode(t)
	withBoxTable(t, boxTestTable)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	seedBag(st, "box_fixed", 0)
	st.BagItems = append(st.BagItems, rolestate.BagItem{Slot: 4, ConfigID: "box_both", ItemType: 2102, ViewID: 1, Amount: 1, MaxAmount: 1, Seq: 101})
	openItemBox(t, f)
	f.s.dispatchCustom(f.pl, pickMsg(2)) // 前一箱先拾 gift_b
	f.take()

	f.s.dispatchCustom(f.pl, useMsg(2, 4, 1))
	assertOpcodes(t, f.take(), "1e1010")
	f.finish(t)
	frames := f.take()
	// 前一箱的关箱：0x16 → 扣件 → gift_a×2 入包 → m1；随后新箱：m26 → 清态 → 解锁 →
	// 行（视图 2 槽 4）OpenBox=1 → 0x15 → 行。
	assertOpcodes(t, frames, "16"+"1919"+"191819"+"1e"+"1e1010"+"10"+"15"+"18")
	if !bytes.Equal(frames[10], openBoxFlag(t, 2, 4)) {
		t.Fatalf("新箱的 OpenBox 帧应落在它自己的行上: %x", frames[6])
	}
	if got := amounts(st); !reflect.DeepEqual(got, map[string]int{"box_both": 1, "gift_a": 2, "gift_b": 1}) {
		t.Fatalf("前一箱没拾的 gift_a×2 应直接入包、箱子扣掉: %v", got)
	}
	if box := f.pl.openLoot; box == nil || box.item == nil || box.item.configID != "box_both" {
		t.Fatalf("现在开着的应是 box_both: %+v", box)
	}
}

// 带读条的混装箱：箱子不是受理时扣，特殊行（名俊天数 / 碎银 / 修为）就不能受理时落账——
// 读条结束随开箱帧同拍落账。
func TestItemBoxReadBarSpecialsLandAtFinish(t *testing.T) {
	boxProduct(t)
	twoStepMode(t)
	withBoxTable(t, boxTestTable)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	seedBag(st, "box_special_wait", 0)
	money0, faculty0 := st.Money, st.Faculty
	vip0 := st.Vip.End[rolestate.VipTypeNormal]

	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	assertOpcodes(t, f.take(), "1e1010")
	if st.Money != money0 || st.Faculty != faculty0 || st.Vip.End[rolestate.VipTypeNormal] != vip0 {
		t.Fatalf("受理时不落账（箱子拾空才扣，特殊行读条结束才落）: 碎银 %d→%d 修为 %d→%d 名俊 %d→%d",
			money0, st.Money, faculty0, st.Faculty, vip0, st.Vip.End[rolestate.VipTypeNormal])
	}
	f.finish(t)
	frames := f.take()
	n := len(frames)
	if n < 6 || !bytes.Equal(frames[n-3], openBoxFlag(t, 2, 3)) ||
		!bytes.Equal(frames[n-2], mustHex(t, officialView80Create)) ||
		!frameContains(frames[n-1:], []byte("gift_a")) {
		t.Fatalf("帧序末尾应是 行 OpenBox=1 → 0x15 → 视图 80 行: %x", frames)
	}
	// m26 → 清态 → 解锁 排在特殊行帧之前（读条收尾先于落账帧）。
	if frames[0][0] != 0x1e || frames[1][0] != 0x10 || frames[2][0] != 0x10 {
		t.Fatalf("读条结束帧序应以 m26 → 清态 → 解锁 起头: %x", frames[:3])
	}
	if st.Money != money0+500 || st.Faculty != faculty0+2000000 || st.Vip.End[rolestate.VipTypeNormal] <= vip0 {
		t.Fatalf("特殊行应随开箱落账: 碎银 %d → %d 修为 %d → %d 名俊 %d → %d",
			money0, st.Money, faculty0, st.Faculty, vip0, st.Vip.End[rolestate.VipTypeNormal])
	}
	if got := amounts(st); got["box_special_wait"] != 1 || len(got) != 1 {
		t.Fatalf("道具行还在箱里、箱子没扣: %v", got)
	}
	pickAllItemBox(t, f)
	if got := amounts(st); !reflect.DeepEqual(got, map[string]int{"gift_a": 1}) {
		t.Fatalf("拾空后背包异常: %v", got)
	}
}

// 读条没走完就断线：箱没开成——不挂箱、不扣件、东西不发，带读条的混装箱特殊行也不落账
// （箱子不是受理时扣，受理时落账就成了白拿）。
func TestItemBoxInterruptedReadBar(t *testing.T) {
	boxProduct(t)
	twoStepMode(t)
	withBoxTable(t, boxTestTable)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	seedBag(st, "box_special_wait", 0)
	money0, faculty0 := st.Money, st.Faculty
	vip0 := st.Vip.End[rolestate.VipTypeNormal]
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	f.take()
	f.pl.State = PlOffline
	f.finish(t)
	if frames := f.take(); len(frames) != 0 {
		t.Fatalf("离线后不该再有帧: %x", frames)
	}
	if f.pl.openLoot != nil {
		t.Fatal("读条中断不该挂箱")
	}
	if got := amounts(st); got["box_special_wait"] != 1 || len(got) != 1 {
		t.Fatalf("读条中断＝没开箱: %v", got)
	}
	if st.Money != money0 || st.Faculty != faculty0 || st.Vip.End[rolestate.VipTypeNormal] != vip0 {
		t.Fatalf("读条中断特殊行不该落账: 碎银 %d→%d 修为 %d→%d 名俊 %d→%d",
			money0, st.Money, faculty0, st.Faculty, vip0, st.Vip.End[rolestate.VipTypeNormal])
	}
}

// 物品行 UseCondition（18800＝非江湖名俊）：不过回单帧 m1[1, Desc]、不读条不扣件。
func TestItemBoxUseConditionGate(t *testing.T) {
	boxProduct(t)
	twoStepMode(t)
	withBoxTable(t, `<ItemBoxes><Box id="box_gate"><Item id="gift_a" amount="1"/></Box></ItemBoxes>`)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	useFaceCondEval(t, f.s)

	seedBag(st, "box_gate", 0)
	frames := openItemBox(t, f)
	if rows := view80Rows(t, frames); len(rows) != 1 {
		t.Fatalf("非名俊应能开: %x", frames)
	}
	f.s.dispatchCustom(f.pl, closeBoxMsg())
	f.take()

	st.Vip.End[rolestate.VipTypeNormal] = combatNow().Unix() + 86400
	seedBag(st, "box_gate", 0)
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	frames = f.take()
	if len(frames) != 1 || frames[0][0] != 0x1e || !frameContains(frames, []byte("desc_condition_18800")) {
		t.Fatalf("名俊在期应回 m1[1, Desc]: %x", frames)
	}
	if f.busy() || f.pl.openLoot != nil {
		t.Fatalf("被拒不该读条、不该挂箱: busy=%t", f.busy())
	}
	if got := amounts(st); got["box_gate"] != 1 || len(got) != 1 {
		t.Fatalf("被拒不该扣件: %v", got)
	}
}

// 礼盒箱不进翻找态：脱战进警戒态照发 LogicState=2（尸体箱才压掉）。
func TestItemBoxWarnStillSendsLogicState(t *testing.T) {
	boxProduct(t)
	twoStepMode(t)
	withBoxTable(t, boxTestTable)
	f := newItemUseFixture(t)
	seedBag(&f.pl.roleState, "box_fixed", 0)
	openItemBox(t, f)
	want := playerPropFrame(t, "LogicState", entergen.ByteValue(logicWarning))
	b := newFrameBuilder(f.pl)
	warnLocked(f.pl, &f.pl.combat, b)
	if len(b.frames) != 1 || !bytes.Equal(b.frames[0], want) {
		t.Fatalf("礼盒箱开着时警戒态的 LogicState 帧应照发: %x", b.frames)
	}
}

// NINEYIN_BOX_OPEN=direct：回到整单直接入包的旧口径（不建视图；带读条的箱读完才入包——
// 读条结束段入包帧 + 扣件）。
func TestItemBoxDirectMode(t *testing.T) {
	boxProduct(t) // boxProduct 里设的就是 direct
	withBoxTable(t, boxTestTable)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	seedBag(st, "box_fixed", 0)
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	assertOpcodes(t, f.take(), "1e1010")
	if got := amounts(st); !reflect.DeepEqual(got, map[string]int{"box_fixed": 1}) || f.pl.openLoot != nil || !f.busy() {
		t.Fatalf("direct 口径带读条的箱受理时只起读条（读完才入包）: %v", got)
	}
	f.finish(t)
	assertOpcodes(t, f.take(), "1e1010"+"191819"+"191819"+"1919")
	if got := amounts(st); !reflect.DeepEqual(got, map[string]int{"gift_a": 2, "gift_b": 1}) || f.pl.openLoot != nil {
		t.Fatalf("direct 口径读完应整单入包: %v", got)
	}
}

// 关箱时续推队列里还没上视图的行也一并结算（不丢）：视图里的行与队列里的行都直接
// 入包、各回 m1 8910，箱子扣掉。
func TestItemBoxCloseSettlesQueuedRows(t *testing.T) {
	withPagesBox(t)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	seedBag(st, "box_pages", 0)
	openItemBox(t, f)
	for slot := int32(16); slot >= 2; slot-- {
		f.s.dispatchCustom(f.pl, pickMsg(slot))
		f.take()
	}
	if box := f.pl.openLoot; box == nil || box.item == nil || len(box.slots) != 1 || len(box.item.queue) != 4 {
		t.Fatalf("前置：视图里剩第 1 格、续推队列 4 行: %+v", box)
	}

	f.s.dispatchCustom(f.pl, closeBoxMsg())
	frames := f.take()
	// 0x16 → 扣件对 → 5 行入包（视图里的 p01 + 队列里的 p17..p20）各一组「背包行 → m1」。
	assertOpcodes(t, frames, "16"+"1919"+strings.Repeat("1918191e", 5))
	if !bytes.Equal(frames[0], mustHex(t, officialView80Delete)) {
		t.Fatalf("关箱应先撤视图: %x", frames[0])
	}
	for _, frame := range frames[2:] {
		if frame[0] == 0x1e && gotNoticeAmount(t, frame) != 1 {
			t.Fatalf("每行一件: %x", frame)
		}
	}
	if got := len(st.BagItems); got != 20 || amounts(st)["box_pages"] != 0 || f.pl.openLoot != nil {
		t.Fatalf("关箱后 20 件都应在包里、箱子扣掉: rows=%d bag=%v", got, amounts(st))
	}
	for i := 1; i <= 20; i++ {
		if amounts(st)["p"+twoDigits(i)] != 1 {
			t.Fatalf("p%s 应各 1 件（没拾的不丢）: %v", twoDigits(i), amounts(st))
		}
	}
}

// 可堆叠物按模板行 MaxAmount 分格（lootBoxAddItem 同口径）：MaxAmount=1 的 3 件出
// 3 格，逐格入包。
func TestItemBoxSplitsByMaxAmount(t *testing.T) {
	boxProduct(t)
	twoStepMode(t)
	withBoxTable(t, `<ItemBoxes><Box id="box_fixed"><Item id="gift_b" amount="3"/></Box></ItemBoxes>`)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	seedBag(st, "box_fixed", 0)
	frames := openItemBox(t, f)
	if rows := view80Rows(t, frames); !reflect.DeepEqual(rows, []int{1, 2, 3}) {
		t.Fatalf("3 件不可堆叠物应分 3 格: %v", rows)
	}
	for _, slot := range []int32{3, 2} {
		f.s.dispatchCustom(f.pl, pickMsg(slot))
		assertOpcodes(t, f.take(), "19"+"191819"+"1e")
	}
	f.s.dispatchCustom(f.pl, pickMsg(1))
	frames = f.take()
	assertOpcodes(t, frames, "19"+"16"+"191819"+"1e"+"1919")
	if gotNoticeAmount(t, frames[5]) != 1 {
		t.Fatalf("每格一件: %x", frames[5])
	}
	if got := amounts(st); !reflect.DeepEqual(got, map[string]int{"gift_b": 3}) || f.pl.openLoot != nil {
		t.Fatalf("分格拾取后背包异常: %v", got)
	}
}

// 连用 2 件的瞬时箱：只开一件——两段式的箱子拾空 / 关箱才扣，连不上下一件（否则
// 第二件一受理就把第一箱关掉、没拾的直接入包）。余下 1 件留在包里。
func TestItemBoxChainOpensOne(t *testing.T) {
	boxProduct(t)
	twoStepMode(t)
	withBoxTable(t, boxTestTable)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	st.BagItems = []rolestate.BagItem{{Slot: 3, ConfigID: "box_special", ItemType: 2102, ViewID: 1, Amount: 2, MaxAmount: 5, Seq: 100}}
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 2))
	frames := f.take()
	if n := len(frames); n < 3 || !bytes.Equal(frames[n-2], mustHex(t, officialView80Create)) ||
		!frameContains(frames[n-1:], []byte("gift_a")) {
		t.Fatalf("应开出一箱: %x", frames)
	}
	box := f.pl.openLoot
	if box == nil || box.item == nil || box.item.configID != "box_special" || len(box.slots) != 1 {
		t.Fatalf("连用 2 件只应开着第一件: %+v", box)
	}
	if got := amounts(st); got["gift_a"] != 0 || got["box_special"] != 2 {
		t.Fatalf("箱里的东西没拾不该入包、箱子不扣: %v", got)
	}
	if f.pl.itemUse != nil {
		t.Fatal("瞬时箱不应留读条流")
	}
}

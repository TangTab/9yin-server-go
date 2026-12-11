package fssoloworld

// gmbag_test.go gm bag（gmbag.go）：列背包行协议（页序 / 格序 / 显示名三个来源 /
// 不可丢弃与扩容包标 / 名里的竖线 / 装备域只给装备页的行且按行帧口径）、删整组
// （删行对）、删部分（减堆三元组）、GM
// 不受 CantDelete 拦、拒收面（缺参 / 非数字 / 超量 / 空格 / 视图号不对）、扩容包
// 删除（范围内有物品拒收、腾空后可删）、每次删除都存档、显示名字表缓存、面板
// 命令行原样过 echo 分发器。

import (
	"bytes"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// gmBagProduct 微型构建产物 + 显示名字表（gm bag 用；须在夹具建好之后调——
// NINEYIN_DATA_ROOT 一设，建号要读的仓内 testdata 就不在候选里了）：
//
//	herb        内联中文名「金疮药」，可堆叠
//	quest_mark  内联名「信物」，LogicPack CantDelete（玩家自己删不掉）
//	steel_blade 码名装备，字表给「精钢刀」
//	odd_name    名里带竖线（行协议分隔符）
//	box_01      码名扩容包，字表给「小材料收藏箱」（键大写混写）
func gmBagProduct(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("path_config.xml", `<Object><Property ID="1" Type="ItemUse" Path="ItemUse.xml"/></Object>`)
	write("ItemUse.xml", `<Object>
	<Property ID="herb" script="ToolItem" ItemType="8" ViewID="1" Name="金疮药" MaxAmount="99"/>
	<Property ID="quest_mark" script="ToolItem" ItemType="1200" ViewID="1" Name="信物" LogicPack="2"/>
	<Property ID="steel_blade" script="Equipment" ItemType="1" ViewID="2" Name="steel_blade" EquipType="Blade" ColorLevel="5" Level="6"/>
	<Property ID="odd_name" script="ToolItem" ItemType="8" ViewID="3" Name="锦囊|上卷" MaxAmount="10"/>
	<Property ID="box_01" script="Bag" ItemType="31" ViewID="1" Name="box_01" Level="8"/>
</Object>`)
	write("item_logic_pack.xml", `<Object><Property ID="2" CantDelete="1" CantChuck="1"/></Object>`)
	t.Setenv("NINEYIN_ITEM_XML", dir)
	resetItemCatalog()
	t.Cleanup(resetItemCatalog)

	root := t.TempDir()
	textDir := filepath.Join(root, "text", "chineses")
	if err := os.MkdirAll(textDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(textDir, "stringname.idres"), []byte("steel_blade=精钢刀\r\nBOX_01=小材料收藏箱\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NINEYIN_DATA_ROOT", root)
	resetGMItemNames()
	t.Cleanup(resetGMItemNames)
}

// gmBagRowOf 背包行夹具。
func gmBagRowOf(slot int, configID string, page, amount int, seq int64) rolestate.BagItem {
	return rolestate.BagItem{Slot: slot, ConfigID: configID, ViewID: page, Amount: amount, Seq: seq}
}

// 列背包：四个分类页各按「背包行（格升序）→ 扩容包（扩展格升序）」；行协议
// 十六列；显示名三个来源（内联中文 / 字表 / 都没有留空）；名里的竖线换全角；
// 不可丢弃 D、扩容包 A；计时的扩容包带剩余秒与剩余小时；行帧只给装备页的那几位只有装备页
// 的行给、且按行帧口径（品质 / 耐久未记回落，等级＝实例 > 目录）；尾行计数。
func TestGmBagList(t *testing.T) {
	_, pl, _, gm := newGmDebugFixture(t)
	gmBagProduct(t)
	st := &pl.roleState
	herbStack := gmBagRowOf(9, "herb", 1, 7, 1)
	herbStack.MaxAmount = 99
	// 道具页的行存档里带着装备域：行帧不带这几位，行上也不给。
	herbStack.EquipType, herbStack.Level = "Tool", 9
	herbStack.Hardiness, herbStack.MaxHardiness = 80, 100
	st.BagItems = []rolestate.BagItem{
		{Slot: 5, ConfigID: "steel_blade", ViewID: 2, Amount: 1, Seq: 4, UID: "u-4", EquipType: "Blade",
			ItemTraits: rolestate.ItemTraits{ColorLevel: 5, Bind: 1, Hardiness: 80, MaxHardiness: 100, Level: 11}},
		{Slot: 8, ConfigID: "steel_blade", ViewID: 2, Amount: 1, Seq: 8, EquipType: "Blade"}, // 装备域全未记
		herbStack,
		gmBagRowOf(2, "herb", 1, 3, 2),
		gmBagRowOf(7, "quest_mark", 1, 1, 3),
		gmBagRowOf(12, "odd_name", 3, 1, 5),
		gmBagRowOf(20, "no_name_item", 1, 1, 6), // 目录外：无名
		gmBagRowOf(1, "task_letter", 4, 1, 7),   // 任务页
	}
	st.BagAnchors = []rolestate.BagAnchor{{Page: 1, Slot: 1, ConfigID: "box_01", Boost: 18, UID: "u-9",
		Level: 8, MaxHardiness: 100, RemainSec: 7200}} // 按小时的包：剩 2 小时整

	want := strings.Join([]string{
		">2|2|herb|金疮药|3|0|0|0||0|0|0|0|||2\r",
		">2|7|quest_mark|信物|1|0|0|0||0|0|0|0|D||3\r",
		">2|9|herb|金疮药|7|99|0|0||0|0|0|0|||1\r",
		">2|20|no_name_item||1|0|0|0||0|0|0|0|||6\r",
		">3|1|box_01|小材料收藏箱|1|1|0|0||8|2|100|7200|A|u-9|0\r",
		">121|5|steel_blade|精钢刀|1|0|1|5|Blade|11|80|100|0||u-4|4\r",
		">121|8|steel_blade|精钢刀|1|0|0|1|Blade|6|100|100|0|||8\r", // 品质 / 耐久未记：按行帧回落 1 / 100
		">123|12|odd_name|锦囊｜上卷|1|0|0|0||0|0|0|0|||5\r",
		">125|1|task_letter||1|0|0|0||0|0|0|0|||7\r",
		">gm bag acct: 物品 8 行（道具 4 装备 2 材料 1 任务 1）扩容包 1\r",
		">end\r",
	}, "")
	got := gm("bag", "acct")
	if got != want {
		t.Fatalf("列背包应答:\n got: %q\nwant: %q", got, want)
	}
	// 再列一次：字表走缓存，应答逐字节相同。
	if again := gm("bag", "acct"); again != want {
		t.Fatalf("第二次列背包应答变了:\n got: %q\nwant: %q", again, want)
	}

	// 空背包：只有尾行。
	st.BagItems, st.BagAnchors = nil, nil
	if got := gm("bag", "acct"); got != ">gm bag acct: 物品 0 行（道具 0 装备 0 材料 0 任务 0）扩容包 0\r>end\r" {
		t.Fatalf("空背包应答: %q", got)
	}
}

// 删整组＝删行对（页清位 + 镜像页清位，与客户端 msg34 丢弃同帧）；删部分＝减堆
// 三元组；装备页线缆视图 121 → 镜像 176；不可丢弃的件 GM 照删；老行的 0 件当
// 1 件删行；每次删除存一次档；回执带件名与格位。
func TestGmBagDelete(t *testing.T) {
	_, pl, frames, gm := newGmDebugFixture(t)
	gmBagProduct(t)
	saves := captureRoleSaves(t)
	st := &pl.roleState
	bag := func() []rolestate.BagItem {
		return []rolestate.BagItem{
			{Slot: 2, ConfigID: "herb", ViewID: 1, Amount: 5, MaxAmount: 99, Seq: 1},
			gmBagRowOf(5, "herb", 1, 1, 2),
			gmBagRowOf(7, "quest_mark", 1, 1, 3),
			gmBagRowOf(1, "steel_blade", 2, 1, 4),
			gmBagRowOf(3, "herb", 1, 0, 5), // 老行：0 件
		}
	}
	st.BagItems = bag()

	// 部分删除：0x19 预清 + 0x18 减堆行（Amount=3）+ 0x19 镜像清位。
	*frames = nil
	got := gm("bag", "acct", "del", "2", "2", "2")
	if got != ">gm bag acct: 已删 金疮药（herb） ×2，剩 3（视图 2 格 2）\r>end\r" {
		t.Fatalf("部分删除回执: %q", got)
	}
	if len(*frames) != 3 || (*frames)[0][0] != 0x19 || (*frames)[1][0] != 0x18 || (*frames)[2][0] != 0x19 ||
		!bytes.Equal((*frames)[0], mustHex(t, "1902000200")) || !bytes.Equal((*frames)[2], mustHex(t, "19ae000200")) {
		t.Fatalf("部分删除应为减堆三元组: % x", *frames)
	}
	if !bytes.Contains((*frames)[1], mustHex(t, "6d0703000000")) {
		t.Errorf("减堆行应携 Amount=3: % x", (*frames)[1])
	}
	if st.BagItems[0].Amount != 3 || len(st.BagItems) != 5 {
		t.Fatalf("部分删除后行状态: %+v", st.BagItems[0])
	}

	// 整组删除（不带数量）：删行对，行消失。
	*frames = nil
	if got := gm("bag", "acct", "del", "2", "5"); got != ">gm bag acct: 已删 金疮药（herb） ×1（视图 2 格 5）\r>end\r" {
		t.Fatalf("整组删除回执: %q", got)
	}
	if len(*frames) != 2 || !bytes.Equal((*frames)[0], mustHex(t, "1902000500")) ||
		!bytes.Equal((*frames)[1], mustHex(t, "19ae000500")) {
		t.Fatalf("整组删除应为删行对: % x", *frames)
	}

	// 整组删除（数量写 0 与 5 等价）：每轮从同一份背包起手。
	for _, count := range []string{"0", "5"} {
		st.BagItems = bag()
		*frames = nil
		if got := gm("bag", "acct", "del", "2", "2", count); !strings.Contains(got, "已删 金疮药（herb） ×5（视图 2 格 2）") {
			t.Fatalf("count=%s 应等同整组: %q", count, got)
		}
		if len(*frames) != 2 || len(st.BagItems) != 4 {
			t.Fatalf("count=%s 应发删行对并删掉该行: % x bag=%+v", count, *frames, st.BagItems)
		}
	}

	// 装备页：线缆视图 121 → 镜像 176；件名取字表。
	st.BagItems = bag()
	*frames = nil
	if got := gm("bag", "acct", "del", "121", "1"); got != ">gm bag acct: 已删 精钢刀（steel_blade） ×1（视图 121 格 1）\r>end\r" {
		t.Fatalf("装备页删除回执: %q", got)
	}
	if len(*frames) != 2 || !bytes.Equal((*frames)[0], mustHex(t, "1979000100")) ||
		!bytes.Equal((*frames)[1], mustHex(t, "19b0000100")) {
		t.Fatalf("装备页删除应为删行对: % x", *frames)
	}

	// 不可丢弃（LogicPack CantDelete）：玩家自己删不掉，GM 照删。
	st.BagItems = bag()
	*frames = nil
	if got := gm("bag", "acct", "del", "2", "7"); got != ">gm bag acct: 已删 信物（quest_mark） ×1（视图 2 格 7）\r>end\r" {
		t.Fatalf("不可丢弃件删除回执: %q", got)
	}
	if len(*frames) != 2 || len(st.BagItems) != 4 {
		t.Fatalf("不可丢弃件应被删掉: frames=% x bag=%+v", *frames, st.BagItems)
	}

	// 老行的 0 件：按 1 件删行。
	st.BagItems = bag()
	*frames = nil
	if got := gm("bag", "acct", "del", "2", "3"); got != ">gm bag acct: 已删 金疮药（herb） ×1（视图 2 格 3）\r>end\r" {
		t.Fatalf("0 件行删除回执: %q", got)
	}
	if len(*frames) != 2 || len(st.BagItems) != 4 {
		t.Fatalf("0 件行应被删掉: frames=% x bag=%+v", *frames, st.BagItems)
	}

	// 七次受理（部分 1 + 整组 3 + 装备 1 + 不可丢弃 1 + 0 件 1）各存一次档。
	if len(*saves) != 7 {
		t.Fatalf("每次删除应各存一次档, got %d", len(*saves))
	}
}

// 拒收面：缺参 / 多参 / 非数字 / 视图号越界回用法；超量、空格、视图号不是背包
// 页、未知子动作各回原因——都不动状态、不发帧、不存档。
func TestGmBagRejects(t *testing.T) {
	_, pl, frames, gm := newGmDebugFixture(t)
	gmBagProduct(t)
	saves := captureRoleSaves(t)
	st := &pl.roleState
	st.BagItems = []rolestate.BagItem{{Slot: 2, ConfigID: "herb", ViewID: 1, Amount: 5, Seq: 1}}
	before := *frames
	*saves = nil

	for _, args := range [][]string{
		{"del"}, {"del", "2"}, {"del", "abc", "2"}, {"del", "2", "x"}, {"del", "2", "2", "abc"},
		{"del", "2", "2", "1", "1"}, {"del", "-1", "2"}, {"del", "65536", "2"}, {"clear", "all"}, {"x"},
	} {
		if got := gm(append([]string{"bag", "acct"}, args...)...); got != gmBagUsage+">end\r" {
			t.Errorf("参数 %v 应回用法, got %q", args, got)
		}
	}
	for _, c := range []struct{ args, want string }{
		{"del 2 2 6", ">gm bag: herb 有 5 件，数量须在 1–5（不带数量＝整组）\r>end\r"},
		{"del 2 2 -1", ">gm bag: herb 有 5 件，数量须在 1–5（不带数量＝整组）\r>end\r"},
		{"del 2 2 999", ">gm bag: herb 有 5 件，数量须在 1–5（不带数量＝整组）\r>end\r"},
		{"del 2 9", ">gm bag: 视图 2 格 9 没有物品\r>end\r"},
		{"del 2 0", ">gm bag: 视图 2 格 0 没有物品\r>end\r"},
		{"del 3 1", ">gm bag: 视图 3 格 1 没有扩容包\r>end\r"},
		{"del 122 4", ">gm bag: 视图 122 格 4 没有扩容包\r>end\r"},
	} {
		if got := gm(append([]string{"bag", "acct"}, strings.Fields(c.args)...)...); got != c.want {
			t.Errorf("%s 应回 %q, got %q", c.args, c.want, got)
		}
	}
	// 视图号不是背包页 / 扩展页（纸娃娃 1、镜像页 174、扩展页之外的视图）。
	for _, view := range []string{"1", "174", "999", "4"} {
		if got := gm("bag", "acct", "del", view, "1"); got != ">gm bag: 视图号不对——背包行在 2 道具 / 121 装备 / 123 材料 / 125 任务，扩容包在 3 / 122 / 124 / 126\r>end\r" {
			t.Errorf("视图 %s 应回视图号不对, got %q", view, got)
		}
	}
	if len(st.BagItems) != 1 || st.BagItems[0].Amount != 5 || len(*frames) != len(before) || len(*saves) != 0 {
		t.Fatalf("拒收不该动状态、发帧、存档: bag=%+v frames=%d saves=%d", st.BagItems, len(*frames), len(*saves))
	}
}

// 扩容包删除：扩出的格子里还有物品 → 拒收并指名是谁；腾空后可删（不要求已
// 过期），发扩展页该格的删行帧、重排锚点到点、存档。
func TestGmBagDeleteAnchor(t *testing.T) {
	_, pl, frames, gm := newGmDebugFixture(t)
	gmBagProduct(t)
	saves := captureRoleSaves(t)
	st := &pl.roleState
	st.BagAnchors = []rolestate.BagAnchor{{Page: 3, Slot: 1, ConfigID: "box_01", Boost: 18, UID: "u-9"}} // 扩出格 19..36
	st.BagItems = []rolestate.BagItem{
		gmBagRowOf(19, "herb", 3, 1, 1), // 在包扩出的范围里
		gmBagRowOf(3, "herb", 3, 1, 2),  // 基础格：不挡
	}

	// 范围里有物品：拒收，不动状态。
	*frames = nil
	want := ">gm bag: 扩容包 小材料收藏箱（box_01） 扩出的格子 19–36 里还有物品：金疮药（herb）（格 19）——先删它\r>end\r"
	if got := gm("bag", "acct", "del", "124", "1"); got != want {
		t.Fatalf("范围里有物品应拒收: %q", got)
	}
	if len(*frames) != 0 || len(*saves) != 0 || len(st.BagAnchors) != 1 {
		t.Fatalf("拒收不该发帧、存档、动锚点: frames=%d saves=%d anchors=%+v", len(*frames), len(*saves), st.BagAnchors)
	}

	// 删掉范围里的物品后：包可删——扩展页（视图 124）该格 0x19。
	if got := gm("bag", "acct", "del", "123", "19"); !strings.Contains(got, "已删 金疮药（herb） ×1（视图 123 格 19）") {
		t.Fatalf("先删范围内的物品: %q", got)
	}
	pl.anchorDeadline.Store(time.Now().Add(time.Hour).Unix())
	*frames = nil
	if got := gm("bag", "acct", "del", "124", "1"); got != ">gm bag acct: 已删扩容包 小材料收藏箱（box_01），收回 18 格（视图 124 格 1）\r>end\r" {
		t.Fatalf("删扩容包回执: %q", got)
	}
	if len(*frames) != 1 || !bytes.Equal((*frames)[0], mustHex(t, "197c000100")) {
		t.Fatalf("删扩容包应发扩展页该格删行帧: % x", *frames)
	}
	if len(st.BagAnchors) != 0 || len(*saves) != 2 {
		t.Fatalf("锚点应已删并存档: anchors=%+v saves=%d", st.BagAnchors, len(*saves))
	}
	if deadline := pl.anchorDeadline.Load(); deadline != 0 {
		t.Fatalf("没有计时锚点了，到点应清零, got %d", deadline)
	}
	// 再删一次：没有扩容包。
	if got := gm("bag", "acct", "del", "124", "1"); got != ">gm bag: 视图 124 格 1 没有扩容包\r>end\r" {
		t.Fatalf("重复删除应答: %q", got)
	}
}

// 显示名字表缓存：查到的与查不到的都记住，同一批键再问不读盘；新键才扫一趟。
func TestGMItemDisplayNamesCache(t *testing.T) {
	root := t.TempDir()
	textDir := filepath.Join(root, "text", "chineses")
	if err := os.MkdirAll(textDir, 0o755); err != nil {
		t.Fatal(err)
	}
	idres := filepath.Join(textDir, "stringname.idres")
	v1 := []byte("// 注释\r\nsteel_blade=精钢刀\r\nherb=金疮药\r\n")
	if err := os.WriteFile(idres, v1, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NINEYIN_DATA_ROOT", root)
	resetGMItemNames()
	t.Cleanup(resetGMItemNames)
	ask := func(ids ...string) map[string]bool {
		out := map[string]bool{}
		for _, id := range ids {
			out[id] = true
		}
		return out
	}

	if got := gmItemDisplayNames(ask("steel_blade", "nope")); len(got) != 1 || got["steel_blade"] != "精钢刀" {
		t.Fatalf("首问: %v", got)
	}
	// 字表改了：老键仍答缓存的值（不重读），没问过的键不在这份缓存里。
	if err := os.WriteFile(idres, []byte("steel_blade=改名刀\r\nbox_01=小箱\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := gmItemDisplayNames(ask("steel_blade")); len(got) != 1 || got["steel_blade"] != "精钢刀" {
		t.Fatalf("查到的键应记住不重读: %v", got)
	}
	if got := gmItemDisplayNames(ask("box_01")); len(got) != 1 || got["box_01"] != "小箱" {
		t.Fatalf("新键应扫一趟字表: %v", got)
	}
	// 这份字表里没有 herb：记为查不到。
	if got := gmItemDisplayNames(ask("herb")); len(got) != 0 {
		t.Fatalf("字表里没有的键: %v", got)
	}
	// 没查到的键也记住：字表补回来（v1 里有 herb）后不再为它重扫。
	if err := os.WriteFile(idres, v1, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := gmItemDisplayNames(ask("nope", "herb")); len(got) != 0 {
		t.Fatalf("查不到的键应记住: %v", got)
	}

	// 数据根没有字表：全部记为查不到；换数据根后缓存重来。
	bare := t.TempDir()
	t.Setenv("NINEYIN_DATA_ROOT", bare)
	if got := gmItemDisplayNames(ask("steel_blade")); len(got) != 0 {
		t.Fatalf("没有字表应全查不到: %v", got)
	}
	t.Setenv("NINEYIN_DATA_ROOT", root)
	if err := os.WriteFile(idres, []byte("steel_blade=换根后的刀\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := gmItemDisplayNames(ask("steel_blade")); len(got) != 1 || got["steel_blade"] != "换根后的刀" {
		t.Fatalf("换数据根后应重读: %v", got)
	}
}

// 面板「背包」子页生成的命令行（gmpanel/jstest/bag_subpage.mjs 钉的是同一份
// 清单）原样过 echo 分发器：列背包的应答带计数行、删除的应答以「>gm bag <who>:
// 」开头，都以 >end 收尾，不是用法行。
func TestGmBagAcceptsPanelLines(t *testing.T) {
	s, pl, _, _ := newGmDebugFixture(t)
	gmBagProduct(t)
	s.players.SetupPlayerName(pl.Conn1, pl.Conn2, "岳绮丝")
	for _, line := range []string{
		"gm bag 岳绮丝", "gm bag 岳绮丝 del 2 5", "gm bag 岳绮丝 del 2 5 2", "gm bag 岳绮丝 del 121 3 1",
	} {
		// 每条命令打的都是同一份背包（上一条删掉的要补回来）。
		pl.roleState.BagItems = []rolestate.BagItem{
			{Slot: 5, ConfigID: "herb", ViewID: 1, Amount: 5, Seq: 1},
			gmBagRowOf(3, "steel_blade", 2, 1, 2),
		}
		client, server := net.Pipe()
		done := make(chan struct{})
		go func() {
			(&EchoConsole{srv: s}).command(server, line)
			server.Close()
			close(done)
		}()
		out, _ := io.ReadAll(client)
		client.Close()
		<-done
		got := string(out)
		if !strings.HasSuffix(got, "\r>end\r") || strings.HasPrefix(got, ">usage:") {
			t.Errorf("%s 应回执而非用法行, got %q", line, got)
		}
		if line == "gm bag 岳绮丝" {
			if !strings.Contains(got, ">gm bag 岳绮丝: 物品 2 行（道具 1 装备 1 材料 0 任务 0）扩容包 0\r") {
				t.Errorf("%s 应答应带计数行, got %q", line, got)
			}
		} else if !strings.HasPrefix(got, ">gm bag 岳绮丝: ") {
			t.Errorf("%s 应回执 \">gm bag 岳绮丝: \" 开头, got %q", line, got)
		}
	}
}

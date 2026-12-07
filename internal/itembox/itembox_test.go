package itembox

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// repoTable 仓内 testdata/ini/Item/item_boxes.xml（数据根散文件，经资源仓读）。
func repoTable(t *testing.T) *Table {
	t.Helper()
	table, err := Resolve()
	if err != nil {
		t.Fatalf("仓内配置应可解析: %v", err)
	}
	if table == nil {
		t.Fatal("仓内配置解析出 nil 表")
	}
	return table
}

// 仓内表：规模与生成器统计对齐（tools/boxgen 按客户端描述还原的 box_contents.xml
// 6,933 箱 / 18,307 条；2026-12-05 网搜公告定稿＋11 箱 / 55 条（47 道具行＋8 特殊行）；
// 分布兜底（tools/boxgen/overrides_distribution.xml，周年顶格版）786 箱 / 2,611 条
// （12-07 让位给招式族 107 箱）；招式族定稿（tools/boxgen/overrides_skill.xml，12-07 按说明
// 扩到全部开包族箱）＋1,069 箱 / 10,491 条＝ 8,799 箱 / 31,464 条，剔除 8 条箱子互含成环的
// 条目后 8,793 箱 / 31,456 条；drops_mvp.json 里被箱类行引用到的 40 包 / 330 条；
// 兜底阶梯 4 条）。
func TestRepoTable(t *testing.T) {
	table := repoTable(t)
	if got, want := table.Size(), (Size{Boxes: 8793, Rewards: 31456, Specials: 8, Packages: 40, Entries: 330, FallbackLen: 4}); got != want {
		t.Fatalf("仓内表规模异常: %+v", got)
	}
	if src := table.Source(); !strings.HasPrefix(src, "item_boxes:") || !strings.Contains(src, "item_boxes.xml") {
		t.Fatalf("来源描述应带路径: %q", src)
	}
	// 描述清单：施毒石礼包「右键点击打开，可以获得20个施毒石」。
	if got := table.Contents("9ygc_huodong_001"); len(got) != 1 || got[0] != (Reward{Item: "ronghe_50003", Amount: 20}) {
		t.Fatalf("箱内容对照异常: %+v", got)
	}
	// 网搜公告定稿（overrides.xml）：清明礼包（32440）＝道具三行＋名俊 30 天＋修为 100 万。
	if got := table.Contents("box_qingming_0001"); len(got) != 5 ||
		got[0] != (Reward{Item: "ride_windrunner_001", Amount: 1}) ||
		got[1] != (Reward{Item: "fixitem_002", Amount: 500}) ||
		got[2] != (Reward{Item: "backtown_tool", Amount: 20}) ||
		got[3] != (Reward{Kind: "vip", Amount: 30}) ||
		got[4] != (Reward{Kind: "faculty", Amount: 1000000}) {
		t.Fatalf("清明礼包对照异常: %+v", got)
	}
	// 内功层页包：「右键打开可获得第73-81层书页」→ 凌云心经第 73～81 层九页。
	if got := table.Contents("box_drop_books_ng_book_cf_73_81"); len(got) != 9 || got[0] != (Reward{Item: "ng_book_cf_00273_fc_jh_2y", Amount: 1}) ||
		got[8] != (Reward{Item: "ng_book_cf_00281_fc_jh_2y", Amount: 1}) {
		t.Fatalf("内功层页包异常: %+v", got)
	}
	// 武学套装包：捻花功古谱礼包（入门篇）→ 七招各两页入门篇。
	if got := table.Contents("huodong_lzs_002"); len(got) != 14 || got[0] != (Reward{Item: "book_CS_sl_lzs0101", Amount: 1}) {
		t.Fatalf("武学套装包异常: %+v", got)
	}
	if got := table.Pack("comb_ai_drop_box_chinajoy_2026_giftbox"); len(got) != 4 || got[0] != (Entry{Item: "yaopin_00100", Min: 1, Max: 3, Weight: 50}) {
		t.Fatalf("权重包异常: %+v", got)
	}
	// 兜底阶梯：2433 dropFallbackLadder 原样（箱包偏高档）。
	if got := table.Fallback(); len(got) != 4 || got[3] != (Entry{Item: "yaopin_00700", Min: 1, Max: 1, Weight: 5}) {
		t.Fatalf("兜底阶梯异常: %+v", got)
	}
	// 源表里把自身列进内容物的箱：金猪送福礼包只剩稀世珍宝箱。
	if got := table.Contents("box_201900124_goldpiggift"); len(got) != 1 || got[0].Item != "box_power_redeem_fc" {
		t.Fatalf("金猪送福礼包应只剩稀世珍宝箱: %+v", got)
	}
	// 互含成环的条目剔除、不成环的嵌套链保留：新春福利包（一）↔（二）互含的两条
	// 剔掉，两箱各自其余内容物与（二）→（三）→（四）的链原样。
	one, two := table.Contents("box_sxfclb_fc_001"), table.Contents("box_sxfclb_fc_002")
	if len(one) != 3 || len(two) != 3 {
		t.Fatalf("互含成环的箱应只剔成环条目: %+v %+v", one, two)
	}
	for _, reward := range append(one, two...) {
		if reward.Item == "box_sxfclb_fc_001" || reward.Item == "box_sxfclb_fc_002" {
			t.Fatalf("成环条目应被剔除: %+v", reward)
		}
	}
	if got := table.Contents("box_sxfclb_fc_003"); len(got) != 4 || got[3] != (Reward{Item: "box_sxfclb_fc_004", Amount: 1}) {
		t.Fatalf("不成环的嵌套链应保留: %+v", got)
	}
}

// 不变量：仓内表里没有箱把自身列进内容物（互含成环由生成器在图上剔，这里
// 兜最直接的——开了扣 1 件又发回自身，无限刷）。
func TestRepoTableNoSelfReference(t *testing.T) {
	for key, list := range repoTable(t).boxes {
		for _, reward := range list {
			if strings.ToLower(reward.Item) == key {
				t.Fatalf("箱 %s 把自身列进了内容物", key)
			}
		}
	}
}

// 键不分大小写（ItemBox 行 ID 1,231 个含大写）；返回值是拷贝，改不到表。
func TestLookupCaseInsensitiveAndCopied(t *testing.T) {
	table := repoTable(t)
	if got := table.Contents("BOX_DXXD_MA_DWXS_02"); len(got) == 0 {
		t.Fatal("大写箱 ID 应命中 box_dxxd_ma_dwxs_02")
	} else {
		got[0].Amount = -1
		if again := table.Contents("box_dxxd_ma_dwxs_02"); again[0].Amount == -1 {
			t.Fatal("Contents 应返回拷贝")
		}
	}
	if got := table.Pack(" COMB_AI_DROP_BOX_CHINAJOY_2026_GIFTBOX "); len(got) != 4 {
		t.Fatalf("大写包 ID 应命中: %+v", got)
	} else {
		got[0].Weight = -1
		if again := table.Pack("comb_ai_drop_box_chinajoy_2026_giftbox"); again[0].Weight == -1 {
			t.Fatal("Pack 应返回拷贝")
		}
	}
	if table.Contents("no_such_box") != nil || table.Pack("drop_x") != nil {
		t.Fatal("未知键应为 nil")
	}
	var nilTable *Table
	if nilTable.Contents("x") != nil || nilTable.Pack("x") != nil || nilTable.Fallback() != nil || nilTable.Size() != (Size{}) || nilTable.Source() != "" {
		t.Fatal("nil 表查询应恒空")
	}
}

// 没有内置回落：Load 读不到 / 解不动都报错；Resolve 缺档报错并负面缓存；
// NINEYIN_ITEM_BOXES 显式覆盖压过数据根候选。
func TestLoadAndResolveErrors(t *testing.T) {
	t.Cleanup(reset)
	dir := t.TempDir()
	missing := filepath.Join(dir, "ini", "Item", "item_boxes.xml")
	if _, err := Load(missing); err == nil {
		t.Fatal("读不到文件应报错")
	}
	broken := filepath.Join(dir, "broken.xml")
	if err := os.WriteFile(broken, []byte(`<ItemBoxes><Box id="a"><Item id="x" amount="0"/></Box></ItemBoxes>`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(broken); err == nil || !strings.Contains(err.Error(), "broken.xml") {
		t.Fatalf("解不动应报错并带路径: %v", err)
	}
	good := filepath.Join(dir, "good.xml")
	if err := os.WriteFile(good, []byte(`<ItemBoxes><Box id="a"><Item id="x" amount="2"/></Box><Fallback><Item id="f" min="1" max="1" weight="1"/></Fallback></ItemBoxes>`), 0o644); err != nil {
		t.Fatal(err)
	}
	table, err := Load(good)
	if err != nil || len(table.Contents("a")) != 1 || table.Source() != "item_boxes:"+good {
		t.Fatalf("Load 应解析并记来源: %v %q", err, table.Source())
	}

	// 显式覆盖：只认它，缺了也不回落到数据根候选。
	t.Setenv(explicitEnv, good)
	reset()
	if table, err = Resolve(); err != nil || table.Source() != "item_boxes:"+good {
		t.Fatalf("显式覆盖应生效: %v %q", err, table.Source())
	}
	if again, _ := Resolve(); again != table {
		t.Fatal("Resolve 应缓存同一张表")
	}
	t.Setenv(explicitEnv, missing)
	reset()
	if table, err = Resolve(); table != nil || err == nil || !strings.Contains(err.Error(), "item_boxes.xml") {
		t.Fatalf("显式文件缺席应报错不回落: %v %v", table, err)
	}
	t.Setenv(explicitEnv, broken)
	reset()
	if table, err = Resolve(); table != nil || err == nil {
		t.Fatalf("显式文件解不动应报错: %v %v", table, err)
	}

	// 数据根候选全缺：工作目录切到没有层文件 / Res / testdata 的临时目录，
	// NINEYIN_DATA_ROOT 也指向空目录（它只是排首位，不是排他——logicclass 同
	// 款），报错点名文件位置，并负面缓存。
	t.Setenv(explicitEnv, "")
	t.Chdir(t.TempDir())
	t.Setenv(dataRootEnv, t.TempDir())
	reset()
	if table, err = Resolve(); table != nil || err == nil || !strings.Contains(err.Error(), "ini") || !strings.Contains(err.Error(), "Item") {
		t.Fatalf("数据根缺档应报错并点名路径: table=%v err=%v", table != nil, err)
	}
	if _, err = Resolve(); err == nil {
		t.Fatal("缺档应负面缓存（第二次仍报错）")
	}
}

// 坏行响亮失败：配置是生成物，不静默丢条目。
func TestParseRejectsBadRows(t *testing.T) {
	cases := map[string]string{
		"重复箱键":      `<ItemBoxes><Box id="a"><Item id="x" amount="1"/></Box><Box id="A"><Item id="y" amount="1"/></Box></ItemBoxes>`,
		"空箱 ID":     `<ItemBoxes><Box id=""><Item id="x" amount="1"/></Box></ItemBoxes>`,
		"箱数量非正":     `<ItemBoxes><Box id="a"><Item id="x" amount="0"/></Box></ItemBoxes>`,
		"箱条目空 ID":   `<ItemBoxes><Box id="a"><Item id="" amount="1"/></Box></ItemBoxes>`,
		"包权重非正":     `<ItemBoxes><Package id="p"><Item id="x" min="1" max="1" weight="0"/></Package></ItemBoxes>`,
		"包区间倒置":     `<ItemBoxes><Package id="p"><Item id="x" min="3" max="1" weight="1"/></Package></ItemBoxes>`,
		"兜底 min 非正": `<ItemBoxes><Fallback><Item id="x" min="0" max="1" weight="1"/></Fallback></ItemBoxes>`,
		"数量非整数":     `<ItemBoxes><Box id="a"><Item id="x" amount="many"/></Box></ItemBoxes>`,
	}
	for name, xml := range cases {
		if _, err := Parse([]byte(xml)); err == nil {
			t.Errorf("%s：应报错", name)
		}
	}
	// 空兜底合法（＝缺包的箱拒收）；缺省零值表可查。
	table, err := Parse([]byte(`<ItemBoxes><Box id="A"><Item id="x" amount="2"/></Box><Package id="P"><Item id="x" min="1" max="4" weight="9"/></Package></ItemBoxes>`))
	if err != nil {
		t.Fatal(err)
	}
	if table.Fallback() != nil || len(table.Fallback()) != 0 || len(table.Pack("p")) != 1 || table.Size() != (Size{Boxes: 1, Rewards: 1, Packages: 1, Entries: 1}) {
		t.Fatalf("解析结果异常: %+v fallback=%v", table.Size(), table.Fallback())
	}
	if _, err := Parse([]byte(`<Other/>`)); err == nil {
		t.Fatal("根元素不符应报错")
	}
}

// 特殊行：与 Item 并列解析进固定清单；kind 白名单外 / 数量非正响亮失败；
// Fixed 透传 Kind；Size 里 Specials 含在 Rewards 内单列。
func TestParseSpecialRows(t *testing.T) {
	table, err := Parse([]byte(`<ItemBoxes><Box id="vip_pack"><Item id="x" amount="2"/><Special kind="vip" amount="30"/><Special kind="money" amount="500"/></Box></ItemBoxes>`))
	if err != nil {
		t.Fatal(err)
	}
	got := table.Contents("VIP_PACK")
	want := []Reward{{Item: "x", Amount: 2}, {Kind: "vip", Amount: 30}, {Kind: "money", Amount: 500}}
	if len(got) != len(want) {
		t.Fatalf("特殊行应并列进固定清单: %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("特殊行解析异常: 得 %+v 期望 %+v", got, want)
		}
	}
	if size := table.Size(); size != (Size{Boxes: 1, Rewards: 3, Specials: 2}) {
		t.Fatalf("Specials 应含在 Rewards 内单列: %+v", size)
	}
	grants := Fixed(got)
	if grants[1] != (Grant{Kind: "vip", Amount: 30}) || grants[2] != (Grant{Kind: "money", Amount: 500}) {
		t.Fatalf("Fixed 应透传 Kind: %+v", grants)
	}
	for name, xml := range map[string]string{
		"kind 不在白名单": `<ItemBoxes><Box id="a"><Special kind="gold" amount="1"/></Box></ItemBoxes>`,
		"特殊行数量非正":    `<ItemBoxes><Box id="a"><Special kind="vip" amount="0"/></Box></ItemBoxes>`,
		"特殊行数量超上限":   `<ItemBoxes><Box id="a"><Special kind="vip" amount="3000000000"/></Box></ItemBoxes>`,
	} {
		if _, err := Parse([]byte(xml)); err == nil {
			t.Errorf("%s：应报错", name)
			continue
		} else if name == "kind 不在白名单" && !strings.Contains(err.Error(), "faculty, money, vip, zhenqi") {
			t.Errorf("白名单报错应列出可用的 kind: %v", err)
		}
	}
	// Merge 按 Item＋Kind 认件：特殊行的 Item 都是空串，不同 kind 不能并成一条。
	merged := Merge(nil, Grant{Kind: "vip", Amount: 30}, Grant{Kind: "faculty", Amount: 100}, Grant{Kind: "vip", Amount: 5})
	wantMerge := []Grant{{Kind: "vip", Amount: 35}, {Kind: "faculty", Amount: 100}}
	if len(merged) != len(wantMerge) {
		t.Fatalf("不同 kind 的特殊行不应合并: %+v", merged)
	}
	for i := range wantMerge {
		if merged[i] != wantMerge[i] {
			t.Fatalf("同 kind 相加、不同 kind 分列: 得 %+v 期望 %+v", merged, wantMerge)
		}
	}
}

// 2433 DropPacks.roll 同算法（rolls=1）：第 1 掷按累计权重选条目，第 2 掷
// 定数量（区间宽度 1 时不掷）；边界 r→1 落最后一条）。
func TestRollPicksByWeightAndAmount(t *testing.T) {
	entries := []Entry{{Item: "a", Min: 1, Max: 1, Weight: 1}, {Item: "b", Min: 2, Max: 3, Weight: 3}}
	seq := func(values ...float64) func() float64 {
		i := 0
		return func() float64 {
			v := values[i]
			i++
			return v
		}
	}
	if got := Roll(entries, seq(0)); len(got) != 1 || got[0] != (Grant{Item: "a", Amount: 1}) {
		t.Fatalf("r=0 应选首条且数量 1: %+v", got)
	}
	if got := Roll(entries, seq(0.25, 0)); len(got) != 1 || got[0] != (Grant{Item: "b", Amount: 2}) {
		t.Fatalf("r=0.25 应选 b 且数量 2: %+v", got)
	}
	if got := Roll(entries, seq(0.99, 0.999)); len(got) != 1 || got[0] != (Grant{Item: "b", Amount: 3}) {
		t.Fatalf("r=0.99 应选 b 且数量 3: %+v", got)
	}
	if got := Roll(entries, seq(0.999, 0.5)); len(got) != 1 || got[0] != (Grant{Item: "b", Amount: 3}) {
		t.Fatalf("区间中点应数量 3（2+int(0.5*2)）: %+v", got)
	}
	if Roll(nil, seq(0)) != nil || Roll([]Entry{{Item: "a", Weight: 0, Min: 1, Max: 1}}, seq(0)) != nil || Roll(entries, nil) != nil {
		t.Fatal("无有效权重 / 无随机源应返回 nil")
	}
	// 只有一条：任意 r 都是它。
	if got := Roll([]Entry{{Item: "only", Min: 1, Max: 2, Weight: 7}}, seq(0.999999, 0.999999)); len(got) != 1 || got[0].Amount != 2 {
		t.Fatalf("单条包应夹回区间: %+v", got)
	}
}

func TestFixedAndMerge(t *testing.T) {
	grants := Fixed([]Reward{{Item: "x", Amount: 2}, {Item: "y", Amount: 1}})
	grants = Merge(grants, Grant{Item: "x", Amount: 3}, Grant{Item: "z", Amount: 1})
	want := []Grant{{Item: "x", Amount: 5}, {Item: "y", Amount: 1}, {Item: "z", Amount: 1}}
	if len(grants) != len(want) {
		t.Fatalf("合并应同物品相加、首见顺序: %+v", grants)
	}
	for i := range want {
		if grants[i] != want[i] {
			t.Fatalf("合并应同物品相加、首见顺序: 得 %+v 期望 %+v", grants, want)
		}
	}
	if got := Merge(nil, Grant{Item: "k", Amount: 1}); len(got) != 1 || got[0].Item != "k" {
		t.Fatalf("nil 起点应可直接合并: %+v", got)
	}
}

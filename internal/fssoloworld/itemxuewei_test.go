package fssoloworld

// itemxuewei_test.go 穴位道具的宿主接线（itemxuewei.go）：msg31 受理帧序（读条
// 3800ms → 尾段：修为帧 → View44 行 / 武技点 或 RonghuiLevel → m1 → 扣件）、
// 拒绝分支的提示、类树分派与数据形态回落、GM item。
//
// 夹具＝经脉宿主夹具（withJingMaiHost：穴位 xw_1001「穴一」冲开奖励武技点 2）
// 加穴位 xw_1002「穴二」、融汇重条件 19（穴一恰 1 重）与七件穴位道具；物品目录
// 是微型构建产物（功能包 136＝读条 3800ms、动作 xl_ng_succeed_02）。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// xueWeiItemToolRows 夹具 tool_item.ini 里的穴位道具行（经脉目录那一侧）。
const xueWeiItemToolRows = "[xwtool_open]\nscript=XueWeiItem\nName=灵枢遗策·穴一\nXueweiID=xw_1001\nCostFac=50\n" +
	"[xwtool_open2]\nscript=XueWeiItem\nName=灵枢遗策·穴二\nXueweiID=xw_1002\nCostFac=30\n" +
	"[xwtool_open_cond]\nscript=XueWeiItem\nName=有条件的穴二\nXueweiID=xw_1002\nCostFac=10\nUseCondition=19\n" +
	"[xwtool_raise2]\nscript=XueWeiItem\nName=穴位-穴一2\nXueweiID=xw_1001\nCostFac=20\nModifyType=1\nModifyLevel=2\nUseCondition=19\n" +
	"[xwtool_raise3]\nscript=XueWeiItem\nName=穴位-穴一3\nXueweiID=xw_1001\nCostFac=20\nModifyType=1\nModifyLevel=3\n" +
	"[xwtool_raise_x2]\nscript=XueWeiItem\nName=穴位-穴二2\nXueweiID=xw_1002\nCostFac=20\nModifyType=1\nModifyLevel=2\n" +
	"[xwtool_ticket]\nscript=XueWeiItem\nName=正脉第一穴位开通道具\n"

// xueWeiItemProduct 微型构建产物（物品目录那一侧；功能包 136 读条 3800ms）。
func xueWeiItemProduct(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	rows := ""
	for id, xueWei := range map[string]string{
		"xwtool_open": "xw_1001", "xwtool_open2": "xw_1002", "xwtool_open_cond": "xw_1002",
		"xwtool_raise2": "xw_1001", "xwtool_raise3": "xw_1001", "xwtool_raise_x2": "xw_1002",
	} {
		rows += `<Property ID="` + id + `" script="XueWeiItem" ItemType="1701" ViewID="1" Name="x" FuncPack="136" XueweiID="` + xueWei + `"/>`
	}
	for name, body := range map[string]string{
		"path_config.xml":      `<Object><Property ID="1" Type="ItemUse" Path="ItemUse.xml"/></Object>`,
		"ItemUse.xml":          `<Object>` + rows + `<Property ID="xwtool_ticket" script="XueWeiItem" ItemType="1150" ViewID="1" Name="凭证" FuncPack="1"/></Object>`,
		"item_func_static.xml": `<Object><Property ID="1" PrepareTime="1000"/><Property ID="136" PrepareAction="xl_ng_succeed_02" PrepareTime="3800"/></Object>`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("NINEYIN_ITEM_XML", dir)
	resetItemCatalog()
}

// xueWeiItemHostFiles 经脉宿主夹具 + 穴二 + 条件（10＝穴一已打通、19＝穴一融汇
// 恰 1 重）+ 穴位道具行；jm_a 第 2 层加一道门槛（条件 10），给「层上限」用例用。
func xueWeiItemHostFiles() map[string]string {
	files := jingMaiHostFixtureFiles()
	files["share/skill/xuewei/xuewei.ini"] += "[xw_1002]\nItemType=1004\nName=穴二\nStaticData=8\nscript=XueWei\n"
	files["share/skill/xuewei/xuewei_static.ini"] += "[8]\nMinVarPropNo=1010108\nMaxVarPropNo=1010108\n"
	files["share/rule/condition.ini"] = "[10]\nType=3\nName=XueWeiContainer\nPara1=xw_1001\nPara2=Level\nmin=1\n" +
		"[19]\nType=3\nName=XueWeiContainer\nPara1=xw_1001\nPara2=RonghuiLevel\nmin=1\nmax=1\n"
	files["share/faculty/wuxuelevelinfo.ini"] = strings.Replace(files["share/faculty/wuxuelevelinfo.ini"],
		"r=2,200,43,", "r=2,200,43,10", 1)
	files["share/item/tool_item.ini"] += xueWeiItemToolRows
	return files
}

func withXueWeiItemHost(t *testing.T) *skillFixture {
	t.Helper()
	xueWeiItemProduct(t)
	f := withJingMaiHostFiles(t, xueWeiItemHostFiles())
	if f.s.itemCatalogOf() == nil {
		t.Fatal("夹具物品目录装载失败")
	}
	return f
}

// finishItem 手动驱动道具读条结束（定时器走真实时钟，测试直接触发）。
func (f *skillFixture) finishItem(t *testing.T) {
	t.Helper()
	f.pl.itemUseMu.Lock()
	flow := f.pl.itemUse
	f.pl.itemUseMu.Unlock()
	if flow == nil {
		t.Fatal("无进行中的读条流")
	}
	f.s.finishItemUse(f.pl, flow)
}

func (f *skillFixture) itemBusy() bool {
	f.pl.itemUseMu.Lock()
	defer f.pl.itemUseMu.Unlock()
	return f.pl.itemUse != nil
}

// TestXueWeiItemUseFlow 右键：受理＝读条流 + 行上锁 + 动作（读完才落定）；尾段
// ＝修为余额 → 穴位行 / 武技点（或 RonghuiLevel）→ m1 → 扣件对。拒绝分支各一帧
// 提示，不读条不扣件。
func TestXueWeiItemUseFlow(t *testing.T) {
	f := withXueWeiItemHost(t)
	s, pl := f.s, f.pl
	st := &pl.roleState
	st.Faculty = 100
	row := func(slot int, id string) rolestate.BagItem {
		return rolestate.BagItem{Slot: slot, ConfigID: id, ItemType: 1701, ViewID: 1, Amount: 1, Seq: int64(slot)}
	}
	bag := []rolestate.BagItem{row(3, "xwtool_open"), row(4, "xwtool_open"), row(5, "xwtool_raise2"), row(6, "xwtool_raise3"),
		row(7, "xwtool_raise_x2"), row(8, "xwtool_open_cond"), row(9, "xwtool_open2"), row(11, "xwtool_raise2"),
		{Slot: 10, ConfigID: "xwtool_ticket", ItemType: 1150, ViewID: 1, Amount: 1, Seq: 10}}
	st.BagItems = append([]rolestate.BagItem(nil), bag...)

	// 开穴（灵枢遗策·穴一，修为 50）：受理——只起读条，修为 / 穴位 / 扣件都还没落定（读完才落定）。
	s.dispatchCustom(pl, useMsg(2, 3, 1))
	assertJM(t, f.take(), "m25(i:3800,s:flow_prepare,s:useitem_flow) | V2/3{LockStatus=1} | P[1/1]{State=stand} | P[1/1]{State=xl_ng_succeed_02}")
	if st.Faculty != 100 || len(st.JingMaiState.XueWei) != 0 || len(st.BagItems) != 9 || !f.itemBusy() {
		t.Fatalf("受理后状态异常（不应落定）: Faculty=%d XueWei=%v bag=%d busy=%t", st.Faculty, st.JingMaiState.XueWei, len(st.BagItems), f.itemBusy())
	}
	// 读条结束：m26 → 清态 → 解锁 → 修为余额 → View44 追加行 → 武技点两帧 → m1 → 扣件对。
	f.finishItem(t)
	assertJM(t, f.take(), "m26() | P[1/1]{State=} | V2/3{LockStatus=0} | P[1/1]{Faculty=50} | row44/1 | "+
		"P[1/1]{MaxWuJiPoint=2} | P[1/1]{WuJiPoint=2} | m1(i:1,s:8302,s:xw_1001) | bag- | bag-")
	if st.Faculty != 50 || len(st.JingMaiState.XueWei) != 1 || st.JingMaiState.XueWei[0] != "xw_1001" || len(st.BagItems) != 8 {
		t.Fatalf("读条结束后状态异常: Faculty=%d XueWei=%v bag=%d", st.Faculty, st.JingMaiState.XueWei, len(st.BagItems))
	}
	if f.itemBusy() {
		t.Fatal("读条结束后应清读条态")
	}
	// 升重（穴位-穴一2，修为 20；条件 19＝穴一恰 1 重）：受理帧同开穴；读条中再按
	// 别的穴位道具静默；尾段是 RonghuiLevel 行帧 + 融汇提示。
	s.dispatchCustom(pl, useMsg(2, 5, 1))
	assertJM(t, f.take(), "m25(i:3800,s:flow_prepare,s:useitem_flow) | V2/5{LockStatus=1} | P[1/1]{State=stand} | P[1/1]{State=xl_ng_succeed_02}")
	s.dispatchCustom(pl, useMsg(2, 6, 1))
	if extra := f.take(); len(extra) != 0 {
		t.Fatalf("读条进行中应静默: %d 帧", len(extra))
	}
	f.finishItem(t)
	assertJM(t, f.take(), "m26() | P[1/1]{State=} | V2/5{LockStatus=0} | P[1/1]{Faculty=30} | V44/1{RonghuiLevel=2} | "+
		"m1(i:1,s:info_xuewei_up,s:xw_1001,i:2) | bag- | bag-")
	if got := rolestateXueWeiRonghui(st); got != 2 {
		t.Fatalf("穴一融汇重 %d，应为 2", got)
	}

	// 拒绝分支：各一帧提示，不读条不扣件不动状态。
	faculty, bagCount := st.Faculty, len(st.BagItems)
	s.dispatchCustom(pl, useMsg(2, 4, 1)) // 已打通
	assertJM(t, f.take(), "m1(i:1,s:info_xuewei_opened)")
	s.dispatchCustom(pl, useMsg(2, 7, 1)) // 升重件对着没打通的穴二
	assertJM(t, f.take(), "m1(i:1,s:8300,s:xw_1002)")
	s.dispatchCustom(pl, useMsg(2, 8, 1)) // 条件 19 不满足（穴一已不是 1 重）
	assertJM(t, f.take(), "m1(i:1,s:1223)")
	if st.Faculty != faculty || len(st.BagItems) != bagCount || f.itemBusy() {
		t.Fatalf("拒绝分支动了状态: Faculty=%d bag=%d busy=%t", st.Faculty, len(st.BagItems), f.itemBusy())
	}
	// 穴位-穴一3（不带条件，靠状态检查：穴一恰 2 重）：受理。
	s.dispatchCustom(pl, useMsg(2, 6, 1))
	assertJM(t, f.take(), "m25(i:3800,s:flow_prepare,s:useitem_flow) | V2/6{LockStatus=1} | P[1/1]{State=stand} | P[1/1]{State=xl_ng_succeed_02}")
	f.finishItem(t)
	f.take()
	if got := rolestateXueWeiRonghui(st); got != 3 {
		t.Fatalf("穴一融汇重 %d，应为 3", got)
	}
	s.dispatchCustom(pl, useMsg(2, 11, 1)) // 已 3 重再升 2：重数不符（状态检查先于条件位）
	assertJM(t, f.take(), "m1(i:1,s:1223)")
	// 修为不足：穴二开穴件要 30，余额 10。
	s.dispatchCustom(pl, useMsg(2, 9, 1))
	assertJM(t, f.take(), "m1(i:1,s:8059)")
	// 兑换凭证（不带穴位号）：零应答。
	s.dispatchCustom(pl, useMsg(2, 10, 1))
	if extra := f.take(); len(extra) != 0 || len(st.BagItems) != 6 {
		t.Fatalf("兑换凭证应零应答不扣件: frames=%d bag=%d", len(extra), len(st.BagItems))
	}
}

func rolestateXueWeiRonghui(st *rolestate.RoleState) int32 {
	return st.JingMaiState.XueWeiRonghui["xw_1001"]
}

// TestXueWeiItemCappedNoteReset 「修到上限」提示的已提示标记（cappedNoted）只在
// 修炼中经脉的层上限被这次使用抬高时才清：开别的经脉的穴、升融汇重、没在修炼
// 都不动它——否则下一批真气入账会把「是否更换经脉」再弹一遍。
func TestXueWeiItemCappedNoteReset(t *testing.T) {
	f := withXueWeiItemHost(t)
	s, pl := f.s, f.pl
	st := &pl.roleState
	st.Faculty = 1000
	row := func(slot int, id string) rolestate.BagItem {
		return rolestate.BagItem{Slot: slot, ConfigID: id, ItemType: 1701, ViewID: 1, Amount: 1, Seq: int64(slot)}
	}
	st.BagItems = []rolestate.BagItem{row(3, "xwtool_open2"), row(4, "xwtool_open"), row(5, "xwtool_raise2"), row(6, "xwtool_raise3")}
	s.jingMaiOpen(pl, "jm_a", false)
	s.jingMaiSetCultivate(pl, "jm_a")
	f.take()
	sys := s.jingMaiSystemOf()
	if cap := sys.Cap(st, "jm_a"); cap != 2 {
		t.Fatalf("jm_a 开穴前层上限 %d，应为 2（第 2 层门槛＝穴一开通）", cap)
	}
	use := func(slot int32) {
		t.Helper()
		pl.jingMai.cappedNoted = true
		s.dispatchCustom(pl, useMsg(2, slot, 1))
		f.finishItem(t)
		if frames := f.take(); len(frames) == 0 {
			t.Fatalf("slot %d 应受理", slot)
		}
	}
	use(3) // 开穴二（jm_a 的门槛是穴一，不相干）
	if !pl.jingMai.cappedNoted || sys.Cap(st, "jm_a") != 2 {
		t.Fatalf("开不相干的穴不该清标记: noted=%t cap=%d", pl.jingMai.cappedNoted, sys.Cap(st, "jm_a"))
	}
	use(4) // 开穴一：jm_a 层上限 2 → 9
	if pl.jingMai.cappedNoted || sys.Cap(st, "jm_a") != 9 {
		t.Fatalf("层上限抬了应清标记: noted=%t cap=%d", pl.jingMai.cappedNoted, sys.Cap(st, "jm_a"))
	}
	use(5) // 穴一升 2 重：层上限不变
	if !pl.jingMai.cappedNoted {
		t.Fatal("层上限没变不该清标记")
	}
	s.jingMaiSetCultivate(pl, "")
	f.take()
	use(6) // 穴一升 3 重，没在修炼
	if !pl.jingMai.cappedNoted {
		t.Fatal("没在修炼不该清标记")
	}
}

// TestXueWeiItemGM gm jingmai item：与 msg31 同一条受理链；give 先发一件；回执。
func TestXueWeiItemGM(t *testing.T) {
	f := withXueWeiItemHost(t)
	s, pl := f.s, f.pl
	st := &pl.roleState
	st.Faculty = 100
	if got := jingMaiGM(t, s, pl, "item", "nope"); !strings.Contains(got, "不是穴位道具") {
		t.Errorf("非穴位道具回执 = %q", got)
	}
	if got := jingMaiGM(t, s, pl, "item", "xwtool_ticket"); !strings.Contains(got, "不是穴位道具") {
		t.Errorf("兑换凭证回执 = %q", got)
	}
	if got := jingMaiGM(t, s, pl, "item"); !strings.Contains(got, "usage: gm jingmai item") {
		t.Errorf("用法回执 = %q", got)
	}
	if got := jingMaiGM(t, s, pl, "item", "xwtool_open2"); !strings.Contains(got, "背包里没有 xwtool_open2") {
		t.Errorf("无道具回执 = %q", got)
	}
	got := jingMaiGM(t, s, pl, "item", "xwtool_open2", "give")
	// 穴二在夹具里没有武技点奖励（wuji.ini 只给穴一 2 点）：武技点 0/0。
	if !strings.Contains(got, "读条 3800ms 后下发") || !strings.Contains(got, "修为 100→70") ||
		!strings.Contains(got, "穴位 1 融汇 1 武技点 0/0") {
		t.Errorf("give + 使用回执 = %q", got)
	}
	f.take()
	f.finishItem(t)
	if extra := f.take(); len(extra) == 0 || st.Faculty != 70 || len(st.JingMaiState.XueWei) != 1 || len(st.BagItems) != 0 {
		t.Fatalf("GM 使用后状态异常: Faculty=%d XueWei=%v bag=%d frames=%d", st.Faculty, st.JingMaiState.XueWei, len(st.BagItems), len(extra))
	}
	// 再 give 一件：穴二已打通，预检不过的回执，道具留着。
	if got := jingMaiGM(t, s, pl, "item", "xwtool_open2", "give"); !strings.Contains(got, "预检不过") || !strings.Contains(got, "已打通") {
		t.Errorf("预检不过回执 = %q", got)
	}
	f.take()
	if len(st.BagItems) != 1 || f.itemBusy() {
		t.Fatalf("预检不过不该扣件不该读条: bag=%d busy=%t", len(st.BagItems), f.itemBusy())
	}
}

// TestXueWeiItemDispatch 类树分派：无类树 / 类树未登记 XueWeiItem → 数据形态
// 回落；类树里有 → 族上预检；XueWeiItem 是 optional——类树里没有它时处理表照建
// （别拖垮已对齐官服的几族），必挂族缺了才整套作废。
func TestXueWeiItemDispatch(t *testing.T) {
	f := withXueWeiItemHost(t)
	st := &f.pl.roleState
	st.Faculty = 100
	st.BagItems = []rolestate.BagItem{{Slot: 3, ConfigID: "xwtool_open2", ItemType: 1701, ViewID: 1, Amount: 1, Seq: 1}}
	def, ok := f.s.itemCatalogOf().Definition("xwtool_open2")
	if !ok {
		t.Fatal("夹具物品目录里没有 xwtool_open2")
	}
	planOK := func(step string) {
		t.Helper()
		plan, ok := f.s.planItemUse(f.pl, st.BagItems[0], def)
		if !ok || plan.xueWei == nil || !plan.xueWei.Open || plan.xueWei.Cost != 30 {
			t.Fatalf("%s：穴位道具预检应成立，得 ok=%v plan=%+v", step, ok, plan.xueWei)
		}
	}
	withoutLogicTree(t)
	resetItemUseRegistry()
	if itemUseRegistry() != nil {
		t.Fatal("无类树时处理表不该生效")
	}
	planOK("无类树（数据形态回落）")

	withLogicTree(t, `<logicclass>
	<class id="item" type="TYPE_ITEM">
		<class id="Book"><class id="LearnBook"><class id="SkillPage"/></class><class id="XueWeiItem" desc="穴位书"/></class>
		<class id="CapitalItem"/>
		<class id="BagExpand"><class id="Bag"/></class>
		<class id="Box"><class id="BoxItem"/></class>
	</class>
</logicclass>`)
	if itemUseRegistry() == nil {
		t.Fatal("五族齐的处理表应生效")
	}
	planOK("类树有 XueWeiItem（族上预检）")

	withLogicTree(t, `<logicclass>
	<class id="item" type="TYPE_ITEM">
		<class id="Book"><class id="LearnBook"><class id="SkillPage"/></class></class>
		<class id="CapitalItem"/>
		<class id="BagExpand"><class id="Bag"/></class>
		<class id="Box"><class id="BoxItem"/></class>
	</class>
</logicclass>`)
	if itemUseRegistry() == nil {
		t.Fatal("XueWeiItem 是 optional：类树里没有它，处理表照建")
	}
	planOK("类树缺 XueWeiItem（数据形态回落）")

	withLogicTree(t, `<logicclass>
	<class id="item" type="TYPE_ITEM">
		<class id="Book"><class id="LearnBook"><class id="SkillPage"/></class><class id="XueWeiItem"/></class>
		<class id="CapitalItem"/>
		<class id="BagExpand"><class id="Bag"/></class>
	</class>
</logicclass>`)
	if itemUseRegistry() != nil {
		t.Fatal("必挂族（Box）缺席：处理表整套作废")
	}
}

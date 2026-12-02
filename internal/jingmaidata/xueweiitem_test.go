package jingmaidata

// xueweiitem_test.go 穴位道具目录：夹具解析（开穴 / 升重 / 兑换凭证 / 目标不在
// 目录）＋真实 share 树对拍（264 件、阳维 24 件链、16 个规则开不到的门槛穴里
// 哪些有道具备、使用条件进闭包）。

import (
	"testing"
)

func TestXueWeiItemFixture(t *testing.T) {
	root := writeTree(t, map[string]string{
		"share/skill/jingmai/jingmai.ini":         "[jm_y]\nItemType=1003\nName=阳维\nStaticData=16\nscript=JingMai\n",
		"share/skill/jingmai/jingmai_static.ini":  "[16]\nMinVarPropNo=117001\nMaxVarPropNo=117004\n",
		"share/skill/jingmai/jingmai_varprop.ini": "[117001]\nLevel=1\n@PropModifyPackRec=901\n",
		"share/modifypack/proppack.ini":           "[901]\nr=,MaxHPAdd,10,0\n",
		"share/skill/xuewei/xuewei.ini":           "[xw_1601]\nItemType=1004\nName=金门\nStaticData=1\nscript=XueWei\n",
		"share/rule/condition.ini": "[109305]\nType=3\nName=XueWeiContainer\nPara1=xw_1601\nPara2=RonghuiLevel\nNot=1\nmin=1\n" +
			"[109273]\nType=3\nName=XueWeiContainer\nPara1=xw_1601\nPara2=RonghuiLevel\nmin=1\nmax=1\n",
		"share/rule/condition_formula.ini": "[27115]\nFormula=109305\nDesc=desc_condition_27115\n",
		"share/item/tool_item.ini": "[xueweitool_ywm_jm01]\nscript=XueWeiItem\nName=穴位-金门1\nXueweiID=xw_1601\nCostFac=1000\n" +
			"ModifyLevel=1\nModifyType=0\nUseCondition=27115\n" +
			"[xueweitool_ywm_jm02]\nscript=XueWeiItem\nName=穴位-金门2\nXueweiID=xw_1601\nCostFac=1420\n" +
			"ModifyLevel=2\nModifyType=1\nUseCondition=109273\n" +
			"// 兑换凭证：没有目标穴位，不收\n" +
			"[xueweitool_duihuan_normal_01]\nscript=XueWeiItem\nName=正脉第一穴位开通道具\nItemType=1150\n" +
			"[xueweitool_0301]\nscript=XueWeiItem\nName=灵枢遗策·中府\nXueweiID=xw_unknown\nCostFac=500000\n" +
			"[q_t1]\nscript=Tonic\nName=珍宝\njingmai=jm_y\npropadd=StaAdd\n",
	})
	c, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if c.XueWeiItemCount() != 3 || c.Stats.XueWeiItems != 3 || c.TonicCount() != 1 {
		t.Fatalf("穴位道具 %d（应 3，兑换凭证不收）奇珍 %d", c.XueWeiItemCount(), c.TonicCount())
	}
	if _, ok := c.XueWeiItem("xueweitool_duihuan_normal_01"); ok {
		t.Error("兑换凭证不该进穴位道具目录")
	}
	open, ok := c.XueWeiItem("xueweitool_ywm_jm01")
	if !ok || open.Name != "穴位-金门1" || open.XueWei != "xw_1601" || open.CostFac != 1000 ||
		open.ModifyType != XueWeiItemOpen || open.ModifyLevel != 1 || len(open.UseCondition) != 1 || open.UseCondition[0] != "27115" {
		t.Errorf("开穴件解析异常: %+v %v", open, ok)
	}
	raise, _ := c.XueWeiItem("xueweitool_ywm_jm02")
	if raise.ModifyType != XueWeiItemRaise || raise.ModifyLevel != 2 || raise.CostFac != 1420 || raise.UseCondition[0] != "109273" {
		t.Errorf("升重件解析异常: %+v", raise)
	}
	plain, _ := c.XueWeiItem("xueweitool_0301")
	if plain.ModifyType != XueWeiItemOpen || plain.ModifyLevel != 1 || len(plain.UseCondition) != 0 || plain.CostFac != 500000 {
		t.Errorf("普通开穴件（未写 Modify*）解析异常: %+v", plain)
	}
	chain := c.XueWeiItemsOf("xw_1601")
	if len(chain) != 2 || chain[0].ConfigID != "xueweitool_ywm_jm01" || chain[1].ConfigID != "xueweitool_ywm_jm02" {
		t.Errorf("xw_1601 的道具链 = %v", chain)
	}
	if got := c.XueWeiItemsOf("xw_none"); got != nil {
		t.Errorf("没有道具的穴位 XueWeiItemsOf = %v", got)
	}
	// 道具的使用条件并入了条件闭包：金门未打通时「开穴件」的条件成立、升重件不成立。
	view := newFakeView()
	if !c.Satisfied(view, "27115") || c.Satisfied(view, "109273") {
		t.Error("金门未打通：27115 应满足、109273 不应满足")
	}
	view.xuewei = map[string]bool{"xw_1601": true}
	if c.Satisfied(view, "27115") || !c.Satisfied(view, "109273") {
		t.Error("金门已打通：27115 不应满足、109273 应满足")
	}
	var nilCat *Catalog
	if _, ok := nilCat.XueWeiItem("x"); ok || nilCat.XueWeiItemCount() != 0 || nilCat.XueWeiItemsOf("x") != nil {
		t.Error("nil 目录应全零值")
	}
}

// TestRealXueWeiItems 真实树：264 件（246 开穴 + 18 阳维升重）；目标穴位都在目录
// 里；阳维六穴各 4 篇成链；规则开不到的 16 个门槛穴里 13 个有道具备。
func TestRealXueWeiItems(t *testing.T) {
	c := realCatalog(t)
	if c.XueWeiItemCount() != 264 || c.Stats.XueWeiItems != 264 {
		t.Fatalf("穴位道具 %d 件，应为 264", c.XueWeiItemCount())
	}
	var opens, raises int
	for _, id := range c.xueWeiItemOrder {
		x := c.xueWeiItems[id]
		if _, known := c.Acupoint(x.XueWei); !known {
			t.Errorf("%s 的目标穴位 %s 不在目录里", id, x.XueWei)
		}
		if x.CostFac <= 0 {
			t.Errorf("%s 没有修为消耗", id)
		}
		if x.ModifyType == XueWeiItemRaise {
			raises++
			if x.ModifyLevel < 2 {
				t.Errorf("%s 升重件 ModifyLevel=%d", id, x.ModifyLevel)
			}
		} else {
			opens++
		}
	}
	if opens != 246 || raises != 18 {
		t.Errorf("开穴 %d / 升重 %d，应为 246（240 普通件 + 阳维六穴的第 1 篇）/ 18（阳维六穴的 2–4 篇）", opens, raises)
	}
	// 阳维：金门/阳交/臑俞/阳白/承灵/哑门各 4 篇，条件串成链，修为逐篇递增。
	prefixes := map[string]string{"xw_1601": "jm", "xw_1602": "yj", "xw_1603": "ry", "xw_1604": "yb", "xw_1605": "cl", "xw_1606": "ym"}
	firstConds := map[string]string{"xw_1601": "27115", "xw_1602": "27116", "xw_1603": "27117", "xw_1604": "27118", "xw_1605": "27119", "xw_1606": "27120"}
	for xueWei, prefix := range prefixes {
		chain := c.XueWeiItemsOf(xueWei)
		if len(chain) != 4 {
			t.Fatalf("%s 的道具链 %d 件，应为 4: %v", xueWei, len(chain), chain)
		}
		for i, x := range chain {
			wantID := "xueweitool_ywm_" + prefix + []string{"01", "02", "03", "04"}[i]
			if x.ConfigID != wantID || x.ModifyLevel != int32(i+1) {
				t.Errorf("%s 链第 %d 件 = %s L%d，应为 %s L%d", xueWei, i+1, x.ConfigID, x.ModifyLevel, wantID, i+1)
			}
			if i == 0 {
				// 第 1 篇＝开穴件（ModifyType 0、ModifyLevel 1）：条件是「阳维已开通且该穴未打通」。
				if x.ModifyType != XueWeiItemOpen || x.UseCondition[0] != firstConds[xueWei] {
					t.Errorf("%s 开穴件异常: %+v", xueWei, x)
				}
			} else if x.ModifyType != XueWeiItemRaise || len(x.UseCondition) != 1 {
				t.Errorf("%s 第 %d 篇应是升重件且带一条条件: %+v", xueWei, i+1, x)
			}
			if i > 0 && x.CostFac <= chain[i-1].CostFac {
				t.Errorf("%s 第 %d 篇修为 %d 不高于前一篇 %d", xueWei, i+1, x.CostFac, chain[i-1].CostFac)
			}
		}
	}
	jm := chain1(c, "xw_1601")
	if jm.CostFac != 1000 || jm.Name != "穴位-金门1" {
		t.Errorf("金门1 异常: %+v", jm)
	}
	// 升重件的条件＝该穴融汇重恰为 N−1（条件树在闭包里可求值）。
	view := newFakeView()
	if c.Satisfied(view, "109274") || c.Satisfied(view, "109275") {
		t.Error("金门没打通时 109274/109275 不该满足")
	}
	// 规则开不到的 16 个门槛穴：阳维 6、带脉 3、隐脉 4 有道具；阴维/冲脉/丹田各
	// 一个在本客户端数据里没有任何道具指向它们。
	for _, xueWei := range []string{"xw_1601", "xw_1602", "xw_1603", "xw_1604", "xw_1605", "xw_1606",
		"xw_1801", "xw_1802", "xw_1803", "xw_3201", "xw_3202", "xw_3301", "xw_3302"} {
		if len(c.XueWeiItemsOf(xueWei)) == 0 {
			t.Errorf("门槛穴 %s 没有穴位道具", xueWei)
		}
	}
	for _, xueWei := range []string{"xw_1502", "xw_1702", "xw_4104"} {
		if got := c.XueWeiItemsOf(xueWei); got != nil {
			t.Errorf("门槛穴 %s 不该有穴位道具（数据里没有）: %v", xueWei, got)
		}
	}
	// 带脉三件的条件 108943＝带脉已开通：进闭包、随开通状态变化。
	dai := c.XueWeiItemsOf("xw_1801")[0]
	if len(dai.UseCondition) != 1 || dai.UseCondition[0] != "108943" || c.Satisfied(view, "108943") {
		t.Error("带脉道具条件 108943 异常（带脉未开通不该满足）")
	}
	view.jingmai = map[string]int32{"jm_dai": 1}
	if !c.Satisfied(view, "108943") {
		t.Error("带脉开通后 108943 应满足")
	}
	// 隐脉四件的条件含 Type 19（活动开启）：闭包里记为无法求值——求值恒假。
	if c.Stats.UnsupportedByType["type 19"] < 2 {
		t.Errorf("穴位道具条件里的 Type 19 没进闭包: %v", c.Stats.UnsupportedByType)
	}
	for _, id := range []string{"xueweitool_3201", "xueweitool_3301"} {
		x, _ := c.XueWeiItem(id)
		if len(x.UseCondition) != 1 || x.UseCondition[0] != "29558" {
			t.Errorf("%s 的使用条件异常: %v", id, x.UseCondition)
		}
	}
}

func chain1(c *Catalog, xueWei string) *XueWeiItem {
	items := c.XueWeiItemsOf(xueWei)
	if len(items) == 0 {
		return &XueWeiItem{}
	}
	return items[0]
}

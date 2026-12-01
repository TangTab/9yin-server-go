package fssoloworld

// 审查补的回归：右键使用扩容包时落锚失败（页不符／扩展格已满／帧编码失败回滚）
// 必须让整次使用作废——plan.skipUse 置位，受理处据此不读条、不扣件。否则物品被
// 吃掉却没有锚点。

import (
	"testing"
)

func TestApplyItemUseBagAnchorFailureAbortsUse(t *testing.T) {
	requireItemProducts(t)
	requireBagToolbox(t)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	def, ok := f.s.itemCatalogOf().Definition("SC_ITEMBAG_005")
	if !ok {
		t.Skip("目录里没有 SC_ITEMBAG_005")
	}
	putPack(f, 4, "SC_ITEMBAG_005", 1)
	// 预检没过的效果不该走到落账；这里直接构造「页不符」的落锚计划模拟落锚失败。
	plan := itemUsePlan{bagExpand: 2} // 该包扩的是道具页（1），不是装备页（2）
	f.s.applyItemUse(f.pl, st.BagItems[0], def, &plan, newFrameBuilder(f.pl))
	if !plan.skipUse {
		t.Fatal("落锚失败应置 skipUse，让受理处作废整次使用")
	}
	if len(st.BagAnchors) != 0 {
		t.Fatalf("落锚失败不应留下锚点: %+v", st.BagAnchors)
	}
	// 对照：页相符时正常落账、不置位。
	okPlan := itemUsePlan{bagExpand: 1}
	f.s.applyItemUse(f.pl, st.BagItems[0], def, &okPlan, newFrameBuilder(f.pl))
	if okPlan.skipUse || len(st.BagAnchors) != 1 {
		t.Fatalf("页相符应落锚且不置 skipUse: skip=%t anchors=%+v", okPlan.skipUse, st.BagAnchors)
	}
}

// 门槛条件号回退到学习包行：物品行没有 UseCondition 时取 ConditionID。
func TestLearnConditionFallsBackToPackRow(t *testing.T) {
	requireItemProducts(t)
	catalog := newItemUseFixture(t).s.itemCatalogOf()
	def, ok := catalog.Definition("book_qinggong_5")
	if !ok || def.Int("UseCondition") != 0 || def.LearnCondition() != 6422 {
		t.Fatalf("book_qinggong_5 的条件号应来自学习包行（6422）: ok=%t use=%d learn=%d",
			ok, def.Int("UseCondition"), def.LearnCondition())
	}
	if plain, ok := catalog.Definition("book_qinggong_4"); !ok || plain.LearnCondition() != 0 {
		t.Fatalf("book_qinggong_4 无条件: ok=%t cond=%d", ok, plain.LearnCondition())
	}
}

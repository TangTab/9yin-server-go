package treasure

// treasure_test.go 规则包单测：合成一棵最小数据树（randomequiprule 七表 +
// proppack / skillpack）覆盖装载、掷词条形状、存量自愈、洗炼 / 重制 / 副套路。
// 口径对照参考服 9yin-go-server2 的 treasure_*_test.go。

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// writeTreasureTree 合成数据根：
//
//	propstore  0=MaxHPAdd 4=MaxParryAdd 14=PhyVaProbAdd（三族）
//	proppack   MaxHPAdd 120/130（1512/1513）、MaxParryAdd 60（11433，带条件行→不计）、
//	           PhyVaProbAdd 1%/2%（19763/19764）、MaxHPAdd 999（超出显示带→不进池）
//	skillstore 套路 a（3 招）/ b（2 招），LimitListNo 10101..10105
//	limitelist 一级一行：等级 1→(10,20)、2→(11,21)、≥3 钳末行 (12,22)
func writeTreasureTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"share/rule/randomequiprule/propstore.ini": "[0]\nPropName=MaxHPAdd\n[4]\nPropName=MaxParryAdd\n[14]\nPropName=PhyVaProbAdd\n",
		"share/rule/randomequiprule/skillstore.ini": "" +
			"[0]\nSubSkill=CS_a_01,PhyDamageAdd\nTaoLu=CS_a\nLimitListNo=10101\n" +
			"[1]\nSubSkill=CS_a_02,PhyDamageAdd\nSubSkill=wuji_CS_a_02,PhyDamageAdd\nTaoLu=CS_a\nLimitListNo=10102\n" +
			"[2]\nSubSkill=CS_a_03,PhyDamageAdd\nTaoLu=CS_a\nLimitListNo=10103\n" +
			"[3]\nSubSkill=CS_b_01,PhyDamageAdd\nTaoLu=CS_b\nLimitListNo=10104\n" +
			"[4]\nSubSkill=CS_b_02,PhyDamageAdd\nTaoLu=CS_b\nLimitListNo=10105\n",
		"share/rule/randomequiprule/limitelist.ini": "" +
			"[10101]\nr=10,20\nr=11,21\nr=12,22\n" +
			"[10102]\nr=1,1\nr=2,3\n",
		"share/rule/randomequiprule/hhttreasuretaolu.ini": "" +
			"[taolu]\nCS_a=2264\nCS_b=2265\n[taolu_quality]\n1=CS_a,CS_b\n[special_cost]\n2264=5\n[normal_cost]\n1=3\n",
		"share/rule/randomequiprule/tersureaddtaolu.ini": "" +
			"[base_info]\nopen_cost_num=-1,2,1;2,99,2\nset_cost_num=-1,2,1;2,99,2\nsecond_taolu_counts=4\n" +
			"grand_prop_list=0,4;14,4\ngrand_prop_ex_list=14;0\n" +
			"[special_cost_list]\nr1=CS_b\n" +
			"[cost_id]\n1=1,10;2,3;3,2;4,5\n2=1,30;2,9;3,6;4,15\n",
		"share/rule/randomequiprule/sdupgradetersure.ini":       "[64]\nReqLevel=70\nQLV=74\nStep=1\nStuffNum=2\n",
		"share/rule/randomequiprule/skillrefreshstorehhtmp.ini": "[Other]\nr=2264\nr=2265\n[Special]\nr=0,9999,2264\n",
		"share/rule/randomequiprule/skillrefreshstorehhtjh.ini": "[Other]\nr=2265\n",
		"share/modifypack/proppack.ini": "" +
			"[1512]\nr=,MaxHPAdd,120,0\n[1513]\nr=,MaxHPAdd,130,0\n[1514]\nr=,MaxHPAdd,999,0\n" +
			"[11433]\nr=,MaxParryAdd,60,0,19323\n" +
			"[19763]\nr=,PhyVaProbAdd,1,0,0\n[19764]\nr=,PhyVaProbAdd,2,0,0\n",
		"share/modifypack/skillpack.ini": "" +
			"[5001]\nPackCategory=5\nr=CS_a_01,PhyDamageMul,0.1,0\nr=CS_a_01,MagicDamageMul,0.1,0\n" +
			"[5002]\nPackCategory=5\nr=CS_a_02,PhyDamageMul,0.1,0\n" +
			"[5003]\nPackCategory=5\nr=CS_b_01,PhyDamageMul,0.1,0\n",
	}
	for rel, content := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func loadTreasureTree(t *testing.T) *Tables {
	t.Helper()
	root := writeTreasureTree(t)
	packs, err := modifypack.Load(root, modifypack.Prop)
	if err != nil {
		t.Fatal(err)
	}
	skillPacks, err := modifypack.Load(root, modifypack.Skill)
	if err != nil {
		t.Fatal(err)
	}
	return Load(root, packs, skillPacks)
}

func propIDs(props []rolestate.TreasureProp) []int32 {
	out := make([]int32, 0, len(props))
	for _, p := range props {
		out = append(out, p.ID)
	}
	return out
}

func TestLoadBuildsCombatIndexFromRealPacks(t *testing.T) {
	tables := loadTreasureTree(t)
	if len(tables.Missing) != 0 {
		t.Fatalf("合成树应七表齐备，缺 %v", tables.Missing)
	}
	// 显示带内且是单行常量直加包的值进池；超出显示带的 999 不进；带条件行的包不计。
	if got := tables.familyValue[0]; !reflect.DeepEqual(got, []int32{120, 130}) {
		t.Fatalf("MaxHPAdd 可掷值 = %v, want [120 130]", got)
	}
	if got := tables.familyValue[14]; !reflect.DeepEqual(got, []int32{1, 2}) {
		t.Fatalf("PhyVaProbAdd 可掷值 = %v, want [1 2]", got)
	}
	if _, ok := tables.familyValue[4]; ok {
		t.Fatal("MaxParryAdd 只有带条件行的包，不该进战斗池")
	}
	if tables.PropPackOf(0, 130) != "1513" || tables.PropPackOf(0, 999) != "" {
		t.Fatalf("值→包映射错: 130→%q", tables.PropPackOf(0, 130))
	}
	// 招式行不走 skillpack（PackCategory=5 的 5001.. 不再映射）：战斗轨按 CombatSkillAdds
	// 展开（招式, 伤害分支, 掷值），一节多条 SubSkill 全展开。
	st := &rolestate.TreasureState{RandomSkills: []rolestate.TreasureSkill{{ID: 0, Value: 7}, {ID: 1, Value: 9}}}
	var traits rolestate.ItemTraits
	tables.SyncCombat(st, &traits)
	if len(traits.Skills) != 0 {
		t.Fatalf("Skills 应为空（招式行走 CombatSkillAdds）: %v", traits.Skills)
	}
	if got := tables.CombatSkillAdds(st); !reflect.DeepEqual(got, []SkillAdd{
		{Skill: "CS_a_01", Param: "PhyDamageAdd", Value: 7},
		{Skill: "CS_a_02", Param: "PhyDamageAdd", Value: 9},
		{Skill: "wuji_CS_a_02", Param: "PhyDamageAdd", Value: 9},
	}) {
		t.Fatalf("招式行战斗轨 = %+v", got)
	}
	if tables.store == nil || len(tables.store.Rows) != 5 || len(tables.store.GroupNames) != 1 || tables.store.GroupNames[0] != "cs_a" {
		t.Fatalf("skillstore 分组错: %+v", tables.store)
	}
	if len(tables.taoluRowsByNum[2264]) != 3 || len(tables.taoluRowsByNum[2265]) != 2 {
		t.Fatalf("套路招式段错: %v", tables.taoluRowsByNum)
	}
	if rule, ok := tables.UpgradeRuleFor(64); !ok || rule.QLV != 74 || rule.StuffNum != 2 {
		t.Fatalf("精炼规则 64 = %+v %v", rule, ok)
	}
	if cost, ok := tables.AssignCostFor(2264); !ok || cost != 5 {
		t.Fatalf("套路指定特殊定价 2264 = %d %v, want 5", cost, ok)
	}
	if cost, ok := tables.AssignCostFor(2265); !ok || cost != 3 {
		t.Fatalf("套路指定品阶定价 2265 = %d %v, want 3", cost, ok)
	}
	if !tables.IsGupu(2265) || tables.IsGupu(2264) {
		t.Fatal("古谱名单只该含 CS_b")
	}
}

func TestRollShapeJadeAndNormal(t *testing.T) {
	tables := loadTreasureTree(t)
	// 翡翠墨玉璜（数值区段）：固定前两条气血+招架、单套路 3~4 招。
	for i := 0; i < 200; i++ {
		r := tables.Roll("treasure_31111")
		if len(r.RandomProps) != AffixCount {
			t.Fatalf("翡翠属性行数 = %d, want %d", len(r.RandomProps), AffixCount)
		}
		if r.RandomProps[0].ID != 0 || r.RandomProps[1].ID != 4 {
			t.Fatalf("翡翠固定前两条 = %v, want [0 4]", propIDs(r.RandomProps))
		}
		if seen := map[int32]bool{}; len(seen) == 0 {
			for _, p := range r.RandomProps {
				if seen[p.ID] {
					t.Fatalf("属性行族重复 %v", propIDs(r.RandomProps))
				}
				seen[p.ID] = true
			}
		}
		if len(r.RandomSkills) < 3 || len(r.RandomSkills) > 4 {
			t.Fatalf("翡翠招式行数 = %d, want 3~4", len(r.RandomSkills))
		}
		for _, s := range r.RandomSkills {
			if s.SkillID != 0 || tables.store.ByIndex[s.ID].Taolu != "cs_a" {
				t.Fatalf("翡翠招式行应全在 cs_a 且 col1=0: %+v", r.RandomSkills)
			}
		}
	}
	// 普通宝物：7 条互不重复（合成树只有 3 族 → 补不满 7 条，但族不重复）、3~5 招跨套路。
	for i := 0; i < 200; i++ {
		r := tables.Roll("treasure_abc")
		seen := map[int32]bool{}
		for _, p := range r.RandomProps {
			if seen[p.ID] || p.Value != float64(int32(p.Value)) {
				t.Fatalf("普通宝物属性行异常 %v", propIDs(r.RandomProps))
			}
			seen[p.ID] = true
		}
		if len(r.RandomSkills) < SkillMin || len(r.RandomSkills) > SkillMax {
			t.Fatalf("普通宝物招式行数 = %d, want 3~5", len(r.RandomSkills))
		}
	}
	if tables.IsJade("treasure_hht_4") != true || tables.IsJade("treasure_31160") != false {
		t.Fatal("翡翠判定：原料与主区段")
	}
}

func TestApplySyncsCombatWithDisplay(t *testing.T) {
	tables := loadTreasureTree(t)
	var traits rolestate.ItemTraits
	sawPacks := false
	for n := 0; n < 30; n++ {
		tables.Apply("treasure_abc", &traits)
		st := traits.Treasure
		if st == nil || len(st.RandomProps) == 0 || len(st.RandomSkills) == 0 {
			t.Fatal("Apply 后应有权威行")
		}
		// 战斗轨 Props ＝ 每条有同值包的显示行映射到的包（无包行不占位）。合成树只有
		// 两族有包，单次随机可能掷不到——按不变式比对，多发几件确保覆盖到。
		var want []string
		for _, p := range st.RandomProps {
			if id := tables.PropPackOf(p.ID, p.Value); id != "" {
				want = append(want, id)
			}
		}
		if !reflect.DeepEqual(traits.Props, want) {
			t.Fatalf("Props = %v, want %v", traits.Props, want)
		}
		if len(want) > 0 {
			sawPacks = true
		}
	}
	if !sawPacks {
		t.Fatal("30 件里没有一件掷到有战斗包的词条族")
	}
	// 招式行不走 skillpack：战斗轨的加成条数＝主套路行各节 SubSkill 条数之和。
	if len(traits.Skills) != 0 {
		t.Fatalf("Skills 应为空: %v", traits.Skills)
	}
	want := 0
	for _, row := range traits.Treasure.RandomSkills {
		if IsMainTaoluSkillRow(row) {
			want += len(tables.store.ByIndex[row.ID].SubSkills)
		}
	}
	if got := len(tables.CombatSkillAdds(traits.Treasure)); got != want {
		t.Fatalf("招式行战斗轨 %d 条, want %d（主套路行的 SubSkill 条数）", got, want)
	}
	if traits.Treasure.TaoluID == "" {
		t.Fatal("主套路名应派生")
	}
}

func TestEnsureHealsStaleRowsOnly(t *testing.T) {
	tables := loadTreasureTree(t)
	// 空 → 重掷。
	var traits rolestate.ItemTraits
	traits.Treasure = &rolestate.TreasureState{}
	if !tables.Ensure(traits.Treasure, &traits, "treasure_abc") || len(traits.Treasure.RandomProps) == 0 {
		t.Fatal("空权威行应重掷")
	}
	// 合法 → 不动。
	before := append([]rolestate.TreasureProp(nil), traits.Treasure.RandomProps...)
	if tables.Ensure(traits.Treasure, &traits, "treasure_abc") {
		t.Fatal("合法行不该重掷")
	}
	if !reflect.DeepEqual(before, traits.Treasure.RandomProps) {
		t.Fatal("合法行被改写")
	}
	// 技能行 col1 非 0 → 重掷。
	traits.Treasure.RandomSkills[0].SkillID = 7
	if !tables.Ensure(traits.Treasure, &traits, "treasure_abc") {
		t.Fatal("col1 非 0 应重掷")
	}
	// 属性行发成 proppack id → 重掷。
	traits.Treasure.RandomProps[0].ID = 1512
	if !tables.Ensure(traits.Treasure, &traits, "treasure_abc") {
		t.Fatal("非法节号应重掷")
	}
	// 翡翠：固定两条 + 主套路同套路；副套路行（TaoLuType>0）是洗炼合法结果，不触发重掷。
	tables.Apply("treasure_31111", &traits)
	traits.Treasure.RandomSkills = append(traits.Treasure.RandomSkills,
		rolestate.TreasureSkill{ID: 3, Value: 10, TaoLuType: 1}, rolestate.TreasureSkill{ID: 4, Value: 10, TaoLuType: 1})
	if tables.Ensure(traits.Treasure, &traits, "treasure_31111") {
		t.Fatal("带副套路行的翡翠不该被重掷（参考服 2026-09-26 问题②）")
	}
	traits.Treasure.RandomProps[0].ID = 14
	if !tables.Ensure(traits.Treasure, &traits, "treasure_31111") {
		t.Fatal("翡翠缺固定气血行应重掷")
	}
}

func TestRerollStatsKeepsFamilies(t *testing.T) {
	tables := loadTreasureTree(t)
	kept := []rolestate.TreasureProp{{ID: 0, Value: 120}, {ID: 4, Value: 60, Lock: 1}}
	rolled := tables.RerollStats(kept)
	seen := map[int32]bool{0: true, 4: true}
	for _, p := range rolled {
		if seen[p.ID] {
			t.Fatalf("洗炼补出的族与保留行重复 %v", propIDs(rolled))
		}
		seen[p.ID] = true
	}
	if len(kept)+len(rolled) != AffixCount && len(seen) != len(families) {
		t.Fatalf("洗炼后总行数 = %d, want %d（族池耗尽除外）", len(kept)+len(rolled), AffixCount)
	}
	if got := tables.RerollStats(make([]rolestate.TreasureProp, AffixCount)); got != nil {
		t.Fatalf("已满 7 条不该再掷: %v", got)
	}
}

func TestPreviewResetValuesKeepsLockedRowsAndFamilies(t *testing.T) {
	tables := loadTreasureTree(t)
	st := &rolestate.TreasureState{
		RandomProps:  []rolestate.TreasureProp{{ID: 0, Value: 120, Lock: 1}, {ID: 14, Value: 1}, {ID: 4, Value: 60}},
		RandomSkills: []rolestate.TreasureSkill{{ID: 0, Value: 10}, {ID: 3, Value: 10, TaoLuType: 1}},
	}
	for i := 0; i < 50; i++ {
		props, skills := tables.PreviewResetValues(st, 1)
		if props[0].Value != 120 || props[0].Lock != 1 {
			t.Fatalf("锁定行被改: %+v", props[0])
		}
		if !reflect.DeepEqual(propIDs(props), []int32{0, 14, 4}) {
			t.Fatalf("重制不该换族: %v", propIDs(props))
		}
		// 主套路行按 limitelist 等级行掷；副套路行原样。
		if skills[0].Value < 10 || skills[0].Value > 20 || skills[1].Value != 10 {
			t.Fatalf("招式行重制错: %+v", skills)
		}
	}
	if lo, hi, ok := tables.SkillLimitRange(0, 3); !ok || lo != 12 || hi != 22 {
		t.Fatalf("等级越界应钳末行: %d %d %v", lo, hi, ok)
	}
	if got := tables.SkillMaxValue(rolestate.TreasureSkill{ID: 1}, 1); got != 1 {
		t.Fatalf("最大值应取等级行上界: %d", got)
	}
}

func TestSecondTaoluLifecycle(t *testing.T) {
	tables := loadTreasureTree(t)
	var traits rolestate.ItemTraits
	tables.Apply("treasure_abc", &traits)
	st := traits.Treasure
	st.RandomProps = []rolestate.TreasureProp{{ID: 0, Value: 120}, {ID: 4, Value: 60}} // 0+4 凑齐一组 → 2 级
	if got := tables.StarOf(st.RandomProps); got != 2 {
		t.Fatalf("稀有度 = %d, want 2（0+4 成组，14 不在）", got)
	}
	// 开通只能按顺序：跳槽拒绝。
	if AddSecondTaolu(st, 2, tables.SecondTaoLuSlots()) {
		t.Fatal("跳槽开通应拒绝")
	}
	if !AddSecondTaolu(st, 1, tables.SecondTaoLuSlots()) || st.SecondTaoLuCounts != 1 || st.SecondTaoLuActive != 1 {
		t.Fatalf("开通槽 1 失败: %+v", st)
	}
	// 分档定价：稀有度 ≤2 → costID 1；>2 → costID 2。
	if cost, ok := tables.SlotCost(tables.OpenCostTiers(), 2, 0); !ok || cost != 3 {
		t.Fatalf("开通定价(稀有度 0, 槽 2) = %d %v, want 3", cost, ok)
	}
	if cost, ok := tables.SlotCost(tables.OpenCostTiers(), 2, 3); !ok || cost != 9 {
		t.Fatalf("开通定价(稀有度 3, 槽 2) = %d %v, want 9", cost, ok)
	}
	// 指定古谱 CS_b（最多占 1 槽）。
	preview := tables.PreviewSecondTaolu(1, 2265, 1)
	if len(preview) != 2 {
		t.Fatalf("CS_b 只有 2 招，预览应给全部: %d", len(preview))
	}
	for _, row := range preview {
		if row.Type != TempTypeSkill || row.Flag != 1 || TempSkillFlag(row) != 1 {
			t.Fatalf("预览行应带目标槽号: %+v", row)
		}
	}
	slot, pending := SecondTaoluPending(preview)
	if slot != 1 || len(pending) != 2 {
		t.Fatalf("待落库行解析错: %d %d", slot, len(pending))
	}
	SaveSecondTaolu(st, slot, pending)
	if st.SecondTaoLuActive != 1 {
		t.Fatalf("替换后应激活槽 1: %+v", st)
	}
	// 主套路行保留，副套路行 = 预览行。
	main := MainSkillRowCount(st.RandomSkills)
	if main == 0 || len(st.RandomSkills) != int(main)+len(pending) {
		t.Fatalf("替换后行集错: 主 %d 总 %d", main, len(st.RandomSkills))
	}
	if got := tables.GupuSlotOf(st.RandomSkills); got != 1 {
		t.Fatalf("古谱槽 = %d, want 1", got)
	}
	// 同槽再替换：旧副套路行整体换掉，不累加。
	SaveSecondTaolu(st, 1, pending)
	if n := len(st.RandomSkills) - int(main); n != 2 {
		t.Fatalf("同槽替换后副套路行数 = %d, want 2", n)
	}
	// 切换：只有一个已指定槽 → 循环回自己。
	from, next, ok := ChangeSecondTaolu(st)
	if !ok || from != 1 || next != 1 {
		t.Fatalf("切换单槽: %d→%d %v", from, next, ok)
	}
	// 战斗轨：激活槽的招式包计入；未激活时副套路行不计。
	st.RandomSkills = []rolestate.TreasureSkill{{ID: 0, Value: 10}, {ID: 3, Value: 10, TaoLuType: 1}}
	// 战斗轨：激活槽的招式行计入（每击伤害＋掷值）；未激活时副套路行不计。
	wantActive := []SkillAdd{{Skill: "CS_a_01", Param: "PhyDamageAdd", Value: 10}, {Skill: "CS_b_01", Param: "PhyDamageAdd", Value: 10}}
	if got := tables.CombatSkillAdds(st); !reflect.DeepEqual(got, wantActive) {
		t.Fatalf("激活槽 1 的招式行 = %+v, want %+v", got, wantActive)
	}
	st.SecondTaoLuActive = 0
	tables.SyncCombat(st, &traits)
	if got := tables.CombatSkillAdds(st); !reflect.DeepEqual(got, wantActive[:1]) {
		t.Fatalf("未激活副套路不该计入: %+v, want %+v", got, wantActive[:1])
	}
}

func TestTempRowsAndMaxValues(t *testing.T) {
	tables := loadTreasureTree(t)
	st := &rolestate.TreasureState{
		RandomProps:  []rolestate.TreasureProp{{ID: 0, Value: 120}, {ID: 4, Value: 60}},
		RandomSkills: []rolestate.TreasureSkill{{ID: 0, Value: 10}, {ID: 3, Value: 10, TaoLuType: 1}},
	}
	if got := tables.MaxValues(st, 1); !reflect.DeepEqual(got, []int32{500, 400, 20}) {
		t.Fatalf("最大值列 = %v, want [500 400 20]（主套路行 only）", got)
	}
	rows := TempRows(st.RandomProps, []rolestate.TreasureSkill{{ID: 1, Value: 3}})
	if len(rows) != 3 || rows[0].Type != TempTypeProp || rows[2].Type != TempTypeSkill || rows[2].ID != 1 {
		t.Fatalf("预览行生成错: %+v", rows)
	}
	if TempSkillFlag(rows[2]) != 0 || TempSkillFlag(rolestate.TreasureTemp{Type: TempTypeProp, Flag: 2}) != 0 {
		t.Fatal("只有招式行带槽号")
	}
}

func TestRefreshPoolAndRollTaoluSkillRows(t *testing.T) {
	tables := loadTreasureTree(t)
	pool := tables.RefreshPool(SkillTypeSchool)
	if pool == nil || len(pool.Other) != 2 || len(pool.Special) != 1 {
		t.Fatalf("洗炼池装载错: %+v", pool)
	}
	if tpl, ok := tables.RefreshTemplateFor(pool, 5000); !ok || tpl != 2264 {
		t.Fatalf("核心区段掷点 5000 → %d %v, want 2264", tpl, ok)
	}
	if tables.RefreshPool(99) != nil {
		t.Fatal("未知门类应 nil")
	}
	// 整包 vs 封顶 4 条。
	all, ok := tables.RollTaoluSkillRows(1, 2264, 0)
	if !ok || len(all) != 3 {
		t.Fatalf("整包 2264 = %d %v, want 3", len(all), ok)
	}
	assign, _ := tables.RollTaoluSkillRows(1, 2264, AssignSkillRows)
	if len(assign) != 3 {
		t.Fatalf("招式不足 4 条给全部: %d", len(assign))
	}
	if _, ok := tables.RollTaoluSkillRows(1, 9999, 0); ok {
		t.Fatal("无招式段的模板应 false")
	}
	if tpl, ok := tables.AnyTaoluTemplate(); !ok || (tpl != 2264 && tpl != 2265) {
		t.Fatalf("任意模板 = %d %v", tpl, ok)
	}
}

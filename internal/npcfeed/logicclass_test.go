package npcfeed

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/logicclass"
)

// withTree 换 npcfeed 的类树来源（测试缝），返回还原函数。
func withTree(t *testing.T, xml string) func() {
	t.Helper()
	path := filepath.Join(t.TempDir(), "logic_class.xml")
	if err := os.WriteFile(path, []byte(xml), 0o644); err != nil {
		t.Fatal(err)
	}
	tree, err := logicclass.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return SetLogicTreeOf(func() *logicclass.Tree { return tree })
}

// IsCombatScript 的三种来源：仓内类树（并入的类在 AttackNpc 族）、自定义类树
// （族里有的才算，缓存随 SetLogicTreeOf 清掉）、类树缺族 / 缺席（按原两个字面量
// 回落）。
func TestIsCombatScript(t *testing.T) {
	// 缺省来源＝仓内 testdata/logic_class.xml：并入的类算战斗类，数据说不并的不算。
	for script, want := range map[string]bool{
		"AttackNpc": true, "bossnpc": true, " GuardTreasureNpc ": true, "NewWorldBossNpc": true, "PlayActNpc": true,
		"PetNpc": false, "DriveNpc": false, "CommonNpc": false, "": false,
	} {
		if got := IsCombatScript(script); got != want {
			t.Errorf("仓内类树 IsCombatScript(%q) = %v，期望 %v", script, got, want)
		}
	}

	// 自定义类树：缓存要跟着换——上一段刚用仓内树判过 GuardTreasureNpc。
	func() {
		defer withTree(t, `<logicclass><class id="npc"><class id="AttackNpc"><class id="XGuard"/></class><class id="BossNpc"/></class></logicclass>`)()
		for script, want := range map[string]bool{
			"XGuard": true, "AttackNpc": true,
			"BossNpc":          false, // 这棵树里 BossNpc 不在 AttackNpc 族
			"attacknpc":        true,  // 小写未登记 → 字面量回落
			"GuardTreasureNpc": false, // 未登记 → 字面量回落
		} {
			if got := IsCombatScript(script); got != want {
				t.Errorf("自定义类树 IsCombatScript(%q) = %v，期望 %v", script, got, want)
			}
		}
	}()

	// 类树在、缺 AttackNpc 族：全部按字面量回落（不能让整族 NPC 静默变非战斗）。
	func() {
		defer withTree(t, `<logicclass><class id="npc"><class id="CommonNpc"/></class></logicclass>`)()
		for script, want := range map[string]bool{"attacknpc": true, "BOSSNPC": true, "GuardTreasureNpc": false} {
			if got := IsCombatScript(script); got != want {
				t.Errorf("缺 AttackNpc 族 IsCombatScript(%q) = %v，期望 %v", script, got, want)
			}
		}
	}()

	// 类树缺席：字面量回落。
	func() {
		defer SetLogicTreeOf(func() *logicclass.Tree { return nil })()
		for script, want := range map[string]bool{"AttackNpc": true, "bossnpc": true, "GuardTreasureNpc": false} {
			if got := IsCombatScript(script); got != want {
				t.Errorf("类树缺席 IsCombatScript(%q) = %v，期望 %v", script, got, want)
			}
		}
	}()

	// 还原后又回到仓内类树。
	if !IsCombatScript("GuardTreasureNpc") || IsCombatScript("CommonNpc") {
		t.Fatal("还原来源后应回到仓内类树的判定")
	}
}

// 注册闸门：带 SubSceneNo 的并入战斗类与 AttackNpc 同口径闸住；数据说不并的类不受影响。
func TestEligibleMergedCombatClass(t *testing.T) {
	sub := func() Placement { return Placement{Attrs: map[string]string{"SubSceneNo": "8338"}} }
	for _, tc := range []struct {
		p      Placement
		script string
		want   bool
	}{
		{sub(), "PlayActNpc", false},
		{sub(), "GuardTreasureNpc", false},
		{sub(), "PetNpc", true},
		{Placement{Attrs: map[string]string{}}, "PlayActNpc", true},
	} {
		if got := eligible(tc.p, tc.script); got != tc.want {
			t.Errorf("eligible(SubSceneNo=%q, %s) = %v，期望 %v", tc.p.Attrs["SubSceneNo"], tc.script, got, tc.want)
		}
	}
}

// 巡逻互斥：并入的战斗类不绑路线（与 AttackNpc 同口径）。
func TestBindPatrolSkipsMergedCombatClass(t *testing.T) {
	spawns := []Spawn{
		{Script: "PlayActNpc", PathID: "p1"},
		{Script: "GuardTreasureNpc", PathID: "p1"},
		{Script: "AttackNpc", PathID: "p1"},
	}
	stats := BindPatrol(spawns, map[string]*Route{"p1": {PathID: "p1"}}, 0)
	if stats.Stand != 3 {
		t.Fatalf("战斗类（并入的两个 + AttackNpc）都应站立（Stand=3），得 %+v", stats)
	}
	for i := range spawns {
		if spawns[i].Schedule != nil {
			t.Errorf("%s 不该绑上巡逻时间表", spawns[i].Script)
		}
	}
}

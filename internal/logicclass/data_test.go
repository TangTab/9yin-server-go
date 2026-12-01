package logicclass

import (
	"bufio"
	"bytes"
	"io/fs"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

// 类树 ↔ 数据一致性：仓内 testdata 层里的物品 / NPC / 场景 / 技能数据用到的
// 类名，类树（testdata/logic_class.xml）必须都登记——新数据到了、类树没补，
// 这里先红，而不是线上按未登记类零应答。
//
// 另守两条「按类分派不改行为」的前提（fssoloworld/itemclass.go）：带学习包的
// 行都在 LearnBook 族、带 CapitalType 的行都是 CapitalItem——这两条一旦被新
// 数据打破，对应物品会从受理变成拒收。

const repoRoot = "../../testdata"

var (
	scriptAttr      = regexp.MustCompile(`\bscript="([^"]*)"`)
	propertyRow     = regexp.MustCompile(`(?s)<Property\b[^>]*?/>`)
	attrOf          = func(name string) *regexp.Regexp { return regexp.MustCompile(`\b` + name + `="([^"]*)"`) }
	learnPackAttr   = attrOf("LearnSkillPack")
	capitalTypeAttr = attrOf("CapitalType")
	skillPackAttr   = attrOf("SkillPackID")
	aiTemplateAttr  = attrOf("AITemplate")
)

// walkFiles 遍历 root 下匹配 suffix 的文件，逐个把内容交给 fn。
func walkFiles(t *testing.T, root, suffix string, fn func(raw []byte)) {
	t.Helper()
	err := res.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, suffix) {
			return nil
		}
		raw, err := res.ReadFile(path)
		if err != nil {
			return err
		}
		fn(raw)
		return nil
	})
	if err != nil {
		t.Fatalf("遍历 %s: %v", root, err)
	}
}

// itemRowFlags 一个 script 在物品模板行上的形态：行数、带学习包的行、带
// CapitalType 的行。
type itemRowFlags struct{ rows, learn, capital int }

// scanItemRows 物品模板行（ini/Item/*.xml 的 <Property/>）按 script 汇总形态。
func scanItemRows(t *testing.T) map[string]*itemRowFlags {
	t.Helper()
	out := map[string]*itemRowFlags{}
	walkFiles(t, repoRoot+"/ini/Item", ".xml", func(raw []byte) {
		for _, row := range propertyRow.FindAll(raw, -1) {
			script := ""
			if m := scriptAttr.FindSubmatch(row); m != nil {
				script = string(m[1])
			}
			flags := out[script]
			if flags == nil {
				flags = &itemRowFlags{}
				out[script] = flags
			}
			flags.rows++
			if m := learnPackAttr.FindSubmatch(row); m != nil && string(m[1]) != "" && string(m[1]) != "0" {
				flags.learn++
			}
			if m := capitalTypeAttr.FindSubmatch(row); m != nil && string(m[1]) != "" {
				flags.capital++
			}
		}
	})
	return out
}

// npcCombatStat 一个 script 在 NPC 模板行上的战斗签名：行数、带技能包的行、
// 带 AI 模板的行。
type npcCombatStat struct{ rows, skill, ai int }

// combatExempt 数据上像战斗类、但不并入 AttackNpc 的 NPC 类及理由。目前为空
// （像战斗类却没并的——宠物混着服务行、火炮无 AI 模板——签名本身就不过关）。
var combatExempt = map[string]string{}

// scanNpcCombat NPC 模板行（ini/Npc/NpcConfig/**/*.xml 的 <Property/>）按
// script 汇总战斗签名。
func scanNpcCombat(t *testing.T) map[string]*npcCombatStat {
	t.Helper()
	out := map[string]*npcCombatStat{}
	walkFiles(t, repoRoot+"/ini/Npc/NpcConfig", ".xml", func(raw []byte) {
		for _, row := range propertyRow.FindAll(raw, -1) {
			script := ""
			if m := scriptAttr.FindSubmatch(row); m != nil {
				script = string(m[1])
			}
			st := out[script]
			if st == nil {
				st = &npcCombatStat{}
				out[script] = st
			}
			st.rows++
			if m := skillPackAttr.FindSubmatch(row); m != nil && string(m[1]) != "" && string(m[1]) != "0" {
				st.skill++
			}
			if m := aiTemplateAttr.FindSubmatch(row); m != nil && strings.TrimSpace(string(m[1])) != "" {
				st.ai++
			}
		}
	})
	return out
}

func TestRepoTreeCoversData(t *testing.T) {
	tree, err := Load(repoRoot + "/" + fileName)
	if err != nil {
		t.Fatalf("装载仓内类树: %v", err)
	}
	for _, root := range []string{"player", "scene", "npc", "item", "Skill", "Buffer"} {
		if !tree.Has(root) {
			t.Errorf("类树缺根 %s", root)
		}
	}

	check := func(what string, scripts map[string]int) {
		var missing []string
		for script := range scripts {
			if script != "" && !tree.Has(script) {
				missing = append(missing, script)
			}
		}
		sort.Strings(missing)
		if len(missing) > 0 {
			t.Errorf("%s 数据里有 %d 个类名未登记到类树: %s", what, len(missing), strings.Join(missing, " "))
		}
	}
	// 物品的类名计数直接取自形态扫描（同一遍读文件）；NPC 另扫（同时取战斗签名）。
	items := scanItemRows(t)
	itemScripts := map[string]int{}
	for script, flags := range items {
		itemScripts[script] = flags.rows
	}
	check("物品", itemScripts)
	npcs := scanNpcCombat(t)
	npcScripts := map[string]int{}
	for script, st := range npcs {
		npcScripts[script] = st.rows
	}
	check("NPC", npcScripts)

	// 场景：ini/scenes.ini 的 Script=…（GBK 文件，类名是 ASCII）。
	if raw, err := res.ReadFile(repoRoot + "/scenes.ini"); err != nil {
		t.Logf("仓内无 scenes.ini，跳过场景核对: %v", err)
	} else {
		scenes := map[string]int{}
		scanner := bufio.NewScanner(bytes.NewReader(raw))
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if key, value, ok := strings.Cut(line, "="); ok && strings.EqualFold(strings.TrimSpace(key), "Script") {
				scenes[strings.TrimSpace(value)]++
			}
		}
		if len(scenes) == 0 {
			t.Fatal("scenes.ini 没解析到 Script")
		}
		check("场景", scenes)
	}

	// 技能：share/skill 各表的 script（稳定的小集合，直接列）。
	for _, script := range []string{"SkillNormal", "SkillLock", "NeiGong", "JingMai", "XueWei", "QGSkill", "ZhenFa", "Zhenfa", "ShouFa", "Buffer"} {
		if !tree.Has(script) {
			t.Errorf("技能类 %s 未登记", script)
		}
	}

	// 按类分派不改行为的前提。
	var learnOutside, capitalOutside []string
	for script, flags := range items {
		if flags.learn > 0 && !tree.IsA(script, "LearnBook") {
			learnOutside = append(learnOutside, script)
		}
		if flags.capital > 0 && !tree.IsA(script, "CapitalItem") {
			capitalOutside = append(capitalOutside, script)
		}
	}
	sort.Strings(learnOutside)
	sort.Strings(capitalOutside)
	if len(learnOutside) > 0 {
		t.Errorf("带 LearnSkillPack 却不在 LearnBook 族的 script（这些物品会从受理变成拒收）: %s", strings.Join(learnOutside, " "))
	}
	if len(capitalOutside) > 0 {
		t.Errorf("带 CapitalType 却不是 CapitalItem 的 script: %s", strings.Join(capitalOutside, " "))
	}

	// 战斗类的前提：NPC 数据上与 AttackNpc / BossNpc 同签名（多数行带技能包、
	// 几乎全带 AI 模板）的类要并入 AttackNpc 族——否则注册闸门 / 巡逻 / 战斗
	// 判定把它当非战斗 NPC。数据说了不该并的类写进 combatExempt 并注明理由。
	var combatOutside []string
	for script, st := range npcs {
		if st.rows < 5 || st.skill*100/st.rows < 60 || st.ai*100/st.rows < 95 || tree.IsA(script, "AttackNpc") {
			continue
		}
		if _, exempt := combatExempt[script]; !exempt {
			combatOutside = append(combatOutside, script)
		}
	}
	sort.Strings(combatOutside)
	if len(combatOutside) > 0 {
		t.Errorf("数据上是战斗类（≥60%% 行带 SkillPackID、≥95%% 带 AI 模板）却没并入 AttackNpc 族的 NPC 类: %s",
			strings.Join(combatOutside, " "))
	}
	for script := range combatExempt {
		if tree.IsA(script, "AttackNpc") {
			t.Errorf("%s 在 combatExempt 里却已并入 AttackNpc，清单该删", script)
		}
	}
}

// 类树里不该有重名（config 对重名类改名 #dup）。
func TestRepoTreeNoDuplicateIDs(t *testing.T) {
	tree, err := Load(repoRoot + "/" + fileName)
	if err != nil {
		t.Fatal(err)
	}
	for _, root := range tree.Roots() {
		for _, class := range tree.Classes(root) {
			if strings.Contains(class, "#dup") {
				t.Errorf("类树有重名类: %s", class)
			}
		}
	}
}

// 分派方依赖的继承关系（使用链 / 战斗判定按这些族挂处理）。
func TestRepoTreeDispatchRelations(t *testing.T) {
	tree, err := Load(repoRoot + "/" + fileName)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id, ancestor string
		want         bool
	}{
		{"SkillPage", "LearnBook", true},
		{"SkillBook", "LearnBook", true},
		{"SkillScroll", "LearnBook", true},
		{"SkillBookTag", "LearnBook", false}, // 不带 LearnSkillPack
		{"CapitalItem", "CapitalItem", true},
		{"CarryMoneyItem", "CapitalItem", false},
		{"Bag", "BagExpand", true},
		{"BossNpc", "AttackNpc", true},
		{"AttackNpc", "AttackNpc", true},
		// 数据上同签名、已并入的类（守宝 / 世界首领 / 埋伏怪 / 骑战兵…）。
		{"GuardTreasureNpc", "AttackNpc", true},
		{"NewWorldBossNpc", "BossNpc", true},
		{"PlayActNpc", "AttackNpc", true},
		{"RidingBattleArcherNpc", "AttackNpc", true},
		// 数据说不该并的：宠物（混着服务行、半数不可攻击）、火炮（无 AI 模板）。
		{"PetNpc", "AttackNpc", false},
		{"DriveNpc", "AttackNpc", false},
		{"CommonNpc", "AttackNpc", false},
		{"SkillNormal", "Skill", true},
		{"SkillLock", "Skill", true},
	} {
		if got := tree.IsA(tc.id, tc.ancestor); got != tc.want {
			t.Errorf("IsA(%q, %q) = %v，期望 %v", tc.id, tc.ancestor, got, tc.want)
		}
	}
	if got, want := tree.Family("SkillPage", "item"), "Book"; got != want {
		t.Errorf("Family(SkillPage, item) = %q，期望 %q", got, want)
	}
	if got, want := tree.Family("BossNpc", "npc"), "AttackNpc"; got != want {
		t.Errorf("Family(BossNpc, npc) = %q，期望 %q", got, want)
	}
}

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

const repoRoot = "../../testdata"

var scriptAttr = regexp.MustCompile(`\bscript="([^"]+)"`)

// collectScripts 遍历 root 下匹配 suffix 的文件，收集 script="…" 的取值。
func collectScripts(t *testing.T, root, suffix string) map[string]int {
	t.Helper()
	out := map[string]int{}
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
		for _, m := range scriptAttr.FindAllSubmatch(raw, -1) {
			out[string(m[1])]++
		}
		return nil
	})
	if err != nil {
		t.Fatalf("遍历 %s: %v", root, err)
	}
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
		for script, n := range scripts {
			if script != "" && !tree.Has(script) {
				missing = append(missing, script)
			}
			_ = n
		}
		sort.Strings(missing)
		if len(missing) > 0 {
			t.Errorf("%s 数据里有 %d 个类名未登记到类树: %s", what, len(missing), strings.Join(missing, " "))
		}
	}
	check("物品", collectScripts(t, repoRoot+"/ini/Item", ".xml"))
	check("NPC", collectScripts(t, repoRoot+"/ini/Npc/NpcConfig", ".xml"))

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
		{"GuardTreasureNpc", "AttackNpc", false}, // 战斗链未接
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

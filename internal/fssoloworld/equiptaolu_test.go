package fssoloworld

// equiptaolu_test.go 定制武器招式词条按套路掷（equiptaolu.go）：手工索引的落点与
// 40% / 20% 概率、合成根的清单、真实 share 树上太极剑的三个池与铁匠单剑的烙印。

import (
	"bytes"
	"math"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
)

// handIndex 手工索引：a / b 是单剑 102 的两个套路（实 / 虚 / 怒齐全），c 是单刀 101
// 的套路（只有实招池）。
func handIndex() *equipTaoluIndex {
	a := &equipTaolu{key: "a", name: "甲", weapon: []int32{102},
		pools: map[string][]string{equipMoveShi: {"a1", "a2"}, equipMoveXu: {"ax"}, equipMoveNu: {"an"}}}
	b := &equipTaolu{key: "b", name: "乙", weapon: []int32{102},
		pools: map[string][]string{equipMoveShi: {"b1"}, equipMoveXu: {"bx"}, equipMoveNu: {"bn"}}}
	c := &equipTaolu{key: "c", name: "", weapon: []int32{101},
		pools: map[string][]string{equipMoveShi: {"c1"}}}
	idx := emptyEquipTaoluIndex()
	idx.byKey = map[string]*equipTaolu{"a": a, "b": b, "c": c}
	idx.byWeapon = map[int32][]*equipTaolu{102: {a, b}, 101: {c}}
	for _, id := range []string{"a1", "a2", "ax", "an", "b1", "bx", "bn", "c1"} {
		idx.moves[id] = "招" + id
	}
	return idx
}

func TestTaoluRollExplicitTaolu(t *testing.T) {
	idx := handIndex()
	for round := 0; round < 20; round++ {
		picks, err := idx.roll(102, " A ") // 键不分大小写
		if err != nil {
			t.Fatal(err)
		}
		if len(picks) != 3 {
			t.Fatalf("应出三条: %+v", picks)
		}
		for i, want := range []string{equipMoveShi, equipMoveXu, equipMoveNu} {
			if picks[i].taolu != "a" || picks[i].kind != want || !strings.HasPrefix(picks[i].pack, "a") {
				t.Errorf("第 %d 条 = %+v, want 套路 a 的 %s", i, picks[i], want)
			}
			if !strings.HasPrefix(picks[i].move, "招a") {
				t.Errorf("招式名 = %q, want 记在索引里的", picks[i].move)
			}
		}
		if picks[0].pack == "ax" || picks[0].pack == "an" {
			t.Errorf("实招位出了 %q", picks[0].pack)
		}
	}
	if got := taoluPicksText(idx, mustRoll(t, idx, 102, "a")); !strings.Contains(got, "实招[甲·招a") ||
		!strings.Contains(got, "虚招[甲·招ax") || !strings.Contains(got, "怒招[甲·招an") {
		t.Errorf("摘要 = %q", got)
	}
}

func mustRoll(t *testing.T, idx *equipTaoluIndex, weaponType int, taolu string) []equipTaoluPick {
	t.Helper()
	picks, err := idx.roll(weaponType, taolu)
	if err != nil {
		t.Fatal(err)
	}
	return picks
}

// TestTaoluRollSameTaoluChance 随机模式：第一条的套路在可用套路里等概率，后两条沿用
// 第一条的概率分别是 40% / 20%，不沿用时换成另一套。
func TestTaoluRollSameTaoluChance(t *testing.T) {
	idx := handIndex()
	const runs = 6000
	same2, same3, firstA := 0, 0, 0
	for i := 0; i < runs; i++ {
		picks := mustRoll(t, idx, 102, "")
		if picks[0].taolu == "a" {
			firstA++
		}
		if picks[1].taolu == picks[0].taolu {
			same2++
		}
		if picks[2].taolu == picks[0].taolu {
			same3++
		}
		for _, pick := range picks[1:] {
			if pick.taolu != picks[0].taolu && pick.taolu == "a" && picks[0].taolu == "a" {
				t.Fatalf("不沿用时应换成另一套: %+v", picks)
			}
		}
	}
	near := func(got, want float64) bool { return math.Abs(got-want) < 0.03 }
	if r := float64(same2) / runs; !near(r, 0.4) {
		t.Errorf("第二条沿用第一条套路的比例 = %.3f, want 0.40", r)
	}
	if r := float64(same3) / runs; !near(r, 0.2) {
		t.Errorf("第三条沿用第一条套路的比例 = %.3f, want 0.20", r)
	}
	if r := float64(firstA) / runs; !near(r, 0.5) {
		t.Errorf("第一条取到套路的分布 = %.3f, want 0.50（等概率）", r)
	}
}

// TestTaoluRollFallbackPool 套路缺某类的池：按 实 → 虚 → 怒 → 其余 回落；只有一套
// 可用时随机模式恒沿用。
func TestTaoluRollFallbackPool(t *testing.T) {
	idx := handIndex()
	for i := 0; i < 10; i++ {
		picks := mustRoll(t, idx, 101, "c")
		if len(picks) != 3 {
			t.Fatalf("应出三条: %+v", picks)
		}
		for _, pick := range picks {
			if pick.pack != "c1" {
				t.Errorf("只有实招池的套路应全回落到 c1: %+v", picks)
			}
		}
		picks = mustRoll(t, idx, 101, "")
		for _, pick := range picks {
			if pick.taolu != "c" {
				t.Errorf("单刀只有一套可用，应沿用: %+v", picks)
			}
		}
	}
}

func TestTaoluRollErrors(t *testing.T) {
	idx := handIndex()
	if _, err := idx.roll(103, ""); err == nil || !strings.Contains(err.Error(), "匕首") {
		t.Errorf("没有可用套路应报错并带类型名: %v", err)
	}
	if _, err := idx.roll(102, "zzz"); err == nil || !strings.Contains(err.Error(), "没有套路") {
		t.Errorf("未知套路应报错: %v", err)
	}
	if _, err := idx.roll(101, "a"); err == nil || !strings.Contains(err.Error(), "不适用单刀") {
		t.Errorf("套路不适用该武器应报错: %v", err)
	}
	if _, err := emptyEquipTaoluIndex().roll(102, ""); err == nil {
		t.Error("空索引应报错")
	}
}

func TestAffixNames(t *testing.T) {
	for comment, want := range map[string]string{
		"太极剑的蜻蜓点水威力增加1成":  "蜻蜓点水",
		"炮拳的踏步冲拳招式威力提升1成": "踏步冲拳",
		"达摩棍法的佛光普照威力增加1成": "佛光普照",
		"测试":                "",
		"某招式":               "",
		"甲的乙的丙威力增加1成":       "",
		"Long 的 名 字 威力增加1成": "名 字",
	} {
		if got := affixMoveName(comment); got != want {
			t.Errorf("affixMoveName(%q) = %q, want %q", comment, got, want)
		}
	}
	for comment, want := range map[string]string{
		"太极剑的蜻蜓点水威力增加1成": "太极剑",
		"测试": "",
	} {
		if got := affixTaoluName(comment); got != want {
			t.Errorf("affixTaoluName(%q) = %q, want %q", comment, got, want)
		}
	}
}

// TestEquipTaoluSyntheticRoot 合成根（equiptmpl_test.go 的六表）：目录里查不到的招式
// 按 ConfigID 推套路、skill_new 的 UseLimit 取兵器、类别记实招；gm taolu 清单按它出。
func TestEquipTaoluSyntheticRoot(t *testing.T) {
	s, _ := equipTmplFixture(t)
	idx := s.equipTaoluIndexOf()
	swords := idx.list(105)
	// 注释「测试」不是「<套路>的<招式>…」形态、合成根也没有 stringname：显示名回落到键。
	if len(swords) != 1 || swords[0].key != "sw_skill" || swords[0].displayName() != "sw_skill" {
		t.Fatalf("双剑 105 的套路 = %+v", *swords[0])
	}
	if len(swords[0].pools[equipMoveShi]) != 1 || swords[0].pools[equipMoveShi][0] != "3004" {
		t.Errorf("sw_skill 的池 = %+v, want 实招 [3004]", swords[0].pools)
	}
	if got := idx.list(102); len(got) != 0 {
		t.Errorf("单剑 102 不该有套路: %+v", got)
	}
	var buf bytes.Buffer
	s.gmTaoluList(&buf, []string{"taolu", "105"})
	if out := buf.String(); out != ">sw_skill|sw_skill|实1 虚0 怒0\r>end\r" {
		t.Errorf("清单 = %q", out)
	}
	buf.Reset()
	s.gmTaoluList(&buf, []string{"taolu"})
	if out := buf.String(); !strings.HasPrefix(out, ">usage: gm taolu") || !strings.HasSuffix(out, ">end\r") {
		t.Errorf("缺类型应回 usage: %q", out)
	}
	buf.Reset()
	s.gmTaoluList(&buf, []string{"taolu", "999"})
	if out := buf.String(); !strings.HasPrefix(out, ">usage: gm taolu") {
		t.Errorf("非法类型应回 usage: %q", out)
	}
}

// TestEquipTaoluRealTree 真实 share 树：太极剑（cs_wd_tjj）在单剑 102 下，三个池
// 8 / 2 / 2（EffectType 1 / 2 与 AConsumeSP>0 的怒招）；清单带显示名；铁匠单剑选
// 太极剑 → 实 / 虚 / 怒三条烙进实例。
func TestEquipTaoluRealTree(t *testing.T) {
	f := equipFixture(t)
	s, pl := f.s, f.pl
	pl.roleState.Sex = 1
	idx := s.equipTaoluIndexOf()
	tjj := idx.byKey["cs_wd_tjj"]
	if tjj == nil {
		t.Fatalf("真实树里没有 cs_wd_tjj：清单 102 = %d 个套路", len(idx.list(102)))
	}
	if tjj.displayName() != "太极剑" || !containsInt32(tjj.weapon, 102) {
		t.Errorf("太极剑 = 名 %q 兵器 %v", tjj.displayName(), tjj.weapon)
	}
	if len(tjj.pools[equipMoveShi]) != 8 || len(tjj.pools[equipMoveXu]) != 2 || len(tjj.pools[equipMoveNu]) != 2 {
		t.Errorf("太极剑的池 = 实 %d 虚 %d 怒 %d, want 8 / 2 / 2", len(tjj.pools[equipMoveShi]), len(tjj.pools[equipMoveXu]), len(tjj.pools[equipMoveNu]))
	}
	// 怒招池的两条：太极剑舞 CS_wd_tjj07 与 风扫梅花 CS_wd_tjj09（消耗包 AConsumeSP=50）。
	for _, pack := range tjj.pools[equipMoveNu] {
		def, ok := s.skillPacksOf().Pack(modifypack.Skill, pack)
		if !ok {
			t.Fatalf("怒招池的包 %s 不在招式包集", pack)
		}
		if def.Rows[0].Target != "CS_wd_tjj07" && def.Rows[0].Target != "CS_wd_tjj09" {
			t.Errorf("怒招池的包 %s 首目标 = %s", pack, def.Rows[0].Target)
		}
	}
	list := idx.list(102)
	if len(list) < 30 {
		t.Fatalf("单剑 102 的套路只有 %d 个", len(list))
	}
	for i := 1; i < len(list); i++ {
		if list[i-1].key > list[i].key {
			t.Fatalf("清单没按键升序：%s > %s", list[i-1].key, list[i].key)
		}
	}
	for round := 0; round < 10; round++ {
		picks := mustRoll(t, idx, 102, "cs_wd_tjj")
		if packs := taoluPickPacks(picks); len(packs) != 3 {
			t.Errorf("太极剑实 / 虚 / 怒应三条不同的包: %+v", picks)
		}
	}
	var buf bytes.Buffer
	s.gmTaoluList(&buf, []string{"taolu", "102"})
	if out := buf.String(); !strings.Contains(out, ">cs_wd_tjj|太极剑|实8 虚2 怒2\r") {
		t.Errorf("清单里应有太极剑一行: %q", strings.Split(out, "\r")[0])
	}
	if _, err := idx.roll(101, "cs_wd_tjj"); err == nil || !strings.Contains(err.Error(), "不适用单刀") {
		t.Errorf("太极剑配单刀应报错: %v", err)
	}
	summary, err := s.equipTemplateWeapon(pl, 102, equipTmplCrafterBlacksmith, "cs_wd_tjj")
	if err != nil {
		t.Fatal(err)
	}
	item := lastBagItem(pl, "sword_60501")
	if item == nil || len(item.Skills) != 3 {
		t.Fatalf("铁匠单剑的招式词条 = %+v（摘要 %s）", item, summary)
	}
	if !strings.Contains(summary, "实招[太极剑·") || !strings.Contains(summary, "虚招[太极剑·") || !strings.Contains(summary, "怒招[太极剑·") {
		t.Errorf("摘要 = %q", summary)
	}
	// 随机模式（不带套路）也出三条。
	if summary, err = s.equipTemplateWeapon(pl, 102, equipTmplCrafterBlacksmith, ""); err != nil {
		t.Fatal(err)
	}
	if item = lastBagItem(pl, "sword_60501"); item == nil || len(item.Skills) < 1 || len(item.Skills) > 3 {
		t.Fatalf("随机套路的招式词条 = %+v（摘要 %s）", item, summary)
	}
}

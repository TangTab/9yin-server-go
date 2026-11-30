package fssoloworld

// combatgroups_test.go 结算管线的分组部件（设计书 §3.6.3，M5 第二批）：匹配乘区表、
// 面板伤害倍率、招式加成行（直加 / 百分比）与兵录平加经 rollHit 进结算。skillpack 取
// 自造包（真实包两万多节，夹带太多）。

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/bingludata"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/neigongdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/script"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
	"github.com/lizhanyin/9yin-server-go/internal/treasure"
)

// 攻略 §五：同阵 +20%、任一方太极 +16%、异阵 0。套路的 1~4 按门派数据归阵（K14）。
func TestMatchBonus(t *testing.T) {
	for _, tc := range []struct {
		neiGong, taolu int32
		want           float64
	}{
		{7, 1, 0.2}, {7, 4, 0.2}, {7, 7, 0.2}, {7, 2, 0}, {7, 3, 0}, {7, 6, 0}, {7, 5, 0.16},
		{6, 2, 0.2}, {6, 3, 0.2}, {6, 6, 0.2}, {6, 1, 0}, {6, 4, 0}, {6, 7, 0}, {6, 5, 0.16},
		{5, 1, 0.16}, {5, 4, 0.16}, {5, 5, 0.16}, {5, 6, 0.16}, {5, 7, 0.16},
		{0, 1, 0}, {7, 0, 0}, {0, 0, 0}, {9, 1, 0},
	} {
		if got := matchBonus(tc.neiGong, tc.taolu); got != tc.want {
			t.Errorf("内功 %d × 套路 %d：匹配乘区 = %g, want %g", tc.neiGong, tc.taolu, got, tc.want)
		}
	}
}

// 面板伤害倍率：两位之和、按伤害系取名；面板没有这一位按 1。
func TestDamageMulFromPanel(t *testing.T) {
	attacker := map[string]float64{"PhyDamageMul": 1.1, "PhyDamageMulAdd": 0.2, "StiDamageMul": 1.25}
	for _, tc := range []struct {
		damageType int
		want       float64
	}{{0, 1.3}, {1, 1.25}, {2, 1}, {3, 1}, {4, 1}} {
		var ctx script.HitContext
		applyDamageSchool(&ctx, attacker, nil, tc.damageType)
		if ctx.DamageMul != tc.want {
			t.Errorf("伤害系 %d：倍率 = %g, want %g", tc.damageType, ctx.DamageMul, tc.want)
		}
	}
}

// installSkillPacks 自造 skillpack 集（先让真实目录落缓存，再整包替换 skillpack 集；
// 用例结束还原）。
func installSkillPacks(t *testing.T, s *Server, body string) {
	t.Helper()
	s.equipCatalogOf()
	root := t.TempDir()
	dir := filepath.Join(root, "share", "modifypack")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "skillpack.ini"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	packs, err := modifypack.Load(root, modifypack.Skill)
	if err != nil {
		t.Fatal(err)
	}
	equipCatalogMu.Lock()
	prev := skillPacksCached
	skillPacksCached = packs
	equipCatalogMu.Unlock()
	t.Cleanup(func() {
		equipCatalogMu.Lock()
		skillPacksCached = prev
		equipCatalogMu.Unlock()
	})
}

// applySkillBonus 的分组位：威力直加行与百分比行进同一个加法组、每击行进平加、别的参数
// 不看、面板倍率不叠招式行；匹配乘区按运行内功 × 招式 ConfigID 的五行（真实
// wuxuebaseinfo：ng_gb_001 阳刚 7、ng_em_001 阴柔 6、ng_wd_001 太极 5；招式
// CS_sl_djgq02 取 1 阳刚、CS_base_pgd01 取 3 阴柔、CS_change_1 取 5 太极）。
func TestApplySkillBonus(t *testing.T) {
	f := newCombatFixture(t, 1, nil)
	s, pl := f.s, f.pl
	resetNeiGongCatalog()
	t.Cleanup(resetNeiGongCatalog)
	catalog := s.neiGongCatalogOf()
	if catalog == nil || catalog.WuXingOf("ng_gb_001") != 7 || catalog.WuXingOf("CS_sl_djgq02") != 1 ||
		catalog.WuXingOf("CS_base_pgd01") != 3 || catalog.WuXingOf("CS_change_1") != 5 || catalog.WuXingOf("ng_em_001") != 6 {
		t.Skipf("测试根的 wuxuebaseinfo 没有锚点节（ng_gb_001 / CS_sl_djgq02…），目录=%v", catalog != nil)
	}
	installSkillPacks(t, s, "[91001]\nr=CS_sl_djgq02,PhyDamageMul,0.3,0\nr=CS_sl_djgq02,MaxMeleeDamage,10,0\n"+
		"[91002]\nr=CS_sl_djgq02,PhyDamageMul,30,1\nr=other_skill,PhyDamageMul,5,0\n"+
		"[91003]\nr=CS_sl_djgq02,PhyDamageAdd,10,0\nr=CS_sl_djgq02,StiDamageMul,0.25,0\n")
	wear := func(skills ...string) {
		pl.roleState.Equips = []rolestate.EquipItem{{Slot: 22, ConfigID: "x", EquipType: "Weapon", ItemType: 101,
			ItemTraits: rolestate.ItemTraits{Skills: skills}}}
	}
	neiGong := map[int32]string{7: "ng_gb_001", 6: "ng_em_001", 5: "ng_wd_001"}
	skillOf := map[int32]string{1: "CS_sl_djgq02", 3: "CS_base_pgd01", 5: "CS_change_1"}
	for _, tc := range []struct {
		name                       string
		skills                     []string
		neiGong, skill, school     int32
		wantAdd, wantFlat, wantMul float64
		wantMatch                  float64
	}{
		{"空", nil, 7, 1, 0, 0, 0, 1, 0.2},
		{"威力直加行", []string{"91001"}, 7, 1, 0, 0.3, 0, 1, 0.2},
		{"威力百分比行", []string{"91002"}, 7, 1, 0, 0.3, 0, 1, 0.2},
		{"两行同一加法组", []string{"91001", "91002"}, 7, 1, 0, 0.6, 0, 1, 0.2},
		{"每击行进平加", []string{"91003"}, 7, 1, 0, 0, 10, 1, 0.2},
		{"威力 × 每击", []string{"91001", "91003"}, 7, 1, 0, 0.3, 10, 1, 0.2},
		{"内功系只看 Sti 两名", []string{"91001", "91003"}, 7, 1, 1, 0.25, 0, 1, 0.2},
		{"异阵无乘区", nil, 6, 1, 0, 0, 0, 1, 0},
		{"太极内功 +16%", nil, 5, 1, 0, 0, 0, 1, 0.16},
		{"阴柔招式 × 太极内功", nil, 5, 3, 0, 0, 0, 1, 0.16},
		{"太极招式 × 阴柔内功", nil, 6, 5, 0, 0, 0, 1, 0.16},
		{"招式未收录", nil, 7, 0, 0, 0, 0, 1, 0},
	} {
		wear(tc.skills...)
		pl.roleState.CurNeiGong = neiGong[tc.neiGong]
		def := skilldata.Definition{ID: skillOf[tc.skill], TaoLu: "tl_normal"}
		var ctx script.HitContext
		applyDamageSchool(&ctx, map[string]float64{}, nil, int(tc.school))
		s.applySkillBonus(&ctx, pl, def, int(tc.school))
		if ctx.AdditiveBonus != tc.wantAdd || ctx.FlatDamage != tc.wantFlat || ctx.DamageMul != tc.wantMul || ctx.MatchBonus != tc.wantMatch {
			t.Errorf("%s：加法组 %g 平加 %g 倍率 %g 匹配 %g, want %g %g %g %g", tc.name, ctx.AdditiveBonus, ctx.FlatDamage, ctx.DamageMul, ctx.MatchBonus,
				tc.wantAdd, tc.wantFlat, tc.wantMul, tc.wantMatch)
		}
	}
	// 面板倍率两位之和作底，招式威力行不叠进去；面板没有按 1。
	wear("91001")
	def := skilldata.Definition{ID: "CS_sl_djgq02"}
	var ctx script.HitContext
	ctx.Attacker = map[string]float64{"PhyDamageMul": 1.2, "PhyDamageMulAdd": 0.1}
	applyDamageSchool(&ctx, ctx.Attacker, nil, 0)
	s.applySkillBonus(&ctx, pl, def, 0)
	if ctx.AdditiveBonus != 0.3 || ctx.DamageMul != 1.3 {
		t.Errorf("面板倍率：加法组 %g 倍率 %g, want 0.3 1.3", ctx.AdditiveBonus, ctx.DamageMul)
	}
	// 没有运行内功：匹配乘区 0（不回落第一本）。
	pl.roleState.CurNeiGong = ""
	pl.roleState.NeiGong = []rolestate.NeiGongBook{{ConfigID: "ng_em_001"}}
	s.applySkillBonus(&ctx, pl, def, 0)
	if ctx.MatchBonus != 0 {
		t.Errorf("无运行内功：匹配乘区 = %g, want 0", ctx.MatchBonus)
	}
	// 兵录：手持武器（ItemType 101 → blade 行）等级的伤害加成；空手走 unarmed 行。
	installBingLuFixture(t)
	wear()
	pl.roleState.SetBingLuRow(bingludata.RowForItemType(101), rolestate.BingLuRow{Level: 1})
	if got := s.bingluDamage(pl); got != 5 {
		t.Errorf("持刀兵录 1 级：伤害加成 = %d, want 5", got)
	}
	if got := s.bingluPerHit(pl, 4); got != 1.25 {
		t.Errorf("兵录 5 按段数 4 分摊 = %g, want 1.25", got)
	}
	if got := s.bingluPerHit(pl, 1); got != 5 {
		t.Errorf("单段兵录 = %g, want 5", got)
	}
	pl.roleState.Equips = nil
	if got := s.bingluDamage(pl); got != 0 {
		t.Errorf("空手 unarmed 行 0 级：伤害加成 = %d, want 0", got)
	}
}

// TestGroupedPartsFeedSettlement 端到端：臂力 300 → 普攻原值 35，打 5000 外防的怪 23。
// 威力行 +0.3 → ⌊35×1.3×0.658⌋＝29、百分比行 30% 同为 29、两行（加法组 1.6）→ 36；
// 每击行 +10 → ⌊45×0.658⌋＝29、威力 × 每击 → 36；兵录 1 级（blade 行 DamAdd 5）→ 23＋5
// ＝28，分母击数 2 时 5/2 分摊。匹配乘区用普攻自己的 ConfigID 查 wuxuebaseinfo，配同阵
// 内功 ×1.2、异阵 0、太极 ×1.16。
func TestGroupedPartsFeedSettlement(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"PhysicsShieldBase": "5000", "MaxLife": "100000"})
	s, pl := f.s, f.pl
	resetNeiGongCatalog()
	t.Cleanup(resetNeiGongCatalog)
	catalog := s.neiGongCatalogOf()
	installBingLuFixture(t)
	pl.roleState.Str = 300
	prevRoll := combatRoll
	combatRoll = func() float64 { return 0.99 }
	t.Cleanup(func() { combatRoll = prevRoll })
	hit := func(skills []string, binglu, hurt int, neiGong string) (skilldata.Definition, float64) {
		t.Helper()
		pl.roleState.Equips = []rolestate.EquipItem{{Slot: 22, ConfigID: "x", EquipType: "Weapon", ItemType: 101,
			ItemTraits: rolestate.ItemTraits{Skills: skills}}}
		pl.roleState.SetBingLuRow(bingludata.RowForItemType(101), rolestate.BingLuRow{Level: binglu})
		pl.roleState.CurNeiGong = neiGong
		def, cast, seq := f.hookCast(t, `skill\none`)
		pl.panel = nil
		s.resolveSkillHit(pl, def, cast, hitPlan{times: []time.Duration{0}, hurt: hurt}, 1, seq)
		for _, item := range combatText(s, pl, f.monster, f.take()) {
			if m := hitDamageRe.FindStringSubmatch(item); m != nil {
				dmg, _ := strconv.ParseFloat(m[1], 64)
				return def, dmg
			}
		}
		t.Fatalf("没有伤害帧")
		return skilldata.Definition{}, 0
	}
	def, got := hit(nil, 0, 1, "")
	installSkillPacks(t, s, "[91001]\nr="+def.ID+",PhyDamageMul,0.3,0\n[91002]\nr="+def.ID+",PhyDamageMul,30,1\n"+
		"[91003]\nr="+def.ID+",PhyDamageAdd,10,0\n")
	after := func(raw, mul float64) float64 { return math.Floor(raw * mul * (1 - curveReduction(5000))) }
	const raw = 35
	normal := after(raw, 1)
	if got != normal {
		t.Fatalf("基线伤害 = %g, want %g", got, normal)
	}
	for _, tc := range []struct {
		name   string
		skills []string
		binglu int
		hurt   int
		want   float64
	}{
		{"威力直加行", []string{"91001"}, 0, 1, after(raw, 1.3)},
		{"威力百分比行", []string{"91002"}, 0, 1, after(raw, 1.3)},
		{"两行同一加法组", []string{"91001", "91002"}, 0, 1, after(raw, 1.6)},
		{"每击行", []string{"91003"}, 0, 1, after(raw+10, 1)},
		{"威力 × 每击", []string{"91001", "91003"}, 0, 1, math.Floor((raw*1.3 + 10) * (1 - curveReduction(5000)))},
		{"兵录 1 级 +5", nil, 1, 1, normal + 5},
		{"威力行 ＋ 兵录", []string{"91001"}, 1, 1, after(raw, 1.3) + 5},
		{"兵录按段数分摊", nil, 1, 2, math.Floor(float64(after(17.5, 1)) + 2.5)},
	} {
		if _, got := hit(tc.skills, tc.binglu, tc.hurt, ""); got != tc.want {
			t.Errorf("%s：伤害 = %g, want %g", tc.name, got, tc.want)
		}
	}
	if catalog == nil || catalog.WuXingOf("ng_gb_001") != 7 || catalog.WuXingOf("ng_em_001") != 6 || catalog.WuXingOf("ng_wd_001") != 5 {
		t.Skipf("测试根的 wuxuebaseinfo 没有内功锚点节，匹配乘区端到端跳过")
	}
	camp := campOfWuXing(catalog.WuXingOf(def.ID))
	if camp == 0 {
		t.Skipf("普攻 %s 不在 wuxuebaseinfo，匹配乘区端到端跳过", def.ID)
	}
	// 期望值按攻略 §五 直接写：太极招式配任何内功都 +16%；否则同阵 +20%、异阵 0、
	// 太极内功 +16%。
	mulOf := func(neiGongCamp int32) float64 {
		switch {
		case camp == neigongdata.WuXingTaiji || neiGongCamp == neigongdata.WuXingTaiji:
			return 1.16
		case neiGongCamp == camp:
			return 1.2
		}
		return 1
	}
	for _, tc := range []struct {
		name, neiGong string
		camp          int32
	}{
		{"阳刚内功 ng_gb_001", "ng_gb_001", neigongdata.WuXingYangGang},
		{"阴柔内功 ng_em_001", "ng_em_001", neigongdata.WuXingYinRou},
		{"太极内功 ng_wd_001", "ng_wd_001", neigongdata.WuXingTaiji},
	} {
		if _, got := hit(nil, 0, 1, tc.neiGong); got != after(raw, mulOf(tc.camp)) {
			t.Errorf("%s × 普攻（阵营 %d）：伤害 = %g, want %g", tc.name, camp, got, after(raw, mulOf(tc.camp)))
		}
	}
}

// TestTreasureSkillAddFeedsSettlement 端到端：已穿宝物的招式行「每击伤害＋N」按 skillstore
// 的「招式, 伤害分支」加到普攻的 PhyDamageAdd（2026-12-01 订正：此前接的是「威力提升 1 成」
// 包）。N=10 → ⌊45×0.658⌋＝29；两件宝物同一招 → 相加 20 → ⌊55×0.658⌋＝36；威力行 ＋ 宝物
// → ⌊(35×1.3＋10)×0.658⌋＝36；别的伤害分支（StiDamageAdd）不算外功。
func TestTreasureSkillAddFeedsSettlement(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"PhysicsShieldBase": "5000", "MaxLife": "100000"})
	s, pl := f.s, f.pl
	// 宝物规则表只给 skillstore：节 0 / 1 指向普攻的外功分支，节 2 指向普攻的刚伤分支。
	root := t.TempDir()
	dir := filepath.Join(root, "share", "rule", "randomequiprule")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	def, _, _ := f.hookCast(t, `skill\none`)
	body := "[0]\nSubSkill=" + def.ID + ",PhyDamageAdd\nTaoLu=CS_x\n[1]\nSubSkill=" + def.ID + ",PhyDamageAdd\nTaoLu=CS_x\n" +
		"[2]\nSubSkill=" + def.ID + ",StiDamageAdd\nTaoLu=CS_x\n"
	if err := os.WriteFile(filepath.Join(dir, "skillstore.ini"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	treasureMu.Lock()
	prevTried, prevCached := treasureTried, treasureCached
	treasureTried, treasureCached = s.equipCatalogOf().Source, treasure.Load(root, nil, nil)
	treasureMu.Unlock()
	t.Cleanup(func() {
		treasureMu.Lock()
		treasureTried, treasureCached = prevTried, prevCached
		treasureMu.Unlock()
	})
	pl.roleState.Str = 300
	prevRoll := combatRoll
	combatRoll = func() float64 { return 0.99 }
	t.Cleanup(func() { combatRoll = prevRoll })
	hit := func(skills []string, rows ...rolestate.TreasureSkill) float64 {
		t.Helper()
		pl.roleState.Equips = []rolestate.EquipItem{{Slot: 22, ConfigID: "x", EquipType: "Weapon", ItemType: 101,
			ItemTraits: rolestate.ItemTraits{Skills: skills}}}
		for _, row := range rows {
			pl.roleState.Equips = append(pl.roleState.Equips, rolestate.EquipItem{Slot: 25, ConfigID: "treasure_x", EquipType: "Treasure",
				ItemTraits: rolestate.ItemTraits{Treasure: &rolestate.TreasureState{RandomSkills: []rolestate.TreasureSkill{row}}}})
		}
		def, cast, seq := f.hookCast(t, `skill\none`)
		pl.panel = nil
		s.resolveSkillHit(pl, def, cast, hitPlan{times: []time.Duration{0}, hurt: 1}, 1, seq)
		for _, item := range combatText(s, pl, f.monster, f.take()) {
			if m := hitDamageRe.FindStringSubmatch(item); m != nil {
				dmg, _ := strconv.ParseFloat(m[1], 64)
				return dmg
			}
		}
		t.Fatalf("没有伤害帧")
		return 0
	}
	after := func(pre float64) float64 { return math.Floor(pre * (1 - curveReduction(5000))) }
	for _, tc := range []struct {
		name   string
		skills []string
		rows   []rolestate.TreasureSkill
		want   float64
	}{
		{"无宝物", nil, nil, after(35)},
		{"宝物每击 +10", nil, []rolestate.TreasureSkill{{ID: 0, Value: 10}}, after(45)},
		{"两件宝物同一招相加", nil, []rolestate.TreasureSkill{{ID: 0, Value: 10}, {ID: 1, Value: 10}}, after(55)},
		{"刚伤分支不算外功", nil, []rolestate.TreasureSkill{{ID: 2, Value: 10}}, after(35)},
		{"威力行 ＋ 宝物", []string{"91001"}, []rolestate.TreasureSkill{{ID: 0, Value: 10}}, after(35*1.3 + 10)},
	} {
		installSkillPacks(t, s, "[91001]\nr="+def.ID+",PhyDamageMul,0.3,0\n")
		if got := hit(tc.skills, tc.rows...); got != tc.want {
			t.Errorf("%s：伤害 = %g, want %g", tc.name, got, tc.want)
		}
	}
}

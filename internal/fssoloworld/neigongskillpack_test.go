package fssoloworld

// neigongskillpack_test.go 内功档 @SkillModifyPackRec 进面板（用户 2026-12-02 裁决「接进」，真实
// 数据根）：客户端树内功档带 @SkillModifyPackRec 的 24,016 行只指向 2893 / 2894 / 2895——不在
// skillpack.ini、落在 proppack 的「刚伤害 +965 / +970 / +975」（刚伤阶梯包 2701–2895 的末三档）。
// 面板同名的 <系>DamageAdd 不进每击伤害：官服抓包里它是技能行自己的参数（View40 行单属性
// 帧），玩家对象上没有样本——同日审查时把「面板位并进每击」撤回，这里钉住「进面板、不进结算」。

import (
	"math"
	"strconv"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/script"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

// runningBookWithSkillPack 真实目录里第一本「某一层档行带 @SkillModifyPackRec、且该包号不在
// skillpack.ini」的运行书档，连同该包里 StiDamageAdd 直加行的值。
func runningBookWithSkillPack(t *testing.T, s *Server) (rolestate.NeiGongBook, float64) {
	t.Helper()
	catalog := s.neiGongCatalogOf()
	if catalog == nil {
		t.Skip("数据根没有内功目录")
	}
	skillPacks, packs := s.skillPacksOf(), modifypack.Default()
	for _, q := range []string{"ng_jh_001", "ng_sl_001", "ng_em_001", "ng_wd_001", "ng_gb_001"} {
		meta, ok := catalog.BookMetaOf(q)
		if !ok {
			continue
		}
		for level := int32(1); level <= catalog.MaxLevelOf(meta.StaticData); level++ {
			ids := catalog.RunningSkillPacks(meta.StaticData, level)
			if len(ids) == 0 {
				continue
			}
			if _, isSkillPack := skillPacks.Pack(modifypack.Skill, ids[0]); isSkillPack {
				t.Skipf("%s L%d 的 @SkillModifyPackRec=%s 是技能参数包（skillpack.ini 有此节），不进容器", q, level, ids[0])
			}
			pack, found := packs.Prop(ids[0])
			if !found {
				t.Skipf("属性包集里没有 proppack[%s]", ids[0])
			}
			for _, row := range pack.Rows {
				if row.Prop == "StiDamageAdd" && row.Mode == modifypack.ModeAdd {
					return runningBookOfLevel(t, s, q, level), row.Value
				}
			}
			t.Skipf("proppack[%s] 没有 StiDamageAdd 直加行", ids[0])
		}
	}
	t.Skip("数据根的内功档没有带 @SkillModifyPackRec 的层")
	return rolestate.NeiGongBook{}, 0
}

// 运行书的档行 @SkillModifyPackRec 并进档行包：面板读得到刚伤害；没有运行书为 0。
func TestNeiGongSkillPackEntersPanel(t *testing.T) {
	s, pl := newCustomTestServer(t)
	resetNeiGongCatalog()
	t.Cleanup(resetNeiGongCatalog)
	book, want := runningBookWithSkillPack(t, s)

	run := func(book rolestate.NeiGongBook) {
		pl.roleState.NeiGong = []rolestate.NeiGongBook{book}
		pl.roleState.CurNeiGong = book.ConfigID
		pl.panel = nil
	}
	run(book)
	if got := s.playerPanel(pl)["StiDamageAdd"]; got != want {
		t.Errorf("运行 %s L%d：面板 StiDamageAdd = %g, want %g（刚伤害）", book.ConfigID, book.Level, got, want)
	}
	run(rolestate.NeiGongBook{})
	if got := s.playerPanel(pl)["StiDamageAdd"]; got != 0 {
		t.Errorf("没有运行书：面板 StiDamageAdd = %g, want 0", got)
	}
}

// 面板的 <系>DamageAdd 不进每击伤害：每击伤害只从招式行（skillpack）与宝物行取，按伤害系
// 只认同名参数。
func TestPanelDamageAddStaysOutOfPerHit(t *testing.T) {
	f := newCombatFixture(t, 1, nil)
	s, pl := f.s, f.pl
	installSkillPacks(t, s, "[91003]\nr=CS_sl_djgq02,PhyDamageAdd,10,0\n")
	pl.roleState.Equips = []rolestate.EquipItem{{Slot: 22, ConfigID: "x", EquipType: "Weapon", ItemType: 101,
		ItemTraits: rolestate.ItemTraits{Skills: []string{"91003"}}}}
	for _, tc := range []struct {
		name     string
		attacker map[string]float64
		school   int32
		want     float64
	}{
		{"面板外功位不计、招式行照加", map[string]float64{"PhyDamageAdd": 970}, 0, 10},
		{"面板刚伤位不计", map[string]float64{"StiDamageAdd": 970}, 1, 0},
		{"面板外功位不算刚伤", map[string]float64{"PhyDamageAdd": 12}, 1, 0},
	} {
		var ctx script.HitContext
		ctx.Attacker = tc.attacker
		applyDamageSchool(&ctx, ctx.Attacker, nil, int(tc.school))
		s.applySkillBonus(&ctx, pl, skilldata.Definition{ID: "CS_sl_djgq02"}, int(tc.school))
		if ctx.FlatDamage != tc.want {
			t.Errorf("%s：每击伤害 = %g, want %g", tc.name, ctx.FlatDamage, tc.want)
		}
	}
}

// TestPanelSchoolDamageAddStaysOutOfSettlement 端到端：技能脚本 get_damage 给 100 点刚伤、技能的
// 伤害系标成刚，怪没有内防（防御减免 0）。运行带刚伤害包的内功后面板 StiDamageAdd＝刚伤害，但
// 结算只多出匹配乘区（普攻是太极招式，配内功 +16%）：100 → ⌊100×1.16⌋。
func TestPanelSchoolDamageAddStaysOutOfSettlement(t *testing.T) {
	// 脚本根要在建服（Lua 宿主）之前指过去。
	luaFixture(t, map[string]string{"define.lua": "", "skill/test_gang.lua": `function get_damage(self, skill, target)
	return 0, 100, 0, 0, 0
end
`})
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "1000000"})
	s, pl := f.s, f.pl
	resetNeiGongCatalog()
	t.Cleanup(resetNeiGongCatalog)
	book, gang := runningBookWithSkillPack(t, s)
	if gang <= 0 {
		t.Fatalf("锚点包的刚伤害应为正，got %g（否则「不进结算」的断言是空的）", gang)
	}
	catalog := s.neiGongCatalogOf()
	hit := func(withBook bool) float64 {
		t.Helper()
		if withBook {
			pl.roleState.NeiGong = []rolestate.NeiGongBook{book}
			pl.roleState.CurNeiGong = book.ConfigID
		} else {
			pl.roleState.NeiGong, pl.roleState.CurNeiGong = nil, ""
		}
		def, cast, seq := f.hookCast(t, `skill\test_gang.lua`)
		def.DamageType = 1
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
	if got := hit(false); got != 100 {
		t.Fatalf("没有运行书：刚伤 = %g, want 100", got)
	}
	match := 1 + matchBonus(catalog.WuXingOf(book.ConfigID), catalog.WuXingOf(basicAttack))
	// 取整带浮点噪声保护（Lua settle 同款：100 × 1.16＝115.99999999999993 → 116）。
	want := math.Floor(100*match + 1e-9)
	got := hit(true)
	t.Logf("运行 %s L%d：面板刚伤害 %g，匹配乘区 ×%g，刚伤 %g（没有运行书时 100）", book.ConfigID, book.Level, gang, match, got)
	if panel := s.playerPanel(pl)["StiDamageAdd"]; panel != gang {
		t.Errorf("运行 %s L%d：面板 StiDamageAdd = %g, want %g", book.ConfigID, book.Level, panel, gang)
	}
	if got != want {
		t.Errorf("运行 %s L%d：刚伤 = %g, want %g（面板刚伤害 %g 不进结算，只乘匹配乘区）", book.ConfigID, book.Level, got, want, gang)
	}
}

// TestPanelPhyDamageAddStaysOutOfSettlement 端到端（外功系走真实包）：已穿装备的属性包 7233
// （PhyDamageAdd −20「外功攻击降低20」）→ 面板 PhyDamageAdd = −20，普攻伤害不变（35 → 23）。
func TestPanelPhyDamageAddStaysOutOfSettlement(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"PhysicsShieldBase": "5000", "MaxLife": "1000000"})
	s, pl := f.s, f.pl
	resetNeiGongCatalog()
	t.Cleanup(resetNeiGongCatalog)
	s.neiGongCatalogOf()
	pack, ok := modifypack.Default().Prop("7233")
	if !ok {
		t.Skip("属性包集里没有 proppack[7233]（外功攻击降低20）")
	}
	flatRow := false
	for _, row := range pack.Rows {
		flatRow = flatRow || (row.Prop == "PhyDamageAdd" && row.Mode == modifypack.ModeAdd && row.Value == -20)
	}
	if !flatRow {
		t.Skip("proppack[7233] 没有 PhyDamageAdd −20 直加行")
	}
	pl.roleState.Str = 300
	pl.roleState.Equips = []rolestate.EquipItem{{Slot: 22, ConfigID: "x", EquipType: "Weapon", ItemType: 101,
		ItemTraits: rolestate.ItemTraits{Props: []string{"7233"}}}}
	def, cast, seq := f.hookCast(t, `skill\none`)
	pl.panel = nil
	s.resolveSkillHit(pl, def, cast, hitPlan{times: []time.Duration{0}, hurt: 1}, 1, seq)
	var got float64
	for _, item := range combatText(s, pl, f.monster, f.take()) {
		if m := hitDamageRe.FindStringSubmatch(item); m != nil {
			got, _ = strconv.ParseFloat(m[1], 64)
		}
	}
	if want := math.Floor(35 * (1 - curveReduction(5000))); got != want {
		t.Errorf("外功攻击降低 20：伤害 = %g, want %g（面板位不进结算）", got, want)
	}
	if panel := s.playerPanel(pl)["PhyDamageAdd"]; panel != -20 {
		t.Errorf("面板 PhyDamageAdd = %g, want -20", panel)
	}
}

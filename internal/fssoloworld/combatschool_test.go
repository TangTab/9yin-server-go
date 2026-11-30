package fssoloworld

// combatschool_test.go 结算管线的输入按伤害系从面板预选（设计书 §3.6.1 / §3.6.2，M5）：
// 两位之和、分系防御与回落、破防 ×10、百分比换小数；端到端——穿带破防 / 爆伤词条
// 的装备打高防怪物，伤害按对数曲线与暴伤倍率变。属性包取自真实 share 树。

import (
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/script"
)

func TestApplyDamageSchool(t *testing.T) {
	attacker := map[string]float64{"PhyHit": 100, "PhyHitAdd": 20, "MagicHit": 90, "MagicHitAdd": 5,
		"PhyVa": 50, "PhyVaAdd": 10, "MagicVa": 40, "MagicVaAdd": 2,
		"AIPhyDefAdd": 300, "AIStiDefAdd": 12, "PhyVaDamageAdd": 49, "MagicVaDamageAdd": 20,
		"PhyHitProbAdd": 5, "MagicHitProbAdd": 3, "PhyVaProbAdd": 1, "MagicVaProbAdd": 2}
	target := map[string]float64{"PhyDef": 5000, "PhyDefAdd": 100, "MagicDef": 200, "MagicDefAdd": 10,
		"StiDef": 300, "StiDefAdd": 20, "JujDef": 310, "NegDef": 320, "MasDef": 330,
		"Dodge": 100, "DodgeAdd": 30, "DodgeProbAdd": 10, "VaDef": 5, "VaDefAdd": 1, "VaDefProbAdd": 2, "VaDamageDefAdd": 9}
	for _, tc := range []struct {
		damageType                           int
		accuracy, critValue                  float64
		defense, pierce                      float64
		hitBonus, critBonus, critDamageBonus float64
	}{
		{0, 120, 60, 5100, 3000, 0.05, 0.01, 0.49},  // 外功：外防两位之和；300 破防＝3000 外防
		{1, 95, 42, 320, 120, 0.03, 0.02, 0.20},     // 刚：刚防两位之和、12 破防
		{2, 95, 42, 310, 0, 0.03, 0.02, 0.20},       // 柔
		{3, 95, 42, 320, 0, 0.03, 0.02, 0.20},       // 阴
		{4, 95, 42, 330, 0, 0.03, 0.02, 0.20},       // 阳
		{99, 120, 60, 5100, 3000, 0.05, 0.01, 0.49}, // 越界按外功
	} {
		var ctx script.HitContext
		applyDamageSchool(&ctx, attacker, target, tc.damageType)
		if ctx.Accuracy != tc.accuracy || ctx.CritValue != tc.critValue || ctx.Defense != tc.defense || ctx.Pierce != tc.pierce ||
			ctx.HitBonus != tc.hitBonus || ctx.CritBonus != tc.critBonus || ctx.CritDamageBonus != tc.critDamageBonus {
			t.Errorf("伤害系 %d：命中 %g 暴击值 %g 防御 %g 破防 %g 命中加成 %g 暴击加成 %g 爆伤 %g", tc.damageType,
				ctx.Accuracy, ctx.CritValue, ctx.Defense, ctx.Pierce, ctx.HitBonus, ctx.CritBonus, ctx.CritDamageBonus)
		}
		if ctx.Evasion != 130 || ctx.Resilience != 6 || ctx.DodgeBonus != 0.10 || ctx.CritReduction != 0.02 || ctx.CritDamageReduction != 0.09 {
			t.Errorf("伤害系 %d：守方侧 闪避 %g 坚韧 %g 闪避加成 %g 暴击减免 %g 暴免 %g", tc.damageType,
				ctx.Evasion, ctx.Resilience, ctx.DodgeBonus, ctx.CritReduction, ctx.CritDamageReduction)
		}
	}
	// 内功系的分系防御在面板上没有（NPC 战斗行只有通用内防）→ 回落通用内防的两位之和。
	bare := map[string]float64{"MagicDef": 200, "MagicDefAdd": 10, "Dodge": 3}
	var ctx script.HitContext
	applyDamageSchool(&ctx, attacker, bare, 1)
	if ctx.Defense != 210 {
		t.Errorf("分系防御缺席应回落通用内防: %g, want 210", ctx.Defense)
	}
}

// assertPanelCoversWire 战斗侧面板 ⊇ wire 回读：回读里的每个键值相同；多出来的键都是
// 属性容器快照里的位（官服没推过、只进快照的爆伤 / 概率加成，以及没被来源改动所以
// 登录帧里没补推的倍率槽基值）。
func assertPanelCoversWire(t *testing.T, label string, panel, wire map[string]float64, ctx entergen.Context) {
	t.Helper()
	for name, want := range wire {
		if got, ok := panel[name]; !ok || got != want {
			t.Errorf("%s：wire 回读的 %s=%g 在战斗侧面板里是 %g,%t", label, name, want, got, ok)
		}
	}
	inSnapshot := map[string]bool{}
	for _, name := range entergen.PanelOf(ctx.State, entergen.RunningBook(ctx.State)).Snapshot().Names() {
		inSnapshot[name] = true
	}
	for name := range panel {
		if _, ok := wire[name]; !ok && !inSnapshot[name] {
			t.Errorf("%s：多出 %s（既不在两帧里也不在快照里）", label, name)
		}
	}
}

var hitDamageRe = regexp.MustCompile(`m24\(npc,i:17,i:(\d+),`)

// curveReduction 对数曲线的减伤比例（与 Lua 同式）。
func curveReduction(defense float64) float64 {
	if defense <= 0 {
		return 0
	}
	return math.Max(0, math.Min(0.75, (20*math.Log(defense/100)-44)/100))
}

// settlementPacks 自造的属性包集（真实包里常夹着别的属性行，会改原值）：
//
//	[90001] 破防 +300（→ 扣 3000 外防）
//	[90002] 外功爆伤 +49%
func settlementPacks(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "share", "modifypack")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := "[90001]\nr=,AIPhyDefAdd,300,0\n[90002]\nr=,PhyVaDamageAdd,49,0\n"
	if err := os.WriteFile(filepath.Join(dir, "proppack.ini"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	packs, err := modifypack.Load(root, modifypack.Prop)
	if err != nil {
		t.Fatal(err)
	}
	prev := modifypack.Default()
	t.Cleanup(func() { modifypack.SetDefault(prev) })
	modifypack.SetDefault(packs)
}

// TestGearFeedsSettlement 端到端：面板里的破防 / 爆伤经 hitContext 进结算。玩家臂力
// 300 → 普攻原值 5＋0.1×300＝35（单击），打 5000 外防的怪：不暴击 23（34.2% 减伤）、
// 暴击 46；带 300 破防（扣 3000 外防 → 2000 档，15.9%）→ 29 / 58；带 49% 爆伤时暴击
// ⌊23×2.49⌋＝57（攻略 §6.3 口径：倍率乘的是本次普通伤害）。
func TestGearFeedsSettlement(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"PhysicsShieldBase": "5000", "MaxLife": "100000"})
	s, pl := f.s, f.pl
	resetNeiGongCatalog()
	t.Cleanup(resetNeiGongCatalog)
	s.neiGongCatalogOf() // 登记面板取面（装备来源）
	settlementPacks(t)
	pl.roleState.Str = 300
	const piercePack, pierceValue, critPack, critValue = "90001", 300.0, "90002", 49.0
	critical, roll := false, 0
	prevRoll := combatRoll
	combatRoll = func() float64 { // 第 1 个掷值＝未命中（必中），第 2 个＝暴击
		roll++
		if roll == 2 && critical {
			return 0.0
		}
		return 0.99
	}
	t.Cleanup(func() { combatRoll = prevRoll })
	hit := func(criticalHit bool, props ...string) float64 {
		t.Helper()
		pl.roleState.Equips = []rolestate.EquipItem{{Slot: 22, ConfigID: "x", EquipType: "Weapon", ItemType: 101,
			ItemTraits: rolestate.ItemTraits{Props: props}}}
		def, cast, seq := f.hookCast(t, `skill\none`)
		critical, roll = criticalHit, 0
		pl.panel = nil // 真实的穿脱走 pushEquipPanel → panelDeltaFrames，那里作废战斗侧面板视图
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
	const raw = 35
	normal := math.Floor(raw * (1 - curveReduction(5000)))
	pierced := math.Floor(raw * (1 - curveReduction(5000-pierceValue*armorPiercePerPoint)))
	if pierced <= normal {
		t.Skipf("破防包 %s 只有 %g 点（扣 %g 外防），在 5000 外防上拉不开伤害", piercePack, pierceValue, pierceValue*armorPiercePerPoint)
	}
	for _, tc := range []struct {
		name       string
		critical   bool
		props      []string
		multiplier float64
		want       float64
	}{
		{"不暴击", false, nil, 1, normal},
		{"暴击 ×2", true, nil, 2, normal * 2},
		{"破防词条：不暴击", false, []string{piercePack}, 1, pierced},
		{"破防词条：暴击", true, []string{piercePack}, 2, pierced * 2},
		{"爆伤词条：暴击倍率 2＋爆伤%", true, []string{critPack}, 2 + critValue/100,
			math.Floor(normal * (2 + critValue/100))},
	} {
		if got := hit(tc.critical, tc.props...); got != tc.want {
			t.Errorf("%s：伤害 = %g, want %g（倍率 %g）", tc.name, got, tc.want, tc.multiplier)
		}
	}
	// 词条真的到了面板与上下文：穿破防词条后攻方上下文的破防＝词条值×10。
	pl.roleState.Equips = []rolestate.EquipItem{{Slot: 22, ConfigID: "x", EquipType: "Weapon", ItemType: 101,
		ItemTraits: rolestate.ItemTraits{Props: []string{piercePack}}}}
	pl.panel = nil
	props := playerCombatProps(pl, s)
	if props["AIPhyDefAdd"] != pierceValue {
		t.Fatalf("面板 AIPhyDefAdd = %g, want %g", props["AIPhyDefAdd"], pierceValue)
	}
	if ctx := s.hitContext(props, npcCombatProps(f.monster.spawn), 1, 1, 0, false); ctx.Pierce != pierceValue*armorPiercePerPoint {
		t.Errorf("上下文破防 = %g, want %g", ctx.Pierce, pierceValue*armorPiercePerPoint)
	}
}

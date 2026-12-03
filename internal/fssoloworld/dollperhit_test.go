package fssoloworld

// dollperhit_test.go 娃娃位（用户 2026-12-02 裁决接进，Q-E10）：攻方 <系>FinalDamageAdd 减
// 守方 <系>FinalDamageReduce、不为负，整招总量按段数分摊，防御后平加、不吃暴伤。单位是点
//（真实包 99445「九阳翡翠娃娃普通2属性加成」五系 Add / Reduce 各 1680；客户端伤害提示式
// 把 FinalDamageAdd 与兵录放在同一括号再 ÷ 段数）。

import (
	"math"
	"strconv"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/attrspace"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

// 娃娃位的伤害系跟伤害计算行走：一条或多条一致取行系（与每击伤害、倍率、防御同源）；
// 没有行（技能脚本路径）或多条行混杂取技能自己的。
func TestHitDamageSchool(t *testing.T) {
	def := skilldata.Definition{DamageType: 1}
	entries := func(types ...int) (out []skilldata.DamageEntry) {
		for _, damageType := range types {
			out = append(out, skilldata.DamageEntry{DamageType: damageType})
		}
		return out
	}
	for _, tc := range []struct {
		name    string
		entries []skilldata.DamageEntry
		want    int
	}{
		{"没有行：技能自己的", nil, 1},
		{"一行：行系", entries(0), 0},
		{"多行一致：行系", entries(3, 3), 3},
		{"多行混杂：技能自己的", entries(3, 4), 1},
	} {
		if got := hitDamageSchool(def, tc.entries); got != tc.want {
			t.Errorf("%s：伤害系 = %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestDollPerHit(t *testing.T) {
	attacker := map[string]float64{"PhyFinalDamageAdd": 1680, "StiFinalDamageAdd": 970}
	target := map[string]float64{"PhyFinalDamageReduce": 1000}
	for _, tc := range []struct {
		name                string
		school, hurt        int
		wantAdd, wantReduce float64
	}{
		{"外功位", 0, 1, 1680, 1000},
		{"刚伤位（守方没有刚伤抵消）", 1, 1, 970, 0},
		{"柔伤位没有", 2, 1, 0, 0},
		{"越界伤害系按外功", 9, 1, 1680, 1000},
		{"整招总量按段数分摊", 0, 5, 336, 200},
	} {
		add, reduce := dollPerHit(attacker, target, tc.hurt, tc.school)
		if add != tc.wantAdd || reduce != tc.wantReduce {
			t.Errorf("%s：娃娃位 = %g / %g, want %g / %g", tc.name, add, reduce, tc.wantAdd, tc.wantReduce)
		}
	}
	if add, reduce := dollPerHit(attacker, target, 3, -1); add != 560 || reduce != 1000.0/3 {
		t.Errorf("负伤害系按外功、段数 3：娃娃位 = %g / %g, want 560 / %g", add, reduce, 1000.0/3)
	}
	if add, reduce := dollPerHit(nil, nil, 1, 0); add != 0 || reduce != 0 {
		t.Errorf("没有这些位：娃娃位 = %g / %g, want 0 / 0", add, reduce)
	}
}

// TestDollAddFeedsSettlement 端到端：已穿装备的属性包 99445（五系 FinalDamageAdd / Reduce
// 各 1680）→ 攻方娃娃位每击防御后平加。普攻原值 35 打 5000 外防的怪 23：单段 23＋1680、
// 两段 ⌊17.5×0.658⌋＋840；守方外功抵消 1000 → 23＋680；抵消超过加成不为负 → 23；守方
// 刚伤抵消不算外功 → 23＋1680。
func TestDollAddFeedsSettlement(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"PhysicsShieldBase": "5000", "MaxLife": "1000000"})
	s, pl := f.s, f.pl
	resetNeiGongCatalog()
	t.Cleanup(resetNeiGongCatalog)
	s.neiGongCatalogOf()
	pack, ok := modifypack.Default().Prop("99445")
	if !ok {
		t.Skip("属性包集里没有 proppack[99445]（九阳翡翠娃娃）")
	}
	dollRow := false
	for _, row := range pack.Rows {
		dollRow = dollRow || (row.Prop == "PhyFinalDamageAdd" && row.Mode == modifypack.ModeAdd && row.Value == 1680)
	}
	if !dollRow {
		t.Skip("proppack[99445] 没有 PhyFinalDamageAdd 1680 直加行")
	}
	pl.roleState.Str = 300
	pl.roleState.Equips = []rolestate.EquipItem{{Slot: 22, ConfigID: "x", EquipType: "Weapon", ItemType: 101,
		ItemTraits: rolestate.ItemTraits{Props: []string{"99445"}}}}
	hit := func(hurt int, reduce map[string]float64) float64 {
		t.Helper()
			f.monster.space.Set(attrspace.NewFuncSource(
				attrspace.SourceID{Kind: attrspace.KindMisc, Key: "test_doll_reduce"},
				func(out *attrspace.Mutations) {
					for name, value := range reduce {
						out.AddNamed(name, value)
					}
				},
			))
		def, cast, seq := f.hookCast(t, `skill\none`)
		pl.panel = nil
		s.resolveSkillHit(pl, def, cast, hitPlan{times: []time.Duration{0}, hurt: hurt}, 1, seq)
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
	oneHit, twoHits := after(35), after(17.5)
	for _, tc := range []struct {
		name   string
		hurt   int
		reduce map[string]float64
		want   float64
	}{
		{"单段：＋1680", 1, nil, oneHit + 1680},
		{"两段：整招总量分摊 840", 2, nil, twoHits + 840},
		{"守方抵消 1000：＋680", 1, map[string]float64{"PhyFinalDamageReduce": 1000}, oneHit + 680},
		{"守方抵消超过加成：不为负", 1, map[string]float64{"PhyFinalDamageReduce": 5000}, oneHit},
		{"守方刚伤抵消不算外功", 1, map[string]float64{"StiFinalDamageReduce": 5000}, oneHit + 1680},
	} {
		if got := hit(tc.hurt, tc.reduce); got != tc.want {
			t.Errorf("%s：伤害 = %g, want %g", tc.name, got, tc.want)
		}
	}
}

package fssoloworld

import (
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/attrspace"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
)

func TestNPCSpaceBasicCombatRow(t *testing.T) {
	spawn := npcfeed.Spawn{
		Combat: &npcfeed.CombatRow{
			Attrs: map[string]string{
				"MaxLife":               "2000",
				"MeleeWeaponDamageBase": "50",
				"MeleeWeaponDamageRand": "15",
				"PhysicsShieldBase":     "1200",
				"SolarMagicDefence":     "800",
				"Level":                 "10",
			},
		},
	}
	space := newNPCSpace(spawn, nil)
	props := npcSnapshotProps(space.Snapshot(), spawn)

	if got := props["MaxHP"]; got != 2000 {
		t.Fatalf("MaxHP = %v, want 2000", got)
	}
	if got := props["MinMeleeDamage"]; got != 50 {
		t.Fatalf("MinMeleeDamage = %v, want 50", got)
	}
	if got := props["MaxMeleeDamage"]; got != 65 {
		t.Fatalf("MaxMeleeDamage = %v, want 65", got)
	}
	if got := props["PhyDef"]; got != 1200 {
		t.Fatalf("PhyDef = %v, want 1200", got)
	}
	if got := props["MagicDef"]; got != 800 {
		t.Fatalf("MagicDef = %v, want 800", got)
	}
	for _, name := range []string{"PhyHit", "Dodge", "PhyVa"} {
		if got := props[name]; got != 3 {
			t.Fatalf("%s = %v, want floor 3", name, got)
		}
	}
}

func TestNPCSpacePropModifyPack(t *testing.T) {
	root := npcfeed.ResolveRoot()
	packs, err := modifypack.Load(root, modifypack.Prop, modifypack.NpcInit)
	if err != nil {
		t.Fatalf("load modifypack: %v", err)
	}
	if _, ok := packs.Pack(modifypack.NpcInit, "1"); !ok {
		t.Skip("proppack_fornpcinit[1] 不在当前数据根中")
	}
	prev := modifypack.Default()
	modifypack.SetDefault(packs)
	defer modifypack.SetDefault(prev)

	spawn := npcfeed.Spawn{
		Template: map[string]string{
			"PropModifyPack": "1",
		},
		Combat: &npcfeed.CombatRow{
			Attrs: map[string]string{
				"MaxLife":           "10000",
				"PhysicsShieldBase": "1000",
			},
		},
	}
	f := &npcFighter{
		spawn: spawn,
		space: newNPCSpace(spawn, nil),
	}
	f.hp = f.maxHPLocked()

	props := f.combatProps()
	// proppack_fornpcinit[1]: MaxHPAdd=50000, PhyDefAdd=2000, AIPhyDefAdd=3000, PhyHitAdd=200
	if got := props["MaxHPAdd"]; got != 50000 {
		t.Fatalf("MaxHPAdd = %v, want 50000", got)
	}
	if got := f.maxHPLocked(); got != 60000 {
		t.Fatalf("maxHP = %d, want 60000", got)
	}
	if got := props["MaxHP"]; got != 60000 {
		t.Fatalf("props[MaxHP] = %v, want 60000", got)
	}
	if got := props["PhyDefAdd"]; got != 2000 {
		t.Fatalf("PhyDefAdd = %v, want 2000", got)
	}
	if got := props["AIPhyDefAdd"]; got != 3000 {
		t.Fatalf("AIPhyDefAdd = %v, want 3000", got)
	}
	if got := props["PhyHitAdd"]; got != 200 {
		t.Fatalf("PhyHitAdd = %v, want 200", got)
	}
}

func TestNPCSpaceBuffLifecycle(t *testing.T) {
	spawn := npcfeed.Spawn{
		Combat: &npcfeed.CombatRow{
			Attrs: map[string]string{
				"MaxLife":           "1000",
				"PhysicsShieldBase": "500",
			},
		},
	}
	f := &npcFighter{
		spawn: spawn,
		space: newNPCSpace(spawn, nil),
	}
	f.hp = f.maxHPLocked()

	// 挂一个加血加防的 buff 来源
	f.space.Set(attrspace.NewFuncSource(
		attrspace.SourceID{Kind: attrspace.KindBuff, Key: "buf_test_npc"},
		func(out *attrspace.Mutations) {
			out.AddNamed("MaxHPAdd", 500)
			out.AddNamed("PhyDefAdd", 300)
		},
	))
	if got := f.maxHPLocked(); got != 1500 {
		t.Fatalf("buff attach maxHP = %d, want 1500", got)
	}
	if got := f.combatProps()["PhyDefAdd"]; got != 300 {
		t.Fatalf("buff attach PhyDefAdd = %v, want 300", got)
	}

	// 满血后摘除 buff，hp 应被钳制回 1000
	f.hp = 1500
	f.clearBuffSourcesLocked()
	if maxHP := f.maxHPLocked(); f.hp > maxHP {
		f.hp = maxHP
	}
	if got := f.maxHPLocked(); got != 1000 {
		t.Fatalf("buff clear maxHP = %d, want 1000", got)
	}
	if f.hp != 1000 {
		t.Fatalf("hp after clamp = %d, want 1000", f.hp)
	}
	if got := f.combatProps()["PhyDefAdd"]; got != 0 {
		t.Fatalf("buff clear PhyDefAdd = %v, want 0", got)
	}
}

package entergen

// 装备驱动身体模型推导测试（2026-11-23 官服穿/脱真机口径：空槽=
// jianghu000 裸身族、{part}_{b|g}NNNN=jianghu 系号族、PhyDef 0 基线+
// 布衣每件 +6；女号 g_ 镜像）。

import (
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

func TestEquipSlotModelBare(t *testing.T) {
	state := &rolestate.RoleState{Sex: 1}
	for slot, want := range map[int]string{
		EquipSlotCloth: `obj\char\b_jianghu000\b_cloth000`,
		EquipSlotPants: `obj\char\b_jianghu000\b_pants000`,
		EquipSlotShoes: `obj\char\b_jianghu000\b_shoes000`,
	} {
		if got := EquipSlotModel(state, slot); got != want {
			t.Fatalf("slot %d bare = %q want %q", slot, got, want)
		}
	}
	if got := EquipSlotModel(&rolestate.RoleState{Sex: 2}, EquipSlotCloth); got != `obj\char\g_jianghu000\g_cloth000` {
		t.Fatalf("female bare cloth = %q", got)
	}
}

func TestEquipSlotModelClothed(t *testing.T) {
	state := &rolestate.RoleState{Sex: 1, Equips: []rolestate.EquipItem{
		{Slot: EquipSlotCloth, ConfigID: "cloth_b0001"},
		{Slot: EquipSlotPants, ConfigID: "pants_b0003"}, // #25 混搭=穿装列实证
		{Slot: EquipSlotShoes, ConfigID: "shoes_b0003"},
	}}
	if got := EquipSlotModel(state, EquipSlotCloth); got != `obj\char\b_jianghu001\b_cloth001` {
		t.Fatalf("cloth = %q", got)
	}
	if got := EquipSlotModel(state, EquipSlotPants); got != `obj\char\b_jianghu003\b_pants003` {
		t.Fatalf("pants = %q", got)
	}
	if got := EquipSlotModel(state, EquipSlotShoes); got != `obj\char\b_jianghu003\b_shoes003` {
		t.Fatalf("shoes = %q", got)
	}
	// 女号布衣 g0001 → g_001 族（官服 capture-3 实证）。
	female := &rolestate.RoleState{Sex: 2, Equips: []rolestate.EquipItem{
		{Slot: EquipSlotShoes, ConfigID: "shoes_g0001"},
	}}
	if got := EquipSlotModel(female, EquipSlotShoes); got != `obj\char\g_jianghu001\g_shoes001` {
		t.Fatalf("female shoes = %q", got)
	}
	// 异常档：槽上挂着非本部位件 → 回落裸身。
	odd := &rolestate.RoleState{Sex: 1, Equips: []rolestate.EquipItem{
		{Slot: EquipSlotCloth, ConfigID: "weapon_x99"},
	}}
	if got := EquipSlotModel(odd, EquipSlotCloth); got != `obj\char\b_jianghu000\b_cloth000` {
		t.Fatalf("odd cloth = %q", got)
	}
	// 帽槽=无帽回填发型语义（建角外观槽 [4] 优先）。
	hat := &rolestate.RoleState{Sex: 1, Appearance: []string{"", "", "", "", `obj\char\b_hair\b_hair3`}}
	if got := EquipSlotModel(hat, EquipSlotHat); got != `obj\char\b_hair\b_hair3` {
		t.Fatalf("hat fallback hair = %q", got)
	}
}

func TestEquipPhyDef(t *testing.T) {
	if got := EquipPhyDef(&rolestate.RoleState{}); got != 0 {
		t.Fatalf("bare PhyDef = %d", got)
	}
	state := &rolestate.RoleState{Equips: []rolestate.EquipItem{
		{Slot: EquipSlotCloth, ConfigID: "cloth_b0001"},
		{Slot: EquipSlotPants, ConfigID: "pants_b0001"},
		{Slot: EquipSlotShoes, ConfigID: "shoes_b0001"},
	}}
	if got := EquipPhyDef(state); got != 18 {
		t.Fatalf("三件布衣 PhyDef = %d want 18", got)
	}
}

// TestStarterEquipsSeeded 建号种子：0x0D 全 001 族 + PhyDef 18（官服
// 初始号穿着进场口径）+ 登录纸娃娃行（view1 行号=槽位）。
func TestStarterEquipsSeeded(t *testing.T) {
	state := rolestate.RoleState{Sex: 2}
	state.Equips = rolestate.StarterEquips(2, "test-uid", 1795442540)
	if len(state.Equips) != 3 {
		t.Fatalf("种子行数 = %d", len(state.Equips))
	}
	for slot, want := range map[int]string{
		EquipSlotCloth: `obj\char\g_jianghu001\g_cloth001`,
		EquipSlotPants: `obj\char\g_jianghu001\g_pants001`,
		EquipSlotShoes: `obj\char\g_jianghu001\g_shoes001`,
	} {
		if got := EquipSlotModel(&state, slot); got != want {
			t.Fatalf("slot %d = %q want %q", slot, got, want)
		}
	}
	if got := EquipPhyDef(&state); got != 18 {
		t.Fatalf("种子 PhyDef = %d want 18", got)
	}
	rows, err := EquipViewFrames(state)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("纸娃娃行数 = %d", len(rows))
	}
	for _, row := range rows {
		if row[0] != 0x18 {
			t.Fatalf("行 op = %#x", row[0])
		}
		view := int(row[1]) | int(row[2])<<8
		if view != 1 {
			t.Fatalf("行视图 = %d want 1", view)
		}
	}
}

// TestEquipAppearanceProps 外观 0x10 属性组：已穿槽位带模型、空槽跳过、
// 武器三属性恒写；没穿武器 ActionSet 为空串（官服脱武器推空串，引擎回落空手普攻）。
func TestEquipAppearanceProps(t *testing.T) {
	state := &rolestate.RoleState{Sex: 1, Equips: []rolestate.EquipItem{
		{Slot: EquipSlotShoes, ConfigID: "shoes_b0001", EquipType: "Shoes"},
	}}
	props := EquipAppearanceProps(state)
	found := map[string]string{}
	for _, prop := range props {
		if prop.Value.Text != "" {
			found[prop.Name] = prop.Value.Text
		}
	}
	if found["Shoes"] != `obj\char\b_jianghu001\b_shoes001` {
		t.Fatalf("Shoes = %q", found["Shoes"])
	}
	if _, has := found["Cloth"]; has {
		t.Fatalf("空槽 Cloth 不应下发")
	}
	for _, name := range []string{"Weapon", "ShotWeapon", "ActionSet"} {
		if prop, ok := propText(props, name); !ok || prop != "" {
			t.Fatalf("%s = %q,%t, want 空串恒写", name, prop, ok)
		}
	}
}

// TestWeaponActionSet 武器动作集：外观数据给的优先；查不到按 ItemType 回落（101 刀
// 1h … 122 重剑 22h）；ItemType 也没收录给 0h；暗器槽 23 的件不占武器位。
func TestWeaponActionSet(t *testing.T) {
	state := &rolestate.RoleState{Sex: 1, Equips: []rolestate.EquipItem{
		{Slot: EquipSlotWeapon, ConfigID: "sword_60501", ItemType: 102},
	}}
	SetEquipLooks(nil)
	if got := weaponActionSet(state); got != "2h" {
		t.Fatalf("无外观数据按 ItemType 102 回落 = %q, want 2h", got)
	}
	state.Equips[0].ItemType = 122
	if got := weaponActionSet(state); got != "22h" {
		t.Fatalf("ItemType 122 = %q, want 22h", got)
	}
	state.Equips[0].ItemType = 0
	if got := weaponActionSet(state); got != "0h" {
		t.Fatalf("ItemType 没收录 = %q, want 0h", got)
	}
	// 外观行动作集与 ItemType 不一致时以外观数据为准。
	SetEquipLooks(func(configID string, sex int) (EquipLook, bool) {
		return EquipLook{Model: "sword_x", ActionSet: "3h"}, true
	})
	state.Equips[0].ItemType = 102
	if got := weaponActionSet(state); got != "3h" {
		t.Fatalf("外观数据 = %q, want 3h", got)
	}
	// 暗器在 23 槽：模型走 ShotWeapon，不改变武器的动作集。
	state.Equips = append(state.Equips, rolestate.EquipItem{Slot: EquipSlotShotWeapon, ConfigID: "claws_jy_10101", ItemType: 116})
	props := EquipAppearanceProps(state)
	if got, _ := propText(props, "ShotWeapon"); got != "sword_x" {
		t.Fatalf("ShotWeapon = %q, want 外观模型 sword_x", got)
	}
	if got := weaponActionSet(state); got != "3h" {
		t.Fatalf("穿暗器后武器动作集 = %q, want 3h", got)
	}
	if shot := wornShotWeapon(state); shot.ConfigID != "claws_jy_10101" || wornWeapon(state).ConfigID != "sword_60501" {
		t.Fatalf("武器 / 暗器槽取件错位: %+v / %+v", wornWeapon(state), shot)
	}
	SetEquipLooks(nil)
}

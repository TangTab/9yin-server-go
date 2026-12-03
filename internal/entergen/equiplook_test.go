package entergen

// equiplook_test.go 外观按 ArtPack → itemartstatic 取（装备系统模型设计书 E5）：帽 /
// 武器 / 动作集的真实模型、幻化件的外观、按性别取、没有外观数据时的旧口径回落。
// 真实数据锚点出自客户端 share 树（tmp/attraudit/m4_rest.out）。

import (
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

func propText(props []IndexedProperty, name string) (string, bool) {
	for _, prop := range props {
		if prop.Name == name {
			return prop.Value.Text, true
		}
	}
	return "", false
}

func TestAppearanceFromLooks(t *testing.T) {
	newRealEquipHost(t) // 登记了真实数据的外观数据
	state := testContext(t).State
	state.Sex = 1
	wear := func(slot int, configID string, skin string) {
		state.Equips = append(state.Equips, rolestate.EquipItem{Slot: slot, ConfigID: configID, EquipType: "X",
			ItemTraits: rolestate.ItemTraits{Skin: skin}})
	}
	// 布衣三件：外观数据与按 ConfigID 系号推出的模型一致（官服穿脱锚点不变）。
	wear(EquipSlotCloth, "cloth_b0001", "")
	wear(EquipSlotPants, "pants_b0001", "")
	wear(EquipSlotShoes, "shoes_b0001", "")
	if got := EquipSlotModel(&state, EquipSlotCloth); got != `obj\char\b_jianghu001\b_cloth001` {
		t.Errorf("布衣模型 = %q", got)
	}
	if _, ok := propText(EquipAppearanceProps(&state), "Hat"); ok {
		t.Error("没穿帽子不该推 Hat（保持客户端的发型）")
	}
	if weapon, _ := propText(EquipAppearanceProps(&state), "Weapon"); weapon != "" {
		t.Errorf("空手 Weapon = %q, want 空串", weapon)
	}
	// 帽子：真实帽模型（此前帽槽一律回填发型）。
	wear(EquipSlotHat, "helmet_60501", "")
	if got := EquipSlotModel(&state, EquipSlotHat); got != `obj\char\b_FBjianghu020\b_FBhelmet020` {
		t.Errorf("帽模型 = %q, want FBhelmet020", got)
	}
	if got, ok := propText(EquipAppearanceProps(&state), "Hat"); !ok || got != `obj\char\b_FBjianghu020\b_FBhelmet020` {
		t.Errorf("外观帧 Hat = %q,%t", got, ok)
	}
	// 武器：模型名与动作集都来自外观行。
	wear(EquipSlotWeapon, "axe_leader_xt_master_60501", "")
	props := EquipAppearanceProps(&state)
	if got, _ := propText(props, "Weapon"); got != "axe_leader_xt_002" {
		t.Errorf("Weapon = %q, want axe_leader_xt_002", got)
	}
	if got, _ := propText(props, "ActionSet"); got != "29h" {
		t.Errorf("ActionSet = %q, want 29h", got)
	}
	// 幻化：外观取幻化件，按外观数据；属性仍按自身（见 TestTransmogModelHost）。
	state.Equips[0].Skin = "cloth_b0003"
	if got := EquipSlotModel(&state, EquipSlotCloth); got != `obj\char\b_jianghu003\b_cloth003` {
		t.Errorf("幻化后上衣模型 = %q, want 003 族", got)
	}
	// 女号：按性别取。
	state.Sex = 2
	state.Equips[0].Skin = "cloth_g0001"
	if got := EquipSlotModel(&state, EquipSlotCloth); !strings.Contains(got, `g_jianghu001\g_cloth001`) {
		t.Errorf("女号上衣模型 = %q, want g_jianghu001 族", got)
	}
}

// TestAppearanceLooksFallback 没有外观数据时的旧口径：衣裤鞋按 ConfigID 系号推、帽
// 回填发型、武器不推模型；取面撤销后同样。
func TestAppearanceLooksFallback(t *testing.T) {
	state := testContext(t).State
	state.Sex = 1
	state.Equips = []rolestate.EquipItem{
		{Slot: EquipSlotCloth, ConfigID: "cloth_b0001"},
		{Slot: EquipSlotHat, ConfigID: "helmet_60501"},
		{Slot: EquipSlotWeapon, ConfigID: "blade_10101", ItemType: 101},
	}
	SetEquipLooks(func(configID string, sex int) (EquipLook, bool) { return EquipLook{}, false })
	if got := EquipSlotModel(&state, EquipSlotCloth); got != `obj\char\b_jianghu001\b_cloth001` {
		t.Errorf("布衣回落系号 = %q", got)
	}
	if got := EquipSlotModel(&state, EquipSlotHat); !strings.Contains(got, "hair") {
		t.Errorf("没有外观数据的帽子仍显发型: %q", got)
	}
	if look, ok := EquipWeaponLook(&state); ok || look.Model != "" {
		t.Errorf("没有外观数据的武器: %+v,%t", look, ok)
	}
	if got, _ := propText(EquipAppearanceProps(&state), "ActionSet"); got != "1h" {
		t.Errorf("没有外观数据的刀按 ItemType 101 回落 ActionSet = %q, want 1h", got)
	}
	// 只有模型没有动作集：动作集仍按 ItemType 回落。
	SetEquipLooks(func(configID string, sex int) (EquipLook, bool) {
		if configID == "blade_10101" {
			return EquipLook{Model: "blade_x"}, true
		}
		return EquipLook{}, false
	})
	if got, _ := propText(EquipAppearanceProps(&state), "Weapon"); got != "blade_x" {
		t.Errorf("Weapon = %q, want blade_x", got)
	}
	if got, _ := propText(EquipAppearanceProps(&state), "ActionSet"); got != "1h" {
		t.Errorf("外观行没有动作集时 ActionSet = %q, want 1h", got)
	}
	SetEquipLooks(nil)
	if _, ok := EquipWeaponLook(&state); ok {
		t.Error("撤销取面后武器没有外观")
	}
}

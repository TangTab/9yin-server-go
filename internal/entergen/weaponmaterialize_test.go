package entergen

// weaponmaterialize_test.go 0x0D 物化帧的武器三属性（2026-12-06 用户报「新登录武器没有显示」）：
// 客户端场景里的武器只认玩家对象的 Weapon，不从装备行穿；官服有武器的号 0x0D 带 Weapon＋
// ActionSet（大号登陆 #302：Weapon=sword_card_004 / ActionSet=2h），没武器的号两项都不带。
// 此前 0x0D 写死 ActionSet=0h、不带 Weapon——真武器要等运行期穿 / 脱那一下才出现。

import (
	"slices"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

func TestMaterializeCarriesWeapon(t *testing.T) {
	const (
		swordModel = "sword_0018"
		clawModel  = `ini\npc\hw_fz001`
		cardSword  = "sword_leader_huashan_002"
	)
	SetEquipLooks(func(configID string, sex int) (EquipLook, bool) {
		switch configID {
		case "sword_60501":
			return EquipLook{Model: swordModel, ActionSet: "2h"}, true
		case "claws_jy_10101":
			return EquipLook{Model: clawModel}, true
		}
		return EquipLook{}, false
	})
	t.Cleanup(func() { SetEquipLooks(nil) })
	armed := &rolestate.RoleState{Sex: 1, Equips: []rolestate.EquipItem{
		{Slot: EquipSlotWeapon, ConfigID: "sword_60501", EquipType: "Weapon", ItemType: 102},
		{Slot: EquipSlotShotWeapon, ConfigID: "claws_jy_10101", EquipType: "ShotWeapon", ItemType: 116},
	}}
	// materialize 此刻重新物化的 0x0D（属性名 → 值）与属性序。
	materialize := func(state *rolestate.RoleState) (map[string]string, []string) {
		t.Helper()
		ctx := testContext(t)
		ctx.State = *state
		frame, err := AppearanceFrame(ctx)
		if err != nil {
			t.Fatal(err)
		}
		walked := walkAppearanceProps(t, frame)
		names := make([]string, 0, len(walked))
		for _, prop := range walked {
			names = append(names, prop.name)
		}
		return decodeAppearanceProps(t, frame), names
	}
	// byName 外观组 / 旁观者建档的 Weapon / ShotWeapon / ActionSet / WeaponMode（串值）。
	byName := func(props []IndexedProperty) map[string]string {
		out := map[string]string{}
		for _, prop := range props {
			out[prop.Name] = prop.Value.Text
		}
		return out
	}
	wantWeapon := func(step string, got map[string]string, weapon, shotWeapon, actionSet string) {
		t.Helper()
		if got["Weapon"] != weapon || got["ShotWeapon"] != shotWeapon || got["ActionSet"] != actionSet {
			t.Fatalf("%s：0x0D Weapon/ShotWeapon/ActionSet=%q/%q/%q want %q/%q/%q", step,
				got["Weapon"], got["ShotWeapon"], got["ActionSet"], weapon, shotWeapon, actionSet)
		}
	}

	// shown 有没有显示中的武器 / 暗器（宿主就绪簇要不要再整推一次外观组的判据）。
	shown := func(state *rolestate.RoleState, want bool) {
		t.Helper()
		if got := EquipWeaponShown(state); got != want {
			t.Fatalf("EquipWeaponShown=%v, want %v", got, want)
		}
	}

	// 没穿武器：Weapon / ShotWeapon 不带，ActionSet 仍是 0h 基线（原有行为）。
	bare, _ := materialize(&rolestate.RoleState{Sex: 1})
	shown(&rolestate.RoleState{Sex: 1}, false)
	for _, name := range []string{"Weapon", "ShotWeapon"} {
		if value, has := bare[name]; has {
			t.Fatalf("没穿武器 0x0D 不应带 %s（=%q）", name, value)
		}
	}
	if bare["ActionSet"] != "0h" {
		t.Fatalf("没穿武器 ActionSet=%q, want 0h", bare["ActionSet"])
	}

	// 真武器＋暗器：Weapon / ShotWeapon 带外观模型，ActionSet 跟外觧行；与外观组、旁观者建档同值。
	props, names := materialize(armed)
	wantWeapon("真武器＋暗器", props, swordModel, clawModel, "2h")
	shown(armed, true)
	group := byName(EquipAppearanceProps(armed))
	if group["Weapon"] != swordModel || group["ShotWeapon"] != clawModel || group["ActionSet"] != "2h" {
		t.Fatalf("外观组 Weapon/ShotWeapon/ActionSet=%q/%q/%q", group["Weapon"], group["ShotWeapon"], group["ActionSet"])
	}
	ctx := testContext(t)
	ctx.State = *armed
	seen := byName(BystanderProps(ctx))
	if seen["Weapon"] != swordModel || seen["ShotWeapon"] != clawModel || seen["ActionSet"] != "2h" {
		t.Fatalf("旁观者建档 Weapon/ShotWeapon/ActionSet=%q/%q/%q", seen["Weapon"], seen["ShotWeapon"], seen["ActionSet"])
	}
	// 属性序（官服序 Weapon → ShotWeapon → ActionSet，身体槽之后）：Shoes → Weapon → ShotWeapon → ActionSet → State。
	at := slices.Index(names, "Weapon")
	if want := []string{"Weapon", "ShotWeapon", "ActionSet", "State"}; at < 1 || names[at-1] != "Shoes" ||
		!slices.Equal(names[at:min(at+len(want), len(names))], want) {
		t.Fatalf("0x0D 属性序=%v", names)
	}

	// 只穿武器：带 Weapon、不带 ShotWeapon。
	swordOnly, _ := materialize(&rolestate.RoleState{Sex: 1, Equips: armed.Equips[:1]})
	wantWeapon("只穿武器", swordOnly, swordModel, "", "2h")
	shown(&rolestate.RoleState{Sex: 1, Equips: armed.Equips[:1]}, true)
	shown(&rolestate.RoleState{Sex: 1, Equips: armed.Equips[1:]}, true) // 只穿暗器也算

	// 武器卡生效：Weapon 换卡模型、WeaponMode 进组尾，ActionSet 仍跟手持武器（三处同值）。
	cardLayers(t, func(*rolestate.RoleState) CosmeticLayers {
		return CosmeticLayers{Weapon: cardSword, WeaponMode: "sword1_1"}
	})
	props, _ = materialize(armed)
	wantWeapon("武器卡生效", props, cardSword, clawModel, "2h")
	if props["WeaponMode"] != "sword1_1" {
		t.Fatalf("武器卡生效 WeaponMode=%q, want sword1_1", props["WeaponMode"])
	}
	shown(armed, true)
	group = byName(EquipAppearanceProps(armed))
	if group["Weapon"] != cardSword || group["WeaponMode"] != "sword1_1" || group["ActionSet"] != "2h" {
		t.Fatalf("武器卡生效 外观组=%v", group)
	}

	// 没有外观数据的武器（也没在用的武器卡）：Weapon 不带，ActionSet 按 ItemType 回落（102 单手剑 →
	// 2h）。
	SetEquipLooks(nil)
	cardLayers(t, func(*rolestate.RoleState) CosmeticLayers { return CosmeticLayers{} })
	props, _ = materialize(armed)
	wantWeapon("没有外观数据", props, "", "", "2h")
	shown(armed, false)
}

package entergen

// selectlook.go 选角页（0x04 rolePara）的身体外观投影。
//
// 官服选角帧就是进场 0x0D 外观属性的投影（资料\大号登陆.pcapng 7071 明文线：0x04
// rolePara 的帽 / 衣 / 裤 / 鞋 / 武器 / 动作集与本人 0x0D 的 Hat / Cloth / Pants /
// Shoes / Weapon / ActionSet 逐字相同；建号.pcapng 的新号是帽位＝发型、001 族布衣
// 三件、无武器、动作集空）。客户端 form_roles.lua show_role_model 只按这几位贴
// 皮肤：hat / mask / cloth / pants / shoes / mantle 各一皮肤位，weapon 写
// actor2.weapon_name、action_set 进 SetRoleActionSet（武器挂点跟动作集走）。
//
// 所以这里不另立一套模型规则，全走 0x0D 的同一组取面（EquipSlotModel /
// weaponLooks / weaponActionSet）：装备、幻化、梳妆阁图纸、风物志卡牌、身份装 /
// 时装与显示档位怎么合成，选角页与进场一致。暗器（ShotWeapon）rolePara 没有位，
// 不投影。

import "github.com/lizhanyin/9yin-server-go/internal/rolestate"

// SelectAppearance 选角页模型位（rolePara f6 / f7 / f9..f12 / f21）。
type SelectAppearance struct {
	// ShowEquipType 显示档位（0 江湖装 / 1 身份装 / 2 时装）；客户端 1 档多贴一层
	// cloth_h 皮肤。
	ShowEquipType int32
	// Hat / Cloth / Pants / Shoes 身体四槽模型：被整套服装声明不渲染的部位是空串
	// （客户端空串不贴皮肤）；没戴帽时帽位是发型（定版「无帽时 Hat = Hair 同值」）。
	Hat, Cloth, Pants, Shoes string
	// Weapon 手持模型（武器卡 > 幻化 > 自身外观；没有武器空串）。
	Weapon string
	// ActionSet 手持武器的动作集（sword → 2h 这类）；没穿武器空串——客户端空串
	// 不设动作集（官服新号 f21 就是空）。
	ActionSet string
}

// SelectAppearanceOf 按存档给选角页外观。
func SelectAppearanceOf(state *rolestate.RoleState) SelectAppearance {
	layers, hasLayers := CosmeticOf(state)
	weapon, _ := weaponLooks(state, layers, hasLayers) // 与 0x0D、外观组、旁观者建档同一份
	return SelectAppearance{
		ShowEquipType: ShowEquipMode(state),
		Hat:           EquipSlotModel(state, EquipSlotHat),
		Cloth:         EquipSlotModel(state, EquipSlotCloth),
		Pants:         EquipSlotModel(state, EquipSlotPants),
		Shoes:         EquipSlotModel(state, EquipSlotShoes),
		Weapon:        weapon,
		ActionSet:     weaponActionSet(state),
	}
}

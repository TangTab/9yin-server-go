package entergen

// 身体槽位模型推导（2026-11-23 官服穿/脱真机定版，docs/official/
// 初始号无装备身体模型定版.md 勘误段）：
//
//	槽空（真无装备）→ jianghu000 裸身族（b/g_cloth000/pants000/shoes000）；
//	穿 {cloth|pants|shoes}_{b|g}NNNN → obj\char\{s}_jianghu{NNN}\{s}_{part}{NNN}
//	（布衣 b0001/g0001 → 001 族全三件；#25 的 001+003 混搭是穿装列，非默认）。
//
// 官服通道口径：玩家外观走 op10 单属性推送（进场物化在 op10 对象属性簇、
// 穿/脱即时单推），玩家不发 0x0D。Hat 槽仍回填发型（帽模型映射未定版）。

import (
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// 身体槽位（equipbox.ini [EquipType] 口径；官服 m30 真机印证 3/4/8）。
const (
	EquipSlotHat    = 1
	EquipSlotCloth  = 3
	EquipSlotPants  = 4
	EquipSlotShoes  = 8
	EquipSlotWeapon = 22
)

// EquipLook 一件装备在某性别下的外观（宿主按装备目录的 ArtPack → itemartstatic 给出）。
type EquipLook struct {
	// Model 模型：衣服 / 帽是 obj 路径，武器是模型名（op10 的 Weapon 属性）。
	Model string
	// ActionSet 动作集（武器；空＝沿用 1h 基线）。
	ActionSet string
}

// EquipLooksFunc 外观取面：configID 是装备（或幻化用的那件）的 ConfigID，sex 是存档
// 口径（1 男 / 2 女）。ok=false＝没有外观数据，调用方走各自的旧口径。
type EquipLooksFunc func(configID string, sex int) (EquipLook, bool)

var equipLooks atomic.Pointer[EquipLooksFunc]

// SetEquipLooks 登记外观取面（nil＝撤销）。
func SetEquipLooks(fn EquipLooksFunc) {
	if fn == nil {
		equipLooks.Store(nil)
		return
	}
	equipLooks.Store(&fn)
}

// BlueprintLooksFunc 图纸外观取面（梳妆阁）：blend 是实例上绑的图纸 ConfigID
// （ItemTraits.Blend），sex 存档口径（1 男 / 2 女）。ok=false＝图纸不在目录 / 外观包
// 查不到（这件按没绑处理）。
type BlueprintLooksFunc func(blend string, sex int) (EquipLook, bool)

var blueprintLooks atomic.Pointer[BlueprintLooksFunc]

// SetBlueprintLooks 登记图纸外观取面（nil＝撤销）。
func SetBlueprintLooks(fn BlueprintLooksFunc) {
	if fn == nil {
		blueprintLooks.Store(nil)
		return
	}
	blueprintLooks.Store(&fn)
}

// blendModel 槽上这件绑了图纸且图纸有模型 → 模型路径；否则空串。
func blendModel(state *rolestate.RoleState, equip rolestate.EquipItem) string {
	if equip.Blend == "" {
		return ""
	}
	fn := blueprintLooks.Load()
	if fn == nil {
		return ""
	}
	look, ok := (*fn)(equip.Blend, state.Sex)
	if !ok {
		return ""
	}
	return look.Model
}

// clothPhyDef 布衣族单件物防（官服穿脱推送实证：三件 PhyDef 18↔0）。
const clothPhyDef = 6

// bodySexChar 性别 → 模型族字符（男 b/女 g； Sex 1=男 2=女，非 2 一律男）。
func bodySexChar(sex int) string {
	if sex == 2 {
		return "g"
	}
	return "b"
}

// bareBodyModel 槽空时的裸身模型（jianghu000 族）。
func bareBodyModel(sexChar, part string) string {
	return fmt.Sprintf(`obj\char\%s_jianghu000\%s_%s000`, sexChar, sexChar, part)
}

// clothSeriesModel 布衣系号 → 模型路径（0001→001 族）。series 取
// ConfigID 尾部数字（1..999），越界回落裸身。
func clothSeriesModel(sexChar, part string, series int) string {
	if series < 1 || series > 999 {
		return bareBodyModel(sexChar, part)
	}
	return fmt.Sprintf(`obj\char\%s_jianghu%03d\%s_%s%03d`, sexChar, series, sexChar, part, series)
}

// bodyPartOfSlot 槽位 → 部位名（模型路径与 ConfigID 前缀共用词汇）。
func bodyPartOfSlot(slot int) string {
	switch slot {
	case EquipSlotCloth:
		return "cloth"
	case EquipSlotPants:
		return "pants"
	case EquipSlotShoes:
		return "shoes"
	default:
		return ""
	}
}

// bodySeriesOfConfig 布衣 ConfigID `{part}_{b|g}NNNN` → 系号（NNNN 数字）。
// 前缀与性别不符或无数字尾 → 0（回落裸身）。
func bodySeriesOfConfig(configID string) int {
	under := strings.LastIndexByte(configID, '_')
	if under < 0 || under+2 >= len(configID) {
		return 0
	}
	series, err := strconv.Atoi(configID[under+2:])
	if err != nil {
		return 0
	}
	return series
}

// EquipSlotModel 槽位当前应下发的身体模型路径（装备驱动）：
//
//	槽上的件绑了梳妆阁图纸（且有模型）→ 图纸模型（先于幻化 / 自身外观：图标与
//	模型同源于图纸，ItemTraits.Blend）；
//	有外观数据（宿主登记的 ArtPack → itemartstatic：模型按性别）→ 用它；
//	没有外观数据 → 衣 / 裤 / 鞋按 ConfigID 系号推（布衣族 0001 → 001 族），
//	帽槽回填发型（帽件模型映射未定版时的旧口径）；
//	空槽 → 裸身 000 族。
func EquipSlotModel(state *rolestate.RoleState, slot int) string {
	part := bodyPartOfSlot(slot)
	if part == "" && slot != EquipSlotHat {
		return ""
	}
	sexChar := bodySexChar(state.Sex)
	for _, equip := range state.Equips {
		if equip.Slot != slot {
			continue
		}
		if model := blendModel(state, equip); model != "" {
			return model
		}
		if model := lookModel(state, appearanceConfigOf(equip)); model != "" {
			return model
		}
		if slot == EquipSlotHat {
			break // 帽件没有外观数据：仍显发型
		}
		configID := appearanceConfigOf(equip)
		if !strings.HasPrefix(configID, part+"_") {
			break // 槽上挂着非本部位件（异常档）：回落裸身
		}
		return clothSeriesModel(sexChar, part, bodySeriesOfConfig(configID))
	}
	if slot == EquipSlotHat {
		return HairModel(state)
	}
	return bareBodyModel(sexChar, part)
}

// lookModel 某件装备在本号性别下的外观模型（宿主登记的外观数据；没有登记或查不到
// 给空串）。
func lookModel(state *rolestate.RoleState, configID string) string {
	fn := equipLooks.Load()
	if fn == nil {
		return ""
	}
	look, ok := (*fn)(configID, state.Sex)
	if !ok {
		return ""
	}
	return look.Model
}

// appearanceConfigOf 外观用哪件装备：实例幻化（Skin，裁决 Q-E6「只做外观替换」）
// 优先，空＝用自身。属性仍按实际穿的那件算，这里只管模型。
func appearanceConfigOf(equip rolestate.EquipItem) string {
	if equip.Skin != "" {
		return equip.Skin
	}
	return equip.ConfigID
}

// HairModel 当前发型模型（建角外观槽 [4]，缺席回退分支默认）。
func HairModel(state *rolestate.RoleState) string {
	if len(state.Appearance) > 4 && state.Appearance[4] != "" {
		return state.Appearance[4]
	}
	if state.Sex == 2 {
		return appearanceHairG
	}
	return appearanceHairB
}

// EquipPhyDef 装备物防合计（官服白板 0 基线 + 布衣族每件 +6）。
func EquipPhyDef(state *rolestate.RoleState) int32 {
	total := int32(0)
	for _, equip := range state.Equips {
		if bodyPartOfSlot(equip.Slot) != "" && strings.Contains(equip.ConfigID, "_") {
			total += clothPhyDef
		}
	}
	return total
}

// EquipSlotPropName 槽位 → 模型属性名（op10 单推用）。
func EquipSlotPropName(slot int) string {
	switch slot {
	case EquipSlotHat:
		return "Hat"
	case EquipSlotCloth:
		return "Cloth"
	case EquipSlotPants:
		return "Pants"
	case EquipSlotShoes:
		return "Shoes"
	default:
		return ""
	}
}

// wornSlotModel 槽上已穿件的模型（空槽/无映射 → 空串——外观 0x10 的
// 可选通道：空值跳过保持客户端当前值，2433 线 appearanceFrame 同款）。
// 先看槽上的件绑的图纸（blendModel），再看外观数据（帽也在这里给出模型），
// 没有再按 ConfigID 系号推（帽没有旧口径）。
func wornSlotModel(state *rolestate.RoleState, slot int) string {
	part := bodyPartOfSlot(slot)
	if part == "" && slot != EquipSlotHat {
		return ""
	}
	sexChar := bodySexChar(state.Sex)
	for _, equip := range state.Equips {
		if equip.Slot != slot {
			continue
		}
		if model := blendModel(state, equip); model != "" {
			return model
		}
		configID := appearanceConfigOf(equip)
		if model := lookModel(state, configID); model != "" {
			return model
		}
		if slot == EquipSlotHat {
			return ""
		}
		if strings.HasPrefix(configID, part+"_") {
			return clothSeriesModel(sexChar, part, bodySeriesOfConfig(configID))
		}
	}
	return ""
}

// wornWeapon 武器槽（22）上已穿的武器；没有返回零值。
func wornWeapon(state *rolestate.RoleState) rolestate.EquipItem {
	for _, equip := range state.Equips {
		if equip.Slot == EquipSlotWeapon && equip.ConfigID != "" {
			return equip
		}
	}
	return rolestate.EquipItem{}
}

// EquipWeaponLook 武器槽上武器（幻化优先）的外观：模型名与动作集。没有武器、或
// 没有外观数据时 ok=false。
func EquipWeaponLook(state *rolestate.RoleState) (EquipLook, bool) {
	fn := equipLooks.Load()
	weapon := wornWeapon(state)
	if fn == nil || weapon.ConfigID == "" {
		return EquipLook{}, false
	}
	return (*fn)(appearanceConfigOf(weapon), state.Sex)
}

// EquipAppearanceProps 穿/脱后的外观 0x10 属性组（2433 线 appearanceFrame
// 方言）：ShowEquipType（存档的显示档位：0 江湖装 / 1 身份装 / 2 时装）+ 已穿槽位
// 模型（空槽跳过；帽只在有模型时才推——槽上的件绑了图纸或外观数据给出模型，否则
// 保持客户端的发型）+ 武器三属性恒写（有武器且有外观数据：Weapon=模型、
// ActionSet=外观行；否则空串=显式收武器、ActionSet 回 1h 基线——F 抓包方言）。
func EquipAppearanceProps(state *rolestate.RoleState) []IndexedProperty {
	show := state.ShowEquipType
	if show < 0 || show > 2 {
		show = 0
	}
	props := []IndexedProperty{
		{Index: playerIdx("ShowEquipType"), Name: "ShowEquipType", Value: ByteValue(byte(show))},
	}
	for _, slot := range []int{EquipSlotCloth, EquipSlotPants, EquipSlotShoes, EquipSlotHat} {
		if model := wornSlotModel(state, slot); model != "" {
			name := EquipSlotPropName(slot)
			props = append(props, IndexedProperty{Index: playerIdx(name), Name: name, Value: StringValue(model)})
		}
	}
	weapon, actionSet := "", "1h"
	if look, ok := EquipWeaponLook(state); ok {
		if look.Model != "" {
			weapon = look.Model
		}
		if look.ActionSet != "" {
			actionSet = look.ActionSet
		}
	}
	props = append(props,
		IndexedProperty{Index: playerIdx("Weapon"), Name: "Weapon", Value: StringValue(weapon)},
		IndexedProperty{Index: playerIdx("ShotWeapon"), Name: "ShotWeapon", Value: StringValue("")},
		IndexedProperty{Index: playerIdx("ActionSet"), Name: "ActionSet", Value: StringValue(actionSet)},
	)
	return props
}

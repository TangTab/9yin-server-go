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
	EquipSlotHat        = 1
	EquipSlotCloth      = 3
	EquipSlotPants      = 4
	EquipSlotShoes      = 8
	EquipSlotWeapon     = 22
	EquipSlotShotWeapon = 23
)

// weaponActionSets 武器 ItemType → 动作集（share/item/equipment.ini 全树 Artpack 的
// ActionSet 分布：101 刀 1h、102 单手剑 2h、103 匕首 3h、104 双刀 4h、105 双剑 5h、
// 106 双刺 6h、107 长棍 7h、108 短棍 8h、122 重剑 22h、123 拳刃 23h、124 笔 24h、
// 125 扇 25h、126 琴 26h、127 弓 27h、129 长斧 29h）。引擎按动作集数字挑普攻
// （0..8 → zs_normal_0n、22..30 → zs_normal_(n-13)），外观数据查不到的武器按此回落。
var weaponActionSets = map[int]string{
	101: "1h", 102: "2h", 103: "3h", 104: "4h", 105: "5h", 106: "6h", 107: "7h", 108: "8h",
	122: "22h", 123: "23h", 124: "24h", 125: "25h", 126: "26h", 127: "27h", 129: "29h",
}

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
//	装饰层（卡牌 > 身份装整套 > 时装分件，宿主登记取面才有；空槽也顶上；分件装它没声明
//	的部位落到下面的真实装备，cosmetic.go）；
//	服装（整套 / 时装外套）声明不渲染的部位不渲染（cosmetic.go CosmeticHidden）：给空串
//	——运行期单值帧回空串（官服切整体身份装 Hat / Pants / Shoes 三个单值帧都是空串），0x0D /
//	旁观者建档不带（appearanceProps / BystanderProps）；不是空槽基线（裸身 000 族 / 发型是
//	江湖装的默认装，服装在显示时不能带它）。另有一个长得像「不渲染」的值 obj\char\none\none：
//	那是整体套装卡在 card.ini 里直接写成的裤 / 鞋模型（群战包 t=2473.070 切的就是这类卡），
//	卡在显示时照表原样下发，走上面的装饰层；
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
	if layers, ok := CosmeticOf(state); ok {
		if model := cosmeticModel(layers, slot); model != "" {
			return model
		}
		if CosmeticHidden(layers, slot) {
			return ""
		}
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
	return bareSlotModel(state, slot)
}

// bareSlotModel 空槽基线：帽位回填发型，衣 / 裤 / 鞋是裸身 000 族（江湖装没穿装备时的
// 默认装；官服脱装方言显式回推的就是它）。
func bareSlotModel(state *rolestate.RoleState, slot int) string {
	if slot == EquipSlotHat {
		return HairModel(state)
	}
	return bareBodyModel(bodySexChar(state.Sex), bodyPartOfSlot(slot))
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

// ShowEquipMode 存档的显示档位（0 江湖装 / 1 身份装 / 2 时装）；越界按 0。
func ShowEquipMode(state *rolestate.RoleState) int32 {
	if state.ShowEquipType < 0 || state.ShowEquipType > 2 {
		return 0
	}
	return state.ShowEquipType
}

// wornSlotModel 槽上已穿件的模型（空槽/无映射 → 空串——外观 0x10 的
// 可选通道：空值跳过保持客户端当前值，2433 线 appearanceFrame 同款）。
// 先看装饰层（卡牌 > 整套 > 分件，宿主登记取面才有；空槽也顶上），再看槽上的件
// 绑的图纸（blendModel），再看外观数据（帽也在这里给出模型），没有再按 ConfigID
// 系号推（帽没有旧口径）。服装声明不渲染的部位给空串：外观组跳过，由单值帧（EquipSlotModel）
// 显式清。
func wornSlotModel(state *rolestate.RoleState, slot int) string {
	part := bodyPartOfSlot(slot)
	if part == "" && slot != EquipSlotHat {
		return ""
	}
	if layers, ok := CosmeticOf(state); ok {
		if model := cosmeticModel(layers, slot); model != "" {
			return model
		}
		if CosmeticHidden(layers, slot) {
			return ""
		}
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

// weaponActionSet 武器槽上武器此刻的动作集：外观数据给了就用它；查不到按 ItemType
// 回落（weaponActionSets），再查不到给 0h。没穿武器给空串——官服脱武器推
// ActionSet 推空串（建号-05-轻功2.pcapng #7157），引擎回落 zs_normal_00 空手普攻；
// 推 1h 会让引擎挑 zs_normal_01、没刀又不可用，空手反而没了普攻。
func weaponActionSet(state *rolestate.RoleState) string {
	weapon := wornWeapon(state)
	if weapon.ConfigID == "" {
		return ""
	}
	if look, ok := EquipWeaponLook(state); ok && look.ActionSet != "" {
		return look.ActionSet
	}
	if set, ok := weaponActionSets[weapon.ItemType]; ok {
		return set
	}
	return "0h"
}

// wornShotWeapon 暗器槽（23）上已穿的暗器；没有返回零值。引擎的普攻（暗器）
// GetNormalAnqiAttackSkillID 读的就是本槽这一行的 ItemType（111 针类 / 112 弹丸 /
// 113 飞刀 / 114 飞镖 / 115 机括 → hw_normal_zl/dw/fd/fb/jk）。
func wornShotWeapon(state *rolestate.RoleState) rolestate.EquipItem {
	for _, equip := range state.Equips {
		if equip.Slot == EquipSlotShotWeapon && equip.ConfigID != "" {
			return equip
		}
	}
	return rolestate.EquipItem{}
}

// EquipShotWeaponLook 暗器槽上暗器（幻化优先）的外观模型（官服穿爪刺推
// ShotWeapon='ini\npc\hw_fz001'＝Artpack 的模型列；弹丸 / 飞镖类模型列为空）。
// 没有暗器、或没有外观数据时 ok=false。
func EquipShotWeaponLook(state *rolestate.RoleState) (EquipLook, bool) {
	fn := equipLooks.Load()
	shot := wornShotWeapon(state)
	if fn == nil || shot.ConfigID == "" {
		return EquipLook{}, false
	}
	return (*fn)(appearanceConfigOf(shot), state.Sex)
}

// weaponLooks 此刻显示的武器与暗器模型（自己的 0x0D、外观组、旁观者建档三处同源）：
// Weapon＝武器槽的外观数据（幻化优先），武器卡生效（手持同类型武器）时换成卡模型；
// ShotWeapon＝暗器槽的外观数据。没有给空串。ActionSet 不在这里——它跟手持的真武器
// （weaponActionSet），卡模型的动作集写 WeaponMode。
func weaponLooks(state *rolestate.RoleState, layers CosmeticLayers, hasLayers bool) (weapon, shotWeapon string) {
	if look, ok := EquipWeaponLook(state); ok && look.Model != "" {
		weapon = look.Model
	}
	if hasLayers && layers.Weapon != "" {
		weapon = layers.Weapon // 武器卡：手持同类型武器时顶上
	}
	if look, ok := EquipShotWeaponLook(state); ok && look.Model != "" {
		shotWeapon = look.Model
	}
	return weapon, shotWeapon
}

// EquipWeaponShown 此刻有没有显示中的武器或暗器（真件的外观数据，或生效的武器卡）：登录 / 切图
// 重入的就绪簇要不要再整推一次外观组的判据——0x0D 建对象那一次带的 Weapon 客户端不挂模型
// （2026-12-06 晚真机：要等角色动一下才出来；武器卡在位时一直有这一组，进场就有）。
func EquipWeaponShown(state *rolestate.RoleState) bool {
	layers, hasLayers := CosmeticOf(state)
	weapon, shotWeapon := weaponLooks(state, layers, hasLayers)
	return weapon != "" || shotWeapon != ""
}

// EquipAppearanceProps 穿/脱后的外观 0x10 属性组（2433 线 appearanceFrame
// 方言）：ShowEquipType（存档的显示档位：0 江湖装 / 1 身份装 / 2 时装；越界回 0。装饰层
// 显示什么由宿主按这个档位取，这里只回显）+ 已穿槽位模型（空槽跳过；帽只在有模型时
// 才推——装饰层头模 / 槽上的件绑了图纸 / 外观数据给出模型，否则保持客户端的发型）
// + 暗器模型 + 武器两属性（有武器且有外观数据：Weapon=模型；否则空串＝显式收武器；
// ActionSet 见 weaponActionSet——没穿武器给空串；模型取 weaponLooks，与 0x0D 同源）。
// 武器 / 暗器三列排在组尾：调用方先把技能行 CanUse 推完再发本组（官服序：
// View40 / View41 的 CanUse → ActionSet → Weapon）。
//
// 装饰层（宿主登记取面后才有，没有装饰层的号这一组与旧口径逐字节一致）：
//   - 武器卡生效时 Weapon 换成卡模型，并追加 WeaponMode（卡模型的动作集，
//     如 blade_card_001 → blade1_1）；
//   - 装饰层头模在位时追加 Hair＝空串（头模自带发型，叠 Hair 皮肤会破相）；
//   - 组尾带装饰属性 WeaponMode / Cloak / Waist / CardDecorates 的非空值（与 0x0D 的
//     CosmeticProps 同一份）——只在 0x0D 里带的话，运行期穿脱装饰卡、切显示档位客户端
//     看不到披风腰饰（2026-12-04 审查）。
//   - 头模 / 卡武器 / 装饰属性撤掉后的 Hair、WeaponMode、Cloak、Waist、CardDecorates
//     回空由宿主发（官服戴帽只推 Hat、Hair 不动：没有装饰层时本组不带这几项）。
func EquipAppearanceProps(state *rolestate.RoleState) []IndexedProperty {
	layers, hasLayers := CosmeticOf(state)
	props := []IndexedProperty{
		{Index: playerIdx("ShowEquipType"), Name: "ShowEquipType", Value: ByteValue(byte(ShowEquipMode(state)))},
	}
	for _, slot := range []int{EquipSlotCloth, EquipSlotPants, EquipSlotShoes, EquipSlotHat} {
		if model := wornSlotModel(state, slot); model != "" {
			name := EquipSlotPropName(slot)
			props = append(props, IndexedProperty{Index: playerIdx(name), Name: name, Value: StringValue(model)})
		}
	}
	if hasLayers && CosmeticHead(layers) != "" {
		props = append(props, IndexedProperty{Index: playerIdx("Hair"), Name: "Hair", Value: StringValue("")})
	}
	weapon, shotWeapon := weaponLooks(state, layers, hasLayers)
	props = append(props,
		IndexedProperty{Index: playerIdx("ShotWeapon"), Name: "ShotWeapon", Value: StringValue(shotWeapon)},
		IndexedProperty{Index: playerIdx("Weapon"), Name: "Weapon", Value: StringValue(weapon)},
		IndexedProperty{Index: playerIdx("ActionSet"), Name: "ActionSet", Value: StringValue(weaponActionSet(state))},
	)
	return append(props, CosmeticProps(layers, hasLayers)...)
}

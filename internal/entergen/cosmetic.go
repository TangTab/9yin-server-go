package entergen

// cosmetic.go 风物志卡牌 / 身份装 / 时装给外观的覆盖层：帧层只管合成与线型，数据由宿主
// 按存档与目录算好登记（fssoloworld/card.go）。
//
// 显示跟人物面板的显示档位走（ShowEquipType，C2S 61 单选；用户 2026-12-04 裁决）——三选一，
// 不是把穿在身上的逐部位叠上去：
//
//	0 江湖装（装备外观）：只显示真实装备（含幻化 / 梳妆阁图纸）；卡牌 / 身份装 / 时装都不显示。
//	1 身份装（门派装）：栏位里整套声明的部位；没穿整套回落装备外观。
//	2 时装：风物志卡牌 + 时装分件声明的部位；两样都没声明身体部位时回落装备外观。
//
// 回落线只有两条——身份装 > 装备、风物志 > 装备，互不回落（身份装档不退到卡牌 / 分件，
// 时装档不退到身份装）。身体四槽逐部位取：选中那一层声明了就是它的模型，没声明就是真实
// 装备（用户 2026-12-04：帽 / 裤鞋这类小件和分件装一样逐部位回落）。时装档内逐部位
// 卡牌 > 时装分件。
// 整体装例外（用户 2026-12-04 晚裁决；官服群战包 §9.4）：身份装整套 / 时装外套有衣没裤
// （只有一个整身模型）时，它没声明的帽 / 裤 / 鞋不渲染——回到空槽基线（帽位＝发型、
// 裤鞋＝裸身 000 族），不回落真实装备；卡牌 / 整套 / 分件自己声明了的部位照常显示。
// 声明了裤的分件装仍逐部位回落。
// 武器：只有手持同类型武器时武器卡的模型才顶上（卸下武器即回落真实武器）；ActionSet 仍跟
// 手持武器，卡模型的动作集写 WeaponMode（如 blade_card_001 → blade1_1）。
// 装饰卡：披风 / 腰饰写 Cloak / Waist，背饰 / 臂饰 / 擂台旗写 CardDecorates
// （"back:m;Arm:m;Flag:m"——客户端 LinkCardDecorate 只认冒号后的模型）。
// 发型：头模来自装饰层（卡牌 / 套装 / 分件）时 Hair 清空（这类头模自带发型，叠 Hair 皮肤会
// 破相——参考服实测）；真实装备帽 / 图纸帽不动 Hair（官服戴帽只推 Hat）。头模撤掉后的
// Hair 回推、卡武器撤掉后的 WeaponMode 回推由宿主发（pushEquipAppearance）。
//
// 没有登记取面（单测 / 没有卡牌目录的进程）时外观与旧口径逐字节一致。

import (
	"sync/atomic"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// CosmeticLayers 装饰层快照（宿主给）。Cloth / Hat / Pants / Shoes 以外的键不参与槽位合成。
type CosmeticLayers struct {
	// Cards 穿戴中卡牌声明的部位模型（同部位后穿者胜）。
	Cards map[string]string
	// Suit 身份装整套声明的部位模型。
	Suit map[string]string
	// Pieces 时装分件声明的部位模型。
	Pieces map[string]string
	// Weapon 武器卡模型（手持同类型武器时才有）；WeaponMode 它的动作集。
	Weapon     string
	WeaponMode string
	// Cloak / Waist 披风卡、腰饰卡的模型；Decorates CardDecorates 串。
	Cloak     string
	Waist     string
	Decorates string
	// MaskCard 穿戴中的面具卡号（旁观者建档的 CurMaskCard；最后一张面具卡，只在时装档
	// 才有——与宿主 maskBuffOf 同判据）。0＝没有。
	MaskCard int64
}

// Any 有没有任何一层。
func (l CosmeticLayers) Any() bool {
	return len(l.Cards) > 0 || len(l.Suit) > 0 || len(l.Pieces) > 0 ||
		l.Weapon != "" || l.Cloak != "" || l.Waist != "" || l.Decorates != ""
}

// CosmeticLayersFunc 装饰层取面：按存档给此刻的装饰层（nil＝没有这一层，外观与旧口径一致）。
type CosmeticLayersFunc func(state *rolestate.RoleState) CosmeticLayers

var cosmeticLayers atomic.Pointer[CosmeticLayersFunc]

// SetCosmeticLayers 登记装饰层取面（nil＝撤销）。
func SetCosmeticLayers(fn CosmeticLayersFunc) {
	if fn == nil {
		cosmeticLayers.Store(nil)
		return
	}
	cosmeticLayers.Store(&fn)
}

// CosmeticOf 取装饰层；第二个返回值＝宿主有没有登记取面。
func CosmeticOf(state *rolestate.RoleState) (CosmeticLayers, bool) {
	fn := cosmeticLayers.Load()
	if fn == nil {
		return CosmeticLayers{}, false
	}
	return (*fn)(state), true
}

// cosmeticModel 槽位的装饰层模型：卡牌 > 整套 > 分件；没有给空串。
func cosmeticModel(l CosmeticLayers, slot int) string {
	name := EquipSlotPropName(slot)
	if name == "" {
		return ""
	}
	if m := l.Cards[name]; m != "" {
		return m
	}
	if m := l.Suit[name]; m != "" {
		return m
	}
	return l.Pieces[name]
}

// wholeBody 整体装：这一层有衣、没有裤（身份装整套 / 时装外套只有一个整身模型）。
func wholeBody(part map[string]string) bool {
	return part["Cloth"] != "" && part["Pants"] == ""
}

// CosmeticHidden 槽位被整体装盖住：装饰层没给这个部位模型，而此刻显示的衣来自整体装的整套 /
// 时装外套（cosmetic.go 头注释）——该部位不渲染，不回落真实装备（宿主给旁观者建档时同样
// 跳过）。衣被别的层顶上时（时装档衣是卡牌的分件衣）整体装不在显示，不盖。
func CosmeticHidden(l CosmeticLayers, slot int) bool {
	name := EquipSlotPropName(slot)
	if name == "" || name == "Cloth" || cosmeticModel(l, slot) != "" {
		return false
	}
	cloth := cosmeticModel(l, EquipSlotCloth)
	return cloth != "" && ((wholeBody(l.Suit) && l.Suit["Cloth"] == cloth) ||
		(wholeBody(l.Pieces) && l.Pieces["Cloth"] == cloth))
}

// CosmeticHead 装饰层头模（卡牌 > 整套 > 分件；没有给空串）。在位时 Hair 清空。
func CosmeticHead(l CosmeticLayers) string {
	return cosmeticModel(l, EquipSlotHat)
}

// CosmeticProps 物化帧 0x0D 与外观 0x10 组尾部的装饰层属性：WeaponMode / Cloak / Waist /
// CardDecorates，只带非空值（没有登记取面或全空零项）。
func CosmeticProps(l CosmeticLayers, hasLayers bool) []IndexedProperty {
	if !hasLayers {
		return nil
	}
	var props []IndexedProperty
	for _, item := range []struct{ name, value string }{
		{"WeaponMode", l.WeaponMode},
		{"Cloak", l.Cloak},
		{"Waist", l.Waist},
		{"CardDecorates", l.Decorates},
	} {
		if item.value != "" {
			props = append(props, IndexedProperty{Index: playerIdx(item.name), Name: item.name, Value: StringValue(item.value)})
		}
	}
	return props
}

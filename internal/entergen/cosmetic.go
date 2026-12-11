package entergen

// cosmetic.go 风物志卡牌 / 身份装 / 时装给外观的覆盖层：帧层只管合成与线型，数据由宿主
// 按存档与目录算好登记（fssoloworld/card.go）。
//
// 显示跟人物面板的显示档位走（ShowEquipType，C2S 61 单选；用户 2026-12-05 口径，官服 大号 /
// 小号服装切换 抓包）——三选一，不是把穿在身上的逐部位叠上去：
//
//	0 江湖装（装备外观）：真实装备（含幻化 / 梳妆阁图纸），在用的身体卡顶在装备上；装饰卡
//	  （披风 / 腰饰 / 背饰臂饰旗）也只在这一档。
//	1 身份装（门派装）：栏位里整套声明的部位；没穿整套回落装备外观（不带卡）。
//	2 时装：栏位里时装分件声明的部位；没穿回落装备外观（不带卡）。
//
// 回落线只有两条——身份装 > 装备、风物志 > 装备，互不回落（身份装档不退到卡牌，江湖装档
// 不退到身份装）。身体四槽逐部位取：选中那一层声明了就是它的模型，没声明就是真实装备
// （用户 2026-12-04：帽 / 裤鞋这类小件和分件装一样逐部位回落）。武器卡 / 面具卡不跟档位
// （Weapon / WeaponMode / MaskCard 三档都给；官服切档从不发 Weapon）。
// 整体装例外（用户 2026-12-04 晚裁决，官服群战包 §9.4）：身份装整套 / 时装外套声明「不渲染」
// 的帽 / 裤 / 鞋不渲染，不回落真实装备；卡牌 / 整套 / 分件自己声明了模型的部位照常显示。
// 哪些部位不渲染按服装表的帽 / 裤 / 鞋外观包列逐部位判（用户 2026-12-05「按试穿逻辑改」，
// 客户端 form_new_rp_arm try_put_on 同判，equipdata.SuitHidden）：列 >0＝服装自带模型；0（含
// 没写这一列）且 ItemType 不是 180（时装外套这类）＝保留身上原来的装备件；-1、或整套
// （ItemType 180）的 0＝不渲染。所以「有衣没裤」不等于整体装——外套没写裤这列时裤仍是
// 真实装备（真实树 138 件天涯这类写的是 Hat=0 Plants=-1 Shoes=0：裤不渲染、帽 / 鞋是装备件）。
// 「不渲染」≠ 空槽基线（2026-12-05 订正，用户报「身份装档把江湖装的默认装并进来显示」）：
// 空槽基线是江湖装的默认装（裤 / 鞋＝裸身 000 族），服装在显示时不能带它。按官服线型：
// 0x0D / 旁观者建档都不带（大号登陆包档位 1 整套建档 9 帧没有 Hat、Hair 照带）；运行期
// 单值帧回空串（大号服装切换 t=26.944：切北原身份装 → Hat='' Cloth=整套 Pants='' Shoes=''）。
// 武器：只有手持同类型武器时武器卡的模型才顶上（卸下武器即回落真实武器）；ActionSet 仍跟
// 手持武器，卡模型的动作集写 WeaponMode（如 blade_card_001 → blade1_1）。
// 装饰卡：披风 / 腰饰写 Cloak / Waist，背饰 / 臂饰 / 擂台旗写 CardDecorates
// （"back:m;Arm:m;Flag:m"——客户端 LinkCardDecorate 只认冒号后的模型）。
// 发型：Hair 恒为建角发型——头模来自装饰层（卡牌 / 套装 / 分件）时也不清空（2026-12-09 订正，
// 用户裁决）：官服建档 Hair 恒发（戴卡牌 / 整套头模的也带）、运行期从不碰它（0x10 / 0x2D 连同
// 压缩包装的 0x2E，24.6 万条对象条目里带 Hair 的 0 条），头上戴什么只动 Hat。真实装备帽 /
// 图纸帽同理（官服戴帽只推 Hat）。此前「头模自带发型、叠 Hair 皮肤破相」是照参考服做的，没有
// 官服样本。
// 风物志的头（「头发」，2026-12-10 用户「风物志的头发没带上，部分风物志的头发是可以单独
// 设置的」）：整套卡的模型串里只有衣 / 裤 / 鞋，头单独配在 ini/ui/attire/card_head.ini
// （carddata.Head），跟衣走——哪张卡给出此刻的衣，就带哪张的头（CardHead）。它是帽位
// 最低的一档：卡牌帽（帽卡 / 自带 Hat 的卡）、服装不渲染、槽上的真帽（图纸 / 外观数据）
// 都轮不到才顶上，排在建角发型之前（equipmodel.go EquipSlotModel / wornSlotModel）。
// 江湖装的三层（用户 2026-12-11 口径）：风物志 > 拓印（槽上那件绑的图纸，ItemTraits.Blend）>
// 装备（自身外观，含幻化）。风物志声明的部位（衣 / 裤 / 鞋 / 帽）都在最上层；「占帽位的风物志」
// ＝独立的帽卡，或模型串自带 Hat 段的卡——不分穿戴先后都压过单独配的头（用户 2026-12-10 晚
// 「帽卡永远压过头」）：帽位按档位判，「同部位后穿者胜」只管卡自己的部位——带头的衣卡不挤
// 帽位，宿主 cardLayersOf 也不因它摘帽。单独配的头本身仍排在拓印帽 / 装备帽之下（用户
// 2026-12-11 确认「维持：头在最下面」，与官服 19 人样本一致：戴帽时看不到它）。
// 官服形（大号登陆包 tmp/wholebody/playerscards.txt，tmp/fwzhair/headcheck.py /
// review_check.py）：有在用衣卡的 19 人里 18 人帽位不是该衣卡的头，19 人的帽位都对得上
// 装备外观包、没有一个是某张在用卡（帽卡 / 自带 Hat 的卡）的模型（＝各自的真帽；只有大号
// 本人核到了装备行）——官服穿整套卡不自动戴头。「没帽时带风物志的头」这一格官服没有
// 样本（19 人全戴着帽），按用户口径做。
// 卡武器撤掉后的 WeaponMode 回推由宿主发（pushEquipAppearance）。
//
// 没有登记取面（单测 / 没有卡牌目录的进程）时外观与旧口径逐字节一致。

import (
	"sync/atomic"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// CosmeticLayers 装饰层快照（宿主给）。Cloth / Hat / Pants / Shoes 以外的键不参与槽位合成。
type CosmeticLayers struct {
	// Cards 穿戴中卡牌声明的部位模型（同部位后穿者胜；只在江湖装档）。
	Cards map[string]string
	// CardHead 在显示的衣卡单独配置的头（风物志的「头发」，carddata.Head；跟衣走，只在
	// 江湖装档）。帽位最低的一档：卡牌帽 / 服装不渲染 / 槽上的真帽都轮不到才顶上，排在
	// 建角发型之前（equipmodel.go）。
	CardHead string
	// Suit 身份装整套声明的部位模型（只在身份装档）。
	Suit map[string]string
	// Pieces 时装分件声明的部位模型（只在时装档）。
	Pieces map[string]string
	// SuitHidden / PiecesHidden 整套 / 时装外套声明「不渲染」的部位（帽 / 裤 / 鞋的子集；宿主
	// 按 equipdata.SuitHidden 给）。只在那一层的衣在显示、且别的层也没给这个部位模型时生效
	// （CosmeticHidden）。
	SuitHidden   map[string]bool
	PiecesHidden map[string]bool
	// Weapon 武器卡模型（手持同类型武器时才有）；WeaponMode 它的动作集。
	Weapon     string
	WeaponMode string
	// Cloak / Waist 披风卡、腰饰卡的模型；Decorates CardDecorates 串。
	Cloak     string
	Waist     string
	Decorates string
	// MaskCard 穿戴中的面具卡号（旁观者建档的 CurMaskCard；最后一张面具卡，三档都有——
	// 与宿主 maskBuffOf 同判据）。0＝没有。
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

// CosmeticHidden 槽位被服装盖住不渲染：装饰层没给这个部位模型，而此刻显示的衣来自声明了
// 这个部位不渲染的整套 / 时装外套（cosmetic.go 头注释）——不回落真实装备（宿主给旁观者
// 建档时同样跳过）。衣被别的层顶上时（时装档衣是卡牌的分件衣）那件服装不在显示，不盖。
func CosmeticHidden(l CosmeticLayers, slot int) bool {
	name := EquipSlotPropName(slot)
	if name == "" || name == "Cloth" || cosmeticModel(l, slot) != "" {
		return false
	}
	cloth := cosmeticModel(l, EquipSlotCloth)
	return cloth != "" && ((l.Suit["Cloth"] == cloth && l.SuitHidden[name]) ||
		(l.Pieces["Cloth"] == cloth && l.PiecesHidden[name]))
}

// CosmeticHead 装饰层头模（卡牌 > 整套 > 分件；没有给空串）。它只占帽位（Hat），不动 Hair。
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

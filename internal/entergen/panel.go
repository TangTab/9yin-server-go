package entergen

// panel.go 战斗面板两位取值——登录 0x0D、人物数据批、基础属性批、战斗面板单帧族
// 与运行时重推（215 换书 / 书升级 / 经脉激活）共用这一处，不再各算各的。
//
// 分层口径（官服 16 份抓包逐号坐实：docs/combat/属性系统取证-官服0D与分层口径.md
// §三、§4.2；2026-11-29 真机裁决同口径）：
//
//	X 位    ＝ 白板 + 五维推导 + 直接写在 X 名下的行（装备外防）
//	XAdd 位 ＝ 各来源的包分量（运行内功书的资源 Add、已激活经脉的属性包与珍宝），不含推导
//	总量    ＝ X + XAdd
//
// 例：运行 1 级坐忘功的新号（五维 臂5/体6/身5/息5/罡5）——MaxHP=122（黄字）、
// MaxHPAdd=40（绿字）、总量 162；MeleePower=5、MeleePowerAdd=0；外防 PhyDef=18
//（三件布衣）；四系内防 X 位 0；VaDef=3、MinMagicDef=1。客户端人物面板的黄字读
// X 位、绿字读 XAdd 位（四系内防的黄字统一读 MinMagicDef，form_rp_arm.lua）。
//
// 旧口径已删：b-line 建号表那层「白板」（威力 80 / 命中 50 / 闪避 35 / 暴击值 16、
// 外防 60、四系内防 50）官服帧里不成立；五维推导不再塞进 Add 位。

import (
	"math"
	"sync/atomic"

	"github.com/lizhanyin/9yin-server-go/internal/attrdef"
	"github.com/lizhanyin/9yin-server-go/internal/fivedim"
	"github.com/lizhanyin/9yin-server-go/internal/jingmai"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// Panel 玩家战斗面板的两位取值（纯读数）。
type Panel struct {
	state    rolestate.RoleState
	book     rolestate.NeiGongBook
	five     fivedim.Values // 五维总量（推导的输入）
	add      fivedim.Values // 五维加成位（内功 + 装备 + 已激活经脉）
	bonus    *jingmai.Bonus // 已激活经脉的属性加成
	bookAdds ResourceAdds   // 运行内功的直接资源加成（按当前层现算）
}

// PanelOf 取面板。book 传运行书（RunningBook；没有书＝零书）。
func PanelOf(state rolestate.RoleState, book rolestate.NeiGongBook) Panel {
	fd := FiveDim(state, book)
	return Panel{
		state:    state,
		book:     book,
		five:     fd.Total(),
		add:      fd.Add(),
		bonus:    jingmai.BonusOf(&state),
		bookAdds: bookResourceAdds(book),
	}
}

// NeiGongResourceFunc 运行内功书直接资源加成的取值面：宿主登记内功目录，按书的
// StaticData 与**当前层**查档行（@PropModifyPackRec 的直加行合成，neigongdata.
// VarPropRow）。ok=false＝目录里没有这本书这一层。
type NeiGongResourceFunc func(book rolestate.NeiGongBook) (ResourceAdds, bool)

var neiGongResources atomic.Pointer[NeiGongResourceFunc]

// SetNeiGongResources 登记运行内功资源加成取值面（nil＝撤销：回退书档里的存档值）。
func SetNeiGongResources(fn NeiGongResourceFunc) {
	if fn == nil {
		neiGongResources.Store(nil)
		return
	}
	neiGongResources.Store(&fn)
}

// bookResourceAdds 运行内功的直接资源加成（气血 / 内力 / 招架耐力 / 内功防御上限，
// 不是五维衍生）。
//
// 来源是数据不是存档：书每一层的直接加成写在它的属性包里（坐忘功 L1 气血 40、
// L6 130、L36 1900），按当前层现算。此前只读书档里的快照，而快照只在为 0 时补
// 一次——升到 6 级的坐忘功仍发 1 级的 40（2026-11-29 真机）。存档字段现在只是
// 目录缺席 / 查不到时的回落值（宿主刷新书档时也把它同步成现算值）。
func bookResourceAdds(book rolestate.NeiGongBook) ResourceAdds {
	if fn := neiGongResources.Load(); fn != nil {
		if adds, ok := (*fn)(book); ok {
			return adds
		}
	}
	return ResourceAdds{
		MaxHPAdd:       int32(book.MaxHPAdd),
		MaxMPAdd:       int32(book.MaxMPAdd),
		MaxParryAdd:    int32(book.MaxParryAdd),
		MinMagicDefAdd: int32(book.MinMagicDefAdd),
	}
}

// X 某属性的 X 位（整型槽；没有推导也没有直写行的属性为 0）。五维自己的 X 位
// 另走 BaseFive（0x0D 发基础位，裁决 Q9）。
func (p Panel) X(name string) int32 {
	switch name {
	case "MaxHP":
		return p.derived(name, int32(p.state.HP))
	case "MaxMP":
		return p.derived(name, int32(p.state.MP))
	case "PhyDef":
		return EquipPhyDef(&p.state)
	case "MaxParry":
		// 招架上限：官服帧值 72 / 140 / 160 … 的推导规则没从样本里看出来（设计书
		// K20），仍是存档白板。
		return int32(p.state.Parry)
	}
	return p.derived(name, 0)
}

// derived 按官服推导公式（attrdef.Derived，四舍五入）算 X 位的推导分量，加白板
// white。公式自带的 Const 换成 white——HP / MP 的白板 70 / 40 取存档
// rolestate.HP / MP。
func (p Panel) derived(name string, white int32) int32 {
	d, ok := attrdef.DerivationOf(name)
	if !ok {
		return white
	}
	return white + int32(math.Round(d.Eval(attrFive(p.five))-d.Const))
}

// attrFive 五维总量 → attrdef.Five（推导公式的输入型）。
func attrFive(v fivedim.Values) attrdef.Five {
	return attrdef.Five{Str: v[fivedim.Str], Ing: v[fivedim.Ing], Dex: v[fivedim.Dex], Spi: v[fivedim.Spi], Sta: v[fivedim.Sta]}
}

// Add 某属性的 XAdd 位（包分量，多个来源相加）：五维加成位＝内功 + 装备 + 已激活
// 经脉；资源四件（气血 / 内力 / 招架耐力 / 内功防御上限）＝运行内功的直接加成
// （按当前层现算，bookResourceAdds）+ 已激活经脉（属性包与珍宝）；其余＝已激活
// 经脉的加成。宝物一类来源还没建模，接入时加在资源四件这一支。经脉落在五维上
// 的那一份只从五维模型取（它已经在 add 里），不再从经脉加成里取——两边取会
// 双计，只取经脉加成则会把内功那一份盖掉。
func (p Panel) Add(name string) int32 {
	switch name {
	case "StrAdd":
		return p.add.Int32(fivedim.Str)
	case "StaAdd":
		return p.add.Int32(fivedim.Sta)
	case "DexAdd":
		return p.add.Int32(fivedim.Dex)
	case "IngAdd":
		return p.add.Int32(fivedim.Ing)
	case "SpiAdd":
		return p.add.Int32(fivedim.Spi)
	case "MaxHPAdd":
		return p.bookAdds.MaxHPAdd + p.meridian(name)
	case "MaxMPAdd":
		return p.bookAdds.MaxMPAdd + p.meridian(name)
	case "MaxParryAdd":
		return p.bookAdds.MaxParryAdd + p.meridian(name)
	case "MinMagicDefAdd":
		return p.bookAdds.MinMagicDefAdd + p.meridian(name)
	}
	return p.meridian(name)
}

// meridian 已激活经脉对该属性的加成（四舍五入到整数）。
func (p Panel) meridian(name string) int32 { return bonusInt(p.bonus.Get(name)) }

// fiveAddProps 五维加成位的属性名（下发帧里恒发，值见 Panel.Add）。
var fiveAddProps = [5]string{"StrAdd", "StaAdd", "DexAdd", "IngAdd", "SpiAdd"}

// isFiveAdd 是否五维加成位。
func isFiveAdd(name string) bool {
	for _, n := range fiveAddProps {
		if n == name {
			return true
		}
	}
	return false
}

// fixedAddNames 登录帧固定下发的加成位（其余有经脉加成的属性另补）。
var fixedAddNames = []string{
	"MeleePowerAdd", "ShotPowerAdd", "MagicPowerAdd", "PhyHitAdd", "MagicHitAdd", "DodgeAdd", "PhyVaAdd", "MagicVaAdd",
	"VaDefAdd", "MaxHPAdd", "MaxMPAdd", "MaxParryAdd", "MinMagicDefAdd",
}

// derivedNames 随五维总量推导的 X 位（换书 / 书升级 / 经脉激活后要跟着重推）。
// MaxHP / MaxMP 的白板在 rolestate，其余白板 0。
var derivedNames = []string{
	"MaxHP", "MaxMP",
	"MeleePower", "ShotPower", "MagicPower", "PhyHit", "MagicHit", "Dodge", "PhyVa", "MagicVa",
	"VaDef", "MinMagicDef",
}

// containsName 名字是否在表里。
func containsName(names []string, want string) bool {
	for _, name := range names {
		if name == want {
			return true
		}
	}
	return false
}

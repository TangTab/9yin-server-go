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
// （件布衣）；四系内防 X 位 0；VaDef=3、MinMagicDef=1。客户端人物面板的黄字读
// X 位、绿字读 XAdd 位（四系内防的黄字统一读 MinMagicDef，form_rp_arm.lua）。
//
// 旧口径已删：b-line 建号表那层「白板」（威力 80 / 命中 50 / 闪避 35 / 暴击值 16、
// 外防 60、四系内防 50）官服帧里不成立；五维推导不再塞进 Add 位。

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/lizhanyin/9yin-server-go/internal/attrdef"
	"github.com/lizhanyin/9yin-server-go/internal/attrspace"
	"github.com/lizhanyin/9yin-server-go/internal/fivedim"
	"github.com/lizhanyin/9yin-server-go/internal/jingmai"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// PanelSnapshot 面板背后的容器快照（宿主缓存「客户端认定的面板」、按 diff 推
// 送用；见 PanelDelta）。
type PanelSnapshot = attrspace.Snapshot

// Panel 玩家战斗面板的两位取值（纯读数）：属性容器（internal/attrspace）的
// 一次聚合。登录帧、运行时重推与宿主的战斗面板都从这里取，战斗侧不再解码
// 自己发出的帧。
type Panel struct {
	snapshot *attrspace.Snapshot // 容器快照：X 位 / XAdd 位 / 总量
	bonus    *jingmai.Bonus      // 已激活经脉的属性加成（登录帧补「固定加成位之外」的项用）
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

// NeiGongPacksFunc 运行书当前层的属性包取面（内功三层来源的第二、三层，设计书
// §4.1）：row 是档行自己的 @PropModifyPackRec，buff 是档行 BufferID × BufferLevel
// 指向的常驻 buff 档上的包（ID 列表，源表序）。ok=false＝目录里没有这本书这一
// 层——面板回退到资源四件（bookResourceAdds）。
type NeiGongPacksFunc func(book rolestate.NeiGongBook) (row, buff []string, ok bool)

// FormulaEvalFunc 属性包公式行（mode 2，值位＝share/skill/damage_calculate.ini 的
// 行号）的求值：宿主接公式引擎（裁决 Q2）。self 按属性名取自身属性（延后行求值
// 前的面板值）。ok=false＝公式缺席或不可求值，该行不计入、计 Deferred。
type FormulaEvalFunc func(damageCalcID string, self func(name string) float64) (float64, bool)

var (
	neiGongPacks atomic.Pointer[NeiGongPacksFunc]
	formulaEval  atomic.Pointer[FormulaEvalFunc]
)

// SetNeiGongPacks 登记运行书属性包取值面（nil＝撤销：面板回退到资源四件）。
func SetNeiGongPacks(fn NeiGongPacksFunc) {
	if fn == nil {
		neiGongPacks.Store(nil)
		return
	}
	neiGongPacks.Store(&fn)
}

// BuffPacksFunc 身上 buff 的两层属性包取面（设计书 §4.3）：definition 是 buff_new
// 定义层的包，level 是 buff_varprop 当前等级层的包（ID 列表，源表序）。ok=false＝
// 目录里没有这个 buff——它不给属性。
type BuffPacksFunc func(buff rolestate.ActiveBuff) (definition, level []string, ok bool)

var buffPacks atomic.Pointer[BuffPacksFunc]

// SetBuffPacks 登记 buff 属性包取面（nil＝撤销：身上的 buff 不给属性）。
func SetBuffPacks(fn BuffPacksFunc) {
	if fn == nil {
		buffPacks.Store(nil)
		return
	}
	buffPacks.Store(&fn)
}

// QingGongPackSource 一个已学轻功技能在当前层的属性包：轻功心法的逐层效果
// （qgskillprop 该层行的 @PropModifyPackRec——踏波 / 二三段跳跃 / 冲刺距离这些
// 速度族的加成位、高阶轻功值上限）。ID 是技能 ConfigID，Packs 是属性包 ID
// （源表序；同一包重复引用按次数累加）。
type QingGongPackSource struct {
	ID    string
	Packs []string
}

// QingGongPacksFunc 已学轻功的属性包取面：宿主按存档（已学实例 × 当前层）从目录
// 取。卡面的效果行也是这几张包——面板与卡面同源，学会 / 升层后速度才跟着变。
type QingGongPacksFunc func(state rolestate.RoleState) []QingGongPackSource

var qingGongPacks atomic.Pointer[QingGongPacksFunc]

// SetQingGongPacks 登记已学轻功属性包取面（nil＝撤销：已学轻功不给属性）。
func SetQingGongPacks(fn QingGongPacksFunc) {
	if fn == nil {
		qingGongPacks.Store(nil)
		return
	}
	qingGongPacks.Store(&fn)
}

// Registrations 面板各取面的登记情况（诊断 / 测试用）。
type Registrations struct {
	NeiGongPacks, NeiGongEquipPacks, FormulaEval, BuffPacks, EquipItems, EquipBuffs, CondEval, EquipLooks, QingGongPacks bool
}

// Registered 面板各取面是否已登记。
func Registered() Registrations {
	return Registrations{
		NeiGongPacks: neiGongPacks.Load() != nil, NeiGongEquipPacks: neiGongEquipPacks.Load() != nil,
		FormulaEval: formulaEval.Load() != nil,
		BuffPacks:   buffPacks.Load() != nil, EquipItems: equipItems.Load() != nil,
		EquipBuffs: equipBuffs.Load() != nil, CondEval: condEval.Load() != nil, EquipLooks: equipLooks.Load() != nil,
		QingGongPacks: qingGongPacks.Load() != nil,
	}
}

// NeiGongEquipPacksFunc 运行书当前层常驻 buff 档上「按已穿武器类型生效」的条件属性包
// 取面（buff_varprop 的 @EquipModifyPackRec → modifypack/equippack）。面板按已穿装备
// 判定每一行生不生效（equipRowApplies）。ok=false＝没有条件包。
type NeiGongEquipPacksFunc func(book rolestate.NeiGongBook) ([]string, bool)

var neiGongEquipPacks atomic.Pointer[NeiGongEquipPacksFunc]

// SetNeiGongEquipPacks 登记内功条件属性包取面（nil＝撤销：这些行不计入）。
func SetNeiGongEquipPacks(fn NeiGongEquipPacksFunc) {
	if fn == nil {
		neiGongEquipPacks.Store(nil)
		return
	}
	neiGongEquipPacks.Store(&fn)
}

// EquipItemAttrs 一件装备的属性面（设计书 §4.4）：Direct 是直列属性（PhyDef、
// Min/MaxMeleeDamage、Min/MaxShotDamage——落在属性的 X 位），Packs 是
// @PropModifyPackRec（重复引用重复出现，行交给容器）。
type EquipItemAttrs struct {
	Direct map[string]float64
	Packs  []string
	// SkillPacks @SkillModifyPackRec（招式加成包）。面板的招式加成走宿主的 equippedSkillPacks；
	// 这里给装备行的记录行用（模板包与实例词条同一条通道）。
	SkillPacks []string
	// EffectPack 模板的 EffectPackID（特殊效果包的节号；0＝没有）。面板不用它，装备行
	// 按它带 EffectPackID（items.go appendAffixEffectProp）。
	EffectPack int
	// Taozhuang 模板的 TaozhuangID（套装的节号；空＝不属于套装）。面板不用它（套装 buff 走
	// EquipBuffs），装备行按它带 TaoZhuangID——客户端认套装、数件数靠这一位。
	Taozhuang string
}

// EquipItemsFunc 装备属性取面：宿主登记装备目录（share/item/equipment.ini，
// 裁决 Q5「share 优先」）。ok=false＝目录里没有这件。
type EquipItemsFunc func(configID string) (EquipItemAttrs, bool)

// CondEvalFunc 行级条件（rule/condition.ini 的节 ID）的求值；state 是面板所属的
// 玩家。返回 false＝不满足或求不了，该行不计入（计 Deferred）。
type CondEvalFunc func(id string, state rolestate.RoleState) bool

var (
	equipItems atomic.Pointer[EquipItemsFunc]
	condEval   atomic.Pointer[CondEvalFunc]
)

// SetEquipItems 登记装备属性取面（nil＝撤销：面板回退到 EquipPhyDef 的「布衣族
// 每件 +6」——XML 产物没有属性列，回落就是这一条口径）。
func SetEquipItems(fn EquipItemsFunc) {
	if fn == nil {
		equipItems.Store(nil)
		return
	}
	equipItems.Store(&fn)
}

// SetCondEval 登记行级条件的求值（nil＝撤销：带条件的行不计入）。
func SetCondEval(fn CondEvalFunc) {
	if fn == nil {
		condEval.Store(nil)
		return
	}
	condEval.Store(&fn)
}

// EquipBuffsFunc 已穿装备带来的 buff（装备系统模型设计书 E3）：宿主按装备目录算
// 「该挂哪些」——特殊效果包（EffectPackID）各自生效、套装（TaozhuangID）凑件数。
// 它们只做面板来源（属性生效），不发 m169、不占 BufferInfo 槽（裁决 Q-E2）。
type EquipBuffsFunc func(state rolestate.RoleState) []rolestate.ActiveBuff

var equipBuffs atomic.Pointer[EquipBuffsFunc]

// SetEquipBuffs 登记装备 buff 取面（nil＝撤销）。
func SetEquipBuffs(fn EquipBuffsFunc) {
	if fn == nil {
		equipBuffs.Store(nil)
		return
	}
	equipBuffs.Store(&fn)
}

// SetFormulaEval 登记属性包公式行的求值回调（nil＝撤销：公式行不计入）。
func SetFormulaEval(fn FormulaEvalFunc) {
	if fn == nil {
		formulaEval.Store(nil)
		return
	}
	formulaEval.Store(&fn)
}

// bookResourceAdds 运行内功的直接资源加成（气血 / 内力 / 招架耐力 / 内功防御上限，
// 不是五维衍生）——运行书属性包取面缺席时的回退面：目录按当前层现算，再回退书档
// 存档。取值面就位时这四件与档行包的 mode 0 行同值（同一目录）。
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

// PanelOf 取面板。book 传运行书（RunningBook；没有书＝零书）。
//
// 来源划分：
//
//	白板   五维、HP / MP（资源上限的白板）、招架上限、装备外防（panelBase）
//	内功   三层（设计书 §4.1）：档行五维直写（fivedim 的内功分量）＋档行属性包
//	       ＋常驻 buff 档的属性包——后两层把修改行直接交给容器（givePackRows：
//	       mode 0 / 1 归集，公式行 / 值表达式行延后求值）
//	装备   fivedim 的装备分量（占位，装备属性未建模时恒 0）
//	经脉   fivedim 的经脉五维分量＋经脉加成里落在五维以外的槽（jingmai.Bonus）
//	轻功   已学轻功技能当前层的属性包（取面 QingGongPacksFunc；每个技能一个来源）
//	buff   state.Buffs 里每个在效 buff 的两层属性包（设计书 §4.3；giveBuffPackRows）
//
// 经脉落在五维上的那一份只从五维模型取——它已经在经脉来源的五维分量里，
// 再按经脉加成取一遍会双计。运行书属性包取面缺席时内功回退到资源四件
// （ookResourceAdds）：常规内功的两条路径逐值相同，只少 mode 1 的百分比行。
func PanelOf(state rolestate.RoleState, book rolestate.NeiGongBook) Panel {
	fd := FiveDim(state, book)
	bonus := jingmai.BonusOf(&state)
	bookAdds := bookResourceAdds(book)
	neiGong := fd.Of(fivedim.NeiGong)
	equip := fd.Of(fivedim.Equip)
	jingMai := fd.Of(fivedim.JingMai)
	eval := &attrspace.EvalContext{Expr: true}
	if fn := formulaEval.Load(); fn != nil {
		eval.Formula = *fn
	}
	if fn := condEval.Load(); fn != nil {
		eval.Cond = func(id string) bool { return (*fn)(id, state) }
	}
	sources := []attrspace.Source{
		attrspace.NewFuncSource(attrspace.SourceID{Kind: attrspace.KindNeiGong, Key: book.ConfigID}, func(out *attrspace.Mutations) {
			giveFive(out, neiGong)
			if givePackRows(out, book, state.Equips) {
				return
			}
			out.AddNamed("MaxHPAdd", float64(bookAdds.MaxHPAdd))
			out.AddNamed("MaxMPAdd", float64(bookAdds.MaxMPAdd))
			out.AddNamed("MaxParryAdd", float64(bookAdds.MaxParryAdd))
			out.AddNamed("MinMagicDefAdd", float64(bookAdds.MinMagicDefAdd))
		}),
		attrspace.NewFuncSource(attrspace.SourceID{Kind: attrspace.KindEquip, Key: "equips"}, func(out *attrspace.Mutations) {
			giveFive(out, equip)
		}),
		attrspace.NewFuncSource(attrspace.SourceID{Kind: attrspace.KindJingMai, Key: "active"}, func(out *attrspace.Mutations) {
			giveFive(out, jingMai)
			bonus.Each(func(def *attrdef.Def, value float64) {
				if _, five := fiveSlotNames[def.Slot]; !five {
					out.Add(def.Slot, value)
				}
			})
		}),
	}
	if fn := qingGongPacks.Load(); fn != nil {
		for _, source := range (*fn)(state) {
			sources = append(sources, qingGongSource(source))
		}
	}
	for _, equip := range state.Equips {
		sources = append(sources, equipSource(equip))
	}
	if fn := equipBuffs.Load(); fn != nil {
		for _, buff := range (*fn)(state) { // 套装 / 特效 buff：与身上的 buff 同一条行通路
			sources = append(sources, buffSource(buff))
		}
	}
	for _, buff := range state.Buffs {
		sources = append(sources, buffSource(buff))
	}
	return Panel{snapshot: attrspace.Compute(panelBase(&state), eval, sources...), bonus: bonus}
}

// qingGongSource 一个已学轻功技能的来源：当前层属性包的全部修改行交给容器（与装备
// 模板包、内功常驻 buff 档包同一条行通路：直加 / 百分比归集，公式行 / 值表达式 /
// 带条件的行延后）。包集缺席、包集里查不到的包 ID 都跳过（Set 的查询对 nil 安全）。
func qingGongSource(source QingGongPackSource) attrspace.Source {
	return attrspace.NewFuncSource(attrspace.SourceID{Kind: attrspace.KindQingGong, Key: source.ID}, func(out *attrspace.Mutations) {
		packs := modifypack.Default()
		for _, pid := range source.Packs {
			if pack, found := packs.Prop(pid); found {
				for _, row := range pack.Rows {
					out.Row(row)
				}
			}
		}
	})
}

// equipSource 一件已穿装备的来源（装备系统模型设计书 §3.2）：直列属性落在属性的 X 位
// （外防、武器区间——官服帧坐实装备走 X 位），模板属性包与实例词条（ItemTraits.Props）
// 的修改行交给容器（同一包重复引用按次数累加）。取值面没登记、目录里没有这件时只给
// 实例词条；没有目录时面板白板回退到 EquipPhyDef（panelBase）。
func equipSource(equip rolestate.EquipItem) attrspace.Source {
	id := attrspace.SourceID{Kind: attrspace.KindEquip, Key: strconv.Itoa(equip.Slot) + ":" + equip.ConfigID}
	return attrspace.NewFuncSource(id, func(out *attrspace.Mutations) {
		packs := modifypack.Default()
		give := func(pid string) {
			if pack, found := packs.Prop(pid); found {
				for _, row := range pack.Rows {
					out.Row(row)
				}
			}
		}
		for _, pid := range equip.Props {
			give(pid)
		}
		// 翡翠娃娃实例的基础属性行（RandomPropRec：propstore 节号＋值）按直加行给。
		dollInstanceRows(equip, out)
		fn := equipItems.Load()
		if fn == nil {
			return
		}
		attrs, ok := (*fn)(equip.ConfigID)
		if !ok {
			return
		}
		for name, value := range attrs.Direct {
			out.AddNamed(name, value)
		}
		// 实例权威：实例已烙属性词条（生成时含模板默认包）就不再叠模板包，
		// 防双计；旧档实例空串才走模板包（§3.2 原口径）。
		if len(equip.Props) == 0 {
			for _, pid := range attrs.Packs {
				give(pid)
			}
		}
	})
}

// dollInstanceRows 已穿娃娃实例的属性行交给容器：按直加行给（propstore 的值域多数
// 没有同值 proppack——品质 6 的 13 个基础值里 6 个没有，走 Props 会丢）。
func dollInstanceRows(equip rolestate.EquipItem, out *attrspace.Mutations) {
	if equip.Treasure == nil || !IsDollRow(equip.ConfigID, equip.EquipType, equip.ItemType) {
		return
	}
	fn := dollPropName.Load()
	if fn == nil {
		return
	}
	for _, p := range equip.Treasure.RandomProps {
		if name, ok := (*fn)(p.ID); ok && p.Value != 0 {
			out.Row(modifypack.Row{Prop: name, Value: p.Value, Mode: modifypack.ModeAdd})
		}
	}
}

// buffSource 身上一个 buff 的来源：它的两层属性包的全部修改行交给容器（行语义
// 与内功常驻 buff 层同路：直加 / 百分比归集，公式行 / 值表达式 / 带条件的行延后）；
// 脚本挂 buff 时写的属性行（ScriptRows）按直加一并给。
//
// 两层同指一个包只算一份（客户端树 964 个两层都带属性包的 buff 里 882 个如此：定义层与
// 等级层写的是同一个包，不去重会成两倍——用户 2026-12-02 裁决「属性包也同样处理」，与技能
// 参数包同口径）。不同 buff 各是各的来源（每个 buff 一个 Source）。
func buffSource(buff rolestate.ActiveBuff) attrspace.Source {
	return attrspace.NewFuncSource(attrspace.SourceID{Kind: attrspace.KindBuff, Key: buff.ConfigID}, func(out *attrspace.Mutations) {
		for _, row := range buff.ScriptRows {
			if row.Prop != "" && row.Value != 0 {
				out.Row(modifypack.Row{Target: buff.ConfigID, Prop: row.Prop, Value: row.Value, Mode: modifypack.ModeAdd})
			}
		}
		fn := buffPacks.Load()
		packs := modifypack.Default()
		if fn == nil || packs == nil {
			return
		}
		definition, level, ok := (*fn)(buff)
		if !ok {
			return
		}
		// 叠层 buff（Stacks>1）每层各算一份：直加 / 百分比行按层累加（格挡触发的后续
		// buff 叠层，fssoloworld/stance.go）。
		times := max(buff.Stacks, 1)
		seen := map[string]bool{}
		for _, group := range [2][]string{definition, level} {
			for _, pid := range group {
				if pid == "" || seen[pid] {
					continue
				}
				seen[pid] = true
				if pack, found := packs.Prop(pid); found {
					for i := 0; i < times; i++ {
						for _, row := range pack.Rows {
							out.Row(row)
						}
					}
				}
			}
		}
	})
}

// givePackRows 内功三层来源的第二、三层：运行书当前层的档行包与常驻 buff 档包的
// 全部修改行交给容器（容器按行语义归集：直加 / 百分比，公式行与值表达式行延后）。
// 档行包里落在五维上的行不给——书档五维（fivedim 的内功分量）按 neigongdata 的
// 装载口径已经含了档行包的五维行；常驻 buff 档的包不在书档里，五维行照给
// （桩功的罡气 +5 就在这一层）。
//
// 取值面没登记、包集没登记、目录里查不到这本书这一层时返回 false——调用方回退
// 到资源四件。包集里查不到的包 ID 跳过。
func givePackRows(out *attrspace.Mutations, book rolestate.NeiGongBook, worn []rolestate.EquipItem) bool {
	fn := neiGongPacks.Load()
	packs := modifypack.Default()
	if fn == nil || packs == nil {
		return false
	}
	rowPacks, buffPacks, ok := (*fn)(book)
	if !ok {
		return false
	}
	for _, pid := range rowPacks {
		if pack, found := packs.Prop(pid); found {
			for _, row := range pack.Rows {
				if !isFiveProp(row.Prop) {
					out.Row(row)
				}
			}
		}
	}
	for _, pid := range buffPacks {
		if pack, found := packs.Prop(pid); found {
			for _, row := range pack.Rows {
				out.Row(row)
			}
		}
	}
	// 常驻 buff 档上「按已穿武器类型生效」的条件包：行限定 EquipType / ItemType，
	// 对当前已穿装备判定生不生效（如锦衣三内「使用单手 / 双手剑类武器时攻击 +13」）。
	if fn := neiGongEquipPacks.Load(); fn != nil {
		if ids, found := (*fn)(book); found {
			for _, pid := range ids {
				if pack, found := packs.Pack(modifypack.Equip, pid); found {
					for _, row := range pack.Rows {
						if equipRowApplies(worn, row) {
							out.Row(row)
						}
					}
				}
			}
		}
	}
	return true
}

// equipRowApplies 条件属性包的一行对当前已穿装备是否生效：行限定 EquipType（Target）
// 与可选的 ItemType（Sub）；任一已穿件匹配即生效。
func equipRowApplies(worn []rolestate.EquipItem, row modifypack.Row) bool {
	for _, equip := range worn {
		if equip.ConfigID == "" || !strings.EqualFold(equip.EquipType, row.Target) {
			continue
		}
		if row.Sub == "" || row.Sub == strconv.Itoa(equip.ItemType) {
			return true
		}
	}
	return false
}

// isFiveProp 属性名是否落在五维的十个槽上（别名与大小写变体照 attrdef.Resolve）。
func isFiveProp(name string) bool {
	ref, ok := attrdef.Resolve(name)
	return ok && fiveSlotNames[ref.Def.Slot]
}

// X 某属性的 X 位（整型槽；没有推导也没有直写行的属性为 0）。五维自己的 X
// 位另走 BaseFive（0x0D 发基础位，裁决 Q9）——与这里的值相同。
func (p Panel) X(name string) int32 { return int32(p.snapshot.X(name)) }

// Add 某属性加成位的值：传 X 名给它的加成位（"MaxHP" → MaxHPAdd），传位名
// （StrAdd、MaxHPAdd、StiDefAdd…）给该位。包分量，多个来源相加——五维加成
// 位＝内功＋装备＋已激活经脉；资源四件＝运行内功的直接加成＋已激活经脉；
// 其余＝已激活经脉。宝物一类来源还没建模，接入时加一个来源即可。
func (p Panel) Add(name string) int32 {
	if isAddSlotName(name) {
		return int32(p.snapshot.Slot(name))
	}
	return int32(p.snapshot.Add(name))
}

// isAddSlotName 名字本身是不是某个 X 位的加成位（MaxHPAdd 是，StiDamageAdd
// 这种没有 X 位的名字不是——它是独立的点数槽）。
func isAddSlotName(name string) bool {
	if !strings.HasSuffix(name, "Add") {
		return false
	}
	_, ok := attrdef.Default().ByName(strings.TrimSuffix(name, "Add"))
	return ok
}

// Total 某属性的总量＝X 位＋加成位（战斗消费读这个）。
func (p Panel) Total(name string) int32 { return int32(p.snapshot.Total(name)) }

// Snapshot 面板背后的容器快照（宿主缓存、diff 推送用）。
func (p Panel) Snapshot() *attrspace.Snapshot { return p.snapshot }

// panelBase 白板：建号数值与装备直写。只有白板、没有来源贡献的槽也在快照
// 里（纯新号的 PhyDef、MaxParry）。
func panelBase(state *rolestate.RoleState) attrspace.Base {
	return func(visit func(string, float64)) {
		visit("Str", float64(state.Str))
		visit("Ing", float64(state.Ing))
		visit("Dex", float64(state.Dex))
		visit("Spi", float64(state.Spi))
		visit("Sta", float64(state.Sta))
		visit("MaxHP", float64(state.HP))
		visit("MaxMP", float64(state.MP))
		visit("MaxParry", float64(state.Parry)) // 招架上限：官服帧值 72 / 140 / 160 … 的推导规则没从样本里看出来（设计书 K20），仍是存档白板
		if equipItems.Load() == nil {
			// 装备目录缺席：外防回退「布衣族每件 +6」；有目录时外防由装备来源给（直列落 X 位）。
			visit("PhyDef", float64(EquipPhyDef(state)))
		}
		// 空手武器区间（官服初始号 0x0D：MinMeleeDamage=20 / MaxMeleeDamage=35）；穿武器后
		// 由装备来源叠直列与武器包。
		visit("MinMeleeDamage", 20)
		visit("MaxMeleeDamage", 35)
		for _, name := range ratioSlotNames {
			visit(name, 1) // 倍率槽基值 1.0（官服登录段帧值：五系 DamageMul、回复族 ResumeMul）；内功常驻 buff 的「伤害提升 x%」叠在这上面
		}
		for _, item := range speedWhiteBoard {
			visit(item.name, float64(item.value))
		}
	}
}

// speedWhiteBoard 速度族的 X 位常量（与 appearance.go 的 0x0D 物化帧同值，
// TestSpeedWhiteBoardMatchesAppearance 守两处一致）。进容器白板是为了给「移速
// -60%」这类取 X 位百分比的属性包行当基数（buff 等级层包 RunSpeedAdd,-60,1 →
// RunSpeed 3.9 × −60%＝−2.34，设计书 K27）。
var speedWhiteBoard = []struct {
	name  string
	value float32
}{
	{"JumpSpeed", 8.0}, {"MoveSpeed", 3.9}, {"WalkSpeed", 1.28}, {"RunSpeed", 3.9}, {"Gravity", 9.8},
	{"DriftSpeed", 7.5}, {"DriftJumpSpeed", 6.0}, {"SndJumpSpeed", 6.0}, {"ThdJumpSpeed", 6.0},
	{"AirRushSpeed", 15.0}, {"AirRushDist", 12.0}, {"LandRushSpeed", 25.0}, {"LandRushDist", 6.5},
	{"ClimbSpeed", 7.5}, {"GRushRange", 5.0}, {"ARushRange", 8.0}, {"WRushRange", 8.0},
}

// ratioSlotNames 协议表里的倍率槽（*Mul 族，值是比例小数、1 = 100%）。
var ratioSlotNames = func() (names []string) {
	attrdef.Default().Each(func(def *attrdef.Def) {
		if !def.Internal && def.Unit == attrdef.UnitRatio {
			names = append(names, def.Name)
		}
	})
	return names
}()

// giveFive 把一组五维加成分量交给容器（落在五维的加成位上）。
func giveFive(out *attrspace.Mutations, v fivedim.Values) {
	out.AddNamed("StrAdd", v[fivedim.Str])
	out.AddNamed("IngAdd", v[fivedim.Ing])
	out.AddNamed("DexAdd", v[fivedim.Dex])
	out.AddNamed("SpiAdd", v[fivedim.Spi])
	out.AddNamed("StaAdd", v[fivedim.Sta])
}

// fiveSlotNames 五维十个槽（X 与 XAdd）——经脉加成落在这些槽上的那一份不从
// jingmai.Bonus 取，见 PanelOf。
var fiveSlotNames = func() map[attrdef.Slot]bool {
	out := map[attrdef.Slot]bool{}
	for _, name := range fiveAddProps {
		if x, ok := attrdef.Default().ByName(strings.TrimSuffix(name, "Add")); ok {
			out[x.Slot] = true
		}
		if a, ok := attrdef.Default().ByName(name); ok {
			out[a.Slot] = true
		}
	}
	return out
}()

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

// fixedAddNames 登录帧固定下发的加成位（来源贡献到的其余属性另补，见
// extraPanelProps）。
var fixedAddNames = []string{
	"MeleePowerAdd", "ShotPowerAdd", "MagicPowerAdd", "PhyHitAdd", "MagicHitAdd", "DodgeAdd", "PhyVaAdd", "MagicVaAdd",
	"VaDefAdd", "MaxHPAdd", "MaxMPAdd", "MaxParryAdd", "MinMagicDefAdd",
}

// fixedXNames 登录整推固定位里、运行时会随装备 / buff 变的 X 位：外防、武器区间。
// 不论有没有来源贡献记录（装备目录缺席时外防走白板回落）都按值检查。
var fixedXNames = []string{"PhyDef", "MinMeleeDamage", "MaxMeleeDamage", "MinShotDamage", "MaxShotDamage"}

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

// isFixedPanelName 登录整推固定下发的面板位：五维基础位与加成位、推导位、固定加成位。
func isFixedPanelName(name string) bool {
	return isFiveAdd(name) || containsName(fiveBaseNames, name) ||
		containsName(fixedAddNames, name) || containsName(derivedNames, name)
}

// fiveBaseNames 五维基础位的属性名。
var fiveBaseNames = []string{"Str", "Sta", "Dex", "Ing", "Spi"}

// contributedNames 快照里各来源贡献到的协议位（协议表序去重）——内功常驻 buff 层
// 的移速 / 暴击伤害 / 伤害倍率、经脉加成到的四系防御 Add、装备直写……凡是不在
// 登录帧固定位里的，下发时另补（extraPanelProps / PanelDelta）。
func contributedNames(sn *attrspace.Snapshot) []string {
	return contributedNamesOf(sn, false)
}

// contributedNamesOf 同上；includeFixed＝连登录帧固定位里、但会随来源变的位也算上
// （运行时 diff 用：装备的外防 / 武器区间写在固定位的 X 位上，穿脱后要重推）。
func contributedNamesOf(sn *attrspace.Snapshot, includeFixed bool) []string {
	if sn == nil {
		return nil
	}
	set := map[string]bool{}
	for _, id := range sn.Sources() {
		sn.EachPart(id, func(def *attrdef.Def, _ float64) { set[def.Name] = true })
	}
	names := make([]string, 0, len(set))
	for name := range set {
		if !includeFixed && isFixedPanelName(name) {
			continue
		}
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool { return slotIndex(names[i]) < slotIndex(names[j]) })
	return names
}

// slotIndex 属性在官服协议表里的下标（解析不了排最后）。
func slotIndex(name string) int {
	def, ok := attrdef.Default().ByName(name)
	if !ok {
		return 1 << 30
	}
	return int(def.Slot)
}

// extraPanelProps 登录整推的补充位：来源贡献到、但本帧没有固定下发的面板位（内功
// 常驻 buff 层的移速 / 暴击伤害 / 伤害倍率、经脉加成到的四系防御 Add…），协议表
// 序。只推官服 0x10 推过的属性（attrdef.Pushable，裁决 #3）；其余只入快照。skip
// 是本帧已经发过的属性名（0x0D 有一串写死的速度加成位，那里已按快照取值）。
func extraPanelProps(p Panel, skip map[string]bool) []IndexedProperty {
	var props []IndexedProperty
	for _, name := range contributedNames(p.snapshot) {
		if skip[name] || !attrdef.Pushable(name) {
			continue
		}
		props = append(props, NamedProperty(name, ChangeProperty(name, p.snapshot.Slot(name))))
	}
	return props
}

// sentNames 一帧已发的属性名集合。
func sentNames(props []IndexedProperty) map[string]bool {
	set := make(map[string]bool, len(props))
	for _, prop := range props {
		set[prop.Name] = true
	}
	return set
}

// PanelChange 一个面板位的新值（运行时按 diff 推送用）。值按协议线型编码
// （hangeProperty）——移速、伤害倍率这些槽是 f32。
type PanelChange struct {
	Name  string
	Value float64
}

// ChangeProperty 按官服协议线型把一位的值包成属性项：byte / word / int32 / int64 /
// f32 / f64；线型不认识的按 int32。整型槽四舍五入。字节型的标志位（Cant* 一族）
// 下发 0 / 1：容器里是各来源之和，官服同时有两个来源时 CantParry（整数位）读到
// 2、其余字节位仍是 1（设计书 §2.7）。
func ChangeProperty(name string, v float64) PropertyValue {
	def, ok := attrdef.Default().ByName(name)
	if !ok {
		return Int32Value(int32(math.Round(v)))
	}
	switch def.TypeCode {
	case 1:
		if v > 1 {
			v = 1
		} else if v < 0 {
			v = 0
		}
		return ByteValue(byte(math.Round(v)))
	case 2:
		return WordValue(uint16(math.Round(v)))
	case 4:
		return Int64Value(int64(math.Round(v)))
	case 5:
		return Float32Value(float32(v))
	case 6:
		return Float64Value(v)
	}
	return Int32Value(int32(math.Round(v)))
}

// PanelDelta 两次快照之间变化的面板位，按登录整推的次序分两段：
//
//	adds     加成位——五维 Add、固定加成位（威力 / 命中 / 闪避 / 暴击值 / 封劲的
//	         Add、资源四件），以及来源贡献到的其余属性（前后两份快照里各来源的
//	         分量名取并集：内功常驻 buff 层、经脉、装备；加成归零的位也在这里）
//	derived  推导位——随五维总量变的 MaxHP / MaxMP、威力 / 命中 / 闪避 / 暴击值、
//	         VaDef / MinMagicDef（derivedNames）
//
// 只推标了 realtime 的属性（attrdef.Pushable：官服 0x10 推过的白名单，或数据根
// property_flags.xml 里的标志）。prev 为 nil＝客户端一无所知（没经过整推的会
// 话），非 0 的位全推。官服就是这么推的：运行内功后只推变化的位（取证文档
// §7.2）。
func PanelDelta(prev, cur *attrspace.Snapshot) (adds, derived []PanelChange) {
	adds, derived, _ = PanelDeltaDetail(prev, cur)
	return adds, derived
}

// PanelDeltaDetail 同 PanelDelta，另返回 skipped：加成位里「变了但没推」的属性
// 名（未标 realtime）——宿主据此提示哪些位要在标志文件里加行。
func PanelDeltaDetail(prev, cur *attrspace.Snapshot) (adds, derived []PanelChange, skipped []string) {
	if cur == nil {
		return nil, nil, nil
	}
	changed := func(name string) (PanelChange, bool) {
		after := cur.Slot(name)
		if prev == nil {
			return PanelChange{name, after}, after != 0 // 客户端一无所知：非 0 的位全推
		}
		return PanelChange{name, after}, prev.Slot(name) != after
	}
	seen := map[string]bool{}
	emit := func(name string) {
		if seen[name] {
			return
		}
		seen[name] = true
		v, ok := changed(name)
		if !ok {
			return
		}
		if !attrdef.Pushable(name) {
			skipped = append(skipped, name)
			return
		}
		adds = append(adds, v)
	}
	for _, name := range fiveAddProps[:] { // 五维加成位在前（与登录整推的加成位单帧族同序）
		emit(name)
	}
	for _, name := range fixedAddNames {
		emit(name)
	}
	for _, name := range fixedXNames {
		emit(name)
	}
	union := append(contributedNamesOf(prev, true), contributedNamesOf(cur, true)...) // 含固定位里的其它 X 位
	sort.Slice(union, func(i, j int) bool { return slotIndex(union[i]) < slotIndex(union[j]) })
	for _, name := range union {
		emit(name)
	}
	for _, name := range derivedNames {
		if v, ok := changed(name); ok {
			derived = append(derived, v)
		}
	}
	return adds, derived, skipped
}

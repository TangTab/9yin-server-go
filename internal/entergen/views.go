package entergen

// 视图簇生成器：View40 武学 / View43 内功 / View46 轻功容器 / 空容器族。
// View40 行集照官服列序与零省（大号 503 行逐列对数据，docs/combat/技能系统建模.md）；
// View43 对齐 b-line bookFrame；View46 对齐 grantStarterQingGong（官方 c.pcapng 逐位
// 走查定版；idx 全部按 2433 表名解析）。

import (
	"math"
	"strconv"
	"strings"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/fivedim"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

// 视图编号（b-line viewport 常量同源）。
const (
	ViewportSkill        = 40 // 武学技能容器
	ViewportNormalAttack = 41 // 基础普攻容器（zs_normal_00..14,16 一行一招）
	ViewportNeiGong      = 43 // 内功书容器
	ViewportXueWei       = 44 // 穴位
	ViewportJingMai      = 45 // 经脉
	ViewportQingGong     = 46 // 轻功容器
)

// 三数据视图的建视图容量（官服登录 0x15 帧实测：资料\初始账号登陆-完整
// 引导-女.pcapng 24.05s，`15 28 00 20 03` / `15 2b 00 00 02` / `15 2e 00
// 00 02`）。是容器上限而非登录行数——武学书使用（msg31）学会新招式要在
// 登录行集之后追加行，按行数建容量会越界。
const (
	skillViewCapacity        = 800
	normalAttackViewCapacity = 512 // 官服 CreateView v=41 cap=512（初始账号登陆-跳过引导-男 #2154）
	neiGongViewCapacity      = 512
	qingGongViewCapacity     = 512
)

func playerIdx(name string) uint16 { return clientdata.MustPlayerProperty(name).Index }

// SkillRowInfo 技能行的数据面：fssoloworld 按技能目录、wuxuebaseinfo、wuxuelevelinfo、
// 使用限制包与玩家当下状态算出（skillrows.go）。
type SkillRowInfo struct {
	Def       skilldata.Definition // 三层联查后的取值面（VarPropNo / 消耗 / 范围 / 冷却 / 流程包号…）
	Quality   int32                // wuxuebaseinfo nQuality
	WuXing    int32                // wuxuebaseinfo nWuXing（16 行与官服不符的留档见 skillrows.go）
	TotalFill int                  // wuxuelevelinfo 当前级一行的修炼度
	// HasTotalFill TotalFill 取到了表值（含 0——官服零省）。false＝数据面没有这一行，
	// 回落存档列 Total。
	HasTotalFill bool
	CurFill      int  // 本层已积修炼度（存档行 Fill：易筋丹 / 凤血丹灌注写；没有为 0）
	Usable       bool // 使用限制包成立（CanUse）
}

// SkillRowSource 技能行数据面来源：按玩家状态与存档行给这一行此刻的数据；false＝目录里
// 没有这个技能（行只有存档列与固定列）。SetSkillRowSource 由 fssoloworld 登记；没登记时
// CanUse 按可用（此前每行恒带 CanUse=1 的口径）。
type SkillRowSource func(state rolestate.RoleState, skill rolestate.StarterSkill) (SkillRowInfo, bool)

var (
	skillRowMu     sync.Mutex
	skillRowSource SkillRowSource
)

// SetSkillRowSource 登记技能行数据面来源（nil 撤销）。
func SetSkillRowSource(source SkillRowSource) {
	skillRowMu.Lock()
	skillRowSource = source
	skillRowMu.Unlock()
}

func skillRowInfoOf(state rolestate.RoleState, skill rolestate.StarterSkill) SkillRowInfo {
	skillRowMu.Lock()
	source := skillRowSource
	skillRowMu.Unlock()
	if source == nil {
		return SkillRowInfo{Usable: true}
	}
	info, ok := source(state, skill)
	info.Usable = info.Usable || !ok
	return info
}

// skillViewRow View40 单行属性集——官服列序与零省（大号 503 行＋新号 31 行逐列对数据定版，
// docs/combat/技能系统建模.md §一）：
//
//	ItemType → ConfigID → [CanUse] → StaticData → [UseLimit] → Level → VarPropNo →
//	[PauseTime] → [BreakPackage] → [MaxLevel] → [CurFillValue] → [TotalFillValue] →
//	[Quality] → [WuXing] → [消耗族 AConsumeHP/MP/QGP/SP、PConsumeHP/MP/QGP、
//	ConsumeItemCount、ConsumeFaculty] → [TargetShapePara1/2] → [HitShapePara1/2] →
//	[CoolDownTime] → HPHealMul=1 → MPHealMul=1 → 五个 DamageMul=1 → [Flow] →
//	[PrepareTime / HitTime / LeadTime / LeadSepTime]
//
// 方括号的列非零才带。CanUse 可用才带、MaxLevel 总带，但这两列只有登录 / 切图重入的整推行
// 里有（login=true）——学会簇的追加行两列都不带，随后另发 MaxLevel / CanUse 单属性帧（官服
// 新号抓包 #2445 / #2446）。数据面没有登记时只有存档列与固定列（存档的 TotalFillValue /
// PauseTime 照发）。倍率列恒 1.0 是基值，加成走 SkillParamFrames。
func skillViewRow(state rolestate.RoleState, skill rolestate.StarterSkill, login bool) []ViewProperty {
	return skillRowProps(state, skill, login, login)
}

// skillRowProps 技能行属性集（skillViewRow 的通用形）：canUse＝行内带 CanUse（可用才带）、
// maxLevel＝行内带 MaxLevel 列。View41 普控行是同一张行定义但不带 MaxLevel 列（官服
// zs_normal_00 行：ItemType → ConfigID → CanUse → StaticData → Level → …，无 MaxLevel）。
func skillRowProps(state rolestate.RoleState, skill rolestate.StarterSkill, canUse, maxLevel bool) []ViewProperty {
	info := skillRowInfoOf(state, skill)
	def := info.Def
	var props []ViewProperty
	add := func(name string, value PropertyValue) {
		props = append(props, ViewProperty{playerIdx(name), value})
	}
	addInt := func(name string, v int) {
		if v != 0 {
			add(name, Int32Value(int32(v)))
		}
	}
	addByte := func(name string, v int) {
		if v != 0 {
			add(name, ByteValue(byte(clampU8(v))))
		}
	}
	addFloat := func(name string, v float64) {
		if v != 0 {
			add(name, Float32Value(float32(v)))
		}
	}
	level := skill.Level
	if level <= 0 {
		level = 1
	}
	add("ItemType", Int32Value(int32(firstNonZero(skill.ItemType, def.ItemType))))
	add("ConfigID", StringValue(skill.ConfigID))
	if canUse && info.Usable {
		add("CanUse", ByteValue(1))
	}
	add("StaticData", Int32Value(int32(firstNonZero(skill.StaticData, def.StaticData))))
	addInt("UseLimit", def.UseLimit)
	add("Level", ByteValue(byte(clampU8(level))))
	addInt("VarPropNo", def.VarPropNo)
	addInt("PauseTime", firstNonZero(def.PauseTimeMS, int(skill.PauseTime)))
	addInt("BreakPackage", def.BreakPack)
	if maxLevel {
		add("MaxLevel", Int32Value(int32(skill.MaxLevel)))
	}
	addInt("CurFillValue", info.CurFill)
	total := skill.Total
	if info.HasTotalFill {
		total = info.TotalFill // 表里是 0 也按 0（零省），不回落存档
	}
	addInt("TotalFillValue", total)
	addByte("Quality", int(info.Quality))
	addInt("WuXing", int(info.WuXing))
	addInt("AConsumeHP", def.Consume.HP)
	addInt("AConsumeMP", def.Consume.MP)
	addInt("AConsumeQGP", def.Consume.QingGong)
	addInt("AConsumeSP", def.Consume.SP)
	addByte("PConsumeHP", int(def.Consume.PercentHP))
	addByte("PConsumeMP", int(def.Consume.PercentMP))
	addByte("PConsumeQGP", def.Consume.PercentQGP)
	addInt("ConsumeItemCount", def.Consume.ItemCount)
	addInt("ConsumeFaculty", def.Consume.Faculty)
	addFloat("TargetShapePara1", def.TargetShape.Para1)
	addFloat("TargetShapePara2", def.TargetShape.Para2)
	addFloat("HitShapePara1", def.HitShape.Para1)
	addFloat("HitShapePara2", def.HitShape.Para2)
	addInt("CoolDownTime", def.CoolDownMS)
	add("HPHealMul", Float32Value(1))
	add("MPHealMul", Float32Value(1))
	for _, name := range []string{"PhyDamageMul", "StiDamageMul", "JujDamageMul", "NegDamageMul", "MasDamageMul"} {
		add(name, Float32Value(1))
	}
	addInt("Flow", def.FlowNo)
	addInt("PrepareTime", def.Flow.PrepareTimeMS)
	addInt("HitTime", def.Flow.HitTimeMS)
	addInt("LeadTime", def.Flow.LeadTimeMS)
	addInt("LeadSepTime", def.Flow.LeadSepTimeMS)
	return props
}

// firstNonZero 取第一个非零值（数据面的值优先，没有数据面时回落存档列）。
func firstNonZero(values ...int) int {
	for _, v := range values {
		if v != 0 {
			return v
		}
	}
	return 0
}

// SkillViewFrames View40：建视图 + 每技能一行（登录 / 切图重入的整推行，MaxLevel / CanUse
// 是行内的列）+ 卡牌技能预留段（cardframes.go，宿主登记取面后才有）。
func SkillViewFrames(state rolestate.RoleState) ([][]byte, error) {
	frames := [][]byte{mustCreateView(ViewportSkill, skillViewCapacity)}
	for index, skill := range state.Skills {
		frame, err := ViewAddFrame(ViewportSkill, uint16(index+1), skillViewRow(state, skill, true))
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	card, err := CardSkillViewRowsFor(state)
	if err != nil {
		return nil, err
	}
	return append(frames, card...), nil
}

// SkillRowFrame View40 追加一行（行号 = 在 roleState.Skills 里的 0 基下标 + 1；武学书
// 使用学会新招式时在登录行集之后追加——官服抓包 m31 #1 `0x18 view=40 idx=8` 同形；行内
// 不带 MaxLevel / CanUse，随后另发这两个单属性帧）。
func SkillRowFrame(state rolestate.RoleState, index int, skill rolestate.StarterSkill) ([]byte, error) {
	return ViewAddFrame(ViewportSkill, uint16(index+1), skillViewRow(state, skill, false))
}

// ---- View41 基础普攻容器 ----
//
// 客户端引擎按玩家对象的 ActionSet 挑普攻（fxgamelogic GetNormalAttackSkillID：取
// 动作集数字 n，0..8 → zs_normal_0n、22..30 → zs_normal_(n-13)，空串 / 其它回落
// zs_normal_00），再在本容器里找这一行；行不在、或 CanUse 不为 1 就没有普攻。官服
// 行集（初始账号登陆-跳过引导-男：CreateView v=41 cap=512，idx 1..16）：
//
//	zs_normal_00 .. zs_normal_14, zs_normal_16（没有 15）；ItemType=1000；zs_normal_00
//	恒 CanUse=1，其余 UseLimit 1..8 / 554..557 / 570 / 589 / 637（持对应兵器才可用），
//	行里不带 MaxLevel。
//
// 换武器时官服另推：View40 受限招式 CanUse → 本容器对应行 CanUse → 玩家 ActionSet
//（单属性帧）→ Weapon（资料\建号-05-轻功2.pcapng #894..#904；脱下 #7148..#7158 同形，
// ActionSet 推空串＝空手）。

// NormalAttackRowSource 普攻容器的数据面：按玩家状态给行集（ConfigID，官服 idx 1..16 的序；
// 目录里没有的招式不列）。nil＝没有数据面，只建空容器。SetNormalAttackRowSource 由
// fssoloworld 登记。每行的列（含 CanUse）走 View40 同一张技能行数据面。
type NormalAttackRowSource func(state rolestate.RoleState) []string

var (
	normalAttackMu     sync.Mutex
	normalAttackSource NormalAttackRowSource
)

// SetNormalAttackRowSource 登记普攻容器数据面（nil 撤销）。
func SetNormalAttackRowSource(source NormalAttackRowSource) {
	normalAttackMu.Lock()
	normalAttackSource = source
	normalAttackMu.Unlock()
}

func normalAttackRows(state rolestate.RoleState) []string {
	normalAttackMu.Lock()
	source := normalAttackSource
	normalAttackMu.Unlock()
	if source == nil {
		return nil
	}
	return source(state)
}

// normalAttackSkillRow 普攻一行：存档列全空（StaticData 取目录的——建号集里的 15 是旧版
// 编号，客户端静态表 zs_normal_00 在 13），行定义与 View40 同一张，只是不带 MaxLevel。
func normalAttackSkillRow(state rolestate.RoleState, configID string) []ViewProperty {
	return skillRowProps(state, rolestate.StarterSkill{ConfigID: configID, Level: 1}, true, false)
}

// NormalAttackViewFrames View41：建视图 + 每个普攻一行（登录 / 切图重入的整推行，
// CanUse 是行内的列）。没有数据面只有建视图帧。
func NormalAttackViewFrames(state rolestate.RoleState) ([][]byte, error) {
	frames := [][]byte{mustCreateView(ViewportNormalAttack, normalAttackViewCapacity)}
	for index, configID := range normalAttackRows(state) {
		if configID == "" {
			continue
		}
		frame, err := ViewAddFrame(ViewportNormalAttack, uint16(index+1), normalAttackSkillRow(state, configID))
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	return frames, nil
}

// NormalAttackRowCanUseFrame View41 某一行的 CanUse 单属性帧（官服 #902：0x10 x=1 obj=41
// idx=2 CanUse=1；#7156 同行 CanUse=0）。
func NormalAttackRowCanUseFrame(row int, usable bool) ([]byte, error) {
	value := byte(0)
	if usable {
		value = 1
	}
	return ObjectPropertyFrame(uint32(ViewportNormalAttack), uint32(row), 1,
		[]IndexedProperty{NamedProperty("CanUse", ByteValue(value))})
}

// SkillParam View40 技能行一个参数的当前值：Row＝行号（1 基，同 SkillRowFrame），
// Param＝<系>DamageMul / <系>DamageAdd，Value＝当前值（倍率槽含基值 1，每击不含基值 0）。
type SkillParam struct {
	Row   int
	Param string
	Value float64
}

// SkillParamFrames View40 技能行的参数单属性帧：每个参数一帧 0x10 [View40, 行]。官服
// 就绪簇在视图行集之后、玩家对象属性帧之前整批下发，按行号升序，只发有加成的参数
// （A-登陆 19.203 #1835..#1843 共 9 帧：27 / 366 行 PhyDamageMul=1.1，221 / 225 / 226 /
// 227 行 StiDamageAdd 130 / 77 / 59 / 114，159 / 162 / 163 行 JujDamageAdd 35 / 16 / 4
// ——七行每击与异宝 skillstore [519..522] / [291 / 293 / 295] 的掷值一一对应）。行集
// （0x18）自带的 <系>DamageMul=1.0 等列是基值，加成只走这种帧。次序由调用方给。
// skillParamPropertyValue 技能行单属性帧的值编码：Byte 型百分比消耗列（PConsumeHP/MP/QGP）
// 取 0..255，不走面板布尔标志位的 [0,1] 钳制；其余类型沿用 ChangeProperty。
func skillParamPropertyValue(name string, v float64) PropertyValue {
	if entry, ok := clientdata.PlayerProperty(name); ok && entry.Type == clientdata.WireByte {
		return ByteValue(byte(clampU8(int(math.Round(v)))))
	}
	return ChangeProperty(name, v)
}

func SkillParamFrames(params []SkillParam) ([][]byte, error) {
	frames := make([][]byte, 0, len(params))
	for _, p := range params {
		frame, err := ObjectPropertyFrame(uint32(ViewportSkill), uint32(p.Row), 1,
			[]IndexedProperty{NamedProperty(p.Param, skillParamPropertyValue(p.Param, p.Value))})
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	return frames, nil
}

// bookViewRow View43 书行（b-line bookFrame：ConfigID/ItemType/Level/
// StaticData/MaxLevel/进度族/Power 族 + varprop 档号/档点数/五维 Add/buff）。
func bookViewRow(book rolestate.NeiGongBook) []ViewProperty {
	props := []ViewProperty{
		{playerIdx("ConfigID"), StringValue(book.ConfigID)},
		{playerIdx("ItemType"), Int32Value(int32(book.ItemType))},
		{playerIdx("Level"), ByteValue(byte(clampU8(book.Level)))},
		{playerIdx("StaticData"), Int32Value(int32(book.StaticData))},
		{playerIdx("MaxLevel"), Int32Value(int32(book.MaxLevel))},
		{playerIdx("CurFillValue"), Int32Value(0)},
		{playerIdx("TotalFillValue"), Int32Value(int32(book.Total))},
		{playerIdx("PowerValue"), Int32Value(int32(book.Power))},
		{playerIdx("MaxPowerValue"), Int32Value(int32(book.MaxPower))},
		// 五行真值（官服 ng_jh_001 行=6 阴柔；0=未取——内修面板按书行
		// QueryProp("WuXing") 本地化 ui_wuxue_prop_N，0 值查表失败显示原码）。
		{playerIdx("WuXing"), Int32Value(int32(book.WuXing))},
	}
	// varprop 档族（StarterSet 建号档已带五维 Add/buff——无目录时的
	// 官方形状来源）。
	school := book.ConfigID
	for i := len(school) - 1; i >= 0; i-- {
		if school[i] == '_' {
			school = school[:i]
			break
		}
	}
	// 档号与档点数取随目录补进书档的值（refreshNeiGongBooks / 升层）——
	// NeiGongLevel 是实力点数轴、≠书层数（唐门一内 1 层＝7 分；客户端引擎
	// 按书行取 max 当实力点数，2433 bookFrame 同口径）。没补过（无目录的
	// 建号档）保持原形状：档号 0、NeiGongLevel 回落层数（坐忘功点数＝层数，
	// 官服建号行同值）。
	varPropNo, neiGongLevel := int32(book.VarPropNo), int32(book.NeiGongLevel)
	if neiGongLevel == 0 {
		neiGongLevel = int32(book.Level)
	}
	props = append(props,
		ViewProperty{playerIdx("School"), StringValue(school)},
		ViewProperty{playerIdx("VarPropNo"), Int32Value(varPropNo)},
		ViewProperty{playerIdx("NeiGongLevel"), Int32Value(neiGongLevel)},
		ViewProperty{playerIdx("StrAdd"), Int32Value(int32(book.StrAdd))},
		ViewProperty{playerIdx("StaAdd"), Int32Value(int32(book.StaAdd))},
		ViewProperty{playerIdx("DexAdd"), Int32Value(int32(book.DexAdd))},
		ViewProperty{playerIdx("IngAdd"), Int32Value(int32(book.IngAdd))},
		ViewProperty{playerIdx("SpiAdd"), Int32Value(int32(book.SpiAdd))},
	)
	if book.BuffID != "" {
		props = append(props,
			ViewProperty{playerIdx("BufferID"), StringValue(book.BuffID)},
			ViewProperty{playerIdx("BufferLevel"), Int32Value(int32(book.BuffLevel))},
		)
	}
	props = append(props, ViewProperty{playerIdx("Quality"), ByteValue(1)})
	return props
}

// NeiGongViewFrames View43：建视图 + 每书一行。
func NeiGongViewFrames(state rolestate.RoleState) ([][]byte, error) {
	frames := [][]byte{mustCreateView(ViewportNeiGong, neiGongViewCapacity)}
	for index, book := range state.NeiGong {
		frame, err := ViewAddFrame(ViewportNeiGong, uint16(index+1), bookViewRow(book))
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	return frames, nil
}

// NeiGongRowFrame View43 追加一行（行号 = 在 roleState.NeiGong 里的
// 0 基下标 + 1；再战江湖学坐忘功在登录行集之后追加——官服建号-04
// 26.748s #455 `0x18 view=43 idx=1` 同形）。
func NeiGongRowFrame(index int, book rolestate.NeiGongBook) ([]byte, error) {
	return ViewAddFrame(ViewportNeiGong, uint16(index+1), bookViewRow(book))
}

// jingMaiViewCapacity 经脉容器容量（官服登录建视图帧实测 32——原
// emptyContainerViews {45,32} 同值，容器改由 JingMaiViewFrames 建）。
const jingMaiViewCapacity = 32

// jingmaiMaxLevelCeiling 经脉档号的等级位上限（VarPropNo = 100000 ＋ 经脉号×
// 1000 ＋ 等级，等级占三位）；探测最高档从这里往下。
const jingmaiMaxLevelCeiling int32 = 999

// jingMaiMaxLevelFallback 取不到数据上限时的 MaxLevel 帧值——未突破的玩法
// 上限口径（裁决 Q4）：经脉档目录没登记、经脉号为 0、或该脉在数据里没有档。
const jingMaiMaxLevelFallback int32 = 180

// JingMaiMaxLevelSpecial 特殊经脉项：ConfigID → View45 行的 MaxLevel 帧值，
// 优先于数据上限。预留：玩法上要给某一条经脉单独定上限（让它用 216 / 225
// 这两个高等级上限，或压回 180）时在这里登记一行，不动数据表；没登记的经脉
// 按 jingmai_varprop 里该脉的最高档发。
var JingMaiMaxLevelSpecial = map[string]int32{}

// JingMaiMaxLevelOf 某脉 View45 行的 MaxLevel 帧值（裁决 Q10，官服建号-04
// 逐帧：十二正经 216、丹田与两条隐脉 180）：特殊经脉项 > 数据上限（该脉在
// jingmai_varprop 里的最高档——35 脉实测三档：正经 / 逆脉 / 经筋 216、阴跷 /
// 阳跷 225、阴维 / 阳维 / 冲 / 带 / 丹田 / 两条隐脉 180）> 缺省 180。这一帧是
// 上界，玩法上此刻能升到多少由客户端按穴位条件评估（裁决 Q4）。
func JingMaiMaxLevelOf(m rolestate.Meridian) int32 {
	if v, ok := JingMaiMaxLevelSpecial[m.ConfigID]; ok && v > 0 {
		return v
	}
	staticData := int32(m.StaticData)
	if staticData <= 0 && m.VarPropNo > 100000 {
		staticData = int32((m.VarPropNo - 100000) / 1000)
	}
	if v, ok := jingMaiDataMaxLevel(staticData); ok {
		return v
	}
	return jingMaiMaxLevelFallback
}

// jingMaiDataMaxLevel 数据上限：经脉档目录里该脉的最高档。目录没登记（nil）
// 或该脉没有档返回 false。
func jingMaiDataMaxLevel(staticData int32) (int32, bool) {
	if staticData <= 0 {
		return 0, false
	}
	cat := fivedim.Default()
	for level := jingmaiMaxLevelCeiling; level >= 1; level-- {
		if _, ok := cat.LevelOf(staticData, level); ok {
			return level, true
		}
	}
	return 0, false
}

// jingMaiViewRow View45 单行属性集——开通形（官服建号-04 引导簇 0x18 行照抄：
// ConfigID/ItemType 恒 1003/VarPropNo/StaticData/Level/TotalFillValue；前十三脉
// 另带 Quality/WuXing——零值省列即官服末三脉形状）。开通后由 JingMaiMaxLevelFrame
// 另发一帧 MaxLevel。登录 / 切图重入的整推行用 jingMaiLoginViewRow——
// 那一形 MaxLevel 是行内的一列。
func jingMaiViewRow(m rolestate.Meridian) []ViewProperty {
	return jingMaiViewProps(m, false)
}

// jingMaiLoginViewRow View45 登录 / 切图重入的整推行：与开通形同一组列，只多
// MaxLevel 一列，位置在 Level 之后（官服两份登录抓包逐帧同形——A-初始账号登陆
// 1.481 #173..#187、A-登陆 19.119 #733..#772）：
//
//	ConfigID → ItemType → VarPropNo → StaticData → Level
//	→ [BufferID → [BufferCondition] → [BufferLevel]] → MaxLevel
//	→ [CurFillValue] → TotalFillValue → [Quality] → [WuXing]
//
// 方括号里的经脉 buff 三列 2026-12-04 才接（证据边界见 jingMaiViewProps）；
// 官服新号登录行（16 脉 1 周天）没有这几列。
//
// 客户端的「周天 X/Y」与满级判定都从这一列起算（form_wuxue_util.lua
// get_maxlevel_by_conditions：QueryProp("MaxLevel") ≤ 0 直接回 0；
// check_wuxue_is_maxlevel：Level >= MaxLevel 即满级）。登录行缺它，重登 / 切图后
// 每条经脉都显示满级、修炼按钮禁用（2026-12-02 定案：此前登录行沿用开通形、
// 又没有开通后那一帧）。
func jingMaiLoginViewRow(m rolestate.Meridian) []ViewProperty {
	return jingMaiViewProps(m, true)
}

// jingMaiViewProps View45 行属性集（两形共用）。CurFillValue 的列位按官服登录行
// 的 Level → MaxLevel → CurFillValue → TotalFillValue；开通形只在刚开通时发（进度
// 恒 0、零省），不受影响。
func jingMaiViewProps(m rolestate.Meridian, withMaxLevel bool) []ViewProperty {
	level := m.Level
	if level <= 0 {
		level = 1
	}
	props := []ViewProperty{
		{playerIdx("ConfigID"), StringValue(m.ConfigID)},
		{playerIdx("ItemType"), Int32Value(1003)},
		{playerIdx("VarPropNo"), Int32Value(int32(m.VarPropNo))},
		{playerIdx("StaticData"), Int32Value(int32(m.StaticData))},
		{playerIdx("Level"), ByteValue(byte(clampU8(level)))},
	}
	if withMaxLevel {
		// 经脉 buff 三列（BufferCondition / BufferLevel 零省）插在 Level 与
		// MaxLevel 之间。直接帧证据只有逆脉行（属性系统取证 §7.1：Level=216
		// BufferID=… BufferCondition=… BufferLevel=1 MaxLevel=216）；阴维 / 冲脉 /
		// 阳维行按同一规则（档行带 BufferID 即下发）推定，没有帧样本。该层没带
		// BufferID 的行整组省略；开通形无样本，不带。
		if m.BufferID != "" {
			props = append(props, ViewProperty{playerIdx("BufferID"), StringValue(m.BufferID)})
			if cond, err := strconv.Atoi(strings.TrimSpace(m.BufferCondition)); err == nil && cond > 0 {
				props = append(props, ViewProperty{playerIdx("BufferCondition"), Int32Value(int32(cond))})
			}
			if m.BufferLevel > 0 {
				props = append(props, ViewProperty{playerIdx("BufferLevel"), Int32Value(m.BufferLevel)})
			}
		}
		props = append(props, ViewProperty{playerIdx("MaxLevel"), Int32Value(JingMaiMaxLevelOf(m))})
	}
	if m.Fill > 0 { // 当前周天已积真气（修炼中才有；官服进度帧同属性）
		props = append(props, ViewProperty{playerIdx("CurFillValue"), Int32Value(int32(m.Fill))})
	}
	props = append(props, ViewProperty{playerIdx("TotalFillValue"), Int32Value(int32(m.Total))})
	if m.Quality > 0 {
		props = append(props, ViewProperty{playerIdx("Quality"), ByteValue(byte(clampU8(m.Quality)))})
	}
	if m.WuXing > 0 {
		props = append(props, ViewProperty{playerIdx("WuXing"), Int32Value(int32(m.WuXing))})
	}
	return props
}

// JingMaiRowFrame View45 追加一行（行号 = 在 roleState.JingMai 里的
// 0 基下标 + 1）。
func JingMaiRowFrame(index int, m rolestate.Meridian) ([]byte, error) {
	return ViewAddFrame(ViewportJingMai, uint16(index+1), jingMaiViewRow(m))
}

// JingMaiMaxLevelFrame 0x10 [View45, 行] MaxLevel（官服每脉行后随发，值按脉
// 取上限 JingMaiMaxLevelOf；itemuse.go 技能行 MaxLevel 同形）。
func JingMaiMaxLevelFrame(index int, m rolestate.Meridian) ([]byte, error) {
	return ObjectPropertyFrame(uint32(ViewportJingMai), uint32(index+1), 1,
		[]IndexedProperty{NamedProperty("MaxLevel", Int32Value(JingMaiMaxLevelOf(m)))})
}

// JingMaiOpenedFrames 一条经脉开通的帧簇（官服建号-04 再战江湖簇里每脉的
// 形状，#468..#679）：View45 追加行 → 0x10 [View45, 行] MaxLevel →（notice）
// m98 [860] → m141 [id,"JingMai"] → m1 [2,"8303",id]。m98 860 是功能开启
// 提示，属引导解锁经脉功能那一刻（guideOpenMeridians 传 true）；引导之外的
// 开通（触发器行为 jingmai open，fssoloworld/trigger.go）传 false——功能已
// 开，再弹一次提示没有官服依据。index＝该脉在 roleState.JingMai 里的 0 基下标。
func JingMaiOpenedFrames(index int, m rolestate.Meridian, notice bool) ([][]byte, error) {
	builders := []func() ([]byte, error){
		func() ([]byte, error) { return JingMaiRowFrame(index, m) },
		func() ([]byte, error) { return JingMaiMaxLevelFrame(index, m) },
	}
	if notice {
		builders = append(builders, func() ([]byte, error) {
			return CustomMessageFrame(98, CustomInt(860))
		})
	}
	builders = append(builders,
		func() ([]byte, error) {
			return CustomMessageFrame(141, CustomString(m.ConfigID), CustomString("JingMai"))
		},
		func() ([]byte, error) {
			return CustomMessageFrame(1, CustomInt(2), CustomString("8303"), CustomString(m.ConfigID))
		})
	return buildFrames(builders...)
}

// JingMaiViewFrames View45：建视图 + 每脉一行（登录/切图重入整推——
// 0x0C 清场后随 View40/43/46 族一起重建）。行用登录形：MaxLevel 是行内的一列
// （官服登录簇逐帧；开通形另跟单帧，这里不补）。
func JingMaiViewFrames(state rolestate.RoleState) ([][]byte, error) {
	frames := [][]byte{mustCreateView(ViewportJingMai, jingMaiViewCapacity)}
	for index, m := range state.JingMai {
		frame, err := ViewAddFrame(ViewportJingMai, uint16(index+1), jingMaiLoginViewRow(m))
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	return frames, nil
}

// QingGongViewFrames View46 轻功容器：建视图（官服 #2066 cap=512）+ 每个已学实例一行
// （行号 1 起、序＝QingGongSkills；行形见 qinggongframes.go qingGongRowProps——目录
// 数据面登记后是官服列序＋本层进度，未登记保持旧 ConfigID 单列形）。
func QingGongViewFrames(state rolestate.RoleState) ([][]byte, error) {
	frames := [][]byte{mustCreateView(ViewportQingGong, qingGongViewCapacity)}
	for index, id := range state.QingGongSkills {
		frame, err := QingGongRowFrame(index+1, state, id)
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	return frames, nil
}

// emptyContainerViews 官方登录簇的空容器视图（初始账号 30 视图集减
// 40/41/43/44/45/46 数据视图与背包视图族——41 普攻容器由 NormalAttackViewFrames
// 建、44 穴位建号态为空容器；45 经脉容器改由 JingMaiViewFrames 建（行集随开脉状态），
// 背包族见 BagViewCreateFrames）。
var emptyContainerViews = []struct {
	ID  uint16
	Cap uint16
}{
	{165, 6}, {128, 5}, {47, 32}, {48, 32}, {44, 128},
	{170, 8}, {64, 32}, {159, 16},
}

// 背包视图族容量（官服初始账号登陆-完整引导-女.pcapng 8032 线
// #1232/#1347..#1381 定版）：8 主页（4 分类页 + 4 时装镜像页）cap=90 且
// 携 BaseCap=18——客户端按基础容量渲染页格行数（3 行×6 格），缺发该
// 属性时除装备页外其余页行数萎缩（2026-11-27 真机：装备 3 行、其余 1 行）；
// 8 扩展页 cap=2；纸娃娃 View1 cap=52。
const (
	bagMainViewCapacity = 90
	bagExtViewCapacity  = 2
	bagViewBaseCap      = 18
	dollViewCapacity    = 52
)

// bagMainViews / bagExtViews 背包主页与扩展页（官服建视图序：纸娃娃 →
// 镜像族 → 分类页 → 扩展页；扩展页 3/122/124/126 与镜像扩展页
// 175/177/179/181 是扩容锚点行容器，见 2433 线 bagExtPages）。
var (
	bagMainViews = []uint16{174, 176, 178, 180, 2, 121, 123, 125}
	bagExtViews  = []uint16{175, 177, 179, 181, 3, 122, 124, 126}
)

// BagViewCreateFrames 背包视图族建视图帧（17 视图；行推送前建好——
// 官服登录簇序）。
func BagViewCreateFrames() ([][]byte, error) {
	frames := make([][]byte, 0, 1+len(bagMainViews)+len(bagExtViews))
	doll, err := CreateViewFrame(equipDollView, dollViewCapacity, nil)
	if err != nil {
		return nil, err
	}
	frames = append(frames, doll)
	baseCap := []ViewProperty{{playerIdx("BaseCap"), Int32Value(bagViewBaseCap)}}
	for _, viewID := range bagMainViews {
		frame, err := CreateViewFrame(viewID, bagMainViewCapacity, baseCap)
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	for _, viewID := range bagExtViews {
		frame, err := CreateViewFrame(viewID, bagExtViewCapacity, nil)
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	return frames, nil
}

// EmptyViewFrames 空容器视图族（7B 建视图帧；背包族之外）。
func EmptyViewFrames() ([][]byte, error) {
	frames := make([][]byte, 0, len(emptyContainerViews))
	for _, v := range emptyContainerViews {
		frame, err := CreateViewFrame(v.ID, v.Cap, nil)
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	return frames, nil
}

func mustCreateView(viewID, capacity uint16) []byte {
	frame, err := CreateViewFrame(viewID, capacity, nil)
	if err != nil {
		panic(err)
	}
	return frame
}

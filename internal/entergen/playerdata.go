package entergen

// 0x10 人物数据大批（登录全量面板——b-line loginVitalUpdate 定版移植）。
//
// 源：2433 线 52626 会话 s2c #27（0x10 len=1299/n=160 属性，0x0D→0x1F
// 之后、物理流单帧族之前）；生成器蓝本 = 9yin-server-go-2433
// cmd/protocol-probe player_actor.go stateProperties + loginVitalUpdate
//（Java PlayerActor.stateProperties 同位：头部 vitals → 门派 → BufferInfo
// 槽 → motion → 轻功参数 → progress 内功域/五维/攻防面板 → 经脉 8 件套
// → 尾追 MaxSP 一次声明）。
//
// 关键口径（b-line 注释定版；战斗面板数值已改官服两位口径）：
//   - 战斗面板两位取统一面板（panel.go）：X 位＝白板＋五维推导，XAdd 位＝包
//     分量。b-line 建号表那层白板（威力 80 / 命中 50 / 闪避 35 / 暴击值 16、
//     外防 60、四系内防 50）官服帧里不成立，2026-11-29 真机裁决后已删；
//   - MaxSP(580) 只由此登录全量批携带一次，官方全程零下发 MaxSPAdd(583)
//     ——加成折进 580（值 = RageCap：基础 50 + 运行内功档位加成，ragecap.go）；
//     把上限塞进 0x0D 归档或周期批会让客户端进世界崩溃；
//   - *UpSpeedAdd 位是五维分数系数分量（round(0.07·Sta)/round(0.2·Spi)，
//     12173/55866 抓包），*UpSpeed 基础位 = ceil(总上限/10)；
//   - 格挡族登录补位：CantParry=0/ParryRatio=100/ParryType=0/
//     ParryUpSpeed=4（官方首帧 0x10 同拍必发，之后不再重推）；
//   - ParryValue@475 = MaxParry + MaxParryAdd 推导和（抓包 116/157 吻合）；
//   - ModifySkillLockTime 官方口径 200（Java PlayerActor #2014 反汇编）。
//
// 建号数据源：rolestate 白板五维/资源 + StarterSet 首本书 ng_wd_001
// varprop 加成（与 AppearanceFrame/CombatAttributeFrames 同一推法）。

import (
	"fmt"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// vitalBook 解析当前运行内功（RunningBook：CurNeiGong 匹配，缺席回退首本，
// 没有书＝零书）。
func vitalBook(ctx Context) rolestate.NeiGongBook {
	return RunningBook(ctx.State)
}

// wuXingWithBookFallback CurNeiGongWuXing 取值：目录合成值优先，缺行
// （0）回退运行书行 WuXing（官服 ng_jh_001=6 阴柔——面板本地化
// ui_wuxue_prop_N，0 值查表失败显示原码）。
func wuXingWithBookFallback(catalogValue int32, bookWuXing int) int32 {
	if catalogValue != 0 {
		return catalogValue
	}
	return int32(bookWuXing)
}

// playerVitalBatchProps 登录全量人物数据批的属性表（n≈150+）。帧编码与宿主
// 的面板视图（NumericPanel）共用这一张表。
func playerVitalBatchProps(ctx Context) []IndexedProperty {
	state := ctx.State
	book := vitalBook(ctx)
	bookCurNeiGong := state.CurNeiGong
	if bookCurNeiGong == "" {
		bookCurNeiGong = book.ConfigID
	}

	// 战斗面板两位取统一面板（panel.go）：五维基础位在 0x0D（BaseFive），本批只
	// 推加成位（内功 + 装备 + 已激活经脉）；威力 / 命中 / 闪避 / 暴击值、VaDef /
	// MinMagicDef、MaxHP / MaxMP 的 X 位＝白板＋五维推导，XAdd 位＝包分量。
	panel := PanelOf(state, book)
	x := func(name string) IndexedProperty { return ap(name, Int32Value(panel.X(name))) }
	xadd := func(name string) IndexedProperty { return ap(name, Int32Value(panel.Add(name))) }
	// 加成位按快照取值、按协议线型编码（速度类的 Add 是 f32 槽；内功常驻 buff 层
	// 的移速落在这里，没有来源贡献时为 0）。
	panelSlot := func(name string) PropertyValue { return ChangeProperty(name, panel.Snapshot().Slot(name)) }
	_, sta, _, _, spi := EffectiveFive(state, book)
	maxHP := panel.X("MaxHP") + panel.Add("MaxHPAdd")
	maxMP := panel.X("MaxMP") + panel.Add("MaxMPAdd")
	maxParry := int32(state.Parry) + panel.Add("MaxParryAdd")

	// 官方恢复公式：**基础列 0**——站立回复只走 Add 列五维公式（官方逐点
	// 表：Sta 每 5 秒 +0.07 生命、Spi 每 5 秒 +0.2 蓝；docs/official/
	// 九阴建角初始数据归纳.md §3.1）。旧基础位 ceil(上限/10) 是打坐速率
	// 口径，塞基础列会让客户端站立也按打坐速回（「回血回蓝值高了」病灶）。
	// 打坐回复由服务端权威帧驱动（sitcross.go），不依赖本列。
	hpUpSpeedAdd := staHundredthsAdd(sta)
	mpUpSpeedAdd := spiTenthsAdd(spi)

	objHex := fmt.Sprintf("%X", ctx.Identity.ObjectID)
	ownHex := fmt.Sprintf("%X", ctx.Identity.OwnerID)
	curHP, curMP, hpRatio, mpRatio := currentVitals(ctx, maxHP, maxMP)

	props := []IndexedProperty{}

	// ---- 头部 vitals（stateProperties 前段）----
	props = append(props,
		ap("LogicState", ByteValue(0)), // 52626 #27 首条 idx465 byte 0
		ap("HPRatio", Int32Value(hpRatio)),
		ap("MPRatio", Int32Value(mpRatio)),
		// 客户端用基础值 + MaxHPAdd/MaxMPAdd 推导显示总量。
		x("MaxHP"),
		x("MaxMP"),
		ap("HP", Int32Value(int32(curHP))),
		ap("MP", Int32Value(int32(curMP))),
		ap("SpeedRatio", Int32Value(100)),
		ap("HitHP", Int32Value(maxHP)), // 官服同拍帧值＝MaxHP（新号 97）
		ap("HitHPRatio", Int32Value(100)),
		ap("QingGongPoint", Int32Value(150)),
		ap("MaxQingGongPoint", Int32Value(150)),
		ap("MaxQingGongPointAdd", Int32Value(0)),
		ap("NeigongPKStatus", WordValue(0)),
		ap("Dead", ByteValue(0)),
		ap("InParry", Int32Value(0)),
		ap("InManualParry", Int32Value(0)),
		// 格挡族登录补位（官方首帧同拍必发，之后不再重推）。
		ap("CantParry", Int32Value(0)),
		ap("ParryRatio", Int32Value(100)),
		ap("ParryType", Int32Value(0)),
		ap("ParryUpSpeed", Int32Value(4)),
		ap("ParryValue", Int32Value(maxParry)), // MaxParry+MaxParryAdd 推导和
		ap("CurSkillID", StringValue("")),
		ap("CurSkillTarget", ObjectValue(0, 0)),
		ap("ModifySkillLockTime", Int32Value(200)), // 官方口径 200（Java #2014）
		ap("HPHeartSpeed", Int32Value(1000)),
		ap("HPHeartSpeedAdd", Int32Value(0)),
		ap("MPHeartSpeed", Int32Value(1000)),
		ap("MPHeartSpeedAdd", Int32Value(0)),
		ap("HPUpSpeed", Int32Value(0)),
		ap("HPUpSpeedAdd", Int32Value(hpUpSpeedAdd)),
		ap("MPUpSpeed", Int32Value(0)),
		ap("MPUpSpeedAdd", Int32Value(mpUpSpeedAdd)),
		ap("Name", WideValue(ctx.RoleName)),
		// 货币三币（2433 线 currenciesUpdate 口径：碎银 1 / 官银 2 / 黄金 0）。
		ap("CapitalType1", Int64Value(state.Money)),
		ap("CapitalType2", Int64Value(state.OfficialSilver)),
		ap("CapitalType0", Int64Value(state.Gold)),
	)

	// BufferListStr：2433 表在名（fork 线外服表无此名停发——方言门控按
	// Must* 编码期报错兜底），值与 0x0D 归档同源（按运行书动态）。
	props = append(props, ap("BufferListStr", StringValue(bufferListString(ctx))))

	// ---- 门派域（存档 rolestate.SchoolState：建号无门派＝三空串；拜师 / 叛出见
	// fssoloworld school.go）----
	props = append(props,
		ap("School", StringValue(state.School.School)),
		ap("Force", StringValue(state.School.Force)),
		ap("NewSchool", StringValue(state.School.NewSchool)),
	)

	// ---- BufferInfo 24 槽（CSV 条；登录 buff 与 0x0D 归档同源）。
	// 槽 4=装备内功 buff——按 CurNeiGong 动态（ctx.BuffInfo4，旧版写死
	// ng_wd_001 的 1742 槽条）。----
	bufferInfos := map[int]string{
		1: fmt.Sprintf("6747,%s,%s,1,0,0", objHex, ownHex),
		2: fmt.Sprintf("1E37,%s,%s,0,0,0", objHex, ownHex),
	}
	if ctx.BuffInfo4 != "" {
		bufferInfos[4] = ctx.BuffInfo4
	}
	// 身上其余 buff 的槽串（设计书 §4.3 槽管理器；与 0x0D 同源）。
	for slot, text := range ctx.BuffSlots {
		if slot >= 3 && text != "" && bufferInfos[slot] == "" {
			bufferInfos[slot] = text
		}
	}
	for slot := 1; slot <= 24; slot++ {
		props = append(props, ap(fmt.Sprintf("BufferInfo%d", slot), StringValue(bufferInfos[slot])))
	}

	// ---- motion 三件（物理流随后覆盖同名——官方同构）----
	props = append(props,
		ap("Gravity", Float32Value(float32(gravity))),
		ap("GravityAdd", panelSlot("GravityAdd")),
		ap("DropHeightPub", Float32Value(100000)),
	)

	// ---- 轻功/冲刺参数 28 条（qinggongMotionProperties 同值）----
	props = append(props,
		ap("RunSpeedAdd", panelSlot("RunSpeedAdd")), ap("JumpSpeedAdd", panelSlot("JumpSpeedAdd")),
		ap("DriftSpeed", Float32Value(float32(driftSpeed))), ap("DriftSpeedAdd", panelSlot("DriftSpeedAdd")),
		ap("DriftJumpSpeed", Float32Value(float32(driftJumpSpeed))), ap("DriftJumpSpeedAdd", panelSlot("DriftJumpSpeedAdd")),
		ap("SndJumpSpeed", Float32Value(float32(sndJumpSpeed))), ap("SndJumpSpeedAdd", panelSlot("SndJumpSpeedAdd")),
		ap("ThdJumpSpeed", Float32Value(float32(thdJumpSpeed))), ap("ThdJumpSpeedAdd", panelSlot("ThdJumpSpeedAdd")),
		ap("AirRushSpeed", Float32Value(float32(airRushSpeed))), ap("AirRushSpeedAdd", panelSlot("AirRushSpeedAdd")),
		ap("AirRushDist", Float32Value(float32(airRushDist))), ap("AirRushDistAdd", panelSlot("AirRushDistAdd")),
		ap("LandRushSpeed", Float32Value(float32(landRushSpeed))), ap("LandRushSpeedAdd", panelSlot("LandRushSpeedAdd")),
		ap("LandRushDist", Float32Value(float32(landRushDist))), ap("LandRushDistAdd", panelSlot("LandRushDistAdd")),
		ap("ClimbSpeed", Float32Value(float32(climbSpeed))), ap("ClimbSpeedAdd", panelSlot("ClimbSpeedAdd")),
		ap("GRushRange", Float32Value(float32(gRushRange))), ap("GRushRangeAdd", Float32Value(float32(gRushRangeAdd)+float32(panel.Snapshot().Slot("GRushRangeAdd")))),
		ap("ARushRange", Float32Value(float32(aRushRange))), ap("ARushRangeAdd", Float32Value(float32(aRushRangeAdd)+float32(panel.Snapshot().Slot("ARushRangeAdd")))),
		ap("WRushRange", Float32Value(float32(wRushRange))), ap("WRushRangeAdd", Float32Value(float32(wRushRangeAdd)+float32(panel.Snapshot().Slot("WRushRangeAdd")))),
	)

	// ---- progress：内功书域 + 历练/团练 + 五维 + 攻防面板 ----
	// 修炼族绑定存档（官服引导女 t=546..557：FacultyName 选书＋State=2
	// 转换中＋FillSpeed=200；FacultyName 空档回退运行书，进度三值跟修炼书
	//——与 appearance.go 同口径）。
	facultyName := state.FacultyName
	if facultyName == "" {
		facultyName = bookCurNeiGong
	}
	curLevel, curFill, curTotal := CultivatedProgress(state, book)
	props = append(props,
		ap("CurNeiGong", StringValue(bookCurNeiGong)),
		ap("Faculty", Int32Value(int32(state.Faculty))),
		ap("FacultyState", Int32Value(state.FacultyState)),
		ap("FacultyStyle", Int32Value(state.FacultyStyle)),
		ap("FacultyName", StringValue(facultyName)),
		ap("CurFillValue", Int32Value(int32(curFill))),
		ap("TotalFillValue", Int32Value(int32(curTotal))),
		ap("CurLevel", Int32Value(int32(curLevel))),
		ap("FillSpeed", Int32Value(state.FacultyFillSpeed)),
		// 历练层 5 条（角色态累计，任务完成奖励累加；建号全零）+ 转化加成
		// + 潜能存量。
		ap("LiveGroove_1", Int32Value(state.LiveGrooves[1])),
		ap("LiveGroove_2", Int32Value(state.LiveGrooves[2])),
		ap("LiveGroove_3", Int32Value(state.LiveGrooves[3])),
		ap("LiveGroove_4", Int32Value(state.LiveGrooves[4])),
		ap("LiveGroove_5", Int32Value(state.LiveGrooves[5])),
		ap("LiveSpeedPower", Int32Value(0)),
		ap("HoldFaculty", Int32Value(0)),
		// 团练疲劳层。
		ap("TeamFacultyState", Int32Value(0)),
		ap("TeamFacultyValue", Int32Value(0)),
		ap("TeamFacultyLast", Int32Value(0)),
		ap("PowerValue", Int32Value(int32(book.Power))),
		ap("MaxPowerValue", Int32Value(int32(book.MaxPower))),
		ap("SP", Int32Value(int32(ctx.SP))),
		// 五维加成位（裁决 Q9，官服口径：0x10 只推 StrAdd 等；基础位在 0x0D）。
		// 恒发——纯新号没有内功与激活的经脉时就是 0。
		xadd("StrAdd"),
		xadd("StaAdd"),
		xadd("DexAdd"),
		xadd("IngAdd"),
		xadd("SpiAdd"),
		// ---- 战斗面板两位（panel.go）----
		// 威力 / 命中 / 闪避 / 暴击值：X 位＝五维总量推导，没有白板（b-line 建号表
		// 的 80 / 50 / 35 / 16 官服帧里不成立，已删）；XAdd 位＝已激活经脉。
		x("MeleePower"), xadd("MeleePowerAdd"),
		x("ShotPower"), xadd("ShotPowerAdd"),
		x("MagicPower"), xadd("MagicPowerAdd"),
		x("PhyHit"), xadd("PhyHitAdd"),
		x("MagicHit"), xadd("MagicHitAdd"),
		x("Dodge"), xadd("DodgeAdd"),
		x("PhyVa"), xadd("PhyVaAdd"),
		x("MagicVa"), xadd("MagicVaAdd"),
		// 封劲 / 内功防御：X 位＝round(0.5×体魄) / round(0.2×罡气)（黄字；客户端
		// 四系内防的黄字统一读 MinMagicDef）；XAdd 位＝已激活经脉。
		x("VaDef"), xadd("VaDefAdd"),
		x("MinMagicDef"),
		x("MaxParry"),
		// 外防 X 位＝装备直写（三件布衣 18；b-line 白板 60 已删）。四系内防 X 位
		// 官服从不推（恒 0，白板 50 已删）——0x0D 物化帧带零值，这里不重发。
		x("PhyDef"),
		// 武器区间 X 位＝白板 20~35（官服初始号 0x0D）＋装备直列与武器包。
		x("MinMeleeDamage"),
		x("MaxMeleeDamage"),
		// 资源四件 XAdd 位＝运行内功书资源 Add + 已激活经脉（推导在 X 位）。
		xadd("MaxHPAdd"),
		xadd("MaxMPAdd"),
		xadd("MaxParryAdd"),
		xadd("MinMagicDefAdd"),
		ap("MaxLevel", Int32Value(int32(book.MaxLevel))),
		// 按 CurNeiGong 目录取；目录缺行回退运行书行 WuXing
		//（refreshNeiGongBooks 已随目录补进书档——两处都空才是真 0）。
		ap("CurNeiGongWuXing", Int32Value(wuXingWithBookFallback(ctx.NeiGongWuXing, book.WuXing))),
		ap("WuJiPoint", Int32Value(0)),
		ap("MaxWuJiPoint", Int32Value(0)),
	)

	// ---- 经脉 8 件套（修炼位 / 总等级 / 条数 / 真气四值，jingmai.go）＋
	// 固定加成位之外的经脉加成属性（四系内防 Add 等；五维加成位已在上面按
	// 总量给过，不重发）----
	props = append(props, jingMaiStateProps(state)...)
	props = append(props, extraPanelProps(panel, sentNames(props))...)
	// ---- 内功点数四件（PhaseNeiGongLevel / YinLevel / YangLevel /
	// TaijiLevel；登录簇白名单 §11.1-11）----
	props = append(props, neiGongPointProps(ctx.NeiGongPoints)...)

	// ---- 尾追：MaxSP 全量批一次声明（官方全程零下发 MaxSPAdd）----
	props = append(props, ap("MaxSP", Int32Value(RageCap(ctx))))

	return props
}

// PlayerVitalBatchFrame 登录全量人物数据批（单帧 0x10，n≈150+）。
// 官方发送位：0x0D 物化 → 0x1F 位置 → 本批 → 物理流单帧族。
func PlayerVitalBatchFrame(ctx Context) ([]byte, error) {
	return ObjectPropertyFrame(ctx.Identity.ObjectID, ctx.Identity.OwnerID, 0, playerVitalBatchProps(ctx))
}

// sitcrossRecovery 恢复基础位：ceil(总上限/10)（10s 回满）。
func sitcrossRecovery(maximum int32) int32 {
	if maximum <= 0 {
		return 0
	}
	return (maximum + 9) / 10
}

// currentVitals 本次进场当前血/蓝（ctx.CurHP/CurMP ≤0＝满值；超上限
// 钳制——运行书换小上限时防 >100%）。返回值与 ratio 供 0x0D/0x10 两帧
// 同源取用。
func currentVitals(ctx Context, maxHP, maxMP int32) (hp, mp int, hpRatio, mpRatio int32) {
	hp, mp = int(maxHP), int(maxMP)
	if ctx.CurHP > 0 && ctx.CurHP < hp {
		hp = ctx.CurHP
	}
	if ctx.CurMP > 0 && ctx.CurMP < mp {
		mp = ctx.CurMP
	}
	return hp, mp, vitalRatio(hp, int(maxHP)), vitalRatio(mp, int(maxMP))
}

// vitalRatio 百分比（上限非正防零除——0x0D 缺省口径）。
func vitalRatio(cur, max int) int32 {
	if max <= 0 {
		return 100
	}
	ratio := cur * 100 / max
	if ratio > 100 {
		ratio = 100
	}
	return int32(ratio)
}

// staHundredthsAdd / spiTenthsAdd 官方分数系数 Add 位：
// round(0.07·Sta) / round(0.2·Spi)（12173/55866 抓包公式）。
func staHundredthsAdd(sta int32) int32 { return roundShifted(7*sta, 100) }
func spiTenthsAdd(spi int32) int32     { return roundShifted(2*spi, 10) }

func roundShifted(numerator, denominator int32) int32 {
	if numerator <= 0 {
		return 0
	}
	return (numerator + denominator/2) / denominator
}

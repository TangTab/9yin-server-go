package entergen

// 0x0D 玩家物化帧（身体渲染模型集——初始号定版）。
//
// 源：captures/local 52626 会话 s2c #25（2386B/187 属性，docs/official/
// 初始号0x0D外观属性全表.txt + 初始号无装备身体模型定版.md，2433 表逐项
// 解析 consumed 2386/2386 定版）。帧布局：
//
//	[0]=0x0D [1:5]=obj [5:9]=own [9:13]=x [13:17]=y [17:21]=z
//	[21:25]=orient（f32）[25:61] 保留 36B 零 [61:63]=u16 属性数 + 属性区
//
// 定版要点（2026-11-23 官服穿/脱真机勘误后）：
//   - Cloth/Pants/Shoes 装备驱动（equipmodel.go）：槽空=jianghu000 裸身族
//     （官服实证「无装备≠空模型」），穿 {part}_{b|g}NNNN=jianghu 系号族；服装（身份装整套 /
//     时装外套）声明不渲染的部位不带（cosmetic.go，按外观包列逐部位判——
//     不渲染，不是空槽；运行期显式回空串——官服切整体身份装 Hat / Pants / Shoes=''）；
//   - Hat = Hair 同值（无帽回填发型）；被整体装盖住的帽也不带（官服档位 1 整套建档
//     9 帧都没有 Hat、Hair 照带）；
//   - Hair 恒为建角发型：装饰层头模（卡牌 / 身份装 / 时装）在位也不清空（2026-12-09 订正；
//     官服建档 Hair 恒发、运行期从不碰它，此前「头模在位清空」是照参考服做的）；
//   - Photo/Face/Hair 属建角自定义（存档 appearance 槽 [1]/[2]/[4]，
//     捏脸二进制原样透传），档内缺席回退 captures/local 分支默认；
//   - Weapon / ShotWeapon 非空才带、ActionSet 跟手持武器（2026-12-06，官服大号登陆 #302；
//     客户端不从装备行穿武器——没武器的号官服两项都不带，本服没穿武器仍带 0h 基线）。
//
// 数值族：速度/物理常量取 #25 真机值；PhyDef 装备合计（官服 0 基线 +
// 布衣每件 +6）；五维/资源/内功从 rolestate 运行书（CurNeiGong 匹配，
// 缺席回退首本）推；buff 串/BufferInfo4/五行按运行书动态（旧版写死
// StarterSet ng_wd_001 建号态）。战斗面板两位（威力/命中/闪避/暴击值、
// VaDef/MinMagicDef、MaxHP/MaxMP 及其 Add）与外功招架/内功化解 50% 基值
// 一律取统一面板（panel.go），与人物数据批、运行时重推同源。

import (
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// 建角自定义回退默认（captures/local 分支；Photo fork 线为 boy01）。
// 身体三件与 PhyDef 见 equipmodel.go（装备驱动）。
const (
	appearancePhotoB = `icon\players\boy03_create.png`
	appearancePhotoG = `icon\players\girl01_create.png`
	appearanceHairB  = `obj\char\b_hair\b_hair4`
	appearanceHairG  = `obj\char\g_hair\g_hair4`
	appearanceFace   = "e/330$33,'51\x1a4>=3333333333?5=<==\x19=33!F!1'6F3\t\x01" // 47B 捏脸方言形
)

// appearanceShortcutKey #25 真机键位串（659B；存档键位缺席时的回退）。
const appearanceShortcutKey = "1,87;2,83;3,81;4,69;5,65;6,68;7,32;8,90;9,144;10,111;11,2;12,16;13,17;14,88;15,18;" +
	"201,27;202,67;204,66;207,77;208,71;210,75;211,76;212,84;214,85;215,73;216,79;217,80;" +
	"224,123;225,86;226,78;227,72;228,74;229,89;" +
	"301,36;302,35;304,37;305,39;306,38;307,40;" +
	"401,13;402,33;403,34;404,1114146;405,1114145;502,9;" +
	"601,122;602,301989978;603,109;604,107;605,120;606,1114189;607,1114190;608,1114299;609,1114301;612,119;613,121;" +
	"701,189;702,187;712,49;713,50;714,51;715,52;716,53;717,54;718,55;719,56;720,57;721,48;" +
	"722,1114161;723,1114162;724,1114163;725,1114164;726,1114165;727,1114166;728,1114167;729,1114168;730,1114169;731,1114160;" +
	"732,112;733,113;734,114;735,115;736,116;"

// bufferListString 登录 buff 串（#25 建号态回放形）：新手组标志 + 报伤
// + 装备内功可见 buff。第三段按 CurNeiGong 书动态合成（旧版写死
// buf_ng_wd_001——换书重登被两仪护心功覆盖的病灶之一）；书无 buff
// （BuffID 空）时省略。条形 "名,local-槽,级,obj-own,unix毫秒,1,0|"，
// 时间戳取 ctx.Stamp（0=当前，测试面注入定值）。
func bufferListString(ctx Context) string {
	objOwn := fmt.Sprintf("%d-%d", ctx.Identity.ObjectID, ctx.Identity.OwnerID)
	buf := "buff_group_flag_101,local-1,1," + objOwn + ",0,1,0|" +
		"buf_baosd_02,local-2,0," + objOwn + ",0,1,0|"
	if book := vitalBook(ctx); book.BuffID != "" {
		stamp := ctx.Stamp
		if stamp == 0 {
			stamp = time.Now().UnixMilli()
		}
		buf += fmt.Sprintf("%s,local-4,%d,%s,%d,1,0|", book.BuffID, book.BuffLevel, objOwn, stamp)
	}
	return buf
}

// appearanceProp 一步一条（名→表项 + 值）。
func ap(name string, value PropertyValue) IndexedProperty {
	return IndexedProperty{Index: playerIdx(name), Name: name, Value: value}
}

// buffSlotProps 0x0D 的 BufferInfo<from>..24：身上 buff 的槽串（ctx.BuffSlots），
// 没有的槽发空串。
func buffSlotProps(ctx Context, from int) []IndexedProperty {
	props := make([]IndexedProperty, 0, 25-from)
	for slot := from; slot <= 24; slot++ {
		props = append(props, ap(fmt.Sprintf("BufferInfo%d", slot), StringValue(ctx.BuffSlots[slot])))
	}
	return props
}

// rideProp 骑乘覆盖的一个速度位（不骑乘＝base 基值；mount.go 的覆盖层在
// 0x0D 里同源）。
func rideProp(ctx Context, name string, base PropertyValue) PropertyValue {
	if ctx.Ride == nil {
		return base
	}
	switch name {
	case "MoveSpeed":
		return Float32Value(ctx.Ride.Speed)
	case "JumpSpeed":
		return Float32Value(ctx.Ride.Jump)
	case "DropHeightPub":
		return Float32Value(ctx.Ride.Fall)
	}
	return base
}

// keybindArchiveProps 0x0D 档内紧跟 ShortcutKey 的键位域其余属性：
// 223 OperateMode（显式设置过才有）/ 201 NeiGongBind（非空才有）；无档
// 零项。档内串无尾空格（0x10 单帧形态带 " "，勿混用）。
func keybindArchiveProps(state rolestate.RoleState) []IndexedProperty {
	props := []IndexedProperty{}
	if state.OperateModeSet {
		props = append(props, NamedProperty("OperateMode", Int32Value(state.OperateMode)))
	}
	if state.NeiGongBind != "" {
		props = append(props, NamedProperty("NeiGongBind", StringValue(state.NeiGongBind)))
	}
	return props
}

// withKeybindArchiveProps 把键位域其余属性插到 ShortcutKey 之后（保持
// #25 真机属性序，键位域连片）；无档或档内无 ShortcutKey 时原样返回。
func withKeybindArchiveProps(props, keybind []IndexedProperty) []IndexedProperty {
	if len(keybind) == 0 {
		return props
	}
	for i := range props {
		if props[i].Name != "ShortcutKey" {
			continue
		}
		out := make([]IndexedProperty, 0, len(props)+len(keybind))
		out = append(out, props[:i+1]...)
		out = append(out, keybind...)
		return append(out, props[i+1:]...)
	}
	return props
}

// appearanceProps 0x0D 物化帧的属性区（属性序全按 #25 真机序）。帧编码与
// 宿主的面板视图（NumericPanel）共用这一张表——宿主直接取表，不再解码自己
// 发出的帧。
func appearanceProps(ctx Context) []IndexedProperty {
	state := ctx.State
	female := state.Sex == 2
	photoDefault := appearancePhotoB
	if female {
		photoDefault = appearancePhotoG
	}
	cloth := EquipSlotModel(&state, EquipSlotCloth)
	pants := EquipSlotModel(&state, EquipSlotPants)
	shoes := EquipSlotModel(&state, EquipSlotShoes)
	apSlot := func(i int) string {
		if i < len(state.Appearance) {
			return state.Appearance[i]
		}
		return ""
	}
	photo, face := photoDefault, appearanceFace
	if v := apSlot(1); v != "" {
		photo = v
	}
	if v := apSlot(2); v != "" {
		face = v
	}
	hair := HairModel(&state)
	// 帽槽：槽上的件有模型（绑了梳妆阁图纸 / 外观数据）＝该模型；无帽回填发型
	//（官服戴帽抓包：戴上帽后 op10 单推 Hat=帽模型，Hair 不动）。穿整套卡不自动带头
	// （风物志里单配的头是另给的图纸，cosmetic.go）。
	hat := EquipSlotModel(&state, EquipSlotHat)
	// Hair 恒为建角发型，装饰层头模（风物志卡牌 / 身份装 / 时装，cosmetic.go）在位也不清空
	// （2026-12-09 订正，用户裁决）：官服建档 Hair 恒发——资料包 36 份线路流按帧计 3,956 帧玩家建档
	// 全带（戴卡牌 / 整套头模的也带）；运行期从不碰它——0x10 / 0x2D 连同压缩包装的 0x2E 共 24.6 万
	// 条对象条目里带 Hair 的 0 条（tmp/botsex/tools/propfam）。头上戴什么
	// 只动 Hat。此前「头模自带发型、叠 Hair 皮肤破相」是照参考服做的，没有官服样本。
	layers, hasLayers := CosmeticOf(&state)
	// 服装声明不渲染的帽 / 裤 / 鞋不带（cosmetic.go）：它们不渲染，不是空槽——带了空槽基线（裸身
	// 000 族 / 发型）就是把江湖装的默认装并进身份装 / 时装档里显示。官服整体装建档裤 / 鞋 /
	// 帽 0 帧（大号登陆包档位 1 整套 9 帧，群战包 §9.4）；运行期切档由宿主单值帧显式回空串。
	hideHat := hasLayers && CosmeticHidden(layers, EquipSlotHat)
	hidePants := hasLayers && CosmeticHidden(layers, EquipSlotPants)
	hideShoes := hasLayers && CosmeticHidden(layers, EquipSlotShoes)
	// 身体三槽（衣恒带；被服装盖住不渲染的裤 / 鞋不带）。
	body := []IndexedProperty{ap("Cloth", StringValue(cloth))}
	if !hidePants {
		body = append(body, ap("Pants", StringValue(pants)))
	}
	if !hideShoes {
		body = append(body, ap("Shoes", StringValue(shoes)))
	}
	shortcut := ctx.Keybind
	if shortcut == "" {
		shortcut = appearanceShortcutKey
	}

	// 运行内功（CurNeiGong 匹配，缺席回退首本；没有书＝零书）。
	book := RunningBook(state)
	curNeiGong := state.CurNeiGong
	if curNeiGong == "" && len(state.NeiGong) > 0 {
		curNeiGong = state.NeiGong[0].ConfigID
	}
	// 修炼书（官服引导女 t=545..916：FacultyName 选书后 CurLevel/TotalFillValue
	// 跟修炼书，整分钟结算推 CurFillValue——修炼族进度四值跟修炼书而非运行
	// 书；FacultyName 空档回退运行书）。FacultyName 指向招式时跟技能行
	// （cultivated.go）。
	facultyName := state.FacultyName
	if facultyName == "" {
		facultyName = curNeiGong
	}
	curLevel, curFill, curTotal := CultivatedProgress(state, book)

	// 五维发两位（裁决 Q9，官服口径）：本帧只发基础位 BaseFive（Str 等五个 X
	// 位＝建号白板），加成位由 0x10 推。战斗面板两位一律取统一面板（panel.go）：
	// X 位＝白板＋五维推导（MaxHP/MaxMP、威力/命中/闪避/暴击值、VaDef、
	// MinMagicDef），XAdd 位＝包分量（内功书资源 Add＋已激活经脉）。
	bstr, bsta, bdex, bing, bspi := BaseFive(state, book)
	panel := PanelOf(state, book)
	maxHP := int(panel.X("MaxHP") + panel.Add("MaxHPAdd"))
	maxMP := int(panel.X("MaxMP") + panel.Add("MaxMPAdd"))
	maxParry := state.Parry + int(panel.Add("MaxParryAdd"))
	curHP, curMP, hpRatio, mpRatio := currentVitals(ctx, int32(maxHP), int32(maxMP))
	// 面板两位的属性项（X 位 / XAdd 位）。
	x := func(name string) IndexedProperty { return ap(name, Int32Value(panel.X(name))) }
	xadd := func(name string) IndexedProperty { return ap(name, Int32Value(panel.Add(name))) }
	// 加成位按快照取值、按协议线型编码（速度类的 Add 是 f32 槽；没有来源贡献时为 0）。
	panelSlot := func(name string) PropertyValue { return ChangeProperty(name, panel.Snapshot().Slot(name)) }

	objHex := fmt.Sprintf("%X", ctx.Identity.ObjectID)
	ownHex := fmt.Sprintf("%X", ctx.Identity.OwnerID)
	sexWire := byte(0)
	if female {
		sexWire = 1
	}

	props := []IndexedProperty{
		ap("Type", ByteValue(2)),
		ap("Sex", ByteValue(sexWire)),
		ap("Photo", StringValue(photo)),
		ap("Camp", ByteValue(0)),
		ap("Race", Int32Value(0)),
		ap("Job", StringValue("")),
		ap("Level", ByteValue(1)),
		ap("ShortcutKey", StringValue(shortcut)),
		ap("PosiX", Float32Value(float32(state.Position[0]))),
		ap("PosiY", Float32Value(float32(state.Position[1]))),
		ap("PosiZ", Float32Value(float32(state.Position[2]))),
		ap("Orient", Float32Value(float32(state.Position[3]))),
		ap("Hair", StringValue(hair)),
		ap("Face", StringValue(face)),
	}
	// 门派三件（存档 rolestate.SchoolState）：官服建档里紧跟 Hair / Face（bystanderOrder
	// 同位）；无门派的号不带——空槽不发。拜师 / 离开时的运行期变更另推 0x10
	// （fssoloworld school.go）。
	if school := state.School.School; school != "" {
		props = append(props, ap("School", StringValue(school)))
	}
	if state.School.LeaveSchoolType != 0 {
		props = append(props, ap("LeaveSchoolType", Int32Value(state.School.LeaveSchoolType)))
	}
	if last := state.School.LastSchool; last != "" {
		props = append(props, ap("LastSchool", StringValue(last)))
	}
	props = append(props, body...)
	// 武器三属性与外观组 / 旁观者建档同源（weaponLooks；2026-12-06 用户报「新登录武器没有显示」）：
	// 客户端场景里的武器只认玩家对象的 Weapon，不从装备行穿——官服有武器的号 0x0D 带 Weapon＋
	// ActionSet（大号登陆 #302：Weapon=sword_card_004 / ActionSet=2h），没武器的号两项都不带。
	// 此前这里写死 ActionSet=0h、不带 Weapon：真武器要等运行期穿 / 脱那一下才出现，只有武器卡在位
	// 时靠登录补推的外观组顶上。Weapon / ShotWeapon 非空才带；ActionSet 跟手持武器，没穿武器沿用
	// 0h 基线。
	weapon, shotWeapon := weaponLooks(&state, layers, hasLayers)
	if weapon != "" {
		props = append(props, ap("Weapon", StringValue(weapon)))
	}
	if shotWeapon != "" {
		props = append(props, ap("ShotWeapon", StringValue(shotWeapon)))
	}
	actionSet := weaponActionSet(&state)
	if actionSet == "" {
		actionSet = "0h"
	}
	props = append(props,
		ap("ActionSet", StringValue(actionSet)),
		ap("State", StringValue("stand")),
		ap("FloatingState", Int32Value(0)),
		ap("LogicState", ByteValue(0)),
		// 骑乘中三速与缓落用坐骑值（官服切图重入 0x0D：10.5 / 7 / 18——
		// 资料\初始账号登陆-任务-入门 489.247；不骑乘按本仓基值）。
		ap("JumpSpeed", rideProp(ctx, "JumpSpeed", Float32Value(float32(jumpSpeed)))),
		// 合速度＝RunSpeed＋RunSpeedAdd（官服格挡帧：RunSpeedAdd=-2.73 时推 MoveSpeed=1.17）。
		ap("MoveSpeed", rideProp(ctx, "MoveSpeed", Float32Value(float32(panel.Snapshot().X("RunSpeed")+panel.Snapshot().Slot("RunSpeedAdd"))))),
		ap("WalkSpeed", Float32Value(float32(walkSpeed))),
		ap("RunSpeed", Float32Value(float32(runSpeed))),
		ap("SpeedRatio", Int32Value(100)),
		ap("CantJump", ByteValue(0)),
		ap("HPRatio", Int32Value(hpRatio)),
		ap("MPRatio", Int32Value(mpRatio)),
		x("MaxHP"),
		x("MaxMP"),
		ap("HP", Int32Value(int32(curHP))),
		ap("MP", Int32Value(int32(curMP))),
		ap("HitHP", Int32Value(int32(maxHP))), // 官服同拍帧值＝MaxHP（新号 97）
		ap("HitHPRatio", Int32Value(100)),
		ap("QingGongPoint", Int32Value(150)),
		ap("MaxQingGongPoint", Int32Value(150)),
		ap("MaxQingGongPointAdd", Int32Value(0)),
		ap("ParryRatio", Int32Value(100)),
		ap("InParry", Int32Value(0)),
		ap("CantParry", Int32Value(0)),
		ap("ParryType", Int32Value(0)),
		ap("InManualParry", Int32Value(0)),
		ap("ParryValue", Int32Value(int32(maxParry))),
		ap("ParryUpSpeed", Int32Value(4)),
		// 外功招架 / 内功化解的 50% 基值：官服 0x0D 两种形态都带（登录形态
		// #45/#46、重进 #7396/#16599/#23787）。物化帧每次进场都发，0x0C 重进后
		// 玩家对象重建才有值——此前只在登录物理流里发一次，出场景后两栏归零。
		ap("PhyParryDamRes", propertyFloatByType(clientdata.MustPlayerProperty("PhyParryDamRes").TypeCode, 50)),
		ap("MagicParryDamRes", propertyFloatByType(clientdata.MustPlayerProperty("MagicParryDamRes").TypeCode, 50)),
		ap("NeigongPKStatus", WordValue(0)),
		ap("Dead", ByteValue(0)),
		ap("CurSkillID", StringValue("")),
		ap("CurSkillTarget", ObjectValue(0, 0)),
		ap("ModifySkillLockTime", Int32Value(200)),
		ap("BufferListStr", StringValue(bufferListString(ctx))),
		ap("Gravity", Float32Value(float32(gravity))),
		ap("GravityAdd", panelSlot("GravityAdd")),
		ap("DropHeightPub", rideProp(ctx, "DropHeightPub", Float32Value(100000))),
		ap("RunSpeedAdd", panelSlot("RunSpeedAdd")),
		ap("JumpSpeedAdd", panelSlot("JumpSpeedAdd")),
		ap("DriftSpeed", Float32Value(float32(driftSpeed))),
		ap("DriftSpeedAdd", panelSlot("DriftSpeedAdd")),
		ap("DriftJumpSpeed", Float32Value(float32(driftJumpSpeed))),
		ap("DriftJumpSpeedAdd", panelSlot("DriftJumpSpeedAdd")),
		ap("SndJumpSpeed", Float32Value(float32(sndJumpSpeed))),
		ap("SndJumpSpeedAdd", panelSlot("SndJumpSpeedAdd")),
		ap("ThdJumpSpeed", Float32Value(float32(thdJumpSpeed))),
		ap("ThdJumpSpeedAdd", panelSlot("ThdJumpSpeedAdd")),
		ap("AirRushSpeed", Float32Value(float32(airRushSpeed))),
		ap("AirRushSpeedAdd", panelSlot("AirRushSpeedAdd")),
		ap("AirRushDist", Float32Value(float32(airRushDist))),
		ap("AirRushDistAdd", panelSlot("AirRushDistAdd")),
		ap("LandRushSpeed", Float32Value(float32(landRushSpeed))),
		ap("LandRushSpeedAdd", panelSlot("LandRushSpeedAdd")),
		ap("LandRushDist", Float32Value(float32(landRushDist))),
		ap("LandRushDistAdd", panelSlot("LandRushDistAdd")),
		ap("ClimbSpeed", Float32Value(float32(climbSpeed))),
		ap("ClimbSpeedAdd", panelSlot("ClimbSpeedAdd")),
		ap("GRushRange", Float32Value(float32(gRushRange))),
		ap("GRushRangeAdd", Float32Value(float32(gRushRangeAdd)+float32(panel.Snapshot().Slot("GRushRangeAdd")))),
		ap("ARushRange", Float32Value(float32(aRushRange))),
		ap("ARushRangeAdd", Float32Value(float32(aRushRangeAdd)+float32(panel.Snapshot().Slot("ARushRangeAdd")))),
		ap("WRushRange", Float32Value(float32(wRushRange))),
		ap("WRushRangeAdd", Float32Value(float32(wRushRangeAdd)+float32(panel.Snapshot().Slot("WRushRangeAdd")))),
		ap("AutoSelectObject", ObjectValue(0, 0)),
		ap("BufferInfo1", StringValue(fmt.Sprintf("6747,%s,%s,1,0,0", objHex, ownHex))),
		ap("BufferInfo2", StringValue(fmt.Sprintf("1E37,%s,%s,0,0,0", objHex, ownHex))),
		ap("BufferInfo3", StringValue(ctx.BuffSlots[3])),
		// 装备内功 buff 槽（fssoloworld 按 CurNeiGong 书合成；空＝无 buff）。其余
		// 槽是身上 buff 的槽串（ctx.BuffSlots，槽管理器分配；没有的槽发空串）。
		ap("BufferInfo4", StringValue(ctx.BuffInfo4)),
	)
	// BufferInfo5..24：身上 buff 的槽串（ctx.BuffSlots，槽管理器分配；没有的槽发
	// 空串）。
	props = append(props, buffSlotProps(ctx, 5)...)
	// 骑乘覆盖（mount.go）：坐骑族专属位＋三速覆写（官服切图重入 0x0D 形态）。
	if ctx.Ride != nil {
		props = append(props,
			ap("Mount", StringValue(ctx.Ride.Mount)),
			ap("NewRideID", Int32Value(ctx.Ride.NewRideID)),
			ap("CurRiderType", Int32Value(ctx.Ride.CurRiderType)),
			ap("MountRunSpeed", Float32Value(ctx.Ride.Speed)),
			ap("MountJumpSpeed", Float32Value(ctx.Ride.Jump)),
			ap("MountSwimSpeed", Float32Value(ctx.Ride.Swim)),
			ap("MountFallAttribute", Float32Value(ctx.Ride.Fall)),
		)
	}
	props = append(props,
		ap("CurNeiGong", StringValue(curNeiGong)),
		ap("Faculty", Int32Value(int32(state.Faculty))),
		ap("FacultyState", Int32Value(state.FacultyState)),
		ap("FacultyStyle", Int32Value(state.FacultyStyle)),
		ap("FacultyName", StringValue(facultyName)),
		ap("CurFillValue", Int32Value(int32(curFill))),
		ap("TotalFillValue", Int32Value(int32(curTotal))),
		ap("CurLevel", Int32Value(int32(curLevel))),
		ap("FillSpeed", Int32Value(state.FacultyFillSpeed)))
	if state.CurPlace > 0 {
		// 风水宝地（官服 0x0D：… → CurLevel → CurFillValue → TotalFillValue → CurPlaceList → …；
		// 没在宝地里不带。官服只有 0x0D 与单属性帧带它，多值 0x10 帧不带——人物数据批里不加）。
		props = append(props, ap("CurPlaceList", StringValue(placeListText(state.CurPlace))))
	}
	props = append(props,
		ap("LiveGroove_1", Int32Value(state.LiveGrooves[1])),
		ap("LiveGroove_2", Int32Value(state.LiveGrooves[2])),
		ap("LiveGroove_3", Int32Value(state.LiveGrooves[3])),
		ap("LiveGroove_4", Int32Value(state.LiveGrooves[4])),
		ap("LiveGroove_5", Int32Value(state.LiveGrooves[5])),
		ap("LiveSpeedPower", Int32Value(0)),
		ap("HoldFaculty", Int32Value(0)),
		ap("TeamFacultyState", Int32Value(0)),
		ap("TeamFacultyValue", Int32Value(0)),
		ap("TeamFacultyLast", Int32Value(0)),
		ap("PowerValue", Int32Value(int32(book.Power))),
		ap("MaxPowerValue", Int32Value(int32(book.MaxPower))),
		ap("SP", Int32Value(int32(ctx.SP))),
		ap("Str", Int32Value(bstr)),
		ap("Sta", Int32Value(bsta)),
		ap("Dex", Int32Value(bdex)),
		ap("Ing", Int32Value(bing)),
		ap("Spi", Int32Value(bspi)),
		// ---- 战斗面板两位（panel.go）----
		// 威力 / 命中 / 闪避 / 暴击值：X 位＝五维总量推导（近身威力与外功暴击值＝
		// 臂力、远程威力与外功命中与闪避＝身法、内功威力＝内息、内功命中与内功暴击
		// 值＝罡气），没有白板；XAdd 位＝已激活经脉。
		x("MeleePower"), xadd("MeleePowerAdd"),
		x("ShotPower"), xadd("ShotPowerAdd"),
		x("MagicPower"), xadd("MagicPowerAdd"),
		x("PhyHit"), xadd("PhyHitAdd"),
		x("MagicHit"), xadd("MagicHitAdd"),
		x("Dodge"), xadd("DodgeAdd"),
		x("PhyVa"), xadd("PhyVaAdd"),
		x("MagicVa"), xadd("MagicVaAdd"),
		// 封劲＝round(0.5×体魄)、内功防御＝round(0.2×罡气)（黄字；客户端四系内防的
		// 黄字统一读 MinMagicDef）。
		x("VaDef"), xadd("VaDefAdd"),
		x("MinMagicDef"),
		ap("MaxParry", Int32Value(int32(state.Parry))),
		// 外防 X 位＝装备直写（三件布衣 18）；四系内防不是黄字（罡气）——X 位恒 0，
		// 内功 / 经脉 / 装备的加成走各自 XAdd 位。
		x("PhyDef"),
		ap("StiDef", Int32Value(0)),
		ap("NegDef", Int32Value(0)),
		ap("MasDef", Int32Value(0)),
		ap("JujDef", Int32Value(0)),
		// 武器区间 X 位＝白板 20~35（官服初始号 0x0D）＋装备直列与武器包。
		x("MinMeleeDamage"),
		x("MaxMeleeDamage"),
		xadd("MaxHPAdd"),
		xadd("MaxMPAdd"),
		xadd("MaxParryAdd"),
		xadd("MinMagicDefAdd"),
		ap("MaxLevel", Int32Value(int32(book.MaxLevel))),
		// 按 CurNeiGong 目录取；目录缺行回退运行书行 WuXing（与
		// playerdata.go 同口径）。
		ap("CurNeiGongWuXing", Int32Value(wuXingWithBookFallback(ctx.NeiGongWuXing, book.WuXing))),
		ap("WuJiPoint", Int32Value(0)),
		ap("MaxWuJiPoint", Int32Value(0)),
		ap("Hat", StringValue(hat)), // 帽槽模型；无帽回填发型（定版：无帽时 Hat = Hair 同值）
		ap("Name", WideValue(ctx.RoleName)),
		ap("LastObject", ObjectValue(0, 0)),
		ap("CollideRadius", Float32Value(0.9)),
		ap("State", StringValue("stand")),
		ap("ActionSpeed", Float32Value(1.0)),
		ap("HPRatio", Int32Value(hpRatio)),
		ap("ParryRatio", Int32Value(100)),
		ap("HitHPRatio", Int32Value(100)),
		ap("InParry", Int32Value(0)),
		ap("CantParry", Int32Value(0)),
		ap("ParryType", Int32Value(0)),
		ap("InManualParry", Int32Value(0)),
		ap("ParryValue", Int32Value(int32(maxParry))),
		ap("ParryUpSpeed", Int32Value(4)),
	)
	// 固定加成位之外有经脉加成的属性（四系内防 Add 等；官服重进 0x0D 带
	// StiDefAdd=13）。五维加成位在上面已按总量给过，这里不重发。
	props = append(props, extraPanelProps(panel, sentNames(props))...)
	// 键位域其余两属性紧跟 ShortcutKey 内嵌（参考端 player_actor.go 同位）：
	// 引擎建对象时即读整个键位域，只给方案不给操作模式，客户端的
	// operate_control_mode 会被方案默认模式顶掉——2026-11-24 我方 61 会话
	// 抓包实证每次进场转储的操作模式都被翻回 0（「重登丢配置」根因之一）；
	// 0x10 补推在 ClientReady 之后，晚于建对象。
	// 经脉八件套（修炼位 / 总等级 / 条数 / 真气四值，jingmai.go）接在键位域
	// 归档之后——与人物数据批同一组值。
	props = append(props, jingMaiStateProps(state)...)
	// 内功点数四件（PhaseNeiGongLevel / YinLevel / YangLevel / TaijiLevel，
	// 登录簇白名单 §11.1-11）：场内属性只认 0x0D 属性区，这里必带。
	props = append(props, neiGongPointProps(ctx.NeiGongPoints)...)
	// 实力点数 / 称号两件（PowerLevel / LevelTitle；powerlevel.go）：官服 0x0D
	// 带（重进形态 PowerLevel=2/8/131、登录形态 LevelTitle=title001），同理必带。
	props = append(props, powerLevelProps(ctx.PowerLevel)...)
	// 头衔佩戴位（TitleID@362 public：他人档案可见、客户端头顶渲染名上
	// 文本）。物化档必带——只在佩戴事件帧下发的话，对象重建（过图/重进）
	// 即丢（server2 线「过图称号消失」同款修复：出生归档显式携带）。
	props = append(props, ap("TitleID", Int32Value(state.TitleID)))
	// 显示档位（人物面板 江湖装 / 身份装 / 时装；C2S 61 选择、落档）：非 0 才带——
	// 0 是客户端缺省，官服初始号 0x0D 没有这一项。装饰层显示什么由宿主按这个档位取
	// （cosmetic.go），这里只回显存档值（越界回 0）。
	if state.ShowEquipType != 0 {
		props = append(props, ap("ShowEquipType", ByteValue(byte(ShowEquipMode(&state)))))
	}
	// 攻击模式与保护勾选（pkmode.go）：PKMode 恒带（官服 0x0D 带；场内属性只认 0x0D 属性区——
	// 客户端切模式的快捷键、攻击门读的都是自己对象上的 PKMode），勾着的保护项各一条。
	props = append(props, pkProps(&state)...)
	// 被整体装盖住的帽不带：Hair 已带发型。
	if hideHat {
		props = slices.DeleteFunc(props, func(p IndexedProperty) bool { return p.Name == "Hat" })
	}
	// 名俊 / 精修在期位（VipStatus / SuperVipStatus；vipframes.go）：在期才带——客户端一键
	// 换装栏、VIP 表情直接读这两位，场内属性只认 0x0D 属性区。
	props = append(props, VipActiveProps(&state, time.Now().Unix())...)
	// 装饰层的卡武器动作集 / 披风 / 腰饰 / 背饰臂饰旗：非空才带（没有装饰层的号不出现）。
	props = append(props, CosmeticProps(layers, hasLayers)...)
	// 离线化身覆盖（Shadow）：LogicState 换打工 / 修炼态、外观按工作服、
	// 追加离线属性（客户端 offline_util.is_offline 的判据面）。LogicState
	// 在序列中途按名改值（保持官服属性序）。
	if shadow := ctx.Shadow; shadow != nil {
		for i := range props {
			if props[i].Name == "LogicState" {
				props[i].Value = ByteValue(byte(shadow.LogicState))
				break
			}
		}
		props = append(props,
			ap("OfflineJobStep", Int32Value(shadow.JobStep)),
			ap("OfflineJobId", StringValue(shadow.JobID)),
			ap("OffLineState", Int32Value(shadow.OffLineState)),
		)
		if shadow.TrusteeTime > 0 {
			props = append(props, ap("TrusteeTime", Int32Value(shadow.TrusteeTime)))
		}
		if shadow.IsAbducted > 0 {
			props = append(props, ap("IsAbducted", Int32Value(shadow.IsAbducted)))
		}
		if shadow.WorkCloth != nil {
			for _, slot := range []string{"Cloth", "Hat", "Pants", "Shoes"} {
				if model := shadow.WorkCloth[slot]; model != "" {
					props = append(props, ap(slot, StringValue(model)))
				}
			}
		}
	}
	return withKeybindArchiveProps(props, keybindArchiveProps(state))
}

// AppearanceFrame 0x0D 玩家物化帧（进场首帧 0x0B 之后、位置帧之前——
// 52626 实证序 0x0B→0x0D→0x1F）：头部（对象 / 位置 / 保留区）＋ appearanceProps。
func AppearanceFrame(ctx Context) ([]byte, error) {
	state := ctx.State
	props := appearanceProps(ctx)

	msg := make([]byte, 63, 63+len(props)*10)
	msg[0] = 0x0D
	binary.LittleEndian.PutUint32(msg[1:], ctx.Identity.ObjectID)
	binary.LittleEndian.PutUint32(msg[5:], ctx.Identity.OwnerID)
	binary.LittleEndian.PutUint32(msg[9:], math.Float32bits(float32(state.Position[0])))
	binary.LittleEndian.PutUint32(msg[13:], math.Float32bits(float32(state.Position[1])))
	binary.LittleEndian.PutUint32(msg[17:], math.Float32bits(float32(state.Position[2])))
	binary.LittleEndian.PutUint32(msg[21:], math.Float32bits(float32(state.Position[3])))
	// [25:61] 保留区 36B 零（#25/#23 两会话均实证全零）。
	binary.LittleEndian.PutUint16(msg[61:], uint16(len(props)))
	for _, prop := range props {
		msg = appendProperty(msg, prop)
	}
	return msg, nil
}

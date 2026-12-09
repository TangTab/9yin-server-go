package entergen

// pkmode.go 攻击模式与攻击保护两件存档值的下发面（2026-12-08）。官服帧依据：
//
//	自己的建档   恒带 PKMode（登录形态 126 项里排在 Shoes 之后、FightData 之前；初始账号登陆-
//	             完整引导-女 #487），勾选着的 IsProtect* 才带、值 1（战斗-格挡 #122 的 297 项：
//	             PKMode=1 ArenaSide=1 IsProtectGuild/School/Friend/Good/GuildLeague=1）；
//	旁观者建档   恒带 PKMode（群战包 541 人：1×345 / 2×196，紧跟 HasLearnExtSkill），有杀气的
//	             另带 PKValue＋PKStep；IsProtect* 0 帧、IsRedName 0 帧——保护勾选只给自己；
//	切模式       旁观者收单属性 0x2D（PKMode=2 / 1 / 3 共 30 余帧，n=1）；
//	上行         C2S 291 [模式]（custom_set_pkmode）、293 [项, 勾]（custom_set_pkprotect）。
//
// 模式值按客户端 share__pk_define：1 和平 / 2 江湖 / 3 阵营（擂台、宗派战自动切）/
// 4 戕屠（不可主动切）。参考仓那一套（0 和平 / 1 江湖）是旧一代客户端的编号，不能照搬——
// 本仓旁观者建档此前写死 PKMode=1，在这套编号里是「人人和平」。

import "github.com/lizhanyin/9yin-server-go/internal/rolestate"

// PKModeOf 存档的攻击模式：0（旧档没设过）按和平。
func PKModeOf(state *rolestate.RoleState) byte {
	if state.PKMode == 0 {
		return 1
	}
	return state.PKMode
}

// PKModeName 模式的中文名（1 和平 / 2 江湖 / 3 阵营 / 4 戕屠）；其余回空。
func PKModeName(mode byte) string {
	switch mode {
	case 1:
		return "和平"
	case 2:
		return "江湖"
	case 3:
		return "阵营"
	case 4:
		return "戕屠"
	}
	return ""
}

// PKProtectProp 攻击保护的一项：C2S 293 的项号与玩家属性。
type PKProtectProp struct {
	Index int    // C2S 293 的项号（客户端勾选框的 DataSource，1..10）
	Name  string // 玩家属性（IsProtect*，int32）
	Label string // 勾选框文案
}

// pkProtectProps 攻击保护十项。1–7 的项号、文案与属性对得上三处：客户端 skin
// （form_main_player.xml 勾选框 DataSource 与同行的标签）、提示文案 tips_pkprotect_1..7、
// 官服档（格挡包里勾了 5/7/4/1/2 之后建档带 IsProtectGood/GuildLeague/Friend/Guild/School）。
// 8–10 是后加的三个勾选框：项号按 skin 里勾选框与标签的行位对出来（同势 / 中立 / 同服），
// 属性按属性表里 IsProtectGuildLeague 之后的声明序对应——这一段是推定，官服包里没人勾过。
var pkProtectProps = []PKProtectProp{
	{1, "IsProtectGuild", "帮会"},
	{2, "IsProtectSchool", "门派"},
	{3, "IsProtectCamp", "阵营"},
	{4, "IsProtectFriend", "好友"},
	{5, "IsProtectGood", "良民"},
	{6, "IsProtectOther", "群攻"},
	{7, "IsProtectGuildLeague", "联盟"},
	{8, "IsProtectJJGGForce", "同势"},
	{9, "IsProtectJJGGNeutral", "中立"},
	{10, "IsProtectActivityCamp", "同服"},
}

// PKProtectProps 攻击保护十项（项号升序）。
func PKProtectProps() []PKProtectProp {
	return append([]PKProtectProp(nil), pkProtectProps...)
}

// PKProtectPropOf 项号 → 属性（1..10 之外回 false）。
func PKProtectPropOf(index int) (PKProtectProp, bool) {
	for _, p := range pkProtectProps {
		if p.Index == index {
			return p, true
		}
	}
	return PKProtectProp{}, false
}

// pkProps 自己的 0x0D 属性区里的攻击模式与保护勾选：PKMode 恒带；勾着的保护项各一条
// （值 1）——没勾的不带（官服 126 项登录形态只有 PKMode，官服零省）。新手保护中的号在最
// 前多一条 FreshManProtect=1（int32；官服旁观者建档里紧排 HasLearnExtSkill / PKMode 之前：
// 战斗\npc.pcapng「公良佳雯」），不在保护里的号没有这一项（队伍.pcapng 新号首登 126 项）。
// 与单帧 / 旁观者建档同一组编码（PKMode 字节、IsProtect* int32）。
func pkProps(state *rolestate.RoleState) []IndexedProperty {
	props := make([]IndexedProperty, 0, 4)
	if rolestate.FreshManProtected(state) {
		props = append(props, FreshManProtectProp(true))
	}
	props = append(props, ap("PKMode", ByteValue(PKModeOf(state))))
	for _, p := range pkProtectProps {
		if state.PKProtect&(1<<uint(p.Index)) != 0 {
			props = append(props, ap(p.Name, Int32Value(1)))
		}
	}
	return props
}

// PKModeProp PKMode 一条（自己的单帧 0x10 与旁观者增量 0x2D 共用）。
func PKModeProp(mode byte) IndexedProperty {
	return ap("PKMode", ByteValue(mode))
}

// FreshManProtectProp 新手保护一条（int32）：on 为 1、否则 0。自己的 0x0D / 0x10 与旁观者
// 0x2D 共用——客户端的江湖钮只认这个属性（fight:IsFreshman＝FreshManProtect>0）。
func FreshManProtectProp(on bool) IndexedProperty {
	v := int32(0)
	if on {
		v = 1
	}
	return ap("FreshManProtect", Int32Value(v))
}

// PKProtectPropValue 一条保护项的 IsProtect*（自己的单帧 0x10）：on 为 1、否则 0。
func PKProtectPropValue(p PKProtectProp, on bool) IndexedProperty {
	v := int32(0)
	if on {
		v = 1
	}
	return ap(p.Name, Int32Value(v))
}

package entergen

// bystander.go 别的玩家在我这边怎么出现（官服群战包 F 盘副本定稿，2026-12-04；线型与
// 样本见 docs/official/群战包解码定版与受控机制勘误.md §九）：
//
//	进视口   0x28 Type=2 建档（本仓发 0x46 明文，与 NPC 建档 / 化身同壳）：
//	         [0x28][0x46][u32 帧长-1][u32 体长][obj u32][own u32][12×f32 变换块]
//	         [u32 标志][u16 属性数]{[下标 u16][值]…}，值编码同 0x10
//	外观变化 0x2D（ServerAllPropFrame）：只带变化的属性，不发 ShowEquipType
//	离开视口 0x0E（SceneRemoveObjectFrame）
//
// 建档带的是已解析的逐部位外观（与自己的 0x0D 同源，appearanceProps）：Cloth / Hair 恒发
// （Hair＝建角发型，装饰头模在位也不清，2026-12-09 订正）；其余部位在显示才发——空槽、服装
// 声明不渲染的帽 / 裤 / 鞋（cosmetic.go）不发；**帽位照自己的 0x0D 发：无帽回填发型时也发
// Hat＝发型**（官服无帽玩家的旁观者建档就是这个形；别人的对象只认 Hat 位——只带 Hair 是
// 光头，2026-12-08 订正）；ShowEquipType 只在
// 1 / 2 时发；WeaponMode / WeaponName 不进建档。**女性建档带 Sex=1**（Type 之后、Photo
// 之前；男不带——客户端给别人配骨骼 / 动作集 / 头认这一位）。属性序是官服序的子集（bystanderOrder）：与
// 群战包全部 1,592 帧玩家建档相容（任何一帧里都没有「本仓排在后的属性排在前面」）。
// 头部标志官服是位域（站立多为 0 / 0xa0000000，行进中末位为 1），本仓建档一律按站立 0，
// 行进靠随后的 0x21 位置帧；变换块 posA = posB = 当前位置、比例组为 0。

import (
	"encoding/binary"
	"math"
	"slices"
)

// bystanderOrder 官服玩家建档属性序里本仓发得出的那一部分（Name@178 宽串 …
// CurMaskCard@1398；下标一律按名经 clientdata 解析）。离线化身追加
// OfflineJobStep@1412 起（都在 CurMaskCard 之后，与官服序相容）。
//
// Sex 紧跟 Type（2026-12-08 补，此前漏了）：官服只在**女性**建档里带 Sex=1（群战包女 441 帧
// 全带、男 1,151 帧全不带——男＝0 省略，与「空槽一律不发」同一个口径）。客户端给「别人」
// 配骨骼 / 动作集 / 头认的就是这一位，不是 BodyType（官服形＋真机症状对照的结论）：女号
// 建档漏了它，别人眼里就是男号的骨架和头套一张女模型——真机「女角色的克隆人只有身体是
// 女的、动作和头都是男的、模型变形」。
var bystanderOrder = []string{
	"Name", "GuildKillLevel", "Mount", "CurRiderType", "Book", "Type", "Sex", "Photo", "Face", "Hair",
	"PowerLevel", "ActionSpeed", "BodyType", "BodyScale", "TitleID", "InteractStatus", "DropHeightPub",
	"Hat", "Cloth", "Pants", "Shoes", "Weapon", "ShotWeapon", "ActionSet", "ShowEquipType",
	"Cloak", "Waist",
	// 新手保护中的号才带（pkmode.go pkProps，与自己的 0x0D 同源）：官服建档里紧排 HasLearnExtSkill
	// 之前（战斗\npc.pcapng「公良佳雯」FreshManProtect=1）。
	"FreshManProtect", "HasLearnExtSkill", "PKMode", "LogicState", "HPRatio", "MPRatio",
	"ParryRatio", "HitHPRatio", "FacultyState", "FacultyStyle", "FacultyName", "LevelTitle",
	"CardDecorates", "OldCardDecorates", "CurMaskCard",
}

// bystanderShadowOrder 离线化身的追加属性（OfflineJobStep@1412 起都在
// CurMaskCard@1398 之后，与官服序相容；群战包观测序里没有离线角色，故单列
// ——TestBystanderOrderFollowsOfficial 只校验 bystanderOrder）。
var bystanderShadowOrder = []string{
	"OfflineJobStep", "OfflineJobId", "WorkCloth", "OffLineState", "TrusteeTime", "IsAbducted",
}

// BystanderOrder 官服玩家建档属性序的子集（名；测试对拍用）。
func BystanderOrder() []string {
	return append([]string(nil), bystanderOrder...)
}

// BystanderProps 别的玩家的建档属性表：值与自己的 0x0D 同源（appearanceProps 按名索引，
// 同名重出的后写覆盖）。外观部位原样取 0x0D 的——「在显示才发」在 appearanceProps 里统一管
// （空槽不发、服装声明不渲染的帽 / 裤 / 鞋不出），这里不另筛：2026-12-09 审查收掉了此处那张
// hidden 表，它与 0x0D 用的是同一个判据，0x0D 不出的部位这里本来就取不到。
func BystanderProps(ctx Context) []IndexedProperty {
	state := ctx.State
	own := map[string]IndexedProperty{}
	for _, p := range appearanceProps(ctx) {
		own[p.Name] = p
	}
	layers, hasLayers := CosmeticOf(&state)
	// 帽位无帽回填的发型**照发**（取的就是 0x0D 的 Hat）：官服无帽玩家的旁观者建档带 Hat＝发型
	// 模型（建号-03、npc、江湖禁地-暮色等 21 份流 70 人，含建号外观的
	// `Hair=g_hair1 Hat=g_hair1`），这一版客户端别人的对象只认 Hat 位。此前「帽位＝发型就不发、
	// Hair 已带发型」是推的，真机＝克隆人 / 别的玩家光头（2026-12-08 订正）。
	weapon, shot := weaponLooks(&state, layers, hasLayers)
	fixed := func(name string, value PropertyValue) (IndexedProperty, bool) {
		return IndexedProperty{Index: playerIdx(name), Name: name, Value: value}, true
	}
	pick := map[string]func() (IndexedProperty, bool){
		"GuildKillLevel": func() (IndexedProperty, bool) { return fixed("GuildKillLevel", Int32Value(1)) },
		"Book":           func() (IndexedProperty, bool) { return fixed("Book", StringValue(state.Book)) },
		"BodyType": func() (IndexedProperty, bool) {
			return fixed("BodyType", Int32Value(state.Body.EffectiveBodyType(state.Sex)))
		},
		"BodyScale": func() (IndexedProperty, bool) {
			return fixed("BodyScale", Float32Value(BodyScaleOf(state.Body.EffectiveBodyType(state.Sex))))
		},
		"InteractStatus":   func() (IndexedProperty, bool) { return fixed("InteractStatus", Int64Value(-1)) },
		"HasLearnExtSkill": func() (IndexedProperty, bool) { return fixed("HasLearnExtSkill", ByteValue(1)) },
		// PKMode 取档（与自己的 0x0D 同源）：官服建档恒带、紧跟 HasLearnExtSkill；此前这里写死 1
		// ——在这套编号里是「人人和平」（pkmode.go）。Hat / Cloth / Pants / Shoes 不设 pick：原样取
		// 0x0D 的（见上）。
		"Weapon":           func() (IndexedProperty, bool) { return fixed("Weapon", StringValue(weapon)) },
		"ShotWeapon":       func() (IndexedProperty, bool) { return fixed("ShotWeapon", StringValue(shot)) },
		"ActionSet":        func() (IndexedProperty, bool) { return fixed("ActionSet", StringValue(weaponActionSet(&state))) },
		"TitleID":          func() (IndexedProperty, bool) { return fixed("TitleID", Int32Value(state.TitleID)) },
		"OldCardDecorates": func() (IndexedProperty, bool) { return fixed("OldCardDecorates", StringValue(layers.Decorates)) },
		"CurMaskCard":      func() (IndexedProperty, bool) { return fixed("CurMaskCard", Int64Value(layers.MaskCard)) },
		// CurRiderType：骑乘中取会话态；没骑乘带持久值（官服建档近半数帧没有 Mount 却带它——
		// 下马不清；群战包 §9.2），没有（0）不发。
		"CurRiderType": func() (IndexedProperty, bool) {
			if p, ok := own["CurRiderType"]; ok {
				return p, true
			}
			return fixed("CurRiderType", Int32Value(ctx.RiderType))
		},
	}
	order := bystanderOrder
	if ctx.Shadow != nil {
		order = append(append([]string(nil), bystanderOrder...), bystanderShadowOrder...)
	}
	props := make([]IndexedProperty, 0, len(order))
	for _, name := range order {
		p, ok := own[name]
		if pick[name] != nil {
			p, ok = pick[name]()
		}
		if !ok || emptyString(p) || (name == "CurMaskCard" && p.Value.Int64 == 0) ||
			(name == "TitleID" && p.Value.Int32 == 0) || (name == "CurRiderType" && p.Value.Int32 == 0) ||
			// Sex 只在女性建档里带（1）；男＝0 不发（官服形，见 bystanderOrder）。
			(name == "Sex" && p.Value.Byte == 0) {
			continue
		}
		props = append(props, p)
	}
	return props
}

// BodyScaleSource 体型的缩放（宿主接 share/rule/player_body.ini；nil＝常服 1、
// 萝莉 / 正太 0.75——与参考服 body_size.go 的内建兜底同值）。
var BodyScaleSource func(bodyType int32) float32

// BodyScaleOf 体型的缩放。
func BodyScaleOf(bodyType int32) float32 {
	if BodyScaleSource != nil {
		return BodyScaleSource(bodyType)
	}
	if bodyType == 3 || bodyType == 4 {
		return 0.75
	}
	return 1
}

// emptyString 串值属性且为空（空槽的 Weapon / ShotWeapon / ActionSet / CardDecorates 不发）。
func emptyString(p IndexedProperty) bool {
	return (p.Value.kind == 7 || p.Value.kind == 8) && p.Value.Text == "" && p.Value.WideText == ""
}

// BystanderFrame 别的玩家的 0x28 Type=2 建档帧（0x46 明文，头与 NPC 建档同壳）。
func BystanderFrame(ctx Context) ([]byte, error) {
	props := BystanderProps(ctx)
	state := ctx.State
	x, y, z := float32(state.Position[0]), float32(state.Position[1]), float32(state.Position[2])
	orient := float32(state.Position[3])
	body := make([]byte, 0, 96+len(props)*12)
	body = binary.LittleEndian.AppendUint32(body, ctx.Identity.ObjectID)
	body = binary.LittleEndian.AppendUint32(body, ctx.Identity.OwnerID)
	for _, f := range [12]float32{x, y, z, orient, x, y, z, orient, 0, 0, 0, 0} {
		body = binary.LittleEndian.AppendUint32(body, math.Float32bits(f))
	}
	body = binary.LittleEndian.AppendUint32(body, 0) // 标志：站立
	body = binary.LittleEndian.AppendUint16(body, uint16(len(props)))
	for _, prop := range props {
		body = appendProperty(body, prop)
	}
	frame := make([]byte, 10, 10+len(body))
	frame[0], frame[1] = 0x28, 0x46
	binary.LittleEndian.PutUint32(frame[2:], uint32(len(body)+9)) // 帧长-1
	binary.LittleEndian.PutUint32(frame[6:], uint32(len(body)))
	return append(frame, body...), nil
}

// bystanderLookNames 建档属性里会随穿脱 / 切档 / 装饰卡 / 上下马变化的那一部分——官服运行期
// 外观增量（0x2D）就在这里面（换武器、换卡牌套装、切全身身份装、披风腰饰背饰、面具、上下马）。
// BodyType / BodyScale 是小体格变形那一下（参考服只给本人重推、旁人靠重进场景才看得到；
// 本仓一并推给旁观者——2026-12-09 起补，未真机），位次按建档序（CurRiderType 之后、Hat 之前）。
var bystanderLookNames = []string{
	"Mount", "CurRiderType", "BodyType", "BodyScale", "Hat", "Cloth", "Pants", "Shoes", "Weapon", "ShotWeapon", "ActionSet",
	"Cloak", "Waist", "CardDecorates", "OldCardDecorates", "CurMaskCard",
}

// BystanderLookNames 会经 0x2D 推给旁观者的外观属性名（宿主 diff 用）。
func BystanderLookNames() []string {
	return append([]string(nil), bystanderLookNames...)
}

// BystanderLook 建档属性里会变的那一部分（序同建档；不在显示的部位不在表里）。
func BystanderLook(ctx Context) []IndexedProperty {
	props := BystanderProps(ctx)
	out := make([]IndexedProperty, 0, len(bystanderLookNames))
	for _, p := range props {
		if slices.Contains(bystanderLookNames, p.Name) {
			out = append(out, p)
		}
	}
	return out
}

// BystanderClear 外观部位撤掉 / 被服装盖住不渲染后推给旁观者的清空值：串一律回空串（官服切
// 全身身份装时显式清帽；本人那一侧同一份外观值的帽 / 裤 / 鞋也是空串，大号服装切换
// t=26.944——不是空槽的裸身 000 族）、CurMaskCard 回 0。以下给 false：
// Cloth 恒发；CurRiderType 官服下马不清（宿主只从快照里摘掉）；不是外观部位的属性；
// BodyType / BodyScale 恒发且是数值（int32 / f32），没有「清空」一说。
func BystanderClear(name string) (IndexedProperty, bool) {
	if name == "Cloth" || name == "CurRiderType" || name == "BodyType" || name == "BodyScale" {
		return IndexedProperty{}, false
	}
	for _, n := range bystanderLookNames {
		if n == name {
			switch name {
			case "CurMaskCard":
				return IndexedProperty{Index: playerIdx(name), Name: name, Value: Int64Value(0)}, true
			}
			return IndexedProperty{Index: playerIdx(name), Name: name, Value: StringValue("")}, true
		}
	}
	return IndexedProperty{}, false
}

// PropWire 属性按线型编码后的字节（外观快照逐属性比对用）。
func PropWire(p IndexedProperty) string {
	return string(appendProperty(nil, p))
}

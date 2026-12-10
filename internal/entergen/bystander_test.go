package entergen

// bystander_test.go 别的玩家在我这边的建档帧（0x28 Type=2）与外观增量（0x2D）：
// 属性序与官服玩家建档相容、外观部位「在显示才发」；0x2D 编码器对官服抓包样本逐字节对拍
// （群战包 F 盘副本 7072 线，docs/official/群战包解码定版与受控机制勘误.md §九）。

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"slices"
	"testing"
	"unicode/utf16"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// officialBystanderOrder 官服玩家建档的属性序（群战包 1,592 帧里出现过的属性名按相容序；
// 只留名，不带值）。bystanderOrder 必须是它的子序列。Sex 只在女性建档里出现（女 441 帧全带、
// 男 1,151 帧全不带），恒在 Type 之后、Photo 之前（2026-12-08 `tmp/botsex` 的 sextab 交叉）。
// FreshManProtect 只在处于新手保护的号上出现，紧排 HasLearnExtSkill 之前（战斗\npc.pcapng
// 「公良佳雯」建档；2026-12-08 补）。
var officialBystanderOrder = []string{
	"Name", "GuildKillLevel", "GuildName", "GuildTitle", "GuildMemberAuthStep", "GuildMemberAuthSubStep",
	"Mount", "CurRiderType", "NewTerritoryCampIndex", "NewTerritoryPKVal", "Book", "NLBOriginLevel", "Type",
	"Sex", "Photo", "Face", "Hair", "School", "LeaveSchoolType", "LastSchool", "PowerLevel", "ActionSpeed",
	"OperateMode", "Saddle", "BodySize", "BodyType", "BodyScale", "BodyFace", "CharacterFlag",
	"CharacterValue", "TitleID", "InteractStatus", "DropHeightPub", "Hat", "Cloth", "Pants", "Shoes",
	"Weapon", "ShotWeapon", "ActionSet", "ShowEquipType", "Cloak", "Waist", "FreshManProtect", "HasLearnExtSkill", "PKMode",
	"ArenaSide", "LogicState", "HPRatio", "MPRatio", "InParry", "ParryRatio", "HitHPRatio", "MoraleLevel",
	"HasLearnJob", "FacultyState", "FacultyStyle", "FacultyName", "ExtFacultyName", "LevelTitle",
	"CardDecorates", "OldCardDecorates", "CurMaskCard",
}

// decodeWireProp 按官方线型解一条属性（下标按表取类型）→ 属性与剩余字节。
func decodeWireProp(t *testing.T, body []byte) (IndexedProperty, []byte) {
	t.Helper()
	if len(body) < 2 {
		t.Fatalf("属性区截断")
	}
	index := binary.LittleEndian.Uint16(body)
	body = body[2:]
	entry, ok := clientdata.PropertyByIndex(int(index))
	if !ok {
		t.Fatalf("属性号 %d 不在表里", index)
	}
	var value PropertyValue
	switch entry.Type {
	case clientdata.WireByte:
		value, body = ByteValue(body[0]), body[1:]
	case clientdata.WireWord:
		value, body = WordValue(binary.LittleEndian.Uint16(body)), body[2:]
	case clientdata.WireInt32:
		value, body = Int32Value(int32(binary.LittleEndian.Uint32(body))), body[4:]
	case clientdata.WireInt64:
		value, body = Int64Value(int64(binary.LittleEndian.Uint64(body))), body[8:]
	case clientdata.WireFloat32:
		value, body = Float32Value(math.Float32frombits(binary.LittleEndian.Uint32(body))), body[4:]
	case clientdata.WireString, clientdata.WireWideString:
		size := int(binary.LittleEndian.Uint32(body))
		raw := body[4 : 4+size]
		body = body[4+size:]
		text := string(bytes.TrimRight(raw, "\x00"))
		if entry.Type == clientdata.WireString {
			value = StringValue(text)
		} else {
			// 宽串线长＝UTF-16 码元字节数＋NUL：按码元解回 Go 串（WideValue 存的是 UTF-8 文本）。
			units := make([]uint16, 0, len(raw)/2)
			for i := 0; i+1 < len(raw); i += 2 {
				if unit := binary.LittleEndian.Uint16(raw[i:]); unit != 0 {
					units = append(units, unit) // 去掉尾 NUL
				}
			}
			value = WideValue(string(utf16.Decode(units)))
		}
	case clientdata.WireObject:
		value, body = ObjectValue(binary.LittleEndian.Uint32(body), binary.LittleEndian.Uint32(body[4:])), body[8:]
	default:
		t.Fatalf("%s 线型 %d 测试不会解", entry.Name, entry.Type)
	}
	return IndexedProperty{Index: index, Name: entry.Name, Value: value}, body
}

// decodeBystanderFrame 0x28 0x46 建档帧 → obj / own / 变换块 / 标志 / 属性表（整帧尾齐）。
func decodeBystanderFrame(t *testing.T, frame []byte) (obj, own uint32, floats [12]float32, flag uint32, props []IndexedProperty) {
	t.Helper()
	if len(frame) < 62 || frame[0] != 0x28 || frame[1] != 0x46 {
		t.Fatalf("不是 0x28 0x46 帧: %x", frame[:min(len(frame), 16)])
	}
	bodyLen := int(binary.LittleEndian.Uint32(frame[6:]))
	if bodyLen+10 != len(frame) || int(binary.LittleEndian.Uint32(frame[2:])) != bodyLen+9 {
		t.Fatalf("帧长/体长不符: len=%d 头=%x", len(frame), frame[:10])
	}
	body := frame[10:]
	obj, own = binary.LittleEndian.Uint32(body), binary.LittleEndian.Uint32(body[4:])
	for i := range floats {
		floats[i] = math.Float32frombits(binary.LittleEndian.Uint32(body[8+i*4:]))
	}
	flag = binary.LittleEndian.Uint32(body[56:])
	rest := body[62:]
	for i, n := 0, int(binary.LittleEndian.Uint16(body[60:])); i < n; i++ {
		var p IndexedProperty
		p, rest = decodeWireProp(t, rest)
		props = append(props, p)
	}
	if len(rest) != 0 {
		t.Fatalf("属性区尾残留 %d 字节", len(rest))
	}
	return obj, own, floats, flag, props
}

func propNames(props []IndexedProperty) []string {
	out := make([]string, len(props))
	for i, p := range props {
		out[i] = p.Name
	}
	return out
}

func mustBystanderFrame(t *testing.T, ctx Context) []byte {
	t.Helper()
	frame, err := BystanderFrame(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return frame
}

func mustBystanderProps(t *testing.T, ctx Context) []IndexedProperty {
	t.Helper()
	_, _, _, _, props := decodeBystanderFrame(t, mustBystanderFrame(t, ctx))
	return props
}

// inOrder 属性名序列按序表出现（不重、不乱）。
func inOrder(names, order []string) bool {
	rank := map[string]int{}
	for i, name := range order {
		rank[name] = i
	}
	last := -1
	for _, name := range names {
		r, ok := rank[name]
		if !ok || r <= last {
			return false
		}
		last = r
	}
	return true
}

// 建档属性序是官服序的子序列；与自己的 0x0D 同源的项逐字节相同；外观部位「在显示才发」。
func TestBystanderFrameShape(t *testing.T) {
	cardLayers(t, nil)
	ctx := testContext(t)
	ctx.Identity = Identity{ObjectID: 0x0E03AA67, OwnerID: 0x0768AE2F, Sequence: 7}
	ctx.State.Position = [4]float64{341.93, 17.7, 733.85, 0.92}
	obj, own, floats, flag, props := decodeBystanderFrame(t, mustBystanderFrame(t, ctx))
	if obj != ctx.Identity.ObjectID || own != ctx.Identity.OwnerID {
		t.Fatalf("obj/own=%08x/%08x", obj, own)
	}
	if floats != [12]float32{341.93, 17.7, 733.85, 0.92, 341.93, 17.7, 733.85, 0.92, 0, 0, 0, 0} || flag != 0 {
		t.Fatalf("变换块/标志=%v flag=%08x", floats, flag)
	}
	names := propNames(props)
	if !inOrder(names, BystanderOrder()) {
		t.Fatalf("建档属性序乱了：%v", names)
	}
	// 与 0x0D 同源：从 0x0D 属性表取值的项逐字节相同。
	ownProps := map[string]IndexedProperty{}
	for _, p := range appearanceProps(ctx) {
		ownProps[p.Name] = p
	}
	for _, name := range []string{"Name", "Type", "Photo", "Face", "Hair", "Cloth", "Pants", "Shoes", "PowerLevel", "DropHeightPub", "HPRatio"} {
		i := slices.Index(names, name)
		if i < 0 {
			t.Fatalf("建档缺 %s：%v", name, names)
		}
		if PropWire(props[i]) != PropWire(ownProps[name]) {
			t.Fatalf("%s 与 0x0D 不同源：建档=%x 0x0D=%x", name, PropWire(props[i]), PropWire(ownProps[name]))
		}
	}
	// 常量项按官服线型。
	for name, want := range map[string]PropertyValue{
		"GuildKillLevel": Int32Value(1), "BodyType": Int32Value(2), "BodyScale": Float32Value(1),
		"InteractStatus": Int64Value(-1), "HasLearnExtSkill": ByteValue(1), "PKMode": ByteValue(1), "ActionSpeed": Float32Value(1),
	} {
		i := slices.Index(names, name)
		if i < 0 || PropWire(props[i]) != PropWire(IndexedProperty{Index: playerIdx(name), Name: name, Value: want}) {
			t.Fatalf("%s 编码不对：%v", name, names)
		}
	}
	// 没穿武器 / 没有装饰层：Weapon / ActionSet 不发；档位 0 不发 ShowEquipType；WeaponMode
	// 不进建档。没帽时 Hat **发**（＝回填的发型，与 0x0D 同源——官服无帽玩家的旁观者建档就
	// 是这个形，TestBystanderHatBackfillsHair）。
	for _, name := range []string{"Weapon", "ActionSet", "ShotWeapon", "ShowEquipType", "CurMaskCard", "Cloak", "Waist", "CardDecorates", "WeaponMode"} {
		if slices.Contains(names, name) {
			t.Fatalf("没穿武器 / 没有装饰层时不该有 %s：%v", name, names)
		}
	}
	hat := slices.Index(names, "Hat")
	if hat < 0 || PropWire(props[hat]) != PropWire(ownProps["Hat"]) {
		t.Fatalf("没帽时建档的 Hat 应＝0x0D 的 Hat（回填发型）：建档=%v", names)
	}

	// 整套声明帽裤鞋都不渲染＋档位 1：ShowEquipType=1、衣＝整套，裤 / 鞋 / 帽不发。
	cardLayers(t, func(*rolestate.RoleState) CosmeticLayers {
		return CosmeticLayers{Suit: map[string]string{"Cloth": `obj\char\b_tiejiang01\b_tiejiang01`},
			SuitHidden: map[string]bool{"Hat": true, "Pants": true, "Shoes": true}}
	})
	ctx.State.ShowEquipType = 1
	props = mustBystanderProps(t, ctx)
	names = propNames(props)
	for _, name := range []string{"Pants", "Shoes", "Hat"} {
		if slices.Contains(names, name) {
			t.Fatalf("整体装盖住的 %s 不该进建档：%v", name, names)
		}
	}
	if !slices.Contains(names, "ShowEquipType") {
		t.Fatalf("档位 1 应带 ShowEquipType：%v", names)
	}
	// 自己的 0x0D 同样不带被盖住的帽 / 裤 / 鞋：不渲染 ≠ 空槽基线（空槽基线是江湖装的默认装，
	// 带上就是把默认装并进身份装档；官服档位 1 整套建档 9 帧没有 Hat、Hair 照带），运行期
	// 单值帧回空串（大号服装切换 t=26.944：切北原身份装，帽 / 裤 / 鞋三个单值帧都是空串）。
	for _, p := range appearanceProps(ctx) {
		if p.Name == "Pants" || p.Name == "Shoes" || p.Name == "Hat" {
			t.Fatalf("整体装盖住的 %s 不该进 0x0D：%q", p.Name, p.Value.Text)
		}
	}
	for slot, name := range map[int]string{EquipSlotPants: "Pants", EquipSlotShoes: "Shoes", EquipSlotHat: "Hat"} {
		if got := EquipSlotModel(&ctx.State, slot); got != "" {
			t.Fatalf("整体装盖住的 %s 单值帧=%q want 空串", name, got)
		}
	}

	// 时装档：帽卡 / 披风卡 / 腰饰卡 / 背饰卡 / 面具卡都进建档（OldCardDecorates 同值）。
	cardLayers(t, func(*rolestate.RoleState) CosmeticLayers {
		return CosmeticLayers{
			Cards:     map[string]string{"Hat": `obj\char\b_card\hat09`},
			Cloak:     "cloak_1",
			Waist:     "waist_1",
			Decorates: "back:back_1;Arm:arm_5",
			MaskCard:  310,
		}
	})
	ctx.State.ShowEquipType = 2
	props = mustBystanderProps(t, ctx)
	names = propNames(props)
	if !inOrder(names, BystanderOrder()) {
		t.Fatalf("时装档建档属性序乱了：%v", names)
	}
	for name, want := range map[string]PropertyValue{
		"Hat":              StringValue(`obj\char\b_card\hat09`),
		"ShowEquipType":    ByteValue(2),
		"Cloak":            StringValue("cloak_1"),
		"Waist":            StringValue("waist_1"),
		"CardDecorates":    StringValue("back:back_1;Arm:arm_5"),
		"OldCardDecorates": StringValue("back:back_1;Arm:arm_5"),
		"CurMaskCard":      Int64Value(310),
	} {
		k := slices.Index(names, name)
		if k < 0 || PropWire(props[k]) != PropWire(IndexedProperty{Index: playerIdx(name), Name: name, Value: want}) {
			t.Fatalf("时装档 %s 不对：%v", name, names)
		}
	}

	// BystanderLook 只取会变的外观项（序同建档；BodyType / BodyScale 是小体格变形那一下，
	// 2026-12-09 起补）；BystanderClear 给清空值——串一律回空串
	// （官服切全身身份装时显式清帽；被整体装盖住的裤 / 鞋同样回空串，不是空槽的裸身 000 族）、
	// 面具回 0，Cloth 恒发没有。
	look := propNames(BystanderLook(ctx))
	if !slices.Equal(look, []string{"BodyType", "BodyScale", "Hat", "Cloth", "Pants", "Shoes", "Cloak", "Waist", "CardDecorates", "OldCardDecorates", "CurMaskCard"}) {
		t.Fatalf("BystanderLook=%v", look)
	}
	for name, clear := range map[string]PropertyValue{
		"Hat": StringValue(""), "Pants": StringValue(""), "Shoes": StringValue(""), "CurMaskCard": Int64Value(0),
	} {
		p, ok := BystanderClear(name)
		if !ok || PropWire(p) != PropWire(IndexedProperty{Index: playerIdx(name), Name: name, Value: clear}) {
			t.Fatalf("BystanderClear(%s)=%+v ok=%v", name, p, ok)
		}
	}
	if _, ok := BystanderClear("Cloth"); ok {
		t.Fatal("Cloth 恒发，不该有清空值")
	}
	for _, name := range []string{"BodyType", "BodyScale"} {
		if _, ok := BystanderClear(name); ok {
			t.Fatalf("%s 恒发且是数值，不该有清空值", name)
		}
	}

	// CurRiderType：没骑乘带持久值（官服建档近半数帧没有 Mount 却带它——下马不清；群战包
	// §9.2），0 不发；骑乘中取 0x0D 的会话值；位置在官服序里（Mount 之后、Book 之前）。
	for _, rider := range []int32{0, 3} {
		ctx.RiderType = rider
		props = mustBystanderProps(t, ctx)
		names = propNames(props)
		i := slices.Index(names, "CurRiderType")
		if rider == 0 {
			if i >= 0 {
				t.Fatalf("没有持久值不该发 CurRiderType：%v", names)
			}
			continue
		}
		if i < 0 || PropWire(props[i]) != PropWire(IndexedProperty{Index: playerIdx("CurRiderType"), Name: "CurRiderType", Value: Int32Value(rider)}) {
			t.Fatalf("CurRiderType=%d 的建档不对：%v", rider, names)
		}
		if !inOrder(names, BystanderOrder()) || slices.Index(names, "Mount") >= 0 {
			t.Fatalf("带 CurRiderType 的建档属性序乱了 / 多了 Mount：%v", names)
		}
	}
	ctx.Ride = &RideInfo{Mount: "mount_9513", NewRideID: 9513, CurRiderType: 4, Speed: 15}
	props = mustBystanderProps(t, ctx)
	names = propNames(props)
	i := slices.Index(names, "CurRiderType")
	if i < 0 || PropWire(props[i]) != PropWire(IndexedProperty{Index: playerIdx("CurRiderType"), Name: "CurRiderType", Value: Int32Value(4)}) ||
		!inOrder(names, BystanderOrder()) {
		t.Fatalf("骑乘中 CurRiderType 应取会话值 4：%v", names)
	}
	// 骑乘是会变的外观项：进 BystanderLook；下马不清（没有清空值）。
	ctx.RiderType = 0
	if !slices.Contains(propNames(BystanderLook(ctx)), "CurRiderType") {
		t.Fatal("骑乘中 CurRiderType 应进 BystanderLook")
	}
	if _, ok := BystanderClear("CurRiderType"); ok {
		t.Fatal("CurRiderType 下马不清，不该有清空值")
	}
}

// bystanderOrder 是官服玩家建档属性序的子序列（官服序由群战包 1,592 帧两两相容性校验得来，
// 见 docs/official/群战包解码定版与受控机制勘误.md §9.2）。
func TestBystanderOrderFollowsOfficial(t *testing.T) {
	if !inOrder(BystanderOrder(), officialBystanderOrder) {
		t.Fatalf("bystanderOrder 不是官服玩家建档属性序的子序列：%v", BystanderOrder())
	}
}

// TestBystanderFemaleCarriesSex 女性建档带 Sex=1、男不带（官服形：群战包女 441 帧全带、男 1,151 帧
// 全不带）；位置恒在 Type 之后、Photo 之前；与自己的 0x0D 的 Sex 同源。客户端给「别人」的性别就
// 看这一位——客户端 role_composite.lua 对 Type=2 的场景对象是 `sex = 0; if FindProp("Sex") then
// sex = QueryProp("Sex")`：没有 Sex 即按 0（男）处理。漏了它，女号在别人眼里是男号的骨架、动作和
// 头套一张女模型（真机 2026-12-08：女角色的克隆人只有身体是女的、动作和头都是男的、模型变形）。
// 离线化身（带 Shadow）同一条链，一并守。BodyType 的男女映射（男 2 / 女 1）同批官服帧定版。
func TestBystanderFemaleCarriesSex(t *testing.T) {
	cardLayers(t, nil)
	check := func(t *testing.T, ctx Context, female bool) {
		t.Helper()
		props := mustBystanderProps(t, ctx)
		names := propNames(props)
		order := officialBystanderOrder
		if ctx.Shadow != nil { // 离线化身的尾段属性官服序夹具里没有（单列校验）：按本仓的全序查
			order = append(append([]string(nil), BystanderOrder()...), "OfflineJobStep", "OfflineJobId", "OffLineState", "TrusteeTime", "IsAbducted")
		}
		if !inOrder(names, order) {
			t.Fatalf("建档属性序乱了：%v", names)
		}
		i := slices.Index(names, "Sex")
		if !female {
			if i >= 0 {
				t.Fatalf("男号建档不该带 Sex（官服男 1,151 帧全不带）：%v", names)
			}
			return
		}
		if i <= 0 || names[i-1] != "Type" || i+1 >= len(names) || names[i+1] != "Photo" {
			t.Fatalf("女号建档的 Sex 应紧跟 Type、排在 Photo 前：%v", names)
		}
		if props[i].Value.Byte != 1 || props[i].Index != playerIdx("Sex") {
			t.Fatalf("女号建档的 Sex=%+v，want 下标 %d 值 1", props[i], playerIdx("Sex"))
		}
		// 与自己的 0x0D 同源（本人的物化帧一直是对的：别的客户端眼里的她不对，就是这里漏了）。
		// 0x0D 里必须真有这一项、且逐字节相同——只比「出现过的」会让缺项静默通过。
		same := false
		for _, p := range appearanceProps(ctx) {
			if p.Name == "Sex" {
				same = PropWire(p) == PropWire(props[i])
			}
		}
		if !same {
			t.Fatalf("建档的 Sex 与 0x0D 不同源（或 0x0D 没有 Sex）：建档=%x", PropWire(props[i]))
		}
		if j := slices.Index(names, "BodyType"); j < 0 || props[j].Value.Int32 != 1 {
			t.Fatalf("女号建档的 BodyType 应为 1：%v", names)
		}
	}
	check(t, testContext(t), false)
	state, err := rolestate.BuildRoleState(rolestate.DefaultBook, 2, `icon\players\girl01_create.png`, 0)
	if err != nil || state.Sex != 2 {
		t.Fatalf("build female role state: %v sex=%d", err, state.Sex)
	}
	ctx := testContext(t)
	ctx.State = state
	check(t, ctx, true)
	ctx.Shadow = &ShadowInfo{LogicState: 106, JobID: "LX_001_001", JobStep: 2, OffLineState: 21}
	check(t, ctx, true)
}

// TestBystanderHatBackfillsHair 没帽时旁观者建档带 Hat＝回填的发型（与自己的 0x0D 同源）。官服形：
// 无帽玩家的旁观者建档 `Hair=g_hair1 Hat=g_hair1`（建号-03、npc、江湖禁地-暮色等 21 份线路流
// 70 人，tmp/botsex/tools/hatscan），帽位被整体装盖住才不带。此前「帽位＝发型就不发、Hair 已带
// 发型」是推的——这一版客户端别人的对象只认 Hat 位，真机＝克隆人 / 别的玩家光头（2026-12-08
// 20:55 会话：克隆人建档有 Hair 没 Hat，本人的 0x0D 两项都有、只有本人有头发）。离线化身同链。
func TestBystanderHatBackfillsHair(t *testing.T) {
	const (
		hairG    = `obj\char\g_hair\g_hair1`
		hatModel = `obj\char\g_festival_1_62\g_helmet_1_62`
	)
	cardLayers(t, nil)
	state, err := rolestate.BuildRoleState(rolestate.DefaultBook, 2, `icon\players\girl01_create.png`, 0)
	if err != nil {
		t.Fatalf("build female role state: %v", err)
	}
	for len(state.Appearance) < 5 { // 外观槽 [4]＝发型
		state.Appearance = append(state.Appearance, "")
	}
	state.Appearance[4] = hairG
	ctx := testContext(t)
	ctx.State = state
	// hatProps 建档里的 Hair / Hat：两项都得在、Hair 在前且恒为建号发型（装饰头模在位也不清——官服
	// 建档 Hair 恒发）、Hat 同 want 且与自己的 0x0D 逐字节同。
	hatProps := func(t *testing.T, ctx Context, wantHat string) {
		t.Helper()
		_, _, _, _, props := decodeBystanderFrame(t, mustBystanderFrame(t, ctx))
		names := propNames(props)
		order := officialBystanderOrder
		if ctx.Shadow != nil { // 离线化身的尾段属性官服序夹具里没有：按本仓的全序查
			order = append(append([]string(nil), BystanderOrder()...), "OfflineJobStep", "OfflineJobId", "OffLineState", "TrusteeTime", "IsAbducted")
		}
		i, j := slices.Index(names, "Hair"), slices.Index(names, "Hat")
		if j < 0 || props[j].Value.Text != wantHat {
			t.Fatalf("建档的 Hat=%q，want %q：%v", propTextOf(props, "Hat"), wantHat, names)
		}
		if !inOrder(names, order) || j < i {
			t.Fatalf("建档属性序乱了（Hair 应在 Hat 前）：%v", names)
		}
		if hair := HairModel(&ctx.State); i < 0 || props[i].Value.Text != hair {
			t.Fatalf("建档的 Hair=%q，want 建号发型 %q：%v", propTextOf(props, "Hair"), hair, names)
		}
		same := false
		for _, p := range appearanceProps(ctx) {
			if p.Name == "Hat" {
				same = PropWire(p) == PropWire(props[j])
			}
		}
		if !same {
			t.Fatalf("建档的 Hat 与 0x0D 不同源（或 0x0D 没有 Hat）：建档=%s", PropWire(props[j]))
		}
	}
	lookHat := func(ctx Context) (IndexedProperty, bool) {
		for _, p := range BystanderLook(ctx) {
			if p.Name == "Hat" {
				return p, true
			}
		}
		return IndexedProperty{}, false
	}
	// 没帽、宿主没登记装饰层：Hat＝发型。
	hatProps(t, ctx, hairG)
	if p, ok := lookHat(ctx); !ok || p.Value.Text != hairG {
		t.Fatalf("没帽时 BystanderLook 的 Hat 应＝发型（脱帽后 diff 推的就是它）：ok=%v %+v", ok, p)
	}
	// 登记了装饰层但没给头模：不变。
	cardLayers(t, func(*rolestate.RoleState) CosmeticLayers { return CosmeticLayers{} })
	hatProps(t, ctx, hairG)
	// 帽件没有外观数据：仍显发型。
	t.Cleanup(func() { SetEquipLooks(nil) })
	SetEquipLooks(func(configID string, sex int) (EquipLook, bool) { return EquipLook{}, false })
	ctx.State.Equips = append(ctx.State.Equips, rolestate.EquipItem{Slot: EquipSlotHat, ConfigID: "helmet_60501"})
	hatProps(t, ctx, hairG)
	// 帽件有外观数据：Hat＝帽模型，Hair 不动（官服戴帽抓包：op10 单推 Hat=帽模型、Hair 不动）。
	SetEquipLooks(func(configID string, sex int) (EquipLook, bool) {
		if configID == "helmet_60501" {
			return EquipLook{Model: hatModel}, true
		}
		return EquipLook{}, false
	})
	hatProps(t, ctx, hatModel)
	if p, ok := lookHat(ctx); !ok || p.Value.Text != hatModel {
		t.Fatalf("戴帽时 BystanderLook 的 Hat 应＝帽模型：ok=%v %+v", ok, p)
	}
	// 脱帽：回到 Hat＝发型——非空值，不走清空值（清空值是给「被整体装盖住」的）。
	ctx.State.Equips = ctx.State.Equips[:len(ctx.State.Equips)-1]
	hatProps(t, ctx, hairG)
	if p, ok := lookHat(ctx); !ok || p.Value.Text != hairG {
		t.Fatalf("脱帽后 BystanderLook 的 Hat 应＝发型：ok=%v %+v", ok, p)
	}
	if clear, ok := BystanderClear("Hat"); !ok || clear.Value.Text != "" {
		t.Fatalf("BystanderClear(Hat) 应仍是空串（只给被服装盖住的帽位用）：%+v", clear)
	}
	// 头模卡在位：Hat＝头模，**Hair 照带**（建号发型）——官服建档 Hair 恒发（群战包 541 人全带，戴
	// 卡牌 / 整套头模的也带）、运行期从不碰它（0x10 / 0x2D / 0x2E 共 24.6 万条对象条目 0 条）；
	// 2026-12-09 用户裁决「改」，此前这里清 Hair（12-03 照参考服做的）。
	const headCard = `obj\char\g_card\g_card_hat01`
	cardLayers(t, func(*rolestate.RoleState) CosmeticLayers {
		return CosmeticLayers{Cards: map[string]string{"Hat": headCard}}
	})
	hatProps(t, ctx, headCard)
	// 帽位被整体装盖住：Hat 不发、Hair 照带（官服档位 1 整套建档没有 Hat、Hair 照带）。
	cardLayers(t, func(*rolestate.RoleState) CosmeticLayers {
		return CosmeticLayers{Suit: map[string]string{"Cloth": `obj\char\g_wudang09\g_wudang09`}, SuitHidden: map[string]bool{"Hat": true}}
	})
	if _, _, _, _, props := decodeBystanderFrame(t, mustBystanderFrame(t, ctx)); slices.Contains(propNames(props), "Hat") ||
		propTextOf(props, "Hair") != hairG {
		t.Fatalf("整体装盖住的 Hat 不该进建档、Hair 照带：%v", propNames(props))
	}
	// 男号同一条规则；离线化身同一条链。
	cardLayers(t, nil)
	male := testContext(t)
	hairB := HairModel(&male.State)
	hatProps(t, male, hairB)
	ctx.Shadow = &ShadowInfo{LogicState: 106, JobID: "LX_001_001", JobStep: 2, OffLineState: 21}
	hatProps(t, ctx, hairG)
}

// propTextOf 属性表里某一项的串值（没有给空串；断言消息用）。
func propTextOf(props []IndexedProperty, name string) string {
	for _, p := range props {
		if p.Name == name {
			return p.Value.Text
		}
	}
	return ""
}

// 0x2D 编码器对官服抓包样本逐字节对拍：解出属性表再编码，应还原原帧（串 / 空串 /
// int64 / 下标按全表）。样本 A＝换武器（BufferInfo9 空串 + ActionSet + Weapon + Waist +
// CardDecorates，t=2947.007）；样本 B＝换卡牌套装（SpecialCards=284 + 装饰 + 衣裤鞋，
// t=3226.690）。
func TestServerAllPropFrameOfficialGolden(t *testing.T) {
	for _, sample := range []struct {
		file  string
		names []string
	}{
		{"official_bystander_0x2d.bin", []string{"BufferInfo9", "ActionSet", "Weapon", "Waist", "CardDecorates"}},
		{"official_bystander_0x2d_b.bin", []string{"SpecialCards", "Waist", "CardDecorates", "Cloth", "Pants", "Shoes", "OldCardDecorates", "Weapon"}},
	} {
		frame, err := os.ReadFile("testdata/" + sample.file)
		if err != nil {
			t.Fatal(err)
		}
		if frame[0] != 0x2D || binary.LittleEndian.Uint16(frame[1:]) != 1 {
			t.Fatalf("%s 不是单对象的 0x2D 帧: %x", sample.file, frame[:8])
		}
		body := frame[3:]
		entry := AllPropEntry{ObjectID: binary.LittleEndian.Uint32(body), OwnerID: binary.LittleEndian.Uint32(body[4:])}
		n := int(binary.LittleEndian.Uint16(body[8:]))
		rest := body[10:]
		var names []string
		for i := 0; i < n; i++ {
			var p IndexedProperty
			p, rest = decodeWireProp(t, rest)
			entry.Props = append(entry.Props, p)
			names = append(names, p.Name)
		}
		if len(rest) != 0 || !slices.Equal(names, sample.names) {
			t.Fatalf("%s 解出 %v（残留 %d 字节）", sample.file, names, len(rest))
		}
		out, err := ServerAllPropFrame([]AllPropEntry{entry})
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(out, frame) {
			t.Fatalf("%s 重编码与官服帧不一致：\n got %x\nwant %x", sample.file, out, frame)
		}
	}
}

// 外观快照逐属性比对用的 PropWire：同名同值同编码，不同值不同编码，带下标。
func TestPropWire(t *testing.T) {
	a := IndexedProperty{Index: playerIdx("Hat"), Name: "Hat", Value: StringValue(`obj\char\b_helmet_1_9`)}
	same := IndexedProperty{Index: playerIdx("Hat"), Name: "Hat", Value: StringValue(`obj\char\b_helmet_1_9`)}
	other := IndexedProperty{Index: playerIdx("Hat"), Name: "Hat", Value: StringValue("")}
	if PropWire(a) != PropWire(same) || PropWire(a) == PropWire(other) || PropWire(a) != PropWire(decodeOne(t, a)) {
		t.Fatal("PropWire 比对失真")
	}
	if binary.LittleEndian.Uint16([]byte(PropWire(a))) != playerIdx("Hat") {
		t.Fatalf("PropWire 应带下标：%x", PropWire(a))
	}
}

func decodeOne(t *testing.T, p IndexedProperty) IndexedProperty {
	t.Helper()
	out, rest := decodeWireProp(t, []byte(PropWire(p)))
	if len(rest) != 0 {
		t.Fatalf("残留 %d 字节", len(rest))
	}
	return out
}

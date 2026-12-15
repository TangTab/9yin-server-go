package fssoloworld

// 背包扩容包受理链测试（bagtoolbox.go，口径＝官服大号登录抓包 2026-12-01）：
// 格数档位表（newtoolbox.ini [BagCapacity] 按包行 Level）、msg31 右击瞬时落锚＋
// 扣件；按天的包（ValidTime）绝对到期、按小时的包（无 ValidTime、总时长＝
// MaxHardiness 小时）在线计时；**同页第二个包另占一格、不叠加**（官服建号-05-
// 轻功 +74.816/+75.467，用户 12-01 真机裁决）；扩展格满防白吃；ItemType=48
// 不受理；msg30 拖入/右键放包（官服右键也是 msg30；含页不符拒收）；过期锚点
// 照发、范围腾空后 msg34 删；到点刷新剩余小时；存档一致性（锚点与包不并存；
// 按小时的包存折算后剩余）；背包页上的包行＝官服整行。

import (
	"bytes"
	"encoding/binary"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

func requireItemProducts(t *testing.T) {
	t.Helper()
	if _, err := res.Stat(filepath.Join("..", "..", "testdata", "ini", "Item", "path_config.xml")); err != nil {
		t.Skipf("构建产物缺席: %v", err)
	}
}

// requireBagToolbox 用例依赖真实档位表（数据根 share/rule/newtoolbox.ini：
// [BagCapacity] 0=2..2=6..8=18..11=24）；缺席即跳过。不注入假表——缓存键
// 与数据根绑定，改键只会让 bagToolboxOf 重新读盘，假表落空。
func requireBagToolbox(t *testing.T) {
	t.Helper()
	slots, _ := bagToolboxOf()
	if len(slots) == 0 {
		t.Skip("newtoolbox.ini 缺席（数据根无 share/rule）")
	}
	if slots[8] != 18 || slots[2] != 6 {
		t.Skipf("档位表与用例预期不符（8 档=%d、2 档=%d）", slots[8], slots[2])
	}
}

// captureRoleSaves 收集用例期间的全部存档载荷（roleSaveObserver 缝）。
func captureRoleSaves(t *testing.T) *[][]byte {
	t.Helper()
	var payloads [][]byte
	prev := roleSaveObserver
	roleSaveObserver = func(payload []byte) { payloads = append(payloads, bytes.Clone(payload)) }
	t.Cleanup(func() { roleSaveObserver = prev })
	return &payloads
}

// assertSavesConsistent 每份带锚点的存档里不得还有包行——落锚先于扣件存档
// ＝重登后锚点与包并存（白得一个包）；且至少存过一份带锚点的档。
func assertSavesConsistent(t *testing.T, saves *[][]byte, packID string) {
	t.Helper()
	withAnchor := 0
	for _, payload := range *saves {
		if !bytes.Contains(payload, []byte(`"bagAnchors"`)) {
			continue
		}
		withAnchor++
		if bytes.Contains(payload, []byte(`"bagItems":[{`)) && bytes.Contains(payload, []byte(packID)) {
			t.Fatalf("存档里锚点与包并存（落锚先于扣件）: %s", payload[len(payload)-400:])
		}
	}
	if withAnchor == 0 {
		t.Fatalf("应至少存过一份带锚点的档，实得 %d 份", len(*saves))
	}
}

// saveNumber 最后一份存档里某 JSON 整数字段（缺省 ok=false）。
func saveNumber(t *testing.T, saves *[][]byte, key string) (int64, bool) {
	t.Helper()
	if len(*saves) == 0 {
		t.Fatal("没有存档")
	}
	payload := (*saves)[len(*saves)-1]
	needle := []byte(`"` + key + `":`)
	at := bytes.LastIndex(payload, needle)
	if at < 0 {
		return 0, false
	}
	at += len(needle)
	var n int64
	for at < len(payload) && payload[at] >= '0' && payload[at] <= '9' {
		n = n*10 + int64(payload[at]-'0')
		at++
	}
	return n, true
}

// putPack 背包放一个扩容包（page＝背包分类页）。
func putPack(f *itemUseFixture, slot int, configID string, page int) {
	f.pl.roleState.BagItems = append(f.pl.roleState.BagItems, rolestate.BagItem{
		Slot: slot, ConfigID: configID, ItemType: 31, ViewID: page, Amount: 1, MaxAmount: 1, Seq: 1,
	})
}

// decodeAnchorRow 0x18 行 → 属性名→值（按锚点行用到的线型解）。
func decodeAnchorRow(t *testing.T, frame []byte) map[string]entergen.PropertyValue {
	t.Helper()
	if len(frame) < 7 || frame[0] != 0x18 {
		t.Fatalf("不是 0x18 行: % x", frame)
	}
	count := int(binary.LittleEndian.Uint16(frame[5:]))
	body := frame[7:]
	out := make(map[string]entergen.PropertyValue, count)
	for i := 0; i < count; i++ {
		if len(body) < 2 {
			t.Fatalf("行截断: % x", frame)
		}
		entry, ok := clientdata.PropertyByIndex(int(binary.LittleEndian.Uint16(body)))
		if !ok {
			t.Fatalf("属性号 %d 不在表里: % x", binary.LittleEndian.Uint16(body), frame)
		}
		body = body[2:]
		var value entergen.PropertyValue
		switch entry.Type {
		case clientdata.WireByte:
			value, body = entergen.ByteValue(body[0]), body[1:]
		case clientdata.WireWord:
			value, body = entergen.WordValue(binary.LittleEndian.Uint16(body)), body[2:]
		case clientdata.WireInt32:
			value, body = entergen.Int32Value(int32(binary.LittleEndian.Uint32(body))), body[4:]
		case clientdata.WireInt64:
			value, body = entergen.Int64Value(int64(binary.LittleEndian.Uint64(body))), body[8:]
		case clientdata.WireString:
			size := int(binary.LittleEndian.Uint32(body)) // 含结尾 NUL
			value, body = entergen.StringValue(string(body[4:4+size-1])), body[4+size:]
		default:
			t.Fatalf("%s 线型 %v 未处理", entry.Name, entry.Type)
		}
		out[entry.Name] = value
	}
	return out
}

// extRow 帧组里扩展页（view）上的唯一一行 0x18，及其下标。官服放置/登录都是裸
// 0x18，前面没有预清（建号-05-轻功 +74.816）。
func extRow(t *testing.T, frames [][]byte, view int) (map[string]entergen.PropertyValue, int) {
	t.Helper()
	for i, frame := range frames {
		if frame[0] != 0x18 || int(frame[1])|int(frame[2])<<8 != view {
			continue
		}
		if i > 0 && frames[i-1][0] == 0x19 && int(frames[i-1][1])|int(frames[i-1][2])<<8 == view {
			t.Fatalf("锚点行前不应有扩展页 %d 的预清: %x", view, frames)
		}
		return decodeAnchorRow(t, frame), i
	}
	t.Fatalf("应有扩展页 %d 的锚点行: %x", view, frames)
	return nil, 0
}

// viewPropFrame 期望的 0x10 VIEWOBJ 单属性帧。
func viewPropFrame(t *testing.T, view, index uint32, name string, value entergen.PropertyValue) []byte {
	t.Helper()
	frame, err := entergen.ObjectPropertyFrame(view, index, 1,
		[]entergen.IndexedProperty{entergen.NamedProperty(name, value)})
	if err != nil {
		t.Fatal(err)
	}
	return frame
}

func TestParseBagToolbox(t *testing.T) {
	raw := []byte("//背包的配置文件\r\n[Capacity]\r\nBaseCap=18\r\nAddToolBoxCap=2\r\n\r\n[BagCapacity]\r\n//小型\r\n0=2\r\n8=18\r\n11=24\r\n")
	slots, extCap := parseBagToolbox(raw)
	if extCap != 2 || slots[0] != 2 || slots[8] != 18 || slots[11] != 24 {
		t.Fatalf("parseBagToolbox=%v extCap=%d", slots, extCap)
	}
}

// 按天的包（SC_ITEMBAG_005：ValidTime=30、ValidType=2）：起算/到期绝对时刻、
// 行带计时三元组；同页第二个包另占扩展格 2（官服 +75.467：格位 55..72、自己的
// 起算），第三格满拒收不扣件。
func TestUseItemBagPackDayTimed(t *testing.T) {
	requireItemProducts(t)
	requireBagToolbox(t)
	f := newItemUseFixture(t)
	saves := captureRoleSaves(t)
	st := &f.pl.roleState
	putPack(f, 4, "SC_ITEMBAG_005", 1)
	st.BagItems[0].UID = "uid-day-1"
	st.BagItems[0].Bind = 1 // 官服行 BindStatus=1
	before := time.Now().Unix()
	f.s.dispatchCustom(f.pl, useMsg(2, 4, 1))
	frames := f.take()
	row, at := extRow(t, frames, 3)

	if len(st.BagItems) != 0 {
		t.Fatalf("应扣件: %+v", st.BagItems)
	}
	a := st.BagAnchors[0]
	if a.Page != 1 || a.Slot != 1 || a.Boost != 18 || a.ItemType != 31 || a.Level != 8 ||
		a.LogicPack != 41 || a.ArtPack != 3244 || a.TextureType != 2 || a.IsMarketItem != 1 ||
		a.ValidTime != 30 || a.ValidType != 2 || a.MaxHardiness != 720 || a.UID != "uid-day-1" ||
		a.Begin < before || a.Begin > time.Now().Unix() || a.Expires != a.Begin+30*86400 || a.RemainSec != 0 {
		t.Fatalf("按天包锚点落档异常: %+v", a)
	}
	// 放置行（官服建号-05-轻功 +74.816，18 项）：不带 BeginTime/格位，刚放置 Hardness=720。
	for name, want := range map[string]entergen.PropertyValue{
		"ConfigID": entergen.StringValue("SC_ITEMBAG_005"), "ItemType": entergen.Int32Value(31),
		"TextureType": entergen.Int32Value(2), "ViewID": entergen.Int32Value(1), "ColorLevel": entergen.Int32Value(5),
		"UniqueID": entergen.StringValue("uid-day-1"), "Amount": entergen.Int32Value(1), "MaxAmount": entergen.Int32Value(1),
		"BindStatus": entergen.Int32Value(1), "LogicPack": entergen.Int32Value(41), "ArtPack": entergen.Int32Value(3244),
		"ValidTime": entergen.Int32Value(30), "ValidType": entergen.Int32Value(2),
		"IsMarketItem": entergen.Int32Value(1), "Level": entergen.ByteValue(8),
		"Hardiness": entergen.Int32Value(720), "MaxHardiness": entergen.Int32Value(720),
	} {
		if got := row[name]; !reflect.DeepEqual(got, want) {
			t.Fatalf("行属性 %s=%v, want %v", name, got, want)
		}
	}
	if len(row) != 18 {
		t.Fatalf("放置行应 18 项（官服 n=18）: %d %v", len(row), row)
	}
	// 行后四帧单属性（官服 +74.816..+74.900）：BeginPos → EndPos → BeginTime → LeftTime。
	want := [][]byte{
		viewPropFrame(t, 3, 1, "BeginPos", entergen.WordValue(19)),
		viewPropFrame(t, 3, 1, "EndPos", entergen.WordValue(36)),
		viewPropFrame(t, 3, 1, "BeginTime", entergen.Int64Value(a.Begin)),
		viewPropFrame(t, 3, 1, "LeftTime", entergen.Int32Value(2592000)),
	}
	if len(frames) < at+1+len(want) {
		t.Fatalf("放置行后应跟 %d 个单属性帧: %x", len(want), frames)
	}
	for i, w := range want {
		if !bytes.Equal(frames[at+1+i], w) {
			t.Fatalf("放置第 %d 个单属性帧不符: got %x want %x", i+1, frames[at+1+i], w)
		}
	}
	for _, frame := range frames[at+1+len(want):] { // 之后只剩扣件删行
		if frame[0] != 0x19 {
			t.Fatalf("单属性帧之后应只剩扣件删行: %x", frames)
		}
	}
	assertSavesConsistent(t, saves, "SC_ITEMBAG_005")

	// 第二个同种包：另占扩展格 2（官服 +75.467 `30 2 11 3 2` 的应答形态——行在
	// 格 2、格位 55..72、自己的起算），第一个锚点原样不动，不叠加。
	putPack(f, 5, "SC_ITEMBAG_005", 1)
	st.BagItems[0].UID, st.BagItems[0].Bind = "uid-day-2", 1
	f.s.dispatchCustom(f.pl, useMsg(2, 5, 1))
	frames = f.take()
	row2, at2 := extRow(t, frames, 3)
	if len(st.BagAnchors) != 2 || st.BagAnchors[0].Expires != a.Expires || st.BagAnchors[0].Begin != a.Begin ||
		st.BagAnchors[1].Slot != 2 || st.BagAnchors[1].Expires != st.BagAnchors[1].Begin+30*86400 ||
		st.BagAnchors[1].UID != "uid-day-2" || len(st.BagItems) != 0 {
		t.Fatalf("第二个包应另占扩展格 2 并扣件、不动第一个: %+v bag=%+v", st.BagAnchors, st.BagItems)
	}
	b := st.BagAnchors[1]
	for i, w := range [][]byte{
		viewPropFrame(t, 3, 2, "BeginPos", entergen.WordValue(55)),
		viewPropFrame(t, 3, 2, "EndPos", entergen.WordValue(72)),
		viewPropFrame(t, 3, 2, "BeginTime", entergen.Int64Value(b.Begin)),
		viewPropFrame(t, 3, 2, "LeftTime", entergen.Int32Value(2592000)),
	} {
		if !bytes.Equal(frames[at2+1+i], w) {
			t.Fatalf("第二个包落位第 %d 个单属性帧不符: got %x want %x", i+1, frames[at2+1+i], w)
		}
	}
	if row2["UniqueID"].Text != "uid-day-2" || len(row2) != 18 {
		t.Fatalf("第二个包的行应是其自己的实例、18 项: %v", row2)
	}
	// 第三格没有位置：零应答、不扣件。
	putPack(f, 6, "SC_ITEMBAG_005", 1)
	f.s.dispatchCustom(f.pl, useMsg(2, 6, 1))
	if frames := f.take(); len(frames) != 0 || len(st.BagAnchors) != 2 || len(st.BagItems) != 1 {
		t.Fatalf("两格都满应零应答、不扣件、不叠加: %x anchors=%+v bag=%+v", frames, st.BagAnchors, st.BagItems)
	}
}

// 按小时的包（ITEMBAG_001：无 ValidTime、MaxHardiness=100）：总时长 100 小时、
// 从落锚起算在线时长；同页第二个包另占一格、各算各的。
func TestUseItemBagPackHourTimed(t *testing.T) {
	requireItemProducts(t)
	requireBagToolbox(t)
	f := newItemUseFixture(t)
	saves := captureRoleSaves(t)
	st := &f.pl.roleState
	putPack(f, 4, "ITEMBAG_001", 1) // Level=2 → +6
	before := time.Now().Unix()
	f.s.dispatchCustom(f.pl, useMsg(2, 4, 1))
	frames := f.take()
	row, at := extRow(t, frames, 3)

	a := st.BagAnchors[0]
	if a.ValidTime != 0 || a.Begin != 0 || a.Expires != 0 || a.MaxHardiness != 100 || a.Boost != 6 ||
		a.RemainSec != 100*3600 || a.CountSince < before || len(st.BagItems) != 0 {
		t.Fatalf("按小时包锚点应在线计时 100 小时: %+v", a)
	}
	// 行：不带计时三元组与格位，Hardness=100/MaxHardiness=100；行后只跟两帧格位
	//（Level=2 → +6：19..24），没有 BeginTime/LeftTime。
	if _, has := row["ValidTime"]; has || row["Hardiness"].Int32 != 100 || row["MaxHardiness"].Int32 != 100 {
		t.Fatalf("按小时的包放置行应 Hardness=100/MaxHardiness=100 且无 ValidTime: %v", row)
	}
	if len(frames) < at+3 || !bytes.Equal(frames[at+1], viewPropFrame(t, 3, 1, "BeginPos", entergen.WordValue(19))) ||
		!bytes.Equal(frames[at+2], viewPropFrame(t, 3, 1, "EndPos", entergen.WordValue(24))) {
		t.Fatalf("按小时的包放置行后应跟格位两帧 19..24: %x", frames)
	}
	for _, frame := range frames[at+3:] {
		if frame[0] != 0x19 { // 没有 BeginTime/LeftTime；之后是扣件删行
			t.Fatalf("按小时的包格位帧之后应只剩扣件删行: %x", frames)
		}
	}
	// 存档：折算后的剩余（≈100 小时），不带计时起点。
	if remain, ok := saveNumber(t, saves, "remainSec"); !ok || remain < 100*3600-5 || remain > 100*3600 {
		t.Fatalf("存档里的剩余秒应≈100 小时, got %d ok=%t", remain, ok)
	}
	if _, has := saveNumber(t, saves, "countSince"); has {
		t.Fatal("存档不应带计时起点（离线不计时，读档重新起算）")
	}

	putPack(f, 5, "ITEMBAG_001", 1)
	f.s.dispatchCustom(f.pl, useMsg(2, 5, 1))
	frames = f.take()
	row2, at2 := extRow(t, frames, 3)
	if len(st.BagAnchors) != 2 || st.BagAnchors[0].RemainSec != a.RemainSec ||
		st.BagAnchors[1].Slot != 2 || st.BagAnchors[1].RemainSec < 100*3600-5 ||
		st.BagAnchors[1].RemainSec > 100*3600 || len(st.BagItems) != 0 {
		t.Fatalf("第二个包应另占扩展格 2、各算各的 100 小时并扣件: %+v bag=%+v", st.BagAnchors, st.BagItems)
	}
	if row2["Hardiness"].Int32 != 100 || !bytes.Equal(frames[at2+1], viewPropFrame(t, 3, 2, "BeginPos", entergen.WordValue(55))) ||
		!bytes.Equal(frames[at2+2], viewPropFrame(t, 3, 2, "EndPos", entergen.WordValue(60))) {
		t.Fatalf("第二个按小时的包落位行 Hardness=100、格位 55..60: %x", frames)
	}
}

func TestUseItemBagPackFullNoConsume(t *testing.T) {
	requireItemProducts(t)
	requireBagToolbox(t)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	// 两格扩展位都被别的包占着。
	st.BagAnchors = []rolestate.BagAnchor{
		{Page: 1, Slot: 1, ConfigID: "SC_ITEMBAG_005", Boost: 18, MaxHardiness: 720, ValidTime: 30, ValidType: 2, Expires: 1 << 40},
		{Page: 1, Slot: 2, ConfigID: "SC_ITEMBAG_taosha_1", Boost: 18, MaxHardiness: 720, ValidTime: 30, ValidType: 2, Expires: 1 << 40},
	}
	putPack(f, 6, "SC_ITEMBAG_005_fc30", 1)
	f.s.dispatchCustom(f.pl, useMsg(2, 6, 1))
	if frames := f.take(); len(frames) != 0 {
		t.Fatalf("扩展格满应零应答: % x", frames)
	}
	if len(st.BagItems) != 1 {
		t.Fatalf("防白吃：不应扣件: %+v", st.BagItems)
	}
}

// ItemType=48 的包官服走另一组扩展格视图（175…），本链不受理。
func TestUseItemBagPackItemType48Rejected(t *testing.T) {
	requireItemProducts(t)
	requireBagToolbox(t)
	f := newItemUseFixture(t)
	def, ok := f.s.itemCatalogOf().Definition("ITEMBAG_new_005")
	if !ok || def.Int("ItemType") != 48 {
		t.Skipf("目录里没有 ItemType=48 的样本: ok=%t", ok)
	}
	if boost := f.s.bagPackBoostOf(def); boost != 0 {
		t.Fatalf("ItemType=48 的包不应受理, boost=%d", boost)
	}
	putPack(f, 4, "ITEMBAG_new_005", 1)
	f.s.dispatchCustom(f.pl, useMsg(2, 4, 1))
	if frames := f.take(); len(frames) != 0 {
		t.Fatalf("ItemType=48 的包应零应答: % x", frames)
	}
	if len(f.pl.roleState.BagItems) != 1 || len(f.pl.roleState.BagAnchors) != 0 {
		t.Fatalf("不应扣件/落锚: %+v", f.pl.roleState.BagItems)
	}
}

// 过期锚点：照发（登录行里有它、Hardiness 省略）、继续占位；范围内有物品时
// msg34 拒收；腾空后 msg34 删掉它腾位；未过期的删不掉。
func TestExpiredBagAnchorKeptUntilEmptied(t *testing.T) {
	requireItemProducts(t)
	requireBagToolbox(t)
	f := newItemUseFixture(t)
	saves := captureRoleSaves(t)
	st := &f.pl.roleState
	st.BagAnchors = []rolestate.BagAnchor{{
		Page: 1, Slot: 1, ConfigID: "SC_ITEMBAG_005", Boost: 18, ItemType: 31, MaxHardiness: 720,
		ValidTime: 30, ValidType: 2, Begin: 1502018424, Expires: 1502018424 + 30*86400, // 2017 年的 30 天包
	}}
	st.BagItems = []rolestate.BagItem{{Slot: 20, ConfigID: "item_in_expired_pack", ViewID: 1, Amount: 1}}

	loginRows, err := entergen.BagAnchorFrames(*st, time.Now().Unix())
	if err != nil || len(loginRows) != 1 {
		t.Fatalf("过期锚点登录应照发一行: %v % x", err, loginRows)
	}
	row := decodeAnchorRow(t, loginRows[0])
	if _, has := row["Hardiness"]; has || row["BeginPos"].Word != 19 || row["EndPos"].Word != 36 ||
		row["ValidTime"].Int32 != 30 || row["MaxHardiness"].Int32 != 720 {
		t.Fatalf("过期行应省略 Hardiness、格位与计时信息原样: %v", row)
	}
	// 过期包仍占扩展格 1：别的包只能落到格 2。
	putPack(f, 4, "SC_ITEMBAG_taosha_1", 1)
	f.s.dispatchCustom(f.pl, useMsg(2, 4, 1))
	f.take()
	if len(st.BagAnchors) != 2 || st.BagAnchors[1].ConfigID != "SC_ITEMBAG_taosha_1" || st.BagAnchors[1].Slot != 2 {
		t.Fatalf("新包应落到扩展格 2（过期包仍占格 1）: %+v", st.BagAnchors)
	}

	// msg34 [34, 扩展页 3, 格 1, 1]：范围内还有物品 → 拒收。
	del := entergen.CustomInbound{Opcode: 0x0A, Values: bagToolboxInts(34, 3, 1, 1)}
	f.s.dispatchCustom(f.pl, del)
	if frames := f.take(); len(frames) != 0 || len(st.BagAnchors) != 2 {
		t.Fatalf("范围内还有物品时应拒收删除: %x anchors=%+v", frames, st.BagAnchors)
	}
	// 玩家把东西拿走（客户端允许捡出）→ 再删：成功。
	st.BagItems = nil
	f.s.dispatchCustom(f.pl, del)
	frames := f.take()
	if len(st.BagAnchors) != 1 || st.BagAnchors[0].ConfigID != "SC_ITEMBAG_taosha_1" {
		t.Fatalf("腾空后应删掉过期锚点: %+v", st.BagAnchors)
	}
	if len(frames) != 1 || frames[0][0] != 0x19 || int(frames[0][1])|int(frames[0][2])<<8 != 3 ||
		int(frames[0][3])|int(frames[0][4])<<8 != 1 {
		t.Fatalf("删锚点应发扩展页 3 格 1 的 0x19: %x", frames)
	}
	last := (*saves)[len(*saves)-1]
	if !bytes.Contains(last, []byte("SC_ITEMBAG_taosha_1")) || bytes.Contains(last, []byte(`"configID":"SC_ITEMBAG_005"`)) {
		t.Fatalf("删后存档应只剩另一个锚点: %s", last[len(last)-300:])
	}
	// 未过期的锚点删不掉。
	st.BagAnchors[0].Expires = time.Now().Add(48 * time.Hour).Unix()
	f.s.dispatchCustom(f.pl, entergen.CustomInbound{Opcode: 0x0A, Values: bagToolboxInts(34, 3, 2, 1)})
	if frames := f.take(); len(frames) != 0 || len(st.BagAnchors) != 1 {
		t.Fatalf("未过期的锚点不应被删: %x", frames)
	}
}

// 到点刷新：都是单属性帧，不重发行——按小时的包在剩余整小时变化时推 Hardness；
// 按天的包自 Begin 起每 60 秒推 LeftTime（官服 +59.9s 推 2591940）。
func TestBagAnchorTickPushesPropertyUpdates(t *testing.T) {
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	now := time.Now().Unix()
	// 按小时的包：这一秒剩余恰好 2 小时整（上一秒多 1 秒）→ 到点，推 Hardness=2
	//（向上取整：整数小时边界上的值恰为整数）。
	st.BagAnchors = []rolestate.BagAnchor{{
		Page: 2, Slot: 2, ConfigID: "EQUIPBAG_005_q", Boost: 18, ItemType: 31, Level: 8,
		MaxHardiness: 168, RemainSec: 2*3600 + 1, CountSince: now - 1,
	}}
	f.s.anchorTick(f.pl, now)
	frames := f.take()
	if len(frames) != 1 || !bytes.Equal(frames[0], viewPropFrame(t, 122, 2, "Hardiness", entergen.Int32Value(2))) {
		t.Fatalf("到点应只推一帧 Hardness=2（扩展页 122 格 2）: %x", frames)
	}
	// 未到点的时刻不推；下一次排在跌破 2 小时处（now+3600）。
	f.s.anchorTick(f.pl, now+1)
	if frames := f.take(); len(frames) != 0 {
		t.Fatalf("未到点不应推: %x", frames)
	}
	f.s.scheduleAnchorTick(f.pl)
	if deadline := f.pl.anchorDeadline.Load(); deadline != now+3600 {
		t.Fatalf("下一次到点应排在 now+3600，实得 +%d", deadline-now)
	}
	// 已过期后不再排期、也不推。
	st.BagAnchors[0].RemainSec, st.BagAnchors[0].CountSince = 0, 0
	f.s.scheduleAnchorTick(f.pl)
	if f.pl.anchorDeadline.Load() != 0 {
		t.Fatal("已过期的锚点不应再排期")
	}

	// 按天的包：Begin 恰在一分钟前 → 此刻到点，推 LeftTime=2591940（官服 +59.9s）。
	begin := now - 60
	st.BagAnchors = []rolestate.BagAnchor{{
		Page: 1, Slot: 1, ConfigID: "SC_ITEMBAG_005_fc30", Boost: 18, MaxHardiness: 720,
		ValidTime: 30, ValidType: 2, Begin: begin, Expires: begin + 30*86400,
	}}
	f.s.anchorTick(f.pl, now)
	frames = f.take()
	if len(frames) != 1 || !bytes.Equal(frames[0], viewPropFrame(t, 3, 1, "LeftTime", entergen.Int32Value(2591940))) {
		t.Fatalf("按天的包到点应推一帧 LeftTime=2591940: %x", frames)
	}

	// 每秒驱动里的投递路径：排期过了 → 清排期、投回事件循环（测试里同步执行）。
	// 到点窗口只有一秒宽，跨秒就重来一次。
	pushed := false
	for attempt := 0; attempt < 5 && !pushed; attempt++ {
		st.BagAnchors[0].Begin = time.Now().Unix() - 60
		st.BagAnchors[0].Expires = st.BagAnchors[0].Begin + 30*86400
		f.s.scheduleAnchorTick(f.pl)
		if f.pl.anchorDeadline.Load() == 0 {
			t.Fatal("按天的包应有排期")
		}
		f.pl.anchorDeadline.Store(st.BagAnchors[0].Begin + 60) // 排期就落在这一秒
		f.s.combatTick()
		pushed = len(f.take()) == 1
	}
	if !pushed {
		t.Fatal("排期到点后 combatTick 应投回事件循环并推 LeftTime")
	}
	if f.pl.anchorDeadline.Load() == 0 {
		t.Fatal("投递后应排下一次")
	}
}

func TestMoveBagPackToExt(t *testing.T) {
	requireItemProducts(t)
	requireBagToolbox(t)
	f := newItemUseFixture(t)
	saves := captureRoleSaves(t)
	st := &f.pl.roleState
	putPack(f, 4, "SC_ITEMBAG_005", 1)
	// msg30 [30, srcView, srcSlot, dstView, dstSlot]：道具页(2) 4 → 扩展页(3)。
	f.s.dispatchCustom(f.pl, entergen.CustomInbound{Opcode: 0x0A, Values: bagToolboxInts(30, 2, 4, 3, 1)})
	frames := f.take()
	if len(st.BagAnchors) != 1 || st.BagAnchors[0].Page != 1 || len(st.BagItems) != 0 {
		t.Fatalf("拖入扩展格应落锚并扣件: %+v bag=%+v", st.BagAnchors, st.BagItems)
	}
	extRow(t, frames, 3)
	var removed bool
	for _, frame := range frames {
		if frame[0] == 0x19 && int(frame[1])|int(frame[2])<<8 == 2 {
			removed = true
		}
	}
	if !removed {
		t.Fatalf("应有背包页的删行: %x", frames)
	}
	assertSavesConsistent(t, saves, "SC_ITEMBAG_005")

	// 装备箱在装备页（分类页 2＝线上视图 121）：拖到道具页的扩展页(3) → 页不符
	// 拒收、不扣件。srcView 必须报 121 才找得到行——报 2 会走「无件」分支，
	// 断言虽过但没测到页不符。
	putPack(f, 5, "SC_EQUIPBAG_005", 2)
	f.s.dispatchCustom(f.pl, entergen.CustomInbound{Opcode: 0x0A, Values: bagToolboxInts(30, 121, 5, 3, 0)})
	if frames := f.take(); len(frames) != 0 {
		t.Fatalf("页不符应零应答: %x", frames)
	}
	if len(st.BagItems) != 1 || st.BagItems[0].ConfigID != "SC_EQUIPBAG_005" || len(st.BagAnchors) != 1 {
		t.Fatalf("页不符不应扣件/落锚: bag=%+v anchors=%+v", st.BagItems, st.BagAnchors)
	}
	// 同一件拖到装备页的扩展页(122) → 受理（对照：证明上一步拒的是页不符）。
	f.s.dispatchCustom(f.pl, entergen.CustomInbound{Opcode: 0x0A, Values: bagToolboxInts(30, 121, 5, 122, 0)})
	f.take()
	if len(st.BagItems) != 0 || len(st.BagAnchors) != 2 || st.BagAnchors[1].Page != 2 || st.BagAnchors[1].Slot != 1 {
		t.Fatalf("拖到对应扩展页应受理: bag=%+v anchors=%+v", st.BagItems, st.BagAnchors)
	}
	// 点到已占的格（道具页格 1 已有锚点）→ 落首个空格 2，不叠加、不替换。
	putPack(f, 4, "SC_ITEMBAG_005", 1)
	f.s.dispatchCustom(f.pl, entergen.CustomInbound{Opcode: 0x0A, Values: bagToolboxInts(30, 2, 4, 3, 1)})
	f.take()
	if len(st.BagAnchors) != 3 || st.BagAnchors[2].Page != 1 || st.BagAnchors[2].Slot != 2 || len(st.BagItems) != 0 {
		t.Fatalf("点到已占格应落到首个空格 2: anchors=%+v bag=%+v", st.BagAnchors, st.BagItems)
	}
	// 两格都满再拖：零应答、不扣件。
	putPack(f, 5, "SC_ITEMBAG_005", 1)
	f.s.dispatchCustom(f.pl, entergen.CustomInbound{Opcode: 0x0A, Values: bagToolboxInts(30, 2, 5, 3, 2)})
	if frames := f.take(); len(frames) != 0 || len(st.BagAnchors) != 3 || len(st.BagItems) != 1 {
		t.Fatalf("扩展格满应零应答不扣件: %x anchors=%+v bag=%+v", frames, st.BagAnchors, st.BagItems)
	}
}

// 右键放包＝官服建号-05-轻功 +74.780/+75.467 两条 msg30（客户端引擎对包发
// 移动，目标格自动递增）：第一个包落扩展格 1（19..36），第二个落格 2（55..72），
// 应答逐帧按官服 +74.816..+75.587：0x19 背包页删行 → 0x18 扩展页行 → BeginPos →
// EndPos → BeginTime → LeftTime。两包各占一格、互不叠加。
func TestRightClickBagPackSequence(t *testing.T) {
	requireItemProducts(t)
	requireBagToolbox(t)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	putPack(f, 12, "SC_ITEMBAG_005_fc30", 1)
	putPack(f, 11, "SC_ITEMBAG_005_fc30", 1)
	st.BagItems[0].UID, st.BagItems[0].Bind = "7100604-001-1796126740-9924", 1
	st.BagItems[1].UID, st.BagItems[1].Bind = "7100604-001-1796126740-9925", 1

	f.s.dispatchCustom(f.pl, entergen.CustomInbound{Opcode: 0x0A, Values: bagToolboxInts(30, 2, 12, 3, 1)})
	frames := f.take()
	// 我方扣件是删行对（页 0x19 + 镜像页 0x19，官服只清页），随后行 + 4 单属性帧。
	if len(frames) != 7 || frames[0][0] != 0x19 || int(frames[0][1])|int(frames[0][2])<<8 != 2 ||
		int(frames[0][3])|int(frames[0][4])<<8 != 12 || frames[1][0] != 0x19 ||
		int(frames[1][1])|int(frames[1][2])<<8 != 174 {
		t.Fatalf("右键放包应以扣件删行对开头: %x", frames[:2])
	}
	a := st.BagAnchors[0]
	row, _ := extRow(t, frames[2:3], 3)
	// 行：官服 +74.816 n=18——Type/ConfigID/ItemType/TextureType/ViewID/ColorLevel/
	// UniqueID/Amount/MaxAmount/BindStatus/LogicPack/ArtPack/ValidTime/ValidType/
	// IsMarketItem/Level/Hardiness/MaxHardiness。
	for name, want := range map[string]entergen.PropertyValue{
		"Type": entergen.ByteValue(8), "ConfigID": entergen.StringValue("SC_ITEMBAG_005_fc30"),
		"ItemType": entergen.Int32Value(31), "TextureType": entergen.Int32Value(2), "ViewID": entergen.Int32Value(1),
		"ColorLevel": entergen.Int32Value(4), "UniqueID": entergen.StringValue("7100604-001-1796126740-9924"),
		"Amount": entergen.Int32Value(1), "MaxAmount": entergen.Int32Value(1), "BindStatus": entergen.Int32Value(1),
		"LogicPack": entergen.Int32Value(41), "ArtPack": entergen.Int32Value(3244), "ValidTime": entergen.Int32Value(30),
		"ValidType": entergen.Int32Value(2), "IsMarketItem": entergen.Int32Value(1), "Level": entergen.ByteValue(8),
		"Hardiness": entergen.Int32Value(720), "MaxHardiness": entergen.Int32Value(720),
	} {
		if got := row[name]; !reflect.DeepEqual(got, want) {
			t.Fatalf("行属性 %s=%v, want %v", name, got, want)
		}
	}
	if len(row) != 18 || int(frames[2][3])|int(frames[2][4])<<8 != 1 {
		t.Fatalf("行应在扩展页 3 格 1、18 项: n=%d idx=%d", len(row), int(frames[2][3])|int(frames[2][4])<<8)
	}
	for i, w := range [][]byte{
		viewPropFrame(t, 3, 1, "BeginPos", entergen.WordValue(19)),
		viewPropFrame(t, 3, 1, "EndPos", entergen.WordValue(36)),
		viewPropFrame(t, 3, 1, "BeginTime", entergen.Int64Value(a.Begin)),
		viewPropFrame(t, 3, 1, "LeftTime", entergen.Int32Value(2592000)),
	} {
		if !bytes.Equal(frames[3+i], w) {
			t.Fatalf("第一个包落位第 %d 帧不符: got %x want %x", i+3, frames[3+i], w)
		}
	}

	f.s.dispatchCustom(f.pl, entergen.CustomInbound{Opcode: 0x0A, Values: bagToolboxInts(30, 2, 11, 3, 2)})
	frames = f.take()
	if len(st.BagAnchors) != 2 || st.BagAnchors[1].Slot != 2 || st.BagAnchors[1].BeginPos() != 55 ||
		st.BagAnchors[1].EndPos() != 72 || st.BagAnchors[0].Expires != a.Expires || len(st.BagItems) != 0 {
		t.Fatalf("第二个包应落扩展格 2（55..72）、不动第一个: %+v bag=%+v", st.BagAnchors, st.BagItems)
	}
	if frames[2][0] != 0x18 || int(frames[2][3])|int(frames[2][4])<<8 != 2 ||
		!bytes.Equal(frames[3], viewPropFrame(t, 3, 2, "BeginPos", entergen.WordValue(55))) ||
		!bytes.Equal(frames[4], viewPropFrame(t, 3, 2, "EndPos", entergen.WordValue(72))) ||
		!bytes.Equal(frames[6], viewPropFrame(t, 3, 2, "LeftTime", entergen.Int32Value(2592000))) {
		t.Fatalf("第二个包应答行在格 2、格位 55..72、LeftTime 2592000: %x", frames)
	}
}

// 背包页上的扩容包行＝官服整行（建号-05-轻功 S #2778 道具页 / S #2784 装备页，
// 四个分类页同形）；非扩容包照旧最小行。客户端右键放包认这行上的 ItemType/ViewID/
// 耐久——最小行右键零上行（12-01 真机）。
func TestBagItemPushFramesBagPackRow(t *testing.T) {
	requireItemProducts(t)
	requireBagToolbox(t)
	item := rolestate.BagItem{Slot: 11, ConfigID: "SC_ITEMBAG_005_fc30", ItemType: 31, ViewID: 1, Amount: 1, MaxAmount: 1, Bind: 1, Seq: 7}
	item.UID = "7100604-001-1796126740-9924"
	frames, err := entergen.BagItemPushFrames(item)
	if err != nil || len(frames) < 3 {
		t.Fatalf("BagItemPushFrames: %v %x", err, frames)
	}
	if frames[0][0] != 0x19 || frames[2][0] != 0x19 { // 预清/镜像清位对不变
		t.Fatalf("推包的三元组形态应不变: %x", frames)
	}
	row := decodeAnchorRow(t, frames[1])
	for name, want := range map[string]entergen.PropertyValue{
		"Type": entergen.ByteValue(8), "ConfigID": entergen.StringValue("SC_ITEMBAG_005_fc30"),
		"ItemType": entergen.Int32Value(31), "TextureType": entergen.Int32Value(2), "ViewID": entergen.Int32Value(1),
		"ColorLevel": entergen.Int32Value(4), "UniqueID": entergen.StringValue("7100604-001-1796126740-9924"),
		"Amount": entergen.Int32Value(1), "MaxAmount": entergen.Int32Value(1), "BindStatus": entergen.Int32Value(1),
		"LogicPack": entergen.Int32Value(41), "ArtPack": entergen.Int32Value(3244), "ValidTime": entergen.Int32Value(30),
		"ValidType": entergen.Int32Value(2), "IsMarketItem": entergen.Int32Value(1), "Level": entergen.ByteValue(8),
		"Hardiness": entergen.Int32Value(720), "MaxHardiness": entergen.Int32Value(720),
	} {
		if got := row[name]; !reflect.DeepEqual(got, want) {
			t.Fatalf("行属性 %s=%v, want %v", name, got, want)
		}
	}
	if len(row) != 18 {
		t.Fatalf("背包页上的包行应 18 项（官服 S #2778）: %d", len(row))
	}
	// 属性序也按官服（Type 起、耐久族收尾，不带 EquipType/FuncPack/Photo）。
	wantOrder := []int{181, 1447, 1896, 1897, 1898, 1899, 1900, 1901, 1902, 1905, 1920, 1921, 1925, 1929, 1934, 1472, 1942, 1943}
	body := frames[1][7:]
	for i, want := range wantOrder {
		if int(binary.LittleEndian.Uint16(body)) != want {
			t.Fatalf("行第 %d 项属性号应为 %d: %x", i, want, frames[1])
		}
		entry, _ := clientdata.PropertyByIndex(want)
		switch entry.Type {
		case clientdata.WireByte:
			body = body[3:]
		case clientdata.WireWord:
			body = body[4:]
		case clientdata.WireInt32:
			body = body[6:]
		case clientdata.WireString:
			size := int(binary.LittleEndian.Uint32(body[2:]))
			body = body[6+size:]
		default:
			t.Fatalf("%s 线型 %v 未处理", entry.Name, entry.Type)
		}
	}
	// 装备页上的包（S #2784）：同一形态，不走装备行（无 EquipType/BuildCount/Photo）。
	equip := rolestate.BagItem{Slot: 1, ConfigID: "SC_EQUIPBAG_005_fc30", ItemType: 31, ViewID: 2, Amount: 1, MaxAmount: 1, Bind: 1, Seq: 8}
	frames, err = entergen.BagItemPushFrames(equip)
	if err != nil {
		t.Fatal(err)
	}
	row = decodeAnchorRow(t, frames[1])
	if row["ViewID"].Int32 != 2 || int(frames[1][1])|int(frames[1][2])<<8 != 121 || len(row) != 18 {
		t.Fatalf("装备页上的包行应同形、落在 121: %v", row)
	}
	if _, has := row["EquipType"]; has {
		t.Fatalf("装备页上的包行不应带 EquipType: %v", row)
	}
	// 非扩容包照旧最小行。
	book := rolestate.BagItem{Slot: 7, ConfigID: "book_qinggong_5", ItemType: 24, ViewID: 1, Amount: 1, MaxAmount: 1, Seq: 9}
	frames, err = entergen.BagItemPushFrames(book)
	if err != nil {
		t.Fatal(err)
	}
	row = decodeAnchorRow(t, frames[1])
	if _, has := row["Type"]; has || row["FuncPack"].Int32 != 118 {
		t.Fatalf("非扩容包应照旧最小行（无 Type、带 FuncPack）: %v", row)
	}
}

// 取下扩容包＝msg30 从扩展页拖回同分类页背包页（12-02 真机 `30 122 1 121 13`
// 方向，当时被当「未知背包页」忽略）：范围内已腾空且未过期才受理；包作为逐件
// 实例行入包、按天记绝对到期原值（行 Hardiness 按剩余显示）；再拖回去从原到期
// 续算，不重置满额。过期/范围有物/跨页/无锚点零应答。
func TestMoveBagPackFromExt(t *testing.T) {
	requireItemProducts(t)
	requireBagToolbox(t)
	f := newItemUseFixture(t)
	saves := captureRoleSaves(t)
	st := &f.pl.roleState
	putPack(f, 4, "SC_ITEMBAG_005", 1)
	f.s.dispatchCustom(f.pl, entergen.CustomInbound{Opcode: 0x0A, Values: bagToolboxInts(30, 2, 4, 3, 1)})
	f.take()
	if len(st.BagAnchors) != 1 {
		t.Fatalf("预置：应落一锚: %+v", st.BagAnchors)
	}

	// 范围内有物品：零应答、锚点不动（先把到期改小，后面行显示断言才有区分度）。
	expire := time.Now().Unix() + 7200 // 剩 2 小时（模板满额 720 小时）
	st.BagAnchors[0].Expires = expire
	st.BagItems = append(st.BagItems, rolestate.BagItem{Slot: 19, ConfigID: "stuff", ItemType: 3, ViewID: 1, Amount: 1, Seq: 2})
	f.s.dispatchCustom(f.pl, entergen.CustomInbound{Opcode: 0x0A, Values: bagToolboxInts(30, 3, 1, 2, 13)})
	if frames := f.take(); len(frames) != 0 || len(st.BagAnchors) != 1 || len(st.BagItems) != 1 {
		t.Fatalf("范围内有物品应零应答不动状态: %x anchors=%+v bag=%+v", frames, st.BagAnchors, st.BagItems)
	}
	// 跨页（道具页扩展页 3 → 装备页 121）：拒收。
	f.s.dispatchCustom(f.pl, entergen.CustomInbound{Opcode: 0x0A, Values: bagToolboxInts(30, 3, 1, 121, 13)})
	if frames := f.take(); len(frames) != 0 || len(st.BagAnchors) != 1 {
		t.Fatalf("跨页取下应零应答: %x anchors=%+v", frames, st.BagAnchors)
	}
	// 无锚点的格：拒收。
	f.s.dispatchCustom(f.pl, entergen.CustomInbound{Opcode: 0x0A, Values: bagToolboxInts(30, 3, 2, 2, 13)})
	if frames := f.take(); len(frames) != 0 || len(st.BagAnchors) != 1 {
		t.Fatalf("无锚点格取下应零应答: %x anchors=%+v", frames, st.BagAnchors)
	}
	// 过期锚点：拒收（出路是客户端腾空后自动 msg34 删）。
	st.BagAnchors = append(st.BagAnchors, rolestate.BagAnchor{
		Page: 1, Slot: 2, ConfigID: "SC_ITEMBAG_005", Boost: 18, ItemType: 31, Level: 8,
		MaxHardiness: 720, ValidTime: 30, ValidType: 2, Begin: time.Now().Unix() - 100, Expires: time.Now().Unix() - 1,
	})
	f.s.dispatchCustom(f.pl, entergen.CustomInbound{Opcode: 0x0A, Values: bagToolboxInts(30, 3, 2, 2, 14)})
	if frames := f.take(); len(frames) != 0 || len(st.BagAnchors) != 2 {
		t.Fatalf("过期锚点取下应零应答: %x anchors=%+v", frames, st.BagAnchors)
	}
	st.BagAnchors = st.BagAnchors[:1] // 撤掉过期锚，腾空范围（物品在 19 已入）
	st.BagItems = nil

	// 取下成功：删锚点行（0x19 扩展页 3）→ 入包行（背包页 2）。
	f.s.dispatchCustom(f.pl, entergen.CustomInbound{Opcode: 0x0A, Values: bagToolboxInts(30, 3, 1, 2, 13)})
	frames := f.take()
	if len(st.BagAnchors) != 0 || len(st.BagItems) != 1 {
		t.Fatalf("取下应删锚入包: anchors=%+v bag=%+v", st.BagAnchors, st.BagItems)
	}
	bag := st.BagItems[0]
	if bag.Slot != 13 || bag.ViewID != 1 || bag.ConfigID != "SC_ITEMBAG_005" || bag.MaxAmount != 1 || bag.PackRemain != expire {
		t.Fatalf("包行应落 2.13、带到期原值: %+v（want expire %d）", bag, expire)
	}
	var extRemoved bool
	var bagRow map[string]entergen.PropertyValue
	for _, frame := range frames {
		if frame[0] == 0x19 && int(frame[1])|int(frame[2])<<8 == 3 {
			extRemoved = true
		}
		if frame[0] == 0x18 && int(frame[1])|int(frame[2])<<8 == 2 {
			bagRow = decodeAnchorRow(t, frame)
		}
	}
	if !extRemoved || bagRow == nil {
		t.Fatalf("应有扩展页删行与背包页行帧: %x", frames)
	}
	// 行＝官服整行形态，Hardiness 按剩余显示（剩 2 小时 → 2；模板满额 720）。
	if got := bagRow["Hardiness"].Int32; got != 2 {
		t.Fatalf("取下的包行 Hardiness 应按剩余显示 2: %d %v", got, bagRow)
	}
	// 行＝官服整行减 BindStatus（这个包未绑，零值省略）。
	if bagRow["ValidTime"].Int32 != 30 || bagRow["MaxHardiness"].Int32 != 720 || len(bagRow) != 17 {
		t.Fatalf("取下的包行应与官服整行同形（未绑省 BindStatus）: %v", bagRow)
	}

	// 再拖回去：从原到期续算（Expires 原样归还，不重置满 30 天）。
	f.s.dispatchCustom(f.pl, entergen.CustomInbound{Opcode: 0x0A, Values: bagToolboxInts(30, 2, 13, 3, 1)})
	f.take()
	if len(st.BagAnchors) != 1 || len(st.BagItems) != 0 {
		t.Fatalf("再拖回应落锚扣件: anchors=%+v bag=%+v", st.BagAnchors, st.BagItems)
	}
	if st.BagAnchors[0].Expires != expire {
		t.Fatalf("再拖回应从原到期续算: got %d want %d", st.BagAnchors[0].Expires, expire)
	}
	assertSavesConsistent(t, saves, "SC_ITEMBAG_005")
}

// bagToolboxInts 整型值表（msg30/msg34 参数构造）。
func bagToolboxInts(values ...int32) []entergen.CustomInboundValue {
	out := make([]entergen.CustomInboundValue, 0, len(values))
	for _, v := range values {
		out = append(out, entergen.CustomInboundValue{Type: 2, Int32: v})
	}
	return out
}

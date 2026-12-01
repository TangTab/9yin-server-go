package entergen

// baganchor_test.go 扩容锚点行方言（baganchor.go）。期望值逐属性转录自两份官服
// 抓包（2026-12-01）：
//   - 登录形态：资料\大号登陆.pcapng（线路 7071）S2C #1693（ITEMBAG_005_q，view3
//     idx1）、#1872（EQUIPBAG_005_q，view122 idx2）、#1903（SC_STUFFBAG_005，
//     view124 idx1，已过期）；
//   - 运行期放置：资料\建号-05-轻功.pcapng（线路 7113）+74.816..+74.900：
//     0x18 行（SC_ITEMBAG_005_fc30，18 项）→ BeginPos → EndPos → BeginTime →
//     LeftTime。

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

func anchorProp(name string, value PropertyValue) ViewProperty {
	return ViewProperty{playerIdx(name), value}
}

// captureNow 大号抓包时刻附近（2026-12-01）：2017 年起算的 30 天包此时早已过期。
const captureNow = int64(1796083200)

// officialHourAnchor 官服 #1693：ITEMBAG_005_q，道具页扩展格 1，剩 164 小时
// （Hardness 向上取整：剩余 163 小时 43 分 20 秒 → 164）。
func officialHourAnchor(slot int) rolestate.BagAnchor {
	return rolestate.BagAnchor{
		Page: 1, Slot: slot, ConfigID: "ITEMBAG_005_q", Boost: 18,
		UID: "7100037-017-1503758473-1170", Bind: 1,
		ItemType: 31, TextureType: 2, ColorLevel: 5, LogicPack: 2, ArtPack: 3244,
		Level: 8, MaxHardiness: 168,
		RemainSec: 163*3600 + 2600, // 已停表（存档形态）
	}
}

// officialDayAnchorExpired 官服 #1903：SC_STUFFBAG_005，材料页扩展格 1，
// 2017-08-06 起算 30 天——已过期，行照发、Hardiness 省略。
func officialDayAnchorExpired() rolestate.BagAnchor {
	return rolestate.BagAnchor{
		Page: 3, Slot: 1, ConfigID: "SC_STUFFBAG_005", Boost: 18,
		UID: "7100037-014-1502018237-8481", Bind: 1,
		ItemType: 31, TextureType: 2, ColorLevel: 5, LogicPack: 41, ArtPack: 3244,
		IsMarketItem: 1, Level: 8, MaxHardiness: 720,
		ValidTime: 30, ValidType: 2, Begin: 1502018424, Expires: 1502018424 + 30*86400,
	}
}

// officialDayAnchorPlaced 官服建号-05-轻功 +74.816：SC_ITEMBAG_005_fc30 刚拖进
// 道具页扩展格 1（BeginTime=1796126743）。
func officialDayAnchorPlaced() rolestate.BagAnchor {
	return rolestate.BagAnchor{
		Page: 1, Slot: 1, ConfigID: "SC_ITEMBAG_005_fc30", Boost: 18,
		UID: "7100604-001-1796126740-9924", Bind: 1,
		ItemType: 31, TextureType: 2, ColorLevel: 4, LogicPack: 41, ArtPack: 3244,
		IsMarketItem: 1, Level: 8, MaxHardiness: 720,
		ValidTime: 30, ValidType: 2, Begin: 1796126743, Expires: 1796126743 + 30*86400,
	}
}

// viewPropFrame 期望的 0x10 VIEWOBJ 单属性帧（objectID=视图、ownerID=行号）。
func viewPropFrame(t *testing.T, view uint32, index uint32, prop IndexedProperty) []byte {
	t.Helper()
	frame, err := ObjectPropertyFrame(view, index, 1, []IndexedProperty{prop})
	if err != nil {
		t.Fatal(err)
	}
	return frame
}

func TestBagAnchorLoginRowOfficialDialect(t *testing.T) {
	// 过期的按天包：20 项，无 Hardiness（官服 n=20）。
	got, err := bagAnchorRow(officialDayAnchorExpired(), captureNow, true)
	if err != nil {
		t.Fatal(err)
	}
	want, err := ViewAddFrame(124, 1, []ViewProperty{
		anchorProp("Type", ByteValue(8)),
		anchorProp("ConfigID", StringValue("SC_STUFFBAG_005")),
		anchorProp("ItemType", Int32Value(31)),
		anchorProp("TextureType", Int32Value(2)),
		anchorProp("ViewID", Int32Value(3)),
		anchorProp("ColorLevel", Int32Value(5)),
		anchorProp("UniqueID", StringValue("7100037-014-1502018237-8481")),
		anchorProp("Amount", Int32Value(1)),
		anchorProp("MaxAmount", Int32Value(1)),
		anchorProp("BindStatus", Int32Value(1)),
		anchorProp("LogicPack", Int32Value(41)),
		anchorProp("ArtPack", Int32Value(3244)),
		anchorProp("ValidTime", Int32Value(30)),
		anchorProp("BeginTime", Int64Value(1502018424)),
		anchorProp("ValidType", Int32Value(2)),
		anchorProp("IsMarketItem", Int32Value(1)),
		anchorProp("Level", ByteValue(8)),
		anchorProp("BeginPos", WordValue(19)),
		anchorProp("EndPos", WordValue(36)),
		anchorProp("MaxHardiness", Int32Value(720)),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("过期按天包的行与官服方言不符:\n got % x\nwant % x", got, want)
	}
	if n := int(binary.LittleEndian.Uint16(got[5:])); n != 20 {
		t.Fatalf("过期按天包属性数=%d, want 20（官服 n=20）", n)
	}

	// 按小时的包：17 项，带 Hardness=164（官服 n=17）；扩展格 1 → 19..36。
	got, err = bagAnchorRow(officialHourAnchor(1), captureNow, true)
	if err != nil {
		t.Fatal(err)
	}
	want, err = ViewAddFrame(3, 1, []ViewProperty{
		anchorProp("Type", ByteValue(8)),
		anchorProp("ConfigID", StringValue("ITEMBAG_005_q")),
		anchorProp("ItemType", Int32Value(31)),
		anchorProp("TextureType", Int32Value(2)),
		anchorProp("ViewID", Int32Value(1)),
		anchorProp("ColorLevel", Int32Value(5)),
		anchorProp("UniqueID", StringValue("7100037-017-1503758473-1170")),
		anchorProp("Amount", Int32Value(1)),
		anchorProp("MaxAmount", Int32Value(1)),
		anchorProp("BindStatus", Int32Value(1)),
		anchorProp("LogicPack", Int32Value(2)),
		anchorProp("ArtPack", Int32Value(3244)),
		anchorProp("Level", ByteValue(8)),
		anchorProp("BeginPos", WordValue(19)),
		anchorProp("EndPos", WordValue(36)),
		anchorProp("Hardiness", Int32Value(164)),
		anchorProp("MaxHardiness", Int32Value(168)),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("按小时包的行与官服方言不符:\n got % x\nwant % x", got, want)
	}

	// 扩展格 2 的包：窗口从 55 起（官服 #1694 道具页 idx2=55..72、#1872 装备页
	// idx2=55..72），不是页内累计的 37。
	second := officialHourAnchor(2)
	second.Page = 2
	row, err := bagAnchorRow(second, captureNow, true)
	if err != nil {
		t.Fatal(err)
	}
	if op, view, idx := viewFrameHead(row); op != 0x18 || view != 122 || idx != 2 {
		t.Fatalf("扩展格 2 的行头异常: %02x/%d/%d", op, view, idx)
	}
	if begin := anchorRowFixed(t, row, "BeginPos"); begin != 55 {
		t.Fatalf("扩展格 2 BeginPos=%d, want 55", begin)
	}
	if end := anchorRowFixed(t, row, "EndPos"); end != 72 {
		t.Fatalf("扩展格 2 EndPos=%d, want 72", end)
	}

	// 零值省略：未绑定包不带 BindStatus。
	unbound := officialHourAnchor(1)
	unbound.Bind = 0
	row, err = bagAnchorRow(unbound, captureNow, true)
	if err != nil {
		t.Fatal(err)
	}
	idx := clientdata.MustPlayerProperty("BindStatus").Index
	if bytes.Contains(row, []byte{byte(idx), byte(idx >> 8)}) {
		t.Fatalf("BindStatus=0 应省略: % x", row)
	}
}

// TestBagAnchorPlaceFramesOfficialDialect 运行期放置帧序（官服 +74.816..+74.900）：
// 0x18 行 18 项（不带 BeginTime/格位）→ BeginPos → EndPos → BeginTime → LeftTime。
// 行里没有任何预清，格位与计时各一帧单属性。
func TestBagAnchorPlaceFramesOfficialDialect(t *testing.T) {
	anchor := officialDayAnchorPlaced()
	now := anchor.Begin
	frames, err := BagAnchorPlaceFrames(anchor, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 5 {
		t.Fatalf("放置应 5 帧（行 + 4 个单属性帧），实得 %d: % x", len(frames), frames)
	}
	row, err := ViewAddFrame(3, 1, []ViewProperty{
		anchorProp("Type", ByteValue(8)),
		anchorProp("ConfigID", StringValue("SC_ITEMBAG_005_fc30")),
		anchorProp("ItemType", Int32Value(31)),
		anchorProp("TextureType", Int32Value(2)),
		anchorProp("ViewID", Int32Value(1)),
		anchorProp("ColorLevel", Int32Value(4)),
		anchorProp("UniqueID", StringValue("7100604-001-1796126740-9924")),
		anchorProp("Amount", Int32Value(1)),
		anchorProp("MaxAmount", Int32Value(1)),
		anchorProp("BindStatus", Int32Value(1)),
		anchorProp("LogicPack", Int32Value(41)),
		anchorProp("ArtPack", Int32Value(3244)),
		anchorProp("ValidTime", Int32Value(30)),
		anchorProp("ValidType", Int32Value(2)),
		anchorProp("IsMarketItem", Int32Value(1)),
		anchorProp("Level", ByteValue(8)),
		anchorProp("Hardiness", Int32Value(720)),
		anchorProp("MaxHardiness", Int32Value(720)),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(frames[0], row) {
		t.Fatalf("放置行与官服方言不符:\n got % x\nwant % x", frames[0], row)
	}
	if n := int(binary.LittleEndian.Uint16(row[5:])); n != 18 {
		t.Fatalf("放置行属性数=%d, want 18（官服 n=18）", n)
	}
	want := [][]byte{
		viewPropFrame(t, 3, 1, NamedProperty("BeginPos", WordValue(19))),
		viewPropFrame(t, 3, 1, NamedProperty("EndPos", WordValue(36))),
		viewPropFrame(t, 3, 1, NamedProperty("BeginTime", Int64Value(1796126743))),
		viewPropFrame(t, 3, 1, NamedProperty("LeftTime", Int32Value(2592000))),
	}
	for i := range want {
		if !bytes.Equal(frames[i+1], want[i]) {
			t.Fatalf("放置第 %d 个单属性帧不符: got % x want % x", i+1, frames[i+1], want[i])
		}
	}
	// 按小时的包：行后只跟格位两帧（没有起算/剩余秒）。
	hour := officialHourAnchor(2)
	frames, err = BagAnchorPlaceFrames(hour, captureNow)
	if err != nil || len(frames) != 3 {
		t.Fatalf("按小时的包放置应 3 帧: %v %d", err, len(frames))
	}
	if !bytes.Equal(frames[1], viewPropFrame(t, 3, 2, NamedProperty("BeginPos", WordValue(55)))) ||
		!bytes.Equal(frames[2], viewPropFrame(t, 3, 2, NamedProperty("EndPos", WordValue(72)))) {
		t.Fatalf("按小时的包格位帧异常: % x", frames)
	}
}

// TestBagAnchorUpdateFrames 更新都是单属性帧：按天推 LeftTime（官服 +59.9s 推
// 2591940），按小时推 Hardness（含到 0——客户端据 Hardiness<=0 判过期）。
func TestBagAnchorUpdateFrames(t *testing.T) {
	anchor := officialDayAnchorPlaced()
	frames, err := BagAnchorUpdateFrames(anchor, anchor.Begin+60)
	if err != nil || len(frames) != 1 ||
		!bytes.Equal(frames[0], viewPropFrame(t, 3, 1, NamedProperty("LeftTime", Int32Value(2591940)))) {
		t.Fatalf("按天的包到点应推 LeftTime=2591940: %v % x", err, frames)
	}
	hour := officialHourAnchor(2)
	hour.Page = 2
	frames, err = BagAnchorUpdateFrames(hour, captureNow)
	if err != nil || len(frames) != 1 ||
		!bytes.Equal(frames[0], viewPropFrame(t, 122, 2, NamedProperty("Hardiness", Int32Value(164)))) {
		t.Fatalf("按小时的包应推 Hardness=164: %v % x", err, frames)
	}
	hour.RemainSec = 0
	frames, _ = BagAnchorUpdateFrames(hour, captureNow)
	if len(frames) != 1 || !bytes.Equal(frames[0], viewPropFrame(t, 122, 2, NamedProperty("Hardiness", Int32Value(0)))) {
		t.Fatalf("按小时的包到期应推 Hardness=0: % x", frames)
	}
	if frames, _ := BagAnchorUpdateFrames(rolestate.BagAnchor{Page: 1}, captureNow); frames != nil {
		t.Fatalf("不计时包无更新: % x", frames)
	}
}

func TestBagAnchorFrames(t *testing.T) {
	state := rolestate.RoleState{BagAnchors: []rolestate.BagAnchor{
		officialHourAnchor(2),
		officialHourAnchor(1),
		officialDayAnchorExpired(), // 过期也照发
	}}
	frames, err := BagAnchorFrames(state, captureNow)
	if err != nil {
		t.Fatal(err)
	}
	// 登录是裸 0x18 行：按页序、格序；没有任何清位帧。
	wantHeads := []struct {
		view, index int
	}{{3, 1}, {3, 2}, {124, 1}}
	if len(frames) != len(wantHeads) {
		t.Fatalf("登录整推应 %d 帧，实得 %d", len(wantHeads), len(frames))
	}
	for i, want := range wantHeads {
		if op, view, index := viewFrameHead(frames[i]); op != 0x18 || view != want.view || index != want.index {
			t.Fatalf("第 %d 帧应 0x18 view=%d idx=%d，实得 %02x/%d/%d", i, want.view, want.index, op, view, index)
		}
	}
	// 无锚点零帧（ReadyFrames 字节级快照不变量）。
	if empty, err := BagAnchorFrames(rolestate.RoleState{}, captureNow); err != nil || len(empty) != 0 {
		t.Fatalf("无锚点应零帧: %d err=%v", len(empty), err)
	}
	// 删除：只发扩展页该格的 0x19。
	remove := BagAnchorRemoveFrames(1, 2)
	if op, view, index := viewFrameHead(remove); op != 0x19 || view != 3 || index != 2 || len(remove) != 5 {
		t.Fatalf("删锚点应单帧 0x19 view=3 idx=2: % x", remove)
	}
}

func TestBagExtViewMapping(t *testing.T) {
	for page, view := range map[int]uint16{1: 3, 2: 122, 3: 124, 4: 126} {
		if BagExtViewOf(page) != view || BagExtPageOf(view) != page {
			t.Fatalf("扩展页映射页 %d ↔ 视图 %d 不互逆", page, view)
		}
	}
	if BagExtViewOf(0) != 0 || BagExtPageOf(2) != 0 || BagExtSlotCapacity() != 2 {
		t.Fatalf("越界/容量异常: %d %d %d", BagExtViewOf(0), BagExtPageOf(2), BagExtSlotCapacity())
	}
}

// anchorRowFixed 行里定宽属性的原值（按 idx 定位：ConfigID 串是 ASCII，不会撞
// idx 字节）。
func anchorRowFixed(t *testing.T, frame []byte, name string) int {
	t.Helper()
	idx := clientdata.MustPlayerProperty(name).Index
	needle := []byte{byte(idx), byte(idx >> 8)}
	for off := 7; off+3 < len(frame); off++ {
		if frame[off] == needle[0] && frame[off+1] == needle[1] {
			return int(binary.LittleEndian.Uint16(frame[off+2:]))
		}
	}
	t.Fatalf("锚点行缺属性 %s: % x", name, frame)
	return 0
}

func viewFrameHead(frame []byte) (op byte, view, idx int) {
	return frame[0], int(binary.LittleEndian.Uint16(frame[1:])), int(binary.LittleEndian.Uint16(frame[3:]))
}

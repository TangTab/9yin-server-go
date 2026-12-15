package entergen

// place_test.go 风水宝地位号进 0x0D 物化帧（appearance.go）：在宝地里带 CurPlaceList（官服 0x0D
// 序：… → CurLevel → CurFillValue → TotalFillValue → CurPlaceList → …；串＝位号十进制）；没在
// 宝地里不带。登录人物数据批不带——官服 36 份流里带它的只有 0x0D 与单属性帧，没有多值 0x10 帧。

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// TestCurPlaceListInMaterializeFrames 0x0D：有宝地才带、串形、排在 CurLevel / TotalFillValue 之后；
// 人物数据批一律不带。
func TestCurPlaceListInMaterializeFrames(t *testing.T) {
	ctx := testContext(t)
	if hasCurPlaceList(appearanceProps(ctx)) {
		t.Error("0x0D: 没在宝地里不该带 CurPlaceList")
	}
	for place, want := range map[int32]string{1: "1", 2: "2", 3: "3", 4: "4", 5: "5", 6: "6"} {
		ctx.State.CurPlace = place
		props := appearanceProps(ctx)
		at := map[string]int{}
		for j, p := range props {
			if _, named := map[string]bool{"CurPlaceList": true, "CurLevel": true, "CurFillValue": true, "TotalFillValue": true, "FillSpeed": true}[p.Name]; named {
				at[p.Name] = j
			}
		}
		i, ok := at["CurPlaceList"]
		if !ok {
			t.Fatalf("0x0D: 位号 %d 没带 CurPlaceList", place)
		}
		for _, before := range []string{"CurLevel", "CurFillValue", "TotalFillValue", "FillSpeed"} {
			if at[before] >= i {
				t.Errorf("0x0D: CurPlaceList 排在第 %d 个，要在 %s（第 %d 个）之后——官服序 CurLevel → CurFillValue → TotalFillValue → CurPlaceList", i, before, at[before])
			}
		}
		if got := props[i].Value.Text; got != want || props[i].Value.kind != 7 {
			t.Errorf("0x0D: CurPlaceList = %q（线型 %d），要串 %q", got, props[i].Value.kind, want)
		}
		if props[i].Index != 768 {
			t.Errorf("0x0D: CurPlaceList 表下标 = %d，要官方 0x09 表的 768", props[i].Index)
		}
		// 人物数据批：位号非 0 也不带。
		if hasCurPlaceList(playerVitalBatchProps(ctx)) {
			t.Errorf("人物数据批: 位号 %d 不该带 CurPlaceList（官服没有多值 0x10 帧带它）", place)
		}
	}
	// 清回无：0x0D 又不带。
	ctx.State.CurPlace = 0
	if hasCurPlaceList(appearanceProps(ctx)) {
		t.Error("0x0D: 位号清 0 后不该带 CurPlaceList")
	}
}

// TestCurPlaceListFrameBytes 帧里的编码：表下标 768（u16）＋串长 2（含 NUL）＋ "2\0"。
func TestCurPlaceListFrameBytes(t *testing.T) {
	ctx := testContext(t)
	ctx.State.CurPlace = 2 // 水
	frame, err := ObjectPropertyFrame(ctx.Identity.ObjectID, ctx.Identity.OwnerID, 0,
		[]IndexedProperty{{Index: 768, Name: "CurPlaceList", Value: StringValue(placeListText(ctx.State.CurPlace))}})
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{0x00, 0x03, 0x02, 0x00, 0x00, 0x00, '2', 0x00}
	if !bytes.Contains(frame, want) {
		t.Fatalf("帧里没有 下标768＋串长2＋\"2\\0\": %x", frame)
	}
	if frame[0] != 0x10 || binary.LittleEndian.Uint16(frame[10:]) != 1 {
		t.Fatalf("不是单属性 0x10 帧: %x", frame[:14])
	}
	for place, wantText := range map[int32]string{0: "", -1: "", 7: "7"} {
		if got := placeListText(place); got != wantText {
			t.Errorf("placeListText(%d) = %q，要 %q", place, got, wantText)
		}
	}
	// 空值（离开宝地）与「6」：对官服单属性帧的原始字节——任务-入门 #19998 是 01 00 00 00 00
	// （长度 1＋NUL）、#18626 是 02 00 00 00 36 00（tmp/fsbd/rawplace 从流里解出来的）。
	for place, want := range map[int32][]byte{
		0: {0x00, 0x03, 0x01, 0x00, 0x00, 0x00, 0x00},
		6: {0x00, 0x03, 0x02, 0x00, 0x00, 0x00, 0x36, 0x00},
	} {
		ctx.State.CurPlace = place
		got, err := ObjectPropertyFrame(ctx.Identity.ObjectID, ctx.Identity.OwnerID, 0,
			[]IndexedProperty{{Index: 768, Name: "CurPlaceList", Value: StringValue(placeListText(place))}})
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(got, want) {
			t.Errorf("位号 %d 的单属性帧 = %x，要含官服形 %x", place, got, want)
		}
	}
}

func hasCurPlaceList(props []IndexedProperty) bool {
	for _, p := range props {
		if p.Name == "CurPlaceList" {
			return true
		}
	}
	return false
}

package fssoloworld

// 背包扩容包受理链测试（bagtoolbox.go）：格数档位表（newtoolbox.ini
// [BagCapacity] 按包行 Level）、msg31 右击瞬时落锚＋扣件、限时同包叠加、
// 永久包（无 ValidTime＝Expires 0，再吃不消耗）、扩展格满防白吃、msg30
// 拖入扩展格（含页不符拒收）、存档一致性（锚点与包不得并存于同一份档）。

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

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

func requireItemProducts(t *testing.T) {
	t.Helper()
	if _, err := res.Stat(filepath.Join("..", "..", "testdata", "ini", "Item", "path_config.xml")); err != nil {
		t.Skipf("构建产物缺席: %v", err)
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

// putPack 背包放一个扩容包（page＝背包分类页）。
func putPack(f *itemUseFixture, slot int, configID string, page int) {
	f.pl.roleState.BagItems = append(f.pl.roleState.BagItems, rolestate.BagItem{
		Slot: slot, ConfigID: configID, ItemType: 31, ViewID: page, Amount: 1, MaxAmount: 1, Seq: 1,
	})
}

func TestParseBagToolbox(t *testing.T) {
	raw := []byte("//背包的配置文件\r\n[Capacity]\r\nBaseCap=18\r\nAddToolBoxCap=2\r\n\r\n[BagCapacity]\r\n//小型\r\n0=2\r\n8=18\r\n11=24\r\n")
	slots, extCap := parseBagToolbox(raw)
	if extCap != 2 || slots[0] != 2 || slots[8] != 18 || slots[11] != 24 {
		t.Fatalf("parseBagToolbox=%v extCap=%d", slots, extCap)
	}
}

func TestUseItemBagPackAnchors(t *testing.T) {
	requireItemProducts(t)
	requireBagToolbox(t) // SC_ITEMBAG_005 Level=8 → +18
	f := newItemUseFixture(t)
	saves := captureRoleSaves(t)
	st := &f.pl.roleState
	putPack(f, 4, "SC_ITEMBAG_005", 1)
	f.s.dispatchCustom(f.pl, useMsg(2, 4, 1))
	frames := f.take()

	// 无功能包＝瞬时生效（无 m25 读条流），帧里应有：锚点行 + 扣件删行对。
	var anchor bool
	for _, frame := range frames {
		if frame[0] == 0x18 {
			view := int(frame[1]) | int(frame[2])<<8
			if view == 3 && frameContains([][]byte{frame}, []byte("SC_ITEMBAG_005")) {
				anchor = true
			}
		}
		if frame[0] == 0x1E && frameContains([][]byte{frame}, []byte("useitem_flow")) {
			t.Fatalf("扩容包无功能包不应有读条流: % x", frame)
		}
	}
	if !anchor {
		t.Fatalf("应有扩展页锚点行: % x", frames)
	}
	if len(st.BagItems) != 0 {
		t.Fatalf("应扣件: %+v", st.BagItems)
	}
	if len(st.BagAnchors) != 1 || st.BagAnchors[0].Page != 1 || st.BagAnchors[0].Slot != 1 ||
		st.BagAnchors[0].Boost != 18 || st.BagAnchors[0].Expires <= 0 {
		t.Fatalf("锚点落档异常: %+v", st.BagAnchors)
	}
	assertSavesConsistent(t, saves, "SC_ITEMBAG_005")

	// 再用同包：叠加有效期（锚点数不变、Expires 后移）。
	putPack(f, 5, "SC_ITEMBAG_005", 1)
	before := st.BagAnchors[0].Expires
	f.s.dispatchCustom(f.pl, useMsg(2, 5, 1))
	f.take()
	if len(st.BagAnchors) != 1 || st.BagAnchors[0].Expires <= before {
		t.Fatalf("同包应叠加有效期: %+v（before %d）", st.BagAnchors, before)
	}
	if len(st.BagItems) != 0 {
		t.Fatalf("叠加也应扣件: %+v", st.BagItems)
	}
}

// 永久包（无 ValidTime：裁缝配方/商城那批）：Expires=0；永久同包再吃无效果。
func TestUseItemBagPackPermanent(t *testing.T) {
	requireItemProducts(t)
	requireBagToolbox(t)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	putPack(f, 4, "ITEMBAG_001", 1) // Level=2 → +6、无 ValidTime
	f.s.dispatchCustom(f.pl, useMsg(2, 4, 1))
	if frames := f.take(); len(frames) == 0 {
		t.Fatal("永久扩容包使用应受理")
	}
	if len(st.BagAnchors) != 1 || st.BagAnchors[0].Boost != 6 || st.BagAnchors[0].Expires != 0 {
		t.Fatalf("永久包锚点应 Boost=6、Expires=0（永久，不得凭空给限期）: %+v", st.BagAnchors)
	}
	putPack(f, 5, "ITEMBAG_001", 1)
	f.s.dispatchCustom(f.pl, useMsg(2, 5, 1))
	if frames := f.take(); len(frames) != 0 {
		t.Fatalf("永久同包再吃无效果应零应答: % x", frames)
	}
	if len(st.BagItems) != 1 {
		t.Fatalf("永久同包再吃不应扣件: %+v", st.BagItems)
	}
}

func TestUseItemBagPackFullNoConsume(t *testing.T) {
	requireItemProducts(t)
	requireBagToolbox(t)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	// 两格扩展位已满（两个与所用包不同 ConfigID 的锚点）。
	st.BagAnchors = []rolestate.BagAnchor{
		{Page: 1, Slot: 1, ConfigID: "SC_ITEMBAG_005", Boost: 18, Expires: 1 << 40},
		{Page: 1, Slot: 2, ConfigID: "SC_ITEMBAG_taosha_1", Boost: 18, Expires: 1 << 40},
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
	if len(st.BagAnchors) != 1 || st.BagAnchors[0].Page != 1 {
		t.Fatalf("拖入扩展格应落锚: %+v", st.BagAnchors)
	}
	if len(st.BagItems) != 0 {
		t.Fatalf("拖入应扣件: %+v", st.BagItems)
	}
	var removed, anchor bool
	for _, frame := range frames {
		if frame[0] == 0x19 && int(frame[1])|int(frame[2])<<8 == 2 {
			removed = true
		}
		if frame[0] == 0x18 && int(frame[1])|int(frame[2])<<8 == 3 {
			anchor = true
		}
	}
	if !removed || !anchor {
		t.Fatalf("应有删行对+锚点行: % x", frames)
	}
	assertSavesConsistent(t, saves, "SC_ITEMBAG_005")

	// 装备箱在装备页（分类页 2＝线上视图 121）：拖到道具页的扩展页(3) → 页不符
	// 拒收、不扣件。srcView 必须报 121 才找得到行——报 2 会走「无件」分支，
	// 断言虽过但没测到页不符。
	putPack(f, 5, "SC_EQUIPBAG_005", 2)
	f.s.dispatchCustom(f.pl, entergen.CustomInbound{Opcode: 0x0A, Values: bagToolboxInts(30, 121, 5, 3, 0)})
	if frames := f.take(); len(frames) != 0 {
		t.Fatalf("页不符应零应答: % x", frames)
	}
	if len(st.BagItems) != 1 || st.BagItems[0].ConfigID != "SC_EQUIPBAG_005" || len(st.BagAnchors) != 1 {
		t.Fatalf("页不符不应扣件/落锚: bag=%+v anchors=%+v", st.BagItems, st.BagAnchors)
	}
	// 同一件拖到装备页的扩展页(122) → 受理（对照：证明上一步拒的是页不符）。
	f.s.dispatchCustom(f.pl, entergen.CustomInbound{Opcode: 0x0A, Values: bagToolboxInts(30, 121, 5, 122, 0)})
	f.take()
	if len(st.BagItems) != 0 || len(st.BagAnchors) != 2 || st.BagAnchors[1].Page != 2 {
		t.Fatalf("拖到对应扩展页应受理: bag=%+v anchors=%+v", st.BagItems, st.BagAnchors)
	}
}

// bagToolboxInts 整型值表（msg30 参数构造）。
func bagToolboxInts(values ...int32) []entergen.CustomInboundValue {
	out := make([]entergen.CustomInboundValue, 0, len(values))
	for _, v := range values {
		out = append(out, entergen.CustomInboundValue{Type: 2, Int32: v})
	}
	return out
}

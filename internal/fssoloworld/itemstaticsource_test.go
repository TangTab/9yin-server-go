package fssoloworld

// itemstaticsource_test.go entergen 行构造的目录联查钩子（entergen.
// ItemStaticSource：背包行/纸娃娃行的 LogicPack、FuncPack、Level）由本包
// init 接线——entergen 单包测试跑不到这段，真闭包此前零覆盖。钩子没接上
// 时行构造静默退回旧行为（无 LogicPack＝客户端删除闸门失效、Level=0＝
// 描述键错位），不报错，必须有用例盯着。

import (
	"bytes"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

func TestItemStaticSourceHookWired(t *testing.T) {
	requireItemProducts(t)
	if entergen.ItemStaticSource == nil {
		t.Fatal("entergen.ItemStaticSource 未接线（客户端删除闸门与描述键会静默退回旧行为）")
	}
	// 真目录取值：玉匣子 LogicPack=41、无 FuncPack、Level=8（desc_SC_EQUIPBAG_005_8）。
	logic, funcPack, level := entergen.ItemStaticSource("SC_EQUIPBAG_005")
	if logic != 41 || funcPack != 0 || level != 8 {
		t.Fatalf("SC_EQUIPBAG_005 logic=%d func=%d level=%d, want 41/0/8", logic, funcPack, level)
	}
	if _, _, level := entergen.ItemStaticSource("no_such_item__"); level != 0 {
		t.Fatalf("目录外物品应全 0, level=%d", level)
	}
	// 落到行上：装备页背包行携 LogicPack=41、Level=8。
	frames, err := entergen.BagItemPushFrames(rolestate.BagItem{
		Slot: 1, ConfigID: "SC_EQUIPBAG_005", ItemType: 31, ViewID: 2, Amount: 1, MaxAmount: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	packIdx := clientdata.MustPlayerProperty("LogicPack").Index
	levelIdx := clientdata.MustPlayerProperty("Level").Index
	var hasPack, hasLevel bool
	for _, frame := range frames {
		if frame[0] != 0x18 {
			continue
		}
		hasPack = hasPack || bytes.Contains(frame, []byte{byte(packIdx), byte(packIdx >> 8), 41, 0, 0, 0})
		hasLevel = hasLevel || bytes.Contains(frame, []byte{byte(levelIdx), byte(levelIdx >> 8), 8})
	}
	if !hasPack || !hasLevel {
		t.Fatalf("背包行应携 LogicPack=41（pack=%t）与 Level=8（level=%t）: % x", hasPack, hasLevel, frames)
	}
}

package fssoloworld

// 轻功书使用链测试（2026-11-30 接入；2433 item_skill_book.go qinggong 分支
// 同源）：LearnSkillPack 目标 qinggong_N → QingGongRec 0x11 记录行 +
// View46 追加行；不进 View40、无 m141/m1 学会提示；已习得 → 零应答不扣件。

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// useQingGongBook 背包放一本轻功书并使用。
func useQingGongBook(t *testing.T, f *itemUseFixture, slot int) {
	t.Helper()
	f.pl.roleState.BagItems = append(f.pl.roleState.BagItems, rolestate.BagItem{
		Slot: slot, ConfigID: "book_qinggong_18", ItemType: 24, ViewID: 1, Amount: 1, MaxAmount: 1, Seq: 1,
	})
	f.s.dispatchCustom(f.pl, useMsg(2, int32(slot), 1))
}

func TestUseItemQingGongBookLearns(t *testing.T) {
	for _, path := range []string{
		filepath.Join("..", "..", "testdata", "ini", "Item", "path_config.xml"),
		filepath.Join("..", "..", "testdata", "ini", "Skill", "skill_static.xml"),
	} {
		if _, err := res.Stat(path); err != nil {
			t.Skipf("构建产物缺席（go run ./tools/datagen item / ./tools/datagen skill）: %v", err)
		}
	}
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	useQingGongBook(t, f, 6)
	accept := f.take()
	if len(accept) == 0 {
		t.Fatal("轻功书使用应受理（读条流）")
	}
	// 状态在受理时落定：类别与容器两集都记、扣件。
	if !qingGongKnown(st, "qinggong_18") {
		t.Fatalf("应习得 qinggong_18: 类别=%v 容器=%v", st.QingGongCategories, st.QingGongSkills)
	}
	if len(st.BagItems) != 0 {
		t.Fatalf("应扣件: bag=%+v", st.BagItems)
	}
	f.finish(t)
	tail := f.take()

	// 尾段：QingGongRec 记录行 + View46 追加行；无 View40 行、无 m141/m1。
	record := clientdata.MustRecordIndexByName("QingGongRec")
	var recordRow, viewRow bool
	for _, frame := range tail {
		if frame[0] == 0x11 {
			index := int(frame[10]) | int(frame[11])<<8
			if index == int(record) && frameContains([][]byte{frame}, []byte("qinggong_18")) {
				recordRow = true
			}
		}
		if frame[0] == 0x18 {
			view := int(frame[1]) | int(frame[2])<<8
			if view == entergen.ViewportQingGong && frameContains([][]byte{frame}, []byte("qinggong_18")) {
				viewRow = true
			}
		}
		if frame[0] == 0x1E && frameContains([][]byte{frame}, []byte("Skill")) {
			t.Fatalf("轻功习得不应发 m141 技能提示: % x", frame)
		}
	}
	if !recordRow || !viewRow {
		t.Fatalf("尾段应含 QingGongRec 记录行与 View46 行: rec=%t view=%t tail=% x", recordRow, viewRow, tail)
	}
	// View46 行与登录行同形（含 IsActive）——重登复现同一视图。
	want, err := entergen.QingGongRowFrame(len(st.QingGongSkills), "qinggong_18")
	if err != nil {
		t.Fatal(err)
	}
	var same bool
	for _, frame := range tail {
		if bytes.Equal(frame, want) {
			same = true
		}
	}
	if !same {
		t.Fatalf("View46 行应与登录行族同形: want % x", want)
	}
}

func TestUseItemQingGongBookAlreadyKnown(t *testing.T) {
	for _, path := range []string{
		filepath.Join("..", "..", "testdata", "ini", "Item", "path_config.xml"),
	} {
		if _, err := res.Stat(path); err != nil {
			t.Skipf("构建产物缺席: %v", err)
		}
	}
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	st.QingGongCategories = []string{"qinggong_18"} // 已习得（种子或先学）
	useQingGongBook(t, f, 7)
	if frames := f.take(); len(frames) != 0 {
		t.Fatalf("已习得应零应答: % x", frames)
	}
	if len(st.BagItems) != 1 || f.busy() {
		t.Fatalf("已习得应不消耗且不读条: bag=%+v busy=%t", st.BagItems, f.busy())
	}
}

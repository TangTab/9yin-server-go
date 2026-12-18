package fssoloworld

// 轻功书使用链测试（官服 2026-12-01 建号-05-轻功.pcapng，线路 7113，
// +112.997..+114.663：book_qinggong_7_fc → qinggong_7）：
//
//	受理：m25[1500, flow_prepare, useitem_flow] → LockStatus=1 → State stand → State life_ss_01
//	结束：m26 → State="" → LockStatus=0
//	     → 0x11 QingGongRec 行 [c0]=类别号 → m98[860] → m141[类别,"QingGong"]
//	     → m1[2,"9491",类别] → 扣件 0x19
//
// **不发 View46 行**、类别不进 QingGongSkills（View46 是登录才推的实例技能行，
// 见大号抓包五行）。已习得 → 零应答不扣件。

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// useQingGongBook 背包放一本轻功书并使用。（requireItemProducts 见 bagtoolbox_test.go）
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
	pinNoteClock(t) // 九阴志笔记在受理时落定
	useQingGongBook(t, f, 6)
	accept := f.take()
	// 受理＝读条流四帧（与武学书同形）：m25 → 行上锁 → State stand → State life_ss_01。
	if len(accept) != 4 {
		t.Fatalf("受理帧数 %d want 4: % x", len(accept), accept)
	}
	if !bytes.Equal(accept[0], mustHex(t, officialUseFlow)) {
		t.Errorf("m25 读条流不符官服: % x", accept[0])
	}
	// 受理时只起读条：类别、扣件都还没落定（读完才落定），读条进行中。
	if qingGongKnown(st, "qinggong_18") || len(st.QingGongCategories) != 0 || len(st.BagItems) != 1 || !f.busy() {
		t.Fatalf("受理时不应落定: 类别=%v bag=%+v busy=%t", st.QingGongCategories, st.BagItems, f.busy())
	}
	f.finish(t)
	tail := f.take()
	// 读完落定：类别入集（只入类别集）、扣件。
	if !qingGongKnown(st, "qinggong_18") || len(st.QingGongCategories) != 1 {
		t.Fatalf("应习得 qinggong_18: 类别=%v", st.QingGongCategories)
	}
	if len(st.QingGongSkills) != 0 {
		t.Fatalf("学类别书不应往 View46 实例集里写: %v", st.QingGongSkills)
	}
	if len(st.BagItems) != 0 || f.busy() {
		t.Fatalf("读完应扣件并清读条态: bag=%+v busy=%t", st.BagItems, f.busy())
	}

	// 尾段帧序（官服 +114.533..+114.663；2026-12-01 初始账号登陆-任务-入门3 #3010..#3020
	// 同形）：m26 → State="" → 行解锁 → QingGongRec 行 → note_wuxue_rec 行 → m98 → m141
	// → m1 → 扣件删行。（官服 m98 之后另有 Cooldown_Kapai 行，未接。）
	ident := f.pl.wireIdent()
	recRow, err := entergen.RecordAddCellsFrame(ident.objectID, ident.ownerID,
		clientdata.MustRecordIndexByName("QingGongRec"),
		[]entergen.RecordCell{entergen.RecordString("qinggong_18")})
	if err != nil {
		t.Fatal(err)
	}
	m98, _ := entergen.CustomMessageFrame(98, entergen.CustomInt(860))
	m141, _ := entergen.CustomMessageFrame(141, entergen.CustomString("qinggong_18"), entergen.CustomString("QingGong"))
	m1, _ := entergen.CustomMessageFrame(1, entergen.CustomInt(2), entergen.CustomString(tipsLearnedSkill), entergen.CustomString("qinggong_18"))
	unlock, err := useItemLockFrame(2, 6, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := [][]byte{
		mustHex(t, officialFlowEnd),
		playerPropFrame(t, "State", entergen.StringValue("")),
		unlock,
		recRow, wantNote(t, f.pl, 0, wuxueNoteQingGong, "qinggong_18"), m98, m141, m1,
	}
	if len(tail) < len(want) {
		t.Fatalf("尾段至少 %d 帧，实得 %d: % x", len(want), len(tail), tail)
	}
	for i := range want {
		if !bytes.Equal(tail[i], want[i]) {
			t.Fatalf("尾段第 %d 帧不符官服帧序:\n got % x\nwant % x", i, tail[i], want[i])
		}
	}
	for _, frame := range tail[len(want):] {
		if frame[0] != 0x19 {
			t.Fatalf("学会提示之后应只剩扣件删行: % x", tail[len(want):])
		}
	}
	// 全程不碰 View46。
	for _, frame := range append(append([][]byte{}, accept...), tail...) {
		if frame[0] == 0x18 && int(frame[1])|int(frame[2])<<8 == entergen.ViewportQingGong {
			t.Fatalf("学轻功不应发 View46 行: % x", frame)
		}
	}
	// 登录整推：轻功视图只有建视图帧（实例集没动）。
	loginRows, err := entergen.QingGongViewFrames(*st)
	if err != nil || len(loginRows) != 1 || loginRows[0][0] != enterCreateViewOp {
		t.Fatalf("登录轻功视图应只有建视图帧: %v % x", err, loginRows)
	}
}

const enterCreateViewOp = 0x15

func TestUseItemQingGongBookAlreadyKnown(t *testing.T) {
	requireItemProducts(t)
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

package fssoloworld

// 轻功书门槛（Type 4 QingGongRec）与帮助窗测试。官服样本：建号-05-轻功2.pcapng
// （2026-12-01，线路 7113）
//   - +219.231 没学 qinggong_4 时用 book_qinggong_5 → +219.266 单帧
//     m1[1,"desc_condition_6422"]，不读条不扣件；
//   - +221.714 学 book_qinggong_4 → 效果段 m1[2,"9491","qinggong_4"] 之后、扣件之前
//     多一帧 m371["qinggong_help"]；
//   - +223.704 再用 book_qinggong_5 → 受理。
// 条件表：6422＝Type 4 QingGongRec Para2=qinggong_4；条件号在学习包行（pack 5）上。
// 实例目标的书（book_QG_WD_005 → QG_WD_005，条件 6423 要 qinggong_5）：门槛同样判；
// 过了照类别书同一套受理——没有官服样本，用户 12-01 裁决「照 qinggong 接入」后真机试。

import (
	"bytes"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

func putBook(f *itemUseFixture, slot int, configID string) {
	f.pl.roleState.BagItems = append(f.pl.roleState.BagItems, rolestate.BagItem{
		Slot: slot, ConfigID: configID, ItemType: 24, ViewID: 1, Amount: 1, MaxAmount: 1, Seq: 1,
	})
}

func TestParseBookGatesType4QingGongRec(t *testing.T) {
	raw := []byte("[6422]\r\nType=4\r\nName=QingGongRec\r\nPara1=0\r\nPara2=qinggong_4\r\nmin=0\r\nDesc=desc_condition_6422\r\n" +
		"[6423]\r\nType=4\r\nName=QingGongRec\r\nPara2=qinggong_5\r\nDesc=desc_condition_6423\r\n" +
		"[7]\r\nType=4\r\nName=SomethingElse\r\nPara2=x\r\n")
	gates := parseBookGates(raw)
	if len(gates) != 2 {
		t.Fatalf("应只收 2 条 Type 4 QingGongRec: %+v", gates)
	}
	g := gates["6422"]
	if g.kind != gateLearnedQingGong || g.require != "qinggong_4" || g.desc != "desc_condition_6422" {
		t.Fatalf("门槛 6422 异常: %+v", g)
	}
	if g := gates["6423"]; g.require != "qinggong_5" || g.desc != "desc_condition_6423" {
		t.Fatalf("门槛 6423 异常: %+v", g)
	}
}

func TestUseItemQingGongBookGate(t *testing.T) {
	requireItemProducts(t)
	deny, _ := entergen.CustomMessageFrame(1, entergen.CustomInt(1), entergen.CustomString("desc_condition_6422"))

	// 没学 qinggong_4：book_qinggong_5 被门槛挡下——单帧 m1[1, Desc]，不读条不扣件。
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	putBook(f, 5, "book_qinggong_5")
	f.s.dispatchCustom(f.pl, useMsg(2, 5, 1))
	frames := f.take()
	if len(frames) != 1 || !bytes.Equal(frames[0], deny) {
		t.Fatalf("门槛不过应只回一帧 m1[1,desc_condition_6422]: % x", frames)
	}
	if f.busy() || len(st.BagItems) != 1 || len(st.QingGongCategories) != 0 {
		t.Fatalf("门槛不过不读条、不扣件、不落记录: busy=%t bag=%+v cats=%v", f.busy(), st.BagItems, st.QingGongCategories)
	}
	// 学会 qinggong_4 后放行。
	st.QingGongCategories = []string{"qinggong_4"}
	f.s.dispatchCustom(f.pl, useMsg(2, 5, 1))
	if accept := f.take(); len(accept) != 4 {
		t.Fatalf("过门槛应受理（读条流四帧）: % x", accept)
	}
	f.finish(t)
	if !qingGongKnown(st, "qinggong_5") || len(st.BagItems) != 0 {
		t.Fatalf("过门槛应学会并扣件: cats=%v bag=%+v", st.QingGongCategories, st.BagItems)
	}

	// 实例目标的轻功书同样先过门槛：book_QG_WD_005（pack 22 → QG_WD_005，需 qinggong_5）。
	f2 := newItemUseFixture(t)
	st2 := &f2.pl.roleState
	putBook(f2, 6, "book_QG_WD_005")
	f2.s.dispatchCustom(f2.pl, useMsg(2, 6, 1))
	deny6423, _ := entergen.CustomMessageFrame(1, entergen.CustomInt(1), entergen.CustomString("desc_condition_6423"))
	if frames := f2.take(); len(frames) != 1 || !bytes.Equal(frames[0], deny6423) {
		t.Fatalf("实例书门槛不过应回 m1[1,desc_condition_6423]: % x", frames)
	}
	if len(st2.BagItems) != 1 || f2.busy() {
		t.Fatalf("门槛不过不扣件: bag=%+v busy=%t", st2.BagItems, f2.busy())
	}
	// 过了门槛：实例目标照类别书同一套受理（用户 12-01 裁决，无官服样本）——
	// 读条流四帧受理；尾段 QingGongRec 行 [c0]=QG_WD_005 → m98 → m141[QG_WD_005,
	// "QingGong"] → m1 → 扣件；不碰 View46。再学同一种是零应答。
	st2.QingGongCategories = []string{"qinggong_5"}
	f2.s.dispatchCustom(f2.pl, useMsg(2, 6, 1))
	if accept := f2.take(); len(accept) != 4 || !f2.busy() {
		t.Fatalf("实例书过门槛应受理（读条流四帧）: % x", accept)
	}
	f2.finish(t)
	tail := f2.take()
	ident := f2.pl.wireIdent()
	recRow, err := entergen.RecordAddCellsFrame(ident.objectID, ident.ownerID,
		clientdata.MustRecordIndexByName("QingGongRec"),
		[]entergen.RecordCell{entergen.RecordString("QG_WD_005")})
	if err != nil {
		t.Fatal(err)
	}
	m141, _ := entergen.CustomMessageFrame(141, entergen.CustomString("QG_WD_005"), entergen.CustomString("QingGong"))
	m1, _ := entergen.CustomMessageFrame(1, entergen.CustomInt(2), entergen.CustomString(tipsLearnedSkill), entergen.CustomString("QG_WD_005"))
	if len(tail) < 7 || !bytes.Equal(tail[3], recRow) || !bytes.Equal(tail[4], enterCustom98()) ||
		!bytes.Equal(tail[5], m141) || !bytes.Equal(tail[6], m1) {
		t.Fatalf("实例书尾段效果帧应与类别书同形（记录行→m98→m141→m1）: % x", tail)
	}
	for _, frame := range tail[7:] {
		if frame[0] != 0x19 {
			t.Fatalf("学会提示之后应只剩扣件删行: % x", tail[7:])
		}
	}
	if !qingGongKnown(st2, "QG_WD_005") || len(st2.BagItems) != 0 || len(st2.QingGongSkills) != 0 {
		t.Fatalf("应记入轻功记录集、扣件、不动 View46: cats=%v skills=%v bag=%+v", st2.QingGongCategories, st2.QingGongSkills, st2.BagItems)
	}
	putBook(f2, 7, "book_QG_WD_005")
	f2.s.dispatchCustom(f2.pl, useMsg(2, 7, 1))
	if frames := f2.take(); len(frames) != 0 || len(st2.BagItems) != 1 {
		t.Fatalf("已习得的实例书应零应答不扣件: % x", frames)
	}
}

func enterCustom98() []byte {
	frame, _ := entergen.CustomMessageFrame(98, entergen.CustomInt(860))
	return frame
}

// 学会 qinggong_4：m1 之后、扣件之前多一帧 m371["qinggong_help"]（仅此一个样本）。
func TestUseItemQingGong4ShowsHelper(t *testing.T) {
	requireItemProducts(t)
	f := newItemUseFixture(t)
	putBook(f, 5, "book_qinggong_4")
	f.s.dispatchCustom(f.pl, useMsg(2, 5, 1))
	if accept := f.take(); len(accept) != 4 {
		t.Fatalf("book_qinggong_4 无门槛应受理: % x", accept)
	}
	f.finish(t)
	tail := f.take()
	m1, _ := entergen.CustomMessageFrame(1, entergen.CustomInt(2), entergen.CustomString(tipsLearnedSkill), entergen.CustomString("qinggong_4"))
	helper, err := entergen.TaskHintFrame("qinggong_help", "")
	if err != nil {
		t.Fatal(err)
	}
	var atM1, atHelper = -1, -1
	for i, frame := range tail {
		if bytes.Equal(frame, m1) {
			atM1 = i
		}
		if bytes.Equal(frame, helper) {
			atHelper = i
		}
	}
	if atM1 < 0 || atHelper != atM1+1 {
		t.Fatalf("m371[qinggong_help] 应紧跟在 m1 之后: m1=%d helper=%d tail=% x", atM1, atHelper, tail)
	}
	for _, frame := range tail[atHelper+1:] {
		if frame[0] != 0x19 {
			t.Fatalf("帮助窗之后应只剩扣件删行: % x", tail[atHelper+1:])
		}
	}
	// 其它类别不带帮助窗。
	if qingGongHelper["qinggong_5"] != "" || qingGongHelper["qinggong_7"] != "" {
		t.Fatal("只有 qinggong_4 有样本")
	}
}

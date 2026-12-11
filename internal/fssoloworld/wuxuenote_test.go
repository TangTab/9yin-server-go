package fssoloworld

// wuxuenote_test.go 九阴志·武学来历与伴生隐藏招式（wuxuenote.go / skillhide.go）：
// 学会簇对官服样本（资料\初始账号登陆-任务-入门3-跳过战斗引导.pcapng，2001 线）。

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// noteClock 钉住的笔记时刻（官服样本那一抓包的墙钟：2026-12-01 19:49:06）。
var noteClock = time.Date(2026, 12, 1, 19, 49, 6, 0, time.Local)

// pinNoteClock 钉住笔记时间源，测试结束还原。
func pinNoteClock(t *testing.T) {
	t.Helper()
	prev := wuxueNoteNow
	wuxueNoteNow = func() time.Time { return noteClock }
	t.Cleanup(func() { wuxueNoteNow = prev })
}

// wantNote 期望的九阴志笔记行帧（时间取钉住的时钟、场景取玩家档、行号显式给）。
func wantNote(t *testing.T, pl *Player, row int, kind int32, name string) []byte {
	t.Helper()
	note := rolestate.WuxueNote{
		Day: 20261201, Time: int32(19*3600 + 49*60 + 6), Scene: pl.roleState.Scene, Kind: kind, Name: name,
	}
	ident := pl.wireIdent()
	frame, err := entergen.WuxueNoteRowFrame(ident.objectID, ident.ownerID, row, note)
	if err != nil {
		t.Fatal(err)
	}
	return frame
}

// 官服 View40 追加行整帧（capwin 现解同一转储）：#10355 主招 idx=18、#10361 隐藏招 idx=19
// （当时账号已学 17 招；夹具是新号，行号 1 / 2——按列比值，见 assertOfficialViewRow）。
const officialYjjx09Row = "182800120015002c06e803000085040d00000043535f78745f796a6a783039006a07134f00006b077d0200009e04016c07692d0600d702ea3d0000fc060270070100000073070700000081070000a04083070000a040a806983a000086070000803f87070000803fe7010000803fe8010000803fe9010000803fea010000803feb010000803f880712b50000"

const officialYjjx09HideRow = "182800130013002c06e803000085041200000043535f78745f796a6a7830395f68696465006a07144f00006b077d0200009e04016c077d2d0600fc0602700701000000730707000000810700002041a8065046000086070000803f87070000803fe7010000803fe8010000803fe9010000803fea010000803feb010000803f880713b50000"

// learnOutline 学会簇的骨架帧：自定义消息（m141/m1/m98）、View40 追加行、记录行；
// 属性帧 / 参数帧 / 扣件帧不列。
type learnOutlineItem struct {
	kind string // "row40" / "m" / "note"
	id   int32  // 自定义消息号 / View40 行号 / 记录行号
	text string // 自定义消息首个串 / 行里的 ConfigID / 笔记里的武学名
}

func learnOutline(t *testing.T, frames [][]byte) []learnOutlineItem {
	t.Helper()
	var out []learnOutlineItem
	for _, frame := range frames {
		switch frame[0] {
		case 0x1E:
			m, err := entergen.ParseCustomMessage(frame)
			if err != nil || len(m.Values) == 0 || m.Values[0].Type != 2 {
				t.Fatalf("自定义消息帧解不开: %x %v", frame, err)
			}
			item := learnOutlineItem{kind: "m", id: m.Values[0].Int32}
			if item.id == 26 {
				continue // 读条流结束帧，不属于学会簇
			}
			for _, v := range m.Values[1:] {
				if v.Type == 6 || v.Type == 7 {
					item.text = v.Text
					break
				}
			}
			out = append(out, item)
		case 0x18:
			if len(frame) < 7 {
				continue
			}
			view := binary.LittleEndian.Uint16(frame[1:])
			if view != entergen.ViewportSkill {
				continue
			}
			out = append(out, learnOutlineItem{kind: "row40", id: int32(binary.LittleEndian.Uint16(frame[3:]))})
			if i := bytes.Index(frame, []byte("CS_")); i >= 0 {
				if end := bytes.IndexByte(frame[i:], 0); end > 0 {
					out[len(out)-1].text = string(frame[i : i+end])
				}
			}
		case 0x11:
			if len(frame) < 16 || binary.LittleEndian.Uint16(frame[10:]) != clientdata.MustRecordIndexByName("note_wuxue_rec") {
				continue
			}
			item := learnOutlineItem{kind: "note", id: int32(binary.LittleEndian.Uint16(frame[12:]))}
			if i := bytes.Index(frame, []byte("CS_")); i >= 0 {
				if end := bytes.IndexByte(frame[i:], 0); end > 0 {
					item.text = string(frame[i : i+end])
				}
			}
			out = append(out, item)
		}
	}
	return out
}

// useSkillBook 用一本招式书并走完读条，返回尾段帧。
func useSkillBook(t *testing.T, f *itemUseFixture, book string) [][]byte {
	t.Helper()
	f.pl.roleState.BagItems = []rolestate.BagItem{
		{Slot: 5, ConfigID: book, ItemType: 23, ViewID: 1, Amount: 1, MaxAmount: 1, Seq: 1},
	}
	f.s.dispatchCustom(f.pl, useMsg(2, 5, 1))
	if accept := f.take(); len(accept) != 4 || !f.busy() {
		t.Fatalf("%s 应受理（读条流四帧）: %x", book, accept)
	}
	f.finish(t)
	return f.take()
}

// TestLearnSkillBookClusterMatchesOfficial 官服学 book_CS_xt_yjjx09（#8819..#8834）：
// View40 行 → m141 → m1 → 九阴志笔记行 → m98 860，隐藏变体 CS_xt_yjjx09_hide 紧跟
// 主招、同一套簇再来一遍（上限同主招）；目录里没有 _hide 的招式（yjjx08，#8865..#8870）
// 只有一套。
func TestLearnSkillBookClusterMatchesOfficial(t *testing.T) {
	requireItemProducts(t)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	st.Scene = `ini\scene\school26_xingtianbao`
	catalog := f.s.skillCatalog()
	if catalog == nil {
		t.Skip("技能目录缺席")
	}
	if _, ok := hidePartnerOf(catalog, "CS_xt_yjjx09"); !ok {
		t.Skip("技能目录里没有 CS_xt_yjjx09_hide")
	}
	if hide, ok := hidePartnerOf(catalog, "CS_xt_yjjx08"); ok {
		t.Fatalf("yjjx08 官服不带隐藏变体，目录里却有 %s", hide.ID)
	}
	pinNoteClock(t)

	tail := useSkillBook(t, f, "book_CS_xt_yjjx09")
	if len(st.Skills) != 2 || st.Skills[0].ConfigID != "CS_xt_yjjx09" || st.Skills[1].ConfigID != "CS_xt_yjjx09_hide" {
		t.Fatalf("应学会主招与隐藏变体: %+v", st.Skills)
	}
	if st.Skills[0].MaxLevel <= 0 || st.Skills[1].MaxLevel != st.Skills[0].MaxLevel {
		t.Fatalf("隐藏变体的修炼上限应同主招: %+v", st.Skills)
	}
	want := []learnOutlineItem{
		{"row40", 1, "CS_xt_yjjx09"}, {"m", 141, "CS_xt_yjjx09"}, {"m", 1, "9491"}, {"note", 0, "CS_xt_yjjx09"}, {"m", 98, ""},
		{"row40", 2, "CS_xt_yjjx09_hide"}, {"m", 141, "CS_xt_yjjx09_hide"}, {"m", 1, "9491"}, {"note", 1, "CS_xt_yjjx09_hide"}, {"m", 98, ""},
	}
	assertOutline(t, learnOutline(t, tail), want)
	// View40 追加行逐字节对官服（主招 / 隐藏招各一行；只豁免行号）。
	viewRows := skillViewRowsOf(tail)
	assertOfficialViewRow(t, viewRows, 1, officialYjjx09Row)
	assertOfficialViewRow(t, viewRows, 2, officialYjjx09HideRow)
	// 行帧逐字节：行 0 / 行 1，类别 2（招式）。
	notes := noteRowsOf(tail)
	if len(notes) != 2 || !bytes.Equal(notes[0], wantNote(t, f.pl, 0, wuxueNoteSkill, "CS_xt_yjjx09")) ||
		!bytes.Equal(notes[1], wantNote(t, f.pl, 1, wuxueNoteSkill, "CS_xt_yjjx09_hide")) {
		t.Fatalf("九阴志笔记行异常: %x | %x", notes[0], notes[1])
	}
	if len(st.WuxueNotes) != 2 || st.WuxueNotes[0].Scene != `ini\scene\school26_xingtianbao` ||
		st.WuxueNotes[0].Area != "" || st.WuxueNotes[1].Kind != wuxueNoteSkill {
		t.Fatalf("笔记档异常: %+v", st.WuxueNotes)
	}

	// 目录里没有隐藏变体的招式：只有主招一套簇，笔记记在第 2 行。
	tail = useSkillBook(t, f, "book_CS_xt_yjjx08")
	if len(st.Skills) != 3 || st.Skills[2].ConfigID != "CS_xt_yjjx08" {
		t.Fatalf("yjjx08 只应学会主招: %+v", st.Skills)
	}
	assertOutline(t, learnOutline(t, tail), []learnOutlineItem{
		{"row40", 3, "CS_xt_yjjx08"}, {"m", 141, "CS_xt_yjjx08"}, {"m", 1, "9491"}, {"note", 2, "CS_xt_yjjx08"}, {"m", 98, ""},
	})
}

// noteRowsOf 一批帧里的九阴志笔记行帧。
func noteRowsOf(frames [][]byte) [][]byte {
	var out [][]byte
	for _, frame := range frames {
		if len(frame) >= 16 && frame[0] == 0x11 &&
			binary.LittleEndian.Uint16(frame[10:]) == clientdata.MustRecordIndexByName("note_wuxue_rec") {
			out = append(out, frame)
		}
	}
	return out
}

func assertOutline(t *testing.T, got, want []learnOutlineItem) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("学会簇骨架 = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("学会簇骨架第 %d 项 = %+v, want %+v（全序列 %v）", i, got[i], want[i], got)
		}
	}
}

// TestHidePartnerCapFollowsMain 主招抬修炼上限时已学的隐藏变体抬到同一上限（只抬不降）；
// 没学隐藏变体、或目录里没有的不记。
func TestHidePartnerCapFollowsMain(t *testing.T) {
	f := newItemUseFixture(t)
	catalog := f.s.skillCatalog()
	if catalog == nil {
		t.Skip("技能目录缺席")
	}
	if _, ok := hidePartnerOf(catalog, "CS_xt_yjjx09"); !ok {
		t.Skip("技能目录里没有 CS_xt_yjjx09_hide")
	}
	if _, ok := hidePartnerOf(nil, "CS_xt_yjjx09"); ok {
		t.Fatal("没有目录不应认出隐藏变体")
	}
	st := &rolestate.RoleState{Skills: []rolestate.StarterSkill{
		{ConfigID: "CS_xt_yjjx09", MaxLevel: 5}, {ConfigID: "CS_xt_yjjx09_hide", MaxLevel: 5}, {ConfigID: "CS_xt_yjjx08", MaxLevel: 5},
	}}
	var plan itemUsePlan
	planVariantRaise(st, catalog, &plan, "CS_xt_yjjx09", 6)
	if len(plan.skillTicks) != 1 || plan.skillTicks[0].index != 1 || plan.skillTicks[0].cap != 6 {
		t.Fatalf("隐藏变体应抬到 6: %+v", plan.skillTicks)
	}
	plan.skillTicks = nil
	planVariantRaise(st, catalog, &plan, "CS_xt_yjjx09", 5)
	planVariantRaise(st, catalog, &plan, "CS_xt_yjjx09", 3) // 书的上限更低也不降
	planVariantRaise(st, catalog, &plan, "CS_xt_yjjx08", 9)
	if len(plan.skillTicks) != 0 {
		t.Fatalf("不降、目录里没有隐藏变体的不记: %+v", plan.skillTicks)
	}
}

// TestHidePartnerLearnPlan 新学主招的伴生计划：玩家没学隐藏变体 → 追加一行（1 级、
// 上限同主招），排在主招之后；老档只学了隐藏变体的 → 不重复追加，只把它的上限抬到
// 主招的上限（不高于现上限就不动）。
func TestHidePartnerLearnPlan(t *testing.T) {
	f := newItemUseFixture(t)
	catalog := f.s.skillCatalog()
	if catalog == nil {
		t.Skip("技能目录缺席")
	}
	hide, ok := hidePartnerOf(catalog, "CS_xt_yjjx09")
	if !ok {
		t.Skip("技能目录里没有 CS_xt_yjjx09_hide")
	}
	pl := &Player{}
	var plan itemUsePlan
	f.s.planVariantLearn(pl, catalog, &plan, "CS_xt_yjjx09", 6)
	if len(plan.learn) != 1 || len(plan.skillTicks) != 0 {
		t.Fatalf("没学过的应追加一行: learn=%+v ticks=%+v", plan.learn, plan.skillTicks)
	}
	row := plan.learn[0]
	if row.ConfigID != hide.ID || row.Level != 1 || row.MaxLevel != 6 || row.StaticData != hide.StaticData {
		t.Fatalf("隐藏变体的学会行异常（1 级、上限同主招）: %+v", row)
	}

	// 老档只学了隐藏变体（上限 5）：不追加、抬到主招的新上限 6。
	pl = &Player{}
	pl.roleState.Skills = []rolestate.StarterSkill{{ConfigID: hide.ID, MaxLevel: 5}}
	plan = itemUsePlan{}
	f.s.planVariantLearn(pl, catalog, &plan, "CS_xt_yjjx09", 6)
	if len(plan.learn) != 0 || len(plan.skillTicks) != 1 || plan.skillTicks[0].index != 0 ||
		plan.skillTicks[0].configID != hide.ID || plan.skillTicks[0].cap != 6 {
		t.Fatalf("已学隐藏变体应只抬上限: learn=%+v ticks=%+v", plan.learn, plan.skillTicks)
	}
	// 主招上限不高于它的现上限：什么都不记。
	plan = itemUsePlan{}
	f.s.planVariantLearn(pl, catalog, &plan, "CS_xt_yjjx09", 5)
	if len(plan.learn) != 0 || len(plan.skillTicks) != 0 {
		t.Fatalf("不高于现上限不应记: learn=%+v ticks=%+v", plan.learn, plan.skillTicks)
	}

	// 触发器授予路径同规则：已学形态行不重复记档；没学过的记一行并返回下标。
	grant := &Player{}
	grant.roleState.Skills = []rolestate.StarterSkill{{ConfigID: hide.ID, MaxLevel: 5}}
	if granted := grantSkillVariants(&grant.roleState, catalog, "CS_xt_yjjx09", 6); len(granted) != 0 || len(grant.roleState.Skills) != 1 {
		t.Fatalf("已学形态行不应重复记档: granted=%v skills=%+v", granted, grant.roleState.Skills)
	}
	grant.roleState.Skills = nil
	if granted := grantSkillVariants(&grant.roleState, catalog, "CS_xt_yjjx09", 6); len(granted) != 1 || granted[0] != 0 ||
		len(grant.roleState.Skills) != 1 || grant.roleState.Skills[0].ConfigID != hide.ID || grant.roleState.Skills[0].MaxLevel != 6 {
		t.Fatalf("没学过的应记一行并返回下标: granted=%v skills=%+v", granted, grant.roleState.Skills)
	}
}

// TestHidePartnerRaisesWithPageBook 学过主招与隐藏变体后再学页书抬上限：两行的
// MaxLevel 一起抬（行级增量，主招在前），不发学会通知、不记笔记。官服没有抬上限的
// 样本——「隐藏变体上限同主招」按学书帧的 MaxLevel 推定（skillhide.go）。
func TestHidePartnerRaisesWithPageBook(t *testing.T) {
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	catalog := f.s.skillCatalog()
	if catalog == nil {
		t.Skip("技能目录缺席")
	}
	if _, ok := hidePartnerOf(catalog, "CS_xt_yjjx09"); !ok {
		t.Skip("技能目录里没有 CS_xt_yjjx09_hide")
	}
	if f.s.itemCatalogOf().Has("book_CS_xt_yjjx0906") == false {
		t.Skip("物品目录里没有 book_CS_xt_yjjx0906")
	}
	pinNoteClock(t)
	useSkillBook(t, f, "book_CS_xt_yjjx09")
	f.take()
	if len(st.Skills) != 2 || st.Skills[0].MaxLevel >= 6 {
		t.Fatalf("前置：应学会主招与隐藏变体（上限低于第 6 页）: %+v", st.Skills)
	}
	base := st.Skills[0].MaxLevel

	tail := useSkillBook(t, f, "book_CS_xt_yjjx0906")
	if len(st.Skills) != 2 || st.Skills[0].MaxLevel <= base || st.Skills[0].MaxLevel > 6 ||
		st.Skills[1].MaxLevel != st.Skills[0].MaxLevel {
		t.Fatalf("页书抬主招上限时隐藏变体应抬到同一上限: base=%d skills=%+v", base, st.Skills)
	}
	if got := learnOutline(t, tail); len(got) != 0 {
		t.Fatalf("抬上限不发学会通知、不记笔记: %v", got)
	}
	if len(st.WuxueNotes) != 2 {
		t.Fatalf("抬上限不记笔记: %+v", st.WuxueNotes)
	}
	main, _ := skillMaxLevelFrame(1, st.Skills[0].MaxLevel)
	partner, _ := skillMaxLevelFrame(2, st.Skills[1].MaxLevel)
	iMain, iPartner := -1, -1
	for i, frame := range tail {
		switch {
		case bytes.Equal(frame, main):
			iMain = i
		case bytes.Equal(frame, partner):
			iPartner = i
		}
	}
	if iMain < 0 || iPartner < 0 || iMain > iPartner {
		t.Fatalf("两行的 MaxLevel 增量帧都应推、主招在前（行 1 → %d、行 2 → %d）: %x", st.Skills[0].MaxLevel, st.Skills[1].MaxLevel, tail)
	}
}

// TestWuxueNoteTableFull 笔记表记满（u16 行号）后：不再记、不发行帧，m98 860 照发。
func TestWuxueNoteTableFull(t *testing.T) {
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	pinNoteClock(t)
	st.WuxueNotes = make([]rolestate.WuxueNote, 0xFFFF)
	b := newFrameBuilder(f.pl)
	f.s.noteWuxueLearned(f.pl, wuxueNoteSkill, "CS_x", b)
	m98, _ := entergen.CustomMessageFrame(98, entergen.CustomInt(860))
	if len(b.frames) != 1 || !bytes.Equal(b.frames[0], m98) {
		t.Fatalf("表满应只发 m98 860: %x", b.frames)
	}
	f.s.sendWuxueNote(f.pl, wuxueNoteSkill, "CS_x")
	if frames := f.take(); len(frames) != 1 || !bytes.Equal(frames[0], m98) {
		t.Fatalf("表满直发路径应只发 m98 860: %x", frames)
	}
	if len(st.WuxueNotes) != 0xFFFF {
		t.Fatalf("表满不应再记: %d", len(st.WuxueNotes))
	}
}

// TestLearnNeiGongBookWritesNote 内功书（官服 #8263..#8268）：书行 → m141 → m1 → 笔记行
// （类别 1）→ m98 860。
func TestLearnNeiGongBookWritesNote(t *testing.T) {
	f := bookFixture(t, true)
	st := &f.pl.roleState
	pinNoteClock(t)
	st.BagItems = []rolestate.BagItem{bookRow(6, "book_a", 2)}
	f.s.dispatchCustom(f.pl, useMsg(2, 6, 1))
	if accept := f.take(); len(accept) != 4 {
		t.Fatalf("内功书应受理（读条流四帧）: %x", accept)
	}
	finishItemFlow(t, f.s, f.pl)
	tail := f.take()
	if len(tail) < 10 {
		t.Fatalf("内功书尾段帧数 %d: %x", len(tail), tail)
	}
	m98, _ := entergen.CustomMessageFrame(98, entergen.CustomInt(860))
	if !bytes.Equal(tail[6], wantNote(t, f.pl, 0, wuxueNoteNeiGong, "ng_jh_201")) || !bytes.Equal(tail[7], m98) {
		t.Fatalf("内功学会后应跟 九阴志笔记行 → m98 860: %x | %x", tail[6], tail[7])
	}
	if len(st.WuxueNotes) != 1 || st.WuxueNotes[0].Kind != wuxueNoteNeiGong || st.WuxueNotes[0].Name != "ng_jh_201" {
		t.Fatalf("笔记档异常: %+v", st.WuxueNotes)
	}
}

// TestTriggerSkillLearnWritesNote 触发器授予（官服引导授予 #18..#21）：m141 → m1 → 笔记行
// → m98 860；静默授予只落档不发帧。
func TestTriggerSkillLearnWritesNote(t *testing.T) {
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	pinNoteClock(t)
	if f.s.skillCatalog() == nil {
		t.Skip("技能目录缺席")
	}
	if !f.s.triggerSkillLearn(f.pl, "CS_xt_yjjx09", false) {
		t.Skip("技能目录里没有 CS_xt_yjjx09")
	}
	frames := f.take()
	if len(st.Skills) != 2 || st.Skills[1].ConfigID != "CS_xt_yjjx09_hide" {
		t.Fatalf("触发器授予也应带上隐藏变体: %+v", st.Skills)
	}
	assertOutline(t, learnOutline(t, frames), []learnOutlineItem{
		{"row40", 1, "CS_xt_yjjx09"}, {"m", 141, "CS_xt_yjjx09"}, {"m", 1, "9491"}, {"note", 0, "CS_xt_yjjx09"}, {"m", 98, ""},
		{"row40", 2, "CS_xt_yjjx09_hide"}, {"m", 141, "CS_xt_yjjx09_hide"}, {"m", 1, "9491"}, {"note", 1, "CS_xt_yjjx09_hide"}, {"m", 98, ""},
	})
	// 笔记行帧与学书路径逐字节同形（类别 2、行号 0 / 1）。
	notes := noteRowsOf(frames)
	if len(notes) != 2 || !bytes.Equal(notes[0], wantNote(t, f.pl, 0, wuxueNoteSkill, "CS_xt_yjjx09")) ||
		!bytes.Equal(notes[1], wantNote(t, f.pl, 1, wuxueNoteSkill, "CS_xt_yjjx09_hide")) {
		t.Fatalf("触发器授予的九阴志笔记行异常: %x | %x", notes[0], notes[1])
	}
	if len(st.WuxueNotes) != 2 || st.WuxueNotes[0].Kind != wuxueNoteSkill || st.WuxueNotes[1].Name != "CS_xt_yjjx09_hide" {
		t.Fatalf("触发器授予的笔记档异常: %+v", st.WuxueNotes)
	}
	// 静默授予：只落档（含隐藏变体），不发帧、不记笔记。
	if !f.s.triggerSkillLearn(f.pl, "CS_xt_yjjx06", true) {
		t.Skip("技能目录里没有 CS_xt_yjjx06")
	}
	if frames := f.take(); len(frames) != 0 {
		t.Fatalf("静默授予不应发帧: %x", frames)
	}
	if len(st.Skills) != 4 || st.Skills[3].ConfigID != "CS_xt_yjjx06_hide" || len(st.WuxueNotes) != 2 {
		t.Fatalf("静默授予只落档: skills=%+v notes=%+v", st.Skills, st.WuxueNotes)
	}
}

// skillViewRowsOf 一批帧里的 View40 追加行。
func skillViewRowsOf(frames [][]byte) [][]byte {
	var out [][]byte
	for _, frame := range frames {
		if len(frame) >= 7 && frame[0] == 0x18 && binary.LittleEndian.Uint16(frame[1:]) == entergen.ViewportSkill {
			out = append(out, frame)
		}
	}
	return out
}

// assertOfficialViewRow 第 idx 行（1 基）的 View40 追加行与官服帧各列值逐一相同。属性序号
// 两张表不同（本仓 2433 fork 的属性表比官服抓包那版多出一批，同名属性序号整体后移），
// 所以只比值：列数相同、每列的值字节相同。
func assertOfficialViewRow(t *testing.T, rows [][]byte, idx int, official string) {
	t.Helper()
	if len(rows) < idx {
		t.Fatalf("View40 追加行只有 %d 行，缺第 %d 行", len(rows), idx)
	}
	want := mustHex(t, official)
	got := rows[idx-1]
	widths := viewRowWidths(t, got)
	ours, theirs := viewRowValues(t, got, widths), viewRowValues(t, want, widths)
	if len(ours) != len(theirs) {
		t.Fatalf("View40 第 %d 行列数 = %d, 官服 %d", idx, len(ours), len(theirs))
	}
	for i := range ours {
		if !bytes.Equal(ours[i], theirs[i]) {
			t.Fatalf("View40 第 %d 行第 %d 列与官服不符:\n got %x\nwant %x", idx, i+1, got, want)
		}
	}
}

// viewRowWidths View40 追加行各列值的线型宽度（按本仓属性表）：定长列取线型宽，串列＝
// u32 长度＋字节。
func viewRowWidths(t *testing.T, frame []byte) []int {
	t.Helper()
	n := int(binary.LittleEndian.Uint16(frame[5:]))
	p, widths := 7, make([]int, 0, n)
	for i := 0; i < n; i++ {
		if p+2 > len(frame) {
			t.Fatalf("View40 行第 %d 列缺序号: %x", i+1, frame)
		}
		code := int(binary.LittleEndian.Uint16(frame[p:]))
		p += 2
		entry, ok := clientdata.PropertyByIndex(code)
		if !ok {
			t.Fatalf("View40 行第 %d 列序号 %d 不在属性表: %x", i+1, code, frame)
		}
		var w int
		switch entry.Type {
		case clientdata.WireByte:
			w = 1
		case clientdata.WireWord:
			w = 2
		case clientdata.WireInt32, clientdata.WireFloat32:
			w = 4
		case clientdata.WireInt64, clientdata.WireObject:
			w = 8
		case clientdata.WireString, clientdata.WireWideString:
			if p+4 > len(frame) {
				t.Fatalf("View40 行第 %d 列缺串长: %x", i+1, frame)
			}
			w = 4 + int(binary.LittleEndian.Uint32(frame[p:]))
		default:
			t.Fatalf("View40 行第 %d 列线型未知: %x", i+1, frame)
		}
		widths = append(widths, w)
		p += w
	}
	if p != len(frame) {
		t.Fatalf("View40 行尾随字节: %x", frame)
	}
	return widths
}

// viewRowValues 按给定宽度切出各列的值字节（整帧恰好切尽）。
func viewRowValues(t *testing.T, frame []byte, widths []int) [][]byte {
	t.Helper()
	p := 7
	values := make([][]byte, 0, len(widths))
	for i, w := range widths {
		if p+2+w > len(frame) {
			t.Fatalf("View40 行第 %d 列越界（宽 %d）: %x", i+1, w, frame)
		}
		values = append(values, frame[p+2:p+2+w])
		p += 2 + w
	}
	if p != len(frame) {
		t.Fatalf("View40 行尾随字节: %x", frame)
	}
	return values
}

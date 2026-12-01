package fssoloworld

// triggerext_test.go 触发器扩展行为（triggerext.go）：再战江湖整簇经事件发放的
// 回传 / 重试语义、item give 的 deliver 三态、配置里 deliver 写错的拒收。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/config"
	"github.com/lizhanyin/9yin-server-go/internal/eventbus"
)

// 预检没过（背包邮箱都满）→ 不置阶段、不切图、不发半截；腾出封位再点就办。
func TestGuideSkipPrecheckRetry(t *testing.T) {
	s, pl, sink := newGuideTestPlayer(t, 46)
	entry, ok := s.itemCatalogOf().Lookup("item_skipsp_001")
	if !ok {
		t.Skip("目录里没有 item_skipsp_001（物品构建产物缺席）")
	}
	guideSwitchGapSoon(t)
	s.readyTail(pl)
	fillBagView(&pl.roleState, entry.ViewID)
	fillMailbox(&pl.roleState, mailBoxCap)
	sink.reset()
	s.clientActivity(pl, guideC2SSkip)
	if pl.roleState.GameStep != guideStepNone || !guidePendingFlag(pl) {
		t.Fatalf("预检没过却置了阶段：step=%d pending=%v", pl.roleState.GameStep, guidePendingFlag(pl))
	}
	for _, line := range sink.lines(t) {
		if strings.HasPrefix(line, "0C") || strings.HasPrefix(line, "11 Accepted") {
			t.Fatalf("预检没过却发了半截：%s", line)
		}
	}
	if triggerFiredHas(&pl.roleState, guideSkipID) || pl.taskAcceptedContains(1647) {
		t.Fatal("预检没过不该记台账、不该接后续任务")
	}
	// 腾出邮箱：再点一次就办，物品转邮件。
	pl.roleState.Letters = nil
	sink.reset()
	s.clientActivity(pl, guideC2SSkip)
	if pl.roleState.GameStep != guideStepSkip || guidePendingFlag(pl) {
		t.Fatalf("腾位后重点应办：step=%d pending=%v", pl.roleState.GameStep, guidePendingFlag(pl))
	}
	if !triggerFiredHas(&pl.roleState, guideSkipID) || len(pl.roleState.Letters) != 1 {
		t.Fatalf("应记账且物品转邮件：fired=%v letters=%d", triggerFiredHas(&pl.roleState, guideSkipID), len(pl.roleState.Letters))
	}
	if !strings.Contains(pl.roleState.Letters[0].Appendix, `Config="item_skipsp_001"`) {
		t.Fatalf("转邮件的附件不对：%+v", pl.roleState.Letters[0])
	}
	// 已办过再点：零帧。
	sink.reset()
	s.clientActivity(pl, guideC2SSkip)
	if lines := sink.lines(t); len(lines) != 0 {
		t.Fatalf("已办过再点不该发帧：%v", lines)
	}
}

// guide_skip 没登记（配置缺这条）→ 不置阶段，留痕；不回落到 Go 写死流程。
func TestGuideSkipNeedsTriggerConfig(t *testing.T) {
	s, pl, _ := newGuideTestPlayer(t, 47)
	path := filepath.Join(t.TempDir(), "trigger.xml")
	if err := os.WriteFile(path, []byte(`<trigger><trigger id="other" source="player:OnReady">
		<behavior kind="mail" op="send" prop="t" text="b"/></trigger></trigger>`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NINEYIN_TRIGGER", path)
	resetTriggerRules()
	t.Cleanup(resetTriggerRules)
	s.triggerReset()
	guideSwitchGapSoon(t)
	s.readyTail(pl)
	s.clientActivity(pl, guideC2SSkip)
	if pl.roleState.GameStep == guideStepSkip || !guidePendingFlag(pl) {
		t.Fatalf("没有 guide_skip 配置却办了再战江湖：step=%d pending=%v", pl.roleState.GameStep, guidePendingFlag(pl))
	}
}

// 单发闸清掉后直接再发事件 → 整簇重走（奖励再发一遍）。
func TestGuideSkipRefireAfterLedgerReset(t *testing.T) {
	s, pl, _ := newGuideTestPlayer(t, 49)
	guideSwitchGapSoon(t)
	s.readyTail(pl)
	s.clientActivity(pl, guideC2SSkip)
	if pl.roleState.GameStep != guideStepSkip {
		t.Fatalf("首点应办：step=%d", pl.roleState.GameStep)
	}
	grooves := pl.roleState.LiveGrooves
	// 再发同一事件：单发闸拦住，零变化。
	r := s.firePlayerEventReported(pl, eventOnGuideChoice, eventbus.VarList{int32(guideStepSkip)})
	if r.fired(guideSkipID) || pl.roleState.LiveGrooves[5] != grooves[5] {
		t.Fatal("单发闸没拦住重发")
	}
	triggerFiredRemove(&pl.roleState, guideSkipID)
	r = s.firePlayerEventReported(pl, eventOnGuideChoice, eventbus.VarList{int32(guideStepSkip)})
	if !r.fired(guideSkipID) || pl.roleState.LiveGrooves[5] != grooves[5]*2 {
		t.Fatalf("清台账后应重触发并把历练再加一遍：grooves=%v", pl.roleState.LiveGrooves)
	}
	// step=4：进 Fire 但条件（arg step = 5）不过——不触发，报告里带原因。
	triggerFiredRemove(&pl.roleState, guideSkipID)
	if r := s.firePlayerEventReported(pl, eventOnGuideChoice, eventbus.VarList{int32(guideStepSingle)}); r.fired(guideSkipID) || r.failure(guideSkipID) != "条件未过" {
		t.Fatalf("step=4 不该触发 guide_skip：fired=%v failure=%q", r.fired(guideSkipID), r.failure(guideSkipID))
	}
	if pl.roleState.LiveGrooves[5] != grooves[5]*2 {
		t.Fatal("step=4 不该再发奖励")
	}
}

// item give 的 deliver：mail 只发邮件；bag 只入包（放不下整条不触发）；auto 入包、
// 放不下转邮件。
func TestTriggerItemDeliverModes(t *testing.T) {
	f := withTriggerHost(t, "")
	s, pl := f.s, f.pl
	st := &pl.roleState
	register := func(deliver string) {
		s.triggerRegister(&eventbus.StageTrigger{ID: "gift", Source: "player:OnGuideChoice", Once: false,
			Behaviors: []eventbus.StageBehavior{{Kind: "item", Op: "give", Deliver: deliver,
				Items: []eventbus.StageItem{{ID: "book_a", Num: 1}}}}})
	}
	fire := func() bool {
		return s.firePlayerEventReported(pl, eventOnGuideChoice, eventbus.VarList{int32(5)}).fired("gift")
	}
	register("mail")
	if !fire() {
		t.Fatal("deliver=mail 应触发")
	}
	if len(st.Letters) != 1 || countBagItems(pl, "book_a") != 0 {
		t.Fatalf("deliver=mail 应只发邮件：letters=%d bag=%d", len(st.Letters), countBagItems(pl, "book_a"))
	}
	entry, _ := s.itemCatalogOf().Lookup("book_a")
	fillBagView(st, entry.ViewID)
	register("bag")
	if fire() {
		t.Fatal("deliver=bag 放不下不该触发")
	}
	register("auto")
	if !fire() || len(st.Letters) != 2 {
		t.Fatalf("deliver=auto 放不下应转邮件：letters=%d", len(st.Letters))
	}
}

// 配置里 deliver 写错 → 整档拒收；大小写归一。
func TestTriggerDeliverRejected(t *testing.T) {
	if _, err := config.ParseTrigger([]byte(`<trigger><trigger id="x" source="player:OnReady">
		<behavior kind="item" op="give" deliver="email"><item id="a"/></behavior></trigger></trigger>`)); err == nil || !strings.Contains(err.Error(), "deliver") {
		t.Fatalf("deliver=email 应拒收：%v", err)
	}
	doc, err := config.ParseTrigger([]byte(`<trigger><trigger id="x" source="player:OnReady">
		<behavior kind="item" op="give" deliver="Mail"><item id="a"/></behavior></trigger></trigger>`))
	if err != nil || doc.Triggers[0].Behaviors[0].Deliver != "mail" {
		t.Fatalf("deliver=Mail 应归一为 mail：doc=%+v err=%v", doc, err)
	}
}

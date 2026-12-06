package fssoloworld

// trigger_insight_test.go 「顿悟」奖励（学武学书 → 概率得历练）挂在事件总线上的测试。
// 官服样本（建号-05-轻功.pcapng +159.361、建号-05-轻功2.pcapng +458.314 等）：扣件之后
// LiveGroove_N=1000 → m1[1,"30516",1] → m24[玩家,1,1] → m24[玩家,40,"huodelilian"]。
// 落哪个槽＝rolestate.AddLiveInsight（五 → 一 先补空槽；规则重放在 rolestate/
// liveinsight_test.go）：夹具五槽全空时头一发补五级，五级已有 1 点（官服新号进第一个
// 场景那一发）时补四级。
// 词汇：事件 OnLearnWuXue {kind, id}；条件 chance；行为 livepoint add。
// npc_test.go 夹具把 chance 的掷点定成永不命中，这里要用概率分支的用例自己改 triggerRoll。

import (
	"bytes"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/eventbus"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// setTriggerRoll 把 chance 掷点定成固定值（用例结束还原）。
func setTriggerRoll(t *testing.T, value int) {
	t.Helper()
	prev := triggerRoll
	triggerRoll = func(int) int { return value }
	t.Cleanup(func() { triggerRoll = prev })
}

// insightFrames 官服顿悟四帧的期望值（历练进 index 号槽后的余额 total）。
func insightFrames(t *testing.T, pl *Player, index int, total int32) [][]byte {
	t.Helper()
	id := pl.entergenIdentity()
	groove, err := entergen.TaskLiveGrooveFrame(id, index, total)
	if err != nil {
		t.Fatal(err)
	}
	notice, _ := entergen.CustomMessageFrame(1, entergen.CustomInt(1), entergen.CustomString("30516"), entergen.CustomInt(1))
	kick, _ := entergen.CustomMessageFrame(24, entergen.CustomObject(id.ObjectID, id.OwnerID), entergen.CustomInt(1), entergen.CustomInt(1))
	effect, _ := entergen.CustomMessageFrame(24, entergen.CustomObject(id.ObjectID, id.OwnerID), entergen.CustomInt(40), entergen.CustomString("huodelilian"))
	return [][]byte{groove, notice, kick, effect}
}

// assertInsightFrames 断言 frames 就是进 index 号槽（余额 total）的官服顿悟四帧。
func assertInsightFrames(t *testing.T, pl *Player, frames [][]byte, index int, total int32) {
	t.Helper()
	want := insightFrames(t, pl, index, total)
	if len(frames) != len(want) || opsOf(frames) != "101e1e1e" {
		t.Fatalf("顿悟应发四帧 0x10/m1/m24/m24：frames=%d ops=%s", len(frames), opsOf(frames))
	}
	for i := range want {
		if !bytes.Equal(frames[i], want[i]) {
			t.Fatalf("顿悟第 %d 帧不符官服方言（应进 %d 号槽、余额 %d）:\n got % x\nwant % x", i, index, total, frames[i], want[i])
		}
	}
}

const insightXML = `<trigger>
  <trigger id="learn_insight" source="player:OnLearnWuXue" once="false">
    <condition kind="chance" value="58"/>
    <behavior kind="livepoint" op="add" value="1" text="30516" prop="huodelilian"/>
  </trigger>
</trigger>`

// 命中：1 点历练按官服落槽（五 → 一 先补空槽），帧序与官服逐帧一致；不是单发，
// 再学再掷、下一发补下一个空槽。
func TestTriggerLearnInsightFrames(t *testing.T) {
	f := withTriggerHost(t, insightXML)
	s, pl := f.s, f.pl
	setTriggerRoll(t, 0) // 落在 [0, 58%) 内
	s.firePlayerEvent(pl, eventOnLearnWuXue, eventbus.VarList{"Skill", "CS_jh_dldm07"})
	assertInsightFrames(t, pl, f.take(), 5, 1000) // 夹具五槽全空：头一发补五级
	if pl.roleState.LiveGrooves[5] != 1000 {
		t.Fatalf("应得 1 点历练（1000 毫）进 5 号槽: %+v", pl.roleState.LiveGrooves)
	}
	if triggerFiredHas(&pl.roleState, "learn_insight") {
		t.Fatal("once=false 不记台账")
	}
	s.firePlayerEvent(pl, eventOnLearnWuXue, eventbus.VarList{"QingGong", "qinggong_7"})
	assertInsightFrames(t, pl, f.take(), 4, 1000) // 五级非空、四级空 → 补四级
	if pl.roleState.LiveGrooves[4] != 1000 || pl.roleState.LiveGrooves[5] != 1000 {
		t.Fatalf("再学应补四级空槽（五级保持 1000）: %+v", pl.roleState.LiveGrooves)
	}
}

// 官服新号形：五级槽已有 1 点（进第一个场景那一发「初来此地」顿悟 30507，进场批里
// 就是 LiveGroove_5=1000），下一发学书顿悟补四级（建号-05-轻功 +159.361：
// LiveGroove_4=1000）；五槽全非空后，五级未积压回五级、五级积压（≥50 点）顺延四级
// （完整引导-女 456.668 / 903.427）。
func TestTriggerLearnInsightOfficialBaseline(t *testing.T) {
	f := withTriggerHost(t, insightXML)
	s, pl := f.s, f.pl
	setTriggerRoll(t, 0)
	pl.roleState.LiveGrooves[5] = 1000
	s.firePlayerEvent(pl, eventOnLearnWuXue, eventbus.VarList{"QingGong", "qinggong_7"})
	assertInsightFrames(t, pl, f.take(), 4, 1000)
	if pl.roleState.LiveGrooves[4] != 1000 || pl.roleState.LiveGrooves[5] != 1000 {
		t.Fatalf("五级已有历练时下一发应补四级空槽: %+v", pl.roleState.LiveGrooves)
	}
	pl.roleState.LiveGrooves = [6]int32{0, 990, 5960, 5850, 5600, 15200}
	s.firePlayerEvent(pl, eventOnLearnWuXue, eventbus.VarList{"Skill", "CS_jh_dldm07"})
	assertInsightFrames(t, pl, f.take(), 5, 16200) // 全非空、五级未积压 → 五级
	if pl.roleState.LiveGrooves[5] != 16200 || pl.roleState.LiveGrooves[4] != 5600 {
		t.Fatalf("五级未积压应进五级: %+v", pl.roleState.LiveGrooves)
	}
	pl.roleState.LiveGrooves = [6]int32{0, 5950, 5880, 5650, 15200, 62400}
	s.firePlayerEvent(pl, eventOnLearnWuXue, eventbus.VarList{"Skill", "CS_jh_dldm07"})
	assertInsightFrames(t, pl, f.take(), 4, 16200) // 五级积压 → 顺延四级
	if pl.roleState.LiveGrooves[4] != 16200 || pl.roleState.LiveGrooves[5] != 62400 {
		t.Fatalf("五级积压应顺延四级: %+v", pl.roleState.LiveGrooves)
	}
}

// 概率边界：掷点 < p% 过、≥ p% 不过；0% 永不、100% 恒过（text 可带 % / 小数）。
func TestTriggerChanceCondition(t *testing.T) {
	f := withTriggerHost(t, `<trigger>
  <trigger id="c58" source="player:OnLearnWuXue" once="false"><condition kind="chance" value="58"/>
    <behavior kind="livepoint" op="add" value="1"/></trigger>
  <trigger id="c0" source="player:OnLearnWuXue" once="false"><condition kind="chance" value="0"/>
    <behavior kind="livepoint" op="add" value="1"/></trigger>
  <trigger id="c100" source="player:OnLearnWuXue" once="false"><condition kind="chance" text="100%"/>
    <behavior kind="livepoint" op="add" value="1"/></trigger>
  <trigger id="cbad" source="player:OnLearnWuXue" once="false"><condition kind="chance" text="abc"/>
    <behavior kind="livepoint" op="add" value="1"/></trigger>
</trigger>`)
	s, pl := f.s, f.pl
	total := func() int32 {
		var sum int32
		for i := 1; i < len(pl.roleState.LiveGrooves); i++ {
			sum += pl.roleState.LiveGrooves[i]
		}
		return sum
	}
	ev := eventbus.VarList{"NeiGong", "ng_jh_201"}
	// 掷 579999：c58 过、c100 过（c0 / cbad 不过）→ 2 点（先补五级、再补四级空槽）。
	setTriggerRoll(t, 579999)
	s.firePlayerEvent(pl, eventOnLearnWuXue, ev)
	f.take()
	if total() != 2000 || pl.roleState.LiveGrooves[5] != 1000 || pl.roleState.LiveGrooves[4] != 1000 {
		t.Fatalf("掷点 579999 应过 c58 与 c100（共 2 点）: %+v", pl.roleState.LiveGrooves)
	}
	// 掷 580000：只剩 c100 → 再 1 点（补三级空槽）。
	setTriggerRoll(t, 580000)
	s.firePlayerEvent(pl, eventOnLearnWuXue, ev)
	f.take()
	if total() != 3000 || pl.roleState.LiveGrooves[3] != 1000 {
		t.Fatalf("掷点 580000 只应过 c100: %+v", pl.roleState.LiveGrooves)
	}
	// 不写提示 / 特效时只有槽帧：每次命中一帧 0x10。
	setTriggerRoll(t, 0)
	f.take()
	s.firePlayerEvent(pl, eventOnLearnWuXue, ev)
	if frames := f.take(); opsOf(frames) != "1010" {
		t.Fatalf("无 text/prop 的 livepoint 应只推槽帧: %s", opsOf(frames))
	}
}

// 历练槽全满：预检不过，不发帧、不记台账、不抛。
func TestTriggerLivepointGroovesFull(t *testing.T) {
	f := withTriggerHost(t, `<trigger>
  <trigger id="once_insight" source="player:OnLearnWuXue"><condition kind="chance" value="100"/>
    <behavior kind="livepoint" op="add" value="1" text="30516"/></trigger>
</trigger>`)
	s, pl := f.s, f.pl
	for i := range pl.roleState.LiveGrooves {
		pl.roleState.LiveGrooves[i] = rolestate.LiveGrooveCap
	}
	setTriggerRoll(t, 0)
	s.firePlayerEvent(pl, eventOnLearnWuXue, eventbus.VarList{"Skill", "x"})
	if frames := f.take(); len(frames) != 0 {
		t.Fatalf("槽满不应发帧: %x", frames)
	}
	if triggerFiredHas(&pl.roleState, "once_insight") {
		t.Fatal("预检不过不记台账（腾出槽后下次再试）")
	}
	// 配置写错：点数 0 / 负 / 超 999、op 不是 add → 预检报错。
	for _, bad := range []string{
		`<trigger id="b" source="player:OnLearnWuXue"><behavior kind="livepoint" op="add" value="0"/></trigger>`,
		`<trigger id="b" source="player:OnLearnWuXue"><behavior kind="livepoint" op="add" value="1000"/></trigger>`,
		`<trigger id="b" source="player:OnLearnWuXue"><behavior kind="livepoint" op="set" value="1"/></trigger>`,
	} {
		f := withTriggerHost(t, "<trigger>"+bad+"</trigger>")
		f.s.firePlayerEvent(f.pl, eventOnLearnWuXue, eventbus.VarList{"Skill", "x"})
		if frames := f.take(); len(frames) != 0 || f.pl.roleState.LiveGrooves != [6]int32{} {
			t.Fatalf("坏配置不应发历练: %s frames=%d", bad, len(frames))
		}
	}
}

// 学书链发事件：右键学一本轻功书 → 扣件删行之后才是顿悟帧；kind / id 事件参数
// 可作条件（只认 QingGong 的规则不被 Skill 书触发）。夹具的掷点永不命中，所以
// 用 chance=100 的规则。
func TestUseItemLearnFiresWuXueEvent(t *testing.T) {
	requireItemProducts(t)
	f := newItemUseFixture(t)
	f.s.triggerReset()
	f.s.triggerRegister(&eventbus.StageTrigger{
		ID: "t_insight_qg", Source: "player:OnLearnWuXue",
		Conditions: []eventbus.StageCondition{{Kind: "chance", Value: 100}, {Kind: "arg", Prop: "kind", Op: "=", Text: "QingGong"}},
		Behaviors:  []eventbus.StageBehavior{{Kind: "livepoint", Op: "add", Value: 1, Text: "30516", Prop: "huodelilian"}},
	})
	useQingGongBook(t, f, 6)
	f.finish(t)
	tail := f.take()
	// 尾段：m26 → State="" → 解锁 → QingGongRec 行 → m98 → m141 → m1 → 扣件删行×2 → 顿悟四帧。
	if len(tail) < 11 || opsOf(tail[len(tail)-6:len(tail)-4]) != "1919" || opsOf(tail[len(tail)-4:]) != "101e1e1e" {
		t.Fatalf("顿悟四帧应排在扣件删行之后: ops=%s", opsOf(tail))
	}
	// 夹具五槽全空：这一发补五级。
	assertInsightFrames(t, f.pl, tail[len(tail)-4:], 5, 1000)
	if f.pl.roleState.LiveGrooves[5] != 1000 {
		t.Fatalf("应得 1 点历练: %+v", f.pl.roleState.LiveGrooves)
	}
	// 武学书（kind=Skill）不触发只认 QingGong 的规则。
	f2 := newItemUseFixture(t)
	f2.s.triggerReset()
	f2.s.triggerRegister(&eventbus.StageTrigger{
		ID: "t_insight_skill", Source: "player:OnLearnWuXue",
		Conditions: []eventbus.StageCondition{{Kind: "chance", Value: 100}, {Kind: "arg", Prop: "kind", Op: "=", Text: "Skill"}},
		Behaviors:  []eventbus.StageBehavior{{Kind: "livepoint", Op: "add", Value: 1, Text: "30516", Prop: "huodelilian"}},
	})
	putBook(f2, 5, "book_qinggong_18")
	f2.s.dispatchCustom(f2.pl, useMsg(2, 5, 1))
	f2.finish(t)
	// 对照：只认 Skill 的规则不被轻功书触发——尾段以扣件删行收尾，没有顿悟帧。
	tail = f2.take()
	if ops := opsOf(tail); !strings.HasSuffix(ops, "1919") {
		t.Fatalf("轻功书不该触发只认 Skill 的规则，尾段应以扣件删行收尾: ops=%s", ops)
	}
	if f2.pl.roleState.LiveGrooves[5] != 0 {
		t.Fatalf("轻功书不该触发只认 Skill 的规则: %+v", f2.pl.roleState.LiveGrooves)
	}
}

// 缺省配置（仓内 testdata/ini/event/trigger_default.xml）带顿悟规则：每本一次、
// 概率是可调的百分数（样本 58，用户 12-01 晚调成 60——用例不钉死数值）、1 点
// 历练、提示 30516、特效 huodelilian。
func TestTriggerDefaultHasLearnInsight(t *testing.T) {
	f := withTriggerHost(t, "")
	f.s.installTriggers() // 登记面到首次发事件才装载：这里不发事件，显式装
	tr := f.s.triggerByID("learn_insight")
	if tr == nil || tr.Once || tr.Source != "player:OnLearnWuXue" || len(tr.Conditions) != 1 || len(tr.Behaviors) != 1 {
		t.Fatalf("缺省配置应有 learn_insight（once=false，单条件单行为）: %+v", tr)
	}
	c, b := tr.Conditions[0], tr.Behaviors[0]
	if c.Kind != "chance" || c.Value <= 0 || c.Value > 100 || b.Kind != "livepoint" || b.Op != "add" || b.Value != 1 ||
		b.Text != "30516" || b.Prop != "huodelilian" {
		t.Fatalf("learn_insight 词汇异常: cond=%+v behavior=%+v", c, b)
	}
}

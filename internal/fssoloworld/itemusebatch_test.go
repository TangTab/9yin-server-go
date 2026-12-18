package fssoloworld

// itemusebatch_test.go 连续使用（itemusebatch.go）：C2S 31 的 count > 1 时服务端替玩家
// 逐件再「右键」——每件各过一遍完整受理；带读条的一件一条读条流、读完自动接下一件；
// 哪一件被拦下 / 没生效就停。
//
// 夹具四套：真实物品目录上的三族丹药（属性修改包脚本，产物缺席即跳过）、礼盒微型产物
// （boxProduct）、消耗品微型产物（useFaceFixture）。

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/jingmai"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// 连续使用夹具件（部署根 tool_item.ini 实查，tmp/danitems/readbaritems.py）。
const (
	danFillReadNoCDItem = "additem_0023"   // 12000修为丹：PropName=CurFillValue，读条 3000ms interact035，无冷却、无使用条件
	danZhenQiReadItem   = "sd_hd_fish_001" // 黄金鲤鱼-10W真气：PropName=AddZhenQi，读条 500ms interact041，占额度，无冷却
)

// useBatchItem 背包放一行（amount 件），按 count 用；带读条的逐条读完（连续使用会自动
// 起下一条读条）。返回全部帧摘要。
func useBatchItem(t *testing.T, s *Server, pl *Player, take func() [][]byte, configID string, page, amount, count int) []string {
	t.Helper()
	pl.roleState.BagItems = []rolestate.BagItem{
		{Slot: 5, ConfigID: configID, ViewID: page, Amount: amount, MaxAmount: amount, Seq: 1},
	}
	take()
	s.dispatchCustom(pl, useMsg(wireViewOfPage(page), 5, int32(count)))
	return describeFrames(t, finishAllUses(t, s, pl, take), time.Now())
}

// finishAllUses 收下行，读条进行中就驱动读条结束，直到没有读条为止；返回全部帧。
func finishAllUses(t *testing.T, s *Server, pl *Player, take func() [][]byte) [][]byte {
	t.Helper()
	var frames [][]byte
	for {
		pl.itemUseMu.Lock()
		flow := pl.itemUse
		pl.itemUseMu.Unlock()
		frames = append(frames, take()...)
		if flow == nil {
			return frames
		}
		s.finishItemUse(pl, flow)
	}
}

// batchIndexes 带前缀的帧摘要下标（按序）。
func batchIndexes(lines []string, prefix string) []int {
	var out []int
	for i, line := range lines {
		if strings.HasPrefix(line, prefix) {
			out = append(out, i)
		}
	}
	return out
}

// cooldownRowsOf 玩家冷却表里某一类别的行数。
func cooldownRowsOf(pl *Player, category uint32) int {
	pl.combat.mu.Lock()
	defer pl.combat.mu.Unlock()
	n := 0
	for _, row := range pl.combat.cooldowns {
		if row.category == category {
			n++
		}
	}
	return n
}

// countSaves 统计测试期间的存档次数（roleSaveObserver 观测缝）。
func countSaves(t *testing.T) *int {
	t.Helper()
	n := 0
	prev := roleSaveObserver
	roleSaveObserver = func([]byte) { n++ }
	t.Cleanup(func() { roleSaveObserver = prev })
	return &n
}

// 修为丹连用 3 件（背包 5 件）：修为 +3×值、三句「获得修为 N 点」、余 2 件；功能包 101
// 不读条；每件「提示 → 扣件」成对按序；一批只存一次档。
func TestUseItemBatchFaculty(t *testing.T) {
	f := newItemUseFixture(t)
	writeDanLuaRoot(t)
	page, prop, value := danItem(t, f.s, danFacultyItem)
	if prop != "Faculty" {
		t.Fatalf("%s 的 PropName = %q，要 Faculty", danFacultyItem, prop)
	}
	st := &f.pl.roleState
	st.Faculty = 100
	saves := countSaves(t)
	lines := useBatchItem(t, f.s, f.pl, f.take, danFacultyItem, page, 5, 3)
	if got := int(st.Faculty); got != 100+3*value {
		t.Fatalf("修为 = %d，要 %d：%v", got, 100+3*value, lines)
	}
	notice := fmt.Sprintf("m1(i:1,s:1012,i:%d)", value)
	notices, pushes := batchIndexes(lines, notice), batchIndexes(lines, "op18")
	if len(notices) != 3 || len(pushes) != 3 {
		t.Fatalf("应三句提示、三次减堆：提示 %d 扣件 %d：%v", len(notices), len(pushes), lines)
	}
	if hasLinePrefix(lines, "m25(") {
		t.Fatalf("功能包 101 瞬时，不该有读条流：%v", lines)
	}
	// 第 k 件的提示在第 k 次扣件之前、在第 k-1 次扣件之后。
	for i := range notices {
		if notices[i] > pushes[i] {
			t.Fatalf("第 %d 件的提示应排在它的扣件帧之前：%v", i+1, lines)
		}
		if i > 0 && notices[i] < pushes[i-1] {
			t.Fatalf("第 %d 件的提示应排在上一次扣件帧之后：%v", i+1, lines)
		}
	}
	if got := bagAmount(st); got != 2 {
		t.Fatalf("应扣 3 件余 2，得 %d", got)
	}
	if *saves != 1 {
		t.Fatalf("一批 3 件应只存 1 次档，得 %d", *saves)
	}
}

// 申报 10 件、背包只有 3 件：按余量用 3 件，行删净（最后一件是删行对，不减堆）；行没了
// 再点零应答。
func TestUseItemBatchClampedToRow(t *testing.T) {
	f := newItemUseFixture(t)
	writeDanLuaRoot(t)
	page, prop, value := danItem(t, f.s, danFacultyItem)
	if prop != "Faculty" {
		t.Fatalf("%s 的 PropName = %q，要 Faculty", danFacultyItem, prop)
	}
	st := &f.pl.roleState
	st.Faculty = 100
	lines := useBatchItem(t, f.s, f.pl, f.take, danFacultyItem, page, 3, 10)
	if got := int(st.Faculty); got != 100+3*value {
		t.Fatalf("修为 = %d，要 %d（余量 3 件）：%v", got, 100+3*value, lines)
	}
	if len(st.BagItems) != 0 {
		t.Fatalf("3 件应全部用掉、行删净：%+v", st.BagItems)
	}
	if n := len(batchIndexes(lines, fmt.Sprintf("m1(i:1,s:1012,i:%d)", value))); n != 3 {
		t.Fatalf("应三句提示，得 %d：%v", n, lines)
	}
	if n := len(batchIndexes(lines, "op18")); n != 2 {
		t.Fatalf("应两次减堆 + 最后一件删行，减堆得 %d：%v", n, lines)
	}
	f.s.dispatchCustom(f.pl, useMsg(wireViewOfPage(page), 5, 1))
	if extra := f.take(); len(extra) != 0 {
		t.Fatalf("行已删净不该再有应答：%v", describeFrames(t, extra, time.Now()))
	}
}

// 瞬时的连用一整堆（修为丹 500 件）：同一拍里逐件办完，耗时看量级（事件循环被占的时长）。
func TestUseItemBatchInstantWholeStack(t *testing.T) {
	f := newItemUseFixture(t)
	writeDanLuaRoot(t)
	page, prop, value := danItem(t, f.s, danFacultyItem)
	if prop != "Faculty" {
		t.Fatalf("%s 的 PropName = %q，要 Faculty", danFacultyItem, prop)
	}
	st := &f.pl.roleState
	st.Faculty = 100
	const n = 500
	st.BagItems = []rolestate.BagItem{{Slot: 5, ConfigID: danFacultyItem, ViewID: page, Amount: n, MaxAmount: n, Seq: 1}}
	f.take()
	start := time.Now()
	f.s.dispatchCustom(f.pl, useMsg(wireViewOfPage(page), 5, n))
	frames := f.take()
	elapsed := time.Since(start)
	if got := int(st.Faculty); got != 100+n*value || len(st.BagItems) != 0 {
		t.Fatalf("500 件应全用掉：修为 %d（要 %d）余行 %d", got, 100+n*value, len(st.BagItems))
	}
	if n := len(batchIndexes(describeFrames(t, frames, time.Now()), "m1(i:1,s:1012,")); n != 500 {
		t.Fatalf("应 500 句「获得修为」，得 %d", n)
	}
	t.Logf("500 件瞬时连用：%d 帧，耗时 %v", len(frames), elapsed)
}

// 易筋丹连用 5 件（招式 1 层、修炼上限 2 层）：第 1 件灌 1 万，第 2 件只灌差额、升到
// 2 层（上限），第 3 件预检不过（「武学已升至当前可修炼的最大阶层」）——连续使用停在
// 那里，后面 3 件不动；拒收提示照单件的口径发，排在前面几件之后，只有一句。
func TestUseItemBatchStopsWhenCapped(t *testing.T) {
	f := newItemUseFixture(t)
	writeDanLuaRoot(t)
	s, st := f.s, &f.pl.roleState
	level1 := danLevelFill(t, s, danFixtureSkill, 1)
	page, prop, value := danItem(t, s, danFillItem)
	if prop != "CurFillValue" || value >= level1 {
		t.Skipf("%s：PropName=%s 值=%d，与夹具层需求 %d 配不上", danFillItem, prop, value, level1)
	}
	danSkill(st, 1, 2)
	s.dispatchCustom(f.pl, facultySelectMessage(danFixtureSkill, false))
	f.take()

	lines := useBatchItem(t, s, f.pl, f.take, danFillItem, page, 5, 5)
	if st.Skills[0].Level != 2 || st.Skills[0].Fill != 0 {
		t.Fatalf("应升到修炼上限 2 层、进度归零，得 L%d/%d：%v", st.Skills[0].Level, st.Skills[0].Fill, lines)
	}
	if got := bagAmount(st); got != 3 {
		t.Fatalf("应用 2 件余 3，得 %d", got)
	}
	for _, want := range []string{
		fmt.Sprintf("m1(i:1,s:8043,s:%s,i:%d)", danFixtureSkill, value),
		fmt.Sprintf("m1(i:1,s:8043,s:%s,i:%d)", danFixtureSkill, level1-value),
		fmt.Sprintf("m1(i:1,s:8006,s:%s,i:2)", danFixtureSkill),
	} {
		if !hasLinePrefix(lines, want) {
			t.Fatalf("缺 %s：%v", want, lines)
		}
	}
	capped := batchIndexes(lines, "m1(i:1,s:8014)")
	if len(capped) != 1 || capped[0] < batchIndexes(lines, "m1(i:1,s:8006")[0] ||
		capped[0] < batchIndexes(lines, "op18")[1] {
		t.Fatalf("「已到修炼上限」应只有一句、排在第 2 件的升层簇与扣件之后：%v", lines)
	}
	if hasLinePrefix(lines, "m25(") {
		t.Fatalf("功能包 101 瞬时，不该有读条流：%v", lines)
	}
}

// 第 1 件就被拒的批（没选修炼武学用易筋丹，申报 3 件）：只回那一句提示、不扣件、不存档
// ——和手动点一次被拒一样，不因为申报了多件就多提示。
func TestUseItemBatchDeniedSavesNothing(t *testing.T) {
	f := newItemUseFixture(t)
	writeDanLuaRoot(t)
	s, st := f.s, &f.pl.roleState
	page, _, _ := danItem(t, s, danFillItem)
	saves := countSaves(t)
	lines := useBatchItem(t, s, f.pl, f.take, danFillItem, page, 3, 3)
	if len(lines) != 1 || !hasLinePrefix(lines, "m1(i:1,s:8013)") {
		t.Fatalf("没选修炼武学应只回一句 8013：%v", lines)
	}
	if got := bagAmount(st); got != 3 {
		t.Fatalf("不该扣件，余 %d", got)
	}
	if *saves != 0 {
		t.Fatalf("被拒的批不该存档，得 %d", *saves)
	}
}

// 受理成立、效果没落定的那一件：属性修改包脚本的 on_use 回非 0（没生效，宿主作废不扣件）
// ——连续使用停在这一件，后面的件不再跑脚本。第 1 件生效、第 2 件起没生效；脚本每次调用
// 都留痕（修为 +1），申报 4 件只该跑 2 次。（通用物品脚本的返回值宿主不看，这条只对
// 属性修改包 / 条件开包两族成立。）
func TestUseItemBatchStopsWhenUnitVoids(t *testing.T) {
	f := newItemUseFixture(t)
	page, prop, _ := danItem(t, f.s, danFacultyItem)
	if prop != "Faculty" {
		t.Fatalf("%s 的 PropName = %q，要 Faculty", danFacultyItem, prop)
	}
	writeLuaRoot(t, map[string]string{"define": "TYPE_PLAYER = 2\nTIPSTYPE_SYSTEMNO = 1\n", "item/propmodify/faculty": `
calls = 0
function on_use(item, target)
	calls = calls + 1
	nx_add_faculty(target, 1)
	if calls >= 2 then
		return 1
	end
	return 0
end`})
	st := &f.pl.roleState
	st.Faculty = 100
	useBatchItem(t, f.s, f.pl, f.take, danFacultyItem, page, 4, 4)
	if got := int(st.Faculty); got != 102 {
		t.Fatalf("第 2 件没生效之后不该再跑后面的件：修为 = %d，要 102（跑了 2 次）", got)
	}
	if got := bagAmount(st); got != 3 {
		t.Fatalf("只该扣生效的那 1 件，余 3，得 %d", got)
	}
}

// 脚本一次自扣多件、行提前用光：每件自扣 2，背包 5 件申报 5 件——第 1、2 件各扣 2，第 3 件
// 脚本扣不动（余 1 扣不了 2）由宿主扣 1、行删净，第 4、5 件不起（行已不在）。
func TestUseItemBatchRowGoneMidway(t *testing.T) {
	f := newItemUseFixture(t)
	page, prop, _ := danItem(t, f.s, danFacultyItem)
	if prop != "Faculty" {
		t.Fatalf("%s 的 PropName = %q，要 Faculty", danFacultyItem, prop)
	}
	writeLuaRoot(t, map[string]string{"define": "TYPE_PLAYER = 2\nTIPSTYPE_SYSTEMNO = 1\n", "item/propmodify/faculty": `
function on_use(item, target)
	nx_add_faculty(target, 1)
	nx_inc_property(item, "Amount", -2)
	return 0
end`})
	st := &f.pl.roleState
	st.Faculty = 100
	useBatchItem(t, f.s, f.pl, f.take, danFacultyItem, page, 5, 5)
	if got := int(st.Faculty); got != 103 {
		t.Fatalf("行用光后不该再跑：修为 = %d，要 103（跑了 3 次）", got)
	}
	if len(st.BagItems) != 0 {
		t.Fatalf("5 件应全部用光、行删净：%+v", st.BagItems)
	}
}

// 带读条的脚本丹药连用（12000修为丹，读条 3000ms）：一件一条读条流，读条结束才落效果；
// 这一件扣了件就紧接着起下一条读条（同一次读条结束段里）。
func TestUseItemBatchReadBarScriptChains(t *testing.T) {
	f := newItemUseFixture(t)
	writeDanLuaRoot(t)
	s, st := f.s, &f.pl.roleState
	page, prop, value := danItem(t, s, danFillReadNoCDItem)
	def, ok := s.itemCatalogOf().Definition(danFillReadNoCDItem)
	funcPack, hasPack := def.FuncPack()
	if !ok || !hasPack || prop != "CurFillValue" || funcPack.PrepareTimeMS <= 0 || value <= 0 {
		t.Skipf("%s 不是带读条的修炼度丹（prop=%s）", danFillReadNoCDItem, prop)
	}
	level1 := danLevelFill(t, s, danFixtureSkill, 1)
	if value >= level1 {
		t.Skipf("%s 值 %d 不小于层需求 %d，配不上夹具", danFillReadNoCDItem, value, level1)
	}
	danSkill(st, 1, 5)
	st.FacultyName = danFixtureSkill
	start := fmt.Sprintf("m25(i:%d,s:flow_prepare,s:useitem_flow)", funcPack.PrepareTimeMS)

	st.BagItems = []rolestate.BagItem{{Slot: 5, ConfigID: danFillReadNoCDItem, ViewID: page, Amount: 3, MaxAmount: 3, Seq: 1}}
	f.take()
	s.dispatchCustom(f.pl, useMsg(wireViewOfPage(page), 5, 2))

	// 受理：只起读条，不落效果不扣件。
	accept := describeFrames(t, f.take(), time.Now())
	if !f.busy() || !hasLinePrefix(accept, start) {
		t.Fatalf("应起读条流：%v", accept)
	}
	if st.Skills[0].Level != 1 || st.Skills[0].Fill != 0 || bagAmount(st) != 3 {
		t.Fatalf("受理时不落效果不扣件：L%d/%d 余 %d", st.Skills[0].Level, st.Skills[0].Fill, bagAmount(st))
	}
	// 第 1 条读条结束：这一件的效果与扣件之后，紧接着是第 2 件的读条流。
	f.finish(t)
	lines := describeFrames(t, f.take(), time.Now())
	end, next := batchIndexes(lines, "m26()"), batchIndexes(lines, start)
	if len(end) != 1 || len(next) != 1 || next[0] < end[0] {
		t.Fatalf("读条结束段之后应自动起第 2 条读条流：%v", lines)
	}
	if !hasLinePrefix(lines, "LockStatus=0") || !hasLinePrefix(lines[next[0]+1:], "LockStatus=1") {
		t.Fatalf("第 1 条读完解锁、第 2 条起跑再上锁：%v", lines)
	}
	if n := len(batchIndexes(lines, "m1(i:1,s:8043")); n != 1 {
		t.Fatalf("第 1 条读条结束只落这一件的效果（1 句），得 %d：%v", n, lines)
	}
	if st.Skills[0].Level != 1 || st.Skills[0].Fill != value || bagAmount(st) != 2 || !f.busy() {
		t.Fatalf("第 1 件读完：应 L1/%d 余 2、第 2 条读条进行中，得 L%d/%d 余 %d busy=%t",
			value, st.Skills[0].Level, st.Skills[0].Fill, bagAmount(st), f.busy())
	}
	// 读条进行中再点：静默（官服连点零应答）。
	s.dispatchCustom(f.pl, useMsg(wireViewOfPage(page), 5, 1))
	if extra := f.take(); len(extra) != 0 {
		t.Fatalf("读条进行中应零应答：%v", describeFrames(t, extra, time.Now()))
	}
	// 第 2 条读条结束：灌满升层，申报的 2 件用完——不再起新读条（背包里那 1 件是别的）。
	f.finish(t)
	lines = describeFrames(t, f.take(), time.Now())
	if st.Skills[0].Level != 2 || st.Skills[0].Fill != 0 || bagAmount(st) != 1 || f.busy() {
		t.Fatalf("两件用完应 L2、余 1、无读条：L%d/%d 余 %d busy=%t：%v", st.Skills[0].Level, st.Skills[0].Fill, bagAmount(st), f.busy(), lines)
	}
	if !hasLinePrefix(lines, "m26()") || hasLinePrefix(lines, start) || !hasLinePrefix(lines, "m1(i:1,s:8006") {
		t.Fatalf("第 2 条读条结束段：m26 起头、升层簇、不再起新读条：%v", lines)
	}
}

// 连到修炼上限就停：1 层（上限 2）连用 3 件——第 1 件灌 1.2 万，第 2 件灌差额升到 2 层
// （上限），第 3 件预检不过：不起读条、不扣件，「已到修炼上限」排在第 2 件的读条结束段
// 之后。
func TestUseItemBatchReadBarScriptStopsWhenCapped(t *testing.T) {
	f := newItemUseFixture(t)
	writeDanLuaRoot(t)
	s, st := f.s, &f.pl.roleState
	page, prop, value := danItem(t, s, danFillReadNoCDItem)
	def, ok := s.itemCatalogOf().Definition(danFillReadNoCDItem)
	funcPack, hasPack := def.FuncPack()
	if !ok || !hasPack || prop != "CurFillValue" || funcPack.PrepareTimeMS <= 0 || value <= 0 {
		t.Skipf("%s 不是带读条的修炼度丹（prop=%s）", danFillReadNoCDItem, prop)
	}
	level1 := danLevelFill(t, s, danFixtureSkill, 1)
	if value >= level1 {
		t.Skipf("%s 值 %d 不小于层需求 %d，配不上夹具", danFillReadNoCDItem, value, level1)
	}
	danSkill(st, 1, 2)
	st.FacultyName = danFixtureSkill

	lines := useBatchItem(t, s, f.pl, f.take, danFillReadNoCDItem, page, 3, 3)
	if st.Skills[0].Level != 2 || bagAmount(st) != 1 || f.busy() {
		t.Fatalf("应用 2 件升到上限、余 1、无读条：L%d 余 %d busy=%t：%v", st.Skills[0].Level, bagAmount(st), f.busy(), lines)
	}
	start := fmt.Sprintf("m25(i:%d,s:flow_prepare,s:useitem_flow)", funcPack.PrepareTimeMS)
	if n := len(batchIndexes(lines, start)); n != 2 {
		t.Fatalf("应两条读条流（第 3 件不起），得 %d：%v", n, lines)
	}
	if n := len(batchIndexes(lines, "m1(i:1,s:8043")); n != 2 {
		t.Fatalf("应灌两件，得 %d：%v", n, lines)
	}
	capped := batchIndexes(lines, "m1(i:1,s:8014)")
	if len(capped) != 1 || capped[0] < batchIndexes(lines, "m1(i:1,s:8006")[0] || capped[0] < batchIndexes(lines, "op18")[0] {
		t.Fatalf("「已到修炼上限」应只有一句、排在第 2 件的读条结束段之后：%v", lines)
	}
}

// 连续使用不绕冷却：混元易筋丹【达摩派】带 24 小时冷却（类别 27245）——连用申报 2 件，
// 第 1 件读完起了冷却，第 2 件被冷却闸拦下（静默）：不再起读条、不扣件。
func TestUseItemBatchReadBarCooldownStopsChain(t *testing.T) {
	f := newItemUseFixture(t)
	writeDanLuaRoot(t)
	s, st := f.s, &f.pl.roleState
	allowUseCondition(t, s, "121671")
	page, prop, value := danItem(t, s, danFillReadItem)
	def, ok := s.itemCatalogOf().Definition(danFillReadItem)
	category, coolDown := def.Int("CoolDownCategory"), def.Int("CoolDownTime")
	if !ok || prop != "CurFillValue" || category <= 0 || coolDown <= 0 {
		t.Skipf("%s 不带使用冷却", danFillReadItem)
	}
	danLevelFill(t, s, danFixtureSkill, 1)
	if value <= 0 {
		t.Skipf("%s 值 %d", danFillReadItem, value)
	}
	danSkill(st, 1, 5)
	st.FacultyName = danFixtureSkill

	lines := useBatchItem(t, s, f.pl, f.take, danFillReadItem, page, 2, 2)
	if st.Skills[0].Level != 2 || bagAmount(st) != 1 || f.busy() {
		t.Fatalf("冷却中的第 2 件不该用：L%d 余 %d busy=%t：%v", st.Skills[0].Level, bagAmount(st), f.busy(), lines)
	}
	if n := len(batchIndexes(lines, "m25(")); n != 1 {
		t.Fatalf("应只有一条读条流，得 %d：%v", n, lines)
	}
	if got := cooldownRowsOf(f.pl, uint32(category)); got != 1 {
		t.Fatalf("冷却行应只有一行，得 %d", got)
	}
	if n := len(batchIndexes(lines, "m1(i:1,s:8043")); n != 1 {
		t.Fatalf("应只灌一件，得 %d：%v", n, lines)
	}
}

// 读条期间入不了的那一件：读条真气丹（黄金鲤鱼，值 10 万）连用。夹具经脉行 jm_a 九层各
// 100×层、共 4500，一件就把行灌到层顶——第 2 件受理时过得去（起了读条），读条结束
// on_use 入不了（没生效）：不扣件、不提示（与单件「入不了静默作废」同口径），连续使用
// 停在这一件，第 3 件不再起。
func TestUseItemBatchReadBarScriptVoidMidway(t *testing.T) {
	f := withJingMaiHost(t)
	writeDanLuaRoot(t)
	s, pl := f.s, f.pl
	page, prop, _ := danItem(t, s, danZhenQiReadItem)
	def, ok := s.itemCatalogOf().Definition(danZhenQiReadItem)
	funcPack, hasPack := def.FuncPack()
	if !ok || !hasPack || prop != "AddZhenQi" || funcPack.PrepareTimeMS <= 0 {
		t.Skipf("%s 不是带读条的真气丹（prop=%s）", danZhenQiReadItem, prop)
	}
	jingMaiGM(t, s, pl, "open", "jm_a")
	s.dispatchCustom(pl, cultivateMessage(1, "jm_a"))
	f.take()
	js := &pl.roleState.JingMaiState
	quota := int64(s.jingMaiSystemOf().Cat.ZhenQiOf().QuotaFor(js.PowerLevel))
	if quota <= 0 {
		t.Skipf("夹具配额表没有实力等级 %d 的配额", js.PowerLevel)
	}
	js.ZhenQiGain = 0
	before := *jingmai.Row(&pl.roleState, "jm_a")

	lines := useBatchItem(t, s, pl, f.take, danZhenQiReadItem, page, 3, 3)
	start := fmt.Sprintf("m25(i:%d,s:flow_prepare,s:useitem_flow)", funcPack.PrepareTimeMS)
	if n := len(batchIndexes(lines, start)); n != 2 {
		t.Fatalf("第 1 件入账后应起第 2 条读条，第 2 件没生效后不再起：读条流 %d 条：%v", n, lines)
	}
	if !jmRowMoved(&pl.roleState, before) {
		t.Fatalf("第 1 件应入账：%v", lines)
	}
	if got := bagAmount(&pl.roleState); got != 2 {
		t.Fatalf("第 2 件没生效不该扣，余 2，得 %d：%v", got, lines)
	}
	if n := len(batchIndexes(lines, "m1(i:2,s:8065,s:jm_a")); n != 1 {
		t.Fatalf("应只有第 1 件的「获得真气」提示，得 %d：%v", n, lines)
	}
	if js.ZhenQiGain <= 0 || js.ZhenQiGain > quota {
		t.Fatalf("第 1 件应入账并占额度：已得 %d 配额 %d", js.ZhenQiGain, quota)
	}
}

// 读条的礼盒连用：一件一条读条流，每件读完才开包落账（读条结束段：入包帧 + 扣件帧），
// 然后紧接着起下一件；背包放不下的那一件不起读条、不扣，连续使用停。
func TestUseItemBatchBoxReadBarChains(t *testing.T) {
	boxProduct(t)
	withBoxTable(t, boxTestTable)
	withBoxRoll(t)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	// 背包放 count 只箱（箱在最后一行）。
	seedBoxes := func(fill, count int) {
		seedBag(st, "box_fixed", fill)
		for i := range st.BagItems {
			if st.BagItems[i].ConfigID == "box_fixed" {
				st.BagItems[i].Amount = count
			}
		}
	}
	const acceptFlow = "1e1010" // m25 → 上锁 → stand（功能包无动作）
	const endFlow = "1e1010"    // m26 → 清态 → 解锁
	const openUnit = "191819"   // 一行入包（预清 + 减堆 + 镜像）/ 有余量的扣件
	const deletePair = "1919"   // 删行对

	seedBoxes(0, 3)
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 3))
	assertOpcodes(t, f.take(), acceptFlow)
	if got := amounts(st); got["box_fixed"] != 3 || len(got) != 1 {
		t.Fatalf("第 1 件受理只起读条、不落账: %v", got)
	}
	f.finish(t)
	assertOpcodes(t, f.take(), endFlow+openUnit+openUnit+openUnit+acceptFlow)
	if got := amounts(st); got["gift_a"] != 2 || got["gift_b"] != 1 || got["box_fixed"] != 2 {
		t.Fatalf("第 1 件读完开包落账、扣 1: %v", got)
	}
	if !f.busy() {
		t.Fatal("第 2 条读条应进行中")
	}
	f.finish(t)
	assertOpcodes(t, f.take(), endFlow+openUnit+openUnit+openUnit+acceptFlow)
	if got := amounts(st); got["gift_a"] != 4 || got["gift_b"] != 2 || got["box_fixed"] != 1 {
		t.Fatalf("第 2 件读完开包落账、扣 1: %v", got)
	}
	f.finish(t)
	assertOpcodes(t, f.take(), endFlow+openUnit+openUnit+deletePair)
	if got := amounts(st); len(got) != 2 || got["gift_a"] != 6 || got["gift_b"] != 3 {
		t.Fatalf("第 3 件读完开包落账、扣掉最后一只箱: %v", got)
	}
	if f.busy() {
		t.Fatal("用完应清读条态")
	}

	// 背包只剩 3 空位：第 1 件占 2 格、第 2 件占 1 格，第 3 件放不下——停，箱余 1。
	seedBoxes(86, 3)
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 3))
	assertOpcodes(t, f.take(), acceptFlow)
	f.finish(t)
	assertOpcodes(t, f.take(), endFlow+openUnit+openUnit+openUnit+acceptFlow)
	f.finish(t)
	assertOpcodes(t, f.take(), endFlow+openUnit+openUnit+openUnit)
	if got := amounts(st); got["gift_a"] != 4 || got["gift_b"] != 2 || got["box_fixed"] != 1 {
		t.Fatalf("放不下的那一件不该开、不该扣: %v", got)
	}
	if f.busy() {
		t.Fatal("停了就不该再有读条")
	}

	// 读条期间行没了（丢掉）：这一条读完什么都不落（读完才落定，行已不在背包＝作废），
	// 不再起下一条。
	seedBoxes(0, 3)
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 3))
	assertOpcodes(t, f.take(), acceptFlow)
	for i := range st.BagItems {
		if st.BagItems[i].ConfigID == "box_fixed" {
			st.BagItems = append(st.BagItems[:i], st.BagItems[i+1:]...)
			break
		}
	}
	f.finish(t)
	assertOpcodes(t, f.take(), endFlow)
	if got := amounts(st); len(got) != 0 {
		t.Fatalf("行没了这一条不该开包: %v", got)
	}
	if f.busy() {
		t.Fatal("行没了就不该再起读条")
	}
}

const batchUseItems = `<Object>
	<Property ID="batch_wine" script="Wine" ItemType="77" ViewID="3" Name="连饮酒" FuncPack="1182" Bufferid="buf_test_wine" MaxAmount="30"/>
	<Property ID="batch_wine_cd" script="Wine" ItemType="77" ViewID="3" Name="带冷却的酒" FuncPack="1182" Bufferid="buf_test_wine" CoolDownCategory="777" CoolDownTime="60000" MaxAmount="30"/>
	<Property ID="batch_card" script="PointItem" ItemType="16" ViewID="1" Name="名俊卡（30天）" FuncPack="118" CardType="0" MaxAmount="99"/>
</Object>`

// 读条的 buff 物品连用（酒，读条 10 秒）：每条读条结束挂 buff → 扣 1，再起下一条；带冷却
// 的酒第 2 件被冷却闸拦下（连续使用不绕冷却）——冷却行只有一行、不扣、不再起读条。
func TestUseItemBatchBuffReadBarAndCooldown(t *testing.T) {
	s, pl, _ := useFaceFixture(t)
	useFaceLogicTree(t)
	writeUseFaceItemTree(t, batchUseItems)
	st := &pl.roleState
	take := captureSents(t)

	st.BagItems = []rolestate.BagItem{{Slot: 2, ConfigID: "batch_wine", ItemType: 77, ViewID: 3, Amount: 3, MaxAmount: 30, Seq: 2}}
	s.dispatchCustom(pl, useMsg(int32(entergen.BagViewOf(3)), 2, 3))
	if got := useFaceText(t, take()); !strings.HasPrefix(got, "m25(i:10000,s:flow_prepare,s:useitem_flow) | ") {
		t.Fatalf("受理帧序:\n got: %s", got)
	}
	if live := s.buffsOf(playerHandle(pl)); len(live) != 0 || len(st.BagItems) != 1 || st.BagItems[0].Amount != 3 {
		t.Fatalf("受理时不挂 buff 不扣件: %+v %+v", live, st.BagItems)
	}
	text := useFaceText(t, finishAllUses(t, s, pl, take))
	// 第 1 条读条流在受理那一批里；这里是第 2、3 件的。
	if n := strings.Count(text, "m25(i:10000,"); n != 2 {
		t.Fatalf("后两件各起一条读条流，得 %d:\n %s", n, text)
	}
	if n := strings.Count(text, "m26()"); n != 3 {
		t.Fatalf("三条读条各结束一次，得 %d:\n %s", n, text)
	}
	if n := strings.Count(text, "m169(i:0,s:"+useFaceBuffWine); n != 3 {
		t.Fatalf("每条读条结束挂一次酒，得 %d:\n %s", n, text)
	}
	if len(st.BagItems) != 0 || useFaceBusy(pl) {
		t.Fatalf("三件用完应删行、清读条: %+v", st.BagItems)
	}

	// 带冷却：第 1 件照常，读条结束起冷却；第 2 件被冷却闸拦下（静默），不绕。
	st.BagItems = []rolestate.BagItem{{Slot: 2, ConfigID: "batch_wine_cd", ItemType: 77, ViewID: 3, Amount: 3, MaxAmount: 30, Seq: 3}}
	s.dispatchCustom(pl, useMsg(int32(entergen.BagViewOf(3)), 2, 3))
	take()
	text = useFaceText(t, finishAllUses(t, s, pl, take))
	if strings.Contains(text, "m25(") {
		t.Fatalf("冷却中的第 2 件不该起读条:\n %s", text)
	}
	if got := cooldownRowsOf(pl, 777); got != 1 {
		t.Fatalf("冷却行应只有一行，得 %d", got)
	}
	if len(st.BagItems) != 1 || st.BagItems[0].Amount != 2 || useFaceBusy(pl) {
		t.Fatalf("带冷却的酒只该用 1 件余 2: %+v busy=%v", st.BagItems, useFaceBusy(pl))
	}
}

// 带读条的（名俊卡，读条 1.5 秒）：连用三件＝三条读条流，受理只起读条，每条读完才
// 续期、扣件落账，紧接着起下一条。
func TestUseItemBatchReadBarChains(t *testing.T) {
	s, pl, _ := useFaceFixture(t)
	useFaceLogicTree(t)
	writeUseFaceItemTree(t, batchUseItems)
	st := &pl.roleState
	take := captureSents(t)

	st.BagItems = []rolestate.BagItem{{Slot: 5, ConfigID: "batch_card", ItemType: 16, ViewID: 1, Amount: 3, MaxAmount: 99, Seq: 5}}
	s.dispatchCustom(pl, useMsg(2, 5, 3))
	if got := useFaceText(t, take()); !strings.HasPrefix(got, "m25(i:1500,s:flow_prepare,s:useitem_flow) | ") {
		t.Fatalf("受理帧序:\n got: %s", got)
	}
	if len(st.BagItems) != 1 || st.BagItems[0].Amount != 3 || st.Vip.Total[1] != 0 {
		t.Fatalf("第 1 件受理只起读条、不落账（读完才落定）: %+v vip=%+v", st.BagItems, st.Vip)
	}
	text := useFaceText(t, finishAllUses(t, s, pl, take))
	if n := strings.Count(text, "m25(i:1500,"); n != 2 {
		t.Fatalf("后两件各起一条读条流，得 %d:\n %s", n, text)
	}
	if n := strings.Count(text, "m26()"); n != 3 {
		t.Fatalf("三条读条各结束一次，得 %d:\n %s", n, text)
	}
	if st.Vip.Total[1] != 3*30*86400 || len(st.BagItems) != 0 || useFaceBusy(pl) {
		t.Fatalf("三件用完应续 90 天、删行、清读条: vip=%+v bag=%+v", st.Vip, st.BagItems)
	}
}

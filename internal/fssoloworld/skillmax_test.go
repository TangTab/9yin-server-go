package fssoloworld

// skillmax_test.go 可修炼满层（配置）与轻功页书（skillmax.go / itemuse.go 实例分支）：
// 轻功页书按页定上限（官方门槛 QingGongContainer、缺节按页序）、上限记档并进 View46 行 /
// 修炼面；招式满层＝wuxuelevelinfo 行数＋1（学书夹上限、声明不了上限的回落、登录自愈）；
// 真实数据根核对（NINEYIN_BOOK_ROOT＝部署 Res；NINEYIN_V40_ROWS＝官服 View40 行转储）。

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/itemdata"
	"github.com/lizhanyin/9yin-server-go/internal/neigongdata"
	"github.com/lizhanyin/9yin-server-go/internal/qinggong"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

// bookOrderQingGong 夹具里的可修炼轻功实例（目录静态满层 5）。
const bookOrderQingGong = "QG_JH_04_001"

// customHasText 自定义帧的值表里有没有这个字符串值。
func customHasText(values []entergen.CustomInboundValue, text string) bool {
	for _, value := range values {
		if value.Text == text {
			return true
		}
	}
	return false
}

// qgProgressMaxOf 实例修炼面的上限（QingGongProgressOf——主修炼位 / 内修升降层同源）。
func qgProgressMaxOf(t *testing.T, st *rolestate.RoleState, id string) int32 {
	t.Helper()
	p, ok := entergen.QingGongProgressOf(st, id)
	if !ok {
		t.Fatalf("轻功 %s 没有修炼面（目录没登记？）", id)
	}
	return p.MaxLevel
}

// qgRowMaxOf View46 单行（登录行族同形）实际带的 MaxLevel：逐个上限值重建行帧，与实测行
// 逐字节相同的就是它。存档上限 ≥ 静态满层的都等于静态满层（夹过），从 1 起找先命中小的。
func qgRowMaxOf(t *testing.T, state rolestate.RoleState, id string) int32 {
	t.Helper()
	row, err := entergen.QingGongRowFrame(1, state, id)
	if err != nil {
		t.Fatal(err)
	}
	for max := int32(1); max <= 8; max++ {
		ref := state
		ref.QingGongMaxLevel = map[string]int32{id: max}
		refRow, err := entergen.QingGongRowFrame(1, ref, id)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Equal(row, refRow) {
			return max
		}
	}
	t.Fatalf("轻功 %s 的 View46 行对不上任何上限值: % x", id, row)
	return 0
}

// 轻功页书（通天步法一类：轻功书类型、script 写 SkillBook、SkillMaxLevel＝第几页）：未学只认
// 第 1 页（官方门槛 Type 4 须已学会类别），学会时上限＝1；已学按页抬上限（官方门槛
// QingGongContainer [N-1,N-1]，条件号缺节按页序兜底）；上限记进存档，View46 行 / 修炼面带
// 的都是它。一遍学会的轻功书（没写 SkillMaxLevel）不是页。
func TestBookOrderQingGongPages(t *testing.T) {
	f := bookOrderFixture(t)
	st := &f.pl.roleState
	const id = bookOrderQingGong

	for book, want := range map[string]bool{"bo_qg_p1": true, "bo_qg_p2": true, "bo_qg_p5": true, "bo_qg_tbl": false} {
		def, ok := f.s.itemCatalogOf().Definition(book)
		if !ok {
			t.Fatalf("%s 不在夹具产物里", book)
		}
		if got := isSkillPageItem(def); got != want {
			t.Errorf("%s 页族判定 = %t want %t", book, got, want)
		}
	}

	// 没学类别 qinggong_4：第 1 页的官方门槛（Type 4）不过 → m1[1, 文案键]，不扣件。
	st.QingGongCategories = nil
	bagBooks(st, "bo_qg_p1")
	f.s.dispatchCustom(f.pl, useMsg(2, 5, 1))
	frames := f.take()
	if i := qgFindCustom(frames, 1); i < 0 {
		t.Fatalf("第 1 页门槛不过应回 m1[1, 文案键]: %s", qgFrameOps(frames))
	} else if values := qgCustomValues(t, frames[i]); !customHasText(values, "desc_qg_cat") {
		t.Fatalf("门槛不过的文案键不对: %+v", values)
	}
	if len(st.BagItems) != 1 || qgLearned(st, id) {
		t.Fatalf("门槛不过不应扣件 / 不应学会: bag=%d learned=%t", len(st.BagItems), qgLearned(st, id))
	}
	st.QingGongCategories = []string{"qinggong_4"}

	bagBooks(st, "bo_qg_p2", "bo_qg_p3", "bo_qg_p1", "bo_qg_p5")
	if useBook(t, f, 5) || qgLearned(st, id) {
		t.Fatalf("未学时用第 2 页应拒（官方门槛 QingGongContainer [1,1]）")
	}
	if useBook(t, f, 6) || qgLearned(st, id) {
		t.Fatalf("未学时用第 3 页应拒（门槛缺节，页序兜底）")
	}
	if !useBook(t, f, 7) || !qgLearned(st, id) {
		t.Fatalf("第 1 页应学会: skills=%+v", st.QingGongSkills)
	}
	if got := qgRowMaxOf(t, *st, id); got != 1 {
		t.Fatalf("第 1 页学会后 View46 行 MaxLevel 应为 1（不是目录静态满层 5）: %d", got)
	}
	if qgProgressMaxOf(t, st, id) != 1 || st.QingGongMaxLevel[id] != 1 {
		t.Fatalf("修炼面 / 存档上限应为 1: progress=%d saved=%d", qgProgressMaxOf(t, st, id), st.QingGongMaxLevel[id])
	}

	bagBooks(st, "bo_qg_p1", "bo_qg_p3", "bo_qg_p5")
	if useBook(t, f, 5) || st.QingGongMaxLevel[id] != 1 {
		t.Fatalf("已学且上限已是 1，再用第 1 页应无生效目标")
	}
	if useBook(t, f, 6) || st.QingGongMaxLevel[id] != 1 {
		t.Fatalf("上限 1 时用第 3 页应拒（跳页）")
	}
	if useBook(t, f, 7) || st.QingGongMaxLevel[id] != 1 {
		t.Fatalf("上限 1 时用第 5 页应拒（跳页）")
	}

	// 第 2 页：官方门槛 [1,1] 过 → 上限抬到 2；只推 MaxLevel 行级增量，无行新增 / 学会通知。
	bagBooks(st, "bo_qg_p2")
	f.s.dispatchCustom(f.pl, useMsg(2, 5, 1))
	frames = f.take()
	raised, err := entergen.QingGongMaxLevelFrame(1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if !containsFrame(frames, raised) {
		t.Fatalf("第 2 页应推 [View46,1] MaxLevel=2: %s", qgFrameOps(frames))
	}
	for _, frame := range frames {
		if frame[0] == 0x18 || frame[0] == 0x1e {
			t.Fatalf("抬上限不应有行新增 / 自定义通知: %s", qgFrameOps(frames))
		}
	}
	if len(st.BagItems) != 0 || st.QingGongMaxLevel[id] != 2 || qgRowMaxOf(t, *st, id) != 2 || qgProgressMaxOf(t, st, id) != 2 {
		t.Fatalf("抬上限落账异常: bag=%d saved=%d row=%d progress=%d", len(st.BagItems),
			st.QingGongMaxLevel[id], qgRowMaxOf(t, *st, id), qgProgressMaxOf(t, st, id))
	}

	bagBooks(st, "bo_qg_p2", "bo_qg_p5")
	if useBook(t, f, 5) || useBook(t, f, 6) || st.QingGongMaxLevel[id] != 2 {
		t.Fatalf("上限 2 时第 2 页（门槛 [1,1]）/ 第 5 页（跳页）都应拒")
	}

	// 老档（没记上限）＝目录静态满层：View46 行 / 修炼面都是 5，第 2 页不生效。
	st.QingGongMaxLevel = nil
	if qgRowMaxOf(t, *st, id) != 5 || qgProgressMaxOf(t, st, id) != 5 {
		t.Fatalf("没记上限应按目录静态满层: row=%d progress=%d", qgRowMaxOf(t, *st, id), qgProgressMaxOf(t, st, id))
	}
	bagBooks(st, "bo_qg_p2")
	if useBook(t, f, 5) || len(st.QingGongSkills) != 1 {
		t.Fatalf("上限已是静态满层，第 2 页应无生效目标")
	}

	// 升层行帧不带 MaxLevel：before 是只带层 / 进度的快照（没有存档上限），比出来的上限
	// 差异不是升层带来的。
	st.QingGongMaxLevel = map[string]int32{id: 3}
	before := rolestate.RoleState{QingGongLevel: map[string]int32{id: 1}, QingGongFill: map[string]int32{id: 100}}
	after := rolestate.RoleState{QingGongLevel: map[string]int32{id: 2}, QingGongFill: map[string]int32{id: 0},
		QingGongMaxLevel: map[string]int32{id: 3}}
	frame, err := entergen.QingGongRowLevelUpFrame(before, after, 1, id)
	if err != nil || frame == nil {
		t.Fatalf("升层行帧: %v % x", err, frame)
	}
	for _, props := range qgPropFrames(t, [][]byte{frame}) {
		if _, has := props["MaxLevel"]; has {
			t.Fatalf("升层行帧不应带 MaxLevel: %v", props)
		}
	}

	// 存档上限超过目录静态满层的夹到静态满层。
	st.QingGongMaxLevel = map[string]int32{id: 9}
	if got := qgRowMaxOf(t, *st, id); got != 5 {
		t.Fatalf("存档上限 9 应夹到静态满层 5: %d", got)
	}

	// 存档往返。
	st.QingGongMaxLevel = map[string]int32{id: 3}
	blob, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	var back rolestate.RoleState
	if err := json.Unmarshal(blob, &back); err != nil {
		t.Fatal(err)
	}
	if back.QingGongMaxLevel[id] != 3 {
		t.Fatalf("存档上限应随档往返: %d", back.QingGongMaxLevel[id])
	}

	// 一遍学会的轻功书（表定 1=1、没写 SkillMaxLevel）不是页：未学直接学会、上限 1。
	st.QingGongSkills, st.QingGongLevel, st.QingGongMaxLevel = nil, nil, nil
	bagBooks(st, "bo_qg_tbl")
	if !useBook(t, f, 5) || !qgLearned(st, id) || qgRowMaxOf(t, *st, id) != 1 {
		t.Fatalf("表定 1=1 的轻功书应学会且上限 1: learned=%t row=%d", qgLearned(st, id), qgRowMaxOf(t, *st, id))
	}
}

// 可修炼满层：wuxuelevelinfo 行数＋1；没有曲线节的取回落值。书的上限夹到它——标称 12 的书
// 学会后上限 8，不是 12、也不是目录逐级行数。
func TestSkillTrainMax(t *testing.T) {
	f := bookOrderFixture(t)
	st := &f.pl.roleState
	skill, err := f.s.skillCatalog().Definition(bookOrderSkill, 1)
	if err != nil {
		t.Fatal(err)
	}
	if skill.Levels <= 8 {
		t.Fatalf("夹具招式逐级行数 %d 不足以区分可修炼满层（曲线 7 行＋1＝8）", skill.Levels)
	}
	if got := f.s.skillTrainMaxOf(bookOrderSkill, skill.Levels); got != 8 {
		t.Errorf("skillTrainMaxOf(曲线 7 行) = %d want 8", got)
	}
	if got := f.s.skillTrainMaxOf("CS_no_curve", 20); got != 20 {
		t.Errorf("没有曲线节应取回落值: %d want 20", got)
	}
	if got := f.s.skillTrainMaxOf("CS_no_curve", 0); got != 1 {
		t.Errorf("没有曲线节、目录行数 0 应至少 1: %d", got)
	}
	var absent *neigongdata.Catalog
	if absent.LevelRows(bookOrderSkill) != 0 {
		t.Errorf("nil 目录 LevelRows 应为 0")
	}

	bagBooks(st, "bo_wx_big")
	if !useBook(t, f, 5) || len(st.Skills) != rowsWithForms(f.s, bookOrderSkill) {
		t.Fatalf("标称 12 的书应学会: %+v", st.Skills)
	}
	if got := st.Skills[0].MaxLevel; got != 8 {
		t.Fatalf("书的上限应夹到可修炼满层 8（书 12、目录逐级行数 %d）: %d", skill.Levels, got)
	}

	// 触发器授予同口径：新行的上限＝可修炼满层，不是目录逐级行数。
	st.Skills = nil
	if !f.s.triggerSkillLearn(f.pl, bookOrderSkill, true) || len(st.Skills) != rowsWithForms(f.s, bookOrderSkill) || st.Skills[0].MaxLevel != 8 {
		t.Fatalf("触发器授予的技能行上限应为可修炼满层 8: %+v", st.Skills)
	}
	f.take()
}

// 登录自愈：老档按目录逐级行数记的 20 夹到可修炼满层、没记的补上；书抬上来的上限不动；
// 层已经超过满层的上限跟着层走；不在目录的行不动。
func TestSkillMaxLoginPrepare(t *testing.T) {
	f := bookOrderFixture(t)
	st := &f.pl.roleState
	for _, c := range []struct{ level, max, want int }{
		{1, 20, 8}, {1, 0, 8}, {1, 3, 3}, {9, 20, 9},
	} {
		st.Skills = []rolestate.StarterSkill{
			{ConfigID: bookOrderSkill, Level: c.level, MaxLevel: c.max},
			{ConfigID: "CS_not_in_catalog", Level: 1, MaxLevel: 20},
		}
		f.s.skillMaxLoginPrepare(f.pl)
		if got := st.Skills[0].MaxLevel; got != c.want {
			t.Errorf("层 %d 上限 %d → %d want %d", c.level, c.max, got, c.want)
		}
		if st.Skills[1].MaxLevel != 20 {
			t.Errorf("不在目录的行不应改动: %d", st.Skills[1].MaxLevel)
		}
	}
}

// v40DumpRow 官服 View40 行转储（tmp/m5check/v40/dahao.json）的一行：cols 是 [列名, 值] 对。
type v40DumpRow struct {
	Cols [][]json.RawMessage `json:"cols"`
}

// v40DumpMax 官服行里的 (ConfigID, MaxLevel)；没有 MaxLevel 列的行不收。
func v40DumpMax(t *testing.T, path string) map[string]int {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var rows []v40DumpRow
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	out := map[string]int{}
	for _, row := range rows {
		configID, maxLevel, hasMax := "", 0, false
		for _, col := range row.Cols {
			if len(col) != 2 {
				continue
			}
			var name string
			if json.Unmarshal(col[0], &name) != nil {
				continue
			}
			switch name {
			case "ConfigID":
				_ = json.Unmarshal(col[1], &configID)
			case "MaxLevel":
				if json.Unmarshal(col[1], &maxLevel) == nil {
					hasMax = true
				}
			}
		}
		if configID != "" && hasMax {
			out[configID] = maxLevel
		}
	}
	return out
}

// bookTargetNotSkill 书的目标不是招式（内功 / 轻功的满层不走 wuxuelevelinfo 行数＋1 的招式口径：
// 内功取目录 varprop 行数，轻功取目录静态满层）。
func bookTargetNotSkill(def *itemdata.Definition) bool {
	for _, target := range def.LearnTargets() {
		if strings.HasPrefix(target, "ng_") || strings.HasPrefix(target, "mind_") ||
			strings.HasPrefix(target, "QG_") || strings.HasPrefix(target, "qinggong_") {
			return true
		}
	}
	return len(def.LearnTargets()) == 0
}

// 真实数据根核对：官服帧锚点（大号 View40 行 MaxLevel 最高 13＝曲线 12＋1、没有一行超过
// 可修炼满层）、轻功页书的官方门槛 QingGongContainer [N-1,N-1] 与目录静态满层、招式书
// 上限超出可修炼满层的规模。
func TestSkillTrainMaxRealRoot(t *testing.T) {
	root := os.Getenv("NINEYIN_BOOK_ROOT")
	if root == "" {
		t.Skip("NINEYIN_BOOK_ROOT 未设（部署 Res 根）")
	}
	curve, err := neigongdata.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	skills, err := skilldata.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	set, err := qinggong.LoadAll(root)
	if err != nil {
		t.Fatal(err)
	}
	items, err := itemdata.LoadXML(filepath.Join(root, "ini", "Item"))
	if err != nil {
		t.Fatal(err)
	}
	order := buildBookOrder(items)
	t.Setenv("NINEYIN_DATA_ROOT", root)
	resetBookGates()
	t.Cleanup(resetBookGates)
	server := &Server{}

	// trainMax 招式的可修炼满层与曲线行数（没有曲线节的取目录逐级行数、行数记 0；都不行 0）。
	trainMax := func(configID string) (limit, rows int) {
		if rows := curve.LevelRows(configID); rows > 0 {
			return rows + 1, rows
		}
		if def, err := skills.Definition(configID, 1); err == nil && def.Levels > 0 {
			return def.Levels, 0
		}
		return 0, 0
	}
	// 官服大号满层样本：CS_jz_lyfh03 MaxLevel=13（曲线 12 行）、CS_jz_wyjf05 MaxLevel=7（曲线 6 行）；
	// 引导武学 CS_jh_cqgf04 曲线 15 行。
	for id, want := range map[string]int{"CS_jz_lyfh03": 13, "CS_jz_wyjf05": 7, "CS_jh_cqgf04": 16} {
		if got, rows := trainMax(id); got != want {
			t.Errorf("%s 可修炼满层 = %d（曲线 %d 行） want %d", id, got, rows, want)
		}
	}
	// 官服大号 503 行逐行：MaxLevel 不超过可修炼满层（设了 NINEYIN_V40_ROWS 才核）。
	if dir := os.Getenv("NINEYIN_V40_ROWS"); dir != "" {
		path := filepath.Join(dir, "dahao.json")
		if _, err := os.Stat(path); err == nil {
			over, checked, top := 0, 0, 0
			for configID, maxLevel := range v40DumpMax(t, path) {
				limit, _ := trainMax(configID)
				if limit == 0 {
					continue
				}
				checked++
				top = max(top, maxLevel)
				if maxLevel > limit {
					over++
					t.Logf("官服行 %s MaxLevel=%d 超过可修炼满层 %d", configID, maxLevel, limit)
				}
			}
			t.Logf("官服大号 View40 行 %d 行有可修炼满层可核：MaxLevel 最高 %d，超限 %d 行", checked, top, over)
			if checked < 300 || over != 0 || top != 13 {
				t.Errorf("官服行与可修炼满层口径不符: checked=%d top=%d over=%d", checked, top, over)
			}
		}
	}

	// 轻功页书：5 个可修炼实例（静态满层 5、曲线 4 行）各 5 页，页族判定、官方门槛（第 1 页
	// Type 4、第 2~5 页 QingGongContainer min=N-1——前四个带 max=N-1，秘策四页不设上界）、
	// 未学实例的门槛判定值 0。
	pages := 0
	items.EachByType(bookProductType, func(def *itemdata.Definition) {
		if def.ItemType() != bookQingGongItemType || def.Int("SkillMaxLevel") <= 0 {
			return
		}
		for _, target := range def.LearnTargets() {
			skill, ok := set.Skill(target)
			if !ok {
				t.Errorf("%s 的目标 %s 不在轻功目录", def.ID(), target)
				continue
			}
			if skill.MaxLevel != 5 || curve.LevelRows(target) != 4 {
				t.Errorf("%s 静态满层 %d / 曲线 %d 行，应为 5 / 4", target, skill.MaxLevel, curve.LevelRows(target))
			}
			pages++
			if !isSkillPageItem(def) {
				t.Errorf("%s 应是页族", def.ID())
			}
			gate, hasGate := bookGateOf(bookCondOf(def))
			n := def.Int("SkillMaxLevel")
			switch {
			case n == 1 && hasGate && gate.kind == gateLearnedQingGong:
			case n > 1 && hasGate && gate.kind == gateCap && gate.min == n-1 && gate.target == target && (!gate.hasMax || gate.max == n-1):
			default:
				t.Errorf("%s（第 %d 页）的官方门槛不符: %+v has=%t", def.ID(), n, gate, hasGate)
			}
		}
	})
	for _, id := range []string{"QG_JH_03_001", "QG_JH_04_001", "QG_JH_05_001", "QG_JH_06_001", "QG_JH_gjskill_001"} {
		if got := server.containerCapOf(&rolestate.RoleState{}, id); got != 0 {
			t.Errorf("未学实例 %s 的门槛判定值应为 0: %d", id, got)
		}
	}
	t.Logf("真实根: 轻功页书 %d 行", pages)
	if pages != 25 {
		t.Errorf("轻功页书应 25 行: %d", pages)
	}

	// 招式书：声明上限超出目标可修炼满层的规模（学书时会被夹下来）。
	var over, within, noCurve int
	overTargets := map[string]bool{}
	items.EachByType(bookProductType, func(def *itemdata.Definition) {
		if bookTargetNotSkill(def) {
			return
		}
		cap, rolled := order.declaredCap(def)
		if rolled || cap <= 0 {
			return
		}
		for _, target := range def.LearnTargets() {
			limit, rows := trainMax(target)
			switch {
			case limit == 0:
			case rows == 0:
				noCurve++
			case cap > limit:
				over++
				overTargets[target] = true
			default:
				within++
			}
		}
	})
	t.Logf("真实根: 招式书上限 ≤ 可修炼满层 %d 行、超出 %d 行（%d 个目标）、目标没有曲线节 %d 行",
		within, over, len(overTargets), noCurve)
	if within < 4000 || len(overTargets) > 40 {
		t.Errorf("招式书上限与可修炼满层的关系异常: within=%d over=%d targets=%d", within, over, len(overTargets))
	}
}

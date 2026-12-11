package fssoloworld

// gmskill_test.go gm skill（gmskill.go / gmskilllearn.go）：list 读数、cap 直设（页 / 篇书
// 抬的同一个值）、非法入参与「上限不能低于层」拒收、帧形（[View40,行] MaxLevel 行级
// 增量，与页书抬上限同帧形）；learn 整套学套路（满层 / 指定层数 / 夹到各招可修炼满层 /
// 已学改层 / 已是不动 / 形态行跟主招——空中形态与伴生隐藏招，新学的紧跟主招、已学的补上，
// 逐级行数不够的停在最高层 / 主修炼位停修 / View40 行满 / 随机 / 非法入参）。
// 测试层没有客户端字表：回执里只有 configID、套路名回落键（带名字的写法由 TestGmNamedLabel 钉）。

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

func gmSkillFixture(t *testing.T) (*Server, *Player, *[][]byte, func(fields ...string) string) {
	t.Helper()
	s, pl, frames, gm := newGmDebugFixture(t)
	pl.roleState.Skills = []rolestate.StarterSkill{
		{ConfigID: "CS_jh_cqgf01", Level: 1, MaxLevel: 3},
		{ConfigID: "CS_jh_cqgf04", Level: 5}, // 老行没记上限（按曲线满层）
	}
	return s, pl, frames, gm
}

// learnCluster 一招的学会簇骨架（learnOutline 的五项）：View40 追加行 → m141 → m1 9491 →
// 九阴志来历行 → m98 860。
func learnCluster(row, note int32, id string) []learnOutlineItem {
	return []learnOutlineItem{{"row40", row, id}, {"m", 141, id}, {"m", 1, "9491"}, {"note", note, id}, {"m", 98, ""}}
}

// gmSkillRows 档里各招式的（configID, 层, 上限, 进度）——比对用。
func gmSkillRows(st *rolestate.RoleState) [][4]any {
	out := make([][4]any, 0, len(st.Skills))
	for _, row := range st.Skills {
		out = append(out, [4]any{row.ConfigID, row.Level, row.MaxLevel, row.Fill})
	}
	return out
}

func TestGmSkillList(t *testing.T) {
	_, _, _, gm := gmSkillFixture(t)
	out := gm("skill", "acct", "list")
	if !strings.Contains(out, ">gm skill acct: 已学 2 招式") {
		t.Fatalf("计数头: %q", out)
	}
	if !strings.Contains(out, "> [1] CS_jh_cqgf01 L1/M3\r") {
		t.Fatalf("带上限行: %q", out)
	}
	// 老行 MaxLevel=0：读数回落曲线满层（testdata 曲线 16 层），不显示 M0。
	if !strings.Contains(out, "> [2] CS_jh_cqgf04 L5/M16\r") {
		t.Fatalf("老行按曲线满层: %q", out)
	}
}

func TestGmSkillCap(t *testing.T) {
	s, pl, frames, gm := gmSkillFixture(t)

	// 直设任意值（可超曲线满层，不夹）：存档行 MaxLevel ＋ [View40,行] MaxLevel
	// 行级增量（页书抬上限同帧形）。
	out := gm("skill", "acct", "cap", "CS_jh_cqgf01", "36")
	if !strings.Contains(out, ">gm skill acct: cap CS_jh_cqgf01 → 36（[View40,行1] MaxLevel，已存档）\r") {
		t.Fatalf("回执: %q", out)
	}
	if got := pl.roleState.Skills[0].MaxLevel; got != 36 {
		t.Fatalf("MaxLevel=%d, want 36", got)
	}
	want, err := skillMaxLevelFrame(1, 36)
	if err != nil {
		t.Fatal(err)
	}
	if !containsFrame(*frames, want) {
		t.Fatalf("应发行级增量 MaxLevel=36: % x", *frames)
	}
	// list 读数跟着新上限走。
	if out := gm("skill", "acct", "list"); !strings.Contains(out, "[1] CS_jh_cqgf01 L1/M36") {
		t.Fatalf("读数应带新上限: %q", out)
	}
	_ = s

	// 第二行（老行没记上限）也能设：行号 2。
	*frames = nil
	if out := gm("skill", "acct", "cap", "CS_jh_cqgf04", "8"); !strings.Contains(out, "cap CS_jh_cqgf04 → 8") {
		t.Fatalf("老行回执: %q", out)
	}
	if got := pl.roleState.Skills[1].MaxLevel; got != 8 {
		t.Fatalf("老行 MaxLevel=%d, want 8", got)
	}
	want2, _ := skillMaxLevelFrame(2, 8)
	if !containsFrame(*frames, want2) {
		t.Fatalf("老行应发行级增量 MaxLevel=8（行 2）: % x", *frames)
	}
}

func TestGmSkillCapRejects(t *testing.T) {
	_, pl, frames, gm := gmSkillFixture(t)
	before := pl.roleState.Skills[0].MaxLevel

	// 未学招式 / 非数字 / 越界（0、1000）一律拒收：状态不动、不发帧。
	*frames = nil
	for _, args := range [][]string{
		{"cap", "ng_wd_001", "5"},   // 不在已学招式行（内功书不是 View40 行）
		{"cap", "CS_jh_cqgf01", "0"},
		{"cap", "CS_jh_cqgf01", "1000"},
		{"cap", "CS_jh_cqgf01", "abc"},
	} {
		if out := gm(append([]string{"skill", "acct"}, args...)...); !strings.Contains(out, ">gm skill: cap 须是已学招式 configID，上限 1–999") {
			t.Fatalf("bad %v 应答: %q", args, out)
		}
	}
	if pl.roleState.Skills[0].MaxLevel != before || len(*frames) != 0 {
		t.Fatalf("拒收不该动状态、不该发帧: MaxLevel=%d frames=%d", pl.roleState.Skills[0].MaxLevel, len(*frames))
	}

	// 上限低于当前层：拒收（第 2 行 L5）。
	if out := gm("skill", "acct", "cap", "CS_jh_cqgf04", "3"); !strings.Contains(out, ">gm skill: CS_jh_cqgf04 已是 5 层，上限不能低于层") {
		t.Fatalf("低于层应答: %q", out)
	}
	if pl.roleState.Skills[1].MaxLevel != 0 {
		t.Fatalf("低于层不该动状态: %+v", pl.roleState.Skills[1])
	}

	// 参数缺失 / 未知子命令。
	if out := gm("skill", "acct", "cap"); !strings.HasPrefix(out, ">usage: gm skill <who> cap <configID> <n 1-999>\r") {
		t.Fatalf("缺参应答: %q", out)
	}
	if out := gm("skill", "acct", "forget", "x"); !strings.Contains(out, ">gm skill: unknown sub \"forget\"") {
		t.Fatalf("未知子命令: %q", out)
	}
}

// TestGmSkillLearnFull learn 不带层数＝各招满层：没学的追加行＋学会簇（学书 / 引导授予同形，
// 按套路的招序），已学的改层（进度归零、修炼上限低于新层的抬上来、老行没记上限的不写）、
// 行级增量；回执抬头＋每招一行；存档一次。
func TestGmSkillLearnFull(t *testing.T) {
	_, pl, frames, gm := gmSkillFixture(t)
	saves := captureRoleSaves(t)
	st := &pl.roleState
	before01, before04 := st.Skills[0], st.Skills[1]
	notes := int32(len(st.WuxueNotes))

	out := gm("skill", "acct", "learn", "cs_jh_cqgf")
	if !strings.HasPrefix(out, ">gm skill acct: learn cs_jh_cqgf 8 招 → 满层：新学 6、改层 2、已是 0、伴生形态 2（") {
		t.Fatalf("回执抬头: %q", out)
	}
	for _, line := range []string{
		">  改层 CS_jh_cqgf01 L1→16/M16\r",
		">  新学 CS_jh_cqgf01a L8/M8\r", // 01a 是变体行：目录逐级行数 8、没有曲线
		">  新学 CS_jh_cqgf02 L16/M16\r",
		">  新学 CS_jh_cqgf03 L16/M16\r",
		">  改层 CS_jh_cqgf04 L5→16/M16\r",
		">  新学形态 CS_jh_cqgf04_sky L16/M16\r", // 已学的招：没学的形态行补上，紧跟在它的回执行后面
		">  新学 CS_jh_cqgf05 L16/M16\r",
		">  新学形态 CS_jh_cqgf05_sky L16/M16\r",
		">  新学 CS_jh_cqgf06 L16/M16\r",
		">  新学 CS_jh_cqgf07 L16/M16\r",
	} {
		if !strings.Contains(out, line) {
			t.Fatalf("回执缺行 %q: %q", line, out)
		}
	}
	// 档：套路的八招都在，层＝各自满层；01 的上限 3 抬到 16，04 老行没记上限、不写（它的空中
	// 形态行落成显式的 16）；形态行紧跟各自的主招。
	want := [][4]any{
		{"CS_jh_cqgf01", 16, 16, 0}, {"CS_jh_cqgf04", 16, 0, 0}, {"CS_jh_cqgf01a", 8, 8, 0}, {"CS_jh_cqgf02", 16, 16, 0},
		{"CS_jh_cqgf03", 16, 16, 0}, {"CS_jh_cqgf04_sky", 16, 16, 0}, {"CS_jh_cqgf05", 16, 16, 0}, {"CS_jh_cqgf05_sky", 16, 16, 0},
		{"CS_jh_cqgf06", 16, 16, 0}, {"CS_jh_cqgf07", 16, 16, 0},
	}
	if got := gmSkillRows(st); !slices.Equal(got, want) {
		t.Fatalf("档 = %v\n     want %v", got, want)
	}
	// 已学的两行：01 先 MaxLevel 行级增量再行级增量；04 只行级增量（整行不重发）。
	maxFrame, err := skillMaxLevelFrame(1, 16)
	if err != nil {
		t.Fatal(err)
	}
	if !containsFrame(*frames, maxFrame) {
		t.Fatalf("01 的上限 3 低于新层：应发 MaxLevel=16 行级增量: % x", *frames)
	}
	for i, before := range []rolestate.StarterSkill{before01, before04} {
		frame, err := entergen.SkillRowLevelUpFrame(pl.roleState, i+1, before, st.Skills[i])
		if err != nil || frame == nil || !containsFrame(*frames, frame) {
			t.Fatalf("行 %d 应发行级增量: err=%v frame=%x", i+1, err, frame)
		}
	}
	if oldMax, _ := skillMaxLevelFrame(2, 16); containsFrame(*frames, oldMax) {
		t.Fatalf("04 老行没记上限：不该发 MaxLevel 帧: % x", *frames)
	}
	// 新学的六招与两个空中形态行：各一套学会簇，行号跟在已有两行之后（形态行紧跟各自的主招）；
	// 追加行整帧带新层的行定义。
	var outline []learnOutlineItem
	newIDs := []string{"CS_jh_cqgf01a", "CS_jh_cqgf02", "CS_jh_cqgf03", "CS_jh_cqgf04_sky", "CS_jh_cqgf05", "CS_jh_cqgf05_sky", "CS_jh_cqgf06", "CS_jh_cqgf07"}
	for i, id := range newIDs {
		outline = append(outline, learnCluster(int32(i+3), notes+int32(i), id)...)
	}
	assertOutline(t, learnOutline(t, *frames), outline)
	if frame, err := entergen.SkillRowFrame(pl.roleState, 2, st.Skills[2]); err != nil || !containsFrame(*frames, frame) {
		t.Fatalf("01a 的追加行帧: err=%v frame=%x", err, frame)
	}
	if newMax, _ := skillMaxLevelFrame(3, 8); !containsFrame(*frames, newMax) {
		t.Fatalf("01a 应发 MaxLevel=8: %x", *frames)
	}
	if len(st.WuxueNotes) != int(notes)+8 {
		t.Fatalf("新学八行各记一行九阴志来历: %d", len(st.WuxueNotes))
	}
	if len(*saves) != 1 {
		t.Fatalf("有变动存档一次: %d", len(*saves))
	}
	// list 读数跟着新层走。
	out = gm("skill", "acct", "list")
	for _, line := range []string{"> [1] CS_jh_cqgf01 L16/M16\r", "> [2] CS_jh_cqgf04 L16/M16\r", "> [3] CS_jh_cqgf01a L8/M8\r"} {
		if !strings.Contains(out, line) {
			t.Fatalf("读数缺 %q: %q", line, out)
		}
	}
}

// TestGmSkillLearnLevel learn 带层数：每招学到 min(层数, 该招可修炼满层)——超出的按满层学、
// 回执行尾注明；已学且层没变的不动；max 同留空；层没变的那次什么都不发；往下改层时上限
// 只抬不降。
func TestGmSkillLearnLevel(t *testing.T) {
	_, pl, frames, gm := gmSkillFixture(t)
	saves := captureRoleSaves(t)
	st := &pl.roleState
	st.Skills[1].Fill = 40

	// 5 层：01 L1→5（上限 3 抬到 5）；01a 新学 L5；04 已是 L5——层没变，进度与上限都不动；
	// 04 / 05 的空中形态行补上（官服：学过的招形态行都在）。
	out := gm("skill", "acct", "learn", "cs_jh_cqgf", "5")
	if !strings.HasPrefix(out, ">gm skill acct: learn cs_jh_cqgf 8 招 → 5 层：新学 6、改层 1、已是 1、伴生形态 2（") {
		t.Fatalf("回执抬头: %q", out)
	}
	for _, line := range []string{
		">  改层 CS_jh_cqgf01 L1→5/M5\r", ">  新学 CS_jh_cqgf01a L5/M8\r", ">  已是 CS_jh_cqgf04 L5/M16\r",
		">  新学形态 CS_jh_cqgf04_sky L5/M16\r", ">  新学形态 CS_jh_cqgf05_sky L5/M16\r",
	} {
		if !strings.Contains(out, line) {
			t.Fatalf("回执缺行 %q: %q", line, out)
		}
	}
	if got := st.Skills[0]; got.Level != 5 || got.MaxLevel != 5 {
		t.Fatalf("01 = %+v, want L5/M5", got)
	}
	if got := st.Skills[1]; got.Level != 5 || got.MaxLevel != 0 || got.Fill != 40 {
		t.Fatalf("已是的 04 不该动: %+v", got)
	}
	if got := st.Skills[5]; got.ConfigID != "CS_jh_cqgf04_sky" || got.Level != 5 || got.MaxLevel != 16 {
		t.Fatalf("04 的空中形态应 L5、上限＝04 的有效上限 16（老行没记上限）: %+v", got)
	}

	// 30 层：每招夹到自己的可修炼满层，行尾注明；04 这次改层，进度归零；形态行跟着改层。
	out = gm("skill", "acct", "learn", "cs_jh_cqgf", "30")
	if !strings.HasPrefix(out, ">gm skill acct: learn cs_jh_cqgf 8 招 → 30 层：新学 0、改层 8、已是 0（") {
		t.Fatalf("回执抬头: %q", out)
	}
	for _, line := range []string{
		">  改层 CS_jh_cqgf01 L5→16/M16（满层 16）\r",
		">  改层 CS_jh_cqgf01a L5→8/M8（满层 8）\r",
		">  改层 CS_jh_cqgf02 L5→16/M16（满层 16）\r",
		">  改层 CS_jh_cqgf04 L5→16/M16（满层 16）\r",
		">  形态 CS_jh_cqgf04_sky L5→16\r",
		">  形态 CS_jh_cqgf05_sky L5→16\r",
		">  改层 CS_jh_cqgf07 L5→16/M16（满层 16）\r",
	} {
		if !strings.Contains(out, line) {
			t.Fatalf("回执缺行 %q: %q", line, out)
		}
	}
	if got := st.Skills[2]; got.ConfigID != "CS_jh_cqgf01a" || got.Level != 8 || got.MaxLevel != 8 {
		t.Fatalf("01a 应夹到满层 8: %+v", got)
	}
	if got := st.Skills[1]; got.Level != 16 || got.Fill != 0 || got.MaxLevel != 0 {
		t.Fatalf("04 改层后: %+v", got)
	}
	if got := st.Skills[0]; got.MaxLevel != 16 {
		t.Fatalf("01 的上限应抬到 16: %+v", got)
	}

	// 已在各招满层：max 与留空都是「已是 8」——不发帧、不存档。
	for _, args := range [][]string{{"max"}, {}} {
		*frames = nil
		before := len(*saves)
		fields := append([]string{"skill", "acct", "learn", "cs_jh_cqgf"}, args...)
		if out := gm(fields...); !strings.Contains(out, "→ 满层：新学 0、改层 0、已是 8\r") {
			t.Fatalf("已是 8 的回执（层数 %v）: %q", args, out)
		}
		if len(*frames) != 0 || len(*saves) != before {
			t.Fatalf("没有变动不该发帧 / 存档（层数 %v）: frames=%d saves=%d", args, len(*frames), len(*saves)-before)
		}
	}

	// 往下改到 1 层：层降、上限只抬不降；形态行跟着降。
	out = gm("skill", "acct", "learn", "cs_jh_cqgf", "1")
	for _, line := range []string{">  改层 CS_jh_cqgf01 L16→1/M16\r", ">  改层 CS_jh_cqgf04 L16→1/M16\r", ">  形态 CS_jh_cqgf04_sky L16→1\r"} {
		if !strings.Contains(out, line) {
			t.Fatalf("降到 1 层的回执缺 %q: %q", line, out)
		}
	}
	if got := st.Skills[0]; got.Level != 1 || got.MaxLevel != 16 {
		t.Fatalf("01 降层后上限不该降: %+v", got)
	}
	if got := st.Skills[5]; got.Level != 1 || got.MaxLevel != 16 {
		t.Fatalf("形态行降层后上限不该降: %+v", got)
	}
	for i, row := range st.Skills {
		if row.Level != 1 {
			t.Fatalf("第 %d 行应在 1 层: %+v", i, row)
		}
	}
	if len(*saves) != 3 {
		t.Fatalf("有变动的三次各存档一次: %d", len(*saves))
	}
}

// TestGmSkillLearnForms 一招的形态行（空中形态 CS_jh_tlq04_sky、伴生隐藏招 CS_jh_tlq07_hide）：
// 新学时紧跟主招、层与上限同主招、自己一套学会簇；已学的跟着主招改层；老档只学了主招的补上。
func TestGmSkillLearnForms(t *testing.T) {
	s, pl, frames, gm := gmSkillFixture(t)
	st := &pl.roleState
	if len(skillVariantsOf(s.skillCatalog(), "CS_jh_tlq04")) != 1 || len(skillVariantsOf(s.skillCatalog(), "CS_jh_tlq07")) != 1 {
		t.Skip("测试层的螳螂拳没有这两个形态行")
	}
	st.Skills = nil
	notes := int32(len(st.WuxueNotes))

	// 满层：七招主招行 1..7，形态行紧跟各自的主招（tlq04_sky 第 5 行、tlq07_hide 第 9 行），同在 12 层。
	out := gm("skill", "acct", "learn", "cs_jh_tlq")
	if !strings.HasPrefix(out, ">gm skill acct: learn cs_jh_tlq 7 招 → 满层：新学 7、改层 0、已是 0、伴生形态 2（") {
		t.Fatalf("回执抬头: %q", out)
	}
	for _, line := range []string{
		">  新学 CS_jh_tlq06 L6/M6\r", ">  新学 CS_jh_tlq07 L12/M12\r",
		">  新学 CS_jh_tlq04 L12/M12\r", ">  新学形态 CS_jh_tlq04_sky L12/M12\r",
		">  新学形态 CS_jh_tlq07_hide L12/M12\r",
	} {
		if !strings.Contains(out, line) {
			t.Fatalf("回执缺行 %q: %q", line, out)
		}
	}
	if len(st.Skills) != 9 || st.Skills[3].ConfigID != "CS_jh_tlq04" || st.Skills[4].ConfigID != "CS_jh_tlq04_sky" ||
		st.Skills[7].ConfigID != "CS_jh_tlq07" || st.Skills[8].ConfigID != "CS_jh_tlq07_hide" {
		t.Fatalf("档: %+v", st.Skills)
	}
	for _, i := range []int{3, 4, 7, 8} {
		if row := st.Skills[i]; row.Level != 12 || row.MaxLevel != 12 {
			t.Fatalf("形态行应与主招同层同上限: %+v", row)
		}
	}
	var outline []learnOutlineItem
	for i, id := range []string{"CS_jh_tlq01", "CS_jh_tlq02", "CS_jh_tlq03", "CS_jh_tlq04", "CS_jh_tlq04_sky", "CS_jh_tlq05", "CS_jh_tlq06", "CS_jh_tlq07", "CS_jh_tlq07_hide"} {
		outline = append(outline, learnCluster(int32(i+1), notes+int32(i), id)...)
	}
	assertOutline(t, learnOutline(t, *frames), outline)

	// 3 层：主招与已学的形态行一起降。
	*frames = nil
	out = gm("skill", "acct", "learn", "cs_jh_tlq", "3")
	if !strings.Contains(out, "→ 3 层：新学 0、改层 7、已是 0（") {
		t.Fatalf("回执抬头: %q", out)
	}
	for _, line := range []string{">  形态 CS_jh_tlq04_sky L12→3\r", ">  形态 CS_jh_tlq07_hide L12→3\r"} {
		if !strings.Contains(out, line) {
			t.Fatalf("已学的形态行跟主招改层: %q", out)
		}
	}
	if st.Skills[4].Level != 3 || st.Skills[8].Level != 3 {
		t.Fatalf("形态行应降到 3 层: %+v", st.Skills)
	}
	before := rolestate.StarterSkill{ConfigID: "CS_jh_tlq07_hide", Level: 12, MaxLevel: 12}
	if frame, err := entergen.SkillRowLevelUpFrame(pl.roleState, 9, before, st.Skills[8]); err != nil || frame == nil || !containsFrame(*frames, frame) {
		t.Fatalf("形态行应发行级增量: err=%v frame=%x", err, frame)
	}
	// 已在 3 层再学 3 层：形态行也「已是」，什么都不发。
	*frames = nil
	if out := gm("skill", "acct", "learn", "cs_jh_tlq", "3"); strings.Contains(out, "形态 ") || strings.Contains(out, "伴生形态") {
		t.Fatalf("层没变不该有形态行: %q", out)
	}
	if len(*frames) != 0 {
		t.Fatalf("没有变动不该发帧: %x", *frames)
	}

	// 老档只学了主招（没有形态行）：补上（官服：学过的招形态行都在）。
	st.Skills = []rolestate.StarterSkill{{ConfigID: "CS_jh_tlq07", Level: 2, MaxLevel: 12}}
	*frames = nil
	notes = int32(len(st.WuxueNotes)) // 来历行接着上一次学会的往下记
	out = gm("skill", "acct", "learn", "cs_jh_tlq", "5")
	if !strings.Contains(out, "→ 5 层：新学 6、改层 1、已是 0、伴生形态 2（") {
		t.Fatalf("回执抬头: %q", out)
	}
	for _, line := range []string{">  改层 CS_jh_tlq07 L2→5/M12\r", ">  新学形态 CS_jh_tlq07_hide L5/M12\r"} {
		if !strings.Contains(out, line) {
			t.Fatalf("回执缺行 %q: %q", line, out)
		}
	}
	if hide := st.Skills[skillIndexOf(st, "CS_jh_tlq07_hide")]; len(st.Skills) != 9 || hide.Level != 5 || hide.MaxLevel != 12 {
		t.Fatalf("老档缺的形态行应补在末尾、层与上限同主招: %+v", st.Skills)
	}
	// 新学的六招与两个形态行各一套学会簇（行 2..9；老档缺的 tlq07_hide 排在末尾）。
	var tail []learnOutlineItem
	for i, id := range []string{"CS_jh_tlq01", "CS_jh_tlq02", "CS_jh_tlq03", "CS_jh_tlq04", "CS_jh_tlq04_sky", "CS_jh_tlq05", "CS_jh_tlq06", "CS_jh_tlq07_hide"} {
		tail = append(tail, learnCluster(int32(i+2), notes+int32(i), id)...)
	}
	assertOutline(t, learnOutline(t, *frames), tail)

	// 已学的形态行上限低于主招（老档）：抬到主招的上限——只发 MaxLevel 行级增量（行 2），不出
	// 改层行、不计入「伴生形态」（那是新学 6 招里 tlq04 的空中形态）。
	st.Skills = []rolestate.StarterSkill{
		{ConfigID: "CS_jh_tlq07", Level: 12, MaxLevel: 12},
		{ConfigID: "CS_jh_tlq07_hide", Level: 12, MaxLevel: 5},
	}
	*frames = nil
	out = gm("skill", "acct", "learn", "cs_jh_tlq", "12")
	if !strings.Contains(out, "→ 12 层：新学 6、改层 0、已是 1、伴生形态 1（") || strings.Contains(out, "形态 CS_jh_tlq07_hide") {
		t.Fatalf("回执抬头: %q", out)
	}
	if hide := st.Skills[skillIndexOf(st, "CS_jh_tlq07_hide")]; hide.Level != 12 || hide.MaxLevel != 12 {
		t.Fatalf("形态行上限应抬到主招的: %+v", hide)
	}
	if frame, err := skillMaxLevelFrame(2, 12); err != nil || !containsFrame(*frames, frame) {
		t.Fatalf("形态行应发 MaxLevel 行级增量: err=%v frame=%x", err, frame)
	}
}

// TestGmSkillLearnFormShort 形态行的逐级行数不够跟主招（真实数据里唯一一例：CS_jh_hjdf04
// 可修到 12 层，CS_jh_hjdf04_hide 逐级只有 1 行）：新学的、已学的都停在它自己的最高层——层号
// 超出逐级行数时取定义会悄悄回落首行；上限仍同主招，回执点名。
func TestGmSkillLearnFormShort(t *testing.T) {
	s, pl, _, gm := gmSkillFixture(t)
	hide, ok := hidePartnerOf(s.skillCatalog(), "CS_jh_hjdf04")
	if !ok || hide.Levels != 1 {
		t.Skipf("测试层的 CS_jh_hjdf04 没有逐级 1 行的伴生隐藏招: ok=%v %+v", ok, hide)
	}
	st := &pl.roleState
	st.Skills = nil
	note := ">  形态 CS_jh_hjdf04_hide 逐级只有 1 行：停在 L1\r"

	// 新学：主招 12 层；隐藏招停在 1 层、上限同主招；逐级行数够的别的隐藏招照常跟到 12 层。
	out := gm("skill", "acct", "learn", "cs_jh_hjdf", "12")
	if !strings.Contains(out, "、伴生形态 4（") || !strings.Contains(out, note) {
		t.Fatalf("新学回执: %q", out)
	}
	i := skillIndexOf(st, "CS_jh_hjdf04")
	if i < 0 || i+1 >= len(st.Skills) {
		t.Fatalf("档里应有 CS_jh_hjdf04 与它的隐藏招: %+v", st.Skills)
	}
	if main, hideRow := st.Skills[i], st.Skills[i+1]; main.Level != 12 || main.MaxLevel != 12 ||
		hideRow.ConfigID != "CS_jh_hjdf04_hide" || hideRow.Level != 1 || hideRow.MaxLevel != 12 {
		t.Fatalf("主招应 L12/M12、隐藏招应停在 L1 / 上限同主招 12: %+v / %+v", main, hideRow)
	}
	for _, id := range []string{"CS_jh_hjdf01_hide", "CS_jh_hjdf02_hide", "CS_jh_hjdf06_hide"} {
		if row := st.Skills[skillIndexOf(st, id)]; row.Level != 12 {
			t.Fatalf("%s 逐级行数够：应跟到 12 层: %+v", id, row)
		}
	}

	// 已学的：主招降到 5 层，隐藏招还在 1 层——不动、不出改层行，回执照旧点名。
	out = gm("skill", "acct", "learn", "cs_jh_hjdf", "5")
	if !strings.Contains(out, ">  改层 CS_jh_hjdf04 L12→5/M12\r") || !strings.Contains(out, note) {
		t.Fatalf("已学回执: %q", out)
	}
	if strings.Contains(out, "形态 CS_jh_hjdf04_hide L") {
		t.Fatalf("隐藏招层没变不该出改层行: %q", out)
	}
	if row := st.Skills[skillIndexOf(st, "CS_jh_hjdf04_hide")]; row.Level != 1 {
		t.Fatalf("隐藏招不该动: %+v", row)
	}
}

// TestGmNamedLabel 回执里名字的写法：显示名（configID / 键）；字表缺席、或显示名就是键的只写键
// （测试层没有字表，带名字的分支只能在这里钉）。
func TestGmNamedLabel(t *testing.T) {
	for _, c := range []struct{ name, id, want string }{
		{"", "cs_wd_tjj", "cs_wd_tjj"},
		{"cs_wd_tjj", "cs_wd_tjj", "cs_wd_tjj"},
		{"太极剑", "cs_wd_tjj", "太极剑（cs_wd_tjj）"},
		{"燕子掠波", "CS_wd_tjj04", "燕子掠波（CS_wd_tjj04）"},
	} {
		if got := gmNamedLabel(c.name, c.id); got != c.want {
			t.Fatalf("gmNamedLabel(%q, %q) = %q, want %q", c.name, c.id, got, c.want)
		}
	}
}

// TestGmSkillLearnFaculty 主修炼位上的招式被改层：正在修的先停修（状态帧 → m191 13/23 排在
// 行帧之前），整套办完进度面按新层重推；选了没在修 / 在修别的招式的不停。
func TestGmSkillLearnFaculty(t *testing.T) {
	_, pl, frames, gm := gmSkillFixture(t)
	st := &pl.roleState
	facultyOn := func(name string) {
		st.FacultyName, st.FacultyState, st.FacultyStyle = name, facultyStateConvert, facultyStyleNormal
	}
	propsOf := func(frame []byte) map[string]float64 { return decodePropertyFrame(frame, 10) }
	m191 := func(sub int32) []byte {
		frame, err := entergen.FacultyMessageFrame(sub, 0)
		if err != nil {
			t.Fatal(err)
		}
		return frame
	}

	// 在修 CS_jh_cqgf04（L5、进度 40）：改到 10 层。
	st.Skills[1].Fill = 40
	facultyOn("CS_jh_cqgf04")
	*frames = nil
	gm("skill", "acct", "learn", "cs_jh_cqgf", "10")
	if len(*frames) < 4 || (*frames)[0][0] != 0x10 {
		t.Fatalf("头一帧应是修炼资源批: % x", *frames)
	}
	if head := propsOf((*frames)[0]); head["FacultyState"] != 0 || head["CurLevel"] != 5 || head["CurFillValue"] != 40 {
		t.Fatalf("停修帧（状态归零，进度面还是旧层的数）: %v", head)
	}
	if !containsFrame((*frames)[1:2], m191(13)) || !containsFrame((*frames)[2:3], m191(23)) {
		t.Fatalf("停修帧后紧跟 m191 13 / 23: %x %x", (*frames)[1], (*frames)[2])
	}
	last := (*frames)[len(*frames)-1]
	if tail := propsOf(last); last[0] != 0x10 || tail["CurLevel"] != 10 || tail["CurFillValue"] != 0 {
		t.Fatalf("末帧应是按新层重推的进度面: %v", tail)
	}
	if st.FacultyState != facultyStateNone || st.FacultyStyle != facultyStyleNone || st.FacultyName != "CS_jh_cqgf04" {
		t.Fatalf("应已停修（主修炼位还选着它）: state=%d style=%d name=%s", st.FacultyState, st.FacultyStyle, st.FacultyName)
	}

	// 选了它但没在修：不停修帧，只重推进度面。
	st.FacultyName, st.FacultyState, st.FacultyStyle = "CS_jh_cqgf04", facultyStateNone, facultyStyleNone
	*frames = nil
	gm("skill", "acct", "learn", "cs_jh_cqgf", "12")
	if containsFrame(*frames, m191(13)) {
		t.Fatalf("没在修不该发停修帧: % x", *frames)
	}
	if tail := propsOf((*frames)[len(*frames)-1]); tail["CurLevel"] != 12 {
		t.Fatalf("末帧应是进度面 CurLevel=12: %v", tail)
	}

	// 在修别的招式：不停、不重推。
	facultyOn("ng_wd_001")
	*frames = nil
	gm("skill", "acct", "learn", "cs_jh_cqgf", "8")
	for _, frame := range *frames {
		props := propsOf(frame)
		if _, has := props["FacultyState"]; has && props["FacultyState"] == 0 {
			t.Fatalf("在修别的招式不该发停修帧: %v", props)
		}
		if props["CurLevel"] == 8 {
			t.Fatalf("在修别的招式不该重推它的进度面: %v", props)
		}
	}
	if containsFrame(*frames, m191(13)) || containsFrame(*frames, m191(23)) {
		t.Fatalf("在修别的招式不该发 m191 13 / 23: % x", *frames)
	}
	if st.FacultyState != facultyStateConvert || st.FacultyName != "ng_wd_001" {
		t.Fatalf("别的招式的修炼态不该动: state=%d name=%s", st.FacultyState, st.FacultyName)
	}
}

// TestGmSkillLearnViewFull View40 玩家行段排满（再往后 785.. 是风物志卡牌技能预留段）：排不进
// 的不落档、不发帧，回执点名没学成的招；全没学成时不存档。
func TestGmSkillLearnViewFull(t *testing.T) {
	s, pl, frames, gm := gmSkillFixture(t)
	saves := captureRoleSaves(t)
	st := &pl.roleState
	st.Skills = make([]rolestate.StarterSkill, entergen.CardSkillViewBase-2) // 行 1..783：玩家行段只剩一行
	for i := range st.Skills {
		st.Skills[i] = rolestate.StarterSkill{ConfigID: fmt.Sprintf("CS_fill%03d", i), Level: 1, MaxLevel: 1}
	}
	notes := int32(len(st.WuxueNotes))
	out := gm("skill", "acct", "learn", "cs_jh_cqgf")
	if !strings.Contains(out, "新学 1、改层 0、已是 0；7 招没学成（") || !strings.Contains(out, ">  没学 CS_jh_cqgf01a（View40 行已满）\r") {
		t.Fatalf("回执: %q", out)
	}
	if len(st.Skills) != entergen.CardSkillViewBase-1 || st.Skills[len(st.Skills)-1].ConfigID != "CS_jh_cqgf01" {
		t.Fatalf("只应再排进最后一行（784）: %d 行", len(st.Skills))
	}
	assertOutline(t, learnOutline(t, *frames), learnCluster(entergen.CardSkillViewBase-1, notes, "CS_jh_cqgf01"))
	if len(*saves) != 1 {
		t.Fatalf("学成一招：存档一次: %d", len(*saves))
	}

	// 一行都排不进：全没学成——不发帧、不存档。
	*frames = nil
	out = gm("skill", "acct", "learn", "cs_jh_tlq")
	if !strings.Contains(out, "新学 0、改层 0、已是 0；7 招没学成\r") || strings.Contains(out, "存档") {
		t.Fatalf("回执（全没学成：不带存档后缀）: %q", out)
	}
	if len(*frames) != 0 || len(*saves) != 1 || len(st.Skills) != entergen.CardSkillViewBase-1 {
		t.Fatalf("全没学成不该发帧 / 存档 / 落档: frames=%d saves=%d rows=%d", len(*frames), len(*saves), len(st.Skills))
	}

	if _, ok := hidePartnerOf(s.skillCatalog(), "CS_jh_tlq07"); !ok || len(skillVariantsOf(s.skillCatalog(), "CS_jh_tlq04")) != 1 {
		t.Skip("测试层的螳螂拳没有这两个形态行")
	}
	// 主招与它的形态行要一起排得进：只剩一行、这一招又带着形态行 → 整招不学。
	st.Skills = st.Skills[:entergen.CardSkillViewBase-2]
	*frames = nil
	res := s.gmSkillLearnApply(pl, []botProfileSkill{{id: "CS_jh_tlq04", level: 5, cap: 12}}, 5)
	if res.skipped != 1 || res.learned != 0 || len(st.Skills) != entergen.CardSkillViewBase-2 || len(*frames) != 0 ||
		!slices.Contains(res.lines, "没学 CS_jh_tlq04（View40 行已满）") {
		t.Fatalf("主招与形态行排不进应整招不学: %+v rows=%d", res, len(st.Skills))
	}

	// 已学的招补形态行时排不进：主招照改层，形态行点名没补成。
	st.Skills = append(st.Skills, rolestate.StarterSkill{ConfigID: "CS_jh_tlq07", Level: 2, MaxLevel: 12})
	*frames = nil
	res = s.gmSkillLearnApply(pl, []botProfileSkill{{id: "CS_jh_tlq07", level: 5, cap: 12}}, 5)
	if res.raised != 1 || res.forms != 0 || len(st.Skills) != entergen.CardSkillViewBase-1 ||
		!slices.Contains(res.lines, "形态 CS_jh_tlq07_hide 没补成（View40 行已满）") {
		t.Fatalf("形态行排不进应点名没补成、主招照改: %+v rows=%d", res, len(st.Skills))
	}
	if last := st.Skills[len(st.Skills)-1]; last.ConfigID != "CS_jh_tlq07" || last.Level != 5 {
		t.Fatalf("主招应已改到 5 层: %+v", last)
	}

	// 老档只学过形态行、主招没学（行 1..783，最后一行是它）：形态行不重排，主招排得进最后
	// 一行——不用给形态行留位；形态行跟着改到主招这一层。
	if _, ok := hidePartnerOf(s.skillCatalog(), "CS_jh_tlq07"); !ok {
		t.Skip("测试层的 CS_jh_tlq07 没有伴生隐藏招")
	}
	st.Skills = st.Skills[:entergen.CardSkillViewBase-2]
	st.Skills[len(st.Skills)-1] = rolestate.StarterSkill{ConfigID: "CS_jh_tlq07_hide", Level: 3, MaxLevel: 12}
	res = s.gmSkillLearnApply(pl, []botProfileSkill{{id: "CS_jh_tlq07", level: 5, cap: 12}}, 5)
	if res.learned != 1 || res.skipped != 0 || res.forms != 0 || res.formsRaised != 1 {
		t.Fatalf("主招应学成、已学的形态行跟着改层、不重复算新学: %+v", res)
	}
	if len(st.Skills) != entergen.CardSkillViewBase-1 || st.Skills[len(st.Skills)-1].ConfigID != "CS_jh_tlq07" {
		t.Fatalf("主招应排进最后一行（784）: %d 行", len(st.Skills))
	}
	if hide := st.Skills[entergen.CardSkillViewBase-3]; hide.ConfigID != "CS_jh_tlq07_hide" || hide.Level != 5 {
		t.Fatalf("已学的形态行应跟到主招这一层: %+v", hide)
	}
}

// TestGmSkillLearnRandom learn random：从预设里摇一套整套学会（回执抬头带摇到的套路键）。
func TestGmSkillLearnRandom(t *testing.T) {
	s, pl, _, gm := gmSkillFixture(t)
	st := &pl.roleState
	st.Skills = nil
	out := gm("skill", "acct", "learn", "random", "1")
	m := regexp.MustCompile(`^>gm skill acct: learn ([\w.-]+) (\d+) 招 → 1 层：新学 (\d+)、改层 0、已是 0`).FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("回执抬头: %q", out)
	}
	tlq := s.botTaoluCatalog().find(m[1])
	if tlq == nil || strconv.Itoa(len(tlq.skills)) != m[2] || m[2] != m[3] {
		t.Fatalf("摇到的套路 %s 应在预设里、招数对得上: %q", m[1], out)
	}
	if len(st.Skills) < len(tlq.skills) {
		t.Fatalf("整套主招都应在档里: %d < %d", len(st.Skills), len(tlq.skills))
	}
	for _, sk := range tlq.skills {
		_, cap := s.botSkillLevelOf(sk.id, 0)
		row := st.Skills[skillIndexOf(st, sk.id)]
		if row.Level != 1 || row.MaxLevel != cap {
			t.Fatalf("%s = L%d/M%d, want L1/M%d", sk.id, row.Level, row.MaxLevel, cap)
		}
	}
}

// TestGmSkillLearnRejects 入参不对一律拒收：状态不动、不发帧、不存档。
func TestGmSkillLearnRejects(t *testing.T) {
	_, pl, frames, gm := gmSkillFixture(t)
	saves := captureRoleSaves(t)
	before := gmSkillRows(&pl.roleState)
	learnUsage := ">usage: gm skill <who> learn <套路键|套路名|random> [层数|max]\r"
	unknown := func(want string) string {
		return fmt.Sprintf(">gm skill: 未知套路 %q（gm bot taolus 列全部套路）\r", want)
	}
	levelUse := ">gm skill: 层数须是 ≥ 1 的整数或 max（留空＝满层；超出该招可修炼满层的按满层）\r"
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"learn"}, learnUsage},
		{[]string{"learn", "没有这套"}, unknown("没有这套")},
		{[]string{"learn", "cs_jh_cqgf", "5", "6"}, learnUsage},      // 多出来的参数
		{[]string{"learn", "CS_jh_cqgf04"}, unknown("CS_jh_cqgf04")}, // 只认套路：单招的 configID 不算
		{[]string{"learn", "cs_jh_cqgf", "0"}, levelUse},
		{[]string{"learn", "cs_jh_cqgf", "-1"}, levelUse},
		{[]string{"learn", "cs_jh_cqgf", "abc"}, levelUse},
		{[]string{"learn", "cs_jh_cqgf", "1.5"}, levelUse},
	} {
		*frames = nil
		if out := gm(append([]string{"skill", "acct"}, c.args...)...); !strings.HasPrefix(out, c.want) {
			t.Fatalf("learn %v 应答 %q, want 前缀 %q", c.args[1:], out, c.want)
		}
	}
	if len(*frames) != 0 || len(*saves) != 0 {
		t.Fatalf("拒收不该发帧 / 存档: frames=%d saves=%d", len(*frames), len(*saves))
	}
	if got := gmSkillRows(&pl.roleState); !slices.Equal(got, before) {
		t.Fatalf("拒收不该动档: %v", got)
	}
	// 裸 gm skill 的用法行带 learn。
	if out := gm("skill", "acct"); !strings.HasPrefix(out, ">usage: gm skill <who> <list | cap <configID> <n 1-999> | learn <套路> [层数|max]>\r") {
		t.Fatalf("用法行: %q", out)
	}
}

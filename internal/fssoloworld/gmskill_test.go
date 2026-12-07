package fssoloworld

// gmskill_test.go gm skill（gmskill.go）：list 读数、cap 直设（页 / 篇书抬的
// 同一个值）、非法入参与「上限不能低于层」拒收、帧形（[View40,行] MaxLevel
// 行级增量，与页书抬上限同帧形）。

import (
	"strings"
	"testing"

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
	if out := gm("skill", "acct", "learn", "x"); !strings.Contains(out, ">gm skill: unknown sub \"learn\"") {
		t.Fatalf("未知子命令: %q", out)
	}
}

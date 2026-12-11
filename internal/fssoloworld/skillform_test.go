package fssoloworld

// skillform_test.go 一招的形态行（skillhide.go：伴生隐藏招 <招式>_hide*、空中形态 <招式>_sky）：
// 形态索引、学书 / 触发器授予连带学会、修炼升层与丹药灌注时形态行跟层、登录对齐存量档。
// 官服依据（tmp/skilllearn/review/probe_formofficial.log）：大号 View40 导出里主招在档的 72 行
// 形态行层与上限都与主招相同、形态行不带进度；新号建号档带 CS_jh_cqgf04_sky。GM 学套路那一路
// 的形态行见 gmskill_test.go。

import (
	"encoding/binary"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

// hidePartnerOf 招式的隐藏变体定义（用例挑数据用）：技能目录里有 <ConfigID>_hide 且是招式才算。
func hidePartnerOf(catalog *skilldata.Catalog, id string) (skilldata.Definition, bool) {
	if catalog == nil {
		return skilldata.Definition{}, false
	}
	hide, err := catalog.Definition(id+"_hide", 1)
	if err != nil || hide.Script != skilldata.ScriptNormal && hide.Script != skilldata.ScriptLock {
		return skilldata.Definition{}, false
	}
	return hide, true
}

// rowsWithForms 学会 base 后档里应有的行数：本体＋目录里它的形态行（学书 / 引导授予都连带
// 学会，skillhide.go）。
func rowsWithForms(s *Server, base string) int {
	return 1 + len(skillVariantsOf(s.skillCatalog(), base))
}

// formFixtureSkill 带空中形态、曲线表有 1 层的招（浊泾清渭）。
const formFixtureSkill = "CS_wd_qfjf02"

// formFixture 带技能目录的物品使用夹具；测试层的 formFixtureSkill 没有空中形态就跳过。
func formFixture(t *testing.T) *itemUseFixture {
	t.Helper()
	f := newItemUseFixture(t)
	if f.s.skillCatalog() == nil {
		t.Skip("技能目录缺席")
	}
	forms := skillVariantsOf(f.s.skillCatalog(), formFixtureSkill)
	if len(forms) != 1 || forms[0].ID != formFixtureSkill+"_sky" {
		t.Skipf("测试层的 %s 没有空中形态: %v", formFixtureSkill, forms)
	}
	return f
}

// TestSkillVariantsOf 形态索引：空中形态、带序号的隐藏招、形态再带形态的都归同一个本体；没有
// 形态行的回空，不是形态行的查不到本体。
func TestSkillVariantsOf(t *testing.T) {
	s := newNpcTestServer(t)
	catalog := s.skillCatalog()
	if catalog == nil {
		t.Skip("技能目录缺席")
	}
	if len(skillVariantsOf(catalog, formFixtureSkill)) == 0 {
		t.Skipf("测试层的 %s 没有空中形态", formFixtureSkill)
	}
	ids := func(list []skilldata.Definition) []string {
		out := []string{}
		for _, form := range list {
			out = append(out, form.ID)
		}
		return out
	}
	for _, c := range []struct {
		id   string
		want []string
	}{
		{formFixtureSkill, []string{formFixtureSkill + "_sky"}},
		{"CS_jh_csqns06", []string{"CS_jh_csqns06_hide", "CS_jh_csqns06_hide1", "CS_jh_csqns06_hide2"}},
		{"CS_em_lbc03", []string{"CS_em_lbc03_hide", "CS_em_lbc03_sky", "CS_em_lbc03_sky_hide"}},
		{"CS_xt_yjjx09", []string{"CS_xt_yjjx09_hide"}},
		{"CS_xt_yjjx05", []string{}},
	} {
		if got := ids(skillVariantsOf(catalog, c.id)); !slices.Equal(got, c.want) {
			t.Errorf("%s 的形态行 = %v, want %v", c.id, got, c.want)
		}
	}
	for id, want := range map[string]string{
		formFixtureSkill + "_sky": formFixtureSkill,
		"CS_em_lbc03_sky":         "CS_em_lbc03",
		"CS_em_lbc03_sky_hide":    "CS_em_lbc03", // 形态再带形态：本体是最上面那一招
		"CS_jh_csqns06_hide2":     "CS_jh_csqns06",
	} {
		if base, ok := skillFormBaseOf(catalog, id); !ok || base != want {
			t.Errorf("本体(%s) = %q %v, want %s", id, base, ok, want)
		}
	}
	for _, id := range []string{formFixtureSkill, "CS_em_lbc03_sky_hideX", "CS_jh_cqgf01"} {
		if _, ok := skillFormBaseOf(catalog, id); ok {
			t.Errorf("%s 不是形态行", id)
		}
	}
	if skillVariantsOf(nil, formFixtureSkill) != nil {
		t.Errorf("没有目录应回空")
	}
	if _, ok := skillFormBaseOf(nil, formFixtureSkill+"_sky"); ok {
		t.Errorf("没有目录不应认出形态行")
	}
}

// TestBookLearnGrantsAirForm 学书连带学会空中形态：紧跟着主招、层与上限同主招、自己一套学会簇；
// 页书抬上限时两行一起抬（行级增量，主招在前）。学书样本只有隐藏招的（skillhide.go 头注），
// 空中形态同规是按大号登录包定的。
func TestBookLearnGrantsAirForm(t *testing.T) {
	f := bookOrderFixture(t)
	st := &f.pl.roleState
	if len(skillVariantsOf(f.s.skillCatalog(), bookOrderSkill)) != 1 {
		t.Skipf("测试层的 %s 没有形态行", bookOrderSkill)
	}
	notes := int32(len(st.WuxueNotes))
	bagBooks(st, "bo_wx_p1")
	f.s.dispatchCustom(f.pl, useMsg(2, 5, 1))
	want := append(learnCluster(1, notes, bookOrderSkill), learnCluster(2, notes+1, bookOrderSkill+"_sky")...)
	assertOutline(t, learnOutline(t, f.take()), want)
	if got := gmSkillRows(st); !slices.Equal(got, [][4]any{
		{bookOrderSkill, 1, 1, 0}, {bookOrderSkill + "_sky", 1, 1, 0},
	}) {
		t.Fatalf("学会后应是主招＋空中形态两行（层、上限相同）: %v", got)
	}
	if len(st.WuxueNotes) != int(notes)+2 {
		t.Fatalf("两行各记一条九阴志来历: %d", len(st.WuxueNotes))
	}

	bagBooks(st, "bo_wx_p2")
	f.s.dispatchCustom(f.pl, useMsg(2, 5, 1))
	frames := f.take()
	main, _ := skillMaxLevelFrame(1, 2)
	sky, _ := skillMaxLevelFrame(2, 2)
	iMain, iSky := -1, -1
	for i, frame := range frames {
		switch {
		case containsFrame([][]byte{frame}, main):
			iMain = i
		case containsFrame([][]byte{frame}, sky):
			iSky = i
		}
	}
	if iMain < 0 || iSky < 0 || iMain > iSky {
		t.Fatalf("页书抬上限应两行都推 MaxLevel 增量、主招在前（行 1 → %d、行 2 → %d）", iMain, iSky)
	}
	if got := gmSkillRows(st); !slices.Equal(got, [][4]any{
		{bookOrderSkill, 1, 2, 0}, {bookOrderSkill + "_sky", 1, 2, 0},
	}) {
		t.Fatalf("抬上限后两行上限应相同: %v", got)
	}
}

// TestTriggerSkillLearnGrantsForms 触发器授予连带学会形态行（非静默：各自一套学会簇；静默：只
// 落档）；重复授予不重复记档。
func TestTriggerSkillLearnGrantsForms(t *testing.T) {
	f := bookOrderFixture(t)
	st := &f.pl.roleState
	if len(skillVariantsOf(f.s.skillCatalog(), formFixtureSkill)) != 1 {
		t.Skipf("测试层的 %s 没有形态行", formFixtureSkill)
	}
	notes := int32(len(st.WuxueNotes))
	if !f.s.triggerSkillLearn(f.pl, formFixtureSkill, false) {
		t.Fatalf("应授予")
	}
	want := append(learnCluster(1, notes, formFixtureSkill), learnCluster(2, notes+1, formFixtureSkill+"_sky")...)
	assertOutline(t, learnOutline(t, f.take()), want)
	cap := st.Skills[0].MaxLevel
	if cap <= 1 || st.Skills[1].ConfigID != formFixtureSkill+"_sky" || st.Skills[1].Level != 1 || st.Skills[1].MaxLevel != cap {
		t.Fatalf("形态行应紧跟主招、层与上限同主招: %+v", st.Skills)
	}

	st.Skills = nil
	if !f.s.triggerSkillLearn(f.pl, formFixtureSkill, true) || len(st.Skills) != 2 {
		t.Fatalf("静默授予应只落档: %+v", st.Skills)
	}
	if got := f.take(); len(got) != 0 {
		t.Fatalf("静默授予不该发帧: %x", got)
	}
	// 已学过的再授：不重复记档、不发帧。
	if f.s.triggerSkillLearn(f.pl, formFixtureSkill, true) || len(st.Skills) != 2 || len(f.take()) != 0 {
		t.Fatalf("重复授予不应再记档、发帧: %+v", st.Skills)
	}
}

// TestSkillFormsFollowCultivate 普通内修升层：同一招在档的形态行跟到同一层、同一上限——形态行
// 帧排在本体新层行帧之后、升级通知簇之前（先 MaxLevel 行级增量、再行级增量）；平时结算只推
// 本体的进度（形态行不带进度）。帧序没有官服样本，照学书簇的「主招在前、形态行在后」排。
func TestSkillFormsFollowCultivate(t *testing.T) {
	f := formFixture(t)
	s, st := f.s, &f.pl.roleState
	level1 := danLevelFill(t, s, formFixtureSkill, 1)
	speed := curveSpeed(t, s, formFixtureSkill, 1)
	st.Skills = []rolestate.StarterSkill{
		{ConfigID: formFixtureSkill, Level: 1, MaxLevel: 13},
		{ConfigID: formFixtureSkill + "_sky", Level: 1, MaxLevel: 1}, // 存量档：形态行停在 1 层、上限还是学会时的
	}
	st.Faculty = 1_000_000
	s.dispatchCustom(f.pl, facultySelectMessage(formFixtureSkill, false))
	f.take()
	s.dispatchCustom(f.pl, customMsg(1006, customInt(11)))
	f.take()

	// 整分钟：只推本体的进度。
	st.FacultyLastAdvance = time.Now().Add(-time.Minute)
	s.facultyTick()
	wantOutline(t, f.take(), "P", "V")
	if st.Skills[0].Fill != int(speed) || st.Skills[1].Fill != 0 || st.Skills[1].Level != 1 {
		t.Fatalf("结算只推本体的进度（本体 +%d）、不动形态行: %+v", speed, st.Skills)
	}

	// 升级拍：本体 1 → 2，形态行跟上（上限 1 → 13）。
	st.Skills[0].Fill = level1 - 100
	st.FacultyLastAdvance = time.Now().Add(-time.Minute)
	s.facultyTick()
	got := f.take()
	out := facultyOutline(got)
	head := []string{"V", "P", "V", "V", "V"}
	tail := []string{"m1 1 '8006' '" + formFixtureSkill + "' 2", "m98 861", "m24 #8 40 'xl_level_up'", "P", "m191 13 0", "m191 23 0", "m191 14 0"}
	if len(out) < len(head)+len(tail) || strings.Join(out[:len(head)+len(tail)], " | ") != strings.Join(append(head, tail...), " | ") {
		t.Fatalf("升级拍帧序 = %s\n     want %s", strings.Join(out, " | "), strings.Join(append(head, tail...), " | "))
	}
	for _, o := range out[len(head)+len(tail):] {
		if o != "P" && o != "V" {
			t.Fatalf("升级拍尾部混入 %q: %s", o, strings.Join(out, " | "))
		}
	}
	if gotRows := gmSkillRows(st); !slices.Equal(gotRows, [][4]any{
		{formFixtureSkill, 2, 13, 0}, {formFixtureSkill + "_sky", 2, 13, 0},
	}) {
		t.Fatalf("升层后两行应同层同上限、进度归零: %v", gotRows)
	}
	// 形态行的两张：先 MaxLevel 行级增量（行 2 → 13）、再行级增量（层 1 → 2、进度归零）。
	if view, row, p := viewRowFrame(t, got[3]); view != uint32(entergen.ViewportSkill) || row != 2 || p["MaxLevel"] != 13 || len(p) != 1 {
		t.Fatalf("形态行应先发 MaxLevel=13: view=%d row=%d %v", view, row, p)
	}
	if view, row, p := viewRowFrame(t, got[4]); view != uint32(entergen.ViewportSkill) || row != 2 || p["Level"] != 2 || p["CurFillValue"] != 0 {
		t.Fatalf("形态行再发行级增量（层 1 → 2）: view=%d row=%d %v", view, row, p)
	}
}

// TestSkillFormsFollowInfuse 丹药灌注升层：形态行同样跟层，帧排在灌注升层拍的本体新层行帧之后。
func TestSkillFormsFollowInfuse(t *testing.T) {
	f := formFixture(t)
	s, st := f.s, &f.pl.roleState
	level1 := danLevelFill(t, s, formFixtureSkill, 1)
	st.Skills = []rolestate.StarterSkill{
		{ConfigID: formFixtureSkill, Level: 1, MaxLevel: 13},
		{ConfigID: formFixtureSkill + "_sky", Level: 1, MaxLevel: 13},
	}
	st.Faculty = 1_000_000
	st.FacultyName, st.FacultyState, st.FacultyStyle = formFixtureSkill, facultyStateNone, facultyStyleNormal
	before := st.Skills[1]
	if applied := s.facultyInfuse(f.pl, int64(level1), nil); applied != level1 {
		t.Fatalf("灌注 = %d，要 %d", applied, level1)
	}
	frames := f.take()
	out := facultyOutline(frames)
	want := "V | P | m1 1 '8043' '" + formFixtureSkill + "' " + fmt.Sprint(level1) +
		" | P | V | V | m1 1 '8006' '" + formFixtureSkill + "' 2 | m98 861 | m24 #8 40 'xl_level_up'"
	if len(out) < 9 || strings.Join(out[:9], " | ") != want {
		t.Fatalf("灌注升层拍帧序 = %s\n     want %s", strings.Join(out, " | "), want)
	}
	for _, o := range out[9:] {
		if o != "P" && o != "V" {
			t.Fatalf("升层拍尾部混入 %q: %s", o, strings.Join(out, " | "))
		}
	}
	if got := gmSkillRows(st); !slices.Equal(got, [][4]any{
		{formFixtureSkill, 2, 13, 0}, {formFixtureSkill + "_sky", 2, 13, 0},
	}) {
		t.Fatalf("升层后两行应同层同上限: %v", got)
	}
	form, err := formLevelUpFrame(st, 2, before)
	if err != nil {
		t.Fatal(err)
	}
	if !containsFrame(frames, form) {
		t.Fatalf("形态行应发行级增量（行 2）: want %x", form)
	}
}

// formLevelUpFrame 形态行升层行帧（行号 1 基）。
func formLevelUpFrame(st *rolestate.RoleState, row int, before rolestate.StarterSkill) ([]byte, error) {
	return entergen.SkillRowLevelUpFrame(*st, row, before, st.Skills[row-1])
}

// TestSkillFormsFollowFormLeads 直接修形态行升上去的：本体跟上来（同一招只抬不降，取其中最高
// 的层）；没有别的形态行在档时什么都不发。
func TestSkillFormsFollowFormLeads(t *testing.T) {
	f := formFixture(t)
	s, st := f.s, &f.pl.roleState
	st.Skills = []rolestate.StarterSkill{
		{ConfigID: formFixtureSkill, Level: 1, MaxLevel: 5},
		{ConfigID: formFixtureSkill + "_sky", Level: 3, MaxLevel: 5},
		{ConfigID: "CS_jh_cqgf02", Level: 1, MaxLevel: 5},
	}
	before := st.Skills[0]
	if changed := s.skillFormsFollow(f.pl, 1); changed != 1 {
		t.Fatalf("本体应跟上: changed=%d", changed)
	}
	if st.Skills[0].Level != 3 || st.Skills[1].Level != 3 || st.Skills[2].Level != 1 {
		t.Fatalf("同一招应同层、别的招不动: %+v", st.Skills)
	}
	form, err := formLevelUpFrame(st, 1, before)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.take(); len(got) != 1 || !containsFrame(got, form) {
		t.Fatalf("本体应只发一张行级增量: %x", got)
	}
	if changed := s.skillFormsFollow(f.pl, 0); changed != 0 || len(f.take()) != 0 {
		t.Fatalf("已同层不该再动: changed=%d", changed)
	}
	if changed := s.skillFormsFollow(f.pl, 2); changed != 0 || len(f.take()) != 0 {
		t.Fatalf("没有形态行在档的招不该发帧: changed=%d", changed)
	}
}

// TestSkillFormLoginPrepare 登录对齐存量档：本体在档的，形态行没学的补一行、学了的对到同一
// 层（取这一招里最高的，不超过形态行自己的逐级行数）、同一上限（以本体的为准——形态行上限
// 比本体高的压回来）；上一级不在档的形态行、不在目录的行不动；幂等；排不进玩家行段的不补。
func TestSkillFormLoginPrepare(t *testing.T) {
	f := formFixture(t)
	s, st := f.s, &f.pl.roleState
	if _, ok := hidePartnerOf(s.skillCatalog(), "CS_jh_tlq07"); !ok {
		t.Skip("测试层的 CS_jh_tlq07 没有伴生隐藏招")
	}
	st.Skills = []rolestate.StarterSkill{
		{ConfigID: formFixtureSkill, Level: 5, MaxLevel: 5},               // 空中形态没学：补 L5/M5
		{ConfigID: "CS_jh_tlq07", Level: 3, MaxLevel: 3},                  // 已学的隐藏招停在 1 层
		{ConfigID: "CS_jh_tlq07_hide", Level: 1, MaxLevel: 12, Fill: 300}, // → L3（进度归零）；上限高过本体，压回本体的 3
		{ConfigID: "CS_jh_hjdf04", Level: 12, MaxLevel: 12},               // 隐藏招逐级只有 1 行
		{ConfigID: "CS_jh_cqgf04_sky", Level: 2, MaxLevel: 3},             // 老档只学了形态行：它自己不动
		{ConfigID: "CS_not_in_catalog", Level: 1, MaxLevel: 20},           // 不在目录：不动
		{ConfigID: "CS_jh_cqgf04", Level: 1, MaxLevel: 0, Fill: 300},      // 本体比上面那行形态行低；老行没记上限
	}
	s.skillFormLoginPrepare(f.pl)
	want := [][4]any{
		{formFixtureSkill, 5, 5, 0}, {"CS_jh_tlq07", 3, 3, 0}, {"CS_jh_tlq07_hide", 3, 3, 0},
		{"CS_jh_hjdf04", 12, 12, 0}, {"CS_jh_cqgf04_sky", 2, 3, 0}, {"CS_not_in_catalog", 1, 20, 0},
		{"CS_jh_cqgf04", 2, 0, 0},            // 形态行比本体高：本体跟上；本体没记上限，不写
		{formFixtureSkill + "_sky", 5, 5, 0}, // 补在末尾
		{"CS_jh_hjdf04_hide", 1, 12, 0},      // 逐级只有 1 行：停在 L1，上限同本体
	}
	if got := gmSkillRows(st); !slices.Equal(got, want) {
		t.Fatalf("登录对齐 = %v\n     want %v", got, want)
	}
	s.skillFormLoginPrepare(f.pl)
	if got := gmSkillRows(st); !slices.Equal(got, want) {
		t.Fatalf("登录对齐应幂等: %v", got)
	}

	// 形态行比本体高（直接修形态行升上去的）：本体跟上到 4 层。
	st.Skills = []rolestate.StarterSkill{
		{ConfigID: formFixtureSkill, Level: 2, MaxLevel: 5}, {ConfigID: formFixtureSkill + "_sky", Level: 4, MaxLevel: 5},
	}
	s.skillFormLoginPrepare(f.pl)
	if st.Skills[0].Level != 4 || st.Skills[1].Level != 4 || st.Skills[0].MaxLevel != 5 {
		t.Fatalf("形态行比本体高时本体应跟上、上限不动: %+v", st.Skills)
	}

	// 跟上来的层高过本体自己的上限：本体的上限抬到层（行不能层高过上限），形态行跟本体的。
	st.Skills = []rolestate.StarterSkill{
		{ConfigID: formFixtureSkill, Level: 2, MaxLevel: 5}, {ConfigID: formFixtureSkill + "_sky", Level: 7, MaxLevel: 7},
	}
	s.skillFormLoginPrepare(f.pl)
	if st.Skills[0].Level != 7 || st.Skills[0].MaxLevel != 7 || st.Skills[1].Level != 7 || st.Skills[1].MaxLevel != 7 {
		t.Fatalf("层高过本体上限时本体上限应抬到层: %+v", st.Skills)
	}

	// 排不进玩家行段的不补：行 1..783，只有本体排第一的那一招的空中形态补进最后一行。
	st.Skills = make([]rolestate.StarterSkill, entergen.CardSkillViewBase-2)
	for i := range st.Skills {
		st.Skills[i] = rolestate.StarterSkill{ConfigID: fmt.Sprintf("CS_fill%03d", i), Level: 1, MaxLevel: 1}
	}
	st.Skills[0] = rolestate.StarterSkill{ConfigID: formFixtureSkill, Level: 2, MaxLevel: 5}
	st.Skills[1] = rolestate.StarterSkill{ConfigID: "CS_jh_cqgf04", Level: 2, MaxLevel: 5}
	s.skillFormLoginPrepare(f.pl)
	if len(st.Skills) != entergen.CardSkillViewBase-1 || st.Skills[len(st.Skills)-1].ConfigID != formFixtureSkill+"_sky" ||
		skillIndexOf(st, "CS_jh_cqgf04_sky") >= 0 {
		t.Fatalf("玩家行段只应再排进一行: %d 行 %+v", len(st.Skills), st.Skills[len(st.Skills)-1])
	}
}

// TestSkillFormsFollowFamilyMax 跟随的目标层取这一招在档各行里的最高者：刚升层的那一行另有
// 同招的行比它高（本体 1 → 2、空中形态早被直接修到 5），连它一起抬到最高的那一层；只发它的
// 一张行级增量（进度归零）。目标上限以本体的为准：比本体高的形态行不把上限带给别的行。
func TestSkillFormsFollowFamilyMax(t *testing.T) {
	f := formFixture(t)
	s, st := f.s, &f.pl.roleState
	if _, ok := hidePartnerOf(s.skillCatalog(), "CS_jh_tlq07"); !ok || len(skillVariantsOf(s.skillCatalog(), "CS_em_lbc03")) != 3 {
		t.Skip("测试层没有 CS_jh_tlq07_hide 或 CS_em_lbc03 的三个形态行")
	}
	st.Skills = []rolestate.StarterSkill{
		{ConfigID: formFixtureSkill, Level: 2, MaxLevel: 5, Fill: 300}, // 刚升到 2 层的本体
		{ConfigID: formFixtureSkill + "_sky", Level: 5, MaxLevel: 5},   // 直接修到 5 层的形态行
		{ConfigID: "CS_jh_tlq07_hide", Level: 1, MaxLevel: 5},          // 无关的行：不动
	}
	before := st.Skills[0]
	if changed := s.skillFormsFollow(f.pl, 0); changed != 1 {
		t.Fatalf("本体应抬到形态行的 5 层: changed=%d", changed)
	}
	if st.Skills[0].Level != 5 || st.Skills[0].Fill != 0 || st.Skills[2].Level != 1 {
		t.Fatalf("目标层应取这一招的最高者、进度归零、无关的行不动: %+v", st.Skills)
	}
	form, err := formLevelUpFrame(st, 1, before)
	if err != nil {
		t.Fatal(err)
	}
	got := f.take()
	if len(got) != 1 || !containsFrame(got, form) {
		t.Fatalf("本体应只发一张行级增量: %x", got)
	}
	if _, rowNo, p := viewRowFrame(t, got[0]); rowNo != 1 || p["Level"] != 5 || p["CurFillValue"] != 0 {
		t.Fatalf("本体的行级增量应带新层与归零的进度: row=%d %v", rowNo, p)
	}

	// 上限以本体的为准（在线只抬不降）：隐藏招的 12 不带给别的行——本体抬层时上限只抬到层
	// （行不能层高过上限），空中形态抬到本体的 3、不到 12；隐藏招自己的 12 不动。
	lbc := skillVariantsOf(s.skillCatalog(), "CS_em_lbc03")
	if min(lbc[0].Levels, lbc[1].Levels) < 5 {
		t.Skipf("测试层的 CS_em_lbc03 形态行逐级不足 5 行: %+v", lbc)
	}
	st.Skills = []rolestate.StarterSkill{
		{ConfigID: "CS_em_lbc03", Level: 2, MaxLevel: 3},
		{ConfigID: "CS_em_lbc03_hide", Level: 5, MaxLevel: 12},
		{ConfigID: "CS_em_lbc03_sky", Level: 1, MaxLevel: 1},
	}
	f.take()
	if changed := s.skillFormsFollow(f.pl, 0); changed != 2 {
		t.Fatalf("本体与空中形态应抬到隐藏招的 5 层: changed=%d", changed)
	}
	if head, hide, sky := st.Skills[0], st.Skills[1], st.Skills[2]; head.Level != 5 || head.MaxLevel != 5 ||
		sky.Level != 5 || sky.MaxLevel != 3 || hide.Level != 5 || hide.MaxLevel != 12 {
		t.Fatalf("上限应以本体的为准: %+v", st.Skills)
	}
}

// TestSkillFormsFollowShort 形态行逐级行数不够的（CS_jh_hjdf04_hide 只有 1 行）：本体升层后它
// 停在自己的最高层，不越过去（层号高过逐级行数时取定义会悄悄回落首行），只把上限抬上来。
func TestSkillFormsFollowShort(t *testing.T) {
	f := formFixture(t)
	s, st := f.s, &f.pl.roleState
	hide, ok := hidePartnerOf(s.skillCatalog(), "CS_jh_hjdf04")
	if !ok || hide.Levels != 1 {
		t.Skipf("测试层的 CS_jh_hjdf04 没有逐级 1 行的伴生隐藏招: ok=%v %+v", ok, hide)
	}
	st.Skills = []rolestate.StarterSkill{
		{ConfigID: "CS_jh_hjdf04", Level: 12, MaxLevel: 12},
		{ConfigID: hide.ID, Level: 1, MaxLevel: 1},
	}
	if changed := s.skillFormsFollow(f.pl, 0); changed != 0 {
		t.Fatalf("逐级只有 1 行的形态行不该动层: changed=%d", changed)
	}
	if row := st.Skills[1]; row.Level != 1 || row.MaxLevel != 12 {
		t.Fatalf("形态行应停在 L1、上限抬到本体的 12: %+v", row)
	}
	got := f.take()
	if len(got) != 1 {
		t.Fatalf("只该发一张 MaxLevel 行级增量: %x", got)
	}
	if _, rowNo, p := viewRowFrame(t, got[0]); rowNo != 2 || p["MaxLevel"] != 12 || len(p) != 1 {
		t.Fatalf("形态行应只发 MaxLevel=12: row=%d %v", rowNo, p)
	}
}

// TestBotProfileApplyForms 机器人建档：已学的形态行跟着主招改到同一层，上限对到主招（只抬
// 不降）；层往下改时形态行跟着降。（机器人整套套路落档，这里只看带形态的那一招。）
func TestBotProfileApplyForms(t *testing.T) {
	s := newNpcTestServer(t)
	profile := func(level int) *botProfile {
		p, err := s.botProfileOf(botConfig{taolu: "cs_wd_qfjf", level: level})
		if err != nil {
			t.Skipf("测试层没有清风剑法预设: %v", err)
		}
		for _, sk := range p.skills {
			if sk.id == formFixtureSkill {
				return p
			}
		}
		t.Skip("清风剑法预设里没有这一招")
		return nil
	}
	st := &rolestate.RoleState{Skills: []rolestate.StarterSkill{
		{ConfigID: formFixtureSkill, Level: 2, MaxLevel: 3},
		{ConfigID: formFixtureSkill + "_sky", Level: 1, MaxLevel: 1}, // 存量：形态行停在 1 层
	}}
	s.botProfileApply(profile(4), st)
	main, sky := st.Skills[skillIndexOf(st, formFixtureSkill)], st.Skills[skillIndexOf(st, formFixtureSkill+"_sky")]
	if main.Level != 4 || main.MaxLevel != 4 || sky.Level != 4 || sky.MaxLevel != 4 {
		t.Fatalf("形态行应跟到主招的层与上限: 主 %+v 形态 %+v", main, sky)
	}
	s.botProfileApply(profile(2), st)
	main, sky = st.Skills[skillIndexOf(st, formFixtureSkill)], st.Skills[skillIndexOf(st, formFixtureSkill+"_sky")]
	if main.Level != 2 || main.MaxLevel != 4 || sky.Level != 2 || sky.MaxLevel != 4 {
		t.Fatalf("主招降层时形态行跟着降、上限不降: 主 %+v 形态 %+v", main, sky)
	}

	// 逐级行数不够的形态行（CS_jh_hjdf04_hide 只有 1 行）：主招 12 层，它停在自己的最高层。
	hide, ok := hidePartnerOf(s.skillCatalog(), "CS_jh_hjdf04")
	if !ok || hide.Levels != 1 {
		t.Skipf("测试层的 CS_jh_hjdf04 没有逐级 1 行的伴生隐藏招: ok=%v %+v", ok, hide)
	}
	fresh := &rolestate.RoleState{}
	s.botProfileApply(&botProfile{skills: []botProfileSkill{{id: "CS_jh_hjdf04", level: 12, cap: 12}}}, fresh)
	if row := fresh.Skills[skillIndexOf(fresh, hide.ID)]; len(fresh.Skills) != 2 || row.Level != 1 || row.MaxLevel != 12 {
		t.Fatalf("逐级只有 1 行的形态行应停在 L1、上限同主招: %+v", fresh.Skills)
	}
}

// TestSkillFormLoginPrepareOnEnter 登录链路（旧档回灌 0x02 → 进场）里真的做了形态行对齐：存量档
// 本体 5 层、没有形态行的，进场前补上。
func TestSkillFormLoginPrepareOnEnter(t *testing.T) {
	s, pl, _, _ := newGmDebugFixture(t)
	if s.skillCatalog() == nil || len(skillVariantsOf(s.skillCatalog(), formFixtureSkill)) != 1 {
		t.Skipf("测试层的 %s 没有空中形态", formFixtureSkill)
	}
	state := pl.roleState
	state.Skills = []rolestate.StarterSkill{{ConfigID: formFixtureSkill, Level: 5, MaxLevel: 5}, {ConfigID: "CS_jh_cqgf01", Level: 1, MaxLevel: 3}}
	rst1, err := rolestate.MarshalRoleState(state)
	if err != nil {
		t.Fatal(err)
	}
	// 伪 0x02 回执 {client, serial, ok} + 尾段（空 para 宽串 + RST1），同 TestStoreLoadEnterZeroesArchiveSP。
	p := make([]byte, 12)
	binary.LittleEndian.PutUint32(p[0:], pl.Conn1)
	binary.LittleEndian.PutUint32(p[4:], pl.Conn2)
	binary.LittleEndian.PutUint32(p[8:], 1)
	p = append(p, 2, 0, 0, 0, 0, 0)
	p = binary.LittleEndian.AppendUint32(p, 0x31545352)
	p = binary.LittleEndian.AppendUint32(p, uint32(len(rst1)))
	p = append(p, rst1...)
	if !s.storeLoadEnter(0, p) {
		t.Fatal("storeLoadEnter rejected")
	}
	index := skillIndexOf(&pl.roleState, formFixtureSkill+"_sky")
	if index < 0 || pl.roleState.Skills[index].Level != 5 || pl.roleState.Skills[index].MaxLevel != 5 {
		t.Fatalf("进场前应补上形态行（层、上限同本体）: %+v", pl.roleState.Skills)
	}
}

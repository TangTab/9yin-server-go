package fssoloworld

// facultytarget_test.go 普通内修对招式 / 轻功（主修炼位的另外两类，facultytarget.go）：
// 选 → 开始 → 整分钟结算 → 升级拍的状态落点与帧序，与内功书同一套状态机，行帧各走
// 各的视图（招式 [View40,行]、轻功 [View46,行]）。此前这三处只认内功书行：招式在主
// 修炼位时开始被拒「无可修炼书」，轻功面板的选择帧被静默。
//
// 帧序是照书拍的同构推定（官服只有内功书的内修样本，完整引导-女 t=545..916）。
// 层需求 / 速度取真数据根的 wuxuelevelinfo.ini（仓内 .rep 层；缺表跳过）：
// CS_jh_cqgf01 1 层 19950 / 2 层 39850，QG_JH_06_001（穿云纵）1 层 79600 / 2 层 159200。

import (
	"encoding/binary"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

const facultyFixtureQingGong = "QG_JH_06_001" // 穿云纵：五层被动，段号 600101＋层−1，Consumedec＝层

// curveSpeed 曲线表某层的普通内修速度（没有这一行跳过）。
func curveSpeed(t *testing.T, s *Server, configID string, level int32) int32 {
	t.Helper()
	speed, ok := s.neiGongCatalogOf().LevelSpeed(configID, level)
	if !ok || speed <= 0 {
		t.Skipf("曲线表没有 %s %d 层的速度", configID, level)
	}
	return speed
}

// viewRowFrame 视图行属性帧的 view / row 与数值属性。
func viewRowFrame(t *testing.T, frame []byte) (view, row uint32, props map[string]float64) {
	t.Helper()
	if len(frame) < 12 || frame[0] != 0x10 || frame[1] != 1 {
		t.Fatalf("不是视图行属性帧：%x", frame[:min(len(frame), 12)])
	}
	return binary.LittleEndian.Uint32(frame[2:]), binary.LittleEndian.Uint32(frame[6:]), facultyProps(frame)
}

// assertCappedOutline 招式 / 轻功的升级拍（照书拍同构）：[视图行 层顶值] [玩家进度面]
// [视图行 新层] → m1 8006 → m98 861 → m24 xl_level_up → P 停修 → m191 13/23/14；其后只
// 允许跟玩家 / 视图属性帧（招式的技能行参数差分、轻功的高阶池）。返回（层顶值行帧、
// 新层行帧、停修资源批）。
func assertCappedOutline(t *testing.T, got [][]byte, configID string, newLevel int32, maxed bool) (top, fresh, stop []byte) {
	t.Helper()
	out := facultyOutline(got)
	head := []string{"V", "P", "V"}
	tail := []string{"m1 1 '8006' '" + configID + "' " + strconv.Itoa(int(newLevel)), "m98 861", "m24 #8 40 'xl_level_up'", "P",
		"m191 13 0", "m191 23 0", "m191 14 " + map[bool]string{true: "1", false: "0"}[maxed]}
	if len(out) < len(head)+len(tail) {
		t.Fatalf("升级拍帧数 %d: %s", len(out), strings.Join(out, " | "))
	}
	if joined := strings.Join(out[:len(head)+len(tail)], " | "); joined != strings.Join(append(append([]string{}, head...), tail...), " | ") {
		t.Fatalf("升级拍帧序 = %s\n     want %s", joined, strings.Join(append(append([]string{}, head...), tail...), " | "))
	}
	for _, o := range out[len(head)+len(tail):] {
		if o != "P" && o != "V" {
			t.Fatalf("升级拍尾部混入 %q: %s", o, strings.Join(out, " | "))
		}
	}
	return got[0], got[2], got[len(head)+len(tail)-4]
}

// TestFacultySkillNormalCultivate 招式的普通内修全链：选招式 → 开始（FillSpeed＝曲线
// 表速度，m1 8044 报正在冲的层）→ 整分钟结算（修为与进度等额，[View40,行] 增量）→
// 到层顶的升级拍（层顶值 → 升一层、余量丢弃 → 新层技能行帧 → 通知簇 → 停修、
// m191 13/23/14）→ 点「继续修炼」从新一层起步；满层 / 曲线缺层的不受理开始与演武。
// 演武本身见 TestFacultyActSkill。
func TestFacultySkillNormalCultivate(t *testing.T) {
	f := newItemUseFixture(t)
	s, st := f.s, &f.pl.roleState
	// 技能行数据面（本层进度 / 层需求 / VarPropNo）在技能目录首次装载时登记——线上是
	// 登录建 View40 之前；夹具的存档行自带 MaxLevel，不预热就全程不装载，行帧只剩存档列。
	if s.skillCatalog() == nil {
		t.Skip("技能目录缺席")
	}
	level1 := danLevelFill(t, s, danFixtureSkill, 1)
	level2 := danLevelFill(t, s, danFixtureSkill, 2)
	speed := curveSpeed(t, s, danFixtureSkill, 1)
	danSkill(st, 1, 5)
	st.Faculty = 1_000_000

	// 选招式：停修资源批 → m191 13/23 → [View40,行] CurFillValue → 资源批（FacultyName
	// ＋进度面，层需求取曲线）→ m191 1。
	s.dispatchCustom(f.pl, facultySelectMessage(danFixtureSkill, false))
	got := f.take()
	wantOutline(t, got, "P", "m191 13 0", "m191 23 0", "V", "P", "m191 1 0")
	if view, row, p := viewRowFrame(t, got[3]); view != uint32(entergen.ViewportSkill) || row != 1 || p["CurFillValue"] != 0 {
		t.Fatalf("选招式行帧 view=%d row=%d props=%v，要 View40 行 1 CurFillValue=0", view, row, p)
	}
	if p := facultyProps(got[4]); p["CurLevel"] != 1 || p["TotalFillValue"] != float64(level1) || p["FillSpeed"] != 0 || p["FacultyState"] != 0 {
		t.Fatalf("选招式资源批 = %v，要 CurLevel=1 TotalFillValue=%d FillSpeed=0 State=0", p, level1)
	}

	// 开始：此前被拒「无可修炼书」；现在与书同拍。
	s.dispatchCustom(f.pl, customMsg(1006, customInt(11)))
	wantOutline(t, f.take(), "m191 13 0", "m191 23 0", "P",
		"m1 1 '8044' '"+danFixtureSkill+"' 2", "m191 12 0")
	if st.FacultyState != facultyStateConvert || st.FacultyStyle != facultyStyleNormal || st.FacultyFillSpeed != speed {
		t.Fatalf("begin 状态落点: state=%d style=%d speed=%d，要 2/1/%d", st.FacultyState, st.FacultyStyle, st.FacultyFillSpeed, speed)
	}

	// 整分钟：修为与招式进度等额；资源批 → [View40,行] 增量。
	st.FacultyLastAdvance = time.Now().Add(-time.Minute)
	s.facultyTick()
	got = f.take()
	wantOutline(t, got, "P", "V")
	if st.Skills[0].Fill != int(speed) || st.Faculty != 1_000_000-speed {
		t.Fatalf("一分钟结算: fill=%d faculty=%d，要 %d/%d", st.Skills[0].Fill, st.Faculty, speed, 1_000_000-speed)
	}
	if p := facultyProps(got[0]); p["CurFillValue"] != float64(speed) || p["TotalFillValue"] != float64(level1) || p["FillSpeed"] != float64(speed) {
		t.Fatalf("结算资源批 = %v", p)
	}
	if view, row, p := viewRowFrame(t, got[1]); view != uint32(entergen.ViewportSkill) || row != 1 || p["CurFillValue"] != float64(speed) {
		t.Fatalf("结算行帧 view=%d row=%d props=%v", view, row, p)
	}

	// 升级拍：本层只差 100 → 这一拍 172 进度到层顶，余量 72 丢弃，升 2 层后停修。
	st.Skills[0].Fill = level1 - 100
	facultyBefore := st.Faculty
	st.FacultyLastAdvance = time.Now().Add(-time.Minute)
	s.facultyTick()
	top, fresh, stop := assertCappedOutline(t, f.take(), danFixtureSkill, 2, false)
	if st.Skills[0].Level != 2 || st.Skills[0].Fill != 0 || st.Faculty != facultyBefore-speed {
		t.Fatalf("升级拍技能态: %+v faculty=%d（修为 −%d）", st.Skills[0], st.Faculty, speed)
	}
	if st.FacultyState != facultyStateNone || st.FacultyFillSpeed != 0 {
		t.Fatalf("升级后应停修: state=%d speed=%d", st.FacultyState, st.FacultyFillSpeed)
	}
	if _, _, p := viewRowFrame(t, top); p["CurFillValue"] != float64(level1-100+int(speed)) {
		t.Fatalf("层顶值技能行帧 = %v，要 CurFillValue=%d（差 100 到层顶，这一拍 +%d，溢出 72）", p, level1-100+int(speed), speed)
	}
	if p := facultyProps(fresh); p["CurFillValue"] != 0 || p["Level"] != 2 || p["TotalFillValue"] != float64(level2) {
		t.Fatalf("新层技能行帧 = %v，要 CurFillValue=0 Level=2 TotalFillValue=%d（新层行定义跟层走）\n帧 = % x", p, level2, fresh)
	}
	if p := facultyProps(stop); p["CurLevel"] != 2 || p["CurFillValue"] != 0 || p["TotalFillValue"] != float64(level2) ||
		p["FacultyState"] != 0 || p["FillSpeed"] != 0 || p["Faculty"] != float64(st.Faculty) {
		t.Fatalf("停修资源批 = %v", p)
	}

	// 继续修炼：从 2 层起步，m1 8044 报 3；速度取 2 层的曲线行。
	s.dispatchCustom(f.pl, customMsg(1006, customInt(11)))
	wantOutline(t, f.take(), "m191 13 0", "m191 23 0", "P",
		"m1 1 '8044' '"+danFixtureSkill+"' 3", "m191 12 0")
	if st.FacultyFillSpeed != curveSpeed(t, s, danFixtureSkill, 2) {
		t.Fatalf("2 层速度 = %d", st.FacultyFillSpeed)
	}
	// 停。
	s.dispatchCustom(f.pl, customMsg(1006, customInt(12)))
	wantOutline(t, f.take(), "P", "m191 13 0", "m191 23 0")

	// 满层的招式不受理开始（内功书同款）。
	st.Skills[0].Level = 5
	s.dispatchCustom(f.pl, customMsg(1006, customInt(11)))
	if got := f.take(); len(got) != 0 || st.FacultyState != facultyStateNone {
		t.Fatalf("满层招式不应开始内修: frames=%d state=%d", len(got), st.FacultyState)
	}

	// 曲线缺这一层、存档也没记层需求的招式：选得进主修炼位（面板所需显示 0），但没有
	// 「本层所需」进度无处可去——不受理开始、不改状态。
	st.Skills[0] = rolestate.StarterSkill{ConfigID: "CS_curveless", ItemType: 1005, Level: 1, MaxLevel: 5}
	s.dispatchCustom(f.pl, facultySelectMessage("CS_curveless", false))
	wantOutline(t, f.take(), "P", "m191 13 0", "m191 23 0", "V", "P", "m191 1 0")
	s.dispatchCustom(f.pl, customMsg(1006, customInt(11)))
	if got := f.take(); len(got) != 0 || st.FacultyState != facultyStateNone {
		t.Fatalf("曲线缺这一层的招式不应开始内修: frames=%d state=%d", len(got), st.FacultyState)
	}
	// 同理不受理演武开始（演武的层顶判定要「本层所需」）。
	s.dispatchCustom(f.pl, customMsg(1006, customInt(21)))
	if got := f.take(); len(got) != 0 || st.FacultyState != facultyStateNone {
		t.Fatalf("曲线缺这一层的招式不应开始演武: frames=%d state=%d", len(got), st.FacultyState)
	}
}

// TestFacultyQingGongNormalCultivate 轻功的普通内修全链：选轻功（此前被当别页流量静默）
// → 开始 → 整分钟结算（[View46,行] 增量）→ 升级拍（新层轻功行帧带 Level / VarPropNo /
// Consumedec）→ 丹药灌注也落轻功位；满层的不受理开始。存档：层进 QingGongLevel、本层
// 进度进 QingGongFill，往返不丢。
func TestFacultyQingGongNormalCultivate(t *testing.T) {
	f := newItemUseFixture(t)
	s, st := f.s, &f.pl.roleState
	if s.qingGongCatalogOf() == nil {
		t.Skip("轻功目录缺席")
	}
	skill, ok := qingGongCatalogSet.Skill(facultyFixtureQingGong)
	if !ok || skill.MaxLevel < 3 {
		t.Skipf("轻功目录里没有 %s", facultyFixtureQingGong)
	}
	level1 := danLevelFill(t, s, facultyFixtureQingGong, 1)
	level2 := danLevelFill(t, s, facultyFixtureQingGong, 2)
	speed := curveSpeed(t, s, facultyFixtureQingGong, 1)
	st.QingGongSkills = []string{facultyFixtureQingGong}
	st.Faculty = 1_000_000

	// 没学的轻功不进主修炼位。
	s.dispatchCustom(f.pl, facultySelectMessage("QG_JH_03_001", false))
	if got := f.take(); len(got) != 0 || st.FacultyName != "" {
		t.Fatalf("没学的轻功不应受理: frames=%d name=%q", len(got), st.FacultyName)
	}
	// 学了但目录不认的实例同样不受理（层 / 上限无从取）。
	st.QingGongSkills = []string{"QG_unknown"}
	s.dispatchCustom(f.pl, facultySelectMessage("QG_unknown", false))
	if got := f.take(); len(got) != 0 || st.FacultyName != "" {
		t.Fatalf("目录不认的轻功不应受理: frames=%d name=%q", len(got), st.FacultyName)
	}
	st.QingGongSkills = []string{facultyFixtureQingGong}

	// 选轻功：照选书拍；行帧是 [View46,行 1]，带本层所需。
	s.dispatchCustom(f.pl, facultySelectMessage(facultyFixtureQingGong, false))
	got := f.take()
	wantOutline(t, got, "P", "m191 13 0", "m191 23 0", "V", "P", "m191 1 0")
	if view, row, p := viewRowFrame(t, got[3]); view != uint32(entergen.ViewportQingGong) || row != 1 ||
		p["CurFillValue"] != 0 || p["TotalFillValue"] != float64(level1) {
		t.Fatalf("选轻功行帧 view=%d row=%d props=%v，要 View46 行 1 CurFillValue=0 TotalFillValue=%d", view, row, p, level1)
	}
	if p := facultyProps(got[4]); p["CurLevel"] != float64(skill.Level) || p["TotalFillValue"] != float64(level1) || p["FacultyState"] != 0 {
		t.Fatalf("选轻功资源批 = %v，要 CurLevel=%d TotalFillValue=%d State=0", p, skill.Level, level1)
	}

	// 开始。
	s.dispatchCustom(f.pl, customMsg(1006, customInt(11)))
	wantOutline(t, f.take(), "m191 13 0", "m191 23 0", "P",
		"m1 1 '8044' '"+facultyFixtureQingGong+"' "+strconv.Itoa(int(skill.Level+1)), "m191 12 0")
	if st.FacultyState != facultyStateConvert || st.FacultyStyle != facultyStyleNormal || st.FacultyFillSpeed != speed {
		t.Fatalf("begin 状态落点: state=%d style=%d speed=%d", st.FacultyState, st.FacultyStyle, st.FacultyFillSpeed)
	}

	// 整分钟：修为与轻功进度等额；资源批 → [View46,行] 增量。
	st.FacultyLastAdvance = time.Now().Add(-time.Minute)
	s.facultyTick()
	got = f.take()
	wantOutline(t, got, "P", "V")
	if st.QingGongFill[facultyFixtureQingGong] != speed || st.Faculty != 1_000_000-speed {
		t.Fatalf("一分钟结算: fill=%d faculty=%d", st.QingGongFill[facultyFixtureQingGong], st.Faculty)
	}
	if view, _, p := viewRowFrame(t, got[1]); view != uint32(entergen.ViewportQingGong) || p["CurFillValue"] != float64(speed) {
		t.Fatalf("结算行帧 view=%d props=%v", view, p)
	}

	// 升级拍：层顶值 → 升一层（存档层记下来、进度归零）→ 新层轻功行帧（层 / 段号 /
	// Consumedec 跟新层走）→ 通知簇 → 停修 → 高阶池。
	st.QingGongFill[facultyFixtureQingGong] = int32(level1 - 100)
	st.FacultyLastAdvance = time.Now().Add(-time.Minute)
	s.facultyTick()
	top, fresh, stop := assertCappedOutline(t, f.take(), facultyFixtureQingGong, skill.Level+1, false)
	if st.QingGongLevel[facultyFixtureQingGong] != skill.Level+1 || st.QingGongFill[facultyFixtureQingGong] != 0 ||
		st.Faculty != 1_000_000-2*speed || st.FacultyState != facultyStateNone {
		t.Fatalf("升级拍轻功态: level=%d fill=%d faculty=%d state=%d", st.QingGongLevel[facultyFixtureQingGong],
			st.QingGongFill[facultyFixtureQingGong], st.Faculty, st.FacultyState)
	}
	if _, _, p := viewRowFrame(t, top); p["CurFillValue"] != float64(level1-100+int(speed)) || p["TotalFillValue"] != float64(level1) {
		t.Fatalf("层顶值轻功行帧 = %v，要 CurFillValue=%d TotalFillValue=%d", p, level1-100+int(speed), level1)
	}
	next, _ := qingGongRowInfoOf(facultyFixtureQingGong, skill.Level+1)
	if _, _, p := viewRowFrame(t, fresh); p["Level"] != float64(skill.Level+1) || p["VarPropNo"] != float64(next.VarPropNo) ||
		p["Consumedec"] != float64(next.ConsumeDec) || p["CurFillValue"] != 0 || p["TotalFillValue"] != float64(level2) {
		t.Fatalf("新层轻功行帧 = %v，要 Level=%d VarPropNo=%d Consumedec=%d CurFillValue=0 TotalFillValue=%d",
			p, skill.Level+1, next.VarPropNo, next.ConsumeDec, level2)
	}
	if p := facultyProps(stop); p["CurLevel"] != float64(skill.Level+1) || p["CurFillValue"] != 0 ||
		p["TotalFillValue"] != float64(level2) || p["FacultyState"] != 0 {
		t.Fatalf("停修资源批 = %v", p)
	}

	// 丹药灌注（PropName=CurFillValue 落主修炼位）：轻功位同样生效。
	if applied := s.facultyInfuse(f.pl, 500, nil); applied != 500 {
		t.Fatalf("轻功位灌注 = %d，要 500", applied)
	}
	got = f.take()
	if st.QingGongFill[facultyFixtureQingGong] != 500 {
		t.Fatalf("灌注后进度 = %d", st.QingGongFill[facultyFixtureQingGong])
	}
	wantOutline(t, got[:3], "V", "P", "m1 1 '8043' '"+facultyFixtureQingGong+"' 500")

	// 存档往返：层与本层进度都在。
	js, err := rolestate.MarshalRoleState(*st)
	if err != nil {
		t.Fatal(err)
	}
	back, err := rolestate.UnmarshalRoleState(js)
	if err != nil || back.QingGongLevel[facultyFixtureQingGong] != skill.Level+1 || back.QingGongFill[facultyFixtureQingGong] != 500 {
		t.Fatalf("存档往返: err=%v level=%d fill=%d", err, back.QingGongLevel[facultyFixtureQingGong], back.QingGongFill[facultyFixtureQingGong])
	}

	// 满层的轻功不受理开始（选还是可以选，面板显示满层）。
	st.QingGongLevel[facultyFixtureQingGong] = skill.MaxLevel
	s.dispatchCustom(f.pl, customMsg(1006, customInt(11)))
	if got := f.take(); len(got) != 0 || st.FacultyState != facultyStateNone {
		t.Fatalf("满层轻功不应开始内修: frames=%d state=%d", len(got), st.FacultyState)
	}
	if target, ok := s.facultyTargetOf(st); !ok || target.kind != facultyKindQingGong || target.maxLevel != int(skill.MaxLevel) {
		t.Fatalf("满层轻功的修炼面 = %+v ok=%v", target, ok)
	}
}

// assertInfuseLevelUp 丹药灌满升层这一拍的帧序（招式 / 轻功同形）：行级增量（灌到层顶）
// → 玩家进度面 → m1 8043 → 资源批（facultyInfuseStop：在修中的这时 State 已是 0）→ 新层
// 行帧 → m1 8006 → m98 861 → m24 → 收尾（converting 时 m191 13/23 → 14，满层 14 第二值
// 1；空闲没有）；其后只允许跟玩家 / 视图属性帧（技能行参数差分、轻功高阶池）。
func assertInfuseLevelUp(t *testing.T, got [][]byte, configID string, newLevel, applied int, converting, maxed bool) {
	t.Helper()
	want := []string{"V", "P", "m1 1 '8043' '" + configID + "' " + strconv.Itoa(applied), "P",
		"V", "m1 1 '8006' '" + configID + "' " + strconv.Itoa(newLevel), "m98 861", "m24 #8 40 'xl_level_up'"}
	if converting {
		want = append(want, "m191 13 0", "m191 23 0", "m191 14 "+map[bool]string{true: "1", false: "0"}[maxed])
	}
	out := facultyOutline(got)
	if len(out) < len(want) {
		t.Fatalf("升层拍帧数 %d: %s", len(out), strings.Join(out, " | "))
	}
	if joined := strings.Join(out[:len(want)], " | "); joined != strings.Join(want, " | ") {
		t.Fatalf("升层拍帧序 = %s\n     want %s", joined, strings.Join(want, " | "))
	}
	for _, o := range out[len(want):] {
		if o != "P" && o != "V" {
			t.Fatalf("升层拍尾部混入 %q: %s", o, strings.Join(out, " | "))
		}
	}
}

// TestFacultyInfuseLevelUpClose 丹药灌满升层的收尾按灌注时的修炼态（内功书 / 招式 / 轻功
// 同一规则，facultyInfuseStop / facultyInfuseClose）：空闲只升层、不弹窗；普通内修中停修，
// 升级通知簇之后 m191 13/23 → m191 14 弹「继续修炼 / 更换武功」，升到满层 14 第二值＝1。
// 2026-12-06 真机（线路抓取 49433）：招式 / 轻功在修中吃丹连升几层都不弹框——这两条
// 灌注路径原来没有收尾，只有内功书那条有。
func TestFacultyInfuseLevelUpClose(t *testing.T) {
	f := newItemUseFixture(t)
	s, st := f.s, &f.pl.roleState
	if s.skillCatalog() == nil {
		t.Skip("技能目录缺席")
	}
	if s.qingGongCatalogOf() == nil {
		t.Skip("轻功目录缺席")
	}
	qg, ok := qingGongCatalogSet.Skill(facultyFixtureQingGong)
	if !ok || qg.MaxLevel < 3 {
		t.Skipf("轻功目录里没有 %s", facultyFixtureQingGong)
	}
	skillLevel1 := danLevelFill(t, s, danFixtureSkill, 1)
	qgLevel1 := danLevelFill(t, s, facultyFixtureQingGong, int32(qg.Level))
	qgTopLevel := danLevelFill(t, s, facultyFixtureQingGong, qg.MaxLevel-1)
	st.Faculty = 1_000_000

	// 招式：空闲 → 只升层；普通内修中 → 停修、弹框；升到满层 → 14 第二值 1。
	for _, c := range []struct {
		state, style int32
		maxLevel     int
		converting   bool
	}{{facultyStateNone, facultyStyleNormal, 5, false}, {facultyStateConvert, facultyStyleNormal, 5, true},
		{facultyStateConvert, facultyStyleNormal, 2, true}} {
		danSkill(st, 1, c.maxLevel)
		st.FacultyName, st.FacultyState, st.FacultyStyle = danFixtureSkill, c.state, c.style
		st.FacultyFillSpeed = 172
		if applied := s.facultyInfuse(f.pl, int64(skillLevel1), nil); applied != skillLevel1 {
			t.Fatalf("招式灌注 = %d，要 %d", applied, skillLevel1)
		}
		assertInfuseLevelUp(t, f.take(), danFixtureSkill, 2, skillLevel1, c.converting, c.maxLevel == 2)
		if st.Skills[0].Level != 2 || st.Skills[0].Fill != 0 || st.FacultyState != facultyStateNone {
			t.Fatalf("招式升层后: %+v state=%d", st.Skills[0], st.FacultyState)
		}
	}

	// 轻功：同一规则。
	for _, c := range []struct {
		level      int32
		converting bool
		maxed      bool
	}{{int32(qg.Level), false, false}, {int32(qg.Level), true, false}, {qg.MaxLevel - 1, true, true}} {
		st.Skills = nil
		st.QingGongSkills = []string{facultyFixtureQingGong}
		st.QingGongLevel, st.QingGongFill = map[string]int32{facultyFixtureQingGong: c.level}, nil
		st.FacultyName, st.FacultyState = facultyFixtureQingGong, facultyStateNone
		st.FacultyStyle = facultyStyleNormal
		if c.converting {
			st.FacultyState = facultyStateConvert
		}
		applied := qgLevel1
		if c.maxed {
			applied = qgTopLevel
		}
		if got := s.facultyInfuse(f.pl, int64(applied), nil); got != applied {
			t.Fatalf("轻功灌注 = %d，要 %d", got, applied)
		}
		assertInfuseLevelUp(t, f.take(), facultyFixtureQingGong, int(c.level)+1, applied, c.converting, c.maxed)
		if st.QingGongLevel[facultyFixtureQingGong] != c.level+1 || st.QingGongFill[facultyFixtureQingGong] != 0 ||
			st.FacultyState != facultyStateNone {
			t.Fatalf("轻功升层后: level=%d fill=%d state=%d", st.QingGongLevel[facultyFixtureQingGong],
				st.QingGongFill[facultyFixtureQingGong], st.FacultyState)
		}
	}
}

// assertActLevelUp 演武「升到层顶的那张卡」的帧序（招式 / 轻功与内功书同形，照官服内功书
// 样本 895.670 的同构推定）：碎银 → 已耗 → 修为（首段）→ 层顶值行帧 → 进度面（仍在演武）→
// 新层行帧 → m1 8006 → m98 861 → m24 → 停演武（State=0/Style=0）→ 退姿态（LogicState=0）→
// 余量（满层没有这一段：修为帧 → 行帧 → 进度面）→ m1 8043 → m1 8046 → m191 24 收益 →
// m191 13/23（不弹「继续修炼」窗）→（满层）m191 14 1；其后只跟玩家 / 视图属性帧（招式的
// 技能行参数差分、轻功的高阶池）。返回帧，下标按上面的序取用。
func assertActLevelUp(t *testing.T, got [][]byte, configID string, newLevel, gain, fee int, maxed bool) [][]byte {
	t.Helper()
	want := []string{"P", "P", "P", "V", "P", "V",
		"m1 1 '8006' '" + configID + "' " + strconv.Itoa(newLevel), "m98 861", "m24 #8 40 'xl_level_up'", "P", "P"}
	if !maxed {
		want = append(want, "P", "V", "P")
	}
	want = append(want, "m1 1 '8043' '"+configID+"' "+strconv.Itoa(gain), "m1 1 '8046' "+strconv.Itoa(fee),
		"m191 24 "+strconv.Itoa(gain), "m191 13 0", "m191 23 0")
	if maxed {
		want = append(want, "m191 14 1")
	}
	out := facultyOutline(got)
	if len(out) < len(want) {
		t.Fatalf("演武升级拍帧数 %d: %s", len(out), strings.Join(out, " | "))
	}
	if joined := strings.Join(out[:len(want)], " | "); joined != strings.Join(want, " | ") {
		t.Fatalf("演武升级拍帧序 = %s\n     want %s", joined, strings.Join(want, " | "))
	}
	for _, o := range out[len(want):] {
		if o != "P" && o != "V" {
			t.Fatalf("演武升级拍尾部混入 %q: %s", o, strings.Join(out, " | "))
		}
	}
	if p := facultyProps(got[4]); p["FacultyState"] != 2 || p["FacultyStyle"] != 2 {
		t.Fatalf("层顶值进度面 = %v，要仍在演武（State=2 Style=2）", p)
	}
	if p := facultyProps(got[9]); p["FacultyState"] != 0 || p["FacultyStyle"] != 0 || p["CurLevel"] != float64(newLevel) {
		t.Fatalf("停演武资源批 = %v，要 State=0 Style=0 CurLevel=%d", p, newLevel)
	}
	if p := facultyProps(got[10]); p["LogicState"] != 0 || len(p) != 1 {
		t.Fatalf("退姿态帧 = %v，要单属性 LogicState=0", p)
	}
	return got
}

// savedRoleState 一份存档（captureRoleSaves 收的 0x04 载荷）里的角色态：0xA0 头后是
// TLV（tag u32 / len u32），tag 3＝RST1 json（roles.go buildSaveStore）。
func savedRoleState(t *testing.T, payload []byte) rolestate.RoleState {
	t.Helper()
	for at := 0xA0; at+8 <= len(payload); {
		tag := binary.LittleEndian.Uint32(payload[at:])
		size := int(binary.LittleEndian.Uint32(payload[at+4:]))
		at += 8
		if at+size > len(payload) {
			break
		}
		if tag == 3 {
			st, err := rolestate.UnmarshalRoleState(string(payload[at : at+size]))
			if err != nil {
				t.Fatalf("存档 RST1 解不开: %v", err)
			}
			return st
		}
		at += size
	}
	t.Fatal("存档载荷里没有 RST1（tag 3）")
	return rolestate.RoleState{}
}

// lastSavedRoleState 到此刻为止恰好存了 want 份档（演武每次选卡结算后存一份；开始
// 不存），返回最后一份里的角色态。
func lastSavedRoleState(t *testing.T, saves *[][]byte, want int) rolestate.RoleState {
	t.Helper()
	if len(*saves) != want {
		t.Fatalf("存档份数 = %d，要 %d", len(*saves), want)
	}
	if want == 0 {
		return rolestate.RoleState{}
	}
	return savedRoleState(t, (*saves)[want-1])
}

// TestFacultyActSkill 招式演武（与内功书同一套，2026-12-06）：C2S 21 开始照书拍 → 选卡按
// 演武表（CS_jh_cqgf01 1 层卡面 30/110/330、价格比 11；夹具真数据根的行）→ 行帧是
// [View40,行] → 升到层顶那张卡：升级簇 → 停演武 → 余量进新层 → m191 13/23（不弹「继续
// 修炼」窗）；升到满层余量丢弃、m191 14 第二值 1，满层不再受理开始。帧序是照内功书官服
// 样本的同构推定（本服口径）。
func TestFacultyActSkill(t *testing.T) {
	f := newItemUseFixture(t)
	s, st := f.s, &f.pl.roleState
	if s.skillCatalog() == nil {
		t.Skip("技能目录缺席")
	}
	level1 := danLevelFill(t, s, danFixtureSkill, 1)
	level2 := danLevelFill(t, s, danFixtureSkill, 2)
	row1, ok := s.neiGongCatalogOf().ActFacultyRow(danFixtureSkill, 1)
	if !ok || row1.Base == [3]int32{} {
		t.Skipf("演武表没有 %s", danFixtureSkill)
	}
	danSkill(st, 1, 5)
	st.FacultyName, st.Money, st.Faculty = danFixtureSkill, 1_000_000, 10_000_000
	fixActRoll(t, 1)
	fixActRatio(t, actRatioDefault)
	saves := captureRoleSaves(t)

	// 开始：照书拍——State=0/Style=0 → m191 13/23 → State=2/Style=2 → LogicState=108 →
	// m191 22（客户端开演武窗）→ 日额度。开始不存档。
	s.dispatchCustom(f.pl, customMsg(1006, customInt(21)))
	wantOutline(t, f.take(), "P", "m191 13 0", "m191 23 0", "P", "P", "m191 22 0", "P", "P", "P", "P", "P")
	if st.FacultyState != facultyStateConvert || st.FacultyStyle != facultyStyleAct {
		t.Fatalf("演武未开始: state=%d style=%d", st.FacultyState, st.FacultyStyle)
	}
	lastSavedRoleState(t, saves, 0)

	// 第一张卡：费用＝价格比×卡面值、收益＝卡面值×随机倍率（钉 1）、修为等额扣；结算后存档。
	payCard(s, f.pl, 0, 1)
	got := f.take()
	wantOutline(t, got, "P", "P", "P", "V", "P",
		"m1 1 '8043' '"+danFixtureSkill+"' "+strconv.Itoa(int(row1.Base[0])),
		"m1 1 '8046' "+strconv.Itoa(int(row1.PriceRatio)*int(row1.Base[0])),
		"m191 24 "+strconv.Itoa(int(row1.Base[0])))
	if view, rowNum, p := viewRowFrame(t, got[3]); view != uint32(entergen.ViewportSkill) || rowNum != 1 ||
		p["CurFillValue"] != float64(row1.Base[0]) {
		t.Fatalf("选卡行帧 view=%d row=%d props=%v，要 View40 行 1 CurFillValue=%d", view, rowNum, p, row1.Base[0])
	}
	if st.Money != 1_000_000-int64(row1.PriceRatio)*int64(row1.Base[0]) || st.Faculty != int32(10_000_000)-row1.Base[0] ||
		st.Skills[0].Fill != int(row1.Base[0]) {
		t.Fatalf("选卡落点: money=%d faculty=%d fill=%+v", st.Money, st.Faculty, st.Skills[0])
	}
	if saved := lastSavedRoleState(t, saves, 1); saved.Skills[0].Fill != int(row1.Base[0]) || saved.Money != st.Money {
		t.Fatalf("第一张卡后的存档 = %+v money=%d", saved.Skills[0], saved.Money)
	}

	// 升到层顶那张卡：差 100 到层顶，第三张卡 → 100 升层、余量进 2 层；停演武、不弹框。
	st.Skills[0].Fill = level1 - 100
	gain, fee := int(row1.Base[2]), int(row1.PriceRatio)*int(row1.Base[2])
	payCard(s, f.pl, 2, 1)
	got = assertActLevelUp(t, f.take(), danFixtureSkill, 2, gain, fee, false)
	if p := facultyProps(got[11]); p["Faculty"] != float64(10_000_000-int(row1.Base[0])-gain) || len(p) != 1 {
		t.Fatalf("余量修为帧 = %v，要单属性 %d", p, 10_000_000-int(row1.Base[0])-gain)
	}
	// 新层的层数 / 所需 / 档位在升层行帧里（1 层 VarPropNo 88001 → 2 层 88002；升层前的快照
	// 对了才不带 ItemType 这种没变的列）；余量那一帧只推进度。
	if _, _, p := viewRowFrame(t, got[5]); p["Level"] != 2 || p["TotalFillValue"] != float64(level2) || p["VarPropNo"] != 88002 {
		t.Fatalf("升层行帧 = %v，要 Level=2 TotalFillValue=%d VarPropNo=88002", p, level2)
	}
	if _, has := facultyProps(got[5])["ItemType"]; has {
		t.Fatalf("升层行帧不该带没变的列: %v", facultyProps(got[5]))
	}
	if _, _, p := viewRowFrame(t, got[12]); p["CurFillValue"] != float64(gain-100) {
		t.Fatalf("余量行帧 = %v，要 CurFillValue=%d", p, gain-100)
	}
	if st.Skills[0].Level != 2 || st.Skills[0].Fill != gain-100 || st.FacultyState != facultyStateNone ||
		st.FacultyStyle != facultyStyleNone {
		t.Fatalf("升级拍招式态: %+v state=%d style=%d", st.Skills[0], st.FacultyState, st.FacultyStyle)
	}
	if saved := lastSavedRoleState(t, saves, 2); saved.Skills[0].Level != 2 || saved.Skills[0].Fill != gain-100 ||
		saved.FacultyName != danFixtureSkill {
		t.Fatalf("升级拍后的存档 = %+v facultyName=%q", saved.Skills[0], saved.FacultyName)
	}

	// 升到满层：余量丢弃、m191 14 第二值 1；满层不再受理演武。
	danSkill(st, 1, 2)
	st.Skills[0].Fill = level1 - 100
	s.dispatchCustom(f.pl, customMsg(1006, customInt(21)))
	f.take()
	payCard(s, f.pl, 2, 1)
	assertActLevelUp(t, f.take(), danFixtureSkill, 2, gain, fee, true)
	if st.Skills[0].Level != 2 || st.Skills[0].Fill != 0 {
		t.Fatalf("满层升级拍招式态: %+v", st.Skills[0])
	}
	if saved := lastSavedRoleState(t, saves, 3); saved.Skills[0].Level != 2 || saved.Skills[0].Fill != 0 ||
		saved.FacultyState != facultyStateNone {
		t.Fatalf("满层升级拍后的存档 = %+v state=%d", saved.Skills[0], saved.FacultyState)
	}
	s.dispatchCustom(f.pl, customMsg(1006, customInt(21)))
	if got := f.take(); len(got) != 0 || st.FacultyState != facultyStateNone {
		t.Fatalf("满层招式不应开始演武: frames=%d state=%d", len(got), st.FacultyState)
	}
}

// TestFacultyActQingGong 轻功演武：与内功书 / 招式同一套，行帧是 [View46,行]。演武表
// QG_JH_06_001（穿云纵）四行（1～4 层卡面 140/440/1320 … 580/1760/5300），正好是 1～4 层
// 演武升到 5 层（满层）。
func TestFacultyActQingGong(t *testing.T) {
	f := newItemUseFixture(t)
	s, st := f.s, &f.pl.roleState
	if s.qingGongCatalogOf() == nil {
		t.Skip("轻功目录缺席")
	}
	qg, ok := qingGongCatalogSet.Skill(facultyFixtureQingGong)
	if !ok || qg.MaxLevel != 5 || qg.Level != 1 {
		t.Skipf("轻功目录里没有 %s 或层数不是 1→5", facultyFixtureQingGong)
	}
	row1, ok := s.neiGongCatalogOf().ActFacultyRow(facultyFixtureQingGong, 1)
	if !ok || row1.Base == [3]int32{} {
		t.Skipf("演武表没有 %s", facultyFixtureQingGong)
	}
	level1 := danLevelFill(t, s, facultyFixtureQingGong, 1)
	level2 := danLevelFill(t, s, facultyFixtureQingGong, 2)
	level4 := danLevelFill(t, s, facultyFixtureQingGong, 4)
	row4, ok := s.neiGongCatalogOf().ActFacultyRow(facultyFixtureQingGong, 4)
	if !ok || row4.Base == [3]int32{} {
		t.Skipf("演武表没有 %s 4 层", facultyFixtureQingGong)
	}
	st.QingGongSkills = []string{facultyFixtureQingGong}
	st.FacultyName, st.Money, st.Faculty = facultyFixtureQingGong, 10_000_000, 1_000_000_000
	fixActRoll(t, 1)
	fixActRatio(t, actRatioDefault)
	saves := captureRoleSaves(t)

	// 开始：照书拍。
	s.dispatchCustom(f.pl, customMsg(1006, customInt(21)))
	wantOutline(t, f.take(), "P", "m191 13 0", "m191 23 0", "P", "P", "m191 22 0", "P", "P", "P", "P", "P")
	lastSavedRoleState(t, saves, 0)

	// 选第一张卡：行帧是 [View46,行 1]；结算后存档。
	payCard(s, f.pl, 0, 1)
	got := f.take()
	wantOutline(t, got, "P", "P", "P", "V", "P",
		"m1 1 '8043' '"+facultyFixtureQingGong+"' "+strconv.Itoa(int(row1.Base[0])),
		"m1 1 '8046' "+strconv.Itoa(int(row1.PriceRatio)*int(row1.Base[0])),
		"m191 24 "+strconv.Itoa(int(row1.Base[0])))
	if view, rowNum, p := viewRowFrame(t, got[3]); view != uint32(entergen.ViewportQingGong) || rowNum != 1 ||
		p["CurFillValue"] != float64(row1.Base[0]) || p["TotalFillValue"] != float64(level1) {
		t.Fatalf("选卡行帧 view=%d row=%d props=%v，要 View46 行 1 CurFillValue=%d TotalFillValue=%d",
			view, rowNum, p, row1.Base[0], level1)
	}
	if st.QingGongFill[facultyFixtureQingGong] != row1.Base[0] || st.Money != 10_000_000-int64(row1.PriceRatio)*int64(row1.Base[0]) {
		t.Fatalf("选卡落点: fill=%d money=%d", st.QingGongFill[facultyFixtureQingGong], st.Money)
	}
	if saved := lastSavedRoleState(t, saves, 1); saved.QingGongFill[facultyFixtureQingGong] != row1.Base[0] ||
		saved.FacultyName != facultyFixtureQingGong {
		t.Fatalf("第一张卡后的存档: fill=%d facultyName=%q", saved.QingGongFill[facultyFixtureQingGong], saved.FacultyName)
	}

	// 升到层顶那张卡：差 100 到层顶，第三张卡 → 升 2 层、余量进新层；新层行帧带新层的段号。
	st.QingGongFill[facultyFixtureQingGong] = int32(level1 - 100)
	gain, fee := int(row1.Base[2]), int(row1.PriceRatio)*int(row1.Base[2])
	payCard(s, f.pl, 2, 1)
	got = assertActLevelUp(t, f.take(), facultyFixtureQingGong, 2, gain, fee, false)
	next, _ := qingGongRowInfoOf(facultyFixtureQingGong, 2)
	// 新层的层数 / 段号在升层行帧里（列集恰好五列——升层前的快照对了才是这五列）；余量那一帧
	// 推进度与新层所需。
	if _, _, p := viewRowFrame(t, got[5]); len(p) != 5 || p["Level"] != 2 || p["VarPropNo"] != float64(next.VarPropNo) ||
		p["Consumedec"] != float64(next.ConsumeDec) || p["CurFillValue"] != 0 || p["TotalFillValue"] != float64(level2) {
		t.Fatalf("升层行帧 = %v，要恰五列 Level=2 VarPropNo=%d Consumedec=%d CurFillValue=0 TotalFillValue=%d",
			p, next.VarPropNo, next.ConsumeDec, level2)
	}
	if _, _, p := viewRowFrame(t, got[12]); p["CurFillValue"] != float64(gain-100) || p["TotalFillValue"] != float64(level2) {
		t.Fatalf("余量行帧 = %v，要 CurFillValue=%d 与 2 层所需", p, gain-100)
	}
	if st.QingGongLevel[facultyFixtureQingGong] != 2 || st.QingGongFill[facultyFixtureQingGong] != int32(gain-100) ||
		st.FacultyState != facultyStateNone {
		t.Fatalf("升级拍轻功态: level=%d fill=%d state=%d", st.QingGongLevel[facultyFixtureQingGong],
			st.QingGongFill[facultyFixtureQingGong], st.FacultyState)
	}
	if saved := lastSavedRoleState(t, saves, 2); saved.QingGongLevel[facultyFixtureQingGong] != 2 ||
		saved.QingGongFill[facultyFixtureQingGong] != int32(gain-100) {
		t.Fatalf("升级拍后的存档: level=%d fill=%d", saved.QingGongLevel[facultyFixtureQingGong],
			saved.QingGongFill[facultyFixtureQingGong])
	}

	// 4 层（表最后一行）升到满层 5：余量丢弃、m191 14 1；满层不再受理演武。
	st.QingGongLevel[facultyFixtureQingGong], st.QingGongFill[facultyFixtureQingGong] = 4, int32(level4-100)
	s.dispatchCustom(f.pl, customMsg(1006, customInt(21)))
	f.take()
	payCard(s, f.pl, 2, 1)
	assertActLevelUp(t, f.take(), facultyFixtureQingGong, 5, int(row4.Base[2]), int(row4.PriceRatio)*int(row4.Base[2]), true)
	if st.QingGongLevel[facultyFixtureQingGong] != 5 || st.QingGongFill[facultyFixtureQingGong] != 0 {
		t.Fatalf("满层升级拍轻功态: level=%d fill=%d", st.QingGongLevel[facultyFixtureQingGong],
			st.QingGongFill[facultyFixtureQingGong])
	}
	if saved := lastSavedRoleState(t, saves, 3); saved.QingGongLevel[facultyFixtureQingGong] != 5 ||
		saved.FacultyState != facultyStateNone {
		t.Fatalf("满层升级拍后的存档: level=%d state=%d", saved.QingGongLevel[facultyFixtureQingGong], saved.FacultyState)
	}
	s.dispatchCustom(f.pl, customMsg(1006, customInt(21)))
	if got := f.take(); len(got) != 0 || st.FacultyState != facultyStateNone {
		t.Fatalf("满层轻功不应开始演武: frames=%d state=%d", len(got), st.FacultyState)
	}
}

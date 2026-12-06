package fssoloworld

// itempropmodify_test.go 属性修改包道具走物品脚本（itempropmodify.go /
// facultyskill.go / luacultivation.go）：路由、修为丹 / 易筋丹 / 凤血丹 / 汇气丹
// 四族的使用链、主修炼位选招式、灌满升层、读条期间失效作废、使用条件的
// 「当前修炼武学类型」门槛。
//
// 夹具：真实物品目录里挑四族的代表件（构建产物缺席即跳过），临时脚本根落仓内
// 三份脚本（testdata/lua/item/propmodify）原样。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/condrule"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/itemdata"
	"github.com/lizhanyin/9yin-server-go/internal/jingmai"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// 四族代表件（部署根 tool_item.ini 实查）。
const (
	danFacultyItem    = "additem_0011"              // 修为丹 5 万（雪莲果；百年雪莲果礼包里装的就是它）
	danFillItem       = "faculty_event_fc_02_limit" // 混元易筋丹 1 万，不带使用条件
	danFillReadItem   = "faculty_ysng_dm_fc_001"    // 混元易筋丹【达摩派】100 万，读条 60 秒
	danFengxueItem    = "item_fxd_lzy_001"          // 凤血丹 1 万，使用条件 115988（当前修炼＝招式）
	danZhenQiItem     = "zhenqi_match_002_15d"      // 汇气丹 5 万（IsRelateValue=0：不消耗真气上限）
	danZiLingItem     = "zhenqi_activity_001"       // 紫灵丹 1 万（IsRelateValue=1：会消耗当日真气额度）
	danZengJiaItem    = "zd_zq_001"                 // 增加 2w 真气丹（位缺、文案「会消耗当日真气额度」——脚本里的例外）
	danFixtureSkill   = "CS_jh_cqgf01"              // 锁定冲锋技：曲线表 1 层 19950 / 2 层 39850
	danFixtureNeiGong = "ng_jh_001"                 // 曲线表 1 层 750 / 2 层 1650
)

// danItem 目录里的一件丹药：分类页与属性修改包。产物缺席 / 目录里没有 / 不带包即跳过。
func danItem(t *testing.T, s *Server, configID string) (page int, propName string, propValue int) {
	t.Helper()
	cat := s.itemCatalogOf()
	if cat == nil || !cat.FromXML() {
		t.Skip("物品构建产物缺席（go run ./tools/datagen item）")
	}
	def, ok := cat.Definition(configID)
	if !ok {
		t.Skipf("目录里没有 %s", configID)
	}
	pack, ok := def.PropModify()
	if !ok || pack.PropValue <= 0 {
		t.Skipf("%s 不带属性修改包（或值为 0）", configID)
	}
	entry, _ := cat.Lookup(configID)
	page = entry.ViewID
	if page < 1 || page > 4 {
		page = 1
	}
	return page, pack.PropName, pack.PropValue
}

// writeDanLuaRoot 临时脚本根：define ＋ 仓内三份属性修改包脚本原样。
func writeDanLuaRoot(t *testing.T) string {
	t.Helper()
	files := map[string]string{"define": "TYPE_PLAYER = 2\nTIPSTYPE_SYSTEMNO = 1\n"}
	for _, name := range []string{"faculty", "curfillvalue", "addzhenqi"} {
		body, err := os.ReadFile(filepath.Join("..", "..", "testdata", "lua", "item", "propmodify", name+".lua"))
		if err != nil {
			t.Fatal(err)
		}
		files["item/propmodify/"+name] = string(body)
	}
	return writeLuaRoot(t, files)
}

// facultySelectMessage C2S 1006/1 选修炼武学；ext＝true 带第 4 参（团练位 1＝设）。
func facultySelectMessage(configID string, ext bool) entergen.CustomInbound {
	values := []entergen.CustomInboundValue{
		{Type: 2, Int32: clientCustomFaculty}, {Type: 2, Int32: facultySubConvertReady}, {Type: 6, Text: configID},
	}
	if ext {
		values = append(values, entergen.CustomInboundValue{Type: 5, Float64: 1})
	}
	return entergen.CustomInbound{Values: values}
}

// danSkill 夹具玩家学了一招。
func danSkill(st *rolestate.RoleState, level, maxLevel int) {
	st.Skills = []rolestate.StarterSkill{{ConfigID: danFixtureSkill, ItemType: 1005, Level: level, MaxLevel: maxLevel}}
}

// bagAmount 背包只有一行时的件数（不是恰好一行 -1）。
func bagAmount(st *rolestate.RoleState) int {
	if len(st.BagItems) != 1 {
		return -1
	}
	return st.BagItems[0].Amount
}

// danLevelFill 曲线表某层的修炼度需求（没有这一层跳过）。
func danLevelFill(t *testing.T, s *Server, configID string, level int32) int {
	t.Helper()
	fill, ok := s.neiGongCatalogOf().LevelFill(configID, level)
	if !ok || fill <= 0 {
		t.Skipf("曲线表没有 %s %d 层", configID, level)
	}
	return int(fill)
}

func defInt(s *Server, configID, key string) int {
	def, ok := s.itemCatalogOf().Definition(configID)
	if !ok {
		return -1
	}
	return def.Int(key)
}

// 路由：四族各归各的脚本键。
func TestPropModifyItemRoute(t *testing.T) {
	f := newItemUseFixture(t)
	writeDanLuaRoot(t)
	cases := []struct{ id, key string }{
		{danFacultyItem, "item/propmodify/faculty"},
		{danFillItem, "item/propmodify/curfillvalue"},
		{danFengxueItem, "item/propmodify/curfillvalue"},
		{danZhenQiItem, "item/propmodify/addzhenqi"},
	}
	for _, c := range cases {
		def, ok := f.s.itemCatalogOf().Definition(c.id)
		if !ok {
			t.Skipf("目录里没有 %s", c.id)
		}
		if got := f.s.luaItemKey(def); got != c.key {
			t.Errorf("%s 路由到 %q，要 %q", c.id, got, c.key)
		}
	}
}

// 脚本根里没有那份脚本的 PropName 不路由（照旧没有效果面）。
func TestPropModifyItemRouteNeedsScript(t *testing.T) {
	f := newItemUseFixture(t)
	writeLuaRoot(t, map[string]string{"define": "TYPE_PLAYER = 2\n", "item/propmodify/faculty": "function on_use() return 0 end"})
	for _, id := range []string{danFillItem, danZhenQiItem} {
		def, ok := f.s.itemCatalogOf().Definition(id)
		if !ok {
			t.Skipf("目录里没有 %s", id)
		}
		if got := f.s.luaItemKey(def); got != "" {
			t.Errorf("脚本根没有脚本时 %s 不该路由：%q", id, got)
		}
	}
	if def, ok := f.s.itemCatalogOf().Definition(danFacultyItem); ok {
		if got := f.s.luaItemKey(def); got != "item/propmodify/faculty" {
			t.Errorf("%s 应路由到修为脚本：%q", danFacultyItem, got)
		}
	}
}

// 修为丹：修为 +PropValue、「获得修为 N 点」提示、扣 1 件。
func TestPropModifyFacultyItemUse(t *testing.T) {
	f := newItemUseFixture(t)
	writeDanLuaRoot(t)
	page, prop, value := danItem(t, f.s, danFacultyItem)
	if prop != "Faculty" {
		t.Fatalf("%s 的 PropName = %q，要 Faculty", danFacultyItem, prop)
	}
	f.pl.roleState.Faculty = 100
	lines := useLuaItem(t, f, danFacultyItem, page, 2)
	if got := int(f.pl.roleState.Faculty); got != 100+value {
		t.Fatalf("修为 = %d，要 %d（帧 %v）", got, 100+value, lines)
	}
	if want := fmt.Sprintf("m1(i:1,s:1012,i:%d)", value); !hasLinePrefix(lines, want) {
		t.Fatalf("没有「获得修为 N 点」提示 %s：%v", want, lines)
	}
	if got := bagAmount(&f.pl.roleState); got != 1 {
		t.Fatalf("应扣 1 件余 1，得 %d", got)
	}
}

// 易筋丹 → 当前修炼招式：选招式前拒（「请先选择需要修炼的武学」）不扣件；选招式后
// 灌注，灌满升一层、进度归零，新层重新累计。
func TestPropModifyCurFillItemSkillUse(t *testing.T) {
	f := newItemUseFixture(t)
	writeDanLuaRoot(t)
	s, st := f.s, &f.pl.roleState
	level1 := danLevelFill(t, s, danFixtureSkill, 1)
	level2 := danLevelFill(t, s, danFixtureSkill, 2)
	page, prop, value := danItem(t, s, danFillItem)
	if prop != "CurFillValue" || value >= level1 || value*2 < level1 {
		t.Skipf("%s：PropName=%s 值=%d，与夹具层需求 %d 配不上（要 值 < 层需求 ≤ 2×值）", danFillItem, prop, value, level1)
	}
	danSkill(st, 1, 5)

	// 没选招式：提示、不读条、不扣件。
	lines := useLuaItem(t, f, danFillItem, page, 3)
	if len(lines) != 1 || !hasLinePrefix(lines, "m1(i:1,s:8013)") {
		t.Fatalf("没选修炼武学应只回一句提示：%v", lines)
	}
	if got := bagAmount(st); got != 3 {
		t.Fatalf("不该扣件，余 %d", got)
	}

	// 选招式（3 值）：FacultyName 记招式，行级增量带 CurFillValue。
	f.take()
	s.dispatchCustom(f.pl, facultySelectMessage(danFixtureSkill, false))
	if st.FacultyName != danFixtureSkill || s.facultyTargetKind(st) != 2 {
		t.Fatalf("主修炼位 = %q kind=%d，要 %s/2", st.FacultyName, s.facultyTargetKind(st), danFixtureSkill)
	}
	lines = describeFrames(t, f.take(), time.Now())
	if !hasLinePrefix(lines, "CurFillValue=0") || !hasLinePrefix(lines, "m191(i:1,i:0)") {
		t.Fatalf("选招式应答要带行级增量与 m191 1：%v", lines)
	}
	// 团练位（第 4 参）不动主修炼位。
	st.FacultyName = danFixtureNeiGong
	s.dispatchCustom(f.pl, facultySelectMessage(danFixtureSkill, true))
	if st.FacultyName != danFixtureNeiGong {
		t.Fatalf("团练位上行不该改主修炼位：%q", st.FacultyName)
	}
	// 没学的招式：静默。
	s.dispatchCustom(f.pl, facultySelectMessage("CS_jh_nosuch", false))
	if st.FacultyName != danFixtureNeiGong {
		t.Fatalf("没学的招式不该进主修炼位：%q", st.FacultyName)
	}
	f.take()
	st.FacultyName = danFixtureSkill

	// 第一次：灌 1 万（不足层顶）。
	lines = useLuaItem(t, f, danFillItem, page, 3)
	if st.Skills[0].Fill != value || st.Skills[0].Level != 1 {
		t.Fatalf("第一次灌注后 = L%d/%d，要 L1/%d", st.Skills[0].Level, st.Skills[0].Fill, value)
	}
	if want := fmt.Sprintf("m1(i:1,s:8043,s:%s,i:%d)", danFixtureSkill, value); !hasLinePrefix(lines, want) {
		t.Fatalf("没有「获得 N 点修为转化」提示 %s：%v", want, lines)
	}
	// 第二次：灌到层顶（只灌差额）→ 升一层、进度归零。
	lines = useLuaItem(t, f, danFillItem, page, 2)
	if st.Skills[0].Level != 2 || st.Skills[0].Fill != 0 {
		t.Fatalf("灌满应升层归零，得 L%d/%d", st.Skills[0].Level, st.Skills[0].Fill)
	}
	if want := fmt.Sprintf("m1(i:1,s:8043,s:%s,i:%d)", danFixtureSkill, level1-value); !hasLinePrefix(lines, want) {
		t.Fatalf("第二次应只灌差额 %s：%v", want, lines)
	}
	if want := "m1(i:1,s:8006,s:" + danFixtureSkill + ",i:2)"; !hasLinePrefix(lines, want) {
		t.Fatalf("没有「成功修炼到 2 层」提示 %s：%v", want, lines)
	}
	if want := fmt.Sprintf("TotalFillValue=%d", level2); !hasLinePrefix(lines, want) {
		t.Fatalf("升层后行帧应带新层需求 %s：%v", want, lines)
	}
	// 升层行帧要带新层行定义里变了的列（夹具招式 1 层 VarPropNo 88001 / 2 层 88002，
	// 内息消耗 3 → 5）——只推层数的话客户端这一行停在旧层的档。
	for _, want := range []string{"Level=2", "VarPropNo=88002", "AConsumeMP=5", "CurFillValue=0"} {
		if !hasLinePrefix(lines, want) {
			t.Fatalf("升层行帧应带 %s：%v", want, lines)
		}
	}
	if hasLinePrefix(lines, "VarPropNo=88001") {
		t.Fatalf("不该再推旧层的档：%v", lines)
	}
	// 第三次：新层从头累计；背包里最后一件用掉。
	useLuaItem(t, f, danFillItem, page, 1)
	if st.Skills[0].Fill != value || len(st.BagItems) != 0 {
		t.Fatalf("新层应重新累计：L%d/%d 余行 %d", st.Skills[0].Level, st.Skills[0].Fill, len(st.BagItems))
	}
	// 到修炼上限后：拒（「武学已升至当前可修炼的最大阶层」）不扣件。
	st.Skills[0].Level = 5
	lines = useLuaItem(t, f, danFillItem, page, 1)
	if len(lines) != 1 || !hasLinePrefix(lines, "m1(i:1,s:8014)") {
		t.Fatalf("已到修炼上限应只回 8014：%v", lines)
	}
	if got := bagAmount(st); got != 1 {
		t.Fatalf("不该扣件，余 %d", got)
	}
}

// 易筋丹（不带使用条件）对内功书同样生效：只灌到层顶、升一层走内修升级簇；收尾按
// 灌注时的修炼态——空闲不弹「继续修炼 / 更换武功」（m191 14），普通内修照内修升级拍
// （m191 13/23 → 14，满层 14 的第二值＝1），演武照演武升级拍（13/23、退出演武姿态，
// 14 只在满层时发）。
func TestPropModifyCurFillItemBookUse(t *testing.T) {
	f := newItemUseFixture(t)
	writeDanLuaRoot(t)
	s, st := f.s, &f.pl.roleState
	level1 := danLevelFill(t, s, danFixtureNeiGong, 1)
	page, prop, value := danItem(t, s, danFillItem)
	if prop != "CurFillValue" || value < level1 {
		t.Skipf("%s：值 %d 不够灌满 %d 的 1 层", danFillItem, value, level1)
	}
	run := func(state, style int32, maxLevel int) []string {
		t.Helper()
		st.NeiGong = []rolestate.NeiGongBook{{ConfigID: danFixtureNeiGong, StaticData: 0, ItemType: 1100, Level: 1, MaxLevel: maxLevel, Total: level1, MaxPower: 100}}
		st.FacultyName, st.FacultyState, st.FacultyStyle = danFixtureNeiGong, state, style
		return useLuaItem(t, f, danFillItem, page, 1)
	}
	lines := run(facultyStateNone, facultyStyleNone, 3)
	if st.NeiGong[0].Level != 2 || st.NeiGong[0].Fill != 0 {
		t.Fatalf("灌满应升层归零，得 L%d/%d", st.NeiGong[0].Level, st.NeiGong[0].Fill)
	}
	if want := fmt.Sprintf("m1(i:1,s:8043,s:%s,i:%d)", danFixtureNeiGong, level1); !hasLinePrefix(lines, want) {
		t.Fatalf("应只灌到层顶 %s：%v", want, lines)
	}
	if want := "m1(i:1,s:8006,s:" + danFixtureNeiGong + ",i:2)"; !hasLinePrefix(lines, want) {
		t.Fatalf("没有升层提示 %s：%v", want, lines)
	}
	if hasLinePrefix(lines, "m191(i:14,") {
		t.Fatalf("空闲时灌满不该弹「继续修炼 / 更换武功」：%v", lines)
	}
	if len(st.BagItems) != 0 {
		t.Fatalf("应扣掉最后一件，余 %d 行", len(st.BagItems))
	}
	// 普通内修中灌满：停修，弹「继续修炼 / 更换武功」。
	lines = run(facultyStateConvert, facultyStyleNormal, 3)
	if !hasLinePrefix(lines, "m191(i:14,i:0)") || !hasLinePrefix(lines, "m191(i:13,i:0)") {
		t.Fatalf("普通内修中灌满应弹「继续修炼 / 更换武功」：%v", lines)
	}
	if st.FacultyState != facultyStateNone {
		t.Fatalf("升层后应停修：state=%d", st.FacultyState)
	}
	lines = run(facultyStateConvert, facultyStyleNormal, 2)
	if !hasLinePrefix(lines, "m191(i:14,i:1)") {
		t.Fatalf("普通内修中灌满升到满层：m191 14 第二值应为 1：%v", lines)
	}
	// 演武中灌满：退演武、不弹窗；升到满层才弹（第二值 1）。
	lines = run(facultyStateConvert, facultyStyleAct, 3)
	if !hasLinePrefix(lines, "m191(i:13,i:0)") || hasLinePrefix(lines, "m191(i:14,") {
		t.Fatalf("演武中灌满应收演武窗、不弹「继续修炼」：%v", lines)
	}
	lines = run(facultyStateConvert, facultyStyleAct, 2)
	if !hasLinePrefix(lines, "m191(i:14,i:1)") {
		t.Fatalf("演武中灌满升到满层应弹（第二值 1）：%v", lines)
	}
}

// 存档层 0 的招式（老档）按 1 层显示：灌满应升到 2 层，不是 1 层。
func TestPropModifyCurFillItemLegacyLevelZero(t *testing.T) {
	f := newItemUseFixture(t)
	writeDanLuaRoot(t)
	s, st := f.s, &f.pl.roleState
	level1 := danLevelFill(t, s, danFixtureSkill, 1)
	page, prop, value := danItem(t, s, danFillItem)
	if prop != "CurFillValue" || value <= 0 || value >= level1 {
		t.Skipf("%s：PropName=%s 值=%d，与夹具层需求 %d 配不上", danFillItem, prop, value, level1)
	}
	danSkill(st, 0, 5)
	st.Skills[0].Fill = level1 - value/2 // 差半瓶到层顶
	st.FacultyName = danFixtureSkill
	useLuaItem(t, f, danFillItem, page, 1)
	if st.Skills[0].Level != 2 || st.Skills[0].Fill != 0 {
		t.Fatalf("层 0 灌满应升到 2 层，得 L%d/%d", st.Skills[0].Level, st.Skills[0].Fill)
	}
}

// 凤血丹的使用条件「当前修炼武学类型＝招式」：主修炼位是内功书时拒（1223）不扣件，
// 是招式时受理。
func TestPropModifyCurFillItemSkillOnlyGate(t *testing.T) {
	f := newItemUseFixture(t)
	writeDanLuaRoot(t)
	s, st := f.s, &f.pl.roleState
	if s.equipCatalogOf(); condEvalCached == nil {
		t.Skip("条件表缺席（share/rule/condition.ini）")
	}
	if got := s.facultyKindRequired(115988); got != 2 {
		t.Skipf("条件表里 115988 求不出「类型＝招式」（得 %d）", got)
	}
	page, prop, value := danItem(t, s, danFengxueItem)
	if prop != "CurFillValue" || defInt(s, danFengxueItem, "UseCondition") != 115988 {
		t.Fatalf("%s：PropName=%s UseCondition=%d", danFengxueItem, prop, defInt(s, danFengxueItem, "UseCondition"))
	}
	danLevelFill(t, s, danFixtureSkill, 1)
	st.NeiGong = []rolestate.NeiGongBook{{ConfigID: danFixtureNeiGong, StaticData: 0, ItemType: 1100, Level: 1, MaxLevel: 3, Total: 750}}
	st.FacultyName = danFixtureNeiGong
	lines := useLuaItem(t, f, danFengxueItem, page, 2)
	if len(lines) != 1 || !hasLinePrefix(lines, "m1(i:1,s:1223)") {
		t.Fatalf("修炼内功时用凤血丹应只回 1223：%v", lines)
	}
	if st.NeiGong[0].Fill != 0 || bagAmount(st) != 2 {
		t.Fatalf("拒收不该灌注 / 扣件：fill=%d 余 %d", st.NeiGong[0].Fill, bagAmount(st))
	}
	// 没选修炼武学：门槛放行到脚本，脚本回「请先选择」。
	st.FacultyName = ""
	lines = useLuaItem(t, f, danFengxueItem, page, 2)
	if len(lines) != 1 || !hasLinePrefix(lines, "m1(i:1,s:8013)") {
		t.Fatalf("没选修炼武学应回 8013：%v", lines)
	}
	// 主修炼位是招式：受理。
	danSkill(st, 1, 5)
	st.FacultyName = danFixtureSkill
	useLuaItem(t, f, danFengxueItem, page, 2)
	if st.Skills[0].Fill != value || bagAmount(st) != 1 {
		t.Fatalf("修炼招式时凤血丹应灌注：L%d/%d 余 %d", st.Skills[0].Level, st.Skills[0].Fill, bagAmount(st))
	}
}

// 读条的易筋丹：读条结束时按那一刻的状态复核——读条期间招式到了修炼上限 → 脚本
// can_use 回「已到修炼上限」、整次作废（不扣件、不发效果帧、不起冷却）；读条期间
// 主修炼位撤了 → 「请先选择需要修炼的武学」；状态没变 → 照常灌注、扣件。
func TestPropModifyCurFillItemReadBarVoid(t *testing.T) {
	f := newItemUseFixture(t)
	writeDanLuaRoot(t)
	s, st := f.s, &f.pl.roleState
	page, prop, _ := danItem(t, s, danFillReadItem)
	if prop != "CurFillValue" {
		t.Fatalf("%s 的 PropName = %q", danFillReadItem, prop)
	}
	def, _ := s.itemCatalogOf().Definition(danFillReadItem)
	funcPack, _ := def.FuncPack()
	if funcPack.PrepareTimeMS <= 0 {
		t.Skipf("%s 不带读条", danFillReadItem)
	}
	danLevelFill(t, s, danFixtureSkill, 1)
	danSkill(st, 1, 2)
	st.FacultyName = danFixtureSkill
	// 起一次读条，读条期间按 mutate 改状态，读条结束返回这一段的帧。
	read := func(mutate func()) []string {
		t.Helper()
		st.BagItems = []rolestate.BagItem{{Slot: 5, ConfigID: danFillReadItem, ViewID: page, Amount: 2, MaxAmount: 2, Seq: 1}}
		f.take()
		s.dispatchCustom(f.pl, useMsg(wireViewOfPage(page), 5, 1))
		if !f.busy() {
			t.Fatalf("应起读条：%v", describeFrames(t, f.take(), time.Now()))
		}
		f.take()
		mutate()
		f.finish(t)
		return describeFrames(t, f.take(), time.Now())
	}
	// 读条期间（内修 / 别的丹药）升到了修炼上限。
	lines := read(func() { st.Skills[0].Level = 2 })
	if hasLinePrefix(lines, "m1(i:1,s:8043") {
		t.Fatalf("on_use 没生效不该发效果帧：%v", lines)
	}
	if !hasLinePrefix(lines, "m1(i:1,s:8014)") {
		t.Fatalf("作废应回「已到修炼上限」：%v", lines)
	}
	if bagAmount(st) != 2 || st.Skills[0].Fill != 0 {
		t.Fatalf("作废不该扣件 / 灌注：余 %d fill=%d（%v）", bagAmount(st), st.Skills[0].Fill, lines)
	}
	// 读条期间主修炼位撤了。
	st.Skills[0].Level = 1
	lines = read(func() { st.FacultyName = "" })
	if hasLinePrefix(lines, "m1(i:1,s:8043") || !hasLinePrefix(lines, "m1(i:1,s:8013)") {
		t.Fatalf("主修炼位撤了应回「请先选择需要修炼的武学」：%v", lines)
	}
	if bagAmount(st) != 2 || st.Skills[0].Fill != 0 {
		t.Fatalf("作废不该扣件 / 灌注：余 %d fill=%d（%v）", bagAmount(st), st.Skills[0].Fill, lines)
	}
	// 状态没变：读条结束照常灌满升层、扣 1 件。
	st.FacultyName = danFixtureSkill
	lines = read(func() {})
	if st.Skills[0].Level != 2 || st.Skills[0].Fill != 0 || bagAmount(st) != 1 {
		t.Fatalf("读条结束应灌注升层并扣件：L%d/%d 余 %d（%v）", st.Skills[0].Level, st.Skills[0].Fill, bagAmount(st), lines)
	}
	if !hasLinePrefix(lines, "m1(i:1,s:8043") || !hasLinePrefix(lines, "VarPropNo=88002") {
		t.Fatalf("读条结束的升层簇应照发：%v", lines)
	}
}

// 汇气丹：没在修经脉拒（「当前未进行经脉修炼」）不扣件；在修经脉时真气入账、扣件。
// 占不占今日真气额度按物品行 IsRelateValue 分：汇气丹（0，文案「不消耗玩家真气上限」）
// 不占——额度用尽也照入、今日已得不动；紫灵丹（1，文案「会消耗当日真气额度」）占——
// 额度用尽入不了、作废不扣件，额度只剩一点就只入那一点；增加 2w 真气丹（位缺、文案
// 「会消耗当日真气额度」）按脚本里的例外占额度。
func TestPropModifyZhenQiItemUse(t *testing.T) {
	f := withJingMaiHost(t)
	writeDanLuaRoot(t)
	s, pl := f.s, f.pl
	js := &pl.roleState.JingMaiState
	_, prop, _ := danItem(t, s, danZhenQiItem)
	if prop != "AddZhenQi" {
		t.Fatalf("%s 的 PropName = %q", danZhenQiItem, prop)
	}
	if def, ok := s.itemCatalogOf().Definition(danZhenQiItem); !ok || def.Int("IsRelateValue") != 0 {
		t.Skipf("%s 的 IsRelateValue 不是 0（不关联真气上限）", danZhenQiItem)
	}
	if def, ok := s.itemCatalogOf().Definition(danZiLingItem); !ok || def.Int("IsRelateValue") != 1 {
		t.Skipf("%s 的 IsRelateValue 不是 1（关联真气上限）", danZiLingItem)
	}
	for _, id := range []string{danZiLingItem, danZengJiaItem} {
		if _, prop, _ := danItem(t, s, id); prop != "AddZhenQi" {
			t.Skipf("%s 不是真气丹", id)
		}
	}
	// 用一件（背包只有这一件）；带读条的读到读条结束；返回这一段的帧。
	use := func(configID string) []string {
		t.Helper()
		page, _, _ := danItem(t, s, configID)
		pl.roleState.BagItems = []rolestate.BagItem{{Slot: 5, ConfigID: configID, ViewID: page, Amount: 1, MaxAmount: 1, Seq: 1}}
		f.take()
		s.dispatchCustom(pl, useMsg(wireViewOfPage(page), 5, 1))
		// 带读条的（紫灵丹一族有 PrepareTime）：手动驱动读条结束（定时器走真实时钟）。
		pl.itemUseMu.Lock()
		flow := pl.itemUse
		pl.itemUseMu.Unlock()
		if flow != nil {
			s.finishItemUse(pl, flow)
		}
		return describeFrames(t, f.take(), time.Now())
	}
	// 经脉行回到 1 周天零进度、今日已得清零；返回行快照（3 周天要穴没开会卡在层顶，
	// 每次都抹平，只看额度）。
	fresh := func() rolestate.Meridian {
		t.Helper()
		js.ZhenQiGain = 0
		row := jingmai.Row(&pl.roleState, "jm_a")
		row.Level, row.Fill = 1, 0
		return *row
	}
	quota := int64(s.jingMaiSystemOf().Cat.ZhenQiOf().QuotaFor(js.PowerLevel))
	if quota <= 0 {
		t.Skipf("夹具配额表没有实力等级 %d 的配额", js.PowerLevel)
	}

	lines := use(danZhenQiItem)
	if len(lines) != 1 || !hasLinePrefix(lines, "m1(i:1,s:8076)") {
		t.Fatalf("没在修经脉应只回 8076：%v", lines)
	}
	if bagAmount(&pl.roleState) != 1 {
		t.Fatalf("不该扣件，余 %d", bagAmount(&pl.roleState))
	}
	jingMaiGM(t, s, pl, "open", "jm_a")
	s.dispatchCustom(pl, cultivateMessage(1, "jm_a"))
	f.take()
	before := fresh()
	lines = use(danZhenQiItem)
	if bagAmount(&pl.roleState) != -1 {
		t.Fatalf("受理后应扣掉最后一件：%v", lines)
	}
	if !strings.Contains(strings.Join(lines, " | "), "s:8065,s:jm_a") {
		t.Fatalf("应有「jm_a 获得 N 点真气」提示：%v", lines)
	}
	after := jingmai.Row(&pl.roleState, "jm_a")
	if after == nil || after.Level == before.Level && after.Fill == before.Fill {
		t.Fatalf("真气入账后经脉行应有变化：%+v → %+v（%v）", before, after, lines)
	}

	// 今日额度用尽：汇气丹不占额度，照入、今日已得不动。
	before = fresh()
	js.ZhenQiGain = quota
	if lines = use(danZhenQiItem); bagAmount(&pl.roleState) != -1 || !jmRowMoved(&pl.roleState, before) {
		t.Fatalf("额度用尽时汇气丹（不占额度）仍应入账扣件：余 %d（%v）", bagAmount(&pl.roleState), lines)
	}
	if js.ZhenQiGain != quota {
		t.Fatalf("汇气丹不该占今日额度：已得 %d，要 %d", js.ZhenQiGain, quota)
	}
	// 占额度的两件入不了：作废不扣件、经脉行不动。
	for _, id := range []string{danZiLingItem, danZengJiaItem} {
		before = fresh()
		js.ZhenQiGain = quota
		if lines = use(id); bagAmount(&pl.roleState) != 1 || jmRowMoved(&pl.roleState, before) {
			t.Fatalf("额度用尽时 %s 不该入账扣件：余 %d（%v）", id, bagAmount(&pl.roleState), lines)
		}
	}
	// 额度只剩 7 点：紫灵丹只入 7 点，「最多增加 N」。
	before = fresh()
	js.ZhenQiGain = quota - 7
	if lines = use(danZiLingItem); bagAmount(&pl.roleState) != -1 || !jmRowMoved(&pl.roleState, before) {
		t.Fatalf("额度只剩一点时紫灵丹应只入那一点并扣件：余 %d（%v）", bagAmount(&pl.roleState), lines)
	}
	if js.ZhenQiGain != quota {
		t.Fatalf("紫灵丹应把剩余额度用满：已得 %d，要 %d", js.ZhenQiGain, quota)
	}
	// 额度有余：紫灵丹入账并占额度。
	before = fresh()
	if lines = use(danZiLingItem); bagAmount(&pl.roleState) != -1 || !jmRowMoved(&pl.roleState, before) || js.ZhenQiGain <= 0 {
		t.Fatalf("额度有余时紫灵丹应入账扣件并占额度：余 %d 已得 %d（%v）", bagAmount(&pl.roleState), js.ZhenQiGain, lines)
	}
}

// jmRowMoved 经脉行 jm_a 相对快照动了没有。
func jmRowMoved(st *rolestate.RoleState, before rolestate.Meridian) bool {
	row := jingmai.Row(st, "jm_a")
	return row != nil && (row.Level != before.Level || row.Fill != before.Fill)
}

// 覆盖面：目录里带属性修改包、PropName 是这三族的道具逐件可路由（三份脚本在脚本
// 根里时）；逐族记件数、能右键使用的件数（带功能包）。
func TestPropModifyFamiliesCoverage(t *testing.T) {
	f := newItemUseFixture(t)
	writeDanLuaRoot(t)
	cat := f.s.itemCatalogOf()
	if cat == nil || !cat.FromXML() {
		t.Skip("物品构建产物缺席（go run ./tools/datagen item）")
	}
	type family struct{ total, usable, explicit int }
	families := map[string]*family{"faculty": {}, "curfillvalue": {}, "addzhenqi": {}}
	cat.Each(func(entry itemdata.Entry) {
		def, ok := cat.Definition(entry.ConfigID)
		if !ok {
			return
		}
		pack, ok := def.PropModify()
		if !ok || def.Script() != "ToolItem" {
			return
		}
		key := propModifyScriptDir + strings.ToLower(pack.PropName)
		fam, known := families[strings.ToLower(pack.PropName)]
		if !known {
			return
		}
		fam.total++
		if _, ok := def.FuncPack(); ok {
			fam.usable++
		}
		switch got := f.s.luaItemKey(def); {
		case got == key:
		case strings.HasPrefix(got, boxScriptDir) || itemLuaScript(def) != "":
			fam.explicit++
		default:
			t.Errorf("%s（%s，%s）没有路由到 %q：%q", def.ID(), def.Str("Name"), pack.PropName, key, got)
		}
	})
	for name, fam := range families {
		if fam.total == 0 {
			t.Errorf("目录里没有 %s 一族的道具", name)
		}
		t.Logf("%s 一族 %d 件（带功能包可右键 %d，自带脚本 / 箱脚本 %d）", name, fam.total, fam.usable, fam.explicit)
	}
}

// 使用条件的「当前修炼武学类型」要求（condrule 场景函数门 Func 106 经公式组合）：
// 直写的、& 支里带的、嵌在别的公式里的都认；别的函数、带括号的公式、各支要求
// 不一致的或式算不限。
func TestFacultyKindOfConditions(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"share/rule/condition.ini": "" +
			"[115988]\nType=19\nName=Func\nPara1=106\nPara2=2\n" +
			"[107144]\nType=19\nName=Func\nPara1=106\nPara2=1\n" +
			"[118441]\nType=19\nName=Func\nPara1=106\nPara2=2\n" +
			"[118269]\nType=19\nName=Func\nPara1=107\nPara2=3\n" +
			"[118488]\nType=19\nName=Func\nPara1=105\nPara2=1\n" +
			"[200001]\nType=19\nName=Func\nPara1=106\nPara2=9\n" +
			"[18800]\nType=1\nName=VipStatus\nPara1===\nmin=0\n",
		"share/rule/condition_formula.ini": "" +
			"[120108]\nFormula=118269&118441\n" +
			"[120109]\nFormula=118270&118441\n" +
			"[120112]\nFormula=120108|120109\n" +
			"[120037]\nFormula=118284|118285\n" +
			"[121687]\nFormula=116662&202047&202050\n" +
			"[120150]\nFormula=118441|118488\n" +
			"[120166]\nFormula=(118441&118269)|118488\n" +
			"[121423]\nFormula=200001&118269\n" +
			"[120038]\nFormula=29395|29396|120036\n",
	}
	for name, body := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	e, err := condrule.Load(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]int{
		"115988": 2, // 凤血丹：直写类型＝招式
		"107144": 1, // 内功灌注：类型＝内功
		"120108": 2, // 江湖武学 & 类型＝招式
		"120112": 2, // 两个都要求招式的或式
		"120037": 0, // 别的函数的或式
		"121687": 0, // 与链里没有类型要求
		"120150": 0, // 或式里一支不限
		"120166": 0, // 带括号：求不了
		"121423": 0, // Para2 不是类型号
		"120038": 0, // 叶子不在表里
		"18800":  0, // 玩家属性比较
		"404":    0,
	}
	for id, want := range cases {
		if got := facultyKindOf(e, id, 0); got != want {
			t.Errorf("条件 %s 的类型要求 = %d，要 %d", id, got, want)
		}
	}
}

// 玩家对象上修炼族的静态属性（脚本 can_use / nx_query_property 用）：修为、主修炼位、
// 进度三值跟书 / 招式 / 轻功、当前修炼经脉；没选修炼武学时进度三值取不到。
func TestLuaPlayerFacultyProps(t *testing.T) {
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	o := &playerObject{s: f.s, pl: f.pl}
	st.Faculty = 777
	st.JingMaiState.Cur = "jm_a"
	if v, ok := o.facultyProp("CurFillValue"); ok {
		t.Fatalf("没选修炼武学不该取到进度：%v", v)
	}
	danSkill(st, 1, 5)
	st.Skills[0].Fill = 30
	st.FacultyName = danFixtureSkill
	check := func(name string, want int) {
		t.Helper()
		v, ok := o.facultyProp(name)
		if !ok || v.IntValue() != int64(want) {
			t.Fatalf("%s = %v ok=%v，要 %d", name, v, ok, want)
		}
	}
	check("CurLevel", 1)
	check("CurFillValue", 30)
	if v, ok := o.facultyProp("TotalFillValue"); !ok || v.IntValue() <= 30 {
		t.Fatalf("招式的 TotalFillValue = %v ok=%v", v, ok)
	}
	st.NeiGong = []rolestate.NeiGongBook{{ConfigID: danFixtureNeiGong, Level: 2, Fill: 20, Total: 1650}}
	st.FacultyName = danFixtureNeiGong
	check("CurLevel", 2)
	check("CurFillValue", 20)
	check("TotalFillValue", 1650)
	// 轻功在主修炼位：同一读写面（此前这一面只认书和招式，轻功位取不到）。
	if f.s.qingGongCatalogOf() == nil {
		t.Skip("轻功目录缺席")
	}
	if _, ok := qingGongCatalogSet.Skill(facultyFixtureQingGong); !ok {
		t.Skipf("轻功目录里没有 %s", facultyFixtureQingGong)
	}
	st.QingGongSkills = []string{facultyFixtureQingGong}
	st.QingGongLevel = map[string]int32{facultyFixtureQingGong: 2}
	st.QingGongFill = map[string]int32{facultyFixtureQingGong: 300}
	st.FacultyName = facultyFixtureQingGong
	check("CurLevel", 2)
	check("CurFillValue", 300)
	if v, ok := o.facultyProp("TotalFillValue"); !ok || v.IntValue() != int64(danLevelFill(t, f.s, facultyFixtureQingGong, 2)) {
		t.Fatalf("轻功的 TotalFillValue = %v ok=%v，要曲线 2 层", v, ok)
	}
	if v, ok := o.Query("FacultyName"); !ok || v.Text != facultyFixtureQingGong {
		t.Fatalf("Query(FacultyName) = %v ok=%v", v, ok)
	}
	st.FacultyName = danFixtureNeiGong // 换回书，接着验接线
	// 接线：Query 走得到这一面。
	if v, ok := o.Query("Faculty"); !ok || v.IntValue() != 777 {
		t.Fatalf("Query(Faculty) = %v ok=%v", v, ok)
	}
	if v, ok := o.Query("CurJingMai"); !ok || v.Text != "jm_a" {
		t.Fatalf("Query(CurJingMai) = %v ok=%v", v, ok)
	}
	if v, ok := o.Query("FacultyName"); !ok || v.Text != danFixtureNeiGong {
		t.Fatalf("Query(FacultyName) = %v ok=%v", v, ok)
	}
}

// 换运行内功（C2S 215）不改主修炼位：资源批里的 FacultyName 报服务端真值——主修炼位
// 选的是招式 / 别的书时不跟着新书走（否则客户端修炼面板显示的不是内修结算 / 丹药灌注
// 落的那个）；没选修炼武学时照旧回退运行书。
func TestUseNeiGongKeepsFacultySlot(t *testing.T) {
	s, pl := newCustomTestServer(t)
	resetNeiGongCatalog()
	t.Cleanup(resetNeiGongCatalog)
	st := &pl.roleState
	st.NeiGong = append(st.NeiGong,
		rolestate.NeiGongBook{ConfigID: "ng_wd_001", StaticData: 5458, ItemType: 1100, Level: 1, MaxLevel: 36},
		rolestate.NeiGongBook{ConfigID: "ng_wd_003", StaticData: 5459, ItemType: 1100, Level: 1, MaxLevel: 36, Total: 200, Power: 0, MaxPower: 100})
	st.CurNeiGong = "ng_wd_001"
	s.markPanelSynced(pl)
	switchTo := func(configID string) []string {
		frames := captureFrames(t)
		s.dispatchCustom(pl, customMsg(215, customStr(configID)))
		return describeFrames(t, *frames, time.Now())
	}
	danSkill(st, 1, 5)
	st.FacultyName = danFixtureSkill
	lines := switchTo("ng_wd_003")
	if !hasLinePrefix(lines, "CurNeiGong=ng_wd_003") || !hasLinePrefix(lines, "FacultyName="+danFixtureSkill) {
		t.Fatalf("主修炼位选招式时换运行内功，资源批的 FacultyName 应仍是招式：%v", lines)
	}
	st.FacultyName = "ng_wd_001"
	if lines = switchTo("ng_wd_003"); !hasLinePrefix(lines, "FacultyName=ng_wd_001") {
		t.Fatalf("主修炼位选别的书时 FacultyName 应是那本书：%v", lines)
	}
	st.FacultyName = ""
	if lines = switchTo("ng_wd_001"); !hasLinePrefix(lines, "FacultyName=ng_wd_001") {
		t.Fatalf("没选修炼武学时应回退运行书：%v", lines)
	}
}

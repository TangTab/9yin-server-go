package fssoloworld

// itembook_test.go msg31 内功书学习测试：建书帧序（View43 追加行 → m141 →
// m1 → 点数/实力跟推 → 扣件）、抬修炼上限（行级增量）、逐篇门槛（Type 3
// 修炼上限区间；非上限类条件放行）、重复使用不扣件、瞬时使用、门槛表解析。

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// bookItemProduct 内功书构建产物：四本书同一学习包（目标 ng_jh_201），
// 上限与门槛逐级——a 无条件到 1 层；b 需上限 ≥1（条件 7001）到 2 层；
// c 需上限 ≥2（7004）标称 9 层（夹到目录满层 3）；d 的条件是门派类
// （7003，Type 1）不是本链能判的 → 放行。prepare=false 时功能包无读条。
func bookItemProduct(t *testing.T, prepare bool) string {
	t.Helper()
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	funcPack := `<Object><Property ID="1"/></Object>`
	if prepare {
		funcPack = `<Object><Property ID="1" PrepareTime="1000" PrepareAction="life_ss_01"/></Object>`
	}
	write("path_config.xml", `<Object><Property ID="1" Type="ItemUse" Path="ItemUse.xml"/></Object>`)
	write("ItemUse.xml", `<Object>
	<Property ID="book_a" script="SkillBook" ItemType="21" ViewID="1" Name="入门" FuncPack="1" LearnSkillPack="9" SkillMaxLevel="1"/>
	<Property ID="book_b" script="SkillBook" ItemType="21" ViewID="1" Name="进阶" FuncPack="1" LearnSkillPack="9" SkillMaxLevel="2" UseCondition="7001"/>
	<Property ID="book_c" script="SkillBook" ItemType="21" ViewID="1" Name="高阶" FuncPack="1" LearnSkillPack="9" SkillMaxLevel="9" UseCondition="7004"/>
	<Property ID="book_d" script="SkillBook" ItemType="21" ViewID="1" Name="门派篇" FuncPack="1" LearnSkillPack="9" SkillMaxLevel="3" UseCondition="7003"/>
	<Property ID="book_e" script="SkillBook" ItemType="21" ViewID="1" Name="无上限" FuncPack="1" LearnSkillPack="9"/>
</Object>`)
	write("item_learn_skill_static.xml", `<Object><Property ID="9" TragetID="ng_jh_201"/></Object>`)
	write("item_func_static.xml", funcPack)
	t.Setenv("NINEYIN_ITEM_XML", dir)
	resetItemCatalog()
	return dir
}

// bookFixture 经脉宿主夹具（内功目录含 ng_jh_201：StaticData 2、3 层、点数
// 10/11/12、阳刚）+ 门槛表 + 内功书产物。玩家已学 ng_x 1 层（View43 行 1）。
func bookFixture(t *testing.T, prepare bool) *skillFixture {
	t.Helper()
	f := withNeiGongPointHost(t)
	root := jingMaiRoots()[0]
	gates := "[7001]\nType=3\nName=NeiGongContainer\nPara1=ng_jh_201\nPara2=MaxLevel\nmin=1\n" +
		"[7004]\nType=3\nName=NeiGongContainer\nPara1=ng_jh_201\nPara2=MaxLevel\nmin=2\n" +
		"[7003]\nType=1\nName=School\nmin=school_wd\n"
	if err := os.MkdirAll(filepath.Join(root, "share", "rule"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "share", "rule", "condition.ini"), []byte(gates), 0o644); err != nil {
		t.Fatal(err)
	}
	resetBookGates()
	t.Cleanup(resetBookGates)
	bookItemProduct(t, prepare)
	f.pl.roleState.NeiGong = []rolestate.NeiGongBook{{ConfigID: "ng_x", Level: 1, MaxLevel: 5}}
	f.s.jingMaiLoginPrepare(f.pl)
	f.take()
	return f
}

// itemFlowBusy / finishItemFlow 使用读条流的小面（itemUseFixture 是另一套
// 夹具；这里挂在 skillFixture 上）。
func containsFrame(frames [][]byte, want []byte) bool {
	for _, frame := range frames {
		if bytes.Equal(frame, want) {
			return true
		}
	}
	return false
}

func itemFlowBusy(pl *Player) bool {
	pl.itemUseMu.Lock()
	defer pl.itemUseMu.Unlock()
	return pl.itemUse != nil
}

func finishItemFlow(t *testing.T, s *Server, pl *Player) {
	t.Helper()
	pl.itemUseMu.Lock()
	flow := pl.itemUse
	pl.itemUseMu.Unlock()
	if flow == nil {
		t.Fatal("无进行中的读条流")
	}
	s.finishItemUse(pl, flow)
}

func bookRow(slot int, configID string, seq int64) rolestate.BagItem {
	return rolestate.BagItem{Slot: slot, ConfigID: configID, ItemType: 21, ViewID: 1, Amount: 1, MaxAmount: 10, Seq: seq}
}

func viewRowOf(t *testing.T, frame []byte, view uint16) (idx uint16, body []byte) {
	t.Helper()
	if frame[0] != 0x18 || uint16(frame[1])|uint16(frame[2])<<8 != view {
		t.Fatalf("不是视图 %d 的加行帧: % x", view, frame)
	}
	return uint16(frame[3]) | uint16(frame[4])<<8, frame
}

// 学新书（官服读条方言）：受理＝m25 + 行锁 + stand/动作，此刻零效果帧；
// 读条结束＝m26 → 清态 → 解锁 → View43 追加行 → m141 → m1 → 点数/实力跟推
// → 扣件对。书行携目录值（StaticData/五行/档点数）。
func TestUseItemNeiGongBookLearnFlow(t *testing.T) {
	f := bookFixture(t, true)
	s, pl := f.s, f.pl
	st := &pl.roleState

	// 门槛在前：高阶书（需上限 ≥2）未学时用 → 零应答不扣件。
	st.BagItems = []rolestate.BagItem{bookRow(5, "book_c", 1), bookRow(6, "book_a", 2)}
	s.dispatchCustom(pl, useMsg(2, 5, 1))
	if extra := f.take(); len(extra) != 0 || len(st.BagItems) != 2 || len(st.NeiGong) != 1 {
		t.Fatalf("门槛未满足应零应答不扣件: frames=%d bag=%d books=%d", len(extra), len(st.BagItems), len(st.NeiGong))
	}

	// 入门书：受理 4 帧（官服 m25/行锁/State 对），效果帧不早于读条。
	s.dispatchCustom(pl, useMsg(2, 6, 1))
	accept := f.take()
	// 官服 m25 读条流（PrepareTime=1000＝0x03E8）/ 行锁（槽 6）原样。
	flow := mustHex(t, "1e0400021900000002e8030000060d000000666c6f775f7072657061726500060d0000007573656974656d5f666c6f7700")
	if len(accept) != 4 || !bytes.Equal(accept[0], flow) ||
		!bytes.Equal(accept[1], mustHex(t, "100102000000060000000100720701000000")) || !itemFlowBusy(pl) {
		t.Fatalf("内功书受理帧异常（%d 帧）: % x", len(accept), accept)
	}
	// 受理时只起读条：书档与扣件都还没落定（读完才落定）。
	if len(st.NeiGong) != 1 || len(st.BagItems) != 2 {
		t.Fatalf("受理时不应落定: books=%+v bag=%+v", st.NeiGong, st.BagItems)
	}
	finishItemFlow(t, s, pl)
	tail := f.take()
	if len(st.NeiGong) != 2 || st.NeiGong[1].ConfigID != "ng_jh_201" || st.NeiGong[1].Level != 1 ||
		st.NeiGong[1].MaxLevel != 1 || st.NeiGong[1].StaticData != 2 || st.NeiGong[1].ItemType != 1002 ||
		st.NeiGong[1].Power != 120 || len(st.BagItems) != 1 {
		t.Fatalf("读完应落定书档与扣件: %+v bag=%+v", st.NeiGong, st.BagItems)
	}
	// m26 → 清态 → 解锁 → 书行 → m141 → m1 → 点数四件/实力 → 扣件对。
	if len(tail) < 9 || !bytes.Equal(tail[0], mustHex(t, officialFlowEnd)) ||
		!bytes.Equal(tail[2], mustHex(t, "100102000000060000000100720700000000")) {
		t.Fatalf("内功书尾段帧异常（%d 帧）: % x", len(tail), tail)
	}
	idx, row := viewRowOf(t, tail[3], entergen.ViewportNeiGong)
	if idx != 2 || !bytes.Contains(row, []byte("ng_jh_201")) {
		t.Errorf("View43 应在行 2 追加 ng_jh_201: idx=%d % x", idx, row)
	}
	if want, _ := entergen.NeiGongRowFrame(1, st.NeiGong[1]); !bytes.Equal(row, want) {
		t.Errorf("书行应与落档同形: % x", row)
	}
	if !frameContains([][]byte{tail[4]}, []byte("ng_jh_201")) || !frameContains([][]byte{tail[4]}, []byte("NeiGong")) ||
		tail[4][4] != 141 {
		t.Errorf("m141 学会通知异常: % x", tail[4])
	}
	if !frameContains([][]byte{tail[5]}, []byte("9491")) || !frameContains([][]byte{tail[5]}, []byte("ng_jh_201")) {
		t.Errorf("m1 系统提示异常: % x", tail[5])
	}
	if !bytes.Equal(tail[len(tail)-2], mustHex(t, "1902000600")) ||
		!bytes.Equal(tail[len(tail)-1], mustHex(t, "19ae000600")) {
		t.Errorf("扣件对异常: % x | % x", tail[len(tail)-2], tail[len(tail)-1])
	}
	// 新书 1 层带点数：三才等级与实力点数在书行之后跟推（不早于读条）。
	follow := tail[6 : len(tail)-2]
	points := s.neiGongPointsOf(st)
	for _, want := range [][]byte{
		playerPropFrame(t, "YinLevel", entergen.Int32Value(points.Yin)),
		playerPropFrame(t, "YangLevel", entergen.Int32Value(points.Yang)),
		playerPropFrame(t, "TaijiLevel", entergen.Int32Value(points.Taiji)),
		playerPropFrame(t, "PowerLevel", entergen.Int32Value(10)),
	} {
		if !containsFrame(follow, want) {
			t.Errorf("学书后应跟推 % x: % x", want, follow)
		}
	}
	if points.Yang == 0 {
		t.Errorf("新书应带来阳刚点数: %+v", points)
	}
	// 实力点数＝已学内功单门点数最高值：ng_x 1 层＝1 → ng_jh_201 1 层＝10。
	if got := s.powerLevelOf(pl).Level; got != 10 {
		t.Errorf("实力点数应随新书重算为 10: power=%d", got)
	}
	if itemFlowBusy(pl) {
		t.Error("读条结束后应清读条态")
	}

	// 高阶书：上限 1 < 2，门槛仍未满足 → 拒。
	s.dispatchCustom(pl, useMsg(2, 5, 1))
	if extra := f.take(); len(extra) != 0 || len(st.BagItems) != 1 {
		t.Fatalf("门槛未满足应拒: frames=%d bag=%d", len(extra), len(st.BagItems))
	}

	// 进阶书：上限 1 → 2，行级增量（MaxLevel=2），无学会提示。受理只起读条，读完才抬。
	st.BagItems = append(st.BagItems, bookRow(7, "book_b", 3), bookRow(8, "book_d", 4))
	s.dispatchCustom(pl, useMsg(2, 7, 1))
	if accept = f.take(); len(accept) != 4 || st.NeiGong[1].MaxLevel != 1 {
		t.Fatalf("抬上限受理异常（只起读条，读完才抬）: frames=%d max=%d", len(accept), st.NeiGong[1].MaxLevel)
	}
	finishItemFlow(t, s, pl)
	tail = f.take()
	if len(tail) != 6 || tail[3][0] != 0x10 || tail[3][1] != 1 {
		t.Fatalf("抬上限尾段应 m26/清态/解锁/行增量/扣件对: % x", tail)
	}
	if want, _ := entergen.BookUpdateFrame(2, st.NeiGong[1], 10); !bytes.Equal(tail[3], want) {
		t.Errorf("行增量帧异常: % x", tail[3])
	}
	// 再用进阶书：上限已到 → 拒且不扣件。
	s.dispatchCustom(pl, useMsg(2, 7, 1))
	if extra := f.take(); len(extra) != 0 || len(st.BagItems) != 2 {
		t.Fatalf("已至上限应拒且不扣件: frames=%d bag=%d", len(extra), len(st.BagItems))
	}

	// 高阶书：门槛过（上限 2 ≥ 2），标称 9 层夹到目录满层 3。
	s.dispatchCustom(pl, useMsg(2, 5, 1))
	f.take()
	finishItemFlow(t, s, pl)
	if tail = f.take(); len(tail) != 6 || st.NeiGong[1].MaxLevel != 3 {
		t.Fatalf("高阶书应抬到目录满层 3: frames=%d max=%d", len(tail), st.NeiGong[1].MaxLevel)
	}

	// 门派类条件（Type 1）不归本链判 → 放行；但上限 3 不高于现值 → 无生效目标。
	s.dispatchCustom(pl, useMsg(2, 8, 1))
	if extra := f.take(); len(extra) != 0 || len(st.BagItems) != 1 {
		t.Fatalf("无生效目标应拒且不扣件: frames=%d bag=%d", len(extra), len(st.BagItems))
	}
}

// 瞬时使用（功能包无读条）：效果帧即发，顺序同尾段。无 SkillMaxLevel 的
// 书学会 1 层（2433 线同口径）。
func TestUseItemNeiGongBookInstant(t *testing.T) {
	f := bookFixture(t, false)
	s, pl := f.s, f.pl
	st := &pl.roleState
	st.BagItems = []rolestate.BagItem{bookRow(3, "book_e", 1)}
	s.dispatchCustom(pl, useMsg(2, 3, 1))
	frames := f.take()
	if itemFlowBusy(pl) || len(frames) < 6 {
		t.Fatalf("瞬时使用应无读条且有效果帧: busy=%t frames=%d", itemFlowBusy(pl), len(frames))
	}
	if idx, _ := viewRowOf(t, frames[0], entergen.ViewportNeiGong); idx != 2 || frames[1][4] != 141 {
		t.Fatalf("瞬时使用帧序异常（书行 → m141 → m1 …）: % x", frames)
	}
	if len(st.NeiGong) != 2 || st.NeiGong[1].MaxLevel != 1 || len(st.BagItems) != 0 {
		t.Fatalf("无上限字段的书应学会 1 层并扣件: %+v bag=%+v", st.NeiGong[1], st.BagItems)
	}
	// 再用一本：上限已到 → 拒。
	st.BagItems = []rolestate.BagItem{bookRow(3, "book_e", 2)}
	s.dispatchCustom(pl, useMsg(2, 3, 1))
	if extra := f.take(); len(extra) != 0 || len(st.BagItems) != 1 {
		t.Fatalf("重复使用应拒且不扣件: frames=%d bag=%d", len(extra), len(st.BagItems))
	}
}

// 条件表里没有这一节（这里没写 7004）／本链判不了的类型：门槛放行，表只读一次。
// 夹具根自带条件表，数据根之外的候选（仓内 testdata 的资源层）不会漏进来。
func TestBookGateTableMissingPasses(t *testing.T) {
	f := withNeiGongPointHost(t)
	root := jingMaiRoots()[0]
	if err := os.MkdirAll(filepath.Join(root, "share", "rule"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "share", "rule", "condition.ini"), []byte("[7003]\nType=1\nName=School\nmin=school_wd\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	resetBookGates()
	t.Cleanup(resetBookGates)
	bookItemProduct(t, false)
	st := &f.pl.roleState
	st.BagItems = []rolestate.BagItem{bookRow(5, "book_c", 1)} // UseCondition=7004，表里没有这一节
	f.s.dispatchCustom(f.pl, useMsg(2, 5, 1))
	if extra := f.take(); len(extra) == 0 || len(st.NeiGong) != 1 || st.NeiGong[0].MaxLevel != 3 {
		t.Fatalf("条件表缺节应放行（夹到目录满层）: frames=%d books=%+v", len(extra), st.NeiGong)
	}
	if _, ok := bookGateOf(7004); ok {
		t.Error("表里没有的节不应查到门槛行")
	}
}

// parseBookGates：上限类只收 Type 3 Container（NeiGongContainer / SkillContainer）
// + Para2=MaxLevel 的节——min 缺省 0、max 缺省不设上界、Not 取反；轻功记录单收；
// 表里其余节（Para2=Level、门派类）记 gateOther＝放行但算有官方门槛行。其他键
// （Desc）与 GBK 值不碍事。
func TestParseBookGates(t *testing.T) {
	raw := []byte("; comment\r\n[1]\r\nType=3\r\nName=NeiGongContainer\r\nPara1=ng_a\r\nPara2=MaxLevel\r\nmin=64\r\nDesc=\xd6\xd0\xce\xc4\r\n" +
		"[2]\r\nmin=9\r\nmax=18\r\nPara2=maxlevel\r\nName=NeiGongContainer\r\nType=3\r\nPara1=ng_b\r\n" +
		"[3]\r\nType=3\r\nName=NeiGongContainer\r\nPara1=ng_c\r\nPara2=Level\r\nmin=5\r\n" +
		"[4]\r\nType=1\r\nName=School\r\nPara1==\r\nmin=school_wd\r\n" +
		"[5]\r\nType=3\r\nName=NeiGongContainer\r\nPara1=ng_d\r\nPara2=MaxLevel\r\nmax=0\r\nNot=1\r\n" +
		"[6]\r\nType=3\r\nName=SkillContainer\r\nPara1=CS_a\r\nPara2=MaxLevel\r\nmin=1\r\nmax=1\r\n" +
		"[7]\r\nType=3\r\nName=QingGongContainer\r\nPara1=QG_a\r\nPara2=MaxLevel\r\nmin=4\r\n")
	gates := parseBookGates(raw)
	if len(gates) != 7 {
		t.Fatalf("表里 7 节都应登记: %+v", gates)
	}
	if g := gates["1"]; g.kind != gateCap || g.target != "ng_a" || g.min != 64 || g.hasMax || g.not {
		t.Errorf("门槛 1 异常: %+v", g)
	}
	if g := gates["2"]; g.kind != gateCap || g.target != "ng_b" || g.min != 9 || !g.hasMax || g.max != 18 {
		t.Errorf("门槛 2 异常（键序无关、Para2 大小写无关）: %+v", g)
	}
	if g := gates["5"]; g.kind != gateCap || g.target != "ng_d" || g.min != 0 || !g.hasMax || g.max != 0 || !g.not {
		t.Errorf("门槛 5 异常: %+v", g)
	}
	// 武学的 SkillContainer 与内功同收（上限区间取技能行 MaxLevel）。
	if g := gates["6"]; g.kind != gateCap || g.target != "CS_a" || g.min != 1 || !g.hasMax || g.max != 1 || g.not {
		t.Errorf("门槛 6 异常: %+v", g)
	}
	// 轻功实例的 QingGongContainer 同收（秘策四页的官方门槛不设上界）。
	if g := gates["7"]; g.kind != gateCap || g.target != "QG_a" || g.min != 4 || g.hasMax || g.not {
		t.Errorf("门槛 7 异常: %+v", g)
	}
	// Para2 不是 MaxLevel 的容器 / 门派类：记 gateOther（放行）。
	if gates["3"].kind != gateOther || gates["4"].kind != gateOther {
		t.Errorf("不判的节应记 gateOther: 3=%+v 4=%+v", gates["3"], gates["4"])
	}
	// 区间两端含、缺上界不设限、Not 取反。
	for _, c := range []struct {
		id   string
		cap  int
		want bool
	}{
		{"1", 64, true}, {"1", 999, true}, {"1", 63, false},
		{"2", 9, true}, {"2", 18, true}, {"2", 19, false}, {"2", 8, false},
		{"5", 1, true}, {"5", 0, false},
		{"6", 1, true}, {"6", 0, false}, {"6", 2, false},
		{"7", 4, true}, {"7", 9, true}, {"7", 3, false},
	} {
		if got := gates[c.id].allows(c.cap); got != c.want {
			t.Errorf("门槛 %s.allows(%d) = %t want %t", c.id, c.cap, got, c.want)
		}
	}
}

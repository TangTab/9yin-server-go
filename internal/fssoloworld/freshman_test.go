package fssoloworld

// freshman_test.go 新手保护——江湖模式的开启门槛（freshman.go）：
//   - C2S 291 两道门：保护中切不了江湖（回 m1 [2,"8522"]）、战斗中江湖切不回和平（官服队伍.pcapng
//     3053.385：m1 [2,"8521"]）；gm pk 不设门；
//   - 登录准备：存储服打了待结算标的旧档一次性把内功抬到达标，新号不抬、生下来就在保护里，
//     没有标记的档不动，AI 玩家不消费标；
//   - 脱离保护的两个入口：内修升级拍走到门槛、离线修炼结算走到门槛；
//   - 保护变化的下发：自己的 0x0D 带 FreshManProtect=1，脱离保护后本人 0x10、旁观者 0x2D 清掉，
//     UseLimit 里读新手保护的技能行 CanUse 跟着补推。

import (
	"encoding/binary"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// TestPKModeFreshManGate 保护中切江湖：模式不动、零 0x10 / 0x2D、不存档，只回一条 m1 [2,"8522"]；
// 修到门槛后本人收 FreshManProtect=0，再切就放行。
func TestPKModeFreshManGate(t *testing.T) {
	s, pl := newCustomTestServer(t)
	st := &pl.roleState
	st.NeiGong = []rolestate.NeiGongBook{zuowangBook()} // 新号：结算过、坐忘功一层
	st.FreshManSettled = true
	s.freshManLoginPrepare(pl)
	if pl.freshManProtect != 1 || !rolestate.FreshManProtected(st) {
		t.Fatalf("新号应在新手保护中：freshManProtect=%d", pl.freshManProtect)
	}
	saves, _ := pkSaveCounter(t)
	frames := captureFrames(t)
	*frames = nil
	s.dispatchCustom(pl, customMsg(291, customDouble(2))) // 官服形：模式是 double
	got := append([][]byte(nil), (*frames)...)
	if st.PKMode != 0 || len(pkFramesOf(got, 0x10)) != 0 || len(pkFramesOf(got, 0x2D)) != 0 || *saves != 0 {
		t.Fatalf("保护中切江湖不该落档、不该推属性、不该存档：PKMode=%d %x 存档 %d 次", st.PKMode, got, *saves)
	}
	if len(got) != 1 || !hasCustomM1Code(got, 2, "8522") {
		t.Fatalf("应只回一条 m1 [2,\"8522\"]：%x", got)
	}
	// 快捷键从江湖翻回和平那一半不受这道门影响：和平档再切和平照常回一帧。
	*frames = nil
	s.dispatchCustom(pl, customMsg(291, customInt(1)))
	if props := pkSelfProps(t, pl, *frames); len(*frames) != 1 || !maps.Equal(props[0], map[string]string{"PKMode": "1"}) {
		t.Fatalf("切和平应照常：%v", props)
	}
	// 进场帧：PKMode 前一条 FreshManProtect=1（int32，436）。
	frame, err := entergen.AppearanceFrame(s.enterContext(pl, false))
	if err != nil {
		t.Fatal(err)
	}
	if props := decodePropsAt(t, frame, 61, 63); props["FreshManProtect"] != "1" || props["PKMode"] != "1" {
		t.Fatalf("保护中的 0x0D 应带 FreshManProtect=1：FreshManProtect=%q PKMode=%q", props["FreshManProtect"], props["PKMode"])
	}
	// 修到十一层：本人收一帧 0x10 FreshManProtect=0（12 字节头＋下标 2＋int32），别的都不发。
	book := &st.NeiGong[0]
	for book.Level < rolestate.FreshManZuoWangLevel {
		s.facultyLevelUp(st, book)
	}
	*frames = nil
	s.syncFreshManProtect(pl)
	got = append([][]byte(nil), (*frames)...)
	if props := pkSelfProps(t, pl, pkFramesOf(got, 0x10)); len(got) != 1 || len(got[0]) != 18 ||
		binary.LittleEndian.Uint16(got[0][12:]) != 436 || !maps.Equal(props[0], map[string]string{"FreshManProtect": "0"}) {
		t.Fatalf("脱离保护应给本人推一帧 0x10 FreshManProtect=0：%v %x", props, got)
	}
	*frames = nil
	s.syncFreshManProtect(pl)
	if len(*frames) != 0 {
		t.Fatalf("值没变不该再发：%x", *frames)
	}
	props := decodePropsAt(t, frameOf(t, s, pl), 61, 63)
	if _, has := props["FreshManProtect"]; has {
		t.Fatalf("脱离保护后的 0x0D 不该再带 FreshManProtect：%v", props)
	}
	s.dispatchCustom(pl, customMsg(291, customInt(2)))
	if st.PKMode != 2 {
		t.Fatalf("脱离保护后切江湖应落档：PKMode=%d", st.PKMode)
	}
}

// frameOf 此刻自己的 0x0D。
func frameOf(t *testing.T, s *Server, pl *Player) []byte {
	t.Helper()
	frame, err := entergen.AppearanceFrame(s.enterContext(pl, false))
	if err != nil {
		t.Fatal(err)
	}
	return frame
}

// TestPKModeFightGate 战斗中江湖切回和平：官服队伍.pcapng 3053.385——模式不动、只回 m1 [2,"8521"]；
// 脱战落警戒态后放行；战斗里切江湖、和平档再切和平都不设门。
func TestPKModeFightGate(t *testing.T) {
	s, pl := newCustomTestServer(t)
	// inFight：脱战计时没到（calmAt 在未来）——警戒态那一步把它清掉，只留逻辑态。
	setFight := func(logic int, inFight bool) {
		pl.combat.mu.Lock()
		pl.combat.live.ready, pl.combat.live.logic = true, logic
		pl.combat.calmAt = time.Time{}
		if inFight {
			pl.combat.calmAt = combatNow().Add(time.Hour)
		}
		pl.combat.mu.Unlock()
	}
	saves, _ := pkSaveCounter(t)
	frames := captureFrames(t)
	// 和平档在战斗里再按一次和平：不是「从江湖切回」，照常回一帧。
	setFight(logicFighting, true)
	s.dispatchCustom(pl, customMsg(291, customInt(1)))
	if props := pkSelfProps(t, pl, *frames); len(*frames) != 1 || !maps.Equal(props[0], map[string]string{"PKMode": "1"}) {
		t.Fatalf("战斗中和平档切和平不该拦：%v", props)
	}
	// 战斗里切江湖：不设门，照常回一帧。
	*frames = nil
	s.dispatchCustom(pl, customMsg(291, customInt(2)))
	if props := pkSelfProps(t, pl, *frames); len(*frames) != 1 || !maps.Equal(props[0], map[string]string{"PKMode": "2"}) {
		t.Fatalf("战斗里切江湖不该拦：%v", props)
	}
	saved := *saves // 前两下改了模式、各存过一次档
	*frames = nil
	s.dispatchCustom(pl, customMsg(291, customInt(1)))
	got := append([][]byte(nil), (*frames)...)
	if pl.roleState.PKMode != 2 || len(got) != 1 || !hasCustomM1Code(got, 2, "8521") || *saves != saved {
		t.Fatalf("战斗中切回和平应被拦（模式不动、只回 8521、不存档）：PKMode=%d %x 存档 %d 次", pl.roleState.PKMode, got, *saves)
	}
	// 脱战落警戒态：切和平放行。
	setFight(logicWarning, false)
	*frames = nil
	s.dispatchCustom(pl, customMsg(291, customInt(1)))
	if props := pkSelfProps(t, pl, *frames); pl.roleState.PKMode != 1 || !maps.Equal(props[0], map[string]string{"PKMode": "1"}) {
		t.Fatalf("警戒态应能切回和平：PKMode=%d %v", pl.roleState.PKMode, props)
	}
}

// TestGmPKSkipsFreshManGate gm pk 不设新手保护这道门。
func TestGmPKSkipsFreshManGate(t *testing.T) {
	f := newCombatFixture(t, 8, nil)
	botOwnerPrep(t, f)
	f.take()
	st := &f.pl.roleState
	st.NeiGong = []rolestate.NeiGongBook{zuowangBook()}
	st.FreshManSettled = true
	f.s.freshManLoginPrepare(f.pl)
	if got := botGM(t, f.s, "pk", "机器人主", "江湖"); !strings.Contains(got, "攻击模式=2（江湖）") {
		t.Fatalf("保护中 gm 设江湖应照常：%q", got)
	}
	if st.PKMode != 2 {
		t.Fatalf("gm 设江湖后 PKMode=%d", st.PKMode)
	}
}

// TestFreshManLoginPrepare 登录准备：存储服打了待结算标的旧档一次性抬到达标（逐层走正常升层）、
// 置结算标记、清标、落档，幂等；新号不抬；没有标记的档不动。
func TestFreshManLoginPrepare(t *testing.T) {
	// 坐忘功三层的旧档 → 十一层：书行按升层路径推进（Total / Power / 档位加成同口径）。
	s, pl := newCustomTestServer(t)
	st := &pl.roleState
	st.NeiGong = []rolestate.NeiGongBook{zuowangBook()}
	st.NeiGong[0].Level = 3
	st.FreshManBoost = true
	saves, last := pkSaveCounter(t)
	s.freshManLoginPrepare(pl)
	book := st.NeiGong[0]
	if book.Level != rolestate.FreshManZuoWangLevel || book.MaxPower != 120+8*20 || book.Power != book.MaxPower || book.Fill != 0 {
		t.Fatalf("旧档坐忘功应从三层抬到十一层： %+v", book)
	}
	if !st.FreshManSettled || st.FreshManBoost || rolestate.FreshManProtected(st) || pl.freshManProtect != 0 || *saves != 1 {
		t.Fatalf("结算后应脱离保护并存一次档：settled=%v boost=%v protected=%v freshManProtect=%d 存档 %d 次",
			st.FreshManSettled, st.FreshManBoost, rolestate.FreshManProtected(st), pl.freshManProtect, *saves)
	}
	if saved := string(*last); !strings.Contains(saved, `"freshmanSettled":true`) || strings.Contains(saved, `"freshmanBoost"`) {
		t.Fatalf("存档载荷应带结算标记、不带待结算标：%s", saved)
	}
	s.freshManLoginPrepare(pl) // 幂等：不再抬、不再存
	if st.NeiGong[0].Level != rolestate.FreshManZuoWangLevel || *saves != 1 {
		t.Fatalf("重复结算不该再抬层 / 存档：L%d 存档 %d 次", st.NeiGong[0].Level, *saves)
	}

	// 只有别的内功七层的旧档：已达标，只置结算标记。
	s2, p2 := newCustomTestServer(t)
	p2.roleState.NeiGong = []rolestate.NeiGongBook{{ConfigID: "ng_xt_006", Level: 7}}
	p2.roleState.FreshManBoost = true
	saves2, _ := pkSaveCounter(t)
	s2.freshManLoginPrepare(p2)
	if p2.roleState.NeiGong[0].Level != 7 || !p2.roleState.FreshManSettled || p2.roleState.FreshManBoost ||
		p2.freshManProtect != 0 || *saves2 != 1 {
		t.Fatalf("别的内功七层不该动书、只置结算标记并存档：L%d settled=%v boost=%v 存档 %d 次",
			p2.roleState.NeiGong[0].Level, p2.roleState.FreshManSettled, p2.roleState.FreshManBoost, *saves2)
	}

	// 别的内功四层、没有坐忘功：抬运行书到五层（上限不够跟着抬）。
	s3, p3 := newCustomTestServer(t)
	p3.roleState.NeiGong = []rolestate.NeiGongBook{{ConfigID: "ng_xt_006", Level: 4}}
	p3.roleState.CurNeiGong = "ng_xt_006"
	p3.roleState.FreshManBoost = true
	s3.freshManLoginPrepare(p3)
	if p3.roleState.NeiGong[0].Level != rolestate.FreshManOtherLevel || p3.roleState.NeiGong[0].MaxLevel < rolestate.FreshManOtherLevel ||
		rolestate.FreshManProtected(&p3.roleState) {
		t.Fatalf("运行书应抬到五层：L%d", p3.roleState.NeiGong[0].Level)
	}

	// 一本内功都没有的旧档：补一本坐忘功抬到十一层，运行书跟着设上。
	s4, p4 := newCustomTestServer(t)
	p4.roleState.NeiGong, p4.roleState.CurNeiGong = nil, ""
	p4.roleState.FreshManBoost = true
	s4.freshManLoginPrepare(p4)
	if n := len(p4.roleState.NeiGong); n != 1 || p4.roleState.NeiGong[0].ConfigID != rolestate.FreshManZuoWang ||
		p4.roleState.NeiGong[0].Level != rolestate.FreshManZuoWangLevel || p4.roleState.CurNeiGong != rolestate.FreshManZuoWang ||
		!p4.roleState.FreshManSettled || p4.roleState.FreshManBoost {
		t.Fatalf("没有内功的旧档应补一本十一层坐忘功：%+v cur=%q settled=%v boost=%v",
			p4.roleState.NeiGong, p4.roleState.CurNeiGong, p4.roleState.FreshManSettled, p4.roleState.FreshManBoost)
	}

	// 新号（结算过）坐忘功一层：不抬，保护中；不存档。
	s5, p5 := newCustomTestServer(t)
	p5.roleState.NeiGong = []rolestate.NeiGongBook{zuowangBook()}
	p5.roleState.FreshManSettled = true
	saves5, _ := pkSaveCounter(t)
	s5.freshManLoginPrepare(p5)
	if p5.roleState.NeiGong[0].Level != 1 || !rolestate.FreshManProtected(&p5.roleState) || p5.freshManProtect != 1 || *saves5 != 0 {
		t.Fatalf("新号不该抬层：L%d freshManProtect=%d 存档 %d 次", p5.roleState.NeiGong[0].Level, p5.freshManProtect, *saves5)
	}

	// 没有标记的档（测试夹具、没经过存储服取档的旧档）：不抬、不置标、不存、不设门。
	s6, p6 := newCustomTestServer(t)
	p6.roleState.NeiGong = []rolestate.NeiGongBook{zuowangBook()}
	saves6, _ := pkSaveCounter(t)
	s6.freshManLoginPrepare(p6)
	if p6.roleState.NeiGong[0].Level != 1 || p6.roleState.FreshManSettled || p6.roleState.FreshManBoost ||
		p6.freshManProtect != 0 || rolestate.FreshManProtected(&p6.roleState) || *saves6 != 0 {
		t.Fatalf("没有标记的档不该动：L%d settled=%v boost=%v freshManProtect=%d 存档 %d 次",
			p6.roleState.NeiGong[0].Level, p6.roleState.FreshManSettled, p6.roleState.FreshManBoost, p6.freshManProtect, *saves6)
	}

	// 已经靠别的内功达标的旧档（坐忘功一层、另一本七层）：不抬，坐忘功留在一层。
	s9, p9 := newCustomTestServer(t)
	p9.roleState.NeiGong = []rolestate.NeiGongBook{zuowangBook(), {ConfigID: "ng_xt_006", Level: 7}}
	p9.roleState.FreshManBoost = true
	s9.freshManLoginPrepare(p9)
	if p9.roleState.NeiGong[0].Level != 1 || p9.roleState.NeiGong[1].Level != 7 || !p9.roleState.FreshManSettled ||
		p9.freshManProtect != 0 {
		t.Fatalf("已达标的旧档不该再抬：坐忘功 L%d、另一本 L%d freshManProtect=%d",
			p9.roleState.NeiGong[0].Level, p9.roleState.NeiGong[1].Level, p9.freshManProtect)
	}

	// 有别的内功、运行书不是首本、没有坐忘功：抬运行书，首本不动。
	s7, p7 := newCustomTestServer(t)
	p7.roleState.NeiGong = []rolestate.NeiGongBook{{ConfigID: "ng_em_001", Level: 1}, {ConfigID: "ng_xt_006", Level: 4}}
	p7.roleState.CurNeiGong = "ng_xt_006"
	p7.roleState.FreshManBoost = true
	s7.freshManLoginPrepare(p7)
	if p7.roleState.NeiGong[0].Level != 1 || p7.roleState.NeiGong[1].Level != rolestate.FreshManOtherLevel ||
		rolestate.FreshManProtected(&p7.roleState) {
		t.Fatalf("应抬运行书（第二本）到五层、首本不动：L%d L%d", p7.roleState.NeiGong[0].Level, p7.roleState.NeiGong[1].Level)
	}

	// AI 玩家（装载的是克隆来的档）：不消费标、不抬、不存——它是真人档的影子，留给真人登录时结算。
	s8, p8 := newCustomTestServer(t)
	p8.roleState.NeiGong = []rolestate.NeiGongBook{zuowangBook()}
	p8.roleState.FreshManBoost = true
	p8.bot = &botState{}
	saves8, _ := pkSaveCounter(t)
	s8.freshManLoginPrepare(p8)
	if p8.roleState.NeiGong[0].Level != 1 || !p8.roleState.FreshManBoost || p8.roleState.FreshManSettled ||
		*saves8 != 0 || p8.freshManProtect != 0 {
		t.Fatalf("AI 玩家不该消费待结算标：L%d boost=%v settled=%v 存档 %d 次",
			p8.roleState.NeiGong[0].Level, p8.roleState.FreshManBoost, p8.roleState.FreshManSettled, *saves8)
	}
}

// freshManProps 帧里本人的 0x10 且带 FreshManProtect 的那几帧：帧下标 → 属性表。
func freshManProps(t *testing.T, pl *Player, frames [][]byte) map[int]map[string]string {
	t.Helper()
	id := pl.wireIdent()
	out := map[int]map[string]string{}
	for i, f := range frames {
		if len(f) < 12 || f[0] != 0x10 || f[1] != 0 ||
			binary.LittleEndian.Uint32(f[2:]) != id.objectID || binary.LittleEndian.Uint32(f[6:]) != id.ownerID {
			continue
		}
		if props := decodePropsAt(t, f, 10, 12); props["FreshManProtect"] != "" {
			out[i] = props
		}
	}
	return out
}

// TestFacultyLevelUpClearsFreshManProtect 内修升级拍真的走到门槛（facultyskill → sendFacultyLevelUp）：
// 新号坐忘功十层，这一拍升到十一层——升级通知（m1 8006 … m24）之后、停修三帧（m191 13 / 23 / 14）
// 之前，本人一帧 0x10 FreshManProtect=0；已经脱离保护后再升层没有这一帧。
func TestFacultyLevelUpClearsFreshManProtect(t *testing.T) {
	s, pl := newFacultyFixture(t)
	st := &pl.roleState
	book := zuowangBook()
	book.Level, book.Total = rolestate.FreshManZuoWangLevel-1, 100
	st.NeiGong = []rolestate.NeiGongBook{book}
	st.FreshManSettled = true
	st.Faculty, st.FacultyName = 1000, rolestate.FreshManZuoWang
	s.freshManLoginPrepare(pl)
	if pl.freshManProtect != 1 {
		t.Fatalf("十层的新号应在保护中：freshManProtect=%d", pl.freshManProtect)
	}
	frames := captureFrames(t)
	tick := func() {
		t.Helper()
		st.FacultyLastAdvance = time.Now().Add(-2 * time.Minute)
		st.FacultyState, st.FacultyStyle, st.FacultyFillSpeed = facultyStateConvert, facultyStyleNormal, normalFacultyFillPerMinute
		*frames = nil
		s.facultyTick()
	}
	tick() // 十层 → 十一层
	if st.NeiGong[0].Level != rolestate.FreshManZuoWangLevel || pl.freshManProtect != 0 || rolestate.FreshManProtected(st) {
		t.Fatalf("升到十一层应脱离保护：L%d freshManProtect=%d", st.NeiGong[0].Level, pl.freshManProtect)
	}
	got := freshManProps(t, pl, *frames)
	if len(got) != 1 {
		t.Fatalf("升到门槛应给本人一帧 0x10 FreshManProtect：%v", got)
	}
	for i, props := range got {
		if !maps.Equal(props, map[string]string{"FreshManProtect": "0"}) {
			t.Fatalf("那一帧应只带 FreshManProtect=0：%v", props)
		}
		out := facultyOutline(*frames)
		notice, stop := slices.Index(out, "m24 #8 40 'xl_level_up'"), slices.Index(out, "m191 13 0")
		if notice < 0 || stop < 0 || !(notice < i && i < stop) {
			t.Fatalf("436 那帧应排在升级通知之后、停修三帧之前：下标 %d，m24 %d，m191 %d：%s", i, notice, stop,
				strings.Join(out, " | "))
		}
	}
	st.NeiGong[0].Total = 100 // 新层的曲线值大，这一拍到不了顶；压回小值让第二拍再升一层
	tick() // 十一层 → 十二层：已脱离，不再发
	if st.NeiGong[0].Level != rolestate.FreshManZuoWangLevel+1 {
		t.Fatalf("第二拍应升到十二层：L%d", st.NeiGong[0].Level)
	}
	if got := freshManProps(t, pl, *frames); len(got) != 0 {
		t.Fatalf("已脱离保护后升层不该再发 FreshManProtect：%v", got)
	}
}

// TestFreshManProtectFlipsSkillCanUse UseLimit 里读新手保护的技能行（339 心佛掌：自身不在生活 /
// 新手保护状态）CanUse 跟保护走——保护中不可用；脱离保护时随 0x10 FreshManProtect=0 补一帧 CanUse=1。
func TestFreshManProtectFlipsSkillCanUse(t *testing.T) {
	s, pl := newCustomTestServer(t)
	if s.skillCatalog() == nil {
		t.Skip("数据根没有技能产物")
	}
	st := &pl.roleState
	st.NeiGong = []rolestate.NeiGongBook{zuowangBook()}
	st.FreshManSettled = true
	st.Skills = []rolestate.StarterSkill{{ConfigID: "CS_jh_xfz02_hide", Level: 1, MaxLevel: 1}}
	s.freshManLoginPrepare(pl)
	s.markSkillParamsSynced(pl)
	if pl.skillCanUseSynced[1] {
		t.Fatalf("保护中心佛掌（UseLimit 339）不该可用：%v", pl.skillCanUseSynced)
	}
	// 同一行，脱离保护的号可用。
	st.NeiGong[0].Level = rolestate.FreshManZuoWangLevel
	s.freshManLoginPrepare(pl)
	s.markSkillParamsSynced(pl)
	if !pl.skillCanUseSynced[1] {
		t.Fatalf("脱离保护后心佛掌应可用：%v", pl.skillCanUseSynced)
	}
	// 保护中升到门槛：0x10 FreshManProtect=0 之后补一帧 CanUse=1。
	st.NeiGong[0].Level = 1
	s.freshManLoginPrepare(pl)
	s.markSkillParamsSynced(pl)
	st.NeiGong[0].Level = rolestate.FreshManZuoWangLevel
	frames := captureFrames(t)
	s.syncFreshManProtect(pl)
	want, _ := canUseFrame(1, true)
	if got := freshManProps(t, pl, *frames); len(got) != 1 || len(*frames) != 2 || string((*frames)[1]) != string(want) {
		t.Fatalf("脱离保护应发 FreshManProtect=0 与心佛掌 CanUse=1 两帧：%x", *frames)
	}
}

// TestOfflineTrusteeSettleClearsFreshManProtect 离线修炼结算恰好抬到门槛（gm offline settle；登录就绪
// 簇的结算后同一处）：进场时按保护中置位，结算升到十一层后本人补一帧 0x10 FreshManProtect=0。
func TestOfflineTrusteeSettleClearsFreshManProtect(t *testing.T) {
	s, pl, _ := newOfflineTestPlayer(t, 260, "born04")
	pl.Name = "修炼人甲" // gm offline <who> 按名字找在线玩家：夹具只登记了连接号，名字自己登记
	s.players.mu.Lock()
	s.players.byName[pl.Name] = pl
	s.players.mu.Unlock()
	t.Cleanup(func() {
		s.players.mu.Lock()
		delete(s.players.byName, pl.Name)
		s.players.mu.Unlock()
	})
	st := &pl.roleState
	book := zuowangBook()
	book.Level, book.Total, book.Fill = rolestate.FreshManZuoWangLevel-1, 1000, 995 // 还差 5 就满层
	st.NeiGong = []rolestate.NeiGongBook{book}
	st.FacultyName, st.FreshManSettled = rolestate.FreshManZuoWang, true
	st.Offline = &rolestate.OfflineState{Trustee: &rolestate.OfflineTrustee{Hours: 4, Worth: 25, Ratio: 30, Paid: 100,
		StartUnix: time.Now().Add(-4 * time.Hour).Unix(), EndUnix: time.Now().Unix()}}
	s.freshManLoginPrepare(pl)
	if pl.freshManProtect != 1 {
		t.Fatalf("十层的新号应在保护中：freshManProtect=%d", pl.freshManProtect)
	}
	frames := captureFrames(t)
	out := botGM(t, s, "offline", pl.Name, "settle")
	if st.NeiGong[0].Level != rolestate.FreshManZuoWangLevel || pl.freshManProtect != 0 {
		t.Fatalf("离线修炼结算应升到十一层并脱离保护：L%d freshManProtect=%d gm=%q", st.NeiGong[0].Level, pl.freshManProtect, out)
	}
	got := freshManProps(t, pl, *frames)
	if len(got) != 1 {
		t.Fatalf("结算过了门槛应给本人一帧 0x10 FreshManProtect=0：%x", *frames)
	}
	for _, props := range got {
		if !maps.Equal(props, map[string]string{"FreshManProtect": "0"}) {
			t.Fatalf("那一帧应只带 FreshManProtect=0：%v", props)
		}
	}
}

// TestGmPKShowsFreshManProtect gm pk 读数第二行是新手保护（江湖钮为什么点不了）。
func TestGmPKShowsFreshManProtect(t *testing.T) {
	f := newCombatFixture(t, 8, nil)
	botOwnerPrep(t, f)
	f.take()
	s, st := f.s, &f.pl.roleState
	read := func(want string) {
		t.Helper()
		if got := botGM(t, s, "pk", "机器人主"); !strings.Contains(got, ">gm pk 机器人主: 新手保护="+want) {
			t.Fatalf("gm pk 读数应带「新手保护=%s」：%q", want, got)
		}
	}
	st.NeiGong = []rolestate.NeiGongBook{{ConfigID: "ng_xt_006", Level: 7}}
	s.freshManLoginPrepare(f.pl)
	read("未结算（规则前的档，下次登录抬到达标）\r")
	st.FreshManSettled = true
	s.freshManLoginPrepare(f.pl)
	read("无")
	st.NeiGong = []rolestate.NeiGongBook{{ConfigID: "ng_xt_006", Level: 3}, zuowangBook()}
	s.freshManLoginPrepare(f.pl)
	read("保护中（ng_jh_001 L1，脱离要 L11；gm 设模式不受这道门）\r")
	st.NeiGong = []rolestate.NeiGongBook{{ConfigID: "ng_xt_006", Level: 3}}
	s.freshManLoginPrepare(f.pl)
	read("保护中（ng_xt_006 L3，脱离要 L5；gm 设模式不受这道门）\r")
	st.NeiGong = nil
	s.freshManLoginPrepare(f.pl)
	read("保护中（没有内功；脱离要坐忘功十一层或其它内功五层）\r")
}

// TestFreshManProtectToPeers 旁观者：之后进视口的人建档里带 FreshManProtect=1；升层脱离保护时看得到
// 我的人收一帧只带 FreshManProtect=0 的 0x2D。
func TestFreshManProtectToPeers(t *testing.T) {
	s, a, b := presencePair(t)
	s.presenceEnter(a)
	s.presenceEnter(b)
	a.roleState.NeiGong = []rolestate.NeiGongBook{zuowangBook()}
	a.roleState.NeiGong[0].Level = rolestate.FreshManZuoWangLevel - 1
	a.roleState.FreshManSettled = true
	s.freshManLoginPrepare(a)
	// 丙丁都放在甲的视口内（缺省 50 米；原 (50, 0, 60) 离甲 56.6 米，2026-12-18 互见加视口后不再建档）。
	c := presenceJoin(s, 11, "Gamma", presenceIDC, [4]float64{40, 0, 50, 3})
	toC := cardCapture(t, c, func() { s.presenceEnter(c) })
	builds := presenceBuildsOf(toC, presenceIDA)
	if len(builds) != 1 {
		t.Fatalf("丙应收甲的一份建档，得 %d", len(builds))
	}
	if got := presenceBuild(t, builds[0], presenceIDA, [4]float32{10, 0, 20, 1}); got["FreshManProtect"] != "1" {
		t.Fatalf("甲在保护中，丙看到的建档应带 FreshManProtect=1：%v", got)
	}
	for a.roleState.NeiGong[0].Level < rolestate.FreshManZuoWangLevel {
		s.facultyLevelUp(&a.roleState, &a.roleState.NeiGong[0])
	}
	var toA, toB [][]byte
	toA = cardCapture(t, a, func() {
		toB = cardCapture(t, b, func() { s.syncFreshManProtect(a) })
	})
	if props := pkSelfProps(t, a, pkFramesOf(toA, 0x10)); len(toA) != 1 || !maps.Equal(props[0], map[string]string{"FreshManProtect": "0"}) {
		t.Fatalf("甲本人应收一帧 0x10 FreshManProtect=0：%v", props)
	}
	if len(toB) != 1 || !maps.Equal(presenceDelta(t, toB[0], presenceIDA), map[string]string{"FreshManProtect": "0"}) {
		t.Fatalf("乙应收甲的一帧只带 FreshManProtect=0 的 0x2D：%x", toB)
	}
	// 再进视口的人：建档里已经没有这一项。
	d := presenceJoin(s, 12, "Delta", wireIdent{objectID: 0x0E000104, ownerID: 0x1004}, [4]float64{38, 0, 52, 4})
	toD := cardCapture(t, d, func() { s.presenceEnter(d) })
	builds = presenceBuildsOf(toD, presenceIDA)
	if len(builds) != 1 {
		t.Fatalf("丁应收甲的一份建档，得 %d", len(builds))
	}
	if got := presenceBuild(t, builds[0], presenceIDA, [4]float32{10, 0, 20, 1}); got["FreshManProtect"] != "" {
		t.Fatalf("甲已脱离保护，丁看到的建档不该带 FreshManProtect：%v", got)
	}
}

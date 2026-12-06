package fssoloworld

// facultybuff_test.go 内功升层跨常驻 buff 档后的补推单测。运行内功的常驻 buff
// 随层走（档行 BufferID × BufferLevel），升到 buff 档时升级簇在面板族之后补推
// BufferInfo4 槽串 → m169，档位补充书行帧带 BufferID/BufferLevel；buff 没变、
// 或升的不是运行书时不出这两帧。普通内修 / 演武 / 丹药灌注三条升级路径都验。
//
// 槽 4 争用：运行书没 buff 时槽 4 不保留，通用 buff / 格挡 buff 会落进去；运行书
// 此后拿到 buff，槽 4 归它——按 combatBuff.slot 走的通用 buff 挪到第一个空槽
//（升级簇与 215 都挪），挪不了的格挡占位在松开时由清槽帧改写成运行书 buff 的
// 槽串（buffpanel.go claimBuffSlot4 / clearedBuffSlotText）。
//
// 夹具树：ng_fx_001（StaticData 7）五层档行；buf_fx 静态号 4242、buf_fx2 4343——
//
//	L1  无 buff                 L4  buf_fx2 ×1（换 buff）
//	L2  buf_fx ×1（首次出现）    L5  buf_fx2 ×1（没变）
//	L3  buf_fx ×2（同 buff 升档）

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// newFacultyBuffFixture 夹具数据根（内功档行＋buff 名表＋曲线 / 演武表）＋在线
// 玩家：学 ng_fx_001 起始 level 层（buff 三元组按该层档行落好）与无档行的
// ng_fx_002；running＝运行内功是 ng_fx_001（否则是 ng_fx_002）。主修炼位恒
// ng_fx_001。
func newFacultyBuffFixture(t *testing.T, level int, running bool) (*Server, *Player, *[][]byte) {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"share/faculty/wuxuebaseinfo.ini":        "[ng_fx_001]\nnWuXing=6\n[ng_fx_002]\nnWuXing=5\n",
		"share/faculty/wuxuelevelinfo.ini":       "[ng_fx_001]\nr=1,200,172\nr=2,10950,172\nr=3,14300,172\nr=4,18000,172\nr=5,22000,172\n",
		"share/faculty/actfacultyinfo.ini":       "[ng_fx_001]\nr=1,11,10,40,130\nr=2,11,20,60,180,\n",
		"share/skill/neigong/neigong_static.ini": "[7]\nMinVarPropNo=700\nMaxVarPropNo=704\n",
		"share/skill/neigong/neigong_varprop.ini": "" +
			"[700]\nLevel=1\nStrAdd=1\n" +
			"[701]\nLevel=2\nBufferID=buf_fx\nBufferLevel=1\nStrAdd=2\n" +
			"[702]\nLevel=3\nBufferID=buf_fx\nBufferLevel=2\nStrAdd=3\n" +
			"[703]\nLevel=4\nBufferID=buf_fx2\nBufferLevel=1\nStrAdd=4\n" +
			"[704]\nLevel=5\nBufferID=buf_fx2\nBufferLevel=1\nStrAdd=5\n",
		"share/skill/buff_new.ini": "[buf_fx]\nStaticData=4242\n[buf_fx2]\nStaticData=4343\n",
	}
	for name, body := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("NINEYIN_DATA_ROOT", root)
	resetNeiGongCatalog()
	t.Cleanup(resetNeiGongCatalog)

	s, pl := newFacultyFixture(t)
	st := &pl.roleState
	st.NeiGong = append(st.NeiGong,
		rolestate.NeiGongBook{ConfigID: "ng_fx_001", StaticData: 7, ItemType: 1100,
			Level: level, MaxLevel: 5, Total: 200, MaxPower: 100},
		rolestate.NeiGongBook{ConfigID: "ng_fx_002", StaticData: 0, ItemType: 1100,
			Level: 1, MaxLevel: 3, Total: 200, MaxPower: 100})
	if !refreshNeiGongBooks(s.neiGongCatalogOf(), st) || st.NeiGong[0].StrAdd != level {
		t.Fatalf("夹具内功目录没装载（档行五维没落到书档）: %+v", st.NeiGong[0])
	}
	st.CurNeiGong, st.FacultyName = "ng_fx_002", "ng_fx_001"
	if running {
		st.CurNeiGong = "ng_fx_001"
	}
	return s, pl, captureFrames(t)
}

// facultyBuffIndexes 升级拍帧流里四个锚点的下标：档位补充书行帧（带 VarPropNo 的
// View43 行帧）、BufferInfo4 槽串帧、m169 帧、m1 8006「成功修炼到 N 层」；缺席
// 为 -1。
func facultyBuffIndexes(t *testing.T, frames [][]byte, slot uint16) (row, buffSlot, icon, notice int) {
	t.Helper()
	row, buffSlot, icon, notice = -1, -1, -1, -1
	for i, text := range jmText(t, frames) {
		switch {
		case strings.HasPrefix(text, "V43/"+strconv.Itoa(int(slot))+"{") && strings.Contains(text, "VarPropNo="):
			row = i
		case strings.Contains(text, "BufferInfo4="):
			buffSlot = i
		case strings.HasPrefix(text, "m169("):
			icon = i
		case strings.HasPrefix(text, "m1(i:1,s:8006,"):
			notice = i
		}
	}
	return row, buffSlot, icon, notice
}

// assertBuffTierUp 跨 buff 档的升级拍：档位补充书行帧带 BufferID/BufferLevel；面板族
// 之后 BufferInfo4 槽串 → m169（官服挂 buff 簇的次序：属性位 → 槽串 → m169）→
// m1 8006。static＝槽串首段的 buff 静态号（大写十六进制）。
func assertBuffTierUp(t *testing.T, pl *Player, frames [][]byte, slot uint16, buff, static string, level int) {
	t.Helper()
	text := jmText(t, frames)
	row, buffSlot, icon, notice := facultyBuffIndexes(t, frames, slot)
	if row < 0 || buffSlot < 0 || icon < 0 || notice < 0 {
		t.Fatalf("升级拍缺帧（书行 %d / 槽串 %d / m169 %d / m1 8006 %d）: %s",
			row, buffSlot, icon, notice, strings.Join(text, " | "))
	}
	if want := "BufferID=" + buff + ","; !strings.Contains(text[row], want) ||
		!strings.Contains(text[row], "BufferLevel="+strconv.Itoa(level)+"}") {
		t.Fatalf("档位补充书行帧 = %s, want 带 %s 与 BufferLevel=%d", text[row], want, level)
	}
	// 面板族（当前血蓝 / 加成位 / 推导位）夹在书行帧与槽串帧之间。
	panel := false
	for _, item := range text[row+1 : buffSlot] {
		panel = panel || strings.HasPrefix(item, "P[")
	}
	if !panel {
		t.Fatalf("槽串帧前没有面板族: %s", strings.Join(text, " | "))
	}
	// 槽串 "静态号,对象,own,等级,0,0"：对象 / own＝玩家 ident。
	ident := pl.wireIdent()
	fields := strings.Split(strings.TrimSuffix(strings.SplitN(text[buffSlot], "{BufferInfo4=", 2)[1], "}"), ",")
	if len(fields) != 6 || fields[0] != static || fields[3] != strconv.Itoa(level) ||
		fields[1] != strconv.Itoa(int(ident.objectID)) || fields[2] != strconv.Itoa(int(ident.ownerID)) {
		t.Fatalf("BufferInfo4 槽串 = %q, want %s,%d,%d,%d,0,0", text[buffSlot], static, ident.objectID, ident.ownerID, level)
	}
	if want := "m169(s:" + buff + ",o:" + strconv.Itoa(int(ident.objectID)) + "/" + strconv.Itoa(int(ident.ownerID)) + ")"; text[icon] != want {
		t.Fatalf("m169 = %s, want %s", text[icon], want)
	}
	if icon != buffSlot+1 || icon > notice {
		t.Fatalf("次序 = 槽串 %d / m169 %d / m1 8006 %d, want 槽串 → m169 → m1 8006", buffSlot, icon, notice)
	}
	// 两帧各恰好一次（整段计数：前后都不许多、也不许少）。
	slots, icons := 0, 0
	for _, item := range text {
		if strings.Contains(item, "BufferInfo4=") {
			slots++
		}
		if strings.HasPrefix(item, "m169(") {
			icons++
		}
	}
	if slots != 1 || icons != 1 {
		t.Fatalf("buff 两帧应各发一次（槽串 %d / m169 %d）: %s", slots, icons, strings.Join(text, " | "))
	}
}

// assertNoBuffPush 没有常驻 buff 可推（buff 没变 / 升的不是运行书）：不出
// BufferInfo4 槽串帧与 m169。rowBuff＝档位补充书行帧该不该带 BufferID/BufferLevel
// （带了就是 wantBuff × wantLevel）。
func assertNoBuffPush(t *testing.T, frames [][]byte, slot uint16, rowBuff bool, wantBuff string, wantLevel int) {
	t.Helper()
	text := jmText(t, frames)
	row, buffSlot, icon, _ := facultyBuffIndexes(t, frames, slot)
	if row < 0 {
		t.Fatalf("升级拍缺档位补充书行帧: %s", strings.Join(text, " | "))
	}
	if buffSlot >= 0 || icon >= 0 {
		t.Fatalf("不应推 buff 帧（槽串 %d / m169 %d）: %s", buffSlot, icon, strings.Join(text, " | "))
	}
	has := strings.Contains(text[row], "BufferID=")
	if has != rowBuff {
		t.Fatalf("档位补充书行帧 = %s, want 带 buff 位＝%v", text[row], rowBuff)
	}
	if rowBuff && (!strings.Contains(text[row], "BufferID="+wantBuff+",") ||
		!strings.Contains(text[row], "BufferLevel="+strconv.Itoa(wantLevel)+"}")) {
		t.Fatalf("档位补充书行帧 = %s, want %s ×%d", text[row], wantBuff, wantLevel)
	}
}

// TestFacultyTickLevelUpPushesRunningBuff 普通内修升级拍跨常驻 buff 档：首次出现 /
// 同 buff 升档 / 换 buff 三种都在面板族之后补推 BufferInfo4 槽串 → m169，书行帧
// 带 BufferID/BufferLevel——不用再切一下运行内功。
func TestFacultyTickLevelUpPushesRunningBuff(t *testing.T) {
	cases := []struct {
		name, buff, static string
		from, level        int
	}{
		{"首次出现", "buf_fx", "1092", 1, 1},
		{"同 buff 升档", "buf_fx", "1092", 2, 2},
		{"换 buff", "buf_fx2", "10F7", 3, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, pl, frames := newFacultyBuffFixture(t, c.from, true)
			st := &pl.roleState
			st.Faculty = 1000
			st.FacultyState, st.FacultyStyle, st.FacultyFillSpeed = facultyStateConvert, facultyStyleNormal, 172
			st.FacultyLastAdvance = time.Now().Add(-2 * time.Minute)
			s.facultyTick()
			book := &st.NeiGong[0]
			if book.Level != c.from+1 || book.BuffID != c.buff || book.BuffLevel != c.level {
				t.Fatalf("升层后书档: %+v, want L%d %s ×%d", *book, c.from+1, c.buff, c.level)
			}
			assertBuffTierUp(t, pl, *frames, 1, c.buff, c.static, c.level)
		})
	}
}

// TestFacultyTickLevelUpNoBuffPush buff 没变的层（buf_fx2 ×1 → ×1）不出 buff 两帧、
// 书行帧不带 buff 位；升的不是运行书（运行 ng_fx_002）只刷书行的 buff 位，图标与
// 槽串等换书（215）再推。
func TestFacultyTickLevelUpNoBuffPush(t *testing.T) {
	t.Run("buff 没变", func(t *testing.T) {
		s, pl, frames := newFacultyBuffFixture(t, 4, true)
		st := &pl.roleState
		st.Faculty = 1000
		st.FacultyState, st.FacultyStyle, st.FacultyFillSpeed = facultyStateConvert, facultyStyleNormal, 172
		st.FacultyLastAdvance = time.Now().Add(-2 * time.Minute)
		s.facultyTick()
		if book := &st.NeiGong[0]; book.Level != 5 || book.BuffID != "buf_fx2" || book.BuffLevel != 1 {
			t.Fatalf("升层后书档: %+v, want L5 buf_fx2 ×1", *book)
		}
		assertNoBuffPush(t, *frames, 1, false, "", 0)
	})
	t.Run("升的不是运行书", func(t *testing.T) {
		s, pl, frames := newFacultyBuffFixture(t, 1, false)
		st := &pl.roleState
		st.Faculty = 1000
		st.FacultyState, st.FacultyStyle, st.FacultyFillSpeed = facultyStateConvert, facultyStyleNormal, 172
		st.FacultyLastAdvance = time.Now().Add(-2 * time.Minute)
		s.facultyTick()
		if book := &st.NeiGong[0]; book.Level != 2 || book.BuffID != "buf_fx" {
			t.Fatalf("升层后书档: %+v, want L2 buf_fx", *book)
		}
		assertNoBuffPush(t, *frames, 1, true, "buf_fx", 1)
	})
}

// TestFacultyActPayLevelUpPushesRunningBuff 演武选卡灌满升层跨 buff 档：与普通内修
// 同一簇（2 号卡 1040 → 200 进层、余量进新层）。
func TestFacultyActPayLevelUpPushesRunningBuff(t *testing.T) {
	s, pl, frames := newFacultyBuffFixture(t, 1, true)
	fixActRatio(t, actRatioDefault)
	fixActRoll(t, 8)
	st := &pl.roleState
	st.Money, st.Faculty = 36688, 98681
	s.dispatchCustom(pl, customMsg(1006, customInt(1), customStr("ng_fx_001")))
	s.dispatchCustom(pl, customMsg(1006, customInt(21)))
	if st.FacultyState != facultyStateConvert || st.FacultyStyle != facultyStyleAct {
		t.Fatalf("演武未开始: state=%d style=%d", st.FacultyState, st.FacultyStyle)
	}
	*frames = nil
	payCard(s, pl, 2, 1)
	book := &st.NeiGong[0]
	if book.Level != 2 || book.BuffID != "buf_fx" || book.BuffLevel != 1 || book.Fill != 1040-200 {
		t.Fatalf("演武升级拍书档: %+v, want L2 buf_fx ×1 余量 840", *book)
	}
	assertBuffTierUp(t, pl, *frames, 1, "buf_fx", "1092", 1)
}

// TestFacultyInfuseLevelUpPushesRunningBuff 丹药灌注灌满升层（升层通知簇走 later，
// 这里就地办）跨 buff 档：同 buff 升档，槽串等级跟着到 2。
func TestFacultyInfuseLevelUpPushesRunningBuff(t *testing.T) {
	s, pl, frames := newFacultyBuffFixture(t, 2, true)
	if got := s.facultyInfuse(pl, 500, nil); got != 200 {
		t.Fatalf("灌注量=%d, want 200（层顶 200）", got)
	}
	book := &pl.roleState.NeiGong[0]
	if book.Level != 3 || book.BuffID != "buf_fx" || book.BuffLevel != 2 {
		t.Fatalf("灌注升级后书档: %+v, want L3 buf_fx ×2", *book)
	}
	assertBuffTierUp(t, pl, *frames, 1, "buf_fx", "1092", 2)
}

// TestFacultyLevelUpReportsBuffChange facultyLevelUp 的返回值：跨 buff 档（首次
// 出现 / 升档 / 换 buff）为真，buff 没变的层为假；满层不动返回假；没有档行的书
// 保持原值、返回假。
func TestFacultyLevelUpReportsBuffChange(t *testing.T) {
	s, pl, _ := newFacultyBuffFixture(t, 1, true)
	st := &pl.roleState
	book := &st.NeiGong[0]
	for _, want := range []bool{true, true, true, false} {
		if got := s.facultyLevelUp(st, book); got != want {
			t.Fatalf("升到 L%d 报 buff 变化＝%v, want %v（%s ×%d）", book.Level, got, want, book.BuffID, book.BuffLevel)
		}
	}
	if book.Level != 5 || s.facultyLevelUp(st, book) || book.Level != 5 {
		t.Fatalf("满层的书不应再升: %+v", *book)
	}
	other := &st.NeiGong[1]
	if s.facultyLevelUp(st, other) || other.BuffID != "" || other.Level != 2 {
		t.Fatalf("无档行的书升层不应报 buff 变化: %+v", *other)
	}
}

// occupyBuffSlot4 让一个通用 buff 占着槽 4（槽 3 已占、运行内功没 buff 时第二个通用
// buff 的落点）：直接落战斗列表与槽登记（挂载簇自己的帧序由 buffpanel_test 覆盖），
// 返回可交给 expireBuff 的到期句柄。
func occupyBuffSlot4(s *Server, pl *Player, id string) combatBuff {
	buff := combatBuff{id: id, level: 1, slot: 4, caster: playerHandle(pl), casterName: pl.Name,
		expireAt: combatNow().Add(time.Hour), staticData: 0x1234}
	st := &pl.combat
	st.mu.Lock()
	s.ensureLiveLocked(st, pl)
	if st.buffSlots == nil {
		st.buffSlots = map[int]string{}
	}
	st.buffSlots[3] = "buf_first" // 第一个通用 buff：只登记占位
	st.buffSlots[4] = id
	st.live.buffs = append(st.live.buffs, buff)
	st.mu.Unlock()
	s.syncPanelBuffs(pl)
	return buff
}

// frameIndex 帧文本里第一个满足条件的下标（没有 -1）。
func frameIndex(text []string, match func(string) bool) int {
	for i, item := range text {
		if match(item) {
			return i
		}
	}
	return -1
}

// slot4OfRunning 运行书 buff 在槽 4 的槽串帧文本（静态号 / 等级按夹具）。
func slot4OfRunning(static string, level int) string {
	return "P[1/1]{BufferInfo4=" + static + ",1,1," + strconv.Itoa(level) + ",0,0}"
}

// TestFacultyLevelUpRelocatesBuffFromSlot4 运行内功没 buff 时进了槽 4 的通用 buff：升层拿到
// 常驻 buff 时挪到第一个空槽（新槽串帧紧跟 BufferInfo4）；它到期摘除清的是新槽，不再把
// 内功的槽串抹空。
func TestFacultyLevelUpRelocatesBuffFromSlot4(t *testing.T) {
	s, pl, frames := newFacultyBuffFixture(t, 1, true)
	buff := occupyBuffSlot4(s, pl, "buf_g")
	st := &pl.roleState
	st.Faculty = 1000
	st.FacultyState, st.FacultyStyle, st.FacultyFillSpeed = facultyStateConvert, facultyStyleNormal, 172
	st.FacultyLastAdvance = time.Now().Add(-2 * time.Minute)
	s.facultyTick()
	text := jmText(t, *frames)
	i4 := frameIndex(text, func(x string) bool { return x == slot4OfRunning("1092", 1) })
	i5 := frameIndex(text, func(x string) bool {
		return strings.HasPrefix(x, "P[") && strings.Contains(x, "{BufferInfo5=1234,1,1,1,")
	})
	icon := frameIndex(text, func(x string) bool { return strings.HasPrefix(x, "m169(s:buf_fx,") })
	if i4 < 0 || i5 != i4+1 || icon != i5+1 {
		t.Fatalf("槽 4 归运行书 buff、占位的通用 buff 挪槽 5、再 m169: 槽4=%d 槽5=%d m169=%d\n%s", i4, i5, icon, strings.Join(text, " | "))
	}
	if len(st.Buffs) != 1 || st.Buffs[0].ConfigID != "buf_g" || st.Buffs[0].Slot != 5 {
		t.Fatalf("通用 buff 的槽应镜像到存档位: %+v", st.Buffs)
	}
	if slots := pl.combat.buffSlots; len(slots) != 2 || slots[3] != "buf_first" || slots[5] != "buf_g" {
		t.Fatalf("槽登记应为 {3:buf_first 5:buf_g}: %v", slots)
	}
	// 到期摘除：m169 摘 → 清槽 5；槽 4（内功的）不出帧。
	*frames = nil
	s.expireBuff(playerHandle(pl), buff)
	text = jmText(t, *frames)
	if len(text) == 0 || !strings.HasPrefix(text[0], "m169(i:1,s:buf_g,") ||
		frameIndex(text, func(x string) bool { return x == "P[1/1]{BufferInfo5=}" }) != 1 {
		t.Fatalf("摘除簇应为 m169 摘 → 清槽 5: %s", strings.Join(text, " | "))
	}
	if frameIndex(text, func(x string) bool { return strings.Contains(x, "BufferInfo4=") }) >= 0 {
		t.Fatalf("通用 buff 摘除不应动槽 4: %s", strings.Join(text, " | "))
	}
	if slots := pl.combat.buffSlots; len(slots) != 1 || slots[3] != "buf_first" {
		t.Fatalf("摘除后只该剩槽 3 的登记: %v", slots)
	}
}

// TestParryReleaseKeepsRunningBuffSlot4 架着格挡（槽 3 被占 → 格挡 buff 落槽 4，官服格挡包
// 同形）时运行内功升层拿到常驻 buff：格挡登记不按 combatBuff.slot 走、挪不了，槽 4 先归
// 运行书；松开格挡的清槽帧改写成运行书 buff 的槽串，不把槽 4 抹空。此后再架，格挡 buff
// 不再落 4。
func TestParryReleaseKeepsRunningBuffSlot4(t *testing.T) {
	s, pl, frames := newFacultyBuffFixture(t, 1, true)
	combat := &pl.combat
	combat.mu.Lock()
	combat.buffSlots = map[int]string{3: "buf_x"}
	combat.mu.Unlock()
	s.setParrying(pl, true)
	if pl.parrySlot != 4 {
		t.Fatalf("槽 3 被占时格挡 buff 应落 4: %d", pl.parrySlot)
	}
	st := &pl.roleState
	st.Faculty = 1000
	st.FacultyState, st.FacultyStyle, st.FacultyFillSpeed = facultyStateConvert, facultyStyleNormal, 172
	st.FacultyLastAdvance = time.Now().Add(-2 * time.Minute)
	*frames = nil
	s.facultyTick()
	text := jmText(t, *frames)
	if frameIndex(text, func(x string) bool { return x == slot4OfRunning("1092", 1) }) < 0 ||
		frameIndex(text, func(x string) bool { return strings.Contains(x, "BufferInfo5=") }) >= 0 {
		t.Fatalf("升层应只推槽 4（格挡占位挪不了）: %s", strings.Join(text, " | "))
	}
	// 松开格挡：m169 撤 → 清槽帧＝运行书 buff 的槽串 → 属性位回原。
	*frames = nil
	s.setParrying(pl, false)
	text = jmText(t, *frames)
	if len(text) < 3 || !strings.HasPrefix(text[0], "m169(i:1,s:"+parryBuffName+",") || text[1] != slot4OfRunning("1092", 1) {
		t.Fatalf("松开格挡的清槽帧应改写成运行书 buff 的槽串: %s", strings.Join(text, " | "))
	}
	combat.mu.Lock()
	slots, parrySlot := combat.buffSlots, pl.parrySlot
	combat.mu.Unlock()
	if len(slots) != 1 || slots[3] != "buf_x" || parrySlot != 0 {
		t.Fatalf("松开只释放格挡自己的槽: %v parrySlot=%d", slots, parrySlot)
	}
	// 再架：运行内功已有 buff，格挡 buff 不落 4。
	*frames = nil
	s.setParrying(pl, true)
	if pl.parrySlot == 4 {
		t.Fatalf("运行内功有 buff 后格挡 buff 不应再落槽 4: %d", pl.parrySlot)
	}
}

// TestUseNeiGongRelocatesBuffFromSlot4 215 换到带常驻 buff 的书：资源批把槽 4 给运行书
// buff，原先占着槽 4 的通用 buff 挪到第一个空槽。
func TestUseNeiGongRelocatesBuffFromSlot4(t *testing.T) {
	s, pl, frames := newFacultyBuffFixture(t, 2, false)
	occupyBuffSlot4(s, pl, "buf_g")
	*frames = nil
	s.dispatchCustom(pl, customMsg(215, customStr("ng_fx_001")))
	text := jmText(t, *frames)
	batch := frameIndex(text, func(x string) bool {
		return strings.Contains(x, "CurNeiGong=ng_fx_001") && strings.Contains(x, ",BufferInfo4=1092,1,1,1,0,0}")
	})
	i5 := frameIndex(text, func(x string) bool { return strings.Contains(x, "{BufferInfo5=1234,1,1,1,") })
	icon := frameIndex(text, func(x string) bool { return strings.HasPrefix(x, "m169(s:buf_fx,") })
	if batch < 0 || i5 != batch+1 || icon <= i5 {
		t.Fatalf("215 应在资源批后补被挪 buff 的槽串、再 m169: 批=%d 槽5=%d m169=%d\n%s", batch, i5, icon, strings.Join(text, " | "))
	}
}

// TestClearedBuffSlotFrameKeepsRunningBuff 两张清槽串帧（buffSlotFrame / buffSlotFrameExpiry）
// 在运行内功有常驻 buff 时，清槽 4 写回运行书 buff 的槽串；别的槽照清空。
func TestClearedBuffSlotFrameKeepsRunningBuff(t *testing.T) {
	s, pl, _ := newFacultyBuffFixture(t, 2, true)
	for name, clear := range map[string]func(slot int) []byte{
		"buffSlotFrame":       func(slot int) []byte { return s.buffSlotFrame(pl, slot, combatBuff{}, 0) },
		"buffSlotFrameExpiry": func(slot int) []byte { return s.buffSlotFrameExpiry(pl, slot, combatBuff{}, 0, 0) },
	} {
		if got := jmText(t, [][]byte{clear(4)}); got[0] != slot4OfRunning("1092", 1) {
			t.Fatalf("%s 清槽 4 = %s, want 运行书 buff 的槽串", name, got[0])
		}
		if got := jmText(t, [][]byte{clear(5)}); got[0] != "P[1/1]{BufferInfo5=}" {
			t.Fatalf("%s 清槽 5 = %s, want 空串", name, got[0])
		}
	}
}

// TestClearedBuffSlotFrameDoesNotLoadCatalog 清槽帧改写只读已装载的目录：施放期自身
// buff / 闪击通道那两处是持 combatState.mu 调的，不能在锁里探数据根、装载。目录没装载
// 时清槽 4 照常写空，调完目录仍是没装载；装载之后同一调用写出运行书 buff 的槽串。
func TestClearedBuffSlotFrameDoesNotLoadCatalog(t *testing.T) {
	s, pl, _ := newFacultyBuffFixture(t, 2, true)
	resetNeiGongCatalog() // 夹具装载过：清掉，模拟「还没装载」
	if got := jmText(t, [][]byte{s.buffSlotFrame(pl, 4, combatBuff{}, 0)}); got[0] != "P[1/1]{BufferInfo4=}" {
		t.Fatalf("目录没装载时清槽 4 = %s, want 空串", got[0])
	}
	if neiGongCatalogLoaded() != nil {
		t.Fatal("清槽帧不应触发内功目录装载")
	}
	s.neiGongCatalogOf()
	if got := jmText(t, [][]byte{s.buffSlotFrame(pl, 4, combatBuff{}, 0)}); got[0] != slot4OfRunning("1092", 1) {
		t.Fatalf("目录装载后清槽 4 = %s, want 运行书 buff 的槽串", got[0])
	}
}

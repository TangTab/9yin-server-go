package fssoloworld

// qinggong_test.go 大轻功链路回归（设计书 §十五 3b–3e）：217 三子令、链路帧序、
// 去重窗口、落地四判据、急降、施技打断、自机航点、两池、御风两段流、存档往返。

import (
	"encoding/binary"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// ---- 夹具 ----

// qgRushTestSkills 冲刺技能族（StaticData=9001 → CoolDownCategory 9100）。
const qgRushTestSkills = "" +
	"\t<Property ID=\"qgskill_gj_air_rush_1_typ1\" script=\"SkillNormal\" StaticData=\"9001\" ItemType=\"1000\" QTypeID=\"2\"/>\n" +
	"\t<Property ID=\"qgskill_gj_air_rush_2_typ1\" script=\"SkillNormal\" StaticData=\"9001\" ItemType=\"1000\" QTypeID=\"2\"/>\n" +
	"\t<Property ID=\"qgskill_gj_air_rush_3_typ1\" script=\"SkillNormal\" StaticData=\"9001\" ItemType=\"1000\" QTypeID=\"2\"/>\n"

// qgShareTables 大轻功 share 表（与 internal/qinggong 的合成树同源）。
var qgShareTables = map[string]string{
	"share/skill/qinggong/qgdefine.ini": strings.Join([]string{
		"[qinggong_9]\nName=轻身术\nType=9\nConsume=10\nCanDelete=1\n",
		"[qinggong_20]\nName=高阶轻功：大跳\nType=20\nConsume=25\nPara1=23\n",
		"[qinggong_21]\nType=21\nConsume=25\n",
		"[qinggong_22]\nType=22\nConsume=25\n",
		"[qinggong_23]\nType=23\nConsume=25\n",
		"[qinggong_24]\nName=滑翔\nType=24\nConsume=5\n",
		"[qinggong_25]\nName=急降\nType=25\nConsume=15\n",
	}, ""),
	"share/skill/qinggong/qgskill.ini": "" +
		"[QG_JH_gj_001]\nscript=QGSkill\nStaticData=1073\nItemType=1005\nQTypeID=5\nName=百鸟凌云\n" +
		"[QG_JH_gjskill_001]\nscript=QGSkill\nStaticData=7001\nItemType=1005\nQTypeID=5\nName=秘策\n" +
		"[QG_JH_gj_002]\nscript=QGSkill\nStaticData=1074\nItemType=1005\nQTypeID=5\nName=蝶恋花\n" +
		"[QG_JH_04_001]\nscript=QGSkill\nStaticData=4001\nItemType=1005\nQTypeID=5\nName=云龙折\n",
	"share/skill/qinggong/qgskillstatic.ini": "" +
		"[1073]\nMinVarPropNo=107301\nMaxVarPropNo=107301\nQingGongName=qinggong_gaojie\nQingGongType=21\n" +
		"[1074]\nMinVarPropNo=107401\nMaxVarPropNo=107401\nQingGongName=qinggong_gaojie\nQingGongType=21\n" +
		"[7001]\nMinVarPropNo=700101\nMaxVarPropNo=700105\nQingGongName=qinggong_gaojie\nQingGongType=20\n" +
		"[4001]\nMinVarPropNo=400101\nMaxVarPropNo=400105\nQingGongName=qinggong_4\nQingGongType=4\n",
	"share/skill/qinggong/qgskillprop.ini": "" +
		"[107301]\nLevel=1\n[107401]\nLevel=1\n[700101]\nLevel=1\nUpgradeExp=100\n[700102]\nLevel=2\n[700103]\nLevel=3\n[700104]\nLevel=4\n[700105]\nLevel=5\n[400101]\nLevel=1\n",
	"share/skill/qinggong/gj_qg_skill.ini": "" +
		"[QG]\nQG_JH_gj_001=qgskill_gj_air_rush_1_typ1\n[QG_TYPE]\nQG_JH_gj_001=1\n[QG_SKILL]\nr=qgskill_gj_air_rush_1_typ1\n",
	"share/skill/qinggong/qgactiverule.ini": "[ng_test]\nr=QG_JH_04_001\n",
	// 大轻功 buff 族（Buffer 对象行 → buff_static → Buff_VarProp 生命期行）。
	"ini/Skill/Buff_New/Buffer.xml": "" +
		"<?xml version=\"1.0\" encoding=\"utf-8\"?>\n<Object>\n" +
		"\t<Property ID=\"buf_qg_gliding\" StaticData=\"91001\"/>\n" +
		"\t<Property ID=\"buf_qg_dive\" StaticData=\"91002\"/>\n" +
		"\t<Property ID=\"buf_ride_yufeng\" StaticData=\"91003\"/>\n" +
		"\t<Property ID=\"buf_ride_yufeng_ready\" StaticData=\"91004\"/>\n" +
		"</Object>\n",
	"ini/Skill/buff_static.xml": "" +
		"<?xml version=\"1.0\" encoding=\"utf-8\"?>\n<Object>\n" +
		"\t<Property ID=\"91001\" Category=\"70\" MinVarPropNo=\"91001\" MaxVarPropNo=\"91001\"/>\n" +
		"\t<Property ID=\"91002\" Category=\"71\" MinVarPropNo=\"91002\" MaxVarPropNo=\"91002\"/>\n" +
		"\t<Property ID=\"91003\" Category=\"72\" MinVarPropNo=\"91003\" MaxVarPropNo=\"91003\"/>\n" +
		"\t<Property ID=\"91004\" Category=\"73\" MinVarPropNo=\"91004\" MaxVarPropNo=\"91004\"/>\n" +
		"</Object>\n",
	"ini/Skill/Buff_VarProp/Buffer.xml": "" +
		"<?xml version=\"1.0\" encoding=\"utf-8\"?>\n<Object>\n" +
		"\t<Property ID=\"91001\" LifeTime=\"30000\"/>\n" +
		"\t<Property ID=\"91002\" LifeTime=\"10000\"/>\n" +
		"\t<Property ID=\"91003\" LifeTime=\"600000\"/>\n" +
		"\t<Property ID=\"91004\" LifeTime=\"30000\"/>\n" +
		"</Object>\n",
}

// writeQingGongWorldTree 技能夹具（skilldata 手写树＋冲刺技能族）＋大轻功 share 表。
func writeQingGongWorldTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	src := filepath.Join("..", "skilldata", "testdata", "Skill")
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		text := string(data)
		if filepath.ToSlash(rel) == "Skill_New/SkillNormal.xml" {
			text = strings.Replace(text, "</Object>", qgRushTestSkills+"</Object>", 1)
		}
		dst := filepath.Join(root, "ini", "Skill", rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		return os.WriteFile(dst, []byte(text), 0o644)
	})
	if err != nil {
		t.Fatalf("拷技能夹具: %v", err)
	}
	for rel, content := range qgShareTables {
		dst := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// qgResetCatalogs 大轻功目录与技能目录都是进程级缓存：换数据根要强制重装。
func qgResetCatalogs() {
	qingGongCatalogOnce = sync.Once{}
	qingGongCatalogSet = nil
	qgBuffPacksCached = nil
	entergen.SetQingGongPacks(nil)
	cardResetSkillCatalog()
}

// qgFixture 已学 QG_JH_gj_001（单层 gaojie）与 gjskill_001（五层）的男号。
func qgFixture(t *testing.T) (*Server, *Player) {
	t.Helper()
	t.Setenv("NINEYIN_DATA_ROOT", writeQingGongWorldTree(t))
	qgResetCatalogs()
	t.Cleanup(func() {
		qgResetCatalogs()
		entergen.SetQingGongRowSource(nil)
		entergen.SetQingGongHighLearned(nil)
		entergen.SetQingGongActiveSource(nil)
		entergen.SetQingGongPacks(nil)
		entergen.SetSkillRowSource(nil)
		entergen.SetNormalAttackRowSource(nil)
	})
	s := newNpcTestServer(t)
	pl := s.players.AddPlayer(9, 0, "")
	pl.State, pl.haveRoleState, pl.entryReady = PlOnline, true, true
	pl.posSaveAt = time.Now().Add(time.Hour)
	pl.roleState.Sex = 1
	pl.roleState.QingGongCategories = []string{"qinggong_9"}
	pl.roleState.QingGongSkills = []string{"QG_JH_gj_001", "QG_JH_gjskill_001"}
	if s.qingGongCatalogOf() == nil {
		t.Fatal("大轻功目录应从夹具装载")
	}
	if s.skillCatalog() == nil {
		t.Fatal("技能目录应从夹具装载（冷却类别依赖它）")
	}
	return s, pl
}

// qgFakeTimers combatAfterFunc 替身：回调记账、手动触发。
type qgFakeTimers struct {
	cbs []func()
}

func (f *qgFakeTimers) install(t *testing.T) {
	t.Helper()
	prev := combatAfterFunc
	combatAfterFunc = func(time.Duration, func()) *time.Timer {
		timer := time.NewTimer(time.Hour)
		timer.Stop()
		return timer
	}
	// 包一层把回调记进来（替身先装住真实定时器不跑，再记账）。
	inner := combatAfterFunc
	combatAfterFunc = func(d time.Duration, run func()) *time.Timer {
		f.cbs = append(f.cbs, run)
		return inner(d, run)
	}
	t.Cleanup(func() { combatAfterFunc = prev })
}

func (f *qgFakeTimers) fire() int {
	cbs := f.cbs
	f.cbs = nil // 先清再跑：回调里再排的定时器留给下一次 fire
	for _, cb := range cbs {
		cb()
	}
	return len(cbs)
}

// fireOne 只触发最老的一个（读条 30ms 与 2s 两连排的场合逐个走）。
func (f *qgFakeTimers) fireOne() bool {
	if len(f.cbs) == 0 {
		return false
	}
	cb := f.cbs[0]
	f.cbs = f.cbs[1:]
	cb()
	return true
}

// ---- 小工具 ----

func qgCapture(t *testing.T, pl *Player, run func()) [][]byte {
	t.Helper()
	return captureTreasureFrames(t, pl, run)
}

func qgAction(name string, marker int32) entergen.CustomInbound {
	return entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: clientCustomQingGongAction}, {Type: 6, Text: name}, {Type: 2, Int32: marker},
	}}
}

func qgOp(sub int32, id string) entergen.CustomInbound {
	return entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: clientCustomQingGongOp}, {Type: 2, Int32: sub}, {Type: 6, Text: id},
	}}
}

func qgRushMsg(name string) entergen.CustomInbound {
	return entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: clientCustomQingGongOp}, {Type: 2, Int32: qgOpRush}, {Type: 6, Text: name},
		{Type: 5, Float64: 10.46},
	}}
}

// qgFrameOps 帧序速览（调试断言用）。
func qgFrameOps(frames [][]byte) string {
	var out []string
	for _, frame := range frames {
		switch frame[0] {
		case 0x10, 0x11, 0x13, 0x18, 0x21:
			out = append(out, fmt.Sprintf("%02X", frame[0]))
		case 0x1E:
			// 自定义消息包装：消息号在 TVarList 首值
			out = append(out, fmt.Sprintf("m%d", qgCustomID(frame)))
		default:
			out = append(out, fmt.Sprintf("%02X?", frame[0]))
		}
	}
	return strings.Join(out, " ")
}

// qgCustomID 自定义消息帧的首值消息号（0x1E TVarList；Type 2 首值）。
func qgCustomID(frame []byte) int32 {
	message, err := entergen.ParseCustomMessage(frame)
	if err != nil || len(message.Values) == 0 {
		return -1
	}
	v, ok := message.Values[0].ExactInt32()
	if !ok {
		return -1
	}
	return v
}

// qgFindCustom 帧序里首个该消息号的自定义帧索引。
func qgFindCustom(frames [][]byte, id int32) int {
	for i, frame := range frames {
		if len(frame) > 0 && frame[0] == 0x1E && qgCustomID(frame) == id {
			return i
		}
	}
	return -1
}

// qgCustomValues 自定义帧的值表。
func qgCustomValues(t *testing.T, frame []byte) []entergen.CustomInboundValue {
	t.Helper()
	message, err := entergen.ParseCustomMessage(frame)
	if err != nil {
		t.Fatalf("解析自定义帧: %v", err)
	}
	return message.Values
}

// qgPropFrames 0x10 属性帧 → 属性名值串表。
func qgPropFrames(t *testing.T, frames [][]byte) []map[string]string {
	t.Helper()
	var out []map[string]string
	for _, frame := range frames {
		if len(frame) < 12 || frame[0] != 0x10 {
			continue
		}
		out = append(out, cardFrameProps(t, frame))
	}
	return out
}

func qgPoolOf(pl *Player) int {
	pl.combat.mu.Lock()
	defer pl.combat.mu.Unlock()
	return pl.combat.qinggongGJ
}

func qgSetPool(pl *Player, v int) {
	pl.combat.mu.Lock()
	defer pl.combat.mu.Unlock()
	pl.combat.qinggongGJ, pl.combat.qinggongGJReady = v, true
}

// ---- 3b：217 三子令 ----

// qgRecordRowOf 0x11 / 0x12 / 0x13 记录帧的行号（三种帧都在偏移 12：0x11 是起始行、
// 0x12 是删的行、0x13 的 12 是格数——0x13 用 qgaGridRows）。
func qgRecordRowOf(frame []byte) int {
	return int(binary.LittleEndian.Uint16(frame[12:]))
}

func TestQingGongActiveOps(t *testing.T) {
	s, pl := qgFixture(t)
	st := &pl.roleState

	// 夹具已学 gj_001（本体 21）与 gjskill_001（秘策 20，被动）——客户端记录里 1 行被动。
	// 首次激活：0x11 追加到被动行之后（行 1），行体 [gj_001, 21]。
	frames := qgCapture(t, pl, func() { s.handleQingGongOp(pl, qgOp(1, "QG_JH_gj_001")) })
	if len(frames) != 1 || frames[0][0] != 0x11 || qgRecordRowOf(frames[0]) != 1 {
		t.Fatalf("首次激活应单帧 0x11 行 1: %s", qgFrameOps(frames))
	}
	if !strings.Contains(string(frames[0]), "QG_JH_gj_001") || frames[0][len(frames[0])-1] != 21 {
		t.Fatalf("激活行体 = %x", frames[0][16:])
	}
	if st.QingGongActive != "QG_JH_gj_001" {
		t.Fatalf("激活态 = %q", st.QingGongActive)
	}
	// 重复激活同一 id 不发帧。
	frames = qgCapture(t, pl, func() { s.handleQingGongOp(pl, qgOp(1, "QG_JH_gj_001")) })
	if len(frames) != 0 {
		t.Fatalf("重复激活应零帧: %s", qgFrameOps(frames))
	}
	// 被动（秘策）不占激活位：激活它零帧、不改激活态。
	frames = qgCapture(t, pl, func() { s.handleQingGongOp(pl, qgOp(1, "QG_JH_gjskill_001")) })
	if len(frames) != 0 || st.QingGongActive != "QG_JH_gj_001" {
		t.Fatalf("被动不应可激活: %s active=%s", qgFrameOps(frames), st.QingGongActive)
	}
	// 未学的拒绝。
	frames = qgCapture(t, pl, func() { s.handleQingGongOp(pl, qgOp(1, "QG_JH_gj_006")) })
	if len(frames) != 0 || st.QingGongActive != "QG_JH_gj_001" {
		t.Fatalf("未学技能应拒绝且不改激活态: %s active=%s", qgFrameOps(frames), st.QingGongActive)
	}
	// 关闭：0x12 删掉激活行（行 1），记录回到只剩被动行。
	frames = qgCapture(t, pl, func() { s.handleQingGongOp(pl, qgOp(2, "QG_JH_gj_001")) })
	if len(frames) != 1 || frames[0][0] != 0x12 || qgRecordRowOf(frames[0]) != 1 {
		t.Fatalf("关闭应单帧 0x12 行 1: %s", qgFrameOps(frames))
	}
	if st.QingGongActive != "" {
		t.Fatal("关闭后激活态应清空")
	}
	// 没有激活行时关闭：零帧。
	frames = qgCapture(t, pl, func() { s.handleQingGongOp(pl, qgOp(2, "QG_JH_gj_001")) })
	if len(frames) != 0 {
		t.Fatalf("未激活时关闭应零帧: %s", qgFrameOps(frames))
	}
	// 遗忘：QG_JH_* 在 qgdefine 无节 → 拒绝。
	frames = qgCapture(t, pl, func() { s.handleQingGongOp(pl, qgOp(7, "QG_JH_gj_001")) })
	if len(frames) != 0 || len(st.QingGongSkills) != 2 {
		t.Fatalf("QG_JH_* 遗忘应拒绝: %s", qgFrameOps(frames))
	}
	// 遗忘 qinggong_9（CanDelete=1 且已学类别）→ 0x12 删行。
	frames = qgCapture(t, pl, func() { s.handleQingGongOp(pl, qgOp(7, "qinggong_9")) })
	if len(frames) != 1 || frames[0][0] != 0x12 {
		t.Fatalf("遗忘 qinggong_9 应单帧 0x12: %s", qgFrameOps(frames))
	}
	if len(st.QingGongCategories) != 0 {
		t.Fatalf("类别应清: %v", st.QingGongCategories)
	}
}

// TestQingGongActiveSwitchInPlace 压实行集上的激活位操作：首次激活追加末行；切换
// 0x13 就地改这一行（被动行号不动）；激活期间学被动，新行插在激活行之前（激活行
// 往后顶一格）；关闭删掉这一行——每一步之后客户端记录都等于「按当前档重登的整块」。
func TestQingGongActiveSwitchInPlace(t *testing.T) {
	s, pl := qgFixture(t)
	st := &pl.roleState
	st.QingGongSkills = []string{"QG_JH_gj_001", "QG_JH_gj_002"} // 两个本体、没有被动
	activate := func(id string) [][]byte {
		return qgCapture(t, pl, func() { s.handleQingGongOp(pl, qgOp(1, id)) })
	}
	// 首次激活：追加行 0。
	frames := activate("QG_JH_gj_001")
	if len(frames) != 1 || frames[0][0] != 0x11 || qgRecordRowOf(frames[0]) != 0 {
		t.Fatalf("首次激活应追加行 0: %s", qgFrameOps(frames))
	}
	// 切换到另一个本体：0x13 就地改行 0。
	frames = activate("QG_JH_gj_002")
	if len(frames) != 1 || frames[0][0] != 0x13 || qgaGridRows(frames)[0] != 0 {
		t.Fatalf("切换应单帧 0x13 行 0: %s", qgFrameOps(frames))
	}
	if !strings.Contains(string(frames[0]), "QG_JH_gj_002") || frames[0][len(frames[0])-1] != 21 {
		t.Fatalf("覆写行体 = %x", frames[0][16:])
	}
	if st.QingGongActive != "QG_JH_gj_002" {
		t.Fatalf("激活态 = %q", st.QingGongActive)
	}
	// 激活期间学被动 QG_JH_04_001：记录行插在行 0（激活行之前）。
	skill, ok := qingGongCatalogSet.Skill("QG_JH_04_001")
	if !ok {
		t.Fatal("夹具应有 QG_JH_04_001")
	}
	frames = qgCapture(t, pl, func() { s.sendFrames(pl, s.qgLearnSkill(pl, skill.ID, skill, true)) })
	var add []byte
	for _, frame := range frames {
		if frame[0] == 0x11 {
			add = frame
		}
	}
	if add == nil || qgRecordRowOf(add) != 0 {
		t.Fatalf("学被动应在行 0 插记录行: %s", qgFrameOps(frames))
	}
	if rows := qgActiveRows(st); len(rows) != 2 || rows[0].ConfigID != "QG_JH_04_001" || rows[1].ConfigID != "QG_JH_gj_002" {
		t.Fatalf("行集 = %+v（被动在前、激活行末行）", rows)
	}
	// 再切换回 gj_001：0x13 改行 1（激活行已被被动顶到行 1）。
	frames = activate("QG_JH_gj_001")
	if len(frames) != 1 || frames[0][0] != 0x13 || qgaGridRows(frames)[0] != 1 {
		t.Fatalf("切换应改行 1: %s", qgFrameOps(frames))
	}
	// 关闭：删行 1，记录回到 [04_001|4]。
	frames = qgCapture(t, pl, func() { s.handleQingGongOp(pl, qgOp(2, "QG_JH_gj_001")) })
	if len(frames) != 1 || frames[0][0] != 0x12 || qgRecordRowOf(frames[0]) != 1 {
		t.Fatalf("关闭应删行 1: %s", qgFrameOps(frames))
	}
	if rows := qgActiveRows(st); len(rows) != 1 || rows[0].ConfigID != "QG_JH_04_001" {
		t.Fatalf("关闭后行集 = %+v", rows)
	}
}

// ---- 3a-2：登录整块（压实行集）与高阶池 ----

func TestQingGongActiveRecPush(t *testing.T) {
	s, pl := qgFixture(t)
	ident := pl.wireIdent()
	block := func() []byte {
		t.Helper()
		frames, err := entergen.QingGongActiveRecFrames(ident.objectID, ident.ownerID, pl.roleState)
		if err != nil || len(frames) > 1 {
			t.Fatalf("整块应 0 或 1 张 0x11 多行帧: %d err=%v", len(frames), err)
		}
		if len(frames) == 0 {
			return nil
		}
		return frames[0]
	}
	// 夹具：gjskill_001（秘策 20）被动一行；未激活 → 只有这一行。
	frame := block()
	if frame == nil || frame[0] != 0x11 || binary.LittleEndian.Uint16(frame[14:16]) != 1 {
		t.Fatalf("未激活应一张 0x11 一行: %x", frame)
	}
	if !strings.Contains(string(frame), "QG_JH_gjskill_001") || frame[len(frame)-1] != 20 {
		t.Fatalf("被动行 [gjskill_001, 20] = %x", frame[16:])
	}
	// 激活 gj_001（21）：末行。
	pl.roleState.QingGongActive = "QG_JH_gj_001"
	frame = block()
	if binary.LittleEndian.Uint16(frame[14:16]) != 2 {
		t.Fatalf("行数 = %d, want 2（压实：1 被动 + 1 激活）", binary.LittleEndian.Uint16(frame[14:16]))
	}
	if !strings.Contains(string(frame), "QG_JH_gjskill_001") || !strings.Contains(string(frame), "QG_JH_gj_001") ||
		frame[len(frame)-1] != 21 {
		t.Fatal("被动行与激活行都应在，激活的大轻功末行 col1=21")
	}
	// 什么都没学：零帧（官服新号没有这张表的帧）。
	pl.roleState.QingGongSkills, pl.roleState.QingGongActive = nil, ""
	if frame = block(); frame != nil {
		t.Fatalf("空行集应零帧: %x", frame)
	}
	// 整块在进场帧里由挂载计划发、紧跟 QingGongRec（位与去重见 qinggongaudit_test
	// TestQingGongCatalogReadyAtEntry ④ 与 entergen TestMountSequenceActiveAfterRec）。
	pl.roleState.QingGongSkills = []string{"QG_JH_gj_001", "QG_JH_gjskill_001"}
	pl.roleState.QingGongActive = "QG_JH_gj_001"
	pre, err := entergen.PreReadyFrames(s.enterContext(pl, false), time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	activeRec := clientdata.MustRecordIndexByName("ActiveQGSkillRec")
	blocks := 0
	for _, frame := range pre {
		if frame[0] == 0x11 && binary.LittleEndian.Uint16(frame[10:12]) == activeRec {
			blocks++
		}
	}
	if blocks != 1 {
		t.Fatalf("进场帧里 ActiveQGSkillRec 整块应恰好一张，得 %d", blocks)
	}
	// 高阶池三帧：GJQingGongPoint / Max 同帧；秘策学了才有 MaxAdd。
	frames := qgCapture(t, pl, func() { s.pushQingGongVitals(pl) })
	if len(frames) != 1 || frames[0][0] != 0x10 {
		t.Fatalf("高阶池应一张 0x10: %s", qgFrameOps(frames))
	}
	props := cardFrameProps(t, frames[0])
	if props["GJQingGongPoint"] != "170" {
		t.Fatalf("GJQingGongPoint = %s（gjskill_001 缺省 1 层 → 上限 170 且首拍置满）", props["GJQingGongPoint"])
	}
	if props["MaxGJQingGongPointAdd"] != "20" {
		t.Fatalf("MaxGJQingGongPointAdd = %s, want 20", props["MaxGJQingGongPointAdd"])
	}
	// 没学秘策：上限加成 0，这一位不发（官服大号登录没有 MaxGJQingGongPointAdd）。
	pl.roleState.QingGongSkills = []string{"QG_JH_gj_001"}
	qgSetPool(pl, 150)
	frames = qgCapture(t, pl, func() { s.pushQingGongVitals(pl) })
	props = cardFrameProps(t, frames[0])
	if _, ok := props["MaxGJQingGongPointAdd"]; ok || props["GJQingGongPoint"] != "150" {
		t.Fatalf("没学秘策不应发 MaxGJQingGongPointAdd: %v", props)
	}
	if got := s.qgGJMax(&pl.roleState); got != 150 {
		t.Fatalf("没学秘策高阶池上限 = %d, want 150", got)
	}
}

func TestQingGongStateJSON(t *testing.T) {
	st := rolestate.RoleState{
		QingGongLevel:  map[string]int32{"QG_JH_gjskill_001": 3},
		QingGongActive: "QG_JH_gj_001",
	}
	data, err := rolestate.MarshalRoleState(st)
	if err != nil {
		t.Fatal(err)
	}
	back, err := rolestate.UnmarshalRoleState(data)
	if err != nil {
		t.Fatal(err)
	}
	if back.QingGongLevel["QG_JH_gjskill_001"] != 3 || back.QingGongActive != "QG_JH_gj_001" {
		t.Fatalf("JSON 往返: %+v", back)
	}
}

// ---- 3d：链路 ----

func TestQingGongRiseAccept(t *testing.T) {
	s, pl := qgFixture(t)
	qgSetPool(pl, 150)
	// 腾跃：扣点单属性帧＋速度对（没有 700/623 信号组，不删滑翔 buff）。
	frames := qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_20", 0)) })
	if len(frames) != 3 {
		t.Fatalf("腾跃应发点数帧＋速度对三帧: %s", qgFrameOps(frames))
	}
	for _, frame := range frames {
		props := cardFrameProps(t, frame)
		if len(props) != 1 {
			t.Fatalf("腾跃帧应是单属性: %v", props)
		}
		for _, key := range mapKeys(props) {
			if key != "GJQingGongPoint" && key != "MoveSpeed" && key != "RunSpeedAdd" {
				t.Fatalf("腾跃不应发 %s（没有 700/623 信号组）: %v", key, props)
			}
		}
	}
	if got := qgPoolOf(pl); got != 125 {
		t.Fatalf("腾跃扣 25，池 = %d", got)
	}
	link := qgLinkOf(pl)
	if link.curType != 20 || link.stage != 0 {
		t.Fatalf("链首 = %d/%d, want 20/0", link.curType, link.stage)
	}
	// 点不足：拒绝（不回满）。
	qgSetPool(pl, 10)
	frames = qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_20", 0)) })
	if len(frames) != 0 || qgPoolOf(pl) != 10 {
		t.Fatalf("池不足应零帧不扣点: %s pool=%d", qgFrameOps(frames), qgPoolOf(pl))
	}
}

func mapKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestQingGongRushSegment(t *testing.T) {
	s, pl := qgFixture(t)
	timers := &qgFakeTimers{}
	timers.install(t)
	qgSetPool(pl, 150)
	link := qgLinkOf(pl)
	link.curType, link.stage = 20, 0 // 已腾跃

	// 217 子令 6：客户端统一上报 rush_1，服务端改写为 rush_1（首段）。
	frames := qgCapture(t, pl, func() {
		s.handleQingGongOp(pl, qgRushMsg("qgskill_gj_air_rush_1_typ1"))
	})
	ops := qgFrameOps(frames)
	// 段开始组核心逐帧：CurSkillID → CurIsAirSkill → CurSkillTarget → 冷却行
	//（0x11+0x13×4）→ GJQingGongPoint → AdvancedQGFlyRushs → m337 → m20 →
	// m586/645/646/m750[20] → 速度对。
	for _, want := range []string{"m337", "m20", "m586", "m645", "m646", "m750"} {
		if qgFindCustom(frames, qgMsgIDOf(want)) < 0 {
			t.Fatalf("段开始组缺 %s: %s", want, ops)
		}
	}
	if idx337, idx20 := qgFindCustom(frames, 337), qgFindCustom(frames, 20); idx337 < 0 || idx20 < idx337 {
		t.Fatalf("m337 应在 m20 前一瞬: %s", ops)
	}
	// 属性帧断言。
	var sawSkillID, sawAirSkill, sawRushes bool
	for _, props := range qgPropFrames(t, frames) {
		if props["CurSkillID"] == "qgskill_gj_air_rush_1_typ1" {
			sawSkillID = true
		}
		if props["CurIsAirSkill"] == "2" {
			sawAirSkill = true
		}
		if props["AdvancedQGFlyRushs"] == "1" {
			sawRushes = true
		}
	}
	if !sawSkillID || !sawAirSkill || !sawRushes {
		t.Fatalf("段开始组属性帧缺件: skill=%t air=%t rushes=%t", sawSkillID, sawAirSkill, sawRushes)
	}
	// 冷却行 36：0x11 零行（补 36 行空行后插入）＋ 0x13×4。
	var inserts, grids int
	for _, frame := range frames {
		switch frame[0] {
		case 0x11:
			inserts++
		case 0x13:
			grids++
		}
	}
	if inserts < 36 || grids < 4 {
		t.Fatalf("冷却行 36 应补空行＋四格（0x11=%d 0x13=%d）: %s", inserts, grids, ops)
	}
	if got := qgPoolOf(pl); got != 125 { // 本用例直接从腾跃态进段：只扣段 25
		t.Fatalf("段扣 25，池 = %d", got)
	}
	if link.curType != 21 || link.stage != 1 || link.rushName != "qgskill_gj_air_rush_1_typ1" {
		t.Fatalf("链状态 = %d/%d %s", link.curType, link.stage, link.rushName)
	}
	// 900ms 去重窗口：立即重复上报 → 忽略，不扣点不应答。
	frames = qgCapture(t, pl, func() {
		s.handleQingGongOp(pl, qgRushMsg("qgskill_gj_air_rush_1_typ1"))
	})
	if len(frames) != 0 || qgPoolOf(pl) != 125 {
		t.Fatalf("去重窗口内应零帧不扣点: %s pool=%d", qgFrameOps(frames), qgPoolOf(pl))
	}
	// 段结束定时器兜底：触发 → 段结束组（m205、CurSkillID=""、滑翔 add、
	// CurSkillTarget=0）＋ m750[24]；链状态 → 24（段位保持）。
	endFrames := qgCapture(t, pl, func() { timers.fire() })
	ops = qgFrameOps(endFrames)
	if qgFindCustom(endFrames, 205) < 0 {
		t.Fatalf("段结束组缺 m205: %s", ops)
	}
	sawSkillID = false
	sawAirSkill = false
	for _, props := range qgPropFrames(t, endFrames) {
		if v, ok := props["CurSkillID"]; ok && v == "" {
			sawSkillID = true
		}
		if props["CurIsAirSkill"] == "0" {
			sawAirSkill = true
		}
	}
	if !sawSkillID || !sawAirSkill {
		t.Fatalf("段结束组应清 CurSkillID/CurIsAirSkill: %s", ops)
	}
	// 滑翔 buff 的 m169 加帧（0 挂）＋槽串帧（0x10 BufferInfoN）。
	sawGliding := false
	for _, frame := range endFrames {
		if frame[0] == 0x1E && qgCustomID(frame) == 169 {
			values := qgCustomValues(t, frame)
			if len(values) >= 2 && values[1].Int32 == 0 && values[2].Text == buffQGGliding {
				sawGliding = true
			}
		}
	}
	if !sawGliding {
		t.Fatalf("段结束组应挂滑翔 buff: %s", ops)
	}
	if !s.qgHasBuff(pl, buffQGGliding) {
		t.Fatal("滑翔 buff 应进账本")
	}
	// m750[24] 在段结束组之后单独发。
	if idx := qgFindCustom(endFrames, 750); idx < 0 {
		t.Fatalf("缺 m750[24]: %s", ops)
	} else if values := qgCustomValues(t, endFrames[idx]); len(values) < 2 || values[1].Int32 != 24 {
		t.Fatalf("m750 应带 24: %v", values)
	}
	if link.curType != 24 || link.stage != 1 {
		t.Fatalf("段结束后链状态 = %d/%d, want 24/1", link.curType, link.stage)
	}
	// 退出滑翔（216 qinggong_24 0 且 curType==24）→ 链清空应答。段接受后
	// 1.5s 内的 20/24 上报会被规则 2 吞掉（回落状态上报），先出窗。
	link.lastRushAccept = time.Now().Add(-2 * time.Second)
	clearFrames := qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_24", 0)) })
	ops = qgFrameOps(clearFrames)
	if qgFindCustom(clearFrames, 750) < 0 {
		t.Fatalf("链清空应答缺 m750[0]: %s", ops)
	}
	for _, props := range qgPropFrames(t, clearFrames) {
		if v, ok := props["AdvancedQGFlyRushs"]; ok && v != "0" {
			t.Fatalf("链清空应清段数（got %s）: %s", v, ops)
		}
	}
	if link.curType != 0 || link.stage != 0 {
		t.Fatalf("链清空后 = %d/%d", link.curType, link.stage)
	}
	if s.qgHasBuff(pl, buffQGGliding) {
		t.Fatal("滑翔 buff 应随链清空摘除")
	}
}

func qgMsgIDOf(name string) int32 {
	var id int32
	if _, err := fmt.Sscanf(name, "m%d", &id); err != nil {
		return -1
	}
	return id
}

// 段间腾跃与二段：段位保持推进。
func TestQingGongRushStage2(t *testing.T) {
	s, pl := qgFixture(t)
	timers := &qgFakeTimers{}
	timers.install(t)
	qgSetPool(pl, 150)
	link := qgLinkOf(pl)
	link.curType, link.stage, link.typ = 24, 1, 1
	link.lastRushAccept = time.Now().Add(-2 * time.Second) // 出去重窗口
	frames := qgCapture(t, pl, func() {
		s.handleQingGongOp(pl, qgRushMsg("qgskill_gj_air_rush_1_typ1"))
	})
	if len(frames) == 0 {
		t.Fatal("二段应受理")
	}
	// 服务端段位＋1：段名改写成 rush_2。
	saw := false
	for _, props := range qgPropFrames(t, frames) {
		if props["CurSkillID"] == "qgskill_gj_air_rush_2_typ1" {
			saw = true
		}
		if props["AdvancedQGFlyRushs"] == "2" {
			saw = true
		}
	}
	if !saw {
		t.Fatalf("二段应改写段号: %s", qgFrameOps(frames))
	}
	if link.stage != 2 || link.curType != 22 {
		t.Fatalf("链状态 = %d/%d, want 22/2", link.curType, link.stage)
	}
}

// 滑翔迟到上报（curType==0）应忽略——不扣点。
func TestQingGongLateGlideIgnored(t *testing.T) {
	s, pl := qgFixture(t)
	qgSetPool(pl, 150)
	frames := qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_24", 0)) })
	if len(frames) != 0 || qgPoolOf(pl) != 150 {
		t.Fatalf("迟到滑翔上报应忽略: %s pool=%d", qgFrameOps(frames), qgPoolOf(pl))
	}
}

// 急降：无御风真身且宽限已过 → 拒绝；宽限内 → 受理（buff 挂上）。
func TestQingGongDiveGate(t *testing.T) {
	s, pl := qgFixture(t)
	qgSetPool(pl, 150)
	link := qgLinkOf(pl)
	link.curType, link.stage = 24, 1
	frames := qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_25", 1)) })
	if len(frames) != 0 {
		t.Fatalf("无御风真身应拒绝急降: %s", qgFrameOps(frames))
	}
	// 御风结束后的 3 秒宽限。
	link.yufengGraceAt = time.Now().Add(2 * time.Second)
	frames = qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_25", 1)) })
	if len(frames) == 0 || !s.qgHasBuff(pl, buffQGDive) {
		t.Fatalf("宽限内应受理急降并挂 buff: %s", qgFrameOps(frames))
	}
	if got := qgPoolOf(pl); got != 135 {
		t.Fatalf("急降扣 15，池 = %d", got)
	}
	if link.curType != 25 {
		t.Fatalf("急降后 curType = %d", link.curType)
	}
	// 按住重复上报：重发急降组但不扣点。
	frames = qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_25", 1)) })
	if len(frames) == 0 || qgPoolOf(pl) != 135 {
		t.Fatalf("按住上报应重发不扣点: %s pool=%d", qgFrameOps(frames), qgPoolOf(pl))
	}
	// 松开（marker 0）：无条件补删。
	frames = qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_25", 0)) })
	removed := false
	for _, frame := range frames {
		if frame[0] == 0x1E && qgCustomID(frame) == 169 {
			values := qgCustomValues(t, frame)
			if len(values) >= 3 && values[1].Int32 == 1 && values[2].Text == buffQGDive {
				removed = true
			}
		}
	}
	if !removed || s.qgHasBuff(pl, buffQGDive) {
		t.Fatalf("松开应删急降 buff: %s", qgFrameOps(frames))
	}
}

// 施技打断：链清空＋滑翔 buff 摘。
func TestQingGongSkillBreak(t *testing.T) {
	s, pl := qgFixture(t)
	link := qgLinkOf(pl)
	link.curType, link.stage = 24, 2
	qgSetPool(pl, 100)
	// 直接挂一个滑翔 buff（走通用路径）。
	s.sendFrames(pl, s.qgAddBuffFrames(pl, buffQGGliding, glidingBuffMS, 1))
	if !s.qgHasBuff(pl, buffQGGliding) {
		t.Fatal("前置：滑翔 buff 应在身")
	}
	frames := qgCapture(t, pl, func() { s.breakQingGongForSkill(pl) })
	if len(frames) == 0 || link.curType != 0 || s.qgHasBuff(pl, buffQGGliding) {
		t.Fatalf("施技应清链清 buff: %s cur=%d", qgFrameOps(frames), link.curType)
	}
}

// 缓降不在身的轻身术松开（216 qinggong_9 0）零应答、不清链（官服 5 份有轻身术上报的抓包：
// 不在身 9/9 零应答）。清链的是其余非链动作的松开＝初级轻功开始（qinggonghold_test.go）。
func TestQingGongStrayLightReleaseKeepsChain(t *testing.T) {
	s, pl := qgFixture(t)
	link := qgLinkOf(pl)
	link.curType, link.stage = 24, 1
	frames := qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_9", 0)) })
	if len(frames) != 0 || link.curType != 24 || link.stage != 1 {
		t.Fatalf("缓降不在身的松开应零应答、不清链: %s cur=%d stage=%d", qgFrameOps(frames), link.curType, link.stage)
	}
}

// 冲刺窗口（qinggongLink.qgInRushWindow，规则 2）：段活跃时、以及段被清后距段接受不足 1.5s
// 时，qinggong_20 / 24 的 marker 0 都是「被打断的旧动作回落」而不是动画播完，忽略；出窗才是
// 恢复帧。2026-12-15 审查补：窗口判据抽成方法后规则 2 与轻身术的按下上报共用，此前规则 2
// 没有直接用例。
func TestQingGongRushWindowIgnoresResumeReports(t *testing.T) {
	s, pl := qgFixture(t)
	timers := &qgFakeTimers{}
	timers.install(t)
	qgSetPool(pl, 150)
	link := qgLinkOf(pl)
	for _, action := range []string{"qinggong_20", "qinggong_24"} {
		// 段活跃（21＝一段冲刺）：距段接受已过 1.5s 也算窗口内。
		link.curType, link.stage = 21, 1
		link.lastRushAccept = time.Now().Add(-2 * time.Second)
		frames := qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction(action, 0)) })
		if len(frames) != 0 || link.curType != 21 {
			t.Fatalf("冲刺段活跃时 %s 0 应忽略: %s cur=%d", action, qgFrameOps(frames), link.curType)
		}
		// 段已清、距段接受不足 1.5s：仍忽略。
		link.curType, link.stage = 0, 0
		link.lastRushAccept = time.Now()
		frames = qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction(action, 0)) })
		if len(frames) != 0 || link.curType != 0 {
			t.Fatalf("段接受后 1.5s 内 %s 0 应忽略: %s cur=%d", action, qgFrameOps(frames), link.curType)
		}
		// 出窗：恢复帧照收（腾跃上报→腾跃；滑翔上报在腾跃态→进滑翔）。
		link.lastRushAccept = time.Now().Add(-2 * time.Second)
		if action == "qinggong_24" {
			link.curType, link.stage = 20, 0
		}
		frames = qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction(action, 0)) })
		if len(frames) == 0 || link.curType == 0 {
			t.Fatalf("出窗后 %s 0 应受理: %s cur=%d", action, qgFrameOps(frames), link.curType)
		}
		link.curType, link.stage = 0, 0
	}
}

// ---- 落地四判据 ----

// qgMoveMsg 一条 msg15 的值表。
func qgMoveMsg(moveID, state int32, x, y, z, destX, destZ, speed float64) entergen.CustomInbound {
	f64 := func(v float64) entergen.CustomInboundValue { return entergen.CustomInboundValue{Type: 5, Float64: v} }
	i32 := func(v int32) entergen.CustomInboundValue { return entergen.CustomInboundValue{Type: 2, Int32: v} }
	return entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		i32(clientCustomMovementUpload), i32(moveID), i32(state), f64(x), f64(y), f64(z), f64(destX), f64(destZ), f64(speed), f64(1.0),
	}}
}

func TestQingGongLandingWalk(t *testing.T) {
	s, pl := qgFixture(t)
	link := qgLinkOf(pl)
	link.curType, link.stage = 24, 1
	link.lastRushAccept = time.Now().Add(-3 * time.Second) // 出静默期
	frames := qgCapture(t, pl, func() {
		s.qingGongOnMovement(pl, qgMoveMsg(0x4C00, 7, 100, 5, 100, 101, 100.01, 3))
	})
	if len(frames) == 0 || link.curType != 0 {
		t.Fatalf("判据 1（行走帧快路径）应清链: %s", qgFrameOps(frames))
	}
}

func TestQingGongLandingSilenceGuard(t *testing.T) {
	s, pl := qgFixture(t)
	link := qgLinkOf(pl)
	link.curType, link.stage = 24, 1
	link.lastRushAccept = time.Now() // 刚接受 → 1.5s 内不判
	frames := qgCapture(t, pl, func() {
		s.qingGongOnMovement(pl, qgMoveMsg(0x4C00, 7, 100, 5, 100, 101, 100.01, 3))
	})
	if link.curType != 24 {
		t.Fatalf("静默期内不应判落地: %s", qgFrameOps(frames))
	}
	for _, frame := range frames { // 静默期允许的只有自机航点回推
		if frame[0] != 0x21 {
			t.Fatalf("静默期不应有落地清链帧: %s", qgFrameOps(frames))
		}
	}
}

func TestQingGongLandingDescentStop(t *testing.T) {
	s, pl := qgFixture(t)
	link := qgLinkOf(pl)
	link.curType, link.stage = 24, 2
	link.lastRushAccept = time.Now().Add(-5 * time.Second)
	// 先建立 lastPos 基线（链活跃期间喂第一帧）。
	s.qingGongOnMovement(pl, qgMoveMsg(0, 5, 100, 100, 100, 0, 0, 0))
	if link.curType != 24 {
		t.Fatal("前置帧不应清链")
	}
	// 高度 100 → 一帧 Δy=-1（进入下降态）→ 三帧 Δy∈(-0.25,0.8) → 触地。
	for _, y := range []float64{99, 98.9, 99.1, 99.0} {
		s.qingGongOnMovement(pl, qgMoveMsg(0, 5, 100, y, 100, 0, 0, 0))
	}
	if link.curType != 0 {
		t.Fatalf("判据 4（下降截停）应清链: cur=%d descending=%t flat=%d", link.curType, link.descending, link.flatRun)
	}
	// 重新起跳（Δy ≥ +0.8）退出下降态：不触地。
	link.curType, link.stage, link.descending, link.flatRun = 24, 1, true, 2
	link.lastRushAccept = time.Now().Add(-5 * time.Second)
	s.qingGongOnMovement(pl, qgMoveMsg(0, 5, 100, 120, 100, 0, 0, 0)) // Δy=+21 → 起跳
	s.qingGongOnMovement(pl, qgMoveMsg(0, 5, 100, 120.1, 100, 0, 0, 0))
	s.qingGongOnMovement(pl, qgMoveMsg(0, 5, 100, 120.2, 100, 0, 0, 0))
	if link.curType != 24 {
		t.Fatal("重新起跳后不应触地")
	}
}

// 地面基准：空中心跳（moveID 高位 0xA0000000）不污染基准。
func TestQingGongGroundBaseline(t *testing.T) {
	s, pl := qgFixture(t)
	link := qgLinkOf(pl)
	feed := func(moveID int32, y float64, gap time.Duration) {
		link.heartbeatAt = time.Now().Add(-gap)
		s.qingGongOnMovement(pl, qgMoveMsg(moveID, 5, 100, y, 100, 0, 0, 0))
	}
	airID := int32(-0x5FFFB400)     // = 0xA0004C00（空中缓降 moveID 高位 0xA0000000）
	feed(airID, 80, 10*time.Second) // 空中：不记基准
	if link.groundSeen {
		t.Fatal("空中心跳不应记地面基准")
	}
	feed(0x4C00, 5.2, 10*time.Second) // 地面站定：记基准
	if !link.groundSeen || link.groundY != 5.2 {
		t.Fatalf("地面基准 = %t/%.2f", link.groundSeen, link.groundY)
	}
}

// 自机航点：飞行窗口内 0x21 回推（DestY 取负、Extra=moveID）。
func TestQingGongSelfWaypoint(t *testing.T) {
	s, pl := qgFixture(t)
	link := qgLinkOf(pl)
	link.curType, link.stage = 20, 0
	frames := qgCapture(t, pl, func() {
		s.qingGongOnMovement(pl, qgMoveMsg(0x20010005, 5, 100, 60, 100, 110, 60.01, 90))
	})
	var waypoint []byte
	for _, frame := range frames {
		if frame[0] == 0x21 {
			waypoint = frame
			break
		}
	}
	if waypoint == nil {
		t.Fatalf("飞行窗口内应回推 0x21: %s", qgFrameOps(frames))
	}
	if len(waypoint) < 3+44 {
		t.Fatalf("0x21 帧长 = %d", len(waypoint))
	}
	// DestY 取负（客户端要负 Y 才显示向上）；条目布局 obj@3 own@7 x@11 y@15。
	destY := mathFloat32(waypoint[15:19])
	if destY >= 0 {
		t.Fatalf("DestY 应取负: %.2f", destY)
	}
	if destX := mathFloat32(waypoint[11:15]); destX < 100 {
		t.Fatalf("DestX = %.2f（应取目标点）", destX)
	}
}

func mathFloat32(b []byte) float32 {
	return math.Float32frombits(binary.LittleEndian.Uint32(b))
}

// 入场信号：链首腾跃 + 帧参数带 int 20 → 586/645/646/750[20]（228 默认关）。
func TestQingGongEntrySignal(t *testing.T) {
	s, pl := qgFixture(t)
	link := qgLinkOf(pl)
	link.curType, link.stage = 20, 0
	msg := qgMoveMsg(0x70010005, 5, 100, 60, 100, 110, 60, 90)
	msg.Values = append(msg.Values, entergen.CustomInboundValue{Type: 2, Int32: 20})
	frames := qgCapture(t, pl, func() { s.qingGongOnMovement(pl, msg) })
	for _, id := range []int32{586, 645, 646, 750} {
		if qgFindCustom(frames, id) < 0 {
			t.Fatalf("入场信号组缺 m%d: %s", id, qgFrameOps(frames))
		}
	}
	// 2026-12-14 起 m228 [19][20][6] 默认开（客户端要靠 228=6 走 EnterQingGong
	// 进「0x21 喂位移」的飞行态，否则滑翔漂移不吃方向键——会话 62942 取证）。
	saw19, saw20, saw6 := false, false, false
	for _, frame := range frames {
		if len(frame) > 0 && frame[0] == 0x1E && qgCustomID(frame) == 228 {
			for _, value := range qgCustomValues(t, frame) {
				switch v, _ := value.ExactInt32(); v {
				case 19:
					saw19 = true
				case 20:
					saw20 = true
				case 6:
					saw6 = true
				}
			}
		}
	}
	if !saw19 || !saw20 || !saw6 {
		t.Fatalf("入场信号组缺 m228 [19][20][6]: 19=%v 20=%v 6=%v: %s", saw19, saw20, saw6, qgFrameOps(frames))
	}
	// 2 秒去重：紧跟的第二帧带 int 20 也不重发（重复下发会把客户端反复切进冲刺）。
	frames2 := qgCapture(t, pl, func() { s.qingGongOnMovement(pl, msg) })
	if qgFindCustom(frames2, 228) >= 0 {
		t.Fatal("m228 指令组应 2 秒去重")
	}
	saw := false
	for _, props := range qgPropFrames(t, frames) {
		if props["AdvancedJumpSpeed"] == "23" {
			saw = true
		}
	}
	if !saw {
		t.Fatalf("入场信号组应带 AdvancedJumpSpeed=23: %s", qgFrameOps(frames))
	}
	// 2 秒去重。
	msg2 := qgMoveMsg(0x70010005, 5, 100, 60, 100, 110, 60, 90)
	msg2.Values = append(msg2.Values, entergen.CustomInboundValue{Type: 2, Int32: 20})
	frames = qgCapture(t, pl, func() { s.qingGongOnMovement(pl, msg2) })
	if qgFindCustom(frames, 586) >= 0 {
		t.Fatal("入场信号 2 秒内不重发")
	}
}

// 提前收段：位置帧静默缺口（≥1800ms）且段接受 ≥1500ms → 排收段定时器。
func TestQingGongEarlySegmentEnd(t *testing.T) {
	s, pl := qgFixture(t)
	timers := &qgFakeTimers{}
	timers.install(t)
	link := qgLinkOf(pl)
	link.curType, link.stage, link.typ = 21, 1, 1
	link.rushName = "qgskill_gj_air_rush_1_typ1"
	link.lastRushAccept = time.Now().Add(-3 * time.Second)
	link.lastPos = [3]float64{100, 60, 100}
	link.lastPosAt = time.Now().Add(-3 * time.Second)
	_ = qgCapture(t, pl, func() {
		s.qingGongOnMovement(pl, qgMoveMsg(0, 5, 101, 60, 101, 0, 0, 0))
	})
	if len(timers.cbs) == 0 {
		t.Fatal("缺口恢复帧应排提前收段定时器")
	}
	endFrames := qgCapture(t, pl, func() { timers.fire() })
	if qgFindCustom(endFrames, 205) < 0 || link.curType != 24 {
		t.Fatalf("提前收段应走段结束组: %s cur=%d", qgFrameOps(endFrames), link.curType)
	}
}

// ---- 3c：两池 ----

func TestQingGongConsumeCost(t *testing.T) {
	if got := qgConsumeCost(25, 0); got != 25 {
		t.Fatalf("无倍率实扣 = %d", got)
	}
	if got := qgConsumeCost(25, -0.2); got != 20 { // 25×0.8=20
		t.Fatalf("−20%% 实扣 = %d", got)
	}
	if got := qgConsumeCost(25, 0.1); got != 28 { // 27.5 → ceil 28
		t.Fatalf("+10%% 实扣 = %d", got)
	}
}

func TestQingGongPoolRegen(t *testing.T) {
	s, pl := qgFixture(t)
	prev := combatNow
	base := time.Now()
	clock := base
	combatNow = func() time.Time { return clock }
	t.Cleanup(func() { combatNow = prev })
	s.CombatPump() // 建生存态（ensureVitals：池置满、节拍首排）
	pl.combat.mu.Lock()
	pl.combat.qinggongGJ, pl.combat.qinggongGJReady = 100, true
	pl.combat.qgNotified = nil
	pl.combat.qgRegenNextAt = clock
	pl.combat.mu.Unlock()

	step := func(d time.Duration) {
		clock = clock.Add(d)
		s.CombatPump()
	}
	step(time.Duration(qgRegenStepMS) * time.Millisecond) // +1
	if got := qgPoolOf(pl); got != 101 {
		t.Fatalf("一步 +1，池 = %d", got)
	}
	step(3 * time.Duration(qgRegenStepMS) * time.Millisecond) // +3
	if got := qgPoolOf(pl); got != 104 {
		t.Fatalf("三步 +3，池 = %d", got)
	}
	// 滑翔在身：净 −5/秒（1 点/步）。
	s.sendFrames(pl, s.qgAddBuffFrames(pl, buffQGGliding, glidingBuffMS, 1))
	before := qgPoolOf(pl)
	step(4 * time.Duration(qgRegenStepMS) * time.Millisecond)
	if got := qgPoolOf(pl); got != before-4 {
		t.Fatalf("滑翔期净 −1/步：before=%d after=%d", before, got)
	}
	// 上限：170（150＋gjskill_001 缺省 1 层×20）。
	s.qgRemoveBuff(pl, buffQGGliding, false)
	qgSetPool(pl, 168)
	pl.combat.mu.Lock()
	pl.combat.qgRegenNextAt = clock
	pl.combat.mu.Unlock()
	step(10 * time.Duration(qgRegenStepMS) * time.Millisecond)
	if got := qgPoolOf(pl); got != 170 {
		t.Fatalf("回复钳上限：池 = %d, want 170", got)
	}
}

// 普通池回复按官服形（2026-12-15，12 份官服转储：+5 / +10 回复帧的间隔都是约 3.0 秒，
// 江湖禁地-暮色 84～104 段每拍 +5、104 起每拍 +10、165 封顶处不足一档）：每 3 秒一拍，按
// 当前值分档 101 起 +10 / 51..100 +5 / 50 以下 +3，回满到 150＋上限加成（官服样本 165）。
func TestQingGongNormalPoolRegenOfficial(t *testing.T) {
	s, pl := qgFixture(t)
	prev := combatNow
	clock := time.Now()
	combatNow = func() time.Time { return clock }
	t.Cleanup(func() { combatNow = prev })
	s.CombatPump() // 建生存态（ensureVitals：池置满、节拍首排）
	step := func(n int) {
		clock = clock.Add(time.Duration(n) * time.Duration(qgRegenStepMS) * time.Millisecond)
		s.CombatPump()
	}
	for _, tc := range []struct{ from, want int }{{97, 102}, {104, 114}, {48, 51}, {146, 150}} {
		qgSetNormalPool(pl, tc.from)
		pl.combat.mu.Lock()
		pl.combat.qgRegenNextAt, pl.combat.qgRegenAcc = clock, 0
		pl.combat.mu.Unlock()
		step(qgRegenTickSteps - 1)
		if got := qgNormalPool(pl); got != tc.from {
			t.Fatalf("%d：一拍未到就回了 %d", tc.from, got)
		}
		step(1)
		if got := qgNormalPool(pl); got != tc.want {
			t.Fatalf("%d 一拍后 = %d，要 %d", tc.from, got, tc.want)
		}
	}

	// 上限加成（装备 / 心法属性的 MaxQingGongPointAdd；官服样本回满到 165）：回满到 150＋加成，
	// 加成没了也不把已回的值压下去。
	pl.panel = map[string]float64{"MaxQingGongPointAdd": 15}
	qgSetNormalPool(pl, 146)
	pl.combat.mu.Lock()
	pl.combat.qgRegenNextAt, pl.combat.qgRegenAcc = clock, 0
	pl.combat.mu.Unlock()
	step(2 * qgRegenTickSteps) // 两拍一次结算：146 → 156 → 165
	if got := qgNormalPool(pl); got != 165 {
		t.Fatalf("上限加成 15 时两拍后 = %d，要 165", got)
	}
	pl.panel = nil
	step(qgRegenTickSteps)
	if got := qgNormalPool(pl); got != 165 {
		t.Fatalf("上限加成没了不该往下压: %d，要 165", got)
	}
}

// 秘策「秘策·云行九霄」的两项效果都按它的层数走、没学不算：高阶池上限 150＋20×层（逐层
// 说明 170 / 190 / 210 / 230 / 250，＝逐层属性包 MaxGJQingGongPointAdd）；打坐每 2 秒额外
// +（5＋层）（说明「使用打坐调息时高阶轻功值每2秒恢复 6 / 7 / 8 / 9 / 10 点」）。
func TestQingGongSecretSkillEffects(t *testing.T) {
	s, pl := qgFixture(t)
	prev := combatNow
	clock := time.Now()
	combatNow = func() time.Time { return clock }
	t.Cleanup(func() { combatNow = prev })
	s.CombatPump() // 建生存态
	st := &pl.roleState
	const secret = "QG_JH_gjskill_001"
	var others []string // 夹具缺省学了秘策：去掉它＝没学
	for _, id := range st.QingGongSkills {
		if id != secret {
			others = append(others, id)
		}
	}
	for _, tc := range []struct {
		level   int32
		wantMax int32
		wantGJ  int
	}{{0, 150, 115}, {1, 170, 116}, {3, 210, 118}, {5, 250, 120}} {
		st.QingGongSkills, st.QingGongLevel = others, map[string]int32{}
		if tc.level > 0 {
			st.QingGongSkills = append(append([]string{}, others...), secret)
			st.QingGongLevel[secret] = tc.level
		}
		if got := s.qgGJMax(st); got != tc.wantMax {
			t.Fatalf("%d 层的高阶池上限 = %d，要 %d", tc.level, got, tc.wantMax)
		}
		// 打坐 2 秒：基础回复 10 ＋ 加成（5＋层）。qgSitNextAt 置成「已到点」＝坐下满 2 秒。
		qgSetPool(pl, 100)
		pl.combat.mu.Lock()
		pl.combat.qgRegenNextAt, pl.combat.qgSitNextAt = clock, clock
		pl.combat.live.ready, pl.combat.live.logic = true, logicSitcross
		pl.combat.mu.Unlock()
		clock = clock.Add(10 * time.Duration(qgRegenStepMS) * time.Millisecond)
		s.CombatPump()
		if got := qgPoolOf(pl); got != tc.wantGJ {
			t.Fatalf("%d 层打坐 2 秒后高阶池 = %d，要 %d", tc.level, got, tc.wantGJ)
		}
	}
}

// ---- 3e：御风两段流 ----

func TestYufengTwoStageFlow(t *testing.T) {
	s, pl := qgFixture(t)
	timers := &qgFakeTimers{}
	timers.install(t)
	link := qgLinkOf(pl)

	// gm yufeng on → 读条（m25 [2000, flow_prepare, useitem_flow]＋State stand）。
	frames := qgCapture(t, pl, func() { s.gmYufengOn(pl) })
	if qgFindCustom(frames, 25) < 0 {
		t.Fatalf("读条缺 m25: %s", qgFrameOps(frames))
	}
	sawStand := false
	for _, props := range qgPropFrames(t, frames) {
		if props["State"] == "stand" {
			sawStand = true
		}
	}
	if !sawStand {
		t.Fatalf("读条帧应带 State=stand: %s", qgFrameOps(frames))
	}
	// T+30ms：State=interact035；T+2s：蓄力开始（两连排逐个走）。
	frames = qgCapture(t, pl, func() { timers.fireOne() })
	sawInteract := false
	for _, props := range qgPropFrames(t, frames) {
		if props["State"] == "interact035" {
			sawInteract = true
		}
	}
	if !sawInteract {
		t.Fatalf("30ms 帧应置 interact035: %s", qgFrameOps(frames))
	}
	frames = qgCapture(t, pl, func() { timers.fireOne() }) // 2s → 蓄力开始
	ops := qgFrameOps(frames)
	if idx := qgFindCustom(frames, 469); idx < 0 {
		t.Fatalf("蓄力开始缺 m469[1,6200]: %s", ops)
	} else if values := qgCustomValues(t, frames[idx]); len(values) < 3 || values[2].Int32 != yufengPowerBarID {
		t.Fatalf("m469 蓄力条 = %v", values)
	}
	if qgFindCustom(frames, 1) < 0 {
		t.Fatalf("蓄力开始缺 m1[2,11610]: %s", ops)
	}
	sawState1 := false
	for _, props := range qgPropFrames(t, frames) {
		if props["RideWindState"] == "1" {
			sawState1 = true
		}
	}
	if !sawState1 || !s.qgHasBuff(pl, buffYufengReady) {
		t.Fatalf("蓄力开始应置准备态＋挂 ready buff: %s", ops)
	}
	// 冷却帧：只有行 36 四格（0x13）。行 0/1 是动态行（任意技能的个人冷却），
	// 不照官服固定布局位重写——改写它们的起止等于把那个技能的冷却拉成 20 秒。
	var grids int
	for _, frame := range frames {
		if frame[0] != 0x13 {
			continue
		}
		grids++
		if row := int(binary.LittleEndian.Uint16(frame[14:])); row != 36 {
			t.Fatalf("冷却帧只应写行 36，实际行 %d: %s", row, ops)
		}
	}
	if grids != 4 {
		t.Fatalf("冷却帧 0x13 = %d, want 4（行 36 四格）: %s", grids, ops)
	}
	if !pl.yufeng.charging {
		t.Fatal("蓄力中标记")
	}
	// 249 蓄力完成：真身 m169（endTime=0）＋ready 删＋RideWindState=3＋m469[0]。
	done := qgCapture(t, pl, func() { s.handleYufengCharge(pl) })
	ops = qgFrameOps(done)
	bodyAdd, readyDel := false, false
	for _, frame := range done {
		if frame[0] == 0x1E && qgCustomID(frame) == 169 {
			values := qgCustomValues(t, frame)
			if len(values) >= 9 && values[2].Text == buffRideYufeng && values[1].Int32 == 0 && values[7].Int64 == 0 {
				bodyAdd = true // endTime=0
			}
			if len(values) >= 3 && values[1].Int32 == 1 && values[2].Text == buffYufengReady {
				readyDel = true
			}
		}
	}
	if !bodyAdd || !readyDel {
		t.Fatalf("完成组应挂真身（endTime=0）删准备: body=%t ready=%t: %s", bodyAdd, readyDel, ops)
	}
	if idx := qgFindCustom(done, 469); idx < 0 {
		t.Fatalf("完成组缺 m469[0]: %s", ops)
	}
	if !s.hasYufengBody(pl) || !pl.yufeng.keepAlive {
		t.Fatalf("真身应在身且保活在跑: body=%t keepAlive=%t", s.hasYufengBody(pl), pl.yufeng.keepAlive)
	}
	// 30 秒无 249 → 取消（不是自动完成）——这里再验 1021 移除路径：
	// 链活跃期间忽略真身移除。
	link.curType, link.stage = 20, 0
	frames = qgCapture(t, pl, func() {
		s.handleRemoveBuffCustom(pl, entergen.CustomInbound{Values: []entergen.CustomInboundValue{
			{Type: 2, Int32: clientCustomRemoveBuff}, {Type: 6, Text: buffRideYufeng},
		}})
	})
	if len(frames) != 0 || !s.hasYufengBody(pl) {
		t.Fatalf("链活跃期间应忽略 1021 真身移除: %s", qgFrameOps(frames))
	}
	// 链结束后照常移除＋3 秒急降宽限。
	link.curType, link.stage = 0, 0
	frames = qgCapture(t, pl, func() {
		s.handleRemoveBuffCustom(pl, entergen.CustomInbound{Values: []entergen.CustomInboundValue{
			{Type: 2, Int32: clientCustomRemoveBuff}, {Type: 6, Text: buffRideYufeng},
		}})
	})
	if s.hasYufengBody(pl) {
		t.Fatalf("链结束后应移除真身: %s", qgFrameOps(frames))
	}
	if link.yufengGraceAt.Before(time.Now()) {
		t.Fatal("移除真身应给 3 秒急降宽限")
	}
	// 1021 滑翔：无条件补删（账本为空也发）。
	frames = qgCapture(t, pl, func() {
		s.handleRemoveBuffCustom(pl, entergen.CustomInbound{Values: []entergen.CustomInboundValue{
			{Type: 2, Int32: clientCustomRemoveBuff}, {Type: 6, Text: buffQGGliding},
		}})
	})
	if len(frames) == 0 {
		t.Fatal("1021 滑翔应无条件补删（账本为空也发）")
	}
}

// 蓄力 30 秒没 249 → 取消（关蓄力条、清 ready、RideWindState=0）。
func TestYufengChargeTimeout(t *testing.T) {
	s, pl := qgFixture(t)
	timers := &qgFakeTimers{}
	timers.install(t)
	s.gmYufengOn(pl)
	timers.fireOne() // 30ms interact035
	timers.fireOne() // 2s 蓄力开始
	if !pl.yufeng.charging {
		t.Fatal("前置：蓄力中")
	}
	// 定时器记账里含 RideWindState=2 与 30s 取消两个；全触发后取消失效。
	frames := qgCapture(t, pl, func() { timers.fire() })
	if pl.yufeng.charging || s.qgHasBuff(pl, buffYufengReady) {
		t.Fatalf("超时应取消蓄力并清 ready: %s", qgFrameOps(frames))
	}
	if qgFindCustom(frames, 469) < 0 {
		t.Fatalf("取消应关蓄力条 m469[0]: %s", qgFrameOps(frames))
	}
}

// 战斗状态 → 提示 11607，不进冷却。
func TestYufengFightingGate(t *testing.T) {
	s, pl := qgFixture(t)
	// 只验判定面：读条的两个真实定时器（30 毫秒的状态帧、2 秒的蓄力开始）用替身
	// 接住——用例结束后玩家还在线，30 毫秒那帧会漏进后面的用例。
	timers := &qgFakeTimers{}
	timers.install(t)
	pl.combat.mu.Lock()
	pl.combat.calmAt = time.Now().Add(10 * time.Second)
	pl.combat.mu.Unlock()
	frames := qgCapture(t, pl, func() { s.gmYufengOn(pl) }) // gm 路径不过战斗闸——直验判定面
	if !s.playerFighting(pl) {
		t.Fatal("战斗判定应成立")
	}
	_ = frames
	pl.combat.mu.Lock()
	pl.combat.calmAt = time.Time{}
	pl.combat.mu.Unlock()
	if s.playerFighting(pl) {
		t.Fatal("脱战后不应判战斗")
	}
}

// ---- GM ----

func TestGmQingGong(t *testing.T) {
	s, pl := qgFixture(t)
	st := &pl.roleState
	st.QingGongSkills = nil
	nc := &attireGMConn{}
	s.gmQingGongCommand(nc, pl, "lizy86", []string{"qinggong", "lizy86", "learn", "all"})
	if out := nc.String(); !strings.Contains(out, "学会") {
		t.Fatalf("learn all=%s", out)
	}
	if len(st.QingGongSkills) == 0 {
		t.Fatal("learn all 应落 QingGongSkills")
	}
	// 学会第一个高阶时应补 QingGongRec 六行（0x11 × 6——capture 已消费，这里验档）。
	s.gmQingGongCommand(nc, pl, "lizy86", []string{"qinggong", "lizy86", "active", "QG_JH_gj_001"})
	if st.QingGongActive != "QG_JH_gj_001" {
		t.Fatalf("active=%s", st.QingGongActive)
	}
	s.gmQingGongCommand(nc, pl, "lizy86", []string{"qinggong", "lizy86", "info"})
	if out := nc.String(); !strings.Contains(out, "激活=QG_JH_gj_001") {
		t.Fatalf("info=%s", out)
	}
}

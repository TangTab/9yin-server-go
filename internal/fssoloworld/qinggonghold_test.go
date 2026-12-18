package fssoloworld

// qinggonghold_test.go 按住型初级轻功（qinggonghold.go）与轻功心法属性效果进面板
// （qinggong.go pushQingGongPanel）的回归。
//
// 夹具（qgHoldTables，叠在 writeQingGongWorldTree 之上）按真实数据的形状搭：
//
//	qgdefine      神行无踪 qinggong_8（UseType=1，BufferID=buf_qg_fast，Consume=10）、
//	              踏波行 qinggong_2（UseType=1，buf_qg_drift）、遁沙行 qinggong_26
//	              （UseType=1，buf_qg_under_sand）、轻身术 qinggong_9（UseType=1，
//	              buf_qg_light）、雁行功 qinggong_7（UseType=0 瞬时）
//	buff          buf_qg_fast / buf_qg_drift：LifeTime 600000，逐级行 CCQGP=-7 / EffectTimer=1000；
//	              buf_qg_under_sand 同款但 CCQGP=-1；buf_qg_light 同款但 CCQGP=-10；
//	              buf_qg_fast 等级层属性包 6311（RunSpeedAdd +3——疾跑提速的来源）
//	心法          QG_T_001 五层：@BuffModifyPackRec（1–3 层包 51＝buf_qg_fast CCQGP+1，
//	              4–5 层包 54＝+2）；QG_T_004 单层：包 57（+2）/ 58（仅 1 级行，+4）/
//	              59（仅 2 级行，+5）；
//	              QG_T_003 五层：1–3 层包 61＝buf_qg_drift CCQGP+1，4–5 层包 64＝+2；
//	              QG_T_002 五层：@PropModifyPackRec（SndJumpSpeedAdd 1 / 1.5 / 2 / 2.5 / 3，
//	              2 层起另带 DriftSpeedAdd 0.5）
//	modifypack    proppack（6311 / 88001..88005 / 88011）、buffpack（51 / 54 / 57 / 58 / 59 / 61 / 64）

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/attrdef"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/qinggong"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

const (
	qgTestFast  = "buf_qg_fast"
	qgTestDrift = "buf_qg_drift"
)

var qgHoldTables = map[string]string{
	"share/skill/qinggong/qgdefine.ini": strings.Join([]string{
		"[qinggong_9]\nName=轻身术\nType=9\nUseType=1\nConsume=10\nBufferID=buf_qg_light\nCanDelete=1\n",
		"[qinggong_20]\nName=高阶轻功：大跳\nType=20\nConsume=25\nPara1=23\n",
		"[qinggong_21]\nType=21\nConsume=25\n",
		"[qinggong_22]\nType=22\nConsume=25\n",
		"[qinggong_23]\nType=23\nConsume=25\n",
		"[qinggong_24]\nName=滑翔\nType=24\nConsume=5\n",
		"[qinggong_25]\nType=25\nConsume=15\n",
		"[qinggong_8]\nName=神行无踪\nType=8\nUseType=1\nConsume=10\nBufferID=buf_qg_fast\nPara1=6.9\n",
		"[qinggong_2]\nName=踏波行\nType=2\nUseType=1\nConsume=10\nBufferID=buf_qg_drift\n",
		"[qinggong_26]\nName=遁沙行\nType=26\nUseType=1\nConsume=10\nBufferID=buf_qg_under_sand\nPara1=5.8\n",
		"[qinggong_7]\nName=雁行功\nType=7\nUseType=0\nConsume=13\n",
	}, ""),
	"share/skill/qinggong/qgskill.ini": "" +
		"[QG_JH_gj_001]\nscript=QGSkill\nStaticData=1073\nItemType=1005\nQTypeID=5\nName=百鸟凌云\n" +
		"[QG_JH_gjskill_001]\nscript=QGSkill\nStaticData=7001\nItemType=1005\nQTypeID=5\nName=秘策\n" +
		"[QG_JH_gj_002]\nscript=QGSkill\nStaticData=1074\nItemType=1005\nQTypeID=5\nName=蝶恋花\n" +
		"[QG_JH_04_001]\nscript=QGSkill\nStaticData=4001\nItemType=1005\nQTypeID=5\nName=云龙折\n" +
		"[QG_T_001]\nscript=QGSkill\nStaticData=8001\nItemType=1005\nQTypeID=5\nName=疾行诀\n" +
		"[QG_T_002]\nscript=QGSkill\nStaticData=8101\nItemType=1005\nQTypeID=5\nName=轻身诀\n" +
		"[QG_T_003]\nscript=QGSkill\nStaticData=8201\nItemType=1005\nQTypeID=5\nName=踏波诀\n" +
		"[QG_T_004]\nscript=QGSkill\nStaticData=8301\nItemType=1005\nQTypeID=5\nName=疾行秘要\n",
	"share/skill/qinggong/qgskillstatic.ini": "" +
		"[1073]\nMinVarPropNo=107301\nMaxVarPropNo=107301\nQingGongName=qinggong_gaojie\nQingGongType=21\n" +
		"[1074]\nMinVarPropNo=107401\nMaxVarPropNo=107401\nQingGongName=qinggong_gaojie\nQingGongType=21\n" +
		"[7001]\nMinVarPropNo=700101\nMaxVarPropNo=700105\nQingGongName=qinggong_gaojie\nQingGongType=20\n" +
		"[4001]\nMinVarPropNo=400101\nMaxVarPropNo=400105\nQingGongName=qinggong_4\nQingGongType=4\n" +
		"[8001]\nMinVarPropNo=800101\nMaxVarPropNo=800105\nQingGongName=qinggong_8\nQingGongType=8\n" +
		"[8101]\nMinVarPropNo=810101\nMaxVarPropNo=810105\nQingGongName=qinggong_8\nQingGongType=8\n" +
		"[8201]\nMinVarPropNo=820101\nMaxVarPropNo=820105\nQingGongName=qinggong_2\nQingGongType=2\n" +
		"[8301]\nMinVarPropNo=830101\nMaxVarPropNo=830101\nQingGongName=qinggong_8\nQingGongType=8\n",
	"share/skill/qinggong/qgskillprop.ini": "" +
		"[107301]\nLevel=1\n[107401]\nLevel=1\n[700101]\nLevel=1\n[700102]\nLevel=2\n[700103]\nLevel=3\n[700104]\nLevel=4\n[700105]\nLevel=5\n[400101]\nLevel=1\n" +
		"[800101]\nLevel=1\n@BuffModifyPackRec=51\n[800102]\nLevel=2\n@BuffModifyPackRec=51\n[800103]\nLevel=3\n@BuffModifyPackRec=51\n" +
		"[800104]\nLevel=4\n@BuffModifyPackRec=54\n[800105]\nLevel=5\n@BuffModifyPackRec=54\n" +
		"[810101]\nLevel=1\n@PropModifyPackRec=88001\n" +
		"[810102]\nLevel=2\n@PropModifyPackRec=88002\n@PropModifyPackRec=88011\n" +
		"[810103]\nLevel=3\n@PropModifyPackRec=88003\n@PropModifyPackRec=88011\n" +
		"[810104]\nLevel=4\n@PropModifyPackRec=88004\n@PropModifyPackRec=88011\n" +
		"[810105]\nLevel=5\n@PropModifyPackRec=88005\n@PropModifyPackRec=88011\n" +
		"[820101]\nLevel=1\n@BuffModifyPackRec=61\n[820102]\nLevel=2\n@BuffModifyPackRec=61\n[820103]\nLevel=3\n@BuffModifyPackRec=61\n" +
		"[820104]\nLevel=4\n@BuffModifyPackRec=64\n[820105]\nLevel=5\n@BuffModifyPackRec=64\n" +
		"[830101]\nLevel=1\n@BuffModifyPackRec=57\n@BuffModifyPackRec=58\n@BuffModifyPackRec=59\n",
	"share/skill/qinggong/gj_qg_skill.ini": "" +
		"[QG]\nQG_JH_gj_001=qgskill_gj_air_rush_1_typ1\n[QG_TYPE]\nQG_JH_gj_001=1\n[QG_SKILL]\nr=qgskill_gj_air_rush_1_typ1\n",
	"share/skill/qinggong/qgactiverule.ini": "[ng_test]\nr=QG_JH_04_001,QG_T_001,QG_T_002,QG_T_003,QG_T_004\n",
	// buff 族（技能目录读的 XML 产物：对象行 → buff_static → Buff_VarProp）。
	"ini/Skill/Buff_New/Buffer.xml": "" +
		"<?xml version=\"1.0\" encoding=\"utf-8\"?>\n<Object>\n" +
		"\t<Property ID=\"buf_qg_gliding\" StaticData=\"91001\"/>\n" +
		"\t<Property ID=\"buf_qg_dive\" StaticData=\"91002\"/>\n" +
		"\t<Property ID=\"buf_ride_yufeng\" StaticData=\"91003\"/>\n" +
		"\t<Property ID=\"buf_ride_yufeng_ready\" StaticData=\"91004\"/>\n" +
		"\t<Property ID=\"buf_qg_fast\" StaticData=\"92001\" LifeTime=\"600000\" EffectTimer=\"1000\" EffectRatio=\"100\"/>\n" +
		"\t<Property ID=\"buf_qg_drift\" StaticData=\"92002\" LifeTime=\"600000\" EffectTimer=\"1000\" EffectRatio=\"100\"/>\n" +
		"\t<Property ID=\"buf_qg_under_sand\" StaticData=\"92004\" LifeTime=\"600000\" EffectTimer=\"1000\" EffectRatio=\"100\"/>\n" +
		"\t<Property ID=\"buf_qg_light\" StaticData=\"92003\" LifeTime=\"600000\" EffectTimer=\"1000\" EffectRatio=\"100\"/>\n" +
		"</Object>\n",
	"ini/Skill/buff_static.xml": "" +
		"<?xml version=\"1.0\" encoding=\"utf-8\"?>\n<Object>\n" +
		"\t<Property ID=\"91001\" Category=\"70\" MinVarPropNo=\"91001\" MaxVarPropNo=\"91001\"/>\n" +
		"\t<Property ID=\"91002\" Category=\"71\" MinVarPropNo=\"91002\" MaxVarPropNo=\"91002\"/>\n" +
		"\t<Property ID=\"91003\" Category=\"72\" MinVarPropNo=\"91003\" MaxVarPropNo=\"91003\"/>\n" +
		"\t<Property ID=\"91004\" Category=\"73\" MinVarPropNo=\"91004\" MaxVarPropNo=\"91004\"/>\n" +
		"\t<Property ID=\"92001\" Category=\"2048\" EffectType=\"4\" MinVarPropNo=\"92001\" MaxVarPropNo=\"92001\"/>\n" +
		"\t<Property ID=\"92002\" Category=\"2048\" EffectType=\"4\" MinVarPropNo=\"92002\" MaxVarPropNo=\"92002\"/>\n" +
		"\t<Property ID=\"92003\" Category=\"2048\" EffectType=\"4\" MinVarPropNo=\"92003\" MaxVarPropNo=\"92003\"/>\n" +
		"\t<Property ID=\"92004\" Category=\"2048\" EffectType=\"4\" MinVarPropNo=\"92004\" MaxVarPropNo=\"92004\"/>\n" +
		"</Object>\n",
	"ini/Skill/Buff_VarProp/Buffer.xml": "" +
		"<?xml version=\"1.0\" encoding=\"utf-8\"?>\n<Object>\n" +
		"\t<Property ID=\"91001\" LifeTime=\"30000\"/>\n" +
		"\t<Property ID=\"91002\" LifeTime=\"10000\"/>\n" +
		"\t<Property ID=\"91003\" LifeTime=\"600000\"/>\n" +
		"\t<Property ID=\"91004\" LifeTime=\"30000\"/>\n" +
		"\t<Property ID=\"92001\" Level=\"1\" CCQGP=\"-7\" EffectTimer=\"1000\"/>\n" +
		"\t<Property ID=\"92002\" Level=\"1\" CCQGP=\"-7\" EffectTimer=\"1000\"/>\n" +
		"\t<Property ID=\"92003\" Level=\"1\" CCQGP=\"-10\" EffectTimer=\"1000\"/>\n" +
		"\t<Property ID=\"92004\" Level=\"1\" CCQGP=\"-1\" EffectTimer=\"1000\"/>\n" +
		"</Object>\n",
	// buff 属性包取面读的源表（buffdata）：buf_qg_fast 等级层带 RunSpeedAdd +3。
	"share/skill/buff_new.ini": "" +
		"[buf_qg_fast]\nStaticData=92001\nLifeTime=600000\nEffectTimer=1000\nEffectRatio=100\nscript=Buffer\n" +
		"[buf_qg_light]\nStaticData=92003\nLifeTime=600000\nEffectTimer=1000\nEffectRatio=100\nscript=Buffer\n",
	"share/skill/buff_static.ini": "" +
		"[92001]\nCategory=2048\nEffectType=4\nMinVarPropNo=92001\nMaxVarPropNo=92001\n",
	"share/skill/buff_varprop.ini": "[92001]\nLevel=1\nCCQGP=-7\n@PropModifyPackRec=6311\n",
	"share/modifypack/proppack.ini": "" +
		"[6311]\nComment=跑路速度+3\nr=,RunSpeedAdd,3,0\n" +
		"[88001]\nr=,SndJumpSpeedAdd,1,0\n[88002]\nr=,SndJumpSpeedAdd,1.5,0\n[88003]\nr=,SndJumpSpeedAdd,2,0\n" +
		"[88004]\nr=,SndJumpSpeedAdd,2.5,0\n[88005]\nr=,SndJumpSpeedAdd,3,0\n[88011]\nr=,DriftSpeedAdd,0.5,0\n",
	"share/modifypack/buffpack.ini": "" +
		"[51]\nComment=神行消耗减1\nr=buf_qg_fast,0,CCQGP,1,0\n[54]\nComment=神行消耗减2\nr=buf_qg_fast,0,CCQGP,2,0\n" +
		"[57]\nComment=神行消耗减2\nr=buf_qg_fast,0,CCQGP,2,0\n" +
		"[58]\nComment=神行消耗减4（仅 1 级）\nr=buf_qg_fast,1,CCQGP,4,0\n" +
		"[59]\nComment=神行消耗减5（仅 2 级——状态 buff 固定 1 级，不吃）\nr=buf_qg_fast,2,CCQGP,5,0\n" +
		"[61]\nComment=踏水消耗减1\nr=buf_qg_drift,0,CCQGP,1,0\n[64]\nComment=踏水消耗减2\nr=buf_qg_drift,0,CCQGP,2,0\n",
}

// qgHoldFixture 已学 qinggong_8 / qinggong_9 的男号；属性包集、buff 属性包取面、扣点
// 定时器替身都就位。
func qgHoldFixture(t *testing.T) (*Server, *Player, *qgFakeTimers) {
	t.Helper()
	root := writeQingGongWorldTree(t)
	for rel, content := range qgHoldTables {
		dst := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("NINEYIN_DATA_ROOT", root)
	qgResetCatalogs()
	t.Cleanup(func() {
		qgResetCatalogs()
		entergen.SetQingGongRowSource(nil)
		entergen.SetQingGongHighLearned(nil)
		entergen.SetQingGongActiveSource(nil)
		entergen.SetQingGongTotalSource(nil)
		entergen.SetSkillRowSource(nil)
		entergen.SetNormalAttackRowSource(nil)
		registerBuffPacks(nil)
		resetBuffCatalog()
	})
	s := newNpcTestServer(t)
	pl := s.players.AddPlayer(9, 0, "")
	pl.State, pl.haveRoleState, pl.entryReady = PlOnline, true, true
	pl.posSaveAt = time.Now().Add(time.Hour)
	pl.roleState.Sex = 1
	pl.roleState.QingGongCategories = []string{"qinggong_8", "qinggong_9"}
	pl.roleState.QingGongSkills = []string{"QG_JH_gj_001", "QG_JH_gjskill_001"}
	if s.qingGongCatalogOf() == nil {
		t.Fatal("大轻功目录应从夹具装载")
	}
	if s.skillCatalog() == nil {
		t.Fatal("技能目录应从夹具装载")
	}
	if catalog := s.buffCatalogOf(); catalog == nil {
		t.Fatal("buff 目录应从夹具装载")
	} else {
		registerBuffPacks(catalog)
	}
	// 取面板基线会把内功 / 装备目录连带它们的属性包集一并装载（进程级，可能来自
	// 回落数据根）。先走一遍把目录焐热，再把缺省包集换成夹具的——之后用例里再取
	// 基线不会重装，心法的包行才解析得到。
	s.markPanelSynced(pl)
	packs, err := modifypack.Load(root, modifypack.Prop)
	if err != nil {
		t.Fatal(err)
	}
	prevPacks := modifypack.Default()
	t.Cleanup(func() { modifypack.SetDefault(prevPacks) })
	modifypack.SetDefault(packs)
	timers := &qgFakeTimers{}
	timers.install(t)
	return s, pl, timers
}

// qgNormalPool / qgSetNormalPool 普通轻功值池。
func qgNormalPool(pl *Player) int {
	pl.combat.mu.Lock()
	defer pl.combat.mu.Unlock()
	return pl.combat.qinggong
}

func qgSetNormalPool(pl *Player, v int) {
	pl.combat.mu.Lock()
	defer pl.combat.mu.Unlock()
	pl.combat.qinggong = v
}

// qgBuff169 帧序里有没有该 buff 的 m169 挂（remove=false）/ 摘（remove=true）帧。
func qgBuff169(t *testing.T, frames [][]byte, buff string, remove bool) bool {
	t.Helper()
	for _, frame := range frames {
		if len(frame) == 0 || frame[0] != 0x1E || qgCustomID(frame) != 169 {
			continue
		}
		values := qgCustomValues(t, frame)
		if len(values) >= 3 && (values[1].Int32 == 1) == remove && values[2].Text == buff {
			return true
		}
	}
	return false
}

// qgWantProp 帧序里某单属性帧的值（没发过 / 值不对都报错）。
func qgWantProp(t *testing.T, frames [][]byte, name string, want float64) {
	t.Helper()
	got, ok := propFrameValue(frames, name)
	if !ok || math.Abs(got-want) > 1e-6 {
		t.Fatalf("%s 应为 %v，帧序里 = %v（有=%t）: %s", name, want, got, ok, qgFrameOps(frames))
	}
}

// TestQingGongHoldShenXing 神行无踪的按住全链路（用户「按住触发键不放没有正常释放」）：
// 按下扣 Consume＋挂疾跑 buff＋提速 → 按住期间连发不重复扣 → 每拍按 CCQGP 扣点 →
// 松开摘 → 在途定时器作废 → 再按重新计费 → 轻功值见底状态自动结束。
func TestQingGongHoldShenXing(t *testing.T) {
	s, pl, timers := qgHoldFixture(t)
	link := qgLinkOf(pl)
	s.markPanelSynced(pl)

	// 按下：点数 150→140、m169 挂 buf_qg_fast、RunSpeedAdd +3 与合速度 6.9（3.9＋3＝Para1）。
	frames := qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_8", 1)) })
	qgWantProp(t, frames, "QingGongPoint", 140)
	if !qgBuff169(t, frames, qgTestFast, false) || !s.qgHasBuff(pl, qgTestFast) {
		t.Fatalf("按下应挂疾跑 buff: %s", qgFrameOps(frames))
	}
	qgWantProp(t, frames, "RunSpeedAdd", 3)
	qgWantProp(t, frames, "MoveSpeed", 6.9)
	if link.hold != "qinggong_8" || link.holdDrain != 7 || link.holdTick != 1000 {
		t.Fatalf("按住态 = %q drain=%d tick=%d，要 qinggong_8 / 7 / 1000", link.hold, link.holdDrain, link.holdTick)
	}

	// 按住期间客户端连发同一条上报（参考仓真机日志一秒数条）：不重复扣点、不重挂。
	for i := 0; i < 15; i++ {
		frames = qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_8", 1)) })
		if len(frames) != 0 {
			t.Fatalf("第 %d 条连发应零帧: %s", i+2, qgFrameOps(frames))
		}
	}
	if got := qgNormalPool(pl); got != 140 {
		t.Fatalf("连发后轻功值 = %d，要 140（不重复扣点）", got)
	}

	// 扣点拍：每拍 −7。
	frames = qgCapture(t, pl, func() { timers.fireOne() })
	qgWantProp(t, frames, "QingGongPoint", 133)
	timers.fireOne()
	if got := qgNormalPool(pl); got != 126 {
		t.Fatalf("两拍后轻功值 = %d，要 126", got)
	}

	// 普通池在扣点期间照常回复（官服形：每 3 秒一拍、按档 +10）。
	prev := combatNow
	clock := time.Now()
	combatNow = func() time.Time { return clock }
	t.Cleanup(func() { combatNow = prev })
	s.CombatPump()
	pl.combat.mu.Lock()
	pl.combat.qgRegenNextAt, pl.combat.qgRegenAcc = clock, 0
	pl.combat.mu.Unlock()
	clock = clock.Add(time.Duration(qgRegenTickSteps-1) * time.Duration(qgRegenStepMS) * time.Millisecond)
	s.CombatPump()
	if got := qgNormalPool(pl); got != 126 {
		t.Fatalf("一拍未到不应回复：轻功值 = %d，要 126", got)
	}
	clock = clock.Add(time.Duration(qgRegenStepMS) * time.Millisecond)
	s.CombatPump()
	if got := qgNormalPool(pl); got != 136 {
		t.Fatalf("按住期间普通池应照拍 +10：轻功值 = %d，要 136", got)
	}

	// 松开：m169 摘、提速收回（RunSpeedAdd 0 / 合速度回 3.9）。
	frames = qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_8", 0)) })
	if !qgBuff169(t, frames, qgTestFast, true) || s.qgHasBuff(pl, qgTestFast) || link.hold != "" {
		t.Fatalf("松开应摘疾跑 buff 并清按住态: %s hold=%q", qgFrameOps(frames), link.hold)
	}
	qgWantProp(t, frames, "RunSpeedAdd", 0)
	qgWantProp(t, frames, "MoveSpeed", 3.9)

	// 松开之后在途的扣点定时器到点：作废（不再扣点）。
	frames = qgCapture(t, pl, func() { timers.fire() })
	if len(frames) != 0 || qgNormalPool(pl) != 136 {
		t.Fatalf("松开后不应再扣点: %s pool=%d", qgFrameOps(frames), qgNormalPool(pl))
	}

	// 再按：重新计费。
	frames = qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_8", 1)) })
	qgWantProp(t, frames, "QingGongPoint", 126)
	if !s.qgHasBuff(pl, qgTestFast) || link.hold != "qinggong_8" {
		t.Fatalf("再按应重新受理: hold=%q", link.hold)
	}
	// 上一轮在途的扣点定时器（松开时已作废）与本轮的一起到点：只有本轮这一拍扣点。
	frames = qgCapture(t, pl, func() { timers.fire() })
	qgWantProp(t, frames, "QingGongPoint", 119)

	// 轻功值见底：扣点拍摘 buff、按住态结束，之后的拍不再排。
	qgSetNormalPool(pl, 5)
	frames = qgCapture(t, pl, func() { timers.fireOne() })
	qgWantProp(t, frames, "QingGongPoint", 0)
	if !qgBuff169(t, frames, qgTestFast, true) || s.qgHasBuff(pl, qgTestFast) || link.hold != "" {
		t.Fatalf("轻功值耗尽应结束状态: %s hold=%q", qgFrameOps(frames), link.hold)
	}
	frames = qgCapture(t, pl, func() { timers.fire() })
	if len(frames) != 0 || qgNormalPool(pl) != 0 {
		t.Fatalf("耗尽后不应再扣点: %s pool=%d", qgFrameOps(frames), qgNormalPool(pl))
	}

	// 迟到的松开上报（状态已结束）：零帧。
	frames = qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_8", 0)) })
	if len(frames) != 0 {
		t.Fatalf("迟到的松开应零帧: %s", qgFrameOps(frames))
	}
}

// qgDrainOf 只算某张状态 buff 的每拍扣点（不起状态、不排定时器）：learned 是已学心法
// → 层。qgHoldDrainOf 只读已学心法与进程级包集，服务器与玩家都可以是空壳。
func qgDrainOf(t *testing.T, skills *skilldata.Catalog, buff string, learned map[string]int32) int {
	t.Helper()
	def, err := skills.Buff(buff, 1)
	if err != nil {
		t.Fatal(err)
	}
	pl := &Player{}
	for id := range learned {
		pl.roleState.QingGongSkills = append(pl.roleState.QingGongSkills, id)
	}
	pl.roleState.QingGongLevel = learned
	return (&Server{}).qgHoldDrainOf(pl, def)
}

// TestQingGongHoldPassiveLowersDrain 心法的 buff 参数包在扣点拍上吃进去：疾行诀 1 层
// （包 51：CCQGP+1）每拍 −6，4 层（包 54：+2）每拍 −5；没学是 −7。减耗按目标 buff
// 各管各的：疾行诀不减踏水，踏波诀（包 61 / 64）不减疾跑。
func TestQingGongHoldPassiveLowersDrain(t *testing.T) {
	s, pl, timers := qgHoldFixture(t)
	st := &pl.roleState
	link := qgLinkOf(pl)
	st.QingGongSkills = append(st.QingGongSkills, "QG_T_001")
	st.QingGongLevel = map[string]int32{"QG_T_001": 1}
	s.handleQingGongAction(pl, qgAction("qinggong_8", 1))
	if link.holdDrain != 6 {
		t.Fatalf("1 层疾行诀每拍扣 = %d，要 6（−7＋1）", link.holdDrain)
	}
	frames := qgCapture(t, pl, func() { timers.fireOne() })
	qgWantProp(t, frames, "QingGongPoint", 134)
	s.handleQingGongAction(pl, qgAction("qinggong_8", 0))

	// 升到 4 层：包换成 54（+2）。
	st.QingGongLevel["QG_T_001"] = 4
	s.handleQingGongAction(pl, qgAction("qinggong_8", 1))
	if link.holdDrain != 5 {
		t.Fatalf("4 层疾行诀每拍扣 = %d，要 5（−7＋2）", link.holdDrain)
	}
	s.handleQingGongAction(pl, qgAction("qinggong_8", 0))
	// 遗忘后（已学实例里没有它）：回 −7。
	st.QingGongSkills = st.QingGongSkills[:len(st.QingGongSkills)-1]
	s.handleQingGongAction(pl, qgAction("qinggong_8", 1))
	if link.holdDrain != 7 {
		t.Fatalf("没学心法每拍扣 = %d，要 7", link.holdDrain)
	}
	s.handleQingGongAction(pl, qgAction("qinggong_8", 0))

	// 各管各的：疾行诀（buf_qg_fast）在身，踏水照旧 −7；踏波诀（buf_qg_drift）在身，
	// 疾跑照旧 −7。
	skills := s.combatLua().skills
	if got := qgDrainOf(t, skills, qgTestDrift, map[string]int32{"QG_T_001": 5}); got != 7 {
		t.Fatalf("疾行诀不该减踏水消耗：踏水每拍扣 = %d，要 7", got)
	}
	if got := qgDrainOf(t, skills, qgTestFast, map[string]int32{"QG_T_003": 5}); got != 7 {
		t.Fatalf("踏波诀不该减疾跑消耗：疾跑每拍扣 = %d，要 7", got)
	}
	// 两张都管到：各减各的，互不影响。
	if got := qgDrainOf(t, skills, qgTestFast, map[string]int32{"QG_T_001": 1, "QG_T_003": 5}); got != 6 {
		t.Fatalf("疾跑每拍扣 = %d，要 6", got)
	}
	if got := qgDrainOf(t, skills, qgTestDrift, map[string]int32{"QG_T_001": 1, "QG_T_003": 5}); got != 5 {
		t.Fatalf("踏水每拍扣 = %d，要 5", got)
	}
	// 等级行：只写给 2 级的行不吃（状态 buff 固定 1 级），1 级行与不限级行照吃。
	if got := qgDrainOf(t, skills, qgTestFast, map[string]int32{"QG_T_004": 1}); got != 1 {
		t.Fatalf("疾行秘要下疾跑每拍扣 = %d，要 1（−7＋2＋4，仅 2 级的 +5 不吃）", got)
	}
}

// TestQingGongHoldDriftDrains 踏波行与神行同一条通路（部署根上 buf_qg_drift 的逐级行
// 同样是 CCQGP=-7 / 1000ms）：按下扣 Consume、挂踏水 buff、每拍 −7；踏波诀 3 层
// （包 61）每拍 −6、4 层（包 64）−5；松开摘。
func TestQingGongHoldDriftDrains(t *testing.T) {
	s, pl, timers := qgHoldFixture(t)
	pl.roleState.QingGongCategories = append(pl.roleState.QingGongCategories, "qinggong_2")
	link := qgLinkOf(pl)
	frames := qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_2", 1)) })
	qgWantProp(t, frames, "QingGongPoint", 140)
	if !qgBuff169(t, frames, qgTestDrift, false) || link.hold != "qinggong_2" || link.holdDrain != 7 || link.holdTick != 1000 {
		t.Fatalf("踏波行应受理且每拍 −7: %s hold=%q drain=%d tick=%d",
			qgFrameOps(frames), link.hold, link.holdDrain, link.holdTick)
	}
	frames = qgCapture(t, pl, func() { timers.fireOne() })
	qgWantProp(t, frames, "QingGongPoint", 133)
	frames = qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_2", 0)) })
	if !qgBuff169(t, frames, qgTestDrift, true) || s.qgHasBuff(pl, qgTestDrift) || link.hold != "" {
		t.Fatalf("松开应摘踏水 buff: %s hold=%q", qgFrameOps(frames), link.hold)
	}
	if frames = qgCapture(t, pl, func() { timers.fire() }); qgNormalPool(pl) != 133 {
		t.Fatalf("松开后不应再扣点: %s pool=%d", qgFrameOps(frames), qgNormalPool(pl))
	}

	// 踏波诀逐层：1–3 层包 61（+1）、4–5 层包 64（+2）。
	skills := s.combatLua().skills
	for _, want := range []struct {
		level, drain int32
	}{{1, 6}, {3, 6}, {4, 5}, {5, 5}} {
		if got := qgDrainOf(t, skills, qgTestDrift, map[string]int32{"QG_T_003": want.level}); got != int(want.drain) {
			t.Fatalf("%d 层踏波诀踏水每拍扣 = %d，要 %d", want.level, got, want.drain)
		}
	}
}

// TestQingGongHoldSandDrainsOnePerTick 遁沙行走同一条通路，每拍点数取自它自己的状态
// buff（buf_qg_under_sand CCQGP=-1）：每拍 −1，不是照搬疾跑的 −7。
func TestQingGongHoldSandDrainsOnePerTick(t *testing.T) {
	s, pl, timers := qgHoldFixture(t)
	link := qgLinkOf(pl)
	pl.roleState.QingGongCategories = append(pl.roleState.QingGongCategories, "qinggong_26")
	s.handleQingGongAction(pl, qgAction("qinggong_26", 1)) // 140，排一拍
	if link.hold != "qinggong_26" || link.holdDrain != 1 || link.holdTick != 1000 {
		t.Fatalf("遁沙行应受理且每拍 −1: hold=%q drain=%d tick=%d", link.hold, link.holdDrain, link.holdTick)
	}
	frames := qgCapture(t, pl, func() { timers.fireOne() })
	qgWantProp(t, frames, "QingGongPoint", 139)
}

// TestQingGongHoldTickEndsWhenBuffGone 状态 buff 被别的通路摘了（到期 / 清 buff）：扣点拍
// 到点发现 buff 已不在，只收按住态——不再扣点，也不再排拍。
func TestQingGongHoldTickEndsWhenBuffGone(t *testing.T) {
	s, pl, timers := qgHoldFixture(t)
	link := qgLinkOf(pl)
	s.handleQingGongAction(pl, qgAction("qinggong_8", 1)) // 140，排一拍
	s.qgRemoveBuff(pl, qgTestFast, true)
	frames := qgCapture(t, pl, func() { timers.fire() })
	if link.hold != "" || len(frames) != 0 || qgNormalPool(pl) != 140 {
		t.Fatalf("buff 已不在，扣点拍应只收状态: hold=%q pool=%d %s", link.hold, qgNormalPool(pl), qgFrameOps(frames))
	}
	if timers.fire() != 0 {
		t.Fatal("状态已收，不应再排扣点定时器")
	}
}

// TestQingGongHoldDrainReducedToZero 心法把每拍消耗减没（−7＋2＋2＋4 ≤ 0）：按下照常扣
// Consume、挂 buff，但不排扣点定时器，状态在身普通池照常回复；松开摘。
func TestQingGongHoldDrainReducedToZero(t *testing.T) {
	s, pl, timers := qgHoldFixture(t)
	link := qgLinkOf(pl)
	st := &pl.roleState
	st.QingGongSkills = append(st.QingGongSkills, "QG_T_001", "QG_T_004")
	st.QingGongLevel = map[string]int32{"QG_T_001": 4}
	prev := combatNow
	clock := time.Now()
	combatNow = func() time.Time { return clock }
	t.Cleanup(func() { combatNow = prev })

	frames := qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_8", 1)) })
	qgWantProp(t, frames, "QingGongPoint", 140)
	if !qgBuff169(t, frames, qgTestFast, false) || link.hold != "qinggong_8" || link.holdDrain != 0 {
		t.Fatalf("减没的疾跑应受理且不逐拍扣点: %s hold=%q drain=%d", qgFrameOps(frames), link.hold, link.holdDrain)
	}
	s.CombatPump()
	pl.combat.mu.Lock()
	pl.combat.qgRegenNextAt, pl.combat.qgRegenAcc = clock, 0
	pl.combat.mu.Unlock()
	clock = clock.Add(time.Duration(qgRegenTickSteps) * time.Duration(qgRegenStepMS) * time.Millisecond)
	s.CombatPump()
	if got := qgNormalPool(pl); got != 150 {
		t.Fatalf("不扣点的状态在身普通池应照常回复（3 秒一拍 +10）：轻功值 = %d，要 150", got)
	}
	frames = qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_8", 0)) })
	if !qgBuff169(t, frames, qgTestFast, true) || s.qgHasBuff(pl, qgTestFast) || link.hold != "" {
		t.Fatalf("松开应摘疾跑 buff: %s hold=%q", qgFrameOps(frames), link.hold)
	}
	if timers.fire() != 0 {
		t.Fatal("不扣点的状态不应排扣点定时器")
	}
}

// TestQingGongHoldGates 不受理的场合全零帧：未学（疾跑、缓降各验一次）、轻功值不足、
// 骑乘中；瞬时动作（UseType=0）不走按住通路。
func TestQingGongHoldGates(t *testing.T) {
	s, pl, _ := qgHoldFixture(t)
	link := qgLinkOf(pl)
	st := &pl.roleState

	// 未学：忽略。
	categories := st.QingGongCategories
	st.QingGongCategories = []string{"qinggong_9"}
	frames := qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_8", 1)) })
	if len(frames) != 0 || link.hold != "" {
		t.Fatalf("未学应零帧: %s hold=%q", qgFrameOps(frames), link.hold)
	}
	st.QingGongCategories = []string{"qinggong_8"}
	frames = qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_9", 1)) })
	if len(frames) != 0 || link.hold != "" || s.qgHasBuff(pl, "buf_qg_light") {
		t.Fatalf("未学的轻身术应零帧: %s hold=%q", qgFrameOps(frames), link.hold)
	}
	st.QingGongCategories = categories

	// 轻功值不足：拒绝，不挂 buff（先生存态建好——首拍会把池置满）。
	s.CombatPump()
	qgSetNormalPool(pl, 5)
	frames = qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_8", 1)) })
	if len(frames) != 0 || s.qgHasBuff(pl, qgTestFast) || link.hold != "" || qgNormalPool(pl) != 5 {
		t.Fatalf("轻功值不足应拒绝: %s pool=%d", qgFrameOps(frames), qgNormalPool(pl))
	}
	qgSetNormalPool(pl, 150)

	// 骑乘中：忽略。
	pl.ride.mounted = true
	frames = qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_8", 1)) })
	pl.ride.mounted = false
	if len(frames) != 0 || link.hold != "" {
		t.Fatalf("骑乘中应忽略: %s hold=%q", qgFrameOps(frames), link.hold)
	}

	// 瞬时动作的 marker 1：不是按住型，零帧。
	frames = qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_7", 1)) })
	if len(frames) != 0 || link.hold != "" {
		t.Fatalf("qinggong_7 的 marker 1 应零帧: %s hold=%q", qgFrameOps(frames), link.hold)
	}
	if qgNormalPool(pl) != 150 {
		t.Fatalf("以上都不该扣点：轻功值 = %d", qgNormalPool(pl))
	}
}

// qgHasProp 帧序里有没有某单属性帧。
func qgHasProp(t *testing.T, frames [][]byte, name string) bool {
	t.Helper()
	for _, props := range qgPropFrames(t, frames) {
		if _, ok := props[name]; ok {
			return true
		}
	}
	return false
}

// TestQingGongHoldLightBody 轻身术（qinggong_9 缓降）的按住全链路（用户「轻身术无效」：
// 此前被排除在按住型之外，客户端连发 qinggong_9 1 服务端零应答）：按下扣 Consume＋挂
// buf_qg_light、帧序按官服（点数帧 → 槽串 → m169 加）、不动速度位；按住期间连发不重复扣；
// 每拍按它自己的 CCQGP −10；松开摘（m169 摘 → 清槽）、在途的拍作废；空中反复按下 / 松开每次
// 都重新受理；轻功值见底状态自动结束；缓降不在身的松开零应答、不清链。
func TestQingGongHoldLightBody(t *testing.T) {
	s, pl, timers := qgHoldFixture(t)
	link := qgLinkOf(pl)
	const light = "buf_qg_light"

	frames := qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_9", 1)) })
	qgWantProp(t, frames, "QingGongPoint", 140)
	if !qgBuff169(t, frames, light, false) || !s.qgHasBuff(pl, light) {
		t.Fatalf("按下应挂缓降 buff: %s", qgFrameOps(frames))
	}
	// 帧序按官服（江湖禁地-暮色 803.08s）：点数帧 → 槽串 → m169 加。
	if point, slot, add := qgLightFrameOrder(t, frames, light); !(point < slot && slot < add) {
		t.Fatalf("按下帧序应为点数帧 → 槽串 → m169 加（点数=%d 槽串=%d 加=%d）: %s", point, slot, add, qgFrameOps(frames))
	}
	if link.hold != "qinggong_9" || link.holdDrain != 10 || link.holdTick != 1000 {
		t.Fatalf("按住态 = %q drain=%d tick=%d，要 qinggong_9 / 10 / 1000", link.hold, link.holdDrain, link.holdTick)
	}
	// 缓降是客户端按 buff 自己做的，服务端不动速度位。
	if qgHasProp(t, frames, "MoveSpeed") || qgHasProp(t, frames, "RunSpeedAdd") {
		t.Fatalf("缓降不该动速度位: %s", qgFrameOps(frames))
	}

	// 按住期间连发同一条（会话 50704：0.9 秒 16 条）：不重复扣点、不重挂。
	for i := 0; i < 15; i++ {
		if frames = qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_9", 1)) }); len(frames) != 0 {
			t.Fatalf("第 %d 条连发应零帧: %s", i+2, qgFrameOps(frames))
		}
	}
	if got := qgNormalPool(pl); got != 140 {
		t.Fatalf("连发后轻功值 = %d，要 140（不重复扣点）", got)
	}

	// 扣点拍：每拍 −10（buf_qg_light 的 CCQGP，不是疾跑的 −7）。
	frames = qgCapture(t, pl, func() { timers.fireOne() })
	qgWantProp(t, frames, "QingGongPoint", 130)

	// 松开：摘、清态；在途的拍作废。帧序按官服：m169 摘 → 清槽。
	frames = qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_9", 0)) })
	if !qgBuff169(t, frames, light, true) || s.qgHasBuff(pl, light) || link.hold != "" {
		t.Fatalf("松开应摘缓降 buff 并清按住态: %s hold=%q", qgFrameOps(frames), link.hold)
	}
	if remove, clear := qgLightEndOrder(t, frames, light); !(remove < clear) {
		t.Fatalf("松开帧序应为 m169 摘 → 清槽（摘=%d 清槽=%d）: %s", remove, clear, qgFrameOps(frames))
	}
	if frames = qgCapture(t, pl, func() { timers.fire() }); len(frames) != 0 || qgNormalPool(pl) != 130 {
		t.Fatalf("松开后不应再扣点: %s pool=%d", qgFrameOps(frames), qgNormalPool(pl))
	}

	// 空中反复「按下 → 松开 → 再按下」：每次按下都重新受理（各扣 10、重挂缓降），松开即摘
	//（官服 13 段按住各以 −10 起、以松开收）。
	for i, want := range []int{120, 110, 100} {
		frames = qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_9", 1)) })
		if !qgBuff169(t, frames, light, false) || !s.qgHasBuff(pl, light) || qgNormalPool(pl) != want {
			t.Fatalf("第 %d 次再按应重新受理: pool=%d（要 %d）hold=%q %s", i+1, qgNormalPool(pl), want, link.hold, qgFrameOps(frames))
		}
		frames = qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_9", 0)) })
		if !qgBuff169(t, frames, light, true) || s.qgHasBuff(pl, light) || link.hold != "" {
			t.Fatalf("第 %d 次松开应摘缓降: %s hold=%q", i+1, qgFrameOps(frames), link.hold)
		}
	}

	// 再按后轻功值见底状态自动结束（前几轮在途的拍作废，只有本轮这一拍扣）。
	s.handleQingGongAction(pl, qgAction("qinggong_9", 1)) // 100 → 90
	qgSetNormalPool(pl, 8)
	frames = qgCapture(t, pl, func() { timers.fire() })
	qgWantProp(t, frames, "QingGongPoint", 0)
	if !qgBuff169(t, frames, light, true) || s.qgHasBuff(pl, light) || link.hold != "" {
		t.Fatalf("轻功值耗尽应结束状态: %s hold=%q", qgFrameOps(frames), link.hold)
	}

	// 游离松开（缓降不在身）：零应答——滑翔态里也不清链（官服 5 份有轻身术上报的抓包：不在身的
	// qinggong_9 0 9/9 零应答）。
	link.curType, link.stage = 24, 1
	frames = qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_9", 0)) })
	if len(frames) != 0 || link.curType != 24 || link.stage != 1 {
		t.Fatalf("缓降不在身的松开应零应答、不清链: %s cur=%d stage=%d", qgFrameOps(frames), link.curType, link.stage)
	}
	link.curType, link.stage = 0, 0
}

// qgLightFrameOrder 按下帧序里点数帧、槽串帧（某个 BufferInfoN 非空）、该 buff 的 m169 加帧
// 各自的下标（没有＝-1）。
func qgLightFrameOrder(t *testing.T, frames [][]byte, buff string) (point, slot, add int) {
	t.Helper()
	point, slot, add = -1, -1, -1
	for i, frame := range frames {
		switch {
		case qgHasProp(t, [][]byte{frame}, "QingGongPoint"):
			point = i
		case qgIsBuffSlotFrame(t, frame, false):
			slot = i
		case qgBuff169(t, [][]byte{frame}, buff, false):
			add = i
		}
	}
	return point, slot, add
}

// qgLightEndOrder 松开帧序里该 buff 的 m169 摘帧、清槽帧（某个 BufferInfoN 置空）的下标。
func qgLightEndOrder(t *testing.T, frames [][]byte, buff string) (remove, clear int) {
	t.Helper()
	remove, clear = -1, -1
	for i, frame := range frames {
		switch {
		case qgBuff169(t, [][]byte{frame}, buff, true):
			remove = i
		case qgIsBuffSlotFrame(t, frame, true):
			clear = i
		}
	}
	return remove, clear
}

// qgIsBuffSlotFrame 是不是 buff 槽串帧：0x10 里带某个 BufferInfoN，值为空（cleared）或非空。
func qgIsBuffSlotFrame(t *testing.T, frame []byte, cleared bool) bool {
	t.Helper()
	for _, props := range qgPropFrames(t, [][]byte{frame}) {
		for name, value := range props {
			if strings.HasPrefix(name, "BufferInfo") && (value == "") == cleared {
				return true
			}
		}
	}
	return false
}

// TestQingGongLightReportsIgnoredInRushWindow 冲刺窗口内的轻身术「按下」上报忽略（会话
// 50704：217 冲刺之后同一簇里夹带 qinggong_9 1）——受理它会按「初级轻功开始」清掉刚受理的
// 冲刺段。段活跃期间与段接受后 1.5s 内都算窗口内；出窗后按住照常受理。「松开」上报不受
// 窗口影响：缓降在身才摘，摘的时候链不动。
func TestQingGongLightReportsIgnoredInRushWindow(t *testing.T) {
	s, pl, _ := qgHoldFixture(t)
	link := qgLinkOf(pl)
	const light = "buf_qg_light"
	qgSetPool(pl, 150)

	// 真实路径受理一段冲刺：段活跃。
	frames := qgCapture(t, pl, func() { s.handleQingGongOp(pl, qgRushMsg("qgskill_gj_air_rush_1_typ1")) })
	if link.curType != qinggong.TypeRush1 || link.stage != 1 {
		t.Fatalf("前置：一段应受理: %s cur=%d stage=%d", qgFrameOps(frames), link.curType, link.stage)
	}
	pool, normal := qgPoolOf(pl), qgNormalPool(pl)
	// 同一簇里的瞬态上报：起（1）被窗口吞掉，落（0）缓降不在身——都零帧，链不动、不扣点、
	// 不挂缓降。
	for _, marker := range []int32{1, 1, 0} {
		frames = qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_9", marker)) })
		if len(frames) != 0 || link.curType != qinggong.TypeRush1 || link.stage != 1 ||
			link.hold != "" || s.qgHasBuff(pl, light) {
			t.Fatalf("冲刺窗口内 qinggong_9 %d 应忽略: %s cur=%d stage=%d hold=%q",
				marker, qgFrameOps(frames), link.curType, link.stage, link.hold)
		}
	}
	if qgPoolOf(pl) != pool || qgNormalPool(pl) != normal {
		t.Fatalf("瞬态上报不该扣点: 高阶池 %d→%d 普通池 %d→%d", pool, qgPoolOf(pl), normal, qgNormalPool(pl))
	}

	// 段已被清掉、但距段接受不足 1.5s：仍忽略。
	link.curType, link.stage, link.rushName = 0, 0, ""
	link.lastRushAccept = time.Now()
	frames = qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_9", 1)) })
	if len(frames) != 0 || link.hold != "" || qgNormalPool(pl) != normal {
		t.Fatalf("段接受后 1.5s 内应忽略: %s hold=%q pool=%d", qgFrameOps(frames), link.hold, qgNormalPool(pl))
	}

	// 出窗：按住照常受理。
	link.lastRushAccept = time.Now().Add(-2 * time.Second)
	frames = qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_9", 1)) })
	if link.hold != "qinggong_9" || !s.qgHasBuff(pl, light) {
		t.Fatalf("出窗后应受理缓降: %s hold=%q", qgFrameOps(frames), link.hold)
	}

	// 缓降在身时又起了一段冲刺（进窗口）：松开照摘，链不动。
	qgSetPool(pl, 150)
	s.handleQingGongOp(pl, qgRushMsg("qgskill_gj_air_rush_1_typ1"))
	if link.curType != qinggong.TypeRush1 || link.stage != 1 || link.hold != "qinggong_9" {
		t.Fatalf("前置：冲刺应受理、缓降仍在身: cur=%d stage=%d hold=%q", link.curType, link.stage, link.hold)
	}
	frames = qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_9", 0)) })
	if !qgBuff169(t, frames, light, true) || link.hold != "" || s.qgHasBuff(pl, light) ||
		link.curType != qinggong.TypeRush1 || link.stage != 1 {
		t.Fatalf("窗口内的松开应只摘缓降、不动链: %s hold=%q cur=%d stage=%d", qgFrameOps(frames), link.hold, link.curType, link.stage)
	}
}

// TestQingGongHoldClearsChain 滑翔态里按下神行：链清空在前（滑翔 buff 摘、链态归零），
// 再受理按住。
func TestQingGongHoldClearsChain(t *testing.T) {
	s, pl, _ := qgHoldFixture(t)
	link := qgLinkOf(pl)
	link.curType, link.stage = 24, 1
	s.sendFrames(pl, s.qgAddBuffFrames(pl, buffQGGliding, glidingBuffMS, 1))
	if !s.qgHasBuff(pl, buffQGGliding) {
		t.Fatal("前置：滑翔 buff 应在身")
	}
	frames := qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_8", 1)) })
	if link.curType != 0 || link.stage != 0 || s.qgHasBuff(pl, buffQGGliding) {
		t.Fatalf("按下神行应清链: cur=%d stage=%d gliding=%t", link.curType, link.stage, s.qgHasBuff(pl, buffQGGliding))
	}
	glideRemove, fastAdd := -1, -1
	for i, frame := range frames {
		if frame[0] != 0x1E || qgCustomID(frame) != 169 {
			continue
		}
		values := qgCustomValues(t, frame)
		if len(values) < 3 {
			continue
		}
		switch {
		case values[1].Int32 == 1 && values[2].Text == buffQGGliding:
			glideRemove = i
		case values[1].Int32 == 0 && values[2].Text == qgTestFast:
			fastAdd = i
		}
	}
	if glideRemove < 0 || fastAdd < 0 || glideRemove > fastAdd {
		t.Fatalf("链清空应先于疾跑挂载（滑翔摘=%d 疾跑挂=%d）: %s", glideRemove, fastAdd, qgFrameOps(frames))
	}
	if link.hold != "qinggong_8" {
		t.Fatalf("应进入按住态: %q", link.hold)
	}
}

// TestQingGongHoldSwitchAction 另一个按住型动作在身时按下神行：旧状态先结束（摘它的
// buff），再受理新的；松开上报的动作名不是在身的那个＝按住态不动；旧状态那轮在途的
// 扣点定时器作废。
func TestQingGongHoldSwitchAction(t *testing.T) {
	s, pl, timers := qgHoldFixture(t)
	link := qgLinkOf(pl)
	pl.roleState.QingGongCategories = append(pl.roleState.QingGongCategories, "qinggong_2")
	s.handleQingGongAction(pl, qgAction("qinggong_2", 1)) // 140，排踏水的一拍
	if link.hold != "qinggong_2" {
		t.Fatalf("前置：踏波行应在身，hold=%q", link.hold)
	}
	// 别的动作的松开上报：在身的不是它，按住态不动。
	frames := qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_8", 0)) })
	if len(frames) != 0 || link.hold != "qinggong_2" || !s.qgHasBuff(pl, qgTestDrift) {
		t.Fatalf("别的动作的松开应忽略: %s hold=%q", qgFrameOps(frames), link.hold)
	}
	// 按下神行：踏水 buff 摘、疾跑挂。
	frames = qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_8", 1)) })
	if !qgBuff169(t, frames, qgTestDrift, true) || s.qgHasBuff(pl, qgTestDrift) {
		t.Fatalf("切换动作应先摘旧状态: %s", qgFrameOps(frames))
	}
	if !qgBuff169(t, frames, qgTestFast, false) || link.hold != "qinggong_8" {
		t.Fatalf("切换动作应受理新的: %s hold=%q", qgFrameOps(frames), link.hold)
	}
	// 踏水的一拍与疾跑的一拍一起到点：只有疾跑这一拍扣（130→123）。
	frames = qgCapture(t, pl, func() { timers.fire() })
	qgWantProp(t, frames, "QingGongPoint", 123)
	if n := len(qgPropFrames(t, frames)); n != 1 || qgNormalPool(pl) != 123 {
		t.Fatalf("切换前的旧拍应作废：点数帧 %d 张、轻功值 = %d，要 1 张 / 123: %s", n, qgNormalPool(pl), qgFrameOps(frames))
	}
}

// TestQingGongHoldKeepsChainClearOnRelease 其余非链动作（夹具里的雁行功 qinggong_7）的松开
// 上报＝初级轻功开始＝清链，这条老语义不受按住态影响、也没有被轻身术带着改：按住神行时
// 缓降不在身的 qinggong_9 0 零应答、链不动（它只是「松开缓降」），qinggong_7 0 照旧清链；
// 两者都不动按住态。神行自己的松开既结束按住也清链。
func TestQingGongHoldKeepsChainClearOnRelease(t *testing.T) {
	s, pl, _ := qgHoldFixture(t)
	link := qgLinkOf(pl)
	s.handleQingGongAction(pl, qgAction("qinggong_8", 1))

	// 按住期间起了高阶链（腾跃后滑翔）。
	link.curType, link.stage = 24, 1
	s.sendFrames(pl, s.qgAddBuffFrames(pl, buffQGGliding, glidingBuffMS, 1))
	// 缓降不在身的松开上报：零应答，链与神行都不动。
	frames := qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_9", 0)) })
	if len(frames) != 0 || link.curType != 24 || link.stage != 1 || !s.qgHasBuff(pl, buffQGGliding) {
		t.Fatalf("缓降不在身的松开不该清链: %s cur=%d stage=%d gliding=%t",
			qgFrameOps(frames), link.curType, link.stage, s.qgHasBuff(pl, buffQGGliding))
	}
	if link.hold != "qinggong_8" || !s.qgHasBuff(pl, qgTestFast) {
		t.Fatalf("别的动作的松开不该动按住态: hold=%q fast=%t", link.hold, s.qgHasBuff(pl, qgTestFast))
	}
	// 其余非链动作的松开：照旧清链，神行还在身。
	s.handleQingGongAction(pl, qgAction("qinggong_7", 0))
	if link.curType != 0 || link.stage != 0 || s.qgHasBuff(pl, buffQGGliding) {
		t.Fatalf("按住期间其余非链动作的松开应照旧清链: cur=%d stage=%d gliding=%t",
			link.curType, link.stage, s.qgHasBuff(pl, buffQGGliding))
	}
	if link.hold != "qinggong_8" || !s.qgHasBuff(pl, qgTestFast) {
		t.Fatalf("qinggong_7 的松开不该动按住态: hold=%q fast=%t", link.hold, s.qgHasBuff(pl, qgTestFast))
	}

	// 神行自己的松开：按住结束，链也清。
	link.curType, link.stage = 24, 1
	s.sendFrames(pl, s.qgAddBuffFrames(pl, buffQGGliding, glidingBuffMS, 1))
	frames = qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_8", 0)) })
	if link.hold != "" || s.qgHasBuff(pl, qgTestFast) || link.curType != 0 || s.qgHasBuff(pl, buffQGGliding) {
		t.Fatalf("神行自己的松开应结束按住并清链: hold=%q cur=%d gliding=%t fast=%t %s",
			link.hold, link.curType, s.qgHasBuff(pl, buffQGGliding), s.qgHasBuff(pl, qgTestFast), qgFrameOps(frames))
	}
}

// TestQingGongHoldTickSelfEndsAfterLeave 按住中离场（断线 / 退到选角 / 非法客户端都走
// playerLeave）：玩家已出表，在途的扣点拍到点查不到状态 buff——只收态，不扣点、不发帧。
// qinggonghold.go 没有另挂离场清理，靠的就是这一条。
func TestQingGongHoldTickSelfEndsAfterLeave(t *testing.T) {
	s, pl, timers := qgHoldFixture(t)
	link := qgLinkOf(pl)
	s.handleQingGongAction(pl, qgAction("qinggong_8", 1)) // 140，排一拍
	s.playerLeave(pl)
	frames := qgCapture(t, pl, func() { timers.fire() })
	if link.hold != "" || len(frames) != 0 || qgNormalPool(pl) != 140 {
		t.Fatalf("离场后在途的扣点拍应只收态: hold=%q pool=%d %s", link.hold, qgNormalPool(pl), qgFrameOps(frames))
	}
}

// TestQingGongPacksPushOnLearnAndLevelUp 心法属性效果进面板并重推：学会当刻推新层的
// 加成位；升层后可推面（SndJumpSpeedAdd）与不在可推面的速度位（DriftSpeedAdd）都
// 跟着走；登录物化帧读的快照同值。
func TestQingGongPacksPushOnLearnAndLevelUp(t *testing.T) {
	s, pl, _ := qgHoldFixture(t)
	s.markPanelSynced(pl)
	st := &pl.roleState
	skill, ok := qingGongCatalogSet.Skill("QG_T_002")
	if !ok {
		t.Fatal("夹具应有 QG_T_002")
	}
	frames := qgCapture(t, pl, func() { s.sendFrames(pl, s.qgLearnSkill(pl, skill.ID, skill, true)) })
	qgWantProp(t, frames, "SndJumpSpeedAdd", 1)
	panel := func(name string) float64 {
		return entergen.PanelOf(*st, derefBookOrZero(runningBookOf(st))).Snapshot().Slot(name)
	}
	if got := panel("SndJumpSpeedAdd"); got != 1 {
		t.Fatalf("学会后面板 SndJumpSpeedAdd = %v，要 1", got)
	}

	// 升到 2 层：二段跳跃速度 1.5；踏波速度 0.5 不在可推面，显式补推。
	st.QingGongLevel[skill.ID] = 2
	frames = qgCapture(t, pl, func() { s.pushQingGongPanel(pl) })
	qgWantProp(t, frames, "SndJumpSpeedAdd", 1.5)
	qgWantProp(t, frames, "DriftSpeedAdd", 0.5)

	// 升层的补推入口（三条升层路径共用的 facultyLevelUpExtras）同样带。
	st.QingGongLevel[skill.ID] = 5
	frames = qgCapture(t, pl, func() {
		s.facultyLevelUpExtras(pl, facultyTarget{kind: facultyKindQingGong, configID: skill.ID})
	})
	qgWantProp(t, frames, "SndJumpSpeedAdd", 3)
	if got := panel("SndJumpSpeedAdd"); got != 3 {
		t.Fatalf("5 层面板 SndJumpSpeedAdd = %v，要 3", got)
	}

	// 没变化的位不重推。
	frames = qgCapture(t, pl, func() { s.pushQingGongPanel(pl) })
	if len(frames) != 0 {
		t.Fatalf("没变化应零帧: %s", qgFrameOps(frames))
	}

	// 没有面板基线（没经过登录 / 切图整推的会话）不推：随后的整推自带新来源。
	st.QingGongLevel[skill.ID] = 3
	saved := pl.panelSynced
	pl.panelSynced = nil
	frames = qgCapture(t, pl, func() { s.pushQingGongPanel(pl) })
	pl.panelSynced = saved
	if len(frames) != 0 {
		t.Fatalf("没有基线应零帧: %s", qgFrameOps(frames))
	}
}

// TestQingGongCatalogRegistersPacks 大轻功目录装载时登记心法属性包取面（与 View46 行、
// QingGongRec 同一次登记）并装入 buff 参数包集。
func TestQingGongCatalogRegistersPacks(t *testing.T) {
	_, pl, _ := qgHoldFixture(t)
	if !entergen.Registered().QingGongPacks {
		t.Fatal("心法属性包取面应随目录装载登记")
	}
	if qgBuffPacksCached == nil || qgBuffPacksCached.Count(modifypack.Buff) != 7 {
		t.Fatalf("buff 参数包集应装入夹具的 7 张包: %+v", qgBuffPacksCached)
	}
	st := &pl.roleState
	st.QingGongSkills = append(st.QingGongSkills, "QG_T_002", "QG_unknown")
	st.QingGongLevel = map[string]int32{"QG_T_002": 4}
	sources := qingGongPacksOf(*st)
	if len(sources) != 1 || sources[0].ID != "QG_T_002" || strings.Join(sources[0].Packs, ",") != "88004,88011" {
		t.Fatalf("取面 = %+v，要只有 QG_T_002 的 4 层两张包（目录里没有的实例不给）", sources)
	}
}

// TestQingGongHoldStaleTimer 上一轮的扣点定时器还在途就松开、再按：两个定时器一起
// 到点，只有新一轮的这一拍扣点（上一轮的按代次作废——否则每拍扣两份、越扣越快）。
func TestQingGongHoldStaleTimer(t *testing.T) {
	s, pl, timers := qgHoldFixture(t)
	s.handleQingGongAction(pl, qgAction("qinggong_8", 1)) // 140，排第一拍
	s.handleQingGongAction(pl, qgAction("qinggong_8", 0)) // 松开：第一拍还在途
	frames := qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction("qinggong_8", 1)) })
	qgWantProp(t, frames, "QingGongPoint", 130)
	frames = qgCapture(t, pl, func() { timers.fire() })
	// 只有新一轮的一拍：一张点数帧、池 130−7。
	qgWantProp(t, frames, "QingGongPoint", 123)
	if n := len(qgPropFrames(t, frames)); n != 1 || qgNormalPool(pl) != 123 {
		t.Fatalf("在途的旧拍应作废：点数帧 %d 张、轻功值 = %d，要 1 张 / 123: %s", n, qgNormalPool(pl), qgFrameOps(frames))
	}
}

// TestQingGongHoldDrainRealRoot 部署根对拍（NINEYIN_QINGGONG_ROOT）：动作表里 UseType=1
// 且带状态 buff 的正是这八个——踏波行 / 神行无踪 / 壁虎游墙 / 上天梯 / 遁沙行 / 轻身术 /
// 鲸起潮生 / 玄蛟坠渊，状态 buff 的 1 级逐级行给出拍长与每拍扣点；心法 buff 包按目标
// buff 各减各的（疾跑：五门单层心法各 +1；踏水：踏波行 4 层起 +1；缓降：只有 QG_EM_007
// 一层 +1；爬墙 / 遁沙 / 泳姿：没有心法管）。多出别的按住型动作、心法的 CCQGP 行指向
// 别的 buff，都要过目。
func TestQingGongHoldDrainRealRoot(t *testing.T) {
	qgRealRoot(t)
	root := os.Getenv("NINEYIN_QINGGONG_ROOT")
	packs, err := modifypack.Load(root, modifypack.Buff)
	if err != nil {
		t.Fatal(err)
	}
	prevPacks := qgBuffPacksCached
	qgBuffPacksCached = packs
	t.Cleanup(func() { qgBuffPacksCached = prevPacks })
	skills, err := skilldata.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	set := qingGongCatalogSet
	want := map[string]struct {
		buff      string
		drain, ms int
	}{
		"qinggong_2":  {"buf_qg_drift", 7, 1000},
		"qinggong_8":  {"buf_qg_fast", 7, 1000},
		"qinggong_9":  {"buf_qg_light", 10, 1000},
		"qinggong_10": {"buf_qg_climb", 7, 1000},
		"qinggong_11": {"buf_qg_climb", 7, 1000},
		"qinggong_26": {"buf_qg_under_sand", 1, 1000},
		"qinggong_27": {"buf_qg_swim_raise", 4, 1000},
		"qinggong_28": {"buf_qg_swim_sink", 4, 1000},
	}
	// 全集：目录里被认下的按住型动作与上表一致。
	seen := map[string]bool{}
	for _, id := range set.Actions.IDs() {
		if num, ok := qinggong.ActionNumber(id); ok {
			if _, hold := qgHoldDef(num, id); hold {
				seen[id] = true
			}
		}
	}
	for id := range want {
		if !seen[id] {
			t.Errorf("%s 应是按住型动作", id)
		}
	}
	for id := range seen {
		if _, ok := want[id]; !ok {
			t.Errorf("目录里多出按住型动作 %s，要过目", id)
		}
	}
	for id, w := range want {
		def, _ := set.Actions.Lookup(id)
		buff, err := skills.Buff(w.buff, 1)
		if err != nil {
			t.Fatal(err)
		}
		if def.BufferID != w.buff || buff.EffectTimerMS != w.ms || buff.LifeTimeMS <= 0 || qgDrainOf(t, skills, w.buff, nil) != w.drain {
			t.Errorf("%s：状态 buff %s / %dms / 每拍 %d，要 %s / %dms / 每拍 %d",
				id, def.BufferID, buff.EffectTimerMS, qgDrainOf(t, skills, w.buff, nil), w.buff, w.ms, w.drain)
		}
	}
	// 心法减耗锚点。
	fastPassives := map[string]int32{"QG_WD_001": 1, "QG_EM_002": 1, "QG_GB_005": 1, "QG_JL_004": 1, "QG_JZ_005": 1}
	for _, c := range []struct {
		buff    string
		learned map[string]int32
		want    int
	}{
		{"buf_qg_fast", map[string]int32{"QG_WD_001": 1}, 6},
		{"buf_qg_fast", fastPassives, 2},
		{"buf_qg_fast", map[string]int32{"QG_JH_02_001": 5}, 7}, // 踏水的心法不减疾跑
		{"buf_qg_drift", map[string]int32{"QG_JH_02_001": 3}, 7},
		{"buf_qg_drift", map[string]int32{"QG_JH_02_001": 4}, 6},
		{"buf_qg_drift", map[string]int32{"QG_JH_02_001": 4, "QG_SL_005": 1, "QG_JL_007": 1}, 4},
		{"buf_qg_drift", fastPassives, 7}, // 疾跑的心法不减踏水
		{"buf_qg_light", map[string]int32{"QG_EM_007": 1}, 9},
		{"buf_qg_light", fastPassives, 10}, // 疾跑的心法不减缓降
	} {
		if got := qgDrainOf(t, skills, c.buff, c.learned); got != c.want {
			t.Errorf("%s 心法 %v 下每拍扣 = %d，要 %d", c.buff, c.learned, got, c.want)
		}
	}
	// 全部心法满层在学：疾跑 −5、踏水 −3，缓降只收了 QG_EM_007 一层（−1）；爬墙 / 遁沙 /
	// 两个泳姿没有心法管。
	all := map[string]int32{}
	for _, skill := range set.Skills.All() {
		all[skill.ID] = skill.MaxLevel
	}
	for _, c := range []struct {
		buff string
		want int
	}{
		{"buf_qg_fast", 2}, {"buf_qg_drift", 4}, {"buf_qg_climb", 7}, {"buf_qg_under_sand", 1},
		{"buf_qg_light", 9}, {"buf_qg_swim_raise", 4}, {"buf_qg_swim_sink", 4},
	} {
		if got := qgDrainOf(t, skills, c.buff, all); got != c.want {
			t.Errorf("全部心法满层：%s 每拍扣 = %d，要 %d", c.buff, got, c.want)
		}
	}
	// 心法引用的 CCQGP 行只指向这三张 buff（buf_qg_light 是轻身术）；出现别的目标要过目。
	targets := map[string]bool{"buf_qg_fast": true, "buf_qg_drift": true, "buf_qg_light": true}
	for _, skill := range set.Skills.All() {
		for _, level := range skill.Levels {
			for _, pid := range level.Buff {
				pack, found := packs.Pack(modifypack.Buff, pid)
				if !found {
					t.Errorf("%s L%d 的 buff 包 %s 不在 buffpack", skill.ID, level.Level, pid)
					continue
				}
				for _, row := range pack.Rows {
					if row.Prop == qgHoldBuffParam && !targets[row.Target] {
						t.Errorf("%s L%d 包 %s 的 CCQGP 行指向 %s，要过目", skill.ID, level.Level, pid, row.Target)
					}
				}
			}
		}
	}
}

// TestQingGongPackPropsRealRoot 部署根对拍（NINEYIN_QINGGONG_ROOT）：心法属性包落到的每一位，
// 要么在可推面（panelDeltaFrames 自己推），要么在 qgPackProps 里显式补推，要么另有通路
// （MaxGJQingGongPointAdd → pushQingGongVitals；DropHeightAdd 不在官服属性表）。包里多出
// 别的位这里报错——不补进 qgPackProps 的话，学会 / 升层后客户端停在旧值。可推面按部署根
// 的标志文件算（测试进程里装的是测试数据那份）。
func TestQingGongPackPropsRealRoot(t *testing.T) {
	qgRealRoot(t)
	root := os.Getenv("NINEYIN_QINGGONG_ROOT")
	packs, err := modifypack.Load(root, modifypack.Prop)
	if err != nil {
		t.Fatal(err)
	}
	pushable, err := attrdef.LoadPushFlagsFile(filepath.Join(root, attrdef.PushFlagsFileName))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, skill := range qingGongCatalogSet.Skills.All() {
		for _, level := range skill.Levels {
			for _, pid := range level.Prop {
				pack, found := packs.Prop(pid)
				if !found {
					t.Errorf("%s L%d 的属性包 %s 不在 proppack", skill.ID, level.Level, pid)
					continue
				}
				for _, row := range pack.Rows {
					if seen[row.Prop] {
						continue
					}
					seen[row.Prop] = true
					switch {
					case pushable[row.Prop], slices.Contains(qgPackProps, row.Prop),
						row.Prop == "MaxGJQingGongPointAdd", row.Prop == "DropHeightAdd":
					default:
						t.Errorf("%s L%d 包 %s：%s 没有下发通路（不在可推面、不在 qgPackProps）", skill.ID, level.Level, pid, row.Prop)
					}
				}
			}
		}
	}
	// 反向：进了可推面的位要从 qgPackProps 里拿掉——通用 delta 已经推了，这里再推是重复帧。
	for _, name := range qgPackProps {
		if pushable[name] {
			t.Errorf("qgPackProps 的 %s 已在可推面，应从名单里拿掉", name)
		}
	}
}

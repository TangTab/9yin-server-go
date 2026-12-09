package fssoloworld

// gmstate_test.go gm state 读内存实际值：五维总量＝基础位＋加成位、血蓝 / 招架 / 怒气
// 取战斗会话态的当前值与上限、战斗面板位取容器快照。此前读的是存档白板（五维基础位、
// 血蓝上限白板），与人物面板对不上（2026-12-08 用户报）。

import (
	"fmt"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// gmStateKV gm state 应答 → key → value（面板 data.js parseState 同款：逐行剥前导 >、
// 按空格切段、段内首个 = 分 key / value）。
func gmStateKV(out string) map[string]string {
	kv := map[string]string{}
	for _, line := range strings.Split(out, "\r") {
		for _, seg := range strings.Split(strings.TrimPrefix(line, ">"), " ") {
			if i := strings.IndexByte(seg, '='); i > 0 {
				kv[seg[:i]] = seg[i+1:]
			}
		}
	}
	return kv
}

func TestGmStateReadsEffectiveValues(t *testing.T) {
	s, pl, frames, gm := newGmDebugFixture(t)
	s.players.SetupPlayerName(pl.Conn1, pl.Conn2, "测试侠")
	if !s.storeLoadEnter(0, storeEnterPayload(pl)) {
		t.Fatal("storeLoadEnter rejected")
	}
	snapshot := func() *entergen.PanelSnapshot {
		return entergen.PanelOf(pl.roleState, derefBookOrZero(runningBookOf(&pl.roleState))).Snapshot()
	}
	liveOf := func() (live playerLive, mp int) {
		pl.combat.mu.Lock()
		defer pl.combat.mu.Unlock()
		return pl.combat.live, pl.combat.mp
	}

	// 一个带属性行的 buff（不依赖数据根：脚本挂 buff 时写的行直接进面板来源，
	// entergen.buffSource）：臂力加成 +5、血上限加成 +40——总量从此不等于存档白板。
	pl.roleState.Buffs = append(pl.roleState.Buffs, rolestate.ActiveBuff{ConfigID: "buf_gmstate", ScriptRows: []rolestate.BuffScriptRow{
		{Prop: "StrAdd", Value: 5}, {Prop: "MaxHPAdd", Value: 40},
	}})
	s.syncVitals(pl) // 上限变了：会话态对齐（当前值保留、钳进新上限）
	*frames = nil
	// 存档侧的当前值：修为 / 潜能余额、性别、攻击模式（都取内存里此刻的值）。
	pl.roleState.Faculty, pl.roleState.HoldFaculty, pl.roleState.Sex, pl.roleState.PKMode = 777, 88, 2, 2

	// 段内不带空格（面板按空格切段）。
	kv := gmStateKV(gm("state", "acct"))
	if kv["account"] != "acct" || kv["name"] != "测试侠" || kv["state"] != "Online" {
		t.Fatalf("身份行: %v", kv)
	}
	wantArchive := map[string]string{"faculty": "777", "hold": "88", "sex": "2", "pk": "2", "buffs": "1", "skills": fmt.Sprint(len(pl.roleState.Skills))}
	if running := runningBookOf(&pl.roleState); running != nil {
		wantArchive["cur"], wantArchive["curLevel"] = running.ConfigID, fmt.Sprint(running.Level)
	}
	for key, w := range wantArchive {
		if kv[key] != w {
			t.Errorf("%s = %q, want %q", key, kv[key], w)
		}
	}
	// 五维＝总量(基础+加成)：臂力总量是白板 +5，不是存档字段本身。
	sn := snapshot()
	base := pl.roleState.Str
	if sn.X("Str") != float64(base) || sn.Add("Str") != 5 {
		t.Fatalf("夹具：臂力基础位 %g（白板 %d）、加成位 %g", sn.X("Str"), base, sn.Add("Str"))
	}
	if kv["str"] != fmt.Sprintf("%d(%d+5)", base+5, base) {
		t.Fatalf("str 应为总量(基础+加成), got %q", kv["str"])
	}
	for _, dim := range []struct{ key, name string }{{"dex", "Dex"}, {"ing", "Ing"}, {"spi", "Spi"}, {"sta", "Sta"}} {
		if kv[dim.key] != gmXAdd(sn.X(dim.name), sn.Add(dim.name)) {
			t.Errorf("%s = %q, want %q", dim.key, kv[dim.key], gmXAdd(sn.X(dim.name), sn.Add(dim.name)))
		}
	}
	// 血上限＝面板 X 位＋加成位（血上限白板只是其中一项），当前血是会话态的当前值。
	live, mp := liveOf()
	maxHP := sn.X("MaxHP") + sn.Add("MaxHP")
	if sn.Add("MaxHP") < 40 || maxHP <= float64(pl.roleState.HP) {
		t.Fatalf("夹具：MaxHP %g（白板 %d）加成位 %g", maxHP, pl.roleState.HP, sn.Add("MaxHP"))
	}
	if live.maxHP != int(maxHP) {
		t.Fatalf("会话态血上限 %d 与面板 %g 不同步", live.maxHP, maxHP)
	}
	if want := fmt.Sprintf("%d/%d", live.hp, live.maxHP); kv["hp"] != want {
		t.Fatalf("hp = %q, want %q（当前 / 上限）", kv["hp"], want)
	}
	maxMP := sn.X("MaxMP") + sn.Add("MaxMP")
	if kv["mp"] != fmt.Sprintf("%d/%d", mp, int(maxMP)) {
		t.Fatalf("mp = %q, want %d/%d", kv["mp"], mp, int(maxMP))
	}
	// 战斗面板位：容器快照的 X 位与加成位。
	for _, want := range []string{
		"MaxHP:" + gmXAdd(sn.X("MaxHP"), sn.Add("MaxHP")),
		"MaxParry:" + gmXAdd(sn.X("MaxParry"), sn.Add("MaxParry")),
		"PhyDef:" + gmXAdd(sn.X("PhyDef"), sn.Add("PhyDef")),
		"MinMeleeDamage:" + gmXAdd(sn.X("MinMeleeDamage"), sn.Add("MinMeleeDamage")),
	} {
		if !strings.Contains(kv["panel"], want+",") && !strings.HasSuffix(kv["panel"], want) {
			t.Errorf("panel 行缺 %s: %q", want, kv["panel"])
		}
	}
	if strings.ContainsAny(kv["panel"], " \t") {
		t.Fatalf("panel 段内不能带空格: %q", kv["panel"])
	}

	// 掉血、耗蓝、格挡消耗、攒怒气 / 战意、进了警戒态之后：读数跟着会话态走。
	live.hp, live.parry, mp = live.maxHP/2, 1, 7
	pl.combat.mu.Lock()
	pl.combat.live.hp, pl.combat.live.parry, pl.combat.mp = live.hp, live.parry, mp
	pl.combat.live.fp, pl.combat.live.logic = 12, logicWarning
	pl.combat.mu.Unlock()
	gm("rage", "acct", "50")
	live, mp = liveOf()
	if live.sp != 50 {
		t.Fatalf("gm rage 应落会话态, got %d", live.sp)
	}
	kv = gmStateKV(gm("state", "acct"))
	want := map[string]string{
		"hp":    fmt.Sprintf("%d/%d", live.hp, live.maxHP),
		"mp":    fmt.Sprintf("%d/%d", mp, int(maxMP)),
		"parry": fmt.Sprintf("1/%d", s.parryValueTotal(pl)),
		"rage":  fmt.Sprintf("50/%d", live.maxSP),
		"fp":    "12",
		"logic": "2",
	}
	for key, w := range want {
		if kv[key] != w {
			t.Errorf("%s = %q, want %q", key, kv[key], w)
		}
	}
	// 白板没动：存档字段仍是建号值（读数没有反过来写存档）。
	if pl.roleState.HP == live.maxHP {
		t.Errorf("存档的血上限白板不应被读数改写: %d", pl.roleState.HP)
	}
}

// 会话态没建（没经过进场链）：按进场帧口径——存档当前值，0＝满值；上限取面板。
func TestGmStateWithoutSessionUsesArchiveCurrent(t *testing.T) {
	s, pl, _, gm := newGmDebugFixture(t)
	sn := entergen.PanelOf(pl.roleState, derefBookOrZero(runningBookOf(&pl.roleState))).Snapshot()
	maxHP, maxMP := int(sn.X("MaxHP")+sn.Add("MaxHP")), int(sn.X("MaxMP")+sn.Add("MaxMP"))
	pl.roleState.CurHP, pl.roleState.CurMP = maxHP-10, 3 // 存档里的当前值（相对上限取，不依赖夹具数值）
	kv := gmStateKV(gm("state", "acct"))
	pl.combat.mu.Lock()
	ready, mpReady := pl.combat.live.ready, pl.combat.mpReady
	pl.combat.mu.Unlock()
	if ready || mpReady {
		t.Fatalf("读数不应建会话态: live.ready=%t mpReady=%t", ready, mpReady)
	}
	if kv["hp"] != fmt.Sprintf("%d/%d", maxHP-10, maxHP) || kv["mp"] != fmt.Sprintf("3/%d", maxMP) {
		t.Fatalf("没建会话态应取存档当前值: hp=%q mp=%q", kv["hp"], kv["mp"])
	}
	// 存档当前值为 0＝未持久化：按满值。
	pl.roleState.CurHP, pl.roleState.CurMP = 0, 0
	if kv = gmStateKV(gm("state", "acct")); kv["hp"] != fmt.Sprintf("%d/%d", maxHP, maxHP) || kv["mp"] != fmt.Sprintf("%d/%d", maxMP, maxMP) {
		t.Fatalf("存档当前值为 0 应按满值: hp=%q mp=%q", kv["hp"], kv["mp"])
	}
	// 没进过战斗：怒气 0；逻辑态常态。
	if kv["rage"] == "" || !strings.HasPrefix(kv["rage"], "0/") || kv["logic"] != "0" || kv["fp"] != "0" {
		t.Fatalf("没进过战斗: rage=%q fp=%q logic=%q", kv["rage"], kv["fp"], kv["logic"])
	}

	// 没有角色档（未进场）：只有身份行可读，不崩。
	bare := s.players.AddPlayer(7, 2, "nolog")
	kv = gmStateKV(gm("state", "nolog"))
	if kv["account"] != "nolog" || kv["state"] != bare.State.String() {
		t.Fatalf("无角色档的身份行: %v", kv)
	}
}

// 会话态没建时怒气上限取登录面板的 MaxSP（与 ensureLiveLocked 同源）：跟着运行内功的
// 档位走（坐忘功 +30 → 80），不是容器快照里的位、也不是回退值 50。
func TestGmStateRageCapFollowsRunningBook(t *testing.T) {
	s, pl, _, gm := newGmDebugFixture(t)
	resetNeiGongCatalog()
	t.Cleanup(resetNeiGongCatalog)
	book := runningBookOfLevel(t, s, "ng_jh_001", 1)
	pl.roleState.NeiGong = []rolestate.NeiGongBook{book}
	pl.roleState.CurNeiGong = book.ConfigID
	pl.panel = nil // 运行书换了：战斗侧面板缓存作废，下面按新书重建
	cap := int(s.playerPanel(pl)["MaxSP"])
	if cap != int(entergen.RageCap(s.roleContext(pl))) || cap <= 50 {
		t.Fatalf("夹具：坐忘功的怒气上限 = %d, want 档位加成后的值（> 50）", cap)
	}
	kv := gmStateKV(gm("state", "acct"))
	if want := fmt.Sprintf("0/%d", cap); kv["rage"] != want {
		t.Fatalf("rage = %q, want %q（运行内功的档位）", kv["rage"], want)
	}
	if kv["cur"] != book.ConfigID || kv["curLevel"] != fmt.Sprint(book.Level) {
		t.Fatalf("运行内功读数: cur=%q curLevel=%q, want %s L%d", kv["cur"], kv["curLevel"], book.ConfigID, book.Level)
	}
}

// gmXAdd 负加成写成「基础-n」；整型槽不带小数点。
func TestGmXAdd(t *testing.T) {
	for _, c := range []struct {
		x, add float64
		want   string
	}{
		{99, 5, "104(99+5)"}, {99, 0, "99(99+0)"}, {99, -5, "94(99-5)"}, {3.9, -2.73, "1.17(3.9-2.73)"},
	} {
		if got := gmXAdd(c.x, c.add); got != c.want {
			t.Errorf("gmXAdd(%g, %g) = %q, want %q", c.x, c.add, got, c.want)
		}
	}
}

package fssoloworld

// vitalsync_test.go 上限变化后的生存态同步、打坐调息、切图重入的回归（2026-11-29
// 真机六项里的 3 / 6），另给经脉宿主用例提供面板帧文本助手（推导位单帧族 /
// 当前血蓝帧）。
//
// 真机成因（抓包 127-0-0-1-49227）：切图重入满血 162 → 基础属性批发白板 70/40
// 把当前血蓝盖掉 → 激活经脉把上限抬到 407（生存态没建，不出当前血蓝帧）→ 打坐
// 14 秒零回复帧（服务端按新上限的满值建生存态，认为满血；没用过蓝的会话整拍
// 被跳过）。

import (
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// derivedText 推导位单帧族的帧文本（vitalsync.go derivedPanelFrames，序同
// entergen.derivedNames）。
func derivedText(maxHP, maxMP, melee, shot, magic, phyHit, magicHit, dodge, phyVa, magicVa, vaDef, minMagicDef int) string {
	names := []string{"MaxHP", "MaxMP", "MeleePower", "ShotPower", "MagicPower", "PhyHit", "MagicHit", "Dodge", "PhyVa", "MagicVa", "VaDef", "MinMagicDef"}
	values := []int{maxHP, maxMP, melee, shot, magic, phyHit, magicHit, dodge, phyVa, magicVa, vaDef, minMagicDef}
	parts := make([]string, len(names))
	for i, name := range names {
		parts[i] = "P[1/1]{" + name + "=" + strconv.Itoa(values[i]) + "}"
	}
	return strings.Join(parts, " | ")
}

// vitalsText 当前血蓝帧的帧文本（HPRatio → HP → MPRatio → MP）。
func vitalsText(hpRatio, hp, mpRatio, mp int) string {
	return "P[1/1]{HPRatio=" + strconv.Itoa(hpRatio) + "} | P[1/1]{HP=" + strconv.Itoa(hp) +
		"} | P[1/1]{MPRatio=" + strconv.Itoa(mpRatio) + "} | P[1/1]{MP=" + strconv.Itoa(mp) + "}"
}

// fixtureDerived 经脉夹具（五维 0、MP 55）体魄加成 staAdd 时的全部推导位：体魄
// 的 ×7 / ×0.5 进 MaxHP / VaDef 的 X 位（四舍五入），不进 Add 位。运行时重推改
// 成只推变化的位之后（paneldelta.go），登录整推的断言仍用它。
func fixtureDerived(staAdd int) string {
	return derivedText(7*staAdd, 55, 0, 0, 0, 0, 0, 0, 0, 0, int(math.Round(0.5*float64(staAdd))), 0)
}

// sitZuoWangGong 1 级坐忘功（官服锚点：五维 2/3/2/2/2，MaxHPAdd 40 / MaxMPAdd 10）。
var sitZuoWangGong = rolestate.NeiGongBook{ConfigID: "ng_jh_001", StaticData: 1, ItemType: 1002,
	Level: 1, MaxLevel: 36, StrAdd: 2, StaAdd: 3, DexAdd: 2, IngAdd: 2, SpiAdd: 2, MaxHPAdd: 40, MaxMPAdd: 10}

// assertContains 串里必须含每个片段。
func assertContains(t *testing.T, what, got string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("%s 缺 %q:\n got: %s", what, want, got)
		}
	}
}

// TestStoreLoadEnterBuildsVitals 进场链把生存态建起来：当前血蓝＝存档持久值（钳
// 进当时上限），与进场帧下发的当前值一致。没建过的话之后经脉 / 换书抬上限时
// 没有「当前值」可保留，首次打坐按新上限的满值建——调息没有东西可回。
func TestStoreLoadEnterBuildsVitals(t *testing.T) {
	s, pl := newCustomTestServer(t)
	frames := captureFrames(t)
	st := &pl.roleState
	st.NeiGong = []rolestate.NeiGongBook{sitZuoWangGong}
	st.CurNeiGong = sitZuoWangGong.ConfigID
	st.CurHP, st.CurMP = 100, 20 // 上限 162 / 75
	if !s.storeLoadEnter(0, storeEnterPayload(pl)) {
		t.Fatal("storeLoadEnter rejected")
	}
	pl.combat.mu.Lock()
	live, mp, mpReady := pl.combat.live, pl.combat.mp, pl.combat.mpReady
	pl.combat.mu.Unlock()
	if !live.ready || !mpReady {
		t.Fatalf("进场后生存态应已建: ready=%v mpReady=%v", live.ready, mpReady)
	}
	if live.hp != 100 || live.maxHP != 162 || mp != 20 {
		t.Fatalf("进场生存态 HP=%d/%d MP=%d，要存档值 100/162、20", live.hp, live.maxHP, mp)
	}
	// 进场帧的当前血蓝与服务端一致：0x0D 与基础属性批都发 100 / 20。
	var saw0D, sawBase bool
	for _, frame := range *frames {
		if frame[0] == 0x0D {
			if p := decodePropertyFrame(frame, 61); p["HP"] == 100 && p["MP"] == 20 {
				saw0D = true
			}
		} else if frame[0] == 0x10 {
			if p := decodePropertyFrame(frame, 10); p["CurLevel"] == 1 && p["HP"] == 100 && p["MP"] == 20 && p["MaxHP"] == 122 {
				sawBase = true
			}
		}
	}
	if !saw0D || !sawBase {
		t.Fatalf("进场帧当前血蓝与服务端不一致（0x0D=%v 基础批=%v）", saw0D, sawBase)
	}
}

// TestSitcrossAfterMeridianRaisesMax 真机场景：运行坐忘功满血 162 的号激活经脉
// 把上限抬到 186——当前血保留 162 并随新上限重推（87%），打坐两跳回满。
func TestSitcrossAfterMeridianRaisesMax(t *testing.T) {
	f := withJingMaiHost(t)
	s, pl := f.s, f.pl
	st := &pl.roleState
	st.Str, st.Sta, st.Dex, st.Ing, st.Spi = 3, 3, 3, 3, 3
	st.HP, st.MP = 70, 40
	st.NeiGong = []rolestate.NeiGongBook{sitZuoWangGong}
	st.CurNeiGong = sitZuoWangGong.ConfigID
	// 进场链同口径建生存态（enter.go storeLoadEnter）：满血 162 / 满蓝 75；客户端
	// 认定的面板＝这一份（登录整推之后）。
	pl.combat.mu.Lock()
	s.ensureVitalsLocked(&pl.combat, pl)
	pl.combat.mu.Unlock()
	s.markPanelSynced(pl)
	jingMaiGM(t, s, pl, "open", "jm_a")
	f.take()

	// 激活 jm_a（1 级：StaAdd 2、MaxHPAdd 10）：MaxHP 122 → 136（体魄 8 的 ×7 推导
	// 在 X 位）、VaDef 3 → 4、StaAdd 3 → 5、MaxHPAdd 40 → 50，总上限 186；当前血
	// 保留 162（87%）。只推这四个变化的位——没变的推导位（MaxMP、威力、命中…）
	// 与加成位不再重推（官服运行内功后只推变化的位，取证文档 §7.2）。
	s.dispatchCustom(pl, activeMessage(1, "jm_a"))
	got := strings.Join(jmText(t, f.take()), " | ")
	assertContains(t, "激活帧序", got,
		"P[1/1]{MaxHP=136} | P[1/1]{VaDef=4} | P[1/1]{StaAdd=5} | P[1/1]{MaxHPAdd=50}",
		vitalsText(87, 162, 100, 75))
	for _, unchanged := range []string{"MaxMP=", "MeleePower=", "MinMagicDef=", "StrAdd=", "MaxMPAdd=", "MaxParryAdd="} {
		if strings.Contains(got, unchanged) {
			t.Errorf("激活帧序不该重推没变的位 %q:\n got: %s", unchanged, got)
		}
	}
	pl.combat.mu.Lock()
	hp, maxHP := pl.combat.live.hp, pl.combat.live.maxHP
	pl.combat.mu.Unlock()
	if hp != 162 || maxHP != 186 {
		t.Fatalf("激活后生存态 HP=%d/%d，要 162/186（当前值保留）", hp, maxHP)
	}

	// 打坐：每跳 +ceil(186/10)=19，两跳回满；蓝已满不出帧。
	s.dispatchCustom(pl, sitcrossMessage(1))
	f.take()
	tick := func() string {
		f.advance(time.Second)
		s.combatTick()
		return strings.Join(sitText(t, f.take()), " | ")
	}
	if got := tick(); !strings.Contains(got, "HPRatio=97") || !strings.Contains(got, "HP=181") {
		t.Fatalf("打坐第 1 跳 = %s，要 HP 162 → 181（97%%）", got)
	}
	if got := tick(); !strings.Contains(got, "HPRatio=100") || !strings.Contains(got, "HP=186") {
		t.Fatalf("打坐第 2 跳 = %s，要 HP 181 → 186（100%%）", got)
	}
	if got := tick(); got != "" {
		t.Fatalf("回满后不应再出帧: %s", got)
	}
}

// TestSitcrossRecoversPlayerWithoutMPUse 没进过战斗、这个会话没用过蓝的号（生存
// 态未建）直接打坐：进场时就地建生存态与蓝，回复照常结算。此前整拍被
// combatTick 的「蓝未就绪」跳过。
func TestSitcrossRecoversPlayerWithoutMPUse(t *testing.T) {
	f := withJingMaiHost(t)
	s, pl := f.s, f.pl
	st := &pl.roleState
	st.Str, st.Sta, st.Dex, st.Ing, st.Spi = 3, 3, 3, 3, 3
	st.HP, st.MP = 70, 40
	st.NeiGong = []rolestate.NeiGongBook{sitZuoWangGong}
	st.CurNeiGong = sitZuoWangGong.ConfigID
	st.CurHP, st.CurMP = 100, 20 // 重登带回来的存档血蓝（上限 162 / 75）
	if pl.combat.live.ready || pl.combat.mpReady {
		t.Fatal("夹具前提：生存态未建")
	}

	s.dispatchCustom(pl, sitcrossMessage(1))
	f.take()
	f.advance(time.Second)
	s.combatTick()
	got := strings.Join(sitText(t, f.take()), " | ")
	// 第 1 跳：HP +ceil(162/10)=17 → 117（72%）；MP +ceil(75/10)=8 → 28（37%）。
	assertContains(t, "打坐第 1 跳", got, "HPRatio=72", "HP=117", "i:16,i:17,i:0", "MPRatio=37", "MP=28", "i:18,i:8,i:0")
}

// TestSceneSwitchReentryCarriesParryResist 切图重入带外功招架 / 内功化解 50%
// （登录物理流随玩家对象重建重推）。此前出场景后两栏归零。
func TestSceneSwitchReentryCarriesParryResist(t *testing.T) {
	s, pl, frames, _ := newGmDebugFixture(t)
	prevGap := sceneSwitchGap
	sceneSwitchGap = time.Millisecond
	t.Cleanup(func() { sceneSwitchGap = prevGap })
	dest, ok := resolveSceneDestination("born01")
	if !ok {
		t.Fatal("目的地 born01 解析失败")
	}
	if err := s.transferPlayer(pl, dest, "test"); err != nil {
		t.Fatalf("transfer: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for s.pendingSceneSwitch(pl) == nil && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if s.pendingSceneSwitch(pl) == nil {
		t.Fatal("awaitReady not armed after gap")
	}
	mark := len(*frames)
	s.clientReady(pl)
	resist := map[string]float64{}
	for _, frame := range (*frames)[mark:] {
		if frame[0] != 0x10 {
			continue
		}
		for name, value := range decodePropertyFrame(frame, 10) {
			if name == "PhyParryDamRes" || name == "MagicParryDamRes" {
				resist[name] = value
			}
		}
	}
	if resist["PhyParryDamRes"] != 50 || resist["MagicParryDamRes"] != 50 {
		t.Fatalf("重入簇的外功招架 / 内功化解 = %v，要各 50", resist)
	}
}

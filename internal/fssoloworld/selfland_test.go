package fssoloworld

// selfland_test.go 以自己为目标的非伤害普技落在自己身上（selfland.go）：三环套月 / 天马行空的
// 帧序按官服 资料\队伍.pcapng A 线 7073 逐帧对照（《太极剑天马行空与三环套月官服抓包定版》），
// 外加周期型 buff 的到期拍、封顶拍与跨登录重挂。

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/script"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

const (
	sanHuan = "CS_wd_tjj03" // 三环套月：挂 buf_CS_wd_tjj03，每秒回内力上限 3%（1 级 4 秒）
	tianMa  = "CS_wd_tjj02" // 天马行空：气血 / 内力比例互换 × 流失系数
)

// castSelf 不带目标出招（m211 没有目标位——官服自身目标技恒如此），返回本人线路上的受理帧。
func (f *pvpFixture) castSelf(pl *Player, skill string) []string {
	pos := pl.roleState.Position
	f.s.handleSkillCast(pl, castMessage(skill, float32(pos[0]), 5, float32(pos[2]), float32(math.Pi/2),
		nil, 0, 0, 0))
	return f.take(pl)
}

// setMP 直接改内力会话态（测试布景；钳在上限内）。
func (f *pvpFixture) setMP(pl *Player, mp int) {
	st := &pl.combat
	st.mu.Lock()
	f.s.ensureLiveLocked(st, pl)
	st.ensureVitals(pl)
	st.mp = clampInt(mp, 0, playerMaxMP(pl))
	st.live.peerSeen = vitalsBaseline(nil, f.s.vitalsProps(pl, st))
	st.mu.Unlock()
}

func (f *pvpFixture) mp(pl *Player) int {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	st.ensureVitals(pl)
	return st.mp
}

// setMPBase 白板内力上限（夹具号的 DerivedMaxMP 只看白板）：331＝官服 A 的 MaxMP。面板重新对基线
// （布景本身不算一次变化）。
func (f *pvpFixture) setMPBase(pl *Player, base int) {
	pl.roleState.MP = base
	f.s.markPanelSynced(pl)
}

// setBruise 直接改淤血线（测试布景）；比值水印与对端基线跟着重记（布景本身不算一次变化）。
func (f *pvpFixture) setBruise(pl *Player, hitHP int) {
	st := &pl.combat
	st.mu.Lock()
	f.s.ensureLiveLocked(st, pl)
	st.live.hitHP = hitHP
	st.live.hitShown = hpRatio(hitHP, st.live.maxHP)
	st.live.peerSeen = vitalsBaseline(nil, f.s.vitalsProps(pl, st))
	st.mu.Unlock()
}

// withoutCooldownRows 去掉冷却表的行帧（清扫 / 写行有多少行取决于冷却表此刻的状态）。
func withoutCooldownRows(parts []string) []string {
	var out []string
	for _, part := range parts {
		if strings.Contains(part, ":rec109") {
			continue
		}
		out = append(out, part)
	}
	return out
}

// mpTick 三环套月一拍的 m24 18（两个名字是宽串；官服 3037.361）。
func mpTick(gain int) string {
	return fmt.Sprintf("m24(b,i:18,i:%d,i:0,i:0,s:buf_CS_wd_tjj03,s:Buffer,w:丁戊己,w:丁戊己)", gain)
}

// ---- 判定 ----

// TestSelfLandKinds 哪些招以自己为目标、落在自己身上之后做什么（都按数据）。
func TestSelfLandKinds(t *testing.T) {
	f := newStanceFixture(t)
	def := func(id string) skilldata.Definition {
		t.Helper()
		d, ok := f.s.skillDefinition(f.b, id)
		if !ok {
			t.Fatalf("%s 应有定义", id)
		}
		return d
	}
	noTarget := skillCast{}
	withTarget := skillCast{hasTarget: true, targetID: pvpIDA.objectID, targetOwner: pvpIDA.ownerID}
	for _, tc := range []struct {
		skill string
		cast  skillCast
		aim   bool
		kind  selfLandKind
		lands bool
		note  string
	}{
		{sanHuan, noTarget, true, selfLandBuff, true, "三环套月：同名 buff 带时限"},
		{tianMa, noTarget, true, selfLandSwap, true, "天马行空：专有效果"},
		{sanHuan, withTarget, false, selfLandBuff, false, "m211 带了目标：不是自身目标出招，照常走索敌"},
		{"CS_wd_tjj06", noTarget, true, selfLandNone, false, "架招：受理簇同形，落点归 stance.go"},
		{"CS_wd_tjj04", noTarget, false, selfLandNone, false, "燕子掠波：TargetType=8（脚底地面）的范围技"},
		{"CS_wd_tjj01", noTarget, false, selfLandNone, false, "锁定技"},
		{"CS_gb_shx04", noTarget, true, selfLandNone, false, "同名 buff 没有时限：不挂、不落"},
	} {
		d := def(tc.skill)
		if got := selfAimCast(d, tc.cast); got != tc.aim {
			t.Errorf("%s（%s）：selfAimCast = %t, want %t", tc.skill, tc.note, got, tc.aim)
		}
		if got := f.s.selfLandKindOf(d); got != tc.kind {
			t.Errorf("%s（%s）：落点类别 = %d, want %d", tc.skill, tc.note, got, tc.kind)
		}
		if got := f.s.landsOnSelf(d, tc.cast); got != tc.lands {
			t.Errorf("%s（%s）：landsOnSelf = %t, want %t", tc.skill, tc.note, got, tc.lands)
		}
	}
	// 点了地面点的也不算（面积点地的自身技另有一路）。
	if selfAimCast(def(tianMa), skillCast{hasGround: true}) {
		t.Error("带地面点的出招不是自身目标出招")
	}
	// 落点的四道门逐项改坏天马行空的定义：范围形状的照常索敌、伤害技 / 架招 / 不以自己为目标的不落。
	base := def(tianMa)
	for _, tc := range []struct {
		name   string
		break_ func(*skilldata.Definition)
	}{
		{"范围形状", func(d *skilldata.Definition) { d.HitShape.Kind = 1 }},
		{"伤害技", func(d *skilldata.Definition) { d.IsDamage = 1 }},
		{"架招", func(d *skilldata.Definition) { d.EffectType = skilldata.SkillEffectTypeStance }},
		{"不以自己为目标", func(d *skilldata.Definition) { d.TargetType = 8 }},
		{"锁定技", func(d *skilldata.Definition) { d.Script = skilldata.ScriptLock }},
	} {
		broken := base
		tc.break_(&broken)
		if f.s.selfLandKindOf(broken) != selfLandNone {
			t.Errorf("把天马行空改成「%s」之后不该再落在自己身上", tc.name)
		}
	}
}

// TestSwapValues 天马行空的数值：官服两条样本四个数全中（向上取整——向下取整四个全差 1）；
// 流失系数每层 +5%。
func TestSwapValues(t *testing.T) {
	for level, want := range map[int]float64{1: 0.75, 2: 0.80, 3: 0.85, 4: 0.90, 5: 0.95} {
		if got := swapLossFactor(level); math.Abs(got-want) > 1e-9 {
			t.Errorf("%d 级流失系数 = %v, want %v", level, got, want)
		}
	}
	for _, tc := range []struct{ hp, mp, maxHP, maxMP, wantHP, wantMP int }{
		{861, 331, 898, 331, 674, 239}, // 官服 3044.395
		{699, 295, 898, 331, 601, 194}, // 官服 3070.267
		{0, 331, 898, 331, 674, 1},     // 内力见底：换出来的内力不出 0
	} {
		if hp, mp := swapValue(tc.maxHP, tc.mp, tc.maxMP, 0.75), swapValue(tc.maxMP, tc.hp, tc.maxHP, 0.75); hp != tc.wantHP || mp != tc.wantMP {
			t.Errorf("%d/%d → %d/%d, want %d/%d", tc.hp, tc.mp, hp, mp, tc.wantHP, tc.wantMP)
		}
	}
	if swapValue(0, 10, 10, 0.75) != 0 {
		t.Error("上限 0 不凭空造出血")
	}
}

func TestCCMPDelta(t *testing.T) {
	for _, tc := range []struct {
		ccmp     float64
		ccmpType int
		mp, max  int
		want     int
	}{
		{3, 2, 298, 331, 9},      // 三环套月：⌊331×3%⌋
		{3, 0, 298, 331, 3},      // 定点（buff_yaopinmp0001）
		{-90, 1, 331, 331, -297}, // 当前内力的 90%（buff_tg05_085）
		{-30, 0, 20, 331, -30},   // 每拍扣 30（buff_du_0002）
		{-3, 2, 291, 331, -9},    // 损失上限的 3%（buf_qings_0058）
		{3, 2, 0, 0, 0},
	} {
		if got := ccmpDelta(tc.ccmp, tc.ccmpType, tc.mp, tc.max); got != tc.want {
			t.Errorf("ccmpDelta(%v,%d,%d,%d) = %d, want %d", tc.ccmp, tc.ccmpType, tc.mp, tc.max, got, tc.want)
		}
	}
}

// ---- 三环套月 ----

// TestSelfLandSanHuanTaoYue 官服 3035.447 / 3060.865 两次出招：受理簇 CurSkillID → CurSkillTarget=自己 →
// 冷却行 → m20[自己,招式,自己]，没有 0x1F / m337；判定帧（招式表 833ms）CurTargetCount=1 → 槽串 →
// m169 挂 → m205[自己,招式,自己] → CurSkillID="" → CurSkillTarget=None；此后每秒 MPRatio → MP → m24 18
// 回 ⌊上限×3%⌋＝9，1 级 4 秒共 4 拍——第 4 拍与到期同刻，先发拍再 m169 摘 → 槽串清空（3040.416）；
// 撞上限的那一拍 m24 是 [18,实际回复,名义值,0]。第二次出招（同一招再出）受理簇照发 CurSkillTarget、
// 判定帧不再带 CurTargetCount（按招记值、值变才发）。
func TestSelfLandSanHuanTaoYue(t *testing.T) {
	f := newStanceFixture(t)
	f.setMPBase(f.b, 331)
	f.learn(f.b, tianMa, sanHuan) // View40 行 1 / 2（官服 29 / 30）
	f.drain()
	maxMP := playerMaxMP(f.b)
	if maxMP != 331 {
		t.Fatalf("布景：白板 331 的内力上限应为 331，实得 %d", maxMP)
	}
	const gain = 9
	personal, _ := f.coolDowns(t, sanHuan)
	for n, start := range []int{298, 251} { // 官服两次出招时的内力
		f.setMP(f.b, start)
		got := f.castSelf(f.b, sanHuan)
		// 受理帧＝CurSkillID → CurSkillTarget=自己 → 冷却行 → m20[自己,招式,自己]；常态下簇尾补一帧拔刀
		// （LogicState=2，warning.go），第一次之后人已在拔刀态、不再补。
		accept := []string{"b:CurSkillID=" + sanHuan, "b:CurSkillTarget=b", "m20(b,s:" + sanHuan + ",b,i:0,f:0.000)"}
		if n == 0 {
			accept = append(accept, "b:LogicState=2")
		}
		pvpCheck(t, fmt.Sprintf("第 %d 次受理 b（去掉冷却行）", n+1), withoutCooldownRows(got), accept...)
		for _, frame := range got {
			if strings.HasPrefix(frame, "loc(") || strings.HasPrefix(frame, "m337(") {
				t.Fatalf("自身目标技官服不回显位置（3035.482）: %s", strings.Join(got, " | "))
			}
		}
		for _, who := range []*Player{f.a, f.c} {
			pvpCheck(t, "受理 旁人", f.take(who), accept[1:]...)
		}

		f.pump(832 * time.Millisecond)
		if landed := f.take(f.b); len(landed) > 0 {
			t.Fatalf("判定帧（833ms）之前不该落地: %s", strings.Join(landed, " | "))
		}
		f.pump(time.Millisecond)
		landing := []string{"view40.2:CurTargetCount=1",
			"b:BufferInfo3=11EE,E000202,2002,1,<exp>,0",
			"m169(i:0,s:buf_CS_wd_tjj03,b,b,s:丁戊己,s:丁戊己,i:T64,i:513)",
			"m205(b,s:" + sanHuan + ",b)", "b:CurSkillID=", "b:CurSkillTarget=o:0/0"}
		if n > 0 {
			landing = landing[1:] // 同一招再出：CurTargetCount 没变，不发（官服 3061.761）
		}
		pvpCheck(t, fmt.Sprintf("第 %d 次判定 b", n+1), stanceLine(f.take(f.b)), landing...)
		for _, who := range []*Player{f.a, f.c} {
			pvpCheck(t, "判定 旁人", f.take(who), "m205(b,s:"+sanHuan+",b)", "b:CurSkillTarget=o:0/0")
		}
		if got := f.buffsTextOf(f.b); got != "buf_CS_wd_tjj03,4s" {
			t.Fatalf("身上应是 4 秒的三环套月: %s", got)
		}

		mp := start
		for i := 1; i <= 4; i++ {
			f.pump(time.Second)
			actual := min(gain, maxMP-mp)
			mp += actual
			tick := mpTick(actual)
			if actual != gain {
				tick = fmt.Sprintf("m24(b,i:18,i:%d,i:%d,i:0,s:buf_CS_wd_tjj03,s:Buffer,w:丁戊己,w:丁戊己)", actual, gain)
			}
			last := []string{tick}
			if i == 4 {
				// 末拍与到期同刻：拍在前、摘在后。
				last = append(last, "m169(i:1,s:buf_CS_wd_tjj03,b,b,s:丁戊己,s:丁戊己,i:T64,i:513)", "b:BufferInfo3=")
			}
			pvpCheck(t, fmt.Sprintf("第 %d 次 拍 %d b", n+1, i), f.take(f.b), append([]string{
				fmt.Sprintf("b:MPRatio=%d", mpRatio(mp, maxMP)), fmt.Sprintf("b:MP=%d", mp)}, last...)...)
			for _, who := range []*Player{f.a, f.c} {
				pvpCheck(t, fmt.Sprintf("第 %d 次 拍 %d 旁人", n+1, i), f.take(who), fmt.Sprintf("allprop(b:MPRatio=%d)", mpRatio(mp, maxMP)))
			}
		}
		if got := f.mp(f.b); got != mp {
			t.Fatalf("4 拍后内力 = %d, want %d", got, mp)
		}
		if got := f.buffsTextOf(f.b); got != "" {
			t.Fatalf("到期后不该再有 buff: %q", got)
		}
		if n == 0 {
			if mp != 331 { // 官服第一次：298 → 307 → 316 → 325 → 撞上限 331
				t.Fatalf("第一次 4 拍后应撞上限 331，实得 %d", mp)
			}
			f.pump(personal) // 冷却 15 秒（已过 4 秒）
		}
	}
	// 到期之后不再有拍。
	f.pump(3 * time.Second)
	pvpCheck(t, "到期之后 b", f.take(f.b))
}

// TestSelfLandRecast 同一招再出（官服 3060.865）：受理簇照发 CurSkillTarget=自己（上一招收招清过）；
// 判定帧不再带 CurTargetCount——按招记值、值变才发，中间出过别的招也一样。
func TestSelfLandRecast(t *testing.T) {
	f := newStanceFixture(t)
	f.learn(f.b, tianMa, sanHuan)
	f.drain()
	personal, public := f.coolDowns(t, sanHuan)
	f.setMP(f.b, 5)
	f.castSelf(f.b, sanHuan)
	f.drain()
	f.pump(4 * time.Second) // 落地 + 4 拍到期
	f.drain()
	// 中间出一次天马行空（另一行，带自己的 CurTargetCount=1）。
	f.setHP(f.b, 800, 1000)
	got := f.castSelf(f.b, tianMa)
	pvpBefore(t, "天马行空受理", got, "b:CurSkillID="+tianMa, "b:CurSkillTarget=b")
	f.drain()
	f.pump(time.Second)
	pvpHas(t, "天马行空判定", f.take(f.b), "view40.1:CurTargetCount=1")
	f.drain()

	f.pump(max(personal, 24*time.Second-public) + time.Second)
	got = f.castSelf(f.b, sanHuan)
	pvpBefore(t, "再出受理", got, "b:CurSkillID="+sanHuan, "b:CurSkillTarget=b")
	f.drain()
	f.pump(time.Second)
	pvpCheck(t, "再出判定 b", stanceLine(f.take(f.b)),
		"b:BufferInfo3=11EE,E000202,2002,1,<exp>,0",
		"m169(i:0,s:buf_CS_wd_tjj03,b,b,s:丁戊己,s:丁戊己,i:T64,i:513)",
		"m205(b,s:"+sanHuan+",b)", "b:CurSkillID=", "b:CurSkillTarget=o:0/0")
}

// ---- 天马行空 ----

// TestSelfLandTianMaXingKong 官服 3044.163 出招：判定帧（招式表 67ms）CurTargetCount=1 → HitHP（交换前的
// 淤血线）→ HitHPRatio（交换后 HP 的比值）→ HitHP（交换前的 HP）→ HPRatio → HP → MPRatio → MP →
// m205 → 收招清目标；数值＝比例互换 × 0.75 向上取整（861/331 → 674/239）。旁人收 m205 与生存值的 0x2D。
func TestSelfLandTianMaXingKong(t *testing.T) {
	f := newStanceFixture(t)
	f.setMPBase(f.b, 331)
	f.learn(f.b, tianMa, sanHuan)
	f.drain()
	maxMP := playerMaxMP(f.b)
	f.setHP(f.b, 861, 898) // 官服第一次：交换前 861 / 满内力，淤血线同是 861
	f.setBruise(f.b, 861)
	f.setMP(f.b, maxMP)
	got := f.castSelf(f.b, tianMa)
	pvpBefore(t, "受理 b", got, "b:CurSkillID="+tianMa, "b:CurSkillTarget=b")
	f.drain()

	f.pump(66 * time.Millisecond)
	pvpCheck(t, "判定前 b", f.take(f.b))
	f.pump(time.Millisecond)
	// 独立按官服公式算期望（不用 swapValue）：四个数与官服 3044.395 相同。
	newHP := int(math.Ceil(898 * 331.0 / 331 * 0.75))
	newMP := int(math.Ceil(331 * 861.0 / 898 * 0.75))
	if newHP != 674 || newMP != 239 {
		t.Fatalf("公式变了？官服是 674 / 239，实得 %d / %d", newHP, newMP)
	}
	pvpCheck(t, "判定 b", f.take(f.b),
		"view40.1:CurTargetCount=1",
		"b:HitHP=861", fmt.Sprintf("b:HitHPRatio=%d", hpRatio(newHP, 898)), "b:HitHP=861",
		fmt.Sprintf("b:HPRatio=%d", hpRatio(newHP, 898)), fmt.Sprintf("b:HP=%d", newHP),
		"b:MPRatio=72", fmt.Sprintf("b:MP=%d", newMP),
		"m205(b,s:"+tianMa+",b)", "b:CurSkillID=", "b:CurSkillTarget=o:0/0")
	// 官服 B 线这一帧是 HitHPRatio=75 HPRatio=75 MPRatio=72：HitHPRatio 发的是 HP 的比值（官服的
	// 怪癖）。本服对端的 0x2D 按淤血线算（861/898 没变，布景已对基线），只有血与内力的比值——已知差异。
	for _, who := range []*Player{f.a, f.c} {
		pvpCheck(t, "判定 旁人", f.take(who), "m205(b,s:"+tianMa+",b)", "b:CurSkillTarget=o:0/0",
			fmt.Sprintf("allprop(b:HPRatio=%d,MPRatio=72)", hpRatio(newHP, 898)))
	}
	if hp, hit, _ := f.hp(f.b); hp != newHP || hit != 861 {
		t.Fatalf("交换后 hp=%d hit=%d, want %d/861", hp, hit, newHP)
	}
	if got := f.mp(f.b); got != newMP {
		t.Fatalf("交换后 mp=%d, want %d", got, newMP)
	}
}

// TestSelfLandTianMaBruiseFollowsOldHP 官服第二次（3070.267）：淤血线取交换前的 HP——交换前 699 / 淤血线
// 861，换出来淤血线落到 699。
func TestSelfLandTianMaBruiseFollowsOldHP(t *testing.T) {
	f := newStanceFixture(t)
	f.learn(f.b, tianMa)
	f.drain()
	maxMP := playerMaxMP(f.b)
	f.setHP(f.b, 699, 898)
	f.setBruise(f.b, 861)
	f.setMP(f.b, maxMP*295/331)
	f.castSelf(f.b, tianMa)
	f.drain()
	f.pump(time.Second)
	pvpHas(t, "判定 b", stanceLine(f.take(f.b)), "b:HitHP=861", "b:HitHP=699")
	hp, hit, _ := f.hp(f.b)
	if hit != 699 || hp > hit {
		t.Fatalf("淤血线应取交换前的血 699、血不越过它: hp=%d hit=%d", hp, hit)
	}
	// 换出来的血比交换前高时淤血线跟着抬（血不越过淤血线）。
	f.pump(24 * time.Second)
	f.drain()
	f.setHP(f.b, 100, 898)
	f.setBruise(f.b, 100)
	f.setMP(f.b, maxMP)
	f.castSelf(f.b, tianMa)
	f.drain()
	f.pump(time.Second)
	f.take(f.b)
	if hp, hit, _ := f.hp(f.b); hit != hp || hp <= 100 {
		t.Fatalf("换出来的血更高时淤血线应等于血: hp=%d hit=%d", hp, hit)
	}
}

// ---- 没有判定节拍的兜底 ----

// TestSelfLandFallbackWithoutJudgementRows 招式表没有判定节拍、流程包也没写命中时间的：按 500ms 兜底
// 排一拍（同架招），不排的话 buff 永远挂不上。
func TestSelfLandFallbackWithoutJudgementRows(t *testing.T) {
	f := newStanceFixture(t)
	catalog := f.s.skillCatalog()
	pick := ""
	for _, buff := range catalog.BuffIDsWithPrefix("buf_") {
		id := strings.TrimPrefix(buff, "buf_")
		def, err := catalog.RowDefinition(id, 1)
		if err != nil || f.s.selfLandKindOf(def) != selfLandBuff {
			continue
		}
		if !f.s.skillHitPlan(skillAction(&f.b.combat, def), def).valid() {
			pick = id
			break
		}
	}
	if pick == "" {
		t.Skip("数据里没有「落自己、招式表又没有判定节拍」的招")
	}
	f.learn(f.b, pick)
	f.drain()
	f.castSelf(f.b, pick)
	f.drain()
	f.pump(stanceFallbackHit - time.Millisecond)
	if got := f.take(f.b); len(got) > 0 {
		t.Fatalf("兜底拍（500ms）之前不该落地: %s", strings.Join(got, " | "))
	}
	f.pump(time.Millisecond)
	pvpHas(t, "兜底拍 b", f.take(f.b), "view40.1:CurTargetCount=1", "m205(b,s:"+pick+",b)", "b:CurSkillTarget=o:0/0")
	for _, buff := range f.s.buffsOf(playerHandle(f.b)) {
		if buff.id == "buf_"+pick {
			return
		}
	}
	t.Fatalf("兜底拍之后身上应有 buf_%s: %+v", pick, f.s.buffsOf(playerHandle(f.b)))
}

// ---- 周期型 buff 的拍 ----

// TestBuffTickAtExpiry 到期那一拍照发：LifeTime 是 EffectTimer 的整倍数时（4000 / 1000）4 拍、整拍先于
// 摘除；不是整倍数时（2500 / 1000）只发得到期的 2 拍，不多发。
func TestBuffTickAtExpiry(t *testing.T) {
	f := newStanceFixture(t)
	target := playerHandle(f.b)
	for _, tc := range []struct {
		life      time.Duration
		wantTicks int
	}{
		{4000 * time.Millisecond, 4},
		{2500 * time.Millisecond, 2},
		{1000 * time.Millisecond, 1},
	} {
		f.setMP(f.b, 5)
		buff := combatBuff{id: "buf_CS_wd_tjj03", level: 1, category: 513, caster: target, casterName: f.b.Name,
			ccmp: 3, ccmpType: 2, staticData: 4590}
		f.s.addBuff(target, buff, tc.life, 3, 1000, nil, f.s.combatLua().vm)
		f.drain()
		// 一拍一拍地泵：夹具的时钟是先跳再放行到期事件，链式排进去的下一拍按跳完的时钟排——
		// 一口气泵 4 秒的话后面几拍都排到 4 秒之后去了（线上是真实时钟，没有这个现象）。
		for left := tc.life; left > 0; left -= time.Second {
			f.pump(min(left, time.Second))
		}
		got := strings.Join(f.take(f.b), " | ")
		if n := strings.Count(got, "m24(b,i:18,"); n != tc.wantTicks {
			t.Errorf("时限 %v：拍了 %d 次, want %d\n got: %s", tc.life, n, tc.wantTicks, got)
		}
		if at, rm := strings.Index(got, "m24(b,i:18,"), strings.LastIndex(got, "m169(i:1,"); at < 0 || rm < at {
			t.Errorf("时限 %v：末拍应在摘除之前\n got: %s", tc.life, got)
		}
		f.pump(2 * time.Second) // 到期后不再有拍
		if extra := f.take(f.b); len(extra) > 0 {
			t.Errorf("时限 %v：到期后不该再有帧: %s", tc.life, strings.Join(extra, " | "))
		}
	}
}

// TestBuffTickCappedAndDrain 撞上限的那一拍 m24 是 [18,实际回复,名义值,0]（官服 3040.416）；满内力不发；
// 扣内力（CCMP 为负）只同步数值、不发飘字；NPC 没有内力会话态，不动。
func TestBuffTickCappedAndDrain(t *testing.T) {
	f := newStanceFixture(t)
	f.setMPBase(f.b, 331)
	target := playerHandle(f.b)
	maxMP := playerMaxMP(f.b)
	const gain = 9
	f.setMP(f.b, maxMP-2) // 官服 3040.416：329 → 331，名义 9 实得 2
	buff := combatBuff{id: "buf_CS_wd_tjj03", level: 1, category: 513, caster: target, casterName: f.b.Name,
		ccmp: 3, ccmpType: 2, staticData: 4590}
	f.s.addBuff(target, buff, time.Second, 3, 1000, nil, f.s.combatLua().vm)
	f.drain()
	f.pump(time.Second)
	pvpCheck(t, "封顶拍 b", f.take(f.b), "b:MPRatio=100", fmt.Sprintf("b:MP=%d", maxMP),
		"m24(b,i:18,i:2,i:9,i:0,s:buf_CS_wd_tjj03,s:Buffer,w:丁戊己,w:丁戊己)",
		"m169(i:1,s:buf_CS_wd_tjj03,b,b,s:丁戊己,s:丁戊己,i:T64,i:513)", "b:BufferInfo3=")

	// 扣内力：每拍 −30%，只同步数值。
	f.setMP(f.b, maxMP)
	drain := combatBuff{id: "buf_test_drain", level: 1, caster: target, casterName: f.b.Name, ccmp: -30, ccmpType: 2}
	f.s.addBuff(target, drain, time.Second, 3, 500, nil, f.s.combatLua().vm)
	f.drain()
	f.pump(500 * time.Millisecond)
	mp := maxMP - maxMP*30/100
	pvpCheck(t, "扣内力 b", f.take(f.b), fmt.Sprintf("b:MPRatio=%d", mpRatio(mp, maxMP)), fmt.Sprintf("b:MP=%d", mp))

	// NPC：不动（没有会话态可改）。
	f.s.buffTickMP(script.Handle{Kind: script.KindNPC, ID: 1 << 40}, combatBuff{ccmp: 3, ccmpType: 2})
}

// TestPersistedPeriodicBuffTicksAfterReattach 跨登录保留的周期 buff：登录重挂后排回周期拍（只排到期的
// 话，重登后图标在、回内力停了），到期那一拍照发再摘。
func TestPersistedPeriodicBuffTicksAfterReattach(t *testing.T) {
	f := newStanceFixture(t)
	pl := f.b
	pl.roleState.Buffs = []rolestate.ActiveBuff{{ConfigID: "buf_CS_wd_tjj03", Level: 1, StaticData: 4590, Category: 513,
		Persistent: true, RemainMS: 2000}}
	f.setMP(pl, 10)
	f.s.reattachBuffs(pl)
	f.drain()
	f.pump(time.Second)
	pvpCheck(t, "重挂后第 1 拍 b", f.take(pl), "b:MPRatio=20", "b:MP=11",
		"m24(b,i:18,i:1,i:0,i:0,s:buf_CS_wd_tjj03,s:Buffer,w:丁戊己,w:丁戊己)")
	f.pump(time.Second)
	pvpCheck(t, "末拍与摘除 b", f.take(pl), "b:MPRatio=21", "b:MP=12",
		"m24(b,i:18,i:1,i:0,i:0,s:buf_CS_wd_tjj03,s:Buffer,w:丁戊己,w:丁戊己)",
		"m169(i:1,s:buf_CS_wd_tjj03,b,b,s:丁戊己,s:丁戊己,i:T64,i:513)", "b:BufferInfo3=")
	if got := f.mp(pl); got != 12 {
		t.Fatalf("两拍后内力 = %d, want 12", got)
	}
}

// ---- CurSkillTarget 的「值变才发」 ----

// TestLockRecastResendsCurSkillTarget 锁定技对同一目标连出两次：第一次末击清过 CurSkillTarget（官服
// 队伍 2910.564 → 2911.494 清 → 2918.417 再出又发），第二次受理簇要照发 CurSkillTarget——水印不随
// 清除帧归零的话这一帧会漏。
func TestLockRecastResendsCurSkillTarget(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "900000"})
	accept := func() string {
		f.s.handleItemSkillCast(f.pl, itemCastMessage("skill_musejuben_8"))
		return stripRows(wantText(combatText(f.s, f.pl, f.monster, f.take())))
	}
	f.giveSP(590)
	f.engaged()
	f.pl.combat.mu.Lock()
	f.pl.combat.selected = *f.target()
	f.pl.combat.mu.Unlock()
	first := accept()
	if !strings.Contains(first, "CurSkillTarget=") {
		t.Fatalf("第一次受理簇应带 CurSkillTarget: %s", first)
	}
	f.pump(12 * time.Second) // 冷却 10 秒；末击 CurSkillTarget=None
	f.take()
	f.giveSP(590)
	if second := accept(); !strings.Contains(second, "CurSkillTarget=") {
		t.Fatalf("清过 CurSkillTarget 之后再出，受理簇应重发: %s", second)
	}

	// 另一条清除路径：施放途中被打断（倒地 / 受控，pvp.go cancelCastLocked）同样清了 CurSkillTarget。
	f.pump(12 * time.Second)
	f.take()
	f.giveSP(590)
	f.engaged()
	f.pl.combat.mu.Lock()
	f.pl.combat.selected = *f.target()
	f.pl.combat.mu.Unlock()
	accept()
	f.pl.combat.mu.Lock()
	f.s.cancelCastLocked(f.pl, &f.pl.combat, true)
	f.pl.combat.mu.Unlock()
	f.take()
	f.pump(12 * time.Second)
	f.take()
	f.giveSP(590)
	f.engaged()
	if third := accept(); !strings.Contains(third, "CurSkillTarget=") {
		t.Fatalf("被打断清过 CurSkillTarget 之后再出，受理簇应重发: %s", third)
	}
}

package fssoloworld

// buffpanel_test.go 身上 buff 的挂 / 摘簇、槽位、清除标志与跨登录保留（设计书
// §4.3）。buff 与包都是真实数据（buf_weak 6 级＝等级层包 6425「移动速度 -60%」、
// buf_lock1＝定义层包 6301 不能移动 / 8584 无法格档；tmp/attraudit/m3_dump.py）。

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/script"
)

// buffAux 脚本建的 buff 对象（nx_add_buffer 的入参）。
func buffAux(f *combatFixture, config string, level, lifeMS int) uint64 {
	return f.s.registerAux(&auxObject{kind: script.HelperBuffer, config: config, script: `buf\plain.lua`,
		owner: playerHandle(f.pl), records: map[string][][]script.Value{},
		props: map[string]script.Value{"Level": script.Int(int64(level)), "LifeTime": script.Int(int64(lifeMS)), "EffectType": script.Int(1)}}).ID
}

var buffSlotRe = regexp.MustCompile(`^(me:BufferInfo\d+=)([0-9A-F]+,[0-9A-F]+,[0-9A-F]+,\d+,)[0-9A-F]+,0$`)

// buffText 下行帧 → 可读串（槽串里的时间值随发帧时刻变，抹成 T）。
func buffText(f *combatFixture) []string {
	out := combatText(f.s, f.pl, f.monster, f.take())
	for i, item := range out {
		if m := buffSlotRe.FindStringSubmatch(item); m != nil {
			out[i] = m[1] + m[2] + "T,0"
		}
	}
	return out
}

// nearF f32 槽的读数比较（NumericPanel 给的是 f32 精度）。
func nearF(a, b float64) bool { return math.Abs(a-b) < 1e-4 }

// pumpBuff 推进战斗时钟 d 后取下行帧（buffText 口径）。
func pumpBuff(f *combatFixture, d time.Duration) []string {
	f.advance(d)
	f.s.CombatPump()
	return buffText(f)
}

// TestBuffAttachDetachClusterOnPlayer 挂到玩家身上：属性位变化 → BufferInfoN 槽串 →
// m169 挂；到期：m169 摘 → 槽串清空 → 属性位重推（官服 731.152 / 738.115 的次序）。
func TestBuffAttachDetachClusterOnPlayer(t *testing.T) {
	luaFixture(t, map[string]string{"define.lua": "", "buf/plain.lua": `require("define")`})
	f := newCombatFixture(t, 1, nil)
	s := f.s
	s.markPanelSynced(f.pl) // 客户端认定的面板＝当前快照：此后只推变化的位
	if !s.attachBuffAux(playerHandle(f.pl), playerHandle(f.pl), buffAux(f, "buf_weak", 6, 3500)) {
		t.Fatal("挂 buf_weak 失败")
	}
	if got := strings.Join(buffText(f), " | "); got != "me:MoveSpeed=1.560 | me:RunSpeedAdd=-2.340 | me:BufferInfo3=512,1,1,6,T,0 | "+
		"m169(i:0,s:buf_weak,me,me,s:,s:,i:T64,i:0)" {
		t.Fatalf("挂载簇 = %v", got)
	}
	// 面板镜像：roleState.Buffs（buf_weak 的 OffLineClear=0 → 跨登录保留）、槽 3。
	if len(f.pl.roleState.Buffs) != 1 || f.pl.roleState.Buffs[0].ConfigID != "buf_weak" || f.pl.roleState.Buffs[0].Slot != 3 ||
		!f.pl.roleState.Buffs[0].Persistent || f.pl.roleState.Buffs[0].Level != 6 {
		t.Fatalf("roleState.Buffs = %+v", f.pl.roleState.Buffs)
	}
	if got := entergen.NumericPanel(s.roleContext(f.pl))["RunSpeedAdd"]; !nearF(got, -2.34) {
		t.Errorf("战斗侧面板 RunSpeedAdd = %g, want -2.34", got)
	}
	if ctx := s.roleContext(f.pl); ctx.BuffSlots[3] != "512,1,1,6,0,0" {
		t.Errorf("登录整推的槽串 = %v", ctx.BuffSlots)
	}
	// 到期：m169 摘 → 槽串清空 → 属性位重推。
	if got := strings.Join(pumpBuff(f, 3500*time.Millisecond), " | "); got !=
		"m169(i:1,s:buf_weak,me,me,s:,s:,i:T64,i:0) | me:BufferInfo3= | me:MoveSpeed=3.900 | me:RunSpeedAdd=0.000" {
		t.Fatalf("摘除簇 = %v", got)
	}
	if len(f.pl.roleState.Buffs) != 0 {
		t.Errorf("摘除后 roleState.Buffs = %+v", f.pl.roleState.Buffs)
	}
	if f.pl.combat.buffSlots[3] != "" {
		t.Errorf("槽 3 没释放: %v", f.pl.combat.buffSlots)
	}
}

// TestBuffSlotsFirstFree 槽取当时的第一个空槽：运行内功有 buff 时 4 留给它；摘掉
// 前面的 buff 后，新 buff 落回最小的空槽（挑战包「同一次施放内从 6 换到 4」）。
func TestBuffSlotsFirstFree(t *testing.T) {
	luaFixture(t, map[string]string{"define.lua": "", "buf/plain.lua": `require("define")`})
	f := newCombatFixture(t, 1, nil)
	s := f.s
	s.markPanelSynced(f.pl)
	slotOf := func() string {
		for _, item := range buffText(f) {
			if strings.HasPrefix(item, "me:BufferInfo") && !strings.HasSuffix(item, "=") {
				return strings.TrimPrefix(item, "me:BufferInfo")
			}
		}
		return ""
	}
	if !s.attachBuffAux(playerHandle(f.pl), playerHandle(f.pl), buffAux(f, "buf_weak", 6, 60000)) || slotOf() != "3=512,1,1,6,T,0" {
		t.Fatalf("第一个 buff 应落槽 3: %v", f.take())
	}
	// 运行内功 5 级起带常驻 buff：槽 4 留给 0x0D 的 BufferInfo4。
	f.pl.roleState.NeiGong = append(f.pl.roleState.NeiGong,
		rolestate.NeiGongBook{ConfigID: "ng_jh_001", BuffID: "mind_buf_ng_jh_001"})
	f.pl.roleState.CurNeiGong = "ng_jh_001"
	s.markPanelSynced(f.pl) // 换书后的面板成为新基线
	if !s.attachBuffAux(playerHandle(f.pl), playerHandle(f.pl), buffAux(f, "buf_qg_fast", 1, 60000)) {
		t.Fatal("挂 buf_qg_fast 失败")
	}
	// RunSpeedAdd＝直加 3 ＋（RunSpeed 3.9 ＋ 3）× −60%＝−1.14（百分比的基数是 X＋XAdd 的和，
	// 用户 2026-12-02 裁决）；合速度 MoveSpeed＝3.9 ＋ RunSpeedAdd。
	wantAdd := 3 + (3.9+3)*-0.6
	if got := strings.Join(buffText(f), " | "); got != fmt.Sprintf("me:MoveSpeed=%.3f | me:RunSpeedAdd=%.3f | me:BufferInfo5=D9,1,1,1,T,0 | ",
		3.9+wantAdd, wantAdd)+"m169(i:0,s:buf_qg_fast,me,me,s:,s:,i:T64,i:2048)" {
		t.Fatalf("运行内功占 4 时第二个 buff 应落槽 5: %v", got)
	}
	if got := entergen.NumericPanel(s.roleContext(f.pl))["RunSpeedAdd"]; !nearF(got, wantAdd) {
		t.Errorf("RunSpeedAdd = %g, want %g（+3 直加 ＋ (3.9 ＋ 3) × −60%%）", got, wantAdd)
	}
	// 摘掉槽 3 的：新 buff 落回 3。
	s.detachBuffWhere(playerHandle(f.pl), func(buff combatBuff) bool { return buff.id == "buf_weak" })
	if got := strings.Join(buffText(f), " | "); got != "m169(i:1,s:buf_weak,me,me,s:,s:,i:T64,i:0) | me:BufferInfo3= | me:MoveSpeed=6.900 | me:RunSpeedAdd=3.000" {
		t.Fatalf("摘除簇 = %v", got)
	}
	if !s.attachBuffAux(playerHandle(f.pl), playerHandle(f.pl), buffAux(f, "buf_test_01", 1, 60000)) {
		t.Fatal("挂 buf_test_01 失败")
	}
	if got := strings.Join(buffText(f), " | "); !strings.Contains(got, "me:BufferInfo3=112C,1,1,1,T,0") {
		t.Fatalf("摘掉槽 3 的之后新 buff 应落回 3（StaticData 4396=0x112C）: %v", got)
	}
}

// TestBuffBooleanSlotsOnPlayer 布尔槽：buf_lock1 的定义层包 6301（CantMove）/ 8584
// （CantParry）进面板，挂载时按 diff 推给本人；字节位 0 / 1、整数计数位照发。
func TestBuffBooleanSlotsOnPlayer(t *testing.T) {
	luaFixture(t, map[string]string{"define.lua": "", "buf/plain.lua": `require("define")`})
	f := newCombatFixture(t, 1, nil)
	s := f.s
	s.markPanelSynced(f.pl)
	if !s.attachBuffAux(playerHandle(f.pl), playerHandle(f.pl), buffAux(f, "buf_lock1", 1, 60000)) {
		t.Fatal("挂 buf_lock1 失败")
	}
	got := strings.Join(buffText(f), " | ")
	for _, want := range []string{"me:CantMove=1", "me:CantParry=1", "me:BufferInfo3=1,1,1,1,T,0",
		"m169(i:0,s:buf_lock1,me,me,s:,s:,i:T64,i:134217729)"} {
		if !strings.Contains(got, want) {
			t.Errorf("挂载簇缺 %q: %v", want, got)
		}
	}
	// 属性位在槽串前、槽串在 m169 前。
	props, slot, m169 := strings.Index(got, "me:CantMove=1"), strings.Index(got, "me:BufferInfo3="), strings.Index(got, "m169(")
	if !(props < slot && slot < m169) {
		t.Errorf("次序应是属性位 → 槽串 → m169: %v", got)
	}
	// 两个来源的 CantParry：整数计数位发 2，字节位仍发 1。
	if !s.attachBuffAux(playerHandle(f.pl), playerHandle(f.pl), buffAux(f, "buf_CantParry", 20, 60000)) {
		t.Fatal("挂 buf_CantParry 失败")
	}
	if got := strings.Join(buffText(f), " | "); !strings.Contains(got, "me:CantParry=2") || strings.Contains(got, "me:CantMove=") {
		t.Errorf("第二个来源：CantParry 应重推 2、CantMove 没变不推: %v", got)
	}
}

// TestBuffClearFlagsAndDetach 清除标志驱动的摘除：按条件摘（脱战清 EndFightClear、
// 离场清 LeaveSceneClear 各走同一个函数），状态机自管的 buff 不碰。
func TestBuffClearFlagsAndDetach(t *testing.T) {
	luaFixture(t, map[string]string{"define.lua": "", "buf/plain.lua": `require("define")`})
	f := newCombatFixture(t, 1, nil)
	s := f.s
	s.markPanelSynced(f.pl)
	lua := s.combatLua().vm
	now := combatNow()
	for _, buff := range []combatBuff{
		{id: "buf_weak", caster: playerHandle(f.pl), level: 6, staticData: 1298, endFightClear: true, offLineClear: true, expireAt: now.Add(time.Hour)},
		{id: "buf_qg_fast", caster: playerHandle(f.pl), level: 1, staticData: 217, leaveSceneClear: true, offLineClear: true, expireAt: now.Add(time.Hour)},
		{id: "buf_lock1", caster: playerHandle(f.pl), level: 1, staticData: 1, expireAt: now.Add(time.Hour)},
	} {
		if _, m169, _ := s.addBuff(playerHandle(f.pl), buff, time.Hour, 1, 0, nil, lua); m169 == nil {
			t.Fatalf("挂 %s 失败", buff.id)
		}
		buffText(f)
	}
	ids := func() (out []string) {
		for _, ab := range f.pl.roleState.Buffs {
			out = append(out, ab.ConfigID)
		}
		return out
	}
	if got := strings.Join(ids(), ","); got != "buf_weak,buf_qg_fast,buf_lock1" {
		t.Fatalf("在身 = %v", got)
	}
	// 脱战：只摘 EndFightClear 的。
	s.detachPlayerBuffsWhere(f.pl, func(buff combatBuff) bool { return buff.endFightClear })
	if got := strings.Join(ids(), ","); got != "buf_qg_fast,buf_lock1" {
		t.Fatalf("脱战后在身 = %v", got)
	}
	if got := strings.Join(buffText(f), " | "); !strings.HasPrefix(got, "m169(i:1,s:buf_weak,me,me,s:,s:,i:T64,i:0) | me:BufferInfo3= | me:MoveSpeed=6.900 | me:RunSpeedAdd=3.000") {
		t.Errorf("脱战摘除簇 = %v", got)
	}
	// 离场：只摘 LeaveSceneClear 的。
	s.detachPlayerBuffsWhere(f.pl, func(buff combatBuff) bool { return buff.leaveSceneClear })
	if got := strings.Join(ids(), ","); got != "buf_lock1" {
		t.Fatalf("离场后在身 = %v", got)
	}
	// 受击锁定的自身 buff 是状态机管的：按 id 也摘不到。
	f.pl.combat.mu.Lock()
	f.pl.combat.selfBuff = &activeSelfBuff{buff: combatBuff{id: "buf_fixed_red", level: 1}, slot: 3}
	f.pl.combat.live.buffs = append(f.pl.combat.live.buffs, combatBuff{id: "buf_fixed_red", level: 1, endFightClear: true})
	f.pl.combat.mu.Unlock()
	s.detachPlayerBuffsWhere(f.pl, func(buff combatBuff) bool { return buff.endFightClear })
	if buffs := s.buffsOf(playerHandle(f.pl)); len(buffs) != 2 || buffs[1].id != "buf_fixed_red" {
		t.Errorf("状态机自管的 buff 不该被摘: %+v", buffs)
	}
}

// TestBuffPersistAcrossLogin 存档只留 OffLineClear=0 的（只计在线时间的换成剩余
// 时长）；登录重挂后进战斗列表、分槽、按剩余时长到期。
func TestBuffPersistAcrossLogin(t *testing.T) {
	luaFixture(t, map[string]string{"define.lua": "", "buf/plain.lua": `require("define")`})
	f := newCombatFixture(t, 1, nil)
	s := f.s
	s.markPanelSynced(f.pl)
	if !s.attachBuffAux(playerHandle(f.pl), playerHandle(f.pl), buffAux(f, "buf_weak", 6, 60000)) { // OffLineClear=0
		t.Fatal("挂 buf_weak 失败")
	}
	buffText(f)
	if !s.attachBuffAux(playerHandle(f.pl), playerHandle(f.pl), buffAux(f, "buf_lock1", 1, 60000)) { // OffLineClear=1
		t.Fatal("挂 buf_lock1 失败")
	}
	buffText(f)
	saved := persistedBuffs(f.pl.roleState.Buffs, combatNow())
	if len(saved) != 1 || saved[0].ConfigID != "buf_weak" || saved[0].ExpireAt != 0 || saved[0].RemainMS != 60000 {
		t.Fatalf("存档的 buff = %+v", saved)
	}
	// 登录：同一个号重新进场——战斗列表清空，只剩存档里的 buff；重挂不发帧。
	relogin := func(buffs []rolestate.ActiveBuff) {
		f.pl.combat.mu.Lock()
		f.pl.combat.live.buffs, f.pl.combat.buffSlots = nil, nil
		f.pl.combat.mu.Unlock()
		f.pl.roleState.Buffs = buffs
		buffText(f)
		s.reattachBuffs(f.pl)
		s.markPanelSynced(f.pl)
	}
	relogin(saved)
	if got := buffText(f); len(got) != 0 {
		t.Errorf("重挂不发帧: %v", got)
	}
	if buffs := s.buffsOf(playerHandle(f.pl)); len(buffs) != 1 || buffs[0].id != "buf_weak" || buffs[0].slot != 3 || buffs[0].offLineClear {
		t.Fatalf("重挂后 = %+v", buffs)
	}
	if ab := f.pl.roleState.Buffs; len(ab) != 1 || ab[0].Slot != 3 || ab[0].StaticData != 1298 || !ab[0].Persistent {
		t.Errorf("重挂后 roleState.Buffs = %+v", ab)
	}
	if ctx := s.roleContext(f.pl); ctx.BuffSlots[3] != "512,1,1,6,0,0" || len(ctx.BuffSlots) != 1 {
		t.Errorf("登录整推的槽串 = %v", ctx.BuffSlots)
	}
	if got := entergen.NumericPanel(s.roleContext(f.pl))["RunSpeedAdd"]; !nearF(got, -2.34) {
		t.Errorf("重挂后面板 RunSpeedAdd = %g, want -2.34", got)
	}
	// 计全部时间的 buff（LifeTimeType=1）看绝对到期时刻；过了的不挂。
	relogin([]rolestate.ActiveBuff{{ConfigID: "buf_weak", Level: 6, StaticData: 1298, Persistent: true,
		LifeTimeType: 1, ExpireAt: combatNow().Add(-time.Second).UnixMilli()}})
	if len(f.pl.roleState.Buffs) != 0 || len(s.buffsOf(playerHandle(f.pl))) != 0 {
		t.Errorf("过期的 buff 不该重挂: %+v", f.pl.roleState.Buffs)
	}
	// 剩余 1 秒的：1 秒后到期摘除。
	relogin([]rolestate.ActiveBuff{{ConfigID: "buf_weak", Level: 6, StaticData: 1298, Persistent: true, RemainMS: 1000}})
	if got := strings.Join(pumpBuff(f, time.Second), " | "); got != "m169(i:1,s:buf_weak,me,me,s:,s:,i:T64,i:0) | me:BufferInfo3= | me:MoveSpeed=3.900 | me:RunSpeedAdd=0.000" {
		t.Errorf("到期摘除簇 = %v", got)
	}
}

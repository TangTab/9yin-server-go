package fssoloworld

// control_test.go 命中受控的通用引擎（control.go）：数据面用真实的三张表，这里验
// 「表里的行 → 受击者身上的帧与状态」。
//
// 既有夹具（newSkillFixture / newPvpFixture）装的是「种类表＋订正表」——抓包复原的那几行
// 走表，帧序与写死时逐字一致（combaticontrol_test.go / combatevent_test.go /
// pvp_test.go 的破架用例）。按招式描述生成的产物 Skill_HitEffect.xml 由本文件验：
//
//	fullHitEffects  先建夹具、再换上完整目录（种类＋产物＋订正）——夹具建好时会把目录
//	                设回两张手维护表，次序反了查不到产物里的行
//	withHitEffects  种类表＋订正表＋本用例临时加的行：验引擎的某一条规则，不依赖产物里
//	                恰好有哪一招（都挂在普攻 zs_normal_00 上）
//
// 都要在夹具建好之后调。

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/attrspace"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/hiteffect"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// hitTablesDir 临时数据根的 ini/Skill：铺种类表（kinds 为空取仓内那份）与订正表
// （override 为空不铺）。返回数据根。
func hitTablesDir(t *testing.T, kinds, override string) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "ini", "Skill")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if kinds == "" {
		raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "ini", "Skill", hiteffect.KindFile))
		if err != nil {
			t.Fatal(err)
		}
		kinds = string(raw)
	}
	if err := os.WriteFile(filepath.Join(dir, hiteffect.KindFile), []byte(kinds), 0o644); err != nil {
		t.Fatal(err)
	}
	if override != "" {
		if err := os.WriteFile(filepath.Join(dir, hiteffect.OverrideFile), []byte(override), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// overrideTable 仓内订正表＋临时加的行（extra 插在 </Object> 之前）。
func overrideTable(t *testing.T, extra string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "ini", "Skill", hiteffect.OverrideFile))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Replace(string(raw), "</Object>", extra+"\n</Object>", 1)
}

// handHitEffects 只装两张手维护表（种类＋订正）的目录（既有夹具用）。
func handHitEffects(t *testing.T) *hiteffect.Catalog {
	t.Helper()
	return useHitEffects(t, mustLoadHitEffects(t, hitTablesDir(t, "", overrideTable(t, ""))))
}

func mustLoadHitEffects(t *testing.T, root string) *hiteffect.Catalog {
	t.Helper()
	cat, err := hiteffect.Load(root)
	if err != nil {
		t.Fatalf("命中控制目录装载（%s）: %v", root, err)
	}
	return cat
}

// fullHitEffects 换上完整目录（种类＋生成产物＋订正）。
func fullHitEffects(t *testing.T) *hiteffect.Catalog {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", "testdata"))
	if err != nil {
		t.Fatal(err)
	}
	return useHitEffects(t, mustLoadHitEffects(t, root))
}

// withHitEffects 换上「种类表＋订正表＋临时加的行」的目录（不装产物）。
func withHitEffects(t *testing.T, extra string) *hiteffect.Catalog {
	t.Helper()
	return useHitEffects(t, mustLoadHitEffects(t, hitTablesDir(t, "", overrideTable(t, extra))))
}

// withTables 换上改过的种类表（kinds 为空取仓内那份）＋订正表＋临时加的行；验种类自身
// 的开关与参数。
func withTables(t *testing.T, kinds, extra string) *hiteffect.Catalog {
	t.Helper()
	return useHitEffects(t, mustLoadHitEffects(t, hitTablesDir(t, kinds, overrideTable(t, extra))))
}

func useHitEffects(t *testing.T, cat *hiteffect.Catalog) *hiteffect.Catalog {
	t.Helper()
	prev := hitEffectsOverride
	hitEffectsOverride = cat
	t.Cleanup(func() { hitEffectsOverride = prev })
	return cat
}

func (s *Server) npcControlled(f *npcFighter, kind string) bool {
	found := false
	s.withBuffs(npcHandle(f), func(list *[]combatBuff) {
		for i := range *list {
			if tag := (*list)[i].ctrl; tag != nil && tag.kind == kind {
				found = true
			}
		}
	})
	return found
}

func (s *Server) playerControlledBy(pl *Player, kind string) bool {
	found := false
	s.withBuffs(playerHandle(pl), func(list *[]combatBuff) {
		for i := range *list {
			if tag := (*list)[i].ctrl; tag != nil && tag.kind == kind {
				found = true
			}
		}
	})
	return found
}

// npcFrozen NPC 此刻是否停手（决策循环停摆）。
func npcFrozen(f *npcFighter) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return npcControlledLocked(f)
}

// npcStateShown NPC 此刻由受控推着的 State。
func npcStateShown(f *npcFighter) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ctrlState
}

// from 串里自 mark 起（含）的部分；没有返回空串。
func from(joined, mark string) string {
	if at := strings.Index(joined, mark); at >= 0 {
		return joined[at:]
	}
	return ""
}

// hitOne 直接驱动一招的第 beat 击落在夹具怪物身上（不经受理与定时器；每击都是 Stagger
// 拍），返回这一击的帧。
func hitOne(t *testing.T, f *combatFixture, skill string, beat, beats int) []string {
	t.Helper()
	def, ok := f.s.skillDefinition(f.pl, skill)
	if !ok {
		t.Fatalf("%s 定义缺席", skill)
	}
	st := &f.pl.combat
	st.mu.Lock()
	f.s.ensureLiveLocked(st, f.pl)
	st.castSeq++ // 受理时登记的命中 / 收招定时器作废
	st.curSkill = def.ID
	seq := st.castSeq
	st.mu.Unlock()
	plan := hitPlan{stagger: make([]bool, beats), action: skill, hurt: 1}
	for i := range plan.stagger {
		plan.times = append(plan.times, time.Duration(333*(i+1))*time.Millisecond)
		plan.stagger[i] = true
	}
	cast := skillCast{skill: def.ID, x: 100, y: 5, z: 200, orient: 1.571,
		targetID: f.monster.spawn.ObjectID, targetOwner: f.monster.spawn.OwnerID, hasTarget: true, targetX: 101, targetY: 5, targetZ: 200}
	f.s.resolveSkillHit(f.pl, def, cast, plan, beat, seq)
	return combatText(f.s, f.pl, f.monster, f.take())
}

// controlSixProps 全控的六个属性位（击晕 / 击飞 / 击倒）。
var controlSixProps = []string{"CantMove", "CantUseSkill", "CantUseItem", "CantUseQingGong", "CantParry", "CantAttack"}

// stopPair 客户端上报受控位移的落点之后回的停止记录对在用例文本里的样子（combat_test.go
// 把一条记录渲染成一项）：两条的朝向都折到 [0, 2π)，标志 0xa / 0x600。
func stopPair(x, y, z, o, m2, m3 float64) string {
	folded := o
	for folded < 0 {
		folded += 2 * math.Pi
	}
	return fmt.Sprintf("alldest(npc,%.3f,%.3f,%.3f,o=%.3f,spd=0.0,m2=%.1f,m3=%.1f,f=0xa) | "+
		"alldest(npc,%.3f,%.3f,%.3f,o=%.3f,spd=0.0,m2=%.1f,m3=%.1f,f=0x600)", x, y, z, folded, m2, m3, x, y, z, folded, m2, m3)
}

// stopRecord 受控位移到点（客户端一直没上报落点）那一条停止记录：标志 0，位置、朝向、运动
// 参数都与移动记录相同。
func stopRecord(x, y, z, o, m2, m3 float64) string {
	return fmt.Sprintf("alldest(npc,%.3f,%.3f,%.3f,o=%.3f,spd=0.0,m2=%.1f,m3=%.1f,f=0x0)", x, y, z, o, m2, m3)
}

// landingTrio 击飞落地的三条记录（knockLandingEntries；官服群战包六处记录齐全的落地）：0xa 的朝向是飞行
// 朝向加 π 折回 [0, 2π)、0x600 是飞行朝向减 π 的原值（可以是负的）、0x700 是飞行朝向，速度 0，跳起速度 /
// 重力同飞行记录，都在落点。label 是受击者的名字（npc / b / bot）。
func landingTrio(label string, x, y, z, flight, m2, m3 float64) string {
	back := flight + math.Pi
	for back >= 2*math.Pi {
		back -= 2 * math.Pi
	}
	entry := func(o float64, flags string) string {
		return fmt.Sprintf("alldest(%s,%.3f,%.3f,%.3f,o=%.3f,spd=0.0,m2=%.1f,m3=%.1f,f=%s)", label, x, y, z, o, m2, m3, flags)
	}
	return entry(back, "0xa") + " | " + entry(flight-math.Pi, "0x600") + " | " + entry(flight, "0x700")
}

// objectPositionUpload C2S m914 带对象句柄的那一种（女号包 738.190）：
// [914, x, y, z, 朝向, 类型, 计数, 对象句柄, 本人名字]。
func objectPositionUpload(x, y, z, orient float32, kind int32, objectID, ownerID uint32) entergen.CustomInbound {
	var raw [8]byte
	binary.LittleEndian.PutUint32(raw[:], objectID)
	binary.LittleEndian.PutUint32(raw[4:], ownerID)
	return entergen.CustomInbound{Opcode: 0x0A, Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: clientCustomZhaoshiEnd},
		{Type: 4, Float32: x}, {Type: 4, Float32: y}, {Type: 4, Float32: z}, {Type: 4, Float32: orient},
		{Type: 2, Int32: kind}, {Type: 2, Int32: 0},
		{Type: 8, Raw: raw}, {Type: 6, Text: "tester"},
	}}
}

// ---- 数据面：生成的行读得出来 ----

func TestControlCatalogLoadsRealTables(t *testing.T) {
	cat := fullHitEffects(t)
	total, overrides, missing := cat.Count()
	if missing || total < 4000 || overrides != 19 {
		t.Fatalf("目录规模不对: 行 %d 订正 %d 产物缺席 %v", total, overrides, missing)
	}
	if got := cat.Controls("CS_jh_dldm07", 1); len(got) != 1 || got[0].Kind != "push" || !got[0].Enabled {
		t.Fatalf("CS_jh_dldm07 应有一行开着的击退: %+v", got)
	}
	// 描述写了「击退 N 米」的产物行带距离；其余位移参数取种类缺省。
	if got := cat.Controls("CS_jh_llt05", 1); len(got) != 1 || got[0].Move.Dist != 5 || got[0].Move.Kind != "" || got[0].Move.MS != 0 {
		t.Fatalf("CS_jh_llt05「击退目标5米」的行 = %+v", got)
	}
	// 击飞种类缺省不怕招架；击晕 / 击退没有。
	for id, through := range map[string]bool{"launch": true, "stun": false, "push": false, "pull": false} {
		if kind, _ := cat.Kind(id); kind.IgnoreParry != through {
			t.Errorf("种类 %s 的 IgnoreParry = %v，应为 %v", id, kind.IgnoreParry, through)
		}
	}
	// 位移受击不推 State（官服 155 条 c78、156 条击倒帧同刻没有 State），帧按受击者分通道：击飞三种
	// 受击者同一条路 c56 → c78 → 位移记录（官服击飞函数 PlayHitOut 不分受击者类型，真人的记录与 c78
	// 同刻，2026-12-14 订正 v1.5）；击退、拉近对真人 / 机器人是 c56 → c79、不发位移记录（2026-12-14
	// 审查：拉近补上，官服 CS_by_xhmdl04 打真人是 c79 动作空）。NPC 一律 c56 → c78 → 位移记录
	// （m24 13 是「无效」飘字，不在种类表里）。击倒发击倒帧簇（官服 156 条：c56 → m24 4 → 位置帧）。
	launch, _ := cat.Kind("launch")
	if launch.State != "" || launch.StateMS != 0 || launch.Down != 0 ||
		launch.Move.NoRecord || launch.Move.PlayerEvent != 0 {
		t.Fatalf("击飞种类：不推 State、不发击倒帧；真人 / 机器人 c78 照发位移记录: %+v", launch)
	}
	// 击飞的缺省物理取官服效果表 FuncNo 16 最常见的一组（挑斩 / 阴风刺骨 / 火焰冲击…）：跳起速度 15、
	// 重力 30、距离 2 米、1200ms 到点；速度不写（按距离 ÷ 滞空时间推导）；标志 0x2602。没有朝向列——位移
	// 记录的朝向恒是运动方向（2026-12-14 复审撤掉了照 FaceType 翻转的列）。
	if m := launch.Move; m.Dist != 2 || m.MS != 1200 || m.Motion2 != 15 || m.Motion3 != 30 || m.Speed != 0 ||
		m.MoveFlags != 0x2602 || m.StopFlags != 0xa {
		t.Fatalf("击飞种类的位移缺省 = %+v", m)
	}
	if push, _ := cat.Kind("push"); push.State != "" || push.Move.PlayerEvent != 79 || !push.Move.NoRecord {
		t.Fatalf("击退种类：不推 State；真人 / 机器人 c79 不发记录: %+v", push)
	}
	if pull, _ := cat.Kind("pull"); pull.Move.PlayerEvent != 79 || !pull.Move.NoRecord || pull.Move.Action != "" {
		t.Fatalf("拉近种类：真人 / 机器人 c79 动作空、不发记录: %+v", pull)
	}
	if down, _ := cat.Kind("knockdown"); down.State != "" || down.StateMS != 0 || down.Down != 4 ||
		down.Immune != "CantHitDownEffect" || !down.Interrupt {
		t.Fatalf("击倒种类：不推 State、发 m24 4、打断、免疫位 CantHitDownEffect: %+v", down)
	}
	if stun, _ := cat.Kind("stun"); stun.State != "hurt_stun_2" || stun.StateMS != 0 {
		t.Fatalf("击晕种类的 State 应保持到受控结束: %+v", stun)
	}
	// 拉近：按描述生成的行进产物；原句不是「把目标拉过来」的由订正表关掉（同一招别的种类
	// 的行不动）。
	if got := cat.Controls("CS_sl_lzs07", 1); len(got) != 1 || got[0].Kind != "pull" || !got[0].Enabled {
		t.Fatalf("CS_sl_lzs07「将目标拉至身边」应有一行开着的拉近: %+v", got)
	}
	if got := cat.All("skill_clone034_yhc_ywx09", 1); len(got) != 3 {
		t.Fatalf("skill_clone034_yhc_ywx09 应是关着的击晕（带条件）+ 关着的拉近 + 开着的击飞: %+v", got)
	} else {
		for _, e := range got {
			if want := e.Kind == "launch"; e.Enabled != want {
				t.Fatalf("skill_clone034_yhc_ywx09 的 %s 行开着 = %v（Cond %q）", e.Kind, e.Enabled, e.Cond)
			}
		}
	}
	if got := cat.All("skill_jjgc_ghlz_003", 1); len(got) != 1 || got[0].Enabled || got[0].Kind != "pull" {
		t.Fatalf("skill_jjgc_ghlz_003「拖拽目标将出现QTE」的拉进行应关着: %+v", got)
	}
	// 「牵引至周围5米区域内」的米是落点：停在离攻击者 5 米处（「周围 N 米范围内」「影响范围
	// 20 米」这类作用范围的米不算距离）。
	if got := cat.Controls("skill_6nei_myfr_05", 1); len(got) != 2 || got[0].Kind != "pull" || got[0].Move.Dist != 5 || !got[0].Unparried ||
		got[0].Move.MS != 0 || got[0].Move.Speed != 0 {
		t.Fatalf("skill_6nei_myfr_05「牵引至周围5米区域内」= %+v", got)
	}
	// 「垂直向上击飞周围8米的玩家」的 8 米是作用范围，不该当成击飞距离；「击飞30米」才是。
	if got := cat.Controls("skill_clone038_tcdr_04", 1); len(got) != 1 || got[0].Kind != "launch" || got[0].Move.Dist != 0 {
		t.Fatalf("skill_clone038_tcdr_04「垂直向上击飞周围8米的玩家」的击飞行 = %+v", got)
	}
	if got := cat.Controls("skill_clone034_yhc_ywx09", 1); len(got) != 1 || got[0].Move.Dist != 30 {
		t.Fatalf("skill_clone034_yhc_ywx09「击飞30米」= %+v", got)
	}
	// 任务技能走订正行，一拍一行：第 1 拍击晕（带首击命中硬直 buff）、第 2 拍拉进、第 3 拍击飞。
	rows := cat.Controls("skill_musejuben_4", 1)
	if len(rows) != 3 {
		t.Fatalf("开太极应有三行: %+v", rows)
	}
	for i, want := range []string{"1", "2", "3"} {
		// 首拍的击晕盖到第 2 拍（6000ms，2026-12-14 用户定「击晕直到拉进」；官服是 4000）。
		dur := 4000
		if i == 0 {
			dur = 6000
		}
		if rows[i].Beat != want || rows[i].Kind != "stun" || rows[i].Buff != "buf_skill_musejuben_41" || rows[i].DurMS != dur {
			t.Fatalf("开太极第 %s 拍的行 = %+v", want, rows[i])
		}
	}
	if r := rows[0]; r.Knock != "" || r.HitBuff != "buf_CS_wd_tjq08" || r.HitBuffMS != 3000 || r.FromBeat != 1 || !r.Move.IsZero() {
		t.Fatalf("开太极首击行 = %+v", r)
	}
	if r := rows[1]; r.Knock != "pull" || r.Move.Dist != 0.5 || r.Move.MS != 850 || r.Move.Speed != 2 ||
		r.Move.Motion2 != 4 || r.Move.Motion3 != 8 || r.Move.MoveFlags != 0x2602 || r.Move.Rotate != 0 || r.HitBuff != "" {
		t.Fatalf("开太极第 2 拍（拉进）= %+v", r)
	}
	// 按描述生成的拉进行不带距离时取种类缺省（官服：远处目标的落点离玩家 0.500 米）。
	if pull, _ := cat.Kind("pull"); pull.Move.Dist != 0.5 || pull.Move.MS != 850 {
		t.Fatalf("拉近种类的位移缺省 = %+v", pull.Move)
	}
	// 第 3 拍是击飞形态，转向 +2π（女号包 758.474 的记录）；拉进与其余位移不写，引擎按 −2π 发。
	if r := rows[2]; r.Knock != "launch" || !r.Move.DistAbs || r.Move.Dist != 5.5 || r.Move.MS != 700 || r.Move.Speed != 8 ||
		r.Move.Motion2 != 7.8 || r.Move.Motion3 != 30.4 || r.Move.MoveFlags != 0x2602 || r.HitBuff != "" ||
		math.Abs(float64(r.Move.Rotate)-2*math.Pi) > 0.001 {
		t.Fatalf("开太极第 3 拍（击飞）= %+v", r)
	}
	// 武学「开太极(古谱)」与无为形态（2026-12-15）：产物里「继而震飞」落在首击的击飞行被订正表顶成关着的；
	// 三拍各一行击晕，载体是招式自带的 buf_CS_wd_tjq08（首拍 7000 = 它的生命期，盖过第 2 拍）；第 2 拍拉进、
	// 第 3 拍击飞，转向不写（官服群战包 1686.141 是 −2π）。两招的行相同。
	for _, skill := range []string{"CS_wd_tjq08", "wuji_CS_wd_tjq08"} {
		all := cat.All(skill, 1)
		if len(all) != 4 || all[0].Kind != "launch" || all[0].Enabled || all[0].Beat != "" ||
			all[0].Word != "震飞" || all[0].Clause != "继而震飞" || all[0].Cond == "" {
			t.Fatalf("%s 应是关着的首击击飞 + 三拍击晕: %+v", skill, all)
		}
		rows := cat.Controls(skill, 1)
		for i, want := range []struct {
			beat, durMS int
			knock       string
		}{{1, 7000, ""}, {2, 2000, "pull"}, {3, 1500, "launch"}} {
			if i >= len(rows) {
				t.Fatalf("%s 应有三行可生效: %+v", skill, rows)
			}
			r := rows[i]
			if r.Beat != strconv.Itoa(want.beat) || r.Kind != "stun" || r.DurMS != want.durMS ||
				r.Buff != "buf_CS_wd_tjq08" || r.HitBuff != "" || len(r.Riders) != 0 || r.Knock != want.knock ||
				r.Source != "capture" || r.Move.Rotate != 0 {
				t.Fatalf("%s 第 %d 拍的行 = %+v", skill, want.beat, r)
			}
		}
		if pull, blast := rows[1].Move, rows[2].Move; pull.Dist != 0.5 || pull.MS != 850 || pull.Speed != 2 ||
			pull.Motion2 != 4 || pull.Motion3 != 8 || blast.Dist != 5.5 || !blast.DistAbs || blast.MS != 700 ||
			blast.Speed != 8 || blast.Motion2 != 7.8 || blast.Motion3 != 30.4 ||
			pull.MoveFlags != 0x2602 || blast.MoveFlags != 0x2602 || pull.StopFlags != 0xa || blast.StopFlags != 0xa {
			t.Fatalf("%s 拉进 / 震开的位移参数 = %+v / %+v", skill, pull, blast)
		}
	}
	// 关着的行（带条件 / 几率没给数值）不进取行面。
	if got := cat.Controls("CS_jh_cqgf04", 1); len(got) != 0 {
		t.Fatalf("关着的击飞行不应生效: %+v", got)
	}
	// 2026-12-14 审查：词表补「震倒」（官服群战包 CS_jy_xsd04 的命中伴随击倒帧）。
	if got := cat.Controls("CS_jy_xsd04", 1); len(got) != 2 || got[0].Kind != "knockdown" || got[0].Word != "震倒" {
		t.Fatalf("CS_jy_xsd04「震倒周围敌人」应有一行开着的击倒: %+v", got)
	}
	// 逗号隔开的时间状语是条件：「破防成功时，使目标定身」原先被逗号切丢、无条件生效。
	if got := cat.All("wuji_CS_jz_yxjf04", 1); len(got) != 2 {
		t.Fatalf("wuji_CS_jz_yxjf04 应是定身 + 击倒两行: %+v", got)
	} else {
		for _, e := range got {
			if e.Enabled || !strings.Contains(e.Cond, "破防") {
				t.Fatalf("wuji_CS_jz_yxjf04 的 %s 行应以破防为条件关着: %+v", e.Kind, e)
			}
		}
		if got[1].DurMS != 3000 {
			t.Fatalf("yxjf04 击倒的时长取官服（2 条击倒帧都是 3000）: %+v", got[1])
		}
	}
	// 空中形态：CS_jh_sjjc08_sky 是击倒不是击飞（描述末句；官服群战包伴随击倒帧）。
	if got := cat.Controls("CS_jh_sjjc08_sky", 1); len(got) != 1 || got[0].Kind != "knockdown" || !got[0].Unparried || got[0].DurMS != 2000 {
		t.Fatalf("CS_jh_sjjc08_sky 空中施展应只有一行开着的击倒: %+v", got)
	}
	if got := cat.Controls("CS_jh_sjjc08", 1); len(got) != 1 || got[0].Kind != "launch" {
		t.Fatalf("CS_jh_sjjc08 地面施展照旧是击飞: %+v", got)
	}
	// 魅影的招式描述是占位串：按主招描述与官服补行（8 条击倒帧，时长 3000）。
	if got := cat.Controls("CS_jh_myjf04_npc", 1); len(got) != 1 || got[0].Kind != "knockdown" || got[0].DurMS != 3000 {
		t.Fatalf("CS_jh_myjf04_npc 应有一行开着的击倒 3000: %+v", got)
	}
}

// ---- 拍号：缺省拍＝首击，all / last / 数字各按各的 ----

func TestBeatOn(t *testing.T) {
	cases := []struct {
		beat  string
		pos   hitBeat
		match bool
	}{
		{"", hitBeat{1, 3}, true}, {"", hitBeat{2, 3}, false}, {"", hitBeat{0, 0}, true},
		{"all", hitBeat{2, 3}, true}, {"last", hitBeat{3, 3}, true}, {"last", hitBeat{3, 0}, false},
		{"last", hitBeat{2, 3}, false}, {"2", hitBeat{2, 5}, true}, {"2", hitBeat{3, 5}, false}, {"x", hitBeat{1, 1}, false},
	}
	for _, c := range cases {
		if got := beatOn(c.beat, c.pos); got != c.match {
			t.Errorf("beatOn(%q, %+v) = %v", c.beat, c.pos, got)
		}
	}
}

// 受控位移的终点：缺省从受击者站的地方再挪 Dist 米（站得远也不会被「击退」成拉近）；
// DistAbs 停在离攻击者 Dist 处；拉近朝着攻击者挪、停在离攻击者 Dist 处，已贴进 Dist 的照挪
// Dist 米（穿过攻击者）。朝向由 knockNPC / knockPlayer 另改成运动方向，这里只算位置（原朝向
// 原样带出来）。
func TestKnockDest(t *testing.T) {
	push := hiteffect.Move{Kind: hiteffect.MovePush, Dist: 3}
	from := [4]float64{100, 5, 200, 0}
	if to, dx, dz := knockDest(from, [4]float64{104, 5, 200, 0}, push); to != [4]float64{107, 5, 200, 0} || dx != 1 || dz != 0 {
		t.Fatalf("击退应从 104 再挪到 107: %v", to)
	}
	if to, _, _ := knockDest(from, [4]float64{101, 5, 200, 0}, push); to != [4]float64{104, 5, 200, 0} {
		t.Fatalf("击退应从 101 再挪到 104: %v", to)
	}
	abs := push
	abs.DistAbs = true
	if to, _, _ := knockDest(from, [4]float64{101, 5, 200, 0}, abs); to != [4]float64{103, 5, 200, 0} {
		t.Fatalf("DistAbs 应停在离攻击者 3 米处: %v", to)
	}
	if to, _, _ := knockDest(from, [4]float64{104, 5, 200, 0}, abs); to != [4]float64{103, 5, 200, 0} {
		t.Fatalf("DistAbs 对站得比 3 米远的目标是拉近（只给抓包复原的震开用）: %v", to)
	}
	// 贴身无法定向：沿攻击者朝向（1.571 ≈ +X）。
	if to, dx, _ := knockDest([4]float64{100, 5, 200, 1.5707963}, [4]float64{100, 5, 200, 0}, push); to[0] < 102.99 || dx < 0.99 {
		t.Fatalf("贴身应沿攻击者朝向推开: %v", to)
	}

	// 拉近：朝着攻击者挪，停在离攻击者 0.5 米处（不是「挪 0.5 米」）；已贴进 0.5 米的照挪
	// 0.5 米、穿过攻击者停到另一侧（女号包 798.851）。返回的方向是运动方向：朝着攻击者。
	pull := hiteffect.Move{Kind: hiteffect.MovePull, Dist: 0.5}
	for start, want := range map[[4]float64][4]float64{
		{108, 5, 200, 0.7}:   {100.5, 5, 200, 0.7}, // 远处：挪 7.5 米
		{102, 5, 200, 0.7}:   {100.5, 5, 200, 0.7}, // 2 米：挪 1.5 米
		{100.8, 5, 200, 0.7}: {100.3, 5, 200, 0.7}, // 0.8 米：只挪得动 0.5 米，停在 0.3 米处
		{100.3, 5, 200, 0.7}: {99.8, 5, 200, 0.7},  // 0.3 米：照挪 0.5 米，穿过攻击者停到另一侧 0.2 米处
	} {
		if to, mx, mz := knockDest(from, start, pull); to != want || mx != -1 || mz != 0 {
			t.Fatalf("拉近 %v 应挪到 %v 朝向原样带着、运动朝着攻击者: %v %v %v", start, want, to, mx, mz)
		}
	}
	// 斜着站的：沿「攻击者 → 目标」连线挪，运动方向是连线的反向。
	if to, mx, mz := knockDest(from, [4]float64{103, 5, 204, 0}, pull); math.Abs(math.Hypot(to[0]-100, to[2]-200)-0.5) > 1e-9 ||
		math.Abs((to[0]-100)/0.5-0.6) > 1e-9 || math.Abs((to[2]-200)/0.5-0.8) > 1e-9 ||
		math.Abs(mx+0.6) > 1e-9 || math.Abs(mz+0.8) > 1e-9 {
		t.Fatalf("斜向拉近应沿连线停在 0.5 米处、运动方向朝内: %v %v %v", to, mx, mz)
	}
	// 贴身：拉到攻击者身前，运动方向就是攻击者朝向。
	if to, mx, _ := knockDest([4]float64{100, 5, 200, 1.5707963}, [4]float64{100, 5, 200, 0}, pull); to[0] < 100.499 || to[0] > 100.501 || mx < 0.99 {
		t.Fatalf("贴身拉近应落在攻击者身前 0.5 米: %v %v", to, mx)
	}
	// 行里没改形态、只写了 DistAbs 的击退仍是击退的口径。
	launch := hiteffect.Move{Kind: hiteffect.MoveLaunch, Dist: 5.5, DistAbs: true}
	if to, mx, _ := knockDest(from, [4]float64{100.5, 5, 200, 0}, launch); to != [4]float64{105.5, 5, 200, 0} || mx != 1 {
		t.Fatalf("震开应停在离攻击者 5.5 米处、运动方向朝外: %v %v", to, mx)
	}
}

// 拉近的终点规则对女号包的样本：任务技能第 2 拍五次施放里起点有着落的五个目标（起点取
// 该 NPC 最近一条记录，攻击者位置取当时最近一次位移包，终点与朝向取官服拉进记录）。
// 朝向官服一律比算出来的大 0.0016（五个样本相同，像是官服角度表的固定偏差），不跟。
func TestPullDestMatchesOfficialRecords(t *testing.T) {
	player3 := [2]float64{-71.17848, -121.39389} // 729.909 ～ 738.980 没动
	player4 := [2]float64{-70.88348, -123.207306}
	player5 := [2]float64{-70.4083, -122.11698}
	for _, c := range []struct {
		name   string
		player [2]float64
		start  [2]float64
		dest   [2]float64
		orient float64
	}{
		{"737.174 boss160", player3, [2]float64{-69.2177887, -122.2910156}, [2]float64{-70.7249146, -121.6043243}, 5.139915},
		{"782.369 boss160", player4, [2]float64{-70.0456238, -121.4825821}, [2]float64{-70.6629639, -122.7585526}, 3.5922129},
		{"782.369 a8", player4, [2]float64{-70.8810501, -127.0425339}, [2]float64{-70.8884735, -123.7073135}, 6.2809477},
		{"798.851 fe", player5, [2]float64{-70.5622253, -122.1843185}, [2]float64{-70.1044617, -121.9831924}, 1.1568202},
		{"798.851 de", player5, [2]float64{-70.5546112, -122.4260178}, [2]float64{-70.3413773, -121.9737625}, 0.4405808},
	} {
		to, mx, mz := knockDest([4]float64{c.player[0], 29.72, c.player[1], 0}, [4]float64{c.start[0], 29.72, c.start[1], 0},
			hiteffect.Move{Kind: hiteffect.MovePull, Dist: 0.5})
		if err := math.Hypot(to[0]-c.dest[0], to[2]-c.dest[1]); err > 0.01 {
			t.Errorf("%s: 终点 (%.4f,%.4f) 与官服 (%.4f,%.4f) 差 %.4f 米", c.name, to[0], to[2], c.dest[0], c.dest[1], err)
		}
		want := math.Atan2(mx, mz) - c.orient
		want = math.Mod(want+3*math.Pi, 2*math.Pi) - math.Pi // 折到 (−π, π]
		if diff := math.Abs(want); diff > 0.01 {
			t.Errorf("%s: 运动方向 %.4f 与官服记录朝向 %.4f 差 %.4f", c.name, math.Atan2(mx, mz), c.orient, diff)
		}
	}
}

// 形态技跟主招的等级；没学过、没有出招人按 1 级。
func TestCastSkillLevelFollowsMainSkill(t *testing.T) {
	f := newCombatFixture(t, 1, nil)
	f.pl.roleState.Skills = []rolestate.StarterSkill{{ConfigID: "CS_jh_xfz02", Level: 5}, {ConfigID: "CS_jh_xfz09", Level: 2}}
	for skill, want := range map[string]int{"CS_jh_xfz02": 5, "CS_jh_xfz02_hide": 5, "CS_jh_xfz02_sky": 5, "CS_jh_xfz09": 2, "CS_wd_tjq02": 1} {
		if got := castSkillLevel(f.pl, skill); got != want {
			t.Errorf("%s 等级 = %d，应为 %d", skill, got, want)
		}
	}
	if got := castSkillLevel(nil, "CS_jh_xfz02"); got != 1 {
		t.Errorf("没有出招人应按 1 级，得到 %d", got)
	}
}

// 拍号落到引擎上：缺省拍只在首击、all 每击、last 只在末击、数字只在那一击——各击之后
// NPC 在不在受控里看得出来（载体 1 秒，逐击之间拨过 1.1 秒让它先到期）。
func TestControlBeatSelection(t *testing.T) {
	for _, c := range []struct {
		beat string
		on   [3]bool // 第 1 / 2 / 3 击之后 NPC 在不在受控里
	}{
		{"", [3]bool{true, false, false}},
		{"all", [3]bool{true, true, true}},
		{"last", [3]bool{false, false, true}},
		{"2", [3]bool{false, true, false}},
	} {
		f := newCombatFixture(t, 1, map[string]string{"MaxLife": "900000"})
		withHitEffects(t, `  <Property ID="zs_normal_00" Kind="root" Enabled="1" DurMS="1000" Beat="`+c.beat+`"/>`)
		for beat := 1; beat <= 3; beat++ {
			f.take()
			hitOne(t, f, basicAttack, beat, 3)
			if got := f.s.npcControlled(f.monster, "root"); got != c.on[beat-1] {
				t.Errorf("Beat=%q 第 %d 击之后受控 = %v，应为 %v", c.beat, beat, got, c.on[beat-1])
			}
			f.pump(1100 * time.Millisecond)
		}
	}
}

// 行关着、种类关着：各自都不落到受击者身上。
func TestControlRowOrKindDisabled(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "900000"})
	if f.s.controlAt(basicAttack, 1, hitBeat{1, 2}, f.pl) != nil {
		t.Fatal("普攻没有受控行，controlAt 应返回 nil")
	}
	withHitEffects(t, `  <Property ID="zs_normal_00" Kind="stun" Enabled="0" DurMS="2000" Cond="测试：关着的行"/>`)
	if f.s.controlAt(basicAttack, 1, hitBeat{1, 2}, f.pl) != nil {
		t.Fatal("关着的行不应进取行面")
	}
	hitOne(t, f, basicAttack, 1, 2)
	if buffs := f.s.buffsOf(npcHandle(f.monster)); len(buffs) != 0 {
		t.Fatalf("关着的行不该挂任何 buff: %+v", buffs)
	}

	// 行开着、种类关着：同样不生效。
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "ini", "Skill", hiteffect.KindFile))
	if err != nil {
		t.Fatal(err)
	}
	kinds := string(raw)
	at := strings.Index(kinds, `ID="stun"`)
	if at < 0 {
		t.Fatal("种类表里找不到击晕行")
	}
	kinds = kinds[:at] + strings.Replace(kinds[at:], `Enabled="1"`, `Enabled="0"`, 1)
	withTables(t, kinds, `  <Property ID="zs_normal_00" Kind="stun" Enabled="1" DurMS="2000"/>`)
	if f.s.controlAt(basicAttack, 1, hitBeat{1, 2}, f.pl) != nil {
		t.Fatal("种类关着，行开着也不进生效面")
	}
	hitOne(t, f, basicAttack, 1, 2)
	if buffs := f.s.buffsOf(npcHandle(f.monster)); len(buffs) != 0 {
		t.Fatalf("种类关着不该挂任何 buff: %+v", buffs)
	}
}

// ---- 产物里的行落到 NPC：每种类的载体、属性位、State、冻结与到期复位 ----

func TestControlKindsLandOnNpc(t *testing.T) {
	cases := []struct {
		skill, kind, buff, state string
		cluster                  string   // 载体之后、m205 之前的受控帧簇（击倒：c56 → m24 4 → 位置帧）
		props                    []string // 受控期间置 1 的属性位
		frozen                   bool     // 决策循环停不停
		life                     time.Duration
	}{
		{"CS_jh_xfz02", "stun", "buf_CS_jh_xfz02", "hurt_stun_2", "", controlSixProps, true, 3 * time.Second}, // 招式族 buff
		{"CS_em_lbc03", "stun", "buf_xuanyun", "hurt_stun_2", "", controlSixProps, true, 3 * time.Second},     // 兜底 buff
		{"CS_jh_xfz05", "root", "buf_cant_cantmove_01", "", "", []string{"CantMove"}, true, 5 * time.Second},
		{"CS_jh_cqgf07", "silence", "buf_cant_cantcirculate_01", "", "", []string{"CantUseSkill"}, true, 3 * time.Second},
		{"wuji_CS_jz_lyfh05", "banqinggong", "buf_CS_jz_lyfh05", "", "", []string{"CantUseQingGong"}, false, 5 * time.Second},
		{"CS_xt_yjjx06", "noparry", "buf_CS_xt_yjjx06_01", "", "", []string{"CantParry"}, false, 3 * time.Second},
		// 击倒：兜底 buff 自带 4 个位，其余由引擎补成合成行；不推 State，发击倒帧簇
		//（官服群战包 156 条：c56 → m24[受击者, 4, 攻击者, 1, 时长毫秒, 受击者朝向] → 受击者位置帧）。
		{"CS_wd_qfjf02", "knockdown", "buff_tm3nei_down", "",
			"m24(npc,i:56) | m24(npc,i:4,me,i:1,i:2000,f:0.000) | loc(npc,101.000,5.000,200.000,0.000) | ",
			controlSixProps, true, 2 * time.Second},
	}
	for _, c := range cases {
		f := newCombatFixture(t, 1, map[string]string{"MaxLife": "900000"})
		fullHitEffects(t)
		got := strings.Join(hitOne(t, f, c.skill, 1, 1), " | ")
		want := "me:MaxHits=1 | m169(i:0,s:" + c.buff + ",npc,me,s:test_monster,s:,i:T64,i:"
		if tail := from(got, "me:MaxHits=1"); !strings.HasPrefix(tail, want) {
			t.Errorf("%s：载体 buff 挂帧不符:\n got: %s\nwant 前缀: %s", c.skill, tail, want)
			continue
		}
		// 挂帧之后：有 State 的先推 State，再是受控帧簇，最后 m205。
		rest := from(got, "m169(i:0,s:"+c.buff+",npc,me")
		rest = rest[strings.Index(rest, ")")+1:]
		wantRest := " | m205(me,s:" + c.skill + ",npc)"
		if c.cluster != "" {
			wantRest = " | " + c.cluster + "m205(me,s:" + c.skill + ",npc)"
		}
		if c.state != "" {
			wantRest = " | npc:State=" + c.state + wantRest
		}
		if !strings.HasPrefix(rest, wantRest) {
			t.Errorf("%s：载体之后的帧不符:\n got: %s\nwant 前缀: %s", c.skill, rest, wantRest)
		}
		if !f.s.npcControlled(f.monster, c.kind) {
			t.Errorf("%s：NPC 身上应带 %s 的受控载体", c.skill, c.kind)
		}
		if npcFrozen(f.monster) != c.frozen {
			t.Errorf("%s：停手 = %v，应为 %v", c.skill, npcFrozen(f.monster), c.frozen)
		}
		props := f.monster.combatProps()
		for _, name := range controlSixProps {
			wantValue := 0.0
			for _, set := range c.props {
				if set == name {
					wantValue = 1
				}
			}
			if props[name] != wantValue {
				t.Errorf("%s：受控期间 %s = %v，应为 %v", c.skill, name, props[name], wantValue)
			}
		}
		// 没到时长不摘；到了摘载体、State 复位、不再停手。
		if early := f.pump(c.life - 50*time.Millisecond); len(early) != 0 {
			t.Errorf("%s：没到时长不该有帧: %v", c.skill, early)
		}
		late := strings.Join(f.pump(100*time.Millisecond), " | ")
		wantEnd := "m169(i:1,s:" + c.buff + ",npc,me,s:test_monster,s:,i:T64,i:"
		wantEndSuffix := ""
		if c.state != "" {
			wantEndSuffix = " | npc:State="
		}
		if !strings.HasPrefix(late, wantEnd) || !strings.HasSuffix(late, wantEndSuffix) {
			t.Errorf("%s：到期应摘载体、复位 State:\n got: %s\nwant 前缀: %s…%s", c.skill, late, wantEnd, wantEndSuffix)
		}
		if f.s.npcControlled(f.monster, c.kind) || npcFrozen(f.monster) {
			t.Errorf("%s：到期后不该再受控", c.skill)
		}
	}
}

// 击退（产物行 CS_jh_dldm07）：m169 挂 buf_CantMove → c56 → c78（N=1）→ 位移记录（写终点
// 与运动方向）；在途服务端位置不动；载体 500ms 到期只摘载体（记录带 4 / 8，滞空 1 秒，弧线还在
// 半空），到期到落定之间 NPC 不动手；滞空 + 200ms 后落在再退 3 米处（104）、朝向转为运动方向，
// 发一条停止记录（标志 0）；再被打一次 N=2、从新位置再退 3 米。
func TestControlPushesNpc(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "900000"})
	fullHitEffects(t)
	got := strings.Join(hitOne(t, f, "CS_jh_dldm07", 1, 1), " | ")
	want := "me:MaxHits=1 | m169(i:0,s:buf_CantMove,npc,me,s:test_monster,s:,i:T64,i:0) | m24(npc,i:56) | " +
		"m24(npc,i:78,me,s:,s:,i:1,f:100000000.000) | " +
		"alldest(npc,104.000,5.000,200.000,o=1.571,spd=2.0,m2=4.0,m3=8.0,f=0x2602) | m205(me,s:CS_jh_dldm07,npc)"
	if tail := from(got, "me:MaxHits=1"); !strings.HasPrefix(tail, want) {
		t.Fatalf("击退帧序不符:\n got: %s\nwant: %s", tail, want)
	}
	if pos := f.npcPos(); pos != [4]float64{101, 5, 200, 0} {
		t.Fatalf("击退在途时服务端位置不应变: %v", pos)
	}
	if end := strings.Join(f.pump(500*time.Millisecond), " | "); end !=
		"m169(i:1,s:buf_CantMove,npc,me,s:test_monster,s:,i:T64,i:0)" {
		t.Fatalf("击退载体到期只摘载体、不落定（记录带 4 / 8，滞空 1 秒）: %s", end)
	}
	if pos := f.npcPos(); pos != [4]float64{101, 5, 200, 0} {
		t.Fatalf("载体到期、落定之前服务端位置不应变: %v", pos)
	}
	// 载体到期（500ms）到落定（1000 + 200ms）之间：决策停着（npcThink 看 knockPending），没有帧。
	if held := strings.Join(f.pump(650*time.Millisecond), " | "); len(held) != 0 {
		t.Fatalf("击退在途（载体已到期）NPC 不该动手: %s", held)
	}
	if settle := strings.Join(f.pump(50*time.Millisecond), " | "); settle != stopRecord(104, 5, 200, 1.571, 4, 8) {
		t.Fatalf("击退到位记录不符（一条停止记录：标志 0，位置朝向同移动记录）: %s", settle)
	}
	if pos := f.npcPos(); pos[0] < 103.99 || pos[0] > 104.01 || pos[3] < 1.57 || pos[3] > 1.572 {
		t.Fatalf("击退后服务端位置应停在 (104,5,200) 朝 1.571: %v", pos)
	}

	// 再退一次：N 累到 2，从新位置再退 3 米。
	got = strings.Join(hitOne(t, f, "CS_jh_dldm07", 1, 1), " | ")
	if !strings.Contains(got, "m24(npc,i:78,me,s:,s:,i:2,f:100000000.000)") ||
		!strings.Contains(got, "alldest(npc,107.000,5.000,200.000,o=1.571,spd=2.0,m2=4.0,m3=8.0,f=0x2602)") {
		t.Fatalf("第二次击退的帧不符: %s", from(got, "me:MaxHits=1"))
	}
	second := strings.Join(f.pump(1200*time.Millisecond), " | ")
	if second != "m169(i:1,s:buf_CantMove,npc,me,s:test_monster,s:,i:T64,i:0) | "+stopRecord(107, 5, 200, 1.571, 4, 8) {
		t.Fatalf("第二次击退：载体到期摘载体、到点一条停止记录: %s", second)
	}
	if pos := f.npcPos(); pos[0] < 106.99 || pos[0] > 107.01 {
		t.Fatalf("第二次击退后应在 107 米处: %v", pos)
	}
}

// 上一次击退还没到点又被打退：前一段在途，这一段从前一段的终点算起（官服如此：女号包
// 738.115 拉进在途的五个目标，震开的方向都是「玩家 → 拉进终点」）；前一次的到点回调作废
// ——到点时不发停止记录、不落位置，只认后一次的终点。
func TestControlPushSupersedesEarlierPush(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "900000"})
	fullHitEffects(t)
	hitOne(t, f, "CS_jh_dldm07", 1, 1)
	f.pump(100 * time.Millisecond)
	got := strings.Join(hitOne(t, f, "CS_jh_dldm07", 1, 1), " | ")
	if !strings.Contains(got, "m24(npc,i:78,me,s:,s:,i:2,f:100000000.000)") ||
		!strings.Contains(got, "alldest(npc,107.000,5.000,200.000,o=1.571,spd=2.0,m2=4.0,m3=8.0,f=0x2602)") {
		t.Fatalf("后一次击退的帧不符（应从前一段的终点 104 再退到 107）: %s", from(got, "me:MaxHits=1"))
	}
	// 后一次之后、重挂的载体到期（100 + 500ms）之前：没有帧。
	if quiet := strings.Join(f.pump(400*time.Millisecond), " | "); len(quiet) != 0 {
		t.Fatalf("后一次击退之后、载体到期之前不该有帧: %s", quiet)
	}
	// 载体 600ms 到期：只摘载体。第一次的到位时刻（1200ms；按 MoveMS 是 500ms，记录带 4 / 8 滞空 1 秒）
	// 被顶掉——不发停止记录、位置不动；到期到落定之间 NPC 不动手。
	if mid := strings.Join(f.pump(550*time.Millisecond), " | "); mid != "m169(i:1,s:buf_CantMove,npc,me,s:test_monster,s:,i:T64,i:0)" {
		t.Fatalf("载体到期只摘载体（被顶掉的那一段不发停止记录）: %s", mid)
	}
	if stale := strings.Join(f.pump(150*time.Millisecond), " | "); len(stale) != 0 {
		t.Fatalf("被后一次击退顶掉的到位回调不该发停止记录、在途 NPC 不该动手: %s", stale)
	}
	if pos := f.npcPos(); pos[0] != 101 {
		t.Fatalf("后一次到位之前服务端位置不该动: %v", pos)
	}
	// 后一次的到位时刻（100 + 1200ms）：落在它的终点 107；停止记录一条，没有多出来的。
	settle := strings.Join(f.pump(100*time.Millisecond), " | ")
	if settle != stopRecord(107, 5, 200, 1.571, 4, 8) {
		t.Fatalf("后一次击退的到位记录不符（停止记录一条）: %s", settle)
	}
	if pos := f.npcPos(); pos[0] < 106.99 || pos[0] > 107.01 {
		t.Fatalf("应落在后一次击退的终点 107: %v", pos)
	}
}

// 拉进在途（客户端还没上报落点）又挨震开：震开从拉进的终点算起，震开之后才到的拉进落点
// 上报照样认（官服 738.115 震开之后 738.190 到的拉进落点回的是震开参数的停止记录对）。
func TestControlBlastStartsFromPendingPullDest(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "900000"})
	fullHitEffects(t)
	land := func(beat int) []string {
		sink := f.s.sinkFor(f.pl)
		sink.subject(f.monster)
		f.s.applyHitControl(sink, npcVictim(f.monster), f.s.controlAt("skill_musejuben_4", 1, hitBeat{beat, 3}, f.pl),
			playerHandle(f.pl), f.pl, f.pl.roleState.Position, playerValue(f.pl), hitBeat{beat, 3}, false)
		sink.flush()
		return combatText(f.s, f.pl, f.monster, f.take())
	}
	if got := strings.Join(land(2), " | "); !strings.Contains(got,
		"alldest(npc,100.500,5.000,200.000,o=-1.571,spd=2.0,m2=4.0,m3=8.0,f=0x2602)") {
		t.Fatalf("前提：拉进的位移记录应写终点 100.5:\n%s", from(got, "m24(npc,i:56)"))
	}
	f.pump(300 * time.Millisecond)
	// 震开的起点是拉进的终点 100.5（不是服务端当时还停着的 101）：终点 105.5。
	if got := strings.Join(land(3), " | "); !strings.Contains(got,
		"alldest(npc,105.500,5.000,200.000,o=1.571,spd=8.0,m2=7.8,m3=30.4,f=0x2602)") {
		t.Fatalf("在途又震开应从拉进的终点算起:\n%s", from(got, "m24(npc,i:56)"))
	}
	// 之后到的拉进落点（客户端演到 100.6）：认，回的是震开参数的停止记录对。
	id, owner := f.monster.spawn.ObjectID, f.monster.spawn.OwnerID
	f.s.handleZhaoshiEnd(f.pl, objectPositionUpload(100.6, 5, 200, -1.571, 2, id, owner))
	want := stopPair(100.6, 5, 200, -1.571, 7.8, 30.4)
	if got := strings.Join(combatText(f.s, f.pl, f.monster, f.take()), " | "); got != want {
		t.Fatalf("震开之后到的拉进落点应回震开参数的停止记录对:\n got: %s\nwant: %s", got, want)
	}
	if pos := f.npcPos(); pos[0] < 100.599 || pos[0] > 100.601 {
		t.Fatalf("服务端位置应是认下的落点: %v", pos)
	}
}

// 开太极第 3 拍（击飞形态）的位移记录转向是 +2π（女号包 758.474：db 0f c9 40），拉进是 −2π（737.174）——
// 转向取行里的 Rotate，没写的 −2π（knockRotate）。帧文本不印转向，这里读原始字节（3 字节头 + 44 字节一条，
// 转向在第 28 字节）。
func TestControlQuestLaunchRecordRotatesForward(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "900000"})
	rotateOf := func(beat int) float64 {
		t.Helper()
		sink := f.s.sinkFor(f.pl)
		sink.subject(f.monster)
		f.s.applyHitControl(sink, npcVictim(f.monster), f.s.controlAt("skill_musejuben_4", 1, hitBeat{beat, 3}, f.pl),
			playerHandle(f.pl), f.pl, f.pl.roleState.Position, playerValue(f.pl), hitBeat{beat, 3}, false)
		sink.flush()
		for _, frame := range f.take() {
			if len(frame) == 47 && frame[0] == 0x21 {
				return float64(math.Float32frombits(binary.LittleEndian.Uint32(frame[31:35])))
			}
		}
		t.Fatalf("第 %d 拍没有位移记录", beat)
		return 0
	}
	if got := rotateOf(2); math.Abs(got+2*math.Pi) > 1e-5 {
		t.Fatalf("拉进记录的转向应是 −2π: %v", got)
	}
	if got := rotateOf(3); math.Abs(got-2*math.Pi) > 1e-5 {
		t.Fatalf("击飞记录的转向应是行里写的 +2π: %v", got)
	}
}

// 武学「开太极(古谱)」CS_wd_tjq08 与无为形态（2026-12-15 真机反馈「换了文件还是没有眩晕与拉人」：用户放的是
// 这一招，不是任务技能；生成的行只有首击击飞）。订正表关掉生成的首击击飞行、三拍各一行。按官服的判定帧
// 333 / 6000 / 7000ms（命中节拍订正表 HitBeats_Override.xml；与任务技能同一个命中动作）经命中链逐拍打在怪身上：
//
//	第 1 拍  只有击晕（官服 25 次施放首击没有位移帧），载体是招式自带的 buf_CS_wd_tjq08，一直晕到第 2 拍；
//	第 2 拍  载体重挂（先摘后挂）+ 拉进记录（停在离玩家 0.5 米处、朝着玩家）；
//	第 3 拍  载体重挂 + 击飞记录（甩到 5.5 米外），转向是种类缺省 −2π（官服 1686.141；任务技能是 +2π）。
func TestControlTaijiSkillThreeBeatsOnNpc(t *testing.T) {
	for _, skill := range []string{"CS_wd_tjq08", "wuji_CS_wd_tjq08"} {
		t.Run(skill, func(t *testing.T) {
			// 完整目录要夹具建好之后再装：夹具自己会装一份不带产物的。
			f := newCombatFixture(t, 1, map[string]string{"MaxLife": "9000"})
			fullHitEffects(t)
			f.fighting()
			def, ok := f.s.skillDefinition(f.pl, skill)
			if !ok {
				t.Fatalf("%s 定义缺席", skill)
			}
			st := &f.pl.combat
			st.mu.Lock()
			f.s.ensureLiveLocked(st, f.pl)
			st.castSeq++ // 受理时登记的命中 / 收招定时器作废：各拍由本用例直接驱动
			st.curSkill = def.ID
			seq := st.castSeq
			st.mu.Unlock()
			cast := skillCast{skill: def.ID, x: 100, y: 5, z: 200, orient: 1.571,
				targetID: f.monster.spawn.ObjectID, targetOwner: f.monster.spawn.OwnerID, hasTarget: true, targetX: 101, targetY: 5, targetZ: 200}
			// hit 打一拍：返回这一拍的帧文本与位移记录里的转向（没有位移记录是 0）。
			hit := func(beat int) (string, float64) {
				t.Helper()
				f.s.resolveSkillHit(f.pl, def, cast, pushPullPlan(), beat, seq)
				frames := f.take()
				rotate := 0.0
				for _, frame := range frames {
					if len(frame) == 47 && frame[0] == 0x21 {
						rotate = float64(math.Float32frombits(binary.LittleEndian.Uint32(frame[31:35])))
					}
				}
				return strings.Join(combatText(f.s, f.pl, f.monster, frames), " | "), rotate
			}
			stunned := func(at string) {
				t.Helper()
				if !f.s.npcControlled(f.monster, "stun") || !npcFrozen(f.monster) || npcStateShown(f.monster) != "hurt_stun_2" {
					t.Fatalf("%s 怪应还晕着: 受控=%v 停手=%v State=%q", at, f.s.npcControlled(f.monster, "stun"),
						npcFrozen(f.monster), npcStateShown(f.monster))
				}
			}
			add := "m169(i:0,s:buf_CS_wd_tjq08,npc,me,s:test_monster,s:,i:T64,i:8201)"
			del := "m169(i:1,s:buf_CS_wd_tjq08,npc,me,s:test_monster,s:,i:T64,i:8201)"

			// 第 1 拍：挂载体 → 置硬直态，没有位移帧；m205 之后是掉血帧（0x2D 血量比值＋淤血线）。
			got, rotate := hit(1)
			if tail := from(got, "me:MaxHits=1"); tail != "me:MaxHits=1 | "+add+" | npc:State=hurt_stun_2 | m205(me,s:"+skill+",npc) | "+monsterHurtFrame(f) {
				t.Fatalf("第 1 拍应只有击晕:\n got: %s", got)
			}
			if rotate != 0 || strings.Contains(got, "m24(npc,i:56)") {
				t.Fatalf("第 1 拍不该有位移帧（官服首击只有伤害与硬直态）: %s", got)
			}
			stunned("首击后")
			f.pump(5900 * time.Millisecond)
			stunned("5.9 秒")

			// 第 2 拍：载体已在身 → 先摘后挂；拉进记录，转向 −2π。
			got, rotate = hit(2)
			for _, want := range []string{
				del + " | " + add,
				"m24(npc,i:56) | m24(npc,i:78,me,s:,s:,i:1,f:100000000.000) | " +
					"alldest(npc,100.500,5.000,200.000,o=-1.571,spd=2.0,m2=4.0,m3=8.0,f=0x2602) | m205(me,s:" + skill + ",npc)",
			} {
				if !strings.Contains(got, want) {
					t.Fatalf("第 2 拍拉进:\n got: %s\nwant 含: %s", got, want)
				}
			}
			if strings.Contains(got, "npc:State=") {
				t.Fatalf("载体重挂不该动 State: %s", got)
			}
			if math.Abs(rotate+2*math.Pi) > 1e-5 {
				t.Fatalf("拉进记录的转向应是 −2π: %v", rotate)
			}
			// 拉进在途：滞空 1 秒 + 200ms 才到点，第 3 拍在 1000ms 后就来（官服 7.0 秒）——落定之前没有
			// 停止记录、服务端位置不动（官服拉进记录之后到震飞记录之间没有落地记录）。
			if got := strings.Join(f.pump(850*time.Millisecond), " | "); got != "" {
				t.Fatalf("拉进滞空 1 秒没到不该落定: %s", got)
			}
			if pos := f.npcPos(); pos != [4]float64{101, 5, 200, 0} {
				t.Fatalf("拉进在途时服务端位置不应变: %v", pos)
			}
			stunned("拉进在途")
			f.pump(150 * time.Millisecond) // 第 3 拍在 1000ms 后（官服 7.0 秒）：拉进的落定（1200ms）之前；第 2 拍重挂的 2000ms 还没满
			stunned("第 3 拍之前")

			// 第 3 拍：先摘后挂；从拉进的终点朝外甩到 5.5 米处，转向 −2π（种类缺省）。
			got, rotate = hit(3)
			for _, want := range []string{
				del + " | " + add,
				"m24(npc,i:56) | m24(npc,i:78,me,s:,s:,i:2,f:100000000.000) | " +
					"alldest(npc,105.500,5.000,200.000,o=1.571,spd=8.0,m2=7.8,m3=30.4,f=0x2602) | m205(me,s:" + skill + ",npc)",
			} {
				if !strings.Contains(got, want) {
					t.Fatalf("第 3 拍击飞:\n got: %s\nwant 含: %s", got, want)
				}
			}
			if math.Abs(rotate+2*math.Pi) > 1e-5 {
				t.Fatalf("击飞记录的转向应是种类缺省 −2π（官服 1686.141）: %v", rotate)
			}
			// 击飞滞空 + 200ms（714ms）没到不落定；拉进的到点时刻（第 2 拍后 1200ms = 第 3 拍后 200ms）
			// 已被顶掉，没有停止记录。
			if got := strings.Join(f.pump(700*time.Millisecond), " | "); got != "" {
				t.Fatalf("滞空 + 200ms 没到不该落定、被顶掉的拉进到点不该发停止记录: %s", got)
			}
			// 落定是一条停止记录，朝向是落定后的（飞行朝向 1.571 + π）——击飞形态才是它（击退是运动方向）。
			if got := strings.Join(f.pump(20*time.Millisecond), " | "); got != stopRecord(105.5, 5, 200, 4.712, 7.8, 30.4) {
				t.Fatalf("击飞到点记录不符: %s", got)
			}
			stunned("落定后")
			if pos := f.npcPos(); pos[0] < 105.49 || pos[0] > 105.51 {
				t.Fatalf("击飞后服务端位置应在离玩家 5.5m 处: %v", pos)
			}
			// 第 3 拍重挂 1500ms（击飞种类缺省）：1400ms 时还封着，过后摘载体、复位 State。
			f.pump(680 * time.Millisecond)
			stunned("击飞后 1.4 秒")
			frames := strings.Join(f.pump(200*time.Millisecond), " | ")
			if !strings.Contains(frames, del) || !strings.Contains(frames, "npc:State=") {
				t.Fatalf("击飞后 1500ms 应摘载体、复位 State: %s", frames)
			}
			if f.s.npcControlled(f.monster, "stun") || npcFrozen(f.monster) {
				t.Fatal("期满后不该再晕着")
			}
		})
	}
}

// 命中节拍订正表叠在招式节拍产物上（2026-12-15「第 3 拍时间按官服走」）：开太极两招的三拍经真实装载链
// （actiondata.Load：产物 → 同数据根 ini/Skill/HitBeats_Override.xml）都是 333 / 6000 / 7000ms。产物现状是
// 本体 333 / 6000 / 7934（生成器读判定触发帧没减段起始帧）、无为形态缺第 2 拍只有 333 / 7900；任务技能
// skill_musejuben_4 与本体同一个命中动作，同一张时刻表。
func TestTaijiHitScheduleFollowsOfficial(t *testing.T) {
	f := newPvpFixture(t)
	want := []time.Duration{333 * time.Millisecond, 6 * time.Second, 7 * time.Second}
	st := &f.a.combat
	for _, c := range []struct{ skill, action string }{
		{"CS_wd_tjq08", "CS_wd_tjq08"},
		{"wuji_CS_wd_tjq08", "wuji_CS_wd_tjq08"},
		{"skill_musejuben_4", "CS_wd_tjq08"},
	} {
		def, ok := f.s.skillDefinition(f.a, c.skill)
		if !ok {
			t.Fatalf("%s 定义缺席", c.skill)
		}
		st.mu.Lock()
		action := skillAction(st, def)
		plan := f.s.skillHitPlan(action, def)
		st.mu.Unlock()
		if action != c.action || !reflect.DeepEqual(plan.times, want) || !reflect.DeepEqual(plan.stagger, []bool{true, true, true}) ||
			plan.hurt != 3 || plan.action != c.action {
			t.Errorf("%s 命中计划 = 动作 %q %+v，应动作 %q 三拍 %v、各拍都下发受击反应、分母 3 击",
				c.skill, action, plan, c.action, want)
		}
	}
	// 真实链上叠的是仓内那两行订正；表写坏了这里会先红。
	if n, err := f.s.combatLua().actions.BeatsOverride(); err != nil || n != 2 {
		t.Fatalf("命中节拍订正表应叠上 2 行: %d %v", n, err)
	}
}

// knockRotate 位移记录的转向：写了 Rotate 取它（弧度原值，正负都认）；没写转一周 −2π（开太极拉进 737.174、
// 群战包击飞记录 10 条）。
func TestKnockRotate(t *testing.T) {
	for _, want := range []float32{float32(2 * math.Pi), float32(-2 * math.Pi), 3.14} {
		if got := knockRotate(hiteffect.Move{Kind: hiteffect.MoveLaunch, Rotate: want}); got != want {
			t.Fatalf("写了 Rotate=%v 应取它: %v", want, got)
		}
	}
	for _, move := range []hiteffect.Move{{}, {Kind: hiteffect.MovePull}, {Kind: hiteffect.MovePush, Speed: 2}, {Kind: hiteffect.MoveLaunch, Motion2: 15}} {
		if got := knockRotate(move); got != float32(-2*math.Pi) {
			t.Fatalf("没写 Rotate 应是 −2π: %+v → %v", move, got)
		}
	}
}

// 击飞落在 NPC 身上（产物行 CS_wd_tjq02）：同 NPC 击退的形——m169 挂载体 → c56 → c78（N=1）→
// 位移记录，没有 State；在途服务端位置不动，1200ms 到点（客户端没上报）落终点（103）、朝向转为背朝运动方向
// （落定后的朝向 = 飞行朝向 + π = 4.712），发一条停止记录；载体 1500ms 到期只摘载体。
//
// 位移记录按官服击飞（群战包，2026-12-14 复审订正）：终点离受击者 2 米（种类缺省）、朝向是运动方向（1.571
// ——带抛起的击飞记录朝向全是运动方向，32 条里 14 条有起跳前位置的逐一吻合；v1.6 写成运动方向 + π 是照
// 效果表的 FaceType 翻的，与抓包相反）、跳起速度 15 / 重力 30、速度推导 = 距离 ÷ 滞空时间 = 2 ÷ (2 × 15 ÷ 30)
// = 2、标志 0x2602。早先 v1.5 的 0x1702 + 5.5 / 9.8 是玩家跳跃那一族的记录形（真机击飞播成了跳跃）。
//
// NPC 吃击飞的落定记录（2026-12-14 订正 v1.7 的「落地三条」）：与击退 / 拉近同形——客户端上报落点回停止
// 记录对、没上报的到点发一条。官服对 NPC 吃击飞形态的记录回的就是对（女号包开太极第 3 拍：758.474 记录 →
// 759.047 上报 → 759.132 停止记录对，7.8 / 30.4）；落地三条只有真人受击者的样本（群战包六处）。
//
// 2026-12-14 审查订正：早先这里断言「只发 m24[怪, 13]、不位移」。m24 13 是客户端的「无效」飘字
// （fightword.ini 的 self_Flop / other_Flop ＝ fight\wuxiao_*.png），官服那一条是 CS_jh_cqgf04
// 「可击飞站立不稳的敌人」打木桩——控制落不到身上才回的；击飞落在 NPC 身上官服没有样本，
// 照击退 / 拉近的同形做。
func TestControlLaunchesNpc(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "900000"})
	fullHitEffects(t)
	got := strings.Join(hitOne(t, f, "CS_wd_tjq02", 1, 1), " | ")
	want := "me:MaxHits=1 | m169(i:0,s:buf_cant_flurry_01,npc,me,s:test_monster,s:,i:T64,i:25604) | m24(npc,i:56) | " +
		"m24(npc,i:78,me,s:,s:,i:1,f:100000000.000) | " +
		"alldest(npc,103.000,5.000,200.000,o=1.571,spd=2.0,m2=15.0,m3=30.0,f=0x2602) | m205(me,s:CS_wd_tjq02,npc)"
	if tail := from(got, "me:MaxHits=1"); !strings.HasPrefix(tail, want) {
		t.Fatalf("击飞帧序不符:\n got: %s\nwant: %s", tail, want)
	}
	if strings.Contains(got, "m24(npc,i:13)") {
		t.Fatalf("m24 13 是「无效」飘字，击飞落在 NPC 身上不该发: %s", got)
	}
	if !npcFrozen(f.monster) || !f.s.npcControlled(f.monster, "launch") || npcStateShown(f.monster) != "" {
		t.Fatalf("击飞在身：NPC 应停手、不推 State: 受控=%v State=%q", f.s.npcControlled(f.monster, "launch"), npcStateShown(f.monster))
	}
	if pos := f.npcPos(); pos != [4]float64{101, 5, 200, 0} {
		t.Fatalf("击飞在途时服务端位置不应变: %v", pos)
	}
	// 到点（1200ms，客户端没上报）：落终点、发一条停止记录（不是落地三条）。
	if settle := strings.Join(f.pump(1200*time.Millisecond), " | "); settle != stopRecord(103, 5, 200, 4.712, 15, 30) {
		t.Fatalf("击飞到位记录不符（停止记录一条）: %s", settle)
	}
	if pos := f.npcPos(); pos[0] < 102.99 || pos[0] > 103.01 || pos[3] < 4.711 || pos[3] > 4.713 {
		t.Fatalf("击飞后服务端位置应停在 (103,5,200) 背朝运动方向 4.712: %v", pos)
	}
	// 载体 1500ms 到期（到点后 300ms）：只摘载体，没有多出来的帧。
	if end := strings.Join(f.pump(500*time.Millisecond), " | "); end !=
		"m169(i:1,s:buf_cant_flurry_01,npc,me,s:test_monster,s:,i:T64,i:25604)" {
		t.Fatalf("击飞载体到期不符: %s", end)
	}
	if f.s.npcControlled(f.monster, "launch") || npcFrozen(f.monster) {
		t.Fatal("载体到期后不该再受控")
	}
}

// 击飞在途客户端上报了 NPC 的落点（C2S m914 带对象句柄）：认它的位置、回停止记录对（官服 759.047 上报
// → 759.132，跳起速度 / 重力是击飞记录的那组）；到点不再落服务端算的终点、没有多出来的记录。（v1.7 改成
// 过回落地三条，没有 NPC 的样本依据，2026-12-14 撤回；落地三条是真人受击者的形。）
func TestControlLaunchesNpcWithReportedLanding(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "900000"})
	fullHitEffects(t)
	hitOne(t, f, "CS_wd_tjq02", 1, 1)
	f.pump(600 * time.Millisecond)
	id, owner := f.monster.spawn.ObjectID, f.monster.spawn.OwnerID
	f.s.handleZhaoshiEnd(f.pl, objectPositionUpload(102.4, 5, 200, 4.6, 2, id, owner))
	want := stopPair(102.4, 5, 200, 4.6, 15, 30)
	if got := strings.Join(combatText(f.s, f.pl, f.monster, f.take()), " | "); got != want {
		t.Fatalf("上报的击飞落点应回停止记录对:\n got: %s\nwant: %s", got, want)
	}
	if pos := f.npcPos(); pos[0] < 102.399 || pos[0] > 102.401 {
		t.Fatalf("服务端位置应是认下的落点: %v", pos)
	}
	// 到点时刻（1200ms）：不再落服务端算的终点 103，没有多出来的记录。
	if extra := f.pump(700 * time.Millisecond); len(extra) != 0 {
		t.Fatalf("认过落点之后到点不该再发记录: %v", extra)
	}
	if pos := f.npcPos(); pos[0] < 102.399 || pos[0] > 102.401 {
		t.Fatalf("到点不该把认下的落点改成估算的终点: %v", pos)
	}
}

// 击飞行的 MoveMS 写得比滞空短（300 毫秒，滞空 1000 毫秒）、客户端一直没上报落点：服务端落定不早于滞空 + 200
// ——到点在 1200ms 不是 300ms（受击者落地才有落点可认），认落点上报的窗口也跟着到点算。
func TestControlLaunchesNpcSettleWaitsForLanding(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "900000"})
	fullHitEffects(t)
	withHitEffects(t, `  <Property ID="CS_wd_tjq02" Kind="launch" Enabled="1" DurMS="1500" MoveMS="300"/>`)
	hitOne(t, f, "CS_wd_tjq02", 1, 1)
	if early := f.pump(1000 * time.Millisecond); len(early) != 0 {
		t.Fatalf("滞空没完（1000ms）不该落定: %v", early)
	}
	if got := strings.Join(f.pump(200*time.Millisecond), " | "); got != stopRecord(103, 5, 200, 4.712, 15, 30) {
		t.Fatalf("落定应在滞空 + 200ms（1200ms）:\n got: %s", got)
	}
	if pos := f.npcPos(); pos[0] < 102.99 || pos[0] > 103.01 {
		t.Fatalf("落定后服务端位置应在 103: %v", pos)
	}
}

// 击飞行 MoveMS 只有 300 毫秒、服务端已在 1200ms 兜底落定，客户端 2600ms 才上报落点：认落点的窗口跟着到点算
// （1200 + 1500 = 2700 之内），仍认——回停止记录对、位置改成它报的（按 MoveMS 算的窗口 1800 早就过了）。
func TestControlLaunchesNpcLateLandingStillAdopted(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "900000"})
	fullHitEffects(t)
	withHitEffects(t, `  <Property ID="CS_wd_tjq02" Kind="launch" Enabled="1" DurMS="3000" MoveMS="300"/>`)
	hitOne(t, f, "CS_wd_tjq02", 1, 1)
	f.pump(2600 * time.Millisecond)
	f.take()
	id, owner := f.monster.spawn.ObjectID, f.monster.spawn.OwnerID
	f.s.handleZhaoshiEnd(f.pl, objectPositionUpload(102.9, 5, 200, 4.7, 2, id, owner))
	want := stopPair(102.9, 5, 200, 4.7, 15, 30)
	if got := strings.Join(combatText(f.s, f.pl, f.monster, f.take()), " | "); got != want {
		t.Fatalf("到点 + 1.4 秒内的落点上报应认:\n got: %s\nwant: %s", got, want)
	}
}

// knockMS 一段位移的服务端落定时刻：照 MoveMS；带抛起的（跳起速度、重力都不为 0——击飞、击退、
// 拉进的记录都是）不早于滞空时间（2 × 跳起速度 ÷ 重力）加 200 毫秒——受击者落地才有落点可认，
// MoveMS 写得比滞空短的推到滞空之后（2026-12-15 订正：v1.7 起只有击飞吃了这个下限，拉进 / 击退
// 带 4 / 8 却按 850 / 500 毫秒落定）。缺省 15 / 30、1200 不受影响。
func TestKnockMSNotBeforeLanding(t *testing.T) {
	launch := func(ms int, m2, m3 float32) hiteffect.Move {
		return hiteffect.Move{Kind: hiteffect.MoveLaunch, MS: ms, Motion2: m2, Motion3: m3}
	}
	for _, c := range []struct {
		name string
		move hiteffect.Move
		want time.Duration
	}{
		{"缺省 15 / 30：滞空 1000 + 200 = MoveMS", launch(1200, 15, 30), 1200 * time.Millisecond},
		{"MoveMS 比滞空短（官服 20 / 35 滞空 1143 毫秒）：推到滞空 + 200", launch(800, 20, 35), 1343 * time.Millisecond},
		{"MoveMS 比滞空长：照 MoveMS", launch(3000, 15, 30), 3000 * time.Millisecond},
		{"不抛起的（跳起速度 0）：照 MoveMS", launch(900, 0, 15), 900 * time.Millisecond},
		{"没有重力：照 MoveMS", launch(900, 15, 0), 900 * time.Millisecond},
		{"拉进 4 / 8、850 毫秒（女号包拉进记录、产物行 CS_sl_lzs07）：滞空 1000 + 200",
			hiteffect.Move{Kind: hiteffect.MovePull, MS: 850, Speed: 2, Motion2: 4, Motion3: 8}, 1200 * time.Millisecond},
		{"击退 4 / 8、500 毫秒（产物行 CS_jh_dldm07）：滞空 1000 + 200",
			hiteffect.Move{Kind: hiteffect.MovePush, MS: 500, Speed: 2, Motion2: 4, Motion3: 8}, 1200 * time.Millisecond},
	} {
		if got := knockMS(c.move); got != c.want {
			t.Errorf("%s: 落定时刻 = %v, want %v", c.name, got, c.want)
		}
	}
}

// knockSpeed 位移记录的速度位：效果行写了 Speed 取它；没写按距离 ÷ 滞空时间推导（滞空 = 2 × 跳起速度 ÷ 重力，
// 官服 2014 版击飞函数的算法；现在的官服不是这样填的，见 knockSpeed 的说明）；没有跳起速度或重力的、距离
// 为 0 的，速度是 0。
func TestKnockSpeedDerivesFromDistanceOverAirTime(t *testing.T) {
	cases := []struct {
		name         string
		speed, m2    float32
		m3           float32
		travel, want float64
	}{
		{"缺省 15 / 30 挪 2 米", 0, 15, 30, 2, 2},
		{"10 / 40 滞空半秒：挪 5 米是 10", 0, 10, 40, 5, 10},
		{"5 / 10 滞空一秒：挪 6 米是 6", 0, 5, 10, 6, 6},
		{"7.8 / 30.4 挪 4.1 米 ≈ 8", 0, 7.8, 30.4, 4.1, 7.99},
		{"距离 0（原地抛起）", 0, 15, 25, 0, 0},
		{"行里写了 Speed 取它", 8, 0, 0, 5.5, 8},
		{"没有跳起速度", 0, 0, 8, 3, 0},
		{"没有重力", 0, 4, 0, 3, 0},
	}
	for _, c := range cases {
		got := float64(knockSpeed(hiteffect.Move{Speed: c.speed, Motion2: c.m2, Motion3: c.m3}, c.travel))
		if math.IsNaN(got) || math.IsInf(got, 0) || math.Abs(got-c.want) > 0.005 {
			t.Errorf("%s: 速度 = %v, want %v", c.name, got, c.want)
		}
	}
}

// knockFlightOrient / knockLandedOrient 击飞位移记录的朝向与落定后的朝向（官服群战包，2026-12-14 复审）。
func TestKnockFlightOrientFollowsCapture(t *testing.T) {
	// 带抛起的：运动方向折到 [0, 2π)（32 条击飞记录的朝向全在这一段：6.02、5.93、5.82、5.33、5.14）。
	for _, c := range []struct{ dir, want float64 }{
		{1.571, 1.571}, {4.712, 4.712}, {-0.26, 6.023}, {math.Pi, math.Pi}, {-math.Pi, math.Pi},
	} {
		if got := knockFlightOrient(c.dir, 2.5, true); math.Abs(got-c.want) > 0.001 {
			t.Errorf("带抛起的击飞，运动方向 %v: 记录朝向 = %v, want %v", c.dir, got, c.want)
		}
	}
	// 不抛起的（跳起速度 0）：受击者原来的朝向（761.196 受击者朝向 1.36、记录 1.36，运动方向是 1.77）。
	if got := knockFlightOrient(1.77, 1.36, false); got != 1.36 {
		t.Errorf("不抛起的击飞记录朝向应是受击者原来的朝向: %v", got)
	}
	// 落定后的朝向 = 飞行朝向 + π 折回 [0, 2π)。
	for _, c := range []struct{ dir, want float64 }{
		{1.571, 4.712}, {4.68, 1.538}, {0, 3.142}, {6.04, 2.898}, {2.61, 5.752},
	} {
		if got := knockLandedOrient(c.dir); math.Abs(got-c.want) > 0.001 {
			t.Errorf("飞行朝向 %v: 落定后的朝向 = %v, want %v", c.dir, got, c.want)
		}
	}
}

// 落地三条逐条对官服群战包六处记录齐全的落地（飞行记录的朝向 → 0xa / 0x600 / 0x700 的朝向）。v1.6 把 0xa /
// 0x600 都写成飞行朝向 + π 折回 [0, 2π)、0x700 写成飞行朝向 + π：三处里两处与样本相反。
func TestLandingTrioMatchesCapture(t *testing.T) {
	for _, c := range []struct {
		line                 int
		flight, a, raw, mark float64
	}{
		{3853, 4.68, 1.54, 1.54, 4.68},
		{22433, 2.61, 5.75, -0.53, 2.61},
		{9014, 5.93, 2.77, 2.77, 5.91},
		{81302, 0.00, 3.14, -3.14, 0.00},
		{128749, 6.04, 2.89, 2.89, 6.04},
		{138130, 0.47, 3.62, -2.67, 0.47},
	} {
		entries := knockLandingEntries(wireIdent{1, 1}, [4]float64{10, 5, 20, 0}, knockMoveParams{motion2: 6, motion3: 20, dir: c.flight})
		var orient [3]float64
		for i, flags := range []uint32{stopFlagNormalized, stopFlagRaw, stopFlagLaunch} {
			e := entries[i]
			if e.MoveFlags != flags || e.Speed != 0 || e.Motion2 != 6 || e.Motion3 != 20 || e.DestX != 10 || e.DestZ != 20 {
				t.Errorf("行 %d 第 %d 条：标志 / 速度 / 运动参数 / 位置不符: %+v", c.line, i+1, e)
			}
			orient[i] = float64(e.DestOrient)
		}
		for i, want := range []float64{c.a, c.raw, c.mark} {
			if math.Abs(orient[i]-want) > 0.02 {
				t.Errorf("行 %d 第 %d 条朝向 = %.3f, want %.2f", c.line, i+1, orient[i], want)
			}
		}
	}
}

// 正在出招的 NPC 被击晕（打断）：挂载体 → State=hurt_stun_2 → State="" → CurSkillID=""
// → m189 → c56；出招对象清空，冻结期间决策不动作，到期摘载体后决策循环接回。
func TestControlInterruptsCastingNpcAndResumes(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "900000"})
	fullHitEffects(t)
	t.Setenv("NINEYIN_NPC_AI", "on")
	f.engaged()
	stun, _ := f.s.skillDefinition(f.pl, "CS_jh_xfz02")
	f.monster.mu.Lock()
	f.monster.cast = &npcCast{skill: stun, seq: 7}
	f.monster.mu.Unlock()

	got := strings.Join(hitOne(t, f, "CS_jh_xfz02", 1, 1), " | ")
	want := "me:MaxHits=1 | m169(i:0,s:buf_CS_jh_xfz02,npc,me,s:test_monster,s:,i:T64,i:8201) | npc:State=hurt_stun_2 | npc:State= | " +
		"npc:CurSkillID= | m189(npc) | m24(npc,i:56) | m205(me,s:CS_jh_xfz02,npc)"
	if tail := from(got, "me:MaxHits=1"); !strings.HasPrefix(tail, want) {
		t.Fatalf("打断出招的受击帧序不符:\n got: %s\nwant: %s", tail, want)
	}
	if f.monster.cast != nil || !npcFrozen(f.monster) {
		t.Fatalf("被打断后应清空出招对象并停手: cast=%v frozen=%v", f.monster.cast, npcFrozen(f.monster))
	}
	if shown := npcStateShown(f.monster); shown != "" {
		t.Fatalf("打断时 State 已清，记下的应是空: %q", shown)
	}
	// 冻结期间决策照常被调到（追击节拍定时器）：什么都不做。
	f.s.npcThink(f.monster)
	if f.monster.cast != nil || len(f.take()) != 0 {
		t.Fatalf("冻结期间不该起手: cast=%v", f.monster.cast)
	}
	if end := strings.Join(f.pump(3*time.Second), " | "); end != "m169(i:1,s:buf_CS_jh_xfz02,npc,me,s:test_monster,s:,i:T64,i:8201)" {
		t.Fatalf("到期应只摘载体（State 打断时已清）: %s", end)
	}
	// 反应延迟之后决策循环接上：贴身起手。
	f.pump(npcReactDelay)
	if f.monster.cast == nil {
		t.Fatalf("受控结束后 NPC 应重新起手: %v", combatText(f.s, f.pl, f.monster, f.take()))
	}
}

// 站着挨了击晕的 NPC（打断时并不在出招）：冻结期间决策不动作，到期同样接回决策循环
// ——原先只在「打断时它正在出招」才接，站着硬直完了就再也不动。
func TestControlFrozenIdleNpcResumesWhenItEnds(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "900000"})
	fullHitEffects(t)
	t.Setenv("NINEYIN_NPC_AI", "on")
	f.engaged()
	hitOne(t, f, "CS_jh_xfz02", 1, 1)
	if !npcFrozen(f.monster) {
		t.Fatal("击晕后 NPC 应停手")
	}
	f.s.npcThink(f.monster)
	if f.monster.cast != nil || len(f.take()) != 0 {
		t.Fatalf("冻结期间不该起手: cast=%v", f.monster.cast)
	}
	if end := strings.Join(f.pump(3*time.Second), " | "); end !=
		"m169(i:1,s:buf_CS_jh_xfz02,npc,me,s:test_monster,s:,i:T64,i:8201) | npc:State=" {
		t.Fatalf("到期应摘载体并复位 State: %s", end)
	}
	f.pump(npcReactDelay)
	if f.monster.cast == nil {
		t.Fatalf("受控结束后站着不动的 NPC 也应接回决策循环: %v", combatText(f.s, f.pl, f.monster, f.take()))
	}
}

// 受控中的 NPC 被打死：死亡清态先清 State=""，再发 m24 29；死后到期的收尾不再补帧。
func TestControlNpcDeathClearsState(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "150"})
	fullHitEffects(t)
	hitOne(t, f, "CS_jh_xfz02", 1, 1)
	if !f.s.npcControlled(f.monster, "stun") || npcStateShown(f.monster) != "hurt_stun_2" {
		t.Fatal("首击应击晕")
	}
	got := strings.Join(hitOne(t, f, "CS_jh_xfz02", 1, 1), " | ")
	clear, death := strings.Index(got, "npc:State="), strings.Index(got, "m24(npc,i:29,me,s:test_monster,s:)")
	if clear < 0 || death < 0 || clear > death {
		t.Fatalf("受控中致死应先清 State 再发 m24 29:\n%s", got)
	}
	if !f.monster.isDead() {
		t.Fatal("第二击应致死")
	}
	if late := f.pump(5 * time.Second); strings.Contains(strings.Join(late, " | "), "npc:State=") {
		t.Fatalf("死后到期的收尾不该再补 State 帧: %v", late)
	}
}

// 免疫：霸体位 CantHitEffect 什么控制都不吃；种类的免疫位只免疫那一种（CantHitDownEffect
// 免疫击倒，击晕照吃）。
func TestControlImmuneNpc(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "900000"})
	fullHitEffects(t)
	give := func(name string) {
		f.monster.mu.Lock()
		defer f.monster.mu.Unlock()
		if f.monster.space == nil {
			f.monster.space = newNPCSpace(f.monster.spawn, nil)
		}
		f.monster.space.Set(attrspace.NewFuncSource(attrspace.SourceID{Kind: attrspace.KindMisc, Key: "test-immune"},
			func(out *attrspace.Mutations) {
				out.Row(modifypack.Row{Prop: name, Value: 1, Mode: modifypack.ModeAdd})
			}))
	}
	give("CantHitEffect")
	for _, skill := range []string{"CS_jh_xfz02", "CS_wd_qfjf02", "CS_wd_tjq02"} {
		if got := strings.Join(hitOne(t, f, skill, 1, 1), " | "); strings.Contains(got, "m169(") ||
			strings.Contains(got, "npc:State=") || strings.Contains(got, "m24(npc,i:56)") {
			t.Errorf("霸体不该吃 %s 的控制: %s", skill, got)
		}
	}
	if buffs := f.s.buffsOf(npcHandle(f.monster)); len(buffs) != 0 {
		t.Fatalf("霸体身上不该有受控载体: %+v", buffs)
	}

	give("CantHitDownEffect")
	hitOne(t, f, "CS_wd_qfjf02", 1, 1)
	if f.s.npcControlled(f.monster, "knockdown") {
		t.Fatal("免疫击倒的 NPC 不该被击倒")
	}
	hitOne(t, f, "CS_jh_xfz02", 1, 1)
	if !f.s.npcControlled(f.monster, "stun") {
		t.Fatal("免疫击倒不影响击晕")
	}
}

// 延后生效：到点才落。
func TestControlDelay(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "900000"})
	withHitEffects(t, `  <Property ID="zs_normal_00" Kind="root" Enabled="1" DurMS="2000" DelayMS="400"/>`)
	if got := strings.Join(hitOne(t, f, basicAttack, 1, 2), " | "); strings.Contains(got, "m169(") {
		t.Fatalf("延后生效的受控不该随命中落下: %s", got)
	}
	if early := f.pump(399 * time.Millisecond); len(early) != 0 {
		t.Fatalf("没到延后时刻不该有帧: %v", early)
	}
	if late := strings.Join(f.pump(2*time.Millisecond), " | "); !strings.HasPrefix(late, "m169(i:0,s:buf_cant_cantmove_01,npc,me,s:test_monster,s:,i:T64,i:") {
		t.Fatalf("到点应挂载体: %s", late)
	}
	if !f.s.npcControlled(f.monster, "root") {
		t.Fatal("到点后 NPC 应在受控里")
	}
}

// 几率：掷不中不落。直接调落控入口——命中管线自己也要摇值，摇值缝给不出「命中照常
// 落、只有几率判定摇中」（摇值给 0.2 时夹具怪物会架住这一击，受控根本到不了判定）。
func TestControlChance(t *testing.T) {
	for _, c := range []struct {
		roll float64
		on   bool
	}{{0.99, false}, {0.2, true}} {
		f := newCombatFixture(t, 1, map[string]string{"MaxLife": "900000"})
		withHitEffects(t, `  <Property ID="zs_normal_00" Kind="root" Enabled="1" DurMS="2000" Chance="50"/>`)
		prev := combatRoll // 夹具建好后才换摇值（夹具自己会设成 0.99）
		combatRoll = func() float64 { return c.roll }
		t.Cleanup(func() { combatRoll = prev })
		sink := f.s.sinkFor(f.pl)
		sink.subject(f.monster)
		f.s.applyHitControl(sink, npcVictim(f.monster), f.s.controlAt(basicAttack, 1, hitBeat{1, 2}, f.pl), playerHandle(f.pl), f.pl,
			f.pl.roleState.Position, playerValue(f.pl), hitBeat{1, 2}, false)
		sink.flush()
		if got := f.s.npcControlled(f.monster, "root"); got != c.on {
			t.Errorf("摇值 %.2f 对 50%% 几率：受控 = %v，应为 %v", c.roll, got, c.on)
		}
		f.take()
	}
}

// 兜底脚本：效果行指向脚本时不走通用引擎，命中交给 on_hit(self, skill, target, beat)；
// 脚本里 nx_get_hiteffect 查行、nx_control 挂受控（时长由脚本给）。
func TestControlLuaFallback(t *testing.T) {
	luaFixture(t, map[string]string{"define.lua": "TYPE_NPC = 4\n", "skill/test_ctrl.lua": `require("define")
function on_hit(self, skill, target, beat)
	nx_custom(self, 777, nx_string("on_hit:" .. nx_string(beat) .. ":" .. nx_string(nx_type(target))))
	local rows = nx_get_hiteffect(skill)
	nx_custom(self, 777, nx_string("rows:" .. nx_string(#rows) .. ":" .. nx_string(rows[1].kind) .. ":" .. nx_string(rows[1].durMS)))
	nx_control(target, "stun", 2000)
end
`})
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "9000"})
	withHitEffects(t, `  <Property ID="zs_normal_00" Kind="stun" Enabled="1" DurMS="900" Lua="skill/test_ctrl.lua"/>`)
	castWithScript(t, f, `skill\test_ctrl.lua`)
	got := strings.Join(f.pump(467*time.Millisecond), " | ")
	for _, part := range []string{"m777(s:on_hit:1:4)", "m777(s:rows:1:stun:900)",
		"m169(i:0,s:buf_xuanyun,npc,me,s:test_monster,s:,i:T64,i:8201)", "npc:State=hurt_stun_2"} {
		if !strings.Contains(got, part) {
			t.Fatalf("兜底脚本的首击缺 %q:\n%s", part, got)
		}
	}
	// 行里写的 900 毫秒没用上——时长由脚本 nx_control 给的 2000 决定。
	buffs := f.s.buffsOf(npcHandle(f.monster))
	if !f.s.npcControlled(f.monster, "stun") || len(buffs) != 1 {
		t.Fatalf("nx_control 应给 NPC 挂上击晕: %+v", buffs)
	}
	if life := buffs[0].expireAt.Sub(combatNow()); life < 1990*time.Millisecond || life > 2010*time.Millisecond {
		t.Fatalf("nx_control 的时长应为 2000ms: %v", life)
	}
	// 第二击（缺省拍之外）：脚本行同样按拍号筛，不再调。
	if second := strings.Join(f.pump(533*time.Millisecond), " | "); strings.Contains(second, "on_hit") {
		t.Fatalf("第二击不该再调 on_hit: %s", second)
	}
	if end := strings.Join(f.pump(1500*time.Millisecond), " | "); !strings.Contains(end, "m169(i:1,s:buf_xuanyun,npc,me,s:test_monster,s:,i:T64,i:8201)") ||
		!strings.HasSuffix(end, " | npc:State=") {
		t.Fatalf("脚本挂的受控到期应摘载体、复位 State: %s", end)
	}
}

// ---- 落到玩家身上（玩家打玩家）----

// 击晕落在玩家 b 身上：本人收属性位 / 槽串 / m169 与 State（对端与旁观者也收 State）；
// 受控期间出招回 9023、用道具零应答、轻功闸关着、行走上报不收编；到期逐项放开。
func TestControlStunsPlayerAndGatesActions(t *testing.T) {
	f := newPvpFixture(t)
	withHitEffects(t, `  <Property ID="zs_normal_00" Kind="stun" Enabled="1" DurMS="3000"/>`)
	f.jianghu(f.a)
	f.jianghu(f.b)
	a, b, c := f.strike()
	f.drain()
	pvpHas(t, "b", b, "b:CantMove=1", "b:CantUseQingGong=1", "m169(i:0,s:buf_xuanyun,b,a,s:丁戊己,s:甲乙丙", "b:State=hurt_stun_2")
	pvpBefore(t, "b", b, "b:CantMove=1", "m169(i:0,s:buf_xuanyun")
	pvpBefore(t, "b", b, "m169(i:0,s:buf_xuanyun", "b:State=hurt_stun_2")
	pvpBefore(t, "b", b, "b:State=hurt_stun_2", "m205(a,s:zs_normal_00,b)")
	pvpHas(t, "a", a, "b:State=hurt_stun_2")
	pvpHas(t, "c", c, "b:State=hurt_stun_2")
	if strings.Count(strings.Join(b, " | "), "m169(i:0,s:buf_xuanyun") != 1 {
		t.Fatalf("普攻第二击不该再挂载体（缺省拍＝首击）:\n%s", strings.Join(b, " | "))
	}
	if !f.s.playerControlledBy(f.b, "stun") || f.s.playerControlled(f.a) != 0 {
		t.Fatal("只有 b 在受控里")
	}
	// 受控不跨登录：载体标了下线即清。
	if carriers := f.s.buffsOf(playerHandle(f.b)); len(carriers) != 1 || !carriers[0].offLineClear {
		t.Fatalf("受控载体应标下线即清: %+v", carriers)
	}
	// 出招闸：m1[2,"9023"]，没有别的帧。
	if got := strings.Join(f.cast(f.b, basicAttack, f.a), " | "); got != "m1(i:2,s:9023)" {
		t.Fatalf("受控中出招应只回 9023: %s", got)
	}
	// 道具闸：对照（没受控的 c）有受理帧，受控的 b 零应答。
	for _, pl := range []*Player{f.b, f.c} {
		pl.roleState.BagItems = []rolestate.BagItem{{Slot: 5, ConfigID: "book_CS_base_pgd01", ItemType: 23, ViewID: 1, Amount: 2, MaxAmount: 2, Seq: 1}}
	}
	f.s.dispatchCustom(f.c, useMsg(2, 5, 1))
	if got := f.joined(f.c); got == "" {
		t.Fatal("对照：没受控的 c 用书应有受理帧")
	}
	f.c.itemUseMu.Lock() // 读条流不等真实时钟，直接作废
	f.c.itemUse = nil
	f.c.itemUseMu.Unlock()
	f.drain()
	f.s.dispatchCustom(f.b, useMsg(2, 5, 1))
	if got := f.joined(f.b); got != "" {
		t.Fatalf("受控中用道具应零应答: %s", got)
	}
	// 轻功闸：封轻功的位置上。
	if !f.s.qgControlled(f.b) || f.s.qgControlled(f.c) {
		t.Fatal("击晕应封 b 的轻功")
	}
	// 行走上报闸：服务端位置不动，不回显。
	f.s.handleMovementUpload(f.b, makeWalkCustom(105, 5, 200))
	if got := f.joined(f.b); got != "" {
		t.Fatalf("受控中的行走上报不该回显: %s", got)
	}
	if pos := f.b.roleState.Position; pos != [4]float64{101, 5, 200, 0} {
		t.Fatalf("受控中的行走上报不该改服务端位置: %v", pos)
	}
	// 67B 位移包（停步 / 转向上报）同一道闸（4 米内才收编，与下面的 m15 上报同一个落点）。
	// 位置没收编，朝向镜像也不跟着报文走。
	face := f.b.move.face
	f.s.clientActivity(f.b, motionPacket(105, 5, 200, 2.5))
	if pos := f.b.roleState.Position; pos != [4]float64{101, 5, 200, 0} {
		t.Fatalf("受控中的 67B 位移包不该改服务端位置: %v", pos)
	}
	if f.b.move.face != face {
		t.Fatalf("受控中的 67B 位移包不该改朝向镜像: %v（原 %v）", f.b.move.face, face)
	}
	f.drain()
	// 到期：摘载体、State 复位、属性位放开；出招重新受理。夹具时钟一步拨 1 秒，载体
	// 是 strike 收尾那一刻挂的（3 秒），所以要从 strike 之后满 3 秒。
	f.pump(3100 * time.Millisecond)
	a, b, c = f.take(f.a), f.take(f.b), f.take(f.c)
	for name, line := range map[string][]string{"a": a, "b": b, "c": c} {
		pvpHas(t, "到期 "+name, line, "b:State=")
	}
	if end := strings.Join(b, " | "); !strings.Contains(end, "m169(i:1,s:buf_xuanyun,b,a,s:丁戊己,s:甲乙丙") ||
		!strings.Contains(end, "b:CantMove=0") {
		t.Fatalf("到期应摘载体并放开属性位: %s", end)
	}
	if f.s.playerControlled(f.b) != 0 || f.s.qgControlled(f.b) {
		t.Fatal("到期后不该再受控")
	}
	if got := strings.Join(f.cast(f.b, basicAttack, f.a), " | "); !strings.Contains(got, "b:CurSkillID="+basicAttack) {
		t.Fatalf("到期后出招应受理: %s", got)
	}
	// 到期后行走上报重新收编：m15 与 67B 位移包各一条。
	f.s.handleMovementUpload(f.b, makeWalkCustom(105, 5, 200))
	if pos := f.b.roleState.Position; pos[0] != 105 {
		t.Fatalf("到期后行走上报应重新收编: %v", pos)
	}
	f.s.clientActivity(f.b, motionPacket(104, 5, 200, 0.5))
	if pos := f.b.roleState.Position; pos[0] != 104 {
		t.Fatalf("到期后 67B 位移包应重新收编: %v", pos)
	}
	if f.b.move.face != 0.5 {
		t.Fatalf("到期后 67B 位移包的朝向应重新记进镜像: %v", f.b.move.face)
	}
}

// 免疫落在玩家身上：霸体位在身的玩家不吃任何控制（载体不挂、State 不推），位没了照吃。
// 表里没有带这一位的 buff，直接给一个 buff 补属性行。
func TestControlImmunePlayer(t *testing.T) {
	f := newPvpFixture(t)
	withHitEffects(t, `  <Property ID="zs_normal_00" Kind="stun" Enabled="1" DurMS="3000"/>`)
	f.jianghu(f.a)
	sink := f.s.sinkFor(f.b)
	f.s.grantBuffWith(sink, playerHandle(f.b), "buf_CS_wd_tjq08", time.Minute, playerHandle(f.b), f.s.combatLua().vm,
		func(buff *combatBuff) {
			buff.scriptRows = append(buff.scriptRows, rolestate.BuffScriptRow{Prop: "CantHitEffect", Value: 1})
		})
	sink.flush()
	f.drain()
	if currentPanelSnapshot(f.b).Slot("CantHitEffect") <= 0 {
		t.Fatal("前提：b 身上应有霸体位")
	}
	_, b, _ := f.strike()
	if f.s.playerControlledBy(f.b, "stun") || strings.Contains(strings.Join(b, " | "), "b:State=hurt_stun_2") {
		t.Fatalf("霸体在身的玩家不该被击晕:\n%s", strings.Join(b, " | "))
	}
	// 摘掉霸体位（等普攻冷却过去）再打：照吃。
	f.pump(3 * time.Second)
	f.s.takeBuff(sink, playerHandle(f.b), "buf_CS_wd_tjq08")
	sink.flush()
	f.drain()
	if currentPanelSnapshot(f.b).Slot("CantHitEffect") > 0 {
		t.Fatal("前提：霸体位应已摘掉")
	}
	f.strike()
	if !f.s.playerControlledBy(f.b, "stun") {
		t.Fatal("霸体位摘掉后应照吃击晕")
	}
}

// 四道闸不替玩家建生存态：生存态没建过的人身上不可能有受控载体，闸直接判零——建生存态
// 要整块现算面板（冷着的时候秒级），那是进场的活，闸顺手触发会让道具 buff 的生命期
// 锚点偏出断言窗口。
func TestControlGatesDoNotBuildLiveState(t *testing.T) {
	s, pl, _ := useFaceFixture(t)
	liveReady := func() bool {
		pl.combat.mu.Lock()
		defer pl.combat.mu.Unlock()
		return pl.combat.live.ready
	}
	if liveReady() {
		t.Fatal("夹具前提：这个玩家的生存态还没建")
	}
	if s.itemControlled(pl) || s.qgControlled(pl) || s.playerRooted(pl) || s.playerControlled(pl) != 0 {
		t.Fatal("没受控的人四道闸都应放行")
	}
	if liveReady() || pl.panel != nil {
		t.Fatal("闸不该替玩家建生存态 / 面板")
	}
}

// 轻功闸：五个受理（腾跃 / 冲刺 / 滑翔 / 急降 / 按住）各一条——封轻功的受控在身（击晕、
// 禁轻功）时零帧、不扣点、链状态不动；只定身的不封轻功。每个受理先做对照（没受控时
// 受理），免得「本来就发不出帧」被当成闸生效。载体直接挂到玩家身上（这两个夹具的数据
// 树里没有 buff 表）：闸只认载体上的封位标记。
func TestControlGatesQingGong(t *testing.T) {
	linkFixture := func(t *testing.T) (*Server, *Player) {
		s, pl := qgFixture(t)
		(&qgFakeTimers{}).install(t) // 冲刺受理要排段结束定时器
		return s, pl
	}
	holdFixture := func(t *testing.T) (*Server, *Player) {
		s, pl, _ := qgHoldFixture(t)
		s.markPanelSynced(pl)
		return s, pl
	}
	cases := []struct {
		name    string
		fixture func(*testing.T) (*Server, *Player)
		setup   func(*Server, *Player)
		action  string
		marker  int32
		pool    int // 布景点池（各受理的前置不同）
	}{
		{"腾跃", linkFixture, func(s *Server, pl *Player) {}, "qinggong_20", 0, 150},
		{"冲刺", linkFixture, func(s *Server, pl *Player) {
			link := qgLinkOf(pl)
			link.curType, link.stage = 24, 1 // 滑翔段里直接发段上报
			link.lastRushAccept = time.Now().Add(-2 * time.Second)
			pl.roleState.Position = [4]float64{10, 5, 20, 0.75}
		}, "qinggong_21", 0, 300},
		{"滑翔", linkFixture, func(s *Server, pl *Player) {
			qgLinkOf(pl).curType, qgLinkOf(pl).stage = 20, 0 // 从腾跃态手动进滑翔
		}, "qinggong_24", 0, 150},
		{"急降", linkFixture, func(s *Server, pl *Player) {
			qgLinkOf(pl).yufengGraceAt = time.Now().Add(2 * time.Second) // 御风结束后的宽限
		}, "qinggong_25", 1, 150},
		{"按住", holdFixture, func(s *Server, pl *Player) {}, "qinggong_8", 1, 150},
	}
	for _, c := range cases {
		run := func(s *Server, pl *Player) int {
			return len(qgCapture(t, pl, func() { s.handleQingGongAction(pl, qgAction(c.action, c.marker)) }))
		}
		s, pl := c.fixture(t)
		c.setup(s, pl)
		qgSetPool(pl, c.pool)
		if control := run(s, pl); control == 0 {
			t.Fatalf("%s 对照：没受控时应受理（有帧）", c.name)
		}
		for _, k := range []struct {
			kind  string
			gated bool
		}{{"banqinggong", true}, {"stun", true}, {"root", false}} {
			s, pl := c.fixture(t)
			c.setup(s, pl)
			qgSetPool(pl, c.pool)
			link := qgLinkOf(pl)
			curType, stage := link.curType, link.stage
			kind, _ := fullHitEffects(t).Kind(k.kind)
			s.withBuffs(playerHandle(pl), func(list *[]combatBuff) {
				*list = append(*list, combatBuff{id: "test_control", ctrl: &controlTag{kind: k.kind, block: kind.Block}})
			})
			if got := s.qgControlled(pl); got != k.gated {
				t.Fatalf("%s＋%s：封轻功 = %v，应为 %v", c.name, k.kind, got, k.gated)
			}
			got := run(s, pl)
			if k.gated {
				if got != 0 || qgPoolOf(pl) != c.pool || link.curType != curType || link.stage != stage || link.hold != "" {
					t.Fatalf("%s＋%s：封轻功时应零帧、点池留在 %d、链状态不动：帧 %d、点池 %d、链 %d/%d、按住 %q",
						c.name, k.kind, c.pool, got, qgPoolOf(pl), link.curType, link.stage, link.hold)
				}
			} else if got == 0 {
				t.Fatalf("%s＋%s：只定身不该拦轻功", c.name, k.kind)
			}
		}
	}
}

// 击退落在真人身上：走玩家通道——c56 → c79[受击者, 79, 攻击者, "hurt_f_1_l"] 给本人、攻方与对端，
// 没有位移记录（官服群战包 289 条 c79 同刻没有位移记录，位置只经 0x2C 批同步）；位移是客户端
// 自驱的，期间的上报照收（服务端位置跟上），到点没有停止记录、服务端不替它走。
func TestControlPushesPlayer(t *testing.T) {
	f := newPvpFixture(t)
	// 时长写明 500（产物行 CS_jh_dldm07 同）：不写取载体 buff 自带的生命期。
	withHitEffects(t, `  <Property ID="zs_normal_00" Kind="push" Enabled="1" DurMS="500"/>`)
	f.jianghu(f.a)
	f.cast(f.a, basicAttack, f.b)
	f.drain()
	f.pump(467 * time.Millisecond)
	push := "m24(b,i:56) | m24(b,i:79,a,s:hurt_f_1_l)"
	for name, line := range map[string][]string{"b": f.take(f.b), "a": f.take(f.a), "c": f.take(f.c)} {
		pvpHas(t, "击退 "+name, line, push)
		if strings.Contains(strings.Join(line, " | "), "alldest(b,104.000") {
			t.Fatalf("真人受击者的击退不该有位移记录（%s 线）:\n%s", name, strings.Join(line, " | "))
		}
	}
	if f.s.playerControlled(f.b) == 0 || f.s.playerRooted(f.b) {
		t.Fatal("击退在身：有受控、但不是定身")
	}
	// 客户端自驱滑行的上报：照收。
	f.s.handleMovementUpload(f.b, makeWalkCustom(102, 5, 200))
	if pos := f.b.roleState.Position; pos[0] != 102 {
		t.Fatalf("击退在途的行走上报应照收: %v", pos)
	}
	f.drain()
	// 到点（载体同时到期）：只摘载体，没有停止记录。
	f.pump(533 * time.Millisecond)
	arrived := f.take(f.b)
	pvpHas(t, "到位 b", arrived, "m169(i:1,s:buf_CantMove,")
	f.take(f.a)
	f.take(f.c)
	if strings.Contains(strings.Join(arrived, " | "), "f=0xa)") {
		t.Fatalf("真人受击者的击退到点不该发停止记录: %s", strings.Join(arrived, " | "))
	}
	if pos := f.b.roleState.Position; pos[0] != 102 {
		t.Fatalf("上报过的位置以客户端为准: %v", pos)
	}
}

// 没上报过的真人受击者：服务端不替它走（官服对玩家受击者没有位移记录），位置留在原地。
func TestControlPushesPlayerWithoutReports(t *testing.T) {
	f := newPvpFixture(t)
	withHitEffects(t, `  <Property ID="zs_normal_00" Kind="push" Enabled="1" DurMS="500"/>`)
	f.jianghu(f.a)
	f.strike()
	f.drain()
	// 夹具时钟一步拨 1 秒：击退是在 strike 收尾那一刻落的，载体 500ms 后到期。
	f.pump(600 * time.Millisecond)
	f.drain()
	if pos := f.b.roleState.Position; pos[0] != 101 {
		t.Fatalf("没上报过的真人受击者服务端不替它走，应留在 101: %v", pos)
	}
}

// 被招架住的一击：缺省不受控。例外两处——种类的 IgnoreParry（击飞：招架挡得住伤害、挡不住
// 击飞）与效果行的 IgnoreParry（破架技那类）；行里写了「未招架」的照挡。伤害照挡：被招架的
// 那一击都是 m24 8。
func TestControlParriedHit(t *testing.T) {
	for _, c := range []struct {
		name, kind, flags string
		controlled        bool
	}{
		{"击晕：招架住就不受控", "stun", "", false},
		{"击退：招架住就不受控", "push", "", false},
		{"拉近：招架住就不受控", "pull", "", false},
		{"击晕写了无视招架：招架中也生效", "stun", ` IgnoreParry="1"`, true},
		{"击飞：招架挡得住伤害、挡不住击飞", "launch", "", true},
		{"击飞写了未招架：照挡", "launch", ` Unparried="1"`, false},
	} {
		f := newPvpFixture(t)
		withHitEffects(t, `  <Property ID="zs_normal_00" Kind="`+c.kind+`" Enabled="1" DurMS="3000"`+c.flags+`/>`)
		f.jianghu(f.a)
		f.b.parryMu.Lock()
		f.b.parrying = true
		f.b.parryMu.Unlock()
		_, b, _ := f.strike()
		line := strings.Join(b, " | ")
		if got := f.s.playerControlledBy(f.b, c.kind); got != c.controlled {
			t.Errorf("%s：受控 = %v\n%s", c.name, got, line)
		}
		if !strings.Contains(line, "m24(b,i:8,") {
			t.Errorf("%s：前提——这一击应是招架住的（m24 8）:\n%s", c.name, line)
		}
		switch c.kind {
		case "stun":
			if has := strings.Contains(line, "b:State=hurt_stun_2"); has != c.controlled {
				t.Errorf("%s：State 帧的有无 = %v\n%s", c.name, has, line)
			}
		case "launch":
			if has := strings.Contains(line, "m24(b,i:78,a,s:,s:,i:1,f:100000000.000)"); has != c.controlled {
				t.Errorf("%s：击飞帧的有无 = %v\n%s", c.name, has, line)
			}
		case "push":
			if has := strings.Contains(line, "m24(b,i:79,a,s:hurt_f_1_l)"); has != c.controlled {
				t.Errorf("%s：击退帧的有无 = %v\n%s", c.name, has, line)
			}
		case "pull":
			if has := strings.Contains(line, "m24(b,i:79,a,s:)"); has != c.controlled {
				t.Errorf("%s：拉近帧的有无 = %v\n%s", c.name, has, line)
			}
		default:
			if has := strings.Contains(line, "m24(b,i:78,a,"); has != c.controlled {
				t.Errorf("%s：位移帧的有无 = %v\n%s", c.name, has, line)
			}
		}
	}
}

// 受击者正在出招时被击晕：在途施放作废（CurSkillID="" → CurSkillTarget=0，收招的清法）、
// 补发 skill_break 钩子、余击不再结算。b 带脚本出范围技（判定在 1333ms）；300ms 后 a
// 出带击晕的普攻，首击（767ms）赶在 b 的判定之前落到。b 出的不是普攻：普攻带击晕的话
// b 的首击（467ms）会先把 a 打晕，a 这一招就落不下来。
func TestControlInterruptsPlayerCast(t *testing.T) {
	luaFixture(t, map[string]string{"define.lua": "TYPE_PLAYER = 2\n", "skill/test_break.lua": `require("define")
function skill_break(self, skill)
	nx_custom(self, 777, nx_string("break:" .. nx_string(nx_query_property(skill, "ConfigID"))))
end
`})
	f := newPvpFixture(t)
	withHitEffects(t, `  <Property ID="zs_normal_00" Kind="stun" Enabled="1" DurMS="3000"/>`)
	f.jianghu(f.a)
	f.jianghu(f.b)
	def, ok := f.s.skillDefinition(f.b, areaSkill)
	if !ok {
		t.Fatal("范围技定义缺席")
	}
	def.LuaScript = `skill\test_break.lua`
	frames, followUp := f.s.planSkillCast(f.b, def, skillCast{skill: def.ID, x: 101, y: 5, z: 200, orient: 0})
	if followUp == nil {
		t.Fatal("b 的施放未受理")
	}
	f.s.sendFrames(f.b, frames)
	followUp()
	f.drain()
	f.pump(300 * time.Millisecond)
	f.cast(f.a, basicAttack, f.b)
	f.drain()
	f.pump(1500 * time.Millisecond) // 过了 b 原定的判定时刻
	b := f.take(f.b)
	f.take(f.a)
	f.take(f.c)
	pvpHas(t, "b", b, "b:State=hurt_stun_2", "b:CurSkillID=", "b:CurSkillTarget=o:0/0", "m777(s:break:"+areaSkill+")")
	pvpBefore(t, "b", b, "b:State=hurt_stun_2", "b:CurSkillID=")
	// 被打断的不是锁定技：收招的清法没动 CantMove / CantParry，受控位只由载体推一次，没有补推
	//（补推只在锁定技的施放被打断时才有，见 TestControlInterruptKeepsBlockedBits）。
	joined := strings.Join(b, " | ")
	if n, p := strings.Count(joined, "b:CantMove=1"), strings.Count(joined, "b:CantParry=1"); n != 1 || p != 1 {
		t.Fatalf("非锁定技被打断：CantMove=1 应只推 1 次、CantParry=1 应只推 1 次，得到 %d / %d:\n%s", n, p, joined)
	}
	if hp, _, _ := f.hp(f.a); hp != 1000 {
		t.Fatalf("b 被打断后判定不该再结算：a 的血 = %d，应为 1000", hp)
	}
	if f.b.combat.curSkill != "" {
		t.Fatalf("b 的出招对象应已清空: %q", f.b.combat.curSkill)
	}
}

// ---- NPC 打玩家 ----

// NPC 用带击晕的招打玩家：玩家收属性位 / 槽串 / m169 与 State，出招回 9023。
func TestControlNpcSkillStunsPlayer(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "900000"})
	fullHitEffects(t)
	stun, ok := f.s.skillDefinition(f.pl, "CS_jh_xfz02")
	if !ok {
		t.Fatal("CS_jh_xfz02 定义缺席")
	}
	f.monster.spawn.Combat.Attrs["SkillID1"] = strconv.Itoa(stun.StaticData)
	f.monster.spawn.Combat.Attrs["SkillLevel1"] = "1"
	t.Setenv("NINEYIN_NPC_AI", "on")
	f.s.npcWake(f.monster, persistKey(f.pl.Conn1, f.pl.Conn2))
	f.pump(npcReactDelay) // 起手；这一招的判定在 1000ms 之后
	got := strings.Join(f.pump(1300*time.Millisecond), " | ")
	for _, part := range []string{"me:CantMove=1", "m169(i:0,s:buf_CS_jh_xfz02,me,npc,s:,s:test_monster", "me:State=hurt_stun_2"} {
		if !strings.Contains(got, part) {
			t.Fatalf("NPC 击晕玩家的帧缺 %q:\n%s", part, got)
		}
	}
	if !f.s.playerControlledBy(f.pl, "stun") {
		t.Fatalf("玩家应在受控里: %s", got)
	}
	f.take()
	f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f.target(), 101, 5, 200))
	if reply := stripRows(strings.Join(combatText(f.s, f.pl, f.monster, f.take()), " | ")); reply != "m1(i:2,s:9023)" {
		t.Fatalf("受控中出招应只回 9023: %s", reply)
	}
}

// NPC 打玩家：受控行按 NPC 这一招的等级查。原先拿受击的玩家去查——玩家没学过这一招，
// 逐级的行就一律当成 1 级。
func TestControlNpcSkillUsesNpcLevel(t *testing.T) {
	for _, c := range []struct {
		level string
		stun  bool
	}{{"1", false}, {"2", true}} {
		f := newCombatFixture(t, 1, map[string]string{"MaxLife": "900000"})
		withHitEffects(t, `  <Property ID="CS_jh_xfz02" Level="1" Kind="stun" Enabled="0" Cond="测试：1 级不晕"/>`+"\n"+
			`  <Property ID="CS_jh_xfz02" Level="2" Kind="stun" Enabled="1" DurMS="2000"/>`)
		stun, ok := f.s.skillDefinition(f.pl, "CS_jh_xfz02")
		if !ok {
			t.Fatal("CS_jh_xfz02 定义缺席")
		}
		f.monster.spawn.Combat.Attrs["SkillID1"] = strconv.Itoa(stun.StaticData)
		f.monster.spawn.Combat.Attrs["SkillLevel1"] = c.level
		t.Setenv("NINEYIN_NPC_AI", "on")
		f.s.npcWake(f.monster, persistKey(f.pl.Conn1, f.pl.Conn2))
		f.pump(npcReactDelay)
		got := strings.Join(f.pump(1300*time.Millisecond), " | ")
		if !strings.Contains(got, "m24(me,i:17,") {
			t.Fatalf("前提：NPC 的 %s 级招应打到玩家:\n%s", c.level, got)
		}
		if controlled := f.s.playerControlledBy(f.pl, "stun"); controlled != c.stun {
			t.Errorf("NPC 用 %s 级的招打玩家：击晕 = %v，应为 %v\n%s", c.level, controlled, c.stun, got)
		}
	}
}

// joinedInOrder joined 里各段按先后次序出现（ragegain_test.go 的 inOrder 是带 *testing.T 的断言版）。
func joinedInOrder(joined string, parts ...string) bool {
	at := 0
	for _, part := range parts {
		i := strings.Index(joined[at:], part)
		if i < 0 {
			return false
		}
		at += i + len(part)
	}
	return true
}

// 拉近落在 NPC 身上（产物行 CS_sl_lzs07「将目标拉至身边」）：帧与击退同形（挂载体 → c56 →
// c78 → 位移记录），位移记录写终点与运动方向——终点在攻击者身前 0.5 米、朝向转为朝着
// 攻击者；载体 850ms 到期只摘载体，滞空 1 秒 + 200ms 到点（客户端没上报）落停并发一条停止记录。
// 站得远的也是拉到这同一个落点
// （按「离攻击者多远」算，不是「挪 0.5 米」）；已经贴进 0.5 米的穿过攻击者停到另一侧。
func TestControlPullsNpc(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "900000"})
	fullHitEffects(t)
	got := strings.Join(hitOne(t, f, "CS_sl_lzs07", 1, 1), " | ")
	pull := []string{"me:MaxHits=1", "m169(i:0,s:buf_control_02,npc,me,s:test_monster", "m24(npc,i:56)",
		"m24(npc,i:78,me,s:,s:,i:1,f:100000000.000)",
		"alldest(npc,100.500,5.000,200.000,o=-1.571,spd=2.0,m2=4.0,m3=8.0,f=0x2602)", "m205(me,s:CS_sl_lzs07,npc)"}
	if !joinedInOrder(got, pull...) {
		t.Fatalf("拉近帧序不符:\n got: %s\nwant: %s", got, strings.Join(pull, " | "))
	}
	if !f.s.npcControlled(f.monster, "pull") || npcStateShown(f.monster) != "" {
		t.Fatalf("拉近应挂载体、不推 State: 受控=%v State=%q", f.s.npcControlled(f.monster, "pull"), npcStateShown(f.monster))
	}
	if props := f.monster.combatProps(); props["CantMove"] != 1 || props["CantUseSkill"] != 0 {
		t.Fatalf("拉近只置 CantMove（载体自身没有属性行，由引擎补）: CantMove=%v CantUseSkill=%v", props["CantMove"], props["CantUseSkill"])
	}
	if pos := f.npcPos(); pos != [4]float64{101, 5, 200, 0} {
		t.Fatalf("拉近在途时服务端位置不应变: %v", pos)
	}
	// 载体 850ms 到期只摘载体（记录带 4 / 8，滞空 1 秒，弧线还在半空）；再 350ms 才落定，发一条停止记录。
	if end := strings.Join(f.pump(850*time.Millisecond), " | "); end !=
		"m169(i:1,s:buf_control_02,npc,me,s:test_monster,s:,i:T64,i:0)" {
		t.Fatalf("拉近载体到期只摘载体、不落定: %s", end)
	}
	if settle := strings.Join(f.pump(350*time.Millisecond), " | "); settle != stopRecord(100.5, 5, 200, -1.571, 4, 8) {
		t.Fatalf("拉近到位记录不符（一条停止记录）: %s", settle)
	}
	if pos := f.npcPos(); pos[0] < 100.499 || pos[0] > 100.501 || pos[2] != 200 || pos[3] < -1.572 || pos[3] > -1.57 {
		t.Fatalf("拉近后服务端位置应在攻击者身前 0.5 米、朝着攻击者: %v", pos)
	}

	// 直接调落控入口（命中管线有射程）：站得远（108 米外）、原本朝别处——同一个落点；贴在
	// 攻击者身上 0.3 米（女号包 798.851 的两个贴身目标）——照挪 0.5 米，穿过攻击者停到另一侧。
	pullOne := func(start [4]float64) string {
		f.monster.mu.Lock()
		f.monster.pos = start
		f.monster.mu.Unlock()
		f.take()
		sink := f.s.sinkFor(f.pl)
		sink.subject(f.monster)
		f.s.applyHitControl(sink, npcVictim(f.monster), f.s.controlAt("CS_sl_lzs07", 1, hitBeat{1, 1}, f.pl), playerHandle(f.pl), f.pl,
			f.pl.roleState.Position, playerValue(f.pl), hitBeat{1, 1}, false)
		sink.flush()
		got := strings.Join(combatText(f.s, f.pl, f.monster, f.take()), " | ")
		f.pump(1200 * time.Millisecond)
		f.take()
		return got
	}
	for start, dest := range map[[4]float64][4]float64{
		{108, 5, 200, 0.7}: {100.5, 5, 200, -1.571},
		{100.3, 5, 200, 0}: {99.8, 5, 200, -1.571},
	} {
		record := fmt.Sprintf("alldest(npc,%.3f,5.000,200.000,o=-1.571,spd=2.0,m2=4.0,m3=8.0,f=0x2602)", dest[0])
		if got := pullOne(start); !strings.Contains(got, record) {
			t.Fatalf("从 %v 拉近的位移记录应写终点 %v: %s", start, dest, got)
		}
		if pos := f.npcPos(); math.Abs(pos[0]-dest[0]) > 0.001 || pos[2] != dest[2] || pos[3] < -1.572 || pos[3] > -1.57 {
			t.Fatalf("从 %v 拉近后服务端位置应在 %v、朝着攻击者: %v", start, dest, pos)
		}
	}
}

// 拉近落在真人身上（2026-12-14 审查订正）：c56 → c79[受击者, 79, 攻击者, ""] 给本人、攻方与对端，
// 没有位移记录（官服群战包 1021.081：CS_by_xhmdl04「可将其拉近自身」打真人受击者，m18 hurt_half →
// c56 → c79 动作空 → m24 40）；服务端不替真人走，位移期间的上报照收，到点没有停止记录、位置留在
// 上报过的地方。早先对真人是 c78 ＋ 位移记录、由服务端替它走到攻方身前。
func TestControlPullsPlayer(t *testing.T) {
	f := newPvpFixture(t)
	// 时长写明 850（＝位移时长；不写取载体 buf_control_02 自带的生命期）。
	withHitEffects(t, `  <Property ID="zs_normal_00" Kind="pull" Enabled="1" DurMS="850"/>`)
	f.jianghu(f.a)
	f.cast(f.a, basicAttack, f.b)
	f.drain()
	f.pump(467 * time.Millisecond)
	pull := "m24(b,i:56) | m24(b,i:79,a,s:)"
	for name, line := range map[string][]string{"b": f.take(f.b), "a": f.take(f.a), "c": f.take(f.c)} {
		pvpHas(t, "拉近 "+name, line, pull)
		if strings.Contains(strings.Join(line, " | "), "alldest(b,") {
			t.Fatalf("真人受击者的拉近不该有位移记录（%s 线）:\n%s", name, strings.Join(line, " | "))
		}
	}
	if f.s.playerControlled(f.b) == 0 || f.s.playerRooted(f.b) {
		t.Fatal("拉近在身：有受控、但不是定身")
	}
	// 客户端自驱的位移上报：照收。
	f.s.handleMovementUpload(f.b, makeWalkCustom(100.6, 5, 200))
	if pos := f.b.roleState.Position; math.Abs(pos[0]-100.6) > 0.001 {
		t.Fatalf("拉近在途的行走上报应照收: %v", pos)
	}
	f.drain()
	// 到点（载体同时到期）：只摘载体，没有停止记录，位置留在上报过的地方。
	f.pump(900 * time.Millisecond)
	arrived := f.take(f.b)
	pvpHas(t, "到位 b", arrived, "m169(i:1,s:buf_control_02,")
	f.take(f.a)
	f.take(f.c)
	if strings.Contains(strings.Join(arrived, " | "), "f=0xa)") {
		t.Fatalf("真人受击者的拉近到点不该发停止记录: %s", strings.Join(arrived, " | "))
	}
	if pos := f.b.roleState.Position; math.Abs(pos[0]-100.6) > 0.001 {
		t.Fatalf("上报过的位置以客户端为准: %v", pos)
	}
}

// 没上报过的真人受击者被拉近：服务端同样不替它走（官服对玩家受击者没有位移记录），位置留在原地。
func TestControlPullsPlayerWithoutReports(t *testing.T) {
	f := newPvpFixture(t)
	withHitEffects(t, `  <Property ID="zs_normal_00" Kind="pull" Enabled="1" DurMS="850"/>`)
	f.jianghu(f.a)
	f.strike()
	f.drain()
	// 夹具时钟一步拨 1 秒：拉近是在 strike 收尾那一刻落的，载体 850ms 后到期。
	f.pump(950 * time.Millisecond)
	f.drain()
	if pos := f.b.roleState.Position; pos[0] != 101 {
		t.Fatalf("没上报过的真人受击者服务端不替它走，应留在 101: %v", pos)
	}
}

// 客户端上报受控位移里 NPC 的落点（C2S m914 带对象句柄，女号包 758.179 → 758.248）：服务端
// 收下它的位置、回停止记录对（两条朝向都折到 [0, 2π)），本人的位置不动；之后到点不再落
// 服务端算的终点。一段位移只认头一次上报；落点离起点太远的不认，位移结束（到点后 1.5
// 秒）再报不认，死了不认；句柄是本人的仍是本人的位置，对不上任何 NPC 的什么都不动。
func TestControlAdoptsNpcKnockUpload(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "900000"})
	fullHitEffects(t)
	hitOne(t, f, "CS_jh_dldm07", 1, 1) // 击退：101 → 104，到点 1200ms（滞空 1 秒 + 200ms）
	id, owner := f.monster.spawn.ObjectID, f.monster.spawn.OwnerID
	me := f.pl.roleState.Position
	near := func(pos, want [4]float64) bool {
		for i := range pos {
			if math.Abs(pos[i]-want[i]) > 0.001 {
				return false
			}
		}
		return true
	}

	// 离起点超过这一段的长度再加 3 米：不认。
	f.s.handleZhaoshiEnd(f.pl, objectPositionUpload(120, 5, 200, 0.3, 2, id, owner))
	if pos := f.npcPos(); pos != [4]float64{101, 5, 200, 0} || len(f.take()) != 0 {
		t.Fatalf("离起点太远的落点不该认: %v %v", pos, f.take())
	}
	// 对不上任何在打的 NPC 的句柄：什么都不动；对象号对得上、归属号对不上的一样。
	for _, handle := range [][2]uint32{{0x0E00FFFF, 7}, {id, owner ^ 0x55}} {
		f.s.handleZhaoshiEnd(f.pl, objectPositionUpload(103, 5, 200, 0, 2, handle[0], handle[1]))
		if pos := f.pl.roleState.Position; pos != me || len(f.take()) != 0 {
			t.Fatalf("对不上 NPC 的句柄 %08x/%08x 不该动任何位置: %v %v", handle[0], handle[1], pos, f.take())
		}
	}
	// 位移里的落点：客户端演到 103.2（不是服务端算的 104），朝向上报的是负值（女号包
	// 738.481：上报 −1.395、回的两条都是 4.89）。
	adopted := [4]float64{103.2, 5, 200.5, -1.2}
	f.s.handleZhaoshiEnd(f.pl, objectPositionUpload(103.2, 5, 200.5, -1.2, 2, id, owner))
	want := "alldest(npc,103.200,5.000,200.500,o=5.083,spd=0.0,m2=4.0,m3=8.0,f=0xa) | " +
		"alldest(npc,103.200,5.000,200.500,o=5.083,spd=0.0,m2=4.0,m3=8.0,f=0x600)"
	if got := strings.Join(combatText(f.s, f.pl, f.monster, f.take()), " | "); got != want {
		t.Fatalf("认下的落点应回停止记录对（两条朝向都折到 [0,2π)，标志 0xa / 0x600）:\n got: %s\nwant: %s", got, want)
	}
	if pos := f.npcPos(); !near(pos, adopted) {
		t.Fatalf("服务端位置应是客户端演到的落点: %v", pos)
	}
	if pos := f.pl.roleState.Position; pos != me {
		t.Fatalf("带 NPC 句柄的上报不是本人走了，本人位置不该动: %v", pos)
	}
	// 到点（1200ms；中途 500ms 载体到期只摘载体）：不落服务端算的 104、不发记录，位置留在认下的落点。
	settle := strings.Join(f.pump(1250*time.Millisecond), " | ")
	if settle != "m169(i:1,s:buf_CantMove,npc,me,s:test_monster,s:,i:T64,i:0)" || !near(f.npcPos(), adopted) {
		t.Fatalf("认过落点之后到点不该再落终点: %v %s", f.npcPos(), settle)
	}
	// 同一段位移里的第二次上报：不认、不回（女号包 738.115 震开之后，头一次上报回了停止
	// 记录对，第二次——真正的震开落点——没有回）。
	f.s.handleZhaoshiEnd(f.pl, objectPositionUpload(103.9, 5, 201, 0.4, 2, id, owner))
	if pos := f.npcPos(); !near(pos, adopted) || len(f.take()) != 0 {
		t.Fatalf("同一段位移认过落点之后的上报不该再认: %v %v", pos, f.take())
	}
	// 新的一段位移（认过落点之后下一段从认下的位置算起）一直没上报、过了认领期（到点后
	// 1.5 秒）：再报不认。
	wantDest, wmx, wmz := knockDest(me, adopted, hiteffect.Move{Kind: hiteffect.MovePush, Dist: 3})
	wantRecord := fmt.Sprintf("alldest(npc,%.3f,5.000,%.3f,o=%.3f,spd=2.0,m2=4.0,m3=8.0,f=0x2602)",
		wantDest[0], wantDest[2], math.Atan2(wmx, wmz))
	if got := strings.Join(hitOne(t, f, "CS_jh_dldm07", 1, 1), " | "); !strings.Contains(got, wantRecord) {
		t.Fatalf("下一段击退应从认下的落点 %v 算起（记录 %s）:\n%s", adopted, wantRecord, got)
	}
	f.pump(2800 * time.Millisecond) // 到点 1200ms + 认领期 1500ms 已过
	f.take()
	settled := f.npcPos()
	f.s.handleZhaoshiEnd(f.pl, objectPositionUpload(104, 5, 200, 0, 2, id, owner))
	if pos := f.npcPos(); !near(pos, settled) || len(f.take()) != 0 {
		t.Fatalf("认领期过了的上报不该认: %v %v", pos, f.take())
	}
	// 句柄是本人的：仍是本人的位置。
	self := f.pl.wireIdent().orFixed()
	f.s.handleZhaoshiEnd(f.pl, objectPositionUpload(float32(me[0]+1), float32(me[1]), float32(me[2]), float32(me[3]), 12, self.objectID, self.ownerID))
	if pos := f.pl.roleState.Position; pos[0] != me[0]+1 {
		t.Fatalf("本人句柄的上报应收编本人的位置: %v", pos)
	}
}

// 位移在途 NPC 死了：之后到的落点上报不认（位置、帧都不动），到点也不落终点。
func TestControlDeadNpcIgnoresKnockUpload(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "900000"})
	fullHitEffects(t)
	hitOne(t, f, "CS_jh_dldm07", 1, 1)
	f.take()
	f.monster.mu.Lock()
	f.monster.dead = true
	f.monster.mu.Unlock()
	if f.s.knockAdopted(f.monster, [4]float64{103.2, 5, 200.5, 0.4}) {
		t.Fatal("死了的 NPC 不该认落点")
	}
	if pos := f.npcPos(); pos != [4]float64{101, 5, 200, 0} || len(f.take()) != 0 {
		t.Fatalf("死了的 NPC 不该认落点: %v %v", pos, f.take())
	}
	if settle := strings.Join(f.pump(600*time.Millisecond), " | "); strings.Contains(settle, "alldest(") {
		t.Fatalf("死了的 NPC 到点不该发停止记录: %s", settle)
	}
}

// 命中硬直 buff 只在首击挂（女号包 737.115 / 738.115、群战包 6.0 / 7.0 秒那两拍没有再挂 buf_CS_wd_tjq08）：行的拍号
// 写 all、带 HitBuff 的，第 2 击起不再挂——订正表里一拍一行时第 2、3 拍的行本来就没写 HitBuff，
// 这里用 all 的行直接走到引擎的那一处判断。
func TestControlHitBuffOnlyFirstBeat(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "900000"})
	withHitEffects(t, `  <Property ID="CS_wd_tjq02" Kind="stun" Enabled="1" Beat="all" DurMS="4000" HitBuff="buf_CS_wd_tjq08" HitBuffMS="3000"/>`)
	control := f.s.controlAt("CS_wd_tjq02", 1, hitBeat{1, 2}, f.pl)
	sink := f.s.sinkFor(f.pl)
	sink.subject(f.monster)
	for _, beat := range []int{1, 2} {
		f.s.applyHitControl(sink, npcVictim(f.monster), control, playerHandle(f.pl), f.pl,
			f.pl.roleState.Position, playerValue(f.pl), hitBeat{beat, 2}, false)
		sink.flush()
		got := strings.Join(combatText(f.s, f.pl, f.monster, f.take()), " | ")
		if want := 2 - beat; strings.Count(got, "s:buf_CS_wd_tjq08") != want { // 首击 1 次、第 2 击 0 次
			t.Fatalf("第 %d 击的命中硬直 buff 挂载次数应为 %d:\n%s", beat, want, got)
		}
	}
}

// 受击的玩家正在出锁定技时被击晕：收招的清法把锁定技自己置的 CantMove / CantParry 清回 0，
// 受控仍封着的位紧跟其后补回 1（原先清掉就不管了——客户端成了「晕着却能走能招架」）；
// 受控到期时随载体一起放开。
func TestControlInterruptKeepsBlockedBits(t *testing.T) {
	f := newPvpFixture(t)
	withHitEffects(t, `  <Property ID="zs_normal_00" Kind="stun" Enabled="1" DurMS="3000"/>`)
	def, ok := f.s.skillDefinition(f.b, areaSkill)
	if !ok {
		t.Fatal("范围技定义缺席")
	}
	vst := &f.b.combat
	vst.mu.Lock()
	f.s.ensureLiveLocked(vst, f.b)
	vst.curSkill, vst.locked, vst.castSeq = def.ID, true, vst.castSeq+1
	vst.mu.Unlock()
	sink := f.s.sinkFor(f.a)
	f.s.applyHitControl(sink, playerVictim(f.b), f.s.controlAt(basicAttack, 1, hitBeat{1, 2}, f.a), playerHandle(f.a), f.a,
		f.a.roleState.Position, sink.playerObject(), hitBeat{1, 2}, false)
	sink.flush()
	line := strings.Join(f.take(f.b), " | ")
	if !strings.Contains(line, "b:CurSkillID=") || !strings.Contains(line, "b:CantMove=0") || !strings.Contains(line, "b:CantParry=0") {
		t.Fatalf("前提：锁定技的施放被打断应清 CurSkillID 并把 CantMove / CantParry 清回 0:\n%s", line)
	}
	for _, prop := range []string{"b:CantMove=", "b:CantParry="} {
		if tail := line[strings.LastIndex(line, prop):]; !strings.HasPrefix(tail, prop+"1") {
			t.Errorf("受控仍封着的位应在收招清法之后补回 1（%s 最后一次是 %q）:\n%s", prop, tail[:len(prop)+1], line)
		}
	}
	// 到期：随载体一起放开。
	f.drain()
	f.pump(3100 * time.Millisecond)
	end := strings.Join(f.take(f.b), " | ")
	for _, prop := range []string{"b:CantMove=", "b:CantParry="} {
		if tail := end[strings.LastIndex(end, prop):]; !strings.HasPrefix(tail, prop+"0") {
			t.Errorf("受控到期应放开（%s 最后一次是 %q）:\n%s", prop, tail[:len(prop)+1], end)
		}
	}
}

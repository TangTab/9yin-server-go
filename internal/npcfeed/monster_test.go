package npcfeed

// monster_test.go 怪物族摆放：刷新器无摆点行展开、刷新时间解析、目录合成
// （闸门 / 怪接在其余 NPC 之后 / 摆放层覆盖 / 主动被动）、NotPositive 不进
// 0x0D 头行块；另有一条 born03 真档统计与一条引导场景（任务触发怪全被闸）。

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestExpandRandomPlacement(t *testing.T) {
	row := func(extra map[string]string) Placement {
		attrs := map[string]string{"File": "attacknpc_creator.xml", "id": "MOB", "No": "C1:1", "CreatorNo": "C1",
			"Random": "1", "x": "100", "y": "5", "z": "200", "radius": "10", "amount": "3", "refreshtime": "30000"}
		for k, v := range extra {
			if v == "" {
				delete(attrs, k)
			} else {
				attrs[k] = v
			}
		}
		return Placement{ID: "MOB", File: attrs["File"], X: 100, Y: 5, Z: 200, Attrs: attrs}
	}

	// 静态项与已摆点行（No=组:项:序）原样返回。
	for name, p := range map[string]Placement{
		"static":   row(map[string]string{"Random": "", "No": "F1"}),
		"authored": row(map[string]string{"No": "C1:1:2", "amount": "0", "x": "101", "z": "201"}),
	} {
		if got := expandRandomPlacement(p); len(got) != 1 || got[0].X != p.X || got[0].Z != p.Z {
			t.Errorf("%s 行应原样返回，得 %+v", name, got)
		}
	}

	// 无摆点行按 amount 展开：坐标在 radius 圆内、y 不变、No=组:项:序、两次相同。
	got := expandRandomPlacement(row(nil))
	if len(got) != 3 {
		t.Fatalf("展开条数 = %d，应为 3", len(got))
	}
	for k, p := range got {
		if d := math.Hypot(p.X-100, p.Z-200); d > 10+1e-9 {
			t.Errorf("第 %d 只离中心 %.3f，超出 radius", k+1, d)
		}
		if p.Y != 5 {
			t.Errorf("第 %d 只 y = %v，应取刷新器的 y", k+1, p.Y)
		}
		if want := "C1:1:" + string(rune('0'+k+1)); p.Attrs["No"] != want {
			t.Errorf("第 %d 只 No = %q，应为 %q", k+1, p.Attrs["No"], want)
		}
		if p.AY < 0 || p.AY >= 2*math.Pi {
			t.Errorf("第 %d 只朝向 %v 不在 [0, 2π)", k+1, p.AY)
		}
	}
	again := expandRandomPlacement(row(nil))
	for k := range got {
		if got[k].X != again[k].X || got[k].Z != again[k].Z || got[k].AY != again[k].AY {
			t.Fatalf("落点不确定：第 %d 只两次展开不同", k+1)
		}
	}
	// 落点不全在中心（radius=10 时三只挤在同一点的概率可忽略）。
	if got[0].X == got[1].X && got[0].Z == got[1].Z {
		t.Error("多只的落点应有区分")
	}

	// amount=0 不出场；越界值钳到上限；radius=0 / 负值落在中心；单项沿用项自带的 ay。
	if n := len(expandRandomPlacement(row(map[string]string{"amount": "0"}))); n != 0 {
		t.Errorf("amount=0 展开出 %d 条，应为 0", n)
	}
	if n := len(expandRandomPlacement(row(map[string]string{"amount": "1000"}))); n != randomAmountMax {
		t.Errorf("amount=1000 展开出 %d 条，应钳到 %d", n, randomAmountMax)
	}
	one := expandRandomPlacement(row(map[string]string{"amount": "1", "radius": "0", "ay": "1.5"}))
	if len(one) != 1 || one[0].X != 100 || one[0].Z != 200 || one[0].AY != 1.5 {
		t.Errorf("单项 radius=0 应落在中心并沿用 ay，得 %+v", one)
	}
	if one := expandRandomPlacement(row(map[string]string{"amount": "1", "radius": "-5"})); len(one) != 1 || one[0].X != 100 {
		t.Errorf("负 radius 应落在中心，得 %+v", one)
	}
}

func TestRefreshDelayParse(t *testing.T) {
	cases := map[string]time.Duration{
		"30000.0": 30 * time.Second, "30000": 30 * time.Second, "120000": 120 * time.Second,
		"3600000": time.Hour, "5": 5 * time.Second, "60": time.Second * 60, "999": 999 * time.Second,
		"-1": 0, "-1.0": 0, "0": 0, "": 0, "abc": 0, "99999999999": refreshMax,
	}
	for raw, want := range cases {
		if got := refreshDelay(map[string]string{"RefreshTime": raw}); got != want {
			t.Errorf("RefreshTime %q = %v，应为 %v", raw, got, want)
		}
	}
	// 刷新器项用小写 refreshtime；两键都有时静态项的大写键优先。
	if got := refreshDelay(map[string]string{"refreshtime": "30000"}); got != 30*time.Second {
		t.Errorf("refreshtime=30000 → %v，应为 30s", got)
	}
	if got := refreshDelay(map[string]string{"refreshtime": "5", "RefreshTime": "60"}); got != time.Minute {
		t.Errorf("RefreshTime=60 refreshtime=5 → %v，应为 60s", got)
	}
}

// TestAggressiveOf NotPositive 极性：客户端脚本 old_form_main_select.lua
// 0 → 红名、1 → 黄名，所以 0 是主动怪；空值按 0（全树摆放层给空值模板填值
// 时 6488:351 / 1640:2 填的是 0）。摆放行自带的值盖过模板。
func TestAggressiveOf(t *testing.T) {
	cases := []struct {
		placement, template map[string]string
		want                bool
		why                 string
	}{
		{nil, map[string]string{"NotPositive": "0"}, true, "模板 0 = 主动（客户端红名）"},
		{nil, map[string]string{"NotPositive": "1"}, false, "模板 1 = 被动（客户端黄名）"},
		{nil, map[string]string{"NotPositive": ""}, true, "模板空值按 0"},
		{nil, map[string]string{}, true, "模板没这列同空值"},
		{map[string]string{"NotPositive": "1"}, map[string]string{"NotPositive": "0"}, false, "摆放行 1 盖过模板 0"},
		{map[string]string{"NotPositive": "0"}, map[string]string{"NotPositive": "1"}, true, "摆放行 0 盖过模板 1"},
		{map[string]string{"NotPositive": ""}, map[string]string{"NotPositive": "1"}, false, "摆放行空值看模板"},
		{map[string]string{"NotPositive": " 0 "}, map[string]string{"NotPositive": "1"}, true, "摆放行带空白"},
		{map[string]string{"NotPositive": "2"}, map[string]string{"NotPositive": "0"}, false, "不认识的取值按被动"},
	}
	for _, c := range cases {
		if got := aggressiveOf(c.placement, c.template); got != c.want {
			t.Errorf("aggressiveOf(摆放 %v, 模板 %v)（%s）= %t，应为 %t", c.placement, c.template, c.why, got, c.want)
		}
	}
}

func TestAggroRadiusAndCorpseKeep(t *testing.T) {
	cases := []struct {
		spawn Spawn
		want  float64
	}{
		{Spawn{Monster: true, Aggressive: true, Wake: 5}, 5},
		{Spawn{Monster: true, Aggressive: false, Wake: 5}, 0}, // 被动怪不主动
		{Spawn{Monster: true, Aggressive: true}, 0},           // 没给警戒范围
		{Spawn{Aggressive: true, Wake: 5}, 0},                 // 非怪物族不走这条路
	}
	for _, c := range cases {
		if got := c.spawn.AggroRadius(); got != c.want {
			t.Errorf("AggroRadius(%+v) = %v，应为 %v", c.spawn, got, c.want)
		}
	}
	tpl := map[string]string{"DestroyTime1": "10"}
	if got := (Spawn{Monster: true, Template: tpl}).CorpseKeepDelay(); got != 10*time.Second {
		t.Errorf("尸体停留 = %v，应为 10s", got)
	}
	for _, s := range []Spawn{
		{Template: tpl}, // 非怪物族：沿用缺省
		{Monster: true}, // 没给
		{Monster: true, Template: map[string]string{"DestroyTime1": "-3"}},
		{Monster: true, Template: map[string]string{"DestroyTime1": "x"}},
	} {
		if got := s.CorpseKeepDelay(); got != 0 {
			t.Errorf("尸体停留 %+v = %v，应为 0（用缺省）", s, got)
		}
	}
	tplLoot := map[string]string{"DestroyTime2": "60"}
	if got := (Spawn{Monster: true, Template: tplLoot}).CorpseLootKeepDelay(); got != 60*time.Second {
		t.Errorf("掉落尸体停留 = %v，应为 60s", got)
	}
	for _, s := range []Spawn{
		{Template: tplLoot},
		{Monster: true},
		{Monster: true, Template: map[string]string{"DestroyTime2": "0"}},
		{Monster: true, Template: map[string]string{"DestroyTime2": "9999"}},
	} {
		if got := s.CorpseLootKeepDelay(); got != 0 {
			t.Errorf("掉落尸体停留 %+v = %v，应为 0（用缺省）", s, got)
		}
	}
}

// writeMonsterRoot 假数据根（XML 产物方言：每场景单档 npc_creator.xml，行带
// File 溯源）：一条功能 NPC + 怪物族各行。NotPositive 极性按客户端脚本
// （0 主动 / 1 被动）：
//
//	attacknpc.xml          静态怪 M1：模板 AGG（0）被摆放行盖成 1 → 被动、30s
//	                       刷新、带摆放武器；被闸的活动态装饰（CommonNpc +
//	                       SubSceneNo）、EventNpc
//	attacknpc_creator.xml  刷新器 C1：无摆点 amount=1（模板 PASSIVE=1，摆放行
//	                       盖成 0 → 主动）；已摆点 1 只（摆放没给，看模板 0 →
//	                       主动）；刷新器 C2 带 TaskSubId（任务触发，整组被闸）
func writeMonsterRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write := func(rel, content string) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("ini/Npc/NpcConfig/tpl.xml", `<?xml version="1.0" encoding="utf-8"?>
<Root><Object>
  <Property ID="SHOP" Resource="npc/shop" script="CommonNpc"/>
  <Property ID="AGG" Resource="npc/agg" script="AttackNpc" NotPositive="0" DestroyTime1="10" WeaponMode="hand1_1" FightID="1"/>
  <Property ID="PASSIVE" Resource="npc/passive" script="AttackNpc" NotPositive="1" FightID="1"/>
  <Property ID="DECOR" Resource="npc/decor" script="CommonNpc" NotPositive="1" CantBeAttack="1"/>
  <Property ID="EVT" Resource="npc/evt" script="EventNpc"/>
</Object></Root>`)
	write("ini/Npc/NpcTemplate.xml", `<Root><Object>
  <Property ID="1" MaxLife="500" Level="5"/>
</Object></Root>`)
	write("ini/Scene/born09_test/npc_creator.xml", `<Root><Object>
  <Property File="attacknpc.xml" No="M1" id="AGG" x="10" y="1" z="10" ay="0" RefreshTime="30000.0" WakeupRange="5.0" ChaseRange="30.0" NotPositive="1" WeaponMode="blade2_1" WeaponName="w_sword"/>
  <Property File="attacknpc.xml" No="M2" id="DECOR" x="11" y="1" z="10" ay="0" RefreshTime="-1.0" NotPositive="1" SubSceneNo="8000"/>
  <Property File="attacknpc.xml" No="M3" id="EVT" x="12" y="1" z="10" ay="0" RefreshTime="-1.0" NotPositive="0"/>
  <Property File="attacknpc_creator.xml" No="C1:1" CreatorNo="C1" Random="1" x="100" y="2" z="100" radius="10" WakeupRange="6.0" ChaseRange="25.0" PatrolRange="0.0" id="PASSIVE" amount="1" refreshtime="30000" ay="1" NotPositive="0"/>
  <Property File="attacknpc_creator.xml" No="C1:2:1" CreatorNo="C1" Random="1" x="101" z="101" ay="2" y="2" radius="10" WakeupRange="6.0" ChaseRange="25.0" id="AGG" amount="1" refreshtime="30000"/>
  <Property File="attacknpc_creator.xml" No="C2:1" CreatorNo="C2" Random="1" x="200" y="2" z="200" radius="5" WakeupRange="6.0" ChaseRange="25.0" TaskSubId="519" TaskSubType="1" SubSceneNo="8000" id="AGG" amount="2" refreshtime="10000"/>
  <Property File="commonnpc.xml" No="S1" id="SHOP" x="0" y="0" z="0" ay="0"/>
</Object></Root>`)
	write("ini/Scene/born09_guide/npc_creator.xml", `<Root><Object>
  <Property File="attacknpc_creator.xml" No="G1:1" CreatorNo="G1" Random="1" x="1" y="0" z="1" radius="5" WakeupRange="5.0" ChaseRange="5.0" TaskSubId="523" TaskSubType="1" SubSceneNo="8000" id="AGG" amount="1" refreshtime="10000"/>
</Object></Root>`)
	return root
}

func TestMonsterCatalogSynthetic(t *testing.T) {
	root := writeMonsterRoot(t)
	t.Setenv("NINEYIN_DATA_ROOT", root)
	t.Setenv("NINEYIN_DATA_SOURCE", "xml")
	ResetStore()
	t.Cleanup(ResetStore)

	spawns, stats, alloc, err := BuildCatalogDirScene(root, "born09_test", 9)
	if err != nil {
		t.Fatalf("BuildCatalogDirScene: %v", err)
	}
	// 功能 NPC 排头（对象号不变），怪接在后面按 5 个序号单位续分。任务触发的
	// 刷新器（C2）在展开前就整组丢掉，不进摆放计数。
	if len(spawns) != 1+3 || stats.Monsters != 3 || stats.Resolved != 4 || stats.Skipped != 2 || stats.Placements != 6 {
		t.Fatalf("目录 = %d 条 stats=%+v，应为 4 条（怪 3、闸拦 2：活动态装饰 / EventNpc；任务触发刷新器不计）", len(spawns), stats)
	}
	if s := spawns[0]; s.Monster || s.ConfigID != "SHOP" || s.ObjectID != SceneObjectIDAt(9, 2) {
		t.Fatalf("首条应为功能 NPC 且对象号不变，得 %+v", s)
	}
	for i, s := range spawns[1:] {
		if !s.Monster || !IsMonsterFile(s.File) {
			t.Errorf("条 %d (%s) 应为怪物族", i+1, s.ConfigID)
		}
		if want := SceneObjectIDAt(9, 2+5*(i+1)); s.ObjectID != want {
			t.Errorf("条 %d 对象号 = %X，应为 %X（接在功能 NPC 之后续分）", i+1, s.ObjectID, want)
		}
	}
	if next, _, _ := alloc.Alloc(1); next != SceneObjectIDAt(9, 2+5*4) {
		t.Errorf("分配器续分起点 = %X，应为 %X", next, SceneObjectIDAt(9, 22))
	}

	// 静态怪：模板 0 被摆放行盖成 1 → 被动（警戒 5 / 追击 30 照收，只是不主动）；
	// 30s 刷新；摆放武器盖过模板；尸体停留取模板 DestroyTime1。
	overridden := spawns[1]
	if overridden.ConfigID != "AGG" || overridden.Aggressive || overridden.Wake != 5 || overridden.Chase != 30 || overridden.Refresh != 30*time.Second {
		t.Errorf("静态被动怪字段异常: %+v", overridden)
	}
	if overridden.Template["WeaponMode"] != "blade2_1" || overridden.Template["WeaponName"] != "w_sword" {
		t.Errorf("摆放层武器未盖过模板层: %v", overridden.Template)
	}
	if overridden.Template["Resource"] != "npc/agg" || overridden.Combat == nil || overridden.Combat.Int("MaxLife") != 500 {
		t.Errorf("模板 / 战斗层被覆盖弄丢: %+v", overridden)
	}
	if overridden.CorpseKeepDelay() != 10*time.Second {
		t.Errorf("尸体停留 = %v，应为 10s", overridden.CorpseKeepDelay())
	}
	// 模板缓存不被摆放层污染。
	templates, _, _ := LoadStore(root)
	if templates["AGG"].Attrs["WeaponMode"] != "hand1_1" {
		t.Fatalf("模板缓存被摆放层改写: %v", templates["AGG"].Attrs)
	}

	// 刷新器 C1：无摆点项 amount=1 落在圆内，模板 1 被摆放行盖成 0 → 主动；已摆点
	// 那只摆放没给，看模板 0 → 主动。范围都取刷新器的。
	flipped, authored := spawns[2], spawns[3]
	if !flipped.Aggressive || flipped.ConfigID != "PASSIVE" || math.Hypot(float64(flipped.X)-100, float64(flipped.Z)-100) > 10 {
		t.Errorf("无摆点主动怪异常: %+v", flipped)
	}
	if !authored.Aggressive || authored.X != 101 || authored.Z != 101 || authored.Wake != 6 || authored.Chase != 25 {
		t.Errorf("已摆点主动怪异常: aggressive=%v pos=(%v,%v) wake=%v chase=%v",
			authored.Aggressive, authored.X, authored.Z, authored.Wake, authored.Chase)
	}
	if flipped.AggroRadius() != 6 || authored.AggroRadius() != 6 || overridden.AggroRadius() != 0 {
		t.Errorf("索敌半径异常: flipped=%v authored=%v overridden=%v", flipped.AggroRadius(), authored.AggroRadius(), overridden.AggroRadius())
	}

	// 引导场景：刷新器全带 TaskSubId（任务触发）→ 一只不进。
	guide, gstats, _, err := BuildCatalogDirScene(root, "born09_guide", 0x35)
	if err != nil {
		t.Fatalf("引导场景: %v", err)
	}
	if len(guide) != 0 {
		t.Fatalf("引导场景任务触发怪应全被闸: %d 条 stats=%+v", len(guide), gstats)
	}
}

func TestOrderedPropertiesSkipsNotPositive(t *testing.T) {
	s := Spawn{ObjectID: 1, OwnerID: 1, Template: map[string]string{
		"NotPositive": "1", "CantBeAttack": "0", "Resource": "npc/x", "WeaponMode": "hand1_1",
	}}
	var names []string
	for _, p := range s.OrderedProperties() {
		names = append(names, p.Name)
	}
	if strings.Contains(strings.Join(names, ","), "NotPositive") {
		t.Errorf("NotPositive 不应进 0x0D 头行块: %v", names)
	}
	for _, want := range []string{"CantBeAttack", "WeaponMode"} {
		if !strings.Contains(strings.Join(names, ","), want) {
			t.Errorf("其余模板列应照常进头行块，缺 %s: %v", want, names)
		}
	}
}

// TestBuildCatalogBorn03Monsters born03 真档：怪物族进目录、接在功能 NPC
// 之后、续分不撞号；有主动怪、有 30s 刷新的怪（野外常态值）。
func TestBuildCatalogBorn03Monsters(t *testing.T) {
	root := testRoot(t)
	spawns, stats, err := BuildCatalog(root, "born03")
	if err != nil {
		t.Fatalf("BuildCatalog: %v", err)
	}
	if stats.Monsters == 0 {
		t.Fatal("born03 没有怪物族进目录（白名单 / 摆放假档？）")
	}
	seen := map[uint32]bool{}
	monsters, aggressive, refresh30 := 0, 0, 0
	chests, gathers := 0, 0
	firstMonster, firstChest, firstGather := -1, -1, -1
	byScript := map[string]int{}
	// 可打的怪里几个会影响行为的模板列（审查用）：不可杀死 / 不可移动 /
	// 没有战斗行 / 主动且可打。
	var attackable, cantBeKilled, cantMove, noCombat, hostile int
	// 主动标（NotPositive=0 / 空）的可打怪：带警戒范围的 / 没带、宿主回落战斗行
	// AlarmRange 的。
	var flagged, withWake, withAlarm int
	for i, s := range spawns {
		if seen[s.ObjectID] {
			t.Fatalf("对象号 %X 重复", s.ObjectID)
		}
		seen[s.ObjectID] = true
		if s.Gather && chestFiles[s.File] {
			// 随机组采集物接在宝箱之后（gather.go），对象号不打扰既有对象。
			if firstGather < 0 {
				firstGather = i
			}
			gathers++
			continue
		}
		if s.Chest {
			// 宝箱接在怪物族之后（chest.go），对象号不打扰既有 NPC 与怪。
			if firstChest < 0 {
				firstChest = i
			}
			if firstGather >= 0 {
				t.Fatalf("条 %d (%s) 宝箱排在采集物之后", i, s.ConfigID)
			}
			chests++
			continue
		}
		if !s.Monster {
			if firstMonster >= 0 {
				t.Fatalf("条 %d (%s) 不是怪物族却排在怪之后", i, s.ConfigID)
			}
			continue
		}
		if firstChest >= 0 || firstGather >= 0 {
			t.Fatalf("条 %d (%s) 怪物族排在宝箱 / 采集物之后", i, s.ConfigID)
		}
		if firstMonster < 0 {
			firstMonster = i
		}
		monsters++
		byScript[s.Script]++
		if s.Aggressive && s.AggroRadius() > 0 {
			aggressive++
		}
		if s.Refresh == 30*time.Second {
			refresh30++
		}
		if s.Template["Resource"] == "" {
			t.Fatalf("怪 %s 模板无 Resource", s.ConfigID)
		}
		if !IsCombatScript(s.Script) || s.Template["CantBeAttack"] == "1" {
			continue
		}
		attackable++
		if s.Template["CantBeKilled"] == "1" {
			cantBeKilled++
		}
		if s.Template["CantMove"] == "1" {
			cantMove++
		}
		if s.Combat == nil {
			noCombat++
		}
		if s.AggroRadius() > 0 {
			hostile++
		}
		if s.Aggressive {
			flagged++
			if s.Wake > 0 {
				withWake++
			} else if s.Combat != nil && s.Combat.Int("AlarmRange") > 0 {
				withAlarm++
			}
		}
	}
	if monsters != stats.Monsters || aggressive == 0 || refresh30 == 0 {
		t.Fatalf("怪 %d（stats %d）主动 %d 30s 刷新 %d", monsters, stats.Monsters, aggressive, refresh30)
	}
	if chests != stats.Chests || chests == 0 {
		t.Fatalf("宝箱 %d（stats %d）", chests, stats.Chests)
	}
	if gathers != stats.Gathers || gathers == 0 {
		t.Fatalf("采集物 %d（stats %d）", gathers, stats.Gathers)
	}
	t.Logf("born03: 条目 %d（功能 NPC %d + 怪 %d + 宝箱 %d + 采集物 %d，主动 %d）摆放 %d 闸拦 %d 战斗命中 %d；怪按类 %v；可打 %d（主动可打 %d / 不可杀死 %d / 不可移动 %d / 无战斗行 %d）；可打且标主动 %d（带警戒范围 %d / 回落 AlarmRange %d）",
		len(spawns), firstMonster, monsters, chests, gathers, aggressive, stats.Placements, stats.Skipped, stats.CombatHit, byScript, attackable, hostile, cantBeKilled, cantMove, noCombat, flagged, withWake, withAlarm)
}

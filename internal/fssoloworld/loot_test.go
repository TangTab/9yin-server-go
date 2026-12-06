package fssoloworld

// loot_test.go 怪物掉落与拾取系统全链路与竞态测试（docs/official/怪物掉落与拾取系统设计书.md §7）。

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/itembox"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/script"
)

func resetLootTestGlobals(t *testing.T) {
	t.Helper()
	resetRatios(t)
	resetLootModeHot()
	t.Setenv("NINEYIN_LOOT_MODE", "")
	t.Setenv("NINEYIN_LOOT", "")
	t.Setenv("NINEYIN_MONSTER_DROPS", "")
	prevRnd := lootRandFloat
	t.Cleanup(func() {
		resetLootModeHot()
		lootRandFloat = prevRnd
	})
}

func newLootFixture(t *testing.T, level string, template map[string]string, monster, once bool) *combatFixture {
	t.Helper()
	f := newCombatFixture(t, 1.0, map[string]string{"MaxLife": "1", "Level": level})
	f.pl.Name = "风应衍"
	f.pl.npcMu.Lock()
	f.pl.npcVisible = map[uint32]bool{f.monster.spawn.ObjectID: true}
	f.pl.npcMu.Unlock()
	if template != nil {
		f.monster.spawn.Template = template
	}
	f.monster.spawn.Monster = monster
	f.monster.spawn.Once = once
	catalog := f.s.sceneNPCCatalog(f.scene)
	catalog.combatMu.Lock()
	for i := range catalog.spawns {
		if catalog.spawns[i].ObjectID == f.monster.spawn.ObjectID {
			catalog.spawns[i] = f.monster.spawn
		}
	}
	catalog.combatMu.Unlock()
	f.take() // 清空准备期帧
	return f
}

func killLootMonster(t *testing.T, f *combatFixture) [][]byte {
	t.Helper()
	f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, f.target(), 101, 5, 200))
	f.advance(2 * time.Second)
	f.s.CombatPump()
	return f.take()
}

func makeSelectTargetCustom(objID, ownID uint32) entergen.CustomInbound {
	var raw [8]byte
	binary.LittleEndian.PutUint32(raw[0:], objID)
	binary.LittleEndian.PutUint32(raw[4:], ownID)
	return entergen.CustomInbound{
		Values: []entergen.CustomInboundValue{
			{Type: 2, Int32: clientCustomSelectTarget},
			{Type: 8, Raw: raw},
		},
	}
}

func makePickupCustom(slot int32) entergen.CustomInbound {
	return entergen.CustomInbound{
		Values: []entergen.CustomInboundValue{
			{Type: 2, Int32: clientCustomPickupDropItem},
			{Type: 2, Int32: slot},
		},
	}
}

func makeWalkCustom(x, y, z float32) entergen.CustomInbound {
	return entergen.CustomInbound{
		Values: []entergen.CustomInboundValue{
			{Type: 2, Int32: clientCustomMovementUpload},
			{Type: 2, Int32: 0},
			{Type: 2, Int32: 7},
			{Type: 4, Float32: x},
			{Type: 4, Float32: y},
			{Type: 4, Float32: z},
		},
	}
}

func findOpFrames(frames [][]byte, op byte) [][]byte {
	var out [][]byte
	for _, fr := range frames {
		if len(fr) > 0 && fr[0] == op {
			out = append(out, fr)
		}
	}
	return out
}

func parseCustomFrames(frames [][]byte) []entergen.CustomInbound {
	var out []entergen.CustomInbound
	for _, fr := range frames {
		if len(fr) == 0 || fr[0] != 0x1E {
			continue
		}
		if msg, err := entergen.ParseCustomMessage(fr); err == nil {
			out = append(out, msg)
		}
	}
	return out
}

func hasCustomM1Code(frames [][]byte, tipType int32, code string) bool {
	for _, msg := range parseCustomFrames(frames) {
		if len(msg.Values) >= 3 && msg.Values[0].Int32 == 1 && msg.Values[1].Int32 == tipType && msg.Values[2].Text == code {
			return true
		}
	}
	return false
}

// TestLootPoolsSanity 验证装备兜底池零宝物/零时装/零限时/零门派门槛，以及药品池仅含标准 1–15 阶红蓝药。
func TestLootPoolsSanity(t *testing.T) {
	resetLootTestGlobals(t)
	s := New(Options{ManualTick: true})
	eqCat := s.equipCatalogOf()
	itemCat := s.itemCatalogOf()
	if eqCat == nil || itemCat == nil {
		t.Skip("装备或物品目录缺席")
	}
	eqPool := s.equipLootPoolOf()
	if eqPool == nil {
		t.Fatal("装备兜底池构建失败")
	}
	totalEq := 0
	for g := 0; g < 12; g++ {
		for c := 1; c <= 6; c++ {
			for _, id := range eqPool.buckets[g][c] {
				totalEq++
				it, ok := eqCat.Item(id)
				if !ok {
					t.Fatalf("装备池出现不在 equipCatalog 的 ID: %s", id)
				}
				if !lootEquipWhitelist[it.EquipType] {
					t.Fatalf("装备池混入非白名单部位 %s (%s)", id, it.EquipType)
				}
				if strings.TrimSpace(it.ValidTime) != "" {
					t.Fatalf("装备池混入限时装备 %s (ValidTime=%q)", id, it.ValidTime)
				}
				if strings.TrimSpace(it.EquipConditionID) != "" {
					t.Fatalf("装备池混入穿戴门槛装备 %s (EquipConditionID=%q)", id, it.EquipConditionID)
				}
				if _, ok := itemCat.Lookup(id); !ok {
					t.Fatalf("装备池混入不在 itemCatalog 的 ID: %s", id)
				}
			}
		}
	}
	if totalEq < 1000 {
		t.Fatalf("常规装备池规模偏小: %d", totalEq)
	}
	// 各品级/品质均应可就近回退抽到合法装备。
	for g := 0; g <= 11; g++ {
		if id, ok := eqPool.pick(g, 3, lootRandFloat); !ok || id == "" {
			t.Fatalf("品级 %d 抽不到装备", g)
		}
	}

	medPool := s.medicineLootPoolOf()
	if medPool == nil {
		t.Fatal("药品兜底池构建失败")
	}
	hpCount, mpCount := 0, 0
	for tier := 1; tier <= 15; tier++ {
		for _, id := range medPool.hp[tier] {
			hpCount++
			if isExcludedMedicineID(id) {
				t.Fatalf("红药池混入排除前缀/变体: %s", id)
			}
			def, ok := itemCat.Definition(id)
			if !ok {
				t.Fatalf("红药池 %s 无 Definition", id)
			}
			us, ok := def.UseSkill()
			if !ok || us.SkillID != "yaopinhp1" || us.SkillLevel != tier {
				t.Fatalf("红药池 %s 技能不符: %+v", id, us)
			}
		}
		for _, id := range medPool.mp[tier] {
			mpCount++
			if isExcludedMedicineID(id) {
				t.Fatalf("蓝药池混入排除前缀/变体: %s", id)
			}
			def, ok := itemCat.Definition(id)
			if !ok {
				t.Fatalf("蓝药池 %s 无 Definition", id)
			}
			us, ok := def.UseSkill()
			if !ok || us.SkillID != "yaopinmp1" || us.SkillLevel != tier {
				t.Fatalf("蓝药池 %s 技能不符: %+v", id, us)
			}
		}
	}
	if hpCount < 10 || mpCount < 10 {
		t.Fatalf("红蓝药池条目偏少: hp=%d mp=%d", hpCount, mpCount)
	}
	// 设计书 §4.3 的口径结果：恰是标准 15 阶红药（yaopin_00100..01500，一阶一件）与
	// 14 阶蓝药（yaopin_10100..11500；11400 / 11500 同为 14 阶，15 阶空）——不多不少。
	// 多出来的都是同形的非标准药（如 sns_medicine_002），不能混进兜底池。
	for tier := 1; tier <= 15; tier++ {
		if want := []string{fmt.Sprintf("yaopin_%05d", tier*100)}; !slices.Equal(medPool.hp[tier], want) {
			t.Errorf("红药 %d 阶 = %v，应为 %v", tier, medPool.hp[tier], want)
		}
		wantMP := []string{fmt.Sprintf("yaopin_%05d", 10000+tier*100)}
		switch tier {
		case 14:
			wantMP = []string{"yaopin_11400", "yaopin_11500"}
		case 15:
			wantMP = nil
		}
		if !slices.Equal(medPool.mp[tier], wantMP) {
			t.Errorf("蓝药 %d 阶 = %v，应为 %v", tier, medPool.mp[tier], wantMP)
		}
	}
	// 邻阶回退：蓝药 15 阶空 → 就近取 14 阶。
	if id, ok := medPool.pick("mp", 15, func() float64 { return 0 }); !ok || id != "yaopin_11400" {
		t.Errorf("蓝药 15 阶应回退到 14 阶 yaopin_11400，得到 %q,%v", id, ok)
	}
	t.Logf("兜底索引就绪: 装备 %d 件, 红药 %d 件, 蓝药 %d 件", totalEq, hpCount, mpCount)
}

// TestLootEquipPickFallbackDirection 装备兜底池的回退方向（设计书 §4.2「先向低品质、
// 再向邻品级就近回退，保证不空手」）：合成池上钉死次序。
func TestLootEquipPickFallbackDirection(t *testing.T) {
	always := func(v float64) func() float64 { return func() float64 { return v } }

	// 3 品只有铁 / 银，4 品只有玉：要 3 品玉 → 同品级先向低品质拿银，不去邻品级拿玉。
	pool := &equipLootPool{}
	pool.buckets[3][3] = []string{"g3_iron"}
	pool.buckets[3][4] = []string{"g3_silver"}
	pool.buckets[4][6] = []string{"g4_jade"}
	if id, ok := pool.pick(3, 6, always(0)); !ok || id != "g3_silver" {
		t.Fatalf("要 3 品玉：应向低品质拿到 3 品银，得到 %q,%v", id, ok)
	}

	// 3 品只有铁，4 品只有铜：要 3 品铜 → 同品级没有 ≤ 铜的，转邻品级拿 4 品铜，
	// 不越级拿 3 品铁。
	pool = &equipLootPool{}
	pool.buckets[3][3] = []string{"g3_iron"}
	pool.buckets[4][2] = []string{"g4_bronze"}
	if id, ok := pool.pick(3, 2, always(0)); !ok || id != "g4_bronze" {
		t.Fatalf("要 3 品铜：应转邻品级拿 4 品铜，得到 %q,%v", id, ok)
	}
	// 邻品级先低后高（±1, ±2…）：2 品和 4 品都有木，要 3 品木拿 2 品木。
	pool.buckets[2][1] = []string{"g2_wood"}
	pool.buckets[4][1] = []string{"g4_wood"}
	if id, ok := pool.pick(3, 1, always(0)); !ok || id != "g2_wood" {
		t.Fatalf("要 3 品木：应先在低邻品级拿到 2 品木，得到 %q,%v", id, ok)
	}

	// 整轮落空才兜底拿更高品质：全池只有一件 5 品金，要 3 品木也不空手。
	pool = &equipLootPool{}
	pool.buckets[5][5] = []string{"g5_gold"}
	if id, ok := pool.pick(3, 1, always(0)); !ok || id != "g5_gold" {
		t.Fatalf("全池只有 5 品金：应兜底拿到它，得到 %q,%v", id, ok)
	}
	if id, ok := (&equipLootPool{}).pick(3, 1, always(0)); ok || id != "" {
		t.Fatalf("空池应返回 false，得到 %q,%v", id, ok)
	}

	// 真实池：0 品没有玉 → 向低品质拿到 0 品金，而不是跳品级。
	resetLootTestGlobals(t)
	s := New(Options{ManualTick: true})
	if real := s.equipLootPoolOf(); real != nil && len(real.buckets[0][6]) == 0 && len(real.buckets[0][5]) > 0 {
		id, ok := real.pick(0, 6, always(0))
		item, found := s.equipCatalogOf().Item(id)
		if !ok || !found || item.Grade() != 0 || item.ColorLevel != 5 {
			t.Fatalf("真池要 0 品玉：应拿到 0 品金，得到 %q,%v（%+v）", id, ok, item)
		}
	}
}

// TestMonsterDropsTableRoll ini/Drop/monster_drops.xml 的解析与掷取：键不分大小写、
// 独立概率门与倍率缩放、权重组抽条、数量区间；条目顺序 = 直落在前、组落在后。
func TestMonsterDropsTableRoll(t *testing.T) {
	tbl, err := parseMonsterDropsXML([]byte(`<MonsterDrops>
	  <Package id="Pack_A">
	    <Item id="yaopin_00100" min="1" max="3" prob="0.5"/>
	    <Item id="yaopin_10100" min="2" max="2"/>
	    <Group rolls="2">
	      <Item id="cloth_b0001" min="1" max="1" weight="30"/>
	      <Item id="blade_10101" min="1" max="1" weight="70"/>
	    </Group>
	    <Group rolls="1"><Item id="bad" weight="0"/></Group>
	  </Package>
	</MonsterDrops>`), "test")
	if err != nil {
		t.Fatal(err)
	}
	seq := func(values ...float64) func() float64 {
		i := 0
		return func() float64 {
			v := values[min(i, len(values)-1)]
			i++
			return v
		}
	}
	// 倍率 1：红药 0.5 概率没过（0.9 > 0.5）；蓝药必掉；组抽两次 = 布 / 刀。
	rows, ok := tbl.roll("pack_a", 1.0, seq(0.9, 0.0, 0.5))
	want := []entry{{"yaopin_10100", 2}, {"cloth_b0001", 1}, {"blade_10101", 1}}
	if !ok || !equalEntries(rows, want) {
		t.Fatalf("倍率 1 掷取 = %+v,%v，应为 %+v", rows, ok, want)
	}
	// 倍率 2：0.5×2 封顶为必掉，不再掷概率门；数量 1..3 按 0.6 取到 2。
	rows, ok = tbl.roll("Pack_A", 2.0, seq(0.6, 0.0, 0.0))
	want = []entry{{"yaopin_00100", 2}, {"yaopin_10100", 2}, {"cloth_b0001", 1}, {"cloth_b0001", 1}}
	if !ok || !equalEntries(rows, want) {
		t.Fatalf("倍率 2 掷取 = %+v,%v，应为 %+v", rows, ok, want)
	}
	if _, hit := tbl.roll("absent", 1.0, seq(0)); hit {
		t.Fatal("不存在的包不应命中")
	}
	if _, hit := tbl.roll("Pack_A", 0.0, seq(0.4)); !hit { // 倍率 0：概率门封 0，蓝药与组照掉
		t.Fatal("命中包即使部分条目没中，也应回报命中")
	}
	// 0 权重的组不成组；畸形 XML 报错。
	if _, err := parseMonsterDropsXML([]byte("<MonsterDrops><Package"), "bad"); err == nil {
		t.Fatal("畸形 XML 应报错")
	}
}

type entry struct {
	id     string
	amount int
}

func equalEntries(rows []script.LootEntry, want []entry) bool {
	if len(rows) != len(want) {
		return false
	}
	for i, r := range rows {
		if r.ConfigID != want[i].id || r.Amount != want[i].amount {
			return false
		}
	}
	return true
}

// TestLegacyDropTableRoll 旧直落表（World_Drop_Simple 方言）：Probability 按 0..1 小数
// 过门（与 fsgame DropModule.RollDrop 同口径），缺席必掉；倍率只缩放概率门。
func TestLegacyDropTableRoll(t *testing.T) {
	_, row, ok := parseLegacyDropRow(map[string]string{"PackageID": " WDrop_0001 ", "ItemID": "yaopin_00100",
		"ItemNum": "3", "Probability": "0.1"})
	if !ok || row != (legacyDropRow{itemID: "yaopin_00100", num: 3, prob: 0.1}) {
		t.Fatalf("直落行解析 = %+v,%v", row, ok)
	}
	if _, row, _ := parseLegacyDropRow(map[string]string{"PackageID": "p", "ItemID": "i", "ItemNum": "x"}); row.num != 1 || row.prob != 1.0 {
		t.Fatalf("数量非法应回落 1、概率缺席应必掉: %+v", row)
	}
	if _, _, ok := parseLegacyDropRow(map[string]string{"PackageID": "p"}); ok {
		t.Fatal("缺 ItemID 的行应丢弃")
	}
	tbl := &legacyDropTable{packs: map[string][]legacyDropRow{
		"wdrop_0001": {{itemID: "a", num: 1, prob: 0.1}, {itemID: "b", num: 2, prob: 1.0}},
	}}
	rnd := func(v float64) func() float64 { return func() float64 { return v } }
	if rows, ok := tbl.roll("WDrop_0001", 1.0, rnd(0.05)); !ok || !equalEntries(rows, []entry{{"a", 1}, {"b", 2}}) {
		t.Fatalf("0.05 应过 0.1 概率门: %+v,%v", rows, ok)
	}
	if rows, _ := tbl.roll("WDrop_0001", 1.0, rnd(0.5)); !equalEntries(rows, []entry{{"b", 2}}) {
		t.Fatalf("0.5 不应过 0.1 概率门: %+v", rows)
	}
	if rows, _ := tbl.roll("WDrop_0001", 2.0, rnd(0.15)); !equalEntries(rows, []entry{{"a", 1}, {"b", 2}}) {
		t.Fatalf("倍率 2：概率门 0.2，0.15 应过: %+v", rows)
	}
	if rows, _ := tbl.roll("WDrop_0001", 0.1, rnd(0.5)); !equalEntries(rows, []entry{{"b", 2}}) {
		t.Fatalf("倍率 0.1：概率门 0.01，0.5 不该过: %+v", rows)
	}
	if _, ok := tbl.roll("absent", 1.0, rnd(0)); ok {
		t.Fatal("不存在的包不应命中")
	}
}

// TestLootRollTableItemBoxesNoFallback 多源查表的第二源：item_boxes.xml 的 <Package>
// 精确命中按权重抽一条并过滤非九阴 ID；抽到非九阴条目时产出为空但仍是「有真实配置」
// （ok=true，脚本不回落随机兜底），绝不读 Fallback。
func TestLootRollTableItemBoxesNoFallback(t *testing.T) {
	resetLootTestGlobals(t)
	f := newLootFixture(t, "5", nil, true, false)
	prev := itemBoxTable
	itemBoxTable = func() (*itembox.Table, error) {
		return itembox.Parse([]byte(`<ItemBoxes>
		  <Package id="qy_test">
		    <Item id="yaopin_00100" min="1" max="1" weight="1"/>
		    <Item id="Cloth_A00001A" min="1" max="1" weight="1"/>
		  </Package>
		  <Package id="black_only">
		    <Item id="Cloth_A00001A" min="1" max="1" weight="1"/>
		  </Package>
		  <Fallback><Item id="yaopin_10100" min="9" max="9" weight="1"/></Fallback>
		</ItemBoxes>`))
	}
	t.Cleanup(func() { itemBoxTable = prev })

	lootRandFloat = func() float64 { return 0.9 } // 落到黑金条目：包里有九阴货 → 空产出但已配置
	if rows, ok := f.s.lootRollTable("QY_TEST"); !ok || rows != nil {
		t.Fatalf("抽到非九阴条目应为「空产出但已配置」，得到 %+v,%v", rows, ok)
	}
	lootRandFloat = func() float64 { return 0.1 } // 落到九阴条目
	rows, ok := f.s.lootRollTable("qy_test")
	if !ok || !equalEntries(rows, []entry{{"yaopin_00100", 1}}) {
		t.Fatalf("item_boxes <Package> 精确命中 = %+v,%v", rows, ok)
	}
	// 整包全是黑金 ID：才算无配置，交给 Lua 兜底
	if rows, ok := f.s.lootRollTable("black_only"); ok || rows != nil {
		t.Fatalf("全黑金包应按未命中回落，得到 %+v,%v", rows, ok)
	}
	lootRandFloat = func() float64 { return 0.5 }
	if rows, ok := f.s.lootRollTable("no_such_pack"); ok || rows != nil {
		t.Fatalf("缺包不得回落 Fallback 阶梯，得到 %+v,%v", rows, ok)
	}
	if rows, ok := f.s.lootRollTable(""); ok || rows != nil {
		t.Fatalf("空 dropID 不应命中，得到 %+v,%v", rows, ok)
	}
}

// TestLootRollTableConfiguredButMissed 真实掉落包存在且含合法九阴条目、但本次独立概率
// 全没中：必须返回 (nil, true)——脚本据此收手，不回落随机装备＋药品兜底；只有整包全是
// 非九阴 ID 才返回 false。三层来源同一口径。
func TestLootRollTableConfiguredButMissed(t *testing.T) {
	resetLootTestGlobals(t)
	dir := t.TempDir()
	xmlPath := filepath.Join(dir, "monster_drops.xml")
	body := `<MonsterDrops>
	  <Package id="ProbPack"><Item id="yaopin_00100" min="1" max="1" prob="0.2"/></Package>
	  <Package id="BlackOnly"><Item id="S_Drug_003C" min="1" max="1" prob="0.2"/></Package>
	</MonsterDrops>`
	if err := os.WriteFile(xmlPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NINEYIN_MONSTER_DROPS", xmlPath)
	f := newLootFixture(t, "5", nil, true, false)

	// 1. monster_drops.xml：0.9 > 0.2 未过门 → 空产出、已配置
	lootRandFloat = func() float64 { return 0.9 }
	if rows, ok := f.s.lootRollTable("ProbPack"); !ok || rows != nil {
		t.Fatalf("概率未中应为 (nil, true)，得到 %+v,%v", rows, ok)
	}
	// 整包黑金：未配置
	if rows, ok := f.s.lootRollTable("BlackOnly"); ok || rows != nil {
		t.Fatalf("全黑金包应为 (nil, false)，得到 %+v,%v", rows, ok)
	}
	// 2. item_boxes.xml 同口径
	prev := itemBoxTable
	itemBoxTable = func() (*itembox.Table, error) {
		return itembox.Parse([]byte(`<ItemBoxes><Package id="boxprob">
		  <Item id="yaopin_00100" min="1" max="1" weight="1"/>
		</Package></ItemBoxes>`))
	}
	t.Cleanup(func() { itemBoxTable = prev })
	t.Setenv("NINEYIN_MONSTER_DROPS", "") // 第一源缺档，落到第二源
	lootRandFloat = func() float64 { return 0.1 }
	if rows, ok := f.s.lootRollTable("boxprob"); !ok || !equalEntries(rows, []entry{{"yaopin_00100", 1}}) {
		t.Fatalf("item_boxes 概率命中 = %+v,%v", rows, ok)
	}
	// 3. 旧直落表同口径
	legacyDropMu.Lock()
	legacyDropKey, legacyDropCache = strings.TrimSpace(os.Getenv("NINEYIN_DATA_ROOT")), &legacyDropTable{packs: map[string][]legacyDropRow{
		"legacyprob": {{itemID: "yaopin_00100", num: 1, prob: 0.2}},
	}}
	legacyDropMu.Unlock()
	t.Cleanup(func() {
		legacyDropMu.Lock()
		legacyDropCache = nil
		legacyDropMu.Unlock()
	})
	prevBox := itemBoxTable
	itemBoxTable = func() (*itembox.Table, error) { return itembox.Parse([]byte(`<ItemBoxes></ItemBoxes>`)) }
	t.Cleanup(func() { itemBoxTable = prevBox })
	lootRandFloat = func() float64 { return 0.9 }
	if rows, ok := f.s.lootRollTable("legacyprob"); !ok || rows != nil {
		t.Fatalf("旧直落表概率未中应为 (nil, true)，得到 %+v,%v", rows, ok)
	}
	lootRandFloat = func() float64 { return 0.1 }
	if rows, ok := f.s.lootRollTable("legacyprob"); !ok || !equalEntries(rows, []entry{{"yaopin_00100", 1}}) {
		t.Fatalf("旧直落表概率命中 = %+v,%v", rows, ok)
	}
}

// TestLootConfiguredMissDoesNotFallback 端到端：怪物的 WorldDropID 指向一个概率 0.001 的
// 真实掉落包（always 模式）。修复前概率未中会跌进随机兜底必掉一堆；修复后按数据来——
// 没中就是没掉，不生成掉落箱。
func TestLootConfiguredMissDoesNotFallback(t *testing.T) {
	resetLootTestGlobals(t)
	dir := t.TempDir()
	xmlPath := filepath.Join(dir, "monster_drops.xml")
	body := `<MonsterDrops><Package id="RarePack"><Item id="yaopin_00100" min="1" max="1" prob="0.001"/></Package></MonsterDrops>`
	if err := os.WriteFile(xmlPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NINEYIN_MONSTER_DROPS", xmlPath)
	f := newLootFixture(t, "5", map[string]string{"WorldDropID": "RarePack"}, true, false)
	t.Setenv("NINEYIN_LOOT_MODE", "always")
	lootRandFloat = func() float64 { return 0.9 } // 概率门未过
	killLootMonster(t, f)
	f.monster.mu.Lock()
	loot := f.monster.loot
	f.monster.mu.Unlock()
	if loot != nil {
		slots := map[int]string{}
		loot.mu.Lock()
		for s, it := range loot.slots {
			slots[s] = it.ConfigID
		}
		loot.mu.Unlock()
		t.Fatalf("真实掉落包概率未中时不得回落随机兜底，却生成了掉落箱 %+v", slots)
	}
}

// TestLootRealTablePriorityAndFilter 验证真实掉落表优先于兜底并严格过滤非九阴黑金 ID。
func TestLootRealTablePriorityAndFilter(t *testing.T) {
	resetLootTestGlobals(t)
	dir := t.TempDir()
	xmlPath := filepath.Join(dir, "monster_drops.xml")
	body := `<?xml version="1.0" encoding="utf-8"?>
<MonsterDrops>
  <Package id="TestDrop_Valid">
    <Item id="yaopin_00100" min="2" max="2" prob="1.0" />
    <Item id="S_Drug_003C" min="1" max="1" prob="1.0" />
    <Group rolls="1">
      <Item id="yaopin_10100" min="3" max="3" weight="100" />
    </Group>
  </Package>
  <Package id="TestDrop_OnlyBlackGold">
    <Item id="S_Drug_003C" min="1" max="1" prob="1.0" />
    <Item id="Cloth_A00001A" min="1" max="1" prob="1.0" />
  </Package>
</MonsterDrops>`
	if err := os.WriteFile(xmlPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NINEYIN_MONSTER_DROPS", xmlPath)

	f := newLootFixture(t, "5", map[string]string{"WorldDropID": "TestDrop_Valid", "DestroyTime1": "10", "DestroyTime2": "60"}, true, false)
	t.Setenv("NINEYIN_LOOT_MODE", "normal")
	frames := killLootMonster(t, f)

	f.monster.mu.Lock()
	box := f.monster.loot
	f.monster.mu.Unlock()
	if box == nil {
		t.Fatal("命中真实掉落表应产生掉落箱")
	}
	box.mu.Lock()
	defer box.mu.Unlock()
	if len(box.slots) != 2 {
		t.Fatalf("应过滤掉黑金 ID S_Drug_003C 并保留 2 格有效物，got %+v", box.slots)
	}
	if box.slots[1].ConfigID != "yaopin_00100" || box.slots[1].Amount != 2 {
		t.Fatalf("slot 1 应为 yaopin_00100 x2, got %+v", box.slots[1])
	}
	if box.slots[2].ConfigID != "yaopin_10100" || box.slots[2].Amount != 3 {
		t.Fatalf("slot 2 应为 yaopin_10100 x3, got %+v", box.slots[2])
	}
	// 验证 0x2D 携带无尾逗号的 PickMember 与 CanPick=1。
	text := strings.Join(combatText(f.s, f.pl, f.monster, frames), "\n")
	if !strings.Contains(text, "PickMember=风应衍,CanPick=1") || strings.Contains(text, "PickMember=风应衍,,") {
		t.Fatalf("单人击杀 0x2D PickMember 必须无尾逗号:\n%s", text)
	}

	// 全黑金 ID 掉落包应被过滤为空并无缝回落到 Lua 兜底池（always 下必有九阴有效物）。
	f2 := newLootFixture(t, "25", map[string]string{"WorldDropID": "TestDrop_OnlyBlackGold"}, true, false)
	t.Setenv("NINEYIN_LOOT_MODE", "always")
	killLootMonster(t, f2)
	f2.monster.mu.Lock()
	box2 := f2.monster.loot
	f2.monster.mu.Unlock()
	if box2 == nil || box2.itemCount() == 0 {
		t.Fatal("全黑金包应无缝回落到兜底池并在 always 下必掉")
	}
	box2.mu.Lock()
	for _, it := range box2.slots {
		if _, ok := f2.s.itemCatalogOf().Lookup(it.ConfigID); !ok {
			t.Fatalf("兜底产出了非法 ID: %s", it.ConfigID)
		}
	}
	box2.mu.Unlock()
}

// TestLootModesRatioAndDummy 验证 always/normal/off 模式、gm ratio drop 缩放与木桩不掉落。
func TestLootModesRatioAndDummy(t *testing.T) {
	resetLootTestGlobals(t)

	// 1. off 模式：零掉落
	fOff := newLootFixture(t, "5", map[string]string{}, true, false)
	t.Setenv("NINEYIN_LOOT_MODE", "off")
	killLootMonster(t, fOff)
	fOff.monster.mu.Lock()
	hasOff := fOff.monster.loot != nil
	fOff.monster.mu.Unlock()
	if hasOff {
		t.Fatal("mode=off 不应生成掉落箱")
	}

	// 2. always 模式：100% 必掉
	fAlways := newLootFixture(t, "35", map[string]string{}, true, false)
	t.Setenv("NINEYIN_LOOT_MODE", "always")
	killLootMonster(t, fAlways)
	fAlways.monster.mu.Lock()
	boxAlways := fAlways.monster.loot
	fAlways.monster.mu.Unlock()
	if boxAlways == nil || boxAlways.itemCount() == 0 {
		t.Fatal("mode=always 应 100% 生成非空掉落箱")
	}

	// 3. normal 模式 + drop ratio = 2.0（0.55 * 2 = 1.0 → 必掉）
	dropRatio.Store(2000)
	fScaled := newLootFixture(t, "15", map[string]string{}, true, false)
	t.Setenv("NINEYIN_LOOT_MODE", "normal")
	killLootMonster(t, fScaled)
	fScaled.monster.mu.Lock()
	boxScaled := fScaled.monster.loot
	fScaled.monster.mu.Unlock()
	if boxScaled == nil || boxScaled.itemCount() == 0 {
		t.Fatal("mode=normal + ratio=2.0 应 100% 触发掉落")
	}

	// 4. 训练木桩（Once=true / CantAttack=1）在 always 下也不掉落
	fDummy1 := newLootFixture(t, "1", map[string]string{"CantAttack": "1"}, false, true)
	t.Setenv("NINEYIN_LOOT_MODE", "always")
	killLootMonster(t, fDummy1)
	fDummy1.monster.mu.Lock()
	dummyLoot := fDummy1.monster.loot != nil
	fDummy1.monster.mu.Unlock()
	if dummyLoot {
		t.Fatal("训练木桩不应掉落")
	}
}

// TestLootOpenPickFullEmptyAndOwnership 验证开箱/超距/幂等/m431跳m25/非归属拒收/单拾/倒序全拾/满包/拾空与提前清尸。
func TestLootOpenPickFullEmptyAndOwnership(t *testing.T) {
	resetLootTestGlobals(t)
	dir := t.TempDir()
	xmlPath := filepath.Join(dir, "drops.xml")
	// 选一件装备（cloth_b0001）+ 两格红药 + 一格碎银
	body := `<?xml version="1.0" encoding="utf-8"?>
<MonsterDrops>
  <Package id="FullFlowPack">
    <Item id="cloth_b0001" min="1" max="1" prob="1.0" />
    <Item id="yaopin_00100" min="2" max="2" prob="1.0" />
    <Item id="yaopin_00100" min="3" max="3" prob="1.0" />
    <Item id="add_money_item00001" min="500" max="500" prob="1.0" />
  </Package>
</MonsterDrops>`
	if err := os.WriteFile(xmlPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NINEYIN_MONSTER_DROPS", xmlPath)

	f := newLootFixture(t, "5", map[string]string{
		"WorldDropID":  "FullFlowPack",
		"DestroyTime1": "8",
		"DestroyTime2": "60",
	}, true, false)
	t.Setenv("NINEYIN_LOOT_MODE", "always")
	killLootMonster(t, f)
	f.monster.mu.Lock()
	box := f.monster.loot
	f.monster.mu.Unlock()
	if box == nil || box.itemCount() != 4 {
		t.Fatalf("击杀后应挂 4 格掉落箱，got %+v", box)
	}

	req := npcObjectRequest{ObjectID: f.monster.spawn.ObjectID, OwnerID: f.monster.spawn.OwnerID, FuncID: 0}

	// 1. 非归属玩家点击拒收
	other := &Player{Conn1: 99, Conn2: 1, Name: "路人甲", State: PlOnline, haveRoleState: true}
	other.roleState.Position = f.pl.roleState.Position
	other.npcScene = f.scene
	f.s.handleNPCObjectRequest(other, req)
	if other.openLoot != nil {
		t.Fatal("非归属玩家不应能打开掉落箱")
	}

	// 2. 超距点击回 m1[1,"8932"] 且不发 0x15
	origPos := f.pl.roleState.Position
	f.pl.roleState.Position[0] += 10
	f.s.handleNPCObjectRequest(f.pl, req)
	farFrames := f.take()
	if !hasCustomM1Code(farFrames, 1, "8932") {
		t.Fatalf("超距应回 m1[1,\"8932\"], got %d frames", len(farFrames))
	}
	if len(findOpFrames(farFrames, 0x15)) != 0 {
		t.Fatal("超距不应发 0x15")
	}
	f.pl.roleState.Position = origPos

	// 3. 距离内点击 0x07 直开 View 80
	f.s.handleNPCObjectRequest(f.pl, req)
	openFrames := f.take()
	v15 := findOpFrames(openFrames, 0x15)
	v18 := findOpFrames(openFrames, 0x18)
	if len(v15) != 1 || binary.LittleEndian.Uint16(v15[0][1:3]) != 80 || binary.LittleEndian.Uint16(v15[0][3:5]) != 16 {
		t.Fatalf("应发 1 条 0x15(80,16), got %d", len(v15))
	}
	if len(v18) != 4 {
		t.Fatalf("应发 4 条 0x18 物品行, got %d", len(v18))
	}
	hasM378 := false
	for _, msg := range parseCustomFrames(openFrames) {
		if len(msg.Values) >= 4 && msg.Values[0].Int32 == 378 {
			hasM378 = true
		}
	}
	if !hasM378 {
		t.Fatal("开箱应发 m378 转向尸体")
	}
	openText := strings.Join(combatText(f.s, f.pl, f.monster, openFrames), "\n")
	if !strings.Contains(openText, "LogicState=104") || !strings.Contains(openText, "State=interact017") {
		t.Fatalf("开箱应置 LogicState=104 与 State=interact017:\n%s", openText)
	}

	// 4. 连点两次 0x07 幂等不重复发 0x15
	f.s.handleNPCObjectRequest(f.pl, req)
	if dup := f.take(); len(dup) != 0 {
		t.Fatalf("重复点击同尸体应幂等零帧，got %d", len(dup))
	}

	// 5. 点尸体紧随的 m431 不发 m25 skill_pause
	f.s.handleNPCSelectTarget(f.pl, makeSelectTargetCustom(f.monster.spawn.ObjectID, f.monster.spawn.OwnerID))
	selFrames := f.take()
	for _, msg := range parseCustomFrames(selFrames) {
		if len(msg.Values) > 0 && msg.Values[0].Int32 == 25 {
			t.Fatal("点可拾取尸体 m431 绝不能发 m25 skill_pause")
		}
	}

	// 6. 满包测试：填满装备页所有空格 → 拾取槽 1（cloth_b0001）应回 m1[2,"8909"] 且留原格
	savedBag := append([]rolestate.BagItem(nil), f.pl.roleState.BagItems...)
	for f.pl.roleState.FreeBagSlot(2) != 0 {
		f.pl.roleState.BagItems = append(f.pl.roleState.BagItems, rolestate.BagItem{
			Slot: f.pl.roleState.FreeBagSlot(2), ViewID: 2, ConfigID: "dummy_fill", Amount: 1,
		})
	}
	f.s.handlePickupDropItem(f.pl, makePickupCustom(1))
	fullFrames := f.take()
	if !hasCustomM1Code(fullFrames, 2, "8909") {
		t.Fatal("装备页满时拾取应回 m1[2,\"8909\"]")
	}
	if len(findOpFrames(fullFrames, 0x19)) != 0 || len(findOpFrames(fullFrames, 0x16)) != 0 {
		t.Fatal("满包不应发 0x19 或 0x16")
	}
	// 物品必须留在原格，箱子照常开着
	f.pl.openLoot.mu.Lock()
	_, stillInBox := f.pl.openLoot.slots[1]
	f.pl.openLoot.mu.Unlock()
	if !stillInBox || f.pl.openLoot != box {
		t.Fatal("满包时物品必须留在原格、箱子照常开着")
	}
	f.pl.roleState.BagItems = savedBag

	// 7. 单拾槽 2（yaopin_00100 x2）：入道具页、回 0x19(80,2) 与 m1[2,"8910"]
	f.s.handlePickupDropItem(f.pl, makePickupCustom(2))
	pick2 := f.take()
	if rem := findOpFrames(pick2, 0x19); len(rem) == 0 || binary.LittleEndian.Uint16(rem[0][1:3]) != 80 || binary.LittleEndian.Uint16(rem[0][3:5]) != 2 {
		t.Fatalf("应先发 0x19(80,2)")
	}
	if !hasCustomM1Code(pick2, 2, "8910") {
		t.Fatal("单拾应回 m1[2,\"8910\"]")
	}

	// 槽 1 的布衣拾取前的预览件：入包后实例属性必须与它一致
	box.mu.Lock()
	preview := box.slots[1]
	box.mu.Unlock()
	f.pl.combat.mu.Lock()
	liveLogic := f.pl.combat.live.logic
	f.pl.combat.mu.Unlock()

	// 8. 倒序全部拾取（4 -> 3 -> 2(稀疏空槽静默忽略) -> 1(最后一件拾空)）
	moneyBefore := f.pl.roleState.Money
	f.s.handlePickupDropItem(f.pl, makePickupCustom(4)) // 碎银 +500
	f.take()
	if f.pl.roleState.Money != moneyBefore+500 {
		t.Fatalf("碎银未入账: before=%d after=%d", moneyBefore, f.pl.roleState.Money)
	}
	f.s.handlePickupDropItem(f.pl, makePickupCustom(3)) // yaopin_00100 x3 自动叠堆成 5
	f.take()
	f.s.handlePickupDropItem(f.pl, makePickupCustom(2)) // 已空槽：必须静默忽略
	if emptySlotFrames := f.take(); len(emptySlotFrames) != 0 {
		t.Fatalf("空槽 m380 应静默忽略，got %d frames", len(emptySlotFrames))
	}
	f.s.handlePickupDropItem(f.pl, makePickupCustom(1)) // cloth_b0001 最后一件拾空
	lastFrames := f.take()

	// 验证药品叠堆成 5、装备入 ViewID=2
	medTotal, eqFound := 0, false
	for _, it := range f.pl.roleState.BagItems {
		if it.ConfigID == "yaopin_00100" && it.ViewID == 1 {
			medTotal += it.Amount
		}
		if it.ConfigID == "cloth_b0001" && it.ViewID == 2 {
			eqFound = true
		}
	}
	if medTotal != 5 || !eqFound {
		t.Fatalf("入包校验失败: medTotal=%d eqFound=%v", medTotal, eqFound)
	}
	// 装备入包后的实例属性与掉落箱预览一致（绑定是入包才落的，不计）
	for _, it := range f.pl.roleState.BagItems {
		if it.ConfigID != "cloth_b0001" {
			continue
		}
		traits := it.ItemTraits
		traits.Bind = 0
		if !reflect.DeepEqual(traits, preview.ItemTraits) {
			t.Fatalf("入包装备属性与预览不一致:\n 入包 %+v\n 预览 %+v", traits, preview.ItemTraits)
		}
	}
	// 验证拾空发 0x16(80)、LogicState 回服务端当前逻辑态、0x2D CanPick=0
	if del := findOpFrames(lastFrames, 0x16); len(del) != 1 || !bytes.Equal(del[0], []byte{0x16, 0x50, 0x00}) {
		t.Fatalf("拾空应发 0x16(80), got %v", del)
	}
	lastText := strings.Join(combatText(f.s, f.pl, f.monster, lastFrames), "\n")
	if !strings.Contains(lastText, fmt.Sprintf("LogicState=%d", liveLogic)) || !strings.Contains(lastText, "CanPick=0") {
		t.Fatalf("拾空缺少 LogicState=%d 或 CanPick=0:\n%s", liveLogic, lastText)
	}
	if f.pl.openLoot != nil {
		t.Fatal("拾空后 pl.openLoot 应清空")
	}

	// 验证拾空后按 DestroyTime1 (8s) 提前清尸（发 0x0E），不必等到 60s
	f.advance(8 * time.Second)
	f.s.CombatPump()
	if rm := findOpFrames(f.take(), 0x0E); len(rm) == 0 {
		t.Fatal("拾空后应在 DestroyTime1(8s) 提前发 0x0E 清尸")
	}
}

// TestLootAutoCloseAndExpire 验证所有自动关箱触发器与 DestroyTime2 到期随尸消失（不转公共）。
func TestLootAutoCloseAndExpire(t *testing.T) {
	resetLootTestGlobals(t)
	dir := t.TempDir()
	xmlPath := filepath.Join(dir, "drops.xml")
	if err := os.WriteFile(xmlPath, []byte(`<MonsterDrops><Package id="ClosePack"><Item id="yaopin_00100" min="1" max="1" prob="1.0" /></Package></MonsterDrops>`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NINEYIN_MONSTER_DROPS", xmlPath)

	openFresh := func(f *combatFixture) {
		t.Helper()
		f.s.handleNPCObjectRequest(f.pl, npcObjectRequest{ObjectID: f.monster.spawn.ObjectID, OwnerID: f.monster.spawn.OwnerID})
		f.take()
		if f.pl.openLoot == nil {
			t.Fatal("未能打开掉落箱")
		}
	}
	assertClosedWith16 := func(name string, f *combatFixture) {
		t.Helper()
		if f.pl.openLoot != nil {
			t.Fatalf("%s: openLoot 未清空", name)
		}
		if len(findOpFrames(f.take(), 0x16)) == 0 {
			t.Fatalf("%s: 未发 0x16(80) 关箱", name)
		}
	}

	f := newLootFixture(t, "5", map[string]string{
		"WorldDropID":  "ClosePack",
		"DestroyTime1": "10",
		"DestroyTime2": "40",
	}, true, false)
	t.Setenv("NINEYIN_LOOT_MODE", "always")
	killLootMonster(t, f)

	// 1. m382 手动关闭
	openFresh(f)
	f.s.handleCloseDropBox(f.pl)
	assertClosedWith16("m382", f)

	// 2. m15 行走打断 (state=7)
	openFresh(f)
	f.s.handleMovementUpload(f.pl, makeWalkCustom(float32(f.pl.roleState.Position[0]), float32(f.pl.roleState.Position[1]), float32(f.pl.roleState.Position[2])))
	assertClosedWith16("m15 walk", f)

	// 3. 0x0A 位移 > 0.3m 打断
	openFresh(f)
	moved := f.pl.roleState.Position
	moved[0] += 0.5
	f.s.absorbPlayerPosition(f.pl, moved)
	assertClosedWith16("0x0A move", f)
	f.pl.roleState.Position = [4]float64{100, 5, 200, 0}

	// 4. 同场景传送打断
	openFresh(f)
	f.pl.roleState.Resource = "born03"
	_ = f.s.transferPlayer(f.pl, sceneDestination{Config: `ini\scene\born03`, Resource: "born03", Position: [4]float64{100, 5, 200, 0}}, "test")
	assertClosedWith16("same-scene transfer", f)

	// 5. 施法打断
	openFresh(f)
	f.s.handleSkillCast(f.pl, castMessage(basicAttack, 100, 5, 200, 1.571, nil, 101, 5, 200))
	assertClosedWith16("skill cast", f)

	// 6. 打坐打断（上一步施法后玩家还在脱战过渡里：打坐会被准入校验拒绝、箱子不动——
	// 那是另一条用例 TestLootSitcrossCoordination 验的口径；这里先推完脱战回常态再打坐）
	f.advance(playerCalmDelay + time.Second)
	f.s.CombatPump()
	f.take()
	openFresh(f)
	f.s.handleSitcross(f.pl, entergen.CustomInbound{Values: []entergen.CustomInboundValue{{Type: 2, Int32: clientCustomSitCross}, {Type: 2, Int32: 1}}})
	assertClosedWith16("sitcross", f)

	// 7. 尸体 DestroyTime2(40s) 到期：先关观看者视图 0x16 再发 0x0E，掉落箱同步移除（不转全体可拾）
	openFresh(f)
	f.advance(40 * time.Second)
	f.s.CombatPump()
	expireFrames := f.take()
	idx16, idx0E := -1, -1
	for i, fr := range expireFrames {
		if len(fr) == 0 {
			continue
		}
		if fr[0] == 0x16 && idx16 < 0 {
			idx16 = i
		}
		if fr[0] == 0x0E && idx0E < 0 {
			idx0E = i
		}
	}
	if idx16 < 0 || idx0E < 0 || idx16 > idx0E {
		t.Fatalf("到期移除必须先 0x16 后 0x0E: idx16=%d idx0E=%d", idx16, idx0E)
	}
	if f.pl.openLoot != nil {
		t.Fatal("到期后 openLoot 应清空")
	}
	f.monster.mu.Lock()
	leftover := f.monster.loot
	f.monster.mu.Unlock()
	if leftover != nil {
		t.Fatal("到期后掉落箱必须销毁，绝不转全体可拾")
	}
}

// TestLootPlayerLeaveCleanup 验证玩家下线安全拆观看者，不发帧且无竞态。
func TestLootPlayerLeaveCleanup(t *testing.T) {
	resetLootTestGlobals(t)
	f := newLootFixture(t, "5", map[string]string{}, true, false)
	t.Setenv("NINEYIN_LOOT_MODE", "always")
	killLootMonster(t, f)
	f.s.handleNPCObjectRequest(f.pl, npcObjectRequest{ObjectID: f.monster.spawn.ObjectID, OwnerID: f.monster.spawn.OwnerID})
	f.take()
	if f.pl.openLoot == nil {
		t.Fatal("应已打开掉落箱")
	}
	box := f.pl.openLoot
	f.s.playerLeave(f.pl)
	if f.pl.openLoot != nil {
		t.Fatal("下线后 openLoot 应清空")
	}
	box.mu.Lock()
	vc := len(box.viewers)
	box.mu.Unlock()
	if vc != 0 {
		t.Fatalf("下线后观看者应归零，got %d", vc)
	}
	if len(f.take()) != 0 {
		t.Fatal("下线拆箱不应发帧")
	}
}

// TestGmLootAndDropRatioCommands 验证无目标玩家 echo 命令 gm loot 与 gm ratio drop。
func TestGmLootAndDropRatioCommands(t *testing.T) {
	resetLootTestGlobals(t)
	cfg := DefaultConfig()
	cfg.InnerAddr = "127.0.0.1"
	cfg.InnerPort = 0
	cfg.BroadPort = 0
	cfg.EchoAddr = "127.0.0.1"
	cfg.EchoPort = 0
	s := New(Options{Config: cfg, ManualTick: true})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	conn, err := net.DialTimeout("tcp", s.echo.ln.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	rd := bufio.NewReader(conn)
	rd.ReadString('\r')
	ask := func(line string) []string {
		t.Helper()
		conn.Write([]byte(line + "\r"))
		var out []string
		for {
			l, err := rd.ReadString('\r')
			if err != nil {
				t.Fatalf("%s: %v", line, err)
			}
			l = strings.TrimSpace(l)
			if l == ">end" {
				return out
			}
			if strings.HasPrefix(l, ">") {
				out = append(out, l[1:])
			}
		}
	}

	got := ask("gm loot")
	if len(got) != 1 || !strings.HasPrefix(got[0], "gm loot: mode=normal env=NINEYIN_LOOT_MODE:normal") {
		t.Fatalf("gm loot 读异常: %q", got)
	}
	if set := ask("gm loot always"); len(set) != 1 || set[0] != "gm loot: mode=always env=NINEYIN_LOOT_MODE:normal" {
		t.Fatalf("gm loot always 异常: %q", set)
	}
	if currentLootMode() != "always" {
		t.Fatalf("currentLootMode=%q, want always", currentLootMode())
	}
	if set := ask("gm loot reset"); len(set) != 1 || set[0] != "gm loot: mode=normal env=NINEYIN_LOOT_MODE:normal" {
		t.Fatalf("gm loot reset 异常: %q", set)
	}
	if bad := ask("gm loot bogus"); len(bad) != 1 || !strings.HasPrefix(bad[0], "usage: gm loot") {
		t.Fatalf("非法入参应回 usage: %q", bad)
	}

	if set := ask("gm ratio drop 2.5"); len(set) != 1 || set[0] != "gm ratio drop: 怪物掉落倍率=2.5" {
		t.Fatalf("gm ratio drop 2.5 异常: %q", set)
	}
	if dropRatio.Load() != 2500 {
		t.Fatalf("dropRatio=%d, want 2500", dropRatio.Load())
	}
	if rst := ask("gm ratio drop reset"); len(rst) != 1 || rst[0] != "gm ratio drop: 怪物掉落倍率=1" {
		t.Fatalf("gm ratio drop reset 异常: %q", rst)
	}

	// 验证重生延迟恒 >= 有效尸体停留 + 1s（含 DestroyTime2）。
	f := &npcFighter{spawn: npcfeed.Spawn{
		Monster:  true,
		Refresh:  15 * time.Second,
		Template: map[string]string{"DestroyTime1": "10", "DestroyTime2": "60"},
	}}
	if delay := npcRespawnDelayWithKeep(f, 60*time.Second); delay < 61*time.Second {
		t.Fatalf("带掉落重生延迟 %v 不应短于 DestroyTime2+1s (61s)", delay)
	}
}

// TestLootCloseRestoresLogicState 关箱把客户端逻辑态还原成服务端当前值：非战斗回 0
// （官服关箱簇），战斗中开箱的回 1——翻找态 104 只在线上下发，不动服务端战斗态。
// 警戒态（脱战落到的状态、常驻）进翻找的，官服关箱同样回 0（技能4 130.853、
// 挑战 493.312），服务端的警戒态一并收掉。
func TestLootCloseRestoresLogicState(t *testing.T) {
	resetLootTestGlobals(t)
	f := newLootFixture(t, "5", map[string]string{}, true, false)
	t.Setenv("NINEYIN_LOOT_MODE", "always")
	killLootMonster(t, f)
	for _, tc := range []struct{ logic, want, after int }{{logicNormal, 0, logicNormal}, {logicFighting, 1, logicFighting}, {logicWarning, 0, logicNormal}} {
		f.pl.combat.mu.Lock()
		f.pl.combat.live.ready = true
		f.pl.combat.live.logic = tc.logic
		f.pl.combat.mu.Unlock()
		f.s.handleNPCObjectRequest(f.pl, npcObjectRequest{ObjectID: f.monster.spawn.ObjectID, OwnerID: f.monster.spawn.OwnerID})
		if open := strings.Join(combatText(f.s, f.pl, f.monster, f.take()), "\n"); f.pl.openLoot == nil || !strings.Contains(open, "LogicState=104") {
			t.Fatalf("开箱应下发 LogicState=104:\n%s", open)
		}
		f.pl.combat.mu.Lock()
		during := f.pl.combat.live.logic
		f.pl.combat.mu.Unlock()
		if during != tc.logic {
			t.Fatalf("开箱不该改服务端逻辑态：%d → %d", tc.logic, during)
		}
		f.s.handleCloseDropBox(f.pl)
		closed := strings.Join(combatText(f.s, f.pl, f.monster, f.take()), "\n")
		if !strings.Contains(closed, fmt.Sprintf("LogicState=%d", tc.want)) {
			t.Fatalf("关箱后客户端逻辑态应为 %d:\n%s", tc.want, closed)
		}
		f.pl.combat.mu.Lock()
		after := f.pl.combat.live.logic
		f.pl.combat.mu.Unlock()
		if after != tc.after {
			t.Fatalf("关箱后服务端逻辑态应为 %d, got %d", tc.after, after)
		}
	}
}

// TestLootCloseAfterWarningDrawsAgainOnNextCast 击杀 → 脱战落警戒态 → 翻尸体，
// 全链：官服关箱簇回常态（技能 858.814：击杀 3s 后进警戒态、2.7s 后开箱、关箱
// LogicState=0；技能4 130.853 同形）；服务端的警戒态一并收掉——其后的常态出招
// 簇尾照旧补拔刀帧（停在警戒态的话就不补，客户端手上没武器）。
func TestLootCloseAfterWarningDrawsAgainOnNextCast(t *testing.T) {
	resetLootTestGlobals(t)
	f := newLootFixture(t, "5", map[string]string{}, true, false)
	t.Setenv("NINEYIN_LOOT_MODE", "always")
	killLootMonster(t, f)
	if got := strings.Join(f.pump(3*time.Second), " | "); !strings.Contains(got, "me:LogicState=2") {
		t.Fatalf("击杀 3s 后应落警戒态:\n got: %s", got)
	}
	if logic, _ := logicOf(f.pl); logic != logicWarning {
		t.Fatalf("开箱前应是警戒态: logic=%d", logic)
	}
	f.s.handleNPCObjectRequest(f.pl, npcObjectRequest{ObjectID: f.monster.spawn.ObjectID, OwnerID: f.monster.spawn.OwnerID})
	if open := wantText(combatText(f.s, f.pl, f.monster, f.take())); !strings.Contains(open, "me:LogicState=104") {
		t.Fatalf("开箱应下发 LogicState=104:\n got: %s", open)
	}
	f.s.handleCloseDropBox(f.pl)
	closed := wantText(combatText(f.s, f.pl, f.monster, f.take()))
	if !strings.HasPrefix(closed, "me:LogicState=0 | me:State=") {
		t.Fatalf("关箱簇应是 LogicState=0 → State=\"\"（官服 858.814）:\n got: %s", closed)
	}
	if logic, timing := logicOf(f.pl); logic != logicNormal || timing {
		t.Fatalf("关箱后应回常态且不带脱战计时: logic=%d timing=%t", logic, timing)
	}
	// 常态出招（无目标的群攻）：簇尾补拔刀帧。
	f.s.handleSkillCast(f.pl, castMessage(areaSkill, 100, 5, 200, 1.571, nil, 0, 0, 0))
	if got := wantText(combatText(f.s, f.pl, f.monster, f.take())); !strings.HasSuffix(got, "me:LogicState=2") {
		t.Fatalf("关箱后是常态，出招簇尾应补拔刀帧:\n got: %s", got)
	}
}

// TestLootPickupChecksDistanceAndCorpse m380 拾取前的基础状态检查（设计书 §3.4）：
// 服务端权威位已在交互距离外的客户端拾不到（按超距关箱处理，物品留格）；尸体已清掉
// 的箱子拾不到。
func TestLootPickupChecksDistanceAndCorpse(t *testing.T) {
	resetLootTestGlobals(t)
	f := newLootFixture(t, "5", map[string]string{}, true, false)
	t.Setenv("NINEYIN_LOOT_MODE", "always")
	killLootMonster(t, f)
	req := npcObjectRequest{ObjectID: f.monster.spawn.ObjectID, OwnerID: f.monster.spawn.OwnerID}
	f.s.handleNPCObjectRequest(f.pl, req)
	f.take()
	box := f.pl.openLoot
	if box == nil || box.itemCount() == 0 {
		t.Fatal("应已打开非空掉落箱")
	}
	before, count := len(f.pl.roleState.BagItems), box.itemCount()
	origin := f.pl.roleState.Position

	// 1. 权威位挪到 10m 外（不经位移上报，箱子还没被移动打断关掉）→ 超距关箱，物品留格
	far := origin
	far[0] += 10
	f.pl.roleState.Position = far
	f.s.handlePickupDropItem(f.pl, makePickupCustom(int32(lowestLootSlot(box))))
	frames := f.take()
	if len(f.pl.roleState.BagItems) != before || box.itemCount() != count || f.pl.openLoot != nil || len(findOpFrames(frames, 0x16)) == 0 {
		t.Fatalf("超距拾取应关箱且取不走物品: bag %d→%d 箱 %d→%d open=%v frames=%d",
			before, len(f.pl.roleState.BagItems), count, box.itemCount(), f.pl.openLoot != nil, len(frames))
	}

	// 2. 回到距离内重开；尸体已被清掉（到期移除）后客户端再来拾：静默收掉，不给物品
	f.pl.roleState.Position = origin
	f.s.handleNPCObjectRequest(f.pl, req)
	f.take()
	if f.pl.openLoot == nil {
		t.Fatal("应能重新打开")
	}
	f.s.clearNpcLoot(f.monster)
	if f.pl.openLoot != nil {
		t.Fatal("尸体清掉后应已拆箱")
	}
	f.pl.openLoot = box // 模拟客户端拿着已 detached 的旧箱子再拾（防御路径）
	f.s.handlePickupDropItem(f.pl, makePickupCustom(1))
	if f.pl.openLoot != nil || len(f.pl.roleState.BagItems) != before {
		t.Fatal("尸体已清的箱子不应再被拾取")
	}
}

func lowestLootSlot(box *npcLootBox) int {
	box.mu.Lock()
	defer box.mu.Unlock()
	slot := dropBoxCapacity + 1
	for s := range box.slots {
		slot = min(slot, s)
	}
	return slot
}

// TestLootCrossSceneTransferClosesBox 跨场景切图：0x0C 之前先关箱（关箱帧在 0x0C 前面）。
func TestLootCrossSceneTransferClosesBox(t *testing.T) {
	resetLootTestGlobals(t)
	prevGap := sceneSwitchGap
	sceneSwitchGap = time.Hour // 进场簇不在本用例里跑
	t.Cleanup(func() { sceneSwitchGap = prevGap })
	f := newLootFixture(t, "5", map[string]string{}, true, false)
	t.Setenv("NINEYIN_LOOT_MODE", "always")
	killLootMonster(t, f)
	f.s.handleNPCObjectRequest(f.pl, npcObjectRequest{ObjectID: f.monster.spawn.ObjectID, OwnerID: f.monster.spawn.OwnerID})
	f.take()
	if f.pl.openLoot == nil {
		t.Fatal("应已打开掉落箱")
	}
	dest := sceneDestination{Config: `ini\scene\born01`, Resource: "zz_loot_dest", Position: [4]float64{1, 2, 3, 0}}
	if err := f.s.transferPlayer(f.pl, dest, "test"); err != nil {
		t.Fatal(err)
	}
	frames := f.take()
	idx16, idx0C := -1, -1
	for i, fr := range frames {
		if len(fr) == 0 {
			continue
		}
		if fr[0] == 0x16 && idx16 < 0 {
			idx16 = i
		}
		if fr[0] == 0x0C && idx0C < 0 {
			idx0C = i
		}
	}
	if f.pl.openLoot != nil || idx16 < 0 || idx0C < 0 || idx16 > idx0C {
		t.Fatalf("切图应先关箱再发 0x0C: open=%v idx16=%d idx0C=%d", f.pl.openLoot != nil, idx16, idx0C)
	}
}

// TestLootBoxAddItemSplitsByStack 入箱分格：超过堆叠上限的量按 MaxAmount 一槽一组地拆，
// 箱满 16 格放不下就止于第 16 格；入箱不绑定（拾取绑定是入包才落）。
func TestLootBoxAddItemSplitsByStack(t *testing.T) {
	resetLootTestGlobals(t)
	f := newLootFixture(t, "5", nil, true, false)
	entry, ok := f.s.itemCatalogOf().Lookup("yaopin_00100")
	if !ok || entry.MaxAmount <= 1 {
		t.Skip("物品目录缺席或 yaopin_00100 不可堆叠")
	}
	box := &npcLootBox{corpse: f.monster, deathSeq: 1, slots: map[int]rolestate.BagItem{}}
	n := entry.MaxAmount
	if !f.s.lootBoxAddItem(box, "yaopin_00100", 2*n+5) {
		t.Fatal("入箱失败")
	}
	var got []int
	box.mu.Lock()
	for slot := 1; slot <= 3; slot++ {
		it := box.slots[slot]
		got = append(got, it.Amount)
		if it.Slot != slot || it.UID == "" || it.MaxAmount != n || it.ViewID != entry.ViewID {
			t.Fatalf("槽 %d 行形态异常: %+v", slot, it)
		}
	}
	bound, next := box.slots[1].Bind, box.nextSlot
	box.mu.Unlock()
	if !slices.Equal(got, []int{n, n, 5}) || next != 3 || bound != 0 {
		t.Fatalf("2×%d+5 应拆成三组 %v（槽号 1..3），入箱 Bind=%d", n, got, bound)
	}
	if f.s.lootBoxAddItem(box, "no_such_item", 1) || f.s.lootBoxAddItem(box, "yaopin_00100", 0) {
		t.Fatal("目录外物品 / 非正数量应拒收")
	}
	// 填到 15 格，再放需要 2 格的量：只收得下 1 格；满了之后整单拒收
	for box.nextSlot < dropBoxCapacity-1 {
		if !f.s.lootBoxAddItem(box, "yaopin_10100", 1) {
			t.Fatal("填箱失败")
		}
	}
	if !f.s.lootBoxAddItem(box, "yaopin_00100", 2*n) {
		t.Fatal("还剩 1 格应能收下 1 格")
	}
	box.mu.Lock()
	count, last := len(box.slots), box.slots[dropBoxCapacity].Amount
	box.mu.Unlock()
	if count != dropBoxCapacity || last != n {
		t.Fatalf("箱满时应止于第 16 格: count=%d last=%d", count, last)
	}
	if f.s.lootBoxAddItem(box, "yaopin_00100", 1) {
		t.Fatal("箱满应拒收")
	}
}

// TestLootOwnerDefault 归属缺省：脚本加了物品却没写归属时，有击杀者补成击杀者专属，
// 没有击杀者（无玩家来源的致死）就不限归属。单成员的 PickMember 无尾逗号，多成员带尾逗号。
func TestLootOwnerDefault(t *testing.T) {
	resetLootTestGlobals(t)
	f := newLootFixture(t, "5", map[string]string{}, true, false)
	t.Setenv("NINEYIN_LOOT_MODE", "always")
	world := &combatWorld{s: f.s}
	other := &Player{Conn1: 99, Conn2: 1, Name: "路人甲", State: PlOnline}

	unowned := f.s.generateNpcLoot(f.monster, nil, 1, f.monster.pos)
	if unowned == nil {
		t.Fatal("always 模式应产出掉落箱")
	}
	defer f.s.unregisterLootBox(unowned.helperID)
	if unowned.pickMemberString() != "" || !unowned.canPickDefault(other) {
		t.Fatal("没有击杀者的箱子应不限归属")
	}

	owned := f.s.generateNpcLoot(f.monster, f.pl, 2, f.monster.pos)
	if owned == nil {
		t.Fatal("always 模式应产出掉落箱")
	}
	defer f.s.unregisterLootBox(owned.helperID)
	if owned.pickMemberString() != "风应衍" || !owned.canPickDefault(f.pl) || owned.canPickDefault(other) {
		t.Fatalf("有击杀者应专属: member=%q", owned.pickMemberString())
	}
	handle := script.Handle{Kind: script.KindHelper, Helper: script.HelperDropBox, ID: owned.helperID}
	if !world.LootSetOwner(handle, []string{"甲", "", "乙", "甲"}, 2, 7) {
		t.Fatal("设置归属失败")
	}
	owned.mu.Lock()
	members, alloc, team := owned.pickMembers, owned.allocMode, owned.teamID
	owned.mu.Unlock()
	if owned.pickMemberString() != "甲,乙," || !slices.Equal(members, []string{"甲", "乙"}) || alloc != 2 || team != 7 {
		t.Fatalf("多人归属应去重、逗号拼接带尾逗号: %q %v alloc=%d team=%d", owned.pickMemberString(), members, alloc, team)
	}
	if world.LootSetOwner(script.Handle{Kind: script.KindHelper, Helper: script.HelperSkill, ID: owned.helperID}, []string{"丙"}, 0, 0) {
		t.Fatal("非掉落箱句柄应拒收")
	}
}

// TestLootCustomNpcScriptAndPickHook 特例脚本 drop/npc/<ConfigID> 优先于主脚本，且
// can_pick_dropbox 钩子说了算（设计书 §3.4）：这里让钩子只放行非归属者，归属者反被拒。
func TestLootCustomNpcScriptAndPickHook(t *testing.T) {
	resetLootTestGlobals(t)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "drop", "npc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "drop", "npc", "test_monster.lua"), []byte(`
-- 测试特例脚本：固定掉一组蓝药（主脚本在 always 下不会只掉这一组），拾取权交给钩子裁决。
function on_npc_drop(npc, killer, dropbox)
    nx_loot_set_owner(dropbox, { "风应衍" }, 0, 0)
    nx_loot_add_item(dropbox, "yaopin_10100", 4)
    return 0
end

function can_pick_dropbox(dropbox, player)
    if nx_string(nx_query_property(player, "Name") or "") == "路人乙" then return 1 end
    return 0
end
`), 0o644); err != nil {
		t.Fatal(err)
	}
	f := newLootFixture(t, "5", map[string]string{}, true, false)
	// 重建 Lua 宿主，脚本根指向上面的临时目录。
	t.Setenv("NINEYIN_LUA_DIR", root)
	f.s.luaOnce = sync.Once{}
	f.s.lua = nil
	t.Setenv("NINEYIN_LOOT_MODE", "always")
	killLootMonster(t, f)

	f.monster.mu.Lock()
	box := f.monster.loot
	f.monster.mu.Unlock()
	if box == nil || box.itemCount() != 1 {
		t.Fatalf("特例脚本应只掉 1 格，got %+v", box)
	}
	// pickMemberString 自己拿 box.mu：不能在持锁时调（sync.Mutex 不可重入，会自锁）。
	box.mu.Lock()
	id, amount := box.slots[1].ConfigID, box.slots[1].Amount
	box.mu.Unlock()
	member := box.pickMemberString()
	if id != "yaopin_10100" || amount != 4 || member != "风应衍" {
		t.Fatalf("特例脚本产出 = %s x%d member=%q", id, amount, member)
	}

	// 归属是风应衍，但钩子只放行路人乙。
	req := npcObjectRequest{ObjectID: f.monster.spawn.ObjectID, OwnerID: f.monster.spawn.OwnerID}
	f.s.handleNPCObjectRequest(f.pl, req)
	if f.pl.openLoot != nil || len(f.take()) != 0 {
		t.Fatal("can_pick_dropbox 返回 0：归属者也应被拒收")
	}
	// 路人乙必须登记进 s.players：钩子里 nx_query_property(player, "Name") 按句柄
	// （persistKey）反查玩家，没登记的裸 Player 解析不出名字，钩子只能返回 0。
	other := f.s.players.AddPlayer(99, 1, "")
	other.Name = "路人乙"
	other.State = PlOnline
	other.haveRoleState = true
	other.roleState.Position = f.pl.roleState.Position
	other.npcScene = f.scene
	f.s.handleNPCObjectRequest(other, req)
	if other.openLoot != box {
		t.Fatal("can_pick_dropbox 返回 1：非归属者应能开箱")
	}
	f.s.handleCloseDropBox(other)
	// 钩子同样管拾取：归属者（风应衍，钩子对其返回 0）拿着开着的箱子也拾不走。
	f.pl.openLoot = box
	f.s.handlePickupDropItem(f.pl, makePickupCustom(1))
	if box.itemCount() != 1 {
		t.Fatal("钩子未放行的玩家不应拾走物品")
	}
	if f.pl.openLoot != box {
		t.Fatal("被钩子拒收的拾取不应把归属者的箱子关掉")
	}
}

// TestLootBoxItemsNotBoundBeforePickup 掉落箱里的拾取绑定件不带 BindStatus=1：客户端
// form_itembind_manager.lua 见已绑定就不再弹「拾取后绑定」确认；绑定在入包那一步才落。
func TestLootBoxItemsNotBoundBeforePickup(t *testing.T) {
	resetLootTestGlobals(t)
	dir := t.TempDir()
	xmlPath := filepath.Join(dir, "drops.xml")
	// yaopin 系多数逻辑包 BindType 非 1；这里用脚本钩子直接往箱里塞一件绑定件来验口径。
	if err := os.WriteFile(xmlPath, []byte(`<MonsterDrops><Package id="BindPack">
	  <Item id="yaopin_00100" min="1" max="1" prob="1.0"/>
	</Package></MonsterDrops>`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NINEYIN_MONSTER_DROPS", xmlPath)
	f := newLootFixture(t, "5", map[string]string{"WorldDropID": "BindPack"}, true, false)
	t.Setenv("NINEYIN_LOOT_MODE", "always")
	killLootMonster(t, f)
	f.monster.mu.Lock()
	box := f.monster.loot
	f.monster.mu.Unlock()
	if box == nil {
		t.Fatal("应生成掉落箱")
	}
	box.mu.Lock()
	for slot, it := range box.slots {
		if it.Bind != 0 {
			t.Fatalf("槽 %d 的 %s 在箱里就带 Bind=%d（应在入包时才绑）", slot, it.ConfigID, it.Bind)
		}
	}
	box.mu.Unlock()

	// 开箱行帧里的 BindStatus 也必须是 0。
	f.s.handleNPCObjectRequest(f.pl, npcObjectRequest{ObjectID: f.monster.spawn.ObjectID, OwnerID: f.monster.spawn.OwnerID})
	open := f.take()
	viewText := strings.Join(combatText(f.s, f.pl, f.monster, viewFramesOnly(open)), "\n")
	if strings.Contains(viewText, "BindStatus=1") {
		t.Fatalf("掉落箱行帧不应带 BindStatus=1:\n%s", viewText)
	}
}

// viewFramesOnly 只留视图行帧，包成 combatText 能解的 0x10 x=1 形态：
// [0x10][x=1][obj u16 高位补 0][own u16 高位补 0][n u16][归档]（属性数在偏移 10，
// 属性归档从偏移 12 起——与 ObjectPropertyFrame 布局一致）。
func viewFramesOnly(frames [][]byte) [][]byte {
	var out [][]byte
	for _, fr := range frames {
		if len(fr) < 7 || fr[0] != 0x18 {
			continue
		}
		wrapped := make([]byte, 12, 12+len(fr)-7)
		wrapped[0], wrapped[1] = 0x10, 1
		binary.LittleEndian.PutUint32(wrapped[2:], uint32(binary.LittleEndian.Uint16(fr[1:3])))
		binary.LittleEndian.PutUint32(wrapped[6:], uint32(binary.LittleEndian.Uint16(fr[3:5])))
		binary.LittleEndian.PutUint16(wrapped[10:], binary.LittleEndian.Uint16(fr[5:7]))
		wrapped = append(wrapped, fr[7:]...)
		out = append(out, wrapped)
	}
	return out
}

// TestLootRollbackKeepsViewers 入包失败回滚时，箱上的其他观看者不能丢：修复前在入包前就
// 清空了 viewers，回滚只还回拾取者本人。
func TestLootRollbackKeepsViewers(t *testing.T) {
	resetLootTestGlobals(t)
	dir := t.TempDir()
	xmlPath := filepath.Join(dir, "drops.xml")
	if err := os.WriteFile(xmlPath, []byte(`<MonsterDrops><Package id="RbPack">
	  <Item id="cloth_b0001" min="1" max="1" prob="1.0"/>
	</Package></MonsterDrops>`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NINEYIN_MONSTER_DROPS", xmlPath)
	f := newLootFixture(t, "5", map[string]string{"WorldDropID": "RbPack"}, true, false)
	t.Setenv("NINEYIN_LOOT_MODE", "always")
	killLootMonster(t, f)
	req := npcObjectRequest{ObjectID: f.monster.spawn.ObjectID, OwnerID: f.monster.spawn.OwnerID}
	f.s.handleNPCObjectRequest(f.pl, req)
	f.take()
	f.monster.mu.Lock()
	box := f.monster.loot
	f.monster.mu.Unlock()
	if box == nil || f.pl.openLoot != box {
		t.Fatal("应已打开掉落箱")
	}
	// 第二位观看者（组队同看的形态）。
	other := &Player{Conn1: 99, Conn2: 1, Name: "风应衍", State: PlOnline, haveRoleState: true}
	other.roleState.Position = f.pl.roleState.Position
	other.npcScene = f.scene
	box.mu.Lock()
	box.viewers[persistKey(other.Conn1, other.Conn2)] = other
	box.mu.Unlock()
	other.openLoot = box

	// 填满装备页 → 拾取装备入包失败回滚。
	saved := append([]rolestate.BagItem(nil), f.pl.roleState.BagItems...)
	for f.pl.roleState.FreeBagSlot(2) != 0 {
		f.pl.roleState.BagItems = append(f.pl.roleState.BagItems, rolestate.BagItem{Slot: f.pl.roleState.FreeBagSlot(2), ViewID: 2, ConfigID: "dummy_fill", Amount: 1})
	}
	f.s.handlePickupDropItem(f.pl, makePickupCustom(1))
	if !hasCustomM1Code(f.take(), 2, "8909") {
		t.Fatal("满包应回 m1[2,8909]")
	}
	box.mu.Lock()
	_, itemBack := box.slots[1]
	viewers := len(box.viewers)
	box.mu.Unlock()
	if !itemBack || viewers != 2 {
		t.Fatalf("回滚后物品应留格且两位观看者都在: itemBack=%v viewers=%d", itemBack, viewers)
	}
	f.pl.roleState.BagItems = saved
}

// TestLootOpenMirrorsSelectedTarget 开箱下发 AutoSelectObject 的同时镜像 combat.selected：
// 开箱瞬间被旁怪打中，autoSelectCombatTarget 见已选靶就不切走。
func TestLootOpenMirrorsSelectedTarget(t *testing.T) {
	resetLootTestGlobals(t)
	f := newLootFixture(t, "5", map[string]string{}, true, false)
	t.Setenv("NINEYIN_LOOT_MODE", "always")
	killLootMonster(t, f)
	want := uint64(f.monster.spawn.ObjectID) | uint64(f.monster.spawn.OwnerID)<<32
	f.pl.combat.mu.Lock()
	f.pl.combat.selected = 0
	f.pl.combat.mu.Unlock()
	f.s.handleNPCObjectRequest(f.pl, npcObjectRequest{ObjectID: f.monster.spawn.ObjectID, OwnerID: f.monster.spawn.OwnerID})
	f.take()
	f.pl.combat.mu.Lock()
	got := f.pl.combat.selected
	f.pl.combat.mu.Unlock()
	if got != want {
		t.Fatalf("开箱后 combat.selected=%#x，应为尸体 %#x", got, want)
	}
}

// TestLootDeadCorpseSelectSkipsPause 点任何已死亡的 NPC 尸体（含已拾空 / 无掉落的）紧随的
// m431 都不发 m25 skill_pause：尸体不是可攻击目标，锁输入 5 秒只会卡住摸尸。
func TestLootDeadCorpseSelectSkipsPause(t *testing.T) {
	resetLootTestGlobals(t)
	f := newLootFixture(t, "5", map[string]string{}, true, false)
	t.Setenv("NINEYIN_LOOT_MODE", "always")
	killLootMonster(t, f)
	// 把箱子清掉，模拟已拾空 / 无掉落的死尸体。
	f.s.clearNpcLoot(f.monster)
	f.take()
	f.s.handleNPCSelectTarget(f.pl, makeSelectTargetCustom(f.monster.spawn.ObjectID, f.monster.spawn.OwnerID))
	for _, msg := range parseCustomFrames(f.take()) {
		if len(msg.Values) > 0 && msg.Values[0].Int32 == 25 {
			t.Fatal("点已死亡尸体（无掉落箱）的 m431 不应发 m25 skill_pause")
		}
	}
	// 活怪照旧发 m25：同场景再摆一只没打过的怪。
	alive := f.monster.spawn
	alive.ObjectID, alive.OwnerID = f.monster.spawn.ObjectID+0x100, f.monster.spawn.OwnerID+0x100
	alive.X += 3
	live := f.s.fighterFor(f.scene, alive)
	f.s.handleNPCSelectTarget(f.pl, makeSelectTargetCustom(live.spawn.ObjectID, live.spawn.OwnerID))
	if !hasCustomPause(f.take()) {
		t.Fatal("点活怪的 m431 应照旧发 m25 skill_pause")
	}
	// owner 不匹配的尸体号不算（防拿别的场景同号对象绕过）。
	f.pl.combat.mu.Lock()
	staged := f.pl.combat.staged
	f.pl.combat.staged = nil
	f.pl.combat.mu.Unlock()
	f.s.handleNPCSelectTarget(f.pl, makeSelectTargetCustom(f.monster.spawn.ObjectID, f.monster.spawn.OwnerID^0xFFFF))
	if !hasCustomPause(f.take()) {
		t.Fatal("owner 不匹配时不应当作尸体跳过 m25")
	}
	f.pl.combat.mu.Lock()
	f.pl.combat.staged = staged
	f.pl.combat.mu.Unlock()
}

func hasCustomPause(frames [][]byte) bool {
	for _, msg := range parseCustomFrames(frames) {
		if len(msg.Values) > 0 && msg.Values[0].Int32 == 25 {
			return true
		}
	}
	return false
}

// TestLootSitcrossCoordination 摸尸与打坐互斥：打坐中开箱先规范退坐（服务端停掉回血回蓝，
// 且发 m24(41) 退坐动作）；战斗/脱战过渡中请求打坐被拒时，开着的掉落箱不能被误关。
func TestLootSitcrossCoordination(t *testing.T) {
	resetLootTestGlobals(t)
	f := newLootFixture(t, "5", map[string]string{}, true, false)
	t.Setenv("NINEYIN_LOOT_MODE", "always")
	killLootMonster(t, f)
	req := npcObjectRequest{ObjectID: f.monster.spawn.ObjectID, OwnerID: f.monster.spawn.OwnerID}
	// 脱战已完毕（打死怪后过了 5s），玩家坐下。
	f.advance(6 * time.Second)
	f.s.CombatPump()
	f.take()
	f.s.handleSitcross(f.pl, entergen.CustomInbound{Values: []entergen.CustomInboundValue{{Type: 2, Int32: clientCustomSitCross}, {Type: 2, Int32: 1}}})
	if sit := strings.Join(combatText(f.s, f.pl, f.monster, f.take()), "\n"); !strings.Contains(sit, "LogicState=102") {
		t.Fatalf("应进入打坐态:\n%s", sit)
	}
	// 打坐中摸尸：退坐动作 m24(41) 先行，随后才是开箱簇与 LogicState=104。
	f.s.handleNPCObjectRequest(f.pl, req)
	open := strings.Join(combatText(f.s, f.pl, f.monster, f.take()), "\n")
	if idxExit, idxOpen := strings.Index(open, "m24(me,i:41,"), strings.Index(open, "LogicState=104"); idxExit < 0 || idxOpen < 0 || idxExit > idxOpen {
		t.Fatalf("打坐中开箱应先退坐再进翻找态:\n%s", open)
	}
	f.pl.combat.mu.Lock()
	logic := f.pl.combat.live.logic
	f.pl.combat.mu.Unlock()
	if logic != logicNormal || f.pl.openLoot == nil {
		t.Fatalf("退坐后服务端逻辑态应为 0 且箱已打开: logic=%d open=%v", logic, f.pl.openLoot != nil)
	}
	// 站起来回血回蓝不再发生（sitTickLocked 看 logic）。
	f.pl.combat.mu.Lock()
	regen := f.s.sitTickLocked(f.pl, &f.pl.combat, 100)
	f.pl.combat.mu.Unlock()
	if len(regen) != 0 {
		t.Fatalf("已退坐不应再结算打坐回复: %v", regen)
	}

	// 战斗/脱战过渡中请求打坐：被拒，且开着的掉落箱保持不动、零关箱帧。
	f.s.handleNPCObjectRequest(f.pl, req)
	f.take()
	if f.pl.openLoot == nil {
		t.Fatal("前置：箱应已打开")
	}
	f.pl.combat.mu.Lock()
	f.pl.combat.live.fightAt = f.clock.Add(-time.Second)
	f.pl.combat.mu.Unlock()
	f.s.handleSitcross(f.pl, entergen.CustomInbound{Values: []entergen.CustomInboundValue{{Type: 2, Int32: clientCustomSitCross}, {Type: 2, Int32: 1}}})
	if frames := f.take(); len(frames) != 0 {
		t.Fatalf("打坐被拒不应发任何帧（含关箱帧）: %d 帧\n%s", len(frames), strings.Join(combatText(f.s, f.pl, f.monster, frames), "\n"))
	}
	if f.pl.openLoot == nil {
		t.Fatal("打坐被拒不得把开着的掉落箱关掉")
	}
}

// TestLootMoneyNotSplitByMaxAmount 金钱掉落物（add_money_item*）的 Amount 是铜币数额：入箱
// 不按 MaxAmount 拆成多格，拾取时整额入账。
func TestLootMoneyNotSplitByMaxAmount(t *testing.T) {
	resetLootTestGlobals(t)
	f := newLootFixture(t, "5", nil, true, false)
	box := &npcLootBox{corpse: f.monster, slots: map[int]rolestate.BagItem{}}
	cat := f.s.itemCatalogOf()
	if _, ok := cat.Lookup("add_money_item00001"); !ok {
		t.Skip("物品目录无 add_money_item00001")
	}
	if !f.s.lootBoxAddItem(box, "add_money_item00001", 5000) {
		t.Fatal("金钱入箱失败")
	}
	box.mu.Lock()
	count, amount := len(box.slots), box.slots[1].Amount
	box.mu.Unlock()
	if count != 1 || amount != 5000 {
		t.Fatalf("金钱应单格整额 5000，got %d 格 amount=%d", count, amount)
	}
}

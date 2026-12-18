package fssoloworld

// loot.go 怪物掉落与拾取系统（docs/official/怪物掉落与拾取系统设计书.md）：
//
//	职责边界  Go 侧只做薄内核——协议帧（0x2D/0x15/0x18/0x19/0x16/m378/m1）、
//	          掉落箱容器与视口状态机、只读数据索引（多源掉落表 + O(1) 装备/药品
//	          兜底池）、GM 全局热参数载体（gm loot + gm ratio drop）。
//	          全部掉落业务规则（资格/优先级/掉率/等级映射/品质权重/拾取归属）
//	          由 Lua 脚本（lua/drop/monster_drop.lua 及可选特例脚本）驱动。
//	锁序纪律  绝不持 f.mu 或 box.mu 调用 Lua VM 或 sendToClient；箱内物品先经
//	          预检再删槽发帧；箱空/清尸/重生/切图/下线统一拆观看者视图。

import (
	"encoding/xml"
	"fmt"
	"math"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/config"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/equipdata"
	"github.com/lizhanyin/9yin-server-go/internal/itembox"
	"github.com/lizhanyin/9yin-server-go/internal/itemdata"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
	"github.com/lizhanyin/9yin-server-go/internal/script"
)

const (
	// viewportDropBox 怪物掉落箱视口编号（VIEWPORT_DROP_BOX=80，官服抓包实证）。
	viewportDropBox uint16 = 80
	// dropBoxCapacity 掉落箱最大格数（0x15 ServerCreateView cap=16）。
	dropBoxCapacity = 16

	// clientCustomPickupDropItem C2S m380 单格拾取 [380, int(slot)]（1 基格号）。
	clientCustomPickupDropItem int32 = 380
	// clientCustomCloseDropBox C2S m382 手动关闭掉落箱。
	clientCustomCloseDropBox int32 = 382

	// logicGather LS_GATHER（logicstate_define.lua=104，蹲地翻找逻辑态）。
	logicGather byte = 104
	// lootGatherState 蹲地翻找动作名（tiaozhan.txt:13842 实证）。
	lootGatherState = "interact017"

	// monsterDropsEnv / monsterDropsRel 九阴怪物掉落表显式覆盖 env 与数据根相对路径。
	monsterDropsEnv = "NINEYIN_MONSTER_DROPS"
	monsterDropsRel = "ini/Drop/monster_drops.xml"
)

var (
	// corpseLootKeep 带掉落物尸体的缺省停留时长（对齐 tiaozhan.txt 59.1–60.3s 实证）。
	corpseLootKeep = rule.Duration("Loot", "CorpseLootKeep", "MS", 60*time.Second, "带掉落物尸体的缺省停留时长（对齐 tiaozhan.txt 59.1–60.3s 实证）")
	// lootOpenMaxDistance 点击尸体开箱的最大交互距离（米；超距回 m1[1,"8932"]）。
	lootOpenMaxDistance = rule.Float("Loot", "OpenMaxDistance", "Value", 4.5, "点击尸体开箱的最大交互距离（米；超距回 m1[1,\"8932\"]）")
	// lootMoveCloseThreshold 开箱期间位移超过此阈值自动关箱（米）。
	lootMoveCloseThreshold = rule.Float("Loot", "MoveCloseThreshold", "Value", 0.3, "开箱期间位移超过此阈值自动关箱（米）")
)

// lootRandFloat 掉落随机源（0..1，测试可替换）。
var lootRandFloat = rand.Float64

// ---- GM 全局掉落策略热参数（gm loot） ----

var lootModeOverride atomic.Value // string: "" 表示跟随 env；否则 "normal"|"always"|"off"

func parseLootMode(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "normal", "always", "off":
		return strings.ToLower(strings.TrimSpace(raw)), true
	}
	return "", false
}

// lootModeEnvDefault 读取 NINEYIN_LOOT_MODE（缺省 normal；兼容 NINEYIN_LOOT=off）。
func lootModeEnvDefault() string {
	if mode, ok := parseLootMode(os.Getenv("NINEYIN_LOOT_MODE")); ok {
		return mode
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv("NINEYIN_LOOT")), "off") {
		return "off"
	}
	return "normal"
}

// currentLootMode 当前生效的掉落模式（热覆写 > env 缺省）。
func currentLootMode() string {
	if v, ok := lootModeOverride.Load().(string); ok && v != "" {
		return v
	}
	return lootModeEnvDefault()
}

func setLootModeHot(mode string) {
	lootModeOverride.Store(mode)
}

func resetLootModeHot() {
	lootModeOverride.Store("")
}

// dropRatioFloat 当前怪物掉落概率倍率（千分比 → float64，缺省 1.0）。
func dropRatioFloat() float64 {
	v := dropRatio.Load()
	if v <= 0 {
		return 1.0
	}
	return float64(v) / 1000.0
}

// gmLootCommand gm loot [normal|always|off|reset]：无目标玩家全局掉落策略热切。
func (e *EchoConsole) gmLootCommand(nc net.Conn, fields []string) {
	const usage = ">usage: gm loot [normal|always|off|reset]\r"
	def := lootModeEnvDefault()
	switch len(fields) {
	case 1:
		fmt.Fprintf(nc, ">gm loot: mode=%s env=NINEYIN_LOOT_MODE:%s（normal=适中偏保守 / always=必掉 / off=关闭）\r",
			currentLootMode(), def)
	case 2:
		arg := strings.ToLower(strings.TrimSpace(fields[1]))
		if arg == "reset" {
			resetLootModeHot()
			fmt.Fprintf(nc, ">gm loot: mode=%s env=NINEYIN_LOOT_MODE:%s\r", currentLootMode(), def)
			e.srv.trace("gm loot: reset -> %s", currentLootMode())
		} else if mode, ok := parseLootMode(arg); ok {
			setLootModeHot(mode)
			fmt.Fprintf(nc, ">gm loot: mode=%s env=NINEYIN_LOOT_MODE:%s\r", mode, def)
			e.srv.trace("gm loot: mode=%s", mode)
		} else {
			fmt.Fprint(nc, usage)
		}
	default:
		fmt.Fprint(nc, usage)
	}
	fmt.Fprint(nc, ">end\r")
}

// ---- 多源掉落表查表器（monster_drops.xml → item_boxes.xml → ini/Drop/*.xml） ----

type monsterDropItem struct {
	ID     string
	Min    int
	Max    int
	Prob   float64 // 0..1（未标默认 1.0）
	Weight int
}

type monsterDropGroup struct {
	Rolls int
	Items []monsterDropItem
}

type monsterDropPack struct {
	ID     string
	Items  []monsterDropItem
	Groups []monsterDropGroup
}

type monsterDropsTable struct {
	source string
	packs  map[string]monsterDropPack
}

type monsterDropItemXML struct {
	ID     string   `xml:"id,attr"`
	Min    int      `xml:"min,attr"`
	Max    int      `xml:"max,attr"`
	Prob   *float64 `xml:"prob,attr"`
	Weight int      `xml:"weight,attr"`
}

type monsterDropGroupXML struct {
	Rolls int                  `xml:"rolls,attr"`
	Items []monsterDropItemXML `xml:"Item"`
}

type monsterDropPackXML struct {
	ID     string                `xml:"id,attr"`
	Items  []monsterDropItemXML  `xml:"Item"`
	Groups []monsterDropGroupXML `xml:"Group"`
}

type monsterDropsDocXML struct {
	XMLName xml.Name             `xml:"MonsterDrops"`
	Packs   []monsterDropPackXML `xml:"Package"`
}

func parseMonsterDropsXML(data []byte, source string) (*monsterDropsTable, error) {
	var doc monsterDropsDocXML
	if err := xml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	tbl := &monsterDropsTable{
		source: source,
		packs:  make(map[string]monsterDropPack, len(doc.Packs)),
	}
	for _, p := range doc.Packs {
		key := strings.ToLower(strings.TrimSpace(p.ID))
		if key == "" {
			continue
		}
		pack := monsterDropPack{ID: p.ID}
		for _, it := range p.Items {
			id := strings.TrimSpace(it.ID)
			if id == "" {
				continue
			}
			lo, hi := it.Min, it.Max
			if lo < 1 {
				lo = 1
			}
			if hi < lo {
				hi = lo
			}
			prob := 1.0
			if it.Prob != nil {
				prob = *it.Prob
			}
			pack.Items = append(pack.Items, monsterDropItem{ID: id, Min: lo, Max: hi, Prob: prob, Weight: it.Weight})
		}
		for _, g := range p.Groups {
			rolls := g.Rolls
			if rolls < 1 {
				rolls = 1
			}
			grp := monsterDropGroup{Rolls: rolls}
			for _, it := range g.Items {
				id := strings.TrimSpace(it.ID)
				if id == "" || it.Weight <= 0 {
					continue
				}
				lo, hi := it.Min, it.Max
				if lo < 1 {
					lo = 1
				}
				if hi < lo {
					hi = lo
				}
				grp.Items = append(grp.Items, monsterDropItem{ID: id, Min: lo, Max: hi, Weight: it.Weight})
			}
			if len(grp.Items) > 0 {
				pack.Groups = append(pack.Groups, grp)
			}
		}
		tbl.packs[key] = pack
	}
	return tbl, nil
}

func (t *monsterDropsTable) roll(dropID string, ratio float64, rnd func() float64) ([]script.LootEntry, bool) {
	if t == nil || rnd == nil {
		return nil, false
	}
	pack, ok := t.packs[strings.ToLower(strings.TrimSpace(dropID))]
	if !ok {
		return nil, false
	}
	var out []script.LootEntry
	for _, it := range pack.Items {
		effProb := it.Prob
		if effProb < 1.0 {
			effProb = math.Min(1.0, math.Max(0, effProb*ratio))
		}
		if effProb <= 0 {
			continue
		}
		if effProb < 1.0 && rnd() > effProb {
			continue
		}
		amt := it.Min
		if spread := it.Max - it.Min + 1; spread > 1 {
			amt += int(rnd() * float64(spread))
			amt = clampInt(amt, it.Min, it.Max)
		}
		out = append(out, script.LootEntry{ConfigID: it.ID, Amount: amt})
	}
	for _, g := range pack.Groups {
		total := 0
		for _, it := range g.Items {
			total += it.Weight
		}
		if total <= 0 {
			continue
		}
		for r := 0; r < g.Rolls; r++ {
			cursor := int(rnd() * float64(total))
			picked := g.Items[len(g.Items)-1]
			for _, it := range g.Items {
				cursor -= it.Weight
				if cursor < 0 {
					picked = it
					break
				}
			}
			amt := picked.Min
			if spread := picked.Max - picked.Min + 1; spread > 1 {
				amt += int(rnd() * float64(spread))
				amt = clampInt(amt, picked.Min, picked.Max)
			}
			out = append(out, script.LootEntry{ConfigID: picked.ID, Amount: amt})
		}
	}
	return out, true
}

var (
	monsterDropsMu    sync.Mutex
	monsterDropsKey   string
	monsterDropsCache *monsterDropsTable
)

// entries 包内全部静态条目（直落项 + 权重组内各项，数量取 Min）：不经掷点，供
// 「包里有没有合法九阴物品」判定。包不存在返回 nil。
func (t *monsterDropsTable) entries(dropID string) []script.LootEntry {
	if t == nil {
		return nil
	}
	pack, ok := t.packs[strings.ToLower(strings.TrimSpace(dropID))]
	if !ok {
		return nil
	}
	out := make([]script.LootEntry, 0, len(pack.Items)+len(pack.Groups))
	for _, it := range pack.Items {
		out = append(out, script.LootEntry{ConfigID: it.ID, Amount: it.Min})
	}
	for _, g := range pack.Groups {
		for _, it := range g.Items {
			out = append(out, script.LootEntry{ConfigID: it.ID, Amount: it.Min})
		}
	}
	return out
}

func resolveMonsterDropsTable() *monsterDropsTable {
	explicit := strings.TrimSpace(os.Getenv(monsterDropsEnv))
	dataRoot := strings.TrimSpace(os.Getenv("NINEYIN_DATA_ROOT"))
	key := explicit + "\x00" + dataRoot
	monsterDropsMu.Lock()
	defer monsterDropsMu.Unlock()
	if key == monsterDropsKey {
		return monsterDropsCache
	}
	monsterDropsKey = key
	monsterDropsCache = nil
	var candidates []string
	if explicit != "" {
		candidates = []string{explicit}
	} else {
		if root := npcfeed.ResolveRoot(); root != "" {
			candidates = append(candidates, filepath.Join(root, filepath.FromSlash(monsterDropsRel)))
		}
		for _, dir := range []string{"Res", "../Res", "../../Res", "testdata", "../testdata", "../../testdata"} {
			candidates = append(candidates, filepath.Join(dir, filepath.FromSlash(monsterDropsRel)))
		}
	}
	for _, p := range candidates {
		raw, err := res.ReadFile(p)
		if err != nil {
			continue
		}
		if tbl, perr := parseMonsterDropsXML(raw, p); perr == nil {
			monsterDropsCache = tbl
			return tbl
		}
	}
	return nil
}

// filterValidLoot 逐条经 itemdata 过滤非九阴目录物品（条目顺序与数量原样保留）。
// 第二返回值 = 入参里至少有一条合法九阴条目（空入参恒 false）：掉落包「配置里有货、
// 本次概率没中」时产出为空但 known=true，调用方据此不让脚本回落随机兜底。
func (s *Server) filterValidLoot(entries []script.LootEntry) ([]script.LootEntry, bool) {
	if len(entries) == 0 {
		return nil, false
	}
	cat := s.itemCatalogOf()
	if cat == nil {
		return nil, false
	}
	out := make([]script.LootEntry, 0, len(entries))
	for _, e := range entries {
		if e.ConfigID == "" || e.Amount <= 0 {
			continue
		}
		if _, ok := cat.Lookup(e.ConfigID); !ok {
			continue
		}
		out = append(out, e)
	}
	return out, len(out) > 0
}

// lootRollTable 多源掉落表查表（优先级：monster_drops.xml → item_boxes.xml <Package> →
// 兼容旧 ini/Drop/*.xml 经 itemdata 严格过滤）。
//
// 第二返回值 = 「该掉落包有真实配置且含合法九阴条目」：概率全未中时产出为空但
// 仍返回 true——脚本收到空表即停，不回落随机兜底。只有包不存在、或包内条目全不在
// 九阴目录（如黑金物品）时才返回 false，由 Lua 兜底。
func (s *Server) lootRollTable(dropID string) ([]script.LootEntry, bool) {
	dropID = strings.TrimSpace(dropID)
	if dropID == "" {
		return nil, false
	}
	// 1. 九阴怪物掉落配置 ini/Drop/monster_drops.xml
	if tbl := resolveMonsterDropsTable(); tbl != nil {
		if rows, hit := tbl.roll(dropID, dropRatioFloat(), lootRandFloat); hit {
			if valid, known := s.filterValidLoot(rows); known {
				return valid, true
			}
			// 本次概率全没中：产出为空。包的静态条目里有合法九阴物品才算「有真实
			// 配置」（不落兜底）；整包全是不在九阴目录的 ID 则继续往下找。
			if _, configured := s.filterValidLoot(tbl.entries(dropID)); configured {
				return nil, true
			}
		}
	}
	// 2. ini/Item/item_boxes.xml 的 <Package> 精确命中（严禁回落 Fallback）
	if boxTbl, err := itemBoxTable(); err == nil && boxTbl != nil {
		if entries := boxTbl.Pack(dropID); len(entries) > 0 {
			grants := itembox.Roll(entries, lootRandFloat)
			raw := make([]script.LootEntry, 0, len(grants))
			for _, g := range grants {
				raw = append(raw, script.LootEntry{ConfigID: g.Item, Amount: g.Amount})
			}
			if valid, known := s.filterValidLoot(raw); known {
				return valid, true
			}
			// 概率全没中：包的静态条目里有合法九阴物品才算「有真实配置」。
			static := make([]script.LootEntry, 0, len(entries))
			for _, e := range entries {
				static = append(static, script.LootEntry{ConfigID: e.Item, Amount: max(e.Min, 1)})
			}
			if _, configured := s.filterValidLoot(static); configured {
				return nil, true
			}
		}
	}
	// 3. 兼容旧 ini/Drop/*.xml（严格经 itemdata 过滤黑金等非九阴物品）。只认直落表
	// World_Drop_Simple / Spec_Drop_Simple（PackageID → ItemID/ItemNum/Probability）；
	// 组落链 Complex → Drop_Team → Drop_Item 未接（仓内这几张是黑金数据，与九阴
	// 怪物 WorldDropID 交集为 0，设计书 §1.1）。
	if legacy := resolveLegacyDropTable(); legacy != nil {
		if rows, ok := legacy.roll(dropID, dropRatioFloat(), lootRandFloat); ok {
			if valid, known := s.filterValidLoot(rows); known {
				return valid, true
			}
			if _, configured := s.filterValidLoot(legacy.entries(dropID)); configured {
				return nil, true
			}
		}
	}
	return nil, false
}

type legacyDropRow struct {
	itemID string
	num    int
	prob   float64
}

type legacyDropTable struct {
	packs map[string][]legacyDropRow
}

var (
	legacyDropMu    sync.Mutex
	legacyDropKey   string
	legacyDropCache *legacyDropTable
)

func resolveLegacyDropTable() *legacyDropTable {
	key := strings.TrimSpace(os.Getenv("NINEYIN_DATA_ROOT"))
	legacyDropMu.Lock()
	defer legacyDropMu.Unlock()
	if legacyDropCache != nil && legacyDropKey == key {
		return legacyDropCache
	}
	legacyDropKey = key
	root := npcfeed.ResolveRoot()
	tbl := &legacyDropTable{packs: map[string][]legacyDropRow{}}
	if root != "" {
		for _, name := range []string{"World_Drop_Simple.xml", "Spec_Drop_Simple.xml"} {
			p := filepath.Join(root, "ini", "Drop", name)
			doc, err := config.LoadObjectFile(p)
			if err != nil {
				continue
			}
			for _, row := range doc.Rows {
				if pkg, r, ok := parseLegacyDropRow(row); ok {
					tbl.packs[pkg] = append(tbl.packs[pkg], r)
				}
			}
		}
	}
	legacyDropCache = tbl
	return tbl
}

// parseLegacyDropRow 直落表一行（World_Drop_Simple / Spec_Drop_Simple）→ 包键与条目。
// Probability 是 0..1 的小数（fsgame DropModule.RollDrop 同口径：rnd <= Probability
// 过门）；缺席或解不动 = 必掉。
func parseLegacyDropRow(row map[string]string) (string, legacyDropRow, bool) {
	pkg := strings.ToLower(strings.TrimSpace(row["PackageID"]))
	itemID := strings.TrimSpace(row["ItemID"])
	if pkg == "" || itemID == "" {
		return "", legacyDropRow{}, false
	}
	num, _ := strconv.Atoi(strings.TrimSpace(row["ItemNum"]))
	r := legacyDropRow{itemID: itemID, num: max(num, 1), prob: 1.0}
	if raw := strings.TrimSpace(row["Probability"]); raw != "" {
		if v, err := strconv.ParseFloat(raw, 64); err == nil {
			r.prob = v
		}
	}
	return pkg, r, true
}

// entries 包内全部静态条目（不经掷点）：供「包里有没有合法九阴物品」判定。
func (t *legacyDropTable) entries(dropID string) []script.LootEntry {
	if t == nil || len(t.packs) == 0 {
		return nil
	}
	rows, ok := t.packs[strings.ToLower(strings.TrimSpace(dropID))]
	if !ok {
		return nil
	}
	out := make([]script.LootEntry, 0, len(rows))
	for _, r := range rows {
		out = append(out, script.LootEntry{ConfigID: r.itemID, Amount: r.num})
	}
	return out
}

func (t *legacyDropTable) roll(dropID string, ratio float64, rnd func() float64) ([]script.LootEntry, bool) {
	if t == nil || len(t.packs) == 0 || rnd == nil {
		return nil, false
	}
	rows, ok := t.packs[strings.ToLower(strings.TrimSpace(dropID))]
	if !ok || len(rows) == 0 {
		return nil, false
	}
	var out []script.LootEntry
	for _, r := range rows {
		eff := r.prob
		if eff < 1.0 {
			eff = math.Min(1.0, math.Max(0, eff*ratio))
		}
		if eff <= 0 || (eff < 1.0 && rnd() > eff) {
			continue
		}
		out = append(out, script.LootEntry{ConfigID: r.itemID, Amount: r.num})
	}
	return out, true
}

// ---- O(1) 装备兜底池与红蓝药兜底池（进程级懒建一次） ----

// lootEquipWhitelist 常规装备部位白名单（强制排除宝物/时装/修为书/内功装/面具等）。
var lootEquipWhitelist = map[string]bool{
	"Weapon":     true,
	"ShotWeapon": true,
	"Cloth":      true,
	"Pants":      true,
	"Shoes":      true,
	"Hat":        true,
	"Wrist":      true,
	"Leg":        true,
	"Necklace":   true,
	"Earring":    true,
	"Fingerring": true,
}

type equipLootPool struct {
	eqCat   *equipdata.Catalog
	itemCat *itemdata.Catalog
	buckets [12][7][]string // [grade 0..11][color 1..6]
}

var (
	equipPoolMu    sync.Mutex
	equipPoolCache *equipLootPool
)

func (s *Server) equipLootPoolOf() *equipLootPool {
	eqCat := s.equipCatalogOf()
	itemCat := s.itemCatalogOf()
	if eqCat == nil || itemCat == nil {
		return nil
	}
	equipPoolMu.Lock()
	defer equipPoolMu.Unlock()
	if equipPoolCache != nil && equipPoolCache.eqCat == eqCat && equipPoolCache.itemCat == itemCat {
		return equipPoolCache
	}
	pool := &equipLootPool{eqCat: eqCat, itemCat: itemCat}
	var preferred [12][7][]string
	var fallback [12][7][]string
	eqCat.Each(func(item equipdata.Item) bool {
		if !lootEquipWhitelist[item.EquipType] {
			return true
		}
		if strings.TrimSpace(item.ValidTime) != "" || strings.TrimSpace(item.EquipConditionID) != "" {
			return true
		}
		if item.ColorLevel < 1 || item.ColorLevel > 6 {
			return true
		}
		grade := item.Grade()
		if grade < 0 || grade > 11 {
			return true
		}
		// 只问「在不在物品目录」：走索引（Has），不逐行回读——装备目录两三万件
		// 远超行缓存上限，逐个 Lookup 每件都是一次整档重读。
		if !itemCat.Has(item.ConfigID) {
			return true
		}
		if item.EquipDrop || item.IsMarketItem {
			preferred[grade][item.ColorLevel] = append(preferred[grade][item.ColorLevel], item.ConfigID)
		} else {
			fallback[grade][item.ColorLevel] = append(fallback[grade][item.ColorLevel], item.ConfigID)
		}
		return true
	})
	for g := 0; g < 12; g++ {
		for c := 1; c <= 6; c++ {
			list := preferred[g][c]
			if len(list) == 0 {
				list = fallback[g][c]
			}
			if len(list) > 1 {
				sort.Strings(list)
			}
			pool.buckets[g][c] = list
		}
	}
	equipPoolCache = pool
	return pool
}

func (p *equipLootPool) pick(grade, colorLevel int, rnd func() float64) (string, bool) {
	if p == nil || rnd == nil {
		return "", false
	}
	grade = clampInt(grade, 0, 11)
	colorLevel = clampInt(colorLevel, 1, 6)
	pickFrom := func(g, c int) (string, bool) {
		list := p.buckets[g][c]
		if len(list) == 0 {
			return "", false
		}
		idx := int(rnd() * float64(len(list)))
		if idx >= len(list) {
			idx = len(list) - 1
		}
		return list[idx], true
	}
	// 回退次序（设计书 §4.2「先向低品质、再向邻品级（±1, ±2…）就近回退，保证不空手」）：
	// 第一轮每个品级都只从目标品质向低品质找——同品级找到即止，否则按 ±1, ±2… 找邻品级；
	// 这一轮绝不越级拿更高品质。整轮落空（目标品质及以上邻品级都没有）才第二轮兜底拿
	// 更高品质，同样先同品级后邻品级、先近后远。
	searches := []func(int) (string, bool){
		func(g int) (string, bool) { // 目标品质及以下
			for c := colorLevel; c >= 1; c-- {
				if id, ok := pickFrom(g, c); ok {
					return id, true
				}
			}
			return "", false
		},
		func(g int) (string, bool) { // 更高品质（就近向上）
			for c := colorLevel + 1; c <= 6; c++ {
				if id, ok := pickFrom(g, c); ok {
					return id, true
				}
			}
			return "", false
		},
	}
	for _, search := range searches {
		if id, ok := search(grade); ok {
			return id, true
		}
		for d := 1; d < 12; d++ {
			if grade-d >= 0 {
				if id, ok := search(grade - d); ok {
					return id, true
				}
			}
			if grade+d < 12 {
				if id, ok := search(grade + d); ok {
					return id, true
				}
			}
		}
	}
	return "", false
}

type medicineLootPool struct {
	itemCat *itemdata.Catalog
	hp      [16][]string // 1..15 阶
	mp      [16][]string // 1..15 阶
}

var (
	medPoolMu    sync.Mutex
	medPoolCache *medicineLootPool
)

// lootExcludedMedicinePrefixes 不进兜底池的药品族前缀：设计书 §4.3 列的 sns_yaopin_ /
// Gamety_ / item_wmd_，外加 sns_medicine_——它各项筛选都与标准药同形（ToolItem /
// ItemType 1 / ViewID 1 / yaopinhp1 14 阶），但不属于设计书点名的那 29 件标准红蓝药。
var lootExcludedMedicinePrefixes = []string{"sns_yaopin_", "sns_medicine_", "gamety_", "item_wmd_"}

func isExcludedMedicineID(id string) bool {
	lower := strings.ToLower(strings.TrimSpace(id))
	for _, prefix := range lootExcludedMedicinePrefixes {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	// 活动变体：标准红蓝药是 yaopin_ + 五位数字（yaopin_00100..yaopin_11500）；
	// 更长的后缀（yaopin_005001）或带字母尾（yaopin_00900_b）都不是。
	if strings.HasPrefix(lower, "yaopin_") && len(lower) != len("yaopin_00100") {
		return true
	}
	return false
}

func (s *Server) medicineLootPoolOf() *medicineLootPool {
	itemCat := s.itemCatalogOf()
	if itemCat == nil {
		return nil
	}
	medPoolMu.Lock()
	defer medPoolMu.Unlock()
	if medPoolCache != nil && medPoolCache.itemCat == itemCat {
		return medPoolCache
	}
	pool := &medicineLootPool{itemCat: itemCat}
	itemCat.EachByType("ItemUse", func(def *itemdata.Definition) {
		if def.Int("ViewID") != 1 { // 设计书 §4.3：ViewID == 1 且 Script == ToolItem 且 ItemType ∈ {1, 2}
			return
		}
		if def.Script() != "ToolItem" {
			return
		}
		it := def.ItemType()
		if it != 1 && it != 2 {
			return
		}
		if isExcludedMedicineID(def.ID()) {
			return
		}
		if logic, ok := def.Logic(); ok && logic.BindType == 1 {
			return
		}
		us, ok := def.UseSkill()
		if !ok || us.SkillLevel < 1 || us.SkillLevel > 15 {
			return
		}
		switch us.SkillID {
		case "yaopinhp1":
			pool.hp[us.SkillLevel] = append(pool.hp[us.SkillLevel], def.ID())
		case "yaopinmp1":
			pool.mp[us.SkillLevel] = append(pool.mp[us.SkillLevel], def.ID())
		}
	})
	for tier := 1; tier <= 15; tier++ {
		if len(pool.hp[tier]) > 1 {
			sort.Strings(pool.hp[tier])
		}
		if len(pool.mp[tier]) > 1 {
			sort.Strings(pool.mp[tier])
		}
	}
	medPoolCache = pool
	return pool
}

func (p *medicineLootPool) pick(kind string, tier int, rnd func() float64) (string, bool) {
	if p == nil || rnd == nil {
		return "", false
	}
	var table *[16][]string
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "hp":
		table = &p.hp
	case "mp":
		table = &p.mp
	default:
		return "", false
	}
	tier = clampInt(tier, 1, 15)
	pickTier := func(t int) (string, bool) {
		list := table[t]
		if len(list) == 0 {
			return "", false
		}
		idx := int(rnd() * float64(len(list)))
		if idx >= len(list) {
			idx = len(list) - 1
		}
		return list[idx], true
	}
	if id, ok := pickTier(tier); ok {
		return id, true
	}
	for d := 1; d < 15; d++ {
		if tier-d >= 1 {
			if id, ok := pickTier(tier - d); ok {
				return id, true
			}
		}
		if tier+d <= 15 {
			if id, ok := pickTier(tier + d); ok {
				return id, true
			}
		}
	}
	return "", false
}

// ---- 运行态掉落箱与 Lua HelperDropBox ----

type npcLootBox struct {
	mu          sync.Mutex
	corpse      *npcFighter
	item        *itemBoxSession // 非空＝礼盒开出来的箱（corpse 为空；itemboxopen.go）
	deathSeq    int
	pos         [4]float64
	pickMembers []string
	ownerSet    map[string]bool
	allocMode   int
	teamID      uint64
	slots       map[int]rolestate.BagItem // 1..16 稀疏槽位，拾取后不重排
	nextSlot    int
	viewers     map[uint64]*Player
	helperID    uint64
}

// pickMemberString 序列化 PickMember 宽串属性：
// 单人（非组队且仅 1 人）绝不带尾逗号（客户端 is_in_pick_member_list 整串匹配）；
// 组队（teamID!=0 或多人）逗号拼接（与官服 tiaozhan.txt:13109 对齐）。
func (b *npcLootBox) pickMemberString() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.pickMembers) == 0 {
		return ""
	}
	if b.teamID == 0 && len(b.pickMembers) == 1 {
		return b.pickMembers[0]
	}
	return strings.Join(b.pickMembers, ",") + ","
}

func (b *npcLootBox) itemCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.slots)
}

func (b *npcLootBox) canPickDefault(pl *Player) bool {
	if pl == nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.ownerSet) == 0 {
		return true
	}
	return b.ownerSet[pl.Name]
}

// dropboxObject 掉落箱在 Lua VM 里的 HelperDropBox 对象视图。
type dropboxObject struct {
	s   *Server
	box *npcLootBox
}

func (o *dropboxObject) Type() int      { return int(script.KindHelper) }
func (o *dropboxObject) Config() string { return o.box.corpse.spawn.ConfigID }
func (o *dropboxObject) Set(string, script.Value) bool {
	return false
}
func (o *dropboxObject) Query(name string) (script.Value, bool) {
	switch name {
	case "Count":
		return script.Int(int64(o.box.itemCount())), true
	case "PickMember":
		return script.String(o.box.pickMemberString()), true
	case "AllocMode":
		o.box.mu.Lock()
		v := o.box.allocMode
		o.box.mu.Unlock()
		return script.Int(int64(v)), true
	case "TeamID":
		o.box.mu.Lock()
		v := o.box.teamID
		o.box.mu.Unlock()
		return script.Int(int64(v)), true
	case "Corpse":
		return script.Ref(npcHandle(o.box.corpse)), true
	}
	return script.Nil(), false
}

func (s *Server) registerLootBox(box *npcLootBox) script.Handle {
	id := s.nextID()
	box.helperID = id
	s.lootMu.Lock()
	if s.lootBoxes == nil {
		s.lootBoxes = map[uint64]*npcLootBox{}
	}
	s.lootBoxes[id] = box
	s.lootMu.Unlock()
	return script.Handle{Kind: script.KindHelper, Helper: script.HelperDropBox, ID: id}
}

func (s *Server) unregisterLootBox(id uint64) {
	if id == 0 {
		return
	}
	s.lootMu.Lock()
	delete(s.lootBoxes, id)
	s.lootMu.Unlock()
}

func (s *Server) lootBoxByHandle(id uint64) *npcLootBox {
	s.lootMu.Lock()
	box := s.lootBoxes[id]
	s.lootMu.Unlock()
	return box
}

// ---- script.LootHost 实现（combatWorld） ----

var _ script.LootHost = (*combatWorld)(nil)

func (w *combatWorld) LootRollTable(dropID string) ([]script.LootEntry, bool) {
	return w.s.lootRollTable(dropID)
}

func (w *combatWorld) LootPickEquip(grade, colorLevel int) (string, bool) {
	return w.s.equipLootPoolOf().pick(grade, colorLevel, lootRandFloat)
}

func (w *combatWorld) LootPickMedicine(kind string, tier int) (string, bool) {
	return w.s.medicineLootPoolOf().pick(kind, tier, lootRandFloat)
}

func (w *combatWorld) LootItemValid(configID string) bool {
	if configID == "" {
		return false
	}
	_, ok := w.s.itemCatalogOf().Lookup(configID)
	return ok
}

func (w *combatWorld) LootGetParam(key string) (script.Value, bool) {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "mode":
		return script.String(currentLootMode()), true
	case "ratio":
		return script.Float(dropRatioFloat()), true
	}
	return script.Nil(), false
}

func (w *combatWorld) LootAddItem(dropbox script.Handle, configID string, amount int) bool {
	if dropbox.Kind != script.KindHelper || dropbox.Helper != script.HelperDropBox || configID == "" || amount <= 0 {
		return false
	}
	box := w.s.lootBoxByHandle(dropbox.ID)
	if box == nil {
		return false
	}
	return w.s.lootBoxAddItem(box, configID, amount)
}

func (w *combatWorld) LootSetOwner(dropbox script.Handle, members []string, allocMode int, teamID uint64) bool {
	if dropbox.Kind != script.KindHelper || dropbox.Helper != script.HelperDropBox {
		return false
	}
	box := w.s.lootBoxByHandle(dropbox.ID)
	if box == nil {
		return false
	}
	clean := make([]string, 0, len(members))
	owners := make(map[string]bool, len(members))
	for _, m := range members {
		if m = strings.TrimSpace(m); m != "" && !owners[m] {
			owners[m] = true
			clean = append(clean, m)
		}
	}
	box.mu.Lock()
	box.pickMembers = clean
	box.ownerSet = owners
	box.allocMode = allocMode
	box.teamID = teamID
	box.mu.Unlock()
	return true
}

func (w *combatWorld) LootHasScript(key string) bool {
	lua := w.s.combatLua()
	if lua == nil || lua.vm == nil {
		return false
	}
	return lua.vm.HasScript(key)
}

// lootBoxAddItem 实例化物品并加入掉落箱（分配 1..16 格；宝物入箱即烙权威行，
// 拾取入包见已烙跳过重掷）。可堆叠物按模板行 MaxAmount 一槽一组地分格；箱满时
// 放得下几格收几格并留痕。返回是否至少放进了一格。
// 绑定不在这里做：拾取绑定是「入包即绑」，由入包链 grantBagItemTraits / grantItemUnits 落。
func (s *Server) lootBoxAddItem(box *npcLootBox, configID string, amount int) bool {
	entry, ok := s.itemCatalogOf().Lookup(configID)
	if !ok || amount <= 0 {
		return false
	}
	// 箱已满就不做白工（宝物烙印要掷点）。
	box.mu.Lock()
	full := box.nextSlot >= dropBoxCapacity
	box.mu.Unlock()
	if full {
		return false
	}
	traits := s.itemTraitsOf(configID)
	if traits.ColorLevel == 0 {
		traits.ColorLevel = entry.ColorLevel
	}
	base := rolestate.BagItem{
		ConfigID:   configID,
		ItemType:   entry.ItemType,
		MaxAmount:  entry.MaxAmount,
		ViewID:     entry.ViewID,
		EquipType:  entry.EquipType,
		Photo:      entry.Photo,
		ItemTraits: traits,
	}
	s.treasureStamp(&base)

	perSlot := amount
	// 金钱掉落物（add_money_item* / DropMoneyItem）的 Amount 是铜币数额而非堆叠件数，
	// 不按 MaxAmount 拆格。
	if !isMoneyLootItem(s.itemCatalogOf(), configID) && entry.MaxAmount > 0 && perSlot > entry.MaxAmount {
		perSlot = entry.MaxAmount
	}
	for remaining := amount; remaining > 0; {
		take := min(remaining, perSlot)
		item := base
		item.Amount = take
		box.mu.Lock()
		if box.nextSlot >= dropBoxCapacity {
			box.mu.Unlock()
			s.trace("loot: %s x%d 入箱只放下 %d 件（箱满 16 格），其余丢弃", configID, amount, amount-remaining)
			break
		}
		box.nextSlot++
		item.Slot = box.nextSlot
		item.UID = fmt.Sprintf("loot_%x_%d_%d", box.corpse.spawn.ObjectID, box.deathSeq, item.Slot)
		box.slots[item.Slot] = item
		box.mu.Unlock()
		remaining -= take
	}
	return true
}

// warmLootIndexes 在进入 Lua 50ms 调用预算前预热全部只读目录与 O(1) 分桶池，
// 避免首次击杀的冷装载耗时触发 VM context deadline exceeded 禁用脚本。
func (s *Server) warmLootIndexes() {
	s.itemCatalogOf()
	s.equipCatalogOf()
	s.equipLootPoolOf()
	s.medicineLootPoolOf()
	s.treasureTables()
	_, _ = itemBoxTable() // ini/Item/item_boxes.xml（近 7 千箱的大档）：首杀前解析完，不占 VM 预算
	resolveMonsterDropsTable()
	resolveLegacyDropTable()
}

// lootHook 取掉落钩子的脚本函数：特例脚本 drop/npc/<ConfigID> 定义了该钩子就用它，
// 否则用主脚本 drop/monster_drop；都没有（或 VM 不可用）返回 nil。
func (s *Server) lootHook(configID, hook string) *script.Func {
	lua := s.combatLua()
	if lua == nil || lua.vm == nil {
		return nil
	}
	// 特例脚本只对 drop/npc/ 目录里真有的号去取。每只怪的每次击杀 / 开箱 / 拾取都会走到
	// 这里：先查脚本清单，没有的号不去读盘，也不留「脚本缺席」痕（manifest.go 口径）。
	if configID = strings.ToLower(strings.TrimSpace(configID)); configID != "" {
		if custom := "drop/npc/" + configID; slices.Contains(lua.vm.Scripts("drop/npc"), custom) {
			if fn := lua.vm.Function(custom, hook); fn != nil {
				return fn
			}
		}
	}
	return lua.vm.Function("drop/monster_drop", hook)
}

// ---- 击杀生成与归属校验 ----

// generateNpcLoot 怪物死亡时调用 Lua on_npc_drop(npc, killer, dropbox) 生成掉落箱。
// 绝不持 f.mu 调用；无产出时自动注销临时句柄并返回 nil。
func (s *Server) generateNpcLoot(f *npcFighter, killer *Player, deathSeq int, pos [4]float64) *npcLootBox {
	if currentLootMode() == "off" {
		return nil
	}
	lua := s.combatLua()
	if lua == nil || lua.vm == nil {
		return nil
	}
	s.warmLootIndexes()
	box := &npcLootBox{
		corpse:   f,
		deathSeq: deathSeq,
		pos:      pos,
		slots:    map[int]rolestate.BagItem{},
		viewers:  map[uint64]*Player{},
	}
	handle := s.registerLootBox(box)

	// 副本关 Boss：boss_drop 首档给尸体箱上货（clonereward.go；与脚本钩子
	// 叠加——脚本演出另有产物时两份都发）。
	for _, grant := range s.cloneBossLootGrants(f) {
		s.lootBoxAddItem(box, grant.ConfigID, grant.Amount)
	}

	hook := s.lootHook(f.spawn.ConfigID, "on_npc_drop")
	if hook == nil && box.itemCount() == 0 {
		s.unregisterLootBox(handle.ID)
		return nil
	}
	if hook != nil {
		killerVal := script.Nil()
		if killer != nil {
			killerVal = script.Ref(playerHandle(killer))
		}
		if _, err := hook.Call(script.Ref(npcHandle(f)), killerVal, script.Ref(handle)); err != nil {
			s.trace("loot: on_npc_drop failed npc=%s: %v", f.spawn.ConfigID, err)
		}
	}

	if box.itemCount() == 0 {
		s.unregisterLootBox(handle.ID)
		return nil
	}
	// 脚本加了物品却没写归属：按设计书 §0.3「未组队＝击杀者专属」补上，免得成了谁都能捡。
	// 没有击杀者（持续伤害等无玩家来源的致死）时不补，箱子不限归属。
	box.mu.Lock()
	if len(box.pickMembers) == 0 && killer != nil && killer.Name != "" {
		box.pickMembers = []string{killer.Name}
		box.ownerSet = map[string]bool{killer.Name: true}
	}
	box.mu.Unlock()
	return box
}

// canPickLootBox 校验玩家是否有权打开/拾取掉落箱：
// 先查 Lua can_pick_dropbox(dropbox, player)（返回 1 放行 / 0 拒收），脚本没定义、
// VM 不可用或调用出错都走 Go 侧 ownerSet 默认校验。
func (s *Server) canPickLootBox(box *npcLootBox, pl *Player) bool {
	if box == nil || pl == nil {
		return false
	}
	if hook := s.lootHook(box.corpse.spawn.ConfigID, "can_pick_dropbox"); hook != nil {
		boxHandle := script.Handle{Kind: script.KindHelper, Helper: script.HelperDropBox, ID: box.helperID}
		if out, err := hook.Call(script.Ref(boxHandle), script.Ref(playerHandle(pl))); err == nil && len(out) > 0 {
			return out[0].Truthy() && out[0].Number() != 0
		}
	}
	return box.canPickDefault(pl)
}

// ---- 尸体查找 / 交互 / 开箱 / 拾取 / 关箱状态机 ----

// existingFighter 仅查场景中已存在的战斗体（不懒建，防止点击活怪或无战斗体对象误建）。
func (s *Server) existingFighter(scene string, objectID uint32) *npcFighter {
	if scene == "" || objectID == 0 {
		return nil
	}
	catalog := s.sceneNPCCatalog(scene)
	catalog.combatMu.Lock()
	f := catalog.combat[objectID]
	catalog.combatMu.Unlock()
	return f
}

// isDeadCorpse 目标是否一具已死亡的 NPC 尸体（含已拾空 / 无掉落的），或玩家当前正
// 打开的掉落箱尸体。点任何尸体紧随的 m431 都不该发 m25：尸体不是可攻击目标，
// 锁输入 5 秒只会让玩家在摸尸时按不出招。
func (s *Server) isDeadCorpse(pl *Player, targetID, targetOwner uint32) bool {
	if pl == nil || targetID == 0 {
		return false
	}
	if box := pl.openLoot; box != nil && box.corpse != nil &&
		box.corpse.spawn.ObjectID == targetID && box.corpse.spawn.OwnerID == targetOwner {
		return true
	}
	pl.npcMu.Lock()
	scene := pl.npcScene
	pl.npcMu.Unlock()
	f := s.existingFighter(scene, targetID)
	if f == nil || f.spawn.OwnerID != targetOwner {
		return false
	}
	return f.isDead()
}

// handleCorpseLootOpen 点击可拾取尸体（op=0x07 FuncID=0）直开 View 80 掉落箱（无读条）。
func (s *Server) handleCorpseLootOpen(pl *Player, f *npcFighter) {
	if pl == nil || f == nil || !pl.haveRoleState {
		return
	}
	f.mu.Lock()
	dead := f.dead
	box := f.loot
	f.mu.Unlock()
	if !dead || box == nil || box.itemCount() == 0 {
		return
	}
	if !s.canPickLootBox(box, pl) {
		s.trace("loot open: 非归属玩家拒收 npc=%s player=%s client=%d", f.spawn.ConfigID, pl.Name, pl.Conn1)
		return
	}
	// 距离校验：> 4.5m 回 m1[1,"8932"] "我需要再靠近点"（tiaozhan.txt:13651）。
	dist := math.Hypot(pl.roleState.Position[0]-box.pos[0], pl.roleState.Position[2]-box.pos[2])
	if dist > lootOpenMaxDistance {
		if frame, err := entergen.CustomMessageFrame(1, entergen.CustomInt(1), entergen.CustomString("8932")); err == nil {
			s.sendToClient(pl, frame)
		}
		return
	}
	// 幂等：同箱已打开直接返回（防同毫秒 0x07 + m431 重入重复发 0x15）。
	if pl.openLoot == box {
		return
	}
	if pl.openLoot != nil {
		s.closeCorpseLootBox(pl, true)
	}

	type slotItem struct {
		slot int
		item rolestate.BagItem
	}
	box.mu.Lock()
	if len(box.slots) == 0 {
		box.mu.Unlock()
		return
	}
	items := make([]slotItem, 0, len(box.slots))
	for slot, it := range box.slots {
		items = append(items, slotItem{slot: slot, item: it})
	}
	box.viewers[persistKey(pl.Conn1, pl.Conn2)] = pl
	box.mu.Unlock()

	sort.Slice(items, func(i, j int) bool { return items[i].slot < items[j].slot })
	// 打坐中摸尸：先规范退坐（停 sitTickLocked 回复），再切翻找态。
	s.exitSitcrossForAction(pl)
	pl.openLoot = box
	pl.openLootPos = pl.roleState.Position

	ident := pl.wireIdent().orFixed()
	// 1. 0x10 AutoSelectObject = corpse（镜像 combat.selected：开箱瞬间若被旁怪打中，
	// autoSelectCombatTarget 见已选靶就不会把目标切走）
	pl.combat.mu.Lock()
	pl.combat.selected = uint64(f.spawn.ObjectID) | uint64(f.spawn.OwnerID)<<32
	pl.combat.mu.Unlock()
	if fAuto, err := entergen.ObjectPropertyFrame(ident.objectID, ident.ownerID, 0, []entergen.IndexedProperty{
		entergen.NamedProperty("AutoSelectObject", entergen.ObjectValue(f.spawn.ObjectID, f.spawn.OwnerID)),
	}); err == nil {
		s.sendToClient(pl, fAuto)
	}
	// 2. m378 [playerObj, f32(corpse.x), f32(corpse.z)] 转向尸体
	if fTurn, err := entergen.CustomMessageFrame(378,
		entergen.CustomObject(ident.objectID, ident.ownerID),
		entergen.CustomFloat32(float32(box.pos[0])),
		entergen.CustomFloat32(float32(box.pos[2])),
	); err == nil {
		s.sendToClient(pl, fTurn)
	}
	// 3. 0x15 ServerCreateView(80, 16, 0) → 客户端自动弹 form_droppick
	if fView, err := entergen.CreateViewFrame(viewportDropBox, dropBoxCapacity, nil); err == nil {
		s.sendToClient(pl, fView)
	}
	// 4. 0x18 × N (+ 装备/宝物 0x11 target=1)
	for _, si := range items {
		push, err := entergen.ViewItemPushFrames(viewportDropBox, uint16(si.slot), si.item)
		if err != nil {
			s.trace("loot open: %s 槽 %d 行帧编码失败: %v", si.item.ConfigID, si.slot, err)
			continue
		}
		for _, frame := range push {
			s.sendToClient(pl, frame)
		}
	}
	// 5. LogicState=104 (LS_GATHER) + State="interact017"
	if fLS, err := entergen.ObjectPropertyFrame(ident.objectID, ident.ownerID, 0, []entergen.IndexedProperty{
		entergen.NamedProperty("LogicState", entergen.ByteValue(logicGather)),
	}); err == nil {
		s.sendToClient(pl, fLS)
	}
	if fSt, err := entergen.ObjectPropertyFrame(ident.objectID, ident.ownerID, 0, []entergen.IndexedProperty{
		entergen.NamedProperty("State", entergen.StringValue(lootGatherState)),
	}); err == nil {
		s.sendToClient(pl, fSt)
	}
	s.trace("loot open: npc=%s items=%d client=%d", f.spawn.ConfigID, len(items), pl.Conn1)
}

func isMoneyLootItem(cat *itemdata.Catalog, configID string) bool {
	if strings.HasPrefix(strings.ToLower(configID), "add_money_item") {
		return true
	}
	if entry, ok := cat.Lookup(configID); ok && entry.Script == "DropMoneyItem" {
		return true
	}
	return false
}

// lootBagFullFrame 官服满包提示 m1[2,"8909"]（物品保留原格不动）。
func lootBagFullFrame() ([]byte, error) {
	return entergen.CustomMessageFrame(1, entergen.CustomInt(2), entergen.CustomString("8909"))
}

// sendLootBagFull 回官服满包提示（直发；要并进战斗帧汇的用 lootBagFullFrame）。
func (s *Server) sendLootBagFull(pl *Player) {
	if frame, err := lootBagFullFrame(); err == nil {
		s.sendToClient(pl, frame)
	}
}

// handlePickupDropItem C2S m380 [380, int(slot)] 单格拾取（全部拾取由客户端倒序发 m380）。
func (s *Server) handlePickupDropItem(pl *Player, message entergen.CustomInbound) {
	if pl == nil || !pl.haveRoleState || len(message.Values) < 2 {
		return
	}
	slotVal, ok := message.Values[1].ExactInt32()
	if !ok || slotVal < 1 || slotVal > dropBoxCapacity {
		return
	}
	slot := int(slotVal)
	box := pl.openLoot
	if box == nil {
		return
	}
	if box.item != nil {
		s.pickItemBox(pl, box, slot) // 礼盒开出来的箱：不看尸体与距离（itemboxopen.go）
		return
	}
	// 基础状态检查（设计书 §3.4）：尸体还在、还挂着这只箱、玩家在交互距离内。移动
	// 打断靠位移上报关箱，这里再按服务端权威位核一次距离——不上报位移的客户端拾不到。
	corpse := box.corpse
	corpse.mu.Lock()
	attached := corpse.dead && corpse.loot == box
	corpse.mu.Unlock()
	if !attached {
		s.closeCorpseLootBox(pl, false)
		return
	}
	if math.Hypot(pl.roleState.Position[0]-box.pos[0], pl.roleState.Position[2]-box.pos[2]) > lootOpenMaxDistance {
		s.closeCorpseLootBox(pl, true)
		return
	}
	if !s.canPickLootBox(box, pl) {
		return
	}

	box.mu.Lock()
	item, exists := box.slots[slot]
	if !exists {
		box.mu.Unlock()
		return // 稀疏空槽静默忽略（客户端全拾倒序循环会扫到已空槽）
	}
	box.mu.Unlock()

	cat := s.itemCatalogOf()
	// ---- 分支 A：金钱掉落物（add_money_item*） ----
	if isMoneyLootItem(cat, item.ConfigID) {
		box.mu.Lock()
		cur, still := box.slots[slot]
		if !still {
			box.mu.Unlock()
			return
		}
		delete(box.slots, slot)
		emptied := len(box.slots) == 0
		viewers := snapshotLootViewersLocked(box, false)
		box.mu.Unlock()

		delta := int64(cur.Amount)
		pl.roleState.Money += delta
		var bagFrames [][]byte
		if fMoney, err := entergen.TaskMoneyFrame(pl.entergenIdentity(), pl.roleState.Money); err == nil {
			bagFrames = append(bagFrames, fMoney)
		}
		if fNotice, err := entergen.TaskMoneyNotice(delta); err == nil {
			bagFrames = append(bagFrames, fNotice)
		}
		s.finishLootPickup(pl, box, slot, cur, bagFrames, viewers, emptied, false)
		return
	}

	// ---- 分支 B：常规物品（装备/不可叠 vs 可堆叠） ----
	entry, hasEntry := cat.Lookup(item.ConfigID)
	viewID := item.ViewID
	if viewID < 1 || viewID > 4 {
		viewID = entry.ViewID
	}
	if viewID < 1 || viewID > 4 {
		viewID = 1
	}
	unstackable := viewID == 2 || !hasEntry || entry.MaxAmount <= 1

	// 容量预检（满包不删槽，原格保留）
	if unstackable {
		if pl.roleState.FreeBagSlot(viewID) == 0 {
			s.sendLootBagFull(pl)
			return
		}
	} else {
		newRows := bagRowsFor(entry, item.Amount-bagStackRoom(&pl.roleState, item.ConfigID, entry, item.Amount))
		if pl.roleState.FreeBagSlots(entry.ViewID) < newRows {
			s.sendLootBagFull(pl)
			return
		}
	}

	// 原子摘槽。观看者先只快照不清空：入包失败要原样回滚，清空放到 finishLootPickup
	// （拾空时在那里清）——提前清掉会让回滚只还回拾取者本人，其他观看者永久失联。
	box.mu.Lock()
	cur, still := box.slots[slot]
	if !still {
		box.mu.Unlock()
		return
	}
	delete(box.slots, slot)
	emptied := len(box.slots) == 0
	viewers := snapshotLootViewersLocked(box, false)
	box.mu.Unlock()

	rollback := func() {
		box.mu.Lock()
		box.slots[slot] = cur
		box.mu.Unlock()
		s.sendLootBagFull(pl)
	}
	var bagFrames [][]byte
	if unstackable {
		_, push, err := s.grantBagItemTraits(pl, cur.ConfigID, cur.Amount, viewID, cur.ItemTraits, func(bi *rolestate.BagItem) {
			if bi.ItemType == 0 {
				bi.ItemType = cur.ItemType
			}
			if bi.EquipType == "" {
				bi.EquipType = cur.EquipType
			}
			if bi.Photo == "" {
				bi.Photo = cur.Photo
			}
			if bi.MaxAmount == 0 {
				bi.MaxAmount = cur.MaxAmount
			}
		})
		if err != nil {
			rollback()
			return
		}
		bagFrames = push
	} else {
		okGrant := s.grantItemUnits(pl, cur.ConfigID, cur.Amount, "loot pickup", func(row rolestate.BagItem, id string) {
			if push, err := entergen.BagItemPushFrames(row); err == nil {
				bagFrames = append(bagFrames, push...)
			}
		})
		if !okGrant {
			rollback()
			return
		}
	}
	s.finishLootPickup(pl, box, slot, cur, bagFrames, viewers, emptied, true)
}

func snapshotLootViewersLocked(box *npcLootBox, clear bool) []*Player {
	out := make([]*Player, 0, len(box.viewers))
	for _, v := range box.viewers {
		if v != nil {
			out = append(out, v)
		}
	}
	if clear {
		box.viewers = map[uint64]*Player{}
	}
	return out
}

// finishLootPickup 拾取成功后的统一帧序发送、持久化与拾空收尾。
func (s *Server) finishLootPickup(pl *Player, box *npcLootBox, slot int, item rolestate.BagItem,
	bagFrames [][]byte, viewers []*Player, emptied bool, emitGotNotice bool) {
	// 1. 0x19 ViewRemove(80, slot) 通知所有观看者
	remFrame := entergen.ViewRemoveFrame(viewportDropBox, uint16(slot))
	for _, v := range viewers {
		if v.State == PlOnline {
			s.sendToClient(v, remFrame)
		}
	}
	// 2. 若拾空：清空观看者表，对全体观看者关箱（0x16 + LogicState 回战斗逻辑态 + State=""）
	if emptied {
		box.mu.Lock()
		box.viewers = map[uint64]*Player{}
		box.mu.Unlock()
		delFrame := entergen.DeleteViewFrame(viewportDropBox)
		for _, v := range viewers {
			if v.openLoot == box {
				v.openLoot = nil
			}
			if v.State == PlOnline {
				s.sendToClient(v, delFrame)
				s.sendLootCloseProps(v)
			}
		}
	}
	// 3. 给拾取者推背包帧 + 官服拾取获得提示 m1[2,"8910",configID,amount]
	for _, f := range bagFrames {
		s.sendToClient(pl, f)
	}
	if emitGotNotice {
		if notice, err := entergen.CustomMessageFrame(1,
			entergen.CustomInt(2),
			entergen.CustomString("8910"),
			entergen.CustomString(item.ConfigID),
			entergen.CustomInt(int32(item.Amount)),
		); err == nil {
			s.sendToClient(pl, notice)
		}
	}
	s.sendRoleSave(pl)

	// 4. 拾空：撤掉尸体 "DeadPickup" 光柱（0x2D CanPick=0），并从拾空时刻起按 DestroyTime1
	// （「无拾取物消失时间」）排一次提前清尸；原先按 DestroyTime2 排的移除 / 重生照旧，
	// 到点再触发时二次 0x0E 因视口簿记已清而不再下发。
	if emptied {
		f := box.corpse
		f.mu.Lock()
		match := f.loot == box
		if match {
			f.loot = nil
		}
		deathSeq := f.deathSeq
		f.mu.Unlock()
		s.unregisterLootBox(box.helperID)
		if match {
			if canPickZero, err := entergen.ServerAllPropFrame([]entergen.AllPropEntry{{
				ObjectID: f.spawn.ObjectID,
				OwnerID:  f.spawn.OwnerID,
				Props:    []entergen.IndexedProperty{entergen.NamedProperty("CanPick", entergen.ByteValue(0))},
			}}); err == nil && canPickZero != nil {
				s.npcBroadcast(f, canPickZero)
			}
			s.after(npcCorpseKeep(f), func() { s.npcCorpseRemove(f, deathSeq) })
		}
	}
}

// sendLootCloseProps 关箱属性帧：State 清空、LogicState 回服务端当前的战斗逻辑态。
// 翻找态（104）只在线上下发、不动服务端战斗逻辑态；非战斗时就是官服关箱簇的
// LogicState=0（技能4 133.945、挑战 493.312 等）。
//
//	警戒态进翻找的，官服关箱同样回 0（技能4 130.853 / 技能 858.814）——警戒态
//	本常驻、不自动回 0（combatcore.go playerCalm），翻完却回常态、不回落警戒态：
//	所以关箱时把服务端的警戒态一并收掉。
//	战斗中的玩家开箱关箱后仍回 1：官服样本里开箱前战斗都已结束（挑战 492.183
//	是击杀后 2.5s 从战斗态进的翻找），「对手还在时关箱」没有样本，沿用回 1；
//	脱战计时照旧走完。
func (s *Server) sendLootCloseProps(pl *Player) {
	logic := byte(logicNormal)
	pl.combat.mu.Lock()
	if pl.combat.live.ready {
		if pl.combat.live.logic == logicWarning {
			pl.combat.live.logic = logicNormal
		}
		logic = byte(pl.combat.live.logic)
	}
	pl.combat.mu.Unlock()
	ident := pl.wireIdent().orFixed()
	if fLS, err := entergen.ObjectPropertyFrame(ident.objectID, ident.ownerID, 0, []entergen.IndexedProperty{
		entergen.NamedProperty("LogicState", entergen.ByteValue(logic)),
	}); err == nil {
		s.sendToClient(pl, fLS)
	}
	if fSt, err := entergen.ObjectPropertyFrame(ident.objectID, ident.ownerID, 0, []entergen.IndexedProperty{
		entergen.NamedProperty("State", entergen.StringValue("")),
	}); err == nil {
		s.sendToClient(pl, fSt)
	}
}

// handleCloseDropBox C2S m382 手动关闭掉落箱。
func (s *Server) handleCloseDropBox(pl *Player) {
	s.closeCorpseLootBox(pl, true)
}

// closeCorpseLootBox 关闭玩家当前打开的掉落箱（notify=true 下发 LogicState=0、State=""、0x16(80)）。
func (s *Server) closeCorpseLootBox(pl *Player, notify bool) {
	if pl == nil || pl.openLoot == nil {
		return
	}
	if pl.openLoot.item != nil {
		s.closeItemBox(pl, notify) // 礼盒箱：没拾的直接入包 / 转邮件，箱子照扣（itemboxopen.go）
		return
	}
	box := pl.openLoot
	pl.openLoot = nil
	box.mu.Lock()
	delete(box.viewers, persistKey(pl.Conn1, pl.Conn2))
	box.mu.Unlock()
	if !notify || pl.State != PlOnline {
		return
	}
	s.sendLootCloseProps(pl)
	s.sendToClient(pl, entergen.DeleteViewFrame(viewportDropBox))
}

// clearNpcLoot 尸体移除/重生/下线前清空掉落箱：先关闭全部观看者视图，再注销句柄。
func (s *Server) clearNpcLoot(f *npcFighter) {
	if f == nil {
		return
	}
	f.mu.Lock()
	box := f.loot
	f.loot = nil
	f.mu.Unlock()
	if box == nil {
		return
	}
	box.mu.Lock()
	viewers := snapshotLootViewersLocked(box, true)
	box.slots = map[int]rolestate.BagItem{}
	box.mu.Unlock()
	s.unregisterLootBox(box.helperID)
	delFrame := entergen.DeleteViewFrame(viewportDropBox)
	for _, v := range viewers {
		if v.openLoot == box {
			v.openLoot = nil
		}
		if v.State == PlOnline {
			s.sendLootCloseProps(v)
			s.sendToClient(v, delFrame)
		}
	}
}

// npcCorpseLootKeep 带掉落物尸体停留：模板 DestroyTime2（1..3600s），缺席回落 60s。
func npcCorpseLootKeep(f *npcFighter) time.Duration {
	if keep := f.spawn.CorpseLootKeepDelay(); keep > 0 {
		return keep
	}
	return corpseLootKeep
}

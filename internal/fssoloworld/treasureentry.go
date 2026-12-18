// treasureentry.go 火浣台宝物服务入口：
//
//   - 「火浣台兑换宝物」NPC（share/rule/optiontalk_npc.ini 里 DialogID＝4484 的模板——
//     真实树只有运营管理专员 operation_manage）对话菜单追加三个开窗服务行
//     （精炼 / 属性值重制 / 洗炼 → S2C 517＋funcID；客户端 custom_handler.lua
//     on_custom_show_tersure 认 899000000 / 899000001 / 899000008）与官服 authored
//     兑换行（4484 页族的 giveitem 行）；
//   - C2S 111 火浣台兑换窗（form_huohuan_duihuan → custom_item_exchange）：按
//     share/item/item_exchange.ini 的比率扣件发件。
//
// 兑换行字段位取自官服样本（share/rule/optiontalk_dialog_pack.ini）：
//
//	giveitem|<行文案键>|<给物 a*n/b*n>|<条件>|<冷却秒>|||<消耗 a*n/b*n>|
//	  4488: treasure_hht_1*1|19239|86400|||              免费领取（至尊名俊，24h 一次）
//	  4485: treasure_hht_2*1|201228|||gn_Procon_001*2|  2 个火浣台 → 未辨识的白银墨玉璜
//
// 官服是两级页（入口行＝子页 MenuID，子页标题「是否兑换…」＋确认行）；本仓的
// 对话是服务端逐行下发（msg4/5/6/7），这里拍平：入口行直接执行兑换。
// 条件走 condrule——能求的须满足，求不了的（Type 19 活动函数门）不拦。
// 兑换给的是「未辨识的」宝物箱（treasure_hht_N，ItemType 2102 / DropID → item_boxes
// 包）：入包不掷词条，右键开出的 treasure_31xxx 成品才掷（treasure.IsTreasure 排除
// 箱型；grantItemUnits 与 grantBagItem 同口径烙印）。
package fssoloworld

import (
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
)

// treasureRootDialog 「火浣台兑换宝物」页族根（MenuID wx_menu_346）。optiontalk_npc.ini
// 里 DialogID 指向它的 NPC 模板都挂火浣台菜单——真实树只有 operation_manage（运营管理
// 专员）。npc_operation_manage1（运营补偿专员）是 4913 手机绑定礼包页、qy_qiegao002
// （切糕小贩）是 4492，都不在此列。
const treasureRootDialog = "4484"

// treasureServiceFallback 入口表不可用时仍挂三个开窗行的模板（真实树的运营管理专员）。
var treasureServiceFallback = map[string]bool{"operation_manage": true}

// 火浣台菜单 mark 族（npcService.mark；对话帧按它取 funcID / 文案键）。
const (
	npcMarkTreasureUpgrade uint16 = 0x100A
	npcMarkTreasureRecast  uint16 = 0x100B
	npcMarkTreasureRefresh uint16 = 0x100C
	// npcMarkTreasureGiveBase 兑换行：0x1010 + 行序（行序＝treasureEntryTables.rows 下标）。
	npcMarkTreasureGiveBase uint16 = 0x1010
	// npcMarkTreasureGiveSpan 兑换行 mark 段宽（上限 64 行）。
	npcMarkTreasureGiveSpan uint16 = 0x40
)

// treasureExchangeFuncBase 兑换行的菜单 funcID：base + 行序。899xxx 落在客户端
// form_talk_data 的「其它」分组（既不是任务域也不是商店域），SelectMenu 原样回传。
const treasureExchangeFuncBase int32 = 899010000

// treasureWindows 三个开窗服务行（显示序）。
var treasureWindows = []struct {
	mark   uint16
	funcID int32
	textID string
}{
	{npcMarkTreasureUpgrade, tersureFuncUpgrade, "menu_upgrade"},
	{npcMarkTreasureRecast, tersureFuncReset, "menu_remakes"},
	{npcMarkTreasureRefresh, tersureFuncRefresh, "ui_treasure_reset_open"},
}

// treasureGive 「config*件」清单（给物 / 消耗共用；order 保序，count 累加）。
type treasureGive struct {
	order []string
	count map[string]int32
}

// treasureExchangeRow 一条官服 authored 兑换行（optiontalk_dialog_pack 的 giveitem）。
type treasureExchangeRow struct {
	Key       string // 子页 MenuID（＝父页入口文案键；冷却按它记）
	TextID    string // 行自身文案键
	Condition string // 条件（'/' 分隔；能求的须满足，求不了的不拦）
	Cooldown  int64  // 冷却秒（0＝无）
	Give      treasureGive
	Cost      treasureGive
}

// treasureEntryTables 入口相关的表（进程级，锚定装备目录胜出的数据根）。
type treasureEntryTables struct {
	root  string
	npcs  map[string]bool // DialogID＝treasureRootDialog 的 NPC 模板（小写）
	rows  []treasureExchangeRow
	texts map[uint16]string           // 兑换行 mark → 入口文案键
	rates map[string]map[string]int32 // item_exchange.ini：src（小写）→ dest（小写）→ 每件 src 换到的 dest 件数
}

var (
	treasureEntryMu     sync.Mutex
	treasureEntryTried  string
	treasureEntryCached *treasureEntryTables
)

// treasureEntryTablesOf 入口表（与装备目录同一胜出根；目录不可用返回 nil——只剩
// 三个开窗行）。表缺席只降级（兑换行 / 111 兑换不受理）。
func (s *Server) treasureEntryTables() *treasureEntryTables {
	catalog := s.equipCatalogOf()
	if catalog == nil {
		return nil
	}
	root := catalog.Source
	treasureEntryMu.Lock()
	defer treasureEntryMu.Unlock()
	if root == treasureEntryTried {
		return treasureEntryCached
	}
	treasureEntryTried, treasureEntryCached = root, loadTreasureEntryTables(root)
	s.trace("treasure entry tables from %s: 兑换行 %d 条", root, len(treasureEntryCached.rows))
	return treasureEntryCached
}

// resetTreasureEntryTables 清入口表缓存（测试缝；换数据根后强制重装载）。
func resetTreasureEntryTables() {
	treasureEntryMu.Lock()
	treasureEntryTried, treasureEntryCached = "", nil
	treasureEntryMu.Unlock()
}

// loadTreasureEntryTables 读 optiontalk 两表（DialogID＝根页的 NPC → 页族的 giveitem
// 行）与 item_exchange.ini。缺表 / 缺页只是没有行，不报错。
func loadTreasureEntryTables(root string) *treasureEntryTables {
	t := &treasureEntryTables{root: root, npcs: map[string]bool{}, texts: map[uint16]string{}, rates: map[string]map[string]int32{}}
	if data, err := sharedata.ReadTextFile(filepath.Join(root, "share", "rule", "optiontalk_npc.ini")); err == nil {
		for _, sec := range fskit.ParseSections(data) {
			if sectionValue(sec, "DialogID") == treasureRootDialog {
				t.npcs[strings.ToLower(strings.TrimSpace(sec.Name))] = true
			}
		}
	}
	if len(t.npcs) > 0 {
		if data, err := sharedata.ReadTextFile(filepath.Join(root, "share", "rule", "optiontalk_dialog_pack.ini")); err == nil {
			pack := map[string]fskit.Section{}
			for _, sec := range fskit.ParseSections(data) {
				pack[sec.Name] = sec
			}
			seen := map[string]bool{}
			for _, row := range treasureGiveRowsOf(pack, treasureRootDialog) {
				if seen[row.Key] {
					continue
				}
				seen[row.Key] = true
				t.texts[npcMarkTreasureGiveBase+uint16(len(t.rows))] = row.Key
				t.rows = append(t.rows, row)
			}
		}
	}
	if data, err := sharedata.ReadTextFile(filepath.Join(root, "share", "item", "item_exchange.ini")); err == nil {
		for _, sec := range fskit.ParseSections(data) {
			src := strings.ToLower(strings.TrimSpace(sec.Name))
			for i, key := range sec.Keys {
				if rate, err := strconv.Atoi(strings.TrimSpace(sec.Values[i])); err == nil && rate > 0 {
					if t.rates[src] == nil {
						t.rates[src] = map[string]int32{}
					}
					t.rates[src][strings.ToLower(strings.TrimSpace(key))] = int32(rate)
				}
			}
		}
	}
	return t
}

// treasureGiveRowsOf 一个根页下的 giveitem 行：根页 NextPage 的每个子页取其
// Option 里的 giveitem 行（入口文案＝子页 MenuID），子页序即行序。根页 ConditionSet
// 与 NextPage 逐项对位（官服 4484：24900,24899,…），是入口闸门——并进行条件
// （与行自身条件同须成立）。
func treasureGiveRowsOf(pack map[string]fskit.Section, rootDialog string) []treasureExchangeRow {
	page := pack[rootDialog]
	var next, gates []string
	for i, key := range page.Keys {
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "nextpage":
			for _, id := range strings.Split(page.Values[i], ",") {
				if id = strings.TrimSpace(id); id != "" {
					next = append(next, id)
				}
			}
		case "conditionset":
			for _, id := range strings.Split(page.Values[i], ",") {
				gates = append(gates, strings.TrimSpace(id))
			}
		}
	}
	var rows []treasureExchangeRow
	for n, id := range next {
		sub := pack[id]
		menuID := sectionValue(sub, "MenuID")
		gate := ""
		if n < len(gates) {
			gate = gates[n]
		}
		for i, key := range sub.Keys {
			if !strings.EqualFold(strings.TrimSpace(key), "Option") {
				continue
			}
			for _, raw := range strings.Split(sub.Values[i], ",") {
				if row, ok := parseTreasureGiveItem(raw, menuID, gate); ok {
					rows = append(rows, row)
				}
			}
		}
	}
	return rows
}

// sectionValue 节里首个同名键的值（没有空串）。
func sectionValue(sec fskit.Section, name string) string {
	for i, key := range sec.Keys {
		if strings.EqualFold(strings.TrimSpace(key), name) {
			return strings.TrimSpace(sec.Values[i])
		}
	}
	return ""
}

// parseTreasureGiveItem giveitem 行：type|文案键|给物|条件|冷却|||消耗|。字段位见
// 文件头；gate 是根页入口闸门（并入条件）；给物为空的行不算。
func parseTreasureGiveItem(row, key, gate string) (treasureExchangeRow, bool) {
	fields := strings.Split(strings.TrimSpace(row), "|")
	if len(fields) < 3 || strings.TrimSpace(fields[0]) != "giveitem" {
		return treasureExchangeRow{}, false
	}
	out := treasureExchangeRow{
		Key:    strings.TrimSpace(key),
		TextID: strings.TrimSpace(fields[1]),
		Give:   parseTreasureGive(fields[2]),
	}
	if len(fields) > 3 {
		out.Condition = strings.TrimSpace(fields[3])
	}
	if gate = strings.TrimSpace(gate); gate != "" && gate != "0" {
		if out.Condition == "" || out.Condition == "0" {
			out.Condition = gate
		} else {
			out.Condition += "/" + gate
		}
	}
	if len(fields) > 4 {
		out.Cooldown, _ = strconv.ParseInt(strings.TrimSpace(fields[4]), 10, 64)
	}
	if len(fields) > 6 {
		out.Cost = parseTreasureGive(fields[6])
	}
	return out, len(out.Give.order) > 0
}

// parseTreasureGive 「a*n/b*n」→ 清单；件数缺省 1。
func parseTreasureGive(text string) treasureGive {
	g := treasureGive{count: map[string]int32{}}
	for _, part := range strings.Split(text, "/") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		config, countText, _ := strings.Cut(part, "*")
		config = strings.TrimSpace(config)
		if config == "" {
			continue
		}
		count := int32(1)
		if v, err := strconv.ParseInt(strings.TrimSpace(countText), 10, 32); err == nil && v > 0 {
			count = int32(v)
		}
		if _, seen := g.count[config]; !seen {
			g.order = append(g.order, config)
		}
		g.count[config] += count
	}
	return g
}

// ---- 菜单行 ----

// treasureMenuServices 「火浣台兑换宝物」NPC 的菜单行：三个开窗服务行 + authored 兑换
// 行（按玩家条件 / 冷却过滤）。模板按 optiontalk_npc.ini 的 DialogID 认；别的 NPC
// 返回 nil。
func (s *Server) treasureMenuServices(pl *Player, configID string) []npcService {
	configID = strings.ToLower(strings.TrimSpace(configID))
	tables := s.treasureEntryTables()
	if tables != nil {
		if !tables.npcs[configID] {
			return nil
		}
	} else if !treasureServiceFallback[configID] {
		return nil
	}
	out := make([]npcService, 0, len(treasureWindows)+4)
	for _, w := range treasureWindows {
		out = append(out, npcService{mark: w.mark, label: w.textID, value: strconv.Itoa(int(w.funcID))})
	}
	if tables != nil && pl != nil {
		for i, row := range tables.rows {
			// mark 段宽之外的行登记了也选不中（funcID 对不上），不发。
			if i >= int(npcMarkTreasureGiveSpan) {
				break
			}
			if s.treasureRowAllowed(pl, row) {
				out = append(out, npcService{mark: npcMarkTreasureGiveBase + uint16(i), label: row.Key, value: row.TextID})
			}
		}
	}
	return out
}

// treasureRowAllowed 兑换行此刻是否可用：冷却未到不可用；条件按
// treasureConditionMet。
func (s *Server) treasureRowAllowed(pl *Player, row treasureExchangeRow) bool {
	if row.Cooldown > 0 && time.Now().Unix() < pl.roleState.TreasureClaims[row.Key] {
		return false
	}
	return s.treasureConditionMet(pl, row.Condition)
}

// treasureConditionMet 条件串（'/' 分隔）是否放行：能求的须满足；求不了的
// （Type 19 活动函数门等，condrule 口径恒假）不拦。
func (s *Server) treasureConditionMet(pl *Player, cond string) bool {
	cond = strings.TrimSpace(cond)
	if cond == "" {
		return true
	}
	s.equipCatalogOf()
	for _, id := range strings.Split(cond, "/") {
		id = strings.TrimSpace(id)
		if id == "" || id == "0" || condEvalCached == nil || !condEvalCached.Known(id) {
			continue
		}
		if !condEvalCached.Satisfied(s.condViewOf(pl, nil), id) {
			return false
		}
	}
	return true
}

// treasureMenuFuncID 火浣台 mark 族的对话帧 funcID（npcTalkFuncID 先问这里）。
func treasureMenuFuncID(mark uint16) (int32, bool) {
	for _, w := range treasureWindows {
		if w.mark == mark {
			return w.funcID, true
		}
	}
	if mark >= npcMarkTreasureGiveBase && mark < npcMarkTreasureGiveBase+npcMarkTreasureGiveSpan {
		return treasureExchangeFuncBase + int32(mark-npcMarkTreasureGiveBase), true
	}
	return 0, false
}

// treasureMenuTextID 火浣台 mark 族的对话帧文案键（npcTalkTextID 先问这里）。
func treasureMenuTextID(mark uint16) (string, bool) {
	for _, w := range treasureWindows {
		if w.mark == mark {
			return w.textID, true
		}
	}
	if mark >= npcMarkTreasureGiveBase && mark < npcMarkTreasureGiveBase+npcMarkTreasureGiveSpan {
		treasureEntryMu.Lock()
		text := ""
		if treasureEntryCached != nil {
			text = treasureEntryCached.texts[mark]
		}
		treasureEntryMu.Unlock()
		return text, text != ""
	}
	return "", false
}

// treasureMenuSelect 火浣台菜单行的选择路由：关对话 → 开窗 / 兑换。命中返回
// true。对不上时留痕（客户端 SelectMenu 原样回传 funcID；真机若对不上看这行）。
func (s *Server) treasureMenuSelect(pl *Player, services []npcService, funcID int32) bool {
	for _, svc := range services {
		id, ok := treasureMenuFuncID(svc.mark)
		if !ok || id != funcID {
			continue
		}
		s.closeNPCTalk(pl)
		s.clearNPCMenu(pl)
		s.openTreasureMenuRow(pl, svc.mark)
		return true
	}
	for _, svc := range services {
		if _, ok := treasureMenuFuncID(svc.mark); ok {
			s.trace("treasure menu: 选择 funcid=%d 对不上任何火浣台行 client=%d", funcID, pl.Conn1)
			break
		}
	}
	return false
}

// openTreasureMenuRow 执行一条火浣台菜单行（对话已关）。
func (s *Server) openTreasureMenuRow(pl *Player, mark uint16) {
	if funcID, ok := treasureWindowFuncID(mark); ok {
		s.treasureReply(pl, customShowTersure, entergen.CustomInt(funcID))
		s.trace("treasure menu: 开窗 funcID=%d client=%d", funcID, pl.Conn1)
		return
	}
	tables := s.treasureEntryTables()
	index := int(mark) - int(npcMarkTreasureGiveBase)
	if tables == nil || index < 0 || index >= len(tables.rows) {
		return
	}
	s.treasureExchange(pl, tables.rows[index])
}

// treasureWindowFuncID 开窗服务行的 mark → 517 funcID。
func treasureWindowFuncID(mark uint16) (int32, bool) {
	for _, w := range treasureWindows {
		if w.mark == mark {
			return w.funcID, true
		}
	}
	return 0, false
}

// treasureMenuFuncIDOf 回执 funcid 是不是火浣台 mark 族（trace 命名用）。
func treasureMenuFuncIDOf(funcID int32) bool {
	if funcID >= treasureExchangeFuncBase && funcID < treasureExchangeFuncBase+int32(npcMarkTreasureGiveSpan) {
		return true
	}
	for _, w := range treasureWindows {
		if w.funcID == funcID {
			return true
		}
	}
	return false
}

// ---- 兑换 ----

// treasureExchange 执行一条兑换行：条件 → 冷却 → 消耗件数 → 给物目录 → 背包容量 →
// 发件 → 扣消耗。任何一步不成立都不动背包；发件在扣件之前——预检与落包万一脱节，
// 损失的是多发而不是白扣。冷却只在整单完成后记。
func (s *Server) treasureExchange(pl *Player, row treasureExchangeRow) {
	if !s.treasureRowAllowed(pl, row) {
		return
	}
	if id, short, ok := treasureCostShort(&pl.roleState, row.Cost); !ok {
		s.treasureNotice(pl, "1843", entergen.CustomString(s.treasureItemName(id)), entergen.CustomInt(short))
		s.trace("treasure exchange: %s 缺 %s×%d client=%d", row.Key, id, short, pl.Conn1)
		return
	}
	if !s.treasureGiveFits(pl, row.Give) {
		s.treasureNotice(pl, "127063")
		s.trace("treasure exchange: %s 背包空间不足 client=%d", row.Key, pl.Conn1)
		return
	}
	if !s.treasureGrant(pl, row.Give, "treasure exchange "+row.Key, func(row rolestate.BagItem, id string) {
		s.pushBagRow(pl, row, id)
	}) {
		return
	}
	s.treasureConsume(pl, row.Cost)
	if row.Cooldown > 0 {
		if pl.roleState.TreasureClaims == nil {
			pl.roleState.TreasureClaims = map[string]int64{}
		}
		pl.roleState.TreasureClaims[row.Key] = time.Now().Unix() + row.Cooldown
	}
	s.sendRoleSave(pl)
	s.trace("treasure exchange: %s 完成 client=%d", row.Key, pl.Conn1)
}

// treasureGiveFits 给物清单整单放不放得下：口径与 grantItemUnits 同源（同件先叠同页
// 未满行，余量按模板行 MaxAmount 开新行），同页的件按清单序共用空位——多件清单不能
// 靠逐件预检（前一件发得下、后一件发不下就是白送）。目录里没有的件跳过。
func (s *Server) treasureGiveFits(pl *Player, give treasureGive) bool {
	st := &pl.roleState
	free := map[int]int{}
	for _, id := range give.order {
		entry, ok := s.itemCatalogOf().Lookup(id)
		if !ok {
			continue
		}
		total := int(give.count[id])
		rows := bagRowsFor(entry, total-bagStackRoom(st, id, entry, total))
		if _, seen := free[entry.ViewID]; !seen {
			free[entry.ViewID] = st.FreeBagSlots(entry.ViewID)
		}
		free[entry.ViewID] -= rows
		if free[entry.ViewID] < 0 {
			return false
		}
	}
	return true
}

// treasureGrant 按清单给物并逐行交给 sink（grantItemUnits：自带逐件容量预检；宝物入包
// 即掷词条）。给物清单里有一件不在物品目录＝配置缺口，整单拒绝并留痕（不能让玩家
// 付了消耗却少拿东西）；整单放不下拒绝（treasureGiveFits）。返回是否整单发出。
func (s *Server) treasureGrant(pl *Player, give treasureGive, what string, sink func(rolestate.BagItem, string)) bool {
	for _, id := range give.order {
		if _, ok := s.itemCatalogOf().Lookup(id); !ok {
			s.trace("%s: 给物 %s 无目录条目，整单拒绝 client=%d", what, id, pl.Conn1)
			return false
		}
	}
	if !s.treasureGiveFits(pl, give) {
		s.trace("%s: 给物清单背包放不下（整单预检）client=%d", what, pl.Conn1)
		return false
	}
	for _, id := range give.order {
		if !s.grantItemUnits(pl, id, int(give.count[id]), what, sink) {
			s.trace("%s: %s ×%d 入包失败（整单预检已过，口径脱节）client=%d", what, id, give.count[id], pl.Conn1)
			return false
		}
	}
	return true
}

// treasureCountOf 背包里某件的 total（id 与目录同拼写）。
func treasureCountOf(st *rolestate.RoleState, configID string) int32 {
	var total int32
	for i := range st.BagItems {
		if st.BagItems[i].ConfigID == configID {
			total += int32(st.BagItems[i].Amount)
		}
	}
	return total
}

// treasureCostShort 消耗清单够不够（纯读）：不够时返回缺的那件与缺口。
func treasureCostShort(st *rolestate.RoleState, cost treasureGive) (string, int32, bool) {
	for _, id := range cost.order {
		if have := treasureCountOf(st, id); have < cost.count[id] {
			return id, cost.count[id] - have, false
		}
	}
	return "", 0, true
}

// treasureConsume 按 cost 扣件并推扣件帧（调用方先用 treasureCostShort 核过）。从尾行
// 往前扣：删行不影响更小下标。
func (s *Server) treasureConsume(pl *Player, cost treasureGive) {
	st := &pl.roleState
	for _, id := range cost.order {
		left := cost.count[id]
		for i := len(st.BagItems) - 1; i >= 0 && left > 0; i-- {
			row := st.BagItems[i]
			if row.ConfigID != id || row.Amount <= 0 {
				continue
			}
			take := min(int32(row.Amount), left)
			wire := int32(entergen.BagViewOf(row.ViewID))
			s.sendFrames(pl, s.consumeItemCountFrame(pl, i, wire, int32(row.Slot), int(take)))
			left -= take
		}
	}
}

// treasureItemName 显示名（stringname.idres）；没有目录名给 ConfigID。
func (s *Server) treasureItemName(configID string) string {
	if tables := s.treasureTables(); tables != nil {
		return tables.ItemName(configID)
	}
	return configID
}

// treasureExchangeCap 单次 111 兑换的 dst 件数上限（比例表若被手改成大数，不让它
// 一次生成天量堆）。
var treasureExchangeCap = rule.Int32("Shop", "TreasureExchangeCap", "Value", 999999, "单次兑换的份数上限")

// handleItemExchange C2S 111 [111, src_id, src_num, dest_id]（form_huohuan_duihuan →
// custom_item_exchange）：item_exchange.ini [src] dest=rate——比例「1：rate」，扣
// src_num 件 src，发 src_num×rate 件 dest。
func (s *Server) handleItemExchange(pl *Player, message entergen.CustomInbound) {
	v := message.Values
	if len(v) != 4 || v[1].Type != 6 || v[3].Type != 6 {
		return
	}
	src, dst := strings.TrimSpace(v[1].Text), strings.TrimSpace(v[3].Text)
	num, ok := v[2].ExactInt32()
	if !ok || num <= 0 || num > 9999 || src == "" || dst == "" || strings.EqualFold(src, dst) {
		return
	}
	tables := s.treasureEntryTables()
	if tables == nil {
		return
	}
	rate := tables.rates[strings.ToLower(src)][strings.ToLower(dst)]
	if _, known := s.itemCatalogOf().Lookup(dst); rate <= 0 || !known {
		// 比例表与物品目录对不上也算不可兑换（不是背包空间的事）。
		s.trace("item exchange: %s → %s 无兑换比例或目标件不在目录 client=%d", src, dst, pl.Conn1)
		s.treasureNotice(pl, "huohuan_exchange_cannot")
		return
	}
	if total := num * rate; total > treasureExchangeCap {
		s.trace("item exchange: %s ×%d → %s ×%d 超过单次上限 client=%d", src, num, dst, total, pl.Conn1)
		return
	}
	// 先核源件数（纯读），再发件（grantItemUnits 自带容量预检，放不下整单不发），
	// 最后扣件——扣件在发件之后，源件数不会因发件而变。
	if id, short, ok := treasureCostShort(&pl.roleState, treasureGive{order: []string{src}, count: map[string]int32{src: num}}); !ok {
		s.treasureNotice(pl, "1843", entergen.CustomString(s.treasureItemName(id)), entergen.CustomInt(short))
		return
	}
	if !s.grantItemUnits(pl, dst, int(num*rate), "item exchange", func(row rolestate.BagItem, _ string) { s.pushBagRow(pl, row, dst) }) {
		s.treasureNotice(pl, "127063")
		return
	}
	s.treasureConsume(pl, treasureGive{order: []string{src}, count: map[string]int32{src: num}})
	s.sendRoleSave(pl)
	s.trace("item exchange: %s ×%d → %s ×%d client=%d", src, num, dst, num*rate, pl.Conn1)
}

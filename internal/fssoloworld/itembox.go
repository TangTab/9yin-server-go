package fssoloworld

// itembox.go 礼盒 / 补偿包使用效果（Box 族）：开包发物。2433 线
// useItemEffect 的 BOX 分支同源（cmd/protocol-probe/item_use.go），数据改读
// internal/itembox 配置：箱内容对照（按箱子描述重建，固定全发，优先）→
// 模板行 DropID / CompensateItemRec 的 ref 各 roll 一次（包不在配置里 →
// 兜底阶梯；兜底空表＝未配置的箱拒收）→ 同物品合并。
//
// 给法（2026-12-07 官服抓包定版，itemboxopen.go）：道具行缺省走两段式——读到
// 条结束出到掉落箱视图（80），玩家逐格拾取才入包（m1 8910）、拾空才扣箱；特殊行
// 照旧直接落账（带读条的箱挪到读条结束，与开箱帧同拍——箱子不是受理时扣，受理时
// 落账会让读条中断成了白拿）。NINEYIN_BOX_OPEN=direct 或只剩特殊行时走下面的整单
// 直接入包。
//
// 与 2433 的差异（本线「预检不成立不读条不扣件」纪律）：
//   - 容量整单预检（直接入包口径）：放不下整单拒收，不「部分发放后照样消耗」；
//   - 开出物不在物品目录的跳过不发，全部不在 → 拒收；
//   - 物品行 UseCondition 门槛：不过回 m1[1, Desc]（原先不看）。
//
// 直接入包口径不发获得提示（2433 同口径，帧即反馈）。不在本面：ChoiceBoxItem
// 自选箱（view 155 + C2S 389）、GCBoxItem 的 DropItemID、DropID2 条件掉落、
// ValidTime 过期门。
//
// 配置是数据根的 ini/Item/item_boxes.xml，没有内置回落：缺档 / 解不动时
// 开包一律拒收——启动期 traceItemBoxes 记一笔，每次使用再留一笔痕。
//
// 条件开包箱不在这条链上：脚本根里有 item/box/<箱号> 的箱（tools/boxgen 按描述里
// 的条件分支生成：按性别 / 九阴志阶段 / 模板行 @CompensateItemRec 分支、随机取一）
// 让给物品脚本（itemuselua.go luaItemKey），发放走
// nx_container_cangive_items / nx_container_give_items——同一对 boxGrantsFit 预检
// 与 grantItemUnits 落包，放不下整单不发。

import (
	"errors"
	"math"
	"math/rand/v2"
	"slices"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/itembox"
	"github.com/lizhanyin/9yin-server-go/internal/itemdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

var (
	// itemBoxTable 礼盒内容物配置表（数据根 ini/Item/item_boxes.xml，进程级
	// 缓存；缺档返回错误；测试可换）。
	itemBoxTable = itembox.Resolve
	// boxRoll 开包掷点（权重 / 数量各一掷；测试可换）。
	boxRoll = rand.Float64
)

// traceItemBoxes 启动期记一笔礼盒内容物配置。没有内置回落：缺档 / 解不动时
// 开包一律拒收，这里把原因说清楚。
func (s *Server) traceItemBoxes() {
	table, err := itemBoxTable()
	if table == nil {
		if err == nil {
			err = errItemBoxEmpty
		}
		s.trace("item box: 礼盒内容物配置不可用，开包一律拒收: %v", err)
		return
	}
	size := table.Size()
	s.trace("item box: 礼盒内容物配置 %s（%d 箱 / %d 包 / 兜底 %d 条）",
		table.Source(), size.Boxes, size.Packages, size.FallbackLen)
}

// errItemBoxEmpty 配置表为 nil 且没给原因。
var errItemBoxEmpty = errors.New("配置表为 nil")

// dropRefsOf 模板行的掉落引用：BoxItem 的 DropID；没有则 CompensateItemRec 的
// ref 列表（`<条件Id>,<ref>;…`，去重保序）。条件门控（func-56 等玩家状态）
// 未接——2433 同口径按 ref 全发。
func dropRefsOf(def *itemdata.Definition) []string {
	if id := strings.TrimSpace(def.Str("DropID")); id != "" {
		return []string{id}
	}
	var refs []string
	for _, pair := range strings.Split(def.Str("CompensateItemRec"), ";") {
		comma := strings.Index(pair, ",")
		if comma < 0 {
			continue
		}
		if ref := strings.TrimSpace(pair[comma+1:]); ref != "" && !slices.Contains(refs, ref) {
			refs = append(refs, ref)
		}
	}
	return refs
}

// planBoxItems Box 族：开出清单 → 目录过滤 → 容量整单预检。配置不可用
// （缺档 / 解不动）→ 拒收留痕，不读条不扣件。
func planBoxItems(s *Server, pl *Player, def *itemdata.Definition) (itemUsePlan, bool) {
	// 条件开包脚本优先：脚本根里有这份的箱只报脚本键，planItemUse 转物品脚本链。
	if key := s.luaItemKey(def); strings.HasPrefix(key, boxScriptDir) {
		return itemUsePlan{lua: key}, true
	}
	table, err := itemBoxTable()
	if table == nil {
		if err == nil {
			err = errItemBoxEmpty // 配置缝给了 nil 又没给原因（只可能是测试缝 / 代码缺陷）
		}
		s.trace("item use box: %s 开包拒收——礼盒内容物配置不可用: %v client=%d", def.ID(), err, pl.Conn1)
		return itemUsePlan{}, false
	}
	// 使用条件（物品行 UseCondition：名俊才能开的红包 / 礼盒、九阴志阶段的武学箱）：
	// 与 buff 物品 / 名俊卡同口径，不过回 m1[1, Desc]、不读条不扣件（求不了的条件放行）。
	if pass, desc := s.itemUseGate(pl, def); !pass {
		return itemUsePlan{deny: desc}, false
	}
	var grants []itembox.Grant
	if fixed := table.Contents(def.ID()); len(fixed) > 0 {
		grants = itembox.Fixed(fixed)
	} else {
		for _, dropID := range dropRefsOf(def) {
			entries := table.Pack(dropID)
			if len(entries) == 0 {
				entries = table.Fallback() // 缺包兜底（空表＝这个引用发不出东西）
			}
			grants = itembox.Merge(grants, itembox.Roll(entries, boxRoll)...)
		}
	}
	if len(grants) == 0 {
		return itemUsePlan{}, false
	}
	catalog := s.itemCatalogOf()
	var plan itemUsePlan
	for _, grant := range grants {
		if grant.Kind != "" {
			// 特殊行（名俊天数 / 修为 / 真气 / 碎银）：不走物品目录、不占包位，
			// 预检只看道具行——纯特殊行的箱也放行。
			plan.grants = append(plan.grants, grant)
			continue
		}
		if strings.EqualFold(grant.Item, def.ID()) {
			// 生成器已剔除成环条目；这里兜住手改配置：开出箱子自身＝开了扣 1 件
			// 又发回自身，无限刷。
			s.trace("item use box: %s 开出物是箱子自身（配置成环），跳过不发", def.ID())
			continue
		}
		if _, ok := catalog.Lookup(grant.Item); !ok {
			s.trace("item use box: %s 开出物 %s 无目录条目，跳过不发", def.ID(), grant.Item)
			continue
		}
		plan.grants = append(plan.grants, grant)
	}
	if len(plan.grants) == 0 {
		return itemUsePlan{}, false
	}
	var specials, itemGrants []itembox.Grant
	for _, grant := range plan.grants {
		if grant.Kind == "" {
			itemGrants = append(itemGrants, grant)
		} else {
			specials = append(specials, grant)
		}
	}
	if boxOpenDrop() && len(itemGrants) > 0 {
		// 官服两段式（itemboxopen.go）：道具行出到掉落箱视图、逐格拾取才入包、拾空才
		// 扣箱；特殊行不是物品，读条结束直接落账。背包容量在拾取时逐格判（放不下
		// 的留在箱里回 m1 8909），这里不做整单预检。
		plan.grants, plan.boxRows = specials, itemGrants
		return plan, true
	}
	if !boxGrantsFit(&pl.roleState, catalog, itemGrants) {
		s.trace("item use box: %s 开出 %d 件背包放不下（整单预检）client=%d", def.ID(), len(itemGrants), pl.Conn1)
		return itemUsePlan{}, false
	}
	return plan, true
}

// boxGrantsFit 容量整单预检：按 grantItemUnits 逐件落包的口径空推一遍——先
// 叠未满行，余量开新行占分类页空位。同件先后共用余量：背包现有行的余量
// （existing，被前面同件占掉的扣掉）与本次新开行剩的余量（created）分开记。
// 放不下整单 → false。纯读。
//
// 余量口径与 grantItemUnits 自身的预检同源（行 MaxAmount 优先，行未标取模板
// 行）；它和落包循环（模板行 MaxAmount 优先）在两者不一致时本就有偏差（旧
// 档行 / 模板改过），这里不另立口径。
func boxGrantsFit(st *rolestate.RoleState, catalog *itemdata.Catalog, grants []itembox.Grant) bool {
	type stackRoom struct{ existing, created int }
	rooms := map[string]*stackRoom{} // configID → 未满行余量
	free := map[int]int{}            // 分类页 → 剩余空位
	for _, grant := range grants {
		entry, ok := catalog.Lookup(grant.Item)
		if !ok {
			continue
		}
		room := rooms[grant.Item]
		if room == nil {
			room = &stackRoom{}
			rooms[grant.Item] = room
		}
		if _, seen := free[entry.ViewID]; !seen {
			free[entry.ViewID] = st.FreeBagSlots(entry.ViewID)
		}
		remaining := grant.Amount
		roomNow := bagStackRoom(st, grant.Item, entry, remaining+room.existing) - room.existing
		stacked := min(max(roomNow, 0), remaining)
		room.existing += stacked
		remaining -= stacked
		created := min(room.created, remaining) // 本次前面同件新开行剩的余量
		room.created -= created
		remaining -= created
		need := 0
		if remaining > 0 {
			need = 1
			room.created = 0
			if entry.MaxAmount > 0 {
				need = (remaining + entry.MaxAmount - 1) / entry.MaxAmount
				if partial := remaining % entry.MaxAmount; partial > 0 {
					room.created = entry.MaxAmount - partial
				}
			} else {
				room.created = math.MaxInt // 不设限：后面同件整件叠进这一行
			}
		}
		if need > free[entry.ViewID] {
			return false
		}
		free[entry.ViewID] -= need
	}
	return true
}

// applyBoxGrants 开包发放：道具行逐件 grantItemUnits（预检已过，目录/容量
// 不会再拒发），入包帧攒进 b——读条结束后排在扣件帧之前下发。特殊行走各自
// 原生挂点：vip 帧并入 b；修为 / 真气 / 碎银里修为面与真气面（sendFacultyState
// / jingMaiAccrue）是直发帧的现成口径，沿用其发送时机。
func (s *Server) applyBoxGrants(pl *Player, grants []itembox.Grant, b *frameBuilder) {
	st := &pl.roleState
	for _, grant := range grants {
		switch grant.Kind {
		case "":
			s.grantItemUnits(pl, grant.Item, grant.Amount, "item use box", func(row rolestate.BagItem, _ string) {
				push, err := entergen.BagItemPushFrames(row)
				if err != nil {
					s.trace("item use box: 物品 %s 入包帧编码失败: %v", grant.Item, err)
					return
				}
				b.frames = append(b.frames, push...)
			})
		case "vip":
			// 名俊卡同款落点（itemuse.go 的 plan.vip 分支）：续期落账＋改格帧。
			if _, frames := s.vipApply(pl, rolestate.VipTypeNormal, int32(grant.Amount)); len(frames) > 0 {
				b.frames = append(b.frames, frames...)
			}
			s.trace("item use box: 江湖名俊 +%d 天 client=%d", grant.Amount, pl.Conn1)
		case "faculty":
			// 修为直加（公告「N 万修为」）：潜能不动，夹 int32 上限防溢。
			add := int64(grant.Amount)
			if room := int64(math.MaxInt32) - int64(st.Faculty); add > room {
				add = max(room, 0)
			}
			if add <= 0 {
				s.trace("item use box: 修为已满 %d，+%d 丢弃 client=%d", st.Faculty, grant.Amount, pl.Conn1)
				continue
			}
			st.Faculty += int32(add)
			s.sendFacultyState(pl)
			s.trace("item use box: 修为 +%d → %d client=%d", add, st.Faculty, pl.Conn1)
		case "zhenqi":
			sys := s.jingMaiSystemOf()
			if sys == nil {
				s.trace("item use box: 真气 +%d 无法入账（经脉系统不可用）client=%d", grant.Amount, pl.Conn1)
				continue
			}
			s.jingMaiAccrue(pl, sys, int64(grant.Amount))
		case "money":
			// 钱袋同款（itemuse.go 的 plan.capital 分支）：碎银＋属性位帧。
			st.Money += int64(grant.Amount)
			b.prop("CapitalType1", entergen.Int64Value(st.Money))
		}
	}
}

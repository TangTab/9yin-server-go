package fssoloworld

// fashion.go 身份装 / 时装（整套 + 分件）：
//
//   - 槽位按官方 share/rule/equipbox.ini [EquipType]：旧体型 Suit=16 / FashionCoat=17 /
//     FashionHat=18 / FashionShoes=19，新体型 NewSuit=40 / NewFashionCoat=41 /
//     NewFashionHat=42 / NewFashionShoes=43——客户端 form_new_rp_arm 按 IsNewBodyType 二选一
//     显示 suit_grid / new_equip_grid。参考仓把 40–43 当 16–19 的「显示镜像」（同一件推
//     两份），与官方表不符，不照搬：本仓两套是各自的真槽。
//   - 外观层（fashionLayersOf，经 card.go 的装饰层钩子进帧层）：整套（槽 16 / 40）→ Suit
//     层，只在身份装档（ShowEquipType 1）显示；分件（帽 18 / 42、外套 17 / 41、鞋 19 / 43）
//     → Pieces 层，只在时装档（2）与卡牌一起显示。整套 / 外套的主 Cloth 模型解析不出来
//     视为不可用（回落装备外观）；帽 / 裤 / 鞋外观包列的 -1 / 0 / 缺列按客户端试穿逻辑分成
//     不渲染 / 保留装备件（equipdata.SuitHidden → SuitHidden / PiecesHidden）。档位规则见
//     entergen/cosmetic.go。
//   - 记录表 FashionSuitRec（官方 315 [7 3 3 4 3 3]）：Fashion.Suits 一套一行
//     (ConfigID,0,0,0,0,1)＝已激活（客户端 IsFashionSuitActived 读 col5）。
//   - C2S 19 [19, sub, …]（form_new_rp_arm → custom_fashion_suit）：1 穿戴 [19,1,ConfigID]
//     ——背包里有这件就走穿装主链，没有就按 equipment.ini 造一件装进栏位（参考服
//     2026-09-26 定稿，图标随件出现在人物面板）；2 右键卸下 [19,2,"Suit"|"NewSuit"|
//     "FashionCoat"|…]——栏位件退回它的分类页（背包满拒收保持原样）；3 激活
//     [19,3,ConfigID]——全解锁免费，并入激活集重推记录。
//   - GM fashion <who> list | grantall | wear <ConfigID> | unequip [槽|属性名] | push。

import (
	"fmt"
	"net"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/equipdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// 身份装 / 时装槽（官方 equipbox.ini [EquipType]；equipSlotsByType 是同一张表的权威）。
const (
	fashionSlotSuit    = 16 // Suit 门派套装（旧体型）
	fashionSlotCoat    = 17 // FashionCoat 时装外套
	fashionSlotHat     = 18 // FashionHat 时装帽
	fashionSlotShoes   = 19 // FashionShoes 时装鞋
	fashionSlotNewBase = 40 // 新体型 NewSuit / NewFashionCoat / NewFashionHat / NewFashionShoes ＝ 40..43
)

// fashionEquipTypes 服装类（EquipType 小写）：身份装整套 + 时装分件，旧 / 新体型。
var fashionEquipTypes = map[string]bool{
	"suit": true, "newsuit": true, "fashioncoat": true, "newfashioncoat": true,
	"fashionhat": true, "newfashionhat": true, "fashionshoes": true, "newfashionshoes": true,
}

// fashionSlots 服装类的全部槽（旧体型四个 + 新体型四个）。
func fashionSlots() []int {
	return []int{fashionSlotSuit, fashionSlotCoat, fashionSlotHat, fashionSlotShoes,
		fashionSlotNewBase, fashionSlotNewBase + 1, fashionSlotNewBase + 2, fashionSlotNewBase + 3}
}

// equipAt 存档装备表里穿在某槽的件。
func equipAt(st *rolestate.RoleState, slot int) (rolestate.EquipItem, bool) {
	for i := range st.Equips {
		if st.Equips[i].Slot == slot && st.Equips[i].ConfigID != "" {
			return st.Equips[i], true
		}
	}
	return rolestate.EquipItem{}, false
}

// equipInSlots 穿在这几个槽里的第一件（按给定槽序）。
func equipInSlots(st *rolestate.RoleState, slots ...int) (rolestate.EquipItem, bool) {
	for _, slot := range slots {
		if e, ok := equipAt(st, slot); ok {
			return e, true
		}
	}
	return rolestate.EquipItem{}, false
}

// fashionSlotOfProp 客户端右键卸下报的槽位属性名（Suit / NewSuit / FashionCoat / New*）→ 槽；
// 不是服装槽 0。
func fashionSlotOfProp(prop string) int {
	slots, ok := equipSlotsByType[strings.ToLower(strings.TrimSpace(prop))]
	if !ok || !fashionEquipTypes[strings.ToLower(strings.TrimSpace(prop))] {
		return 0
	}
	return slots[0]
}

// fashionSlotOfType 服装件的 EquipType → 槽；不是服装类 0。
func fashionSlotOfType(equipType string) int {
	return fashionSlotOfProp(equipType)
}

// fashionLayers 身份装 / 时装两层的外观（帧层钩子用）。
type fashionLayers struct {
	suit, pieces             map[string]string // 各层给的部位模型
	suitHidden, piecesHidden map[string]bool   // 各层声明不渲染的部位（equipdata.SuitHidden）
}

// outfitLook 一件整套 / 时装外套的外观：ArtPack→Cloth，带声明的 HatArtPack / PlantsArtPack /
// ShoesArtPack 的模型；主 Cloth 模型解析不出来视为这件不可用（都 nil，回落装备外观）——
// 主体都解析不出来就不算整套（不留头模兜底）。hidden＝它声明不渲染的部位。
func outfitLook(equips *equipdata.Catalog, configID string, sex int) (looks map[string]string, hidden map[string]bool) {
	looks, ok := equips.SuitLooks(configID, sex)
	if !ok || looks["Cloth"] == "" {
		return nil, nil
	}
	hidden, _ = equips.SuitHidden(configID, sex)
	return looks, hidden
}

// fashionLayersOf 身份装 / 时装的外观层（帧层钩子用，包级；没有装备目录两层都空）：
//
//	整套（槽 16，新体型 40）→ suit：outfitLook；
//	分件 → pieces：外套（17 / 41）同整套（Cloth 及其声明的帽 / 裤 / 鞋；声明不渲染的部位进
//	  piecesHidden），帽（18 / 42）与鞋（19 / 43）取自身 ArtPack 的模型给 Hat / Shoes——
//	  单件的帽 / 鞋压过外套捎带的（玩家专门穿的那件说了算）。旧体型槽优先。
func fashionLayersOf(st *rolestate.RoleState, sex int) fashionLayers {
	var layers fashionLayers
	equips := equipCatalogSnapshot()
	if equips == nil {
		return layers
	}
	if e, ok := equipInSlots(st, fashionSlotSuit, fashionSlotNewBase); ok {
		layers.suit, layers.suitHidden = outfitLook(equips, e.ConfigID, sex)
	}
	set := func(part, model string) {
		if layers.pieces == nil {
			layers.pieces = map[string]string{}
		}
		layers.pieces[part] = model
	}
	for _, piece := range []struct {
		slots [2]int
		part  string
	}{
		{[2]int{fashionSlotCoat, fashionSlotNewBase + 1}, "Coat"},
		{[2]int{fashionSlotHat, fashionSlotNewBase + 2}, "Hat"},
		{[2]int{fashionSlotShoes, fashionSlotNewBase + 3}, "Shoes"},
	} {
		e, ok := equipInSlots(st, piece.slots[0], piece.slots[1])
		if !ok {
			continue
		}
		if piece.part == "Coat" {
			looks, hidden := outfitLook(equips, e.ConfigID, sex)
			for part, model := range looks {
				set(part, model)
			}
			layers.piecesHidden = hidden
			continue
		}
		item, known := equips.Item(e.ConfigID)
		if !known {
			continue
		}
		if look, ok := equips.Look(item.ArtPack); ok && look.Model(sex) != "" {
			set(piece.part, look.Model(sex))
		}
	}
	return layers
}

// ---- 记录表 ----

// pushFashionSuitRec 已激活服装（FashionSuitRec）重建。
func (s *Server) pushFashionSuitRec(pl *Player) {
	rows := entergen.FashionSuitRecRows(pl.roleState.Fashion.Suits)
	s.rebuildRecord(pl, cardRecord("FashionSuitRec"), &pl.cosmetic.rows.fashionSuit, rows)
}

// ---- C2S 19 ----

// handleFashionSuit C2S 19。
func (s *Server) handleFashionSuit(pl *Player, message entergen.CustomInbound) {
	if len(message.Values) < 2 {
		s.trace("fashion: 19 畸形 values=%d client=%d", len(message.Values), pl.Conn1)
		return
	}
	sub, ok := message.Values[1].ExactInt32()
	if !ok {
		s.trace("fashion: 19 畸形 values=%d client=%d", len(message.Values), pl.Conn1)
		return
	}
	arg := ""
	if len(message.Values) >= 3 && customIsText(message.Values[2]) {
		arg = strings.TrimSpace(message.Values[2].Text)
	}
	if s.equipCatalogOf() == nil {
		s.trace("fashion: 19 装备目录不可用 client=%d", pl.Conn1)
		return
	}
	switch sub {
	case clientCustomFashionWear:
		if arg == "" {
			s.trace("fashion: 19 sub=1 缺 ConfigID client=%d", pl.Conn1)
			return
		}
		if s.fashionWear(pl, arg) {
			s.trace("fashion: 19 穿戴 %s client=%d", arg, pl.Conn1)
		}
	case clientCustomFashionOff:
		slot := fashionSlotOfProp(arg)
		if slot == 0 {
			s.trace("fashion: 19 sub=2 槽位属性名 %q 不认，忽略 client=%d", arg, pl.Conn1)
			return
		}
		if _, ok := equipAt(&pl.roleState, slot); !ok {
			s.trace("fashion: 19 sub=2 槽 %d 本就无件 client=%d", slot, pl.Conn1)
			return
		}
		if s.fashionUnequip(pl, slot) {
			s.trace("fashion: 19 卸下槽 %d（%s）client=%d", slot, arg, pl.Conn1)
		}
	case clientCustomFashionUse:
		if arg == "" {
			s.trace("fashion: 19 sub=3 缺 ConfigID client=%d", pl.Conn1)
			return
		}
		if s.fashionActivate(pl, arg) {
			s.trace("fashion: 19 激活 %s client=%d", arg, pl.Conn1)
		}
	default:
		s.trace("fashion: 19 sub=%d 未受理 values=%d client=%d", sub, len(message.Values), pl.Conn1)
	}
}

// fashionViewIDOf 这件服装脱下后落的背包分类页：物品目录有行按行的分类页，没有落装备页。
func (s *Server) fashionViewIDOf(configID string) int {
	if entry, ok := s.itemCatalogOf().Lookup(configID); ok && entry.ViewID >= 1 && entry.ViewID <= 4 {
		return entry.ViewID
	}
	return 2
}

// fashionBagIndexOf 背包里这件服装的位置（装备页优先，其次其余页）；没有 found=false。
func (s *Server) fashionBagIndexOf(pl *Player, configID string) (view, slot int, found bool) {
	st := &pl.roleState
	for _, want := range []int{2, 1, 3, 4} {
		for i := range st.BagItems {
			if st.BagItems[i].ConfigID == configID && st.BagItems[i].ViewID == want {
				return st.BagItems[i].ViewID, st.BagItems[i].Slot, true
			}
		}
	}
	return 0, 0, false
}

// fashionWear 穿戴一件服装到它的栏位：目录里要有这件、是服装类、过穿戴门槛。背包里有这件
// 走穿装主链（换装退件 / 行帧 / 绑定与拖拽穿同一套）；没有就按 equipment.ini 造一件装进
// 栏位（栏位原件先退回背包，装不下放弃）。已穿同款只刷外观。返回是否有变化。
func (s *Server) fashionWear(pl *Player, configID string) bool {
	st := &pl.roleState
	item, known := s.equipCatalogOf().Item(configID)
	if !known {
		s.trace("fashion: 穿戴 %s：装备目录里没有这件 client=%d", configID, pl.Conn1)
		return false
	}
	slot := fashionSlotOfType(item.EquipType)
	if slot == 0 {
		s.trace("fashion: 穿戴 %s：EquipType=%q 不是服装类 client=%d", configID, item.EquipType, pl.Conn1)
		return false
	}
	if reason := s.canWear(st, configID); reason != "" {
		s.trace("fashion: 穿戴 %s 不可穿：%s client=%d", configID, reason, pl.Conn1)
		return false
	}
	if worn, ok := equipAt(st, slot); ok && worn.ConfigID == configID {
		s.pushEquipAppearance(pl)
		return false
	}
	if view, bagSlot, found := s.fashionBagIndexOf(pl, configID); found {
		s.moveEquip(pl, int32(entergen.BagWireViewOf(view)), int32(bagSlot), int32(slot))
		// 身体槽模型由穿装主链按栏位补推（pushFashionSlotModels）。
		wornNow, ok := equipAt(st, slot)
		return ok && wornNow.ConfigID == configID
	}
	return s.fashionFabricate(pl, item, slot)
}

// fashionFabricate 按 equipment.ini 造一件服装实例装进栏位（官方「穿戴」会创建道具装进
// 栏位）：栏位原件先退回它的分类页（背包满则放弃，保持原样）；穿上后走穿装帧序
// （槽位清 → 纸娃娃行 → CanUse 差分 → 外观 → 身体槽模型 → 面板）并落档。造出来的件是
// 绑定件（参考服 createAndEquipIdentitySuit 穿上即绑同款：白给的不能流转）。
func (s *Server) fashionFabricate(pl *Player, item equipdata.Item, slot int) bool {
	st := &pl.roleState
	if old, ok := equipAt(st, slot); ok {
		s.fashionUnequip(pl, slot)
		if _, still := equipAt(st, slot); still {
			s.trace("fashion: 穿戴 %s：栏位 %d 原件 %s 退不回背包（页满），放弃 client=%d",
				item.ConfigID, slot, old.ConfigID, pl.Conn1)
			return false
		}
	}
	s.ensurePanelBaseline(pl)
	worn := rolestate.EquipItem{
		Slot:       slot,
		ConfigID:   item.ConfigID,
		ItemType:   s.itemTypeWithCatalog(item.ItemType, item.ConfigID),
		EquipType:  item.EquipType,
		Seq:        st.NextItemSeq(),
		UID:        st.NewItemUID(time.Now().Unix()),
		ItemTraits: rolestate.ItemTraits{Bind: 1},
	}
	st.Equips = append(st.Equips, worn)
	s.sendToClient(pl, entergen.ViewRemoveFrame(uint16(equipViewWire), uint16(slot)))
	if push, err := entergen.EquipRowPushFrames(worn); err == nil {
		s.sendFrames(pl, push)
	} else {
		s.trace("fashion: 纸娃娃行编码失败 %s: %v", item.ConfigID, err)
	}
	s.pushEquipCanUse(pl)
	s.pushEquipAppearance(pl)
	s.pushBodySlotModels(pl)
	s.pushEquipPanel(pl)
	s.sendRoleSave(pl)
	s.trace("fashion: 造件穿上 %s（%s）→ 栏位 %d client=%d", item.ConfigID, item.EquipType, slot, pl.Conn1)
	return true
}

// fashionUnequip 栏位件退回它的分类页（走脱装主链：删行 → 入包行 → CanUse 差分 → 外观 →
// 面板；背包满拒收保持原样）。装饰层撤掉后槽下可能是空槽，身体四槽的模型另显式回推。
func (s *Server) fashionUnequip(pl *Player, slot int) bool {
	e, ok := equipAt(&pl.roleState, slot)
	if !ok {
		return false
	}
	view := entergen.BagWireViewOf(s.fashionViewIDOf(e.ConfigID))
	s.moveUnequip(pl, int32(slot), int32(view), 0)
	if _, still := equipAt(&pl.roleState, slot); still {
		s.trace("fashion: 卸下槽 %d：件 %s 退不回背包页 %d（满）client=%d", slot, e.ConfigID, view, pl.Conn1)
		return false
	}
	return true // 身体槽模型由脱装主链按栏位补推（pushFashionSlotModels）
}

// pushFashionSlotModels 穿 / 脱的是身份装 / 时装栏位（16–19 / 40–43）时，把身体四槽的模型
// 显式回推：外观组按旧口径跳过空槽（帽没件就不推、保持客户端的发型），装饰层撤掉后槽下
// 是空槽的话不推，客户端就停在整套 / 分件的模型上；拖拽穿脱（C2S 30）走的是穿脱主链，
// 也要过这一步。别的槽零帧。
func (s *Server) pushFashionSlotModels(pl *Player, slot int) {
	if slices.Contains(fashionSlots(), slot) {
		s.pushBodySlotModels(pl)
	}
}

// fashionActivate 激活一套服装（全解锁免费）：并入激活集、重推 FashionSuitRec、落档。
func (s *Server) fashionActivate(pl *Player, configID string) bool {
	item, known := s.equipCatalogOf().Item(configID)
	if !known || !fashionEquipTypes[strings.ToLower(item.EquipType)] {
		s.trace("fashion: 激活 %s：不是服装件 client=%d", configID, pl.Conn1)
		return false
	}
	st := &pl.roleState
	if slices.Contains(st.Fashion.Suits, configID) {
		return false
	}
	st.Fashion.Suits = append(st.Fashion.Suits, configID)
	s.pushFashionSuitRec(pl)
	s.sendRoleSave(pl)
	return true
}

// ---- GM ----

// gmFashion gm fashion <who> list | grantall | wear <ConfigID> | unequip [槽|属性名] | push：
// 看栏位与激活集、一键全激活、手工穿脱、重推 FashionSuitRec。
func (s *Server) gmFashion(pl *Player, nc net.Conn, fields []string) {
	usage := ">usage: gm fashion <who> list | grantall | wear <ConfigID> | unequip [槽|属性名] | push\r"
	if len(fields) < 3 {
		fmt.Fprint(nc, usage)
		return
	}
	st := &pl.roleState
	if fields[2] != "list" && s.equipCatalogOf() == nil {
		fmt.Fprint(nc, ">gm fashion: 装备目录不可用\r")
		return
	}
	switch fields[2] {
	case "list":
		total := map[string]int{}
		s.equipCatalogOf().Each(func(it equipdata.Item) bool {
			if key := strings.ToLower(it.EquipType); fashionEquipTypes[key] {
				total[key]++
			}
			return true
		})
		fmt.Fprintf(nc, ">gm fashion: %s 显示档位 %d（%s） 已激活 %d 套（目录 %v）\r",
			pl.Name, st.ShowEquipType, showEquipTypeName(st.ShowEquipType), len(st.Fashion.Suits), total)
		for _, slot := range fashionSlots() {
			if e, ok := equipAt(st, slot); ok {
				looks, _ := s.equipCatalogOf().SuitLooks(e.ConfigID, st.Sex)
				fmt.Fprintf(nc, ">  槽 %-2d %-28s %-14s itemType=%-4d 模型=%v\r", slot, e.ConfigID, e.EquipType, e.ItemType, looks)
			}
		}
	case "grantall":
		var ids []string
		s.equipCatalogOf().Each(func(it equipdata.Item) bool {
			if fashionEquipTypes[strings.ToLower(it.EquipType)] {
				ids = append(ids, it.ConfigID)
			}
			return true
		})
		sort.Strings(ids)
		added := 0
		for _, id := range ids {
			if !slices.Contains(st.Fashion.Suits, id) {
				st.Fashion.Suits = append(st.Fashion.Suits, id)
				added++
			}
		}
		s.pushFashionSuitRec(pl)
		s.sendRoleSave(pl)
		fmt.Fprintf(nc, ">gm fashion: %s 新激活 %d 套（共 %d），FashionSuitRec 已重推，saved\r", pl.Name, added, len(st.Fashion.Suits))
	case "wear":
		if len(fields) < 4 {
			fmt.Fprint(nc, usage)
			return
		}
		if !s.fashionWear(pl, fields[3]) {
			fmt.Fprintf(nc, ">gm fashion wear: %s 未穿上（看 trace：目录 / 服装类 / 门槛 / 背包页满）\r", fields[3])
			return
		}
		fmt.Fprintf(nc, ">gm fashion wear: %s 已穿（栏位行 / 外观已重推，saved）\r", fields[3])
	case "unequip":
		if len(fields) >= 4 {
			slot := fashionSlotOfProp(fields[3])
			if slot == 0 {
				n, err := strconv.Atoi(fields[3])
				if err != nil || !slices.Contains(fashionSlots(), n) {
					fmt.Fprintf(nc, ">gm fashion unequip: %q 不是服装槽\r", fields[3])
					return
				}
				slot = n
			}
			if !s.fashionUnequip(pl, slot) {
				fmt.Fprintf(nc, ">gm fashion unequip: 槽 %d 无件或背包页满\r", slot)
				return
			}
			fmt.Fprintf(nc, ">gm fashion unequip: 槽 %d 已卸下（saved）\r", slot)
			return
		}
		done := 0
		for _, slot := range fashionSlots() {
			if _, ok := equipAt(st, slot); ok && s.fashionUnequip(pl, slot) {
				done++
			}
		}
		fmt.Fprintf(nc, ">gm fashion unequip: 卸下 %d 件（saved）\r", done)
	case "push":
		s.pushFashionSuitRec(pl)
		fmt.Fprintf(nc, ">gm fashion push: FashionSuitRec 已重建（%d 行）\r", pl.cosmetic.rows.fashionSuit)
	default:
		fmt.Fprint(nc, usage)
	}
}

// offlineabduct.go 绑票一期（设计书 §八；裁决 A20＝做绑票、解救不做）。
// 可玩环：迷药（offitem_miyao01..10，ItemType 91）选中离线化身使用 → 档位
// 够（档 N 覆盖目标实力 < N×20〔推断〕）→ 目标 IsAbducted、绑匪携带；
// 贩卖＝携带走到买家（AbductNpc*，场景＝ID 尾号、距离 ≤10 米、时段门）
// 自动成交（买家付 AbductNpcSale 按目标实力档，目标转 CvtJobSaleBoy/Girl
// 卖身为奴）；821 赎身（FreePay 按实力档）；822 放弃。不做：罪恶值（PK 未
// 建模）、麻袋落地物件、点穴 823、解救（等玩家死亡底座）。贩卖的官方入口
// 是买家对话（对话数据缺），就近自动成交是一期口径。
package fssoloworld

import (
	"strconv"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
)

// abductSaleRange 贩卖判定距离（米）。
var abductSaleRange = rule.Float("Offline", "AbductSaleRange", "Value", 10.0, "贩卖判定距离（米）")

// miyaoTier 迷药档（offitem_miyao03 → 3；非迷药 0）。
func miyaoTier(configID string) int {
	if !strings.HasPrefix(configID, "offitem_miyao0") {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimPrefix(configID, "offitem_miyao"))
	if err != nil || n < 1 || n > 10 {
		return 0
	}
	return n
}

// handleAbductItemUse 迷药使用（msg31 分流；handleUseItem 已做基础闸门）：
// 选靶（msg431）指向在场化身 → 档位判定 → 扣件、目标标记被绑、绑匪携带。
// 绑架也写一条交互记录（333）——「有仇报仇」的数据源。
func (s *Server) handleAbductItemUse(pl *Player, index int, view, slot int32, tier int) {
	pl.combat.mu.Lock()
	selected := pl.combat.selected
	pl.combat.mu.Unlock()
	if selected == 0 {
		return // 没选靶：静默
	}
	obj := uint32(selected)
	catalog := s.offlineCatalogOf()
	if catalog == nil {
		return
	}
	var shadow *Player
	for _, cand := range s.shadowSnapshot() {
		if id := cand.wireIdent(); id.objectID == obj {
			shadow = cand
			break
		}
	}
	if shadow == nil || shadow.roleState.Offline == nil {
		s.treasureNotice(pl, "menu_sale_faild_008") // 选中目标不是可绑的离线化身
		return
	}
	pl.npcMu.Lock()
	scene := pl.npcScene
	pl.npcMu.Unlock()
	shadow.npcMu.Lock()
	shadowScene := shadow.npcScene
	shadow.npcMu.Unlock()
	off := shadow.roleState.Offline
	if scene != shadowScene || off.Abducted || off.Trustee != nil {
		return // 异场景 / 已被绑 / 修炼态
	}
	targetPL := int64(shadow.roleState.JingMaiState.PowerLevel)
	if int64(tier)*20 <= targetPL {
		// 档位不够：失败（官网「有防备则被点穴制住」的点穴不做，静默拒绝）。
		s.treasureNotice(pl, "menu_sale_faild_008")
		return
	}
	// 扣件（行号 index 由 handleUseItem 校验过）。
	frames := s.consumeItemFrame(pl, int(index), view, slot)
	for _, f := range frames {
		s.sendToClient(pl, f)
	}
	off.Abducted = true
	off.AbductorBy = pl.Name
	off.AppendInteract(rolestate.OfflineInteract{
		DateUnix: time.Now().Unix(), ID: "abduct", Text: "desc_interact_abduct",
		Name: pl.Name,
	})
	pl.offlineCarry = shadow.Name
	s.sendRoleSave(pl)
	s.trace("offline: %s 用 %d 档迷药绑走 %s（实力 %d）", pl.Name, tier, shadow.Name, targetPL)
}

// offlineAbductSaleCheck 贩卖判定（位移收编后调）：携带被绑者靠近买家
// （AbductNpc*，同场景 ≤10 米、时段门）自动成交。门派门（School）一期不做
// （玩家门派没有可靠存档），记设计书 §8.3 偏差。
func (s *Server) offlineAbductSaleCheck(pl *Player) {
	name := pl.offlineCarry
	if name == "" {
		return
	}
	shadow, ok := s.offline.shadows[name]
	if !ok || shadow.roleState.Offline == nil {
		pl.offlineCarry = "" // 目标已下场（自己上线顶掉等）：携带清空
		return
	}
	catalog := s.offlineCatalogOf()
	if catalog == nil {
		return
	}
	sceneID, ok := s.offlineSceneIDOf(pl)
	if !ok {
		return
	}
	pos := pl.roleState.Position
	now := time.Now()
	for _, buyer := range catalog.Buyers() {
		if buyer.SceneID != sceneID {
			continue
		}
		if dist2D(pos[0], pos[2], buyer.X, buyer.Z) > abductSaleRange {
			continue
		}
		hour := now.Hour()
		if buyer.StartHour > 0 && (hour < buyer.StartHour || hour > buyer.EndHour) {
			continue // 买家不收货的时辰
		}
		s.abductSell(pl, shadow, buyer.ID)
		return
	}
}

// abductSell 成交：买家付钱（AbductNpcSale 按目标实力档），目标按性别转
// CvtJobSaleBoy/Girl 卖身为奴（缺表＝卖了就自由）。
func (s *Server) abductSell(pl *Player, shadow *Player, buyerID string) {
	catalog := s.offlineCatalogOf()
	off := shadow.roleState.Offline
	comp := catalog.Comp(int(shadow.roleState.JingMaiState.PowerLevel))
	pl.roleState.Money += comp.AbductSale
	pl.offlineCarry = ""
	off.AbductorBy = ""
	boy, girl := catalog.SlaveJobs()
	saleJob := boy
	if shadow.roleState.Sex == 1 {
		saleJob = girl
	}
	if saleJob != "" {
		if _, has := catalog.Job(saleJob); has {
			off.SoldJobID = saleJob // 卖身为奴（下次换活/登场 shadowArmJob 走它）
		}
	}
	if off.SoldJobID == "" {
		off.Abducted = false // 没有奴工表：卖了就自由
	}
	off.AppendInteract(rolestate.OfflineInteract{
		DateUnix: time.Now().Unix(), ID: "abduct_sale", Text: "desc_interact_abduct_sale",
		Name: pl.Name,
	})
	s.pushCurrencies(pl)
	s.sendRoleSave(pl)
	s.trace("offline: %s 把 %s 卖给 %s（+%d 文，奴工 %s）",
		pl.Name, shadow.Name, buyerID, comp.AbductSale, off.SoldJobID)
}

// handleOfflineSetFree C2S 821 [类型, 目标名]：赎身。类型 1＝选中被卖身的
// 化身（侠士帮赎，名字来自选靶）；类型 2＝给自己赎（被卖身的玩家上线后）。
// 赎金＝目标实力档的 FreePay（碎银）。
func (s *Server) handleOfflineSetFree(pl *Player, message entergen.CustomInbound) {
	if !s.requireRoleState(pl, clientCustomOfflineSetFree) {
		return
	}
	if len(message.Values) < 3 {
		return
	}
	freeType := int(message.Values[1].Int32)
	catalog := s.offlineCatalogOf()
	if catalog == nil {
		return
	}
	if freeType == 2 {
		// 自赎：被卖身的玩家自己付。
		off := pl.roleState.Offline
		if off == nil || !off.Abducted || off.SoldJobID == "" {
			return
		}
		freePay := catalog.Comp(int(pl.roleState.JingMaiState.PowerLevel)).FreePay
		if pl.roleState.Money < freePay {
			return
		}
		pl.roleState.Money -= freePay
		off.Abducted, off.SoldJobID = false, ""
		s.pushCurrencies(pl)
		s.sendRoleSave(pl)
		s.trace("offline: %s 自赎 %d 文", pl.Name, freePay)
		return
	}
	name := message.Values[2].Text
	shadow, ok := s.offline.shadows[name]
	if !ok || shadow.roleState.Offline == nil {
		return
	}
	off := shadow.roleState.Offline
	if !off.Abducted {
		return
	}
	freePay := catalog.Comp(int(shadow.roleState.JingMaiState.PowerLevel)).FreePay
	if pl.roleState.Money < freePay {
		return
	}
	pl.roleState.Money -= freePay
	abductor := off.AbductorBy
	off.Abducted, off.SoldJobID, off.AbductorBy = false, "", ""
	off.AppendInteract(rolestate.OfflineInteract{
		DateUnix: time.Now().Unix(), ID: "setfree", Text: "desc_interact_setfree",
		Name: pl.Name,
	})
	// 绑匪携带同步清（赎走时它还背着人）。
	if carrier := s.players.FindByName(abductor); carrier != nil && carrier.offlineCarry == name {
		carrier.offlineCarry = ""
	}
	s.pushCurrencies(pl)
	s.sendRoleSave(pl)
	s.trace("offline: %s 帮 %s 赎身（%d 文）", pl.Name, name, freePay)
}

// handleGiveupAbduct C2S 822（零参）：绑匪放弃——目标自由、携带清空。
func (s *Server) handleGiveupAbduct(pl *Player) {
	if !s.requireRoleState(pl, clientCustomGiveupAbduct) {
		return
	}
	name := pl.offlineCarry
	if name == "" {
		return
	}
	s.offlineReleaseCarry(pl)
	s.trace("offline: %s 放弃绑架 %s", pl.Name, name)
}

// offlineReleaseCarry 释放携带的被绑目标（822 放弃 / playerLeave 绑匪掉线共用）：
// 目标恢复常态；卖身已成交（SoldJobID 非空）的不动——那不是携带态。
func (s *Server) offlineReleaseCarry(pl *Player) {
	name := pl.offlineCarry
	pl.offlineCarry = ""
	if name == "" {
		return
	}
	if shadow, ok := s.offline.shadows[name]; ok && shadow.roleState.Offline != nil {
		off := shadow.roleState.Offline
		if off.Abducted && off.SoldJobID == "" {
			off.Abducted, off.AbductorBy = false, ""
			s.trace("offline: %s 的携带 %s 已释放", pl.Name, name)
		}
	}
}

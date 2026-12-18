// offlinefee.go 打赏（设计书 §7.5；C2S 816 → S2C 117 → C2S 817）。金额走
// offline_fee.ini 的九档（Fee_Amount），名义对目标打工的 FeeType；回礼按
// RatioFree:RatioPay 掷「白送 / 低价卖」，池按 SelfPrizeRandom（缺节回落
// "2"/"1"/"0"，A11）；「打赏后一段时间不再接受打赏」的时长表里没有——
// 定 10 分钟（A10）。
package fssoloworld

import (
	"strconv"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/offlinedata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
)

// offlineFeeCooldown 打赏冷却（A10：10 分钟）。
var offlineFeeCooldown = rule.Duration("Offline", "FeeCooldown", "MS", 10*time.Minute, "打赏回礼的冷却")

// offlineOffer 打赏者会话上挂起的回礼待答复（817 兑现一次）。
type offlineOffer struct {
	item   string
	num    int
	price  int64
	free   bool
	until  time.Time
	shadow string // 回礼来源化身名（117 的 name）
	desc   string
}

// handleOfflineInteract C2S 816 [目标名 wstr, 档, 类型]。
func (s *Server) handleOfflineInteract(pl *Player, message entergen.CustomInbound) {
	if !s.requireRoleState(pl, clientCustomOfflineInteract) {
		return
	}
	if len(message.Values) < 4 {
		return
	}
	name := message.Values[1].Text
	tier := int(message.Values[2].Int32)
	feeType := int(message.Values[3].Int32)
	catalog := s.offlineCatalogOf()
	shadow, ok := s.offline.shadows[name]
	if catalog == nil || !ok || shadow.offlineSh == nil || shadow.roleState.Offline == nil {
		return // 目标不在场：静默
	}
	off := shadow.roleState.Offline
	if off.Trustee != nil {
		return // 离线修炼态不可打赏
	}
	job, has := catalog.Job(off.JobID)
	if !has || job.FeeType != feeType {
		return // 名义不符
	}
	if tier < 0 || tier > 8 {
		return
	}
	// 回礼组：名义 × 四档（0-1 / 2-3 / 4-5 / 6-8）。
	interact, hasInteract := catalog.InteractByTypeTier(feeType, offlineTierIndex(tier))
	now := time.Now()
	if now.Unix() < off.FeeCoolUntil {
		// 官服的冷却是 buf_offline_fee_cd buff 位（string_buff_desc）；一期用
		// m1 系统提示替代（treasureNotice＝参考服 sendSystemInfo 同形）。
		s.treasureNotice(pl, "desc_buf_offline_fee_cd_0")
		return
	}
	// 档位按打赏者实力点数显隐（客户端 is_visible_fee_sub_level_N 的服务端复核）。
	if int64(tier+1)*10 > int64(pl.roleState.JingMaiState.PowerLevel)+10 {
		return
	}
	amount := catalog.FeeTier(tier)
	if pl.roleState.Money < amount {
		return // 碎银不足：静默（客户端余额可见）
	}
	pl.roleState.Money -= amount
	off.Douceur += amount
	off.FeeCoolUntil = now.Add(offlineFeeCooldown).Unix()
	// 交互记录（333）：id＝交互组序号、text＝白送文案键（有回礼组才有）。
	entry := rolestate.OfflineInteract{DateUnix: now.Unix(), ID: job.ID, Name: pl.Name}
	if hasInteract {
		entry.ID = strconv.Itoa(interact.Section)
		entry.Text = interact.DescFree
	}
	off.AppendInteract(entry)
	// 目标动作：给看得到化身的客户端。
	if job.FeeAction != "" {
		id := shadow.wireIdent()
		if frame, err := entergen.NpcStateFrame(id.objectID, id.ownerID, job.FeeAction); err == nil {
			s.shadowSend(shadow, frame)
		}
	}
	s.pushCurrencies(pl)
	s.sendRoleSave(pl)

	// 掷回礼：1:9 白送 / 低价卖（坏行 0:0 视作全白送，不除零）。
	if !hasInteract {
		return
	}
	freePercent := 100
	if sum := interact.RatioFree + interact.RatioPay; sum > 0 {
		freePercent = interact.RatioFree * 100 / sum
	}
	free := offlineRoll100(now, freePercent)
	gift, giftOK := offlineRollGift(catalog, interact.SelfPrizeRandom, now)
	if !giftOK {
		return // 回礼池全缺：只打赏无回礼（A11 回落失败面）
	}
	// 白送价归零（117 的 money 与 817 的扣款同源）。
	price := gift.Price
	if free {
		price = 0
	}
	desc := interact.DescFree
	if !free {
		desc = interact.DescPay
	}
	pl.offlineOffer = &offlineOffer{
		item: gift.Item, num: gift.Count, price: price,
		free: free, until: now.Add(time.Minute), shadow: name, desc: desc,
	}
	// S2C 117 (prize_type, item_id, num, money_type, money, name, desc)。
	prizeType := int32(offlineGiftFree)
	if !free {
		prizeType = offlineGiftPay
	}
	values := []entergen.CustomValue{
		entergen.CustomInt(prizeType),
		entergen.CustomString(gift.Item),
		entergen.CustomInt(int32(gift.Count)),
		entergen.CustomInt(1), // 币种：碎银
		entergen.CustomInt64(price),
		entergen.CustomString(name),
		entergen.CustomString(desc),
	}
	if frame, err := entergen.CustomMessageFrame(serverCustomOfflineFeePrize, values...); err == nil {
		s.sendToClient(pl, frame)
	}
	s.trace("offline: %s 打赏 %s 档%d %d 文 → 回礼 %s×%d %s",
		pl.Name, name, tier, amount, gift.Item, gift.Count, map[bool]string{true: "白送", false: "低价"}[free])
}

// handleOfflineFeePrize C2S 817：兑现回礼（白送直接给；低价卖扣碎银）。
func (s *Server) handleOfflineFeePrize(pl *Player) {
	if !s.requireRoleState(pl, clientCustomOfflineFeePrize) {
		return
	}
	offer := pl.offlineOffer
	if offer == nil || time.Now().After(offer.until) {
		pl.offlineOffer = nil
		return
	}
	pl.offlineOffer = nil
	if !offer.free {
		if pl.roleState.Money < offer.price {
			return // 钱不够：放弃（offer 已清，可重新打赏）
		}
		pl.roleState.Money -= offer.price
	}
	item, frames, err := s.grantBagItem(pl, offer.item, offer.num, 1)
	if err != nil {
		if !offer.free {
			pl.roleState.Money += offer.price // 入包失败退款
		}
		return
	}
	for _, frame := range frames {
		s.sendToClient(pl, frame)
	}
	s.pushCurrencies(pl)
	s.sendRoleSave(pl)
	s.trace("offline: %s 兑现回礼 %s×%d（uid=%s）", pl.Name, offer.item, offer.num, item.UID)
}

const (
	offlineGiftFree = 1
	offlineGiftPay  = 2
)

// offlineTierIndex 九档 → 四档回礼组（档 0..8 → 0..3：0-1 / 2-3 / 4-5 / 6-8，
// 服务端口径——金额越高回礼组越好）。
func offlineTierIndex(tier int) int {
	switch {
	case tier <= 1:
		return 0
	case tier <= 3:
		return 1
	case tier <= 5:
		return 2
	default:
		return 3
	}
}

// offlineRollGift 回礼池：SelfPrizeRandom 组（"1".."4"）缺节回落 "2"/"1"/"0"
// （A11），池内均匀随机一行。
func offlineRollGift(catalog *offlinedata.Catalog, spr int, now time.Time) (offlinedata.Gift, bool) {
	for _, pool := range []string{offlinePoolName(spr), "2", "1", "0"} {
		rows := catalog.Gifts(pool)
		if len(rows) == 0 {
			continue
		}
		return rows[int(now.UnixNano()%int64(len(rows)))], true
	}
	return offlinedata.Gift{}, false
}

func offlinePoolName(spr int) string {
	if spr < 1 || spr > 4 {
		return "0"
	}
	return string(rune('0' + spr))
}

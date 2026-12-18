package fssoloworld

// attirecopy.go C2S 689 [689, "<装备 ConfigID>", num, use_type]（CLIENT_CUSTOMMSG_
// ATTIRE_EQUIP_COPY）：梳妆阁「拓印」页把装备自身的外观印成图纸道具（form_attire_copy.lua：
// 把背包装备页的帽 / 衣 / 裤 / 鞋拖进格 → 数量 1..30 → 读条约半秒 →
// custom_attire_equip_copy_msg）。客户端先自己拦掉：不是装备页拖来的（16624）/ 异性装备
//（16599）/ 改变过外观的件（ReplacePack>0，16598）/ 规则表没映射或图纸不存在（attire_copy_2 /
// 16627）/ 凭证不够（16630）；官银那条路客户端不验余额。
//
// 映射（share/rule/attireequipcopy.ini，attire_manager:GetEquipCopyItemConfigID 同款）：
// [EquipCopyItem] 装备 ConfigID=来源 → 图纸 ConfigID＝"Tab_b_<来源>"（男）/ "Tab_g_<来源>"
//（女）；[Global] AttireEquipCopyCost＝每张的官银价（10000＝10 两，界面 ui_attire_save_10）。
//
// 受理：背包装备页里有这件、没绑图纸、帽 / 衣 / 裤 / 鞋、性别相符 → 图纸在本号性别的目录里
// → 核资（use_type 0 官银 cost×num / 1 拓印凭证 item_attire_ty×num）→ 入包预检（凭证路径
// 扣凭证腾出的格子算数；放不下整单不动）→ 扣凭证 / 图纸入包 / 扣官银 → 官银余额帧 →
//（官银路径）m1[2,"16597",扣除额]「拓印成功！扣除{@0:$锭两文}！」→ 落档。装备不消耗
//（页面文案没有一句说装备会消失）。凭证路径没有对应的成功文案，只回入包行与扣件帧。
// 不受理＝零应答留痕，一件不动、一分不扣（购销同方言）。官服对 689 的回包没有抓包样本。

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/attire"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/exchangedata"
	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/itemdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
)

const (
	// attireCopyCapital 官银（CapitalType2，界面「消耗官银」）。
	attireCopyCapital int32 = 2
	// attireCopyTicketItem 拓印凭证（form_attire_copy HasBuchangeItem("item_attire_ty", num)）。
	attireCopyTicketItem = "item_attire_ty"
	// attireCopySuccessTextID systeminfo「拓印成功！扣除{@0:$锭两文}！」。
	attireCopySuccessTextID = "16597"
)

var (
	// attireCopyMaxNum 拓印页数量框上限（form_attire_copy refresh_prize 夹到 1..30）。
	attireCopyMaxNum = rule.Int32("Player", "CopyMaxNum", "Value", 30, "拓印页数量框上限（form_attire_copy refresh_prize 夹到 1..30）")
	// attireCopyCostDefault 规则表没写价钱（≤0）时按客户端写死的每张 10000（refresh_prize）。
	attireCopyCostDefault = int64(rule.Int("Player", "CopyCostDefault", "Value", 10000, "规则表没写价钱（≤0）时按客户端写死的每张 10000（refresh_prize）"))
)

// ---- 拓印规则表 ----

// attireCopyRule 拓印规则表的一次装载。
type attireCopyRule struct {
	cost  int64             // 每张图纸的官银价（[Global] AttireEquipCopyCost）
	items map[string]string // 装备 ConfigID → 图纸来源名（[EquipCopyItem]）
}

var (
	attireCopyMu     sync.Mutex
	attireCopyCached *attireCopyRule
	attireCopyTried  string
)

// attireCopyRuleOf 拓印规则表（进程级缓存，数据根锚定与图纸目录同款；全缺返回 nil——
// 689 不受理）。
func (s *Server) attireCopyRuleOf() *attireCopyRule {
	roots := skillDataRoots()
	if len(roots) == 0 {
		return nil
	}
	key := strings.Join(roots, "\x00")
	attireCopyMu.Lock()
	defer attireCopyMu.Unlock()
	if key == attireCopyTried {
		return attireCopyCached
	}
	attireCopyTried, attireCopyCached = key, nil
	for _, root := range roots {
		data, err := sharedata.ReadTextFile(filepath.Join(root, "share", "rule", "attireequipcopy.ini"))
		if err != nil {
			continue
		}
		rule := &attireCopyRule{items: map[string]string{}}
		_ = fskit.ParseItems(data, func(section, key, value string) error { // 回调不返回错误，ParseItems 不会失败
			key, value = strings.TrimSpace(key), strings.TrimSpace(value)
			switch {
			case strings.EqualFold(section, "Global") && strings.EqualFold(key, "AttireEquipCopyCost"):
				rule.cost, _ = strconv.ParseInt(value, 10, 64)
			case strings.EqualFold(section, "EquipCopyItem") && key != "" && value != "":
				rule.items[key] = value
			}
			return nil
		})
		if len(rule.items) == 0 {
			continue
		}
		attireCopyCached = rule
		s.trace("attire copy rule loaded from %s（%d 件装备、每张官银 %d）", root, len(rule.items), rule.cost)
		break
	}
	if attireCopyCached == nil {
		s.trace("attire copy rule unavailable（候选根 %v）：拓印不可用", roots)
	}
	return attireCopyCached
}

// resetAttireCopyRule 清拓印规则表缓存（测试缝）。
func resetAttireCopyRule() {
	attireCopyMu.Lock()
	attireCopyTried, attireCopyCached = "", nil
	attireCopyMu.Unlock()
}

// ---- C2S 689 拓印 ----

// handleAttireEquipCopy C2S 689：把背包装备页里的一件帽 / 衣 / 裤 / 鞋的外观拓成 num 张图纸。
func (s *Server) handleAttireEquipCopy(pl *Player, message entergen.CustomInbound) {
	if len(message.Values) != 4 || !customIsText(message.Values[1]) {
		s.trace("attire copy: 畸形 values=%d client=%d", len(message.Values), pl.Conn1)
		return
	}
	equipCfg := strings.TrimSpace(message.Values[1].Text)
	num, okNum := message.Values[2].ExactInt32()
	useType, okType := message.Values[3].ExactInt32()
	if !okNum || !okType || num < 1 || num > attireCopyMaxNum || (useType != 0 && useType != 1) {
		s.trace("attire copy: 越界 equip=%q num=%d use_type=%d client=%d", equipCfg, num, useType, pl.Conn1)
		return
	}
	st := &pl.roleState
	catalog, rule := s.attireCatalogOf(), s.attireCopyRuleOf()
	if catalog == nil || rule == nil {
		s.trace("attire copy: 图纸目录 / 拓印规则表不可用 client=%d", pl.Conn1)
		return
	}
	source, ok := rule.items[equipCfg]
	if !ok {
		s.trace("attire copy: %s 拓印规则表没有映射，不受理 client=%d", equipCfg, pl.Conn1)
		return
	}
	sex := attireSexOf(st.Sex)
	bpCfg := "Tab_b_" + source
	if sex == attire.SexFemale {
		bpCfg = "Tab_g_" + source
	}
	if bp, ok := catalog.Get(bpCfg); !ok || bp.Sex != sex {
		s.trace("attire copy: %s 的图纸 %s 本号性别没有，不受理 client=%d", equipCfg, bpCfg, pl.Conn1)
		return
	}
	def, ok := s.itemCatalogOf().Definition(equipCfg)
	if !ok {
		s.trace("attire copy: %s 无模板行，不受理 client=%d", equipCfg, pl.Conn1)
		return
	}
	if why := attireCopySourceProblem(st, equipCfg, sex, def); why != "" {
		s.trace("attire copy: %s %s，不受理 client=%d", equipCfg, why, pl.Conn1)
		return
	}
	target, ok := s.itemCatalogOf().Lookup(bpCfg)
	if !ok {
		s.trace("attire copy: 图纸 %s 无目录条目，不受理 client=%d", bpCfg, pl.Conn1)
		return
	}
	// 核资（纯读）：官银 / 凭证不够的一件不动、一分不扣。
	var cost int64
	if useType == 0 {
		cost = rule.cost
		if cost <= 0 {
			cost = attireCopyCostDefault
		}
		cost *= int64(num)
		if !shopCanPay(st, attireCopyCapital, cost) {
			s.trace("attire copy: %s ×%d 需%s %d 现有 %d client=%d", equipCfg, num, shopCapitalName(attireCopyCapital),
				cost, shopBalance(st, attireCopyCapital), pl.Conn1)
			return
		}
	} else if shopBagCount(st, attireCopyTicketItem) < int(num) {
		s.trace("attire copy: %s ×%d 需%s ×%d 现有 %d client=%d", equipCfg, num, attireCopyTicketItem, num,
			shopBagCount(st, attireCopyTicketItem), pl.Conn1)
		return
	}
	// 入包预检：凭证路径在副本上先把凭证扣掉再试放（扣凭证腾出的格子算数）。放不下整单不动。
	sim := rolestate.RoleState{BagItems: slices.Clone(st.BagItems)}
	if useType == 1 {
		shopSimTake(&sim.BagItems, attireCopyTicketItem, int(num))
	}
	if !bagFitsUnits(&sim, bpCfg, target, int(num)) {
		s.trace("attire copy: %s ×%d 背包放不下（已计扣凭证腾位）client=%d", bpCfg, num, pl.Conn1)
		return
	}

	// 成交：扣凭证 → 图纸入包 → 扣官银 + 余额帧 + 文案 → 落档。
	if useType == 1 {
		s.shopConsume(pl, []exchangedata.Cost{{Item: attireCopyTicketItem, Count: num}}, 1)
	}
	if !s.grantItemUnits(pl, bpCfg, int(num), "attire copy", func(item rolestate.BagItem, id string) {
		s.pushBagRow(pl, item, id)
	}) {
		s.trace("attire copy: %s ×%d 入包失败（预检已过，口径脱节）use_type=%d client=%d", bpCfg, num, useType, pl.Conn1)
		s.sendRoleSave(pl)
		return
	}
	if useType == 0 {
		shopPay(st, attireCopyCapital, cost)
		s.pushCapitalFrame(pl, attireCopyCapital)
		if tip, err := entergen.CustomMessageFrame(1, entergen.CustomInt(2),
			entergen.CustomString(attireCopySuccessTextID), entergen.CustomInt(int32(cost))); err != nil {
			s.trace("attire copy: 16597 帧编码失败 client=%d: %v", pl.Conn1, err)
		} else {
			s.sendToClient(pl, tip)
		}
	}
	s.sendRoleSave(pl)
	s.trace("attire copy: %s 拓印 %s → %s ×%d use_type=%d client=%d", pl.Name, equipCfg, bpCfg, num, useType, pl.Conn1)
}

// attireCopySourceProblem 这件装备能不能拿来拓印：背包装备页里有、没绑图纸（客户端对
// ReplacePack>0 的件回 16598）、帽 / 衣 / 裤 / 鞋、性别相符。返回不受理的缘故，空串＝能拓。
// 性别口径与穿戴门槛同款：NeedSex 0 男 / 1 女 / 2 不限。
func attireCopySourceProblem(st *rolestate.RoleState, equipCfg string, sex int, def *itemdata.Definition) string {
	if attire.BlueprintItemTypeFor(def.ItemType()) == 0 {
		return "不是帽 / 衣 / 裤 / 鞋"
	}
	if needSex := def.Int("NeedSex"); needSex < 2 && needSex != sex-1 {
		return "性别不符"
	}
	why := "背包装备页里没有这件"
	for i := range st.BagItems {
		row := &st.BagItems[i]
		if row.ViewID != 2 || row.ConfigID != equipCfg {
			continue
		}
		if row.Blend != "" {
			why = "改变过外观（绑着图纸）"
			continue
		}
		return ""
	}
	return why
}

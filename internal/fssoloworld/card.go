package fssoloworld

// card.go 风物志（卡牌）：
//
//   - 卡牌目录缓存（internal/carddata：读 <数据根>/share/rule/card.ini 与 share/item/
//     tool_item.ini 的卡牌道具节）与帧层取面登记（entergen.SetCosmeticLayers /
//     SetCardSkillIds：外观装饰层、0x0D 的 Hair / 装饰属性、View40 预留段）；
//   - 记录表（官方 0x0A 表按名取下标，entergen/cardframes.go）：CardRec 收集位图 /
//     UseCardRec 穿戴 / CardSkillRec 生效技能 / FashionSuitRec 已激活服装——登录与
//     切图重入往新建的玩家对象上整推（pushCardRecords），运行期变化按「倒序删旧行 →
//     整表重加」重建（行数记在 Player.cosmetic）；
//   - C2S 180 [180, sub, …]（form_card_* → custom_card）：0 穿戴 [180,0,卡号] / 1 全脱 /
//     11 保存形象 [180,11,flag,卡号…]（整表替换）/ 2 卡牌技能施放 [180,2,技能[,x,y,z]]；
//     其余子令（3 兑换 / 5 替换 / 6 显示 / 7 收集 / 8 领奖 / 9 10 舞蹈 / 12 套装序 /
//     14 骑乘）留痕不受理；
//   - 按持有解锁（用户裁决）：卡牌道具入包（stackOrAddBagItem / grantBagItemTraits 漏斗）
//     与登录扫描背包即收进收集集，穿戴要求已收集；
//   - 卡牌道具右键使用（msg31，itemclass.go 的 CardItem 族）＝获得对应风物志：收进收集
//     集 → CardRec 重建 → 扣件（官方文案「右击可以使用，获得对应风物志」）；
//   - 面具卡：m169 挂 / 摘 buf_fwz_{b,g}_faceNN（增量 diff；名义时长 3650 天）；
//   - 外观收口：外观组组尾带非空的 WeaponMode / Cloak / Waist / CardDecorates，装饰头模在位
//     带 Hair＝空；这些撤掉后显式回空 / 回推（cosmeticRestoreProps 按备忘发）；登录 / 重入
//     时物化帧 0x0D 已按装饰层下发过，pushCardRecords 先按它记备忘；
//   - GM card <who> list | grantall | equip <卡号> | unequip [卡号] | give <卡号> | push。
//
// 显示跟人物面板的档位走（ShowEquipType，C2S 61；用户 2026-12-04 裁决）：0 江湖装只显示
// 真实装备、1 身份装显示栏位里的整套声明的部位、2 时装显示卡牌 + 时装分件声明的部位。
// 回落线只有两条——身份装 > 装备、风物志 > 装备，互不回落：选中的那一层没声明的身体部位
// 就是真实装备（帽 / 裤鞋这类小件和有衣的整套 / 时装一样，没有「在显示就显裸身」的特例）。
// 穿卡 / 穿身份装不自动切档位；卡牌技能跟穿戴不跟档位；面具 buff 跟档位（只在时装档挂）。
// 快照在 cosmeticLayersOf 按存档与目录算，槽位合成在 entergen/cosmetic.go。

import (
	"fmt"
	"net"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/carddata"
	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/equipdata"
	"github.com/lizhanyin/9yin-server-go/internal/itemdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// cardMaskBuffDuration 面具 buff 的名义时长：buff_static[18381] LifeTimeType=2（永久 /
// 特殊），客户端不会因到期摘面具；m169 仍要带到期毫秒（游戏纪元），给足够长即可。
const cardMaskBuffDuration = 3650 * 24 * time.Hour

// cardMaxEquipped 穿戴中卡牌数上限（客户端面板按类一槽，正常到不了；防畸形包把
// UseCardRec / 外观合成撑大）。
const cardMaxEquipped = 32

// ---- 会话态 ----

// cosmeticSession 风物志 / 身份装的会话态（Player.cosmetic；连接生命周期，不落库）。
type cosmeticSession struct {
	// rows 客户端玩家对象上现挂的四张记录表行数（活对象上重建先按它倒序删）。
	rows struct {
		cardRec, useCard, cardSkill, fashionSuit int
	}
	// skills View40 预留段（785 起）现挂的卡牌技能。
	skills []string
	// maskBuff 客户端当前挂着的面具 buff 名（空＝没挂）。
	maskBuff string
	// hairCleared / weaponModeSet 客户端当前的 Hair / WeaponMode 是否被装饰层顶过；deco
	// 客户端当前挂着的装饰属性值（Cloak / Waist / CardDecorates 的上次非空值）。外观组只带
	// 非空值，装饰层撤掉后这些都要显式回推 / 回空。
	hairCleared, weaponModeSet bool
	deco                       map[string]string
}

// cosmeticDecoNames 外观组组尾的三个装饰属性（0x0D 与 0x10 同一份，cosmetic.go CosmeticProps）。
var cosmeticDecoNames = []string{"Cloak", "Waist", "CardDecorates"}

// decoValues 此刻装饰层给出的装饰属性非空值（Cloak / Waist / CardDecorates）；没有就是 nil。
func decoValues(layers entergen.CosmeticLayers, has bool) map[string]string {
	if !has {
		return nil
	}
	var out map[string]string
	for _, item := range []struct{ name, value string }{{"Cloak", layers.Cloak}, {"Waist", layers.Waist}, {"CardDecorates", layers.Decorates}} {
		if item.value != "" {
			if out == nil {
				out = map[string]string{}
			}
			out[item.name] = item.value
		}
	}
	return out
}

// cosmeticMemoFromMaterialize 登录 / 切图重入：物化帧 0x0D 先于记录整推下发，已按装饰层带了
// Hair / WeaponMode / 装饰属性（装饰头模在位 Hair＝空、卡武器在位带 WeaponMode）——把客户端
// 这一刻的状态记进 memo，之后头模 / 卡武器 / 装饰属性撤掉（脱卡、切档）才会回推。只靠武器卡
// 的那次外观组补推来记，没带武器卡的号登录后第一次撤头模就回不了发型（2026-12-04 审查）。
func cosmeticMemoFromMaterialize(pl *Player) {
	layers, has := entergen.CosmeticOf(&pl.roleState)
	pl.cosmetic.hairCleared = has && entergen.CosmeticHead(layers) != ""
	pl.cosmetic.weaponModeSet = has && layers.WeaponMode != ""
	pl.cosmetic.deco = decoValues(layers, has)
}

// resetCosmeticSession 新一次进场（登录 / 切图重入）之前：玩家对象是新建的，客户端上
// 什么都没挂。
func resetCosmeticSession(pl *Player) {
	pl.cosmetic = cosmeticSession{}
}

// ---- 数据目录 ----

var (
	cardCatalogMu     sync.Mutex
	cardCatalogCached *carddata.Catalog
	cardCatalogTried  string
)

// cardCatalogOf 卡牌目录（进程级缓存，数据根锚定与装备目录同款；全缺返回 nil——风物志
// 不可用：不推记录表、180 不受理，身份装 / 时装层仍可用）。
func (s *Server) cardCatalogOf() *carddata.Catalog {
	roots := skillDataRoots()
	if len(roots) == 0 {
		return nil
	}
	key := strings.Join(roots, "\x00")
	cardCatalogMu.Lock()
	defer cardCatalogMu.Unlock()
	if key == cardCatalogTried {
		return cardCatalogCached
	}
	cardCatalogTried, cardCatalogCached = key, nil
	for _, root := range roots {
		catalog, err := carddata.Load(root)
		if err != nil {
			continue
		}
		cardCatalogCached = catalog
		s.trace("card catalog loaded from %s（%d 张卡牌）", catalog.Source(), catalog.Len())
		break
	}
	if cardCatalogCached == nil {
		s.trace("card catalog unavailable（候选根 %v）：风物志卡牌不可用", roots)
	}
	return cardCatalogCached
}

// cardCatalogSnapshot 卡牌目录的已装载快照（帧层钩子没有 Server 实例；没装载过 nil）。
func cardCatalogSnapshot() *carddata.Catalog {
	cardCatalogMu.Lock()
	defer cardCatalogMu.Unlock()
	return cardCatalogCached
}

// equipCatalogSnapshot 装备目录的已装载快照（同上）。
func equipCatalogSnapshot() *equipdata.Catalog {
	equipCatalogMu.Lock()
	defer equipCatalogMu.Unlock()
	return equipCatalogCached
}

// resetCardCatalog 清卡牌目录缓存（测试缝；连带撤销帧层的装饰层登记面）。
func resetCardCatalog() {
	cardCatalogMu.Lock()
	cardCatalogTried, cardCatalogCached = "", nil
	cardCatalogMu.Unlock()
	entergen.SetCosmeticLayers(nil)
	entergen.SetCardSkillIDs(nil)
}

// registerCosmetic 给帧层登记装饰层取面：外观合成（cosmeticLayersOf）与 View40 预留段的
// 卡牌技能（activeCardSkills）。卡牌与装备目录都不可用时撤销（外观回旧口径）。
func (s *Server) registerCosmetic() {
	hasCards := s.cardCatalogOf() != nil
	hasEquip := s.equipCatalogOf() != nil
	if !hasCards && !hasEquip {
		entergen.SetCosmeticLayers(nil)
		entergen.SetCardSkillIDs(nil)
		return
	}
	entergen.SetCosmeticLayers(cosmeticLayersOf)
	entergen.SetCardSkillIDs(func(st rolestate.RoleState) []string { return activeCardSkills(&st) })
}

// ---- 装饰层合成 ----

// heldWeaponType 手持武器（槽 22）的兵器种类（101 单刀…）；没穿 / 查不到 0。行上没记
// ItemType 的旧档按物品目录补。
func heldWeaponType(st *rolestate.RoleState) int32 {
	for i := range st.Equips {
		e := &st.Equips[i]
		if e.Slot != entergen.EquipSlotWeapon || e.ConfigID == "" {
			continue
		}
		if e.ItemType != 0 {
			return int32(e.ItemType)
		}
		if entry, ok := resolveItemCatalog(nil).Lookup(e.ConfigID); ok {
			return int32(entry.ItemType)
		}
		return 0
	}
	return 0
}

// cosmeticLayersOf 装饰层快照（帧层钩子）。按存档的显示档位三选一，不是把穿在身上的全
// 叠上去：
//
//	0 江湖装：只显示真实装备，卡牌 / 身份装 / 时装都不进快照。
//	1 身份装：栏位里的整套声明的部位 → Suit；没穿（或整套不可用）回落装备外观。
//	2 时装：卡牌 + 时装分件（fashion.go）声明的部位 → Cards / Pieces；两样都没声明身体
//	  部位时身体回落装备外观（只有装饰卡 / 武器卡在身也算这种）。
//
// 回落线只有两条——身份装 > 装备、风物志 > 装备，互不回落（风物志档不退到身份装，身份装
// 档不退到卡牌 / 分件）：选中那一层没声明的身体部位就是真实装备，帽 / 裤鞋这类小件和有衣
// 的整套 / 时装一样（用户 2026-12-04，没有「在显示就显裸身」的特例）。
//
// 卡牌：身体四槽按穿戴序合并（同部位后穿者胜）；武器卡只在与手持武器种类（card.ini
// ItemType）相同时顶上，取第一张匹配的，模型前缀推 WeaponMode；披风 → Cloak、腰饰 →
// Waist、背饰 / 臂饰 / 擂台旗 → CardDecorates（"back:m;Arm:m;Flag:m"）；坐骑卡不进
// 外观层（骑乘未接）。
func cosmeticLayersOf(st *rolestate.RoleState) entergen.CosmeticLayers {
	layers := entergen.CosmeticLayers{}
	sex := carddata.Sex(st.Sex)
	switch st.ShowEquipType {
	case 1:
		fashion := fashionLayersOf(st, sex)
		layers.Suit, layers.SuitHidden = fashion.suit, fashion.suitHidden
	case 2:
		layers = cardLayersOf(st, sex)
		fashion := fashionLayersOf(st, sex)
		layers.Pieces, layers.PiecesHidden = fashion.pieces, fashion.piecesHidden
	}
	return layers
}

// cardLayersOf 穿戴中卡牌的装饰层（身体四槽 / 武器卡 / 装饰卡）。
func cardLayersOf(st *rolestate.RoleState, sex int) entergen.CosmeticLayers {
	layers := entergen.CosmeticLayers{}
	catalog := cardCatalogSnapshot()
	if catalog == nil || len(st.Cards.Equipped) == 0 {
		return layers
	}
	layers.Cards = map[string]string{}
	decorates := map[string]string{}
	held := heldWeaponType(st)
	for _, id := range st.Cards.Equipped {
		card, ok := catalog.Get(id)
		if !ok {
			continue
		}
		if catalog.FaceBuff(id, carddata.Sex(st.Sex)) != "" {
			layers.MaskCard = int64(id) // 面具卡：后穿者胜（与 maskBuffOf 同判据；旁观者建档的 CurMaskCard）
		}
		for part, model := range catalog.Slots(id, sex) {
			switch part {
			case "Weapon":
				if layers.Weapon == "" && held != 0 && card.ItemType == held {
					layers.Weapon, layers.WeaponMode = model, carddata.WeaponModeOf(model)
				}
			case "Cloak":
				layers.Cloak = model
			case "Waist":
				layers.Waist = model
			case "Arm", "back", "Flag":
				decorates[part] = model
			case "Mount":
				// 坐骑卡走骑乘（180 子令 14，未接）
			default:
				layers.Cards[part] = model
			}
		}
	}
	var segs []string
	for _, part := range []string{"back", "Arm", "Flag"} {
		if model := decorates[part]; model != "" {
			segs = append(segs, part+":"+model)
		}
	}
	layers.Decorates = strings.Join(segs, ";")
	return layers
}

// ---- 生效卡牌技能 ----

// cardActiveSkillCards 此刻带技能生效的两张卡：武器卡＝第一张与手持武器种类匹配的，衣服卡
// ＝最后一张声明 Cloth 的。技能跟穿戴不跟显示档位——卡牌被档位藏起来（江湖装 / 身份装档）
// 时技能照常（用户 2026-12-04 裁决）。
func cardActiveSkillCards(st *rolestate.RoleState) (weaponCard, clothCard int32) {
	catalog := cardCatalogSnapshot()
	if catalog == nil || len(st.Cards.Equipped) == 0 {
		return 0, 0
	}
	sex := carddata.Sex(st.Sex)
	held := heldWeaponType(st)
	for _, id := range st.Cards.Equipped {
		card, ok := catalog.Get(id)
		if !ok {
			continue
		}
		slots := catalog.Slots(id, sex)
		if weaponCard == 0 && held != 0 && card.ItemType == held {
			if _, has := slots["Weapon"]; has {
				weaponCard = id
			}
		}
		if _, has := slots["Cloth"]; has {
			clothCard = id // 后穿者胜，与视觉合并同规则
		}
	}
	return weaponCard, clothCard
}

// cardSkillKnown 技能目录里有这个技能（View40 行要有 StaticData 才能被客户端解析）。
func cardSkillKnown(id string) bool {
	skillCatalogCache.mu.Lock()
	loaded, catalog := skillCatalogCache.loaded, skillCatalogCache.catalog
	skillCatalogCache.mu.Unlock()
	if !loaded || catalog == nil {
		return false
	}
	_, err := catalog.Definition(id, 1)
	return err == nil
}

// activeCardSkills 生效中的卡牌技能（去重、保持卡序；技能目录里没有的丢弃）——View40
// 预留段与 CardSkillRec 共用这一份。
func activeCardSkills(st *rolestate.RoleState) []string {
	catalog := cardCatalogSnapshot()
	if catalog == nil {
		return nil
	}
	weaponCard, clothCard := cardActiveSkillCards(st)
	seen := map[string]bool{}
	var out []string
	for _, id := range []int32{weaponCard, clothCard} {
		if id == 0 {
			continue
		}
		for _, skill := range catalog.Skills(id, carddata.Sex(st.Sex)) {
			if seen[skill] {
				continue
			}
			seen[skill] = true
			if cardSkillKnown(skill) {
				out = append(out, skill)
			}
		}
	}
	return out
}

// cardSkillOwner 技能是否由当前生效的卡牌授予；是则给那张卡。
func (s *Server) cardSkillOwner(pl *Player, skill string) (carddata.Card, bool) {
	catalog := s.cardCatalogOf()
	if catalog == nil || skill == "" {
		return carddata.Card{}, false
	}
	weaponCard, clothCard := cardActiveSkillCards(&pl.roleState)
	for _, id := range []int32{weaponCard, clothCard} {
		if id == 0 {
			continue
		}
		if slices.Contains(catalog.Skills(id, carddata.Sex(pl.roleState.Sex)), skill) {
			card, _ := catalog.Get(id)
			return card, true
		}
	}
	return carddata.Card{}, false
}

// ---- 收集（按持有解锁） ----

// cardCollected 这张卡是否已收集。
func cardCollected(st *rolestate.RoleState, id int32) bool {
	return slices.Contains(st.Cards.Collected, id)
}

// cardAddCollected 收进收集集（保持升序）；已收集返回 false。
func cardAddCollected(st *rolestate.RoleState, id int32) bool {
	if cardCollected(st, id) {
		return false
	}
	st.Cards.Collected = append(st.Cards.Collected, id)
	sort.Slice(st.Cards.Collected, func(i, j int) bool { return st.Cards.Collected[i] < st.Cards.Collected[j] })
	return true
}

// cardLoginPrepare 登录自愈：扫描背包里的卡牌道具收进收集集（持有即解锁）；收集集 /
// 穿戴表里目录外与越界的卡号剔掉。静默——记录表在 ClientReady 尾整推。
func (s *Server) cardLoginPrepare(pl *Player) {
	catalog := s.cardCatalogOf()
	st := &pl.roleState
	if catalog == nil {
		return
	}
	for i := range st.BagItems {
		if id, ok := catalog.CardOfItem(st.BagItems[i].ConfigID); ok {
			cardAddCollected(st, id)
		}
	}
	collected := st.Cards.Collected[:0]
	for _, id := range st.Cards.Collected {
		if _, known := catalog.Get(id); known {
			collected = append(collected, id)
		}
	}
	st.Cards.Collected = collected
	equipped := st.Cards.Equipped[:0]
	for _, id := range st.Cards.Equipped {
		if cardCollected(st, id) {
			equipped = append(equipped, id)
		}
	}
	st.Cards.Equipped = equipped
}

// cardCollectItem 物品入包后的收集钩子（stackOrAddBagItem / grantBagItemTraits 漏斗）：
// 是卡牌道具且还没收集 → 收进收集集、重推位图、落档。
func (s *Server) cardCollectItem(pl *Player, configID string) {
	catalog := s.cardCatalogOf()
	if catalog == nil {
		return
	}
	id, ok := catalog.CardOfItem(configID)
	if !ok {
		return
	}
	if !cardAddCollected(&pl.roleState, id) {
		return
	}
	s.pushCardRec(pl)
	s.sendRoleSave(pl)
	if pl.State == PlOnline {
		s.trace("card: 持有卡牌道具 %s → 收集卡 %d client=%d", configID, id, pl.Conn1)
	}
}

// planCardItems 风物志卡牌道具（script=CardItem，ItemType 88）的使用预检：右键使用＝
// 获得对应风物志（官方文案 desc_card_item_normal「右击可以使用，获得对应风物志」）。
// 卡牌道具在卡牌目录里有卡号才成立；已收集（持有即解锁）也受理——道具是激活凭证，
// 用掉即消耗，收集不变。
func planCardItems(s *Server, pl *Player, def *itemdata.Definition) (itemUsePlan, bool) {
	catalog := s.cardCatalogOf()
	if catalog == nil {
		return itemUsePlan{}, false
	}
	id, ok := catalog.CardOfItem(def.ID())
	if !ok {
		return itemUsePlan{}, false
	}
	return itemUsePlan{cardCollect: id}, true
}

// applyCardItemUse 卡牌道具使用落账：收进收集集（已收集不变）→ CardRec 位图重建帧
// （并进使用链的帧序、排在扣件之前）。
func (s *Server) applyCardItemUse(pl *Player, id int32, b *frameBuilder) {
	fresh := cardAddCollected(&pl.roleState, id)
	b.frames = append(b.frames, s.cardRecFrames(pl)...)
	s.trace("card: 使用卡牌道具 → 激活卡 %d（新收集 %t，共 %d 张）client=%d", id, fresh,
		len(pl.roleState.Cards.Collected), pl.Conn1)
}

// ---- 记录表推送 ----

// rebuildRecord 活对象上重建一张记录表：按 memo 记的旧行数倒序删，再从 0 行整推 rows；
// 旧行 0 只加、新表空只删。memo 同步成新行数。
func (s *Server) rebuildRecord(pl *Player, record uint16, oldRows *int, rows [][]entergen.RecordCell) {
	id := pl.entergenIdentity()
	frames, err := entergen.RecordRebuildFrames(id.ObjectID, id.OwnerID, record, *oldRows, rows)
	if err != nil {
		s.trace("card: 记录表 %d 重建帧编码失败 client=%d: %v", record, pl.Conn1, err)
		return
	}
	*oldRows = len(rows)
	s.sendFrames(pl, frames)
}

// cardRecord 记录表下标按官方名取。
func cardRecord(name string) uint16 { return clientdata.MustRecordIndexByName(name) }

// cardRecFrames 收集位图（CardRec）重建帧：按 memo 记的旧行数倒序删，再从 0 行整推；
// 不落线（调用方并进自己的帧序），memo 同步成新行数。
func (s *Server) cardRecFrames(pl *Player) [][]byte {
	rows := entergen.CardRecRows(carddata.CardRecBitmap(pl.roleState.Cards.Collected))
	id := pl.entergenIdentity()
	frames, err := entergen.RecordRebuildFrames(id.ObjectID, id.OwnerID, cardRecord("CardRec"), pl.cosmetic.rows.cardRec, rows)
	if err != nil {
		s.trace("card: 记录表 CardRec 重建帧编码失败 client=%d: %v", pl.Conn1, err)
		return nil
	}
	pl.cosmetic.rows.cardRec = len(rows)
	return frames
}

// pushCardRec 收集位图（CardRec）重建。
func (s *Server) pushCardRec(pl *Player) {
	s.sendFrames(pl, s.cardRecFrames(pl))
}

// pushUseCardRec 穿戴中的卡（UseCardRec）重建。
func (s *Server) pushUseCardRec(pl *Player) {
	rows := entergen.UseCardRecRows(pl.roleState.Cards.Equipped)
	s.rebuildRecord(pl, cardRecord("UseCardRec"), &pl.cosmetic.rows.useCard, rows)
}

// cardSkillRows 生效技能 → CardSkillRec 行 (技能, 半径 0, 射程 0, 卡号 u16)。
func (s *Server) cardSkillRows(pl *Player, skills []string) [][]entergen.RecordCell {
	rows := make([]entergen.CardSkillRow, 0, len(skills))
	for _, skill := range skills {
		card, _ := s.cardSkillOwner(pl, skill)
		rows = append(rows, entergen.CardSkillRow{Skill: skill, Card: card.ID})
	}
	return entergen.CardSkillRecRows(rows)
}

// pushCardSkillTable CardSkillRec 表重建（行数 memo 在表上）。
func (s *Server) pushCardSkillTable(pl *Player, skills []string) {
	rows := s.cardSkillRows(pl, skills)
	s.rebuildRecord(pl, cardRecord("CardSkillRec"), &pl.cosmetic.rows.cardSkill, rows)
}

// syncCardSkillViews View40 预留段与生效技能对齐：清掉上次挂的行，再按当前加。
func (s *Server) syncCardSkillViews(pl *Player, skills []string) {
	if slices.Equal(pl.cosmetic.skills, skills) {
		return
	}
	frames := make([][]byte, 0, len(pl.cosmetic.skills)+len(skills))
	for i := range pl.cosmetic.skills {
		if i >= entergen.CardSkillViewMax {
			break
		}
		frames = append(frames, entergen.ViewRemoveFrame(entergen.ViewportSkill, uint16(entergen.CardSkillViewBase+i)))
	}
	add, err := entergen.CardSkillViewRows(pl.roleState, skills)
	if err != nil {
		s.trace("card: View40 卡牌技能行编码失败 client=%d: %v", pl.Conn1, err)
		return
	}
	frames = append(frames, add...)
	pl.cosmetic.skills = append(pl.cosmetic.skills[:0], skills...)
	s.sendFrames(pl, frames)
}

// pushCardSkills 生效卡牌技能变了（穿脱卡 / 换武器 / 性别道具变化）：CardSkillRec 表
// 重建 + View40 预留段对齐。生效技能表没变零帧——所以可以挂在每次外观变化之后
// （pushEquipAppearance）：哪张武器卡生效取决于手持武器种类，换 / 卸武器也会改表
// （参考服 pushGearVisual 尾部同理）。
func (s *Server) pushCardSkills(pl *Player) {
	skills := activeCardSkills(&pl.roleState)
	if slices.Equal(pl.cosmetic.skills, skills) {
		return
	}
	s.pushCardSkillTable(pl, skills)
	s.syncCardSkillViews(pl, skills)
}

// pushCardRecords 登录 / 切图重入的四张记录表整推（玩家对象是刚建的：resetCosmeticSession
// 之后只加不删）+ 面具 buff 重挂。View40 预留段的行已在就绪簇的 SkillViewFrames 里（帧层
// 钩子），这里只落 memo。返回行数。
func (s *Server) pushCardRecords(pl *Player) int {
	resetCosmeticSession(pl)
	cosmeticMemoFromMaterialize(pl)
	s.pushCardRec(pl)
	s.pushUseCardRec(pl)
	pl.cosmetic.skills = append(pl.cosmetic.skills[:0], activeCardSkills(&pl.roleState)...)
	skills := s.cardSkillRows(pl, pl.cosmetic.skills)
	s.rebuildRecord(pl, cardRecord("CardSkillRec"), &pl.cosmetic.rows.cardSkill, skills)
	s.pushFashionSuitRec(pl)
	s.syncMaskBuff(pl)
	// 武器卡在位时登录 / 重入再整推一次外观组：物化帧 0x0D 不带 Weapon，客户端是按装备行
	// 穿的真武器——卡模型 / 卡动作集要靠这一组压过纸娃娃（参考服登录在装备行之后
	// pushCardVisual 同款）。没有武器卡时身体四槽 / 披风腰饰 0x0D 已带齐，不多发。
	if cosmeticLayersOf(&pl.roleState).Weapon != "" {
		s.pushEquipAppearance(pl)
	}
	return pl.cosmetic.rows.cardRec + pl.cosmetic.rows.useCard + pl.cosmetic.rows.cardSkill + pl.cosmetic.rows.fashionSuit
}

// ---- 面具卡 buff ----

// maskBuffFrame m169 面具 buff 挂 / 摘帧：[169, 0 挂 / 1 摘, buffID, 目标, 施法者, 目标名,
// 施法者名, 到期毫秒（游戏纪元）, 0]（与 combatbuff.go buffFrame 同形；目标与施法者都是本人）。
func (s *Server) maskBuffFrame(pl *Player, name string, add bool) ([]byte, error) {
	id := pl.wireIdent().orFixed()
	flag := int32(1)
	if add {
		flag = 0
	}
	return entergen.CustomMessageFrame(169, entergen.CustomInt(flag), entergen.CustomString(name),
		entergen.CustomObject(id.objectID, id.ownerID), entergen.CustomObject(id.objectID, id.ownerID),
		entergen.CustomString(pl.Name), entergen.CustomString(pl.Name),
		entergen.CustomInt64(filetimeMS(combatNow().Add(cardMaskBuffDuration))), entergen.CustomInt(0))
}

// maskBuffOf 此刻该挂的面具 buff：穿戴中的面具卡里最后一张（与 CurMaskCard 单值语义
// 一致）；面具是风物志的外观，跟显示档位——不在时装档不挂。
func (s *Server) maskBuffOf(pl *Player) string {
	catalog := s.cardCatalogOf()
	if catalog == nil || pl.roleState.ShowEquipType != 2 {
		return ""
	}
	want := ""
	for _, id := range pl.roleState.Cards.Equipped {
		if name := catalog.FaceBuff(id, carddata.Sex(pl.roleState.Sex)); name != "" {
			want = name
		}
	}
	return want
}

// syncMaskBuff 面具卡状态同步到客户端 buff 通道（增量 diff）：先摘旧名再挂新名。
func (s *Server) syncMaskBuff(pl *Player) {
	want := s.maskBuffOf(pl)
	if want == pl.cosmetic.maskBuff {
		return
	}
	if pl.cosmetic.maskBuff != "" {
		if frame, err := s.maskBuffFrame(pl, pl.cosmetic.maskBuff, false); err == nil {
			s.sendToClient(pl, frame)
		}
	}
	if want != "" {
		if frame, err := s.maskBuffFrame(pl, want, true); err == nil {
			s.sendToClient(pl, frame)
		}
	}
	if pl.cosmetic.maskBuff != "" || want != "" {
		s.trace("card: 面具 buff %q → %q client=%d", pl.cosmetic.maskBuff, want, pl.Conn1)
	}
	pl.cosmetic.maskBuff = want
}

// ---- 外观收口 ----

// cosmeticRestoreProps 装饰层顶过客户端的 Hair / WeaponMode / 装饰属性撤掉之后要显式回推
// （官服形态里这几项平时不随外观组下发，不推客户端就一直停在空串 / 卡动作集 / 旧披风上）：
// 装饰头模在位时外观组带 Hair=""，撤掉回建号发型；卡武器在位带 WeaponMode=卡动作集，撤掉
// 回空串；披风 / 腰饰 / 背饰臂饰旗在位时外观组带非空值，撤掉回空串（2026-12-04 审查：此前
// 这三项只在 0x0D 里带，运行期穿脱装饰卡、切显示档位客户端看不到）。
func (s *Server) cosmeticRestoreProps(pl *Player) []entergen.IndexedProperty {
	layers, has := entergen.CosmeticOf(&pl.roleState)
	var props []entergen.IndexedProperty
	head := has && entergen.CosmeticHead(layers) != ""
	if pl.cosmetic.hairCleared && !head {
		props = append(props, entergen.NamedProperty("Hair", entergen.StringValue(entergen.HairModel(&pl.roleState))))
	}
	pl.cosmetic.hairCleared = head
	mode := has && layers.WeaponMode != ""
	if pl.cosmetic.weaponModeSet && !mode {
		props = append(props, entergen.NamedProperty("WeaponMode", entergen.StringValue("")))
	}
	pl.cosmetic.weaponModeSet = mode
	now := decoValues(layers, has)
	for _, name := range cosmeticDecoNames {
		if now[name] == "" && pl.cosmetic.deco[name] != "" {
			props = append(props, entergen.NamedProperty(name, entergen.StringValue("")))
		}
	}
	pl.cosmetic.deco = now
	return props
}

// ---- C2S 180 ----

// cardIDOfValue 自定义值取卡号：整数各型直接取；串按十进制解析（客户端 OnUseCard 传串）。
func cardIDOfValue(v entergen.CustomInboundValue) (int32, bool) {
	if n, ok := v.ExactInt32(); ok {
		return n, n > 0 && n <= 0xFFFF
	}
	if !customIsText(v) {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimSpace(v.Text))
	if err != nil || n <= 0 || n > 0xFFFF {
		return 0, false
	}
	return int32(n), true
}

// handleCard C2S 180。
func (s *Server) handleCard(pl *Player, message entergen.CustomInbound) {
	if len(message.Values) < 2 {
		s.trace("card: 180 畸形 values=%d client=%d", len(message.Values), pl.Conn1)
		return
	}
	sub, ok := message.Values[1].ExactInt32()
	if !ok {
		s.trace("card: 180 畸形 values=%d client=%d", len(message.Values), pl.Conn1)
		return
	}
	if sub == clientCustomCardSkill {
		s.handleCardSkillCast(pl, message)
		return
	}
	if s.cardCatalogOf() == nil {
		s.trace("card: 180 卡牌目录不可用 client=%d", pl.Conn1)
		return
	}
	switch sub {
	case 0: // USE [180,0,卡号]
		if len(message.Values) < 3 {
			s.trace("card: 180 sub=0 畸形 values=%d client=%d", len(message.Values), pl.Conn1)
			return
		}
		id, ok := cardIDOfValue(message.Values[2])
		if !ok {
			s.trace("card: 180 sub=0 卡号非法 client=%d", pl.Conn1)
			return
		}
		if !s.cardEquip(pl, []int32{id}) {
			return
		}
		s.trace("card: 180 穿戴卡 %d client=%d", id, pl.Conn1)
	case 1: // CANCEL 全脱
		if len(pl.roleState.Cards.Equipped) == 0 {
			return
		}
		pl.roleState.Cards.Equipped = nil
		s.cardCommit(pl)
		s.trace("card: 180 全脱 client=%d", pl.Conn1)
	case clientCustomCardSave: // SAVE [180,11,flag,卡号…] 整表替换
		var ids []int32
		for _, v := range message.Values[min(3, len(message.Values)):] {
			if id, ok := cardIDOfValue(v); ok && !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
		if !s.cardSave(pl, ids) {
			return
		}
		s.trace("card: 180 保存形象 → %v client=%d", ids, pl.Conn1)
	default:
		s.trace("card: 180 sub=%d 未受理 values=%d client=%d", sub, len(message.Values), pl.Conn1)
	}
}

// cardEquip 穿戴：卡在目录里且已收集（按持有解锁）才收；已在穿戴表 / 超上限的跳过。
// 有变化才重推（cardCommit）。返回是否有变化。
func (s *Server) cardEquip(pl *Player, ids []int32) bool {
	catalog := s.cardCatalogOf()
	if catalog == nil {
		return false
	}
	st := &pl.roleState
	changed := false
	for _, id := range ids {
		if _, known := catalog.Get(id); !known {
			s.trace("card: 卡 %d 不在目录 client=%d", id, pl.Conn1)
			continue
		}
		if !cardCollected(st, id) {
			s.trace("card: 卡 %d 未收集（持有卡牌道具即解锁 / gm card grantall）拒穿 client=%d", id, pl.Conn1)
			continue
		}
		if slices.Contains(st.Cards.Equipped, id) {
			continue
		}
		if len(st.Cards.Equipped) >= cardMaxEquipped {
			s.trace("card: 穿戴上限 %d，卡 %d 拒收 client=%d", cardMaxEquipped, id, pl.Conn1)
			continue
		}
		st.Cards.Equipped = append(st.Cards.Equipped, id)
		changed = true
	}
	if changed {
		s.cardCommit(pl)
	}
	return changed
}

// cardSave 保存形象：整表替换成 ids（目录外 / 未收集的丢）；与现表相同不重推。
func (s *Server) cardSave(pl *Player, ids []int32) bool {
	catalog := s.cardCatalogOf()
	if catalog == nil {
		return false
	}
	st := &pl.roleState
	var kept []int32
	for _, id := range ids {
		if _, known := catalog.Get(id); !known || !cardCollected(st, id) {
			continue
		}
		if len(kept) >= cardMaxEquipped {
			break
		}
		kept = append(kept, id)
	}
	if slices.Equal(st.Cards.Equipped, kept) {
		return false
	}
	st.Cards.Equipped = kept
	s.cardCommit(pl)
	return true
}

// cardCommit 穿戴表变了之后：UseCardRec / 面具 buff / 外观整刷（生效技能 CardSkillRec +
// View40 预留段随外观变化对齐；装饰层随之；身体四槽的模型显式回推——装饰层撤掉后槽下
// 可能是空槽，外观组按旧口径跳过空槽，不推客户端就停在卡模型上）→ 落档。
func (s *Server) cardCommit(pl *Player) {
	s.pushUseCardRec(pl)
	s.syncMaskBuff(pl)
	s.pushEquipAppearance(pl)
	s.pushBodySlotModels(pl)
	s.sendRoleSave(pl)
}

// pushBodySlotModels 身体四槽的模型单值帧（官服脱装方言：空槽显式回推裸身 000 族；被
// 服装盖住不渲染的裤 / 鞋推不渲染的占位模型 entergen.NonePartModel——官服切整体套
// Pants / Shoes='obj\char\none\none'，裸身是江湖装的默认装，不能并进身份装 / 时装档）——
// 装饰层（卡牌 / 身份装 / 时装）变化后调，保证每个部位都回到此刻该显示的模型。
func (s *Server) pushBodySlotModels(pl *Player) {
	for _, slot := range []int{entergen.EquipSlotCloth, entergen.EquipSlotPants, entergen.EquipSlotShoes, entergen.EquipSlotHat} {
		s.pushEquipSlotModel(pl, slot)
	}
}

// handleCardSkillCast C2S [180,2,技能[,x,y,z]]（form_card_skill.lua → custom_card）：
// 技能必须由当前生效的卡牌授予（武器卡须与手持武器匹配，衣服卡取最后一件），再走技能
// 施放受理链（m270 同款：消息不带目标，需目标的技能回落最近选靶；坐标取服务端的玩家
// 位置，消息尾巴的坐标暂不参与）。武器卡的招式要拔刀态客户端才起播：常态下先把客户端
// 切到警戒态（LogicState 0x10；已在战斗态不动），再发受理帧组。
func (s *Server) handleCardSkillCast(pl *Player, message entergen.CustomInbound) {
	if len(message.Values) < 3 || !customIsText(message.Values[2]) {
		s.trace("card: 180 sub=2 畸形 values=%d client=%d", len(message.Values), pl.Conn1)
		return
	}
	skill := strings.TrimSpace(message.Values[2].Text)
	card, owned := s.cardSkillOwner(pl, skill)
	if !owned {
		s.trace("card: 拒绝卡牌技能 %s：没有生效的风物志授予 client=%d", skill, pl.Conn1)
		return
	}
	def, ok := s.skillDefinition(pl, skill)
	if !ok {
		return
	}
	if pl.openLoot != nil {
		s.closeCorpseLootBox(pl, true)
	}
	pos := pl.roleState.Position
	cast := skillCast{skill: def.ID, item: true, x: float32(pos[0]), y: float32(pos[1]), z: float32(pos[2]), orient: float32(pos[3])}
	if card.MainType == carddata.MainWeapon && s.cardNeedDraw(pl) {
		if frame, err := playerPropertyFrame(pl, entergen.NamedProperty("LogicState", entergen.ByteValue(logicWarning))); err == nil {
			s.sendToClient(pl, frame)
		}
	}
	frames, followUp := s.planSkillCast(pl, def, cast)
	if len(frames) > 0 {
		s.sendFrames(pl, frames)
	}
	if followUp != nil {
		followUp()
	}
	s.trace("card: 卡牌技能 %s（卡 %d）受理 client=%d", skill, card.ID, pl.Conn1)
}

// cardNeedDraw 武器卡技能起播前要不要先把客户端切到拔刀（警戒）态：没进过战斗会话或
// 还在常态才切；已在警戒 / 战斗态（或打坐等别的逻辑态）不动。
func (s *Server) cardNeedDraw(pl *Player) bool {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	return !st.live.ready || st.live.logic == logicNormal
}

// ---- GM ----

// gmCard gm card <who> list | grantall | equip <卡号> | unequip [卡号] | give <卡号> | push：
// 看收集 / 穿戴、一键全收集、手工穿脱、发卡牌道具、重推四张表。
func (s *Server) gmCard(pl *Player, nc net.Conn, fields []string) {
	usage := ">usage: gm card <who> list | grantall | equip <卡号> | unequip [卡号] | give <卡号> | push\r"
	if len(fields) < 3 {
		fmt.Fprint(nc, usage)
		return
	}
	st := &pl.roleState
	if fields[2] != "list" && s.cardCatalogOf() == nil {
		fmt.Fprint(nc, ">gm card: 卡牌目录不可用（数据根缺 share/rule/card.ini）\r")
		return
	}
	switch fields[2] {
	case "list":
		catalog := s.cardCatalogOf()
		fmt.Fprintf(nc, ">gm card: %s 显示档位 %d（%s） 收集 %d 张 / 穿戴 %v",
			pl.Name, st.ShowEquipType, showEquipTypeName(st.ShowEquipType), len(st.Cards.Collected), st.Cards.Equipped)
		if catalog != nil {
			fmt.Fprintf(nc, "（目录 %d 张，最大卡号 %d）%s", catalog.Len(), catalog.MaxID(), catalog.Source())
		}
		fmt.Fprint(nc, "\r")
		for _, id := range st.Cards.Equipped {
			card, _ := catalog.Get(id)
			fmt.Fprintf(nc, ">  穿戴 卡 %-5d %-14s main=%d sub=%d it=%-4d 技能=%v\r", id, card.ConfigID, card.MainType, card.SubType, card.ItemType, catalog.Skills(id, carddata.Sex(st.Sex)))
		}
	case "grantall":
		added := 0
		for _, id := range s.cardCatalogOf().IDs() {
			if cardAddCollected(st, id) {
				added++
			}
		}
		s.pushCardRec(pl)
		s.sendRoleSave(pl)
		fmt.Fprintf(nc, ">gm card: %s 新收集 %d 张（共 %d），CardRec 已重推，saved\r", pl.Name, added, len(st.Cards.Collected))
	case "equip":
		if len(fields) < 4 {
			fmt.Fprint(nc, usage)
			return
		}
		id, err := strconv.Atoi(fields[3])
		if err != nil {
			fmt.Fprintf(nc, ">gm card equip: 卡号 %q 非法\r", fields[3])
			return
		}
		// GM 穿戴不要求已收集：先收再穿（面板里这张卡同时点亮）。
		if _, known := s.cardCatalogOf().Get(int32(id)); !known {
			fmt.Fprintf(nc, ">gm card equip: 卡 %d 不在目录\r", id)
			return
		}
		if cardAddCollected(st, int32(id)) {
			s.pushCardRec(pl)
		}
		if !s.cardEquip(pl, []int32{int32(id)}) {
			fmt.Fprintf(nc, ">gm card equip: 卡 %d 已在穿戴表（值未变）\r", id)
			return
		}
		fmt.Fprintf(nc, ">gm card equip: 卡 %d 已穿（记录表 / 外观已重推，saved）\r", id)
	case "unequip":
		if len(st.Cards.Equipped) == 0 {
			fmt.Fprint(nc, ">gm card unequip: 没有穿戴中的卡\r")
			return
		}
		if len(fields) >= 4 {
			id, err := strconv.Atoi(fields[3])
			if err != nil {
				fmt.Fprintf(nc, ">gm card unequip: 卡号 %q 非法\r", fields[3])
				return
			}
			if !slices.Contains(st.Cards.Equipped, int32(id)) {
				fmt.Fprintf(nc, ">gm card unequip: 卡 %d 不在穿戴表\r", id)
				return
			}
			st.Cards.Equipped = slices.DeleteFunc(st.Cards.Equipped, func(v int32) bool { return v == int32(id) })
		} else {
			st.Cards.Equipped = nil
		}
		s.cardCommit(pl)
		fmt.Fprintf(nc, ">gm card unequip: 已脱（穿戴 %v，记录表 / 外观已重推，saved）\r", st.Cards.Equipped)
	case "give":
		if len(fields) < 4 {
			fmt.Fprint(nc, usage)
			return
		}
		id, err := strconv.Atoi(fields[3])
		if err != nil {
			fmt.Fprintf(nc, ">gm card give: 卡号 %q 非法\r", fields[3])
			return
		}
		configID, ok := s.cardCatalogOf().ItemOfCard(int32(id))
		if !ok {
			fmt.Fprintf(nc, ">gm card give: 卡 %d 在目录里 / 物品表里没有对应卡牌道具\r", id)
			return
		}
		// 落卡牌道具自己的分类页（gm item 同款：物品目录行的 ViewID），没有目录行落背包页。
		view := 1
		if entry, ok := s.itemCatalogOf().Lookup(configID); ok && entry.ViewID >= 1 && entry.ViewID <= 4 {
			view = entry.ViewID
		}
		item, push, err := s.grantBagItem(pl, configID, 1, view)
		if err != nil {
			fmt.Fprintf(nc, ">gm card give: %s 入包失败：%v\r", configID, err)
			return
		}
		for _, frame := range push {
			s.sendToClient(pl, frame)
		}
		s.sendRoleSave(pl)
		fmt.Fprintf(nc, ">gm card give: %s（卡 %d）→ 背包 %d.%d\r", configID, id, item.ViewID, item.Slot)
	case "push":
		n := s.repushCardRecords(pl)
		fmt.Fprintf(nc, ">gm card push: 四张记录表已重建（%d 行）\r", n)
	default:
		fmt.Fprint(nc, usage)
	}
}

// repushCardRecords 活对象上重建四张记录表（登录 / 重入的 pushCardRecords 是往新建对象
// 上推；这里是删旧重加）+ View40 预留段 / 面具对齐。返回行数。
func (s *Server) repushCardRecords(pl *Player) int {
	s.pushCardRec(pl)
	s.pushUseCardRec(pl)
	skills := activeCardSkills(&pl.roleState)
	s.pushCardSkillTable(pl, skills)
	s.syncCardSkillViews(pl, skills)
	s.pushFashionSuitRec(pl)
	s.syncMaskBuff(pl)
	return pl.cosmetic.rows.cardRec + pl.cosmetic.rows.useCard + pl.cosmetic.rows.cardSkill + pl.cosmetic.rows.fashionSuit
}

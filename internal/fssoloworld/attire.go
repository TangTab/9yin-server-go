package fssoloworld

// attire.go 梳妆阁（图纸融合）：
//
//   - 图纸目录缓存（internal/attire，读 <数据根>/share/item/tool_item.ini 的 Tab_b_* /
//     Tab_g_* 节）与帧层取面登记（entergen.SetBlueprintLooks / SetBlendSource /
//     SetBlendCollectIDs——登录 / 切图的 blend_collect_rec 整推、行帧 ReplacePack /
//     ReplaceID、槽位模型的图纸层）；
//   - C2S 692 [692, use_type, "cfg,uid,cfg,uid…"] 保存形象（form_attire_save →
//     custom_attire_equip_blend）：图纸绑到实例（ItemTraits.Blend，随件走穿脱 / 存档），
//     重推受影响的行 + 外观整刷 + S2C 377 文案 16596；
//   - C2S 61 [61, type] 显示档位（人物面板 门派装 / 时装 / 江湖装）落档；
//   - GM attire list | collect | grantall | bind | unbind。
//
// 收藏记账口径：只有收藏过的图纸（RoleState.AttireOwned > 0——记账的号按存档
// AttireCollected、存量号一律视为收藏；右键收藏走 attirecollect.go，收藏即用也走这里的
// 绑定链）才绑得上——blend_collect_rec 的 OWNNUM 就是同一个面，692 与 GM bind 同一道闸。
// 保存仍不扣银子 / 火浣布（参考服跑通、官服无样本的免费口径，没改）。套装路径
//（use_type 3、"…;index;flag" 尾段、blend_collect_suit）是精修功能：精修在期才受理（四槽
// 存 RoleState.AttireSuits；非精修留痕不受理）——设计书
// docs/reference/名俊与精修VIP系统设计书.md §6.4。

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/attire"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// S2C 377 custom_specific_sysinfo(chander, arg_num, msg_type, tips_type, string_id, …)：
// 保存成功弹 systeminfo.idres 16596「保存形象成功！扣除{@0:$锭两文}！」（参数＝扣除金额，
// 免费固定 0；tips_type 0＝TIPSTYPE_SYSTEMINFO）。
const (
	serverCustomSpecificSysinfo int32 = 377
	attireSaveSuccessTextID           = "16596"
)

// ---- 数据目录 ----

var (
	attireCatalogMu     sync.Mutex
	attireCatalogCached *attire.Catalog
	attireCatalogTried  string
)

// attireCatalogOf 图纸目录（进程级缓存，数据根锚定与装备目录同款；全缺返回 nil——
// 梳妆阁不可用：不推 blend_collect_rec、692 不受理）。
func (s *Server) attireCatalogOf() *attire.Catalog {
	roots := skillDataRoots()
	if len(roots) == 0 {
		return nil
	}
	key := strings.Join(roots, "\x00")
	attireCatalogMu.Lock()
	defer attireCatalogMu.Unlock()
	if key == attireCatalogTried {
		return attireCatalogCached
	}
	attireCatalogTried, attireCatalogCached = key, nil
	for _, root := range roots {
		catalog, err := attire.Load(root)
		if err != nil {
			continue
		}
		attireCatalogCached = catalog
		s.trace("attire catalog loaded from %s（%d 张图纸）", catalog.Source(), catalog.Len())
		break
	}
	if attireCatalogCached == nil {
		s.trace("attire catalog unavailable（候选根 %v）：梳妆阁图纸不可用", roots)
	}
	return attireCatalogCached
}

// resetAttireCatalog 清图纸目录缓存（测试缝；连带撤销帧层登记面）。
func resetAttireCatalog() {
	attireCatalogMu.Lock()
	attireCatalogTried, attireCatalogCached = "", nil
	attireCatalogMu.Unlock()
	withdrawAttire()
}

// withdrawAttire 撤销帧层的图纸取面。
func withdrawAttire() {
	entergen.SetBlueprintLooks(nil)
	entergen.SetBlendSource(nil)
	entergen.SetBlendCollectIDs(nil)
}

// registerAttire 给帧层登记图纸相关的取面：图纸模型（ArtPack → itemartstatic 按性别）、
// 图纸 → 外观包节号（行帧 ReplacePack）、本性别图纸列表（blend_collect_rec 整推）。
// 没有图纸目录时全部撤销。装备行自己的 ArtPack 取面归装备目录（registerEquipPanel）。
// 外观包按调用时取装备目录（不捕获指针——测试会重装目录）。
func (s *Server) registerAttire() {
	catalog := s.attireCatalogOf()
	if catalog == nil {
		withdrawAttire()
		return
	}
	entergen.SetBlueprintLooks(func(blend string, sex int) (entergen.EquipLook, bool) {
		bp, ok := catalog.Get(blend)
		if !ok {
			return entergen.EquipLook{}, false
		}
		look, ok := s.equipCatalogOf().Look(bp.ArtPack)
		if !ok || look.Model(sex) == "" {
			return entergen.EquipLook{}, false
		}
		return entergen.EquipLook{Model: look.Model(sex)}, true
	})
	entergen.SetBlendSource(func(blend string) (int, bool) {
		bp, ok := catalog.Get(blend)
		return bp.ArtPack, ok && bp.ArtPack > 0
	})
	entergen.SetBlendCollectIDs(catalog.IDsForSex)
	s.cardHairLinks() // 预热图纸 / 礼盒说明里的链接（cardhair.go）：第一次发卡牌道具不现扫字表
}

// ---- 实例定位与绑定 ----

// attireItemRef 一件可融合的装备在存档里的位置（身上优先）。
type attireItemRef struct {
	worn  bool
	index int
}

// attireItemByUID 按行帧上的 UniqueID 找件：先看身上（纸娃娃行），再看背包装备页；
// 旧档没 UID 的件按行帧同一规则合成后比对。
func attireItemByUID(st *rolestate.RoleState, uid string) (attireItemRef, bool) {
	if uid == "" {
		return attireItemRef{}, false
	}
	for i := range st.Equips {
		e := &st.Equips[i]
		if entergen.ItemUIDOf(e.UID, e.Seq, e.Slot) == uid {
			return attireItemRef{worn: true, index: i}, true
		}
	}
	for i := range st.BagItems {
		b := &st.BagItems[i]
		if b.ViewID == 2 && entergen.ItemUIDOf(b.UID, b.Seq, b.Slot) == uid {
			return attireItemRef{index: i}, true
		}
	}
	return attireItemRef{}, false
}

// attireSlotOf 图纸部位 → 穿戴槽号（equipSlotsByType 的首槽）；未知部位 0。
func attireSlotOf(slot string) int {
	slots := equipSlotsByType[strings.ToLower(strings.TrimSpace(slot))]
	if len(slots) == 0 {
		return 0
	}
	return slots[0]
}

// attireBagSlotOf 背包件的部位槽号（只有帽 / 衣 / 裤 / 鞋——穿戴槽 1 / 3 / 4 / 8——算
// 可融合件；时装 FashionCoat / FashionHat、套装 Suit 虽然 ItemType 也是 140–143，客户端
// 梳妆阁列表按 IsFashionOrSuit 滤掉，这里同样给 0）。行 EquipType 有真值按它判；没有
// 再按装备种类（140–143 → 帽 / 衣 / 裤 / 鞋）。
func attireBagSlotOf(item rolestate.BagItem) int {
	if item.EquipType != "" {
		return attireWearableSlot(item.EquipType)
	}
	return attireWearableSlot(attire.SlotOf(attire.BlueprintItemTypeFor(item.ItemType)))
}

// attireWearableSlot 部位名 → 帽 / 衣 / 裤 / 鞋的穿戴槽号；其它部位（时装、套装、
// 武器…）给 0。
func attireWearableSlot(part string) int {
	switch slot := attireSlotOf(part); slot {
	case entergen.EquipSlotHat, entergen.EquipSlotCloth, entergen.EquipSlotPants, entergen.EquipSlotShoes:
		return slot
	}
	return 0
}

// attireRefSlot 这件所在的部位槽号（身上＝穿戴槽；背包件按种类推）。
func attireRefSlot(st *rolestate.RoleState, ref attireItemRef) int {
	if ref.worn {
		return st.Equips[ref.index].Slot
	}
	return attireBagSlotOf(st.BagItems[ref.index])
}

// attireRefBlend / setAttireRefBlend 这件当前绑的图纸。
func attireRefBlend(st *rolestate.RoleState, ref attireItemRef) string {
	if ref.worn {
		return st.Equips[ref.index].Blend
	}
	return st.BagItems[ref.index].Blend
}

func setAttireRefBlend(st *rolestate.RoleState, ref attireItemRef, cfg string) {
	if ref.worn {
		st.Equips[ref.index].Blend = cfg
		return
	}
	st.BagItems[ref.index].Blend = cfg
}

// attireBind 把图纸 cfg 绑到 uid 那件上（cfg 空＝解绑）：图纸在目录里、性别相符、收藏过
// （RoleState.AttireOwned > 0）、有本性别模型（外观包在 itemartstatic 里）、件在
// 身上 / 背包装备页、部位相符（帽图纸只能绑帽位上的件）。返回件的位置与值是否改了。
func (s *Server) attireBind(st *rolestate.RoleState, uid, cfg string) (attireItemRef, bool, error) {
	ref, ok := attireItemByUID(st, uid)
	if !ok {
		return attireItemRef{}, false, fmt.Errorf("件 %s 不在身上 / 装备背包", uid)
	}
	if cfg != "" {
		catalog := s.attireCatalogOf()
		if catalog == nil {
			return attireItemRef{}, false, fmt.Errorf("图纸目录不可用")
		}
		bp, ok := catalog.Get(cfg)
		if !ok {
			return attireItemRef{}, false, fmt.Errorf("图纸 %s 不在目录", cfg)
		}
		sex := st.Sex
		if sex != attire.SexFemale {
			sex = attire.SexMale
		}
		if bp.Sex != sex {
			return attireItemRef{}, false, fmt.Errorf("图纸 %s 性别不符", cfg)
		}
		if st.AttireOwned(cfg) <= 0 {
			return attireItemRef{}, false, fmt.Errorf("图纸 %s 未收藏", cfg)
		}
		if look, ok := s.equipCatalogOf().Look(bp.ArtPack); !ok || look.Model(sex) == "" {
			return attireItemRef{}, false, fmt.Errorf("图纸 %s 没有外观模型（外观包 %d）", cfg, bp.ArtPack)
		}
		want, have := attireWearableSlot(bp.Slot), attireRefSlot(st, ref)
		if want == 0 || want != have {
			return attireItemRef{}, false, fmt.Errorf("图纸 %s（%s）与这件（槽 %d）部位不符", cfg, bp.Slot, have)
		}
	}
	if attireRefBlend(st, ref) == cfg {
		return ref, false, nil
	}
	setAttireRefBlend(st, ref, cfg)
	return ref, true, nil
}

// attireCommit 绑定 / 解绑之后：重推受影响的行（身上：0x19 清槽 + 纸娃娃行 + 词条记录行；
// 背包：0x19 预清 + 行 + 镜像页清位 + 记录行）→ 身上有变化再刷外观（模型跟图纸走）→ 落档。
func (s *Server) attireCommit(pl *Player, refs []attireItemRef) {
	st := &pl.roleState
	worn := false
	for _, ref := range refs {
		if ref.worn {
			worn = true
			item := st.Equips[ref.index]
			s.sendToClient(pl, entergen.ViewRemoveFrame(uint16(equipViewWire), uint16(item.Slot)))
			frames, err := entergen.EquipRowPushFrames(item)
			if err != nil {
				s.trace("attire: 纸娃娃行编码失败 %s: %v", item.ConfigID, err)
				continue
			}
			s.sendFrames(pl, frames)
			continue
		}
		frames, err := entergen.BagItemPushFrames(st.BagItems[ref.index])
		if err != nil {
			s.trace("attire: 背包行编码失败 %s: %v", st.BagItems[ref.index].ConfigID, err)
			continue
		}
		s.sendFrames(pl, frames)
	}
	if worn {
		s.pushEquipAppearance(pl)
	}
	s.sendRoleSave(pl)
}

// ---- C2S 692 保存形象 ----

// attireParsePairs info 串 "cfg,uid,cfg,uid…"（偶数个元素两两成对；客户端凑不齐会带
// 尾逗号）→ 配对列表；";" 之后的套装尾段（select_index;save_suit）切开另给。
func attireParsePairs(info string) (pairs [][2]string, suitTail string) {
	if idx := strings.IndexByte(info, ';'); idx >= 0 {
		info, suitTail = info[:idx], info[idx+1:]
	}
	fields := strings.Split(info, ",")
	for i := 0; i+1 < len(fields); i += 2 {
		pairs = append(pairs, [2]string{strings.TrimSpace(fields[i]), strings.TrimSpace(fields[i+1])})
	}
	return pairs, suitTail
}

// attireParseSuitTail 套装尾段 "index;flag"（form_attire_jianghu.lua save_changed：
// index＝下拉序号-1，0..3，下拉「当前」是 0；flag 1＝把这次配对另存进第 index 槽）
// → 两段都是整数才成立。
func attireParseSuitTail(tail string) (index, flag int, ok bool) {
	parts := strings.Split(tail, ";")
	if len(parts) != 2 {
		return 0, 0, false
	}
	var err error
	if index, err = strconv.Atoi(strings.TrimSpace(parts[0])); err != nil {
		return 0, 0, false
	}
	if flag, err = strconv.Atoi(strings.TrimSpace(parts[1])); err != nil {
		return 0, 0, false
	}
	return index, flag, true
}

// attireBlendSlot 这个穿戴槽位是不是可融合部位（帽 / 衣 / 裤 / 鞋）。
func attireBlendSlot(slot int) bool {
	switch slot {
	case entergen.EquipSlotHat, entergen.EquipSlotCloth, entergen.EquipSlotPants, entergen.EquipSlotShoes:
		return true
	}
	return false
}

// handleAttireEquipBlend C2S 692 [692, use_type, "cfg,uid,…"]（CLIENT_CUSTOMMSG_
// ATTIRE_EQUIP_BLEND）：use_type 0 银子 / 1 火浣布 / 2 免面板直存 / 3 套装索引——
// 免费口径下 0–2 同样处理（不扣费）。
// 每对：空 cfg＝解绑；未知图纸 / 性别不符 / uid 找不到 / 部位不符 → 留痕跳过（不回滚
// 其余对）。受理 ≥1 对就回 377 文案 16596；值改了的件重推并落档，没改不落档。
//
// 精修套装路径（精修在期才受理；非精修留痕——客户端的下拉 / 套装栏本就只在精修可见）：
//
//	use_type 2 带 ";index;flag" 尾段  套装下拉模式下的保存：送来的配对是全量形象（draw
//	                                 grid 先 unlink 四个部位、只挂套装里的图纸），没被配对
//	                                 到的可融合槽位解绑；flag 1＝另存进第 index 槽 →
//	                                 blend_collect_suit 改格
//	use_type 3，info 只有槽号         主界面套装栏点了第 index 槽：把存档的套装套到身上
func (s *Server) handleAttireEquipBlend(pl *Player, message entergen.CustomInbound) {
	if len(message.Values) < 3 {
		s.trace("attire: 692 畸形 values=%d client=%d", len(message.Values), pl.Conn1)
		return
	}
	useType, ok := message.Values[1].ExactInt32()
	if !ok || !customIsText(message.Values[2]) {
		s.trace("attire: 692 畸形 values=%d client=%d", len(message.Values), pl.Conn1)
		return
	}
	if s.attireCatalogOf() == nil {
		s.trace("attire: 692 图纸目录不可用 client=%d", pl.Conn1)
		return
	}
	pairs, suitTail := attireParsePairs(message.Values[2].Text)
	suitMode, saveSuit := false, -1
	if useType == 3 || suitTail != "" {
		if !s.vipActiveOf(&pl.roleState, rolestate.VipTypeJingXiu) {
			s.trace("attire: 692 套装路径非精修不受理 use_type=%d tail=%q client=%d", useType, suitTail, pl.Conn1)
			if useType == 3 {
				return
			}
		} else {
			suitMode = true
			if useType == 3 {
				s.attireSelectSuit(pl, message.Values[2].Text)
				return
			}
			if index, flag, ok := attireParseSuitTail(suitTail); ok && flag == 1 {
				if index >= 0 && index < rolestate.AttireSuitCount {
					saveSuit = index
				} else {
					s.trace("attire: 692 套装槽 %d 越界，不落槽 client=%d", index, pl.Conn1)
				}
			}
		}
	}
	accepted, suitCfgs, changed := s.attireBindPairs(pl, pairs, suitMode)
	if accepted == 0 && len(changed) == 0 && saveSuit < 0 {
		s.trace("attire: 692 use_type=%d applied nothing info=%q client=%d", useType, message.Values[2].Text, pl.Conn1)
		return
	}
	if len(changed) > 0 {
		s.attireCommit(pl, changed)
	}
	if accepted > 0 {
		s.attireSaveNotice(pl)
	}
	if saveSuit >= 0 {
		s.attireSaveSuit(pl, saveSuit, suitCfgs)
	}
	s.trace("attire: 692 use_type=%d accepted=%d changed=%d suit=%d info=%q client=%d",
		useType, accepted, len(changed), saveSuit, message.Values[2].Text, pl.Conn1)
}

// attireBindPairs 逐对绑 / 解绑：空 cfg＝解绑；未知图纸 / 性别不符 / uid 找不到 / 部位
// 不符 → 留痕跳过（不回滚其余对）。whole＝客户端送来的是全量形象（精修套装模式）：
// 没被配对到的可融合槽位上穿戴着的有图纸的件解绑。返回受理对数、受理的图纸 cfg（按序，
// 解绑不计）与值改了的件。
func (s *Server) attireBindPairs(pl *Player, pairs [][2]string, whole bool) (int, []string, []attireItemRef) {
	st := &pl.roleState
	accepted := 0
	suitCfgs := make([]string, 0, len(pairs))
	changed := make([]attireItemRef, 0, len(pairs)+4)
	covered := make(map[int]bool, len(pairs))
	for _, pair := range pairs {
		cfg, uid := pair[0], pair[1]
		if uid == "" {
			continue
		}
		ref, mutated, err := s.attireBind(st, uid, cfg)
		if err != nil {
			s.trace("attire: 692 skip cfg=%q uid=%s: %v client=%d", cfg, uid, err, pl.Conn1)
			continue
		}
		accepted++
		if cfg != "" {
			suitCfgs = append(suitCfgs, cfg)
		}
		if ref.worn {
			covered[ref.index] = true
		}
		if mutated {
			changed = append(changed, ref)
		}
	}
	if whole {
		for i := range st.Equips {
			item := &st.Equips[i]
			if item.Blend != "" && !covered[i] && attireBlendSlot(item.Slot) {
				item.Blend = ""
				changed = append(changed, attireItemRef{worn: true, index: i})
			}
		}
	}
	return accepted, suitCfgs, changed
}

// attireWornUIDForBlend 图纸 cfg 该绑到的那件（它部位上穿戴着的那件）的行帧 uid；图纸
// 不在目录 / 部位不可融合 / 该部位没穿件 → false。
func (s *Server) attireWornUIDForBlend(st *rolestate.RoleState, cfg string) (string, bool) {
	bp, ok := s.attireCatalogOf().Get(cfg)
	if !ok {
		return "", false
	}
	slot := attireWearableSlot(bp.Slot)
	for i := range st.Equips {
		if slot != 0 && st.Equips[i].Slot == slot {
			return entergen.ItemUIDOf(st.Equips[i].UID, st.Equips[i].Seq, slot), true
		}
	}
	return "", false
}

// attireSelectSuit 主界面套装栏点了第 index 槽（C2S 692 use_type 3，info 只有槽号）：把
// 存档的套装套到身上——套装里每张图纸绑到它部位上穿戴着的那件（件不在 / 校验不过留痕
// 跳过），没被套装配到的可融合槽位解绑（与下拉选套装同款）。空槽不受理（不把一身图纸
// 清掉）；改了的件重推 + 外观整刷 + 落档，不回 377（不是保存）。
func (s *Server) attireSelectSuit(pl *Player, text string) {
	index, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil || index < 0 || index >= rolestate.AttireSuitCount {
		s.trace("attire: 692 use_type=3 槽号畸形 info=%q client=%d", text, pl.Conn1)
		return
	}
	suit := pl.roleState.AttireSuits[index]
	if suit == "" {
		s.trace("attire: 692 use_type=3 套装槽 %d 为空，不受理 client=%d", index, pl.Conn1)
		return
	}
	var pairs [][2]string
	for _, cfg := range strings.Split(suit, ",") {
		if uid, ok := s.attireWornUIDForBlend(&pl.roleState, cfg); ok {
			pairs = append(pairs, [2]string{cfg, uid})
		} else {
			s.trace("attire: 692 use_type=3 套装槽 %d 的图纸 %s 没有可绑的件，跳过 client=%d", index, cfg, pl.Conn1)
		}
	}
	accepted, _, changed := s.attireBindPairs(pl, pairs, true)
	if len(changed) > 0 {
		s.attireCommit(pl, changed)
	}
	s.trace("attire: 692 use_type=3 套装槽 %d（%q）受理 %d 件改 %d client=%d", index, suit, accepted, len(changed), pl.Conn1)
}

// attireSaveSuit 把这次受理的图纸组合落进第 index 个套装槽：存档 → blend_collect_suit 改格
// （行号恒在，只改第 0 格；entergen/attireframes.go）→ 落档。受理为空＝清空该槽。
func (s *Server) attireSaveSuit(pl *Player, index int, cfgs []string) {
	suit := strings.Join(cfgs, ",")
	pl.roleState.AttireSuits[index] = suit
	id := pl.entergenIdentity()
	if frame, err := entergen.BlendCollectSuitGridFrame(id.ObjectID, id.OwnerID, index, suit); err != nil {
		s.trace("attire: 套装槽 %d 改格帧编码失败 client=%d: %v", index, pl.Conn1, err)
	} else {
		s.sendToClient(pl, frame)
	}
	s.sendRoleSave(pl)
	s.trace("attire: 套装槽 %d 保存 %q client=%d", index, suit, pl.Conn1)
}

// customIsText 自定义消息的串值（窄串 6 / 宽串 7 都认，guide / jingmai 同口径）。
func customIsText(v entergen.CustomInboundValue) bool {
	return v.Type == 6 || v.Type == 7
}

// attireSaveNotice S2C 377：保存形象成功（扣除金额 0）。
func (s *Server) attireSaveNotice(pl *Player) {
	frame, err := entergen.CustomMessageFrame(serverCustomSpecificSysinfo,
		entergen.CustomInt(0), entergen.CustomInt(0), entergen.CustomString(attireSaveSuccessTextID), entergen.CustomInt(0))
	if err != nil {
		s.trace("attire: 377 帧编码失败 client=%d: %v", pl.Conn1, err)
		return
	}
	s.sendToClient(pl, frame)
}

// ---- C2S 61 显示档位 ----

// showSwitchSlots 切档时逐部位比对的槽，序同官服单值帧（帽 / 衣 / 裤 / 鞋）。
var showSwitchSlots = []int{entergen.EquipSlotHat, entergen.EquipSlotCloth, entergen.EquipSlotPants, entergen.EquipSlotShoes}

// handleShowEquipType C2S 61 [61, type]（form_rp_arm 门派装 / 时装 / 江湖装单选 →
// custom_showequip_type）：0 江湖装 / 1 门派（身份）装 / 2 时装，落档并按官服切档帧序刷外观
// （pushShowEquipSwitch）。显示怎么跟档位走见 card.go cosmeticLayersOf。越界 / 畸形忽略。
func (s *Server) handleShowEquipType(pl *Player, message entergen.CustomInbound) {
	if len(message.Values) < 2 {
		s.trace("attire: 61 畸形 values=%d client=%d", len(message.Values), pl.Conn1)
		return
	}
	show, ok := message.Values[1].ExactInt32()
	if !ok {
		s.trace("attire: 61 畸形 values=%d client=%d", len(message.Values), pl.Conn1)
		return
	}
	if show < 0 || show > 2 {
		s.trace("attire: 61 越界 type=%d client=%d", show, pl.Conn1)
		return
	}
	if entergen.ShowEquipMode(&pl.roleState) == show {
		return
	}
	// 切档前客户端手里的四槽模型（登录 / 上一次外观变化时下发的就是它）。
	var before [4]string
	for i, slot := range showSwitchSlots {
		before[i] = entergen.EquipSlotModel(&pl.roleState, slot)
	}
	pl.roleState.ShowEquipType = show
	s.pushShowEquipSwitch(pl, before)
	s.sendRoleSave(pl)
	s.trace("attire: 61 显示档位 → %d（%s）client=%d", show, showEquipTypeName(show), pl.Conn1)
}

// pushShowEquipSwitch 切档帧序（官服 大号 / 小号服装切换 抓包，C2S 61 之后 40～120ms）：
//
//	ShowEquipType 单值帧 → 生效卡牌技能表对齐（离开江湖装档 op=14 清表、回来 op=11 加行；
//	  View40 技能行不动）→ 与切档前相比变了的身体部位各一帧模型单值帧，序 帽 / 衣 / 裤 / 鞋
//	  （没变的不发：大号时装档 ↔ 江湖装档帽相同，官服不发 Hat）→ 装饰属性 / 卡动作集收口（同帧；Hair 不发——恒为建角发型，2026-12-09 订正）。
//
// 武器不动：官服切档从不发 Weapon / ActionSet（武器卡三档都在）；面具也不动（三档都戴）。
// 整刷外观组（pushEquipAppearance）不走——那一组会把武器三属性和全部在穿的槽位重发一遍。
func (s *Server) pushShowEquipSwitch(pl *Player, before [4]string) {
	show := entergen.ShowEquipMode(&pl.roleState)
	if frame, err := playerPropertyFrame(pl, entergen.NamedProperty("ShowEquipType", entergen.ByteValue(byte(show)))); err == nil {
		s.sendToClient(pl, frame)
	} else {
		s.trace("attire: 61 ShowEquipType 帧编码失败 client=%d: %v", pl.Conn1, err)
	}
	s.pushCardSkills(pl)
	for i, slot := range showSwitchSlots {
		if entergen.EquipSlotModel(&pl.roleState, slot) != before[i] {
			s.pushEquipSlotModel(pl, slot)
		}
	}
	if props := s.cosmeticSwitchProps(pl); len(props) > 0 {
		if frame, err := playerPropertyFrame(pl, props...); err == nil {
			s.sendToClient(pl, frame)
		} else {
			s.trace("attire: 61 装饰属性帧编码失败 client=%d: %v", pl.Conn1, err)
		}
	}
	s.presenceAppearance(pl) // 同场景看得到他的人收外观增量（0x2D；presence.go）
}

// showEquipTypeName 显示档位的名字（0 江湖装 / 1 身份装 / 2 时装；越界按江湖装）。
func showEquipTypeName(show int32) string {
	switch show {
	case 1:
		return "身份装"
	case 2:
		return "时装"
	}
	return "江湖装"
}

// attireCollectRows 本号登录 / 切图时推了多少行 blend_collect_rec（本性别图纸数）。
func (s *Server) attireCollectRows(sex int) int {
	catalog := s.attireCatalogOf()
	if catalog == nil {
		return 0
	}
	if sex != attire.SexFemale {
		sex = attire.SexMale
	}
	return len(catalog.ForSex(sex))
}

// attireRepushPreclear 活对象上重放就绪簇（gm flush）之前清掉 blend_collect_rec：
// 0x11 加行是再插一遍，不先删表会翻倍。登录 / 切图重入走的是新建的玩家对象，不用清。
func (s *Server) attireRepushPreclear(pl *Player) {
	id := pl.entergenIdentity()
	for _, frame := range entergen.BlendCollectClearFrames(id.ObjectID, id.OwnerID, s.attireCollectRows(pl.roleState.Sex)) {
		s.sendToClient(pl, frame)
	}
}

// ---- GM ----

// gmAttire gm attire <who> list | collect <图纸ConfigID> [件数] | grantall | bind <uid> <cfg> |
// unbind <uid>：看件上的图纸与记账口径 / 手工收藏（记账的号补收藏；存量号本就全部视为
// 已收藏；与右键收藏同一条记账链，但不落到件上）/ 本性别图纸全部收藏（整表重推）/ 手工
// 绑定（走与 692 同一套校验与重推）。
func (s *Server) gmAttire(pl *Player, nc net.Conn, fields []string) {
	usage := ">usage: gm attire <who> list | collect <图纸ConfigID> [件数] | grantall | bind <uid> <图纸ConfigID> | unbind <uid>\r"
	if len(fields) < 3 {
		fmt.Fprint(nc, usage)
		return
	}
	st := &pl.roleState
	switch fields[2] {
	case "list":
		catalog := s.attireCatalogOf()
		if catalog == nil {
			fmt.Fprint(nc, ">gm attire: 图纸目录不可用（数据根缺 share/item/tool_item.ini 的 Tab_ 节）\r")
			return
		}
		fmt.Fprintf(nc, ">gm attire: %s 图纸 %d 张（本性别 %d，已收藏 %d；%s）%s\r", pl.Name, catalog.Len(), s.attireCollectRows(st.Sex),
			attireCollectedCount(catalog, st), attireAccountingName(st), catalog.Source())
		for i := range st.Equips {
			e := &st.Equips[i]
			fmt.Fprintf(nc, ">  身上 槽 %-2d %-22s %-8s itemType=%-4d uid=%s blend=%q\r", e.Slot, e.ConfigID, e.EquipType, e.ItemType, entergen.ItemUIDOf(e.UID, e.Seq, e.Slot), e.Blend)
		}
		for i := range st.BagItems {
			b := &st.BagItems[i]
			if b.ViewID != 2 {
				continue
			}
			fmt.Fprintf(nc, ">  背包 格 %-3d %-22s %-8s itemType=%-4d uid=%s blend=%q\r", b.Slot, b.ConfigID, b.EquipType, b.ItemType, entergen.ItemUIDOf(b.UID, b.Seq, b.Slot), b.Blend)
		}
		// 精修套装槽（blend_collect_suit 四行）。
		for i, suit := range st.AttireSuits {
			fmt.Fprintf(nc, ">  套装槽 %d %q\r", i, suit)
		}
	case "collect":
		if len(fields) < 4 {
			fmt.Fprint(nc, usage)
			return
		}
		cfg := fields[3]
		add := int32(1)
		if len(fields) >= 5 {
			n, err := strconv.Atoi(fields[4])
			if err != nil || n < 1 || n > 9999 {
				fmt.Fprintf(nc, ">gm attire collect: 件数 %q 要是 1..9999 的整数\r", fields[4])
				return
			}
			add = int32(n)
		}
		if !attireCollectible(s.attireCatalogOf(), st.Sex, cfg) {
			fmt.Fprintf(nc, ">gm attire collect: 图纸 %s 不在目录 / 不是 %s 这个性别的\r", cfg, pl.Name)
			return
		}
		s.sendFrames(pl, s.attireCollectAdd(pl, cfg, add))
		s.sendRoleSave(pl)
		fmt.Fprintf(nc, ">gm attire collect: %s 收藏 %s ×%d（OWN=%d，已改格，saved）\r", pl.Name, cfg, add, st.AttireOwned(cfg))
	case "grantall":
		catalog := s.attireCatalogOf()
		if catalog == nil {
			fmt.Fprint(nc, ">gm attire: 图纸目录不可用（数据根缺 share/item/tool_item.ini 的 Tab_ 节）\r")
			return
		}
		ids := catalog.IDsForSex(attireSexOf(st.Sex))
		if st.AttireCollected == nil {
			st.AttireCollected = map[string]int32{}
		}
		added := 0
		for _, cfg := range ids {
			if st.AttireCollected[cfg] <= 0 {
				st.AttireCollected[cfg] = 1
				added++
			}
		}
		// 整表重推（一张一张改格要两千多帧）：先清再推，gm flush 同款（attireRepushPreclear）。
		s.attireRepushPreclear(pl)
		id := pl.entergenIdentity()
		frames, err := entergen.BlendCollectFramesFor(id, st.Sex, st.AttireOwned)
		if err != nil {
			s.trace("attire: grantall 整推编码失败 client=%d: %v", pl.Conn1, err)
		}
		s.sendFrames(pl, frames)
		s.sendRoleSave(pl)
		fmt.Fprintf(nc, ">gm attire grantall: %s 本性别图纸 %d 张，新收藏 %d 张（已整表重推，saved）\r", pl.Name, len(ids), added)
	case "bind", "unbind":
		uid, cfg := "", ""
		if fields[2] == "bind" {
			if len(fields) < 5 {
				fmt.Fprint(nc, usage)
				return
			}
			uid, cfg = fields[3], fields[4]
		} else {
			if len(fields) < 4 {
				fmt.Fprint(nc, usage)
				return
			}
			uid = fields[3]
		}
		ref, mutated, err := s.attireBind(st, uid, cfg)
		if err != nil {
			fmt.Fprintf(nc, ">gm attire %s: %v\r", fields[2], err)
			return
		}
		if mutated {
			s.attireCommit(pl, []attireItemRef{ref})
			fmt.Fprintf(nc, ">gm attire %s: %s → %q（已重推，saved）\r", fields[2], uid, cfg)
		} else {
			fmt.Fprintf(nc, ">gm attire %s: %s → %q（值未变）\r", fields[2], uid, cfg)
		}
	default:
		fmt.Fprint(nc, usage)
	}
}

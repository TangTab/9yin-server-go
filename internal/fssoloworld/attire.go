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
//   - GM attire list | bind | unbind。
//
// 全解锁免费口径（参考服真机跑通）：所有本性别图纸 blend_collect_rec 恒 OWN=1 / ACTIVE=1，
// 保存不扣银子 / 火浣布。套装路径（use_type 3、"…;index;flag" 尾段、blend_collect_suit）
// 是 VIP 精修功能，这里只留痕不受理。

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

// attireBind 把图纸 cfg 绑到 uid 那件上（cfg 空＝解绑）：图纸在目录里、性别相符、有
// 本性别模型（外观包在 itemartstatic 里）、件在身上 / 背包装备页、部位相符（帽图纸
// 只能绑帽位上的件）。返回件的位置与值是否改了。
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

// attireSuitSlots 套装槽容量（blend_collect_suit 行 0..3；客户端下拉 5 项中
// 第 0 项「当前」不落表——form_attire_jianghu.lua SUIT_COUNI=5）。
const attireSuitSlots = 4

// attireParseSuitTail 套装尾段 "select_index;save_suit"（form_attire_save.lua
// save_suit_with_no_form 拼接）→ 槽号 0..3 与保存标志；两段、都整数才 true。
func attireParseSuitTail(tail string) (index, flag int, ok bool) {
	parts := strings.Split(tail, ";")
	if len(parts) != 2 {
		return 0, 0, false
	}
	index, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
	flag, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err1 != nil || err2 != nil || index < 0 || index >= attireSuitSlots {
		return 0, 0, false
	}
	return index, flag, true
}

// handleAttireEquipBlend C2S 692 [692, use_type, "cfg,uid,…"]（CLIENT_CUSTOMMSG_
// ATTIRE_EQUIP_BLEND）：use_type 0 银子 / 1 火浣布 / 2 免面板直存 / 3 套装索引——
// 免费口径下 0–2 同样处理（不扣费）。套装尾段 ";index;flag"（客户端套装保存
// 走 use_type 2 带尾段；use_type 3 同样受理兜底）：精修（VT_JINGXIU）在期且
// flag=1 时把图纸 cfg 列表落 blend_collect_suit 槽（0x13 改写 col0）；非精修
// 带尾段留痕（客户端 UI 本就进不去，畸形包兜底）。
// 每对：空 cfg＝解绑；未知图纸 / 性别不符 / uid 找不到 / 部位不符 → 留痕跳过（不回滚
// 其余对）。受理 ≥1 对就回 377 文案 16596；值改了的件重推并落档，没改不落档。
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
	if useType == 3 || suitTail != "" {
		s.attireSuitTail(pl, useType, suitTail, pairs)
	}
	accepted, changed := 0, make([]attireItemRef, 0, len(pairs))
	for _, pair := range pairs {
		cfg, uid := pair[0], pair[1]
		if uid == "" {
			continue
		}
		ref, mutated, err := s.attireBind(&pl.roleState, uid, cfg)
		if err != nil {
			s.trace("attire: 692 skip cfg=%q uid=%s: %v client=%d", cfg, uid, err, pl.Conn1)
			continue
		}
		accepted++
		if mutated {
			changed = append(changed, ref)
		}
	}
	if accepted == 0 {
		s.trace("attire: 692 use_type=%d applied nothing info=%q client=%d", useType, message.Values[2].Text, pl.Conn1)
		return
	}
	if len(changed) > 0 {
		s.attireCommit(pl, changed)
	}
	s.attireSaveNotice(pl)
	s.trace("attire: 692 use_type=%d accepted=%d changed=%d info=%q client=%d",
		useType, accepted, len(changed), message.Values[2].Text, pl.Conn1)
}

// attireSuitTail 套装尾段受理：精修在期 + flag=1 → 图纸 cfg 逗号串落
// AttireSuits[index] 并 0x13 改写该行（登录/重入恒推 4 行，行号恒在）。
func (s *Server) attireSuitTail(pl *Player, useType int32, suitTail string, pairs [][2]string) {
	if !pl.roleState.VipActive(rolestate.VipTypeJingXiu) {
		s.trace("attire: 692 套装尾段非精修拒 use_type=%d tail=%q client=%d", useType, suitTail, pl.Conn1)
		return
	}
	index, flag, ok := attireParseSuitTail(suitTail)
	if !ok {
		s.trace("attire: 692 套装尾段畸形 tail=%q client=%d", suitTail, pl.Conn1)
		return
	}
	if flag != 1 {
		return // 只应用不落槽（save_suit=0：切换套装预览）
	}
	cfgs := make([]string, 0, len(pairs))
	for _, pair := range pairs {
		if cfg := strings.TrimSpace(pair[0]); cfg != "" {
			cfgs = append(cfgs, cfg)
		}
	}
	pl.roleState.AttireSuits[index] = strings.Join(cfgs, ",")
	if frame, err := entergen.BlendCollectSuitGridFrame(pl.entergenIdentity(), index, pl.roleState.AttireSuits[index]); err == nil {
		s.sendToClient(pl, frame)
	} else {
		s.trace("attire: blend_collect_suit 改写帧失败 slot=%d: %v", index, err)
	}
	s.sendRoleSave(pl)
	s.trace("attire: 692 套装落槽 %d ← %d 张图纸 client=%d", index, len(cfgs), pl.Conn1)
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

// handleShowEquipType C2S 61 [61, type]（form_rp_arm 门派装 / 时装 / 江湖装单选 →
// custom_showequip_type）：0 江湖装 / 1 门派（身份）装 / 2 时装，落档并刷外观：外观整刷
// （ShowEquipType 位；客户端单选状态读玩家对象的这个属性）+ 身体四槽模型单值帧（切档常让
// 某一槽从「有装饰层」变成「没有」——外观组按旧口径跳过空帽，不推客户端就停在上一档的
// 头模上）+ 面具 buff 对齐（面具跟档位）。显示怎么跟档位走见 card.go cosmeticLayersOf。
// 越界 / 畸形忽略。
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
	if pl.roleState.ShowEquipType == show {
		return
	}
	pl.roleState.ShowEquipType = show
	s.pushEquipAppearance(pl)
	s.pushBodySlotModels(pl)
	s.syncMaskBuff(pl)
	s.sendRoleSave(pl)
	s.trace("attire: 61 显示档位 → %d（%s）client=%d", show, showEquipTypeName(show), pl.Conn1)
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

// attireRepushPreclear 活对象上重放就绪簇（gm flush）之前清掉 blend_collect_rec
// 与 blend_collect_suit：0x11 加行是再插一遍，不先删表会翻倍。登录 / 切图重入
// 走的是新建的玩家对象，不用清。
func (s *Server) attireRepushPreclear(pl *Player) {
	id := pl.entergenIdentity()
	for _, frame := range entergen.BlendCollectClearFrames(id.ObjectID, id.OwnerID, s.attireCollectRows(pl.roleState.Sex)) {
		s.sendToClient(pl, frame)
	}
	for _, frame := range entergen.BlendCollectSuitClearFrames(id.ObjectID, id.OwnerID) {
		s.sendToClient(pl, frame)
	}
}

// ---- GM ----

// gmAttire gm attire <who> list | bind <uid> <cfg> | unbind <uid>：看件上的图纸 / 手工
// 绑定（走与 692 同一套校验与重推）。
func (s *Server) gmAttire(pl *Player, nc net.Conn, fields []string) {
	usage := ">usage: gm attire <who> list | bind <uid> <图纸ConfigID> | unbind <uid>\r"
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
		fmt.Fprintf(nc, ">gm attire: %s 图纸 %d 张（本性别 %d）%s\r", pl.Name, catalog.Len(), s.attireCollectRows(st.Sex), catalog.Source())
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

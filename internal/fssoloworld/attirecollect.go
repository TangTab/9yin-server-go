package fssoloworld

// attirecollect.go 换装图纸收藏进梳妆阁——两条入口共用一条落账链：
//
//   - C2S 685 [685, view, pos]（CLIENT_CUSTOMMSG_BEGIN_COLLECT_EQUIP）：旧背包右键
//     ItemType 601–650（ITEMTYPE_HUANPIMIN..MAX）的格子 → 确认框 ui_blendcollect_confirm
//     「您确定要收藏此图纸吗？收藏后该图纸会消失，只能在梳妆阁内查看和使用！」→ 点确定才发
//     （form_bag_func.lua / form_bag_new_func.lua 的 do_equipblend_collect）；不走 msg31
//     使用链，取消 / 锁定格零上行。客户端不在本地先删，格子等服务端的删行帧才清——服务端
//     零应答＝图纸原地不动（2026-12-13 线路抓取：连发三次 685 都没应答）。
//   - C2S 31 [31, view, slot, count]（itemuse.go useItemOnce 分流）：新背包右键没有收藏
//     这一步，直接走通用「使用道具」——图纸没有功能包，此前零应答；打在图纸上同样按收藏
//     受理，count 件一起收。
//
// 落账（attireCollectCommit）：扣件（与 msg31 / msg34 同一条扣件链；使用绑定件效果落定
// 即绑）→ 存档 RoleState.AttireCollected[图纸] += 件数 → 记录表 blend_collect_rec 该行
// 改格（OWNNUM / ACTIVE，entergen/attireframes.go；梳妆阁列表绑了这张表的刷新回调）→
// 收藏即用（attireCollectWear：图纸用到它部位上穿戴着的那件上，与 692 保存同一条绑定链）
// → S2C m1[2,"86318",图纸 ConfigID]「[{@0:道具名称}]收藏成功」（窄串参客户端按 ConfigID
// 取道具名 stringname.idres，与 9491 学会技能同款；infosort [86318] Area=6＝屏幕中央个人
// 提示）→ 落档。
//
// 收藏件数的口径（RoleState.AttireOwned）：记账的号（建号打标 AttireCollectStrict）按存档，
// 没收藏的行 OWN=0＝列表「未收集」；存量号本性别图纸一律视为收藏 1 件——2026-12-16 之前
// 全解锁、收过什么无从得知，按「从未收藏」起算会把一身「已收集」清成「未收集」（12-17 真机
// 订正）。登录 / 切图整推、改格、692 与 GM bind 的闸都取这一个面。
//
// 只收本号性别的那一半（blend_collect_rec 只推本性别行；另一性别的收了在梳妆阁也看
// 不到）。官服对 685 的回包没有抓包样本，受理口径按确认框文案。不受理（零应答、留痕，
// 不动背包）：畸形 / 未知背包页 / 无行；不在图纸目录里的件（ItemType 落在 601–650 但
// 不是 Tab_ 节）；另一性别的图纸。

import (
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/attire"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// attireCollectSuccessTextID systeminfo「[{@0:道具名称}]收藏成功」。
const attireCollectSuccessTextID = "86318"

// handleAttireCollectBlueprint C2S 685 [685, view, pos]：收藏一张换装图纸（扣 1 件）。
func (s *Server) handleAttireCollectBlueprint(pl *Player, message entergen.CustomInbound) {
	if len(message.Values) != 3 {
		s.trace("attire collect: 畸形 values=%d client=%d", len(message.Values), pl.Conn1)
		return
	}
	view, okView := message.Values[1].ExactInt32()
	slot, okSlot := message.Values[2].ExactInt32()
	if !okView || !okSlot || slot < 1 || slot > 90 {
		s.trace("attire collect: 越界 view=%d slot=%d client=%d", view, slot, pl.Conn1)
		return
	}
	page := bagViewIDOfWire(view)
	if page == 0 {
		s.trace("attire collect: 未知背包页 view=%d client=%d", view, pl.Conn1)
		return
	}
	st := &pl.roleState
	index := bagRowIndex(st, page, int(slot))
	if index < 0 {
		s.trace("attire collect: 无行 view=%d slot=%d client=%d", view, slot, pl.Conn1)
		return
	}
	item := st.BagItems[index]
	if !attireCollectible(s.attireCatalogOf(), st.Sex, item.ConfigID) {
		s.trace("attire collect: %s 不在图纸目录 / 不是本号性别，不受理 view=%d slot=%d client=%d",
			item.ConfigID, view, slot, pl.Conn1)
		return
	}
	s.attireCollectCommit(pl, index, view, slot, 1)
}

// attireCollectCommit 收藏落账：背包第 index 行（调用方已核过是本号性别的图纸）扣 uses
// 件（按行余量夹）→ 收藏件数累加 + 改格帧 → 收藏即用 → 收藏成功提示 → 落档。余量 ≤0
// 什么都不做。
func (s *Server) attireCollectCommit(pl *Player, index int, view, slot int32, uses int) {
	st := &pl.roleState
	cfg := st.BagItems[index].ConfigID
	uses = min(uses, st.BagItems[index].Amount)
	if uses <= 0 {
		return
	}
	// 使用绑定（逻辑包 BindType=3）件：效果落定即绑，行同步帧排在扣件帧之前（itembind.go）。
	frames := s.bindUseCommitted(pl, index, view, slot)
	frames = append(frames, s.consumeItemCountFrame(pl, index, view, slot, uses)...)
	frames = append(frames, s.attireCollectAdd(pl, cfg, int32(uses))...)
	s.sendFrames(pl, frames)
	// 用到件上的那一支自己落档（attireCommit）；没用到（该部位没穿件等）这里落。
	if !s.attireCollectWear(pl, cfg) {
		s.sendRoleSave(pl)
	}
	if tip, err := entergen.CustomMessageFrame(1, entergen.CustomInt(2), entergen.CustomString(attireCollectSuccessTextID),
		entergen.CustomString(cfg)); err != nil {
		s.trace("attire collect: 86318 帧编码失败 client=%d: %v", pl.Conn1, err)
	} else {
		s.sendFrames(pl, [][]byte{tip})
	}
	s.trace("attire collect: %s 收藏图纸 %s ×%d view=%d slot=%d client=%d", pl.Name, cfg, uses, view, slot, pl.Conn1)
}

// attireCollectWear 收藏即用：把刚收藏的图纸用到它部位上穿戴着的那件上（与 692 保存同一条
// 绑定链 attireBind / attireCommit：校验、重推纸娃娃行、外观整刷）。梳妆阁下方「图纸」行
// 每个格子显示的是该部位身上那件**当前绑着**的图纸（form_attire_jianghu.lua fresh_draw_grid
// 读纸娃娃行的 ReplaceID；另一条来路是玩家在右侧列表里点一张）——收藏只记账不落到件上，
// 用了图纸那一行不会变（用户 12-15 / 12-16 两次真机「使用后没有列出」都是这一条：两次用的
// 都是头部图纸，帽位那件没绑过）。
//
// 该部位没穿件 / 穿的是时装套装（客户端纸娃娃行滤掉，那一格不列）/ 校验不过 → 只收藏
// （留痕）；本来就绑着这张 → 值没变，不重推。返回 attireCommit 是否已落档。
func (s *Server) attireCollectWear(pl *Player, cfg string) bool {
	st := &pl.roleState
	uid, ok := s.attireWornUIDForBlend(st, cfg)
	if !ok {
		s.trace("attire collect: %s 图纸 %s 的部位没穿件（或不是帽衣裤鞋），只收藏 client=%d", pl.Name, cfg, pl.Conn1)
		return false
	}
	if ref, found := attireItemByUID(st, uid); found && attireFashionPart(st.Equips[ref.index].EquipType) {
		s.trace("attire collect: %s 图纸 %s 的部位穿的是时装 / 套装（%s），梳妆阁不列，只收藏 client=%d",
			pl.Name, cfg, st.Equips[ref.index].ConfigID, pl.Conn1)
		return false
	}
	ref, mutated, err := s.attireBind(st, uid, cfg)
	if err != nil {
		s.trace("attire collect: %s 图纸 %s 没用到 %s 上，只收藏：%v client=%d", pl.Name, cfg, uid, err, pl.Conn1)
		return false
	}
	if !mutated {
		return false
	}
	s.attireCommit(pl, []attireItemRef{ref})
	s.trace("attire collect: %s 图纸 %s 已用到 %s 上 client=%d", pl.Name, cfg, st.Equips[ref.index].ConfigID, pl.Conn1)
	return true
}

// attireFashionPart 这件的穿戴部位是不是时装 / 套装（客户端 form_attire_jianghu.lua
// IsFashionOrSuit 同一张名单：这类件不进梳妆阁的纸娃娃行）。
func attireFashionPart(part string) bool {
	switch strings.ToLower(strings.TrimSpace(part)) {
	case "suit", "fashionhat", "newfashionhat", "fashioncoat", "newfashioncoat", "fashionshoes", "newfashionshoes":
		return true
	}
	return false
}

// attireCollectAdd 收藏件数累加，给出该图纸行的改格帧（OWNNUM / ACTIVE，值＝AttireOwned）。
// 图纸不在本号性别的整推列表里（没有行可改）只记账。
func (s *Server) attireCollectAdd(pl *Player, cfg string, add int32) [][]byte {
	st := &pl.roleState
	if st.AttireCollected == nil {
		st.AttireCollected = map[string]int32{}
	}
	st.AttireCollected[cfg] += add
	own := st.AttireOwned(cfg)
	row, ok := entergen.BlendCollectRowOf(attireSexOf(st.Sex), cfg)
	if !ok {
		s.trace("attire collect: %s 不在本性别图纸列表里，只记账不改格 own=%d client=%d",
			cfg, own, pl.Conn1)
		return nil
	}
	id := pl.entergenIdentity()
	frames, err := entergen.BlendCollectGridFrames(id.ObjectID, id.OwnerID, row, own)
	if err != nil {
		s.trace("attire collect: %s 改格帧编码失败 client=%d: %v", cfg, pl.Conn1, err)
		return nil
	}
	return frames
}

// attireCollectible 这件能不能收藏进梳妆阁：在图纸目录里，且是本号性别的那一半
// （与 blend_collect_rec 只推本性别行同口径）。
func attireCollectible(catalog *attire.Catalog, sex int, configID string) bool {
	bp, ok := catalog.Get(configID)
	return ok && bp.Sex == attireSexOf(sex)
}

// attireSexOf 存档性别 → 图纸目录的性别（不是女一律按男，与 attire.Catalog.ForSex 同口径）。
func attireSexOf(sex int) int {
	if sex == attire.SexFemale {
		return attire.SexFemale
	}
	return attire.SexMale
}

// attireCollectedCount 已收藏的图纸张数：本性别图纸里 AttireOwned > 0 的张数（存量号＝
// 本性别全部；GM 读数用）。
func attireCollectedCount(catalog *attire.Catalog, st *rolestate.RoleState) int {
	if catalog == nil {
		return 0
	}
	n := 0
	for _, cfg := range catalog.IDsForSex(attireSexOf(st.Sex)) {
		if st.AttireOwned(cfg) > 0 {
			n++
		}
	}
	return n
}

// attireAccountingName 收藏记账的口径名（GM 读数用）。
func attireAccountingName(st *rolestate.RoleState) string {
	if st.AttireCollectStrict {
		return "按收藏记账"
	}
	return "存量号·全部视为已收藏"
}

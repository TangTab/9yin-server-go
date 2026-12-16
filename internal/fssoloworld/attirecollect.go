package fssoloworld

// attirecollect.go 换装图纸收藏进梳妆阁（真收藏记账）——两条入口共用一条落账链：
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
// S2C m1[2,"86318",图纸 ConfigID]「[{@0:道具名称}]收藏成功」（窄串参客户端按 ConfigID
// 取道具名 stringname.idres，与 9491 学会技能同款；infosort [86318] Area=6＝屏幕中央个人
// 提示）→ 落档。登录 / 切图整推的 OWN 取同一份存档（没收藏的行 OWN=0＝列表「未收集」）。
//
// 只收本号性别的那一半（blend_collect_rec 只推本性别行；另一性别的收了在梳妆阁也看
// 不到）。官服对 685 的回包没有抓包样本，受理口径按确认框文案。不受理（零应答、留痕，
// 不动背包）：畸形 / 未知背包页 / 无行；不在图纸目录里的件（ItemType 落在 601–650 但
// 不是 Tab_ 节）；另一性别的图纸。

import (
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
// 件（按行余量夹）→ 收藏件数累加 + 改格帧 → 收藏成功提示 → 落档。余量 ≤0 什么都不做。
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
	if tip, err := entergen.CustomMessageFrame(1, entergen.CustomInt(2), entergen.CustomString(attireCollectSuccessTextID),
		entergen.CustomString(cfg)); err != nil {
		s.trace("attire collect: 86318 帧编码失败 client=%d: %v", pl.Conn1, err)
	} else {
		frames = append(frames, tip)
	}
	s.sendFrames(pl, frames)
	s.sendRoleSave(pl)
	s.trace("attire collect: %s 收藏图纸 %s ×%d view=%d slot=%d client=%d", pl.Name, cfg, uses, view, slot, pl.Conn1)
}

// attireCollectAdd 收藏件数累加，给出该图纸行的改格帧（OWNNUM / ACTIVE）。图纸不在本号
// 性别的整推列表里（没有行可改）只记账。
func (s *Server) attireCollectAdd(pl *Player, cfg string, add int32) [][]byte {
	st := &pl.roleState
	if st.AttireCollected == nil {
		st.AttireCollected = map[string]int32{}
	}
	st.AttireCollected[cfg] += add
	row, ok := entergen.BlendCollectRowOf(attireSexOf(st.Sex), cfg)
	if !ok {
		s.trace("attire collect: %s 不在本性别图纸列表里，只记账不改格 own=%d client=%d",
			cfg, st.AttireCollected[cfg], pl.Conn1)
		return nil
	}
	id := pl.entergenIdentity()
	frames, err := entergen.BlendCollectGridFrames(id.ObjectID, id.OwnerID, row, st.AttireCollected[cfg])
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

// attireCollectedCount 已收藏的图纸张数（收藏件数 > 0 的条目数；GM 读数用）。
func attireCollectedCount(st *rolestate.RoleState) int {
	n := 0
	for _, own := range st.AttireCollected {
		if own > 0 {
			n++
		}
	}
	return n
}

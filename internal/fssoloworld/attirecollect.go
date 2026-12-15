package fssoloworld

// attirecollect.go C2S 685 [685, view, pos]（CLIENT_CUSTOMMSG_BEGIN_COLLECT_EQUIP）：
// 右键背包里的换装图纸＝收藏进梳妆阁。
//
// 客户端契约（form_bag_func.lua / form_bag_new_func.lua 的 do_equipblend_collect）：
// 右键 ItemType 601–650（ITEMTYPE_HUANPIMIN..MAX）的格子 → 确认框 ui_blendcollect_confirm
// 「您确定要收藏此图纸吗？收藏后该图纸会消失，只能在梳妆阁内查看和使用！」→ 点确定才发
// 685 [视图, 格]；不走 msg31 使用链，取消 / 锁定格零上行。客户端不在本地先删，格子等
// 服务端的删行帧才清——服务端零应答＝图纸原地不动（2026-12-13 线路抓取：连发三次
// 685 都没应答）。
//
// 官服对 685 的回包没有抓包样本，按确认框文案的口径受理：图纸目录里的本性别图纸
// 扣 1 件（与 msg31 / msg34 同一条扣件链）＋ 落档。梳妆阁全解锁（登录 / 切图整推的
// blend_collect_rec 恒 OWN=1 / ACTIVE=1，attire.go），收藏不改记录表——行已在、值已对。
//
// 不受理（零应答、留痕，不动背包）：畸形 / 未知背包页 / 无行；不在图纸目录里的件
//（ItemType 落在 601–650 但不是 Tab_ 节）；另一性别的图纸（本号的 blend_collect_rec 没有
// 它的行，扣了件玩家在梳妆阁也看不到）。

import (
	"github.com/lizhanyin/9yin-server-go/internal/attire"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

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
	// 使用绑定（逻辑包 BindType=3）件：效果落定即绑，行同步帧排在扣件帧之前（itembind.go）。
	frames := s.bindUseCommitted(pl, index, view, slot)
	frames = append(frames, s.consumeItemFrame(pl, index, view, slot)...)
	s.sendFrames(pl, frames)
	s.sendRoleSave(pl)
	s.trace("attire collect: 685 收藏图纸 %s ×1 view=%d slot=%d client=%d", item.ConfigID, view, slot, pl.Conn1)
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

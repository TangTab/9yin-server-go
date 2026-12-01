package fssoloworld

// itemdrop.go C2S msg34 丢弃/删除道具受理链（2433 线 item_wear.go
// handleDeleteItemCustom 同源）。客户端 game_hand.lua（拖出背包）与
// goods_grid.lua（右键销毁）都汇到 custom_delete_item → [34, view, slot,
// count]；view 是线缆视图号（2 道具/121 装备/123 材料/125 任务）。
//
// 客户端不在本地先删：确认框「确定需要丢弃此物品吗?」之后只发上行，格子
// 等服务端的 0x19 删行才清（goods_grid view_grid_on_delete_item）——服务端
// 零应答＝物品原地不动。LogicPack 的 CantDelete 客户端先拦（提示 1315
// 「不能丢弃」），服务端再守一道。
//
// count=0 是「整组」：网格右键销毁路径不带数量（custom_delete_item 省略
// amount，nx_int(nil)=0）——2433 线对 amount<1 一律拒，这条路径会静默失败。
//
// 回包与使用链的扣件同源：行有余量 → 入包三元组（0x19 预清 + 0x18 减堆行
// + 0x19 镜像清位）；删净 → 删行对（0x19 + 镜像 0x19）。丢弃即销毁，不落地
// 成场景物件（2433 线同口径）。

import (
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

// handleDeleteItem C2S 34 [34, view, slot, count]：非背包页/空格/超量/不可
// 删除 → 零应答不动状态。打到扩展页上的是删扩容锚点（见下）。
func (s *Server) handleDeleteItem(pl *Player, message entergen.CustomInbound) {
	if len(message.Values) != 4 {
		s.trace("item drop: 畸形 values=%d client=%d", len(message.Values), pl.Conn1)
		return
	}
	view, okView := message.Values[1].ExactInt32()
	slot, okSlot := message.Values[2].ExactInt32()
	count, okCount := message.Values[3].ExactInt32()
	if !okView || !okSlot || !okCount || slot < 1 || slot > 90 || count < 0 {
		s.trace("item drop: 越界 view=%d slot=%d count=%d client=%d", view, slot, count, pl.Conn1)
		return
	}
	// 扩展页（3/122/124/126）上的行是扩容锚点：客户端在过期包范围腾空后自动
	// 发 msg34 到这里（form_bag_new_func.lua），count 恒 1——bagtoolbox.go。
	if extPage := entergen.BagExtPageOf(uint16(view)); extPage != 0 {
		s.deleteBagAnchor(pl, extPage, int(slot))
		return
	}
	page := bagViewIDOfWire(view)
	if page == 0 {
		s.trace("item drop: 未知背包页 view=%d client=%d", view, pl.Conn1)
		return
	}
	st := &pl.roleState
	index := bagRowIndex(st, page, int(slot))
	if index < 0 {
		s.trace("item drop: 无行 view=%d slot=%d client=%d", view, slot, pl.Conn1)
		return
	}
	item := st.BagItems[index]
	amount := item.Amount
	if amount < 1 {
		amount = 1
	}
	if count == 0 {
		count = int32(amount)
	}
	if int(count) > amount {
		s.trace("item drop: %s 超量 count=%d > amount=%d 拒收 client=%d", item.ConfigID, count, item.Amount, pl.Conn1)
		return
	}
	if def, ok := s.itemCatalogOf().Definition(item.ConfigID); ok {
		if logic, has := def.Logic(); has && logic.CantDelete > 0 {
			s.trace("item drop: %s 不可删除（LogicPack CantDelete）拒收 client=%d", item.ConfigID, pl.Conn1)
			return
		}
	}
	s.sendFrames(pl, s.consumeItemCountFrame(pl, index, view, slot, int(count)))
	s.sendRoleSave(pl)
	s.trace("item drop: %s ×%d view=%d slot=%d client=%d", item.ConfigID, count, view, slot, pl.Conn1)
}

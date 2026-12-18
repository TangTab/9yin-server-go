package fssoloworld

// itembind.go 物品绑定：行属性 BindStatus（0 未绑 / 1 已绑）的落定与自愈。
//
// 客户端口径（form_itembind/form_itembind_manager.lua + tips_func_equip.lua）：
//   - 绑定类型在逻辑包静态列 BindType（STATIC_DATA_ITEM_LOGIC 第 0 列，与
//     ini/Item/item_logic_pack.xml 同表）：1 拾取绑定、2 装备绑定、3 使用绑定；
//   - 行 BindStatus=0 且类型对得上本次动作（拾取 / 穿 / 用）才弹确认窗；已是 1 不再问；
//   - 窗里点「确定」只是再做一次同样的动作（form_itembind_equip：ViewGridUseItem /
//     ViewGridSelectItem → 还是那条 m30 / m31）——**没有单独的「绑定」上行，绑定态要
//     服务端落**。
//
// 2026-12-03 用户：高等级装备（逻辑包 3、0、17、35 等 BindType=2）每次穿都要点绑定——
// 穿上后服务端没把 BindStatus 置 1，客户端下次仍按未绑弹窗。
//
// 落定口径：
//   - 拾取绑定（1）：入包即绑（grantBagItemTraits / grantItemUnits 新行；官服新号
//     包里的 blade_jy_10101＝逻辑包 2 行带 BindStatus=1）；
//   - 装备绑定（2）：穿上即绑（moveEquip；纸娃娃行帧自带 BindStatus=1，脱下入包仍是 1）。
//     拾取绑定的存量未绑件穿上也一并绑（官方 ItemBindModule 的 OnAfterAdd 口径）；
//   - 使用绑定（3）：效果落定即绑（弹窗文案「使用后将与您的角色绑定」）。各使用族在
//     自己的效果落定点调 bindUseCommitted：通用效果面 handleUseItem（受理）、御风道具
//     handleYufengItem 六道检查全过后（起读条处）、新坐骑激活 266[1] 与宝箱 266[3]
//     （扣件前）。被冷却 / 战斗 / 过期 / 门槛拦下的使用不绑。
// 绑定位在 ItemTraits.Bind，穿脱随件携带、落档。
//
// 2026-12-04 用户：御风神水这类使用绑定的道具要通用处理。此前两个漏洞：专属分流
// （御风 / 新坐骑）在通用效果面的挂钩之前就 return，使用绑定件永远不绑；绑定态只靠
// 「扣件后余量行的 0x18 重推」带给客户端，不扣件的使用（御风神水是按天道具）即使
// 置了位客户端也还是 0，下次右键照弹。
//
// 没做：已绑定件的交易 / 邮寄 / 摆摊 / 仓库限制（服务端各链未建闸门；客户端
// goods_grid.lua 已按 BindStatus 拦拖拽）。

import (
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// 绑定类型（item_logic_pack.xml BindType）。
const (
	bindTypeNone   = 0
	bindTypePickup = 1
	bindTypeEquip  = 2
	bindTypeUse    = 3
)

// bindTypeOf 物品的绑定类型：物品目录 Definition 的逻辑包行（与客户端同一张表）。
// 目录里没有 / 没有逻辑包 / 目录不可用＝0（不绑）。
func (s *Server) bindTypeOf(configID string) int {
	catalog := s.itemCatalogOf()
	if catalog == nil || configID == "" {
		return bindTypeNone
	}
	def, ok := catalog.Definition(configID)
	if !ok {
		return bindTypeNone
	}
	logic, ok := def.Logic()
	if !ok {
		return bindTypeNone
	}
	return logic.BindType
}

// bindIf 件未绑且类型命中所列类型 → 置 1，返回是否改了。
func bindIf(traits *rolestate.ItemTraits, bindType int, types ...int) bool {
	if traits.Bind != 0 {
		return false
	}
	for _, want := range types {
		if bindType == want {
			traits.Bind = 1
			return true
		}
	}
	return false
}

// bindOnGrant 入包即绑（拾取绑定）。在行帧编码之前调，行自带 BindStatus=1。
func (s *Server) bindOnGrant(item *rolestate.BagItem) bool {
	return bindIf(&item.ItemTraits, s.bindTypeOf(item.ConfigID), bindTypePickup)
}

// bindOnWear 穿上即绑（装备绑定；拾取绑定的存量未绑件同）：改的是源行（堆叠行留包的
// 那一份）与即将上身的拷贝，纸娃娃行帧自带 BindStatus=1。
func (s *Server) bindOnWear(st *rolestate.RoleState, index int, item *rolestate.BagItem) bool {
	bindType := s.bindTypeOf(item.ConfigID)
	bound := bindIf(&item.ItemTraits, bindType, bindTypeEquip, bindTypePickup)
	if bound && index >= 0 && index < len(st.BagItems) && st.BagItems[index].ConfigID == item.ConfigID {
		st.BagItems[index].Bind = 1
	}
	return bound
}

// bindUseCommitted 使用绑定（BindType=3）效果落定即绑：行还在且这次置了位，返回一张
// 行同步帧（useItemBindFrame），调用方并进自己的帧序、排在同批删行帧之前。
//   - 不扣件的使用（御风神水是按天道具）：同步帧必须发——客户端行还是 0 的话，下次
//     右键仍弹确认窗（form_itembind_manager use_itemobj_need_bind 只看行的 BindStatus）；
//   - 扣件的使用：余量行的 0x18 自带 BindStatus=1，同步帧是同值补发；但脚本自扣过件的
//     余量行是在置位之前编码并已发出的（BindStatus 还是 0），没有这张帧客户端就停在 0。
//
// 行已不在 / 已绑 / 不是使用绑定 → 不动、返回空。
func (s *Server) bindUseCommitted(pl *Player, index int, view, slot int32) [][]byte {
	st := &pl.roleState
	if index < 0 || index >= len(st.BagItems) {
		return nil
	}
	if !bindIf(&st.BagItems[index].ItemTraits, s.bindTypeOf(st.BagItems[index].ConfigID), bindTypeUse) {
		return nil
	}
	frame, err := useItemBindFrame(view, slot)
	if err != nil {
		return nil
	}
	return [][]byte{frame}
}

// bindUseCommittedBySeq 读条结束段用的使用绑定：按 Seq 重定位行再绑（受理时记的下标不能用到
// 读条结束——任务奖励入包、GM 发物都会挪行），同步帧落在行现在的格上。行已不在＝不动、返回空。
func (s *Server) bindUseCommittedBySeq(pl *Player, seq int64) [][]byte {
	i := bagRowBySeq(&pl.roleState, seq)
	if i < 0 {
		return nil
	}
	row := pl.roleState.BagItems[i]
	return s.bindUseCommitted(pl, i, int32(entergen.BagViewOf(row.ViewID)), int32(row.Slot))
}

// useItemBindFrame 行同步帧：0x10 视图对象帧（isViewObject=1，obj=线缆视图号，
// own=行号）BindStatus=1——使用中的行上锁帧（useItemLockFrame）同形，不重建行对象。
func useItemBindFrame(view, slot int32) ([]byte, error) {
	return entergen.ObjectPropertyFrame(uint32(view), uint32(slot), 1,
		[]entergen.IndexedProperty{entergen.NamedProperty("BindStatus", entergen.Int32Value(1))})
}

// bindLoginPrepare 登录自愈（存量档，静默）：已穿的件按穿戴口径补绑（装备绑定 /
// 拾取绑定），背包里的拾取绑定件补绑——建号 / 发放早于本逻辑的件 BindStatus 还是 0，
// 脱下再穿客户端还会弹窗。行帧随进场簇带出。
func (s *Server) bindLoginPrepare(pl *Player) {
	changed := 0
	for i := range pl.roleState.Equips {
		if bindIf(&pl.roleState.Equips[i].ItemTraits, s.bindTypeOf(pl.roleState.Equips[i].ConfigID), bindTypeEquip, bindTypePickup) {
			changed++
		}
	}
	for i := range pl.roleState.BagItems {
		if s.bindTypeOf(pl.roleState.BagItems[i].ConfigID) == bindTypePickup {
			if bindIf(&pl.roleState.BagItems[i].ItemTraits, bindTypePickup, bindTypePickup) {
				changed++
			}
		}
	}
	if changed > 0 {
		s.trace("item bind: 登录自愈补绑 %d 件", changed)
	}
}

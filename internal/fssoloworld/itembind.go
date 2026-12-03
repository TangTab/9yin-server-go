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
//   - 使用绑定（3）：受理即绑（handleUseItem；余量行的扣件帧自带 BindStatus=1）。
// 绑定位在 ItemTraits.Bind，穿脱随件携带、落档。
//
// 没做：已绑定件的交易 / 邮寄 / 摆摊 / 仓库限制（服务端各链未建闸门；客户端
// goods_grid.lua 已按 BindStatus 拦拖拽）。

import (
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

// bindOnUse 受理使用即绑（使用绑定）：行还在就改行；随后的扣件帧自带 BindStatus=1。
// 行删净（最后一件用掉）无所谓绑不绑。
func (s *Server) bindOnUse(st *rolestate.RoleState, index int) bool {
	if index < 0 || index >= len(st.BagItems) {
		return false
	}
	return bindIf(&st.BagItems[index].ItemTraits, s.bindTypeOf(st.BagItems[index].ConfigID), bindTypeUse)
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

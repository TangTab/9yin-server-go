package fssoloworld

// containerobject.go 容器视图（ToolBox / EquipBox / MaterialBox / TaskBox /
// OtherSkillContainer / ShopBox）与物品视图（背包行 / 装备行 / 新建未放置）：
// 脚本经 nx_get_child(player, "ToolBox") / nx_get_container_fromconfigid 取到
// 容器，再 nx_get_free_pos / nx_find_item_pos / nx_get_item / nx_get_child_list
// 拿物品句柄；物品上 nx_query_property("Amount" / 静态包列)、nx_inc_property
// (item, "Amount", -1) 扣件（扣件方言与 msg31 读条链同一对函数）。
//
// 物品对象按「拥有者 + Seq」稳定取号（pl.lua.items 缓存），行离开背包后对象
// 失效（Alive 假 → nx_exists 假）。新建未放置的物品（nx_create_from_config）
// 以模板行存在，nx_container_placeitem / nx_place 入包后转指背包行。

import (
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/itembox"
	"github.com/lizhanyin/9yin-server-go/internal/itemdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/script"
)

// 容器名（黑金 player 属性 / 脚本里的 wstring 名）。
const (
	boxToolBox   = "ToolBox"
	boxEquipBox  = "EquipBox"
	boxShopBox   = "ShopBox"
	boxSkillTemp = "OtherSkillContainer"
)

// ---- 玩家：容器面 ----

// Child 按名取容器（Container）。
func (o *playerObject) Child(name string) (script.Handle, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "toolbox":
		return o.s.luaContainerHandle(playerHandle(o.pl), boxToolBox), true
	case "equipbox":
		return o.s.luaContainerHandle(playerHandle(o.pl), boxEquipBox), true
	case "otherskillcontainer":
		return o.s.luaContainerHandle(playerHandle(o.pl), boxSkillTemp), true
	}
	return script.NullHandle, false
}

// ChildCount 容器数。
func (o *playerObject) ChildCount() int { return 3 }

// AvalContainer 第一个还有空位的容器（视口号只认「背包类」；装备栏不放新东西）。
func (o *playerObject) AvalContainer(viewport int) (script.Handle, bool) {
	if box := o.s.luaContainer(playerHandle(o.pl), boxToolBox); box != nil {
		if box.FreePos() > 0 {
			return o.s.luaContainerHandle(playerHandle(o.pl), boxToolBox), true
		}
	}
	return script.NullHandle, false
}

// NPC：ShopBox。
func (o *npcObject) Child(name string) (script.Handle, bool) {
	if strings.EqualFold(strings.TrimSpace(name), boxShopBox) {
		return o.s.luaContainerHandle(npcHandle(o.f), boxShopBox), true
	}
	return script.NullHandle, false
}

func (o *npcObject) ChildCount() int { return 1 }

// ---- 容器对象 ----

type containerObject struct {
	s     *Server
	name  string
	owner script.Handle
}

func (o *containerObject) Type() int      { return int(script.KindHelper) }
func (o *containerObject) Config() string { return o.name }
func (o *containerObject) Alive() bool    { return true }

// Query 容器属性：Name / Config。
func (o *containerObject) Query(name string) (script.Value, bool) {
	switch name {
	case "Name", "ConfigID":
		return script.String(o.name), true
	case "Type":
		return script.Int(int64(script.KindHelper)), true
	}
	return script.Nil(), false
}

func (o *containerObject) Set(string, script.Value) bool { return false }

// playerOf 宿主是玩家时取玩家。
func (o *containerObject) playerOf() *Player {
	if o.owner.Kind != script.KindPlayer {
		return nil
	}
	return o.s.playerByKey(o.owner.ID)
}

// rows 容器里的背包行（ToolBox＝全部四页；其余按名）。
func (o *containerObject) rows() []rolestate.BagItem {
	pl := o.playerOf()
	if pl == nil {
		return nil
	}
	switch o.name {
	case boxToolBox:
		return pl.roleState.BagItems
	case boxEquipBox:
		return nil
	case boxSkillTemp:
		return nil
	}
	return nil
}

// Items 全部物品句柄（按页、格位序）。
func (o *containerObject) Items() []script.Handle {
	var out []script.Handle
	switch o.name {
	case boxEquipBox:
		if pl := o.playerOf(); pl != nil {
			for i := range pl.roleState.Equips {
				if h, ok := o.s.luaEquipItemHandle(pl, i); ok {
					out = append(out, h)
				}
			}
		}
	case boxSkillTemp:
		for _, h := range o.s.luaTempSkills(o.owner) {
			out = append(out, h)
		}
	default:
		for i := range o.rows() {
			out = append(out, o.s.luaBagItemHandle(o.playerOf(), i))
		}
	}
	return out
}

// Capacity 格位数。
func (o *containerObject) Capacity() int {
	switch o.name {
	case boxToolBox:
		return 90 * 4
	case boxEquipBox:
		return 52
	}
	return -1
}

// FreePos 第一个空格位（1 基；0＝满）：背包四页里按 1→4 找。
func (o *containerObject) FreePos() int {
	pl := o.playerOf()
	if pl == nil || o.name != boxToolBox {
		return 0
	}
	for page := 1; page <= 4; page++ {
		if slot := pl.roleState.FreeBagSlot(page); slot > 0 {
			return slot
		}
	}
	return 0
}

// FindItemPos 按 ConfigID 找格位。
func (o *containerObject) FindItemPos(configID string) int {
	if o.name == boxEquipBox {
		if pl := o.playerOf(); pl != nil {
			for i := range pl.roleState.Equips {
				if strings.EqualFold(pl.roleState.Equips[i].ConfigID, configID) {
					return pl.roleState.Equips[i].Slot
				}
			}
		}
		return 0
	}
	if o.name == boxSkillTemp {
		for _, h := range o.s.luaTempSkills(o.owner) {
			if aux := o.s.auxByHandle(h.ID); aux != nil && strings.EqualFold(aux.config, configID) {
				return int(h.ID)
			}
		}
		return 0
	}
	for _, row := range o.rows() {
		if strings.EqualFold(row.ConfigID, configID) {
			return row.Slot
		}
	}
	return 0
}

// GetItem 取格位上的物品。
func (o *containerObject) GetItem(pos int) (script.Handle, bool) {
	if pos < 1 {
		return script.NullHandle, false
	}
	switch o.name {
	case boxEquipBox:
		if pl := o.playerOf(); pl != nil {
			for i := range pl.roleState.Equips {
				if int(pl.roleState.Equips[i].Slot) == pos {
					return o.s.luaEquipItemHandle(pl, i)
				}
			}
		}
	case boxSkillTemp:
		for _, h := range o.s.luaTempSkills(o.owner) {
			if int(h.ID) == pos {
				return h, true
			}
		}
	default:
		// ToolBox 跨四个分类页、格位号各页独立：按页序找（页 1 的格位优先，与
		// FreePos 的找法同序），而不是按背包行序。
		if pl := o.playerOf(); pl != nil {
			for page := 1; page <= 4; page++ {
				for i := range pl.roleState.BagItems {
					row := &pl.roleState.BagItems[i]
					if row.ViewID == page && int(row.Slot) == pos {
						return o.s.luaBagItemHandle(pl, i), true
					}
				}
			}
		}
	}
	return script.NullHandle, false
}

// CanPlaceUnits 按 ConfigID 放 num 件放不放得下（nx_container_testplace_items 用；
// grantItemUnits 的容量预检同一对纯函数）。
func (o *containerObject) CanPlaceUnits(configID string, num int) bool {
	pl := o.playerOf()
	if pl == nil || o.name != boxToolBox || num <= 0 {
		return false
	}
	entry, found := o.s.itemCatalogOf().Lookup(configID)
	if !found {
		return false
	}
	return bagFitsUnits(&pl.roleState, configID, entry, num)
}

// boxGrants 规格转开包发放清单；目录里没有的物品按发不出算（ok=false）。
func (o *containerObject) boxGrants(specs []script.ItemGrant) ([]itembox.Grant, bool) {
	catalog := o.s.itemCatalogOf()
	grants := make([]itembox.Grant, 0, len(specs))
	for _, spec := range specs {
		if _, found := catalog.Lookup(spec.ConfigID); !found {
			o.s.trace("item give: 物品 %s 无目录条目，整单不发", spec.ConfigID)
			return nil, false
		}
		grants = append(grants, itembox.Grant{Item: spec.ConfigID, Amount: spec.Amount})
	}
	return grants, true
}

// planGive 校验目标为工具箱、开出物全在目录、且整单能放进背包。
func (o *containerObject) planGive(specs []script.ItemGrant) (*Player, []itembox.Grant, bool) {
	pl := o.playerOf()
	if pl == nil || o.name != boxToolBox {
		return nil, nil, false
	}
	grants, ok := o.boxGrants(specs)
	if !ok || !boxGrantsFit(&pl.roleState, o.s.itemCatalogOf(), grants) {
		return nil, nil, false
	}
	return pl, grants, true
}

// CanGiveItems 整单容量预检（nx_container_cangive_items）：Go 开包链同一对纯函数
// boxGrantsFit——逐件独立查看不到前面的件将占的位，整单要空推一遍。
func (o *containerObject) CanGiveItems(specs []script.ItemGrant) bool {
	_, _, ok := o.planGive(specs)
	return ok
}

// GiveItems 整单发放（nx_container_give_items）：预检不过整单不发、返回 false。
// 逐件走 grantItemUnits（与 Go 开包的 applyBoxGrants 同一条落包），入包帧经
// sendFrames——物品脚本里被读条尾段的帧收集接走，排在扣件帧之前。
func (o *containerObject) GiveItems(specs []script.ItemGrant) bool {
	pl, grants, ok := o.planGive(specs)
	if !ok {
		return false
	}
	given := true
	for _, grant := range grants {
		ok := o.s.grantItemUnits(pl, grant.Item, grant.Amount, "lua give items", func(row rolestate.BagItem, _ string) {
			push, err := entergen.BagItemPushFrames(row)
			if err != nil {
				o.s.trace("item give: 物品 %s 入包帧编码失败: %v", grant.Item, err)
				return
			}
			o.s.sendFrames(pl, push)
		})
		if !ok { // 预检刚过还发不出（读条期间背包变了）：已发的照发，这一单记一笔
			o.s.trace("item give: %s x%d 预检后仍发不出（整单余下部分未发）", grant.Item, grant.Amount)
			given = false
			break
		}
	}
	o.s.sendRoleSave(pl)
	return given
}

var _ script.ItemGiver = (*containerObject)(nil)

// ItemCount 按 ConfigID 计件。
func (o *containerObject) ItemCount(configID string) int {
	total := 0
	for _, row := range o.rows() {
		if strings.EqualFold(row.ConfigID, configID) {
			total += int(row.Amount)
		}
	}
	return total
}

// FindItem 按 ConfigID 取第一件。
func (o *containerObject) FindItem(configID string) (script.Handle, bool) {
	if o.name == boxSkillTemp {
		for _, h := range o.s.luaTempSkills(o.owner) {
			if aux := o.s.auxByHandle(h.ID); aux != nil && strings.EqualFold(aux.config, configID) {
				return h, true
			}
		}
		return script.NullHandle, false
	}
	for i, row := range o.rows() {
		if strings.EqualFold(row.ConfigID, configID) {
			return o.s.luaBagItemHandle(o.playerOf(), i), true
		}
	}
	return script.NullHandle, false
}

// CanPlace 放不放得下（背包容量预检，grantItemUnits 同一对纯函数）。
func (o *containerObject) CanPlace(item script.Handle) bool {
	obj, ok := o.s.luaObjs.lookup(item)
	if !ok {
		return false
	}
	it, ok := obj.(*itemObject)
	if !ok {
		return false
	}
	pl := o.playerOf()
	if pl == nil {
		return false
	}
	entry, found := o.s.itemCatalogOf().Lookup(it.configID)
	if !found {
		return false
	}
	return bagFitsUnits(&pl.roleState, it.configID, entry, max(int(it.amount()), 1))
}

// Place 放入：新建物品入包（入包三元组帧）；已在包里的物品返回 true（不动）。
func (o *containerObject) Place(item script.Handle) bool {
	obj, ok := o.s.luaObjs.lookup(item)
	if !ok {
		return false
	}
	it, ok := obj.(*itemObject)
	if !ok {
		return false
	}
	if it.placed {
		return true
	}
	pl := o.playerOf()
	if pl == nil {
		return false
	}
	placed := false
	if !o.s.grantItemUnits(pl, it.configID, it.amount(), "lua place", func(row rolestate.BagItem, _ string) {
		if push, err := entergen.BagItemPushFrames(row); err == nil {
			o.s.sendFrames(pl, push)
		}
		if !placed {
			it.attachBag(pl, row.Seq)
			placed = true
		}
	}) {
		return false
	}
	o.s.sendRoleSave(pl)
	return placed
}

// ---- 容器取号（每玩家每容器一个稳定句柄） ----

// luaContainerHandle 取（或建）容器的句柄。
// luaContainerHandle 取（或建）容器的句柄。玩家身上按会话缓存（下线整批注销）；
// NPC 身上的（ShopBox）缓存在战斗体上（每次取都新登记会漏）。
func (s *Server) luaContainerHandle(owner script.Handle, name string) script.Handle {
	key := strings.ToLower(name)
	if owner.Kind == script.KindPlayer {
		pl := s.playerByKey(owner.ID)
		if pl == nil {
			return script.NullHandle
		}
		st := pl.luaState()
		if h, ok := st.containers[key]; ok {
			return h
		}
		h := s.registerLuaObject(pl, script.KindHelper, script.HelperContainer, &containerObject{s: s, name: name, owner: owner})
		st.containers[key] = h
		return h
	}
	if owner.Kind == script.KindNPC {
		f := s.fighterByHandle(owner.ID)
		if f == nil {
			return script.NullHandle
		}
		f.mu.Lock()
		if f.luaBoxes == nil {
			f.luaBoxes = map[string]script.Handle{}
		}
		h, cached := f.luaBoxes[key]
		f.mu.Unlock()
		if cached {
			return h
		}
		h = s.registerLuaObject(nil, script.KindHelper, script.HelperContainer, &containerObject{s: s, name: name, owner: owner})
		f.mu.Lock()
		f.luaBoxes[key] = h
		f.mu.Unlock()
		return h
	}
	return script.NullHandle
}

// luaContainer 按名取容器对象。
func (s *Server) luaContainer(owner script.Handle, name string) *containerObject {
	if obj, ok := s.luaObjs.lookup(s.luaContainerHandle(owner, name)); ok {
		if c, ok := obj.(*containerObject); ok {
			return c
		}
	}
	return nil
}

// luaTempSkills 玩家身上的临时技能对象（aux 注册表里 owner 为该玩家、HelperSkill）。
func (s *Server) luaTempSkills(owner script.Handle) []script.Handle {
	s.combatMu.Lock()
	defer s.combatMu.Unlock()
	var out []script.Handle
	for id, aux := range s.aux {
		if aux.kind == script.HelperSkill && aux.owner == owner {
			out = append(out, script.Handle{Kind: script.KindHelper, Helper: script.HelperSkill, ID: id})
		}
	}
	return out
}

// ---- 物品对象 ----

// itemObject 一件物品的宿主视图：背包行（按 Seq 重解析）/ 装备行（按下标）/
// 新建未放置（模板行）。
type itemObject struct {
	s        *Server
	configID string
	// 三种形态之一
	pl        *Player // 拥有者
	seq       int64   // 背包行 Seq
	equipIdx  int     // 装备行下标
	placed    bool    // 新建物品是否已入包（入包后转背包行）
	id        uint64  // 注册号（registerLuaObject 回填）
	amountNew int
	uses      int64 // CurrentUseNumber 会话计数
}

func (o *itemObject) Type() int { return int(script.KindItem) }

func (o *itemObject) Alive() bool {
	switch {
	case o.equipIdx >= 0 && !o.placed:
		return o.pl != nil && o.equipIdx < len(o.pl.roleState.Equips)
	case o.placed:
		return o.bagRow() != nil
	}
	return true
}

// bagRow 重解析背包行（ nil＝行已不在）。
func (o *itemObject) bagRow() *rolestate.BagItem {
	if o.pl == nil {
		return nil
	}
	for i := range o.pl.roleState.BagItems {
		if o.pl.roleState.BagItems[i].Seq == o.seq {
			return &o.pl.roleState.BagItems[i]
		}
	}
	return nil
}

// Config ConfigID：装备行按下标重解析（穿脱后同下标可能是别的装备），其余建对象
// 时定死。
func (o *itemObject) Config() string {
	if o.pl != nil && !o.placed && o.equipIdx >= 0 && o.equipIdx < len(o.pl.roleState.Equips) {
		return o.pl.roleState.Equips[o.equipIdx].ConfigID
	}
	if row := o.bagRow(); row != nil {
		return row.ConfigID
	}
	return o.configID
}
func (o *itemObject) Script() string { return "" }

// definition 模板行（目录缺席 false）。
func (o *itemObject) definition() (*itemdata.Definition, bool) {
	return o.s.itemCatalogOf().Definition(o.configID)
}

// amount 件数。
func (o *itemObject) amount() int {
	if row := o.bagRow(); row != nil {
		return row.Amount
	}
	if o.pl != nil && o.equipIdx >= 0 && !o.placed && o.equipIdx < len(o.pl.roleState.Equips) {
		return 1
	}
	return o.amountNew
}

// attachBag 新建物品入包后转指背包行。
func (o *itemObject) attachBag(pl *Player, seq int64) {
	o.pl, o.seq, o.placed, o.equipIdx = pl, seq, true, -1
}

// Query 物品属性：行属性 + 模板行属性 + 静态包列（itemdata.ColumnOf：只看本行引用到的
// 包行，按 packRefs 的固定序）。
func (o *itemObject) Query(name string) (script.Value, bool) {
	if row := o.bagRow(); row != nil {
		switch name {
		case "Amount":
			return script.Int(int64(row.Amount)), true
		case "MaxAmount":
			return script.Int(int64(row.MaxAmount)), true
		case "ConfigID":
			return script.String(row.ConfigID), true
		case "ItemType":
			return script.Int(int64(row.ItemType)), true
		case "ViewID":
			return script.Int(int64(row.ViewID)), true
		case "Slot", "Index":
			return script.Int(int64(row.Slot)), true
		case "UID":
			return script.String(row.UID), true
		case "Bind", "BindStatus":
			return script.Int(int64(row.Bind)), true
		case "Level":
			return script.Int(int64(row.Level)), true
		case "Type":
			return script.Int(int64(script.KindItem)), true
		case "CurrentUseNumber":
			return script.Int(o.uses), true
		}
	}
	if o.pl != nil && !o.placed && o.equipIdx >= 0 && o.equipIdx < len(o.pl.roleState.Equips) {
		e := o.pl.roleState.Equips[o.equipIdx]
		switch name {
		case "Amount":
			return script.Int(1), true
		case "ConfigID":
			return script.String(e.ConfigID), true
		case "ItemType":
			return script.Int(int64(e.ItemType)), true
		case "Slot", "Index":
			return script.Int(int64(e.Slot)), true
		case "Type":
			return script.Int(int64(script.KindItem)), true
		}
	}
	if !o.placed && o.equipIdx < 0 {
		if name == "Amount" {
			return script.Int(int64(o.amountNew)), true
		}
		if name == "Type" {
			return script.Int(int64(script.KindItem)), true
		}
	}
	if def, ok := o.definition(); ok {
		if v, ok := itemDefinitionValue(def, name); ok {
			return v, true
		}
	}
	if name == "Amount" {
		return script.Int(1), true
	}
	return script.Nil(), false
}

// itemDefinitionValue 模板行属性 / 静态包列取值。
func itemDefinitionValue(def *itemdata.Definition, name string) (script.Value, bool) {
	if def.Has(name) {
		return itemAttrValue(def.Str(name)), true
	}
	if v, ok := itemdata.ColumnOf(def, name); ok {
		return itemAttrValue(v), true
	}
	return script.Nil(), false
}

// itemAttrValue 串属性 → 值（数字按整数，其余串）。
func itemAttrValue(raw string) script.Value {
	if n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64); err == nil {
		return script.Int(n)
	}
	if f, err := strconv.ParseFloat(strings.TrimSpace(raw), 64); err == nil {
		return script.Float(f)
	}
	return script.String(raw)
}

// Set 物品属性写：Amount 走扣件 / 加件方言（itemuselua.go）；CurrentUseNumber 是会话计数；其余不可写。
func (o *itemObject) Set(name string, v script.Value) bool {
	switch name {
	case "Amount":
		return o.setAmount(int(v.Number()))
	case "CurrentUseNumber":
		o.uses = v.IntValue()
		return true
	}
	return false
}

// Parent / Index。
func (o *itemObject) Parent() (script.Handle, bool) {
	if o.pl == nil {
		return script.NullHandle, false
	}
	if o.placed {
		return o.s.luaContainerHandle(playerHandle(o.pl), boxToolBox), true
	}
	if o.equipIdx >= 0 {
		return o.s.luaContainerHandle(playerHandle(o.pl), boxEquipBox), true
	}
	return script.NullHandle, false
}

func (o *itemObject) Index() int {
	if row := o.bagRow(); row != nil {
		return int(row.Slot)
	}
	if o.pl != nil && o.equipIdx >= 0 && o.equipIdx < len(o.pl.roleState.Equips) {
		return int(o.pl.roleState.Equips[o.equipIdx].Slot)
	}
	return 0
}

// ---- 取号 ----

// luaBagItemHandle 背包行的句柄（按 Seq 缓存；行下标变了句柄不变）。
func (s *Server) luaBagItemHandle(pl *Player, index int) script.Handle {
	if pl == nil || index < 0 || index >= len(pl.roleState.BagItems) {
		return script.NullHandle
	}
	st := pl.luaState()
	if st.items == nil {
		st.items = map[int64]script.Handle{}
	}
	seq := pl.roleState.BagItems[index].Seq
	if h, ok := st.items[seq]; ok {
		if obj, found := s.luaObjs.lookup(h); found {
			if it, ok := obj.(*itemObject); ok && it.configID == pl.roleState.BagItems[index].ConfigID {
				return h
			}
		}
	}
	h := s.registerLuaObject(pl, script.KindItem, script.HelperItem, &itemObject{s: s, configID: pl.roleState.BagItems[index].ConfigID,
		pl: pl, seq: seq, placed: true, equipIdx: -1})
	st.items[seq] = h
	return h
}

// luaEquipItemHandle 装备行的句柄。
func (s *Server) luaEquipItemHandle(pl *Player, index int) (script.Handle, bool) {
	if index < 0 || index >= len(pl.roleState.Equips) {
		return script.NullHandle, false
	}
	st := pl.luaState()
	if st.equips == nil {
		st.equips = map[int]script.Handle{}
	}
	if h, ok := st.equips[index]; ok {
		if _, found := s.luaObjs.lookup(h); found {
			return h, true
		}
	}
	h := s.registerLuaObject(pl, script.KindItem, script.HelperItem, &itemObject{s: s, configID: pl.roleState.Equips[index].ConfigID,
		pl: pl, equipIdx: index})
	st.equips[index] = h
	return h, true
}

// newItemObject 新建一件「未放置」的物品（nx_create_from_config(scene, id)）。
func (s *Server) newItemObject(configID string) (script.Handle, bool) {
	if _, ok := s.itemCatalogOf().Lookup(configID); !ok {
		return script.NullHandle, false
	}
	h := s.registerLuaObject(nil, script.KindItem, script.HelperItem, &itemObject{s: s, configID: configID,
		placed: false, equipIdx: -1, amountNew: 1})
	return h, true
}

// treasure.go 异宝（宝物，treasure_ 族）宿主接线：规则表缓存、入包掷词条、登录
// 自愈、C2S 688 火浣台操作（重制/洗炼/锁定/精炼/技能洗炼/套路指定/副套路）与
// GM 入口。规则与数据表在 internal/treasure；帧面在 entergen/treasureframe.go。
// 自参考服 9yin-go-server2 的 treasure_* 家族移植（装备系统模型设计书「异宝」章）。
//
// 时序定式（每处严守）：改权威行 → SyncCombat → 重建所属视图（0x19 清槽 + 0x18
// 行 + 记录行）→ 0x10 ping → S2C 应答。缺 ping 时客户端表单仍挂在被销毁的旧
// 物品对象上，应答里 FindRecord("TempTersureRec") 落空＝「洗炼点了没反应」。
// 全部在事件循环上跑（C2S 派发 / 登录准备 / GM 经 onEventLoopSync）。
package fssoloworld

import (
	"fmt"
	"math/rand"
	"net"
	"strconv"
	"strings"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/treasure"
)

// S2C 数值路由自定义消息（客户端 custom_handler.lua）。
const (
	customShowTersureMaxVal   int32 = 514 // on_custom_show_tersuer_max_value
	customShowTersureResult   int32 = 515 // on_custom_show_tersuer_result（sub 分发）
	customUpdateTersureUpg    int32 = 516 // on_custom_update_tersure_upgrade
	customShowTersure         int32 = 517 // on_custom_show_tersure + funcID（开窗）
	customItemExchange        int32 = 526 // on_custom_itemexchange（火浣台兑换）
	customUpdateTersureTaolu  int32 = 736 // on_custom_update_tersure_add_taolu
	customRestoreTersureTaolu int32 = 737 // on_custom_update_tersure_restore_taolu
	customTersureNorAddTaolu  int32 = 764 // on_custom_tersure_nor_add_taolu
)

// 开窗 funcID（NPC 菜单：宝物精炼 / 属性值重制 / 火浣台洗炼）。
const (
	tersureFuncUpgrade = 899000000
	tersureFuncReset   = 899000001
	tersureFuncRefresh = 899000008
)

// init 把装备目录的 TersureType 接进宝物行构造（视图属性 TersureType）。
func init() {
	entergen.TreasureStaticSource = func(configID string) int {
		equipCatalogMu.Lock()
		catalog := equipCatalogCached
		equipCatalogMu.Unlock()
		item, ok := catalog.Item(configID)
		if !ok {
			return 0
		}
		return item.TersureType
	}
}

// ---- 规则表缓存（进程级，锚定装备目录胜出的数据根） ----

var (
	treasureMu     sync.Mutex
	treasureTried  string
	treasureCached *treasure.Tables
)

// treasureTables 宝物规则表（与装备目录同一胜出根；目录不可用返回 nil——宝物
// 不掷词条、688 不受理）。单表缺席只降级（记 trace）。
func (s *Server) treasureTables() *treasure.Tables {
	catalog := s.equipCatalogOf()
	if catalog == nil {
		return nil
	}
	root := catalog.Source
	treasureMu.Lock()
	defer treasureMu.Unlock()
	if root == treasureTried {
		return treasureCached
	}
	treasureTried, treasureCached = root, nil
	packs := modifypack.Default()
	if packs == nil {
		packs, _ = modifypack.Load(root, modifypack.Prop)
	}
	skillPacks := s.skillPacksOf()
	if skillPacks == nil {
		skillPacks, _ = modifypack.Load(root, modifypack.Skill)
	}
	treasureCached = treasure.Load(root, packs, skillPacks)
	if len(treasureCached.Missing) > 0 {
		s.trace("treasure tables from %s: 缺 %v（对应功能降级）", root, treasureCached.Missing)
	}
	return treasureCached
}

// resetTreasureTables 清宝物规则表缓存（测试缝；换数据根后强制重装载）。
func resetTreasureTables() {
	treasureMu.Lock()
	treasureTried, treasureCached = "", nil
	treasureMu.Unlock()
}

// treasureStamp 入包烙印：宝物件第一次进背包时掷一套权威行（显示轨＋战斗轨）。
// 返回是否烙了。非宝物 / 已有权威行 / 规则表不可用都不动。
// 翡翠娃娃（NewTreasure）同一入口烙基础属性行（doll.go）。
func (s *Server) treasureStamp(item *rolestate.BagItem) bool {
	if item.Treasure != nil {
		return false
	}
	if !treasure.IsTreasure(item.ConfigID, item.EquipType, item.ItemType) {
		return s.dollStamp(item)
	}
	tables := s.treasureTables()
	if tables == nil {
		return false
	}
	tables.Apply(item.ConfigID, &item.ItemTraits)
	return true
}

// treasureLoginPrepare 登录自愈：存量宝物缺权威行或行非法时重掷一次（此后稳定）；
// 顺带把战斗轨（Props/Skills）按当前规则表与权威行对齐。翡翠娃娃同此：缺基础
// 属性行的存量件补掷。
func (s *Server) treasureLoginPrepare(pl *Player) {
	tables := s.treasureTables()
	st := &pl.roleState
	if tables != nil {
		for i := range st.BagItems {
			s.treasureHeal(tables, &st.BagItems[i].ItemTraits, st.BagItems[i].ConfigID, st.BagItems[i].EquipType, st.BagItems[i].ItemType)
		}
		for i := range st.Equips {
			s.treasureHeal(tables, &st.Equips[i].ItemTraits, st.Equips[i].ConfigID, st.Equips[i].EquipType, st.Equips[i].ItemType)
		}
	}
	s.dollLoginPrepare(pl)
}

func (s *Server) treasureHeal(tables *treasure.Tables, traits *rolestate.ItemTraits, configID, equipType string, itemType int) {
	if !treasure.IsTreasure(configID, equipType, itemType) {
		return
	}
	if traits.Treasure == nil {
		tables.Apply(configID, traits)
		s.trace("treasure rolled config=%s client-side rows=%d", configID, len(traits.Treasure.RandomProps))
		return
	}
	if tables.Ensure(traits.Treasure, traits, configID) {
		s.trace("treasure records repaired config=%s", configID)
		return
	}
	tables.SyncCombat(traits.Treasure, traits)
}

// ---- 会话态（预览，不落盘） ----

type treasureResetPending struct {
	view, index int32
	props       []rolestate.TreasureProp
}

type treasureValueResetPending struct {
	view, index int32
	props       []rolestate.TreasureProp
	skills      []rolestate.TreasureSkill
}

type treasureSkillResetPending struct {
	view, index int32
	skills      []rolestate.TreasureSkill
}

// treasureSession 火浣台预览态（连接生命周期，不落库）：属性洗炼 / 属性值重制 /
// 技能洗炼三套互斥——进入任一路径都清掉另外两套，避免旧预览被误确定。
type treasureSession struct {
	reset      *treasureResetPending
	valueReset *treasureValueResetPending
	skillReset *treasureSkillResetPending
}

// ---- 寻址 ----

// treasureRef 一次 688 请求指向的宝物：背包行（主视图或镜像页）或已穿戴槽。
type treasureRef struct {
	view      int32  // 请求里的线视图号
	wire      uint16 // 行帧/记录帧用的线视图号（纸娃娃 1；背包取主视图）
	slot      int32
	worn      bool
	index     int
	configID  string
	equipType string
	itemType  int
}

func (r *treasureRef) traits(st *rolestate.RoleState) *rolestate.ItemTraits {
	if r.worn {
		return &st.Equips[r.index].ItemTraits
	}
	return &st.BagItems[r.index].ItemTraits
}

func (r *treasureRef) state(st *rolestate.RoleState) *rolestate.TreasureState {
	return r.traits(st).Treasure
}

// treasureResolve 解析 (view, slot) 指向的宝物并保证有权威行（缺则掷）；不是
// 宝物 / 规则表不可用返回 nil。
func (s *Server) treasureResolve(pl *Player, view, slot int32) *treasureRef {
	tables := s.treasureTables()
	if tables == nil || slot < 1 {
		return nil
	}
	st := &pl.roleState
	var ref treasureRef
	if view == equipViewWire {
		for i := range st.Equips {
			if st.Equips[i].Slot == int(slot) {
				ref = treasureRef{view: view, wire: uint16(equipViewWire), slot: slot, worn: true, index: i,
					configID: st.Equips[i].ConfigID, equipType: st.Equips[i].EquipType, itemType: st.Equips[i].ItemType}
				break
			}
		}
	} else {
		page := entergen.BagPageOfWireView(uint16(view))
		if page == 0 {
			return nil
		}
		for i := range st.BagItems {
			if st.BagItems[i].ViewID == page && st.BagItems[i].Slot == int(slot) {
				ref = treasureRef{view: view, wire: entergen.BagViewOf(page), slot: slot, index: i,
					configID: st.BagItems[i].ConfigID, equipType: st.BagItems[i].EquipType, itemType: st.BagItems[i].ItemType}
				break
			}
		}
	}
	if ref.configID == "" || !treasure.IsTreasure(ref.configID, ref.equipType, ref.itemType) {
		return nil
	}
	traits := ref.traits(st)
	if traits.Treasure == nil {
		tables.Apply(ref.configID, traits)
		return &ref
	}
	tables.Ensure(traits.Treasure, traits, ref.configID)
	return &ref
}

// treasureLevel 宝物等级：实例等级（精炼后 QLV）> 装备目录 equipment.ini 的
// Level（精炼规则按它查档）> 物品目录 > 0。
func (s *Server) treasureLevel(traits *rolestate.ItemTraits, configID string) int32 {
	if traits.Level > 0 {
		return int32(traits.Level)
	}
	if catalog := s.equipCatalogOf(); catalog != nil {
		if item, ok := catalog.Item(configID); ok && item.Level > 0 {
			return int32(item.Level)
		}
	}
	if entergen.ItemStaticSource != nil {
		_, _, level := entergen.ItemStaticSource(configID)
		return int32(level)
	}
	return 0
}

// ---- 帧 helpers ----

func (s *Server) treasureReply(pl *Player, messageID int32, values ...entergen.CustomValue) {
	frame, err := entergen.CustomMessageFrame(messageID, values...)
	if err != nil {
		s.trace("treasure reply %d frame failed client=%d: %v", messageID, pl.Conn1, err)
		return
	}
	s.sendToClient(pl, frame)
}

// treasureNotice m1 [1,2,<文案键>,…] 系统提示（参考服 sendSystemInfo 同形）。
func (s *Server) treasureNotice(pl *Player, textID string, args ...entergen.CustomValue) {
	values := append([]entergen.CustomValue{entergen.CustomInt(2), entergen.CustomString(textID)}, args...)
	s.treasureReply(pl, 1, values...)
}

// treasureRebuild 重建宝物所属视图：0x19 清槽 + 0x18 行 + 记录行（含预览行）→
// 0x10 ping；已穿戴的再推面板 diff。落档由调用方按需 sendRoleSave。
func (s *Server) treasureRebuild(pl *Player, ref *treasureRef) {
	st := &pl.roleState
	if ref.worn {
		item := st.Equips[ref.index]
		s.sendToClient(pl, entergen.ViewRemoveFrame(ref.wire, uint16(ref.slot)))
		if frames, err := entergen.EquipRowPushFrames(item); err == nil {
			s.sendFrames(pl, frames)
		} else {
			s.trace("treasure rebuild: 纸娃娃行编码失败 %s: %v", item.ConfigID, err)
		}
	} else {
		item := st.BagItems[ref.index]
		if frames, err := entergen.BagItemPushFrames(item); err == nil {
			s.sendFrames(pl, frames)
		} else {
			s.trace("treasure rebuild: 背包行编码失败 %s: %v", item.ConfigID, err)
		}
	}
	ping, err := entergen.TreasurePingFrame(uint32(ref.wire), uint32(ref.slot), 1)
	if err != nil {
		s.trace("treasure rebuild: ping 编码失败 %s: %v", ref.configID, err)
		return
	}
	s.sendToClient(pl, ping)
	if ref.worn {
		s.pushEquipPanel(pl)
	}
}

// treasureConsumeFireWash 从背包扣 count 个火浣台（不足时一个都不扣）。
func (s *Server) treasureConsumeFireWash(pl *Player, count int32) bool {
	if count <= 0 {
		return true
	}
	st := &pl.roleState
	total := int32(0)
	rows := make([]int, 0, 4)
	for i := range st.BagItems {
		if strings.EqualFold(st.BagItems[i].ConfigID, treasure.FireWashConfigID) {
			total += int32(st.BagItems[i].Amount)
			rows = append(rows, i)
		}
	}
	if total < count {
		return false
	}
	left := count
	// 从尾行往前扣：删行不影响更小下标。
	for i := len(rows) - 1; i >= 0 && left > 0; i-- {
		index := rows[i]
		take := int32(st.BagItems[index].Amount)
		if take > left {
			take = left
		}
		wire := int32(entergen.BagViewOf(st.BagItems[index].ViewID))
		frames := s.consumeItemCountFrame(pl, index, wire, int32(st.BagItems[index].Slot), int(take))
		s.sendFrames(pl, frames)
		left -= take
	}
	return left <= 0
}

// ---- C2S 688 ----

// handleTersureCustom CLIENT_CUSTOMMSG_TERSURE（688）：[688, sub, view, index, …]。
// sub 见 treasure.Sub*；非实做子类型只回客户端期待的应答（占位，参考服同款）。
func (s *Server) handleTersureCustom(pl *Player, message entergen.CustomInbound) {
	v := message.Values
	if len(v) < 4 || v[1].Type != 2 || v[2].Type != 2 || v[3].Type != 2 {
		return
	}
	sub, view, index := v[1].Int32, v[2].Int32, v[3].Int32
	arg := func(i int) (int32, bool) {
		if 4+i >= len(v) || v[4+i].Type != 2 {
			return 0, false
		}
		return v[4+i].Int32, true
	}
	if sub == treasure.SubLock || sub == treasure.SubUnlock || sub == treasure.SubTargetLock || sub == treasure.SubTargetUnlock {
		return // 放入/取出表单、目标锁定：无应答
	}
	// 占位应答（未实做：修复 / 普通副套路开通 / 套路复制）。
	switch sub {
	case treasure.SubRepair:
		s.treasureReply(pl, customShowTersureResult, entergen.CustomInt(14))
		return
	case treasure.SubNorAddTaolu:
		s.treasureReply(pl, customTersureNorAddTaolu)
		return
	case treasure.SubCopyTaolu:
		s.treasureReply(pl, customUpdateTersureTaolu)
		return
	}
	ref := s.treasureResolve(pl, view, index)
	if ref == nil {
		s.trace("treasure 688 sub=%d view=%d slot=%d: 不是宝物或规则表不可用 client=%d", sub, view, index, pl.Conn1)
		if sub != treasure.SubGetMaxValue && sub != treasure.SubChangeTaolu {
			s.treasureNotice(pl, "treasure_recast_failed")
		}
		return
	}
	// 面板 diff 要有基线：在任何改动之前建（已穿戴件的词条变化要推 diff）。
	s.ensurePanelBaseline(pl)
	st := &pl.roleState
	traits, ts := ref.traits(st), ref.state(st)
	tables := s.treasureTables()
	level := s.treasureLevel(traits, ref.configID)
	session := &pl.treasure
	// 扣火浣台会删背包行，使其后宝物行的下标前移：扣完必须重新定位再取指针
	//（否则按旧下标写会越界或写错行）。已穿戴件不受影响，重定位是幂等的。
	rebind := func() {
		if r := s.treasureResolve(pl, view, index); r != nil {
			*ref = *r
			traits, ts = ref.traits(st), ref.state(st)
		}
	}
	consume := func(count int32) bool {
		if !s.treasureConsumeFireWash(pl, count) {
			return false
		}
		rebind()
		return true
	}

	switch sub {
	case treasure.SubGetMaxValue:
		maxValues := tables.MaxValues(ts, level)
		values := make([]entergen.CustomValue, 0, len(maxValues))
		for _, value := range maxValues {
			values = append(values, entergen.CustomInt(value))
		}
		s.treasureReply(pl, customShowTersureMaxVal, values...)

	case treasure.SubRefresh:
		// 属性值重制：只重掷数值，扣碎银，写预览 → 515 sub 0。
		if !s.treasureChargeMoney(pl, treasure.ValueResetCost) {
			s.treasureNotice(pl, "treasure_recast_failed")
			return
		}
		props, skills := tables.PreviewResetValues(ts, level)
		rows := treasure.TempRows(props, skills)
		ts.Temp = rows
		session.reset, session.skillReset = nil, nil
		session.valueReset = &treasureValueResetPending{view: view, index: index, props: props, skills: skills}
		frames, err := entergen.TreasureTempFrames(uint32(ref.wire), uint16(ref.slot), rows)
		if err != nil {
			s.trace("treasure reset values: 预览帧编码失败 %s: %v", ref.configID, err)
			return
		}
		s.sendFrames(pl, frames)
		s.treasureReply(pl, customShowTersureResult, entergen.CustomInt(0))

	case treasure.SubSave:
		pending := session.valueReset
		if pending == nil || pending.view != view || pending.index != index {
			s.trace("treasure reset values save view=%d slot=%d: 没有待确认预览", view, index)
			return
		}
		session.valueReset = nil
		ts.RandomProps, ts.RandomSkills = pending.props, pending.skills
		tables.SyncCombat(ts, traits)
		s.treasureRebuild(pl, ref)
		s.sendRoleSave(pl)
		s.treasureReply(pl, customShowTersureResult, entergen.CustomInt(1))

	case treasure.SubUpgrade:
		// 精炼：按当前等级命中规则 → 扣 StuffNum 个火浣台 → 写 QLV/Step/ReqLevel → 516。
		rule, ok := tables.UpgradeRuleFor(level)
		if !ok {
			s.trace("treasure upgrade %s Level=%d has no rule client=%d", ref.configID, level, pl.Conn1)
			s.treasureNotice(pl, "treasure_recast_failed")
			return
		}
		if !consume(rule.StuffNum) {
			s.treasureNotice(pl, "1843", entergen.CustomString("火浣台"), entergen.CustomInt(rule.StuffNum))
			return
		}
		treasure.ApplyUpgrade(ts, traits, rule)
		tables.SyncCombat(ts, traits)
		s.treasureRebuild(pl, ref)
		s.sendRoleSave(pl)
		s.treasureReply(pl, customUpdateTersureUpg)

	case treasure.SubPropLock, treasure.SubPropUnlock:
		row, _ := arg(0)
		if !treasure.SetPropLock(ts, row, sub == treasure.SubPropLock) {
			s.trace("treasure prop lock view=%d slot=%d row=%d: invalid target", view, index, row)
			return
		}
		frame, err := entergen.RecordGridTargetFrame(1, uint32(ref.wire), uint32(ref.slot), entergen.RecordRandomPropIndex(), uint16(row),
			entergen.GridInt(2, uint32(ts.RandomProps[row].Lock)))
		if err != nil {
			s.trace("treasure prop lock grid: %v", err)
			return
		}
		s.sendToClient(pl, frame)
		s.sendRoleSave(pl)
		if sub == treasure.SubPropLock {
			s.treasureReply(pl, customShowTersureResult, entergen.CustomInt(4))
		} else {
			s.treasureReply(pl, customShowTersureResult, entergen.CustomInt(5))
		}

	case treasure.SubLockRefresh:
		// 属性洗炼：保留前 2 条 + 锁定行，其余族重掷 → 预览 → 515 sub 2。
		kept := treasure.KeptProps(ts.RandomProps)
		full := append(append([]rolestate.TreasureProp(nil), kept...), tables.RerollStats(kept)...)
		rows := treasure.TempRows(full, nil)
		ts.Temp = rows
		session.valueReset, session.skillReset = nil, nil
		session.reset = &treasureResetPending{view: view, index: index, props: full}
		frames, err := entergen.TreasureTempFrames(uint32(ref.wire), uint16(ref.slot), rows)
		if err != nil {
			s.trace("treasure refresh: 预览帧编码失败 %s: %v", ref.configID, err)
			return
		}
		s.sendFrames(pl, frames)
		s.treasureReply(pl, customShowTersureResult, entergen.CustomInt(2))

	case treasure.SubSaveLockValue:
		pending := session.reset
		if pending == nil || pending.view != view || pending.index != index {
			s.trace("treasure save view=%d slot=%d without pending preview", view, index)
			return
		}
		session.reset = nil
		ts.RandomProps = pending.props
		tables.SyncCombat(ts, traits)
		s.treasureRebuild(pl, ref)
		s.sendRoleSave(pl)
		s.treasureReply(pl, customShowTersureResult, entergen.CustomInt(7))

	case treasure.SubRefreshSkill:
		// 技能洗炼：按门类从池里掷模板号（池缺失退任意套路），整包该套路全部招式；
		// 扣 1 个火浣台、套路值 +1；预览 = 当前属性行 + 新招式行 → 515 sub 2。
		skillType := int32(treasure.SkillTypeSchool)
		if argType, ok := arg(0); ok {
			skillType = argType
		}
		templateID := int32(0)
		if tpl, ok := tables.RefreshTemplateFor(tables.RefreshPool(skillType), rand.Intn(10000)); ok {
			templateID = tpl
		} else if tpl, ok := tables.AnyTaoluTemplate(); ok {
			templateID = tpl
		}
		rolled, ok := tables.RollTaoluSkillRows(level, templateID, 0)
		if !ok {
			s.trace("treasure skill refresh: 模板=%d 掷不出招式 item=%s", templateID, ref.configID)
			s.treasureNotice(pl, "treasure_recast_failed")
			return
		}
		if !consume(treasure.FireWashPerSkillRecast) {
			s.treasureNotice(pl, "1843", entergen.CustomString("火浣台"), entergen.CustomInt(treasure.FireWashPerSkillRecast))
			return
		}
		ts.TersureTaoLuValue++
		rows := treasure.TempRows(ts.RandomProps, rolled)
		ts.Temp = rows
		session.reset, session.valueReset = nil, nil
		session.skillReset = &treasureSkillResetPending{view: view, index: index, skills: rolled}
		tables.SyncCombat(ts, traits)
		s.treasureRebuild(pl, ref)
		s.sendRoleSave(pl)
		s.treasureReply(pl, customShowTersureResult, entergen.CustomInt(2))

	case treasure.SubSaveSkill:
		pending := session.skillReset
		if pending == nil || pending.view != view || pending.index != index {
			s.trace("treasure skill save view=%d slot=%d: 没有待确认预览", view, index)
			return
		}
		session.skillReset = nil
		treasure.SaveMainSkills(ts, pending.skills)
		tables.SyncCombat(ts, traits)
		s.treasureRebuild(pl, ref)
		s.sendRoleSave(pl)
		s.treasureReply(pl, customShowTersureResult, entergen.CustomInt(3))

	case treasure.SubRecastTaolu:
		// 套路指定：消耗套路值，从该套路的招式段里随机取 4 条 → 515 sub 2。
		templateID, okArg := arg(0)
		if !okArg || templateID <= 0 {
			s.trace("treasure taolu assign view=%d slot=%d 参数无效", view, index)
			s.treasureNotice(pl, "treasure_taolu_reset_failed")
			return
		}
		cost, okCost := tables.AssignCostFor(templateID)
		if !okCost {
			s.treasureNotice(pl, "treasure_taolu_reset_failed")
			return
		}
		if ts.TersureTaoLuValue < cost {
			s.trace("treasure taolu assign: 套路值不足 need=%d have=%d item=%s", cost, ts.TersureTaoLuValue, ref.configID)
			s.treasureNotice(pl, "treasure_taolu_reset_failed")
			return
		}
		rolled, ok := tables.RollTaoluSkillRows(level, templateID, treasure.AssignSkillRows)
		if !ok {
			s.treasureNotice(pl, "treasure_taolu_reset_failed")
			return
		}
		ts.TersureTaoLuValue -= cost
		rows := treasure.TempRows(nil, rolled)
		ts.Temp = rows
		session.reset, session.valueReset = nil, nil
		session.skillReset = &treasureSkillResetPending{view: view, index: index, skills: rolled}
		tables.SyncCombat(ts, traits)
		s.treasureRebuild(pl, ref)
		s.sendRoleSave(pl)
		s.treasureReply(pl, customShowTersureResult, entergen.CustomInt(2))

	case treasure.SubAddTaolu:
		// 副套路开通：只能按顺序开下一槽；按稀有度分档扣火浣台 → 736。
		unlock, okArg := arg(2)
		if !okArg || unlock <= 0 {
			unlock = ts.SecondTaoLuCounts + 1
		}
		if !treasure.AddSecondTaolu(ts, unlock, tables.SecondTaoLuSlots()) {
			s.trace("treasure second taolu: 开通拒绝 view=%d slot=%d 请求槽=%d 已开=%d", view, index, unlock, ts.SecondTaoLuCounts)
			s.treasureNotice(pl, "treasure_add_second_taolu_error")
			return
		}
		cost, okCost := tables.SlotCost(tables.OpenCostTiers(), unlock, tables.StarOf(ts.RandomProps))
		if !okCost || !consume(cost) {
			// 开通已写入但扣费失败：回滚槽数（绝不免费开通）。
			ts.SecondTaoLuCounts = unlock - 1
			ts.SecondTaoLuActive = 0
			s.treasureNotice(pl, "treasure_add_second_taolu_material_error")
			return
		}
		tables.SyncCombat(ts, traits)
		s.treasureRebuild(pl, ref)
		s.sendRoleSave(pl)
		s.treasureReply(pl, customUpdateTersureTaolu)

	case treasure.SubSetSecondTaolu:
		// 副套路指定：校验槽位与古谱限占 → 扣费 → 掷 4 条带槽号的预览行 → 515 sub 15 arg 1。
		taoluNum, okNum := arg(0)
		taoluIndex, okIdx := arg(1)
		if !okNum || taoluNum <= 0 {
			s.treasureNotice(pl, "treasure_add_second_taolu_error")
			return
		}
		if !okIdx || taoluIndex <= 0 {
			taoluIndex = ts.SecondTaoLuActive
		}
		if taoluIndex <= 0 || taoluIndex > ts.SecondTaoLuCounts {
			s.trace("treasure second taolu: 指定拒绝 槽=%d 已开=%d", taoluIndex, ts.SecondTaoLuCounts)
			s.treasureNotice(pl, "treasure_add_second_taolu_error")
			return
		}
		if tables.IsGupu(taoluNum) {
			if gupuSlot := tables.GupuSlotOf(ts.RandomSkills); gupuSlot > 0 && gupuSlot != taoluIndex {
				s.treasureNotice(pl, "treasure_add_second_taolu_error")
				return
			}
		}
		if len(tables.TaoluRows(taoluNum)) == 0 {
			s.treasureNotice(pl, "treasure_add_second_taolu_error")
			return
		}
		if cost, okCost := tables.SlotCost(tables.SetCostTiers(), taoluIndex, tables.StarOf(ts.RandomProps)); okCost {
			if !consume(cost) {
				s.treasureNotice(pl, "treasure_add_second_taolu_material_error")
				return
			}
		}
		rows := tables.PreviewSecondTaolu(level, taoluNum, taoluIndex)
		ts.Temp = rows
		frames, err := entergen.TreasureTempFrames(uint32(ref.wire), uint16(ref.slot), rows)
		if err != nil {
			s.trace("treasure second taolu: 预览帧编码失败 %s: %v", ref.configID, err)
			return
		}
		s.sendFrames(pl, frames)
		s.treasureReply(pl, customShowTersureResult, entergen.CustomInt(15), entergen.CustomInt(1))

	case treasure.SubSaveSecond:
		// 副套路替换：预览行落库并激活该槽 → 515 sub 15 arg 0。
		slot, pendingRows := treasure.SecondTaoluPending(ts.Temp)
		if slot <= 0 || slot > ts.SecondTaoLuCounts {
			s.trace("treasure second taolu: 替换拒绝 view=%d slot=%d 槽=%d 已开=%d", view, index, slot, ts.SecondTaoLuCounts)
			s.treasureNotice(pl, "treasure_add_second_taolu_error")
			return
		}
		treasure.SaveSecondTaolu(ts, slot, pendingRows)
		tables.SyncCombat(ts, traits)
		s.treasureRebuild(pl, ref)
		s.sendRoleSave(pl)
		s.treasureReply(pl, customShowTersureResult, entergen.CustomInt(15), entergen.CustomInt(0))

	case treasure.SubChangeTaolu:
		if _, _, ok := treasure.ChangeSecondTaolu(ts); ok {
			tables.SyncCombat(ts, traits)
			s.treasureRebuild(pl, ref)
			s.sendRoleSave(pl)
		} else {
			s.trace("treasure second taolu: 切换拒绝（还没指定过任何副套路）view=%d slot=%d", view, index)
			s.treasureNotice(pl, "treasure_add_second_taolu_error")
		}

	case treasure.SubStoreSecond, treasure.SubRestoreSecond:
		if sub == treasure.SubStoreSecond {
			ts.SecondTaoLuDisabled = 1
		} else {
			ts.SecondTaoLuDisabled = 0
		}
		tables.SyncCombat(ts, traits)
		s.treasureRebuild(pl, ref)
		s.sendRoleSave(pl)
		s.treasureReply(pl, customRestoreTersureTaolu)
	}
}

// treasureChargeMoney 扣碎银并推余额帧；余额不足不动。
func (s *Server) treasureChargeMoney(pl *Player, cost int32) bool {
	if pl.roleState.Money < int64(cost) {
		return false
	}
	pl.roleState.Money -= int64(cost)
	if frame, err := moneyFrame(pl); err == nil {
		s.sendToClient(pl, frame)
	}
	return true
}

// ---- GM ----

// gmTreasure gm treasure <who> give <configID> [n] | open <view> <slot> <1|2|3> |
// huohuan [n] | info <view> <slot> | reroll <view> <slot> | window <1|2|3|4>。
func (s *Server) gmTreasure(pl *Player, nc net.Conn, fields []string) {
	usage := ">usage: gm treasure <who> give <configID> [n] | open <view> <slot> <1精炼|2重制|3洗炼>\r" +
		">       gm treasure <who> huohuan [n] | info <view> <slot> | reroll <view> <slot>\r" +
		">       gm treasure <who> window <1精炼|2重制|3洗炼|4兑换>（免 view/slot）\r"
	if len(fields) < 3 {
		fmt.Fprint(nc, usage)
		return
	}
	switch fields[2] {
	case "give":
		if len(fields) < 4 {
			fmt.Fprint(nc, usage)
			return
		}
		configID := fields[3]
		amount := 1
		if len(fields) >= 5 {
			if n, err := strconv.Atoi(fields[4]); err == nil && n > 0 && n <= 9999 {
				amount = n
			}
		}
		viewID := 2
		if entry, ok := s.itemCatalogOf().Lookup(configID); ok && entry.ViewID > 0 {
			viewID = entry.ViewID
		}
		item, push, err := s.grantBagItem(pl, configID, amount, viewID)
		if err != nil {
			fmt.Fprintf(nc, ">gm treasure give: %v\r", err)
			return
		}
		for _, f := range push {
			s.sendToClient(pl, f)
		}
		s.sendRoleSave(pl)
		rolled := 0
		if item.Treasure != nil {
			rolled = len(item.Treasure.RandomProps)
		}
		fmt.Fprintf(nc, ">gm treasure give %s: %s x%d → view %d slot %d（权威行 %d 条，saved）\r", pl.Name, configID, amount, viewID, item.Slot, rolled)
	case "huohuan":
		amount := 1
		if len(fields) >= 4 {
			if n, err := strconv.Atoi(fields[3]); err == nil && n > 0 && n <= 9999 {
				amount = n
			}
		}
		item, push, err := s.grantBagItem(pl, treasure.FireWashConfigID, amount, 1)
		if err != nil {
			fmt.Fprintf(nc, ">gm treasure huohuan: %v\r", err)
			return
		}
		fmt.Fprintf(nc, ">gm treasure huohuan: %s ×%d → view 1 slot %d（saved）\r", treasure.FireWashConfigID, amount, item.Slot)
		for _, f := range push {
			s.sendToClient(pl, f)
		}
		s.sendRoleSave(pl)
	case "open":
		if len(fields) < 6 {
			fmt.Fprint(nc, usage)
			return
		}
		view, err1 := strconv.Atoi(fields[3])
		slot, err2 := strconv.Atoi(fields[4])
		kind, _ := strconv.Atoi(fields[5])
		if err1 != nil || err2 != nil || view <= 0 || slot <= 0 {
			fmt.Fprint(nc, usage)
			return
		}
		funcID := int32(tersureFuncUpgrade)
		switch kind {
		case 2:
			funcID = tersureFuncReset
		case 3:
			funcID = tersureFuncRefresh
		}
		s.treasureReply(pl, customShowTersure, entergen.CustomInt(funcID))
		fmt.Fprintf(nc, ">gm treasure open: view %d slot %d → 517 funcID %d\r", view, slot, funcID)
	case "window":
		// 开窗（免 view/slot）：1 精炼 / 2 属性值重制 / 3 洗炼 → 517；4 兑换窗 → 526。
		kind := 0
		if len(fields) >= 4 {
			kind, _ = strconv.Atoi(fields[3])
		}
		if kind == 4 {
			s.treasureReply(pl, customItemExchange)
			fmt.Fprintf(nc, ">gm treasure window: %s → 526 兑换窗\r", pl.Name)
			return
		}
		funcID := int32(0)
		switch kind {
		case 1:
			funcID = tersureFuncUpgrade
		case 2:
			funcID = tersureFuncReset
		case 3:
			funcID = tersureFuncRefresh
		default:
			fmt.Fprint(nc, usage)
			return
		}
		s.treasureReply(pl, customShowTersure, entergen.CustomInt(funcID))
		fmt.Fprintf(nc, ">gm treasure window: %s → 517 funcID %d\r", pl.Name, funcID)
	case "info":
		if len(fields) < 5 {
			fmt.Fprint(nc, usage)
			return
		}
		view, err1 := strconv.Atoi(fields[3])
		slot, err2 := strconv.Atoi(fields[4])
		if err1 != nil || err2 != nil {
			fmt.Fprint(nc, usage)
			return
		}
		ref := s.treasureResolve(pl, int32(view), int32(slot))
		if ref == nil {
			fmt.Fprint(nc, ">gm treasure info: 不是宝物 / 规则表不可用\r")
			return
		}
		st := &pl.roleState
		ts := ref.state(st)
		fmt.Fprintf(nc, ">%s view=%d slot=%d level=%d 套路值=%d 稀有度=%d 副套路 已开=%d 激活=%d 封存=%d\r",
			ref.configID, view, slot, s.treasureLevel(ref.traits(st), ref.configID), ts.TersureTaoLuValue, ts.Star,
			ts.SecondTaoLuCounts, ts.SecondTaoLuActive, ts.SecondTaoLuDisabled)
		fmt.Fprintf(nc, ">属性行: %s\r", treasurePropsText(ts.RandomProps))
		fmt.Fprintf(nc, ">招式行: %s\r", treasureSkillsText(ts.RandomSkills))
		fmt.Fprintf(nc, ">战斗轨 Props=%v 每击伤害=%v\r", ref.traits(st).Props, s.treasureTables().CombatSkillAdds(ts))
	case "reroll":
		if len(fields) < 5 {
			fmt.Fprint(nc, usage)
			return
		}
		view, err1 := strconv.Atoi(fields[3])
		slot, err2 := strconv.Atoi(fields[4])
		if err1 != nil || err2 != nil {
			fmt.Fprint(nc, usage)
			return
		}
		ref := s.treasureResolve(pl, int32(view), int32(slot))
		if ref == nil {
			fmt.Fprint(nc, ">gm treasure reroll: 不是宝物 / 规则表不可用\r")
			return
		}
		s.ensurePanelBaseline(pl)
		tables := s.treasureTables()
		tables.Apply(ref.configID, ref.traits(&pl.roleState))
		s.treasureRebuild(pl, ref)
		s.sendRoleSave(pl)
		fmt.Fprintf(nc, ">gm treasure reroll: %s 重掷 %d 条（saved）\r", ref.configID, len(ref.state(&pl.roleState).RandomProps))
	}
}

func treasurePropsText(props []rolestate.TreasureProp) string {
	parts := make([]string, 0, len(props))
	for _, p := range props {
		parts = append(parts, fmt.Sprintf("%d:%.0f", p.ID, p.Value)+(map[bool]string{true: "(锁)", false: ""}[p.Lock != 0]))
	}
	return strings.Join(parts, " ")
}

func treasureSkillsText(skills []rolestate.TreasureSkill) string {
	parts := make([]string, 0, len(skills))
	for _, sk := range skills {
		parts = append(parts, fmt.Sprintf("%d:%.0f/%d", sk.ID, sk.Value, sk.TaoLuType))
	}
	return strings.Join(parts, " ")
}

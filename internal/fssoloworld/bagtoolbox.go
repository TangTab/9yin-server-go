package fssoloworld

// bagtoolbox.go 背包扩容包（script=Bag、ItemType=31：优质物品包/玉匣子/收藏箱/
// 任务包）受理链。口径＝官服大号登录抓包（2026-12-01，资料\大号登陆.pcapng；
// 模型与算术见 rolestate/baganchor.go，行见 entergen/baganchor.go）：
//
//   - 格数＝share/rule/newtoolbox.ini [BagCapacity] 按包行 **Level** 档
//     （0=2..8=18..11=24——desc 文案「扩展出18格」与 Level=8 同源）；
//   - 扩哪页＝包行 ViewID（存取页与扩展页恒同页）；ItemType=48 的包官服走
//     另一组扩展格视图（175…），本链不受理；
//   - 计时两种：按天的包（ValidTime×ValidType=2）绝对到期；按小时的包（无
//     ValidTime）总时长＝物品表 MaxHardiness 小时、**只算在线时间**（存档时
//     折算、读档后重新起算；服务端崩溃丢当次在线时长）。**同页第二个包各占
//     一个扩展格、不叠加**（官服建号-05-轻功 +74.816/+75.467：两个 SC_ITEMBAG
//     落格 1=19..36、格 2=55..72；用户 12-01 真机裁决「放两个而不是叠加」）；
//   - 过期锚点**不移除**：照发（Hardness 0）、继续占位；客户端把它显示成
//     打叉的格子，里面的物品能拿出不能原地用；范围腾空后客户端自动发
//     msg34 [34, 扩展页视图号, 格, 1]，本链据此删锚点腾位（未过期/范围内
//     还有物品拒收）；
//   - 两条落锚入口：msg31 右击使用（itemuse.go）与 msg30 拖入扩展格
//     （equip.go → moveBagPackToExt）。官服右键放包走的也是 msg30（+74.780
//     `30 2 12 3 1`、+75.467 `30 2 11 3 2`，0.7s 一个、目标格自动递增，周围
//     没有任何别的上行）——客户端引擎对 ItemType=31 的包右键直接发移动；它
//     认的是背包行上的 ViewID/Hardiness 等整行属性（BagPackSource 钩子），
//     最小行右键零上行；
//   - 取下＝msg30 从扩展页拖回同分类页背包页（moveBagPackFromExt）：锚点
//     范围内已腾空且未过期才受理，包作为逐件实例行入包、剩余时长记在行上
//     （PackRemain），再次落锚从剩余续算；过期锚点的出路是客户端腾空后自动
//     msg34 删除，不取下。官服取下无抓包样本（12-02 真机 `30 122 1 121 13`
//     当时被当「未知背包页」忽略），帧序按落锚的逆：删锚点行 → 入包行。
//   - 背包页上的包行＝官服整行（S #2778：TextureType/ViewID/ColorLevel/ArtPack/
//     ValidTime/ValidType/IsMarketItem/Level/Hardiness/MaxHardiness），四个分类页
//     同形，由 entergen.bagPackViewRow 出。
//
// 未接余量：过期包的修理（repairaddbag.ini；客户端 repair_new_byself）；
// 扩展格内物品的存放受理（msg30 目标格>BaseCap 的移动仍按越界拒——过期包
// 范围内物品「能拿出」靠的是客户端直接捡起，落到服务端就是背包页内/页间
// 移动）；FreeBagSlot 仍按 1..90 分配（发放入基础 18 格之外不受锚点约束）。

import (
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/itemdata"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

const (
	bagPackItemType     = 31 // 扩容包的物品类型（ItemType=48 的「特制包」另走 175 视图族）
	bagPackValidTypeDay = 2  // ValidType=2＝按天计时（下线仍计）
)

var (
	bagToolboxMu    sync.Mutex
	bagToolboxTried string
	bagToolboxSlots map[int]int // [BagCapacity] 档位 → 格数
	bagToolboxCap   int         // 每页扩展格数（AddToolBoxCap，钳到扩展页容量）
)

// bagToolboxOf 扩容配置（进程级缓存，bookGateOf 同款模式）。
func bagToolboxOf() (map[int]int, int) {
	roots := skillDataRoots()
	key := strings.Join(roots, "\x00")
	bagToolboxMu.Lock()
	defer bagToolboxMu.Unlock()
	if key != bagToolboxTried {
		bagToolboxTried = key
		bagToolboxSlots, bagToolboxCap = nil, clampBagExtCap(2)
		for _, root := range roots {
			raw, err := res.ReadFile(filepath.Join(root, "share", "rule", "newtoolbox.ini"))
			if err != nil {
				continue
			}
			slots, extCap := parseBagToolbox(raw)
			if len(slots) > 0 {
				bagToolboxSlots, bagToolboxCap = slots, clampBagExtCap(extCap)
				break
			}
		}
	}
	return bagToolboxSlots, bagToolboxCap
}

// clampBagExtCap 扩展格数钳到扩展页容量（entergen 建扩展页 cap=2：配置若
// 更大，多出的锚点没有行位可放）。
func clampBagExtCap(extCap int) int {
	if extCap > entergen.BagExtSlotCapacity() {
		return entergen.BagExtSlotCapacity()
	}
	return extCap
}

// parseBagToolbox [Capacity] AddToolBoxCap + [BagCapacity] 档位表。
func parseBagToolbox(raw []byte) (map[int]int, int) {
	slots, extCap := map[int]int{}, 2
	_ = fskit.ParseItems(raw, func(sec, key, value string) error {
		switch sec {
		case "Capacity":
			if key == "AddToolBoxCap" {
				extCap = atoiPositive(value, 2)
			}
		case "BagCapacity":
			// 档位键 0..11（0 档＝2 格也有效）；值须为正，非数字键跳过。
			level, numeric := 0, key != ""
			for _, c := range key {
				if c < '0' || c > '9' {
					numeric = false
					break
				}
				level = level*10 + int(c-'0')
			}
			if boost := atoiPositive(value, 0); numeric && boost > 0 {
				slots[level] = boost
			}
		}
		return nil
	})
	return slots, extCap
}

func atoiPositive(value string, fallback int) int {
	n := 0
	for _, c := range strings.TrimSpace(value) {
		if c < '0' || c > '9' {
			return fallback
		}
		n = n*10 + int(c-'0')
	}
	if n <= 0 {
		return fallback
	}
	return n
}

// bagPackProfile 一个扩容包落锚要用的全部模板数据（随物品目录取，落锚时入档）。
type bagPackProfile struct {
	page, boost int

	itemType, colorLevel, level     int
	logicPack, artPack, textureType int
	isMarketItem, maxHardiness      int
	validTime, validType            int // 按天的包才非零
}

// bagPackProfileOf 受理范围内的扩容包模板（script=Bag、ItemType=31、Level 档
// 在表内、页 1..4）；否则 ok=false。
func (s *Server) bagPackProfileOf(def *itemdata.Definition) (bagPackProfile, bool) {
	return bagPackProfileOfDef(def)
}

// bagPackProfileOfDef bagPackProfileOf 的无宿主版（钩子/行帧用）。
func bagPackProfileOfDef(def *itemdata.Definition) (bagPackProfile, bool) {
	var profile bagPackProfile
	if def.Script() != "Bag" || def.Int("ItemType") != bagPackItemType {
		return profile, false
	}
	slots, _ := bagToolboxOf()
	page := def.Int("ViewID")
	if page < 1 || page > 4 {
		return profile, false
	}
	boost := slots[def.Int("Level")]
	if boost <= 0 {
		return profile, false
	}
	profile = bagPackProfile{
		page: page, boost: boost,
		itemType: bagPackItemType, colorLevel: def.Int("ColorLevel"), level: def.Int("Level"),
		logicPack: def.Int("LogicPack"), artPack: def.Int("ArtPack"), textureType: def.Int("TextureType"),
		isMarketItem: def.Int("IsMarketItem"), maxHardiness: def.Int("MaxHardiness"),
	}
	if def.Int("ValidType") == bagPackValidTypeDay && def.Int("ValidTime") > 0 {
		// 按天的包：总时长按天数折小时（官服行 MaxHardiness=720＝30×24）。
		profile.validTime, profile.validType = def.Int("ValidTime"), def.Int("ValidType")
		if profile.maxHardiness <= 0 {
			profile.maxHardiness = profile.validTime * 24
		}
	}
	return profile, true
}

// bagPackRowSource entergen.BagPackSource 钩子：背包页上的扩容包行要带的模板
// 字段（受理范围内的包才 ok——Level 档不在表内的包照最小行）。
func bagPackRowSource(configID string) (entergen.BagPackStatic, bool) {
	var static entergen.BagPackStatic
	catalog := resolveItemCatalog(nil)
	if catalog == nil {
		return static, false
	}
	def, ok := catalog.Definition(configID)
	if !ok {
		return static, false
	}
	profile, ok := bagPackProfileOfDef(def)
	if !ok {
		return static, false
	}
	return entergen.BagPackStatic{
		ItemType: profile.itemType, TextureType: profile.textureType, ViewID: profile.page, ColorLevel: profile.colorLevel,
		LogicPack: profile.logicPack, ArtPack: profile.artPack,
		ValidTime: profile.validTime, ValidType: profile.validType,
		IsMarketItem: profile.isMarketItem, Level: profile.level, MaxHardiness: profile.maxHardiness,
	}, true
}

// bagPackBoostOf 扩容包的格数（非受理范围的包 0）——itemuse.go 的受理闸。
func (s *Server) bagPackBoostOf(def *itemdata.Definition) int {
	profile, ok := s.bagPackProfileOf(def)
	if !ok {
		return 0
	}
	return profile.boost
}

// bagPackPageOf 扩容包扩哪页（包行 ViewID 1..4；0=无效）。
func bagPackPageOf(def *itemdata.Definition) int {
	if page := def.Int("ViewID"); page >= 1 && page <= 4 {
		return page
	}
	return 0
}

// freeBagAnchorSlot 页内首个没被占的扩展格（过期锚点也算占——官服口径：要
// 先腾空、由客户端发 msg34 删掉才让位）；全满 0。want>0 且空着就用它（拖入
// 时客户端点的格），否则首个空格。
func freeBagAnchorSlot(anchors []rolestate.BagAnchor, page, extCap, want int) int {
	taken := map[int]bool{}
	for _, anchor := range anchors {
		if anchor.Page == page {
			taken[anchor.Slot] = true
		}
	}
	if want >= 1 && want <= extCap && !taken[want] {
		return want
	}
	for slot := 1; slot <= extCap; slot++ {
		if !taken[slot] {
			return slot
		}
	}
	return 0
}

// bagAnchorFeasible 落锚可行性（效果预检用，防「受理后无效果＝扣件白吃」）：
// 该页有空扩展格（每个包各占一格，不叠加）。
func (s *Server) bagAnchorFeasible(pl *Player, def *itemdata.Definition, page int) bool {
	profile, ok := s.bagPackProfileOf(def)
	if !ok || profile.page != page {
		return false
	}
	_, extCap := bagToolboxOf()
	return freeBagAnchorSlot(pl.roleState.BagAnchors, page, extCap, 0) != 0
}

// applyBagAnchor 落锚（msg31/拖入共用）：占一个空扩展格（wantSlot＝客户端拖入
// 时点的格，0＝首个空格）。ok=false＝无效果（页不符/扩展格已满/落位帧编码失败
// 已回滚），调用方不扣件。UID/Bind 继承背包里的那个包（官服行 UniqueID＝实例号）。
// 只改内存态并返回更新帧——**不存档**，调用方把扣件等状态改完后再统一
// sendRoleSave（落锚先于扣件存档会把包留在档里）。调用方在事件循环上。
//
// 帧方言：官服建号-05-轻功抓包 +74.816 帧序（0x18 行 → BeginPos → EndPos →
// 〔按天〕BeginTime → LeftTime，都是单属性帧，不预清）；格位窗口按扩展格号固定
// （格 2 的包 55..72，官服 +75.467）。
func (s *Server) applyBagAnchor(pl *Player, item rolestate.BagItem, def *itemdata.Definition, page, wantSlot int) ([][]byte, bool) {
	profile, ok := s.bagPackProfileOf(def)
	if !ok || profile.page != page {
		return nil, false
	}
	st := &pl.roleState
	_, extCap := bagToolboxOf()
	slot := freeBagAnchorSlot(st.BagAnchors, page, extCap, wantSlot)
	if slot == 0 {
		s.trace("bag toolbox: %s 扩展格已满（页 %d；过期包要先腾空由客户端删除）client=%d",
			def.ID(), page, pl.Conn1)
		return nil, false
	}
	now := time.Now().Unix()
	anchor := rolestate.BagAnchor{
		Page: page, Slot: slot, ConfigID: def.ID(), Boost: profile.boost,
		UID: item.UID, Bind: item.Bind,
		ItemType: profile.itemType, ColorLevel: profile.colorLevel, Level: profile.level,
		LogicPack: profile.logicPack, ArtPack: profile.artPack, TextureType: profile.textureType,
		IsMarketItem: profile.isMarketItem, MaxHardiness: profile.maxHardiness,
		ValidTime: profile.validTime, ValidType: profile.validType,
	}
	if anchor.UID == "" {
		anchor.UID = st.NewItemUID(now)
	}
	switch {
	case profile.validTime > 0:
		anchor.Begin = now
		anchor.Expires = now + int64(profile.validTime)*86400
		// 取下再放回的包（moveBagPackFromExt 记在行上的计时）：按天记的是
		// 绝对到期原值，原样归还——取下放背包里的日子不豁免。
		if expire := item.PackRemain; expire > now {
			anchor.Expires = expire
		}
	case profile.maxHardiness > 0:
		total := int64(profile.maxHardiness) * 3600
		anchor.RemainSec, anchor.CountSince = total, now
		if remain := item.PackRemain; remain > 0 && remain < total {
			anchor.RemainSec = remain // 按小时记的是剩余在线秒，从这续算
		}
	}
	st.BagAnchors = append(st.BagAnchors, anchor)
	index := len(st.BagAnchors) - 1
	frames, err := entergen.BagAnchorPlaceFrames(st.BagAnchors[index], now)
	if err != nil {
		st.BagAnchors = st.BagAnchors[:index] // 回滚：不留一个客户端看不到的锚点
		s.trace("bag toolbox: 落位帧编码失败，已回滚 %s: %v", def.ID(), err)
		return nil, false
	}
	s.trace("bag toolbox: %s 落锚 页%d 格%d +%d 格 client=%d", def.ID(), page, slot, profile.boost, pl.Conn1)
	s.scheduleAnchorTick(pl)
	return frames, true
}

// deleteBagAnchor msg34 打在扩展页上（客户端在过期包范围腾空后自动发）：只有
// **已过期且范围内没有物品**的锚点可删——删行帧 0x19，存档。
func (s *Server) deleteBagAnchor(pl *Player, page, slot int) {
	st := &pl.roleState
	index := -1
	for i := range st.BagAnchors {
		if st.BagAnchors[i].Page == page && st.BagAnchors[i].Slot == slot {
			index = i
			break
		}
	}
	if index < 0 {
		s.trace("bag toolbox: 扩展页 %d 格 %d 无锚点 client=%d", page, slot, pl.Conn1)
		return
	}
	now := time.Now().Unix()
	anchor := st.BagAnchors[index]
	if !anchor.Expired(now) {
		s.trace("bag toolbox: %s 未过期，扩展页删除拒收 client=%d", anchor.ConfigID, pl.Conn1)
		return
	}
	for _, item := range st.BagItems {
		if item.ViewID == page && anchor.Covers(item.Slot) {
			s.trace("bag toolbox: %s 范围 %d..%d 内还有 %s（格 %d），扩展页删除拒收 client=%d",
				anchor.ConfigID, anchor.BeginPos(), anchor.EndPos(), item.ConfigID, item.Slot, pl.Conn1)
			return
		}
	}
	st.BagAnchors = append(st.BagAnchors[:index], st.BagAnchors[index+1:]...)
	s.scheduleAnchorTick(pl)
	s.sendFrames(pl, [][]byte{entergen.BagAnchorRemoveFrames(page, slot)})
	s.sendRoleSave(pl)
	s.trace("bag toolbox: 删过期锚点 %s 页%d 格%d client=%d", anchor.ConfigID, page, slot, pl.Conn1)
}

// scheduleAnchorTick 记下「下一次该推属性更新」的时刻（全部锚点里最早的那个），
// 供 combatTick 到点投回事件循环（anchorTick）。事件循环上调用。
func (s *Server) scheduleAnchorTick(pl *Player) {
	if !pl.haveRoleState {
		pl.anchorDeadline.Store(0)
		return
	}
	pl.anchorDeadline.Store(rolestate.NextBagAnchorChange(pl.roleState.BagAnchors, time.Now().Unix()))
}

// anchorTick 到点刷新：到了更新时刻的计时锚点各推一帧属性更新（按天＝LeftTime
// 剩余秒，每 60 秒一次；按小时＝Hardness，剩余整小时变化时），再排下一次。
// 事件循环上调用；now 显式传入（测试可定）。
func (s *Server) anchorTick(pl *Player, now int64) {
	if pl.State != PlOnline || !pl.haveRoleState {
		return
	}
	var frames [][]byte
	for _, anchor := range pl.roleState.BagAnchors {
		if !anchor.Due(now) {
			continue
		}
		updates, err := entergen.BagAnchorUpdateFrames(anchor, now)
		if err != nil {
			s.trace("bag toolbox: 锚点更新帧编码失败: %v", err)
			continue
		}
		frames = append(frames, updates...)
	}
	s.sendFrames(pl, frames)
	s.scheduleAnchorTick(pl)
}

// moveBagPackToExt msg30 拖入扩展格 / 右键放包（dstView∈{3,122,124,126}；官服
// 右键也是这条上行）：扩容包落锚＋扣件；非扩容包/页不符/无效果零应答。锚位
// 取客户端点的格（空着才用），否则首个空格；同页第二个包另占一格、不叠加。
func (s *Server) moveBagPackToExt(pl *Player, srcView, srcSlot, dstView, dstSlot int32) {
	st := &pl.roleState
	srcPage := bagViewIDOfWire(srcView)
	dstPage := entergen.BagExtPageOf(uint16(dstView))
	if srcPage == 0 || dstPage == 0 {
		s.trace("bag toolbox: 拖入扩展格视图异常 %d→%d client=%d", srcView, dstView, pl.Conn1)
		return
	}
	index := bagRowIndex(st, srcPage, int(srcSlot))
	if index < 0 {
		s.trace("bag toolbox: 背包 %d.%d 无件 client=%d", srcPage, srcSlot, pl.Conn1)
		return
	}
	item := st.BagItems[index]
	def, ok := s.itemCatalogOf().Definition(item.ConfigID)
	if !ok {
		s.trace("bag toolbox: %s 无模板行，扩展格拒收 client=%d", item.ConfigID, pl.Conn1)
		return
	}
	profile, ok := s.bagPackProfileOf(def)
	if !ok {
		s.trace("bag toolbox: %s 非受理范围的扩容包（ItemType≠31 或 Level 档不在表内），扩展格拒收 client=%d",
			item.ConfigID, pl.Conn1)
		return
	}
	if profile.page != dstPage {
		s.trace("bag toolbox: %s 应扩页 %d，拖入页 %d 拒收 client=%d", item.ConfigID, profile.page, dstPage, pl.Conn1)
		return
	}
	if !s.bagAnchorFeasible(pl, def, dstPage) {
		s.trace("bag toolbox: %s 无效果（扩展格已满），拖入拒收 client=%d", item.ConfigID, pl.Conn1)
		return
	}
	frames, ok := s.applyBagAnchor(pl, item, def, dstPage, int(dstSlot))
	if !ok {
		return
	}
	s.sendFrames(pl, s.consumeItemFrame(pl, index, srcView, srcSlot)) // 堆叠/删行对与 msg31 同一条扣件路径
	s.sendFrames(pl, frames)
	s.sendRoleSave(pl) // 扣件之后：档里锚点在、包不在
	s.trace("bag toolbox: 拖入 %s → 扩展页 %d client=%d", item.ConfigID, dstPage, pl.Conn1)
}

// moveBagPackFromExt msg30 从扩展页拖回背包页（取下扩容包，srcView∈{3,122,
// 124,126}）：范围内已腾空且未过期的锚点才受理——删锚点行（0x19 扩展页）、包
// 作为逐件实例行入包（不走叠堆：UID/剩余随行）、剩余时长记在行上 PackRemain。
// 过期锚点拒收（客户端腾空后自动 msg34 删）；放回页须与锚点同分类页（包行
// ViewID 即扩哪页）。事件循环上调用。
func (s *Server) moveBagPackFromExt(pl *Player, srcView, srcSlot, dstView, dstSlot int32) {
	st := &pl.roleState
	page := entergen.BagExtPageOf(uint16(srcView))
	dstPage := bagViewIDOfWire(dstView)
	if page == 0 || dstPage == 0 || dstPage != page {
		s.trace("bag toolbox: 取下视图异常 %d→%d（目标须同分类页的背包页）client=%d",
			srcView, dstView, pl.Conn1)
		return
	}
	index := -1
	for i := range st.BagAnchors {
		if st.BagAnchors[i].Page == page && st.BagAnchors[i].Slot == int(srcSlot) {
			index = i
			break
		}
	}
	if index < 0 {
		s.trace("bag toolbox: 扩展页 %d 格 %d 无锚点 client=%d", page, srcSlot, pl.Conn1)
		return
	}
	now := time.Now().Unix()
	anchor := st.BagAnchors[index]
	if anchor.Expired(now) {
		s.trace("bag toolbox: %s 已过期（范围腾空后客户端自动删），取下拒收 client=%d",
			anchor.ConfigID, pl.Conn1)
		return
	}
	for _, item := range st.BagItems {
		if item.ViewID == page && anchor.Covers(item.Slot) {
			s.trace("bag toolbox: %s 范围 %d..%d 内还有 %s（格 %d），取下拒收 client=%d",
				anchor.ConfigID, anchor.BeginPos(), anchor.EndPos(), item.ConfigID, item.Slot, pl.Conn1)
			return
		}
	}
	slot := s.resolveBagSlot(pl, st, dstPage, int(dstSlot), anchor.ConfigID, "bag toolbox 取下")
	if slot == 0 {
		return
	}
	// 携带的计时（不计时包 0：行 Hardiness 回落模板满额）：按天记绝对到期
	// 原值（再放回原样归还）、按小时记剩余在线秒（在背包里不消耗）。
	packRemain := anchor.RemainSeconds(now)
	if anchor.ValidTime > 0 {
		packRemain = anchor.Expires
	}
	st.BagAnchors = append(st.BagAnchors[:index], st.BagAnchors[index+1:]...)
	item := rolestate.BagItem{
		Slot: slot, ConfigID: anchor.ConfigID, ItemType: anchor.ItemType,
		Amount: 1, ViewID: dstPage, UID: anchor.UID, Bind: anchor.Bind,
		MaxAmount:  1, // 官服包行 MaxAmount=1（逐件实例）
		PackRemain: packRemain,
	}
	st.BagItems = append(st.BagItems, item)
	push, err := entergen.BagItemPushFrames(item)
	if err != nil { // 回滚：不留看不到行的半改状态
		st.BagItems = st.BagItems[:len(st.BagItems)-1]
		st.BagAnchors = slices.Insert(st.BagAnchors, index, anchor)
		s.trace("bag toolbox: 取下入包帧编码失败，已回滚 %s: %v", anchor.ConfigID, err)
		return
	}
	s.scheduleAnchorTick(pl)
	s.sendToClient(pl, entergen.BagAnchorRemoveFrames(page, int(srcSlot)))
	for _, frame := range push {
		s.sendToClient(pl, frame)
	}
	s.sendRoleSave(pl)
	s.trace("bag toolbox: 取下 %s 页%d 格%d → 背包 %d.%d（计时 %d）client=%d",
		anchor.ConfigID, page, srcSlot, dstPage, slot, item.PackRemain, pl.Conn1)
}

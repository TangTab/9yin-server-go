package fssoloworld

// mount.go 新坐骑（NewRide）服务端：激活（31 → m240 → 266[1]）、勾选（266[2]）、
// 宝箱激活（266[3]）、上马（266[4] / m211 'riding_start'）、下马与强制下马、
// 骑术（m961）、时效结算。设计书 docs/combat/坐骑系统模型设计书.md §七~§九；
// 官服帧序取证：资料\初始账号登陆-任务-入门 8032 线（附录 A）。
//
// 与参考仓的差异（设计书 §十二，不照搬）：上马是 riding_start 技能施放（受理簇
// ＋约 1.75s 后帧组），不是 243 开关；骑乘态＝buf_riding_01（首个空闲槽＋m169，
// 槽串 0 到期）；激活道具被消耗（0x19）；CurRiderType 只在变化时发、下马不清。
//
// 裁决按建议面（设计书 §十三）：A2 已拥有同号再吃零应答不叠加；A3 切图重入
// 一律按官服样本挂 3 秒禁骑后下马（禁骑区数据缺）；A5 上马取「勾选且有时效」
// 行序最前一个；A6 骑术加速数值无数据来源（属性包 6784 缺），只发帧序与 buff，
// 不改 MountRunSpeedAdd / MoveSpeed；A7 骑乘中再按坐骑键 m707[9032]；A8 上马
// 延迟 1750ms 常量；A9 冲锋 buff 按 10 秒 LifeTime 到期。

import (
	"strings"
	"sync"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/itemdata"
	"github.com/lizhanyin/9yin-server-go/internal/mountdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
)

// 骑乘常量。
const (
	rideStartSkill     = "riding_start"
	rideDismountPrefix = "riding_dismount"
	rideJiben          = "riding_jiben"
	rideChongfeng      = "riding_chongfeng"
	buffRiding01       = "buf_riding_01"
	buffRidingSpurt01  = "buf_riding_spurt01"
	buffRidingSpurt03  = "buf_riding_spurt03"
	buffForbidRide     = "buff_forbid_ride"
	// rideMountAction 上马动作（Flow [51367] HitAction；m20 第二值）。
	rideMountAction = "CS_single_mz2"
	// 文案键。
	rideTipGained     = "new_ride_sys_info_005"
	rideTipNoMount    = "sys_newride_condition003"
	rideTipZoneLimit  = "1151"
	rideTipForbidZone = "11617"
	rideTipCooldown   = "9009"
	// rideResultRejected 骑乘被拒的 m707 结果码（官服 9032）。
	rideResultRejected = 9032
	// rideItemCoolCategory / MS 新式坐骑道具的冷却（tool_item 全员 24044/20s）。
	rideItemCoolCategory = 24044
)

var (
	// rideMountDelayMS 上马受理到帧组的延迟（官服四次样本 1.66~1.75s；事件包
	// LockBuffTime=1900 与之差约 150ms 来源不明，取 1750 常量，A8）。
	rideMountDelayMS = rule.Int("Mount", "MountDelay", "MS", 1750, "上马受理到帧组的延迟（官服四次样本 1.66~1.75s；事件包 LockBuffTime=1900 与之差约 150ms 来源不明，取 1750 常量，A8）")
	// rideForbidMS 禁骑 buff 时长（buff_new LifeTime=3000）。
	rideForbidMS = rule.Int("Mount", "ForbidTime", "MS", 3000, "禁骑 buff 时长（buff_new LifeTime=3000）")
	// rideSpurtLifeMS spurt01 / spurt03 的 buff_new LifeTime=10000（A9：冲锋
	// buff 观测 3 秒被摘的前因是一次跳跃，首版按表值到期）。
	rideSpurtLifeMS = rule.Int("Mount", "SpurtLifeTime", "MS", 10000, "spurt01 / spurt03 的 buff_new LifeTime=10000（A9：冲锋 buff 观测 3 秒被摘的前因是一次跳跃，首版按表值到期）")
	// rideChongfengStageMS 冲锋起手时长（Flow [1377] PrepareTime=1200＋锁态
	// 收尾；官服样本 CurSkillID → m205 相隔 1.35s）。
	rideChongfengStageMS = rule.Int("Mount", "ChongfengStageTime", "MS", 1300, "冲锋起手时长（Flow [1377] PrepareTime=1200＋锁态收尾；官服样本 CurSkillID → m205 相隔 1.35s）")
	// rideBuffLifeMS 骑乘 buff 的服务端生命期（无到期方言——显式摘除驱动；
	// 给一个远期值只作兜底）。
	rideBuffLifeMS = rule.Duration("Mount", "BuffLifeTime", "MS", 365*24*time.Hour, "骑乘 buff 的服务端生命期（无到期方言——显式摘除驱动；给一个远期值只作兜底）")
	rideItemCoolMS = rule.Int("Mount", "ItemCoolDown", "MS", 20000, "坐骑道具的冷却")
)

// rideSession 骑乘会话态（Player.ride；连接生命周期，不落库——登录不上马，
// 官服骑乘态不跨会话）。只在事件循环上读写，不加锁。
type rideSession struct {
	mounted bool
	artPack int32
	casting bool // riding_start 已受理、帧组未下（1750ms 窗内）
	// forbidActive 切图重入的禁骑 3 秒窗（窗内不再触发第二次）。
	forbidActive bool
	// lastRiderType 上次下发的 CurRiderType（官服只在变化时发；下马不清零，
	// 会话内记忆）。
	lastRiderType int32
	// pending 31 → 等 266[1] 确认的坐骑道具（configID 不变才受理确认）。
	pending *mountPending
}

// mountPending 一次右键坐骑道具的登记。
type mountPending struct {
	configID string
	view     int32
	slot     int32
}

// ---- 目录 ----

var (
	mountCatalogOnce sync.Once
	mountCatalogSet  *mountdata.Catalog
)

// mountCatalogOf 进程级坐骑目录（首个有产物的数据根胜出；缺席 nil 只 trace 一次）。
func (s *Server) mountCatalogOf() *mountdata.Catalog {
	mountCatalogOnce.Do(func() {
		for _, root := range skillDataRoots() {
			catalog, err := mountdata.Load(root)
			if err != nil {
				s.trace("mount catalog: %s: %v", root, err)
				continue
			}
			mountCatalogSet = catalog
			s.trace("mount catalog loaded from %s (mounts=%d chests=%d)",
				root, catalog.Count(), len(mountChestIDs(catalog)))
			break
		}
	})
	return mountCatalogSet
}

func mountChestIDs(c *mountdata.Catalog) []int32 {
	var out []int32
	for _, art := range c.ArtPacks() {
		if _, ok := c.ChestOf(art); ok {
			out = append(out, art)
		}
	}
	return out
}

// ---- 道具面 ----

// mountItemSpec 一件新式坐骑道具的取值面。
type mountItemSpec struct {
	configID  string
	artPack   int32
	validDays int32 // Permanent（-99）当 ValidTime 缺席 / 非正
}

// mountItemOf 是不是新式坐骑道具（script=Mount 且 IsNewRideItem=1 且有 ArtPack）。
func mountItemOf(def *itemdata.Definition) *mountItemSpec {
	if def == nil || def.Script() != "Mount" || def.Int("IsNewRideItem") != 1 {
		return nil
	}
	art := int32(def.Int("ArtPack"))
	if art <= 0 {
		return nil
	}
	days := int32(def.Int("ValidTime"))
	if !def.Has("ValidTime") || days <= 0 {
		days = mountdata.Permanent
	}
	return &mountItemSpec{configID: def.ID(), artPack: art, validDays: days}
}

// handleMountItemUse msg 31 的坐骑道具分流：只回 m240 [1, 坐骑号, 天数] 弹确认
// 窗（不读条、不扣件、不锁行——官服 438.060 / 444.929 两次右击都只此一帧）；
// 等 266[1] 确认。坐骑号不在目录（部署根 new_ride.ini 旧一代缺的 6 个号）→
// 零应答＋trace。
func (s *Server) handleMountItemUse(pl *Player, index int, view, slot int32, def *itemdata.Definition) {
	spec := mountItemOf(def)
	catalog := s.mountCatalogOf()
	if spec == nil || catalog == nil {
		return
	}
	if _, ok := catalog.Lookup(spec.artPack); !ok {
		s.trace("mount: %s 的 ArtPack %d 不在 new_ride.ini（部署根旧一代？）client=%d",
			def.ID(), spec.artPack, pl.Conn1)
		return
	}
	pl.ride.pending = &mountPending{configID: def.ID(), view: view, slot: slot}
	b := newFrameBuilder(pl)
	b.custom(240, entergen.CustomInt(1), entergen.CustomInt(spec.artPack), entergen.CustomInt(spec.validDays))
	s.sendFrames(pl, b.frames)
	s.trace("mount: %s 弹激活确认（art=%d days=%d）client=%d", def.ID(), spec.artPack, spec.validDays, pl.Conn1)
}

// ---- C2S 266 ----

// handleNewRide C2S 266 [266, sub, ...]：1 确认激活 / 2 勾选 / 3 宝箱 / 4 上马。
func (s *Server) handleNewRide(pl *Player, message entergen.CustomInbound) {
	if len(message.Values) < 2 {
		return
	}
	sub, ok := message.Values[1].ExactInt32()
	if !ok {
		return
	}
	switch sub {
	case 1:
		s.mountConfirmActivation(pl)
	case 2:
		if len(message.Values) < 4 {
			return
		}
		// [2, 坐骑号, 0|1]——勾选值客户端发的是 Lua 裸数字（线上 f32 1.0），
		// ExactInt32 收得起整数与整值浮点。
		art, okArt := message.Values[2].ExactInt32()
		on, okOn := message.Values[3].ExactInt32()
		if !okArt || !okOn {
			return
		}
		s.mountToggleSelect(pl, art, on != 0)
	case 3:
		if len(message.Values) < 3 {
			return
		}
		if art, ok := message.Values[2].ExactInt32(); ok {
			s.mountChestActivate(pl, art)
		}
	case 4:
		s.rideStartRequest(pl)
	}
}

// mountConfirmActivation 266[1]：登记行＋提示＋扣件（官服 447.673 → 447.723）。
func (s *Server) mountConfirmActivation(pl *Player) {
	pending := pl.ride.pending
	pl.ride.pending = nil
	if pending == nil {
		s.trace("mount: 266[1] 无待确认道具 client=%d", pl.Conn1)
		return
	}
	// 时效结算在前：过期行删掉再判「已拥有」（否则过期未结算的行会吞掉激活；
	// 2026-12-04 审查补）。
	if frames := s.settleMountExpiry(pl); len(frames) > 0 {
		s.sendFrames(pl, frames)
	}
	st := &pl.roleState
	page := bagViewIDOfWire(pending.view)
	index := -1
	if page != 0 {
		index = bagRowIndex(st, page, int(pending.slot))
	}
	if index < 0 || st.BagItems[index].ConfigID != pending.configID {
		s.trace("mount: 266[1] 待确认格已换物（%s）client=%d", pending.configID, pl.Conn1)
		return
	}
	def, ok := s.itemCatalogOf().Definition(pending.configID)
	if !ok {
		return
	}
	spec := mountItemOf(def)
	catalog := s.mountCatalogOf()
	if spec == nil || catalog == nil {
		return
	}
	mount, ok := catalog.Lookup(spec.artPack)
	if !ok {
		return
	}
	// A2：已拥有同号零应答（不叠加天数）。
	if rolestate.MountIndexOf(st, spec.artPack) >= 0 {
		s.trace("mount: %d 已拥有，再吃零应答 client=%d", spec.artPack, pl.Conn1)
		return
	}
	category, coolMS := def.Int("CoolDownCategory"), def.Int("CoolDownTime")
	if category <= 0 || coolMS <= 0 {
		category, coolMS = rideItemCoolCategory, rideItemCoolMS
	}
	nowMS := filetimeMS(combatNow())
	pl.combat.mu.Lock()
	cooling := cooldownLive(pl.combat.cooldowns, uint32(category), nowMS)
	pl.combat.mu.Unlock()
	if cooling {
		s.trace("mount: %s 激活冷却中 client=%d", pending.configID, pl.Conn1)
		return
	}
	if !rolestate.MountInsertOwned(st, rolestate.OwnedMount{ArtPack: spec.artPack, DaysLeft: spec.validDays}) {
		return
	}
	row := rolestate.MountIndexOf(st, spec.artPack)
	b := newFrameBuilder(pl)
	ident := b.playerIdent()
	b.add(entergen.RecordAddRowFrame(ident.objectID, ident.ownerID, entergen.RecordNewRide,
		uint16(row), entergen.NewRideRowCells(st.Mounts[row])))
	b.custom(1, entergen.CustomInt(2), entergen.CustomString(rideTipGained),
		entergen.CustomString(mount.Name), entergen.CustomInt(spec.validDays))
	// 使用绑定（逻辑包 BindType=3：雪鹿 / 高跷 / 青牛…；itembind.go）激活即绑：
	// 扣件前落定，余量行的 0x18 自带 BindStatus=1。右键只弹 m240 确认窗、取消不绑。
	b.frames = append(b.frames, s.bindUseCommitted(pl, index, pending.view, pending.slot)...)
	b.frames = append(b.frames, s.consumeItemFrame(pl, index, pending.view, pending.slot)...)
	if b.err != nil {
		s.trace("mount: 激活帧编码失败 client=%d: %v", pl.Conn1, b.err)
	}
	s.sendFrames(pl, b.frames)
	s.sendFrames(pl, s.startItemCooldown(pl, category, coolMS, nowMS))
	s.sendRoleSave(pl)
	s.trace("mount: 激活 %d（%s，%d 天）client=%d", spec.artPack, mount.Name, spec.validDays, pl.Conn1)
}

// mountToggleSelect 266[2]：勾选 / 取消（官服 454.141 → 454.178 单格 col3）。
// 取消正在骑乘的坐骑的勾选不下马（官服无样本，设计书 §7.3）。
func (s *Server) mountToggleSelect(pl *Player, art int32, on bool) {
	st := &pl.roleState
	if frames := s.settleMountExpiry(pl); len(frames) > 0 {
		s.sendFrames(pl, frames)
	}
	row := rolestate.MountIndexOf(st, art)
	if row < 0 {
		s.trace("mount: 266[2] 未拥有 %d client=%d", art, pl.Conn1)
		return
	}
	st.Mounts[row].Selected = on
	b := newFrameBuilder(pl)
	ident := b.playerIdent()
	b.add(entergen.RecordGridFrame(ident.objectID, ident.ownerID, entergen.RecordNewRide,
		uint16(row), entergen.NewRideSelectGrid(on)))
	if b.err != nil {
		s.trace("mount: 勾选帧编码失败 client=%d: %v", pl.Conn1, b.err)
		return
	}
	s.sendFrames(pl, b.frames)
	s.sendRoleSave(pl)
}

// mountChestActivate 266[3]：宝箱激活（new_ride_chest.ini；官服无帧样本，
// A4 建议面）：背包有 CollectItem → 扣 1 件 → 等同激活 MountItem（天数取它
// 的 ValidTime），不弹确认窗。
func (s *Server) mountChestActivate(pl *Player, art int32) {
	catalog := s.mountCatalogOf()
	if catalog == nil {
		return
	}
	mount, ok := catalog.Lookup(art)
	if !ok {
		return
	}
	chest, ok := catalog.ChestOf(art)
	if !ok || chest.MountItem == "" || chest.CollectItem == "" {
		s.trace("mount: 266[3] %d 不是宝箱坐骑 client=%d", art, pl.Conn1)
		return
	}
	// 时效结算在前（与 266[1] 同口径；2026-12-04 审查补）。
	if frames := s.settleMountExpiry(pl); len(frames) > 0 {
		s.sendFrames(pl, frames)
	}
	st := &pl.roleState
	index := -1
	for i := range st.BagItems {
		if st.BagItems[i].ConfigID == chest.CollectItem {
			index = i
			break
		}
	}
	if index < 0 {
		s.trace("mount: 266[3] 背包没有 %s client=%d", chest.CollectItem, pl.Conn1)
		return
	}
	if rolestate.MountIndexOf(st, art) >= 0 {
		s.trace("mount: 266[3] %d 已拥有 client=%d", art, pl.Conn1)
		return
	}
	def, ok := s.itemCatalogOf().Definition(chest.MountItem)
	if !ok {
		s.trace("mount: 266[3] %s 无模板行 client=%d", chest.MountItem, pl.Conn1)
		return
	}
	// MountItem 行不是新式坐骑道具（缺 IsNewRideItem / ArtPack 的旧配置）→
	// 零应答不扣件——mountItemOf 可能回 nil（2026-12-04 审查补的护栏）。
	spec := mountItemOf(def)
	if spec == nil {
		s.trace("mount: 266[3] %s 不是新式坐骑道具 client=%d", chest.MountItem, pl.Conn1)
		return
	}
	days := spec.validDays
	rowItem := st.BagItems[index]
	chestWireView, chestWireSlot := int32(entergen.BagViewOf(rowItem.ViewID)), int32(rowItem.Slot)
	rolestate.MountInsertOwned(st, rolestate.OwnedMount{ArtPack: art, DaysLeft: days})
	row := rolestate.MountIndexOf(st, art)
	b := newFrameBuilder(pl)
	ident := b.playerIdent()
	b.add(entergen.RecordAddRowFrame(ident.objectID, ident.ownerID, entergen.RecordNewRide,
		uint16(row), entergen.NewRideRowCells(st.Mounts[row])))
	b.custom(1, entergen.CustomInt(2), entergen.CustomString(rideTipGained),
		entergen.CustomString(mount.Name), entergen.CustomInt(days))
	// 使用绑定的钥匙（逻辑包 BindType=3；itembind.go）开箱即绑：扣件前落定。
	b.frames = append(b.frames, s.bindUseCommitted(pl, index, chestWireView, chestWireSlot)...)
	b.frames = append(b.frames, s.consumeItemFrame(pl, index, chestWireView, chestWireSlot)...)
	if b.err != nil {
		s.trace("mount: 宝箱激活帧编码失败 client=%d: %v", pl.Conn1, b.err)
	}
	s.sendFrames(pl, b.frames)
	s.sendRoleSave(pl)
	s.trace("mount: 宝箱激活 %d（扣 %s）client=%d", art, chest.CollectItem, pl.Conn1)
}

// ---- 时效 ----

// settleMountExpiry 时效结算（A1）：按日切收 DaysLeft、过期删行；返回应发帧
// （骑着的坐骑过期 → 先下马帧组；0x12 倒序删过期行；其后各行按新行号整行重发）。
func (s *Server) settleMountExpiry(pl *Player) [][]byte {
	st := &pl.roleState
	expired := rolestate.SettleMountDays(st, rolestate.OLEDayOf(time.Now()))
	if len(expired) == 0 {
		return nil
	}
	var frames [][]byte
	for _, gone := range expired {
		if pl.ride.mounted && pl.ride.artPack == gone.ArtPack {
			frames = append(frames, s.rideDismountFrames(pl)...)
		}
	}
	b := newFrameBuilder(pl)
	ident := b.playerIdent()
	for i := len(expired) - 1; i >= 0; i-- {
		b.frames = append(b.frames, entergen.RecordDelRowFrame(ident.objectID, ident.ownerID,
			entergen.RecordNewRide, uint16(expired[i].Row)))
	}
	for row := expired[0].Row; row < len(st.Mounts); row++ {
		b.add(entergen.RecordAddRowFrame(ident.objectID, ident.ownerID, entergen.RecordNewRide,
			uint16(row), entergen.NewRideRowCells(st.Mounts[row])))
	}
	if b.err != nil {
		s.trace("mount: 过期删行帧编码失败 client=%d: %v", pl.Conn1, b.err)
	}
	frames = append(frames, b.frames...)
	s.sendRoleSave(pl)
	return frames
}

// ---- 上马 ----

// rideChooseMount 上马取哪头：勾选且有时效（或永久）的行序最前一个（A5）。
func (s *Server) rideChooseMount(pl *Player) int32 {
	for _, entry := range pl.roleState.Mounts {
		if !entry.Selected {
			continue
		}
		if entry.DaysLeft == rolestate.MountDaysPermanent || entry.DaysLeft >= 0 {
			if _, ok := s.mountCatalogOf().Lookup(entry.ArtPack); ok {
				return entry.ArtPack
			}
		}
	}
	return 0
}

// rideStartLearned 是否已学骑术精通（book_riding_start 的学习产物）。
func rideStartLearned(pl *Player) bool {
	for _, learned := range pl.roleState.Skills {
		if learned.ConfigID == rideStartSkill {
			return true
		}
	}
	return false
}

// rideStartRequest 上马请求（266[4] 坐骑键 / m211 'riding_start' 同一条链；
// 官服两通道受理簇逐帧相同）。
func (s *Server) rideStartRequest(pl *Player) {
	// 没学骑术精通：零应答（官服 68.547 / 108.541——学书（348.330）之前的
	// 按键没有任何下行）。
	if !rideStartLearned(pl) {
		s.trace("ride: 未学 %s，忽略上马 client=%d", rideStartSkill, pl.Conn1)
		return
	}
	// 已骑乘 → 9032（A7：不当切换下马）。
	if pl.ride.mounted {
		s.rideReject(pl, false)
		return
	}
	// 切图重入的 3 秒禁骑窗内：同样 9032（buff_forbid_ride 的服务端闸；官服无
	// 样本——不拦会出现 1.75s 上马、3s 窗到期又强制下马的抖动；2026-12-04
	// 审查补）。
	if pl.ride.forbidActive {
		s.trace("ride: 禁骑窗内拒绝上马 client=%d", pl.Conn1)
		s.rideReject(pl, false)
		return
	}
	st := &pl.combat
	st.mu.Lock()
	busy := st.curSkill != "" || st.locked
	st.mu.Unlock()
	if busy { // 出招 / 上马在途（含本系统的 casting——curSkill 占着）
		b := newFrameBuilder(pl)
		b.custom(707, entergen.CustomInt(useSkillResultBase+useSkillResultOtherSkillHitting))
		s.sendFrames(pl, b.frames)
		return
	}
	// 御风互斥（蓄力 / 真身在身不能上马；设计书 §十一）。
	if pl.yufeng.charging || s.hasYufengBody(pl) {
		s.trace("ride: 御风在身拒绝上马 client=%d", pl.Conn1)
		s.rideReject(pl, false)
		return
	}
	// 打坐中：静默（物品链同款；官服无样本）。
	if pl.sitting() {
		s.trace("ride: 打坐中忽略上马 client=%d", pl.Conn1)
		return
	}
	// 时效结算（过期行删掉再选）。
	if frames := s.settleMountExpiry(pl); len(frames) > 0 {
		s.sendFrames(pl, frames)
	}
	art := s.rideChooseMount(pl)
	if art == 0 {
		s.rideReject(pl, true) // m1[2,condition003] ＋ m707[9032]（官服 403.584）
		return
	}
	def, ok := s.skillDefinition(pl, rideStartSkill)
	if !ok {
		s.trace("ride: %s 无技能定义 client=%d", rideStartSkill, pl.Conn1)
		s.rideReject(pl, true)
		return
	}
	// 冷却（15140 / 20s；官服 457.464 → 474.8 相邻两次成功上马同类别）。
	nowMS := filetimeMS(combatNow())
	b := newFrameBuilder(pl) // 冷却行用的 ident 锁外先取（skill.go 受理段同款）
	st.mu.Lock()
	sweep, rows := sweepCooldowns(b.ident.objectID, b.ident.ownerID, st.cooldowns, def, nowMS)
	st.cooldowns = rows
	if cooldownGate(st.cooldowns, st.lastTaoLu, def, nowMS) != "" {
		st.mu.Unlock()
		s.trace("ride: 上马冷却中 client=%d", pl.Conn1)
		return // m211 零应答口径
	}
	rowFrames, rows, err := writeCooldownRows(b.ident.objectID, b.ident.ownerID, st.cooldowns, def, nowMS)
	if err != nil {
		st.mu.Unlock()
		s.trace("ride: 冷却行编码失败 client=%d: %v", pl.Conn1, err)
		return
	}
	st.cooldowns = rows
	st.lastTaoLu, st.curSkill = def.TaoLu, def.ID
	st.castSeq++
	seq := st.castSeq
	st.mu.Unlock()
	pl.ride.casting = true
	pl.ride.artPack = art

	b.prop("CurSkillID", entergen.StringValue(rideStartSkill))
	b.prop("CurSkillCanNoLimit", entergen.ByteValue(1))
	b.frames = append(b.frames, sweep...)
	b.frames = append(b.frames, rowFrames...)
	b.custom(20, b.selfValue(), entergen.CustomString(rideMountAction),
		entergen.CustomObject(0, 0), entergen.CustomInt(0), entergen.CustomFloat32(0))
	if b.err != nil {
		s.trace("ride: 受理簇编码失败 client=%d: %v", pl.Conn1, b.err)
		st.mu.Lock()
		st.curSkill = ""
		st.mu.Unlock()
		pl.ride.casting = false
		return
	}
	s.sendFrames(pl, b.frames)
	combatAfterFunc(time.Duration(rideMountDelayMS)*time.Millisecond, func() {
		s.onEventLoop(func() {
			st := &pl.combat
			st.mu.Lock()
			cur, nowSeq := st.curSkill, st.castSeq
			st.mu.Unlock()
			if pl.State != PlOnline || !pl.ride.casting || cur != rideStartSkill || nowSeq != seq {
				return
			}
			s.rideMountGroup(pl, art)
		})
	})
	s.trace("ride: 上马受理（art=%d，1750ms 后帧组）client=%d", art, pl.Conn1)
}

// rideReject 拒绝簇：withTip 时先 m1[2, sys_newride_condition003]（官服 403.584；
// 提示常落 0xCC 包裹，明文只见 m707），再 m707[9032]。
func (s *Server) rideReject(pl *Player, withTip bool) {
	b := newFrameBuilder(pl)
	if withTip {
		b.custom(1, entergen.CustomInt(2), entergen.CustomString(rideTipNoMount))
	}
	b.custom(707, entergen.CustomInt(rideResultRejected))
	s.sendFrames(pl, b.frames)
}

// rideMountGroup 上马帧组（官服 457.464 / 625.753 / 704.530 / 2076.509 逐帧；
// M+0.9 里的 Mount 在槽串前、四速在 m169 后——与通用 buff 通路相反，手排）。
func (s *Server) rideMountGroup(pl *Player, art int32) {
	catalog := s.mountCatalogOf()
	mount, ok := catalog.Lookup(art)
	if !ok {
		s.trace("ride: 坐骑 %d 不在目录，放弃帧组 client=%d", art, pl.Conn1)
		return
	}
	st := &pl.combat
	st.mu.Lock()
	st.curSkill = ""
	st.mu.Unlock()
	pl.ride.casting = false
	pl.ride.mounted = true

	model := ""
	if look, ok := s.equipCatalogOf().Look(int(art)); ok {
		model = look.Model(pl.roleState.Sex)
	}
	b := newFrameBuilder(pl)
	b.prop("CurSkillID", entergen.StringValue(""))
	b.prop("CurSkillCanNoLimit", entergen.ByteValue(0))
	b.prop("NewRideID", entergen.Int32Value(art))
	if mount.MountType != pl.ride.lastRiderType {
		b.prop("CurRiderType", entergen.Int32Value(mount.MountType))
		pl.ride.lastRiderType = mount.MountType
	}
	b.prop("Mount", entergen.StringValue(model))
	b.frames = append(b.frames, s.rideBuffAttach(pl, mount)...)
	b.prop("MountRunSpeed", entergen.Float32Value(mount.Speed))
	b.prop("MountJumpSpeed", entergen.Float32Value(mount.Jump))
	b.prop("MountSwimSpeed", entergen.Float32Value(mount.Swim))
	b.prop("MountFallAttribute", entergen.Float32Value(mount.Fall))
	b.prop("MoveSpeed", entergen.Float32Value(mount.Speed))
	b.prop("JumpSpeed", entergen.Float32Value(mount.Jump))
	b.prop("DropHeightPub", entergen.Float32Value(mount.Fall))
	b.custom(239, entergen.CustomInt(art))
	// 首次骑上：col1 收一天、col2 写激活日（官服 457.464 两帧 0x13）。
	rst := &pl.roleState
	if row := rolestate.MountIndexOf(rst, art); row >= 0 {
		ident := b.playerIdent()
		entry := &rst.Mounts[row]
		if entry.ActivatedDay == 0 {
			today := rolestate.OLEDayOf(time.Now())
			if entry.DaysLeft != rolestate.MountDaysPermanent && entry.DaysLeft > 0 {
				entry.DaysLeft--
				b.add(entergen.RecordGridFrame(ident.objectID, ident.ownerID, entergen.RecordNewRide,
					uint16(row), entergen.NewRideDaysGrid(entry.DaysLeft)))
			}
			entry.ActivatedDay = today
			b.add(entergen.RecordGridFrame(ident.objectID, ident.ownerID, entergen.RecordNewRide,
				uint16(row), entergen.NewRideDayGrid(today)))
		}
	}
	if b.err != nil {
		s.trace("ride: 上马帧组编码失败 client=%d: %v", pl.Conn1, b.err)
	}
	s.sendFrames(pl, b.frames)
	s.presenceAppearance(pl) // 同场景看得到他的人收上马增量（0x2D；presence.go）
	s.sendRoleSave(pl)
	s.trace("ride: 上马完成（art=%d model=%s）client=%d", art, model, pl.Conn1)
}

// rideBuffAttach 挂骑乘 buff：进战斗列表＋首个空闲槽；帧＝槽串（0 到期、
// 0 级——官服 "95,obj,own,0,0,0"）＋m169 加（时间位 0）。buf_riding_01 的
// 客户端脚本 on_buffer_remove 会自己走下马流程——摘帧序必须 Mount="" 先行
// （rideDismountFrames 已按此排）。
func (s *Server) rideBuffAttach(pl *Player, mount mountdata.Mount) [][]byte {
	id := mount.RideBuffer
	if id == "" {
		id = buffRiding01
	}
	lua := s.combatLua()
	if lua.skills == nil {
		return nil
	}
	def, err := lua.skills.Buff(id, 1)
	if err != nil {
		s.trace("ride: buff %s 无定义: %v", id, err)
		return nil
	}
	buff := combatBuff{id: def.ID, level: 0, category: def.Category, lua: def.LuaScript,
		caster: playerHandle(pl), casterName: pl.Name,
		expireAt: combatNow().Add(rideBuffLifeMS)}
	buffStaticOf(&buff, def)
	target := playerHandle(pl)
	s.withBuffs(target, func(list *[]combatBuff) {
		for i := range *list {
			if (*list)[i].id == buff.id {
				buff.slot = (*list)[i].slot // 重挂沿用原槽
			}
		}
		*list = upsertBuff(*list, buff)
	})
	st := &pl.combat
	st.mu.Lock()
	if buff.slot == 0 {
		buff.slot = allocBuffSlotLocked(st, pl, buff.id)
	}
	for i := range st.live.buffs {
		if st.live.buffs[i].id == buff.id {
			st.live.buffs[i].slot = buff.slot
		}
	}
	st.mu.Unlock()
	s.syncPanelBuffs(pl)
	var out [][]byte
	if buff.slot != 0 {
		out = append(out, s.buffSlotFrameExpiry(pl, buff.slot, buff, buff.staticData, 0))
	}
	if m169, err := s.yufengBodyM169(pl, buff, true); err == nil {
		out = append(out, m169)
	}
	return out
}

// ---- 下马 ----

// rideDismountFrames 下马帧组（官服 499.733 / 2083.793 逐帧）：
// Mount="" → m169 摘（时间位 0）→ 槽串清 → 四速 0 → 三基值 → m242 →
// NewRideID=0 → m242。CurRiderType 保持（官服不清）。基值取本仓 0x0D 口径
// （MoveSpeed＝面板合速度、JumpSpeed 8.0、DropHeightPub 100000）。
// 同时清会话骑乘态与战斗列表里的 buff。
func (s *Server) rideDismountFrames(pl *Player) [][]byte {
	art := pl.ride.artPack
	pl.ride.mounted = false
	pl.ride.artPack = 0
	buffID := buffRiding01
	if catalog := s.mountCatalogOf(); catalog != nil {
		if mount, ok := catalog.Lookup(art); ok && mount.RideBuffer != "" {
			buffID = mount.RideBuffer
		}
	}
	target := playerHandle(pl)
	var removed *combatBuff
	s.withBuffs(target, func(list *[]combatBuff) {
		for i := range *list {
			if (*list)[i].id == buffID {
				taken := (*list)[i]
				removed = &taken
				*list = append((*list)[:i], (*list)[i+1:]...)
				return
			}
		}
	})
	b := newFrameBuilder(pl)
	b.prop("Mount", entergen.StringValue(""))
	if removed != nil {
		s.buffBreakHook(target, *removed)
		s.buffRemoveHook(target, *removed)
		if m169, err := s.yufengBodyM169(pl, *removed, false); err == nil {
			b.frames = append(b.frames, m169)
		}
		st := &pl.combat
		st.mu.Lock()
		releaseBuffSlotLocked(st, removed.slot, removed.id)
		st.mu.Unlock()
		if removed.slot != 0 {
			b.frames = append(b.frames, s.buffSlotFrameExpiry(pl, removed.slot, combatBuff{}, 0, 0))
		}
		s.syncPanelBuffs(pl)
	}
	b.prop("MountRunSpeed", entergen.Float32Value(0))
	b.prop("MountJumpSpeed", entergen.Float32Value(0))
	b.prop("MountSwimSpeed", entergen.Float32Value(0))
	b.prop("MountFallAttribute", entergen.Float32Value(0))
	base := s.rideBaseSpeeds(pl)
	b.prop("MoveSpeed", entergen.Float32Value(float32(base.move)))
	b.prop("JumpSpeed", entergen.Float32Value(float32(base.jump)))
	b.prop("DropHeightPub", entergen.Float32Value(float32(base.drop)))
	b.custom(242)
	b.prop("NewRideID", entergen.Int32Value(0))
	b.custom(242)
	s.presenceAppearance(pl) // 同场景看得到他的人收下马增量（Mount 回空串；presence.go）
	return b.frames
}

// rideBaseSpeeds 不骑乘时的三个基值（本仓 0x0D 口径；设计书 §8.4——既有
// JumpSpeed 8.0 / DropHeightPub 100000 不动，MoveSpeed＝面板合速度）。
func (s *Server) rideBaseSpeeds(pl *Player) rideBaseSpeeds {
	snap := currentPanelSnapshot(pl)
	return rideBaseSpeeds{move: snap.X("RunSpeed") + snap.Slot("RunSpeedAdd"), jump: 8.0, drop: 100000}
}

type rideBaseSpeeds struct{ move, jump, drop float64 }

// rideForceDismount 强制下马直发（用道具受理前 / 骑着的坐骑过期）。
func (s *Server) rideForceDismount(pl *Player, reason string) {
	if !pl.ride.mounted {
		return
	}
	frames := s.rideDismountFrames(pl)
	s.sendFrames(pl, frames)
	s.trace("ride: 强制下马（%s）client=%d", reason, pl.Conn1)
}

// rideReentryForbid 切图重入后就绪簇收尾（官服 496.691 → 499.733；A3 建议面：
// 禁骑区数据缺，一律按样本走）：m239 ×2 → 挂 3 秒禁骑 buff → 提示 11617 →
// 到期仍在 → 摘禁骑 → 下马帧组。
func (s *Server) rideReentryForbid(pl *Player) {
	if !pl.ride.mounted || pl.ride.forbidActive {
		return
	}
	pl.ride.forbidActive = true
	art := pl.ride.artPack
	b := newFrameBuilder(pl)
	b.custom(239, entergen.CustomInt(art))
	b.custom(239, entergen.CustomInt(art))
	b.frames = append(b.frames, s.rideAddBuffFrames(pl, buffForbidRide, rideForbidMS, 0)...)
	b.custom(1, entergen.CustomInt(2), entergen.CustomString(rideTipForbidZone), entergen.CustomInt(3))
	if b.err != nil {
		s.trace("ride: 禁骑簇编码失败 client=%d: %v", pl.Conn1, b.err)
		pl.ride.forbidActive = false
		return
	}
	s.sendFrames(pl, b.frames)
	combatAfterFunc(time.Duration(rideForbidMS)*time.Millisecond, func() {
		s.onEventLoop(func() {
			pl.ride.forbidActive = false
			if pl.State != PlOnline || !pl.ride.mounted {
				return
			}
			frames := s.qgRemoveBuffFrames(pl, buffForbidRide)
			frames = append(frames, s.rideDismountFrames(pl)...)
			s.sendFrames(pl, frames)
			s.trace("ride: 禁骑 3 秒到期下马 client=%d", pl.Conn1)
		})
	})
}

// ---- 骑术（C2S 961）----

// handleRideSkillUse C2S 961 [961, 技能名]（坐骑快捷栏）。
func (s *Server) handleRideSkillUse(pl *Player, message entergen.CustomInbound) {
	if len(message.Values) < 2 {
		return
	}
	name, ok := qgCustomText(message.Values[1])
	if !ok {
		return
	}
	s.rideSkillUse(pl, name)
}

// rideSkillUse 骑术受理：须骑乘中、技能在当前坐骑的 RideSkillID 清单里。
// 帧序见设计书 §九（dismount / jiben / chongci / chongfeng 官服逐帧；
// 其余变体——_camel / _3 / _diao / _gui…——按通用形：受理簇＋m205 收）。
func (s *Server) rideSkillUse(pl *Player, skill string) {
	if !pl.ride.mounted {
		s.trace("ride: 961 %s 未骑乘忽略 client=%d", skill, pl.Conn1)
		return
	}
	catalog := s.mountCatalogOf()
	mount, ok := catalog.Lookup(pl.ride.artPack)
	if !ok || !mount.HasSkill(skill) {
		s.trace("ride: 961 %s 不在坐骑 %d 的骑术清单 client=%d", skill, pl.ride.artPack, pl.Conn1)
		return
	}
	def, ok := s.skillDefinition(pl, skill)
	if !ok {
		s.trace("ride: 961 %s 无技能定义 client=%d", skill, pl.Conn1)
		return
	}
	st := &pl.combat
	nowMS := filetimeMS(combatNow())
	self := playerHandle(pl).ID
	b := newFrameBuilder(pl) // ident 锁外先取（skill.go 受理段同款）
	st.mu.Lock()
	if st.curSkill != "" || st.locked {
		st.mu.Unlock()
		s.rideTip(pl, rideTipCooldown) // 官服重复按冲锋：m1[2,"9009"]（2109.612）
		return
	}
	sweep, rows := sweepCooldowns(b.ident.objectID, b.ident.ownerID, st.cooldowns, def, nowMS)
	st.cooldowns = rows
	if cooldownGate(st.cooldowns, st.lastTaoLu, def, nowMS) != "" {
		st.mu.Unlock()
		s.rideTip(pl, rideTipCooldown)
		return
	}
	rowFrames, rows, err := writeCooldownRows(b.ident.objectID, b.ident.ownerID, st.cooldowns, def, nowMS)
	if err != nil {
		st.mu.Unlock()
		s.trace("ride: 961 %s 冷却行编码失败 client=%d: %v", skill, pl.Conn1, err)
		return
	}
	st.cooldowns = rows
	st.lastTaoLu, st.curSkill = def.TaoLu, def.ID
	st.castSeq++
	seq := st.castSeq
	stage := skill == rideChongfeng // 冲锋有 1.3s 起手（锁态）
	if stage {
		st.locked = true
	}
	// CurSkillID / CurSkillTarget 在锁内写（st.curTarget 的读改写；2026-12-04
	// 审查补——skill.go 受理段同款纪律）。
	b.prop("CurSkillID", entergen.StringValue(skill))
	b.skillTarget(self, st)
	st.mu.Unlock()
	switch {
	case strings.HasPrefix(skill, rideDismountPrefix):
		// 下马技（官服 2083.590）：无冷却行（逐级行 1441 无 CoolDownTime）。
		b.custom(205, b.selfValue(), entergen.CustomString(skill), b.selfValue())
		b.prop("CurSkillID", entergen.StringValue(""))
		b.frames = append(b.frames, s.rideDismountFrames(pl)...)
		b.prop("CurSkillTarget", entergen.ObjectValue(0, 0))
		st.mu.Lock()
		st.curSkill = ""
		st.mu.Unlock()
	case skill == rideJiben:
		// 骑术精通（官服 2102.915）：冷却 60s；spurt01 10s（A6：加速数值
		// 无数据，只挂 buff 不改速度）。
		b.frames = append(b.frames, sweep...)
		b.frames = append(b.frames, rowFrames...)
		b.custom(205, b.selfValue(), entergen.CustomString(skill), b.selfValue())
		b.prop("CurSkillID", entergen.StringValue(""))
		b.frames = append(b.frames, s.rideAddBuffFrames(pl, buffRidingSpurt01, rideSpurtLifeMS, 1)...)
		b.prop("CurSkillTarget", entergen.ObjectValue(0, 0))
		st.mu.Lock()
		st.curSkill = ""
		st.mu.Unlock()
	case stage:
		// 冲锋（官服 2107.178）：起手 ride_endlong＋CantMove＋LogicState=1，
		// 1.3s 后收：CantMove=0 → m205 → State="" → CurSkillID="" → spurt03。
		b.prop("State", entergen.StringValue("ride_endlong"))
		b.prop("CantMove", entergen.ByteValue(1))
		b.prop("LogicState", entergen.ByteValue(1))
		b.frames = append(b.frames, sweep...)
		b.frames = append(b.frames, rowFrames...)
	default:
		// 冲刺（官服 2104.384）与各坐骑变体：受理簇＋m205 收，无 buff。
		b.frames = append(b.frames, sweep...)
		b.frames = append(b.frames, rowFrames...)
		b.custom(205, b.selfValue(), entergen.CustomString(skill), b.selfValue())
		b.prop("CurSkillID", entergen.StringValue(""))
		b.prop("CurSkillTarget", entergen.ObjectValue(0, 0))
		st.mu.Lock()
		st.curSkill = ""
		st.mu.Unlock()
	}
	if !stage {
		// 上面三条分支的受理簇都带 CurSkillTarget=None：「值变才发」的水印同步清零（下一次
		// 出招照常重发——下马后再打之前那个目标）。
		markSkillTarget(pl, 0)
	}
	if b.err != nil {
		s.trace("ride: 961 %s 帧编码失败 client=%d: %v", skill, pl.Conn1, b.err)
	}
	s.sendFrames(pl, b.frames)

	if stage {
		combatAfterFunc(time.Duration(rideChongfengStageMS)*time.Millisecond, func() {
			s.onEventLoop(func() {
				st := &pl.combat
				st.mu.Lock()
				cur, nowSeq := st.curSkill, st.castSeq
				if cur == skill && nowSeq == seq {
					st.curSkill, st.locked = "", false
				}
				st.mu.Unlock()
				if cur != skill || nowSeq != seq || pl.State != PlOnline || !pl.ride.mounted {
					return
				}
				b := newFrameBuilder(pl)
				b.prop("CantMove", entergen.ByteValue(0))
				b.custom(205, b.selfValue(), entergen.CustomString(skill), b.selfValue())
				b.prop("State", entergen.StringValue(""))
				b.prop("CurSkillID", entergen.StringValue(""))
				b.frames = append(b.frames, s.rideAddBuffFrames(pl, buffRidingSpurt03, rideSpurtLifeMS, 1)...)
				b.prop("CurSkillTarget", entergen.ObjectValue(0, 0))
				markSkillTarget(pl, 0)
				if b.err != nil {
					s.trace("ride: 冲锋收帧编码失败 client=%d: %v", pl.Conn1, b.err)
				}
				s.sendFrames(pl, b.frames)
			})
		})
	}
}

// rideAddBuffFrames 挂 buff 的整组帧（不发；通用 addBuff 通路——面板位＋槽串
// ＋m169，到期按真实生命期）。与 qgAddBuffFrames 的差别：def 查询恒用 1 级、
// combatBuff 层级按官服给（禁骑 / 骑乘 0 级，spurt 1 级）。
func (s *Server) rideAddBuffFrames(pl *Player, id string, lifeMS, level int) [][]byte {
	lua := s.combatLua()
	if lua.skills == nil {
		return nil
	}
	def, err := lua.skills.Buff(id, 1)
	if err != nil {
		s.trace("ride: buff %s 无定义: %v", id, err)
		return nil
	}
	buff := combatBuff{id: def.ID, level: level, category: def.Category, lua: def.LuaScript,
		caster: playerHandle(pl), casterName: pl.Name}
	buffStaticOf(&buff, def)
	// 生命期以表为准（Buffer 对象行与逐级行的合成值；真实树 spurt01=10000 /
	// 禁骑=3000），常量只是表缺席时的兜底（2026-12-04 审查补）。
	if def.LifeTimeMS > 0 {
		lifeMS = def.LifeTimeMS
	}
	life := time.Duration(max(lifeMS, 1)) * time.Millisecond
	_, m169, own := s.addBuff(playerHandle(pl), buff, life, def.EffectType, def.EffectTimerMS, nil, lua.vm)
	return append(own, m169)
}

// rideTip m1 [2, 文案键]。
func (s *Server) rideTip(pl *Player, key string) {
	b := newFrameBuilder(pl)
	b.custom(1, entergen.CustomInt(2), entergen.CustomString(key))
	s.sendFrames(pl, b.frames)
}

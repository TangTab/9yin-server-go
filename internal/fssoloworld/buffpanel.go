package fssoloworld

// buffpanel.go 身上 buff 的属性面与槽位（设计书 §4.3，M3）。
//
// 走通用通路的 buff（脚本 nx_add_buffer、技能的控制效果、命中挂的 buff——
// combatbuff.go addBuff）挂到玩家身上时是属性面板的一个来源：两层属性包
// （buff_new 定义层 + buff_varprop 等级层，buffdata）经 entergen.SetBuffPacks
// 交给属性容器，roleState.Buffs 是它在面板里的镜像。
//
// 帧序（官服样本）：
//
//	挂载   属性位变化（相对客户端认定的面板按 diff 推）→ BufferInfoN 槽串 → m169 挂
//	       （受击锁定 731.152：CantBeSkillLocked=1 → CantBeSkillMustLocked=1 → BufferInfo3
//	       → m169；这两个属性位正是 buf_fixed_red 的包 9679 / 16336）
//	摘除   m169 摘 → BufferInfoN="" → 属性位重推
//	       （738.115；怪物挂的 buf_CantParry 到期：m169 摘 → BufferInfo7="" → CantParry 2→1）
//
// 槽取当时的第一个空槽（寒心恨雪 §9.6：挑战包见过 4 / 6 / 8，同一次施放内从 6 换
// 到 4）。槽 1/2 是写死串（拍板 #6）、运行内功有 buff 时占 4（0x0D BufferInfo4）。
//
// 状态机自管的 buff（受击锁定 / 闪击通道的自身 buff、格挡 BuffInParry）不走这里：
// 它们的属性位由各自的状态机推（已真机验证的帧时序不动），槽位与本文件共用
// 「第一个空槽」的分配。
//
// 生命周期按 buff_static 的标志表驱动（设计书 §2.8）：OffLineClear=0 的存档保留、
// 登录重挂（裁决 Q3）；EndFightClear 的脱战清、LeaveSceneClear 的离场清。DeadClear
// 没有触发点——玩家死亡流程未接（致命伤钳到 1 点）。
//
// 本文件都在事件循环上跑（战斗队列回调经 onEventLoop 投回）；roleState 的写在
// st.mu 之外做，st.mu 内只动战斗列表。

import (
	"strings"
	"sync"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/buffdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/script"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

// buffSlotCount BufferInfo 槽数。
const buffSlotCount = 24

// buffStaticOf 把 skilldata 定义里的槽串 / 清除标志记到 buff 上（通用通路的 buff）。
func buffStaticOf(buff *combatBuff, def skilldata.BuffDefinition) {
	buff.staticData, buff.lifeTimeType = def.StaticData, def.LifeTimeType
	buff.offLineClear, buff.deadClear = def.OffLineClear, def.DeadClear
	buff.endFightClear, buff.leaveSceneClear = def.EndFightClear, def.LeaveSceneClear
	buff.ccmp, buff.ccmpType = def.CCMP, def.CCMPType
	buff.cchp, buff.cchpType = def.CCHP, def.CCHPType
}

// ---- 槽位 ----

// reservedBuffSlotsLocked 不可分配给新 buff 的槽：1 / 2（写死串）、运行内功有 buff
// 时的 4（0x0D BufferInfo4）、状态机自身 buff 正占着的槽。调用方持 combatState.mu。
func reservedBuffSlotsLocked(st *combatState, pl *Player) map[int]bool {
	reserved := map[int]bool{1: true, 2: true}
	if book := equipBookOf(&pl.roleState, pl.roleState.CurNeiGong); book != nil && book.BuffID != "" {
		reserved[4] = true
	}
	if st.selfBuff != nil {
		reserved[st.selfBuff.slot] = true
	}
	return reserved
}

// allocBuffSlotLocked 给通用 buff 取第一个空槽并登记占用（没有空槽返回 0）。
// 调用方持 combatState.mu。
func allocBuffSlotLocked(st *combatState, pl *Player, id string) int {
	if st.buffSlots == nil {
		st.buffSlots = map[int]string{}
	}
	reserved := reservedBuffSlotsLocked(st, pl)
	for slot := bufferSlotBase; slot <= buffSlotCount; slot++ {
		if !reserved[slot] && st.buffSlots[slot] == "" {
			st.buffSlots[slot] = id
			return slot
		}
	}
	return 0
}

// freeBuffSlotLocked 状态机自身 buff 用的空槽（不登记占用——由 st.selfBuff.slot
// 标住，摘除时自然释放）。调用方持 combatState.mu。
func freeBuffSlotLocked(st *combatState, pl *Player) int {
	reserved := reservedBuffSlotsLocked(st, pl)
	for slot := bufferSlotBase; slot <= buffSlotCount; slot++ {
		if !reserved[slot] && st.buffSlots[slot] == "" {
			return slot
		}
	}
	return bufferSlotBase
}

// releaseBuffSlotLocked 通用 buff 摘除后释放它的槽（槽上不是它就不动）。
func releaseBuffSlotLocked(st *combatState, slot int, id string) {
	if slot != 0 && st.buffSlots[slot] == id {
		delete(st.buffSlots, slot)
	}
}

// clearedBuffSlotText 摘 buff 后 BufferInfoN 的清槽串：摘的是通用 buff / 状态机自身的
// buff，照常清空。槽 4 例外——运行内功有常驻 buff 时槽 4 归它
// （reservedBuffSlotsLocked），清空帧改写成运行书 buff 的槽串（登录档形态
// "静态号,对象,own,等级,0,0"，appearance.go / 215 / 升层补推同一格式；ident 取
// 所在帧的对象 / own），不让它把内功的槽串抹掉。被摘的这个是运行书拿到 buff 之前
// 进去的（升层跨 buff 档 facultyact.go、215 换到带 buff 的书 neigonguse.go）：挪得走
// 的已由 claimBuffSlot4 挪走，这里是格挡 buff 这类挪不了的。运行书没有 buff、或
// 静态号查不到时 equipBuffInfo4 给空串——照常清空。
//
// 三处清槽发起点里有持 combatState.mu 调的（施放期自身 buff、闪击通道），所以只读
// 已装载的目录（neiGongCatalogLoaded），不在锁里探数据根 / 装载。
func (s *Server) clearedBuffSlotText(pl *Player, slot int, ident entergen.Identity) string {
	if slot != 4 {
		return ""
	}
	return equipBuffInfo4(neiGongCatalogLoaded(), ident, equipBookOf(&pl.roleState, pl.roleState.CurNeiGong))
}

// claimBuffSlot4 运行内功拿到常驻 buff：槽 4 从此归它。运行书没 buff 时进了槽 4 的
// 通用 buff 挪到当时的第一个空槽，返回它新槽的槽串帧（排在运行书 buff 的 BufferInfo4
// 之后下发；没被占返回 nil）。格挡 buff 这类只在 buffSlots 登记、不按 combatBuff.slot
// 走的占位挪不了——它们松开时的清槽帧由 clearedBuffSlotText 改写成运行书 buff 的
// 槽串。调用方已让运行书的 BuffID 就位（挪走时 4 已被保留，不会再分回去）。
func (s *Server) claimBuffSlot4(pl *Player) []byte {
	st := &pl.combat
	st.mu.Lock()
	id := st.buffSlots[4]
	if id == "" {
		st.mu.Unlock()
		return nil
	}
	generic := false
	for i := range st.live.buffs {
		generic = generic || (st.live.buffs[i].id == id && st.live.buffs[i].slot == 4)
	}
	if !generic {
		st.mu.Unlock()
		return nil
	}
	delete(st.buffSlots, 4)
	slot := allocBuffSlotLocked(st, pl, id) // 没有空槽＝0：这个 buff 此后不带槽串
	var moved *combatBuff
	for i := range st.live.buffs {
		if st.live.buffs[i].id == id && st.live.buffs[i].slot == 4 {
			st.live.buffs[i].slot = slot
			if slot != 0 && moved == nil {
				taken := st.live.buffs[i]
				moved = &taken
			}
		}
	}
	st.mu.Unlock()
	s.syncPanelBuffs(pl)
	if moved == nil {
		return nil
	}
	return s.buffSlotFrame(pl, slot, *moved, moved.staticData)
}

// isSelfBuff 这项 buff 是不是状态机自管的自身 buff（不走通用通路）。
func (st *combatState) isSelfBuff(id string) bool {
	return st.selfBuff != nil && st.selfBuff.buff.id == id
}

// buffSlotArchive 登录整推的槽串表（0x0D / 人物数据批的 BufferInfo3/5..24）：身上
// 通用 buff 按分到的槽，登录档形态（尾段 0,0，与 BufferInfo1/2/4 同格式）。不取
// combatState.mu——roleContext 会在持锁路径上被调。
func buffSlotArchive(pl *Player) map[int]string {
	out := map[int]string{}
	id := pl.entergenIdentity()
	for _, ab := range pl.roleState.Buffs {
		if ab.Slot > 0 && ab.StaticData != 0 {
			out[ab.Slot] = entergen.BufferInfo4CSV(id, uint32(ab.StaticData), int32(ab.Level))
		}
	}
	return out
}

// ---- 面板镜像 ----

// syncPanelBuffs 把玩家身上走通用通路的 buff 镜像到 roleState.Buffs（面板来源；
// 登录整推、按 diff 推送、战斗侧面板视图都从它取）。
func (s *Server) syncPanelBuffs(pl *Player) {
	st := &pl.combat
	st.mu.Lock()
	out := make([]rolestate.ActiveBuff, 0, len(st.live.buffs))
	for _, b := range st.live.buffs {
		if st.isSelfBuff(b.id) {
			continue
		}
		out = append(out, rolestate.ActiveBuff{ConfigID: b.id, Level: b.level, StaticData: b.staticData,
			Category: b.category, Caster: b.casterName, ExpireAt: unixMilli(b.expireAt), LifeTimeType: b.lifeTimeType,
			Persistent: !b.offLineClear && !b.equip, LuaScript: b.lua, Slot: b.slot, ScriptRows: b.scriptRows, Stacks: b.stacks})
	}
	st.mu.Unlock()
	pl.roleState.Buffs = out
}

func unixMilli(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

// ---- 挂载 / 摘除簇 ----

// buffAttachOwnFrames 玩家目标挂 buff 的本人帧（排在 m169 挂帧之前）：属性位变化
// → BufferInfoN 槽串。调用方已把 buff 放进战斗列表；分到的槽写回 buff。
func (s *Server) buffAttachOwnFrames(pl *Player, buff *combatBuff) [][]byte {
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
	frames := s.panelDeltaFrames(pl, false)
	// buff 上的招式加成（@SkillModifyPackRec）挂在 View40 技能行上，另推变化的 (行, 参数)。
	frames = append(frames, s.skillParamDeltaFrames(pl)...)
	if buff.slot == 0 {
		return frames
	}
	return append(frames, s.buffSlotFrame(pl, buff.slot, *buff, buff.staticData))
}

// buffDetachOwnFrames 玩家目标摘 buff 的本人帧（排在 m169 摘帧之后）：BufferInfoN
// 清空 → 属性位重推。调用方已把 buff 从战斗列表摘掉。
func (s *Server) buffDetachOwnFrames(pl *Player, removed combatBuff) [][]byte {
	st := &pl.combat
	st.mu.Lock()
	releaseBuffSlotLocked(st, removed.slot, removed.id)
	st.mu.Unlock()
	s.syncPanelBuffs(pl)
	frames := s.panelDeltaFrames(pl, false)
	frames = append(frames, s.skillParamDeltaFrames(pl)...)
	if removed.slot == 0 {
		return frames
	}
	return append([][]byte{s.buffSlotFrame(pl, removed.slot, combatBuff{}, 0)}, frames...)
}

// buffDetachCluster 摘除簇：m169 摘帧与玩家本人的后续帧（NPC 目标没有后续帧）。
// 调用方已把 buff 从战斗列表摘掉。
func (s *Server) buffDetachCluster(target script.Handle, removed combatBuff) (m169 []byte, own [][]byte) {
	m169 = s.buffFrame(false, target, removed)
	if target.Kind == script.KindPlayer {
		if pl := s.playerByKey(target.ID); pl != nil {
			own = s.buffDetachOwnFrames(pl, removed)
		}
	} else if target.Kind == script.KindNPC {
		if f := s.fighterByHandle(target.ID); f != nil {
			s.syncNPCBuffDetach(f, removed.id)
		}
	}
	return m169, own
}

// deliverBuffCluster 直发挂 / 摘簇：目标是玩家 → 只发本人（m169 在前、本人的属性
// / 槽串帧在后）；是 NPC → m169 广播给看得见它的玩家。
func (s *Server) deliverBuffCluster(target script.Handle, m169 []byte, own [][]byte) {
	if target.Kind == script.KindPlayer {
		if pl := s.playerByKey(target.ID); pl != nil {
			if m169 != nil {
				s.sendToClient(pl, m169)
			}
			s.sendFrames(pl, own)
		}
		return
	}
	if f := s.fighterByHandle(target.ID); f != nil && m169 != nil {
		s.npcBroadcast(f, m169)
	}
}

// ---- 清除标志 ----

// detachPlayerBuffsWhere 按条件摘玩家身上的通用 buff（清除标志驱动：脱战清
// EndFightClear、离场清 LeaveSceneClear），逐个发摘除簇。状态机自管的 buff、装备给的
// buff（equipbuff.go 对账摘）不碰。
func (s *Server) detachPlayerBuffsWhere(pl *Player, match func(combatBuff) bool) {
	target := playerHandle(pl)
	st := &pl.combat
	for {
		var removed *combatBuff
		st.mu.Lock()
		s.ensureLiveLocked(st, pl)
		for i := range st.live.buffs {
			if b := st.live.buffs[i]; match(b) && !st.isSelfBuff(b.id) && !b.equip {
				taken := b
				removed = &taken
				st.live.buffs = append(st.live.buffs[:i], st.live.buffs[i+1:]...)
				break
			}
		}
		st.mu.Unlock()
		if removed == nil {
			return
		}
		m169, own := s.buffDetachCluster(target, *removed)
		s.deliverBuffCluster(target, m169, own)
		s.controlEnded(nil, target, *removed) // 受控载体被清：State 对账（control.go）
	}
}

// ---- 跨登录保留（裁决 Q3）----

// persistedBuffLife 存档里一条 buff 的剩余时长（≤0＝已过期，不重挂）：计全部时间
// 的看绝对到期时刻，只计在线时间的看存档那刻的剩余时长。
func persistedBuffLife(ab rolestate.ActiveBuff, now time.Time) time.Duration {
	if ab.LifeTimeType == 1 && ab.ExpireAt > 0 {
		return time.UnixMilli(ab.ExpireAt).Sub(now)
	}
	return time.Duration(ab.RemainMS) * time.Millisecond
}

// persistedBuffs 存档里保留的 buff：OffLineClear=0 的；只计在线时间的换成下线
// 那刻的剩余时长。
func persistedBuffs(buffs []rolestate.ActiveBuff, now time.Time) []rolestate.ActiveBuff {
	var out []rolestate.ActiveBuff
	for _, ab := range buffs {
		if !ab.Persistent {
			continue
		}
		if ab.LifeTimeType != 1 && ab.ExpireAt > 0 {
			ab.RemainMS, ab.ExpireAt = time.UnixMilli(ab.ExpireAt).Sub(now).Milliseconds(), 0
		}
		out = append(out, ab)
	}
	return out
}

// reattachBuffs 登录重挂存档里跨登录保留的 buff：进战斗列表、分槽、按剩余时长排
// 到期。面板（0x0D / 人物数据批的槽串与属性位）与登录 m169 两值帧由随后的进场帧
// 整推带上，这里不发帧；已过期的丢弃。
func (s *Server) reattachBuffs(pl *Player) {
	if !pl.haveRoleState || len(pl.roleState.Buffs) == 0 {
		return
	}
	s.buffCatalogOf()
	now := combatNow()
	type pending struct {
		buff  combatBuff
		state rolestate.ActiveBuff
	}
	var attach []pending
	for _, ab := range pl.roleState.Buffs {
		life := persistedBuffLife(ab, now)
		if ab.ConfigID == "" || life <= 0 {
			continue
		}
		// 存档里留下来的都是 OffLineClear=0 的；其余标志按定义补。
		buff := combatBuff{id: ab.ConfigID, level: ab.Level, category: ab.Category, lua: ab.LuaScript,
			caster: playerHandle(pl), casterName: pl.Name, expireAt: now.Add(life),
			staticData: ab.StaticData, lifeTimeType: ab.LifeTimeType, offLineClear: !ab.Persistent,
			scriptRows: ab.ScriptRows, stacks: ab.Stacks} // 脚本属性行随存档回来（luabuff.go）；叠层层数同
		if lua := s.combatLua(); lua.skills != nil {
			if def, err := lua.skills.Buff(ab.ConfigID, ab.Level); err == nil {
				buffStaticOf(&buff, def)
				buff.offLineClear = !ab.Persistent
				buff.overlay = def.OverlayCount
				if def.EffectType == 3 && def.EffectTimerMS > 0 {
					// 周期型：下一拍的名义时刻从登录起算（到期那拍由 expireBuff 补发）。
					buff.periodMS = def.EffectTimerMS
					buff.tickAt = now.Add(time.Duration(def.EffectTimerMS) * time.Millisecond)
				}
			}
		}
		attach = append(attach, pending{buff: buff, state: ab})
	}
	st := &pl.combat
	st.mu.Lock()
	s.ensureLiveLocked(st, pl)
	kept := make([]rolestate.ActiveBuff, 0, len(attach))
	for _, item := range attach {
		if item.buff.slot == 0 {
			item.buff.slot = allocBuffSlotLocked(st, pl, item.buff.id)
		}
		st.live.buffs = upsertBuff(st.live.buffs, item.buff)
		item.state.StaticData, item.state.Slot = item.buff.staticData, item.buff.slot
		kept = append(kept, item.state)
		life := item.buff.expireAt.Sub(now)
		target, buff := playerHandle(pl), item.buff
		s.after(life, func() { s.expireBuff(target, buff) })
		if buff.periodMS > 0 {
			// 周期型排回周期拍：只排到期的话，跨登录保留的周期 buff 重登后图标在、每拍的
			// 效果（回内力等）停了（部署根这类带时限的 946 个）。脚本挂的持续伤害不在此列——
			// 每拍的数值（dotHP / 脚本对象）不随存档回来，照旧不触发。
			period := buff.periodMS
			s.after(time.Duration(period)*time.Millisecond, func() { s.buffTick(target, buff, period) })
		}
	}
	st.mu.Unlock()
	pl.roleState.Buffs = kept
}

// ---- 数据目录 ----

var (
	buffCatalogMu     sync.Mutex
	buffCatalogCached *buffdata.Catalog
	buffCatalogTried  string
)

// buffCatalogOf buff 目录（进程级缓存，数据根锚定与内功目录同款；全缺返回 nil——
// 身上的 buff 不给属性）。
func (s *Server) buffCatalogOf() *buffdata.Catalog {
	roots := skillDataRoots()
	key := strings.Join(roots, "\x00")
	buffCatalogMu.Lock()
	defer buffCatalogMu.Unlock()
	if key == buffCatalogTried {
		return buffCatalogCached
	}
	buffCatalogTried, buffCatalogCached = key, nil
	for _, root := range roots {
		catalog, err := buffdata.Load(root)
		if err == nil {
			buffCatalogCached = catalog
			s.trace("buff catalog loaded from %s（%d 个 buff）", root, catalog.Stats.Buffs)
			break
		}
	}
	return buffCatalogCached
}

// resetBuffCatalog 清 buff 目录缓存（测试缝；连带撤销 buff 属性包取值面）。
func resetBuffCatalog() {
	buffCatalogMu.Lock()
	buffCatalogTried, buffCatalogCached = "", nil
	buffCatalogMu.Unlock()
}

// registerBuffPacks 给面板登记「身上 buff 的两层属性包」取值面。catalog 为 nil＝
// 撤销。
func registerBuffPacks(catalog *buffdata.Catalog) {
	if catalog == nil {
		entergen.SetBuffPacks(nil)
		return
	}
	entergen.SetBuffPacks(func(buff rolestate.ActiveBuff) ([]string, []string, bool) {
		return catalog.Packs(buff.ConfigID, buff.Level)
	})
}

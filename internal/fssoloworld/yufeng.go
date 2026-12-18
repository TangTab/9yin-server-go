package fssoloworld

// yufeng.go 御风两段流（设计书 §十）：道具（ride_windrunner_*，msg 31）→
// 读条 2s → 蓄力开始（等客户端 249）→ 蓄力完成（真身 buff）→ 10 秒保活；
// C2S 1021 移除 buff 与御风结束清理。
//
// 御风是大轻功的官服硬前置：没有 buf_ride_yufeng 时二段跳必然回落 qinggong_9
//（客户端静默不发大轻功上报）。只能通过道具获得——起跳时静默自动补挂御风是
// 参考仓已撤回的做法，不移植。
//
// 有效期（按天计时，ValidTime×ValidType=2）：首次使用启动（roleState.
// YufengValidUntil，绝对到期）；过期后再用 → 扣件、同步格子、拒绝。物品在
// 使用成功时不扣（官服口径：读条结束也不消耗——御风神水是按天道具）。

import (
	"fmt"
	"strconv"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/itemdata"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
	"github.com/lizhanyin/9yin-server-go/internal/script"
)

// 道具 / 流程常量。
const (
	yufengFuncPackID  = 6168    // item_func_static.ini：interact035 读条动作
	yufengItemType    = 2155    // ride_windrunner_* 的 ItemType
	yufengPowerBarID  = 6200    // m469 [1, 6200] 蓄力条（不是 HoldPowerTime×1000）
	yufengTipRiding   = "11608" // 骑乘操作时不可以使用御风道具
	yufengTipFighting = "11607" // 战斗状态不可用（不消耗、不进冷却）
	// yufengGMCoolCategory gm 路径的冷却类别（ride_windrunner_001 的 24044）。
	yufengGMCoolCategory = 24044
)

var (
	yufengReadMS            = rule.Int32("Yufeng", "ReadTime", "MS", 2000, "读条 2s")                              // 读条 2s
	yufengBodyLifeMS        = rule.Int("Yufeng", "BodyLifeTime", "MS", 600000, "真身服务端生命期 10 分钟（m169 endTime=0）") // 真身服务端生命期 10 分钟（m169 endTime=0）
	yufengKeepAlivePeriod   = rule.Duration("Yufeng", "KeepAlivePeriod", "MS", 10*time.Second, "御风真身的保活周期")
	yufengChargeTimeout     = rule.Duration("Yufeng", "ChargeTimeout", "MS", 30*time.Second, "蓄力 30s 没 249 → 取消（不是自动完成）") // 蓄力 30s 没 249 → 取消（不是自动完成）
	yufengDedupeMS          = rule.Int("Yufeng", "DedupeWindow", "MS", 350, "同格去重（客户端双击连发两帧 31）")                         // 同格去重（客户端双击连发两帧 31）
	yufengDefaultCoolDownMS = rule.Int("Yufeng", "CoolDown", "MS", 20000, "御风道具的冷却缺省")
)

// yufengItemSpec 一件御风道具的取值面。
type yufengItemSpec struct {
	configID     string
	readyBuff    string // WindReadyBuff（缺省 buf_ride_yufeng_ready）
	bodyBuff     string // FuncBuffer（真身）
	holdPowerMS  int    // HoldPowerTime（秒→毫秒）——RideWindState=2 的时刻
	coolCategory int
	coolMS       int
	validDays    int
}

// yufengItemOf 是不是御风道具（FuncPack=6168 或 ItemType=2155）。
func yufengItemOf(def *itemdata.Definition) *yufengItemSpec {
	isYufeng := def.Int("ItemType") == yufengItemType
	if pack, ok := def.FuncPack(); ok && pack.ID == yufengFuncPackID {
		isYufeng = true
	}
	if !isYufeng {
		return nil
	}
	spec := &yufengItemSpec{
		configID:     def.ID(),
		readyBuff:    def.Str("WindReadyBuff"),
		bodyBuff:     def.Str("FuncBuffer"),
		holdPowerMS:  def.Int("HoldPowerTime") * 1000,
		coolCategory: def.Int("CoolDownCategory"),
		coolMS:       def.Int("CoolDownTime"),
		validDays:    def.Int("ValidTime"),
	}
	if spec.readyBuff == "" {
		spec.readyBuff = buffYufengReady
	}
	if spec.bodyBuff == "" {
		spec.bodyBuff = buffRideYufeng
	}
	if spec.coolMS <= 0 {
		spec.coolMS = yufengDefaultCoolDownMS
	}
	return spec
}

// yufengFlow 御风两段流的会话态（Player 上、连接生命周期）。
type yufengFlow struct {
	reading  bool // 读条 2s 进行中（m25 已发、蓄力还没开始）
	charging bool // 蓄力开始（等 249）
	// seq 蓄力代次：读条 / 蓄力中 / 超时取消三类定时器各记下排定时的代次，到点
	// 代次不符即作废——上一轮蓄力的 30 秒超时定时器不能取消下一轮（完成一次后
	// 20 秒冷却一到就能再起，gm 路径更是随时能起）。
	seq       int
	spec      *yufengItemSpec
	lastUseAt time.Time // 350ms 同格去重
	lastSlot  int32
	keepAlive bool // 真身在身，保活在跑
}

// handleYufengItem msg 31 的御风道具分流（六道前置检查顺序本身有讲究：
// 战斗判定必须早退——若放到冷却判定之后拦，会白白给玩家上一个 20 秒 CD）。
// 六道全过才起读条；有效期启动 / 使用绑定在读条结束才落定（yufengReadDone），
// 被拦下的、读条中途被打断的使用都不绑。
func (s *Server) handleYufengItem(pl *Player, index int, view, slot int32, def *itemdata.Definition) {
	spec := yufengItemOf(def)
	st := &pl.roleState

	// 1. 骑乘中 → 系统提示 11608。
	if s.playerRiding(pl) {
		s.yufengTip(pl, yufengTipRiding)
		return
	}
	// 2. 战斗状态 → 提示 11607；不消耗、不进冷却。
	if s.playerFighting(pl) {
		s.yufengTip(pl, yufengTipFighting)
		return
	}
	// 3. 350ms 同格去重。
	flow := &pl.yufeng
	now := time.Now()
	if flow.lastSlot == slot && now.Sub(flow.lastUseAt) < time.Duration(yufengDedupeMS)*time.Millisecond {
		return
	}
	flow.lastUseAt, flow.lastSlot = now, slot
	// 读条进行中 / 蓄力中：静默。
	if flow.reading || flow.charging || pl.itemUseBusy() {
		return
	}
	// 4. 有效期已过 → 扣件、同步格子、拒绝。
	if st.YufengValidUntil > 0 && now.UnixMilli() > st.YufengValidUntil {
		s.consumeYufengItem(pl, index, view, slot)
		s.trace("yufeng: %s 有效期已过，扣件拒绝 client=%d", def.ID(), pl.Conn1)
		return
	}
	// 5. 冷却未到 → 提示（notifyUseItemCooling 同款 1290）。
	nowMS := filetimeMS(combatNow())
	pl.combat.mu.Lock()
	cooling := spec.coolCategory > 0 && cooldownLive(pl.combat.cooldowns, uint32(spec.coolCategory), nowMS)
	pl.combat.mu.Unlock()
	if cooling {
		s.yufengTip(pl, "1290")
		return
	}
	// 6. 读条。首次使用启动有效期（按天计时的件）与使用绑定（逻辑包 BindType=3：御风道具
	// ride_windrunner_001 / 御风神水（永久）；itembind.go「效果落定即绑」）都挪到读条结束
	//（yufengReadDone，2026-12-17）：读条中途走动 / 腾空会打断（interruptYufengRead），被打断
	// 的使用不绑、不启有效期——受理时什么都还没落定，无物可回滚。
	s.yufengStartRead(pl, spec, st.BagItems[index].Seq)
}

// yufengStartRead 读条（T＋0）：m25 [2000, "flow_prepare", "useitem_flow"] →
// State="stand" →（30ms）State="interact035"（吃药同款动作，item_func_static
// [6168]；必须走 State 属性帧驱动动作）。T＋2s 读条结束（yufengReadDone；官服 decode7 帧序）。
// useSeq＝道具行的 Seq（道具路径：读条结束时按它重定位行、落使用绑定）；0＝gm 路径，不绑。
func (s *Server) yufengStartRead(pl *Player, spec *yufengItemSpec, useSeq int64) {
	flow := &pl.yufeng
	flow.reading = true // 读条期间再来一帧 31（或 gm on）静默：不吃双读条
	flow.seq++
	seq := flow.seq
	b := newFrameBuilder(pl)
	b.custom(25, entergen.CustomInt(yufengReadMS),
		entergen.CustomString(prepareFlowName), entergen.CustomString(useItemFlowName))
	b.prop("State", entergen.StringValue("stand"))
	s.sendFrames(pl, b.frames)
	combatAfterFunc(30*time.Millisecond, func() {
		s.onEventLoop(func() {
			if pl.State != PlOnline || !pl.yufeng.reading || pl.yufeng.seq != seq {
				return
			}
			b := newFrameBuilder(pl)
			b.prop("State", entergen.StringValue("interact035"))
			s.sendFrames(pl, b.frames)
		})
	})
	combatAfterFunc(time.Duration(yufengReadMS)*time.Millisecond, func() {
		s.onEventLoop(func() {
			if pl.yufeng.seq != seq {
				return // 被新一轮顶替 / 被移动打断
			}
			pl.yufeng.reading = false // 不在线也要清，免得标记跨会话残留
			if pl.State == PlOnline {
				s.yufengReadDone(pl, spec, useSeq)
			}
		})
	})
	s.trace("yufeng: %s 读条 2s client=%d", spec.configID, pl.Conn1)
}

// yufengReadDone 读条结束（T＋2s）＝这次御风道具用成了：首次使用启动有效期（按天计时的件；
// 此前在受理时启动，2026-12-17 挪到这里）、使用绑定（道具路径；行同步帧插在蓄力开始组的
// 收态之后），再进蓄力开始。
func (s *Server) yufengReadDone(pl *Player, spec *yufengItemSpec, useSeq int64) {
	st := &pl.roleState
	if st.YufengValidUntil == 0 && spec.validDays > 0 {
		st.YufengValidUntil = time.Now().Add(time.Duration(spec.validDays) * 24 * time.Hour).UnixMilli()
		s.trace("yufeng: %s 首次使用，启动 %d 天有效期 client=%d", spec.configID, spec.validDays, pl.Conn1)
	}
	s.yufengChargeStart(pl, spec, s.bindUseCommittedBySeq(pl, useSeq))
	s.sendRoleSave(pl)
}

// interruptYufengRead 御风读条被打断（读条中途走动 / 腾空；itemuse.go itemReadInterruptOnMotion）：
// 清读条态、读条结束定时器代次作废，收尾 m26 → State=""（收掉 interact035）。有效期 / 使用绑定
// 都在读条结束才落定，被打断的使用什么都不发生。
func (s *Server) interruptYufengRead(pl *Player) {
	flow := &pl.yufeng
	if !flow.reading {
		return
	}
	flow.reading = false
	flow.seq++
	flow.lastUseAt = time.Time{} // 同格去重清零：被打断后立刻再右键是新的使用，不是客户端双击的重发
	s.trace("yufeng: 读条被移动打断 client=%d", pl.Conn1)
	if pl.State != PlOnline {
		return
	}
	b := newFrameBuilder(pl)
	b.custom(26)
	b.prop("State", entergen.StringValue(""))
	s.sendFrames(pl, b.frames)
}

// yufengChargeStart 蓄力开始（T＋2s，官服 decode7 帧序）。bindFrames＝使用绑定的行同步帧
// （道具路径；gm 路径空），排在收态之后。
func (s *Server) yufengChargeStart(pl *Player, spec *yufengItemSpec, bindFrames [][]byte) {
	flow := &pl.yufeng
	if flow.charging {
		return
	}
	flow.charging = true
	flow.spec = spec
	flow.seq++
	seq := flow.seq

	b := newFrameBuilder(pl)
	b.custom(26)                                    // 1. m26 []
	b.prop("State", entergen.StringValue("stand"))  // 2. 收掉使用动作（不收 interact035 会一直循环播放）
	b.frames = append(b.frames, bindFrames...)      //    使用绑定的行同步帧（道具路径）
	b.prop("RideWindState", entergen.Int32Value(1)) // 3. 准备
	// 4+5. 准备 buff（等级段 0——写 1 客户端会去查 desc_..._1 显示 key 名）。
	b.frames = append(b.frames, s.qgAddBuffFrames(pl, spec.readyBuff, readyBuffMS, 0)...)
	b.custom(469, entergen.CustomInt(1), entergen.CustomInt(yufengPowerBarID)) // 6. 蓄力条
	b.custom(1, entergen.CustomInt(2), entergen.CustomString("11610"))         // 7.
	// 8. 冷却帧（11610 之后才发）。
	b.frames = append(b.frames, s.yufengCooldownFrames(pl, spec)...)
	if b.err != nil {
		s.trace("yufeng: 蓄力开始组编码失败 client=%d: %v", pl.Conn1, b.err)
		flow.charging = false
		return
	}
	s.sendFrames(pl, b.frames)
	// 9. HoldPowerTime − 1s 时刻：RideWindState = 2（蓄力中）。
	if hold := time.Duration(max(spec.holdPowerMS-1000, 0)) * time.Millisecond; hold > 0 {
		combatAfterFunc(hold, func() {
			s.onEventLoop(func() {
				if pl.State == PlOnline && pl.yufeng.charging && pl.yufeng.seq == seq {
					s.sendToClient(pl, s.yufengStateFrame(pl, 2))
				}
			})
		})
	}
	// 10. 30 秒没收到 249 → 取消（不是自动完成。官服蓄力完全由客户端驱动：
	// 进度条随玩家移动累积，站着不动永远不会有 249——曾做成「到点自动完成」，
	// 表现为玩家没有任何移动，一段时间后自动进入御风状态）。只作用于本轮
	//（代次相符且仍在蓄力）。
	combatAfterFunc(yufengChargeTimeout, func() {
		s.onEventLoop(func() {
			if pl.yufeng.seq == seq && pl.yufeng.charging {
				s.yufengChargeCancel(pl)
			}
		})
	})
	s.trace("yufeng: 蓄力开始（ready=%s hold=%dms）client=%d", spec.readyBuff, spec.holdPowerMS, pl.Conn1)
}

// yufengChargeCancel 蓄力超时取消。
func (s *Server) yufengChargeCancel(pl *Player) {
	flow := &pl.yufeng
	if !flow.charging {
		return
	}
	flow.charging = false
	ready := buffYufengReady
	if flow.spec != nil && flow.spec.readyBuff != "" {
		ready = flow.spec.readyBuff
	}
	flow.spec = nil
	s.qgRemoveBuff(pl, ready, false)
	s.sendToClient(pl, s.yufengStateFrame(pl, 0))
	if m469, err := entergen.CustomMessageFrame(469, entergen.CustomInt(0)); err == nil {
		s.sendToClient(pl, m469) // 关蓄力条
	}
	s.trace("yufeng: 蓄力超时取消 client=%d", pl.Conn1)
}

// handleYufengCharge C2S 249 蓄力完成。
func (s *Server) handleYufengCharge(pl *Player) {
	flow := &pl.yufeng
	if !flow.charging || flow.spec == nil {
		s.trace("yufeng: 249 无蓄力在途，忽略 client=%d", pl.Conn1)
		return
	}
	spec := flow.spec
	flow.charging, flow.spec = false, nil
	flow.seq++ // 本轮的蓄力中 / 超时取消定时器作废

	b := newFrameBuilder(pl)
	// 1+3. 真身 buff：m169 加（endTime＝0——倒计时由 EffectTimer 机制驱动，不靠
	// endTime）＋ BufferInfo 真身槽串（到期也置 0）。
	b.frames = append(b.frames, s.yufengBodyAddFrames(pl, spec.bodyBuff)...)
	// 2. 删准备（带原结束时间——与加帧同一个 i64，配不上客户端 BuffStore 删不掉）。
	b.frames = append(b.frames, s.qgRemoveBuffFrames(pl, spec.readyBuff)...)
	b.custom(1, entergen.CustomInt(2), entergen.CustomString("11611")) // 4.
	b.prop("RideWindState", entergen.Int32Value(3))                    // 5.
	b.custom(469, entergen.CustomInt(0))                               // 6. 必须关蓄力条（不关客户端一直停在蓄力态，轻功链被蓄力态挡住）
	if b.err != nil {
		s.trace("yufeng: 完成组编码失败 client=%d: %v", pl.Conn1, b.err)
		return
	}
	s.sendFrames(pl, b.frames)
	// 7. 每 10 秒保活：m24 [self, 19, 31, 0, 0, buff名, "Buffer", 角色名, 角色名]
	//（官服第二参数是 31，不是 110）；真身不在即停。
	flow.keepAlive = true
	s.yufengKeepAliveTick(pl, spec.bodyBuff)
	s.trace("yufeng: 蓄力完成（body=%s）client=%d", spec.bodyBuff, pl.Conn1)
}

// yufengKeepAliveTick 保活循环（s.after——战斗时钟，事件循环上跑）。
func (s *Server) yufengKeepAliveTick(pl *Player, body string) {
	s.after(yufengKeepAlivePeriod, func() {
		if pl.State != PlOnline || !pl.yufeng.keepAlive || !s.qgHasBuff(pl, body) {
			pl.yufeng.keepAlive = false
			return
		}
		b := newFrameBuilder(pl)
		b.custom(24, b.selfValue(), entergen.CustomInt(19), entergen.CustomInt(31),
			entergen.CustomInt(0), entergen.CustomInt(0),
			entergen.CustomString(body), entergen.CustomString("Buffer"),
			entergen.CustomString(pl.Name), entergen.CustomString(pl.Name))
		if b.err == nil {
			s.sendFrames(pl, b.frames)
		}
		s.yufengKeepAliveTick(pl, body)
	})
}

// handleRemoveBuffCustom C2S 1021 [1021, "buff名"]。
func (s *Server) handleRemoveBuffCustom(pl *Player, message entergen.CustomInbound) {
	if len(message.Values) < 2 {
		return
	}
	name, isText := qgCustomText(message.Values[1])
	if !isText {
		return
	}
	switch name {
	case buffQGGliding:
		// 无条件补删滑翔（客户端自己回落 qinggong_24 并在本地挂上滑翔 buff
		// 之后的补删）。
		s.qgRemoveBuff(pl, buffQGGliding, true)
	case buffRideYufeng, buffRideYufengJinwu:
		// 腾跃 / 冲刺 / 链活跃期间忽略（客户端会把真身当作「应被移除的旧御风
		// 状态」上报；照做则下一次按空格落回轻身术）；链结束后照常移除，并给
		// 3 秒急降宽限。
		if qgLinkOf(pl).qgActive() {
			s.trace("yufeng: 链活跃期间忽略 1021 真身移除 client=%d", pl.Conn1)
			return
		}
		s.yufengEnd(pl, name)
	default:
		s.trace("yufeng: 1021 未受理的 buff %q client=%d", name, pl.Conn1)
	}
}

// yufengEnd 御风结束清：m169 删真身（endTime=0——与加帧同一个值）、槽串清空、
// RideWindState=0、停保活、移速回面板现值；给 3 秒急降宽限。
func (s *Server) yufengEnd(pl *Player, body string) {
	pl.yufeng.keepAlive = false
	link := qgLinkOf(pl)
	link.yufengGraceAt = time.Now().Add(time.Duration(diveGraceMS) * time.Millisecond)
	frames := s.yufengBodyRemoveFrames(pl, body)
	if state := s.yufengStateFrame(pl, 0); state != nil {
		frames = append(frames, state)
	}
	// 御风在身时链清空写的是官服御风基线 12.4/8.5；御风结束显式回面板现值。摘 buff
	// 的 paneldelta 只在真身带移速属性包时才推这两项（buf_ride_yufeng 有 RunSpeedAdd
	// +3.1；金吾真身的属性包未核）——不依赖这一点，免得客户端移速停在 12.4。
	frames = append(frames, s.qgPanelSpeedFrames(pl)...)
	s.sendFrames(pl, frames)
	s.trace("yufeng: 御风结束（%s）client=%d", body, pl.Conn1)
}

// yufengBodyIs 真身是否仍是到期时刻为 exp 的那一挂（重挂会换到期时刻——旧
// 定时器到点不能把新挂的提前摘掉）。
func (s *Server) yufengBodyIs(pl *Player, body string, exp time.Time) bool {
	found := false
	s.withBuffs(playerHandle(pl), func(list *[]combatBuff) {
		for _, current := range *list {
			if current.id == body && current.expireAt.Equal(exp) {
				found = true
			}
		}
	})
	return found
}

// ---- 真身 buff 的手工帧（endTime=0 方言：加 / 删 / 槽串都带 0 到期）----

// yufengBodyAddFrames 挂真身：进战斗列表（服务端 10 分钟生命期）＋首个空闲槽
// ＋面板镜像；帧＝属性位（panelDelta）＋槽串（到期 0）＋m169 加（endTime=0）。
// buf_ride_yufeng 的 RunSpeedAdd +3.1（PropPack 95726）走通用 buff 属性路径，
// 不手写。
func (s *Server) yufengBodyAddFrames(pl *Player, id string) [][]byte {
	lua := s.combatLua()
	if lua.skills == nil {
		return nil
	}
	def, err := lua.skills.Buff(id, 1)
	if err != nil {
		s.trace("yufeng: buff %s 无定义: %v", id, err)
		return nil
	}
	buff := combatBuff{id: def.ID, level: 1, category: def.Category, lua: def.LuaScript,
		caster: playerHandle(pl), casterName: pl.Name,
		expireAt: combatNow().Add(time.Duration(yufengBodyLifeMS) * time.Millisecond)}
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
	// 与 addBuff 同路：buffer_active 钩子照跑（真身不走 addBuff 只是为了到期
	// 时刻与 m169 / 槽串的 0 到期方言，钩子面不缺）。
	if fn := lua.vm.Function(buff.lua, "buffer_active"); fn != nil && buff.handle != 0 {
		fn.Call(script.Ref(target), script.Ref(script.Handle{Kind: script.KindHelper, Helper: script.HelperBuffer, ID: buff.handle}))
	}
	own := s.buffAttachOwnFrames(pl, &buff) // 面板属性位＋技能参数位＋槽串
	if buff.slot != 0 {
		// buffAttachOwnFrames 已带一张计算到期的槽串帧；再压一张 0 到期的
		//（同属性后帧覆盖前帧，客户端终值为 0 到期）。
		if slotFrame := s.buffSlotFrameExpiry(pl, buff.slot, buff, buff.staticData, 0); slotFrame != nil {
			own = append(own, slotFrame)
		}
	}
	m169, err := s.yufengBodyM169(pl, buff, true)
	if err != nil {
		return own
	}
	// 服务端到期清理（10 分钟；只摘这一挂——重挂后旧定时器到点不动新挂的）。
	body, expiry := buff.id, buff.expireAt
	s.after(time.Duration(yufengBodyLifeMS)*time.Millisecond, func() {
		if pl.State == PlOnline && s.yufengBodyIs(pl, body, expiry) {
			s.yufengEnd(pl, body)
		}
	})
	return append(own, m169)
}

// yufengBodyRemoveFrames 删真身：出列表＋释放槽＋面板镜像；帧＝m169 删
// （endTime=0）＋槽串清空＋属性位重推。钩子面与 takeBuff 同路。
func (s *Server) yufengBodyRemoveFrames(pl *Player, id string) [][]byte {
	target := playerHandle(pl)
	var removed *combatBuff
	s.withBuffs(target, func(list *[]combatBuff) {
		for i := range *list {
			if (*list)[i].id == id {
				taken := (*list)[i]
				removed = &taken
				*list = append((*list)[:i], (*list)[i+1:]...)
				return
			}
		}
	})
	if removed == nil {
		return nil
	}
	s.buffBreakHook(target, *removed)
	s.buffRemoveHook(target, *removed)
	own := s.buffDetachOwnFrames(pl, *removed)
	m169, err := s.yufengBodyM169(pl, *removed, false)
	if err != nil {
		return own
	}
	return append([][]byte{m169}, own...)
}

// yufengBodyM169 真身的 m169 加 / 删帧（endTime 恒 0——与官服方言一致；删帧
// 与加帧同一个值，客户端 BuffStore 才配得上对）。
func (s *Server) yufengBodyM169(pl *Player, buff combatBuff, add bool) ([]byte, error) {
	ident := pl.wireIdent().orFixed()
	flag := int32(1)
	if add {
		flag = 0
	}
	return entergen.CustomMessageFrame(169, entergen.CustomInt(flag), entergen.CustomString(buff.id),
		entergen.CustomObject(ident.objectID, ident.ownerID),
		entergen.CustomObject(ident.objectID, ident.ownerID),
		entergen.CustomString(pl.Name), entergen.CustomString(pl.Name),
		entergen.CustomInt64(0), entergen.CustomInt(int32(buff.category)))
}

// buffSlotFrameExpiry 指定到期值的槽串帧（真身倒计时由 EffectTimer 机制驱动，
// 槽串带 0 到期；其余同 buffSlotFrame）。
func (s *Server) buffSlotFrameExpiry(pl *Player, slot int, buff combatBuff, staticData int, expiry int64) []byte {
	text := ""
	ident := pl.wireIdent().orFixed()
	if buff.id != "" {
		text = fmt.Sprintf("%X,%X,%X,%d,%X,0", staticData, ident.objectID, ident.ownerID, buff.level, expiry)
	} else {
		text = s.clearedBuffSlotText(pl, slot, entergen.Identity{ObjectID: ident.objectID, OwnerID: ident.ownerID})
	}
	frame, err := entergen.ObjectPropertyFrame(ident.objectID, ident.ownerID, 0, []entergen.IndexedProperty{
		entergen.NamedProperty("BufferInfo"+strconv.Itoa(slot), entergen.StringValue(text))})
	if err != nil {
		return nil
	}
	return frame
}

// ---- 小工具 ----

// yufengTip m1 [2, 文案键]。
func (s *Server) yufengTip(pl *Player, key string) {
	b := newFrameBuilder(pl)
	b.custom(1, entergen.CustomInt(2), entergen.CustomString(key))
	s.sendFrames(pl, b.frames)
}

// yufengStateFrame RideWindState 单属性帧（官服 83：准备 1 → 蓄力中 2 →
// 真身 3 → 结束 0）。
func (s *Server) yufengStateFrame(pl *Player, state int32) []byte {
	frame, err := playerPropertyFrame(pl, entergen.NamedProperty("RideWindState", entergen.Int32Value(state)))
	if err != nil {
		return nil
	}
	return frame
}

// playerRiding 骑乘中判定（mount.go 的会话态）。
func (s *Server) playerRiding(pl *Player) bool { return pl.ride.mounted }

// playerFighting 战斗状态判定：脱战时刻未过，或还在战斗态（对手没走时玩家
// 会留在 LogicState=1 到关系行超时，combatcore.go playerCalm）。
func (s *Server) playerFighting(pl *Player) bool {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.calmAt.After(combatNow()) || (st.live.ready && st.live.logic == logicFighting)
}

// consumeYufengItem 扣件＋同步格子（有效期已过的死件）。
func (s *Server) consumeYufengItem(pl *Player, index int, view, slot int32) {
	st := &pl.roleState
	if index < 0 || index >= len(st.BagItems) {
		return
	}
	s.sendFrames(pl, s.consumeItemFrame(pl, index, view, slot))
	st.YufengValidUntil = 0
	s.sendRoleSave(pl)
}

// itemUseBusy 读条进行中（msg 31 管线的闸）。
func (pl *Player) itemUseBusy() bool {
	pl.itemUseMu.Lock()
	defer pl.itemUseMu.Unlock()
	return pl.itemUse != nil
}

// yufengCooldownFrames 道具冷却帧（11610 之后才发）：行 36（0x11 零行 → 0x13
// 四列：类别 / 开始 / 结束 / FFFF）。同时镜像进冷却表（前置检查 rule 5 的闸）。
//
// 不照搬官服「行 0 两列（同时长）＋ 行 1 两列（时长 0）」：官服表的 0 / 1 行
// 是公共冷却的固定布局位，本仓冷却表是**动态行**（按施放追加、按过期清扫），
// 行 0 / 1 上可能是任意技能的个人冷却 / 窗口行——改写它们的起止等于把那个
// 技能的冷却凭空拉成 20 秒（服务端闸与客户端冷却环一起错）。
func (s *Server) yufengCooldownFrames(pl *Player, spec *yufengItemSpec) [][]byte {
	if spec.coolCategory <= 0 {
		return nil
	}
	ident := pl.wireIdent()
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	w := &cooldownRowWriter{objectID: ident.objectID, ownerID: ident.ownerID,
		record: clientdata.MustRecordIndexByName("cooldown_rec"),
		rows:   append([]cooldownRow(nil), st.cooldowns...)}
	nowMS := filetimeMS(combatNow())
	entry := cooldownRow{category: uint32(spec.coolCategory), start: nowMS,
		end: nowMS + int64(spec.coolMS), team: cooldownTeamNone}
	if err := qgWriteFixedCooldownRow(w, 36, entry, nowMS); err != nil {
		s.trace("yufeng: 冷却行 36 写入编码失败 client=%d: %v", pl.Conn1, err)
		return nil
	}
	st.cooldowns = w.rows
	return w.frames
}

// gmYufengOn gm yufeng on：走与道具相同的两段流（读条 → 蓄力开始；完成仍要
// 客户端 249），跳过道具前置检查。
func (s *Server) gmYufengOn(pl *Player) {
	if pl.yufeng.reading || pl.yufeng.charging {
		s.trace("yufeng: gm on 读条 / 蓄力已在途 client=%d", pl.Conn1)
		return
	}
	spec := &yufengItemSpec{configID: "gm", readyBuff: buffYufengReady, bodyBuff: buffRideYufeng,
		holdPowerMS: 6000, coolCategory: yufengGMCoolCategory, coolMS: yufengDefaultCoolDownMS}
	s.yufengStartRead(pl, spec, 0)
}

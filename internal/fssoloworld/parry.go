package fssoloworld

// C2S 54 手动格挡（含非战斗态）。方言按参考端 protocol-probe 820f79a
// 真机多轮定版移植，并经 2026-11-24 官服抓包（初始账号登陆-任务-入门2）
// 逐帧复核。
//
// ★非战斗格挡的总开关在客户端本地，服务端开不了这道门：设置界面
// 「调节战斗的自由度」里的「非战斗状态可招架」复选框（systeminfo.ini
// [Config] fightparry，默认 0；即 107/705 个性配置串第 94 字节，见
// docs/official/非战斗格挡开关与705个性配置字段表.md）。未勾选时客户端
// 本地拒绝进入格挡，m54 恒发基调——2026-11-23 早真机 415 条全程无按压
// 令牌即此。此前「按下即塌／需 LogicState=1 撑持」都是在该开关关闭下
// 的误判：撑持只是把客户端强推进战斗态才让它肯格挡。
//
//   - 双形判定：值 0/1 直判（fork 协议模式：0=按下、非 0=松开，Java
//     handleManualParry engage==0 同义）；其它值=官服族状态上报（B 线
//     官方方言登录后客户端每帧广播：基调=登录后首条上报值=未格挡、
//     按压=基调+K——2026-11-15 57719 会话 6984 条同值定案 + 2026-11-23
//     官方女号完整引导抓包 197 条全量复核（六纪元同差 K=0x11D5DA29、
//     长按 ~1.3s 周期重发按压令牌、松开回基调并重发、令牌按副本切景
//     轮换且纯客户端生成，详见 docs/official/官方女号抓包m54手动格挡
//     全解.md）。既非基调也非基调+K 的异值=轮换新基调，采纳并复位
//     （旧「首条基调永久锁存」在轮换后会把闲时心跳全量误判为按下，
//     造成永不松开的幻影格挡）。我方服务端走 B 线官方登录，真机
//     64344 会话全程恒 1=基调闲时上报）。
//   - 无变迁零帧（状态上报回帧会自激成洪流）；游离重复松开回帧重同步。
//   - 应答走官服簇，按压与松开同一形态、不分战斗与否（InParry 与
//     InManualParry 恒双置）——fork 客户端格挡认知锚在 fighter 资源上，
//     只置 InManualParry 不举架。
//   - 不碰 LogicState。官服按压簇（2026-11-24 抓包 7 次连按，全程
//     LogicState=0）= MoveSpeed=1.17 → RunSpeedAdd=-2.73 → InParry=1 →
//     ParryUpSpeedAdd=-3 → BufferInfo2 槽串 → m169(0,"BuffInParry") →
//     InManualParry=1，松开逐项还原，全程无 LogicState 帧。旧「按下升 1／
//     松开回 0 撑持」会让客户端瞬时进入战斗状态，松开回 0 还会误清真实
//     战斗架势——开关勾选后架势由客户端自己维持，撑持已撤。

import (
	"fmt"
	"math"
	"strconv"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
)

// parrySlowFactor / parryRunAddFactor 格挡减速参数：按压时合速度 MoveSpeed 与
// RunSpeedAdd 都在面板现值上加减掉白板跑速（面板 RunSpeed，新号 3.9）的一份
// ——MoveSpeed = 白板×parrySlowFactor＋现加成，RunSpeedAdd = 白板×
// parryRunAddFactor＋现加成。官服两档基值都成立：新号 3.9/0 → 1.17/−2.73
// （2026-11-24 抓包），带 +0.6 移速加成的号 4.5/0.6 → 1.77/−2.13（资料\战斗
// 15 份抓包）；松开都回当时的面板现值。
// parryUpSpeedDelta / parryUpSpeedIdleDelta ParryUpSpeedAdd 的战斗档差／非战斗
// 档差（新号 0→-1 / 0→-3），加在面板现值上，松开回现值。
var (
	parrySlowFactor       = rule.Float("FightAttribute", "ParrySlowFactor", "Value", 0.3, "持架时移动速度系数（剩 30%）")
	parryRunAddFactor     = rule.Float("FightAttribute", "ParryRunAddFactor", "Value", -0.7, "持架时 RunSpeedAdd 的比例（−70%）")
	parryUpSpeedDelta     = rule.Int32("FightAttribute", "ParryUpSpeedDelta", "Value", -1, "持架时 ParryUpSpeedAdd 的战斗态差")
	parryUpSpeedIdleDelta = rule.Int32("FightAttribute", "ParryUpSpeedIdleDelta", "Value", -3, "持架时 ParryUpSpeedAdd 的非战斗态差")
)

// parryBuffName 格挡 buff（StaticData 4558=0x11CE，BufferInfoN 槽串首段；
// 无时长租约——挂/撤全走 m169 事件对与槽串登记）。
const parryBuffName = "BuffInParry"

// clientCustomParryState C2S msg54 格挡状态 [54, numeric]。
const clientCustomParryState int32 = 54

// parryTokenDelta 官方客户端按压令牌与基调的恒定差（0x11D5DA29；
// 2026-11-23 官方女号抓包六个纪元同差定案，按压=基调+K 且长按期间
// 周期重发同值——服务端据此区分「长按重发」与「切景轮换新基调」）。
const parryTokenDelta int64 = 299227689

// parryValueTotal 招架耐力总量（应答帧口径；无存档会话按新号基线 72）。
func (s *Server) parryValueTotal(pl *Player) int32 {
	if pl.haveRoleState {
		if total := int32(pl.roleState.Parry); total > 0 {
			return total
		}
	}
	return 72
}

// handleParryState C2S 54：纯基调状态机 + 官服应答簇（不碰 LogicState）。
// 基调语义统一覆盖双方言：B 线登录客户端闲时恒发基调（真机 64344 会话
// 恒 1、~1/s），按压发异值；0=按下的 fork 二值方言由 0/1 直判分支覆盖。
// 无变迁恒零帧（官服对长按期间的按压令牌重发同样零应答）。
func (s *Server) handleParryState(pl *Player, message entergen.CustomInbound) {
	if len(message.Values) < 2 {
		return
	}
	value, ok := parryNumericValue(message.Values[1])
	if !ok {
		return
	}
	engage := s.parryStateReport(pl, value)

	pl.parryMu.Lock()
	already := pl.parrying
	ack := pl.manualParryAck
	pl.parryMu.Unlock()
	if !engage && !already && ack {
		// 施放中被承认过的按键松开（未举架）：单帧 InManualParry=0、清回执位，
		// 没有松开簇（没架可松）。
		pl.parryMu.Lock()
		pl.manualParryAck = false
		pl.parryMu.Unlock()
		s.sendParryProp(pl, entergen.NamedProperty("InManualParry", entergen.Int32Value(0)))
		return
	}
	if already == engage {
		return // 无变迁零帧（回帧自激成洪流）
	}
	if engage && s.castingMovableSkill(pl) {
		// 释放可移动的招式（NoLimit）期间按压（用户 2026-12-14 裁决「不能进入
		// 格挡」；官服挑战包 tjj07 太极剑舞 457.575–457.704）：承认按键但不举架
		// ——ParryValue → ParryRatio → ParryValue → InManualParry=1 四帧，不置
		// InParry、不挂 BuffInParry、不减移速；长按重发（回执位已置）与官服一样
		// 零应答。收招后的第一条按压照常举架（官服 465.093→465.220 完整按压簇）。
		// 格挡值 ≤ 0 / CantParry 不过的照旧零帧（与那两道闸的方言一致）。
		if s.canEnterParry(pl) && !ack {
			pl.parryMu.Lock()
			pl.manualParryAck = true
			pl.parryMu.Unlock()
			s.sendManualParryAckDuringCast(pl)
		}
		s.trace("manual parry deferred: no-limit cast, parry value %d/%d ack=%t client=%d",
			s.parryValue(pl), s.parryValueTotal(pl), ack, pl.Conn1)
		return
	}
	if engage && !s.canEnterParry(pl) {
		// 格挡值 ≤ 0（用户 2026-12-02 裁决；parryvalue.go）或身上有 CantParry（破架
		// debuff）不能进入格挡：不置格挡态、零帧——客户端的架势锚在服务端的
		// InParry 帧上，不举架。长按期间客户端会周期重发按压令牌，条件解除后的
		// 下一次按压照常受理。
		s.trace("manual parry rejected: parry value %d/%d cantParry=%t client=%d", s.parryValue(pl), s.parryValueTotal(pl),
			currentPanelSnapshot(pl).Slot("CantParry") > 0, pl.Conn1)
		return
	}
	s.setParrying(pl, engage)
	s.trace("manual parry engage=%t value=%d baseline=%d client=%d",
		engage, value, pl.parryBaseline, pl.Conn1)
}

// sendManualParryAckDuringCast 可移动的招式施放中按压的官服应答（挑战包
// tjj07 457.615–457.704）：格挡值 meter 全量同步（ParryValue 发两遍——官服
// 两个推送路径各一次，照抄）＋ InManualParry=1。只承认按键意图，不举架。
func (s *Server) sendManualParryAckDuringCast(pl *Player) {
	parry, total := s.parryValue(pl), s.parryValueTotal(pl)
	for _, prop := range []entergen.IndexedProperty{
		entergen.NamedProperty("ParryValue", entergen.Int32Value(parry)),
		entergen.NamedProperty("ParryRatio", entergen.Int32Value(hpRatio(int(parry), int(total)))),
		entergen.NamedProperty("ParryValue", entergen.Int32Value(parry)),
		entergen.NamedProperty("InManualParry", entergen.Int32Value(1)),
	} {
		s.sendParryProp(pl, prop)
	}
}

// setParrying 格挡权威位变迁的唯一落点（按下 true／松开 false）：架起时给格挡
// buff 占第一个空闲 BufferInfo 槽，松开时清同一槽并释放登记，然后发官服应答
// 簇。调用方不持 pl.parryMu / combatState.mu。
func (s *Server) setParrying(pl *Player, parrying bool) {
	if parrying {
		st := &pl.combat
		st.mu.Lock()
		slot := allocBuffSlotLocked(st, pl, parryBuffName)
		st.mu.Unlock()
		pl.parryMu.Lock()
		pl.parrying, pl.parrySlot, pl.manualParryAck = true, slot, true
		pl.parryMu.Unlock()
		s.sendParryStateFrame(pl)
		return
	}
	pl.parryMu.Lock()
	slot := pl.parrySlot
	pl.parrying, pl.manualParryAck = false, false
	pl.parryMu.Unlock()
	s.sendParryStateFrame(pl) // 先发松开簇：带着槽号去清同一槽的串
	pl.parryMu.Lock()
	pl.parrySlot = 0
	pl.parryMu.Unlock()
	if slot != 0 {
		st := &pl.combat
		st.mu.Lock()
		releaseBuffSlotLocked(st, slot, parryBuffName)
		st.mu.Unlock()
	}
}

// parryStateReport 官服族状态上报解码（2026-11-23 官方女号抓包 197 条
// 全量复核）：基调=首条上报值（未格挡）；按压令牌恒为基调+K（六纪元
// 同差定案，且长按期间 ~1.3s 周期重发按压令牌、松开回基调并重发）；
// 令牌按副本切景轮换且纯客户端生成（双向流零下发）——既非基调也非
// 基调+K 的异值只可能是轮换后的新基调，采纳之并复位格挡态。否则轮换
// 后闲时心跳全部误判为按下，造成永不松开的幻影格挡（按下即塌同族）。
// 值域 {0,1} 走 fork 二值方言直判（0=按下，与基调采集无序：基调若先
// 锁 0 也不会反判）。
func (s *Server) parryStateReport(pl *Player, value int64) bool {
	pl.parryMu.Lock()
	defer pl.parryMu.Unlock()
	if pl.parryBaseline == 0 {
		if value == 0 {
			// fork 二值方言首报即按下（哨兵 0 与按下值撞车）：锚定
			// 空闲值 1 后直判，避免基调锁 0 造成永久反判。
			pl.parryBaseline = 1
			return true
		}
		pl.parryBaseline = value
		return false
	}
	if value == pl.parryBaseline {
		return false
	}
	if value == pl.parryBaseline+parryTokenDelta {
		return true
	}
	if value == 0 || value == 1 {
		return value == 0
	}
	pl.parryBaseline = value
	return false
}

// sendParryStateFrame 官服应答簇（逐属性单帧）。按压与松开同一形态、不分战斗
// 与否——2026-12-03 复核 资料\战斗 下 15 份官服抓包（格挡 / 切换武器与招架 /
// 技能4–6 / 挑战 …，几百次按压）：LogicState=0 / 1 / 2 三种状态下簇形与数值
// 完全一致；docs/official/非战斗格挡开关与705个性配置字段表.md §三 所引的
// 2026-11-24 抓包（连按 7 次、LogicState 全程 0）原始帧同样是完整七帧，那里
// 「无 MoveSpeed/RunSpeedAdd、无 BufferInfo2」是误读。
//
//	按压 MoveSpeed → RunSpeedAdd → InParry=1 → ParryUpSpeedAdd → BufferInfoN
//	     槽串 → m169(0,"BuffInParry") → InManualParry=1
//	松开 m169(1) 簇首 → BufferInfoN 清空 → InParry=0 → MoveSpeed →
//	     RunSpeedAdd → ParryUpSpeedAdd → InManualParry=0
//
// 数值都取玩家面板现值（parrySpeeds / parryUpSpeedValue）：按压时 MoveSpeed、
// RunSpeedAdd 各减掉白板跑速的 70%，ParryUpSpeedAdd 加档差；松开回现值
// （官服 4.5/0.6/10 → 1.77/−2.13/−93 → 4.5/0.6/10；新号 3.9/0/0 →
// 1.17/−2.73/−3 → 3.9/0/0）。
//
// 旧实现按「松开那一刻是否在战斗」选簇（战斗七帧／非战斗四帧）：战斗中按下、
// 脱战（LogicState=2）后松开走了四帧簇，MoveSpeed / RunSpeedAdd / BufferInfo
// 的格挡槽串再没还原——客户端就此永久保留格挡态、移速停在 30%，直到重登
// （2026-12-03 真机会话 55887：s2c #3635 按下、#3914 松开）。
//
// 格挡 buff 占第一个空闲 BufferInfo 槽（官服随号而异，BufferInfo2/4/5 都出现
// 过），松开清同一槽；没占到槽（24 个全占、或架位不是经按压登记的）两簇都不
// 带槽串帧。ParryValue 是按值变更推送的耐力 meter（parryRegen），不入簇；全程
// 不碰 LogicState。
func (s *Server) sendParryStateFrame(pl *Player) {
	pl.parryMu.Lock()
	parrying := pl.parrying
	pl.parryMu.Unlock()
	props := s.parryClusterProps(pl)
	if parrying {
		// 槽串之后、InManualParry 之前挂 m169：有槽串帧时排在第 5 位之后，没有时排在第 4 位之后。
		noticeAt := parryClusterBuffNotice
		if len(props) == parryClusterBuffNotice+2 {
			noticeAt++
		}
		for i, prop := range props {
			if i == noticeAt {
				s.sendParryBuffNotice(pl, true)
			}
			s.sendParryProp(pl, prop)
		}
		return
	}
	s.sendParryBuffNotice(pl, false) // 簇首
	for _, prop := range props {
		s.sendParryProp(pl, prop)
	}
}

// parryClusterBuffNotice 按压簇（不带槽串帧时 5 帧）里 m169 挂载帧的位置：排在
// ParryUpSpeedAdd 之后；带槽串帧时顺延到它之后。
const parryClusterBuffNotice = 4

// parryClusterProps 官服应答簇的属性帧（不含 m169；帧序见 sendParryStateFrame）。按压与
// 松开同一形态、不分战斗与否；数值取面板现值。不发帧——按压 / 松开直发，出招受理链
// （parry.go releaseParryOnCastLocked）把它排进受理簇。槽串帧在簇里的位置随按压 /
// 松开而异，所以 m169 由调用方按上面的位置自己插。
func (s *Server) parryClusterProps(pl *Player) []entergen.IndexedProperty {
	pl.parryMu.Lock()
	parrying, slot := pl.parrying, pl.parrySlot
	pl.parryMu.Unlock()
	snap := currentPanelSnapshot(pl)
	move, runAdd := parrySpeeds(snap, parrying)
	up := entergen.NamedProperty("ParryUpSpeedAdd", entergen.Int32Value(s.parryUpSpeedValue(pl, snap, parrying)))
	if parrying {
		props := []entergen.IndexedProperty{entergen.NamedProperty("MoveSpeed", entergen.Float32Value(move)),
			entergen.NamedProperty("RunSpeedAdd", entergen.Float32Value(runAdd)),
			entergen.NamedProperty("InParry", entergen.Int32Value(1)), up}
		if slot != 0 {
			props = append(props, s.parryBuffSlotProperty(pl, slot, false))
		}
		return append(props, entergen.NamedProperty("InManualParry", entergen.Int32Value(1)))
	}
	var props []entergen.IndexedProperty
	if slot != 0 {
		props = append(props, s.parryBuffSlotProperty(pl, slot, true))
	}
	props = append(props, entergen.NamedProperty("InParry", entergen.Int32Value(0)),
		entergen.NamedProperty("MoveSpeed", entergen.Float32Value(move)),
		entergen.NamedProperty("RunSpeedAdd", entergen.Float32Value(runAdd)), up,
		entergen.NamedProperty("InManualParry", entergen.Int32Value(0)))
	return props
}

// releaseParryOnCastLocked 出招受理时松手动格挡（用户 2026-12-12 裁决「出招松手动格挡」）：
// 官服出任何技能都先松架——技能.pcapng 828.653：CurSkillID → CurSkillTarget → 格挡松开簇
// （m169 摘 BuffInParry → 槽串清空 → InParry=0 → MoveSpeed → RunSpeedAdd → ParryUpSpeedAdd
// → InManualParry=0）→ 冷却行 → 蓝量 → m20。松开簇排进受理簇 b 的当前位置；没有在架
// 零帧。调用方持 combatState.mu（出招受理链里）；parryUpSpeedValue 松架时不进这把锁。
func (s *Server) releaseParryOnCastLocked(pl *Player, st *combatState, b *frameBuilder) {
	if b.err != nil {
		return // 受理簇里已经有帧编坏了，这一招到不了客户端：不松
	}
	pl.parryMu.Lock()
	held := pl.parrying
	pl.parrying = false
	pl.parryMu.Unlock()
	if !held {
		return
	}
	props := s.parryClusterProps(pl) // 此时 parrying 已清：拿到的是松开簇
	b.add(s.parryBuffNoticeFrame(pl, false))
	for _, prop := range props {
		b.add(playerPropertyFrame(pl, prop))
	}
	pl.parryMu.Lock()
	slot := pl.parrySlot
	pl.parrySlot = 0
	pl.parryMu.Unlock()
	if slot != 0 {
		releaseBuffSlotLocked(st, slot, parryBuffName)
	}
	s.trace("manual parry released on skill cast client=%d", pl.Conn1)
}

// parrySpeeds 面板现值口径的合速度与跑速加成（MoveSpeed＝RunSpeed＋
// RunSpeedAdd，与 0x0D 物化帧、paneldelta 同口径）；parrying 时各加减掉白板
// 跑速（面板 RunSpeed）的 70%。
func parrySpeeds(snap *entergen.PanelSnapshot, parrying bool) (move, runAdd float32) {
	white, add := snap.X("RunSpeed"), snap.Slot("RunSpeedAdd")
	if parrying {
		return float32(white*parrySlowFactor + add), float32(white*parryRunAddFactor + add)
	}
	return float32(white + add), float32(add)
}

// parryUpSpeedValue ParryUpSpeedAdd 的下发值：面板现值加档差（战斗 −1／
// 非战斗 −3），松开回现值。
func (s *Server) parryUpSpeedValue(pl *Player, snap *entergen.PanelSnapshot, parrying bool) int32 {
	value := int32(math.Round(snap.Slot("ParryUpSpeedAdd")))
	if !parrying {
		return value
	}
	st := &pl.combat
	st.mu.Lock()
	inCombat := st.live.ready && st.live.logic == logicFighting
	st.mu.Unlock()
	if inCombat {
		return value + parryUpSpeedDelta
	}
	return value + parryUpSpeedIdleDelta
}

// parryBuffSlotProperty 格挡 buff 的 BufferInfoN 槽串属性：架中为
// "11CE,对象,own,1,0,0"（静态包号 4558、等级 1、无到期），松开为空串——格挡 buff
// 当时落的是槽 4 而运行内功此后拿到了常驻 buff 时，清槽帧改写成运行书 buff 的
// 槽串（buffpanel.go clearedBuffSlotText）。
func (s *Server) parryBuffSlotProperty(pl *Player, slot int, clear bool) entergen.IndexedProperty {
	text := ""
	id := pl.wireIdent()
	if !clear {
		text = fmt.Sprintf("11CE,%X,%X,1,0,0", id.objectID, id.ownerID)
	} else {
		text = s.clearedBuffSlotText(pl, slot, entergen.Identity{ObjectID: id.objectID, OwnerID: id.ownerID})
	}
	return entergen.NamedProperty("BufferInfo"+strconv.Itoa(slot), entergen.StringValue(text))
}

// sendParryProp 单属性 0x10 帧（官服簇逐属性方言）。
func (s *Server) sendParryProp(pl *Player, prop entergen.IndexedProperty) {
	if frame, err := playerPropertyFrame(pl, prop); err == nil {
		s.sendToClient(pl, frame)
	} else {
		s.trace("parry prop frame encode failed client=%d: %v", pl.Conn1, err)
	}
}

// sendParryBuffNotice m169 格挡 buff 挂/撤（BuffInParry=StaticData 4558
// 无时长租约：到期段恒 0；目标/施法者=本人，名字对=角色名）。
func (s *Server) sendParryBuffNotice(pl *Player, add bool) {
	frame, err := s.parryBuffNoticeFrame(pl, add)
	if err != nil {
		s.trace("parry buff notice encode failed client=%d: %v", pl.Conn1, err)
		return
	}
	s.sendToClient(pl, frame)
}

// parryBuffNoticeFrame m169 格挡 buff 挂/撤帧（不出线路：直发与排进受理簇共用）。
func (s *Server) parryBuffNoticeFrame(pl *Player, add bool) ([]byte, error) {
	id := pl.wireIdent()
	flag := int32(1)
	if add {
		flag = 0
	}
	return entergen.CustomMessageFrame(entergen.MsgBuff,
		entergen.CustomInt(flag),
		entergen.CustomString(parryBuffName),
		entergen.CustomObject(id.objectID, id.ownerID),
		entergen.CustomObject(id.objectID, id.ownerID),
		entergen.CustomString(pl.Name),
		entergen.CustomString(pl.Name),
		entergen.CustomInt64(0),
		entergen.CustomInt(0))
}

// parryNumericValue m54 值域统一提取（tag2/3/4/5 积分形态）。
func parryNumericValue(value entergen.CustomInboundValue) (int64, bool) {
	switch value.Type {
	case 2:
		return int64(value.Int32), true
	case 3:
		return value.Int64, true
	case 4, 5:
		number, ok := value.ExactInt32()
		if !ok {
			return 0, false
		}
		return int64(number), true
	default:
		return 0, false
	}
}

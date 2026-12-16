package fssoloworld

// qinggonghold.go 按住型初级轻功的服务端状态机：qgdefine 里 UseType=1 且带状态
// buff 的动作——神行无踪 qinggong_8（buf_qg_fast 疾跑）、踏波行 qinggong_2
// （buf_qg_drift 踏水）、壁虎游墙 qinggong_10 / 上天梯 qinggong_11（buf_qg_climb
// 爬墙）、遁沙行 qinggong_26（buf_qg_under_sand）、轻身术 qinggong_9（buf_qg_light
// 缓降）。链动作 20..25 在 qinggonglink.go；纤云步法一族 14..19 也是 UseType=1
// 但没有状态 buff，不上这条通路。
//
// 轻身术（2026-12-15 接入）：空中按住跳跃键＝缓降，客户端同样连发 qinggong_9 marker 1、
// 松开 marker 0（会话 50704：C#5536–5552 连发 16 条，落地后 C#5562 收回）。此前被当成
// 「另有语义」排除在这条通路外——不扣点、不挂 buff，按住没有任何反应。官服形与本通路
// 一致（资料\江湖禁地-暮色.pcapng 等 5 份有轻身术上报的抓包：按下＝点数帧 → 槽串 → m169 加 buf_qg_light，
// 连发零应答；松开＝m169 摘 → 清槽，缓降不在身时零应答），客户端引擎的空中判定也是按
// 名字查这张 buff（fxgamelogic.dll 0x11b16aa0：身上有 buf_qg_light 就不许再空中跳）。
// 与其它按住型唯一的差别在链路侧（qinggonglink.go handleQingGongAction）：松开上报
// 只摘缓降、不清链；冲刺窗口内的按下上报忽略。
//
// 客户端上报（参考仓真机日志 2026-09-20 16:20：按住神行无踪的逐帧记录）：
//
//	按下   216 [qinggong_8, 1]
//	按住中 连发同一个 216 [qinggong_8, 1]（一秒数条）
//	松开   216 [qinggong_8, 0]
//
// 服务端受理（与参考仓 TestShenXingWuZongDedupees… 同口径）：首条扣 qgdefine Consume
// ＋挂状态 buff；状态在身时的连发不重复扣点；松开摘 buff。疾跑的提速就是这张 buff
// 带的——buf_qg_fast 逐级行 @PropModifyPackRec=6311（RunSpeedAdd +3，3.9＋3＝
// qgdefine Para1 的 6.9），走通用 buff 路径（面板来源＋RunSpeedAdd / MoveSpeed 重推）。
// 此前 216 的 marker=1 一律丢弃：既不扣点也不挂 buff，按住触发键没有任何反应。
//
// 持续消耗按数据走：状态 buff 逐级行的 CCQGP（官方 Buffer 对象「持续修改轻功点」）每
// EffectTimer 一拍——状态 buff 的 1 级行都是 1000ms 一拍：踏水 / 疾跑 / 爬墙 −7、缓降 −10、
// 遁沙 −1、泳姿 −4。心法当前层的 @BuffModifyPackRec（modifypack/buffpack.ini 的
// r=<buff>,0,CCQGP,<n>,0：「踏水消耗减 n」「神行消耗减 n」……）在拍上直加进去，按目标
// buff 各减各的——这是那组心法唯一的效果落点。扣点期间普通池照常回复（官服形：每 3 秒
// 一拍、按档 +10 / +5 / +3，见 qingGongPump），轻功值见底状态即结束。玩家离场即出玩家
// 表，在途的扣点拍查不到 buff 自收，不用另挂离场清理。
// 〔假设〕拍长与每拍点数取自数据表；官服疾跑样本印证了每约 1.0 秒 −7，缓降按住都不足一拍。

import (
	"math"
	"strconv"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/qinggong"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

// qgTypeLight 轻身术的动作号（按住型：空中按住跳跃键缓降；与链路的交集见 qinggonglink.go）。
const qgTypeLight = 9

// qgHoldBuffParam 心法 buff 包改的那个参数（每拍持续修改轻功点）。
const qgHoldBuffParam = "CCQGP"

// qgHoldDef 按住型初级轻功的动作定义：UseType=1（按住持续）且带状态 buff。链动作
// （20..25）不算；目录缺席 false。
func qgHoldDef(num int, name string) (qinggong.Definition, bool) {
	if qingGongCatalogSet == nil || qinggong.IsAdvancedType(num) {
		return qinggong.Definition{}, false
	}
	def, ok := qingGongCatalogSet.Actions.Lookup(name)
	if !ok || def.UseType != 1 || def.BufferID == "" {
		return qinggong.Definition{}, false
	}
	return def, true
}

// qgSpendQingGong 普通池扣点（按住型轻功的起步消耗），返回剩余点数；不足返回 false
// （拒绝，不回满）。**不发帧**，由调用方按帧序放（qgSpendGJ 的普通池同款）。
func (s *Server) qgSpendQingGong(pl *Player, base int32) (int, bool) {
	st := &pl.combat
	st.mu.Lock()
	s.ensureVitalsLocked(st, pl)
	mul := s.playerPanel(pl)["QingGongConsumeMul"]
	cost := int(qgConsumeCost(base, mul))
	if st.qinggong < cost {
		pool := st.qinggong
		st.mu.Unlock()
		return pool, false
	}
	st.qinggong -= cost
	pool := st.qinggong
	st.mu.Unlock()
	return pool, true
}

// qgAcceptHold 按下：首条上报扣 Consume、挂状态 buff、起扣点定时器。状态在身时收到
// 同一动作的连发＝按住中，不重复扣点（buff 已不在——到期 / 被清——则算重新按下）。
func (s *Server) qgAcceptHold(pl *Player, def qinggong.Definition) {
	if s.qgControlled(pl) {
		return // 禁轻功的受控在身（control.go）
	}
	link := qgLinkOf(pl)
	if link.hold == def.ID && s.qgHasBuff(pl, def.BufferID) {
		return
	}
	if !qingGongCategoryKnown(&pl.roleState, def.ID) {
		s.trace("qinggong: %s 未学，按住上报忽略 client=%d", def.ID, pl.Conn1)
		return
	}
	lua := s.combatLua()
	if lua.skills == nil {
		return
	}
	buff, err := lua.skills.Buff(def.BufferID, 1)
	if err != nil {
		s.trace("qinggong: %s 的状态 buff %s 无定义: %v", def.ID, def.BufferID, err)
		return
	}
	// 另一个按住型动作在身：先结束它（状态 buff 同一个替换类，互斥）。
	if link.hold != "" {
		s.qgEndHold(pl, "切换动作", true)
	}
	// 初级轻功开始＝链路结束（腾跃 / 滑翔态里按下神行：链清空应答在前）。
	if link.qgActive() {
		s.qgClearChain(pl, "初级轻功开始")
	}
	cost := int(qgConsumeCost(def.Consume, s.playerPanel(pl)["QingGongConsumeMul"]))
	pool, ok := s.qgSpendQingGong(pl, def.Consume)
	if !ok {
		s.trace("qinggong: %s 拒绝（轻功值不足）pool=%d cost=%d client=%d", def.ID, pool, cost, pl.Conn1)
		return
	}
	frames := [][]byte{}
	if frame := s.qgPointFrame(pl, "QingGongPoint", pool); frame != nil {
		frames = append(frames, frame)
	}
	frames = append(frames, s.qgAddBuffFrames(pl, def.BufferID, buff.LifeTimeMS, 1)...)
	s.sendFrames(pl, frames)
	link.hold, link.holdBuff = def.ID, def.BufferID
	link.holdSeq, link.holdTick = link.holdSeq+1, buff.EffectTimerMS
	link.holdDrain = s.qgHoldDrainOf(pl, buff)
	s.trace("qinggong: 按住型轻功受理 %s cost=%d pool=%d drain=%d/%dms client=%d",
		def.ID, cost, pool, link.holdDrain, link.holdTick, pl.Conn1)
	if link.holdDrain > 0 && link.holdTick > 0 {
		s.qgArmHoldDrain(pl, link.holdSeq, link.holdTick)
	}
}

// qgHoldDrainOf 状态在身时每拍扣的轻功值：buff 逐级行 CCQGP（负＝消耗）叠已学心法
// 当前层的 buff 参数包里指向这张 buff 的 CCQGP 直加行。结果不消耗（≥0）＝0。
func (s *Server) qgHoldDrainOf(pl *Player, buff skilldata.BuffDefinition) int {
	ccqgp := buff.CCQGP
	set := qingGongCatalogSet
	if packs := qgBuffPacksCached; packs != nil && set != nil {
		st := &pl.roleState
		for _, id := range st.QingGongSkills {
			skill, ok := set.Skill(id)
			if !ok {
				continue
			}
			for _, pid := range skill.ModifyPacksAt(skill.LevelOf(st.QingGongLevel[id])).Buff {
				pack, found := packs.Pack(modifypack.Buff, pid)
				if !found {
					continue
				}
				for _, row := range pack.Rows {
					if row.Target != buff.ID || row.Prop != qgHoldBuffParam || row.Mode != modifypack.ModeAdd || row.Expr != nil {
						continue
					}
					if level := strconv.Itoa(buff.Level); row.Sub != "" && row.Sub != "0" && row.Sub != level {
						continue
					}
					ccqgp += row.Value
				}
			}
		}
	}
	if ccqgp >= 0 {
		return 0
	}
	return int(math.Ceil(-ccqgp))
}

// qgArmHoldDrain 排下一拍扣点。seq 是受理时的代次：之后再受理会＋1，上一轮在途的
// 定时器到点按它作废（松开后没再按的，按 hold 已空作废）。
func (s *Server) qgArmHoldDrain(pl *Player, seq, timerMS int) {
	combatAfterFunc(time.Duration(timerMS)*time.Millisecond, func() {
		s.onEventLoop(func() { s.qgHoldDrainTick(pl, seq) })
	})
}

// qgHoldDrainTick 一拍：状态仍在身才扣；轻功值见底＝状态结束（摘 buff）。玩家离场后
// 已出玩家表，qgHasBuff 查不到人——在途的拍到这里就自收。
func (s *Server) qgHoldDrainTick(pl *Player, seq int) {
	if pl.State != PlOnline {
		return
	}
	link := qgLinkOf(pl)
	if link.hold == "" || link.holdSeq != seq || link.holdDrain <= 0 {
		return
	}
	if !s.qgHasBuff(pl, link.holdBuff) {
		s.qgEndHold(pl, "状态已不在", false) // 到期 / 被别的通路摘了 / 已离场
		return
	}
	st := &pl.combat
	st.mu.Lock()
	s.ensureVitalsLocked(st, pl)
	st.qinggong = max(st.qinggong-link.holdDrain, 0)
	pool := st.qinggong
	st.mu.Unlock()
	if frame := s.qgPointFrame(pl, "QingGongPoint", pool); frame != nil {
		s.sendFrames(pl, [][]byte{frame})
	}
	if pool <= 0 {
		s.trace("qinggong: %s 轻功值耗尽 client=%d", link.hold, pl.Conn1)
		s.qgEndHold(pl, "轻功值耗尽", true)
		return
	}
	s.qgArmHoldDrain(pl, seq, link.holdTick)
}

// qgEndHold 结束按住状态：清会话态（在途的扣点定时器见 hold 已空，到点即退）；
// force＝摘状态 buff（账本为空也发补删帧——松开时客户端残留只有补删才清得掉），
// false＝buff 已经不在，只收状态。
func (s *Server) qgEndHold(pl *Player, reason string, force bool) {
	link := qgLinkOf(pl)
	name, buff := link.hold, link.holdBuff
	if name == "" {
		return
	}
	link.hold, link.holdBuff, link.holdDrain, link.holdTick = "", "", 0, 0
	if force && buff != "" {
		s.qgRemoveBuff(pl, buff, true)
	}
	s.trace("qinggong: 按住型轻功结束（%s %s）client=%d", reason, name, pl.Conn1)
}

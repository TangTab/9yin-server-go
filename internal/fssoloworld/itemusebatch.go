package fssoloworld

// itemusebatch.go 连续使用（C2S 31 [31, view, slot, count]，count > 1）。
//
// 语义（2026-12-06 用户实测＋本服线路抓取 logs\capture 127-0-0-1-52930）：客户端批量
// 使用时让玩家输入次数，然后**只发一条** m31、count＝输入的件数，后面的件不自动补发
// （那次会话 count＝48 / 5 / 3 各一条，之后没有补发的 m31；官服抓包里 count 全是 1，
// 连用的帧序没有官服样本）。所以 count 是「连续使用 N 次」的标记，连用由服务端驱动：
// 替玩家逐件「再右键一次」。
//
// 规则：
//   - count 按行余量夹；
//   - 每一件都走同一个受理函数 useItemOnce——同一套闸门（读条进行中 / 出招 / 打坐 /
//     冷却）、同一套效果预检、同一条扣件契约：灌满升层 / 学会 / 今日额度用完之后，
//     下一件该拒就拒——用得了几件用几件，不白吃；批内不绕冷却；
//   - 瞬时的（功能包无 PrepareTime）同一拍里逐件接着办；带读条的一件一条读条流，读条
//     结束（finishItemUse）这一件扣了件就接着起下一条；
//   - 哪一件没走到受理（闸门拦下 / 预检不过，提示照单件的口径）、或没扣件（读条期间
//     复核不过 / on_use 没生效）就停，后面的不再用；
//   - 行没了（件数用光 / 被挪走）也停；
//   - 存档一批一次（withHeldRoleSave），不是每件一次。
//
// 不连用：绑架迷药 / 新式坐骑 / 御风各有各的受理，只认 1 件（useChain.accepted 不置位）。

import (
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

// useChain 一次受理里连续使用要用的几样（useItemOnce 受理成立时填）。
type useChain struct {
	seq      int64 // 受理那一行的 Seq：下一件按它重定位（批里礼盒开包会入新行，下标不能沿用）
	remain   int   // 这一件之后还要连用几件
	amount   int   // 受理时行的件数（带读条的：读条结束看这一件扣没扣）
	readBar  bool  // 带读条：下一件等读条结束再接
	accepted bool  // 走到了通用受理
	done     bool  // 这一件办成了（效果落定、会扣件）；受理后效果没落定的（plan.skipUse）是 false
}

// withHeldRoleSave 连续使用期间压住存档：单件受理每件都会 sendRoleSave（整档序列化＋发
// 存储服），一批几百件就是几百次。期间压下的，fn 返回后统一补存一次（fn 里没存档需求
// 就不存——被拒收的点击照旧不触发存档）。
func (s *Server) withHeldRoleSave(pl *Player, fn func()) {
	pl.roleSaveHeld++
	defer func() {
		pl.roleSaveHeld--
		if pl.roleSaveHeld == 0 && pl.roleSaveMissed {
			pl.roleSaveMissed = false
			s.sendRoleSave(pl)
		}
	}()
	fn()
}

// useItemChain 连续使用：上一件办完（读条的读完）后，按 Seq 重定位行，替玩家再「右键」
// 下一件。调用方在事件循环上（收包协程 / 读条结束段）。
//
// 瞬时的在同一拍里循环到 count 用完；带读条的下一条读条流起跑后就交回
// finishItemUse 接（那边的判据是「这一件扣了件」）。任何一件没办成就停——没走到受理
// （闸门 / 预检）、或受理后效果没落定（plan.skipUse）都算。
func (s *Server) useItemChain(pl *Player, chain useChain) {
	for chain.remain > 0 {
		index := bagRowBySeq(&pl.roleState, chain.seq)
		if index < 0 {
			s.trace("item use: 连续使用：行（seq=%d）已不在背包，剩 %d 件不用 client=%d", chain.seq, chain.remain, pl.Conn1)
			return
		}
		row := pl.roleState.BagItems[index]
		before := row.Amount
		message := entergen.CustomInbound{Values: []entergen.CustomInboundValue{
			{Type: 2, Int32: 31}, {Type: 2, Int32: int32(entergen.BagViewOf(row.ViewID))},
			{Type: 2, Int32: int32(row.Slot)}, {Type: 2, Int32: int32(min(chain.remain, before))},
		}}
		var next useChain
		s.useItemOnce(pl, message, &next)
		if !next.done {
			if next.accepted {
				s.trace("item use: %s 连续使用：这一件没生效（没扣件），剩 %d 件不用 client=%d", row.ConfigID, chain.remain, pl.Conn1)
			} else {
				s.trace("item use: %s 连续使用：下一件没受理（闸门 / 预检），剩 %d 件不用 client=%d", row.ConfigID, chain.remain, pl.Conn1)
			}
			return
		}
		chain = next
		if chain.readBar {
			return // 读完这一条读条，finishItemUse 再接
		}
	}
}

// gmoffline.go gm offline：离线江湖的运维面（化身台账 / 强制结算 / 手动收放）。
package fssoloworld

import (
	"fmt"
	"net"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// gmOfflineCommand gm offline <who> [info|settle|start|stop]（info 缺省）：
//
//	info    离线档读数（打工 / 站位 / 奖励点 / 待领 / 修炼 / 被绑）＋服务台账
//	settle  强制结算（修炼收尾＋折算待领清单＋推 113）
//	start   跳过激活延时立即激活（对在线目标＝先记下线再激活）
//	stop    拆掉在场化身（存档下场，同接管路径）
//
// 目标可以不在线（只查化身档）；在 gmCommand 的目标解析之前分流（同 clone）。
func (s *Server) gmOfflineCommand(nc net.Conn, pl *Player, who string, fields []string) {
	action := "info"
	if len(fields) >= 3 {
		action = fields[2]
	}
	switch action {
	case "info", "settle", "start", "stop":
	default:
		fmt.Fprintf(nc, ">usage: gm offline <who> [info|settle|start|stop]\r")
		return
	}
	shadow, online := s.offline.shadows[who], s.players.FindByName(who)
	target := shadow
	if target == nil && online != nil {
		target = online
	}
	if action != "start" && target == nil {
		fmt.Fprintf(nc, ">gm offline %s: 不在线也无化身\r>end\r", who)
		return
	}
	off := (*rolestate.OfflineState)(nil)
	if target != nil {
		off = target.roleState.Offline
	}
	switch action {
	case "info":
		fmt.Fprintf(nc, ">gm offline service: queue=%d pending=%d shadows=%d/%d delay=%s enabled=%v\r",
			len(s.offline.queue), len(s.offline.pending), len(s.offline.shadows), offlineMax(),
			offlineDelay(), offlineEnabled())
		if off == nil {
			fmt.Fprintf(nc, ">gm offline %s: 无离线档（没进过离线江湖）\r>end\r", who)
			return
		}
		state := "化身在场"
		if online != nil {
			state = "在线"
		}
		fmt.Fprintf(nc, ">gm offline %s info: %s job=%s scene=%d station=%d points=%d douceur=%d prizes=%v daily=%d(%v) trustee=%+v abducted=%v sold=%s\r>end\r",
			who, state, off.JobID, off.JobScene, off.StationIdx, off.Points, off.Douceur,
			off.Prizes, off.DailyPrize, off.DailyClaimed, off.Trustee, off.Abducted, off.SoldJobID)
	case "settle":
		if online == nil {
			fmt.Fprintf(nc, ">gm offline %s: 不在线（结算在登录簇做）\r>end\r", who)
			return
		}
		s.offlineTrusteeFinalize(&online.roleState)
		s.syncFreshManProtect(online) // 到了新手保护门槛就清 436（freshman.go；登录簇同）
		if s.offlineSettle(online, time.Now()) {
			s.offlinePrizeList(online, time.Now())
			fmt.Fprintf(nc, ">gm offline %s settle: 折算完成，113 已推\r>end\r", who)
			return
		}
		fmt.Fprintf(nc, ">gm offline %s settle: 无可结算（门槛未到 / 已有待领）\r>end\r", who)
	case "start":
		if online != nil {
			fmt.Fprintf(nc, ">gm offline %s: 还在线（化身要等其真实下线；在线时强拆会把玩家拆掉）\r>end\r", who)
			return
		}
		if _, has := s.offline.shadows[who]; has {
			fmt.Fprintf(nc, ">gm offline %s start: 化身已在场\r>end\r", who)
			return
		}
		queued := false
		for _, q := range s.offline.queue {
			if q.name == who {
				queued = true
				break
			}
		}
		if !queued {
			fmt.Fprintf(nc, ">gm offline %s: 延时队列里没有（未下线过或已过延时窗口）\r>end\r", who)
			return
		}
		s.offlineActivate(who)
		fmt.Fprintf(nc, ">gm offline %s start: 已发起激活（查档回执后登场）\r>end\r", who)
	case "stop":
		if shadow == nil {
			fmt.Fprintf(nc, ">gm offline %s: 无在场化身\r>end\r", who)
			return
		}
		s.offlineTakeover(who)
		fmt.Fprintf(nc, ">gm offline %s stop: 化身已存档下场\r>end\r", who)
	}
}

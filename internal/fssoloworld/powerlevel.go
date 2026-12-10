package fssoloworld

// powerlevel.go 实力点数（玩家属性 PowerLevel / LevelTitle）的宿主接线——
// 移植 2433 线 effectivePowerLevel / powerLevelFrame / setPowerLevel。
//
//   - 实力点数＝已学内功单门点数的最高值（neigongdata.PeakPoint；官服 0x0D
//     口径）。没有内功目录、或一门都查不到时回落存档的
//     JingMaiState.PowerLevel（入江湖记的 1）。
//   - 称号＝facultylevel.ini 阶梯（neigongdata.TitleFor）。
//   - 下发：进场 0x0D 带两件（enter.go roleContext）；内功层数变化后单属性
//     0x10 重推（faculty.go sendFacultyBookUpdate）。
//   - JingMaiState.PowerLevel 同时是每日真气配额的档（zhenqi.ini
//     power_zhenqi：131 级＝2673440，与官服大号抓包 ZQPLValue 吻合）——随
//     推导值同步，配额变了连 ZQPLValue / ZhenQiDayLast 一起推。
//   - GM 钉住：gm jingmai power <n> 把本次在线期间的实力点数钉在 n（2433
//     set_power_level 同义，重登回落推导）；auto 解除。

import (
	"fmt"
	"net"
	"strconv"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/jingmai"
	"github.com/lizhanyin/9yin-server-go/internal/neigongdata"
)

// powerLevelOf 玩家的实力点数与称号：已学内功单门点数的最高值；GM 钉住期间
// 取钉住的值（存档的 JingMaiState.PowerLevel）。0x0D 属性区与 GM 查询同源。
func (s *Server) powerLevelOf(pl *Player) entergen.PowerLevelInfo {
	st := &pl.roleState
	level := st.JingMaiState.PowerLevel
	if !pl.jingMai.powerPinned {
		if c := s.neiGongCatalogOf(); c != nil {
			if peak, ok := c.PeakPoint(learnedOf(st)); ok {
				level = peak
			}
		}
	}
	return entergen.PowerLevelInfo{Level: level, Title: s.powerTitle(level)}
}

// powerTitle 实力点数对应的称号键（facultylevel.ini；缺表按算式）。
func (s *Server) powerTitle(level int32) string {
	if c := s.neiGongCatalogOf(); c != nil {
		return c.TitleFor(level)
	}
	return neigongdata.DefaultTitleFor(level)
}

// powerLevelLogin 登录装载：存档的实力等级对齐推导值——0x0D 的实力两件与
// 真气配额（ZQPLValue 按 JingMaiState.PowerLevel 查表）同源。不发帧（随
// 进场簇携带）。GM 钉住是会话级：新进场回落推导。
func (s *Server) powerLevelLogin(pl *Player) {
	pl.jingMai.powerPinned = false
	if !pl.haveRoleState {
		return
	}
	st := &pl.roleState
	if c := s.neiGongCatalogOf(); c != nil {
		if peak, ok := c.PeakPoint(learnedOf(st)); ok {
			st.JingMaiState.PowerLevel = peak
		}
	}
}

// syncPowerLevel 内功层数变化后重算实力点数：推导值与存档的实力等级不同才
// 动（写回＋推帧）。没有内功目录、一门都查不到、或 GM 钉住期间不动。
func (s *Server) syncPowerLevel(pl *Player) {
	if !pl.haveRoleState || pl.jingMai.powerPinned {
		return
	}
	st := &pl.roleState
	c := s.neiGongCatalogOf()
	if c == nil {
		return
	}
	peak, ok := c.PeakPoint(learnedOf(st))
	if !ok || peak == st.JingMaiState.PowerLevel {
		return
	}
	s.applyPowerLevel(pl, peak, c.TitleFor(peak))
}

// applyPowerLevel 实力点数落档并下发：写回 JingMaiState.PowerLevel → 实力 /
// 称号两帧 → 配额变了再推 ZQPLValue 与今日剩余 → 穿着按实力分档的特殊武器
// （镇派兵器 / 倚天剑）时它的动态词条跟着换波段，面板变了补推。
func (s *Server) applyPowerLevel(pl *Player, level int32, title string) {
	st := &pl.roleState
	before := jingmai.PropsOf(st).PLValue
	st.JingMaiState.PowerLevel = level
	frames, err := entergen.PowerLevelFrames(pl.entergenIdentity(), entergen.PowerLevelInfo{Level: level, Title: title})
	if err != nil {
		s.trace("powerlevel: 属性帧编码失败: %v", err)
	}
	s.sendFrames(pl, frames)
	if props := jingmai.PropsOf(st); props.PLValue != before {
		s.jingMaiProp(pl, "ZQPLValue", entergen.Int32Value(int32(props.PLValue)))
		s.jingMaiProp(pl, "ZhenQiDayLast", entergen.Int32Value(int32(props.DayLast)))
	}
	s.pushPowerLevelPanel(pl)
}

// pushPowerLevelPanel 实力点数变了之后的面板补推：穿着按实力分档的特殊武器时，它的
// 四条动态词条跟着换波段（specialweapon.go）——面板确实变了才推，次序同升层的
// pushLevelUpPanel（先对齐血蓝上限，再推变化的位）。没有基线（pl.panelSynced 为 nil：
// 没经过登录 / 切图整推的会话）不推——客户端还没有面板，随后的整推自带新值，只作废
// 战斗侧的面板视图。升层流程里随后的 pushLevelUpPanel 会把血蓝帧再发一遍（值相同）。
func (s *Server) pushPowerLevelPanel(pl *Player) {
	if pl.panelSynced == nil {
		pl.panel = nil
		return
	}
	frames := s.panelDeltaFrames(pl, false)
	if len(frames) == 0 {
		return
	}
	s.sendFrames(pl, s.syncVitals(pl))
	s.sendFrames(pl, frames)
}

// gmJingMaiPower gm jingmai power <who> [实力等级|auto]：实力点数（PowerLevel）
// ＝已学内功单门最高点数自动推导；给等级＝本次在线期间钉在该值，auto＝解除
// 钉住并重算。不带参＝只查。
func (s *Server) gmJingMaiPower(nc net.Conn, pl *Player, sys *jingmai.System, who, arg string) {
	switch arg {
	case "":
	case "auto":
		pl.jingMai.powerPinned = false
		s.syncPowerLevel(pl)
	default:
		level, err := strconv.Atoi(arg)
		if err != nil || level < 0 {
			fmt.Fprint(nc, ">usage: gm jingmai power <who> [实力等级|auto]\r")
			return
		}
		pl.jingMai.powerPinned = true
		s.applyPowerLevel(pl, int32(level), s.powerTitle(int32(level)))
	}
	s.sendRoleSave(pl)
	info := s.powerLevelOf(pl)
	note := ""
	if pl.jingMai.powerPinned {
		note = "；GM 钉住，重登或 power auto 解除"
	}
	fmt.Fprintf(nc, ">gm jingmai power %s: 实力 %d 级 → 每日真气配额 %d（%s%s）\r", who, info.Level,
		sys.Cat.ZhenQiOf().QuotaFor(info.Level), info.Title, note)
}

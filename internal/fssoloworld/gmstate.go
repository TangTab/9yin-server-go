package fssoloworld

// gmstate.go gm state <who>：角色状态快照——面板「GM 控制台 → 角色状态 / 存档管理」
// 子页与在线角色抽屉的读数（gm.js renderState / shared.js roleDrawer；坐标行另被
// 「传送与场景」子页读，data.js parsePos）。
//
// 读的是内存里此刻生效的值，不是存档白板。此前整份取 roleState 的存档字段：五维是
// 建号基础位、hp / mp 是上限白板（既不是当前血蓝、也不是实际上限）、招架是白板上限
// ——与人物面板、伤害公式读到的数对不上（2026-12-08 用户报「只取了基础数据」）。
// 取值面：
//
//	五维      统一面板（entergen.PanelOf 的容器快照，panel.go）的总量＝基础位＋加成位，
//	          写成「总量(基础+加成)」——加成位是内功 / 装备 / 已激活经脉 / buff 的分量
//	血蓝招架  战斗会话态的当前值 / 上限（vitalsync.go：上限＝面板的 X 位＋加成位，上限
//	          变了由 syncVitalsLocked 钳当前值）。会话态没建（没经过进场链）时按进场帧
//	          同口径取：存档当前值，0＝满值
//	怒气战意  会话值（gm rage 读写的那一份；没进过战斗＝0）
//	panel     战斗面板位一串「属性:总量(基础+加成)」——客户端人物面板的黄字 / 绿字
//
// 只读：不建会话态、不发帧、不落档。
//
// 行协议：逐行 `>`，行内空格分隔 key=value 段，段内不带空格（面板 parseState 按空格
// 切段）；`>end` 收尾由 gmCommand 的 defer 发。

import (
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// gmStatePanelNames 状态快照带的战斗面板位（面板「角色状态」子页按这个序列表）：
// 资源上限、攻击、防御——登录整推固定下发的推导位与加成位、外防、四系内防、武器
// 区间。取容器快照的 X 位与加成位。
var gmStatePanelNames = []string{
	"MaxHP", "MaxMP", "MaxParry",
	"MeleePower", "ShotPower", "MagicPower",
	"MinMeleeDamage", "MaxMeleeDamage", "MinShotDamage", "MaxShotDamage",
	"PhyHit", "MagicHit", "Dodge", "PhyVa", "MagicVa",
	"PhyDef", "MinMagicDef", "VaDef", "StiDef", "JujDef", "NegDef", "MasDef",
}

// gmVital 一项生存资源的读数：当前值 / 上限。
type gmVital struct{ cur, max int }

// gmStateCommand gm state <who> 的应答（事件循环上执行）。pl 可以没有角色档：未进场
// 的玩家只有身份行，其余按零值出。
func (s *Server) gmStateCommand(nc net.Conn, pl *Player) {
	st := &pl.roleState
	book := derefBookOrZero(runningBookOf(st))
	panel := entergen.PanelOf(pl.roleState, book).Snapshot()
	fmt.Fprintf(nc, ">account=%s name=%s state=%s\r", pl.Account, pl.Name, pl.State)
	// 五维：总量(基础+加成)。
	fmt.Fprintf(nc, ">str=%s dex=%s ing=%s spi=%s sta=%s\r",
		gmXAdd(panel.X("Str"), panel.Add("Str")), gmXAdd(panel.X("Dex"), panel.Add("Dex")),
		gmXAdd(panel.X("Ing"), panel.Add("Ing")), gmXAdd(panel.X("Spi"), panel.Add("Spi")),
		gmXAdd(panel.X("Sta"), panel.Add("Sta")))
	hp, mp, parry, rage, fp, logic := s.gmStateVitals(pl, panel)
	fmt.Fprintf(nc, ">hp=%d/%d mp=%d/%d parry=%d/%d rage=%d/%d fp=%d\r",
		hp.cur, hp.max, mp.cur, mp.max, parry.cur, parry.max, rage.cur, rage.max, fp)
	// 货币三币各占一段（currency.go）；修为 / 潜能是当前余额（gm faculty / gm holdfaculty）。
	fmt.Fprintf(nc, ">money=%d official=%d gold=%d faculty=%d hold=%d\r",
		st.Money, st.OfficialSilver, st.Gold, st.Faculty, st.HoldFaculty)
	// place＝风水宝地读数（place.go：<位号><名>，没在宝地里「-」）。
	fmt.Fprintf(nc, ">scene=%s pos=%.3f,%.3f,%.3f,%.3f place=%s\r", st.Scene,
		st.Position[0], st.Position[1], st.Position[2], st.Position[3], placeReading(s.placeTableOf(), st.CurPlace))
	// 运行内功取实际生效的那本（CurNeiGong 没指到书上时回退首本，neigonguse.go）。
	cur, curLevel := "", 0
	if running := runningBookOf(st); running != nil {
		cur, curLevel = running.ConfigID, running.Level
	}
	fmt.Fprintf(nc, ">skills=%d neigong=%d cur=%s curLevel=%d facultySeed=%d buffs=%d\r",
		len(st.Skills), len(st.NeiGong), cur, curLevel, st.FacultySeed, len(st.Buffs))
	// 攻击模式（pkmode.go：1 和平 / 2 江湖）与逻辑态（0 常态 / 1 战斗 / 2 警戒 / 102 打坐）。
	fmt.Fprintf(nc, ">sex=%d pk=%d logic=%d\r", st.Sex, entergen.PKModeOf(st), logic)
	parts := make([]string, 0, len(gmStatePanelNames))
	for _, name := range gmStatePanelNames {
		parts = append(parts, name+":"+gmXAdd(panel.X(name), panel.Add(name)))
	}
	fmt.Fprintf(nc, ">panel=%s\r", strings.Join(parts, ","))
	// 名俊 / 精修概览（vip.go）。
	now := combatNow().Unix()
	fmt.Fprintf(nc, ">vip=%s;%s\r", vipBrief(st, rolestate.VipTypeNormal, now),
		vipBrief(st, rolestate.VipTypeJingXiu, now))
}

// gmStateVitals 生存态读数：当前血蓝 / 招架耐力 / 怒气、战意与逻辑态。会话态建了的
// 项取会话态（当前值与它记的上限同一口径）；没建的项按进场帧口径（enterContext /
// currentVitals）：存档当前值，0＝满值，上限取面板。只读——不建会话态。
func (s *Server) gmStateVitals(pl *Player, panel *entergen.PanelSnapshot) (hp, mp, parry, rage gmVital, fp, logic int) {
	st := &pl.roleState
	maxHP, maxMP := int(panel.Total("MaxHP")), int(panel.Total("MaxMP"))
	hp, mp = gmVital{maxHP, maxHP}, gmVital{maxMP, maxMP}
	if st.CurHP > 0 {
		hp.cur = clampInt(st.CurHP, 1, maxHP)
	}
	if st.CurMP > 0 {
		mp.cur = clampInt(st.CurMP, 0, maxMP)
	}
	parryMax := int(s.parryValueTotal(pl))
	parry = gmVital{parryMax, parryMax}
	maxSP := int(panel.Slot("MaxSP"))
	if pl.haveRoleState {
		maxSP = int(s.playerPanel(pl)["MaxSP"]) // 与 ensureLiveLocked 取怒气上限同源
	}
	if maxSP <= 0 {
		maxSP = maxSPBase
	}
	rage = gmVital{0, maxSP}

	cs := &pl.combat
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if cs.live.ready {
		hp, parry, rage = gmVital{cs.live.hp, cs.live.maxHP}, gmVital{cs.live.parry, parryMax}, gmVital{cs.live.sp, cs.live.maxSP}
		fp, logic = cs.live.fp, cs.live.logic
	}
	if cs.mpReady {
		mp = gmVital{cs.mp, maxMP}
	}
	return hp, mp, parry, rage, fp, logic
}

// gmXAdd 面板一位的「总量(基础+加成)」；加成位为负写成「基础-n」。
func gmXAdd(x, add float64) string {
	total := gmStateNum(x + add)
	sign := "+"
	if add < 0 {
		sign, add = "-", -add
	}
	return total + "(" + gmStateNum(x) + sign + gmStateNum(add) + ")"
}

// gmStateNum 快照值的最短定形（整型槽不带小数点；f32 槽按值原样）。
func gmStateNum(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

package fssoloworld

// vip.go 名俊 / 精修：客户端 VipModule 吃 vip_info_rec 行（登录簇 / 切图重入由挂载
// 计划恒推两行；运行期只原位改格），玩家属性 VipStatus / SuperVipStatus 是一键换装栏 /
// VIP 表情 / 聊天脸直接读的两位（0x0D 带、变更时 0x10 推）。帧形与官服对拍见
// entergen/vipframes.go。设计书：docs/reference/名俊与精修VIP系统设计书.md。
//
// 状态只在 rolestate.Vip（两型：到期 epoch 秒 / 累计秒）。到期懒判——判定点现算
//（历练转化、行的在期位、条件求值），没有到期 tick：到期后客户端 UI 要等下一次行推 /
// 重登才回落。
//
// 名俊卡 / VIP 道具（msg31 使用链的效果面，itemclass.go 按类挂）：
//
//	PointItem CardType=0   名俊卡（card_item_001..004）：行上没有天数列，官方天数只在
//	                       名字 / 描述里（名俊卡（30天）…）→ vipCardDays / 名字里的「N天」
//	PointItem CardType=2/3 江湖名俊卡：CardValue 天。CardType=3（御赐名俊腰牌）带
//	                       UseCondition=18800「非江湖名俊」——已在期拒（m1[1, Desc]）
//	PointItem CardType=1   金券（加黄金）：未接
//	VipItem                VipAddDays 天（无功能包，右键瞬时生效）
//
// 全部加江湖名俊（VT_NORMAL）；没有任何道具加精修。NINEYIN_LIVEPOINT_VIP 仍是「全员
// 名俊」的服务端总开关（历练无损、条件求值按在期），不点亮客户端。

import (
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/itemdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// vipCardDays 名俊卡（PointItem CardType=0）的天数：行上没有天数列，取官方描述
// （desc_card_item_00N_0「右击使用后可增加 N 天江湖名俊时间」）。
var vipCardDays = map[string]int32{
	"card_item_001": 30, "card_item_002": 15, "card_item_003": 60, "card_item_004": 90,
}

// vipDayPattern 名字里的天数（「名俊卡（30天）」）：vipCardDays 没登记的同类卡兜底。
var vipDayPattern = regexp.MustCompile(`(\d+)\s*天`)

// vipUse 一次使用加的名俊天数。
type vipUse struct {
	vipType int32
	days    int32
}

// vipItemDays 物品使用加的名俊天数（0＝不是名俊卡 / VIP 道具，或天数求不出）。
func vipItemDays(def *itemdata.Definition) int32 {
	script := strings.ToLower(strings.TrimSpace(def.Script()))
	switch {
	case script == "pointitem":
		switch def.Int("CardType") {
		case 0:
			if days := vipCardDays[def.ID()]; days > 0 {
				return days
			}
			if m := vipDayPattern.FindStringSubmatch(def.Str("Name")); m != nil {
				if n, err := strconv.Atoi(m[1]); err == nil && n > 0 && n <= 3650 {
					return int32(n)
				}
			}
		case 2, 3:
			if value := def.Int("CardValue"); value > 0 && value <= 3650 {
				return int32(value)
			}
		}
	case script == "vipitem":
		if days := def.Int("VipAddDays"); days > 0 && days <= 3650 {
			return int32(days)
		}
	}
	return 0
}

// planVipItems 名俊卡 / VIP 道具：天数求得出才成立；使用条件不过记下文案键由受理处回
// m1[1, Desc]（御赐名俊腰牌「只有非江湖名俊才可右击使用」）。
func planVipItems(s *Server, pl *Player, def *itemdata.Definition) (itemUsePlan, bool) {
	days := vipItemDays(def)
	if days <= 0 {
		return itemUsePlan{}, false
	}
	plan := itemUsePlan{vip: vipUse{vipType: rolestate.VipTypeNormal, days: days}}
	if pass, desc := s.itemUseGate(pl, def); !pass {
		plan.deny = desc
		return plan, false
	}
	return plan, true
}

// itemUseGate 物品行 UseCondition（rule/condition.ini，condrule 门槛口径：只拦求得了且
// 不满足的部分，求不了的不拦——穿戴 / 兑换行同口径）。过＝(true, "")；不过＝(false,
// 条件的 Desc 文案键，可空)。条件求值器随装备目录装载，缺席＝不拦。
func (s *Server) itemUseGate(pl *Player, def *itemdata.Definition) (bool, string) {
	cond := def.Int("UseCondition")
	if cond <= 0 {
		return true, ""
	}
	s.equipCatalogOf()
	if condEvalCached == nil {
		return true, ""
	}
	id := strconv.Itoa(cond)
	if !condEvalCached.Blocked(playerCondView{s: s, state: pl.roleState}, id) {
		return true, ""
	}
	s.trace("item use: %s 使用条件 %d 未满足 client=%d", def.ID(), cond, pl.Conn1)
	return false, condEvalCached.Desc(id)
}

// vipTypeName VIP 型名。
func vipTypeName(vipType int32) string {
	if vipType == rolestate.VipTypeJingXiu {
		return "精修"
	}
	return "名俊"
}

// vipActiveOf 该 VIP 型此刻是否按在期算：名俊含全服总开关（NINEYIN_LIVEPOINT_VIP＝
// 全员名俊），精修只看玩家自己的。
func (s *Server) vipActiveOf(st *rolestate.RoleState, vipType int32) bool {
	if vipType == rolestate.VipTypeNormal && livepointVip() {
		return true
	}
	return st.VipActive(vipType, combatNow().Unix())
}

// vipChangeFrames 一型的变更帧：vip_info_rec 改格（到期秒 → 累计秒 → 在期标志）＋玩家
// 属性位（VipStatus / SuperVipStatus 0/1）。
func (s *Server) vipChangeFrames(pl *Player, vipType int32) [][]byte {
	id := pl.entergenIdentity()
	now := combatNow().Unix()
	frames, err := entergen.VipInfoChangeFrames(id.ObjectID, id.OwnerID, &pl.roleState, vipType, now)
	if err != nil {
		s.trace("vip: 改格帧编码失败 client=%d: %v", pl.Conn1, err)
		frames = nil
	}
	b := newFrameBuilder(pl)
	b.prop(entergen.VipStatusPropName(vipType), entergen.ByteValue(byte(btoi(pl.roleState.VipActive(vipType, now)))))
	return append(frames, b.frames...)
}

// vipApply 开通 / 续期 days 天的落账 + 变更帧（并进调用方的帧序；落档由调用方做）。
// 在期从到期时刻续，过期 / 未开通从现在起算。返回新的到期时刻。
func (s *Server) vipApply(pl *Player, vipType int32, days int32) (int64, [][]byte) {
	now := combatNow().Unix()
	before := pl.roleState.VipActive(vipType, now)
	end := pl.roleState.VipAddDays(vipType, days, now)
	if end <= 0 {
		return 0, nil
	}
	s.trace("vip: %s %s +%d 天 → 到期 %s（此前在期 %t）client=%d", pl.Name, vipTypeName(vipType), days,
		time.Unix(end, 0).Format(time.DateTime), before, pl.Conn1)
	return end, s.vipChangeFrames(pl, vipType)
}

// vipOff 直关一型：写存档 → 推变更帧 → 落档。
func (s *Server) vipOff(pl *Player, vipType int32, source string) {
	pl.roleState.VipOff(vipType)
	s.sendFrames(pl, s.vipChangeFrames(pl, vipType))
	s.sendRoleSave(pl)
	s.trace("vip: %s %s 关闭（%s）client=%d", pl.Name, vipTypeName(vipType), source, pl.Conn1)
}

// vipReadout 一型的读数行：未开启 / 已到期 / 在期（到期时刻、剩余、累计）。
func vipReadout(st *rolestate.RoleState, vipType int32, now int64) string {
	name := vipTypeName(vipType)
	end := st.Vip.End[vipType]
	if end == 0 {
		return name + " 未开启"
	}
	if end <= now {
		return fmt.Sprintf("%s 已到期（%s）累计=%ds", name, time.Unix(end, 0).Format(time.DateTime), st.Vip.Total[vipType])
	}
	left := time.Duration(end-now) * time.Second
	return fmt.Sprintf("%s end=%s 剩余=%dd%dh 累计=%ds", name, time.Unix(end, 0).Format(time.DateTime),
		int(left.Hours())/24, int(left.Hours())%24, st.Vip.Total[vipType])
}

// vipBrief gm state 快照用的紧凑读数（不含空格——面板 parseState 按空格切 key=value 段）。
func vipBrief(st *rolestate.RoleState, vipType int32, now int64) string {
	name := vipTypeName(vipType)
	end := st.Vip.End[vipType]
	switch {
	case end == 0:
		return name + ":未开启"
	case end <= now:
		return name + ":已到期"
	}
	left := time.Duration(end-now) * time.Second
	return fmt.Sprintf("%s:剩%dd%dh(到%s)", name, int(left.Hours())/24, int(left.Hours())%24,
		time.Unix(end, 0).Format("2006-01-02_15:04:05"))
}

// gmVipCommand gm vip <who>：读数；gm vip <who> <mingjun|jingxiu> <days|off>：开通 / 续期
// N 天（1..3650）、直关。生效即时（行改格＋属性位）并落档。
func (s *Server) gmVipCommand(nc net.Conn, pl *Player, who string, fields []string) {
	const usage = ">usage: gm vip <who> [mingjun|jingxiu] [days 1-3650|off]\r"
	st := &pl.roleState
	now := combatNow().Unix()
	if len(fields) == 2 {
		fmt.Fprintf(nc, ">gm vip %s: %s；%s；全员名俊=%v\r", who,
			vipReadout(st, rolestate.VipTypeNormal, now), vipReadout(st, rolestate.VipTypeJingXiu, now), livepointVip())
		return
	}
	if len(fields) < 4 {
		fmt.Fprint(nc, usage)
		return
	}
	var vipType int32
	switch strings.ToLower(fields[2]) {
	case "mingjun":
		vipType = rolestate.VipTypeNormal
	case "jingxiu":
		vipType = rolestate.VipTypeJingXiu
	default:
		fmt.Fprint(nc, usage)
		return
	}
	if strings.EqualFold(fields[3], "off") {
		s.vipOff(pl, vipType, "gm vip")
		fmt.Fprintf(nc, ">gm vip: %s %s 已关闭（累计 %ds 保留，saved）\r", pl.Name, vipTypeName(vipType), st.Vip.Total[vipType])
		return
	}
	days, err := strconv.Atoi(fields[3])
	if err != nil || days < 1 || days > 3650 {
		fmt.Fprint(nc, usage)
		return
	}
	end, frames := s.vipApply(pl, vipType, int32(days))
	s.sendFrames(pl, frames)
	s.sendRoleSave(pl)
	fmt.Fprintf(nc, ">gm vip: %s %s +%d 天 → end=%s（vip_info_rec 已改格，saved）\r", pl.Name, vipTypeName(vipType),
		days, time.Unix(end, 0).Format(time.DateTime))
}

package fssoloworld

// vip.go 名俊/精修（VIP）面：状态在 rolestate（VipEnd/VipTotal，懒判在期），
// 客户端 VipModule 吃玩家记录表 vip_info_rec 的行（登录/切图重入走挂载行海，
// 运行期变更 RecordRebuildFrames 重建两行）。
//
//	效果面	名俊（VT_NORMAL）：历练转化无损（convertLivepoint，faculty.go）；
//	        精修（VT_JINGXIU）：套装栏/梳妆阁套装路径（692 套装尾段，attire.go）。
//	名俊卡	msg31 使用链分流（itemuse.go，模板行查询之前——充值商城物品
//	        无目录行）：瞬时受理（扩容包同款无读条口径）→ 扣件 → 加天数 →
//	        行重推。GM 发卡走 gm item。
//	GM	    gm vip <who> [mingjun|jingxiu] [days|off]（读数/开启续期/关闭）。
//
// 协议依据与设计：docs/reference/名俊与精修VIP系统设计书.md。

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// vipCardDays 名俊卡（desc2.idres 官方天数；全部加 VT_NORMAL 名俊）。
// 充值商城物品——客户端物品静态表无行（名字/描述有文案键），GM 发卡走
// gm item（无目录行落缺省页 1）。
var vipCardDays = map[string]int32{
	"card_item_001":  30, // 名俊卡（30天）
	"card_item_002":  15, // 名俊卡（15天）
	"card_item_003":  60, // 名俊卡（60天）
	"card_item_004":  90, // 名俊卡（90天）
	"card_item_005":  30, // 江湖名俊卡（30天）
	"vip_card_002":   7,  // 江湖名俊卡（7天）
	"VIP_CARD_DIBAO": 7,  // 御赐名俊腰牌（7天；仅非名俊可用）
}

// vipCardDibao 御赐名俊腰牌：官方描述「只有非江湖名俊才可右击使用」。
const vipCardDibao = "VIP_CARD_DIBAO"

// vipDaysMax GM 开启的天数上限（10 年——防手滑输入成秒数/毫秒数）。
const vipDaysMax = 3650

// vipRepush 活对象上重建 vip_info_rec 两行（VIP 变更点；引擎 VipModule 与
// Lua 的表绑定按行/列变更驱动 UI——主面板按钮、套装栏显隐即时跟）。
func (s *Server) vipRepush(pl *Player) {
	frames, err := entergen.VipInfoRebuildFrames(pl.entergenIdentity(), &pl.roleState)
	if err != nil {
		s.trace("vip: vip_info_rec 行重推失败: %v client=%d", err, pl.Conn1)
		return
	}
	s.sendFrames(pl, frames)
	s.sendRoleSave(pl)
}

// vipNameOf 型号 → 面板/GM 文案名。
func vipNameOf(vipType int32) string {
	switch vipType {
	case rolestate.VipTypeNormal:
		return "名俊"
	case rolestate.VipTypeJingXiu:
		return "精修"
	}
	return fmt.Sprintf("型%d", vipType)
}

// vipTypeOf GM 子令 → 型号（mingjun/jingxiu/junxiu 同义；ok=false 用法错）。
func vipTypeOf(name string) (int32, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "mingjun", "junxiu":
		return rolestate.VipTypeNormal, true
	case "jingxiu":
		return rolestate.VipTypeJingXiu, true
	}
	return 0, false
}

// vipStateLine 一个型的读数行：未开启 / 到期+剩余+累计。
func vipStateLine(st *rolestate.RoleState, vipType int32, now time.Time) string {
	name := vipNameOf(vipType)
	if st.VipEnd[vipType] == 0 {
		return name + ":未开启"
	}
	left := st.VipEnd[vipType] - now.Unix()
	state := "在期"
	if left <= 0 {
		state, left = "已过期", 0
	}
	return fmt.Sprintf("%s:%s 到期=%s 剩余=%dd%dh 累计=%ds",
		name, state,
		time.Unix(st.VipEnd[vipType], 0).Format("2006-01-02 15:04:05"),
		left/86400, left%86400/3600, st.VipTotal[vipType])
}

// handleVipCardUse 名俊卡使用（msg31 分流口在 itemuse.go 模板行查询之前）。
// 瞬时受理（无读条）：门（出招/打坐同主链）→ DIBAO 非名俊门 → 扣件 →
// 加天数 → 行重推。
func (s *Server) handleVipCardUse(pl *Player, item rolestate.BagItem, index int, view, slot, days int32) {
	// 出招/锁定中：静默（主链同款）。
	pl.combat.mu.Lock()
	casting := pl.combat.curSkill != "" || pl.combat.locked
	pl.combat.mu.Unlock()
	if casting {
		s.trace("vip card: %s 出招进行中忽略 client=%d", item.ConfigID, pl.Conn1)
		return
	}
	// 打坐中：m1[2,"9402"]，坐姿不动（主链同款）。
	if pl.sitting() {
		b := newFrameBuilder(pl)
		b.custom(1, entergen.CustomInt(2), entergen.CustomString(tipsSitting))
		s.sendFrames(pl, b.frames)
		s.trace("vip card: %s 打坐中拒绝 client=%d", item.ConfigID, pl.Conn1)
		return
	}
	st := &pl.roleState
	// 御赐名俊腰牌：官方描述「只有非江湖名俊才可右击使用」——已名俊静默拒
	//（文案 82305 语义是「卡号已被使用」，错位不发）。
	if item.ConfigID == vipCardDibao && st.VipActive(rolestate.VipTypeNormal) {
		s.trace("vip card: %s 已是名俊拒（官方非名俊门） client=%d", item.ConfigID, pl.Conn1)
		return
	}
	end := st.VipAddDays(rolestate.VipTypeNormal, days, time.Now())
	for _, frame := range s.consumeItemFrame(pl, index, view, slot) {
		s.sendToClient(pl, frame)
	}
	s.vipRepush(pl)
	s.trace("vip card: %s 使用 +%d 天 → 名俊到期 %s client=%d",
		item.ConfigID, days, time.Unix(end, 0).Format("2006-01-02 15:04:05"), pl.Conn1)
}

// gmVipCommand gm vip <who> [mingjun|jingxiu] [days|off]：读数 / 开启续期 /
// 关闭。生效即时（行重推 + 落档）。
func (s *Server) gmVipCommand(nc net.Conn, pl *Player, who string, fields []string) {
	const usage = ">usage: gm vip <who> [mingjun|jingxiu] [days 1-3650|off]\r"
	st := &pl.roleState
	if len(fields) < 3 {
		now := time.Now()
		fmt.Fprintf(nc, ">gm vip %s: %s；%s\r", who,
			vipStateLine(st, rolestate.VipTypeNormal, now),
			vipStateLine(st, rolestate.VipTypeJingXiu, now))
		return
	}
	vipType, ok := vipTypeOf(fields[2])
	if !ok {
		fmt.Fprint(nc, usage)
		return
	}
	if len(fields) < 4 {
		fmt.Fprintf(nc, ">gm vip %s: %s\r", who, vipStateLine(st, vipType, time.Now()))
		return
	}
	if fields[3] == "off" {
		st.VipOff(vipType)
		s.vipRepush(pl)
		fmt.Fprintf(nc, ">gm vip %s: %s 已关闭（累计保留 %ds）\r", who, vipNameOf(vipType), st.VipTotal[vipType])
		return
	}
	days, err := strconv.Atoi(fields[3])
	if err != nil || days < 1 || days > vipDaysMax {
		fmt.Fprint(nc, usage)
		return
	}
	end := st.VipAddDays(vipType, int32(days), time.Now())
	s.vipRepush(pl)
	fmt.Fprintf(nc, ">gm vip %s: %s +%d 天 → 到期 %s（累计 %ds）\r",
		who, vipNameOf(vipType), days,
		time.Unix(end, 0).Format("2006-01-02 15:04:05"), st.VipTotal[vipType])
}

package fssoloworld

// itemxuewei.go 穴位道具的使用效果面（script=XueWeiItem：「灵枢遗策·<穴名>」/
// 「穴位-<穴名>N」；目录 jingmaidata.XueWeiItem、规则 jingmai.UseXueWeiItem）。
//
// 客户端右键走通用 msg31（功能包 136：读条 3800ms、动作 xl_ng_succeed_02），
// 经脉界面里没有开穴动作。状态在读条结束那一段落定（读完才落定：修为 −CostFac、
// 打通穴位 / 升融汇重；读条中途走动 / 腾空＝打断、什么都不落），效果帧排在读条
// 尾段、扣件之前：
//
//	0x10 玩家 Faculty=<余额>            修为余额单帧（演武扣修为同形）
//	0x18 View44 追加行                   开穴件：穴位行（ConfigID/ItemType=1004/
//	                                    VarPropNo/StaticData/Level=1/RonghuiLevel=1）
//	0x10 MaxWuJiPoint → 0x10 WuJiPoint  冲开有奖励的穴才推（上限变了才推）
//	或 0x10 [View44,行] RonghuiLevel    升重件
//	m1 [1,"8302",穴位ID]                开穴：「经过修炼，{名}穴已经开通！」
//	或 m1 [1,"info_xuewei_up",穴位ID,重] 升重：「{穴位}已融会贯通至第 N 重」
//	0x19 扣 1 件                          读条尾段（itemuse.go）
//
// 客户端的「当前可修到第几层」是拿 View44 行自己算的（form_wuxue_util
// .get_maxlevel_by_conditions），穴位行 / 融汇重一到，经脉界面的层上限自己跟着变。
//
// 提示文案是本服口径——官服用这类道具没有抓包样本，键都取自客户端现有的表
// （systeminfo.idres）。拒绝（不读条不扣件）：
//
//	修为不足        m1 [1,"8059"]               「修为不足」（演武同款）
//	穴位已打通      m1 [1,"info_xuewei_opened"] 「此穴位已开通」
//	升重件没打通    m1 [1,"8300",穴位ID]         「{名}穴还未开通，请开通…后进行穴位等级提升！」
//	重数不符 / 使用 m1 [1,"1223"]               「该物品的属性限制条件不满足」
//	条件不满足                                （45 个使用条件里 42 个在客户端没有
//	                                          desc_condition 文案，不能照武学书那样回 Desc）
//	兑换凭证 / 目录没收 / 没有经脉目录          零应答 + trace
//
// 真机对拍时先看这三条：开穴是否带 m1 8302、升重是否带 m1 info_xuewei_up、拒因文案。

import (
	"errors"
	"fmt"
	"net"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/itemdata"
	"github.com/lizhanyin/9yin-server-go/internal/jingmai"
)

// 穴位道具的提示文案键（systeminfo.idres）。
const (
	// tipsXueWeiOpenedOK 「经过修炼，{@0:name}穴已经开通！」（参数＝穴位 ID）。
	tipsXueWeiOpenedOK = "8302"
	// tipsXueWeiRongHuiUp 「{@0:穴位}已融会贯通至第{@1:num}重」（穴位 ID、重数）。
	tipsXueWeiRongHuiUp = "info_xuewei_up"
	// tipsXueWeiOpened 「此穴位已开通」。
	tipsXueWeiOpened = "info_xuewei_opened"
	// tipsXueWeiLevelUpNotOpen 「{@0:name}穴还未开通，请开通{@0:name}穴后进行穴位等级提升！」。
	tipsXueWeiLevelUpNotOpen = "8300"
	// tipsItemConditionFail 「该物品的属性限制条件不满足」。
	tipsItemConditionFail = "1223"
)

// planXueWeiItems 穴位道具预检（类树 XueWeiItem 族的预检；类树缺席时
// planItemUseByData 按 script 回落到这里）：目录里有、目标穴位状态与使用条件
// 对得上、修为够扣才成立。不成立的拒因有具体文案键的记进 plan.deny。
func planXueWeiItems(s *Server, pl *Player, def *itemdata.Definition) (itemUsePlan, bool) {
	sys := s.jingMaiSystemOf()
	if sys == nil {
		return itemUsePlan{}, false
	}
	x, known := sys.Cat.XueWeiItem(def.ID())
	if !known {
		// 兑换凭证（xueweitool_duihuan_*，不带 XueweiID——兑换店的输入侧，未接），
		// 或经脉目录没收的行。
		s.trace("item use: %s（script=XueWeiItem XueweiID=%q）不是穴位道具（兑换凭证 / 经脉目录没收）client=%d",
			def.ID(), def.Str("XueweiID"), pl.Conn1)
		return itemUsePlan{}, false
	}
	use, err := sys.CheckXueWeiItem(&pl.roleState, def.ID())
	if err != nil {
		var plan itemUsePlan
		var cond *jingmai.CondError
		switch {
		case errors.Is(err, jingmai.ErrXueWeiOpened):
			plan.deny = tipsXueWeiOpened
		case errors.Is(err, jingmai.ErrXueWeiNotOpen):
			plan.deny = tipsXueWeiLevelUpNotOpen
			plan.denyArgs = []entergen.CustomValue{entergen.CustomString(x.XueWei)}
		case errors.Is(err, jingmai.ErrNoFaculty):
			plan.deny = noticeNoFaculty
		case errors.Is(err, jingmai.ErrXueWeiLevel):
			plan.deny = tipsItemConditionFail
		case errors.As(err, &cond):
			plan.deny = tipsItemConditionFail
		}
		s.trace("item use: %s（%s → %s）穴位道具预检不过：%v client=%d", def.ID(), x.Name, x.XueWei, err, pl.Conn1)
		return plan, false
	}
	return itemUsePlan{xueWei: &use}, true
}

// applyXueWeiItem 穴位道具落账 + 效果帧（帧序见文件头）。预检已过，落账失败
// 不应发生——真发生了如实留痕并作废本次使用（plan.skipUse：不扣件）。
func (s *Server) applyXueWeiItem(pl *Player, plan *itemUsePlan, b *frameBuilder) {
	want := plan.xueWei
	sys := s.jingMaiSystemOf()
	if sys == nil {
		plan.skipUse = true
		return
	}
	st := &pl.roleState
	before := len(st.JingMaiState.XueWei)
	maxBefore, _ := sys.WuJiPointsOf(st)
	// 修炼中经脉的层上限（开穴 / 升重可能抬它：阳维 L9 / 17 / 25 / 33…）。
	cultivating := st.JingMaiState.Cur
	capBefore := sys.Cap(st, cultivating)
	use, err := sys.UseXueWeiItem(st, want.Item.ConfigID)
	if err != nil {
		s.trace("item use: 穴位道具 %s 预检通过但落账失败 %v client=%d", want.Item.ConfigID, err, pl.Conn1)
		plan.skipUse = true
		return
	}
	xueWei := use.Item.XueWei
	b.prop("Faculty", entergen.Int32Value(st.Faculty))
	if use.Open {
		b.add(entergen.JingMaiXueWeiRowFrame(before, st, xueWei))
		if max, _ := sys.WuJiPointsOf(st); max != maxBefore {
			if frames, ferr := entergen.JingMaiWuJiFrames(pl.entergenIdentity(), *st); ferr == nil {
				b.frames = append(b.frames, frames...)
			}
		}
		b.custom(1, entergen.CustomInt(1), entergen.CustomString(tipsXueWeiOpenedOK), entergen.CustomString(xueWei))
	} else {
		for i, opened := range st.JingMaiState.XueWei {
			if opened == xueWei {
				b.add(entergen.JingMaiXueWeiRonghuiFrame(i+1, use.Raise))
				break
			}
		}
		b.custom(1, entergen.CustomInt(1), entergen.CustomString(tipsXueWeiRongHuiUp),
			entergen.CustomString(xueWei), entergen.CustomInt(use.Raise))
	}
	// 修炼中的经脉还在卡着的层上限被抬了（没修炼、或开的是别的经脉的穴就不动）：
	// 「修到上限」的提示重新计一次。不相关的穴位不清标记——清了下一批真气入账
	// 会把「是否更换经脉」再弹一遍。
	if cultivating != "" && sys.Cap(st, cultivating) != capBefore {
		pl.jingMai.cappedNoted = false
	}
	s.trace("item use: 穴位道具 %s（%s）→ %s，修为 -%d（余 %d）client=%d",
		use.Item.ConfigID, use.Item.Name, xueWeiSummary(&use), use.Cost, st.Faculty, pl.Conn1)
}

// xueWeiSummary 穴位道具效果的一行读数（trace 用）：「开穴 xw_1601」/「升重 xw_1601→2」。
func xueWeiSummary(use *jingmai.XueWeiItemUse) string {
	if use == nil || use.Item == nil {
		return "-"
	}
	if use.Open {
		return "开穴 " + use.Item.XueWei
	}
	return fmt.Sprintf("升重 %s→%d", use.Item.XueWei, use.Raise)
}

// gmJingMaiItem gm jingmai item <who> <穴位道具ID> [give]：与客户端右键（msg31）
// 走同一条受理链——读条 3800ms，效果帧在读条结束那一段。give＝先发一件（纯测试
// 用）。回执给出预检结论（拒因）或受理结果：受理只起读条（读完才落定），落账后的
// 修为 / 穴位数 / 融汇重按预检结果推给，武技点给的是受理前的读数。
func (s *Server) gmJingMaiItem(nc net.Conn, pl *Player, sys *jingmai.System, who string, fields []string) {
	const usage = ">usage: gm jingmai item <who> <穴位道具ID> [give]\r"
	if len(fields) < 4 {
		fmt.Fprint(nc, usage)
		return
	}
	item := strings.TrimSpace(fields[3])
	x, known := sys.Cat.XueWeiItem(item)
	if !known {
		fmt.Fprintf(nc, ">gm jingmai item %s: %s 不是穴位道具（要带 XueweiID 的 script=XueWeiItem 行；兑换凭证 xueweitool_duihuan_* 不算）\r", who, item)
		return
	}
	st := &pl.roleState
	if fields[len(fields)-1] == "give" {
		viewID := 1
		if entry, ok := s.itemCatalogOf().Lookup(item); ok {
			viewID = entry.ViewID
		}
		_, push, gerr := s.grantBagItem(pl, item, 1, viewID)
		if gerr != nil {
			fmt.Fprintf(nc, ">gm jingmai item %s: 发道具失败 %v\r", who, gerr)
			return
		}
		s.sendFrames(pl, push)
	}
	index := -1
	for i := range st.BagItems {
		if st.BagItems[i].ConfigID == item {
			index = i
			break
		}
	}
	if index < 0 {
		fmt.Fprintf(nc, ">gm jingmai item %s: 背包里没有 %s（%s）——加 give 先发一件\r", who, item, x.Name)
		return
	}
	bagRow := st.BagItems[index]
	use, checkErr := sys.CheckXueWeiItem(st, item)
	facultyBefore, xueWeiBefore := st.Faculty, len(st.JingMaiState.XueWei)
	view := int32(entergen.BagViewOf(bagRow.ViewID))
	s.handleUseItem(pl, entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: 31}, {Type: 2, Int32: view}, {Type: 2, Int32: int32(bagRow.Slot)}, {Type: 2, Int32: 1},
	}})
	if checkErr != nil {
		fmt.Fprintf(nc, ">gm jingmai item %s: %s（%s → %s）预检不过，未受理：%v\r", who, item, x.Name, x.XueWei, checkErr)
		return
	}
	// 受理＝读条流在身（状态要等读条结束才落定）；没起读条就是没受理（移动 / 腾空闸、
	// 读条进行中等，看服务日志 item use 行）。
	if !pl.itemUseBusy() {
		fmt.Fprintf(nc, ">gm jingmai item %s: %s 未受理（看服务日志 item use 行）\r", who, item)
		return
	}
	// 落账后的读数按预检结果推：修为 −Cost、开穴 +1 穴（融汇 1 重）、升重件到第 Raise 重。
	facultyAfter := facultyBefore - int32(use.Cost)
	xueWeiAfter, ronghuiAfter := xueWeiBefore, use.Raise
	if use.Open {
		xueWeiAfter, ronghuiAfter = xueWeiBefore+1, 1
	}
	max, cur := sys.WuJiPointsOf(st)
	fmt.Fprintf(nc, ">gm jingmai item %s: %s（%s → %s）%s 已受理，读条 3800ms 后下发；修为 %d→%d 穴位 %d 融汇 %d 武技点 %d/%d（受理前）\r",
		who, item, x.Name, x.XueWei, xueWeiSummary(&use), facultyBefore, facultyAfter,
		xueWeiAfter, ronghuiAfter, cur, max)
}

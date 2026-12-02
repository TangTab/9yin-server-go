// xueweiitem.go 穴位道具目录：tool_item.ini 里 script=XueWeiItem 且带 XueweiID 的行。
//
// 「灵枢遗策·<穴名>」/「穴位-<穴名>N」（功能包 136：读条 3800ms、动作
// xl_ng_succeed_02）。每件绑定一个穴位，右键使用扣修为 CostFac 后：
//
//	不带 ModifyType / ModifyType=0   打通 XueweiID（开穴）
//	ModifyType=1                    把已打通的 XueweiID 升到融汇 ModifyLevel 重
//
// 融汇重就是 View44 行的 RonghuiLevel（客户端显示「融会贯通：第 N 重」）。阳维脉
// 六穴（xw_1601 金门 … xw_1606 哑门）各 4 篇：第 1 篇开穴、第 2–4 篇升到 2/3/4
// 重，而阳维逐层门槛正是 L9 开穴、L17/25/33 融汇 2/3/4 重——整条阳维脉全靠这
// 24 件道具推（内功开穴规则一条都不指向 xw_16xx）。
//
// UseCondition 是条件号（逗号分隔，全部满足才能用；并入条件闭包由 Catalog.Satisfied
// 求值）。阳维的链是串行的：金门1＝阳维已开通且金门未打通、金门2＝金门融汇恰
// 1 重、金门3＝恰 2 重……阳交1＝金门 4 重且阳交未打通。
//
// 不带 XueweiID 的 13 行（xueweitool_duihuan_*「正脉第 N 穴位开通道具」）是兑换
// 店的凭证（exchangeitem.ini 的输入侧），不进本目录。
package jingmaidata

import "strings"

// 穴位道具 ModifyType 的两种效果。
const (
	// XueWeiItemOpen 打通穴位。
	XueWeiItemOpen int32 = 0
	// XueWeiItemRaise 把已打通的穴位升到融汇 ModifyLevel 重。
	XueWeiItemRaise int32 = 1
)

// XueWeiItem 一件穴位道具。
type XueWeiItem struct {
	ConfigID string
	// Name 道具名（灵枢遗策·中府 / 穴位-金门2）。
	Name string
	// XueWei 目标穴位。
	XueWei string
	// CostFac 修为消耗（开穴 1000–500 万；阳维升重 1420–318 万）。
	CostFac int64
	// ModifyType 0＝打通穴位；1＝升融汇重。未写按 0。
	ModifyType int32
	// ModifyLevel 升到的融汇重（ModifyType=1 才有意义；打开通行的值是 1）。
	ModifyLevel int32
	// UseCondition 使用条件 ID（全部满足才能用）。
	UseCondition []string
}

// XueWeiItem 按道具 ConfigID 取穴位道具定义。
func (c *Catalog) XueWeiItem(id string) (*XueWeiItem, bool) {
	if c == nil {
		return nil, false
	}
	x, ok := c.xueWeiItems[id]
	return x, ok
}

// XueWeiItemCount 收录的穴位道具件数。
func (c *Catalog) XueWeiItemCount() int {
	if c == nil {
		return 0
	}
	return len(c.xueWeiItems)
}

// XueWeiItemsOf 指向某穴位的全部穴位道具（tool_item.ini 节序）。
func (c *Catalog) XueWeiItemsOf(xueWei string) []*XueWeiItem {
	if c == nil {
		return nil
	}
	var out []*XueWeiItem
	for _, id := range c.xueWeiItemOrder {
		if x := c.xueWeiItems[id]; x.XueWei == xueWei {
			out = append(out, x)
		}
	}
	return out
}

// flushXueWeiItem tool_item.ini 一节 flush 成穴位道具：script=XueWeiItem 且带
// XueweiID 才收；使用条件并入条件闭包。
func (c *Catalog) flushXueWeiItem(section string, buf map[string]string) {
	if section == "" || strings.TrimSpace(buf["script"]) != "XueWeiItem" {
		return
	}
	for _, id := range splitConditions(buf["UseCondition"]) {
		c.itemConditions = append(c.itemConditions, id)
	}
	xueWei := strings.TrimSpace(buf["XueweiID"])
	if xueWei == "" {
		return // 兑换凭证（xueweitool_duihuan_*）：没有目标穴位
	}
	if _, dup := c.xueWeiItems[section]; dup {
		return
	}
	x := &XueWeiItem{
		ConfigID: section, Name: strings.TrimSpace(buf["Name"]), XueWei: xueWei,
		ModifyLevel: 1,
	}
	if v, ok := atoi32(buf["CostFac"]); ok && v > 0 {
		x.CostFac = int64(v)
	}
	if v, ok := atoi32(buf["ModifyType"]); ok {
		x.ModifyType = v
	}
	if v, ok := atoi32(buf["ModifyLevel"]); ok && v > 0 {
		x.ModifyLevel = v
	}
	x.UseCondition = splitConditions(buf["UseCondition"])
	c.xueWeiItems[section] = x
	c.xueWeiItemOrder = append(c.xueWeiItemOrder, section)
}

// splitConditions UseCondition 列（逗号分隔）。
func splitConditions(value string) []string {
	var out []string
	for _, id := range strings.Split(value, ",") {
		if id = strings.TrimSpace(id); id != "" {
			out = append(out, id)
		}
	}
	return out
}

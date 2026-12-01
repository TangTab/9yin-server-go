package rolestate

// baganchor.go 背包扩容锚点（script=Bag 扩容包落到扩展页的行）的存档模型。
//
// 口径来自官服大号登录抓包（2026-12-01，F:\Game\Online\9yin\9yin-server-go2\
// 资料\大号登陆.pcapng，线路 7071）：扩展页 3/122/124/126 上的行是**完整物品
// 行**＋BeginPos/EndPos/Hardiness/MaxHardiness，过期锚点照发（Hardiness 0 省略）、
// 继续占位；每个扩展格固定 36 格窗口（Begin=19+(格号-1)×36）。行帧在
// entergen/baganchor.go，本文件只有数据与算术。

import "slices"

// 扩展格窗口（share/rule/newtoolbox.ini [Capacity]：BaseCap=18 基础格在前、
// BagMaxCap=36 每个扩展格最多扩 36；18+36+36=90＝背包页容量）。官服大号：
// 扩展格 1 的包 19..36、扩展格 2 的包 55..72。
const (
	BagExtWindowStart = 19
	BagExtWindowSize  = 36
)

// BagAnchor 一条扩容锚点。模板字段（ItemType/ColorLevel/Level/LogicPack/
// ArtPack/TextureType/IsMarketItem/MaxHardiness/ValidTime/ValidType）在落锚时
// 随物品目录入档——行帧取自这里，与 BagItem 同款做法（目录后续变动不影响
// 老档的行）。
//
// 计时两种（官服同一行上表达，Hardness＝剩余整小时）：
//
//	按天  ValidTime>0（ValidType=2）：Begin 起算 ValidTime 天，绝对到期
//	      （Expires）；行帧带 ValidTime/BeginTime/ValidType。
//	按小时 ValidTime==0 且 MaxHardiness>0：总时长 MaxHardiness 小时，**只算
//	      在线时间**（RemainSec＋本轮计时起点 CountSince；官服样本：2017 年拿
//	      的包到 2026 年仍剩 164/168 小时）。
//	MaxHardiness==0 且 ValidTime==0：不计时（现表无此行，防御性保留）。
type BagAnchor struct {
	Page     int    `json:"page"` // 背包分类页 1..4（＝包行 ViewID）
	Slot     int    `json:"slot"` // 扩展格 1..AddToolBoxCap
	ConfigID string `json:"configID"`
	Boost    int    `json:"boost"` // 扩容格数（[BagCapacity] 按包行 Level 档）
	UID      string `json:"uid,omitempty"`
	Bind     int    `json:"bind,omitempty"`

	ItemType     int `json:"itemType"`
	ColorLevel   int `json:"colorLevel,omitempty"`
	Level        int `json:"level,omitempty"`
	LogicPack    int `json:"logicPack,omitempty"`
	ArtPack      int `json:"artPack,omitempty"`
	TextureType  int `json:"textureType,omitempty"`
	IsMarketItem int `json:"isMarketItem,omitempty"`
	MaxHardiness int `json:"maxHardiness,omitempty"` // 总时长（小时）
	ValidTime    int `json:"validTime,omitempty"`    // 按天的包：天数
	ValidType    int `json:"validType,omitempty"`

	Begin      int64 `json:"begin,omitempty"`      // 按天：起算 unix 秒
	Expires    int64 `json:"expires,omitempty"`    // 按天：到期 unix 秒
	RemainSec  int64 `json:"remainSec,omitempty"`  // 按小时：上次折算时的剩余在线秒
	CountSince int64 `json:"countSince,omitempty"` // 按小时：本轮在线计时起点（0＝未计时）
}

// BeginPos / EndPos 该锚点覆盖的背包格号区间（含两端）。
func (a BagAnchor) BeginPos() int { return BagExtWindowStart + (a.Slot-1)*BagExtWindowSize }
func (a BagAnchor) EndPos() int   { return a.BeginPos() + a.Boost - 1 }

// Covers 背包格号是否落在该锚点的区间内。
func (a BagAnchor) Covers(slot int) bool { return slot >= a.BeginPos() && slot <= a.EndPos() }

// Timed 是否计时包。
func (a BagAnchor) Timed() bool { return a.MaxHardiness > 0 }

// RemainSeconds 剩余秒（不计时包恒 0，用 Timed 区分）。调用方在事件循环上
// 或持角色态快照（读 CountSince/RemainSec 不加锁——写入只在事件循环）。
func (a BagAnchor) RemainSeconds(now int64) int64 {
	if a.MaxHardiness <= 0 {
		return 0
	}
	if a.ValidTime > 0 {
		return max(a.Expires-now, 0)
	}
	left := a.RemainSec
	if a.CountSince > 0 {
		left -= now - a.CountSince
	}
	return max(left, 0)
}

// Expired 计时包是否已到期（剩余为 0）。
func (a BagAnchor) Expired(now int64) bool { return a.Timed() && a.RemainSeconds(now) <= 0 }

// Hardness 行帧 Hardness＝剩余小时数，**向上取整**（0＝已到期/不计时，行上
// 省略）。客户端拿 Hardiness<=0 判过期（form_bag_new_func.lua：过期包范围内的
// 物品只能拿出、不能原地用；腾空后自动发 msg34 删），向下取整会让包提前一小时
// 被当成过期；向上取整则最后不足一小时显示 1、真正到期才归 0，到整点边界时
// 恰为整数小时。官服样本（大号 164/168）两种取整都吻合，取稳妥的。
func (a BagAnchor) Hardness(now int64) int {
	remain := a.RemainSeconds(now)
	if remain <= 0 {
		return 0
	}
	return int((remain + 3599) / 3600)
}

// LeftSeconds 按天的包的剩余秒（行帧 LeftTime；官服建号-05-轻功抓包：放置时
// 2592000，一分钟后推 2591940）。非按天的包 0。
func (a BagAnchor) LeftSeconds(now int64) int {
	if a.ValidTime <= 0 {
		return 0
	}
	return int(a.RemainSeconds(now))
}

// NextChange 下一次该给客户端推属性更新的 unix 秒；没有可等的到点＝0。
//
//	按天  自 Begin 起每 60 秒推一次 LeftTime（官服建号-05-轻功抓包：放置后
//	      +59.9s 推 LeftTime=2591940）；到期时刻再推最后一次（LeftTime=0）。
//	按小时 剩余小时数（向上取整）变化时推 Hardness：剩余 r=k·3600+s 时再过
//	      s 秒跌破 k·3600（s=0 即恰好整小时时，下一个边界在 +3600 秒）；到期
//	      那一秒也推（Hardness=0）。
//	停表（未起算）/已过期/不计时 ＝ 0。
func (a BagAnchor) NextChange(now int64) int64 {
	if !a.Timed() {
		return 0
	}
	if a.ValidTime > 0 {
		if now >= a.Expires {
			return 0
		}
		elapsed := max(now-a.Begin, 0)
		if next := a.Begin + (elapsed/60+1)*60; next < a.Expires {
			return next
		}
		return a.Expires
	}
	if a.CountSince == 0 {
		return 0
	}
	remain := a.RemainSeconds(now)
	if remain <= 0 {
		return 0
	}
	step := remain % 3600
	if step == 0 {
		step = 3600
	}
	return now + step
}

// Due 此刻是否有到点的更新要推（NextChange 以 now-1 为基准算出的下一个到点
// 落在 now 或之前）。到期那一秒也算——最后一次把 0 推给客户端。
func (a BagAnchor) Due(now int64) bool {
	next := a.NextChange(now - 1)
	return next != 0 && next <= now
}

// FoldedForSave 存档形态：按小时的包把本轮已过的在线时长折进 RemainSec、
// 清掉计时起点——档里永远是「未在计时」的形态，下次读档由
// StartBagAnchorClocks 重新起算（离线时间不计）。
func (a BagAnchor) FoldedForSave(now int64) BagAnchor {
	if a.Timed() && a.ValidTime == 0 && a.CountSince > 0 {
		a.RemainSec = a.RemainSeconds(now)
		a.CountSince = 0
	}
	return a
}

// FoldBagAnchorsForSave 存档用的锚点集副本（见 FoldedForSave；不动原切片）。
// 没有需要折算的行时原样返回。
func FoldBagAnchorsForSave(anchors []BagAnchor, now int64) []BagAnchor {
	need := false
	for _, anchor := range anchors {
		if anchor.Timed() && anchor.ValidTime == 0 && anchor.CountSince != 0 {
			need = true
			break
		}
	}
	if !need {
		return anchors
	}
	folded := slices.Clone(anchors)
	for i := range folded {
		folded[i] = folded[i].FoldedForSave(now)
	}
	return folded
}

// StartBagAnchorClocks 读档/进场后启动按小时计时：未在计时且有剩余的行从
// now 起算。登录链在事件循环上调用。
func StartBagAnchorClocks(anchors []BagAnchor, now int64) {
	for i := range anchors {
		if anchors[i].Timed() && anchors[i].ValidTime == 0 && anchors[i].CountSince == 0 && anchors[i].RemainSec > 0 {
			anchors[i].CountSince = now
		}
	}
}

// NextBagAnchorChange 全部锚点里最早的剩余整小时变化时刻（无计时包 0）。
func NextBagAnchorChange(anchors []BagAnchor, now int64) int64 {
	next := int64(0)
	for _, anchor := range anchors {
		if t := anchor.NextChange(now); t != 0 && (next == 0 || t < next) {
			next = t
		}
	}
	return next
}

package skilldesc

// buffdamage.go 「事件 → 造成伤害」这类触发的判别（纯函数，不读文件）。
//
// 解析器（buffdesc.go）把带「附加 / 额外 / 造成…伤害」字样的句子一律记成「附加伤害没做 /
// 直接造成伤害没做」关着。那一档里混着不少不是事件动作的：持续伤害（由状态带）、受到伤害
// 增减（属性 / 结算管线的事）、「N 秒内…」「下一击…」（要先挂一段时间的状态）、把「造成
// 伤害时」这个触发短语当成效果的。这里按从句分开，各给一句原因；只有真是「事件一发生就对
// 对手方造成一次伤害」的才算伤害动作，并给出描述里写了的伤害系与点数——生成器（tools/
// datagen bufftrigger）拿它去对伤害计算行。

import (
	"regexp"
	"strings"
)

// DamageSpec 一句伤害动作描述里的伤害。
type DamageSpec struct {
	Type    int    // 伤害系（同 skilldata.DamageEntry.DamageType：0 外功、1 刚、2 柔、3 阴、4 阳）；-1 = 描述没写
	Points  string // 「N点」的 N；空 = 没写点数
	Percent string // 伤害动作那一从句里「N%…伤害」的 N（几率的百分比不算）；空 = 没写
}

// DamageAction 的第二个返回值（空 = 是伤害动作）：不是的，是哪一种。
const (
	DamageDot     = "持续伤害由状态带（DOT）"
	DamageMod     = "受到伤害增减（不是事件动作）"
	DamageWindow  = "要在一段时间里生效（先挂状态）"
	DamageNext    = "延到下一击 / 下次（由状态带）"
	DamageCast    = "出招时附加的（要看是哪一招）"
	DamageOffside = "伤害落在自己或一片范围"
	DamageNotIt   = "伤害不是这一处的效果"
	// DamageBack 与解析器的「反弹 / 反击没做」同一句（清单里并进同一类）：反击动词写在触发
	// 短语前面的（「反击受到伤害的 20% 给攻击者」）解析器当成「直接造成伤害」。
	DamageBack = "反弹 / 反击没做"
)

var (
	bdDamageType = map[string]int{"外功": 0, "刚": 1, "柔": 2, "阴": 3, "阳": 4}
	bdSepRe      = regexp.MustCompile(`[，,；;。]`)
	bdSustainRe  = regexp.MustCompile(`持续`)
	bdDotWordRe  = regexp.MustCompile(`灼烧|流血|中毒|腐蚀|腐烂|吞噬|每秒|每隔|每[一二两三四五六七八九十\d]+秒`)
	bdSpanRe     = regexp.MustCompile(`持续[一二两三四五六七八九十\d]+\s*(?:秒|分|分钟|天|回合)`)
	bdWindowRe   = regexp.MustCompile(`[一二两三四五六七八九十\d]+\s*秒内|一段时间内`)
	bdDurationRe = regexp.MustCompile(`^持续[一二两三四五六七八九十\d]+\s*秒`)
	bdNextRe     = regexp.MustCompile(`下一击|下一招|下次攻击|下一次攻击|下次出招|下次受击`)
	bdBackWordRe = regexp.MustCompile(`反弹|反震|反击|反伤`)
	// 我打中时的伤害动作：「附加 / 附带 / 额外造成…伤害」，或「造成…伤害」（中间至少一个字——
	// 「造成伤害时」是触发短语，不是效果）。
	bdExtraRe = regexp.MustCompile(`(?:附加|附带|额外造成|造成额外|追加)[^，,；;。]{0,14}?伤害`)
	bdDealRe  = regexp.MustCompile(`造成[^，,；;。时后]{1,14}?伤害`)
	// 我被打 / 招架住时的反击伤害：对 / 给 / 令 / 使 + 攻击者一方 + … + 伤害。
	bdBackRe = regexp.MustCompile(`(?:对|给|令|使)[^，,；;。]{0,8}?(?:攻击者|对方|对手|敌人|敌方|目标|其|来犯)[^，,；;。]{0,14}?伤害`)
	// 「使其受到伤害增加」：伤害短语后面紧跟增减，说的是受到伤害增减。
	bdAfterModRe = regexp.MustCompile(`^[^，,；;。]{0,3}(?:增加|提高|提升|降低|减少|减免|翻倍|加倍)`)
	bdModRe      = regexp.MustCompile(`(?:受到[^，,；;。]{0,6}伤害|所受伤害|伤害值|^伤害)[^，,；;。]{0,6}(?:降低|减少|减免|提高|增加|提升|翻倍|加倍)|(?:降低|减少|减免|提高|增加|提升|分担|分摊|转化|抵消|抵挡|吸收|免疫|无视|承受|回复|恢复|治疗|吸取|承担)[^，,；;。]{0,10}伤害|伤害[^，,；;。]{0,10}(?:承担|分摊|分担|转化|转换|回复|恢复|治疗)|(?:受到|承受)的?(?:额外|更多|更高)|额外(?:受到|承受)|更易受到|不易受到`)
	bdOffsideRe  = regexp.MustCompile(`(?:自身|自己)[^，,；;。]{0,8}(?:额外)?(?:造成|损失|受到)|(?:对|给)(?:自身|自己)|造成[^，,；;。]{0,8}(?:自身|自己)|周围|范围|所有敌|全体`)
	bdTypeRe     = regexp.MustCompile(`(外功|刚|柔|阴|阳)(?:性|属性|寒)?伤`)
	bdPointsRe   = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*点`)
	// 「N%…伤害」：N% 与「伤害」之间不再有百分比（「有 50% 几率造成额外 20% 的伤害」取 20）。
	bdPercentRe = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*%[^，,；;。%]{0,8}?伤害`)
)

// Checkable 描述里有没有能拿来跟伤害计算行核对的数（伤害系、点数、百分比）——只按显示名
// 对上的伤害计算行要有一样对得上才认。
func (s DamageSpec) Checkable() bool { return s.Type >= 0 || s.Points != "" || s.Percent != "" }

// DamageAction 这一处触发是不是「事件一发生，就对对手方造成一次伤害」的动作：是的话给出
// 描述里的伤害系与点数（why 为空）；不是的说明是哪一种（上面的常量）。只认 hit / behit /
// parry 三个事件点，按从句判：任一从句是伤害动作就算；「N 秒内」「下一击」「持续」写在
// 前面的从句把后面的伤害动作归成那类；全都不是的按下一击 → DOT → 受到伤害增减 → 一段
// 时间 → 反弹 → 别的归因。
func DamageAction(t BuffTrigger) (spec DamageSpec, why string) {
	s := parenRe.ReplaceAllString(t.Clause, "")
	spec.Type = -1
	if m := bdTypeRe.FindStringSubmatch(s); m != nil {
		spec.Type = bdDamageType[m[1]]
	}
	if m := bdPointsRe.FindStringSubmatch(s); m != nil {
		spec.Points = m[1]
	}
	if t.Event == buffEventCast {
		return spec, DamageCast
	}
	if t.Event != buffEventHit && t.Event != buffEventBeHit && t.Event != buffEventParry {
		return spec, DamageNotIt
	}
	mine := t.Event == buffEventHit
	var action string
	var next, dot, window, mod bool
	for _, part := range bdSepRe.Split(s, -1) {
		part = strings.TrimSpace(part)
		deals := bdDeals(part, mine)
		sustained := bdSustainRe.MatchString(bdSpanRe.ReplaceAllString(part, "")) // 「持续 N 秒」是时长，不是 DOT
		switch {
		case bdNextRe.MatchString(part):
			next = true
		case bdDurationRe.MatchString(part) && action != "":
			action, window = "", true // 「附加 N% 伤害，持续 N 秒」：伤害挂在一段时间的状态上
		case bdDurationRe.MatchString(part), bdWindowRe.MatchString(part):
			window = true // 窗口写在前面的：「…可在 6 秒内攻击时，每击附加…」
		case deals && !sustained && !window && !dot:
			action = part
		case sustained, bdDotWordRe.MatchString(part):
			dot = true
		case bdModRe.MatchString(part):
			mod = true
		}
	}
	if action != "" {
		if bdOffsideRe.MatchString(action) {
			return spec, DamageOffside
		}
		if m := bdPercentRe.FindStringSubmatch(action); m != nil {
			spec.Percent = m[1]
		}
		return spec, ""
	}
	switch {
	case next:
		return spec, DamageNext
	case dot:
		return spec, DamageDot
	case mod:
		return spec, DamageMod
	case window:
		return spec, DamageWindow
	case bdBackWordRe.MatchString(s):
		return spec, DamageBack
	}
	return spec, DamageNotIt
}

// bdDeals 这一从句是不是对我打的这一击的目标（mine）/ 攻击者（否则）造成一次伤害。
func bdDeals(part string, mine bool) bool {
	res := []*regexp.Regexp{bdBackRe}
	if mine {
		res = []*regexp.Regexp{bdExtraRe, bdDealRe}
	}
	for _, re := range res {
		if at := re.FindStringIndex(part); at != nil {
			return !bdAfterModRe.MatchString(part[at[1]:])
		}
	}
	return false
}

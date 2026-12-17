// buffdesc.go buff 描述里「触发句」的解析：纯函数，不读文件。
//
// 内功 / 套路状态的描述（string_buff_desc.idres 的 desc_buf_…_<级>）写的是「某事件时有几率
// 触发某效果」，官服的对应逻辑在服务端专有的 EventProcess 表里，客户端树只有描述。这里把
// 一段描述拆成触发句：事件（hit / behit / parry / cast / dodge）、几率、条件、冷却、点名的
// 效果名与直接回复的数值；判不出的留在 Why 里（入表但关着）。只给 tools/datagen bufftrigger
// 用：解析在离线生成时做，服务端运行期只读产物（internal/bufftrigger）。
//
// 描述的形（2026-12 客户端树）：
//
//	<font color="#f9fc00">上清无极功</font><br/><font color="#FF3030">金丹渡劫</font>：气血低于30%时受到攻击，
//	在6秒内快速恢复30%的最大气血值，200秒冷却<br/>…
//
// 第一行是状态自己的名字（标题），其后每行一个效果；行首带色的是效果名（对应族里另一个
// 状态的显示名）。一行里可以有几处触发（逗号分开，「如果招架成功…，则每次招架为自身回复…」
// 是一处，前后的「受到剑击有几率反弹…」是另一处）。点名了状态的，数值由那个状态的配置带
// （时长 / 周期回复），这里不再取直接回复；只描述属性、没有触发词的行不在这里管（属性包
// 在配置里）。
package skilldesc

import (
	"regexp"
	"strconv"
	"strings"
)

// BuffTrigger 描述里的一处触发。
type BuffTrigger struct {
	Event   string // hit / behit / parry / cast / dodge；空 = 没认出事件
	Chance  int    // 100 = 没提几率；-1 = 提了没给数值
	Cond    string // 机器条件（mp<40 一类；逗号分隔），空 = 无条件
	CondRaw string // 机器判不了的条件原文（进了 Why）
	CDMS    int    // 文本里的冷却（「200秒冷却」「每4秒最多触发一次」「25秒调息」）
	State   string // 点名的效果名（行首带色的子效果名、引号里的状态名）
	Quoted  bool   // 点名来自引号；否则是行首带色的子效果名
	Target  string // 效果给谁：self（缺省）/ attacker（对手方；hit 时是受击者）
	Heal    string // 直接回血：N / N%max / N%cur
	MP      string // 直接回内力：同上
	Count   int    // 满 N 次才执行（「招架成功15次后」「7次出招后」）：0 = 每次都判
	// CondState 条件点名的自身状态（「若自身存在“寂灭”」「处于“天”时」）：引号里的名字，生成器对成
	// buff:<状态号>；对不上按原文关着
	CondState string
	Clause    string // 这一句的原文（去标签）
	Why       string // 不该生效的原因；空 = 可入表
}

const (
	buffEventHit   = "hit"
	buffEventBeHit = "behit"
	buffEventParry = "parry"
	buffEventCast  = "cast"
	buffEventDodge = "dodge"
)

const bdNum = `(\d+(?:\.\d+)?)\s*([%％点])`

var (
	fontNameRe  = regexp.MustCompile(`^\s*<font[^>]*>\s*([^<]{1,16}?)\s*</font>\s*[：:]?`)
	brSplitRe   = regexp.MustCompile(`(?i)<br\s*/?>|\n`)
	quoteNameRe = regexp.MustCompile(`(?:添加|获得|赋予|施加|陷入|激发|进入|成为|将目标|给目标|使目标|令目标|将对方|使对方)[^“”]{0,14}?[“"「]([^”"」]{1,12})[”"」]`)
	// 计次从句（「出招3次后」）跟它后面那一句是一处。
	counterTailRe = regexp.MustCompile(`[一二两三四五六七八九十\d]次后$`)
	// 接续从句（「7秒内不再次遭受攻击」「则再次出招」）是这一句里的条件 / 效果，不起一句；光杆的
	// 触发（「招架时」）跟后面那一句是一处。
	continuationRe = regexp.MustCompile(`^(?:[一二两三四五六七八九十\d.]+\s*秒|则|再次|不再次|否则|并|且|同时)`)
	bareTriggerRe  = regexp.MustCompile(`^(?:每每|每次|每当)?(?:被攻击|受到攻击|受击|被打|被击中|被命中|攻击|出招|招架|格挡|闪避)(?:成功)?(?:时|后)?$`)
	// 触发短语。同一句里取最先出现的（效果里的控制词在触发短语之后，不会被当触发）。
	triggerPhrases = []struct {
		event string
		re    *regexp.Regexp
	}{
		{buffEventDodge, regexp.MustCompile(`闪避[^，。；]{0,4}(?:成功|时|后)|成功闪避`)},
		{buffEventParry, regexp.MustCompile(`招架成功|成功招架|格挡成功|成功格挡|(?:每每|每次)?招架(?:对方|敌人|攻击|时|后|，)|(?:每次|成功)?格挡(?:时|后|攻击|[^，。；]{0,4}攻击)`)},
		{buffEventBeHit, bdBehitRe},
		{buffEventCast, castRe},
		{buffEventHit, hitRe},
	}
	bdImmuneRe = regexp.MustCompile(`免疫|无法被|不可被|不会被`)
	castRe     = regexp.MustCompile(`出招(?:时|后|，|,|有几率|会|则|都|[^，。；]{0,3}次后)|施展|施放|使用(?:招式|技能|武功)|招式命中|使用[^，。；]{0,4}招`)
	// 出招的白话形；别的形（「使用怒气招式后」「施展轻功时」）是带条件的。
	castPlainRe = regexp.MustCompile(`^(?:每每|每次)?出招|^(?:施展|施放|使用)(?:招式|技能|武功)(?:时|后|$)|^招式命中|^(?:施展|施放|使用)$`)
	hitRe       = regexp.MustCompile(`攻击命中|攻击(?:可|会|将|必定|必)?造成|命中目标|命中时|击中|攻击[^，。；]{0,6}(?:时|后)|攻击有|攻击后|攻击敌人|造成伤害时|攻击[^，。；]{0,8}几率|暴击时|会心时|攻击附加|攻击则|攻击[^，。；]{0,10}(?:目标|敌人)`)
	// 被打中的白话形；别的形（「被运行江湖内功的玩家攻击时」）是带条件的。
	bdBehitRe    = regexp.MustCompile(`(?:被|受到|遭受)[^，。；，]{0,12}(?:攻击|击中|命中|伤害|暴击|会心|剑击)|受[^，。；，]{1,4}攻击|受击|被打`)
	behitPlainRe = regexp.MustCompile(`^(?:被|受到|遭受)(?:任意)?(?:攻击|命中|击中|伤害|暴击|会心|剑击)|^受(?:任意)?攻击|^受击|^被打`)
	counterRe    = regexp.MustCompile(`[二两三四五六七八九十\d]次|[一二两三四五六七八九十]{2,}次`)
	// 计次只认两种：触发短语开头紧跟的「N次」（「招架成功15次后」「受到5次攻击后被击倒」），或紧挨在
	// 触发短语前面的（「7次出招后」）。别的「N次」不是计次——「15秒内格挡15次」是时间窗、「每受击6次」
	// 是周期、「下3次攻击」是接下来的几次、「累计6次后进入冷却」是按次数进冷却。
	countGateAfterRe = regexp.MustCompile(`^(?:成功)?(?:受到|遭受|被|受击|招架|格挡|闪避|出招|攻击|击中|命中)(?:成功|身|对方|敌人|攻击)?([一二两三四五六七八九十\d]+)次`)
	countNumRe       = regexp.MustCompile(`^[一二两三四五六七八九十\d]+次$`)
	// 「被刚伤害攻击时」：打来的那一击的伤害系是机器条件；「内功伤害」没有对应的系，不算。
	typedDmgRe  = regexp.MustCompile(`(外功|刚|柔|阴|阳)伤害`)
	periodicRe  = regexp.MustCompile(`每(?:隔)?[一二两三四五六七八九十\d]+秒|每秒`)
	cdMSRe      = regexp.MustCompile(`([一二两三四五六七八九十\d]+)\s*秒(?:内)?\s*(?:冷却|最多(?:只能)?触发一次|只能触发一次|仅(?:可)?(?:生效|触发)一次|无法(?:再次)?触发|不能(?:再次)?触发|不会再触发|的?(?:回气|调息)(?:时间)?|CD)|(?:回气|调息|冷却)(?:时间)?\s*([一二两三四五六七八九十\d]+)\s*秒|触发间隔\s*([一二两三四五六七八九十\d]+)\s*秒|每\s*([一二两三四五六七八九十\d]+)\s*秒(?:才|仅|只)`)
	chanceRe    = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*[%％]\s*(?:的)?\s*(?:几率|概率|机会)`)
	bdChanceAny = regexp.MustCompile(`几率|概率|机会|有可能`)
	killRe      = regexp.MustCompile(`击杀|击败|攻克|杀死|击毙|致死`)
	// 冷却写分钟的（「调息1分钟」）。
	cdMinRe     = regexp.MustCompile(`([一二两三四五六七八九十\d]+)\s*分(?:钟)?`)
	hpBelowRe   = regexp.MustCompile(`(?:气血|血量|生命)(?:值)?(?:低于|少于|不足|小于|<)\s*(\d+(?:\.\d+)?)\s*[%％]`)
	mpBelowRe   = regexp.MustCompile(`内力(?:值)?(?:低于|少于|不足|小于|<)\s*(\d+(?:\.\d+)?)\s*[%％]`)
	mpAboveRe   = regexp.MustCompile(`内力(?:值)?(?:高于|超过|大于|>)\s*(\d+(?:\.\d+)?)\s*[%％]`)
	unparriedRe = regexp.MustCompile(`未招架|未被招架|未格挡|未被格挡|未及招架`)
	parriedRe   = regexp.MustCompile(`被招架|被格挡`)
	onOtherRe   = regexp.MustCompile(`(?:给|对|为|使|令|将)(?:攻击者|对方|目标|敌人|敌方|来敌|对手|其)`)
	// 没带动词的光杆「目标 / 敌人」（「降低目标8%内功防御」）：句里没提自己就是给对手方。
	plainOtherRe = regexp.MustCompile(`目标|敌人|敌方|对方|来敌|对手|攻击者`)
	bdSelfRe     = regexp.MustCompile(`自身|自己|本人`)
	// 清除 / 解除状态的句子不是挂状态；「N秒内不再受击则…」是延时条件；「被外功伤害攻击时」
	// 是只对某类伤害的条件：都表达不了。
	bdCleanseRe = regexp.MustCompile(`清除|移除|解除|驱散|消除|祛除|抵消`)
	delayedRe   = regexp.MustCompile(`秒内(?:不|未|没|无)`)
	dmgTypeRe   = regexp.MustCompile(`(?:外功|内功|阳|阴|柔|刚|毒|真实|技能|招式|远程|近身)伤害[^，。；]{0,3}(?:攻击|命中|击中)|(?:被|受到|遭受)[^，。；，]{0,5}(?:外功|内功|阳|阴|柔|刚|毒)(?:伤害)?`)
	// 句中的「若…」与「自身存在“X”」是条件；「说的是目标的行为」那句不是载体自己的触发。
	condMidRe      = regexp.MustCompile(`(?:若|如果|假如)[^，。；，]{1,16}`)
	selfCondRe     = regexp.MustCompile(`(?:自身|自己)?(?:存在|处于|带有|身上有|身中)“[^”]+”`)
	otherSubjectRe = regexp.MustCompile(`目标|敌人|对方|来敌|对手`)
	// 对手方的状态是条件（「来自“腐骨”目标的攻击」）：表表达不了。
	targetCondRe = regexp.MustCompile(`来自[^，。；]{0,12}目标|目标(?:处于|带有|身上|存在)[^，。；]{0,8}|(?:命中|攻击)[^，。；]{0,10}(?:“[^”]+”|状态)[^，。；]{0,4}的?(?:目标|敌人)|(?:攻击|命中)[^，。；]{0,6}(?:身中|带有|处于|存在)[^，。；]{0,10}(?:目标|敌人)`)
	// 回复的两种语序：「恢复2%内力」「恢复内力值的5%」「回复自身4点内力」。
	restoreMPRe = regexp.MustCompile(`(?:回复|恢复|回|返还)[^，。；]{0,8}?` + bdNum + `[^，。；]{0,4}?内力|(?:回复|恢复|回|返还)[^，。；]{0,8}?内力[^，。；]{0,4}?` + bdNum)
	restoreHPRe = regexp.MustCompile(`(?:回复|恢复|回)[^，。；]{0,8}?` + bdNum + `[^，。；]{0,8}?(?:气血|生命|血量)|(?:回复|恢复|回)[^，。；]{0,8}?(?:气血|生命|血量)[^，。；]{0,6}?` + bdNum)
	overTimeRe  = regexp.MustCompile(`[一二两三四五六七八九十\d]+\s*秒内`)
	costRe      = regexp.MustCompile(`(?:扣除|消耗|失去|花费|耗去)[^，。；]{0,10}(?:气血|内力|血量|生命|真气|轻功)|(?:扣除|消耗)[^，。；]{0,6}层`)
	// 攻击的白话形；别的形（「攻击8米内的玩家时」）是带条件的。暴击只在 hit 上是机器条件。
	hitPlainRe = regexp.MustCompile(`^(?:攻击时|攻击后|攻击有|攻击命中|命中时|击中|命中目标|攻击敌人|攻击目标|造成伤害时|攻击附加|攻击则|暴击时|会心时|攻击(?:可|会|将|必定|必)?造成|攻击[^，。；]{0,8}几率)`)
	critRe     = regexp.MustCompile(`暴击|会心`)
	// 按倍数、按伤害比例的回复算不出数；「只对玩家」是机器条件。
	ratioRe      = regexp.MustCompile(`倍|伤害值|伤害的|已损失|所受|缺失`)
	playerOnlyRe = regexp.MustCompile(`(?:只|仅)对玩家`)
	shieldRe     = regexp.MustCompile(`吸收[^，。；]{0,8}伤害|护盾`)
	extraDmgRe   = regexp.MustCompile(`附加[^，。；]{0,10}伤害|额外[^，。；]{0,12}伤害|追加[^，。；]{0,10}伤害`)
	counterDmgRe = regexp.MustCompile(`反弹|反震|反射|反击|反伤`)
	dealDmgRe    = regexp.MustCompile(`造成[^，。；]{0,14}伤害|受到[^，。；]{0,6}(?:额外|阳|阴|柔|刚|外功)?伤害`)
	controlRe    = regexp.MustCompile(`定身|眩晕|击晕|昏迷|击飞|击倒|击退|封招|无法移动|无法出招|无法行动|禁轻功|无法使用轻功|无法施展|缴械|僵直|束缚|沉默|拉[近扯引]|减速|定住|麻痹|麻木`)
	addStateRe   = regexp.MustCompile(`添加|获得|附加|赋予|施加|激发|进入|陷入`)
	propChangeRe = regexp.MustCompile(`提高|提升|增加|降低|减少|增强|削弱`)
	parenRe      = regexp.MustCompile(`[（(]([^（）()]*)[）)]`)
	btSepRe      = regexp.MustCompile(`[，,；;。]`)
	btLeadRe     = regexp.MustCompile(`^(?:每当|每每|每次|当|如果|假如|一旦|若)`)
	condKeyword  = regexp.MustCompile(`低于|高于|不足|超过|少于|小于|大于|状态|处于|存在|带有|拥有|身带|层|玩家|暴击|会心|叠满|叠至|集满|蓄满|打散|击散|消散|散去`)
	// 从句开头的「下次 / 随后」是条件（「下次攻击必定…」）；「5秒内的下次受击」的「下次」不是。
	leadCondRe = regexp.MustCompile(`^(?:下次|下一次|随后|之后|然后)`)
	hanRe      = regexp.MustCompile(`[\x{4e00}-\x{9fa5}]`)
	btNoiseRe  = regexp.MustCompile(chanceRe.String() + `|且|并且|并|同时|则|都会|都|会|将|有几率|每次攻击|攻击时|[，,。；;时后有]`)
)

// ParseBuffTriggers 一段 buff 描述里的触发（每句一处；一句里兼有回复与别的效果时拆两处）。
// title 是状态自己的名字（首行重复它时去掉）。
func ParseBuffTriggers(text, title string) []BuffTrigger {
	var out []BuffTrigger
	for _, line := range brSplitRe.Split(text, -1) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		state := ""
		if m := fontNameRe.FindStringSubmatch(line); m != nil {
			state = strings.TrimRight(m[1], "：:") // 「<font>纯阳无极：</font>」冒号在标签里
			line = strings.TrimSpace(line[len(m[0]):])
		}
		clause := strings.TrimSpace(Normalize(line))
		if clause == "" || clause == title || !hanRe.MatchString(clause) { // 没汉字的是占位行
			continue
		}
		// 冒号：「…将目标“震伤”：每次被攻击都会…」冒号前已经有触发的，冒号后是那个状态自己的
		// 描述，不看；「破盾：真气被击散时…」冒号前只是小标题的，只看冒号后。后半句的冷却
		// （「获得“三清真气”：…持续7秒。（调息30秒）」）是这一处的，跟前半句走。
		if i := strings.Index(clause, "："); i >= 0 {
			head, tail := clause[:i], strings.TrimSpace(clause[i+len("："):])
			if hasTrigger(head) {
				clause = head
				if note := tailCooldown(head, tail); note != "" {
					clause += "（" + strings.Trim(note, "（）") + "）"
				}
			} else {
				clause = tail
			}
		}
		for _, sent := range buffSentences(clause) {
			t := BuffTrigger{Chance: 100, Target: TargetSelf, Clause: sent, State: state}
			if t.State == "" {
				if m := quoteNameRe.FindStringSubmatch(sent); m != nil {
					t.State, t.Quoted = m[1], true
				}
			}
			out = append(out, classifyBuffTrigger(t)...)
		}
	}
	return out
}

// classifyBuffTrigger 判一句是什么触发、带什么条件与效果。
func classifyBuffTrigger(t BuffTrigger) []BuffTrigger {
	s := t.Clause
	body := parenRe.ReplaceAllString(s, "")
	parenCD := 0
	if m := cdMSRe.FindStringSubmatch(s); m != nil {
		t.CDMS = cdMS(m)
		if cdMSRe.MatchString(parenText(s)) {
			parenCD = t.CDMS
		}
	}
	if m := cdMinRe.FindStringSubmatch(s); m != nil { // 「调息1分钟」
		t.CDMS = max(t.CDMS, seconds(m, 1)*60)
	}
	switch {
	case bdImmuneRe.MatchString(body):
		t.Why = "免疫 / 不能被控"
	case killRe.MatchString(body):
		t.Why = "击杀触发没做"
	}
	if t.Why != "" {
		return []BuffTrigger{t}
	}
	// 事件：最先出现的触发短语。「攻击被招架时」是出招的人的行（hit + 被招架）。
	at := triggerAt(body)
	if at < 0 {
		if periodicRe.MatchString(body) {
			t.Why = "周期效果（数据里的周期型 buff 管）"
		} else {
			t.Why = "没有触发词（属性 / 被动）"
		}
		return []BuffTrigger{t}
	}
	// 计次：触发短语上紧挨着的「N次」摘掉，后面照常判（条件、效果都过关才开）。
	body, at, t.Count = countGate(body, at)
	t.Event = eventAt(body, at)
	if otherSubjectRe.MatchString(body[:at]) {
		t.Why = "说的是目标（身上状态）的行为，不是载体自己的触发"
		return []BuffTrigger{t}
	}
	t.Cond, t.CondRaw = buffConds(body[:at])
	// 句中的「若自身存在“寂灭”」「处于“天”时」：引号里的状态是自身的条件，不是要挂的——记下名字，
	// 生成器对成 buff:<状态号>；点名了别的状态做效果的（「处于“天”时，招架成功则获得“仁剑”」）
	// 留着。「被身中“香瘴”的目标攻击」说的是对手方，照旧留原文。
	if loc := selfCondRe.FindStringIndex(body); loc != nil {
		name, m := quoteInside(body[loc[0]:loc[1]]), body[loc[0]:loc[1]]
		// 只当单纯的条件：同句里还点着它的（「存在“祖灵庇佑”时…消耗所有“祖灵庇佑”」）是消耗，
		// 后面接着「状态的敌方」的说的是对手方。
		if selfStated(body[:loc[0]], m) && strings.Count(body, "“"+name+"”") == 1 && !strings.HasPrefix(body[loc[1]:], "状态的") {
			if t.CondState = name; t.State == t.CondState {
				t.State, t.Quoted = "", false
			}
		} else {
			t.State, t.Quoted = "", false
			t.CondRaw = joinCond(t.CondRaw, m)
		}
	}
	for _, m := range condMidRe.FindAllString(body, -1) {
		if strings.Contains(t.CondRaw, m) {
			continue
		}
		if c, r := buffConds(m); c != "" || r != "" {
			t.Cond, t.CondRaw = joinCond(t.Cond, c), joinCond(t.CondRaw, r)
		}
	}
	effect := strings.TrimSpace(body[at:])
	if costRe.MatchString(s) { // 括号里的「回复一次扣除一层」也算
		t.Why = "带消耗（扣血 / 耗内力 / 扣层数）没做"
		return []BuffTrigger{t}
	}
	if bdCleanseRe.MatchString(effect) {
		t.Why = "清除 / 解除状态（不是挂状态）"
		return []BuffTrigger{t}
	}
	if delayedRe.MatchString(body) {
		t.Why = "「一段时间里没再…才触发」没做"
		return []BuffTrigger{t}
	}
	// 触发短语带限定的都是条件（只对某一类攻击 / 招）。
	switch t.Event {
	case buffEventBeHit:
		if m := bdBehitRe.FindString(body[at:]); m != "" && !behitPlainRe.MatchString(m) && !dmgTypeRe.MatchString(m) {
			t.CondRaw = joinCond(t.CondRaw, m)
		}
	case buffEventCast:
		if m := castRe.FindString(body[at:]); m != "" && !castPlainRe.MatchString(m) {
			t.CondRaw = joinCond(t.CondRaw, m)
		}
	case buffEventHit:
		// 「攻击被招架时」「攻击未招架的敌人」是机器条件（parried / unparried），不算限定。
		if m := hitRe.FindString(body[at:]); m != "" && !hitPlainRe.MatchString(m) && !parriedRe.MatchString(m) && !unparriedRe.MatchString(m) {
			t.CondRaw = joinCond(t.CondRaw, m)
		}
	}
	// 暴击：我打人时的「暴击」是机器条件；被打 / 招架 / 闪避那头的事件点不带这一位，关着。
	if critRe.MatchString(head(effect, 4)) {
		if t.Event == buffEventHit || t.Event == buffEventBeHit {
			t.Cond = joinCond(t.Cond, "crit")
		} else {
			t.CondRaw = joinCond(t.CondRaw, "暴击")
		}
	}
	if m := dmgTypeRe.FindString(effect[:min(len(effect), 30)]); m != "" {
		// 「被刚伤害攻击时」：打来的那一击的伤害系是机器条件。
		if w := typedDmgRe.FindStringSubmatch(m); w != nil && t.Event == buffEventBeHit {
			t.Cond = joinCond(t.Cond, "dmg:"+strconv.Itoa(bdDamageType[w[1]]))
		} else {
			t.CondRaw = joinCond(t.CondRaw, m)
		}
	}
	// 条件写在触发短语后面的（「被攻击时，如果血量低于40%，…」）：「如果 / 若 / 当」起头的从句。
	var leads []string
	for _, part := range btSepRe.Split(effect, -1) {
		if btLeadRe.MatchString(strings.TrimSpace(part)) {
			leads = append(leads, part)
		}
	}
	if c, r := buffConds(strings.Join(leads, "，")); c != "" || r != "" {
		t.Cond, t.CondRaw = joinCond(t.Cond, c), joinCond(t.CondRaw, r)
	}
	if m := targetCondRe.FindString(effect); m != "" {
		t.CondRaw = joinCond(t.CondRaw, m)
	}
	if counterRe.MatchString(body) {
		t.Why = "计次（「N次后」）没做"
		return []BuffTrigger{t}
	}
	if periodicRe.MatchString(effect) { // 「受击后每秒获得1层」：周期的事由状态带
		t.Why = "周期效果（由状态带）"
		return []BuffTrigger{t}
	}
	if playerOnlyRe.MatchString(s) { // 括号里的「(只对玩家有效)」也算
		t.Cond = joinCond(t.Cond, "player")
	}
	if m := chanceRe.FindStringSubmatch(s); m != nil {
		f, _ := strconv.ParseFloat(m[1], 64)
		t.Chance = int(f + 0.5)
	} else if bdChanceAny.MatchString(body) {
		t.Chance = -1
	}
	if unparriedRe.MatchString(effect) {
		t.Cond = joinCond(t.Cond, "unparried")
	} else if parriedRe.MatchString(effect) {
		t.Cond = joinCond(t.Cond, "parried")
	}
	// 直接回复：没点名状态的才取（点名的状态自带数值）；按倍数、按伤害比例的算不出数；回复只给
	// 载体自己（「恢复攻击者最大气血」没做）。
	residual := effect
	if t.State == "" {
		var m []string
		if m = restoreMPRe.FindStringSubmatch(effect); m != nil {
			t.MP = restoreAmount(m, strings.Contains(m[0], "当前"))
		} else if m = restoreHPRe.FindStringSubmatch(effect); m != nil {
			t.Heal = restoreAmount(m, strings.Contains(m[0], "当前"))
		}
		if m != nil {
			residual = strings.Replace(effect, m[0], "", 1)
			// 这一处回复所在的从句（最后一个分隔符之后）连同匹配本身。
			lead := effect[:strings.Index(effect, m[0])]
			clause := lead[strings.LastIndexAny(lead, "，,；;。")+1:] + m[0]
			switch {
			case ratioRe.MatchString(clause):
				t.Heal, t.MP, t.Why = "", "", "按倍数 / 按伤害比例的回复没做"
			case plainOtherRe.MatchString(clause) && !bdSelfRe.MatchString(clause):
				t.Heal, t.MP, t.Why = "", "", "给对手方回复没做"
			}
			if t.Why != "" {
				return []BuffTrigger{t}
			}
		}
	}
	// 效果给谁：带动词的「给对方」；光杆的「目标 / 敌人」而句里没提自己、也没有回复的。点名了
	// 状态的只看那个状态所在的从句（「为自身添加“穿针”状态，同时为敌方添加“引线”状态」各归各）。
	who := effect
	if t.State != "" {
		who = clauseAround(effect, t.State)
	}
	if onOtherRe.MatchString(who) || (plainOtherRe.MatchString(who) && !bdSelfRe.MatchString(who) && t.Heal == "" && t.MP == "") {
		t.Target = TargetAttacker
	}
	if t.Target == TargetAttacker && t.State == "" && (t.Heal != "" || t.MP != "") {
		t.Target = TargetSelf // 只有回复、回复是给自己的：对象无所谓
	}
	residual = btNoiseRe.ReplaceAllString(residual, "")
	// 剩下的效果里有没有表表达不了的。
	if why := unsupportedWhy(residual, t.State != ""); why != "" {
		other := t
		other.Why, other.Heal, other.MP = why, "", ""
		if t.Heal == "" && t.MP == "" {
			return finalize(other)
		}
		// 兼有的：括号里的冷却跟的是后半句的附加伤害时（内丹术 4 档）不落在回复上；别的两处都跟。
		if why == "附加伤害没做" {
			t.CDMS -= parenCD
		}
		other.CDMS = parenCD
		return append(finalize(t), finalize(other)...) // 后半句同样收口：带条件的照样关着
	}
	if t.Heal != "" && overTimeRe.MatchString(effect) {
		t.Heal = ""
		t.Why = "一段时间里持续回复、没有对应的状态"
	}
	return finalize(t)
}

// finalize 收口：带条件、几率没给数值的关着（原因与别的并写）；没点名状态、也没有直接
// 回复的写明效果定不了。
func finalize(t BuffTrigger) []BuffTrigger {
	t.Cond = strings.ReplaceAll(t.Cond, "，", ",") // joinCond 并机器条件用的是全角逗号，表里只认半角
	if t.CondState != "" {
		t.CondRaw = withoutClause(t.CondRaw, "“"+t.CondState+"”")
	}
	var parts []string
	if t.Why != "" {
		parts = append(parts, t.Why)
	}
	if t.CondRaw != "" {
		parts = append(parts, "带条件："+t.CondRaw)
	}
	if t.Chance < 0 {
		parts = append(parts, "几率没给数值")
	}
	t.Why = strings.Join(parts, "；")
	if t.Why == "" && t.Heal == "" && t.MP == "" && t.State == "" {
		t.Why = effectWhy(t.Clause)
	}
	return []BuffTrigger{t}
}

// countGate 触发短语上紧挨着的计次，摘掉「N次」后的句子、触发短语在它里面的位置与次数：句首
// 触发短语后面跟的（「招架成功15次后」「受到5次攻击后被击倒」），或紧挨在触发短语前面的
// （「7次出招后」，前面只能有它）。不是计次原样返回——别的「N次」由 counterRe 照旧关着。
func countGate(s string, at int) (string, int, int) {
	if at > 0 {
		if !countNumRe.MatchString(s[:at]) {
			return s, at, 0
		}
		return s[at:], 0, countOf(strings.TrimSuffix(s[:at], "次"))
	}
	loc := countGateAfterRe.FindStringSubmatchIndex(s)
	if loc == nil {
		return s, at, 0
	}
	return s[:loc[2]] + s[loc[3]:], at, countOf(s[loc[2]:loc[3]])
}

// selfStated 「存在 / 处于“X”」说的是自身：带着自身 / 自己 / 本人，或前面没有别的主语（句首、
// 「若」「当」起头）。
func selfStated(prefix, m string) bool {
	if strings.HasPrefix(m, "自身") || strings.HasPrefix(m, "自己") || strings.HasPrefix(m, "本人") {
		return true
	}
	return strings.Trim(prefix, "若如果当一旦时后则的，, ") == ""
}

// quoteInside 「…“名字”」里引号中的那一段。
func quoteInside(s string) string {
	i, j := strings.Index(s, "“"), strings.LastIndex(s, "”")
	if i < 0 || j < i {
		return ""
	}
	return s[i+len("“") : j]
}

// withoutClause 原文条件里去掉含 name 的那一段（「若自身存在“X”」已经成了机器条件，不再留原文）。
func withoutClause(raw, name string) string {
	var kept []string
	for _, part := range strings.Split(raw, "，") {
		if !strings.Contains(part, name) {
			kept = append(kept, part)
		}
	}
	return strings.Join(kept, "，")
}

// unsupportedWhy 表达不了的效果：盾、附加 / 反弹 / 直接伤害。点名了状态的，属性 / 控制由那个
// 状态带，只查这几类。
func unsupportedWhy(residual string, named bool) string {
	switch {
	case costRe.MatchString(residual):
		return "带消耗（扣血 / 耗内力）没做"
	case shieldRe.MatchString(residual):
		return "吸收伤害（盾）没做"
	case extraDmgRe.MatchString(residual):
		return "附加伤害没做"
	case counterDmgRe.MatchString(residual):
		return "反弹 / 反击没做"
	case dealDmgRe.MatchString(residual):
		return "直接造成伤害没做"
	case !named && (controlRe.MatchString(residual) || addStateRe.MatchString(residual) || propChangeRe.MatchString(residual)):
		return effectWhy(residual)
	}
	return ""
}

// effectWhy 没点名的状态、也没有直接的数：效果得由一个状态来带。
func effectWhy(effect string) string {
	switch {
	case controlRe.MatchString(effect):
		return "直接控制（没点名的状态可挂）"
	case addStateRe.MatchString(effect) || propChangeRe.MatchString(effect):
		return "挂哪个状态定不了"
	}
	return "效果定不了"
}

// buffConds 触发短语前面（「当内力不足40%时，」「气血低于30%时」）里的机器条件；判不了的
// 留原文。副词（「每每优雅地」）不算条件。
func buffConds(prefix string) (cond, raw string) {
	var conds, raws []string
	for _, part := range btSepRe.Split(prefix, -1) {
		lead := strings.HasSuffix(strings.TrimSpace(part), "则") || leadCondRe.MatchString(strings.TrimSpace(part)) // 「…则」「下次…」：前面是条件
		part = strings.TrimRight(btLeadRe.ReplaceAllString(strings.TrimSpace(part), ""), "时后则地的若如")
		if part == "" || !(lead || condKeyword.MatchString(part)) {
			continue
		}
		if m := hpBelowRe.FindStringSubmatch(part); m != nil {
			conds = append(conds, "hp<"+percentInt(m[1]))
		} else if m := mpBelowRe.FindStringSubmatch(part); m != nil {
			conds = append(conds, "mp<"+percentInt(m[1]))
		} else if m := mpAboveRe.FindStringSubmatch(part); m != nil {
			conds = append(conds, "mp>"+percentInt(m[1]))
		} else {
			raws = append(raws, part)
		}
	}
	return strings.Join(conds, ","), strings.Join(raws, "，")
}

// cdMS 冷却匹配里的秒数（三个组里非空的那个）。
func cdMS(m []string) int {
	for i := 1; i < len(m); i++ {
		if m[i] != "" {
			return seconds(m, i)
		}
	}
	return 0
}

func percentInt(s string) string {
	f, _ := strconv.ParseFloat(s, 64)
	return strconv.Itoa(int(f + 0.5))
}

// restoreAmount 「2%」→ 2%max（匹配里写「当前」的是 2%cur），「4点」→ 4。
func restoreAmount(m []string, current bool) string {
	unit := "%max"
	if current {
		unit = "%cur"
	}
	for i := 1; i < len(m); i += 2 {
		if m[i] != "" {
			if m[i+1] == "点" {
				return m[i]
			}
			return m[i] + unit
		}
	}
	return ""
}

// joinCond 并条件：重复的、已经被已有的那一条盖住的不再加。
func joinCond(cond, more string) string {
	if more == "" {
		return cond
	}
	if cond == "" {
		return more
	}
	for _, part := range strings.Split(cond, "，") {
		if part == more || strings.Contains(more, part) {
			return cond
		}
	}
	if strings.Contains(cond, more) {
		return cond
	}
	return cond + "，" + more
}

func parenText(s string) string {
	var out []string
	for _, m := range parenRe.FindAllStringSubmatch(s, -1) {
		out = append(out, m[1])
	}
	return strings.Join(out, " ")
}

// ---- 分句 ----

type btClause struct {
	text       string
	start, end int
}

// buffSentences 一行按逗号 / 分号分成触发句：带触发短语的从句起一句，它后面到下一句之前
// 的从句都是这一句的；紧挨着下一句的条件从句（「当…时」）归下一句。括号里的逗号不分。
func buffSentences(line string) []string {
	clauses := buffSplitClauses(line)
	n := len(clauses)
	trig := make([]int, n)
	for i, c := range clauses {
		trig[i] = -1
		if !continuationRe.MatchString(c.text) {
			trig[i] = triggerAt(c.text)
		}
	}
	next := make([]int, n)
	last := -1
	for i := n - 1; i >= 0; i-- {
		if trig[i] >= 0 {
			last = i
		}
		next[i] = last
	}
	owner := make([]int, n)
	prev := -1
	for i := 0; i < n; i++ {
		switch {
		case trig[i] >= 0:
			owner[i], prev = i, i
		case next[i] >= 0 && allCond(clauses, trig, i, next[i]):
			owner[i] = next[i]
		case prev >= 0:
			owner[i] = prev
		default:
			owner[i] = -1 // 开头的被动说明（「暴击率提升10%，被攻击时…」）不是条件
		}
	}
	var out []string
	for k := 0; k < n; k++ {
		if trig[k] < 0 {
			continue
		}
		begin, end := k, k
		for i := 0; i < n; i++ {
			if owner[i] == k {
				begin, end = min(begin, i), max(end, i)
			}
		}
		out = append(out, strings.TrimSpace(line[clauses[begin].start:clauses[end].end]))
	}
	if len(out) == 0 {
		return []string{line}
	}
	merged := out[:0]
	for i := 0; i < len(out); i++ {
		tail := out[i][strings.LastIndexAny(out[i], "，,")+1:]
		if i+1 < len(out) && (counterTailRe.MatchString(out[i]) || bareTriggerRe.MatchString(parenRe.ReplaceAllString(tail, ""))) {
			merged = append(merged, out[i]+"，"+out[i+1])
			i++
			continue
		}
		merged = append(merged, out[i])
	}
	return merged
}

// allCond [i, k) 的从句都是条件从句。
func allCond(clauses []btClause, trig []int, i, k int) bool {
	for ; i < k; i++ {
		if trig[i] >= 0 || !condKeyword.MatchString(strings.TrimRight(btLeadRe.ReplaceAllString(clauses[i].text, ""), "时后则地的若如")) {
			return false
		}
	}
	return true
}

// hasTrigger 这段话里有没有触发短语（括号里的不算）。
// clauseAround name 所在的那个从句（按逗号 / 分号 / 句号切）；句里找不到 name 就是整句。
func clauseAround(effect, name string) string {
	for _, part := range btSepRe.Split(effect, -1) {
		if strings.Contains(part, name) {
			return part
		}
	}
	return effect
}

// tailCooldown 冒号后半句里的冷却（「…（调息30秒）」「（该效果每30秒才可触发一次）」）：前半句自己
// 没写冷却时才带；括号里的整段带，没括号的只带那几个字。
func tailCooldown(head, tail string) string {
	if cdMSRe.MatchString(head) {
		return ""
	}
	for _, p := range parenRe.FindAllStringSubmatch(tail, -1) {
		if cdMSRe.MatchString(p[1]) {
			return p[0]
		}
	}
	return cdMSRe.FindString(tail)
}

func hasTrigger(s string) bool { return triggerAt(parenRe.ReplaceAllString(s, "")) >= 0 }

// triggerAt 从句里最先出现的触发短语的位置；没有就 -1。
func triggerAt(s string) int {
	at := -1
	for _, p := range triggerPhrases {
		for _, loc := range p.re.FindAllStringIndex(s, -1) {
			if p.event == buffEventParry && strings.HasSuffix(s[:loc[0]], "被") {
				continue
			}
			if negated(s[:loc[0]]) { // 「无法出招」「无法施展轻功」是效果，不是触发
				continue
			}
			if at < 0 || loc[0] < at {
				at = loc[0]
			}
		}
	}
	return at
}

// head 开头 n 个字。
func head(s string, n int) string {
	r := []rune(s)
	return string(r[:min(n, len(r))])
}

// negated 触发短语前面紧挨着的是「无法 / 不能」（说的是受控，不是触发）。
func negated(prefix string) bool {
	for _, word := range []string{"无法", "不能", "不可", "禁止", "不得"} {
		if strings.HasSuffix(prefix, word) {
			return true
		}
	}
	return false
}

// eventAt 位置 at 上是哪种事件。
func eventAt(s string, at int) string {
	for _, p := range triggerPhrases {
		if loc := p.re.FindStringIndex(s[at:]); loc != nil && loc[0] == 0 {
			return p.event
		}
	}
	return ""
}

// buffSplitClauses 按逗号 / 分号 / 句号分从句（括号里的不算），记在原串里的位置。
func buffSplitClauses(s string) []btClause {
	var out []btClause
	depth, start := 0, 0
	for i, r := range s {
		switch r {
		case '（', '(':
			depth++
		case '）', ')':
			depth = max(depth-1, 0)
		case '，', ',', '；', ';', '。':
			if depth == 0 {
				if text := strings.TrimSpace(s[start:i]); text != "" {
					out = append(out, btClause{text: text, start: start, end: i})
				}
				start = i + len(string(r))
			}
		}
	}
	if text := strings.TrimSpace(s[start:]); text != "" {
		out = append(out, btClause{text: text, start: start, end: len(s)})
	}
	return out
}

package skilldesc

import (
	"reflect"
	"testing"
)

// buffdesc_test.go buff 描述触发句的解析。例句取自客户端 string_buff_desc.idres（2026-12）。

// checkTriggers 逐处比对（Clause 是这一句的原文，单独核，不写进每条期望）。
func checkTriggers(t *testing.T, got []BuffTrigger, want []BuffTrigger, clauses ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("得 %d 处（要 %d）: %+v", len(got), len(want), got)
	}
	for i := range got {
		if got[i].Clause != clauses[i] {
			t.Errorf("第 %d 处的原文:\n 得 %q\n要 %q", i, got[i].Clause, clauses[i])
		}
		got[i].Clause = ""
		if got[i] != want[i] {
			t.Errorf("第 %d 处:\n 得 %+v\n要 %+v", i, got[i], want[i])
		}
	}
}

func TestParseBuffTriggersWudang(t *testing.T) {
	// 上清无极功：点名状态＋血量条件＋冷却；属性行与切内功说明不算触发。
	got := ParseBuffTriggers(
		`<font color="#f9fc00">上清无极功</font><br/><font color="#FF3030">金丹渡劫</font>：气血低于30%时受到攻击，在6秒内快速恢复30%的最大气血值，200秒冷却<br/><font color="#FF3030">上清无极</font>：扶摇步法起跳速度+3<br/>切换运行此内功时，金丹渡劫会进入15秒的回气时间`,
		"上清无极功")
	checkTriggers(t, got, []BuffTrigger{
		{Event: "behit", Chance: 100, Cond: "hp<30", CDMS: 200000, State: "金丹渡劫", Target: "self"},
		{Chance: 100, State: "上清无极", Target: "self", Why: "没有触发词（属性 / 被动）"},
		{Chance: 100, CDMS: 15000, Target: "self", Why: "没有触发词（属性 / 被动）"},
	}, "气血低于30%时受到攻击，在6秒内快速恢复30%的最大气血值，200秒冷却", "扶摇步法起跳速度+3", "切换运行此内功时，金丹渡劫会进入15秒的回气时间")

	// 内丹术 1-3 档：两句互补（内力 40% 整归「高于」），后半句的附加伤害与括号里的冷却关着。
	neidan := `<font color="#f9fc00">内丹术</font><br/>当内力不足40%时,攻击有12%几率恢复2%内力<br/>当内力高于40%时,攻击附加当前内力值2%的伤害（每4秒最多触发一次）`
	checkTriggers(t, ParseBuffTriggers(neidan, "内丹术"), []BuffTrigger{
		{Event: "hit", Chance: 12, Cond: "mp<40", Target: "self", MP: "2%max"},
		{Event: "hit", Chance: 100, Cond: "mp>40", CDMS: 4000, Target: "self", Why: "附加伤害没做"},
	}, "当内力不足40%时,攻击有12%几率恢复2%内力", "当内力高于40%时,攻击附加当前内力值2%的伤害（每4秒最多触发一次）")
	// 内丹术 4 档：一句兼有回复与附加伤害——拆两处，括号里的冷却跟后半句。
	line := "攻击有20%几率恢复2%内力且每次攻击都附加当前内力值4%的伤害（每4秒最多触发一次）"
	checkTriggers(t, ParseBuffTriggers(`<font color="#f9fc00">内丹术</font><br/>`+line, "内丹术"), []BuffTrigger{
		{Event: "hit", Chance: 20, Target: "self", MP: "2%max"},
		{Event: "hit", Chance: 20, CDMS: 4000, Target: "self", Why: "附加伤害没做"},
	}, line, line)

	// 两仪护心功：吸收伤害（盾）没做；破盾后的回复跟在同一句里。
	checkTriggers(t, ParseBuffTriggers(
		`<font color="#f9fc00">两仪护心功</font><br/>被攻击有10%的几率激发自己体内真气,吸收所受100点伤害,真气被击散或自动散去时,有一部分会回复自身内力值`,
		"两仪护心功"), []BuffTrigger{
		{Event: "behit", Chance: 10, Target: "self", Why: "吸收伤害（盾）没做"},
	}, "被攻击有10%的几率激发自己体内真气,吸收所受100点伤害,真气被击散或自动散去时,有一部分会回复自身内力值")

	// 占位行（值＝键名）不是触发。
	if got := ParseBuffTriggers("desc_buf_ng_wd_003_cd_0", ""); got != nil {
		t.Fatalf("占位行应跳过: %+v", got)
	}
}

func TestParseBuffTriggersEvents(t *testing.T) {
	cases := []struct {
		text string
		want []BuffTrigger
	}{
		// 出招：没点名的状态定不了挂哪个。
		{"出招时会聚集真气保护自己，获得1秒的霸体效果。重新聚集真气需27秒调息。",
			[]BuffTrigger{{Event: "cast", Chance: 100, CDMS: 27000, Target: "self", Why: "挂哪个状态定不了"}}},
		// 一行两处：「受到剑击有几率反弹…」是被攻击（反弹没做），「如果招架成功来自“腐骨”目标的攻击，
		// 则每次招架为自身回复…」是招架（对手带着「腐骨」是条件，表表达不了；几率是前一句的）。
		{`受到剑击有几率反弹敌人剩下“腐骨”，如果招架成功来自“腐骨”目标的攻击，则每次招架为自身回复1%自身最大气血值的生命。`,
			[]BuffTrigger{
				{Event: "behit", Chance: -1, Target: "attacker", Why: "反弹 / 反击没做；几率没给数值"},
				{Event: "parry", Chance: 100, CondRaw: "来自“腐骨”目标", Target: "self", Heal: "1%max", Why: "带条件：来自“腐骨”目标"},
			}},
		{"招架成功时回复自身4点内力。", []BuffTrigger{{Event: "parry", Chance: 100, Target: "self", MP: "4"}}},
		{"每每优雅地招架对方攻击，都会恢复自身4点内力", []BuffTrigger{{Event: "parry", Chance: 100, Target: "self", MP: "4"}}},
		{"闪避成功后有30%几率回复自身2%内力", []BuffTrigger{{Event: "dodge", Chance: 30, Target: "self", MP: "2%max"}}},
		// 「攻击被招架时」是出招的人的行：hit＋被招架。
		{"攻击被招架时有20%几率回复自身5点内力", []BuffTrigger{{Event: "hit", Chance: 20, Cond: "parried", Target: "self", MP: "5"}}},
		// 没点名的状态、只提几率：引号里的状态名照记，几率关着。
		{`受任意攻击时，有几率为自己添加持续10秒的“月魄”效果，提升5%招式伤害免，“月魄”状态触发时进入25秒调息。`,
			[]BuffTrigger{{Event: "behit", Chance: -1, CDMS: 25000, State: "月魄", Quoted: true, Target: "self", Why: "几率没给数值"}}},
		// 目标的状态：效果给对手方。
		{"攻击命中时有15%几率使目标陷入“中毒”状态，持续8秒", []BuffTrigger{{Event: "hit", Chance: 15, State: "中毒", Quoted: true, Target: "attacker"}}},
		// 周期、计次、直接控制、带条件。
		{"每秒恢复自身0.5%最大气血值", []BuffTrigger{{Chance: 100, Target: "self", Why: "周期效果（数据里的周期型 buff 管）"}}},
		{"出招3次后下一招伤害提高50%", []BuffTrigger{{Event: "cast", Chance: 100, Count: 3, Target: "self", Why: "挂哪个状态定不了"}}}, // 计次摘掉了，效果还是没有状态可挂
		{"攻击时有10%几率将目标击晕2秒", []BuffTrigger{{Event: "hit", Chance: 10, Target: "attacker", Why: "直接控制（没点名的状态可挂）"}}},
		{"处于“月魄”状态时受到攻击，回复自身5%内力", []BuffTrigger{{Event: "behit", Chance: 100, CondState: "月魄", Target: "self", MP: "5%max"}}}, // 自身的状态是条件：生成器对状态号
		// 「当前内力值的 5%」是当前值的百分比。
		{"被攻击时回复自身当前内力值的5%", []BuffTrigger{{Event: "behit", Chance: 100, Target: "self", MP: "5%cur"}}},
		// 清除状态的句子不是挂状态；「N 秒内不再受击才回复」是延时条件；「每秒回复」不是一次性回复。
		{"使用其他套路招式清除此状态", []BuffTrigger{{Event: "cast", Chance: 100, Target: "self", Why: "清除 / 解除状态（不是挂状态）"}}},
		{"7秒内不再次遭受攻击，则恢复气血最大值的4%，内力最大值的3%", []BuffTrigger{{Event: "behit", Chance: 100, Target: "self", Why: "「一段时间里没再…才触发」没做"}}},
		{"攻击时使目标每秒回复最大血量2%", []BuffTrigger{{Event: "hit", Chance: 100, Target: "self", Why: "周期效果（由状态带）"}}},
		// 被打中带限定（只对某一类攻击）是条件；条件写在触发短语后面的照取；带消耗的关着。
		{"被外功伤害攻击时，回复2000点气血（70秒内只能触发一次）", []BuffTrigger{{Event: "behit", Chance: 100, Cond: "dmg:0", CDMS: 70000, Target: "self", Heal: "2000"}}},
		{"被攻击时，如果血量低于40%，全属性增加200点，持续60秒", []BuffTrigger{{Event: "behit", Chance: 100, Cond: "hp<40", Target: "self", Why: "挂哪个状态定不了"}}},
		{"被攻击时，如果血量低于40%，扣除当前50%的血量，全属性增加200点，持续60秒", []BuffTrigger{{Event: "behit", Chance: 100, Cond: "hp<40", Target: "self", Why: "带消耗（扣血 / 耗内力 / 扣层数）没做"}}},
		{"受到攻击时，有10%的几率恢复自身4%的气血。（每5秒仅生效一次）", []BuffTrigger{{Event: "behit", Chance: 10, CDMS: 5000, Target: "self", Heal: "4%max"}}},
		// 出招带限定（只对某一类招）是条件；「为其添加」「降低目标」是给对手方。
		{"每次使用怒气招式后，招式伤害提升25%，持续10秒（回气时间26秒）", []BuffTrigger{{Event: "cast", Chance: 100, CondRaw: "使用怒气招", CDMS: 26000, Target: "self", Why: "挂哪个状态定不了；带条件：使用怒气招"}}},
		{"招架成功时，有35%概率为其添加一层“拳踢相应”", []BuffTrigger{{Event: "parry", Chance: 35, State: "拳踢相应", Quoted: true, Target: "attacker"}}},
		{"攻击时有19%概率降低目标8%内功防御", []BuffTrigger{{Event: "hit", Chance: 19, Target: "attacker", Why: "挂哪个状态定不了"}}},
		// 击杀触发、周期效果关着；「都有可能」是没给数值的几率；冷却写分钟的也认。
		{"但是受到伤害时受到额外15%伤害，每攻克一名敌对回复2%气血", []BuffTrigger{{Chance: 100, Target: "self", Why: "击杀触发没做"}}}, // 只进审计
		{"自身受击后每秒获得1层护雪寒气", []BuffTrigger{{Event: "behit", Chance: 100, Target: "self", Why: "周期效果（由状态带）"}}},
		{"格挡成功时，大幅度提高内功化解，持续6秒，触发后进入调息1分钟", []BuffTrigger{{Event: "parry", Chance: 100, CDMS: 60000, Target: "self", Why: "挂哪个状态定不了"}}},
		{"拳劲叠满后若被攻击，自身获得“劲气”状态", []BuffTrigger{{Event: "behit", Chance: 100, CondRaw: "拳劲叠满", State: "劲气", Quoted: true, Target: "self", Why: "带条件：拳劲叠满"}}},
		{"每次出招都有可能使真气自由运转，30秒内免除套路间公共冷却限制", []BuffTrigger{{Event: "cast", Chance: -1, Target: "self", Why: "几率没给数值"}}}, // 「都有可能」= 提了几率没给数值
		// 接续从句不起句（太素脉法的「7 秒内不再次遭受攻击，则…」是一句）；「无法施展轻功」是效果不是
		// 触发（碧波心经）；光杆的「招架时」跟后面一句是一处（太阴玄鉴）；说的是目标的行为那句不算
		// 载体的触发（断脉逆心功）；「若自身存在“寂灭”」是条件不是要挂的状态。
		{"叩齿存神，咽津服炁，被攻击时，7秒内不再次遭受攻击，则恢复气血最大值的4%，内力最大值的3%", []BuffTrigger{{Event: "behit", Chance: 100, Target: "self", Why: "「一段时间里没再…才触发」没做"}}},
		{"攻击时，有50%几率造成额外60%+603点柔伤害，使其在3秒内移动速度降低40%并且无法施展轻功，25秒冷却", []BuffTrigger{{Event: "hit", Chance: 50, CDMS: 25000, Target: "attacker", Why: "附加伤害没做"}}},
		{"倒行逆练，招架时，受击恢复自身36点内力(受内功威力加成)，累计8次后进入25秒冷却", []BuffTrigger{{Event: "parry", Chance: 100, CDMS: 25000, Target: "self", Why: "计次（「N次后」）没做"}}},
		{"目标每次运气出招或者施展轻功时都会损失气血，持续30秒，最多叠加4层", []BuffTrigger{{Event: "cast", Chance: 100, Target: "self", Why: "说的是目标（身上状态）的行为，不是载体自己的触发"}}},
		{"招架时若自身存在“寂灭”，则每次招架为自身回复1.3%自身最大气血值的生命", []BuffTrigger{{Event: "parry", Chance: 100, CondState: "寂灭", Target: "self", Heal: "1.3%max"}}},
		{"格挡敌人攻击后，令敌人获得效果“厉鬼欺身”", []BuffTrigger{{Event: "parry", Chance: 100, State: "厉鬼欺身", Quoted: true, Target: "attacker"}}},
		{"下次攻击必定造成目标持续流血", []BuffTrigger{{Event: "hit", Chance: 100, CondRaw: "下次", Target: "attacker", Why: "带条件：下次"}}},
		// 回复只给自己；暴击在 hit 上是机器条件、在被打那头关着；攻击带限定是条件；按倍数 / 伤害比例的
		// 回复、带层数消耗的关着；「只对玩家」是机器条件。
		{"受到攻击时将恢复攻击者最大气血1%的内力和气血", []BuffTrigger{{Event: "behit", Chance: 100, Target: "self", Why: "给对手方回复没做"}}},
		{"持续期间每次攻击敌人，都会恢复1%气血", []BuffTrigger{{Event: "hit", Chance: 100, Target: "self", Heal: "1%max"}}},
		{"暴击时吸取自身武器伤害75%的气血，持续12秒", []BuffTrigger{{Event: "hit", Chance: 100, Cond: "crit", Target: "self", Why: "效果定不了"}}},
		{"受到暴击时，回复自身0.5%气血", []BuffTrigger{{Event: "behit", Chance: 100, Cond: "crit", Target: "self", Heal: "0.5%max"}}},
		{"攻击8米内的玩家时，自身获得“剑气”状态", []BuffTrigger{{Event: "hit", Chance: 100, CondRaw: "攻击8米内的玩家时", State: "剑气", Quoted: true, Target: "self", Why: "带条件：攻击8米内的玩家时"}}},
		{"被攻击时回复受到的伤害值50%的内力", []BuffTrigger{{Event: "behit", Chance: 100, Target: "self", Why: "按倍数 / 按伤害比例的回复没做"}}},
		{"被攻击则回复350点气血（受自身恶行值加成，最多回复1000点，回复一次扣除一层“修罗”）", []BuffTrigger{{Event: "behit", Chance: 100, Target: "self", Why: "带消耗（扣血 / 耗内力 / 扣层数）没做"}}},
		{"攻击造成额外100点阴伤害并回复自身50点气血(只对玩家有效)", []BuffTrigger{
			{Event: "hit", Chance: 100, Cond: "player", Target: "self", Heal: "50"},
			{Event: "hit", Chance: 100, Cond: "player", Target: "self", Why: "附加伤害没做"},
		}},
		{"攻击身中“系风碟血”目标时，吸取气血", []BuffTrigger{{Event: "hit", Chance: 100, CondRaw: "身中“系风碟血”", Target: "attacker", Why: "带条件：身中“系风碟血”"}}},
		{"5秒内的下次受击可回复145点气血或反弹145点阴伤害（回气时间25秒）", []BuffTrigger{
			{Event: "behit", Chance: 100, CDMS: 25000, Target: "self", Heal: "145"},
			{Event: "behit", Chance: 100, CDMS: 25000, Target: "self", Why: "反弹 / 反击没做"},
		}},
		// 冒号后半句是那个状态自己的描述：不看，但括号里的冷却带上来（明教 怒火攻心 / 一气化三清）。
		{"受到攻击时自身有一定几率获得“怒火攻心”：5秒内产生10点怒气（该效果每30秒才可触发一次）", []BuffTrigger{{Event: "behit", Chance: -1, CDMS: 30000, State: "怒火攻心", Quoted: true, Target: "self", Why: "几率没给数值"}}},
		{"攻击时，有15%几率获得一股“三清真气”：命中大幅提升，免疫缴械、封招，持续7秒。（调息30秒）", []BuffTrigger{{Event: "hit", Chance: 15, CDMS: 30000, State: "三清真气", Quoted: true, Target: "self"}}},
		// 接续从句（「并…」）不起句：回复与附加伤害是同一句里的两处。
		{"攻击时回复10点气血，并附加20点伤害", []BuffTrigger{
			{Event: "hit", Chance: 100, Target: "self", Heal: "10"},
			{Event: "hit", Chance: 100, Target: "self", Why: "附加伤害没做"},
		}},
		// 「使敌方获得」「为敌方添加」是给对手方的（「敌方」与「敌人」同列）。
		{"格挡成功使敌方获得一层“天地为家”状态，每层减速10%，持续5秒最多叠加3层", []BuffTrigger{{Event: "parry", Chance: 100, State: "天地为家", Quoted: true, Target: "attacker"}}},
		{"格挡成功时为敌方添加一层\"天命昭昭\"状态", []BuffTrigger{{Event: "parry", Chance: 100, State: "天命昭昭", Quoted: true, Target: "attacker"}}},
		// 一句里两个状态各归各：对象只看点名的那一个所在的从句（这里取第一个「穿针」，给自己）。
		{"格挡成功，为自身添加“穿针”状态，同时为敌方添加“引线”状态", []BuffTrigger{{Event: "parry", Chance: 100, State: "穿针", Quoted: true, Target: "self"}}},
		// 打来的那一击的伤害系是机器条件（dmg:0 外功 / 1 刚 / 2 柔 / 3 阴 / 4 阳）。
		{"被刚伤害攻击时，回复1000点气血（90秒内只能触发一次）", []BuffTrigger{{Event: "behit", Chance: 100, Cond: "dmg:1", CDMS: 90000, Target: "self", Heal: "1000"}}},
		{"被柔伤害攻击时，回复200点内力（70秒内只能触发一次）", []BuffTrigger{{Event: "behit", Chance: 100, Cond: "dmg:2", CDMS: 70000, Target: "self", MP: "200"}}},
		{"被阳伤害攻击时，回复100点气血（80秒内只能触发一次）", []BuffTrigger{{Event: "behit", Chance: 100, Cond: "dmg:4", CDMS: 80000, Target: "self", Heal: "100"}}},
		// 计次只认触发短语上紧挨着的「N次」：次数在后的、在前的、汉字数字的都认；时间窗里的、
		// 接下来几次的、按次数进冷却的都不是计次。
		{"招架成功6次，为自身添加“引火”", []BuffTrigger{{Event: "parry", Chance: 100, Count: 6, State: "引火", Quoted: true, Target: "self"}}},
		{"招架成功三次后，给攻击者添加“易绾”状态", []BuffTrigger{{Event: "parry", Chance: 100, Count: 3, State: "易绾", Quoted: true, Target: "attacker"}}},
		{"7次出招后，则进入“大轮明王”身状态（回气时间24秒）", []BuffTrigger{{Event: "cast", Chance: 100, Count: 7, CDMS: 24000, State: "大轮明王", Quoted: true, Target: "self"}}},
		{"下3次回复受到伤害50%的气血", []BuffTrigger{{Event: "behit", Chance: 100, Target: "self", Why: "计次（「N次后」）没做"}}},
		{"攻击时，每击吸取100点气血(受内功威力加成)，累计6次后进入25秒冷却", []BuffTrigger{{Event: "hit", Chance: 100, CDMS: 25000, Target: "self", Why: "计次（「N次后」）没做"}}},
		{"15秒内格挡身攻击15次则为自身添加“笑胜星华”状态", []BuffTrigger{{Event: "parry", Chance: 100, State: "笑胜星华", Quoted: true, Target: "self", Why: "计次（「N次后」）没做"}}},
		// 自身的状态是条件；「被身中“香瘴”的目标攻击」说的是对手方，照旧留原文。
		{"自身处于“天”时，招架成功则获得“仁剑”", []BuffTrigger{{Event: "parry", Chance: 100, CondState: "天", State: "仁剑", Quoted: true, Target: "self"}}},
		{"被身中“香瘴”的目标攻击时，回复50点气血", []BuffTrigger{{Event: "behit", Chance: 100, CondRaw: "身中“香瘴”", Target: "self", Heal: "50", Why: "带条件：身中“香瘴”"}}},
		// 同句里还点着它的（要消耗掉）、「处于“X”状态的敌方」（说的是对手方）都不当自身的条件。
		{"存在“祖灵庇佑”时自身气血低于20%被攻击时则消耗所有“祖灵庇佑”恢复50%最大气血", []BuffTrigger{{Event: "behit", Chance: 100, Cond: "hp<20", CondRaw: "存在“祖灵庇佑”", Target: "self", Heal: "50%max", Why: "带条件：存在“祖灵庇佑”"}}},
		{"处于“沧海”状态的敌方被攻击时，均能为攻击者回复少许内力", []BuffTrigger{{Event: "behit", Chance: 100, CondRaw: "处于“沧海”状态的敌方", Target: "attacker", Why: "带条件：处于“沧海”状态的敌方"}}},
	}
	for _, tc := range cases {
		got := ParseBuffTriggers(tc.text, "")
		for i := range got {
			got[i].Clause = "" // 原文在 TestParseBuffTriggersWudang 里核
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s:\n 得 %+v\n要 %+v", tc.text, got, tc.want)
		}
	}
}

// 标题行去掉：首行只是状态自己的名字。
func TestParseBuffTriggersTitle(t *testing.T) {
	got := ParseBuffTriggers(`<font color="#f9fc00">内丹术</font><br/>攻击有12%几率恢复2%内力`, "内丹术")
	if len(got) != 1 || got[0].Clause != "攻击有12%几率恢复2%内力" {
		t.Fatalf("标题行应去掉: %+v", got)
	}
}

// 几率的小数取整；冷却写中文数字也认；血量条件配直接回血。
func TestParseBuffTriggersNumbers(t *testing.T) {
	got := ParseBuffTriggers("被攻击有7.5%的几率回复10点内力，十五秒冷却", "")
	if len(got) != 1 || got[0].Chance != 8 || got[0].MP != "10" || got[0].CDMS != 15000 {
		t.Fatalf("得 %+v", got)
	}
	if got := ParseBuffTriggers("气血低于50%时被攻击，回复自身10%最大气血", ""); len(got) != 1 || got[0].Cond != "hp<50" || got[0].Heal != "10%max" {
		t.Fatalf("得 %+v", got)
	}
}

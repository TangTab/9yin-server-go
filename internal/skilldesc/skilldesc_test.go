package skilldesc

import (
	"reflect"
	"strings"
	"testing"
)

// 词表取种类表的首期口径（真实表在 testdata/ini/Skill/ControlKind.xml）。
var testVocab = Vocab{
	"stun":        {"击晕", "眩晕", "晕眩", "昏迷", "点穴", "冰冻", "冻结", "魅惑", "失去行动", "全身麻痹", "周身麻痹", "无法移动和出招"},
	"root":        {"定身", "定住", "束缚", "无法移动", "不能移动"},
	"silence":     {"封招", "沉默", "无法出招", "不能出招"},
	"banqinggong": {"禁轻功", "无法使用轻功"},
	"noparry":     {"不可招架", "无法招架", "不能招架"},
	"disarm":      {"缴械", "无法攻击", "无法使用武器攻击"},
	"push":        {"击退", "震退"},
	"launch":      {"击飞", "震飞", "挑飞"},
	"pull":        {"拉近", "拉至", "拉到", "拉扯", "拉拽", "拖拽", "拽至", "拖至", "牵引"},
	"knockdown":   {"击倒", "摔倒", "震倒", "踹倒", "抡倒"},
}

func mustMatcher(t *testing.T) *Matcher {
	t.Helper()
	m, err := NewMatcher(testVocab)
	if err != nil {
		t.Fatalf("NewMatcher: %v", err)
	}
	return m
}

// enabled 一段描述里该当生效的效果（只留 Why 为空的）。
func enabled(t *testing.T, text string) []Effect {
	t.Helper()
	var got []Effect
	for _, e := range mustMatcher(t).Parse(text) {
		if e.Why == "" {
			got = append(got, e)
		}
	}
	return got
}

// one 一段描述里恰有一处该当生效的效果，逐项比对字段。
func one(t *testing.T, text string, want Effect) {
	t.Helper()
	got := enabled(t, text)
	if len(got) != 1 {
		t.Fatalf("Parse(%q) 可生效 = %+v, want 一处 %+v", text, got, want)
	}
	g := got[0]
	if want.Chance == 0 {
		want.Chance = 100
	}
	if g.Kind != want.Kind || g.DurMS != want.DurMS || g.Brief != want.Brief || g.Chance != want.Chance ||
		g.Target != want.Target || g.Beat != want.Beat || g.State != want.State || g.Dist != want.Dist ||
		g.DelayMS != want.DelayMS || g.Unparried != want.Unparried || g.IgnoreParry != want.IgnoreParry {
		t.Fatalf("Parse(%q) = %+v, want %+v", text, g, want)
	}
}

// allEnabled 这段描述里的效果全部该当生效，种类依次是 kinds。
//
// 2026-12-14 订正：原先数的是解析出来的全部效果、没看判语——被判成条件 / 反制的也算在里面，
// 断言形同虚设（变异「时间状语不以『时』收尾也算条件」就是这样存活的）。
func allEnabled(t *testing.T, text string, kinds ...string) {
	t.Helper()
	var got []string
	for _, e := range enabled(t, text) {
		got = append(got, e.Kind)
	}
	if strings.Join(got, ",") != strings.Join(kinds, ",") {
		t.Fatalf("Parse(%q) = %v, want 全部可生效且种类依次为 %v", text, got, kinds)
	}
}

// whyed 这段描述里的效果都不生效，判语依次是「种类/原因」（条件原文截到冒号前）。
func whyed(t *testing.T, text string, want ...string) {
	t.Helper()
	var got []string
	for _, e := range mustMatcher(t).Parse(text) {
		reason := e.Why
		if i := strings.IndexByte(reason, ':'); i >= 0 {
			reason = reason[:i]
		}
		got = append(got, e.Kind+"/"+reason)
	}
	if len(want) == 0 {
		// 只断言没有可生效的：判语本身不限。
		for _, g := range got {
			if strings.HasSuffix(g, "/") {
				t.Fatalf("Parse(%q) 不该有可生效的效果，得到 %v", text, got)
			}
		}
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Parse(%q) 判语 = %v, want %v", text, got, want)
	}
}

func TestNormalizeStripsMarkup(t *testing.T) {
	raw := "飞燕穿柳，对前方敌人造成{@0:伤害包}；<br>同时消耗自身1层<font color=\"#FFAE00\">“邪气”</font>状态：使敌人定身2秒。<br/>完。"
	want := "飞燕穿柳，对前方敌人造成伤害包；\n同时消耗自身1层“邪气”状态：使敌人定身2秒。\n完。"
	if got := Normalize(raw); got != want {
		t.Fatalf("Normalize = %q, want %q", got, want)
	}
}

// 用例里的句子都取自真实招式描述（string_skill_desc.idres）。
func TestHitEffectsAreRecognized(t *testing.T) {
	one(t, "使其定身2秒、祛除自身移动限制", Effect{Kind: "root", DurMS: 2000, Target: TargetVictim})
	one(t, "并给敌人添加“泽”：减速、禁轻功，持续8秒", Effect{Kind: "banqinggong", DurMS: 8000, Target: TargetVictim, State: "泽"})
	one(t, "使其“失势”：5秒内无法招架", Effect{Kind: "noparry", DurMS: 5000, Target: TargetVictim, State: "失势"})
	one(t, "对当前目标施加20秒“困龙”状态：昏迷", Effect{Kind: "stun", DurMS: 20000, Target: TargetVictim, State: "困龙"})
	one(t, "最后一击命中则给目标添加3秒的“昏迷”状态", Effect{Kind: "stun", DurMS: 3000, Target: TargetVictim, State: "昏迷", Beat: BeatLast})
	one(t, "并昏迷3秒（只能生效5次）", Effect{Kind: "stun", DurMS: 3000, Target: TargetVictim})
	one(t, "并使其周身麻痹（失去行动和反抗能力3秒）", Effect{Kind: "stun", DurMS: 3000, Target: TargetVictim})
	one(t, "并造成3秒眩晕", Effect{Kind: "stun", DurMS: 3000, Target: TargetVictim})
	one(t, "命中未招架的敌人使其昏迷4秒", Effect{Kind: "stun", DurMS: 4000, Target: TargetVictim, Unparried: true})
	one(t, "巨大的冲力会短暂击晕其2秒", Effect{Kind: "stun", DurMS: 2000, Target: TargetVictim})
	one(t, "中第一击则昏迷", Effect{Kind: "stun", Target: TargetVictim, Beat: "1"})
	one(t, "有30%的几率击晕目标2秒", Effect{Kind: "stun", DurMS: 2000, Chance: 30, Target: TargetVictim})
	one(t, "对目标造成203点伤害,有15%几率击倒目标", Effect{Kind: "knockdown", Chance: 15, Target: TargetVictim})
	one(t, "将周围敌人击倒", Effect{Kind: "knockdown", Target: TargetVictim})
	one(t, "同时击倒未招架敌人", Effect{Kind: "knockdown", Target: TargetVictim, Unparried: true})
	one(t, "2秒后击倒周边3米范围内的敌人", Effect{Kind: "knockdown", Target: TargetVictim, DelayMS: 2000})
	one(t, "最后一击可打坏其武器使其缴械3秒", Effect{Kind: "disarm", DurMS: 3000, Target: TargetVictim, Beat: BeatLast})
	one(t, "招式每击都附加禁轻功效果", Effect{Kind: "banqinggong", Target: TargetVictim, Beat: BeatAll})
	one(t, "并给未及招架的敌人添加“溃败”状态：禁轻功3秒", Effect{Kind: "banqinggong", DurMS: 3000, Target: TargetVictim, State: "溃败", Unparried: true})
	one(t, "可击退目标4米", Effect{Kind: "push", Target: TargetVictim, Dist: 4})
	one(t, "击飞周围3米范围内的所有敌人并给其添加“易伤”效果（持续10秒）", Effect{Kind: "launch", Target: TargetVictim})
	one(t, "持续向自身方向击飞", Effect{Kind: "launch", Target: TargetVictim})
	one(t, "将无视招架击飞目标", Effect{Kind: "launch", Target: TargetVictim, IgnoreParry: true})
	one(t, "将攻击者封招3秒", Effect{Kind: "silence", DurMS: 3000, Target: TargetAttacker})
	one(t, "强大的冲击力令自己周围的敌方单位眩晕", Effect{Kind: "stun", Target: TargetVictim})
	one(t, "无法移动和出招", Effect{Kind: "stun", Target: TargetVictim})
	one(t, "招式第3击撞退并击晕未招架的敌人", Effect{Kind: "stun", Target: TargetVictim, Beat: "3", Unparried: true})
	one(t, "若目标未招架则击晕2秒", Effect{Kind: "stun", DurMS: 2000, Target: TargetVictim, Unparried: true})
	one(t, "若目标未格挡定身10秒", Effect{Kind: "root", DurMS: 10000, Target: TargetVictim, Unparried: true})
	one(t, "目标未招架时将其击飞", Effect{Kind: "launch", Target: TargetVictim, Unparried: true})
	one(t, "命中未招架敌人时将打断其技能并击飞", Effect{Kind: "launch", Target: TargetVictim, Unparried: true})
	allEnabled(t, "同时击倒敌人并使其昏迷", "knockdown", "stun")
	one(t, "使其暂时定身", Effect{Kind: "root", Target: TargetVictim})
	one(t, "且定身数秒", Effect{Kind: "root", Brief: true, Target: TargetVictim})
	one(t, "命中对目标添加禁轻功效果", Effect{Kind: "banqinggong", Target: TargetVictim})
	one(t, "招式对自己使用还可击飞周边敌人", Effect{Kind: "launch", Target: TargetVictim})
	one(t, "启动格挡状态，震飞周围半径5米内的所有目标，并获得10秒的格挡状态，受到攻击时免疫伤害，并反弹30%伤害给攻击者。",
		Effect{Kind: "launch", Target: TargetVictim})
	one(t, "对周围5米范围内的敌人造成伤害包并无视招架击飞", Effect{Kind: "launch", Target: TargetVictim, IgnoreParry: true})
	one(t, "每击可短暂昏迷未招架敌人", Effect{Kind: "stun", Brief: true, Target: TargetVictim, Beat: BeatAll, Unparried: true})
	one(t, "并且有40%几率能令目标昏迷3s", Effect{Kind: "stun", DurMS: 3000, Chance: 40, Target: TargetVictim})
	one(t, "震伤周围目标造成伤害包使之3秒内缴械", Effect{Kind: "disarm", DurMS: 3000, Target: TargetVictim})
	one(t, "招式最后一击将直接击晕未招架目标（3秒）", Effect{Kind: "stun", DurMS: 3000, Target: TargetVictim, Beat: BeatLast, Unparried: true})
	one(t, "70%几率使目标缴械5秒（拳）", Effect{Kind: "disarm", DurMS: 5000, Chance: 70, Target: TargetVictim})
	one(t, "并对其添加“弃甲投戈”状态：缴械，持续3秒。同时获得“震北”效果：伤害提高",
		Effect{Kind: "disarm", DurMS: 3000, Target: TargetVictim, State: "弃甲投戈"})
	one(t, "地面追风：刀势似风，磕击震飞前方敌人造成伤害包，当目标处于“震伤”时会受到额外阳性伤害。",
		Effect{Kind: "launch", Target: TargetVictim})
	one(t, "专挑足筋以击落空中目标造成伤害包，并使其下身暂时麻痹：降低移动速度，且无法使用轻功",
		Effect{Kind: "banqinggong", Target: TargetVictim})
}

// 一句里并列的几处控制各算一处，共用时长与拍。
func TestParallelEffectsShareDuration(t *testing.T) {
	got := enabled(t, "招式每击都使其昏迷且无法招架1.5秒")
	if len(got) != 2 {
		t.Fatalf("应解析出 昏迷 与 无法招架 两处，得到 %+v", got)
	}
	for _, e := range got {
		if e.DurMS != 1500 || e.Beat != BeatAll || e.Target != TargetVictim {
			t.Fatalf("并列的效果应共用 1.5 秒与每击，得到 %+v", got)
		}
	}
	if got[0].Kind != "stun" || got[1].Kind != "noparry" {
		t.Fatalf("种类顺序 = %s, %s; want stun, noparry", got[0].Kind, got[1].Kind)
	}
}

// 拍：本分句自己点明的优先于整句里的「每击」。
func TestBeatIsClauseLocal(t *testing.T) {
	effects := enabled(t, "招式每击造成伤害，最后一击可击飞目标")
	if len(effects) != 1 || effects[0].Beat != BeatLast {
		t.Fatalf("最后一击那处的拍应为 last，得到 %+v", effects)
	}
}

func TestNonEffectsAreRejected(t *testing.T) {
	whyed(t, "自身无法被击飞", "launch/immune")
	whyed(t, "自身无法被击飞、击退、击倒", "launch/immune", "push/immune", "knockdown/immune")
	whyed(t, "“翔天”状态每层可抵挡一次击飞击倒击退状态", "launch/immune", "knockdown/immune", "push/immune")
	whyed(t, "坤为地：免疫一次击飞、击倒或击退，免疫后清除该效果", "launch/immune", "knockdown/immune", "push/immune")
	whyed(t, "自身获得“惊天势”状态：本套路出招过程中免疫昏迷", "stun/immune")
	whyed(t, "施展招式过程中无法移动并处于黄霸体状态", "root/self")
	whyed(t, "招架成功时：有30%几率击退自身同时为攻击者添加“蝶舞”状态", "push/self")
	whyed(t, "给目标添加状态：使用轻功则眩晕5秒", "stun/reactive")
	whyed(t, "并给其添加“挑衅”状态：5秒内被攻击则定身3秒", "root/reactive")
	whyed(t, "状态结束后定身2秒", "root/reactive")
	whyed(t, "走出范围受到伤害并眩晕", "stun/reactive")
	whyed(t, "QTE失败则造成击飞", "launch/reactive")
	whyed(t, "期间被招式【鲟潜深潭】击中会被击倒", "knockdown/reactive")
	whyed(t, "选择1/2/3名玩家,使其带有冰buff,结束后对周围造成伤害并定身", "root/reactive")
	whyed(t, "使招式【空穴来风】附加特殊击飞效果", "launch/modifier")
	whyed(t, "使旋风移动速度提升并使【旋风扫叶】定身效果延长2秒", "root/modifier")
	whyed(t, "击退敌方效果变更为拉近敌方", "push/modifier", "pull/modifier")
	whyed(t, "江湖中流传的点穴绝招", "stun/modifier")
	whyed(t, "击飞状态恢复正常", "launch/modifier")
	whyed(t, "封招效果12秒内无法再次触发", "silence/modifier")
	whyed(t, "招式可击飞倒地敌人", "launch/cond")
	whyed(t, "击飞状态中施展", "launch/modifier")
	whyed(t, "当目标无法招架时将受到额外伤害", "noparry/cond")
	whyed(t, "若成功破除敌人防御使其5秒内无法招架", "noparry/cond")
	whyed(t, "击破敌人招架时：定身3秒", "root/cond")
	whyed(t, "击破敌人招架时，给其添加“麒麟步”状态：封招、禁轻功，持续4秒", "silence/cond", "banqinggong/cond")
	whyed(t, "自身存在“天”时：出招过程为黄霸体状态，并使招式附加昏迷效果（昏迷持续2秒）", "stun/cond")
	whyed(t, "被银针探穴的目标定身1秒", "root/cond")
	whyed(t, "命中身中“天魔印”的目标将会使其眩晕3秒", "stun/cond")
	whyed(t, "招式可持续击飞存在“雨打梨花”状态的敌人", "launch/cond")
	whyed(t, "击飞所有被点穴住的敌人")
	whyed(t, "且有一定几率击晕目标", "stun/chance")
	whyed(t, "清除当前的缴械", "disarm/cleanse")
	whyed(t, "结法界虚空菩萨印：移除周围40米范围内小队队友所受的定身、禁轻功效果", "root/cleanse", "banqinggong/cleanse")
	whyed(t, "对目标造成50点伤害,每连击点昏迷1秒", "stun/scaled")
	whyed(t, "被击退的敌人会被禁轻功5秒", "push/note", "banqinggong/reactive")
	whyed(t, "玩家如果使用轻功会被击倒", "knockdown/reactive")
	whyed(t, "出招过程中被打断可击退大招施放的目标", "push/reactive")
	whyed(t, "叠加三层后再次使用招式可将目标击退", "push/reactive")
	whyed(t, "破除敌人招架时使其3秒内无法使用轻功", "banqinggong/cond")
	whyed(t, "招式起手时可震飞周围2米内未招架敌方", "launch/cond")
	whyed(t, "准备时目标反向击退", "push/cond")
	whyed(t, "至10层玩家眩晕3秒", "stun/cond")
	whyed(t, "阵法开启时敌方未格挡目标击倒", "knockdown/cond")
	whyed(t, "若目标存在“采薇”时，阵法开启时敌方未格挡目标击倒，阵法存在8秒。", "knockdown/cond")
	// 时间状语与本分句隔着逗号（2026-12-14 订正：clauseBefore 原先恒取到空串，这条规则没生效过，
	// 「破防成功时，使目标定身」的条件被逗号切丢）。
	whyed(t, "阵法开启时，敌方未格挡目标击倒", "knockdown/cond")
	whyed(t, "对前方敌人造成伤害包；破防成功时，使目标定身", "root/cond")
	whyed(t, "破防成功时，变为击倒目标", "knockdown/cond")
	// 控制词就是本分句的头一个字（本分句在它之前是空的），前一个逗号分句照样是它的时间状语。
	whyed(t, "蛛网状态叠加20层时，定身昏迷被蛛网包裹，无视大部分免疫", "root/cond", "stun/cond")
	// 时 在句中的（招式自己的形容）不是条件；冒号前头是状态名，状语从冒号后算。
	allEnabled(t, "施展招式时将掷出一团火焰，击晕周围敌人", "stun")
	allEnabled(t, "招式施展时可自由移动，每击可击倒未招架的敌人", "knockdown")
	whyed(t, "给自身添加“无明”状态：自身闪避敌人招式时，可以使其被反震倒地，状态持续8秒", "knockdown/cond")
	// 逗号前面不是时间状语的不算条件；隔的是句号 / 分号的更不算（那头是上一句）。
	allEnabled(t, "挥刀轰击地面，震倒周围敌人，并造成伤害包", "knockdown")
	allEnabled(t, "飞脚踹倒目标，借势举刀洞穿目标身体，对其造成伤害包", "knockdown")
	allEnabled(t, "横挥刀背，抡倒身前的敌人，并造成伤害包", "knockdown")
	allEnabled(t, "对敌人造成伤害。使目标定身3秒", "root")
	allEnabled(t, "对敌人造成伤害；使目标定身3秒", "root")
	whyed(t, "血月状态下招式最后一击将击飞所有未招架敌方", "launch/cond")
	whyed(t, "招式可持续击倒已被本套路定身的未招架目标", "knockdown/", "root/cond")
	whyed(t, "添加点穴buff：如果对手使用架招", "stun/cond")
	allEnabled(t, "给目标添加点穴buff", "stun")
	allEnabled(t, "招式命中敌人（无视招架）添加“寒来暑往”状态：定身、封招3秒", "root", "silence")
	whyed(t, "“三阳”：6秒内可抵挡1次击飞、击退、击倒", "launch/immune", "push/immune", "knockdown/immune")
	whyed(t, "被击退击倒击飞时获得2层“金蝉脱壳”状态", "push/note", "knockdown/note", "launch/note")
	whyed(t, "时间结束击倒周围5米内目标", "knockdown/cond")
	whyed(t, "被定入骨针玩家定身昏迷10秒", "root/cond", "stun/cond")
	whyed(t, "蓄力时间全场禁轻功", "banqinggong/cond")
	whyed(t, "暴击多次目标昏迷", "stun/cond")
	whyed(t, "成功击破敌人招架使敌人3秒内无法使用轻功", "banqinggong/cond")
}

func TestMergesDuplicateMentions(t *testing.T) {
	effects := mustMatcher(t).Parse("并昏迷3秒（昏迷持续5秒）")
	if len(effects) != 1 || effects[0].DurMS != 3000 {
		t.Fatalf("重复提及应并成一处并取在先的 3 秒，得到 %+v", effects)
	}
}

func TestLongestWordWins(t *testing.T) {
	// 「无法使用武器攻击」是缴械；短一级的「无法攻击」不能抢先。
	effects := mustMatcher(t).Parse("使其3秒内无法使用武器攻击")
	if len(effects) != 1 || effects[0].Kind != "disarm" {
		t.Fatalf("应识别为 disarm 一处，得到 %+v", effects)
	}
}

func TestChineseDuration(t *testing.T) {
	one(t, "令敌人定身三秒", Effect{Kind: "root", DurMS: 3000, Target: TargetVictim})
	one(t, "令敌人定身十五秒", Effect{Kind: "root", DurMS: 15000, Target: TargetVictim})
}

func TestVocabConflictRejected(t *testing.T) {
	if _, err := NewMatcher(Vocab{"a": {"击晕"}, "b": {"击晕"}}); err == nil {
		t.Fatal("同一个词属于两个种类应报错")
	}
	if _, err := NewMatcher(Vocab{}); err == nil {
		t.Fatal("空词表应报错")
	}
}

// 拉近按种类表的词表解析；「未招架」「最后一击」与别的种类同一套判语；自己飞过去的不算
// 目标受控。
func TestPull(t *testing.T) {
	one(t, "将目标拉至身边", Effect{Kind: "pull", Target: TargetVictim})
	one(t, "拉拽前方一个目标至身前", Effect{Kind: "pull", Target: TargetVictim})
	one(t, "招式最后一击可将未招架目标拉近身边", Effect{Kind: "pull", Target: TargetVictim, Unparried: true, Beat: BeatLast})
	one(t, "并将周围10米都所有未格挡目标牵引至周围5米区域内", Effect{Kind: "pull", Target: TargetVictim, Unparried: true, Dist: 5})
	allEnabled(t, "可将未招架目标拉近身边并击倒", "pull", "knockdown")
	// 自己飞过去的不算目标受控。（「拉扯影响范围20米」这种只说作用范围的解析器分不出来，
	// 产物行是开着的，由 HitEffect_Override.xml 关——skill_clone034_yhc_ywx09。）
	for _, e := range mustMatcher(t).Parse("并将自己牵引至其身边，顺势造成伤害") {
		if e.Kind == "pull" && e.Target == TargetVictim {
			t.Errorf("自己牵引到自己身边不该算作用到目标的拉近: %+v", e)
		}
	}
}

// 描述里的米：击退目标3米、击飞30米、牵引至周围5米区域内是距离；「垂直向上击飞周围8米
// 的玩家」「拉扯影响范围20米」「周围3米范围内」是作用范围，不当距离。真实描述里最多的
// 两种作用范围写法（各几千处）也在这里：「前方5米区域内」「身前5米内」。
func TestMetersOf(t *testing.T) {
	for text, want := range map[string]float64{
		"目标3米": 3, "所有目标8米": 8, "至周围5米区域内": 5,
		"周围8米的玩家": 0, "影响范围20米": 0, "周围3米范围内的所有目标": 0, "周围15米未招架目标": 0, "身边": 0,
		"前方5米范围内敌人": 0, "身前5米内未招架": 0, "对身前5米敌人": 5,
	} {
		if got := metersOf(text); got != want {
			t.Errorf("metersOf(%q) = %v, want %v", text, got, want)
		}
	}
	one(t, "招式可击退目标5米", Effect{Kind: "push", Target: TargetVictim, Dist: 5})
	one(t, "垂直向上击飞周围8米的玩家", Effect{Kind: "launch", Target: TargetVictim})
	one(t, "若玩家未招架则向上击飞30米", Effect{Kind: "launch", Target: TargetVictim, Dist: 30, Unparried: true})
}

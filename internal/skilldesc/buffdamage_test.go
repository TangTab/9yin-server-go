package skilldesc

import "testing"

// buffdamage_test.go DamageAction：例句取自产物里关着的「附加 / 直接伤害」行（2026-12）。
func TestDamageAction(t *testing.T) {
	ds := func(kind int, points, percent string) DamageSpec {
		return DamageSpec{Type: kind, Points: points, Percent: percent}
	}
	cases := []struct {
		event, clause string
		want          DamageSpec
		why           string
	}{
		// 是伤害动作：打中时附加（伤害系、点数、百分比）；被打 / 招架住时反击攻击者。百分比
		// 只取伤害动作那一从句里挨着「伤害」的（内力 40% 是条件、50% 是几率）。
		{"hit", "攻击时附加16点柔伤害（受近身威力和内功威力加成）", ds(2, "16", ""), ""},
		{"hit", "当内力高于40%时,攻击附加当前内力值2%的伤害（每4秒最多触发一次）", ds(-1, "", "2"), ""},
		{"hit", "攻击未招架目标附加额外21%的阴伤害", ds(3, "", "21"), ""},
		{"hit", "攻击时，有50%几率造成额外30%+241点柔伤害，使其在20秒内移动速度降低50%并且无法施展轻功，20秒冷却", ds(2, "241", "30"), ""},
		{"hit", "每次攻击都有几率造成目标当前气血10%的阳伤害（最多造成458点）", ds(4, "", "10"), ""}, // 括号里的点数不看
		{"behit", "受到攻击时，会对攻击者造成36点伤害(该伤害受到内外功加成)", ds(-1, "36", ""), ""},
		{"parry", "成功招架敌人攻击时震伤敌人，对其造成刚伤害，并削减招式【功成骨枯】的4秒回气时间", ds(1, "", ""), ""},
		// 伤害后面跟增减的不是反击：「使其受到伤害增加」。
		{"behit", "使其受到伤害增加20%，被诅咒的单位在10秒内死亡，则会召唤一个傀儡", ds(-1, "", ""), DamageMod},
		// 持续伤害由状态带；「流血」只是条件时不算。
		{"behit", "持续受到伤害，且技能伤害降低5%", ds(-1, "", ""), DamageDot},
		{"behit", "每3秒受到100点伤害", ds(-1, "100", ""), DamageDot},
		{"hit", "攻击该流血状态下的目标造成额外20%的外功伤害", ds(0, "", "20"), ""},
		{"parry", "格挡成功使敌方获得一层“血祀”持续造成伤害", ds(-1, "", ""), DamageDot},
		// 受到伤害增减。
		{"behit", "受到伤害降低10%", ds(-1, "", ""), DamageMod},
		{"behit", "被攻击时额外受到8%的阴伤害", ds(3, "", ""), DamageMod},
		{"behit", "受到伤害时，伤害减免10%", ds(-1, "", ""), DamageMod},
		{"behit", "阵法范围内己方分摊受到伤害的30%", ds(-1, "", ""), DamageMod},
		{"behit", "期间受到伤害的30%反而会治疗自身", ds(-1, "", ""), DamageMod},
		{"parry", "招架时6秒内额外减免100点刚伤害（6秒调息时间）", ds(1, "100", ""), DamageWindow},
		// 一段时间里才生效：窗口在前、时长在后都算；侧带的减速窗口不算。
		{"hit", "攻击时有几率使自身在6秒内所有攻击附加阳伤害", ds(4, "", ""), DamageWindow},
		{"behit", "受到攻击时，额外附加30%伤害，持续20秒，回气时间30秒。(唯一效果)", ds(-1, "", ""), DamageWindow},
		// 下一击 / 下次。
		{"hit", "每次攻击造成暴击可减少“青衣身法”的调息时间1秒（最多触发10次），并使下一击附带额外伤害", ds(-1, "", ""), DamageNext},
		// 落给自己 / 一片范围。
		{"behit", "自身受到伤害时，对自身额外造成5%气血损失", ds(-1, "", ""), DamageNotIt},
		{"hit", "每次攻击目标，有几率对目标及其周围5米范围内的敌人造成阴伤害", ds(3, "", ""), DamageOffside},
		// 把触发短语当效果的、出招的、反弹的。
		{"hit", "造成伤害时击晕周围目标", ds(-1, "", ""), DamageNotIt},
		{"behit", "使用轻功会受到伤害，且禁轻功5秒", ds(-1, "", ""), DamageNotIt},
		{"cast", "施展【观音垂目】和【普渡众生】时附加额外伤害", ds(-1, "", ""), DamageCast},
		{"behit", "反击受到伤害的20%给攻击者", ds(-1, "", ""), DamageBack},
	}
	for _, c := range cases {
		got, why := DamageAction(BuffTrigger{Event: c.event, Clause: c.clause})
		if got != c.want || why != c.why {
			t.Errorf("%s %q:\n 得 %+v / %q\n要 %+v / %q", c.event, c.clause, got, why, c.want, c.why)
		}
	}
}

package fssoloworld

// bufftrigger_samename_test.go 招式的同名状态行（2026-12-18 裁决：增益给自身、负面给目标）在引擎上的
// 形态：命中挂自身、带招架条件挂自身、出招挂自身（玩家对玩家与打怪两条链）；产物里带着这些形态。

import (
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/bufftrigger"
)

// 同名状态行的形态（2026-12-18 裁决：增益给自身、负面给目标）：命中挂自身、带「未招架」条件挂自身、
// 出招挂自身——玩家对玩家与打怪两条链上都一样。
func TestTriggerSameNameSelfRows(t *testing.T) {
	f := newPvpFixture(t)
	if !f.s.combatLua().skills.BuffExists(trigFollow) {
		t.Skip("夹具树里没有 " + trigFollow)
	}
	// 命中 → 自身：出招的人身上挂上，受击者没有；两拍都命中，同一个状态重挂，身上只有它一个。
	withTriggers(t, `<Property ID="zs_normal_00" Event="hit" Target="self" Add="`+trigFollow+`"/>`)
	f.jianghu(f.a)
	a, b, _ := f.strike()
	at, bt := strings.Join(a, " | "), strings.Join(b, " | ")
	if got := f.buffsTextOf(f.a); got != trigFollow+",10s" {
		t.Fatalf("增益给自身：出招的人身上应挂上状态: %q", got)
	}
	if got := f.buffsTextOf(f.b); got != "" {
		t.Fatalf("给自身的不该挂到受击者身上: %q", got)
	}
	// m169：挂的人、来源都是出招的人自己（给受击者的那一帧是 b,a）。
	if !strings.Contains(at, "m169(i:0,s:"+trigFollow+",a,a,") {
		t.Fatalf("出招的人线路上应有状态的挂载帧:\n%s", at)
	}
	if strings.Contains(bt, "m169") {
		t.Fatalf("受击者线路上不该有状态的挂载帧:\n%s", bt)
	}
	// 带「未招架」条件挂自身：对方没招架就挂，招架住了不挂。
	f = newPvpFixture(t)
	withTriggers(t, `<Property ID="zs_normal_00" Event="hit" Target="self" Cond="unparried" Add="`+trigFollow+`"/>`)
	f.jianghu(f.a)
	f.strike()
	if got := f.buffsTextOf(f.a); got != trigFollow+",10s" {
		t.Fatalf("对方没招架：带「未招架」条件的自身状态应挂上: %q", got)
	}
	f = newPvpFixture(t)
	withTriggers(t, `<Property ID="zs_normal_00" Event="hit" Target="self" Cond="unparried" Add="`+trigFollow+`"/>`)
	f.jianghu(f.a)
	f.stanceParrying(f.b)
	f.cast(f.a, basicAttack, f.b)
	f.drain()
	f.pump(time.Second)
	if got := f.buffsTextOf(f.a); got != "" {
		t.Fatalf("对方招架住了：带「未招架」条件的自身状态不该挂: %q", got)
	}
	// 出招 → 自身：受理那一拍就挂上（还没打到人），受击者没有。
	f = newPvpFixture(t)
	withTriggers(t, `<Property ID="zs_normal_00" Event="cast" Target="self" Add="`+trigFollow+`"/>`)
	f.jianghu(f.a)
	f.cast(f.a, basicAttack, f.b)
	f.drain()
	if got := f.buffsTextOf(f.a); got != trigFollow+",10s" {
		t.Fatalf("出招挂自身：受理那一拍就应挂上: %q", got)
	}
	if got := f.buffsTextOf(f.b); got != "" {
		t.Fatalf("出招挂自身的不该挂到对方身上: %q", got)
	}
	// 打怪：打中怪，状态挂在我身上，怪没有。
	c := newCombatFixture(t, 1, nil)
	withTriggers(t, `<Property ID="`+basicAttack+`" Event="hit" Target="self" Add="`+trigFollow+`"/>`)
	c.s.handleSkillCast(c.pl, castMessage(basicAttack, 100, 5, 200, 1.571, c.target(), 101, 5, 200))
	c.take()
	c.pump(2 * time.Second)
	if got := strings.Join(playerBuffs(c), ","); got != trigFollow {
		t.Fatalf("打中怪：状态应挂在我自己身上: %q", got)
	}
	if got := npcBuffsText(c); got != "" {
		t.Fatalf("给自身的不该挂到怪身上: %q", got)
	}
}

// playerBuffs 玩家身上通用 buff 的 ID。
func playerBuffs(f *combatFixture) []string {
	var out []string
	for _, buff := range f.s.buffsOf(playerHandle(f.pl)) {
		out = append(out, buff.id)
	}
	return out
}

// 产物里的同名状态行带着裁决落定的形态（真表）：锋霜影雪——根（唯快不攻，自己的剑意）出招挂自身，
// _01（不攻自溃）命中挂目标；剑律带「未招架」挂自身；霸王临世出招挂自身；判给谁——云愁 / 开锋（「命中
// 敌人时可获得」：敌人是被打的）、玄毒摧木（带代价的自身增益）给自身，截江（「根据自身…添加」）按性质给
// 目标；破防的关着；关着的行都写了原因。
func TestTriggerProductSameNameRows(t *testing.T) {
	cat := fullTriggers(t)
	if _, _, missing := cat.Count(); missing {
		t.Skip("仓内还没有 Buff_Trigger.xml（go run ./tools/datagen bufftrigger）")
	}
	skills := newPvpFixture(t).s.combatLua().skills
	if skills == nil {
		t.Skip("技能构建产物缺席")
	}
	find := func(id, add string) *bufftrigger.Trigger {
		rows := cat.All(id, 1)
		for i := range rows {
			if rows[i].Event != "*" && rows[i].Add == add {
				return &rows[i]
			}
		}
		return nil
	}
	type shape struct{ event, target, cond string }
	for _, tc := range []struct {
		skill, add string
		want       shape
	}{
		{"CS_jh_hyjf02", "buf_CS_jh_hyjf02", shape{"cast", "self", ""}},
		{"CS_jh_hyjf02", "buf_CS_jh_hyjf02_01", shape{"hit", "victim", ""}},
		{"CS_jh_hyjf03", "buf_CS_jh_hyjf03_01", shape{"hit", "victim", ""}},
		{"CS_jh_tqjf02", "buf_CS_jh_tqjf02_01", shape{"hit", "victim", ""}},
		{"CS_jh_chz07", "buf_CS_jh_chz07_01", shape{"hit", "victim", ""}},
		{"CS_jhgp_wjj02", "buf_CS_jhgp_wjj02", shape{"hit", "self", "unparried"}},
		{"CS_jh_lhbwq04", "buf_CS_jh_lhbwq04", shape{"cast", "self", ""}},
		{"CS_jl_zfd04", "buf_CS_jl_zfd04", shape{"hit", "victim", "parried"}}, // 妄图招架之敌：被招架住的那一击
		{"CS_em_lbc03_hide", "buf_CS_em_lbc03_hide", shape{"hit", "self", ""}},
		{"CS_jh_tgf06", "buf_CS_jh_tgf06", shape{"hit", "self", "unparried"}},
		{"CS_jl_shuangci02", "buf_CS_jl_shuangci02", shape{"cast", "self", ""}},
	} {
		if !skills.BuffExists(tc.add) {
			t.Skipf("夹具树里没有 %s", tc.add)
		}
		row := find(tc.skill, tc.add)
		if row == nil {
			t.Errorf("产物里没有 %s 挂 %s 的行", tc.skill, tc.add)
			continue
		}
		if !row.Enabled || row.Event != tc.want.event || row.Target != tc.want.target || row.Cond != tc.want.cond || row.Why != "" {
			t.Errorf("%s 挂 %s 应是 %s 挂 %s cond=%q 开着，实得 event=%s target=%s cond=%q enabled=%v why=%s", tc.skill, tc.add,
				tc.want.event, tc.want.target, tc.want.cond, row.Event, row.Target, row.Cond, row.Enabled, row.Why)
		}
	}
	// 「击破 / 破防」是招架被打掉那一下，引擎判不了：关着、写明原因（血·饮、封天掌）。
	for _, tc := range [][2]string{{"CS_xd_xdj03", "buf_CS_xd_xdj03"}, {"CS_jh_ftbz03", "buf_CS_jh_ftbz03"}} {
		if row := find(tc[0], tc[1]); row != nil && (row.Enabled || !strings.HasPrefix(row.Why, "招式的同名状态：带条件：破防")) {
			t.Errorf("%s 的同名状态应因破防判不了关着、写明原因: %+v", tc[0], *row)
		}
	}
	// 截江（「根据自身星图状态层数添加」）：各档都是给目标，没有一档给了自己。
	if skills.BuffExists("buf_CS_jhgp_wjj04") {
		for _, row := range cat.All("CS_jhgp_wjj04", 1) {
			if row.Event != "*" && row.Add == "buf_CS_jhgp_wjj04" && row.Enabled && row.Target != "victim" {
				t.Errorf("截江是负面，应给目标: %+v", row)
			}
		}
	}
}

// 状态只有 1 档、载体 3 档：按最高档挂——层超出去属性包按（buff, 层）取不到等级层那一份，只剩图标
// （同名状态大多只有一档，招式有十几层）。
func TestTriggerAddBuffClampsLevel(t *testing.T) {
	const one = "buf_CS_jhgp_wjj02" // 剑律：逐级行只有 1 档
	f := newPvpFixture(t)
	if !f.s.combatLua().skills.BuffExists(one) {
		t.Skip("夹具树里没有 " + one)
	}
	if top := f.s.combatLua().skills.BuffTopLevel(one); top != 1 {
		t.Fatalf("剑律应只有 1 档: %d", top)
	}
	withTriggers(t, `<Property ID="buf_carrier" Event="hit" Target="self" Add="`+one+`"/>`)
	f.jianghu(f.a)
	carrierOn(f, f.a, "buf_carrier", 3)
	f.strike()
	if got := buffLevelOf(f, f.a, one); got != 1 {
		t.Fatalf("载体 3 档、状态只有 1 档：应按 1 档挂，实得 %d", got)
	}
}

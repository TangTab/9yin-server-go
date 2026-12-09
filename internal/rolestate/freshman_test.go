package rolestate

// freshman_test.go 新手保护的门槛（freshman.go）：坐忘功十一层、其它内功五层；没结算的档不设门。

import (
	"strings"
	"testing"
)

func TestNeiGongPassesFreshMan(t *testing.T) {
	cases := []struct {
		id    string
		level int
		want  bool
	}{
		{"ng_jh_001", 1, false}, {"ng_jh_001", 10, false}, {"ng_jh_001", 11, true}, {"ng_jh_001", 36, true},
		{"ng_xt_006", 4, false}, {"ng_xt_006", 5, true}, {"ng_em_001", 30, true},
		{"", 99, false},
	}
	for _, c := range cases {
		book := NeiGongBook{ConfigID: c.id, Level: c.level}
		if got := NeiGongPassesFreshMan(&book); got != c.want {
			t.Errorf("%s L%d：得 %v，want %v", c.id, c.level, got, c.want)
		}
	}
}

func TestNeiGongFreshManLevel(t *testing.T) {
	for _, c := range []struct {
		id   string
		want int
	}{{"ng_jh_001", 11}, {"ng_xt_006", 5}, {"ng_em_001", 5}, {"", 5}, {"ng_jh_0011", 5}} {
		if got := NeiGongFreshManLevel(&NeiGongBook{ConfigID: c.id}); got != c.want {
			t.Errorf("%s 的门槛＝%d，want %d", c.id, got, c.want)
		}
	}
}

func TestFreshManPassedAndProtected(t *testing.T) {
	if FreshManPassed(&RoleState{}) {
		t.Fatal("没有内功不该算到达门槛")
	}
	if FreshManPassed(&RoleState{NeiGong: []NeiGongBook{{ConfigID: "ng_jh_001", Level: 10}, {ConfigID: "ng_xt_006", Level: 4}}}) {
		t.Fatal("两本都没到门槛")
	}
	if !FreshManPassed(&RoleState{NeiGong: []NeiGongBook{{ConfigID: "ng_jh_001", Level: 1}, {ConfigID: "ng_xt_006", Level: 7}}}) {
		t.Fatal("第二本到了五层就该算到达门槛")
	}
	// 没结算的档不设门（规则上线前的旧档，世界服登录准备消费待结算标时才结算）。
	if FreshManProtected(&RoleState{NeiGong: []NeiGongBook{{ConfigID: "ng_jh_001", Level: 1}}}) {
		t.Fatal("没结算的档不该在新手保护中")
	}
	if !FreshManProtected(&RoleState{FreshManSettled: true}) {
		t.Fatal("结算过、没有内功：应在保护中")
	}
	if FreshManProtected(&RoleState{FreshManSettled: true, NeiGong: []NeiGongBook{{ConfigID: "ng_jh_001", Level: 11}}}) {
		t.Fatal("坐忘功十一层已脱离保护")
	}
	// JSON：标记落盘（omitempty，没结算的旧档不多出字段）。
	raw, err := MarshalRoleState(RoleState{NeiGong: []NeiGongBook{{ConfigID: "ng_jh_001", Level: 1}}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw, `"freshmanSettled"`) {
		t.Fatalf("没结算的档不该带 freshmanSettled：%s", raw)
	}
	back, err := UnmarshalRoleState(raw)
	if err != nil {
		t.Fatal(err)
	}
	back.FreshManSettled = true
	if raw, err = MarshalRoleState(back); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(raw, `"freshmanSettled":true`) {
		t.Fatalf("结算标记应落盘：%s", raw)
	}
	if again, err := UnmarshalRoleState(raw); err != nil || !again.FreshManSettled {
		t.Fatalf("结算标记应读回：%v %v", again.FreshManSettled, err)
	}
	// 待结算标（存储服给没有结算标记的旧档打的）：同样落盘、读回；它本身不设门——世界服
	// 装载时才结算。
	raw, err = MarshalRoleState(RoleState{NeiGong: []NeiGongBook{{ConfigID: "ng_jh_001", Level: 1}}, FreshManBoost: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(raw, `"freshmanBoost":true`) || strings.Contains(raw, `"freshmanSettled"`) {
		t.Fatalf("待结算标应落盘、且不是结算标记：%s", raw)
	}
	if tagged, err := UnmarshalRoleState(raw); err != nil || !tagged.FreshManBoost || tagged.FreshManSettled || FreshManProtected(&tagged) {
		t.Fatalf("待结算标应读回、且不设门：boost=%v settled=%v protected=%v err=%v",
			tagged.FreshManBoost, tagged.FreshManSettled, FreshManProtected(&tagged), err)
	}
	if raw, err = MarshalRoleState(RoleState{}); err != nil || strings.Contains(raw, `"freshmanBoost"`) {
		t.Fatalf("没有标记的档不该多出字段：%s %v", raw, err)
	}
}

package skilldata

// uselimitsatisfied_test.go 使用限制包求值（Satisfied → View40 技能行的 CanUse）。期望值取官服大号
// 7072 线 503 行的 CanUse 分布（A-登陆 抓包：单手剑＋飞刀、不在阵法里）与新号（无装备）。

import "testing"

// mapUseLimitView 夹具视图：只有给出的属性可求。
type mapUseLimitView map[string]string

func (v mapUseLimitView) SelfProp(name string) (string, bool) {
	value, ok := v[name]
	return value, ok
}

func TestUseLimitSatisfied(t *testing.T) {
	root := writeUseLimitRoot(t, "[1]\nr=0,ItemType,101,==\n"+
		"[2]\nr=0,ItemType,102,==,\n"+
		"[26]\nr=0,ItemType,113,==,\n"+
		"[9]\nr=1,LogicState,1,!=,,9498\n"+
		"[96]\nr=1,CurZhenFaID,zhenfa_jh_03,==,,\n"+
		"[241]\nr=4,2,,,,,\nr=1,UseZhenFaSkill,,!=,,9459\n"+
		"[339]\nr=1,FreshManProtect,1,!=,,\nr=3,LogicState,1,!=,,\n"+
		"[111]\nr=7,2,2,buf_skill_uselimit,,9209\n"+
		"[115]\nr=0,ItemType,103,==,,\nr=7,9,10375,1,,9204\n"+
		"[7]\nr=0,ItemType,107|108,==,\n"+
		"[14]\nr=1,Mount,,!=,\n"+
		"[94]\nr=1,BelongZhenFa,zhenfa_jh_01,==,,\n")
	catalog, err := LoadUseLimits(root)
	if err != nil {
		t.Fatal(err)
	}
	dahao := mapUseLimitView{"ItemType": "102|113", "CurZhenFaID": "", "UseZhenFaSkill": "", "FreshManProtect": "0",
		"Mount": "", "BelongZhenFa": ""}
	fresh := mapUseLimitView{"ItemType": "", "CurZhenFaID": "", "UseZhenFaSkill": "", "FreshManProtect": "0",
		"Mount": "", "BelongZhenFa": ""}
	for _, tc := range []struct {
		id          string
		view        UseLimitView
		satisfied   bool
		description string
	}{
		{"1", dahao, false, "刀：大号没有刀"},
		{"2", dahao, true, "单手剑：大号手持"},
		{"26", dahao, true, "飞刀：大号暗器"},
		{"9", dahao, true, "非战斗：LogicState 求不了按成立（官服 zs_default_01 带 CanUse）"},
		{"96", dahao, false, "要在某阵法里：CurZhenFaID 空 → 不成立（官服 zf_jh_03_02 不带 CanUse）"},
		{"241", dahao, false, "op 4 队伍 / 阵法行：按不成立（官服 taolu_zhenfa_* 不带 CanUse）"},
		{"339", dahao, true, "新手保护 != 1 且目标非战斗：成立（官服 CS_jh_xfz02_hide 带 CanUse）"},
		{"111", dahao, true, "op 7 通用条件：按成立（官服 CS_gb_ksbf02 带 CanUse）"},
		{"115", dahao, false, "匕首且空中：武器行先不成立"},
		{"14", dahao, false, "马上使用技能：Mount 空 → 不成立（本服没有坐骑，骑乘技能不可用）"},
		{"94", dahao, false, "要属某阵法：BelongZhenFa 空 → 不成立"},
		{"1", fresh, false, "新号没有刀"},
		{"2", fresh, false, "新号没有剑"},
		{"9", fresh, true, "新号非战斗"},
		{"", dahao, true, "没有限制包"},
		{"999", dahao, true, "未收录的包"},
	} {
		if got := catalog.Satisfied(tc.id, tc.view); got != tc.satisfied {
			t.Errorf("[%s] %s：Satisfied = %v, want %v", tc.id, tc.description, got, tc.satisfied)
		}
	}
	// 战斗中：LogicState 给 1 → 「无法在战斗状态使用」不成立；多值武器声明。
	fighting := mapUseLimitView{"ItemType": "107|113", "LogicState": "1"}
	if catalog.Satisfied("9", fighting) || !catalog.Satisfied("7", fighting) {
		t.Errorf("战斗态 / 长棍|短棍：got 9=%v 7=%v, want false true", catalog.Satisfied("9", fighting), catalog.Satisfied("7", fighting))
	}
	if !catalog.Satisfied("1", nil) {
		t.Errorf("没有视图时应按成立（没有限制可求）")
	}
}

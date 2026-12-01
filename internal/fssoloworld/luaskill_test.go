package fssoloworld

// luaskill_test.go 技能 → Lua 的 prepare / after_prepare / finish / break（luaskill.go）：
// 受理之后两个 prepare 钩子各一次；自然收招 skill_finish；nx_break_any_flow 打断
// skill_break。钩子里用 nx_custom(self, 777, …) 打帧。
//
// 脚本落在普攻目录里 LuaScript 列指的键上（收招 / 打断时宿主按目录重取定义，
// 测试不能改定义副本的脚本路径）。

import (
	"strings"
	"testing"
	"time"
)

const skillPrepareScript = `require("define")
function mark(self, tag, skill)
	nx_custom(self, 777, nx_string(tag .. ":" .. nx_string(nx_query_property(skill, "ConfigID"))))
end
function skill_prepare(self, skill, usetype, target, x, y, z)
	mark(self, "prepare", skill)
	nx_custom(self, 777, nx_string("prep_args:" .. nx_string(usetype) .. ":" .. nx_string(nx_type(target)) .. ":" .. nx_string(x)))
	return 1
end
function skill_after_prepare(self, skill, usetype, target, x, y, z)
	mark(self, "after_prepare", skill)
end
function skill_finish(self, skill)
	mark(self, "finish", skill)
end
function skill_break(self, skill)
	mark(self, "break", skill)
end
`

// castWithScript 用指定脚本受理一次普攻（目标：夹具木桩），返回帧摘要。
func castWithScript(t *testing.T, f *combatFixture, luaPath string) []string {
	t.Helper()
	def, ok := f.s.skillDefinition(f.pl, basicAttack)
	if !ok {
		t.Fatal("普攻定义缺席")
	}
	def.LuaScript = luaPath // 收招 / 打断取技能对象身上的脚本，不重查目录
	cast := skillCast{skill: def.ID, x: 100, y: 5, z: 200, orient: 1.571,
		targetID: f.monster.spawn.ObjectID, targetOwner: f.monster.spawn.OwnerID, hasTarget: true}
	frames, followUp := f.s.planSkillCast(f.pl, def, cast)
	if followUp == nil {
		t.Fatal("施放未受理")
	}
	f.s.sendFrames(f.pl, frames)
	followUp()
	return combatText(f.s, f.pl, f.monster, f.take())
}

func countMark(lines []string, mark string) int {
	n := 0
	for _, line := range lines {
		if strings.Contains(line, "m777(s:"+mark+":") {
			n++
		}
	}
	return n
}

// prepare / after_prepare 各一次，参数表：usetype 0、目标 TYPE_NPC(4)；自然收招
// skill_finish 一次、没有 break。
func TestSkillLuaPrepareHooks(t *testing.T) {
	luaFixture(t, map[string]string{"define.lua": "TYPE_NPC = 4\n", "skill/test_prep.lua": skillPrepareScript})
	f := newCombatFixture(t, 1, nil)
	lines := castWithScript(t, f, `skill\test_prep.lua`)
	if countMark(lines, "prepare") != 1 || countMark(lines, "after_prepare") != 1 {
		t.Fatalf("prepare / after_prepare 应各发一次：%v", lines)
	}
	joined := strings.Join(lines, " | ")
	if !strings.Contains(joined, "m777(s:prep_args:0:4:") || !strings.Contains(joined, "m777(s:prepare:zs_normal_00)") {
		t.Fatalf("prepare 参数表 / 技能 ConfigID 不对：%v", lines)
	}
	all := append([]string(nil), lines...)
	all = append(all, f.pump(5*time.Second)...)
	if countMark(all, "finish") != 1 || countMark(all, "break") != 0 {
		t.Fatalf("自然收招应发一次 skill_finish、不发 skill_break：%v", all)
	}
}

// nx_break_any_flow 打断：skill_break 一次，没有 finish。
func TestSkillLuaBreakHook(t *testing.T) {
	luaFixture(t, map[string]string{"define.lua": "TYPE_NPC = 4\n", "skill/test_prep.lua": skillPrepareScript})
	f := newCombatFixture(t, 1, nil)
	lines := castWithScript(t, f, `skill\test_prep.lua`)
	f.s.breakFlow(playerHandle(f.pl))
	all := append([]string(nil), lines...)
	all = append(all, combatText(f.s, f.pl, f.monster, f.take())...)
	all = append(all, f.pump(5*time.Second)...)
	if countMark(all, "break") != 1 || countMark(all, "finish") != 0 {
		t.Fatalf("打断应发一次 skill_break、不发 skill_finish：%v", all)
	}
}

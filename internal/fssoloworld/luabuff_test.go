package fssoloworld

// luabuff_test.go buff → Lua（luabuff.go / combatbuff.go）：on_buffer_remove /
// buffer_break 两个钩子、命令驱动的 buffer_timer（EventEffectRec 登记的命令号；
// 计次型到期）、脚本属性行进面板（DirectPropertyRec 非 HP 行）。
//
// 夹具同 combat_flow_test：luaFixture 落脚本、newCombatFixture 给玩家 + 木桩、
// registerAux + attachBuffAux 挂 buff。钩子里用 nx_custom(self, 777, …) 打帧。

import (
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/script"
)

// attachTestBuff 给玩家挂一份脚本 buff。
func attachTestBuff(t *testing.T, f *combatFixture, id, lua string, props map[string]script.Value,
	records map[string][][]script.Value) script.Handle {
	t.Helper()
	aux := f.s.registerAux(&auxObject{kind: script.HelperBuffer, config: id, script: lua,
		owner: playerHandle(f.pl), records: records, props: withConfigID(id, props)})
	if !f.s.attachBuffAux(playerHandle(f.pl), playerHandle(f.pl), aux.ID) {
		t.Fatalf("挂 buff %s 失败", id)
	}
	return script.Handle{Kind: script.KindHelper, Helper: script.HelperBuffer, ID: aux.ID}
}

// panelDodge 强制重算面板后取值表（playerPanel 有缓存）。
func panelDodge(f *combatFixture) map[string]float64 {
	f.pl.panel = nil
	return f.s.playerPanel(f.pl)
}

// withConfigID 给 props 补 ConfigID（生产路径 nx_create_from_config 会带）。
func withConfigID(id string, props map[string]script.Value) map[string]script.Value {
	if props == nil {
		props = map[string]script.Value{}
	}
	if _, ok := props["ConfigID"]; !ok {
		props["ConfigID"] = script.String(id)
	}
	return props
}

// 到期与摘除都发 on_buffer_remove；受击控制摘 buff 发 buffer_break。
func TestBuffLuaRemoveAndBreakHooks(t *testing.T) {
	luaFixture(t, map[string]string{"define.lua": "", "buf/test_rm.lua": `require("define")
function on_buffer_remove(buffer, self)
	nx_custom(self, 777, nx_string("remove:" .. nx_string(nx_query_property(buffer, "ConfigID"))))
end
function buffer_break(self, buffer)
	nx_custom(self, 777, nx_string("break:" .. nx_string(nx_query_property(buffer, "ConfigID"))))
end
`})
	f := newCombatFixture(t, 1, nil)
	props := func() map[string]script.Value {
		return map[string]script.Value{"Level": script.Int(1), "LifeTime": script.Int(3000), "EffectType": script.Int(1)}
	}
	attachTestBuff(t, f, "buf_CS_jh_cqgf01", `buf\test_rm.lua`, props(), map[string][][]script.Value{})
	if got := strings.Join(f.pump(0), " | "); !strings.Contains(got, "m169(i:0,s:buf_CS_jh_cqgf01,me,me,") {
		t.Fatalf("挂载应发 m169 挂帧: %v", got)
	}
	if got := f.pump(4 * time.Second); !strings.Contains(strings.Join(got, " | "), `m777(s:remove:buf_CS_jh_cqgf01)`) {
		t.Fatalf("到期应发 on_buffer_remove: %v", got)
	}
	// 再挂一份，受击控制摘掉：buffer_break → on_buffer_remove。
	h := attachTestBuff(t, f, "buf_CS_jh_cqgf01", `buf\test_rm.lua`, props(), map[string][][]script.Value{})
	_ = h
	f.pump(0)
	sink := f.s.sinkFor(f.pl)
	f.s.takeBuff(sink, playerHandle(f.pl), "buf_CS_jh_cqgf01")
	sink.flush()
	got := strings.Join(f.pump(0), " | ")
	if !strings.Contains(got, `m777(s:break:buf_CS_jh_cqgf01)`) || !strings.Contains(got, `m777(s:remove:buf_CS_jh_cqgf01)`) {
		t.Fatalf("受击摘 buff 应先 buffer_break 再 on_buffer_remove: %v", got)
	}
	if strings.Index(got, "break:") > strings.Index(got, "remove:") {
		t.Fatalf("buffer_break 应先于 on_buffer_remove: %v", got)
	}
}

// 命令驱动：攻击者身上登记 613 DAMAGETARGET 的 buff，每次对目标造成伤害触发
// buffer_timer(self, buffer, sender, cmdid, target, damage, damagetype)；计次型
// （EffectType 2、EffectTimer=2）计满两次到期。
func TestBuffLuaCommandTimer(t *testing.T) {
	luaFixture(t, map[string]string{"define.lua": "", "buf/test_cmd.lua": `require("define")
function buffer_timer(self, buffer, sender, cmdid, target, damage, damagetype)
	nx_custom(self, 777, nx_string("cmd:" .. nx_string(cmdid) .. ":" .. nx_string(damage) .. ":" .. nx_string(damagetype)))
	return 1
end
`})
	f := newCombatFixture(t, 1, nil)
	attachTestBuff(t, f, "buf_CS_jh_cqgf01", `buf\test_cmd.lua`,
		map[string]script.Value{"Level": script.Int(1), "LifeTime": script.Int(60000), "EffectType": script.Int(2), "EffectTimer": script.Int(2)},
		map[string][][]script.Value{"EventEffectRec": {{script.Int(613)}}})
	if got := f.pump(0); !strings.Contains(strings.Join(got, " | "), "m169(i:0") {
		t.Fatalf("挂载应发 m169 挂帧: %v", got)
	}
	// 第一次命中：613 → buffer_timer（伤害 10）。
	f.s.applyDamage(playerHandle(f.pl), npcHandle(f.monster), script.HitResult{Damage: 10}, damageSource{skill: "sk", class: "Skill"})
	got := strings.Join(f.pump(0), " | ")
	if !strings.Contains(got, `m777(s:cmd:613:10:0)`) {
		t.Fatalf("造成伤害应触发 613 命令的 buffer_timer: %v", got)
	}
	if len(f.s.buffsOf(playerHandle(f.pl))) != 1 {
		t.Fatalf("计一次后 buff 应仍在：%+v", f.s.buffsOf(playerHandle(f.pl)))
	}
	// 第二次命中：计满两次 → 到期摘除。
	f.s.applyDamage(playerHandle(f.pl), npcHandle(f.monster), script.HitResult{Damage: 7}, damageSource{skill: "sk", class: "Skill"})
	f.pump(0)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && len(f.s.buffsOf(playerHandle(f.pl))) != 0 {
		time.Sleep(5 * time.Millisecond)
	}
	if left := f.s.buffsOf(playerHandle(f.pl)); len(left) != 0 {
		t.Fatalf("计满两次应到期摘除：%+v", left)
	}
	// 之后的命中不再触发。
	f.s.applyDamage(playerHandle(f.pl), npcHandle(f.monster), script.HitResult{Damage: 5}, damageSource{skill: "sk", class: "Skill"})
	if got := strings.Join(f.pump(0), " | "); strings.Contains(got, "m777") {
		t.Fatalf("buff 已到期不该再触发: %v", got)
	}
}

// 脚本属性行（DirectPropertyRec 非 HP 行）进面板：挂上生效、摘掉复原。对照：同一
// 个 buff 不带脚本行时的面板值（buff 自带的属性包照常生效）。用 StrAdd 做直加对照
// （概率类加成位如 DodgeProbAdd 在帧层有自己的下限，不适合做直加断言）。
func TestBuffLuaScriptRowsIntoPanel(t *testing.T) {
	luaFixture(t, map[string]string{"define.lua": "", "buf/test_rows.lua": "function buffer_active(self, buffer)\nend\n"})
	f := newCombatFixture(t, 1, nil)
	before := panelDodge(f)["StrAdd"]
	props := map[string]script.Value{"Level": script.Int(1), "LifeTime": script.Int(60000), "EffectType": script.Int(1)}
	// 对照：不带脚本行。
	attachTestBuff(t, f, "buf_CS_jh_cqgf01", `buf\test_rows.lua`, props, map[string][][]script.Value{})
	f.pump(0)
	packOnly := panelDodge(f)["StrAdd"]
	f.s.detachBuffByHandle(f.s.buffsOf(playerHandle(f.pl))[0].handle)
	f.pump(0)
	if got := panelDodge(f)["StrAdd"]; got != before {
		t.Fatalf("对照摘掉后应复原 %v，得 %v", before, got)
	}
	// 带脚本行 −100。
	attachTestBuff(t, f, "buf_CS_jh_cqgf01", `buf\test_rows.lua`, props,
		map[string][][]script.Value{"DirectPropertyRec": {{script.Int(0), script.Int(0), script.String(""),
			script.String("StrAdd"), script.Float(-100), script.Int(0), script.Int(0)}}})
	f.pump(0)
	if got := panelDodge(f)["StrAdd"]; got != packOnly-100 {
		t.Fatalf("脚本行应直加 −100（%v → %v），得 %v", packOnly, packOnly-100, got)
	}
	if rows := f.pl.roleState.Buffs; len(rows) != 1 || len(rows[0].ScriptRows) != 1 || rows[0].ScriptRows[0].Prop != "StrAdd" {
		t.Fatalf("存档镜像应带脚本属性行：%+v", rows)
	}
	f.s.detachBuffByHandle(f.s.buffsOf(playerHandle(f.pl))[0].handle)
	f.pump(0)
	if got := panelDodge(f)["StrAdd"]; got != before {
		t.Fatalf("摘掉后 StrAdd 应复原 %v，得 %v", before, got)
	}
}

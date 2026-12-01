package fssoloworld

// luabuff.go buff → Lua 补齐的三个面（黑金 buff 脚本契约，Res/lua/buf 与
// skill/BUFF常用函数.txt）：
//
//	on_buffer_remove(buffer, self)   buff 消失或被移除时（到期 / 摘除都发）
//	buffer_break(self, buffer)       状态被打断（受击控制摘 buff：combatcontrol.takeBuff）
//	buffer_timer(self, buffer, sender, cmdid, target, damage, damagetype)
//	                                 命令驱动的触发：脚本在 buff 对象的 EventEffectRec
//	                                 登记命令号（command_define.lua COMMAND_*），宿主
//	                                 在对应时刻对对象身上的 buff 发命令
//
// 命令发射点（applyDamage，combatdamage.go）：613 DAMAGETARGET 对攻击者、614
// BEDAMAGE 对受击者、615 KILLTARGET 对攻击者；600 SKILL_BEGIN 对施放者
// （planSkillCast，skill.go）。EffectType 2（X 秒内 Y 次事件有效）：返回 1 计
// 一次，计满 EffectTimer 次即到期。
//
// 重入保护：命令驱动的 buffer_timer 里常见 nx_damage_target（吸血 / 毒），它会
// 再进 applyDamage —— 嵌套里的命令不再发（buffCmdDepth > 0 时跳过），否则同一
// 个 buff 自己触发自己直到爆栈。

import (
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/script"
)

// 命令号（command_define.lua；与 share/command_define 同值）。
const (
	cmdSkillBegin     = 600
	cmdTryAttack      = 605
	cmdEnhanceTarget  = 609
	cmdAttackTarget   = 610
	cmdBeforeDamage   = 611
	cmdBeforeBeDamage = 612
	cmdDamageTarget   = 613
	cmdBeDamage       = 614
	cmdKillTarget     = 615
	cmdBeKill         = 616
)

// buffHandle buff 脚本对象句柄。
func buffHandle(buff combatBuff) script.Handle {
	return script.Handle{Kind: script.KindHelper, Helper: script.HelperBuffer, ID: buff.handle}
}

// buffRemoveHook on_buffer_remove(buffer, self)：buff 消失 / 移除。
func (s *Server) buffRemoveHook(target script.Handle, buff combatBuff) {
	if buff.handle == 0 {
		return
	}
	if fn := s.combatLua().vm.Function(buff.lua, "on_buffer_remove"); fn != nil {
		if _, err := fn.Call(script.Ref(buffHandle(buff)), script.Ref(target)); err != nil {
			s.trace("buff lua: on_buffer_remove %s 出错: %v", buff.id, err)
		}
	}
}

// buffBreakHook buffer_break(self, buffer)：状态被打断。
func (s *Server) buffBreakHook(target script.Handle, buff combatBuff) {
	if buff.handle == 0 {
		return
	}
	if fn := s.combatLua().vm.Function(buff.lua, "buffer_break"); fn != nil {
		if _, err := fn.Call(script.Ref(target), script.Ref(buffHandle(buff))); err != nil {
			s.trace("buff lua: buffer_break %s 出错: %v", buff.id, err)
		}
	}
}

// buffCommandSubs 目标身上登记了命令 cmd 的 buff 快照。
func (s *Server) buffCommandSubs(target script.Handle, cmd int) []combatBuff {
	var out []combatBuff
	s.withBuffs(target, func(list *[]combatBuff) {
		for _, b := range *list {
			if b.handle == 0 {
				continue
			}
			for _, c := range b.cmdSubs {
				if c == cmd {
					out = append(out, b)
					break
				}
			}
		}
	})
	return out
}

// fireBuffCommand 对 target 身上登记了 cmd 的 buff 发命令：每个 buff 调
// buffer_timer(self, buffer, sender, cmdid, target, damage, damagetype)。sender
// 是命令的发起者（攻击者 / 施放者），target 是被作用的对象。返回是否有 buff
// 计了次。
func (s *Server) fireBuffCommand(target script.Handle, cmd int, sender script.Handle, dmg float64, dmgType int) bool {
	if s.luaObjs.inBuffCmd() {
		return false // 嵌套在命令驱动的触发里：不再发（见文件头）
	}
	s.luaObjs.buffCmdDepth++
	defer func() { s.luaObjs.buffCmdDepth-- }()
	counted := false
	for _, buff := range s.buffCommandSubs(target, cmd) {
		if buff.handle == 0 || buff.lua == "" {
			continue
		}
		fn := s.combatLua().vm.Function(buff.lua, "buffer_timer")
		if fn == nil {
			continue
		}
		// 仍在身上才触发（快照到调用之间可能已被前面的触发摘掉）。
		live := false
		s.withBuffs(target, func(list *[]combatBuff) {
			for _, b := range *list {
				live = live || (b.id == buff.id && b.handle == buff.handle)
			}
		})
		if !live {
			continue
		}
		out, err := fn.Call(script.Ref(target), script.Ref(buffHandle(buff)), script.Ref(sender),
			script.Int(int64(cmd)), script.Ref(target), script.Float(dmg), script.Int(int64(dmgType)))
		if err != nil {
			s.trace("buff lua: %s 命令 %d 触发出错: %v", buff.id, cmd, err)
			continue
		}
		if len(out) == 0 || out[0].Number() == 0 {
			continue // 本次不计
		}
		counted = true
		s.countBuffEvent(target, buff)
	}
	return counted
}

// countBuffEvent 计次型 buff（EffectType 2）计一次；计满即到期。
func (s *Server) countBuffEvent(target script.Handle, buff combatBuff) {
	if buff.cmdLimit <= 0 {
		return
	}
	s.withBuffs(target, func(list *[]combatBuff) {
		for i := range *list {
			if (*list)[i].id == buff.id && (*list)[i].handle == buff.handle {
				(*list)[i].hits++
				if (*list)[i].hits >= buff.cmdLimit {
					s.expireBuffSoon(target, (*list)[i])
				}
			}
		}
	})
}

// expireBuffSoon 计满到期：下一拍摘（不在命令分发里同步摘，避免遍历中改表）。
func (s *Server) expireBuffSoon(target script.Handle, buff combatBuff) {
	time.AfterFunc(time.Millisecond, func() {
		s.onEventLoop(func() { s.expireBuff(target, buff) })
	})
}

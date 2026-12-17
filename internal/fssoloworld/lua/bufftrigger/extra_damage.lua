-- bufftrigger/extra_damage.lua 事件触发的「伤害动作」兜底脚本。
--
-- 按描述生成的事件触发表（tools/datagen bufftrigger）给对得上伤害计算行的行写
-- Lua="bufftrigger/extra_damage.lua" Calc=<Skill_DamageCalculate 的行号>。引擎
-- （internal/fssoloworld/bufftrigger.go triggerLua）先按那一行（公式号、伤害系、
-- 实参）走招式命中的同一条结算——Skill_Formula 的公式 × 公式引擎——把伤害算好再调：
--   on_trigger(self, carrier, event, other, skill, dealt, parried, damage, damage_type)
-- self 载体所在的人；other 对手方（hit：受击者，behit / parry：攻击者）；damage
-- 这一下的附加伤害（算不出来、未中是 0）；damage_type 伤害系（0 外功 1 刚 2 柔 3 阴
-- 4 阳）。
--
-- 伤害必须是引擎算好的：公式引擎与这里是同一把 VM 锁，脚本里再调进引擎会自锁。
-- nx_damage 走脚本伤害（class "Buffer"）：防御 / 暴击 / 招架已经在结算里算过，这里
-- 平减，也不再枚举 hit / behit 事件点（不会自己触发自己）。
--
-- 数据根的脚本根（lua/）里有同名文件时以那份为准。
function on_trigger(self, carrier, event, other, skill, dealt, parried, damage, damage_type)
  if not damage or damage <= 0 or not nx_exists(other) then
    return
  end
  nx_damage(self, other, damage, damage_type or 0)
end

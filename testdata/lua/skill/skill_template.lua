-----------------------------------------
-- @ 脚本名称: skill_template.lua
-- @ 脚本功能: 技能脚本缺省模板（契约见 Res/lua/skill/SKILL常用函数.txt；复制
--            改名为 skill_static 里 LuaScript 列指向的文件）
-- @ 创建日期: 2026.12.1
-----------------------------------------
-- 钩子调用序（宿主 fssoloworld：luaskill.go 准备/收招，combathit.go 命中）：
--   受理 → skill_prepare → skill_after_prepare
--   每击 → skill_before_hit → get_damage（没钩子走引擎公式）→ skill_after_hit
--   收招 → skill_finish ／ 被打断 → skill_break
-- 参数：self＝施放者，skill＝技能对象（Level / EffectType / ConfigID …），
-- usetype 1＝技能道具链（m270）0＝招式（m211），target＝目标（没有＝空），
-- x/y/z＝目标点。
-----------------------------------------

require("define")

-- 刷新技能之间相互影响的属性
function refresh_property(self, skill)
end

-- 技能开始准备
function skill_prepare(self, skill, usetype, target, x, y, z)
end

-- 技能准备之后
function skill_after_prepare(self, skill, usetype, target, x, y, z)
end

-- 技能命中之前（返回 0＝这一击不结算）
function skill_before_hit(self, skill)
	return 1
end

-- 技能命中对象
function skill_after_hit(self, skill, target)
end

-- 技能使用结束
function skill_finish(self, skill)
end

-- 技能被打断
function skill_break(self, skill)
end

-- 计算技能伤害（每一次命中都会调用一次），返回 5 种伤害（外功, 刚, 柔, 阴, 阳）。
-- 例（官方 SKILL常用函数.txt）：
--   local power = nx_query_property(self, "MeleePower") + nx_query_property(self, "MeleePowerAdd")
--   local level = nx_query_property(skill, "Level")
--   return power * level, 0, 0, 0, 0
function get_damage(self, skill, target)
	return 0, 0, 0, 0, 0
end

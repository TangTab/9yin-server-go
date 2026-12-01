-- buff 脚本缺省模板（宿主契约：Res/lua/skill/BUFF常用函数.txt；复制改名为
-- buff_static 里 LuaScript 列指向的文件，如 buf\buf_xxx.lua）。
--
-- 挂 buff 的脚本侧写法（技能脚本里）：
--   local buffer = nx_create_from_config(nx_get_scene(), "buf_xxx")
--   nx_set_property(buffer, "Level", level)          -- 等级
--   nx_set_property(buffer, "EffectType", 3)        -- 0 瞬时 / 1 X 秒内有效 /
--                                                   -- 2 X 秒内 Y 次事件有效 /
--                                                   -- 3 X 秒内每 Y 秒触发一次
--   nx_set_property(buffer, "LifeTime", 毫秒)        -- 生命期
--   nx_set_property(buffer, "EffectTimer", 毫秒或次数)
--   nx_set_property(buffer, "EffectRatio", 100)     -- 每次触发成功率（百分比）
--   nx_add_record_row_values(buffer, "RolePropRec", "DodgeProbAdd", -100)
--                                                   -- 持续改变的属性（进面板）
--   nx_add_record_row_values(buffer, "ContinuePropertyRec", 0, 0, "", "HP", -20)
--                                                   -- 每次触发连续改（扣血 / 回血）
--   nx_add_record_row_values(buffer, "EventEffectRec", 613)
--                                                   -- 登记命令号：受到该命令时触发
--                                                   -- buffer_timer（command_define.lua）
--   nx_add_buffer(target, self, buffer)
-----------------------------------------

require("define")
require("command_define")

-- 挂上时
function buffer_active(self, buffer)
end

-- 到期 / 消失时
function buffer_deactive(self, buffer)
end

-- 周期触发（EffectType 3：self, buffer）或命令驱动（EffectType 2：self, buffer,
-- sender, cmdid, target, damage, damagetype）。计次型返回 1＝本次计次、0＝不计。
function buffer_timer(self, buffer, sender, cmdid, target, damage, damagetype)
	return 1
end

-- 状态被打断（受击控制摘掉时）
function buffer_break(self, buffer)
end

-- buff 消失或被移除时（AI 模块接口；注意参数序是 (buffer, self)）
function on_buffer_remove(buffer, self)
end

-- 按经 buff 结算伤害（nx_damage_target 时调）：返回 5 系伤害（外功, 刚, 柔, 阴, 阳）
function get_damage(self, buffer, target)
	return 0, 0, 0, 0, 0
end

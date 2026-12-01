-----------------------------------------
-- @ 脚本名称: item_template.lua
-- @ 脚本功能: 物品脚本缺省模板（宿主契约见文末；复制改名为物品功能包
--            LuaScript 列指向的文件，如 item\useitem_xxx.lua）
-- @ 创建日期: 2026.12.1
-----------------------------------------
-- 走到这里的只有「Go 没有效果面」的物品：武学书 / 钱袋 / 扩容包 / 礼盒这些
-- 官服对齐过的类仍走 Go 预检（优先）。
--
-- can_use(item, target)  受理前过：返回 0＝不可用（不读条、不扣件）
-- on_use(item, target)   使用效果。宿主不看返回值，只看脚本有没有自己扣件：
--                        脚本没扣 → 宿主在效果之后扣 1 件；脚本自己
--                        nx_inc_property(item, "Amount", -1) → 宿主不再扣。
-- item 上的属性：Amount / MaxAmount / ConfigID / ItemType / ViewID / Slot /
-- CurrentUseNumber + 模板行属性 + 静态包列（Skill1 / TriggerTaskID / Para1… /
-- Disappear …）。on_use 里发的帧（nx_custom / nx_sysinfo / 技能 / buff）排在
-- 读条结束之后、扣件帧之前。
-----------------------------------------

require("define")

-- 能不能用一个物品
function can_use(item, target)
	if not nx_exists(item) then
		return 0
	end
	if nx_query_property(target, "Type") ~= TYPE_PLAYER then
		return 0
	end
	return 1
end

-- 使用物品（返回 0 成功 / 1 失败——宿主不看返回值，见文末契约）
function on_use(item, target)
	if not nx_exists(item) then
		return 1
	end
	-- 在这里写效果。例：提示一句、挂一个 buff、对目标放技能：
	--   nx_sysinfo(target, TIPSTYPE_SYSTEMNO, "BG_122011")
	--   local buffer = nx_create_from_config(nx_get_scene(), "buf_xxx")
	--   if nx_exists(buffer) then nx_add_buffer(target, target, buffer) end
	--   local skill = nx_create_from_config(nx_get_scene(), "skill_xxx")
	--   if nx_exists(skill) then nx_use_skill_to_target(target, skill) end
	return 0
end

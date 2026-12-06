-----------------------------------------
-- @ 脚本名称: item/propmodify/curfillvalue.lua
-- @ 脚本功能: 属性修改包道具——当前修炼武学的修炼度（PropModifyPack
--            PropName=CurFillValue）：混元易筋丹（1 万 / 8500 / 300 / 100 万）、
--            凤血丹 / 1 万招式灌注一族
-- @ 创建日期: 2026.12.6
-----------------------------------------
-- 路由：物品行带 PropModifyPack 且 PropName=CurFillValue（itempropmodify.go）。
-- 数值：取数据 item_prop_modify_static [PropModifyPack].PropValue。
--
-- 「当前修炼武学」＝主修炼位（玩家属性 FacultyName）：内功书或招式。凤血丹
-- （使用条件 115988）与带条件的混元易筋丹要求「当前修炼的是招式」——这一道由
-- 宿主在受理前按使用条件把关（facultyKindRequired），不是招式回
-- m1 [1,"1223"]「该物品的属性限制条件不满足」。
--
-- 宿主接口（本仓口径，internal/script/api_cultivation.go）：
--   nx_faculty_info(target)
--       → kind, level, fill, total, max_level
--       kind 0 没选 / 1 内功书 / 2 招式；层、本层已积、本层所需、修炼上限
--   nx_add_faculty_fill(target, n)
--       「最多增加 n」：只灌到本层层顶，余量丢弃；灌满升一层、进度归零。
--       返回实灌点数（没选 / 已到修炼上限 / 曲线缺这一层 0）
--
-- 宿主契约（itemuselua.go）：
--   can_use 返回 0＝不可用（不读条、不扣件）；
--   on_use  返回 0＝成功；返回非 0＝没生效（读条期间修炼位换了 / 满了），宿主
--           作废不扣件。（绝不用 error() 拒收，否则 VM 会把脚本永久禁用。）
-----------------------------------------
require("define")

-- 能不能用一个物品
function can_use(item, target)
    if not nx_exists(item) or not nx_exists(target) then
        return 0
    end
    if nx_query_property(target, "Type") ~= TYPE_PLAYER then
        return 0
    end
    local kind, level, fill, total, max_level = nx_faculty_info(target)
    if kind == 0 then
        -- 「请先选择需要修炼的武学」
        nx_sysinfo(target, TIPSTYPE_SYSTEMNO, "8013")
        return 0
    end
    if level >= max_level or fill >= total then
        -- 「武学已升至当前可修炼的最大阶层，无需再修炼」
        nx_sysinfo(target, TIPSTYPE_SYSTEMNO, "8014")
        return 0
    end
    return 1
end

-- 使用物品
function on_use(item, target)
    local applied = nx_add_faculty_fill(target, nx_int(nx_query_property(item, "PropValue")))
    if applied <= 0 then
        return 1
    end
    return 0
end

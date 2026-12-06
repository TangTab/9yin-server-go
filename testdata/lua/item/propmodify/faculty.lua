-----------------------------------------
-- @ 脚本名称: item/propmodify/faculty.lua
-- @ 脚本功能: 属性修改包道具——修为（PropModifyPack PropName=Faculty）：雪莲果
--            （本数据里叫修为丹 additem_00xx：百年 5 万 / 天山 10 万 / 20 万）、
--            鹿血、龙须糖等一族
-- @ 创建日期: 2026.12.6
-----------------------------------------
-- 路由：物品行带 PropModifyPack 且 PropName=Faculty（itempropmodify.go），不用
--       逐件登记；要改某一件的行为在 on_use 里按 ConfigID 分支。
-- 数值：取数据 item_prop_modify_static [PropModifyPack].PropValue，不写死。
--
-- 宿主接口（本仓口径，internal/script/api_cultivation.go）：
--   nx_add_faculty(target, n)   修为入账＋资源批，返回实入账（已满 / 非正数 0）
--
-- 宿主契约（itemuselua.go）：
--   can_use 返回 0＝不可用（不读条、不扣件）；
--   on_use  返回 0＝成功；返回非 0＝没生效，宿主作废不扣件。
--          （绝不用 error() 拒收，否则 VM 会把脚本永久禁用。）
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
    return 1
end

-- 使用物品
function on_use(item, target)
    local granted = nx_add_faculty(target, nx_int(nx_query_property(item, "PropValue")))
    if granted <= 0 then
        return 1
    end
    -- 「获得修为 N 点」
    nx_sysinfo(target, TIPSTYPE_SYSTEMNO, "1012", nx_int(granted))
    return 0
end

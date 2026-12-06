-----------------------------------------
-- @ 脚本名称: item/propmodify/addzhenqi.lua
-- @ 脚本功能: 属性修改包道具——当前修炼经脉的真气（PropModifyPack
--            PropName=AddZhenQi）：汇气丹（5 万）、紫灵丹、紫宸丹、真气丹、
--            鹿茸、仙芝菩提子等一族
-- @ 创建日期: 2026.12.6
-----------------------------------------
-- 路由：物品行带 PropModifyPack 且 PropName=AddZhenQi（itempropmodify.go）。
-- 数值：取数据 item_prop_modify_static [PropModifyPack].PropValue。
--
-- 「当前经脉」＝玩家属性 CurJingMai（C2S 150 设修炼的那一条）。
--
-- 占不占今日真气额度，按物品行 IsRelateValue 分（1＝关联真气上限、占额度；
-- 0 / 没有这一位＝不占）——与官方描述文案逐件对过（text/chineses desc*.idres）：
--   IsRelateValue=1   「使用后最多可增加 N 真气，会消耗当日真气额度」
--                     （紫宸丹 / 紫灵丹 / 玄灵丹 / 真气丹1000 / 特制紫宸丹 …）
--   0 / 缺            「获得 N 真气，且不消耗玩家真气上限」（汇气丹）
--                     「不会消耗当日真气额度」（紫宸丹（不关联真气上限）、
--                     真气10W（绑定不占上限））、「不受当日额度限制」（月凝紫宸丹、
--                     仙芝菩提子、（真气丹10000））、「不占用每日真气上限」（鹿茸）
--   文案与这一位不一致的写在 quota_cost 里（desc 为准）：增加 2w / 3w 真气丹
--   （zd_zq_001 / zd_zq_002，位缺、文案「会消耗当日真气额度」）。
--
-- 宿主接口（本仓口径，internal/script/api_cultivation.go）：
--   nx_add_zhenqi(target, n [, free])
--       走每秒结算 / GM zhenqi / 礼盒特殊行同一个入账口（升层、「X获得N点真气」
--       提示与帧序都在里面）；free 真值＝不占今日额度。返回实入账（没在修经脉 /
--       经脉系统不可用 / 占额度的今日额度用尽 / 已修到上限 0）
--
-- 宿主契约（itemuselua.go）：
--   can_use 返回 0＝不可用（不读条、不扣件）；
--   on_use  返回 0＝成功；返回非 0＝没生效，宿主作废不扣件。
--          （绝不用 error() 拒收，否则 VM 会把脚本永久禁用。）
-----------------------------------------
require("define")

-- 占今日额度、但物品行没写 IsRelateValue 的件（ConfigID → true）。
local quota_cost = { zd_zq_001 = true, zd_zq_002 = true }

-- 能不能用一个物品
function can_use(item, target)
    if not nx_exists(item) or not nx_exists(target) then
        return 0
    end
    if nx_query_property(target, "Type") ~= TYPE_PLAYER then
        return 0
    end
    if nx_string(nx_query_property(target, "CurJingMai")) == "" then
        -- 「当前未进行经脉修炼,不能使用该物品！」
        nx_sysinfo(target, TIPSTYPE_SYSTEMNO, "8076")
        return 0
    end
    return 1
end

-- 使用物品
function on_use(item, target)
    local value = nx_int(nx_query_property(item, "PropValue"))
    local cost = nx_int(nx_query_property(item, "IsRelateValue")) == 1 or
        quota_cost[nx_string(nx_query_property(item, "ConfigID"))] == true
    local applied = nx_add_zhenqi(target, value, not cost)
    if applied <= 0 then
        return 1
    end
    return 0
end

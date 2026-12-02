-----------------------------------------
-- @ 脚本名称: item/box/box_shp_20250210_001.lua
-- @ 脚本功能: 红包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开 / 打开后可以获得下列道具之一高级修补工具，精致月凝内修丹，气海凝神丹，宝物技能洗练券，浣洗券，小体型丹药包，门派荣誉凭证，侠恶道兑换令，纯阳符剑，奇珍兑换券。
-- 分支（随机取一）：
--   随机取一 → 随机取一：精致月凝内修丹×1; 气海凝神丹×1; 宝物技能洗炼券×1; 浣洗券×1; 侠恶道兑换令×1; 纯阳符剑×1; 奇珍兑换券×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "item_lzy_cbt_yddy001", 1 }, { "Game_growitem_5", 1 }, { "treasure_skill_reset", 1 }, { "recast_ticket_001", 1 }, { "item_mind_guanjian_001", 1 }, { "item_exchange_xm_mark_01", 1 }, { "qizhen_duihuanquan", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_shp_20250210_001", item, target, RULE)
end

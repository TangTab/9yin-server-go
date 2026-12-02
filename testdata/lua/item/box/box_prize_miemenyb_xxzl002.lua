-----------------------------------------
-- @ 脚本名称: item/box/box_prize_miemenyb_xxzl002.lua
-- @ 脚本功能: 行侠仗义赠礼（反攻）（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：需江湖名俊并且在时间：2016.8.4-2016.9.1方可打开礼包 / 行侠仗义赠礼（反攻）打开后可获得：百晓生兵录（上等）10个、五蕴伏魔品20个、紫灵丹20个，更有机会额外获得“青驴”礼花1个。
-- 分支（随机取一）：
--   随机取一 → 随机取一：百晓生兵录(上等)×10; 五蕴伏魔品×20; 紫灵丹×20
-- 各支都发：“青驴”礼花×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "box_wnhd_donkey02", 1 } },
    branches = {
        { when = "else",
          pick = { { "binglu113", 10 }, { "item_exchange_xm_mark", 20 }, { "yp_donghai_02", 20 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_prize_miemenyb_xxzl002", item, target, RULE)
end

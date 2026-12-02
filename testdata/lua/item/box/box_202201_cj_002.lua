-----------------------------------------
-- @ 脚本名称: item/box/box_202201_cj_002.lua
-- @ 脚本功能: 虎虎生威（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：打开后有几率获得如玉香袋、稀世珍宝、匿迹潜踪、小体型丹药包、纯阳符剑、百晓生兵录 / 右键打开
-- 分支（随机取一）：
--   随机取一 → 随机取一：稀世珍宝×1; 匿迹潜踪×1; 纯阳符剑×1; 百晓生兵录×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "box_power_redeem_fc", 1 }, { "kill_worldrule_003", 1 }, { "item_exchange_xm_mark_01", 1 }, { "binglu111", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_202201_cj_002", item, target, RULE)
end

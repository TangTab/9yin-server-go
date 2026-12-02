-----------------------------------------
-- @ 脚本名称: item/box/box_fc_nxjm_sl_216.lua
-- @ 脚本功能: 【少林逆修经脉】合服补偿礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右击使用。 / 打开后男性角色可获得足阳明胃经·逆行打通口诀、灵枢遗策·厉兑(逆炼)、灵枢遗策·解溪(逆炼)、灵枢遗策·足三里(逆炼)、灵枢遗策·伏兔(逆炼)、灵枢遗策·气冲(逆炼)、灵枢遗策·天枢(逆炼)；女性角色可获得足阳明胃经·逆行打通口诀、灵枢遗策·厉兑(逆炼)、灵枢遗策·解溪(逆炼)、灵枢遗策·足三里(逆炼)、灵枢遗策·伏兔(逆炼)、灵枢遗策·气冲(逆炼) / 请注意，该礼包打开后男性角色可获得打通216周天上限的经脉道具，女性角色可获得打通180周天上限的经脉道具 / 内有门派经脉逆修道具的礼包。
-- 分支（按性别）：
--   男性角色 → 足阳明胃经·逆行打通口诀×1; 灵枢遗策·厉兑(逆炼)×1; 灵枢遗策·解溪(逆炼)×1; 灵枢遗策·足三里(逆炼)×1; 灵枢遗策·伏兔(逆炼)×1; 灵枢遗策·气冲(逆炼)×1; 灵枢遗策·天枢(逆炼)×1
--   女性角色 → 足阳明胃经·逆行打通口诀×1; 灵枢遗策·厉兑(逆炼)×1; 灵枢遗策·解溪(逆炼)×1; 灵枢遗策·足三里(逆炼)×1; 灵枢遗策·伏兔(逆炼)×1; 灵枢遗策·气冲(逆炼)×1
--   男性角色 → 〔内容未公布：?〕
--   女性角色 → 〔内容未公布：?〕
require("item/box/box_runtime")

local RULE = {
    on = "sex",
    branches = {
        { when = { prop = "Sex", eq = 1 },
          grants = { { "ng_book_jm_12", 1 }, { "xueweitool_3101", 1 }, { "xueweitool_3102", 1 }, { "xueweitool_3103", 1 }, { "xueweitool_3104", 1 }, { "xueweitool_3105", 1 }, { "xueweitool_3106", 1 } },
        },
        { when = { prop = "Sex", eq = 0 },
          grants = { { "ng_book_jm_12", 1 }, { "xueweitool_3101", 1 }, { "xueweitool_3102", 1 }, { "xueweitool_3103", 1 }, { "xueweitool_3104", 1 }, { "xueweitool_3105", 1 } },
        },
        { when = { prop = "Sex", eq = 1 },
        },
        { when = { prop = "Sex", eq = 0 },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_fc_nxjm_sl_216", item, target, RULE)
end

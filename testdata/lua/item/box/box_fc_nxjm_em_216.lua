-----------------------------------------
-- @ 脚本名称: item/box/box_fc_nxjm_em_216.lua
-- @ 脚本功能: 【峨眉逆修经脉】合服补偿礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右击使用。 / 打开后男性角色可获得手太阴肺经·逆行打通口诀、灵枢遗策·少商(逆炼)、灵枢遗策·鱼际(逆炼)、灵枢遗策·太渊(逆炼)、灵枢遗策·经渠(逆炼)、灵枢遗策·列缺(逆炼)；女性角色可获得可获得手太阴肺经·逆行打通口诀、灵枢遗策·少商(逆炼)、灵枢遗策·鱼际(逆炼)、灵枢遗策·太渊(逆炼)、灵枢遗策·经渠(逆炼)、灵枢遗策·列缺(逆炼)、灵枢遗策·尺泽(逆炼) / 请注意，该礼包打开后女性角色可获得打通216周天上限的经脉道具，男性角色可获得打通180周天上限的经脉道具 / 内有门派经脉逆修道具的礼包。
-- 分支（按性别）：
--   男性角色 → 手太阴肺经·逆行打通口诀×1; 灵枢遗策·少商(逆炼)×1; 灵枢遗策·鱼际(逆炼)×1; 灵枢遗策·太渊(逆炼)×1; 灵枢遗策·经渠(逆炼)×1; 灵枢遗策·列缺(逆炼)×1
--   女性角色 → 〔内容未公布：?〕
--   女性角色 → 〔内容未公布：?〕
--   男性角色 → 〔内容未公布：?〕
require("item/box/box_runtime")

local RULE = {
    on = "sex",
    branches = {
        { when = { prop = "Sex", eq = 1 },
          grants = { { "ng_book_jm_09", 1 }, { "xueweitool_2301", 1 }, { "xueweitool_2302", 1 }, { "xueweitool_2303", 1 }, { "xueweitool_2304", 1 }, { "xueweitool_2305", 1 } },
        },
        { when = { prop = "Sex", eq = 0 },
        },
        { when = { prop = "Sex", eq = 0 },
        },
        { when = { prop = "Sex", eq = 1 },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_fc_nxjm_em_216", item, target, RULE)
end

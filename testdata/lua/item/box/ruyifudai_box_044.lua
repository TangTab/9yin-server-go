-----------------------------------------
-- @ 脚本名称: item/box/ruyifudai_box_044.lua
-- @ 脚本功能: 如意福袋（江湖武学礼包）（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：吉祥福袋活动武学奖励包 / 吉祥福袋奖励包，打开可以获得《天魔追魂刀》，《游龙剑法》，《疯魔乱棍》，《傲雪凌霜掌》，《雪斋剑法》，《玲珑骰》，《永字八法》，《陪风刀诀》其中一个。
-- 分支（随机取一）：
--   随机取一 → 随机取一：游龙剑法×1; 疯魔乱棍×1; 雪斋剑法×1; 玲珑骰×1; 陪风刀诀×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "gujxjmj_CS_jh_jsjf", 1 }, { "gujxjmj_CS_jh_fmzf", 1 }, { "gujxjmj_CS_jh_hyjf", 1 }, { "item_khd_llt", 1 }, { "gujxjmj_CS_jy_dqd", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("ruyifudai_box_044", item, target, RULE)
end

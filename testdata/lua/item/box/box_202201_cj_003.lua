-----------------------------------------
-- @ 脚本名称: item/box/box_202201_cj_003.lua
-- @ 脚本功能: 虎虎生威（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：打开后有几率获得武学宝盒、稀世珍宝、打造台兑换凭证、奇珍兑换券*5、匿迹潜踪（一天）*2、高级修补工具*5、小体型丹药包（一天）*2 / 右键打开
-- 分支（随机取一）：
--   随机取一 → 随机取一：武学宝盒×1; 稀世珍宝×1; 打造台兑换凭证×1; 奇珍兑换券×5; 匿迹潜踪×2; 高级修补工具×5
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "box_daily_skill", 1 }, { "box_power_redeem_fc", 1 }, { "equip_duihuan_002", 1 }, { "qizhen_duihuanquan", 5 }, { "kill_worldrule_003", 2 }, { "fixitem_004", 5 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_202201_cj_003", item, target, RULE)
end

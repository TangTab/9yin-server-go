-----------------------------------------
-- @ 脚本名称: item/box/box_chaoswar_week_05.lua
-- @ 脚本功能: 江湖共斗每周目标奖励5（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：打开礼包需玩家为江湖名俊 / 侠士成功达成群锋问武每周目标，祝侠士再创辉煌。 / 包裹内容：修为丹药4万，修为灌注丹药4万，真气丹药4万，帮派古币1~4个，五蕴伏魔品2个，同时有概率获得宝物礼盒，打造台，金丝粉，玄玉粉 / 帮派古币：可以用兑换武学礼盒，武学礼盒包含武学书页和对应招式灌注丹药，目前可兑换醉八仙、南洋拳法、面目全非脚。 / 包裹获得途径：群锋问武战场每周目标达成奖励
-- 分支（随机取一）：
--   随机取一 → 随机取一：感恩礼袋打造台奖励（打造台）×1; 金丝粉×1; 玄玉粉×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "ganenlidai_box_007", 1 }, { "equip_tihuan_501", 1 }, { "equip_tihuan_601", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_chaoswar_week_05", item, target, RULE)
end

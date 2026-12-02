-----------------------------------------
-- @ 脚本名称: item/box/box_ergzz_taskprize.lua
-- @ 脚本功能: 恶人谷之战任务奖励（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开 / 好礼赠豪杰，其中内含精致月凝内修丹*2、紫灵丹*5、五蕴伏魔品*5，更有机会获得“打造台锦盒”、武学宝盒、二星风物志兑换凭证、金丝粉、玄玉粉。
-- 分支（随机取一）：
--   随机取一 → 随机取一：【打造台】锦盒×1; 武学宝盒×1; 二星风物志兑换凭证×1; 金丝粉×1; 玄玉粉×1
-- 各支都发：精致月凝内修丹×2; 紫灵丹×5; 五蕴伏魔品×5
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "item_lzy_cbt_yddy001", 2 }, { "yp_donghai_02", 5 }, { "item_exchange_xm_mark", 5 } },
    branches = {
        { when = "else",
          pick = { { "box_hd_dzt", 1 }, { "box_daily_skill", 1 }, { "tab_card_002", 1 }, { "equip_tihuan_501", 1 }, { "equip_tihuan_601", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_ergzz_taskprize", item, target, RULE)
end

-----------------------------------------
-- @ 脚本名称: item/box/box_wnhd_zxdt05_a.lua
-- @ 脚本功能: 智力答题第五重礼盒（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键使用打开 / 智力答题第五重奖励礼盒，使用后江湖名俊玩家可获得答题令*3，更有机会获得：翠玉内修丹、混元易筋丹、青元丹、地黄丹、镇心理气丸、仙芝菩提丹、紫灵丹、侠客令、行脚令、战场积分令牌、五蕴伏魔品
-- 分支（随机取一）：
--   随机取一 → 随机取一：翠玉内修丹×1; 混元易筋丹×1; 青元丹×1; 镇心理气丸×1; 仙芝菩提丹×1; 紫灵丹×1; 侠客令×1; 行脚令×1; 战场积分令牌×1; 五蕴伏魔品×1
-- 各支都发：答题令×3
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "item_20170905dt_fc_001", 3 } },
    branches = {
        { when = "else",
          pick = { { "item_lzy_smzb_yddy001", 1 }, { "faculty_event_02", 1 }, { "Faculty_item_001_fc", 1 }, { "growitem_27", 1 }, { "item_curfillvalue_guildagree_003", 1 }, { "yp_donghai_02", 1 }, { "item_Labour_Day", 1 }, { "backtown_tool", 1 }, { "battle_money001", 1 }, { "item_exchange_xm_mark", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_wnhd_zxdt05_a", item, target, RULE)
end

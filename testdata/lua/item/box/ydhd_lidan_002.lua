-----------------------------------------
-- @ 脚本名称: item/box/ydhd_lidan_002.lua
-- @ 脚本功能: 金龙蛋（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：『介绍』来自西域的异宝·金龙蛋，持有此蛋可开启砸蛋有礼小游戏 / 『奖励』通过小游戏砸开礼蛋有机会获得，幸运符、雪莲果、易筋丹、气海凝神丹、稀有药物、开光材料、金丝粉、玄玉粉、打造台、出尘衫等大量奖励 / 『获得方式』通过战场、踢馆、禁地等有机会获得 / 鼠标右键点击打开选蛋界面
-- 分支（随机取一）：
--   随机取一 → 随机取一：幸运符×1; 雪莲果×1; 易筋丹×1; 气海凝神丹×1; 金丝粉×1; 玄玉粉×1; 感恩礼袋打造台奖励（打造台）×1
-- 各支都发：踢馆×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "box_drop_tianlunsi_week_08", 1 } },
    branches = {
        { when = "else",
          pick = { { "item_exchange_zd", 1 }, { "additem_0011", 1 }, { "CurFillValue_item_001_fc", 1 }, { "Game_growitem_5", 1 }, { "equip_tihuan_501", 1 }, { "equip_tihuan_601", 1 }, { "ganenlidai_box_007", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("ydhd_lidan_002", item, target, RULE)
end

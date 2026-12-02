-----------------------------------------
-- @ 脚本名称: item/box/box_guildcity_shp_card_15d.lua
-- @ 脚本功能: 15天武器风物志奖励（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：打开后可以获得以下道具的其中一个：金环银锋刺（15天），盘龙两刃枪（15天），霜花斩铁刀（15天），紫风错金剑（15天），雁翼连环刀（15天），青辉映雪剑（15天），亮银虬龙棒（15天），云纹拨影环（15天） / 右键点击打开
-- 分支（随机取一）：
--   随机取一 → 随机取一：盘龙两刃枪（15天）×1; 霜花斩铁刀（15天）×1; 紫风错金剑（15天）×1; 雁翼连环刀（15天）×1; 青辉映雪剑（15天）×1; 亮银虬龙棒（15天）×1; 云纹拨影环（15天）×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "card_item_10494", 1 }, { "card_item_10495", 1 }, { "card_item_10496", 1 }, { "card_item_10497", 1 }, { "card_item_10498", 1 }, { "card_item_10499", 1 }, { "card_item_10500", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_guildcity_shp_card_15d", item, target, RULE)
end

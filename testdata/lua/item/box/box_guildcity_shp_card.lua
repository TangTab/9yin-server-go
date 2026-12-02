-----------------------------------------
-- @ 脚本名称: item/box/box_guildcity_shp_card.lua
-- @ 脚本功能: 永久武器风物志奖励（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：打开后可以获得以下道具的其中一个：金环银锋刺，盘龙两刃枪，霜花斩铁刀，紫风错金剑，雁翼连环刀，青辉映雪剑，亮银虬龙棒，云纹拨影环 / 右键点击打开
-- 分支（随机取一）：
--   随机取一 → 随机取一：盘龙两刃枪×1; 霜花斩铁刀×1; 紫风错金剑×1; 雁翼连环刀×1; 青辉映雪剑×1; 亮银虬龙棒×1; 云纹拨影环×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "card_item_10444", 1 }, { "card_item_10445", 1 }, { "card_item_10446", 1 }, { "card_item_10447", 1 }, { "card_item_10448", 1 }, { "card_item_10449", 1 }, { "card_item_10450", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_guildcity_shp_card", item, target, RULE)
end

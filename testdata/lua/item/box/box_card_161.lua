-----------------------------------------
-- @ 脚本名称: item/box/box_card_161.lua
-- @ 脚本功能: 面具礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开可获得任意风物志面具“狰狞恶面·金”、“狰狞恶面·银”、“狰狞恶面·铜”中的一种。 / 傲视江湖行，任我醉逍遥。 / 面具礼包
-- 分支（随机取一）：
--   随机取一 → 随机取一：狰狞恶面·银×1; 狰狞恶面·铜×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "card_item_10772", 1 }, { "card_item_10773", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_card_161", item, target, RULE)
end

-----------------------------------------
-- @ 脚本名称: item/box/box_card_001.lua
-- @ 脚本功能: 风物志收集卡（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开获得2000修为的青元丹一枚，并且有机会获得额外奖励：一星风物志刮刮卡、二星风物志兑换凭证、至尊风物志兑换凭证。 / 用银边镀金硬纸制作的精美卡片，里面好像还包夹着东西
-- 分支（随机取一）：
--   随机取一 → 随机取一：二星风物志兑换凭证×1; 至尊风物志兑换凭证×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "tab_card_002", 1 }, { "tab_card_001", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_card_001", item, target, RULE)
end

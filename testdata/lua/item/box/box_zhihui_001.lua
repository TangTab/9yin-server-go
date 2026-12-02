-----------------------------------------
-- @ 脚本名称: item/box/box_zhihui_001.lua
-- @ 脚本功能: 慧智的回馈（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开 / 慧智和尚对你的慷慨捐赠表示不胜感激。 / 打开后可得五谷令*1，好运的大侠还会额外获得百年雪莲果*1，打造台兑换凭证*1，五蕴伏魔品*5中的一种。
-- 分支（随机取一）：
--   随机取一 → 随机取一：雪莲果×1; 打造台兑换凭证×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "additem_0011", 1 }, { "equip_duihuan_002", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_zhihui_001", item, target, RULE)
end

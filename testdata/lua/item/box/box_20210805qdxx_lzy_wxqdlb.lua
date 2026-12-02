-----------------------------------------
-- @ 脚本名称: item/box/box_20210805qdxx_lzy_wxqdlb.lua
-- @ 脚本功能: 武侠庆典礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：精美的礼包，打开后可获得绑定的武侠庆典令牌或非绑定的武侠令牌其中的一种 / 右键点击打开
-- 分支（随机取一）：
--   随机取一 → 随机取一：武侠庆典令牌×1; 武侠令牌×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "item_20210805qdxx_lzy_wxqdlp", 1 }, { "item_20210805qdxx_lzy_wxlp", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_20210805qdxx_lzy_wxqdlb", item, target, RULE)
end

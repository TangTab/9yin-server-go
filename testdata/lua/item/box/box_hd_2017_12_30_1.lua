-----------------------------------------
-- @ 脚本名称: item/box/box_hd_2017_12_30_1.lua
-- @ 脚本功能: 新年彩蛋锦盒（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开 / 锦盒打开后随机获得新年金蛋，新年银蛋其中之一，并有机会额外获得：神秘彩蛋*1
-- 分支（随机取一）：
--   随机取一 → 随机取一：新年金蛋×1; 新年银蛋×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "box_hd_2017_12_30_3", 1 }, { "box_hd_2017_12_30_2", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_hd_2017_12_30_1", item, target, RULE)
end

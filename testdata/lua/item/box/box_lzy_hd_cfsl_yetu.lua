-----------------------------------------
-- @ 脚本名称: item/box/box_lzy_hd_cfsl_yetu.lua
-- @ 脚本功能: 野兔（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：使用后可获得野兔头*1，有机会获得野兔肉或野兔血 。 / 右击使用
-- 分支（随机取一）：
--   随机取一 → 随机取一：野兔肉×1; 野兔血×1
-- 各支都发：野兔头×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "animal_02031", 1 } },
    branches = {
        { when = "else",
          pick = { { "item_202108_lzy_cj019", 1 }, { "item_lzy_hd_cfsl_003", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_lzy_hd_cfsl_yetu", item, target, RULE)
end

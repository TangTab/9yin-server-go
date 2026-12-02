-----------------------------------------
-- @ 脚本名称: item/box/box_shp_202266_001.lua
-- @ 脚本功能: 奇遇锦盒（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开 / 打开后可以随机获得“羽毛*1”或“蟠桃*1”。
-- 分支（随机取一）：
--   随机取一 → 随机取一：羽毛×1; 蟠桃×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "Item_cwqy_featrer", 1 }, { "Item_cwqy_taozi", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_shp_202266_001", item, target, RULE)
end

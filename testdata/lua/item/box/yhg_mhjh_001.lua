-----------------------------------------
-- @ 脚本名称: item/box/yhg_mhjh_001.lua
-- @ 脚本功能: 花种包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：里面装有什锦菊，芍药，大雪素，丁香，凤仙花种子中的一种。 / 只是一个普通的花种袋子。
-- 分支（随机取一）：
--   随机取一 → 随机取一：芍药×1; 大雪素×1; 丁香×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "taskitem_74sl", 1 }, { "yhgcjmh_003", 1 }, { "cropper_40073", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("yhg_mhjh_001", item, target, RULE)
end

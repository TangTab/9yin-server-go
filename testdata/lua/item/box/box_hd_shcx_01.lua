-----------------------------------------
-- @ 脚本名称: item/box/box_hd_shcx_01.lua
-- @ 脚本功能: 隐世高人的馈赠（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开 / 完成山河藏秀任务，经隐世高人指点后获得的奖励。里面装有雪莲五蕴包，打造台兑换凭证包，更有机会获得打造台锦盒，拓本碎片包和江湖内功残卷包。
-- 分支（随机取一）：
--   随机取一 → 随机取一：【打造台】锦盒×1; 拓本碎片包×1; 江湖内功残卷包×1
-- 各支都发：打造台兑换凭证包×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "box_hd_shcx_03", 1 } },
    branches = {
        { when = "else",
          pick = { { "box_hd_dzt", 1 }, { "box_hd_shcx_05", 1 }, { "box_2017_gpjxb_002", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_hd_shcx_01", item, target, RULE)
end

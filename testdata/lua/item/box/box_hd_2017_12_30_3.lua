-----------------------------------------
-- @ 脚本名称: item/box/box_hd_2017_12_30_3.lua
-- @ 脚本功能: 新年金蛋（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开 / 新年金蛋开启后随机获得：精致融合散*1，玄玉粉*1，打造台兑换凭证*20，其中之一
-- 分支（随机取一）：
--   随机取一 → 随机取一：精致融合散×1; 玄玉粉×1; 打造台兑换凭证×20
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "equip_newshop_601", 1 }, { "equip_tihuan_601", 1 }, { "equip_duihuan_002", 20 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_hd_2017_12_30_3", item, target, RULE)
end

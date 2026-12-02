-----------------------------------------
-- @ 脚本名称: item/box/box_gchd_cjlb01.lua
-- @ 脚本功能: 抽奖礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开 / 鼓鼓囊囊的礼包，打开有机会获得风物志礼包，马哨，轻功秘籍等珍稀物品。
-- 分支（随机取一）：
--   随机取一 → 随机取一：风物志礼包×1; 马哨×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "box_20220901_fwzlb_fc_001", 1 }, { "useitem_5nei_z2_csm", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_gchd_cjlb01", item, target, RULE)
end

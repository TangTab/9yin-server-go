-----------------------------------------
-- @ 脚本名称: item/box/box_wnhd_zqlh01.lua
-- @ 脚本功能: 中秋佳节礼盒（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开 / 精致的礼包，内有中秋月饼5个，挑战令，金元再生丹，玄灵丹5个，更有机会获得中级江湖情报和武学宝盒。
-- 分支（随机取一）：
--   随机取一 → 随机取一：中级江湖情报×1; 武学宝盒×1
-- 各支都发：中秋月饼×5; 挑战令×1; 金元再生丹×1; 玄灵丹×5
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "Item_mooncake_01", 5 }, { "tiguan_reset_item_01", 1 }, { "item_clone_damage0", 1 }, { "zhenqi_item_001", 5 } },
    branches = {
        { when = "else",
          pick = { { "TG_item_02", 1 }, { "box_daily_skill", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_wnhd_zqlh01", item, target, RULE)
end

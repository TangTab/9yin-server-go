-----------------------------------------
-- @ 脚本名称: item/box/box_mrdllb_fc_01.lua
-- @ 脚本功能: 每日登陆礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右击使用 / 使用后获得雪莲果*1，有机会获得：【奇珍】锦盒、混元易筋丹*5、武学宝盒*1的一个，另有可能获得金丝粉*1、玄玉粉*1、古谱残卷包*1中的一个 / 礼包里似乎装着很多东西，赶快打开看看！
-- 分支（随机取一）：
--   随机取一 → 随机取一：【奇珍】锦盒×1; 混元易筋丹×5
-- 各支都发：雪莲果×1; 金丝粉×1; 玄玉粉×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "additem_0011", 1 }, { "equip_tihuan_501", 1 }, { "equip_tihuan_601", 1 } },
    branches = {
        { when = "else",
          pick = { { "box_qizhenjh_fc", 1 }, { "faculty_event_02", 5 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_mrdllb_fc_01", item, target, RULE)
end

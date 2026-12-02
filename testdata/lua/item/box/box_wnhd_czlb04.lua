-----------------------------------------
-- @ 脚本名称: item/box/box_wnhd_czlb04.lua
-- @ 脚本功能: 聚宝盆（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开 / 装满礼品的聚宝盆，打开可获得充值有奖礼包（内含紫宸丹一颗，直捣黄龙两个，任意奇珍3个），并有机会获得充值有奖“奇珍礼包”（内含紫宸丹一个，金元再生丹一个，任意奇珍五个），充值有奖“灵物礼包”(不绑定）（使用可获得“江南顽猴”灵物或“闪电貂”灵物），充值有奖“霜雪骓礼包”（不绑定）（内含霜雪骓风物志一个）。
-- 分支（随机取一）：
--   随机取一 → 随机取一：充值有奖“奇珍礼包”×1; 充值有奖“灵物礼包”×1; 充值有奖“霜雪骓礼包”×1
-- 各支都发：充值有奖礼包×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "box_wnhd_czjl01", 1 } },
    branches = {
        { when = "else",
          pick = { { "box_wnhd_czlb03", 1 }, { "box_wnhd_czlb02", 1 }, { "box_wnhd_czlb01", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_wnhd_czlb04", item, target, RULE)
end

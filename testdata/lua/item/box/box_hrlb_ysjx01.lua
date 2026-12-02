-----------------------------------------
-- @ 脚本名称: item/box/box_hrlb_ysjx01.lua
-- @ 脚本功能: 隐世绝学包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开 / 装满隐世绝学的包裹，打开有机会获得以下礼盒中之一：“鸳鸯”礼盒，“九宫”礼盒，清国清城掌礼盒，求败棍法礼盒，“神风”礼盒，“霓裳”礼盒；并可获得玄冰碧火酒一壶。
-- 分支（随机取一）：
--   随机取一 → 随机取一：鸳鸯×1; “九宫”礼盒×1; 清国清城掌礼盒×1; 求败棍法礼盒×1; “神风”礼盒×1; “霓裳”礼盒×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "item_seekemperorcity_039", 1 }, { "box_sell_1010", 1 }, { "wnhd_wuxue_shibz", 1 }, { "wnhd_wuxue_qiub", 1 }, { "box_sell_1210", 1 }, { "box_sell_0710", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_hrlb_ysjx01", item, target, RULE)
end

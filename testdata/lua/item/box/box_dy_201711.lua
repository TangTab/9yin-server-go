-----------------------------------------
-- @ 脚本名称: item/box/box_dy_201711.lua
-- @ 脚本功能: 镇国奖励包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：有几率获得江湖内功残卷、古谱残卷、打造台、拓本碎片、武学宝盒、百晓生兵录（中等）、百晓生兵录（上等） / 右键点击打开
-- 分支（随机取一）：
--   随机取一 → 随机取一：感恩礼袋打造台奖励（打造台）×1; 拓本碎片×1; 武学宝盒×1; 百晓生兵录(中等)×1; 百晓生兵录(上等)×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "ganenlidai_box_007", 1 }, { "item_ng_cjbook_dh", 1 }, { "box_daily_skill", 1 }, { "binglu112", 1 }, { "binglu113", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_dy_201711", item, target, RULE)
end

-----------------------------------------
-- @ 脚本名称: item/box/box_2015sdlb_fc_001.lua
-- @ 脚本功能: 双旦佳节礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右击使用，使用后获得小棉帽*1、精致月凝内修丹*10、百年雪莲果*1、五蕴伏魔品*20、百晓生兵录（上等）*10、体型道具（活动）*2【男性角色打开获得：“豹胎易经丸（活动）”、女性角色打开获得：“孕心果露（活动）”】
-- 分支（按性别）：
--   男性角色 → 〔内容未公布：?〕
--   女性角色 → 孕心果露×1
-- 各支都发：精致月凝内修丹×10; 雪莲果×1; 五蕴伏魔品×20; 百晓生兵录(上等)×10
require("item/box/box_runtime")

local RULE = {
    on = "sex",
    base = { { "item_lzy_cbt_yddy001", 10 }, { "additem_0011", 1 }, { "item_exchange_xm_mark", 20 }, { "binglu113", 10 } },
    branches = {
        { when = { prop = "Sex", eq = 1 },
        },
        { when = { prop = "Sex", eq = 0 },
          grants = { { "size_01", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_2015sdlb_fc_001", item, target, RULE)
end

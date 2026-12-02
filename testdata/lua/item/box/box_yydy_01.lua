-----------------------------------------
-- @ 脚本名称: item/box/box_yydy_01.lua
-- @ 脚本功能: 羊羊得意礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：有机会获得百花清心丹、五蕴伏魔品宝匣、玄玉粉、改名文书、百晓生兵录（中等）中的一种，更有额外机会可获得古谱残卷礼包 / 右键点击打开
-- 分支（随机取一）：
--   随机取一 → 随机取一：百花清心丹×1; 【五蕴伏魔品】宝匣×1; 玄玉粉×1; 改名文书×1; 百晓生兵录(中等)×1
-- 各支都发：古谱残卷礼包×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "box_2017_gpjxb_003", 1 } },
    branches = {
        { when = "else",
          pick = { { "growitem_11", 1 }, { "box_xmqy_wyfmp", 1 }, { "equip_tihuan_601", 1 }, { "item_revise_7name", 1 }, { "binglu112", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_yydy_01", item, target, RULE)
end

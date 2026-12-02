-----------------------------------------
-- @ 脚本名称: item/box/box_20160927_smzb_002.lua
-- @ 脚本功能: 三盟争霸锦盒（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右击使用，使用后可获得百晓生兵录（上等）*1，有机会获得饰品包*1、【玄玉粉】锦盒、江湖内功残卷包*1、江湖武学包（12层）*1中的一个 / 三盟争霸精美锦盒。
-- 分支（随机取一）：
--   随机取一 → 随机取一：饰品包×1; 【玄玉粉】锦盒×1; 江湖内功残卷包×1
-- 各支都发：百晓生兵录(上等)×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "binglu113", 1 } },
    branches = {
        { when = "else",
          pick = { { "box_lzy_cbt_reword_card", 1 }, { "box_fc_bdxuanyufen", 1 }, { "box_2017_gpjxb_002", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_20160927_smzb_002", item, target, RULE)
end

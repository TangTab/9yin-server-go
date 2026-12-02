-----------------------------------------
-- @ 脚本名称: item/box/box_guildwar_difen_big_06.lua
-- @ 脚本功能: 白银3（700~899）（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：打开礼包需玩家为江湖名俊 / 在砥锋大会比拼中，本次砥锋赛季的赛季结束时处于丹武宗师（天阶）段的帮会获得的奖励。 / 注：仅在当赛季至少参与过6天砥锋大会的帮众才会获得此奖励 / 道具作用：打开获得砥锋秘本*960，雪莲丹*70，混元易筋丹*30，有概率获得江湖内功残卷，拓本碎片，打造台，古谱残卷 / 道具获得途径：砥锋大会赛季奖励
-- 分支（随机取一）：
--   随机取一 → 随机取一：拓本碎片×1; 感恩礼袋打造台奖励（打造台）×1
-- 各支都发：砥锋秘本×960; 雪莲丹×70; 混元易筋丹×30
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "item_guildwar_difeng_000", 960 }, { "additem_0020", 70 }, { "faculty_event_02", 30 } },
    branches = {
        { when = "else",
          pick = { { "item_ng_cjbook_dh", 1 }, { "ganenlidai_box_007", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_guildwar_difen_big_06", item, target, RULE)
end

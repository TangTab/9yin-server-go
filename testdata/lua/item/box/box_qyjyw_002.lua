-----------------------------------------
-- @ 脚本名称: item/box/box_qyjyw_002.lua
-- @ 脚本功能: 乔超的礼物（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：（右键点击打开） / 帮乔超完成了多年的心愿，不管是赢是输总是一份心意，打开看看吧。
-- 分支（按模板行 @CompensateItemRec）：
--   判不了：19 Func 56 = 2（条件 18658） → 《征子》（二）×1
--   判不了：19 Func 56 <> 3（条件 18659） → 〔内容未公布：qy_huabei_02〕
-- 条件值宿主读不到时取第 1 支（fallback = 0）
require("item/box/box_runtime")

local RULE = {
    on = "data",
    fallback = 0,
    branches = {
        { when = { unk = "19 Func 56 = 2" },
          grants = { { "qpitem_10054", 1 } },
        },
        { when = { unk = "19 Func 56 <> 3" },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_qyjyw_002", item, target, RULE)
end

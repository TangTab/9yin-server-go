-----------------------------------------
-- @ 脚本名称: item/box/box_201912dy_qy01.lua
-- @ 脚本功能: 拓本碎片礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：打开后可随机获得噬魔散、叫花鸡、女儿红、噬魔散、竹叶青中的一种 / 右键点击打开
-- 分支（随机取一）：
--   随机取一 → 随机取一：噬魔散×2; 叫花鸡×1; 女儿红×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "Item_qygp_tjq_000", 2 }, { "caiyao10020", 1 }, { "Item_qygp_lzs_000", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_201912dy_qy01", item, target, RULE)
end

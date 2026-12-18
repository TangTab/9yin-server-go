// gmcomplete.js —— GM 命令表与补全（纯逻辑，无 DOM；jstest/gmcomplete_test.mjs
// 直接测）。命令表口径 = world echo gm 族（internal/fssoloworld/gmcmd.go 及各
// gm*.go 的 usage 行）；命令名集合由 gmpanel/gmcatalog_test.go 与 gmcmd.go 的
// case 列表双向钉对——那边加命令这边不补，测试即红。
//
// 参数位规格（args 数组，一位一项）：
//   {kind:"who"}                      目标角色（在线名单过滤）
//   {kind:"enum", options:[[值,说明]…]}
//   {kind:"sub", options:{值:{label, args:[…]}}}  子动作：决定后续参数
//   {kind:"anyOf", of:[规格…]}        多种取法并列
//   {kind:"number"|"text"|"item"|"rest"|"scene", hint}  自由参数（只给提示）
//   optional:true                     可省略的位
(function () {
  "use strict";

  const WHO = { kind: "who" };
  const ENUM = (options) => ({ kind: "enum", options });
  const SUB = (options) => ({ kind: "sub", options });
  const ANY = (...of) => ({ kind: "anyOf", of });
  const NUM = (hint, min, max) => ({ kind: "number", hint, min, max });
  const TEXT = (hint) => ({ kind: "text", hint });
  const REST = (hint) => ({ kind: "rest", hint });
  const OPT = (spec) => Object.assign({ optional: true }, spec);
  const SCENE = { kind: "scene" };
  const ITEM = { kind: "item", hint: "物品 configID（可用 gm items 检索）" };

  // 词表（表单页与补全共用一份）。hp / mp / parry 设的是存档里的上限白板（基础位），
  // 实际上限＝基础位＋加成位——读数看 gm state。
  const PROPS = [["str", "臂力"], ["dex", "身法"], ["ing", "内息"], ["spi", "罡气"], ["sta", "体魄"], ["hp", "气血上限（白板）"], ["mp", "内力上限（白板）"], ["parry", "招架耐力上限（白板）"], ["money", "碎银"], ["official", "官银"], ["gold", "黄金"]];
  const RATIO_KEYS = [["act", "演武收益"], ["livepoint", "历练转化速度"], ["faculty", "内修转化"], ["zhenqi", "真气获取"], ["respawn", "怪物重生间隔"], ["drop", "怪物掉落"]];
  // world equiptmpl.go：武器 ItemType（60501 家族）/ 防具八部位 / 制作口径
  const WEAPONS = [["101", "单刀"], ["102", "单剑"], ["103", "匕首"], ["104", "双刀"], ["105", "双剑"], ["106", "双刺"], ["107", "长棍"], ["108", "短棍"], ["122", "重剑"]];
  const ARMORS = [["helmet", "帽子"], ["amulet", "项链"], ["cloth", "衣服"], ["pants", "裤子"], ["leg", "绑腿"], ["shoes", "鞋子"], ["ear", "耳环"], ["ring", "戒指"]];
  const CRAFTERS = [["cook", "厨师口径"], ["smith", "铁匠口径"]];
  const RATIO_VALUE = ANY(ENUM([["reset", "回 env 缺省"]]), NUM("倍率 0.001–1000", 0.001, 1000));

  const COMMANDS = [
    { name: "ratio", target: false, usage: "gm ratio [key [倍率|reset]]", desc: "全服倍率读 / 设（演武 / 历练转化 / 内修 / 真气 / 怪物重生间隔 / 怪物掉落）；裸命令列全部，热值重启回 env", args: [ENUM(RATIO_KEYS), RATIO_VALUE] },
    { name: "loot", target: false, usage: "gm loot [normal|always|off|reset]", desc: "怪物掉落策略热切（normal 适中偏保守 / always 必掉 / off 关闭 / reset 回 env 缺省）", args: [ENUM([["normal", "适中偏保守"], ["always", "必掉"], ["off", "关闭"], ["reset", "回 env 缺省"]])] },
    { name: "state", usage: "gm state <who>", desc: "读角色状态快照（内存实际值：五维总量 / 当前血蓝怒气 / 战斗面板 / 货币 / 场景坐标 / 武学）", args: [WHO] },
    { name: "set", usage: "gm set <who> <prop> <value>", desc: "热改角色属性（0x10 单属性帧即时生效；白名单属性）", args: [WHO, ENUM(PROPS), NUM("数值 ≥ 0", 0)] },
    { name: "money", usage: "gm money <who> <value>", desc: "设置碎银（CapitalType1）", args: [WHO, NUM("数额 ≥ 0", 0)] },
    { name: "tp", usage: "gm tp <who> <x> <y> <z> [orient]", desc: "场景内瞬移（0x1F LocationFrame）", args: [WHO, NUM("x"), NUM("y"), NUM("z"), OPT(NUM("朝向 弧度，缺省 1"))] },
    { name: "msg", usage: "gm msg <who> <msgId> [intArgs…]", desc: "自定义帧探针（数值寻址 mXXX）", args: [WHO, NUM("msgId 256–100000", 256, 100000), REST("int 参数，空格分隔")] },
    { name: "view", usage: "gm view <who> <40|41|43|46>", desc: "重发视图", args: [WHO, ENUM([["40", "武学"], ["41", "普攻"], ["43", "内功"], ["46", "轻功"]])] },
    { name: "skill", usage: "gm skill <who> list | cap <configID> <n> | learn <套路> [层数|max]", desc: "招式修炼上限：读数（行号 / 层 / 上限）/ 设成任意值（页 / 篇书逐页抬的同一个值，不夹曲线满层）；learn 整套学会一套套路（已学的改到指定层）", args: [WHO, SUB({
      list: { label: "读数：已学招式的层与上限（行号 = View40 行）", args: [] },
      cap: { label: "设修炼上限（1–999 任意值，不能低于当前层）", args: [TEXT("已学招式 configID"), NUM("上限 1–999", 1, 999)] },
      learn: { label: "整套学会一套套路（没学的新学、已学的改到指定层；伴生隐藏招跟主招）", args: [TEXT("套路键或显示名（gm bot taolus 列全部套路；random 摇一套）"), OPT(ANY(NUM("层数 ≥ 1"), ENUM([["max", "各招满层"]]))) ] },
    })] },
    { name: "neigong", usage: "gm neigong <who> list | learn <configID|书名> [层数|max]", desc: "内功：读数（行号 = View43 行 / 层 / 上限 / 是否运行内功）；learn 赋予一门内功（没学的新学、已学的改到指定层，修炼上限只抬不降；不改运行内功）", args: [WHO, SUB({
      list: { label: "读数：已学内功的层与上限（行号 = View43 行；带「运行」的是当前运行内功）", args: [] },
      learn: { label: "赋予一门内功（没学的新学、已学的改到指定层；经脉开通心法不算内功）", args: [TEXT("内功 configID 或显示名（gm ngbooks 列全部内功；重名的填 configID）"), OPT(ANY(NUM("层数 ≥ 1"), ENUM([["max", "满层"]]))) ] },
    })] },
    { name: "flush", usage: "gm flush <who>", desc: "重放 ReadyFrames（帧对拍 / 客户端卡死恢复）", args: [WHO] },
    { name: "item", usage: "gm item <who> <configID> [amount] [viewID]", desc: "发放物品入包（0x19+0x18 成对推送，落档）", args: [WHO, ITEM, OPT(NUM("数量 1–9999", 1, 9999)), OPT(NUM("页 1–4", 1, 4))] },
    { name: "items", target: false, usage: "gm items <query> [viewID] [limit]", desc: "物品目录检索（行协议 configID|name|view|equipType|maxAmount）", args: [TEXT("关键字（- = 全量）"), OPT(NUM("页 0–4", 0, 4)), NUM("条数 1–300", 1, 300)] },
    { name: "bag", usage: "gm bag <who> | gm bag <who> del <view> <slot> [count]", desc: "背包：列目标背包（四个分类页的行 + 扩容包）；del 删一格——count 缺省＝整组，GM 不受「不可丢弃」拦，扩容包扩出的格子里须已无物品", args: [WHO, OPT(SUB({
      del: { label: "删一格（视图 2 道具 / 121 装备 / 123 材料 / 125 任务＝背包行，3 / 122 / 124 / 126＝扩容包）", args: [ENUM([["2", "道具页"], ["121", "装备页"], ["123", "材料页"], ["125", "任务页"], ["3", "道具扩展页"], ["122", "装备扩展页"], ["124", "材料扩展页"], ["126", "任务扩展页"]]), NUM("格"), OPT(NUM("件数（缺省＝整组）", 1))] },
    }))] },
    { name: "taolu", target: false, usage: "gm taolu <type>", desc: "定制武器招式词条的套路清单（按键|名|实 虚 怒 条数；键填 gm equiptmpl … weapon 的套路位）", args: [ENUM(WEAPONS)] },
    { name: "equiptmpl", usage: "gm equiptmpl <who> weapon <type> [cook|smith] [taolu] | armor <slot> | wrist", desc: "定制装备：60501 家族金装入装备背包并落档（铁匠带实 / 虚 / 怒三条招式词条）", args: [WHO, SUB({
      weapon: { label: "武器（带招式词条）", args: [ENUM(WEAPONS), OPT(ENUM(CRAFTERS)), OPT(TEXT("套路键（gm taolu <type> 列出）；省略＝按武器随机套路，后两条 40% / 20% 同套路"))] },
      armor: { label: "防具八部位（固定红词条）", args: [ENUM(ARMORS)] },
      wrist: { label: "护腕（徒手 / 暗器招式口径）", args: [] },
    })] },
    { name: "build", usage: "gm build <who> info <view> <slot> | setrule <view> <slot> <规则号> | reset <view> <slot> | heads <configID>", desc: "装备开光：看行（次数 / 链头 / 当前步 / 可选链头 / 可用的减免券）/ 定链头（清开光态）/ 重新定链头 / 列可选链头", args: [WHO, SUB({
      info: { label: "看开光态", args: [ENUM([["1", "身上（slot＝部位槽）"], ["121", "装备背包页"]]), NUM("格 / 部位槽")] },
      setrule: { label: "改到指定规则（equip_prop_rule.ini 节号）并清掉开光出来的词条", args: [ENUM([["1", "身上（slot＝部位槽）"], ["121", "装备背包页"]]), NUM("格 / 部位槽"), NUM("规则号")] },
      reset: { label: "重新定链头（清开光态）", args: [ENUM([["1", "身上（slot＝部位槽）"], ["121", "装备背包页"]]), NUM("格 / 部位槽")] },
      heads: { label: "列这件模板能用的链头（职业 / 首步池 / 材料）", args: [TEXT("装备 configID")] },
    })] },
    { name: "treasure", usage: "gm treasure <who> give <configID> [n] | open <view> <slot> <1|2|3> | huohuan [n] | info <view> <slot> | reroll <view> <slot> | window <1|2|3|4>", desc: "异宝：发放 / 火浣台 / 看行 / 重掷 / 开窗", args: [WHO, SUB({
      give: { label: "发放宝物（入包掷词条）", args: [TEXT("宝物 configID"), OPT(NUM("个数"))] },
      open: { label: "开火浣台窗（指定格）", args: [NUM("view"), NUM("slot"), ENUM([["1", "精炼"], ["2", "重制"], ["3", "洗炼"]])] },
      window: { label: "开火浣台窗（免格位）", args: [ENUM([["1", "精炼"], ["2", "重制"], ["3", "洗炼"], ["4", "兑换"]])] },
      huohuan: { label: "发火浣台", args: [OPT(NUM("个数"))] },
      info: { label: "看行", args: [NUM("view"), NUM("slot")] },
      reroll: { label: "重掷", args: [NUM("view"), NUM("slot")] },
    })] },
    { name: "attire", usage: "gm attire <who> list | collect <configID> [n] | grantall | bind <uid> <configID> | unbind <uid>", desc: "梳妆阁图纸：看件 / 收藏 / 全收藏 / 绑定 / 解绑", args: [WHO, SUB({
      list: { label: "看身上的件与图纸", args: [] },
      collect: { label: "收藏一张（改格 OWN / ACTIVE；存量号补收藏用）", args: [TEXT("图纸 configID"), OPT(NUM("件数 1..9999", 1))] },
      grantall: { label: "本性别图纸全部收藏（整表重推）", args: [] },
      bind: { label: "绑图纸（同 692 校验：要收藏过；重推行与外观）", args: [TEXT("件 uid（UniqueID）"), TEXT("图纸 configID")] },
      unbind: { label: "解绑", args: [TEXT("件 uid（UniqueID）")] },
    })] },
    { name: "card", usage: "gm card <who> list | grantall | equip <卡号> | unequip [卡号] | give <卡号> | hair <卡号> | push", desc: "风物志卡牌：看收集 / 一键全收集 / 穿脱 / 发卡牌道具（与服饰分开的头发跟着发图纸）/ 只发头发图纸 / 重推记录表", args: [WHO, SUB({
      list: { label: "看收集与穿戴", args: [] },
      grantall: { label: "一键全收集（CardRec 位图重推）", args: [] },
      equip: { label: "穿戴（未收集先收集）", args: [NUM("卡号 ≥ 1", 1)] },
      unequip: { label: "脱（缺省全脱）", args: [OPT(NUM("卡号 ≥ 1", 1))] },
      give: { label: "发卡牌道具入包（持有即解锁；与服饰分开的头发跟着发图纸）", args: [NUM("卡号 ≥ 1", 1)] },
      hair: { label: "只发头发图纸（与服饰分开的那类卡；按这个号的性别）", args: [NUM("卡号 ≥ 1", 1)] },
      push: { label: "活对象上重建四张记录表", args: [] },
    })] },
    { name: "fashion", usage: "gm fashion <who> list | grantall | wear <configID> | unequip [槽|属性名] | push", desc: "身份装 / 时装：看栏位与激活集 / 一键全激活 / 手工穿脱 / 重推 FashionSuitRec", args: [WHO, SUB({
      list: { label: "看栏位与激活集", args: [] },
      grantall: { label: "一键全激活（FashionSuitRec 重推）", args: [] },
      wear: { label: "穿戴（背包有件穿上，没有造件）", args: [TEXT("服装 configID（equipment.ini 节名）")] },
      unequip: { label: "卸下（缺省全卸）", args: [OPT(TEXT("槽 16–19 / 40–43 或 Suit / FashionCoat…"))] },
      push: { label: "重建 FashionSuitRec", args: [] },
    })] },
    { name: "qinggong", usage: "gm qinggong <who> learn <id>|all | active <id> | forget <id> | cap <id> <n> | info", desc: "大轻功：学会 / 激活 / 遗忘 / 设修炼上限 / 读数（两池与链状态）", args: [WHO, SUB({
      learn: { label: "学会（追加 View46 行；被动再进 ActiveQGSkillRec，首个高阶补 QingGongRec 六行）", args: [ANY(TEXT("实例 configID（QG_JH_*）"), ENUM([["all", "目录全学"]]))] },
      active: { label: "激活（同 217 子令 1）", args: [TEXT("实例 configID")] },
      forget: { label: "遗忘（同 217 子令 7，只受理 CanDelete=1）", args: [TEXT("类别 qinggong_*")] },
      cap: { label: "设修炼上限（页书逐页抬的那个值；改之前学会的实例按静态满层，用它补）", args: [TEXT("已学实例 configID"), NUM("上限 1–目录静态满层", 1)] },
      info: { label: "读数：已学 / 层 / 激活 / 两池 / 链状态", args: [] },
    })] },
    { name: "yufeng", usage: "gm yufeng <who> <on|off>", desc: "御风：on 走道具两段流（读条→蓄力，完成仍要客户端 249）/ off 清御风", args: [WHO, ENUM([["on", "起跑两段流"], ["off", "清御风（3s 急降宽限）"]])] },
    { name: "mount", usage: "gm mount <who> <list | give <坐骑号> [天数] | select <坐骑号> | unselect <坐骑号> | ride | dismount | forget <坐骑号>>", desc: "新坐骑：拥有行 / 勾选 / 上下马 / 删行（上马走 266[4] 同一条链）", args: [WHO, SUB({
      list: { label: "读数：拥有行 / 勾选 / 骑乘态", args: [] },
      give: { label: "直接落拥有行（绕过道具；缺省永久）", args: [NUM("坐骑号（new_ride.ini 节名）"), OPT(NUM("天数（缺省 -99 永久）"))] },
      select: { label: "勾选（同 266[2]）", args: [NUM("坐骑号")] },
      unselect: { label: "取消勾选", args: [NUM("坐骑号")] },
      ride: { label: "上马（含闸门：已学骑术 / 勾选且有时效 / 冷却）", args: [] },
      dismount: { label: "强制下马（完整下马帧组）", args: [] },
      forget: { label: "删行（0x12＋后续行重发）", args: [NUM("坐骑号")] },
    })] },
    { name: "vip", usage: "gm vip <who> [mingjun|jingxiu] [days 1-3650|off]", desc: "名俊 / 精修：裸命令读两型到期 / 剩余 / 累计；带型与天数＝开通续期，off＝关闭（落档并推 vip_info_rec 改格）", args: [WHO, OPT(ENUM([["mingjun", "江湖名俊"], ["jingxiu", "精修"]])), OPT(ANY(NUM("天数 1–3650", 1, 3650), ENUM([["off", "关闭"]]))) ] },
    { name: "mail", usage: "gm mail <who> <title> <content> [itemConfig[:amount]]", desc: "GM 系统邮件（下划线转空格；离线走 store 投递）", args: [WHO, TEXT("标题（_ 转空格）"), TEXT("正文（_ 转空格）"), OPT(TEXT("附件 configID[:数量]，- = 无"))] },
    { name: "dummy", usage: "gm dummy <who> [hp|clear] [count]", desc: "面前生成训练木桩 / 清除", args: [WHO, ANY(NUM("血量 ≥ 1", 1), ENUM([["clear", "清除全部"]])), OPT(NUM("数量", 1, 20))] },
    { name: "relive", usage: "gm relive <who>", desc: "倒地（重伤 / 休克）的人立即起身：血 / 淤血线回满，休克起身后蓝也回满", args: [WHO] },
    { name: "weather", usage: "gm weather <who> [key | set <key> | roll | list | status | auto [秒|off]]", desc: "场景天气（<who> 所在场景）：裸命令看当前档与下次轮换；key / set 切档（list 列全目录）；roll 立刻随机换一档；auto 改自动轮换的间隔秒数（缺省 1800＝半小时一次，off＝固定晴天；热值重启回 env）", args: [WHO, OPT(ANY(SUB({
      set: { label: "切到指定天气（键见 list）", args: [TEXT("天气键")] },
      roll: { label: "立刻随机换一档", args: [] },
      list: { label: "列全目录（键 / 中文 / 类型 / 特效 / 时段）", args: [] },
      status: { label: "当前档 / 下次轮换 / 轮换间隔", args: [] },
      auto: { label: "自动轮换间隔（缺省 1800）", args: [ANY(NUM("间隔秒 1–86400", 1, 86400), ENUM([["off", "固定晴天"]]))] },
    }), TEXT("天气键")))] },
    { name: "chat", usage: "gm chat <who> [say [频道] <文本…> | mute [分钟|off] | range [米]]", desc: "聊天：裸命令看禁言 / 频率 / 可视半径；say 让 <who> 说话（0x1A 说话帧，投同场景的人：频道 1 附近（可视半径内）/ 2 场景 / 3 私聊 / 4 队伍 / 9 世界，缺省 1；下划线转空格）；mute 禁言 / 解禁；range 附近频道可视半径（0＝不限）", args: [WHO, OPT(SUB({
      say: { label: "代说（0x1A 说话帧）", args: [REST("[频道] 文本（首位数字＝频道：1 附近 / 2 场景 / 3 私聊 / 4 队伍 / 9 世界；下划线转空格）")] },
      mute: { label: "禁言 / 解禁", args: [ANY(NUM("分钟 1–1440", 1, 1440), ENUM([["off", "解禁"]]))] },
      range: { label: "附近频道可视半径", args: [OPT(NUM("米 0–100000（0＝不限）", 0, 100000))] },
    }))] },
    { name: "shop", usage: "gm shop <who> [open <shopID> | info <shopID> | find <configID 子串> | exchange <兑换号>]", desc: "NPC 商店：open 给 <who> 开任意店铺窗（不必走到 NPC）；info 列货架（货架序｜页｜格｜物品｜币种｜单价｜兑换号）；find 按物品 configID 子串找卖它的店；exchange 看一条兑换定义（消耗物品 / 货币 / 条件 / 配置串）", args: [WHO, OPT(SUB({
      open: { label: "给 <who> 开店铺窗（View61）", args: [TEXT("店铺 ShopID（info / find 可查）")] },
      info: { label: "列货架（至多 60 品）", args: [TEXT("店铺 ShopID")] },
      find: { label: "按物品找店（至多 30 条）", args: [TEXT("物品 configID 子串")] },
      exchange: { label: "看兑换定义", args: [NUM("兑换号（shop.ini 第 8 列 / 兑换表节名）", 1)] },
    }))] },
    { name: "body", usage: "gm body <who> [status | set <体型 1-6> [体型值] | size <-100..0> | reset | list]", desc: "小体格：裸命令看体型 / 体型值 / 缩放 / 收起的装备；set 直接变体型（1 女 2 男 3 萝莉 4 正太 5 御姐 6 壮汉，须与性别同奇偶；不耗药，成人装备收起、换新体型套装）；size 改体型值（越小越小，-100..0）；reset 回常服（收起的装备穿回）；list 列全部体型药", args: [WHO, OPT(SUB({
      status: { label: "读数", args: [] },
      set: { label: "直接变体型（不耗药）", args: [NUM("体型 1–6", 1, 6), OPT(NUM("体型值 -100..0", -100, 0))] },
      size: { label: "改体型值（越小越小）", args: [NUM("-100..0", -100, 0)] },
      reset: { label: "回常服体型（收起的装备穿回）", args: [] },
      list: { label: "列全部体型药", args: [] },
    }))] },
    { name: "chest", usage: "gm chest <who> [spawn [模板ID] | near [米]]", desc: "野外开箱：面前生成一只宝箱（缺省镀银宝箱 BoxNpc10006，一次性；点它开箱——开盖、掉落窗、拾空消失）/ 列出附近的宝箱（坐标可配合 gm tp 过去）", args: [WHO, OPT(SUB({
      spawn: { label: "面前生成宝箱（点它开箱）", args: [OPT(TEXT("宝箱模板ID（BoxNpc…，缺省 BoxNpc10006）"))] },
      near: { label: "列附近的宝箱（名｜configID｜距离｜坐标｜状态｜刷新）", args: [OPT(NUM("半径 米", 1, 10000))] },
    }))] },
    { name: "life", usage: "gm life <who> [status | learn <职业> | giveup <职业> | exp <职业> <熟练度> | level <职业> <等级> | ene <体力> | node <采集点ID> | near [米]]", desc: "生活职业：读数（职业 / 等级 / 熟练度 / 体力）；直接学会或放弃职业（不花学费、不弹确认窗；工具用 gm item 发）；加熟练度 / 设等级 / 设体力；面前生成一个采集点（矿 kuangshi_1001npc01、树 tre_1001npc01、鱼群 fishnpc10001…）/ 列出附近的采集点", args: [WHO, OPT(SUB({
      status: { label: "读数：职业｜等级｜熟练度 / 本级需求、体力", args: [] },
      learn: { label: "直接学会职业（不走拜师）", args: [TEXT("职业：sh_kg 矿工 / sh_yf 渔夫 / sh_qf 樵夫 / sh_nf 农夫 / sh_lh 猎户 / sh_tj 铁匠 …")] },
      giveup: { label: "放弃职业", args: [TEXT("职业 sh_…")] },
      exp: { label: "加熟练度（到本级上限为止）", args: [TEXT("职业 sh_…"), NUM("熟练度", 1, 1000000)] },
      level: { label: "设职业等级", args: [TEXT("职业 sh_…"), NUM("等级", 1, 11)] },
      ene: { label: "设体力", args: [NUM("体力 0..100", 0, 100)] },
      node: { label: "面前生成采集点（点它采集）", args: [OPT(TEXT("采集点ID（缺省 kuangshi_1001npc01 铁矿）"))] },
      near: { label: "列附近的采集点（名｜configID｜距离｜坐标｜剩余次数）", args: [OPT(NUM("半径 米", 1, 10000))] },
    }))] },
    { name: "jyz", usage: "gm jyz <who> [status | stage <阶段> | active <章>]", desc: "九阴志：全服阶段读数（章数 / 阶段 / 进行中的章 / 下发章数；缺省＝章数 + 1，八章全部完成）；stage 设阶段（0 回缺省；1..N 逐章完成、并重推 419）、active 设进行中的章（须等于阶段）——进程级、不落库，重开九阴志界面生效", args: [WHO, OPT(SUB({
      status: { label: "读数：章数｜阶段｜进行中章｜下发章数", args: [] },
      stage: { label: "设全服阶段（0 回缺省）", args: [NUM("阶段 0..9", 0, 9)] },
      active: { label: "设进行中的章（0 取消）", args: [NUM("章 0..8", 0, 8)] },
    }))] },
    { name: "wuji", usage: "gm wuji <who> [status | learn <武技号> | open [栏 [格数]] | reset]", desc: "武技：面板读数（已学 / 武技点 / 两栏格子 / 激活 / 穿戴记录行数）；learn 直接学会一个武技（重推 435 面板）、open 不花武技点开格（缺省两栏开满）、reset 面板复位——武学面板开着时即时生效", args: [WHO, OPT(SUB({
      status: { label: "读数：已学｜武技点｜两栏格子｜激活｜穿戴记录行数", args: [] },
      learn: { label: "学会一个武技（按武技号）", args: [NUM("武技号", 1, 9999)] },
      open: { label: "不花武技点开格", args: [OPT(NUM("栏 1|2（缺省两栏）", 1, 2)), OPT(NUM("格数（缺省开满）", 0, 24))] },
      reset: { label: "面板复位（已学回落默认清单，格子全收回）", args: [] },
    }))] },
    { name: "companion", usage: "gm companion <who> [status | follow | stop | home]", desc: "江湖伙伴：进程级的单例文档实体（不登录、不是 AI 玩家；档案取参考服 bots.json 那一条：江湖伙伴·与子偕老，回程点在成都）。读数（状态 / 场景 / 坐标 / 血蓝 / 队长 / 在队 / 观看者）；follow 带它走（同图才行）、stop 停跟随、home 送回回程点。组队走客户端：对它发 445 邀请立即入队（同图不自动跟随），带队换图自动跟随；311 踢出保留队伍；解散 / 下线它回回程点", args: [WHO, OPT(SUB({
      status: { label: "读数：状态｜场景｜坐标｜血/上限｜队长｜在队｜观看者", args: [] },
      follow: { label: "带它走（同场景才行；换队长直接顶掉）", args: [] },
      stop: { label: "停跟随（留在原地）", args: [] },
      home: { label: "送回回程点（退队 / 解散 / 下线也会自动回）", args: [] },
    }))] },
    { name: "tiguan", usage: "gm tiguan <who> [status | list | start <馆ID> | roll | stop | kill <ConfigID> | settle | leave]", desc: "踢馆（参考服自推口径、无官服样本）：入口 NPC「挑战」或 865/6 开馆 → CurGuanID / TeamCaptain → 287 INIT；roll 开轮盘（287 START）、stop 压轮盘（287 STOP＋组号，10 秒不压自动压）→ 馆主名提示、馆主与小怪现生成在馆界重心、限时表行 30 分钟；kill 记一次击杀（必须行全满足＝成功 [287,0,0]，拜服奖励箱当道具发进背包，60 秒后自动离馆）；settle 按进度判成败；leave 离馆（回出馆落点）", args: [WHO, OPT(SUB({
      status: { label: "读数：馆｜阶段｜组｜条件｜积分｜结果｜怪｜限时行｜目标进度", args: [] },
      list: { label: "列馆（馆号｜场景｜轮盘组｜馆主｜入口 NPC）", args: [] },
      start: { label: "开一局（推 INIT）", args: [NUM("馆ID（gm tiguan <who> list 列出）", 1, 999)] },
      roll: { label: "开轮盘（287 START，随机选组）", args: [] },
      stop: { label: "压轮盘（287 STOP＋组号，开打）", args: [] },
      kill: { label: "记一次击杀（不打，直接按条件行记进度）", args: [REST("ConfigID，如 bosstg01001")] },
      settle: { label: "结算（按进度判成功 / 失败；已出结果的重开结果窗）", args: [] },
      leave: { label: "离馆（撤限时行、清怪、回出馆落点）", args: [] },
    }))] },
    { name: "bot", usage: "gm bot <who> [spawn [name=<X>] [mode=follow|assist] [style=attack|defense] [n=1..5] [taolu=<套路>] [skills=<招式…>] [level=<N>] [neigong=<内功>] [nglevel=<N>] [hp=<N>] [dmg=<N>]] | clear | list | follow [<队长>] | assist [<队长>] | dismiss <名> | foe", desc: "AI 玩家：按 <who> 的档案克隆出机器人（跟随 / 陪打，同场景所有人可见；登场满血满蓝，脱战后打坐回血）；套路 / 招式 / 内功 / 层数 / 血量 / 每击伤害 / 分类可配（清单 gm bot taolus；面板「AI 玩家」子页有表单）；性别与 <who> 一致、不可配；不带子动作＝生成", args: [WHO, SUB({
      spawn: { label: "生成（不带子动作也是它）", args: [REST("选项，空格分隔：name=<名字>（下划线转空格） mode=follow|assist style=attack|defense（分类：主进攻格挡少 / 主防御格挡多，不配不格挡） n=<1..5> taolu=<键|名|random>（gm bot taolus 列出） skills=<configID|招式名,…>（只出列出的） level=<N|max> neigong=<号|名>（gm ngbooks 列出） nglevel=<N|max> hp=<血上限白板> dmg=<每击固定伤害>")] },
      clear: { label: "清除其全部机器人（下线 / 切场景时也会自动清除）", args: [] },
      list: { label: "名 | 模式 | 状态 | 血/上限 | 目标 | 坐标 | 可出招数 | 套路 | 内功 | 分类", args: [] },
      follow: { label: "切跟随（队长缺省 = <who>）", args: [OPT(WHO)] },
      assist: { label: "切陪打（跟随 + 打怪；队长缺省 = <who>）", args: [OPT(WHO)] },
      dismiss: { label: "解散单个", args: [TEXT("机器人名")] },
      foe: { label: "切对打（M2，未实现）", args: [] },
    })] },
    { name: "scene", usage: "gm scene <who> <key> [x y z [orient]]", desc: "跨场景切换（0x0C→0x0B→0x0D→0x09）；不带 key 列全部键", args: [WHO, SCENE, OPT(NUM("x")), OPT(NUM("y")), OPT(NUM("z")), OPT(NUM("orient"))] },
    { name: "clone", usage: "gm clone <who> enter <基名> <难度1-4> [x y z [朝向]] | leave | destroy | info | insts | list | anchor …", desc: "副本（禁地）：进本调试 / 生命周期 / 实例表 / 配置与门槛 / 补位表（clone_boss_spawn）", args: [WHO, SUB({
      enter: { label: "进本（建实例＋切图）", args: [TEXT("基名（clone003 等）"), NUM("难度 1–4", 1, 4), OPT(NUM("x")), OPT(NUM("y")), OPT(NUM("z")), OPT(NUM("朝向"))] },
      leave: { label: "离开回锚点（销毁实例，检查点保留）", args: [] },
      destroy: { label: "只销毁实例（紧急）", args: [] },
      info: { label: "当前实例状态（关 / 阶段 / 锚点）", args: [] },
      insts: { label: "实例表", args: [] },
      list: { label: "副本配置与各档开放门槛", args: [] },
      anchor: { label: "补位表（无摆放 Boss 的创建点）", args: [SUB({
        list: { label: "生效行清单", args: [OPT(TEXT("基名过滤"))] },
        suggest: { label: "候选（同名兄弟 / 锚对象 / 路线首点）", args: [TEXT("基名")] },
        draft: { label: "候选＋参考仓种子落覆盖层（A19 直接生效）", args: [TEXT("基名")] },
        confirm: { label: "标记已确认（只是标签）", args: [TEXT("Boss ID")] },
        unconfirm: { label: "撤确认标签", args: [TEXT("Boss ID")] },
        set: { label: "登记行（不带位置＝站位采样，须在该副本场景里）", args: [TEXT("Boss ID"), OPT(TEXT("x y z [朝向] | anchor=对象 | path=路线"))] },
        rm: { label: "删行", args: [TEXT("Boss ID")] },
        save: { label: "覆盖层落盘 clone_boss_spawn.xml＋重载", args: [] },
      })] },
    })] },
    { name: "guide", usage: "gm guide <who> <start|skip>", desc: "引导：start 初出茅庐 / skip 再战江湖", args: [WHO, ENUM([["start", "初出茅庐进引导"], ["skip", "再战江湖跳过"]])] },
    { name: "rage", usage: "gm rage <who> [sp|max [regen]] | regen <n>", desc: "怒气：设值 / 回满 / 自动回复（每秒，0 = 关）", args: [WHO, ANY(NUM("怒气值"), ENUM([["max", "回满"], ["regen", "设自动回复 / 秒"]])), OPT(NUM("自动回复 / 秒（regen 时必填）"))] },
    { name: "move", usage: "gm move <who> speed|gravity <值> | reset", desc: "移动速度 / 下落重力（纯客户端物理，重登回默认）", args: [WHO, ENUM([["speed", "移动速度"], ["gravity", "下落重力"], ["reset", "恢复默认"]]), OPT(NUM("值 0.1–100", 0.1, 100))] },
    { name: "livepoint", usage: "gm livepoint <who> [points]", desc: "发历练（1–999 点）；无参读五槽 / 修为 / 潜能", args: [WHO, OPT(NUM("点数 1–999", 1, 999))] },
    { name: "faculty", usage: "gm faculty <who> [amount]", desc: "加修为（潜能不动，夹 int32 上限）；无参读修为 / 潜能", args: [WHO, OPT(NUM("修为 1–2000000000", 1, 2000000000))] },
    { name: "offline", usage: "gm offline <who> [info|settle|start|stop]", desc: "离线江湖：化身档读数（含服务台账）/ 强制结算 / 手动收放（目标可只是化身）", args: [WHO, OPT(SUB({
      info: { label: "离线档读数＋服务台账", args: [] },
      settle: { label: "强制结算＋推 113", args: [] },
      start: { label: "跳过延时立即激活", args: [] },
      stop: { label: "拆化身（存档下场）", args: [] },
    }))] },
    { name: "holdfaculty", usage: "gm holdfaculty <who> <值>", desc: "潜能修为直设", args: [WHO, NUM("值 ≥ 0", 0)] },
    { name: "livespeed", usage: "gm livespeed <who> <0-1000>", desc: "历练转化速度加成 %（单个玩家）", args: [WHO, NUM("0–1000", 0, 1000)] },
    { name: "place", usage: "gm place <who> [0-6|auto]", desc: "风水宝地：读所处宝地 / 钉住（0 无 1 山 2 水 3 洞 4 林 5 雪 6 市；auto 解除）", args: [WHO, OPT(ENUM([["0", "0 无"], ["1", "1 山"], ["2", "2 水"], ["3", "3 洞"], ["4", "4 林"], ["5", "5 雪"], ["6", "6 市"], ["auto", "auto 解除"]]))] },
    { name: "actratio", usage: "gm actratio <who> [倍率|reset]", desc: "演武收益倍率读 / 设（与 gm ratio act 同一处值）", args: [WHO, RATIO_VALUE] },
    { name: "five", usage: "gm five <who>", desc: "读五维四来源分量", args: [WHO] },
    { name: "pk", usage: "gm pk <who> [和平|江湖]", desc: "攻击模式读 / 设（1 和平 / 2 江湖；本人、旁观者与 AI 玩家一起切）", args: [WHO, OPT(ENUM([["和平", "和平模式"], ["江湖", "江湖模式"]]))] },
    { name: "jingmai", usage: "gm jingmai <who> info | list | reset | open <经脉ID|all> | cultivate <经脉ID|-> | activate|deactivate <经脉ID> | xuewei <穴位ID…> | level <经脉ID> <周天> | actlimit <1-9> | power [实力等级|auto] | zhenqi <点数> | tonic <珍宝ID> <suiyin|yinzi> [个数] [give] | item <穴位道具ID> [give] | wujispent <点数>", desc: "经脉系统读数与测试动作", args: [WHO, SUB({
      info: { label: "读状态", args: [] },
      list: { label: "经脉列表", args: [] },
      reset: { label: "重置到建号态", args: [] },
      open: { label: "开通", args: [ANY(TEXT("经脉ID"), ENUM([["all", "全部"]]))] },
      cultivate: { label: "设修炼", args: [TEXT("经脉ID（- = 停修）")] },
      activate: { label: "激活", args: [TEXT("经脉ID")] },
      deactivate: { label: "取消激活", args: [TEXT("经脉ID")] },
      xuewei: { label: "开穴", args: [REST("穴位ID…")] },
      level: { label: "设层", args: [TEXT("经脉ID"), NUM("周天")] },
      actlimit: { label: "条数上限", args: [NUM("1–9", 1, 9)] },
      power: { label: "实力等级", args: [ANY(NUM("实力等级（钉住）"), ENUM([["auto", "自动推导"]]))] },
      zhenqi: { label: "给真气", args: [NUM("点数 1–10000000", 1, 10000000)] },
      tonic: { label: "珍宝", args: [TEXT("珍宝ID"), ENUM([["suiyin", "碎银档"], ["yinzi", "银子档"]]), OPT(NUM("个数")), OPT(ENUM([["give", "先发道具与药引钱"]]))] },
      item: { label: "穴位道具", args: [TEXT("穴位道具ID（xueweitool_*）"), OPT(ENUM([["give", "先发一件"]]))] },
      wujispent: { label: "已花武技点", args: [NUM("点数 ≥ 0", 0)] },
    })] },
    { name: "title", usage: "gm title <who> <grant|wear|unwear|remove|list|clear> [id [minutes]]", desc: "头衔授予 / 佩戴 / 卸下 / 删行 / 列举 / 清空", args: [WHO, SUB({
      grant: { label: "授予", args: [TEXT("头衔 id"), OPT(NUM("分钟"))] },
      wear: { label: "佩戴", args: [TEXT("头衔 id")] },
      unwear: { label: "卸下", args: [TEXT("头衔 id")] },
      remove: { label: "删行", args: [TEXT("头衔 id")] },
      list: { label: "列举", args: [] },
      clear: { label: "清空", args: [] },
    })] },
    { name: "origin", usage: "gm origin <who> <list|prize|get|show|why|refresh> [id]", desc: "身份读数与领奖 / 领取；why 是激活 / 领取两条表达式的逐条件读数，refresh 立刻全量重判", args: [WHO, SUB({
      list: { label: "读数", args: [] },
      prize: { label: "领奖", args: [TEXT("id")] },
      get: { label: "领取", args: [TEXT("id")] },
      show: { label: "展示", args: [TEXT("id")] },
      why: { label: "条件读数", args: [TEXT("身份号")] },
      refresh: { label: "全量重判", args: [] },
    })] },
    { name: "task", usage: "gm task <who> why <任务号> | npc <NPC> | offerable [条数] | accept <任务号> | done <任务号> | reset <任务号>", desc: "任务两道闸（接取 / 提交）的逐条件读数与测试动作", args: [WHO, SUB({
      why: { label: "逐条件读数", args: [NUM("任务号")] },
      npc: { label: "某个 NPC 绑定的任务", args: [TEXT("NPC 配置 ID")] },
      offerable: { label: "此刻能接到的任务", args: [OPT(NUM("条数"))] },
      accept: { label: "过闸接取", args: [NUM("任务号")] },
      done: { label: "直接交掉", args: [NUM("任务号")] },
      reset: { label: "回到没接过", args: [NUM("任务号")] },
    })] },
    { name: "switch", target: false, usage: "gm switch list | open <号> | close <号>", desc: "活动开关（任务条件的函数门 27；全服，无目标玩家）", args: [SUB({
      list: { label: "读数", args: [] },
      open: { label: "打开", args: [NUM("开关号")] },
      close: { label: "关闭", args: [NUM("开关号")] },
    })] },
    { name: "school", usage: "gm school <who> [join <代码> | leave [1|2|3] | guide [方式] | mark <n> | rule <n>]", desc: "门派读数与拜师 / 离开的测试动作（不带子命令＝读数）", args: [WHO, OPT(SUB({
      join: { label: "拜入门派", args: [TEXT("门派代码，如 school_shaolin")] },
      leave: { label: "离开", args: [OPT(ENUM([["1", "叛师"], ["2", "下山"], ["3", "易容"]]))] },
      guide: { label: "接离开指引链的首任务", args: [OPT(NUM("方式 1–3"))] },
      mark: { label: "置 SchoolMark", args: [NUM("值")] },
      rule: { label: "置 SchoolRuleValue", args: [NUM("值")] },
    }))] },
    { name: "ngpoint", usage: "gm ngpoint <who> [configID [level]]", desc: "内功点数：角色的逐书汇总（内功等级 + 三才等级）/ 单门计算", args: [WHO, OPT(TEXT("内功 configID，如 ng_em_005")), OPT(NUM("层"))] },
    { name: "ngbooks", target: false, usage: "gm ngbooks", desc: "内功点数计算器全目录（configID|名|门派代码|门派名|分组|阴阳太极|满层|翻倍|各层点数；面板「内功点数」页的数据源）", args: [] },
    { name: "binglu", usage: "gm binglu <who> list | set <行|名> <curLevel> <fillValue> [maxLevel] | max <行|名>", desc: "兵录读数与测试设置", args: [WHO, SUB({
      list: { label: "读数", args: [] },
      set: { label: "设置", args: [TEXT("行号或名"), NUM("当前等级"), NUM("进度"), OPT(NUM("上限（0 = 未扩充）", 0))] },
      max: { label: "升满", args: [TEXT("行号或名")] },
    })] },
    { name: "trigger", usage: "gm trigger <who> list | fire <触发器号> | reset <触发器号|*>", desc: "触发器登记面读数 / 强制触发 / 清台账", args: [WHO, SUB({
      list: { label: "读数", args: [] },
      fire: { label: "强制触发", args: [NUM("触发器号")] },
      reset: { label: "清台账", args: [ANY(NUM("触发器号"), ENUM([["*", "全部"]]))] },
    })] },
    { name: "save", usage: "gm save <who>", desc: "立即存档（0x04 落 role_state_json）", args: [WHO] },
  ];

  const byName = new Map(COMMANDS.map((c) => [c.name, c]));

  const match = (cur, value, label) => {
    if (!cur) return true;
    const c = cur.toLowerCase();
    return String(value).toLowerCase().startsWith(c) || String(label || "").toLowerCase().includes(c);
  };

  // candidates 某个参数位的候选值（anyOf 逐个取并）；自由参数只回提示。
  // need：这一位的候选依赖还没到手的数据（players / scenes），界面据此懒加载后重算。
  function candidates(spec, cur, ctx) {
    const out = { items: [], hint: "", need: "" };
    if (!spec) return out;
    if (spec.kind === "anyOf") {
      for (const s of spec.of) {
        const r = candidates(s, cur, ctx);
        out.items.push(...r.items);
        if (r.hint && !out.hint) out.hint = r.hint;
        if (r.need) out.need = r.need;
      }
      return out;
    }
    const keep = (items) => items.filter((it) => match(cur, it.value, it.search || it.label)).map((it) => ({ value: it.value, label: it.label, sub: it.sub, state: it.state }));
    switch (spec.kind) {
      case "who": {
        const seen = new Set();
        const items = [];
        for (const p of (ctx && ctx.players) || []) {
          const name = p.name || p.account;
          if (!name || seen.has(name)) continue;
          seen.add(name);
          items.push({ value: name, label: name, sub: p.account && p.account !== name ? p.account : "", search: name + " " + (p.account || ""), state: p.state });
        }
        out.items = keep(items);
        if (!(ctx && ctx.players && ctx.players.length)) out.need = "players";
        break;
      }
      case "enum":
        out.items = keep(spec.options.map(([v, l]) => ({ value: v, label: v + "  " + l, search: v + " " + l })));
        break;
      case "sub":
        out.items = keep(Object.keys(spec.options).map((k) => ({ value: k, label: k + "  " + spec.options[k].label, search: k + " " + spec.options[k].label })));
        break;
      case "scene":
        out.items = keep(((ctx && ctx.scenes) || []).map((key) => ({ value: key, label: key, search: key + " " + ((ctx && ctx.sceneName && ctx.sceneName(key)) || "") })));
        if (!out.items.length) out.need = "scenes";
        break;
      default:
        out.hint = spec.hint || "";
    }
    return out;
  }

  // suggest(line, ctx) → { open, items:[{value,label,sub,state}], usage, desc, hint, need }
  //   只看行尾（光标在末尾）；ctx = { players, scenes, sceneName }；need = 候选
  //   依赖的数据还没给（"players" / "scenes"）。open=false：这个位置没有可补的。
  function suggest(line, ctx) {
    const res = { open: false, items: [], usage: "", desc: "", hint: "" };
    const text = line || "";
    const endsSpace = !text || /\s$/.test(text);
    const toks = text.trim().split(/\s+/).filter(Boolean);
    const cur = endsSpace ? "" : toks[toks.length - 1];
    const done = endsSpace ? toks : toks.slice(0, -1);

    if (done.length === 0) {
      if ("gm".startsWith(cur.toLowerCase())) {
        res.open = true;
        res.usage = "gm <命令> <目标> [参数]";
        res.desc = "GM 命令（Tab 补全，↑↓ 选择）";
        res.items = [{ value: "gm", label: "gm", desc: "GM 命令" }];
      }
      return res;
    }
    if (done[0].toLowerCase() !== "gm") return res;
    if (done.length === 1) {
      const c = cur.toLowerCase();
      res.open = true;
      res.usage = "gm <命令> …";
      res.desc = "命令列表";
      res.items = COMMANDS.filter((cmd) => !c || cmd.name.startsWith(c)).map((cmd) => ({ value: cmd.name, label: cmd.name, desc: cmd.desc, usage: cmd.usage, target: cmd.target !== false }));
      return res;
    }
    const cmd = byName.get(done[1]);
    if (!cmd) return res;
    // 已输完的参数位逐个走过规格：sub 位按输入值切到分支的参数序列
    let seq = (cmd.args || []).slice();
    let i = 0;
    for (const t of done.slice(2)) {
      const spec = seq[i];
      if (!spec) {
        i++;
        continue;
      }
      if (spec.kind === "sub") {
        const branch = spec.options[t];
        if (!branch) return res; // 子动作不在表里：没有可补的
        seq = seq.slice(0, i).concat(branch.args || [], seq.slice(i + 1));
      } else {
        i++;
      }
    }
    const spec = seq[i];
    const got = candidates(spec, cur, ctx);
    res.open = true;
    res.usage = cmd.usage;
    res.desc = cmd.desc;
    res.items = got.items;
    res.need = got.need;
    res.hint = got.hint || (spec && spec.optional ? "（可省略）" + (spec.hint || "") : "");
    return res;
  }

  // replaceTail(line, value) 把行尾的半个词换成补全值并补一个空格。
  function replaceTail(line, value) {
    const text = line || "";
    if (!text || /\s$/.test(text)) return text + value + " ";
    const cut = text.search(/\S+$/);
    return text.slice(0, cut) + value + " ";
  }

  window.GMComplete = { COMMANDS, PROPS, RATIO_KEYS, WEAPONS, ARMORS, CRAFTERS, suggest, replaceTail, find: (name) => byName.get(name) };
})();

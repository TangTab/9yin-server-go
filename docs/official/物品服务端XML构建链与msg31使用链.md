# 物品服务端 XML 构建链与 msg31 使用链定版（2026-11-24）

> 2026-11-24 更新：构建工具已合并为统一入口 `tools/datagen`（子命令 `npc` / `item` / `skill`，
> 无参构建全部），输入收窄为两类——客户端资源解压根（`-client`）与黑金参考资源根
> `testdata/references/h001.rep`。本文中的 `tools/npcgen`、`tools/skillgen`、`tools/itemgen` 命令
> 与数据源路径是定版当时的记录；现状以 `testdata/README.md` 的「构建数据」一节为准。


> 数据源：九阴设计态表 `go2 Res/share/item`（87 档）；黑金样板
> `F:\Game\Online\9yin\BGserverCJ\Res\ini\Item`（原版 37 档）；官服抓包
> `go2 资料\初始账号登陆-完整引导-女.pcapng`（8032 线，14 次 m31）。
> 结论先行：
> 1. **物品配置按黑金格式离线构建为服务端 XML**（`tools/itemgen` →
>    `ini/Item`：22 文件 12.5 万行，其中物品 104,684 件），服务端只读产物
>    （`internal/itemdata`）。
> 2. **msg31 使用道具受理链已接入**（`internal/fssoloworld/itemuse.go`）：
>    读条流帧序与官服抓包逐字节一致；效果面已接武学书学习、钱袋两类，
>    其余按数据拒收不扣件（清单见 §六）。
> 3. 本阶段**未真机验证**——帧序只有单测对拍与官服抓包佐证。

## 一、黑金物品配置格式（样板分析）

黑金原档 `ini/Item/` 三类文件：

| 类 | 文件 | 形态 |
|---|---|---|
| 登记表 | `path_config.xml` | `<Property ID Type Path/>` 逐档登记模板文件（Type=Equipment/Weapon/material/ItemUse/Rune/mount/TaskItemUse/Taskmaterial/add_money…） |
| 模板档 | `Equipment.xml`(4,506) / `Weapon.xml`(624) / `ItemUse.xml`(1,689) / `Material.xml` / `TaskMaterial.xml` / `TaskItemUse.xml` / `Rune.xml` / `ItemMountUse.xml` / `ItemPetUse.xml` / … | 一行一件物品：`<Property ID script ItemType ArtPack LogicPack FuncPack …/>`，`script` = 逻辑类（logic_class.xml 的服务端对象类，决定 struct schema） |
| 静态包 | `ItemArtStatic.xml` / `item_logic_pack.xml` / `item_skill_static.xml` / `item_create_static.xml` / `ItemLimited.xml` / `EquipmentSet.xml`… | 物品行以整型 ID 引用的小表；**前两行是 `ID="-1"`（列序头）/`ID="0"`（列宽头）装载器元数据** |
| 类型树 | `ItemTypeList.xml` | `ID / FatherType / TextID / Desc`，根 55555（全部） |

黑金运行时读本目录（`dump_config.xml` 的道具转储清单即
`ini/Item/Equipment.xml`、`ItemUse.xml`、`Material.xml`、`Weapon.xml`…）。
`go2 Res/ini` 与 `testdata/ini` 原本都没有 Item 目录——九阴线只有设计态
`share/item/*.ini` 随客户端发布，服务端 XML 须重建。

## 二、九阴数据源与构建

构建器：`tools/itemgen`（与技能/NPC 同款数据链：离线构建 → 服务端只读产物）。

### 输入

| 类 | 源（`-in`，默认 `NINEYIN_ITEM_SRC` > `E:\Game\9yin\…\share\item` > `F:\Game\Online\9yin\9yin-server-go2\Res\share\item`） | 节数 |
|---|---|---|
| 模板 | `tool_item.ini` | 76,186（数据 76,178） |
| 模板 | `equipment.ini` | 28,856 |
| 模板 | `tool_item_hw.ini` / `giftbox.ini` | 50 / 1 |
| 静态包 | `item_func_static` / `item_logical_static` / `itemartstatic` / `item_use_skill_static` / `item_learn_skill_static` / `item_task_static` / `item_ingredient_static` / `item_prop_modify_static` / `item_seed_static` | 9 档 |
| 类型树 | 客户端 `九阴资源\resources\lua64\share\itemtype_define.lua`（`-itemtype`，缺席则不产出） | 267 常量 |

九阴与黑金同构：行携 `script`（125 个逻辑类）、`ItemType`、`ViewID`（背包
四页）与静态包引用（`FuncPack`/`LogicPack`/`ArtPack`/`UseSkillPack`/
`LearnSkillPack`/`TaskPack`/`IngredientPack`/`PropModifyPack`/`SeedPack`）；
`[-1]/[0]` 表头与黑金已发布静态包里的 `ID="-1"/"0"` 两行是同一机制。跨档
无重复 ID，合计 105,085 件。

### 产物（`ini/Item`，22 文件 125,003 行，36MB；含静态包表头行 18）

| 产物 | path_config Type | 行数 | 归档规则（优先序，`mapping.go` kindOf） |
|---|---|---|---|
| `Equipment.xml` | Equipment | 21,697 | EquipType 非武器族，或 equipment.ini 的 Equipment/ShotWeapon/FacultyPaint/FacultyBook 行 |
| `Weapon.xml` | Weapon | 6,959 | EquipType ∈ weapon/shotweapon/innerweapon |
| `Material.xml` | material | 1,631 | 背包材料页（ViewID=3） |
| `ItemUse.xml` | ItemUse | 16,322 | 其余全部（ToolItem/CardItem/WuJiItem/LifeExpBook/Bag…） |
| `Rune.xml` | Rune | 187 | script=Enchase |
| `ItemMountUse.xml` | mount | 260 | script ∈ Mount/Sable/Saddle |
| `TaskItemUse.xml` | TaskItemUse | 7,608 | ViewID=4 且带 FuncPack |
| `TaskMaterial.xml` | Taskmaterial | 2,854 | ViewID=4 且无 FuncPack |
| `ItemBox.xml` | ItemBox（九阴新增） | 15,476 | script ∈ BoxItem/ChoiceBoxItem/CompensateItem/GCBoxItem/FurnitureBox/TreasureChest |
| `SkillBook.xml` | SkillBook（九阴新增） | 31,686 | script ∈ SkillBook/SkillPage/SkillScroll/SkillBookTag/SuperBook |
| `add_money.xml` | add_money | 4 | script=DropMoneyItem |
| `path_config.xml` / `ItemTypeList.xml` | — | 11 / 268 | 登记表 / 类型树 |

分档只影响文件归属：装载与使用链一律按行内 `script`/`FuncPack` 取值。

静态包 9 档（列序取 `[-1]` 列序头，表头两行照留）：

| 产物 | 引用键 | 行数 | 说明 |
|---|---|---|---|
| `item_func_static.xml` | FuncPack | 964 | **使用链核心**：`PrepareTime`/`PrepareAction` = 读条时长/动作；`LuaScript` = 官服物品脚本路径 |
| `item_logic_pack.xml` | LogicPack | 83 | 黑金同名档；列集是九阴词汇（BindType/CantDepot…） |
| `ItemArtStatic.xml` | ArtPack | 6,447 | 黑金同名档（图标/男女模型/动作集） |
| `item_use_skill_static.xml` | UseSkillPack | 2,907 | 药品=使用技能（SkillID/SkillLevel） |
| `item_learn_skill_static.xml` | LearnSkillPack | 3,445 | `TragetID`（官方拼写）= 学习目标 |
| `item_task_static.xml` / `item_ingredient_static.xml` / `item_prop_modify_static.xml` / `item_seed_static.xml` | TaskPack / IngredientPack / PropModifyPack / SeedPack | 1,630 / 3,533 / 854 / 159 | |

再生命令：

```
go run ./tools/itemgen -verify                         # 产物 → testdata/ini/Item
go run ./tools/itemgen -out <Res>/ini/Item -verify     # 部署根同步
```

| flag | 语义 | 缺省 |
| --- | --- | --- |
| `-in` | 设计态表根（含 tool_item.ini） | `NINEYIN_ITEM_SRC` > 本机部署路径 |
| `-heijin` | 黑金样本目录（列出处判定，只读） | `NINEYIN_HEIJIN_ITEM` > `F:\Game\Online\9yin\BGserverCJ\Res\ini\Item` |
| `-itemtype` | `itemtype_define.lua` | `NINEYIN_ITEMTYPE_DEFINE` > 本机客户端资源路径 |
| `-struct` / `-lua-define` | struct schema / 静态包列名（列出处判定） | 仓库 testdata / `-in` 上两级 lua/share |
| `-verify` | `config.LoadObjectFile` 回读行数/ID 序/首行属性 | 关 |

基线：22 文件 125,003 行，verify 全过；产物已投 `testdata/ini/Item` 与
`go2 Res/ini/Item` 两处。审计报告 `artifacts/local/itemgen-report.json`。

### 属性词汇

源表键名即九阴运行时词汇，缺省原样直通；每列出处入报告、不改输出——
客户端 lua 按源表键名取物品属性（`form_bag_func.lua`
`item:QueryProp("FuncPack")`），黑金词汇（Desc/Only/CantSell…）不得据其
改名。全产物去重后 450 个属性名：

| 出处 | 属性名数 | 例 |
|---|---|---|
| heijin（黑金样本行属性名） | 35 | script/ItemType/FuncPack/LogicPack/ArtPack/EquipType/MaxAmount/SellPrice1… |
| struct（`struct/item/*.xml`） | 5 | CoolEffectType/ExpiredTime/LockStatus/EffectNo/NeedJob |
| define（`item_static_data_define.lua`） | 27 | PrepareTime/PrepareAction/LuaScript/SkillID/CantMove… |
| rename（审定改名） | 9 | 见下 |
| native（仅九阴） | 374 | ViewID/IsMarketItem/DropID/LearnSkillPack/QTypeID… |

**审定改名一处**：`@记录键` → `<名>Rec`（已带 Rec 后缀的原名）——黑金
struct 的记录命名法（dice_member_rec/RaPropertyRec）。`@X` 多行以 `;`
连成一个属性。不直接去 `@`：`@ItemType`（宝石可镶嵌部位）会与标量
`ItemType=73` 撞名。涉及 AddFacultyRec/PropModifyPackRec/SkillModifyPackRec/
PointPosRec/PointPos2Rec/ItemTypeRec/ChoiceItemRec/CompensateItemRec/
DelayBindItemRec。

### 源表脏数据处理（全部入报告）

| 现象 | 处理 |
|---|---|
| 模板表 `[-1]`/`[0]` 表头 | 丢弃（黑金模板档无表头）；静态包照留 |
| `[//说明]` 注释节（tool_item 8 个） | 跳过 |
| 空节 401 个（运营备用位 `Operation_item_NNNN`/`Operation_equip_NNNN` 等） | 跳过 |
| 非法 XML 属性名键 1 个（`Name金蛇银丝发饰（图纸）`） | 丢弃 |
| 节内重复键 30 处 | 输出 `原名_2` |
| 静态包重复节 24 个（功能包 2 / 使用技能包 7 / 学习包 8 / 任务包 5 / 属性修正包 2；多数内容相同，`item_use_skill_static[5368]`、`item_prop_modify_static[3006]` 两处内容不同） | 行全保留；装载首行胜出 |

### 引用完整性与使用链底盘（报告 `refs` / `use_chain`）

| 引用键 | 引用数 | 包内无行 |
|---|---|---|
| FuncPack | 68,167 | 37 |
| LogicPack | 103,834 | 12（含错位值 `c`/`8012`） |
| ArtPack | 30,298 | 155（含错位值 `FALSE`） |
| UseSkillPack | 2,289 | 15 |
| LearnSkillPack | 31,100 | 0 |
| TaskPack / IngredientPack / PropModifyPack / SeedPack | 1,761 / 1,176 / 722 / 124 | 18 / 0 / 1 / 5 |

带 FuncPack（可使用）的物品 68,167 件，功能包有行 68,130：其中带
`LuaScript`（官服物品脚本，脚本本体未随资源发布）1,489 件、无读条（瞬时）
2,192 件。按逻辑类：SkillPage 24,785 / BoxItem 14,520 / ToolItem 13,142 /
SkillBook 6,100 / CardItem 1,116 / WuJiItem 1,108 / LifeExpBook 943 /
CompensateItem 742…；带 LearnSkillPack 31,100、UseSkillPack 2,289、
DropID 14,613、Capital 23。

未转换 74 项（报告 `skipped`，逐项给理由）：fuse_*（合成 7）、life_*（生活
14）、exchangeitem 族（兑换 5）、senior_/inscription_/propconv 族（精炼铭刻
16）、home_*（家园 2）、treasure 族（宝箱寻宝 7）、randomevent（2）、
huanpi_suits/fashion_suit_resource（换皮 2）、`itemlogicstatic.ini`（旧版
逻辑包）、两个空表、`innerequip/` 目录、其余 15 个外围配置。

## 三、官服 msg31 取证（tools/pcapitem）

```
go run ./tools/pcapitem "go2 资料\初始账号登陆-完整引导-女.pcapng" 8032 0.6 2.4 31
```

上行（0x0A 活动信封）恰 4 值 `[31, view, slot, count]`，view 是线缆视图号。

| # | t | 上行 | 应答 |
|---|---|---|---|
| 1 | 110.323 | `[2,5,1]` | 读条 1500ms `life_ss_01` → 学会 CS_jh_cqgf03（View40 idx 8）→ `0x19(2,5)` |
| 2~3 | 120.325 / 128.538 | `[2,5,1]` | 同形 → CS_jh_cqgf02（idx 9）/ CS_jh_cqgf05（idx 10） |
| 4 | 261.121 | `[2,14,1]` | → zs_default_01（idx 12，打坐） |
| 5~6 | 278.670 / 281.931 | `[2,14,1]` | 仅 `m1[2,"9402"]`（「正在打坐，不能执行该操作。」） |
| 7 | 285.882 | `[2,14,1]` | 暗器书：hw_normal_zl/dw/fd/fb/jk 五招（idx 13~17） |
| 8 | 368.637 | `[125,3,1]` | 任务道具：1000ms `interact020b` → 任务完成簇（`m24[player,40,"task_ok"]` 等） |
| 9 | 420.968 | `[2,14,1]` | 轻功书：读条中途推 MPRatio/MP，结束写 QingGongRec |
| 10 | 454.898 | `[2,14,1]` | 内功书：View43 ng_jh_001 + View45 经脉行 |
| 11 | 572.499 | `[2,14,1]` | 轻功书：读条 1500ms `life_ss_01` → 学会 qinggong_7（QingGongRec 行 1、m141[qinggong_7,"QingGong"]）→ `0x19(2,14)` |
| 12~13 | 650.234 / 650.985 | `[2,6,1]` | 仅 `m1[2,"1018"]`（「没有达到使用该物品的条件！」；点的时候人站着没动） |
| 14 | 659.368 | `[2,7,1]` | **零应答**：走动中连点——点之前 1.3s 是地面走上报（m15 state 7），之后 1.25s 又是一条走上报（2026-12-17 用 `tools/pcapitem <包> -time0 568 -time1 663` 复核；初稿把 572.499 也记成零应答） |

受理帧序（#1 原始字节；玩家对象号官服 350000f3/2a100010、本仓 1/1）：

```
S2C 1e 04 00 02 19 00 00 00 02 dc 05 00 00 | 06 0d "flow_prepare" | 06 0d "useitem_flow"
S2C 10 01 02 00 00 00 05 00 00 00 01 00 72 07 01 00 00 00   视图对象(2,5) LockStatus=1
S2C 0x10 玩家 State="stand" → State="life_ss_01"
… PrepareTime …
S2C 1e 01 00 02 1a 00 00 00                               m26（#2 起带；#1 无）
S2C 0x10 玩家 State=""
S2C 10 01 02 00 00 00 05 00 00 00 01 00 72 07 00 00 00 00   视图对象 LockStatus=0
S2C 0x18 ViewAdd view=40 idx=8 …                           效果帧
S2C 0x10 视图对象(40,8) MaxLevel=3 ；CanUse=1 ；m141[技能,"Skill"]；
    m1[2,"9491",技能]（「你学会了{@0:某项技能}！」）；0x11 note_wuxue_rec 行；m98[860]；m371["skill_help",技能]
S2C 19 02 00 05 00                                         ViewRemove(2,5) 扣件
```

要点：读条时长/动作正是 `item_func_static[FuncPack]` 的值（书类 118 =
1500ms `life_ss_01`；菜肴 1269 = 3000ms `interact053`）；`m25` 有时走压缩
载体 `0xCC`（内容同）；官服背包行本身就带 `FuncPack/LearnSkillPack/LogicPack`
等静态包引用（#1 后奖励行的 0x18 十四属性）——印证「模板行 → 对象属性 →
下发」这条黑金格式路线。登录视图容量实测 `View40=800 / View43=512 /
View46=512`（本仓原按登录行数建容量，学会第 8 个武学会越界，已改）。

内功书样本（#10 原始帧序；再战江湖中学第一本内功，`tools/pcapitem` 解出）：

```
S2C m26 → 0x10 State="" → 0x10 视图对象(2,14) LockStatus=0
S2C 16× 0x10 视图对象(43,0) 逐属性 → 0x18 ViewAdd view=43 idx=1（15 属性）
    → 0x10 视图对象(43,1) MaxLevel
S2C m371["gong_help"]（引导帮助窗）→ m141[内功,"NeiGong"] → m1[2,"9491",内功]
S2C 引导期：View45 十四经脉行 + m141[经脉,"JingMai"] + m1[2,"8303",经脉]×14
S2C 0x11 note_wuxue_rec 来历行 → 0x10 玩家 PowerLevel → 0x10 玩家 YinLevel
    → 0x19 ViewRemove(2,14) 扣件
```

点数/实力帧排在 m1 之后、扣件之前，且只推变化了的（YinLevel 0→1、
PowerLevel）。行前那 16 条 `(43,0)` 逐属性帧与引导期的 m371/经脉行，本仓
再战江湖跳线簇都不发（真机验证过书行照常显示）。

**2026-12-05 补**：两条样本里的上限都是书的生效上限——武学 `MaxLevel=3`＝
`tbook_CS_jh_cqgf03` 在 `share/skill/skill_maxlevel.ini` 的表值（`1=3`）；内功
`0x10 视图对象(43,1) MaxLevel=20`（#6257）＝`ng_tbook_jh_001` 的表值（`1=20`），
`Level=1`。无上限字段的书上限取概率表；页 / 篇的顺序（每页 +1 须按序、篇按档位、
官方 Container 门槛行优先；档位兜底只给写了条件号而 `condition.ini` 缺节的书，没写
条件的书官方不限顺序——同日审查订正）见 `docs/任务与进度.md` §91。

## 四、装载层（internal/itemdata）

`ini/Item` 36MB/12.5 万行不整表解 map：装载期逐文件扫描建「ConfigID →
(文件, 元素偏移, 长度)」索引后丢弃文件字节（常驻约 10MB），行属性取用时
按偏移回读并进有界缓存（4096 行）；不长期持有文件句柄，产物可在服务
运行期间重生成。静态包整表入内存。实测 104,684 行索引装载约 90ms。

取值面：`Catalog.Definition(id)` → `*Definition`（`Str/Int/Script/ItemType`）
+ 类型化联查 `FuncPack()` / `UseSkill()` / `LearnTargets()` / `Art()` /
`Logic()`；`Catalog.Lookup(id)` 给发放行用的 `Entry`（ItemType/ViewID/
MaxAmount/EquipType/ColorLevel/Photo/Name/Script）。分类页以行内 `ViewID`
为准，缺省/越界（11 = 内功装备页）时装备归装备页、其余道具页。

## 五、服务端接线（internal/fssoloworld）

- **物品目录**（`itemcatalog.go`）：`NINEYIN_ITEM_XML`（产物目录显式覆盖）
  > `NINEYIN_ITEM_DIR`（设计态 ini 显式覆盖，旧口径保留）> 数据根
  `ini/Item` > 仓库 `testdata/ini/Item` > 数据根 `share/item`（设计态回退，
  只有目录面）。旧实现只有设计态回退，且按**文件**归页（任务页物品被归到
  道具页）。
- **入包堆叠上限**（`grantShopItemUnits` / `stackOrAddBagItem` / `grantBagItem`）：
  上限取模板行 `MaxAmount`（未标不设限）；不可堆叠物逐件成行；先容量预检，
  放不下整单则一件不发（购销不扣款——避免部分入包不收费）；`gm item` 未
  指定页时落模板行自己的分类页；行携 `MaxAmount` 入档，行帧下发真值。
- **msg31 受理链**（`itemuse.go`）：上表帧序。**状态在受理时同步落定**
  （学会/入账/扣件/冷却行），读条定时器只补发尾段帧——roleState 的写只
  发生在收包协程，定时器不碰状态（与技能链 finishCast 同纪律）。
- 闸门（命中即零应答）：读条进行中、出招/锁定中、冷却中（行携
  `CoolDownCategory`/`CoolDownTime` 且冷却表该类别未过期）、无功能包、
  效果预检不成立。
- **msg34 丢弃/删除**（`itemdrop.go`，2026-11-29，未真机）：`[34, view, slot,
  count]`（count=0 是整组——网格右键销毁路径不带数量）→ 与扣件同源的
  删行对/减堆三元组；非背包页/空格/超量/`LogicPack.CantDelete` → 零应答。
  客户端不在本地先删，格子等服务端 `0x19` 才清（服务端不回＝物品原地不动）。

## 六、效果面

| 效果 | 状态 | 说明 |
|---|---|---|
| 武学书（LearnSkillPack → 招式） | **已接** | 目标为 SkillNormal/SkillLock 且未学者逐个学会：View40 追加行 + MaxLevel + CanUse + m141 + m1[2,"9491",技能]。目标全已学或都不是招式 → 拒、不扣件 |
| 钱袋（CapitalItem，CapitalType=1 碎银） | **已接** | CapitalValue 入账 + 碎银帧；带冷却的写冷却行。CapitalType=2 未建模 → 拒 |
| 瞬时使用（功能包无 PrepareTime） | **已接** | 无读条流，效果帧即发 |
| 礼盒（BoxItem/CompensateItem，DropID → 掉落包） | **已接**（2026-12-01，未真机） | 按仓内配置 `internal/itembox` 开包发物：箱内容对照（固定全发）→ DropID / CompensateItemRec 各 roll 一次 → 缺包兜底阶梯；整单容量预检、开出物不在目录的跳过，全部不可发 → 拒、不扣件（`itembox.go`，配置来源见下节） |
| 药品（UseSkillPack → 回血/回蓝技能） | 未接 | 依赖技能命中/效果结算 |
| 内功书（LearnSkillPack → 内功目录 QName，View43） | **已接**（2026-11-29，未真机） | 未学 → 建书：View43 追加行 + m141[内功,"NeiGong"] + m1[2,"9491",内功] + 点数/实力跟推；已学 → 抬修炼上限（行级增量）。门槛只判 `UseCondition` 的 Type3 NeiGongContainer/MaxLevel 区间（逐篇解锁），其余类型放行；传承心法直升层未接（`itembook.go`） |
| 轻功书（QingGongRec / View46） | 未接 | 官服 #9 样本已取证，对应容器行生成未做 |
| 任务道具（任务完成簇） | 未接 | 官服 #8：`m24[player,40,"task_ok"]` + Task_Record 改格 |
| 带 LuaScript 的物品（1,489 件） | 未接 | 官服物品脚本本体缺失 |
| 武学书附带帧 | 未发 | `note_wuxue_rec` 来历行、`m98[860]`、`m371` 帮助窗（键规无数据源） |

### 六·补 礼盒内容物配置（2026-12-01，internal/itembox）

官方掉落包体从未随客户端发布（数据根 `ini/Drop` 是黑金命名空间，不覆盖九阴
DropID），礼盒内容物只有 2433 线（`official-2433-b-line`）那份自制数据。按
「不当官方数据接、作自有配置文件」的口径把它搬进仓库：`tools/gen_item_boxes`
读部署数据根（两分支共用）→ 数据根 `ini/Item/item_boxes.xml`（仓内先落
`testdata/` 散文件，验证后并入 `b006.rep` 层；与物品模板档同目录）。服务端经
资源仓读它（`itembox.Resolve`：`NINEYIN_ITEM_BOXES` 显式覆盖 > 数据根候选，
`logicclass` 同款），运行时零对 `ini/drop`（箱包两表所在目录）的依赖。**没有内置回落**：缺档 /
解不动 → `Resolve` 返回错误并负面缓存，开包一律拒收——启动期
`traceItemBoxes` 记一笔，每次使用再留一笔痕。

| 2433 来源 | 入表 | 规模 |
|---|---|---|
| `share/drop/box_contents.json`（按箱子描述文案重建，生成器在参考树 `9yin-server/tools/boxgen_rebuild.py`） | `<Box>` 箱 → 固定全发 | 3,052 箱 / 8,614 条（源表 3,053 / 8,616，剔除 2 条箱子互含成环） |
| `share/drop/drops_mvp.json`，只保留被箱类行引用到的包（`ItemBox.xml` 的 `DropID` ∪ `CompensateItemRec` ref） | `<Package>` DropID → 带权条目 | 16,984 个引用命中 40 包 / 330 条，其余 16,944 个缺包 |
| 2433 Go 常量 `dropFallbackLadder` | `<Fallback>` 缺包兜底阶梯 | 4 条（yaopin_00100/00300/00500/00700，50/30/15/5） |

- **（2026-12-03 订正）箱内容对照的来源已换代**：上表首行是 12-01 移植时的 2433 线旧表；现由本仓
  `tools/boxgen/boxgen.py` 按客户端描述还原，产物 `share/drop/box_contents.xml`（6,933 箱 /
  18,307 条，入表 6,927 / 18,299）。同日两步：先由 JSON 改为 XML（`drops_mvp.json` 与数据根里旧版
  `box_contents.json` 的 legacy 兼容读取未动）；随后独立工具 `tools/gen_item_boxes` 并入
  `tools/boxgen`——`build` 写完对照表就地合成 `ini/Item/item_boxes.xml`，手里只有现成对照表时单跑
  `itemboxes` 子命令（Python 移植，与原 Go 工具的输出逐字节一致）。条件 / 随机箱另出
  `box_conditional.xml` 并生成 `lua/item/box/` 物品脚本（`itembox.go` 见脚本就让位）。
- **（2026-12-12 订正）掉落数据的目录由 `share/drop` 改到 `ini/drop`**（用户裁决，与 `ini/Drop`
  的掉落表同目录）：`tools/boxgen` 的两张表与还原报告写到 `ini/drop/`，回读（仓内两表与报告、
  数据根里的上一版对照表和 `drops_mvp.json`）也只认 `ini/drop/`；本节和文末工具索引里写的
  `share/drop/…` 均按此理解。服务端进程读的仍是 `ini/Item/item_boxes.xml`，不受影响。
- 键一律小写（ItemBox 行 ID 1,231 个含大写；box_contents 有 5 个键仅大小写
  不同）；开出物 ID 按模板行规范大小写（244 处，目录查找是精确匹配）。1,296
  种开出物全部在模板档内（207 种只在 ItemBox.xml，是嵌套箱）。
- 箱 → DropID 的映射不入表：模板行自带，运行时经 `itemdata.Definition` 取。
- 箱条目数量照录源表：2433 装载器把 >999 的 43 条静默丢弃（演武丹×2000、
  暗器弹药×100000 等正经内容），本表不截断，放不放得下由使用链整单预检判。
- **箱子互含成环的条目剔除**（生成器 `dropBoxCycles`，图上判定，不只自环）：
  2433 重建表里有 2 个箱子把自身列进了内容物——`box_20240919_dmfs_fc_001`
  大明祈福奖励包（1）只含自身×10（模板未标堆叠上限，开了扣 1 件发回 10 件
  叠在同一行，十来次溢出 int32）；`box_201900124_goldpiggift` 金猪送福礼包
  内含自身 + 稀世珍宝箱（无限刷珍宝）。前者剔空整箱删（运行时走 DropID →
  兜底），后者只剩珍宝箱。运行时另有自含守卫（`planBoxItems` 跳过开出物是
  箱子自身的条目）兜手改配置；2433 线的 `box_contents.json` 本身仍带着这两条。
- 输出按键排序，同一份源两次生成逐字节一致（小写撞键：箱合并、包先到者胜，
  均计数）；`ItemBox.xml` 缺席时权重包不按引用过滤（保留全量）并提示。
- XML 头带三份源的 md5（`drops_mvp.json` 为 `0d55ea8b…`，与 2433 文档记的
  四副本值一致）；源数据换代后重跑生成器。
- 行为：`planBoxItems` 挂 `Box` 族。对照命中优先于 DropID；CompensateItem
  的 ref 各 roll 一次、同物品合并（条件门控未接，2433 同口径全发）；引用
  非空但包不在配置 → `<Fallback>`（空表＝未配置的箱拒收）。与 2433 的差异：
  容量整单预检（不部分发放后照样消耗）、开出物不在目录跳过/全不在拒收、
  目录里既无 DropID 也无 CompensateItemRec 的箱拒收（2433 会掉进 itemType
  回血阶梯白吃）。不发获得提示（2433 同口径，帧即反馈）。

## 七、未覆盖与开放项

- **未真机验证**：读条流/扣件帧与官服字节一致，但客户端对 `LockStatus`
  上锁、`State` 动作的实际表现只有抓包佐证；帮助窗三帧缺省的影响未知。
- 打坐中使用回 `m1[2,"9402"]`（`useItemOnce`，sitcross 态机）。读条中途的处置：
  （2026-12-17）受理闸「移动中 / 空中使用带读条的物品 → 零应答」，官服样本是上表 #14；
  位移镜像记走动中（m15 行走置位 / 停步复位 / 心跳不动）＋ 5 秒时效兜底，御风道具同受
  此限——见 `fssoloworld/itemuse.go useItemOnce` 与进度 §190。（2026-12-18，用户裁决
  「打断」）带读条的物品改成**读完才落定**：受理只发 m25 / 行锁 / State，效果 / 使用
  绑定 / 冷却 / 扣件全在读条结束段（`itemUseAtFinish` / 脚本物品 `luaItemUseAtFinish`，
  按 Seq 重定位行，行已不在背包＝作废）；读条中途走动 / 腾空＝打断，只补收尾三帧
  （m26 → State="" → 行解锁），整次作废、连用的后几件不作（`interruptItemUse`）；
  御风同（有效期 / 使用绑定挪到读条结束）。官服没有读条被打断的样本（8032 线三份包
  34 条读条中途都没有位移），收尾帧按正常结束同形。读条中施法 / 切图是否打断没有
  样本、没动。进度 §194。
- 武学书门槛（`UseCondition` → `rule/condition.ini` Type3 前置招式上限区间、
  Type1 门派、Type19 功能态）未门控。（2026-11-29 订正：内功书的 Type3 修炼
  上限区间已门控，见 `itembook.go`；武学书与 Type1/Type19 仍未门控。）
- 部署：`go2 Res/ini/Item` 已同步，但 exe 未重编——需 build + 重启才走新链。
- 礼盒：自选箱 ChoiceBoxItem（view 155 + C2S 389）、GCBoxItem 的 `DropItemID`、
  `DropID2` 条件掉落（383 行）、`UseCondition`/`ValidTime` 过期门、宝物鉴定域
  均未接（2433 同样未接）；`drops_mvp.json` 里 99.7% 的箱类引用缺包，实际开出
  的是兜底阶梯药——真实内容只在有对照的箱。部署根 `Res/logic_class.xml`
  的 Box 族 desc 与仓内 testdata 同源，需手动同步（只影响注释文字）。
- **礼盒的门一个都没接是上线前要想清楚的**：BoxItem 14,825 行里带 DropID 的
  14,527 行全部可开——过期活动箱照开，条件箱不门控（ItemBox.xml 里
  `ExpiredTime` 965 行 / `ValidTime` 3,816 行 / `UseCondition` 2,883 行）。上线
  前至少接过期门，或把 `<Fallback/>` 清空、只放有对照的箱。
- `grantItemUnits` 的容量预检与落包循环口径本就不一致（预检看行自带
  MaxAmount，落包看模板行 MaxAmount；旧档行 / 模板改过时才分叉），
  `bagStackRoom` / `boxGrantsFit` 沿用预检口径，没有另立。

## 八、工具索引

| 工具 | 用途 |
|---|---|
| `tools/itemgen` | 设计态 ini → 黑金格式服务端 XML，审计报告 + `-verify` |
| `tools/boxgen` | 按客户端描述还原箱包开出物 → `ini/drop/box_contents.xml`（固定全发）+ `box_conditional.xml`（条件 / 随机）+ `lua/item/box/` 脚本 + `ini/Item/item_boxes.xml`（礼盒内容物配置：对照 XML + `drops_mvp.json` 权重包 + 兜底阶梯；原独立工具 `gen_item_boxes` 已并入，`itemboxes` 子命令单做这一步）。方言与人工覆写表见 `tools/boxgen/README.md` |
| `tools/pcapitem` | 抓包 msg31 取证：以每条 C2S 消息为锚的时间窗，按官服 0x09 属性表解视图行/属性名（`-time0/-time1` 任意窗） |

复跑：

```sh
go run ./tools/itemgen -verify
python -I tools/boxgen/boxgen.py build        # 还原 + box_contents / box_conditional + Lua + item_boxes.xml
python -I tools/boxgen/boxgen.py itemboxes    # 只重建 item_boxes.xml
python -I tools/boxgen/boxgen.py verify --go-test
go run ./tools/pcapitem "<女号.pcapng>" 8032 0.6 2.4 31
go test ./tools/itemgen ./internal/itemdata ./internal/itembox ./internal/fssoloworld
```

# docs/ 索引

研究笔记与协议知识库总目录。状态列含义：

- **现行权威** —— 该主题的最终定版结论，以本文为准
- **现行参考** —— 仍有效的参考资料（可能含未完成余项）
- **历史记录** —— 已落地工作的实现记录，留作实现依据回溯
- **部分作废** —— 含已被后续文档推翻的结论，入链前先看文首横幅
- **冻结快照** —— 旧方言时代的快照数据，再生脚本已不在本仓库
- **已验证** —— 真机验证通过的功能，收在 `verified/`；结论以该目录文档为准

> 2026-11-14 官方表切换终局背景：本分支已切换为 **official2433 唯一方言**
> （尾追 61 行 → 2494 行，`NINEYIN_PROPERTY_TABLE` 三路门控已删除）。
> 凡描述 "fork 表默认 / hybrid2433 / 双表门控" 为现行状态的段落均已按终局更新或加横幅。
> 清理前原始快照：`docs-backup-20261114/`（仓库根，不入库）。

## 一、official/ —— 外服方言（官方协议逆向）

| 文档 | 内容 | 状态 |
|---|---|---|
| [外服方言B线路线收束](official/外服方言B线路线收束.md) | B 线（外服家族客户端）渲染全链收束：16 轮真机、idx1468 MaxVisuals 注册闸、当前 NINEYIN_REPLAY_* 生产布局 | 现行权威 |
| [外服模式NPC渲染收束](official/外服模式NPC渲染收束.md) | A 线（fork 客户端）NPC 渲染五环因果链 + 官方表终局（尾追 61 行方案） | 现行权威（演进史含自勘误） |
| [外服登录帧对照与缺口清单](official/外服登录帧对照与缺口清单.md) | 登录帧逐帧对照总账（§一~§15）：缺口/差异/未应答台账，逐轮追加 | 现行权威（总账） |
| [功能开关表m414sync与引导属性物化后补推定版](official/功能开关表m414sync与引导属性物化后补推定版.md) | 客户端引擎 SwitchManager 只吃 m414（`gamestep`/`sync`/`reset` 同一原生 handler）：本服缺 `["sync", 开关表]` 致 NPC 对话语音闸门 `CheckSwitchEnable(0x5e5)` 恒假——补官服 CN 2026 全表 641 项（客户端 fxnet2 真解码器解出）；`HelpStepID` 只在 0x0B 前单发被进场重建冲掉致客户端不发 m950——0x0D/0x1F 后补推（进场＋切图） | 语音、m950 链真机已验证（2026-11-28） |
| [新手引导提示m371帮助窗定版](official/新手引导提示m371帮助窗定版.md) | 现行客户端的引导提示＝帮助窗（箭头指向控件＋`desc_xsyd_*` 文案），只认 S2C **m371**（`on_new_player_guid` → `open_helper_form`）；`freshmanhelp.ini` 的 tip 键在现行客户端零引用已死。官服整场 23 条逐条建成提示表（发书 → `wuxue_help`＋书 id、学会 → `skill_help`、对话步/接取 → `voice_*`/`gong_help_xiu_1`/…），位次＝记录格之后、NPC 标记之前。§六 操作模式引导 **m704**（`on_open_freshman_help`）：官服在选择窗那一拍发，本服挪到剧情演出之后、两条线各一处（初出茅庐＝1340 接取影像收尾后；再战江湖＝落位后就绪收尾），每角色一次。§七 接取横幅 `m1 [2,"Borninfo_<任务>_11"]`（战斗任务接取时告诉玩家去哪，如 1342＝去村门口和赵子亟会合）与教学动画窗 m344；§八 帮助窗只由客户端动作推进、招式书右键走预览窗分支不推进——提示指向的物品被使用时发 `m435 [9]` 推进关窗（客户端 `bin64\trace.log` 可看背包分支）；官服 1341 等战斗场景本服没做、靠占位推进跳过 | 任务提示真机已验证；操作模式引导（已提交）、接取横幅与帮助窗推进已换装未真机（2026-11-28） |
| [fxnet2-op-dispatch-table](official/fxnet2-op-dispatch-table.md) | fxnet2.dll 引擎 op 分发器静态解码定版（0x00-0x37 主表 + 0x27-0x30 压缩族二级表） | 现行权威 |
| [fxgamelogic-s2c-custommsg-table](official/fxgamelogic-s2c-custommsg-table.txt) | fxgamelogic 722 槽 custommsg ID→handler 原始提取表 | 数据附录 |
| [fxgamelogic格挡门与CustomSend双路架构](official/fxgamelogic格挡门与CustomSend双路架构.md) | 格挡门逆向定版：CustomSend lua 白名单闸（54 不在名单）vs 原生无闸路、m292 发送器+RoleStateIndex、InParry/fightparry/ClaspParryLockTime 生态、m54 链定位 VMP 区、下一步三选 | 历史（「格挡门」实为客户端配置 fightparry，见下行） |
| [外服抓包交互时间线分析](official/外服抓包交互时间线分析.md) | a-i.pcapng（8 抓包/4 会话/7071-7074 线）交互时间线主报告 | 现行参考 |
| [附录-骨干时间线](official/附录-骨干时间线.md) · [精选](official/附录-精选时间线.md) · [全量合并](official/附录-全量合并时间线.md) | 三粒度原始时间线 dump（98K/530K/670K） | 数据附录 |
| [外服0x29批量预载通道解析](official/外服0x29批量预载通道解析.md) | 0x29 登录簇玩家记录批量预载通道语法 + LZ 池种子定案 | 现行参考 |
| [外服压缩值消息族0x27-0x2a全景](official/外服压缩值消息族0x27-0x2a全景.md) | 压缩值族 op→handler 命名全景（-0x18 规则） | 现行参考 |
| [外服玩家档案0x28全量帧](official/外服玩家档案0x28全量帧.md) | 玩家档案 0x28 大帧（292~393 字段）方言 + 技能行 17 列模板 | 现行参考 |
| [外服NPCm229物化方言定版](official/外服NPCm229物化方言定版.md) | NPC 物化帧 c130 16 槽方言 + npcdata 数据源/native 移植 + reactor 队满丢帧事故修复 | 现行权威 |
| [初始账号外服教程态方言](official/初始账号外服教程态方言.md) | 新号教程态登录全解：记录双通道、Task_Completed 位图、第三 0x09 方言（2086 行） | 现行参考 |
| [op28-fxnet2-lz-decoder](official/op28-fxnet2-lz-decoder.md) | 0x28 四连崩根因：fxnet2 LZ77 字典解码器全逆向 + v3 生成器 | 现行参考 |
| [NPC任务绑定与引导流任务协议定版](official/NPC任务绑定与引导流任务协议定版.md) | NPC 对话任务行域表/双键语义/接取提交受理、任务数据链审计（两套任务 ID 体系）、引导抓包任务协议、lz_exact 落地与官方 0x29 任务记录帧布局 | 现行权威 |
| [自定义配置705推送卡顿排查](official/自定义配置705推送卡顿排查.md) | 重登/切图卡顿排查：首卡提交 548e616（二分）、线路抓包实证 107 早于 0x09（「抢跑位」不成立）、与 2433 的 ClientReady 位 705 位置差异、候选 A（Ready 簇去 705）测试判读表；§八 对齐官服下发（每次进场登录段先发 705、上传零应答、登录期转储不落库） | 现行参考（真机待验） |
| [非战斗格挡开关与705个性配置字段表](official/非战斗格挡开关与705个性配置字段表.md) | fxgame.DMP 逆解：非战斗格挡开关 = 客户端配置「非战斗状态可招架」（fightparry）；107/705 个性配置串 134 字节字段表（值+1、C 串截断）与 native 序列化器；官服 705 下发口径与非战斗格挡应答簇；我方「重登丢配置」问题链与修复 | 现行权威（真机待验） |
| [技能服务端XML构建链与msg211受理链](official/技能服务端XML构建链与m211受理链.md) | 技能配置按黑金模型离线构建（`tools/datagen skill`：11 表 18.3 万行 → `testdata/ini/Skill`，源表脏数据处理审计）+ `internal/skilldata` 按需索引装载 + msg211 受理链（普通/锁定直收/冲锋暂存→c61→m212 落地/超距/冷却·MP 闸门，女号抓包 41 次施放逐帧定版）+ 冷却表模型与套路规则（同套路按招式 CD、换套路才共享 7 秒）+ Lua 边界查证（挂 Lua 的 177 个技能全是特殊技能，内功零 Lua） | 现行权威（命中 / 伤害结算与 Lua 宿主见「战斗接入与技能Lua宿主」） |
| [物品服务端XML构建链与msg31使用链](official/物品服务端XML构建链与msg31使用链.md) | 物品配置按黑金格式离线构建（`tools/datagen item`：九阴 share/item → `ini/Item` 22 文件 12.5 万行/10.5 万件，path_config 登记表 + 11 模板档 + 9 静态包 + 类型树，属性出处/引用完整性审计）+ `internal/itemdata` 偏移索引装载与静态包联查 + 官服 msg31 取证（`tools/pcapitem`，14 次样本逐帧）+ 使用受理链（读条流/行上锁/扣件帧与官服逐字节一致；效果面已接武学书学习、钱袋，其余按数据拒收不扣件）+ 入包堆叠上限 | 现行权威（效果面与真机验证有余项） |
| [NPC巡逻mappath路线链](official/NPC巡逻mappath路线链.md) | NPC 巡逻（mappath 路线）数据链与广播定版：「巡逻消失」真因 = Res 层化后路线目录未随迁（代码链一直在）；`tools/datagen patrol` 把客户端 `share/creator/mappath/*.ini` 原样入数据根同路径 `share/creator/mappath/`（2026-11-25 起装载器读这里；251 档，全场景 2513 个巡逻 NPC / 64 个场景）；装载器短名边界 / 缓存键 / 缺目录 trace；0x10 State + 0x21 ServerAllDest 每秒广播、首拍延迟、对话停走；`npcprobe -all` 诊断；判跑依据与标记归属腿待真机确认 | 现行参考（真机待验） |
| [NPC出生姿态与状态定版](official/NPC出生姿态与状态定版.md) | NPC 坐 / 喝 / 倒地等出生姿态：官服两包抓包（约 420 个 NPC）定版「物化帧 State 与 BornAction 恒同值=出生状态」；来源分层 摆放 BornAction > 模板 BornAction > 模板 BornActionRec（`npcfeed/pose.go`），物化面 15,691 个姿态 NPC；巡逻状态模型（停留=路点到达动作或静息态、在走进视口即 walk、对话停走）；姿态 NPC 物化后零 State 帧、对话不发 State；未做的 offact 周期空闲动作 / 随机空闲动作及原因 | 现行权威（真机待验） |
| [客户端share直读可行性分析](official/客户端share直读可行性分析.md) | 客户端 `share` 整树入数据根后「还要不要转 XML」：逐域结论（NPC 模板 / 摆放 / 战斗 / 任务 / 文案 = 纯包装可直读，物品 / 技能 = 模型重建须保留）；现行构建链有损（列位 57% 丢弃、`Photo` 被丢而 `frame.go` 在读）；实测直读更快且不更费内存（`tmp/shareprobe`）；此刻三处不同步（部署根 share 是旧快照、层内 XML 与构建器差 68 行〔有意未重建〕、GBK 盖掉 UTF-8 快照致 1 条红测）；四步切换与对拍口径——**同日已落地**，见下行 | 取舍依据（已落地） |
| [NPC与任务数据来源直读落地](official/NPC与任务数据来源直读落地.md) | NPC 摆放 / 模板 / 战斗、任务域、任务文案装载器直读客户端 `share` 树（`internal/sharedata` 统一读入口：编码自适应、三种表头 TAB 表、creator XML 展开、`.idres`），XML 产物退为回退与 A/B 基线；物品 / 技能不变；开关 `NINEYIN_DATA_SOURCE=share\|xml\|auto` 与「share 比产物旧即回落」保险、`NINEYIN_TASK_TEXT_DIR`；键名与产物逐条对齐（模板列映射、表序按 `npc_type.ini` 落盘形态）；九组对拍测试全绿（摆放 405 场景 268,507 行、模板 77,093、任务域 102,088 行、文案 239,672、任务目录 14,925/23,208）；唯一行为变化 = 4 个 NPC 静息姿态；部署根 share 仍是旧快照、须部署新 exe | 现行权威 |
| [战斗接入与技能Lua宿主](official/战斗接入与技能Lua宿主.md) | 命中 / 伤害 / 击杀 / 还手 / 脱战接入：招式表判定节拍（`tools/datagen action` → `ini/Action`，女号包五技能逐拍对上）+ 伤害公式引擎（`DamageCalculate → r 行 → Formula`，1,275 条公式转译成 Lua 闭包零跳过；新号面板复算与抓包一致）+ 官服帧方言八组帧簇（逐帧断言；`m24 17` / `22` / `29` 等按两份抓包逐子码核对）+ NPC 还手 AI；Lua 宿主 `internal/script`（官方 `nx_*` 契约 49 个入口、对象句柄、每份钩子脚本独立函数环境、错误隔离与再入）；源表脏数据的审定修正机制 | 现行权威（真机待验；玩家死亡、招式克制、余下钩子未接） |
| [群战包解码定版与受控机制勘误](official/群战包解码定版与受控机制勘误.md) | 群战包（7071 线，旁观者视角，22,752 事件）按内嵌官服 2433 表全量解码：`tools/pcapevents` 补属性表回退与 `0x1F`/`0x21`/`0x2C`（QuickLZ 批量位置）/`0x2D`（多对象属性）解码，`combatscan.py` 结构化扫描；受击反应按技能配置；受控帧族 `c56`/`c78`/`c79` 与 `State="hurt_spitout"/"hurt_stun_2"`；击飞轨迹（升 3.54 米、浮空 1.5 秒）；位移经 `0x2C` 广播；`c78` 的 N 是叠加计数；§4.4（12-13 晚补数）＝击倒帧 `m24 4`（真 LZ 解批后 156 条：`c56` → `m24 4` → `0x1F`，同刻不推 State）、击飞的 `hurt_spitout` 是短暂的受击反应态（9 个样本 0.33～1.02 秒；**12-14 订正：作废，它是重伤的受击态**）；§4.5（12-14）＝位移通道按受击者类型重列（玩家击飞 `c56 → c78` 不推 State 无位移记录、NPC 击退 `c56 → c78` ＋位移、玩家击退 `c56 → c79`；**12-14 审查订正**：`m24 13` 是「无效」飘字、不是 NPC 击飞——NPC 击飞没有落地样本，本服照击退同形；玩家拉近 `c56 → c79` 动作空、无记录；**12-14 续六订正**：玩家击飞的位移记录与 `c78` 同刻（240 处里 41 处可见）、落地三条 `0xa / 0x600 / 0x700`、`0x1702` 是跑跳族不是击飞，本包 `m24 13` 只 1 条）；多段命中节拍与招式表逐拍吻合；对《击飞击退击倒机制规格书》的勘误与当前服务端缺口；§九（12-04，F 盘副本 7072 线）＝旁观者收到的他人建档 `0x28 Type=2`、外观增量 `0x2D`、离场 `0x0E`，玩家位移＝客户端位移上报的逐条转发（行走记录 `0x0f01`、停止记录；腾空另有跳跃 / 滑翔记录），本服最小互见已落地（《任务与进度》§87） | 现行权威（证据与勘误；接入见下行） |
| [命中簇与任务技能受控接入](official/命中簇与任务技能受控接入.md) | 命中簇重构：受击帧发不发由招式表判定触发器决定（`tools/datagen action` 产物新增 `Stagger` 列，5,276 招 / 9,945 拍由服务端下发），发什么按抓包复原技能事件包；逐目标得怒、连击 2 秒窗口与 `MaxHits` 刷新才推、被闪避打断、击杀摘 buff、`m24 13` 仅三个技能带；任务技能入口 `m270`（女号包 237 次施放全走它：冷却先于出招闸门、拒绝走 `m1[2,"90xx"]`、受理无 `0x1F`/m337、战意消耗、锁定包动作回落、施放期间自身霸体 buff 与 `BufferInfoN` 槽串）；`skill_musejuben_4` 击晕 / 打断 / 击退（推 5.3 米—拉回 0.7 米，`c78` 的 N = 自出生累计击退次数）与 AllDest 位移记录（与官服逐字节对拍）；23 条帧序用例 | 现行权威（真机未验；未覆盖项见文内 §七） |
| [怪物掉落与拾取系统设计书](official/怪物掉落与拾取系统设计书.md) | 怪物尸体掉落与拾取箱设计定版（**掉落逻辑全入 Lua**，`lua/drop/monster_drop.lua`＋特例脚本，Go 只提供协议壳、`script.LootHost` 原语与 O(1) 装备/药品分桶索引）：九阴/黑金掉落数据覆盖审计（现有 `ini/Drop` 为黑金原档与九阴 `WorldDropID` 0 交集；优先真实掉落表、无数据按怪物等级兜底装备＋红蓝药）；`tiaozhan`/`skill_rec`/`rumen`/`qunzhan` 抓包与 `form_droppick.lua`/`scene_obj_prop.lua` 协议定版（`0x2D` `CanPick`/`PickMember` 单人禁带尾逗号、`0x07` 直开 `VIEWPORT_DROP_BOX=80`、`m380` 单拾与倒序全拾稀疏格、`m1[2,"8910"]`/`"8909"`/`"8932"`、`m382`/移动/离场/清尸自动 `0x16` 关箱、未组队专属＋组队按分配规则扩展位＋`DestroyTime2` 到期消失）；GM 热参数 `gm ratio drop` 与 `gm loot` 及 GM 面板「全局参数」页设计；M1–M4 实施与验收清单 | 设计基线（待分阶段实现） |
| [返回选择角色官服抓包定版](official/返回选择角色官服抓包定版.md) | 「返回选择角色」点了没反应的根因与定版：客户端发 C2S `m305` 两拍（`[1]` 预检零应答 → 10 秒后 `[0]` 确认）、留在场景里等 `0x04`；`资料` 72 个包全扫得 4 份样本，离场簇按帧序四份一致；回到选角页后同一条连接上的删角 / 建角 / 重选序；官服 `0x04` 23 帧基座与本服方言对照；本服落地（`selectreturn.go`：角色下线、连接不断，三道闸 `npcForgetPlayer` / `retired` / `atSelect`）；时间线工具同秒倒序的读法坑 | 现行权威（已实现，未提交、未部署、未真机；main→roles 这一跳的 `0x04` 方言待真机） |
| [架招官服抓包定版](official/架招官服抓包定版.md) | 架招：`EffectType=3` 按数据与招式描述分三类——打击类 17（格挡反击的打击技，照常打目标）、状态型 217（出招给自己挂同名 `buf_<招式>`，不写 `LifeTime` 的没有时限、只被别的架招替换；格挡成功按招式描述挂后续 buff：点名 / 计数 / 对得上 / 同名，解析出 144、解析不出 73 且逐个列了原因）、效果型 20（同名 buff 带时限，格挡成功才挂）；官服帧序四种、可挂给攻击者、不自动招架；出任何招先松手动格挡；41 个没有判定节拍按 500ms 兜底排拍 | 现行权威（已实现，未提交、未部署、未真机） |
| [太极剑天马行空与三环套月官服抓包定版](official/太极剑天马行空与三环套月官服抓包定版.md) | 「以自己为目标、非伤害」的普技官服帧序（队伍.pcapng）：受理簇 `CurSkillTarget=自己`、无 0x1F / m337、`m20` 目标＝自己；判定帧落在自己（`CurTargetCount=1`（按招记值、值变才发）→ 效果 → `m205[自己,招式,自己]` → 收招清目标）。三环套月＝挂 `buf_CS_wd_tjj03` 每秒回内力上限 3%（`m24` 子码 18、1 级 4 拍、末拍与摘除同刻）；天马行空＝气血 / 内力比例互换 ×流失系数（1 级 0.75、每层 +5%）向上取整。本服已落地：`selfland.go` 自身落点（部署根 446 招＋天马行空）＋周期拍回内力（`CCMP`）＋受理簇订正（架招一并），连带修 `CurSkillTarget` 水印、到期拍、登录重挂周期拍三处缺陷；周期回血 `CCHP` 没做 | 现行权威（12-16 晚已落地，未提交未真机；§七） |
| [魅影剑法魅影分身官服定版](official/魅影剑法魅影分身官服定版.md) | 魅影剑法「魅影」＝**服务端生成的独立 NPC**（魅影分身，`NpcType=305`，`CloneNpc/CommonNpc.xml` 十个模板；客户端按普通 NPC 渲染、无专门代码），非本地特效。样本＝`9yin-go-server2/artifacts/capture-players/official_login2.pcapng`（966 秒旁观者视角、126 次建档；**E 盘群战包里 0 条 myjf**，旧文档引用的数字出自已不存在的 F 盘 4880 秒副本）。定量：01/04/08 在主招 `m20` 起手同刻创建（buff 到期反推 T0，差 ±0.05 秒）、02 在第三击命中同刻；落点/朝向＝目标当时值；AI 表延时出招（01→1000ms、02→1500、04 分身→1000+500、08→800，实测吻合 ±0.07 秒），命中节拍与流程包 `trigger_hitbreak` 帧按 30fps 段内相对帧逐拍吻合；建档帧＝`0x0D` 压缩成 `0x28`（阈值≈256 字节，字段序/位置块定版），旁观者晚 0~0.95 秒收到、3 帧迟到到已带 `CurSkillID`；出招 `0x10 CurSkillID`+`m20`（动作名可与技能名不同）、命中 `m205`+`m18`+`m24 0 myjf_hurt_01_self`、收尾 `State=""`+`0x21` 停止记录+`0x0E` 离场；四种魅影的动作 / 节拍 / 控制全表（01 五拍叠疏影 `363B`、02 击飞 `c56→c78` 无视招架、04 击倒 `m24 4` 3000——证实本仓订正表既有行、08 `m24 71` 连锁五斩）；建档 `Level`＝主招层数、HP/招架按层查表。**纯记录未写代码**（用户裁决等 §九 依赖项清楚后实现：本人视角样本、召唤挂点（现行 Res 里 `NPC_myjf*` 零引用，2014 版有通用创建 NPC 事件函数）、伤害公式、AI `OpEvent 22/75` 语义等）；工具 `tmp/meiying/`（gitignore，布局内嵌 §三/§十） | 现行权威（证据定版；未实现） |

## 二、combat/ —— 战斗与技能

| 文档 | 内容 | 状态 |
|---|---|---|
| [临时属性系统设计书](combat/临时属性系统设计书.md) | 战斗重设计一期·数值基座（v5 · M0–M4 落地版）：统一运行时属性聚合系统，伤害公式/技能/buff/装备/内功/经脉六个系统挂其上。数据模型＝引擎「修改包」机制（proppack 人物属性／skillpack 技能参数／buffpack／equippack；mode 0 直加·1 逐槽百分比·2 引 damage_calculate 公式；行级条件位；值表达式顺序求值），**分层口径（官服帧坐实）：`X` 位＝白板＋五维推导，`XAdd` 位＝包分量**，属性包引用方全树穷举六处，NPC 实力包 `proppack_fornpcinit`，buff 四个清除标志；路线 M0 数据基座（已入库：`internal/modifypack`、`internal/attrdef`）→M1 属性容器（已落地未提交未真机：`internal/attrspace` 容器与快照、取值面同源、`playerPanel` 不再解码自己发的帧、运行时按快照 diff 只推变化的位）→M2 内功三层来源（已落地未提交未真机：运行书属性包走「直接给修改行」、常驻 buff 层、公式行接公式引擎、来源贡献位的下发）→M3 buff→M4 装备→M5 公式消费。裁决记录全部闭环：v1 十项＋二次八项＋Q9–Q11（五维按官服发两位、经脉 MaxLevel 帧按脉取上界并预留特殊经脉项、怒气上限 50＋档位——已入库） | 设计基线（M0 已入库；M1、M2 已落地未提交未真机；M3–M5 未实现；审计脚本 `tmp/attraudit/`） |
| [AI玩家设计书](combat/AI玩家设计书.md) | 玩家档案对象＋行为树＋消息通道（v2.0，2026-12-07；**同日 M0＋M1 落地并自审订正十五处**）：用户在战斗假人 v1.0 之后改向，核实「能做且应这么做」——机器人＝没有连接但完整登录了的 `*Player`（离线化身先例；状态在线、进玩家总表、`bot` 标记区分，因为 NPC 打玩家的有效性判定要求目标在玩家总表里且在线），`storeLoadEnter` / `clientReady` 走与真人同一条进场链（查档回执进程内合成）；虚拟客户端从 `clientActivity` / `clientCustom` 进，m15 / m431 / m211 的受理闸门原样生效；下行 `sendToClient` 分流成「自身战斗面白名单镜像给互见对端」（依据群战包 §二旁观者帧族，同时是真人互见战斗面的第一块砖）；自研零依赖行为树（跟随 / 陪打两棵树已落地，对打那棵在 M2；每拍无状态求值）；红线十条（存档隔离最要紧：`sendRoleSave` 全仓 159 处调用，入口加闸；击杀归属生成者、下场后标记保留、下场不摘别人的名字索引是自审补的）；一块已落地、一块必建——互见战斗面（镜像白名单＋0x2D 属性）与玩家打玩家（`hitPlayer`，类推，无官服样本）＋敌对属性组（参考仓同客户端家族的 `CanAttackPlayer` 教训）；逐条答复「能否」；M0 无连接登录 → M1 跟随＋陪打（代码已落地，未真机）→ M2 对打 → M3 入队下副本 → 客户端组队界面另立；待裁决 8 条（Q-B1 顺序、Q-B2 玩家打玩家的范围最要紧） | 设计基线＋实现（**M0+M1 已实现、自审三遍、未真机未提交**：`internal/behavior`＋`fssoloworld/bot{,login,nav,mirror}.go`＋红线十条接线＋`gm bot` 命令族（面板补全表已登记）＋`bot_test.go` 二十用例；M2 对打与面板专用子页未做） |
| [行为树系统设计书](combat/行为树系统设计书.md) | NPC 与 AI 玩家共用的行为树内核（v1.1，2026-12-16）：**树的拓扑不走配置文件**（维持 Q-B5；走配置的是数值、绑定、开关；官服也是「原生模块状态机＋数据参数」，Lua 只有演出指令；三个信号出现再外置）；现状三问（记忆式续跑饿死条件叶、装饰器走墙钟、NPC 侧 `npcThink` / `npcReturn` / `npcDuelThink` / 索敌 / 巡逻 / Lua 演出各管一段）；设计＝四条语义（组合反应式、抢占即停 `Halt`、`Halt` 只回收资源不撤意图、钟由宿主给）＋树不拥有时间 / 巡逻 / 演出＋两棵机器人树与 `npc.melee` 的树形（分支次序＝`npcThink` 现状，「出招中」拆成一支）；P0 内核（反应式 `Seq` / `Sel`、`Halt` 协议、宿主时钟、`Every`）、P1 机器人（两棵树挂到 `Tree`，出招 / 选怪间隔改挂 `Cool` / `Every`）、P2 怪对玩家的决策（`npc.melee`（`npcai.go`）替换 `npcThink` 的 if 链，旧链留在 `npcThinkChain`、`NINEYIN_NPC_TREE=off` 时走；「出招中」从「目标失效」里拆出来）已实现，P3 起未动；回巢、对打、巡逻、演出不进树；实现取舍表列了没建的（共享定义、树目录与 `tree=`、`Body`、记忆式组合、调试）与什么时候建 | 设计基线＋实现（P0–P2 已实现，未提交未部署未真机；`behavior_test.go` 七例、变异 12 条全红；`npcai_test.go` 三例——树与旧链逐帧一致（整场两个场景、三个摆好的状态）、出招中重入不脱战；变异共 27 条全红；机器人既有用例断言不动） |
| [战斗假人设计书](combat/战斗假人设计书.md) | GM「添加假人（战斗）」移植（v1.0，2026-12-07；**代码未动**；**同日被《AI玩家设计书》v2.0 取代，留作退路**）：参考仓 `9yin-go-server2` 的 `gm_combat_dummy.go`，其假人是玩家档案对象＋自有 AI；本仓改做「带假人脑的动态 NPC」——人形带武器模板走木桩同一条动态对象链，`npcFighter.skills` 注入玩家套路招式、每 0.5 s 心跳决策，出手 / 命中 / 被打 / 死亡 / 注销全复用官服定版帧簇，不新造帧形；参考仓的 PK 八件套与外观联动不取；模板普查 1,520 条候选、招式名索引 `string_skill_desc.idres`；唯一硬前提（人形 NPC 模型能否播玩家招式动作）留 M0 真机先验；待裁决 8 条（Q-F1 造型路线、Q-F5 假人打玩家的伤害口径最要紧）；M0 探针 → M1 最小闭环 → M2 面板 → M3 锁定技 / 冲锋 | 设计稿（已被 v2.0 取代，留作退路） |
| [副本系统模型设计书](combat/副本系统模型设计书.md) | 禁地（CloneScene）研究定稿（v1.0，2026-12-05；**代码未动**）：黑金旧实现（main 分支 `dungeon*.go`）取引擎骨架、官方框架取副本对象词汇、参考仓取数据交互；入口 NPC（`CloneDoor` 模板＋`door_data.ini` 1000+ 节落点）/ 副本列表两条入口与 C2S 84·112·131·140；场景键加实例维；`CloneMode / NpcProgress / col_boss` 三条揭示规则；`clone_rec_save` 官方 147；48 个副本齐备度普查（可开三个）；待裁决 17 条；M0–M8。另：下方 `systems/dungeon-clone-system.md` 一行是 main 分支的旧文档，official 线已无此文件 | 研究定稿（待裁决） |
| [风水宝地系统模型设计书](combat/风水宝地系统模型设计书.md) | 内修扩展·地点加成（v1.2，2026-12-15；**已实现 M0–M4，未提交未部署未真机**）：宝地标记＝客户端 5 个 EventNpc 模板 `Fsbd_{shan,lin,shui,dong,xue}_01`（`SpringRange=30`）＋摆放 408 处 / 28 个世界场景；「市」没有标记，按命名区域位图 × 城镇类区域号（`areainfo` 10–18）判；禁地（`clone` 开头）整个算「洞」；判定＝标记（三维距离 ≤ 半径取最近）> 禁地 > 城内 > 无；客户端只认玩家属性 `CurPlaceList`（官方 768 位，串；只有 0x0D 与单属性帧带它），加成表在服务端 `ini/Faculty/PlaceSpeedAdd.xml`，落需求表刻度（较适合 +10% / 最适合 +20% / 市 −8%；哪些格非 0 与客户端表同形，换刻度只改 XML）；**位移不重算**——官服只在内修开始（应答头两帧 CurPlaceList → FillSpeed，数值相同也推）、整分钟结算（那一拍按新速度）两处重算，本服另按裁决加「进场满一分钟到期纠正」；五行取主修炼位武学自己的 nWuXing；演武转化量同乘（推定）；团练只留接口；`gm place <who> [0-6|auto]`、`gm state` 的 `place=`、面板「宝地」格；单测 19＋变异 47 全红；遗留：需求表「水」行的文字与表格不一致（按文字落，待确认）、城镇类区域是否盖住整座城没验、30 米半径没对官服切换点；工具 `tmp/fsbd/` | 已实现（未提交未真机） |
| [NPC对打系统模型设计书](combat/NPC对打系统模型设计书.md) | NPC 打 NPC（v1.2，2026-12-13；**已实现未提交未部署未真机**）：逻辑在 Go、谁打谁配在 Lua——`nx_npc_fight` / `nx_npc_fight_each`（可带延时）、被打还手、模板 `EnemyNpcRec`（缺省关，裁决不开）；对手是 NPC 的决策 / 命中 / 击杀链对官服帧序（没有给玩家的 m24 17；不还手方的抬架 / 破架 / 技能包应战）；发现目标簇提前到索敌那一刻、发现关系不按 5 秒回收；到点刷怪玩家停住 13.9 秒横幅 / 16.8 秒出怪（`on_task_wait` / `on_task_spawn`）；1341 演出脚本 `lua/task/task1341.lua`（村民跟打手同出、大门口改道）。同日审查订正九处见 §4.6；待裁决见 §十（含村民每击掉血比官服快）。 |
| [装备系统模型设计书](combat/装备系统模型设计书.md) | 战斗重设计二期·装备（v1.3 裁决落地版，2026-11-30；M4 + E2–E5 已实现未提交未真机）：黑金装备模块不能改着用、照客户端数据重建的简单模型（武器攻击/招式加成、防具防御/气血/减免、特殊词条、套装 buff、幻化）；参考服 9yin-go-server2 可借的线路事实与不能照搬的口径；接入 M4 的 E2–E5；待裁决 Q-E1–E8 |
| [技能系统建模](combat/技能系统建模.md) | 战斗重设计·技能参数（v0.3，2026-12-02，同日审查订正；行集＋参数面＋buff 来源已实现未提交未真机）：接住属性系统设计书 §4.6 划出的 `SkillModifyPack`——技能三层数据里没有 `<系>DamageMul` / `<系>DamageAdd` 列，基值固定（倍率 1、每击 0），只有修改来源（装备 skillpack 行、身上 buff 两层 `@SkillModifyPackRec`（同一个 buff 两层去重、不同 buff 各算）、异宝 skillstore 掷值；道具来源＝镶嵌宝石、镶嵌未建不计）；**官服 View40 行集定版**（大号 503 行＋新号 31 行逐列对数据）：官服列序 / 非零才带、`MaxLevel` / `CanUse` 只在整推行里，各列来源＝技能三层联查（`skilldata.RowDefinition`）＋ `wuxuebaseinfo nQuality / nWuXing` ＋ `wuxuelevelinfo` 修炼度，**`CanUse`＝`skill_use_limit.ini` 使用限制包按玩家一侧求值**（`skilldata/uselimit.go`；手持单手剑＋飞刀 503 行交叉表全中；三个出口＝整推行 / 学会簇可用才发 / 换装后按变化补推——新号 #5407..#5429 没暗器学的五个暗器招式无 CanUse 帧、换上飞镖后 #5551 只补飞镖那行）；整表对拍 514 行过（16 行 WuXing 已知差异）；**官服 View40 技能行参数面定版**：就绪簇在视图行集之后、玩家对象属性帧之前，每个有加成的 (行, 参数) 一帧 18 字节 `0x10 x=1 obj=40 owner=行`（大号 9 帧：7 行 `<系>DamageAdd` 与异宝 skillstore `[519..522]` / `[291 / 293 / 295]` 的掷值一一对应、27 / 366 行 `PhyDamageMul=1.1`＝装备招式威力，366 行是武技变体），没加成零帧；本服 `entergen.SkillRowSource` / `skillViewRow` ＋ `SkillParamFrames`＋`Context.SkillParams`、`fssoloworld/{skillrows,skillparam}.go`（取值与出招时 `applySkillBonus` 同源；就绪簇 / 切图重入 / 学会簇 / 穿脱与 buff 挂摘后差分推，基线与面板同款）；`CurTargetCount` 早已接（§72 误报已订正）；留档：WuXing 16 行规则未知、脱下武器推 `CanUse=0` 无样本（按对称推）、冷却 / 消耗 / 射程参数修改、M3 buff 属性包双算隐患待裁决、武技变体行 | 实现落地（2026-12-02；未真机未提交；运行期变更帧无官服样本） |
| [技能命中效果与控制建模](combat/技能命中效果与控制建模.md) | 招式命中附带的控制（击晕 / 定身 / 封招 / 禁轻功 / 不可招架 / 缴械 / 击退 / 击飞 / 击倒 / 拉近，v1.10，2026-12-15）：招式这一维全部进表——`ini/Skill` 三张表（`ControlKind.xml` 手维护的种类、`Skill_HitEffect.xml` 生成器按招式描述产出 4,293 行 / 2,828 个技能、`HitEffect_Override.xml` 手维护订正，订正压过产物、按等级回落）＋ v1.10 的命中节拍订正表 `HitBeats_Override.xml`（按官服抓包改招式节拍产物的判定时刻，装载在 `internal/actiondata`）；Go 只留通用引擎 `fssoloworld/control.go`（受控的载体是 buff、三条命中链各一处查表、出招 / 道具 / 轻功 / 位移上报四道闸、NPC 冻结与接回、位移与顶替（位移记录写终点与运动方向；客户端上报落点回停止记录对、一直没上报到点发单条停止记录；在途再挨从上一段终点算起）、免疫与招架（击飞不被招架挡＝用户裁决）；v1.2 按真机一轮修订：击飞的 `hurt_spitout` 到点复位（种类表 `StateMS`）、击倒发官服帧簇（`c56` → `m24 4` → 位置帧，种类表 `Down`，不推 State）、AI 玩家当受击者时受控的 State 走属性镜像、带位移的受控只豁免位移窗口内的行走；v1.3 自审：击飞的 State 到点对账看全表、追击中的 NPC 被停住时推空串、描述解析里被逗号切丢的条件补回（247 行由开转关）、词表补「震倒」等、击倒只在首击发 / 再出一次招照发按出招时间线订正；v1.4 按客户端逆向订正位移通道：击飞不推 State（玩家 `c56 → c78`、机器人照发位移记录）、击退玩家改 `c56 → c79` 且真人没有位移记录（种类表 `PlayerEvent` / `NoRecord`）；v1.5 审查订正：`m24 13` 是「无效」飘字（撤「NPC 击飞只发 m24 13」与 `NpcEvent` 列，NPC 击飞照击退同形）、拉近打真人改 `c56 → c79` 动作空无记录，`hurtdown*` / `parry*` 查清是客户端按招架标志自己选的；v1.6 真机一轮后按官服击飞函数回订：击飞三种受击者同发位移记录（真人与 `c78` 同刻）、速度按距离 ÷ 滞空时间推导、缺省跳起速度 15 / 重力 30 挪 2 米、标志 `0x2602`（原 `0x1702` ＋ 5.5 / 9.8 是跳跃族，真机上击飞播成了起跳），`deploy.bat` 自动铺三张表；v1.7 复审订正：击飞记录的朝向是运动方向（v1.6 照效果表的 `FaceType` 翻成背朝，反了，那一列撤掉）、落地三条逐条对官服六处样本（`0x600` 用原值、可为负）、落定不早于滞空 ＋ 200 毫秒、在途再挨从上一段终点算起（扩到玩家 / 机器人）、真人上报过位置的到点不补落地三条〔v1.8 订正：NPC 击飞落定回停止记录对，三条只发真人 / 机器人〕）；v1.8 开太极三段控制（用户定）：首拍击晕盖到第 2 拍拉进、第 3 拍改击飞形态、转向按招写（`Rotate` 列，官服第 3 拍 +2π）、载体重挂先摘后挂〔v1.9：用户真机上放的其实是武学「开太极(古谱)」`CS_wd_tjq08` / `wuji_`——生成器只认出描述里的「震飞」并落到首击，「夺取自控能力」「拉引近身」不在词表里；按官服群战包 25 次真人施放（首击只击晕、6 秒拉进、7 秒震飞）在订正表加八行，产物里落在首击的击飞行关掉，载体用招式自带的 `buf_CS_wd_tjq08`〕〔v1.10：开太极第 3 拍按官服改在施放后 7.0 秒（本服原是 7934——招式节拍生成器读判定触发帧没减段起始帧；无为形态的客户端表还缺第 2 拍），新表 `HitBeats_Override.xml`；生成器的读法牵涉上千处判定时刻：同日改过一版（v1.11，减段起始帧）又按用户要求撤销，哪里不对没查〕〔v1.12：第 2 拍「拉向自身」提前落地订正——服务端落定不早于滞空的下限从击飞扩到击退 / 拉近（拉进 1200 毫秒，原按 `MoveMS` 850 / 500 落定把目标按到地上）；NPC 与 AI 玩家受控位移在途停手、落定 / 认下客户端落点才接回；官服拉进与震飞之间没有落地记录（群战包 1678.954）〕，表表达不了的走 `on_hit` 兜底脚本（`nx_control` / `nx_get_hiteffect`）；原先写死的任务技能「开太极」三拍（击晕 / 拉进 / 震开，v1.8 第 3 拍改击飞形态）与两条破架行迁进订正表，一拍一行；击退距离缺省「再挪 N 米」，拉近是「朝着攻击者挪、停在 0.5 米处」；裁决与证据强度、真机清单、怎么改怎么关见文内 | 实现落地（2026-12-13 建、14 日修订；★12-15 已并入 `official`（合并提交 `ece6b77`；冲突四处、接缝两处见任务与进度 §175-续十二；v1.12 同日晚再并入，合并提交 `4740be7`、工作树与分支已删，§175-续十四），未推送；v1.1、v1.5、v1.7 各真机过一轮（v1.7 用户反馈击飞可以了），v1.8 已部署未复验到，v1.9 的表已铺未复验、v1.10 未部署未复验、v1.12 未部署未复验（进度 §175-续十三）；表是散文件，`deploy.bat` 铺到部署根，未并入资源层） |
| [内功与招式事件触发建模](combat/内功与招式事件触发建模.md) | 内功 / 招式的事件触发（v1.4，2026-12-18；**已实现、未提交未部署未真机**）：官服放在服务端专有的 `EventProcess` 表里、客户端树拿不到——按逐层描述（`docs/reference/武学与内功机制`）离线解析成 `ini/Skill/Buff_Trigger.xml`（`tools/datagen bufftrigger`，8,537 行 / 生效 778 行）＋手维护 `Buff_Trigger_Override.xml`，运行期 Go 只留通用引擎（`fssoloworld/bufftrigger.go`：hit / behit / parry / dodge / cast 五个事件点，条件 → 冷却 → 计次 → 几率 → 挂状态 / 回复 / 伤害动作 → 起冷却；v1.2 加了伤害系 `dmg:N`、自身状态 `buff:<状态号>` 两个条件与计次 `Count`，多开 82 行）；伤害动作行上写 `Calc`（伤害计算行），引擎走招式命中的同一条结算把伤害算好，交给随 exe 带的 `extra_damage.lua` 打给对手方；表表达不了的走 Lua（行上 `Lua=` → `on_trigger`）；连带 `BuffDefinition` 接 `CCHP`（周期拍按数据回血 / 掉血）；关着的行各带原因；**v1.4（2026-12-18）招式的同名状态行按裁决落地——增益给自身、负面给目标**（生成器 `sameNameRow` 读招式描述判给谁与条件，只开玩家武学；「击破 / 破防」判不了先关着；挂状态的层夹到状态最高档；现行产物 9,199 行 / 生效 1,413 行，同名状态行开 635 / 关 1,733；见设计书 §十一） |
| [内功与招式事件触发：没做的与待裁决的清单](combat/内功与招式事件触发_没做与待裁决清单.md) | 事件触发表里关着的 7,786 行的逐行清单（2026-12-18 重出；由 `tools/skilltext/bufftrigger_pending_doc.py` 从 `Buff_Trigger.xml` 生成，勿手改）：招式的同名状态行里还关着的 1,733（裁决已落地，按原因列表；每行抄了原因、「判给目标 / 自身」与状态描述、招式描述）、附加 / 直接伤害（已接上伤害计算行开着 100 行，对不上关着 233 行）、其余按原因；内功的行「内功名 | buff名称(id) | 描述」、招式的行「套路 | 招式 | buff(id) | 描述」、两边都归不上的按来源列 |
| [属性系统取证-官服0D与分层口径](combat/属性系统取证-官服0D与分层口径.md) | 16 份官服抓包的实测定版：压缩批（op 0x27–0x30，5,191 帧全解）结构与 20 份玩家 0x0D 的两种形态（登录进场不带战斗面板、新号 126 项；场景重进带完整面板、190–396 项）与本服 177 种的差异（共有 42）；分层口径与总量＝两位之和逐个精确（`MaxHP = 70 + 2·Str + 7·Sta`：97 / 122 / 131 / 4160）；没有 80 / 50 / 35 / 16 这层白板；倍率槽基值 1.0；装备外防与武器区间走 `X` 位；运行内功的逐帧时间线（学会内功不推、运行才推变化的位）；怒气上限四档（50 / 80 / 90 / 130）；经脉 `MaxLevel` 帧逐脉发数据上限（十二正经 216、丹田与隐脉 180）；各线属性表方言（7111 线少一项）；复现方法与未覆盖场景 | 实测定版（2026-11-29） |
| [五维主属性模型](combat/五维主属性模型.md) | 五维（臂力/身法/内息/罡气/体魄）取值模型＝基础数值＋装备（占位 0）＋运行内功档行直写＋已激活经脉当前等级包，`internal/fivedim` 一处聚合，进场帧/战斗生存态/站立回复共用 `entergen.EffectiveFive`（原五处手写加算收敛，基础属性批不再发白板）；**开通≠激活**（官服两抓包逐帧：引导开通 14 脉后五维 Add 仍只有坐忘功，随后只多一条已激活经脉的包 +81/+19＝`proppack[58001]`）；经脉逐级包是该等级总量、全目录五维行皆 mode 0；`gm five` 读四来源分量（经脉分量的唯一算法 `MeridianFive`，经脉系统经 `MeridianSource` 接入） | 实现落地（2026-11-29；未真机未提交；装备占位与下发分层未做） |
| [经脉系统建模](combat/经脉系统建模.md) | 经脉玩法竖切：开通 / 修炼（C2S 150）/ 真气入账与升层 / 穴位与逐层门槛 / 激活（161，条数上限＋互斥）/**奇珍（160）**——按本客户端数据表重建（参考端 2433 只有基础玩法且升层数值写死 750/500、没有珍宝）：`jingmai_varprop` 逐层属性包、`wuxuelevelinfo` 逐层真气与 203 个门槛（正经第 9/36/72/108/144/180 层要穴位）、`zhenqi.ini` 按实力等级的每日配额（新号 89040）、`tonic_*` 两档上限（碎银随机替换 / 银子只换更好）与 `plug_record`；官服帧序逐帧（激活＝包 58001 逐值、得真气 m1「8065」、珍宝簇）；`internal/jingmai` 规则＋`internal/jingmaidata` 目录＋`entergen/jingmai.go` 帧＋`fssoloworld/jingmai.go` 宿主；`gm jingmai` 全套动作；**穴位冲开的奖励＝武技点**（`wuji.ini [xuewei_wuji]` 159 穴合计 252，官服大号 70 穴＝`MaxWuJiPoint` 95 逐值对上；穴位行按官服形状 `ConfigID/ItemType/VarPropNo/StaticData/Level/RonghuiLevel`） | 实现落地（2026-11-29；未真机未提交；假设：修炼 43 真气/分 10 点一批、珍宝均匀随机；未做：战斗得气、经脉类道具、穴位道具「灵枢遗策」、穴位等级提升、武技面板消耗、银票、C2S 172） |
| [实力点数下发](combat/实力点数下发.md) | 玩家属性 `PowerLevel`(210) / `LevelTitle`(803) 的取值与下发（移植 2433 线 `derivePowerLevel` / `titleForPowerLevel` / `set_power_level`）：`PowerLevel`＝已学内功**单门点数的最高值**、不求和（官服 0x0D：坐忘功 2 层＋唐门一内 2 层的号 PowerLevel=8、YinLevel=10；六内满层 131）；称号＝`facultylevel.ini` 逐点阶梯（0–5 title001 … 226–240 title032；缺表按算式回落，真档逐行核对一致）；`ZQPLValue` 每日真气配额按同一档（131 级＝2673440 与官服样本吻合）；进场 0x0D 带两件、升层后单属性帧重推；View43 书行 `NeiGongLevel` / `VarPropNo` 改取档点数（≠层数）；`gm jingmai power [n|auto]` 钉住 / 解除；`PhaseNeiGongLevel` 官服不下发 | 实现落地（2026-11-29；未真机未提交；未接：镇派兵器按实力的动态属性、选人界面称号） |
| [冲锋与打坐外服方言总集](combat/冲锋与打坐外服方言总集.md) | 冲锋+移动+打坐四文档合并定版：c61 逐技窗口授予协议、武器系 flag/anim、受理簇 9 帧、四桶模型、fork 自走差集终局、打坐回复帧、22 条开放项、11 条勘误索引 | 现行权威（冲锋终局） |
| [寒心恨雪与太极剑舞引导机制](combat/寒心恨雪与太极剑舞引导机制.md) | 引导技三形态定版（怒招预扣/逐跳索敌/演出锁死）、通道引擎、脚本化；2026-11-26 复核（§九～§十二）：修正 TCP 重组后逐帧定版 34 跳位移（31.7 m/s ≈ tm_speed 30、落点恒为目标实位）、c71 两种线路形态与客户端取值槽位（动作名在 tm_action 槽，旧「第 11 值」错位更正）、m914 类型/计数语义与 39/39 回显、逐波帧序（m169 值 0 挂 1 摘、CantParry 为来源数置 1 清 0、m205 仅波 1）、零头帧/0xCC 伪影成因；`official` 分支实现 `skillflash.go` 与官服差异清单；工具 `tools/pcapflash` | 现行权威（`official` 分支接入见 §十一；真机未验） |
| [客户端逆向数据附录-玩家状态机与m24子码](combat/客户端逆向数据附录-玩家状态机与m24子码.md) | 外服 dump 与本地 DLL 的逆向数据表：玩家状态机状态注册表 141 项（123 = player_flash_attack / 124 = player_flash_stop）、m24 子码 → 处理函数两版对拍（98 / 95 个子码，6 处差异）、子码 71 处理函数取值下标、`IsFlashAttack=1` 的 12 个技能；§七（12-14）受击控制的入站帧（4 / 5 / 6 / 13 / 78 / 79）、起播函数与流程表触发器、`hurtdown*` / `parry*` 的选动作处（本版 DLL 的重建镜像，地址是 RVA；脚本在 `tmp/_actuse/` 未入库）；`tools/clientbin`（pe / mempe / mdmp / subtab / stateconst）再生成命令 | 现行参考（数据由工具导出） |
| [combat-rewrite-hardcoded-audit](combat/combat-rewrite-hardcoded-audit.md) | 战斗硬编码三分审计（A 已替/B 对齐保留/C 本地占位） | 历史记录（属性索引为 fork 表位，见文首横幅） |
| [record-table-official-and-qinggong-economy](combat/record-table-official-and-qinggong-economy.md) | 0x0A 记录表官方化（447 schema）+ 轻功经济对齐 | 历史记录（记录表侧索引不受 0x09 切换影响） |
| [jingmai-cd-qinggong](combat/jingmai-cd-qinggong.md) | CD 不下发根因（记录表方言）+ 经脉 + 滑翔 buff | 历史记录（部分被上行文档覆盖） |

## 三、systems/ —— 玩法系统实现

| 文档 | 内容 | 状态 |
|---|---|---|
| [装备外观与风物志挂载](systems/装备外观与风物志挂载.md) | 三模式外观 + 风物志皮肤 + 切换同步（Java→Go 移植） | 历史记录（已落地） |
| [镇派兵器与娃娃宝物随机属性](systems/镇派兵器与娃娃宝物随机属性.md) | 镇派兵器动态属性 + 娃娃/宝物随机属性管线、洗炼 688 | 现行参考（tersure 未实现清单开放） |
| [坐骑与待机站姿](systems/坐骑与待机站姿.md) | 坐骑三技能受理簇 + 马背技能栏 + 待机站姿 | 现行参考（真机二轮待验） |
| [item-use-msg31](systems/item-use-msg31.md) | msg31 物品使用链：客户端语义、盒子数据模型、掉落包 | 现行参考 |
| [dungeon-clone-system](systems/dungeon-clone-system.md) | 副本实例生命周期 + 波次引擎 + Lua 玩法钩子 | 现行参考 |
| [livepoint-conversion](systems/livepoint-conversion.md) | 历练→修为转化全链（235/GM/flag/快照） | 历史记录（属性索引为 fork 表位） |
| [neigong-bind-persist](systems/neigong-bind-persist.md) | 内功栏绑定（C2S 199 / 属性 201）持久化 | 历史记录（索引为 fork 表位） |
| [ninjiuzhi-gm-gating](systems/ninjiuzhi-gm-gating.md) | 九阴志全局阶段门控（jyz_gate.go，蓝本=Java 被删 NinJiuZhi） | 现行参考（门控接线待做） |
| [npc-optiontalk-shop](systems/npc-optiontalk-shop.md) | 点击 NPC → 菜单（0x1C/0x1D）→ 商店 View61 四阶段 | 历史记录（LastObject idx414 为 fork 位） |
| [npc-mappath-patrol](official/NPC巡逻mappath路线链.md) | NPC 官方巡逻路径（mappath ini）——2026-11-24 定版见 official 篇 | 现行参考（真机待验） |
| [fork-p2-shop-title-jingmai](systems/fork-p2-shop-title-jingmai.md) | P2 商店/称号/经脉 + 邮件/坐骑回放 | 历史记录（属性索引为 fork 表位） |
| [fork-p3-exchange-school](systems/fork-p3-exchange-school.md) | P3 兑换商店（type-3）/新生选择/入学 | 历史记录 |

## 四、guides/ —— 攻略转写（游戏侧事实）

| 文档 | 内容 | 状态 |
|---|---|---|
| [attributes-beginner-guide](guides/attributes-beginner-guide.md) | 属性篇（十一源，防御曲线/暴击闪避公式/面板七色等定论） | 现行参考 |
| [neigong-beginner-guide](guides/neigong-beginner-guide.md) | 内功篇（四大类/层级/兑换/怒气） | 现行参考 |
| [combat-mechanics-guide](guides/combat-mechanics-guide.md) | 战斗篇（第二篇到稿：招式五类/冲锋/轻功/控制/霸体/防反，含服务端对照） | 现行参考 |

## 五、client/ —— 客户端资产与知识库

| 文档 | 内容 | 状态 |
|---|---|---|
| [lua64-analysis](client/lua64-analysis.md) | 客户端 lua64 脚本价值评估（协议语义/战斗线索） | 现行参考 |
| [lua64-protocol-dict](client/lua64-protocol-dict.md) | custom 通道字典：710 C2S ID + 184 引擎直连 + 665 S2C handler（custom 数字 ID 通道与表方言无关，仍有效） | 现行参考 |
| [map-region-are0-rgn1](client/map-region-are0-rgn1.md) | ARE0/RGN1 区域多边形格式逆向（~80%） | 现行参考 |
| [mpq-resource-system](client/mpq-resource-system.md) | MPQ 资源包与多层资源仓：编号层 `bNNN.rep`（testdata）/ `dataNNN.rep`（正式 Res），散文件 > 高层 > 低层，资源名即数据根相对路径；CLI（`store pack/list/read/unpack/delete`）、层构建与去重、路径式读取入口（`res.ReadFile/Stat/ReadDir/WalkDir/Glob` 替代 `os.*`）及接入规则 | 现行权威 |
| [客户端资源树生成与裁剪](client/客户端资源树生成与裁剪.md) | 客户端 `.package` 解包树的生成与瘦身：`tools/gen_client_resources.py` 一键（解包 → Lua 解密＋反编译成源码 → 清理 `map\ter`，默认保留碰撞数据）、`tools/clean_client_ter.py`（预演 / 真删 / 保留规则 / 对照旧树自检）、`tools/solve_package_key.py`（索引密钥表缺 ID 时算出该包的循环 XOR 密钥，各域 `--prefix` 表）、新树 / 旧裁剪树 / 测试环境 `Res` 的对应关系、实跑数字与注意事项 | 现行参考 |
| [text-extract/](client/text-extract/README.md) | GM 客户端（盛大 res1）文本抽取知识库 16 文件 | 冻结快照（再生脚本已不在本仓库） |

## 六、infra/ —— 工具与基建

| 文档 | 内容 | 状态 |
|---|---|---|
| [server-luascript](infra/server-luascript.md) | 服务端内嵌 Lua 5.5 宿主（internal/luascript）设计与用法 | 现行参考 |
| [skill-script-framework](infra/skill-script-framework.md) | scripts/ Lua 契约：formula.lua、效果数据、内功钩子、物品脚本 | 现行参考 |
| [skill-desc-ir](infra/skill-desc-ir.md) | 技能描述 IR（desc_effects.lua）规范与路线 | 现行参考（路线未完） |
| [gm-console-axui-redesign-design](infra/gm-console-axui-redesign-design.md) | GM 面板 AXUI 重写：45 板块、框架行为、冒烟测试 | 现行参考（旧版下线待验收） |
| [gm-service-rpc-split-design](infra/gm-service-rpc-split-design.md) | GM 面板拆分独立进程 + internal API（19063/19064） | 历史记录（API 契约参考） |
| [map-path-waypoint-graph](infra/map-path-waypoint-graph.md) | .path 路点二进制格式逆向 + A* 追击重接线 | 现行参考（格式稳定） |

## 七、fork-era/ —— fork 方言存档

fork exe（9yin-game-native-menu.exe, fb21001f）时代逆向记录。fork 客户端仍是
A 线连接目标，方言知识保留作兼容参考；**属性索引/帧方言均为 fork 表位**
（如 LastObject=414，official2433 位 →416），现行权威见
[fxnet2-op-dispatch-table](official/fxnet2-op-dispatch-table.md)。

| 文档 | 内容 | 状态 |
|---|---|---|
| [fork-binary-message-inventory](fork-era/fork-binary-message-inventory.md) | fork exe C2S custom msgId 分发清单 + fork 专属子系统 + 恢复优先级 | 历史存档 |
| [fork-login-crypto](fork-era/fork-login-crypto.md) | fork DES/AES 登录加密逆向 + /api/register 移植 | 历史存档（加密层仍在用） |
| [fork-object-id-migration](fork-era/fork-object-id-migration.md) | fork 线上对象 ID 迁移（0x11000000\|idx） | 历史存档（"远程成员同段"方案已被 id-system §6.5.2 撤销） |
| [id-system-analysis](fork-era/id-system-analysis.md) | ID 体系：文首「官服规则」为现行（PERSISTID=场景 ID 低字节<<24\|序号 + 序列号、`0x0B [1:5]`=登录会话 serial，四抓包实证）；§0-§6 为 fork 方言落地记录 | 部分作废（官服规则现行；fork 结论见文首横幅） |

## 八、spec/ —— fork 协议冻结快照

| 文档 | 内容 | 状态 |
|---|---|---|
| [spec/README](spec/README.md) | fork 方言协议知识库（51 opcodes/1548 属性/297 记录，JSON+MD） | 冻结快照 |
| [spec/opcodes](spec/opcodes.md) | fxnet2 消息目录（IDA sub_* 地址对照） | 冻结快照 |
| [spec/attr-push-whitelist](spec/attr-push-whitelist.md) | 官服 S2C 0x10 属性帧可推面白名单（**不是 fork 快照**，放在本目录是按裁决落位）：16 份官服抓包里出现过的 374 种属性，推给玩家自己对象的 335 种＋只在视图行帧的 36 种＋只在其它对象上的 3 种；没有样本的战斗属性单列；机读表 `internal/attrdef/push_whitelist.txt` | 官服实证（2026-11-29；有新样本后重新生成） |

## 九、verified/ —— 已验证功能（真机通过）

只收真机验证通过的功能。同主题的协议细节、抓包证据和未做项都写在文档里；
其它目录里同主题的「真机待验」文档，凡与本目录冲突的以本目录为准。

| 文档 | 内容 | 状态 |
|---|---|---|
| [新手引导选择窗触发帧m427](verified/新手引导选择窗触发帧m427.md) | 「初出茅庐／再战江湖」黑幕选择窗由 S2C 自定义消息 **427（零参）** 触发，官服恒序 m346 [2,0] → m427 → 锁输入，位置在客户端 op09 之后的就绪簇；idx225 `FinishFreshmanRecStr` 不是弹窗条件；证据＝11 份抓包对比＋两套客户端引擎的 handler 表（下标即消息号，427＝`on_query_fresh_man`）；点选上行是 0x0A 信封 [972, 4.0/5.0]；本服线路抓取实证（弹窗 → 点「再战江湖」→ 跳过簇 → 解锁 → 切出副本）；「初出茅庐」线本服真机未走 | 已验证（2026-11-27） |
| [s2c-custommsg-handler-table-cn2026](verified/s2c-custommsg-handler-table-cn2026.tsv) · [aow](verified/s2c-custommsg-handler-table-aow.tsv) | S2C 自定义消息号 → handler 全表：CN 2026 引擎 dump 堆表 765 项、AOW 引擎脱壳镜像静态表 738 项（同序同义，下标即消息号；空名＝引擎原生） | 数据附录 |

## 十、草稿

| 文档 | 内容 | 状态 |
|---|---|---|
| [bug.txt](bug.txt) | 草稿本：历史变更日志 + 未结构化待办（含 2433 索引平移等待办项） | 草稿（未治理） |

## 十一、reference/ —— 实现参考与架构导览

| 文档 | 内容 | 状态 |
|---|---|---|
| [项目架构导览与模块接入点速查](reference/项目架构导览与模块接入点速查.md) | 本仓架构速查（目录/消息路由 dispatchCustom 链/配置 Catalog 模式/RoleState+RST1 持久化/进场帧编排/属性三层/GM）+ 新增玩法模块标准接入清单 + 关键符号速查；2026-11-30 全仓探索沉淀，做新功能前先读这篇免基础探索 | 现行参考 |
| [头衔系统参考实现-2433线](reference/头衔系统参考实现-2433线.md) | 头衔（TitleID@362 + title_rec@98 三列 [id,type,expire] + C2S msg295 + 0x10/0x11 帧布局）2433/server2 两线取长定版 + **身份（Origin）领取奖励线**（700/701/702/705/706/784→640、位图四表 344 行、origin.ini/prize 表服务端直读）；含概念澄清、客户端 lua 列语义证据、§八 本仓落地记录与数据源（Res data001.rep / testdata b002+b006） | 历史记录（已落地；真机待验） |
| [大轻功属性下标官方对齐修复说明](reference/大轻功属性下标官方对齐修复说明.md) | 大轻功属性下标官方对齐修复 | 现行参考 |
| [装备五维与招式威力词条生效说明](reference/装备五维与招式威力词条生效说明.md) | 装备五维与招式威力词条生效说明 | 现行参考 |
| [全仓审计报告与修复清单](reference/全仓审计报告与修复清单.md) | 2026-12-15 全仓审计（基线 `69d941f`），兼作修复待办：23 条编号问题（Must fix 7 / Should fix 13 / Nice to have 3）＋ 9 条未编号小问题，每条含触发用例、最小修法、验收标准与状态位，文末有修复记录表。Must fix＝选角包无状态检查（不登录可进任意角色、可复制自己角色）、单个客户端可让全服卡死、内网互连不验证对端（可冒充存储服、可打死进程）、两处数组越界崩溃（叠堆拖拽、`gm task … npc` 缺 ID）、一个 op07 即不可被选中、礼盒双开、时装穿上卸下卖出刷碎银；Should fix＝停服不存档、存储服逐条起协程致先存后读乱序、`s.aux` 只增不减、离线时间算成在线修炼、断线两处漏洞、红测与默认数据源缺内容、收招定时器不在事件循环、运维脚本按映像名强杀、四个鉴权缺口、脚本调用超时一次即永久禁用等 | 现行参考（修复待办） |
| [武学与内功机制文本（逐层描述抽取）](reference/武学与内功机制/README.md) | 官方客户端文本表（`string_skill_desc` / `string_buff_desc` / `desc` + `desc2` + `desc3` / `interface` / `stringname` 等 `.idres`）里全部内功与武学套路的逐层 / 逐档效果描述：367 套武学、2313 招、27477 条逐层描述（相邻层文本相同合并、变化片段加粗）、2656 个套路状态、207 条内功、9581 行逐层配置；内功「层 → 档」取自 `neigong_varprop.ini`，招式引用的状态取自 buff 表，套路全名以 `stringname.idres` 为准。按十三门派分册（武当、峨眉、丐帮、君子堂、唐门、锦衣卫、极乐谷、少林、天山派、昆仑派、明教、刑天城、巫墟，各一册武学 + 一册内功），星垂城（跨服战场，键带 `<门派>qj` 的各派星垂版武学 / 内功）单独两册，名字带古谱 / 绝世 / 无缺或列在阶位说明「江湖武学」页的归江湖册；每套标出宗派阶位说明里的身份（本门武学 / 门派绝学 / 镇派武学）与逐层获取途径——明教、巫墟的本门武学文本键挂在 `CS_jh_*` 下，已按阶位说明归回各派。共 47 个自动生成的 Markdown，README 含门派总览、键名规律、覆盖率核对与全量索引；生成器 `tools/skilltext/extract_skill_text.py`，要更新就改脚本重跑，勿手改 | 现行参考（自动生成） |

---

## 已合并/移除文档（2026-11-14 清理）

以下文档已合并入《[冲锋与打坐外服方言总集](combat/冲锋与打坐外服方言总集.md)》（原文可从
git 历史或 `docs-backup-20261114/` 检索）：

- 冲锋与打坐外服抓包分析及Go移植.md（18 轮移植实录；4 处结论被推翻）
- 技能pcapng移动交互与冲锋外服分析.md（§二距离结论被推翻，§一并入总集 §二）
- 冲锋自走触发链外服定版与差集.md（P0 系列两处被修正；终局并入总集 §四）
- 技能1pcapng多套路冲锋外服方言.md（定版主体并入总集 §一）
- lua64-analysis2.md（纯摘要，内容已被 lua64-analysis.md 全覆盖）

# 名俊与精修 VIP 系统设计书（2026-12-04 定稿；2026-12-05 落地）

> 状态：**核心已实现（2026-12-05；未提交、未部署、未真机）**——名俊 / 精修存档与帧层、
> 名俊卡与 VIP 道具使用、`gm vip`、历练转化无损、条件求值面、GM 面板、精修的梳妆阁套装
> 路径；落地记录与对本文的订正见 **§十二**，实现与本文不一致处以 §十二 为准。
> （原说明：协议依据均已用本仓客户端
> 源码与官方 0x0A 记录表钉死；vip_info_rec / blend_collect_suit 已补官服抓包逐字节对拍，
> 见 §12.2。）
> 参考工程核查结论：`9yin-go-server2` 与 `9yin-go-server1-2433` 均无 VIP 实现，
> 无可借鉴代码。

## 一、背景与现状

- 「名俊」在本服只是 env `NINEYIN_LIVEPOINT_VIP`（faculty.go:120 `livepointVip`）
  的**全服**历练无损开关：true=全员转化 100% 进修为；false=普通档 70% 修为 +
  30% 潜能。没有玩家级 VIP 状态。
- 登录挂载计划里有 `vip_info_rec`（entergen/mountplan.go:28）但
  `rowGenerators`（entergen/mount.go:41）没有它的行生成器——**零行推送**。
  客户端引擎 VipModule（`nx_value("VipModule")`）吃这张表，恒判非 VIP：
  主面板名俊按钮恒灰（form_main_player.lua `refresh_Vip_status`）、套装栏
  隐藏（form_suit_bar.lua `on_vip_info_rec_change`）、梳妆阁套装下拉/改名
  按钮隐藏（form_attire_jianghu.lua `on_main_form_open`）。
- 名俊卡物品（`card_item_001..005` / `vip_card_002` / `VIP_CARD_DIBAO`）在
  客户端只有文案键（stringname.idres / desc2.idres），物品静态表
  （resources/share/item/*.ini）**无行**——官方是充值商城物品。本服物品使用链
  在 `itemuse.go:151` 按 `Definition(configID)` 查目录，查不到直接拒。
- 精修（少侠精修 VT_JINGXIU）服务端零建模；梳妆阁套装保存（C2S 692 带
  `;index;flag` 尾段）在 attire.go:306 **留痕不受理**（注释原文「VIP 精修功能，
  这里只留痕不受理」）。

用户裁决（2026-12-04）：

1. GM 工具新增「开启名俊 / 开启精修」；
2. 接入名俊卡物品（使用加名俊天数）；
3. 精修开启要**连带受理梳妆阁套装保存路径**（692 套装尾段）。

## 二、协议依据（客户端源码钉死）

### 2.1 vip_info_rec 记录表

- 官方 0x0A 记录表（internal/clientdata/official_record_table.bin，解析器
  record_table.go）：**下标 41、7 列，列型 `[1,1,4,2,3,4,3]`**
  ＝ byte/byte/int64/u16/int32/int64/int32。
- 列义（lua64/util_vip.lua:14-20）：

  | 列 | 常量 | 型 | 语义 |
  |---|---|---|---|
  | 0 | VIR_TYPE | byte | VIP 型：1=VT_NORMAL 江湖名俊、2=VT_JINGXIU 少侠精修 |
  | 1 | VIR_STATUS | byte | 0/1 在期标志（UI 刷新只盯这列，见 form_main_player.lua `on_vip_info_rec_change`） |
  | 2 | VIR_VALID_TIME | int64 | 到期时间，**epoch 秒**（form_buyvip_confirm.lua `on_vip_changed`：`valid_time = g_buy_vip_time × 次数 + now`，now 取 `VipModule:GetServerSecond()`；is_week_get_prize 把 PRIZE_TIME 与 GetServerSecond() 同单位比较） |
  | 3 | VIR_FLAG | u16 | 标志位（自动寻路开关用；缺省 0） |
  | 4 | VIR_TOTAL_TIME | int32 | 累计 VIP **天数**（form_vip_info.lua 把它直接填进 ui_vip_alltime「累计时间：N 天」；官服大号包样本 38。~~初稿误记秒~~——2026-12-15 订正，见 §12.6） |
  | 5 | VIR_PRIZE_TIME | int64 | 每周奖励领取时间（不实现，0） |
  | 6 | （无名） | int32 | 引擎内部列，官方列义未知；填 0 |

- 消费方：引擎 VipModule 按型查行；Lua 侧 `is_vip(player, vip_type)` →
  `VipModule:IsVip`（util_vip.lua:43-49）。表绑定点：form_main_player.lua:235、
  form_vip_info.lua:36、form_buyvip_confirm.lua:23、form_bag(.new).lua、
  form_suit_bar.lua:36。
- 已知消费面（客户端）：
  - **名俊 VT_NORMAL**：历练转化速度无损（form_faculty.lua:87-110，
    `if not is_vip then speed = int(speed*0.7)`；本服 convertLivepoint 同口径）、
    主面板名俊按钮态、注释合并、商城 VIP 限购、寻路开关等；
  - **精修 VT_JINGXIU**：主界面套装栏显隐（form_suit_bar.lua:45-60）、梳妆阁
    套装下拉与改名按钮（form_attire_jianghu.lua:77-87）、套装槽 UI。
- C2S 301 `CLIENT_CUSTOMMSG_VIP_MSG`（client_custom_define.lua:188）：
  G_CMD_BUY_VIP=3 / LOGIN_INFO=4 / GET_VIPPRICE=7 等——充值流，**本期不接**
  （受理由 GM 与名俊卡替代）。S2C 365 `on_vip_msg`（custom_handler.lua:3064，
  2433 线 fxgamelogic-s2c-custommsg-table.txt:334 同证）只驱动买卡窗/奖励窗，
  VipModule 数据面走记录表行——**本期不发 365**。

### 2.2 名俊卡物品（天数全部来自 desc2.idres 官方描述）

| configID | 名字（stringname.idres） | 天数 | 备注 |
|---|---|---|---|
| card_item_001 | 名俊卡（30天） | 30 | desc2:28693 |
| card_item_002 | 名俊卡（15天） | 15 | desc2:28694 |
| card_item_003 | 名俊卡（60天） | 60 | desc2:28695 |
| card_item_004 | 名俊卡（90天） | 90 | desc2:28696 |
| card_item_005 | 江湖名俊卡（30天） | 30 | desc2:28697 |
| vip_card_002 | 江湖名俊卡（7天） | 7 | desc2:26775 |
| VIP_CARD_DIBAO | 御赐名俊腰牌 | 7 | desc2:49611，**「只有非江湖名俊才可右击使用」** |

全部加 **VT_NORMAL（名俊）**；没有任何卡片加精修。物品静态表无行 →
名字/描述客户端可显（键都在），图标列（Photo）服务端推空则格子无图标
（§九 可选优化）。

### 2.3 blend_collect_suit 记录表（套装路径）

- 官方 0x0A 表：**1 列，列型 `[7]`（窄字符串）**（official_record_table.bin：
  `blend_collect_suit\0` 名串止于偏移 4058，随后 `01 00`=1 列、`07`=窄串；
  同位 blend_collect_rec=4 列 [7,3,3,1]，与 entergen/attireframes.go:6 注释
  「下标 179」交叉验证解析正确）。
- 行义（form_attire_jianghu.lua）：套装下拉 5 项（SUIT_COUNI=5，:22），第 0 项
  是「当前」不落表；记录行 0..3 对应下拉 1..4（`for row = 0, SUIT_COUNI-2`，
  :726；`QueryRecord(BlendCollectSuitRec, row, 0)` 返回
  `"图纸cfg,图纸cfg,…"` 逗号串，:181/:727/:935）。
- 保存上行：`save_suit_with_no_form`（form_attire_save.lua:405）发
  **692 use_type 2** + `info .. ";" .. select_index .. ";" .. save_suit`——
  即现有 attireParsePairs（attire.go:274）已经切出的 `suitTail`
  （`"index;flag"`）；服务端注释里写的「use_type 3」与客户端实际不符
  （客户端套装保存走 use_type 2 带尾段；use_type 3 分支同样受理兜底）。
- 精修门控：combobox_suits / btn_edit_name 仅 `IsVip(VT_JINGXIU)` 可见
  （form_attire_jianghu.lua:77-87）；套装栏同理（form_suit_bar.lua:45-60）。

## 三、设计总览

```
rolestate（存档）        entergen（帧）                  fssoloworld（行为）
────────────────        ──────────────                  ──────────────────
VipEnd/VipTotal[3]  →   vip_info_rec 两行（登录/重入）   gm vip 命令
AttireSuits[4]      →   blend_collect_suit 4 行          名俊卡使用（msg31 分流）
                       RecordRebuildFrames 重推          692 套装尾段受理
                                                        convertLivepoint 名俊无损
```

数据流单向：状态只存 rolestate（落 nx_roles.role_state_json），帧全部可重放
（登录簇 / 切图重入 / 运行期 RecordRebuildFrames 重建）。

## 四、rolestate 层（internal/rolestate/rolestate.go）

```go
// ---- VIP 域（下标=VIP 型：1=江湖名俊 VT_NORMAL、2=少侠精修 VT_JINGXIU；0 弃用）----
VipEnd   [3]int64  `json:"vipEnd,omitempty"`   // 到期 epoch 秒；0=从未开启
VipTotal [3]int64  `json:"vipTotal,omitempty"` // 累计开启秒数（int32 列封顶）
// ---- 梳妆阁套装槽（blend_collect_suit 行内容，"cfg,cfg,…"；空串=空槽）----
AttireSuits [4]string `json:"attireSuits,omitempty"`
```

方法：

```go
// VipAddDays 续期：base = max(now, VipEnd[t])，VipEnd[t] = base + days*86400，
// VipTotal[t] += days*86400（对 int32 上限封顶）。返回新到期时间。
func (s *RoleState) VipAddDays(t int32, days int32) int64
// VipActive 在期懒判（end > now；t 越界 false）。到期无需 tick——判定点
// （转化/读数/UI 行 status）自然回落。
func (s *RoleState) VipActive(t int32) bool
// VipOff 直关：VipEnd[t]=0（Total 保留累计）。
func (s *RoleState) VipOff(t int32)
```

常量放 rolestate（单一源，fssoloworld 引用）：
`VipTypeNormal int32 = 1`、`VipTypeJingXiu int32 = 2`、`VipTypeCount = 3`。

旧档兼容：JSON 缺字段归零＝非 VIP、四套装槽空，无迁移。

## 五、entergen 层（新 internal/entergen/vipframes.go）

### 5.1 vip_info_rec 行

```go
// VipInfoRowFrames vip_info_rec 两行（恒推：type1 名俊 / type2 精修——引擎按
// 型查行，缺行=非 VIP；恒推两行让运行期只改列值即可驱动 UI）。
// cells = [type(byte), status(byte 0/1), endUnix(int64), 0(u16),
//          totalSec(int32 封顶), 0(int64), 0(int32)]
// （col4 单位 2026-12-15 订正为天、存档仍秒经 VipTotalDays 折算——见 §12.6）
func VipInfoRowFrames(id Identity, st *rolestate.RoleState) ([][]byte, error)
```

- 复用 `RecordAddRowFrame`（frames.go:242）+ `RecordByte/RecordInt/RecordInt64`
  （frames.go:210-212）；recordIndex 用
  `clientdata.MustRecordIndexByName("vip_info_rec")`（编码期 panic 暴露错绑）。
- 挂载：mount.go `rowGenerators["vip_info_rec"] = vipRows` —— 登录簇
  （sequence.go:115 `MountSequenceFrames`）与切图重入（sceneswitch.go:254）
  自动带行，**与官方行海同位**（MountPlan 位置 DailyLPRec 之后，mountplan.go:28
  既有顺序不动）。
- 运行期重推：`RecordRebuildFrames`（cardframes.go:56，倒序删→整表重加）——
  VIP 变更点调用（见 §六）。

### 5.2 blend_collect_suit 行

```go
// BlendCollectSuitFrames blend_collect_suit 恒推 4 行（含空槽——行号恒在，
// 运行期保存只 RecordGridFrame 改写 col0，不增删行）。
func BlendCollectSuitFrames(id Identity, st *rolestate.RoleState) ([][]byte, error)
// BlendCollectSuitClearFrames gm flush 重放前清 4 行（attireRepushPreclear 同款）。
func BlendCollectSuitClearFrames(objectID, ownerID uint32) [][]byte
// BlendCollectSuitGridFrame 单槽改写（保存套装时）。
func BlendCollectSuitGridFrame(id Identity, row int, list string) ([]byte, error)
```

推送位两处（与 blend_collect_rec 并排）：

- 登录簇：sequence.go:272 `BlendCollectFramesFor` 之后追加；
- 切图重入：sceneswitch.go:322 同位追加；
- `attireRepushPreclear`（attire.go:409）里加 Clear 调用。

## 六、fssoloworld 层

### 6.1 新文件 internal/fssoloworld/vip.go

```go
// vip.go 名俊/精修（vip_info_rec → 客户端 VipModule）＋名俊卡使用＋GM vip。
// 状态只在 rolestate；行帧全量可重放（登录/重入走挂载行海，运行期
// vipRepush 用 RecordRebuildFrames 倒序删→重加两行）。
```

- `vipRepush(pl)`：RecordRebuildFrames 重推 vip_info_rec 两行 → sendRoleSave。
- `vipGrant(pl, t, days)` / `vipOff(pl, t)`：写 rolestate → vipRepush → trace。
- 名俊卡表：

```go
// vipCardDays 名俊卡（desc2.idres 官方天数；全部加 VT_NORMAL 名俊）。
// DIBAO 御赐名俊腰牌：官方描述「只有非江湖名俊才可右击使用」——已名俊拒。
var vipCardDays = map[string]int32{
    "card_item_001": 30, "card_item_002": 15, "card_item_003": 60,
    "card_item_004": 90, "card_item_005": 30, "vip_card_002": 7,
    "VIP_CARD_DIBAO": 7,
}
```

- **使用链分流**（itemuse.go:151 `Definition` 查询**之前**插，无目录行的物品
  现在会在那里被「无模板行」拒掉）：

```go
if days, ok := vipCardDays[item.ConfigID]; ok {
    s.handleVipCardUse(pl, index, view, slot, days)
    return
}
```

- `handleVipCardUse` 帧序（瞬时受理、无读条——扩容包 script=Bag 同款
  「右击瞬时生效」口径；官服充值卡使用流无本地抓包样本）：
  1. DIBAO 且 `st.VipActive(VipTypeNormal)` → 静默拒 + trace（官方 desc 门；
     不发 82305——文案语义是「卡号已被使用」，错位）；
  2. 扣件：0x19(view, slot)，行有余量再 0x18（复用现有扣件帧序）；
  3. `VipAddDays(VipTypeNormal, days)` → `vipRepush`（行变更即驱动主面板
     按钮态等 UI）；
  4. trace `vip card %s used: +%d days → end=…`。
  不发 m1 提示（无对口的官方成功文案键；VipModule 行变化即可见反馈）。

### 6.2 历练转化口径（faculty.go:489 convertLivepoint）

```go
vip := livepointVip() || st.VipActive(rolestate.VipTypeNormal)
```

- 玩家名俊在期或 env 全员名俊 → 无损全进修为；
- `NINEYIN_LIVEPOINT_VIP` 语义保留为「全员名俊」总开关（faculty.go:118-122
  注释同步改写）；
- 精修**不**给转化无损（客户端 form_faculty.lua 只判 VT_NORMAL）。

### 6.3 GM 命令（gmcmd.go + vip.go）

```
gm vip <who>                                读数：两型 到期/剩余/累计
gm vip <who> <mingjun|jingxiu> <days|off>   开启/续期 N 天；off 直关
```

- `case "vip":` 进 gmcmd.go 主 switch；usage 行（gmcmd.go:102）追加 `vip`；
- 读数行样例：
  `>gm vip xxx: 名俊 end=2027-01-03 12:00:00 剩余=30d0h 累计=30d；精修 未开启`
  （「累计=2592000s」为初稿口径，2026-12-15 订正为天——见 §12.6）；
- days 范围 1..3650（10 年上限）；off 后 Total 保留；
- 生效即时：VipAddDays/VipOff → vipRepush；
- `gm state` 快照（gmcmd.go "state" case）补一行 VIP 概览（面板「角色状态」
  子页可读）。

### 6.4 梳妆阁套装路径（attire.go:286 handleAttireEquipBlend）

现状：`if useType == 3 || suitTail != ""` 只 trace 留痕（attire.go:306）。
改为：

```go
if useType == 3 || suitTail != "" {
    if !pl.roleState.VipActive(rolestate.VipTypeJingXiu) {
        s.trace("attire: 692 套装尾段非精修拒 use_type=%d tail=%q", useType, suitTail)
        // 不回滚后续配对处理——与现有「留痕跳过」口径一致
    } else if index, flag, ok := attireParseSuitTail(suitTail); ok && flag == 1 {
        // index 0..3 越界拒；图纸 cfg 列表 = pairs 的 cfg 位按序拼逗号串
        pl.roleState.AttireSuits[index] = suitList
        s.sendToClient(pl, BlendCollectSuitGridFrame(...))
        s.sendRoleSave(pl)
    }
}
```

- `attireParseSuitTail("index;flag")`（新助手，attire.go）：两段、都整数才 true；
- 套装内容取**图纸 cfg**（客户端 info 串的 item_name2 位＝draw_grid 的图纸
  ConfigID；uid 位是身上件实例——只作 attireBind 用，不进套装串）；
- 配对本身（attireBind 漏斗、行重推、377/16596 应答）**完全走现有逻辑**
  ——尾段只是额外把图纸组合落槽；
- 非精修带尾段：留痕（客户端 UI 本就进不去，畸形包兜底）。

## 七、GM 面板（internal/gmpanel/web/static/assets/js/）

- **pages/gm.js** `subSkill`（武学与修炼，:421 附近）在「演武收益倍率」块后
  新增「名俊 / 精修」块（同款式样）：
  - 型别下拉（名俊 mingjun / 精修 jingxiu）＋ 天数输入（缺省 30）；
  - 按钮：`开启/续费`（`gm vip <who> <型> <天>`）、`关闭`（`gm vip <who> <型> off`）、
    `读数`（`gm vip <who>`）；
  - hint：`gm vip：状态落档（vip_info_rec 行推送，客户端 VipModule 即时生效）`。
- **gmcomplete.js** `COMMANDS` 加条目：

```js
{ name: "vip", usage: "gm vip <who> [mingjun|jingxiu] [days|off]",
  desc: "名俊 / 精修开关（读数 / 开启续期 / 关闭；落档并即时推 vip_info_rec 行）",
  args: [WHO, OPT(SUB({
    mingjun: { label: "江湖名俊", args: [ANY(NUM("天数 1–3650", 1, 3650), ENUM([["off", "关闭"]]))] },
    jingxiu: { label: "少侠精修", args: [ANY(NUM("天数 1–3650", 1, 3650), ENUM([["off", "关闭"]]))] },
  }))] },
```

- gmcatalog_test.go 双向钉对（world case ↔ 前端 COMMANDS）自动覆盖新命令；
  jstest_test.go 方言回归表按需补 `gm vip` 一条。

## 八、测试计划

| 文件 | 用例 |
|---|---|
| internal/entergen/vipframes_test.go | 行帧 shape（recIdx=41、7 列、type1/2 两行、status/end/total 值位）；MountSequenceFrames 含 vip 两行；BlendCollectSuitFrames 4 行含空槽；GridFrame 单槽改写 |
| internal/fssoloworld/vip_test.go | VipAddDays 续期（未开=now+N / 在期=end+N）与 Total 累计；VipActive 懒判过期；gm vip 读数/设置/off；名俊卡使用：扣件 0x19+0x18、行重推、天数入账；DIBAO 已名俊静默拒；convertLivepoint 名俊在期无损 vs 过期回落 70/30（扩 faculty_test.go 既有断言） |
| internal/fssoloworld/attire_test.go（扩） | 692 带尾段：精修在期 → AttireSuits 落槽 + GridFrame + 落档；非精修 → 留痕不落槽；index 越界拒；flag=0 只应用不落槽 |
| internal/gmpanel | gmcatalog_test（双向钉对）自动过；jstest 方言表补 gm vip |
| internal/rolestate | VipAddDays/Active/Off 单测（含 int32 封顶） |

## 九、风险与口径

1. **vip_info_rec 行值无官服抓包逐字节对拍**。schema（列型/下标）来自官方
   0x0A 表、列义来自 util_vip.lua VIR_*、VALID_TIME 单位（epoch 秒）来自
   buyvip_confirm 公式——三重钉死但缺字节样本。真机以 VipModule 生效为准
   （主面板名俊按钮亮 = 通）。若 status 列不被引擎认，行值改推
   VALID_TIME=0 + STATUS=1 组合再试。
2. **名俊卡无客户端静态行**：名字/描述可显（stringname/desc2 键在），图标列
   推空则格子无图标、品质灰色。右键使用不受影响（m31 是通用入口，不查静态
   表）。可选优化：grantBagItem 后按天数取 Photo（~~vipCardDays 表~~ 2026-12-15
   已删——天数全走 CardValue/VipAddDays/名字「N天」，见 §12.6；挑现成 VIP 系
   icon 如 `icon\equip\b_cloth_vip_01.png`——不完美但可见）。
3. **VIR_TOTAL_TIME 是 int32 列**：存档累计秒封顶 `math.MaxInt32`（≈68 年）防
   溢出；下发折算天后封顶余量 ≈24855 天（2026-12-15 订正单位，见 §12.6）。
4. **到期瞬时性**：到期后 UI 不会自动刷新（要等行重推/重登）；官服有到期
   提醒文案族（systeminfo 60308-60313「名俊卡将在今天/明天/后天到期」）——
   一期不做（需每日 tick），留后续。
5. **充值流不接**：C2S 301 BUY_VIP / S2C 365 on_vip_msg / 修为兑换 235/3-5
   均不在本期（GM 与名俊卡已覆盖开 VIP 的全部路径）。
6. **套装保存的官服应答方言未知**：按现有 692 免费口径回 377/16596（套装
   路径与普通保存共用同一条应答）；若真机套装保存后下拉不刷新，再查
   form_attire_jianghu `on_combobox_suits_selected` 是否依赖服务端额外帧。
7. itemuse.go 分流点在 `Definition` 查询之前——**只有** vipCardDays 表内的
   configID 走名俊卡链，其余未知物品行为不变（仍拒）。

## 十、验证步骤（实现完成后）

1. `go build ./... && go test ./internal/...`（fssoloworld/entergen/gmpanel
   加 `-race`）。
2. 真机：
   - `gm vip <who> mingjun 30` → 主面板名俊按钮亮；修炼面板（N）转化速度
     按无损值显示（380/100s 满槽口径，不再 ×0.7）；
   - `gm item <who> card_item_001` → 背包右击 → `gm vip <who>` 读数 +30 天；
   - `gm vip <who> jingxiu 30` → 主界面套装栏出现、梳妆阁套装下拉/改名按钮
     出现；保存套装 → 重登后套装仍在（blend_collect_suit 行）；
   - `gm vip <who> mingjun off` → 转化回落 70/30、按钮回灰。
3. 存档往返：开 VIP → 下线重登 → 状态保持（role_state_json）。

## 十一、涉及文件清单

| 文件 | 改动 |
|---|---|
| internal/rolestate/rolestate.go | VipEnd/VipTotal/AttireSuits 字段 + VipAddDays/VipActive/VipOff + VIP 型常量 |
| internal/rolestate/*_test.go | VIP 域单测 |
| internal/entergen/vipframes.go（新） | VipInfoRowFrames / BlendCollectSuit(Grid/Clear)Frames |
| internal/entergen/mount.go | rowGenerators 注册 vip_info_rec |
| internal/entergen/sequence.go | 登录簇补 blend_collect_suit 行（BlendCollectFramesFor 后） |
| internal/entergen/vipframes_test.go（新） | 行帧 shape 回归 |
| internal/fssoloworld/vip.go（新） | vipRepush / vipGrant / vipOff / vipCardDays / handleVipCardUse / gmVipCommand |
| internal/fssoloworld/faculty.go | convertLivepoint 玩家名俊无损 + livepointVip 注释改写 |
| internal/fssoloworld/itemuse.go | handleUseItem 名俊卡 configID 分流（Definition 前） |
| internal/fssoloworld/gmcmd.go | case "vip" + usage 行 + gm state 快照补 VIP 行 |
| internal/fssoloworld/attire.go | 692 套装尾段精修受理（attireParseSuitTail + 落槽 + GridFrame）；attireRepushPreclear 补 Clear |
| internal/fssoloworld/sceneswitch.go | 切图重入补 blend_collect_suit 行推 |
| internal/fssoloworld/vip_test.go（新）/ attire_test.go（扩）/ faculty_test.go（扩） | 行为回归 |
| internal/gmpanel/web/.../pages/gm.js | subSkill「名俊 / 精修」块 |
| internal/gmpanel/web/.../gmcomplete.js | COMMANDS 加 vip 条目 |
| internal/gmpanel/jstest_test.go | 方言回归表按需补 gm vip |

## 十二、落地记录与订正（2026-12-05；未提交、未部署、未真机）

起因：用户「风物志的卡片使用没有激活对应的风物志。有些物品用了会给buff。明俊/名俊卡
开会员等。」（进度 §94）。§一的三条裁决都已落地：GM 开关（`gm vip`）、名俊卡使用、
精修连带梳妆阁套装保存路径。

### 12.1 已实现

- `internal/rolestate`：`vip.go`（`Vip{End, Total [3]}`、`VipAddDays / VipActive /
  VipOff`）；`RoleState.Vip`、`AttireSuits [4]string`（都 `omitzero`——结构体 / 定长
  数组上 `omitempty` 不起作用）、`AttireSuitCount`。
- `internal/entergen`：`vipframes.go`（`vip_info_rec` 恒两行整推 / 运行期改格 / 0x0D 在期
  位）；`attireframes.go` `BlendCollectSuitFrames / BlendCollectSuitGridFrame`。两张表都
  登记进挂载计划行源（`mount.go rowGenerators`）——登录 `PreReadyFrames` 与切图重入
  自动带行；`blend_collect_suit` 在 `MountPlan` 里紧跟兵录。
- `internal/fssoloworld`：`vip.go`（名俊卡 / VIP 道具预检、`itemUseGate`、`vipApply /
  vipOff`、`gm vip`）；`itemclass.go / itemuse.go` 接线；`faculty.go` 名俊在期转化无损；
  `combat.go / equippanel.go` 条件面 `VipStatus / SuperVipStatus`；`attire.go` 精修套装
  路径。
- GM / 面板：`gm vip <who> [mingjun|jingxiu] [days 1-3650|off]`；`gm state` 加 `>vip=`
  行（段内不带空格——面板按空格切 key=value）；`gm attire list` 列四个套装槽；
  `gmcomplete.js` `vip` 条目；`pages/gm.js` 武学与修炼页「名俊 / 精修」行。

### 12.2 官服帧（订正 §九.1「vip_info_rec 行值无官服抓包逐字节对拍」）

`tools/pcapdump` 转储 `资料\初始账号登陆-完整引导-女` / `跳过引导-男` / `大号登陆`：

- `vip_info_rec`（41）：首登＝逐行 `0x11` 零行 → `0x13 [r c0]=型` → `0x13 [r c2]=到期秒`；
  重入＝一张 `0x11` 两整行；运行期＝`0x13` 单格。非 VIP 号 status 0；行的型序不固定
  （客户端按型查行）。本服：登录 / 重入用重入形，运行期三张单格（到期秒 → 累计秒 →
  在期标志）。`entergen/vipframes_test.go` 逐字节对拍。
- `blend_collect_suit`（180，一列窄串）：首登＝四张单行 `0x11`（row 0..3，各
  `01 00 00 00 00`＝空窄串）；重入＝一张 `0x11` 四整行——**恒四行含空槽**。首登记录
  行的序是兵录 178 → 180 → 41。`entergen/attireframes_test.go` 行体逐字节对拍。

### 12.3 对本文的订正

1. §一 / §2.2「名俊卡物品静态表无行」不成立：部署根 `Res\ini\Item\ItemUse.xml` 里有行
   ——`card_item_001..004` 是 `PointItem CardType=0`（行上没有天数列）；`CardType=2/3` 的
   `CardValue` 就是天数（御赐名俊腰牌 `VIP_CARD_DIBAO` CardType 3）；`VipItem VipAddDays`
   （sd_021 / sd_027 / VIP_CARD_NEW / vip_leave_001）；`card_item_005 / vip_card_002` 目录
   里没有。天数来源＝`CardValue / VipAddDays` → `vipCardDays` 表 → 名字里的「N天」。
   `CardType=1` 金券（4 件，加黄金）未接。
2. §6.1 的分流点没有照做：名俊卡走使用链的类树预检（`itemUsePlannerClasses` 的
   `PointItem / VipItem` 族，optional）＋数据形态兜底，不是 `Definition` 之前按
   configID 分流；无功能包的 VIP 道具放行瞬时受理。
3. 御赐腰牌的门：`UseCondition=18800` 走 `condrule.Blocked`，在期拒收回 `m1[1, Desc]`
   （新增 `condrule.Desc`），不是静默拒。
4. 运行期不用 `RecordRebuildFrames`：官服运行期是 `0x13` 单格（§12.2）。
5. 多做了两项：玩家属性 `VipStatus`(170) / `SuperVipStatus`(171)——客户端一键换装栏 /
   VIP 表情 / 聊天脸直读（0x0D 在期才带、变更 0x10 推）；条件求值面同两名（原只看 env
   开关）。
6. §5.2 套装行不在 `sequence.go / sceneswitch.go` 里手推，登记进挂载计划；
   **`attireRepushPreclear` 不清这张表**——`gm flush` 重放的 `ReadyFrames` 不含挂载计划
   行族（兵录 / vip_info_rec / blend_collect_suit），清了不会重推。
7. §6.4 套装尾段按客户端 `form_attire_jianghu.lua` 重核：带 `;index;flag` 尾段的保存
   （`save_suit_with_no_form`）送来的配对是全量形象（`fresh_draw_grid` 先 unlink 四个
   部位、只挂套装里的图纸）→ 没被配对到的可融合槽位解绑；flag 1 落槽并推改格帧。
   `use_type 3` 是主界面套装栏点槽（`select_jh_suit`，info 只有槽号）→ 把存档的套装套到
   身上、不回 377；空槽不受理。非精修一律留痕。无官服 692 样本，这一节只有客户端源码依据。

### 12.4 没做 / 待核

- 名俊卡 / 卡牌道具 / buff 物品的使用都没有官服 m31 样本：应答帧形只有单测，要真机核。
- 到期没有 tick（§九.4 同）；充值流不接（§九.5）。
- `VipValidTime / TotalVipTime` 两个玩家属性没推（单位不明，客户端 Lua 不读）。

### 12.5 同日审核

实现落地后用户「审核代码」，订正代码七处＋测试覆盖缺口一处、补七条用例（明细在进度 §94「同日审核订正八处」）；
与本设计书相关的两条：御赐腰牌的门槛在数据形态路径（类树缺席）下原被吞成零应答，已修；
`VipStatus` 条件面的求值器在 buff 物品、名俊卡两处同用（`itemUseGate`）。

### 12.6 订正（2026-12-15）：VIR_TOTAL_TIME 单位＝天；删 vipCardDays 硬编码表

用户报「下发的名俊累计时间有问题，要折算成天」——取 `资料\大号登陆.pcapng`（tools/pcapdump
＋ tmp/itemuse_probe/find_rec_frames.py 41）重解 vip_info_rec 行，官服实证：

- 大号名俊行：`01 00 …到期 2017-09-12…、col4＝38`；精修行 `02 00 …到期 2026-08-21…、
  col4＝0`。客户端 form_vip_info.lua `set_vip_time` 把本列直接填进
  `ui_vip_alltime＝江湖名俊累计时间：{@0:days} 天`——**单位是「天」，不是秒**。
- 订正 §2.1 列义表与 §5.1 cells 注释：col4 `totalSec` → `totalDays`；§6.3 读数样例
  「累计=2592000s」→「累计=30d」。
- 本仓实现：存档 `rolestate.Vip.Total` 仍是秒（int32 列封顶语义不变、VipAddDays 只按
  整天累加），下发前经新面 `VipTotalDays(t)`（rolestate/vip.go）折算——行整推
  （VipInfoRowCells）、运行期改格（VipInfoChangeFrames）、`gm vip` 读数 / off 回执都走它。
- 顺带订正 §12.2 / vipframes.go 头注的「官服大号包该列（col6）与 VIR_FLAG 同值
  （38/38）」：大号行值实为 col3 FLAG＝0、col4 TOTAL＝38、col6＝38——col6 与
  **VIR_TOTAL_TIME** 同值，不是 VIR_FLAG；col6 列义仍未知、仍填 0。
- `vipCardDays` 硬编码表删除（同条用户诉求「特权不要硬编码」）：官方 ItemUse.xml
  CardType=0 只有 card_item_001..004 四行、名字都带「N天」，正则兜底（vipDayPattern）
  已全覆盖；天数来源收敛为 CardValue / VipAddDays / 名字「N天」三档，全走客户端数据，
  不另立表（改判 TestVipItemDays 的「表里的天数」用例）。
- 特权配置化裁决：客户端 24 条特权文案（ui_viptype/ui_tequan 族）本就是客户端自己的
  配置（ini/vip_info.ini＋interface.idres），服务端不下发；服务端已生效的名俊 / 精修特权
  是各功能点的在期门（历练转化 / 离线修炼 / 采集限次 / NeedVip 任务 / 套装保存 / 条件面）
  ＋唯一数值常量（非名俊历练转化 70%，form_faculty.lua 同式）——都不适合再立一份会漂移
  的服务端配置表；将来要调数值走既有 gm ratio 键模式。

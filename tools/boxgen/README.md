# boxgen — 九阴箱包 / 武学包 / 内功包还原与条件脚本工具

从客户端模板与描述文本还原箱包开出内容，一个工具做完全链路（还原 → 两张 XML 表 → Lua 脚本 →
服务端开包配置）。原先的独立工具 `tools/gen_item_boxes` 已并入：`item_boxes.xml` 由本工具直接合成，
不再起 `go run` 子进程。一次性产出：

- `testdata/share/drop/box_contents.xml` — 固定全发清单（规范大小写）
- `testdata/share/drop/box_conditional.xml` — 条件分支 / 随机多选一规则表
- `testdata/share/drop/boxgen_report.tsv` — 全量 15,476 箱逐行还原报告
- `testdata/lua/item/box/*.lua` + `box_runtime.lua` — 条件/随机开包 Lua 脚本
- `testdata/ini/Item/item_boxes.xml` — 服务端开包配置（固定清单 + 数据根 `drops_mvp.json` 权重包 + 缺包兜底阶梯；`build` 自动生成，也可单跑 `itemboxes`）

---

## 常用命令

```bash
# 1. 一键全量构建（还原 + 两张 XML 表 + Lua 脚本 + item_boxes.xml）
python -I tools/boxgen/boxgen.py build

# 只重建服务端开包配置（手里已有 box_contents.xml 时；build 会自动做这一步）
python -I tools/boxgen/boxgen.py itemboxes -root <Res> [-contents <box_contents.xml>] [-out <item_boxes.xml>]

# 2. 查看单个或多个箱的还原详情（支持精确 ID 或名称关键字）
python -I tools/boxgen/boxgen.py inspect box_20160603_txlh_fc_001 huodong_lzs_002
python -I tools/boxgen/boxgen.py inspect 施毒石礼包

# 3. 检索箱子（支持按关键字 / 状态 / 分类过滤）
python -I tools/boxgen/boxgen.py search 凌云心经 --category 内功
python -I tools/boxgen/boxgen.py search --status rule/sex
python -I tools/boxgen/boxgen.py search --status unresolved/school --limit 50

# 4. 查看分类与状态统计
python -I tools/boxgen/boxgen.py stats

# 5. 校验全部还原结果与 Lua 脚本（先跑编解码回归；可选附带 Go 侧装载与行为单测）
python -I tools/boxgen/boxgen.py verify --go-test

# 回归测试单独跑（判定树的嵌套形态 / 覆写表 / 上一版对照表的装载 / item_boxes.xml 合成）；
# 带 NINEYIN_BOXGEN_ROOT=<数据根> 时多跑一条「仓内 item_boxes.xml 能由仓内对照表 + 数据根 原样重出」
python -I tools/boxgen/test_boxgen.py

# 6. 同步部署到运行期 Res 目录（默认仅预览，加 --apply 才实际写入）
python -I tools/boxgen/boxgen.py deploy -to E:/Game/9yin/9yin-server-go2/Res
python -I tools/boxgen/boxgen.py deploy -to E:/Game/9yin/9yin-server-go2/Res --apply
```

常用可选参数：
- `-root <Res>`：指定数据根（默认 `E:/Game/9yin/9yin-server-go2/Res`）
- `-text <dir>`：指定文本目录 `text/chineses`（可重复多次，先给的优先；缺省自动拼 `<root>/text/chineses` 与 `E:/Workspace/project/game/resources/text/chineses`）
- `-out <dir>`：产物输出目录（默认仓内 `testdata`）
- `-overrides <file>`：人工覆写表（默认若存在 `tools/boxgen/overrides.xml` 自动生效）

---

## XML 方言

两张表都是「箱 → 开出物」，箱号一律小写、按键排序；写 / 读互逆（`boxgen.py` 的 `contents_doc` /
`read_contents`、`conditional_doc` / `read_rules`），回归测试在 `test_boxgen.py`。数据根里若只有旧版
`box_contents.json`，仍当上一版对照表（legacy）读，解不动则当空表并在 stderr 留一行警告；数据根的
`drops_mvp.json` 是参考端自制片，不是本工具产物，未改。

`box_contents.xml`（固定全发；`item_boxes.xml` 的 `<Box>` 由它来）：

```xml
<BoxContents note="…">
  <Box id="12ynewbox_djxx_01">
    <Item item="12ynewbox_djxx_02" min="1" max="1"/>
    <Item item="Game_item_mt_001" min="20" max="20"/>
  </Box>
</BoxContents>
```

`box_conditional.xml`（条件 / 随机；节选）：`on` 是分支依据（sex / stage / data / pick…），
`fallback` 是条件值宿主读不到时取的第几支（没有就不写）；`<Base>` 各支都发，每支一个
`<Branch>`，`<Grants>` 命中即发，`<Pick>` 随机取一：

```xml
<BoxConditional note="…">
  <Box id="box_2015sdlb_fc_001" name="双旦佳节礼包" on="sex">
    <Desc>右击使用，…</Desc>
    <Base>
      <Item item="item_lzy_cbt_yddy001" amount="10" name="精致月凝内修丹"/>
    </Base>
    <Branch label="女性角色">
      <When prop="Sex" eq="0"/>
      <Grants>
        <Item item="size_01" amount="1" name="孕心果露"/>
      </Grants>
    </Branch>
  </Box>
</BoxConditional>
```

`<When>` 判定树写在元素上：属性比较是 `prop` 配 `eq` / `ne` / `ge` / `le`，`unk` 是宿主读不到的
条件，`else="1"` 是无条件支；组合用子组 `<All>`（且）/ `<Any>`（或）/ `<Not>`（非），里面再放
`<When>`。描述里混进 XML 1.0 装不下的字符（控制字符）时写出即报错，不落坏档。

---

## item_boxes.xml（服务端开包配置）

`internal/itembox` 读它，格式见该文件头的注释。三源合成：

| 块 | 来源 | 规则 |
|---|---|---|
| `<Box>` | `box_contents.xml` 的固定全发 | 键小写合并；开出物 ID 按 `ini/Item/*.xml` 模板行规范大小写；数量照录（>999 的大额条目不截断）；箱子互含成环的条目剔除（开了扣 1 件又发回自身，无限刷） |
| `<Package>` | 数据根 `share/drop/drops_mvp.json` 的权重包 | 只保留被箱类行引用到的（`ini/Item/ItemBox.xml` 的 `DropID` ∪ `CompensateItemRec` 的 ref）；条目 `weight>0`、`min≥1`、`max≥min`、`max≤999`；`ItemBox.xml` 缺席就不按引用过滤并提示 |
| `<Fallback>` | 常量 | 缺包兜底阶梯 4 条（2433 线 `dropFallbackLadder` 原样） |

输出按键排序，同一份源两次生成逐字节一致；XML 头带三份源的 md5。`build` 写完 `box_contents.xml`
就地合成；`itemboxes` 子命令从现成的 `box_contents.xml` 单做这一步（缺省读
`<root>/share/drop/box_contents.xml`，写到 `testdata/ini/Item/item_boxes.xml`）。

---

## 人工补充 / 覆写（`tools/boxgen/overrides.xml`）

对风味文案、按门派发放等无法从描述自动还原的箱子，可在 `tools/boxgen/overrides.xml` 增补，重跑 `build` 不会丢失。每箱一个 `<Box>`（箱号不分大小写），`<Fixed>`（固定清单）与 `<Rule>`（条件规则，方言同 `box_conditional.xml` 的 `<Box>`）二选一：

> 仓里这份现有内容＝2433 线旧表（go2 `Res` 的 `share/drop/box_contents.json`）里描述还原不出的 148 箱，2026-12-03 拷入；只收「没有还原」的箱——能从描述重建的箱不进这张表（覆写会盖掉自动还原）。数据根里若还有旧版 `box_contents.json`，两者内容同源、不冲突（覆写优先生效）。

```xml
<?xml version="1.0" encoding="utf-8"?>
<Overrides>
  <Box id="box_example_fixed" note="人工补充固定清单">
    <Fixed>
      <Item item="yaopin_00500" amount="10"/>
    </Fixed>
  </Box>
  <Box id="box_example_cond" note="人工补充按性别分支">
    <Rule on="sex">
      <Base>
        <Item item="yaopin_00100" amount="5"/>
      </Base>
      <Branch label="男">
        <When prop="Sex" eq="1"/>
        <Grants><Item item="size_02"/></Grants>
      </Branch>
      <Branch label="女">
        <When prop="Sex" eq="0"/>
        <Grants><Item item="size_01"/></Grants>
      </Branch>
    </Rule>
  </Box>
</Overrides>
```

条目 `<Item item="…">` 的 `amount` 可省（缺省 1）。`<Rule>` 可带 `fallback="0"`（条件属性读不到时取首支）；没写 `<When>` 的分支即 else。

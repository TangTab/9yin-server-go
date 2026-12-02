# boxgen — 九阴箱包 / 武学包 / 内功包还原与条件脚本工具

从客户端模板与描述文本还原箱包开出内容，一次性产出：

- `testdata/share/drop/box_contents.json` — 固定全发清单（规范大小写）
- `testdata/share/drop/box_conditional.json` — 条件分支 / 随机多选一规则表
- `testdata/share/drop/boxgen_report.tsv` — 全量 15,476 箱逐行还原报告
- `testdata/lua/item/box/*.lua` + `box_runtime.lua` — 条件/随机开包 Lua 脚本
- `testdata/ini/Item/item_boxes.xml` — 服务端开包配置（自动调用 `tools/gen_item_boxes` 生成）

---

## 常用命令

```bash
# 1. 一键全量构建（还原 + Lua 脚本 + item_boxes.xml）
python -I tools/boxgen/boxgen.py build

# 2. 查看单个或多个箱的还原详情（支持精确 ID 或名称关键字）
python -I tools/boxgen/boxgen.py inspect box_20160603_txlh_fc_001 huodong_lzs_002
python -I tools/boxgen/boxgen.py inspect 施毒石礼包

# 3. 检索箱子（支持按关键字 / 状态 / 分类过滤）
python -I tools/boxgen/boxgen.py search 凌云心经 --category 内功
python -I tools/boxgen/boxgen.py search --status rule/sex
python -I tools/boxgen/boxgen.py search --status unresolved/school --limit 50

# 4. 查看分类与状态统计
python -I tools/boxgen/boxgen.py stats

# 5. 校验全部还原结果与 Lua 脚本（可选附带 Go 侧全量 VM 装载与行为单测）
python -I tools/boxgen/boxgen.py verify --go-test

# 6. 同步部署到运行期 Res 目录（默认仅预览，加 --apply 才实际写入）
python -I tools/boxgen/boxgen.py deploy -to E:/Game/9yin/9yin-server-go2/Res
python -I tools/boxgen/boxgen.py deploy -to E:/Game/9yin/9yin-server-go2/Res --apply
```

常用可选参数：
- `-root <Res>`：指定数据根（默认 `E:/Game/9yin/9yin-server-go2/Res`）
- `-text <dir>`：指定文本目录 `text/chineses`（可重复多次，先给的优先；缺省自动拼 `<root>/text/chineses` 与 `E:/Workspace/project/game/resources/text/chineses`）
- `-out <dir>`：产物输出目录（默认仓内 `testdata`）
- `-overrides <file>`：人工覆写表（默认若存在 `tools/boxgen/overrides.json` 自动生效）

---

## 人工补充 / 覆写（`tools/boxgen/overrides.json`）

对风味文案、按门派发放等无法从描述自动还原的箱子，可在 `tools/boxgen/overrides.json` 增补，重跑 `build` 不会丢失：

```json
{
  "boxes": {
    "box_example_fixed": {
      "note": "人工补充固定清单",
      "fixed": [
        { "item": "yaopin_00500", "amount": 10 }
      ]
    },
    "box_example_cond": {
      "note": "人工补充按性别分支",
      "rule": {
        "on": "sex",
        "base": [{ "item": "yaopin_00100", "amount": 5 }],
        "branches": [
          { "when": { "prop": "Sex", "eq": 1 }, "label": "男", "grants": [{ "item": "size_02", "amount": 1 }] },
          { "when": { "prop": "Sex", "eq": 0 }, "label": "女", "grants": [{ "item": "size_01", "amount": 1 }] }
        ]
      }
    }
  }
}
```

`when` 支持：`"else"`、`{"prop": "Sex|PowerLevel|GameStep|VipStatus|School|Force|NewSchool", "eq|ne|ge|le": ...}`、`{"all": [...]}`、`{"any": [...]}`、`{"not": ...}`、`{"unk": "..."}`；可选 `"fallback": 0`（条件属性读不到时取首支）。

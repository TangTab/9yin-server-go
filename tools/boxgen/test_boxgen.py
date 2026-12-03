# -*- coding: utf-8 -*-
"""boxgen 回归测试——XML 方言写 / 读互逆、人工覆写表、上一版对照表的装载、item_boxes.xml 合成
（原独立工具 gen_item_boxes 的测试移植）。

真实数据里判定树只有 else / 属性等值 / unk 三种叶子；嵌套组合（All / Any / Not、区间、字符串
比较值、与 unk 并存）只有这里兜。直接跑：

    python -I tools/boxgen/test_boxgen.py

带数据根的用例（NINEYIN_BOXGEN_ROOT，缺省 boxgen 的 -root 缺省值）在数据根不存在时整组跳过。
"""
import contextlib
import io
import json
import os
import re
import sys
import tempfile
import unittest
import xml.etree.ElementTree as ET
from types import SimpleNamespace

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

import boxgen  # noqa: E402

REPO = os.path.abspath(os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", ".."))
DATA_ROOT = os.environ.get("NINEYIN_BOXGEN_ROOT", boxgen.DEFAULT_ROOT)

WHENS = [
    "else",
    {"prop": "Sex", "eq": 1},
    {"prop": "Sex", "ne": 0},
    {"prop": "PowerLevel", "ge": 3, "le": 9},
    {"prop": "GameStep", "eq": "abc"},  # 比较值不是整数（_val 落回字符串）
    {"unk": "cond 123 缺行"},
    {"prop": "Sex", "eq": 1, "unk": "Func 19 九阴志 & 阶段"},  # 叶子上同时带 unk
    {"all": ["else", {"prop": "Sex", "eq": 1}]},  # else 出现在子组里
    {"any": [{"prop": "Sex", "eq": 1}, {"unk": "u"}], "unk": "a | b"},
    {"not": {"prop": "Sex", "eq": 1}},
    {"not": {"all": [{"prop": "A", "ge": 1}, {"any": [{"prop": "B", "eq": 2}, {"not": {"prop": "C", "eq": 3}}]}]}},
    {"all": [{"prop": "A", "eq": 1}], "any": [{"prop": "B", "eq": 2}]},  # 一般形态：all / any 并存
]
TEXTS = [  # (箱名, 描述, 备注)——引号 / 尖括号 / & / 换行 / 首尾空白都要原样读回
    ('“大侠很忙折扣券”礼包', '右击使用，获得 A & B <C> "D" \'E\'\n第二行', '备注 <带> & "引号"'),
    ("首尾空白", "  开头空白\n\n末尾空白  \n", ""),
    ("空描述", "", "只有备注"),
]
OVERRIDES = """<?xml version="1.0" encoding="utf-8"?>
<Overrides>
  <Box id="Box_Example_Fixed" note="人工补充固定清单">
    <Fixed>
      <Item item="yaopin_00500" amount="10"/>
      <Item> yaopin_00100 </Item>
    </Fixed>
  </Box>
  <Box id="box_example_cond">
    <Rule on="sex" fallback="0">
      <Base><Item item="yaopin_00100" amount="5"/></Base>
      <Branch label="男">
        <When prop="Sex" eq="1"/>
        <Grants><Item item="size_02"/></Grants>
      </Branch>
      <Branch label="else 支"><When else="1"/></Branch>
    </Rule>
  </Box>
  <Box id="box_rule_only_whenless">
    <Rule>
      <Branch><Pick><Item item="a" amount="2"/></Pick></Branch>
    </Rule>
  </Box>
  <Box id="box_nested">
    <Rule on="override">
      <Branch label="非"><When><Not><When prop="Sex" eq="1"/></Not></When><Grants><Item item="q"/></Grants></Branch>
    </Rule>
  </Box>
</Overrides>
"""


class Names(object):
    """只带 name_of 的 Context 替身：名字＝物品号加前缀，比对时一眼能看出串没串。"""

    @staticmethod
    def name_of(item):
        return "名:" + item


def grants(*pairs):
    return [boxgen.Grant(item, amount, "test") for item, amount in pairs]


def entries(gs):
    return [{"item": g.item, "amount": g.amount, "name": Names.name_of(g.item)} for g in gs]


def rule(when, fallback=None):
    return {"on": "sex", "fallback": fallback, "base": grants(("base_item", 2)),
            "branches": [{"when": when, "label": '支 "甲" <&>', "grants": grants(("g1", 1)), "pick": [], "unknown": "drop_x"},
                         {"when": "else", "label": "", "grants": [], "pick": grants(("p1", 1), ("p2", 3)), "unknown": ""}]}


def expected(name, desc, note, r):
    return {"name": name, "desc": desc[:400], "note": note, "on": r["on"], "fallback": r["fallback"],
            "base": entries(r["base"]),
            "branches": [{"when": b["when"], "label": b["label"], "grants": entries(b["grants"]),
                          "pick": entries(b["pick"]), "unknown": b["unknown"]} for b in r["branches"]]}


def to_recon(key, v):
    """read_rules 读回的一条 → conditional_doc 能写的 Recon 替身。"""
    def gs(lst):
        return [boxgen.Grant(x["item"], x["amount"], "test") for x in lst]

    return SimpleNamespace(key=key, name=v["name"], desc=v["desc"], note=v["note"], rule={
        "on": v["on"], "fallback": v["fallback"], "base": gs(v["base"]),
        "branches": [{"when": b["when"], "label": b["label"], "unknown": b["unknown"],
                      "grants": gs(b["grants"]), "pick": gs(b["pick"])} for b in v["branches"]]})


def br(when, label="", grants_=(), pick=(), unknown=""):
    return {"when": when, "label": label, "grants": list(grants_), "pick": list(pick), "unknown": unknown}


WANT_OVERRIDES = {
    "box_example_fixed": {"note": "人工补充固定清单",
                          "fixed": [{"item": "yaopin_00500", "amount": 10}, {"item": "yaopin_00100"}]},
    "box_example_cond": {"note": "", "rule": {
        "on": "sex", "fallback": 0, "base": [{"item": "yaopin_00100", "amount": 5}],
        "branches": [br({"prop": "Sex", "eq": 1}, "男", grants_=[{"item": "size_02"}]), br("else", "else 支")]}},
    "box_rule_only_whenless": {"note": "", "rule": {
        "on": "", "fallback": None, "base": [], "branches": [br("else", pick=[{"item": "a", "amount": 2}])]}},
    "box_nested": {"note": "", "rule": {
        "on": "override", "fallback": None, "base": [],
        "branches": [br({"not": {"prop": "Sex", "eq": 1}}, "非", grants_=[{"item": "q"}])]}},
}


class TmpDirTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.dir = tmp.name

    def path(self, *parts):
        return os.path.join(self.dir, *parts)

    def write(self, rel, text):
        path = self.path(*rel.split("/"))
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with open(path, "w", encoding="utf-8", newline="\n") as f:
            f.write(text)
        return path

    def read(self, path):
        with open(path, "rb") as f:
            return f.read()


class CodecTest(TmpDirTest):
    def build(self):
        conds = {}
        for i, when in enumerate(WHENS):
            name, desc, note = TEXTS[i % len(TEXTS)]
            key = "box_%02d" % i
            conds[key] = SimpleNamespace(key=key, name=name, desc=desc, note=note, rule=rule(when, i % 3 or None))
        return conds

    def test_when_shapes_round_trip(self):
        conds = self.build()
        path = self.path("box_conditional.xml")
        boxgen.write_xml(boxgen.conditional_doc(Names, conds), path)
        self.assertEqual(boxgen.read_rules(path),
                         {k: expected(c.name, c.desc, c.note, c.rule) for k, c in conds.items()})

    def test_rewrite_is_byte_identical(self):
        path = self.path("box_conditional.xml")
        boxgen.write_xml(boxgen.conditional_doc(Names, self.build()), path)
        first = self.read(path)
        back = {k: to_recon(k, v) for k, v in boxgen.read_rules(path).items()}
        boxgen.write_xml(boxgen.conditional_doc(Names, back), path)
        self.assertEqual(self.read(path), first)

    def test_contents_round_trip(self):
        fixed = {"b_c": grants(("x_1", 3), ("y_2", 1)), "b_a": grants(("z", 999999)), "b_empty": []}
        path = self.path("box_contents.xml")
        boxgen.write_xml(boxgen.contents_doc(fixed), path)
        self.assertEqual(boxgen.read_contents(path), {
            "b_a": [{"item": "z", "min": 999999, "max": 999999}],
            "b_c": [{"item": "x_1", "min": 3, "max": 3}, {"item": "y_2", "min": 1, "max": 1}],
            "b_empty": []})
        self.assertTrue(self.read(path).startswith(b"<?xml version='1.0' encoding='utf-8'?>\n<BoxContents "))

    def test_dialect_is_pinned(self):
        """方言钉死：元素 / 属性名是仓内两份真档与 README 的口径，改名要连 testdata 一起重出。"""
        root = boxgen.contents_doc({"b": grants(("x", 3))})
        self.assertEqual(ET.tostring(root.find("Box"), encoding="unicode"), '<Box id="b"><Item item="x" min="3" max="3" /></Box>')
        self.assertEqual(ET.tostring(boxgen.when_el({"prop": "Sex", "eq": 1, "unk": "u"}), encoding="unicode"),
                         '<When prop="Sex" eq="1" unk="u" />')
        self.assertEqual(ET.tostring(boxgen.when_el("else"), encoding="unicode"), '<When else="1" />')

    def test_control_characters_fail_loudly(self):
        """XML 1.0 装不下的字符：ElementTree 写出不拦，write_xml 回读自检报错且不落档。"""
        path = self.path("bad.xml")
        for field in ("desc", "name"):
            for bad in ("\x0b", "\x01", "\x00"):
                r = SimpleNamespace(key="box_bad", name="n", desc="", note="", rule=rule("else"))
                setattr(r, field, "a" + bad + "b")
                with self.assertRaises(ET.ParseError):
                    boxgen.write_xml(boxgen.conditional_doc(Names, {"box_bad": r}), path)
                self.assertFalse(os.path.exists(path))

    def test_num_follows_context_val(self):
        for v, want in ((" 3 ", 3), ("3_000", 3000), ("abc", "abc"), ("  abc  ", "abc"), ("3.0", "3.0"), ("０３", 3)):
            self.assertEqual(boxgen.num(v), want, repr(v))
            self.assertEqual(boxgen.Context._val(v), want, repr(v))


class OverridesTest(TmpDirTest):
    def test_load(self):
        path = self.write("overrides.xml", OVERRIDES)
        # 键归一小写；条目缺 amount 不补键（缺省 1 由 apply_override 补）；缺 <When> 的分支是 else
        self.assertEqual(boxgen.load_overrides(path), WANT_OVERRIDES)

    def test_absent(self):
        self.assertEqual(boxgen.load_overrides(self.path("nope.xml")), {})
        self.assertEqual(boxgen.load_overrides(""), {})

    def test_requires_id(self):
        with self.assertRaises(ValueError):
            boxgen.load_overrides(self.write("bad.xml", "<Overrides><Box><Fixed/></Box></Overrides>"))

    def test_empty_not_is_an_error(self):
        with self.assertRaises(ValueError):
            boxgen.load_overrides(self.write("bad.xml", '<Overrides><Box id="b"><Rule><Branch><When><Not/></When>'
                                                                "</Branch></Rule></Box></Overrides>"))

    def test_applies_onto_recon(self):
        """覆写 → Recon → Lua：XML 里手写的嵌套 Not 要原样走到脚本的判定里。"""
        spec = boxgen.load_overrides(self.write("overrides.xml", OVERRIDES))
        ctx = SimpleNamespace(lower={k: k for k in ("yaopin_00500", "yaopin_00100", "size_02", "a", "q")},
                              merge=boxgen.Context.merge)
        r = SimpleNamespace(key="box_nested", fixed=[grant for grant in grants(("q", 9))], rule=None, residual=["x"], status="", note="")
        boxgen.apply_override(ctx, r, spec["box_nested"])
        self.assertEqual((r.status, r.fixed, r.residual), ("rule/override", [], []))
        self.assertEqual(r.rule["on"], "override")
        self.assertEqual(boxgen.lua_when(r.rule["branches"][0]["when"]), '{ ["not"] = { prop = "Sex", eq = 1 } }')
        self.assertEqual([(g.item, g.amount) for g in r.rule["branches"][0]["grants"]], [("q", 1)])

        r = SimpleNamespace(key="box_example_cond", fixed=[], rule=None, residual=[], status="", note="")
        boxgen.apply_override(ctx, r, spec["box_example_cond"])
        self.assertEqual((r.rule["on"], r.rule["fallback"]), ("sex", 0))
        self.assertEqual([(g.item, g.amount) for g in r.rule["base"]], [("yaopin_00100", 5)])
        self.assertEqual([b["when"] for b in r.rule["branches"]], [{"prop": "Sex", "eq": 1}, "else"])

        r = SimpleNamespace(key="box_example_fixed", fixed=[], rule=None, residual=[], status="", note="")
        boxgen.apply_override(ctx, r, spec["box_example_fixed"])
        self.assertEqual((r.status, [(g.item, g.amount) for g in r.fixed]), ("fixed/override", [("yaopin_00500", 10), ("yaopin_00100", 1)]))

    def test_rejects_unknown_item_and_self_reference(self):
        spec = boxgen.load_overrides(self.write("overrides.xml", OVERRIDES))
        ctx = SimpleNamespace(lower={"yaopin_00100": "yaopin_00100", "box_example_fixed": "box_example_fixed"},
                              merge=boxgen.Context.merge)
        r = SimpleNamespace(key="box_example_fixed", fixed=[], rule=None, residual=[], status="", note="")
        with self.assertRaises(ValueError):  # yaopin_00500 不在目录
            boxgen.apply_override(ctx, r, spec["box_example_fixed"])
        with self.assertRaises(ValueError):  # 开出箱子自己＝开了扣 1 件又发回自身
            boxgen.apply_override(ctx, r, {"fixed": [{"item": "Box_Example_Fixed"}]})


class LegacyTest(TmpDirTest):
    def test_absent(self):
        self.assertEqual(boxgen.load_legacy(self.path("nope")), {})

    def test_json_only(self):
        # 数据根里只有旧版 JSON 对照表的照读
        self.write("root/share/drop/box_contents.json", json.dumps({"boxes": {"b": [{"item": "x", "min": 1, "max": 2}]}}, ensure_ascii=False))
        self.assertEqual(boxgen.load_legacy(self.path("root")), {"b": [{"item": "x", "min": 1, "max": 2}]})

    def test_xml_wins(self):
        self.write("root/share/drop/box_contents.xml",
                   ET.tostring(boxgen.contents_doc({"new": grants(("x", 3))}), encoding="unicode"))
        self.write("root/share/drop/box_contents.json", json.dumps({"boxes": {"old": []}}))
        self.assertEqual(boxgen.load_legacy(self.path("root")), {"new": [{"item": "x", "min": 3, "max": 3}]})

    def test_corrupt_is_empty_with_warning(self):
        path = self.write("root/share/drop/box_contents.xml", "<BoxContents><Box id=\"b\"><Item")
        err = io.StringIO()
        with contextlib.redirect_stderr(err):
            self.assertEqual(boxgen.load_legacy(self.path("root")), {})
        self.assertIn(path, err.getvalue())


# ---- item_boxes.xml 合成（原 gen_item_boxes 的测试移植）----

TEMPLATES = """<?xml version="1.0" encoding="utf-8"?>
<Object>
  <Property ID="Yaopin_00100" script="Drug"/>
  <Property ID="Gold"/>
  <Property ID="Prize_Box"/>
  <Property ID="Leaf"/>
</Object>
"""
ITEMBOX_XML = """<?xml version="1.0" encoding="utf-8"?>
<Object>
  <Property ID="box_one" DropID="Pack_A"/>
  <Property ID="box_two" CompensateItemRec="12,pack_b;3, Pack_C ;7,"/>
</Object>
"""
DROPS = {"packages": {
    "pack_a": [{"item": "yaopin_00100", "min": 1, "max": 3, "weight": 50}, {"item": "gold", "min": 2, "max": 2, "weight": 25}],
    "PACK_B": [{"item": "leaf", "min": 1, "max": 1, "weight": 10}, {"item": "", "min": 1, "max": 1, "weight": 5},
               {"item": "gold", "min": 5, "max": 1, "weight": 5}],
    "pack_b": [{"item": "leaf", "min": 9, "max": 9, "weight": 1}],  # 小写撞键：先到者（PACK_B）胜
    "pack_c": [{"item": "gold", "min": 0, "max": 1, "weight": 5}, {"item": "gold", "min": 1, "max": 1000, "weight": 5}],
    "pack_d": [{"item": "leaf", "min": 1, "max": 1, "weight": 1}],  # 没被箱类行引用：不进表
}}
FIXED = {
    "Box_A": [("gold", 3), ("yaopin_00100", 2), ("", 5), ("leaf", 0), ("nope", 1)],
    "box_a": [("prize_box", 1)],                       # 小写撞键：并进 box_a
    "BOX_B": [("Box_A", 1), ("yaopin_00300", 7)],      # 指向 box_a 但 box_a 回不到它：不成环
    "self_only": [("self_only", 10)],                  # 只含自身：整箱删
    "self_more": [("prize_box", 1), ("Self_More", 1)],  # 含自身：只剔那一条
    "empty": [("", 1)],                                # 剔空：不成箱
}
ITEM_BOXES_HEAD = (
    '<?xml version="1.0" encoding="utf-8"?>\n'
    "<!-- 礼盒内容物配置（tools/boxgen/boxgen.py 生成；请勿手改）：share/drop/box_contents.xml\n"
    "     （箱 → 固定全发，tools/boxgen 按客户端 desc 描述还原）+ drops_mvp.json 中被箱类行引用的权重包 +\n"
    "     缺包兜底阶梯。键小写；\n"
    "     箱条目数量照录源表（含 >999 的大额条目），放不放得下由使用链整单容量预检判；\n"
    "     箱子互含成环的条目剔除 %d 条（源表重建缺陷，开了会无限刷）。 -->\n")


class DropBoxCyclesTest(unittest.TestCase):
    def test_cycles(self):
        # 直接列出自身的条目剔掉（只剩自身的箱整箱删）；箱子经内容物能回到本箱的也剔；
        # 不成环的嵌套链（a → b → c）原样保留；比较不分大小写。
        boxes = {
            "self_only": [("self_only", 10)],
            "self_more": [("prize_box", 1), ("Self_More", 1)],
            "a": [("B", 1), ("gold", 5)],
            "b": [("a", 1)],
            "chain_a": [("chain_b", 1)],
            "chain_b": [("chain_c", 1), ("Silver", 2)],
            "chain_c": [("leaf", 1)],
            "plain": [("gold", 1)],
            "not_a_box": [("Chain_B", 1)],
        }
        dropped = boxgen.drop_box_cycles(boxes)
        self.assertEqual(boxes, {
            "self_more": [("prize_box", 1)],
            "a": [("gold", 5)],
            "chain_a": [("chain_b", 1)],
            "chain_b": [("chain_c", 1), ("Silver", 2)],
            "chain_c": [("leaf", 1)],
            "plain": [("gold", 1)],
            "not_a_box": [("Chain_B", 1)],
        })
        self.assertEqual(dropped, ["a → B", "b → a", "self_more → Self_More", "self_only → self_only"])

    def test_acyclic_and_empty(self):
        boxes = {"x": [("y", 1)], "y": [("z", 1)], "z": [("leaf", 1)]}
        self.assertEqual(boxgen.drop_box_cycles(boxes), [])
        self.assertEqual(len(boxes), 3)
        self.assertEqual(boxgen.drop_box_cycles({}), [])


class ItemBoxesTest(TmpDirTest):
    def fake_root(self, itembox=ITEMBOX_XML):
        self.write("root/ini/Item/Tool.xml", TEMPLATES)
        if itembox:
            self.write("root/ini/Item/ItemBox.xml", itembox)
        self.write("root/share/drop/drops_mvp.json", json.dumps(DROPS, indent=1))
        return self.path("root")

    def test_synthetic(self):
        root = self.fake_root()
        text, stats = boxgen.item_boxes_xml(FIXED, "c0ffee", root)
        self.assertEqual(text, ITEM_BOXES_HEAD % 2 + (
            '<ItemBoxes boxes="3" entries="7" packages="2" packEntries="3" source="box_contents.xml md5=c0ffee; '
            'drops_mvp.json md5=%s; ItemBox.xml md5=%s">\n'
            "  <Box id=\"box_a\">\n"
            "    <Item id=\"Gold\" amount=\"3\"/>\n"
            "    <Item id=\"Yaopin_00100\" amount=\"2\"/>\n"
            "    <Item id=\"nope\" amount=\"1\"/>\n"
            "    <Item id=\"Prize_Box\" amount=\"1\"/>\n"
            "  </Box>\n"
            "  <Box id=\"box_b\">\n"
            "    <Item id=\"Box_A\" amount=\"1\"/>\n"
            "    <Item id=\"yaopin_00300\" amount=\"7\"/>\n"
            "  </Box>\n"
            "  <Box id=\"self_more\">\n"
            "    <Item id=\"Prize_Box\" amount=\"1\"/>\n"
            "  </Box>\n"
            "  <Package id=\"pack_a\">\n"
            "    <Item id=\"Yaopin_00100\" min=\"1\" max=\"3\" weight=\"50\"/>\n"
            "    <Item id=\"Gold\" min=\"2\" max=\"2\" weight=\"25\"/>\n"
            "  </Package>\n"
            "  <Package id=\"pack_b\">\n"
            "    <Item id=\"Leaf\" min=\"1\" max=\"1\" weight=\"10\"/>\n"
            "  </Package>\n"
            "  <Fallback>\n"
            "    <Item id=\"Yaopin_00100\" min=\"1\" max=\"2\" weight=\"50\"/>\n"
            "    <Item id=\"yaopin_00300\" min=\"1\" max=\"2\" weight=\"30\"/>\n"
            "    <Item id=\"yaopin_00500\" min=\"1\" max=\"1\" weight=\"15\"/>\n"
            "    <Item id=\"yaopin_00700\" min=\"1\" max=\"1\" weight=\"5\"/>\n"
            "  </Fallback>\n"
            "</ItemBoxes>\n") % (
            boxgen.md5(self.read(self.path("root", "share", "drop", "drops_mvp.json"))),
            boxgen.md5(self.read(self.path("root", "ini", "Item", "ItemBox.xml")))))
        self.assertEqual({k: stats[k] for k in (
            "boxes", "entries", "dropped", "merged", "packs", "pack_entries", "pack_dropped", "pack_clash",
            "packs_read", "pack_entries_read", "referenced", "packs_missing", "items", "rewritten")}, {
            "boxes": 3, "entries": 7, "dropped": 3, "merged": 1,
            "packs": 2, "pack_entries": 3, "pack_dropped": 4, "pack_clash": 1, "packs_read": 5,
            "pack_entries_read": 9, "referenced": 3, "packs_missing": 1, "items": 11, "rewritten": 9})
        self.assertEqual(stats["cycles"], ["self_more → Self_More", "self_only → self_only"])
        self.assertEqual(stats["missing"], ["Box_A", "yaopin_00300", "nope", "Self_More", "self_only", "yaopin_00500", "yaopin_00700"])
        self.assertIsNone(stats["box_err"])

    def test_without_itembox_keeps_all_packages(self):
        # ItemBox.xml 缺席：权重包不按引用过滤（pack_d 也进表），记一笔缺档
        text, stats = boxgen.item_boxes_xml({"b": [("gold", 1)]}, "x", self.fake_root(itembox=None))
        self.assertEqual((stats["box_err"], stats["packs"], stats["referenced"]), ("缺档", 3, 0))
        self.assertIn('<Package id="pack_d">\n    <Item id="Leaf" min="1" max="1" weight="1"/>\n  </Package>\n', text)
        self.assertIn("ItemBox.xml md5=d41d8cd98f00b204e9800998ecf8427e", text)

    def test_rejects_bad_input(self):
        root = self.fake_root()
        with self.assertRaises(SystemExit):  # 属性值含引号
            boxgen.item_boxes_xml({'b"ad': [("gold", 1)]}, "x", root)
        with self.assertRaises(SystemExit):  # 权重不是整数
            boxgen.item_boxes_xml({}, "x", self.mutated_drops(lambda packs: packs["pack_a"][0].update(weight=1.5)))
        with self.assertRaises(SystemExit):  # 缺 drops_mvp.json
            boxgen.item_boxes_xml({}, "x", self.path("nope"))

    def mutated_drops(self, mutate):
        root = self.fake_root()
        packs = json.loads(json.dumps(DROPS))
        mutate(packs["packages"])
        self.write("root/share/drop/drops_mvp.json", json.dumps(packs))
        return root

    def test_itemboxes_command(self):
        # 只做最后一步：读现成的 box_contents.xml；缺 id 响亮失败
        root = self.fake_root(itembox=None)
        table = self.path("root", "share", "drop", "box_contents.xml")
        out = self.path("out", "ini", "Item", "item_boxes.xml")
        self.write("root/share/drop/box_contents.xml", ET.tostring(boxgen.contents_doc({"b": grants(("gold", 2))}), encoding="unicode"))
        with contextlib.redirect_stdout(io.StringIO()):
            boxgen.cmd_itemboxes(SimpleNamespace(root=root, contents="", out=out))
        text = self.read(out).decode("utf-8")
        self.assertIn('<Box id="b">\n    <Item id="Gold" amount="2"/>\n  </Box>\n', text)
        self.assertIn("box_contents.xml md5=%s" % boxgen.md5(self.read(table)), text)
        self.write("root/share/drop/box_contents.xml", '<BoxContents><Box><Item item="gold" min="1" max="1"/></Box></BoxContents>')
        with self.assertRaises(SystemExit):
            boxgen.cmd_itemboxes(SimpleNamespace(root=root, contents="", out=out))


class RepoDataTest(TmpDirTest):
    """仓内 testdata 的真档（不依赖数据根）。"""

    def test_contents_table(self):
        contents = boxgen.read_contents(os.path.join(REPO, "testdata", "share", "drop", "box_contents.xml"))
        self.assertEqual((len(contents), sum(len(v) for v in contents.values())), (6933, 18307))
        # 施毒石礼包「右键点击打开，可以获得20个施毒石」
        self.assertEqual(contents["9ygc_huodong_001"], [{"item": "ronghe_50003", "min": 20, "max": 20}])


@unittest.skipUnless(os.path.isdir(DATA_ROOT), "数据根不存在（NINEYIN_BOXGEN_ROOT 或 boxgen 的 -root 缺省值）")
class RepoItemBoxesTest(unittest.TestCase):
    def test_regenerated_from_repo_table_matches_committed_file(self):
        """仓内 item_boxes.xml ＝ 仓内 box_contents.xml + 数据根 合成的那份（md5 值随数据根副本与行尾走，不比）。"""
        raw = boxgen.read_bytes(os.path.join(REPO, "testdata", "share", "drop", "box_contents.xml"))
        text, _ = boxgen.item_boxes_xml(
            {key: boxgen.fixed_pairs(entries) for key, entries in boxgen.contents_of(ET.fromstring(raw)).items()}, "0" * 32, DATA_ROOT)
        committed = boxgen.read_bytes(os.path.join(REPO, "testdata", "ini", "Item", "item_boxes.xml")).decode("utf-8")

        def strip(s):
            return re.sub(r"md5=[0-9a-f]{32}", "md5=…", s.replace("\r\n", "\n"))

        self.assertEqual(strip(text), strip(committed))


if __name__ == "__main__":
    unittest.main(verbosity=2)

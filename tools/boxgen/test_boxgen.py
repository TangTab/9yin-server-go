# -*- coding: utf-8 -*-
"""boxgen 回归测试——XML 方言写 / 读互逆、人工覆写表、上一版对照表的装载、item_boxes.xml 合成
（原独立工具 gen_item_boxes 的测试移植）。

真实数据里判定树只有 else / 属性等值 / unk 三种叶子；嵌套组合（All / Any / Not、区间、字符串
比较值、与 unk 并存）只有这里兜。直接跑：

    python -I tools/boxgen/test_boxgen.py

带数据根的用例（NINEYIN_BOXGEN_ROOT，缺省 boxgen 的 -root 缺省值）在数据根不存在时整组跳过。
"""
import collections
import contextlib
import io
import json
import os
import random
import re
import sys
import tempfile
import unittest
import xml.etree.ElementTree as ET
from types import SimpleNamespace

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

import boxgen  # noqa: E402
import distribution_fill  # noqa: E402
import skill_pack_fill  # noqa: E402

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

    def test_special_rows_and_override_packs(self):
        """<Special> 公告口径的非道具授予（名俊天数 / 修为 / 真气 / 碎银）随 Fixed 走，
        Grant 带 kind、不查物品目录；box_contents 产物写 <Special kind min max>。"""
        path = self.write("special.xml",
                          '<Overrides><Box id="b" note="n"><Fixed>'
                          '<Item item="yaopin_00100" amount="2"/><Special kind="vip" amount="30"/>'
                          "</Fixed></Box></Overrides>")
        spec = boxgen.load_overrides(path)
        self.assertEqual(spec["b"].get("specials"), [{"kind": "vip", "amount": 30}])
        ctx = SimpleNamespace(lower={"yaopin_00100": "yaopin_00100"}, merge=boxgen.Context.merge)
        r = SimpleNamespace(key="b", fixed=[], rule=None, residual=[], status="", note="")
        boxgen.apply_override(ctx, r, spec["b"])
        self.assertEqual(r.status, "fixed/override")
        self.assertEqual([(g.item, g.amount, g.kind) for g in r.fixed],
                         [("yaopin_00100", 2, ""), ("", 30, "vip")])
        doc = boxgen.contents_doc({"b": r.fixed})
        self.assertEqual(ET.tostring(doc.find("Box"), encoding="unicode"),
                         '<Box id="b"><Item item="yaopin_00100" min="2" max="2" />'
                         '<Special kind="vip" min="30" max="30" /></Box>')
        # 读回（itemboxes 单跑的入口）保留特殊行；坏 kind 响亮失败
        self.assertEqual(boxgen.contents_of(doc), {"b": [
            {"item": "yaopin_00100", "min": 2, "max": 2},
            {"special": "vip", "min": 30, "max": 30}]})
        bad = self.write("bad.xml", '<Overrides><Box id="b"><Fixed><Special kind="gold" amount="1"/></Fixed></Box></Overrides>')
        with self.assertRaises(ValueError):
            boxgen.apply_override(ctx, SimpleNamespace(key="b", fixed=[], rule=None, residual=[], status="", note=""),
                                  boxgen.load_overrides(bad)["b"])
        with self.assertRaises(SystemExit):
            boxgen.contents_of(ET.fromstring('<BoxContents><Box id="b"><Special kind="gold" min="1" max="1"/></Box></BoxContents>'))
        # 同件合并按 kind 区分：特殊行的 item 都是空串，名俊天数与修为点数不能并成一条
        both = boxgen.Context.merge([boxgen.Grant("", 30, "override", "vip"), boxgen.Grant("", 100, "override", "faculty"),
                                     boxgen.Grant("", 5, "override", "vip")])
        self.assertEqual([(g.kind, g.amount) for g in both], [("vip", 35), ("faculty", 100)])
        self.assertEqual(boxgen.grant_label(SimpleNamespace(name_of=lambda cfg: "名"), both[0]), "江湖名俊天数(vip)")
        self.assertEqual(boxgen.grant_label(SimpleNamespace(name_of=lambda cfg: "名"), boxgen.Grant("x", 1, "name")), "名(x)")

    def test_generated_tables_merge_under_human(self):
        """招式族定稿 / 分布兜底两张生成表与人工表合并，同键人工胜。"""
        gen = self.write("gen.xml", '<Overrides><Box id="a"><Fixed><Item item="x" amount="1"/></Fixed></Box>'
                                     '<Box id="b"><Fixed><Item item="x" amount="2"/></Fixed></Box></Overrides>')
        human = self.write("human.xml", '<Overrides><Box id="a" note="人工"><Fixed><Item item="y" amount="9"/></Fixed></Box></Overrides>')
        old = (boxgen.DEFAULT_OVERRIDES_SKILL, boxgen.DEFAULT_OVERRIDES_DISTRIBUTION)
        boxgen.DEFAULT_OVERRIDES_SKILL, boxgen.DEFAULT_OVERRIDES_DISTRIBUTION = gen, gen
        try:
            merged = boxgen.merged_overrides(human)
        finally:
            boxgen.DEFAULT_OVERRIDES_SKILL, boxgen.DEFAULT_OVERRIDES_DISTRIBUTION = old
        self.assertEqual(sorted(merged), ["a", "b"])
        self.assertEqual((merged["a"]["note"], merged["a"]["fixed"][0]["item"]), ("人工", "y"))
        self.assertEqual(merged["b"]["fixed"][0]["amount"], 2)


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

    def test_itemboxes_special_and_override_pack(self):
        """<Special> 特殊行随对照表进产物（kind 语义、不占包位）；overrides 的 <Pack>
        人工权重包合入（绕过引用过滤，同键覆盖 drops_mvp）。"""
        root = self.fake_root(itembox=None)
        out = self.path("out", "ini", "Item", "item_boxes.xml")
        self.write("root/share/drop/box_contents.xml",
                   '<BoxContents><Box id="b"><Item item="gold" min="2" max="2"/>'
                   '<Special kind="money" min="50" max="50"/></Box></BoxContents>')
        ov = self.write("ov.xml", '<Overrides><Pack id="Drop_P" note="n"><Item item="gold" weight="3"/></Pack>'
                                  '<Pack id="pack_a"><Item item="gold"/></Pack></Overrides>')
        with contextlib.redirect_stdout(io.StringIO()):
            boxgen.cmd_itemboxes(SimpleNamespace(root=root, contents="", out=out, overrides=ov))
        text = self.read(out).decode("utf-8")
        self.assertIn('<Box id="b">\n    <Item id="Gold" amount="2"/>\n    <Special kind="money" amount="50"/>\n  </Box>\n', text)
        self.assertIn('<Package id="drop_p">\n    <Item id="Gold" min="1" max="1" weight="3"/>\n  </Package>\n', text)
        # 覆盖 pack_a（drops_mvp 原本两条）
        self.assertIn('<Package id="pack_a">\n    <Item id="Gold" min="1" max="1" weight="1"/>\n  </Package>\n', text)
        # 坏 kind 响亮失败
        self.write("root/share/drop/box_contents.xml",
                   '<BoxContents><Box id="b"><Special kind="gold" min="1" max="1"/></Box></BoxContents>')
        with self.assertRaises(SystemExit):
            boxgen.cmd_itemboxes(SimpleNamespace(root=root, contents="", out=out, overrides=""))


class GeneratorScriptsTest(TmpDirTest):
    """两个生成器脚本的纯函数口径（不依赖数据根）：distribution_fill.py（分布兜底／周年顶格）、
    skill_pack_fill.py（招式族定稿）。重跑幂等的两条——自己的产物不当已配置、不进样本——在这里钉住。"""

    # ---- distribution_fill ----
    def test_anniversary_plan_is_tiered(self):
        df = distribution_fill
        self.assertEqual(df.anniversary_plan("新手礼包"), (None, None, ""))
        # 无档位字样的周年箱＝顶格：数量 p75、行数下限 6（卡族同理）
        self.assertEqual(df.anniversary_plan("1周年礼盒"), (0.75, (6, 8), "周年顶格"))
        self.assertEqual(df.anniversary_plan("十五周年序章大侠卡")[2], "周年顶格")
        plan = [df.anniversary_plan(name) for name in
                ("九周年特等奖礼包", "九周年一等奖礼包", "九周年二等奖礼包", "九周年三等礼包", "九周年纪念礼包")]
        self.assertEqual([p[2] for p in plan], ["周年×档位%d" % tier for tier in range(1, 6)])
        # 档位递减：行数上界、数量分位都单调不增；顶档 p75＋行数 8-12，末档 p50＋行数 3-4
        for tier in range(1, 5):
            self.assertGreaterEqual(df.TIER_ROW_RANGE[tier][1], df.TIER_ROW_RANGE[tier + 1][1])
            self.assertGreaterEqual(df.TIER_QUANTILE[tier], df.TIER_QUANTILE[tier + 1])
        self.assertEqual(plan[0][:2], (0.75, (8, 12)))
        self.assertEqual(plan[4][:2], (0.5, (3, 4)))

    def test_fill_is_deterministic_and_draws_from_pool(self):
        df = distribution_fill
        cats = {"五蕴": {"boxes": 5, "items": collections.Counter({"xm": 3, "xm2": 1}), "amounts": [10, 20, 30]},
                "兵录": {"boxes": 3, "items": collections.Counter({"bl": 2}), "amounts": [1, 2]},
                "特殊-碎银": {"boxes": 2, "items": collections.Counter(), "amounts": [50, 500]}}
        rowcount, order = collections.Counter({1: 1, 3: 1}), ["五蕴", "兵录", "特殊-碎银"]
        first = [df.fill(random.Random(11), rowcount, cats, order) for _ in range(8)]
        self.assertEqual(first, [df.fill(random.Random(11), rowcount, cats, order) for _ in range(8)])
        for rows in first:
            self.assertLessEqual(len(rows), 3)  # 类目无放回：最多池内类目数
            self.assertEqual(len({item for item, _ in rows}), len(rows))
            self.assertTrue(all(item in ("xm", "xm2", "bl", "$money") for item, _ in rows))
        # 顶格：数量恒取 p75（30 / 2 / 500），行数在区间内
        top = [row for i in range(20) for row in df.fill(random.Random(i), rowcount, cats, order, 0.75, (2, 2))]
        self.assertTrue(all(amount in (30, 2, 500) for _, amount in top))

    def test_collect_keeps_own_products_unfilled(self):
        df = distribution_fill
        named = {"BoxA": ("甲礼包", "BoxItem"), "BoxB": ("乙礼包", "BoxItem"), "BoxC": ("丙礼包", "BoxItem"),
                 "BoxD": ("丁秘籍礼包", "BoxItem"), "BoxE": ("戊礼包", "BoxItem"), "BoxF": ("己礼包", "GCBoxItem"),
                 "BoxG": ("庚礼包", "CompensateItem")}
        # 报告箱号全小写；状态按小写查（ini 节名大小写混合）
        status = {"boxb": "fixed/desc", "boxg": "fixed/override"}
        contents = {"boxa": [("x", 1)], "boxb": [("y", 2)], "boxg": [("z", 1)]}
        samples, todo, skipped = df.collect(named, status, contents, own={"boxa", "boxe"})
        # 样本＝已解析且有清单；BoxA 是自己的产物不进样本
        self.assertEqual(sorted(sec for sec, _ in samples), ["BoxB", "BoxG"])
        # BoxA：自己的产物，box_contents 里已有仍是待填；BoxE：报告回显 fixed/override 仍是待填；
        # BoxG：人工覆写被报告记成 fixed/override ＝ 已配置
        self.assertEqual(todo, ["BoxA", "BoxC", "BoxE"])
        self.assertEqual(skipped, [("招式", "BoxD", "丁秘籍礼包")])
        # 不带 own：box_contents 里有的都算已配置（拼接前的首次生成）
        _, todo, _ = df.collect(named, status, contents, own=set())
        self.assertEqual(todo, ["BoxC", "BoxE"])
        # 让位（12-07）：招式族定稿接管了的箱（claimed）不填——「乙礼包」这类箱名不带招式域关键字，
        # 两边都会看上；样本集不受影响
        _, todo, _ = df.collect(named, status, contents, own=set(), claimed={"boxc"})
        self.assertEqual(todo, ["BoxE"])
        self.assertTrue(os.path.isfile(df.SKILL) and df.SKILL.endswith("overrides_skill.xml"))

    # ---- skill_pack_fill ----
    def test_parse_name(self):
        sf = skill_pack_fill
        cases = {
            "惊鸿刀法第一层全招式礼包": ("惊鸿刀法", "layer", (1, 1)),
            "春江花月夜第十二层全招式礼包": ("春江花月夜", "layer", (12, 12)),
            "镜花水月刀10-12层全招式礼包": ("镜花水月刀", "range", (10, 12)),
            "镜花水月刀1-3层全招式礼包": ("镜花水月刀", "range", (1, 3)),
            "天志谱入门全招式礼包": ("天志谱", "grade", "入门"),
            "永字八法入门篇全招式礼包": ("永字八法", "grade", "入门"),
            "魅影剑法礼包（1-10层）": ("魅影剑法", "range", (1, 10)),
            "捻花功古谱礼包（入门篇）": ("捻花功", "grade", "入门"),
            "15年88版本礼包（金蛇剑法）（1到3）": ("金蛇剑法", "range", (1, 3)),
            "15年88版本礼包（雪斋剑法11-12）": ("雪斋剑法", "range", (11, 12)),
            # 报告名里的错字「四只六层」＝四至六层（括注内层的连接符与说明句式同一套）
            "吉祥福袋（陪风刀诀四只六层）": ("陪风刀诀", "range", (4, 6)),
            # 括注里不带层 / 页的单个数字是档位序号（3＝一至三层），规格看说明 / 报告名；
            # 武学名里的汉字数字（井中八法）不算
            "15年88版本礼包（雪斋剑法3）": ("雪斋剑法", "bare", None),
            "15年88版本礼包（井中八法6）": ("井中八法", "bare", None),
            "15年88版本礼包（雪斋剑法6层）": ("雪斋剑法", "layer", (6, 6)),
            "回弓射犬(古谱)残卷礼包": ("回弓射犬(古谱)", "canjuan", 1),
            "X残卷礼包（2）": ("X", "canjuan", 2),
            '"求败棍法"礼盒': ("求败棍法", "bare", None),
            '“炎阳刀”礼盒(酒和招式都绑定)': ("炎阳刀", "bare", None),  # 全角引号是另一代数据的写法
            "青筠剑意门全招式礼包": ("青筠剑意门", "bare", None),
            "吉祥福袋武学奖励（断情七绝）": ("断情七绝", "bare", None),
            "刘云剑法礼包": ("刘云剑法", "bare", None),
            "炎阳刀法+求败棍法礼包": ("炎阳刀法+求败棍法", "bare", None),
            "吉祥福袋武学奖励": (None, None, None),
            # 12-07：规格后面跟「一套」/ 括注里写第 N 页 / 第 N 层 / 九、十页 / 11、12（魅影剑法一族）
            "魅影剑法（入门）一套": ("魅影剑法", "grade", "入门"),
            "魅影剑法（第四页）一套": ("魅影剑法", "layer", (4, 4)),
            "魅影剑法（九、十页）": ("魅影剑法", "range", (9, 10)),
            "魅影剑法（11、12）": ("魅影剑法", "range", (11, 12)),
            "魅影剑法（第四层）": ("魅影剑法", "layer", (4, 4)),
            # 名字不带括注：傲雪凌霜掌第1层 / 梵行剑法第1页一套 / 傲雪凌霜掌1，2，3层 / 乱世八谋4~6一套 / 缠魂擒拿手入门篇
            "傲雪凌霜掌第1层": ("傲雪凌霜掌", "layer", (1, 1)),
            "梵行剑法第1页一套": ("梵行剑法", "layer", (1, 1)),
            "傲雪凌霜掌1，2，3层": ("傲雪凌霜掌", "range", (1, 3)),
            "乱世八谋4~6一套": ("乱世八谋", "range", (4, 6)),
            "缠魂擒拿手入门篇": ("缠魂擒拿手", "grade", "入门"),
            # 括注里的「武学名＋第 N 层」/ 括注是注记（绑定）/ 括注前带档位字样与【】头
            "望辉洲入门奖励包（如梦翩跹第一层）": ("如梦翩跹", "layer", (1, 1)),
            "禅定功入门篇（绑定）": ("禅定功", "grade", "入门"),
            "神龙北武剑高阶（9-10）": ("神龙北武剑", "range", (9, 10)),
            "【昆仑武学包】威灵腿法（六层）": ("威灵腿法", "layer", (6, 6)),
            # 不是武学规格的名字：解出 None（「八法」的八、「积分段3」的 3 都不当层数）
            "永字八法": (None, None, None),
            "天梯积分段3": (None, None, None),
            "如意福袋4-6": (None, None, None),
            # 括注整段是数字：档位序号 / 数量，不是武学名也不是层数
            "回归礼包（一）": (None, "bare", None),
            "通用声望礼包(500)": (None, "bare", None),
        }
        for name, want in cases.items():
            self.assertEqual(sf.parse_name(name), want, name)

    def test_parse_desc(self):
        sf = skill_pack_fill
        self.assertEqual(sf.parse_desc("浮光引1至3层全招式武学书页"), ("浮光引", "range", (1, 3)))
        self.assertEqual(sf.parse_desc("镜花水月刀第4层全招式武学书页"), ("镜花水月刀", "layer", (4, 4)))
        self.assertEqual(sf.parse_desc("载着全套惊鸿刀法的入门篇"), ("惊鸿刀法", "grade", "入门"))
        self.assertEqual(sf.parse_desc("天志谱入门全招式全招式武学书页"), ("天志谱", "grade", "入门"))
        # 层数在前、武学名在后的语序（刘云剑法礼包的 desc）；开头就是数字不能把 art 吃成「1」
        self.assertEqual(sf.parse_desc("11-12层流云剑法武学"), ("流云剑法", "range", (11, 12)))
        self.assertEqual(sf.parse_desc("9-10层流云剑法武学"), ("流云剑法", "range", (9, 10)))
        self.assertIsNone(sf.parse_desc("打开后随机获得一种奇珍"))
        # 12-07 说明句式：档位 / 引号里的层数 / 裸写层数 / 全套 X 的第 N 层 / 《X（入门篇）》一套
        self.assertEqual(sf.parse_desc("打开后获得“魅影剑法”所有入门篇书籍。"), ("魅影剑法", "grade", "入门"))
        self.assertEqual(sf.parse_desc("三内后可开启，打开后获得“魅影剑法”第四至六层书页。"), ("魅影剑法", "range", (4, 6)))
        self.assertEqual(sf.parse_desc("内藏古谱武学“太极拳”十一层"), ("太极拳", "layer", (11, 11)))
        self.assertEqual(sf.parse_desc("内藏绝世武学“野球拳”一至十层"), ("野球拳", "range", (1, 10)))
        self.assertEqual(sf.parse_desc("打开可获得绑定的镜花水月刀第4层全招式武学书页。需江湖名俊方可打开"),
                         ("镜花水月刀", "layer", (4, 4)))  # 「可获得」整词吃掉，武学名不带「得绑定的」
        self.assertEqual(sf.parse_desc("打开可获得明教武学光影明灭刺第6层书页。"), ("光影明灭刺", "layer", (6, 6)))
        self.assertEqual(sf.parse_desc("精美的礼包，打开后可获男人煞武学1-3层。"), ("男人煞", "range", (1, 3)))
        self.assertEqual(sf.parse_desc("右击使用，可获得非绑定的乱势八谋入门篇全招式武学书页"), ("乱势八谋", "grade", "入门"))
        self.assertEqual(sf.parse_desc("里面装载着全套游龙剑法的第1层。"), ("游龙剑法", "layer", (1, 1)))
        self.assertEqual(sf.parse_desc("江湖上的神秘宝盒，里面装载着全套八卦刀（第一层）"), ("八卦刀", "layer", (1, 1)))
        self.assertEqual(sf.parse_desc("里面装有全套清国清城掌的第三层秘笈"), ("清国清城掌", "layer", (3, 3)))
        self.assertEqual(sf.parse_desc("极其珍贵的武学宝盒，装着《魅影剑法（入门篇）》一套。"), ("魅影剑法", "grade", "入门"))
        self.assertEqual(sf.parse_desc("极其珍贵的武学宝盒，装着《魅影剑法（第四页）》一套。"), ("魅影剑法", "layer", (4, 4)))
        # 套话不算第二种规格：「获得绑定的道具」「用户获得绑定书页」解不出层 / 篇
        self.assertEqual(sf.parse_desc("右键点击打开礼包,获得绑定的道具内含太玄镶华剑谱所有招式第一页"),
                         ("太玄镶华剑谱", "layer", (1, 1)))
        self.assertTrue(sf.one_spec("一卷武学秘籍。右键打开可以获得惊鸿刀法第7层书页。（非江湖名俊用户获得绑定书页）"))
        # 条件箱 / 多武学箱：说明里写了几种规格
        self.assertFalse(sf.one_spec("九阴志三内阶段打开可获得傲雪凌霜掌1-3层；四内打开可获得傲雪凌霜掌4-6层"))
        self.assertFalse(sf.one_spec("打开后可获得【游龙剑法】一层和【雪斋剑法】四层"))
        self.assertTrue(sf.one_spec("右键点击打开"))  # 没写规格＝只能靠箱名
        # 切不出武学名的不是候选
        self.assertIsNone(sf.parse_desc("礼盒内含少量镶金令牌（绝技武学入门）。右键点击打开"))
        # 套话 / 错字：「四只六层」＝四至六层、「一本二指禅」、「一整套醉八仙的」、「绝世武林秘籍——」、
        # 层数前面的档位字样不是武学名
        self.assertEqual(sf.parse_desc("吉祥福袋奖励包，打开可以获得【陪风刀诀四只六层】"), ("陪风刀诀", "range", (4, 6)))
        self.assertEqual(sf.parse_desc("右键点击打开，可以获得一本二指禅入门篇(少林)"), ("二指禅", "grade", "入门"))
        self.assertEqual(sf.parse_desc("里面装了一整套醉八仙的入门秘籍右键使用打开"), ("醉八仙", "grade", "入门"))
        self.assertEqual(sf.parse_desc("据说这个盒子里面藏着绝世武林秘籍——游龙剑法一层"), ("游龙剑法", "layer", (1, 1)))
        self.assertEqual(sf.parse_desc("右击使用。打开可获得青壁何天诀入门1-9层书页"), ("青壁何天诀", "range", (1, 9)))
        self.assertEqual(sf.parse_desc("精美的礼包，打开可获得长风镖局内功天龙劲第20-21页。右键打开使用"), ("天龙劲", "range", (20, 21)))
        # 「入门」后面跟的是道具不是武学篇
        self.assertIsNone(sf.parse_desc("右键点击打开精美的礼包，打开后可获得天轮寺奇遇入门道具求援书和永夜城信物。。九阴志二内完成后方可使用。"))
        # 「有一定机会」也是概率箱（CHANCE 单独拦，one_spec 只管写了几种规格）
        chance = "打开后可以获得昆仑派武学招式，并有一定机会获得昆仑派内功、武学批注书等道具奖励"
        self.assertTrue(sf.CHANCE.search(chance) and not sf.desc_specs(chance))

    def test_resolve_spec(self):
        sf = skill_pack_fill
        # 箱名（客户端显示名）有规格就以它为准；报告名是另一代数据的名字，层号不同不影响
        self.assertEqual(sf.resolve_spec("镜花水月刀9层全招式礼包", "镜花水月刀第4层礼包"),
                         (("镜花水月刀", "layer", (9, 9), "箱名"), ""))
        # 箱名只有武学名 → 依次试报告名、desc
        self.assertEqual(sf.resolve_spec("青筠剑意门全招式礼包", "青筠剑意入门全招式礼包"),
                         (("青筠剑意", "grade", "入门", "报告名"), ""))
        self.assertEqual(sf.resolve_spec("青筠剑意门全招式礼包", "", "青筠剑意入门全招式全招式武学书页"),
                         (("青筠剑意", "grade", "入门", "desc"), ""))
        # 箱名括注写单层、同一节的报告名写区间且区间顶就是这一层（「四至六层」→「6层」）→ 按区间给；
        # 对不上（旧「第4层」 vs 新「9层」）仍按箱名
        self.assertEqual(sf.resolve_spec("如意福袋（雪斋剑法6层）", "如意福袋（雪斋剑法四至六层）"),
                         (("雪斋剑法", "range", (4, 6), "箱名单层＝报告名区间顶"), ""))
        # 括注里不带层 / 页的单个数字是档位序号：箱名没有规格，规格取报告名（「雪斋剑法3」＝一至三层）
        self.assertEqual(sf.resolve_spec("如意福袋（雪斋剑法6）", "如意福袋（雪斋剑法四至六层）"),
                         (("雪斋剑法", "range", (4, 6), "报告名"), ""))
        self.assertEqual(sf.resolve_spec("如意福袋（雪斋剑法6）", "如意福袋（雪斋剑法六层）")[0][1:3], ("layer", (6, 6)))
        self.assertEqual(sf.resolve_spec("镜花水月刀9层全招式礼包", "镜花水月刀第4层礼包")[0][1:3], ("layer", (9, 9)))
        # 二字公共前缀算同一门武学（九思录 / 九思篆）
        self.assertEqual(sf.resolve_spec("九思录第一层全招式礼包", "九思篆第1层")[0][:3], ("九思录", "layer", (1, 1)))
        # 无层无篇不填
        self.assertEqual(sf.resolve_spec("吉祥福袋武学奖励（断情七绝）"), (None, "无层/篇规格"))
        # 断情七绝 / 陪风刀诀是同一门武学的新旧名（Box_Qingy_dqd_lv07 箱名与说明互证）：说明给了规格就按说明
        self.assertEqual(sf.resolve_spec("吉祥福袋武学奖励（断情七绝）", "吉祥福袋武学奖励（陪风刀诀）",
                                         "载着全套陪风刀诀的入门篇"),
                         (("陪风刀诀", "grade", "入门", "desc"), ""))
        self.assertEqual(sf.resolve_spec("吉祥福袋武学奖励（断情七绝）", "吉祥福袋武学奖励（陪风刀诀）"),
                         (None, "无层/篇规格"))
        # 箱名把武学写错一个字（刘云剑法 / 流云剑法）、规格在 desc 里 → 按 desc 的武学与规格
        self.assertEqual(sf.resolve_spec("刘云剑法礼包", "刘云剑法礼包", "1-3层流云剑法武学"),
                         (("流云剑法", "range", (1, 3), "desc"), ""))
        # 报告名 / desc 的武学和箱名对不上（既非同门前缀、也非一字之差）→ 不拿它的规格
        spec, why = sf.resolve_spec("古谱礼包", "古谱礼包", "镜花水月刀第4层全招式武学书页")
        self.assertIsNone(spec)
        self.assertTrue(why.startswith("无层/篇规格（desc的武学对不上（古谱 / 镜花水月刀）"), why)
        # 天魔追魂刀 / 泼天风雨刀各有一族，不是同一门；报告名把箱族名写在武学名前面算同一门
        self.assertTrue(sf.same_art("刘云剑法", "流云剑法") and not sf.same_art("天魔追魂刀", "泼天风雨刀"))
        self.assertTrue(sf.same_art("太极拳", "吉祥福袋太极拳") and not sf.same_art("八卦刀", "五郎八卦棍"))
        self.assertEqual(sf.resolve_spec("吉祥福袋大奖（太极拳7到8）", "吉祥福袋太极拳中阶"),
                         (("太极拳", "range", (7, 8), "箱名"), ""))  # 以前判成「与报告名的武学对不上」
        self.assertTrue(sf.same_art('"南洋拳法"', '"“南洋拳法”"'))  # 引号写法不算对不上
        # 报告名 / desc 都没规格（desc 解析返回 None）→ 不填
        self.assertEqual(sf.resolve_spec("刘云剑法礼包", "刘云剑法礼包", "打开后随机获得一种奇珍"),
                         (None, "无层/篇规格"))
        # 报告名的武学与箱名对不上、两边都没规格 → 不填
        spec, why = sf.resolve_spec("天罗舞礼包", "霓裳动礼包")
        self.assertIsNone(spec)
        self.assertTrue(why.startswith("无层/篇规格（与报告名的武学对不上"), why)

    def test_spec_candidates_desc_first(self):
        """12-07 规格优先级：现行说明 > 箱名 > 报告名 > 报告残句（另一代数据的说明）。

        说明是逐箱写的：箱名会互换写错（…swl_004c9 的名字「第10层」、说明「第9层」，节名 c9 与说明
        一致）、会一族共用一个笼统名（box_drop_tmzhd_01..04 都叫「天魔追魂刀1~4层」）。报告名 /
        报告残句是另一代数据，排在箱名之后（12-05 裁决：箱名层号优先于报告名层号）。
        """
        sf = skill_pack_fill
        self.assertEqual(sf.spec_candidates("赤煞独舞棍第10层", "赤煞独舞棍第9层书页礼包", "打开可获得赤煞独舞棍第9层书页。需江湖名俊方可打开礼包"),
                         ([("赤煞独舞棍", "layer", (9, 9), "desc"), ("赤煞独舞棍", "layer", (10, 10), "箱名")], ""))
        # 箱名只有档位字样、说明写了层数：按说明（「魅影剑法（中阶）」＝「第七、八层书页」）
        cands, _ = sf.spec_candidates("魅影剑法（中阶）", "魅影剑法礼包（中阶篇）", "四内后可开启，打开后获得“魅影剑法”第七、八层书页。")
        self.assertEqual(cands, [("魅影剑法", "range", (7, 8), "desc"), ("魅影剑法", "grade", "中阶", "箱名")])
        # 现行说明没有规格：箱名优先于报告名 / 报告残句的层号
        cands, _ = sf.spec_candidates("镜花水月刀9层全招式礼包", "镜花水月刀第4层礼包", "右键点击打开。", "镜花水月刀第4层全招式武学书页")
        self.assertEqual(cands, [("镜花水月刀", "layer", (9, 9), "箱名"), ("镜花水月刀", "layer", (4, 4), "报告 desc")])
        # 现行说明写了规格就压过箱名（box_book_CS_jh_jhsyd_004 与 _009 同名「9层」，说明各自是第 4 / 9 层）
        cands, _ = sf.spec_candidates("镜花水月刀9层全招式礼包", "镜花水月刀第4层礼包",
                                      "右键点击打开镜花水月刀4层全招式礼包。打开可获得绑定的镜花水月刀第4层全招式武学书页。")
        self.assertEqual(cands[0], ("镜花水月刀", "layer", (4, 4), "desc"))
        # 说明里的武学与箱名对不上：不拿它的规格（新旧名对照表里的算对得上）
        cands, why = sf.spec_candidates("吉祥福袋（金蛇剑法）", "", "打开可以获得《游龙剑法》一至十层")
        self.assertEqual(cands, [("游龙剑法", "range", (1, 10), "desc")])
        cands, why = sf.spec_candidates("吉祥福袋武学奖励（断情七绝）", "", "打开可获得【雪斋剑法】四层")
        self.assertEqual((cands, why), ([], "无层/篇规格（desc的武学对不上（断情七绝 / 雪斋剑法））"))
        # 报告名带括注 / 【】不算对不上（圣火令 ↔ 焚天令秘笈（入门）；八卦刀 ↔【八卦刀】）
        self.assertEqual(sf.report_art("焚天令秘笈（入门）"), "焚天令秘笈")
        self.assertEqual(sf.report_art("【八卦刀】"), "八卦刀")
        cands, why = sf.spec_candidates("圣火令（入门）", "焚天令秘笈（入门）", "打开后获得“焚天令秘笈”所有入门篇书籍。")
        self.assertEqual((cands[0][0], why), ("焚天令秘笈", ""))
        # 两票对一票（12-07）：说明与报告名是同一门、箱名是另一门（箱名写的是旧名 / 误名）→ 按说明，
        # 箱名那一票不作数
        cands, why = sf.spec_candidates("全真剑法第1层", "无为剑法（第一层）", "右键点击打开礼包,获得绑定的道具内含无为剑法所有招式第一页")
        self.assertEqual((cands, why), ([("无为剑法", "layer", (1, 1), "desc"), ("无为剑法", "layer", (1, 1), "报告名")], ""))
        cands, why = sf.spec_candidates("天魔追魂刀6层", "泼天风雨刀第6层武学包", "右击使用，可获得非绑定的泼天风雨刀第6层全招式武学书页")
        self.assertEqual((cands, why), ([("泼天风雨刀", "layer", (6, 6), "desc")], ""))
        # 只说明一边对不上（报告名没佐证）仍按箱名
        cands, why = sf.spec_candidates("天魔追魂刀6层", "", "右击使用，可获得非绑定的泼天风雨刀第6层全招式武学书页")
        self.assertEqual(cands, [("天魔追魂刀", "layer", (6, 6), "箱名")])

    def test_page_suffix_and_learned_alias(self):
        """第 9 / 10 页的另一种命名（_gj / _jy）；习得别名要全组同一门武学、空壳族不算多义。"""
        sf = skill_pack_fill
        self.assertEqual((sf.page_of("09", "9"), sf.page_of("_gj", "9"), sf.page_of("_jy", "10")),
                         (9, 9, 10))
        self.assertIsNone(sf.page_of("_gj", "12"))  # 尾段是 _gj 但 SkillMaxLevel 对不上：不认
        self.assertIsNone(sf.page_of("_rm", "3"))
        # 高阶书（_4th，SkillMaxLevel 10）落在 9-10 层带；没页的第 9 / 10 层给高阶书
        items = self.skill_items()
        items["book_T_gj01_gj"] = {"script": "SkillPage", "SkillMaxLevel": "9"}
        items["book_T_gj01_jy"] = {"script": "SkillPage", "SkillMaxLevel": "10"}
        items["book_T_gj01_4th"] = {"script": "SkillBook", "SkillMaxLevel": "10"}
        _, _, fams = sf.build_indexes(items)
        self.assertEqual(sorted(p for _, p, _ in fams["book_t_gj"]["pages"]), [9, 10])
        self.assertEqual(fams["book_t_gj"]["books"], {"高阶": ["book_T_gj01_4th"]})
        self.assertEqual(sf.layer_pieces(fams["book_t_gj"], 9)[1], None)  # 有页给页
        self.assertEqual(sf.layer_pieces(fams["book_t_gj"], 11), ([], None))
        self.assertEqual(sf.grade_of_level(9), "高阶")
        # 空壳族（没页没书的 tbook_ / tibook_）不参与「唯一命中」；单测的 {} 桩不算空壳
        shells = {"book_T_fgy": {}, "book_T_zz": {}}
        self.assertEqual(sf.token_base("box_x_fgy_001", shells), "book_T_fgy")
        fams2 = {"book_cs_gb_dgbf": {"pages": [("", 1, "x")], "books": {}}, "tbook_cs_gb_dgbf": {"pages": [], "books": {}}}
        self.assertEqual(sf.alias_base(("gb", "dgbf"), fams2), "book_cs_gb_dgbf")
        # 习得别名：组里箱名与说明都是同一门 → 记；混进「箱名与说明不是同一门」的箱子 → 整组不记
        def box(name, desc, script="BoxItem"):
            return {"Name": name, "script": script}, desc

        items, descs = {}, {}
        for i in (1, 2):
            items["box_jinwu_txy_00%d" % i], descs["box_jinwu_txy_00%d" % i] = box("新刀法第%d层" % i, "打开可获得新刀法第%d层书页" % i)
        self.assertEqual(sf.learn_aliases(items, descs, fams), {"新刀法": "book_t_txy"})
        items["box_jinwu_txy_bad"], descs["box_jinwu_txy_bad"] = box("古谱残卷礼包（别的刀法）", "打开可获得【别的刀法】【另一门刀法】其中一种")
        self.assertEqual(sf.learn_aliases(items, descs, fams), {"新刀法": "book_t_txy"})  # 概率箱不参与
        items["box_jinwu_txy_bad2"], descs["box_jinwu_txy_bad2"] = box("别的刀法第1层", "打开可获得别的刀法第1层书页")
        self.assertEqual(sf.learn_aliases(items, descs, fams), {})  # 组里出现了第二门武学
        # 箱名没写武学（只写「第一页」）、说明写了：也算证据（box_txxhjp_1「太玄镶华剑谱」）
        items, descs = {}, {}
        items["box_jinwu_txy_1"], descs["box_jinwu_txy_1"] = box("第一页", "右键点击打开礼包,获得绑定的道具内含太玄剑法所有招式第一页")
        self.assertEqual(sf.learn_aliases(items, descs, fams), {"太玄剑法": "book_t_txy"})

    @staticmethod
    def skill_items():
        """合成件族（招 01 / 02）：
        book_T_txy  新族（同镜花水月刀族的形）：页 01、04-06、09-12；档位书 _1st/_2nd/_3rd（没写
                    SkillMaxLevel，按后缀）
        book_T_qy   入门书写成 4 位尾（book_T_qy0101「兵无常势01」，SkillMaxLevel 3）；_jj/_zj
        book_T_old  古谱老族：页 01/02/03/09-12，没有档位书；有秘籍件「古谱刀法秘籍」
        """
        items = {}

        def page(base, move, pg):
            items["%s%02d%02d" % (base, move, pg)] = {"script": "SkillPage", "SkillMaxLevel": str(pg)}

        def book(sec, level=None):
            items[sec] = {"script": "SkillBook", "SkillMaxLevel": level or ""}

        for move in (1, 2):
            for pg in (1, 4, 5, 6, 9, 10, 11, 12):
                page("book_T_txy", move, pg)
            for suffix in ("1st", "2nd", "3rd"):
                book("book_T_txy%02d_%s" % (move, suffix))
            for pg in (4, 5, 6, 9):
                page("book_T_qy", move, pg)
            book("book_T_qy%02d01" % move, "3")
            book("book_T_qy%02d_jj" % move, "6")
            book("book_T_qy%02d_zj" % move, "8")
            for pg in (1, 2, 3, 9, 10):
                page("book_T_old", move, pg)
            for pg in (4, 5, 6, 7, 8):  # 雪斋剑法族：缩写 hyjf 不是拼音首字母，靠别名表
                page("book_T_jh_hyjf", move, pg)
            book("book_T_jh_hyjf%02d_rm" % move, "3")
            page("book_T_kl_hyjf", move, 4)  # 昆仑的同缩写族：光写 hyjf 会多义
            page("book_T_wd_lyjf", move, 4)  # 武当的同缩写族（两仪剑法）：光写 lyjf 会多义
            page("book_T_jh_lyjf", move, 9)
            # 页位件的 script 写成 SkillBook（疯魔噬日族的形）：01 Max=1、02 Max=2 都被层带认成入门书
            book("book_T_fmfz%02d01" % move, "1")
            book("book_T_fmfz%02d02" % move, "2")
        items["book_T_old"] = {"script": "SkillBook", "ItemType": "20", "Name": "古谱刀法秘籍"}
        items["cjbook_T_x"] = {"script": "ToolItem", "ItemType": "20", "Name": "魅影残卷"}
        return items

    def test_families_and_pieces(self):
        sf = skill_pack_fill
        book, canjuan, fams = sf.build_indexes(self.skill_items())
        self.assertEqual((book, canjuan), ({"古谱刀法": "book_T_old"}, {"魅影": "cjbook_T_x"}))
        self.assertEqual(sorted(fams), ["book_t_fmfz", "book_t_jh_hyjf", "book_t_jh_lyjf", "book_t_kl_hyjf",
                                        "book_t_old", "book_t_qy", "book_t_txy", "book_t_wd_lyjf"])
        self.assertEqual(fams["book_t_txy"]["books"], {
            "入门": ["book_T_txy01_1st", "book_T_txy02_1st"], "进阶": ["book_T_txy01_2nd", "book_T_txy02_2nd"],
            "中阶": ["book_T_txy01_3rd", "book_T_txy02_3rd"]})
        # 入门书写成 4 位尾：按 SkillMaxLevel（3）归入门档
        self.assertEqual(fams["book_t_qy"]["books"]["入门"], ["book_T_qy0101", "book_T_qy0201"])
        self.assertEqual(fams["book_t_old"]["books"], {})

        txy, qy, old = fams["book_t_txy"], fams["book_t_qy"], fams["book_t_old"]
        pick = lambda fam, kind, spec: sf.spec_items(fam, kind, spec)  # noqa: E731
        # 篇＝该档档位书全招（不是第 1 页）；有第 9 页也给中阶书
        self.assertEqual(pick(txy, "grade", "入门"), (["book_T_txy01_1st", "book_T_txy02_1st"], "入门篇书 2 招"))
        self.assertEqual(pick(qy, "grade", "中阶")[0], ["book_T_qy01_zj", "book_T_qy02_zj"])
        # 没有档位书的古谱老族：篇 → 页常量
        self.assertEqual(pick(old, "grade", "入门")[0], ["book_T_old0101", "book_T_old0102", "book_T_old0201", "book_T_old0202"])
        self.assertEqual(pick(old, "grade", "进阶")[0], ["book_T_old0103", "book_T_old0203"])
        self.assertEqual(pick(old, "grade", "精研"), ([], ""))  # 老族没有的页 → 给不出
        # 层：有页给页；1-3 / 7-8 没页落档位书（每种书只给一次）
        self.assertEqual(pick(txy, "layer", (1, 1))[0], ["book_T_txy0101", "book_T_txy0201"])
        self.assertEqual(pick(txy, "layer", (2, 2))[0], ["book_T_txy01_1st", "book_T_txy02_1st"])
        self.assertEqual(pick(txy, "range", (1, 3))[0], sorted(["book_T_txy0101", "book_T_txy0201",
                                                                 "book_T_txy01_1st", "book_T_txy02_1st"]))
        self.assertEqual(pick(txy, "range", (4, 6))[0], sorted("book_T_txy%02d%02d" % (mv, pg) for mv in (1, 2) for pg in (4, 5, 6)))
        self.assertEqual(pick(txy, "range", (7, 9)), (sorted(["book_T_txy01_3rd", "book_T_txy02_3rd", "book_T_txy0109", "book_T_txy0209"]),
                                                       "中阶书 2 招＋第9页 2 招"))
        self.assertEqual(pick(txy, "range", (10, 12))[1], "第10页 2 招＋第11页 2 招＋第12页 2 招")
        self.assertEqual(pick(qy, "range", (1, 10))[1], "入门书 2 招＋第4页 2 招＋第5页 2 招＋第6页 2 招＋中阶书 2 招＋第9页 2 招")

    def test_resolve_bridges_and_gaps(self):
        sf = skill_pack_fill
        book, canjuan, fams = sf.build_indexes(self.skill_items())
        rows, info = sf.resolve("box_old_002", "古谱刀法", "layer", (2, 2), book, canjuan, fams)
        self.assertEqual(([r[0] for r in rows], info), (["book_T_old0102", "book_T_old0202"], "第2页 2 招（秘籍件）"))
        rows, info = sf.resolve("box_book_T_txy_004", "新刀法", "layer", (4, 4), book, canjuan, fams)
        self.assertEqual(([r[0] for r in rows], info), (["book_T_txy0104", "book_T_txy0204"], "第4页 2 招（节名内嵌）"))
        rows, info = sf.resolve("box_jinwu_txy_001", "新刀法", "grade", "入门", book, canjuan, fams)
        self.assertEqual((rows, info), ([("book_T_txy01_1st", 1), ("book_T_txy02_1st", 1)], "入门篇书 2 招（节名缩写）"))
        self.assertEqual(sf.resolve("box_x", "魅影", "canjuan", 2, book, canjuan, fams), ([("cjbook_T_x", 2)], "残卷件×2"))
        self.assertEqual(sf.resolve("box_x", "没有的刀法", "layer", (1, 1), book, canjuan, fams),
                         (None, "武学无秘籍/页族（没有的刀法）"))
        self.assertTrue(sf.resolve("box_old_x", "古谱刀法", "layer", (7, 7), book, canjuan, fams)[1].startswith("规格 (7, 7) 无件"))
        # 节名缩写要整段命中且唯一：fgy 不命中 fgyx，多义不猜
        self.assertEqual(sf.token_base("box_x_fgy_001", {"book_t_fgy": {}, "book_t_zz": {}}), "book_t_fgy")
        self.assertEqual(sf.token_base("box_x_fgy_001", {"book_t_fgyx": {}}), None)
        self.assertEqual(sf.token_base("box_x_fgy_001", {"book_t_fgy": {}, "book_s_fgy": {}}), None)
        # 活动前缀 lzy 不当缩写：件族 book_skill_lzy_jjgc_hcly 里也带这一段，否则 box_lzy_* 的箱会唯一命中它
        hcly = {"book_skill_lzy_jjgc_hcly": {"pages": [(1, 1, "x")], "books": {}}}
        self.assertEqual(sf.token_base("box_lzy_cbt_wxdh001", hcly), None)
        self.assertEqual(sf.token_base("box_jjgc_x_001", hcly), "book_skill_lzy_jjgc_hcly")
        # 别名表：缩写不是拼音首字母的族（雪斋剑法 → hyjf）
        rows, info = sf.resolve("ruyifudai_box_x", "雪斋剑法", "range", (4, 6), book, canjuan, fams)
        self.assertEqual((rows, info), (
            [(s, 1) for s in sorted("book_T_jh_hyjf%02d%02d" % (mv, pg) for mv in (1, 2) for pg in (4, 5, 6))],
            "第4页 2 招＋第5页 2 招＋第6页 2 招（武学名别名）"))
        rows, info = sf.resolve("ruyifudai_box_x", "雪斋剑法", "range", (1, 3), book, canjuan, fams)
        self.assertEqual([r[0] for r in rows], ["book_T_jh_hyjf01_rm", "book_T_jh_hyjf02_rm"])
        rows, info = sf.resolve("box_jsdc_shp_x", "流云剑法", "layer", (9, 9), book, canjuan, fams)
        self.assertEqual([r[0] for r in rows], ["book_T_jh_lyjf0109", "book_T_jh_lyjf0209"])
        # 页位件 script 写成 SkillBook（…fmzf0101「疯魔噬日1」Max=1、…0102 Max=2）：节尾页号＝SkillMaxLevel
        # → 是页位件，不按层带当入门书（12-07；原先当入门书就每招两件、整箱「同招同角色重复」不填）；
        # 入门篇落老族页常量第 1-2 页
        self.assertEqual(fams["book_t_fmfz"], {"pages": [(1, 1, "book_T_fmfz0101"), (1, 2, "book_T_fmfz0102"),
                                                        (2, 1, "book_T_fmfz0201"), (2, 2, "book_T_fmfz0202")], "books": {}})
        self.assertEqual(sf.resolve("box_fmfz_rm", "疯魔噬日", "grade", "入门", book, canjuan, fams),
                         ([("book_T_fmfz0101", 1), ("book_T_fmfz0102", 1), ("book_T_fmfz0201", 1), ("book_T_fmfz0202", 1)],
                          "古谱第 1/2 页 2 招（节名缩写）"))
        # 真档位书的页号对不上上限（book_T_qy0101「兵无常势01」Max 3）→ 仍是入门书
        self.assertEqual(fams["book_t_qy"]["books"]["入门"], ["book_T_qy0101", "book_T_qy0201"])
        # 同招同档的几种写法只留一件：名字带档位字样的 > 上限＝档位上限的 > 节名最短
        items = self.skill_items()
        items["book_T_qy01_act"] = {"script": "SkillBook", "SkillMaxLevel": "6", "Name": "n_act"}
        items["book_T_qy01_rm_old"] = {"script": "SkillBook", "SkillMaxLevel": "2", "Name": "n_old"}
        _, _, fams = sf.build_indexes(items, {"n_act": "兵无常势(棍法)", "n_old": "兵无常势(入门篇1-2)"})
        self.assertEqual(fams["book_t_qy"]["books"]["进阶"], ["book_T_qy01_jj", "book_T_qy02_jj"])  # 招 01：压过 _act
        self.assertEqual(fams["book_t_qy"]["books"]["入门"], ["book_T_qy0101", "book_T_qy0201"])  # 招 01：上限 3 压过旧版 2
        items["book_T_qy01_jj_fc"] = {"script": "SkillBook", "SkillMaxLevel": "6", "Name": "n_jj"}
        _, _, fams = sf.build_indexes(items, {"n_act": "兵无常势(棍法)", "n_old": "兵无常势(入门篇1-2)", "n_jj": "兵无常势进阶篇"})
        self.assertEqual(fams["book_t_qy"]["books"]["进阶"], ["book_T_qy01_jj", "book_T_qy02_jj"])  # 没名字的不扣分，同分取节名短
        # 新旧名的另一边也拿去找族：说明写「傲雪凌霜掌」（习得别名）、箱名只写「飘雪」（ART_SAME）；
        # 不在同一门表里的（天魔追魂刀 ↔ 泼天风雨刀）不乱认
        learned = dict(sf.LEARNED)
        sf.LEARNED.clear()
        sf.LEARNED["傲雪凌霜掌"] = "book_T_jh_hyjf"
        try:
            self.assertEqual(sf.find_base("box_x", "飘雪", book, fams), ("book_t_jh_hyjf", "武学名别名"))
            self.assertEqual(sf.find_base("box_x", "泼天风雨刀", book, fams), (None, ""))
        finally:
            sf.LEARNED.clear()
            sf.LEARNED.update(learned)

    def test_neigong_layer_books(self):
        """内功层书（ng_book_…「X(第N层)」，ItemType 2017）：一门内功一族、页号＝层号、没有档位书；
        内功名一字之差也算同一门（摩珂心经 / 摩诃心经）；名字在 stringname 里，不带表认不出。"""
        sf = skill_pack_fill
        items = {"ng_book_t_x_001%02d" % n: {"Name": "k%d" % n, "script": "SkillPage", "SkillMaxLevel": str(n)}
                 for n in (1, 2, 3, 10, 11)}
        names = {"k%d" % n: "某心经(第%d层)" % n for n in (1, 2, 3, 10, 11)}
        book, canjuan, fams = sf.build_indexes(items, names)
        self.assertEqual((book, canjuan, sorted(fams)), ({}, {}, ["ng:某心经"]))
        self.assertFalse([k for k in sf.build_indexes(items)[2] if k.startswith("ng:")])  # 不带表认不出
        rows, info = sf.resolve("box_prize_x_jqrw_01", "某心经", "range", (10, 11), book, canjuan, fams)
        self.assertEqual((rows, info), ([("ng_book_t_x_00110", 1), ("ng_book_t_x_00111", 1)], "内功第10-11层书 2 本（内功层书）"))
        self.assertEqual(sf.resolve("box_x", "某心经", "layer", (2, 2), book, canjuan, fams),
                         ([("ng_book_t_x_00102", 1)], "内功第2层书 1 本（内功层书）"))
        self.assertEqual(sf.resolve("box_x", "某必经", "layer", (2, 2), book, canjuan, fams)[0], [("ng_book_t_x_00102", 1)])
        # 区间里缺的层只给有的层；档位规格 / 多义 / 没有的内功给不出
        self.assertEqual(sf.resolve("box_x", "某心经", "range", (1, 12), book, canjuan, fams)[1], "内功第1-11层书 5 本（内功层书）")
        rows, why = sf.resolve("box_x", "某心经", "grade", "入门", book, canjuan, fams)
        self.assertIsNone(rows)
        self.assertTrue(why.startswith("规格 '入门' 无件"), why)
        self.assertEqual(sf.resolve("box_x", "没有的心经", "layer", (1, 1), book, canjuan, fams),
                         (None, "武学无秘籍/页族（没有的心经）"))
        fams["ng:某必经"] = {"pages": [(1, 2, "ng_book_t_y_00102")], "books": {}, "ng": True}
        self.assertEqual(sf.ng_base("某心经", fams), "ng:某心经")  # 写得上就直接要，不走一字之差
        self.assertEqual(sf.ng_base("某心法", fams), "ng:某心经")  # 同长一字之差、只命中一门
        fams["ng:某心律"] = {"pages": [(1, 2, "ng_book_t_z_00102")], "books": {}, "ng": True}
        self.assertIsNone(sf.ng_base("某心法", fams))  # 一字之差命中两门：不猜
        # 层书里有只叫「血刀」的内功：招式样的名字不去查（same_art 的二字公共前缀不算数）
        fams["ng:血刀"] = {"pages": [(1, 2, "ng_book_t_w_00102")], "books": {}, "ng": True}
        self.assertIsNone(sf.ng_base("血刀刀法", fams))
        self.assertIsNone(sf.ng_base("血刀", fams))  # 层书里只叫「血刀」的内功：名字不带内功样的尾字，不查
        self.assertEqual(sf.token_base("box_ng_x_001", fams), None)  # 内功族不参与节名缩写

    def test_collect_fallback(self):
        """分布兜底盖住的箱（fallback）不算「别人已配置」——说明写明武学规格的由这里接管、分布让位；
        人工表写了的照旧不碰。"""
        sf = skill_pack_fill
        named = {"BoxA": ("甲刀法礼包", "BoxItem"), "BoxB": ("乙刀法礼包", "BoxItem"), "BoxC": ("丙刀法礼包", "BoxItem")}
        contents = {"boxa": 1, "boxb": 1, "boxc": 1}
        self.assertEqual(sf.collect_todo(named, {}, contents, own=set(), human=set()), [])
        self.assertEqual(sf.collect_todo(named, {}, contents, own=set(), human=set(), fallback={"boxb"}), ["BoxB"])
        self.assertEqual(sf.collect_todo(named, {"boxb": "fixed/desc"}, contents, own={"boxa"}, human={"boxc"},
                                     fallback={"boxb"}), ["BoxA", "BoxB"])
        items = {"BoxB": {"script": "BoxItem", "Name": "乙刀法礼包"}, "BoxA": {"script": "BoxItem", "Name": "甲刀法礼包"}}
        descs = {"BoxB": "打开可获得乙刀法第4层书页", "BoxA": "打开可获得甲刀法第4层书页"}
        self.assertEqual(sf.collect_desc_todo(items, descs, {}, contents, own=set(), human=set(), fallback={"boxb"}), ["BoxB"])

    def test_collect_and_render(self):
        sf = skill_pack_fill
        named = {"BoxA": ("甲刀法第一层礼包", "BoxItem"), "BoxB": ("乙刀法第一层礼包", "BoxItem"),
                 "BoxC": ("丙刀法第一层礼包", "BoxItem"), "BoxD": ("丁秘籍礼包", "GCBoxItem")}
        status = {"boxb": "fixed/override", "boxc": "fixed/desc"}
        # BoxA：自己的产物，box_contents 已有仍是待填；BoxB：报告回显 fixed/override 仍是待填；
        # BoxC：人工表写了 / 报告已解析 → 不填；BoxD：非开包族
        todo = sf.collect_todo(named, status, {"boxa": 1}, own={"boxa", "boxb"}, human={"boxc"})
        self.assertEqual(todo, ["BoxA", "BoxB"])
        done = [("Box_Q", '"求败棍法"礼盒', [("x", 1), ("y", 2)], "规格←箱名｜第1页 2 招")]
        root = ET.fromstring(sf.render(done))
        self.assertEqual(root.find("Box").get("note"), '招式族定稿｜"求败棍法"礼盒｜规格←箱名｜第1页 2 招')
        self.assertEqual([(i.get("item"), i.get("amount")) for i in root.find("Box/Fixed")], [("x", "1"), ("y", "2")])
        self.assertEqual(sf.blocks_text(done), '  <Box id="box_q">\n    <Item item="x" min="1" max="1" />\n'
                                               '    <Item item="y" min="2" max="2" />\n  </Box>\n')


class RepoDataTest(TmpDirTest):
    """仓内 testdata 的真档（不依赖数据根）。"""

    def test_contents_table(self):
        contents = boxgen.read_contents(os.path.join(REPO, "testdata", "share", "drop", "box_contents.xml"))
        # 6,933 箱 / 18,307 条（描述还原）＋ 2026-12-05 网搜公告定稿 11 箱 / 55 条
        # （47 道具行＋8 特殊行，overrides.xml 人工覆写）＋分布兜底 786 箱 / 2,611 条
        # （overrides_distribution.xml 生成；2026-12-07 让位给招式族 107 箱）＋招式族定稿 1,069 箱 /
        # 10,491 条（overrides_skill.xml 生成；12-07 按说明扩到全部开包族箱）。
        self.assertEqual((len(contents), sum(len(v) for v in contents.values())), (8799, 31464))
        # 施毒石礼包「右键点击打开，可以获得20个施毒石」
        self.assertEqual(contents["9ygc_huodong_001"], [{"item": "ronghe_50003", "min": 20, "max": 20}])
        # 网搜定稿样例：清明礼包（32440）＝道具三行＋名俊 30 天＋修为 100 万。
        self.assertEqual(contents["box_qingming_0001"], [
            {"item": "ride_windrunner_001", "min": 1, "max": 1},
            {"item": "fixitem_002", "min": 500, "max": 500},
            {"item": "backtown_tool", "min": 20, "max": 20},
            {"special": "vip", "min": 30, "max": 30},
            {"special": "faculty", "min": 1000000, "max": 1000000}])
        # 周年顶格（2026-12-05 裁决）：无档位周年箱行数 ≥6；档位箱特等 > 纪念。
        self.assertGreaterEqual(len(contents["1yearbox"]), 6)
        self.assertGreater(len(contents["9ygc_yy_001"]), len(contents["9ygc_yy_005"]))
        # HEAD 已有条件规则的箱（报告 rule/pick，走 box_conditional＋Lua，运行时脚本优先）
        # 不进固定清单：分布兜底不碰中秋祈福包；网搜轮盖掉它们的 5 箱覆写与特惠礼包权重包
        # 已撤回（旧公告的固定清单比当前 desc 的「各支都发＋随机取一」给得少）。
        for sec in ("box_zqqf_madh", "box_hd_zmjh_01", "box_qxxltzb_001", "box_wnhd_gnhklb01",
                    "box_lzy_zqqf", "box_yxqf_madh", "box_wnhd_thlb01"):
            self.assertNotIn(sec, contents, sec)
        self.assertEqual(boxgen.merged_override_packs(boxgen.DEFAULT_OVERRIDES), {})
        # 招式族定稿样例（skill_pack_fill.py）：第 N 层＝第 N 页；1-3 层没页落入门书
        self.assertEqual(contents["box_jinwu_cjhyy_001"], [
            {"item": "book_CS_jh_cjhyy%02d01" % mv, "min": 1, "max": 1} for mv in range(1, 9)])
        self.assertEqual([r["item"] for r in contents["box_book_cs_jh_jhsyd_rm"]],
                         ["book_CS_jh_jhsyd%02d_1st" % mv for mv in range(1, 8)])
        # 篇＝该档档位书全招（desc「载着全套惊鸿刀法的入门篇」），不是第 1 页 / 第 9 页
        self.assertEqual([r["item"] for r in contents["box_jhdf_rm"]], ["book_CS_jh_jhdf%02d_rm" % mv for mv in range(1, 9)])
        self.assertEqual([r["item"] for r in contents["box_qyzf_zj"]], ["book_CS_jh_qyzf%02d_zj" % mv for mv in range(1, 8)])
        # 7-9 层＝中阶书＋第 9 页（这个族 7-8 层没有页）
        self.assertEqual([r["item"] for r in contents["box_book_cs_jh_jhsyd_79"]],
                         [x for mv in range(1, 8) for x in ("book_CS_jh_jhsyd%02d09" % mv, "book_CS_jh_jhsyd%02d_3rd" % mv)])
        # 青云掌法的入门书是 4 位尾的 SkillBook（book_CS_jh_qyzf0101「兵无常势01」，SkillMaxLevel 3）
        self.assertEqual([r["item"] for r in contents["box_qyzf_rm"]], ["book_CS_jh_qyzf%02d01" % mv for mv in range(1, 8)])
        # 雪斋剑法：缩写 hyjf 不是拼音首字母，走别名表；括注「雪斋剑法6」是档位序号（＝四至六层，规格看
        # 说明 / 报告名）；1-3 层没页落入门书
        self.assertEqual([r["item"] for r in contents["ruyifudai_box_031"]],
                         sorted("book_CS_jh_hyjf%02d%02d" % (mv, pg) for mv in range(1, 9) for pg in (4, 5, 6)))
        self.assertEqual([r["item"] for r in contents["fudai15_88_box_035"]],
                         ["book_CS_jh_hyjf%02d_rm" % mv for mv in range(1, 9)])
        # 刘云剑法礼包：箱名把武学写错一个字、规格全在 desc 里（「1-3层流云剑法武学」）→ 流云剑法
        # 的 jh 族；1-3 层＝第 1 页＋入门书（这个族只有第 1 页和 9-12 页）
        self.assertEqual([r["item"] for r in contents["box_jsdc_shp_001"]],
                         sorted(["book_CS_jh_lyjf%02d01" % mv for mv in range(1, 8)]
                                + ["book_CS_jh_lyjf%02d_1st" % mv for mv in range(1, 8)]))
        self.assertEqual([r["item"] for r in contents["box_jsdc_shp_011_12"]],
                         sorted("book_CS_jh_lyjf%02d%02d" % (mv, pg) for mv in range(1, 8) for pg in (11, 12)))
        # 箱名无层无篇（说明也没写规格）的不填
        for sec in ("jixiangfudai_box_002", "jixiangfudai_box_003", "jixiangfudai_box_004"):
            self.assertNotIn(sec, contents, sec)
        # 2026-12-07 按说明扩到全部开包族箱：魅影剑法一族——入门＝入门书 8 招（第 1-3 层带没有页位件）、
        # 进阶＝第 4-6 页、一套＝第 4 页、1-10 层＝入门书＋第 4-10 页（第 9 / 10 页位件只有 7 招：招 06 没有）
        self.assertEqual([r["item"] for r in contents["huodong_myjf_002"]], ["book_CS_jh_myjf%02d_1st" % mv for mv in range(1, 9)])
        self.assertEqual([r["item"] for r in contents["box_myjf_01"]], ["book_CS_jh_myjf%02d_1st" % mv for mv in range(1, 9)])
        self.assertEqual([r["item"] for r in contents["huodong_myjf_003"]],
                         sorted("book_CS_jh_myjf%02d%02d" % (mv, pg) for mv in range(1, 9) for pg in (4, 5, 6)))
        self.assertEqual([r["item"] for r in contents["box_myjf_04"]], ["book_CS_jh_myjf%02d04" % mv for mv in range(1, 9)])
        self.assertEqual([r["item"] for r in contents["huodong_myjf_001"]],
                         sorted(["book_CS_jh_myjf%02d_1st" % mv for mv in range(1, 9)]
                                + ["book_CS_jh_myjf%02d%02d" % (mv, pg) for mv in range(1, 9) for pg in range(4, 11)
                                   if pg < 9 or mv != 6]))
        # 说明与报告名两票对一票、箱名写的是另一门 → 按说明（全真剑法第1层＝无为剑法；「天魔追魂刀6层」
        # 的说明与报告名都是泼天风雨刀 → kfdf 族）
        self.assertEqual([r["item"] for r in contents["box_gujwhjf_1"]], ["book_CS_jh_whjf%02d01" % mv for mv in range(1, 9)])
        self.assertEqual([r["item"] for r in contents["box_drop_ptfyd_06"]], ["book_CS_jh_kfdf%02d06" % mv for mv in range(1, 8)])
        # 分布兜底让位：箱名不带招式域关键字的武学礼包由招式族按说明给（原来是分布的通用道具）
        self.assertEqual([r["item"] for r in contents["ruyifudai_box_040"]], ["book_CS_jh_jzbf%02d_1st" % mv for mv in range(1, 9)])
        self.assertEqual([r["item"] for r in contents["fudai15_88_box_017"]],
                         sorted("book_CS_jy_dqd%02d%02d" % (mv, pg) for mv in range(1, 8) for pg in (1, 2, 3)))
        # 报告名的错字「四只六层」＝四至六层（括注内层的连接符与说明句式同一套）：陪风刀诀第 4-6 页
        self.assertEqual([r["item"] for r in contents["fudai15_88_box_018"]],
                         sorted("book_CS_jy_dqd%02d%02d" % (mv, pg) for mv in range(1, 8) for pg in (4, 5, 6)))
        # 流沙：件族节名是全拼 liusha（手写别名表）
        self.assertEqual([r["item"] for r in contents["box_ls_rm"]], ["book_CS_jh_liusha%02d01" % mv for mv in range(1, 9)])
        # 内功层书（ng_book_…「X(第N层)」）：神机营剧情奖励包（定军武略10-20）的说明写 10-21 层
        self.assertEqual([r["item"] for r in contents["box_prize_sjy_jqrw_01"]], ["ng_book_sjy_001%d" % n for n in range(10, 22)])
        # 页位件 script 写成 SkillBook 的按「节尾页号＝上限」认页（12-07）：傲雪凌霜掌第 5 / 6 层＝第 5 / 6 页
        # （以前当成进阶书、每招好几本，整箱不填）；疯魔乱棍 4-6 层＝第 4-6 页
        self.assertEqual([r["item"] for r in contents["box_drop_axlsz_swl_002c5"]], ["book_CS_em_pxcyz%02d05" % mv for mv in range(1, 9)])
        self.assertEqual([r["item"] for r in contents["fudai15_88_box_030"]],
                         sorted("book_CS_jh_fmzf%02d%02d" % (mv, pg) for mv in range(1, 10) for pg in (4, 5, 6)))
        # 同招同档的几种写法只给一件：乱势八谋招 07 取新版 _fc、太极拳进阶取 _jj_a
        self.assertEqual([r["item"] for r in contents["box_drop_lsbm_rm"]],
                         ["book_CS_jh_lsbm%02d_rm" % mv for mv in (1, 2, 3, 4, 5, 6)] + ["book_CS_jh_lsbm07_rm_fc", "book_CS_jh_lsbm08_rm"])
        self.assertEqual([r["item"] for r in contents["hdgp_tjq_box_002"]],
                         ["book_CS_wd_tjq%02d_jj_a" % mv for mv in (1, 2, 3, 4, 5, 6)] + ["book_CS_wd_tjq07_jj", "book_CS_wd_tjq08_jj_a"])

    def test_generated_tables_match_committed_contents(self):
        """两张生成表（分布兜底 / 招式族定稿）逐箱等于仓内 box_contents 里拼进去的行、
        顺序也等于全量 build 的产物顺序（道具行在前、特殊行在后）——拼接产物与生成源
        不许漂移；与人工表不重叠。"""
        contents = boxgen.read_contents(os.path.join(REPO, "testdata", "share", "drop", "box_contents.xml"))
        human = boxgen.load_overrides(boxgen.DEFAULT_OVERRIDES)
        seen = set()
        for name in ("overrides_distribution.xml", "overrides_skill.xml"):
            table = boxgen.load_overrides(os.path.join(REPO, "tools", "boxgen", name))
            self.assertTrue(table, name)
            for key, spec in table.items():
                self.assertNotIn(key, human, "生成表与人工表重叠: %s" % key)
                self.assertNotIn(key, seen)
                seen.add(key)
                want = [{"item": e["item"], "min": e["amount"], "max": e["amount"]} for e in spec["fixed"]]
                want += [{"special": s["kind"], "min": s["amount"], "max": s["amount"]} for s in spec.get("specials") or []]
                self.assertEqual(contents.get(key), want, "%s %s" % (name, key))
        dist = boxgen.load_overrides(os.path.join(REPO, "tools", "boxgen", "overrides_distribution.xml"))
        self.assertEqual(len(dist), 786)
        self.assertEqual(len(boxgen.load_overrides(os.path.join(REPO, "tools", "boxgen", "overrides_skill.xml"))), 1069)
        # 两张生成表互斥：招式族按说明接管的武学礼包，分布兜底不再给通用道具
        for sec in ("ruyifudai_box_040", "fudai15_88_box_017", "ruyifudai_box_025", "fudai15_88_box_029"):
            self.assertNotIn(sec, dist, sec)


@unittest.skipUnless(os.path.isdir(DATA_ROOT), "数据根不存在（NINEYIN_BOXGEN_ROOT 或 boxgen 的 -root 缺省值）")
class RepoItemBoxesTest(unittest.TestCase):
    def test_regenerated_from_repo_table_matches_committed_file(self):
        """仓内 item_boxes.xml ＝ 仓内 box_contents.xml + 数据根 合成的那份（md5 值随数据根副本与行尾走，不比）。"""
        raw = boxgen.read_bytes(os.path.join(REPO, "testdata", "share", "drop", "box_contents.xml"))
        text, _ = boxgen.item_boxes_xml(
            {key: boxgen.fixed_pairs(entries) for key, entries in boxgen.contents_of(ET.fromstring(raw)).items()}, "0" * 32, DATA_ROOT,
            extra_packs=boxgen.merged_override_packs(boxgen.DEFAULT_OVERRIDES))
        committed = boxgen.read_bytes(os.path.join(REPO, "testdata", "ini", "Item", "item_boxes.xml")).decode("utf-8")

        def strip(s):
            return re.sub(r"md5=[0-9a-f]{32}", "md5=…", s.replace("\r\n", "\n"))

        self.assertEqual(strip(text), strip(committed))


@unittest.skipUnless(os.path.isdir(DATA_ROOT), "数据根不存在（NINEYIN_BOXGEN_ROOT 或 boxgen 的 -root 缺省值）")
class RepoSkillAliasTest(unittest.TestCase):
    def test_alias_tokens_hit_exactly_one_family(self):
        """ART_ALIAS 里每条的分段组合在真实物品表里恰好命中一个件族（别名表过期 / 写错在这里红）。"""
        _, _, fams = skill_pack_fill.build_indexes(skill_pack_fill.load_items(DATA_ROOT))
        for art, token in skill_pack_fill.ART_ALIAS.items():
            # 空壳族（tbook_ / tibook_ 前缀）不算多义：alias_base 的口径
            self.assertTrue(skill_pack_fill.alias_base(token, fams), "%s → %s 没有唯一命中" % (art, token))

    def test_learned_aliases_on_real_data(self):
        """习得别名在真档上的几条硬口径：学得到的几对（含旧名：泼天风雨刀的节名缩写是 kfdf「狂风刀法」、
        Box_kfdf_lv08「泼天风雨刀08」）、不许学到的几对（xlxf 是「一斧斩破江河断」的族，组里混着提
        「打狗八绝 / 捻花功 / 太极拳」的箱子；hcly 组 620 箱什么奖励都有）。"""
        sf = skill_pack_fill
        items = sf.load_items(DATA_ROOT)
        _, _, fams = sf.build_indexes(items)
        learned = sf.learn_aliases(items, sf.load_descs(DATA_ROOT, items), fams)
        for art, base in (("八卦刀", "book_cs_jh_bgd"), ("金刚魔吟杵", "book_cs_jh_jgmnc"), ("傲雪凌霜掌", "book_cs_em_pxcyz"),
                          ("血龙邪斧", "book_cs_by_xlxf"), ("太玄镶华剑谱", "book_cs_dh_txxhjp"), ("野球拳", "book_cs_jh_yqq"),
                          ("泼天风雨刀", "book_cs_jh_kfdf"), ("天魔追魂刀", "book_cs_tm_tmzhd")):
            self.assertEqual(learned.get(art), base, art)
        for art in ("打狗八绝", "捻花功", "太极拳", "每日签到", "师父"):
            self.assertNotIn(art, learned, art)
        # 手写别名表里的武学名，习得结果不能落到别的族
        for art, toks in sf.ART_ALIAS.items():
            if art in learned:
                self.assertTrue(set(toks) <= set(learned[art].split("_")), "%s 习得到 %s" % (art, learned[art]))


if __name__ == "__main__":
    unittest.main(verbosity=2)

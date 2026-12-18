#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""事件触发表（Buff_Trigger.xml）里关着的行 → 「没做与待裁决」清单（Markdown）。

按关行原因分节，每节按来源分表：
  内功的行    | 内功名 | buff名称(id) | 描述 |
  招式的行    | 套路 | 招式 | buff(id) | 描述 |
  两边都归不上的（批注图解 / 药品 / 阵法 / 装备 / 副本 / 怪物…）
             | 来源 | buff名称(id) | 描述 |
名字取官方文本表（string_buff_desc / string_skill_desc）；内功名、套路名取 extract_skill_text.py 生成的
参考册（docs/reference/武学与内功机制）。同一行在几档上文本相同的合成一行，描述前带〔N–M 档〕。

用法：
  python tools/skilltext/bufftrigger_pending_doc.py [--client <客户端资源根>]
      [--product <Buff_Trigger.xml>] [--reference <参考册目录>] [--out <输出 md>]
"""
import argparse
import glob
import html
import io
import os
import re
import sys
from collections import OrderedDict

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from idres import load_idres, clean  # noqa: E402

REPO = os.path.abspath(os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", ".."))
DEFAULT_CLIENT = r"F:\Game\Online\9yin\九阴资源\resources"
DEFAULT_OUT = os.path.join(REPO, "docs", "combat", "内功与招式事件触发_没做与待裁决清单.md")

# 关行原因的头一段 → 第三节的类（按这个次序列）。
CATEGORIES = [
    ("几率没给数值", "几率没给数值（等官服数值）"),
    ("吸收伤害（盾）", "盾（吸收伤害）"),
    ("挂哪个状态定不了", "挂哪个状态定不了"),
    ("带条件：", "表达不了的条件"),
    ("效果定不了", "效果定不了"),
    ("清除 / 解除状态", "清除状态"),
    ("计次", "计次（「N次后」）"),
    ("说的是目标", "说的是目标（身上状态）的行为"),
    ("带消耗", "带消耗（扣血 / 耗内力 / 扣层数）"),
    ("直接控制", "直接控制（没点名的状态可挂）"),
    ("反弹 / 反击", "反弹 / 反击伤害"),
    ("周期效果", "周期效果（由状态带）"),
    ("「一段时间里没再", "延时条件（「一段时间里没再…才触发」）"),
    ("给对手方回复", "给对手方回复"),
    ("按倍数", "按倍数 / 按伤害比例的回复"),
    ("状态没有时长", "挂不上的状态（没有时长、也不叠层）"),
]
UNRESOLVED = "点名的状态对不上（族里重名 / 全表重名 / 只有载体自己）"

# 「其他来源」按 ID 前缀分组；只给查得实的写中文，其余照前缀原样列。
FAMILY = {"pz": "图解 / 批注", "yp": "药品", "zhenfa": "阵法", "eqp": "装备", "ng": "内功（没归到具体内功）",
          "npc": "NPC", "boss": "Boss", "test": "测试", "task": "任务", "item": "物品", "itm": "物品"}

PROP = re.compile(r"<Property ([^>]*)/>")
ATTR = re.compile(r'(\w+)="([^"]*)"')

# 第一节：招式的同名状态行还关着的，按原因（Why 冒号后的那一段）怎么开。
SAME_FIX = {
    "非伤害技，没有命中事件可挂": "以自己为目标的由出招即挂（不在触发表里）；要给目标挂的等这一技有命中事件",
    "不是玩家武学": "阵法 / 副本 / NPC 的技能族，逐个核了对象再放开",
    "族里的后续状态，描述里没点名、也没写它的效果——是哪一招、哪一拍挂的说不准": "描述点了名、或写了它效果的已开；其余等弄清是哪一拍挂的",
    "后续状态与根同名同性质、或与别的成员描述相同——同一个状态的分档 / 分段，不是另一种效果": "不用开——招式挂的是根那一档",
    "描述写了几率没给数值": "等官服数值",
    "破防": "等引擎能判「这一击破没破防」（招架值被打空的那一击）；命中控制层同样写法的 117 行一起等",
    "几处几率写的数不一样": "等官服数值",
    "招式描述缺席，条件没法核": "文本表里补了描述再重跑生成器",
    "全文只写了给对方，状态又是自身——给谁两可": "全文只写了一边、又与状态的负面 / 增益相反——要人裁",
    "全文只写了给自身，状态又是对方——给谁两可": "全文只写了一边、又与状态的负面 / 增益相反——要人裁",
}
HEADING = re.compile(r"^### (.+?) `([^`]+)`")
SKILL_HEADING = re.compile(r"^#### \d+ (.+?) `([^`]+)`")
OVERVIEW_ROW = re.compile(r"^\|\s*\d+\s*\|\s*.+?\|\s*`([^`]+)`")
STATE_ROW = re.compile(r"`((?:mind_)?buf_[^`]+)`")
SKILL_STATE = re.compile(r"^(buf|buff)_CS_")


def category(why):
    """关行原因 → (节, 第三节的类名)。头一段之外是附带原因，渲染时另起。"""
    head = why.split("；")[0].strip()
    if head.startswith("招式的同名状态"):
        return "same", ""
    if head.startswith(("附加伤害", "直接造成伤害", "伤害计算行")):
        return "dmg", ""
    for prefix, label in CATEGORIES:
        if head.startswith(prefix):
            return "other", label
    if re.search(r"重名|对不上|在族里对上几个|只对上载体自己", head):
        return "other", UNRESOLVED
    return "other", head


def family_of(carrier):
    """→ (前缀段, ID 里连 buf_ / buff_ 的前缀写法)。"""
    m = re.match(r"^(?:mind_)?((?:buf|buff)_)?([A-Za-z0-9]+)", carrier)
    if not m:
        return carrier.split("_")[0], carrier.split("_")[0] + "_"
    return m.group(2), (m.group(1) or "") + m.group(2) + "_"


def level_label(levels):
    """几档合成的一行：〔1–3 档〕；全等级行不标。"""
    if not levels or levels == [0]:
        return ""
    runs, start, prev = [], levels[0], levels[0]
    for n in levels[1:]:
        if n != prev + 1:
            runs.append((start, prev))
            start = n
        prev = n
    runs.append((start, prev))
    return "〔%s 档〕" % "、".join(str(a) if a == b else "%d–%d" % (a, b) for a, b in runs)


def one_line(s):
    """多行文本 → 表格单元格里的一行。"""
    return re.sub(r"\s*\n\s*", "／", s).replace("|", "\\|").strip()


def side_notes(why, section):
    """头一段之外、又不属于本节原因的段落（「带条件：…」「几率没给数值」这类附带原因）。"""
    keep = [p.strip() for p in why.split("；")[1:] if p.strip() and not (
        section == "dmg" and p.strip().startswith(("附加伤害", "直接造成伤害")))]
    return "（另：%s）" % "；".join(keep) if keep else ""


def read_rows(path, closed=True):
    """产物里的行（等级标记不算）。closed：只取关着的；否则全取（开着、带 Calc 的伤害动作行另成一表）。"""
    rows = []
    with io.open(path, encoding="utf-8") as f:
        for line in f:
            m = PROP.search(line)
            if not m:
                continue
            r = OrderedDict((k, html.unescape(v)) for k, v in ATTR.findall(m.group(1)))
            if r.get("Event") == "*" or closed and r.get("Enabled") == "1":
                continue
            rows.append(r)
    return rows


def read_reference(refdir):
    """参考册 → 内功归属、套路归属。内功册：`###` 标题是内功名，节里表格行出现的状态键都归它；
    武学册：`###` 标题是套路名（带代码），总览行 / `####` 小节是招式键。"""
    owner, neigong_anchor, skill_taolu, taolu_code = {}, {}, {}, {}
    for path in sorted(glob.glob(os.path.join(refdir, "内功-*.md"))):
        name = None
        for line in io.open(path, encoding="utf-8"):
            if line.startswith("### "):
                m = HEADING.match(line)
                name = m.group(1).strip() if m else None
                if m:
                    neigong_anchor.setdefault(m.group(2).strip(), name)
                continue
            if name and line.startswith("|"):  # 这个内功节里表格行提到的状态键都归它
                for m in STATE_ROW.finditer(line):
                    owner.setdefault(m.group(1), name)
    for path in sorted(glob.glob(os.path.join(refdir, "武学-*.md"))):
        taolu = code = None
        for line in io.open(path, encoding="utf-8"):
            if line.startswith("### "):
                m = HEADING.match(line)
                taolu, code = (m.group(1).strip(), m.group(2).strip()) if m else (None, None)
                if m:
                    taolu_code.setdefault(code, taolu)
                continue
            m = SKILL_HEADING.match(line) or OVERVIEW_ROW.match(line)
            if m and taolu:  # 两组正则的末组都是招式键
                skill_taolu.setdefault(m.groups()[-1].strip(), (taolu, code))
    return owner, neigong_anchor, skill_taolu, taolu_code


def neigong_of(carrier, owner, neigong_anchor):
    """状态键 → 内功名：节里归到的内功优先；再按前缀找内功锚点（buf_ng_wd_003_1 → ng_wd_003）。"""
    base = carrier[5:] if carrier.startswith("mind_") else carrier
    if owner.get(carrier):
        return owner[carrier]
    if owner.get(base):
        return owner[base]
    parts = base.split("_")
    for n in range(len(parts), 0, -1):
        cands = ["_".join(parts[:n])]
        if parts[0] == "buf":
            cands.append("ng_" + "_".join(parts[1:n]))
        for cand in cands:
            if cand in neigong_anchor:
                return neigong_anchor[cand]
    return None


class Names(object):
    """官方文本表：状态名、招式名、逐级 / 逐层描述（只留用得上的键）。"""

    def __init__(self, client, buff_ids, skill_ids):
        self.buff_name, self.skill_name, self.buff_desc, self.skill_desc = {}, {}, {}, {}
        self._read(os.path.join(client, "text", "chineses", "string_buff_desc.idres"),
                   buff_ids, self.buff_name, self.buff_desc)
        self._read(os.path.join(client, "text", "chineses", "string_skill_desc.idres"),
                   skill_ids, self.skill_name, self.skill_desc)

    def _read(self, path, wanted, names, descs):
        table = load_idres(path)[0]
        for key, value in table.items():
            if key.startswith("desc_"):
                parts = key[5:].split("_")
                for n in range(len(parts) - 1, 0, -1):  # 最长的 wanted ID 当前缀
                    cand, tail = "_".join(parts[:n]), parts[n:]
                    if cand in wanted and tail[0].isdigit() and all(t == "0" for t in tail[1:]):
                        text = value
                        for _ in range(3):  # 值是另一个键名（「desc_xxx_1」）＝指到那条描述
                            if text == key or not text.startswith("desc_") or text not in table:
                                break
                            text = table[text]
                        if int(tail[0]) > 0 and text != key and not text.startswith("desc_"):
                            descs.setdefault(cand, OrderedDict())[int(tail[0])] = text
                        break
            elif key in wanted and value != key and "<" not in value:
                names[key] = value

    def buff(self, buff_id):
        return self.buff_name.get(buff_id) or self.buff_name.get(buff_id[5:] if buff_id.startswith("mind_") else "")

    def skill(self, skill):
        """招式名；变体键（_sky / _hide / _npc…）自己没名字的，用本招的名字。"""
        name = self.skill_name.get(skill)
        if not name:
            base = re.sub(r"(?:_sky|_hide|_npc|_[mf])+$", "", skill)
            name = self.skill_name.get(base) if base != skill else None
        return name

    @staticmethod
    def merged(descs, name):
        """逐级 / 逐层描述 → 一格文本：相邻档文本相同合成一段、段前带〔N–M 档〕；全相同不带档。"""
        if not descs:
            return ""
        groups = []  # [[档…, 文本]]
        for level in sorted(descs):
            lines = [l for l in clean(descs[level]).split("\n") if l.strip()]
            rest = lines[1:] if lines and lines[0].replace("*", "").strip() == (name or "").strip() else lines
            text = "／".join(rest or lines)  # 第一行就是它自己的名字（客户端拿它当标题）的去掉；只剩名字的照留
            if groups and groups[-1][1] == text:
                groups[-1][0].append(level)
            else:
                groups.append([[level], text])
        if len(groups) == 1:
            return groups[0][1]
        return "　".join(level_label(g[0]) + g[1] for g in groups)


def taolu_of(skill, skill_taolu, taolu_code):
    """招式 → (套路名, 代码)。不在武学册总览里的（空中版 / 变招 / NPC 版，fuli_CS_… 这类借内层代码的）
    从右往左去一段或去序号，直到对上一个套路代码。"""
    if skill in skill_taolu:
        return skill_taolu[skill]
    m = re.search(r"CS_[A-Za-z0-9]+(?:_[A-Za-z0-9]+)*", skill)
    if not m:
        return None
    parts = m.group(0).split("_")[1:]
    while parts:
        code = "CS_" + "_".join(parts)
        if code in taolu_code:
            return taolu_code[code], code
        last = re.sub(r"\d+$", "", parts[-1])
        parts = parts[:-1] + [last] if last and last != parts[-1] else parts[:-1]
    return None


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--client", default=DEFAULT_CLIENT, help="客户端资源根（含 text/chineses）")
    ap.add_argument("--product", default=os.path.join(REPO, "testdata", "ini", "Skill", "Buff_Trigger.xml"))
    ap.add_argument("--reference", default=os.path.join(REPO, "docs", "reference", "武学与内功机制"))
    ap.add_argument("--out", default=DEFAULT_OUT)
    opt = ap.parse_args()

    rows = read_rows(opt.product)
    wired = [r for r in read_rows(opt.product, False) if r.get("Enabled") == "1" and r.get("Calc")]
    owner, neigong_anchor, skill_taolu, taolu_code = read_reference(opt.reference)

    def skill_key(cid, source):
        """招式行的招式键：载体是招式（配置行）或招式的状态（buf_CS_… / buff_CS_…）。"""
        if source.startswith("config"):
            return cid
        return cid[cid.index("_CS_") + 1:] if SKILL_STATE.match(cid) else None

    buff_ids = set(r["ID"] for r in rows) | set(r["Add"] for r in rows if r.get("Add"))
    skill_ids = set(k for k in (skill_key(r["ID"], r.get("Source", "")) for r in rows) if k)
    names = Names(opt.client, buff_ids, skill_ids)

    # 合成：除等级外全同的几行并成一行。
    merged, index = [], {}
    for r, live in [(r, False) for r in rows] + [(r, True) for r in wired]:
        key = tuple((k, v) for k, v in r.items() if k != "Level") + (live,)
        if key in index:
            merged[index[key]]["levels"].append(int(r.get("Level") or 0))
        else:
            index[key] = len(merged)
            merged.append({"r": r, "levels": [int(r.get("Level") or 0)], "live": live})

    tables = OrderedDict()  # (节, 类, 表) → [(排序键, 渲染行)]
    counts = {}  # (节, 类, 表) → 产物行数
    for item in merged:
        r, levels = item["r"], sorted(item["levels"])
        cid, source, why = r["ID"], r.get("Source", ""), r.get("Why", "")
        section, label = ("dmg", "wired") if item["live"] else category(why)
        tag, side = level_label(levels), side_notes(why, section)
        calc = "［伤害计算行 %s］" % r["Calc"] if r.get("Calc") else ""
        skill = skill_key(cid, source)
        if skill is not None:
            taolu = taolu_of(skill, skill_taolu, taolu_code)
            sname = names.skill(skill)
            buff_id = r.get("Add", "") if source.startswith("config") else cid
            if source.startswith("config"):  # 同名状态行：判给谁、关着的原因 ＋ 状态自己的描述 ＋ 招式的逐层描述
                desc = "判给%s。%s　状态：%s　招式：%s" % (
                    "目标" if r.get("Target") == "victim" else "自身",
                    re.sub(r"（[^（）]{16,}）", "", why) if why else "",
                    names.merged(names.buff_desc.get(buff_id), names.buff(buff_id)) or "（文本表里没有）",
                    names.merged(names.skill_desc.get(skill), sname) or "（文本表里没有）")
            else:
                desc = tag + clean(r.get("Clause", "")) + calc + side
            table = "套路在册的招式" if taolu else "没归套路的技能"
            sort = taolu + (skill,) if taolu else (skill,)
            line = ["%s(%s)" % taolu if taolu else "（没归套路）",
                    "%s(%s)" % (sname, skill) if sname else skill,
                    "%s(%s)" % (names.buff(buff_id) or "—", buff_id), one_line(desc)]
        else:
            desc = tag + clean(r.get("Clause", "")) + calc + side
            ng = neigong_of(cid, owner, neigong_anchor)
            if ng:
                table, sort = "neigong", (ng, cid)
                line = [ng, "%s(%s)" % (names.buff(cid) or "—", cid), one_line(desc)]
            else:
                fam, prefix = family_of(cid)
                label2 = FAMILY.get(fam, fam)
                table, sort = "other", (label2.lower(), fam, cid)
                line = ["%s（`%s`）" % (label2, prefix),
                        "%s(%s)" % (names.buff(cid) or "—", cid), one_line(desc)]
        key = (section, label, table)
        tables.setdefault(key, []).append((sort, line))
        counts[key] = counts.get(key, 0) + len(levels)

    for key in tables:
        tables[key].sort(key=lambda sl: sl[0])

    # ---- 成文 ----
    out = []
    w = out.append
    w("# 内功与招式事件触发：没做的与待裁决的清单")
    w("")
    w("> 由 `tools/skilltext/bufftrigger_pending_doc.py` 从 `testdata/ini/Skill/Buff_Trigger.xml` 自动生成，**请勿手改**；"
      "产物变了就重跑（`python tools/skilltext/bufftrigger_pending_doc.py`）。机制与改法见同目录的设计书 "
      "`内功与招式事件触发建模.md`，逐层描述原文见 `docs/reference/武学与内功机制`。")
    w("> ")
    w("> 标题里的行数是产物里关着的行（等级标记不算），共 **%d 行**；表里同一行在几档上文本相同的合成一行，"
      "描述前的〔1–3 档〕是它在哪几档上。" % len(rows))
    w("> ")
    w("> | 来源 | 列 |")
    w("> |---|---|")
    w("> | 内功的行 | 内功名 ｜ buff名称(id) ｜ 描述 |")
    w("> | 招式的行 | 套路 ｜ 招式 ｜ buff(id) ｜ 描述 |")
    w("> | 两边都归不上的（批注图解 / 药品 / 阵法 / 装备 / 副本 / 怪物…） | 来源 ｜ buff名称(id) ｜ 描述 |")
    w("")

    def table(title, header, key):
        lines = tables.get(key, [])
        if not lines:
            return
        w("**%s（%d 行）**" % (title, counts[key]))
        w("")
        w("| " + " | ".join(header) + " |")
        w("|" + "|".join("---" for _ in header) + "|")
        for _, line in lines:
            w("| " + " | ".join(line) + " |")
        w("")

    NG, SK, OT = ["内功名", "buff名称(id)", "描述"], ["套路", "招式", "buff(id)", "描述"], ["来源", "buff名称(id)", "描述"]
    by_label = {}
    for (s, l, _), c in counts.items():
        if s == "other":
            by_label[l] = by_label.get(l, 0) + c
    order = sorted(by_label, key=lambda l: -by_label[l])
    n_same = counts.get(("same", "", "套路在册的招式"), 0) + counts.get(("same", "", "没归套路的技能"), 0)
    # 同名状态行关着的原因（去掉括号里的原文）→ 行数，按行数降序。
    same_why = {}
    for item in merged:
        if not item["live"] and category(item["r"].get("Why", ""))[0] == "same":
            key = re.sub(r"（.*", "", item["r"].get("Why", "")).strip()
            same_why[key] = same_why.get(key, 0) + len(item["levels"])
    same_whys = sorted(same_why.items(), key=lambda kv: -kv[1])
    n_wired = sum(c for (s, l, _), c in counts.items() if s == "dmg" and l == "wired")
    n_dmg = sum(c for (s, l, _), c in counts.items() if s == "dmg" and l != "wired")

    w("## 目录")
    w("")
    w("- [一、招式的同名状态行里还关着的（%d 行）](#same)——裁决（增益给自身、负面给目标）已落地，剩下的是条件表达不了 / 非伤害技 / 非玩家武学 / 后续状态没点名" % n_same)
    w("- [二、附加 / 直接伤害：已接上伤害计算行开着 %d 行，对不上关着 %d 行](#dmg)" % (n_wired, n_dmg))
    w("- [三、没做 / 没验证：其余关着的行（%d 行，按原因）](#rest)" % sum(by_label.values()))
    for i, label in enumerate(order, 1):
        w("  - [3.%d %s（%d 行）](#c3-%d)" % (i, label, by_label[label], i))
    w("- [四、没验证 / 风险](#risk)")
    w("")
    w('<a id="same"></a>')
    w("")
    w("## 一、招式的同名状态行里还关着的（%d 行）——裁决已落地，按原因" % n_same)
    w("")
    w("招式有同名的状态 `buf_<招式>`、伤害计算行里没点名它的行。**2026-12-18 已裁决落地**（`tools/datagen/bufftrigger` 的 "
      "`sameNameRow`，规则与依据见设计书的「招式的同名状态」一节）：**增益给自身、负面给目标**。")
    w("")
    w("- 负面＝状态带 `IsDamage`（客户端状态栏分增益 / 负面用的就是它），或状态自己的描述写着对持有者有害的"
      "（IsDamage 没标的封招、定身、减速这类不少）；其余算增益。")
    w("- 招式描述里点名了这一状态的句子（引号里的，或「风煞状态」这种）写明给谁的（「给其添加」「自身获得」）以它为准。")
    w("- 只开玩家武学（`CS_` / `wx_` / `wuji_` 族）的伤害技；描述里引擎有的条件照落——「未招架 / 击破招架」→ `Cond`、"
      "「N%几率」→ `Chance`；增益写「使用 / 施展 / 出招」又没提命中的挂出招（`cast`）。")
    w("")
    w("开着的行不在这份清单里。还关着的按原因（产物 `Why` 列，下表；每行的原因也抄在描述前头，「判给目标 / 自身」是"
      "按状态的负面 / 增益判的对象）：")
    w("")
    w("| 原因 | 行数 | 怎么开 |")
    w("|---|---|---|")
    for why, count in same_whys:
        fix = SAME_FIX.get(why.split("：")[-1]) or (
            "引擎有对应条件的照落（未招架 / 击破招架、暴击、数值几率）；这种条件引擎还没有" if "带条件" in why else "看设计书")
        w("| %s | %d | %s |" % (why, count, fix))
    w("")
    w("个别行要改判的，在 `Buff_Trigger_Override.xml` 同键写一行（给目标＝`Target=\"victim\"`、给自己出招时挂＝"
      "`Event=\"cast\" Target=\"self\"`；要关的带 `Why`）。")
    w("")
    table("套路在册的招式", SK, ("same", "", "套路在册的招式"))
    table("没归套路的技能（NPC / 副本 / 活动等）", SK, ("same", "", "没归套路的技能"))

    w('<a id="dmg"></a>')
    w("")
    w("## 二、附加 / 直接伤害：已接上伤害计算行开着 %d 行，对不上关着 %d 行" % (n_wired, n_dmg))
    w("")
    w("描述是「事件一发生，就对对手方造成一次伤害」的行，引擎已有这类动作：行上 `Calc`＝伤害计算行"
      "（`Skill_DamageCalculate` 的行号，公式号、伤害系、实参都在那一行）、`Lua`＝`bufftrigger/extra_damage.lua`——"
      "引擎按那一行走招式命中的同一条结算（`Skill_Formula` 的公式 × 公式引擎）算出伤害，传给脚本的 `on_trigger`，"
      "脚本 `nx_damage` 打给对手方。")
    w("")
    w("开着的是伤害计算行的设计注释点得名、并且对得上的：注释里有载体的 ID / 显示名，写了等级的等于载体等级，"
      "描述里的伤害系 / 点数 / 百分比跟那一行对得上（`tools/datagen/bufftrigger` 的 damageCalc）。")
    w("")
    table("已接上·内功", NG, ("dmg", "wired", "neigong"))
    table("已接上·招式", SK, ("dmg", "wired", "套路在册的招式"))
    table("已接上·招式（没归套路的技能）", SK, ("dmg", "wired", "没归套路的技能"))
    table("已接上·其他来源", OT, ("dmg", "wired", "other"))
    w("还关着的是真伤害动作、但对不上伤害计算行的：官服的链（EventProcess → 伤害计算行号）拿不到，"
      "只有带设计注释的伤害计算行能找；几条候选分不出哪条的、只有显示名对上而描述里没有可核的数的，都不取。"
      "裁定了在 `Buff_Trigger_Override.xml` 同键写一行、带 `Calc`（`Lua` 照写 `bufftrigger/extra_damage.lua`）。"
      "「点的是族里上一级的状态」是防重复——由上一级接，两个都接、同时在身会打两份。"
      "不是伤害动作的（受到伤害增减、持续伤害、一段时间里才生效、下一击、出招时附加、落在自己或一片范围…）"
      "已改判到第三节各自的原因下；关着的行里已经对上伤害计算行的，描述末尾标着行号。")
    w("")
    table("对不上·内功", NG, ("dmg", "", "neigong"))
    table("对不上·招式", SK, ("dmg", "", "套路在册的招式"))
    table("对不上·招式（没归套路的技能）", SK, ("dmg", "", "没归套路的技能"))
    table("对不上·其他来源", OT, ("dmg", "", "other"))

    w('<a id="rest"></a>')
    w("")
    w("## 三、没做 / 没验证：其余关着的行（按原因）")
    w("")
    w("几率没给数值的等官服数值；其余是引擎没有对应的动作或条件（行全关着、原因写在产物 `Why` 列；"
      "一行还有别的原因的写在描述末尾「另：」）。")
    w("")
    for i, label in enumerate(order, 1):
        w('<a id="c3-%d"></a>' % i)
        w("")
        w("### 3.%d %s（%d 行）" % (i, label, by_label[label]))
        w("")
        table("内功", NG, ("other", label, "neigong"))
        table("招式", SK, ("other", label, "套路在册的招式"))
        table("招式（没归套路的技能）", SK, ("other", label, "没归套路的技能"))
        table("其他来源", OT, ("other", label, "other"))
    w('<a id="risk"></a>')
    w("")
    w("## 四、没验证 / 风险")
    w("")
    w("- 产物是按描述文本重建的，没有官服帧可对拍；真机表现按设计书 §十 逐条看。")
    w("- 挂上去的状态自己的效果（盾、真气护体替血）不在这一层——行只管「事件 → 挂状态 / 回复 / 冷却」。")
    w("- 官服规则没有对拍来源：几率、条件是否与官服一致，逐条要等数值或帧样本。")
    w("- 伤害动作的数值走本服的公式引擎（与招式命中同一条结算），没有官服帧可对拍；附加伤害自己再掷一遍"
      "命中 / 暴击 / 招架（公式引擎的结算管线），官服是不是单独掷点没有样本。")

    with io.open(opt.out, "w", encoding="utf-8", newline="\n") as f:
        f.write("\n".join(out) + "\n")
    sys.stdout.write("rows %d -> lines %d in %d tables; written OK\n" % (
        len(rows), sum(len(v) for v in tables.values()), len(tables)))


if __name__ == "__main__":
    main()

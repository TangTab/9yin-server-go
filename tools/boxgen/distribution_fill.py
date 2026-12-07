# -*- coding:utf-8 -*-
"""distribution_fill.py —— 给「名字带礼包/礼盒/福袋、报告 unresolved、box_contents 无清单」
的通用箱按已解析箱的经验分布生成兜底内容（overrides 方言 → overrides_distribution.xml）。

口径（2026-12-05 用户裁决）：
  - 样本＝名字礼包＋报告 fixed/*＋box_contents 有清单的箱（约两千），统计：
    行数分布、类目箱频（共现按箱记一次）、类目内常见件频次、类目数量分位；
    **样本不含本生成器自己的产物**（全量重建后它们在报告里也是 fixed/override，
    自己学自己会滚雪球）；
  - 填充池只收通用消耗类目（五蕴/内修/雪莲果/药品/食物/如意丸/兵录/真气丹/
    行脚令/修补工具/培育丹/碎银特殊行）；域专属（招式/内功/经脉/装备/宝物/
    风物志/坐骑/时装/灵宠）不填、由 inventory 列出；
  - 每箱确定性：random.Random(zlib.crc32(节名))，重跑同分布同产出。

周年顶格（同日用户裁决「周年礼包按顶格给」）：周年箱数量取 p75、行数下限 6；
带档位字样的按档递减（档位表 TIER_ROW_RANGE / TIER_QUANTILE）。

重跑幂等：自己上一版（overrides_distribution.xml）里的箱不因「box_contents 里已有」
或「报告 fixed/override」被当成已配置——拼接进 box_contents 之后重跑仍产出同一份。

让位（2026-12-07）：说明写明「某门武学第 N 层 / N 篇一套」的礼包由招式族定稿
（skill_pack_fill.py）按说明给书页；它接管了的箱（overrides_skill.xml）这里不填。

用法：
  python -I tools/boxgen/distribution_fill.py -root <Res> [-out tools/boxgen/overrides_distribution.xml]
"""
import argparse
import collections
import io
import os
import random
import re
import zlib

HERE = os.path.dirname(os.path.abspath(__file__))
REPO = os.path.dirname(os.path.dirname(HERE))
REPORT = os.path.join(REPO, "testdata", "share", "drop", "boxgen_report.tsv")
CONTENTS = os.path.join(REPO, "testdata", "share", "drop", "box_contents.xml")
OUTPUT = os.path.join(HERE, "overrides_distribution.xml")
HUMAN = os.path.join(HERE, "overrides.xml")
SKILL = os.path.join(HERE, "overrides_skill.xml")  # 招式族定稿（skill_pack_fill.py）：它接管的箱这里不填

# 开包族 script——GCBoxItem/ChoiceBoxItem/TreasureChest/FurnitureBox 走别的界面链路，
# 不进还原范围（写了也不会出现在产物里）。
OPEN_SCRIPTS = ("BoxItem", "CompensateItem")

PACK_NAME = re.compile(r"礼包|礼盒|福袋")
PACK_CARD = re.compile(r"周年.*卡$")  # 「十五周年序章」大侠卡/普发卡/珍稀卡——不带包字但属礼包名集
SEC_RE = re.compile(r"^\[(.+)\]\s*$")

# 周年顶格（2026-12-05 用户裁决「周年礼包按顶格给」）：周年箱数量取 p75、行数
# 抬到下限；带档位字样的按档递减（顶档=顶格，末档=p50、行数 3-4）。
ANNIV = re.compile(r"周年")
ANNIV_ROW_MIN = 6
# 档位名 → 档次（越小越高）；从名字里取首个命中。
TIER_WORDS = [(r"特等", 1), (r"一等|（壹）|\(壹\)|（甲）|\(甲\)", 2), (r"二等|（贰）|\(贰\)|（乙）|\(乙\)", 3),
              (r"三等|（叁）|\(叁\)|（丙）|\(丙\)", 4), (r"纪念|（肆）|\(肆\)", 5)]
TIER_ROW_RANGE = {1: (8, 12), 2: (7, 10), 3: (6, 8), 4: (5, 7), 5: (3, 4)}
# 档位 → 数量分位：顶两档 p75，往下 p50（递减靠行数与分位两头）。
TIER_QUANTILE = {1: 0.75, 2: 0.75, 3: 0.5, 4: 0.5, 5: 0.5}

# 域专属（名字或节名命中即不填，只列出）——与 tmp/giftpack/inventory_unresolved.py 同表。
DOMAIN = [
    ("招式", r"招式|套路|武学|秘籍|古谱|残卷|书页|秘笈|剑法|刀法|棍法|掌法|爪法|棒法|枪法|锤法|刺法|鞭法|钩法|弓法|拳法|腿法|音律|箫法"),
    ("内功", r"内功|心法|坐忘|护体|真气诀|吸纳"),
    ("经脉", r"经脉|穴位|奇脉|丹田"),
    ("装备", r"装备|武器|防具|护甲|头盔|护腕|靴子|腰带|项链|戒指|耳环|玉佩|暗器囊|铸造|锻造|强化石|玄玉|融合散|浣洗"),
    ("宝物", r"宝物|异宝|火浣|翡翠娃娃"),
    ("风物志", r"风物志|卡牌|收集卡"),
    ("坐骑", r"坐骑|马哨|马鞍|鞍具|马牌|御风神水|轻功"),
    ("时装", r"时装|易容|装扮|外装|礼服|头饰图纸"),
    ("灵宠", r"灵宠|宠物|灵物|顽猴"),
]

# 通用填充池：类目 → （件名匹配，节名前缀正则）
POOL = [
    ("五蕴", r"^item_exchange_xm_mark"),
    ("内修加速", r"^(itm_neixiu|game_growitem|may_growitem|item_lzy_cbt)"),
    ("雪莲果族", r"^additem_"),
    ("药品", r"^(yaopin|duyao|item_wgm_|newcd_item_wgm|newitem_wgm|item_clone_damage|useitem)"),
    ("食物", r"^(caiyao|cs_shejian|newcs_|game_item_mt)"),
    ("如意丸", r"^may_lifeitem"),
    ("兵录", r"^binglu"),
    ("真气丹", r"^(zhenqi_|wxgemitem)"),
    ("行脚令", r"^backtown_tool"),
    ("修补工具", r"^fixitem_"),
    ("培育丹", r"^growitem"),
]
SPECIAL_POOL = {"$money": "碎银"}
MAX_ROWS = 16
QUANTILES = (0.25, 0.5, 0.75)


def classify(sec):
    s = sec.lower()
    for cat, pat in POOL:
        if re.match(pat, s):
            return cat
    if sec in SPECIAL_POOL:
        return "特殊-碎银"
    return None  # 不进池（其他/装备宝物卡/嵌套礼盒/书页残卷/坐骑/灵宠…）


def load_named(root):
    """tool_item.ini → {节: (名, script)}（名字带礼包/礼盒/福袋，或周年×卡）。"""
    def hit(name):
        return bool(name and (PACK_NAME.search(name) or PACK_CARD.search(name)))
    out, cur, name, script = {}, None, "", ""
    path = os.path.join(root, "share", "item", "tool_item.ini")
    with io.open(path, "r", encoding="gbk", errors="replace") as f:
        for line in f:
            m = SEC_RE.match(line.strip())
            if m:
                if cur and hit(name):
                    out[cur] = (name, script)
                cur, name, script = m.group(1), "", ""
                continue
            if "=" not in line:
                continue
            k, _, v = line.partition("=")
            k = k.lstrip("@").strip()
            if k == "Name":
                name = v.strip()
            elif k == "script":
                script = v.strip()
    if cur and hit(name):
        out[cur] = (name, script)
    return out


def load_status(path=REPORT):
    """boxgen_report.tsv → {箱号（小写）: 状态}。ini 节名大小写混合、报告箱号全小写，
    查状态一律按小写。"""
    out = {}
    with io.open(path, encoding="utf-8-sig") as f:
        f.readline()
        for line in f:
            c = line.rstrip("\n").split("\t")
            if len(c) >= 4:
                out[c[0].strip().lower()] = c[3]
    return out


def load_contents(path=CONTENTS):
    out, cur = {}, None
    with io.open(path, encoding="utf-8") as f:
        for line in f:
            m = re.match(r'\s*<Box id="([^"]+)">', line)
            if m:
                cur = m.group(1)
                out[cur] = []
            elif cur:
                m = re.match(r'\s*<(?:Item item|Special kind)="([^"]+)" min="\d+" max="(\d+)"', line)
                if m:
                    out[cur].append((m.group(1), int(m.group(2))))
    return out


def load_box_ids(path):
    """覆写 XML 里的箱号集合（小写）；缺档当空。"""
    if not path or not os.path.isfile(path):
        return set()
    with io.open(path, encoding="utf-8") as f:
        return {m.lower() for m in re.findall(r'<Box id="([^"]+)"', f.read())}


def domain_tag(sec, name):
    text = name + " " + sec
    for tag, pat in DOMAIN:
        if re.search(pat, text, re.I):
            return tag
    return ""


def collect(named, status, contents, own, claimed=frozenset()):
    """→ (样本 [(节, 清单)], 待填 [节], 域专属 [(类, 节, 名)])。

    样本＝报告已解析（fixed/*、rule/*）且有清单的箱，不含 own（本生成器自己的产物：
    全量重建后它们在报告里也是 fixed/override，算样本就是自己学自己）。
    待填＝开包族、报告未解析、box_contents 无清单（own 不算「已有」——拼接后重跑
    否则会把自己的产物全判成已配置、把输出清空）、非域专属。
    claimed＝招式族定稿（skill_pack_fill.py）接管了的箱（小写箱号）：说明写明「某门武学
    第 N 层 / N 篇一套」的礼包按说明给书页，分布兜底让位——箱名不带招式域关键字的
    （15年88版本礼包（断情七绝1-3））会被两边同时看上，拼接进 box_contents 之前就得互斥。
    """
    contents_low = {k.lower() for k in contents}
    samples, todo, skipped = [], [], []
    for sec, (name, script) in named.items():
        low = sec.lower()
        st = status.get(low, "")
        mine = low in own
        # 自己的产物被报告回显成 fixed/override 不算「已解析」；报告给了别的 fixed/*
        # （desc / legacy / name…）才是真解析了。
        resolved = st.startswith(("fixed/", "rule/")) and not (mine and st == "fixed/override")
        if resolved and not mine:
            rows = contents.get(low) or contents.get(sec)
            if rows:
                samples.append((sec, rows))
        if script not in OPEN_SCRIPTS or resolved or low in claimed:
            continue
        if low in contents_low and not mine:
            continue
        tag = domain_tag(sec, name)
        if tag:
            skipped.append((tag, sec, name))
        else:
            todo.append(sec)
    todo.sort()
    return samples, todo, skipped


def analyse(samples):
    """样本 → 行数分布＋池内类目（箱频/件频/数量表）。"""
    rowcount = collections.Counter()
    cats = {}
    for sec, rows in samples:
        rowcount[min(len(rows), MAX_ROWS)] += 1
        seen = set()
        for item, amount in rows:
            if item.startswith("$"):
                cat = "特殊-碎银" if item == "$money" else None
            else:
                cat = classify(item)
            if cat is None:
                continue
            d = cats.setdefault(cat, {"boxes": 0, "items": collections.Counter(), "amounts": []})
            if not item.startswith("$"):
                d["items"][item] += 1
            d["amounts"].append(amount)
            if cat not in seen:
                seen.add(cat)
                d["boxes"] += 1
    return rowcount, cats


def pick_amount(rng, amounts, quantile=None):
    """类目数量表取分位；quantile=None 时在 p25/p50/p75 里随机抽一档。"""
    if not amounts:
        return 1
    q = quantile if quantile is not None else QUANTILES[rng.randrange(len(QUANTILES))]
    return sorted(amounts)[min(int(q * len(amounts)), len(amounts) - 1)]


def tier_of(name):
    for pat, tier in TIER_WORDS:
        if re.search(pat, name):
            return tier
    return 0


def fill(rng, rowcount, cats, order, quantile=None, rows_range=None):
    """抽一箱：行数按经验分布（rows_range 给了则在区间内均匀取）→ 按箱频无放回抽类目
    → 类目内按件频抽件 → 数量取类目分位。"""
    if rows_range:
        n = rng.randint(rows_range[0], rows_range[1])
    else:
        n = 0
        total = sum(rowcount.values())
        roll = rng.randrange(total)
        for k, v in rowcount.items():
            roll -= v
            if roll < 0:
                n = k
                break
    weights = [cats[c]["boxes"] for c in order]
    chosen, rows = set(), []
    for _ in range(n):
        avail = [(c, w) for c, w in zip(order, weights) if c not in chosen and w > 0]
        if not avail:
            break
        tw = sum(w for _, w in avail)
        roll, acc, cat = rng.randrange(tw), 0, None
        for c, w in avail:
            acc += w
            if roll < acc:
                cat = c
                break
        chosen.add(cat)
        d = cats[cat]
        if cat == "特殊-碎银":
            rows.append(("$money", pick_amount(rng, d["amounts"], quantile)))
            continue
        items = list(d["items"])
        iw = [d["items"][i] for i in items]
        roll, acc, pick = rng.randrange(sum(iw)), 0, None
        for i, w in zip(items, iw):
            acc += w
            if roll < acc:
                pick = i
                break
        rows.append((pick, pick_amount(rng, d["amounts"], quantile)))
    return rows


def anniversary_plan(name):
    """周年箱的顶格参数 → (数量分位, 行数区间, 备注)；不是周年箱 → (None, None, "")。"""
    if not ANNIV.search(name):
        return None, None, ""
    tier = tier_of(name)
    if tier:
        return TIER_QUANTILE[tier], TIER_ROW_RANGE[tier], "周年×档位%d" % tier
    return 0.75, (ANNIV_ROW_MIN, max(ANNIV_ROW_MIN + 2, 8)), "周年顶格"


def render(samples, todo, named, rowcount, cats, order):
    """→ overrides 方言文本。"""
    out = ['<?xml version="1.0" encoding="utf-8"?>',
           "<!-- 礼包分布兜底（tools/boxgen/distribution_fill.py 生成；请勿手改）。",
           "     覆盖「名字带礼包/礼盒/福袋、报告 unresolved、box_contents 无清单」的通用箱；",
           "     按已解析箱（%d 个样本）的类目箱频/件频/数量分位确定性生成（seed=节名）；" % len(samples),
           "     周年箱顶格（数量 p75、行数下限 %d，带档位字样的按档递减）。" % ANNIV_ROW_MIN,
           "     重生成：python -I tools/boxgen/distribution_fill.py -root 数据根（重跑幂等）。 -->" ,
           "<Overrides>"]
    nrows = n_boxes = n_anniv = 0
    for sec in todo:
        rng = random.Random(zlib.crc32(sec.encode("utf-8")))
        name = named[sec][0]
        quantile, rows_range, note = anniversary_plan(name)
        if note:
            n_anniv += 1
        rows = fill(rng, rowcount, cats, order, quantile, rows_range)
        if not rows:
            continue
        n_boxes += 1
        nrows += len(rows)
        out.append('  <Box id="%s" note="分布兜底%s（生成，样本 %d 箱）">'
                   % (sec, "·" + note if note else "", len(samples)))
        out.append("    <Fixed>")
        for item, amount in rows:
            if item == "$money":
                out.append('      <Special kind="money" amount="%d"/>' % amount)
            else:
                out.append('      <Item item="%s" amount="%d"/>' % (item, amount))
        out.append("    </Fixed>")
        out.append("  </Box>")
    out.append("</Overrides>")
    return "\n".join(out) + "\n", n_boxes, nrows, n_anniv


def main():
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("-root", required=True, help="数据根（读 share/item/tool_item.ini）")
    ap.add_argument("-out", default=OUTPUT)
    ap.add_argument("-list", default="", help="未填清单（域专属＋原因）TSV 输出路径（缺省不打）")
    args = ap.parse_args()

    named = load_named(args.root)
    status = load_status()
    contents = load_contents()
    own = load_box_ids(args.out)
    samples, todo, skipped = collect(named, status, contents, own, load_box_ids(SKILL))

    rowcount, cats = analyse(samples)
    order = [c for c in cats if c != "特殊-碎银"]
    if "特殊-碎银" in cats:
        order.append("特殊-碎银")

    text, n_boxes, nrows, n_anniv = render(samples, todo, named, rowcount, cats, order)
    with io.open(args.out, "w", encoding="utf-8", newline="\n") as f:
        f.write(text)

    print("样本 %d 箱；待填 %d（写入 %d 箱 %d 行，其中周年箱 %d）；域专属不填 %d" % (
        len(samples), len(todo), n_boxes, nrows, n_anniv, len(skipped)))
    tags = collections.Counter(t for t, _, _ in skipped)
    print("域专属分类:", dict(tags.most_common()))
    if args.list:
        with io.open(args.list, "w", encoding="utf-8") as f:
            f.write("类别\t节\t名\n")
            for tag, sec, name in sorted(skipped):
                f.write("%s\t%s\t%s\n" % (tag, sec, name))
        print("->", args.list)


if __name__ == "__main__":
    main()
